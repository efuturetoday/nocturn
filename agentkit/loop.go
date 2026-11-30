package agentkit

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// agentLoop is the agentic loop of one turn: ask the model, run the tools it calls, feed the results
// back, until it answers or a guard trips. It knows nothing of history, persistence or the event
// stream's consumer — it is given a conversation and returns what the turn produced.
type agentLoop struct {
	llm       LLM
	maxSteps  int       // round-trips per turn; <= 0 = defaultMaxSteps
	tokenizer Tokenizer // nil = trust the provider's count, even when it reports none
	log       Logger
}

// run drives the loop over conv: ask the LLM, and while it returns tool calls, run them (in
// PARALLEL) through the tool set and feed the results back, until it returns a final answer or a
// guard trips. It returns the final answer, the durable messages produced this turn (assistant
// tool-call messages, tool results, final answer), and the accumulated TokenCount.
func (l agentLoop) run(ctx context.Context, tools ToolSet, conv []Message) (answer string, produced []Message, total TokenCount, err error) {
	steps := l.maxSteps
	if steps <= 0 {
		steps = defaultMaxSteps
	}
	specs := tools.Specs()
	log := l.log.WithContext(ctx).With("component", "turn")
	depth, _ := ctx.Value(spawnDepthKey{}).(int) // 0 = top-level; >0 = sub-agent
	log.Info("turn start", "depth", depth, "tools", len(specs))
	var used int
	defer func() {
		// A clean answer is Info; any other stop (max steps/tokens, timeout, model error) is Warn so an
		// error turn pops in the log without agentkit re-logging the returned error itself.
		lvl := log.Info
		if err != nil {
			lvl = log.Warn
		}
		lvl("turn end", "stop", stopReason(err), "steps", used, "tokens", total.Total, "depth", depth)
	}()
	for i := 0; i < steps; i++ {
		if e := ctx.Err(); e != nil {
			return answer, produced, total, e
		}
		used = i + 1
		step, e := l.llm.Next(ctx, conv, specs)
		if e != nil {
			// Return, don't also log: the consumer handles it once (scheduler logs a fired agent's
			// failure; an interactive turn's error rides TurnEnd to the client + the manager). The
			// turn-end breadcrumb below records the stop category regardless.
			return answer, produced, total, fmt.Errorf("agentkit: model call: %w", e)
		}
		if step.Tokens.Total == 0 && l.tokenizer != nil {
			step.Tokens = l.estimate(ctx, conv, step)
		}
		total.add(step.Tokens)
		log.Debug("step", "n", used, "tool_calls", len(step.ToolCalls), "tokens", step.Tokens.Total)

		if len(step.ToolCalls) == 0 {
			answer = step.Answer
			final := Message{Role: RoleAssistant, Content: step.Answer}
			produced = append(produced, final)
			if spend(ctx, step.Tokens.Total) {
				return answer, produced, total, ErrTokenLimit
			}
			return answer, produced, total, nil
		}

		asst := Message{Role: RoleAssistant, Content: step.Answer, ToolCalls: step.ToolCalls}
		conv = append(conv, asst)
		produced = append(produced, asst)

		results := l.runTools(withConversation(ctx, conv), tools, step.ToolCalls)
		conv = append(conv, results...)
		produced = append(produced, results...)

		if spend(ctx, step.Tokens.Total) {
			return answer, produced, total, ErrTokenLimit
		}
	}
	return answer, produced, total, ErrMaxSteps
}

// runTools executes a turn's tool calls concurrently and returns their results as role=tool messages
// in call order, each with the images its call made (AttachImages). A tool error is not fatal — it
// becomes the tool result so the model can adjust.
func (l agentLoop) runTools(ctx context.Context, tools ToolSet, calls []ToolCall) []Message {
	log := l.log.WithContext(ctx).With("component", "tool")
	results := make([]Message, len(calls))
	var wg sync.WaitGroup
	for i, tc := range calls {
		wg.Go(func() {
			log.Debug("tool dispatch", "tool", tc.Tool, "args_len", len(tc.Args))
			start := time.Now()
			pausedStart := pausedNanos(ctx)
			callCtx, made := withMade(ctx, true)
			out, err := tools.Call(callCtx, tc.Tool, tc.Args)
			if err != nil {
				log.Warn("tool failed", "tool", tc.Tool, "err", err)
				out = "error: " + err.Error()
			}
			// Persist the call's ACTIVE wall-clock (excluding any out-of-band approval wait) so the
			// duration survives a reload (the live stream has it on ToolEnd; a reopened transcript reads
			// it from here). Without the subtraction a call that parked on an approval would report the
			// human's decision time as its own runtime.
			results[i] = Message{Role: RoleTool, ToolCallID: tc.ID, Content: out, Images: made.take(), DurationMs: activeSince(ctx, start, pausedStart).Milliseconds()}
		})
	}
	wg.Wait()
	return results
}

// estimate approximates a round-trip's tokens at the model boundary via the configured Tokenizer:
// the whole conversation sent in as prompt, the step's answer and tool-call arguments as completion.
// A tokenizer error is logged and that piece counts as zero — a rough estimate beats failing.
func (l agentLoop) estimate(ctx context.Context, conv []Message, step Step) TokenCount {
	count := func(text string) int {
		if text == "" {
			return 0
		}
		n, err := l.tokenizer.Count(text)
		if err != nil {
			l.log.WithContext(ctx).Warn("agentkit: tokenizer count failed", "err", err)
			return 0
		}
		return n
	}
	prompt := 0
	for _, m := range conv {
		prompt += count(m.Context) + count(m.Content)
		for _, tc := range m.ToolCalls {
			prompt += count(tc.Args)
		}
	}
	completion := count(step.Answer)
	for _, tc := range step.ToolCalls {
		completion += count(tc.Args)
	}
	return TokenCount{Prompt: prompt, Completion: completion, Total: prompt + completion}
}

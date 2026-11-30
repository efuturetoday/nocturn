// Package openai adapts an OpenAI-compatible endpoint (via go-openai) to agentkit.LLM: streaming
// SSE, native tool_calls, reasoning deltas — the sole go-openai dependency in the tree. It emits
// answer/reasoning tokens on the ctx event sink and fills Step.Tokens from the response usage. Images
// ride as data URLs — those a tool call made in a user message after its result, the one message that
// takes pictures — and, for a model that hears audio (WithAudio), recordings as input_audio parts
// (audio.go). Beside it, Transcriber writes a recording down with one chat completion that carries it
// as input audio (transcribe.go, plain HTTP).
package openai

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	goopenai "github.com/sashabaranov/go-openai"

	"github.com/efuturetoday/nocturn/agentkit"
)

// Client is the go-openai-backed LLM adapter. It is read-only after New, so it is safe to share
// across concurrent turns.
type Client struct {
	api       *goopenai.Client
	model     string
	effort    agentkit.Effort
	noEffort  bool // the model takes no reasoning_effort; one asked for is not sent (WithoutEffort)
	images    bool // the model takes image input (WithImages)
	audio     bool // the model takes audio input (WithAudio)
	maxTokens int  // provider max_tokens: caps OUTPUT per response (0 = provider default)
	log       agentkit.Logger
}

// Option configures a Client.
type Option func(*Client)

// WithLogger sets the diagnostic logger (default: agentkit.NopLogger()). A nil logger is ignored.
func WithLogger(l agentkit.Logger) Option {
	return func(c *Client) {
		if l != nil {
			c.log = l
		}
	}
}

// WithEffort sets the default reasoning effort. A per-turn effort carried on ctx
// (agentkit.EffortFrom, set by the session) overrides it.
func WithEffort(e agentkit.Effort) Option {
	return func(c *Client) { c.effort = e }
}

// WithoutEffort says the model takes no reasoning effort: one set by WithEffort or carried on the
// turn's ctx is not sent, and the request's log line says it was ignored. A model that is not a
// reasoning model refuses the parameter outright on OpenAI, so sending it anyway would fail every turn
// of a chat that happens to have an effort set.
func WithoutEffort() Option {
	return func(c *Client) { c.noEffort = true }
}

// WithImages says the model takes image input. Without it a turn whose input carries an image is
// refused with agentkit.ErrNoImageInput, and the images of earlier messages are shown to the model as
// an agentkit.ImageNote, never sent: fail closed, because a text model handed a picture either
// rejects the request or answers without having seen it.
func WithImages() Option {
	return func(c *Client) { c.images = true }
}

// WithAudio says the model takes audio input: a recording a message carries with its bytes is sent as
// an input_audio content part. Without it every recording is shown as its transcript or an
// agentkit.AudioNote, and a turn whose own input is a recording nothing was written down from is
// refused with agentkit.ErrNoAudioInput (agentkit.NoAudio).
func WithAudio() Option {
	return func(c *Client) { c.audio = true }
}

// WithMaxTokens sets the per-response OUTPUT cap, sent as max_completion_tokens: OpenAI and
// OpenRouter both name max_tokens deprecated in its favour, and reasoning models accept only it.
// This is a generation-length limit, distinct from the session's WithTokenLimit (cumulative billed
// spend).
func WithMaxTokens(n int) Option {
	return func(c *Client) { c.maxTokens = n }
}

// New builds a Client against baseURL (its /v1 path is appended) with apiKey and a default model.
func New(baseURL, apiKey, model string, opts ...Option) *Client {
	cfg := goopenai.DefaultConfig(apiKey)
	if baseURL != "" {
		cfg.BaseURL = strings.TrimRight(baseURL, "/") + "/v1"
	}
	// go-openai's message parts carry no audio, so a recording rides as a marked part the transport
	// fills in on the way out (audio.go).
	cfg.HTTPClient = &http.Client{Transport: audioTransport{next: http.DefaultTransport}}
	c := &Client{api: goopenai.NewClientWithConfig(cfg), model: model, log: agentkit.NopLogger()}
	for _, o := range opts {
		o(c)
	}
	return c
}

// Next streams one model step: it accumulates tool_calls per index, synthesizes ids when the
// endpoint omits them, emits Token/Thinking on the ctx sink, fills Step.Tokens from the response
// usage, and returns a final answer or a batch of tool calls. Tool schemas are rendered from the
// canonical *Schema via renderSchema.
func (c *Client) Next(ctx context.Context, conv []agentkit.Message, tools []agentkit.ToolSpec) (agentkit.Step, error) {
	if !c.images {
		var err error
		if conv, err = agentkit.TextOnly(conv); err != nil {
			return agentkit.Step{}, fmt.Errorf("openai: model %s: %w", c.model, err)
		}
	}
	if !c.audio {
		var err error
		if conv, err = agentkit.NoAudio(conv); err != nil {
			return agentkit.Step{}, fmt.Errorf("openai: model %s: %w", c.model, err)
		}
	}
	ctx, err := withRecordings(ctx, conv)
	if err != nil {
		return agentkit.Step{}, fmt.Errorf("openai: model %s: %w", c.model, err)
	}
	req := goopenai.ChatCompletionRequest{
		Model:         c.model,
		Messages:      buildMessages(conv),
		Stream:        true,
		StreamOptions: &goopenai.StreamOptions{IncludeUsage: true}, // final chunk carries token usage
	}
	effort := cmp.Or(agentkit.EffortFrom(ctx), c.effort)
	ignored := agentkit.EffortNone
	if c.noEffort {
		effort, ignored = agentkit.EffortNone, effort
	}
	req.ReasoningEffort = string(effort)
	if c.maxTokens > 0 {
		req.MaxCompletionTokens = c.maxTokens
	}
	for _, t := range tools {
		req.Tools = append(req.Tools, goopenai.Tool{
			Type: goopenai.ToolTypeFunction,
			Function: &goopenai.FunctionDefinition{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  renderSchema(t.Parameters),
			},
		})
	}

	log := c.log.WithContext(ctx).With("component", "llm")
	log.Debug("llm request", "model", c.model, "effort", effort, "effort_ignored", ignored, "messages", len(conv), "tools", len(tools))
	start := time.Now()

	stream, err := c.api.CreateChatCompletionStream(ctx, req)
	if err != nil {
		// Return, don't also log: the caller (session.run → turn) owns this error and surfaces it once
		// (the turn-end line / TurnEnd event carry the full %w chain). Logging here too would double it.
		return agentkit.Step{}, fmt.Errorf("openai: create stream: %w", err)
	}
	defer stream.Close()

	var content strings.Builder
	acc := newToolAcc()
	var usage agentkit.TokenCount
	var finish string
	for {
		chunk, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			// Unlike the create error (caller-owned), a MID-stream failure loses context the caller
			// can't see — how far the answer got. Log that context (the classic "why did it cut off"),
			// then return the error for the owner to surface once.
			log.Warn("llm stream interrupted", "elapsed", time.Since(start).Round(time.Millisecond), "partial_len", content.Len())
			return agentkit.Step{}, fmt.Errorf("openai: stream recv: %w", err)
		}
		if chunk.Usage != nil {
			usage = agentkit.TokenCount{
				Prompt:     chunk.Usage.PromptTokens,
				Completion: chunk.Usage.CompletionTokens,
				Total:      chunk.Usage.TotalTokens,
			}
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		if fr := string(chunk.Choices[0].FinishReason); fr != "" {
			finish = fr // last non-empty wins; "length" means the provider truncated the output
		}
		delta := chunk.Choices[0].Delta
		if delta.Content != "" {
			content.WriteString(delta.Content)
			agentkit.Emit(ctx, agentkit.Token{Text: delta.Content})
		}
		// Reasoning ("extended thinking") streams in its own field — surface it as Thinking, not
		// accumulated into the answer.
		if delta.ReasoningContent != "" {
			agentkit.Emit(ctx, agentkit.Thinking{Text: delta.ReasoningContent})
		}
		// Tool calls stream in fragments keyed by index: name once, arguments in pieces, several
		// calls interleaved. Accumulate PER INDEX, or parallel calls fuse into one garbage call.
		for _, tc := range delta.ToolCalls {
			acc.add(tc)
		}
	}

	step := agentkit.Step{Tokens: usage}
	if calls := acc.calls(); len(calls) > 0 {
		step.ToolCalls = calls
	} else {
		step.Answer = strings.TrimSpace(content.String())
	}
	log.Debug("llm response", "model", c.model, "latency", time.Since(start).Round(time.Millisecond),
		"prompt_tokens", usage.Prompt, "completion_tokens", usage.Completion, "total_tokens", usage.Total,
		"tool_calls", len(step.ToolCalls), "finish", finish)
	// A truncated output (finish=length) and a wholly empty step are silent failures at Debug; surface
	// them at Warn so a cut-off or blank answer is diagnosable.
	if finish == "length" {
		log.Warn("llm output truncated by the provider (finish=length)", "completion_tokens", usage.Completion)
	}
	if len(step.ToolCalls) == 0 && step.Answer == "" {
		log.Warn("llm returned an empty step (no content, no tool calls)", "finish", finish)
	}
	return step, nil
}

var _ agentkit.LLM = (*Client)(nil)

// toolAcc accumulates streamed tool_call fragments per index and yields them in first-seen order,
// each with its tool_call_id.
type toolAcc struct {
	order []int
	id    map[int]string
	name  map[int]*strings.Builder
	args  map[int]*strings.Builder
}

func newToolAcc() *toolAcc {
	return &toolAcc{
		id:   map[int]string{},
		name: map[int]*strings.Builder{},
		args: map[int]*strings.Builder{},
	}
}

func (a *toolAcc) add(tc goopenai.ToolCall) {
	idx := 0
	if tc.Index != nil {
		idx = *tc.Index
	}
	if _, seen := a.name[idx]; !seen {
		a.order = append(a.order, idx)
		a.name[idx] = &strings.Builder{}
		a.args[idx] = &strings.Builder{}
	}
	if tc.ID != "" {
		a.id[idx] = tc.ID // the id arrives in the first fragment of each call
	}
	a.name[idx].WriteString(tc.Function.Name)
	a.args[idx].WriteString(tc.Function.Arguments)
}

func (a *toolAcc) calls() []agentkit.ToolCall {
	calls := make([]agentkit.ToolCall, 0, len(a.order))
	for _, idx := range a.order {
		id := a.id[idx]
		if id == "" {
			id = fmt.Sprintf("agentkit_call_%d", idx) // some endpoints omit ids; synthesize a stable one
		}
		calls = append(calls, agentkit.ToolCall{
			ID:   id,
			Tool: a.name[idx].String(),
			Args: a.args[idx].String(), // JSON, validated by the tool
		})
	}
	return calls
}

func buildMessages(conv []agentkit.Message) []goopenai.ChatCompletionMessage {
	msgs := make([]goopenai.ChatCompletionMessage, 0, len(conv))
	var made []goopenai.ChatMessagePart // the images the tool results since the last other message carry
	for i, m := range conv {
		switch m.Role {
		case agentkit.RoleSystem:
			msgs = append(msgs, goopenai.ChatCompletionMessage{Role: goopenai.ChatMessageRoleSystem, Content: m.Content})
		case agentkit.RoleAssistant:
			am := goopenai.ChatCompletionMessage{Role: goopenai.ChatMessageRoleAssistant, Content: m.Content}
			for _, tc := range m.ToolCalls {
				am.ToolCalls = append(am.ToolCalls, goopenai.ToolCall{
					ID:       tc.ID,
					Type:     goopenai.ToolTypeFunction,
					Function: goopenai.FunctionCall{Name: tc.Tool, Arguments: tc.Args},
				})
			}
			msgs = append(msgs, am)
		case agentkit.RoleTool:
			text, images := m.Shown()
			msgs = append(msgs, goopenai.ChatCompletionMessage{
				Role:       goopenai.ChatMessageRoleTool,
				ToolCallID: m.ToolCallID,
				Content:    text,
			})
			if len(images) > 0 {
				made = append(made, goopenai.ChatMessagePart{Type: goopenai.ChatMessagePartTypeText, Text: madeCaption(m.ToolCallID)})
				made = append(made, imageParts(images)...)
			}
			// A tool message takes text alone, so the images the calls made follow the last result of
			// the batch as a user message of their own: the one place a picture may stand.
			if len(made) > 0 && (i == len(conv)-1 || conv[i+1].Role != agentkit.RoleTool) {
				msgs = append(msgs, goopenai.ChatCompletionMessage{Role: goopenai.ChatMessageRoleUser, MultiContent: made})
				made = nil
			}
		default:
			msgs = append(msgs, userMessage(m))
		}
	}
	return msgs
}

// madeCaption introduces the images a tool call made, in the user message that carries them.
func madeCaption(callID string) string {
	return "[the images the tool call " + callID + " made]"
}

// imageParts is images as content parts, each inline as a data URL.
func imageParts(images []agentkit.Image) []goopenai.ChatMessagePart {
	parts := make([]goopenai.ChatMessagePart, 0, len(images))
	for _, img := range images {
		parts = append(parts, goopenai.ChatMessagePart{
			Type: goopenai.ChatMessagePartTypeImageURL,
			ImageURL: &goopenai.ChatMessageImageURL{
				URL:    "data:" + img.MIME + ";base64," + base64.StdEncoding.EncodeToString(img.Data),
				Detail: goopenai.ImageURLDetailAuto,
			},
		})
	}
	return parts
}

// userMessage renders a user message: plain content when it is text alone, and otherwise the content
// parts OpenAI takes — the text, then each image inline as a data URL, which OpenRouter and every
// other OpenAI-compatible endpoint that takes images accept the same way, then the recording as
// input_audio (a marked part, filled in by audioTransport). An image or a recording without bytes is
// already a note in the text (Message.Shown).
func userMessage(m agentkit.Message) goopenai.ChatCompletionMessage {
	text, images := m.Shown()
	audio := m.Heard()
	if len(images) == 0 && audio == nil {
		return goopenai.ChatCompletionMessage{Role: goopenai.ChatMessageRoleUser, Content: text}
	}
	parts := make([]goopenai.ChatMessagePart, 0, len(images)+2)
	if text != "" {
		parts = append(parts, goopenai.ChatMessagePart{Type: goopenai.ChatMessagePartTypeText, Text: text})
	}
	parts = append(parts, imageParts(images)...)
	if audio != nil {
		parts = append(parts, goopenai.ChatMessagePart{Type: partInputAudio, Text: audio.Ref})
	}
	return goopenai.ChatCompletionMessage{Role: goopenai.ChatMessageRoleUser, MultiContent: parts}
}

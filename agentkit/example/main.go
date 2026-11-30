// Command chat wires the whole stack into a terminal chat: the OpenAI adapter (agentkit-openai), a
// toolset with a sub-agent, permission gating with human approval (agentkit-gate), assembled by
// agentkit-runtime. It streams the answer, keeps history, and prompts for approval before a guarded
// tool (notify_user) runs.
//
// Run it from the repo root (reads OPENAI_BASE_URL / OPENAI_API_KEY / OPENAI_MODEL, loads .env):
//
//	go run ./agentkit-example
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/agentkit/openai"
	"github.com/efuturetoday/nocturn/agentkit/runtime"
)

// netKind is the gate Kind resolve_host checks with the host as Target. A consumer names its own
// Kinds; the gate knows none.
const netKind = "net"

func main() {
	loadDotEnv(".env")

	baseURL := os.Getenv("OPENAI_BASE_URL")
	apiKey := os.Getenv("OPENAI_API_KEY")
	model := os.Getenv("OPENAI_MODEL")
	if model == "" {
		model = "auto"
	}
	if baseURL == "" && apiKey == "" {
		fmt.Fprintln(os.Stderr, "set OPENAI_BASE_URL / OPENAI_API_KEY / OPENAI_MODEL (or a .env)")
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	// One stdin reader, shared by the chat loop and the approval prompt (never concurrent: a turn
	// blocks the input loop, so stdin is free while the approver asks).
	stdin := bufio.NewReader(os.Stdin)

	llm := openai.New(baseURL, apiKey, model,
		openai.WithEffort(agentkit.Effort(os.Getenv("OPENAI_REASONING_EFFORT"))),
	)

	toolset, err := buildTools(llm)
	if err != nil {
		fmt.Fprintln(os.Stderr, "tools:", err)
		os.Exit(1)
	}
	skills, err := buildSkills()
	if err != nil {
		fmt.Fprintln(os.Stderr, "skills:", err)
		os.Exit(1)
	}

	// notify_user (name) and the "net" host axis ask the human, remembered for the session; every
	// other tool runs free. Each Ask states its Recall explicitly — that is the whole point of the gate.
	policy := gate.PolicyFunc(func(_ context.Context, a gate.Action) gate.Ruling {
		switch a.Kind {
		case "notify_user", netKind:
			return gate.AskWith(gate.RecallSession)
		default:
			return gate.Allowed()
		}
	})

	rt := runtime.New(llm,
		runtime.WithTools(toolset),
		runtime.WithSkills(skills),
		runtime.WithGate(policy, gate.NewMemGrants(), &consoleApprover{in: stdin}),
		runtime.WithSession(
			agentkit.WithSystem("You are a concise, helpful assistant. Use tools when useful, call "+
				"skill_load for skills, delegate poetry to the poet sub-agent, and notify_user to ping the user."),
			agentkit.WithTokenizer(agentkit.ApproxTokenizer()),
			agentkit.WithTimeout(2*time.Minute),
		),
	)

	sess := rt.Session(ctx)
	defer sess.Close()

	turnDone := make(chan struct{}, 1)
	go func() {
		for ev := range sess.Subscribe() {
			switch e := ev.(type) {
			case agentkit.Token:
				if e.Frame == 0 {
					fmt.Print(e.Text)
				} else {
					fmt.Printf("\033[36m%s\033[0m", e.Text) // sub-agent output, cyan
				}
			case agentkit.Thinking:
				fmt.Printf("\033[2m%s\033[0m", e.Text)
			case agentkit.ToolStart:
				fmt.Printf("\n  → %s(%s)\n", e.Tool, e.Args)
			case agentkit.ToolEnd:
				if e.Err != nil {
					fmt.Printf("  ← %s: %v\n", e.Tool, e.Err)
				}
			case agentkit.TurnEnd:
				if e.Err != nil {
					fmt.Printf("\n[stopped: %v]", e.Err)
				}
				fmt.Printf("\n[tokens: %d]\n", e.Tokens.Total)
				select {
				case turnDone <- struct{}{}:
				default:
				}
			}
		}
	}()

	fmt.Printf("agentkit chat (model %q) — tools: current_time, add, resolve_host, poet, notify_user · skill: haiku · /quit\n", model)
	for {
		fmt.Print("\n> ")
		line, err := stdin.ReadString('\n')
		if err != nil {
			return // EOF
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if line == "/quit" || line == "/exit" {
			return
		}
		sess.Submit(agentkit.Input{Text: line})
		select {
		case <-turnDone:
		case <-ctx.Done():
			return
		}
	}
}

// consoleApprover asks for approval on the terminal, sharing the chat's stdin reader.
type consoleApprover struct {
	in *bufio.Reader
}

var _ gate.Approver = (*consoleApprover)(nil)

func (c *consoleApprover) Ask(_ context.Context, a gate.Action, ceiling gate.Recall, suggest []gate.Grant) (bool, gate.Grant, gate.Recall, error) {
	exact := gate.Grant{Kind: a.Kind, Target: a.Target}
	// Offer only what the ceiling allows. "o=once" is RecallNever and therefore always there, which
	// is what keeps a capped action approvable at all — dropping session and always without it would
	// leave refusal as the only answer.
	session, sessionOK := gate.Offerable(gate.RecallSession, ceiling, false)
	always, alwaysOK := gate.Offerable(gate.RecallAlways, ceiling, false)

	fmt.Print("\n  [approve] " + a.Kind)
	if a.Target != "" {
		fmt.Print(" → " + a.Target)
	}
	fmt.Print(" ? [o=once")
	if sessionOK {
		fmt.Print(" / y=session")
	}
	if alwaysOK {
		fmt.Print(" / a=always")
	}
	widenings := make([]gate.Grant, 0, len(suggest))
	recalls := make([]gate.Recall, 0, len(suggest))
	for _, s := range suggest { // widenings proposed by the tool
		recall, ok := gate.Offerable(gate.RecallAlways, ceiling, true)
		if !ok {
			continue
		}
		widenings = append(widenings, s)
		recalls = append(recalls, recall)
		fmt.Printf(" / %d=%s %s", len(widenings), recallWord(recall), s.Target)
	}
	fmt.Print(" / N] ")

	line, _ := c.in.ReadString('\n')
	switch choice := strings.ToLower(strings.TrimSpace(line)); choice {
	case "o":
		return true, exact, gate.RecallNever, nil
	case "y":
		if sessionOK {
			return true, exact, session, nil
		}
	case "a":
		if alwaysOK {
			return true, exact, always, nil
		}
	default:
		if n, err := strconv.Atoi(choice); err == nil && n >= 1 && n <= len(widenings) {
			return true, widenings[n-1], recalls[n-1], nil
		}
	}
	return false, gate.Grant{}, gate.RecallNever, nil
}

// recallWord labels an answer with what it actually does, so a clamped widening does not say
// "always" while lasting only until the process exits.
func recallWord(r gate.Recall) string {
	switch r {
	case gate.RecallAlways:
		return "always"
	case gate.RecallSession:
		return "session"
	default:
		return "once"
	}
}

// buildTools defines plain tools, a guarded tool, and a sub-agent exposed as a tool.
func buildTools(llm agentkit.LLM) (agentkit.ToolSet, error) {
	timeTool, err := agentkit.NewTool("current_time", "Return the current local time.",
		func(context.Context, string) (string, error) {
			return time.Now().Format(time.RFC1123), nil
		})
	if err != nil {
		return nil, err
	}

	addTool, err := agentkit.NewTool("add", "Add two numbers a and b.",
		func(_ context.Context, args string) (string, error) {
			var in struct {
				A float64 `json:"a"`
				B float64 `json:"b"`
			}
			if err := json.Unmarshal([]byte(args), &in); err != nil {
				return "", fmt.Errorf("invalid arguments: %w", err)
			}
			return strconv.FormatFloat(in.A+in.B, 'f', -1, 64), nil
		},
		agentkit.WithSchema(agentkit.Object(
			agentkit.Prop("a", agentkit.Number("first addend")),
			agentkit.Prop("b", agentkit.Number("second addend")),
		).Require("a", "b")),
	)
	if err != nil {
		return nil, err
	}

	notifyTool, err := agentkit.NewTool("notify_user", "Send a short notification to the user.",
		func(_ context.Context, args string) (string, error) {
			var in struct {
				Message string `json:"message"`
			}
			if err := json.Unmarshal([]byte(args), &in); err != nil {
				return "", fmt.Errorf("invalid arguments: %w", err)
			}
			fmt.Printf("\n  📣 %s\n", in.Message)
			return "delivered", nil
		},
		agentkit.WithSchema(agentkit.Object(
			agentkit.Prop("message", agentkit.String("the message to show the user")),
		).Require("message")),
	)
	if err != nil {
		return nil, err
	}

	poet := agentkit.Agent{
		Name:         "poet",
		Instructions: "You are a poet. Reply with a single short, vivid poem about the given topic. No preamble.",
	}
	poetTool := agentkit.AgentTool(poet, llm, nil)

	// resolve_host reaches a target, so besides the name check every call gets, it checks the gate on
	// that target itself: Kind "net", Target the host. What a remembered pattern covers is the grant
	// store's; MemGrants matches exactly ("*" any). A policy with richer target semantics offers its
	// own widenings with its Ask, e.g. "*.example.com" over subdomains.
	resolveTool, err := agentkit.NewTool("resolve_host", "Resolve a hostname to its IP addresses.",
		func(ctx context.Context, args string) (string, error) {
			var in struct {
				Host string `json:"host"`
			}
			if err := json.Unmarshal([]byte(args), &in); err != nil {
				return "", fmt.Errorf("invalid arguments: %w", err)
			}
			if in.Host == "" {
				return "", errors.New("missing required field: host")
			}
			if err := gate.Check(ctx, gate.Action{Kind: netKind, Target: in.Host}); err != nil {
				return "", err
			}
			addrs, err := net.DefaultResolver.LookupHost(ctx, in.Host)
			if err != nil {
				return "", err
			}
			return strings.Join(addrs, ", "), nil
		},
		agentkit.WithSchema(agentkit.Object(
			agentkit.Prop("host", agentkit.String("the hostname to resolve, e.g. example.com")),
		).Require("host")),
	)
	if err != nil {
		return nil, err
	}

	return agentkit.NewToolSet(timeTool, addTool, notifyTool, resolveTool, poetTool)
}

// buildSkills defines one progressive-disclosure skill the model can load on demand.
func buildSkills() (agentkit.SkillSet, error) {
	return agentkit.NewSkillSet(agentkit.Skill{
		Name:        "haiku",
		Description: "How to write a haiku. Load this when the user asks for a haiku or a Japanese poem.",
		Body:        "A haiku is three lines of 5, 7, and 5 syllables. Keep it about nature or a season. No title.",
	})
}

// loadDotEnv loads KEY=VALUE lines from path into the environment (existing vars win). A missing file
// is ignored. Minimal, stdlib-only — the example pulls no config dependency.
func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if os.Getenv(k) == "" {
			_ = os.Setenv(k, v)
		}
	}
	_ = sc.Err() // best-effort .env load
}

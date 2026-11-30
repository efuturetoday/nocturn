package agentkit_test

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
)

// Tool-bus behaviour over the public API. The ctx-carried id/frame plumbing (nextCallID, withCounter,
// withFrame, truncateChars) is exercised same-package in tool_internal_test.go.

func TestToolSet_Call_AssignsFreshID(t *testing.T) {
	set := newSet(t, echoTool(t, "echo", "R"))
	cs := &captureSink{}
	ctx := agentkit.WithSink(context.Background(), cs.fn())
	// Two sequential tool-call steps → ids 1 then 2 (monotonic from the ctx counter installed by Once).
	llm := &stepLLM{steps: []agentkit.Step{
		callStep("a", "echo", "{}"),
		callStep("b", "echo", "{}"),
		answerStep("done"),
	}}
	if _, err := agentkit.Once(ctx, llm, "go", agentkit.WithTools(set)); err != nil {
		t.Fatalf("Once err = %v", err)
	}
	starts := toolStartEvents(cs.all())
	if len(starts) != 2 || starts[0].ID != 1 || starts[1].ID != 2 {
		t.Fatalf("ToolStart ids = %v, want [1 2]", starts)
	}
}

func TestToolSet_Call_EmitsStartEnd_FrameIsParent(t *testing.T) {
	set := newSet(t, echoTool(t, "echo", "R"))
	cs := &captureSink{}
	ctx := agentkit.WithSink(context.Background(), cs.fn())
	llm := &stepLLM{steps: []agentkit.Step{callStep("a", "echo", "{}"), answerStep("done")}}
	if _, err := agentkit.Once(ctx, llm, "go", agentkit.WithTools(set)); err != nil {
		t.Fatalf("Once err = %v", err)
	}
	starts, ends := toolStartEvents(cs.all()), toolEndEvents(cs.all())
	if len(starts) != 1 || starts[0].Frame != 0 || starts[0].ID != 1 {
		t.Fatalf("ToolStart = %+v, want {Frame:0 ID:1}", starts)
	}
	if len(ends) != 1 || ends[0].Frame != 0 || ends[0].ID != 1 {
		t.Fatalf("ToolEnd = %+v, want {Frame:0 ID:1}", ends)
	}
}

func TestToolSet_Call_ChildFrameNests(t *testing.T) {
	// The tool reads FrameFrom(ctx): it must equal its OWN call id, since it runs under withFrame(id).
	probe := newTool(t, "probe", func(ctx context.Context, _ string) (string, error) {
		return strconv.FormatUint(agentkit.FrameFrom(ctx), 10), nil
	})
	set := newSet(t, probe)
	store := &fakeStore{}
	llm := &stepLLM{steps: []agentkit.Step{callStep("a", "probe", "{}"), answerStep("done")}}
	if _, err := agentkit.Once(context.Background(), llm, "go",
		agentkit.WithTools(set), agentkit.WithStore(store, "s")); err != nil {
		t.Fatalf("Once err = %v", err)
	}
	if c := toolResult(t, store.history()).Content; c != "1" {
		t.Fatalf("FrameFrom inside tool = %q, want its own call id 1", c)
	}
}

func TestToolSet_Call_UnknownTool_NonFatalError(t *testing.T) {
	set := newSet(t, echoTool(t, "known", "R"))
	cs := &captureSink{}
	ctx := agentkit.WithSink(context.Background(), cs.fn())
	out, err := set.Call(ctx, "missing", "{}")
	if out != "" || err == nil || !strings.Contains(err.Error(), `unknown tool "missing"`) {
		t.Fatalf("Call = (%q, %v), want unknown-tool error", out, err)
	}
	if ev := cs.all(); len(ev) != 0 {
		t.Fatalf("emitted %d events for an unknown tool, want none", len(ev))
	}
}

func TestToolSet_Call_DurationExcludesApprovalWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tool := newTool(t, "slow", func(ctx context.Context, _ string) (string, error) {
			time.Sleep(10 * time.Millisecond) // active work
			resume := agentkit.Pause(ctx)
			time.Sleep(200 * time.Millisecond) // out-of-band approval wait — must be excluded
			resume()
			time.Sleep(10 * time.Millisecond) // more active work
			return "ok", nil
		})
		set := newSet(t, tool)
		cs := &captureSink{}
		ctx := agentkit.WithSink(context.Background(), cs.fn())
		llm := &stepLLM{steps: []agentkit.Step{callStep("a", "slow", "{}"), answerStep("done")}}
		if _, err := agentkit.Once(ctx, llm, "go", agentkit.WithTools(set)); err != nil {
			t.Fatalf("Once err = %v", err)
		}
		ends := toolEndEvents(cs.all())
		if len(ends) != 1 {
			t.Fatalf("ToolEnd events = %d, want 1", len(ends))
		}
		if d := ends[0].Duration; d >= 200*time.Millisecond {
			t.Fatalf("ToolEnd.Duration = %v, want it to exclude the 200ms approval wait", d)
		}
	})
}

func TestFrameFrom_TopLevelZero(t *testing.T) {
	if got := agentkit.FrameFrom(context.Background()); got != 0 {
		t.Fatalf("FrameFrom(bg) = %d, want 0", got)
	}
}

func TestNewTool_ValidatesName(t *testing.T) {
	long := strings.Repeat("a", 65)
	tests := []struct {
		name    string
		toolNam string
		wantErr bool
	}{
		{"valid", "read_file-1", false},
		{"empty", "", true},
		{"too long", long, true},
		{"bad char", "bad name!", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := agentkit.NewTool(tt.toolNam, "desc",
				func(context.Context, string) (string, error) { return "", nil })
			if (err != nil) != tt.wantErr {
				t.Fatalf("NewTool(%q) err = %v, wantErr %v", tt.toolNam, err, tt.wantErr)
			}
		})
	}
}

func TestNewTool_NilFunc_Error(t *testing.T) {
	if _, err := agentkit.NewTool("ok", "desc", nil); err == nil {
		t.Fatal("NewTool with nil func: err = nil, want error")
	}
}

func TestNewToolSet_DuplicateName_Error(t *testing.T) {
	if _, err := agentkit.NewToolSet(echoTool(t, "dup", "1"), echoTool(t, "dup", "2")); err == nil {
		t.Fatal("duplicate tool name: err = nil, want error")
	}
}

func TestNewToolSet_NilTool_Error(t *testing.T) {
	if _, err := agentkit.NewToolSet(echoTool(t, "ok", "1"), nil); err == nil {
		t.Fatal("nil tool: err = nil, want error")
	}
}

func TestNewToolSet_InvalidSpec_Error(t *testing.T) {
	bad := badSpecTool{name: "bad name!"}
	if _, err := agentkit.NewToolSet(bad); err == nil {
		t.Fatal("invalid spec: err = nil, want error")
	}
}

func TestToolSet_Specs_SortedByName(t *testing.T) {
	set := newSet(t, echoTool(t, "charlie", "c"), echoTool(t, "alpha", "a"), echoTool(t, "bravo", "b"))
	specs := set.Specs()
	got := make([]string, len(specs))
	for i, s := range specs {
		got[i] = s.Name
	}
	want := []string{"alpha", "bravo", "charlie"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Specs order = %v, want %v", got, want)
		}
	}
}

func TestToolSet_Select_ReturnsSubsetCopy(t *testing.T) {
	set := newSet(t, echoTool(t, "keep", "k"), echoTool(t, "drop", "d"))
	sub := set.Select(func(name string) bool { return name == "keep" })

	if _, err := sub.Call(context.Background(), "drop", "{}"); err == nil {
		t.Fatal("dropped tool reachable in subset; want unknown-tool error")
	}
	// The original is unchanged — a subset cannot widen the parent.
	if _, err := set.Call(context.Background(), "drop", "{}"); err != nil {
		t.Fatalf("Select mutated the original set: %v", err)
	}
}

func TestFuncTool_Call_MaxCharsTruncation(t *testing.T) {
	t.Run("success path truncates to rune limit", func(t *testing.T) {
		tool := newTool(t, "big", func(context.Context, string) (string, error) {
			return "héllo", nil
		}, agentkit.WithMaxChars(3))
		out, err := tool.Call(context.Background(), "{}")
		if err != nil {
			t.Fatalf("Call err = %v", err)
		}
		if out != "hél" {
			t.Fatalf("truncated = %q, want %q", out, "hél")
		}
	})

	t.Run("error path returns raw output untruncated", func(t *testing.T) {
		tool := newTool(t, "big", func(context.Context, string) (string, error) {
			return "raw long output", errors.New("boom")
		}, agentkit.WithMaxChars(3))
		out, err := tool.Call(context.Background(), "{}")
		if err == nil {
			t.Fatal("want error")
		}
		if out != "raw long output" {
			t.Fatalf("error-path output = %q, want it raw/untruncated", out)
		}
	})
}

func TestToolSpec_Validate_DescriptionLengthNotEnforced(t *testing.T) {
	spec := agentkit.ToolSpec{Name: "ok", Description: strings.Repeat("x", agentkit.MaxToolDescLen+100)}
	if err := spec.Validate(); err != nil {
		t.Fatalf("Validate over-long description = %v, want nil (length is advisory)", err)
	}
}

func TestToolSet_Call_ToolErrorPropagatedOnToolEnd(t *testing.T) {
	tool := newTool(t, "boom", func(context.Context, string) (string, error) {
		return "", errors.New("kaput")
	})
	set := newSet(t, tool)
	cs := &captureSink{}
	ctx := agentkit.WithSink(context.Background(), cs.fn())
	_, err := set.Call(ctx, "boom", "{}")
	if err == nil {
		t.Fatal("Call err = nil, want the tool error propagated")
	}
	ends := toolEndEvents(cs.all())
	if len(ends) != 1 || ends[0].Err == nil {
		t.Fatalf("ToolEnd = %+v, want Err set", ends)
	}
}

// A CallGuard on ctx is asked before the tool runs; its refusal is the call's error and the tool does
// not run. The refusal still shows as a ToolEnd, so a client sees the call that was refused.
func TestToolSet_Call_CallGuardRefuses(t *testing.T) {
	var ran bool
	set := newSet(t, newTool(t, "act", func(context.Context, string) (string, error) {
		ran = true
		return "done", nil
	}))
	refused := errors.New("refused")
	var asked string
	cs := &captureSink{}
	ctx := agentkit.WithSink(context.Background(), cs.fn())
	ctx = agentkit.WithCallGuard(ctx, func(_ context.Context, name string) error {
		asked = name
		return refused
	})
	if _, err := set.Call(ctx, "act", "{}"); !errors.Is(err, refused) {
		t.Fatalf("Call err = %v, want the guard's refusal", err)
	}
	if ran || asked != "act" {
		t.Fatalf("ran = %v, asked = %q; want not run, asked about act", ran, asked)
	}
	if ends := toolEndEvents(cs.all()); len(ends) != 1 || !errors.Is(ends[0].Err, refused) {
		t.Fatalf("ToolEnd = %+v, want the refusal", ends)
	}
}

// The guard rides the ctx, so a nested call (a tool calling the set again, as code_run does) meets it
// too; a nil guard removes it.
func TestToolSet_Call_CallGuardRidesTheCtx(t *testing.T) {
	var inner agentkit.ToolSet
	var names []string
	outer := newTool(t, "outer", func(ctx context.Context, _ string) (string, error) {
		return inner.Call(ctx, "leaf", "{}")
	})
	leaf := newTool(t, "leaf", func(context.Context, string) (string, error) { return "leaf", nil })
	inner = newSet(t, leaf)
	set := newSet(t, outer)
	ctx := agentkit.WithCallGuard(context.Background(), func(_ context.Context, name string) error {
		names = append(names, name)
		return nil
	})
	if out, err := set.Call(ctx, "outer", "{}"); err != nil || out != "leaf" {
		t.Fatalf("Call = %q, %v", out, err)
	}
	if strings.Join(names, ",") != "outer,leaf" {
		t.Fatalf("guard asked about %v, want outer then leaf", names)
	}
	names = nil
	if _, err := set.Call(agentkit.WithCallGuard(ctx, nil), "outer", "{}"); err != nil || len(names) != 0 {
		t.Fatalf("a nil guard still asked: %v, %v", names, err)
	}
}

// A ResultFilter on ctx rewrites what the tool produced, for the caller and for ToolEnd alike.
func TestToolSet_Call_ResultFilterRewrites(t *testing.T) {
	set := newSet(t,
		newTool(t, "say", func(context.Context, string) (string, error) { return "the secret is S3CR3T", nil }),
		newTool(t, "fail", func(context.Context, string) (string, error) { return "", errors.New("echo S3CR3T") }),
	)
	cs := &captureSink{}
	ctx := agentkit.WithSink(context.Background(), cs.fn())
	ctx = agentkit.WithResultFilter(ctx, func(_ context.Context, _ string, out string, err error) (string, error) {
		out = strings.ReplaceAll(out, "S3CR3T", "[REDACTED]")
		if err != nil {
			err = errors.New(strings.ReplaceAll(err.Error(), "S3CR3T", "[REDACTED]"))
		}
		return out, err
	})

	out, err := set.Call(ctx, "say", "{}")
	if err != nil || out != "the secret is [REDACTED]" {
		t.Fatalf("Call = %q, %v", out, err)
	}
	if _, err := set.Call(ctx, "fail", "{}"); err == nil || strings.Contains(err.Error(), "S3CR3T") {
		t.Fatalf("error = %v, want it filtered", err)
	}
	for _, e := range toolEndEvents(cs.all()) {
		if strings.Contains(e.Result, "S3CR3T") || (e.Err != nil && strings.Contains(e.Err.Error(), "S3CR3T")) {
			t.Fatalf("ToolEnd carries the unfiltered result: %+v", e)
		}
	}
}

// A refused call never ran, so there is nothing to filter: the filter is not asked.
func TestToolSet_Call_ResultFilterSkippedWhenRefused(t *testing.T) {
	set := newSet(t, echoTool(t, "echo", "R"))
	var filtered bool
	ctx := agentkit.WithCallGuard(context.Background(), func(context.Context, string) error { return errors.New("no") })
	ctx = agentkit.WithResultFilter(ctx, func(_ context.Context, _ string, out string, err error) (string, error) {
		filtered = true
		return out, err
	})
	if _, err := set.Call(ctx, "echo", "{}"); err == nil || filtered {
		t.Fatalf("err = %v, filtered = %v; want refused and unfiltered", err, filtered)
	}
}

func TestFilterResult_NoFilterIsIdentity(t *testing.T) {
	boom := errors.New("boom")
	if out, err := agentkit.FilterResult(context.Background(), "x", "out", boom); out != "out" || err != boom {
		t.Fatalf("FilterResult = %q, %v", out, err)
	}
}

// An unknown name is answered with the names that exist, so the model can correct itself; a large
// set is cut off with a count, and an empty one says so.
func TestToolSet_Call_UnknownToolListsTheAvailable(t *testing.T) {
	set := newSet(t, echoTool(t, "beta", "R"), echoTool(t, "alpha", "R"))
	_, err := set.Call(context.Background(), "gamma", "{}")
	if err == nil || !strings.Contains(err.Error(), "available: alpha, beta") {
		t.Fatalf("err = %v, want the available tools, sorted", err)
	}

	var many []agentkit.Tool
	for i := range 45 {
		many = append(many, echoTool(t, fmt.Sprintf("tool_%02d", i), "R"))
	}
	_, err = newSet(t, many...).Call(context.Background(), "nope", "{}")
	if err == nil || !strings.Contains(err.Error(), "tool_39") || strings.Contains(err.Error(), "tool_40") || !strings.Contains(err.Error(), "and 5 more") {
		t.Fatalf("err = %v, want 40 names and a count of the rest", err)
	}

	_, err = agentkit.ToolSet{}.Call(context.Background(), "x", "{}")
	if err == nil || !strings.Contains(err.Error(), "no tools are available") {
		t.Fatalf("err = %v, want the empty-set message", err)
	}
}

// --- local helpers ---

// badSpecTool is a Tool whose Spec is invalid — used to exercise NewToolSet's validation.
type badSpecTool struct{ name string }

func (b badSpecTool) Spec() agentkit.ToolSpec { return agentkit.ToolSpec{Name: b.name} }
func (b badSpecTool) Call(context.Context, string) (string, error) {
	return "", nil
}

// A tool sees its own name on the ctx while it runs, and a tool it calls sees that one's.
func TestToolSet_Call_CallingTool(t *testing.T) {
	var inner, outer string
	in, err := agentkit.NewTool("inner", "", func(ctx context.Context, _ string) (string, error) {
		inner = agentkit.CallingTool(ctx)
		return "", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	inSet, err := agentkit.NewToolSet(in)
	if err != nil {
		t.Fatal(err)
	}
	out, err := agentkit.NewTool("outer", "", func(ctx context.Context, _ string) (string, error) {
		outer = agentkit.CallingTool(ctx)
		return inSet.Call(ctx, "inner", "{}")
	})
	if err != nil {
		t.Fatal(err)
	}
	set, err := agentkit.NewToolSet(out)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := set.Call(context.Background(), "outer", "{}"); err != nil {
		t.Fatal(err)
	}
	if outer != "outer" || inner != "inner" {
		t.Fatalf("CallingTool: outer saw %q, inner %q", outer, inner)
	}
	if got := agentkit.CallingTool(context.Background()); got != "" {
		t.Fatalf("CallingTool outside a call = %q, want empty", got)
	}
}

// A tool sees the arguments of its own call on the ctx while it runs.
func TestToolSet_Call_CallArgs(t *testing.T) {
	var seen string
	tool, err := agentkit.NewTool("t", "", func(ctx context.Context, _ string) (string, error) {
		seen = agentkit.CallArgs(ctx)
		return "", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	set, err := agentkit.NewToolSet(tool)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := set.Call(context.Background(), "t", `{"a":1}`); err != nil {
		t.Fatal(err)
	}
	if seen != `{"a":1}` {
		t.Fatalf("CallArgs = %q, want the call's arguments", seen)
	}
	if got := agentkit.CallArgs(context.Background()); got != "" {
		t.Fatalf("CallArgs outside a call = %q, want empty", got)
	}
}

// noted is a tool of a family that brings a note for the system prompt.
type noted struct {
	agentkit.Tool
	note string
}

func (n noted) PromptNote() string { return n.note }

// A family says its note once, a tool without one says nothing, and a set without the family has no
// note: what the prompt says follows what is offered.
func TestToolSet_PromptNotes_OncePerFamily(t *testing.T) {
	set := newSet(t,
		noted{echoTool(t, "show_b", "R"), "show through the tools"},
		noted{echoTool(t, "show_a", "R"), "show through the tools"},
		noted{echoTool(t, "mail", "R"), "mail is slow"},
		echoTool(t, "echo", "R"),
	)
	if got := set.PromptNotes(); strings.Join(got, "|") != "mail is slow|show through the tools" {
		t.Fatalf("PromptNotes = %q, want each family's note once, by tool name", got)
	}
	if got := set.Select(func(n string) bool { return n == "echo" }).PromptNotes(); got != nil {
		t.Fatalf("PromptNotes of a set without the families = %q, want none", got)
	}
}

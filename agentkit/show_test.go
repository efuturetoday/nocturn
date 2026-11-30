package agentkit_test

import (
	"context"
	"errors"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
)

func TestShow_OutsideACall_IsRefused(t *testing.T) {
	if agentkit.Show(context.Background(), agentkit.Block{Kind: "chart"}) {
		t.Fatal("Show outside a tool call = true, want false: nobody could see the block")
	}
}

func TestShow_RidesTheCallsToolEnd_NotTheModel(t *testing.T) {
	chart := agentkit.Block{Kind: "chart", Title: "Rain", Body: `{"mark":"bar"}`}
	shower := newTool(t, "show", func(ctx context.Context, _ string) (string, error) {
		if !agentkit.Show(ctx, chart) {
			return "", errors.New("not shown")
		}
		return "shown", nil
	})
	cs := &captureSink{}
	store := &fakeStore{}
	llm := &stepLLM{steps: []agentkit.Step{callStep("a", "show", "{}"), answerStep("done")}}
	ctx := agentkit.WithSink(context.Background(), cs.fn())
	if _, err := agentkit.Once(ctx, llm, "go", agentkit.WithTools(newSet(t, shower)), agentkit.WithStore(store, "s")); err != nil {
		t.Fatalf("Once err = %v", err)
	}
	ends := toolEndEvents(cs.all())
	if len(ends) != 1 || len(ends[0].Blocks) != 1 || ends[0].Blocks[0] != chart {
		t.Fatalf("ToolEnd blocks = %+v, want the one chart", ends)
	}
	if c := toolResult(t, store.history()).Content; c != "shown" {
		t.Fatalf("tool result = %q, want only the confirmation", c)
	}
}

func TestShow_NestedCall_ShowsOnItsOwnToolEnd(t *testing.T) {
	inner := newTool(t, "inner", func(ctx context.Context, _ string) (string, error) {
		agentkit.Show(ctx, agentkit.Block{Kind: "table", Body: "{}"})
		return "ok", nil
	})
	var set agentkit.ToolSet
	outer := newTool(t, "outer", func(ctx context.Context, _ string) (string, error) {
		return set.Call(ctx, "inner", "{}")
	})
	set = newSet(t, inner, outer)
	cs := &captureSink{}
	ctx := agentkit.WithSink(context.Background(), cs.fn())
	llm := &stepLLM{steps: []agentkit.Step{callStep("a", "outer", "{}"), answerStep("done")}}
	if _, err := agentkit.Once(ctx, llm, "go", agentkit.WithTools(set)); err != nil {
		t.Fatalf("Once err = %v", err)
	}
	for _, e := range toolEndEvents(cs.all()) {
		want := 0
		if e.Tool == "inner" {
			want = 1
		}
		if len(e.Blocks) != want {
			t.Errorf("%s ToolEnd blocks = %d, want %d (a block belongs to the call that showed it)", e.Tool, len(e.Blocks), want)
		}
	}
}

func TestShow_FailedCall_ShowsNothing(t *testing.T) {
	failing := newTool(t, "show", func(ctx context.Context, _ string) (string, error) {
		agentkit.Show(ctx, agentkit.Block{Kind: "chart"})
		return "", errors.New("spec refused")
	})
	cs := &captureSink{}
	ctx := agentkit.WithSink(context.Background(), cs.fn())
	llm := &stepLLM{steps: []agentkit.Step{callStep("a", "show", "{}"), answerStep("done")}}
	if _, err := agentkit.Once(ctx, llm, "go", agentkit.WithTools(newSet(t, failing))); err != nil {
		t.Fatalf("Once err = %v", err)
	}
	if ends := toolEndEvents(cs.all()); len(ends) != 1 || ends[0].Blocks != nil {
		t.Fatalf("ToolEnd of a failed call = %+v, want no blocks", ends)
	}
}

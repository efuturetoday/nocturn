package agentkit_test

import (
	"context"
	"slices"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
)

// refsOf is the refs of images, in order.
func refsOf(images []agentkit.Image) []string {
	out := make([]string, 0, len(images))
	for _, im := range images {
		out = append(out, im.Ref)
	}
	return out
}

func TestAttachImages_RideOnTheResultMessageAndTheToolEnd(t *testing.T) {
	var seen []string
	draw := newTool(t, "draw", func(ctx context.Context, _ string) (string, error) {
		seen = refsOf(agentkit.ConversationImages(ctx))
		if !agentkit.AttachImages(ctx, img("made")) {
			t.Error("AttachImages inside a turn's call kept nothing")
		}
		return "drawn", nil
	})
	store := agentkit.NewMemStore()
	llm := &stepLLM{steps: []agentkit.Step{callStep("c1", "draw", "{}"), answerStep("here")}}
	media := &mediaLoader{blobs: map[string][]byte{"in": {1}, "made": {2}}}
	s, sub := newSession(t, llm, agentkit.WithTools(newSet(t, draw)), agentkit.WithStore(store, "s"), agentkit.WithMedia(media.load, 4))
	s.Submit(agentkit.Input{Text: "draw", Images: []agentkit.Image{img("in")}})
	end, events := nextTurnEnd(t, sub)
	if end.Err != nil {
		t.Fatalf("turn: %v", end.Err)
	}
	if !slices.Equal(seen, []string{"in"}) {
		t.Fatalf("the tool saw %v of the conversation, want [in]", seen)
	}
	ends := toolEndEvents(events)
	if len(ends) != 1 || !slices.Equal(refsOf(ends[0].Images), []string{"made"}) {
		t.Fatalf("ToolEnd images %+v, want [made]", ends)
	}
	kept, _ := store.Load("s")
	i := slices.IndexFunc(kept, func(m agentkit.Message) bool { return m.Role == agentkit.RoleTool })
	if i < 0 || !slices.Equal(refsOf(kept[i].Images), []string{"made"}) || kept[i].Images[0].Data != nil {
		t.Fatalf("tool result %+v, want the made image by reference", kept)
	}
	// The rest of the turn shows the made image as a note; the next turn loads it like any other.
	if refs, notes := sent(llm.convAt(1)); !slices.Equal(refs, []string{"in"}) || notes != 1 {
		t.Fatalf("the second round sent %v and %d notes, want in and a note for made", refs, notes)
	}
	s.Submit(agentkit.Input{Text: "again"})
	if end, _ := nextTurnEnd(t, sub); end.Err != nil {
		t.Fatalf("turn: %v", end.Err)
	}
	if refs, _ := sent(llm.convAt(2)); !slices.Equal(refs, []string{"in", "made"}) {
		t.Fatalf("the next turn sent %v, want in and made", refs)
	}
}

func TestAttachImages_ANestedCallsImagesReachTheOuterCall(t *testing.T) {
	inner := newTool(t, "inner", func(ctx context.Context, _ string) (string, error) {
		agentkit.AttachImages(ctx, img("deep"))
		return "", nil
	})
	inners := newSet(t, inner)
	outer := newTool(t, "outer", func(ctx context.Context, _ string) (string, error) {
		return inners.Call(ctx, "inner", "{}")
	})
	llm := &stepLLM{steps: []agentkit.Step{callStep("c1", "outer", "{}"), answerStep("done")}}
	s, sub := newSession(t, llm, agentkit.WithTools(newSet(t, outer)))
	s.Submit(agentkit.Input{Text: "go"})
	_, events := nextTurnEnd(t, sub)
	for _, e := range toolEndEvents(events) {
		if !slices.Equal(refsOf(e.Images), []string{"deep"}) {
			t.Fatalf("%s ended with %v, want [deep] on both calls", e.Tool, refsOf(e.Images))
		}
	}
	conv := llm.convAt(1)
	if got := refsOf(conv[len(conv)-1].Images); !slices.Equal(got, []string{"deep"}) {
		t.Fatalf("the outer call's result carries %v, want [deep]", got)
	}
}

func TestAttachImages_OutsideATurnNothingKeepsThem(t *testing.T) {
	var can, kept bool
	tool := newTool(t, "draw", func(ctx context.Context, _ string) (string, error) {
		can, kept = agentkit.CanAttachImages(ctx), agentkit.AttachImages(ctx, img("lost"))
		return "", nil
	})
	if _, err := newSet(t, tool).Call(context.Background(), "draw", "{}"); err != nil {
		t.Fatal(err)
	}
	if can || kept {
		t.Fatalf("CanAttachImages %v, AttachImages %v outside a turn; want both false", can, kept)
	}
	if len(agentkit.ConversationImages(context.Background())) != 0 {
		t.Fatal("a ctx without a turn has conversation images")
	}
}

func TestConversationImages_NewestFirst(t *testing.T) {
	store := agentkit.NewMemStore()
	history := []agentkit.Message{
		{Role: agentkit.RoleUser, Content: "one", Images: []agentkit.Image{img("a"), img("b")}},
		{Role: agentkit.RoleAssistant, Content: "", ToolCalls: []agentkit.ToolCall{{ID: "x", Tool: "draw", Args: "{}"}}},
		{Role: agentkit.RoleTool, ToolCallID: "x", Content: "ok", Images: []agentkit.Image{img("c")}},
		{Role: agentkit.RoleAssistant, Content: "ok"},
	}
	if err := store.Save("s", history); err != nil {
		t.Fatal(err)
	}
	var seen []string
	look := newTool(t, "look", func(ctx context.Context, _ string) (string, error) {
		seen = refsOf(agentkit.ConversationImages(ctx))
		return "", nil
	})
	llm := &stepLLM{steps: []agentkit.Step{callStep("c1", "look", "{}"), answerStep("done")}}
	media := &mediaLoader{blobs: map[string][]byte{"d": {1}}}
	s, sub := newSession(t, llm, agentkit.WithTools(newSet(t, look)), agentkit.WithStore(store, "s"), agentkit.WithMedia(media.load, 0))
	s.Submit(agentkit.Input{Text: "two", Images: []agentkit.Image{img("d")}})
	if end, _ := nextTurnEnd(t, sub); end.Err != nil {
		t.Fatalf("turn: %v", end.Err)
	}
	if !slices.Equal(seen, []string{"d", "c", "b", "a"}) {
		t.Fatalf("conversation images %v, want d c b a", seen)
	}
}

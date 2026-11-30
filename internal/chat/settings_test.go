package chat_test

import (
	"context"
	"slices"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/runtime"
	"github.com/efuturetoday/nocturn/internal/chat"
)

func TestStore_Configure_BeforeTheFirstMessage(t *testing.T) {
	st, err := chat.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var saves saveCounter
	st.OnSave(saves.fn)
	want := chat.Settings{Model: "deep", Effort: agentkit.EffortHigh}
	if err := st.Configure("c1", want); err != nil {
		t.Fatal(err)
	}
	if got := st.Settings("c1"); got != want {
		t.Fatalf("settings = %+v, want %+v", got, want)
	}
	// Nothing was said in it yet: it is neither listed nor announced.
	if metas, _ := st.Metas(); len(metas) != 0 || saves.count() != 0 {
		t.Fatalf("an unborn chat is listed (%v) or announced (%d)", metas, saves.count())
	}

	// The first message names it and keeps the settings; a later configure is announced.
	if err := st.Save("c1", []agentkit.Message{userMsg("plan the trip")}); err != nil {
		t.Fatal(err)
	}
	metas, _ := st.Metas()
	if len(metas) != 1 || metas[0].Name != "plan the trip" || metas[0].Settings != want {
		t.Fatalf("metas = %+v", metas)
	}
	before := saves.count()
	if err := st.Configure("c1", chat.Settings{}); err != nil {
		t.Fatal(err)
	}
	if saves.count() != before+1 || st.Settings("c1") != (chat.Settings{}) {
		t.Fatalf("reconfigure: saves %d → %d, settings %+v", before, saves.count(), st.Settings("c1"))
	}
}

func TestStore_SetOwner_StampsTheAgentsSettings(t *testing.T) {
	st, err := chat.NewStore(t.TempDir(), chat.WithSource(chat.SourceAgent))
	if err != nil {
		t.Fatal(err)
	}
	want := chat.Settings{Model: "quick"}
	if err := st.SetOwner("a1", "digest", want); err != nil {
		t.Fatal(err)
	}
	if st.OwnerOf("a1") != "digest" || st.Settings("a1") != want {
		t.Fatalf("owner %q settings %+v", st.OwnerOf("a1"), st.Settings("a1"))
	}
}

func TestStore_Delete_ReportsItsImagesAndRecordings(t *testing.T) {
	st, err := chat.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	withImages := agentkit.Message{Role: agentkit.RoleUser, Content: "look", Images: []agentkit.Image{
		{MIME: "image/png", Ref: "a"}, {MIME: "image/jpeg", Ref: "b"},
	}}
	spoken := agentkit.Message{Role: agentkit.RoleUser, Content: "and this", Audio: &agentkit.Audio{MIME: "audio/ogg", Ref: "v"}}
	if err := st.Save("c1", []agentkit.Message{withImages, spoken}); err != nil {
		t.Fatal(err)
	}
	if err := st.Save("c2", []agentkit.Message{userMsg("plain")}); err != nil {
		t.Fatal(err)
	}
	refs, err := st.AttachmentRefs()
	if err != nil || len(refs) != 3 || !refs["a"] || !refs["b"] || !refs["v"] {
		t.Fatalf("AttachmentRefs = %v, %v", refs, err)
	}

	var released [][]string
	st.OnDelete(func(refs []string) { released = append(released, refs) })
	if err := st.Delete("c2"); err != nil {
		t.Fatal(err)
	}
	if err := st.Delete("c1"); err != nil {
		t.Fatal(err)
	}
	if len(released) != 1 || !slices.Equal(released[0], []string{"a", "b", "v"}) {
		t.Fatalf("released %v, want one call with a, b and v", released)
	}
	if refs, _ := st.AttachmentRefs(); len(refs) != 0 {
		t.Fatalf("after deleting, refs = %v", refs)
	}
}

// A chat's settings are asked on every turn of its open session, and an input's own win for its turn.
func TestManager_TurnsRunOnTheChatsSettings(t *testing.T) {
	asked := make(chan string, 4)
	llm := funcLLM{next: func(ctx context.Context, _ []agentkit.Message) (agentkit.Step, error) {
		asked <- agentkit.ModelFrom(ctx) + "/" + string(agentkit.EffortFrom(ctx))
		return agentkit.Step{Answer: "ok"}, nil
	}}
	m, _ := newManagerRT(t, runtime.New(llm))
	t.Cleanup(m.CloseAll)
	id := chat.NewID()

	m.Submit(id, agentkit.Input{Text: "one"})
	if got := <-asked; got != "/" {
		t.Fatalf("an unconfigured chat asked %q, want the defaults", got)
	}
	if err := m.Configure(id, chat.Settings{Model: "deep", Effort: agentkit.EffortLow}); err != nil {
		t.Fatal(err)
	}
	m.Submit(id, agentkit.Input{Text: "two"}) // the session is still open: the change reaches it
	if got := <-asked; got != "deep/low" {
		t.Fatalf("after configure the turn asked %q, want deep/low", got)
	}
	m.Submit(id, agentkit.Input{Text: "three", Model: "quick"})
	if got := <-asked; got != "quick/low" {
		t.Fatalf("an override asked %q, want quick/low", got)
	}
}

package agentkit_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
)

// mediaLoader is a fake MediaLoader over a map: a ref it does not hold fails.
type mediaLoader struct {
	mu     sync.Mutex
	blobs  map[string][]byte
	loaded []string
}

func (m *mediaLoader) load(_ context.Context, ref string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.loaded = append(m.loaded, ref)
	data, ok := m.blobs[ref]
	if !ok {
		return nil, errors.New("no such image")
	}
	return data, nil
}

func img(ref string) agentkit.Image { return agentkit.Image{MIME: "image/png", Ref: ref} }

// sent is the refs of the images a conversation sends with their bytes, and how many notes stand in
// for the rest.
func sent(conv []agentkit.Message) (refs []string, notes int) {
	for _, m := range conv {
		text, images := m.Shown()
		notes += strings.Count(text, agentkit.ImageNote)
		for _, im := range images {
			refs = append(refs, im.Ref)
		}
	}
	return refs, notes
}

func TestWithMedia_SendsTheInputAndTheNewestOfTheHistory(t *testing.T) {
	store := agentkit.NewMemStore()
	history := []agentkit.Message{
		{Role: agentkit.RoleUser, Content: "first", Images: []agentkit.Image{img("a"), img("b")}},
		{Role: agentkit.RoleAssistant, Content: "ok"},
		{Role: agentkit.RoleUser, Content: "second", Images: []agentkit.Image{img("c")}},
		{Role: agentkit.RoleAssistant, Content: "ok"},
	}
	if err := store.Save("s", history); err != nil {
		t.Fatal(err)
	}
	media := &mediaLoader{blobs: map[string][]byte{"a": {1}, "b": {2}, "c": {3}, "d": {4}, "e": {5}}}
	llm := &stepLLM{steps: []agentkit.Step{answerStep("seen")}}
	s, sub := newSession(t, llm, agentkit.WithStore(store, "s"), agentkit.WithMedia(media.load, 2))
	s.Submit(agentkit.Input{Text: "third", Images: []agentkit.Image{img("d"), img("e")}})
	if end, _ := nextTurnEnd(t, sub); end.Err != nil {
		t.Fatalf("turn: %v", end.Err)
	}

	// The input's two always, then the history's newest two: c, and b of the first message.
	refs, notes := sent(llm.convAt(0))
	if strings.Join(refs, ",") != "b,c,d,e" || notes != 1 {
		t.Fatalf("sent %v with %d notes, want b,c,d,e and 1 note for a", refs, notes)
	}
	// The image outside the budget is never even loaded.
	for _, ref := range media.loaded {
		if ref == "a" {
			t.Fatalf("loaded %v, want a left alone", media.loaded)
		}
	}
	// The input is kept with its references and no bytes are written.
	kept, _ := store.Load("s")
	raw, err := json.Marshal(kept[len(kept)-2])
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"role":"user","content":"third","images":[{"mime":"image/png","ref":"d"},{"mime":"image/png","ref":"e"}]}` {
		t.Fatalf("persisted %s", raw)
	}
}

func TestWithMedia_AnInputImageThatCannotLoadFailsTheTurn(t *testing.T) {
	media := &mediaLoader{blobs: map[string][]byte{}}
	llm := &stepLLM{steps: []agentkit.Step{answerStep("never")}}
	s, sub := newSession(t, llm, agentkit.WithMedia(media.load, 4))
	s.Submit(agentkit.Input{Text: "look", Images: []agentkit.Image{img("gone")}})
	end, _ := nextTurnEnd(t, sub)
	if end.Err == nil || !strings.Contains(end.Err.Error(), `"gone"`) {
		t.Fatalf("TurnEnd.Err = %v, want the missing image named", end.Err)
	}
	if llm.callCount() != 0 {
		t.Fatalf("the model was asked %d times about an image it could not be shown", llm.callCount())
	}
}

func TestWithMedia_AnEarlierImageThatCannotLoadBecomesANote(t *testing.T) {
	store := agentkit.NewMemStore()
	if err := store.Save("s", []agentkit.Message{
		{Role: agentkit.RoleUser, Content: "then", Images: []agentkit.Image{img("gone")}},
		{Role: agentkit.RoleAssistant, Content: "ok"},
	}); err != nil {
		t.Fatal(err)
	}
	llm := &stepLLM{steps: []agentkit.Step{answerStep("fine")}}
	media := &mediaLoader{blobs: map[string][]byte{}}
	s, sub := newSession(t, llm, agentkit.WithStore(store, "s"), agentkit.WithMedia(media.load, 4))
	s.Submit(agentkit.Input{Text: "now"})
	if end, _ := nextTurnEnd(t, sub); end.Err != nil {
		t.Fatalf("turn: %v", end.Err)
	}
	if refs, notes := sent(llm.convAt(0)); len(refs) != 0 || notes != 1 {
		t.Fatalf("sent %v with %d notes, want none and one note", refs, notes)
	}
}

func TestTextOnly(t *testing.T) {
	data := []byte{1}
	earlier := agentkit.Message{Role: agentkit.RoleUser, Content: "then", Images: []agentkit.Image{{Ref: "a", Data: data}}}
	answer := agentkit.Message{Role: agentkit.RoleAssistant, Content: "ok"}

	conv, err := agentkit.TextOnly([]agentkit.Message{earlier, answer, {Role: agentkit.RoleUser, Content: "now"}})
	if err != nil {
		t.Fatalf("an earlier image refused the turn: %v", err)
	}
	if text, images := conv[0].Shown(); len(images) != 0 || text != "then\n"+agentkit.ImageNote {
		t.Fatalf("earlier message shown as %q with %d images", text, len(images))
	}
	if len(earlier.Images[0].Data) == 0 {
		t.Fatal("TextOnly changed the conversation it was given")
	}

	_, err = agentkit.TextOnly([]agentkit.Message{answer, {Role: agentkit.RoleUser, Content: "look", Images: []agentkit.Image{{Ref: "b", Data: data}}}})
	if !errors.Is(err, agentkit.ErrNoImageInput) {
		t.Fatalf("an image on the input: err = %v, want ErrNoImageInput", err)
	}
}

// ctxLLM records what each turn's ctx asked for.
type ctxLLM struct {
	mu      sync.Mutex
	models  []string
	efforts []agentkit.Effort
}

func (l *ctxLLM) Next(ctx context.Context, _ []agentkit.Message, _ []agentkit.ToolSpec) (agentkit.Step, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.models = append(l.models, agentkit.ModelFrom(ctx))
	l.efforts = append(l.efforts, agentkit.EffortFrom(ctx))
	return answerStep("ok"), nil
}

func TestTurn_ModelAndEffort_SessionDefaultsAndInputOverrides(t *testing.T) {
	llm := &ctxLLM{}
	model, effort := "standard", agentkit.EffortLow
	s, sub := newSession(t, llm,
		agentkit.WithModelFunc(func() string { return model }),
		agentkit.WithEffortFunc(func() agentkit.Effort { return effort }),
	)
	s.Submit(agentkit.Input{Text: "a"})
	nextTurnEnd(t, sub)
	model, effort = "quick", agentkit.EffortHigh // the setting changed between two messages
	s.Submit(agentkit.Input{Text: "b"})
	nextTurnEnd(t, sub)
	s.Submit(agentkit.Input{Text: "c", Model: "deep", Effort: agentkit.EffortMedium})
	nextTurnEnd(t, sub)

	if got := strings.Join(llm.models, ","); got != "standard,quick,deep" {
		t.Fatalf("models = %s", got)
	}
	if got := llm.efforts; got[0] != agentkit.EffortLow || got[1] != agentkit.EffortHigh || got[2] != agentkit.EffortMedium {
		t.Fatalf("efforts = %v", got)
	}
}

func TestAgentTool_RunsOnItsOwnModelOrTheCallers(t *testing.T) {
	llm := &ctxLLM{}
	own := agentkit.AgentTool(agentkit.Agent{Name: "own", Model: "deep"}, llm, nil)
	inherits := agentkit.AgentTool(agentkit.Agent{Name: "inherits"}, llm, nil)
	set := newSet(t, own, inherits)
	parent := &stepLLM{steps: []agentkit.Step{
		{ToolCalls: []agentkit.ToolCall{{ID: "1", Tool: "own", Args: `{"input":"x"}`}}},
		{ToolCalls: []agentkit.ToolCall{{ID: "2", Tool: "inherits", Args: `{"input":"y"}`}}},
		answerStep("done"),
	}}
	if _, err := agentkit.Once(context.Background(), parent, "go", agentkit.WithTools(set), agentkit.WithModel("quick")); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(llm.models, ","); got != "deep,quick" {
		t.Fatalf("sub-agent models = %s, want deep then the caller's quick", got)
	}
}

func rec(ref, content string, ms int64) agentkit.Message {
	return agentkit.Message{Role: agentkit.RoleUser, Content: content, Audio: &agentkit.Audio{MIME: "audio/wav", Ref: ref, DurationMs: ms}}
}

// heard is the refs of the recordings a conversation carries with their bytes, and its user texts.
func heard(conv []agentkit.Message) (refs, texts []string) {
	for _, m := range conv {
		if a := m.Heard(); a != nil {
			refs = append(refs, a.Ref)
		}
		if m.Role == agentkit.RoleUser {
			text, _ := m.Shown()
			texts = append(texts, text)
		}
	}
	return refs, texts
}

func TestWithMedia_LoadsTheInputsRecordingAndTheNewestOfTheHistory(t *testing.T) {
	store := agentkit.NewMemStore()
	history := []agentkit.Message{
		rec("a", "", 12_000), {Role: agentkit.RoleAssistant, Content: "ok"},
		rec("b", "the heating", 3_000), {Role: agentkit.RoleAssistant, Content: "ok"},
	}
	if err := store.Save("s", history); err != nil {
		t.Fatal(err)
	}
	media := &mediaLoader{blobs: map[string][]byte{"a": {1}, "b": {2}, "c": {3}}}
	llm := &stepLLM{steps: []agentkit.Step{answerStep("heard")}}
	s, sub := newSession(t, llm, agentkit.WithStore(store, "s"), agentkit.WithMedia(media.load, 1))
	s.Submit(agentkit.Input{Audio: &agentkit.Audio{MIME: "audio/wav", Ref: "c", DurationMs: 900}})
	if end, _ := nextTurnEnd(t, sub); end.Err != nil {
		t.Fatalf("turn: %v", end.Err)
	}
	// The input's recording and the newest earlier one ride as audio; the older one is its note.
	refs, texts := heard(llm.convAt(0))
	if strings.Join(refs, ",") != "b,c" {
		t.Fatalf("sent recordings %v, want b and c", refs)
	}
	if texts[0] != "[voice note, 0:12]" || texts[1] != "the heating" || texts[2] != "" {
		t.Fatalf("texts = %q", texts)
	}
	// The input is kept with its reference, no words and no bytes.
	kept, _ := store.Load("s")
	raw, err := json.Marshal(kept[len(kept)-2])
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"role":"user","audio":{"mime":"audio/wav","ref":"c","durationMs":900}}` {
		t.Fatalf("persisted %s", raw)
	}
}

func TestWithMedia_ARecordingThatCannotLoad(t *testing.T) {
	media := &mediaLoader{blobs: map[string][]byte{}}
	// Nothing written down from it: the turn fails, as for a picture.
	llm := &stepLLM{steps: []agentkit.Step{answerStep("never")}}
	s, sub := newSession(t, llm, agentkit.WithMedia(media.load, 2))
	s.Submit(agentkit.Input{Audio: &agentkit.Audio{MIME: "audio/wav", Ref: "gone"}})
	if end, _ := nextTurnEnd(t, sub); end.Err == nil || !strings.Contains(end.Err.Error(), "gone") {
		t.Fatalf("turn err = %v, want the recording named", end.Err)
	}
	// Its transcript stands for it.
	llm = &stepLLM{steps: []agentkit.Step{answerStep("ok")}}
	s, sub = newSession(t, llm, agentkit.WithMedia(media.load, 2))
	s.Submit(agentkit.Input{Text: "lights off", Audio: &agentkit.Audio{MIME: "audio/wav", Ref: "gone"}})
	if end, _ := nextTurnEnd(t, sub); end.Err != nil {
		t.Fatalf("turn: %v", end.Err)
	}
	if _, texts := heard(llm.convAt(0)); texts[0] != "lights off" {
		t.Fatalf("texts = %q", texts)
	}
}

func TestNoAudio(t *testing.T) {
	loaded := func(m agentkit.Message) agentkit.Message { m.Audio.Data = []byte{1}; return m }
	conv := []agentkit.Message{loaded(rec("a", "", 61_000)), {Role: agentkit.RoleAssistant, Content: "ok"}, loaded(rec("b", "typed words", 1_000))}
	out, err := agentkit.NoAudio(conv)
	if err != nil {
		t.Fatal(err)
	}
	refs, texts := heard(out)
	if len(refs) != 0 || texts[0] != "[voice note, 1:01]" || texts[1] != "typed words" {
		t.Fatalf("refs %v texts %q", refs, texts)
	}
	if conv[0].Heard() == nil {
		t.Fatal("NoAudio changed its input")
	}
	// A recording nothing was written down from, as the turn's own input, is refused.
	if _, err := agentkit.NoAudio([]agentkit.Message{loaded(rec("c", "", 1_000))}); !errors.Is(err, agentkit.ErrNoAudioInput) {
		t.Fatalf("err = %v, want ErrNoAudioInput", err)
	}
}

func TestSaid(t *testing.T) {
	if got := rec("a", "", 7_400).Said(); got != "[voice note, 0:07]" {
		t.Errorf("Said = %q", got)
	}
	if got := rec("a", "the words", 7_400).Said(); got != "the words" {
		t.Errorf("Said = %q", got)
	}
}

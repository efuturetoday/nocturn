package workspace_test

import (
	"context"
	"slices"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/permtree"
)

// The cage is the security boundary for a spoken session, so it is pinned by name rather than left
// to a comment. If a tool that changes the world ever appears in this list, an open microphone in a
// room can be talked into using it — by the household, a guest, or a television.
func TestVoiceCage_HoldsNoWritingTool(t *testing.T) {
	w := openWS(t, fakeLLM{})

	forbidden := []string{
		"file_write", "file_remove", "file_move", // the filesystem
		"http_write", // anything with a side effect on the network
		"code_run",   // a script's reach is its cage, and this cage is not it
	}
	got := w.VoiceTools()
	for _, name := range forbidden {
		if slices.Contains(got, name) {
			t.Errorf("%q is reachable by voice; the cage column offers read-only tools", name)
		}
	}
}

func TestVoiceCage_KeepsTheReadingTools(t *testing.T) {
	w := openWS(t, fakeLLM{})

	// Without these a spoken session has nothing useful to do, and the cage would be pointless
	// rather than protective.
	want := []string{"file_read", "http_read", "time_now"}
	got := w.VoiceTools()
	for _, name := range want {
		if !slices.Contains(got, name) {
			t.Errorf("%q missing from the voice cage, have %v", name, got)
		}
	}
}

func TestVoice_BuildsADriver(t *testing.T) {
	w := openWS(t, fakeLLM{})
	if w.Voice(nil) == nil {
		t.Fatal("Voice returned nil")
	}
}

// specLive records the tools each session it opens is declared with, and ends every session at once.
type specLive struct{ opened [][]string }

func (l *specLive) Open(_ context.Context, _ []agentkit.Message, tools []agentkit.ToolSpec) (agentkit.LiveSession, error) {
	var names []string
	for _, s := range tools {
		names = append(names, s.Name)
	}
	l.opened = append(l.opened, names)
	return endedSession{}, nil
}

type endedSession struct{}

func (endedSession) SendAudio(context.Context, []byte) error               { return nil }
func (endedSession) SendResult(context.Context, agentkit.ToolResult) error { return nil }
func (endedSession) Close() error                                          { return nil }
func (endedSession) Events() <-chan agentkit.LiveEvent {
	ch := make(chan agentkit.LiveEvent)
	close(ch)
	return ch
}

// quietDevice is a satellite nobody talks to.
type quietDevice struct{}

func (quietDevice) Recv(ctx context.Context) ([]byte, error) { <-ctx.Done(); return nil, ctx.Err() }
func (quietDevice) Play([]byte) error                        { return nil }
func (quietDevice) Interrupt() error                         { return nil }
func (quietDevice) Heard() <-chan struct{}                   { return nil }
func (quietDevice) Barged() <-chan struct{}                  { return nil }
func (quietDevice) Waiting(bool) error                       { return nil }

// The voice cage is built when a session opens, not when the daemon started: switching a tool off in
// the voice column takes it out of the next session and out of what VoiceTools reports, without a
// restart.
func TestVoiceCage_FollowsAnEditOfTheVoiceColumn(t *testing.T) {
	w := openWS(t, fakeLLM{})
	live := &specLive{}
	d := w.Voice(live)

	if _, err := d.Run(t.Context(), quietDevice{}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(live.opened[0], "time_now") || !slices.Contains(w.VoiceTools(), "time_now") {
		t.Fatalf("time_now is not in the voice cage to begin with: %v", live.opened[0])
	}

	if _, _, err := w.Permissions().SetRule(permtree.Voice, "builtin/time_now", "", permtree.Off, false); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Run(t.Context(), quietDevice{}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(live.opened[1], "time_now") {
		t.Errorf("the session after the edit was still given time_now: %v", live.opened[1])
	}
	if slices.Contains(w.VoiceTools(), "time_now") {
		t.Errorf("VoiceTools still reports time_now: %v", w.VoiceTools())
	}
}

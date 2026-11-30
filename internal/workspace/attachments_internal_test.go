package workspace

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/attachment"
	"github.com/efuturetoday/nocturn/internal/chat"
)

// modelLLM records the model each turn asked for, and answers.
type modelLLM struct {
	mu     sync.Mutex
	models []string
}

func (l *modelLLM) Next(ctx context.Context, _ []agentkit.Message, _ []agentkit.ToolSpec) (agentkit.Step, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.models = append(l.models, agentkit.ModelFrom(ctx))
	return agentkit.Step{Answer: "ok"}, nil
}

func (l *modelLLM) asked() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.models...)
}

func openMedia(t *testing.T, dir string, llm agentkit.LLM) *Workspace {
	t.Helper()
	w, err := Open(Host{
		LLM: llm, Log: slog.New(slog.DiscardHandler),
		Attachments: attachment.Limits{MaxBytes: 1 << 10, MaxAudioBytes: 1 << 10, PerMessage: 4}, HistoryImages: 2,
	}, "test", dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(w.Close)
	return w
}

func eventually(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// A deleted chat takes its images with it, except the ones another chat still holds.
func TestDeletingAChatReleasesItsImages(t *testing.T) {
	dir := t.TempDir()
	w := openMedia(t, dir, &modelLLM{})
	store := w.Attachments()
	put := func(b byte) agentkit.Image {
		info, err := store.Put(bytes.NewReader(append([]byte("\x89PNG\r\n\x1a\n"), b)))
		if err != nil {
			t.Fatal(err)
		}
		img, err := store.Use(info.Ref)
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	own, shared := put(1), put(2)
	users := w.Chats().User()
	users.Submit("c1", agentkit.Input{Text: "two", Images: []agentkit.Image{own, shared}})
	users.Submit("c2", agentkit.Input{Text: "one", Images: []agentkit.Image{shared}})
	for _, id := range []string{"c1", "c2"} {
		eventually(t, func() bool { msgs, _ := users.Transcript(id); return len(msgs) == 2 })
	}

	// Long since sent, so no running turn could still hold them.
	old := time.Now().Add(-24 * time.Hour)
	for _, ref := range []string{own.Ref, shared.Ref} {
		if err := os.Chtimes(filepath.Join(dir, "attachments", ref), old, old); err != nil {
			t.Fatal(err)
		}
	}
	if err := users.Delete("c1"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Use(own.Ref); err == nil {
		t.Error("the deleted chat's own image is still kept")
	}
	if _, err := store.Use(shared.Ref); err != nil {
		t.Errorf("an image another chat holds was deleted: %v", err)
	}
}

// What is uploaded and never sent is swept when the workspace opens again.
func TestOpenSweepsUploadsNeverSent(t *testing.T) {
	dir := t.TempDir()
	w := openMedia(t, dir, &modelLLM{})
	info, err := w.Attachments().Put(bytes.NewReader([]byte{0xFF, 0xD8, 0xFF, 0xE0}))
	if err != nil {
		t.Fatal(err)
	}
	w.Close()
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "attachments", info.Ref), old, old); err != nil {
		t.Fatal(err)
	}
	again := openMedia(t, dir, &modelLLM{})
	if _, err := again.Attachments().Use(info.Ref); err == nil {
		t.Fatal("an upload nobody sent survived the sweep")
	}
}

// An agent's run asks for the model its definition names, and carries it, so its view shows it.
func TestAFiredRunRunsOnItsAgentsModel(t *testing.T) {
	dir := t.TempDir()
	adir := filepath.Join(dir, "agents", "digest")
	if err := os.MkdirAll(adir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(adir, "agent.md"), []byte("---\nmodel: deep\neffort: high\n---\nSummarise.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	llm := &modelLLM{}
	w := openMedia(t, dir, llm)
	id, err := w.FireAgent(context.Background(), "digest", agentkit.Input{Context: ""})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool { return len(llm.asked()) == 1 })
	if got := llm.asked()[0]; got != "deep" {
		t.Fatalf("the run asked for %q, want deep", got)
	}
	if got := w.Chats().Agent().Settings(id); got != (chat.Settings{Model: "deep", Effort: agentkit.EffortHigh}) {
		t.Fatalf("run settings = %+v", got)
	}
}

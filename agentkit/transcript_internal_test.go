package agentkit

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

// failingStore refuses every load and save.
type failingStore struct{ err error }

func (s failingStore) Save(string, []Message) error   { return s.err }
func (s failingStore) Load(string) ([]Message, error) { return nil, s.err }
func (s failingStore) List() ([]string, error)        { return nil, s.err }

func bufLogger(buf *bytes.Buffer) Logger {
	return SlogLogger(slog.New(slog.NewTextHandler(buf, nil)))
}

func msgs(contents ...string) []Message {
	out := make([]Message, len(contents))
	for i, c := range contents {
		out[i] = Message{Role: RoleUser, Content: c}
	}
	return out
}

func TestOpenTranscript(t *testing.T) {
	stored := NewMemStore()
	if err := stored.Save("s", msgs("prior")); err != nil {
		t.Fatalf("Save: %v", err)
	}
	tests := []struct {
		name     string
		store    Store
		id       string
		want     int
		wantWarn string
	}{
		{"no store starts empty", nil, "s", 0, ""},
		{"no id does not load", stored, "", 0, ""},
		{"loads what is stored", stored, "s", 1, ""},
		{"unknown id starts empty", stored, "other", 0, ""},
		{"load error starts empty and warns", failingStore{errors.New("disk gone")}, "s", 0, "load history failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs bytes.Buffer
			tr := openTranscript(tt.store, tt.id, bufLogger(&logs))
			if got := len(tr.snapshot()); got != tt.want {
				t.Fatalf("history length = %d, want %d", got, tt.want)
			}
			if tt.wantWarn != "" && !strings.Contains(logs.String(), tt.wantWarn) {
				t.Fatalf("log = %q, want a warning %q", logs.String(), tt.wantWarn)
			}
		})
	}
}

func TestTranscript_Persist(t *testing.T) {
	tests := []struct {
		name     string
		store    Store
		id       string
		wantWarn string
	}{
		{"no store is a no-op", nil, "s", ""},
		{"no id is a no-op", NewMemStore(), "", ""},
		{"saves to the store", NewMemStore(), "s", ""},
		{"save error warns", failingStore{errors.New("disk full")}, "s", "persist failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs bytes.Buffer
			tr := &transcript{store: tt.store, id: tt.id, log: bufLogger(&logs)}
			tr.append(msgs("q", "a")...)
			tr.persist()
			if tt.wantWarn != "" && !strings.Contains(logs.String(), tt.wantWarn) {
				t.Fatalf("log = %q, want a warning %q", logs.String(), tt.wantWarn)
			}
			if tt.wantWarn == "" && logs.Len() != 0 {
				t.Fatalf("unexpected log output: %q", logs.String())
			}
			if mem, ok := tt.store.(*MemStore); ok && tt.id != "" {
				if got, _ := mem.Load(tt.id); len(got) != 2 {
					t.Fatalf("stored = %+v, want both messages", got)
				}
			}
		})
	}
}

func TestTranscript_SnapshotIsACopy(t *testing.T) {
	tr := &transcript{log: NopLogger()}
	tr.append(msgs("q")...)
	snap := tr.snapshot()
	snap[0].Content = "changed"
	tr.append() // nothing to add is a no-op
	if got := tr.snapshot(); len(got) != 1 || got[0].Content != "q" {
		t.Fatalf("history = %+v, want it untouched by changes to a snapshot", got)
	}
}

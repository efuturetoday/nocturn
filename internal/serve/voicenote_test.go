package serve

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"testing"

	"github.com/efuturetoday/nocturn/internal/attachment"
	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/view"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// testOgg is the start of an Ogg Opus recording, which is all the sniff reads.
var testOgg = append(append([]byte("OggS"), make([]byte, 24)...), append([]byte("OpusHead"), bytes.Repeat([]byte{9}, 32)...)...)

// fakeTranscriber hears text in every recording, or fails with err, and counts what it was asked.
type fakeTranscriber struct {
	mu    sync.Mutex
	text  string
	err   error
	asked []string
}

func (f *fakeTranscriber) Transcribe(_ context.Context, audio []byte, mime string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, mime+"/"+string(audio[:4]))
	return f.text, f.err
}

func (f *fakeTranscriber) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.asked)
}

// voiceDaemon is the upload route over a workspace that keeps attachments, with notes transcribing,
// the workspace, its store and a paired device's bearer.
func voiceDaemon(t *testing.T, notes *voiceNotes, direct bool, llm *seeingLLM) (http.Handler, *workspace.Registry, *attachment.Store, string) {
	t.Helper()
	spaces, store := mediaWorkspace(t, llm)
	devices := testStore(t)
	bearer, err := devices.Mint("phone", auth.ClassApp)
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /attachments/{ws}", func(w http.ResponseWriter, r *http.Request) {
		handleUpload(w, r, spaces, devices, notes, direct, log)
	})
	return mux, spaces, store, bearer
}

func TestVoiceNote_TheUploadIsAnsweredWithItsWordsAndTheSubmitSpeaksThem(t *testing.T) {
	heard := &fakeTranscriber{text: "Mach das Licht im Flur aus."}
	notes := newVoiceNotes(heard, "Test")
	llm := &seeingLLM{}
	h, spaces, _, bearer := voiceDaemon(t, notes, true, llm)

	rec := do(h, http.MethodPost, "/attachments/main?transcribe=1", bearer, testOgg)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	var kept view.Attachment
	if err := json.Unmarshal(rec.Body.Bytes(), &kept); err != nil {
		t.Fatal(err)
	}
	if kept.MIME != attachment.MIMEOgg || kept.Transcript != "Mach das Licht im Flur aus." {
		t.Fatalf("upload answered %+v", kept)
	}

	c := connWith(spaces)
	c.hub.notes = notes
	c.chatSubmit(context.Background(), ChatSubmit{Ws: "main", Kind: "user", ID: "a1", Audio: &VoiceNote{Ref: kept.Ref, DurationMs: 2300}})
	waitFor(t, func() bool { return llm.turns() == 1 })
	// The transcript the upload made is the one sent: the recording is heard once.
	if heard.calls() != 1 {
		t.Fatalf("transcribed %d times, want once", heard.calls())
	}
	ws, _ := spaces.Get(workspace.DefaultWorkspace)
	var msgs []view.Message
	waitFor(t, func() bool {
		raw, _ := ws.Chats().User().Transcript("a1")
		msgs, _ = view.Transcript(raw, nil)
		return len(msgs) == 2
	})
	want := view.Audio{Ref: kept.Ref, MIME: attachment.MIMEOgg, DurationMs: 2300}
	if msgs[0].Content != "Mach das Licht im Flur aus." || msgs[0].Audio == nil || *msgs[0].Audio != want {
		t.Fatalf("the voice note was kept as %+v", msgs[0])
	}
}

func TestVoiceNote_ATranscriptLostSinceTheUploadIsMadeAgain(t *testing.T) {
	heard := &fakeTranscriber{text: "again"}
	llm := &seeingLLM{}
	spaces, store := mediaWorkspace(t, llm)
	ref := keepImage(t, store, testOgg) // kept, as by a daemon that restarted since
	c := connWith(spaces)
	c.hub.notes = newVoiceNotes(heard, "Test")
	c.chatSubmit(context.Background(), ChatSubmit{Ws: "main", Kind: "user", ID: "a2", Audio: &VoiceNote{Ref: ref}})
	waitFor(t, func() bool { return llm.turns() == 1 })
	if heard.calls() != 1 || heard.asked[0] != "audio/ogg/OggS" {
		t.Fatalf("transcriber asked %v, want the kept recording once", heard.asked)
	}
}

func TestVoiceNote_Refusals(t *testing.T) {
	llm := &seeingLLM{}
	spaces, store := mediaWorkspace(t, llm)
	audio := keepImage(t, store, testOgg)
	picture := keepImage(t, store, testPNG)
	for _, tt := range []struct {
		name  string
		notes *voiceNotes
		m     ChatSubmit
		want  string
	}{
		{"no transcriber", nil, ChatSubmit{Audio: &VoiceNote{Ref: audio}}, "hears no audio"},
		{"text beside it", newVoiceNotes(&fakeTranscriber{text: "x"}, ""), ChatSubmit{Text: "and this", Audio: &VoiceNote{Ref: audio}}, "carries no text"},
		{"a picture named as a recording", newVoiceNotes(&fakeTranscriber{text: "x"}, ""), ChatSubmit{Audio: &VoiceNote{Ref: picture}}, "not a recording"},
		{"a recording named as a picture", newVoiceNotes(&fakeTranscriber{text: "x"}, ""), ChatSubmit{Text: "look", Images: []string{audio}, Model: "vision"}, "not an image"},
		{"nothing heard", newVoiceNotes(&fakeTranscriber{}, ""), ChatSubmit{Audio: &VoiceNote{Ref: audio}}, "no words were heard"},
		{"the transcriber fails", newVoiceNotes(&fakeTranscriber{err: errors.New("quota")}, ""), ChatSubmit{Audio: &VoiceNote{Ref: audio}}, "could not be transcribed: quota"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := connWith(spaces)
			c.hub.notes = tt.notes
			m := tt.m
			m.Ws, m.Kind, m.ID = "main", "user", "a3"
			c.chatSubmit(context.Background(), m)
			recvError(t, c, tt.want)
		})
	}
	if llm.turns() != 0 {
		t.Fatalf("a refused voice note reached the model %d times", llm.turns())
	}
}

func TestVoiceNote_UploadRefusals(t *testing.T) {
	for _, tt := range []struct {
		name   string
		notes  *voiceNotes
		direct bool
		query  string
		code   int
		says   string
		kept   bool
	}{
		{"nothing hears it nor writes it down: refused before a byte is kept", nil, false, "", http.StatusServiceUnavailable, "voice notes are off", false},
		{"written down asked of a daemon that cannot", nil, true, "?transcribe=1", http.StatusServiceUnavailable, "voice notes are off", false},
		{"the transcriber fails", newVoiceNotes(&fakeTranscriber{err: errors.New("quota")}, ""), false, "?transcribe=1", http.StatusBadGateway, "quota", true},
		{"nothing heard", newVoiceNotes(&fakeTranscriber{}, ""), false, "?transcribe=1", http.StatusUnprocessableEntity, "no words were heard", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h, _, store, bearer := voiceDaemon(t, tt.notes, tt.direct, &seeingLLM{})
			rec := do(h, http.MethodPost, "/attachments/main"+tt.query, bearer, testOgg)
			if rec.Code != tt.code || !contains(rec.Body.String(), tt.says) {
				t.Fatalf("%d %q, want %d saying %q", rec.Code, rec.Body, tt.code, tt.says)
			}
			// What could not be transcribed waits for the sweep like any upload never sent.
			if n, _ := store.Sweep(nil); n != 0 {
				t.Fatalf("swept %d at once", n)
			}
			_, err := store.UseAudio(keepRef(testOgg), 0)
			if (err == nil) != tt.kept {
				t.Fatalf("kept = %v, want %v", err == nil, tt.kept)
			}
		})
	}
}

// A model that hears audio is sent the recording itself, and nothing is written down for it.
func TestVoiceNote_AModelThatHearsGetsTheRecording(t *testing.T) {
	heard := &fakeTranscriber{text: "never asked"}
	notes := newVoiceNotes(heard, "Test")
	llm := &seeingLLM{}
	h, spaces, _, bearer := voiceDaemon(t, notes, true, llm)

	rec := do(h, http.MethodPost, "/attachments/main", bearer, testOgg)
	var kept view.Attachment
	if err := json.Unmarshal(rec.Body.Bytes(), &kept); rec.Code != http.StatusCreated || err != nil || kept.Transcript != "" {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	c := connWith(spaces)
	c.hub.notes = notes
	c.chatSubmit(context.Background(), ChatSubmit{Ws: "main", Kind: "user", ID: "a4", Model: "omni", Audio: &VoiceNote{Ref: kept.Ref, DurationMs: 4000}})
	waitFor(t, func() bool { return llm.turns() == 1 })
	if heard.calls() != 0 {
		t.Fatalf("transcribed %d times for a model that hears", heard.calls())
	}
	if len(llm.heard[0]) != 1 || llm.heard[0][0] != kept.Ref+"=audio/ogg" || llm.said[0] != "" {
		t.Fatalf("the model heard %v and read %q", llm.heard[0], llm.said[0])
	}
	// Kept with no words: the player alone, and the note wherever a recording cannot be played.
	ws, _ := spaces.Get(workspace.DefaultWorkspace)
	var msgs []view.Message
	waitFor(t, func() bool {
		raw, _ := ws.Chats().User().Transcript("a4")
		msgs, _ = view.Transcript(raw, nil)
		return len(msgs) == 2
	})
	if msgs[0].Content != "" || msgs[0].Audio == nil {
		t.Fatalf("the voice note was kept as %+v", msgs[0])
	}
	metas, _ := ws.Chats().User().List()
	for _, meta := range metas {
		if meta.ID == "a4" && (meta.Name != "[voice note, 0:04]" || meta.Preview == "") {
			t.Fatalf("the chat is listed as %q / %q", meta.Name, meta.Preview)
		}
	}
}

func TestVoiceNote_AModelThatHearsNoneOnADaemonThatCannotWriteItDown(t *testing.T) {
	llm := &seeingLLM{}
	spaces, store := mediaWorkspace(t, llm)
	ref := keepImage(t, store, testOgg)
	c := connWith(spaces)
	c.chatSubmit(context.Background(), ChatSubmit{Ws: "main", Kind: "user", ID: "a5", Audio: &VoiceNote{Ref: ref}})
	recvError(t, c, "hears no audio")
	if llm.turns() != 0 {
		t.Fatal("a refused voice note reached the model")
	}
}

// keepRef is the ref data is kept under: the hex SHA-256 of its bytes.
func keepRef(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestModelList_SaysWhoHearsVoiceNotes(t *testing.T) {
	c := testConn()
	c.hub.notes = newVoiceNotes(&fakeTranscriber{}, "Google Gemini (gemini-test)")
	got, err := json.Marshal(modelList(c.hub))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"type":"model.list","default":"text","presets":[{"name":"text","label":"Text","model":"text-1","images":false,"audio":false,"effort":false},{"name":"vision","label":"Vision","model":"vision-1","images":true,"audio":false,"effort":true},{"name":"omni","label":"Omni","model":"omni-1","images":false,"audio":true,"effort":false}],"voiceNotes":{"by":"Google Gemini (gemini-test)"}}`
	if string(got) != want {
		t.Fatalf("model.list\n got: %s\nwant: %s", got, want)
	}
}

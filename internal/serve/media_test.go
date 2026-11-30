package serve

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/attachment"
	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/chat"
	"github.com/efuturetoday/nocturn/internal/view"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

var testPNG = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{7}, 32)...)

// seeingLLM records, per turn, the model the turn asked for, the images it was sent, and the
// recordings it was sent with their bytes beside the last user text.
type seeingLLM struct {
	mu     sync.Mutex
	models []string
	seen   [][]string
	heard  [][]string
	said   []string
}

func (l *seeingLLM) Next(ctx context.Context, conv []agentkit.Message, _ []agentkit.ToolSpec) (agentkit.Step, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var refs, heard []string
	said := ""
	for _, m := range conv {
		text, images := m.Shown()
		for _, img := range images {
			refs = append(refs, img.Ref+"="+img.MIME)
		}
		if a := m.Heard(); a != nil {
			heard = append(heard, a.Ref+"="+a.MIME)
		}
		if m.Role == agentkit.RoleUser {
			said = text
		}
	}
	l.models = append(l.models, agentkit.ModelFrom(ctx))
	l.seen = append(l.seen, refs)
	l.heard = append(l.heard, heard)
	l.said = append(l.said, said)
	return agentkit.Step{Answer: "ok"}, nil
}

func (l *seeingLLM) turns() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.models)
}

// mediaWorkspace is a workspace that keeps images, its LLM and its attachment store.
func mediaWorkspace(t *testing.T, llm agentkit.LLM) (*workspace.Registry, *attachment.Store) {
	t.Helper()
	spaces := openRegistry(t, workspace.Host{
		LLM: llm, Log: slog.New(slog.DiscardHandler),
		Attachments: attachment.Limits{MaxBytes: 1 << 10, MaxAudioBytes: 1 << 10, PerMessage: 2}, HistoryImages: 2,
	})
	ws, _ := spaces.Get(workspace.DefaultWorkspace)
	return spaces, ws.Attachments()
}

func keepImage(t *testing.T, store *attachment.Store, data []byte) string {
	t.Helper()
	info, err := store.Put(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return info.Ref
}

func TestChatSubmit_ImagesReachAModelThatSees(t *testing.T) {
	llm := &seeingLLM{}
	spaces, store := mediaWorkspace(t, llm)
	ref := keepImage(t, store, testPNG)
	c := connWith(spaces)
	ctx := context.Background()

	c.chatSubmit(ctx, ChatSubmit{Ws: "main", Kind: "user", ID: "c1", Text: "what is it?", Images: []string{ref}, Model: "vision"})
	waitFor(t, func() bool { return llm.turns() == 1 })
	if llm.models[0] != "vision" || len(llm.seen[0]) != 1 || llm.seen[0][0] != ref+"=image/png" {
		t.Fatalf("turn asked %q and saw %v", llm.models[0], llm.seen[0])
	}

	// The transcript keeps the reference and the type its bytes gave, for the app to show.
	ws, _ := spaces.Get(workspace.DefaultWorkspace)
	var msgs []view.Message
	waitFor(t, func() bool {
		raw, _ := ws.Chats().User().Transcript("c1")
		msgs, _ = view.Transcript(raw, nil)
		return len(msgs) == 2
	})
	if got := msgs[0].Images; len(got) != 1 || got[0] != (view.Image{Ref: ref, MIME: "image/png"}) {
		t.Fatalf("transcript images = %+v", got)
	}
}

func TestChatSubmit_RefusesImagesItCannotUse(t *testing.T) {
	llm := &seeingLLM{}
	spaces, store := mediaWorkspace(t, llm)
	ref := keepImage(t, store, testPNG)
	ctx := context.Background()

	for _, tt := range []struct {
		name string
		m    ChatSubmit
		want string
	}{
		{"the default model is text-only", ChatSubmit{Images: []string{ref}}, "takes no images"},
		{"more than a message carries", ChatSubmit{Images: []string{ref, ref, ref}, Model: "vision"}, "at most 2 images"},
		{"a ref nothing is kept under", ChatSubmit{Images: []string{strings.Repeat("0", 64)}, Model: "vision"}, "no such file"},
		{"a ref that is a path", ChatSubmit{Images: []string{"../../permissions.json"}, Model: "vision"}, "invalid ref"},
		{"an unknown model", ChatSubmit{Model: "huge"}, "no such model preset"},
		{"an unknown effort", ChatSubmit{Effort: "max"}, "want low, medium or high"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := connWith(spaces)
			m := tt.m
			m.Ws, m.Kind, m.ID, m.Text = "main", "user", "c2", "look"
			c.chatSubmit(ctx, m)
			recvError(t, c, tt.want)
		})
	}
	if llm.turns() != 0 {
		t.Fatalf("a refused submit reached the model %d times", llm.turns())
	}
}

func TestChatSubmit_ImagesWithoutAStore(t *testing.T) {
	c := connWith(openWorkspace(t))
	c.chatSubmit(context.Background(), ChatSubmit{Ws: "main", Kind: "user", ID: "c3", Text: "look", Images: []string{strings.Repeat("0", 64)}})
	recvError(t, c, "keeps no images")
}

func TestChatConfigure_SetsWhatTheNextTurnRunsOn(t *testing.T) {
	llm := &seeingLLM{}
	spaces, store := mediaWorkspace(t, llm)
	ref := keepImage(t, store, testPNG)
	c := connWith(spaces)
	ctx := context.Background()

	// Before the chat has begun: configured, not listed, and every device told.
	c.chatConfigure(ctx, ChatConfigure{Ws: "main", Kind: "user", ID: "c4", Model: "vision", Effort: "high"})
	ws, _ := spaces.Get(workspace.DefaultWorkspace)
	if got := ws.Chats().User().Settings("c4"); got != (chat.Settings{Model: "vision", Effort: agentkit.EffortHigh}) {
		t.Fatalf("settings = %+v", got)
	}
	if list, _ := view.Chats(ws.Chats().User()); len(list) != 0 {
		t.Fatalf("a chat nobody wrote in is listed: %+v", list)
	}

	// The chat's model takes images, so a submit naming none may carry one.
	c.chatSubmit(ctx, ChatSubmit{Ws: "main", Kind: "user", ID: "c4", Text: "this", Images: []string{ref}})
	waitFor(t, func() bool { return llm.turns() == 1 })
	if llm.models[0] != "vision" {
		t.Fatalf("turn ran on %q, want the chat's vision", llm.models[0])
	}
	list, _ := view.Chats(ws.Chats().User())
	if len(list) != 1 || list[0].Model != "vision" || list[0].Effort != view.EffortHigh {
		t.Fatalf("chat view = %+v", list)
	}
}

func TestChatConfigure_Refuses(t *testing.T) {
	spaces, _ := mediaWorkspace(t, &seeingLLM{})
	ctx := context.Background()
	for _, tt := range []struct {
		m    ChatConfigure
		want string
	}{
		{ChatConfigure{ID: "../x"}, "bad chat id"},
		{ChatConfigure{ID: "c5", Model: "huge"}, "no such model preset"},
		{ChatConfigure{ID: "c5", Effort: "max"}, "want low, medium or high"},
	} {
		c := connWith(spaces)
		m := tt.m
		m.Ws, m.Kind = "main", "user"
		c.chatConfigure(ctx, m)
		recvError(t, c, tt.want)
	}
}

func TestModelList(t *testing.T) {
	c := testConn()
	c.modelCmd(context.Background(), "model.list", nil)
	got, err := json.Marshal(recv(t, c))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"type":"model.list","default":"text","presets":[{"name":"text","label":"Text","model":"text-1","images":false,"audio":false,"effort":false},{"name":"vision","label":"Vision","model":"vision-1","images":true,"audio":false,"effort":true},{"name":"omni","label":"Omni","model":"omni-1","images":false,"audio":true,"effort":false}]}`
	if string(got) != want {
		t.Fatalf("model.list\n got: %s\nwant: %s", got, want)
	}
}

// uploadDaemon is a mux with the two attachment routes as Serve registers them, over a workspace that
// keeps images, and a paired device's bearer.
func uploadDaemon(t *testing.T) (http.Handler, string) {
	t.Helper()
	spaces, _ := mediaWorkspace(t, &seeingLLM{})
	devices := testStore(t)
	bearer, err := devices.Mint("phone", auth.ClassApp)
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /attachments/{ws}", func(w http.ResponseWriter, r *http.Request) { handleUpload(w, r, spaces, devices, nil, false, log) })
	mux.HandleFunc("GET /attachments/{ws}/{ref}", func(w http.ResponseWriter, r *http.Request) { handleDownload(w, r, spaces, devices) })
	return mux, bearer
}

func do(h http.Handler, method, target, bearer string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, bytes.NewReader(body))
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAttachments_UploadAndFetch(t *testing.T) {
	h, bearer := uploadDaemon(t)
	rec := do(h, http.MethodPost, "/attachments/main", bearer, testPNG)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	var got view.Attachment
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.MIME != "image/png" || got.Size != int64(len(testPNG)) || !attachment.ValidRef(got.Ref) {
		t.Fatalf("upload answered %+v", got)
	}

	rec = do(h, http.MethodGet, "/attachments/main/"+got.Ref, bearer, nil)
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), testPNG) {
		t.Fatalf("fetch: %d, %d bytes", rec.Code, rec.Body.Len())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/png" {
		t.Errorf("Content-Type = %q", ct)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(rec.Header().Get("Cache-Control"), "private") {
		t.Errorf("headers = %v", rec.Header())
	}
}

func TestAttachments_Refusals(t *testing.T) {
	h, bearer := uploadDaemon(t)
	heic := append([]byte("\x00\x00\x00\x18ftypheic"), bytes.Repeat([]byte{1}, 32)...)
	for _, tt := range []struct {
		name, method, target, bearer string
		body                         []byte
		code                         int
		says                         string
	}{
		{"no bearer", http.MethodPost, "/attachments/main", "", testPNG, http.StatusUnauthorized, ""},
		{"a wrong bearer", http.MethodPost, "/attachments/main", "nope", testPNG, http.StatusUnauthorized, ""},
		{"an unknown workspace", http.MethodPost, "/attachments/ghost", bearer, testPNG, http.StatusNotFound, ""},
		{"over the limit", http.MethodPost, "/attachments/main", bearer, append(bytes.Clone(testPNG), make([]byte, 1<<10)...), http.StatusRequestEntityTooLarge, ""},
		{"heic", http.MethodPost, "/attachments/main", bearer, heic, http.StatusUnsupportedMediaType, "HEIC"},
		{"not an image", http.MethodPost, "/attachments/main", bearer, []byte("#!/bin/sh"), http.StatusUnsupportedMediaType, "JPEG, PNG or WebP"},
		{"fetch without a bearer", http.MethodGet, "/attachments/main/" + strings.Repeat("0", 64), "", nil, http.StatusUnauthorized, ""},
		{"a bearer in the query is not read", http.MethodGet, "/attachments/main/" + strings.Repeat("0", 64) + "?token=" + bearer, "", nil, http.StatusUnauthorized, ""},
		{"nor on an upload", http.MethodPost, "/attachments/main?token=" + bearer, "", testPNG, http.StatusUnauthorized, ""},
		{"fetch a path", http.MethodGet, "/attachments/main/..%2Fpermissions.json", bearer, nil, http.StatusNotFound, ""},
		{"fetch what is not kept", http.MethodGet, "/attachments/main/" + strings.Repeat("0", 64), bearer, nil, http.StatusNotFound, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rec := do(h, tt.method, tt.target, tt.bearer, tt.body)
			if rec.Code != tt.code || !strings.Contains(rec.Body.String(), tt.says) {
				t.Fatalf("%d %q, want %d saying %q", rec.Code, rec.Body, tt.code, tt.says)
			}
		})
	}
}

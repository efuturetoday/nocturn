package gemini_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit/gemini"
)

// fakeGemini is a generateContent endpoint that keeps the request it was sent and answers with
// status and body.
type fakeGemini struct {
	status int
	body   string
	path   string
	key    string
	query  string
	req    map[string]any
}

func (f *fakeGemini) serve(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.path, f.key, f.query = r.URL.Path, r.Header.Get("x-goog-api-key"), r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &f.req)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(f.status)
		_, _ = io.WriteString(w, f.body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func answer(parts string, finish string) string {
	return `{"candidates":[{"content":{"role":"model","parts":[` + parts + `]},"finishReason":"` + finish + `"}]}`
}

func TestTranscribe_SendsTheRecordingInlineWithAStrictInstruction(t *testing.T) {
	f := &fakeGemini{status: 200, body: answer(`{"text":"Mach bitte das Licht aus.\n"}`, "STOP")}
	srv := f.serve(t)
	tr := gemini.NewTranscriber("secret-key", "models/gemini-test", gemini.WithBaseURL(srv.URL+"/"), gemini.WithHTTPClient(srv.Client()))

	got, err := tr.Transcribe(t.Context(), []byte("OggS..."), "audio/ogg")
	if err != nil {
		t.Fatalf("Transcribe: %v", err)
	}
	if got != "Mach bitte das Licht aus." {
		t.Fatalf("transcript = %q, want the words as spoken, trimmed", got)
	}
	if f.path != "/models/gemini-test:generateContent" {
		t.Errorf("path = %q", f.path)
	}
	// The key rides in a header, never in the URL where logs and errors would carry it.
	if f.key != "secret-key" || strings.Contains(f.query, "secret") {
		t.Errorf("key header = %q, query = %q", f.key, f.query)
	}
	system := f.req["systemInstruction"].(map[string]any)["parts"].([]any)[0].(map[string]any)["text"].(string)
	for _, word := range []string{"verbatim", "language they were spoken in", "Do not translate"} {
		if !strings.Contains(system, word) {
			t.Errorf("instruction %q lacks %q", system, word)
		}
	}
	parts := f.req["contents"].([]any)[0].(map[string]any)["parts"].([]any)
	inline := parts[0].(map[string]any)["inlineData"].(map[string]any)
	if inline["mimeType"] != "audio/ogg" || inline["data"] != base64.StdEncoding.EncodeToString([]byte("OggS...")) {
		t.Errorf("inlineData = %v", inline)
	}
}

func TestTranscribe_LeavesThoughtsOutAndSilenceEmpty(t *testing.T) {
	f := &fakeGemini{status: 200, body: answer(`{"text":"thinking about it","thought":true},{"text":"hello "},{"text":"there"}`, "STOP")}
	srv := f.serve(t)
	tr := gemini.NewTranscriber("k", "m", gemini.WithBaseURL(srv.URL))
	if got, err := tr.Transcribe(t.Context(), []byte{1}, "audio/webm"); err != nil || got != "hello there" {
		t.Fatalf("Transcribe = %q, %v", got, err)
	}
	f.body = answer(`{"text":"  \n"}`, "STOP")
	if got, err := tr.Transcribe(t.Context(), []byte{1}, "audio/webm"); err != nil || got != "" {
		t.Fatalf("silence = %q, %v; want an empty transcript", got, err)
	}
}

func TestTranscribe_Refusals(t *testing.T) {
	for _, tt := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"the API's error", 400, `{"error":{"code":400,"message":"Unsupported MIME type","status":"INVALID_ARGUMENT"}}`, "Unsupported MIME type"},
		{"a key it refuses", 403, `{"error":{"code":403,"message":"API key not valid","status":"PERMISSION_DENIED"}}`, "PERMISSION_DENIED"},
		{"not JSON", 502, `<html>bad gateway</html>`, "HTTP 502"},
		{"a blocked prompt", 200, `{"promptFeedback":{"blockReason":"SAFETY"}}`, "blocked (SAFETY)"},
		{"cut short", 200, answer(`{"text":"half of wh"}`, "MAX_TOKENS"), "stopped early (MAX_TOKENS)"},
		{"no candidate", 200, `{"candidates":[]}`, "no answer"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeGemini{status: tt.status, body: tt.body}
			srv := f.serve(t)
			tr := gemini.NewTranscriber("secret-key", "m", gemini.WithBaseURL(srv.URL))
			got, err := tr.Transcribe(t.Context(), []byte{1}, "audio/mp4")
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Transcribe = %q, %v; want an error naming %q", got, err, tt.want)
			}
			if strings.Contains(err.Error(), "secret-key") {
				t.Fatalf("the error carries the key: %v", err)
			}
		})
	}
}

func TestTranscribe_RefusesWhatCannotBeAsked(t *testing.T) {
	if _, err := gemini.NewTranscriber("k", "").Transcribe(t.Context(), []byte{1}, "audio/ogg"); err == nil {
		t.Error("transcribed without a model")
	}
	if _, err := gemini.NewTranscriber("k", "m").Transcribe(t.Context(), nil, "audio/ogg"); err == nil {
		t.Error("transcribed an empty recording")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	f := &fakeGemini{status: 200, body: answer(`{"text":"x"}`, "STOP")}
	srv := f.serve(t)
	if _, err := gemini.NewTranscriber("k", "m", gemini.WithBaseURL(srv.URL)).Transcribe(ctx, []byte{1}, "audio/ogg"); err == nil {
		t.Error("transcribed under a cancelled context")
	}
}

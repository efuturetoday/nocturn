package openai_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit/openai"
)

// fakeEndpoint is a chat completions endpoint that keeps the request it was sent and answers with
// status and body.
type fakeEndpoint struct {
	status int
	body   string
	path   string
	auth   string
	req    map[string]any
}

func (f *fakeEndpoint) serve(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.path, f.auth = r.URL.Path, r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &f.req)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(f.status)
		_, _ = io.WriteString(w, f.body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func completion(content, finish string) string {
	return `{"choices":[{"message":{"role":"assistant","content":` + content + `},"finish_reason":"` + finish + `"}]}`
}

func TestTranscribe_SendsTheRecordingAsInputAudio(t *testing.T) {
	f := &fakeEndpoint{status: 200, body: completion(`"Mach bitte das Licht aus.\n"`, "stop")}
	srv := f.serve(t)
	tr := openai.NewTranscriber(srv.URL+"/api/", "secret-key", "vendor/omni", openai.WithHTTPClient(srv.Client()))

	got, err := tr.Transcribe(t.Context(), []byte("RIFF...."), "audio/wav")
	if err != nil {
		t.Fatalf("Transcribe: %v", err)
	}
	if got != "Mach bitte das Licht aus." {
		t.Fatalf("transcript = %q", got)
	}
	if f.path != "/api/v1/chat/completions" || f.auth != "Bearer secret-key" || f.req["model"] != "vendor/omni" {
		t.Errorf("path %q, auth %q, model %v", f.path, f.auth, f.req["model"])
	}
	msgs := f.req["messages"].([]any)
	system := msgs[0].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	for _, word := range []string{"verbatim", "language they were spoken in", "Do not translate"} {
		if !strings.Contains(system, word) {
			t.Errorf("instruction %q lacks %q", system, word)
		}
	}
	part := msgs[1].(map[string]any)["content"].([]any)[0].(map[string]any)
	audio := part["input_audio"].(map[string]any)
	if part["type"] != "input_audio" || audio["format"] != "wav" || audio["data"] != base64.StdEncoding.EncodeToString([]byte("RIFF....")) {
		t.Errorf("audio part = %v", part)
	}
}

func TestTranscribe_LeavesThinkingOutAndSilenceEmpty(t *testing.T) {
	f := &fakeEndpoint{status: 200, body: completion(`"<think>It sounds German.</think>\nhallo"`, "stop")}
	srv := f.serve(t)
	tr := openai.NewTranscriber(srv.URL, "k", "m")
	if got, err := tr.Transcribe(t.Context(), []byte{1}, "audio/wav"); err != nil || got != "hallo" {
		t.Fatalf("Transcribe = %q, %v", got, err)
	}
	f.body = completion(`null`, "stop")
	if got, err := tr.Transcribe(t.Context(), []byte{1}, "audio/wav"); err != nil || got != "" {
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
		{"the endpoint's error", 400, `{"error":{"message":"No endpoints found that support input audio","code":404}}`, "support input audio"},
		{"not JSON", 502, `<html>bad gateway</html>`, "HTTP 502"},
		{"cut short", 200, completion(`"half of wh"`, "length"), "stopped early (length)"},
		{"no choice", 200, `{"choices":[]}`, "no answer"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeEndpoint{status: tt.status, body: tt.body}
			srv := f.serve(t)
			got, err := openai.NewTranscriber(srv.URL, "secret-key", "m").Transcribe(t.Context(), []byte{1}, "audio/wav")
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
	if _, err := openai.NewTranscriber("http://x", "k", "").Transcribe(t.Context(), []byte{1}, "audio/wav"); err == nil {
		t.Error("transcribed without a model")
	}
	if _, err := openai.NewTranscriber("http://x", "k", "m").Transcribe(t.Context(), nil, "audio/wav"); err == nil {
		t.Error("transcribed an empty recording")
	}
	if _, err := openai.NewTranscriber("http://x", "k", "m").Transcribe(t.Context(), []byte{1}, "video/mp4"); err == nil {
		t.Error("sent a type input_audio has no format for")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	f := &fakeEndpoint{status: 200, body: completion(`"x"`, "stop")}
	srv := f.serve(t)
	if _, err := openai.NewTranscriber(srv.URL, "k", "m").Transcribe(ctx, []byte{1}, "audio/wav"); err == nil {
		t.Error("transcribed under a cancelled context")
	}
}

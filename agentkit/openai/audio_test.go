package openai_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/openai"
)

type audioPart struct {
	Type       string `json:"type"`
	Text       string `json:"text"`
	InputAudio *struct {
		Data   string `json:"data"`
		Format string `json:"format"`
	} `json:"input_audio"`
}

func spoken(ref, content string, data []byte) agentkit.Message {
	return agentkit.Message{Role: agentkit.RoleUser, Content: content, Audio: &agentkit.Audio{MIME: "audio/wav", Ref: ref, DurationMs: 12_000, Data: data}}
}

func TestNext_Audio_SentAsInputAudio(t *testing.T) {
	var got sentRequest
	srv := newStreamServer(t, &got, `{"choices":[{"index":0,"delta":{"content":"done"}}]}`)
	c := openai.New(srv.URL, "key", "omni", openai.WithAudio())

	conv := []agentkit.Message{
		spoken("old", "", nil), {Role: agentkit.RoleAssistant, Content: "ok"},
		spoken("new", "", []byte("RIFF")),
	}
	if _, err := c.Next(context.Background(), conv, nil); err != nil {
		t.Fatalf("Next: %v", err)
	}
	// An earlier recording not loaded is its note; the loaded one is an input_audio part with its bytes.
	if old := decodeMessage(t, got.Messages[0]); string(old.Content) != `"[voice note, 0:12]"` {
		t.Fatalf("earlier message = %s", old.Content)
	}
	var parts []audioPart
	if err := json.Unmarshal(decodeMessage(t, got.Messages[2]).Content, &parts); err != nil {
		t.Fatalf("content is not a list of parts: %v", err)
	}
	if len(parts) != 1 || parts[0].Type != "input_audio" || parts[0].InputAudio == nil ||
		parts[0].InputAudio.Data != "UklGRg==" || parts[0].InputAudio.Format != "wav" || parts[0].Text != "" {
		t.Fatalf("parts = %+v, want one input_audio part with the bytes", parts)
	}
}

func TestNext_Audio_AModelThatHearsNone(t *testing.T) {
	var got sentRequest
	srv := newStreamServer(t, &got, `{"choices":[{"index":0,"delta":{"content":"ok"}}]}`)
	c := openai.New(srv.URL, "key", "text")

	// Written down: the words go, the recording does not.
	if _, err := c.Next(context.Background(), []agentkit.Message{spoken("r", "lights off", []byte("RIFF"))}, nil); err != nil {
		t.Fatalf("Next: %v", err)
	}
	if m := decodeMessage(t, got.Messages[0]); string(m.Content) != `"lights off"` {
		t.Fatalf("content = %s", m.Content)
	}
	// Nothing written down: refused, never answered as a note.
	got = sentRequest{}
	_, err := c.Next(context.Background(), []agentkit.Message{spoken("r", "", []byte("RIFF"))}, nil)
	if !errors.Is(err, agentkit.ErrNoAudioInput) || got.Model != "" {
		t.Fatalf("err = %v (sent %v), want ErrNoAudioInput before anything is sent", err, got.Model != "")
	}
}

func TestNext_Audio_AFormatInputAudioHasNot(t *testing.T) {
	var got sentRequest
	srv := newStreamServer(t, &got, `{"choices":[{"index":0,"delta":{"content":"ok"}}]}`)
	c := openai.New(srv.URL, "key", "omni", openai.WithAudio())
	m := spoken("r", "", []byte{1})
	m.Audio.MIME = "audio/x-unknown"
	if _, err := c.Next(context.Background(), []agentkit.Message{m}, nil); err == nil || !strings.Contains(err.Error(), "audio/x-unknown") {
		t.Fatalf("err = %v", err)
	}
}

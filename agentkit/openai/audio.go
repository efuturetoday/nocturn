package openai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	goopenai "github.com/sashabaranov/go-openai"

	"github.com/efuturetoday/nocturn/agentkit"
)

// partInputAudio is the content part type of a recording. go-openai's ChatMessagePart has no field
// for one, so userMessage writes a part of this type whose text is the recording's ref, and
// audioTransport replaces it, in the request body, with the part an endpoint reads:
//
//	{"type": "input_audio", "input_audio": {"data": "<base64>", "format": "wav"}}
//
// The bytes travel on the request's ctx (withRecordings) rather than through go-openai, which only
// ever sees the ref.
const partInputAudio goopenai.ChatMessagePartType = "input_audio"

type recordingsKey struct{}

// withRecordings puts the recordings conv carries with their bytes on ctx, by ref, for audioTransport.
// A recording of a type input_audio has no format for is an error.
func withRecordings(ctx context.Context, conv []agentkit.Message) (context.Context, error) {
	var recs map[string]inputAudio
	for _, m := range conv {
		a := m.Heard()
		if a == nil {
			continue
		}
		format, ok := audioFormats[a.MIME]
		if !ok {
			return ctx, fmt.Errorf("a %s recording cannot be sent as input audio", a.MIME)
		}
		if recs == nil {
			recs = map[string]inputAudio{}
		}
		recs[a.Ref] = inputAudio{Data: base64.StdEncoding.EncodeToString(a.Data), Format: format}
	}
	if recs == nil {
		return ctx, nil
	}
	return context.WithValue(ctx, recordingsKey{}, recs), nil
}

// audioTransport fills the recordings into a request whose ctx carries them (withRecordings): every
// content part of type input_audio named by a ref becomes the input_audio part with its bytes. Any
// other request passes through untouched.
type audioTransport struct {
	next http.RoundTripper
}

func (t audioTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	recs, _ := req.Context().Value(recordingsKey{}).(map[string]inputAudio)
	if len(recs) == 0 || req.Body == nil {
		return t.next.RoundTrip(req)
	}
	raw, err := io.ReadAll(req.Body)
	req.Body.Close()
	if err != nil {
		return nil, err
	}
	body, err := fillRecordings(raw, recs)
	if err != nil {
		return nil, fmt.Errorf("openai: recordings: %w", err)
	}
	out := req.Clone(req.Context())
	out.Body = io.NopCloser(bytes.NewReader(body))
	out.ContentLength = int64(len(body))
	out.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(body)), nil }
	return t.next.RoundTrip(out)
}

// fillRecordings rewrites a chat completion request's marked parts (partInputAudio, text = ref) into
// input_audio parts. Everything else of the body is kept as it was, numbers exactly.
func fillRecordings(raw []byte, recs map[string]inputAudio) ([]byte, error) {
	var req map[string]json.RawMessage
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, err
	}
	var msgs []map[string]json.RawMessage
	if err := json.Unmarshal(req["messages"], &msgs); err != nil {
		return nil, err
	}
	for _, m := range msgs {
		var parts []map[string]json.RawMessage
		if json.Unmarshal(m["content"], &parts) != nil {
			continue // plain text content
		}
		changed := false
		for i, p := range parts {
			var kind, ref string
			if json.Unmarshal(p["type"], &kind) != nil || kind != string(partInputAudio) {
				continue
			}
			if err := json.Unmarshal(p["text"], &ref); err != nil {
				return nil, err
			}
			rec, ok := recs[ref]
			if !ok {
				return nil, fmt.Errorf("no bytes for recording %q", ref)
			}
			filled, err := json.Marshal(contentPart{Type: string(partInputAudio), InputAudio: &rec})
			if err != nil {
				return nil, err
			}
			parts[i] = map[string]json.RawMessage{}
			if err := json.Unmarshal(filled, &parts[i]); err != nil {
				return nil, err
			}
			changed = true
		}
		if changed {
			content, err := json.Marshal(parts)
			if err != nil {
				return nil, err
			}
			m["content"] = content
		}
	}
	messages, err := json.Marshal(msgs)
	if err != nil {
		return nil, err
	}
	req["messages"] = messages
	return json.Marshal(req)
}

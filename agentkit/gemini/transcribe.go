package gemini

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// restBase is the Gemini API's REST root; generateContent is a POST under it.
const restBase = "https://generativelanguage.googleapis.com/v1beta"

// maxAnswerBytes bounds what is read of an answer. A transcript of minutes of speech is kilobytes; an
// endpoint that sends more is not answering the question.
const maxAnswerBytes = 1 << 20

// transcribeInstruction is the whole of what the model is asked. Strict on purpose: the transcript
// becomes the person's own message, so a model that answers, translates or tidies it would put words
// in their mouth.
const transcribeInstruction = "You transcribe voice notes. Write down the words spoken in the recording, " +
	"verbatim, in the language they were spoken in. Do not translate, summarise, answer, correct or " +
	"comment on them, and add no labels, timestamps, speaker names or quotation marks. Where several " +
	"languages are spoken, write each as it was spoken. If no words are spoken, answer with nothing at all."

// transcribePrompt is the text beside the recording in the request.
const transcribePrompt = "Transcribe this recording."

// Transcriber turns a recording into the words spoken in it with one generateContent request: the
// audio as inline data, a strict instruction to transcribe verbatim in the language spoken. It holds
// no connection, so one Transcriber serves concurrent calls.
//
// The key travels in the x-goog-api-key header, never in the URL, so it is not in a proxy's log or an
// error message.
type Transcriber struct {
	client *http.Client
	base   string
	apiKey string
	model  string
}

// TranscriberOption configures a Transcriber.
type TranscriberOption func(*Transcriber)

// WithHTTPClient sets the client requests are sent with (default http.DefaultClient). A nil client is
// ignored.
func WithHTTPClient(c *http.Client) TranscriberOption {
	return func(t *Transcriber) {
		if c != nil {
			t.client = c
		}
	}
}

// WithBaseURL points the Transcriber at another REST root than Google's, such as a test server or a
// gateway that speaks the same API.
func WithBaseURL(url string) TranscriberOption {
	return func(t *Transcriber) { t.base = strings.TrimSuffix(url, "/") }
}

// NewTranscriber builds a Transcriber that authenticates with apiKey and runs model (the bare id,
// e.g. "gemini-3.5-flash"; a "models/" prefix is accepted).
func NewTranscriber(apiKey, model string, opts ...TranscriberOption) *Transcriber {
	t := &Transcriber{client: http.DefaultClient, base: restBase, apiKey: apiKey, model: strings.TrimPrefix(model, "models/")}
	for _, o := range opts {
		o(t)
	}
	return t
}

// Transcribe returns the words spoken in audio, of type mime ("audio/webm", "audio/ogg", …), trimmed;
// "" when nothing was said. A refusal by the API, a blocked prompt and an answer cut short are errors:
// a partial transcript would send half of what somebody said as all of it.
func (t *Transcriber) Transcribe(ctx context.Context, audio []byte, mime string) (string, error) {
	if t.model == "" {
		return "", errors.New("gemini: no transcription model configured")
	}
	if len(audio) == 0 {
		return "", errors.New("gemini: an empty recording")
	}
	body, err := json.Marshal(generateRequest{
		SystemInstruction: &content{Parts: []part{{Text: transcribeInstruction}}},
		Contents: []content{{Role: "user", Parts: []part{
			{InlineData: &blob{MimeType: mime, Data: base64.StdEncoding.EncodeToString(audio)}},
			{Text: transcribePrompt},
		}}},
	})
	if err != nil {
		return "", fmt.Errorf("gemini: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.base+"/models/"+t.model+":generateContent", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("gemini: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", t.apiKey)
	res, err := t.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("gemini: transcribe: %w", err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxAnswerBytes))
	if err != nil {
		return "", fmt.Errorf("gemini: transcribe: %w", err)
	}
	var answer generateResponse
	if err := json.Unmarshal(raw, &answer); err != nil {
		return "", fmt.Errorf("gemini: transcribe: HTTP %d, an answer that is not JSON", res.StatusCode)
	}
	if res.StatusCode != http.StatusOK || answer.Error != nil {
		return "", answer.Error.err(res.StatusCode)
	}
	return answer.text()
}

// generateRequest is a generateContent request, as much of it as a transcription sends.
type generateRequest struct {
	SystemInstruction *content  `json:"systemInstruction,omitempty"`
	Contents          []content `json:"contents"`
}

// generateResponse is a generateContent answer, or the API's error.
type generateResponse struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text    string `json:"text"`
				Thought bool   `json:"thought"`
			} `json:"parts"`
		} `json:"content"`
		FinishReason string `json:"finishReason"`
	} `json:"candidates"`
	PromptFeedback *struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback"`
	Error *apiError `json:"error"`
}

// apiError is the API's own account of a refused request.
type apiError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Status  string `json:"status"`
}

func (e *apiError) err(status int) error {
	if e == nil {
		return fmt.Errorf("gemini: transcribe: HTTP %d", status)
	}
	return fmt.Errorf("gemini: transcribe: HTTP %d %s: %s", status, e.Status, e.Message)
}

// text is the first candidate's text, its thoughts left out.
func (r generateResponse) text() (string, error) {
	if r.PromptFeedback != nil && r.PromptFeedback.BlockReason != "" {
		return "", fmt.Errorf("gemini: transcribe: the recording was blocked (%s)", r.PromptFeedback.BlockReason)
	}
	if len(r.Candidates) == 0 {
		return "", errors.New("gemini: transcribe: no answer")
	}
	c := r.Candidates[0]
	switch c.FinishReason {
	case "", "STOP":
	default:
		return "", fmt.Errorf("gemini: transcribe: the answer stopped early (%s)", c.FinishReason)
	}
	var b strings.Builder
	for _, p := range c.Content.Parts {
		if !p.Thought {
			b.WriteString(p.Text)
		}
	}
	return strings.TrimSpace(b.String()), nil
}

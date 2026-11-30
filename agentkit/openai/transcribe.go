package openai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
)

// maxAnswerBytes bounds what is read of an answer. A transcript of minutes of speech is kilobytes; an
// endpoint that sends more is not answering the question.
const maxAnswerBytes = 1 << 20

// transcribeInstruction is the whole of what the model is asked, and the same as the Gemini
// transcriber's. Strict on purpose: the transcript becomes the person's own message, so a model that
// answers, translates or tidies it would put words in their mouth.
const transcribeInstruction = "You transcribe voice notes. Write down the words spoken in the recording, " +
	"verbatim, in the language they were spoken in. Do not translate, summarise, answer, correct or " +
	"comment on them, and add no labels, timestamps, speaker names or quotation marks. Where several " +
	"languages are spoken, write each as it was spoken. If no words are spoken, answer with nothing at all."

// transcribePrompt is the text beside the recording in the request.
const transcribePrompt = "Transcribe this recording."

// thinking is a reasoning model's thoughts written into its answer, which some providers leave in the
// content instead of a field of their own.
var thinking = regexp.MustCompile(`(?s)^\s*<think>.*?</think>`)

// audioFormats is the input_audio format of each recording type a transcriber is handed.
var audioFormats = map[string]string{
	"audio/wav":  "wav",
	"audio/mpeg": "mp3",
	"audio/ogg":  "ogg",
	"audio/aac":  "aac",
	"audio/flac": "flac",
	"audio/mp4":  "m4a",
	"audio/webm": "webm",
}

// Transcriber turns a recording into the words spoken in it with one chat completion on an
// OpenAI-compatible endpoint: the audio as an `input_audio` content part, a strict instruction to
// transcribe verbatim in the language spoken. The model must take audio input; which do is the
// endpoint's to say. It holds no connection, so one Transcriber serves concurrent calls.
//
// It speaks HTTP itself: one request, no stream, nothing go-openai would add.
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

// NewTranscriber builds a Transcriber for the endpoint at baseURL, as New takes it (its /v1 path is
// appended: "https://openrouter.ai/api"), authenticated with apiKey, running model.
func NewTranscriber(baseURL, apiKey, model string, opts ...TranscriberOption) *Transcriber {
	t := &Transcriber{client: http.DefaultClient, base: strings.TrimRight(baseURL, "/") + "/v1", apiKey: apiKey, model: model}
	for _, o := range opts {
		o(t)
	}
	return t
}

// Transcribe returns the words spoken in audio, of type mime ("audio/wav", …), trimmed; "" when
// nothing was said. A refusal by the endpoint and an answer cut short are errors: a partial
// transcript would send half of what somebody said as all of it.
func (t *Transcriber) Transcribe(ctx context.Context, audio []byte, mime string) (string, error) {
	if t.model == "" {
		return "", errors.New("openai: no transcription model configured")
	}
	if len(audio) == 0 {
		return "", errors.New("openai: an empty recording")
	}
	format, ok := audioFormats[mime]
	if !ok {
		return "", fmt.Errorf("openai: a %s recording cannot be sent as input audio", mime)
	}
	body, err := json.Marshal(completionRequest{
		Model: t.model,
		Messages: []requestMessage{
			{Role: "system", Content: []contentPart{{Type: "text", Text: transcribeInstruction}}},
			{Role: "user", Content: []contentPart{
				{Type: "input_audio", InputAudio: &inputAudio{Data: base64.StdEncoding.EncodeToString(audio), Format: format}},
				{Type: "text", Text: transcribePrompt},
			}},
		},
	})
	if err != nil {
		return "", fmt.Errorf("openai: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.base+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("openai: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+t.apiKey)
	res, err := t.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("openai: transcribe: %w", err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxAnswerBytes))
	if err != nil {
		return "", fmt.Errorf("openai: transcribe: %w", err)
	}
	var answer completionResponse
	if err := json.Unmarshal(raw, &answer); err != nil {
		return "", fmt.Errorf("openai: transcribe: HTTP %d, an answer that is not JSON", res.StatusCode)
	}
	if res.StatusCode != http.StatusOK || answer.Error != nil {
		return "", answer.Error.err(res.StatusCode)
	}
	return answer.text()
}

// completionRequest is a chat completion request, as much of it as a transcription sends.
type completionRequest struct {
	Model    string           `json:"model"`
	Messages []requestMessage `json:"messages"`
}

type requestMessage struct {
	Role    string        `json:"role"`
	Content []contentPart `json:"content"`
}

type contentPart struct {
	Type       string      `json:"type"`
	Text       string      `json:"text,omitempty"`
	InputAudio *inputAudio `json:"input_audio,omitempty"`
}

type inputAudio struct {
	Data   string `json:"data"` // base64
	Format string `json:"format"`
}

// completionResponse is a chat completion answer, or the endpoint's error.
type completionResponse struct {
	Choices []struct {
		Message struct {
			Content *string `json:"content"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Error *apiError `json:"error"`
}

// apiError is the endpoint's own account of a refused request.
type apiError struct {
	Message string `json:"message"`
	Code    any    `json:"code"`
}

func (e *apiError) err(status int) error {
	if e == nil {
		return fmt.Errorf("openai: transcribe: HTTP %d", status)
	}
	return fmt.Errorf("openai: transcribe: HTTP %d: %s", status, e.Message)
}

// text is the first choice's content, thoughts written into it left out.
func (r completionResponse) text() (string, error) {
	if len(r.Choices) == 0 {
		return "", errors.New("openai: transcribe: no answer")
	}
	c := r.Choices[0]
	switch c.FinishReason {
	case "", "stop":
	default:
		return "", fmt.Errorf("openai: transcribe: the answer stopped early (%s)", c.FinishReason)
	}
	if c.Message.Content == nil {
		return "", nil
	}
	return strings.TrimSpace(thinking.ReplaceAllString(*c.Message.Content, "")), nil
}

package openai_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/openai"
)

// wireMessage is one message as the adapter put it on the wire: content is a string for text and a
// list of parts once an image rides along.
type wireMessage struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

type wirePart struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	ImageURL *struct {
		URL    string `json:"url"`
		Detail string `json:"detail"`
	} `json:"image_url"`
}

func decodeMessage(t *testing.T, raw json.RawMessage) wireMessage {
	t.Helper()
	var m wireMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("decode message %s: %v", raw, err)
	}
	return m
}

func TestNext_Images_SentAsContentParts(t *testing.T) {
	var got sentRequest
	srv := newStreamServer(t, &got, `{"choices":[{"index":0,"delta":{"content":"a cat"}}]}`)
	c := openai.New(srv.URL, "key", "gpt-x", openai.WithImages())

	conv := []agentkit.Message{{
		Role: agentkit.RoleUser, Content: "what is this?",
		Images: []agentkit.Image{{MIME: "image/png", Ref: "r1", Data: []byte("PNG")}},
	}}
	if _, err := c.Next(context.Background(), conv, nil); err != nil {
		t.Fatalf("Next: %v", err)
	}
	m := decodeMessage(t, got.Messages[0])
	var parts []wirePart
	if err := json.Unmarshal(m.Content, &parts); err != nil {
		t.Fatalf("content %s is not a list of parts: %v", m.Content, err)
	}
	if len(parts) != 2 || parts[0].Type != "text" || parts[0].Text != "what is this?" {
		t.Fatalf("parts = %+v, want the text first", parts)
	}
	if parts[1].Type != "image_url" || parts[1].ImageURL == nil ||
		parts[1].ImageURL.URL != "data:image/png;base64,UE5H" || parts[1].ImageURL.Detail != "auto" {
		t.Fatalf("image part = %+v, want an inline data URL", parts[1])
	}
}

func TestNext_Images_ATextModelRefusesANewImage(t *testing.T) {
	var got sentRequest
	srv := newStreamServer(t, &got, `{"choices":[{"index":0,"delta":{"content":"ok"}}]}`)
	c := openai.New(srv.URL, "key", "gpt-text")

	_, err := c.Next(context.Background(), []agentkit.Message{{
		Role: agentkit.RoleUser, Content: "look",
		Images: []agentkit.Image{{MIME: "image/jpeg", Ref: "r", Data: []byte{1}}},
	}}, nil)
	if !errors.Is(err, agentkit.ErrNoImageInput) {
		t.Fatalf("err = %v, want ErrNoImageInput", err)
	}
	if got.Model != "" {
		t.Fatal("a refused turn still reached the endpoint")
	}
}

func TestNext_Images_ATextModelIsToldOfEarlierImages(t *testing.T) {
	var got sentRequest
	srv := newStreamServer(t, &got, `{"choices":[{"index":0,"delta":{"content":"ok"}}]}`)
	c := openai.New(srv.URL, "key", "gpt-text")

	conv := []agentkit.Message{
		{Role: agentkit.RoleUser, Content: "look", Images: []agentkit.Image{{MIME: "image/jpeg", Ref: "r", Data: []byte{1}}}},
		{Role: agentkit.RoleAssistant, Content: "a dog"},
		{Role: agentkit.RoleUser, Content: "and now?"},
	}
	if _, err := c.Next(context.Background(), conv, nil); err != nil {
		t.Fatalf("Next: %v", err)
	}
	var text string
	if err := json.Unmarshal(decodeMessage(t, got.Messages[0]).Content, &text); err != nil {
		t.Fatalf("earlier message is not plain text: %v", err)
	}
	if text != "look\n"+agentkit.ImageNote {
		t.Fatalf("earlier message = %q, want its text and the note", text)
	}
}

func TestNext_WithoutEffort_SendsNone(t *testing.T) {
	var got sentRequest
	srv := newStreamServer(t, &got, `{"choices":[{"index":0,"delta":{"content":"ok"}}]}`)
	c := openai.New(srv.URL, "key", "gpt-4o", openai.WithEffort(agentkit.EffortHigh), openai.WithoutEffort())

	if _, err := c.Next(context.Background(), []agentkit.Message{{Role: agentkit.RoleUser, Content: "hi"}}, nil); err != nil {
		t.Fatalf("Next: %v", err)
	}
	if got.ReasoningEffort != "" {
		t.Fatalf("reasoning_effort = %q, want none for a model that takes none", got.ReasoningEffort)
	}
}

func TestNext_Images_AToolCallsImagesFollowTheBatchAsAUserMessage(t *testing.T) {
	var got sentRequest
	srv := newStreamServer(t, &got, `{"choices":[{"index":0,"delta":{"content":"here"}}]}`)
	c := openai.New(srv.URL, "key", "gpt-x", openai.WithImages())

	conv := []agentkit.Message{
		{Role: agentkit.RoleUser, Content: "draw two"},
		{Role: agentkit.RoleAssistant, ToolCalls: []agentkit.ToolCall{{ID: "a", Tool: "image_generate"}, {ID: "b", Tool: "time_now"}}},
		{Role: agentkit.RoleTool, ToolCallID: "a", Content: "made", Images: []agentkit.Image{{MIME: "image/png", Ref: "r1", Data: []byte("PNG")}, {MIME: "image/png", Ref: "r2"}}},
		{Role: agentkit.RoleTool, ToolCallID: "b", Content: "noon"},
	}
	if _, err := c.Next(context.Background(), conv, nil); err != nil {
		t.Fatalf("Next: %v", err)
	}
	if len(got.Messages) != 5 {
		t.Fatalf("sent %d messages, want the four and one carrying the images", len(got.Messages))
	}
	result := decodeMessage(t, got.Messages[2])
	var text string
	if err := json.Unmarshal(result.Content, &text); err != nil || result.Role != "tool" {
		t.Fatalf("tool result %s: %v", got.Messages[2], err)
	}
	if text != "made\n"+agentkit.ImageNote {
		t.Fatalf("tool result text %q, want its content and a note for the image without bytes", text)
	}
	if decodeMessage(t, got.Messages[3]).Role != "tool" {
		t.Fatal("the images split the batch of tool results")
	}
	images := decodeMessage(t, got.Messages[4])
	var parts []wirePart
	if err := json.Unmarshal(images.Content, &parts); err != nil || images.Role != "user" {
		t.Fatalf("after the batch %s: %v", got.Messages[4], err)
	}
	if len(parts) != 2 || parts[0].Type != "text" || parts[1].ImageURL == nil || parts[1].ImageURL.URL != "data:image/png;base64,UE5H" {
		t.Fatalf("parts %+v, want a caption and the one image with bytes", parts)
	}
}

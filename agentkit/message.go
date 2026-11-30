package agentkit

import (
	"fmt"
	"strings"
)

// Role is a message author.
type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

// Message is one conversation turn. A tool result is a RoleTool message whose ToolCallID
// links it to the call it answers (native id association, not positional). The optional fields carry
// omitempty so a persisted transcript stays clean — a plain message serializes to just role +
// content, without null tool-call clutter.
//
// A message's content is its context, its text, the images it carries and the recording it was spoken
// as, in that order. That is the whole of the provider-neutral form: each adapter renders them as its
// own provider's parts, and a model that hears no audio is shown the text alone (Shown).
//
// Context is text the caller attached to a user message for the model: not the person's words, which
// are Content alone. A surface shows the person's words and, in place of the context, its
// ContextLabel, a short name for what it is about; the model is shown the context before the words.
type Message struct {
	Role         Role       `json:"role"`
	Content      string     `json:"content,omitempty"`
	Context      string     `json:"context,omitempty"`      // set on a user message the caller gave the model something to go with
	ContextLabel string     `json:"contextLabel,omitempty"` // what a surface shows in the context's place
	Images       []Image    `json:"images,omitempty"`       // set on a user message that came with pictures, and on a tool result whose call made some
	Audio        *Audio     `json:"audio,omitempty"`        // set on a user message that was spoken
	ToolCalls    []ToolCall `json:"toolCalls,omitempty"`    // set on an assistant message that issues calls
	ToolCallID   string     `json:"toolCallID,omitempty"`   // set on a tool-result message
	DurationMs   int64      `json:"durationMs,omitempty"`   // wall-clock of the tool call, on a tool-result message
}

// Image is a picture a message carries. Ref is the consumer's name for it and, with MIME, the only
// part a store keeps: Data, the bytes, is loaded for the model when a turn is sent (WithMedia) and is
// never serialized, so a transcript holds references and not megabytes of base64.
type Image struct {
	MIME string `json:"mime"` // "image/jpeg", "image/png", "image/webp"
	Ref  string `json:"ref"`
	Data []byte `json:"-"`
}

// Audio is the recording a user message was spoken as. Its message's Content is the transcript when
// one was made, and empty when the recording went to a model that hears it. Ref is the consumer's
// name for it, as for an Image; Data, the bytes, is loaded for the model per turn (WithMedia) and
// never serialized.
type Audio struct {
	MIME       string `json:"mime"` // "audio/wav", …
	Ref        string `json:"ref"`
	DurationMs int64  `json:"durationMs,omitempty"`
	Data       []byte `json:"-"`
}

// AudioNote stands in a message's text for a recording with no words written down that a model is
// not sent: "[voice note, 0:12]".
func AudioNote(a Audio) string {
	s := max(a.DurationMs, 0) / 1000
	return fmt.Sprintf("[voice note, %d:%02d]", s/60, s%60)
}

// ImageNote stands in a message's text for an image the model is not sent: one older than the
// history it is given (WithMedia), one that could not be loaded, or any image at all for a model that
// takes none. The model learns that something stood there instead of meeting a gap.
const ImageNote = "[an image was attached here; it is not shown]"

// Said is m's words as a surface without a player shows them (a list's preview, a terminal): its
// content, or the AudioNote of a recording nothing was written down from.
func (m Message) Said() string {
	if m.Content == "" && m.Audio != nil {
		return AudioNote(*m.Audio)
	}
	return m.Content
}

// Heard is the recording m carries with its bytes, for an adapter whose model hears audio; nil when
// it carries none or it was not loaded.
func (m Message) Heard() *Audio {
	if m.Audio == nil || len(m.Audio.Data) == 0 {
		return nil
	}
	return m.Audio
}

// Shown is m as a model is shown it: its context, a blank line and its text (the context alone when
// there is no text), with an ImageNote for
// every image that has no Data, and the images that do. A recording without Data and without a
// transcript stands as its AudioNote; one with Data is the adapter's to send (Heard). An adapter
// renders a message through it, so nothing is sent empty and nothing vanishes without a trace.
func (m Message) Shown() (text string, images []Image) {
	text = m.Content
	if m.Heard() == nil {
		text = m.Said()
	}
	switch {
	case m.Context == "":
	case text == "":
		text = m.Context
	default:
		text = m.Context + "\n\n" + text
	}
	for _, img := range m.Images {
		if len(img.Data) == 0 {
			text = strings.TrimSpace(text + "\n" + ImageNote)
			continue
		}
		images = append(images, img)
	}
	return text, images
}

// Input is one user turn: what was said, the images that came with it, the recording it was spoken as
// (nil when it was written; Text is then its transcript), what the caller gives the model to go with
// it, and how this turn is to be answered. Context and ContextLabel become the user message's own
// (Message.Context): Text stays the person's words alone. Model and Effort override the session's own
// (WithModel, WithEffort) for this turn alone; empty leaves them as they are.
type Input struct {
	Text         string
	Images       []Image
	Audio        *Audio
	Context      string
	ContextLabel string
	Model        string
	Effort       Effort
}

// Message is in as the user message a session keeps of it.
func (in Input) Message() Message {
	return Message{Role: RoleUser, Content: in.Text, Context: in.Context, ContextLabel: in.ContextLabel, Images: in.Images, Audio: in.Audio}
}

// ToolCall is one model-issued call, carrying the id used to match its result.
type ToolCall struct {
	ID   string `json:"id"`
	Tool string `json:"tool"`
	Args string `json:"args"` // JSON
}

// Step is the LLM's output for one Next: either a final Answer or a batch of ToolCalls, plus the
// TokenCount of THIS round-trip (the adapter fills it from the provider response — no tokenizer).
type Step struct {
	Answer    string
	ToolCalls []ToolCall
	Tokens    TokenCount
}

// TokenCount is a prompt/completion token count. From a Step it is one round-trip; on TurnEnd it
// is the turn total (the sum of every round-trip = what you are BILLED, since history is re-sent
// each call). To gauge context-window fill instead, read the LAST round-trip's Prompt, not the sum.
type TokenCount struct {
	Prompt     int
	Completion int
	Total      int
}

// add accumulates o into t (used to sum a turn's round-trips).
func (t *TokenCount) add(o TokenCount) {
	t.Prompt += o.Prompt
	t.Completion += o.Completion
	t.Total += o.Total
}

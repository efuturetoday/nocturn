package view

import (
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/chat"
)

// Source is which store a chat lives in: a person's chats, or an agent's runs.
type Source string

const (
	SourceUser  Source = "user"
	SourceAgent Source = "agent"
)

// Chat is one conversation as a list shows it. It is unread while Updated is later than Read, and a
// chat nobody has read carries no Read at all.
type Chat struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Source  Source    `json:"source"`
	Agent   string    `json:"agent,omitempty"` // the owning agent, on an agent run
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
	Read    time.Time `json:"read,omitzero"`
	Turns   int       `json:"turns"`
	Preview string    `json:"preview,omitempty"` // the last message's first line
	// Err is how the last turn ended when it did not end well; an agent run's outcome.
	Err string `json:"err,omitempty"`
	// Model is the preset the chat runs on and Effort its reasoning effort; "" is the default for
	// either (model.list names the default preset).
	Model  string `json:"model,omitempty"`
	Effort Effort `json:"effort,omitempty"`
}

// Unread reports whether the chat changed since anyone last read it.
func (c Chat) Unread() bool { return c.Updated.After(c.Read) }

// ChatOf is one chat's view, for a list or for the broadcast that one of them changed.
func ChatOf(m chat.Meta) Chat {
	return Chat{
		ID: m.ID, Name: m.Name, Source: Source(m.Source), Agent: m.Agent,
		Created: m.Created, Updated: m.Updated, Read: m.Read,
		Turns: m.Turns, Preview: m.Preview, Err: m.Err,
		Model: m.Model, Effort: Effort(m.Effort),
	}
}

// Chats is one store's chats. nil when the store holds none, as the store leaves it.
func Chats(s Transcripts) ([]Chat, error) {
	metas, err := s.List()
	if err != nil {
		return nil, err
	}
	return ChatsOf(metas), nil
}

// ChatsOf is the view of chats already listed.
func ChatsOf(metas []chat.Meta) []Chat { return list(metas, ChatOf) }

// Message is one message of a persisted transcript. An assistant message that only issued calls has
// no content and carries ToolCalls; a tool result names the call it answers in ToolCallID and carries
// the images its call made; a user message may carry the images that came with it, and the context
// the model was given with it, which is not the person's words: Content is those alone.
type Message struct {
	Role       string          `json:"role" tstype:"'system' | 'user' | 'assistant' | 'tool'"`
	Content    string          `json:"content,omitempty"`
	Context    *MessageContext `json:"context,omitempty"`
	Images     []Image         `json:"images,omitempty"`
	Audio      *Audio          `json:"audio,omitempty"` // a voice note: Content is its transcript
	ToolCalls  []ToolCall      `json:"toolCalls,omitempty"`
	ToolCallID string          `json:"toolCallID,omitempty"`
	DurationMs int64           `json:"durationMs,omitempty"` // a tool result's wall-clock
}

// MessageContext is what a user message carried for the model beside the person's words: Text as the
// model read it, Label the short name a surface shows in its place ("" when it has none). A surface
// shows the label, never the text as something the person said.
type MessageContext struct {
	Label string `json:"label,omitempty"`
	Text  string `json:"text"`
}

// ContextOf is the view of a message's context, nil when it carries none.
func ContextOf(text, label string) *MessageContext {
	if text == "" {
		return nil
	}
	return &MessageContext{Label: label, Text: text}
}

// ToolCall is one call an assistant message issued, with the id its result answers to.
type ToolCall struct {
	ID   string `json:"id"`
	Tool string `json:"tool"`
	Args string `json:"args"` // JSON
}

// ToolNode is one call in a turn's tool forest. Parent is the enclosing call's id, 0 at the top,
// which is how nested and sub-agent calls the transcript never sees are drawn where they ran. Blocks
// are what the call showed the person, drawn where it ran.
type ToolNode struct {
	ID         uint64  `json:"id"`
	Parent     uint64  `json:"parent"`
	Tool       string  `json:"tool"`
	Args       string  `json:"args,omitempty"`
	Result     string  `json:"result,omitempty"`
	Err        string  `json:"err,omitempty"`
	DurationMs int64   `json:"durationMs,omitempty"`
	Blocks     []Block `json:"blocks,omitempty"`
}

// Block is something a tool call showed the person instead of telling the model (ADR-33): untrusted
// model output, which the app draws with its own libraries or in a sandboxed frame and never as
// markup of its own. Kind names the tool's kind of block ("chart", "table", …) and so how the app
// draws it and what Body holds; the set is the show tools' and the app's renderers', not the wire's,
// so a new kind is no change here.
//
// ID names the block in its chat, and Replaces is the ID of the earlier block it is a new version of:
// the app shows a block's versions as one box at the newest, whatever their kinds. Both are absent on
// a block shown before blocks had ids.
type Block struct {
	ID       string `json:"id,omitempty"`
	Kind     string `json:"kind"`
	Title    string `json:"title,omitempty"`
	Body     string `json:"body"`
	Replaces string `json:"replaces,omitempty"`
}

// Blocks is the view of a call's blocks, nil when it showed none.
func Blocks(bs []agentkit.Block) []Block {
	return list(bs, func(b agentkit.Block) Block {
		return Block{ID: b.ID, Kind: b.Kind, Title: b.Title, Body: b.Body, Replaces: b.Replaces}
	})
}

// Transcript is a chat's finished turns: its messages, and the tool forest of each turn (tools[k]
// belongs to the k-th turn), which carries the nesting the flat messages cannot.
//
// Both lists are [] rather than null when the chat has nothing yet. A turn's own group in the forest
// stays as the store left it, null included: the app falls back to the transcript's flat calls for a
// group that has none.
func Transcript(msgs []agentkit.Message, forest [][]chat.ToolNode) ([]Message, [][]ToolNode) {
	messages := items(msgs, messageOf)
	tools := items(forest, func(group []chat.ToolNode) []ToolNode { return list(group, toolNodeOf) })
	return messages, tools
}

func messageOf(m agentkit.Message) Message {
	return Message{
		Role:    string(m.Role),
		Content: m.Content,
		Context: ContextOf(m.Context, m.ContextLabel),
		Images:  Images(m.Images),
		Audio:   AudioOf(m.Audio),
		ToolCalls: list(m.ToolCalls, func(tc agentkit.ToolCall) ToolCall {
			return ToolCall{ID: tc.ID, Tool: tc.Tool, Args: tc.Args}
		}),
		ToolCallID: m.ToolCallID,
		DurationMs: m.DurationMs,
	}
}

func toolNodeOf(n chat.ToolNode) ToolNode {
	return ToolNode{
		ID: n.ID, Parent: n.Parent, Tool: n.Tool,
		Args: n.Args, Result: n.Result, Err: n.Err, DurationMs: n.DurationMs,
		Blocks: Blocks(n.Blocks),
	}
}

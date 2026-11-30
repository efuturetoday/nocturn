package serve

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/chat"
	"github.com/efuturetoday/nocturn/internal/models"
	"github.com/efuturetoday/nocturn/internal/view"
)

// ── client → server (cmd) ────────────────────────────────────────────────────

// ChatSubmit sends a message to the chat with id ID — the client MINTS the id (crypto-random hex),
// so the request is self-identifying: an unknown id starts that chat (create-on-first-submit), a
// known one appends. No server-minted id, no chat.opened round-trip, no correlation problem. The
// server validates the id (ValidID) before it is ever a filesystem key.
// Kind selects which chat store a command targets: "" (or "user") the user chats, "agent" the agent
// runs. The client sends it on every store-addressed chat.* command, so the one handler set serves
// both managers; the client never needs to derive the store (it holds the kind statelessly, per
// conversation). The only agent-specific wire beyond this is the roster (agent.list) and the trigger
// (agent.fire).
//
// Images are refs of images uploaded first (POST /attachments/{ws}); the daemon reads each one's type
// from its bytes, never from the client. Audio makes the message a voice note: the ref of a recording
// uploaded the same way, whose transcript is the message's text, so Text is then empty. Model and
// Effort override the chat's settings for this one turn; "" leaves them as chat.configure set them.
type ChatSubmit struct {
	Cmd    string     `json:"cmd" tstype:"'chat.submit'"`
	Ws     string     `json:"ws"`
	Kind   string     `json:"kind" tstype:"view.Source"`
	Text   string     `json:"text"`
	ID     string     `json:"id"`
	Images []string   `json:"images,omitempty"`
	Audio  *VoiceNote `json:"audio,omitempty"`
	Model  string     `json:"model,omitempty"`
	Effort string     `json:"effort,omitempty" tstype:"view.Effort"`
}

// VoiceNote is the recording a submit is spoken as: its ref, and how long the recorder ran, which is
// shown beside the play key and never checked.
type VoiceNote struct {
	Ref        string `json:"ref"`
	DurationMs int64  `json:"durationMs"`
}

// ChatRetry runs a chat's last turn again (client → server), a failed turn retried and a good one
// regenerated alike: the daemon drops what the turn left after the owner's message, its answer and
// tool calls, and runs the turn anew on
// the transcript before it with the same message (text, images, recording), on the chat's settings as
// they are now — so a model fixed with chat.configure first answers it. The owner's message is kept
// once. Refused while a turn runs or when the chat has no turn; every device is told with chat.retried,
// then the turn streams as any other.
type ChatRetry struct {
	Cmd  string `json:"cmd" tstype:"'chat.retry'"`
	Ws   string `json:"ws"`
	Kind string `json:"kind" tstype:"view.Source"`
	ID   string `json:"id"`
}

// ChatConfigure sets how a chat's turns are answered from its next message on: the model preset (""
// = the default) and the reasoning effort ("" = the model's default). Both are set together, as
// sent. A chat that has not begun may be configured, so a person can pick a model before writing.
type ChatConfigure struct {
	Cmd    string `json:"cmd" tstype:"'chat.configure'"`
	Ws     string `json:"ws"`
	Kind   string `json:"kind" tstype:"view.Source"`
	ID     string `json:"id"`
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty" tstype:"view.Effort"`
}

// ChatOpen resumes a chat in workspace Ws: the server replies with a ChatSnapshot, then streams turns.
type ChatOpen struct {
	Cmd  string `json:"cmd" tstype:"'chat.open'"`
	Ws   string `json:"ws"`
	Kind string `json:"kind" tstype:"view.Source"`
	ID   string `json:"id"`
}

// ChatListCmd requests a workspace's chat list; Kind selects the store ("" user | "agent" runs).
type ChatListCmd struct {
	Cmd  string `json:"cmd" tstype:"'chat.list'"`
	Ws   string `json:"ws"`
	Kind string `json:"kind" tstype:"view.Source"`
}

// ChatCancel aborts a chat's running turn (id-addressed; the chat and session stay open).
type ChatCancel struct {
	Cmd  string `json:"cmd" tstype:"'chat.cancel'"`
	Ws   string `json:"ws"`
	Kind string `json:"kind" tstype:"view.Source"`
	ID   string `json:"id"`
}

// ChatMarkRead advances a chat's shared read cursor in the Kind-selected store.
type ChatMarkRead struct {
	Cmd  string `json:"cmd" tstype:"'chat.markRead'"`
	Ws   string `json:"ws"`
	Kind string `json:"kind" tstype:"view.Source"`
	ID   string `json:"id"`
}

// ChatRename gives a chat a name of the person's own (client → server): one line of up to 120
// characters. Every device's list takes the new name from the chat.activity that follows. It takes
// `manage`, as removing things from the household does.
type ChatRename struct {
	Cmd  string `json:"cmd" tstype:"'chat.rename'"`
	Ws   string `json:"ws"`
	Kind string `json:"kind" tstype:"view.Source"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ChatDelete removes a chat or an agent run and its transcript for good (client → server), stopping it
// first if it is running. Every device is told with chat.deleted. It takes `manage`.
type ChatDelete struct {
	Cmd  string `json:"cmd" tstype:"'chat.delete'"`
	Ws   string `json:"ws"`
	Kind string `json:"kind" tstype:"view.Source"`
	ID   string `json:"id"`
}

// ── server → client (type) ───────────────────────────────────────────────────

// ChatDeleted is broadcast to every device when a chat or run was deleted, so each drops it from its
// list and closes it if it is showing it.
type ChatDeleted struct {
	Type string `json:"type" tstype:"'chat.deleted'"`
	Ws   string `json:"ws"`
	Kind string `json:"kind" tstype:"view.Source"`
	ID   string `json:"id"`
}

// The streaming events all carry ChatID: every live session broadcasts to EVERY device (no
// per-connection subscription), so the client routes each event to the right chat and drops those
// for a chat it isn't showing.

// ChatToken is one answer-text delta.
type ChatToken struct {
	Type   string `json:"type" tstype:"'chat.token'"`
	ChatID string `json:"chatId"`
	Frame  uint64 `json:"frame"`
	Text   string `json:"text"`
}

// ChatThinking is one reasoning-text delta.
type ChatThinking struct {
	Type   string `json:"type" tstype:"'chat.thinking'"`
	ChatID string `json:"chatId"`
	Frame  uint64 `json:"frame"`
	Text   string `json:"text"`
}

// ChatTool is a tool call's start or end.
type ChatTool struct {
	Type       string `json:"type" tstype:"'chat.tool'"`
	ChatID     string `json:"chatId"`
	Phase      string `json:"phase" tstype:"'start' | 'end'"`
	Frame      uint64 `json:"frame"`
	ID         uint64 `json:"id"`
	Tool       string `json:"tool"`
	Args       string `json:"args"`
	Result     string `json:"result,omitempty"`
	Err        string `json:"err,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"` // end only — the call's wall-clock (server-measured)
	// Images are the pictures the call made (end only), by the ref they are fetched by; a top-level
	// call's are its result message's, which the transcript keeps.
	Images []view.Image `json:"images,omitempty"`
	// Blocks is what the call showed the person (end only): a chart, a table, a diagram, a page.
	Blocks []view.Block `json:"blocks,omitempty"`
}

// ChatTurnStart opens a turn: the client starts a fresh assistant bubble from it, so the answer
// bubble comes deterministically from the stream — a locally-sent turn and a backend-initiated one
// (wake resume, agent run, another device) render identically.
type ChatTurnStart struct {
	Type   string `json:"type" tstype:"'chat.turnStart'"`
	ChatID string `json:"chatId"`
	Frame  uint64 `json:"frame"`
}

// ChatRetried is broadcast when a chat's last turn was dropped to run again (chat.retry), before the
// retried turn's chat.turnStart: a device showing the chat takes away what that turn left after
// the owner's message, which stays, and shows the chat as running.
type ChatRetried struct {
	Type   string `json:"type" tstype:"'chat.retried'"`
	ChatID string `json:"chatId"`
}

// ChatTurnEnd closes a turn, with the stop reason (if any) and the turn's total tokens.
type ChatTurnEnd struct {
	Type   string `json:"type" tstype:"'chat.turnEnd'"`
	ChatID string `json:"chatId"`
	Frame  uint64 `json:"frame"`
	Err    string `json:"err,omitempty"`
	Tokens int    `json:"tokens"`
}

// ChatConfigured tells every device a chat's settings changed, so each shows the model it now runs
// on — including a chat not yet in any list, which no chat.activity would mention.
type ChatConfigured struct {
	Type   string      `json:"type" tstype:"'chat.configured'"`
	Ws     string      `json:"ws"`
	Kind   string      `json:"kind" tstype:"view.Source"`
	ID     string      `json:"id"`
	Model  string      `json:"model,omitempty"`
	Effort view.Effort `json:"effort,omitempty"`
}

// ChatSnapshot is a chat's persisted transcript plus its per-turn tool forest, sent on open so the
// client can render both the conversation and the nested tool calls (Tools[k] belongs to the k-th
// turn). Tools reconstructs nesting the flat transcript can't — nested and sub-agent calls.
//
// The running turn (if any) is NOT yet in the transcript. Rather than ship a server-materialized
// render model, the snapshot carries it as raw material the client folds with its ONE reducer:
// InflightInput is the user's message (recorded on submit, not a stream event), InflightContext what
// it carries for the model, and InflightEvents are the turn's wire events so far — the same events the
// live broadcast delivers. The client replays them so a reopen mid-turn renders by the same path as
// the live stream. InflightRunning gates it (a turn can be running with input recorded before its
// first event streams).
type ChatSnapshot struct {
	Type            string               `json:"type" tstype:"'chat.snapshot'"`
	ID              string               `json:"id"`
	Messages        []view.Message       `json:"messages"`
	Tools           [][]view.ToolNode    `json:"tools"`
	InflightRunning bool                 `json:"inflightRunning,omitempty"`
	InflightInput   string               `json:"inflightInput,omitempty"`
	InflightImages  []view.Image         `json:"inflightImages,omitempty"`
	InflightAudio   *view.Audio          `json:"inflightAudio,omitempty"`
	InflightContext *view.MessageContext `json:"inflightContext,omitempty"`
	InflightEvents  []any                `json:"inflightEvents,omitempty" tstype:"ServerEvent[]"`
}

// ChatActivity is pushed to every device when a chat changes (a turn ends, a markRead) so their
// lists update — its unread dot raises or clears without the device streaming that chat.
type ChatActivity struct {
	Type string    `json:"type" tstype:"'chat.activity'"`
	Ws   string    `json:"ws"`
	Chat view.Chat `json:"chat"`
}

// ChatList is a workspace's chat list, replying to chat.list. Kind echoes the requested store
// ("" user | "agent") so a client that lists both routes each result to the right view.
type ChatList struct {
	Type  string      `json:"type" tstype:"'chat.list'"`
	Ws    string      `json:"ws"`
	Kind  string      `json:"kind,omitempty" tstype:"view.Source"`
	Chats []view.Chat `json:"chats"`
}

// requireKind enforces that a store-addressed chat command names a valid store — "user" or "agent".
// Kind is mandatory (never defaulted): the client holds it per conversation and sends it on every
// chat.* command, so a missing or unknown kind is a client bug, rejected rather than silently treated
// as user chats.
func (c *conn) requireKind(ctx context.Context, kind string) bool {
	if kind == "user" || kind == "agent" {
		return true
	}
	c.badRequest(ctx, "missing or invalid kind (want \"user\" or \"agent\")")
	return false
}

// chat dispatches a chat.* action.
func (c *conn) chat(ctx context.Context, cmd string, data []byte) {
	switch cmd {
	case "chat.submit":
		var m ChatSubmit
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad chat.submit")
			return
		}
		c.chatSubmit(ctx, m)
	case "chat.retry":
		var m ChatRetry
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad chat.retry")
			return
		}
		c.chatRetry(ctx, m)
	case "chat.configure":
		var m ChatConfigure
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad chat.configure")
			return
		}
		c.chatConfigure(ctx, m)
	case "chat.open":
		var m ChatOpen
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad chat.open")
			return
		}
		c.chatOpen(ctx, m)
	case "chat.list":
		var m ChatListCmd
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad chat.list")
			return
		}
		c.chatList(ctx, m)
	case "chat.cancel":
		var m ChatCancel
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad chat.cancel")
			return
		}
		if !c.requireKind(ctx, m.Kind) {
			return
		}
		if ws, ok := c.workspace(ctx, m.Ws); ok {
			ws.Chats().Manager(m.Kind).Cancel(m.ID)
		}
	case "chat.markRead":
		var m ChatMarkRead
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad chat.markRead")
			return
		}
		if !c.requireKind(ctx, m.Kind) {
			return
		}
		if ws, ok := c.workspace(ctx, m.Ws); ok {
			ws.Chats().MarkRead(m.Kind, m.ID)
		}
	case "chat.rename":
		var m ChatRename
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad chat.rename")
			return
		}
		if ws, ok := c.chatToManage(ctx, m.Ws, m.Kind, m.ID); ok {
			if err := ws.Chats().Manager(m.Kind).Rename(m.ID, m.Name); err != nil {
				c.badRequest(ctx, "chat.rename: "+err.Error())
			}
		}
	case "chat.delete":
		var m ChatDelete
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad chat.delete")
			return
		}
		ws, ok := c.chatToManage(ctx, m.Ws, m.Kind, m.ID)
		if !ok {
			return
		}
		if err := ws.Chats().Manager(m.Kind).Delete(m.ID); err != nil {
			c.failed(ctx, "chat.delete", err)
			return
		}
		c.log.Info("chat deleted", "ws", m.Ws, "kind", m.Kind, "chat", m.ID)
		c.hub.broadcast(ChatDeleted{Type: "chat.deleted", Ws: m.Ws, Kind: m.Kind, ID: m.ID})
	default:
		c.badRequest(ctx, "unknown action: "+cmd)
	}
}

// chatToManage resolves the workspace of a command that changes or removes a chat, once the device may
// manage, the store is named and the id is one a store could hold.
func (c *conn) chatToManage(ctx context.Context, wsName, kind, id string) (space, bool) {
	if !c.can.manage {
		c.badRequest(ctx, "this device may not change or remove the household's chats")
		return nil, false
	}
	if !c.requireKind(ctx, kind) {
		return nil, false
	}
	if !chat.ValidID(id) {
		c.badRequest(ctx, "bad chat id")
		return nil, false
	}
	return c.workspace(ctx, wsName)
}

func (c *conn) chatSubmit(ctx context.Context, m ChatSubmit) {
	if !c.requireKind(ctx, m.Kind) {
		return
	}
	ws, ok := c.workspace(ctx, m.Ws)
	if !ok {
		return
	}
	// Client-minted id: validate it (never trust a client id as a filesystem key), then submit. An
	// unknown id starts a fresh chat, a known one appends. The turn's events reach every device via
	// the Manager's broadcast, so this handler touches NO connection state and owns no session.
	if !chat.ValidID(m.ID) {
		c.badRequest(ctx, "bad chat id")
		return
	}
	effort, err := models.ParseEffort(m.Effort)
	if err != nil {
		c.badRequest(ctx, err.Error())
		return
	}
	images, err := c.images(ws, m.Images)
	if err != nil {
		c.badRequest(ctx, err.Error())
		return
	}
	mgr := ws.Chats().Manager(m.Kind)
	model := cmp.Or(m.Model, mgr.Settings(m.ID).Model)
	text, audio, err := c.voiceNote(ctx, ws, m, model)
	if err != nil {
		c.badRequest(ctx, err.Error())
		return
	}
	// Refused here, before anything is kept, rather than at the turn: a picture the chat's model cannot
	// see would otherwise sit in the transcript beside an error.
	if err := c.hub.models.Check(model, len(images) > 0); err != nil {
		c.badRequest(ctx, err.Error())
		return
	}
	// Submit (not Open().Submit) so the Manager records the input as the in-flight turn's user message —
	// a device reopening before the turn ends still sees the message and the working state.
	mgr.Submit(m.ID, agentkit.Input{Text: text, Images: images, Audio: audio, Model: m.Model, Effort: effort})
}

// chatRetry runs a chat's last turn again. Its message is checked against the chat's model as
// a submit is (pictures it cannot see, a recording it cannot hear and nobody writes down), and its
// images and recording are kept anew, before the turn is dropped.
func (c *conn) chatRetry(ctx context.Context, m ChatRetry) {
	if !c.requireKind(ctx, m.Kind) {
		return
	}
	ws, ok := c.workspace(ctx, m.Ws)
	if !ok {
		return
	}
	if !chat.ValidID(m.ID) {
		c.badRequest(ctx, "bad chat id")
		return
	}
	mgr := ws.Chats().Manager(m.Kind)
	turn, err := mgr.LastTurn(m.ID)
	if err != nil {
		c.retryRefused(ctx, err)
		return
	}
	in, err := c.retryInput(ctx, ws, m.Ws, turn.Message, mgr.Settings(m.ID).Model)
	if err != nil {
		c.badRequest(ctx, "chat.retry: "+err.Error())
		return
	}
	if err := mgr.Retry(m.ID, turn, in); err != nil {
		c.retryRefused(ctx, err)
		return
	}
	c.log.Info("turn retried", "ws", m.Ws, "kind", m.Kind, "chat", m.ID)
}

// retryRefused answers a chat.retry the chat refused: the client's fault when the chat is not in a
// state to retry, the daemon's otherwise.
func (c *conn) retryRefused(ctx context.Context, err error) {
	if errors.Is(err, chat.ErrNoTurn) || errors.Is(err, chat.ErrBusy) || errors.Is(err, chat.ErrStale) || errors.Is(err, chat.ErrClosed) {
		c.badRequest(ctx, "chat.retry: "+err.Error())
		return
	}
	c.failed(ctx, "chat.retry", err)
}

// retryInput is the owner's message of a failed turn as the chat's model now takes it: its text, its
// context, its images and its recording, each kept anew (their grace starts over). A model that hears no audio is
// sent the recording's transcript, made now when the message holds none (it was sent to a model that
// heard it).
func (c *conn) retryInput(ctx context.Context, ws space, wsName string, msg agentkit.Message, model string) (agentkit.Input, error) {
	refs := make([]string, len(msg.Images))
	for i, img := range msg.Images {
		refs[i] = img.Ref
	}
	images, err := c.images(ws, refs)
	if err != nil {
		return agentkit.Input{}, err
	}
	if err := c.hub.models.Check(model, len(images) > 0); err != nil {
		return agentkit.Input{}, err
	}
	in := agentkit.Input{Text: msg.Content, Context: msg.Context, ContextLabel: msg.ContextLabel, Images: images}
	if msg.Audio == nil {
		return in, nil
	}
	store := ws.Attachments()
	if store == nil {
		return agentkit.Input{}, errNoAttachments
	}
	audio, err := store.UseAudio(msg.Audio.Ref, msg.Audio.DurationMs)
	if err != nil {
		return agentkit.Input{}, err
	}
	in.Audio = &audio
	if in.Text != "" || c.hub.models.TakesAudio(model) {
		return in, nil
	}
	if c.hub.notes == nil {
		return agentkit.Input{}, errNotHeard
	}
	if in.Text, err = c.hub.notes.transcript(ctx, wsName, audio.Ref, audio.MIME, store.Load); err != nil {
		return agentkit.Input{}, err
	}
	return in, nil
}

// voiceNote is a submit's text and, for a voice note, its recording, for a turn on the preset model.
// A model that hears audio is sent the recording itself, and the text is the transcript only when one
// was made at its upload: nothing is written down for it. A model that hears none is sent the
// daemon's own transcript, made at the upload or now, when the daemon lost it since (a restart),
// which holds this connection's commands for as long as that takes. Either way the submit carries no
// text of its own: two texts for one message would leave the model and the transcript disagreeing
// about what was said.
func (c *conn) voiceNote(ctx context.Context, ws space, m ChatSubmit, model string) (string, *agentkit.Audio, error) {
	if m.Audio == nil {
		return m.Text, nil, nil
	}
	if strings.TrimSpace(m.Text) != "" {
		return "", nil, errors.New("a voice note carries no text: its transcript is its text")
	}
	hears := c.hub.models.TakesAudio(model)
	if !hears && c.hub.notes == nil {
		return "", nil, errNotHeard
	}
	store := ws.Attachments()
	if store == nil {
		return "", nil, errNoAttachments
	}
	audio, err := store.UseAudio(m.Audio.Ref, m.Audio.DurationMs)
	if err != nil {
		return "", nil, err
	}
	if hears {
		return c.hub.notes.madeFor(m.Ws, audio.Ref), &audio, nil
	}
	text, err := c.hub.notes.transcript(ctx, m.Ws, audio.Ref, audio.MIME, store.Load)
	if err != nil {
		return "", nil, err
	}
	return text, &audio, nil
}

// images resolves a submit's image refs into what its message carries: at most the per-message limit,
// each one kept in this workspace (its grace renewed for the turn), its type read from its bytes.
func (c *conn) images(ws space, refs []string) ([]agentkit.Image, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	store := ws.Attachments()
	if store == nil {
		return nil, errNoAttachments
	}
	if limit := store.Limits().PerMessage; len(refs) > limit {
		return nil, fmt.Errorf("a message carries at most %d images, got %d", limit, len(refs))
	}
	images := make([]agentkit.Image, 0, len(refs))
	for _, ref := range refs {
		img, err := store.Use(ref)
		if err != nil {
			return nil, err
		}
		images = append(images, img)
	}
	return images, nil
}

func (c *conn) chatConfigure(ctx context.Context, m ChatConfigure) {
	if !c.requireKind(ctx, m.Kind) {
		return
	}
	ws, ok := c.workspace(ctx, m.Ws)
	if !ok {
		return
	}
	if !chat.ValidID(m.ID) {
		c.badRequest(ctx, "bad chat id")
		return
	}
	effort, err := models.ParseEffort(m.Effort)
	if err != nil {
		c.badRequest(ctx, err.Error())
		return
	}
	if err := c.hub.models.Check(m.Model, false); err != nil {
		c.badRequest(ctx, err.Error())
		return
	}
	if err := ws.Chats().Manager(m.Kind).Configure(m.ID, chat.Settings{Model: m.Model, Effort: effort}); err != nil {
		c.failed(ctx, "configure", err)
		return
	}
	c.hub.broadcast(ChatConfigured{
		Type: "chat.configured", Ws: m.Ws, Kind: m.Kind, ID: m.ID, Model: m.Model, Effort: view.Effort(effort),
	})
}

func (c *conn) chatOpen(ctx context.Context, m ChatOpen) {
	if !c.requireKind(ctx, m.Kind) {
		return
	}
	ws, ok := c.workspace(ctx, m.Ws)
	if !ok {
		return
	}
	mgr := ws.Chats().Manager(m.Kind)
	msgs, err := mgr.Transcript(m.ID)
	if err != nil {
		c.failed(ctx, "open", err)
		return
	}
	tools, err := mgr.Tools(m.ID)
	if err != nil {
		c.failed(ctx, "open", err)
		return
	}
	// The persisted transcript + forest are finished turns; the in-flight turn (if any) is NOT yet in
	// them, so hand it over separately — else a reopen mid-turn would drop the client's own message and
	// the working state. Its events are rendered to the SAME wire form as the live broadcast (chatEvent),
	// so the client folds reopen + live by one path. Live events keep streaming on top of this.
	snap := chatSnapshot(m.ID, msgs, tools)
	if inf := mgr.Inflight(m.ID); inf.Running {
		snap.InflightRunning = true
		snap.InflightInput = inf.Input
		snap.InflightImages = view.Images(inf.Images)
		snap.InflightAudio = view.AudioOf(inf.Audio)
		snap.InflightContext = view.ContextOf(inf.Context, inf.ContextLabel)
		events := make([]any, 0, len(inf.Events))
		for _, ev := range inf.Events {
			if wire, ok := chatEvent(m.ID, ev); ok {
				events = append(events, wire)
			}
		}
		snap.InflightEvents = events
	}
	c.send(ctx, snap)
}

func (c *conn) chatList(ctx context.Context, m ChatListCmd) {
	if !c.requireKind(ctx, m.Kind) {
		return
	}
	ws, ok := c.workspace(ctx, m.Ws)
	if !ok {
		return
	}
	chats, err := view.Chats(ws.Chats().Manager(m.Kind))
	if err != nil {
		c.failed(ctx, "list", err)
		return
	}
	c.send(ctx, chatListResult(m.Ws, m.Kind, chats))
}

// chatSnapshot renders a chat's finished turns for the wire, the in-flight turn left to the caller.
func chatSnapshot(id string, msgs []agentkit.Message, tools [][]chat.ToolNode) ChatSnapshot {
	snap := ChatSnapshot{Type: "chat.snapshot", ID: id}
	snap.Messages, snap.Tools = view.Transcript(msgs, tools)
	return snap
}

// chatListResult renders one store's chat list for the wire.
func chatListResult(ws, kind string, chats []view.Chat) ChatList {
	return ChatList{Type: "chat.list", Ws: ws, Kind: kind, Chats: chats}
}

// chatActivity renders one changed chat for the broadcast every device's list follows.
func chatActivity(ws string, m chat.Meta) ChatActivity {
	return ChatActivity{Type: "chat.activity", Ws: ws, Chat: view.ChatOf(m)}
}

// chatEvent renders one agentkit event as a wire chat.* message tagged with its chat id, for
// broadcast to every device (the client routes by chatId). TurnStart — and any event with no wire
// form — is skipped (ok=false).
func chatEvent(chatID string, ev agentkit.Event) (any, bool) {
	switch e := ev.(type) {
	case agentkit.TurnStart:
		return ChatTurnStart{Type: "chat.turnStart", ChatID: chatID, Frame: e.Frame}, true
	case agentkit.Token:
		return ChatToken{Type: "chat.token", ChatID: chatID, Frame: e.Frame, Text: e.Text}, true
	case agentkit.Thinking:
		return ChatThinking{Type: "chat.thinking", ChatID: chatID, Frame: e.Frame, Text: e.Text}, true
	case agentkit.ToolStart:
		return ChatTool{Type: "chat.tool", ChatID: chatID, Phase: "start", Frame: e.Frame, ID: e.ID, Tool: e.Tool, Args: e.Args}, true
	case agentkit.ToolEnd:
		return ChatTool{Type: "chat.tool", ChatID: chatID, Phase: "end", Frame: e.Frame, ID: e.ID, Tool: e.Tool, Args: e.Args, Result: e.Result, Err: errText(e.Err), DurationMs: e.Duration.Milliseconds(), Images: view.Images(e.Images), Blocks: view.Blocks(e.Blocks)}, true
	case agentkit.TurnEnd:
		return ChatTurnEnd{Type: "chat.turnEnd", ChatID: chatID, Frame: e.Frame, Err: errText(e.Err), Tokens: e.Tokens.Total}, true
	}
	return nil, false
}

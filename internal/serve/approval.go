package serve

import (
	"context"
	"encoding/json"
	"time"

	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/hitl"
	"github.com/efuturetoday/nocturn/internal/view"
)

// ── server → client ──────────────────────────────────────────────────────────

// ApprovalRequest presents a pending out-of-band approval as STRUCTURE, never as prose. Kind and
// Target are the gate action verbatim; Options are the answers this daemon minted for this exact
// approval. The device does the wording — a Kind is a closed set it maps to its own label, a Target
// is data it renders as data. Nothing here is composed by the model, and nothing here is a sentence
// that could bury one: the one field the model's words reach, Args, is cut to a line of key=value
// and is shown as data beside the question, never as part of it.
//
// What the gate does not say, the workspace adds: Holder (whom the call is for), Device (the
// satellite a spoken session asked from), Secret, Locked, how long "timed" lasts and, for a call that
// pays a provider, its estimated Cost. A call with several targets (a mail to three addresses) is one approval per
// target, each its own Target.
type ApprovalRequest struct {
	Type   string `json:"type" tstype:"'approval.request'"`
	ID     string `json:"id"`
	Ws     string `json:"ws,omitempty"`     // the workspace whose call it is
	Frame  uint64 `json:"frame,omitempty"`  // the tool call this approval is for (0 = not tool-scoped)
	ChatID string `json:"chatId,omitempty"` // the chat/agent run whose turn raised it (for provenance)
	Holder string `json:"holder,omitempty"` // whom the call is for: "chat:<id>", "agent:<name>", "remote:<device>", "voice"
	Device string `json:"device,omitempty"` // the device a spoken session asked from, by its name: which room
	Tool   string `json:"tool,omitempty"`   // the tool asking: what an answer is remembered for
	Kind   string `json:"kind"`             // the gate axis, verbatim
	Target string `json:"target,omitempty"` // absent = a kind with no target
	Secret string `json:"secret,omitempty"` // the alias of the secret the call would send
	Args   string `json:"args,omitempty"`   // a short summary of the call's arguments: the model's words, data only
	// Cost is what the call is estimated to cost, in US dollars, from the owner's price: absent when
	// nobody said. The host's estimate, never the model's words.
	Cost float64 `json:"cost,omitempty"`
	// Locked says the owner locked this place to ask: no answer can allow it, and only "once" is offered.
	Locked bool `json:"locked,omitempty"`
	// ExpiresAt is when the approval is refused for want of an answer.
	ExpiresAt time.Time `json:"expiresAt"`
	// Again says it is presented again (this device attached or came to the foreground while it was
	// open), not asked just now: the device does not interrupt for it (hitl.Approval.Again).
	Again   bool             `json:"again,omitempty"`
	Options []ApprovalOption `json:"options"` // presentation order; never empty
}

// ApprovalOption is one answer on offer. ID is OPAQUE: the device echoes it back in approval.resolve
// and never mints one, so a device can only choose among grants the daemon itself offered. Recall is
// how long choosing it would be remembered: "never" (once), "timed" (for DurationMs, in the asking chat
// only) or "always". Widen is present only for a suggested WIDENING and carries the broader grant that
// answer would create — its presence is the whole "is this a widening?" question, so no layer has to
// infer it by comparing strings.
type ApprovalOption struct {
	ID         string         `json:"id"`
	Recall     string         `json:"recall" tstype:"'never' | 'timed' | 'always'"`
	DurationMs int64          `json:"durationMs,omitempty"` // how long a "timed" answer holds
	Widen      *ApprovalGrant `json:"widen,omitempty"`
}

// ApprovalGrant is a {kind,target} pattern on the wire: the target an answer would remember, for the
// calling tool, in the chat column of the permission tree.
type ApprovalGrant struct {
	Kind   string `json:"kind"`
	Target string `json:"target"`
}

// ApprovalHistory is the approvals of a workspace that were answered or went unanswered, newest first
// (server → client), replying to approval.history: the inbox's ended approvals, with the same ids.
type ApprovalHistory struct {
	Type  string           `json:"type" tstype:"'approval.history'"`
	Ws    string           `json:"ws"`
	Items []view.InboxItem `json:"items" tstype:"view.ApprovalEntry[]"`
}

// ApprovalResolved tells the client a pending approval is concluded — answered (here or on another
// device), timed out, or no longer needed — so it clears the prompt.
type ApprovalResolved struct {
	Type string `json:"type" tstype:"'approval.resolved'"`
	ID   string `json:"id"`
}

// ── client → server ──────────────────────────────────────────────────────────

// ApprovalResolve answers a pending approval with the id of the option chosen. Any value that is not
// one of the offered ids — the reserved "deny", an unknown id, or the empty string a truncated
// message leaves behind — refuses. There is no numeric index and no zero value that approves.
type ApprovalResolve struct {
	Cmd    string `json:"cmd" tstype:"'approval.resolve'"`
	ID     string `json:"id"`
	Option string `json:"option"`
}

// ApprovalHistoryCmd requests a workspace's answered approvals (client → server). It takes `manage`:
// what a household approved says what it does.
type ApprovalHistoryCmd struct {
	Cmd string `json:"cmd" tstype:"'approval.history'"`
	Ws  string `json:"ws"`
}

// approval dispatches an approval.* action.
func (c *conn) approval(ctx context.Context, cmd string, data []byte) {
	switch cmd {
	case "approval.history":
		var m ApprovalHistoryCmd
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad approval.history")
			return
		}
		if !c.can.manage {
			c.badRequest(ctx, "this device may not review the household's approvals")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		items, err := ws.Inbox().ItemsOf(c.viewer(), inboxApprovals)
		if err != nil {
			c.failed(ctx, "approval.history", err)
			return
		}
		c.send(ctx, ApprovalHistory{Type: "approval.history", Ws: m.Ws, Items: view.InboxItems(items)})
	case "approval.resolve":
		var m ApprovalResolve
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad approval.resolve")
			return
		}
		if c.broker == nil {
			// A class that may not approve is handed no broker at all (see serve.go), so this is a
			// device answering a question it is never shown. Refuse rather than dereference: the
			// least-trusted class must not be able to end its own connection's handler.
			c.badRequest(ctx, "this device may not answer approvals")
			return
		}
		// An empty or unknown option is forwarded, not rejected: the broker refuses anything it did
		// not offer, so the one deny rule lives in one place and the approval never hangs open.
		c.broker.Resolve(m.ID, m.Option)
	default:
		c.badRequest(ctx, "unknown action: "+cmd)
	}
}

// Approval implements hitl.Sink: it forwards a pending approval to this client. The broker supplies
// the ctx (the connection's or the asking turn's), so none is stored on the conn.
func (c *conn) Approval(ctx context.Context, a hitl.Approval) {
	opts := make([]ApprovalOption, 0, len(a.Options))
	for _, o := range a.Options {
		w := ApprovalOption{ID: o.ID, Recall: recallName(o.Recall)}
		if o.Recall == gate.RecallSession {
			w.DurationMs = a.Detail.While.Milliseconds()
		}
		if o.Widens {
			w.Widen = &ApprovalGrant{Kind: o.Grant.Kind, Target: o.Grant.Target}
		}
		opts = append(opts, w)
	}
	c.send(ctx, ApprovalRequest{
		Type:      "approval.request",
		ID:        a.ID,
		Ws:        a.Detail.Ws,
		Frame:     a.Frame,
		ChatID:    a.ChatID,
		Holder:    a.Detail.Holder,
		Device:    a.Detail.Device,
		Tool:      a.Action.Tool,
		Kind:      a.Action.Kind,
		Target:    a.Action.Target,
		Secret:    a.Detail.Secret,
		Args:      a.Args,
		Cost:      a.Detail.Cost,
		Locked:    a.Detail.Locked,
		ExpiresAt: a.Expires,
		Again:     a.Again,
		Options:   opts,
	})
}

// recallName is a gate recall as the wire says it: the gate's "session" is the setting the owner knows
// as "for a while", which the wire calls timed.
func recallName(r gate.Recall) string {
	if r == gate.RecallSession {
		return "timed"
	}
	return r.String()
}

// Resolved implements hitl.Sink: it tells this client to clear a concluded approval.
func (c *conn) Resolved(ctx context.Context, id string) {
	c.send(ctx, ApprovalResolved{Type: "approval.resolved", ID: id})
}

var _ hitl.Sink = (*conn)(nil)

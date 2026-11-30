package view

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/hitl"
	"github.com/efuturetoday/nocturn/internal/inbox"
)

// The inbox as the app reads it (inbox.Box gathers it): every item the same envelope, and the detail
// only its kind has. Each source below shows one kind and names its detail in the TypeScript
// InboxDetails beside it, so a new kind is a new source and touches neither the envelope nor the
// other kinds.

// InboxItem is one thing the owner is told. Waiting items (an approval nobody answered yet, a device
// asking to join) stay until they are answered and are never read; the rest have a read state every
// device shares. ID is the inbox's own and opaque: what notification.markRead names. What answers an
// item is in its detail.
type InboxItem struct {
	ID   string `json:"id"`
	Kind string `json:"kind" tstype:"keyof InboxDetails"`
	// At is when it happened; absent for what has no time of its own (a device waiting to join).
	At      time.Time `json:"at,omitzero"`
	Read    bool      `json:"read"`
	Waiting bool      `json:"waiting,omitempty"`
	Title   string    `json:"title,omitempty"`
	Message string    `json:"message,omitempty"`
	// ChatID is the chat or agent run it came from, which opening it shows.
	ChatID string `json:"chatId,omitempty"`
	// Detail is what only its kind has (InboxDetails); absent for a kind that has nothing more.
	Detail any `json:"detail,omitempty" tstype:"InboxDetails[keyof InboxDetails]"`
}

// InboxEntry, in TypeScript, is an InboxItem with its detail typed by its kind.
//
//tygo:emit
var _ = `/**
 * An inbox item whose detail is typed by its kind. Every kind names its detail in InboxDetails beside
 * the Go type that carries it (the declarations merge), undefined for a kind with nothing more.
 */
export type InboxEntry = {
  [K in keyof InboxDetails]: Omit<InboxItem, 'kind' | 'detail'> &
    (InboxDetails[K] extends undefined ? { kind: K; detail?: undefined } : { kind: K; detail: InboxDetails[K] });
}[keyof InboxDetails];

/** An inbox item that is an approval, waiting or ended: what approval.history lists. */
export type ApprovalEntry = Extract<InboxEntry, { kind: 'approval' }>;
`

// InboxItems is the inbox's items on the wire, [] when there are none.
func InboxItems(in []inbox.Item) []InboxItem {
	return items(in, func(it inbox.Item) InboxItem {
		return InboxItem{
			ID: it.ID, Kind: it.Kind, At: it.At, Read: it.Read, Waiting: it.Waiting,
			Title: it.Title, Message: it.Message, ChatID: it.ChatID, Detail: it.Detail,
		}
	})
}

// ApprovalDetail is an approval in the inbox: what was asked, for whom, and how it ended once it did.
// Kind, Target and Secret are the gate's own and the device words them; Args is what the model wrote
// of the call, cut short, to be shown as data and never as part of the question.
//
//tygo:emit export interface InboxDetails { approval: ApprovalDetail }
type ApprovalDetail struct {
	// ApprovalID is what approval.resolve answers while it waits; absent once it ended.
	ApprovalID string `json:"approvalId,omitempty"`
	// Holder is the column the call was decided in: "chat:<id>", "agent:<name>", "remote:<device>", "voice".
	Holder string `json:"holder,omitempty"`
	// Device is the name of the device a spoken session asked from (which satellite, which room); empty
	// for a chat or an agent run.
	Device string `json:"device,omitempty"`
	Tool   string `json:"tool,omitempty"`
	Kind   string `json:"kind"`
	Target string `json:"target,omitempty"`
	// Secret is the alias of the secret the call would send.
	Secret string `json:"secret,omitempty"`
	Args   string `json:"args,omitempty"`
	// Cost is what the call was estimated to cost, in US dollars, from the owner's price; absent when
	// nobody said.
	Cost float64 `json:"cost,omitempty"`
	// Outcome is how it ended; absent while it waits. "once", "timed" and "always" are yeses, by how
	// long they were remembered.
	Outcome string `json:"outcome,omitempty" tstype:"'once' | 'timed' | 'always' | 'denied' | 'expired' | 'cancelled'"`
	// Remembered is the target a yes was remembered for, which a widening makes broader than Target.
	Remembered string `json:"remembered,omitempty"`
	// ExpiresAt is when a waiting approval is refused for want of an answer.
	ExpiresAt time.Time `json:"expiresAt,omitzero"`
}

// The kinds of item the sources here show (InboxDetails names them for the app). An approval is one
// kind, waiting or ended; an ended one is kept in the log under it.
const (
	kindApproval = hitl.RecordKind
	kindPairing  = "pairing"
	kindRun      = "run"
)

// WaitingApprovals is the approvals of workspace ws that wait for an answer: on top of the inbox
// until they are answered, never read.
func WaitingApprovals(a Asking, ws string) inbox.Source { return waitingApprovals{asking: a, ws: ws} }

type waitingApprovals struct {
	asking Asking
	ws     string
}

func (s waitingApprovals) Items(inbox.Viewer) ([]inbox.Item, error) {
	var out []inbox.Item
	for _, a := range s.asking.Waiting() {
		if a.Detail.Ws != s.ws {
			continue
		}
		out = append(out, inbox.Item{
			ID: a.ID, Kind: kindApproval, At: a.At, Waiting: true, ChatID: a.ChatID,
			Detail: ApprovalDetail{
				ApprovalID: a.ID, Holder: a.Detail.Holder, Device: a.Detail.Device, Tool: a.Action.Tool, Kind: a.Action.Kind,
				Target: a.Action.Target, Secret: a.Detail.Secret, Args: a.Args, Cost: a.Detail.Cost, ExpiresAt: a.Expires,
			},
		})
	}
	return out, nil
}

// EndedApprovals is the approvals a workspace kept once they ended (hitl.Record in its log):
// answered, refused, or gone unanswered.
func EndedApprovals(l *inbox.Log) inbox.Source {
	return kept{log: l, kind: kindApproval, detail: func(data json.RawMessage) (any, bool) {
		var r hitl.Record
		if json.Unmarshal(data, &r) != nil {
			return nil, false
		}
		return ApprovalDetail{
			Holder: r.Holder, Device: r.Device, Tool: r.Tool, Kind: r.Kind, Target: r.Target, Secret: r.Secret, Args: r.Args,
			Cost: r.Cost, Outcome: string(r.Outcome), Remembered: r.Remembered,
		}, true
	}}
}

// Notices is what a workspace's log kept of kind with a title and a message and nothing more: the
// notices the assistant sent.
func Notices(l *inbox.Log, kind string) inbox.Source { return kept{log: l, kind: kind} }

// The kinds Notices shows have no detail.
//
//tygo:emit
var _ = `export interface InboxDetails { notify: undefined }
`

// kept is the entries of one kind of a workspace's log, read state and all. detail reads an entry's
// data into the kind's detail, false for data it cannot read (such an entry is left out); nil for a
// kind that has none.
type kept struct {
	log    *inbox.Log
	kind   string
	detail func(json.RawMessage) (any, bool)
}

func (s kept) Items(inbox.Viewer) ([]inbox.Item, error) {
	var out []inbox.Item
	for _, e := range s.log.List(s.kind) {
		it := inbox.Item{ID: e.ID, Kind: e.Kind, At: e.At, Read: e.Read, Title: e.Title, Message: e.Message, ChatID: e.ChatID}
		if s.detail != nil {
			d, ok := s.detail(e.Data)
			if !ok {
				continue
			}
			it.Detail = d
		}
		out = append(out, it)
	}
	return out, nil
}

func (s kept) MarkRead(ids ...string) (int, error) { return s.log.MarkRead(s.kind, ids...) }

// PairingDetail is a device asking to join the household, as the inbox shows it.
//
//tygo:emit export interface InboxDetails { pairing: PairingDetail }
type PairingDetail struct {
	// JoinID is the join that letting it in completes.
	JoinID   string   `json:"joinId"`
	Platform Platform `json:"platform,omitempty"`
}

// Pairings is the devices asking to join, shown only to a viewer that may enrol: waiting until they
// are let in or their code runs out, never read.
func Pairings(j Joining) inbox.Source { return pairings{joining: j} }

type pairings struct{ joining Joining }

func (s pairings) Items(v inbox.Viewer) ([]inbox.Item, error) {
	if !v.Enrol {
		return nil, nil
	}
	return list(s.joining.PendingJoins(), func(j auth.PendingJoin) inbox.Item {
		return inbox.Item{
			ID: j.JoinID, Kind: kindPairing, Waiting: true, Title: j.Name,
			Detail: PairingDetail{JoinID: j.JoinID, Platform: Platform(j.Platform)},
		}
	}), nil
}

// RunDetail is an agent's finished run: whose it was, and the error it ended in ("" = it ended well).
//
//tygo:emit export interface InboxDetails { run: RunDetail }
type RunDetail struct {
	Agent string `json:"agent"`
	Err   string `json:"err,omitempty"`
}

// AgentRuns is the runs of a workspace's agents that are not in progress, read when their chat is
// read: marking one read moves its read cursor, as opening it does.
func AgentRuns(r Runs) inbox.Source { return agentRuns{runs: r} }

type agentRuns struct{ runs Runs }

func (s agentRuns) Items(inbox.Viewer) ([]inbox.Item, error) {
	metas, err := s.runs.List()
	if err != nil {
		return nil, err
	}
	running := s.runs.Running()
	var out []inbox.Item
	for _, m := range metas {
		if slices.Contains(running, m.ID) {
			continue
		}
		out = append(out, inbox.Item{
			ID: m.ID, Kind: kindRun, At: m.Updated, Read: !ChatOf(m).Unread(),
			Title: m.Name, Message: m.Preview, ChatID: m.ID, Detail: RunDetail{Agent: m.Agent, Err: m.Err},
		})
	}
	return out, nil
}

// MarkRead marks the named runs read, every run when none is named, those in progress included.
func (s agentRuns) MarkRead(ids ...string) (int, error) {
	metas, err := s.runs.List()
	if err != nil {
		return 0, err
	}
	n := 0
	for _, m := range metas {
		if !ChatOf(m).Unread() || (len(ids) > 0 && !slices.Contains(ids, m.ID)) {
			continue
		}
		if err := s.runs.MarkRead(m.ID); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

var (
	_ inbox.Marker = kept{}
	_ inbox.Marker = agentRuns{}
	_ inbox.Marker = poppedWork{}
)

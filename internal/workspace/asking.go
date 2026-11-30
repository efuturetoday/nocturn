package workspace

import (
	"context"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/hitl"
	"github.com/efuturetoday/nocturn/internal/inbox"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/turnctx"
	"github.com/efuturetoday/nocturn/internal/work"
)

// inboxFile is the workspace's inbox, beside permissions.json and outside the mount.
const inboxFile = "inbox.json"

// openInbox reads the workspace's inbox. One that cannot be read is not written over and does not
// stop the workspace: it is kept in memory for this run, and the log says why.
func openInbox(dir string, log *slog.Logger) *inbox.Log {
	l, err := inbox.Open(filepath.Join(dir, inboxFile))
	if err != nil {
		log.Error("inbox cannot be read: this run's notices are kept in memory only", "err", err)
		return inbox.New()
	}
	return l
}

// asked is the workspace's approver: the process's one human (the broker, or the terminal), told what
// only this workspace knows of an ask — whom the call is for and the device it came from, the secret
// it names, whether the place is locked, how long "for a while" lasts, what the tool estimates the
// call costs — and keeping how each ask ended in the inbox. It decides nothing of its own: the answer
// is the next approver's, unchanged, except where the owner answered already (a draft they approved,
// ownerAnswered) or the ask is parked as a draft for them (park).
type asked struct {
	next  gate.Approver
	ws    string
	perms *Permissions
	told  *inbox.Log
	// park parks the call an ask is about as a draft, when its holder parks; false lets it wait.
	park func(ctx context.Context, act gate.Action, d hitl.Detail) (string, bool, error)
}

// askedWith wraps next, or is nil when there is none: an absent approver is the unattended posture
// and stays absent.
func askedWith(next gate.Approver, ws string, perms *Permissions, told *inbox.Log) gate.Approver {
	if next == nil {
		return nil
	}
	return &asked{next: next, ws: ws, perms: perms, told: told}
}

// Ask implements gate.Approver.
func (a *asked) Ask(ctx context.Context, act gate.Action, ceiling gate.Recall, suggest []gate.Grant) (bool, gate.Grant, gate.Recall, error) {
	h, _ := permtree.HolderOf(ctx)
	d := hitl.Detail{Ws: a.ws, Holder: string(h), Device: turnctx.Device(ctx), Cost: hitl.CostOf(ctx)}
	if ceiling >= gate.RecallSession {
		d.While = a.perms.while()
	}
	node, target := askedPlace(a.perms, act)
	switch act.Kind {
	case secret.UseKind:
		d.Secret = strings.TrimPrefix(node, permtree.GroupSecret+"/")
	default:
		d.Secret = secret.NamedOf(ctx) // the secret a tool's own check would use, a node it found
	}
	if st := a.perms.cur.Load(); st.tree != nil && node != "" {
		d.Locked = st.tree.Locked(h, node, target)
	}

	// The owner approved this concrete call in a draft: that answers the asks the draft showed them.
	// Nothing is remembered, and nothing is kept as an ended approval: the draft is the record. A
	// confirmation (a host's key) is never a draft's to answer: while an approved draft runs it is
	// asked live, of the person who just answered, and never parked again, which no draft could end.
	_, approved := ownerAnswerOf(ctx)
	confirmation := a.perms.confirmation(act)
	if !confirmation && ownerAnswered(ctx, act) {
		return true, gate.Grant{Kind: act.Kind, Target: act.Target}, gate.RecallNever, nil
	}
	if a.park != nil && !(confirmation && approved) {
		id, parked, err := a.park(ctx, act, d)
		if err != nil {
			return false, gate.Grant{}, gate.RecallNever, err
		}
		if parked {
			return false, gate.Grant{}, gate.RecallNever, &work.Parked{ID: id}
		}
	}
	ok, g, recall, err := a.next.Ask(hitl.WithDetail(ctx, d), act, ceiling, suggest)
	a.keep(ctx, hitl.RecordOf(d, act, hitl.Summarize(agentkit.CallArgs(ctx)), ok, g, recall, err))
	return ok, g, recall, err
}

// keep puts how an ask ended into the inbox. Answered or not, an ask the owner decided is read: they
// were there. One nobody answered is not.
func (a *asked) keep(ctx context.Context, rec hitl.Record) {
	data, err := json.Marshal(rec)
	if err != nil {
		return
	}
	_, _ = a.told.Add(inbox.Entry{Kind: hitl.RecordKind, ChatID: turnctx.ChatID(ctx), Read: rec.Outcome.Answered(), Data: data})
}

// askedPlace is the node of the tree an ask is about and the target under it ("" for a node without
// one), as Decide read them; "" when the ask is of no node.
func askedPlace(p *Permissions, a gate.Action) (node, target string) {
	switch a.Kind {
	case secret.UseKind:
		node, _, _ = cutSecretTarget(a.Target)
		return node, ""
	}
	tn, ok := p.cur.Load().tools[a.Tool]
	if !ok || p.confirmation(a) {
		return "", "" // a confirmation is no place of the tree
	}
	if tn.target != "" {
		return tn.id, a.Target
	}
	return tn.id, ""
}

// confirmation reports whether a is a confirmation its tool checks (kinds.Spec.Confirms: a host's key),
// asked every time and answered by nothing but a person's live answer.
func (p *Permissions) confirmation(a gate.Action) bool {
	tn, ok := p.cur.Load().tools[a.Tool]
	return ok && slices.Contains(tn.confirms, a.Kind)
}

// Inbox is what the workspace tells its owner: the sources a surface registers (the daemon's are in
// serve's attach), over the log below among them.
func (w *Workspace) Inbox() *inbox.Box { return w.inbox }

// InboxLog is what the workspace keeps for its inbox: how each ask ended (hitl.RecordKind), the
// reminders that fired and the notices sent (by the notification's kind).
func (w *Workspace) InboxLog() *inbox.Log { return w.told }

var _ gate.Approver = (*asked)(nil)

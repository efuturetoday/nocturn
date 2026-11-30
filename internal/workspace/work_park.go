package workspace

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/hitl"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/tools"
	"github.com/efuturetoday/nocturn/internal/turnctx"
	"github.com/efuturetoday/nocturn/internal/work"
)

// Parking an agent's ask as a draft, and answering it: the parked call runs under the live tree as its
// holder, and its run is told as its next message.

// parkFor is how long a parked draft waits for the owner (workspace.json "parkFor").
func (w *Workspace) parkFor() time.Duration {
	if d, err := time.ParseDuration(readMeta(w.dir).ParkFor); err == nil && d > 0 {
		return d
	}
	return defaultParkFor
}

// park parks the call an ask is about as a draft for the owner, when the asking holder parks: an
// agent whose run this turn is (a sub-agent in a chat waits as before) and whose declaration parks
// (agent.Agent.Parks). It returns the draft's id, or false when the ask is to wait.
func (w *Workspace) park(ctx context.Context, act gate.Action, d hitl.Detail) (string, bool, error) {
	h, _ := permtree.HolderOf(ctx)
	name, ok := strings.CutPrefix(string(h), "agent:")
	if !ok {
		return "", false, nil
	}
	a, ok := w.snapshot().agents.Get(name)
	run := turnctx.ChatID(ctx)
	if !ok || !a.Parks() || run == "" || w.chats.agentStore.OwnerOf(run) != name {
		return "", false, nil
	}
	tool := cmp.Or(act.Tool, agentkit.CallingTool(ctx))
	call := &work.Call{
		Tool: tool, Args: agentkit.CallArgs(ctx), Kind: act.Kind, Target: act.Target, Holder: string(h), Run: run,
		Expires: time.Now().Add(w.parkFor()),
	}
	if set, err := w.cage(h); err == nil {
		if t, ok := set[tool]; ok {
			call.Schema = work.SchemaJSON(t.Spec().Parameters)
		}
	}
	// What the draft asks the owner: what an approved draft of this call answered already, when it
	// asks again while it runs, this ask, and every target its arguments reach.
	old, replaces := w.sentBack(run, tool)
	if prior, ok := ownerAnswerOf(ctx); ok {
		old, replaces = prior.draft, true
		if prior.tool == tool {
			call.Asks = slices.Clone(prior.asks)
		}
	}
	call.Asks = addAsks(call.Asks, work.Ask{Kind: act.Kind, Target: act.Target})
	call.Asks = addAsks(call.Asks, w.callAsks(tool, call.Args, call.Schema)...)
	title := draftTitle(tool, call.Asks, d.Secret)
	msgs, _ := w.conversation(run, true)
	it, err := w.work.Create(work.Item{
		Title: title, Type: work.TypeDraft, Status: work.StatusWaiting, Assignee: work.Owner, By: string(h),
		Body: "Drafted by the agent " + name + ".", Link: &work.Link{ID: run, Run: true, Upto: len(msgs)},
		Chat: &work.Link{ID: run, Run: true}, Call: call, Replaces: old,
	})
	if err != nil {
		return "", false, err
	}
	if replaces {
		if _, err := w.work.Update(old, "", func(o *work.Item) error { o.ReplacedBy = it.ID; return nil }); err != nil {
			w.log.Warn("the draft sent back was not linked to the one written instead", "item", old, "err", err)
		}
	}
	w.log.Info("call parked as a draft", "agent", name, "tool", tool, "item", it.ID)
	if err := w.notify.Notify(context.Background(), tools.Notification{Kind: work.DraftKind, ItemID: it.ID, ChatID: run, Title: "A draft to review", Message: title}); err != nil {
		w.log.Warn("draft parked but the notice was not delivered", "item", it.ID, "err", err)
	}
	return it.ID, true, nil
}

// sentBack is the newest draft of run for tool that the owner sent back and nothing replaced yet.
func (w *Workspace) sentBack(run, tool string) (string, bool) {
	for _, it := range w.work.List() {
		if it.Call != nil && it.Call.Run == run && it.Call.Tool == tool && it.Call.Answer == work.SendBack && it.ReplacedBy == "" {
			return it.ID, true
		}
	}
	return "", false
}

// callAsks are the questions a call of tool with args puts to the gate on its targets, read from its
// arguments the way the gate reads them (the node's mapping: a foreign tool's own, a built-in tool's
// gate.WithTargets); none for a tool without a target type or a mapping, or arguments its mapping
// cannot read.
func (w *Workspace) callAsks(tool, args string, schema json.RawMessage) []work.Ask {
	tn, ok := w.perms.cur.Load().tools[tool]
	if !ok || tn.target == "" {
		return nil
	}
	mapping := tn.mapping
	if !mapping.Mapped() {
		return nil
	}
	targets, _, err := mapping.Extract([]byte(args), schema)
	if err != nil {
		return nil
	}
	out := make([]work.Ask, 0, len(targets))
	for _, t := range targets {
		out = append(out, work.Ask{Kind: tn.kind, Target: t})
	}
	return out
}

// addAsks adds the asks to have that it does not hold yet.
func addAsks(have []work.Ask, asks ...work.Ask) []work.Ask {
	for _, a := range asks {
		if !slices.Contains(have, a) {
			have = append(have, a)
		}
	}
	return have
}

// draftTitle is a draft's title: the tool, each target it asks the owner about, and the secret the
// call would use: the targets as the gate reads them, never the model's words.
func draftTitle(tool string, asks []work.Ask, secret string) string {
	parts := []string{tool}
	for _, a := range asks {
		if a.Target != "" && !slices.Contains(parts[1:], a.Target) {
			parts = append(parts, a.Target)
		}
	}
	if secret != "" {
		parts = append(parts, secret)
	}
	return strings.Join(parts, " · ")
}

// ownerAnswer is the owner's approval of one draft, on the ctx of the call it runs: the draft, its
// tool and the questions it put to them.
type ownerAnswer struct {
	draft string
	tool  string
	asks  []work.Ask
}

// ownerAnswerKey marks a ctx on which the owner approved a draft (ownerAnswer).
type ownerAnswerKey struct{}

func withOwnerAnswer(ctx context.Context, a ownerAnswer) context.Context {
	return context.WithValue(ctx, ownerAnswerKey{}, a)
}

func ownerAnswerOf(ctx context.Context) (ownerAnswer, bool) {
	a, ok := ctx.Value(ownerAnswerKey{}).(ownerAnswer)
	return a, ok
}

// ownerAnswered reports whether the owner's approval on ctx answers act: an ask of the approved
// tool's own call (never one a script it runs makes of another) whose Kind and target are one of the
// questions the draft showed them. A redirect to another host, a key a host shows, a secret the
// draft did not name is none of them.
func ownerAnswered(ctx context.Context, act gate.Action) bool {
	a, ok := ownerAnswerOf(ctx)
	return ok && a.tool != "" && a.tool == act.Tool && slices.Contains(a.asks, work.Ask{Kind: act.Kind, Target: act.Target})
}

// AnswerWork answers a draft, once: approve runs the parked call as drafted, approveEdited with the
// owner's arguments, under the live tree — an Ask the draft showed the owner (work.Call.Asks; for
// edited arguments, the targets those reach) is the owner's answer, while Off and a tool no longer
// offered refuse, and any other ask parks the call again as a new draft or asks as the holder
// would; sendBack and reject run nothing. The run that drafted it is told, in a message of its own,
// and goes on from there.
func (w *Workspace) AnswerWork(ctx context.Context, id string, ans work.Answer) (work.Item, error) {
	if ans.Action == work.ApproveEdited {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal([]byte(ans.Args), &obj); err != nil {
			return work.Item{}, fmt.Errorf("the edited arguments are not a JSON object: %w", err)
		}
	}
	if ans.Action == work.SendBack && strings.TrimSpace(ans.Instruction) == "" {
		return work.Item{}, errors.New("sending back needs an instruction")
	}
	it, err := w.work.Claim(id, work.Owner, ans.Action)
	if err != nil {
		return work.Item{}, err
	}
	c := *it.Call
	head := fmt.Sprintf("[work item %s · %s] ", it.ID, c.Tool)
	var msg string
	status, note := work.StatusDropped, ""
	switch ans.Action {
	case work.Approve, work.ApproveEdited:
		args := c.Args
		if ans.Action == work.ApproveEdited {
			args, c.Edited = ans.Args, ans.Args != c.Args
		}
		if c.Edited {
			// The owner saw the targets of what they wrote, as the gate will read them; nothing the
			// drafted arguments asked carries over.
			c.Asks = w.callAsks(c.Tool, args, c.Schema)
		}
		c.Args = args
		out, err := w.runParked(ctx, c, it.ID)
		if again, ok := errors.AsType[*work.Parked](err); ok {
			note = "asked again as " + again.ID
			msg = head + "The owner approved it, but it asked for more than the draft showed them; it is parked for them again as work item " +
				again.ID + ". Their answer comes in a later message."
		} else if err != nil {
			c.Err = err.Error()
			note = "did not run: " + c.Err
			msg = head + "The owner approved it, but it did not run: " + c.Err
		} else {
			c.Result = clip(out, 4000)
			status, note = work.StatusDone, "ran"
			if c.Edited {
				msg = head + "The owner changed the call before it ran, and it ran with these arguments: " + args + "\nResult: " + c.Result
			} else {
				msg = head + "The owner approved the call as you drafted it, and it ran.\nResult: " + c.Result
			}
		}
	case work.SendBack:
		note = "sent back: " + ans.Instruction
		msg = head + "The owner did not send this. They ask: " + ans.Instruction +
			"\nMake the call again with that in mind; it is parked for them as a new draft."
	case work.Reject:
		note = cmp.Or("refused: "+ans.Reason, "refused")
		if strings.TrimSpace(ans.Reason) == "" {
			msg = head + "Refused by the owner."
		} else {
			msg = head + "Refused by the owner: " + ans.Reason
		}
	}
	it, err = w.work.Update(id, work.Owner, func(it *work.Item) error {
		it.Status, it.Call = status, &c
		it.History = append(it.History, work.Change{At: time.Now(), By: work.Owner, Note: note})
		return nil
	})
	if err != nil {
		return work.Item{}, err
	}
	w.resume(c.Run, msg, answered[ans.Action])
	return it, nil
}

// runParked runs draft's parked call as the holder it was asked for, in its run, under the live tree,
// with the owner's answer standing in for the asks the draft showed them (ownerAnswered).
func (w *Workspace) runParked(ctx context.Context, c work.Call, draft string) (string, error) {
	h := permtree.Holder(c.Holder)
	set, err := w.cage(h)
	if err != nil {
		return "", err
	}
	if _, ok := set[c.Tool]; !ok {
		return "", fmt.Errorf("%s is not offered to %s any more", c.Tool, h)
	}
	ctx = context.WithoutCancel(ctx)
	ctx = turnctx.WithChatID(permtree.WithHolder(ctx, h), c.Run)
	ctx = agentkit.WithResultFilter(ctx, w.sec.scanner.RedactResult)
	ctx = gate.WithLogger(gate.With(ctx, w.perms, w.perms, w.approver), agentkit.SlogLogger(w.log))
	ctx = withOwnerAnswer(ctx, ownerAnswer{draft: draft, tool: c.Tool, asks: c.Asks})
	return set.Call(ctx, c.Tool, c.Args)
}

// answered is the line a run's message about its answered draft stands as on a surface.
var answered = map[work.Action]string{
	work.Approve:       "Draft · approved",
	work.ApproveEdited: "Draft · approved, changed",
	work.SendBack:      "Draft · sent back",
	work.Reject:        "Draft · refused",
}

// draftExpired tells the run of a draft nobody answered in time that it did not run, as a refusal
// is told: the run goes on knowing, rather than waiting for an answer that will not come.
func (w *Workspace) draftExpired(it work.Item) {
	if it.Call == nil {
		return
	}
	head := fmt.Sprintf("[work item %s · %s] ", it.ID, it.Call.Tool)
	w.resume(it.Call.Run, head+"Nobody answered it in time: it was dropped and did not run.", "Draft · expired")
}

// draftInterrupted tells the run of a draft whose answer was under way when nocturn stopped what is
// known of it (work.Store.Recover): an approved call may have run, a refused one did not.
func (w *Workspace) draftInterrupted(it work.Item) {
	if it.Call == nil {
		return
	}
	head := fmt.Sprintf("[work item %s · %s] ", it.ID, it.Call.Tool)
	msg := head + "The owner answered it, but nocturn stopped before it was done; nothing ran."
	if a := it.Call.Answer; a == work.Approve || a == work.ApproveEdited {
		msg = head + "The owner approved it, but nocturn stopped while it ran: it may or may not have run. Check before you make it again."
	}
	w.resume(it.Call.Run, msg, "Draft · interrupted")
}

// resume tells a run what became of its draft, as the next message in it: text is the message's
// context, which the daemon wrote and nobody said, label what a surface shows in its place. A run
// that is gone (pruned, deleted) is told nothing.
func (w *Workspace) resume(run, text, label string) {
	if w.chats.agentStore.OwnerOf(run) == "" {
		w.log.Info("the run of an answered draft is gone; nothing resumed", "run", run)
		return
	}
	w.chats.agent.Submit(run, agentkit.Input{Context: text, ContextLabel: label})
}

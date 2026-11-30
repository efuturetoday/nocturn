package workspace

import (
	"context"
	"encoding/json"
	"log/slog"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/hitl"
	"github.com/efuturetoday/nocturn/internal/inbox"
	"github.com/efuturetoday/nocturn/internal/netgate"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/turnctx"
)

// presented records the approvals a broker shows, and answers the first with the option it is told.
type presented struct {
	b      *hitl.Broker
	option string
	got    chan hitl.Approval
}

func (p *presented) Approval(_ context.Context, a hitl.Approval) {
	select {
	case p.got <- a:
		p.b.Resolve(a.ID, p.option)
	default:
	}
}
func (p *presented) Resolved(context.Context, string) {}

func askedFixture(t *testing.T, option string) (*asked, *presented, *inbox.Log) {
	t.Helper()
	perms := testPerms(t, editDir(t), nil)
	b := hitl.NewBroker(nil, slog.New(slog.DiscardHandler))
	sink := &presented{b: b, option: option, got: make(chan hitl.Approval, 4)}
	b.Attach(context.Background(), sink)
	told := inbox.New()
	return &asked{next: b, ws: "main", perms: perms, told: told}, sink, told
}

// kept is how the asks ended, as the log keeps them.
func kept(t *testing.T, told *inbox.Log) ([]inbox.Entry, []hitl.Record) {
	t.Helper()
	entries := told.List(hitl.RecordKind)
	recs := make([]hitl.Record, len(entries))
	for i, e := range entries {
		if err := json.Unmarshal(e.Data, &recs[i]); err != nil {
			t.Fatalf("entry %s: %v", e.ID, err)
		}
	}
	return entries, recs
}

// askAs asks as http_read does, from a chat, with the arguments of the call on the ctx.
func askAs(t *testing.T, a *asked, h permtree.Holder, act gate.Action, ceiling gate.Recall) (bool, gate.Recall) {
	t.Helper()
	tool, err := agentkit.NewTool(act.Tool, "", func(ctx context.Context, _ string) (string, error) {
		ctx = turnctx.WithChatID(permtree.WithHolder(ctx, h), "c1")
		ok, _, recall, _ := a.Ask(ctx, act, ceiling, nil)
		if ok {
			return string(rune('0' + int(recall))), nil
		}
		return "no", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	set, err := agentkit.NewToolSet(tool)
	if err != nil {
		t.Fatal(err)
	}
	out, err := set.Call(context.Background(), act.Tool, `{"url":"https://api.example.com/x"}`)
	if err != nil {
		t.Fatal(err)
	}
	if out == "no" {
		return false, gate.RecallNever
	}
	return true, gate.Recall(out[0] - '0')
}

// The broker is told whom the call is for and how long "for a while" lasts, and the answer is kept.
func TestAsked_TellsTheBrokerAndKeepsTheAnswer(t *testing.T) {
	a, sink, box := askedFixture(t, "session")
	act := gate.Action{Tool: "http_read", Kind: netgate.Kind, Target: "api.example.com"}
	ok, recall := askAs(t, a, permtree.InChat("c1"), act, gate.RecallAlways)
	if !ok || recall != gate.RecallSession {
		t.Fatalf("answer = %v %v, want the one the sink gave passed through unchanged", ok, recall)
	}
	got := <-sink.got
	if got.Detail.Ws != "main" || got.Detail.Holder != "chat:c1" || got.Detail.While != defaultWhile || got.Detail.Locked {
		t.Errorf("Detail = %+v", got.Detail)
	}
	if got.Args != "url=https://api.example.com/x" {
		t.Errorf("Args = %q", got.Args)
	}
	entries, recs := kept(t, box)
	if len(entries) != 1 {
		t.Fatalf("inbox = %+v", entries)
	}
	e, r := entries[0], recs[0]
	if e.ChatID != "c1" || !e.Read || r.Outcome != hitl.Timed || r.Holder != "chat:c1" || r.Tool != "http_read" ||
		r.Target != "api.example.com" || r.Remembered != "api.example.com" || r.Args != "url=https://api.example.com/x" {
		t.Errorf("entry = %+v, record = %+v", e, r)
	}
}

// A no is kept as a no; nothing is remembered.
func TestAsked_DenialIsKept(t *testing.T) {
	a, _, box := askedFixture(t, hitl.DenyOption)
	askAs(t, a, permtree.InChat("c1"), gate.Action{Tool: "http_read", Kind: netgate.Kind, Target: "x.example.com"}, gate.RecallAlways)
	entries, recs := kept(t, box)
	if !entries[0].Read || recs[0].Outcome != hitl.Denied || recs[0].Remembered != "" {
		t.Errorf("entry = %+v, record = %+v", entries[0], recs[0])
	}
}

// A lock the owner set on the place is told to the broker, which has then only "once" to offer.
func TestAsked_ALockedPlaceIsToldAsLocked(t *testing.T) {
	a, sink, _ := askedFixture(t, "once")
	if _, _, err := a.perms.SetRule(permtree.Chat, "builtin/http_read", "api.example.com", permtree.Ask, true); err != nil {
		t.Fatal(err)
	}
	act := gate.Action{Tool: "http_read", Kind: netgate.Kind, Target: "api.example.com"}
	askAs(t, a, permtree.InChat("c1"), act, gate.RecallNever)
	got := <-sink.got
	if !got.Detail.Locked || got.Detail.While != 0 {
		t.Errorf("Detail = %+v, want locked and no while", got.Detail)
	}
}

// A spoken session's ask says which device it came from: every satellite is decided in the one voice
// column, so the holder alone cannot tell the hallway from the kitchen.
func TestAsked_ASpokenAskNamesItsDevice(t *testing.T) {
	a, sink, box := askedFixture(t, "once")
	ctx := turnctx.WithDevice(permtree.WithHolder(context.Background(), permtree.Voice), "kitchen")
	act := gate.Action{Tool: "http_read", Kind: netgate.Kind, Target: "api.example.com"}
	if _, _, _, err := a.Ask(ctx, act, gate.RecallNever, nil); err != nil {
		t.Fatal(err)
	}
	if got := <-sink.got; got.Detail.Holder != "voice" || got.Detail.Device != "kitchen" {
		t.Errorf("Detail = %+v, want the voice column asked from the kitchen", got.Detail)
	}
	if _, recs := kept(t, box); recs[0].Device != "kitchen" {
		t.Errorf("record = %+v, want it to keep the device", recs[0])
	}
}

// No approver stays no approver: the unattended posture is not wrapped into a human.
func TestAskedWith_NoApproverStaysNone(t *testing.T) {
	if got := askedWith(nil, "main", nil, inbox.New()); got != nil {
		t.Fatalf("askedWith(nil) = %v, want nil", got)
	}
}

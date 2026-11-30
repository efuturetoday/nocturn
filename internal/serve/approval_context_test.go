package serve

import (
	"context"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/hitl"
	"github.com/efuturetoday/nocturn/internal/inbox"
	"github.com/efuturetoday/nocturn/internal/view"
)

// An approval reaches the device with its context as fields: whom the call is for, the secret, the
// lock, a summary of the call, when it expires; "for a while" is "timed" with its length, and "always"
// and "once" are as they were.
func TestConn_Approval_CarriesItsContext(t *testing.T) {
	c := testConn()
	asked := time.Date(2026, 3, 1, 9, 30, 0, 0, time.UTC)
	c.Approval(context.Background(), hitl.Approval{
		ID:     "id1",
		Action: gate.Action{Tool: "http_write", Kind: "secret", Target: "portainer-api@portainer.home.example"},
		Detail: hitl.Detail{Ws: "main", Holder: "agent:backup", Secret: "portainer-api", Locked: false, While: 2 * time.Hour},
		Args:   "url=https://portainer.home.example/api method=POST",
		At:     asked, Expires: asked.Add(2 * time.Minute),
		Options: []hitl.Option{
			{ID: "once", Recall: gate.RecallNever},
			{ID: "session", Recall: gate.RecallSession},
			{ID: "always", Recall: gate.RecallAlways},
		},
	})
	req := recv(t, c).(ApprovalRequest)
	if req.Ws != "main" || req.Holder != "agent:backup" || req.Secret != "portainer-api" || req.Locked ||
		req.Args != "url=https://portainer.home.example/api method=POST" || !req.ExpiresAt.Equal(asked.Add(2*time.Minute)) {
		t.Errorf("request = %+v", req)
	}
	if req.Target != "portainer-api@portainer.home.example" || req.Kind != "secret" {
		t.Errorf("the action must stay as the gate gave it, got kind %q target %q", req.Kind, req.Target)
	}
	got := map[string]ApprovalOption{}
	for _, o := range req.Options {
		got[o.ID] = o
	}
	if o := got["once"]; o.Recall != "never" || o.DurationMs != 0 {
		t.Errorf("once = %+v", o)
	}
	if o := got["session"]; o.Recall != "timed" || o.DurationMs != 2*60*60*1000 {
		t.Errorf("session = %+v, want timed with the two hours", o)
	}
	if o := got["always"]; o.Recall != "always" || o.DurationMs != 0 {
		t.Errorf("always = %+v", o)
	}
}

// A locked place says so, and its one option is once.
func TestConn_Approval_LockedIsTold(t *testing.T) {
	c := testConn()
	c.Approval(context.Background(), hitl.Approval{
		ID: "id2", Action: gate.Action{Tool: "http_read", Kind: "net", Target: "a.example.com"},
		Detail:  hitl.Detail{Locked: true},
		Options: []hitl.Option{{ID: "once", Recall: gate.RecallNever}},
	})
	if req := recv(t, c).(ApprovalRequest); !req.Locked || len(req.Options) != 1 {
		t.Errorf("request = %+v", req)
	}
}

// approval.history lists the ended approvals, newest first, with the ids the inbox gives them, to a
// device that may manage.
func TestApprovalHistory_ListsEndedApprovalsOnly(t *testing.T) {
	c := inboxOwner(t)
	ws := mainInbox(t, c)
	t0 := time.Now().Add(-time.Hour)
	keep(t, ws, inbox.Entry{ID: "old", At: t0, Read: true}, hitl.Record{Holder: "chat:c1", Tool: "file_write", Kind: "file", Target: "notes/a.md", Outcome: hitl.Once})
	keep(t, ws, inbox.Entry{ID: "new", At: t0.Add(time.Minute)}, hitl.Record{Holder: "voice", Tool: "http_read", Kind: "net", Target: "x.example.com", Outcome: hitl.Denied})
	if _, err := ws.InboxLog().Add(inbox.Entry{ID: "note", Kind: "notify", At: t0.Add(time.Hour), Title: "not an approval"}); err != nil {
		t.Fatal(err)
	}
	ask(t, c, "main", "waiting.example.com") // what waits is not history
	c.run(t, map[string]any{"cmd": "approval.history", "ws": "main"})
	h, ok := recv(t, c).(ApprovalHistory)
	if !ok || h.Type != "approval.history" || h.Ws != "main" || len(h.Items) != 2 {
		t.Fatalf("history = %+v", h)
	}
	newest, _ := h.Items[0].Detail.(view.ApprovalDetail)
	if h.Items[0].ID != "approval:new" || newest.Outcome != "denied" || newest.Holder != "voice" || h.Items[0].Read {
		t.Errorf("newest = %+v", h.Items[0])
	}
	oldest, _ := h.Items[1].Detail.(view.ApprovalDetail)
	if h.Items[1].ID != "approval:old" || oldest.Kind != "file" || oldest.Target != "notes/a.md" || !h.Items[1].Read {
		t.Errorf("oldest = %+v", h.Items[1])
	}
}

func TestApprovalHistory_EmptyIsAnArrayAndNeedsManage(t *testing.T) {
	c := inboxOwner(t)
	c.run(t, map[string]any{"cmd": "approval.history", "ws": "main"})
	if h := recv(t, c).(ApprovalHistory); h.Items == nil || len(h.Items) != 0 {
		t.Errorf("items = %#v, want an empty array, never null", h.Items)
	}
	c.can = capabilitiesOf(auth.ClassAppliance)
	c.run(t, map[string]any{"cmd": "approval.history", "ws": "main"})
	recvError(t, c, "may not")
	c.can = capabilitiesOf(auth.ClassApp)
	c.approval(context.Background(), "approval.history", []byte(`{nope`))
	recvError(t, c, "bad approval.history")
}

package serve

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/hitl"
	"github.com/efuturetoday/nocturn/internal/inbox"
	"github.com/efuturetoday/nocturn/internal/view"
	"github.com/efuturetoday/nocturn/internal/work"
)

// inboxOwner is an owner whose workspace's inbox is composed as the daemon composes it, over a broker
// of its own.
func inboxOwner(t *testing.T) *conn {
	t.Helper()
	c := owner(t)
	c.broker = hitl.NewBroker(nil, slog.New(slog.DiscardHandler))
	composeInbox(mainInbox(t, c), c.broker, c.devices)
	return c
}

func mainInbox(t *testing.T, c *conn) inboxed {
	t.Helper()
	ws, ok := c.workspace(context.Background(), "main")
	if !ok {
		t.Fatal("no workspace main")
	}
	return ws.(inboxed)
}

// keep puts how an ask ended into the workspace's log, as its approver does.
func keep(t *testing.T, ws inboxed, e inbox.Entry, rec hitl.Record) inbox.Entry {
	t.Helper()
	data, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	e.Kind, e.Data = hitl.RecordKind, data
	e, err = ws.InboxLog().Add(e)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// poppedID is the inbox id of the work item ownerWithInbox popped.
var poppedID string

// ownerWithInbox is an owner whose workspace has had an approval answered and a work item popped.
func ownerWithInbox(t *testing.T) *conn {
	t.Helper()
	c := inboxOwner(t)
	ws := mainInbox(t, c)
	t0 := time.Now().Add(-time.Hour)
	keep(t, ws, inbox.Entry{ID: "a1", At: t0, Read: true}, hitl.Record{
		Holder: "agent:backup", Tool: "http_write", Kind: "net", Target: "api.example.com", Secret: "portainer-api",
		Args: "url=https://api.example.com", Outcome: hitl.Timed, Remembered: "api.example.com",
	})
	it, err := ws.Work().Create(work.Item{
		Title: "Timer", Body: "stand up", Type: work.TypeTask, Status: work.StatusOpen, Assignee: work.Owner,
		Remind: &work.Reminder{At: t0}, Link: &work.Link{ID: "c9"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ws.Work().Update(it.ID, "", func(it *work.Item) error { it.Remind.Popped = t0.Add(time.Minute); return nil }); err != nil {
		t.Fatal(err)
	}
	poppedID = "remind:" + it.ID
	return c
}

func items(t *testing.T, c *conn) NotificationList {
	t.Helper()
	c.run(t, map[string]any{"cmd": "notification.list", "ws": "main"})
	got, ok := recv(t, c).(NotificationList)
	if !ok || got.Type != "notification.list" || got.Ws != "main" {
		t.Fatalf("reply = %+v", got)
	}
	return got
}

func byID(items []view.InboxItem, id string) *view.InboxItem {
	for i := range items {
		if items[i].ID == id {
			return &items[i]
		}
	}
	return nil
}

// ask makes the broker wait on an approval of workspace ws and returns its id.
func ask(t *testing.T, c *conn, ws, target string) string {
	t.Helper()
	sink := &fakeSink{gotID: make(chan string, 1)}
	c.broker.Attach(context.Background(), sink)
	go c.broker.Ask(hitl.WithDetail(context.Background(), hitl.Detail{Ws: ws, Holder: "chat:c1"}),
		gate.Action{Tool: "http_read", Kind: "net", Target: target}, gate.RecallNever, nil)
	id := <-sink.gotID
	c.broker.Detach(sink)
	return id
}

// The inbox is the waiting approvals and the devices asking to join on top, then the log and the
// runs newest first, and counts what has not been read.
func TestNotificationList_ComposesTheInbox(t *testing.T) {
	c := ownerWithInbox(t)
	waitingID := ask(t, c, "main", "pending.example.com")
	ask(t, c, "other", "elsewhere.example.com") // an ask of another workspace is not this one's
	join := c.devices.Join("tablet", "android")

	got := items(t, c)
	ids := make([]string, len(got.Items))
	for i, it := range got.Items {
		ids[i] = it.ID
	}
	if want := []string{inboxWaiting + ":" + waitingID, inboxPairing + ":" + join, poppedID, "approval:a1"}; strings.Join(ids, " ") != strings.Join(want, " ") {
		t.Fatalf("ids = %v, want %v", ids, want)
	}
	waiting := got.Items[0]
	if d, ok := waiting.Detail.(view.ApprovalDetail); !ok || waiting.Kind != "approval" || !waiting.Waiting || waiting.Read ||
		d.ApprovalID != waitingID || d.Target != "pending.example.com" || d.Holder != "chat:c1" || d.ExpiresAt.IsZero() {
		t.Errorf("waiting approval = %+v", waiting)
	}
	if p := got.Items[1]; p.Kind != "pairing" || p.Title != "tablet" || !p.Waiting ||
		p.Detail != (view.PairingDetail{JoinID: join, Platform: "android"}) {
		t.Errorf("pairing = %+v", p)
	}
	a1 := byID(got.Items, "approval:a1")
	if d, ok := a1.Detail.(view.ApprovalDetail); !ok || d.Outcome != "timed" || d.Secret != "portainer-api" || !a1.Read {
		t.Errorf("answered approval = %+v", a1)
	}
	if r1 := byID(got.Items, poppedID); r1.Kind != "remind" || r1.ChatID != "c9" || r1.Read || r1.Title != "Timer" ||
		r1.Detail.(view.WorkDetail).ItemID != strings.TrimPrefix(poppedID, "remind:") {
		t.Errorf("reminder = %+v", r1)
	}
	if got.Unread != 3 { // the waiting approval, the device, the reminder
		t.Errorf("unread = %d, want 3", got.Unread)
	}
}

// A device that may not enrol is not shown the devices waiting to join.
func TestNotificationList_NoJoinsWithoutEnrol(t *testing.T) {
	c := ownerWithInbox(t)
	c.can.enrol = false
	c.devices.Join("tablet", "android")
	for _, it := range items(t, c).Items {
		if it.Kind == "pairing" {
			t.Errorf("a join was shown to a device that may not enrol: %+v", it)
		}
	}
}

// notification.markRead marks the named items read and everything with all; a waiting item stays
// unread, an id that is nothing is ignored, and the change is announced.
func TestNotificationMarkRead(t *testing.T) {
	c := ownerWithInbox(t)
	waiting := inboxWaiting + ":" + ask(t, c, "main", "pending.example.com")
	got := make(chan struct{}, 4)
	mainInbox(t, c).Inbox().OnChange(func() { got <- struct{}{} })

	c.run(t, map[string]any{"cmd": "notification.markRead", "ws": "main", "ids": []string{poppedID, "nothing", "r1", waiting}})
	select {
	case <-got:
	case <-time.After(time.Second):
		t.Fatal("the change was not announced")
	}
	list := items(t, c)
	if it := byID(list.Items, poppedID); !it.Read {
		t.Errorf("popped = %+v, want it read", it)
	}
	if it := byID(list.Items, waiting); it.Read {
		t.Errorf("a waiting approval was marked read: %+v", it)
	}

	c.run(t, map[string]any{"cmd": "notification.markRead", "ws": "main", "all": true})
	if n := items(t, c).Unread; n != 1 {
		t.Errorf("unread = %d after marking all, want the waiting approval alone", n)
	}
}

func TestNotification_Refusals(t *testing.T) {
	c := owner(t)
	c.can = capabilitiesOf(auth.ClassAppliance)
	for _, cmd := range []string{"notification.list", "notification.markRead"} {
		c.run(t, map[string]any{"cmd": cmd, "ws": "main", "all": true})
		recvError(t, c, "may not")
	}
	c = owner(t)
	c.run(t, map[string]any{"cmd": "notification.markRead", "ws": "main"}) // nothing named, not all
	recvError(t, c, "bad notification.markRead")
	c.notificationCmd(context.Background(), "notification.list", []byte(`{nope`))
	recvError(t, c, "bad notification.list")
	c.notificationCmd(context.Background(), "notification.bogus", []byte(`{}`))
	recvError(t, c, "unknown action")
	c.run(t, map[string]any{"cmd": "notification.list", "ws": "ghost"})
	recvError(t, c, "unknown workspace")
}

// What a workspace keeps for its inbox is announced to every device as the inbox changing.
func TestAttach_AnnouncesInboxChanges(t *testing.T) {
	c := owner(t)
	ws, _ := c.workspace(context.Background(), "main")
	attach(context.Background(), c.hub, ws.(observed), nil, c.devices)
	_, _ = ws.(observed).InboxLog().Add(inbox.Entry{Kind: "notify", Title: "x"})
	if m, ok := recv(t, c).(NotificationChanged); !ok || m.Ws != "main" {
		t.Fatalf("broadcast = %+v", m)
	}
}

package serve

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/view"
	"github.com/efuturetoday/nocturn/internal/work"
)

func workGot(t *testing.T, c *conn) view.WorkItem {
	t.Helper()
	got, ok := recv(t, c).(WorkGot)
	if !ok || got.Type != "work.item" || got.Ws != "main" {
		t.Fatalf("reply = %+v", got)
	}
	return got.Item
}

func workListed(t *testing.T, c *conn) WorkList {
	t.Helper()
	got, ok := recv(t, c).(WorkList)
	if !ok || got.Type != "work.list" {
		t.Fatalf("reply = %#v", got)
	}
	return got
}

// A fresh workspace lists no items and no collections as [] and every built-in type with its layout.
func TestWorkList_Empty(t *testing.T) {
	c := owner(t)
	c.run(t, map[string]any{"cmd": "work.list", "ws": "main"})
	got := workListed(t, c)
	b, _ := json.Marshal(got)
	if got.Items == nil || got.Collections == nil || len(got.Types) != len(work.Builtins().List()) {
		t.Fatalf("list = %s", b)
	}
}

func TestWork_TheOwnerMakesChangesAndMovesItems(t *testing.T) {
	c := owner(t)
	c.run(t, map[string]any{"cmd": "work.collectionCreate", "ws": "main", "name": "Recipes", "type": "recipe"})
	list := workListed(t, c)
	if len(list.Collections) != 1 || list.Collections[0].View != "cards" {
		t.Fatalf("collections = %+v", list.Collections)
	}
	recipes := list.Collections[0].ID

	c.run(t, map[string]any{"cmd": "work.create", "ws": "main", "title": "Pancakes", "collection": recipes,
		"data": map[string]any{"ingredients": []map[string]any{{"text": "flour", "done": true}, {"text": "eggs"}}, "steps": []string{"mix"}}})
	it := workGot(t, c)
	if it.Type != "recipe" || it.Collection != recipes || it.Status != "" || it.By != "owner" {
		t.Fatalf("created = %+v", it)
	}

	c.run(t, map[string]any{"cmd": "work.create", "ws": "main", "title": "Bad", "type": "recipe", "data": map[string]any{"steps": []string{}}})
	recvError(t, c, "data/ingredients: missing")
	c.run(t, map[string]any{"cmd": "work.create", "ws": "main", "title": "Forged", "type": "draft"})
	recvError(t, c, "draft")

	c.run(t, map[string]any{"cmd": "work.action", "ws": "main", "id": it.ID, "block": 3, "action": "addTo"})
	acted, ok := recv(t, c).(WorkActed)
	if !ok || len(acted.Made) != 1 || acted.Made[0].Title != "flour" || acted.Collection == "" {
		t.Fatalf("acted = %+v", acted)
	}

	empty := ""
	c.run(t, map[string]any{"cmd": "work.update", "ws": "main", "id": it.ID, "collection": empty, "title": "Pancakes, thin"})
	if got := workGot(t, c); got.Collection != "" || got.Title != "Pancakes, thin" {
		t.Fatalf("moved = %+v", got)
	}
	c.run(t, map[string]any{"cmd": "work.create", "ws": "main", "title": "Call the plumber", "remindAt": "2099-12-01T09:00:00+01:00"})
	task := workGot(t, c)
	if task.Status != "open" || task.Assignee != "owner" || task.RemindAt.IsZero() {
		t.Fatalf("task = %+v", task)
	}
	c.run(t, map[string]any{"cmd": "work.update", "ws": "main", "id": task.ID, "status": "done"})
	if got := workGot(t, c); got.Status != "done" {
		t.Fatalf("done = %+v", got)
	}
}

func TestWork_AnswerRefusals(t *testing.T) {
	c := owner(t)
	c.run(t, map[string]any{"cmd": "work.answer", "ws": "main", "id": "w-1", "action": "maybe"})
	recvError(t, c, "bad work.answer")
	c.run(t, map[string]any{"cmd": "work.create", "ws": "main", "title": "A task"})
	it := workGot(t, c)
	c.run(t, map[string]any{"cmd": "work.answer", "ws": "main", "id": it.ID, "action": "approve"})
	recvError(t, c, "not a draft waiting")
	c.run(t, map[string]any{"cmd": "work.list", "ws": "ghost"})
	recvError(t, c, "unknown workspace")
}

// The owner reads an item's revisions and puts the first back: the restore answers with the item, is
// the newest revision, by the owner, and a revision there is not is refused.
func TestWork_RevisionsAndRestore(t *testing.T) {
	c := owner(t)
	c.run(t, map[string]any{"cmd": "work.create", "ws": "main", "title": "Dentist at 10"})
	it := workGot(t, c)
	c.run(t, map[string]any{"cmd": "work.update", "ws": "main", "id": it.ID, "title": "Dentist at 11"})
	workGot(t, c)
	c.run(t, map[string]any{"cmd": "work.update", "ws": "main", "id": it.ID, "status": "done"})
	workGot(t, c)

	revisions := func() []view.WorkRevision {
		t.Helper()
		c.run(t, map[string]any{"cmd": "work.revisions", "ws": "main", "id": it.ID})
		got, ok := recv(t, c).(WorkRevisions)
		if !ok || got.ID != it.ID || got.Ws != "main" {
			t.Fatalf("reply = %#v", got)
		}
		return got.Revisions
	}
	revs := revisions()
	if len(revs) != 2 || revs[0].Rev != 2 || !revs[0].Current || revs[0].Summary != "Title" || revs[1].Item.Title != "Dentist at 10" {
		t.Fatalf("revisions = %+v", revs)
	}

	c.run(t, map[string]any{"cmd": "work.restore", "ws": "main", "id": it.ID, "rev": 1})
	if got := workGot(t, c); got.Title != "Dentist at 10" || got.Status != "done" {
		t.Fatalf("restored = %+v", got)
	}
	revs = revisions()
	if len(revs) != 3 || revs[0].Rev != 3 || revs[0].Note != "restored rev 1" || revs[0].ByLabel != "You" || !revs[0].Current {
		t.Fatalf("after the restore = %+v", revs)
	}
	c.run(t, map[string]any{"cmd": "work.restore", "ws": "main", "id": it.ID, "rev": 7})
	recvError(t, c, "no such revision")
	c.run(t, map[string]any{"cmd": "work.restore", "ws": "main", "id": it.ID})
	recvError(t, c, "bad work.restore")
}

// A device that may not approve answers no draft, by any of the four answers or by the mini-chat's
// send-back: the command line's bearer (chat, no approve) must not release a gated call, nor end the
// ask the owner's phone is there to decide. The draft still waits.
func TestWork_ADeviceThatMayNotApproveAnswersNoDraft(t *testing.T) {
	c := owner(t)
	c.can = capabilitiesOf(auth.ClassTool)
	ws, ok := c.workspace(context.Background(), "main")
	if !ok {
		t.Fatal("no workspace main")
	}
	d, err := ws.Work().Create(work.Item{
		Title: "file_write · notes/x.txt", Type: work.TypeDraft, Status: work.StatusWaiting, Assignee: work.Owner,
		Call: &work.Call{Tool: "file_write", Args: `{"path":"notes/x.txt","content":"x"}`, Kind: "file", Target: "notes/x.txt", Holder: "agent:scribe", Run: "r1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, answer := range []map[string]any{
		{"action": "approve"},
		{"action": "approveEdited", "args": `{"path":"notes/y.txt","content":"y"}`},
		{"action": "sendBack", "instruction": "shorter"},
		{"action": "reject"},
	} {
		answer["cmd"], answer["ws"], answer["id"] = "work.answer", "main", d.ID
		c.run(t, answer)
		recvError(t, c, "may not answer drafts")
	}
	c.run(t, map[string]any{"cmd": "work.say", "ws": "main", "id": d.ID, "text": "shorter"})
	recvError(t, c, "may not answer drafts")
	if got, _ := ws.Work().Get(d.ID); !got.AwaitsAnswer() || got.Call.Answer != "" {
		t.Fatalf("the draft was answered: %+v / %+v", got, got.Call)
	}
}

// An appliance never reaches the household's work: the domain takes chat.
func TestWork_NotForAnAppliance(t *testing.T) {
	c := owner(t)
	c.can = capabilitiesOf(auth.ClassAppliance)
	c.run(t, map[string]any{"cmd": "work.list", "ws": "main"})
	if _, ok := recv(t, c).(WorkList); ok {
		t.Fatal("an appliance listed the work items")
	}
}

// A draft waiting on the owner shows in the inbox once, as work, and never as a waiting approval.
func TestWork_ADraftIsInTheInboxOnce(t *testing.T) {
	c := inboxOwner(t)
	ws := mainInbox(t, c)
	if _, err := ws.Work().Create(work.Item{
		Title: "mail_send · alice@example.com", Type: work.TypeDraft, Status: work.StatusWaiting, Assignee: work.Owner,
		Call: &work.Call{Tool: "mail_send", Args: `{}`, Kind: "mail.send", Target: "alice@example.com", Holder: "agent:mail", Run: "r1"},
	}); err != nil {
		t.Fatal(err)
	}
	got := items(t, c)
	if len(got.Items) != 1 || got.Items[0].Kind != "work" || !got.Items[0].Waiting {
		t.Fatalf("inbox = %+v", got.Items)
	}
	if d := got.Items[0].Detail.(view.WorkDetail); d.Tool != "mail_send" || d.Target != "alice@example.com" {
		t.Fatalf("detail = %+v", d)
	}
}

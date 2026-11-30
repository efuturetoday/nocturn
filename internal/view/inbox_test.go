package view_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/chat"
	"github.com/efuturetoday/nocturn/internal/hitl"
	"github.com/efuturetoday/nocturn/internal/inbox"
	"github.com/efuturetoday/nocturn/internal/view"
)

type asking []hitl.Approval

func (a asking) Waiting() []hitl.Approval { return a }

type joining []auth.PendingJoin

func (j joining) PendingJoins() []auth.PendingJoin { return j }

// runs is an agent store in memory: its runs, those in progress, and the read cursor.
type runs struct {
	metas   []chat.Meta
	running []string
}

func (r *runs) List() ([]chat.Meta, error) { return slices.Clone(r.metas), nil }
func (r *runs) Running() []string          { return r.running }
func (r *runs) MarkRead(id string) error {
	for i := range r.metas {
		if r.metas[i].ID == id {
			r.metas[i].Read = r.metas[i].Updated
		}
	}
	return nil
}

var inboxT0 = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

// A waiting approval is this workspace's, waits, is never read, and says what answers it.
func TestWaitingApprovals(t *testing.T) {
	src := view.WaitingApprovals(asking{
		{ID: "w1", ChatID: "c1", Action: gate.Action{Tool: "http_read", Kind: "net", Target: "a.example.com"},
			Detail: hitl.Detail{Ws: "main", Holder: "chat:c1", Secret: "s"}, Args: "url=x", At: inboxT0, Expires: inboxT0.Add(2 * time.Minute)},
		{ID: "w2", Detail: hitl.Detail{Ws: "other"}},
	}, "main")
	got, err := src.Items(inbox.Viewer{})
	if err != nil || len(got) != 1 {
		t.Fatalf("items = %+v, %v, want this workspace's one", got, err)
	}
	it := got[0]
	d, ok := it.Detail.(view.ApprovalDetail)
	if it.ID != "w1" || it.Kind != "approval" || !it.Waiting || it.Read || it.ChatID != "c1" || !ok ||
		d.ApprovalID != "w1" || d.Holder != "chat:c1" || d.Target != "a.example.com" || d.Secret != "s" || d.Args != "url=x" ||
		!d.ExpiresAt.Equal(inboxT0.Add(2*time.Minute)) {
		t.Errorf("item = %+v", it)
	}
	if _, marks := src.(inbox.Marker); marks {
		t.Error("a waiting approval has a read state")
	}
}

// What the log kept of an ask is shown with how it ended; one it cannot read is left out; marking
// reaches only its own kind.
func TestEndedApprovals(t *testing.T) {
	l := inbox.New()
	rec, _ := json.Marshal(hitl.Record{Holder: "voice", Tool: "http_read", Kind: "net", Target: "x", Outcome: hitl.Denied})
	a, _ := l.Add(inbox.Entry{Kind: hitl.RecordKind, At: inboxT0, ChatID: "c1", Data: rec})
	l.Add(inbox.Entry{Kind: hitl.RecordKind, At: inboxT0, Data: json.RawMessage(`"not a record"`)})
	l.Add(inbox.Entry{Kind: "notify", At: inboxT0, Title: "x"})

	src := view.EndedApprovals(l)
	got, err := src.Items(inbox.Viewer{})
	if err != nil || len(got) != 1 {
		t.Fatalf("items = %+v, %v", got, err)
	}
	d, ok := got[0].Detail.(view.ApprovalDetail)
	if got[0].ID != a.ID || got[0].Kind != "approval" || got[0].ChatID != "c1" || !ok ||
		d.Outcome != "denied" || d.Holder != "voice" || d.ApprovalID != "" {
		t.Errorf("item = %+v", got[0])
	}
	if c, _ := src.(inbox.Marker).MarkRead(); c != 2 || l.List("notify")[0].Read {
		t.Errorf("marking every approval read changed %d, or reached the notice", c)
	}
}

// A notice is its title and message and nothing more.
func TestNotices(t *testing.T) {
	l := inbox.New()
	l.Add(inbox.Entry{Kind: "notify", At: inboxT0, ChatID: "c9", Title: "Timer", Message: "stand up"})
	got, _ := view.Notices(l, "notify").Items(inbox.Viewer{})
	if len(got) != 1 || got[0].Kind != "notify" || got[0].Title != "Timer" || got[0].Message != "stand up" ||
		got[0].ChatID != "c9" || got[0].Detail != nil {
		t.Errorf("items = %+v", got)
	}
}

// A device asking to join is shown only to a viewer that may enrol, waits, and carries its join.
func TestPairings(t *testing.T) {
	src := view.Pairings(joining{{JoinID: "j1", Name: "tablet", Platform: "android", Code: "123456"}})
	if got, _ := src.Items(inbox.Viewer{}); len(got) != 0 {
		t.Errorf("a viewer that may not enrol was shown %+v", got)
	}
	got, _ := src.Items(inbox.Viewer{Enrol: true})
	if len(got) != 1 || got[0].ID != "j1" || got[0].Kind != "pairing" || !got[0].Waiting || got[0].Title != "tablet" ||
		got[0].Detail != (view.PairingDetail{JoinID: "j1", Platform: "android"}) {
		t.Errorf("items = %+v", got)
	}
}

// A run is shown once it is not in progress, read when its chat is; marking all reaches every run.
func TestAgentRuns(t *testing.T) {
	r := &runs{metas: []chat.Meta{
		{ID: "r1", Agent: "a", Updated: inboxT0.Add(time.Hour), Err: "boom"},
		{ID: "r2", Agent: "a", Updated: inboxT0.Add(2 * time.Hour), Read: inboxT0.Add(2 * time.Hour)},
		{ID: "live", Agent: "a", Updated: inboxT0.Add(3 * time.Hour)},
	}, running: []string{"live"}}
	src := view.AgentRuns(r)
	got, err := src.Items(inbox.Viewer{})
	if err != nil || len(got) != 2 {
		t.Fatalf("items = %+v, %v, want the two finished runs", got, err)
	}
	if got[0].ID != "r1" || got[0].Read || got[0].Kind != "run" || got[0].ChatID != "r1" ||
		got[0].Detail != (view.RunDetail{Agent: "a", Err: "boom"}) {
		t.Errorf("r1 = %+v", got[0])
	}
	if !got[1].Read {
		t.Errorf("r2 was read at its last update: %+v", got[1])
	}
	m := src.(inbox.Marker)
	if n, _ := m.MarkRead("r1", "nothing"); n != 1 {
		t.Errorf("marking r1 changed %d", n)
	}
	if n, _ := m.MarkRead(); n != 1 || r.metas[2].Read.IsZero() {
		t.Errorf("marking all changed %d, want the run in progress too", n)
	}
}

// The wire envelope is the box's item as it is, and nothing is an empty array.
func TestInboxItems(t *testing.T) {
	if got := view.InboxItems(nil); got == nil || len(got) != 0 {
		t.Errorf("items = %#v, want [] and not null", got)
	}
	got := view.InboxItems([]inbox.Item{{ID: "run:r1", Kind: "run", At: inboxT0, Title: "t", ChatID: "r1", Detail: view.RunDetail{Agent: "a"}}})
	if got[0].ID != "run:r1" || got[0].Kind != "run" || got[0].Detail != (view.RunDetail{Agent: "a"}) {
		t.Errorf("item = %+v", got[0])
	}
}

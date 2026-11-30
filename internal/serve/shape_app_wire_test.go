package serve

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/chat"
	"github.com/efuturetoday/nocturn/internal/hitl"
	"github.com/efuturetoday/nocturn/internal/inbox"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/view"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// The bytes of what the redesigned app reads: the inbox, the approval history, the permission tree,
// an agent's request and where an agent stands. Written out in full, as TestWireShape_Outbound does,
// because the app's types are generated from these structs and a field renamed or dropped must not
// reach the wire unnoticed.
func TestWireShape_AppProtocol(t *testing.T) {
	at := time.Date(2026, 3, 1, 9, 30, 0, 0, time.UTC)
	kept := inbox.New()
	rec, _ := json.Marshal(hitl.Record{
		Holder: "agent:backup", Tool: "http_write", Kind: "secret", Target: "portainer-api@portainer.home.example", Secret: "portainer-api",
		Args: "url=https://portainer.home.example", Outcome: hitl.Timed, Remembered: "portainer-api@portainer.home.example",
	})
	kept.Add(inbox.Entry{ID: "a1", Kind: hitl.RecordKind, At: at, Read: true, ChatID: "c1", Data: rec})
	kept.Add(inbox.Entry{ID: "r1", Kind: "remind", At: at.Add(time.Minute), ChatID: "c9", Title: "Timer", Message: "stand up"})
	run := chat.Meta{ID: "run1", Name: "Run now.", Source: chat.Source("agent"), Agent: "backup", Created: at, Updated: at.Add(time.Hour), Turns: 1, Preview: "done", Err: "context canceled"}
	waiting := hitl.Approval{
		ID: "w1", ChatID: "c2", Action: gate.Action{Tool: "http_read", Kind: "net", Target: "a.example.com"},
		Detail: hitl.Detail{Ws: "main", Holder: "chat:c2"}, Args: "url=https://a.example.com", At: at, Expires: at.Add(2 * time.Minute),
	}
	box := inbox.NewBox()
	box.Add(inboxWaiting, view.WaitingApprovals(fixedAsks{waiting}, "main"))
	box.Add(inboxPairing, view.Pairings(fixedJoins{{JoinID: "j1", Name: "tablet", Platform: "android", Code: "123456"}}))
	box.Add(inboxApprovals, view.EndedApprovals(kept))
	box.Add(inboxRemind, view.Notices(kept, "remind"))
	box.Add(inboxRuns, view.AgentRuns(&fixedRuns{run}))
	all, err := box.Items(inbox.Viewer{Enrol: true})
	if err != nil {
		t.Fatal(err)
	}
	history, err := box.ItemsOf(inbox.Viewer{}, inboxApprovals)
	if err != nil {
		t.Fatal(err)
	}
	none, _ := inbox.NewBox().ItemsOf(inbox.Viewer{}, inboxApprovals)

	tree, err := permtree.New(
		[]permtree.Node{{ID: "builtin/file_write", Target: permtree.Path}, {ID: "mcp/s/deploy"}},
		[]permtree.Rule{
			{Node: "builtin/file_write", Target: "notes/*", Holder: permtree.Agent("a"), Cell: permtree.Allow, Source: permtree.SourceOwner},
			{Node: "mcp/s/deploy", Holder: permtree.Chat, Cell: permtree.Ask, Locked: true, Source: permtree.SourceOwner},
			{Node: "mcp/gone/x", Holder: permtree.Chat, Cell: permtree.Off, Source: permtree.SourceOwner},
		}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ptree := view.PermissionTreeOf(tree.View([]permtree.Holder{permtree.Chat, permtree.Agent("a")}, at))

	for _, tc := range []struct {
		name string
		msg  any
		want string
	}{
		{
			"approval.request", ApprovalRequest{
				Type: "approval.request", ID: "w1", Ws: "main", Frame: 4, ChatID: "c2", Holder: "agent:backup", Tool: "http_write", Kind: "secret",
				Target: "portainer-api@portainer.home.example", Secret: "portainer-api", Args: "url=https://portainer.home.example", Locked: true,
				ExpiresAt: at.Add(2 * time.Minute),
				Options: []ApprovalOption{
					{ID: "once", Recall: "never"},
					{ID: "session", Recall: "timed", DurationMs: 7200000},
					{ID: "widen0", Recall: "always", Widen: &ApprovalGrant{Kind: "net", Target: "*.example.com"}},
				},
			},
			`{"type":"approval.request","id":"w1","ws":"main","frame":4,"chatId":"c2","holder":"agent:backup","tool":"http_write","kind":"secret","target":"portainer-api@portainer.home.example","secret":"portainer-api","args":"url=https://portainer.home.example","locked":true,"expiresAt":"2026-03-01T09:32:00Z","options":[{"id":"once","recall":"never"},{"id":"session","recall":"timed","durationMs":7200000},{"id":"widen0","recall":"always","widen":{"kind":"net","target":"*.example.com"}}]}`,
		},
		{"approval.history", ApprovalHistory{Type: "approval.history", Ws: "main", Items: view.InboxItems(history)}, `{"type":"approval.history","ws":"main","items":[{"id":"approval:a1","kind":"approval","at":"2026-03-01T09:30:00Z","read":true,"chatId":"c1","detail":{"holder":"agent:backup","tool":"http_write","kind":"secret","target":"portainer-api@portainer.home.example","secret":"portainer-api","args":"url=https://portainer.home.example","outcome":"timed","remembered":"portainer-api@portainer.home.example"}}]}`},
		{"approval.history none", ApprovalHistory{Type: "approval.history", Ws: "main", Items: view.InboxItems(none)}, `{"type":"approval.history","ws":"main","items":[]}`},
		{"notification.list", NotificationList{Type: "notification.list", Ws: "main", Items: view.InboxItems(all), Unread: inbox.Unread(all)}, `{"type":"notification.list","ws":"main","items":[{"id":"waiting:w1","kind":"approval","at":"2026-03-01T09:30:00Z","read":false,"waiting":true,"chatId":"c2","detail":{"approvalId":"w1","holder":"chat:c2","tool":"http_read","kind":"net","target":"a.example.com","args":"url=https://a.example.com","expiresAt":"2026-03-01T09:32:00Z"}},{"id":"pairing:j1","kind":"pairing","read":false,"waiting":true,"title":"tablet","detail":{"joinId":"j1","platform":"android"}},{"id":"run:run1","kind":"run","at":"2026-03-01T10:30:00Z","read":false,"title":"Run now.","message":"done","chatId":"run1","detail":{"agent":"backup","err":"context canceled"}},{"id":"remind:r1","kind":"remind","at":"2026-03-01T09:31:00Z","read":false,"title":"Timer","message":"stand up","chatId":"c9"},{"id":"approval:a1","kind":"approval","at":"2026-03-01T09:30:00Z","read":true,"chatId":"c1","detail":{"holder":"agent:backup","tool":"http_write","kind":"secret","target":"portainer-api@portainer.home.example","secret":"portainer-api","args":"url=https://portainer.home.example","outcome":"timed","remembered":"portainer-api@portainer.home.example"}}],"unread":4}`},
		{"notification.changed", NotificationChanged{Type: "notification.changed", Ws: "main"}, `{"type":"notification.changed","ws":"main"}`},
		{"permission.tree", PermissionTreeReply{Type: "permission.tree", Ws: "main", Tree: ptree}, `{"type":"permission.tree","ws":"main","tree":{"holders":[{"id":"chat","kind":"chat"},{"id":"agent:a","kind":"agent"}],"nodes":[{"id":"builtin","name":"builtin","kind":"group","cells":[{"holder":"chat","cell":"off","origin":"none","where":"nothing says otherwise"},{"holder":"agent:a","cell":"off","origin":"none","where":"nothing says otherwise"}],"children":[{"id":"builtin/file_write","name":"file_write","kind":"tool","type":"path","cells":[{"holder":"chat","cell":"off","origin":"none","where":"nothing says otherwise"},{"holder":"agent:a","cell":"off","origin":"none","where":"nothing says otherwise"}],"children":[{"id":"builtin/file_write","name":"notes/*","kind":"target","pattern":"notes/*","cells":[{"holder":"chat","cell":"off","origin":"none","where":"nothing says otherwise"},{"holder":"agent:a","cell":"allow","origin":"set","source":"owner","where":"set by owner"}]}]}]},{"id":"mcp","name":"mcp","kind":"group","cells":[{"holder":"chat","cell":"off","origin":"none","where":"nothing says otherwise"},{"holder":"agent:a","cell":"off","origin":"none","where":"nothing says otherwise"}],"children":[{"id":"mcp/s","name":"s","kind":"group","cells":[{"holder":"chat","cell":"off","origin":"none","where":"nothing says otherwise"},{"holder":"agent:a","cell":"off","origin":"none","where":"nothing says otherwise"}],"children":[{"id":"mcp/s/deploy","name":"deploy","kind":"tool","locked":true,"cells":[{"holder":"chat","cell":"ask","origin":"set","source":"owner","where":"set by owner, locked"},{"holder":"agent:a","cell":"off","origin":"none","where":"nothing says otherwise, locked"}]}]}]}],"unplaced":[{"node":"mcp/gone/x","holder":"chat","cell":"off","source":"owner"}]}}`},
		{
			"permission.saved", PermissionSaved{Type: "permission.saved", Ws: "main", Warn: "allow on x covers no target",
				Rule: view.PermissionRuleOf(permtree.Rule{Node: "builtin/file_write", Holder: permtree.Agent("a"), Cell: permtree.Ask, Locked: true, Source: permtree.SourceOwner})},
			`{"type":"permission.saved","ws":"main","rule":{"node":"builtin/file_write","holder":"agent:a","cell":"ask","locked":true,"source":"owner"},"warn":"allow on x covers no target"}`,
		},
		{"permission.changed", PermissionChanged{Type: "permission.changed", Ws: "main"}, `{"type":"permission.changed","ws":"main"}`},
		{"chat.deleted", ChatDeleted{Type: "chat.deleted", Ws: "main", Kind: "agent", ID: "run1"}, `{"type":"chat.deleted","ws":"main","kind":"agent","id":"run1"}`},
		{
			"agent.request", AgentRequestInfo{Type: "agent.request", Ws: "main", Request: view.AgentRequestOf(workspace.AgentAccess{
				Agent: "backup", Requested: []string{"dns_resolve", "time_now"}, Pending: []string{"dns_resolve"},
				Accepted: map[string]permtree.Cell{"time_now": permtree.Allow, "file_read": permtree.Ask},
				Proposed: map[string]permtree.Cell{"dns_resolve": permtree.Ask, "time_now": permtree.Allow},
			})},
			`{"type":"agent.request","ws":"main","request":{"agent":"backup","tools":[{"tool":"dns_resolve","requested":true,"proposed":"ask","pending":true},{"tool":"file_read","has":"ask"},{"tool":"time_now","requested":true,"proposed":"allow","has":"allow"}]}}`,
		},
		{
			"agent.list", AgentList{Type: "agent.list", Ws: "main", Agents: []view.Agent{{
				Name: "backup", When: "0 3 * * *", Running: true, RunID: "run2", Next: at.Add(time.Hour),
				Last: &view.AgentRun{ID: "run1", At: at, Err: "context canceled"},
			}}},
			`{"type":"agent.list","ws":"main","agents":[{"name":"backup","when":"0 3 * * *","asks":false,"running":true,"runId":"run2","next":"2026-03-01T10:30:00Z","last":{"id":"run1","at":"2026-03-01T09:30:00Z","err":"context canceled"}}]}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := json.Marshal(tc.msg)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			if string(got) != tc.want {
				t.Errorf("wire changed\n got: %s\nwant: %s", got, tc.want)
			}
		})
	}
}

type fixedAsks []hitl.Approval

func (a fixedAsks) Waiting() []hitl.Approval { return a }

type fixedJoins []auth.PendingJoin

func (j fixedJoins) PendingJoins() []auth.PendingJoin { return j }

type fixedRuns []chat.Meta

func (r *fixedRuns) List() ([]chat.Meta, error) { return *r, nil }
func (r *fixedRuns) Running() []string          { return nil }
func (r *fixedRuns) MarkRead(string) error      { return nil }

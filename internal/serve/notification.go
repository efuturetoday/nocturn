package serve

import (
	"context"
	"encoding/json"

	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/hitl"
	"github.com/efuturetoday/nocturn/internal/inbox"
	"github.com/efuturetoday/nocturn/internal/tools"
	"github.com/efuturetoday/nocturn/internal/view"
	"github.com/efuturetoday/nocturn/internal/work"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// The owner's inbox: what a workspace tells them and that is worth finding again. Approvals waiting and
// answered, devices asking to join, the runs agents finished, work items that wait on the owner or
// whose time came, and notices the assistant sent, newest first, with a read state every device shares.
//
// It takes `manage`: an approval's arguments and a notice's message are the household's business. A
// device that may not enrol is not shown the devices waiting to join.

// NotificationListCmd requests a workspace's inbox (client → server).
type NotificationListCmd struct {
	Cmd string `json:"cmd" tstype:"'notification.list'"`
	Ws  string `json:"ws"`
}

// NotificationMarkReadCmd marks inbox items read (client → server): the items named by IDs (an item's
// id as notification.list gave it), or every item when All. A waiting approval or a device asking to
// join is never read — it stays until it is answered — and an id that is nothing is ignored, as two
// devices marking one item is an ordinary race. What changed is announced with notification.changed.
type NotificationMarkReadCmd struct {
	Cmd string   `json:"cmd" tstype:"'notification.markRead'"`
	Ws  string   `json:"ws"`
	IDs []string `json:"ids,omitempty"`
	All bool     `json:"all,omitempty"`
}

// NotificationList is a workspace's inbox (server → client), replying to notification.list.
type NotificationList struct {
	Type  string           `json:"type" tstype:"'notification.list'"`
	Ws    string           `json:"ws"`
	Items []view.InboxItem `json:"items" tstype:"view.InboxEntry[]"`
	// Unread counts the items not read, waiting ones included: what a badge shows.
	Unread int `json:"unread"`
}

// NotificationChanged is broadcast to every device when a workspace's inbox changed (server → client):
// something was kept, or something was marked read (inbox.Box.OnChange). It carries no payload; the
// client lists again.
type NotificationChanged struct {
	Type string `json:"type" tstype:"'notification.changed'"`
	Ws   string `json:"ws"`
}

// notificationCmd dispatches a notification.* action.
func (c *conn) notificationCmd(ctx context.Context, cmd string, data []byte) {
	if !c.can.manage {
		c.badRequest(ctx, "this device may not read the household's inbox")
		return
	}
	switch cmd {
	case "notification.list":
		var m NotificationListCmd
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad notification.list")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		items, err := ws.Inbox().Items(c.viewer())
		if err != nil {
			c.failed(ctx, "notification.list", err)
			return
		}
		c.send(ctx, NotificationList{Type: "notification.list", Ws: m.Ws, Items: view.InboxItems(items), Unread: inbox.Unread(items)})

	case "notification.markRead":
		var m NotificationMarkReadCmd
		if err := json.Unmarshal(data, &m); err != nil || (!m.All && len(m.IDs) == 0) {
			c.badRequest(ctx, "bad notification.markRead")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		var err error
		if m.All {
			err = ws.Inbox().MarkAllRead()
		} else {
			err = ws.Inbox().MarkRead(m.IDs...)
		}
		if err != nil {
			c.failed(ctx, "notification.markRead", err)
		}

	default:
		c.badRequest(ctx, "unknown action: "+cmd)
	}
}

// viewer is this connection as the inbox shows things to it.
func (c *conn) viewer() inbox.Viewer { return inbox.Viewer{Enrol: c.can.enrol} }

// The names the daemon registers a workspace's inbox sources under, the prefix of their items' ids.
const (
	inboxWaiting   = "waiting"
	inboxPairing   = "pairing"
	inboxApprovals = "approval"
	inboxWork      = "work"
	inboxRemind    = "remind"
	inboxNotify    = "notify"
	inboxRuns      = "run"
)

// inboxed is what composing a workspace's inbox reads.
type inboxed interface {
	Name() string
	Inbox() *inbox.Box
	InboxLog() *inbox.Log
	Chats() *workspace.Chats
	Work() *work.Store
}

// composeInbox registers what a workspace's inbox is made of: the asks of this workspace that wait
// for an answer (the daemon's broker), the devices asking to join (the daemon's registry, shown only
// to who may enrol), the approvals that ended and the notices sent (the workspace's log), the work
// items that wait on the owner (a parked draft is one, and never waits in the broker as well) and
// those whose time came, and its agents' finished runs. Once per workspace, when it opens.
func composeInbox(ws inboxed, broker *hitl.Broker, devices *auth.Store) {
	box, kept := ws.Inbox(), ws.InboxLog()
	box.Add(inboxWaiting, view.WaitingApprovals(broker, ws.Name()))
	box.Add(inboxPairing, view.Pairings(devices))
	box.Add(inboxApprovals, view.EndedApprovals(kept))
	box.Add(inboxWork, view.WaitingWork(ws.Work()))
	box.Add(inboxRemind, view.PoppedWork(ws.Work()))
	box.Add(inboxNotify, view.Notices(kept, tools.NotifyKind))
	box.Add(inboxRuns, view.AgentRuns(ws.Chats().Agent()))
}

// Notification is a proactive message delivered to an AWAKE device over its live connection — a
// work item whose time came, or a notify tool call. It is the in-app half of a delivery whose other
// half is an out-of-band push: the push is suppressed or easy to miss while the app is in the
// foreground, so without this the most likely case (phone in hand) would deliver nothing. A device may therefore see both; showing the
// in-app one and letting the OS drop the duplicate is the intended behaviour.
//
// Kind is "remind" (an item popped), "work" (a draft parked for the owner) or "notify". ItemID is the item a remind is about, what a tap
// opens; ChatID, when set, the chat or agent run it came from.
type Notification struct {
	Type    string `json:"type" tstype:"'notification'"`
	Ws      string `json:"ws"`
	Kind    string `json:"kind" tstype:"'remind' | 'notify' | 'work'"`
	ItemID  string `json:"itemId,omitempty"`
	ChatID  string `json:"chatId,omitempty"`
	Title   string `json:"title,omitempty"`
	Message string `json:"message"`
}

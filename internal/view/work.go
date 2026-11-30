package view

import (
	"cmp"
	"encoding/json"
	"github.com/efuturetoday/nocturn/internal/mail"
	"time"

	"github.com/efuturetoday/nocturn/internal/inbox"
	"github.com/efuturetoday/nocturn/internal/work"
)

// Work items as a surface shows them: the items, the collections they live in, and the types that
// say how each is laid out, so the app renders any type from its layout with no code of its own per
// type.

// WorkStatus is where an item with a workflow stands; absent for one without.
type WorkStatus string

const (
	WorkOpen       WorkStatus = "open"
	WorkInProgress WorkStatus = "in-progress"
	WorkWaiting    WorkStatus = "waiting"
	WorkDone       WorkStatus = "done"
	WorkDropped    WorkStatus = "dropped"
)

// WorkItem is one work item.
type WorkItem struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Type is a WorkType's name; Data its content, as the type's schema says.
	Type string          `json:"type"`
	Data json.RawMessage `json:"data,omitempty" tstype:"{ [key: string]: unknown }"`
	// Collection is the id of the collection it lives in; absent for none.
	Collection string     `json:"collection,omitempty"`
	Body       string     `json:"body,omitempty"`
	Status     WorkStatus `json:"status,omitempty"`
	// Assignee is "owner" or "agent:<name>", with a status.
	Assignee string `json:"assignee,omitempty"`
	// By is who made it: "owner", "chat:<id>", "agent:<name>".
	By string `json:"by,omitempty"`
	// Link is the conversation it came from; Chat the conversation about it (its mini-chat).
	Link        *WorkLink        `json:"link,omitempty"`
	Chat        *WorkLink        `json:"chat,omitempty"`
	Attachments []WorkAttachment `json:"attachments"`
	// RemindAt is when it pops; Popped says it has and is still to be dealt with, Unread that the
	// owner has not read it since.
	RemindAt time.Time `json:"remindAt,omitzero"`
	Popped   bool      `json:"popped,omitempty"`
	Unread   bool      `json:"unread,omitempty"`
	Place    string    `json:"place,omitempty"`
	// Expires is when a parked draft nobody answered is dropped.
	Expires time.Time `json:"expires,omitzero"`
	// Call is a draft's parked call.
	Call       *WorkCall    `json:"call,omitempty"`
	Replaces   string       `json:"replaces,omitempty"`
	ReplacedBy string       `json:"replacedBy,omitempty"`
	Created    time.Time    `json:"created"`
	Updated    time.Time    `json:"updated"`
	History    []WorkChange `json:"history"`
}

// WorkLink is a conversation: a chat, or an agent run (Run), and how many of its messages the item's
// excerpt reaches (Upto, 0 = not known).
type WorkLink struct {
	ID   string `json:"id"`
	Run  bool   `json:"run,omitempty"`
	Upto int    `json:"upto,omitempty"`
}

// WorkAttachment is a file an item holds, fetched like a chat's (GET /attachments/{ws}/{ref}).
type WorkAttachment struct {
	Ref        string `json:"ref"`
	MIME       string `json:"mime"`
	Name       string `json:"name,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
}

// WorkAnswer is how the owner answers a draft.
type WorkAnswer string

const (
	WorkApprove       WorkAnswer = "approve"
	WorkApproveEdited WorkAnswer = "approveEdited"
	WorkSendBack      WorkAnswer = "sendBack"
	WorkReject        WorkAnswer = "reject"
)

// WorkCall is a draft's parked call. Tool, Kind and Target are the gate's and the device words them;
// Args is what the model wrote (a JSON object), shown as data in an editor built from Schema, the
// tool's input schema.
type WorkCall struct {
	Tool   string          `json:"tool"`
	Args   string          `json:"args"`
	Kind   string          `json:"kind"`
	Target string          `json:"target,omitempty"`
	Holder string          `json:"holder"`
	Run    string          `json:"run"`
	Schema json.RawMessage `json:"schema,omitempty" tstype:"{ [key: string]: unknown }"`
	// Answer is how the owner answered; absent while it waits.
	Answer WorkAnswer `json:"answer,omitempty"`
	Edited bool       `json:"edited,omitempty"`
	Result string     `json:"result,omitempty"`
	Err    string     `json:"err,omitempty"`
}

// CallFile is one file a draft's call would send (a property of format "attachment"), as the owner
// is shown it before approving: the name it goes out under, its type by its bytes, its size, the ref
// of a kept picture to show it by, or why it cannot go.
type CallFile struct {
	Name    string `json:"name"`
	MIME    string `json:"mime,omitempty"`
	Size    int64  `json:"size"`
	Preview string `json:"preview,omitempty"`
	Problem string `json:"problem,omitempty"`
}

// CallFilesOf is the files of a call as the mailbox described them.
func CallFilesOf(ds []mail.Described) []CallFile {
	out := make([]CallFile, 0, len(ds))
	for _, d := range ds {
		out = append(out, CallFile{Name: d.Name, MIME: d.MIME, Size: d.Size, Preview: d.Preview, Problem: d.Problem})
	}
	return out
}

// WorkChange is one line of an item's history.
type WorkChange struct {
	At     time.Time  `json:"at"`
	Status WorkStatus `json:"status,omitempty"`
	By     string     `json:"by,omitempty"`
	Note   string     `json:"note,omitempty"`
}

// WorkCollection is a named box of items, with how many it holds that are not done or dropped.
type WorkCollection struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
	View string `json:"view" tstype:"'list' | 'cards'"`
	Open int    `json:"open"`
}

// WorkType is a kind of item: the schema of its data and its layout.
type WorkType struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	// Short is the type in a word, for a list's kind column.
	Short    string `json:"short"`
	Workflow bool   `json:"workflow,omitempty"`
	Card     bool   `json:"card,omitempty"`
	// Parked says an item of the type is a parked call: made by the gate alone, answered, never edited
	// or moved. Waits says one made for the owner waits on them.
	Parked bool            `json:"parked,omitempty"`
	Waits  bool            `json:"waits,omitempty"`
	Schema json.RawMessage `json:"schema,omitempty" tstype:"{ [key: string]: unknown }"`
	Layout []WorkBlock     `json:"layout"`
}

// WorkBlock is one block of a layout. Block names its kind, one of the daemon's registry
// (work.BlockKinds) and of the app's (WORK_BLOCKS); a kind the app does not know draws nothing. Path
// is a JSON pointer into the item's data; absent, the block shows the item's own field (the body, the
// attachments). A checklist's entries are {text, done}.
type WorkBlock struct {
	Block   string            `json:"block"`
	Path    string            `json:"path,omitempty"`
	Label   string            `json:"label,omitempty"`
	Facts   []WorkFact        `json:"facts,omitempty"`
	Actions []WorkBlockAction `json:"actions,omitempty"`
}

// WorkFact is one fact of a facts block.
type WorkFact struct {
	Label string `json:"label"`
	Path  string `json:"path"`
}

// WorkBlockAction is an action a block offers: addTo puts a checklist's ticked entries into the
// collection named, made when there is none (work.action).
type WorkBlockAction struct {
	Action     string `json:"action" tstype:"'addTo'"`
	Collection string `json:"collection"`
	Label      string `json:"label"`
}

// WorkItemOf is it as a surface shows it.
func WorkItemOf(it work.Item) WorkItem {
	v := WorkItem{
		ID: it.ID, Title: it.Title, Type: it.Type, Data: it.Data, Collection: it.Collection, Body: it.Body,
		Status: WorkStatus(it.Status), Assignee: it.Assignee, By: it.By, Link: linkOf(it.Link), Chat: linkOf(it.Chat),
		Attachments: items(it.Attachments, func(a work.Attachment) WorkAttachment {
			return WorkAttachment{Ref: a.Ref, MIME: a.MIME, Name: a.Name, DurationMs: a.DurationMs}
		}),
		RemindAt: it.When(), Popped: it.Popped(), Unread: it.Unread(), Place: it.Place,
		Replaces: it.Replaces, ReplacedBy: it.ReplacedBy, Created: it.Created, Updated: it.Updated,
		History: items(it.History, func(c work.Change) WorkChange {
			return WorkChange{At: c.At, Status: WorkStatus(c.Status), By: c.By, Note: c.Note}
		}),
	}
	if c := it.Call; c != nil {
		v.Expires = c.Expires
		v.Call = &WorkCall{
			Tool: c.Tool, Args: c.Args, Kind: c.Kind, Target: c.Target, Holder: c.Holder, Run: c.Run, Schema: c.Schema,
			Answer: WorkAnswer(c.Answer), Edited: c.Edited, Result: c.Result, Err: c.Err,
		}
	}
	return v
}

func linkOf(l *work.Link) *WorkLink {
	if l == nil {
		return nil
	}
	return &WorkLink{ID: l.ID, Run: l.Run, Upto: l.Upto}
}

// WorkItems is every item of the store, newest first.
func WorkItems(s *work.Store) []WorkItem { return items(s.List(), WorkItemOf) }

// WorkCollections is the store's collections by name, each with how many open items it holds.
func WorkCollections(s *work.Store) []WorkCollection {
	open := map[string]int{}
	for _, it := range s.List() {
		if it.Collection != "" && !it.Status.Closed() {
			open[it.Collection]++
		}
	}
	return items(s.Collections(), func(c work.Collection) WorkCollection {
		return WorkCollection{ID: c.ID, Name: c.Name, Type: cmp.Or(c.Type, work.DefaultType), View: string(c.View), Open: open[c.ID]}
	})
}

// WorkTypes is the registry's types.
func WorkTypes(t work.Types) []WorkType {
	return items(t.List(), func(ty work.Type) WorkType {
		return WorkType{
			Name: ty.Name, Label: ty.Label, Short: ty.Short, Workflow: ty.Workflow, Card: ty.Card, Parked: ty.Parked, Waits: ty.Waits,
			Schema: work.SchemaJSON(ty.Schema),
			Layout: items(ty.Layout, func(b work.Block) WorkBlock {
				return WorkBlock{
					Block: b.Block, Path: b.Path, Label: b.Label,
					Facts: list(b.Facts, func(f work.Fact) WorkFact { return WorkFact{Label: f.Label, Path: f.Path} }),
					Actions: list(b.Actions, func(a work.BlockAction) WorkBlockAction {
						return WorkBlockAction{Action: a.Action, Collection: a.Collection, Label: a.Label}
					}),
				}
			}),
		}
	})
}

// The kinds the work sources show in the inbox.
const (
	kindWork   = "work"
	kindRemind = "remind"
)

// WorkDetail is a work item in the inbox: which, and what it is.
//
//tygo:emit export interface InboxDetails { work: WorkDetail; remind: WorkDetail }
type WorkDetail struct {
	ItemID string `json:"itemId"`
	Type   string `json:"type"`
	// Tool is a draft's parked tool, Target what the gate asked about.
	Tool   string `json:"tool,omitempty"`
	Target string `json:"target,omitempty"`
}

func workDetail(it work.Item) WorkDetail {
	d := WorkDetail{ItemID: it.ID, Type: it.Type}
	if it.Call != nil {
		d.Tool, d.Target = it.Call.Tool, it.Call.Target
	}
	return d
}

// WaitingWork is the items that wait on the owner — a draft to review, a question to answer — on top
// of the inbox until they are answered, never read. A parked approval is such a draft and nothing
// else: it never waits in the broker, so the approvals source does not show it again.
func WaitingWork(s *work.Store) inbox.Source { return waitingWork{s} }

type waitingWork struct{ s *work.Store }

func (w waitingWork) Items(inbox.Viewer) ([]inbox.Item, error) {
	var out []inbox.Item
	for _, it := range w.s.List() {
		if !it.WaitsOnOwner() {
			continue
		}
		out = append(out, inbox.Item{
			ID: it.ID, Kind: kindWork, At: it.Created, Waiting: true, Title: it.Title, Message: it.Body,
			ChatID: chatOf(it), Detail: workDetail(it),
		})
	}
	return out, nil
}

// PoppedWork is the items whose time came and that are still to be dealt with, read when the owner
// read them: the reminders. One waiting on the owner is WaitingWork's, not shown twice.
func PoppedWork(s *work.Store) inbox.Source { return poppedWork{s} }

type poppedWork struct{ s *work.Store }

func (p poppedWork) Items(inbox.Viewer) ([]inbox.Item, error) {
	var out []inbox.Item
	for _, it := range p.s.List() {
		if !it.Popped() || it.WaitsOnOwner() {
			continue
		}
		out = append(out, inbox.Item{
			ID: it.ID, Kind: kindRemind, At: it.PoppedAt(), Read: !it.Unread(), Title: it.Title, Message: it.Body,
			ChatID: chatOf(it), Detail: workDetail(it),
		})
	}
	return out, nil
}

func (p poppedWork) MarkRead(ids ...string) (int, error) { return p.s.MarkRead(ids...) }

// chatOf is the conversation an item opens: its own, or the one it came from.
func chatOf(it work.Item) string {
	switch {
	case it.Chat != nil:
		return it.Chat.ID
	case it.Link != nil:
		return it.Link.ID
	}
	return ""
}

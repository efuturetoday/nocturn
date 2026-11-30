package serve

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/attachment"
	"github.com/efuturetoday/nocturn/internal/mail"
	"github.com/efuturetoday/nocturn/internal/view"
	"github.com/efuturetoday/nocturn/internal/work"
)

// Work items over the wire: the owner lists, makes and changes items and collections, answers a
// draft (the one way a parked call runs), talks about an item in its mini-chat, runs a block's
// action, and reads an item's revisions and puts one back. Every change is broadcast as work.changed, and a device re-lists. All of it takes chat, as
// every surface does; an appliance never gets here. Answering a draft takes approve as well, every
// answer and a mini-chat message that sends one back alike (errMayNotAnswer).

// ── client → server (cmd) ────────────────────────────────────────────────────

// WorkListCmd requests a workspace's items, collections and types.
type WorkListCmd struct {
	Cmd string `json:"cmd" tstype:"'work.list'"`
	Ws  string `json:"ws"`
}

// WorkGetCmd requests one item.
type WorkGetCmd struct {
	Cmd string `json:"cmd" tstype:"'work.get'"`
	Ws  string `json:"ws"`
	ID  string `json:"id"`
}

// WorkAttach is a file the owner uploaded (POST /attachments/{ws}) to put on an item; its type is read
// from its bytes.
type WorkAttach struct {
	Ref        string `json:"ref"`
	Name       string `json:"name,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
}

// WorkCreateCmd makes an item the owner wrote. Type "" is the collection's type, or task; a type with
// a workflow starts open, a question waiting. RemindAt is RFC3339.
type WorkCreateCmd struct {
	Cmd         string          `json:"cmd" tstype:"'work.create'"`
	Ws          string          `json:"ws"`
	Title       string          `json:"title"`
	Type        string          `json:"type,omitempty"`
	Collection  string          `json:"collection,omitempty"`
	Body        string          `json:"body,omitempty"`
	Data        json.RawMessage `json:"data,omitempty" tstype:"{ [key: string]: unknown }"`
	RemindAt    string          `json:"remindAt,omitempty"`
	Place       string          `json:"place,omitempty"`
	Assignee    string          `json:"assignee,omitempty"`
	Attachments []WorkAttach    `json:"attachments,omitempty"`
}

// WorkUpdateCmd changes an item: each field sent replaces the item's ("" Collection takes it out of
// its collection, "" RemindAt takes its time away), Attachments the whole list. MarkRead marks a popped
// item read. A draft's call is answered with work.answer, never changed here.
type WorkUpdateCmd struct {
	Cmd         string           `json:"cmd" tstype:"'work.update'"`
	Ws          string           `json:"ws"`
	ID          string           `json:"id"`
	Title       *string          `json:"title,omitempty"`
	Body        *string          `json:"body,omitempty"`
	Data        json.RawMessage  `json:"data,omitempty" tstype:"{ [key: string]: unknown }"`
	Status      *view.WorkStatus `json:"status,omitempty"`
	Collection  *string          `json:"collection,omitempty"`
	RemindAt    *string          `json:"remindAt,omitempty"`
	Place       *string          `json:"place,omitempty"`
	Assignee    *string          `json:"assignee,omitempty"`
	Attachments []WorkAttach     `json:"attachments,omitempty"`
	MarkRead    bool             `json:"markRead,omitempty"`
}

// WorkAnswerCmd answers a draft: approve runs the call as drafted, approveEdited with Args (a JSON
// object; its targets are checked again), sendBack resumes the run with Instruction for a new draft,
// reject with an optional Reason.
type WorkAnswerCmd struct {
	Cmd         string          `json:"cmd" tstype:"'work.answer'"`
	Ws          string          `json:"ws"`
	ID          string          `json:"id"`
	Action      view.WorkAnswer `json:"action"`
	Args        string          `json:"args,omitempty"`
	Instruction string          `json:"instruction,omitempty"`
	Reason      string          `json:"reason,omitempty"`
}

// WorkSayCmd is a message in an item's mini-chat. To a waiting draft it is a send-back with the text
// as the instruction; to any other item it goes to the item's conversation, which is made on the
// first message (the assigned agent's run, or a chat of the owner's with the item as its context).
// Images and Audio are as chat.submit's.
type WorkSayCmd struct {
	Cmd    string     `json:"cmd" tstype:"'work.say'"`
	Ws     string     `json:"ws"`
	ID     string     `json:"id"`
	Text   string     `json:"text"`
	Images []string   `json:"images,omitempty"`
	Audio  *VoiceNote `json:"audio,omitempty"`
}

// WorkActionCmd runs the action of block Block of the item's layout (addTo: the checklist's ticked
// entries become items of its collection).
type WorkActionCmd struct {
	Cmd    string `json:"cmd" tstype:"'work.action'"`
	Ws     string `json:"ws"`
	ID     string `json:"id"`
	Block  int    `json:"block"`
	Action string `json:"action" tstype:"'addTo'"`
}

// WorkFileRef is a file a draft's call names, as its editor holds it (a property of format
// "attachment"): a workspace path, or the ref of a kept file, with the name it goes out under.
type WorkFileRef struct {
	Path string `json:"path,omitempty"`
	Ref  string `json:"ref,omitempty"`
	Name string `json:"name,omitempty"`
}

// WorkFilesCmd asks what the files a waiting draft's call names would be when sent (Files: as the
// owner's editor holds them now). Answered with work.files; takes approve, as answering does.
type WorkFilesCmd struct {
	Cmd   string        `json:"cmd" tstype:"'work.files'"`
	Ws    string        `json:"ws"`
	ID    string        `json:"id"`
	Files []WorkFileRef `json:"files"`
}

// WorkRevisionsCmd requests an item's revisions.
type WorkRevisionsCmd struct {
	Cmd string `json:"cmd" tstype:"'work.revisions'"`
	Ws  string `json:"ws"`
	ID  string `json:"id"`
}

// WorkRestoreCmd puts revision Rev of an item back: its content becomes the newest revision. Answered
// with the item (work.item).
type WorkRestoreCmd struct {
	Cmd string `json:"cmd" tstype:"'work.restore'"`
	Ws  string `json:"ws"`
	ID  string `json:"id"`
	Rev int    `json:"rev"`
}

// WorkCollectionCreateCmd makes a collection.
type WorkCollectionCreateCmd struct {
	Cmd  string `json:"cmd" tstype:"'work.collectionCreate'"`
	Ws   string `json:"ws"`
	Name string `json:"name"`
	Type string `json:"type,omitempty"`
	View string `json:"view,omitempty" tstype:"'list' | 'cards'"`
}

// WorkCollectionUpdateCmd renames a collection or changes its view.
type WorkCollectionUpdateCmd struct {
	Cmd  string `json:"cmd" tstype:"'work.collectionUpdate'"`
	Ws   string `json:"ws"`
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	View string `json:"view,omitempty" tstype:"'list' | 'cards'"`
}

// WorkCollectionDeleteCmd removes a collection; its items stay, in none.
type WorkCollectionDeleteCmd struct {
	Cmd string `json:"cmd" tstype:"'work.collectionDelete'"`
	Ws  string `json:"ws"`
	ID  string `json:"id"`
}

// ── server → client (type) ───────────────────────────────────────────────────

// WorkList is a workspace's items (newest first), collections (by name) and types, and the type an
// item made without one gets.
type WorkList struct {
	Type        string                `json:"type" tstype:"'work.list'"`
	Ws          string                `json:"ws"`
	Items       []view.WorkItem       `json:"items"`
	Collections []view.WorkCollection `json:"collections"`
	Types       []view.WorkType       `json:"types"`
	DefaultType string                `json:"defaultType"`
}

// WorkGot is one item: the answer to work.get, and to every command that changed one.
type WorkGot struct {
	Type string        `json:"type" tstype:"'work.item'"`
	Ws   string        `json:"ws"`
	Item view.WorkItem `json:"item"`
}

// WorkActed answers work.action: the items it made, in the collection Collection.
type WorkActed struct {
	Type       string          `json:"type" tstype:"'work.acted'"`
	Ws         string          `json:"ws"`
	ID         string          `json:"id"`
	Collection string          `json:"collection,omitempty"`
	Made       []view.WorkItem `json:"made"`
}

// WorkRevisions answers work.revisions: item ID's revisions, newest first.
type WorkRevisions struct {
	Type      string              `json:"type" tstype:"'work.revisions'"`
	Ws        string              `json:"ws"`
	ID        string              `json:"id"`
	Revisions []view.WorkRevision `json:"revisions"`
}

// WorkFiles answers work.files: per file named, in order, what it would be when sent.
type WorkFiles struct {
	Type  string          `json:"type" tstype:"'work.files'"`
	Ws    string          `json:"ws"`
	ID    string          `json:"id"`
	Files []view.CallFile `json:"files"`
}

// WorkChanged is broadcast when a workspace's items or collections changed; a device re-lists.
type WorkChanged struct {
	Type string `json:"type" tstype:"'work.changed'"`
	Ws   string `json:"ws"`
}

// workCmd dispatches a work.* action.
func (c *conn) workCmd(ctx context.Context, cmd string, data []byte) {
	var head struct {
		Ws string `json:"ws"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		c.badRequest(ctx, "bad "+cmd)
		return
	}
	ws, ok := c.workspace(ctx, head.Ws)
	if !ok {
		return
	}
	store := ws.Work()
	refuse := func(err error) { c.send(ctx, newError(cmd+": "+err.Error())) }
	got := func(it work.Item, err error) {
		if err != nil {
			refuse(err)
			return
		}
		c.send(ctx, WorkGot{Type: "work.item", Ws: head.Ws, Item: view.WorkItemOf(it)})
	}

	switch cmd {
	case "work.list":
		c.send(ctx, workList(head.Ws, store))

	case "work.get":
		var m WorkGetCmd
		if json.Unmarshal(data, &m) != nil {
			c.badRequest(ctx, "bad work.get")
			return
		}
		it, ok := store.Get(m.ID)
		if !ok {
			refuse(work.ErrNotFound)
			return
		}
		got(it, nil)

	case "work.create":
		var m WorkCreateCmd
		if json.Unmarshal(data, &m) != nil {
			c.badRequest(ctx, "bad work.create")
			return
		}
		got(c.workCreate(ws, m))

	case "work.update":
		var m WorkUpdateCmd
		if json.Unmarshal(data, &m) != nil {
			c.badRequest(ctx, "bad work.update")
			return
		}
		got(c.workUpdate(ws, m))

	case "work.answer":
		var m WorkAnswerCmd
		if json.Unmarshal(data, &m) != nil || !work.Action(m.Action).Valid() {
			c.badRequest(ctx, "bad work.answer")
			return
		}
		if !c.can.approve {
			c.badRequest(ctx, errMayNotAnswer)
			return
		}
		got(ws.AnswerWork(ctx, m.ID, work.Answer{Action: work.Action(m.Action), Args: m.Args, Instruction: m.Instruction, Reason: m.Reason}))

	case "work.files":
		var m WorkFilesCmd
		if json.Unmarshal(data, &m) != nil {
			c.badRequest(ctx, "bad work.files")
			return
		}
		if !c.can.approve {
			c.badRequest(ctx, errMayNotAnswer)
			return
		}
		list := make([]mail.Attachment, 0, len(m.Files))
		for _, f := range m.Files {
			list = append(list, mail.Attachment{Path: f.Path, Ref: f.Ref, Name: f.Name})
		}
		ds, err := ws.DescribeAttachments(m.ID, list)
		if err != nil {
			refuse(err)
			return
		}
		c.send(ctx, WorkFiles{Type: "work.files", Ws: head.Ws, ID: m.ID, Files: view.CallFilesOf(ds)})

	case "work.say":
		var m WorkSayCmd
		if json.Unmarshal(data, &m) != nil {
			c.badRequest(ctx, "bad work.say")
			return
		}
		// To a waiting draft the message is a send-back, an answer like work.answer's.
		if it, ok := store.Get(m.ID); ok && it.AwaitsAnswer() && !c.can.approve {
			c.badRequest(ctx, errMayNotAnswer)
			return
		}
		in, err := c.sayInput(ctx, ws, m)
		if err != nil {
			refuse(err)
			return
		}
		got(ws.SayWork(ctx, m.ID, in))

	case "work.action":
		var m WorkActionCmd
		if json.Unmarshal(data, &m) != nil || m.Action != work.ActionAddTo {
			c.badRequest(ctx, "bad work.action")
			return
		}
		made, err := store.AddTo(m.ID, m.Block, work.Owner)
		if err != nil {
			refuse(err)
			return
		}
		acted := WorkActed{Type: "work.acted", Ws: head.Ws, ID: m.ID, Made: []view.WorkItem{}}
		for _, it := range made {
			acted.Collection = it.Collection
			acted.Made = append(acted.Made, view.WorkItemOf(it))
		}
		c.send(ctx, acted)

	case "work.revisions":
		var m WorkRevisionsCmd
		if json.Unmarshal(data, &m) != nil {
			c.badRequest(ctx, "bad work.revisions")
			return
		}
		revs, err := view.WorkRevisionsOf(store, m.ID)
		if err != nil {
			refuse(err)
			return
		}
		c.send(ctx, WorkRevisions{Type: "work.revisions", Ws: head.Ws, ID: m.ID, Revisions: revs})

	case "work.restore":
		var m WorkRestoreCmd
		if json.Unmarshal(data, &m) != nil || m.Rev <= 0 {
			c.badRequest(ctx, "bad work.restore")
			return
		}
		got(store.Restore(m.ID, m.Rev, work.Owner))

	case "work.collectionCreate":
		var m WorkCollectionCreateCmd
		if json.Unmarshal(data, &m) != nil {
			c.badRequest(ctx, "bad work.collectionCreate")
			return
		}
		if _, err := store.CreateCollection(work.Collection{Name: m.Name, Type: m.Type, View: work.View(m.View), By: work.Owner}); err != nil {
			refuse(err)
			return
		}
		c.send(ctx, workList(head.Ws, store))

	case "work.collectionUpdate":
		var m WorkCollectionUpdateCmd
		if json.Unmarshal(data, &m) != nil {
			c.badRequest(ctx, "bad work.collectionUpdate")
			return
		}
		if _, err := store.UpdateCollection(m.ID, m.Name, work.View(m.View)); err != nil {
			refuse(err)
			return
		}
		c.send(ctx, workList(head.Ws, store))

	case "work.collectionDelete":
		var m WorkCollectionDeleteCmd
		if json.Unmarshal(data, &m) != nil {
			c.badRequest(ctx, "bad work.collectionDelete")
			return
		}
		if err := store.DeleteCollection(m.ID); err != nil {
			refuse(err)
			return
		}
		c.send(ctx, workList(head.Ws, store))

	default:
		c.badRequest(ctx, "unknown action: "+cmd)
	}
}

// errMayNotAnswer refuses an answer to a draft from a device that may not approve. Every answer
// takes approve, not only the two that run the call: a draft is an out-of-band approval, answered
// once by whoever answers first, so a device that could reject or send one back would end the ask
// the owner's phone exists to decide (capabilitiesOf), as the broker is never handed to it either.
const errMayNotAnswer = "this device may not answer drafts"

// workList is the whole of a workspace's work for the wire.
func workList(ws string, s *work.Store) WorkList {
	return WorkList{Type: "work.list", Ws: ws, Items: view.WorkItems(s), Collections: view.WorkCollections(s), Types: view.WorkTypes(s.Types()), DefaultType: work.DefaultType}
}

// workAttachments reads the files the owner put on an item: each kept in this workspace, its type
// read from its bytes, never from the device.
func workAttachments(ws space, in []WorkAttach) ([]work.Attachment, error) {
	if len(in) == 0 {
		return nil, nil
	}
	store := ws.Attachments()
	if store == nil {
		return nil, errNoAttachments
	}
	out := make([]work.Attachment, 0, len(in))
	for _, a := range in {
		mime, err := store.Kind(a.Ref)
		if err != nil {
			return nil, err
		}
		att := work.Attachment{Ref: a.Ref, MIME: mime, Name: a.Name}
		if attachment.IsAudio(mime) {
			att.DurationMs = max(a.DurationMs, 0)
		}
		out = append(out, att)
	}
	return out, nil
}

// remindAt reads a time the app sent: RFC3339, "" for none.
func remindAt(s string) (time.Time, error) {
	if strings.TrimSpace(s) == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339, s)
}

func (c *conn) workCreate(ws space, m WorkCreateCmd) (work.Item, error) {
	store := ws.Work()
	atts, err := workAttachments(ws, m.Attachments)
	if err != nil {
		return work.Item{}, err
	}
	at, err := remindAt(m.RemindAt)
	if err != nil {
		return work.Item{}, err
	}
	typ := m.Type
	if typ == "" {
		if col, ok := store.Collection(m.Collection); ok {
			typ = col.Type
		}
	}
	if typ == "" {
		typ = work.DefaultType
	}
	ty, ok := store.Types().Type(typ)
	if !ok {
		return work.Item{}, errors.New("no type " + typ)
	}
	if ty.Parked {
		return work.Item{}, errors.New("a " + typ + " is parked by the gate, never made by hand")
	}
	it := work.Item{
		Title: strings.TrimSpace(m.Title), Type: typ, Collection: m.Collection, Body: m.Body,
		Place: strings.TrimSpace(m.Place), By: work.Owner, Attachments: atts,
	}
	it.SetWhen(at)
	if len(m.Data) > 0 && string(m.Data) != "null" {
		it.Data = m.Data
	}
	if ty.Workflow {
		it.Assignee, it.Status = cmp.Or(m.Assignee, work.Owner), work.StatusOpen
	}
	return store.Create(it)
}

func (c *conn) workUpdate(ws space, m WorkUpdateCmd) (work.Item, error) {
	store := ws.Work()
	if m.MarkRead {
		if _, err := store.MarkRead(m.ID); err != nil {
			return work.Item{}, err
		}
	}
	var atts []work.Attachment
	if m.Attachments != nil {
		var err error
		if atts, err = workAttachments(ws, m.Attachments); err != nil {
			return work.Item{}, err
		}
	}
	var at *time.Time
	if m.RemindAt != nil {
		t, err := remindAt(*m.RemindAt)
		if err != nil {
			return work.Item{}, err
		}
		at = &t
	}
	return store.Update(m.ID, work.Owner, func(it *work.Item) error {
		if it.Call != nil && (m.Data != nil || m.Status != nil || m.Assignee != nil) {
			return errors.New("a parked call is answered with work.answer")
		}
		if m.Title != nil && strings.TrimSpace(*m.Title) != "" {
			it.Title = strings.TrimSpace(*m.Title)
		}
		if m.Body != nil {
			it.Body = *m.Body
		}
		if len(m.Data) > 0 {
			it.Data = m.Data
		}
		if m.Status != nil {
			it.Status = work.Status(*m.Status)
		}
		if m.Collection != nil {
			it.Collection = *m.Collection
		}
		if at != nil {
			it.SetWhen(*at)
		}
		if m.Place != nil {
			it.Place = strings.TrimSpace(*m.Place)
		}
		if m.Assignee != nil {
			it.Assignee = *m.Assignee
		}
		if m.Attachments != nil {
			it.Attachments = atts
		}
		return nil
	})
}

// sayInput is a mini-chat message as a turn's input: its images and its voice note as chat.submit
// reads them.
func (c *conn) sayInput(ctx context.Context, ws space, m WorkSayCmd) (agentkit.Input, error) {
	images, err := c.images(ws, m.Images)
	if err != nil {
		return agentkit.Input{}, err
	}
	text, audio, err := c.voiceNote(ctx, ws, ChatSubmit{Ws: m.Ws, Text: m.Text, Audio: m.Audio}, "")
	if err != nil {
		return agentkit.Input{}, err
	}
	if strings.TrimSpace(text) == "" && audio == nil && len(images) == 0 {
		return agentkit.Input{}, errors.New("nothing to say")
	}
	return agentkit.Input{Text: text, Images: images, Audio: audio}, nil
}

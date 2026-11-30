// Package work is a workspace's work items: the durable waystation for what is still to do and what is
// kept — a task, a question for the owner, a draft of a call an agent wants to make and the owner
// reviews first, a reminder (any item with a time), a note, a recipe. An item is typed content (a
// type of the registry, Types, and its data, valid against the type's schema) and an optional
// workflow (a status, an assignee, a time, a parked call). Items may live in a collection ("Recipes",
// "Shopping list"). Everything is in one versioned file beside inbox.json, written atomically; a
// timer per item pops it at its time and drops a parked draft nobody answered.
//
// The package keeps items, collections, the built-in types and the model's tools over them. What an
// answer to a draft does — running the parked call and resuming the run that drafted it — is the
// workspace's: it owns the permission tree and the runs.
package work

import (
	"encoding/json"
	"strings"
	"time"
)

// Status is where an item with a workflow stands; "" is an item without one (a note, a recipe).
type Status string

const (
	// StatusOpen is to be done.
	StatusOpen Status = "open"
	// StatusInProgress is being done (an answered draft whose call is running).
	StatusInProgress Status = "in-progress"
	// StatusWaiting waits on the owner.
	StatusWaiting Status = "waiting"
	// StatusDone is finished.
	StatusDone Status = "done"
	// StatusDropped is not going to be done: refused, sent back, expired or given up.
	StatusDropped Status = "dropped"
)

// Valid reports whether s is one of the statuses.
func (s Status) Valid() bool {
	switch s {
	case StatusOpen, StatusInProgress, StatusWaiting, StatusDone, StatusDropped:
		return true
	}
	return false
}

// Closed reports whether s ends the item.
func (s Status) Closed() bool { return s == StatusDone || s == StatusDropped }

// Owner is the assignee that is the household's owner; any other is "agent:<name>".
const Owner = "owner"

// agentPrefix starts an agent's assignee, as its holder in the permission tree does.
const agentPrefix = "agent:"

// AgentOf is the agent an assignee names, and whether it names one.
func AgentOf(assignee string) (string, bool) {
	name, ok := strings.CutPrefix(assignee, agentPrefix)
	return name, ok && name != ""
}

// Item is one work item.
type Item struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Type is a type of the registry; Data its content, valid against the type's schema.
	Type string          `json:"type"`
	Data json.RawMessage `json:"data,omitempty"`
	// Collection is the id of the collection it lives in; "" for none.
	Collection string `json:"collection,omitempty"`
	// Body is markdown.
	Body string `json:"body,omitempty"`

	// The workflow: a status ("" = none) and, with one, an assignee (Owner or "agent:<name>").
	Status   Status `json:"status,omitempty"`
	Assignee string `json:"assignee,omitempty"`

	// By is the holder that made it ("chat:<id>", "agent:<name>") or Owner for the app.
	By string `json:"by,omitempty"`
	// Link is the conversation it came from.
	Link *Link `json:"link,omitempty"`
	// Chat is the conversation about the item (its mini-chat): the run a draft was parked in, or the
	// chat the owner started from the item. Nil until there is one.
	Chat *Link `json:"chat,omitempty"`
	// Attachments are kept in the workspace's attachment store, by ref.
	Attachments []Attachment `json:"attachments,omitempty"`
	// Remind is the item's time, which makes it a reminder; nil for an item without one.
	Remind *Reminder `json:"remind,omitempty"`
	// Place is where it happens, free text.
	Place string `json:"place,omitempty"`
	// Call is a draft's parked call.
	Call *Call `json:"call,omitempty"`
	// Replaces is the draft this one was written instead of (sent back); ReplacedBy the one written
	// instead of this.
	Replaces   string    `json:"replaces,omitempty"`
	ReplacedBy string    `json:"replacedBy,omitempty"`
	Created    time.Time `json:"created"`
	Updated    time.Time `json:"updated"`
	History    []Change  `json:"history,omitempty"`
}

// WaitsOnOwner reports whether the owner is to answer it: a draft or a question waiting on them.
func (it Item) WaitsOnOwner() bool { return it.Status == StatusWaiting && it.Assignee == Owner }

// AwaitsAnswer reports whether it is a draft whose parked call waits for the owner's answer: what
// work.answer answers, and what a message in its mini-chat sends back.
func (it Item) AwaitsAnswer() bool { return it.Call != nil && it.Status == StatusWaiting }

// Refs is every attachment ref the item holds.
func (it Item) Refs() []string {
	out := make([]string, 0, len(it.Attachments))
	for _, a := range it.Attachments {
		out = append(out, a.Ref)
	}
	return out
}

// Collection is a named box of items ("Recipes", "Shopping list").
type Collection struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Type is the type an item made in it gets when none is named; "" for task.
	Type string `json:"type,omitempty"`
	// View is how it is shown: "list" or "cards".
	View    View      `json:"view"`
	By      string    `json:"by,omitempty"`
	Created time.Time `json:"created"`
}

// View is how a collection is shown.
type View string

const (
	ViewList  View = "list"
	ViewCards View = "cards"
)

// Link names a conversation: a chat, or an agent run, and how many of its messages there were when
// the item was made (the excerpt the item came from ends there; 0 = not known).
type Link struct {
	ID   string `json:"id"`
	Run  bool   `json:"run,omitempty"`
	Upto int    `json:"upto,omitempty"`
}

// Attachment is a file kept in the workspace's attachment store, by ref: an image, a recording, a
// document.
type Attachment struct {
	Ref        string `json:"ref"`
	MIME       string `json:"mime"`
	Name       string `json:"name,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
}

// Call is a parked tool call: what an agent asked to do, as the gate was asked about it, and how it
// went once the owner answered.
type Call struct {
	Tool string `json:"tool"`
	// Args is the call's arguments as the model wrote them (a JSON object), or as the owner edited
	// them once answered.
	Args string `json:"args"`
	// Kind and Target are the gate's: what was asked when the call was parked.
	Kind   string `json:"kind"`
	Target string `json:"target,omitempty"`
	// Asks are every question the draft puts to the owner: the one asked when it was parked, each
	// target its arguments reach as the gate reads them, and, for a call parked again while an
	// approved draft of it ran, the questions that draft answered. Approving it answers these and
	// no other (once answered: the questions the answer covered).
	Asks []Ask `json:"asks,omitempty"`
	// Holder is the column the call is decided in ("agent:<name>"), Run the run it was parked in.
	Holder string `json:"holder"`
	Run    string `json:"run"`
	// Schema is the tool's input schema when the call was parked, for an editor.
	Schema json.RawMessage `json:"schema,omitempty"`
	// Answer is how the owner answered; empty while it waits.
	Answer Action `json:"answer,omitempty"`
	// Edited says the owner changed the arguments before it ran.
	Edited bool `json:"edited,omitempty"`
	// Result is what the call returned when it ran, Err why it did not.
	Result string `json:"result,omitempty"`
	Err    string `json:"err,omitempty"`
	// Expires is when the call is dropped if nobody answered it.
	Expires time.Time `json:"expires,omitzero"`
}

// Ask is one question of the gate about a parked call: a Kind and its target ("" for a tool
// decided by its name).
type Ask struct {
	Kind   string `json:"kind"`
	Target string `json:"target,omitempty"`
}

// Change is one step in an item's history: a status it moved to, or a note.
type Change struct {
	At     time.Time `json:"at"`
	Status Status    `json:"status,omitempty"`
	By     string    `json:"by,omitempty"`
	Note   string    `json:"note,omitempty"`
}

// Action is how the owner answers a draft.
type Action string

const (
	// Approve runs the call as it was drafted.
	Approve Action = "approve"
	// ApproveEdited runs the call with the owner's arguments.
	ApproveEdited Action = "approveEdited"
	// SendBack does not run it and asks the agent for a new draft.
	SendBack Action = "sendBack"
	// Reject does not run it.
	Reject Action = "reject"
)

// Valid reports whether a is one of the answers.
func (a Action) Valid() bool {
	switch a {
	case Approve, ApproveEdited, SendBack, Reject:
		return true
	}
	return false
}

// Answer is the owner's answer to a draft: the action, the edited arguments of ApproveEdited, the
// instruction of SendBack, the reason of Reject.
type Answer struct {
	Action      Action
	Args        string
	Instruction string
	Reason      string
}

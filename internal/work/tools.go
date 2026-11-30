package work

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/kinds"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/secret"
)

// GateKind is the gate Kind of the tools that make or change an item. Like notify it has no target: an
// item is for the household itself, and whether a holder may make one is its cell on the tool's node.
const GateKind = "work"

// Spec registers GateKind: an item only tells the owner something, so it runs free like a
// notification, attended or not, and a spoken session may set one.
var Spec = kinds.Spec{Kind: GateKind, Attended: kinds.Allow, Unattended: kinds.Allow, Voice: true}

// The kinds of notice an item sends the owner: one whose time came, a draft to review.
const (
	RemindKind = "remind"
	DraftKind  = "work"
)

// CollectionKind is the gate Kind of collection_create: a new box in the owner's work is theirs to
// agree to, so it asks, in a chat and for an accepted agent, and a spoken session may not.
const CollectionKind = "collection"

// CollectionSpec registers CollectionKind.
var CollectionSpec = kinds.Spec{Kind: CollectionKind, Attended: kinds.Ask, Unattended: kinds.Ask}

// The tools' names.
const (
	ToolCreate     = "work_create"
	ToolUpdate     = "work_update"
	ToolList       = "work_list"
	ToolRemind     = "remind"
	ToolRemindList = "remind_list"

	ToolCollectionList   = "collection_list"
	ToolCollectionCreate = "collection_create"
)

// Env is what the tools ask of the workspace, host-side: never anything the model says.
type Env struct {
	// Link is the conversation the calling turn belongs to, with its length now; nil outside one.
	Link func(ctx context.Context) *Link
	// Attach resolves refs the calling turn may attach: kept in this workspace's attachment store and
	// held by the turn's own conversation. An unknown ref is an error naming it.
	Attach func(ctx context.Context, refs []string) ([]Attachment, error)
	// Agent reports whether name is an agent the workspace declares.
	Agent func(name string) bool
	// Scanner checks what leaves for a device (title, body, place) for stored secrets; nil = none.
	Scanner *secret.Scanner
}

// Tools are the model's tools over s: work_create, work_update, work_list, work_history,
// work_restore, collection_list, collection_create, and remind and remind_list, which the catalog's
// skills name, as aliases that make and list items with a time.
func (s *Store) Tools(env Env) ([]agentkit.Tool, error) {
	t := tooling{s: s, env: env}
	specs := []struct {
		name, desc string
		fn         agentkit.ToolFunc
		schema     *agentkit.Schema
		readOnly   bool // it lists or reads and changes nothing (gate.ReadOnly)
	}{
		{ToolCreate, createDesc(s.types), t.create, createSchema(s.types), false},
		{ToolUpdate, updateDesc, t.update, updateSchema(), false},
		{ToolList, listDesc, t.list, listSchema(), true},
		{ToolHistory, historyDesc(), t.history, historySchema(), true},
		{ToolRestore, restoreDesc(), t.restore, restoreSchema(), false},
		{ToolRemind, remindDesc, t.remind, agentkit.Object(
			agentkit.Prop("when", agentkit.String(`When to remind: "in <duration>" ("in 30m", "in 2h") or a date and time ("2026-12-01T09:00", RFC3339 with an offset, or local time without one)`)),
			agentkit.Prop("message", agentkit.String("What to remind the user of, standing on its own: what, who, where")),
			agentkit.Prop("title", agentkit.String("Optional short title")),
		).Require("when", "message"), false},
		{ToolRemindList, remindListDesc, t.remindList, agentkit.Object(), true},
		{ToolCollectionList, collectionListDesc, t.collectionList, agentkit.Object(), true},
		{ToolCollectionCreate, collectionCreateDesc, t.collectionCreate, agentkit.Object(
			agentkit.Prop("name", agentkit.String(`The collection's name ("Recipes", "Shopping list")`)),
			agentkit.Prop("type", agentkit.String("The type of what goes in it (work_list's types); default task")),
		).Require("name"), false},
	}
	out := make([]agentkit.Tool, 0, len(specs))
	for _, sp := range specs {
		tool, err := agentkit.NewTool(sp.name, sp.desc, sp.fn, agentkit.WithSchema(sp.schema))
		if err != nil {
			return nil, err
		}
		if sp.readOnly {
			tool = gate.WithReadOnly(tool)
		}
		out = append(out, tool)
	}
	return out, nil
}

// createIntro is work_create's description up to its types, which createDesc adds from the registry.
const createIntro = `Create a work item: something still to do, a question for the owner, a reminder (an item with a time), or something to keep in one of the owner's collections ("put it on my list"). The owner reads it later, on its own, away from this conversation — so make it stand on its own:
- title: one line that says what it is ("Call Dr. Weber's office to move the 4 Dec appointment"), never "this" or "the thing above";
- body (markdown): who, what, where, when; the decision or the question; names, addresses, numbers, ids and links from the conversation; what was already tried or agreed;
- attachments: the refs of the images, voice notes and files from this conversation that belong to it (the referral letter, the photo of the part);
- remind_at and place when it happens at a time or a place;
- type and data for typed content: the data is checked against the type, and an error says what to fix.
The item links back to this conversation by itself; do not repeat that. Returns the item.`

// createDesc is work_create's description with the types of the registry: each that a tool may make,
// what it is for, the fields of its data, and which one is made when none is named. A new type
// reaches the model by being registered, never by editing this text.
func createDesc(types Types) string {
	var b strings.Builder
	b.WriteString(createIntro)
	b.WriteString("\n\nTypes:")
	for _, ty := range types.List() {
		if ty.Parked {
			continue
		}
		fmt.Fprintf(&b, "\n- %s: %s", ty.Name, ty.Description)
		if ty.Name == DefaultType {
			b.WriteString(" (the default)")
		}
		if ty.Schema != nil {
			fmt.Fprintf(&b, "; data %s", fieldsOf(ty.Schema))
		}
	}
	return b.String()
}

// fieldsOf is a schema's shape in a line: {a, b: [{c}], d: [..]}, required fields marked with !.
func fieldsOf(s *agentkit.Schema) string {
	switch s.Type {
	case agentkit.TypeObject:
		names := slices.Sorted(maps.Keys(s.Properties))
		parts := make([]string, 0, len(names))
		for _, n := range names {
			p := s.Properties[n]
			if slices.Contains(s.Required, n) {
				n += "!"
			}
			if p.Type == agentkit.TypeObject || p.Type == agentkit.TypeArray {
				n += ": " + fieldsOf(p)
			}
			parts = append(parts, n)
		}
		return "{" + strings.Join(parts, ", ") + "}"
	case agentkit.TypeArray:
		if s.Items != nil && (s.Items.Type == agentkit.TypeObject || s.Items.Type == agentkit.TypeArray) {
			return "[" + fieldsOf(s.Items) + "]"
		}
		return "[..]"
	}
	return string(s.Type)
}

const updateDesc = `Change a work item: its status (open, in-progress, waiting, done, dropped), title, body, data (replacing it whole, checked against its type), collection, time, place or assignee, add attachments, or note progress. Mark an item done when it is done. A parked call waiting for the owner's review is answered by the owner, not changed here. Returns the item.`

const listDesc = `List work items, newest first: by default those not done or dropped, in every collection. An agent sees the items assigned to it or made by it. With types:true it lists the item types instead, each with its fields. Returns a JSON array.`

const collectionListDesc = `List the owner's collections ("Recipes", "Shopping list"), each with its type and how many items it holds.`

const collectionCreateDesc = `Create a collection of work items, for one type of thing (work_list with types:true names them). The owner is asked first. Prefer an existing collection (collection_list).`

const remindDesc = `Remind the user at a future time: a work item with that time, which pops on their devices then. Same as work_create with remind_at; prefer work_create when there is more to say.`

const remindListDesc = `List the reminders still to come (work items with a time not yet reached), soonest first. Returns a JSON array of {id, fireAt, message, title}.`

func createSchema(types Types) *agentkit.Schema {
	return agentkit.Object(
		agentkit.Prop("title", agentkit.String("One self-contained line: what it is")),
		agentkit.Prop("body", agentkit.String("Markdown: everything relevant from the conversation — who, what, where, when, the question or decision, names, numbers, ids, links")),
		agentkit.Prop("type", agentkit.String("One of "+makeable(types)+"; default "+DefaultType+", or the collection's own type inside a collection")),
		agentkit.Prop("collection", agentkit.String("The name of the collection it goes in; none = the owner's work at large")),
		agentkit.Prop("data", described(agentkit.Object(), "The type's content, as its fields say (work_list types:true)")),
		agentkit.Prop("assignee", agentkit.String(`"owner" (default), "me" (the agent calling), or "agent:<name>"`)),
		agentkit.Prop("remind_at", agentkit.String(`When it pops: "in 2h", "2026-12-01T09:00" (local time) or RFC3339 with an offset`)),
		agentkit.Prop("place", agentkit.String("Where it happens, free text")),
		agentkit.Prop("attachments", agentkit.Array(agentkit.String("a ref"), "Refs of images, voice notes or files from this conversation that belong to the item")),
	).Require("title")
}

func updateSchema() *agentkit.Schema {
	return agentkit.Object(
		agentkit.Prop("id", agentkit.String("The item's id")),
		agentkit.Prop("status", agentkit.String("open, in-progress, waiting, done or dropped")),
		agentkit.Prop("title", agentkit.String("A new title")),
		agentkit.Prop("body", agentkit.String("A new body (markdown), replacing the old one")),
		agentkit.Prop("data", described(agentkit.Object(), "New content for the item's type, replacing the old whole")),
		agentkit.Prop("collection", agentkit.String(`The collection to move it to, by name; "none" takes it out`)),
		agentkit.Prop("assignee", agentkit.String(`"owner", "me" or "agent:<name>"`)),
		agentkit.Prop("remind_at", agentkit.String(`A new time ("in 2h", "2026-12-01T09:00", RFC3339), or "none" to take the time away`)),
		agentkit.Prop("place", agentkit.String("A new place")),
		agentkit.Prop("attachments", agentkit.Array(agentkit.String("a ref"), "Refs from this conversation to add")),
		agentkit.Prop("note", agentkit.String("A line of progress for the item's history")),
	).Require("id")
}

func listSchema() *agentkit.Schema {
	return agentkit.Object(
		agentkit.Prop("status", agentkit.String(`"open" (default: everything not done or dropped), "all", or one status`)),
		agentkit.Prop("assignee", agentkit.String(`"me", "owner" or "agent:<name>"; default everyone the caller sees`)),
		agentkit.Prop("upcoming", agentkit.Bool("Only items with a time still to come, soonest first")),
		agentkit.Prop("collection", agentkit.String("Only the items of this collection, by name")),
		agentkit.Prop("types", agentkit.Bool("List the item types and their fields instead of items")),
	)
}

// described is s with a description.
func described(s *agentkit.Schema, d string) *agentkit.Schema {
	s.Description = d
	return s
}

type tooling struct {
	s   *Store
	env Env
}

// holder is the column the call is made for; "" when none is on the ctx, which refuses.
func holder(ctx context.Context) (string, error) {
	h, ok := permtree.HolderOf(ctx)
	if !ok {
		return "", errors.New("work: no holder on the call")
	}
	return string(h), nil
}

// sees reports whether holder may see and change it: a chat and a spoken session see every item (the
// owner's own assistant), anyone else what is assigned to it or made by it.
func sees(holder string, it Item) bool {
	if holder == string(permtree.Chat) || strings.HasPrefix(holder, string(permtree.Chat)+":") || holder == string(permtree.Voice) {
		return true
	}
	return it.Assignee == holder || it.By == holder
}

// assignee reads what the model wrote for an assignee.
func (t tooling) assignee(holder, v string) (string, error) {
	switch v = strings.TrimSpace(v); v {
	case "", Owner:
		return Owner, nil
	case "me":
		if _, ok := AgentOf(holder); ok {
			return holder, nil
		}
		return Owner, nil
	}
	name, ok := AgentOf(v)
	if !ok {
		return "", fmt.Errorf(`assignee %q: use "owner", "me" or "agent:<name>"`, v)
	}
	if t.env.Agent != nil && !t.env.Agent(name) {
		return "", fmt.Errorf("assignee %q: no agent named %q", v, name)
	}
	return v, nil
}

func (t tooling) scan(parts ...string) error {
	if t.env.Scanner == nil {
		return nil
	}
	if err := t.env.Scanner.ScanEgress(parts...); err != nil {
		return fmt.Errorf("egress blocked: %w", err)
	}
	return nil
}

func (t tooling) attach(ctx context.Context, refs []string) ([]Attachment, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	if t.env.Attach == nil {
		return nil, errors.New("attachments: this workspace keeps none")
	}
	return t.env.Attach(ctx, refs)
}

type createArgs struct {
	Title       string          `json:"title"`
	Body        string          `json:"body"`
	Type        string          `json:"type"`
	Collection  string          `json:"collection"`
	Data        json.RawMessage `json:"data"`
	Assignee    string          `json:"assignee"`
	RemindAt    string          `json:"remind_at"`
	Place       string          `json:"place"`
	Attachments []string        `json:"attachments"`
}

func (t tooling) create(ctx context.Context, args string) (string, error) {
	var a createArgs
	if err := json.Unmarshal([]byte(args), &a); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	it, err := t.make(ctx, a)
	if err != nil {
		return "", err
	}
	return jsonResult(t.summaryOf(it))
}

// collection is the id of the collection the model named, "" for none.
func (t tooling) collection(name string) (Collection, error) {
	if strings.TrimSpace(name) == "" {
		return Collection{}, nil
	}
	c, ok := t.s.CollectionNamed(name)
	if !ok {
		var names []string
		for _, c := range t.s.Collections() {
			names = append(names, c.Name)
		}
		return Collection{}, fmt.Errorf("collection %q: there is none of that name (there are: %s); collection_create makes one", name, cmp.Or(strings.Join(names, ", "), "none yet"))
	}
	return c, nil
}

// make keeps a new item from what the model wrote.
func (t tooling) make(ctx context.Context, a createArgs) (Item, error) {
	h, err := holder(ctx)
	if err != nil {
		return Item{}, err
	}
	a.Title = strings.TrimSpace(a.Title)
	if a.Title == "" {
		return Item{}, errors.New("missing required field: title")
	}
	coll, err := t.collection(a.Collection)
	if err != nil {
		return Item{}, err
	}
	name := cmp.Or(strings.TrimSpace(a.Type), coll.Type, DefaultType)
	ty, ok := t.s.types.Type(name)
	if !ok || ty.Parked {
		return Item{}, fmt.Errorf("type %q: use one of %s (work_list types:true)", name, makeable(t.s.types))
	}
	if err := Validate(ty, a.Data); err != nil {
		return Item{}, err
	}
	var at time.Time
	if strings.TrimSpace(a.RemindAt) != "" {
		if at, err = ParseWhen(a.RemindAt, time.Now()); err != nil {
			return Item{}, err
		}
	}
	if err := t.scan(a.Title, a.Body, a.Place, string(a.Data)); err != nil {
		return Item{}, err
	}
	atts, err := t.attach(ctx, a.Attachments)
	if err != nil {
		return Item{}, err
	}
	it := Item{
		Title: a.Title, Body: a.Body, Type: name, Collection: coll.ID, By: h,
		Place: strings.TrimSpace(a.Place), Attachments: atts,
	}
	it.SetWhen(at)
	if len(a.Data) > 0 && string(a.Data) != "null" {
		it.Data = a.Data
	}
	if ty.Workflow {
		who, err := t.assignee(h, a.Assignee)
		if err != nil {
			return Item{}, err
		}
		it.Assignee, it.Status = who, StatusOpen
		if ty.Waits && who == Owner {
			it.Status = StatusWaiting
		}
	}
	if t.env.Link != nil {
		it.Link = t.env.Link(ctx)
	}
	return t.s.Create(it)
}

type updateArgs struct {
	ID          string          `json:"id"`
	Status      string          `json:"status"`
	Title       *string         `json:"title"`
	Body        *string         `json:"body"`
	Data        json.RawMessage `json:"data"`
	Collection  string          `json:"collection"`
	Assignee    string          `json:"assignee"`
	RemindAt    string          `json:"remind_at"`
	Place       *string         `json:"place"`
	Attachments []string        `json:"attachments"`
	Note        string          `json:"note"`
}

func (t tooling) update(ctx context.Context, args string) (string, error) {
	var a updateArgs
	if err := json.Unmarshal([]byte(args), &a); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	h, err := holder(ctx)
	if err != nil {
		return "", err
	}
	cur, ok := t.s.Get(a.ID)
	if !ok || !sees(h, cur) {
		return "", fmt.Errorf("no work item %q", a.ID)
	}
	if cur.Call != nil {
		return "", fmt.Errorf("work item %q is a parked call: the owner answers it", a.ID)
	}
	var at *time.Time
	switch r := strings.TrimSpace(a.RemindAt); r {
	case "":
	case "none":
		at = &time.Time{}
	default:
		when, err := ParseWhen(r, time.Now())
		if err != nil {
			return "", err
		}
		at = &when
	}
	var who string
	if a.Assignee != "" {
		if who, err = t.assignee(h, a.Assignee); err != nil {
			return "", err
		}
	}
	if a.Status != "" && !Status(a.Status).Valid() {
		return "", fmt.Errorf("status %q: use open, in-progress, waiting, done or dropped", a.Status)
	}
	var coll *Collection
	switch c := strings.TrimSpace(a.Collection); c {
	case "":
	case "none":
		coll = &Collection{}
	default:
		found, err := t.collection(c)
		if err != nil {
			return "", err
		}
		coll = &found
	}
	if err := t.scan(deref(a.Title), deref(a.Body), deref(a.Place), a.Note, string(a.Data)); err != nil {
		return "", err
	}
	atts, err := t.attach(ctx, a.Attachments)
	if err != nil {
		return "", err
	}
	it, err := t.s.Update(a.ID, h, func(it *Item) error {
		if a.Status != "" {
			it.Status = Status(a.Status)
		}
		if a.Title != nil && strings.TrimSpace(*a.Title) != "" {
			it.Title = strings.TrimSpace(*a.Title)
		}
		if a.Body != nil {
			it.Body = *a.Body
		}
		if len(a.Data) > 0 {
			it.Data = a.Data
		}
		if coll != nil {
			it.Collection = coll.ID
		}
		if a.Place != nil {
			it.Place = strings.TrimSpace(*a.Place)
		}
		if who != "" {
			it.Assignee = who
		}
		if at != nil {
			it.SetWhen(*at)
		}
		it.Attachments = Merge(it.Attachments, atts)
		if a.Note != "" {
			it.History = append(it.History, Change{At: time.Now(), By: h, Note: a.Note})
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return jsonResult(t.summaryOf(it))
}

// Merge is have with add appended, each ref once.
func Merge(have, add []Attachment) []Attachment {
	for _, a := range add {
		if !slices.ContainsFunc(have, func(h Attachment) bool { return h.Ref == a.Ref }) {
			have = append(have, a)
		}
	}
	return have
}

type listArgs struct {
	Status     string `json:"status"`
	Assignee   string `json:"assignee"`
	Upcoming   bool   `json:"upcoming"`
	Collection string `json:"collection"`
	Types      bool   `json:"types"`
}

func (t tooling) list(ctx context.Context, args string) (string, error) {
	var a listArgs
	if strings.TrimSpace(args) != "" {
		if err := json.Unmarshal([]byte(args), &a); err != nil {
			return "", fmt.Errorf("invalid arguments: %w", err)
		}
	}
	if a.Types {
		return t.typeList()
	}
	h, err := holder(ctx)
	if err != nil {
		return "", err
	}
	if a.Status != "" && a.Status != "open" && a.Status != "all" && !Status(a.Status).Valid() {
		return "", fmt.Errorf("status %q: use open, all or one status", a.Status)
	}
	who := ""
	if a.Assignee != "" {
		if who, err = t.assignee(h, a.Assignee); err != nil {
			return "", err
		}
	}
	coll, err := t.collection(a.Collection)
	if err != nil {
		return "", err
	}
	out := []summary{}
	items := t.s.List()
	if a.Upcoming {
		slices.SortFunc(items, func(x, y Item) int { return x.When().Compare(y.When()) })
	}
	for _, it := range items {
		switch {
		case !sees(h, it):
		case who != "" && it.Assignee != who:
		case coll.ID != "" && it.Collection != coll.ID:
		case a.Upcoming && !it.Due():
		case (a.Status == "" || a.Status == "open") && it.Status.Closed():
		case a.Status != "" && a.Status != "open" && a.Status != "all" && it.Status != Status(a.Status):
		default:
			out = append(out, t.summaryOf(it))
		}
	}
	return jsonResult(out)
}

// typeList is the types the model may make, with their fields.
func (t tooling) typeList() (string, error) {
	type typeInfo struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Workflow    bool            `json:"workflow,omitempty"`
		Data        json.RawMessage `json:"data,omitempty"`
	}
	out := []typeInfo{}
	for _, ty := range t.s.types.List() {
		if ty.Parked {
			continue
		}
		out = append(out, typeInfo{Name: ty.Name, Description: ty.Description, Workflow: ty.Workflow, Data: SchemaJSON(ty.Schema)})
	}
	return jsonResult(out)
}

func (t tooling) collectionList(context.Context, string) (string, error) {
	type info struct {
		Name  string `json:"name"`
		Type  string `json:"type"`
		Items int    `json:"items"`
	}
	counts := map[string]int{}
	for _, it := range t.s.List() {
		if it.Collection != "" && !it.Status.Closed() {
			counts[it.Collection]++
		}
	}
	out := []info{}
	for _, c := range t.s.Collections() {
		out = append(out, info{Name: c.Name, Type: cmp.Or(c.Type, DefaultType), Items: counts[c.ID]})
	}
	return jsonResult(out)
}

func (t tooling) collectionCreate(ctx context.Context, args string) (string, error) {
	var a struct {
		Name string `json:"name"`
		Type string `json:"type"`
	}
	if err := json.Unmarshal([]byte(args), &a); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	h, err := holder(ctx)
	if err != nil {
		return "", err
	}
	if err := t.scan(a.Name); err != nil {
		return "", err
	}
	c, err := t.s.CreateCollection(Collection{Name: a.Name, Type: a.Type, By: h})
	if err != nil {
		return "", err
	}
	return jsonResult(struct {
		Name string `json:"name"`
		Type string `json:"type"`
	}{c.Name, cmp.Or(c.Type, DefaultType)})
}

func (t tooling) remind(ctx context.Context, args string) (string, error) {
	var a struct {
		When    string `json:"when"`
		Message string `json:"message"`
		Title   string `json:"title"`
	}
	if err := json.Unmarshal([]byte(args), &a); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	if strings.TrimSpace(a.Message) == "" {
		return "", errors.New("missing required field: message")
	}
	if strings.TrimSpace(a.When) == "" {
		return "", errors.New("missing required field: when")
	}
	c := createArgs{Title: a.Title, Body: a.Message, RemindAt: a.When}
	if strings.TrimSpace(c.Title) == "" {
		c.Title, c.Body = a.Message, ""
	}
	it, err := t.make(ctx, c)
	if err != nil {
		return "", err
	}
	return jsonResult(struct {
		ID     string `json:"id"`
		FireAt string `json:"fireAt"`
	}{it.ID, it.When().Format(time.RFC3339)})
}

func (t tooling) remindList(ctx context.Context, _ string) (string, error) {
	h, err := holder(ctx)
	if err != nil {
		return "", err
	}
	type reminder struct {
		ID      string `json:"id"`
		FireAt  string `json:"fireAt"`
		Message string `json:"message"`
		Title   string `json:"title,omitempty"`
	}
	items := t.s.List()
	slices.SortFunc(items, func(x, y Item) int { return x.When().Compare(y.When()) })
	out := []reminder{}
	for _, it := range items {
		if it.Due() && sees(h, it) {
			out = append(out, reminder{ID: it.ID, FireAt: it.When().Format(time.RFC3339), Message: cmp.Or(it.Body, it.Title), Title: it.Title})
		}
	}
	return jsonResult(out)
}

// summary is an item as the model is shown it: no history, a draft's call by its tool and target.
type summary struct {
	ID          string          `json:"id"`
	Title       string          `json:"title"`
	Type        string          `json:"type"`
	Collection  string          `json:"collection,omitempty"`
	Status      Status          `json:"status,omitempty"`
	Assignee    string          `json:"assignee,omitempty"`
	Body        string          `json:"body,omitempty"`
	Data        json.RawMessage `json:"data,omitempty"`
	RemindAt    string          `json:"remindAt,omitempty"`
	Place       string          `json:"place,omitempty"`
	Attachments int             `json:"attachments,omitempty"`
	Call        string          `json:"call,omitempty"`
}

// bodyLimit is how much of a body a listing shows.
const bodyLimit = 600

func (t tooling) summaryOf(it Item) summary {
	s := summary{
		ID: it.ID, Title: it.Title, Type: it.Type, Status: it.Status, Assignee: it.Assignee,
		Body: clip(it.Body, bodyLimit), Data: it.Data, Place: it.Place, Attachments: len(it.Attachments),
	}
	if c, ok := t.s.Collection(it.Collection); ok {
		s.Collection = c.Name
	}
	if at := it.When(); !at.IsZero() {
		s.RemindAt = at.Format(time.RFC3339)
	}
	if it.Call != nil {
		s.Call = strings.TrimSpace(it.Call.Tool + " " + it.Call.Target)
	}
	return s
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func jsonResult(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// The forms ParseWhen reads besides "in <duration>" and RFC3339: a local date and time, with or
// without seconds, with a T or a space, and a bare date (nine in the morning).
var localForms = []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02 15:04"}

// ParseWhen reads a time as the model writes one: "in <duration>" (positive) from now, RFC3339 with
// an offset, a local date and time without one ("2026-12-01T09:00"), or a bare local date (09:00).
func ParseWhen(when string, now time.Time) (time.Time, error) {
	when = strings.TrimSpace(when)
	if rest, ok := strings.CutPrefix(when, "in "); ok {
		d, err := time.ParseDuration(strings.TrimSpace(rest))
		if err != nil {
			return time.Time{}, fmt.Errorf("invalid duration %q: %w", rest, err)
		}
		if d <= 0 {
			return time.Time{}, fmt.Errorf("duration must be positive, got %q", rest)
		}
		return now.Add(d), nil
	}
	if t, err := time.Parse(time.RFC3339, when); err == nil {
		return t, nil
	}
	for _, f := range localForms {
		if t, err := time.ParseInLocation(f, when, time.Local); err == nil {
			return t, nil
		}
	}
	if d, err := time.ParseInLocation("2006-01-02", when, time.Local); err == nil {
		return d.Add(9 * time.Hour), nil
	}
	return time.Time{}, fmt.Errorf(`invalid time %q: use "in <duration>", "2026-12-01T09:00" or RFC3339`, when)
}

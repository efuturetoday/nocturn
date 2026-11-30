package work

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
)

// BlockChecklist shows the entries at its path ({text, done}, or a bare string, unticked) to tick,
// with its actions.
const BlockChecklist = "checklist"

// ActionAddTo is the one block action there is, a checklist's: its ticked entries become items of a
// collection (a recipe's ingredients on the shopping list). AddTo runs it.
const ActionAddTo = "addTo"

type checklistBlock struct{}

var _ BlockKind = checklistBlock{}

func (checklistBlock) Name() string { return BlockChecklist }

func (checklistBlock) CheckEntry(t Type, b Block) error {
	if len(b.Facts) > 0 {
		return errors.New("takes no facts")
	}
	var errs []error
	for i, a := range b.Actions {
		switch {
		case a.Action != ActionAddTo:
			errs = append(errs, fmt.Errorf("actions/%d: %q is no action of a checklist (%s)", i, a.Action, ActionAddTo))
		case a.Collection == "" || a.Label == "":
			errs = append(errs, fmt.Errorf("actions/%d: %s needs a collection and a label", i, a.Action))
		}
	}
	return errors.Join(append(errs, checkPath(t, b.Path, true, shapeEntries))...)
}

func (checklistBlock) CheckData(b Block, data any) error {
	return checkValue(data, b.Path, shapeEntries)
}

func (checklistBlock) Shows(b Block) []Shown { return []Shown{{Key: dataKey(b.Path), Label: b.Label}} }

// shapeEntries is a checklist's entries: a list of {text, done} or of strings.
var shapeEntries = shape{
	what: "a list of entries {text, done} or of strings",
	schema: func(s *agentkit.Schema) bool {
		if !isType(s, agentkit.TypeArray) {
			return false
		}
		e := s.Items
		if isType(e, agentkit.TypeString) {
			return true
		}
		done, hasDone := e.Properties["done"]
		return isType(e, agentkit.TypeObject) && isType(e.Properties["text"], agentkit.TypeString) &&
			(!hasDone || isType(done, agentkit.TypeBoolean))
	},
	value: func(v any) bool {
		list, ok := v.([]any)
		return ok && !slices.ContainsFunc(list, func(e any) bool {
			switch e := e.(type) {
			case string:
				return false
			case map[string]any:
				_, text := e["text"].(string)
				done, hasDone := e["done"]
				_, isBool := done.(bool)
				return !text || (hasDone && !isBool)
			}
			return true
		})
	},
}

// entry is one entry of a checklist.
type entry struct {
	Text string `json:"text"`
	Done bool   `json:"done"`
}

// AddTo runs the addTo action of the checklist that is block of item id's layout: every ticked entry
// becomes an open task in the action's collection (made when there is none, as a list), and is
// unticked, so a second press adds nothing twice. It returns the items made.
func (s *Store) AddTo(id string, block int, by string) ([]Item, error) {
	it, ok := s.Get(id)
	if !ok {
		return nil, ErrNotFound
	}
	t, _ := s.types.Type(it.Type)
	if block < 0 || block >= len(t.Layout) || t.Layout[block].Block != BlockChecklist {
		return nil, fmt.Errorf("work: block %d of a %s is not a checklist", block, it.Type)
	}
	b := t.Layout[block]
	i := slices.IndexFunc(b.Actions, func(a BlockAction) bool { return a.Action == ActionAddTo })
	if i < 0 {
		return nil, fmt.Errorf("work: the checklist of a %s offers no %s", it.Type, ActionAddTo)
	}
	target := b.Actions[i].Collection
	raw, _ := Lookup(it.Data, b.Path)
	var entries []entry
	if enc, err := json.Marshal(raw); err == nil {
		_ = json.Unmarshal(enc, &entries)
	}
	var ticked []string
	for _, e := range entries {
		if e.Done && strings.TrimSpace(e.Text) != "" {
			ticked = append(ticked, e.Text)
		}
	}
	if len(ticked) == 0 {
		return nil, nil
	}

	s.mu.Lock()
	c, ok := s.named(target)
	if !ok {
		var err error
		if c, err = s.newCollection(Collection{Name: target, Type: TypeTask, View: ViewList, By: by}); err != nil {
			s.mu.Unlock()
			return nil, err
		}
	}
	s.mu.Unlock()

	made := make([]Item, 0, len(ticked))
	for _, text := range ticked {
		n, err := s.Create(Item{
			Title: text, Type: TypeTask, Status: StatusOpen, Assignee: Owner, By: by, Collection: c.ID,
			Body: "From " + it.Title + ".",
		})
		if err != nil {
			return made, err
		}
		made = append(made, n)
	}
	_, err := s.Update(id, by, func(it *Item) error {
		data, err := setDone(it.Data, b.Path, false)
		if err != nil {
			return err
		}
		it.Data = data
		it.History = append(it.History, Change{At: time.Now(), By: by, Note: fmt.Sprintf("%d added to %s", len(made), c.Name)})
		return nil
	})
	return made, err
}

// setDone sets done on every entry of the checklist at pointer in raw.
func setDone(raw json.RawMessage, pointer string, done bool) (json.RawMessage, error) {
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, err
	}
	key := strings.TrimPrefix(pointer, "/")
	list, ok := root[key].([]any)
	if !ok || strings.Contains(key, "/") {
		return raw, nil
	}
	for _, e := range list {
		if m, ok := e.(map[string]any); ok {
			m["done"] = done
		}
	}
	return json.Marshal(root)
}

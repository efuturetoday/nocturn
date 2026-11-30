package work

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// Collections is every collection, by name.
func (s *Store) Collections() []Collection {
	s.mu.Lock()
	out := make([]Collection, 0, len(s.collections))
	for _, c := range s.collections {
		out = append(out, c)
	}
	s.mu.Unlock()
	slices.SortFunc(out, func(a, b Collection) int { return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out
}

// Collection is the collection with id.
func (s *Store) Collection(id string) (Collection, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.collections[id]
	return c, ok
}

// CollectionNamed is the collection called name, whatever its case.
func (s *Store) CollectionNamed(name string) (Collection, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.named(name)
}

// named is the collection called name. Callers hold s.mu.
func (s *Store) named(name string) (Collection, bool) {
	for _, c := range s.collections {
		if strings.EqualFold(c.Name, strings.TrimSpace(name)) {
			return c, true
		}
	}
	return Collection{}, false
}

// CreateCollection keeps a new collection: a name no other has, a type of the registry for what is
// made in it (task when none), a view (cards for a type shown as cards, else list, when none).
func (s *Store) CreateCollection(c Collection) (Collection, error) {
	s.mu.Lock()
	c, err := s.newCollection(c)
	s.mu.Unlock()
	if err != nil {
		return Collection{}, err
	}
	s.changed()
	return c, nil
}

// newCollection checks and keeps c. Callers hold s.mu.
func (s *Store) newCollection(c Collection) (Collection, error) {
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		return Collection{}, errors.New("work: a collection needs a name")
	}
	if _, taken := s.named(c.Name); taken {
		return Collection{}, fmt.Errorf("work: there is a collection called %q already", c.Name)
	}
	t, ok := s.types.Type(cmp.Or(c.Type, DefaultType))
	if !ok || t.Parked {
		return Collection{}, fmt.Errorf("work: type %q is not one a collection can hold (%s)", c.Type, makeable(s.types))
	}
	if c.View == "" {
		c.View = ViewList
		if t.Card {
			c.View = ViewCards
		}
	}
	if c.View != ViewList && c.View != ViewCards {
		return Collection{}, fmt.Errorf("work: view %q is not list or cards", c.View)
	}
	c.ID, c.Created = "c-"+newID()[2:], time.Now()
	s.collections[c.ID] = c
	if err := s.save(); err != nil {
		delete(s.collections, c.ID)
		return Collection{}, err
	}
	return c, nil
}

// UpdateCollection renames a collection or changes its view.
func (s *Store) UpdateCollection(id, name string, view View) (Collection, error) {
	s.mu.Lock()
	c, ok := s.collections[id]
	if !ok {
		s.mu.Unlock()
		return Collection{}, ErrNoCollection
	}
	old := c
	if name = strings.TrimSpace(name); name != "" && !strings.EqualFold(name, c.Name) {
		if _, taken := s.named(name); taken {
			s.mu.Unlock()
			return Collection{}, fmt.Errorf("work: there is a collection called %q already", name)
		}
		c.Name = name
	}
	if view != "" {
		if view != ViewList && view != ViewCards {
			s.mu.Unlock()
			return Collection{}, fmt.Errorf("work: view %q is not list or cards", view)
		}
		c.View = view
	}
	s.collections[id] = c
	err := s.save()
	if err != nil {
		s.collections[id] = old
	}
	s.mu.Unlock()
	if err != nil {
		return Collection{}, err
	}
	s.changed()
	return c, nil
}

// DeleteCollection removes a collection; its items stay, in none.
func (s *Store) DeleteCollection(id string) error {
	s.mu.Lock()
	c, ok := s.collections[id]
	if !ok {
		s.mu.Unlock()
		return ErrNoCollection
	}
	moved := map[string]Item{}
	for _, it := range s.items {
		if it.Collection == id {
			moved[it.ID] = it
			it.Collection = ""
			s.items[it.ID] = it
		}
	}
	delete(s.collections, id)
	err := s.save()
	if err != nil {
		s.collections[id] = c
		maps.Copy(s.items, moved)
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}
	s.changed()
	return nil
}

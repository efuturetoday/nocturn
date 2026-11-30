package workspace

import (
	"fmt"
	"slices"
	"time"

	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/profile"
)

// The household profile (ADR-39) as the workspace holds it: one store, the tools over it, and what an
// extension's own code is handed of it — the fields its manifest declares that the owner allowed in
// its column at profile/<field>. Nothing else of the household reaches a plugin; memory never does.

// Profile is the workspace's household profile.
func (w *Workspace) Profile() *profile.Store { return w.household }

// grantedProfile is the fields of the profile an extension's code may be handed now: declared, and
// Allow in its column of the tree. A tree that cannot be read hands nothing.
func (w *Workspace) grantedProfile(ext string, declared []profile.Field) map[string]any {
	st := w.perms.cur.Load()
	if st.tree == nil {
		return nil
	}
	h, now := permtree.Extension(ext), time.Now()
	var granted []profile.Field
	for _, f := range declared {
		if st.tree.Decide(h, profileNode(f), nil, now) == permtree.Allow {
			granted = append(granted, f)
		}
	}
	if len(granted) == 0 {
		return nil
	}
	return w.household.Get().Only(granted)
}

// ProfileAccess is one extension's declared profile fields and whether each is granted.
type ProfileAccess struct {
	Extension string
	Fields    map[profile.Field]bool
}

// ProfileAccess lists, for every current plugin that declares profile fields, which are granted.
func (w *Workspace) ProfileAccess() []ProfileAccess {
	st := w.perms.cur.Load()
	var out []ProfileAccess
	for _, p := range w.snapshot().plugins {
		fields := p.Manifest().ProfileFields()
		if len(fields) == 0 {
			continue
		}
		a := ProfileAccess{Extension: p.Name(), Fields: map[profile.Field]bool{}}
		for _, f := range fields {
			a.Fields[f] = st.tree != nil && st.tree.Decide(permtree.Extension(p.Name()), profileNode(f), nil, time.Now()) == permtree.Allow
		}
		out = append(out, a)
	}
	return out
}

// GrantProfile sets whether an extension's code may be handed a profile field it declares: Allow or
// Off in its column, set by the owner.
func (w *Workspace) GrantProfile(ext string, f profile.Field, allow bool) error {
	declared := false
	for _, p := range w.snapshot().plugins {
		declared = declared || (p.Name() == ext && slices.Contains(p.Manifest().ProfileFields(), f))
	}
	if !declared {
		return fmt.Errorf("%s does not declare the profile field %q", ext, f)
	}
	cell := permtree.Off
	if allow {
		cell = permtree.Allow
	}
	_, _, err := w.perms.SetRule(permtree.Extension(ext), profileNode(f), "", cell, false)
	return err
}

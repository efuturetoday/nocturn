package workspace

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/efuturetoday/nocturn/internal/permtree"
)

// The owner's edits of the tree, under one set of rules wherever they are made: the terminal on the
// folder (permedit.go: nocturn perms set and clear) and the app on the running workspace (SetRule,
// ClearRule). permtree refuses what it refuses (a lock that allows, an Allow from an answer, a target
// on a secret ...), a chat's own column is not the owner's to edit, a rule needs a place in the tree,
// and nothing is written when any of that fails. What differs is only which tree says where a rule
// can sit (places): the running one has the plugins' and MCP servers' tools placed, which the
// terminal's folder-only view cannot know.

// places says where an owner's rule at node and target would sit: the node when it is a tool or a
// secret of the tree (leaf), or a group. *permtree.Tree is the running workspace's; folderPlaces the
// terminal's.
type places interface {
	Placement(node, target string) (n permtree.Node, leaf bool, err error)
}

// ownerRule is the rule the owner sets for h at node and target.
func ownerRule(h permtree.Holder, node, target string, cell permtree.Cell, lock bool) permtree.Rule {
	return permtree.Rule{Node: node, Target: target, Holder: h, Cell: cell, Locked: lock, Source: permtree.SourceOwner}
}

// ownerSet is rules with the owner's rule r in place of the one at its place, timed rules that ran
// out dropped, and a warning when r's cell does not mean what it seems to.
func ownerSet(rules []permtree.Rule, at places, r permtree.Rule, now time.Time) ([]permtree.Rule, string, error) {
	if err := ownerHolder(r.Holder); err != nil {
		return nil, "", err
	}
	if err := r.Validate(); err != nil {
		return nil, "", err
	}
	n, leaf, err := at.Placement(r.Node, r.Target)
	if err != nil {
		return nil, "", err
	}
	var warn string
	if leaf {
		warn = permtree.AllowWarning(n, r.Target, r.Cell)
	}
	next := slices.DeleteFunc(slices.Clone(rules), func(o permtree.Rule) bool { return o.Expired(now) || samePlace(o, r) })
	return append(next, r), warn, nil
}

// ownerClear is rules without the rule of h at node and target, and whether there was one.
func ownerClear(rules []permtree.Rule, h permtree.Holder, node, target string) ([]permtree.Rule, bool, error) {
	if err := ownerHolder(h); err != nil {
		return nil, false, err
	}
	var had bool
	next := slices.DeleteFunc(slices.Clone(rules), func(o permtree.Rule) bool {
		match := o.Node == node && o.Target == target && o.Holder == h
		had = had || match
		return match
	})
	return next, had, nil
}

// ownerHolder refuses a holder the owner has no column to edit: an invalid one, and a chat's own
// column, which holds only the timed Allows its answers set (they end with Forget).
func ownerHolder(h permtree.Holder) error {
	if err := h.Validate(); err != nil {
		return err
	}
	if h != permtree.Chat && isChat(h) {
		return errors.New("a chat's own column holds only what its answers set for a while; set chat for every chat")
	}
	return nil
}

// SetRule stores the owner's rule for holder at node and target in the running tree, replacing the
// one at that place, and returns it with a warning when the cell does not mean what it seems to. It
// decides at once.
func (p *Permissions) SetRule(h permtree.Holder, node, target string, cell permtree.Cell, lock bool) (permtree.Rule, string, error) {
	r := ownerRule(h, node, target, cell, lock)
	st := p.cur.Load()
	if st.tree == nil {
		return r, "", fmt.Errorf("%s cannot be read, nothing is changed: %w", permissionsFile, st.broken)
	}
	var warn string
	err := p.apply(func(rules []permtree.Rule) ([]permtree.Rule, error) {
		next, w, err := ownerSet(rules, st.tree, r, time.Now())
		warn = w
		return next, err
	}, true)
	return r, warn, err
}

// ClearRule drops the stored rule of holder at node and target, reporting whether there was one. What
// lies above it decides again.
func (p *Permissions) ClearRule(h permtree.Holder, node, target string) (bool, error) {
	var had bool
	err := p.apply(func(rules []permtree.Rule) ([]permtree.Rule, error) {
		next, found, err := ownerClear(rules, h, node, target)
		had = found
		return next, err
	}, false)
	return had, err
}

var _ places = (*permtree.Tree)(nil)

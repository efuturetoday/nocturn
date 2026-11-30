package workspace

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/permtree"
)

// This file is the permission rule for secrets: the secret nodes as a layer of the tree beside the
// tools' (published whenever a source syncs, not only per discovery pass), and how a check of
// secret.UseKind becomes a decision of a secret node. policy.go hands those checks here.

// secretLayer is the secret nodes and their defaults.
type secretLayer struct {
	nodes []permtree.Node
	table permtree.Table
}

// setSecrets publishes the secret nodes under the stored rules, read again from disk.
func (p *Permissions) setSecrets(l secretLayer) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.secrets = l
	p.reread()
	p.publish()
}

// treeInputs is every node the tree has, tools and secrets, and the defaults of both.
func (p *Permissions) treeInputs() ([]permtree.Node, permtree.Defaults) {
	nodes := append(slices.Clone(p.layer.nodes), p.secrets.nodes...)
	return nodes, layeredDefaults{base: p.layer.defaults, secrets: p.secrets.table}
}

// layeredDefaults is the tools' default layer with the secrets' beside it.
type layeredDefaults struct {
	base    permtree.Defaults
	secrets permtree.Table
}

// Defaults returns h's default rules of both layers.
func (d layeredDefaults) Defaults(h permtree.Holder) []permtree.Rule {
	var out []permtree.Rule
	if d.base != nil {
		out = d.base.Defaults(h)
	}
	return append(out, d.secrets.Defaults(h)...)
}

// dropNodes removes every stored rule on the given nodes, reporting how many there were.
func (p *Permissions) dropNodes(nodes []string) (dropped int, err error) {
	err = p.change(func(rules []permtree.Rule) []permtree.Rule {
		n := len(rules)
		rules = slices.DeleteFunc(rules, func(r permtree.Rule) bool { return slices.Contains(nodes, r.Node) })
		dropped = n - len(rules)
		return rules
	})
	return dropped, err
}

// decideSecret is the ruling on a call's use of a secret: the holder's cell on the secret's node for
// the host it would go to (Off for any host that is not one of its exact destinations), and under an
// extension's own code its column's too.
func (p *Permissions) decideSecret(ctx context.Context, t *permtree.Tree, h permtree.Holder, a gate.Action) gate.Ruling {
	node, host, ok := cutSecretTarget(a.Target)
	if !ok {
		p.log.ErrorContext(ctx, "permission denied: a secret check without a secret and a host", "target", a.Target)
		return gate.Denied()
	}
	now := time.Now()
	cell := t.Decide(h, node, []string{host}, now)
	extAllows := true
	if ext, ok := permtree.ExtensionOf(ctx); ok {
		ce := t.Decide(ext, node, []string{host}, now)
		extAllows = ce == permtree.Allow
		cell = min(cell, ce)
	}
	switch cell {
	case permtree.Allow:
		return gate.Allowed()
	case permtree.Ask:
		none := []gate.Grant{}
		if !extAllows {
			return gate.AskWith(gate.RecallNever, none...)
		}
		if _, _, err := t.RuleFor(permtree.Question{Holder: h, Node: node}, permtree.Answer{Choice: permtree.Always}, now, p.while()); err != nil {
			return gate.AskWith(gate.RecallNever, none...)
		}
		return gate.AskWith(gate.RecallAlways, none...)
	default:
		return gate.Denied()
	}
}

// rememberSecret stores an answer to a secret's ask: for a while a timed Allow on the secret's node in
// the asking chat's own column, always an Allow in the chat column. It holds for the secret with all
// of its destinations, which are exact hosts.
func (p *Permissions) rememberSecret(ctx context.Context, a gate.Action, choice permtree.Choice) error {
	h, ok := permtree.HolderOf(ctx)
	if !ok {
		return errors.New("an answer without a holder")
	}
	node, _, ok := cutSecretTarget(a.Target)
	if !ok {
		return fmt.Errorf("a secret answer for %q", a.Target)
	}
	st := p.cur.Load()
	if st.tree == nil {
		return fmt.Errorf("%s cannot be read: %w", permissionsFile, st.broken)
	}
	r, ok, err := st.tree.RuleFor(permtree.Question{Holder: h, Node: node}, permtree.Answer{Choice: choice}, time.Now(), p.while())
	if err != nil || !ok {
		return err
	}
	return p.set(r)
}

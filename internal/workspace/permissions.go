package workspace

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/efuturetoday/nocturn/internal/fsutil"
	"github.com/efuturetoday/nocturn/internal/netgate"
	"github.com/efuturetoday/nocturn/internal/permtree"
)

// permissionsFile is the workspace's permission tree as stored: every rule somebody set, over the
// defaults computed from code. It sits beside the vault, outside the mount, so no file tool reaches it.
const permissionsFile = "permissions.json"

// defaultWhile is how long "for a while" lasts when the workspace does not say (workspace.json,
// forAWhile).
const defaultWhile = 2 * time.Hour

// Permissions is a workspace's permission tree, the one source of what every holder may do: the
// rules stored in permissions.json over the layer discovery derives (the nodes and their defaults).
// It is the gate's Policy and its Grants — every check of every surface is decided here, and every
// answer a human gives becomes a rule here — and it is what the owner reviews and changes the rules
// through.
//
// A permissions.json that cannot be read fails closed and loudly: nothing is allowed, nothing is
// offered, every decision logs why, and nothing is written over the file until it reads again.
type Permissions struct {
	path   string
	metaOf func() meta
	log    *slog.Logger

	mu      sync.Mutex // serialises every change: read the file, apply, write, publish
	rules   []permtree.Rule
	broken  error
	layer   layer
	secrets secretLayer // the secret nodes, published as sources sync (secretpolicy.go)

	cur atomic.Pointer[treeState]
}

// treeState is one published tree: what Decide reads, lock-free.
type treeState struct {
	tree   *permtree.Tree // nil when the rules cannot be read or do not fit the nodes
	tools  map[string]toolNode
	broken error
}

// openPermissions reads dir's permissions.json. A missing file is no rules; one that cannot be read
// is reported, and the store then decides nothing but denial.
func openPermissions(dir string, metaOf func() meta, log *slog.Logger) *Permissions {
	p := &Permissions{path: filepath.Join(dir, permissionsFile), metaOf: metaOf, log: log.With("component", "permissions")}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.reread()
	p.publish()
	return p
}

// reread loads the file again, so a change made beside the daemon (the terminal accepting an agent's
// request) reaches it. Callers hold mu.
func (p *Permissions) reread() {
	rules, err := readRules(p.path)
	if err != nil {
		p.log.Error("permission tree cannot be read: nothing is allowed until it is fixed",
			"file", p.path, "err", err)
		p.rules, p.broken = nil, err
		return
	}
	p.rules, p.broken = rules, nil
}

// readRules reads a permissions.json, a missing file being no rules.
func readRules(path string) ([]permtree.Rule, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return []permtree.Rule{}, nil
	}
	if err != nil {
		return nil, err
	}
	return permtree.Decode(data)
}

// writeRules writes rules to path atomically, 0600.
func writeRules(path string, rules []permtree.Rule) error {
	data, err := permtree.Encode(rules)
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(path, data, 0o600)
}

// setLayer publishes the nodes and defaults of a new discovery pass under the stored rules, read
// again from disk.
func (p *Permissions) setLayer(l layer) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.layer = l
	p.reread()
	p.publish()
}

// publish builds the tree from the rules and the layer and makes it the one Decide reads. Callers
// hold mu.
func (p *Permissions) publish() {
	st := &treeState{tools: p.layer.tools, broken: p.broken}
	if p.broken == nil {
		nodes, defaults := p.treeInputs()
		t, err := permtree.New(nodes, p.rules, defaults)
		if err != nil {
			p.log.Error("permission tree refused: nothing is allowed until it is fixed", "file", p.path, "err", err)
			st.broken = err
		} else {
			st.tree = t
			for _, r := range t.Unplaced() {
				p.log.Debug("a stored rule has no place in the tree and decides nothing", "node", r.Node, "target", r.Target, "holder", r.Holder)
			}
		}
	}
	p.cur.Store(st)
}

// change applies fn to the rules as they are on disk now, writes the result and publishes it. A
// broken file is not written over.
func (p *Permissions) change(fn func([]permtree.Rule) []permtree.Rule) error {
	return p.apply(func(rules []permtree.Rule) ([]permtree.Rule, error) { return fn(rules), nil }, false)
}

// apply is change for an edit that may be refused. With check, the tree is built over the result
// before anything is written, so a rule the tree would refuse is never stored: stored, it would stop
// the whole tree from being read and with it every decision.
func (p *Permissions) apply(fn func([]permtree.Rule) ([]permtree.Rule, error), check bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.reread()
	if p.broken != nil {
		p.publish()
		return fmt.Errorf("%s cannot be read, nothing is changed: %w", permissionsFile, p.broken)
	}
	next, err := fn(slices.Clone(p.rules))
	if err != nil {
		return err
	}
	if check {
		nodes, defaults := p.treeInputs()
		if _, err := permtree.New(nodes, next, defaults); err != nil {
			return err
		}
	}
	if err := writeRules(p.path, next); err != nil {
		return err
	}
	p.rules = next
	p.publish()
	return nil
}

// set stores r, replacing a rule at its place for its holder, and drops timed rules that have run out.
func (p *Permissions) set(r permtree.Rule) error {
	now := time.Now()
	return p.change(func(rules []permtree.Rule) []permtree.Rule {
		rules = slices.DeleteFunc(rules, func(o permtree.Rule) bool {
			return o.Expired(now) || samePlace(o, r)
		})
		return append(rules, r)
	})
}

func samePlace(a, b permtree.Rule) bool {
	return a.Node == b.Node && a.Target == b.Target && a.Holder == b.Holder
}

// while is how long "for a while" lasts in this workspace.
func (p *Permissions) while() time.Duration {
	if d, err := time.ParseDuration(p.metaOf().ForAWhile); err == nil && d > 0 {
		return d
	}
	return defaultWhile
}

// Broken is why the stored rules cannot be read, or nil when they can.
func (p *Permissions) Broken() error { return p.cur.Load().broken }

// ChatRules lists the stored rules of the chat columns — what a chat may do without asking again,
// set by answers or by the owner — that still count, sorted by node, target and holder.
func (p *Permissions) ChatRules() []permtree.Rule {
	p.mu.Lock()
	rules := slices.Clone(p.rules)
	p.mu.Unlock()
	now := time.Now()
	out := slices.DeleteFunc(rules, func(r permtree.Rule) bool { return !isChat(r.Holder) || r.Expired(now) })
	slices.SortFunc(out, func(a, b permtree.Rule) int {
		if c := strings.Compare(a.Node, b.Node); c != 0 {
			return c
		}
		if c := strings.Compare(a.Target, b.Target); c != 0 {
			return c
		}
		return strings.Compare(string(a.Holder), string(b.Holder))
	})
	return out
}

// Forget drops the stored rule of a chat column at node and target, reporting whether there was one.
// The next call there decides by what is above it, which for an answer's Allow is asking again.
func (p *Permissions) Forget(node, target string, holder permtree.Holder) (bool, error) {
	if !isChat(holder) {
		return false, fmt.Errorf("%s: only a chat's rules are forgotten here", holder)
	}
	var had bool
	err := p.change(func(rules []permtree.Rule) []permtree.Rule {
		return slices.DeleteFunc(rules, func(r permtree.Rule) bool {
			match := r.Node == node && r.Target == target && r.Holder == holder
			had = had || match
			return match
		})
	})
	return had, err
}

// forgetExtension drops what was stored for an extension that is being removed: every rule on its
// nodes, its own code's column, and a chat's remembered network answer for a host its credentials
// went to. The answer records nothing about why it was given, so once the extension that prompted
// the question is gone it stands on its own, and the next thing declared on that host would inherit
// it. Being asked once more is the cheap side of that.
func (p *Permissions) forgetExtension(name string, hosts []string) (dropped int, err error) {
	prefixes := []string{permtree.GroupPlugin + "/" + name, permtree.GroupMCP + "/" + name, extGroup(name)}
	err = p.change(func(rules []permtree.Rule) []permtree.Rule {
		n := len(rules)
		rules = slices.DeleteFunc(rules, func(r permtree.Rule) bool {
			for _, pre := range prefixes {
				if r.Node == pre || strings.HasPrefix(r.Node, pre+"/") {
					return true
				}
			}
			return r.Holder == permtree.Extension(name) ||
				(isChat(r.Holder) && slices.Contains(hosts, r.Target) && isNetTool(r.Node))
		})
		dropped = n - len(rules)
		return rules
	})
	return dropped, err
}

// isNetTool reports whether node is a built-in tool that reaches hosts.
func isNetTool(node string) bool {
	name, ok := strings.CutPrefix(node, permtree.GroupBuiltin+"/")
	return ok && builtinTools[name] == netgate.Kind
}

// isChat reports whether h is the chat column or one chat's own.
func isChat(h permtree.Holder) bool {
	return h == permtree.Chat || strings.HasPrefix(string(h), string(permtree.InChat("")))
}

// Permissions is the workspace's permission tree, to review and change.
func (w *Workspace) Permissions() *Permissions { return w.perms }

package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/egress"
	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/mcp"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/secret/provider"
)

// This file makes secrets nodes of the permission tree (ADR-28, ADR-29) and is the one place a secret
// named by its alias is used. Three kinds of node, none of them made by the model:
//
//   - secret/<alias>: an item of a mirrored source's collection (a Vaultwarden collection is the list;
//     an item taken out of it disappears with every rule on it), its destinations the item's exact
//     hosts. Ask in a chat, off elsewhere, by default. The aliases of all sources are one namespace
//     (aliasFor): an alias is given once per item and source, and never to two items.
//   - secret/vault/<name>: an entry of nocturn's own vault, its destinations what the owner set.
//     Ask in a chat, off elsewhere.
//   - secret/ext/<extension>/<credential>: a credential an extension declares, its destination the
//     host it is bound to. Off for every holder but the extension's own code, which gets Allow when
//     the extension is first seen ("installed with <extension>"), and the injector asks that cell
//     before the credential rides.
//
// The model sees aliases, types and destinations (secret_list), never a value, a username or a note.

// toolSecretList is the built-in tool that lists the secrets the holder may name.
const toolSecretList = "secret_list"

// mirrored is a source nocturn mirrors and keeps unlocked, as its provider opened it.
type mirrored = secret.Mirror

// openSource unlocks a source with its provider, under its name, the prefix of its items' references.
// A variable so a test can stand a fake in for the server.
var openSource = func(ctx context.Context, p provider.Provider, o provider.Opening) (mirrored, error) {
	return p.Open(ctx, o)
}

// secretEntry is one secret node and how it is used.
type secretEntry struct {
	alias string // the node's ID under "secret/"
	// source is the name of the source a mirrored item comes from, "" for any other secret.
	source string
	node   permtree.Node
	kind   string // what secret_list says it is: login, note, ssh-key, value, credential
	// dests are the destinations with what their URIs said beyond the host, for the scheme check.
	dests []secret.Destination
	// chat is the chat column's default.
	chat permtree.Cell
	// warning is why the node cannot be used, "" when it can.
	warning string
	// binding is the injector's name for an extension's credential, "" for any other secret.
	binding string
	place   func(ctx context.Context) (secret.Placed, error)
	// ssh is how an SSH key logs in (sshkeys.go), nil for a secret that rides a request instead.
	ssh *sshKey
	// label is what a person calls it: an extension's credential as its declaration names it, a
	// source item by its own name; "" for an entry of nocturn's vault.
	label string
	// query says an extension's credential rides in the URL of its own extension's requests, and so
	// cannot be named with as or by a connection.
	query bool
}

// secretSet is the secret nodes as published: what Use, the permit and secret_list read, lock-free.
type secretSet struct {
	byAlias   map[string]secretEntry
	byBinding map[string]secretEntry
	// byFrom is the vault entries and source items by the reference they resolve from, what a
	// credential's reference names.
	byFrom map[string]secretEntry
}

// newSecretSet is an empty set.
func newSecretSet() *secretSet {
	return &secretSet{byAlias: map[string]secretEntry{}, byBinding: map[string]secretEntry{}, byFrom: map[string]secretEntry{}}
}

// sourceState is one configured source at runtime.
type sourceState struct {
	cfg    SecretSource
	client mirrored // nil while locked
	state  SourceState
	reason string // why it is not connected, its credentials taken out; "" when it is
	items  []secret.Item
	listed bool      // items is a successful listing
	synced time.Time // when items was last listed, or confirmed unchanged
	next   time.Time
	// syncing is set while a sync of it talks to its server.
	syncing bool
}

// secretNodes is a workspace's secrets as nodes of its permission tree: what is mirrored from its
// sources and its vault, what its extensions declare, and the use of any of them by alias. It is
// durable: one per workspace, re-synced, never rebuilt.
type secretNodes struct {
	dir, name string
	sec       workspaceSecrets
	perms     *Permissions // set by Open once the tree exists
	log       *slog.Logger

	mu      sync.Mutex // serialises syncs and rebuilds
	sources map[string]*sourceState
	ext     []extCredential
	refs    map[string]string // injector name → the source reference its resolver resolves
	cur     atomic.Pointer[secretSet]
	// unlocked is the sources' clients as of the last sync, read without mu: a use must not wait
	// for a sync that is talking to a server.
	unlocked atomic.Pointer[map[string]mirrored]
	// reports is how each source fares, read without mu for the same reason: a surface listing the
	// sources must not wait for a sync either.
	reports atomic.Pointer[map[string]sourceReport]
	// stopped is set, under mu, once run has ended: a sync asked for after that unlocks nothing.
	stopped bool

	// edit serialises the daemon's own changes to the sources' configuration (secretsources.go). It is
	// not mu: a change must not wait for a sync talking to a server.
	edit sync.Mutex
	// renewed names the sources added again since the last sync, under renewMu: their next sync
	// opens them afresh.
	renewMu sync.Mutex
	renewed map[string]bool
}

// extCredential is one credential an installed extension declares.
type extCredential struct {
	ext  string
	decl extension.CredentialDecl
	key  string // the injector's name for it, "" when its host is not known yet
	host string
	err  error // why its host is not known
}

func newSecretNodes(dir, name string, sec workspaceSecrets, log *slog.Logger) *secretNodes {
	s := &secretNodes{
		dir: dir, name: name, sec: sec, log: log.With("component", "secret"),
		sources: map[string]*sourceState{}, refs: map[string]string{},
	}
	s.cur.Store(newSecretSet())
	if sec.injector != nil {
		sec.injector.SetPermit(s.permit)
	}
	return s
}

func vaultNode(name string) string { return permtree.GroupSecret + "/vault/" + name }

// The two groups under "secret" that are not a mirrored item's alias.
const (
	aliasVault = "vault"
	aliasExt   = "ext"
)

// setExtensions takes the credentials of a discovery pass's extensions, gives each extension's own
// column Allow on the node of a credential it has no rule for yet (installing it consented), points
// the credentials that reference a source at it, and publishes. It runs before the pass's MCP
// handshakes, which may already need a credential.
func (s *secretNodes) setExtensions(exts []installed) {
	var creds []extCredential
	for _, e := range exts {
		for _, c := range e.Decl.Credentials {
			if !c.Injected() {
				continue // read by host code, never injected into a request
			}
			ec := extCredential{ext: e.Name, decl: c}
			if host, err := e.Decl.ResolveHostFor(c, e.Values); err != nil || host == "" {
				ec.err = err
			} else {
				ec.host, ec.key = host, extension.SecretName(e.owner(), host, c.Name)
			}
			creds = append(creds, ec)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ext = creds
	s.pointAtSources()
	s.rebuildLocked()
	s.grantInstalled()
}

// grantInstalled writes Allow for each extension's own column on its credentials' nodes where no
// rule for that column is stored yet. The owner takes it back by setting the cell Off. Callers hold mu.
func (s *secretNodes) grantInstalled() {
	if s.perms == nil {
		return
	}
	var want []permtree.Rule
	for _, c := range s.ext {
		want = append(want, permtree.Rule{
			Node: extNode(c.ext, c.decl.Name), Holder: permtree.Extension(c.ext), Cell: permtree.Allow,
			Source: permtree.InstalledWith(c.ext),
		})
	}
	if len(want) == 0 {
		return
	}
	s.perms.mu.Lock()
	have := slices.Clone(s.perms.rules)
	s.perms.mu.Unlock()
	want = slices.DeleteFunc(want, func(r permtree.Rule) bool {
		return slices.ContainsFunc(have, func(o permtree.Rule) bool { return o.Node == r.Node && o.Holder == r.Holder && o.Target == "" })
	})
	if len(want) == 0 {
		return
	}
	var added []permtree.Rule
	err := s.perms.change(func(rules []permtree.Rule) []permtree.Rule {
		for _, r := range want { // read again: the owner may have set the cell since
			if !slices.ContainsFunc(rules, func(o permtree.Rule) bool { return samePlace(o, r) }) {
				rules = append(rules, r)
				added = append(added, r)
			}
		}
		return rules
	})
	if err != nil {
		s.log.Error("could not give an extension its own credential", "err", err)
		return
	}
	for _, r := range added {
		s.log.Info("an extension's own code may use its credential", "node", r.Node, "holder", r.Holder)
	}
}

// extGroup is the group of an extension's credentials' nodes.
func extGroup(ext string) string { return permtree.GroupSecret + "/" + aliasExt + "/" + ext }

func extNode(ext, cred string) string { return extGroup(ext) + "/" + cred }

// CredentialRefSuffix marks the shard entry that points a credential at a source item instead of
// holding its value: "<credential's key>.ref" holds "bitwarden:<item>" (`nocturn secret set … --ref`).
const CredentialRefSuffix = ".ref"

// pointAtSources gives every credential whose shard holds a reference a resolver over the source it
// names, and puts the others that had one back on the store. Callers hold mu.
func (s *secretNodes) pointAtSources() {
	if s.sec.injector == nil || s.sec.master == nil {
		return
	}
	now := map[string]string{}
	for _, c := range s.ext {
		if c.key == "" {
			continue
		}
		ref, ok := s.refOf(c)
		if !ok {
			continue
		}
		now[c.key] = ref.String()
		s.sec.injector.SetResolver(c.key, refResolver{nodes: s, ref: ref, host: c.host})
	}
	for key := range s.refs {
		if _, still := now[key]; !still {
			s.sec.injector.ResetResolver(key)
		}
	}
	s.refs = now
}

// refOf reads the reference a credential's shard holds, if any.
func (s *secretNodes) refOf(c extCredential) (secret.Ref, bool) {
	shard, err := secret.OpenShard(s.sec.master, s.dir, s.name, extension.Dir+"/"+c.ext)
	if err != nil {
		return secret.Ref{}, false
	}
	raw, ok := shard.Get(c.key + CredentialRefSuffix)
	if !ok {
		return secret.Ref{}, false
	}
	ref, err := secret.ParseRef(string(raw))
	if err != nil {
		s.log.Warn("a credential's reference does not parse", "credential", c.key, "err", err)
		return secret.Ref{}, false
	}
	return ref, true
}

// refResolver resolves a credential from the source its reference names, at the moment it is used,
// and lets the leak scanner learn the value: it is in no store the scanner reads. Where the reference
// names a secret of the tree, the credential's host must be among that secret's destinations (ADR-28):
// a reference is no way round them.
type refResolver struct {
	nodes *secretNodes
	ref   secret.Ref
	host  string // the credential's host
}

var _ secret.Resolver = refResolver{}

func (r refResolver) Value(ctx context.Context) ([]byte, error) {
	if e, ok := r.nodes.cur.Load().byFrom[r.ref.String()]; ok && !slices.Contains(e.node.Destinations, r.host) {
		return nil, fmt.Errorf("secret %q may not go to %s: %w", e.alias, r.host, secret.ErrNotFound)
	}
	src, err := r.nodes.source(r.ref.Source)
	if err != nil {
		return nil, err
	}
	v, err := secret.SourceResolver(src, r.ref).Value(ctx)
	if err != nil {
		return nil, err
	}
	r.nodes.sec.scanner.Remember(v)
	return v, nil
}

// source is the unlocked source of a name.
func (s *secretNodes) source(name string) (secret.Source, error) {
	if name == secret.VaultSourceName && s.sec.resolution != nil {
		return secret.NewVaultSource(s.sec.resolution), nil
	}
	if m := s.unlocked.Load(); m != nil {
		if c, ok := (*m)[name]; ok {
			return c, nil
		}
	}
	return nil, fmt.Errorf("source %q is not unlocked: %w", name, secret.ErrNotFound)
}

// publishClients makes the sources' current clients what source reads. Callers hold mu.
func (s *secretNodes) publishClients() {
	m := map[string]mirrored{}
	for name, st := range s.sources {
		if st.client != nil {
			m[name] = st.client
		}
	}
	s.unlocked.Store(&m)
}

// Sync unlocks every configured source that is not unlocked yet, syncs those whose time has come
// (all of them when force), and publishes the nodes and how each source fares. A source that fails
// is logged and reported with why; the others go on.
func (s *secretNodes) Sync(ctx context.Context, force bool) {
	s.sync(ctx, func(string) bool { return force })
}

// sync is Sync with the sources forced named by force: every one whose time has come is synced, and
// those force names whatever the time.
func (s *secretNodes) sync(ctx context.Context, force func(name string) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return
	}
	if s.sec.vault != nil {
		if err := s.sec.vault.Reload(); err != nil {
			s.log.Warn("the vault could not be read again; its last state stands", "err", err)
		}
	}
	cfg, err := readSecretsConfig(s.dir)
	if err != nil {
		s.log.Error("secret sources cannot be read", "file", secretsFile, "err", err)
	}
	configured := map[string]bool{}
	for _, c := range cfg.Sources {
		configured[c.Name] = true
		st, ok := s.sources[c.Name]
		if renewed := s.takeRenewed(c.Name); !ok || !st.cfg.equal(c) || renewed {
			if ok && st.client != nil {
				st.client.Lock()
			}
			st = &sourceState{cfg: c, state: SourceLocked, reason: "not unlocked yet"}
			s.sources[c.Name] = st
		}
		if force(c.Name) || !time.Now().Before(st.next) {
			st.syncing = true
			s.publishReports()
			s.syncSource(ctx, st)
			st.syncing = false
			st.next = time.Now().Add(c.syncEvery())
		}
	}
	for name, st := range s.sources {
		if !configured[name] {
			if st.client != nil {
				st.client.Lock()
			}
			delete(s.sources, name)
		}
	}
	s.publishClients()
	s.rebuildLocked()
	s.publishReports()
}

// syncSource unlocks st if it is locked, and lists its items when they changed. Callers hold mu.
//
// What a failure says is scrubbed of the source's credentials before it is kept or logged: a server's
// refusal may quote what it was sent, and a client may name the account a key belongs to.
func (s *secretNodes) syncSource(ctx context.Context, st *sourceState) {
	log := s.log.With("source", st.cfg.Name)
	if st.client == nil {
		client, err := s.unlock(ctx, st.cfg)
		if err != nil {
			st.state, st.reason = failedState(err), s.scrub(st.cfg, err)
			log.Warn("secret source stays locked", "state", st.state, "err", st.reason)
			return
		}
		st.client, st.state, st.reason = client, SourceConnected, ""
		log.Info("secret source unlocked")
	} else {
		changed, err := st.client.Refresh(ctx)
		if err != nil {
			if errors.Is(err, secret.ErrSourceLocked) || errors.Is(err, secret.ErrSourceRejected) {
				st.client.Lock()
				st.client = nil
			}
			st.state, st.reason = failedState(err), "sync failed: "+s.scrub(st.cfg, err)
			log.Warn("secret source sync failed; its last listing stands", "state", st.state, "err", st.reason)
			return
		}
		st.state, st.reason = SourceConnected, ""
		if !changed && st.listed {
			st.synced = time.Now()
			return
		}
	}
	items, err := st.client.List(ctx)
	if err != nil {
		st.state, st.reason = SourceFailed, "list failed: "+s.scrub(st.cfg, err)
		log.Warn("secret source list failed; its last listing stands", "err", st.reason)
		return
	}
	st.items, st.listed, st.synced = items, true, time.Now()
	log.Info("secret source synced", "items", len(items))
}

// failedState is what a source that could not be unlocked or synced is: rejected when the server
// refused its credentials, locked when its keys did not open (a wrong master password, credentials
// missing, the vault locked), and failed for anything else, an unreachable server among them.
func failedState(err error) SourceState {
	switch {
	case errors.Is(err, secret.ErrSourceRejected):
		return SourceRejected
	case errors.Is(err, secret.ErrSourceLocked), errors.As(err, new(cannotUnlock)):
		return SourceLocked
	default:
		return SourceFailed
	}
}

// cannotUnlock is why nocturn cannot even try to unlock a source: its credentials are not in the
// vault, or the vault itself is locked.
type cannotUnlock string

func (e cannotUnlock) Error() string { return string(e) }

// scrub is err's text with every credential the vault holds for c taken out, as they are written
// and as a URL or a form would carry them.
func (s *secretNodes) scrub(c SecretSource, err error) string {
	text := err.Error()
	if s.sec.vault == nil {
		return text
	}
	for _, key := range sourceKeys(s.sec.vault, c.Name) {
		v, ok := s.sec.vault.Get(key)
		if !ok || len(v) == 0 {
			continue
		}
		text = redactValue(text, string(v))
	}
	return text
}

// unlock opens a source with the credentials the vault holds for it.
func (s *secretNodes) unlock(ctx context.Context, c SecretSource) (mirrored, error) {
	if s.sec.vault == nil {
		return nil, cannotUnlock("the vault is locked")
	}
	p, ok := provider.Lookup(c.Type)
	if !ok {
		return nil, fmt.Errorf("unknown source type %q", c.Type)
	}
	creds := map[string]string{}
	for _, field := range p.CredentialNames() {
		v, ok := s.sec.vault.Get(sourceKey(c.Name, field))
		if !ok || len(v) == 0 {
			return nil, cannotUnlock("no " + field + " stored: add the source again")
		}
		creds[field] = string(v)
	}
	return openSource(ctx, p, provider.Opening{
		Name: c.Name, Settings: maps.Clone(c.Settings), Credentials: creds, Log: s.log.With("source", c.Name),
	})
}

// run unlocks the sources and keeps them synced until ctx ends, then locks them.
func (s *secretNodes) run(ctx context.Context) {
	defer func() {
		s.mu.Lock()
		s.stopped = true
		s.mu.Unlock()
		s.lock()
	}()
	s.Sync(ctx, true)
	tick := time.NewTicker(minSecretSync)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			s.Sync(ctx, false)
		}
	}
}

// lock forgets every source's keys.
func (s *secretNodes) lock() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, st := range s.sources {
		if st.client != nil {
			st.client.Lock()
			st.client, st.state, st.reason = nil, SourceLocked, "the workspace closed"
		}
	}
	s.publishClients()
	s.publishReports()
}

// rebuildLocked builds the nodes from what is known now, gives new items aliases, drops the aliases
// and rules of items a successful listing no longer has, and publishes. Callers hold mu.
//
// The rules of a gone item are dropped before its alias is freed. Should that fail, the alias stays
// taken, its node gone: a rule must never pass to the next item, of any source, that gets the name.
func (s *secretNodes) rebuildLocked() {
	aliases, err := readSecretAliases(s.dir)
	if err != nil {
		s.log.Error("secret aliases cannot be read; items get none until it is fixed", "file", aliasesFile, "err", err)
		aliases = secretAliases{Aliases: map[string]map[string]string{}}
	}
	cfg, err := readSecretsConfig(s.dir)
	if err != nil {
		cfg = secretsConfig{}
	}
	set := newSecretSet()
	taken := takenAliases(aliases)
	changed := false
	type goneItem struct{ source, id, alias string }
	var gone []goneItem
	for _, name := range sortedKeys(s.sources) {
		st := s.sources[name]
		if !st.listed {
			continue // locked since the start: what it had keeps its aliases and rules
		}
		mine := aliases.Aliases[name]
		if mine == nil {
			mine = map[string]string{}
			aliases.Aliases[name] = mine
		}
		present := map[string]bool{}
		for _, it := range st.items {
			present[it.Ref.Item] = true
			alias, ok := mine[it.Ref.Item]
			if !ok {
				alias = aliasFor(slug(it.Name), name, taken)
				taken[alias] = name
				mine[it.Ref.Item] = alias
				changed = true
			}
			set.add(s.itemEntry(name, alias, it), s.log)
		}
		for _, id := range sortedKeys(mine) {
			if !present[id] && !s.skipped(st, id) {
				gone = append(gone, goneItem{name, id, mine[id]})
			}
		}
	}
	if len(gone) > 0 {
		nodes := make([]string, 0, len(gone))
		for _, g := range gone {
			nodes = append(nodes, permtree.GroupSecret+"/"+g.alias)
		}
		dropped := s.perms == nil
		if !dropped {
			n, err := s.perms.dropNodes(nodes)
			if err != nil {
				s.log.Error("could not drop the rules of items taken out of a source; their aliases stay taken", "nodes", nodes, "err", err)
			} else {
				dropped = true
				s.log.Info("items taken out of a source are gone from the tree", "nodes", nodes, "rules", n)
			}
		}
		if dropped {
			for _, g := range gone {
				delete(aliases.Aliases[g.source], g.id)
			}
			changed = true
		}
	}
	if s.sec.vault != nil {
		for _, name := range s.sec.vault.Store().Names() {
			if ValidVaultSecretName(name) {
				set.add(s.vaultEntry(name, cfg.Vault[name]), s.log)
			}
		}
	}
	for _, c := range s.ext {
		set.add(s.extEntry(c), s.log)
	}
	if changed {
		if err := writeSecretAliases(s.dir, aliases); err != nil {
			s.log.Error("secret aliases could not be written", "err", err)
		}
	}
	for _, e := range set.byAlias {
		if e.warning != "" {
			s.log.Warn("a secret cannot be used", "node", e.node.ID, "why", e.warning)
		}
	}
	s.cur.Store(set)
	if s.perms != nil {
		s.perms.setSecrets(set.layer())
	}
}

// takenAliases is every alias given, to the source that holds it, and the two groups under "secret"
// that are no item's ("" holds them).
func takenAliases(a secretAliases) map[string]string {
	taken := map[string]string{aliasVault: "", aliasExt: ""}
	for source, m := range a.Aliases {
		for _, alias := range m {
			taken[alias] = source
		}
	}
	return taken
}

// skipped reports whether a source left id out of its listing because it could not read it, rather
// than because it is gone: its alias and rules stay for when it can be read again.
func (s *secretNodes) skipped(st *sourceState, id string) bool {
	if st.client == nil {
		return false
	}
	return slices.ContainsFunc(st.client.Skipped(), func(sk secret.Skipped) bool { return sk.ID == id })
}

// add puts e into the set. A node the tree would refuse is left out and logged: one bad item must not
// make the whole tree unreadable, which would deny everything.
func (set *secretSet) add(e secretEntry, log *slog.Logger) {
	if err := e.node.Validate(); err != nil {
		log.Warn("a secret is left out of the permission tree", "node", e.node.ID, "err", err)
		return
	}
	set.byAlias[e.alias] = e
	if e.binding != "" {
		set.byBinding[e.binding] = e
	}
	// A credential that points at an item is not that item: only its own value is known by what it
	// resolves from (the vault's name of a shard entry), and an item listed already keeps its place.
	if _, taken := set.byFrom[e.node.From]; e.node.From != "" && !taken &&
		(e.binding == "" || strings.HasPrefix(e.node.From, secret.VaultSourceName+":")) {
		set.byFrom[e.node.From] = e
	}
}

// rebuild publishes the nodes again from what is configured now, without a sync: after the daemon
// put an entry into the vault.
func (s *secretNodes) rebuild() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rebuildLocked()
}

// connectionReady reports whether a server's connection can use the secret of alias with url: the
// secret is there, url is a destination of it and the server's own column allows it.
func (s *secretNodes) connectionReady(server, alias string, u *url.URL) bool {
	e, ok := s.cur.Load().byAlias[alias]
	return ok && e.fits(u) && s.cellFor(permtree.Extension(server), e, u.Host) == permtree.Allow
}

// layer is the set as nodes and defaults of the tree.
func (set *secretSet) layer() secretLayer {
	var l secretLayer
	for _, alias := range sortedKeys(set.byAlias) {
		e := set.byAlias[alias]
		l.nodes = append(l.nodes, e.node)
		l.table = append(l.table, permtree.Default{Node: e.node.ID, Chat: e.chat, Agent: permtree.Off, Remote: permtree.Off, Voice: permtree.Off})
	}
	return l
}

// itemEntry is a mirrored item's node.
func (s *secretNodes) itemEntry(source, alias string, it secret.Item) secretEntry {
	if it.Type == secret.ItemSSHKey {
		return s.sshItemEntry(source, alias, it)
	}
	e := secretEntry{
		alias: alias, source: source, kind: it.Type.String(), chat: permtree.Ask, label: it.Name,
		node: permtree.Node{ID: permtree.GroupSecret + "/" + alias, From: it.Ref.String()},
	}
	for _, d := range it.Destinations {
		if d.Scheme != "" && d.Scheme != "http" && d.Scheme != "https" {
			continue // not an address a request goes to (an SSH key is sshItemEntry's)
		}
		e.dests = append(e.dests, d)
		host := strings.ToLower(d.Host)
		if d.Port != "" {
			host += ":" + d.Port
		}
		if !exactHost(host) {
			continue // an IPv6 literal or a pattern: no exact host the tree can hold
		}
		if !slices.Contains(e.node.Destinations, host) {
			e.node.Destinations = append(e.node.Destinations, host)
		}
	}
	if len(e.node.Destinations) == 0 {
		e.warning = "the item has no http(s) URI: set one in " + source + " to name its host"
	}
	e.place = func(ctx context.Context) (secret.Placed, error) {
		src, err := s.source(source)
		if err != nil {
			return secret.Placed{}, err
		}
		return secret.Place(ctx, src, it)
	}
	return e
}

// vaultEntry is the node of an entry of nocturn's own vault.
func (s *secretNodes) vaultEntry(name string, meta VaultSecret) secretEntry {
	if meta.SSHUser != "" {
		return s.vaultSSHEntry(name, meta)
	}
	e := secretEntry{
		alias: aliasVault + "/" + name, kind: secret.ItemValue.String(), chat: permtree.Ask,
		node: permtree.Node{ID: vaultNode(name), From: secret.VaultSourceName + ":" + name, Destinations: slices.Clone(meta.Destinations)},
	}
	for _, d := range meta.Destinations {
		e.dests = append(e.dests, secret.Destination{Host: d})
	}
	if len(meta.Destinations) == 0 {
		e.warning = "no destination: nocturn secret set vault/" + name + " --host <host>"
	}
	header, prefix := meta.Header, meta.Prefix
	if header == "" {
		header = "Authorization"
		if prefix == "" {
			prefix = "Bearer "
		}
	}
	vault := s.sec.vault
	e.place = func(context.Context) (secret.Placed, error) {
		v, ok := vault.Get(name)
		if !ok {
			return secret.Placed{}, fmt.Errorf("vault entry %q: %w", name, secret.ErrNotFound)
		}
		return secret.Placed{Header: header, Value: prefix + string(v), Known: [][]byte{v}}, nil
	}
	return e
}

// extEntry is the node of an extension's credential.
func (s *secretNodes) extEntry(c extCredential) secretEntry {
	e := secretEntry{
		alias: aliasExt + "/" + c.ext + "/" + c.decl.Name, kind: "credential", chat: permtree.Off, binding: c.key,
		node: permtree.Node{ID: extNode(c.ext, c.decl.Name)}, label: c.decl.Label, query: c.decl.Query != "",
	}
	switch ref, ok := s.refs[c.key]; {
	case ok:
		e.node.From = ref
	case c.key != "":
		e.node.From = secret.VaultSourceName + ":" + c.key
	}
	switch {
	case c.key == "":
		e.warning = "its host is not configured yet"
		if c.err != nil {
			e.warning += ": " + c.err.Error()
		}
	case !exactHost(c.host):
		e.warning = "it is bound to " + c.host + ", not one exact host, so the tree cannot let anything use it"
	default:
		e.node.Destinations = []string{c.host}
		e.dests = []secret.Destination{{Host: c.host}}
	}
	injector, header, prefix := s.sec.injector, c.decl.Header, c.decl.Prefix
	if c.decl.Query != "" {
		// A query credential rides only its own extension's requests, where the injector puts it into
		// the URL; named by its alias it would need a placement a header cannot give.
		e.place = func(context.Context) (secret.Placed, error) {
			return secret.Placed{}, fmt.Errorf("%s is put into the query of %s's own requests and cannot be named with as", e.alias, c.ext)
		}
		return e
	}
	e.place = func(ctx context.Context) (secret.Placed, error) {
		v, err := injector.Value(ctx, c.key) // through its resolver: an OAuth token refreshes
		if err != nil {
			return secret.Placed{}, err
		}
		return secret.Placed{Header: header, Value: prefix + string(v), Known: [][]byte{v}}, nil
	}
	return e
}

// exactHost reports whether h can be a secret's destination in the tree: one host, no pattern, no
// space or control character.
func exactHost(h string) bool {
	if h == "" || strings.ContainsAny(h, "*?[]/") {
		return false
	}
	for _, r := range h {
		if r <= ' ' || r == 0x7f {
			return false
		}
	}
	return true
}

// fits reports whether u may carry the entry's material: its host is a destination, and where the
// destination's URI named a scheme, it is that scheme. The tree checks the host again.
func (e secretEntry) fits(u *url.URL) bool {
	for _, d := range e.dests {
		host := d.Host
		if d.Port != "" {
			host += ":" + d.Port
		}
		if strings.EqualFold(host, u.Host) && (d.Scheme == "" || d.Scheme == u.Scheme) {
			return true
		}
	}
	return false
}

var _ egress.Secrets = (*secretNodes)(nil)

// Use puts the secret alias names into a request, once the permission tree lets the call use it with
// the request's host: a tool call asks the tree in the column of whoever it is for (and of the
// extension whose code makes it), a connection only in its own extension's, and only Allow passes
// there. The value is resolved host-side, at this moment, and never returned to the caller.
func (s *secretNodes) Use(ctx context.Context, use egress.SecretUse) (secret.Placed, error) {
	e, ok := s.cur.Load().byAlias[use.Alias]
	if !ok {
		return secret.Placed{}, fmt.Errorf("no secret %q (secret_list names the ones there are)", use.Alias)
	}
	if e.ssh != nil {
		return secret.Placed{}, fmt.Errorf("secret %q is an SSH key: it logs in with ssh_exec and rides no request", use.Alias)
	}
	if !e.fits(use.URL) {
		return secret.Placed{}, fmt.Errorf("%s is not a destination of secret %q", use.URL.Host, use.Alias)
	}
	if use.Connection {
		owner, _ := secret.OwnerOf(ctx)
		name, ok := strings.CutPrefix(owner, "ext:")
		if !ok {
			return secret.Placed{}, errors.New("a connection's secret without an extension it belongs to")
		}
		if c := s.cellFor(permtree.Extension(name), e, use.URL.Host); c != permtree.Allow {
			return secret.Placed{}, fmt.Errorf("the permission tree does not let %s use secret %q (%s)", name, use.Alias, c)
		}
	} else if err := gate.Check(ctx, gate.Action{Kind: secret.UseKind, Target: secretTarget(use.Alias, use.URL.Host)}); err != nil {
		return secret.Placed{}, err
	}
	return e.place(ctx)
}

// permit is the injector's check of an extension's credential: the extension's own column must allow
// it on the credential's node, with the request's host.
func (s *secretNodes) permit(_ context.Context, owner string, b secret.Binding, host string) error {
	name, ok := strings.CutPrefix(owner, "ext:")
	if !ok {
		return fmt.Errorf("owner %q is no extension", owner)
	}
	e, ok := s.cur.Load().byBinding[b.Secret]
	if !ok {
		return fmt.Errorf("credential %q has no node in the permission tree", b.Secret)
	}
	if c := s.cellFor(permtree.Extension(name), e, host); c != permtree.Allow {
		return fmt.Errorf("the permission tree does not let %s's own code use %s (%s)", name, e.node.ID, c)
	}
	return nil
}

// cellFor is h's cell on e's node for host, Off when the tree cannot be read.
func (s *secretNodes) cellFor(h permtree.Holder, e secretEntry, host string) permtree.Cell {
	if s.perms == nil {
		return permtree.Off
	}
	st := s.perms.cur.Load()
	if st.tree == nil {
		return permtree.Off
	}
	return st.tree.Decide(h, e.node.ID, []string{host}, time.Now())
}

// secretTarget is the Target of a secret's gate check: its alias and the host it would go to.
func secretTarget(alias, host string) string { return alias + "@" + host }

// cutSecretTarget splits a secret check's Target back into the node and the host.
func cutSecretTarget(target string) (node, host string, ok bool) {
	i := strings.LastIndex(target, "@")
	if i <= 0 || i == len(target)-1 {
		return "", "", false
	}
	return permtree.GroupSecret + "/" + target[:i], target[i+1:], true
}

// listTool is secret_list: the aliases, types and destinations of the secrets the holder on the call
// may name. Never a value, a username or a note.
func (s *secretNodes) listTool() (agentkit.Tool, error) {
	return agentkit.NewTool(toolSecretList,
		"List the secrets you may use, each with its type, the password store it is in and the hosts it may be sent to: pass the alias as `as` to http_read or http_write to authenticate a request, or an ssh-key's to ssh_exec to log in to one of its hosts. You never see a value.",
		func(ctx context.Context, _ string) (string, error) {
			h, ok := permtree.HolderOf(ctx)
			if !ok || s.perms == nil {
				return "", errors.New("no holder on the call")
			}
			st := s.perms.cur.Load()
			if st.tree == nil {
				return "[]", nil
			}
			now := time.Now()
			ext, underExt := permtree.ExtensionOf(ctx)
			set := s.cur.Load()
			type row struct {
				Alias string `json:"alias"`
				Type  string `json:"type"`
				// Source names the store a mirrored item is in, so two items of one name that two
				// sources hold can be told apart; absent for the vault's and the extensions'.
				Source       string   `json:"source,omitempty"`
				Destinations []string `json:"destinations"`
			}
			out := []row{}
			for _, n := range st.tree.Offered(h, now) {
				if !n.Secret() || (underExt && !st.tree.Offers(ext, n.ID, now)) {
					continue
				}
				alias := strings.TrimPrefix(n.ID, permtree.GroupSecret+"/")
				e, ok := set.byAlias[alias]
				if !ok {
					continue
				}
				out = append(out, row{Alias: alias, Type: e.kind, Source: e.source, Destinations: slices.Clone(n.Destinations)})
			}
			data, err := json.Marshal(out)
			return string(data), err
		},
		agentkit.WithSchema(agentkit.Object()),
	)
}

// slug makes an alias of an item's name: lower-case letters and digits, hyphens between words.
func slug(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
			continue
		}
		dash = true
	}
	s := b.String()
	if len(s) > 48 {
		s = strings.TrimRight(s[:48], "-")
	}
	if s == "" {
		return "item"
	}
	return s
}

// aliasFor is the alias a new item of source gets, from base (its slugged name), unique among taken
// (alias → the source holding it): base when it is free; base with the source's name when another
// source's item holds it ("router-office"), so the name says where the second one is; and the first
// free numeric suffix after that ("-2", "-3" …), which is also how two items of one source part.
func aliasFor(base, source string, taken map[string]string) string {
	if _, ok := taken[base]; !ok {
		return base
	}
	if holder := taken[base]; holder != "" && holder != source {
		if a := base + "-" + source; !isTaken(taken, a) {
			return a
		}
		base += "-" + source
	}
	for i := 2; ; i++ {
		if a := fmt.Sprintf("%s-%d", base, i); !isTaken(taken, a) {
			return a
		}
	}
}

func isTaken(taken map[string]string, alias string) bool {
	_, ok := taken[alias]
	return ok
}

// SyncSecrets unlocks and syncs every secret source now and publishes the nodes, whatever the time
// since the last sync. The daemon does this at start and then periodically (StartAgents).
func (w *Workspace) SyncSecrets(ctx context.Context) { w.named.Sync(ctx, true) }

// grantConnectionSecret gives a server that names a secret its own column's Allow on it: declaring
// the server is the owner choosing what it connects with. A server written into its folder by hand
// gets nothing, and its handshake says the tree refuses the secret until the owner allows it.
func (e *Extensions) grantConnectionSecret(srv mcp.Server) error {
	if srv.Secret == "" || e.perms == nil {
		return nil
	}
	r := permtree.Rule{
		Node: permtree.GroupSecret + "/" + srv.Secret, Holder: permtree.Extension(srv.Name),
		Cell: permtree.Allow, Source: permtree.InstalledWith(srv.Name),
	}
	if err := e.perms.set(r); err != nil {
		return fmt.Errorf("let %s use secret %q: %w", srv.Name, srv.Secret, err)
	}
	return nil
}

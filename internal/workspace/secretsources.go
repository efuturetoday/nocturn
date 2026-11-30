package workspace

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
)

// This file is a workspace's secret sources as the daemon runs them for a surface: how each fares, and
// adding, removing and syncing one while the daemon runs. Adding and removing take the same steps as
// `nocturn secret source` (secretconfig.go); what differs is only that the daemon applies them to its
// running state at once instead of at its next reload.

// SourceState is how a configured source fares.
type SourceState string

const (
	// SourceConnected is unlocked and synced: its items are nodes of the tree.
	SourceConnected SourceState = "connected"
	// SourceLocked has not been unlocked: not tried yet, its credentials missing, the vault locked,
	// or a master password that does not open the account's keys.
	SourceLocked SourceState = "locked"
	// SourceRejected is a source whose server refused the API key.
	SourceRejected SourceState = "rejected"
	// SourceFailed is any other failure: the server unreachable, an answer that does not parse, a
	// sync that failed while its last listing stands.
	SourceFailed SourceState = "error"
)

// SkippedItem is an item of a source's collection that could not be read, and why.
type SkippedItem struct {
	ID     string
	Reason string
}

// sourceReport is how one source fared, as the last sync left it.
type sourceReport struct {
	cfg     SecretSource
	state   SourceState
	reason  string
	synced  time.Time
	items   int
	skipped []SkippedItem
	syncing bool
}

// SourceReport is a configured source as the daemon runs it: its settings, which credentials the
// vault holds (never their values), and how it fares. Nothing in it is secret.
type SourceReport struct {
	SourceStatus
	State SourceState
	// Reason is why it is not connected, its credentials taken out; "" when it is.
	Reason string
	// Synced is when its items were last listed or found unchanged; zero before the first sync.
	Synced time.Time
	// Items is how many items its last listing had.
	Items int
	// Skipped is the items it could not read, which keep their names and rules until it can.
	Skipped []SkippedItem
	// Syncing is set while a sync of it is talking to its server.
	Syncing bool
}

// publishReports makes how each source fares what SecretSources reads. Callers hold mu.
func (s *secretNodes) publishReports() {
	m := make(map[string]sourceReport, len(s.sources))
	for name, st := range s.sources {
		r := sourceReport{
			cfg: st.cfg, state: st.state, reason: st.reason, synced: st.synced,
			items: len(st.items), syncing: st.syncing,
		}
		if st.client != nil {
			for _, sk := range st.client.Skipped() {
				r.skipped = append(r.skipped, SkippedItem{ID: sk.ID, Reason: s.scrub(st.cfg, sk.Err)})
			}
		}
		m[name] = r
	}
	s.reports.Store(&m)
}

// renew makes the next sync open name afresh, with the credentials the vault holds now: replacing a
// source is how its credentials are replaced, and a client still open with the old ones would keep
// them.
func (s *secretNodes) renew(name string) {
	s.renewMu.Lock()
	defer s.renewMu.Unlock()
	if s.renewed == nil {
		s.renewed = map[string]bool{}
	}
	s.renewed[name] = true
}

// takeRenewed reports whether name was renewed since the last sync, and forgets it.
func (s *secretNodes) takeRenewed(name string) bool {
	s.renewMu.Lock()
	defer s.renewMu.Unlock()
	was := s.renewed[name]
	delete(s.renewed, name)
	return was
}

// forget drops a removed source from the running state: its keys and its nodes, and its aliases when
// freeAliases (the rules on them are gone; otherwise they stay taken, so no rule passes to another item).
func (s *secretNodes) forget(name string, freeAliases bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st, ok := s.sources[name]; ok {
		if st.client != nil {
			st.client.Lock()
		}
		delete(s.sources, name)
	}
	var err error
	if freeAliases {
		err = forgetSourceAliases(s.dir, name)
	}
	s.publishClients()
	s.rebuildLocked()
	s.publishReports()
	return err
}

// SecretSources lists the configured sources and how each fares. It does not wait for a sync that is
// running: what that sync finds is in the next listing.
func (w *Workspace) SecretSources() ([]SourceReport, error) {
	list, err := SecretSources(w.dir, w.sec.vault)
	if err != nil {
		return nil, err
	}
	var reports map[string]sourceReport
	if m := w.named.reports.Load(); m != nil {
		reports = *m
	}
	out := make([]SourceReport, 0, len(list))
	for _, st := range list {
		r := SourceReport{SourceStatus: st, State: SourceLocked, Reason: "not unlocked yet"}
		if !st.Complete() {
			r.Reason = "its credentials are incomplete: add the source again"
		}
		if rep, ok := reports[st.Name]; ok && rep.cfg.equal(st.SecretSource) {
			r.State, r.Reason, r.Synced, r.Items, r.Syncing = rep.state, rep.reason, rep.synced, rep.items, rep.syncing
			r.Skipped = slices.Clone(rep.skipped)
		}
		out = append(out, r)
	}
	return out, nil
}

// AddSecretSource configures a source as `nocturn secret source add` does, through the daemon's own
// vault (change: a new name, or replacing the source of that name), and marks it to be opened afresh.
// SyncSecretSource unlocks it; until then it is locked.
func (w *Workspace) AddSecretSource(src SecretSource, creds SourceCredentials, change SourceChange) error {
	if w.sec.vault == nil {
		return errors.New("the vault is locked: the daemon runs without its passphrase, so it cannot store credentials")
	}
	w.named.edit.Lock()
	defer w.named.edit.Unlock()
	if err := AddSecretSource(w.dir, w.sec.vault, src, creds, change); err != nil {
		return err
	}
	w.named.renew(src.Name)
	return nil
}

// RemoveSecretSource forgets a source as `nocturn secret source remove` does, and drops it from the
// running daemon at once: its keys, the nodes of its items and every rule on them, then their aliases.
// The other sources keep theirs.
func (w *Workspace) RemoveSecretSource(name string) error {
	if w.sec.vault == nil {
		return errors.New("the vault is locked: the daemon runs without its passphrase, so it cannot change credentials")
	}
	w.named.edit.Lock()
	defer w.named.edit.Unlock()
	nodes, err := unconfigureSource(w.dir, w.sec.vault, name)
	if err != nil {
		return err
	}
	_, dropErr := w.perms.dropNodes(nodes)
	if err := w.named.forget(name, dropErr == nil); err != nil {
		return err
	}
	if dropErr != nil {
		return fmt.Errorf("the source is gone, but the rules on its items could not be dropped (their names stay taken): %w", dropErr)
	}
	return nil
}

// SyncSecretSource unlocks the source of a name if it is locked and syncs it now, whatever the time
// since its last sync, and publishes the nodes. How it fared is in SecretSources.
func (w *Workspace) SyncSecretSource(ctx context.Context, name string) error {
	cfg, err := readSecretsConfig(w.dir)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(cfg.Sources, func(s SecretSource) bool { return s.Name == name }) {
		return fmt.Errorf("no secret source %q", name)
	}
	w.named.sync(ctx, func(n string) bool { return n == name })
	return nil
}

// Redact is text with every one of the credentials taken out, for an error or a log line about an
// add that was handed them.
func (c SourceCredentials) Redact(text string) string {
	for _, k := range sortedKeys(c) {
		text = redactValue(text, c[k])
	}
	return text
}

// redactValue is text with value taken out, as it is written and as a URL or a form carries it, in
// any case: a server may quote an email lower-cased.
func redactValue(text, value string) string {
	if value == "" {
		return text
	}
	for _, v := range []string{value, url.QueryEscape(value), url.PathEscape(value)} {
		text = replaceFold(text, v, "[redacted]")
	}
	return text
}

// replaceFold replaces every occurrence of old in s, compared without case, with repl.
func replaceFold(s, old, repl string) string {
	lower, low := strings.ToLower(s), strings.ToLower(old)
	if len(lower) != len(s) || len(low) != len(old) {
		// A case mapping that changes the length cannot index s; the exact match is the most there is.
		return strings.ReplaceAll(s, old, repl)
	}
	var b strings.Builder
	for {
		i := strings.Index(lower, low)
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:i])
		b.WriteString(repl)
		s, lower = s[i+len(old):], lower[i+len(old):]
	}
}

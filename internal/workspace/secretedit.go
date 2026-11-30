package workspace

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/secret/provider"
)

// This file is editing a configured source without its credentials: its name, its settings and its
// sync interval. The credentials stay in the vault (under the new name, when it is renamed); only a
// setting its provider pins to them (a Vaultwarden's server) needs them again, which is a replace
// (AddSecretSource, ReplaceSource).

// SourceEdit is a change to a configured source that carries no credential. A nil field, and a
// setting it does not name, is left as it is; a setting set to "" clears it.
type SourceEdit struct {
	// Name renames the source. Its credentials, its aliases (and with them every rule on its items)
	// and the credentials that reference its items (`--ref <name>:<item>`) follow it.
	Name *string
	// Settings are the settings changed, by their provider's names. One the provider pins to the
	// credentials is refused when it differs: they were issued for it, so a new one is a replace.
	Settings map[string]string
	Sync     *string
}

// apply is src with the edit made, and whether anything changed.
func (e SourceEdit) apply(src SecretSource) (SecretSource, bool, error) {
	p, ok := provider.Lookup(src.Type)
	if !ok {
		return src, false, fmt.Errorf("unknown source type %q", src.Type)
	}
	out := src
	out.Settings = maps.Clone(src.Settings)
	if out.Settings == nil {
		out.Settings = map[string]string{}
	}
	for key, v := range e.Settings {
		v = strings.TrimSpace(v)
		if p.IsPinned(key) && v != src.Settings[key] {
			what := p.Settings.Properties[key].Title
			if what == "" {
				what = key
			}
			return src, false, fmt.Errorf("a new %s needs the credentials again: replace the source's credentials instead", strings.ToLower(what))
		}
		out.Settings[key] = v
	}
	if e.Name != nil {
		out.Name = *e.Name
	}
	if e.Sync != nil {
		out.Sync = *e.Sync
	}
	out = out.normalized()
	if _, err := out.validate(); err != nil {
		return src, false, err
	}
	return out, !out.equal(src), nil
}

// UpdateSecretSource edits the source of a name as edit says, without its credentials, and reports
// the name it has after. A rename moves its credentials in the vault, its aliases (so every rule on its
// items stays where it was) and the references extensions' credentials hold to its items; it is
// refused onto a name that is configured, or that a former source's aliases still hold. master and
// wsName open the extensions' shards for those references. A running daemon does the same with
// Workspace.UpdateSecretSource, and opens the source afresh.
//
// The steps are ordered so that a daemon reading the files between any two of them finds the source
// whole under one of its names, never under a name without its aliases: the aliases and the
// credentials are copied to the new name before secrets.json says it, and taken from the old one only
// after.
func UpdateSecretSource(wsDir, wsName string, master *secret.Master, vault *secret.Vault, name string, edit SourceEdit) (string, error) {
	if vault == nil {
		return "", errors.New("the vault is locked")
	}
	cfg, err := readSecretsConfig(wsDir)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(cfg.Sources, func(s SecretSource) bool { return s.Name == name })
	if i < 0 {
		return "", fmt.Errorf("no secret source %q", name)
	}
	next, changed, err := edit.apply(cfg.Sources[i])
	if err != nil {
		return "", err
	}
	if !changed {
		return name, nil
	}
	renamed := next.Name != name
	aliases, err := readSecretAliases(wsDir)
	if err != nil {
		return "", err
	}
	if renamed {
		if slices.ContainsFunc(cfg.Sources, func(s SecretSource) bool { return s.Name == next.Name }) {
			return "", fmt.Errorf("a source named %q is configured already", next.Name)
		}
		if len(aliases.Aliases[next.Name]) > 0 {
			return "", fmt.Errorf("names of a former source %q still stand, with any rules on them: nocturn secret source remove %s drops them", next.Name, next.Name)
		}
		if master == nil {
			return "", errors.New("the vault is locked")
		}
		if mine, ok := aliases.Aliases[name]; ok {
			aliases.Aliases[next.Name] = mine
			if err := writeSecretAliases(wsDir, aliases); err != nil {
				return "", err
			}
		}
		for _, key := range sourceKeys(vault, name) {
			field := strings.TrimPrefix(key, sourceKey(name, ""))
			if v, ok := vault.Get(key); ok {
				if err := vault.Set(sourceKey(next.Name, field), v); err != nil {
					return "", fmt.Errorf("move the source's %s: %w", field, err)
				}
			}
		}
	}
	cfg.Sources[i] = next
	if err := writeSecretsConfig(wsDir, cfg); err != nil {
		return "", err
	}
	if !renamed {
		return name, nil
	}
	if err := repointRefs(master, wsDir, wsName, name, next.Name); err != nil {
		return next.Name, fmt.Errorf("the source is renamed, but references to its items could not all be changed: %w", err)
	}
	for _, key := range sourceKeys(vault, name) {
		if err := vault.Delete(key); err != nil {
			return next.Name, err
		}
	}
	return next.Name, forgetSourceAliases(wsDir, name)
}

// repointRefs makes every extension credential that references an item of the source from reference
// one of to.
func repointRefs(master *secret.Master, wsDir, wsName, from, to string) error {
	entries, err := os.ReadDir(filepath.Join(wsDir, extension.Dir))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range entries {
		rel := extension.Dir + "/" + e.Name()
		if !e.IsDir() || !extension.ValidName(e.Name()) {
			continue
		}
		if _, err := os.Stat(secret.ShardPath(wsDir, rel)); err != nil {
			continue // no shard, no reference
		}
		shard, err := secret.OpenShard(master, wsDir, wsName, rel)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", e.Name(), err))
			continue
		}
		for _, key := range shard.Store().Names() {
			if !strings.HasSuffix(key, CredentialRefSuffix) {
				continue
			}
			raw, _ := shard.Get(key)
			ref, err := secret.ParseRef(string(raw))
			if err != nil || ref.Source != from {
				continue
			}
			ref.Source = to
			if err := shard.Set(key, []byte(ref.String())); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", e.Name(), err))
			}
		}
	}
	return errors.Join(errs...)
}

// UpdateSecretSource edits a source as `nocturn secret source set` does and opens it afresh at its
// next sync (SyncSecretSource now), and reports its name after. It holds the sync lock while the files
// change, so no sync finds the source between its two names.
func (w *Workspace) UpdateSecretSource(name string, edit SourceEdit) (string, error) {
	if w.sec.vault == nil {
		return "", errors.New("the vault is locked: the daemon runs without its passphrase, so it cannot move credentials")
	}
	w.named.edit.Lock()
	defer w.named.edit.Unlock()
	s := w.named
	s.mu.Lock()
	defer s.mu.Unlock()
	now, err := UpdateSecretSource(w.dir, s.name, w.sec.master, w.sec.vault, name, edit)
	if now == "" {
		return "", err
	}
	if now != name {
		if st, ok := s.sources[name]; ok {
			if st.client != nil {
				st.client.Lock()
			}
			delete(s.sources, name)
		}
		s.pointAtSources()
		s.publishClients()
		s.rebuildLocked()
		s.publishReports()
	}
	s.renew(now)
	return now, err
}

package workspace

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/plugin"
	"github.com/efuturetoday/nocturn/internal/secret"
)

// This file is a plugin's settings and credentials as a device edits them: the same stores
// `nocturn config` and `nocturn secret set` write (the extension's config.json, the shard beside its
// folder), validated the same way, and the reload that makes the injector and the plugin's code see
// the new values. A credential's value goes in and never comes back out: a surface learns only
// whether one is stored.

// maxCredentialBytes bounds a credential value a device sends.
const maxCredentialBytes = 64 << 10

// PluginSettings is one plugin's settings form, its stored values, and its credentials by name.
type PluginSettings struct {
	Plugin string
	// Schema is the manifest's settings form, nil when it declares none.
	Schema json.RawMessage
	// Values are the stored config values (config.json): the settings and any config entry. Never a
	// credential.
	Values extension.Values
	// Credentials are the declared credentials, whether each has a value (or a reference) stored.
	Credentials []PluginCredential
	// Missing names the required settings and the credentials not supplied yet.
	Missing []string
}

// PluginCredential is one declared credential as a surface shows it: never its value.
type PluginCredential struct {
	Name  string
	Label string
	Host  string // the host it rides to, "" while its host's config is not set
	Set   bool   // a value or a reference is stored
	// Secret is the alias of the secret of the tree its reference points at, "" when it holds a value
	// or points at nothing the tree has.
	Secret string
}

// PluginConfig is a change of one plugin's settings and credentials. Values, when not nil, replace the
// stored config values; Secrets are written into the extension's shard by credential name; Forget
// names the credentials whose value and reference are removed.
type PluginConfig struct {
	Values  extension.Values
	Secrets map[string]string
	Forget  []string
}

// PluginSettings is the named plugin's settings as they are stored now.
func (w *Workspace) PluginSettings(name string) (PluginSettings, error) {
	m, err := w.installedPlugin(name)
	if err != nil {
		return PluginSettings{}, err
	}
	decl, values, err := DeclOf(w.dir, name)
	if err != nil {
		return PluginSettings{}, err
	}
	return w.pluginSettings(m, decl, values), nil
}

// ConfigurePlugin validates a change of the named plugin's settings and credentials whole, writes it
// (config.json, then the shard), and reloads, so the injector and the plugin's code have the new
// values. A locked vault refuses a credential change; nothing is written when any part is refused.
// No error names a credential's value.
func (w *Workspace) ConfigurePlugin(name string, change PluginConfig) (PluginSettings, error) {
	w.settingsMu.Lock()
	defer w.settingsMu.Unlock()
	m, err := w.installedPlugin(name)
	if err != nil {
		return PluginSettings{}, err
	}
	decl, values, err := DeclOf(w.dir, name)
	if err != nil {
		return PluginSettings{}, err
	}
	if change.Values != nil {
		if err := checkSettings(m, decl, change.Values); err != nil {
			return PluginSettings{}, err
		}
		values = change.Values
	}
	secrets, err := checkCredentials(m, decl, change)
	if err != nil {
		return PluginSettings{}, err
	}
	if (len(secrets) > 0 || len(change.Forget) > 0) && w.sec.master == nil {
		return PluginSettings{}, errors.New("the vault is locked (no master passphrase): a credential cannot be stored or removed")
	}
	// The keys carry the credential's host, which may come from the config being written: checked
	// here, before anything is written, and resolved again from the written config by SetCredential.
	if _, err := decl.Keys(extension.Owner(name), values); err != nil {
		return PluginSettings{}, fmt.Errorf("%s: %w", name, err)
	}
	if change.Values != nil {
		if err := SetConfig(w.dir, name, change.Values); err != nil {
			return PluginSettings{}, err
		}
	}
	for _, cred := range slices.Sorted(maps.Keys(secrets)) {
		if _, err := SetCredential(w.sec.master, w.dir, w.name, name+"/"+cred, CredentialValue{Value: secrets[cred]}); err != nil {
			return PluginSettings{}, fmt.Errorf("credential %s: %w", cred, err)
		}
	}
	for _, cred := range change.Forget {
		if _, err := RemoveCredential(w.sec.master, w.dir, w.name, name+"/"+cred); err != nil {
			return PluginSettings{}, fmt.Errorf("credential %s: %w", cred, err)
		}
	}
	w.log.Info("configured a plugin", "plugin", name, "values", change.Values != nil,
		"credentials", slices.Sorted(maps.Keys(secrets)), "forgot", change.Forget)
	if err := w.Reload(); err != nil {
		return PluginSettings{}, fmt.Errorf("stored, but the workspace did not reload: %w", err)
	}
	return w.PluginSettings(name)
}

// installedPlugin is the manifest of a plugin the current discovery pass loaded.
func (w *Workspace) installedPlugin(name string) (plugin.Manifest, error) {
	for _, p := range w.snapshot().plugins {
		if p.Name() == name {
			return p.Manifest(), nil
		}
	}
	return plugin.Manifest{}, fmt.Errorf("no plugin %q in this workspace", name)
}

// pluginSettings reads what a surface shows of a plugin's settings: the values as stored, and which
// credential has something stored, never what.
func (w *Workspace) pluginSettings(m plugin.Manifest, decl extension.Decl, values extension.Values) PluginSettings {
	out := PluginSettings{Plugin: m.Name, Values: values, Credentials: []PluginCredential{}}
	if out.Values == nil {
		out.Values = extension.Values{}
	}
	if len(bytes.TrimSpace(m.Settings)) > 0 {
		out.Schema = m.Settings
	}
	var shard *secret.Vault
	if w.sec.master != nil {
		shard, _ = secret.OpenShard(w.sec.master, w.dir, w.name, extension.Dir+"/"+m.Name)
	}
	keys, _ := decl.Keys(extension.Owner(m.Name), values)
	held := map[string]bool{}
	for _, c := range decl.Credentials {
		pc := PluginCredential{Name: c.Name, Label: c.Label}
		if host, err := decl.ResolveHostFor(c, values); err == nil {
			pc.Host = host
		}
		if key, ok := keys[c.Name]; ok && shard != nil {
			_, value := shard.Get(key)
			ref, hasRef := shard.Get(key + CredentialRefSuffix)
			pc.Set = value || hasRef
			if e, ok := w.named.cur.Load().byFrom[string(ref)]; hasRef && ok {
				pc.Secret = e.alias
			}
		}
		held[c.Name] = pc.Set
		out.Credentials = append(out.Credentials, pc)
	}
	config, creds := decl.Missing(values, held)
	out.Missing = append(config, creds...)
	return out
}

// checkSettings validates values as a whole: against the settings form (its bounds and its enums) and
// against the declaration's config entries, which hold the settings too.
func checkSettings(m plugin.Manifest, decl extension.Decl, values extension.Values) error {
	if len(decl.Config) == 0 {
		return fmt.Errorf("%s declares no settings", m.Name)
	}
	schema, err := m.SettingsSchema()
	if err != nil {
		return err
	}
	if schema != nil {
		settings := map[string]string{}
		for name, v := range values {
			if _, ok := schema.Properties[name]; ok {
				settings[name] = v
			}
		}
		if err := schema.Check(settings); err != nil {
			return fmt.Errorf("settings: %w", err)
		}
	}
	return decl.ValidateValues(values)
}

// checkCredentials validates a change's credentials: each one declared, an OAuth token never typed in,
// a value neither empty nor too long, none both set and forgotten. It returns the values to store.
func checkCredentials(m plugin.Manifest, decl extension.Decl, change PluginConfig) (map[string][]byte, error) {
	declared := func(name string) bool {
		return slices.ContainsFunc(decl.Credentials, func(c extension.CredentialDecl) bool { return c.Name == name })
	}
	out := make(map[string][]byte, len(change.Secrets))
	for name, v := range change.Secrets {
		value := []byte(strings.TrimRight(v, "\r\n"))
		switch {
		case !declared(name):
			return nil, fmt.Errorf("%s declares no credential %q", m.Name, name)
		case isOAuth(m, name):
			return nil, fmt.Errorf("credential %s is stored by signing in (nocturn auth %s), not typed in", name, m.Name)
		case len(value) == 0:
			return nil, fmt.Errorf("credential %s: an empty value", name)
		case len(value) > maxCredentialBytes:
			return nil, fmt.Errorf("credential %s: longer than %d bytes", name, maxCredentialBytes)
		case slices.Contains(change.Forget, name):
			return nil, fmt.Errorf("credential %s is both set and forgotten", name)
		}
		out[name] = value
	}
	for _, name := range change.Forget {
		if !declared(name) {
			return nil, fmt.Errorf("%s declares no credential %q", m.Name, name)
		}
	}
	return out, nil
}

// isOAuth reports whether the plugin's credential of that name is an OAuth token.
func isOAuth(m plugin.Manifest, name string) bool {
	return slices.ContainsFunc(m.OAuth, func(o plugin.OAuthDecl) bool { return o.Name == name })
}

// Package provider is the registry of the kinds of password store nocturn can mirror into a
// workspace's permission tree (ADR-28): one file per provider, and one line in registry.
//
// A provider declares what a source of it is configured with as two forms of the shared form schema
// (internal/form): its settings, which say where the store is and what nocturn reads of it and are
// nothing secret, and its credentials, which log nocturn in. A surface draws both from the
// declaration (the app asks for them with secretsource.providers); the workspace checks what comes
// back against them, keeps the settings in secrets.json and each credential as its own entry of the
// workspace vault, and hands both to Open. The credentials travel only over a private connection
// (serve's privateTransport), where the home network counts as private; the settings anywhere.
//
// Nothing outside this package names a provider: a new one is a file with its Provider and a line in
// registry, and no app code.
package provider

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/efuturetoday/nocturn/internal/form"
	"github.com/efuturetoday/nocturn/internal/secret"
)

// Provider is one kind of password store.
type Provider struct {
	// Type names it in secrets.json, on the wire and on the command line: "bitwarden".
	Type string
	// Title is what people call it ("Vaultwarden"); Description says in one line what a source of it
	// is.
	Title       string
	Description string
	// Settings is the form a source of it is configured with, nothing secret in it.
	Settings form.Schema
	// Credentials is the form of what logs nocturn in, each its own vault entry under its property's
	// name. Every one is required, and none is ever read back out.
	Credentials form.Schema
	// Pinned names the settings the credentials were issued for: changing one needs them again, so an
	// edit without them refuses it.
	Pinned []string
	// NameFrom names the settings a source's default name is made of, in order: a uri setting gives
	// its host's first label, any other its text.
	NameFrom []string
	// Check refuses settings the form cannot (a server that would carry the credentials in clear); nil
	// checks nothing beyond the form.
	Check func(settings map[string]string) error
	// Open unlocks a source and syncs it once. Its errors wrap secret.ErrSourceLocked when the keys
	// did not open and secret.ErrSourceRejected when the server refused the credentials.
	Open func(ctx context.Context, o Opening) (secret.Mirror, error)
}

// Opening is what a provider is handed to open one source.
type Opening struct {
	// Name is the source's name: the prefix of its items' references ("<name>:<item>").
	Name string
	// Settings and Credentials are the source's values, checked against the provider's forms.
	Settings    map[string]string
	Credentials map[string]string
	Log         *slog.Logger
}

// registry is every provider, in the order a surface offers them.
var registry = []Provider{
	bitwarden,
}

// All lists the providers, in the order a surface offers them.
func All() []Provider { return slices.Clone(registry) }

// Lookup is the provider of a type.
func Lookup(typ string) (Provider, bool) {
	i := slices.IndexFunc(registry, func(p Provider) bool { return p.Type == typ })
	if i < 0 {
		return Provider{}, false
	}
	return registry[i], true
}

// Types names the providers, for an error that says which there are.
func Types() []string {
	out := make([]string, len(registry))
	for i, p := range registry {
		out[i] = p.Type
	}
	return out
}

// CredentialNames lists the provider's credentials in the order a surface asks for them.
func (p Provider) CredentialNames() []string { return p.Credentials.Ordered() }

// CheckSettings refuses settings its form or its own check would.
func (p Provider) CheckSettings(settings map[string]string) error {
	if err := p.Settings.Check(settings); err != nil {
		return err
	}
	if p.Check != nil {
		return p.Check(settings)
	}
	return nil
}

// CheckCredentials refuses credentials that are not exactly the declared ones, each with a value.
func (p Provider) CheckCredentials(creds map[string]string) error {
	var errs []error
	for _, name := range p.CredentialNames() {
		if creds[name] == "" {
			errs = append(errs, fmt.Errorf("%s is required", title(p.Credentials, name)))
		}
	}
	for name := range creds {
		if _, ok := p.Credentials.Properties[name]; !ok {
			errs = append(errs, fmt.Errorf("%q is no credential of %s", name, p.Title))
		}
	}
	return errors.Join(errs...)
}

// IsPinned reports whether a setting can change only with the credentials.
func (p Provider) IsPinned(setting string) bool { return slices.Contains(p.Pinned, setting) }

// validate refuses a declaration a surface could not draw or the workspace could not keep.
func (p Provider) validate() error {
	var errs []error
	if p.Type == "" || p.Title == "" || p.Open == nil {
		errs = append(errs, errors.New("a type, a title and an opener are required"))
	}
	if err := p.Settings.Validate(); err != nil {
		errs = append(errs, fmt.Errorf("settings: %w", err))
	}
	if err := p.Credentials.Validate(); err != nil {
		errs = append(errs, fmt.Errorf("credentials: %w", err))
	}
	for _, name := range []string{"name", "sync"} {
		if _, ok := p.Settings.Properties[name]; ok {
			errs = append(errs, fmt.Errorf("a setting may not be called %q: every source has one of its own", name))
		}
	}
	for _, name := range p.Credentials.Names() {
		if !p.Credentials.IsRequired(name) {
			errs = append(errs, fmt.Errorf("credential %q is not required: every credential is", name))
		}
		if _, ok := p.Settings.Properties[name]; ok {
			errs = append(errs, fmt.Errorf("%q is both a setting and a credential", name))
		}
	}
	for _, name := range append(slices.Clone(p.Pinned), p.NameFrom...) {
		if _, ok := p.Settings.Properties[name]; !ok {
			errs = append(errs, fmt.Errorf("%q is no setting", name))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("provider %q: %w", p.Type, errors.Join(errs...))
	}
	return nil
}

func title(s form.Schema, name string) string {
	if t := s.Properties[name].Title; t != "" {
		return t
	}
	return name
}

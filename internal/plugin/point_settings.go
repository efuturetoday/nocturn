package plugin

import (
	"errors"
	"fmt"
	"slices"

	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/form"
)

// settingsPoint is "settings": a form (internal/form) a person fills in. Its values are the
// extension's config.json, the store `nocturn config` writes; each property becomes a config entry of
// its type, and the plugin's code is handed the values typed, with their defaults.
type settingsPoint struct{}

var _ configPoint = (*settingsPoint)(nil)

func (settingsPoint) Name() string { return "settings" }

func (settingsPoint) Validate(m Manifest) error {
	_, err := m.SettingsConfig()
	return err
}

func (settingsPoint) Config(m Manifest) ([]extension.ConfigDecl, error) { return m.SettingsConfig() }

// SettingsSchema is the plugin's settings form, nil when it declares none.
func (m Manifest) SettingsSchema() (*form.Schema, error) {
	s, err := form.Parse(m.Settings)
	if err != nil {
		return nil, fmt.Errorf("settings: %w", err)
	}
	return s, nil
}

// SettingsConfig is the settings as config entries of the extension's declaration: one store, one
// validation, one `nocturn config`. A setting is typed, as every config value is — a free-text string
// would be the prompt-injection channel config refuses — and its name may not be a config's too.
func (m Manifest) SettingsConfig() ([]extension.ConfigDecl, error) {
	s, err := m.SettingsSchema()
	if err != nil || s == nil {
		return nil, err
	}
	var out []extension.ConfigDecl
	var errs []error
	for _, name := range s.Names() {
		p := s.Properties[name]
		c := extension.ConfigDecl{Name: name, Label: p.Title, Optional: !s.IsRequired(name) || p.Default != nil}
		switch {
		case p.Type == form.TypeString && len(p.Enum) > 0:
			c.Type, c.Values = extension.TypeEnum, p.Enum
		case p.Type == form.TypeString && p.Format == form.FormatURI:
			c.Type = extension.TypeURL
		case p.Type == form.TypeString && p.Format == form.FormatHostname:
			c.Type = extension.TypeHost
		case p.Type == form.TypeInteger:
			c.Type = extension.TypeInt
		case p.Type == form.TypeNumber:
			c.Type = extension.TypeNumber
		case p.Type == form.TypeBoolean:
			c.Type = extension.TypeBool
		default:
			errs = append(errs, fmt.Errorf("settings: %s is free text; give it an enum or a format (uri, hostname)", name))
			continue
		}
		if slices.ContainsFunc(m.Config, func(d extension.ConfigDecl) bool { return d.Name == name }) {
			errs = append(errs, fmt.Errorf("settings: %s is a config entry too", name))
			continue
		}
		out = append(out, c)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	// The declaration's own rule for names and types holds for settings as it does for config.
	if err := (extension.Decl{Config: out}).Validate(); err != nil {
		return nil, fmt.Errorf("settings: %w", err)
	}
	return out, nil
}

package plugin

import (
	"errors"
	"fmt"

	"github.com/efuturetoday/nocturn/internal/extension"
)

// The extension points a plugin.json declares beside its tools (ADR-37). Each is data the host reads
// without running the artifact: a point is one file (point_<name>.go) with its validation, and one
// entry in points. Load and the catalog's build both validate every point (ParseManifest), so what
// would not load never ships; nothing here or in the workspace switches over the points' names.

// Point is one extension point of plugin.json: the key it is declared under, and its validation of a
// manifest that declares it.
type Point interface {
	Name() string
	Validate(m Manifest) error
}

// configPoint is a point whose declarations are values a person supplies: they join the extension's
// config entries, so config.json and `nocturn config` are their one store.
type configPoint interface {
	Point
	Config(m Manifest) ([]extension.ConfigDecl, error)
}

// points are the extension points a manifest may declare, in the order they are validated.
var points = []Point{hostsPoint{}, widgetsPoint{}, settingsPoint{}, profilePoint{}}

// Points lists the extension points' names.
func Points() []string {
	out := make([]string, 0, len(points))
	for _, p := range points {
		out = append(out, p.Name())
	}
	return out
}

func (m Manifest) validateExtensionPoints() error {
	var errs []error
	for _, p := range points {
		if err := p.Validate(m); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", p.Name(), err))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("plugin %q: %w", m.Name, err)
	}
	return nil
}

// DeclaredConfig is the config entries the manifest's points declare beside its own config: what a
// person supplies for the plugin, in one store.
func (m Manifest) DeclaredConfig() ([]extension.ConfigDecl, error) {
	var out []extension.ConfigDecl
	for _, p := range points {
		if cp, ok := p.(configPoint); ok {
			cs, err := cp.Config(m)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", p.Name(), err)
			}
			out = append(out, cs...)
		}
	}
	return out, nil
}

// Context is what a plugin's code is handed beside its arguments on every call: its settings, typed,
// with their defaults, and the profile fields it may read. A JS tool receives it as its second
// argument, a wasm guest as "context" in its request.
type Context struct {
	Settings map[string]any `json:"settings"`
	Profile  map[string]any `json:"profile"`
}

// SetContext gives the plugin what it hands its code on every call; nil hands an empty context.
// The workspace sets it when it builds the plugin, reading the profile grants at call time.
func (p *Plugin) SetContext(fn func() Context) { p.context = fn }

// Manifest is the plugin's declaration.
func (p *Plugin) Manifest() Manifest { return p.manifest }

func (p *Plugin) callContext() Context {
	c := Context{}
	if p.context != nil {
		c = p.context()
	}
	if c.Settings == nil {
		c.Settings = map[string]any{}
	}
	if c.Profile == nil {
		c.Profile = map[string]any{}
	}
	return c
}

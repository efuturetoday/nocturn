package widget

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"

	"github.com/efuturetoday/nocturn/internal/form"
)

// Template is a widget a plugin offers in plugin.json ("widgets"): everything a widget is, with its
// source and every action key's call one of the plugin's own tools, and its parameters a form the
// person fills in when they add it. The parameters are the widget's first Params, so a control may
// change one later and the source names them all the same way ({{param.<name>}}).
type Template struct {
	ID          string          `json:"id"`
	Title       string          `json:"title"`
	Description string          `json:"description,omitempty"`
	Params      json.RawMessage `json:"params,omitempty" tstype:"{ [key: string]: unknown }"`
	// Source names the plugin's own tool by its name in plugin.json, not as exposed; so does every
	// action key among the controls.
	Source   Source    `json:"source"`
	Refresh  Variant   `json:"refresh" tstype:"{ [key: string]: unknown }"`
	Map      Mapping   `json:"map" tstype:"{ [key: string]: unknown }"`
	View     Variant   `json:"view" tstype:"{ [key: string]: unknown }"`
	Controls []Variant `json:"controls,omitempty" tstype:"{ [key: string]: unknown }[]"`
	// Demo is a sample answer of its source, as its tool would give it: what the Library draws the
	// template's widget from before anything is installed (Preview). Nothing calls a tool for it, and
	// a widget never shows it. Optional here; the catalog's build requires one.
	Demo json.RawMessage `json:"demo,omitempty" tstype:"unknown"`
	// Declared is where its widgets may stand and when they may run: what accepting the template at
	// install covers (Definition). Empty is background, pinned to Home.
	Declared
}

var templateID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// Schema is the template's parameter form, nil when it takes none.
func (t Template) Schema() (*form.Schema, error) { return form.Parse(t.Params) }

// Validate checks a template of the plugin named plugin, whose own tools are tools: its id, its
// parameter form, that its source and every action key call one of the plugin's tools (a template
// reaches nothing a plugin does not bring), the widget it makes with sample parameters, through the
// same kinds a widget is built with, its Definition (a source that only reads, and no free parameter
// reaching a target), and its demo answer, when it brings one, drawn as its preview. It is what
// loading a plugin and building the catalog both run, so a template that could not make a widget,
// could not be accepted, or would be previewed as something it never shows, never ships.
func (t Template) Validate(k *Kinds, plugin string, pluginTools []PluginTool) error {
	tools := make([]string, 0, len(pluginTools))
	for _, pt := range pluginTools {
		tools = append(tools, pt.Name)
	}
	if !templateID.MatchString(t.ID) {
		return fmt.Errorf("widget template %q: id (want %s)", t.ID, templateID)
	}
	schema, err := t.Schema()
	if err != nil {
		return fmt.Errorf("widget template %q: params: %w", t.ID, err)
	}
	if !slices.Contains(tools, t.Source.Tool) {
		return fmt.Errorf("widget template %q: source tool %q is not one of the plugin's tools %v", t.ID, t.Source.Tool, tools)
	}
	for i, v := range t.Controls {
		c, err := k.Controls.Build(v)
		if err != nil {
			return fmt.Errorf("widget template %q: control %d: %w", t.ID, i, err)
		}
		for _, call := range c.Calls() {
			if !slices.Contains(tools, call.Tool) {
				return fmt.Errorf("widget template %q: control %d calls %q, which is not one of the plugin's tools %v", t.ID, i, call.Tool, tools)
			}
		}
	}
	sample := map[string]string{}
	if schema != nil {
		sample = schema.Sample()
	}
	w, err := t.instantiate(k, plugin, t.ID, sample)
	if err != nil {
		return fmt.Errorf("widget template %q: %w", t.ID, err)
	}
	if err := ValidateWidget(k, w); err != nil {
		return fmt.Errorf("widget template %q: %w", t.ID, err)
	}
	if _, err := t.Definition(k, plugin, pluginTools, nil); err != nil {
		return fmt.Errorf("widget template %q: %w", t.ID, err)
	}
	if err := t.validDemo(k); err != nil {
		return fmt.Errorf("widget template %q: %w", t.ID, err)
	}
	return nil
}

// Instantiate makes a widget named name from the template of plugin, with params the person filled
// in (checked against the template's form, defaults put in), its controls built with k.
func (t Template) Instantiate(k *Kinds, plugin, name string, params map[string]string) (Widget, error) {
	schema, err := t.Schema()
	if err != nil {
		return Widget{}, err
	}
	if schema == nil && len(params) > 0 {
		return Widget{}, errors.New("this template takes no parameters")
	}
	if schema != nil {
		if err := schema.Check(params); err != nil {
			return Widget{}, err
		}
		params = schema.WithDefaults(params)
	}
	return t.instantiate(k, plugin, name, params)
}

// toolNamer is a control whose calls name tools: in a template they name the plugin's own tools as
// plugin.json does, and renamed is its configuration with each named as the widget calls it.
type toolNamer interface {
	renamed(rename func(tool string) string) (json.RawMessage, error)
}

// instantiate makes the widget: the source and every control's call name the plugin's tools as they
// are exposed. A control that calls a tool and cannot be renamed is refused, never left calling a
// name the plugin does not own.
func (t Template) instantiate(k *Kinds, plugin, name string, params map[string]string) (Widget, error) {
	exposed := func(tool string) string { return plugin + "_" + tool }
	src := t.Source
	src.Tool = exposed(src.Tool)
	controls := make([]Variant, 0, len(t.Controls))
	for i, v := range t.Controls {
		c, err := k.Controls.Build(v)
		if err != nil {
			return Widget{}, fmt.Errorf("control %d: %w", i, err)
		}
		if len(c.Calls()) > 0 {
			n, ok := c.(toolNamer)
			if !ok {
				return Widget{}, fmt.Errorf("control %d (%s) calls a tool a template cannot name", i, v.Kind)
			}
			cfg, err := n.renamed(exposed)
			if err != nil {
				return Widget{}, fmt.Errorf("control %d: %w", i, err)
			}
			v = Variant{Kind: v.Kind, Config: cfg}
		}
		controls = append(controls, v)
	}
	w := Widget{
		Spec: Spec{
			Name: name, Title: t.Title, Source: src, Refresh: t.Refresh, Map: t.Map,
			Params:   maps.Clone(params),
			Template: &TemplateRef{Plugin: plugin, ID: t.ID, Params: maps.Clone(params)},
		},
		View: t.View, Controls: controls, Declared: Declared{Places: slices.Clone(t.Places), Runs: t.Runs},
	}
	if w.Params == nil {
		w.Params = map[string]string{}
	}
	return w, nil
}

// ValidateTemplates checks a plugin's templates: each valid, no id given twice.
func ValidateTemplates(k *Kinds, plugin string, tools []PluginTool, ts []Template) error {
	seen := map[string]bool{}
	var errs []error
	for _, t := range ts {
		if seen[t.ID] {
			errs = append(errs, fmt.Errorf("widget template %q given twice", t.ID))
			continue
		}
		seen[t.ID] = true
		errs = append(errs, t.Validate(k, plugin, tools))
	}
	return errors.Join(errs...)
}

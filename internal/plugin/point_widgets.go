package plugin

import (
	"slices"
	"time"

	"github.com/efuturetoday/nocturn/internal/widget"
)

// widgetsPoint is "widgets": templates (widget.Template) whose source is one of the plugin's own
// tools that only reads, validated through the same registries a widget is built with, each with its
// definition (ADR-40): what accepting the template once, at install, covers.
type widgetsPoint struct{}

var _ Point = (*widgetsPoint)(nil)

// kinds are the registries a manifest's templates are validated against.
var kinds = widget.Builtin()

func (widgetsPoint) Name() string { return "widgets" }

func (widgetsPoint) Validate(m Manifest) error {
	return widget.ValidateTemplates(kinds, m.Name, m.widgetTools(), m.Widgets)
}

// widgetTools are the plugin's tools as its templates are checked against them: by their name in
// plugin.json, whether they only read, and their target mapping.
func (m Manifest) widgetTools() []widget.PluginTool {
	out := make([]widget.PluginTool, 0, len(m.Tools))
	for _, t := range m.Tools {
		pt := widget.PluginTool{Name: t.Name, ReadOnly: t.ReadOnly}
		if t.Target.Mapped() {
			target, schema := t.Target, t.Parameters
			pt.Targets = func(args string) ([]string, error) {
				got, _, err := target.Extract([]byte(args), schema)
				return got, err
			}
		}
		out = append(out, pt)
	}
	return out
}

// The two kinds of line in a definition's reach: a host the plugin's code reaches, a base tool it
// uses.
const (
	ReachHost = "host "
	ReachUses = "uses "
)

// definitionReach is what the plugin's code reaches for a call of its tools, as a definition hashes
// it: the hosts it declares and the base tools it uses, from the manifest alone, so the install
// review and the workspace compute one hash.
func (m Manifest) definitionReach() []string {
	var out []string
	for _, h := range m.DeclaredHosts() {
		out = append(out, ReachHost+h)
	}
	for _, u := range slices.Sorted(slices.Values(m.Uses)) {
		out = append(out, ReachUses+u)
	}
	return out
}

// Definitions are the definitions of the plugin's templates, in order: what the owner accepts once,
// at install, for every widget made from them.
func (m Manifest) Definitions() ([]widget.Definition, error) {
	out := make([]widget.Definition, 0, len(m.Widgets))
	for _, t := range m.Widgets {
		d, err := t.Definition(kinds, m.Name, m.widgetTools(), m.definitionReach())
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

// Preview is template t's widget drawn from its demo answer, through the registries the manifest's
// templates are validated against; nil when it brings none.
func (m Manifest) Preview(t widget.Template, now time.Time, loc *time.Location) (*widget.Preview, error) {
	return t.Preview(kinds, now, loc)
}

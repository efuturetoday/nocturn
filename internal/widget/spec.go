package widget

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/efuturetoday/nocturn/internal/permtree"
)

// Source is the tool call a widget or a watch makes: any tool the workspace has (built-in, a plugin's,
// an MCP server's) with fixed arguments. A string in Args may name a parameter, {{param.<name>}},
// which a control sets; nothing else is ever substituted, least of all what an answer said.
type Source struct {
	Tool string          `json:"tool"`
	Args json.RawMessage `json:"args,omitempty" tstype:"{ [key: string]: unknown }"`
}

// Spec is what a widget and a watch share: what they call, when, and what they read out of the
// answer.
type Spec struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	// Source is the call; Refresh when it is made; Map what is read out of its answer.
	Source  Source  `json:"source"`
	Refresh Variant `json:"refresh" tstype:"{ [key: string]: unknown }"`
	Map     Mapping `json:"map" tstype:"{ [key: string]: unknown }"`
	// Params are the source's parameters by name, which Source.Args names: a fixed value, or for a
	// parameter a control sets, the one of its offered values chosen now.
	Params map[string]string `json:"params,omitempty"`
	// Item is the work item it belongs to: a widget shown inside it, a watch that follows it.
	Item string `json:"item,omitempty"`
	// Template is where it was made from, when a plugin's template made it.
	Template *TemplateRef `json:"template,omitempty"`
}

// TemplateRef names the plugin template a widget was made from, and the parameters it was made with.
type TemplateRef struct {
	Plugin string            `json:"plugin"`
	ID     string            `json:"id"`
	Params map[string]string `json:"params,omitempty"`
}

// Widget is a Spec drawn as a view, with controls, and what it declares: where it may stand and when
// it may run (Declared; empty is today's widget, background, on Home or in its item).
type Widget struct {
	Spec
	View     Variant   `json:"view" tstype:"{ [key: string]: unknown }"`
	Controls []Variant `json:"controls,omitempty" tstype:"{ [key: string]: unknown }[]"`
	Declared
}

// Watch is a Spec without a view: when its condition holds after a run, its actions run.
type Watch struct {
	Spec
	When Variant   `json:"when" tstype:"{ [key: string]: unknown }"`
	Then []Variant `json:"then" tstype:"{ [key: string]: unknown }[]"`
}

// Holder is the column a widget's calls are decided in.
func (w Widget) Holder() permtree.Holder { return permtree.Widget(w.Name) }

// Holder is the column a watch's calls are decided in.
func (w Watch) Holder() permtree.Holder { return permtree.Watch(w.Name) }

const (
	maxTitleRunes = 80
	maxControls   = 6
	maxActions    = 4
	maxArgsBytes  = 8 << 10
)

// specName is a widget's or a watch's name: it becomes a holder of the permission tree.
var specName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)

// toolName is a tool's name as the toolset has it.
var toolName = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

// placeholder is a parameter named in a source's arguments.
var placeholder = regexp.MustCompile(`\{\{\s*param\.([a-z][a-zA-Z0-9_]{0,31})\s*\}\}`)

// validate checks what a widget and a watch share.
func (s Spec) validate(k *Kinds) (Refresh, error) {
	var errs []error
	if !specName.MatchString(s.Name) {
		errs = append(errs, fmt.Errorf("name %q (want %s)", s.Name, specName))
	}
	if strings.TrimSpace(s.Title) == "" || utf8.RuneCountInString(s.Title) > maxTitleRunes || strings.ContainsFunc(s.Title, isControl) {
		errs = append(errs, fmt.Errorf("title must be 1 to %d characters of one line", maxTitleRunes))
	}
	if err := s.Source.validate(); err != nil {
		errs = append(errs, err)
	}
	r, err := k.Refreshes.Build(s.Refresh)
	if err != nil {
		errs = append(errs, err)
	}
	if _, err := s.Map.Compile(); err != nil {
		errs = append(errs, fmt.Errorf("map: %w", err))
	}
	for name, v := range s.Params {
		if !nameRe.MatchString(name) || len(v) > 256 || strings.ContainsFunc(v, isControl) {
			errs = append(errs, fmt.Errorf("param %q: a name and a value of one line", name))
		}
	}
	return r, errors.Join(errs...)
}

func isControl(r rune) bool { return r < 0x20 || r == 0x7f }

func (src Source) validate() error {
	if !toolName.MatchString(src.Tool) {
		return fmt.Errorf("source: tool %q is not a tool name", src.Tool)
	}
	if len(src.Args) > maxArgsBytes {
		return fmt.Errorf("source: arguments larger than %d bytes", maxArgsBytes)
	}
	if len(bytes.TrimSpace(src.Args)) == 0 {
		return nil
	}
	var obj map[string]any
	if err := json.Unmarshal(src.Args, &obj); err != nil {
		return fmt.Errorf("source: arguments must be a JSON object: %w", err)
	}
	return nil
}

// Params lists the parameters a source's arguments name, sorted.
func (src Source) Params() []string {
	seen := map[string]bool{}
	for _, m := range placeholder.FindAllStringSubmatch(string(src.Args), -1) {
		seen[m[1]] = true
	}
	return slices.Sorted(maps.Keys(seen))
}

// With is the source's arguments with every parameter it names put in: a string that is only the
// placeholder becomes the value, one that carries it among other text has it put in place. A
// parameter without a value is an error, never an empty string.
func (src Source) With(params map[string]string) (string, error) {
	if len(bytes.TrimSpace(src.Args)) == 0 {
		return "{}", nil
	}
	var doc any
	if err := json.Unmarshal(src.Args, &doc); err != nil {
		return "", err
	}
	var missing []string
	var fill func(v any) any
	fill = func(v any) any {
		switch t := v.(type) {
		case string:
			return placeholder.ReplaceAllStringFunc(t, func(m string) string {
				name := placeholder.FindStringSubmatch(m)[1]
				val, ok := params[name]
				if !ok {
					missing = append(missing, name)
				}
				return val
			})
		case []any:
			for i := range t {
				t[i] = fill(t[i])
			}
			return t
		case map[string]any:
			for k := range t {
				t[k] = fill(t[k])
			}
			return t
		default:
			return v
		}
	}
	doc = fill(doc)
	if len(missing) > 0 {
		slices.Sort(missing)
		return "", fmt.Errorf("parameter %s has no value", strings.Join(slices.Compact(missing), ", "))
	}
	b, err := json.Marshal(doc)
	return string(b), err
}

// builtWidget is a widget with its kinds built.
type builtWidget struct {
	def    Widget
	every  Refresh
	values compiled
	view   View
	ctrls  []Control
}

// build validates a widget and builds its kinds.
func (w Widget) build(k *Kinds, env Env) (builtWidget, error) {
	r, err := w.Spec.validate(k)
	errs := []error{err}
	errs = append(errs, w.Declared.validate())
	b := builtWidget{def: w, every: r}
	b.values, _ = w.Map.Compile()
	if b.view, err = k.Views.Build(w.View); err == nil {
		err = b.view.Validate(w.Map)
	}
	errs = append(errs, err)
	if len(w.Controls) > maxControls {
		errs = append(errs, fmt.Errorf("more than %d controls", maxControls))
	}
	set := map[string]bool{}
	for name := range w.Params {
		set[name] = true
	}
	for i, cv := range w.Controls {
		c, err := k.Controls.Build(cv)
		if err != nil {
			errs = append(errs, fmt.Errorf("control %d: %w", i, err))
			continue
		}
		for name := range c.Choices(env) {
			set[name] = true
		}
		for _, call := range c.Calls() {
			if err := call.validate(); err != nil {
				errs = append(errs, fmt.Errorf("control %d: %w", i, err))
			}
		}
		if n, ok := c.(nester); ok {
			for _, nv := range n.views() {
				v, err := k.Views.Build(nv)
				if err == nil {
					err = v.Validate(w.Map)
				}
				if err != nil {
					errs = append(errs, fmt.Errorf("control %d: %w", i, err))
				}
			}
		}
		b.ctrls = append(b.ctrls, c)
	}
	for _, p := range w.Source.Params() {
		if !set[p] {
			errs = append(errs, fmt.Errorf("source names parameter %q, which no control sets and params do not give", p))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return builtWidget{}, fmt.Errorf("widget %q: %w", w.Name, err)
	}
	return b, nil
}

// builtWatch is a watch with its kinds built.
type builtWatch struct {
	def    Watch
	every  Refresh
	values compiled
	when   Condition
	then   []Action
	// accepts is what accepting the watch covers beyond its calls: its condition, its actions and
	// the mapping they read, canonical.
	accepts []byte
}

// build validates a watch and builds its kinds.
func (w Watch) build(k *Kinds) (builtWatch, error) {
	r, err := w.Spec.validate(k)
	errs := []error{err}
	b := builtWatch{def: w, every: r}
	b.values, _ = w.Map.Compile()
	if b.when, err = k.Conditions.Build(w.When); err == nil {
		err = b.when.Validate(w.Map)
	}
	errs = append(errs, err)
	if len(w.Then) == 0 || len(w.Then) > maxActions {
		errs = append(errs, fmt.Errorf("a watch needs 1 to %d actions", maxActions))
	}
	for i, av := range w.Then {
		a, err := k.Actions.Build(av)
		if err == nil {
			err = a.Validate(w.Map)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("action %d: %w", i, err))
			continue
		}
		b.then = append(b.then, a)
	}
	for _, p := range w.Source.Params() {
		if _, ok := w.Params[p]; !ok {
			errs = append(errs, fmt.Errorf("source names parameter %q, which params do not give", p))
		}
	}
	b.accepts, err = canonical(struct {
		Map  Mapping   `json:"map"`
		When Variant   `json:"when"`
		Then []Variant `json:"then"`
	}{w.Map, w.When, w.Then})
	errs = append(errs, err)
	if err := errors.Join(errs...); err != nil {
		return builtWatch{}, fmt.Errorf("watch %q: %w", w.Name, err)
	}
	return b, nil
}

// ValidateWidget checks a widget against the kinds, as creating it would.
func ValidateWidget(k *Kinds, w Widget) error {
	b, err := w.build(k, Env{})
	if err != nil {
		return err
	}
	if err := offered(w.Params, b.ctrls, Env{}); err != nil {
		return fmt.Errorf("widget %q: %w", w.Name, err)
	}
	return nil
}

// ValidateWatch checks a watch against the kinds, as creating it would.
func ValidateWatch(k *Kinds, w Watch) error {
	_, err := w.build(k)
	return err
}

// needsValue checks that a mapping produces name (a view's or a condition's reference).
func needsValue(m Mapping, what, name string) error {
	if name == "" {
		return fmt.Errorf("%s: no value named", what)
	}
	if _, ok := m[name]; !ok {
		return fmt.Errorf("%s: the map has no value %q (it has %v)", what, name, m.Names())
	}
	return nil
}

// needsField checks that a list value's records have field (when one is named).
func needsField(m Mapping, list, what, field string) error {
	if field == "" {
		return nil
	}
	if !slices.Contains(m.Fields(list), field) {
		return fmt.Errorf("%s: the records of %q have no field %q (they have %v)", what, list, field, m.Fields(list))
	}
	return nil
}

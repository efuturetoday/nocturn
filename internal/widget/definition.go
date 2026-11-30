package widget

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/efuturetoday/nocturn/internal/form"
	"github.com/efuturetoday/nocturn/internal/permtree"
)

// A definition (ADR-40) is what a live block runs from, and what the owner accepts once: its calls,
// with every value each parameter may take; its refresh (the shortest interval, and whether it runs
// in the background or only while someone looks); and the places it may stand in. A plugin's template
// is one (Definition, accepted with the plugin, held by the column widget:<plugin>/<template>), and so
// is a widget the assistant wrote (accepted as its Request, held by widget:<name>).

// Place is where a live block may stand, and so how long it lives.
type Place string

// The places.
const (
	// PlaceChat: in a conversation, while it is on screen.
	PlaceChat Place = "chat"
	// PlaceItem: with a work item, until the item closes.
	PlaceItem Place = "item"
	// PlacePinned: on Home, until it is removed (or a date).
	PlacePinned Place = "pinned"
)

var knownPlaces = []Place{PlaceChat, PlaceItem, PlacePinned}

// Runs is when a definition may refresh.
type Runs string

// The two ways a definition refreshes.
const (
	// RunsBackground: on its own, at its interval, while devices looked at the widgets lately (Limits.Idle).
	RunsBackground Runs = "background"
	// RunsWatched: only while a device has it on screen (Limits.Watching).
	RunsWatched Runs = "watched"
)

// Declared is what a definition declares beside its source: where it may stand and when it may run.
// Empty is today's widget: background, and pinned to Home (or, for one that belongs to a work item,
// in that item). The defaults are written out by Of, so what is hashed and shown is never a blank.
type Declared struct {
	Places []Place `json:"places,omitempty"`
	Runs   Runs    `json:"runs,omitempty"`
}

// Of is the declaration with its defaults put in: background, and the place a widget of item stands
// in (item when it has one, Home otherwise). Places come sorted and once each.
func (d Declared) Of(item string) Declared {
	out := Declared{Places: slices.Clone(d.Places), Runs: d.Runs}
	if out.Runs == "" {
		out.Runs = RunsBackground
	}
	if len(out.Places) == 0 {
		out.Places = []Place{PlacePinned}
		if item != "" {
			out.Places = []Place{PlaceItem}
		}
	}
	slices.Sort(out.Places)
	out.Places = slices.Compact(out.Places)
	return out
}

func (d Declared) validate() error {
	var errs []error
	for _, p := range d.Places {
		if !slices.Contains(knownPlaces, p) {
			errs = append(errs, fmt.Errorf("place %q (want chat, item or pinned)", p))
		}
	}
	if d.Runs != "" && d.Runs != RunsBackground && d.Runs != RunsWatched {
		errs = append(errs, fmt.Errorf("runs %q (want background or watched)", d.Runs))
	}
	return errors.Join(errs...)
}

// within reports whether d (with its defaults) asks for nothing beyond what def declares: every
// place one of def's, and background only where def runs in the background.
func (d Declared) within(def Declared) bool {
	if d.Runs == RunsBackground && def.Runs != RunsBackground {
		return false
	}
	for _, p := range d.Places {
		if !slices.Contains(def.Places, p) {
			return false
		}
	}
	return true
}

// standsIn is the place a widget stands in now: its work item, or Home. Step 2 of ADR-40 has no
// chat place yet; a widget is on Home or in an item.
func standsIn(item string) Place {
	if item != "" {
		return PlaceItem
	}
	return PlacePinned
}

// The words a definition's calls show where a value is not one fixed text.
const (
	// PlacesToken stands for "any of the household's places" (a picker over them).
	PlacesToken = "{{places}}"
)

// freeToken is how a free parameter is shown in a definition's call: as the source names it.
func freeToken(name string) string { return "{{param." + name + "}}" }

// PluginTool is what a template is checked against of one of its plugin's tools.
type PluginTool struct {
	Name string
	// ReadOnly: the tool declares that it only reads (readOnly in plugin.json). A template's source
	// must; an action key need not.
	ReadOnly bool
	// Targets reads the targets of a call out of its arguments, as the tool's own mapping does; nil
	// when the tool has none (it is decided whole).
	Targets func(args string) ([]string, error)
}

// values is what one parameter of a definition may be: a few fixed texts, any of the household's
// places, or free (anything its form takes; only where it reaches no target).
type values struct {
	fixed  []string
	places bool
	free   bool
}

// Definition is a template's request as the owner accepts it once, at install: everything every
// widget made from it can call, with each parameter's declared values, and what it declares. Its hash
// is what accepting stores; a widget made from the template runs under Holder, with no question of
// its own, while it lies within (Covers).
type Definition struct {
	Plugin   string          `json:"plugin"`
	Template string          `json:"template"`
	Holder   permtree.Holder `json:"holder"`
	// Calls are the calls, a fixed value put in, PlacesToken where a parameter is any of the
	// household's places, and {{param.<name>}} where it is free.
	Calls []Call `json:"calls"`
	// Every is the shortest interval it refreshes at.
	Every time.Duration `json:"every"`
	Declared
	// Reach is what the plugin's code reaches for a call of its tools (its declared hosts and the
	// base tools it uses), one line each: hashed, so another reach is another request.
	Reach []string `json:"reach,omitempty"`
	Hash  string   `json:"hash"`

	sources []Call // the source and every action key's call, the parameters unfilled
	params  map[string]values
}

// TemplateHolder is the column every widget made from plugin's template id runs under.
func TemplateHolder(plugin, id string) permtree.Holder { return permtree.Widget(plugin + "/" + id) }

// placeOffer is a control that offers the household's places for a parameter (a picker over them):
// a definition declares that parameter as "any of the household's places", not as today's list.
type placeOffer interface {
	placesParam() (string, bool)
}

// Definition is the template's request, made from what plugin.json says alone (the template, the
// plugin's tools, and its reach), so the install review shows, and accepts, the same hash the
// workspace then holds. A source on a tool that is not read-only, or a free parameter that reaches a
// target (its values would be a target nobody saw), is refused.
func (t Template) Definition(k *Kinds, plugin string, tools []PluginTool, reach []string) (Definition, error) {
	sample := map[string]string{}
	schema, err := t.Schema()
	if err != nil {
		return Definition{}, fmt.Errorf("params: %w", err)
	}
	if schema != nil {
		sample = schema.Sample()
	}
	w, err := t.instantiate(k, plugin, t.ID, sample)
	if err != nil {
		return Definition{}, err
	}
	b, err := w.build(k, Env{})
	if err != nil {
		return Definition{}, err
	}
	byExposed := map[string]PluginTool{}
	for _, pt := range tools {
		byExposed[plugin+"_"+pt.Name] = pt
	}
	d := Definition{Plugin: plugin, Template: t.ID, Holder: TemplateHolder(plugin, t.ID),
		Every: b.every.Every(), Declared: t.Declared.Of(""), Reach: slices.Sorted(slices.Values(reach)),
		params: map[string]values{}}
	d.sources = append(d.sources, Call{Tool: w.Source.Tool, Args: string(w.Source.Args)})
	for _, c := range b.ctrls {
		for _, s := range c.Calls() {
			d.sources = append(d.sources, Call{Tool: s.Tool, Args: string(s.Args), Attended: true})
		}
	}
	named := map[string]bool{}
	for _, s := range d.sources {
		for _, p := range (Source{Args: []byte(s.Args)}).Params() {
			named[p] = true
		}
	}
	for _, c := range b.ctrls {
		if po, ok := c.(placeOffer); ok {
			if p, ok := po.placesParam(); ok {
				v := d.params[p]
				v.places = true
				d.params[p] = v
				continue
			}
		}
		for p, vs := range c.Choices(Env{}) {
			v := d.params[p]
			v.fixed = append(v.fixed, vs...)
			d.params[p] = v
		}
	}
	for p := range named {
		if _, ok := d.params[p]; ok {
			continue
		}
		var prop form.Property
		if schema != nil {
			prop = schema.Properties[p]
		}
		switch {
		case len(prop.Enum) > 0:
			d.params[p] = values{fixed: slices.Clone(prop.Enum)}
		case prop.Type == form.TypeBoolean:
			d.params[p] = values{fixed: []string{"false", "true"}}
		default:
			d.params[p] = values{free: true}
		}
	}
	for p, v := range d.params {
		if !named[p] {
			delete(d.params, p) // set by a control, named by no call: it changes nothing a call reaches
			continue
		}
		slices.Sort(v.fixed)
		v.fixed = slices.Compact(v.fixed)
		d.params[p] = v
	}
	// What is shown and hashed: the places and the free parameters as tokens.
	shown, err := d.expand([]string{PlacesToken}, freeToken)
	if err != nil {
		return Definition{}, err
	}
	d.Calls = shown
	var errs []error
	if pt, ok := byExposed[w.Source.Tool]; !ok || !pt.ReadOnly {
		errs = append(errs, fmt.Errorf("source tool %q is not declared read-only (\"readOnly\": true in plugin.json): "+
			"a refresh repeats its call with nobody pressing anything, so a widget reads only from a tool that only reads",
			strings.TrimPrefix(w.Source.Tool, plugin+"_")))
	}
	for _, c := range d.Calls {
		pt := byExposed[c.Tool]
		if pt.Targets == nil {
			continue
		}
		targets, err := pt.Targets(c.Args)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", c.Tool, err))
			continue
		}
		for _, target := range targets {
			for p, v := range d.params {
				if v.free && strings.Contains(target, freeToken(p)) {
					errs = append(errs, fmt.Errorf("parameter %q reaches %s's target and takes any value: "+
						"give it values (a control's options, an enum, or the household's places)", p, c.Tool))
				}
			}
		}
	}
	if err := errors.Join(errs...); err != nil {
		return Definition{}, err
	}
	d.Hash = d.hash()
	return d, nil
}

// expand is every call over the parameters' values: the places as places, each free parameter as
// free(name).
func (d Definition) expand(places []string, free func(name string) string) ([]Call, error) {
	choices := map[string][]string{}
	for p, v := range d.params {
		switch {
		case v.free:
			choices[p] = []string{free(p)}
		case v.places:
			choices[p] = append(slices.Clone(v.fixed), places...)
		default:
			choices[p] = v.fixed
		}
		if len(choices[p]) == 0 {
			return nil, nil // a household without places: nothing to call yet
		}
	}
	all, err := combos(nil, choices)
	if err != nil {
		return nil, err
	}
	seen := map[Call]bool{}
	var out []Call
	for _, p := range all {
		for _, s := range d.sources {
			args, err := (Source{Tool: s.Tool, Args: []byte(s.Args)}).With(p)
			if err != nil {
				return nil, err
			}
			c := Call{Tool: s.Tool, Args: args, Attended: s.Attended}
			if !seen[c] {
				seen[c] = true
				out = append(out, c)
			}
		}
	}
	sortCalls(out)
	return out, nil
}

// Expand is the definition's calls as the household is now: each place a call of its own, each free
// parameter left as its token. It is what the column holds rules for: the tree decides concrete
// targets, and a free parameter reaches none.
func (d Definition) Expand(env Env) ([]Call, error) { return d.expand(env.Places, freeToken) }

// Request is the definition's calls as the household is now (Expand), as a request of its holder:
// what accepting it writes rules for.
func (d Definition) Request(env Env) (Request, error) {
	calls, err := d.Expand(env)
	if err != nil {
		return Request{}, err
	}
	return Request{Holder: d.Holder, Calls: calls, Hash: d.Hash}, nil
}

func (d Definition) hash() string {
	sum := sha256.New()
	fmt.Fprintf(sum, "definition\x00%s\n", d.Holder)
	for _, c := range d.Calls {
		fmt.Fprintf(sum, "%s\x00%s\x00%v\n", c.Tool, c.Args, c.Attended)
	}
	fmt.Fprintf(sum, "every\x00%s\nruns\x00%s\n", d.Every, d.Runs)
	for _, p := range d.Places {
		fmt.Fprintf(sum, "place\x00%s\n", p)
	}
	for _, r := range d.Reach {
		fmt.Fprintf(sum, "reach\x00%s\n", r)
	}
	return hex.EncodeToString(sum.Sum(nil))[:16]
}

// Covers reports whether a widget lies within the definition, so it may run under the definition's
// holder with no question of its own: it was made from this template, every call it can make (calls,
// its request's, enumerated over its controls now) is one the definition makes with its parameters'
// declared values (a free one with the widget's own value), it refreshes no more often, and it
// stands and runs only where and when the definition declares.
func (d Definition) Covers(w Widget, calls []Call, every time.Duration, env Env) bool {
	if w.Template == nil || w.Template.Plugin != d.Plugin || w.Template.ID != d.Template {
		return false
	}
	if every < d.Every || !w.Declared.Of(w.Item).within(d.Declared) {
		return false
	}
	for p, v := range d.params {
		if v.free {
			if _, ok := w.Params[p]; !ok {
				return false
			}
		}
	}
	allowed, err := d.expand(env.Places, func(name string) string { return w.Params[name] })
	if err != nil {
		return false
	}
	for _, c := range calls {
		if !slices.Contains(allowed, c) {
			return false
		}
	}
	return true
}

// sortCalls orders calls by tool, arguments and whether they are attended.
func sortCalls(calls []Call) {
	slices.SortFunc(calls, func(a, b Call) int {
		return strings.Compare(a.Tool+"\x00"+a.Args+fmt.Sprint(a.Attended), b.Tool+"\x00"+b.Args+fmt.Sprint(b.Attended))
	})
}

// Params lists the definition's parameters with what each may be, for the review: "e5, e10",
// "the household's places", or "any".
func (d Definition) Params() map[string]string {
	out := map[string]string{}
	for _, p := range slices.Sorted(maps.Keys(d.params)) {
		v := d.params[p]
		var parts []string
		parts = append(parts, v.fixed...)
		if v.places {
			parts = append(parts, "the household's places")
		}
		if v.free {
			parts = append(parts, "any")
		}
		out[p] = strings.Join(parts, ", ")
	}
	return out
}

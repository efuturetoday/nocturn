package view

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/efuturetoday/nocturn/internal/plugin"
	"github.com/efuturetoday/nocturn/internal/profile"
	"github.com/efuturetoday/nocturn/internal/widget"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// WidgetKind is whether a standing call is drawn (a widget) or only watched (a watch).
type WidgetKind string

// The two kinds.
const (
	WidgetKindWidget WidgetKind = "widget"
	WidgetKindWatch  WidgetKind = "watch"
)

// WidgetStatus is where a widget or a watch stands: pending (its request waits for the owner), ok,
// error, denied (the tree refused a call), paused (nobody looked), idle (no time to run now).
type WidgetStatus string

// The statuses, as internal/widget has them.
const (
	WidgetPending WidgetStatus = "pending"
	WidgetOK      WidgetStatus = "ok"
	WidgetError   WidgetStatus = "error"
	WidgetDenied  WidgetStatus = "denied"
	WidgetPaused  WidgetStatus = "paused"
	WidgetIdle    WidgetStatus = "idle"
	WidgetEnded   WidgetStatus = "ended"
)

// Widget is a widget or a watch as a surface shows it: what it is, where it stands, and, for a widget,
// its rendered view and its controls. The view model's shape is its view kind's (internal/widget,
// StatModel, ListModel, CountdownModel, StatusModel, ChartModel); a chart's is a rich-output block
// ("chart"), drawn by the renderer that draws show_chart's.
type Widget struct {
	Name   string       `json:"name"`
	Title  string       `json:"title"`
	Kind   WidgetKind   `json:"kind"`
	Status WidgetStatus `json:"status"`
	Error  string       `json:"error,omitempty"`
	// View is the view's kind ("stat", "list" …); Model what it draws now, absent before a run.
	View  string          `json:"view,omitempty"`
	Model json.RawMessage `json:"model,omitempty" tstype:"unknown"`
	// Controls are a widget's controls, in order: the index widget.control names.
	Controls []WidgetControl `json:"controls,omitempty"`
	// Item is the work item it is shown in or follows; Template the plugin template it came from
	// ("<plugin>/<id>").
	Item     string    `json:"item,omitempty"`
	Template string    `json:"template,omitempty"`
	LastRun  time.Time `json:"lastRun,omitzero"`
	NextRun  time.Time `json:"nextRun,omitzero"`
	By       string    `json:"by,omitempty"`
	// Spec is the whole description, as widget_create takes it, for an editor.
	Spec json.RawMessage `json:"spec" tstype:"{ [key: string]: unknown }"`
}

// WidgetControl is one control as it shows now: its kind (segment, picker, drill, action) and its
// model (the options and the one chosen; a drill-in's or an action key's label).
type WidgetControl struct {
	Kind  string `json:"kind"`
	Model any    `json:"model" tstype:"unknown"`
}

// WidgetOf is one record as a surface shows it, with its controls' models.
func WidgetOf(r widget.Record, controls []widget.ControlModel) Widget {
	s := r.Spec()
	v := Widget{
		Name: s.Name, Title: s.Title, Kind: WidgetKind(r.Kind()), Status: WidgetStatus(r.State.Status),
		Error: r.State.Error, Item: s.Item, LastRun: r.State.LastRun, NextRun: r.State.NextRun, By: r.State.By,
	}
	if s.Template != nil {
		v.Template = s.Template.Plugin + "/" + s.Template.ID
	}
	var spec any = r.Watch
	if r.Widget != nil {
		spec = r.Widget
		v.View = r.Widget.View.Kind
		v.Model = r.State.Model
		for _, c := range controls {
			v.Controls = append(v.Controls, WidgetControl(c))
		}
	}
	v.Spec, _ = json.Marshal(spec)
	return v
}

// Widgets is every widget and watch of an engine, [] when there are none.
func Widgets(e *widget.Engine) []Widget {
	return items(e.List(), func(r widget.Record) Widget { return WidgetOf(r, e.Controls(r.Spec().Name)) })
}

// WidgetSize is how much of Home a widget takes: small (half a line), wide (a line), tall (a line,
// taller). Which a widget may take is its view kind's to say (internal/widget, Kinds.RegisterView).
type WidgetSize string

// The sizes, as internal/widget has them.
const (
	WidgetSizeSmall WidgetSize = "small"
	WidgetSizeWide  WidgetSize = "wide"
	WidgetSizeTall  WidgetSize = "tall"
)

// WidgetPin is one widget on Home: which, and at what size. Home is a list of them, in order.
type WidgetPin struct {
	Name string     `json:"name"`
	Size WidgetSize `json:"size"`
}

// WidgetHome is Home's widgets in order with their sizes, [] when there are none.
func WidgetHome(e *widget.Engine) []WidgetPin {
	return items(e.Home(), func(p widget.Pin) WidgetPin { return WidgetPin{Name: p.Widget, Size: WidgetSize(p.Size)} })
}

// PinsOf is what an arrangement a surface sent asks for, as the engine takes it.
func PinsOf(home []WidgetPin) []widget.Pin {
	return items(home, func(p WidgetPin) widget.Pin { return widget.Pin{Widget: p.Name, Size: widget.Size(p.Size)} })
}

// WidgetRequest is what a widget or a watch asks to call, tool by tool, beside what its column holds:
// what the owner accepts.
type WidgetRequest struct {
	Name     string              `json:"name"`
	Kind     WidgetKind          `json:"kind"`
	Holder   string              `json:"holder"`
	Hash     string              `json:"hash"`
	Accepted bool                `json:"accepted"`
	Problem  string              `json:"problem,omitempty"`
	Tools    []WidgetRequestTool `json:"tools"`
	// Definition is the column of the template's accepted request the widget runs under, when one
	// covers it: then it needs no acceptance of its own, and Held is that column's.
	Definition string `json:"definition,omitempty"`
}

// WidgetRequestTool is one tool of a request: the targets its refreshes reach, whether an action key
// calls it, the cell accepting gives it and the one its column holds now. Via names the plugin tool
// whose code calls it (the plugin's declared hosts are then its targets); absent for a call the
// widget makes itself.
type WidgetRequestTool struct {
	Tool     string   `json:"tool"`
	Via      string   `json:"via,omitempty"`
	Node     string   `json:"node"`
	Targets  []string `json:"targets,omitempty"`
	Attended bool     `json:"attended,omitempty"`
	Proposed Cell     `json:"proposed"`
	Held     Cell     `json:"held"`
}

// WidgetRequestOf is a standing request as the owner reviews it.
func WidgetRequestOf(a workspace.StandingAccess) WidgetRequest {
	out := WidgetRequest{Name: a.Name, Kind: WidgetKind(a.Kind), Holder: string(a.Holder), Hash: a.Hash,
		Accepted: a.Accepted, Problem: a.Problem, Tools: []WidgetRequestTool{}, Definition: string(a.Definition)}
	for _, t := range a.Tools {
		out.Tools = append(out.Tools, WidgetRequestTool{Tool: t.Tool, Via: t.Via, Node: t.Node, Targets: t.Targets,
			Attended: t.Attended, Proposed: Cell(t.Proposed.String()), Held: Cell(t.Held.String())})
	}
	return out
}

// WidgetTemplate is a widget a plugin offers: its parameters a form (internal/form) the app renders,
// and its request (ADR-40), accepted once for every widget made from it, or waiting.
type WidgetTemplate struct {
	Plugin      string           `json:"plugin"`
	ID          string           `json:"id"`
	Title       string           `json:"title"`
	Description string           `json:"description,omitempty"`
	View        string           `json:"view"`
	Params      json.RawMessage  `json:"params,omitempty" tstype:"form.Schema"`
	Request     *TemplateRequest `json:"request,omitempty"`
}

// WidgetTemplates is every template the workspace's plugins offer, [] when there are none.
func WidgetTemplates(ts []workspace.WidgetTemplate) []WidgetTemplate {
	return items(ts, func(t workspace.WidgetTemplate) WidgetTemplate {
		v := WidgetTemplate{Plugin: t.Plugin, ID: t.Template.ID, Title: t.Template.Title,
			Description: t.Template.Description, View: t.Template.View.Kind, Params: t.Template.Params}
		if t.Access.Definition.Hash != "" {
			r := TemplateRequestOf(t.Template, t.Access.Definition)
			r.Accepted = t.Access.Accepted
			v.Request = &r
		}
		return v
	})
}

// TemplateRequest is a plugin template's request as the owner reviews it: with the plugin's install
// (LibraryEntry.Templates, accepted by library.install) and on the installed extension's page
// (widget.acceptTemplate). Every widget made from the template runs under Holder within it, with no
// question of its own.
type TemplateRequest struct {
	Plugin      string `json:"plugin"`
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Holder      string `json:"holder"`
	Hash        string `json:"hash"`
	// Calls are every call, a parameter that is any of the household's places shown as {{places}},
	// a free one (it reaches no target) as {{param.<name>}}.
	Calls []TemplateCall `json:"calls"`
	// Params say what each parameter may be: "e5, diesel", "the household's places", "any".
	Params map[string]string `json:"params"`
	// EverySeconds is the shortest interval it refreshes at; Runs whether it runs in the background
	// or only while someone looks; Places where its widgets may stand.
	EverySeconds int      `json:"everySeconds"`
	Runs         string   `json:"runs" tstype:"'background' | 'watched'"`
	Places       []string `json:"places" tstype:"('chat' | 'item' | 'pinned')[]"`
	// Hosts are what the plugin's code reaches for its calls; Uses the base tools it uses.
	Hosts []string `json:"hosts"`
	Uses  []string `json:"uses"`
	// Accepted: the owner accepted it as it is now (installed plugins only).
	Accepted bool `json:"accepted"`
	// Preview is its widget drawn from the template's demo answer, for the Library (catalog entries
	// only; none when the template brings no demo).
	Preview *WidgetPreview `json:"preview,omitempty"`
}

// TemplateCall is one call of a template's request; Attended is an action key's, which asks the
// person who pressed it.
type TemplateCall struct {
	Tool     string `json:"tool"`
	Args     string `json:"args"`
	Attended bool   `json:"attended,omitempty"`
}

// TemplateRequestOf is a template's definition as the owner reviews it.
func TemplateRequestOf(t widget.Template, d widget.Definition) TemplateRequest {
	r := TemplateRequest{Plugin: d.Plugin, ID: d.Template, Title: t.Title, Description: t.Description,
		Holder: string(d.Holder), Hash: d.Hash, Calls: []TemplateCall{}, Params: d.Params(),
		EverySeconds: int(d.Every.Seconds()), Runs: string(d.Runs), Places: []string{}, Hosts: []string{}, Uses: []string{}}
	for _, c := range d.Calls {
		r.Calls = append(r.Calls, TemplateCall(c))
	}
	for _, p := range d.Places {
		r.Places = append(r.Places, string(p))
	}
	for _, line := range d.Reach {
		if h, ok := strings.CutPrefix(line, plugin.ReachHost); ok {
			r.Hosts = append(r.Hosts, h)
		} else if u, ok := strings.CutPrefix(line, plugin.ReachUses); ok {
			r.Uses = append(r.Uses, u)
		}
	}
	return r
}

// Profile is the household profile as the settings page edits it, what it lacks, and which
// extension may read which of its fields.
type Profile struct {
	Places   []Place         `json:"places"`
	Language string          `json:"language,omitempty"`
	Units    string          `json:"units,omitempty" tstype:"'metric' | 'imperial' | ''"`
	TimeZone string          `json:"timeZone,omitempty"`
	Missing  []string        `json:"missing"`
	Access   []ProfileAccess `json:"access"`
}

// Place is a named place of the household.
type Place struct {
	Name    string   `json:"name"`
	Address string   `json:"address,omitempty"`
	Lat     *float64 `json:"lat,omitempty"`
	Lon     *float64 `json:"lon,omitempty"`
}

// ProfileAccess is an extension's declared profile fields, each with whether the owner granted it.
type ProfileAccess struct {
	Extension string               `json:"extension"`
	Fields    []ProfileFieldAccess `json:"fields"`
}

// ProfileFieldAccess is one declared field and its grant.
type ProfileFieldAccess struct {
	Field   string `json:"field"`
	Granted bool   `json:"granted"`
}

// ProfileOf is the profile beside the extensions' access to it.
func ProfileOf(p profile.Profile, access []workspace.ProfileAccess) Profile {
	out := Profile{Places: []Place{}, Language: p.Language, Units: string(p.Units), TimeZone: p.TimeZone,
		Missing: p.Missing(), Access: []ProfileAccess{}}
	if out.Missing == nil {
		out.Missing = []string{}
	}
	for _, pl := range p.Places {
		out.Places = append(out.Places, Place(pl))
	}
	for _, a := range access {
		pa := ProfileAccess{Extension: a.Extension, Fields: []ProfileFieldAccess{}}
		for _, f := range profile.Fields {
			if granted, ok := a.Fields[f]; ok {
				pa.Fields = append(pa.Fields, ProfileFieldAccess{Field: string(f), Granted: granted})
			}
		}
		out.Access = append(out.Access, pa)
	}
	return out
}

// ProfileFrom is the profile a surface sent, as the store takes it.
func ProfileFrom(v Profile) profile.Profile {
	out := profile.Profile{Language: v.Language, Units: profile.Units(v.Units), TimeZone: v.TimeZone}
	for _, pl := range v.Places {
		out.Places = append(out.Places, profile.Place(pl))
	}
	return out
}

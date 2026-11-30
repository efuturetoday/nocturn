package view

import (
	"time"

	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/library"
	"github.com/efuturetoday/nocturn/internal/plugin"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// LibraryEntry is one installable extension, as the catalog offers it — and as a person has to be
// able to judge it before saying yes.
//
// What it CARRIES is a list ("skill", "plugin", "mcp"), because one entry may bring several: an
// integration that brings its own instructions is one thing, not three that share a name. What it
// ASKS FOR is pulled apart here rather than left as JSON for a client to parse: the settings a person
// must supply, the hosts a credential would ride to, the tools it would expose, the base tools its
// guest may call, and the scopes a sign-in would request. That list is the review surface; the
// sandbox decides what code CAN do, the declaration what it wants.
//
// The bodies travel with the listing rather than on demand: the app shows them before installing, and
// a second round trip to fetch what the daemon already holds would only make that step skippable —
// which is the step worth not skipping.
type LibraryEntry struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Homepage    string    `json:"homepage,omitempty"`
	Tags        []string  `json:"tags,omitempty"`
	Carries     []Payload `json:"carries"`

	// The shelf (library.Item): which of Categories it stands on, whether it is featured, one line of
	// what it does for you, who made what it runs, and something a person would ask it. Pitch,
	// Publisher and Example are vouched for by its signature, or left out.
	Category  string `json:"category,omitempty"`
	Featured  bool   `json:"featured,omitempty"`
	Pitch     string `json:"pitch,omitempty"`
	Publisher string `json:"publisher,omitempty"`
	Example   string `json:"example,omitempty"`
	// Signed: the daemon verified its signature against a key it trusts (a catalog read off this
	// machine may offer an entry unsigned). Serial is its revision in the catalog, Version its
	// plugin's own.
	Signed  bool   `json:"signed,omitempty"`
	Serial  int    `json:"serial,omitempty"`
	Version string `json:"version,omitempty"`

	Settings []LibrarySetting `json:"settings,omitempty"` // what a person must supply
	Hosts    []string         `json:"hosts,omitempty"`    // where a declared credential would ride
	Tools    []string         `json:"tools,omitempty"`    // what it would expose to the model
	Uses     []string         `json:"uses,omitempty"`     // the base tools a guest may call: its cage
	Scopes   []string         `json:"scopes,omitempty"`   // what a sign-in would ask for
	URL      string           `json:"url,omitempty"`      // the server it would dial

	// What its product page says in words: its tools with what each does and the cell a chat will
	// hold at it, the secrets the host would hold for it, the hosts its code reaches, the household's
	// fields it reads.
	ToolInfo []LibraryTool   `json:"toolInfo,omitempty"`
	Secrets  []LibrarySecret `json:"secrets,omitempty"`
	Reach    []string        `json:"reach,omitempty"`
	Profile  []string        `json:"profile,omitempty"`
	// ServerChat is the cell a chat will hold at a tool of the server it dials, which lists its tools
	// only once connected: Ask, or Allow for one the server marks read-only. Absent without a server.
	ServerChat Cell `json:"serverChat,omitempty"`

	// Templates are its plugin's widget templates, each with the request accepting it with the
	// install covers (ADR-40); library.install accepts the ones it names by their hash.
	Templates []TemplateRequest `json:"templates,omitempty"`

	Skill    string `json:"skill,omitempty"`    // the whole SKILL.md
	Manifest string `json:"manifest,omitempty"` // the shared declaration
	Script   string `json:"script,omitempty"`   // the plugin artifact
}

// Payload is one thing an entry carries. Not a kind: an entry may carry several.
type Payload string

const (
	PayloadSkill  Payload = "skill"
	PayloadPlugin Payload = "plugin"
	PayloadMCP    Payload = "mcp"
)

// LibraryTool is one tool an entry would bring, as the model will see it, with what it does and the
// cell a chat will hold at it once installed, as the workspace's default layer gives it
// (workspace.ChatDefault): what the install review shows.
type LibraryTool struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Chat        Cell   `json:"chat"`
}

// LibrarySecret is one secret an entry would have the host hold for it: its name, what a client
// asks for (a Tankerkönig API key), and the host it would ride to. Never a value.
type LibrarySecret struct {
	Name  string `json:"name"`
	Label string `json:"label,omitempty"`
	Host  string `json:"host,omitempty"`
}

// LibraryCategory is one shelf of the Library, in the order the shelves stand (library.Categories).
type LibraryCategory struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// LibraryCategories are the Library's shelves.
func LibraryCategories() []LibraryCategory {
	return list(library.Categories, func(c library.Category) LibraryCategory { return LibraryCategory(c) })
}

// WidgetPreview is a widget template drawn from its demo answer: its view's kind and model, as a
// widget of it would send them (widget.Preview).
type WidgetPreview struct {
	View  string `json:"view"`
	Model any    `json:"model" tstype:"unknown"`
}

// LibrarySetting is one value an entry needs before it works, in the form a client renders a field
// from. It never carries a value — those are typed in after installing.
type LibrarySetting struct {
	Name     string   `json:"name"`
	Type     string   `json:"type"`
	Label    string   `json:"label,omitempty"`
	Example  string   `json:"example,omitempty"`
	Values   []string `json:"values,omitempty"`
	Optional bool     `json:"optional,omitempty"`
}

// Library is every entry of a catalog, each with its declarations summarised
// (library.Item.Summarize) so a client can show the grant without parsing JSON.
func Library(cat *library.Catalog) []LibraryEntry {
	return items(cat.Items, Entry)
}

// Entry is one catalog entry with what it carries and what it asks for.
func Entry(it library.Item) LibraryEntry {
	e := LibraryEntry{
		ID:          it.ID,
		Title:       it.Title,
		Description: it.Description,
		Homepage:    it.Homepage,
		Tags:        it.Tags,
		Carries:     Carried(it),
		Category:    it.Category,
		Featured:    it.Featured,
		Pitch:       it.Pitch,
		Publisher:   it.Publisher,
		Example:     it.Example,
		Signed:      it.Signature != "",
		Serial:      it.Serial,
		Skill:       it.Skill,
		Manifest:    it.Manifest,
		Script:      it.PluginScript,
	}
	sum := it.Summarize()
	e.Settings = list(sum.Settings, func(c extension.ConfigDecl) LibrarySetting {
		return LibrarySetting{
			Name: c.Name, Type: string(c.Type), Label: c.Label,
			Example: c.Example, Values: c.Values, Optional: c.Optional,
		}
	})
	e.Hosts, e.Tools, e.Uses, e.Scopes, e.URL = sum.Hosts, sum.Tools, sum.Uses, sum.Scopes, sum.URL
	// The listed tools are the plugin's; a server lists its own only once connected.
	chat := Cell(workspace.ChatDefault(extension.PayloadPlugin, false).String())
	e.ToolInfo = list(sum.Described, func(t library.Tool) LibraryTool {
		return LibraryTool{Name: t.Name, Description: t.Description, Chat: chat}
	})
	if it.Carries(extension.PayloadMCP) {
		e.ServerChat = Cell(workspace.ChatDefault(extension.PayloadMCP, false).String())
	}
	e.Secrets = list(sum.Secrets, func(c extension.CredentialDecl) LibrarySecret {
		return LibrarySecret{Name: c.Name, Label: c.Label, Host: c.Host}
	})
	e.Reach, e.Profile, e.Version = sum.Reach, sum.Profile, sum.Version
	e.Templates = templatesOf(it)
	return e
}

// templatesOf is an entry's widget templates with their requests, read from its plugin.json with the
// parser the daemon loads it with, under the name it is installed by; none when it carries no plugin
// or its manifest does not parse (the catalog's build refused that already).
func templatesOf(it library.Item) []TemplateRequest {
	if !it.Carries(extension.PayloadPlugin) {
		return nil
	}
	m, err := plugin.ParseManifest([]byte(it.PluginManifest), it.ID)
	if err != nil {
		return nil
	}
	defs, err := m.Definitions()
	if err != nil {
		return nil
	}
	var out []TemplateRequest
	for i, d := range defs {
		r := TemplateRequestOf(m.Widgets[i], d)
		// The catalog's build drew every demo; one that does not draw here shows no preview rather
		// than holding back the entry.
		if p, err := m.Preview(m.Widgets[i], time.Now(), time.Local); err == nil && p != nil {
			r.Preview = &WidgetPreview{View: p.View, Model: p.Model}
		}
		out = append(out, r)
	}
	return out
}

// Carried names what an entry brings.
func Carried(it library.Item) []Payload {
	return list(it.Payloads(), func(p extension.Payload) Payload { return Payload(p) })
}

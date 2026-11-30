package plugin_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/netgate"
	"github.com/efuturetoday/nocturn/internal/plugin"
	"github.com/efuturetoday/nocturn/internal/widget"
)

// fuelManifest is a plugin with every extension point: a widget template over its own tool, settings
// and the profile fields it reads.
func fuelManifest() plugin.Manifest {
	m := validManifest()
	m.Name = "fuel"
	m.Tools = []plugin.ToolDecl{{Name: "prices", ReadOnly: true, Parameters: []byte(`{"type":"object","properties":{"place":{"type":"string"}}}`),
		Target: extension.Target{Type: "glob", Args: []string{"/place"}}}}
	m.Settings = json.RawMessage(`{"type":"object","properties":{
		"radius":{"type":"integer","title":"Radius (km)","minimum":1,"maximum":25,"default":5},
		"fuel":{"type":"string","enum":["e5","e10","diesel"]}},"required":["fuel"]}`)
	m.Profile = []string{"places"}
	m.Hosts = []string{"creativecommons.tankerkoenig.de"}
	m.Widgets = []widget.Template{{
		ID: "cheapest", Title: "Cheapest fuel",
		Params:  json.RawMessage(`{"type":"object","properties":{"place":{"type":"string","default":"home","maxLength":32}}}`),
		Source:  widget.Source{Tool: "prices", Args: json.RawMessage(`{"place":"{{param.place}}"}`)},
		Refresh: widget.Of("interval", map[string]any{"every": "15m"}),
		Map:     widget.Mapping{"price": {Expr: "$.stations[0].price | number:3"}},
		View:    widget.Of("stat", map[string]any{"value": "price", "unit": "€"}),
		Controls: []widget.Variant{
			widget.Of("picker", map[string]any{"param": "place", "places": true}),
		},
	}}
	return m
}

func TestManifest_ExtensionPoints(t *testing.T) {
	m := fuelManifest()
	if err := m.Validate(); err != nil {
		t.Fatalf("a valid manifest was refused: %v", err)
	}
	m.Hosts = []string{"api.example.com", "127.0.0.1:8443", "creativecommons.tankerkoenig.de"}
	m.Credentials = []plugin.CredentialDecl{{Name: "key", Host: "creativecommons.tankerkoenig.de", Query: "apikey"}}
	if err := m.Validate(); err != nil {
		t.Fatalf("hosts and a credential on one were refused: %v", err)
	}
	if got := strings.Join(m.DeclaredHosts(), ","); got != "127.0.0.1:8443,api.example.com,creativecommons.tankerkoenig.de" {
		t.Fatalf("declared hosts = %s", got)
	}
	cfg, err := m.SettingsConfig()
	if err != nil {
		t.Fatal(err)
	}
	types := map[string]extension.Type{}
	for _, c := range cfg {
		types[c.Name] = c.Type
	}
	if types["radius"] != extension.TypeInt || types["fuel"] != extension.TypeEnum {
		t.Fatalf("settings as config = %+v", cfg)
	}

	for name, edit := range map[string]func(*plugin.Manifest){
		"template over another plugin's tool": func(m *plugin.Manifest) { m.Widgets[0].Source.Tool = "weather_forecast" },
		"template with an unknown view":       func(m *plugin.Manifest) { m.Widgets[0].View = widget.Of("gauge", map[string]any{}) },
		"template key over a base tool": func(m *plugin.Manifest) {
			m.Widgets[0].Controls = append(m.Widgets[0].Controls, widget.Of("action", map[string]any{
				"label": "Post", "source": map[string]any{"tool": "http_write", "args": map[string]any{"url": "https://example.com"}}}))
		},
		"template with a broken selector":     func(m *plugin.Manifest) { m.Widgets[0].Map = widget.Mapping{"price": {Expr: "stations[0]"}} },
		"template over a tool that may write": func(m *plugin.Manifest) { m.Tools[0].ReadOnly = false },
		"template with a free target":         func(m *plugin.Manifest) { m.Widgets[0].Controls = nil },
		"template with an unknown place": func(m *plugin.Manifest) {
			m.Widgets[0].Places = []widget.Place{"wall"}
		},
		"template that runs sometimes": func(m *plugin.Manifest) { m.Widgets[0].Runs = "sometimes" },
		"template id given twice":      func(m *plugin.Manifest) { m.Widgets = append(m.Widgets, m.Widgets[0]) },
		"template parameter nobody sets": func(m *plugin.Manifest) {
			m.Widgets[0].Source.Args = json.RawMessage(`{"place":"{{param.where}}"}`)
		},
		"free-text setting": func(m *plugin.Manifest) {
			m.Settings = json.RawMessage(`{"type":"object","properties":{"station":{"type":"string"}}}`)
		},
		"setting named as config": func(m *plugin.Manifest) { m.Config = []extension.ConfigDecl{{Name: "radius", Type: extension.TypeInt}} },
		"setting not a schema": func(m *plugin.Manifest) {
			m.Settings = json.RawMessage(`{"type":"object","properties":{"a":{"type":"object"}}}`)
		},
		"unknown profile field": func(m *plugin.Manifest) { m.Profile = []string{"birthday"} },
		"profile field twice":   func(m *plugin.Manifest) { m.Profile = []string{"places", "places"} },
		"host with a scheme":    func(m *plugin.Manifest) { m.Hosts = []string{"https://api.example.com"} },
		"host with a path":      func(m *plugin.Manifest) { m.Hosts = []string{"api.example.com/v1"} },
		"host as a pattern":     func(m *plugin.Manifest) { m.Hosts = []string{"*.example.com"} },
		"host in capitals":      func(m *plugin.Manifest) { m.Hosts = []string{"API.example.com"} },
		"host with a user":      func(m *plugin.Manifest) { m.Hosts = []string{"me@api.example.com"} },
		"host with a bad port":  func(m *plugin.Manifest) { m.Hosts = []string{"api.example.com:http"} },
		"host with a zero port": func(m *plugin.Manifest) { m.Hosts = []string{"api.example.com:08443"} },
		"host on https' port":   func(m *plugin.Manifest) { m.Hosts = []string{"api.example.com:443"} },
		"host on http's port":   func(m *plugin.Manifest) { m.Hosts = []string{"api.example.com:80"} },
		"host empty":            func(m *plugin.Manifest) { m.Hosts = []string{""} },
		"host twice":            func(m *plugin.Manifest) { m.Hosts = []string{"a.example.com", "a.example.com"} },
		"too many hosts": func(m *plugin.Manifest) {
			m.Hosts = nil
			for i := range 17 {
				m.Hosts = append(m.Hosts, fmt.Sprintf("h%d.example.com", i))
			}
		},
		"credential off the hosts": func(m *plugin.Manifest) {
			m.Credentials = []plugin.CredentialDecl{{Name: "key", Host: "other.example.com", Query: "apikey"}}
		},
	} {
		m := fuelManifest()
		edit(&m)
		if err := m.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		} else if !strings.Contains(err.Error(), "fuel") {
			t.Errorf("%s: the error does not name the plugin: %v", name, err)
		}
	}
}

// What the host hands a plugin's code beside its arguments reaches it, and only what it is handed.
func TestPlugin_ContextReachesTheGuest(t *testing.T) {
	src := `globalThis.plugin = { tools: { t: function (args, ctx) {
		return JSON.stringify({ radius: ctx.settings.radius, home: ctx.profile.places && ctx.profile.places[0].name, keys: Object.keys(ctx.profile) });
	} } };`
	p := plugin.New(jsPlugin("fuel", nil, src, plugin.ToolDecl{Name: "t", Parameters: []byte(`{"type":"object"}`)}), agentkit.ToolSet{})
	p.SetContext(func() plugin.Context {
		return plugin.Context{
			Settings: map[string]any{"radius": 5.0},
			Profile:  map[string]any{"places": []map[string]string{{"name": "home"}}},
		}
	})
	out, err := findTool(t, p, "fuel_t").Call(context.Background(), "{}")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out) != `{"radius":5,"home":"home","keys":["places"]}` {
		t.Fatalf("the guest saw %s", out)
	}

	bare := plugin.New(jsPlugin("fuel", nil, src, plugin.ToolDecl{Name: "t", Parameters: []byte(`{"type":"object"}`)}), agentkit.ToolSet{})
	out, err = findTool(t, bare, "fuel_t").Call(context.Background(), "{}")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out) != `{"keys":[]}` {
		t.Fatalf("a plugin without a context saw %s", out)
	}
}

// Every extension point validates through the one registry: its name prefixes its errors, and a
// point's config declarations reach the extension's config.
func TestPoints_OneRegistry(t *testing.T) {
	if got := strings.Join(plugin.Points(), ","); got != "hosts,widgets,settings,profile" {
		t.Fatalf("points = %s", got)
	}
	m := fuelManifest()
	m.Profile = []string{"birthday"}
	if err := m.Validate(); err == nil || !strings.Contains(err.Error(), "profile: field") {
		t.Fatalf("err = %v, want it named after its point", err)
	}
	cfg, err := fuelManifest().DeclaredConfig()
	if err != nil || len(cfg) != 2 {
		t.Fatalf("declared config = %+v, %v", cfg, err)
	}
}

// A declared host is matched by the network gate exactly as a request's URL names it: the port is
// part of the host, so a host with a port covers that port and not the bare host.
func TestManifest_HostsMatchAsTheNetworkGateDoes(t *testing.T) {
	for _, h := range []string{"api.example.com", "127.0.0.1:8443", "api.example.com:8443"} {
		m := fuelManifest()
		m.Hosts = []string{h}
		if err := m.Validate(); err != nil {
			t.Fatalf("%s: %v", h, err)
		}
		u, err := url.Parse("https://" + h + "/v1?q=1")
		if err != nil || !netgate.Match(h, u.Host) {
			t.Errorf("%s does not match a URL naming it (%v)", h, err)
		}
		if bare := u.Hostname(); bare != h && netgate.Match(h, bare) {
			t.Errorf("%s matches the bare host %s", h, bare)
		}
	}
}

// A template's definition is computed from plugin.json alone, so the install review and the
// workspace hold one hash; what the plugin's code reaches is in it.
func TestManifest_DefinitionsFromTheManifestAlone(t *testing.T) {
	m := fuelManifest()
	m.Uses = []string{"http_read"}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := plugin.ParseManifest(data, "fuel")
	if err != nil {
		t.Fatal(err)
	}
	if !parsed.Tools[0].ReadOnly {
		t.Fatal("readOnly did not survive plugin.json")
	}
	defs, err := parsed.Definitions()
	if err != nil || len(defs) != 1 {
		t.Fatalf("definitions = %+v, %v", defs, err)
	}
	d := defs[0]
	if d.Holder != widget.TemplateHolder("fuel", "cheapest") || len(d.Calls) != 1 ||
		d.Calls[0].Args != `{"place":"{{places}}"}` || d.Calls[0].Tool != "fuel_prices" {
		t.Fatalf("definition = %+v", d)
	}
	if strings.Join(d.Reach, ",") != "host creativecommons.tankerkoenig.de,uses http_read" {
		t.Errorf("reach = %v", d.Reach)
	}
	m.Hosts = append(m.Hosts, "other.example")
	again, err := m.Definitions()
	if err != nil || again[0].Hash == d.Hash {
		t.Errorf("another host kept the definition's hash: %v", err)
	}
	if _, err := plugin.ParseManifest([]byte(strings.Replace(string(data), `"readOnly":true`, `"readOnly":"yes"`, 1)), "fuel"); err == nil {
		t.Error("readOnly that is no boolean was accepted")
	}
}

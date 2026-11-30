package serve

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/profile"
	"github.com/efuturetoday/nocturn/internal/view"
	"github.com/efuturetoday/nocturn/internal/widget"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

type noCalls struct{}

func (noCalls) Call(context.Context, permtree.Holder, string, string, bool) (string, error) {
	return "", nil
}

// The widget and profile messages, pinned byte for byte as the app reads them, built through the
// mappings the handlers use.
func TestWireShape_Widgets(t *testing.T) {
	e, err := widget.New(widget.Config{Path: filepath.Join(t.TempDir(), widget.StoreFile), Kinds: widget.Builtin(), Caller: noCalls{},
		ReadOnly: func(string) bool { return true }})
	if err != nil {
		t.Fatal(err)
	}
	w := widget.Widget{
		Spec: widget.Spec{Name: "fuel", Title: "Fuel",
			Source:  widget.Source{Tool: "fuel_prices", Args: json.RawMessage(`{"fuel":"{{param.fuel}}"}`)},
			Refresh: widget.Of("interval", map[string]string{"every": "15m"}),
			Map:     widget.Mapping{"price": {Expr: "$.price"}},
			Params:  map[string]string{"fuel": "e5"}},
		View: widget.Of("stat", map[string]string{"value": "price", "unit": "€"}),
		Controls: []widget.Variant{widget.Of("segment", map[string]any{"param": "fuel",
			"options": []widget.Option{{Label: "E5", Value: "e5"}, {Label: "Diesel", Value: "diesel"}}})},
	}
	if _, err := e.PutWidget(w, "owner", false); err != nil {
		t.Fatal(err)
	}
	upd := widgetUpdate("main", e, widget.Event{Kind: widget.KindWidget, Name: "fuel"})
	upd.Widget.Spec = json.RawMessage(`{}`) // the description is the engine's JSON, pinned in internal/widget
	lat, lon := 52.5, 13.4

	for _, tc := range []struct {
		name string
		msg  any
		want string
	}{
		{
			"widget.update", upd,
			`{"type":"widget.update","ws":"main","name":"fuel","widget":{"name":"fuel","title":"Fuel","kind":"widget","status":"pending","view":"stat","controls":[{"kind":"segment","model":{"param":"fuel","options":[{"label":"E5","value":"e5"},{"label":"Diesel","value":"diesel"}],"selected":"e5"}}],"by":"owner","spec":{}}}`,
		},
		{
			"widget.layout", widgetEvent("main", e, widget.Event{Layout: true}),
			`{"type":"widget.layout","ws":"main","home":[{"name":"fuel","size":"small"}]}`,
		},
		{
			"widget.update removed", widgetUpdate("main", e, widget.Event{Kind: widget.KindWatch, Name: "parcel", Removed: true}),
			`{"type":"widget.update","ws":"main","name":"parcel","removed":true}`,
		},
		{
			"widget.request", WidgetRequestInfo{Type: "widget.request", Ws: "main", Request: view.WidgetRequestOf(workspace.StandingAccess{
				Name: "fuel", Kind: widget.KindWidget, Holder: permtree.Widget("fuel"), Hash: "abc",
				Tools: []workspace.StandingTool{{Tool: "fuel_prices", Node: "plugin/fuel/prices", Targets: []string{"home"}, Proposed: permtree.Allow, Held: permtree.Off}},
			})},
			`{"type":"widget.request","ws":"main","request":{"name":"fuel","kind":"widget","holder":"widget:fuel","hash":"abc","accepted":false,"tools":[{"tool":"fuel_prices","node":"plugin/fuel/prices","targets":["home"],"proposed":"allow","held":"off"}]}}`,
		},
		{
			"widget.control", WidgetControlResult{Type: "widget.control", Ws: "main", Name: "fuel", Index: 2, Result: widget.ActionResult{Answer: "ok"}},
			`{"type":"widget.control","ws":"main","name":"fuel","index":2,"result":{"answer":"ok"}}`,
		},
		{
			"profile", ProfileInfo{Type: "profile", Ws: "main", Profile: view.ProfileOf(
				profile.Profile{Places: []profile.Place{{Name: "home", Lat: &lat, Lon: &lon}}, Units: profile.Metric},
				[]workspace.ProfileAccess{{Extension: "weather", Fields: map[profile.Field]bool{profile.FieldPlaces: true, profile.FieldUnits: false}}})},
			`{"type":"profile","ws":"main","profile":{"places":[{"name":"home","lat":52.5,"lon":13.4}],"units":"metric","missing":["language","timeZone"],"access":[{"extension":"weather","fields":[{"field":"places","granted":true},{"field":"units","granted":false}]}]}}`,
		},
		{
			"profile empty", ProfileInfo{Type: "profile", Ws: "main", Profile: view.ProfileOf(profile.Profile{}, nil)},
			`{"type":"profile","ws":"main","profile":{"places":[],"missing":["places.home","language","units","timeZone"],"access":[]}}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := json.Marshal(tc.msg)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Errorf("wire changed\n got: %s\nwant: %s", got, tc.want)
			}
		})
	}
}

// The owner makes a widget from the app, accepted at once: its request lists the tool, its column is
// set, and listing it shows it; a device of another class gets nothing of the domain.
func TestWidgetCommands(t *testing.T) {
	c := helperAgent(t, fakeLLM{}, "")
	w := map[string]any{
		"name": "clock", "title": "Clock",
		"source":  map[string]any{"tool": "time_now"},
		"refresh": map[string]any{"interval": map[string]string{"every": "5m"}},
		"map":     map[string]string{"now": "$"},
		"view":    map[string]any{"stat": map[string]string{"value": "now"}},
	}
	c.run(t, map[string]any{"cmd": "widget.create", "ws": "main", "widget": w, "accept": true})
	info := next[WidgetRequestInfo](t, c)
	if !info.Request.Accepted || len(info.Request.Tools) != 1 || info.Request.Tools[0].Held != "allow" {
		t.Fatalf("after creating and accepting: %+v", info.Request)
	}
	c.run(t, map[string]any{"cmd": "widget.list", "ws": "main"})
	list := next[WidgetList](t, c)
	if len(list.Widgets) != 1 || list.Widgets[0].Name != "clock" || list.Templates == nil {
		t.Fatalf("list = %+v", list)
	}
	c.run(t, map[string]any{"cmd": "widget.create", "ws": "main", "widget": w})
	recvError(t, c, "exists")
	c.run(t, map[string]any{"cmd": "widget.accept", "ws": "main", "name": "clock", "hash": "stale"})
	recvError(t, c, "changed")
	c.run(t, map[string]any{"cmd": "profile.set", "ws": "main", "profile": map[string]any{"units": "furlongs", "places": []any{}}})
	recvError(t, c, "units")

	c.can = capabilitiesOf(auth.ClassAppliance)
	for _, cmd := range []string{"widget.list", "widget.accept", "profile.get"} {
		c.run(t, map[string]any{"cmd": cmd, "ws": "main", "name": "clock"})
		recvError(t, c, "may not")
	}
}

// Home is arranged over the wire: the list carries it, an arrangement reaches every device as
// widget.layout, and one with an unknown widget or a size the view refuses is refused whole; only a
// device that may manage arranges.
func TestWidgetLayout(t *testing.T) {
	c := helperAgent(t, fakeLLM{}, "")
	ws, _ := c.workspace(context.Background(), "main")
	ws.(observed).OnStandingChange(func(ev widget.Event) { c.hub.broadcast(widgetEvent("main", ws.Widgets(), ev)) })
	mk := func(name, view string, cfg map[string]string) {
		c.run(t, map[string]any{"cmd": "widget.create", "ws": "main", "widget": map[string]any{
			"name": name, "title": name,
			"source":  map[string]any{"tool": "time_now"},
			"refresh": map[string]any{"interval": map[string]string{"every": "5m"}},
			"map":     map[string]any{"now": "$", "rows": map[string]any{"each": "$.rows[*]", "fields": map[string]string{"t": "@.t"}}},
			"view":    map[string]any{view: cfg},
		}})
		next[WidgetRequestInfo](t, c)
	}
	mk("clock", "stat", map[string]string{"value": "now"})
	mk("agenda", "list", map[string]string{"items": "rows", "title": "t"})
	drain(c)

	c.run(t, map[string]any{"cmd": "widget.list", "ws": "main"})
	list := next[WidgetList](t, c)
	if want := []view.WidgetPin{{Name: "clock", Size: "small"}, {Name: "agenda", Size: "wide"}}; !slices.Equal(list.Home, want) {
		t.Fatalf("home = %+v, want %+v", list.Home, want)
	}

	c.run(t, map[string]any{"cmd": "widget.layout", "ws": "main", "home": []map[string]string{{"name": "agenda", "size": "tall"}, {"name": "clock", "size": "wide"}}})
	got := next[WidgetLayout](t, c)
	if want := []view.WidgetPin{{Name: "agenda", Size: "tall"}, {Name: "clock", Size: "wide"}}; got.Ws != "main" || !slices.Equal(got.Home, want) {
		t.Fatalf("broadcast = %+v", got)
	}
	// An arrangement as it stands changes nothing, and still answers the device that sent it.
	c.run(t, map[string]any{"cmd": "widget.layout", "ws": "main", "home": []map[string]string{{"name": "agenda", "size": "tall"}}})
	if again := next[WidgetLayout](t, c); !slices.Equal(again.Home, got.Home) {
		t.Fatalf("unchanged = %+v", again)
	}

	for _, tc := range []struct {
		home []map[string]string
		says string
	}{
		{[]map[string]string{{"name": "ghost", "size": "small"}}, "no widget"},
		{[]map[string]string{{"name": "agenda", "size": "small"}}, "not small"},
		{[]map[string]string{{"name": "clock", "size": "tall"}}, "not tall"},
	} {
		c.run(t, map[string]any{"cmd": "widget.layout", "ws": "main", "home": tc.home})
		recvError(t, c, tc.says)
	}
	if home := view.WidgetHome(ws.Widgets()); !slices.Equal(home, got.Home) {
		t.Fatalf("a refused arrangement changed Home: %+v", home)
	}

	// Deleting a widget takes it off Home, and every device is told.
	c.run(t, map[string]any{"cmd": "widget.delete", "ws": "main", "name": "agenda"})
	if after := next[WidgetLayout](t, c); !slices.Equal(after.Home, []view.WidgetPin{{Name: "clock", Size: "wide"}}) {
		t.Fatalf("after delete = %+v", after)
	}

	c.can = capabilitiesOf(auth.ClassAppliance)
	c.run(t, map[string]any{"cmd": "widget.layout", "ws": "main", "home": []map[string]string{}})
	recvError(t, c, "may not")
}

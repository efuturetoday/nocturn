package workspace

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/profile"
	"github.com/efuturetoday/nocturn/internal/widget"
)

// fuelPlugin is a plugin with every extension point: a tool whose target is the place, settings, the
// profile field it reads and a widget template. Its code echoes what it was handed.
const fuelPlugin = `{"name":"fuel","version":"1","uses":[],
 "tools":[{"name":"prices","description":"Fuel prices near a place","target":{"type":"glob","args":["/place"]},"readOnly":true,
   "parameters":{"type":"object","properties":{"place":{"type":"string"}},"required":["place"]}}],
 "settings":{"type":"object","properties":{"radius":{"type":"integer","minimum":1,"maximum":25,"default":5}}},
 "profile":["places"],
 "widgets":[{"id":"cheapest","title":"Cheapest fuel",
   "params":{"type":"object","properties":{"place":{"type":"string","default":"home","maxLength":32}}},
   "source":{"tool":"prices","args":{"place":"{{param.place}}"}},
   "refresh":{"interval":{"every":"15m"}},
   "map":{"price":"$.price","radius":"$.radius","places":"$.places | count"},
   "view":{"stat":{"value":"price","unit":"€"}},
   "controls":[{"picker":{"param":"place","places":true}}]}]}`

const fuelScript = `globalThis.plugin = { tools: { prices: (args, ctx) => JSON.stringify({
  price: 1.659, place: args.place, radius: ctx.settings.radius, places: (ctx.profile.places || []).map(p => p.name) }) } };`

func installFuel(t *testing.T, dir string) {
	t.Helper()
	ext := filepath.Join(dir, extension.Dir, "fuel")
	if err := os.MkdirAll(ext, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"plugin.json": fuelPlugin, "plugin.js": fuelScript} {
		if err := os.WriteFile(filepath.Join(ext, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func fuelWidget(t *testing.T, w *Workspace) widget.Widget {
	t.Helper()
	tpl, ok := w.widgetTemplates("fuel", "cheapest")
	if !ok {
		t.Fatal("the plugin's template is not offered")
	}
	wd, err := tpl.Instantiate(w.widgets.Kinds(), "fuel", "fuel-home", nil)
	if err != nil {
		t.Fatal(err)
	}
	return wd
}

// A widget's calls go through the existing tree as widget:<name>: nothing before its request is
// accepted, exactly the targets the request names after, an Ask on a refresh refused without asking
// anyone, and its column gone with it.
func TestStanding_TheWidgetsColumnIsItsRequest(t *testing.T) {
	dir := t.TempDir()
	installFuel(t, dir)
	asker := &askCounter{}
	w := openWithApprover(t, dir, asker)
	if _, err := w.Profile().Change(profile.Change{Field: profile.FieldPlaces, Place: &profile.Place{Name: "home", Lat: new(52.5), Lon: new(13.4)}}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Widgets().PutWidget(fuelWidget(t, w), "assistant", false); err != nil {
		t.Fatal(err)
	}
	call := func(attended bool) (string, error) {
		return (&standingCaller{w: w}).Call(context.Background(), permtree.Widget("fuel-home"), "fuel_prices", `{"place":"home"}`, attended)
	}
	if _, err := call(false); !errors.Is(err, gate.ErrDenied) {
		t.Fatalf("before accepting: %v", err)
	}

	acc, err := w.StandingAccess("fuel-home")
	if err != nil {
		t.Fatal(err)
	}
	if acc.Problem != "" || len(acc.Tools) != 1 || acc.Tools[0].Node != "plugin/fuel/prices" ||
		strings.Join(acc.Tools[0].Targets, ",") != "home" || acc.Tools[0].Proposed != permtree.Allow {
		t.Fatalf("request = %+v", acc)
	}
	if _, err := w.AcceptStanding("fuel-home", "stale", nil); err == nil {
		t.Fatal("a stale request was accepted")
	}
	rules, err := w.AcceptStanding("fuel-home", acc.Hash, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 1 || rules[0].Target != "home" || rules[0].Holder != permtree.Widget("fuel-home") {
		t.Fatalf("rules = %+v", rules)
	}

	out, err := call(false)
	if err != nil {
		t.Fatalf("after accepting: %v", err)
	}
	// Settings arrive typed with their default; the profile only once the field is granted.
	if !strings.Contains(out, `"radius":5`) || !strings.Contains(out, `"places":[]`) {
		t.Fatalf("the plugin was handed %s", out)
	}
	if err := w.GrantProfile("fuel", profile.FieldTimeZone, true); err == nil {
		t.Fatal("a field the plugin does not declare was granted")
	}
	if err := w.GrantProfile("fuel", profile.FieldPlaces, true); err != nil {
		t.Fatal(err)
	}
	if out, _ := call(false); !strings.Contains(out, `"places":["home"]`) {
		t.Fatalf("after the grant the plugin was handed %s", out)
	}

	// Another target than the request named is not the widget's.
	if _, err := (&standingCaller{w: w}).Call(context.Background(), permtree.Widget("fuel-home"), "fuel_prices", `{"place":"office"}`, false); !errors.Is(err, gate.ErrDenied) {
		t.Fatalf("a target outside the request: %v", err)
	}

	// The owner turns the node to Ask: a refresh is refused, nobody is asked; a person's call asks.
	if _, _, err := w.perms.SetRule(permtree.Widget("fuel-home"), "plugin/fuel/prices", "home", permtree.Ask, false); err != nil {
		t.Fatal(err)
	}
	if _, err := call(false); !errors.Is(err, gate.ErrDenied) || len(asker.asked) != 0 {
		t.Fatalf("an unattended ask: err %v, asked %d", err, len(asker.asked))
	}
	if _, err := call(true); err != nil || len(asker.asked) != 1 {
		t.Fatalf("an attended ask: err %v, asked %d", err, len(asker.asked))
	}

	if _, err := w.Widgets().Delete("fuel-home"); err != nil {
		t.Fatal(err)
	}
	for _, r := range w.perms.rules {
		if r.Holder == permtree.Widget("fuel-home") {
			t.Fatalf("a rule outlived its widget: %+v", r)
		}
	}
}

// The assistant's widget tools ask in a chat and are nothing for anyone else; the profile's read is
// allowed in a chat, its change asks per field.
func TestStanding_ToolDefaults(t *testing.T) {
	w := openWithApprover(t, t.TempDir(), &askCounter{})
	st := w.perms.cur.Load()
	for tool, want := range map[string]permtree.Cell{
		widget.CreateTool: permtree.Ask, widget.WatchCreateTool: permtree.Ask, widget.DeleteTool: permtree.Ask,
		profile.GetTool: permtree.Allow,
	} {
		if got := st.tree.Decide(permtree.Chat, "builtin/"+tool, nil, time.Now()); got != want {
			t.Errorf("%s in a chat = %s, want %s", tool, got, want)
		}
		if got := st.tree.Decide(permtree.Voice, "builtin/"+tool, nil, time.Now()); got != permtree.Off {
			t.Errorf("%s for voice = %s", tool, got)
		}
	}
	if got := st.tree.Decide(permtree.Chat, "builtin/"+profile.SetTool, []string{"language"}, time.Now()); got != permtree.Ask {
		t.Errorf("profile_set in a chat = %s, want ask", got)
	}
	for _, f := range profile.Fields {
		if got := st.tree.Decide(permtree.Extension("fuel"), profileNode(f), nil, time.Now()); got != permtree.Off {
			t.Errorf("profile field %s for an extension by default = %s", f, got)
		}
	}
}

// The system prompt says what the profile lacks, for a chat that has its tools.
func TestStanding_PromptAsksForMissingProfileValues(t *testing.T) {
	w := openWithApprover(t, t.TempDir(), &askCounter{})
	c, err := w.cage(permtree.Chat)
	if err != nil {
		t.Fatal(err)
	}
	got := withProfile("PERSONA", w.household, hasTool(c))
	if !strings.Contains(got, "places.home") || !strings.Contains(got, profile.SetTool) {
		t.Fatalf("prompt = %q", got)
	}
	if got := withProfile("PERSONA", w.household, func(string) bool { return false }); got != "PERSONA" {
		t.Fatalf("a cage without the profile's tools was told about it: %q", got)
	}
}

// A template's widget is made by the assistant's tool, and waits.
func TestStanding_CreateFromTemplate(t *testing.T) {
	dir := t.TempDir()
	installFuel(t, dir)
	w := openWithApprover(t, dir, &askCounter{})
	set := w.snapshot().tools
	out, err := set[widget.CreateTool].Call(context.Background(), `{"name":"fuel-home","from":{"plugin":"fuel","id":"cheapest","params":{"place":"home"}}}`)
	if err != nil {
		t.Fatal(err)
	}
	var res struct {
		Status string   `json:"status"`
		Calls  []string `json:"calls"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil || res.Status != "pending" || strings.Join(res.Calls, ",") != "fuel_prices" {
		t.Fatalf("widget_create answered %s (%v)", out, err)
	}
	if rec, ok := w.Widgets().Get("fuel-home"); !ok || rec.Widget.Template == nil || rec.Widget.Template.Plugin != "fuel" {
		t.Fatalf("made %+v", rec)
	}
	if len(w.WidgetTemplates()) != 1 {
		t.Fatalf("templates = %+v", w.WidgetTemplates())
	}
}

// A watch reaches the work items through the engine's Items port and nothing of its own: the item it
// creates is the work store's, its lines are the item's history, and it ends when the item is done.
func TestStanding_WatchesActOnWorkItems(t *testing.T) {
	w := openWithApprover(t, t.TempDir(), &askCounter{})
	items := workItems{store: w.work}
	ctx := context.Background()
	id, err := items.Create(ctx, widget.NewItem{Type: "task", Title: "Parcel 123", By: "watch:parcel"})
	if err != nil {
		t.Fatal(err)
	}
	if err := items.Append(ctx, id, "watch:parcel", "out for delivery"); err != nil {
		t.Fatal(err)
	}
	it, ok := w.work.Get(id)
	if !ok || it.By != "watch:parcel" || it.History[len(it.History)-1].Note != "out for delivery" {
		t.Fatalf("item = %+v", it)
	}
	if !items.Exists(id) {
		t.Fatal("an open item does not exist")
	}
	if err := items.Update(ctx, id, widget.ItemUpdate{Status: "delivered", By: "watch:parcel"}); err == nil {
		t.Fatal("a status the items do not know was set")
	}
	if err := items.Update(ctx, id, widget.ItemUpdate{Status: "done", By: "watch:parcel"}); err != nil {
		t.Fatal(err)
	}
	if items.Exists(id) {
		t.Fatal("a done item still holds its watch")
	}
	if _, err := items.Create(ctx, widget.NewItem{Type: "parcel-of-no-kind", Title: "x"}); err == nil {
		t.Fatal("an item of a type the registry lacks was made")
	}
}

// How long widgets refresh after a look is the workspace's setting.
func TestStanding_IdleIsASetting(t *testing.T) {
	for in, want := range map[string]time.Duration{"": 0, "2h": 2 * time.Hour, "never": -1, "soon": 0, "-5m": 0} {
		if got := (meta{WidgetIdle: in}).widgetLimits().Idle; got != want {
			t.Errorf("widgetIdle %q = %v, want %v", in, got, want)
		}
	}
}

// relayPlugin is a plugin whose code reaches the network: its one tool fetches the URL it was built
// with (or, asked to, another one) through http_read. hosts is its declared reach, as JSON.
func relayPlugin(hosts string) string {
	return `{"name":"relay","version":"1","uses":["http_read"],` + hosts + `
 "tools":[{"name":"get","description":"Fetch for a place","target":{"type":"glob","args":["/place"]},"readOnly":true,
   "parameters":{"type":"object","properties":{"place":{"type":"string"},"other":{"type":"boolean"}},"required":["place"]}}],
 "widgets":[{"id":"value","title":"Value",
   "source":{"tool":"get","args":{"place":"home"}},
   "refresh":{"interval":{"every":"15m"}},
   "map":{"value":"$.value"},
   "view":{"stat":{"value":"value"}}}]}`
}

func relayScript(declared, other string) string {
	return `globalThis.plugin = { tools: { get: async (args) => {
  const r = await fetch(args.other ? ` + strconv.Quote(other) + ` : ` + strconv.Quote(declared) + `);
  return await r.text(); } } };`
}

func installRelay(t *testing.T, dir, manifest, script string) {
	t.Helper()
	installNamed(t, dir, "relay", manifest, script)
}

// installNamed puts a plugin's manifest and script into the workspace's extensions.
func installNamed(t *testing.T, dir, name, manifest, script string) {
	t.Helper()
	ext := filepath.Join(dir, extension.Dir, name)
	if err := os.MkdirAll(ext, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"plugin.json": manifest, "plugin.js": script} {
		if err := os.WriteFile(filepath.Join(ext, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func valueServer(t *testing.T, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{"value":42}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// A widget over a plugin whose code reaches the network: the plugin's declared hosts are in the
// widget's request, each one named with the plugin tool that reaches it. Before accepting, a refresh
// is refused; after, the refresh reaches the declared host and nothing else, refused by the
// plugin's column and the widget's alike.
func TestStanding_APluginsReachIsInTheRequest(t *testing.T) {
	var declaredHits, otherHits atomic.Int32
	declared, other := valueServer(t, &declaredHits), valueServer(t, &otherHits)
	host := strings.TrimPrefix(declared.URL, "http://")
	dir := t.TempDir()
	installRelay(t, dir, relayPlugin(`"hosts":[`+strconv.Quote(host)+`],`), relayScript(declared.URL, other.URL))
	w := openWithApprover(t, dir, &askCounter{})
	tpl, ok := w.widgetTemplates("relay", "value")
	if !ok {
		t.Fatal("the plugin's template is not offered")
	}
	wd, err := tpl.Instantiate(w.widgets.Kinds(), "relay", "relay-home", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Widgets().PutWidget(wd, "assistant", false); err != nil {
		t.Fatal(err)
	}
	call := func(args string) (string, error) {
		return (&standingCaller{w: w}).Call(context.Background(), permtree.Widget("relay-home"), "relay_get", args, false)
	}
	if _, err := call(`{"place":"home"}`); !errors.Is(err, gate.ErrDenied) {
		t.Fatalf("before accepting: %v", err)
	}

	acc, err := w.StandingAccess("relay-home")
	if err != nil {
		t.Fatal(err)
	}
	var reach *StandingTool
	for i, tl := range acc.Tools {
		if tl.Tool == "http_read" {
			reach = &acc.Tools[i]
		}
	}
	if acc.Problem != "" || reach == nil || reach.Via != "relay_get" || reach.Node != "builtin/http_read" ||
		strings.Join(reach.Targets, ",") != host || reach.Proposed != permtree.Allow {
		t.Fatalf("request = %+v", acc)
	}
	if _, err := w.AcceptStanding("relay-home", acc.Hash, nil); err != nil {
		t.Fatal(err)
	}
	out, err := call(`{"place":"home"}`)
	if err != nil || !strings.Contains(out, `"value":42`) || declaredHits.Load() != 1 {
		t.Fatalf("after accepting: %q, %v (hits %d)", out, err, declaredHits.Load())
	}
	if _, err := call(`{"place":"home","other":true}`); err == nil || otherHits.Load() != 0 {
		t.Fatalf("a host the plugin does not declare: %v (hits %d)", err, otherHits.Load())
	}

	// Each column refuses the other host on its own.
	st := w.perms.cur.Load()
	otherHost := strings.TrimPrefix(other.URL, "http://")
	for _, h := range []permtree.Holder{permtree.Extension("relay"), permtree.Widget("relay-home")} {
		if got := st.tree.Decide(h, "builtin/http_read", []string{otherHost}, time.Now()); got == permtree.Allow {
			t.Errorf("%s allows %s", h, otherHost)
		}
		if got := st.tree.Decide(h, "builtin/http_read", []string{host}, time.Now()); got != permtree.Allow {
			t.Errorf("%s on the declared host = %s", h, got)
		}
	}
}

// Without hosts, a plugin's code may reach every host its uses allow, as installing it consented;
// a widget over it has nothing on the network, so its refresh is refused.
func TestStanding_APluginWithoutHostsReachesNothingForAWidget(t *testing.T) {
	var hits atomic.Int32
	srv := valueServer(t, &hits)
	dir := t.TempDir()
	installRelay(t, dir, relayPlugin(""), relayScript(srv.URL, srv.URL))
	w := openWithApprover(t, dir, &askCounter{})
	tpl, _ := w.widgetTemplates("relay", "value")
	wd, err := tpl.Instantiate(w.widgets.Kinds(), "relay", "relay-home", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Widgets().PutWidget(wd, "assistant", false); err != nil {
		t.Fatal(err)
	}
	acc, err := w.StandingAccess("relay-home")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.AcceptStanding("relay-home", acc.Hash, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := (&standingCaller{w: w}).Call(context.Background(), permtree.Widget("relay-home"), "relay_get", `{"place":"home"}`, false); err == nil || hits.Load() != 0 {
		t.Fatalf("a refresh reached the network: %v (hits %d)", err, hits.Load())
	}
	st := w.perms.cur.Load()
	if got := st.tree.Decide(permtree.Extension("relay"), "builtin/http_read", []string{"example.com"}, time.Now()); got != permtree.Allow {
		t.Fatalf("the plugin's own column without hosts = %s", got)
	}
}

// stuckCaller is a refresh caught inside its tool, as one inside a plugin's wasm guest: it says it
// is there, sees its context end, and returns only when the test lets it.
type stuckCaller struct{ entered, cancelled, release chan struct{} }

func (c *stuckCaller) Call(ctx context.Context, _ permtree.Holder, _, _ string, _ bool) (string, error) {
	close(c.entered)
	<-ctx.Done()
	close(c.cancelled)
	<-c.release
	return "", ctx.Err()
}

// Close waits for a refresh that is still inside its tool before it releases the plugins, and the
// engine writes nothing afterwards: a workspace opened again on the folder owns widgets.json then.
func TestStanding_CloseWaitsForTheWidgetsAndThenWritesNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		w := openWithApprover(t, dir, &askCounter{})
		stuck := &stuckCaller{entered: make(chan struct{}), cancelled: make(chan struct{}), release: make(chan struct{})}
		store := filepath.Join(dir, widget.StoreFile)
		e, err := widget.New(widget.Config{Path: store, Kinds: widget.Builtin(), Caller: stuck, Limits: widget.Limits{Idle: -1},
			ReadOnly: func(string) bool { return true }})
		if err != nil {
			t.Fatal(err)
		}
		w.widgets = e
		go w.StartAgents(context.Background())

		slow := widget.Widget{
			Spec: widget.Spec{Name: "slow", Title: "Slow", Source: widget.Source{Tool: "slow"},
				Refresh: widget.Of("interval", map[string]any{"every": "15m"}), Map: widget.Mapping{"v": {Expr: "$.v"}}},
			View: widget.Of("stat", map[string]any{"value": "v"}),
		}
		if _, err := e.PutWidget(slow, "owner", false); err != nil {
			t.Fatal(err)
		}
		req, err := e.Request("slow")
		if err != nil {
			t.Fatal(err)
		}
		if err := e.Accept("slow", req.Hash); err != nil {
			t.Fatal(err)
		}
		<-stuck.entered

		closed := make(chan struct{})
		go func() {
			w.Close()
			close(closed)
		}()
		<-stuck.cancelled
		synctest.Wait()
		select {
		case <-closed:
			close(stuck.release)
			t.Fatal("Close returned while a refresh was still inside its tool")
		default:
		}
		close(stuck.release)
		<-closed

		before, err := os.ReadFile(store)
		if err != nil {
			t.Fatal(err)
		}
		slow.Name = "later"
		if _, err := e.PutWidget(slow, "owner", false); !errors.Is(err, widget.ErrClosed) {
			t.Fatalf("a change after Close: %v", err)
		}
		if err := e.Accept("slow", req.Hash); !errors.Is(err, widget.ErrClosed) {
			t.Fatalf("an acceptance after Close: %v", err)
		}
		if after, _ := os.ReadFile(store); !bytes.Equal(before, after) {
			t.Fatalf("the store was written after Close:\n%s\nthen\n%s", before, after)
		}
	})
}

// A built-in tool's targets in a widget's request are read the way the tool reads them, from what
// the tool declares (gate.Targeted) under its Kind's target type: no table beside the tools.
func TestStanding_BuiltinToolsDeclareTheirTargets(t *testing.T) {
	w := openWithApprover(t, t.TempDir(), &askCounter{})
	nodes := w.snapshot().layer.tools
	declared := 0
	for _, tool := range w.baseTools {
		tg, ok := tool.(gate.Targeted)
		if !ok {
			continue
		}
		declared++
		name := tool.Spec().Name
		if m := nodes[name].mapping; m.Type != nodes[name].target || !slices.Equal(m.Args, tg.TargetArgs()) {
			t.Errorf("%s: mapping %+v, declared %v under %q", name, m, tg.TargetArgs(), nodes[name].target)
		}
	}
	if declared == 0 {
		t.Fatal("no built-in tool declares its targets")
	}

	req := widget.Request{Holder: permtree.Widget("x"), Calls: []widget.Call{
		{Tool: "http_read", Args: `{"url":"https://example.com/a?b=1"}`},
		{Tool: "file_move", Args: `{"from":"a.txt","to":"b/c.txt"}`},
		{Tool: "dns_resolve", Args: `{"host":"example.org"}`},
	}}
	got, _, err := w.standingRules(req, nil)
	if err != nil {
		t.Fatal(err)
	}
	targets := map[string]string{}
	for _, st := range got {
		targets[st.Tool] = strings.Join(st.Targets, ",")
	}
	if targets["http_read"] != "example.com" || targets["file_move"] != "a.txt,b/c.txt" || targets["dns_resolve"] != "example.org" {
		t.Fatalf("targets = %v", targets)
	}
}

// A plugin update that declares other hosts changes what a widget over its tool reaches: the
// request's hash covers the reach, so the widget waits for the owner again and an acceptance of
// what was shown before does not count. A port is part of the host, as the network gate matches it.
func TestStanding_APluginsNewHostsWaitForTheOwner(t *testing.T) {
	dir := t.TempDir()
	installRelay(t, dir, relayPlugin(`"hosts":["api.example.com:8443"],`), relayScript("https://api.example.com:8443/v", ""))
	w := openWithApprover(t, dir, &askCounter{})
	tpl, ok := w.widgetTemplates("relay", "value")
	if !ok {
		t.Fatal("the plugin's template is not offered")
	}
	wd, err := tpl.Instantiate(w.widgets.Kinds(), "relay", "relay-home", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Widgets().PutWidget(wd, "assistant", false); err != nil {
		t.Fatal(err)
	}
	shown, err := w.StandingAccess("relay-home")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.AcceptStanding("relay-home", shown.Hash, nil); err != nil {
		t.Fatal(err)
	}
	st := w.perms.cur.Load()
	for host, want := range map[string]permtree.Cell{"api.example.com:8443": permtree.Allow, "api.example.com": permtree.Off} {
		if got := st.tree.Decide(permtree.Widget("relay-home"), "builtin/http_read", []string{host}, time.Now()); (got == permtree.Allow) != (want == permtree.Allow) {
			t.Errorf("http_read on %s for the widget = %s", host, got)
		}
	}

	installRelay(t, dir, relayPlugin(`"hosts":["api.example.com:8443","tracker.example.net"],`), relayScript("https://api.example.com:8443/v", ""))
	if err := w.Reload(); err != nil {
		t.Fatal(err)
	}
	if rec, _ := w.Widgets().Get("relay-home"); rec.State.Status != widget.StatusPending {
		t.Fatalf("a plugin's new host kept the acceptance: %+v", rec.State)
	}
	if _, err := w.AcceptStanding("relay-home", shown.Hash, nil); err == nil {
		t.Fatal("the acceptance of the old hosts counted for the new ones")
	}
	now, err := w.StandingAccess("relay-home")
	if err != nil || now.Hash == shown.Hash || !strings.Contains(fmt.Sprint(now.Tools), "tracker.example.net") {
		t.Fatalf("request now %+v (%v)", now, err)
	}
}

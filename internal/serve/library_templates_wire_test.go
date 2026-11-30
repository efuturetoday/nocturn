package serve

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/library"
	"github.com/efuturetoday/nocturn/internal/view"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// meterManifest is a plugin with two templates over its read-only tool, at the household's places.
const meterManifest = `{"name":"meter","version":"1","uses":[],
 "tools":[{"name":"read","description":"Read the meter at a place","readOnly":true,"target":{"type":"glob","args":["/place"]},
   "parameters":{"type":"object","properties":{"place":{"type":"string"}},"required":["place"]}}],
 "widgets":[
  {"id":"now","title":"Now","params":{"type":"object","properties":{"place":{"type":"string","default":"home","maxLength":32}}},
   "source":{"tool":"read","args":{"place":"{{param.place}}"}},"refresh":{"interval":{"every":"15m"}},"runs":"background","places":["pinned"],
   "map":{"v":"$.v"},"view":{"stat":{"value":"v"}},"demo":{"v":3},"controls":[{"picker":{"param":"place","places":true}}]},
  {"id":"later","title":"Later","params":{"type":"object","properties":{"place":{"type":"string","default":"home","maxLength":32}}},
   "source":{"tool":"read","args":{"place":"{{param.place}}"}},"refresh":{"interval":{"every":"1h"}},"runs":"watched","places":["chat"],
   "map":{"v":"$.v"},"view":{"stat":{"value":"v"}},"controls":[{"picker":{"param":"place","places":true}}]}]}`

const meterScript = `globalThis.plugin = { tools: { read: () => JSON.stringify({ v: 1 }) } };`

func meterCatalog(t *testing.T) Option {
	t.Helper()
	item := library.Item{PluginManifest: meterManifest, PluginScript: meterScript}
	b, err := json.Marshal(map[string]any{"schemaVersion": library.SchemaVersion, "version": "2026-11-30", "items": []map[string]any{{
		"id": "meter", "title": "Meter", "description": "a meter",
		"category": "home", "featured": true, "pitch": "The meter, read.", "publisher": "Acme", "example": "What does the meter say?",
		"plugin_manifest": meterManifest, "plugin_script": meterScript, "sha256": library.ItemDigest(item),
	}}})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(b) }))
	t.Cleanup(srv.Close)
	return WithLibrary(library.New(library.Source{URL: srv.URL}, t.TempDir(), slog.New(slog.DiscardHandler)))
}

// The install review shows every template's request, and installing accepts the ones it names with
// the hash it showed: nothing asks again for a widget made from them. A hash that is not the
// template's request accepts nothing.
func TestLibrary_InstallAcceptsTheTemplatesItShowed(t *testing.T) {
	conn, ctx, _, spaces := gateDaemonAll(t, auth.ClassApp, meterCatalog(t))
	ws, _ := spaces.Get(workspace.DefaultWorkspace)

	send(t, conn, ctx, map[string]any{"cmd": "library.list"})
	var cat LibraryCatalog
	raw, _ := json.Marshal(awaitType(t, conn, ctx, "library.catalog"))
	if err := json.Unmarshal(raw, &cat); err != nil || len(cat.Entries) != 1 {
		t.Fatalf("catalog = %s (%v)", raw, err)
	}
	tpls := cat.Entries[0].Templates
	if len(tpls) != 2 || tpls[0].ID != "now" || tpls[0].Holder != "widget:meter/now" || tpls[0].Hash == "" ||
		len(tpls[0].Calls) != 1 || tpls[0].Calls[0].Args != `{"place":"{{places}}"}` || tpls[0].Params["place"] != "the household's places" ||
		tpls[1].Runs != "watched" || tpls[1].EverySeconds != 3600 || tpls[1].Places[0] != "chat" {
		t.Fatalf("the review shows %+v", tpls)
	}
	// The shop: the shelves in their order, the entry on its own (its tool with the cell a chat will
	// hold at it, the plugin default's Allow), and a template with a demo answer drawn as its widget
	// would be; one without shows none.
	e := cat.Entries[0]
	if len(cat.Categories) != len(library.Categories) || cat.Categories[0].ID != library.Categories[0].ID ||
		e.Category != "home" || !e.Featured || e.Pitch != "The meter, read." || e.Publisher != "Acme" ||
		e.Example != "What does the meter say?" || e.Signed || len(e.ToolInfo) != 1 || e.ToolInfo[0].Description != "Read the meter at a place" ||
		e.ToolInfo[0].Chat != view.CellAllow || e.ServerChat != "" {
		t.Fatalf("the shop shows %+v of %+v", e, cat.Categories)
	}
	if p := tpls[0].Preview; p == nil || p.View != "stat" || p.Model.(map[string]any)["value"] != 3.0 {
		t.Fatalf("preview = %+v, want the stat of the demo answer", p)
	}
	if tpls[1].Preview != nil {
		t.Fatalf("a template without a demo has a preview: %+v", tpls[1].Preview)
	}

	send(t, conn, ctx, map[string]any{"cmd": "library.install", "ws": workspace.DefaultWorkspace, "id": "meter",
		"templates": map[string]string{"now": tpls[0].Hash, "later": "0000000000000000"}})
	if e := awaitType(t, conn, ctx, "error"); e["text"] == "" {
		t.Fatal("a template shown with another hash was accepted without a word")
	}
	accepted := func() map[string]bool {
		out := map[string]bool{}
		for _, tp := range ws.WidgetTemplates() {
			out[tp.Template.ID] = tp.Access.Accepted
		}
		return out
	}
	waitFor(t, func() bool { return accepted()["now"] })
	if accepted()["later"] {
		t.Fatal("a hash that is not the template's request accepted it")
	}
	awaitType(t, conn, ctx, "widget.list") // every device hears what the install accepted

	// Accepted on its page later, as shown; and taken back.
	send(t, conn, ctx, map[string]any{"cmd": "widget.acceptTemplate", "ws": workspace.DefaultWorkspace, "plugin": "meter", "id": "later", "hash": tpls[1].Hash})
	awaitType(t, conn, ctx, "widget.list")
	if !accepted()["later"] {
		t.Fatal("widget.acceptTemplate did not accept it")
	}
	send(t, conn, ctx, map[string]any{"cmd": "widget.revokeTemplate", "ws": workspace.DefaultWorkspace, "plugin": "meter", "id": "later"})
	awaitType(t, conn, ctx, "widget.list")
	if accepted()["later"] {
		t.Fatal("widget.revokeTemplate left it accepted")
	}
}

package workspace

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/secret"
)

// meterPlugin is a plugin with a setting and a query credential on host; its tool answers the radius
// it was handed and what the host's answer said.
func meterPlugin(host string) string {
	return `{"name":"meter","version":"1","uses":["http_read"],"hosts":[` + strconv.Quote(host) + `],
 "credentials":[{"name":"apikey","host":` + strconv.Quote(host) + `,"query":"apikey","label":"API key"}],
 "settings":{"type":"object","properties":{"radius":{"type":"integer","title":"Radius","minimum":1,"maximum":25,"default":5}}},
 "tools":[{"name":"read","description":"Read the meter","parameters":{"type":"object","properties":{}}}]}`
}

func meterScript(url string) string {
	return `globalThis.plugin = { tools: { read: async (args, ctx) => {
  const r = await fetch(` + strconv.Quote(url+"/?apikey=demo") + `);
  return JSON.stringify({ radius: ctx.settings.radius, answer: await r.text() }); } } };`
}

// A device's change of a plugin's settings and credentials is what the plugin's code and the injector
// see after it, validated whole first, and no surface learns a credential's value.
func TestConfigurePlugin(t *testing.T) {
	var mu sync.Mutex
	var sent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		sent = r.URL.Query().Get("apikey")
		mu.Unlock()
		_, _ = w.Write([]byte("key " + r.URL.Query().Get("apikey")))
	}))
	t.Cleanup(srv.Close)
	host := strings.TrimPrefix(srv.URL, "http://")
	w, dir := secretWorkspace(t, &fakeCollection{material: map[string]secret.Material{}}, nil)
	installNamed(t, dir, "meter", meterPlugin(host), meterScript(srv.URL))
	if err := w.Reload(); err != nil {
		t.Fatal(err)
	}
	if err := w.perms.set(permtree.Rule{Node: "builtin/http_read", Target: "*", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.SourceOwner}); err != nil {
		t.Fatal(err)
	}

	s, err := w.PluginSettings("meter")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Schema) == 0 || len(s.Values) != 0 || len(s.Credentials) != 1 || s.Credentials[0].Set ||
		s.Credentials[0].Host != host || s.Credentials[0].Label != "API key" || strings.Join(s.Missing, ",") != "apikey" {
		t.Fatalf("settings = %+v", s)
	}

	const key = "meter-stored-key-7f3a"
	for name, change := range map[string]PluginConfig{
		"a setting out of its bounds": {Values: extension.Values{"radius": "30"}, Secrets: map[string]string{"apikey": key}},
		"an undeclared setting":       {Values: extension.Values{"colour": "red"}},
		"an undeclared credential":    {Secrets: map[string]string{"token": key}},
		"an empty value":              {Secrets: map[string]string{"apikey": ""}},
		"set and forgotten":           {Secrets: map[string]string{"apikey": key}, Forget: []string{"apikey"}},
	} {
		_, err := w.ConfigurePlugin("meter", change)
		if err == nil {
			t.Errorf("%s: accepted", name)
		} else if strings.Contains(err.Error(), key) {
			t.Errorf("%s: the error carries the value: %v", name, err)
		}
	}
	if s, _ := w.PluginSettings("meter"); s.Credentials[0].Set || len(s.Values) != 0 {
		t.Fatalf("a refused change was written: %+v", s)
	}

	s, err = w.ConfigurePlugin("meter", PluginConfig{Values: extension.Values{"radius": "10"}, Secrets: map[string]string{"apikey": key + "\n"}})
	if err != nil {
		t.Fatal(err)
	}
	if !s.Credentials[0].Set || s.Values["radius"] != "10" || len(s.Missing) != 0 {
		t.Fatalf("after configuring: %+v", s)
	}
	out, err := callAs(w, permtree.InChat("c1"), nil, "meter_read", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	got := sent
	mu.Unlock()
	if got != key || !strings.Contains(out, `"radius":10`) || strings.Contains(out, key) {
		t.Fatalf("after configuring the plugin answered %s, the host got %q", out, got)
	}

	if s, err = w.ConfigurePlugin("meter", PluginConfig{Forget: []string{"apikey"}}); err != nil || s.Credentials[0].Set {
		t.Fatalf("after forgetting: %+v, %v", s, err)
	}
	if _, err := callAs(w, permtree.InChat("c1"), nil, "meter_read", `{}`); err == nil {
		t.Fatal("a declared credential without a value let its request go out")
	}
	if _, err := w.PluginSettings("nope"); err == nil {
		t.Fatal("settings of a plugin that is not there")
	}
}

// A locked vault refuses a credential and writes nothing of the change.
func TestConfigurePlugin_LockedVault(t *testing.T) {
	dir := t.TempDir()
	installNamed(t, dir, "meter", meterPlugin("api.example.com"), meterScript("https://api.example.com"))
	w := openWithApprover(t, dir, &askCounter{})
	if _, err := w.ConfigurePlugin("meter", PluginConfig{Values: extension.Values{"radius": "7"}, Secrets: map[string]string{"apikey": "k"}}); err == nil || !strings.Contains(err.Error(), "locked") {
		t.Fatalf("err = %v", err)
	}
	if s, err := w.PluginSettings("meter"); err != nil || len(s.Values) != 0 {
		t.Fatalf("settings = %+v, %v", s, err)
	}
	if s, err := w.ConfigurePlugin("meter", PluginConfig{Values: extension.Values{"radius": "7"}}); err != nil || s.Values["radius"] != "7" {
		t.Fatalf("settings alone with a locked vault: %+v, %v", s, err)
	}
}

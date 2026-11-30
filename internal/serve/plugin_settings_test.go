package serve

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/view"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// The plugin settings message, pinned byte for byte as the app reads it.
func TestWireShape_PluginSettings(t *testing.T) {
	msg := pluginSettingsInfo("main", workspace.PluginSettings{
		Plugin: "fuel-prices",
		Schema: json.RawMessage(`{"type":"object","properties":{"radius":{"type":"integer"}}}`),
		Values: map[string]string{"radius": "5"},
		Credentials: []workspace.PluginCredential{
			{Name: "apikey", Label: "Tankerkönig API key", Host: "creativecommons.tankerkoenig.de"},
			{Name: "other", Set: true},
		},
		Missing: []string{"apikey"},
	})
	got, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"type":"plugin.settings","ws":"main","settings":{"plugin":"fuel-prices","schema":{"type":"object","properties":{"radius":{"type":"integer"}}},"values":{"radius":"5"},"credentials":[{"name":"apikey","label":"Tankerkönig API key","host":"creativecommons.tankerkoenig.de","set":false},{"name":"other","set":true}],"missing":["apikey"]}}`
	if string(got) != want {
		t.Errorf("wire changed\n got: %s\nwant: %s", got, want)
	}
	bare, _ := json.Marshal(view.PluginSettingsOf(workspace.PluginSettings{Plugin: "x"}))
	if string(bare) != `{"plugin":"x","values":{},"credentials":[]}` {
		t.Errorf("a plugin without settings = %s", bare)
	}
}

const settingsPlugin = `{"name":"meter","version":"1","uses":["http_read"],"hosts":["api.example.com"],
 "credentials":[{"name":"apikey","host":"api.example.com","query":"apikey","label":"API key"}],
 "settings":{"type":"object","properties":{"radius":{"type":"integer","minimum":1,"maximum":25,"default":5}}},
 "tools":[{"name":"read","description":"Read the meter","parameters":{"type":"object","properties":{}}}]}`

// pluginOwner is an owner's connection to an unlocked workspace that has the meter plugin.
func pluginOwner(t *testing.T) *conn {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, workspace.DefaultWorkspace, "extensions", "meter")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"plugin.json": settingsPlugin, "plugin.js": `globalThis.plugin = { tools: { read: () => "1" } };`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	master, err := secret.DeriveMaster("pw", []byte("salt-16-bytes-!!"), secret.WithWorkFactor(10))
	if err != nil {
		t.Fatal(err)
	}
	reg, err := workspace.NewRegistry(workspace.Host{LLM: fakeLLM{}, Master: master, Log: slog.New(slog.DiscardHandler)}, root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reg.Close)
	c := connWith(reg)
	c.can, c.private = capabilitiesOf(auth.ClassApp), true // on the machine nocturn runs on
	c.hub.add(c)
	return c
}

// every reads what arrives until the connection is quiet, as JSON.
func every(t *testing.T, c *conn) string {
	t.Helper()
	var out []string
	for {
		select {
		case m := <-c.control:
			b, _ := json.Marshal(m)
			out = append(out, string(b))
		case m := <-c.session:
			b, _ := json.Marshal(m)
			out = append(out, string(b))
		case <-time.After(200 * time.Millisecond):
			return strings.Join(out, "\n")
		}
	}
}

// Any device reads a plugin's settings; only one that manages configures them; a credential's value
// is in no reply, no broadcast and no error.
func TestPluginSettingsCommands(t *testing.T) {
	const key = "meter-stored-key-9c41"
	c := pluginOwner(t)
	c.run(t, map[string]any{"cmd": "plugin.settings", "ws": "main", "plugin": "meter"})
	s := next[PluginSettingsInfo](t, c)
	if s.Settings.Plugin != "meter" || len(s.Settings.Credentials) != 1 || s.Settings.Credentials[0].Set ||
		strings.Join(s.Settings.Missing, ",") != "apikey" || len(s.Settings.Schema) == 0 {
		t.Fatalf("settings = %+v", s.Settings)
	}

	c.run(t, map[string]any{"cmd": "plugin.configure", "ws": "main", "plugin": "meter", "values": map[string]string{"radius": "99"}, "secrets": map[string]string{"apikey": key}})
	recvError(t, c, "radius")
	c.run(t, map[string]any{"cmd": "plugin.configure", "ws": "main", "plugin": "meter", "secrets": map[string]string{"token": key}})
	recvError(t, c, "token")

	c.run(t, map[string]any{"cmd": "plugin.configure", "ws": "main", "plugin": "meter", "values": map[string]string{"radius": "10"}, "secrets": map[string]string{"apikey": key}})
	s = next[PluginSettingsInfo](t, c)
	if !s.Settings.Credentials[0].Set || s.Settings.Values["radius"] != "10" || len(s.Settings.Missing) != 0 {
		t.Fatalf("after configuring: %+v", s.Settings)
	}
	rest := every(t, c)
	if !strings.Contains(rest, `"type":"plugin.list"`) {
		t.Fatalf("no plugin list after configuring: %s", rest)
	}
	c.run(t, map[string]any{"cmd": "plugin.settings", "ws": "main", "plugin": "meter"})
	c.run(t, map[string]any{"cmd": "plugin.configure", "ws": "main", "plugin": "meter", "forget": []string{"apikey"}})
	rest += every(t, c)
	if strings.Contains(rest, key) {
		t.Fatalf("a credential's value reached a device: %s", rest)
	}

	// Across the LAN a credential's value is refused before anything is read; a setting is not one.
	c.private = false
	c.run(t, map[string]any{"cmd": "plugin.configure", "ws": "main", "plugin": "meter", "secrets": map[string]string{"apikey": key}})
	recvError(t, c, "neither encrypted")
	c.run(t, map[string]any{"cmd": "plugin.configure", "ws": "main", "plugin": "meter", "values": map[string]string{"radius": "10"}})
	if s := next[PluginSettingsInfo](t, c); s.Settings.Credentials[0].Set {
		t.Fatalf("a value typed across the LAN was stored: %+v", s.Settings)
	}
	every(t, c)

	// A device that may not manage reads, and is refused a change.
	c.can = capabilities{chat: true}
	c.run(t, map[string]any{"cmd": "plugin.configure", "ws": "main", "plugin": "meter", "values": map[string]string{"radius": "3"}})
	recvError(t, c, "may not")
	c.run(t, map[string]any{"cmd": "plugin.settings", "ws": "main", "plugin": "meter"})
	if s := next[PluginSettingsInfo](t, c); s.Settings.Values["radius"] != "10" || s.Settings.Credentials[0].Set {
		t.Fatalf("read by a device that does not manage: %+v", s.Settings)
	}
	c.run(t, map[string]any{"cmd": "plugin.settings", "ws": "main", "plugin": "nope"})
	recvError(t, c, "nope")
}

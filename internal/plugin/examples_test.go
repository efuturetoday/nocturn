package plugin_test

import (
	"context"
	"encoding/json"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/plugin"
)

// The examples workspace's plugin loads as the daemon loads it, exposes its tool, and works under the
// plugin runtime: its code registers the tool and reaches only the hosts it declares, through the
// http_read it uses.
func TestExamplesWorkspace_WeatherPluginWorks(t *testing.T) {
	var asked []string
	httpRead, err := agentkit.NewTool("http_read", "desc", func(_ context.Context, args string) (string, error) {
		var a struct{ URL string }
		if err := json.Unmarshal([]byte(args), &a); err != nil {
			return "", err
		}
		asked = append(asked, a.URL)
		body := `{"current":{"temperature_2m":7.5}}`
		if strings.Contains(a.URL, "geocoding") {
			body = `{"results":[{"name":"Berlin","latitude":52.52,"longitude":13.41}]}`
		}
		env, _ := json.Marshal(map[string]any{"status": 200, "statusText": "OK", "headers": map[string]string{}, "body": body})
		return string(env), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var diag agentkit.Diagnostics
	set := plugin.Discover(filepath.Join("..", "..", "examples", "workspace", extension.Dir), toolset(t, httpRead), &diag)
	for _, d := range diag.All() {
		t.Errorf("skipped %s: %s", d.Subject, d.Message)
	}
	var weather *plugin.Plugin
	for _, p := range set.All() {
		if p.Name() == "weather" {
			weather = p
		}
	}
	if weather == nil {
		t.Fatal("the examples workspace has no weather plugin")
	}

	got, err := findTool(t, weather, "weather_forecast").Call(gate.Open(t.Context()), `{"city":"Berlin"}`)
	if err != nil {
		t.Fatalf("weather_forecast: %v", err)
	}
	if !strings.Contains(got, "Berlin") || !strings.Contains(got, "7.5") {
		t.Errorf("weather_forecast answered %q", got)
	}
	hosts := weather.Manifest().DeclaredHosts()
	for _, raw := range asked {
		if u, err := url.Parse(raw); err != nil || !slices.Contains(hosts, u.Host) {
			t.Errorf("the plugin reached %s, outside its hosts %v", raw, hosts)
		}
	}
}

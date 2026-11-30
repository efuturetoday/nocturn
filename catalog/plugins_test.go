package catalog_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/plugin"
)

// fakeWeb is an http_read that answers by URL prefix, the way the real one wraps an answer, and
// remembers what was asked.
type fakeWeb struct {
	mu      sync.Mutex
	asked   []string
	answers map[string]string // URL prefix -> body; "!" + text fails the call with text
}

func (f *fakeWeb) tool(t *testing.T) agentkit.ToolSet {
	t.Helper()
	tl, err := agentkit.NewTool("http_read", "read", func(_ context.Context, args string) (string, error) {
		var a struct {
			URL string `json:"url"`
		}
		if err := json.Unmarshal([]byte(args), &a); err != nil {
			return "", err
		}
		f.mu.Lock()
		f.asked = append(f.asked, a.URL)
		f.mu.Unlock()
		for prefix, body := range f.answers {
			if strings.HasPrefix(a.URL, prefix) {
				if failure, ok := strings.CutPrefix(body, "!"); ok {
					return "", errors.New(failure)
				}
				out, _ := json.Marshal(map[string]any{"status": 200, "statusText": "200 OK", "headers": map[string]string{}, "body": body})
				return string(out), nil
			}
		}
		out, _ := json.Marshal(map[string]any{"status": 404, "statusText": "404 Not Found", "headers": map[string]string{}, "body": "{}"})
		return string(out), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ts, err := agentkit.NewToolSet(tl)
	if err != nil {
		t.Fatal(err)
	}
	return ts
}

var home = plugin.Context{
	Settings: map[string]any{"radius": 7.0},
	Profile:  map[string]any{"places": []map[string]any{{"name": "home", "lat": 52.52, "lon": 13.405}, {"name": "office"}}},
}

// runPlugin loads a catalog plugin from its source folder and calls one of its tools with the
// household context, through an http_read that answers from web.
func runPlugin(t *testing.T, name, tool, args string, web *fakeWeb, cc plugin.Context) (map[string]any, error) {
	t.Helper()
	loaded, err := plugin.Load(filepath.Join(src, name))
	if err != nil {
		t.Fatal(err)
	}
	p := plugin.New(loaded, web.tool(t))
	p.SetContext(func() plugin.Context { return cc })
	tools, err := p.Tools()
	if err != nil {
		t.Fatal(err)
	}
	ctx := gate.With(context.Background(), gate.PolicyFunc(func(context.Context, gate.Action) gate.Ruling { return gate.Allowed() }), gate.NewMemGrants(), nil)
	for _, tl := range tools {
		if tl.Spec().Name == name+"_"+tool {
			out, err := tl.Call(ctx, args)
			if err != nil {
				return nil, err
			}
			var answer map[string]any
			if err := json.Unmarshal([]byte(out), &answer); err != nil {
				t.Fatalf("%s answered no JSON: %s", tool, out)
			}
			return answer, nil
		}
	}
	t.Fatalf("%s has no tool %s", name, tool)
	return nil, nil
}

func jsonOf(v any) string { b, _ := json.Marshal(v); return string(b) }

func TestFuelPrices(t *testing.T) {
	web := &fakeWeb{answers: map[string]string{
		"https://creativecommons.tankerkoenig.de/json/list.php": `{"ok":true,"stations":[
			{"name":"B","brand":"Y","street":"Weg","houseNumber":"2","dist":2.1,"price":1.799,"isOpen":true},
			{"name":"A","brand":"X","street":"Straße","houseNumber":"1","dist":1.2,"price":1.759,"isOpen":false},
			{"name":"C","brand":"Z","street":"Allee","dist":3,"price":null,"isOpen":true}]}`,
	}}
	got, err := runPlugin(t, "fuel-prices", "stations", `{"place":"home","fuel":"diesel"}`, web, home)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"cheapest":{"brand":"X","dist":1.2,"name":"A","price":1.759,"street":"Straße 1"},"fuel":"diesel","place":"home","sample":false,` +
		`"stations":[{"brand":"X","dist":1.2,"name":"A","open":false,"price":1.759,"street":"Straße 1"},{"brand":"Y","dist":2.1,"name":"B","open":true,"price":1.799,"street":"Weg 2"}]}`
	if jsonOf(got) != want {
		t.Fatalf("answer = %s", jsonOf(got))
	}
	if u := web.asked[0]; !strings.Contains(u, "lat=52.52&lng=13.405&rad=7&sort=price&type=diesel&apikey=00000000-0000-0000-0000-000000000002") {
		t.Fatalf("asked %s", u)
	}

	// No answer that is ok, and no key stored: sample stations, flagged.
	for _, body := range []string{`{"ok":false,"message":"apikey nicht angegeben"}`, "!credential: secret not found — fuel-prices has no credential"} {
		web := &fakeWeb{answers: map[string]string{"https://creativecommons.tankerkoenig.de/": body}}
		got, err := runPlugin(t, "fuel-prices", "stations", `{"place":"home"}`, web, home)
		if err != nil || got["sample"] != true || len(got["stations"].([]any)) != 3 || got["fuel"] != "e5" {
			t.Fatalf("%s: %s, %v", body, jsonOf(got), err)
		}
	}
	// Any other failure is the answer, not a sample.
	if _, err := runPlugin(t, "fuel-prices", "stations", `{"place":"home"}`, &fakeWeb{answers: map[string]string{"https://": "!denied"}}, home); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("a denial: %v", err)
	}
	for args, want := range map[string]string{`{"place":"office"}`: "no coordinates", `{"place":"cabin"}`: "Settings → Household"} {
		if _, err := runPlugin(t, "fuel-prices", "stations", args, &fakeWeb{}, home); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", args, err)
		}
	}
}

func TestDBDepartures(t *testing.T) {
	departures := `{"departures":[
		{"when":"2026-11-30T14:05:00+01:00","plannedWhen":"2026-11-30T14:02:00+01:00","delay":180,"platform":"3","direction":"Magdeburg Hbf","line":{"name":"RE1"}},
		{"when":null,"plannedWhen":"2026-11-30T14:10:00+01:00","delay":null,"plannedPlatform":"1","direction":"Spandau","line":{"name":"S3"}},
		{"cancelled":true,"plannedWhen":"2026-11-30T14:12:00+01:00","direction":"X","line":{"name":"S9"}}]}`
	web := &fakeWeb{answers: map[string]string{
		"https://v6.db.transport.rest/stops/nearby?latitude=52.52&longitude=13.405&results=1": `[{"type":"stop","id":"8089021","name":"Berlin Alexanderplatz"}]`,
		"https://v6.db.transport.rest/locations?query=Berlin%20Hbf&results=1":                 `[{"type":"stop","id":"8011160","name":"Berlin Hbf"}]`,
		"https://v6.db.transport.rest/stops/8089021/departures?duration=90&results=12":        departures,
		"https://v6.db.transport.rest/stops/8011160/departures?duration=90&results=12":        `[]`,
		"https://v6.db.transport.rest/locations?query=Nowhere&results=1":                      `[]`,
	}}
	got, err := runPlugin(t, "db-departures", "departures", `{"station":"home"}`, web, home)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"departures":[` +
		`{"delay":"+3","direction":"Magdeburg Hbf","line":"RE1","platform":"3","time":"14:05","trip":"RE1 → Magdeburg Hbf","when":"2026-11-30T14:05:00+01:00"},` +
		`{"delay":"","direction":"Spandau","line":"S3","platform":"1","time":"14:10","trip":"S3 → Spandau","when":"2026-11-30T14:10:00+01:00"}],` +
		`"station":{"name":"Berlin Alexanderplatz"}}`
	if jsonOf(got) != want {
		t.Fatalf("answer = %s", jsonOf(got))
	}
	got, err = runPlugin(t, "db-departures", "departures", `{"station":"Berlin Hbf"}`, web, plugin.Context{})
	if err != nil || jsonOf(got) != `{"departures":[],"station":{"name":"Berlin Hbf"}}` {
		t.Fatalf("by name: %s, %v", jsonOf(got), err)
	}
	if _, err := runPlugin(t, "db-departures", "departures", `{"station":"Nowhere"}`, web, home); err == nil || !strings.Contains(err.Error(), "No station") {
		t.Fatalf("an unknown station: %v", err)
	}
	if _, err := runPlugin(t, "db-departures", "departures", `{"station":"Elsewhere"}`, web, home); err == nil || !strings.Contains(err.Error(), "answered 404 Not Found") {
		t.Fatalf("a failing service: %v", err)
	}
}

func TestOpenMeteo(t *testing.T) {
	web := &fakeWeb{answers: map[string]string{
		"https://api.open-meteo.com/v1/forecast?latitude=52.52&longitude=13.405&current=temperature_2m,weather_code,is_day&timezone=auto&hourly=temperature_2m&forecast_hours=24": `{
			"current":{"time":"2026-11-30T14:00","temperature_2m":3.4,"weather_code":3,"is_day":1},
			"hourly":{"time":["2026-11-30T14:00","2026-11-30T15:00"],"temperature_2m":[3.4,3.1]}}`,
		"https://api.open-meteo.com/v1/forecast?latitude=52.52&longitude=13.405&current=temperature_2m,weather_code,is_day&timezone=auto&daily=temperature_2m_max,temperature_2m_min&forecast_days=7": `{
			"current":{"temperature_2m":3.4,"weather_code":61},
			"daily":{"time":["2026-11-30","2026-12-01"],"temperature_2m_max":[5,6.5],"temperature_2m_min":[-1,0.5]}}`,
	}}
	got, err := runPlugin(t, "open-meteo", "forecast", `{"place":"home"}`, web, home)
	if err != nil {
		t.Fatal(err)
	}
	if jsonOf(got) != `{"now":{"code":3,"day":1,"temp":3.4,"text":"Overcast"},"place":"home","series":[{"kind":"temp","temp":3.4,"time":"2026-11-30T14:00"},{"kind":"temp","temp":3.1,"time":"2026-11-30T15:00"}]}` {
		t.Fatalf("hours = %s", jsonOf(got))
	}
	got, err = runPlugin(t, "open-meteo", "forecast", `{"place":"home","span":"days"}`, web, home)
	if err != nil {
		t.Fatal(err)
	}
	if jsonOf(got) != `{"now":{"code":61,"day":null,"temp":3.4,"text":"Light rain"},"place":"home","series":[`+
		`{"kind":"max","temp":5,"time":"2026-11-30"},{"kind":"max","temp":6.5,"time":"2026-12-01"},`+
		`{"kind":"min","temp":-1,"time":"2026-11-30"},{"kind":"min","temp":0.5,"time":"2026-12-01"}]}` {
		t.Fatalf("days = %s", jsonOf(got))
	}
	if _, err := runPlugin(t, "open-meteo", "forecast", `{"place":"office"}`, web, home); err == nil || !strings.Contains(err.Error(), "no coordinates") {
		t.Fatalf("a place without coordinates: %v", err)
	}
}

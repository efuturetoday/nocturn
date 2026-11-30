package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/profile"
	"github.com/efuturetoday/nocturn/internal/widget"
)

// fuelAt opens a workspace with the fuel plugin and the household's places.
func fuelAt(t *testing.T, dir string, places ...string) *Workspace {
	t.Helper()
	w := openWithApprover(t, dir, &askCounter{})
	for _, p := range places {
		if _, err := w.Profile().Change(profile.Change{Field: profile.FieldPlaces, Place: &profile.Place{Name: p, Lat: new(52.5), Lon: new(13.4)}}); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

// fuelInstance is a widget from the fuel template at place.
func fuelInstance(t *testing.T, w *Workspace, name, place string) widget.Widget {
	t.Helper()
	tpl, ok := w.widgetTemplates("fuel", "cheapest")
	if !ok {
		t.Fatal("the plugin's template is not offered")
	}
	wd, err := tpl.Instantiate(w.widgets.Kinds(), "fuel", name, map[string]string{"place": place})
	if err != nil {
		t.Fatal(err)
	}
	return wd
}

// rulesOf is the stored rules of one column, sorted.
func rulesOf(w *Workspace, h permtree.Holder) []string {
	w.perms.mu.Lock()
	stored := slices.Clone(w.perms.rules)
	w.perms.mu.Unlock()
	var out []string
	for _, r := range stored {
		if r.Holder == h {
			out = append(out, r.Node+" "+r.Target+" "+r.Cell.String())
		}
	}
	slices.Sort(out)
	return out
}

var fuelColumn = widget.TemplateHolder("fuel", "cheapest")

// The template is accepted once: its column holds every place it declares, and every widget made
// from it runs under that column with no request of its own to accept.
func TestDefinitions_ATemplateIsAcceptedOnce(t *testing.T) {
	dir := t.TempDir()
	installFuel(t, dir)
	w := fuelAt(t, dir, "home", "work")
	acc, ok := w.definitionAccess("fuel", "cheapest")
	if !ok || acc.Accepted || acc.Definition.Holder != fuelColumn {
		t.Fatalf("before: %+v %v", acc, ok)
	}
	if _, err := w.AcceptDefinition("fuel", "cheapest", "stale"); err == nil {
		t.Fatal("a definition was accepted on another hash")
	}
	if _, err := w.AcceptDefinition("fuel", "cheapest", acc.Definition.Hash); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(rulesOf(w, fuelColumn), "; "); got != "plugin/fuel/prices home allow; plugin/fuel/prices work allow" {
		t.Fatalf("the template's column = %s", got)
	}
	for _, place := range []string{"home", "work"} {
		name := "fuel-" + place
		if _, err := w.Widgets().PutWidget(fuelInstance(t, w, name, place), "assistant", false); err != nil {
			t.Fatal(err)
		}
		rec, _ := w.Widgets().Get(name)
		sa, err := w.StandingAccess(name)
		if err != nil || rec.State.Status == widget.StatusPending || sa.Definition != fuelColumn || !sa.Accepted {
			t.Fatalf("%s: %s, access %+v, %v", name, rec.State.Status, sa, err)
		}
		if got := rulesOf(w, permtree.Widget(name)); len(got) != 0 {
			t.Errorf("%s has a column of its own: %v", name, got)
		}
	}
	if _, err := (&standingCaller{w: w}).Call(context.Background(), fuelColumn, "fuel_prices", `{"place":"work"}`, false); err != nil {
		t.Fatalf("a refresh as the template: %v", err)
	}
	// The template's column holds the fuel tool at the household's places, and nothing else.
	if _, err := (&standingCaller{w: w}).Call(context.Background(), fuelColumn, "fuel_prices", `{"place":"elsewhere"}`, false); !errors.Is(err, gate.ErrDenied) {
		t.Fatalf("a target outside the definition: %v", err)
	}
	if _, err := (&standingCaller{w: w}).Call(context.Background(), fuelColumn, "http_read", `{"url":"https://example.com"}`, false); !errors.Is(err, gate.ErrDenied) {
		t.Fatalf("another tool as the template: %v", err)
	}

	// A new place of the household is one of its places: the column follows, nobody is asked.
	if _, err := w.Profile().Change(profile.Change{Field: profile.FieldPlaces, Place: &profile.Place{Name: "gym", Lat: new(52.4), Lon: new(13.3)}}); err != nil {
		t.Fatal(err)
	}
	if got := rulesOf(w, fuelColumn); !slices.Contains(got, "plugin/fuel/prices gym allow") || len(got) != 3 {
		t.Fatalf("after a new place: %v", got)
	}
	if _, err := w.Widgets().PutWidget(fuelInstance(t, w, "fuel-gym", "gym"), "assistant", false); err != nil {
		t.Fatal(err)
	}
	if rec, _ := w.Widgets().Get("fuel-gym"); rec.State.Status == widget.StatusPending {
		t.Fatal("a widget at a new place waits")
	}
	// The owner takes work out of the column; a place removed loses its rule, and what the owner
	// changed stays changed.
	if err := w.perms.change(func(rs []permtree.Rule) []permtree.Rule {
		return slices.DeleteFunc(rs, func(r permtree.Rule) bool { return r.Holder == fuelColumn && r.Target == "work" })
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Profile().Change(profile.Change{Field: profile.FieldPlaces, Remove: "gym"}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(rulesOf(w, fuelColumn), "; "); got != "plugin/fuel/prices home allow" {
		t.Fatalf("after the owner's edit and a removed place: %s", got)
	}
}

// An update of the plugin that changes the template's request asks again at the update: the
// acceptance and the column go with the reload that brings it, and its widgets wait.
func TestDefinitions_AnUpdateThatChangesTheRequestAsksAgain(t *testing.T) {
	dir := t.TempDir()
	installFuel(t, dir)
	w := fuelAt(t, dir, "home")
	acc, _ := w.definitionAccess("fuel", "cheapest")
	if _, err := w.AcceptDefinition("fuel", "cheapest", acc.Definition.Hash); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Widgets().PutWidget(fuelInstance(t, w, "fuel-home", "home"), "assistant", false); err != nil {
		t.Fatal(err)
	}
	// A title is no part of the request: the acceptance stays.
	writeFuel(t, dir, strings.Replace(fuelPlugin, `"title":"Cheapest fuel"`, `"title":"Cheapest fuel near you"`, 1))
	if err := w.Reload(); err != nil {
		t.Fatal(err)
	}
	if now, _ := w.definitionAccess("fuel", "cheapest"); !now.Accepted || len(rulesOf(w, fuelColumn)) != 1 {
		t.Fatalf("a new title dropped the acceptance: %+v", now)
	}
	// Every five minutes instead of fifteen: another request.
	writeFuel(t, dir, strings.Replace(fuelPlugin, `"every":"15m"`, `"every":"5m"`, 1))
	if err := w.Reload(); err != nil {
		t.Fatal(err)
	}
	now, _ := w.definitionAccess("fuel", "cheapest")
	if now.Accepted || now.Definition.Hash == acc.Definition.Hash || len(rulesOf(w, fuelColumn)) != 0 {
		t.Fatalf("after the update: %+v, column %v", now, rulesOf(w, fuelColumn))
	}
	if _, err := (&standingCaller{w: w}).Call(context.Background(), fuelColumn, "fuel_prices", `{"place":"home"}`, false); !errors.Is(err, gate.ErrDenied) {
		t.Fatalf("the old acceptance still calls: %v", err)
	}
	if rec, _ := w.Widgets().Get("fuel-home"); rec.State.Status != widget.StatusPending {
		t.Fatalf("a widget of the changed template: %s", rec.State.Status)
	}
	if _, err := w.AcceptDefinition("fuel", "cheapest", acc.Definition.Hash); err == nil {
		t.Fatal("the acceptance of the old request counted for the new one")
	}

	// Accepted as it is now, then taken back: the column goes, and a reload does not bring it back.
	if _, err := w.AcceptDefinition("fuel", "cheapest", now.Definition.Hash); err != nil {
		t.Fatal(err)
	}
	if err := w.RevokeDefinition("fuel", "cheapest"); err != nil {
		t.Fatal(err)
	}
	if err := w.Reload(); err != nil {
		t.Fatal(err)
	}
	if again, _ := w.definitionAccess("fuel", "cheapest"); again.Accepted || len(rulesOf(w, fuelColumn)) != 0 {
		t.Fatalf("a revoked template came back: %+v %v", again, rulesOf(w, fuelColumn))
	}
}

// A widget made from a template and accepted on its own before templates were accepted once keeps
// exactly the column it had: after the daemon is opened again it runs, as itself, on the rules it
// was given, and gains nothing its template would allow.
func TestDefinitions_AWidgetFromBeforeKeepsExactlyItsRights(t *testing.T) {
	dir := t.TempDir()
	installFuel(t, dir)
	before := fuelAt(t, dir, "home", "work")
	// A widget at home whose picker offers both places: its own request is both.
	if _, err := before.Widgets().PutWidget(fuelInstance(t, before, "fuel-home", "home"), "owner", false); err != nil {
		t.Fatal(err)
	}
	shown, err := before.StandingAccess("fuel-home")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := before.AcceptStanding("fuel-home", shown.Hash, nil); err != nil {
		t.Fatal(err)
	}
	// The owner narrows it in the tree to home alone.
	if _, _, err := before.perms.SetRule(permtree.Widget("fuel-home"), "plugin/fuel/prices", "work", permtree.Off, false); err != nil {
		t.Fatal(err)
	}
	had := rulesOf(before, permtree.Widget("fuel-home"))
	before.Close()

	w := openWithApprover(t, dir, &askCounter{})
	if got := rulesOf(w, permtree.Widget("fuel-home")); !slices.Equal(got, had) {
		t.Fatalf("its column was %v, is %v", had, got)
	}
	if got := rulesOf(w, fuelColumn); len(got) != 0 {
		t.Fatalf("the template gained a column of its own: %v", got)
	}
	rec, _ := w.Widgets().Get("fuel-home")
	if rec.State.Status == widget.StatusPending || w.Widgets().Covering("fuel-home") != "" {
		t.Fatalf("after opening again: %s, covered by %q", rec.State.Status, w.Widgets().Covering("fuel-home"))
	}
	call := func(place string) error {
		_, err := (&standingCaller{w: w}).Call(context.Background(), permtree.Widget("fuel-home"), "fuel_prices", `{"place":"`+place+`"}`, false)
		return err
	}
	if err := call("home"); err != nil {
		t.Fatalf("its own refresh: %v", err)
	}
	if err := call("work"); !errors.Is(err, gate.ErrDenied) {
		t.Fatalf("what the owner took away came back: %v", err)
	}
	// Accepting the template later is the owner's act: then the widget runs under the template.
	acc, _ := w.definitionAccess("fuel", "cheapest")
	if _, err := w.AcceptDefinition("fuel", "cheapest", acc.Definition.Hash); err != nil {
		t.Fatal(err)
	}
	if w.Widgets().Covering("fuel-home") != fuelColumn {
		t.Fatal("an accepted template does not cover the widget made from it")
	}
}

// writeFuel replaces the fuel plugin's manifest, as an update does.
func writeFuel(t *testing.T, dir, manifest string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, extension.Dir, "fuel", "plugin.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A built-in source is read-only by its own declaration: http_read is, http_write is not, and a
// widget on it is refused before anything runs.
func TestDefinitions_ABuiltinSourceReadsOnly(t *testing.T) {
	w := openWithApprover(t, t.TempDir(), &askCounter{})
	for tool, want := range map[string]bool{"http_read": true, "file_read": true, "profile_get": true, "time_now": true,
		"memory_read": true, "work_list": true, "dns_resolve": true,
		"http_write": false, "file_write": false, "notify": false, "work_create": false, "profile_set": false, "code_run": false} {
		if got := w.toolReadOnly(tool); got != want {
			t.Errorf("%s read-only = %v", tool, got)
		}
	}
	src := func(tool string) widget.Widget {
		return widget.Widget{
			Spec: widget.Spec{Name: "post", Title: "Post", Source: widget.Source{Tool: tool, Args: []byte(`{"url":"https://example.com"}`)},
				Refresh: widget.Of("interval", map[string]any{"every": "15m"}), Map: widget.Mapping{"v": {Expr: "$.status"}}},
			View: widget.Of("stat", map[string]any{"value": "v"}),
		}
	}
	if _, err := w.Widgets().PutWidget(src("http_write"), "assistant", false); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Fatalf("a source on http_write: %v", err)
	}
	if _, err := w.Widgets().PutWidget(src("http_read"), "assistant", false); err != nil {
		t.Fatalf("a source on http_read: %v", err)
	}
}

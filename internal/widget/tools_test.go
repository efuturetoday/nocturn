package widget_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/internal/widget"
)

// The assistant's tools make and replace widgets and watches; every one they make waits, and a tool
// of one kind refuses a name of the other.
func TestTools(t *testing.T) {
	e, err := widget.New(widget.Config{ReadOnly: everyTool, Path: filepath.Join(t.TempDir(), widget.StoreFile), Kinds: widget.Builtin(), Caller: &caller{answer: fuelAnswer}})
	if err != nil {
		t.Fatal(err)
	}
	ts, err := widget.Tools(e, nil)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]func(string) (string, error){}
	for _, tl := range ts {
		byName[tl.Spec().Name] = func(args string) (string, error) { return tl.Call(context.Background(), args) }
	}
	if names := widget.ToolNames(); !slices.Equal(names, []string{"widget_create", "widget_update", "widget_delete", "watch_create", "watch_update", "watch_delete"}) || len(byName) != len(names) {
		t.Fatalf("tools = %v", names)
	}
	watch, _ := json.Marshal(parcelWatch())
	if out, err := byName["watch_create"](string(watch)); err != nil || !strings.Contains(out, `"status":"pending"`) {
		t.Fatalf("watch_create: %s %v", out, err)
	}
	req, _ := e.Request("parcel")
	if err := e.Accept("parcel", req.Hash); err != nil {
		t.Fatal(err)
	}
	w := parcelWatch()
	w.Title = "Parcel from the shop"
	changed, _ := json.Marshal(w)
	if _, err := byName["watch_update"](string(changed)); err != nil {
		t.Fatal(err)
	}
	if rec, _ := e.Get("parcel"); rec.Watch.Title != "Parcel from the shop" || rec.State.Status != widget.StatusPending {
		t.Fatalf("after watch_update: %+v", rec.State)
	}
	fuel, _ := json.Marshal(fuelWidget())
	if _, err := byName["watch_update"](string(fuel)); err == nil {
		t.Fatal("watch_update made a widget")
	}
	if _, err := byName["widget_delete"](`{"name":"parcel"}`); err == nil {
		t.Fatal("widget_delete deleted a watch")
	}
	if _, err := byName["watch_delete"](`{"name":"parcel"}`); err != nil {
		t.Fatal(err)
	}
}

// widget_create and widget_update take the size a widget stands at on Home, the same sizes its view
// allows as an arrangement; left out, a widget made takes its view's default and one updated keeps
// its size.
func TestTools_Size(t *testing.T) {
	e, err := widget.New(widget.Config{ReadOnly: everyTool, Path: filepath.Join(t.TempDir(), widget.StoreFile), Kinds: widget.Builtin(), Caller: &caller{answer: fuelAnswer}})
	if err != nil {
		t.Fatal(err)
	}
	ts, err := widget.Tools(e, nil)
	if err != nil {
		t.Fatal(err)
	}
	call := func(name string, w widget.Widget, size string) error {
		raw, _ := json.Marshal(w)
		var args map[string]any
		_ = json.Unmarshal(raw, &args)
		if size != "" {
			args["size"] = size
		}
		raw, _ = json.Marshal(args)
		for _, tl := range ts {
			if tl.Spec().Name == name {
				_, err := tl.Call(context.Background(), string(raw))
				return err
			}
		}
		t.Fatalf("no tool %s", name)
		return nil
	}
	if err := call("widget_create", fuelWidget(), "tall"); err == nil {
		t.Fatal("a tall stat was made")
	}
	if err := call("widget_create", fuelWidget(), "wide"); err != nil {
		t.Fatal(err)
	}
	if err := call("widget_update", fuelWidget(), ""); err != nil {
		t.Fatal(err)
	}
	if home := e.Home(); len(home) != 1 || home[0].Size != widget.SizeWide {
		t.Fatalf("home = %v", home)
	}
	if err := call("widget_update", fuelWidget(), "small"); err != nil {
		t.Fatal(err)
	}
	if home := e.Home(); home[0].Size != widget.SizeSmall {
		t.Fatalf("home = %v", home)
	}
}

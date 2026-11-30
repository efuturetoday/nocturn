package profile_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/profile"
)

func TestProfile_ApplyAndValidate(t *testing.T) {
	var p profile.Profile
	p, err := p.Apply(profile.Change{Field: profile.FieldPlaces, Place: &profile.Place{Name: "home", Address: "Hauptstr. 1, Berlin", Lat: new(52.5), Lon: new(13.4)}})
	if err != nil {
		t.Fatal(err)
	}
	p, err = p.Apply(profile.Change{Field: profile.FieldPlaces, Place: &profile.Place{Name: "Home", Address: "Ring 2"}})
	if err != nil || len(p.Places) != 1 || p.Places[0].Address != "Ring 2" {
		t.Fatalf("a place of the same name was not replaced: %+v %v", p.Places, err)
	}
	if p, err = p.Apply(profile.Change{Field: profile.FieldTimeZone, Value: "Europe/Berlin"}); err != nil || p.Location().String() != "Europe/Berlin" {
		t.Fatalf("time zone: %v", err)
	}
	for name, c := range map[string]profile.Change{
		"bad zone":       {Field: profile.FieldTimeZone, Value: "Mars/Olympus"},
		"bad language":   {Field: profile.FieldLanguage, Value: "German please"},
		"bad units":      {Field: profile.FieldUnits, Value: "furlongs"},
		"off the globe":  {Field: profile.FieldPlaces, Place: &profile.Place{Name: "x", Lat: new(91.0), Lon: new(0.0)}},
		"one coordinate": {Field: profile.FieldPlaces, Place: &profile.Place{Name: "x", Lat: new(1.0)}},
		"two lines":      {Field: profile.FieldPlaces, Place: &profile.Place{Name: "x", Address: "a\nb"}},
		"empty place":    {Field: profile.FieldPlaces, Place: &profile.Place{Name: "x"}},
		"remove nothing": {Field: profile.FieldPlaces, Remove: "gym"},
		"place on units": {Field: profile.FieldUnits, Value: "metric", Place: &profile.Place{Name: "x", Address: "y"}},
		"unknown field":  {Field: "birthday", Value: "1.1."},
	} {
		if _, err := p.Apply(c); err == nil {
			t.Errorf("%s: applied", name)
		}
	}
	only := p.Only([]profile.Field{profile.FieldPlaces})
	if _, ok := only["timeZone"]; ok || only["places"] == nil {
		t.Errorf("Only handed out %v", only)
	}
	if m := p.Missing(); strings.Join(m, ",") != "language,units" {
		t.Errorf("missing = %v", m)
	}
}

func TestStore_PersistsAndTells(t *testing.T) {
	path := filepath.Join(t.TempDir(), profile.File)
	s, err := profile.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	told := 0
	s.OnChange(func(profile.Profile) { told++ })
	if _, err := s.Change(profile.Change{Field: profile.FieldLanguage, Value: "de-DE"}); err != nil {
		t.Fatal(err)
	}
	again, err := profile.Open(path)
	if err != nil || again.Get().Language != "de-DE" || told != 1 {
		t.Fatalf("reopened %+v, told %d, %v", again.Get(), told, err)
	}
}

// profile_set asks with the field as its target, before it writes, and writes nothing it refuses.
func TestSetTool_AsksPerField(t *testing.T) {
	s, err := profile.Open(filepath.Join(t.TempDir(), profile.File))
	if err != nil {
		t.Fatal(err)
	}
	ts, err := s.Tools()
	if err != nil {
		t.Fatal(err)
	}
	set, err := agentkit.NewToolSet(ts...)
	if err != nil {
		t.Fatal(err)
	}
	var asked []gate.Action
	deny := gate.PolicyFunc(func(_ context.Context, a gate.Action) gate.Ruling {
		if a.Kind == profile.Kind {
			asked = append(asked, a)
			return gate.Denied()
		}
		return gate.Allowed()
	})
	ctx := gate.With(context.Background(), deny, gate.NewMemGrants(), nil)
	_, err = set.Call(ctx, profile.SetTool, `{"field":"units","value":"metric"}`)
	if !errors.Is(err, gate.ErrDenied) || len(asked) != 1 || asked[0].Target != "units" {
		t.Fatalf("err %v, asked %+v", err, asked)
	}
	if s.Get().Units != "" {
		t.Fatal("a refused change was written")
	}
	asked = nil
	if _, err := set.Call(ctx, profile.SetTool, `{"field":"units","value":"parsecs"}`); err == nil || len(asked) != 0 {
		t.Fatalf("an invalid value was asked about: %v %v", err, asked)
	}
	if !strings.Contains(profile.PromptLine(s.Get()), "places.home") {
		t.Error("the prompt line does not name what is missing")
	}
}

// Every field is described once and behaves alike through each path: a change sets it, an
// extension granted it is handed it, and it is no longer missing; a place given to a field of one
// value is refused, and clearing it makes it missing again.
func TestFields_EachIsSetHandedAndMissedAlike(t *testing.T) {
	values := map[profile.Field]profile.Change{
		profile.FieldPlaces:   {Field: profile.FieldPlaces, Place: &profile.Place{Name: "home", Address: "Ring 2"}},
		profile.FieldLanguage: {Field: profile.FieldLanguage, Value: "de-DE"},
		profile.FieldUnits:    {Field: profile.FieldUnits, Value: "metric"},
		profile.FieldTimeZone: {Field: profile.FieldTimeZone, Value: "Europe/Berlin"},
	}
	if len(values) != len(profile.Fields) {
		t.Fatalf("the test knows %d fields, the profile %d: %v", len(values), len(profile.Fields), profile.Fields)
	}
	for _, f := range profile.Fields {
		c, ok := values[f]
		if !ok {
			t.Fatalf("field %s has no sample here", f)
		}
		var p profile.Profile
		if _, ok := p.Only([]profile.Field{f})[string(f)]; ok {
			t.Errorf("%s: an empty profile handed a value", f)
		}
		p, err := p.Apply(c)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		only := p.Only([]profile.Field{f})
		if len(only) != 1 || only[string(f)] == nil {
			t.Errorf("%s: handed %v", f, only)
		}
		for _, m := range p.Missing() {
			if m == string(f) || (f == profile.FieldPlaces && m == "places.home") {
				t.Errorf("%s: still missing after it was set", f)
			}
		}
		if f == profile.FieldPlaces {
			continue
		}
		if _, err := p.Apply(profile.Change{Field: f, Value: c.Value, Remove: "home"}); err == nil {
			t.Errorf("%s: took a place", f)
		}
		cleared, err := p.Apply(profile.Change{Field: f})
		if err != nil || !strings.Contains(strings.Join(cleared.Missing(), ","), string(f)) {
			t.Errorf("%s: cleared to %+v (%v)", f, cleared, err)
		}
	}
}

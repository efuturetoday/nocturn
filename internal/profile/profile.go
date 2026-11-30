// Package profile is the household profile (ADR-39): a small typed store per workspace of what the
// household is — its named places, its language, its units, its time zone. Extensions read it, never
// memory; each field is a node of the permission tree (profile/<field>), so a plugin is handed only
// the fields its manifest declared and the owner granted.
//
// The assistant reads it with profile_get and changes it only with profile_set, a tool of the tree
// that asks by default (Kind, Spec): it may propose a value from what it remembers, it never writes one
// without the tool.
package profile

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/efuturetoday/nocturn/internal/fsutil"
	"github.com/efuturetoday/nocturn/internal/kinds"
)

// File is where a workspace keeps its profile: beside permissions.json, outside the mount.
const File = "profile.json"

// Kind is the gate Kind of profile_set; its target is the field changed.
const Kind = "profile"

// Spec registers Kind. The profile is what the household's extensions are told about it (where home
// is, which language), so a change asks in a chat and for an agent, and a spoken session may not make
// one. "Always" can be given per field.
var Spec = kinds.Spec{Kind: Kind, Attended: kinds.Ask, Unattended: kinds.Ask, Voice: false, Target: "glob"}

// Field is one field of the profile, and the name of its node.
type Field string

// The fields.
const (
	FieldPlaces   Field = "places"
	FieldLanguage Field = "language"
	FieldUnits    Field = "units"
	FieldTimeZone Field = "timeZone"
)

// field is one field of the profile, described once: its name, how a profile's value of it is
// validated and read out for an extension, what is missing of it, and how a change sets it. A new
// field is a descriptor and one entry in fields; nothing else switches over the names.
type field struct {
	name Field
	// check refuses a value of it the profile cannot hold.
	check func(p Profile) error
	// value is what an extension granted it is handed; false when it has no value.
	value func(p Profile) (any, bool)
	// missing is what the assistant is told it lacks.
	missing func(p Profile) []string
	// apply makes the change to out, a copy of the profile.
	apply func(out *Profile, c Change) error
}

// fields are the descriptors, in the order a surface shows them.
var fields = []field{
	placesField,
	valueField(FieldLanguage, func(p *Profile) *string { return &p.Language }, checkLanguage),
	valueField(FieldUnits, func(p *Profile) *Units { return &p.Units }, checkUnits),
	valueField(FieldTimeZone, func(p *Profile) *string { return &p.TimeZone }, checkTimeZone),
}

// Fields is every field, in the order a surface shows them.
var Fields = func() []Field {
	out := make([]Field, len(fields))
	for i, f := range fields {
		out[i] = f.name
	}
	return out
}()

// Known reports whether name is a field.
func Known(name string) bool { return slices.Contains(Fields, Field(name)) }

func lookup(name Field) (field, bool) {
	i := slices.IndexFunc(fields, func(f field) bool { return f.name == name })
	if i < 0 {
		return field{}, false
	}
	return fields[i], true
}

// Units are how measures are shown.
type Units string

// The unit systems.
const (
	Metric   Units = "metric"
	Imperial Units = "imperial"
)

// Profile is the household profile.
type Profile struct {
	Places   []Place `json:"places,omitempty"`
	Language string  `json:"language,omitempty"`
	Units    Units   `json:"units,omitempty"`
	TimeZone string  `json:"timeZone,omitempty"`
}

// Place is a named place: home, work, the gym. A plugin is handed its address and its coordinates.
type Place struct {
	Name    string   `json:"name"`
	Address string   `json:"address,omitempty"`
	Lat     *float64 `json:"lat,omitempty"`
	Lon     *float64 `json:"lon,omitempty"`
}

const (
	maxPlaces       = 24
	maxAddressRunes = 200
)

var (
	placeName = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} _-]{0,31}$`)
	language  = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z0-9]{2,8}){0,3}$`)
)

// Validate refuses a profile that is not one: a bad place, two places of one name, an unknown
// language tag, unit system or time zone.
func (p Profile) Validate() error {
	var errs []error
	for _, f := range fields {
		errs = append(errs, f.check(p))
	}
	return errors.Join(errs...)
}

// placesField is the named places: put one (by name, replacing one of that name) or remove one.
var placesField = field{
	name: FieldPlaces,
	check: func(p Profile) error {
		var errs []error
		if len(p.Places) > maxPlaces {
			errs = append(errs, fmt.Errorf("at most %d places", maxPlaces))
		}
		seen := map[string]bool{}
		for _, pl := range p.Places {
			if err := pl.Validate(); err != nil {
				errs = append(errs, err)
			}
			key := strings.ToLower(pl.Name)
			if seen[key] {
				errs = append(errs, fmt.Errorf("place %q given twice", pl.Name))
			}
			seen[key] = true
		}
		return errors.Join(errs...)
	},
	value: func(p Profile) (any, bool) { return p.Places, len(p.Places) > 0 },
	missing: func(p Profile) []string {
		if slices.ContainsFunc(p.Places, func(pl Place) bool { return strings.EqualFold(pl.Name, "home") }) {
			return nil
		}
		return []string{"places.home"}
	},
	apply: func(out *Profile, c Change) error {
		switch {
		case c.Place != nil && c.Remove == "":
			out.Places = slices.DeleteFunc(out.Places, func(pl Place) bool { return strings.EqualFold(pl.Name, c.Place.Name) })
			out.Places = append(out.Places, *c.Place)
		case c.Place == nil && c.Remove != "":
			n := len(out.Places)
			out.Places = slices.DeleteFunc(out.Places, func(pl Place) bool { return strings.EqualFold(pl.Name, c.Remove) })
			if len(out.Places) == n {
				return fmt.Errorf("no place %q", c.Remove)
			}
		default:
			return errors.New("places: give a place to put, or the name of one to remove")
		}
		return nil
	},
}

// valueField is a field of one value, set by a change's Value (empty clears it) and refused by check
// when it is not one; at is where a profile keeps it.
func valueField[T ~string](name Field, at func(*Profile) *T, check func(T) error) field {
	get := func(p Profile) T { return *at(&p) }
	return field{
		name: name,
		check: func(p Profile) error {
			if v := get(p); v != "" {
				return check(v)
			}
			return nil
		},
		value: func(p Profile) (any, bool) { v := get(p); return v, v != "" },
		missing: func(p Profile) []string {
			if get(p) == "" {
				return []string{string(name)}
			}
			return nil
		},
		apply: func(out *Profile, c Change) error {
			if c.Place != nil || c.Remove != "" {
				return fmt.Errorf("%s takes a value, not a place", name)
			}
			*at(out) = T(c.Value)
			return nil
		},
	}
}

func checkLanguage(v string) error {
	if !language.MatchString(v) {
		return fmt.Errorf("language %q is not a language tag such as de-DE", v)
	}
	return nil
}

func checkUnits(v Units) error {
	if v != Metric && v != Imperial {
		return fmt.Errorf("units %q (want metric or imperial)", v)
	}
	return nil
}

func checkTimeZone(v string) error {
	if _, err := time.LoadLocation(v); err != nil || v == "Local" {
		return fmt.Errorf("time zone %q is not an IANA zone such as Europe/Berlin", v)
	}
	return nil
}

// Validate refuses a place without a usable name, with an address of more than a line, or with
// coordinates off the globe or only one of them.
func (pl Place) Validate() error {
	switch {
	case !placeName.MatchString(pl.Name):
		return fmt.Errorf("place name %q: 1 to 32 letters, digits, spaces, - or _", pl.Name)
	case utf8.RuneCountInString(pl.Address) > maxAddressRunes || strings.ContainsFunc(pl.Address, isControl):
		return fmt.Errorf("place %q: an address of one line, at most %d characters", pl.Name, maxAddressRunes)
	case (pl.Lat == nil) != (pl.Lon == nil):
		return fmt.Errorf("place %q: both coordinates or neither", pl.Name)
	case pl.Lat != nil && (math.IsNaN(*pl.Lat) || *pl.Lat < -90 || *pl.Lat > 90 || math.IsNaN(*pl.Lon) || *pl.Lon < -180 || *pl.Lon > 180):
		return fmt.Errorf("place %q: coordinates off the globe", pl.Name)
	case pl.Address == "" && pl.Lat == nil:
		return fmt.Errorf("place %q: an address or coordinates", pl.Name)
	}
	return nil
}

func isControl(r rune) bool { return r < 0x20 || r == 0x7f }

// Missing lists the fields without a value, and "places.home" when there is no home.
func (p Profile) Missing() []string {
	out := []string{}
	for _, f := range fields {
		out = append(out, f.missing(p)...)
	}
	return out
}

// PlaceNames is the names of the places, in order.
func (p Profile) PlaceNames() []string {
	out := make([]string, 0, len(p.Places))
	for _, pl := range p.Places {
		out = append(out, pl.Name)
	}
	return out
}

// Location is the profile's time zone, Local when it names none.
func (p Profile) Location() *time.Location {
	if p.TimeZone != "" {
		if l, err := time.LoadLocation(p.TimeZone); err == nil {
			return l
		}
	}
	return time.Local
}

// Only is the profile as a map holding just the fields given, those with a value: what a plugin is
// handed.
func (p Profile) Only(names []Field) map[string]any {
	out := map[string]any{}
	for _, name := range names {
		if f, ok := lookup(name); ok {
			if v, ok := f.value(p); ok {
				out[string(name)] = v
			}
		}
	}
	return out
}

// Change is one change of the profile: a field set to a value, a place put (by name, replacing one
// of that name) or a place removed.
type Change struct {
	Field Field `json:"field"`
	// Value is the new language, units or time zone; empty clears it.
	Value string `json:"value,omitempty"`
	// Place is the place put, for FieldPlaces; Remove takes the place of that name away instead.
	Place  *Place `json:"place,omitempty"`
	Remove string `json:"remove,omitempty"`
}

// Apply is p with the change made, validated.
func (p Profile) Apply(c Change) (Profile, error) {
	f, ok := lookup(c.Field)
	if !ok {
		return p, fmt.Errorf("unknown field %q (want %v)", c.Field, Fields)
	}
	out := p
	out.Places = slices.Clone(p.Places)
	if err := f.apply(&out, c); err != nil {
		return p, err
	}
	if err := out.Validate(); err != nil {
		return p, err
	}
	return out, nil
}

// Store is a workspace's profile on disk. It reads the file again before every change, so the
// terminal and the daemon do not overwrite each other.
type Store struct {
	path string
	mu   sync.Mutex
	cur  Profile
	obs  []func(Profile)
}

// Open reads the profile at path; a missing file is an empty profile, an unreadable one an error.
func Open(path string) (*Store, error) {
	s := &Store{path: path}
	p, err := read(path)
	if err != nil {
		return nil, err
	}
	s.cur = p
	return s, nil
}

func read(path string) (Profile, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Profile{}, nil
	}
	if err != nil {
		return Profile{}, err
	}
	var p Profile
	if err := json.Unmarshal(data, &p); err != nil {
		return Profile{}, fmt.Errorf("%s: %w", path, err)
	}
	if err := p.Validate(); err != nil {
		return Profile{}, fmt.Errorf("%s: %w", path, err)
	}
	return p, nil
}

// Get is the profile.
func (s *Store) Get() Profile {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.cur
	p.Places = slices.Clone(p.Places)
	return p
}

// Change applies one change and writes the profile.
func (s *Store) Change(c Change) (Profile, error) {
	return s.update(func(p Profile) (Profile, error) { return p.Apply(c) })
}

// Set replaces the whole profile (the app's settings page saves it as one).
func (s *Store) Set(p Profile) (Profile, error) {
	return s.update(func(Profile) (Profile, error) { return p, p.Validate() })
}

func (s *Store) update(fn func(Profile) (Profile, error)) (Profile, error) {
	s.mu.Lock()
	cur, err := read(s.path)
	if err != nil {
		s.mu.Unlock()
		return Profile{}, err
	}
	next, err := fn(cur)
	if err != nil {
		s.mu.Unlock()
		return Profile{}, err
	}
	data, err := json.MarshalIndent(next, "", "  ")
	if err == nil {
		err = fsutil.WriteFileAtomic(s.path, append(data, '\n'), 0o600)
	}
	if err != nil {
		s.mu.Unlock()
		return Profile{}, err
	}
	s.cur = next
	obs := slices.Clone(s.obs)
	s.mu.Unlock()
	for _, fn := range obs {
		fn(next)
	}
	return next, nil
}

// OnChange is told every change, outside the store's lock. Set at wiring time.
func (s *Store) OnChange(fn func(Profile)) {
	s.mu.Lock()
	s.obs = append(s.obs, fn)
	s.mu.Unlock()
}

// Package form is the one shape of "values a person fills in" that an extension declares: a flat
// JSON Schema object of typed properties. A plugin's settings and a widget template's parameters are
// both one; a surface renders a form from it and the daemon checks what comes back against it.
//
// It is a subset on purpose. A property is a string (free, with an enum, or with the format uri or
// hostname), an integer, a number or a boolean, with a title, a description, a default and bounds.
// No nesting, no references, no conditionals: a form a person fills in on a phone does not need
// them, and every keyword a validator does not know is one whose meaning would be a guess.
//
// Values travel as text (the store of an extension's config holds text) and are typed when read
// (Typed).
package form

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Schema is a flat object schema.
type Schema struct {
	Type       string              `json:"type"`
	Properties map[string]Property `json:"properties"`
	Required   []string            `json:"required,omitempty"`
	// Order is the order a form shows the properties in, when it is not "required first, then by
	// name": the ones named here first, as named, then the rest. A property is named at most once.
	Order []string `json:"order,omitempty"`
}

// Property is one value of a form.
type Property struct {
	Type        PropertyType `json:"type"`
	Title       string       `json:"title,omitempty"`
	Description string       `json:"description,omitempty"`
	Enum        []string     `json:"enum,omitempty"`
	Format      Format       `json:"format,omitempty"`
	Default     any          `json:"default,omitempty" tstype:"string | number | boolean"`
	Minimum     *float64     `json:"minimum,omitempty"`
	Maximum     *float64     `json:"maximum,omitempty"`
	MaxLength   int          `json:"maxLength,omitempty"`
}

// PropertyType is a property's JSON type.
type PropertyType string

// The types a property may have.
const (
	TypeString  PropertyType = "string"
	TypeInteger PropertyType = "integer"
	TypeNumber  PropertyType = "number"
	TypeBoolean PropertyType = "boolean"
)

// Format narrows a string.
type Format string

// The formats a string may have.
const (
	FormatURI      Format = "uri"
	FormatHostname Format = "hostname"
)

// The bounds of a form.
const (
	maxProperties = 24
	maxValueBytes = 512
	maxTextBytes  = 200
	maxEnum       = 32
)

// nameRe is a property's name: what a placeholder names it by.
var nameRe = regexp.MustCompile(`^[a-z][a-zA-Z0-9_]{0,31}$`)

// Parse reads and validates a schema; empty input is no schema.
func Parse(raw json.RawMessage) (*Schema, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var s Schema
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("form: %w", err)
	}
	if err := s.Validate(); err != nil {
		return nil, err
	}
	return &s, nil
}

// Validate refuses a schema outside the subset.
func (s Schema) Validate() error {
	if s.Type != "object" {
		return errors.New(`form: type must be "object"`)
	}
	if len(s.Properties) == 0 || len(s.Properties) > maxProperties {
		return fmt.Errorf("form: 1 to %d properties", maxProperties)
	}
	var errs []error
	for _, name := range s.Names() {
		p := s.Properties[name]
		if !nameRe.MatchString(name) {
			errs = append(errs, fmt.Errorf("form: property name %q (want %s)", name, nameRe))
			continue
		}
		if err := p.validate(); err != nil {
			errs = append(errs, fmt.Errorf("form: %s: %w", name, err))
		}
	}
	for _, r := range s.Required {
		if _, ok := s.Properties[r]; !ok {
			errs = append(errs, fmt.Errorf("form: required %q is no property", r))
		}
	}
	for i, o := range s.Order {
		if _, ok := s.Properties[o]; !ok {
			errs = append(errs, fmt.Errorf("form: order names %q, which is no property", o))
		} else if slices.Contains(s.Order[:i], o) {
			errs = append(errs, fmt.Errorf("form: order names %q twice", o))
		}
	}
	return errors.Join(errs...)
}

func (p Property) validate() error {
	if utf8.RuneCountInString(p.Title) > 80 || utf8.RuneCountInString(p.Description) > maxTextBytes {
		return errors.New("title of at most 80 and description of at most 200 characters")
	}
	switch p.Type {
	case TypeString:
		if p.Minimum != nil || p.Maximum != nil {
			return errors.New("a string has no minimum or maximum")
		}
		if len(p.Enum) > maxEnum {
			return fmt.Errorf("at most %d enum values", maxEnum)
		}
		if len(p.Enum) > 0 && p.Format != "" {
			return errors.New("an enum or a format, not both")
		}
		switch p.Format {
		case "", FormatURI, FormatHostname:
		default:
			return fmt.Errorf("format %q (want uri or hostname)", p.Format)
		}
		if p.MaxLength < 0 || p.MaxLength > maxValueBytes {
			return fmt.Errorf("maxLength 1 to %d", maxValueBytes)
		}
		for _, e := range p.Enum {
			if e == "" || len(e) > maxValueBytes || strings.ContainsFunc(e, isControl) {
				return fmt.Errorf("enum value %q", e)
			}
		}
	case TypeInteger, TypeNumber:
		if len(p.Enum) > 0 || p.Format != "" || p.MaxLength != 0 {
			return errors.New("a number has no enum, format or maxLength")
		}
		if p.Minimum != nil && p.Maximum != nil && *p.Minimum > *p.Maximum {
			return errors.New("minimum above maximum")
		}
	case TypeBoolean:
		if len(p.Enum) > 0 || p.Format != "" || p.MaxLength != 0 || p.Minimum != nil || p.Maximum != nil {
			return errors.New("a boolean has nothing but a title, a description and a default")
		}
	default:
		return fmt.Errorf("type %q (want string, integer, number or boolean)", p.Type)
	}
	if p.Default != nil {
		if err := p.Check(textOf(p.Default)); err != nil {
			return fmt.Errorf("default: %w", err)
		}
	}
	return nil
}

// Names lists the properties, sorted.
func (s Schema) Names() []string {
	out := make([]string, 0, len(s.Properties))
	for k := range s.Properties {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// Ordered lists the properties in the order a form shows them: Order's first, then the rest required
// first and by name.
func (s Schema) Ordered() []string {
	out := slices.Clone(s.Order)
	rest := slices.DeleteFunc(s.Names(), func(n string) bool { return slices.Contains(s.Order, n) })
	slices.SortStableFunc(rest, func(a, b string) int {
		switch ra, rb := s.IsRequired(a), s.IsRequired(b); {
		case ra && !rb:
			return -1
		case rb && !ra:
			return 1
		}
		return 0
	})
	return append(out, rest...)
}

// IsRequired reports whether a property must have a value.
func (s Schema) IsRequired(name string) bool { return slices.Contains(s.Required, name) }

// Check validates one value as text against its property.
func (p Property) Check(raw string) error {
	if len(raw) > maxValueBytes {
		return fmt.Errorf("longer than %d bytes", maxValueBytes)
	}
	if strings.ContainsFunc(raw, isControl) {
		return errors.New("contains a control character")
	}
	switch p.Type {
	case TypeString:
		if p.MaxLength > 0 && utf8.RuneCountInString(raw) > p.MaxLength {
			return fmt.Errorf("longer than %d characters", p.MaxLength)
		}
		if len(p.Enum) > 0 && !slices.Contains(p.Enum, raw) {
			return fmt.Errorf("not one of %s", strings.Join(p.Enum, ", "))
		}
		switch p.Format {
		case FormatURI:
			u, err := url.Parse(raw)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return errors.New("not an http(s) URL")
			}
		case FormatHostname:
			if raw == "" || strings.ContainsAny(raw, "/ \t?#@") {
				return errors.New("not a bare host")
			}
		}
	case TypeInteger, TypeNumber:
		f, err := strconv.ParseFloat(raw, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return errors.New("not a number")
		}
		if p.Type == TypeInteger && f != math.Trunc(f) {
			return errors.New("not an integer")
		}
		if p.Minimum != nil && f < *p.Minimum {
			return fmt.Errorf("below %v", *p.Minimum)
		}
		if p.Maximum != nil && f > *p.Maximum {
			return fmt.Errorf("above %v", *p.Maximum)
		}
	case TypeBoolean:
		if raw != "true" && raw != "false" {
			return errors.New("not true or false")
		}
	}
	return nil
}

// Check validates values against the schema: nothing undeclared, every required one present, each
// value its property's shape.
func (s Schema) Check(values map[string]string) error {
	var errs []error
	for name := range values {
		if _, ok := s.Properties[name]; !ok {
			errs = append(errs, fmt.Errorf("%q is not declared", name))
		}
	}
	for _, name := range s.Names() {
		raw, ok := values[name]
		if !ok || strings.TrimSpace(raw) == "" {
			if s.IsRequired(name) && s.Properties[name].Default == nil {
				errs = append(errs, fmt.Errorf("%q is required", name))
			}
			continue
		}
		if err := s.Properties[name].Check(raw); err != nil {
			errs = append(errs, fmt.Errorf("%q: %w", name, err))
		}
	}
	return errors.Join(errs...)
}

// WithDefaults is values with every unset property that has a default set to it, as text.
func (s Schema) WithDefaults(values map[string]string) map[string]string {
	out := make(map[string]string, len(s.Properties))
	for name, p := range s.Properties {
		if v, ok := values[name]; ok && strings.TrimSpace(v) != "" {
			out[name] = v
		} else if p.Default != nil {
			out[name] = textOf(p.Default)
		}
	}
	return out
}

// Typed is values with defaults, each as its type: what a plugin's code is handed.
func (s Schema) Typed(values map[string]string) map[string]any {
	out := map[string]any{}
	for name, raw := range s.WithDefaults(values) {
		switch s.Properties[name].Type {
		case TypeInteger, TypeNumber:
			if f, err := strconv.ParseFloat(raw, 64); err == nil {
				out[name] = f
			}
		case TypeBoolean:
			out[name] = raw == "true"
		default:
			out[name] = raw
		}
	}
	return out
}

// Sample is one valid value per property (its default, its first enum value, or one of its type),
// for checking what a schema feeds before anybody has filled it in.
func (s Schema) Sample() map[string]string {
	out := map[string]string{}
	for name, p := range s.Properties {
		switch {
		case p.Default != nil:
			out[name] = textOf(p.Default)
		case len(p.Enum) > 0:
			out[name] = p.Enum[0]
		case p.Type == TypeBoolean:
			out[name] = "false"
		case p.Type == TypeInteger || p.Type == TypeNumber:
			n := 1.0
			if p.Minimum != nil {
				n = *p.Minimum
			}
			out[name] = strconv.FormatFloat(n, 'f', -1, 64)
		case p.Format == FormatURI:
			out[name] = "https://example.com"
		case p.Format == FormatHostname:
			out[name] = "example.com"
		default:
			out[name] = "x"
		}
	}
	return out
}

func textOf(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(t)
	default:
		b, _ := json.Marshal(v)
		return string(b)
	}
}

func isControl(r rune) bool { return r < 0x20 || r == 0x7f }

package work

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/efuturetoday/nocturn/agentkit"
)

// Validate checks raw against the type's schema: the types, the required fields, the enums, and no
// field the schema does not name; then against the blocks of its layout, each reading the data at its
// paths. An error names the place ("data/ingredients/2/text") and what was wanted, so a model can fix
// its call. A type without a schema takes no data.
func Validate(t Type, raw json.RawMessage) error {
	empty := len(raw) == 0 || string(raw) == "null"
	if t.Schema == nil {
		if empty {
			return nil
		}
		return fmt.Errorf("data: a %s holds no data", t.Name)
	}
	if empty {
		raw = json.RawMessage("{}")
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return fmt.Errorf("data: not JSON: %w", err)
	}
	if err := check(t.Schema, v, "data"); err != nil {
		return err
	}
	return checkBlocks(t, v)
}

func check(s *agentkit.Schema, v any, at string) error {
	switch s.Type {
	case agentkit.TypeObject:
		obj, ok := v.(map[string]any)
		if !ok {
			return fmt.Errorf("%s: want an object", at)
		}
		for _, name := range s.Required {
			if _, ok := obj[name]; !ok {
				return fmt.Errorf("%s/%s: missing", at, name)
			}
		}
		var errs []error
		for _, name := range slices.Sorted(maps.Keys(obj)) {
			ps, ok := s.Properties[name]
			if !ok {
				errs = append(errs, fmt.Errorf("%s/%s: not a field here (fields: %s)", at, name, strings.Join(slices.Sorted(maps.Keys(s.Properties)), ", ")))
				continue
			}
			if err := check(ps, obj[name], at+"/"+name); err != nil {
				errs = append(errs, err)
			}
		}
		return errors.Join(errs...)
	case agentkit.TypeArray:
		arr, ok := v.([]any)
		if !ok {
			return fmt.Errorf("%s: want a list", at)
		}
		if s.Items == nil {
			return nil
		}
		var errs []error
		for i, e := range arr {
			if err := check(s.Items, e, at+"/"+strconv.Itoa(i)); err != nil {
				errs = append(errs, err)
			}
		}
		return errors.Join(errs...)
	case agentkit.TypeString:
		str, ok := v.(string)
		if !ok {
			return fmt.Errorf("%s: want a string", at)
		}
		if len(s.Enum) > 0 && !slices.Contains(s.Enum, str) {
			return fmt.Errorf("%s: %q is not one of %s", at, str, strings.Join(s.Enum, ", "))
		}
	case agentkit.TypeNumber:
		if _, ok := v.(float64); !ok {
			return fmt.Errorf("%s: want a number", at)
		}
	case agentkit.TypeInteger:
		if f, ok := v.(float64); !ok || f != math.Trunc(f) {
			return fmt.Errorf("%s: want a whole number", at)
		}
	case agentkit.TypeBoolean:
		if _, ok := v.(bool); !ok {
			return fmt.Errorf("%s: want true or false", at)
		}
	}
	return nil
}

// Lookup is the value at a JSON pointer ("/ingredients/0/text") in raw; false when there is none.
func Lookup(raw json.RawMessage, pointer string) (any, bool) {
	var v any
	if len(raw) == 0 || json.Unmarshal(raw, &v) != nil {
		return nil, false
	}
	return valueAt(v, pointer)
}

// valueAt is the value at a JSON pointer in v, decoded JSON; false when there is none.
func valueAt(v any, pointer string) (any, bool) {
	if pointer == "" {
		return v, true
	}
	for part := range strings.SplitSeq(strings.TrimPrefix(pointer, "/"), "/") {
		part = unescape(part)
		switch cur := v.(type) {
		case map[string]any:
			next, ok := cur[part]
			if !ok {
				return nil, false
			}
			v = next
		case []any:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(cur) {
				return nil, false
			}
			v = cur[i]
		default:
			return nil, false
		}
	}
	return v, true
}

// unescape is one part of a JSON pointer as the name it stands for ("a~1b" is "a/b").
func unescape(part string) string {
	return strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
}

// SchemaJSON is a type's schema as JSON Schema, for a surface's editor; nil for a type without one.
func SchemaJSON(s *agentkit.Schema) json.RawMessage {
	if s == nil {
		return nil
	}
	b, err := json.Marshal(s.Render(func(t agentkit.SchemaType) string { return string(t) }))
	if err != nil {
		return nil
	}
	return b
}

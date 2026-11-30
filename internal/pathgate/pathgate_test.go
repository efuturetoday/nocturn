package pathgate_test

import (
	"reflect"
	"testing"

	"github.com/efuturetoday/nocturn/internal/pathgate"
)

func TestMatch(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		pattern, target string
		want            bool
	}{
		{"*", "anything/at/all.md", true},
		{"notes/todo.md", "notes/todo.md", true},
		{"notes/*", "notes/todo.md", true},
		{"notes/*", "notes/2026/todo.md", false}, // "*" does not cross "/"
		{"notes/*", "other/todo.md", false},
		{"notes/*.md", "notes/todo.txt", false},
		{"notes/[", "notes/[", true},  // an equal path covers itself even when it is no valid glob
		{"notes/[", "notes/x", false}, // a malformed pattern covers nothing else
	} {
		if got := pathgate.Match(tc.pattern, tc.target); got != tc.want {
			t.Errorf("Match(%q, %q) = %v, want %v", tc.pattern, tc.target, got, tc.want)
		}
	}
}

func TestSuggest(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		target string
		want   []string
	}{
		{"notes/todo.md", []string{"notes/*"}},
		{"a/b/c.md", []string{"a/b/*"}},
		{"todo.md", nil}, // the root: no step wider than the file itself
		{"", nil},
	} {
		if got := pathgate.Suggest(tc.target); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Suggest(%q) = %v, want %v", tc.target, got, tc.want)
		}
	}
}

// The suggested widening covers the target it was made for, or the grant would not stop the next ask.
func TestSuggestionCoversTarget(t *testing.T) {
	t.Parallel()
	for _, target := range []string{"notes/todo.md", "a/b/c.md"} {
		for _, g := range pathgate.Suggest(target) {
			if !pathgate.Match(g, target) {
				t.Errorf("suggestion %q does not cover %q", g, target)
			}
		}
	}
}

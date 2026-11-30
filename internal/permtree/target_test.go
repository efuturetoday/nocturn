package permtree_test

import (
	"slices"
	"testing"

	"github.com/efuturetoday/nocturn/internal/permtree"
)

func TestTargetMatch(t *testing.T) {
	tests := []struct {
		typ             permtree.TargetType
		pattern, target string
		want            bool
	}{
		{permtree.Host, "*.home.example", "fw.home.example", true},
		{permtree.Host, "*.home.example", "home.example", true},
		{permtree.Host, "*.home.example", "home.example.evil.example", false},
		{permtree.Host, "*.home.example", "evilhome.example", false},
		{permtree.Host, "github.com", "github.com", true},
		{permtree.Host, "github.com", "api.github.com", false},
		{permtree.Path, "notes/*", "notes/todo.md", true},
		{permtree.Path, "notes/*", "notes/2026/todo.md", false},
		{permtree.Address, "*@firma.de", "Chef@Firma.de", true},
		{permtree.Address, "*@firma.de", "chef@evilfirma.de", false},
		{permtree.Address, "me@home.example", "ME@home.example", true},
		{permtree.Glob, "a*c", "abbc", true},
		{permtree.Glob, "a*", "a/b/c", true},
		{permtree.Glob, "a?c", "abc", true},
		{permtree.Glob, "a?c", "ac", false},
		{permtree.Glob, "*b*", "aaa", false},
		{permtree.Glob, "abc", "abc", true},
		{permtree.Glob, "abc", "abd", false},
		{permtree.Glob, "", "", false},
		{permtree.Host, "", "x", false},
		{permtree.Host, "*", "", false},
		{permtree.TargetType("url"), "*", "x", false},
		{permtree.TargetType(""), "*", "x", false},
	}
	for _, tt := range tests {
		if got := tt.typ.Match(tt.pattern, tt.target); got != tt.want {
			t.Errorf("%q.Match(%q, %q) = %v, want %v", tt.typ, tt.pattern, tt.target, got, tt.want)
		}
	}
}

func TestTargetWiden(t *testing.T) {
	tests := []struct {
		typ    permtree.TargetType
		target string
		want   []string
	}{
		{permtree.Host, "portainer.home.example", []string{"*.home.example"}},
		{permtree.Host, "home.example", nil},
		{permtree.Host, "localhost", nil},
		{permtree.Path, "notes/todo.md", []string{"notes/*"}},
		{permtree.Path, "todo.md", nil},
		{permtree.Address, "chef@firma.de", []string{"*@firma.de"}},
		{permtree.Address, "nobody", nil},
		{permtree.Glob, "anything", nil},
		{permtree.TargetType(""), "x", nil},
	}
	for _, tt := range tests {
		if got := tt.typ.Widen(tt.target); !slices.Equal(got, tt.want) {
			t.Errorf("%q.Widen(%q) = %q, want %q", tt.typ, tt.target, got, tt.want)
		}
	}
}

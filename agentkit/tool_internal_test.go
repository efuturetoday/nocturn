package agentkit

import "testing"

func TestTruncateChars_RuneSafe(t *testing.T) {
	tests := []struct {
		name  string
		in    string
		limit int
		want  string
	}{
		{"unbounded when zero", "abc", 0, "abc"},
		{"ascii truncated", "héllo", 3, "hél"},
		{"multibyte cut on rune boundary", "日本語ab", 2, "日本"},
		{"limit above length keeps all", "ab", 5, "ab"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := truncateChars(tt.in, tt.limit); got != tt.want {
				t.Fatalf("truncateChars(%q, %d) = %q, want %q", tt.in, tt.limit, got, tt.want)
			}
		})
	}
}

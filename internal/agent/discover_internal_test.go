package agent

import (
	"os"
	"path/filepath"
	"testing"
)

// loadAgent leaves the name empty when the frontmatter omits it — Discover resolves
// the name (defaulting to the folder), so a nameless agent.md is no longer an error.
func TestLoadAgent_MissingName_LeftForDiscover(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "agent.md")
	if err := os.WriteFile(path, []byte("---\ntools:\n  - http\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a, _, err := loadAgent(path)
	if err != nil {
		t.Fatalf("loadAgent = %v, want no error (name defaulting is Discover's job)", err)
	}
	if a == nil || a.Name != "" {
		t.Fatalf("loadAgent name = %+v, want empty (resolved by Discover)", a)
	}
}

func TestLoadAgent_AbsentFile_NilNil(t *testing.T) {
	t.Parallel()

	a, _, err := loadAgent(filepath.Join(t.TempDir(), "nope", "agent.md"))
	if err != nil {
		t.Errorf("loadAgent on absent file returned error: %v", err)
	}
	if a != nil {
		t.Errorf("loadAgent on absent file = %+v, want nil", a)
	}
}

// An agent.md is read with the shared frontmatter reader: no block means the whole file is the
// instructions, a well-formed block is split off, and a block that never closes is refused, since its
// tools and budget would otherwise be guessed.
func TestLoadAgent_Frontmatter(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, in, wantInstructions string
		wantErr                    bool
	}{
		{name: "no frontmatter: all instructions", in: "hello\nworld", wantInstructions: "hello\nworld"},
		{name: "leading blank lines are trimmed", in: "  \n\nhello there", wantInstructions: "hello there"},
		{name: "well formed", in: "---\nname: x\n---\nbody", wantInstructions: "body"},
		{name: "multi-line body", in: "---\nautonomy: guarded\n---\nline1\nline2\n", wantInstructions: "line1\nline2"},
		{name: "unterminated block is refused", in: "---\nname: x\nautonomy: guarded\nno closing fence", wantErr: true},
		{name: "invalid YAML is refused", in: "---\nname: [x\n---\nbody", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "agent.md")
			if err := os.WriteFile(path, []byte(tc.in), 0o644); err != nil {
				t.Fatal(err)
			}
			a, _, err := loadAgent(path)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("loadAgent accepted %q: %+v", tc.in, a)
				}
				return
			}
			if err != nil || a.Instructions != tc.wantInstructions {
				t.Fatalf("loadAgent = %+v, %v; want instructions %q", a, err, tc.wantInstructions)
			}
		})
	}
}

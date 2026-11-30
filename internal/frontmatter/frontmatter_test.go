package frontmatter_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/internal/frontmatter"
)

func TestParse(t *testing.T) {
	for _, tc := range []struct {
		name, in, wantName, wantDesc, wantBody string
	}{
		{"plain", "---\nname: n\ndescription: d\n---\nbody\n", "n", "d", "body\n"},
		{"yaml end marker", "---\nname: n\n...\nbody", "n", "", "body"},
		{"crlf closer", "---\nname: n\n---\r\nbody", "n", "", "body"},
		{"bom and blank lines before the opener", "\xef\xbb\xbf\n---\nname: n\n---\nbody", "n", "", "body"},
		{"closer at the end, no body", "---\nname: n\n---", "n", "", ""},
	} {
		m, body, err := frontmatter.Parse([]byte(tc.in))
		if err != nil || m.Name != tc.wantName || m.Description != tc.wantDesc || body != tc.wantBody {
			t.Errorf("%s: Parse = %+v, %q, %v", tc.name, m, body, err)
		}
	}
}

func TestParse_Errors(t *testing.T) {
	if _, _, err := frontmatter.Parse([]byte("just text")); !errors.Is(err, frontmatter.ErrNone) || errors.Is(err, frontmatter.ErrUnterminated) {
		t.Errorf("no block: err = %v, want ErrNone only", err)
	}
	_, _, err := frontmatter.Parse([]byte("---\nname: n\nnever closed"))
	if !errors.Is(err, frontmatter.ErrUnterminated) || !errors.Is(err, frontmatter.ErrNone) {
		t.Errorf("unterminated: err = %v, want ErrUnterminated (which is also ErrNone)", err)
	}
	if _, _, err := frontmatter.Parse([]byte("---\nname: [x\n---\nbody")); err == nil {
		t.Error("invalid YAML accepted")
	}
	huge := "---\ndescription: " + strings.Repeat("x", 17<<10) + "\n---\nbody"
	if _, _, err := frontmatter.Parse([]byte(huge)); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Errorf("oversized block: err = %v, want the size cap", err)
	}
}

// Decode fills a caller's own struct with the same splitting and cap.
func TestDecode(t *testing.T) {
	var v struct {
		Tools    []string `yaml:"tools"`
		Autonomy string   `yaml:"autonomy"`
	}
	body, err := frontmatter.Decode([]byte("---\ntools: [a, b]\nautonomy: guarded\n---\ndo it"), &v)
	if err != nil || body != "do it" || v.Autonomy != "guarded" || len(v.Tools) != 2 {
		t.Fatalf("Decode = %+v, %q, %v", v, body, err)
	}
}

// Render is Parse's inverse, including values YAML would need quoting for.
func TestRenderRoundTrip(t *testing.T) {
	in := frontmatter.Meta{Name: "n", Description: `a "quoted": value, with a colon`}
	m, body, err := frontmatter.Parse([]byte(frontmatter.Render(in, "the body\n")))
	if err != nil || m != in || body != "the body\n" {
		t.Fatalf("round trip = %+v, %q, %v", m, body, err)
	}
}

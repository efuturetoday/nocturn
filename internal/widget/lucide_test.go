package widget

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The icons a glyph may be are Lucide's, all of them: the list the daemon embeds is the list of the
// icon package the app draws from and of the files the app loads them from, and the words a template
// has used so far are on it. A new version of the package makes this fail until
// `node mobile/scripts/lucide-glyphs.mjs` has written the list and the files again.
func TestLucideList_IsCurrent(t *testing.T) {
	listed := strings.Fields(lucideIcons)
	if len(listed) < 1500 || !slices.IsSorted(listed) {
		t.Fatalf("the list has %d names, sorted: %v", len(listed), slices.IsSorted(listed))
	}
	for _, n := range []string{"cloud-rain", "cloud-lightning", "sun", "moon", "cloud-sun", "cloud-moon", "cloud", "cloud-fog",
		"cloud-drizzle", "snowflake", "train-front", "fuel", "package", "triangle-alert"} {
		if !IsGlyph(n) {
			t.Errorf("%q is no Lucide icon", n)
		}
	}
	for _, n := range []string{"", "rain", "Sun", "sun ", "../sun", "sunny"} {
		if IsGlyph(n) {
			t.Errorf("%q is accepted", n)
		}
	}

	// The files the app fetches an icon from.
	files, err := os.ReadDir(filepath.Join("..", "..", "mobile", "public", "glyphs"))
	if err != nil {
		t.Fatal(err)
	}
	var have []string
	for _, f := range files {
		have = append(have, strings.TrimSuffix(f.Name(), ".json"))
	}
	slices.Sort(have)
	if !slices.Equal(listed, have) {
		t.Errorf("mobile/public/glyphs holds %d icons, the list %d: run node mobile/scripts/lucide-glyphs.mjs", len(have), len(listed))
	}

	// The package itself, where the app's dependencies are installed.
	src, err := os.ReadFile(filepath.Join("..", "..", "mobile", "node_modules", "@lucide", "angular", "fesm2022", "lucide-angular.mjs"))
	if err != nil {
		t.Skip("the app's dependencies are not installed: the list was held to its files only")
	}
	names := map[string]bool{}
	for _, m := range regexp.MustCompile(`static icon = \{\s*name: "([^"]+)"(?:[^;]*?aliases: \[([^\]]*)\])?`).FindAllStringSubmatch(string(src), -1) {
		names[m[1]] = true
		for _, a := range regexp.MustCompile(`"([^"]+)"`).FindAllStringSubmatch(m[2], -1) {
			names[a[1]] = true
		}
	}
	want := slices.Sorted(maps.Keys(names))
	if !slices.Equal(listed, want) {
		t.Errorf("the list has %d icons, @lucide/angular %d: run node mobile/scripts/lucide-glyphs.mjs", len(listed), len(want))
	}
}

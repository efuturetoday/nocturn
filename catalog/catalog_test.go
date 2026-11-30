// Package catalog_test checks the PUBLISHED catalog the way a daemon reads it: over HTTP, through
// library.Store, with every check the daemon applies. Nothing here parses the JSON by hand — a test
// with its own parser would prove the file is fine and say nothing about whether the daemon can use
// it.
package catalog_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/library"
	"github.com/efuturetoday/nocturn/internal/mcp"
	"github.com/efuturetoday/nocturn/internal/plugin"
	"github.com/efuturetoday/nocturn/internal/skill"
)

// published is the generated catalog, as it will be served.
const published = "../docs/public/catalog.json"

// src is the source tree entries are authored in.
const src = "extensions"

// TestThePublishedCatalogOffersEverySignedEntry is the drop detector: the daemon's own parser reads
// the published file, and what comes out has to match the signed folders in the source tree. An
// UNSIGNED folder is expected to be absent — the generator declines to publish one, since a remote
// daemon would drop it anyway.
func TestThePublishedCatalogOffersEverySignedEntry(t *testing.T) {
	cat := fetch(t)
	got := make([]string, 0, len(cat.Items))
	for _, it := range cat.Items {
		got = append(got, it.ID)
	}
	if diff := missing(signedEntries(t), got); len(diff) > 0 {
		t.Errorf("signed entries the daemon does not offer: %v\n"+
			"they were dropped by library.parse — regenerate with `go generate ./catalog/`", diff)
	}
}

// signedEntries are the source folders that carry a signature, and may therefore be published.
func signedEntries(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, name := range dirNames(t, src) {
		if _, err := os.Stat(filepath.Join(src, name, "extension.sig")); err == nil {
			out = append(out, name)
		}
	}
	return out
}

// TestTheDropDetectorCanSeeADrop is the counter-check for the test above. A green "nothing was
// dropped" is only worth something if a drop would actually turn it red — so tamper with one digest
// and prove the entry disappears from what the daemon offers.
func TestTheDropDetectorCanSeeADrop(t *testing.T) {
	data, err := os.ReadFile(published)
	if err != nil {
		t.Fatal(err)
	}
	var cat library.Catalog
	if err := json.Unmarshal(data, &cat); err != nil {
		t.Fatal(err)
	}
	if len(cat.Items) == 0 {
		t.Fatal("nothing published to tamper with — this check is vacuous until the tree is signed")
	}
	victim := cat.Items[0].ID
	cat.Items[0].SHA256 = strings.Repeat("0", 64)
	tampered, err := json.Marshal(cat)
	if err != nil {
		t.Fatal(err)
	}

	got := serve(t, tampered)
	for _, s := range got.Items {
		if s.ID == victim {
			t.Fatalf("entry %q survived a wrong digest; this test can no longer detect a dropped entry", victim)
		}
	}
}

// TestEveryEntryInstalls rehearses the real install of every offered entry into a scratch directory.
// extension.Install is what the daemon calls, so a payload that could not land on disk fails here,
// and each payload is then read back by the loader that will read it in a workspace.
func TestEveryEntryInstalls(t *testing.T) {
	cat := fetch(t)
	if len(cat.Items) == 0 {
		t.Fatal("nothing published — the install rehearsal is vacuous until the tree is signed")
	}
	dir := t.TempDir()
	for _, it := range cat.Items {
		// One shared directory on purpose: Install refuses a name that already exists, so two entries
		// resolving to one folder fail here rather than shadowing each other after install.
		err := extension.Install(dir, extension.Package{
			Name:           it.ID,
			Manifest:       it.Manifest,
			Skill:          it.Skill,
			PluginManifest: it.PluginManifest,
			PluginScript:   it.PluginScript,
			MCP:            it.MCP,
		})
		if err != nil {
			t.Errorf("entry %q: %v", it.ID, err)
			continue
		}
		if it.Carries(extension.PayloadSkill) {
			sk, err := skill.Parse(it.Skill, it.ID)
			if err != nil {
				t.Errorf("entry %q: its skill would be skipped: %v", it.ID, err)
			} else if sk.Description == "" {
				t.Errorf("entry %q: its skill has no description", it.ID)
			}
		}
		if it.Carries(extension.PayloadPlugin) {
			loaded, err := plugin.Load(filepath.Join(dir, it.ID))
			if err != nil {
				t.Errorf("entry %q: the plugin it installed will not load: %v", it.ID, err)
			} else if len(loaded.Manifest.Tools) == 0 {
				t.Errorf("entry %q: its plugin exposes no tools", it.ID)
			}
		}
		if it.Carries(extension.PayloadMCP) {
			if _, err := mcp.Read(dir, it.ID); err != nil {
				t.Errorf("entry %q: the server it installed will not load: %v", it.ID, err)
			}
		}
	}
}

// TestEveryEntryIsSigned is the counter-check to the rehearsal above: an unsigned or tampered entry is
// dropped by library.parse, so a green rehearsal over an EMPTY list would prove nothing.
//
// It FAILS rather than logs. A tree where nothing is signed publishes an empty shelf to every daemon
// that has not configured its own catalog — which is exactly the state a green test suite must not
// describe as fine. The fix is one command, and the message says it.
func TestEveryEntryIsSigned(t *testing.T) {
	var want []string
	for _, name := range dirNames(t, src) {
		if !slices.Contains(awaitingSignature, name) {
			want = append(want, name)
		}
	}
	if len(want) == 0 {
		t.Skip("no entries in the source tree")
	}
	cat := fetch(t)
	got := make([]string, 0, len(cat.Items))
	for _, it := range cat.Items {
		got = append(got, it.ID)
	}
	for _, name := range awaitingSignature {
		if _, err := os.Stat(filepath.Join(src, name, "extension.sig")); err == nil {
			t.Errorf("entry %q is signed: take it off awaitingSignature", name)
		}
	}
	if diff := missing(want, got); len(diff) > 0 {
		t.Errorf("entries the catalog does not offer: %v\n"+
			"they are unsigned, or signed against a key this build does not trust — sign them with\n"+
			"    (cd catalog && go run sign.go entryread.go -key <the project key>)\n"+
			"and regenerate with `go generate ./catalog/`. Publishing an unsigned entry would put it on\n"+
			"a shelf every remote daemon silently drops.", diff)
	}
}

// awaitingSignature are entries authored and checked here but not yet signed with the project key,
// which only the owner holds: the generator does not publish them, and every other check runs on
// them from the source tree. An entry leaves the list when its extension.sig is committed.
var awaitingSignature = []string{}

// TestTheCatalogIsRegenerated catches the other half of the drift check: the committed file must be
// the one the generator would write. CI runs `go generate` and diffs, but that is a workflow step and
// this is the test somebody runs locally before pushing.
func TestTheCatalogIsRegenerated(t *testing.T) {
	data, err := os.ReadFile(published)
	if err != nil {
		t.Fatal(err)
	}
	var cat library.Catalog
	if err := json.Unmarshal(data, &cat); err != nil {
		t.Fatal(err)
	}
	for _, it := range cat.Items {
		for file, published := range map[string]string{
			"SKILL.md":    it.Skill,
			"plugin.json": it.PluginManifest,
			"plugin.js":   it.PluginScript,
			"mcp.json":    it.MCP,
		} {
			if published == "" {
				continue
			}
			body, err := os.ReadFile(filepath.Join(src, it.ID, file))
			if err != nil {
				t.Errorf("entry %q publishes a %s with no source: %v", it.ID, file, err)
				continue
			}
			if string(body) != published {
				t.Errorf("entry %q: the published %s differs from %s/%s/%s — run `go generate ./catalog/`",
					it.ID, file, src, it.ID, file)
			}
		}
	}
}

// TestTheDefaultURLIsWhereTheSiteServesIt ties the constant every daemon fetches to the place the
// docs workflow actually puts the file. The site is VitePress: it copies its public folder,
// docs/public/, into the root of what it builds, docs/.vitepress/dist/, under the base /<repo>/, and
// the workflow publishes that as the repository's GitHub Pages site, which Pages serves at
// https://<owner>.github.io/<repo>/ — so the URL is derivable from the module path, and the day
// somebody moves the folder, changes the base, renames the repository or attaches a custom domain,
// this fails instead of every unconfigured daemon quietly 404ing.
func TestTheDefaultURLIsWhereTheSiteServesIt(t *testing.T) {
	mod, err := os.ReadFile("../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	owner := match(t, "go.mod", `(?m)^module github\.com/([^/\s]+)/[^/\s]+$`, mod)
	repo := match(t, "go.mod", `(?m)^module github\.com/[^/\s]+/([^/\s]+)$`, mod)
	if want := "https://" + strings.ToLower(owner) + ".github.io/" + repo + "/catalog.json"; library.DefaultURL != want {
		t.Errorf("library.DefaultURL = %q, but Pages serves the catalog at %q", library.DefaultURL, want)
	}

	wf, err := os.ReadFile("../.github/workflows/docs.yml")
	if err != nil {
		t.Fatal(err)
	}
	const site, public = "docs/.vitepress/dist", "docs/public"
	if dir := match(t, "docs.yml", `(?m)^\s*path:\s*(\S+)\s*$`, wf); dir != site {
		t.Errorf("the docs workflow publishes %s, but VitePress builds the site into %s", dir, site)
	}
	if dir := filepath.Dir(published[len("../"):]); dir != public {
		t.Errorf("the catalog is generated into %s, but VitePress copies only %s into the site's root", dir, public)
	}

	cfg, err := os.ReadFile("../docs/.vitepress/config.mts")
	if err != nil {
		t.Fatal(err)
	}
	if base := match(t, "config.mts", `(?m)^\s*base:\s*'/([^/']+)/'`, cfg); base != repo {
		t.Errorf("the site's base is /%s/, but Pages serves the repository %s at /%s/", base, repo, repo)
	}
}

// match pulls the first capture of pattern out of data, read from file.
func match(t *testing.T, file, pattern string, data []byte) string {
	t.Helper()
	m := regexp.MustCompile(pattern).FindSubmatch(data)
	if m == nil {
		t.Fatalf("%s: nothing matches %s", file, pattern)
	}
	return string(m[1])
}

// fetch serves the published file the way a daemon reads it: over HTTP, through library.Store, with
// every check the daemon applies. Nothing here parses the JSON by hand — a test with its own parser
// would prove the file is fine and say nothing about whether the daemon can use it.
func fetch(t *testing.T) *library.Catalog {
	t.Helper()
	data, err := os.ReadFile(published)
	if err != nil {
		t.Fatalf("%s: %v (run `go generate ./catalog/`)", published, err)
	}
	return serve(t, data)
}

// serve runs one catalog document through the daemon's own Store and returns what survived.
func serve(t *testing.T, data []byte) *library.Catalog {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(data)
	}))
	t.Cleanup(srv.Close)

	store := library.New(library.Source{URL: srv.URL, Client: srv.Client()}, t.TempDir(), nil)
	cat, err := store.Catalog(context.Background(), true)
	if err != nil {
		t.Fatalf("the daemon refuses the published catalog: %v", err)
	}
	return cat
}

// dirNames lists the entry directories under dir.
func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	return out
}

// missing returns the entries of want that got does not contain.
func missing(want, got []string) []string {
	have := make(map[string]bool, len(got))
	for _, g := range got {
		have[g] = true
	}
	var out []string
	for _, w := range want {
		if !have[w] {
			out = append(out, w)
		}
	}
	return out
}

// A published name is a security principal and a tool-name prefix ("<name>_<tool>" must stay inside a
// provider's 64 characters). The check belongs where a name is CHOSEN — here, at publish time —
// rather than in discovery, where a cap would silently stop reading folders that already exist.
func TestAPublishedNameFitsAToolPrefix(t *testing.T) {
	const max = 32
	for _, name := range dirNames(t, src) {
		if len(name) > max {
			t.Errorf("%q: a published name must be at most %d characters", name, max)
		}
	}
}

// TestEveryPluginsExtensionPointsValidate reads every published plugin manifest with the parser the
// catalog's build and the daemon share: its widget templates make widgets, its settings are a form,
// its profile fields exist.
func TestEveryPluginsExtensionPointsValidate(t *testing.T) {
	for _, it := range fetch(t).Items {
		if it.PluginManifest == "" {
			continue
		}
		if _, err := plugin.ParseManifest([]byte(it.PluginManifest), it.ID); err != nil {
			t.Errorf("entry %q: %v", it.ID, err)
		}
	}
}

// TestTheTemplateCheckCanSeeABrokenTemplate is the counter-check: a template naming a view that does
// not exist, a tool the plugin lacks, or a source that is not read-only, is refused by that parser,
// so the check above is not vacuous.
func TestTheTemplateCheckCanSeeABrokenTemplate(t *testing.T) {
	const base = `{"name":"fuel","version":"1","uses":[],
		"tools":[{"name":"prices","description":"d","parameters":{"type":"object"},"readOnly":%s}],
		"widgets":[{"id":"cheapest","title":"Cheapest","source":{"tool":%s},
			"refresh":{"interval":{"every":"15m"}},"map":{"price":"$.price"},"view":%s}]}`
	for name, m := range map[string][3]string{
		"valid":          {`true`, `"prices"`, `{"stat":{"value":"price"}}`},
		"unknown view":   {`true`, `"prices"`, `{"gauge":{"value":"price"}}`},
		"foreign tool":   {`true`, `"weather_forecast"`, `{"stat":{"value":"price"}}`},
		"unmapped":       {`true`, `"prices"`, `{"stat":{"value":"cost"}}`},
		"writing source": {`false`, `"prices"`, `{"stat":{"value":"price"}}`},
	} {
		manifest := base
		for _, part := range m {
			manifest = strings.Replace(manifest, "%s", part, 1)
		}
		_, err := plugin.ParseManifest([]byte(manifest), "fuel")
		if (err == nil) != (name == "valid") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

// TestEverySourcePluginManifestParses reads every plugin.json of the source tree, signed or not, with
// the parser the daemon loads it with, so a broken manifest fails before anybody signs it.
func TestEverySourcePluginManifestParses(t *testing.T) {
	for _, name := range dirNames(t, src) {
		data, err := os.ReadFile(filepath.Join(src, name, "plugin.json"))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		m, err := plugin.ParseManifest(data, name)
		if err != nil {
			t.Errorf("entry %q: %v", name, err)
			continue
		}
		if m.Name != name {
			t.Errorf("entry %q: its plugin is named %q; the folder is its identity", name, m.Name)
		}
		if _, err := plugin.Load(filepath.Join(src, name)); err != nil {
			t.Errorf("entry %q: %v", name, err)
		}
	}
}

// TestEverySourceTemplateDeclaresWhatItNeeds holds the catalog's templates to ADR-40: each says where
// it may stand and when it runs, in so many words (no default stands in for a publisher's choice), and
// each has a definition, the one request its install review shows and accepts.
func TestEverySourceTemplateDeclaresWhatItNeeds(t *testing.T) {
	for _, name := range dirNames(t, src) {
		data, err := os.ReadFile(filepath.Join(src, name, "plugin.json"))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		var raw struct {
			Widgets []map[string]json.RawMessage `json:"widgets"`
		}
		if err := json.Unmarshal(data, &raw); err != nil {
			t.Fatal(err)
		}
		for i, w := range raw.Widgets {
			for _, key := range []string{"places", "runs"} {
				if _, ok := w[key]; !ok {
					t.Errorf("entry %q: template %d declares no %s", name, i, key)
				}
			}
		}
		m, err := plugin.ParseManifest(data, name)
		if err != nil {
			continue // TestEverySourcePluginManifestParses names it
		}
		defs, err := m.Definitions()
		if err != nil || len(defs) != len(m.Widgets) {
			t.Errorf("entry %q: definitions %d of %d: %v", name, len(defs), len(m.Widgets), err)
		}
	}
}

// shelf is the shelf half of an entry.json, as the generator reads it (entryread.go).
type shelf struct {
	Title     string `json:"title"`
	Category  string `json:"category"`
	Featured  bool   `json:"featured"`
	Pitch     string `json:"pitch"`
	Publisher string `json:"publisher"`
	Example   string `json:"example"`
}

// readShelf reads one source entry's shelf.
func readShelf(t *testing.T, name string) shelf {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(src, name, "entry.json"))
	if err != nil {
		t.Fatal(err)
	}
	var s shelf
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatalf("%s/entry.json: %v", name, err)
	}
	return s
}

// TestEveryEntryStandsOnAShelf holds every source entry, signed or not, to what the Library shows of
// it: a shelf of library.Categories, who made it, something a person would ask it, and a pitch on
// every featured one that fits a card's line. The generator refuses the same (checkShelf); this is the
// check that runs without generating.
func TestEveryEntryStandsOnAShelf(t *testing.T) {
	featured := 0
	for _, name := range dirNames(t, src) {
		s := readShelf(t, name)
		if !library.KnownCategory(s.Category) {
			t.Errorf("entry %q: category %q is not one of library.Categories", name, s.Category)
		}
		if strings.TrimSpace(s.Publisher) == "" {
			t.Errorf("entry %q: no publisher", name)
		}
		if strings.TrimSpace(s.Example) == "" {
			t.Errorf("entry %q: no example of what to ask it", name)
		}
		if s.Featured {
			featured++
			if strings.TrimSpace(s.Pitch) == "" {
				t.Errorf("entry %q is featured without a pitch", name)
			}
		}
		if n := len([]rune(s.Pitch)); n > 90 {
			t.Errorf("entry %q: the pitch is %d characters, a card shows 90", name, n)
		}
	}
	// The shelf at the top is a choice, not a second list: two or three things worth a first look.
	if featured < 2 || featured > 3 {
		t.Errorf("%d entries are featured; the Featured shelf holds two or three", featured)
	}
}

// TestThePublishedShelfIsTheSources: what the daemon offers stands on the shelf its source names,
// featured as it says; its pitch, publisher and example are the source's, or left out where the
// signature was made before it had them (library.verifyItemSignature), never something else.
func TestThePublishedShelfIsTheSources(t *testing.T) {
	for _, it := range fetch(t).Items {
		s := readShelf(t, it.ID)
		if it.Category != s.Category || it.Featured != s.Featured {
			t.Errorf("entry %q stands on %q (featured %v), its source on %q (featured %v): run `go generate ./catalog/`",
				it.ID, it.Category, it.Featured, s.Category, s.Featured)
		}
		for field, pair := range map[string][2]string{
			"pitch": {it.Pitch, s.Pitch}, "publisher": {it.Publisher, s.Publisher}, "example": {it.Example, s.Example},
		} {
			if pair[0] != "" && pair[0] != pair[1] {
				t.Errorf("entry %q: the published %s %q is not its source's %q", it.ID, field, pair[0], pair[1])
			}
		}
	}
}

// TestEveryTemplateHasAPreview holds every widget template of the source tree to the Library's card:
// it brings a demo answer, and that answer, through the template's own mapping and view, draws its
// widget (widget.Template.Preview), so what the shop shows is what the widget will show.
func TestEveryTemplateHasAPreview(t *testing.T) {
	for _, name := range dirNames(t, src) {
		data, err := os.ReadFile(filepath.Join(src, name, "plugin.json"))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		m, err := plugin.ParseManifest(data, name)
		if err != nil {
			continue // TestEverySourcePluginManifestParses names it
		}
		for _, tpl := range m.Widgets {
			p, err := m.Preview(tpl, time.Now(), time.UTC)
			switch {
			case err != nil:
				t.Errorf("entry %q: template %q: %v", name, tpl.ID, err)
			case p == nil:
				t.Errorf("entry %q: template %q brings no demo answer to draw its preview from", name, tpl.ID)
			case p.View == "" || p.Model == nil:
				t.Errorf("entry %q: template %q draws nothing: %+v", name, tpl.ID, p)
			}
		}
	}
}

// TestThePreviewCheckCanSeeABrokenDemo is the counter-check: a demo that gives nothing for a value
// the view reads, or is not JSON, is refused by the parser the build and the daemon share.
func TestThePreviewCheckCanSeeABrokenDemo(t *testing.T) {
	const base = `{"name":"fuel","version":"1","uses":[],
		"tools":[{"name":"prices","description":"d","parameters":{"type":"object"},"readOnly":true}],
		"widgets":[{"id":"cheapest","title":"Cheapest","source":{"tool":"prices"},"places":["pinned"],"runs":"background",
			"refresh":{"interval":{"every":"15m"}},"map":{"price":"$.price"},"view":{"stat":{"value":"price"}},
			"demo":%s}]}`
	for name, demo := range map[string]string{
		"valid":         `{"price":1.699}`,
		"a value short": `{"cost":1.699}`,
		"not an answer": `"just text"`,
	} {
		_, err := plugin.ParseManifest([]byte(strings.Replace(base, "%s", demo, 1)), "fuel")
		if (err == nil) != (name == "valid") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

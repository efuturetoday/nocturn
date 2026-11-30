package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// layer is one stated rule of the import graph: what the packages matched by from may not import.
// Test imports count: a test that needs a forbidden package is a sign the package needs it too.
type layer struct {
	name string
	// from matches the importing package, by its short path.
	from func(p *pkg) bool
	// forbidden matches an import, by its full path, that from may not have.
	forbidden func(imp string) bool
	// why is the rule's source, printed with a violation.
	why string
	// planted is an import the rule must refuse, so a matcher that refuses nothing fails.
	planted string
}

func is(paths ...string) func(*pkg) bool {
	return func(p *pkg) bool { return slices.Contains(paths, short(p.ImportPath)) }
}

// under matches a package path or anything below it, by the short path.
func under(path, prefix string) bool { return path == prefix || strings.HasPrefix(path, prefix+"/") }

func ourImport(match func(short string) bool) func(string) bool {
	return func(imp string) bool {
		return (imp == root || strings.HasPrefix(imp, root+"/")) && match(short(imp))
	}
}

// std reports whether an import path is the standard library's: its first element has no dot.
func std(imp string) bool {
	first, _, _ := strings.Cut(imp, "/")
	return !strings.Contains(first, ".")
}

var layers = []layer{
	{
		name:      "agentkit imports nothing of nocturn",
		from:      func(p *pkg) bool { return under(short(p.ImportPath), "agentkit") },
		forbidden: ourImport(func(s string) bool { return !under(s, "agentkit") }),
		why:       "ADR-11: agentkit is destined for its own repository; nothing nocturn-specific may leak in",
		planted:   root + "/internal/permtree",
	},
	{
		name: "the agentkit core is policy-blind and has no dependencies",
		from: func(p *pkg) bool { return p.Module != nil && p.Module.Path == root+"/agentkit" },
		forbidden: func(imp string) bool {
			if std(imp) {
				return false
			}
			// Its own packages only: no sibling module (gate, runtime, openai, gemini), no third party.
			return !(imp == root+"/agentkit" || strings.HasPrefix(imp, root+"/agentkit/") &&
				!slices.ContainsFunc(agentkitSiblings, func(m string) bool { return under(short(imp), m) }))
		},
		why:     "ADR-11: zero dependencies in the core, and gating is a wrapper on it, never inside it",
		planted: root + "/agentkit/gate",
	},
	{
		name: "the workspace does not know its surfaces",
		from: is("internal/workspace"),
		forbidden: ourImport(func(s string) bool {
			return under(s, "internal/view") || under(s, "internal/serve") || under(s, "internal/tui")
		}),
		why:     "ADR-26: view reads through roles the workspace plays without importing it; ADR-13: serve and tui sit on the workspace",
		planted: root + "/internal/view",
	},
	{
		name:      "view does not know who shows it",
		from:      is("internal/view"),
		forbidden: ourImport(func(s string) bool { return under(s, "internal/serve") || under(s, "internal/tui") }),
		why:       "ADR-26: view is computed once; tui renders it, serve sends it",
		planted:   root + "/internal/serve",
	},
	{
		name:      "the terminal and the daemon do not know each other",
		from:      func(p *pkg) bool { return under(short(p.ImportPath), "internal/tui") },
		forbidden: ourImport(func(s string) bool { return under(s, "internal/serve") }),
		why:       "ADR-13: tui is serve's sibling; neither knows the other exists",
		planted:   root + "/internal/serve",
	},
	{
		name:      "the daemon and the terminal do not know each other",
		from:      func(p *pkg) bool { return under(short(p.ImportPath), "internal/serve") },
		forbidden: ourImport(func(s string) bool { return under(s, "internal/tui") }),
		why:       "ADR-13: tui is serve's sibling; neither knows the other exists",
		planted:   root + "/internal/tui",
	},
	{
		name:      "turnctx is a leaf",
		from:      is("internal/turnctx"),
		forbidden: func(imp string) bool { return !std(imp) },
		why:       "architecture.md: turnctx is read by wake, notify, reminders, hitl and the log handler, a leaf so none of them imports another",
		planted:   root + "/internal/fsutil",
	},
	{
		name:      "the inbox knows no kind",
		from:      is("internal/inbox"),
		forbidden: ourImport(func(s string) bool { return s != "internal/fsutil" }),
		why:       "architecture.md: a Box holds the sources registered with it and knows no kind; a source is registered by whoever composes it",
		planted:   root + "/internal/reminders",
	},
	{
		name:      "the kind register knows no kind",
		from:      is("internal/kinds"),
		forbidden: func(imp string) bool { return !std(imp) },
		why:       "ADR-22: a Kind's Spec lives beside its constant; the register is built from them in the workspace",
		planted:   root + "/internal/netgate",
	},
	{
		name:      "a form is the standard library",
		from:      is("internal/form"),
		forbidden: func(imp string) bool { return !std(imp) },
		why:       "ADR-39: the one shape of values a person fills in, read by plugins and widgets alike",
		planted:   root + "/internal/fsutil",
	},
	{
		name: "the widget engine knows no workspace, surface or extension",
		from: func(p *pkg) bool { return under(short(p.ImportPath), "internal/widget") },
		forbidden: func(imp string) bool {
			return !std(imp) && !slices.ContainsFunc([]string{"agentkit", "internal/permtree", "internal/kinds",
				"internal/fsutil", "internal/form"}, func(m string) bool { return under(short(imp), m) })
		},
		why:     "ADR-38: the engine reaches tools, items and the household through its ports (Caller, Items, Env), never a workspace",
		planted: root + "/internal/workspace",
	},
	{
		name: "the profile knows no extension and no surface",
		from: is("internal/profile"),
		forbidden: func(imp string) bool {
			return !std(imp) && !slices.ContainsFunc([]string{"agentkit", "internal/kinds", "internal/fsutil"},
				func(m string) bool { return under(short(imp), m) })
		},
		why:     "ADR-39: what an extension is handed of the profile is the workspace's decision, in the tree",
		planted: root + "/internal/plugin",
	},
	{
		name:      "webui is a file server and nothing else",
		from:      is("internal/webui"),
		forbidden: ourImport(func(string) bool { return true }),
		why:       "architecture.md: the embedded bundle and a file server",
		planted:   root + "/internal/workspace",
	},
}

// agentkitSiblings are the modules beside the agentkit core, which the core may not import.
var agentkitSiblings = []string{"agentkit/gate", "agentkit/runtime", "agentkit/openai", "agentkit/gemini", "agentkit/example"}

// allowedImports is what breaks a layer today: "<importer> -> <import>" (short paths, " (test)" when
// only its tests import it), and why.
var allowedImports = allowlist{
	"internal/serve -> internal/tui/transcript (test)": "the convergence test pins the wire encoder to the Go fold (ADR-13); the daemon itself never imports it",
}

func TestLayersRefuseWhatTheyAreAbout(t *testing.T) {
	for _, l := range layers {
		if !l.forbidden(l.planted) {
			t.Errorf("%s: lets %s through", l.name, l.planted)
		}
	}
}

func TestLayers(t *testing.T) {
	tr := load(t)
	assertCorpus(t, tr)
	used := map[string]bool{}
	for _, l := range layers {
		matched := 0
		for _, p := range tr.pkgs {
			if !l.from(p) {
				continue
			}
			matched++
			for _, imp := range importsOf(p) {
				if imp == p.ImportPath || !l.forbidden(imp) {
					continue
				}
				key := short(p.ImportPath) + " -> " + short(imp)
				if !slices.Contains(p.Imports, imp) {
					key += " (test)"
				}
				if _, ok := allowedImports[key]; ok {
					used[key] = true
					continue
				}
				t.Errorf("%s: %s imports %s\n\t%s", l.name, short(p.ImportPath), imp, l.why)
			}
		}
		if matched == 0 {
			t.Errorf("%s: matches no package; the rule looks at nothing", l.name)
		}
	}
	allowedImports.stale(t, used)
}

// importsOf is everything p imports, its tests included.
func importsOf(p *pkg) []string {
	all := slices.Concat(p.Imports, p.TestImports, p.XTestImports)
	slices.Sort(all)
	return slices.Compact(all)
}

// assertCorpus fails when the listing is missing what the rules are about: an empty sweep must not
// pass for a clean one.
func assertCorpus(t *testing.T, tr *tree) {
	t.Helper()
	for _, want := range []string{
		"agentkit", "agentkit/gate", "agentkit/runtime", "agentkit/openai", "agentkit/gemini",
		"internal/workspace", "internal/view", "internal/serve", "internal/tui", "internal/turnctx",
	} {
		if _, ok := tr.pkgs[root+"/"+want]; !ok {
			t.Fatalf("go list did not list %s", want)
		}
	}
}

// thirdParty is every module outside the standard library the tree may import, and the packages
// that may import it (short paths; a package's subpackages included). A dependency is chosen once
// and kept where it was chosen for (architecture.md, "Dependencies"); one not in this table fails.
// Tests may import what they like.
var thirdParty = map[string][]string{
	"github.com/sashabaranov/go-openai":         {"agentkit/openai"},
	"gopkg.in/yaml.v3":                          {"internal/frontmatter"},
	"github.com/petar-dambovaliev/aho-corasick": {"internal/secret"},
	"github.com/tetratelabs/wazero":             {"internal/sandbox"},
	"github.com/grindlemire/go-tui":             {"internal/tui"},
	"github.com/emersion/go-imap/v2":            {"internal/mail"},
	"github.com/emersion/go-message":            {"internal/mail"},
	"github.com/coder/websocket":                {"internal/serve", "cmd/nocturn"},
	"github.com/libp2p/zeroconf/v2":             {"internal/serve"},
	"github.com/lmittmann/tint":                 {"cmd/nocturn"},
	"github.com/joho/godotenv":                  {"cmd/nocturn"},
	"golang.org/x/crypto":                       {"internal/secret", "internal/ssh"},
	"golang.org/x/net":                          {"internal/tools"},
	"golang.org/x/oauth2":                       {"internal/mcp", "internal/push", "internal/secret/oauth", "internal/workspace"},
	// A mail's HTML part, rendered by the daemon from the Markdown the owner approved (ADR-42): no
	// dependencies of its own, and safe by default (raw HTML passes only with WithUnsafe, never set).
	"github.com/yuin/goldmark": {"internal/mail"},
}

func TestThirdPartyStaysWhereItWasChosen(t *testing.T) {
	tr := load(t)
	for _, p := range tr.pkgs {
		for _, imp := range p.Imports {
			if std(imp) || imp == root || strings.HasPrefix(imp, root+"/") {
				continue
			}
			mod, ok := moduleOf(imp)
			if !ok {
				t.Errorf("%s imports %s, a dependency nobody chose: add it to thirdParty and to architecture.md's Dependencies", short(p.ImportPath), imp)
				continue
			}
			if !slices.ContainsFunc(thirdParty[mod], func(a string) bool { return under(short(p.ImportPath), a) }) {
				t.Errorf("%s imports %s, which is kept to %v", short(p.ImportPath), imp, thirdParty[mod])
			}
		}
	}
}

func moduleOf(imp string) (string, bool) {
	for mod := range thirdParty {
		if imp == mod || strings.HasPrefix(imp, mod+"/") {
			return mod, true
		}
	}
	return "", false
}

// TestNoInit: a list registers what it holds where it is built, never from an init() in the package
// that is listed. Self-registration hides the list (ADR-22).
func TestNoInit(t *testing.T) {
	tr := load(t)
	fset := token.NewFileSet()
	for _, p := range tr.pkgs {
		for _, name := range p.GoFiles {
			path := filepath.Join(p.Dir, name)
			f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range f.Decls {
				if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name == "init" {
					t.Errorf("%s/%s: func init() registers behind the list's back; register where the list is built", short(p.ImportPath), name)
				}
			}
		}
	}
}

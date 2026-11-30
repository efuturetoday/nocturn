package plugin_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/plugin"
)

const fetchParams = `{"type":"object","properties":{"url":{"type":"string"},"note":{"type":"string"}},"required":["url"]}`

// fetchPlugin is a plugin whose fetch tool names its target in /url, and whose guest echoes what it
// was handed.
func fetchPlugin(t *testing.T) *plugin.Plugin {
	t.Helper()
	src := `globalThis.plugin = { tools: { fetch: function (args) { return JSON.stringify(args); } } };`
	return plugin.New(jsPlugin("web", nil, src, plugin.ToolDecl{
		Name: "fetch", Parameters: []byte(fetchParams),
		Target: extension.Target{Type: permtree.Host, Args: []string{"/url"}},
	}), toolset(t))
}

// A mapped tool's targets are decided host-side before the guest runs: a denied host never reaches it,
// and an allowed one is checked under the tool's own name with the host read out of the URL.
func TestPlugin_MappedToolChecksItsTargetsBeforeTheGuestRuns(t *testing.T) {
	tl := findTool(t, fetchPlugin(t), "web_fetch")
	var asked []gate.Action
	policy := gate.PolicyFunc(func(_ context.Context, a gate.Action) gate.Ruling {
		asked = append(asked, a)
		if a.Target == "ok.example" {
			return gate.Allowed()
		}
		return gate.Denied()
	})
	ctx := gate.With(context.Background(), policy, gate.NewMemGrants(), nil)

	out, err := tl.Call(ctx, `{"url": "https://OK.example/a", "note": "x"}`)
	if err != nil || !strings.Contains(out, `"url":"https://OK.example/a"`) {
		t.Fatalf("an allowed host: %q, %v", out, err)
	}
	if want := (gate.Action{Tool: "web_fetch", Kind: "web_fetch", Target: "ok.example"}); len(asked) != 1 || asked[0] != want {
		t.Fatalf("checked %v, want [%v]", asked, want)
	}
	if out, err := tl.Call(ctx, `{"url": "https://evil.example/"}`); !errors.Is(err, gate.ErrDenied) {
		t.Fatalf("a denied host ran the guest: %q, %v", out, err)
	}
	if out, err := tl.Call(gate.Open(context.Background()), `{"note": "no url"}`); !errors.Is(err, extension.ErrNoTarget) {
		t.Fatalf("a call without its target ran, even ungated: %q, %v", out, err)
	}
}

// A mapping must be one that can be applied, and it sits on the tool, never beside the tools.
func TestManifest_Validate_Targets(t *testing.T) {
	m := validManifest()
	m.Tools[0].Target = extension.Target{Type: permtree.Address, Args: []string{"/to"}}
	if err := m.Validate(); err != nil {
		t.Fatalf("a valid mapping rejected: %v", err)
	}
	m.Tools[0].Target = extension.Target{Args: []string{"/to"}}
	if err := m.Validate(); err == nil {
		t.Fatal("a mapping without a type was accepted")
	}
	m = validManifest()
	m.Targets = map[string]extension.Target{"t": {Type: permtree.Address, Args: []string{"/to"}}}
	if err := m.Validate(); err == nil {
		t.Fatal("a map of targets beside the tools was accepted")
	}
}

// A tool without a mapping gets a proposal from its schema; a mapped one does not, and nothing is
// applied either way.
func TestPlugin_Proposals(t *testing.T) {
	p := plugin.New(jsPlugin("mail", nil, "", plugin.ToolDecl{
		Name: "send", Parameters: []byte(`{"type":"object","properties":{"to":{"type":"string"},"body":{"type":"string"}}}`),
	}, plugin.ToolDecl{
		Name: "fetch", Parameters: []byte(fetchParams),
		Target: extension.Target{Type: permtree.Host, Args: []string{"/url"}},
	}), toolset(t))
	got := p.Proposals()
	if len(got) != 1 || got["send"].Type != permtree.Address || got["send"].Args[0] != "/to" {
		t.Fatalf("proposals = %+v, want send: address /to", got)
	}
	if p.Target("send").Mapped() || p.Target("fetch").Type != permtree.Host {
		t.Fatalf("mappings = %+v, %+v", p.Target("send"), p.Target("fetch"))
	}
}

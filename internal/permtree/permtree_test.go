package permtree_test

import (
	"slices"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/internal/kinds"
	"github.com/efuturetoday/nocturn/internal/mail"
	"github.com/efuturetoday/nocturn/internal/netgate"
	"github.com/efuturetoday/nocturn/internal/permtree"
)

var t0 = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

// The kinds of today, as the wiring would pass them.
var (
	fileSpec   = kinds.Spec{Kind: "file", Attended: kinds.Ask, Unattended: kinds.Ask, Voice: true}
	memorySpec = kinds.Spec{Kind: "memory", Attended: kinds.Allow, Unattended: kinds.Ask}
)

func homelab() []permtree.Node {
	return []permtree.Node{
		{ID: "builtin/http_read", Target: permtree.Host},
		{ID: "builtin/http_write", Target: permtree.Host},
		{ID: "builtin/mail_send", Target: permtree.Address},
		{ID: "builtin/file_write", Target: permtree.Path},
		{ID: "builtin/memory_write", Target: permtree.Path},
		{ID: "builtin/time_now"},
		{ID: "mcp/portainer/list_stacks"},
		{ID: "mcp/portainer/deploy_stack"},
		{ID: "mcp/portainer/stats"},
		{ID: "mcp/portainer/new_tool"},
		{ID: "mcp/proxmox/delete_vm"},
		{ID: "plugin/weather/forecast"},
		{ID: "plugin/weather/hourly"},
		{ID: "plugin/weather/radar"},
		{ID: "secret/portainer-api", From: "bitwarden:1", Destinations: []string{"portainer.home.example"}},
		{ID: "secret/unplaced", From: "bitwarden:2"},
	}
}

func homelabDefaults() permtree.Table {
	return permtree.Table{
		permtree.FromSpec("builtin/http_read", "", netgate.Spec),
		permtree.FromSpec("builtin/mail_send", "", mail.SendSpec),
		permtree.FromSpec("builtin/file_write", "", fileSpec),
		permtree.FromSpec("builtin/memory_write", "*", memorySpec),
		{Node: "builtin/time_now", Chat: permtree.Allow, Agent: permtree.Allow, Voice: permtree.Allow},
		{Node: "mcp/portainer/stats", Chat: permtree.Allow}, // a read-only hint
		{Node: "mcp/proxmox/delete_vm", Chat: permtree.Ask, Locked: true},
		{Node: "plugin/weather/hourly", Chat: permtree.Allow},
		{Node: "plugin/weather/radar", Chat: permtree.Off},
		{Node: "secret", Chat: permtree.Ask},
	}
}

func homelabRules() []permtree.Rule {
	owner := func(node, target string, h permtree.Holder, c permtree.Cell) permtree.Rule {
		return permtree.Rule{Node: node, Target: target, Holder: h, Cell: c, Source: permtree.SourceOwner}
	}
	return []permtree.Rule{
		owner("builtin/http_read", "*.home.example", permtree.Chat, permtree.Allow),
		owner("builtin/http_read", "*.home.example", permtree.Agent("backup"), permtree.Allow),
		owner("builtin/http_read", "github.com", permtree.Chat, permtree.Allow),
		owner("builtin/http_read", "fw.home.example", permtree.Chat, permtree.Off),
		{Node: "builtin/http_read", Target: "fw.home.example", Holder: permtree.InChat("c1"), Cell: permtree.Allow, Until: t0.Add(time.Hour), Source: permtree.AnsweredIn("c1")},
		owner("builtin/mail_send", "me@home.example", permtree.Chat, permtree.Allow),
		owner("builtin/mail_send", "me@home.example", permtree.Agent("backup"), permtree.Allow),
		{Node: "builtin/file_write", Target: "notes/*", Holder: permtree.InChat("c1"), Cell: permtree.Allow, Until: t0.Add(time.Hour), Source: permtree.AnsweredIn("c1")},
		owner("builtin/http_write", "", permtree.Agent("backup"), permtree.Allow),
		owner("mcp", "", permtree.Voice, permtree.Off),
		owner("mcp/portainer", "", permtree.Chat, permtree.Allow),
		owner("mcp/portainer/list_stacks", "", permtree.Chat, permtree.Allow),
		owner("mcp/portainer/list_stacks", "", permtree.Remote("claude"), permtree.Allow),
		{Node: "mcp/proxmox/delete_vm", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.AnsweredIn("c9")},
		owner("plugin/weather", "", permtree.Chat, permtree.Ask),
		owner("plugin/weather/forecast", "", permtree.Chat, permtree.Allow),
		owner("plugin/weather/forecast", "", permtree.Voice, permtree.Allow),
		owner("secret/portainer-api", "", permtree.Agent("backup"), permtree.Allow),
	}
}

func mustTree(t *testing.T, nodes []permtree.Node, rules []permtree.Rule, d permtree.Defaults) *permtree.Tree {
	t.Helper()
	tree, err := permtree.New(nodes, rules, d)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return tree
}

func TestDecide(t *testing.T) {
	tree := mustTree(t, homelab(), homelabRules(), homelabDefaults())
	tests := []struct {
		name    string
		holder  permtree.Holder
		node    string
		targets []string
		at      time.Time
		want    permtree.Cell
	}{
		{"a pattern allows", permtree.Chat, "builtin/http_read", []string{"docs.home.example"}, t0, permtree.Allow},
		{"the most restrictive matching pattern wins", permtree.Chat, "builtin/http_read", []string{"fw.home.example"}, t0, permtree.Off},
		{"an unlisted target takes the node's default", permtree.Chat, "builtin/http_read", []string{"immich.app"}, t0, permtree.Ask},
		{"every target must pass", permtree.Chat, "builtin/http_read", []string{"github.com", "immich.app"}, t0, permtree.Ask},
		{"all targets pass", permtree.Chat, "builtin/http_read", []string{"github.com", "docs.home.example"}, t0, permtree.Allow},
		{"a chat's column sees chat's rules", permtree.InChat("c1"), "builtin/http_read", []string{"github.com"}, t0, permtree.Allow},
		{"chat's Off beats a chat's tick", permtree.InChat("c1"), "builtin/http_read", []string{"fw.home.example"}, t0, permtree.Off},
		{"a remote device is off by default", permtree.Remote("claude"), "builtin/http_read", []string{"github.com"}, t0, permtree.Off},
		{"a node's default Allow is Ask for its targets", permtree.Voice, "builtin/http_read", []string{"github.com"}, t0, permtree.Ask},
		{"another holder's pattern does not count", permtree.Agent("backup"), "builtin/http_read", []string{"github.com"}, t0, permtree.Off},
		{"an agent's own pattern", permtree.Agent("backup"), "builtin/http_read", []string{"nas.home.example"}, t0, permtree.Allow},

		{"a listed address", permtree.Chat, "builtin/mail_send", []string{"me@home.example"}, t0, permtree.Allow},
		{"addresses fold case", permtree.Chat, "builtin/mail_send", []string{"ME@home.example"}, t0, permtree.Allow},
		{"a cc to an unlisted address asks for the whole call", permtree.Chat, "builtin/mail_send", []string{"me@home.example", "someone@else.example"}, t0, permtree.Ask},
		{"an agent's unlisted address is off: it has only what was accepted", permtree.Agent("backup"), "builtin/mail_send", []string{"someone@else.example"}, t0, permtree.Off},
		{"voice may not send", permtree.Voice, "builtin/mail_send", []string{"me@home.example"}, t0, permtree.Off},

		{"a new tool under an allowed server asks", permtree.Chat, "mcp/portainer/new_tool", nil, t0, permtree.Ask},
		{"a tool set to allow", permtree.Chat, "mcp/portainer/list_stacks", nil, t0, permtree.Allow},
		{"a stored Allow above leaves the default to decide", permtree.Chat, "mcp/portainer/stats", nil, t0, permtree.Allow},
		{"a remote device has what was exposed", permtree.Remote("claude"), "mcp/portainer/list_stacks", nil, t0, permtree.Allow},
		{"and nothing else", permtree.Remote("claude"), "mcp/portainer/deploy_stack", nil, t0, permtree.Off},
		{"off is inherited", permtree.Voice, "mcp/portainer/list_stacks", nil, t0, permtree.Off},
		{"an owner's Ask above beats a default Allow", permtree.Chat, "plugin/weather/hourly", nil, t0, permtree.Ask},
		{"a default Off beats an inherited Ask", permtree.Chat, "plugin/weather/radar", nil, t0, permtree.Off},
		{"a rule at the place beats the Ask above", permtree.Chat, "plugin/weather/forecast", nil, t0, permtree.Allow},
		{"a voice allow where it was set", permtree.Voice, "plugin/weather/forecast", nil, t0, permtree.Allow},

		{"a tick allows its chat", permtree.InChat("c1"), "builtin/file_write", []string{"notes/todo.md"}, t0, permtree.Allow},
		{"a tick is not chat's", permtree.Chat, "builtin/file_write", []string{"notes/todo.md"}, t0, permtree.Ask},
		{"a tick is not another chat's", permtree.InChat("c2"), "builtin/file_write", []string{"notes/todo.md"}, t0, permtree.Ask},
		{"a tick expires", permtree.InChat("c1"), "builtin/file_write", []string{"notes/todo.md"}, t0.Add(time.Hour), permtree.Ask},
		{"a tick covers only its pattern", permtree.InChat("c1"), "builtin/file_write", []string{"notes/2026/todo.md"}, t0, permtree.Ask},

		{"a default for every target", permtree.Chat, "builtin/memory_write", []string{"notes/x.md"}, t0, permtree.Allow},
		{"an agent gets no Kind's default", permtree.Agent("backup"), "builtin/memory_write", []string{"notes/x.md"}, t0, permtree.Off},
		{"a tool without targets", permtree.Chat, "builtin/time_now", nil, t0, permtree.Allow},
		{"targets to a tool without a mapping", permtree.Chat, "builtin/time_now", []string{"x"}, t0, permtree.Off},
		{"a mapped tool without targets gets its node's cell", permtree.Chat, "builtin/http_read", nil, t0, permtree.Ask},
		{"which is not its patterns'", permtree.Chat, "builtin/memory_write", nil, t0, permtree.Off},
		{"and whose Allow counts as Ask", permtree.Agent("backup"), "builtin/http_write", nil, t0, permtree.Ask},
		{"a node's Allow covers no target", permtree.Agent("backup"), "builtin/http_write", []string{"github.com"}, t0, permtree.Ask},
		{"an empty target", permtree.Chat, "builtin/http_read", []string{""}, t0, permtree.Off},
		{"nothing anywhere", permtree.Chat, "builtin/http_write", []string{"github.com"}, t0, permtree.Off},

		{"a lock silences an answer's Allow", permtree.Chat, "mcp/proxmox/delete_vm", nil, t0, permtree.Ask},

		{"a secret to its destination", permtree.Agent("backup"), "secret/portainer-api", []string{"portainer.home.example"}, t0, permtree.Allow},
		{"a secret's destination folds case", permtree.Agent("backup"), "secret/portainer-api", []string{"Portainer.home.example"}, t0, permtree.Allow},
		{"a secret anywhere else", permtree.Agent("backup"), "secret/portainer-api", []string{"evil.example"}, t0, permtree.Off},
		{"a secret to its destination and elsewhere", permtree.Agent("backup"), "secret/portainer-api", []string{"portainer.home.example", "evil.example"}, t0, permtree.Off},
		{"a secret to nowhere", permtree.Agent("backup"), "secret/portainer-api", nil, t0, permtree.Off},
		{"a secret's group default", permtree.Chat, "secret/portainer-api", []string{"portainer.home.example"}, t0, permtree.Ask},
		{"a secret for voice", permtree.Voice, "secret/portainer-api", []string{"portainer.home.example"}, t0, permtree.Off},
		{"a secret without destinations", permtree.Chat, "secret/unplaced", []string{"portainer.home.example"}, t0, permtree.Off},

		{"an unknown node", permtree.Chat, "builtin/exec", nil, t0, permtree.Off},
		{"a group is not callable", permtree.Chat, "mcp/portainer", nil, t0, permtree.Off},
		{"an unknown holder", permtree.Holder("bob"), "builtin/time_now", nil, t0, permtree.Off},
		{"a holder without a name", permtree.Agent(""), "builtin/time_now", nil, t0, permtree.Off},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tree.Decide(tt.holder, tt.node, tt.targets, tt.at); got != tt.want {
				t.Errorf("Decide(%s, %s, %q) = %s, want %s", tt.holder, tt.node, tt.targets, got, tt.want)
			}
		})
	}
}

func TestLockLeavesTheOwnersAllow(t *testing.T) {
	nodes := []permtree.Node{{ID: "mcp/proxmox/delete_vm"}, {ID: "mcp/proxmox/start_vm"}}
	rules := []permtree.Rule{
		{Node: "mcp/proxmox", Holder: permtree.Chat, Cell: permtree.Ask, Locked: true, Source: permtree.SourceOwner},
		{Node: "mcp/proxmox/start_vm", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.SourceOwner},
		{Node: "mcp/proxmox/delete_vm", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.AnsweredIn("c1")},
	}
	tree := mustTree(t, nodes, rules, nil)
	if got := tree.Decide(permtree.Chat, "mcp/proxmox/start_vm", nil, t0); got != permtree.Allow {
		t.Errorf("owner's Allow under a lock = %s, want allow", got)
	}
	if got := tree.Decide(permtree.Chat, "mcp/proxmox/delete_vm", nil, t0); got != permtree.Ask {
		t.Errorf("answer's Allow under a group lock = %s, want ask", got)
	}
}

func TestOffered(t *testing.T) {
	tree := mustTree(t, homelab(), homelabRules(), homelabDefaults())
	tests := []struct {
		holder permtree.Holder
		at     time.Time
		want   []string
	}{
		{permtree.Remote("claude"), t0, []string{"mcp/portainer/list_stacks"}},
		{permtree.Voice, t0, []string{"builtin/file_write", "builtin/http_read", "builtin/time_now", "plugin/weather/forecast"}},
		// Only what was accepted for it: no Kind's default reaches an agent.
		{permtree.Agent("backup"), t0, []string{
			"builtin/http_read", "builtin/http_write", "builtin/mail_send", "builtin/time_now", "secret/portainer-api",
		}},
		{permtree.Chat, t0, []string{
			"builtin/file_write", "builtin/http_read", "builtin/mail_send", "builtin/memory_write",
			"builtin/time_now", "mcp/portainer/deploy_stack", "mcp/portainer/list_stacks",
			"mcp/portainer/new_tool", "mcp/portainer/stats", "mcp/proxmox/delete_vm",
			"plugin/weather/forecast", "plugin/weather/hourly", "secret/portainer-api",
		}},
		{permtree.Holder("bob"), t0, nil},
	}
	for _, tt := range tests {
		t.Run(string(tt.holder), func(t *testing.T) {
			var got []string
			for _, n := range tree.Offered(tt.holder, tt.at) {
				got = append(got, n.ID)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("Offered(%s) =\n %q\nwant\n %q", tt.holder, got, tt.want)
			}
		})
	}
}

func TestOfferedByPatternAndTick(t *testing.T) {
	nodes := []permtree.Node{{ID: "builtin/http_read", Target: permtree.Host}, {ID: "builtin/http_write", Target: permtree.Host}}
	rules := []permtree.Rule{
		{Node: "builtin/http_read", Holder: permtree.Agent("scout"), Cell: permtree.Off, Source: permtree.SourceOwner},
		{Node: "builtin/http_read", Target: "*.home.example", Holder: permtree.Agent("scout"), Cell: permtree.Allow, Source: permtree.SourceOwner},
		{Node: "builtin/http_write", Target: "api.example.com", Holder: permtree.InChat("c1"), Cell: permtree.Allow, Until: t0.Add(time.Hour), Source: permtree.AnsweredIn("c1")},
	}
	tree := mustTree(t, nodes, rules, nil)
	if got := tree.Offered(permtree.Agent("scout"), t0); len(got) != 1 || got[0].ID != "builtin/http_read" {
		t.Errorf("a pattern under an Off node: offered %v, want http_read", got)
	}
	if got := tree.Decide(permtree.Agent("scout"), "builtin/http_read", []string{"github.com"}, t0); got != permtree.Off {
		t.Errorf("unlisted host under an Off node = %s, want off", got)
	}
	if got := tree.Offered(permtree.InChat("c1"), t0); len(got) != 1 || got[0].ID != "builtin/http_write" {
		t.Errorf("a live tick: offered %v, want http_write", got)
	}
	if got := tree.Offered(permtree.InChat("c1"), t0.Add(2*time.Hour)); len(got) != 0 {
		t.Errorf("an expired tick: offered %v, want nothing", got)
	}
}

func TestNewRefuses(t *testing.T) {
	tests := []struct {
		name  string
		nodes []permtree.Node
		rules []permtree.Rule
		d     permtree.Defaults
	}{
		{"a duplicate node", []permtree.Node{{ID: "builtin/a"}, {ID: "builtin/a"}}, nil, nil},
		{"a node that is a group", []permtree.Node{{ID: "mcp/x"}, {ID: "mcp/x/y"}}, nil, nil},
		{"an unknown source", []permtree.Node{{ID: "shell/exec"}}, nil, nil},
		{"a node at the root", []permtree.Node{{ID: "builtin"}}, nil, nil},
		{"an empty segment", []permtree.Node{{ID: "mcp//x"}}, nil, nil},
		{"a dot segment", []permtree.Node{{ID: "mcp/../x"}}, nil, nil},
		{"an unknown target type", []permtree.Node{{ID: "builtin/a", Target: "url"}}, nil, nil},
		{"a secret with a target type", []permtree.Node{{ID: "secret/a", Target: permtree.Host}}, nil, nil},
		{"a secret that is a group", []permtree.Node{{ID: "secret/vault"}, {ID: "secret/vault/a"}}, nil, nil},
		{"a tool with destinations", []permtree.Node{{ID: "builtin/a", Destinations: []string{"x.example"}}}, nil, nil},
		{"a pattern as destination", []permtree.Node{{ID: "secret/a", Destinations: []string{"*.home.example"}}}, nil, nil},
		{"an invalid rule", []permtree.Node{{ID: "builtin/a"}}, []permtree.Rule{{Node: "builtin/a", Holder: permtree.Chat, Cell: permtree.Allow}}, nil},
		{"a default with another source", []permtree.Node{{ID: "builtin/a"}}, nil, fakeDefaults{Source: permtree.SourceOwner}},
		{"a default for another holder", []permtree.Node{{ID: "builtin/a"}}, nil, fakeDefaults{Holder: permtree.Voice, Source: permtree.SourceDefault}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := permtree.New(tt.nodes, tt.rules, tt.d); err == nil {
				t.Error("New accepted it")
			}
		})
	}
}

// fakeDefaults gives every holder one rule on builtin/a, with the holder and source it was built
// with (the asked holder when Holder is empty).
type fakeDefaults permtree.Rule

func (f fakeDefaults) Defaults(h permtree.Holder) []permtree.Rule {
	r := permtree.Rule(f)
	r.Node, r.Cell = "builtin/a", permtree.Ask
	if r.Holder == "" {
		r.Holder = h
	}
	return []permtree.Rule{r}
}

func TestUnplaced(t *testing.T) {
	rules := []permtree.Rule{
		{Node: "mcp/gone/tool", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.SourceOwner},
		{Node: "builtin/time_now", Target: "x", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.SourceOwner},
		{Node: "builtin/time_now", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.SourceOwner},
	}
	tree := mustTree(t, []permtree.Node{{ID: "builtin/time_now"}}, rules, nil)
	got := tree.Unplaced()
	if len(got) != 2 || got[0].Node != "builtin/time_now" || got[1].Node != "mcp/gone/tool" {
		t.Errorf("Unplaced = %+v", got)
	}
	if c := tree.Decide(permtree.Chat, "builtin/time_now", nil, t0); c != permtree.Allow {
		t.Errorf("the placed rule still decides: %s", c)
	}
}

// A secret may sit in a group of secrets (nocturn's own vault, an extension's credentials): it
// decides as any secret does, and Off on the group reaches it.
func TestNestedSecret(t *testing.T) {
	nodes := []permtree.Node{{ID: "secret/vault/api", From: "vault:api", Destinations: []string{"api.example.com"}}}
	tree := mustTree(t, nodes, []permtree.Rule{
		{Node: "secret/vault/api", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.SourceOwner},
		{Node: "secret/vault", Holder: permtree.Agent("a"), Cell: permtree.Off, Source: permtree.SourceOwner},
	}, nil)
	if c := tree.Decide(permtree.Chat, "secret/vault/api", []string{"api.example.com"}, t0); c != permtree.Allow {
		t.Errorf("chat: %s", c)
	}
	if c := tree.Decide(permtree.Chat, "secret/vault/api", []string{"other.example.com"}, t0); c != permtree.Off {
		t.Errorf("chat to another host: %s", c)
	}
	if tree.Offers(permtree.Agent("a"), "secret/vault/api", t0) {
		t.Error("the group's Off does not reach the secret")
	}
}

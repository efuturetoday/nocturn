package permtree_test

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/internal/permtree"
)

func TestFileRoundTrip(t *testing.T) {
	rules := append(homelabRules(),
		permtree.Rule{Node: "mcp/proxmox", Holder: permtree.Chat, Cell: permtree.Ask, Locked: true, Source: permtree.SourceOwner},
		permtree.Rule{Node: "secret/portainer-api", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.InstalledWith("portainer")},
		permtree.Rule{Node: "builtin/http_read", Holder: permtree.Remote("claude"), Cell: permtree.Off, Source: permtree.SourceOwner},
	)
	data, err := permtree.Encode(rules)
	if err != nil {
		t.Fatal(err)
	}
	back, err := permtree.Decode(data)
	if err != nil {
		t.Fatalf("Decode: %v\n%s", err, data)
	}
	want := slices.Clone(rules)
	sortLike(want)
	if len(back) != len(want) {
		t.Fatalf("got %d rules, want %d", len(back), len(want))
	}
	for i := range want {
		if back[i].Node != want[i].Node || back[i].Target != want[i].Target || back[i].Holder != want[i].Holder ||
			back[i].Cell != want[i].Cell || !back[i].Until.Equal(want[i].Until) || back[i].Locked != want[i].Locked ||
			back[i].Source != want[i].Source {
			t.Errorf("rule %d: got %+v, want %+v", i, back[i], want[i])
		}
	}

	// The order rules come in does not change the bytes.
	reversed := slices.Clone(rules)
	slices.Reverse(reversed)
	again, err := permtree.Encode(reversed)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, again) {
		t.Error("Encode is not stable over the order of rules")
	}
}

func sortLike(rs []permtree.Rule) {
	slices.SortFunc(rs, func(a, b permtree.Rule) int {
		if c := strings.Compare(a.Node, b.Node); c != 0 {
			return c
		}
		if c := strings.Compare(a.Target, b.Target); c != 0 {
			return c
		}
		return strings.Compare(string(a.Holder), string(b.Holder))
	})
}

func TestFileFormat(t *testing.T) {
	data, err := permtree.Encode([]permtree.Rule{
		{Node: "builtin/http_read", Target: "fw.home.example", Holder: permtree.InChat("c1"), Cell: permtree.Allow, Until: t0, Source: permtree.AnsweredIn("c1")},
		{Node: "mcp/proxmox", Holder: permtree.Chat, Cell: permtree.Ask, Locked: true, Source: permtree.SourceOwner},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `{
  "version": 1,
  "rules": [
    {
      "node": "builtin/http_read",
      "target": "fw.home.example",
      "holder": "chat:c1",
      "cell": "allow",
      "until": "2026-11-29T12:00:00Z",
      "source": "answer in chat c1"
    },
    {
      "node": "mcp/proxmox",
      "holder": "chat",
      "cell": "ask",
      "locked": true,
      "source": "owner"
    }
  ]
}
`
	if string(data) != want {
		t.Errorf("Encode =\n%s\nwant\n%s", data, want)
	}
	empty, err := permtree.Encode(nil)
	if err != nil {
		t.Fatal(err)
	}
	if rs, err := permtree.Decode(empty); err != nil || rs == nil || len(rs) != 0 {
		t.Errorf("empty round trip: %v, %v", rs, err)
	}
}

func TestDecodeRefuses(t *testing.T) {
	rule := func(fields string) string {
		return `{"version": 1, "rules": [{` + fields + `}]}`
	}
	tests := []struct {
		name string
		data string
	}{
		{"no version", `{"rules": []}`},
		{"another version", `{"version": 2, "rules": []}`},
		{"an unknown field", `{"version": 1, "rules": [], "grants": []}`},
		{"an unknown rule field", rule(`"node": "builtin/a", "holder": "chat", "cell": "ask", "source": "owner", "lockd": true`)},
		{"trailing data", `{"version": 1, "rules": []} {}`},
		{"not JSON", `version 1`},
		{"an unknown cell", rule(`"node": "builtin/a", "holder": "chat", "cell": "maybe", "source": "owner"`)},
		{"an unset cell", rule(`"node": "builtin/a", "holder": "chat", "cell": "unset", "source": "owner"`)},
		{"no cell", rule(`"node": "builtin/a", "holder": "chat", "source": "owner"`)},
		{"an unknown holder", rule(`"node": "builtin/a", "holder": "bob", "cell": "ask", "source": "owner"`)},
		{"a holder without a name", rule(`"node": "builtin/a", "holder": "agent:", "cell": "ask", "source": "owner"`)},
		{"no holder", rule(`"node": "builtin/a", "cell": "ask", "source": "owner"`)},
		{"no node", rule(`"holder": "chat", "cell": "ask", "source": "owner"`)},
		{"an unknown source group", rule(`"node": "shell/a", "holder": "chat", "cell": "ask", "source": "owner"`)},
		{"no source", rule(`"node": "builtin/a", "holder": "chat", "cell": "ask"`)},
		{"an unknown source", rule(`"node": "builtin/a", "holder": "chat", "cell": "ask", "source": "magic"`)},
		{"a stored default", rule(`"node": "builtin/a", "holder": "chat", "cell": "ask", "source": "default"`)},
		{"a tick without expiry", rule(`"node": "builtin/a", "holder": "chat:c1", "cell": "allow", "source": "answer in chat c1"`)},
		{"a tick that asks", rule(`"node": "builtin/a", "holder": "chat:c1", "cell": "ask", "until": "2026-11-29T12:00:00Z", "source": "owner"`)},
		{"an expiry on chat", rule(`"node": "builtin/a", "holder": "chat", "cell": "allow", "until": "2026-11-29T12:00:00Z", "source": "owner"`)},
		{"a lock that allows", rule(`"node": "builtin/a", "holder": "chat", "cell": "allow", "locked": true, "source": "owner"`)},
		{"an answer that allowed an agent", rule(`"node": "builtin/a", "holder": "agent:backup", "cell": "allow", "source": "answer in chat c1"`)},
		{"an answer that allowed voice", rule(`"node": "builtin/a", "holder": "voice", "cell": "allow", "source": "answer in chat c1"`)},
		{"a target on a secret", rule(`"node": "secret/a", "target": "x", "holder": "chat", "cell": "ask", "source": "owner"`)},
		{"the same place twice", `{"version": 1, "rules": [
			{"node": "builtin/a", "holder": "chat", "cell": "ask", "source": "owner"},
			{"node": "builtin/a", "holder": "chat", "cell": "allow", "source": "owner"}]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if rs, err := permtree.Decode([]byte(tt.data)); err == nil {
				t.Errorf("Decode accepted %+v", rs)
			}
		})
	}
}

func TestEncodeRefuses(t *testing.T) {
	bad := [][]permtree.Rule{
		{{Node: "builtin/a", Holder: permtree.Chat, Source: permtree.SourceOwner}},
		{{Node: "builtin/a", Holder: permtree.Chat, Cell: permtree.Ask, Source: permtree.SourceDefault}},
		{{Node: "builtin/a", Holder: permtree.Agent("x"), Cell: permtree.Allow, Until: t0.Add(time.Hour), Source: permtree.SourceOwner}},
	}
	for _, rs := range bad {
		if _, err := permtree.Encode(rs); err == nil {
			t.Errorf("Encode accepted %+v", rs)
		}
	}
}

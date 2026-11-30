package permtree_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/internal/permtree"
)

func TestView(t *testing.T) {
	rules := append(homelabRules(), permtree.Rule{Node: "mcp/gone/tool", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.SourceOwner})
	tree := mustTree(t, homelab(), rules, homelabDefaults())
	v := tree.View([]permtree.Holder{permtree.Chat, permtree.Agent("backup"), permtree.Remote("claude"), permtree.Voice}, t0)

	var groups []string
	for _, g := range v.Groups {
		groups = append(groups, g.ID)
	}
	if strings.Join(groups, " ") != "builtin mcp plugin secret" {
		t.Fatalf("groups = %v", groups)
	}
	if len(v.Unplaced) != 1 || v.Unplaced[0].Node != "mcp/gone/tool" {
		t.Errorf("unplaced = %+v", v.Unplaced)
	}

	tests := []struct {
		row    []string // IDs down the tree, a pattern last for a target row
		holder int
		want   permtree.Effect
		ticks  int
	}{
		{[]string{"builtin", "builtin/http_read"}, 0, permtree.Effect{Cell: permtree.Ask, Origin: permtree.OriginDefault, Node: "builtin/http_read", Source: permtree.SourceDefault}, 0},
		{[]string{"builtin", "builtin/http_read", "*.home.example"}, 0, permtree.Effect{Cell: permtree.Allow, Origin: permtree.OriginSet, Source: permtree.SourceOwner}, 0},
		{[]string{"builtin", "builtin/http_read", "*.home.example"}, 3, permtree.Effect{Cell: permtree.Ask, Origin: permtree.OriginDefault, Node: "builtin/http_read", Source: permtree.SourceDefault}, 0},
		{[]string{"builtin", "builtin/http_read", "fw.home.example"}, 0, permtree.Effect{Cell: permtree.Off, Origin: permtree.OriginSet, Source: permtree.SourceOwner}, 1},
		{[]string{"builtin", "builtin/memory_write", "*"}, 0, permtree.Effect{Cell: permtree.Allow, Origin: permtree.OriginDefault, Node: "builtin/memory_write", Target: "*", Source: permtree.SourceDefault}, 0},
		{[]string{"builtin", "builtin/http_write"}, 0, permtree.Effect{Cell: permtree.Off, Origin: permtree.OriginNone}, 0},
		{[]string{"mcp", "mcp/portainer"}, 0, permtree.Effect{Cell: permtree.Allow, Origin: permtree.OriginSet, Source: permtree.SourceOwner}, 0},
		{[]string{"mcp", "mcp/portainer", "mcp/portainer/new_tool"}, 0, permtree.Effect{Cell: permtree.Ask, Origin: permtree.OriginInherited, Node: "mcp/portainer", Source: permtree.SourceOwner}, 0},
		{[]string{"mcp", "mcp/portainer", "mcp/portainer/list_stacks"}, 3, permtree.Effect{Cell: permtree.Off, Origin: permtree.OriginInherited, Node: "mcp", Source: permtree.SourceOwner}, 0},
		{[]string{"mcp", "mcp/portainer", "mcp/portainer/list_stacks"}, 2, permtree.Effect{Cell: permtree.Allow, Origin: permtree.OriginSet, Source: permtree.SourceOwner}, 0},
		{[]string{"secret", "secret/portainer-api"}, 1, permtree.Effect{Cell: permtree.Allow, Origin: permtree.OriginSet, Source: permtree.SourceOwner}, 0},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.row, " > "), func(t *testing.T) {
			row, ok := find(v.Groups, tt.row)
			if !ok {
				t.Fatal("no such row")
			}
			c := row.Cells[tt.holder]
			if c.Holder != v.Holders[tt.holder] {
				t.Errorf("cell holder %s, want %s", c.Holder, v.Holders[tt.holder])
			}
			if c.Effect != tt.want {
				t.Errorf("effect %+v, want %+v", c.Effect, tt.want)
			}
			if len(c.Ticks) != tt.ticks {
				t.Errorf("ticks %+v, want %d", c.Ticks, tt.ticks)
			}
		})
	}

	locked, _ := find(v.Groups, []string{"mcp", "mcp/proxmox", "mcp/proxmox/delete_vm"})
	if !locked.Locked {
		t.Error("delete_vm is not shown locked")
	}
	secret, _ := find(v.Groups, []string{"secret", "secret/portainer-api"})
	if secret.Kind != "secret" || secret.From != "bitwarden:1" || len(secret.Destinations) != 1 {
		t.Errorf("secret row = %+v", secret)
	}

	tick, _ := find(v.Groups, []string{"builtin", "builtin/file_write", "notes/*"})
	if len(tick.Cells[0].Ticks) != 1 || tick.Cells[0].Ticks[0] != (permtree.Tick{Chat: "c1", Until: t0.Add(time.Hour)}) {
		t.Errorf("tick row = %+v", tick.Cells[0])
	}
	if later := tree.View([]permtree.Holder{permtree.Chat}, t0.Add(time.Hour)); hasRow(later.Groups, []string{"builtin", "builtin/file_write", "notes/*"}) {
		t.Error("an expired tick still has a row")
	}

	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"cell":"ask","origin":"inherited","node":"mcp/portainer"`) {
		t.Errorf("the JSON does not carry an inherited cell: %s", data)
	}
}

func find(rows []permtree.ViewRow, path []string) (permtree.ViewRow, bool) {
	for _, r := range rows {
		key := r.ID
		if r.Kind == "target" {
			key = r.Pattern
		}
		if key != path[0] {
			continue
		}
		if len(path) == 1 {
			return r, true
		}
		return find(r.Children, path[1:])
	}
	return permtree.ViewRow{}, false
}

func hasRow(rows []permtree.ViewRow, path []string) bool {
	_, ok := find(rows, path)
	return ok
}

// A caged holder (an extension's own code, a widget, a watch) reaches only what its own column names,
// in either layer: elsewhere its cell is Beyond. A holder that is not caged reaches every place.
func TestView_CagedHoldersReachOnlyTheirColumn(t *testing.T) {
	nodes := []permtree.Node{
		{ID: "builtin/http_read", Target: permtree.Host},
		{ID: "builtin/notify"},
		{ID: "mcp/github/merge_pull_request"},
		{ID: "secret/portainer-api"},
	}
	ext, widget, agent := permtree.Extension("weather"), permtree.Widget("fuel"), permtree.Agent("backup")
	rules := []permtree.Rule{
		{Node: "secret/portainer-api", Holder: permtree.Extension("portainer"), Cell: permtree.Allow, Source: permtree.InstalledWith("portainer")},
		{Node: "builtin/notify", Holder: widget, Cell: permtree.Ask, Source: permtree.SourceOwner},
	}
	defaults := layer{ext: {{Node: "builtin/http_read", Target: "*", Holder: ext, Cell: permtree.Allow, Source: permtree.SourceDefault}}}
	tree := mustTree(t, nodes, rules, defaults)
	holders := []permtree.Holder{permtree.Chat, agent, ext, permtree.Extension("portainer"), widget}
	v := tree.View(holders, t0)

	tests := []struct {
		row    []string
		holder permtree.Holder
		beyond bool
	}{
		{[]string{"builtin", "builtin/http_read"}, ext, false},
		{[]string{"builtin", "builtin/http_read", "*"}, ext, false},
		{[]string{"builtin"}, ext, false},
		{[]string{"builtin", "builtin/notify"}, ext, true},
		{[]string{"mcp", "mcp/github", "mcp/github/merge_pull_request"}, ext, true},
		{[]string{"mcp", "mcp/github", "mcp/github/merge_pull_request"}, permtree.Extension("portainer"), true},
		{[]string{"secret", "secret/portainer-api"}, permtree.Extension("portainer"), false},
		{[]string{"builtin", "builtin/notify"}, widget, false},
		{[]string{"builtin", "builtin/http_read"}, widget, true},
		{[]string{"mcp", "mcp/github", "mcp/github/merge_pull_request"}, agent, false},
		{[]string{"mcp", "mcp/github", "mcp/github/merge_pull_request"}, permtree.Chat, false},
	}
	for _, tt := range tests {
		t.Run(string(tt.holder)+" at "+strings.Join(tt.row, " > "), func(t *testing.T) {
			row, ok := find(v.Groups, tt.row)
			if !ok {
				t.Fatal("no such row")
			}
			i := slices.Index(holders, tt.holder)
			if c := row.Cells[i]; c.Beyond != tt.beyond {
				t.Errorf("beyond = %v, want %v (%+v)", c.Beyond, tt.beyond, c)
			}
		})
	}
}

// layer is a default layer given per holder, as the workspace builds an extension's column.
type layer map[permtree.Holder][]permtree.Rule

func (l layer) Defaults(h permtree.Holder) []permtree.Rule { return l[h] }

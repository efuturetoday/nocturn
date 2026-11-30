package view

import (
	"time"

	"github.com/efuturetoday/nocturn/internal/permtree"
)

// Cell is a cell of the permission tree on the wire: what a holder may do at a place.
type Cell string

const (
	CellAllow Cell = "allow"
	CellAsk   Cell = "ask"
	CellOff   Cell = "off"
)

// HolderKind is what sort of holder a column is (permtree.HolderKind): the app groups and names the
// columns by it, and never reads it off the holder's string.
type HolderKind string

const (
	HolderKindChat      HolderKind = "chat"
	HolderKindVoice     HolderKind = "voice"
	HolderKindAgent     HolderKind = "agent"
	HolderKindRemote    HolderKind = "remote"
	HolderKindExtension HolderKind = "ext"
	HolderKindWidget    HolderKind = "widget"
	HolderKindWatch     HolderKind = "watch"
)

// CellOf is the cell a wire name stands for: allow, ask or off.
func CellOf(name Cell) (permtree.Cell, bool) {
	c, err := permtree.ParseCell(string(name))
	return c, err == nil
}

// PermissionTree is the permission tree as the app edits it: one column per holder, and under every
// source, group, tool, secret and target pattern the cell that decides there for each holder, with
// where the cell comes from. It is the same tree the terminal's inspector shows (permtree.View); what
// the app needs on top of it is only a wire shape.
type PermissionTree struct {
	// Holders are the columns, in the order of every node's Cells.
	Holders []PermissionHolder `json:"holders"`
	Nodes   []PermissionNode   `json:"nodes"`
	// Unplaced are stored rules that decide nothing because their node or target type is gone; shown
	// so that nothing stored is out of sight, and cleared like any rule.
	Unplaced []PermissionRule `json:"unplaced,omitempty"`
}

// PermissionHolder is a column of the tree: the holder, "chat", "voice", "agent:<name>",
// "remote:<device>", "ext:<name>", "widget:<name>" or "widget:<plugin>/<template>", "watch:<name>",
// and its kind.
type PermissionHolder struct {
	ID   string     `json:"id"`
	Kind HolderKind `json:"kind"`
}

// PermissionNode is a place of the tree: a group of tools ("mcp/portainer"), a tool, a secret, or a
// target pattern under a tool.
type PermissionNode struct {
	// ID is the node's path, "builtin/http_read"; a target pattern has its tool's ID.
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind" tstype:"'group' | 'tool' | 'secret' | 'target'"`
	// Pattern is a target row's pattern, Type the target type of a tool that takes targets ("host",
	// "path", "address", "glob", "ssh"); a tool without a type has no pattern rows, and Allow on it is a blank
	// cheque.
	Pattern string `json:"pattern,omitempty"`
	Type    string `json:"type,omitempty"`
	// From and Destinations belong to a secret: its source, and the hosts it may be sent to.
	From         string   `json:"from,omitempty"`
	Destinations []string `json:"destinations,omitempty"`
	// Locked says answers cannot allow here: the owner locked the place, or one above it, to ask.
	Locked bool `json:"locked,omitempty"`
	// Cells are in the order of PermissionTree.Holders.
	Cells    []PermissionCell `json:"cells"`
	Children []PermissionNode `json:"children,omitempty"`
}

// PermissionCell is one holder's cell at a place.
type PermissionCell struct {
	Holder string `json:"holder"`
	Cell   Cell   `json:"cell"`
	// Origin says where the cell comes from: a rule at this very place ("set"), a timed grant here
	// ("timed"), a rule above ("inherited"), the code's defaults ("default"), or nothing ("none", off).
	Origin string `json:"origin" tstype:"'set' | 'timed' | 'inherited' | 'default' | 'none'"`
	// Source is who set the rule the cell comes from: "owner", "answer in chat <id>", "installed with
	// <ext>", "migrated from <what>".
	Source string `json:"source,omitempty"`
	// Node and Target are where the rule that decides sits, when it is not this place.
	Node   string `json:"node,omitempty"`
	Target string `json:"target,omitempty"`
	// Until is when a timed cell runs out.
	Until time.Time `json:"until,omitzero"`
	// Ticks are the chats that hold a timed Allow at this very place, in the chat column.
	Ticks []PermissionTick `json:"ticks,omitempty"`
	// Where is the cell's origin in words, as the terminal shows it.
	Where string `json:"where"`
	// Beyond says the holder cannot reach this place at all (permtree.ViewCell.Beyond): an
	// extension's own code outside what its manifest uses, a widget or a watch outside its request.
	Beyond bool `json:"beyond,omitempty"`
}

// PermissionTick is one chat's timed Allow: ended with permission.end.
type PermissionTick struct {
	Chat  string    `json:"chat"`
	Until time.Time `json:"until"`
}

// PermissionRule is one stored rule.
type PermissionRule struct {
	Node   string    `json:"node"`
	Target string    `json:"target,omitempty"`
	Holder string    `json:"holder"`
	Cell   Cell      `json:"cell"`
	Locked bool      `json:"locked,omitempty"`
	Until  time.Time `json:"until,omitzero"`
	Source string    `json:"source"`
}

// PermissionTreeOf is the wire view of the tree's own view.
func PermissionTreeOf(v permtree.View) PermissionTree {
	return PermissionTree{
		Holders: items(v.Holders, func(h permtree.Holder) PermissionHolder {
			return PermissionHolder{ID: string(h), Kind: HolderKind(h.Kind())}
		}),
		Nodes:    items(v.Groups, permissionNode),
		Unplaced: list(v.Unplaced, PermissionRuleOf),
	}
}

func permissionNode(r permtree.ViewRow) PermissionNode {
	n := PermissionNode{
		ID: r.ID, Name: r.Name, Kind: r.Kind, Pattern: r.Pattern, Type: string(r.Type),
		From: r.From, Destinations: r.Destinations, Locked: r.Locked,
		Cells: items(r.Cells, func(c permtree.ViewCell) PermissionCell {
			return PermissionCell{
				Holder: string(c.Holder), Cell: Cell(c.Cell.String()), Origin: string(c.Origin), Source: string(c.Source),
				Node: c.Node, Target: c.Target, Until: c.Until,
				Ticks: list(c.Ticks, func(t permtree.Tick) PermissionTick { return PermissionTick{Chat: t.Chat, Until: t.Until} }),
				Where: Where(c, r.Locked), Beyond: c.Beyond,
			}
		}),
	}
	n.Children = list(r.Children, permissionNode)
	return n
}

// PermissionRuleOf is one stored rule on the wire.
func PermissionRuleOf(r permtree.Rule) PermissionRule {
	return PermissionRule{
		Node: r.Node, Target: r.Target, Holder: string(r.Holder), Cell: Cell(r.Cell.String()),
		Locked: r.Locked, Until: r.Until, Source: string(r.Source),
	}
}

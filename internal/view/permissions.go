package view

import (
	"fmt"
	"strings"

	"github.com/efuturetoday/nocturn/internal/permtree"
)

// PermissionRow is one place of the permission tree for one holder: a tool, or a target pattern under
// one, with the cell that decides there and where the cell comes from.
type PermissionRow struct {
	// Node is the tool or group, "builtin/file_write"; Target the pattern under it, "" for the node.
	Node   string `json:"node"`
	Target string `json:"target,omitempty"`
	// Cell is "allow", "ask" or "off".
	Cell string `json:"cell"`
	// Where says where the cell comes from, in words: "set by owner", "inherited from mcp/x",
	// "default", "timed until 15:04 in chat c1" and ", locked".
	Where string `json:"where"`
	// Set is true when a stored rule sits at this very place, which is what a person can clear.
	Set bool `json:"set,omitempty"`
}

// PermissionColumn is one holder's column: the places that say something, and how many places
// there are in each cell.
type PermissionColumn struct {
	Holder string `json:"holder"`
	Allow  int    `json:"allow"`
	Ask    int    `json:"ask"`
	Off    int    `json:"off"`
	// Rows are the tools and target patterns, in tree order. Unless every row was asked for, a place
	// that is Off by default is left out: it is what a holder has nothing at.
	Rows []PermissionRow `json:"rows,omitempty"`
}

// PermissionColumns turns the tree's view into one column per holder, in the order the view has them.
// all keeps the rows that are Off by default; without it a column lists what the holder has and what
// the owner set, and the rest is counted.
func PermissionColumns(v permtree.View, all bool) []PermissionColumn {
	cols := make([]PermissionColumn, len(v.Holders))
	for i, h := range v.Holders {
		cols[i].Holder = string(h)
	}
	var walk func(rows []permtree.ViewRow)
	walk = func(rows []permtree.ViewRow) {
		for _, row := range rows {
			if row.Kind != "group" {
				for i, c := range row.Cells {
					cols[i].add(row, c, all)
				}
			} else {
				for i, c := range row.Cells {
					// A group says something only where the owner put a rule on it.
					if c.Origin == permtree.OriginSet {
						cols[i].addRow(row, c)
					}
				}
			}
			walk(row.Children)
		}
	}
	walk(v.Groups)
	return cols
}

func (c *PermissionColumn) add(row permtree.ViewRow, cell permtree.ViewCell, all bool) {
	// A tool with targets whose own node says nothing: its patterns are its rows (the node's cell is
	// what unlisted targets inherit, and it is Off here with nothing behind it).
	if row.Type != "" && cell.Origin == permtree.OriginNone {
		return
	}
	switch cell.Cell {
	case permtree.Allow:
		c.Allow++
	case permtree.Ask:
		c.Ask++
	default:
		c.Off++
	}
	if all || cell.Cell != permtree.Off || cell.Origin == permtree.OriginSet || len(cell.Ticks) > 0 {
		c.addRow(row, cell)
	}
}

func (c *PermissionColumn) addRow(row permtree.ViewRow, cell permtree.ViewCell) {
	r := PermissionRow{Node: row.ID, Cell: cell.Cell.String(), Where: Where(cell, row.Locked), Set: cell.Origin == permtree.OriginSet}
	if row.Kind == "target" {
		r.Target = row.Pattern
	}
	c.Rows = append(c.Rows, r)
}

// Where says in words where a cell comes from.
func Where(c permtree.ViewCell, locked bool) string {
	var parts []string
	switch c.Origin {
	case permtree.OriginSet:
		parts = append(parts, "set by "+sourceName(c.Source))
	case permtree.OriginTimed:
		parts = append(parts, "timed until "+c.Until.Local().Format("15:04"))
	case permtree.OriginInherited:
		parts = append(parts, "inherited from "+placeName(c.Node, c.Target))
	case permtree.OriginDefault:
		parts = append(parts, "default")
	default:
		parts = append(parts, "nothing says otherwise")
	}
	for _, t := range c.Ticks {
		parts = append(parts, fmt.Sprintf("timed until %s in chat %s", t.Until.Local().Format("15:04"), t.Chat))
	}
	if locked {
		parts = append(parts, "locked")
	}
	return strings.Join(parts, ", ")
}

func sourceName(s permtree.Source) string {
	if s == "" {
		return "owner"
	}
	return string(s)
}

func placeName(node, target string) string {
	switch {
	case node == "":
		return "above"
	case target == "":
		return node
	}
	return node + " [" + target + "]"
}

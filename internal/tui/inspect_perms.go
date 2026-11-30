package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/view"
)

// permissionViewer is a workspace that can render its permission tree: the running one does (its tree
// has the plugins' and MCP servers' tools placed), a fake in a test does, and a workspace that cannot
// simply has no permissions to show. Read-only: the tree is edited with `nocturn perms`.
type permissionViewer interface {
	PermissionView(now time.Time) (permtree.View, error)
}

// permissionColumns is the permission tree as one column per holder, or why it cannot be shown.
func (in inspector) permissionColumns() (cols []view.PermissionColumn, problem string) {
	pv, ok := in.ws.(permissionViewer)
	if !ok {
		return nil, ""
	}
	v, err := pv.PermissionView(time.Now())
	if err != nil {
		return nil, err.Error()
	}
	return view.PermissionColumns(v, false), ""
}

// cellSummary says how many places of a column are in each cell.
func cellSummary(c view.PermissionColumn) string {
	return fmt.Sprintf("%d allow · %d ask · %d off", c.Allow, c.Ask, c.Off)
}

func (in inspector) sectionPermissions() boardSection {
	s := boardSection{ID: sectionPermissions}
	cols, problem := in.permissionColumns()
	switch {
	case problem != "":
		s.Count = "unreadable"
		s.Body = append(s.Body, boardLine{Name: "nothing is allowed", Note: problem, Tone: toneBad})
		return s
	case len(cols) == 0:
		s.Count = "none"
		s.Body = append(s.Body, boardLine{Name: "no tree", Note: "nocturn perms show", Tone: toneDim})
		return s
	}
	s.Count = fmt.Sprintf("%d holders", len(cols))
	for _, c := range cols {
		if len(s.Body) == boardBodyCap {
			s.Body = append(s.Body, more(len(cols)-boardBodyCap, "holders"))
			break
		}
		s.Body = append(s.Body, boardLine{Name: c.Holder, Note: cellSummary(c), Tone: toneDim})
	}
	return s
}

// pagePermissions lists, per holder, the places that say something: what the holder has and what the
// owner set, each with its cell and where the cell comes from. What is off by default is counted, not
// listed (`nocturn perms show --all` lists it).
func (in inspector) pagePermissions() subPage {
	cols, problem := in.permissionColumns()
	if problem != "" {
		return subPage{Summary: "permissions.json cannot be used, so nothing is allowed: " + problem}
	}
	if len(cols) == 0 {
		return subPage{Summary: "this workspace shows no permission tree"}
	}
	p := subPage{Summary: fmt.Sprintf("%d holders · read-only: nocturn perms set|clear, nocturn remote allow", len(cols))}
	for _, c := range cols {
		b := pageBlock{Icon: "⏺", Tone: toneDim, Name: c.Holder, State: cellSummary(c)}
		var rows []view.PermissionRow
		for _, r := range c.Rows {
			if in.matches(r.Node + " " + r.Target + " " + r.Cell + " " + r.Where) {
				rows = append(rows, r)
			}
		}
		if in.filter != "" && len(rows) == 0 {
			continue
		}
		width := 0
		for _, r := range rows {
			width = max(width, len([]rune(placeName(r))))
		}
		width = min(width, max(in.width/2, 20))
		for _, r := range rows {
			b.Body = append(b.Body, oneLine(fmt.Sprintf("%-*s  %-5s  %s", width, oneLine(placeName(r), width), r.Cell, r.Where), in.width-2))
		}
		if len(rows) == 0 {
			b.Extra = "nothing: every tool is off for it"
		}
		p.Blocks = append(p.Blocks, b)
	}
	return p
}

func placeName(r view.PermissionRow) string {
	if r.Target == "" {
		return r.Node
	}
	return r.Node + " [" + r.Target + "]"
}

// matches reports whether text passes the page's filter (case-insensitive substring, as filtered).
func (in inspector) matches(text string) bool {
	q := strings.ToLower(strings.TrimSpace(in.filter))
	return q == "" || strings.Contains(strings.ToLower(text), q)
}

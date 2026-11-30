package tui

import (
	"fmt"

	"github.com/efuturetoday/nocturn/internal/view"
)

// The workspace view answers one question, and the question is why the key gets pressed: WHAT CAN
// THIS ASSISTANT DO RIGHT NOW, AND IS ANY OF IT BROKEN.
//
// That is really two questions, and the second one is urgent. So the view is a BOARD: the verdict
// first — every problem, at full page width, with its reason wrapped and never cut — then eight
// sections in fixed places, each showing a COUNT and at most four characterising lines. Whole lists
// live one keystroke deeper, on a page of their own.
//
// What it replaces showed everything at once, and that was the fault rather than the virtue. Seven
// cards were dealt into three columns by a shortest-first bin-packer, so nothing sat in the same
// place twice — a view opened BECAUSE something is wrong had no geography to scan, only text to
// read. Every line went through one renderer, so a server that was down and the fortieth tool name
// had identical geometry. And the lists were printed whole: a knowledge base of three hundred files
// buried the six facts anyone came for.
//
// The trade is deliberate: three sections are now one keystroke deep instead of zero. A wall that
// contains the answer is worse than a summary that points at it.

// inspector lays out what the view shows: the verdict, the board and each section's page. What is
// shown is the workspace's overview (internal/view), computed there once for every surface; what is
// decided here is only how a terminal draws it — wrapped to a width, capped to a board, toned. It is
// made afresh from the app's state whenever the template asks, so it holds nothing between frames
// and reaches into none of the UI's states — which is what lets the content be checked against a
// fake workspace without a terminal.
type inspector struct {
	ov view.Overview
	// ws is read only for the knowledge base's paths, which the overview leaves out because listing
	// them walks the index; the knowledge page asks for them only while it is up.
	ws view.Inspectable
	// width is the usable width inside the view, the measure every reason and description is
	// wrapped to.
	width int
	// filter is what has been typed into the page's filter. Empty shows the whole list.
	filter string
	// docDirs is the knowledge base by top-level directory. The app keeps it between frames, because
	// building it is a disk walk; see refreshInspect.
	docDirs []boardLine
}

// inspectorOf lays out ws's overview at a width.
func inspectorOf(ws view.Inspectable, width int) inspector {
	return inspector{ov: view.OverviewOf(ws), ws: ws, width: width}
}

// inspector hands the view's content to an inspector over the open workspace. Only called once the
// workspace is ready: before that there is nothing to inspect, and the callers below say so.
func (a *app) inspector() inspector {
	in := inspectorOf(a.ws, a.inspectWidth())
	in.filter, in.docDirs = a.inspectFilter.Get(), a.docDirs
	return in
}

// problems is the verdict, or nothing while the view is shut. Every frame draws this template, and a
// workspace that is merely OPEN would otherwise walk its inventory sixty times a minute for a box
// nobody is looking at.
func (a *app) problems() []problem {
	if !a.ready() || !a.inspectOpen.Get() {
		return nil
	}
	return a.inspector().problems()
}

// board is every section in its slot. Before the workspace is open the slots are drawn empty, so the
// board does not change shape when it arrives.
func (a *app) board() []boardSection {
	if !a.ready() {
		out := make([]boardSection, 0, len(boardOrder))
		for _, id := range boardOrder {
			out = append(out, boardSection{ID: id})
		}
		return out
	}
	return a.inspector().board()
}

// page is the section that is up, shown whole. It is built ONCE per frame by the template and handed
// to whatever needs it — the knowledge page reads the corpus's paths off disk, and building it three
// times to lay out one screen is three directory walks for one picture.
func (a *app) page(id sectionID) subPage {
	if !a.inspectOpen.Get() {
		return subPage{}
	}
	if !a.ready() {
		return subPage{Summary: "opening…"}
	}
	return a.inspector().page(id)
}

// refreshInspect rebuilds what the view draws. Called when it opens and on the second-tick while it
// is open, so an MCP server that reconnects or a note just written shows up without closing it.
//
// The document paths are the exception: reading them is a disk walk, and the board shows a
// breakdown rather than the list. So they are re-read only when the FILE COUNT has changed, which is
// two cheap integers from the index. What this replaces walked the corpus once a second to build a
// list nobody was looking at.
func (a *app) refreshInspect() {
	if !a.inspectOpen.Get() || !a.ready() {
		return
	}
	files, _, ok := a.ws.Documents()
	if ok && files != a.docFiles {
		a.docFiles = files
		a.docDirs = docDirLines(a.ws.DocumentPaths(), boardBodyCap-1)
	}
}

// workspaceName is the identity line's left half.
func (a *app) workspaceName() string {
	if !a.ready() {
		return "opening…"
	}
	return a.ws.Name()
}

// capabilitySummary is its right half: the model, and the one number that says how much this
// assistant can reach at all.
func (a *app) capabilitySummary() string {
	if !a.ready() {
		return a.model
	}
	return fmt.Sprintf("%s · %d tools", a.model, len(a.ws.Inventory().Tools))
}

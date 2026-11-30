package tui

// inspectWidth is the usable width inside the view: the window, less the modal's padding, the pane's
// border and padding, and the column the scrollbar draws in.
func (a *app) inspectWidth() int {
	return max(a.width()-2-2-2-scrollbarGap, 40)
}

// boardColumns is how many sections sit side by side. Two above a hundred columns, one below —
// where a second column would leave each too narrow to hold a name and its metric.
func (a *app) boardColumns() int {
	if a.inspectWidth() < 100 {
		return 1
	}
	return 2
}

// boardColWidth is one section's share, less the gap between them.
func (a *app) boardColWidth() int {
	cols := a.boardColumns()
	return (a.inspectWidth() - (cols-1)*2) / cols
}

// boardNameWidth is the first column inside a section body, so names line up down the box and the
// notes beside them start in the same place.
func (a *app) boardNameWidth() int { return min(18, a.boardColWidth()/2) }

// boardRows deals the sections into rows of boardColumns. Down the rows in a FIXED order, not packed
// by height: an even bottom edge is worth less than knowing where a thing lives without looking.
func (a *app) boardRows() [][]boardSection { return dealRows(a.board(), a.boardColumns()) }

// pageCellWidth is one cell of a grid page.
func (a *app) pageCellWidth(p subPage) int {
	return a.inspectWidth() / max(p.Columns, 1)
}

// pageGridRows deals a grid page's cells into rows.
func pageGridRows(p subPage) [][]gridCell { return dealRows(p.Grid, p.Columns) }

// dealRows lays items into rows of cols, in their order, the last row holding what is left. The
// rows share the items' backing array: they are read for one frame and never appended to.
func dealRows[T any](items []T, cols int) [][]T {
	cols = max(cols, 1)
	rows := make([][]T, 0, (len(items)+cols-1)/cols)
	for i := 0; i < len(items); i += cols {
		rows = append(rows, items[i:min(i+cols, len(items))])
	}
	return rows
}

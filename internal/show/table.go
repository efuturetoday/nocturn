package show

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/efuturetoday/nocturn/agentkit"
)

// Table is a table block's body, whichever way the model wrote it: the column names and the rows,
// each cell a string, a number, a boolean or null, as many cells as columns.
type Table struct {
	Columns []string `json:"columns"`
	Rows    [][]any  `json:"rows"`
}

// ToolTable is the tool, KindTable the kind of block it shows.
const (
	ToolTable = "show_table"
	KindTable = "table"
)

var table = kind{tool: ToolTable, build: tableTool}

func tableTool(l Limits) (agentkit.Tool, error) {
	return agentkit.NewTool(ToolTable,
		fmt.Sprintf("Show the person a table: either columns and rows, or CSV text whose first line is the header "+
			"(not both). At most %d columns and %d rows; every row has one cell per column. Use it for records "+
			"to compare or look up, not for two numbers a sentence can hold.", maxColumns, l.MaxRows)+shownNote,
		func(ctx context.Context, args string) (string, error) {
			var in struct {
				common
				Columns []string        `json:"columns"`
				Rows    json.RawMessage `json:"rows"`
				CSV     string          `json:"csv"`
			}
			if err := decode(args, &in); err != nil {
				return "", err
			}
			b, err := in.block(KindTable)
			if err != nil {
				return "", err
			}
			t, err := tableOf(in.Columns, in.Rows, in.CSV)
			if err != nil {
				return "", err
			}
			body, err := checkTable(t, l)
			if err != nil {
				return "", err
			}
			b.Body = body
			return present(ctx, b,
				fmt.Sprintf("%d rows × %d columns", len(t.Rows), len(t.Columns)))
		},
		agentkit.WithSchema(agentkit.Object(append(commonProps(),
			agentkit.Prop("columns", agentkit.Array(agentkit.String(""), "The column names, in order.")),
			agentkit.Prop("rows", agentkit.Array(agentkit.Array(agentkit.String(""), ""),
				"The rows, each a list of cells in column order. A cell may also be a number, true/false or null.")),
			agentkit.Prop("csv", agentkit.String("The whole table as CSV, header first — instead of columns and rows.")),
		)...)),
	)
}

// tableOf reads the table from whichever form it came in.
func tableOf(columns []string, rows json.RawMessage, text string) (Table, error) {
	hasRows := len(bytes.TrimSpace(rows)) > 0 && string(bytes.TrimSpace(rows)) != "null"
	switch {
	case text != "" && (hasRows || columns != nil):
		return Table{}, errors.New("give either csv, or columns and rows, not both")
	case text != "":
		return tableFromCSV(text)
	case columns == nil:
		return Table{}, errors.New("columns: missing (or give csv)")
	}
	t := Table{Columns: columns, Rows: [][]any{}}
	if hasRows {
		dec := json.NewDecoder(bytes.NewReader(rows))
		dec.UseNumber()
		if err := dec.Decode(&t.Rows); err != nil {
			return Table{}, fmt.Errorf("rows: a list of lists of cells: %w", err)
		}
	}
	return t, nil
}

func tableFromCSV(text string) (Table, error) {
	r := csv.NewReader(strings.NewReader(text))
	r.FieldsPerRecord = 0 // every record as long as the header
	records, err := r.ReadAll()
	if err != nil {
		return Table{}, fmt.Errorf("csv: %w", err)
	}
	if len(records) == 0 {
		return Table{}, errors.New("csv: empty; the first line is the header")
	}
	t := Table{Columns: records[0], Rows: make([][]any, 0, len(records)-1)}
	for _, rec := range records[1:] {
		row := make([]any, len(rec))
		for i, c := range rec {
			row[i] = c
		}
		t.Rows = append(t.Rows, row)
	}
	return t, nil
}

// checkTable validates t against the bounds and returns its body.
func checkTable(t Table, l Limits) (string, error) {
	if len(t.Columns) == 0 {
		return "", errors.New("columns: at least one")
	}
	if len(t.Columns) > maxColumns {
		return "", fmt.Errorf("columns: %d, at most %d", len(t.Columns), maxColumns)
	}
	for i, c := range t.Columns {
		if strings.TrimSpace(c) == "" {
			return "", fmt.Errorf("columns[%d]: empty name", i)
		}
		if err := checkCell(fmt.Sprintf("columns[%d]", i), c); err != nil {
			return "", err
		}
	}
	if len(t.Rows) > l.MaxRows {
		return "", fmt.Errorf("rows: %d, at most %d: show fewer (aggregate, or the top ones)", len(t.Rows), l.MaxRows)
	}
	for i, row := range t.Rows {
		if len(row) != len(t.Columns) {
			return "", fmt.Errorf("rows[%d]: %d cells for %d columns", i, len(row), len(t.Columns))
		}
		for j, cell := range row {
			at := fmt.Sprintf("rows[%d][%d]", i, j)
			switch v := cell.(type) {
			case nil, bool, json.Number:
			case string:
				if err := checkCell(at, v); err != nil {
					return "", err
				}
			default:
				return "", fmt.Errorf("%s: a cell is text, a number, true/false or null, not a list or an object", at)
			}
		}
	}
	body, err := json.Marshal(t)
	if err != nil {
		return "", err
	}
	if err := checkSize("table", len(body), l.MaxBytes); err != nil {
		return "", err
	}
	return string(body), nil
}

func checkCell(at, s string) error {
	if n := utf8.RuneCountInString(s); n > maxCell {
		return fmt.Errorf("%s: %d characters, at most %d", at, n, maxCell)
	}
	return nil
}

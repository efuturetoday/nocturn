package show_test

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/show"
)

// call runs one show tool the way a turn does (through a ToolSet, so Show has a call to ride) and
// returns what the model reads, the blocks the person is shown and the error.
func call(t *testing.T, l show.Limits, tool, args string) (string, []agentkit.Block, error) {
	t.Helper()
	tools, err := show.Tools(l)
	if err != nil {
		t.Fatal(err)
	}
	set, err := agentkit.NewToolSet(tools...)
	if err != nil {
		t.Fatal(err)
	}
	var blocks []agentkit.Block
	ctx := agentkit.WithSink(context.Background(), func(e agentkit.Event) {
		if end, ok := e.(agentkit.ToolEnd); ok {
			blocks = end.Blocks
		}
	})
	out, err := set.Call(ctx, tool, args)
	return out, blocks, err
}

func args(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const bar = `{"mark":"bar","data":{"values":[{"a":"x","b":3},{"a":"y","b":5}]},"encoding":{"x":{"field":"a","type":"nominal"},"y":{"field":"b","type":"quantitative"}}}`

// The registry is the one list: the tools built and the names the permission tree is given agree.
func TestNames_AreTheToolsBuilt(t *testing.T) {
	tools, err := show.Tools(show.DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	var built []string
	for _, tool := range tools {
		built = append(built, tool.Spec().Name)
	}
	if got := show.Names(); strings.Join(got, ",") != strings.Join(built, ",") {
		t.Fatalf("Names() = %v, the tools built = %v", got, built)
	}
}

func TestTools_RefuseZeroLimits(t *testing.T) {
	if _, err := show.Tools(show.Limits{}); err == nil {
		t.Fatal("Tools(zero limits) = nil error, want refused: a forgotten setting must not mean unbounded")
	}
}

func TestChart_ShowsTheSpec_AndTellsTheModelOnlyThatItDid(t *testing.T) {
	for name, spec := range map[string]any{"as text": bar, "as an object": json.RawMessage(bar)} {
		t.Run(name, func(t *testing.T) {
			out, blocks, err := call(t, show.DefaultLimits, show.ToolChart, args(t, map[string]any{"title": "Rain", "spec": spec}))
			if err != nil {
				t.Fatal(err)
			}
			if len(blocks) != 1 || blocks[0].Kind != show.KindChart || blocks[0].Title != "Rain" || blocks[0].Body != bar {
				t.Fatalf("blocks = %+v, want the chart with its compact spec", blocks)
			}
			want := "Shown to the person as block " + blocks[0].ID + `: chart "Rain"`
			if strings.Contains(out, `"values"`) || !strings.HasPrefix(out, want) || !strings.Contains(out, "do not repeat") {
				t.Fatalf("result = %q, want a confirmation without the data", out)
			}
		})
	}
}

func TestChart_Refusals_NameWhatToFix(t *testing.T) {
	cases := map[string]struct{ spec, want string }{
		"not json":      {`{"mark":`, "not JSON"},
		"no view":       {`{"data":{"values":[]}}`, "needs a view"},
		"remote data":   {`{"mark":"bar","data":{"url":"https://evil.example/x.csv"}}`, "inline"},
		"image url":     {`{"mark":"image","encoding":{"url":{"field":"u"}},"data":{"values":[{"u":"x"}]}}`, "inline"},
		"nested url":    {`{"layer":[{"mark":"line","data":{"url":"data/x.json"}}]}`, "layer[0].data.url"},
		"link":          {`{"mark":"bar","encoding":{"href":{"field":"a"}}}`, "links"},
		"plain vega":    {`{"$schema":"https://vega.github.io/schema/vega/v5.json","marks":[]}`, "not Vega-Lite"},
		"array of spec": {`[1,2]`, "JSON object"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, blocks, err := call(t, show.DefaultLimits, show.ToolChart, args(t, map[string]any{"spec": c.spec}))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want one naming %q", err, c.want)
			}
			if blocks != nil {
				t.Fatalf("a refused spec was shown: %+v", blocks)
			}
		})
	}
}

// A spec that makes rows, bins or ticks by the billion would freeze the app that draws it: what
// generates data is refused, transforms, bins and ticks are bounded, and what models write is left
// alone. The cases are shared with the app's own checks (chart-spec.spec.ts).
func TestChart_Bounds(t *testing.T) {
	raw, err := os.ReadFile("testdata/chart-bounds.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases struct {
		Refused []struct{ Name, Spec, Want string }
		Taken   []string
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases.Refused {
		t.Run(c.Name, func(t *testing.T) {
			_, blocks, err := call(t, show.DefaultLimits, show.ToolChart, args(t, map[string]any{"spec": expandRows(c.Spec)}))
			if err == nil || !strings.Contains(err.Error(), c.Want) {
				t.Fatalf("err = %v, want one naming %q", err, c.Want)
			}
			if blocks != nil {
				t.Fatalf("a refused spec was shown: %+v", blocks)
			}
		})
	}
	for _, spec := range cases.Taken {
		if _, blocks, err := call(t, show.DefaultLimits, show.ToolChart, args(t, map[string]any{"spec": spec})); err != nil || len(blocks) != 1 {
			t.Errorf("spec %s: err = %v, want shown", spec, err)
		}
	}
}

// expandRows writes out the fixture's <<NxROW>>: a JSON array of N copies of ROW.
func expandRows(spec string) string {
	return manyRows.ReplaceAllStringFunc(spec, func(m string) string {
		p := manyRows.FindStringSubmatch(m)
		n, _ := strconv.Atoi(p[1])
		return "[" + strings.TrimSuffix(strings.Repeat(p[2]+",", n), ",") + "]"
	})
}

var manyRows = regexp.MustCompile(`<<(\d+)x(.*?)>>`)

func TestChart_AFieldNamedURLInTheDataIsData(t *testing.T) {
	spec := `{"mark":"point","data":{"values":[{"url":"https://example.org","n":1}]},"encoding":{"x":{"field":"n","type":"quantitative"}}}`
	if _, _, err := call(t, show.DefaultLimits, show.ToolChart, args(t, map[string]any{"spec": spec})); err != nil {
		t.Fatalf("err = %v, want a row's url field taken as data, not as a fetch", err)
	}
}

func TestEveryKind_RefusesABodyOverTheLimit(t *testing.T) {
	small := show.Limits{MaxBytes: 200, MaxRows: 1000}
	big := strings.Repeat("x", 300)
	rows := [][]string{}
	for range 20 {
		rows = append(rows, []string{big[:20]})
	}
	cases := map[string]string{
		show.ToolChart:   args(t, map[string]any{"spec": `{"mark":"bar","data":{"values":[{"a":"` + big + `"}]}}`}),
		show.ToolTable:   args(t, map[string]any{"columns": []string{"a"}, "rows": rows}),
		show.ToolDiagram: args(t, map[string]any{"source": "flowchart LR\n  A[" + big + "] --> B"}),
		show.ToolHTML:    args(t, map[string]any{"html": "<p>" + big + "</p>"}),
	}
	for tool, a := range cases {
		t.Run(tool, func(t *testing.T) {
			_, _, err := call(t, small, tool, a)
			if err == nil || !strings.Contains(err.Error(), "at most 200 bytes") {
				t.Fatalf("err = %v, want the size refused with the limit named", err)
			}
		})
	}
}

func TestTable_RowsOrCSV_OneBody(t *testing.T) {
	want := `{"columns":["city","rain"],"rows":[["Lisbon",12],["Oslo",null]]}`
	_, blocks, err := call(t, show.DefaultLimits, show.ToolTable,
		`{"columns":["city","rain"],"rows":[["Lisbon",12],["Oslo",null]]}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 1 || blocks[0].Body != want {
		t.Fatalf("rows body = %+v, want %s", blocks, want)
	}
	out, blocks, err := call(t, show.DefaultLimits, show.ToolTable, args(t, map[string]any{"csv": "city,rain\nLisbon,12\n\"Oslo, NO\",3\n"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 1 || blocks[0].Body != `{"columns":["city","rain"],"rows":[["Lisbon","12"],["Oslo, NO","3"]]}` {
		t.Fatalf("csv body = %+v", blocks)
	}
	if !strings.Contains(out, "2 rows × 2 columns") {
		t.Fatalf("result = %q, want its shape", out)
	}
}

func TestTable_Refusals(t *testing.T) {
	cases := map[string]struct{ args, want string }{
		"both forms":    {`{"csv":"a\n1","columns":["a"]}`, "not both"},
		"neither":       {`{}`, "columns: missing"},
		"ragged row":    {`{"columns":["a","b"],"rows":[["1"]]}`, "rows[0]: 1 cells for 2 columns"},
		"ragged csv":    {`{"csv":"a,b\n1\n"}`, "wrong number of fields"},
		"nested cell":   {`{"columns":["a"],"rows":[[{"x":1}]]}`, "not a list or an object"},
		"empty column":  {`{"columns":[" "],"rows":[]}`, "empty name"},
		"unknown field": {`{"columns":["a"],"rows":[],"colour":"red"}`, "colour"},
		"too many rows": {`{"columns":["a"],"rows":[["1"],["2"],["3"]]}`, "rows: 3, at most 2"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, _, err := call(t, show.Limits{MaxBytes: 1 << 20, MaxRows: 2}, show.ToolTable, c.args)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want one naming %q", err, c.want)
			}
		})
	}
}

func TestDiagram_TakesMermaid_RefusesWhatWouldRestyleOrLink(t *testing.T) {
	ok := []string{
		"flowchart LR\n  A[Mail] --> B{Spam?}",
		"%% a comment\nsequenceDiagram\n  A->>B: hi",
		"---\ntitle: Doors\n---\nstateDiagram-v2\n  [*] --> Open",
		"pie title Pets\n  \"Dogs\" : 3",
	}
	for _, src := range ok {
		if _, blocks, err := call(t, show.DefaultLimits, show.ToolDiagram, args(t, map[string]any{"source": src})); err != nil || len(blocks) != 1 {
			t.Errorf("source %q: err = %v, blocks = %d, want shown", src, err, len(blocks))
		}
	}
	bad := map[string]string{
		"%%{init: {\"theme\":\"forest\"}}%%\nflowchart LR\n  A --> B": "directives",
		"flowchart LR\n  A --> B %%{init: {\"theme\":\"dark\"}}%%":    "line 2: %%{…}%% directives",
		"flowchart LR\n  A[\"x %%{wrap}%%\"] --> B":                   "directives",
		"---\nconfig:\n  theme: dark\n---\nflowchart LR\n  A --> B":   "config front matter",
		"flowchart LR\n  A --> B\n  click A \"https://evil.example\"": "click lines",
		"digraph { a -> b }": "not a Mermaid diagram type",
		"   ":                "empty",
	}
	for src, want := range bad {
		_, _, err := call(t, show.DefaultLimits, show.ToolDiagram, args(t, map[string]any{"source": src}))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("source %q: err = %v, want one naming %q", src, err, want)
		}
	}
}

func TestHTML_ShowsThePage_AndSaysWhatWillNotLoad(t *testing.T) {
	page := `<!doctype html><title>x</title><script src="https://cdn.example/lib.js"></script><p>hi</p>`
	out, blocks, err := call(t, show.DefaultLimits, show.ToolHTML, args(t, map[string]any{"title": "Calc", "html": page}))
	if err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 1 || blocks[0].Kind != show.KindHTML || blocks[0].Body != page {
		t.Fatalf("blocks = %+v, want the page as written", blocks)
	}
	if !strings.Contains(out, "https://cdn.example/lib.js") || !strings.Contains(out, "no network") {
		t.Fatalf("result = %q, want it to name the URL that will not load", out)
	}
	out, _, err = call(t, show.DefaultLimits, show.ToolHTML, args(t, map[string]any{"html": "<p>self-contained</p>"}))
	if err != nil || strings.Contains(out, "network") {
		t.Fatalf("result = %q, %v, want a plain confirmation", out, err)
	}
}

func TestTitle_OneShortLine(t *testing.T) {
	for _, title := range []string{"two\nlines", strings.Repeat("t", 121)} {
		if _, _, err := call(t, show.DefaultLimits, show.ToolHTML, args(t, map[string]any{"title": title, "html": "<p>x</p>"})); err == nil {
			t.Errorf("title %q accepted, want refused", title)
		}
	}
}

func TestShow_OutsideATranscript_IsAnError(t *testing.T) {
	tools, err := show.Tools(show.DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	// Called directly, not through a ToolSet: nobody would see the block, and the model must not be
	// told it was shown.
	if _, err := tools[3].Call(context.Background(), `{"html":"<p>x</p>"}`); err == nil {
		t.Fatal("a show outside any call = nil error, want it said that nothing shows blocks")
	}
}

// A block has an id of its own, which the confirmation names: it is how the model asks for a new
// version. A new version names the block it replaces, of whatever kind, and the model is told so.
func TestBlocks_HaveIDs_AndAVersionNamesWhatItReplaces(t *testing.T) {
	_, first, err := call(t, show.DefaultLimits, show.ToolChart, args(t, map[string]any{"spec": bar}))
	if err != nil {
		t.Fatal(err)
	}
	id := first[0].ID
	if len(id) != 6 || first[0].Replaces != "" {
		t.Fatalf("first block = %+v, want a six-character id and no replaces", first[0])
	}
	out, next, err := call(t, show.DefaultLimits, show.ToolTable,
		args(t, map[string]any{"columns": []string{"a"}, "rows": [][]any{{"x"}}, "replaces": " " + id + " "}))
	if err != nil {
		t.Fatal(err)
	}
	if next[0].Replaces != id || next[0].ID == id || next[0].ID == "" {
		t.Fatalf("new version = %+v, want an id of its own replacing %s", next[0], id)
	}
	if !strings.Contains(out, "block "+next[0].ID) || !strings.Contains(out, "a new version of block "+id) {
		t.Fatalf("result = %q, want both ids named", out)
	}
}

func TestReplaces_RefusesWhatIsNoID(t *testing.T) {
	for _, bad := range []string{"chart 1", "K3F9QA", "k3f9q", "k3f9qa1", "k3f9q0"} {
		_, blocks, err := call(t, show.DefaultLimits, show.ToolDiagram,
			args(t, map[string]any{"source": "flowchart LR\n  A --> B", "replaces": bad}))
		if err == nil || !strings.Contains(err.Error(), "replaces") || blocks != nil {
			t.Errorf("replaces %q: err = %v, blocks = %v, want refused", bad, err, blocks)
		}
	}
}

// Every show tool brings one note for the system prompt, naming them all.
func TestTools_BringOnePromptNote(t *testing.T) {
	tools, err := show.Tools(show.DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	set, err := agentkit.NewToolSet(tools...)
	if err != nil {
		t.Fatal(err)
	}
	notes := set.PromptNotes()
	if len(notes) != 1 {
		t.Fatalf("PromptNotes = %q, want the family's one note", notes)
	}
	for _, want := range append(show.Names(), "Never write SVG", "replaces") {
		if !strings.Contains(notes[0], want) {
			t.Errorf("note = %q, want it to name %q", notes[0], want)
		}
	}
}

package widget

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"

	"github.com/efuturetoday/nocturn/agentkit"
)

// chart is a list value drawn by the rich-output stage's chart renderer (ADR-33): the view's model is
// a block of the show tools' kind "chart" — a Vega-Lite spec with the records put in as its inline
// data — which the app draws with the same renderer as a chart show_chart put into the transcript
// (shared/blocks). There is no second chart library, and nothing here draws.
type chartConfig struct {
	// Data is a mapped "each" value; its records are the chart's data.
	Data string `json:"data"`
	// Spec is the Vega-Lite specification without data.
	Spec json.RawMessage `json:"spec"`
	// Title is the block's title, shown above the chart.
	Title string `json:"title,omitempty"`
}

// ChartModel is what a chart view hands the rich-output renderer: one block.
type ChartModel struct {
	Block agentkit.Block `json:"block"`
}

// chartBlockKind is the show tools' kind of a chart block (show.KindChart): the renderer's name.
const chartBlockKind = "chart"

const maxChartSpecBytes = 16 << 10

// chartViews are the top-level keys of which a Vega-Lite spec needs one, as the show tools require.
var chartViews = []string{"mark", "layer", "concat", "hconcat", "vconcat", "facet", "repeat"}

type chart struct {
	c    chartConfig
	spec map[string]any
}

func newChart(c chartConfig) (View, error) {
	if len(c.Spec) == 0 || len(c.Spec) > maxChartSpecBytes {
		return nil, fmt.Errorf("spec must be an object of at most %d bytes", maxChartSpecBytes)
	}
	if len(c.Title) > 80 {
		return nil, errors.New("title longer than 80 bytes")
	}
	var spec map[string]any
	if err := json.Unmarshal(c.Spec, &spec); err != nil {
		return nil, fmt.Errorf("spec must be an object: %w", err)
	}
	// The data is the widget's, inline: a specification that loads its own (a url, named datasets)
	// would reach a host nobody approved, and the renderer refuses one anyway.
	if err := noDataSources(spec); err != nil {
		return nil, err
	}
	hasView := false
	for _, k := range chartViews {
		_, ok := spec[k]
		hasView = hasView || ok
	}
	if !hasView {
		return nil, fmt.Errorf("spec needs a mark or a composition (%v)", chartViews)
	}
	return chart{c: c, spec: spec}, nil
}

func noDataSources(v any) error {
	switch t := v.(type) {
	case map[string]any:
		for k, e := range t {
			switch k {
			case "url", "href", "data", "datasets":
				return fmt.Errorf("spec: %q is not allowed; the chart's data is the widget's", k)
			}
			if err := noDataSources(e); err != nil {
				return err
			}
		}
	case []any:
		for _, e := range t {
			if err := noDataSources(e); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c chart) Validate(m Mapping) error {
	if err := needsValue(m, "chart", c.c.Data); err != nil {
		return err
	}
	if m[c.c.Data].Each == "" {
		return errors.New("chart: data must be an each value")
	}
	return nil
}

// Render is the spec with the records as its inline data, as the renderer takes a chart block.
func (c chart) Render(f Frame) (any, error) {
	rows := records(f.Values[c.c.Data])
	values := make([]any, len(rows))
	for i, r := range rows {
		values[i] = r
	}
	spec := make(map[string]any, len(c.spec)+1)
	maps.Copy(spec, c.spec)
	spec["data"] = map[string]any{"values": values}
	body, err := json.Marshal(spec)
	if err != nil {
		return nil, err
	}
	return ChartModel{Block: agentkit.Block{Kind: chartBlockKind, Title: c.c.Title, Body: string(body)}}, nil
}

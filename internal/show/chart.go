package show

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/efuturetoday/nocturn/agentkit"
)

// views are the top-level keys of which a Vega-Lite spec needs one: a single view's mark or a
// composition of views.
var views = []string{"mark", "layer", "concat", "hconcat", "vconcat", "facet", "repeat"}

// ToolChart is the tool, KindChart the kind of block it shows.
const (
	ToolChart = "show_chart"
	KindChart = "chart"
)

var chart = kind{tool: ToolChart, build: chartTool}

func chartTool(l Limits) (agentkit.Tool, error) {
	return agentkit.NewTool(ToolChart,
		"Show the person a chart, drawn from a Vega-Lite (v5 or v6) spec. Put the data inline in "+
			`"data": {"values": [...]}; a "url" anywhere (remote data, image marks), "href" links and generated data `+
			`(sequence, sphere, graticule) are refused, a bin, tick or density count is at most 1000, and the rows after the `+
			`transforms at most 100000; `+
			"and the app picks the colours and fonts, so leave out config, width and background. Use it when a "+
			"picture of numbers says more than a sentence: a trend, a comparison, a distribution."+shownNote,
		func(ctx context.Context, args string) (string, error) {
			var in struct {
				common
				Spec json.RawMessage `json:"spec"`
			}
			if err := decode(args, &in); err != nil {
				return "", err
			}
			b, err := in.block(KindChart)
			if err != nil {
				return "", err
			}
			body, err := checkChart(in.Spec, l)
			if err != nil {
				return "", err
			}
			b.Body = body
			return present(ctx, b, "")
		},
		agentkit.WithSchema(agentkit.Object(append(commonProps(),
			agentkit.Prop("spec", agentkit.String(`The Vega-Lite spec as JSON text, e.g. {"mark":"bar","data":{"values":[{"a":"x","b":3}]},`+
				`"encoding":{"x":{"field":"a","type":"nominal"},"y":{"field":"b","type":"quantitative"}}}.`)),
		)...).Require("spec")),
	)
}

// checkChart validates a Vega-Lite spec, given as an object or as JSON text, and returns it compact.
// What it may reach and make is checkSpec's.
func checkChart(raw json.RawMessage, l Limits) (string, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return "", errors.New("spec: missing")
	}
	// A string holding the spec is the schema's form; an object is what a model often writes anyway.
	if raw[0] == '"' {
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			return "", fmt.Errorf("spec: %w", err)
		}
		raw = []byte(strings.TrimSpace(text))
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, raw); err != nil {
		return "", fmt.Errorf("spec is not JSON: %w", err)
	}
	if err := checkSize("spec", compact.Len(), l.MaxBytes); err != nil {
		return "", err
	}
	var spec map[string]any
	if err := json.Unmarshal(compact.Bytes(), &spec); err != nil {
		return "", errors.New("spec: must be a JSON object")
	}
	if s, ok := spec["$schema"].(string); ok && !strings.Contains(s, "vega-lite") {
		return "", fmt.Errorf("spec: $schema %q is not Vega-Lite; write a Vega-Lite spec", s)
	}
	if !hasView(spec) {
		return "", fmt.Errorf("spec: needs a view: one of %s", strings.Join(views, ", "))
	}
	if err := checkSpec(spec); err != nil {
		return "", err
	}
	return compact.String(), nil
}

func hasView(spec map[string]any) bool {
	for _, k := range views {
		if _, ok := spec[k]; ok {
			return true
		}
	}
	return false
}

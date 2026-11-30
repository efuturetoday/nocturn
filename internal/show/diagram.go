package show

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/efuturetoday/nocturn/agentkit"
)

// diagramTypes are the Mermaid diagrams a source may start with (the keyword of its first line).
var diagramTypes = []string{
	"flowchart", "flowchart-elk", "graph", "sequenceDiagram", "classDiagram", "stateDiagram", "stateDiagram-v2",
	"erDiagram", "journey", "gantt", "pie", "quadrantChart", "requirementDiagram", "gitGraph",
	"mindmap", "timeline", "sankey-beta", "xychart-beta", "block-beta", "packet-beta", "kanban",
	"architecture-beta", "radar-beta", "C4Context", "C4Container", "C4Component", "C4Dynamic",
	"C4Deployment",
}

// ToolDiagram is the tool, KindDiagram the kind of block it shows.
const (
	ToolDiagram = "show_diagram"
	KindDiagram = "diagram"
)

var diagram = kind{tool: ToolDiagram, build: diagramTool}

func diagramTool(l Limits) (agentkit.Tool, error) {
	return agentkit.NewTool(ToolDiagram,
		"Show the person a diagram written in Mermaid: a flowchart, a sequence, a state machine, an entity "+
			"relationship, a timeline, a Gantt chart. The source starts with the diagram's type (flowchart TD, "+
			"sequenceDiagram, …). The app draws and colours it: no %%{init}%% directives or config front matter, "+
			"and no click lines (nothing in a diagram is a link)."+shownNote,
		func(ctx context.Context, args string) (string, error) {
			var in struct {
				common
				Source string `json:"source"`
			}
			if err := decode(args, &in); err != nil {
				return "", err
			}
			b, err := in.block(KindDiagram)
			if err != nil {
				return "", err
			}
			body, err := checkDiagram(in.Source, l)
			if err != nil {
				return "", err
			}
			b.Body = body
			return present(ctx, b, "")
		},
		agentkit.WithSchema(agentkit.Object(append(commonProps(),
			agentkit.Prop("source", agentkit.String("The Mermaid source, e.g. \"flowchart LR\\n  A[Mail] --> B{Spam?}\".")),
		)...).Require("source")),
	)
}

// checkDiagram validates Mermaid source and returns it with its trailing space trimmed.
func checkDiagram(src string, l Limits) (string, error) {
	src = strings.TrimRight(strings.ReplaceAll(src, "\r\n", "\n"), " \t\n")
	if strings.TrimSpace(src) == "" {
		return "", errors.New("source: empty")
	}
	if err := checkSize("source", len(src), min(l.MaxBytes, maxMermaidLen)); err != nil {
		return "", err
	}
	lines := strings.Split(src, "\n")
	i := 0
	// Front matter may name a title; a config block would restyle what the app themes.
	if strings.TrimSpace(lines[0]) == "---" {
		for i = 1; i < len(lines) && strings.TrimSpace(lines[i]) != "---"; i++ {
			if strings.HasPrefix(strings.TrimSpace(lines[i]), "config:") {
				return "", fmt.Errorf("line %d: config front matter is not taken; the app styles the diagram", i+1)
			}
		}
		if i == len(lines) {
			return "", errors.New("front matter: no closing ---")
		}
		i++
	}
	first := ""
	for n, line := range lines {
		t := strings.TrimSpace(line)
		// Mermaid reads a directive wherever it stands, mid-line too.
		if strings.Contains(line, "%%{") {
			return "", fmt.Errorf("line %d: %%%%{…}%%%% directives are not taken; the app styles the diagram", n+1)
		}
		if strings.HasPrefix(t, "click ") || t == "click" {
			return "", fmt.Errorf("line %d: click lines are not taken; nothing in a diagram is a link", n+1)
		}
		if n >= i && first == "" && t != "" && !strings.HasPrefix(t, "%%") {
			first = t
		}
	}
	keyword, _, _ := strings.Cut(first, " ")
	if slices.Contains(diagramTypes, keyword) {
		return src, nil
	}
	if first == "" {
		return "", errors.New("source: no diagram after the front matter")
	}
	return "", fmt.Errorf("source: %q is not a Mermaid diagram type; start with one of %s", keyword, strings.Join(diagramTypes, ", "))
}

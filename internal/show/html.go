package show

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/efuturetoday/nocturn/agentkit"
)

// remote finds what a page would try to load from the network, which the preview never does: a
// src, href or action naming an http(s) or protocol-relative URL, a CSS url(...) or @import of one.
var remote = regexp.MustCompile(`(?i)(?:\b(?:src|href|action|srcset|poster)\s*=\s*["']?\s*|url\(\s*["']?|@import\s+["']?)((?:https?:)?//[^\s"')>]+)`)

// ToolHTML is the tool, KindHTML the kind of block it shows.
const (
	ToolHTML = "show_html"
	KindHTML = "html"
)

var page = kind{tool: ToolHTML, build: htmlTool}

func htmlTool(l Limits) (agentkit.Tool, error) {
	return agentkit.NewTool(ToolHTML,
		"Show the person a small self-contained HTML page as a live preview: a calculator, an interactive "+
			"explainer, a mock-up. Everything is inline — <style>, <script>, images as data: URIs — because the "+
			"preview has no network at all: nothing is fetched, no form is sent, no link or window opens, and "+
			"the page cannot reach the app or anything else. It is given the app's colours and fonts as CSS "+
			"variables --bg, --fg, --muted, --line, --font and --mono. It is shown first without its scripts, until "+
			"the person taps Run, so write markup that reads before they run; no web components (no shadow "+
			"roots) and no document.write. Prefer show_chart, show_table or "+
			"show_diagram when one of them fits."+shownNote,
		func(ctx context.Context, args string) (string, error) {
			var in struct {
				common
				HTML string `json:"html"`
			}
			if err := decode(args, &in); err != nil {
				return "", err
			}
			b, err := in.block(KindHTML)
			if err != nil {
				return "", err
			}
			body, note, err := checkHTML(in.HTML, l)
			if err != nil {
				return "", err
			}
			b.Body = body
			return present(ctx, b, note)
		},
		agentkit.WithSchema(agentkit.Object(append(commonProps(),
			agentkit.Prop("html", agentkit.String("The whole page, <!doctype html> and all, with its styles and scripts inline.")),
		)...).Require("html")),
	)
}

// checkHTML validates a page and returns it, with a note for the model when it names something on
// the network that the preview will not load.
func checkHTML(page string, l Limits) (body, note string, err error) {
	if strings.TrimSpace(page) == "" {
		return "", "", errors.New("html: empty")
	}
	if !utf8.ValidString(page) {
		return "", "", errors.New("html: not UTF-8 text")
	}
	if err := checkSize("html", len(page), l.MaxBytes); err != nil {
		return "", "", err
	}
	if m := remote.FindStringSubmatch(page); m != nil {
		note = fmt.Sprintf("It names %s, which will not load: the preview has no network. Inline what it needs", m[1])
	}
	return page, note, nil
}

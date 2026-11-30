package workspace

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/attachment"
	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/imagegen"
	"github.com/efuturetoday/nocturn/internal/kinds"
	"github.com/efuturetoday/nocturn/internal/knowledge/embed"
	"github.com/efuturetoday/nocturn/internal/mail"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/show"
	"github.com/efuturetoday/nocturn/internal/speaker"
	"github.com/efuturetoday/nocturn/internal/tools"
)

// updateToolDocs rewrites the tool reference from the tools themselves:
//
//	go test ./internal/workspace -run TestToolReference -update-tool-docs
var updateToolDocs = flag.Bool("update-tool-docs", false, "rewrite docs/control/permissions/tools.md from the built-in tools")

// toolDocsFile is the generated tool reference, relative to this package: a page of the docs site
// (VitePress), in the Permissions area.
const toolDocsFile = "../../docs/control/permissions/tools.md"

// TestToolReference: docs/control/permissions/tools.md is every built-in tool as the model is handed
// it (its name, description and argument schema) with the permission tree's defaults for it,
// rendered from a workspace that has every optional part configured. A tool added, renamed,
// re-described or given another default without the reference regenerated fails here.
func TestToolReference(t *testing.T) {
	want := toolReference(t)
	if *updateToolDocs {
		if err := os.WriteFile(toolDocsFile, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(toolDocsFile)
	if err != nil {
		t.Fatalf("reading the tool reference: %v", err)
	}
	if string(got) != want {
		t.Fatalf("%s is out of date; run: go test ./internal/workspace -run TestToolReference -update-tool-docs", toolDocsFile)
	}
}

// toolGroup is one table of the reference: the tools a reader looks for together.
type toolGroup struct {
	title, intro string
	tools        []string
}

// toolGroups orders the reference. Every built-in tool is in exactly one group; the test fails on a
// tool in none, so a new tool is placed on purpose.
var toolGroups = []toolGroup{
	{"Files", "Read and change files in the workspace's `mnt/` folder.", []string{"file_list", "file_read", "file_search", "file_stat", "file_write", "file_move", "file_remove"}},
	{"Network", "Reach hosts on the network. Every call is checked against the host it goes to.", []string{"http_read", "http_write", "dns_resolve", "ping"}},
	{"Mail", "The mailbox, when one is set up.", []string{"mail_list", "mail_search", "mail_read", "mail_attachment_save", "mail_send"}},
	{"SSH", "Commands on your servers, checked per host and command.", []string{"ssh_exec"}},
	{"Work, reminders and time", "Work items, collections, reminders and the clock.", []string{"work_list", "work_history", "work_create", "work_update", "work_restore", "collection_list", "collection_create", "remind", "remind_list", "wake", "time_now", "notify"}},
	{"Memory, profile and knowledge", "What the assistant keeps about you and finds in your documents.", []string{"memory_read", "memory_write", "profile_get", "profile_set", "knowledge_search", "whoami"}},
	{"Widgets and watches", "Live widgets on Home and watches that check something on a schedule.", []string{"widget_create", "widget_update", "widget_delete", "watch_create", "watch_update", "watch_delete"}},
	{"Showing", "Charts, tables, diagrams and small pages in the chat.", []string{"show_chart", "show_table", "show_diagram", "show_html"}},
	{"Images", "Pictures from an image model, when one is configured.", []string{"image_generate", "image_edit"}},
	{"Code, skills and secrets", "Scripts in the sandbox, installed skills, and the names of stored secrets.", []string{"code_run", "skill_read", "skill_load", "secret_list"}},
}

// fullWorkspace opens a workspace with every optional tool family configured: a mailbox, a skill, an
// embedder, a speaker model, the show tools and an image model.
func fullWorkspace(t *testing.T) *Workspace {
	t.Helper()
	dir := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(mail.Dir, mail.ConfigFile), `{"imap":"mail.home.example:993","smtp":"mail.home.example:465","user":"alice@home.example"}`)
	write(filepath.Join(extension.Dir, "groceries", "SKILL.md"), "---\nname: groceries\ndescription: How the household keeps its shopping list.\n---\nKeep it short.\n")

	w, err := Open(Host{
		LLM:         llmStub{},
		Speaker:     &speaker.Embedder{},
		Embed:       embed.Config{BaseURL: "https://gateway.example"},
		Show:        show.DefaultLimits,
		Attachments: attachment.Limits{MaxBytes: 1 << 20, MaxAudioBytes: 1 << 20, MaxFileBytes: 1 << 20, PerMessage: 4},
		Painter: imagegen.PainterFunc(func(context.Context, imagegen.Request) (imagegen.Result, error) {
			return imagegen.Result{}, nil
		}),
		ImageModel: imagegen.Model{Label: "Painter", ID: "painter-1", Edits: true},
		Log:        slog.New(slog.DiscardHandler),
	}, "home", dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(w.Close)
	return w
}

// toolReference renders the reference page: one compact table per group of tools, each tool's
// description and arguments folded away beneath it.
func toolReference(t *testing.T) string {
	t.Helper()
	w := fullWorkspace(t)
	snap := w.snapshot()

	all := agentkit.ToolSet{}
	for name, tool := range snap.tools {
		if _, builtin := builtinTools[name]; builtin {
			all[name] = tool
		}
	}
	if len(snap.skills) > 0 {
		lt := snap.skills.LoadTool()
		all[lt.Spec().Name] = lt
	}
	for name := range builtinTools {
		if _, ok := all[name]; !ok {
			t.Errorf("built-in tool %q is missing from the full workspace: the reference would leave it out", name)
		}
	}
	grouped := map[string]int{}
	for _, g := range toolGroups {
		for _, n := range g.tools {
			grouped[n]++
			if _, ok := all[n]; !ok {
				t.Errorf("toolGroups names %q, which is no built-in tool", n)
			}
		}
	}
	for n := range all {
		if grouped[n] != 1 {
			t.Errorf("built-in tool %q is in %d groups of toolGroups; put it in exactly one", n, grouped[n])
		}
	}

	reg := w.kinds
	agent, remote := permtree.Agent("an-agent"), permtree.Remote("a-device")
	defaults := map[permtree.Holder]map[string]permtree.Rule{}
	for _, h := range []permtree.Holder{permtree.Chat, permtree.Voice, agent, remote} {
		defaults[h] = map[string]permtree.Rule{}
		for _, r := range snap.layer.defaults.Defaults(h) {
			defaults[h][r.Node] = r
		}
	}
	// cell is a holder's default for a node, as a short word; " *" when it sits on the pattern *.
	cell := func(h permtree.Holder, node string) string {
		r, ok := defaults[h][node]
		if !ok || r.Cell == permtree.Unset {
			return "off"
		}
		if r.Target == "*" {
			return r.Cell.String() + " *"
		}
		return r.Cell.String()
	}

	names := slices.Sorted(maps.Keys(all))

	var b strings.Builder
	b.WriteString(`---
type: reference
outline: [2, 2]
---

<!-- Generated by internal/workspace/toolref_test.go. Do not edit.
     go test ./internal/workspace -run TestToolReference -update-tool-docs -->

# Built-in tools

Every built-in tool the assistant can be given, with the permission tree's default for each holder.
This page is generated from the code, so it matches this commit.

A plugin's or an MCP server's tools are not listed here; the app names them on the extension's page.
Some tools exist only when their part is configured: the mail tools need a mailbox,
` + "`knowledge_search`" + ` an embedder, ` + "`whoami`" + ` a speaker model, the image tools an image model, and
` + "`skill_read`" + ` and ` + "`skill_load`" + ` an installed skill.

| Column | Meaning |
|---|---|
| Kind | the [gate kind](#gate-kinds) a call is checked under; "by name" means the tool's own node decides, with no target |
| Chat, Voice | the default cell in a chat and in a spoken session |
| Agent | an agent's default, then what accepting its request for the tool sets: ` + "`off → allow`" + ` |
| Device | the default for a paired device that calls tools (an MCP client) |
| RO | read-only: the tool only reads, so a widget or a watch may refresh from it |
| ` + "`*`" + ` | the default sits on the pattern ` + "`*`" + `: it holds for every target |

Open a tool's row below its table for its description, its target and its arguments. Background:
[the permission tree](../../start/fundamentals/permission-tree.md) and
[the permission reference](reference.md).

:::: v-pre
`)
	for _, g := range toolGroups {
		fmt.Fprintf(&b, "\n## %s\n\n%s\n\n", g.title, g.intro)
		b.WriteString("| Tool | Kind | Chat | Voice | Agent | Device | RO |\n|---|---|---|---|---|---|---|\n")
		for _, n := range g.tools {
			node := "builtin/" + n
			accepted := acceptedRule(reg, "an-agent", n, permtree.SourceOwner)
			acc := accepted.Cell.String()
			if accepted.Target == "*" {
				acc += " *"
			}
			ro := ""
			if gate.IsReadOnly(all[n]) {
				ro = "yes"
			}
			fmt.Fprintf(&b, "| [`%s`](#%s) | %s | %s | %s | %s → %s | %s | %s |\n", n, n,
				kindLabel(builtinTools[n], false), cell(permtree.Chat, node), cell(permtree.Voice, node),
				cell(agent, node), acc, cell(remote, node), ro)
		}
		for _, n := range g.tools {
			tool := all[n]
			spec := tool.Spec()
			kind := builtinTools[n]
			fmt.Fprintf(&b, "\n<a id=\"%s\"></a>\n\n::: details %s\n\n%s\n", n, n, prose(strings.TrimSpace(spec.Description)))
			if s, ok := reg.Spec(kind); ok && s.Target != "" {
				target := s.Target
				if tg, ok := tool.(gate.Targeted); ok && len(tg.TargetArgs()) > 0 {
					args := make([]string, 0, len(tg.TargetArgs()))
					for _, a := range tg.TargetArgs() {
						args = append(args, "`"+a+"`")
					}
					target += ", from " + strings.Join(args, ", ")
				}
				fmt.Fprintf(&b, "\n**Target:** %s", target)
				if len(s.Confirms) > 0 {
					fmt.Fprintf(&b, ". **Also confirms:** %s", codeList(s.Confirms))
				}
				b.WriteString("\n")
			}
			rows := schemaRows("", spec.Parameters, true)
			if len(rows) == 0 {
				b.WriteString("\nNo arguments.\n\n:::\n")
				continue
			}
			b.WriteString("\n| Argument | Type | Req. | Description |\n|---|---|---|---|\n")
			for _, r := range rows {
				req := ""
				if r.required {
					req = "yes"
				}
				fmt.Fprintf(&b, "| `%s` | %s | %s | %s |\n", r.name, r.typ, req, cellText(r.desc))
			}
			b.WriteString("\n:::\n")
		}
	}

	b.WriteString(`
## Gate kinds

A gate kind is a family of actions that share a target type and default rules. **Chat** is the rule
in a chat a person is watching, **Unattended** the rule for a run nobody watches (an accepted agent),
**Voice** whether a spoken session may use it at all.

| Kind | Target | Chat | Unattended | Voice | Tools |
|---|---|---|---|---|---|
`)
	for _, k := range reg.Kinds() {
		s, _ := reg.Spec(k)
		var users []string
		for _, n := range names {
			if builtinTools[n] == k {
				users = append(users, "[`"+n+"`](#"+n+")")
			}
		}
		target := s.Target
		if target == "" {
			target = "none"
		}
		voice := "no"
		if s.Voice {
			voice = "yes"
		}
		tools := strings.Join(users, ", ")
		switch by := confirmedBy(reg, k); {
		case tools != "":
		case by != "":
			tools = "a confirmation " + by + " asks for"
		case kindNotes[k] != "":
			tools = kindNotes[k]
		default:
			t.Errorf("kind %q governs no tool and confirms nothing: give it a line in kindNotes", k)
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s | %s | %s | %s |\n", k, target, s.Attended, s.Unattended, voice, tools)
	}
	b.WriteString("\n::::\n")
	return b.String()
}

// kindNotes says what checks a Kind no tool is governed by.
var kindNotes = map[string]string{
	secret.UseKind: "a call that names a secret (the `as` argument of the HTTP tools), decided on the secret's node",
	tools.ReadKind: "a workspace file another tool reads to send on (a mail's attachment), decided as `file_read` is for the holder",
}

// kindLabel names a tool's Kind in the reference; anchor links it to the kind table.
func kindLabel(kind string, anchor bool) string {
	if kind == "" {
		if anchor {
			return "decided by name"
		}
		return "by name"
	}
	if anchor {
		return "[`" + kind + "`](#gate-kinds)"
	}
	return "`" + kind + "`"
}

// confirmedBy names the Kinds that check kind as a confirmation.
func confirmedBy(reg *kinds.Registry, kind string) string {
	var out []string
	for _, k := range reg.Kinds() {
		s, _ := reg.Spec(k)
		if slices.Contains(s.Confirms, kind) {
			out = append(out, k)
		}
	}
	return codeList(out)
}

func codeList(xs []string) string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i] = "`" + x + "`"
	}
	return strings.Join(out, ", ")
}

// argRow is one argument of a tool, nested ones named by their path.
type argRow struct {
	name, typ, desc string
	required        bool
}

// schemaRows flattens an object schema into rows: a nested object's properties as parent.child, an
// array of objects' as parent[].child.
func schemaRows(prefix string, s *agentkit.Schema, required bool) []argRow {
	if s == nil || s.Type != agentkit.TypeObject {
		return nil
	}
	var out []argRow
	keys := make([]string, 0, len(s.Properties))
	for k := range s.Properties {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		p := s.Properties[k]
		name := k
		if prefix != "" {
			name = prefix + "." + k
		}
		req := required && slices.Contains(s.Required, k)
		out = append(out, argRow{name: name, typ: typeOf(p), desc: p.Description, required: req})
		switch {
		case p.Type == agentkit.TypeObject:
			out = append(out, schemaRows(name, p, req)...)
		case p.Type == agentkit.TypeArray && p.Items != nil && p.Items.Type == agentkit.TypeObject:
			out = append(out, schemaRows(name+"[]", p.Items, req)...)
		}
	}
	return out
}

// typeOf renders a schema's type for a table cell.
func typeOf(s *agentkit.Schema) string {
	if s == nil {
		return "any"
	}
	t := string(s.Type)
	if t == "" {
		t = "any"
	}
	if s.Type == agentkit.TypeArray {
		t = "array of " + typeOf(s.Items)
	}
	if s.Format != "" {
		t += " (" + s.Format + ")"
	}
	if len(s.Enum) > 0 {
		t += ": " + codeList(s.Enum)
	}
	return t
}

// cellText makes text safe inside a Markdown table cell.
func cellText(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "|", `\|`)
	return prose(s)
}

// prose keeps a tool's own words literal on the page: outside code spans, a "<" would open an HTML
// tag (the site renders Markdown through Vue), so it is written as an entity.
func prose(s string) string {
	if strings.Count(s, "`")%2 == 1 {
		// a lone backtick is a character here, not the start of code
		return strings.ReplaceAll(strings.ReplaceAll(s, "<", "&lt;"), "`", "\\`")
	}
	parts := strings.Split(s, "`")
	for i := 0; i < len(parts); i += 2 {
		parts[i] = strings.ReplaceAll(parts[i], "<", "&lt;")
	}
	return strings.Join(parts, "`")
}

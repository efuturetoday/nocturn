package workspace

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/netgate"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/profile"
	"github.com/efuturetoday/nocturn/internal/show"
	"github.com/efuturetoday/nocturn/internal/tools"
	"github.com/efuturetoday/nocturn/internal/work"
)

// testPerms is a permission tree over every built-in tool, in dir, with whatever more add puts in.
func testPerms(t *testing.T, dir string, add func(*layerBuilder)) *Permissions {
	t.Helper()
	p := openPermissions(dir, func() meta { return meta{} }, slog.New(slog.DiscardHandler))
	b := newLayerBuilder(workspaceKinds(t))
	for name := range builtinTools {
		b.builtin(name)
	}
	if add != nil {
		add(b)
	}
	l, err := b.build()
	if err != nil {
		t.Fatal(err)
	}
	p.setLayer(l)
	return p
}

// answerer is a person who says yes with the answer it was told to give, and counts the asks.
type answerer struct {
	mu       sync.Mutex
	recall   gate.Recall
	widen    string
	asked    int
	ceilings []gate.Recall
}

func (a *answerer) Ask(_ context.Context, act gate.Action, ceiling gate.Recall, _ []gate.Grant) (bool, gate.Grant, gate.Recall, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.asked++
	a.ceilings = append(a.ceilings, ceiling)
	g := gate.Grant{Kind: act.Kind, Target: act.Target}
	if a.widen != "" {
		g.Target = a.widen
	}
	return true, g, a.recall, nil
}

func (a *answerer) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.asked
}

func check(p *Permissions, h permtree.Holder, appr gate.Approver, a gate.Action) error {
	ctx := gate.With(permtree.WithHolder(context.Background(), h), p, p, appr)
	return gate.Check(ctx, a)
}

var readHost = gate.Action{Tool: "http_read", Kind: netgate.Kind, Target: "api.example.com"}

func ruling(t *testing.T, p *Permissions, h permtree.Holder, a gate.Action) string {
	t.Helper()
	got := p.Decide(permtree.WithHolder(context.Background(), h), a)
	for name, r := range map[string]gate.Ruling{"allow": gate.Allowed(), "deny": gate.Denied()} {
		if reflect.DeepEqual(got, r) {
			return name
		}
	}
	return "ask"
}

// The defaults of the chat column are today's attended rules: a reach to a host, a written file, a
// mail sent ask; a tool decided by its name, a note written in a watched chat, a notification run.
func TestPolicy_ChatDefaults(t *testing.T) {
	p := testPerms(t, t.TempDir(), nil)
	h := permtree.InChat("c1")
	for _, tt := range []struct {
		a    gate.Action
		want string
	}{
		{readHost, "ask"},
		{gate.Action{Tool: "http_read", Kind: "http_read"}, "allow"}, // offered; its own check decides
		{gate.Action{Tool: "file_write", Kind: "file", Target: "notes/a.md"}, "ask"},
		{gate.Action{Tool: "mail_send", Kind: "mail.send", Target: "a@b.example"}, "ask"},
		{gate.Action{Tool: "image_generate", Kind: "image", Target: "google/gemini-2.5-flash-image"}, "ask"},
		{gate.Action{Tool: "image_edit", Kind: "image", Target: "gpt-image-1"}, "ask"},
		{gate.Action{Tool: "memory_write", Kind: "memory", Target: "people/x.md"}, "allow"},
		{gate.Action{Tool: "time_now", Kind: "time_now"}, "allow"},
		{gate.Action{Tool: "notify", Kind: "notify"}, "allow"},
	} {
		if got := ruling(t, p, h, tt.a); got != tt.want {
			t.Errorf("%+v = %s, want %s", tt.a, got, tt.want)
		}
	}
}

// The show tools reach nothing outside the transcript (ADR-33): a chat has them without asking; an
// agent has them once its request is accepted, the way every tool decided by its name is; a spoken
// session and a remote device, which keep no transcript a block could stand in, do not.
func TestPolicy_ShowToolsBelongToTranscripts(t *testing.T) {
	p := testPerms(t, t.TempDir(), nil)
	for _, tool := range show.Names() {
		a := gate.Action{Tool: tool, Kind: tool}
		for h, want := range map[permtree.Holder]string{
			permtree.InChat("c1"):     "allow",
			permtree.Voice:            "deny",
			permtree.Agent("report"):  "deny",
			permtree.Remote("laptop"): "deny",
		} {
			if got := ruling(t, p, h, a); got != want {
				t.Errorf("%s for %s = %s, want %s", tool, h, got, want)
			}
		}
		if r := acceptedRule(workspaceKinds(t), "report", tool, permtree.SourceOwner); r.Cell != permtree.Allow || r.Target != "" {
			t.Errorf("%s accepted for an agent = %+v, want Allow", tool, r)
		}
	}
}

// Wiring mistakes are refused, never decided: no holder, a tool that is no node, a Kind the tool's
// node is not decided by.
func TestPolicy_RefusesWhatIsNotADecision(t *testing.T) {
	p := testPerms(t, t.TempDir(), nil)
	if got := p.Decide(context.Background(), gate.Action{Tool: "time_now", Kind: "time_now"}); !reflect.DeepEqual(got, gate.Denied()) {
		t.Error("a check without a holder was decided")
	}
	for _, a := range []gate.Action{
		{Tool: "no_such_tool", Kind: "no_such_tool"},
		{Kind: netgate.Kind, Target: "example.com"},                   // outside any tool
		{Tool: "time_now", Kind: netgate.Kind, Target: "example.com"}, // a reach time_now has not
		{Tool: "http_read", Kind: "file", Target: "x"},                // the wrong Kind
		{Tool: "http_read", Kind: "calendar.write", Target: "work"},   // a Kind nobody registered
		{Tool: "http_read", Kind: netgate.Kind},                       // a net check without a host
	} {
		if got := ruling(t, p, permtree.InChat("c1"), a); got != "deny" {
			t.Errorf("%+v = %s, want deny", a, got)
		}
	}
}

// "Always" is an Allow in the chat column on the asked target, written to permissions.json: the next
// chat is not asked, a restart does not undo it, and another tool of the same Kind is still asked.
func TestPolicy_AlwaysIsAChatRuleThatSurvivesARestart(t *testing.T) {
	dir := t.TempDir()
	appr := &answerer{recall: gate.RecallAlways}
	p := testPerms(t, dir, nil)
	if err := check(p, permtree.InChat("c1"), appr, readHost); err != nil {
		t.Fatalf("first check: %v", err)
	}
	reopened := testPerms(t, dir, nil)
	if err := check(reopened, permtree.InChat("c2"), appr, readHost); err != nil {
		t.Fatalf("after restart: %v", err)
	}
	if appr.count() != 1 {
		t.Fatalf("asked %d times, want once", appr.count())
	}
	rules := reopened.ChatRules()
	want := permtree.Rule{Node: "builtin/http_read", Target: "api.example.com", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.AnsweredIn("c1")}
	if len(rules) != 1 || rules[0] != want {
		t.Fatalf("stored %+v, want %+v", rules, want)
	}
	if got := ruling(t, reopened, permtree.InChat("c2"), gate.Action{Tool: "http_write", Kind: netgate.Kind, Target: "api.example.com"}); got != "ask" {
		t.Fatalf("http_write after http_read's always = %s, want ask", got)
	}
}

// A widening the target type offers is what an answer may choose instead, and it is offered.
func TestPolicy_AnswerTakesAWidening(t *testing.T) {
	p := testPerms(t, t.TempDir(), nil)
	got := p.Decide(permtree.WithHolder(context.Background(), permtree.InChat("c1")), readHost)
	if !reflect.DeepEqual(got, gate.AskWith(gate.RecallAlways, gate.Grant{Kind: netgate.Kind, Target: "*.example.com"})) {
		t.Fatalf("ruling %+v, want an ask offering *.example.com", got)
	}
	appr := &answerer{recall: gate.RecallAlways, widen: "*.example.com"}
	if err := check(p, permtree.InChat("c1"), appr, readHost); err != nil {
		t.Fatal(err)
	}
	if got := ruling(t, p, permtree.InChat("c9"), gate.Action{Tool: "http_read", Kind: netgate.Kind, Target: "www.example.com"}); got != "allow" {
		t.Fatalf("a host under the widening = %s, want allow", got)
	}
}

// "For a while" is a timed Allow in the asking chat's own column: another chat is still asked, and
// after the while the asking chat is asked again.
func TestPolicy_ForAWhileHoldsInThatChatOnlyAndExpires(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := testPerms(t, t.TempDir(), nil)
		appr := &answerer{recall: gate.RecallSession}
		if err := check(p, permtree.InChat("c1"), appr, readHost); err != nil {
			t.Fatal(err)
		}
		if got := ruling(t, p, permtree.InChat("c1"), readHost); got != "allow" {
			t.Fatalf("the asking chat after for a while = %s, want allow", got)
		}
		if got := ruling(t, p, permtree.InChat("c2"), readHost); got != "ask" {
			t.Fatalf("another chat = %s, want ask", got)
		}
		time.Sleep(defaultWhile + time.Second)
		if got := ruling(t, p, permtree.InChat("c1"), readHost); got != "ask" {
			t.Fatalf("the asking chat after the while = %s, want ask", got)
		}
	})
}

// An agent never inherits a chat's grant: a chat's Allow on a host leaves the agent's column as it
// was, nothing (Off) or what it was accepted for (Ask).
func TestPolicy_AgentNeverInheritsAChatsGrant(t *testing.T) {
	p := testPerms(t, t.TempDir(), func(b *layerBuilder) { b.subAgent("scout") })
	if err := p.set(chatAllow("builtin/http_read", "api.example.com")); err != nil {
		t.Fatal(err)
	}
	if err := p.set(chatAllow("builtin/http_read", "*")); err != nil {
		t.Fatal(err)
	}
	if got := ruling(t, p, permtree.Agent("scout"), readHost); got != "deny" {
		t.Fatalf("an agent with nothing, under a chat's allow = %s, want deny", got)
	}
	if err := p.set(acceptedRule(workspaceKinds(t), "scout", "http_read", permtree.SourceOwner)); err != nil {
		t.Fatal(err)
	}
	if got := ruling(t, p, permtree.Agent("scout"), readHost); got != "ask" {
		t.Fatalf("an accepted agent, under a chat's allow = %s, want ask", got)
	}
	// And its asks are never remembered, so a "yes, always" stays a yes once.
	appr := &answerer{recall: gate.RecallAlways}
	for range 2 {
		if err := check(p, permtree.Agent("scout"), appr, readHost); err != nil {
			t.Fatal(err)
		}
	}
	if appr.count() != 2 || appr.ceilings[0] != gate.RecallNever {
		t.Fatalf("asked %d times with ceilings %v, want twice, never remembered", appr.count(), appr.ceilings)
	}
}

// A tool a server adds starts at Ask, never at the server's Allow: Allow on the group is not
// inherited.
func TestPolicy_NewToolUnderAnAllowedServerAsks(t *testing.T) {
	p := testPerms(t, t.TempDir(), func(b *layerBuilder) {
		b.mcpTool("portainer", "portainer.example", "portainer_list_stacks", "", false)
		b.mcpTool("portainer", "portainer.example", "portainer_deploy_stack", "", false)
	})
	if err := p.set(chatAllow("mcp/portainer", "")); err != nil {
		t.Fatal(err)
	}
	if err := p.set(chatAllow("mcp/portainer/list_stacks", "")); err != nil {
		t.Fatal(err)
	}
	h := permtree.InChat("c1")
	if got := ruling(t, p, h, gate.Action{Tool: "portainer_deploy_stack", Kind: "portainer_deploy_stack"}); got != "ask" {
		t.Fatalf("a tool under an allowed server = %s, want ask", got)
	}
	if got := ruling(t, p, h, gate.Action{Tool: "portainer_list_stacks", Kind: "portainer_list_stacks"}); got != "allow" {
		t.Fatalf("an allowed tool = %s, want allow", got)
	}
	// Its connection to its own server is the tool's; a redirect elsewhere is no reach it has.
	if got := ruling(t, p, h, gate.Action{Tool: "portainer_list_stacks", Kind: netgate.Kind, Target: "portainer.example"}); got != "allow" {
		t.Fatalf("the tool's own server = %s, want allow", got)
	}
	if got := ruling(t, p, h, gate.Action{Tool: "portainer_list_stacks", Kind: netgate.Kind, Target: "elsewhere.example"}); got != "deny" {
		t.Fatalf("another host = %s, want deny", got)
	}
}

// A locked place refuses an answer's Allow: the human is asked, and nothing can be remembered.
func TestPolicy_LockedPlaceAsksEveryTime(t *testing.T) {
	p := testPerms(t, t.TempDir(), nil)
	if err := p.set(permtree.Rule{Node: "builtin/mail_send", Holder: permtree.Chat, Cell: permtree.Ask, Locked: true, Source: permtree.SourceOwner}); err != nil {
		t.Fatal(err)
	}
	appr := &answerer{recall: gate.RecallAlways}
	send := gate.Action{Tool: "mail_send", Kind: "mail.send", Target: "a@b.example"}
	for range 2 {
		if err := check(p, permtree.InChat("c1"), appr, send); err != nil {
			t.Fatal(err)
		}
	}
	if appr.count() != 2 || appr.ceilings[0] != gate.RecallNever {
		t.Fatalf("asked %d times with ceilings %v, want twice and never remembered", appr.count(), appr.ceilings)
	}
}

// A plugin's own code may reach only what its manifest uses, and within that only what the holder it
// works for may: its column bounds the chat's, and never widens it.
func TestPolicy_PluginCodePassesBothColumns(t *testing.T) {
	p := testPerms(t, t.TempDir(), func(b *layerBuilder) {
		b.plugin("weather", "forecast", "weather_forecast", "", false)
		b.pluginUses("weather", []string{"http_read"}, nil)
	})
	ctx := permtree.WithExtension(permtree.WithHolder(context.Background(), permtree.InChat("c1")), "weather")
	decide := func(a gate.Action) gate.Ruling { return p.Decide(ctx, a) }
	if got := decide(gate.Action{Tool: "http_write", Kind: netgate.Kind, Target: "api.example.com"}); !reflect.DeepEqual(got, gate.Denied()) {
		t.Fatalf("a tool the plugin does not use = %+v, want deny", got)
	}
	if got := decide(readHost); reflect.DeepEqual(got, gate.Allowed()) || reflect.DeepEqual(got, gate.Denied()) {
		t.Fatalf("a used tool the chat asks about = %+v, want ask", got)
	}
	if err := p.set(chatAllow("builtin/http_read", "api.example.com")); err != nil {
		t.Fatal(err)
	}
	if got := decide(readHost); !reflect.DeepEqual(got, gate.Allowed()) {
		t.Fatalf("a used tool the chat allows = %+v, want allow", got)
	}
}

// A plugin that declares its hosts reaches only those, even for a chat that allows every host.
func TestPolicy_APluginsHostsBoundItsCode(t *testing.T) {
	p := testPerms(t, t.TempDir(), func(b *layerBuilder) {
		b.plugin("weather", "forecast", "weather_forecast", "", false)
		b.pluginUses("weather", []string{"http_read", "time_now"}, []string{"api.open-meteo.com"})
	})
	if err := p.set(chatAllow("builtin/http_read", "*")); err != nil {
		t.Fatal(err)
	}
	ctx := permtree.WithExtension(permtree.WithHolder(context.Background(), permtree.InChat("c1")), "weather")
	read := func(host string) gate.Ruling {
		return p.Decide(ctx, gate.Action{Tool: "http_read", Kind: netgate.Kind, Target: host})
	}
	if got := read("api.open-meteo.com"); !reflect.DeepEqual(got, gate.Allowed()) {
		t.Fatalf("a declared host = %+v, want allow", got)
	}
	if got := read("api.example.com"); !reflect.DeepEqual(got, gate.Denied()) {
		t.Fatalf("a host the plugin does not declare = %+v, want deny", got)
	}
	if got := p.Decide(ctx, gate.Action{Tool: "time_now", Kind: "time_now"}); !reflect.DeepEqual(got, gate.Allowed()) {
		t.Fatalf("a used tool without a host = %+v, want allow", got)
	}
}

// A permissions.json that cannot be read fails closed, loudly: nothing is allowed or offered, every
// decision says why at error level, and the file is not written over.
func TestPolicy_CorruptFileFailsClosed(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, permissionsFile)
	garbage := []byte(`{"version":1,"rules":[{"node":"builtin/time_now","holder":"chat","cell":"allow"`)
	if err := os.WriteFile(path, garbage, 0o600); err != nil {
		t.Fatal(err)
	}
	var logged bytes.Buffer
	p := openPermissions(dir, func() meta { return meta{} }, slog.New(slog.NewTextHandler(&logged, nil)))
	b := newLayerBuilder(workspaceKinds(t))
	for name := range builtinTools {
		b.builtin(name)
	}
	l, err := b.build()
	if err != nil {
		t.Fatal(err)
	}
	p.setLayer(l)

	if p.Broken() == nil {
		t.Fatal("a corrupt file is not reported")
	}
	if got := ruling(t, p, permtree.InChat("c1"), gate.Action{Tool: "time_now", Kind: "time_now"}); got != "deny" {
		t.Fatalf("time_now under a corrupt file = %s, want deny", got)
	}
	if cage, _ := p.cage(&snapshot{}, permtree.Chat); len(cage) != 0 {
		t.Fatalf("a corrupt file offers %v", toolNames(cage))
	}
	if !strings.Contains(logged.String(), "level=ERROR") {
		t.Fatalf("nothing was logged at error level:\n%s", logged.String())
	}
	if err := check(p, permtree.InChat("c1"), &answerer{recall: gate.RecallAlways}, readHost); !errors.Is(err, gate.ErrDenied) {
		t.Fatalf("a check under a corrupt file = %v, want denied", err)
	}
	if _, err := p.Forget("builtin/time_now", "", permtree.Chat); err == nil {
		t.Fatal("a change over a corrupt file succeeded")
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(after, garbage) {
		t.Fatal("the corrupt file was written over")
	}
}

// grants.json is carried into the chat column only: every always on a Kind and a target becomes an
// Allow on each built-in tool of that Kind; a grant on a tool's name alone (a remote agent's first
// use) is dropped. Nothing reaches an agent or a remote device, the file is moved aside, and
// carrying it again changes nothing.
func TestMigrate_GrantsGoToTheChatOnly(t *testing.T) {
	dir := t.TempDir()
	grants, _ := json.Marshal([]gate.Grant{
		{Kind: netgate.Kind, Target: "*.example.com"},
		{Kind: "file", Target: "notes/*"},
		{Kind: "time_now"},
	})
	if err := os.WriteFile(filepath.Join(dir, legacyGrantsFile), grants, 0o600); err != nil {
		t.Fatal(err)
	}
	w := openWithApprover(t, dir, nil)
	rules, err := readRules(filepath.Join(dir, permissionsFile))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range rules {
		if r.Holder != permtree.Chat || r.Cell != permtree.Allow || r.Source != permtree.MigratedFrom(legacyGrantsFile) {
			t.Errorf("migrated %+v, want an Allow in the chat column", r)
		}
		got = append(got, r.Node+" "+r.Target)
	}
	want := []string{
		"builtin/dns_resolve *.example.com", "builtin/file_move notes/*", "builtin/file_remove notes/*",
		"builtin/file_write notes/*", "builtin/http_read *.example.com", "builtin/http_write *.example.com",
		"builtin/mail_attachment_save notes/*", "builtin/ping *.example.com",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("migrated\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if _, err := os.Stat(filepath.Join(dir, legacyGrantsFile+migratedSuffix)); err != nil {
		t.Fatalf("grants.json was not kept aside: %v", err)
	}
	w.Close()

	// Put it back, as a restore from a backup would: carrying it again adds nothing.
	if err := os.WriteFile(filepath.Join(dir, legacyGrantsFile), grants, 0o600); err != nil {
		t.Fatal(err)
	}
	openWithApprover(t, dir, nil)
	again, err := readRules(filepath.Join(dir, permissionsFile))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rules, again) {
		t.Fatalf("a second migration changed the tree:\n%+v\n%+v", rules, again)
	}
}

// A spoken session's asks are never remembered, and its column offers no writing tool.
func TestPolicy_VoiceNeverRemembers(t *testing.T) {
	p := testPerms(t, t.TempDir(), nil)
	got := p.Decide(permtree.WithHolder(context.Background(), permtree.Voice), readHost)
	if !reflect.DeepEqual(got, gate.AskWith(gate.RecallNever, []gate.Grant{}...)) {
		t.Fatalf("voice on http_read = %+v, want an ask with no recall", got)
	}
	for _, a := range []gate.Action{
		{Tool: "http_write", Kind: netgate.Kind, Target: "api.example.com"},
		{Tool: "file_write", Kind: "file", Target: "x"},
		{Tool: "mail_send", Kind: "mail.send", Target: "a@b.example"},
		{Tool: "memory_write", Kind: "memory", Target: "x.md"},
		{Tool: "code_run", Kind: "code_run"},
		{Tool: "image_generate", Kind: "image", Target: "gpt-image-1"},
	} {
		if got := ruling(t, p, permtree.Voice, a); got != "deny" {
			t.Errorf("voice on %s = %s, want deny", a.Tool, got)
		}
	}
}

// Every built-in tool is governed by a registered Kind or by its name, and every Kind a tool is
// governed by gives its tools a target type the tree knows.
func TestPolicy_EveryBuiltinToolHasADefault(t *testing.T) {
	b := newLayerBuilder(workspaceKinds(t))
	for name := range builtinTools {
		b.builtin(name)
	}
	if _, err := b.build(); err != nil {
		t.Fatal(err)
	}
	b = newLayerBuilder(workspaceKinds(t))
	b.builtin("a_tool_nobody_chose_a_default_for")
	if _, err := b.build(); err == nil {
		t.Fatal("a built-in tool without a default was accepted")
	}
}

// An agent's cage must not leak a code_run that dispatches over the full base set. A cage composes
// its code_run over exactly the base tools it is offered, so a script in an agent accepted for
// [file_read, code_run] cannot reach file_write, though the chat's script can.
func TestCage_CodeRunDispatchesOverTheCageOnly(t *testing.T) {
	base, err := agentkit.NewToolSet(
		stubTool(t, "file_read"), stubTool(t, "file_write"),
		stubTool(t, "http_write"), stubTool(t, "memory_write"),
	)
	if err != nil {
		t.Fatal(err)
	}
	p := testPerms(t, t.TempDir(), nil)
	for _, tool := range []string{"file_read", tools.CodeRunTool} {
		if err := p.set(acceptedRule(workspaceKinds(t), "narrow", tool, permtree.SourceOwner)); err != nil {
			t.Fatal(err)
		}
	}
	snap := &snapshot{base: base, extra: agentkit.ToolSet{}}
	cage, err := p.cage(snap, permtree.Agent("narrow"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(toolNames(cage), ","); got != "code_run,file_read" {
		t.Fatalf("cage = %s, want file_read and code_run", got)
	}
	root, err := p.cage(snap, permtree.Chat)
	if err != nil {
		t.Fatal(err)
	}
	const script = `{"source":"console.log(nocturn.call('file_write', {}))"}`
	if out, err := root["code_run"].Call(t.Context(), script); err != nil || !strings.Contains(out, "ok") {
		t.Fatalf("the chat's script cannot reach file_write, so this proves nothing: %q, %v", out, err)
	}
	if out, err := cage["code_run"].Call(t.Context(), script); err == nil && strings.Contains(out, "ok") {
		t.Errorf("a script in a read-only agent reached file_write: %q", out)
	}
}

// A picture costs money and sends a description to a provider: a chat is asked, and an "always"
// covers the one model it was given for; an agent and a remote device have nothing until the owner
// says so.
func TestPolicy_ImagesAskInAChatAndAreOffElsewhere(t *testing.T) {
	p := testPerms(t, t.TempDir(), func(b *layerBuilder) { b.subAgent("scout") })
	draw := gate.Action{Tool: "image_generate", Kind: "image", Target: "google/gemini-2.5-flash-image"}
	if err := p.set(chatAllow("builtin/image_generate", draw.Target)); err != nil {
		t.Fatal(err)
	}
	if got := ruling(t, p, permtree.InChat("c1"), draw); got != "allow" {
		t.Fatalf("the remembered model = %s, want allow", got)
	}
	other := draw
	other.Target = "openai/gpt-image-1"
	if got := ruling(t, p, permtree.InChat("c1"), other); got != "ask" {
		t.Fatalf("another model under that answer = %s, want ask", got)
	}
	for _, h := range []permtree.Holder{permtree.Agent("scout"), permtree.Remote("phone"), permtree.Voice} {
		if got := ruling(t, p, h, draw); got != "deny" {
			t.Errorf("%s on image_generate = %s, want deny", h, got)
		}
	}
}

// Putting an older version of an item back replaces what it says now: work_restore asks in a chat and
// for an agent accepted for it, and is off for voice; reading the revisions runs free in a chat, as
// work_list does.
func TestPolicy_WorkRestoreAsksAndHistoryReads(t *testing.T) {
	p := testPerms(t, t.TempDir(), nil)
	if err := p.set(acceptedRule(workspaceKinds(t), "mail", work.ToolRestore, permtree.SourceOwner)); err != nil {
		t.Fatal(err)
	}
	restore := gate.Action{Tool: work.ToolRestore, Kind: work.ToolRestore}
	for h, want := range map[permtree.Holder]string{
		permtree.InChat("c1"):   "ask",
		permtree.Agent("mail"):  "ask",
		permtree.Agent("other"): "deny",
		permtree.Voice:          "deny",
	} {
		if got := ruling(t, p, h, restore); got != want {
			t.Errorf("%s on work_restore = %s, want %s", h, got, want)
		}
	}
	if got := ruling(t, p, permtree.InChat("c1"), gate.Action{Tool: work.ToolHistory, Kind: work.ToolHistory}); got != "allow" {
		t.Errorf("a chat on work_history = %s, want allow", got)
	}
}

// The show tools' note is in a prompt exactly when the show tools are offered: in a chat, in an agent
// once its request for them is accepted, and nowhere when they are off (no show limits: not built).
func TestPrompt_ShowNoteFollowsTheOfferedTools(t *testing.T) {
	shown, err := show.Tools(show.DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	withShow, err := agentkit.NewToolSet(append(shown, stubTool(t, "file_read"))...)
	if err != nil {
		t.Fatal(err)
	}
	withoutShow, err := agentkit.NewToolSet(stubTool(t, "file_read"))
	if err != nil {
		t.Fatal(err)
	}
	p := testPerms(t, t.TempDir(), nil)
	noted := func(base agentkit.ToolSet, h permtree.Holder) bool {
		t.Helper()
		cage, err := p.cage(&snapshot{base: base, extra: agentkit.ToolSet{}}, h)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Contains(composePrompt("PERSONA", nil, cage), "<show>")
	}
	for name, tc := range map[string]struct {
		base agentkit.ToolSet
		h    permtree.Holder
		want bool
	}{
		"a chat":                            {withShow, permtree.Chat, true},
		"an agent whose request is pending": {withShow, permtree.Agent("report"), false},
		"a spoken session":                  {withShow, permtree.Voice, false},
		"a chat with the show tools off":    {withoutShow, permtree.Chat, false},
	} {
		if got := noted(tc.base, tc.h); got != tc.want {
			t.Errorf("%s: show note in the prompt = %v, want %v", name, got, tc.want)
		}
	}
	for _, tool := range show.Names() {
		if err := p.set(acceptedRule(workspaceKinds(t), "report", tool, permtree.SourceOwner)); err != nil {
			t.Fatal(err)
		}
	}
	if !noted(withShow, permtree.Agent("report")) {
		t.Error("an agent accepted for the show tools has no show note in its prompt")
	}
}

// A plugin's own column reaches what its manifest uses and the profile fields it declares, Off until
// granted; a view shows every other place as beyond it, so nobody is offered a cell that decides nothing.
func TestPolicy_APluginsColumnReachesWhatItDeclares(t *testing.T) {
	p := testPerms(t, t.TempDir(), func(b *layerBuilder) {
		b.profileNodes()
		b.plugin("weather", "forecast", "weather_forecast", "", false)
		b.pluginUses("weather", []string{"http_read"}, nil)
		b.pluginProfile("weather", []profile.Field{profile.FieldPlaces})
	})
	h := permtree.Extension("weather")
	v := p.cur.Load().tree.View([]permtree.Holder{h}, time.Now())
	beyond := map[string]bool{}
	var walk func(rows []permtree.ViewRow)
	walk = func(rows []permtree.ViewRow) {
		for _, r := range rows {
			if r.Kind != "target" {
				beyond[r.ID] = r.Cells[0].Beyond
			}
			walk(r.Children)
		}
	}
	walk(v.Groups)
	for node, want := range map[string]bool{
		"builtin/http_read":              false,
		profileNode(profile.FieldPlaces): false,
		"builtin/http_write":             true,
		profileNode(profile.Fields[0]):   profile.Fields[0] != profile.FieldPlaces,
		"plugin/weather/forecast":        true,
	} {
		if got, ok := beyond[node]; !ok || got != want {
			t.Errorf("%s: beyond = %v (listed %v), want %v", node, got, ok, want)
		}
	}
	if c := p.cur.Load().tree.Decide(h, profileNode(profile.FieldPlaces), nil, time.Now()); c != permtree.Off {
		t.Errorf("a declared field nobody granted = %s, want off", c)
	}
}

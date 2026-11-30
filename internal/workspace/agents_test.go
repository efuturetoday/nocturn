package workspace_test

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/agent"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// recordingApprover implements gate.Approver: it records that it was asked and returns a fixed
// verdict. It stands in for the out-of-band human (the phone) so a test can prove a guarded firing
// reaches an approver — where a strict firing has none.
type recordingApprover struct {
	mu       sync.Mutex
	asked    bool
	approve  bool
	remember gate.Grant
}

var _ gate.Approver = (*recordingApprover)(nil)

func (r *recordingApprover) Ask(_ context.Context, _ gate.Action, _ gate.Recall, _ []gate.Grant) (bool, gate.Grant, gate.Recall, error) {
	r.mu.Lock()
	r.asked = true
	r.mu.Unlock()
	return r.approve, r.remember, gate.RecallNever, nil
}

func (r *recordingApprover) wasAsked() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.asked
}

// openWSApprover opens a workspace rooted at dir with the given LLM and out-of-band approver.
func openWSApprover(t *testing.T, llm agentkit.LLM, dir string, appr gate.Approver) *workspace.Workspace {
	t.Helper()
	h := workspace.Host{LLM: llm, Approver: appr, Log: slog.New(slog.DiscardHandler)}
	w, err := workspace.Open(h, "test", dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(w.Close)
	return w
}

// writeGuardedAgent declares a guarded agent (autonomy: guarded) with the given cage under dir.
func writeGuardedAgent(t *testing.T, dir, name string, tools []string) {
	t.Helper()
	adir := filepath.Join(dir, "agents", name)
	if err := os.MkdirAll(adir, 0o700); err != nil {
		t.Fatalf("mkdir agent: %v", err)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "---\nname: %s\nautonomy: guarded\n", name)
	if len(tools) > 0 {
		b.WriteString("tools:\n")
		for _, tl := range tools {
			fmt.Fprintf(&b, "  - %s\n", tl)
		}
	}
	fmt.Fprintf(&b, "---\nYou are %s.\n", name)
	if err := os.WriteFile(filepath.Join(adir, "agent.md"), []byte(b.String()), 0o600); err != nil {
		t.Fatalf("write agent.md: %v", err)
	}
}

// fireAndAnswer fires an agent and waits for its run to persist, returning the run's final assistant
// message. FireAgent is fire-and-forget (the run streams through the agent manager like any chat), so
// the test polls the persisted transcript rather than a returned answer.
func fireAndAnswer(t *testing.T, w *workspace.Workspace, name, task string) string {
	t.Helper()
	id, err := w.FireAgent(t.Context(), name, agentkit.Input{Context: task})
	if err != nil {
		t.Fatalf("FireAgent: %v", err)
	}
	var answer string
	if !eventually(func() bool {
		msgs, _ := w.Chats().Agent().Transcript(id)
		if len(msgs) == 0 {
			return false
		}
		last := msgs[len(msgs)-1]
		if last.Role != agentkit.RoleAssistant || last.Content == "" {
			return false
		}
		answer = last.Content
		return true
	}) {
		t.Fatal("agent run did not persist a final answer")
	}
	return answer
}

// TestFireAgent_UnknownAgent_Error: firing a name that isn't declared is an error, not a silent run.
func TestFireAgent_UnknownAgent_Error(t *testing.T) {
	w := openWS(t, fakeLLM{})
	if _, err := w.FireAgent(t.Context(), "nope", agentkit.Input{Context: "task"}); err == nil {
		t.Fatal("FireAgent on an unknown agent must error")
	}
}

// TestFireAgent_PersistsToAgentStore: a fired run streams through the agent manager and persists its
// transcript to the AGENT store (source agent), not the user one, with Meta.Agent set to the owner.
func TestFireAgent_PersistsToAgentStore(t *testing.T) {
	dir := t.TempDir()
	writeAgent(t, dir, "helper", nil)
	w := openWSDir(t, answerLLM{text: "the answer"}, dir)

	if got := fireAndAnswer(t, w, "helper", "do the thing"); got != "the answer" {
		t.Errorf("answer = %q, want %q", got, "the answer")
	}

	runs, err := w.Chats().Agent().List()
	if err != nil {
		t.Fatalf("AgentRuns: %v", err)
	}
	if len(runs) != 1 {
		t.Fatalf("agent runs = %d, want 1 persisted transcript", len(runs))
	}
	if runs[0].Agent != "helper" {
		t.Errorf("run Meta.Agent = %q, want %q (the owning agent)", runs[0].Agent, "helper")
	}
	// The run landed in the agent store, and nothing leaked into the user store.
	if users, _ := w.Chats().User().List(); len(users) != 0 {
		t.Errorf("user store = %d chats, want 0 (an agent run must not persist there)", len(users))
	}
}

// TestFireAgent_MigratedStrict_HasNoAskingTool: an agent that was strict before the tree (no
// autonomy:) had nobody to ask, so what it asked for is Off in its column after the migration: not
// offered, and the approver never consulted.
func TestFireAgent_MigratedStrict_HasNoAskingTool(t *testing.T) {
	dir := t.TempDir()
	writeAgent(t, dir, "neta", []string{"dns_resolve", "time_now"}) // dns_resolve asks unattended
	appr := &recordingApprover{approve: true}
	w := openWSApprover(t, toolCallerLLM{}, dir, appr)

	if answer := fireAndAnswer(t, w, "neta", "call:dns_resolve"); !strings.Contains(answer, "unknown tool") {
		t.Errorf("answer = %q, want the tool not offered", answer)
	}
	if appr.wasAsked() {
		t.Error("a strict agent's run consulted the approver")
	}
	if answer := fireAndAnswer(t, w, "neta", "call:time_now"); strings.Contains(answer, "unknown") || strings.Contains(answer, "denied") {
		t.Errorf("answer = %q, want time_now, which ran free unattended, to run", answer)
	}
}

// TestFireAgent_MigratedGuarded_AsksOutOfBand: a guarded agent's Ask cells ask the workspace's
// out-of-band approver. Here the approver declines, so the action is refused — but it was ASKED.
func TestFireAgent_MigratedGuarded_AsksOutOfBand(t *testing.T) {
	dir := t.TempDir()
	writeGuardedAgent(t, dir, "neta", []string{"dns_resolve"})
	appr := &recordingApprover{approve: false}
	w := openWSApprover(t, toolCallerLLM{}, dir, appr)

	answer := fireAndAnswer(t, w, "neta", "call:dns_resolve")
	if !appr.wasAsked() {
		t.Error("an agent's Ask cell must reach the approver (out-of-band HITL)")
	}
	if !strings.Contains(answer, "denied") {
		t.Errorf("answer = %q, want the declined-by-human denial", answer)
	}
}

// TestAgent_RequestIsNotAcceptedByItself: an agent declared after the workspace has its tree asks
// for its tools and has none of them until the owner accepts; accepting gives it what it asked for,
// with its Kind's unattended cell, and nothing else.
func TestAgent_RequestIsNotAcceptedByItself(t *testing.T) {
	dir := t.TempDir()
	w := openWSApprover(t, toolCallerLLM{}, dir, &recordingApprover{approve: true})
	writeAgent(t, dir, "late", []string{"time_now", "dns_resolve"})
	if err := w.Reload(); err != nil {
		t.Fatal(err)
	}
	if answer := fireAndAnswer(t, w, "late", "call:time_now"); !strings.Contains(answer, "unknown tool") {
		t.Fatalf("an unaccepted tool ran: %q", answer)
	}
	acc, err := w.AgentAccess("late")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(acc.Pending, ",") != "dns_resolve,time_now" || len(acc.Accepted) != 0 {
		t.Fatalf("access before accepting = %+v", acc)
	}

	if _, err := w.AcceptAgent("late", nil); err != nil {
		t.Fatal(err)
	}
	if answer := fireAndAnswer(t, w, "late", "call:time_now"); strings.Contains(answer, "unknown") {
		t.Fatalf("an accepted tool is not offered: %q", answer)
	}
	acc, err = w.AgentAccess("late")
	if err != nil {
		t.Fatal(err)
	}
	if len(acc.Pending) != 0 || acc.Accepted["time_now"].String() != "allow" || acc.Accepted["dns_resolve"].String() != "ask" || !acc.Asks() {
		t.Fatalf("access after accepting = %+v", acc)
	}
	if answer := fireAndAnswer(t, w, "late", "call:file_write"); !strings.Contains(answer, "unknown tool") {
		t.Fatalf("a tool nobody requested is offered: %q", answer)
	}
}

// TestFireAgent_CageIsAgentFilteredToolset: the firing's toolset is the workspace set filtered to the
// agent's declared tools — a call outside the cage is unreachable ("unknown tool"), an in-cage call
// runs.
func TestFireAgent_CageIsAgentFilteredToolset(t *testing.T) {
	dir := t.TempDir()
	writeAgent(t, dir, "caged", []string{"time_now"}) // cage = {time_now}; time_now is ungated
	w := openWSDir(t, toolCallerLLM{}, dir)

	// Out of cage: dns_resolve is filtered out, so the toolset reports it unknown.
	if out := fireAndAnswer(t, w, "caged", "call:dns_resolve"); !strings.Contains(out, "unknown") {
		t.Errorf("out-of-cage answer = %q, want an 'unknown tool' result (cage must exclude it)", out)
	}
	// In cage: time_now is reachable and returns a real result, not an unknown-tool error.
	if in := fireAndAnswer(t, w, "caged", "call:time_now"); strings.Contains(in, "unknown") {
		t.Errorf("in-cage answer = %q, want the tool to run (it is inside the cage)", in)
	}
}

// TestFireAgent_OrphanedRun_ReadOnlyRuntime: a persisted run whose agent was deleted (and the daemon
// restarted) reopens under the read-only runtime — its transcript loads, but it has no tools, so a
// resubmitted tool call is unknown (it cannot act). Proves the resolver's fallback.
func TestFireAgent_OrphanedRun_ReadOnlyRuntime(t *testing.T) {
	dir := t.TempDir()
	writeAgent(t, dir, "gone", []string{"time_now"})
	w := openWSDir(t, toolCallerLLM{}, dir)

	// Fire once so a run persists with Meta.Agent = "gone".
	id, err := w.FireAgent(t.Context(), "gone", agentkit.Input{Context: "call:time_now"})
	if err != nil {
		t.Fatalf("FireAgent: %v", err)
	}
	if !eventually(func() bool {
		msgs, _ := w.Chats().Agent().Transcript(id)
		return len(msgs) > 0
	}) {
		t.Fatal("run did not persist")
	}

	// Delete the declaration and reopen the workspace (as a restart would): the run is still in the
	// agent store, but "gone" is no longer a known agent, so the resolver falls back to read-only.
	if err := os.RemoveAll(filepath.Join(dir, "agents", "gone")); err != nil {
		t.Fatal(err)
	}
	w2 := openWSDir(t, toolCallerLLM{}, dir)
	w2.Chats().Agent().Submit(id, agentkit.Input{Text: "call:time_now"})
	if !eventually(func() bool {
		msgs, _ := w2.Chats().Agent().Transcript(id)
		last := msgs[len(msgs)-1]
		return last.Role == agentkit.RoleAssistant && strings.Contains(last.Content, "unknown")
	}) {
		t.Error("an orphaned run must reopen under the read-only runtime (no tools)")
	}
}

// TestWorkspace_Close_StopsBackgroundWork proves Close ends what StartAgents owns.
//
// It matters because a workspace can now be deleted while the process lives on. Before this, Close
// stopped the chat managers and left the cron scheduler and the document reconcile running against a
// directory on its way to the trash — invisible while the only caller was daemon shutdown, and a
// leaked goroutine per deleted workspace afterwards.
func TestWorkspace_Close_StopsBackgroundWork(t *testing.T) {
	w := openWS(t, fakeLLM{})

	done := make(chan struct{})
	go func() {
		defer close(done)
		w.StartAgents(context.Background())
	}()

	// No synchronisation before Close on purpose: whichever wins, StartAgents must end. Close cancels
	// a registered scheduler, and the latch it sets makes a StartAgents that has not registered yet
	// return without starting. The daemon starts these in goroutines, so this interleaving is ordinary.
	w.Close()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("StartAgents still running 5s after Close")
	}
}

// TestWorkspace_Close_Idempotent proves Close tolerates being called twice — the registry calls it on
// delete and the daemon calls it again on shutdown, and neither knows about the other.
func TestWorkspace_Close_Idempotent(t *testing.T) {
	w := openWS(t, fakeLLM{})
	w.Close()
	w.Close() // must not panic
}

// blockedLLM answers a turn only when release is closed, and fails it when the turn is cancelled: a run
// that stays in progress for as long as a test wants.
type blockedLLM struct{ release <-chan struct{} }

func (l blockedLLM) Next(ctx context.Context, _ []agentkit.Message, _ []agentkit.ToolSpec) (agentkit.Step, error) {
	select {
	case <-l.release:
		return agentkit.Step{Answer: "done"}, nil
	case <-ctx.Done():
		return agentkit.Step{}, ctx.Err()
	}
}

// An agent that never ran has no state; a running run is listed as running, stopping it ends the run
// with the cancellation as its outcome, and a finished run is what the agent last did.
func TestAgentStates_RunningStopAndLast(t *testing.T) {
	dir := t.TempDir()
	writeAgent(t, dir, "helper", nil)
	writeAgent(t, dir, "idle", nil)
	release := make(chan struct{})
	w := openWSDir(t, blockedLLM{release}, dir)

	if got := w.AgentStates(); len(got) != 0 {
		t.Fatalf("states = %+v before anything ran", got)
	}
	id, err := w.FireAgent(t.Context(), "helper", agentkit.Input{Context: "go"})
	if err != nil {
		t.Fatal(err)
	}
	if !eventually(func() bool { return len(w.AgentStates()["helper"].Running) == 1 }) {
		t.Fatalf("states = %+v, want the run in progress", w.AgentStates())
	}
	if got := w.AgentStates()["helper"]; got.Running[0] != id || got.Last != nil {
		t.Errorf("helper = %+v, want run %s and no last yet", got, id)
	}
	if _, ok := w.AgentStates()["idle"]; ok {
		t.Error("an agent that never ran has a state")
	}

	// Stop only lands once the turn has started (the manager's own comment on Cancel); retry until it ends.
	if !eventually(func() bool {
		n, err := w.StopAgent("helper")
		return err == nil && n >= 0 && len(w.AgentStates()["helper"].Running) == 0 && w.AgentStates()["helper"].Last != nil
	}) {
		t.Fatalf("the run did not stop: %+v", w.AgentStates())
	}
	last := w.AgentStates()["helper"].Last
	if last.ID != id || last.Err == "" {
		t.Errorf("last = %+v, want run %s with the cancellation as its outcome", last, id)
	}
	close(release)

	if _, err := w.StopAgent("nope"); err == nil {
		t.Error("stopping an agent that is not declared must be an error")
	}
	if n, err := w.StopAgent("idle"); err != nil || n != 0 {
		t.Errorf("stopping an idle agent = %d, %v, want 0, nil", n, err)
	}
}

// The request shows the cell accepting would give each tool, and the owner may accept some other cell
// for any of them: an off refuses a tool for good (no longer pending), a tool nobody requested is no
// part of the request, and a refused acceptance stores nothing.
func TestAgent_AcceptTakesTheOwnersCells(t *testing.T) {
	dir := t.TempDir()
	w := openWSDir(t, fakeLLM{}, dir)
	writeAgent(t, dir, "late", []string{"time_now", "dns_resolve", "file_write"}) // declared after the first open: a request
	if err := w.Reload(); err != nil {
		t.Fatal(err)
	}

	acc, err := w.AgentAccess("late")
	if err != nil {
		t.Fatal(err)
	}
	if acc.Proposed["time_now"] != permtree.Allow || acc.Proposed["dns_resolve"] != permtree.Ask {
		t.Fatalf("proposed = %v, want the Kinds' unattended cells", acc.Proposed)
	}

	for _, bad := range []map[string]permtree.Cell{
		{"file_read": permtree.Allow}, // not requested
		{"time_now": permtree.Unset},  // not a cell
	} {
		if _, err := w.AcceptAgent("late", bad); err == nil {
			t.Errorf("AcceptAgent(%v) accepted what it should refuse", bad)
		}
	}
	if acc, _ = w.AgentAccess("late"); len(acc.Accepted) != 0 {
		t.Fatalf("a refused acceptance stored %v", acc.Accepted)
	}

	rules, err := w.AcceptAgent("late", map[string]permtree.Cell{"time_now": permtree.Ask, "dns_resolve": permtree.Off, "file_write": permtree.Allow})
	if err != nil {
		t.Fatal(err)
	}
	byNode := map[string]permtree.Rule{}
	for _, r := range rules {
		byNode[r.Node] = r
	}
	if r := byNode["builtin/file_write"]; r.Cell != permtree.Allow || r.Target != "*" {
		t.Errorf("file_write = %+v, want allow on the explicit *", r)
	}
	if r := byNode["builtin/dns_resolve"]; r.Cell != permtree.Off || r.Target != "" {
		t.Errorf("dns_resolve = %+v, want off", r)
	}
	acc, _ = w.AgentAccess("late")
	if len(acc.Pending) != 0 || acc.Accepted["time_now"] != permtree.Ask || acc.Accepted["dns_resolve"] != permtree.Off {
		t.Errorf("access after accepting = %+v", acc)
	}
}

// A run's task is its first message's context, for the model: the run says what started it, and
// nobody is shown as having said the task.
func TestFireAgent_TheTaskIsTheRunsContextNotItsWords(t *testing.T) {
	dir := t.TempDir()
	writeAgent(t, dir, "helper", nil)
	w := openWithAttachments(t, echoLLM{}, dir)
	id, err := w.FireAgent(t.Context(), "helper", agentkit.Input{ContextLabel: agent.StartedBy("by you")})
	if err != nil {
		t.Fatal(err)
	}
	var msgs []agentkit.Message
	if !eventually(func() bool { msgs, _ = w.Chats().Agent().Transcript(id); return len(msgs) >= 2 }) {
		t.Fatal("the run's turn did not land")
	}
	if first := msgs[0]; first.Content != "" || first.Context != "Run now." || first.ContextLabel != "Started · by you" {
		t.Errorf("first message = %q, context %q, label %q; want no words, the default task as context, how it started", first.Content, first.Context, first.ContextLabel)
	}
	if answer := msgs[len(msgs)-1].Content; answer != "images=0 Run now." {
		t.Errorf("the model was sent %q, want the task as it always was", answer)
	}
	if l, _ := w.Chats().Agent().List(); len(l) != 1 || l[0].Name != "Started · by you" {
		t.Errorf("runs = %+v, want the run named by how it started", l)
	}
}

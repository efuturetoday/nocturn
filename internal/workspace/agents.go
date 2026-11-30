package workspace

import (
	"context"
	"fmt"
	"strings"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/runtime"
	"github.com/efuturetoday/nocturn/internal/agent"
	"github.com/efuturetoday/nocturn/internal/chat"
	"github.com/efuturetoday/nocturn/internal/knowledge"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/wake"
	"github.com/efuturetoday/nocturn/internal/work"
)

// sessionRouter resolves a chat id to the manager that owns it, so a fired wake re-opens a run in the
// right store: an agent run (Meta.Agent set) reopens in the agent manager (its own runtime + store),
// any other id in the user manager. It satisfies wake.Sessions (Open by id).
type sessionRouter struct {
	user, agent *chat.Manager
	agentStore  *chat.Store
}

var _ wake.Sessions = sessionRouter{}

func (r sessionRouter) Open(id string) *agentkit.Session {
	if r.agentStore.OwnerOf(id) != "" {
		return r.agent.Open(id)
	}
	return r.user.Open(id)
}

// maxAgentRuns caps how many past runs each agent keeps. Runs are an audit tail (see them in the app),
// not a permanent archive: a cron agent fires forever, so without a cap the agent store grows without
// bound (seen in the wild at thousands of runs). Applied per agent, on every fire and once at Open.
const maxAgentRuns = 50

// defaultTask is what a run is triggered with when the caller names no task. An agent's WORK is its
// instructions, which are its system prompt; the task is only the message that sets it going, and
// most callers have nothing to add to it.
//
// It is not merely a nicety. An empty task becomes an empty user message, and a provider rejects
// that outright — "400: messages.1: Invalid input" — so every run fired without one died before it
// began, with the reason buried in an error the UI truncated.
//
// The task is the run's first message's Context, for the model, and not words anyone said: a surface
// shows its ContextLabel (agent.StartedBy) in its place.
const defaultTask = "Run now."

// Agents returns the workspace's declared agents, sorted by name.
func (w *Workspace) Agents() []agent.Agent { return w.snapshot().agents.All() }

// Knowledge is this workspace's document store, or nil when no embedder is configured. The CLI uses
// it to index and report without opening a session.
func (w *Workspace) Knowledge() *knowledge.Store { return w.knowledge }

// agentRuntime builds the runtime one declared agent's runs spin under: its cage, read from its
// column of the permission tree when a turn starts; its instructions as the system prompt; its
// budget; and the workspace's out-of-band approver, which its Ask cells reach. Its model and effort
// are not here: FireAgent stamps them into the run, whose settings every turn reads. An agent with no
// Ask cell asks nobody; with no device wired, an ask is refused. Every call of the run is decided for
// the agent's holder, never the chat's. It bakes no store: the agent manager adds the per-run store
// on Session.
func (w durable) agentRuntime(a agent.Agent) *runtime.Runtime {
	budget := turnTimeout
	if a.Budget > 0 {
		budget = a.Budget
	}
	h := permtree.Agent(a.Name)
	cage := func() agentkit.ToolSet {
		c, err := w.cage(h)
		if err != nil {
			w.log.Error("agent cage", "agent", a.Name, "err", err)
			return agentkit.ToolSet{}
		}
		return c
	}
	return runtime.New(w.llm,
		runtime.WithToolsFunc(cage),
		runtime.WithContext(func(ctx context.Context) context.Context { return permtree.WithHolder(ctx, h) }),
		runtime.WithGate(w.perms, w.perms, w.approver),
		// A call parked as a draft ends with the note that says so, not as a failure.
		runtime.WithResultFilter(work.ParkedResult(w.sec.scanner.RedactResult)),
		runtime.WithGateLogger(agentkit.SlogLogger(w.log)),
		runtime.WithSession(
			// The agent's own instructions plus the live memory index, scoped to its cage — so a cron
			// agent firing at 6am has the same picture of the user as the evening chat — and the work
			// items assigned to it.
			agentkit.WithSystemFunc(func() string {
				offered := cage()
				has := hasTool(offered)
				return withProfile(composePrompt(a.Instructions, w.mem, offered), w.household, has) + workPrompt(w.work, has, h)
			}),
			agentkit.WithTimeout(budget),
			agentkit.WithLogger(agentkit.SlogLogger(w.log)),
		),
		runtime.WithSession(w.media...),
	)
}

// FireAgent starts the named agent's run over start and returns the run's id. start's Context is the
// task, its ContextLabel what set the run going (agent.StartedBy), its Text what someone said, if
// anyone did; with neither text nor task the task is defaultTask. The run is a first-class chat in the agent manager: it streams live, persists its
// transcript to the agent store, and is openable by its id — a notify or reminder it sets carries
// provenance back to it. It is fire-and-forget (the run outlives the caller on the manager's
// background ctx); ctx is only used to reject a call once the daemon is shutting down. The run's
// authority is its column of the permission tree (agentRuntime).
func (w *Workspace) FireAgent(ctx context.Context, name string, start agentkit.Input) (string, error) {
	a, ok := w.snapshot().agents.Get(name)
	if !ok {
		return "", fmt.Errorf("workspace %q: no agent %q", w.name, name)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	// Defaulted HERE rather than in each caller, because every path into a run goes through this one
	// function: the terminal, the WebSocket surface and the scheduler. A guard in one of them is a
	// guard the other two do not have.
	if strings.TrimSpace(start.Text) == "" && strings.TrimSpace(start.Context) == "" {
		start.Context = defaultTask
	}
	id := chat.NewID()
	w.log.With("component", "agent").Info("firing agent", "agent", name, "run", id)
	w.chats.agent.Fire(id, name, chat.Settings{Model: a.Model, Effort: a.Effort}, start)
	// Bound this agent's run history: the fresh run (just stamped, newest) is kept; older ones past the
	// cap are dropped. Best-effort — a prune failure must not fail the fire.
	if n, err := w.chats.agentStore.PruneAgent(name, maxAgentRuns); err != nil {
		w.log.Warn("pruning agent runs failed", "agent", name, "err", err)
	} else if n > 0 {
		w.log.Info("pruned old agent runs", "agent", name, "deleted", n, "keep", maxAgentRuns)
	}
	return id, nil
}

// pruneAgentRuns caps every agent's run history to maxAgentRuns at Open — including runs whose agent
// was since deleted (their files would otherwise linger forever). It bounds an existing backlog once,
// then FireAgent keeps each agent bounded from there.
func (w *Workspace) pruneAgentRuns() {
	metas, err := w.chats.agentStore.Metas()
	if err != nil {
		w.log.Warn("listing agent runs to prune failed", "err", err)
		return
	}
	owners := map[string]struct{}{}
	for _, m := range metas {
		if m.Agent != "" {
			owners[m.Agent] = struct{}{}
		}
	}
	total := 0
	for owner := range owners {
		n, err := w.chats.agentStore.PruneAgent(owner, maxAgentRuns)
		if err != nil {
			w.log.Warn("pruning agent runs failed", "agent", owner, "err", err)
			continue
		}
		total += n
	}
	if total > 0 {
		w.log.Info("pruned agent runs at startup", "deleted", total, "keepPerAgent", maxAgentRuns)
	}
}

// AgentState is what an agent's runs say right now: the ones in progress and how the last finished
// one went. It is read from the agent store, so it survives a restart as far as the runs do.
type AgentState struct {
	// Running are the ids of the agent's runs whose turn is in progress.
	Running []string
	// Last is the newest run that is not in progress, nil when there is none.
	Last *chat.Meta
}

// AgentStates is the state of every agent that has runs, by name; an agent that never ran is absent.
func (w *Workspace) AgentStates() map[string]AgentState {
	metas, err := w.chats.agentStore.Metas() // newest first
	if err != nil {
		w.log.Warn("listing agent runs failed", "err", err)
		return nil
	}
	running := map[string]bool{}
	for _, id := range w.chats.agent.Running() {
		running[id] = true
	}
	out := map[string]AgentState{}
	for _, m := range metas {
		if m.Agent == "" {
			continue
		}
		st := out[m.Agent]
		switch {
		case running[m.ID]:
			st.Running = append(st.Running, m.ID)
		case st.Last == nil:
			st.Last = &m
		}
		out[m.Agent] = st
	}
	return out
}

// StopAgent aborts the turns of the named agent's running runs and returns how many it stopped. The
// runs stay: each ends with the cancellation as its outcome, and the agent runs again when it next
// fires.
func (w *Workspace) StopAgent(name string) (int, error) {
	if _, ok := w.snapshot().agents.Get(name); !ok {
		return 0, fmt.Errorf("workspace %q: no agent %q", w.name, name)
	}
	stopped := 0
	for _, id := range w.AgentStates()[name].Running {
		w.chats.agent.Cancel(id)
		stopped++
	}
	if stopped > 0 {
		w.log.With("component", "agent").Info("stopping agent", "agent", name, "runs", stopped)
	}
	return stopped, nil
}

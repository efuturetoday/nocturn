package view

import (
	"cmp"
	"slices"
	"time"

	"github.com/efuturetoday/nocturn/internal/agent"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// Agent is one declared agent: its identity, schedule, what it asks for and what of that it has. Its
// instructions (the system prompt) are deliberately not here; a roster is a picker, not an editor.
type Agent struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	When        string   `json:"when,omitempty"` // cron; "" = manual only
	Tools       []string `json:"tools,omitempty"`
	// Asks says one of the tools it was given asks a person, out of band, when an unattended run
	// reaches it; an agent without one never asks anybody. It is the one security fact of an agent.
	Asks bool `json:"asks"`
	// Pending is what its tools: asks for and was not given: off until the owner accepts it.
	Pending  []string `json:"pending,omitempty"`
	Model    string   `json:"model,omitempty"`    // the model preset its runs ask for; "" = the default
	Effort   Effort   `json:"effort,omitempty"`   // reasoning effort
	BudgetMs int64    `json:"budgetMs,omitempty"` // per-run wall-clock; 0 = workspace default
	// Running says a run of it is in progress, RunID which (the newest when several are).
	Running bool   `json:"running,omitempty"`
	RunID   string `json:"runId,omitempty"`
	// Next is when its schedule fires next; absent for an agent that runs only when fired by hand.
	Next time.Time `json:"next,omitzero"`
	// Last is the newest run that is not in progress; absent for an agent that never ran.
	Last *AgentRun `json:"last,omitempty"`
}

// AgentRun is how an agent's last finished run went: which run it was, when it ended, and the error
// it ended in ("" = it ended well).
type AgentRun struct {
	ID  string    `json:"id"`
	At  time.Time `json:"at"`
	Err string    `json:"err,omitempty"`
}

// Agents is the declared agents, [] when there are none, with where each stands at now: running,
// next due, how it last went.
func Agents(r Staffed, now time.Time) []Agent {
	states := r.AgentStates()
	return items(r.Agents(), func(a agent.Agent) Agent {
		v := Agent{
			Name:        a.Name,
			Description: a.Description,
			When:        a.When,
			Tools:       a.Tools,
			Model:       a.Model,
			Effort:      Effort(a.Effort),
			BudgetMs:    a.Budget.Milliseconds(),
		}
		if acc, err := r.AgentAccess(a.Name); err == nil {
			v.Asks, v.Pending = acc.Asks(), acc.Pending
		}
		v.Next, _ = agent.NextRun(a.When, now)
		st := states[a.Name]
		if n := len(st.Running); n > 0 {
			v.Running, v.RunID = true, st.Running[0]
		}
		if st.Last != nil {
			v.Last = &AgentRun{ID: st.Last.ID, At: st.Last.Updated, Err: st.Last.Err}
		}
		return v
	})
}

// AgentRequest is what an agent's tools: asks for beside what its column of the permission tree holds,
// for the owner to accept, change or refuse.
type AgentRequest struct {
	Agent string `json:"agent"`
	// Tools are the built-in tools it requested or holds a cell for, by name.
	Tools []AgentRequestTool `json:"tools"`
}

// AgentRequestTool is one tool of an agent's request.
type AgentRequestTool struct {
	Tool string `json:"tool"`
	// Requested says its tools: asks for the tool.
	Requested bool `json:"requested,omitempty"`
	// Proposed is the cell accepting the request would give it, what its Kind gives an unwatched run;
	// absent for a tool that was not requested.
	Proposed Cell `json:"proposed,omitempty"`
	// Has is the cell its column holds for it; absent when it holds none.
	Has Cell `json:"has,omitempty"`
	// Pending says it is requested and holds no cell yet: off until the owner accepts.
	Pending bool `json:"pending,omitempty"`
}

// AgentRequestOf is the request view of an agent's access.
func AgentRequestOf(acc workspace.AgentAccess) AgentRequest {
	names := slices.Clone(acc.Requested)
	for name := range acc.Accepted {
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	slices.SortFunc(names, cmp.Compare[string])
	out := AgentRequest{Agent: acc.Agent, Tools: items(names, func(name string) AgentRequestTool {
		t := AgentRequestTool{Tool: name, Requested: slices.Contains(acc.Requested, name), Pending: slices.Contains(acc.Pending, name)}
		if c, ok := acc.Proposed[name]; ok && t.Requested {
			t.Proposed = Cell(c.String())
		}
		if c, ok := acc.Accepted[name]; ok {
			t.Has = Cell(c.String())
		}
		return t
	})}
	return out
}

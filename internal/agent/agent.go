// Package agent is the declaration layer for autonomous assistants: the Agent type, discovery of
// agent.md files into an immutable Set, and a cron Scheduler. It depends on nothing from the
// composition layer (no runtime, gate, or chat) — execution (FireAgent) lives in the workspace,
// which injects a fire callback into the Scheduler.
package agent

import (
	"strings"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
)

// StartedBy is the line a run's first message stands as on a surface, its task being the model's
// context and not anyone's words: what set it going, "by you" or "schedule 07:00".
func StartedBy(trigger string) string { return "Started · " + trigger }

// Agent is a declared assistant: a scoped persona that runs on a schedule or on demand. Its Tools are
// a request: what it may do is its column of the workspace's permission tree, which holds nothing
// until the owner accepts the request.
type Agent struct {
	Name         string
	Description  string          // one-line summary for listing/selection
	Instructions string          // the markdown body: the agent's system prompt / task framing
	Tools        []string        // the tools it asks for, as a name filter; empty = a pure reasoner
	When         string          // cron schedule; "" = manual only
	Model        string          // the model preset its runs ask for (internal/models); "" = the default
	Effort       agentkit.Effort // reasoning effort for the agent's runs; "" = the model's default
	Budget       time.Duration   // per-run wall-clock; 0 = the workspace default
	Park         Parking         // what its asks do: wait for the owner, or park as a draft
}

// Parking is whether an agent's ask waits for an answer in memory, as a chat's does, or is parked: the
// call is kept as a draft work item, the run goes on, and the owner's answer comes as a message later.
type Parking int

const (
	// ParkScheduled parks the asks of an agent that runs on a schedule (nobody watches it) and lets a
	// manual one wait: the default.
	ParkScheduled Parking = iota
	// ParkAlways parks every ask.
	ParkAlways
	// ParkNever lets every ask wait.
	ParkNever
)

// Parks reports whether the agent's asks are parked.
func (a Agent) Parks() bool {
	switch a.Park {
	case ParkAlways:
		return true
	case ParkNever:
		return false
	default:
		return a.When != ""
	}
}

// Matches reports whether the agent's tools: asks for toolName. A bare group name ("http") also matches
// its members under any of the separators tool names use: "http_read" (underscore, the agentkit
// convention), "http.read", or "http/get".
func (a Agent) Matches(toolName string) bool {
	for _, t := range a.Tools {
		if t == toolName ||
			strings.HasPrefix(toolName, t+"_") ||
			strings.HasPrefix(toolName, t+".") ||
			strings.HasPrefix(toolName, t+"/") {
			return true
		}
	}
	return false
}

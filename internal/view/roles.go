package view

import (
	"github.com/efuturetoday/nocturn/internal/agent"
	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/chat"
	"github.com/efuturetoday/nocturn/internal/hitl"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/skill"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// What a view reads, one role per thing shown. Each is the few methods its views call, so a view's
// signature says what it depends on, and a test hands it a fake rather than a workspace that needs a
// vault, a network and a disk to open.

// Roster is the declared agents, and what each asked for beside what it has.
type Roster interface {
	Agents() []agent.Agent
	AgentAccess(name string) (workspace.AgentAccess, error)
}

// Asking is the approvals waiting for an answer right now, of every workspace.
type Asking interface {
	Waiting() []hitl.Approval
}

// Joining is the devices asking to join the household.
type Joining interface {
	PendingJoins() []auth.PendingJoin
}

// Runs is an agent store's runs, those in progress, and the read cursor every device shares.
type Runs interface {
	Transcripts
	Running() []string
	MarkRead(id string) error
}

// Staffed is a roster with where its agents stand: which are running and how each last went.
type Staffed interface {
	Roster
	AgentStates() map[string]workspace.AgentState
}

// Installed is what a workspace runs right now: its servers and how they fared, its plugins, its
// skills by name and every tool the model can reach, read from one snapshot.
type Installed interface {
	Inventory() workspace.Inventory
}

// Shelf is every skill on disk, switched off ones included.
type Shelf interface {
	Skills() ([]skill.Entry, error)
}

// Permissions is the rules of the chat columns of a workspace's permission tree.
type Permissions interface {
	ChatRules() []permtree.Rule
}

// Transcripts is one store of chats: a person's, or an agent's runs.
type Transcripts interface {
	List() ([]chat.Meta, error)
}

// Household is the daemon's paired devices and the ones waiting to join.
type Household interface {
	List() []auth.Device
	PendingJoins() []auth.PendingJoin
}

// Named is a workspace as the list of workspaces shows it.
type Named interface {
	Name() string
	Title() string
}

// Inspectable is everything the overview reads to answer "what can this assistant do right now,
// and is any of it broken".
type Inspectable interface {
	Staffed
	Installed
	Name() string
	Memory() string
	MemoryBudget() int
	Documents() (files, chunks int, ok bool)
	DocumentPaths() []string
	Secrets() []string
	VaultLocked() bool
}

var (
	_ Inspectable = (*workspace.Workspace)(nil)
	_ Shelf       = (*workspace.Extensions)(nil)
	_ Permissions = (*workspace.Permissions)(nil)
	_ Named       = (*workspace.Workspace)(nil)
	_ Transcripts = (*chat.Manager)(nil)
	_ Runs        = (*chat.Manager)(nil)
	_ Asking      = (*hitl.Broker)(nil)
	_ Joining     = (*auth.Store)(nil)
	_ Household   = (*auth.Store)(nil)
)

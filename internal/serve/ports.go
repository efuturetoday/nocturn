package serve

import (
	"context"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/agent"
	"github.com/efuturetoday/nocturn/internal/attachment"
	"github.com/efuturetoday/nocturn/internal/inbox"
	"github.com/efuturetoday/nocturn/internal/mail"
	"github.com/efuturetoday/nocturn/internal/mcp"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/profile"
	"github.com/efuturetoday/nocturn/internal/speaker"
	"github.com/efuturetoday/nocturn/internal/ssh"
	"github.com/efuturetoday/nocturn/internal/tools"
	"github.com/efuturetoday/nocturn/internal/voice"
	"github.com/efuturetoday/nocturn/internal/widget"
	"github.com/efuturetoday/nocturn/internal/work"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// What this package needs of a workspace, one role per surface.
//
// A workspace has some fifty methods, most of them for the terminal, for cmd's composition and for
// its own lifecycle. Each surface here names the few it calls, so the rest of the workspace can
// change without this package noticing, and what a handler depends on is in its signature.
// *workspace.Workspace plays every role (asserted at the bottom); cmd builds it and the registry
// hands it out.

// chatStores is the chat domain: a store per kind, and the read cursor.
type chatStores interface {
	Chats() *workspace.Chats
}

// attachmentStore is the images people send into a workspace's chats, nil when the daemon keeps
// none.
type attachmentStore interface {
	Attachments() *attachment.Store
}

// agentRoster is the declared agents, where each stands, the trigger that runs one now and the stop
// that ends it, and what an agent asks for and the owner accepts.
type agentRoster interface {
	Agents() []agent.Agent
	AgentStates() map[string]workspace.AgentState
	AgentAccess(name string) (workspace.AgentAccess, error)
	AcceptAgent(name string, cells map[string]permtree.Cell) ([]permtree.Rule, error)
	FireAgent(ctx context.Context, name string, start agentkit.Input) (string, error)
	StopAgent(name string) (int, error)
}

// standingGrants is the permissions a household has already given, and taking one back.
type standingGrants interface {
	Name() string
	Permissions() *workspace.Permissions
	PermissionView(now time.Time) (permtree.View, error)
}

// trustedHosts is the SSH host keys a workspace trusts, and removing one.
type trustedHosts interface {
	Name() string
	SSHHosts() ([]ssh.HostKey, error)
	SSHLogins() []workspace.SSHLogin
	ForgetSSHHost(host string) (bool, error)
}

// secretSources is the password stores a workspace mirrors into its permission tree (ADR-28): how
// each fares, and adding (or replacing), editing, removing and syncing one.
type secretSources interface {
	Name() string
	SecretSources() ([]workspace.SourceReport, error)
	AddSecretSource(src workspace.SecretSource, creds workspace.SourceCredentials, change workspace.SourceChange) error
	UpdateSecretSource(name string, edit workspace.SourceEdit) (string, error)
	RemoveSecretSource(name string) error
	SyncSecretSource(ctx context.Context, name string) error
}

// secretBinding is the secrets a consumer can be given, and giving one (ADR-28): an MCP server or an
// extension's declared credential takes a secret of the tree by alias, or a new entry of the vault.
type secretBinding interface {
	Name() string
	SecretChoices() []workspace.SecretChoice
	BindCredential(consumer, alias string) error
	CreateVaultSecret(name string, value []byte, meta workspace.VaultSecret) error
}

// notices is what a workspace tells its owner: its inbox, read and marked read.
type notices interface {
	Inbox() *inbox.Box
}

// contents is what a workspace is made of, as the skill, plugin and server lists render it.
type contents interface {
	Name() string
	Inventory() workspace.Inventory
	Extensions() *workspace.Extensions
}

// extensions is changing what a workspace is made of (Workspace.Extensions), and the reload that
// makes a change take effect. One role for skills, plugins, servers and the catalog because they are
// one thing on disk — the extensions tree — and one discovery pass reads all of them back.
type extensions interface {
	contents
	Reload() error
}

// pluginSettings is a plugin's settings and credentials as a device reads and changes them.
type pluginSettings interface {
	PluginSettings(name string) (workspace.PluginSettings, error)
	ConfigurePlugin(name string, change workspace.PluginConfig) (workspace.PluginSettings, error)
}

// workItems is the workspace's work: its items and collections, which a device lists and changes,
// answering a draft (the one way a parked call runs) and talking about an item.
type workItems interface {
	Work() *work.Store
	AnswerWork(ctx context.Context, id string, ans work.Answer) (work.Item, error)
	SayWork(ctx context.Context, id string, in agentkit.Input) (work.Item, error)
	DescribeAttachments(id string, list []mail.Attachment) ([]mail.Described, error)
}

// standingCalls is the widgets and watches (ADR-38): the engine a device lists and uses them through,
// what each asks to call and the owner's acceptance, and the templates the plugins offer, each
// accepted once (ADR-40).
type standingCalls interface {
	Widgets() *widget.Engine
	StandingAccess(name string) (workspace.StandingAccess, error)
	AcceptStanding(name, hash string, cells map[string]permtree.Cell) ([]permtree.Rule, error)
	WidgetTemplates() []workspace.WidgetTemplate
	AcceptDefinition(plugin, id, hash string) ([]permtree.Rule, error)
	RevokeDefinition(plugin, id string) error
}

// installing is installing from the catalog: the extensions tree, its reload, and the templates the
// install review accepted with the plugin.
type installing interface {
	extensions
	standingCalls
}

// householdProfile is the household profile (ADR-39), and which extension may read which of its fields.
type householdProfile interface {
	Profile() *profile.Store
	ProfileAccess() []workspace.ProfileAccess
	GrantProfile(ext string, f profile.Field, allow bool) error
}

// voiceRoom is where a spoken session opens, and the voices it may recognise.
type voiceRoom interface {
	VoiceSessions() *voice.Manager
	Voices() *speaker.Profiles
}

// oauthAccounts is the MCP sign-in orchestrator, nil while the vault is locked.
type oauthAccounts interface {
	Accounts() *mcp.Auth
}

// exposedTools is what a workspace offers remote agents at /mcp, each call asked of a person.
type exposedTools interface {
	Name() string
	RemoteTools(device string) ([]agentkit.ToolSpec, bool)
	CallRemote(ctx context.Context, device, name, args string) (string, error)
}

// mailbox is the workspace's mailbox (ADR-17): its account, setting it up or editing it, checking and
// removing it.
type mailbox interface {
	Name() string
	Mailbox() (workspace.Mailbox, bool, error)
	SetupMailbox(ctx context.Context, s workspace.MailSetup, password []byte) error
	CheckMailbox(ctx context.Context) (int, error)
	RemoveMailbox() error
}

// space is a workspace as the daemon's front-ends reach it by name: the union of the roles their
// commands use, and nothing more. lookup hands out this rather than the workspace itself, so no
// command can reach the workspace's lifecycle, its vault or the views only the terminal shows.
type space interface {
	chatStores
	attachmentStore
	agentRoster
	standingGrants
	trustedHosts
	secretSources
	secretBinding
	mailbox
	notices
	extensions
	pluginSettings
	workItems
	standingCalls
	householdProfile
	voiceRoom
	oauthAccounts
	exposedTools
}

// observed is what attach hangs the daemon's broadcasts on, and the background work it starts once
// they are in place. Not part of space: it is wired once per workspace when it opens, never by a
// command.
type observed interface {
	inboxed
	standingCalls
	householdProfile
	OnStandingChange(fn func(widget.Event))
	OnNotification(fn func(tools.Notification))
	StartAgents(ctx context.Context)
}

var (
	_ space    = (*workspace.Workspace)(nil)
	_ observed = (*workspace.Workspace)(nil)
)

// lookup resolves a workspace by name as a front-end reaches it.
func lookup(spaces *workspace.Registry, name string) (space, bool) {
	w, ok := spaces.Get(name)
	if !ok {
		// Untyped: a nil *Workspace inside a space would not compare equal to nil.
		return nil, false
	}
	return w, true
}

// openSpaces is every open workspace as the front-ends reach it, in the registry's order.
func openSpaces(spaces *workspace.Registry) []space {
	all := spaces.Snapshot()
	out := make([]space, len(all))
	for i, w := range all {
		out[i] = w
	}
	return out
}

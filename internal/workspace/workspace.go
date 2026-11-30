// Package workspace is the composition root per workspace: it bundles the tools, the permission tree
// (what every holder is offered and may do, permissions.json, and the approver), the persona, and the
// chat store and manager
// into one aggregate over a shared Host. The daemon opens every workspace under its root; the
// terminal attaches to one.
//
// A workspace has two halves, and knowing which is which explains the file layout:
//
//   - DURABLE — built once by Open, never rebuilt, because there may only ever be one of it. One
//     vault handle on vault.enc, one timer per reminder and per wake, one chat store, one knowledge
//     index. workspace.go holds the type and Open; lifecycle.go holds what starts and stops around
//     it; secrets.go, permissions.go, notifier.go, voice.go, mcpauth.go hold the pieces.
//   - DERIVED — everything discovery decides: agents, skills, plugins, MCP servers, the mailbox, the
//     toolset they add up to and the runtimes over it. It lives in snapshot.go and is replaced WHOLE
//     by Reload, which is why a workspace can gain a skill, an MCP server or a mailbox without a
//     restart and without cancelling a running turn. tools.go, plugins.go, mcp.go, mailbox.go and
//     prompt.go are what it builds from.
//
// policy.go is deliberately its own file: it is the permission rule, and tightening it is a decision
// rather than a bugfix. migrate.go carries what decided before the tree into it, once.
package workspace

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/agentkit/runtime"
	"github.com/efuturetoday/nocturn/internal/attachment"
	"github.com/efuturetoday/nocturn/internal/chat"
	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/imagegen"
	"github.com/efuturetoday/nocturn/internal/inbox"
	"github.com/efuturetoday/nocturn/internal/kinds"
	"github.com/efuturetoday/nocturn/internal/knowledge"
	"github.com/efuturetoday/nocturn/internal/knowledge/embed"
	"github.com/efuturetoday/nocturn/internal/mail"
	"github.com/efuturetoday/nocturn/internal/mcp"
	"github.com/efuturetoday/nocturn/internal/memory"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/plugin"
	"github.com/efuturetoday/nocturn/internal/profile"
	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/show"
	"github.com/efuturetoday/nocturn/internal/speaker"
	"github.com/efuturetoday/nocturn/internal/ssh"
	"github.com/efuturetoday/nocturn/internal/tools"
	"github.com/efuturetoday/nocturn/internal/turnctx"
	"github.com/efuturetoday/nocturn/internal/voice"
	"github.com/efuturetoday/nocturn/internal/wake"
	"github.com/efuturetoday/nocturn/internal/widget"
	"github.com/efuturetoday/nocturn/internal/work"
)

const turnTimeout = 2 * time.Minute

// DefaultWorkspace is the workspace a fresh install and the terminal always have.
const DefaultWorkspace = "main"

// Host is the process-wide wiring shared by every workspace: the LLM endpoint and the one human
// approver (one device). It grows as more shared services arrive (notify, log, master key).
type Host struct {
	LLM      agentkit.LLM
	Live     agentkit.LiveLLM // duplex speech; nil = no spoken sessions in this process
	Approver gate.Approver
	Master   *secret.Master // root of the per-workspace vault keys (one passphrase); nil = vaults locked
	Notifier tools.Notifier // out-of-band user notification for the notify tool; nil = no notify
	Active   func() bool    // any device in the foreground, for routing proactive messages; nil = none
	// Speaker is the voice-embedding model this process loaded; nil = it cannot recognise anybody,
	// which is the normal case (the terminal chat has no microphone at all). It decides whether the
	// whoami tool exists — see Open.
	Speaker *speaker.Embedder
	// Embed says where to turn text into vectors. Unconfigured = this process cannot search
	// documents, and knowledge_search then does not exist rather than existing and failing.
	Embed embed.Config
	// Attachments is what one image and one message may hold. The zero value keeps no images at all:
	// the workspace has no attachment store and a message carrying one is refused.
	Attachments attachment.Limits
	// HistoryImages is how many images of earlier messages a turn sends the model (agentkit.WithMedia).
	HistoryImages int
	// Painter makes pictures with ImageModel, the owner's image model (models.Settings.ImageModel).
	// Nil = this process makes none, and the image tools do not exist; they need the attachment store
	// too, which keeps what they make.
	Painter    imagegen.Painter
	ImageModel imagegen.Model
	// SSH bounds a command ssh_exec runs: its timeout and how much of its output comes back. A zero
	// field is the ssh package's default.
	SSH ssh.Limits
	// Show is how large a block the show tools may put into a transcript (ADR-33). The zero value
	// offers no show tools at all.
	Show show.Limits
	// RemoteDevices lists the paired devices that call tools as remote agents (ADR-25): their columns
	// of the permission tree are shown before anything is set for them, and mcp-server.json is carried
	// into them once. Nil means this process does not know its devices, and the file is left for one
	// that does.
	RemoteDevices func() []string
	Log           *slog.Logger
}

// Workspace is one isolated stack: its own tools, grants, persona, and chats over the Host.
//
// It has two halves, and the line between them is the one question that decides everything about
// reloading: WHAT MAY NOT EXIST TWICE. The fields below are the durable half — one vault handle, one
// reminder timer set, one chat store, one knowledge index — built once by Open and never rebuilt.
// Everything discovery derives lives in `cur` and is replaced whole (see snapshot.go).
type Workspace struct {
	name string
	dir  string
	llm  agentkit.LLM
	// The permission tree: the gate's policy and the store of its answers, and what the owner reviews.
	perms     *Permissions
	ext       *Extensions       // what is installed, to list and change; removals drop their rules
	approver  gate.Approver     // the out-of-band human every Ask reaches, nil-safe (asked: with what the workspace knows of the ask)
	inbox     *inbox.Box        // what the owner is told, from the sources a surface registers
	told      *inbox.Log        // what the inbox keeps: answered approvals and notices
	chats     *Chats            // user chats and agent runs, each a store and the manager over it
	work      *work.Store       // work items and collections, with their timers
	notify    *notifier         // the seam every proactive message leaves through
	waker     *wake.Waker       // self-continuation timers, bound to the chat manager
	mem       *memory.Store     // the assistant's durable notes; its index is folded into every prompt
	knowledge *knowledge.Store  // the user's own documents; nil when no embedder is configured
	mnt       string            // the folder the file tools reach, where a mail's attachments may come from
	voice     *voice.Manager    // live spoken sessions, one per device; nil when Host.Live is unset
	voices    *speaker.Profiles // enrolled voices, for telling this household apart
	accounts  *mcp.Auth         // MCP OAuth session orchestration; nil when the vault is locked
	// attachments is the images people sent into this workspace's chats; nil when Host.Attachments
	// keeps none. media is how a session loads them for the model, empty along with it.
	attachments *attachment.Store
	media       []agentkit.Option
	// knownHosts is the SSH host keys the owner trusted, which ssh_exec checks every host against.
	knownHosts *ssh.KnownHosts
	kinds      *kinds.Registry // the registered gate Kinds; the tree's defaults are read from it
	log        *slog.Logger

	// household is the household profile (profile.json); widgets the engine of widgets and watches
	// (widgets.json, standing.go), whose changes standingChanged tells the daemon.
	household       *profile.Store
	widgets         *widget.Engine
	placesSeen      placesWatch // the household's places a template's column was last written for
	standingChanged standingObserver

	// remoteDevices lists the paired devices that call tools as remote agents (Host.RemoteDevices),
	// whose columns the permission tree shows; nil = this process does not know its devices.
	remoteDevices func() []string

	// title is the display name, separate from name because name is identity — see meta.go.
	title title

	// The credential stack. It is durable — one vault on one file — and internal/secret is built to
	// be reconciled rather than rebuilt: the Injector's own doc says bindings and resolvers are
	// mutated at runtime, and SetOwned replaces the whole owned set for exactly the uninstall case. So each discovery pass
	// re-runs the discovery-dependent registrations into these, instead of replacing them.
	sec workspaceSecrets
	// named is the workspace's secrets as nodes of the permission tree, and their use by alias.
	named *secretNodes
	// settingsMu makes a device's change of a plugin's settings and credentials one at a time.
	settingsMu sync.Mutex

	// baseTools is every base tool that discovery does NOT decide — the file/net/notify/wake set plus
	// reminders, memory, knowledge and whoami, each belonging to a durable object above. Each pass
	// clones it and appends the one tool discovery does decide, skill_read.
	baseTools []agentkit.Tool

	// cur is the derived half: agents, skills, plugins, MCP, the toolset and the runtimes. Published
	// with one atomic store so a reader sees all of one snapshot or all of the other, never a mix —
	// which is what an inventory read racing a reload used to be. reloadMu makes discover+publish
	// single-flight, so two devices installing at once queue instead of interleaving.
	cur      atomic.Pointer[snapshot]
	reloadMu sync.Mutex

	// The root chat runtime and the no-tools fallback. Both are durable: the root one reads the
	// current snapshot per turn rather than being rebuilt with it, which is what lets a chat pick up a
	// newly installed skill in its next message without reopening anything.
	rt       *runtime.Runtime
	readOnly *runtime.Runtime

	// retired holds the plugins of assemblies this workspace has replaced, closed at Close.
	//
	// A KindWASM plugin compiles its own wazero guest LAZILY, on first call — so a fresh snapshot
	// holds nothing, and only a plugin actually used under a superseded snapshot has anything to
	// release. Closing those at reload time would mean guessing when the last call under the old set
	// finished; keeping them until the workspace closes costs one compiled guest per (reload, plugin
	// actually called) and needs no guess at all. KindJS plugins share the process-wide QuickJS
	// engine and hold nothing either way.
	retiredMu sync.Mutex
	retired   []*plugin.Plugin

	// stopBg cancels the background work StartAgents owns — the cron scheduler and the document
	// reconcile — so Close can stop them. A cancel func rather than the context it came from: a
	// context stored in a struct is the thing to avoid, a shutdown handle is not one. bgClosed
	// latches so a StartAgents that has not registered yet does not outlive the Close that raced it.
	// reloaded is closed and replaced by a reload, which is how the scheduler picks up a changed
	// agent set without anybody holding a context to re-aim. widgetsDone is closed when the widget
	// engine's loop has returned, every run it started included, so Close can wait for it.
	bgMu        sync.Mutex
	bgClosed    bool
	stopBg      context.CancelFunc
	reloaded    chan struct{}
	widgetsDone chan struct{}

	// pending is, per agent, the request beyond what it was given that was last reported, so a reload
	// reports a change rather than the same thing again (notePending).
	pendingMu sync.Mutex
	pending   map[string]string
}

// Open builds (creating its directory if needed) a workspace named name rooted at dir: it assembles
// the toolset, the durable grant store, the persona, a gated runtime, and a chat store + manager.
func Open(h Host, name, dir string) (*Workspace, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("workspace %q: %w", name, err)
	}
	// The file tools mount ONLY dir/mnt — the LLM's world. The workspace root (dir) holds the
	// control plane (permissions.json, work.json, agents/, PERSONA.md, chats/, agent-runs/, …);
	// those are siblings of the mount, so os.Root confinement keeps the model out of them. Rooting the
	// file tools at dir itself would let file_write reach permissions.json — a full gate bypass.
	mnt := filepath.Join(dir, "mnt")
	if err := os.MkdirAll(mnt, 0o700); err != nil {
		return nil, fmt.Errorf("workspace %q: mnt: %w", name, err)
	}

	// One per-workspace logger with ws=name baked in, shared by the session loop, chat manager,
	// scheduler and fired agents — so every line from this workspace carries its identity (the chat
	// id is folded in per-turn by the ctxHandler on top of this). Kept component-less: the agentkit
	// session self-tags its lines (component=turn/tool/llm); app subsystems tag their own.
	wslog := h.Log.With("ws", name)

	// This workspace's OWN credential stack: its own encrypted vault (dir/vault.enc, keyed by the
	// master's per-workspace sub-key), injector, and scanner. Isolation is by construction — a token
	// authorized in another workspace is under a different key, file, and injector. A locked vault
	// (nil master) yields a nil injector: the workspace runs without host-owned credentials, and its
	// scanner checks patterns only.
	// The old global dataDir/vault.enc is orphaned by this move (greenfield; re-provision per ws).
	sec, err := buildWorkspaceSecrets(h.Master, dir, name, wslog)
	if err != nil {
		return nil, fmt.Errorf("workspace %q: secrets: %w", name, err)
	}
	injector, scanner := sec.injector, sec.scanner
	named := newSecretNodes(dir, name, sec, wslog)

	// wake lets a chat schedule its own continuation. One Waker per workspace, its tool folded into
	// the base set below; it is bound to the chat manager further down (Bind) so a fired wake resolves
	// the invoking chat by id. Its store is a control-plane file beside work.json — a pending
	// continuation is state of the same kind, and losing it across a restart was invisible.
	waker := wake.New(
		wake.WithLogger(h.Log),
		wake.WithStore(filepath.Join(dir, "wakes.json")),
	)
	// Every proactive message out of THIS workspace passes through here: it gets the workspace name
	// stamped on, then routes by presence — the live connection when a device is watching, a push
	// when none is.
	told := openInbox(dir, wslog)
	box := inbox.NewBox()
	told.OnAdd(box.Changed)
	notify := &notifier{ws: name, next: h.Notifier, active: h.Active, log: told}

	baseTools, err := tools.Base(tools.Config{
		Secrets:  injector,
		Named:    named,
		Scanner:  scanner,
		Root:     mnt,
		Notifier: notify,
		Logger:   wslog.With("component", "tool"),
	})
	if err != nil {
		return nil, fmt.Errorf("workspace %q: tools: %w", name, err)
	}
	wakeTool, err := waker.Tool()
	if err != nil {
		return nil, fmt.Errorf("workspace %q: wake: %w", name, err)
	}
	baseTools = append(baseTools, wakeTool)
	secretList, err := named.listTool()
	if err != nil {
		return nil, fmt.Errorf("workspace %q: %s: %w", name, toolSecretList, err)
	}
	baseTools = append(baseTools, secretList)
	// ssh_exec logs in with an SSH key among the secret nodes, by alias, and trusts a host's key only
	// once a person approved it: the trusted keys sit beside permissions.json, outside the mount.
	knownHosts := ssh.OpenKnownHosts(filepath.Join(dir, sshHostsFile))
	sshExec, err := ssh.Tool(ssh.Config{
		Keys: named, Known: knownHosts, Scanner: scanner, Limits: h.SSH,
		Log: wslog.With("component", "ssh"),
	})
	if err != nil {
		return nil, fmt.Errorf("workspace %q: %s: %w", name, ssh.ExecTool, err)
	}
	baseTools = append(baseTools, sshExec)
	// Work items: tasks, questions, reminders (items with a time), drafts an agent parked, and what
	// the owner keeps in collections. Durable and always offered; the tools fold into the base set,
	// their host side (the calling turn's link and attachments) answered by the workspace once it
	// exists, and the timers are started below (Start, Stop on shutdown).
	workStore := openWork(dir, wslog.With("component", "work"))
	workSide := &workHost{}
	workTools, err := workStore.Tools(workSide.env(scanner))
	if err != nil {
		return nil, fmt.Errorf("workspace %q: work: %w", name, err)
	}
	baseTools = append(baseTools, workTools...)
	// Memory: the assistant's own durable notes. Its folder is a SIBLING of mnt, so the file tools
	// cannot reach it — memory_write is the only writer and it asks the human. The tools join the base
	// set, so they flow into the agent cages exactly like skill_read; the index is folded into the
	// system prompt below.
	memDir := filepath.Join(dir, "memory")
	// Created eagerly: os.OpenRoot needs the directory to exist, so the FIRST memory_write would
	// otherwise fail on a fresh workspace. It also gives the human an obvious place to look.
	if err := os.MkdirAll(memDir, 0o700); err != nil {
		return nil, fmt.Errorf("workspace %q: memory dir: %w", name, err)
	}
	mem := memory.New(memDir, scanner)
	mem.SetLogger(wslog.With("component", "memory"))
	memTools, err := mem.Tools()
	if err != nil {
		return nil, fmt.Errorf("workspace %q: memory: %w", name, err)
	}
	baseTools = append(baseTools, memTools...)

	// The household profile, beside permissions.json: the assistant reads it and changes it through
	// the tree; an extension is handed the fields it declared and was granted (profile.go).
	household, err := profile.Open(filepath.Join(dir, profile.File))
	if err != nil {
		return nil, fmt.Errorf("workspace %q: %w", name, err)
	}
	profileTools, err := household.Tools()
	if err != nil {
		return nil, fmt.Errorf("workspace %q: profile tools: %w", name, err)
	}
	baseTools = append(baseTools, profileTools...)

	// Widgets and watches: standing calls the engine makes as their own holders, through the toolset
	// and the tree. The caller and the notifier reach the workspace built below.
	standing := &standingCaller{}
	var self *Workspace
	widgets, err := widget.New(widget.Config{
		Path:   filepath.Join(dir, widget.StoreFile),
		Kinds:  widget.Builtin(),
		Caller: standing,
		Items:  workItems{store: workStore},
		Limits: readMeta(dir).widgetLimits(),
		Notify: func(ctx context.Context, title, msg string) error { return self.watchNotifier(ctx, title, msg) },
		Env: func() widget.Env {
			p := household.Get()
			return widget.Env{Places: p.PlaceNames(), Loc: p.Location()}
		},
		ReadOnly: func(tool string) bool { return self != nil && self.toolReadOnly(tool) },
		Definitions: func(plugin, id string) (widget.Definition, bool) {
			if self == nil {
				return widget.Definition{}, false
			}
			return self.definition(plugin, id)
		},
		Reach: func(calls []widget.Call) []byte {
			if self == nil {
				return nil
			}
			return self.standingReach(calls)
		},
		Log:      wslog.With("component", "widget"),
		OnChange: func(ev widget.Event) { self.onStanding(ev) },
	})
	if err != nil {
		return nil, fmt.Errorf("workspace %q: %w", name, err)
	}
	widgetTools, err := widget.Tools(widgets, func(plugin, id string) (widget.Template, bool) { return self.widgetTemplates(plugin, id) })
	if err != nil {
		return nil, fmt.Errorf("workspace %q: widget tools: %w", name, err)
	}
	baseTools = append(baseTools, widgetTools...)

	// Mail: the household's mailbox is read by each discovery pass (mailboxFor), so one set up, edited
	// or removed while the daemon runs reaches the tools at the next reload. A mailbox that used to sit
	// at the workspace root is not read from there any more. Silence would mean the mail tools simply
	// stop existing, which reads as "the assistant cannot do mail" rather than "your mailbox moved" —
	// so say it, once, with the two steps that fix it.
	if _, err := os.Stat(filepath.Join(dir, mail.Dir, mail.ConfigFile)); errors.Is(err, os.ErrNotExist) {
		if _, err := os.Stat(filepath.Join(dir, mail.ConfigFile)); err == nil {
			wslog.Warn("mail: the account file is in the old place and is not read any more",
				"action", "move it to "+mail.Dir+"/"+mail.ConfigFile+" and re-run `nocturn mail setup`")
		}
	}

	// Knowledge: the user's OWN documents, and the mirror image of memory. It lives INSIDE mnt,
	// because documents are data the human puts there and the model may read and write like any other
	// file — the same argument ADR-10 makes about a self-written skill granting no authority. The
	// index does not: it is host state, and sits beside permissions.json where no file tool reaches it.
	//
	// Absent when no embedder is configured. The tool then does not exist, rather than existing and
	// failing on every call.
	var knowledgeStore *knowledge.Store
	if h.Embed.Configured() {
		kdir := filepath.Join(mnt, "knowledge")
		if err := os.MkdirAll(kdir, 0o700); err != nil {
			return nil, fmt.Errorf("workspace %q: knowledge dir: %w", name, err)
		}
		klog := wslog.With("component", "knowledge")
		knowledgeStore, err = knowledge.New(knowledge.Options{
			Dir:       kdir,
			IndexPath: filepath.Join(dir, "knowledge.idx.json"),
			// One client per workspace rather than per process, because the egress scanner it sends
			// through belongs to THIS workspace's vault.
			Embedder: embed.New(h.Embed, scanner),
			Scanner:  scanner,
			Log:      klog,
		})
		if err != nil {
			return nil, fmt.Errorf("workspace %q: knowledge: %w", name, err)
		}
		ktools, err := knowledgeStore.Tools()
		if err != nil {
			return nil, fmt.Errorf("workspace %q: knowledge tools: %w", name, err)
		}
		baseTools = append(baseTools, ktools...)
	}

	// Ungated, and reaching nothing: it reports what the microphone already established, which the
	// model could equally have asked the person.
	//
	// It exists only where recognition does. Without a model loaded, whoami cannot answer anything
	// but "unknown" for the life of the process — and a tool that is structurally incapable of a
	// result is worse than a missing one: it costs a slot in every prompt, and it invites the model
	// to ask a question whose answer is always no. So the terminal chat, which has no microphone at
	// all, simply does not have it.
	if h.Speaker != nil {
		whoami, err := voice.WhoAmI()
		if err != nil {
			return nil, fmt.Errorf("workspace %q: whoami: %w", name, err)
		}
		baseTools = append(baseTools, whoami)
	}

	// The show tools put a chart, a table, a diagram or a page into the transcript. They reach nothing
	// outside it, which is why a chat has them without asking (ADR-33).
	if h.Show != (show.Limits{}) {
		showTools, err := show.Tools(h.Show)
		if err != nil {
			return nil, fmt.Errorf("workspace %q: %w", name, err)
		}
		baseTools = append(baseTools, showTools...)
	}

	// Control plane, beside the grants: a voiceprint is not something a file tool should reach.
	voices, err := speaker.OpenProfiles(filepath.Join(dir, "voices.json"))
	if err != nil {
		return nil, fmt.Errorf("workspace %q: %w", name, err)
	}

	// A permissions.json that cannot be read does not stop the workspace from opening: it opens with
	// nothing allowed and says so, which a person can fix from here.
	perms := openPermissions(dir, func() meta { return readMeta(dir) }, wslog)
	named.perms = perms
	gateKinds, err := kinds.New(gateKindSpecs()...)
	if err != nil {
		return nil, fmt.Errorf("workspace %q: %w", name, err)
	}

	approver := askedWith(h.Approver, name, perms, told)

	// Images people send, beside the chats that hold them and outside the mount: they are what a person
	// showed the assistant, not files the model may rewrite. Absent when the process keeps none.
	var attachments *attachment.Store
	var media []agentkit.Option
	if h.Attachments != (attachment.Limits{}) {
		attachments, err = attachment.Open(filepath.Join(dir, "attachments"), h.Attachments)
		if err != nil {
			return nil, fmt.Errorf("workspace %q: %w", name, err)
		}
		media = []agentkit.Option{agentkit.WithMedia(attachments.Load, h.HistoryImages)}
	}
	// The image tools keep what they make where the pictures people send are kept, so they exist only
	// beside that store, and only when the owner named an image model.
	if h.Painter != nil && attachments != nil {
		imageTools, err := imagegen.Tools(imagegen.Config{
			Painter: h.Painter, Model: h.ImageModel, Store: attachments, Scanner: scanner,
			Log: wslog.With("component", "image"),
		})
		if err != nil {
			return nil, fmt.Errorf("workspace %q: image tools: %w", name, err)
		}
		baseTools = append(baseTools, imageTools...)
	}

	userStore, err := chat.NewStore(filepath.Join(dir, "chats"))
	if err != nil {
		return nil, fmt.Errorf("workspace %q: chat store: %w", name, err)
	}
	agentStore, err := chat.NewStore(filepath.Join(dir, "agent-runs"), chat.WithSource(chat.SourceAgent))
	if err != nil {
		return nil, fmt.Errorf("workspace %q: agent store: %w", name, err)
	}

	w := &Workspace{
		voices:        voices,
		knowledge:     knowledgeStore,
		mnt:           mnt,
		name:          name,
		dir:           dir,
		llm:           h.LLM,
		perms:         perms,
		ext:           &Extensions{dir: filepath.Join(dir, extension.Dir), perms: perms, named: named, log: wslog},
		kinds:         gateKinds,
		remoteDevices: h.RemoteDevices,
		approver:      approver,
		inbox:         box,
		told:          told,
		chats:         &Chats{userStore: userStore, agentStore: agentStore},
		work:          workStore,
		attachments:   attachments,
		knownHosts:    knownHosts,
		media:         media,
		notify:        notify,
		waker:         waker,
		mem:           mem,
		log:           wslog,
		sec:           sec,
		named:         named,
		baseTools:     baseTools,
		reloaded:      make(chan struct{}),
		pending:       map[string]string{},
		household:     household,
		widgets:       widgets,
	}
	self, standing.w = w, w
	// A template's column is written for the household's places, which its definition accepted as a
	// class: when they change, the columns follow (definitions.go).
	w.placesSeen.changed(household.Get().PlaceNames())
	household.OnChange(func(p profile.Profile) {
		if before, ok := w.placesSeen.changed(p.PlaceNames()); ok {
			w.followPlaces(before, p.PlaceNames())
		}
	})

	w.title.set(readMeta(dir).Title)
	workSide.w = w
	if a, ok := approver.(*asked); ok {
		a.park = w.park
	}

	// The first snapshot: discovery, the toolset, the per-agent runtimes. Everything above is durable and stays
	// for the life of the workspace; everything this builds can be rebuilt at any time. It comes
	// before the consumers below because they read through w.snapshot() — a voice driver caging
	// itself, for one, does so the moment it is built.
	if err := w.Reload(); err != nil {
		// This workspace is being thrown away, and nothing will ever call Close on it — so the wasm
		// guests the failed pass compiled have to go here. It is the one error path in Open that a
		// running daemon reaches more than once: Registry.Create lands on it whenever somebody adds a
		// workspace whose folders do not assemble, and a leak per attempt would accumulate.
		//
		// Only the plugins. Everything built above holds no OS handle to give back — the vault and both
		// chat stores read and write on demand rather than keeping a file open, the knowledge watch is
		// started by the caller and not here, and the reminder and wake timers are not armed until
		// Restore below.
		w.closePlugins()
		return nil, err
	}
	// What decided before the tree is carried into it once, now that the tree has its nodes: the
	// remembered answers, the agents' tools:, the exposure of mcp-server.json.
	w.migrate(h.RemoteDevices)
	w.notePending()

	// The root runtime is DURABLE and asks the current snapshot for its tools, skills and persona once
	// per turn. That is the whole reload story for a user chat: install a skill mid-conversation and
	// the very next message has it, with no session to reopen and no turn interrupted — a turn is
	// handed one set at its start and works with it throughout, so a tool can never vanish between two
	// calls the model already planned together.
	//
	// A turn is the chat's: it is decided in the chat column, which answers "for a while" in that one
	// chat's own, and it is offered what the chat column offers.
	chatCage := func() agentkit.ToolSet {
		c, err := w.cage(permtree.Chat)
		if err != nil {
			wslog.Error("chat cage", "err", err)
			return agentkit.ToolSet{}
		}
		return c
	}
	w.rt = runtime.New(h.LLM,
		runtime.WithToolsFunc(chatCage),
		runtime.WithSkillsFunc(func() agentkit.SkillSet { return w.snapshot().skills }),
		runtime.WithContext(inChat),
		runtime.WithGate(perms, perms, approver),
		runtime.WithGateLogger(agentkit.SlogLogger(wslog)), // trace gate allow/deny/ask with ws+chat
		// Every tool result passes the leak scanner before the model or the transcript sees it, in
		// one place: a tool that forgets to redact what it returns cannot leak a stored secret.
		runtime.WithResultFilter(work.ParkedResult(sec.scanner.RedactResult)),
		runtime.WithSession(
			agentkit.WithSystemFunc(func() string {
				cage := chatCage()
				has := hasTool(cage)
				return withProfile(composePrompt(w.snapshot().persona, w.mem, cage), w.household, has) + workPrompt(w.work, has, permtree.Chat)
			}),
			agentkit.WithTimeout(turnTimeout),
			agentkit.WithLogger(agentkit.SlogLogger(wslog)),
		),
		runtime.WithSession(media...),
	)
	// The runtime a run whose agent was deleted falls back to: no tools, so its transcript still opens
	// but it cannot act. Durable because it has nothing discovery could change.
	w.readOnly = runtime.New(h.LLM, runtime.WithGate(perms, perms, nil), runtime.WithResultFilter(sec.scanner.RedactResult))

	// User chats all spin under that one runtime — the resolver is a constant again.
	w.chats.user = chat.NewManager(func(string) *runtime.Runtime { return w.rt }, userStore, wslog)
	// An agent run spins under its OWNING agent's runtime, resolved from the persisted Meta.Agent at
	// the moment the run opens — and unlike a chat it KEEPS that one. See snapshot.agentRuntimes.
	w.chats.agent = chat.NewManager(func(id string) *runtime.Runtime {
		if art, ok := w.snapshot().agentRuntimes[w.chats.agentStore.OwnerOf(id)]; ok {
			return art
		}
		return w.readOnly
	}, agentStore, wslog)

	// The MCP OAuth orchestrator keeps tokens in the same extension shards registerOAuth refreshes
	// from, so an account a device connects over the WebSocket is picked up by the next discovery
	// pass. Only when unlocked — a locked vault cannot store a token, so there is nothing to orchestrate.
	if h.Master != nil {
		w.accounts = mcp.NewAuth(filepath.Join(dir, extension.Dir), extension.NewShardTokens(h.Master, dir, name, wslog))
	}
	// Bind wake to BOTH managers: a fired wake resumes its chat by id in the store that owns it — an
	// agent run's continuation must re-open in the agent manager (its own runtime + store), not spawn
	// a stray user chat under the same id.
	waker.Bind(sessionRouter{user: w.chats.user, agent: w.chats.agent, agentStore: agentStore})
	// A deleted chat lets go of the images and recordings no other chat holds, and what was uploaded
	// and never sent is swept once here.
	w.chats.OnDelete(w.releaseAttachments)
	w.sweepAttachments()
	w.startVoice(h.Live, approver)
	// Bound any existing agent-run backlog (a long-running cron agent accumulates thousands otherwise);
	// FireAgent keeps each agent capped from here.
	w.pruneAgentRuns()
	// Arm the work items' times and the wakes (overdue ones fire promptly) now the workspace is wired.
	// Both come AFTER waker.Bind above: an overdue wake fires the moment its timer is armed, and
	// firing consumes it, so arming before the lookup seam exists would drop exactly what the store
	// is there to keep.
	workStore.OnExpire(w.draftExpired)
	for _, it := range workStore.Recover() {
		w.draftInterrupted(it)
	}
	workStore.Start(w.popped)
	waker.Restore()
	return w, nil
}

// inChat puts the chat a session belongs to on its ctx as the holder: the chat column, and that one
// chat's own for what it was allowed for a while. A session without a chat id has no holder, and
// every check under it is refused.
func inChat(ctx context.Context) context.Context {
	if id := turnctx.ChatID(ctx); id != "" {
		return permtree.WithHolder(ctx, permtree.InChat(id))
	}
	return ctx
}

// Name returns the workspace name.
func (w *Workspace) Name() string { return w.name }

// Accounts is the workspace's MCP OAuth orchestrator (Begin/Complete/List), or nil when the vault is
// locked (no master passphrase — a token cannot be stored, so there is nothing to connect). The
// daemon's WebSocket auth handler drives it for the companion app.
func (w *Workspace) Accounts() *mcp.Auth { return w.accounts }

// OnNotification wires a callback fired for every proactive message leaving this workspace (a notify
// tool call, a reminder firing), so a device that is already awake receives it over its live
// connection instead of relying on an out-of-band push it may never see. It runs BEFORE the push and
// must not block. Set once, at wiring time.
func (w *Workspace) OnNotification(fn func(tools.Notification)) { w.notify.observe(fn) }

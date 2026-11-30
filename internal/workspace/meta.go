package workspace

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/efuturetoday/nocturn/internal/fsutil"
	"github.com/efuturetoday/nocturn/internal/widget"
)

// metaFile holds the parts of a workspace a person edits and discovery does not decide.
const metaFile = "workspace.json"

// meta is the on-disk shape of metaFile. Optional: a workspace without one is named by its folder.
type meta struct {
	Title string `json:"title,omitempty"`
	// ForAWhile is how long an answer "for a while" lets a chat go on without asking, as a Go
	// duration ("2h"); empty or unreadable is defaultWhile.
	ForAWhile string `json:"forAWhile,omitempty"`
	// ParkFor is how long a call an agent parked as a draft waits for the owner before it is dropped,
	// as a Go duration; empty or unreadable is defaultParkFor.
	ParkFor string `json:"parkFor,omitempty"`
	// WidgetIdle is how long the widgets keep refreshing after a device last looked at them, as a
	// Go duration; "never" keeps them refreshing, empty or unreadable is the engine's default (30m).
	WidgetIdle string `json:"widgetIdle,omitempty"`
}

// widgetLimits is the engine's limits as the workspace's meta sets them.
func (m meta) widgetLimits() widget.Limits {
	var l widget.Limits
	switch d, err := time.ParseDuration(m.WidgetIdle); {
	case m.WidgetIdle == "never":
		l.Idle = -1
	case err == nil && d > 0:
		l.Idle = d
	}
	return l
}

// title is the workspace's display name, held apart from its identity.
//
// The two are different things and it is worth being exact about why, because the obvious design —
// rename the folder — is the one that quietly destroys credentials. The folder name is the input to
// every key this workspace has: the vault key (Master.WorkspaceKey), every plugin and MCP shard key
// (Master.ShardKey over the workspace-relative path), and the AAD they are bound to. Renaming the
// folder therefore does not move a workspace, it makes its vault and every shard undecryptable, with
// no error until something reaches for a credential.
//
// So the folder name is identity, forever: the key input, the ws= on every log line, the ws field on
// every wire command, and what discovery.ResolveName says everywhere else in this tree. The title is
// a label over it, freely changeable because nothing depends on it.
type title struct {
	mu    sync.RWMutex
	value string // "" = fall back to the folder name
}

func (t *title) get(fallback string) string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if t.value == "" {
		return fallback
	}
	return t.value
}

func (t *title) set(v string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.value = v
}

// Title is what to call this workspace on a screen. It is the folder name until someone sets one.
func (w *Workspace) Title() string { return w.title.get(w.name) }

// ForAWhile is how long an answer "for a while" lets a chat go on without asking in this workspace:
// workspace.json's "forAWhile", read now, or the default.
func (w *Workspace) ForAWhile() time.Duration { return w.perms.while() }

// SetTitle renames the workspace for human eyes only — the folder, the keys and the wire name are
// untouched. An empty or blank title clears the override, so the folder name shows again.
func (w *Workspace) SetTitle(v string) error {
	v = strings.TrimSpace(v)
	m := readMeta(w.dir)
	m.Title = v
	if err := writeMeta(w.dir, m); err != nil {
		return err
	}
	w.title.set(v)
	return nil
}

// readMeta loads metaFile, tolerantly: absent or unreadable is an empty meta, because a workspace
// missing a label is a workspace that shows its folder name, not a workspace that fails to open.
func readMeta(dir string) meta {
	data, err := os.ReadFile(filepath.Join(dir, metaFile))
	if err != nil {
		return meta{}
	}
	var m meta
	if json.Unmarshal(data, &m) != nil {
		return meta{}
	}
	return m
}

// writeMeta persists metaFile atomically (write then rename), 0600 — the same care the grant store
// takes, for the same reason: it sits in the control plane, beside the vault.
func writeMeta(dir string, m meta) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(filepath.Join(dir, metaFile), data, 0o600)
}

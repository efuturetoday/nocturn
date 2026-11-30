package workspace

import (
	"maps"

	"github.com/efuturetoday/nocturn/internal/chat"
)

// Chats is a workspace's two stores of transcripts and the managers that run sessions over them: a
// person's chats, and the runs its agents were fired into. Two because they differ in who owns a
// session's runtime (one root runtime for every chat, the owning agent's for a run), not in what a
// surface does with them, so a surface names the store by kind and gets the same manager API either
// way.
type Chats struct {
	user, agent           *chat.Manager
	userStore, agentStore *chat.Store
}

// Manager selects a kind's manager: "agent" → agent runs, anything else → user chats. The wire passes
// the kind on every store-addressed chat.* command (mandatory), so one handler set drives both
// managers without the daemon having to derive the store.
func (c *Chats) Manager(kind string) *chat.Manager {
	if kind == "agent" {
		return c.agent
	}
	return c.user
}

// User is the manager of a person's chats.
func (c *Chats) User() *chat.Manager { return c.user }

// Agent is the manager of agent runs, the agent-store counterpart of User.
func (c *Chats) Agent() *chat.Manager { return c.agent }

// OnUpdate wires a callback fired whenever any chat here changes (a turn save, a markRead), for
// pushing chat activity — both user chats and agent runs.
func (c *Chats) OnUpdate(fn func(chat.Meta)) {
	c.userStore.OnSave(fn)
	c.agentStore.OnSave(fn)
}

// MarkRead advances a chat's shared read cursor in the kind-selected store ("agent" → agent runs,
// else user chats). The caller (the wire) always names the store, so this touches exactly one.
func (c *Chats) MarkRead(kind, id string) {
	if kind == "agent" {
		_ = c.agentStore.MarkRead(id)
		return
	}
	_ = c.userStore.MarkRead(id)
}

// Chats is the workspace's chats and agent runs.
func (w *Workspace) Chats() *Chats { return w.chats }

// OnDelete wires a callback fired with the attachment refs of a deleted chat or run, in either store.
func (c *Chats) OnDelete(fn func(refs []string)) {
	c.userStore.OnDelete(fn)
	c.agentStore.OnDelete(fn)
}

// attachmentRefs is every image and recording ref a chat or a run of this workspace holds.
func (c *Chats) attachmentRefs() (map[string]bool, error) {
	used, err := c.userStore.AttachmentRefs()
	if err != nil {
		return nil, err
	}
	runs, err := c.agentStore.AttachmentRefs()
	if err != nil {
		return nil, err
	}
	maps.Copy(used, runs)
	return used, nil
}

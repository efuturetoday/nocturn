package serve

import (
	"context"
	"encoding/json"

	"github.com/efuturetoday/nocturn/internal/view"
)

// SkillListCmd requests a workspace's skills (client → server).
type SkillListCmd struct {
	Cmd string `json:"cmd" tstype:"'skill.list'"`
	Ws  string `json:"ws"`
}

// SkillReadCmd requests one skill's SKILL.md verbatim (client → server).
type SkillReadCmd struct {
	Cmd  string `json:"cmd" tstype:"'skill.read'"`
	Ws   string `json:"ws"`
	Name string `json:"name"`
}

// SkillEnableCmd switches a skill on or off (client → server).
type SkillEnableCmd struct {
	Cmd  string `json:"cmd" tstype:"'skill.enable'"`
	Ws   string `json:"ws"`
	Name string `json:"name"`
	On   bool   `json:"on"`
}

// SkillRemoveCmd deletes a skill's directory (client → server).
type SkillRemoveCmd struct {
	Cmd  string `json:"cmd" tstype:"'skill.remove'"`
	Ws   string `json:"ws"`
	Name string `json:"name"`
}

// SkillList carries a workspace's skills (server → client).
type SkillList struct {
	Type  string       `json:"type" tstype:"'skill.list'"`
	Ws    string       `json:"ws"`
	Items []view.Skill `json:"items"`
}

// SkillBody carries one skill's SKILL.md (server → client).
type SkillBody struct {
	Type string `json:"type" tstype:"'skill.body'"`
	Ws   string `json:"ws"`
	Name string `json:"name"`
	Body string `json:"body"`
}

// skillCmd dispatches a skill.* action.
//
// Listing and reading are ungated, which is the same call ADR-10 makes about skill_read: a skill is
// CONTEXT, never authority — it shapes how the model uses its gated tools and grants nothing on its
// own. So any paired device may read one, including an appliance. Changing the set takes `manage`.
func (c *conn) skillCmd(ctx context.Context, cmd string, data []byte) {
	switch cmd {
	case "skill.list":
		var m SkillListCmd
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad skill.list")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		c.sendSkills(ctx, ws)
		return

	case "skill.read":
		var m SkillReadCmd
		if err := json.Unmarshal(data, &m); err != nil || m.Name == "" {
			c.badRequest(ctx, "bad skill.read")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		// One tree, one read: a skill an extension carries alongside code sits in that extension's
		// folder like any other, so there is no second place to look.
		body, err := ws.Extensions().SkillBody(m.Name)
		if err != nil {
			c.badRequest(ctx, err.Error())
			return
		}
		c.send(ctx, SkillBody{Type: "skill.body", Ws: ws.Name(), Name: m.Name, Body: body})
		return
	}

	if !c.can.manage {
		c.badRequest(ctx, "this device may not manage the household's skills")
		return
	}

	switch cmd {
	case "skill.enable":
		var m SkillEnableCmd
		if err := json.Unmarshal(data, &m); err != nil || m.Name == "" {
			c.badRequest(ctx, "bad skill.enable")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		if err := ws.Extensions().SetSkillEnabled(m.Name, m.On); err != nil {
			c.badRequest(ctx, err.Error())
			return
		}
		c.applySkills(ws, "enable", m.Name)

	case "skill.remove":
		var m SkillRemoveCmd
		if err := json.Unmarshal(data, &m); err != nil || m.Name == "" {
			c.badRequest(ctx, "bad skill.remove")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		c.removeSkill(ctx, ws, m.Name)

	default:
		c.badRequest(ctx, "unknown action: "+cmd)
	}
}

// removeSkill deletes a skill and its standing network grants (Extensions.RemoveSkill), then tells
// every device and reloads.
func (c *conn) removeSkill(ctx context.Context, ws extensions, name string) {
	if err := ws.Extensions().RemoveSkill(name); err != nil {
		c.badRequest(ctx, err.Error())
		return
	}
	c.applySkills(ws, "remove", name)
}

// applySkills makes a change to skills/ take effect and tells every device what the set is now.
//
// The list goes out FIRST, from what is already on disk, and the reload runs after. The disk is what
// the next start will see, so it is the honest answer either way — and a reload re-runs the whole of
// discovery, including MCP handshakes that are allowed to take seconds. Waiting for that before
// answering would freeze this connection, and it runs on the read loop: the device could not even
// send a chat message meanwhile.
//
// It is detached rather than awaited for the same reason. Reload is single-flight, so two devices
// toggling at once queue rather than interleave, and a failure leaves the previous discovery
// standing — the set on screen is still what the daemon will have.
func (c *conn) applySkills(ws extensions, action, name string) {
	c.hub.broadcast(skillList(ws))
	log := c.log.With("ws", ws.Name(), "skill", name, "action", action)
	log.Info("skills changed")
	go func() {
		if err := ws.Reload(); err != nil {
			log.Error("reloading the workspace after a skill changed", "err", err)
		}
	}()
}

// sendSkills answers this connection with a workspace's skills.
func (c *conn) sendSkills(ctx context.Context, ws contents) {
	c.send(ctx, skillList(ws))
}

// skillList renders a workspace's skills for the wire.
func skillList(ws contents) SkillList {
	return SkillList{Type: "skill.list", Ws: ws.Name(), Items: view.Skills(ws.Extensions())}
}

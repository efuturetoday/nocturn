package serve

import (
	"context"
	"encoding/json"

	"github.com/efuturetoday/nocturn/internal/profile"
	"github.com/efuturetoday/nocturn/internal/view"
)

// The household profile over the wire (ADR-39): every device reads it; the owner (manage) saves it
// and grants an extension a field it declared. A change reaches every device as profile.

// ProfileGetCmd requests the profile.
type ProfileGetCmd struct {
	Cmd string `json:"cmd" tstype:"'profile.get'"`
	Ws  string `json:"ws"`
}

// ProfileSetCmd saves the whole profile (the settings page saves it as one). Missing and Access are
// read-only and ignored. It takes manage.
type ProfileSetCmd struct {
	Cmd     string       `json:"cmd" tstype:"'profile.set'"`
	Ws      string       `json:"ws"`
	Profile view.Profile `json:"profile"`
}

// ProfileGrantCmd sets whether an extension's code is handed a profile field it declares. It takes
// manage, and it is a cell of the permission tree (profile/<field> in the extension's column).
type ProfileGrantCmd struct {
	Cmd       string `json:"cmd" tstype:"'profile.grant'"`
	Ws        string `json:"ws"`
	Extension string `json:"extension"`
	Field     string `json:"field"`
	Allow     bool   `json:"allow"`
}

// ProfileInfo is the profile with what it lacks and who may read what, replying to profile.get and
// broadcast whenever it or a grant changes.
type ProfileInfo struct {
	Type    string       `json:"type" tstype:"'profile'"`
	Ws      string       `json:"ws"`
	Profile view.Profile `json:"profile"`
}

func profileInfo(ws space, name string) ProfileInfo {
	return ProfileInfo{Type: "profile", Ws: name, Profile: view.ProfileOf(ws.Profile().Get(), ws.ProfileAccess())}
}

// profileCmd dispatches a profile.* action.
func (c *conn) profileCmd(ctx context.Context, cmd string, data []byte) {
	if cmd != "profile.get" && !c.can.manage {
		c.badRequest(ctx, "this device may not change the household profile: "+cmd)
		return
	}
	switch cmd {
	case "profile.get":
		var m ProfileGetCmd
		if json.Unmarshal(data, &m) != nil {
			c.badRequest(ctx, "bad profile.get")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		c.send(ctx, profileInfo(ws, m.Ws))
	case "profile.set":
		var m ProfileSetCmd
		if json.Unmarshal(data, &m) != nil {
			c.badRequest(ctx, "bad profile.set")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		// The store tells every device (attach), so the reply is the broadcast.
		if _, err := ws.Profile().Set(view.ProfileFrom(m.Profile)); err != nil {
			c.badRequest(ctx, "profile.set: "+err.Error())
		}
	case "profile.grant":
		var m ProfileGrantCmd
		if json.Unmarshal(data, &m) != nil {
			c.badRequest(ctx, "bad profile.grant")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		if !profile.Known(m.Field) {
			c.badRequest(ctx, "profile.grant: unknown field "+m.Field)
			return
		}
		if err := ws.GrantProfile(m.Extension, profile.Field(m.Field), m.Allow); err != nil {
			c.badRequest(ctx, "profile.grant: "+err.Error())
			return
		}
		c.hub.broadcast(profileInfo(ws, m.Ws))
		c.hub.broadcast(PermissionChanged{Type: "permission.changed", Ws: m.Ws})
	default:
		c.badRequest(ctx, "unknown action: "+cmd)
	}
}

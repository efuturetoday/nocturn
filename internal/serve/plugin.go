package serve

import (
	"context"
	"encoding/json"

	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/view"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// PluginListCmd requests a workspace's installed plugins (client → server).
type PluginListCmd struct {
	Cmd string `json:"cmd" tstype:"'plugin.list'"`
	Ws  string `json:"ws"`
}

// PluginList answers plugin.list (server → client).
type PluginList struct {
	Type  string        `json:"type" tstype:"'plugin.list'"`
	Ws    string        `json:"ws"`
	Items []view.Plugin `json:"items"`
}

// PluginRemoveCmd deletes a plugin from a workspace (client → server).
type PluginRemoveCmd struct {
	Cmd  string `json:"cmd" tstype:"'plugin.remove'"`
	Ws   string `json:"ws"`
	Name string `json:"name"`
}

// PluginSettingsCmd requests one plugin's settings: its form, the stored values and which of its
// credentials have a value (client → server).
type PluginSettingsCmd struct {
	Cmd    string `json:"cmd" tstype:"'plugin.settings'"`
	Ws     string `json:"ws"`
	Plugin string `json:"plugin"`
}

// PluginConfigureCmd changes one plugin's settings and credentials (client → server). It takes
// manage. Nothing is written when any part is refused, and no reply or error carries a credential's
// value. A credential's value is refused on a connection that is not private, as secret.create's is;
// a credential that takes its value from a secret is given it with secret.bind.
type PluginConfigureCmd struct {
	Cmd     string            `json:"cmd" tstype:"'plugin.configure'"`
	Ws      string            `json:"ws"`
	Plugin  string            `json:"plugin"`
	Values  map[string]string `json:"values,omitempty"`  // the settings, replacing the stored set (validated against the form and the config decls)
	Secrets map[string]string `json:"secrets,omitempty"` // credential name -> value, written into the extension's shard; only over a private connection
	Forget  []string          `json:"forget,omitempty"`  // credential names whose value (and reference) is removed
}

// PluginSettingsInfo is one plugin's settings, replying to plugin.settings and plugin.configure and
// broadcast when they change (server → client).
type PluginSettingsInfo struct {
	Type     string              `json:"type" tstype:"'plugin.settings'"`
	Ws       string              `json:"ws"`
	Settings view.PluginSettings `json:"settings"`
}

// pluginCmd dispatches a plugin.* action.
//
// Listing and reading a plugin's settings are ungated inventory; removing and configuring take
// `manage`, like every other change to what a workspace is made of. Installing is not here at all — it
// goes through library.install, which carries an id and never code.
func (c *conn) pluginCmd(ctx context.Context, cmd string, data []byte) {
	switch cmd {
	case "plugin.list":
		var m PluginListCmd
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad plugin.list")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		c.send(ctx, pluginList(ws))

	case "plugin.remove":
		if !c.can.manage {
			c.badRequest(ctx, "this device may not change the household's workspaces")
			return
		}
		var m PluginRemoveCmd
		if err := json.Unmarshal(data, &m); err != nil || m.Name == "" {
			c.badRequest(ctx, "bad plugin.remove")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		c.removePlugin(ctx, ws, m.Name)

	case "plugin.settings":
		var m PluginSettingsCmd
		if err := json.Unmarshal(data, &m); err != nil || m.Plugin == "" {
			c.badRequest(ctx, "bad plugin.settings")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		s, err := ws.PluginSettings(m.Plugin)
		if err != nil {
			c.badRequest(ctx, "plugin.settings: "+err.Error())
			return
		}
		c.send(ctx, pluginSettingsInfo(m.Ws, s))

	case "plugin.configure":
		if !c.can.manage {
			c.badRequest(ctx, "this device may not change the household's workspaces")
			return
		}
		var m PluginConfigureCmd
		if err := json.Unmarshal(data, &m); err != nil || m.Plugin == "" {
			c.badRequest(ctx, "bad plugin.configure") // never the decoder's text: it may quote a value
			return
		}
		if len(m.Secrets) > 0 && !c.private {
			c.log.Warn("plugin credential refused: the connection is not private", "plugin", m.Plugin)
			c.badRequest(ctx, "plugin.configure: "+notPrivateValue)
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		c.configurePlugin(ctx, ws, m)

	default:
		c.badRequest(ctx, "unknown action: "+cmd)
	}
}

// removePlugin deletes a plugin, its token and its standing network grants (Extensions.RemovePlugin),
// then reloads and tells every device.
func (c *conn) removePlugin(ctx context.Context, ws extensions, name string) {
	if err := ws.Extensions().RemovePlugin(name); err != nil {
		c.badRequest(ctx, err.Error())
		return
	}
	c.log.Info("removed a plugin", "ws", ws.Name(), "plugin", name)
	c.applyPlugins(ws, name)
}

// configurePlugin writes a plugin's settings and credentials and reloads the workspace (the
// workspace's ConfigurePlugin), then tells every device: the plugin's settings, and the plugin list,
// whose readiness may have changed.
func (c *conn) configurePlugin(ctx context.Context, ws space, m PluginConfigureCmd) {
	change := workspace.PluginConfig{Secrets: m.Secrets, Forget: m.Forget}
	if m.Values != nil {
		change.Values = extension.Values(m.Values)
	}
	s, err := ws.ConfigurePlugin(m.Plugin, change)
	if err != nil {
		c.badRequest(ctx, "plugin.configure: "+err.Error())
		return
	}
	c.log.Info("configured a plugin", "ws", ws.Name(), "plugin", m.Plugin)
	info := pluginSettingsInfo(m.Ws, s)
	c.send(ctx, info)
	c.hub.broadcastTo(func(o *conn) bool { return o != c }, info)
	c.hub.broadcast(pluginList(ws))
}

// pluginSettingsInfo renders a plugin's settings for the wire.
func pluginSettingsInfo(ws string, s workspace.PluginSettings) PluginSettingsInfo {
	return PluginSettingsInfo{Type: "plugin.settings", Ws: ws, Settings: view.PluginSettingsOf(s)}
}

// pluginList renders a workspace's installed plugins.
func pluginList(ws contents) PluginList {
	return PluginList{Type: "plugin.list", Ws: ws.Name(), Items: view.Plugins(ws)}
}

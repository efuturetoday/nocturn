package serve

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/library"
	"github.com/efuturetoday/nocturn/internal/view"
)

// LibraryListCmd requests the catalog (client → server).
type LibraryListCmd struct {
	Cmd string `json:"cmd" tstype:"'library.list'"`
}

// LibraryRefreshCmd re-fetches the catalog, then answers like LibraryListCmd (client → server).
type LibraryRefreshCmd struct {
	Cmd string `json:"cmd" tstype:"'library.refresh'"`
}

// LibraryInstallCmd installs one catalog entry into a workspace (client → server).
//
// It carries an ID and nothing else, which is the whole security shape of this domain. A command
// carrying a skill BODY would be a way to put arbitrary text into every system prompt of every turn
// — a different authority entirely from "install the thing at position N of a catalog the daemon
// fetched itself". The content is looked up server-side; there is no wire form that supplies it.
// Sideloading stays what it always was: copying a folder on the host.
//
// Templates are the plugin's widget templates the install review showed, by id, each with the hash of
// its request as shown (view.TemplateRequest): installing accepts them with the plugin (ADR-40). A
// hash that is not the installed template's request leaves that template waiting; it never widens
// what the review showed.
type LibraryInstallCmd struct {
	Cmd       string            `json:"cmd" tstype:"'library.install'"`
	Ws        string            `json:"ws"`
	ID        string            `json:"id"` // the catalog entry; what it carries is the entry's business
	Templates map[string]string `json:"templates,omitempty"`
}

// LibraryCatalog carries the catalog (server → client), with the Library's shelves in the order they
// stand: an entry names one by its id (LibraryEntry.Category).
type LibraryCatalog struct {
	Type       string                 `json:"type" tstype:"'library.catalog'"`
	Version    string                 `json:"version"`
	Categories []view.LibraryCategory `json:"categories,omitempty"`
	Entries    []view.LibraryEntry    `json:"entries"`
}

// libraryCmd dispatches a library.* action.
//
// Browsing is ungated — a catalog is a list of things that exist, which grants nothing. Installing
// takes `manage`, like every other change to what a workspace is made of.
func (c *conn) libraryCmd(ctx context.Context, cmd string, data []byte) {
	if c.library == nil {
		c.badRequest(ctx, "this daemon has no catalog configured")
		return
	}

	switch cmd {
	case "library.list", "library.refresh":
		cat, err := c.library.Catalog(ctx, cmd == "library.refresh")
		if err != nil {
			c.badRequest(ctx, err.Error())
			return
		}
		c.send(ctx, catalogFrame(cat))
		return
	}

	if !c.can.manage {
		c.badRequest(ctx, "this device may not install into the household's workspaces")
		return
	}

	switch cmd {
	case "library.install":
		var m LibraryInstallCmd
		if err := json.Unmarshal(data, &m); err != nil || m.ID == "" {
			c.badRequest(ctx, "bad library.install")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		if err := c.install(ctx, ws, m.ID, m.Templates); err != nil {
			c.badRequest(ctx, err.Error())
			return
		}
	default:
		c.badRequest(ctx, "unknown action: "+cmd)
	}
}

// install writes one catalog entry into a workspace and makes it take effect.
//
// The content comes from the catalog the daemon fetched, never from the command — see LibraryInstallCmd.
// One folder is written with everything the entry carries, so an integration that brings a server and
// the instructions for it lands as ONE extension with one owner and one credential. Everything after
// that is the same path a hand-assembled folder takes, including the refusal: a folder that exists is
// not overwritten.
func (c *conn) install(ctx context.Context, ws installing, id string, templates map[string]string) error {
	item, err := c.library.Item(ctx, id)
	if err != nil {
		return err
	}
	if err := ws.Extensions().Install(item.Package()); err != nil {
		return err
	}
	c.log.Info("installed from the catalog", "ws", ws.Name(), "id", id, "carries", view.Carried(item))
	c.applyInstall(ws, item, templates)
	return nil
}

// applyInstall reloads the workspace and tells every device what is installed now — one list per
// payload the entry brought, because that is how the app groups them.
func (c *conn) applyInstall(ws installing, it library.Item, templates map[string]string) {
	log := c.log.With("ws", ws.Name(), "id", it.ID)
	// A server's handshake takes seconds, so its list goes out FIRST with the new entry marked as
	// connecting — otherwise a device sits on a stale list until the reload finishes and cannot tell
	// "not installed" from "not connected yet".
	if it.Carries(extension.PayloadMCP) {
		first := mcpList(ws)
		first.Items = append(first.Items, view.MCPServer{Name: it.ID, State: view.MCPStateConnecting})
		c.send(context.Background(), first)
	}
	go func() {
		if err := ws.Reload(); err != nil {
			log.Error("reloading the workspace after an install", "err", err)
			return
		}
		if it.Carries(extension.PayloadSkill) {
			c.hub.broadcast(skillList(ws))
		}
		if it.Carries(extension.PayloadPlugin) {
			c.acceptTemplates(ws, it.ID, templates)
			c.hub.broadcast(pluginList(ws))
		}
		if it.Carries(extension.PayloadMCP) {
			c.hub.broadcast(mcpList(ws))
		}
	}()
}

// acceptTemplates accepts, with the plugin just installed, the templates its install review showed:
// each as shown (its hash), so what the owner accepted is exactly what the installed manifest
// declares. One that differs, or is gone, waits on the extension's page.
func (c *conn) acceptTemplates(ws installing, plugin string, templates map[string]string) {
	if len(templates) == 0 {
		return
	}
	log := c.log.With("ws", ws.Name(), "plugin", plugin)
	for _, id := range slices.Sorted(maps.Keys(templates)) {
		if _, err := ws.AcceptDefinition(plugin, id, templates[id]); err != nil {
			log.Warn("a template shown at install was not accepted; it waits", "template", id, "err", err)
			c.badRequest(context.Background(), "installed, but the template "+id+" was not accepted: "+err.Error())
			continue
		}
		log.Info("accepted a template with its plugin", "template", id)
	}
	c.hub.broadcast(PermissionChanged{Type: "permission.changed", Ws: ws.Name()})
	c.hub.broadcast(WidgetList{Type: "widget.list", Ws: ws.Name(), Widgets: view.Widgets(ws.Widgets()),
		Templates: view.WidgetTemplates(ws.WidgetTemplates())})
}

// applyPlugins makes an installed plugin take effect and tells every device what is installed now.
//
// The reload is detached for the reason applySkills gives — it re-runs the whole of discovery, MCP
// handshakes included, on a goroutine so this connection keeps reading. The list goes out AFTER it
// here, unlike a skill's: a plugin's tools exist only once discovery has built them, so a list sent
// first would name a plugin whose tools are not there yet.
func (c *conn) applyPlugins(ws extensions, name string) {
	log := c.log.With("ws", ws.Name(), "plugin", name)
	go func() {
		if err := ws.Reload(); err != nil {
			log.Error("reloading the workspace after a plugin was installed", "err", err)
			return
		}
		c.hub.broadcast(pluginList(ws))
	}()
}

// catalogFrame renders the catalog for the wire.
func catalogFrame(cat *library.Catalog) LibraryCatalog {
	return LibraryCatalog{Type: "library.catalog", Version: cat.Version, Categories: view.LibraryCategories(),
		Entries: view.Library(cat)}
}

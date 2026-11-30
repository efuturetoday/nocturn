package serve

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/view"
	"github.com/efuturetoday/nocturn/internal/widget"
)

// Widgets and watches over the wire (ADR-38): a device lists them with their rendered views, uses a
// widget's controls and refreshes one; the owner (manage) makes, replaces and deletes them and accepts
// what each asks to call. Every change reaches every device as widget.update.

// ── client → server (cmd) ────────────────────────────────────────────────────

// WidgetListCmd requests the widgets and watches, and the templates the plugins offer. Listing is a
// look: paused widgets run again.
type WidgetListCmd struct {
	Cmd string `json:"cmd" tstype:"'widget.list'"`
	Ws  string `json:"ws"`
}

// WidgetFrom names a plugin's widget template and the parameters a person filled in.
type WidgetFrom struct {
	Plugin string            `json:"plugin"`
	ID     string            `json:"id"`
	Params map[string]string `json:"params,omitempty"`
}

// WidgetCreateCmd makes a widget (From a template, or Widget described whole) or a watch (Watch
// described whole). It takes manage. Accept accepts its request as it is at once: the owner made it,
// so the request shown is what they wrote.
type WidgetCreateCmd struct {
	Cmd    string          `json:"cmd" tstype:"'widget.create'"`
	Ws     string          `json:"ws"`
	Name   string          `json:"name"`
	Title  string          `json:"title,omitempty"`
	From   *WidgetFrom     `json:"from,omitempty"`
	Widget json.RawMessage `json:"widget,omitempty" tstype:"{ [key: string]: unknown }"`
	Watch  json.RawMessage `json:"watch,omitempty" tstype:"{ [key: string]: unknown }"`
	Accept bool            `json:"accept,omitempty"`
}

// WidgetSetCmd replaces a widget's or a watch's description; its request waits for the owner again.
// It takes manage.
type WidgetSetCmd struct {
	Cmd    string          `json:"cmd" tstype:"'widget.set'"`
	Ws     string          `json:"ws"`
	Widget json.RawMessage `json:"widget,omitempty" tstype:"{ [key: string]: unknown }"`
	Watch  json.RawMessage `json:"watch,omitempty" tstype:"{ [key: string]: unknown }"`
}

// WidgetNameCmd names one widget or watch: widget.delete (manage), widget.request (manage) and
// widget.refresh.
type WidgetNameCmd struct {
	Cmd  string `json:"cmd" tstype:"'widget.delete' | 'widget.request' | 'widget.refresh'"`
	Ws   string `json:"ws"`
	Name string `json:"name"`
}

// WidgetAcceptCmd accepts a request as shown (Hash), each tool with the cell the request proposes or
// the one named in Cells (allow, ask or off). It takes manage.
type WidgetAcceptCmd struct {
	Cmd   string               `json:"cmd" tstype:"'widget.accept'"`
	Ws    string               `json:"ws"`
	Name  string               `json:"name"`
	Hash  string               `json:"hash"`
	Cells map[string]view.Cell `json:"cells,omitempty"`
}

// WidgetTemplateCmd accepts a plugin template's request as shown (Hash), once for every widget made
// from it (widget.acceptTemplate), or takes that acceptance back (widget.revokeTemplate). It takes
// manage. Installing from the catalog accepts the templates its review showed (library.install).
type WidgetTemplateCmd struct {
	Cmd    string `json:"cmd" tstype:"'widget.acceptTemplate' | 'widget.revokeTemplate'"`
	Ws     string `json:"ws"`
	Plugin string `json:"plugin"`
	ID     string `json:"id"`
	Hash   string `json:"hash,omitempty"`
}

// WidgetControlCmd uses control Index of a widget with the Input its kind takes (a segment's and a
// picker's {"value"}; nothing for a drill-in or an action key).
type WidgetControlCmd struct {
	Cmd   string          `json:"cmd" tstype:"'widget.control'"`
	Ws    string          `json:"ws"`
	Name  string          `json:"name"`
	Index int             `json:"index"`
	Input json.RawMessage `json:"input,omitempty" tstype:"{ [key: string]: unknown }"`
}

// WidgetLayoutCmd arranges Home: its widgets in this order, each at this size. Every name must be a
// widget, at most once, at a size its view kind allows; a widget left out follows in the order it had.
// It takes manage. Every device gets Home as it is then (widget.layout).
type WidgetLayoutCmd struct {
	Cmd  string           `json:"cmd" tstype:"'widget.layout'"`
	Ws   string           `json:"ws"`
	Home []view.WidgetPin `json:"home"`
}

// ── server → client (type) ───────────────────────────────────────────────────

// WidgetList is the widgets and watches, Home's order and sizes, and the templates, replying to
// widget.list.
type WidgetList struct {
	Type      string                `json:"type" tstype:"'widget.list'"`
	Ws        string                `json:"ws"`
	Widgets   []view.Widget         `json:"widgets"`
	Home      []view.WidgetPin      `json:"home"`
	Templates []view.WidgetTemplate `json:"templates"`
}

// WidgetLayout is Home as it is now, every widget in order at its size: broadcast whenever it
// changes (an arrangement, a widget made, removed or given another view).
type WidgetLayout struct {
	Type string           `json:"type" tstype:"'widget.layout'"`
	Ws   string           `json:"ws"`
	Home []view.WidgetPin `json:"home"`
}

// WidgetUpdate is one widget or watch as it is now, broadcast whenever it changes (a run, a status, a
// control, an acceptance); Removed with no Widget when it is gone.
type WidgetUpdate struct {
	Type    string       `json:"type" tstype:"'widget.update'"`
	Ws      string       `json:"ws"`
	Name    string       `json:"name"`
	Removed bool         `json:"removed,omitempty"`
	Widget  *view.Widget `json:"widget,omitempty"`
}

// WidgetRequestInfo is a widget's or a watch's request beside its column, replying to widget.request
// and widget.create and broadcast when one is accepted.
type WidgetRequestInfo struct {
	Type    string             `json:"type" tstype:"'widget.request'"`
	Ws      string             `json:"ws"`
	Request view.WidgetRequest `json:"request"`
}

// WidgetControlResult is what using a control answered: a drill-in's detail ({kind, model}), an
// action key's answer ({answer}); nothing for a choice, whose new view arrives as widget.update.
type WidgetControlResult struct {
	Type   string `json:"type" tstype:"'widget.control'"`
	Ws     string `json:"ws"`
	Name   string `json:"name"`
	Index  int    `json:"index"`
	Result any    `json:"result,omitempty" tstype:"unknown"`
}

// widgetList is the reply to widget.list, and the broadcast after a template's acceptance.
func widgetList(wsName string, ws space) WidgetList {
	return WidgetList{Type: "widget.list", Ws: wsName, Widgets: view.Widgets(ws.Widgets()), Home: view.WidgetHome(ws.Widgets()),
		Templates: view.WidgetTemplates(ws.WidgetTemplates())}
}

// widgetEvent is the broadcast of one engine event: Home as it is now, or the record it names.
func widgetEvent(ws string, e *widget.Engine, ev widget.Event) any {
	if ev.Layout {
		return WidgetLayout{Type: "widget.layout", Ws: ws, Home: view.WidgetHome(e)}
	}
	return widgetUpdate(ws, e, ev)
}

// widgetUpdate is the broadcast of one engine event.
func widgetUpdate(ws string, e *widget.Engine, ev widget.Event) WidgetUpdate {
	msg := WidgetUpdate{Type: "widget.update", Ws: ws, Name: ev.Name, Removed: ev.Removed}
	if ev.Removed {
		return msg
	}
	rec, ok := e.Get(ev.Name)
	if !ok {
		msg.Removed = true
		return msg
	}
	v := view.WidgetOf(rec, e.Controls(ev.Name))
	msg.Widget = &v
	return msg
}

// widgetCmd dispatches a widget.* action.
func (c *conn) widgetCmd(ctx context.Context, cmd string, data []byte) {
	manage := map[string]bool{"widget.create": true, "widget.set": true, "widget.delete": true, "widget.request": true, "widget.accept": true,
		"widget.acceptTemplate": true, "widget.revokeTemplate": true, "widget.layout": true}
	if manage[cmd] && !c.can.manage {
		c.badRequest(ctx, "this device may not change widgets or what they may call: "+cmd)
		return
	}
	switch cmd {
	case "widget.list":
		var m WidgetListCmd
		if json.Unmarshal(data, &m) != nil {
			c.badRequest(ctx, "bad widget.list")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		ws.Widgets().Seen()
		c.send(ctx, widgetList(m.Ws, ws))
	case "widget.layout":
		var m WidgetLayoutCmd
		if json.Unmarshal(data, &m) != nil {
			c.badRequest(ctx, "bad widget.layout")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		// The engine tells every device when Home changed (widget.layout); an arrangement that changes
		// nothing is told to this device alone, so it never waits for an answer.
		before := view.WidgetHome(ws.Widgets())
		if err := ws.Widgets().Arrange(view.PinsOf(m.Home)); err != nil {
			c.badRequest(ctx, "widget.layout: "+err.Error())
			return
		}
		if after := view.WidgetHome(ws.Widgets()); slices.Equal(before, after) {
			c.send(ctx, WidgetLayout{Type: "widget.layout", Ws: m.Ws, Home: after})
		}
	case "widget.create":
		c.widgetCreate(ctx, data)
	case "widget.set":
		var m WidgetSetCmd
		if json.Unmarshal(data, &m) != nil {
			c.badRequest(ctx, "bad widget.set")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		name, err := putDescribed(ws.Widgets(), m.Widget, m.Watch, true)
		if err != nil {
			c.badRequest(ctx, "widget.set: "+err.Error())
			return
		}
		c.sendRequest(ctx, ws, m.Ws, name)
	case "widget.delete", "widget.request", "widget.refresh":
		var m WidgetNameCmd
		if json.Unmarshal(data, &m) != nil {
			c.badRequest(ctx, "bad "+cmd)
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		var err error
		switch cmd {
		case "widget.delete":
			_, err = ws.Widgets().Delete(m.Name)
		case "widget.refresh":
			ws.Widgets().Seen()
			err = ws.Widgets().RunNow(m.Name)
		default:
			c.sendRequest(ctx, ws, m.Ws, m.Name)
		}
		if err != nil {
			c.badRequest(ctx, cmd+": "+err.Error())
		}
	case "widget.accept":
		c.widgetAccept(ctx, data)
	case "widget.acceptTemplate", "widget.revokeTemplate":
		c.widgetTemplate(ctx, cmd, data)
	case "widget.control":
		var m WidgetControlCmd
		if json.Unmarshal(data, &m) != nil {
			c.badRequest(ctx, "bad widget.control")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		ws.Widgets().Seen()
		res, err := ws.Widgets().Use(ctx, m.Name, m.Index, m.Input)
		if err != nil {
			c.badRequest(ctx, "widget.control: "+err.Error())
			return
		}
		c.send(ctx, WidgetControlResult{Type: "widget.control", Ws: m.Ws, Name: m.Name, Index: m.Index, Result: res})
	default:
		c.badRequest(ctx, "unknown action: "+cmd)
	}
}

func (c *conn) widgetCreate(ctx context.Context, data []byte) {
	var m WidgetCreateCmd
	if json.Unmarshal(data, &m) != nil {
		c.badRequest(ctx, "bad widget.create")
		return
	}
	ws, ok := c.workspace(ctx, m.Ws)
	if !ok {
		return
	}
	var name string
	var err error
	switch {
	case m.From != nil && m.Widget == nil && m.Watch == nil:
		name = m.Name
		err = c.fromTemplate(ws, m)
	case m.From == nil:
		name, err = putDescribed(ws.Widgets(), m.Widget, m.Watch, false)
	default:
		err = errors.New("a template or a description, not both")
	}
	if err != nil {
		c.badRequest(ctx, "widget.create: "+err.Error())
		return
	}
	if m.Accept {
		acc, err := ws.StandingAccess(name)
		if err == nil {
			_, err = ws.AcceptStanding(name, acc.Hash, nil)
		}
		if err != nil {
			c.badRequest(ctx, "widget.create: made, but not accepted: "+err.Error())
		} else {
			c.hub.broadcast(PermissionChanged{Type: "permission.changed", Ws: m.Ws})
		}
	}
	c.sendRequest(ctx, ws, m.Ws, name)
}

func (c *conn) fromTemplate(ws space, m WidgetCreateCmd) error {
	for _, t := range ws.WidgetTemplates() {
		if t.Plugin != m.From.Plugin || t.Template.ID != m.From.ID {
			continue
		}
		w, err := t.Template.Instantiate(ws.Widgets().Kinds(), t.Plugin, m.Name, m.From.Params)
		if err != nil {
			return err
		}
		if m.Title != "" {
			w.Title = m.Title
		}
		_, err = ws.Widgets().PutWidget(w, "owner", false)
		return err
	}
	return errors.New("no such template: " + m.From.Plugin + "/" + m.From.ID)
}

// putDescribed makes or replaces a widget or a watch described whole, and returns its name.
func putDescribed(e *widget.Engine, rawWidget, rawWatch json.RawMessage, replace bool) (string, error) {
	switch {
	case rawWidget != nil && rawWatch == nil:
		var w widget.Widget
		if err := json.Unmarshal(rawWidget, &w); err != nil {
			return "", err
		}
		w.Template = nil
		_, err := e.PutWidget(w, "owner", replace)
		return w.Name, err
	case rawWatch != nil && rawWidget == nil:
		var w widget.Watch
		if err := json.Unmarshal(rawWatch, &w); err != nil {
			return "", err
		}
		w.Template = nil
		_, err := e.PutWatch(w, "owner", replace)
		return w.Name, err
	}
	return "", errors.New("a widget or a watch, one of them")
}

func (c *conn) sendRequest(ctx context.Context, ws space, wsName, name string) {
	acc, err := ws.StandingAccess(name)
	if err != nil {
		c.badRequest(ctx, "widget.request: "+err.Error())
		return
	}
	c.send(ctx, WidgetRequestInfo{Type: "widget.request", Ws: wsName, Request: view.WidgetRequestOf(acc)})
}

// widgetAccept accepts a request and tells every device: it changes the tree.
func (c *conn) widgetAccept(ctx context.Context, data []byte) {
	var m WidgetAcceptCmd
	if json.Unmarshal(data, &m) != nil {
		c.badRequest(ctx, "bad widget.accept")
		return
	}
	cells := make(map[string]permtree.Cell, len(m.Cells))
	for tool, name := range m.Cells {
		cell, ok := view.CellOf(name)
		if !ok {
			c.badRequest(ctx, "widget.accept: cell of "+tool+" must be allow, ask or off")
			return
		}
		cells[tool] = cell
	}
	ws, ok := c.workspace(ctx, m.Ws)
	if !ok {
		return
	}
	rules, err := ws.AcceptStanding(m.Name, m.Hash, cells)
	if err != nil {
		c.badRequest(ctx, "widget.accept: "+err.Error())
		return
	}
	c.log.Info("accepted a widget's request", "ws", m.Ws, "name", m.Name, "rules", len(rules))
	acc, err := ws.StandingAccess(m.Name)
	if err != nil {
		c.failed(ctx, "widget.accept", err)
		return
	}
	c.hub.broadcast(WidgetRequestInfo{Type: "widget.request", Ws: m.Ws, Request: view.WidgetRequestOf(acc)})
	c.hub.broadcast(PermissionChanged{Type: "permission.changed", Ws: m.Ws})
}

// widgetTemplate accepts or revokes a template's definition and tells every device: it changes the
// tree, and every widget made from the template.
func (c *conn) widgetTemplate(ctx context.Context, cmd string, data []byte) {
	var m WidgetTemplateCmd
	if json.Unmarshal(data, &m) != nil || m.Plugin == "" || m.ID == "" {
		c.badRequest(ctx, "bad "+cmd)
		return
	}
	ws, ok := c.workspace(ctx, m.Ws)
	if !ok {
		return
	}
	var err error
	if cmd == "widget.acceptTemplate" {
		var rules []permtree.Rule
		rules, err = ws.AcceptDefinition(m.Plugin, m.ID, m.Hash)
		if err == nil {
			c.log.Info("accepted a template's request", "ws", m.Ws, "template", m.Plugin+"/"+m.ID, "rules", len(rules))
		}
	} else {
		err = ws.RevokeDefinition(m.Plugin, m.ID)
	}
	if err != nil {
		c.badRequest(ctx, cmd+": "+err.Error())
		return
	}
	c.hub.broadcast(widgetList(m.Ws, ws))
	c.hub.broadcast(PermissionChanged{Type: "permission.changed", Ws: m.Ws})
}

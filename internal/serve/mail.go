package serve

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/efuturetoday/nocturn/internal/view"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// The workspace's mailbox (ADR-17), as the owner sets it up and reviews it from a device: the
// connection of the built-in Mail extension. Its account, set up (and logged in to before anything is
// written), edited, checked and removed; the steps are `nocturn mail`'s (workspace.SetupMail and
// CheckMail), and the daemon reloads after a change so the mail tools follow it.
//
// Every action takes `manage`, the account too: which mailbox the assistant reads is the owner's to
// know. A setup carries the mailbox's password, the one thing on this wire nothing else may read: it
// is refused on a connection that is not private (transport.go), as secretsource.add is, sent once and
// never sent back. An edit without a password logs in with the ones the mailbox's shard holds and may
// go over any connection.

// MailShowCmd requests a workspace's mailbox (client → server).
type MailShowCmd struct {
	Cmd string `json:"cmd" tstype:"'mail.show'"`
	Ws  string `json:"ws"`
}

// MailSetupCmd sets up the workspace's mailbox, or edits it (client → server). IMAP and SMTP are
// host:port, found from the address when empty on a first setup. Password is the mailbox's, for both
// servers; empty keeps the stored ones (an edit, which then names both servers). The servers are
// logged in to before anything is written.
type MailSetupCmd struct {
	Cmd      string `json:"cmd" tstype:"'mail.setup'"`
	Ws       string `json:"ws"`
	User     string `json:"user"`
	From     string `json:"from,omitempty"`
	IMAP     string `json:"imap,omitempty"`
	SMTP     string `json:"smtp,omitempty"`
	Password string `json:"password,omitempty"`
}

// MailCheckCmd logs in to the mailbox as it is configured and lists its newest message (client →
// server).
type MailCheckCmd struct {
	Cmd string `json:"cmd" tstype:"'mail.check'"`
	Ws  string `json:"ws"`
}

// MailRemoveCmd removes the workspace's mailbox: its account and both passwords (client → server).
type MailRemoveCmd struct {
	Cmd string `json:"cmd" tstype:"'mail.remove'"`
	Ws  string `json:"ws"`
}

// MailAccount answers mail.show, and is sent to every device that may manage after the mailbox
// changed (server → client).
type MailAccount struct {
	Type string `json:"type" tstype:"'mail.account'"`
	Ws   string `json:"ws"`
	// Mailbox is the account; absent when the workspace has none.
	Mailbox *view.Mailbox `json:"mailbox,omitempty"`
	// Private says the connection it is sent on may carry the password: TLS, the machine the daemon
	// runs on, or a peer on the home network. Over any other, a setup with a password is refused.
	Private bool `json:"private"`
}

// MailChecked says how a check of the mailbox went, to the device that asked (server → client).
type MailChecked struct {
	Type string `json:"type" tstype:"'mail.checked'"`
	Ws   string `json:"ws"`
	OK   bool   `json:"ok"`
	// Text is what the check found ("logged in; 1 message listed") or why it failed.
	Text string `json:"text"`
}

// mailTimeout bounds a setup or a check, which log in to two servers.
const mailTimeout = 45 * time.Second

// notPrivateMail is what a setup with a password over a connection that is not private is refused with.
const notPrivateMail = "refused: this connection is neither encrypted nor from the home network, so the mailbox's " +
	"password would cross the internet in clear. Set the mailbox up from the home network, on the machine nocturn " +
	"runs on (printf %s \"$PASSWORD\" | nocturn mail setup --user …), or reach nocturn over TLS"

// mailCmd dispatches a mail.* action.
func (c *conn) mailCmd(ctx context.Context, cmd string, data []byte) {
	if !c.can.manage {
		c.badRequest(ctx, "this device may not manage the mailbox")
		return
	}
	switch cmd {
	case "mail.show":
		var m MailShowCmd
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad mail.show")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		acct, err := mailAccount(ws)
		if err != nil {
			c.badRequest(ctx, "mail.show: the mailbox cannot be read: "+err.Error())
			return
		}
		acct.Private = c.private
		c.send(ctx, acct)

	case "mail.setup":
		var m MailSetupCmd
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad mail.setup") // never the decoder's text: it may quote the password
			return
		}
		password := []byte(m.Password)
		m.Password = ""
		if len(password) > 0 && !c.private {
			clear(password)
			c.log.Warn("mail setup refused: the connection is not private")
			c.badRequest(ctx, "mail.setup: "+notPrivateMail)
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			clear(password)
			return
		}
		setup := workspace.MailSetup{User: strings.TrimSpace(m.User), From: strings.TrimSpace(m.From),
			IMAP: strings.TrimSpace(m.IMAP), SMTP: strings.TrimSpace(m.SMTP)}
		// Not on this goroutine: it logs in to two servers.
		go func() {
			defer clear(password)
			work, cancel := context.WithTimeout(context.WithoutCancel(ctx), mailTimeout)
			defer cancel()
			if err := ws.SetupMailbox(work, setup, password); err != nil {
				why := redactPassword(err.Error(), string(password))
				c.log.Warn("could not set up the mailbox", "ws", ws.Name(), "user", setup.User, "err", why)
				c.send(ctx, newError("mail.setup: "+why))
				return
			}
			c.log.Info("mailbox set up", "ws", ws.Name(), "user", setup.User, "password", len(password) > 0)
			c.applyMailbox(ws)
		}()

	case "mail.check":
		var m MailCheckCmd
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad mail.check")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		go func() {
			work, cancel := context.WithTimeout(context.WithoutCancel(ctx), mailTimeout)
			defer cancel()
			n, err := ws.CheckMailbox(work)
			got := MailChecked{Type: "mail.checked", Ws: ws.Name(), OK: err == nil}
			switch {
			case err != nil:
				got.Text = err.Error()
			case n == 0:
				got.Text = "logged in; the inbox is empty"
			default:
				got.Text = "logged in; the newest message listed"
			}
			c.send(ctx, got)
		}()

	case "mail.remove":
		var m MailRemoveCmd
		if err := json.Unmarshal(data, &m); err != nil {
			c.badRequest(ctx, "bad mail.remove")
			return
		}
		ws, ok := c.workspace(ctx, m.Ws)
		if !ok {
			return
		}
		if err := ws.RemoveMailbox(); err != nil {
			c.badRequest(ctx, "mail.remove: could not remove it: "+err.Error())
			return
		}
		c.log.Info("mailbox removed", "ws", ws.Name())
		c.applyMailbox(ws)

	default:
		c.badRequest(ctx, "unknown action: "+cmd)
	}
}

// applyMailbox reloads the workspace after its mailbox changed, so its tools follow it, then tells
// every device that may manage how the mailbox stands.
func (c *conn) applyMailbox(ws space) {
	go func() {
		if err := ws.Reload(); err != nil {
			c.log.Error("reloading the workspace after the mailbox changed", "ws", ws.Name(), "err", err)
		}
		acct, err := mailAccount(ws)
		if err != nil {
			c.log.Error("the mailbox cannot be read", "ws", ws.Name(), "err", err)
			return
		}
		for _, private := range []bool{false, true} {
			acct.Private = private
			c.hub.broadcastTo(func(o *conn) bool { return o.can.manage && o.private == private }, acct)
		}
	}()
}

func mailAccount(ws mailbox) (MailAccount, error) {
	m, ok, err := ws.Mailbox()
	if err != nil {
		return MailAccount{}, err
	}
	out := MailAccount{Type: "mail.account", Ws: ws.Name()}
	if ok {
		v := view.MailboxOf(m)
		out.Mailbox = &v
	}
	return out, nil
}

// redactPassword is text with the password taken out, as a server's refusal might quote it.
func redactPassword(text, password string) string {
	if password == "" {
		return text
	}
	return strings.ReplaceAll(text, password, "[redacted]")
}

package serve

import (
	"strings"
	"testing"
)

// The mailbox is shown to a device that manages, without a password; a setup that carries one is
// refused over a connection that is not private, before anything is tried, and the error does not
// quote it.
func TestMail_ShowAndPrivateSetup(t *testing.T) {
	owner, other, _, _ := sourceConns(t)
	var seen []any
	other.run(t, map[string]any{"cmd": "mail.show", "ws": "main"})
	if got := awaitMsg(t, other, &seen, anyOf[MailAccount]); got.Mailbox != nil || got.Private {
		t.Fatalf("no mailbox yet, over the LAN: %+v", got)
	}
	owner.run(t, map[string]any{"cmd": "mail.show", "ws": "main"})
	if got := awaitMsg(t, owner, &seen, anyOf[MailAccount]); !got.Private {
		t.Fatalf("the private connection is told it is not: %+v", got)
	}
	other.run(t, map[string]any{"cmd": "mail.setup", "ws": "main", "user": "ich@home.example", "password": "mail-pw-on-the-wire"})
	e := awaitMsg(t, other, &seen, func(e ErrorEvent) bool { return strings.HasPrefix(e.Text, "mail.setup:") })
	if !strings.Contains(e.Text, "neither encrypted") || strings.Contains(e.Text, "mail-pw-on-the-wire") {
		t.Fatalf("a password over the LAN: %q", e.Text)
	}
	other.run(t, map[string]any{"cmd": "mail.setup", "ws": "main", "user": "ich@home.example", "imap": "a:1", "smtp": "b:2"})
	e = awaitMsg(t, other, &seen, func(e ErrorEvent) bool { return strings.HasPrefix(e.Text, "mail.setup:") })
	if !strings.Contains(e.Text, "no mailbox yet") {
		t.Fatalf("an edit of no mailbox: %q", e.Text)
	}
}

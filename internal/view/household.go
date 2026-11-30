package view

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/mcp"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/ssh"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// Grant is one rule of the chat columns of the permission tree: what a chat may do at a node, and on
// a target pattern under it, without asking again (or, set by the owner, what it may not).
type Grant struct {
	// Node is the tool, "builtin/http_read", "mcp/portainer/deploy_stack", or a group of them.
	Node string `json:"node"`
	// Target is the pattern under the node, "" for the node itself.
	Target string `json:"target,omitempty"`
	// Chat is the one chat a timed rule holds for; "" is every chat.
	Chat string `json:"chat,omitempty"`
	// Cell is "allow", "ask" or "off".
	Cell string `json:"cell"`
	// Until is when a timed rule stops counting, RFC3339; "" never. The distinction is the whole of
	// what a person needs to judge one: "for a while" and "always" are different answers, and only
	// the second accumulates.
	Until string `json:"until,omitempty"`
	// Source is who set it: "owner", "answer in chat <id>", "migrated from grants.json", ….
	Source string `json:"source"`
}

// Grants is what the workspace's chats may do without asking again, by node, target and chat.
func Grants(p Permissions) []Grant {
	return items(p.ChatRules(), func(r permtree.Rule) Grant {
		g := Grant{Node: r.Node, Target: r.Target, Cell: r.Cell.String(), Source: string(r.Source)}
		g.Chat, _ = strings.CutPrefix(string(r.Holder), string(permtree.InChat("")))
		if !r.Until.IsZero() {
			g.Until = r.Until.Format(time.RFC3339)
		}
		return g
	})
}

// SSHHost is a host key the owner trusted: ssh_exec runs a command on the host only while it presents
// exactly this key.
type SSHHost struct {
	// Host is the host with its port when that is not 22.
	Host string `json:"host"`
	// Type is the key's algorithm ("ssh-ed25519"), Fingerprint its SHA256 fingerprint ("SHA256:…").
	Type        string `json:"type"`
	Fingerprint string `json:"fingerprint"`
	// Added is when it was trusted, RFC3339; By the holder whose call asked ("chat:<id>").
	Added string `json:"added"`
	By    string `json:"by,omitempty"`
}

// SSHHosts is the trusted host keys, by host.
func SSHHosts(keys []ssh.HostKey) []SSHHost {
	return items(keys, func(k ssh.HostKey) SSHHost {
		return SSHHost{Host: k.Host, Type: k.Type, Fingerprint: k.Fingerprint, Added: k.Added.Format(time.RFC3339), By: k.By}
	})
}

// SSHKey is an SSH key the assistant may log in with, as the SSH page lists it beside the host keys:
// where it logs in and where it is kept, never its material.
type SSHKey struct {
	// Alias is its secret's name: "vault/nas-admin", or a source item's alias.
	Alias string `json:"alias"`
	// Label is a source item's own name; absent for an entry of nocturn's vault.
	Label string `json:"label,omitempty"`
	// Source is where it is kept: "vault", or the name of the source it is an item of.
	Source string `json:"source"`
	// Logins are "user@host:port", each a place it logs in.
	Logins []string `json:"logins"`
	// Warning is why it cannot be used; absent when it can.
	Warning string `json:"warning,omitempty"`
}

// SSHKeys is the SSH keys of the permission tree, by alias.
func SSHKeys(in []workspace.SSHLogin) []SSHKey {
	return items(in, func(l workspace.SSHLogin) SSHKey {
		logins := l.Logins
		if logins == nil {
			logins = []string{}
		}
		return SSHKey{Alias: l.Alias, Label: l.Label, Source: l.Source, Logins: logins, Warning: l.Warning}
	})
}

// Mailbox is the workspace's mailbox, the connection of the built-in Mail extension: its account and
// which passwords are stored, never their values.
type Mailbox struct {
	// User is the login, usually the address; From the address mail is sent as.
	User string `json:"user"`
	From string `json:"from"`
	// IMAP and SMTP are the servers, host:port.
	IMAP string `json:"imap"`
	SMTP string `json:"smtp"`
	// IMAPPassword and SMTPPassword say a password is stored for each server.
	IMAPPassword bool `json:"imapPassword"`
	SMTPPassword bool `json:"smtpPassword"`
}

// MailboxOf is the mailbox as a surface shows it.
func MailboxOf(m workspace.Mailbox) Mailbox {
	return Mailbox{User: m.User, From: m.From, IMAP: m.IMAPAddr, SMTP: m.SMTPAddr,
		IMAPPassword: m.IMAPPassword, SMTPPassword: m.SMTPPassword}
}

// Platform is what a device runs on, which selects its push provider (ios → APNs, android → FCM).
type Platform string

const (
	PlatformIOS     Platform = "ios"
	PlatformAndroid Platform = "android"
	PlatformWeb     Platform = "web"
)

// Device is one paired device: what it is called, what it is, and when it was last seen.
//
// The registry's bearer hash and push token have no field here at all. auth.Store.List blanks both
// already; a field that does not exist cannot be filled in later by a change somewhere else.
type Device struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Class    string    `json:"class,omitempty"` // app | web | appliance | tool | agent
	Platform Platform  `json:"platform,omitempty"`
	Added    time.Time `json:"added"`
	LastUsed time.Time `json:"lastUsed,omitzero"`
}

// Devices is the household's roster, nil when the registry holds none.
func Devices(h Household) []Device { return DevicesOf(h.List()) }

// DevicesOf is the view of devices already listed.
func DevicesOf(devices []auth.Device) []Device {
	return list(devices, func(d auth.Device) Device {
		return Device{
			ID: d.ID, Name: d.Name, Class: string(d.Class), Platform: Platform(d.Platform),
			Added: d.Added, LastUsed: d.LastUsed,
		}
	})
}

// Join is one device waiting to join, with the code a person reads out to it.
type Join struct {
	JoinID   string   `json:"joinId"`
	Name     string   `json:"name"`
	Platform Platform `json:"platform,omitempty"`
	Code     string   `json:"code"`
}

// Joins is the open joins, codes included. Whoever sees one can complete the join, so a surface shows
// this only to a holder that may enrol.
func Joins(h Household) []Join { return JoinsOf(h.PendingJoins()) }

// JoinsOf is the view of joins already listed.
func JoinsOf(joins []auth.PendingJoin) []Join {
	return list(joins, func(j auth.PendingJoin) Join {
		return Join{JoinID: j.JoinID, Name: j.Name, Platform: Platform(j.Platform), Code: j.Code}
	})
}

// Account is one MCP server a person can sign in to, and whether a token is held for it. The token
// never travels; this says only that there is one.
type Account struct {
	Server    string `json:"server"`
	Connected bool   `json:"connected"`
}

// Accounts is the view of the sign-ins mcp.Auth lists, nil when it lists none.
func Accounts(accounts []mcp.Account) []Account {
	return list(accounts, func(a mcp.Account) Account {
		return Account{Server: a.Server, Connected: a.Connected}
	})
}

// Workspace is one workspace the daemon serves. Name is its identity — the directory, the input to
// its vault key, the ws field on every command — and Title is only what to show.
type Workspace struct {
	Name    string `json:"name"`
	Title   string `json:"title"`
	Default bool   `json:"default,omitempty"` // the one the daemon recreates at start, never deleted
	// ForAWhileMs is how long an answer "for a while" lasts in this workspace (workspace.json
	// "forAWhile"), in milliseconds; 0 when the workspace does not say.
	ForAWhileMs int64 `json:"forAWhileMs,omitempty"`
}

// whiled is a workspace that knows how long "for a while" lasts in it.
type whiled interface {
	ForAWhile() time.Duration
}

// Workspaces is the open workspaces sorted by name — a set that reshuffles itself between two looks
// is unreadable.
func Workspaces[W Named](open []W) []Workspace {
	out := items(open, func(w W) Workspace {
		v := Workspace{Name: w.Name(), Title: w.Title(), Default: w.Name() == workspace.DefaultWorkspace}
		if t, ok := any(w).(whiled); ok {
			v.ForAWhileMs = t.ForAWhile().Milliseconds()
		}
		return v
	})
	slices.SortFunc(out, func(a, b Workspace) int { return cmp.Compare(a.Name, b.Name) })
	return out
}

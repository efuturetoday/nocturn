package mail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	netmail "net/mail"
	"sync"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/secret"
)

// This file is the seam between the mailbox and the model. The three reading tools are ungated and
// sending is not, and the asymmetry is the whole design: reading is context, sending is an effect in
// the world that no one can take back. See ADR-17. Saving an attachment is a write into the
// workspace, gated as every file write is (ADR-42).

// maxLimit bounds how many messages one call may return. Not a performance limit — a cost one: a
// listing is folded into the model's context verbatim, and a mailbox has no upper bound.
const maxLimit = 50

// defaultLimit is what a call that names no limit gets: a screenful, not a mailbox.
const defaultLimit = 10

// Config is what the mail tools need. The workspace assembles it: this package holds no vault handle
// and reads no configuration file.
type Config struct {
	// Name is the extension this mailbox belongs to. It appears in the one place a person needs it:
	// the sentence that says which command seeds the missing password.
	Name string

	// Account is the mailbox. Its password is NOT in it — see Password.
	Account Account

	// Password resolves a vault entry by name (CredentialIMAP, CredentialSMTP) at call time.
	// It is a function because secret.Store deliberately exposes presence and never value: the
	// workspace holds the vault handle and hands the value down, so the read stays at the composition
	// root instead of spreading into every package that needs a credential.
	Password func(name string) (string, bool)

	// Scanner blocks a stored secret on its way out and redacts one echoed back in. Nil = no scanning,
	// which is a workspace with no vault unlocked rather than a decision made here.
	Scanner *secret.Scanner

	// Files is where attachments come from and where a saved one goes: the workspace's mount and
	// its kept files. Nil = a message carries no attachments and none is saved.
	Files Files

	// Log traces the effects — which folder was read, which recipients a message went to. Nil = silent.
	Log *slog.Logger
}

// Mailbox is the mail tool group, and it owns the ONE connection this workspace keeps open.
//
// One, not a pool: a Client carries a selected folder, so concurrent use would race over which folder
// is open, and IMAP servers count sessions per account with a low ceiling. Access is serialised under
// mu, which costs nothing here — there is a single caller, a turn, and it asks one thing at a time.
type Mailbox struct {
	name     string
	acct     Account
	password func(name string) (string, bool)
	scanner  *secret.Scanner
	files    Files
	log      *slog.Logger

	// The two effect paths, swappable so the tests drive the gate and the scanner without a server.
	// Production never sets them; New fills in Dial and Send.
	dial func(ctx context.Context, acct Account, password string) (*Client, error)
	send func(ctx context.Context, acct Account, password string, msg Outgoing) error

	// mu guards the kept connection AND is held across the operation running on it. That is the usual
	// advice inverted on purpose: the thing being protected IS the connection, and a Client carries
	// one selected folder, so two operations overlapping is a folder race rather than a speed-up.
	// Serialising is the feature.
	mu   sync.Mutex
	conn *Client // nil = nothing open right now
	idle *time.Timer
	// gen counts how often the connection was handed out. The reaper captures the value it was armed
	// with and drops nothing if it has moved: a timer that has already fired cannot be cancelled, so
	// without this it would close a connection that was used again while it waited on mu — one
	// pointless reconnect, arriving at random, which is the worst kind to chase.
	gen       int
	idleAfter time.Duration // 0 = idleTimeout; only a test sets it
	closed    bool
}

// New builds the mail tool group.
func New(cfg Config) *Mailbox {
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	name := cfg.Name
	if name == "" {
		name = "mail"
	}
	return &Mailbox{
		name:     name,
		acct:     cfg.Account,
		password: cfg.Password,
		scanner:  cfg.Scanner,
		files:    cfg.Files,
		log:      log,
		dial:     Dial,
		send:     Send,
	}
}

// Account is the account the mailbox was built for.
func (m *Mailbox) Account() Account { return m.acct }

// The names of the tools that are referred to elsewhere: the permission rule names each built-in
// tool, and the documentation has a page per tool.
const (
	SendTool           = "mail_send"
	AttachmentSaveTool = "mail_attachment_save"
)

// maxSaveBytes bounds an attachment saved into the workspace: a sender decides how large it is.
const maxSaveBytes = 25 << 20

// Tools exposes the five mail tools.
//
// Searching is its own tool rather than a flag on listing, because the tool the model picks IS the
// intent — the same split as http_read against http_write. And sending is its own tool for a harder
// reason: it is the one that goes through the gate, so it must not be reachable by passing a field to
// something that reads.
func (m *Mailbox) Tools() ([]agentkit.Tool, error) {
	list, err := agentkit.NewTool("mail_list",
		"List the newest messages in a mail folder (newest first). Returns their UID, sender, subject, date and whether they are unread. Reading does not mark anything as read.",
		m.list,
		agentkit.WithSchema(agentkit.Object(
			agentkit.Prop("folder", agentkit.String("Folder to list (default INBOX)")),
			agentkit.Prop("limit", agentkit.Integer("How many messages (default 10, max 50)")),
		)),
	)
	if err != nil {
		return nil, err
	}
	search, err := agentkit.NewTool("mail_search",
		"Search the mailbox on the server. Matches text anywhere in a message, optionally narrowed by sender and by a date floor. Returns message headers, newest first. This is a substring search, not a semantic one.",
		m.search,
		agentkit.WithSchema(agentkit.Object(
			agentkit.Prop("text", agentkit.String("Text to find anywhere in the message")),
			agentkit.Prop("from", agentkit.String("Only messages whose sender contains this")),
			agentkit.Prop("since", agentkit.String("Only messages on or after this date (YYYY-MM-DD)")),
			agentkit.Prop("folder", agentkit.String("Folder to search (default INBOX)")),
			agentkit.Prop("limit", agentkit.Integer("How many messages (default 10, max 50)")),
		)),
	)
	if err != nil {
		return nil, err
	}
	read, err := agentkit.NewTool("mail_read",
		"Read one message by its UID, as plain text. A message with no plain-text part comes back with an empty body. "+
			"Its attachments are listed (id, name, type, size); mail_attachment_save saves one into the workspace.",
		m.read,
		agentkit.WithSchema(agentkit.Object(
			agentkit.Prop("uid", agentkit.Integer("The message UID, as returned by mail_list or mail_search")),
			agentkit.Prop("folder", agentkit.String("Folder the message is in (default INBOX)")),
		).Require("uid")),
	)
	if err != nil {
		return nil, err
	}
	send, err := agentkit.NewTool(SendTool,
		"Send a message from the household's own address. This leaves the household and cannot be undone; each recipient requires approval. "+
			"It may carry files nocturn holds: a workspace file by its path (a document in knowledge/ too), or a picture of this conversation by its ref.",
		m.sendTool,
		agentkit.WithSchema(agentkit.Object(
			agentkit.Prop("to", agentkit.Array(agentkit.String("A recipient address").WithFormat(agentkit.FormatEmail), "Recipient addresses")),
			agentkit.Prop("subject", agentkit.String("Subject line")),
			agentkit.Prop("body", agentkit.String("Message text in Markdown: **bold**, *italics*, lists (- or 1.), "+
				"[links](https://…) and > quotes. A line break stays a line break. No HTML: it is sent as the text it is.").
				WithFormat(agentkit.FormatMarkdown)),
			agentkit.Prop("attachments", agentkit.Array(agentkit.Object(
				agentkit.Prop("path", agentkit.String("A workspace-relative path, e.g. knowledge/invoice.pdf")),
				agentkit.Prop("ref", agentkit.String("The ref of a picture this conversation carries, instead of a path")),
				agentkit.Prop("name", agentkit.String("The file name it is sent under (default: the path's own name)")),
			).WithFormat(agentkit.FormatAttachment),
				fmt.Sprintf("Files to attach, at most %d and %d MiB together", MaxAttachments, MaxAttachmentBytes>>20))),
		).Require("to", "subject", "body")),
	)
	if err != nil {
		return nil, err
	}
	save, err := agentkit.NewTool(AttachmentSaveTool,
		"Save one attachment of a message into the workspace, so the file tools and document tools can read it. "+
			"This is a write and may require approval; it never overwrites a file.",
		m.saveTool,
		agentkit.WithSchema(agentkit.Object(
			agentkit.Prop("message", agentkit.Integer("The message UID, as returned by mail_list or mail_search")),
			agentkit.Prop("attachment", agentkit.String("The attachment's id, as mail_read lists it")),
			agentkit.Prop("path", agentkit.String("Workspace-relative path to save it to (default mail/<its name>)")),
			agentkit.Prop("folder", agentkit.String("Folder the message is in (default INBOX)")),
		).Require("message", "attachment")),
	)
	if err != nil {
		return nil, err
	}
	// Each recipient is a target: they are at "/to". A saved attachment's path is its target, at
	// "/path" (or the default the tool makes when there is none).
	// Listing, searching and reading peek: they mark nothing as read, so they only read. Saving writes
	// into the workspace, so it does not.
	return []agentkit.Tool{
		gate.WithReadOnly(list), gate.WithReadOnly(search), gate.WithReadOnly(read),
		gate.WithTargets(send, "/to"), gate.WithTargets(save, "/path"),
	}, nil
}

// idleTimeout is how long an unused connection is kept. An authenticated IMAP session is a slot the
// household's own server counts, so holding one open for a mailbox nobody is reading is borrowing
// something for nothing. Long enough that a conversation ("what came in?" … "read the second one")
// stays on one login; short enough that an idle daemon holds no sockets.
const idleTimeout = 5 * time.Minute

// withClient runs one operation on the kept connection, opening one if there is none.
//
// It retries ONCE on a transport failure, and that is safe only because everything routed through
// here is a read. A server drops an idle session whenever it likes, so the alternative to a retry is
// an error the person sees instead of their mail. Sending never comes through here: a retry on a
// half-delivered DATA sends the message twice, and no amount of convenience pays for that.
func (m *Mailbox) withClient(ctx context.Context, fn func(*Client) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return errors.New("mail: the mailbox is closed")
	}

	c, fresh, err := m.clientLocked(ctx)
	if err != nil {
		return err
	}
	err = fn(c)
	if err == nil || !isTransport(err) {
		m.armIdleLocked()
		return err
	}

	// A connection that failed at the transport is not a connection any more, so it goes — whether or
	// not a retry follows, and that is why this comes BEFORE the fresh check rather than inside the
	// retry below. Keeping it would not keep anything: the next operation would spend a round trip
	// discovering the same dead socket, and it would only find its way back here if that second
	// failure were classified as transport too. isTransport does not recognise a protocol desync, so
	// "it heals itself eventually" is not a property this code has.
	m.dropLocked()
	if fresh {
		// Opened by this very call, so the failure is real and not a stale socket. Retrying it would
		// be an endless pair of logins. Nothing is kept now, which arming settles by stopping the
		// reaper that was watching the connection we just closed.
		m.armIdleLocked()
		return err
	}

	// It was one we had lying about and the server had since hung up. Dial again, run once more.
	m.log.Info("mail: reconnecting", "reason", err)
	c, _, err = m.clientLocked(ctx)
	if err != nil {
		return err
	}
	if err = fn(c); err != nil && isTransport(err) {
		m.dropLocked() // a moment-old connection, same rule — and one retry is the whole budget
	}
	m.armIdleLocked()
	return err
}

// clientLocked returns the kept connection, or opens one. fresh says whether it was opened just now —
// a failure on a connection this call created is a real failure, not a stale socket, so it must not
// be retried into an endless pair of logins.
func (m *Mailbox) clientLocked(ctx context.Context) (c *Client, fresh bool, err error) {
	if m.conn != nil {
		return m.conn, false, nil
	}
	password, ok := m.password(CredentialIMAP)
	if !ok {
		return nil, false, fmt.Errorf("no mail password stored — set it with: nocturn secret set %s/%s", m.name, CredentialIMAP)
	}
	conn, err := m.dial(ctx, m.acct, password)
	if err != nil {
		return nil, false, err
	}
	m.conn = conn
	return conn, true, nil
}

// dropLocked closes and forgets the connection, ignoring the error: it is already broken, which is
// why we are here.
func (m *Mailbox) dropLocked() {
	if m.conn != nil {
		_ = m.conn.Close()
		m.conn = nil
	}
}

// armIdleLocked (re)starts the reaper that closes an unused connection.
func (m *Mailbox) armIdleLocked() {
	if m.idle != nil {
		m.idle.Stop() // may return false: it can have fired already and be waiting on mu — see gen
	}
	if m.conn == nil {
		return
	}
	m.gen++
	gen := m.gen
	after := m.idleAfter
	if after == 0 {
		after = idleTimeout
	}
	m.idle = time.AfterFunc(after, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.gen != gen {
			return // used again since this reaper was armed
		}
		m.dropLocked()
	})
}

// Close releases the connection. Idempotent, and after it every operation fails rather than quietly
// opening a new session on a workspace that is being taken down.
func (m *Mailbox) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	if m.idle != nil {
		m.idle.Stop()
		m.idle = nil
	}
	m.dropLocked()
}

// isTransport reports whether an error means the connection is gone rather than the request being
// wrong. The distinction is load-bearing: a retry on "no such UID" hides a real answer behind a
// second login, and doubles every future investigation.
func isTransport(err error) bool {
	if errors.Is(err, ErrNotFound) {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr)
}

func (m *Mailbox) list(ctx context.Context, args string) (string, error) {
	var a struct {
		Folder string `json:"folder"`
		Limit  int    `json:"limit"`
	}
	if err := json.Unmarshal([]byte(args), &a); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	folder := folderOrDefault(a.Folder)
	var headers []Header
	if err := m.withClient(ctx, func(c *Client) (err error) {
		headers, err = c.List(ctx, folder, limitOrDefault(a.Limit))
		return err
	}); err != nil {
		return "", err
	}
	m.log.Debug("mail listed", "folder", folder, "messages", len(headers))
	return m.renderHeaders(headers)
}

func (m *Mailbox) search(ctx context.Context, args string) (string, error) {
	var a struct {
		Text   string `json:"text"`
		From   string `json:"from"`
		Since  string `json:"since"`
		Folder string `json:"folder"`
		Limit  int    `json:"limit"`
	}
	if err := json.Unmarshal([]byte(args), &a); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	q := Query{Text: a.Text, From: a.From, Limit: limitOrDefault(a.Limit)}
	if a.Since != "" {
		since, err := time.Parse(time.DateOnly, a.Since)
		if err != nil {
			return "", fmt.Errorf("invalid since %q: expected YYYY-MM-DD", a.Since)
		}
		q.Since = since
	}
	folder := folderOrDefault(a.Folder)
	var headers []Header
	if err := m.withClient(ctx, func(c *Client) (err error) {
		headers, err = c.Search(ctx, folder, q)
		return err
	}); err != nil {
		return "", err
	}
	m.log.Debug("mail searched", "folder", folder, "matches", len(headers))
	return m.renderHeaders(headers)
}

func (m *Mailbox) read(ctx context.Context, args string) (string, error) {
	var a struct {
		UID    uint32 `json:"uid"`
		Folder string `json:"folder"`
	}
	if err := json.Unmarshal([]byte(args), &a); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	if a.UID == 0 {
		return "", errors.New("missing required field: uid")
	}
	folder := folderOrDefault(a.Folder)
	var msg Message
	if err := m.withClient(ctx, func(c *Client) (err error) {
		msg, err = c.Read(ctx, folder, a.UID)
		return err
	}); err != nil {
		return "", err
	}
	// The reader stops one byte past its limit, so anything longer was cut there rather than ending.
	if len(msg.Text) > maxBodyBytes {
		msg.Text = msg.Text[:maxBodyBytes] + "\n[…truncated]"
	}
	m.log.Debug("mail read", "folder", folder, "uid", a.UID)
	atts := make([]map[string]any, 0, len(msg.Attachments))
	for _, a := range msg.Attachments {
		atts = append(atts, map[string]any{"id": a.ID, "name": a.Name, "type": a.MIME, "size": a.Size})
	}
	return m.marshalRedacted(map[string]any{
		"uid":         msg.UID,
		"from":        msg.From,
		"to":          msg.To,
		"subject":     msg.Subject,
		"date":        msg.Date.Format(time.RFC3339),
		"body":        msg.Text,
		"attachments": atts,
	})
}

// saveTool saves one attachment of a message into the workspace. The order is the one every write
// keeps: the attachment is fetched (a read, as mail_read is), its path is settled, and Files.Save asks
// the gate about that path as a file write before it writes anything.
func (m *Mailbox) saveTool(ctx context.Context, args string) (string, error) {
	var a struct {
		Message    uint32 `json:"message"`
		Attachment string `json:"attachment"`
		Path       string `json:"path"`
		Folder     string `json:"folder"`
	}
	if err := json.Unmarshal([]byte(args), &a); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	if a.Message == 0 {
		return "", errors.New("missing required field: message")
	}
	if a.Attachment == "" {
		return "", errors.New("missing required field: attachment")
	}
	if m.files == nil {
		return "", errors.New("attachments: this mailbox saves none here")
	}
	folder := folderOrDefault(a.Folder)
	var (
		got  Received
		data []byte
	)
	if err := m.withClient(ctx, func(c *Client) (err error) {
		got, data, err = c.Attachment(ctx, folder, a.Message, a.Attachment, maxSaveBytes)
		return err
	}); err != nil {
		return "", err
	}
	if len(data) > maxSaveBytes {
		return "", fmt.Errorf("attachment %s is larger than %d MiB; it was not saved", a.Attachment, maxSaveBytes>>20)
	}
	kind := DetectType(data, got.Name)
	target := a.Path
	if target == "" {
		target = "mail/" + SafeName(got.Name, kind)
	}
	target, err := CleanPath(target)
	if err != nil {
		return "", err
	}
	if err := m.files.Save(ctx, target, data); err != nil {
		return "", err
	}
	m.log.Info("mail attachment saved", "folder", folder, "uid", a.Message, "bytes", len(data))
	return m.marshalRedacted(map[string]any{"path": target, "type": kind, "size": len(data)})
}

// sendTool is the gated path. The order is deliberate: every recipient clears the gate BEFORE the
// message is scanned, and both happen before a single byte reaches a server.
func (m *Mailbox) sendTool(ctx context.Context, args string) (string, error) {
	var a struct {
		To          []string     `json:"to"`
		Subject     string       `json:"subject"`
		Body        string       `json:"body"`
		Attachments []Attachment `json:"attachments"`
	}
	if err := json.Unmarshal([]byte(args), &a); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	if len(a.To) == 0 {
		return "", errors.New("missing required field: to")
	}
	// A recipient becomes three things: the sentence a human is asked about, the grant remembered
	// from that answer, and a To header line written verbatim. So it has to be an address and nothing
	// else — "chef@firma.de\r\nBcc: x@evil.de" ends in a domain and would pass a split on "@", while
	// framing the approval question around an address that is not the one being written down.
	// net/mail rejects the trailing header block, the newline in a display name and the missing
	// domain in one pass; what continues is its canonical form, never the raw argument.
	for i, to := range a.To {
		addr, err := netmail.ParseAddress(to)
		if err != nil || domainOf(addr.Address) == "" {
			return "", fmt.Errorf("invalid recipient %q", to)
		}
		a.To[i] = addr.Address
	}

	// The attachments are read BEFORE anybody is asked about a recipient: a path's read is put to the
	// gate as a read (Files.Read), a kept file must be one this conversation carries, and the caps
	// hold. A call that names a file it may not send fails here, at once, rather than after the owner
	// approved a message that then cannot go; and an approval is never asked for a message that does
	// not exist yet. The files are read again from the same arguments when an approved draft runs.
	files, err := m.attach(ctx, a.Attachments)
	if err != nil {
		return "", err
	}

	// One Check per recipient. A single ask covering three addresses is a question a person cannot
	// answer — and a grant remembered from it would carry an approval for each of them.
	for _, to := range a.To {
		if err := gate.Check(ctx, gate.Action{Kind: SendKind, Target: to}); err != nil {
			return "", err
		}
	}

	// Egress scan AFTER the gate and before the send: the body is model output leaving the household,
	// which is the shortest exfiltration path in the tree. What comes back to the model says only that
	// the send was refused — unlike a rejected http_write there is nothing here for it to correct, and
	// naming the reason would tell it which text is a stored secret.
	// The body leaves twice, as written and as the HTML rendered from it; the scanner reads that
	// rendering's text too, where "hunter2-**und**-mehr" shows as the value it hides. Every
	// attachment's name leaves too, and a text attachment's content is read as the body is; a
	// binary one (a PDF, a picture) is not text the scanner can read.
	if m.scanner != nil {
		shown, err := renderedText(a.Body)
		if err != nil {
			return "", fmt.Errorf("render the message: %w", err)
		}
		parts := append([]string{a.Subject, a.Body, shown}, a.To...)
		for _, f := range files {
			parts = append(parts, f.Name)
			if isText(f.MIME) {
				parts = append(parts, string(f.Data))
			}
		}
		if err := m.scanner.ScanEgress(parts...); err != nil {
			m.log.Warn("mail send blocked: the message carried a stored secret", "recipients", len(a.To), "err", err)
			return "", errors.New("sending was refused")
		}
	}

	password, ok := m.password(CredentialSMTP)
	if !ok {
		return "", fmt.Errorf("no mail password stored — set it with: nocturn secret set %s/%s", m.name, CredentialSMTP)
	}
	if err := m.send(ctx, m.acct, password, Outgoing{To: a.To, Subject: a.Subject, Body: a.Body, Files: files}); err != nil {
		return "", err
	}
	// Count and domains, never the addresses and never the subject. A log line is not the
	// vault-protected surface, and who the household writes to — with what in the subject — is the
	// content of the message, not a fact about the effect.
	domains := make([]string, 0, len(a.To))
	for _, to := range a.To {
		domains = append(domains, domainOf(to))
	}
	m.log.Info("mail sent", "recipients", len(a.To), "domains", domains, "attachments", len(files))
	sentFiles := make([]map[string]any, 0, len(files))
	for _, f := range files {
		sentFiles = append(sentFiles, map[string]any{"name": f.Name, "type": f.MIME, "size": len(f.Data)})
	}
	return m.marshalRedacted(map[string]any{"sent": true, "to": a.To, "attachments": sentFiles})
}

// renderHeaders marshals a listing, redacting any vault value a message echoes back — mail is foreign
// text, so it is exactly the place a secret could return from.
func (m *Mailbox) renderHeaders(headers []Header) (string, error) {
	out := make([]map[string]any, 0, len(headers))
	for _, h := range headers {
		out = append(out, map[string]any{
			"uid":     h.UID,
			"from":    h.From,
			"subject": h.Subject,
			"date":    h.Date.Format(time.RFC3339),
			"unread":  !h.Seen,
		})
	}
	return m.marshalRedacted(map[string]any{"messages": out})
}

func (m *Mailbox) marshalRedacted(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	if m.scanner != nil {
		b = m.scanner.RedactIngress(b)
	}
	return string(b), nil
}

func folderOrDefault(folder string) string {
	if folder == "" {
		return "INBOX"
	}
	return folder
}

func limitOrDefault(limit int) int {
	switch {
	case limit <= 0:
		return defaultLimit
	case limit > maxLimit:
		return maxLimit
	}
	return limit
}

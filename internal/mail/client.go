package mail

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-message/charset"
	gomail "github.com/emersion/go-message/mail"
)

// This file is the mailbox READING side, and it is a deliberately narrow facade over go-imap: list
// the recent headers of a folder, read one message as text. Everything the library can do beyond that
// — IDLE, server-side search, moving and flagging — stays unexposed until a tool needs it, because
// every method here becomes something the model can reach for.
//
// The library stays behind this type. A tool never holds an *imapclient.Client, so swapping the
// implementation (or the whole protocol, for a JMAP account) is local to this file. See ADR-17 for
// why the library was taken rather than written.

// Account is one mailbox: where it lives and who it belongs to. The password is NOT here — it is
// resolved from the vault at dial time and never stored beside the configuration, which is what lets
// the configuration be a plain readable file.
type Account struct {
	IMAPAddr string // host:port, TLS
	SMTPAddr string // host:port, submission
	User     string // the login, usually the address itself
	From     string // the envelope sender outgoing mail carries
}

// Header is what a listing shows: enough to decide whether a message is worth reading, and the UID to
// read it by. Subject and From are already decoded out of their RFC 2047 form.
type Header struct {
	UID     uint32
	From    string
	Subject string
	Date    time.Time
	Seen    bool
}

// Message is one mail, flattened to what a language model can use: its header plus the text/plain
// body. HTML-only mail yields an empty Text rather than a wall of markup. Its attachments are listed,
// never carried: their bytes are fetched one at a time when one is saved (Client.Attachment).
type Message struct {
	Header
	To          []string
	Text        string
	Attachments []Received
}

// Received is one attachment of a received message, as a listing names it: an ID to fetch it by
// (its place among the message's attachments, "1" first), the name and type its sender wrote, and
// its decoded size. Name and type are the sender's words, not facts: saving one types it by its bytes.
type Received struct {
	ID   string
	Name string
	MIME string
	Size int64
}

// Client is a connected mailbox. It is NOT safe for concurrent use: one connection carries one
// selected folder, so two callers would race over which folder is open. Mailbox serialises access to
// the one it keeps.
//
// It holds the raw connection as well as the protocol client, because a reused connection has to be
// re-bounded before every operation — see bound.
type Client struct {
	c    *imapclient.Client
	conn net.Conn
}

// bound re-stamps the deadline for the operation about to run, and returns the client to run it on.
//
// A deadline is an absolute time, so stamping it once at dial bounds the FIRST use and expires under
// every one after it. That is invisible while a caller dials per operation and immediate the moment a
// connection is kept — the second call fails on a socket that is perfectly healthy. So the stamp
// belongs to the call, not to the connection.
func (c *Client) bound(ctx context.Context) (*imapclient.Client, error) {
	if err := setSessionDeadline(ctx, c.conn); err != nil {
		return nil, fmt.Errorf("mail: %w", err)
	}
	return c.c, nil
}

// Dial opens a TLS connection to the account's IMAP server and logs in.
//
// ctx bounds the handshake through DialContext, and everything after it through a deadline stamped
// onto the connection. Neither go-imap nor net/smtp takes a context per command, so without that
// second half a server that accepts a connection and then says nothing would hold a tool call — and
// with it a turn — open forever.
func Dial(ctx context.Context, acct Account, password string) (*Client, error) {
	ctx, cancel := withSessionDeadline(ctx)
	defer cancel()

	d := tls.Dialer{NetDialer: &net.Dialer{}, Config: &tls.Config{MinVersion: tls.VersionTLS12}}
	conn, err := d.DialContext(ctx, "tcp", acct.IMAPAddr)
	if err != nil {
		return nil, fmt.Errorf("mail: dial %s: %w", acct.IMAPAddr, err)
	}
	return NewClient(ctx, conn, acct.User, password)
}

// sessionTimeout bounds ONE mail operation when the caller set no deadline of its own.
//
// A minute, deliberately shorter than a turn: in the daemon the turn context already carries a
// deadline and this never applies, so what it really governs is the command line and anything else
// calling in without a budget. Matching the turn's two minutes would have read as a considered
// relationship between the two and was a coincidence — a mail command that needs half a turn is
// already broken, and failing at a minute says so a minute earlier.
const sessionTimeout = time.Minute

// withSessionDeadline bounds ctx BEFORE anything is dialled, and leaves a caller's own deadline
// alone. It has to come first: tls.Dialer.DialContext completes the handshake before it returns, so
// a deadline applied to the connection afterwards is a deadline applied to a call that may never get
// there — a server that accepts TCP and then never finishes the handshake hangs on the dial itself.
func withSessionDeadline(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, sessionTimeout)
}

// setSessionDeadline stamps the deadline onto the connection, so every command after the handshake is
// covered too. The deadline is absolute, so it outlives the context it was read from — cancelling
// that context does not shorten a session already under way.
func setSessionDeadline(ctx context.Context, conn net.Conn) error {
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(sessionTimeout)
	}
	return conn.SetDeadline(deadline)
}

// NewClient logs in over an already-established connection and takes ownership of it — the transport seam,
// so the tests drive a scripted server over a pipe instead of a socket with a certificate. Dial is
// the production path; nothing outside a test builds the connection itself.
func NewClient(ctx context.Context, conn net.Conn, user, password string) (*Client, error) {
	// The login is an operation like any other, so it is bounded like one.
	if err := setSessionDeadline(ctx, conn); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("mail: %w", err)
	}
	// Decode RFC 2047 encoded-words with go-message's charset table. Without it a subject in
	// ISO-8859-1 or ISO-2022-JP arrives as its raw encoded form, which is the swamp this library was
	// taken for in the first place.
	c := imapclient.New(conn, &imapclient.Options{
		WordDecoder: &mime.WordDecoder{CharsetReader: charset.Reader},
	})
	if err := c.Login(user, password).Wait(); err != nil {
		_ = c.Close()
		return nil, fmt.Errorf("mail: login as %s: %w", user, err)
	}
	return &Client{c: c, conn: conn}, nil
}

// Close logs out and closes the connection.
func (c *Client) Close() error {
	if err := c.c.Logout().Wait(); err != nil {
		_ = c.c.Close() // log out failed; the socket still has to go
		return fmt.Errorf("mail: logout: %w", err)
	}
	return c.c.Close()
}

// List returns the newest messages of a folder, most recent first, at most limit of them.
//
// Newest-first is the useful order and it is also the safe one: a mailbox has no upper bound, so a
// listing that started at the beginning would spend the model's whole context on mail from years ago.
func (c *Client) List(ctx context.Context, folder string, limit int) ([]Header, error) {
	if limit <= 0 {
		return nil, nil
	}
	cl, err := c.bound(ctx)
	if err != nil {
		return nil, err
	}
	sel, err := cl.Select(folder, &imap.SelectOptions{ReadOnly: true}).Wait()
	if err != nil {
		return nil, fmt.Errorf("mail: select %q: %w", folder, err)
	}
	if sel.NumMessages == 0 {
		return nil, nil
	}
	from := uint32(1)
	if n := uint32(limit); sel.NumMessages > n {
		from = sel.NumMessages - n + 1
	}
	var set imap.SeqSet
	set.AddRange(from, sel.NumMessages)

	msgs, err := cl.Fetch(set, &imap.FetchOptions{UID: true, Envelope: true, Flags: true}).Collect()
	if err != nil {
		return nil, fmt.Errorf("mail: fetch headers from %q: %w", folder, err)
	}
	out := make([]Header, 0, len(msgs))
	for _, m := range slices.Backward(msgs) { // Collect yields ascending sequence numbers; newest first
		out = append(out, headerOf(m))
	}
	return out, nil
}

// Query is what a search asks for. Every field is optional and they narrow together (an "and"): text
// in the message, a sender, a date floor. An empty Query is every message in the folder, newest
// first, which is exactly what List does.
type Query struct {
	Text  string    // appears anywhere in headers or body
	From  string    // substring of the From header
	Since time.Time // only the date is used; the server ignores time and zone
	Limit int       // at most this many, newest first
}

// Search runs the query on the SERVER and returns the matching headers, newest first.
//
// Server-side is the point. A mailbox is the one corpus in the household that is unbounded and not
// ours, so the alternatives are both bad: pulling it down to grep locally moves a decade of mail over
// the wire, and embedding it into the knowledge index would let anyone who knows the address write
// into the assistant's retrieval corpus. IMAP has had SEARCH since 1996; it costs one command and
// copies nothing.
//
// What it does NOT do is semantics — SEARCH matches substrings, so "roof" does not find "Dachdecker".
// That limit is real and is the reason a mail-specific index may still be worth building later, with
// its own corpus and its own provenance.
func (c *Client) Search(ctx context.Context, folder string, q Query) ([]Header, error) {
	limit := q.Limit
	if limit <= 0 {
		return nil, nil
	}
	cl, err := c.bound(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := cl.Select(folder, &imap.SelectOptions{ReadOnly: true}).Wait(); err != nil {
		return nil, fmt.Errorf("mail: select %q: %w", folder, err)
	}
	criteria := &imap.SearchCriteria{Since: q.Since}
	if q.Text != "" {
		criteria.Text = []string{q.Text}
	}
	if q.From != "" {
		criteria.Header = []imap.SearchCriteriaHeaderField{{Key: "From", Value: q.From}}
	}
	data, err := cl.UIDSearch(criteria, nil).Wait()
	if err != nil {
		return nil, fmt.Errorf("mail: search %q: %w", folder, err)
	}
	uids := data.AllUIDs()
	if len(uids) == 0 {
		return nil, nil
	}
	if len(uids) > limit { // the server answers ascending; the newest are the tail
		uids = uids[len(uids)-limit:]
	}
	msgs, err := cl.Fetch(imap.UIDSetNum(uids...), &imap.FetchOptions{
		UID: true, Envelope: true, Flags: true,
	}).Collect()
	if err != nil {
		return nil, fmt.Errorf("mail: fetch matches from %q: %w", folder, err)
	}
	out := make([]Header, 0, len(msgs))
	for _, m := range slices.Backward(msgs) {
		out = append(out, headerOf(m))
	}
	return out, nil
}

// Read returns one message of a folder by UID, with its text/plain body.
//
// The fetch PEEKS: reading a mailbox through the assistant must not mark the household's mail as
// seen. A person's unread list is theirs, and a background agent skimming the inbox at six in the
// morning would otherwise quietly empty it.
func (c *Client) Read(ctx context.Context, folder string, uid uint32) (Message, error) {
	cl, err := c.bound(ctx)
	if err != nil {
		return Message{}, err
	}
	if _, err := cl.Select(folder, &imap.SelectOptions{ReadOnly: true}).Wait(); err != nil {
		return Message{}, fmt.Errorf("mail: select %q: %w", folder, err)
	}
	section := &imap.FetchItemBodySection{Peek: true}
	msgs, err := cl.Fetch(imap.UIDSetNum(imap.UID(uid)), &imap.FetchOptions{
		UID:         true,
		Envelope:    true,
		Flags:       true,
		BodySection: []*imap.FetchItemBodySection{section},
	}).Collect()
	if err != nil {
		return Message{}, fmt.Errorf("mail: fetch uid %d from %q: %w", uid, folder, err)
	}
	if len(msgs) == 0 {
		return Message{}, fmt.Errorf("uid %d in %q: %w", uid, folder, ErrNotFound)
	}
	buf := msgs[0]
	m := Message{Header: headerOf(buf)}
	if buf.Envelope != nil {
		m.To = addresses(buf.Envelope.To)
	}
	text, atts, err := walkParts(buf.FindBodySection(section), maxBodyBytes, "", nil)
	if err != nil {
		return Message{}, fmt.Errorf("mail: parse uid %d: %w", uid, err)
	}
	m.Text, m.Attachments = text, atts
	return m, nil
}

// Attachment returns one attachment of a message by its ID (as Read lists it): what it is, and its
// decoded bytes, at most limit+1 of them, so a caller can tell one that ends at limit from a larger one.
// The fetch peeks, as Read does.
func (c *Client) Attachment(ctx context.Context, folder string, uid uint32, id string, limit int64) (Received, []byte, error) {
	raw, err := c.fetchRaw(ctx, folder, uid)
	if err != nil {
		return Received{}, nil, err
	}
	var data []byte
	_, atts, err := walkParts(raw, 0, id, func(r io.Reader) error {
		data, err = io.ReadAll(io.LimitReader(r, limit+1))
		return err
	})
	if err != nil {
		return Received{}, nil, fmt.Errorf("mail: parse uid %d: %w", uid, err)
	}
	for _, a := range atts {
		if a.ID == id {
			return a, data, nil
		}
	}
	return Received{}, nil, fmt.Errorf("attachment %q of uid %d: %w", id, uid, ErrNotFound)
}

// fetchRaw returns one message's raw bytes, peeking.
func (c *Client) fetchRaw(ctx context.Context, folder string, uid uint32) ([]byte, error) {
	cl, err := c.bound(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := cl.Select(folder, &imap.SelectOptions{ReadOnly: true}).Wait(); err != nil {
		return nil, fmt.Errorf("mail: select %q: %w", folder, err)
	}
	section := &imap.FetchItemBodySection{Peek: true}
	msgs, err := cl.Fetch(imap.UIDSetNum(imap.UID(uid)), &imap.FetchOptions{
		UID:         true,
		BodySection: []*imap.FetchItemBodySection{section},
	}).Collect()
	if err != nil {
		return nil, fmt.Errorf("mail: fetch uid %d from %q: %w", uid, folder, err)
	}
	if len(msgs) == 0 {
		return nil, fmt.Errorf("uid %d in %q: %w", uid, folder, ErrNotFound)
	}
	return msgs[0].FindBodySection(section), nil
}

// ErrNotFound reports a UID the server does not have — a message moved or deleted between a listing
// and a read, which is ordinary rather than exceptional, so callers branch on it.
var ErrNotFound = errors.New("mail: message not found")

func headerOf(buf *imapclient.FetchMessageBuffer) Header {
	h := Header{UID: uint32(buf.UID)}
	if buf.Envelope != nil {
		h.Subject = buf.Envelope.Subject
		h.Date = buf.Envelope.Date
		if from := addresses(buf.Envelope.From); len(from) > 0 {
			h.From = from[0]
		}
	}
	for _, f := range buf.Flags {
		if f == imap.FlagSeen {
			h.Seen = true
		}
	}
	return h
}

func addresses(addrs []imap.Address) []string {
	out := make([]string, 0, len(addrs))
	for _, a := range addrs {
		out = append(out, a.Addr())
	}
	return out
}

// maxBodyBytes is how much readable text one message may contribute, across all of its parts. A
// mailbox is an unbounded corpus nobody here controls: without a cap, one message decides how much
// memory this call allocates and how much of the model's context it fills.
const maxBodyBytes = 16 << 10

// maxListed bounds how many attachments a listing names: a message nobody here controls decides how
// many parts it has.
const maxListed = 50

// walkParts walks a raw message once. It gathers the text/plain body, decoding transfer encoding and
// charset on the way and stopping after limit bytes, and lists the attachments: every part its
// sender marked as one, and every other part that is not text and carries a file name (a PDF sent
// inline is still a file). An attachment's ID is its place in that list, "1" first. When open is
// given, the attachment with the ID want is handed to it instead of being counted.
//
// A message with no plain part yields "" and no error: HTML-only mail is common and is not a
// failure, and handing the model a page of markup would be worse than handing it nothing. The text
// reads one byte past the limit on purpose, so a caller can tell a body that happened to end exactly
// there from one that was cut.
func walkParts(raw []byte, limit int, want string, open func(io.Reader) error) (string, []Received, error) {
	if len(raw) == 0 {
		return "", nil, nil
	}
	r, err := gomail.CreateReader(bytes.NewReader(raw))
	if err != nil {
		return "", nil, err
	}
	defer r.Close()
	var b strings.Builder
	var atts []Received
	for len(atts) < maxListed {
		p, err := r.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", nil, err
		}
		name, kind, isFile := describePart(p.Header)
		if !isFile {
			if kind != "text/plain" || b.Len() > limit || limit <= 0 {
				continue
			}
			if b.Len() > 0 {
				b.WriteString("\n\n") // parts are separate texts; concatenating them joins two sentences
			}
			if _, err := io.Copy(&b, io.LimitReader(p.Body, int64(limit-b.Len())+1)); err != nil {
				return "", nil, err
			}
			continue
		}
		a := Received{ID: strconv.Itoa(len(atts) + 1), Name: name, MIME: kind}
		if open != nil && a.ID == want {
			if err := open(p.Body); err != nil {
				return "", nil, err
			}
		} else if a.Size, err = io.Copy(io.Discard, p.Body); err != nil {
			return "", nil, err
		}
		atts = append(atts, a)
	}
	return b.String(), atts, nil
}

// describePart says what a part is: its file name, its type, and whether it is an attachment.
func describePart(h gomail.PartHeader) (name, kind string, isFile bool) {
	switch h := h.(type) {
	case *gomail.AttachmentHeader:
		name, _ = h.Filename()
		kind, _, _ = h.ContentType()
		return name, cmp.Or(kind, "application/octet-stream"), true
	case *gomail.InlineHeader:
		t, params, _ := h.ContentType()
		if strings.HasPrefix(t, "text/") || strings.HasPrefix(t, "multipart/") {
			return "", t, false
		}
		if _, dp, err := h.ContentDisposition(); err == nil && dp["filename"] != "" {
			name = dp["filename"]
		} else {
			name = params["name"]
		}
		return name, t, name != ""
	}
	return "", "", false
}

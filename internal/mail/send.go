package mail

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"
)

// This file is the SENDING side. It is short and it is the dangerous half: everything here leaves the
// household and cannot be taken back, which is why the gate sits in front of it (see tools.go) rather
// than inside.

// Vault entry names. Two entries rather than one blob, so the leak scanner knows each value on its
// own — a JSON blob holding both would register as a single secret and let the bare password through.
// The USERNAME is deliberately not among them: it is the household's own address, appears legitimately
// in half of what leaves, and as a registered secret the scanner would redact it everywhere.
const (
	// CredentialIMAP and CredentialSMTP are the names the mailbox asks its host for. They are
	// CREDENTIAL names, not vault keys: the key is the extension's (ext:<folder>/imap), so a mailbox
	// installed as one extension cannot read a password stored for another. Which vault key that is
	// stays the composition root's business — this package asks by name and is handed a value.
	CredentialIMAP = "imap"
	CredentialSMTP = "smtp"

	// Owner is what the mailbox's credentials are stored under: "mail/imap", "mail/smtp". One
	// mailbox per workspace, so it is a constant — the name answers "whose password is this", and
	// there is only ever one possible answer.
	Owner = "mail"
)

// Outgoing is one message to send. Its body is Markdown, and it goes out twice in one message: as
// written, the text/plain part, and as HTML this package renders from it (render.go), the text/html
// part. Nobody hands it HTML: the model's words are never markup, and the HTML is a function of the
// Markdown the owner approved. Files are its attachments, read from what the call named (attach.go).
type Outgoing struct {
	To      []string
	Subject string
	Body    string
	Files   []File
}

// Send submits a message over the account's SMTP server.
//
// TLS is not optional on either path. The credential goes over this connection, so a server that
// offers no encryption is refused rather than downgraded — net/smtp's PlainAuth refuses as well, and
// two refusals for one mistake is the right number.
func Send(ctx context.Context, acct Account, password string, msg Outgoing) error {
	if len(msg.To) == 0 {
		return errors.New("mail: no recipient")
	}
	raw, err := compose(acct.From, msg, time.Now(), messageID(acct.From), boundary())
	if err != nil {
		return err
	}
	c, err := connectSMTP(ctx, acct, password)
	if err != nil {
		return err
	}
	defer c.Close()

	if err := c.Mail(acct.From); err != nil {
		return fmt.Errorf("mail: from %s: %w", acct.From, err)
	}
	for _, to := range msg.To {
		if err := c.Rcpt(to); err != nil {
			return fmt.Errorf("mail: recipient %s: %w", to, err)
		}
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("mail: data: %w", err)
	}
	if _, err := w.Write(raw); err != nil {
		_ = w.Close()
		return fmt.Errorf("mail: write message: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("mail: finish message: %w", err)
	}
	return c.Quit()
}

// connectSMTP opens an authenticated submission session. Shared by Send and Verify, which is the
// point: what a setup command checks has to be the same path a message later takes, or a verified
// account can still fail on the first real send.
func connectSMTP(ctx context.Context, acct Account, password string) (*smtp.Client, error) {
	host, port, err := net.SplitHostPort(acct.SMTPAddr)
	if err != nil {
		return nil, fmt.Errorf("mail: smtp address %q: %w", acct.SMTPAddr, err)
	}
	conn, err := dialSMTP(ctx, acct.SMTPAddr, host, port)
	if err != nil {
		return nil, err
	}
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("mail: smtp %s: %w", acct.SMTPAddr, err)
	}
	if port != submissionTLSPort {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			_ = c.Close()
			return nil, fmt.Errorf("mail: %s offers no STARTTLS — refusing to send credentials in the clear", acct.SMTPAddr)
		}
		if err := c.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); err != nil {
			_ = c.Close()
			return nil, fmt.Errorf("mail: starttls with %s: %w", host, err)
		}
	}
	if err := c.Auth(smtp.PlainAuth("", acct.User, password, host)); err != nil {
		_ = c.Close()
		return nil, fmt.Errorf("mail: authenticate as %s: %w", acct.User, err)
	}
	return c, nil
}

// submissionTLSPort is the implicit-TLS submission port. On it the connection is encrypted from the
// first byte; everywhere else (587, and anything a household configures) the session starts in the
// clear and STARTTLS is required before the credential moves.
const submissionTLSPort = "465"

// dialSMTP opens the transport and bounds the whole session on it, so STARTTLS, AUTH, RCPT and DATA
// are all covered — net/smtp takes no context, so the deadline is the only thing standing between a
// silent server and a turn that never ends.
func dialSMTP(ctx context.Context, addr, host, port string) (net.Conn, error) {
	// Bound the context before dialling, not after: the connection deadline set below never gets
	// applied if the handshake itself is where the server stalls.
	ctx, cancel := withSessionDeadline(ctx)
	defer cancel()

	var conn net.Conn
	var err error
	if port == submissionTLSPort {
		d := tls.Dialer{NetDialer: &net.Dialer{}, Config: &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}}
		conn, err = d.DialContext(ctx, "tcp", addr)
	} else {
		conn, err = (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return nil, fmt.Errorf("mail: dial %s: %w", addr, err)
	}
	if err := setSessionDeadline(ctx, conn); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("mail: %s: %w", addr, err)
	}
	return conn, nil
}

// compose renders the message as RFC 5322 bytes: a multipart/alternative of the Markdown as
// text/plain and its rendering as text/html, the plain part first (RFC 2046: the richest last, so a
// client shows the last part it can). A message with attachments is a multipart/mixed whose first
// part is that alternative and whose further parts are the files, each base64 with its name in the
// Content-Disposition (RFC 2183, RFC 2231 for a name that is not ASCII); its boundary is the
// alternative's with "mixed-" before it, so neither delimiter is a prefix of the other.
//
// The subject goes out as an RFC 2047 encoded word and each text part as quoted-printable, which is
// what makes an umlaut survive the trip through servers that are older than the assistant sending it.
// now, id and the boundary are parameters rather than read here, so the output is a pure function of
// its inputs and a test can compare it byte for byte.
func compose(from string, msg Outgoing, now time.Time, id, boundary string) ([]byte, error) {
	page, err := renderHTML(msg.Body)
	if err != nil {
		return nil, fmt.Errorf("mail: render the html part: %w", err)
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "From: %s\r\n", from)
	fmt.Fprintf(&b, "To: %s\r\n", strings.Join(msg.To, ", "))
	fmt.Fprintf(&b, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", msg.Subject))
	fmt.Fprintf(&b, "Date: %s\r\n", now.Format(time.RFC1123Z))
	fmt.Fprintf(&b, "Message-ID: <%s>\r\n", id)
	b.WriteString("MIME-Version: 1.0\r\n")
	if len(msg.Files) == 0 {
		fmt.Fprintf(&b, "Content-Type: multipart/alternative; boundary=%q\r\n\r\n", boundary)
		if err := writeAlternative(&b, boundary, msg.Body, page); err != nil {
			return nil, err
		}
		return b.Bytes(), nil
	}

	mixed := "mixed-" + boundary
	fmt.Fprintf(&b, "Content-Type: multipart/mixed; boundary=%q\r\n\r\n", mixed)
	outer := multipart.NewWriter(&b)
	if err := outer.SetBoundary(mixed); err != nil {
		return nil, fmt.Errorf("mail: boundary %q: %w", mixed, err)
	}
	w, err := outer.CreatePart(textproto.MIMEHeader{
		"Content-Type": {fmt.Sprintf("multipart/alternative; boundary=%q", boundary)},
	})
	if err != nil {
		return nil, err
	}
	if err := writeAlternative(w, boundary, msg.Body, page); err != nil {
		return nil, err
	}
	for _, f := range msg.Files {
		w, err := outer.CreatePart(attachmentHeader(f))
		if err != nil {
			return nil, err
		}
		if err := writeBase64(w, f.Data); err != nil {
			return nil, err
		}
	}
	if err := outer.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// writeAlternative writes the text/plain and text/html parts of a body under boundary, closed.
func writeAlternative(dst io.Writer, boundary, body, page string) error {
	parts := multipart.NewWriter(dst)
	if err := parts.SetBoundary(boundary); err != nil {
		return fmt.Errorf("mail: boundary %q: %w", boundary, err)
	}
	for _, p := range []struct{ kind, body string }{{"text/plain", body}, {"text/html", page}} {
		w, err := parts.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {p.kind + "; charset=utf-8"},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return err
		}
		qp := quotedprintable.NewWriter(w)
		if _, err := qp.Write([]byte(p.body)); err != nil {
			return err
		}
		if err := qp.Close(); err != nil {
			return err
		}
	}
	return parts.Close()
}

// attachmentHeader is a file's part header. The name is SafeName's, so it holds no quote, backslash
// or line break: it goes into a quoted string as it is when it is ASCII, and otherwise as an ASCII
// stand-in for old clients beside its RFC 2231 form (filename*), which every current client reads.
// The type's name parameter carries the stand-in too, for clients that look only there.
func attachmentHeader(f File) textproto.MIMEHeader {
	ascii := asciiName(f.Name)
	disposition := `attachment; filename="` + ascii + `"`
	if ascii != f.Name {
		disposition += ";" + extendedParam("filename", f.Name)
	}
	return textproto.MIMEHeader{
		"Content-Type":              {f.MIME + `; name="` + ascii + `"`},
		"Content-Disposition":       {disposition},
		"Content-Transfer-Encoding": {"base64"},
	}
}

// asciiName is a name with every character beyond ASCII replaced by "_".
func asciiName(name string) string {
	return strings.Map(func(r rune) rune {
		if r > 0x7e {
			return '_'
		}
		return r
	}, name)
}

// extendedParam writes a parameter in RFC 2231's extended form, UTF-8 and percent-encoded, split
// into numbered sections where it is long so no header line grows past what RFC 5322 recommends.
// Each section starts on a folded line of its own.
func extendedParam(name, value string) string {
	const width = 50
	var enc strings.Builder
	for _, c := range []byte(value) {
		if isAttrChar(c) {
			enc.WriteByte(c)
		} else {
			fmt.Fprintf(&enc, "%%%02X", c)
		}
	}
	s := enc.String()
	if len(s) <= width {
		return "\r\n " + name + "*=UTF-8''" + s
	}
	var out strings.Builder
	for i := 0; s != ""; i++ {
		n := min(width, len(s))
		// Never split a %XX triplet between two sections.
		if j := strings.LastIndexByte(s[:n], '%'); j >= 0 && j > n-3 {
			n = j
		}
		if i > 0 {
			out.WriteByte(';')
		}
		charset := ""
		if i == 0 {
			charset = "UTF-8''"
		}
		fmt.Fprintf(&out, "\r\n %s*%d*=%s%s", name, i, charset, s[:n])
		s = s[n:]
	}
	return out.String()
}

// isAttrChar reports whether c may stand unencoded in an RFC 2231 value (attribute-char: a token
// character other than "*", "'" and "%").
func isAttrChar(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	}
	return strings.IndexByte("!#$&+-.^_`|~", c) >= 0
}

// writeBase64 writes data as base64 in lines of 76 characters (RFC 2045), each ended by CRLF.
func writeBase64(w io.Writer, data []byte) error {
	const perLine = 57 // 57 bytes are 76 characters of base64
	line := make([]byte, base64.StdEncoding.EncodedLen(perLine)+2)
	for len(data) > 0 {
		n := min(perLine, len(data))
		m := base64.StdEncoding.EncodedLen(n)
		base64.StdEncoding.Encode(line, data[:n])
		line[m], line[m+1] = '\r', '\n'
		if _, err := w.Write(line[:m+2]); err != nil {
			return err
		}
		data = data[n:]
	}
	return nil
}

// boundary mints the line that separates the parts. Random, as the message id is: quoted-printable
// keeps every line of a part under 77 characters but does not keep a part from holding a fixed
// string, so a boundary the body could know is one it could end its part with.
func boundary() string {
	return "nocturn-" + strings.ToLower(rand.Text())
}

// messageID mints the identifier a mail is threaded and deduplicated by. Random rather than derived
// from the content: two identical reminders sent a week apart are two messages, and a server that
// deduplicated them would swallow the second.
func messageID(from string) string {
	domain := domainOf(from)
	if domain == "" {
		domain = "localhost"
	}
	return strings.ToLower(rand.Text()) + "@" + domain
}

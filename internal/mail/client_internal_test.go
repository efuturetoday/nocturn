package mail

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
)

// The body parser is the part of reading mail that is ours rather than the library's, and it is the
// part real mailboxes break: encoded words, transfer encodings, charsets that are not UTF-8, and the
// multipart tree a message hides its readable half in. So it is tested directly, on raw bytes, with
// no server involved.

// crlf turns a readable literal into what a mail actually is on the wire. A message with bare LF
// header separators parses differently (or not at all), so the tests must not accidentally rely on
// Go source formatting.
func crlf(s string) []byte { return []byte(strings.ReplaceAll(s, "\n", "\r\n")) }

func TestPlainTextSimpleMessage(t *testing.T) {
	raw := crlf(`From: chef@firma.de
To: ich@firma.de
Subject: Freitag
Content-Type: text/plain; charset=utf-8

Bis Freitag dann.
`)
	got, err := plainText(raw, maxBodyBytes)
	if err != nil {
		t.Fatalf("plainText: %v", err)
	}
	if want := "Bis Freitag dann.\r\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestPlainTextPrefersThePlainPart pins that an alternative message yields its readable half and not
// its markup: a model handed the HTML branch would spend its context on style attributes.
func TestPlainTextPrefersThePlainPart(t *testing.T) {
	raw := crlf(`From: chef@firma.de
Subject: Freitag
Content-Type: multipart/alternative; boundary=xx

--xx
Content-Type: text/plain; charset=utf-8

Bis Freitag.
--xx
Content-Type: text/html; charset=utf-8

<html><body><p>Bis Freitag.</p></body></html>
--xx--
`)
	got, err := plainText(raw, maxBodyBytes)
	if err != nil {
		t.Fatalf("plainText: %v", err)
	}
	if strings.Contains(got, "<html>") {
		t.Fatalf("HTML leaked into the text body: %q", got)
	}
	if !strings.Contains(got, "Bis Freitag.") {
		t.Errorf("plain part missing: %q", got)
	}
}

// TestPlainTextDecodesCharsetAndTransferEncoding is the case go-message was taken into the
// dependency graph for: a quoted-printable body in ISO-8859-1, which is what a German mail from a
// decade-old client still looks like.
func TestPlainTextDecodesCharsetAndTransferEncoding(t *testing.T) {
	raw := crlf(`From: chef@firma.de
Subject: Gruesse
Content-Type: text/plain; charset=iso-8859-1
Content-Transfer-Encoding: quoted-printable

Sch=F6ne Gr=FC=DFe
`)
	got, err := plainText(raw, maxBodyBytes)
	if err != nil {
		t.Fatalf("plainText: %v", err)
	}
	if !strings.Contains(got, "Schöne Grüße") {
		t.Errorf("charset or transfer encoding not decoded: %q", got)
	}
}

// TestPlainTextHTMLOnlyIsEmptyNotAnError pins the deliberate choice: a message with no plain part is
// ordinary, not a failure. Returning an error would make a newsletter look like a broken mailbox.
func TestPlainTextHTMLOnlyIsEmptyNotAnError(t *testing.T) {
	raw := crlf(`From: newsletter@firma.de
Subject: Angebote
Content-Type: text/html; charset=utf-8

<html><body>Angebote</body></html>
`)
	got, err := plainText(raw, maxBodyBytes)
	if err != nil {
		t.Fatalf("plainText: %v", err)
	}
	if got != "" {
		t.Errorf("got %q, want an empty body", got)
	}
}

// TestPlainTextSkipsAttachments pins that an attached file's bytes never become body text. A
// text/plain attachment is the case a content-type check alone would get wrong.
func TestPlainTextSkipsAttachments(t *testing.T) {
	raw := crlf(`From: chef@firma.de
Subject: Anhang
Content-Type: multipart/mixed; boundary=xx

--xx
Content-Type: text/plain; charset=utf-8

Siehe Anhang.
--xx
Content-Type: text/plain; charset=utf-8
Content-Disposition: attachment; filename="liste.txt"

GEHEIMER ANHANG
--xx--
`)
	got, err := plainText(raw, maxBodyBytes)
	if err != nil {
		t.Fatalf("plainText: %v", err)
	}
	if strings.Contains(got, "GEHEIMER ANHANG") {
		t.Errorf("attachment body leaked into the message text: %q", got)
	}
	if !strings.Contains(got, "Siehe Anhang.") {
		t.Errorf("inline part missing: %q", got)
	}
}

func TestPlainTextEmpty(t *testing.T) {
	got, err := plainText(nil, maxBodyBytes)
	if err != nil {
		t.Fatalf("plainText: %v", err)
	}
	if got != "" {
		t.Errorf("got %q, want empty", got)
	}
}

// TestPlainTextStopsAtTheLimit pins the cap. A mailbox is an unbounded corpus nobody here controls,
// so without one a single message decides how much memory the call allocates and how much of the
// model's context it fills.
func TestPlainTextStopsAtTheLimit(t *testing.T) {
	raw := crlf("Content-Type: text/plain; charset=utf-8\n\n" + strings.Repeat("a", 100_000))
	got, err := plainText(raw, 1000)
	if err != nil {
		t.Fatalf("plainText: %v", err)
	}
	// One byte past the limit, so a caller can tell a cut body from one that ended there.
	if len(got) != 1001 {
		t.Errorf("read %d bytes, want 1001 (the limit plus the marker byte)", len(got))
	}
}

// TestPlainTextLimitSpansEveryPart pins that the cap is for the MESSAGE, not for each part: twenty
// parts under the limit each would otherwise add up to twenty times it.
func TestPlainTextLimitSpansEveryPart(t *testing.T) {
	var b strings.Builder
	b.WriteString("Content-Type: multipart/mixed; boundary=xx\n\n")
	for range 20 {
		b.WriteString("--xx\nContent-Type: text/plain; charset=utf-8\n\n")
		b.WriteString(strings.Repeat("b", 500))
		b.WriteString("\n")
	}
	b.WriteString("--xx--\n")
	got, err := plainText(crlf(b.String()), 1000)
	if err != nil {
		t.Fatalf("plainText: %v", err)
	}
	if len(got) > 1100 { // the limit, its marker byte, and one separator
		t.Errorf("read %d bytes across 20 parts, want the message-wide limit to hold", len(got))
	}
}

// TestPlainTextSeparatesParts pins that two parts do not run into one another — concatenating them
// joins the last line of one to the first line of the next, and the model reads that as one sentence.
func TestPlainTextSeparatesParts(t *testing.T) {
	raw := crlf(`Content-Type: multipart/mixed; boundary=xx

--xx
Content-Type: text/plain; charset=utf-8

Erster Teil
--xx
Content-Type: text/plain; charset=utf-8

Zweiter Teil
--xx--
`)
	got, err := plainText(raw, maxBodyBytes)
	if err != nil {
		t.Fatalf("plainText: %v", err)
	}
	if !strings.Contains(got, "Erster Teil") || !strings.Contains(got, "Zweiter Teil") {
		t.Fatalf("a part went missing: %q", got)
	}
	if strings.Contains(got, "Erster TeilZweiter") {
		t.Errorf("the parts were concatenated without a separator: %q", got)
	}
}

// TestPlainTextZeroLimit pins that asking for nothing reads nothing, rather than reading everything.
func TestPlainTextZeroLimit(t *testing.T) {
	raw := crlf("Content-Type: text/plain; charset=utf-8\n\nirgendwas")
	got, err := plainText(raw, 0)
	if err != nil {
		t.Fatalf("plainText: %v", err)
	}
	if got != "" {
		t.Errorf("got %q, want empty", got)
	}
}

// plainText is the body walkParts gathers, for the tests above.
func plainText(raw []byte, limit int) (string, error) {
	text, _, err := walkParts(raw, limit, "", nil)
	return text, err
}

// withFiles is a message with a text body, a PDF its sender marked as an attachment, an inline
// picture that carries a file name, and an HTML alternative that is no attachment.
var withFiles = crlf(`From: chef@firma.de
To: ich@firma.de
Subject: Rechnung
MIME-Version: 1.0
Content-Type: multipart/mixed; boundary="outer"

--outer
Content-Type: multipart/alternative; boundary="alt"

--alt
Content-Type: text/plain; charset=utf-8

Anbei die Rechnung.
--alt
Content-Type: text/html; charset=utf-8

<p>Anbei die Rechnung.</p>
--alt--
--outer
Content-Type: application/pdf; name="rechnung.pdf"
Content-Disposition: attachment; filename*=UTF-8''Rechnung%20M%C3%A4rz.pdf
Content-Transfer-Encoding: base64

JVBERi0xLjQgZmFrZQ==
--outer
Content-Type: image/png; name="logo.png"
Content-Disposition: inline
Content-Transfer-Encoding: base64

iVBORw0KGgo=
--outer--
`)

// TestWalkPartsListsAttachments: the body is the plain part, and every file is listed with its
// decoded name, its type and its decoded size; the HTML alternative is not a file.
func TestWalkPartsListsAttachments(t *testing.T) {
	text, atts, err := walkParts(withFiles, 1000, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "Anbei die Rechnung.") || strings.Contains(text, "<p>") {
		t.Errorf("text = %q", text)
	}
	want := []Received{
		{ID: "1", Name: "Rechnung März.pdf", MIME: "application/pdf", Size: 13},
		{ID: "2", Name: "logo.png", MIME: "image/png", Size: 8},
	}
	if len(atts) != len(want) {
		t.Fatalf("attachments = %+v, want %+v", atts, want)
	}
	for i := range want {
		if atts[i] != want[i] {
			t.Errorf("attachment %d = %+v, want %+v", i, atts[i], want[i])
		}
	}
}

// TestWalkPartsOpensOne: asked for one ID, the walk hands that attachment's decoded bytes over.
func TestWalkPartsOpensOne(t *testing.T) {
	var got []byte
	_, _, err := walkParts(withFiles, 0, "1", func(r io.Reader) (err error) {
		got, err = io.ReadAll(r)
		return err
	})
	if err != nil || string(got) != "%PDF-1.4 fake" {
		t.Errorf("opened %q, %v", got, err)
	}
}

// scriptedIMAP answers one client with raw as the message of every UID: just enough IMAP for the
// save tool's one fetch.
func scriptedIMAP(t *testing.T, conn net.Conn, raw []byte) {
	t.Helper()
	defer conn.Close()
	w := bufio.NewWriter(conn)
	send := func(s string) { _, _ = w.WriteString(s + "\r\n"); _ = w.Flush() }
	send("* OK [CAPABILITY IMAP4rev2] ready")
	r := bufio.NewReader(conn)
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		tag, rest, _ := strings.Cut(strings.TrimRight(line, "\r\n"), " ")
		cmd, _, _ := strings.Cut(rest, " ")
		switch strings.ToUpper(cmd) {
		case "SELECT", "EXAMINE":
			send("* 1 EXISTS")
			send(tag + " OK [READ-ONLY] done")
		case "UID":
			_, _ = fmt.Fprintf(w, "* 1 FETCH (UID 7 BODY[] {%d}\r\n", len(raw))
			_, _ = w.Write(raw)
			_, _ = w.WriteString(")\r\n")
			_ = w.Flush()
			send(tag + " OK done")
		case "LOGOUT":
			send("* BYE")
			send(tag + " OK done")
			return
		default:
			send(tag + " OK done")
		}
	}
}

// savingFiles records what the save tool writes and refuses a path that exists.
type savingFiles struct {
	fakeFiles
	saved map[string][]byte
}

func (f *savingFiles) Save(_ context.Context, p string, data []byte) error {
	if _, ok := f.saved[p]; ok {
		return errors.New(p + " exists already")
	}
	f.saved[p] = data
	return nil
}

// TestSaveToolWritesTheAttachment: the attachment is fetched, typed by its bytes and written where
// asked, or under mail/ by its safe name; an attachment the message lacks is not found.
func TestSaveToolWritesTheAttachment(t *testing.T) {
	m, _, _, ctx := harness(t, true)
	files := &savingFiles{saved: map[string][]byte{}}
	m.files = files
	m.dial = func(ctx context.Context, _ Account, _ string) (*Client, error) {
		client, server := net.Pipe()
		go scriptedIMAP(t, server, withFiles)
		return NewClient(ctx, client, "ich@firma.de", "geheim")
	}
	t.Cleanup(m.Close)
	out, err := m.saveTool(ctx, `{"message":7,"attachment":"1"}`)
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if string(files.saved["mail/Rechnung März.pdf"]) != "%PDF-1.4 fake" || !strings.Contains(out, `"type":"application/pdf"`) {
		t.Errorf("saved %v, result %s", files.saved, out)
	}
	if _, err := m.saveTool(ctx, `{"message":7,"attachment":"2","path":"bilder/logo.png"}`); err != nil || files.saved["bilder/logo.png"] == nil {
		t.Errorf("save to a path: %v", err)
	}
	if _, err := m.saveTool(ctx, `{"message":7,"attachment":"1"}`); err == nil {
		t.Error("a second save wrote over the first")
	}
	if _, err := m.saveTool(ctx, `{"message":7,"attachment":"9"}`); !errors.Is(err, ErrNotFound) {
		t.Errorf("an attachment the message lacks: %v", err)
	}
	if _, err := m.saveTool(ctx, `{"message":7,"attachment":"1","path":"../out.pdf"}`); err == nil {
		t.Error("a path outside the workspace was taken")
	}
}

// TestReadListsAttachments: mail_read names each attachment with an id the save tool takes.
func TestReadListsAttachments(t *testing.T) {
	m, _, _, ctx := harness(t, true)
	m.dial = func(ctx context.Context, _ Account, _ string) (*Client, error) {
		client, server := net.Pipe()
		go scriptedIMAP(t, server, withFiles)
		return NewClient(ctx, client, "ich@firma.de", "geheim")
	}
	t.Cleanup(m.Close)
	out, err := m.read(ctx, `{"uid":7}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"attachments":[{"id":"1","name":"Rechnung März.pdf","size":13,"type":"application/pdf"}`) {
		t.Errorf("read = %s", out)
	}
}

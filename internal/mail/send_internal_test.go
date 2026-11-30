package mail

import (
	"bytes"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	netmail "net/mail"
	"strings"
	"testing"
	"time"
)

// TestComposeRendersAnRFC5322Message pins the wire form of an outgoing message's head. It is a pure
// function of its inputs — the timestamp, the id and the boundary are parameters for exactly this
// reason — so the whole header block can be compared rather than sampled.
func TestComposeRendersAnRFC5322Message(t *testing.T) {
	at := time.Date(2026, time.August, 15, 9, 30, 0, 0, time.FixedZone("CEST", 2*60*60))
	got, err := compose("ich@firma.de", Outgoing{
		To:      []string{"chef@firma.de", "buero@firma.de"},
		Subject: "Freitag",
		Body:    "Bis dann.",
	}, at, "abc@firma.de", "nocturn-b1")
	if err != nil {
		t.Fatalf("compose: %v", err)
	}
	want := "From: ich@firma.de\r\n" +
		"To: chef@firma.de, buero@firma.de\r\n" +
		"Subject: Freitag\r\n" +
		"Date: Sat, 15 Aug 2026 09:30:00 +0200\r\n" +
		"Message-ID: <abc@firma.de>\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/alternative; boundary=\"nocturn-b1\"\r\n" +
		"\r\n" +
		"--nocturn-b1\r\n" +
		"Content-Transfer-Encoding: quoted-printable\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"\r\n" +
		"Bis dann.\r\n" +
		"--nocturn-b1\r\n" +
		"Content-Transfer-Encoding: quoted-printable\r\n" +
		"Content-Type: text/html; charset=utf-8\r\n"
	if !strings.HasPrefix(string(got), want) {
		t.Errorf("compose produced:\n%q\nwant it to start with:\n%q", got, want)
	}
	if !strings.HasSuffix(string(got), "\r\n--nocturn-b1--\r\n") {
		t.Errorf("the message does not end with its closing boundary: %q", got)
	}
}

// TestComposeSendsTheMarkdownAndItsRendering reads a composed message back as a mail client does:
// a multipart/alternative of two parts in UTF-8, the Markdown as written first and the HTML the
// daemon rendered from it last, so a client that shows HTML shows the rendering and any other the
// Markdown, which reads as text.
func TestComposeSendsTheMarkdownAndItsRendering(t *testing.T) {
	body := "Hallo **Chef**,\n\n- Brot\n- Käse\n\nGrüße,\nOliver"
	got, err := compose("ich@firma.de", Outgoing{To: []string{"chef@firma.de"}, Subject: "Einkauf", Body: body},
		time.Now(), "id@firma.de", "nocturn-b2")
	if err != nil {
		t.Fatalf("compose: %v", err)
	}
	parts := readParts(t, got)
	if len(parts) != 2 {
		t.Fatalf("%d parts, want 2", len(parts))
	}
	if parts[0].kind != "text/plain; charset=utf-8" || parts[1].kind != "text/html; charset=utf-8" {
		t.Fatalf("parts are %q and %q, want text/plain then text/html, both utf-8", parts[0].kind, parts[1].kind)
	}
	if plain := strings.ReplaceAll(parts[0].body, "\r\n", "\n"); plain != body {
		t.Errorf("the plain part = %q, want the Markdown as written %q", plain, body)
	}
	for _, want := range []string{"<strong>Chef</strong>", "<li>Brot</li>", "<li>Käse</li>", "Grüße,<br>"} {
		if !strings.Contains(parts[1].body, want) {
			t.Errorf("the html part lacks %q:\n%s", want, parts[1].body)
		}
	}
	for _, p := range parts {
		if p.encoding != "quoted-printable" {
			t.Errorf("%s went out as %q, want quoted-printable", p.kind, p.encoding)
		}
	}
	if raw := string(got); strings.Contains(raw, "ä") {
		t.Error("a part went out as raw UTF-8 instead of quoted-printable")
	}
}

type part struct{ kind, encoding, body string }

// readParts parses a composed message's head and decodes each part of its multipart body.
func readParts(t *testing.T, raw []byte) []part {
	t.Helper()
	msg, err := netmail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("read message: %v", err)
	}
	media, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil || media != "multipart/alternative" {
		t.Fatalf("content type %q (%v), want multipart/alternative", msg.Header.Get("Content-Type"), err)
	}
	var out []part
	r := multipart.NewReader(msg.Body, params["boundary"])
	for {
		p, err := r.NextRawPart()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatalf("next part: %v", err)
		}
		body, err := io.ReadAll(quotedprintable.NewReader(p))
		if err != nil {
			t.Fatalf("decode %s: %v", p.Header.Get("Content-Type"), err)
		}
		out = append(out, part{p.Header.Get("Content-Type"), p.Header.Get("Content-Transfer-Encoding"), string(body)})
	}
}

// TestComposeEncodesNonASCII pins the two encodings that make an umlaut survive a trip through
// servers older than the assistant sending it: the subject as an RFC 2047 encoded word, the body as
// quoted-printable. Sending raw UTF-8 in a header is the mistake this guards.
func TestComposeEncodesNonASCII(t *testing.T) {
	got, err := compose("ich@firma.de", Outgoing{
		To:      []string{"chef@firma.de"},
		Subject: "Grüße",
		Body:    "Schöne Grüße",
	}, time.Now(), "id@firma.de", "nocturn-b3")
	if err != nil {
		t.Fatalf("compose: %v", err)
	}
	text := string(got)
	subject := line(text, "Subject: ")
	if strings.Contains(subject, "Grüße") {
		t.Errorf("the subject went out as raw UTF-8: %q", subject)
	}
	if !strings.HasPrefix(subject, "=?utf-8?") {
		t.Errorf("the subject is not an encoded word: %q", subject)
	}
	body := text[strings.Index(text, "\r\n\r\n")+4:]
	if strings.Contains(body, "ö") {
		t.Errorf("the body was not quoted-printable encoded: %q", body)
	}
	if strings.Count(body, "=C3=B6") != 2 {
		t.Errorf("the body lost its umlaut instead of encoding it in both parts: %q", body)
	}
}

// TestMessageIDIsUnique pins that two identical messages are two messages. A content-derived id would
// let a server deduplicate this week's reminder against last week's.
func TestMessageIDIsUnique(t *testing.T) {
	a, b := messageID("ich@firma.de"), messageID("ich@firma.de")
	if a == b {
		t.Fatalf("two message ids were identical: %q", a)
	}
	for _, id := range []string{a, b} {
		if !strings.HasSuffix(id, "@firma.de") {
			t.Errorf("message id %q is not anchored to the sender's domain", id)
		}
	}
}

// TestBoundaryIsUnique pins that the line between the parts is not one a body could know ahead.
func TestBoundaryIsUnique(t *testing.T) {
	if a, b := boundary(), boundary(); a == b {
		t.Fatalf("two boundaries were identical: %q", a)
	}
}

// TestMessageIDWithoutADomain pins that a malformed sender still yields a well-formed id rather than
// one ending in a bare "@".
func TestMessageIDWithoutADomain(t *testing.T) {
	if id := messageID("ich"); !strings.HasSuffix(id, "@localhost") {
		t.Errorf("message id = %q, want a localhost fallback", id)
	}
}

// line returns the rest of the line starting with prefix.
func line(text, prefix string) string {
	for l := range strings.SplitSeq(text, "\r\n") {
		if after, ok := strings.CutPrefix(l, prefix); ok {
			return after
		}
	}
	return ""
}

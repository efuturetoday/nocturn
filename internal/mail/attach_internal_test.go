package mail

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	netmail "net/mail"
	"strings"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/internal/secret"
)

// qp is s as a quoted-printable part body, the way compose writes it.
func qp(t *testing.T, s string) string {
	t.Helper()
	var b bytes.Buffer
	w := quotedprintable.NewWriter(&b)
	if _, err := w.Write([]byte(s)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// TestComposeWithAttachmentsByteForByte pins the whole wire form of a message that carries files: a
// multipart/mixed whose first part is today's multipart/alternative and whose further parts are the
// files, base64, named in their Content-Disposition. Every byte is compared, the parts included.
func TestComposeWithAttachmentsByteForByte(t *testing.T) {
	at := time.Date(2026, time.August, 15, 9, 30, 0, 0, time.FixedZone("CEST", 2*60*60))
	pdf := []byte("%PDF-1.4 tiny")
	got, err := compose("ich@firma.de", Outgoing{
		To:      []string{"chef@firma.de"},
		Subject: "Rechnung",
		Body:    "Anbei.",
		Files: []File{
			{Name: "rechnung.pdf", MIME: "application/pdf", Data: pdf},
			{Name: "Grüße.txt", MIME: "text/plain; charset=utf-8", Data: []byte("hallo")},
		},
	}, at, "abc@firma.de", "nocturn-b1")
	if err != nil {
		t.Fatalf("compose: %v", err)
	}
	page, err := renderHTML("Anbei.")
	if err != nil {
		t.Fatal(err)
	}
	want := "From: ich@firma.de\r\n" +
		"To: chef@firma.de\r\n" +
		"Subject: Rechnung\r\n" +
		"Date: Sat, 15 Aug 2026 09:30:00 +0200\r\n" +
		"Message-ID: <abc@firma.de>\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=\"mixed-nocturn-b1\"\r\n" +
		"\r\n" +
		"--mixed-nocturn-b1\r\n" +
		"Content-Type: multipart/alternative; boundary=\"nocturn-b1\"\r\n" +
		"\r\n" +
		"--nocturn-b1\r\n" +
		"Content-Transfer-Encoding: quoted-printable\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"\r\n" +
		"Anbei.\r\n" +
		"--nocturn-b1\r\n" +
		"Content-Transfer-Encoding: quoted-printable\r\n" +
		"Content-Type: text/html; charset=utf-8\r\n" +
		"\r\n" +
		qp(t, page) + "\r\n" +
		"--nocturn-b1--\r\n" +
		"\r\n" +
		"--mixed-nocturn-b1\r\n" +
		"Content-Disposition: attachment; filename=\"rechnung.pdf\"\r\n" +
		"Content-Transfer-Encoding: base64\r\n" +
		"Content-Type: application/pdf; name=\"rechnung.pdf\"\r\n" +
		"\r\n" +
		base64.StdEncoding.EncodeToString(pdf) + "\r\n" +
		"\r\n" +
		"--mixed-nocturn-b1\r\n" +
		"Content-Disposition: attachment; filename=\"Gr__e.txt\";\r\n filename*=UTF-8''Gr%C3%BC%C3%9Fe.txt\r\n" +
		"Content-Transfer-Encoding: base64\r\n" +
		"Content-Type: text/plain; charset=utf-8; name=\"Gr__e.txt\"\r\n" +
		"\r\n" +
		base64.StdEncoding.EncodeToString([]byte("hallo")) + "\r\n" +
		"\r\n" +
		"--mixed-nocturn-b1--\r\n"
	if string(got) != want {
		t.Errorf("compose produced:\n%q\nwant:\n%q", got, want)
	}
}

// TestComposeWithoutAttachmentsIsUnchanged pins that a message without files is still the plain
// multipart/alternative it always was: a mixed wrapper around one part is noise to every client.
func TestComposeWithoutAttachmentsIsUnchanged(t *testing.T) {
	got, err := compose("ich@firma.de", Outgoing{To: []string{"a@b.de"}, Subject: "x", Body: "y"}, time.Now(), "id@b.de", "nocturn-b2")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), "multipart/mixed") || !strings.Contains(string(got), "Content-Type: multipart/alternative") {
		t.Errorf("a message without files changed its shape:\n%s", got)
	}
}

// TestComposedAttachmentsReadBack reads a message with files as a client does, with Go's own MIME
// readers: the alternative first, then each file with its name (RFC 2231 decoded) and its bytes.
func TestComposedAttachmentsReadBack(t *testing.T) {
	data := bytes.Repeat([]byte{0, 1, 2, 250, 251, 252, 'x'}, 40) // longer than one base64 line
	long := strings.Repeat("Ä", 40) + ".bin"                      // long enough for RFC 2231 sections
	raw, err := compose("ich@firma.de", Outgoing{
		To: []string{"a@b.de"}, Subject: "x", Body: "y",
		Files: []File{{Name: long, MIME: "application/octet-stream", Data: data}},
	}, time.Now(), "id@b.de", boundary())
	if err != nil {
		t.Fatal(err)
	}
	for l := range strings.SplitSeq(string(raw), "\r\n") {
		// RFC 5322's limit is 998; the sections of an encoded name keep to the 78 it recommends.
		if len(l) > 998 || strings.HasPrefix(l, " filename*") && len(l) > 78 {
			t.Errorf("a line of %d characters: %q", len(l), l)
		}
	}
	msg, err := netmail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	media, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil || media != "multipart/mixed" {
		t.Fatalf("content type %q (%v)", msg.Header.Get("Content-Type"), err)
	}
	r := multipart.NewReader(msg.Body, params["boundary"])
	first, err := r.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	if kind, _, _ := mime.ParseMediaType(first.Header.Get("Content-Type")); kind != "multipart/alternative" {
		t.Errorf("first part %q, want the alternative", kind)
	}
	file, err := r.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	if got := file.FileName(); got != long {
		t.Errorf("file name read back %q, want %q", got, long)
	}
	body, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, file))
	if err != nil || !bytes.Equal(body, data) {
		t.Errorf("file bytes read back differ (%v)", err)
	}
	if _, err := r.NextPart(); !errors.Is(err, io.EOF) {
		t.Errorf("more parts than files: %v", err)
	}
}

// TestSafeName pins what a file name may carry into a header and onto a recipient's disk: no line
// break (header injection), no quote or backslash (the quoted string), no folder (a path), no
// invisible format character (a right-to-left override disguising an extension), no leading dot.
func TestSafeName(t *testing.T) {
	for _, tc := range []struct{ in, kind, want string }{
		{"rechnung.pdf", "application/pdf", "rechnung.pdf"},
		{"a\r\nBcc: x@evil.de.pdf", "application/pdf", "aBcc_ x@evil.de.pdf"},
		{`say "hi".txt`, "text/plain", "say _hi_.txt"},
		{`..\..\windows\evil.exe`, "", "evil.exe"},
		{"../../etc/passwd", "", "passwd"},
		{"notes/2026/plan.md", "", "plan.md"},
		{"photo‮gpj.exe", "", "photogpj.exe"},
		{".hidden", "", "hidden"},
		{"trailing. ", "", "trailing"},
		{"", "image/jpeg", "attachment.jpg"},
		{"\r\n", "application/pdf", "attachment.pdf"},
		{"a\tb.txt", "", "a b.txt"},
		{"Grüße.txt", "", "Grüße.txt"},
	} {
		got := SafeName(tc.in, tc.kind)
		if got != tc.want {
			t.Errorf("SafeName(%q) = %q, want %q", tc.in, got, tc.want)
		}
		if strings.ContainsAny(got, "\r\n\"\\/") {
			t.Errorf("SafeName(%q) = %q still carries a forbidden character", tc.in, got)
		}
	}
	long := SafeName(strings.Repeat("ü", 200)+".pdf", "")
	if len(long) > maxNameBytes || !strings.HasSuffix(long, ".pdf") || !utf8Valid(long) {
		t.Errorf("a long name was cut to %q (%d bytes)", long, len(long))
	}
}

func utf8Valid(s string) bool { return strings.ToValidUTF8(s, "�") == s }

// TestAttachmentHeaderStaysOneHeader pins that whatever a name was, the part's header block is the
// three headers compose writes and nothing a name smuggled in.
func TestAttachmentHeaderStaysOneHeader(t *testing.T) {
	name := SafeName("x\r\nContent-Type: text/html\r\n\r\n<script>.pdf", "application/pdf")
	raw, err := compose("ich@firma.de", Outgoing{
		To: []string{"a@b.de"}, Subject: "x", Body: "y",
		Files: []File{{Name: name, MIME: "application/pdf", Data: []byte("%PDF")}},
	}, time.Now(), "id@b.de", "nocturn-b4")
	if err != nil {
		t.Fatal(err)
	}
	msg, _ := netmail.ReadMessage(bytes.NewReader(raw))
	_, params, _ := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	r := multipart.NewReader(msg.Body, params["boundary"])
	_, _ = r.NextPart()
	p, err := r.NextRawPart()
	if err != nil {
		t.Fatal(err)
	}
	if name != "html_script_.pdf" || len(p.Header) != 3 || p.Header.Get("Content-Type") != `application/pdf; name="html_script_.pdf"` {
		t.Errorf("the part's header is %v", p.Header)
	}
}

// TestDetectTypeByContent pins that the bytes decide what a file is and the name only narrows it:
// text named .pdf is text, a PDF named .txt is a PDF.
func TestDetectTypeByContent(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	zip := []byte("PK\x03\x04\x14\x00\x00\x00")
	for _, tc := range []struct {
		data       []byte
		name, want string
	}{
		{[]byte("%PDF-1.7\n"), "brief.txt", "application/pdf"},
		{[]byte("plain words"), "brief.pdf", "text/plain; charset=utf-8"},
		{[]byte("a,b\n1,2\n"), "data.csv", "text/csv; charset=utf-8"},
		{png, "photo.jpg", "image/png"},
		{zip, "report.docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document"},
		{zip, "report.pdf", "application/zip"},
		{[]byte{0, 1, 2, 3, 0xff}, "x.csv", "application/octet-stream"},
	} {
		if got := DetectType(tc.data, tc.name); got != tc.want {
			t.Errorf("DetectType(%q, %q) = %q, want %q", tc.data, tc.name, got, tc.want)
		}
	}
}

// TestCleanPath pins the lexical half of keeping a path inside the workspace (the other half is the
// os.Root the workspace opens it through).
func TestCleanPath(t *testing.T) {
	for in, want := range map[string]string{
		"knowledge/invoice.pdf": "knowledge/invoice.pdf",
		"./a/../b.txt":          "b.txt",
	} {
		if got, err := CleanPath(in); err != nil || got != want {
			t.Errorf("CleanPath(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "/etc/passwd", "../outside.txt", "a/../../x", `a\..\x`, "..", ".", "a\x00b", "a\nb"} {
		if got, err := CleanPath(bad); err == nil {
			t.Errorf("CleanPath(%q) = %q, want a refusal", bad, got)
		}
	}
}

// fakeFiles is a workspace of files for the tool tests: the mount as a map, the kept files as one.
type fakeFiles struct {
	mount map[string][]byte
	kept  map[string][]byte
	reads []string
}

func (f *fakeFiles) Read(_ context.Context, p string, limit int64) ([]byte, error) {
	f.reads = append(f.reads, p)
	data, ok := f.mount[p]
	if !ok {
		return nil, fmt.Errorf("%s: not found", p)
	}
	return data[:min(int64(len(data)), limit+1)], nil
}

func (f *fakeFiles) Kept(_ context.Context, ref string, limit int64) ([]byte, error) {
	data, ok := f.kept[ref]
	if !ok {
		return nil, fmt.Errorf("%s is not a file of this conversation", ref)
	}
	return data[:min(int64(len(data)), limit+1)], nil
}

func (f *fakeFiles) Save(context.Context, string, []byte) error {
	return errors.New("not in this test")
}

var testRef = strings.Repeat("ab", 32)

// TestSendCarriesItsAttachments: the files named go out typed by their bytes and named safely.
func TestSendCarriesItsAttachments(t *testing.T) {
	m, _, sent, ctx := harness(t, true)
	m.files = &fakeFiles{
		mount: map[string][]byte{"knowledge/rechnung.pdf": []byte("%PDF-1.4 x")},
		kept:  map[string][]byte{testRef: []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")},
	}
	_, err := m.sendTool(ctx, `{"to":["chef@firma.de"],"subject":"s","body":"b","attachments":[`+
		`{"path":"knowledge/rechnung.pdf"},{"ref":"`+testRef+`","name":"foto\r\n.png"}]}`)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	files := (*sent)[0].msg.Files
	if len(files) != 2 || files[0].Name != "rechnung.pdf" || files[0].MIME != "application/pdf" ||
		files[1].Name != "foto.png" || files[1].MIME != "image/png" {
		t.Errorf("files sent: %+v", files)
	}
}

// TestSendCapsTheCount: more files than a message carries is refused before anybody is asked.
func TestSendCapsTheCount(t *testing.T) {
	m, ap, sent, ctx := harness(t, true)
	files := &fakeFiles{mount: map[string][]byte{}}
	var list []string
	for i := range MaxAttachments + 1 {
		p := fmt.Sprintf("f%d.txt", i)
		files.mount[p] = []byte("x")
		list = append(list, `{"path":"`+p+`"}`)
	}
	m.files = files
	_, err := m.sendTool(ctx, `{"to":["chef@firma.de"],"subject":"s","body":"b","attachments":[`+strings.Join(list, ",")+`]}`)
	if err == nil || !strings.Contains(err.Error(), "at most") {
		t.Fatalf("send = %v, want the count refused", err)
	}
	if len(*sent) != 0 || len(ap.actions()) != 0 || len(files.reads) != 0 {
		t.Errorf("a refused count still read %v, asked %v or sent %d", files.reads, ap.actions(), len(*sent))
	}
}

// TestSendCapsTheBytes: files larger together than a message carries are refused, one file alone
// or several adding up.
func TestSendCapsTheBytes(t *testing.T) {
	half := bytes.Repeat([]byte("a"), MaxAttachmentBytes/2+1)
	for name, list := range map[string]string{
		"one too large": `{"path":"big.bin"}`,
		"two together":  `{"path":"half1.txt"},{"path":"half2.txt"}`,
	} {
		t.Run(name, func(t *testing.T) {
			m, _, sent, ctx := harness(t, true)
			m.files = &fakeFiles{mount: map[string][]byte{
				"big.bin":   bytes.Repeat([]byte{0}, MaxAttachmentBytes+1),
				"half1.txt": half,
				"half2.txt": half,
			}}
			_, err := m.sendTool(ctx, `{"to":["chef@firma.de"],"subject":"s","body":"b","attachments":[`+list+`]}`)
			if err == nil || !strings.Contains(err.Error(), "MiB") {
				t.Fatalf("send = %v, want the size refused", err)
			}
			if len(*sent) != 0 {
				t.Error("an oversized message was sent")
			}
		})
	}
	// Exactly at the cap goes.
	m, _, sent, ctx := harness(t, true)
	m.files = &fakeFiles{mount: map[string][]byte{"full.bin": bytes.Repeat([]byte{0}, MaxAttachmentBytes)}}
	if _, err := m.sendTool(ctx, `{"to":["chef@firma.de"],"subject":"s","body":"b","attachments":[{"path":"full.bin"}]}`); err != nil || len(*sent) != 1 {
		t.Errorf("a message exactly at the cap: %v", err)
	}
}

// TestSendRefusesASecretInATextAttachment: a stored secret inside a text file is caught as one in
// the body is, and the model is told only that sending was refused.
func TestSendRefusesASecretInATextAttachment(t *testing.T) {
	for name, file := range map[string][]byte{
		"text":     []byte("config:\npassword = hunter2-und-mehr\n"),
		"csv":      []byte("user,pass\nich,hunter2-und-mehr\n"),
		"the name": []byte("harmless"),
	} {
		t.Run(name, func(t *testing.T) {
			m, _, sent, ctx := harness(t, true)
			store := secret.NewStore()
			store.Set("mail.smtp.password", []byte("hunter2-und-mehr"))
			m.scanner = secret.NewScanner(store)
			p := "notes.txt"
			if name == "csv" {
				p = "data.csv"
			}
			if name == "the name" {
				p = "hunter2-und-mehr.txt"
			}
			m.files = &fakeFiles{mount: map[string][]byte{p: file}}
			_, err := m.sendTool(ctx, `{"to":["chef@firma.de"],"subject":"s","body":"b","attachments":[{"path":"`+p+`"}]}`)
			if err == nil || err.Error() != "sending was refused" {
				t.Fatalf("send = %v, want a refusal that names nothing", err)
			}
			if len(*sent) != 0 {
				t.Error("a message carrying a secret was sent")
			}
		})
	}
}

// TestSendRefusesAttachmentsItCannotRead: a path that is no workspace path, a ref that is no kept
// file, an entry naming both or neither — each is refused before anybody is asked about a recipient.
func TestSendRefusesAttachmentsItCannotRead(t *testing.T) {
	for _, entry := range []string{
		`{"path":"/etc/passwd"}`,
		`{"path":"../../secrets.enc"}`,
		`{"ref":"../../etc/passwd"}`,
		`{"ref":"` + strings.Repeat("cd", 32) + `"}`,
		`{"path":"a.txt","ref":"` + testRef + `"}`,
		`{}`,
	} {
		m, ap, sent, ctx := harness(t, true)
		m.files = &fakeFiles{mount: map[string][]byte{"a.txt": []byte("a")}, kept: map[string][]byte{testRef: []byte("x")}}
		if _, err := m.sendTool(ctx, `{"to":["chef@firma.de"],"subject":"s","body":"b","attachments":[`+entry+`]}`); err == nil {
			t.Errorf("%s was sent", entry)
		}
		if len(*sent) != 0 || len(ap.actions()) != 0 {
			t.Errorf("%s: asked %v, sent %d", entry, ap.actions(), len(*sent))
		}
	}
}

// TestSendWithoutFilesRefusesAttachments: a mailbox the workspace gave no files sends none.
func TestSendWithoutFilesRefusesAttachments(t *testing.T) {
	m, _, _, ctx := harness(t, true)
	_, err := m.sendTool(ctx, `{"to":["chef@firma.de"],"subject":"s","body":"b","attachments":[{"path":"a.txt"}]}`)
	if !errors.Is(err, errNoFiles) {
		t.Errorf("send = %v, want %v", err, errNoFiles)
	}
}

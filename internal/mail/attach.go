package mail

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
)

// This file is what a message carries besides its words: the files a call names for it to send, and
// how each is named and typed on its way out. Where the bytes come from is the workspace's (Files):
// this package knows a path in the workspace and a kept file's ref, and never a host path.

// Attachment is one file a call names for a message to carry: a workspace path (Path), or a file
// nocturn keeps by its content (Ref: a picture of the conversation, a file the owner added on the
// phone), never both. Name is the name it goes out under; empty, the path's own name, or one made from
// its type. It is the shape of an item of a property of format agentkit.FormatAttachment.
type Attachment struct {
	Path string `json:"path,omitempty"`
	Ref  string `json:"ref,omitempty"`
	Name string `json:"name,omitempty"`
}

// Files is where an attachment's bytes come from and where a saved one goes: the workspace's mount
// and its kept files. The workspace provides it; without one a message carries no attachments and
// nothing is saved.
type Files interface {
	// Read returns the workspace file at p, a clean workspace-relative path (CleanPath), reading at
	// most limit+1 bytes so a caller can tell a file that ends at limit from a larger one. It checks the
	// gate first: the read is decided as file_read's would be, for the holder on ctx.
	Read(ctx context.Context, p string, limit int64) ([]byte, error)
	// Kept returns the file kept under ref, at most limit+1 bytes, when the conversation of the calling
	// turn carries it or the owner approved the call that names it; any other ref is refused.
	Kept(ctx context.Context, ref string, limit int64) ([]byte, error)
	// Save writes data to the workspace at p, a clean workspace-relative path, making its folders,
	// and refuses a file that exists. It checks the gate first: a write of p, decided by the calling
	// tool's node as a file write.
	Save(ctx context.Context, p string, data []byte) error
}

// The limits of what one message carries. A cap on the count keeps the approval a list a person
// reads on a phone; the cap on bytes keeps the message under what providers take (10 MiB grows by a
// third in base64, and 25 MB is the common ceiling).
const (
	MaxAttachments     = 10
	MaxAttachmentBytes = 10 << 20
)

// maxNameBytes bounds a file name as it goes out. A name is foreign to the recipient's client and
// lands in a header: long enough for a real name, short enough that its encoded form stays a few
// lines.
const maxNameBytes = 100

// Described is what an attachment would be when sent, for a surface to show before anybody approves
// the message: the name it goes out under, its type by its bytes, its size, the ref of a kept
// picture to show it by ("" for anything else), and why it cannot be sent ("" when it can).
type Described struct {
	Name    string
	MIME    string
	Size    int64
	Preview string
	Problem string
}

// NameOf is the name an attachment was given before SafeName makes it safe: its own, or its path's
// last element; "" for a kept file without one.
func NameOf(a Attachment) string {
	if a.Name != "" || a.Path == "" {
		return a.Name
	}
	return path.Base(a.Path)
}

// File is an attachment as it goes out: the name it carries, its type as its bytes say, its bytes.
type File struct {
	Name string
	MIME string
	Data []byte
}

// errNoFiles answers a call that names attachments in a workspace that keeps none.
var errNoFiles = errors.New("attachments: this mailbox sends none here")

// attach reads the files a call names, in order, within the caps: no more than MaxAttachments, and
// no more than MaxAttachmentBytes together. Each is typed by its content and named safely; a path is
// read through Files, which puts the read to the gate.
func (m *Mailbox) attach(ctx context.Context, list []Attachment) ([]File, error) {
	if len(list) == 0 {
		return nil, nil
	}
	if m.files == nil {
		return nil, errNoFiles
	}
	if len(list) > MaxAttachments {
		return nil, fmt.Errorf("attachments: %d named, a message carries at most %d", len(list), MaxAttachments)
	}
	left := int64(MaxAttachmentBytes)
	out := make([]File, 0, len(list))
	for i, a := range list {
		data, name, err := m.open(ctx, a, left)
		if err != nil {
			return nil, fmt.Errorf("attachment %d: %w", i+1, err)
		}
		if int64(len(data)) > left {
			return nil, fmt.Errorf("attachments: more than %d MiB together; send fewer or smaller files", MaxAttachmentBytes>>20)
		}
		left -= int64(len(data))
		kind := DetectType(data, name)
		out = append(out, File{Name: SafeName(name, kind), MIME: kind, Data: data})
	}
	return out, nil
}

// open reads one attachment's bytes and the name it was given.
func (m *Mailbox) open(ctx context.Context, a Attachment, limit int64) ([]byte, string, error) {
	switch {
	case a.Path != "" && a.Ref != "":
		return nil, "", errors.New("name a path or a ref, not both")
	case a.Path != "":
		p, err := CleanPath(a.Path)
		if err != nil {
			return nil, "", err
		}
		data, err := m.files.Read(ctx, p, limit)
		if err != nil {
			return nil, "", err
		}
		return data, NameOf(Attachment{Path: p, Name: a.Name}), nil
	case a.Ref != "":
		if !validRef(a.Ref) {
			return nil, "", fmt.Errorf("%q is no ref of a kept file", a.Ref)
		}
		data, err := m.files.Kept(ctx, a.Ref, limit)
		if err != nil {
			return nil, "", err
		}
		return data, a.Name, nil
	}
	return nil, "", errors.New("name a path in the workspace or the ref of a kept file")
}

// validRef reports whether ref has a kept file's form: the lowercase hex of a SHA-256. Only the form:
// whether this call may send it is Files.Kept's to say.
func validRef(ref string) bool {
	if len(ref) != 64 {
		return false
	}
	for _, c := range ref {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// CleanPath is a workspace-relative path in the one form the gate matches and Files opens: forward
// slashes, cleaned, inside the workspace. An absolute path, one that climbs out, one with a backslash
// or a control character is refused here; Files opens it through an os.Root as well, so a link inside
// the workspace that points out is refused by the kernel, not by this string.
func CleanPath(p string) (string, error) {
	if strings.TrimSpace(p) == "" {
		return "", errors.New("an empty path")
	}
	if strings.ContainsFunc(p, func(r rune) bool { return r == '\\' || unicode.IsControl(r) }) || path.IsAbs(p) {
		return "", fmt.Errorf("path %q is not a workspace path", p)
	}
	c := path.Clean(p)
	if c == "." || c == ".." || strings.HasPrefix(c, "../") {
		return "", fmt.Errorf("path %q escapes the workspace", p)
	}
	return c, nil
}

// DetectType is a file's MIME type as its bytes say (net/http's sniffer, the WHATWG algorithm). The
// name only narrows what the bytes leave open, within the family they show: text that is named .csv
// is text/csv, a zip named .docx is a Word document; a file whose bytes are text stays text whatever
// its name claims, and bytes nothing recognises are application/octet-stream.
func DetectType(data []byte, name string) string {
	sniffed := http.DetectContentType(data)
	base, params, err := mime.ParseMediaType(sniffed)
	if err != nil {
		return "application/octet-stream"
	}
	ext := strings.ToLower(path.Ext(name))
	switch base {
	case "text/plain":
		if t, ok := textTypes[ext]; ok {
			base = t
		}
	case "application/zip":
		if t, ok := zipTypes[ext]; ok {
			base = t
		}
	}
	if cs := params["charset"]; cs != "" && isText(base) {
		return mime.FormatMediaType(base, map[string]string{"charset": cs})
	}
	return base
}

// textTypes narrow what the sniffer calls plain text, by the name's extension. A fixed table rather
// than mime.TypeByExtension, which reads the host's mime.types and so answers differently per machine.
var textTypes = map[string]string{
	".csv":  "text/csv",
	".tsv":  "text/tab-separated-values",
	".md":   "text/markdown",
	".ics":  "text/calendar",
	".vcf":  "text/vcard",
	".json": "application/json",
	".xml":  "application/xml",
}

// zipTypes narrow a zip archive to the document formats that are one.
var zipTypes = map[string]string{
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".odt":  "application/vnd.oasis.opendocument.text",
	".ods":  "application/vnd.oasis.opendocument.spreadsheet",
	".odp":  "application/vnd.oasis.opendocument.presentation",
	".epub": "application/epub+zip",
}

// isText reports whether a type is text a person (or the leak scanner) reads as it is.
func isText(kind string) bool {
	base, _, _ := strings.Cut(kind, ";")
	base = strings.TrimSpace(base)
	return strings.HasPrefix(base, "text/") || base == "application/json" || base == "application/xml"
}

// extensions is the extension a name made from a type gets.
var extensions = map[string]string{
	"application/pdf": ".pdf", "image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp",
	"image/gif": ".gif", "text/plain": ".txt", "text/csv": ".csv", "text/html": ".html",
	"audio/wav": ".wav", "audio/webm": ".webm", "audio/ogg": ".ogg", "audio/mp4": ".m4a",
}

// SafeName is the name a file goes out under. It is the last element of what it was given, whatever
// separator that used, without control characters (a CR or LF would end the header line it is
// written into), without the characters a quoted header parameter or a file system gives a meaning
// (quotes, backslashes, colons, wildcards), without invisible format characters (a right-to-left
// override turns "gpj.exe" into what reads as "exe.jpg"), and with no leading dot or trailing dot or
// space. It is cut to maxNameBytes, keeping its extension. Nothing left, it is "attachment" with the
// extension of its type.
func SafeName(name, kind string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	var b strings.Builder
	for _, r := range name {
		switch {
		case r == '\t':
			b.WriteByte(' ')
		case r == utf8.RuneError, unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			continue
		case strings.ContainsRune(`"\:*?<>|`, r):
			b.WriteByte('_')
		case unicode.IsSpace(r):
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), " .")
	if len(out) > maxNameBytes {
		ext := path.Ext(out)
		if len(ext) > 16 {
			ext = ""
		}
		stem := out[:maxNameBytes-len(ext)]
		for !utf8.ValidString(stem) { // never cut a character in two
			stem = stem[:len(stem)-1]
		}
		out = strings.TrimRight(stem, " .") + ext
	}
	if out == "" {
		base, _, _ := strings.Cut(kind, ";")
		return "attachment" + extensions[strings.TrimSpace(base)]
	}
	return out
}

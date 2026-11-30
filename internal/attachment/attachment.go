// Package attachment keeps the images, the voice recordings and the documents people send into a
// workspace's chats and work items: one folder per workspace, each file stored once under the SHA-256 of its bytes, so the same photo
// sent twice, or into two chats, is one file.
//
// What is kept is checked by its bytes, never by what the sender said it was: JPEG, PNG and WebP
// images are taken, HEIC is refused by name (nothing here can decode it, and the app converts before
// it uploads); recordings in WebM or Ogg with Opus, MP4 or ADTS with AAC, and WAV are taken, an MP4
// or WebM file with a video track is not; PDF documents are taken where a limit for them is set;
// anything else is refused. A ref is the hex digest and
// nothing else, and every file is opened through an os.Root on the folder, so a ref a client made up
// cannot reach outside it. A ref names an image, a recording or a document, and each is only ever used
// as what it is (Use, UseAudio, UseFile).
//
// A file is kept while a chat or a work item holds it (the caller says which refs are held). Deleting a chat releases its images (Release), sparing one
// used in the last minutes, which a running turn may hold; an upload no message ever used, and what a
// release spared, is swept after an hour (Sweep) — long enough for the message it was uploaded for to
// be sent.
package attachment

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
)

// The defaults of Limits, for a daemon whose settings name none. 10 MiB is a phone photo with room
// to spare and half of what OpenAI and Gemini take inline in one request. 8 MiB of recording is an
// hour of Opus or eight minutes of AAC, and a third more in base64 still fits the 20 MB Gemini takes
// inline.
const (
	DefaultMaxBytes      = 10 << 20
	DefaultMaxAudioBytes = 8 << 20
	DefaultMaxFileBytes  = 16 << 20
	DefaultPerMessage    = 4
)

// MIMEPDF is the one document type kept.
const MIMEPDF = "application/pdf"

// IsDocument reports whether mime, as Sniff names it, is a document.
func IsDocument(mime string) bool { return mime == MIMEPDF }

// How long an image no chat holds is spared, from when it was last uploaded or used (Put, Use).
const (
	// grace is what a sweep spares: an upload waiting for the message it was made for.
	grace = time.Hour
	// releaseGrace is what a release spares: an image used this recently may belong to a turn still
	// running, whose message no transcript holds until the turn ends (a turn is bounded at minutes).
	releaseGrace = 10 * time.Minute
)

// Limits is what one image, one recording, one document and one message may hold.
type Limits struct {
	MaxBytes      int64 // the largest image accepted, in bytes
	MaxAudioBytes int64 // the largest recording accepted, in bytes
	MaxFileBytes  int64 // the largest document accepted, in bytes; 0 keeps no documents
	PerMessage    int   // the most images one message may carry
}

// Largest is the most bytes an upload may have before its type is known: the largest of the limits.
func (l Limits) Largest() int64 { return max(l.MaxBytes, l.MaxAudioBytes, l.MaxFileBytes) }

var (
	// ErrTooLarge is an image over Limits.MaxBytes, a recording over Limits.MaxAudioBytes or a
	// document over Limits.MaxFileBytes.
	ErrTooLarge = errors.New("attachment: larger than the limit")
	// ErrHEIC is a HEIC or HEIF image. Named apart from ErrUnsupported because it is the one a phone
	// sends by default, and "unsupported" alone would not tell anybody what to do.
	ErrHEIC = errors.New("attachment: HEIC is not accepted; send the photo as JPEG")
	// ErrUnsupported is anything that is not a JPEG, PNG or WebP image, a recording Sniff names, or a
	// PDF where documents are kept.
	ErrUnsupported = errors.New("attachment: not a JPEG, PNG or WebP image, a WebM, Ogg, MP4, AAC or WAV recording, nor a PDF")
	// ErrNotFile is a ref that names an image or a recording where a document was expected.
	ErrNotFile = errors.New("attachment: not a document")
	// ErrInvalidRef is a ref that is not one this package could have made.
	ErrInvalidRef = errors.New("attachment: invalid ref")
	// ErrNotFound is a well-formed ref nothing is kept under.
	ErrNotFound = errors.New("attachment: no such file")
)

// Info is one kept file: its ref, its type as its bytes say, its size.
type Info struct {
	Ref  string
	MIME string
	Size int64
}

// Store is one workspace's kept images and recordings.
type Store struct {
	root   *os.Root
	limits Limits
}

// Open opens (creating it, 0700) the folder dir as a Store with limits.
func Open(dir string, limits Limits) (*Store, error) {
	if limits.MaxBytes <= 0 || limits.MaxAudioBytes <= 0 || limits.PerMessage <= 0 {
		return nil, fmt.Errorf("attachment: limits %+v must be positive", limits)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("attachment: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("attachment: %w", err)
	}
	return &Store{root: root, limits: limits}, nil
}

// Close releases the folder's handle.
func (s *Store) Close() error { return s.root.Close() }

// Limits is what one image, one recording and one message may hold.
func (s *Store) Limits() Limits { return s.limits }

// Put keeps the image or the recording read from r. It reads at most one byte past the larger limit,
// so an oversized body is refused without being held; the type is sniffed from the bytes and the
// limit of that type applies. A file already kept is not written again, and its grace starts over.
func (s *Store) Put(r io.Reader) (Info, error) {
	data, err := io.ReadAll(io.LimitReader(r, s.limits.Largest()+1))
	if err != nil {
		return Info{}, fmt.Errorf("attachment: read: %w", err)
	}
	mime, err := Sniff(data)
	if err != nil {
		if int64(len(data)) > s.limits.Largest() {
			return Info{}, fmt.Errorf("%w (%d bytes)", ErrTooLarge, s.limits.Largest())
		}
		return Info{}, err
	}
	limit := s.limits.MaxBytes
	switch {
	case IsAudio(mime):
		limit = s.limits.MaxAudioBytes
	case IsDocument(mime):
		if s.limits.MaxFileBytes <= 0 {
			return Info{}, ErrUnsupported
		}
		limit = s.limits.MaxFileBytes
	}
	if int64(len(data)) > limit {
		return Info{}, fmt.Errorf("%w (%d bytes)", ErrTooLarge, limit)
	}
	if err := soundOnly(mime, data); err != nil {
		return Info{}, err
	}
	sum := sha256.Sum256(data)
	ref := hex.EncodeToString(sum[:])
	if _, err := s.root.Stat(ref); errors.Is(err, fs.ErrNotExist) {
		if err := s.write(ref, data); err != nil {
			return Info{}, err
		}
	} else if err != nil {
		return Info{}, fmt.Errorf("attachment: %w", err)
	}
	if err := s.renew(ref); err != nil {
		return Info{}, err
	}
	return Info{Ref: ref, MIME: mime, Size: int64(len(data))}, nil
}

// write puts data under ref whole or not at all: a temporary file, synced, renamed into place.
func (s *Store) write(ref string, data []byte) error {
	tmp := ".tmp-" + rand.Text()
	f, err := s.root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("attachment: %w", err)
	}
	_, werr := f.Write(data)
	if werr == nil {
		werr = f.Sync()
	}
	if err := errors.Join(werr, f.Close()); err != nil {
		_ = s.root.Remove(tmp)
		return fmt.Errorf("attachment: write: %w", err)
	}
	if err := s.root.Rename(tmp, ref); err != nil {
		_ = s.root.Remove(tmp)
		return fmt.Errorf("attachment: %w", err)
	}
	return nil
}

// renew starts an image's grace over.
func (s *Store) renew(ref string) error {
	now := time.Now()
	if err := s.root.Chtimes(ref, now, now); err != nil {
		return fmt.Errorf("attachment: %w", err)
	}
	return nil
}

// Use is the image kept under ref, as a message carries it, for a message about to be sent: the type
// is read from its bytes rather than taken from the client, and its grace starts over, so it outlives
// the turn even if no chat held it yet. A recording or a document is refused (ErrNotImage).
func (s *Store) Use(ref string) (agentkit.Image, error) {
	mime, err := s.use(ref)
	if err != nil {
		return agentkit.Image{}, err
	}
	if IsAudio(mime) || IsDocument(mime) {
		return agentkit.Image{}, ErrNotImage
	}
	return agentkit.Image{MIME: mime, Ref: ref}, nil
}

// UseAudio is the recording kept under ref, as Use is the image: its type from its bytes, its grace
// started over. durationMs is how long the recorder said it ran, which is shown and never checked. An
// image is refused (ErrNotAudio).
func (s *Store) UseAudio(ref string, durationMs int64) (agentkit.Audio, error) {
	mime, err := s.use(ref)
	if err != nil {
		return agentkit.Audio{}, err
	}
	if !IsAudio(mime) {
		return agentkit.Audio{}, ErrNotAudio
	}
	return agentkit.Audio{MIME: mime, Ref: ref, DurationMs: max(durationMs, 0)}, nil
}

// UseFile is the document kept under ref, its type from its bytes and its grace started over. An
// image or a recording is refused (ErrNotFile).
func (s *Store) UseFile(ref string) (Info, error) {
	mime, err := s.use(ref)
	if err != nil {
		return Info{}, err
	}
	if !IsDocument(mime) {
		return Info{}, ErrNotFile
	}
	return Info{Ref: ref, MIME: mime}, nil
}

// Kind is the type of the file kept under ref, as its bytes say, with its grace started over:
// whatever it is. What it is then decides how it may be used.
func (s *Store) Kind(ref string) (string, error) { return s.use(ref) }

// use sniffs the file kept under ref and starts its grace over.
func (s *Store) use(ref string) (string, error) {
	f, err := s.open(ref)
	if err != nil {
		return "", err
	}
	defer f.Close()
	mime, err := sniffFile(f)
	if err != nil {
		return "", err
	}
	if err := s.renew(ref); err != nil {
		return "", err
	}
	return mime, nil
}

// Load returns the bytes kept under ref. It is the agentkit.MediaLoader a session loads images with,
// and what a recording is read by to be transcribed.
func (s *Store) Load(_ context.Context, ref string) ([]byte, error) {
	if !ValidRef(ref) {
		return nil, ErrInvalidRef
	}
	data, err := s.root.ReadFile(ref)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	return data, err
}

// Open returns the file kept under ref and its type, for serving it to a device. The caller closes it.
func (s *Store) Open(ref string) (*os.File, string, error) {
	f, err := s.open(ref)
	if err != nil {
		return nil, "", err
	}
	mime, err := sniffFile(f)
	if err != nil {
		f.Close()
		return nil, "", err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		f.Close()
		return nil, "", fmt.Errorf("attachment: %w", err)
	}
	return f, mime, nil
}

func (s *Store) open(ref string) (*os.File, error) {
	if !ValidRef(ref) {
		return nil, ErrInvalidRef
	}
	f, err := s.root.Open(ref)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("attachment: %w", err)
	}
	return f, nil
}

// Release deletes the files among refs that used does not hold and that were not used in the last
// minutes — what a deleted chat leaves behind that no other chat shares. It returns how many it
// deleted; one it spared is left for a later Sweep.
func (s *Store) Release(refs []string, used map[string]bool) (int, error) {
	return s.release(refs, used, releaseGrace)
}

func (s *Store) release(refs []string, used map[string]bool, spare time.Duration) (int, error) {
	n := 0
	var errs []error
	for _, ref := range refs {
		if used[ref] || !ValidRef(ref) {
			continue
		}
		deleted, err := s.drop(ref, spare)
		if err != nil {
			errs = append(errs, err)
		}
		if deleted {
			n++
		}
	}
	return n, errors.Join(errs...)
}

// Sweep deletes every file used does not hold that was not uploaded or used within the hour, and
// every temporary file a write left behind: uploads no message was ever sent with, and what a release
// spared. It returns how many files it deleted.
func (s *Store) Sweep(used map[string]bool) (int, error) {
	entries, err := fs.ReadDir(s.root.FS(), ".")
	if err != nil {
		return 0, fmt.Errorf("attachment: %w", err)
	}
	refs := make([]string, 0, len(entries))
	var errs []error
	for _, e := range entries {
		name := e.Name()
		switch {
		case ValidRef(name):
			refs = append(refs, name)
		case strings.HasPrefix(name, ".tmp-"):
			if expired(e) {
				errs = append(errs, s.root.Remove(name))
			}
		}
	}
	n, err := s.release(refs, used, grace)
	return n, errors.Join(append(errs, err)...)
}

// drop deletes ref unless it was uploaded or used within spare, reporting whether it did.
func (s *Store) drop(ref string, spare time.Duration) (bool, error) {
	info, err := s.root.Stat(ref)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("attachment: %w", err)
	}
	if time.Since(info.ModTime()) < spare {
		return false, nil
	}
	if err := s.root.Remove(ref); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, fmt.Errorf("attachment: %w", err)
	}
	return true, nil
}

// expired reports whether a directory entry is older than the grace period; one that cannot be
// stated is left alone.
func expired(e fs.DirEntry) bool {
	info, err := e.Info()
	return err == nil && time.Since(info.ModTime()) >= grace
}

// ValidRef reports whether ref is one this package could have made: 64 lowercase hex digits, the
// SHA-256 of a kept file. Nothing else — no separator, no dot, no other length — reaches the disk.
func ValidRef(ref string) bool {
	if len(ref) != sha256.Size*2 {
		return false
	}
	for _, r := range ref {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// sniffLen is how many bytes Sniff needs to tell the accepted types apart: an Ogg page's codec header
// ends at 36, a WebM header names its document type within the first 40.
const sniffLen = 64

// sniffFile sniffs the start of f.
func sniffFile(f *os.File) (string, error) {
	head := make([]byte, sniffLen)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", fmt.Errorf("attachment: %w", err)
	}
	return Sniff(head[:n])
}

// Sniff names a file's type from its first bytes: image/jpeg, image/png or image/webp, ErrHEIC for
// HEIC and HEIF, a recording's type (IsAudio) for what a voice recorder writes, application/pdf for
// a PDF, ErrUnsupported for anything else. Whether an MP4 or WebM file holds sound alone takes the whole of it (Put checks).
func Sniff(data []byte) (string, error) {
	switch {
	case bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}):
		return "image/jpeg", nil
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png", nil
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return "image/webp", nil
	case len(data) >= 12 && string(data[4:8]) == "ftyp" && heifBrand(string(data[8:12])):
		return "", ErrHEIC
	case bytes.HasPrefix(data, []byte("%PDF-")):
		return MIMEPDF, nil
	}
	if mime := sniffAudio(data); mime != "" {
		return mime, nil
	}
	return "", ErrUnsupported
}

// heifBrand reports whether an ISO media file's major brand is HEIC or HEIF.
func heifBrand(brand string) bool {
	switch brand {
	case "heic", "heix", "heim", "heis", "hevc", "hevx", "hevm", "hevs", "mif1", "msf1":
		return true
	}
	return false
}

var _ agentkit.MediaLoader = (*Store)(nil).Load

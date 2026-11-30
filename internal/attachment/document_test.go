package attachment_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/efuturetoday/nocturn/internal/attachment"
)

var pdf = append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte{6}, 64)...)

// A PDF is kept only where documents have a limit, under that limit, and is never used as an image.
func TestDocuments(t *testing.T) {
	if _, err := open(t, t.TempDir(), 1<<20).Put(bytes.NewReader(pdf)); !errors.Is(err, attachment.ErrUnsupported) {
		t.Fatalf("a PDF without a document limit: %v", err)
	}
	s, err := attachment.Open(t.TempDir(), attachment.Limits{MaxBytes: 1 << 20, MaxAudioBytes: 1 << 20, MaxFileBytes: int64(len(pdf)), PerMessage: 4})
	if err != nil {
		t.Fatal(err)
	}
	info, err := s.Put(bytes.NewReader(pdf))
	if err != nil || info.MIME != attachment.MIMEPDF {
		t.Fatalf("Put = %+v, %v", info, err)
	}
	if _, err := s.Put(bytes.NewReader(append(pdf, 0))); !errors.Is(err, attachment.ErrTooLarge) {
		t.Fatalf("a PDF over its limit: %v", err)
	}
	if _, err := s.Use(info.Ref); !errors.Is(err, attachment.ErrNotImage) {
		t.Fatalf("a PDF used as an image: %v", err)
	}
	if got, err := s.UseFile(info.Ref); err != nil || got.MIME != attachment.MIMEPDF {
		t.Fatalf("UseFile = %+v, %v", got, err)
	}
	img, _ := s.Put(bytes.NewReader(jpeg))
	if _, err := s.UseFile(img.Ref); !errors.Is(err, attachment.ErrNotFile) {
		t.Fatalf("an image used as a document: %v", err)
	}
	if mime, err := s.Kind(img.Ref); err != nil || mime != "image/jpeg" {
		t.Fatalf("Kind = %q, %v", mime, err)
	}
}

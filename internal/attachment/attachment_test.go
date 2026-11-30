package attachment_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/efuturetoday/nocturn/internal/attachment"
)

var (
	jpeg = append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{1}, 64)...)
	png  = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{2}, 64)...)
	webp = append([]byte("RIFF\x00\x00\x00\x00WEBPVP8 "), bytes.Repeat([]byte{3}, 64)...)
	heic = append([]byte("\x00\x00\x00\x18ftypheic"), bytes.Repeat([]byte{4}, 64)...)
	gif  = append([]byte("GIF89a"), bytes.Repeat([]byte{5}, 64)...)
)

func open(t *testing.T, dir string, max int64) *attachment.Store {
	t.Helper()
	s, err := attachment.Open(dir, attachment.Limits{MaxBytes: max, MaxAudioBytes: max, PerMessage: 4})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestPut_SniffsTheType(t *testing.T) {
	s := open(t, t.TempDir(), 1<<10)
	for _, tt := range []struct {
		name string
		data []byte
		mime string
		err  error
	}{
		{"jpeg", jpeg, "image/jpeg", nil},
		{"png", png, "image/png", nil},
		{"webp", webp, "image/webp", nil},
		{"heic is refused by name", heic, "", attachment.ErrHEIC},
		{"gif", gif, "", attachment.ErrUnsupported},
		{"text", []byte("hello"), "", attachment.ErrUnsupported},
	} {
		t.Run(tt.name, func(t *testing.T) {
			info, err := s.Put(bytes.NewReader(tt.data))
			if !errors.Is(err, tt.err) {
				t.Fatalf("err = %v, want %v", err, tt.err)
			}
			if err == nil && (info.MIME != tt.mime || info.Size != int64(len(tt.data)) || !attachment.ValidRef(info.Ref)) {
				t.Fatalf("info = %+v", info)
			}
		})
	}
}

func TestPut_OneFilePerContent(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir, 1<<10)
	a, err := s.Put(bytes.NewReader(png))
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Put(bytes.NewReader(png))
	if err != nil {
		t.Fatal(err)
	}
	if a.Ref != b.Ref {
		t.Fatalf("the same bytes got two refs: %s, %s", a.Ref, b.Ref)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != a.Ref {
		t.Fatalf("folder holds %v, want the one image and no temporary file", entries)
	}
	got, err := s.Load(context.Background(), a.Ref)
	if err != nil || !bytes.Equal(got, png) {
		t.Fatalf("Load = %d bytes, %v", len(got), err)
	}
}

func TestPut_TheLimitIsInclusive(t *testing.T) {
	s := open(t, t.TempDir(), int64(len(jpeg)))
	if _, err := s.Put(bytes.NewReader(jpeg)); err != nil {
		t.Fatalf("an image of exactly the limit: %v", err)
	}
	if _, err := s.Put(bytes.NewReader(append(jpeg, 0))); !errors.Is(err, attachment.ErrTooLarge) {
		t.Fatalf("one byte over: err = %v, want ErrTooLarge", err)
	}
}

func TestRefs_CannotLeaveTheFolder(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "attachments")
	s := open(t, dir, 1<<10)
	// A file beside the folder, named the way a ref would be, and one reached by a link out of it.
	secret := strings.Repeat("a", 64)
	if err := os.WriteFile(filepath.Join(parent, secret), png, 0o600); err != nil {
		t.Fatal(err)
	}
	linked := strings.Repeat("b", 64)
	if err := os.Symlink(filepath.Join(parent, secret), filepath.Join(dir, linked)); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{"../" + secret, "/etc/passwd", "", strings.Repeat("A", 64), strings.Repeat("a", 63), "." + strings.Repeat("a", 63)} {
		if _, err := s.Load(context.Background(), ref); !errors.Is(err, attachment.ErrInvalidRef) {
			t.Errorf("Load(%q) = %v, want ErrInvalidRef", ref, err)
		}
		if _, err := s.Use(ref); !errors.Is(err, attachment.ErrInvalidRef) {
			t.Errorf("Use(%q) = %v, want ErrInvalidRef", ref, err)
		}
	}
	if _, err := s.Load(context.Background(), linked); err == nil {
		t.Error("a link out of the folder was followed")
	}
	if _, err := s.Use(strings.Repeat("c", 64)); !errors.Is(err, attachment.ErrNotFound) {
		t.Errorf("Use(unknown) = %v, want ErrNotFound", err)
	}
}

func TestUse_ReadsTheTypeFromTheBytes(t *testing.T) {
	s := open(t, t.TempDir(), 1<<10)
	info, err := s.Put(bytes.NewReader(webp))
	if err != nil {
		t.Fatal(err)
	}
	img, err := s.Use(info.Ref)
	if err != nil || img.MIME != "image/webp" || img.Ref != info.Ref || img.Data != nil {
		t.Fatalf("Use = %+v, %v", img, err)
	}
	f, mime, err := s.Open(info.Ref)
	if err != nil || mime != "image/webp" {
		t.Fatalf("Open = %s, %v", mime, err)
	}
	defer f.Close()
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(f); err != nil || !bytes.Equal(buf.Bytes(), webp) {
		t.Fatalf("Open read %d bytes, %v; want the whole image from its start", buf.Len(), err)
	}
}

func TestReleaseAndSweep_KeepWhatIsHeldAndWhatIsFresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := open(t, t.TempDir(), 1<<10)
		held, _ := s.Put(bytes.NewReader(jpeg))
		released, _ := s.Put(bytes.NewReader(png))
		orphan, _ := s.Put(bytes.NewReader(webp))
		used := map[string]bool{held.Ref: true}

		// Just used, so possibly a running turn's: a release spares it, a sweep too.
		if n, err := s.Release([]string{held.Ref, released.Ref}, used); n != 0 || err != nil {
			t.Fatalf("fresh release deleted %d, %v", n, err)
		}
		time.Sleep(11 * time.Minute)
		if n, err := s.Release([]string{held.Ref, released.Ref}, used); n != 1 || err != nil {
			t.Fatalf("Release deleted %d, %v; want the one no chat holds", n, err)
		}
		// An upload waiting for its message outlives a release's grace.
		if n, err := s.Sweep(used); n != 0 || err != nil {
			t.Fatalf("sweep within the hour deleted %d, %v", n, err)
		}
		time.Sleep(time.Hour)
		// A submit renews an image: it is not swept while its message is on the way.
		if _, err := s.Use(orphan.Ref); err != nil {
			t.Fatal(err)
		}
		if n, err := s.Sweep(used); n != 0 || err != nil {
			t.Fatalf("sweep after a use deleted %d, %v", n, err)
		}
		time.Sleep(2 * time.Hour)
		if n, err := s.Sweep(used); n != 1 || err != nil {
			t.Fatalf("sweep deleted %d, %v; want the orphan", n, err)
		}
		for ref, want := range map[string]bool{held.Ref: true, released.Ref: false, orphan.Ref: false} {
			if _, err := s.Use(ref); (err == nil) != want {
				t.Errorf("%s kept = %v, want %v", ref[:8], err == nil, want)
			}
		}
	})
}

func TestOpen_RefusesNoLimits(t *testing.T) {
	if _, err := attachment.Open(t.TempDir(), attachment.Limits{}); err == nil {
		t.Fatal("opened without limits")
	}
}

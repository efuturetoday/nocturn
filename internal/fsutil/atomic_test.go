package fsutil_test

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/efuturetoday/nocturn/internal/fsutil"
)

func TestWriteFileAtomic_WritesAndReplaces(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "state.json")

	for _, want := range []string{"first", "second"} {
		if err := fsutil.WriteFileAtomic(path, []byte(want), 0o600); err != nil {
			t.Fatalf("write %q: %v", want, err)
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != want {
			t.Fatalf("content = %q, want %q", got, want)
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("perm = %04o, want 0600", perm)
	}
	assertNoTemp(t, filepath.Dir(path))
}

func TestWriteFileAtomic_KeepsPerm(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "public.json")
	if err := fsutil.WriteFileAtomic(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o644 {
		t.Errorf("perm = %04o, want 0644", perm)
	}
}

// Concurrent writers each get their own temp file, so every write lands whole: the file ends up
// holding exactly one of the payloads, never a mixture, and no temp file is left behind.
func TestWriteFileAtomic_ConcurrentWritersDoNotCollide(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	payloads := []string{strings.Repeat("a", 1<<16), strings.Repeat("b", 1<<16), strings.Repeat("c", 1<<16)}

	var wg sync.WaitGroup
	for range 20 {
		for _, p := range payloads {
			wg.Go(func() {
				if err := fsutil.WriteFileAtomic(path, []byte(p), 0o600); err != nil {
					t.Errorf("write: %v", err)
				}
			})
		}
	}
	wg.Wait()

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ok := false
	for _, p := range payloads {
		if string(got) == p {
			ok = true
		}
	}
	if !ok {
		t.Fatalf("file holds a mixture or a truncated write (%d bytes)", len(got))
	}
	assertNoTemp(t, dir)
}

func TestWriteFileAtomic_FailureLeavesOldFileAndNoTemp(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Renaming a file over a non-empty directory fails, after the temp file was written.
	blocked := filepath.Join(dir, "blocked")
	if err := os.MkdirAll(filepath.Join(blocked, "child"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := fsutil.WriteFileAtomic(blocked, []byte("new"), 0o600); err == nil {
		t.Fatal("write over a non-empty directory succeeded")
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "old" {
		t.Fatalf("unrelated file changed: %q, %v", got, err)
	}
	assertNoTemp(t, dir)
}

func assertNoTemp(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Errorf("temp file left behind: %s", e.Name())
		}
	}
}

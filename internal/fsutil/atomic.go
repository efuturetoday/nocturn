// Package fsutil holds the file-system helpers more than one package needs. It is a leaf: it
// imports nothing from nocturn.
package fsutil

import (
	"io/fs"
	"os"
	"path/filepath"
)

// WriteFileAtomic replaces path with data so that a reader, a crash or a power cut sees either the
// old file or the new one, never a mixture or an empty file.
//
// The data goes to a temp file beside path first: a unique name, so two writers never share one
// (a fixed "path.tmp" let a second write truncate the first one's temp file under it), created
// with perm before a byte is written, flushed to disk with Sync, and only then renamed over path.
// The rename is atomic within the directory; the Sync is what makes the renamed file hold the
// bytes and not nothing. The directory itself is not synced: after a power cut the old file may
// come back instead of the new one, which is a lost write, not a broken file.
//
// The temp file is named ".<base>.tmp-<random>", a dot-file, so folder scans that skip dot-files
// or select by extension never pick it up. It is removed on every failure.
func WriteFileAtomic(path string, data []byte, perm fs.FileMode) (err error) {
	dir, base := filepath.Split(path)
	if dir == "" {
		dir = "."
	}
	tmp, err := os.CreateTemp(dir, "."+base+".tmp-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if err = tmp.Chmod(perm); err != nil {
		return err
	}
	if _, err = tmp.Write(data); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

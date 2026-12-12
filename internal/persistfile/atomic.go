// Package persistfile writes private service files without depending on
// ownership of an old inode that the service is permitted to replace.
package persistfile

import (
	"io/fs"
	"os"
	"path/filepath"
)

// Replace writes a same-directory temporary file, sets its mode before
// publishing, and renames it over path. It never chmods or truncates the old
// file; the caller needs write access to the directory, not inode ownership.
func Replace(path string, data []byte, mode fs.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".versionlab-tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if err := tmp.Chmod(mode); err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

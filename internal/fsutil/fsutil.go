// Package fsutil holds small filesystem helpers shared across the subsnag
// packages.
package fsutil

import (
	"fmt"
	"os"
	"path/filepath"
)

// WriteFileAtomic writes data to path by first writing a temporary file in the
// same directory and then renaming it into place. The rename is atomic on the
// same filesystem, so an interrupted or failed write never leaves a truncated
// or empty file at path, and a previously good file at path is preserved until
// the new contents are fully written. Renaming also replaces the directory
// entry rather than following a pre-existing symlink at path.
//
// The destination directory must already exist; callers that need it created
// should do so beforehand.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)

	tmp, err := os.CreateTemp(dir, ".subsnag-*.tmp")
	if err != nil {
		return fmt.Errorf("fsutil: create temp file: %w", err)
	}
	tmpName := tmp.Name()

	// Best-effort cleanup: harmless if the rename already consumed the file.
	cleanup := func() { _ = os.Remove(tmpName) }

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()

		return fmt.Errorf("fsutil: write temp file: %w", err)
	}

	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		cleanup()

		return fmt.Errorf("fsutil: chmod temp file: %w", err)
	}

	if err := tmp.Close(); err != nil {
		cleanup()

		return fmt.Errorf("fsutil: close temp file: %w", err)
	}

	if err := os.Rename(tmpName, path); err != nil {
		cleanup()

		return fmt.Errorf("fsutil: rename temp file: %w", err)
	}

	return nil
}

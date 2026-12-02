// Package ghtest helps tests that need a PATH without gh.
package ghtest

import (
	"os"
	"path/filepath"
	"testing"
)

// SystemPath is a folder linking every program in /usr/bin and /bin but gh,
// which Linux package managers install in /usr/bin, for a PATH with no gh.
func SystemPath(t testing.TB) string {
	t.Helper()
	dir := t.TempDir()
	for _, from := range []string{"/usr/bin", "/bin"} {
		entries, _ := os.ReadDir(from)
		for _, e := range entries {
			if e.Name() != "gh" {
				// Symlink fails on a name already linked, so /usr/bin wins, as in PATH.
				os.Symlink(filepath.Join(from, e.Name()), filepath.Join(dir, e.Name()))
			}
		}
	}
	return dir
}

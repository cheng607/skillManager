//go:build !windows

package engine

import (
	"os"
	"path/filepath"
	"syscall"
)

// diskFreeBytes returns free bytes on the filesystem that would contain path.
// path need not exist — the move precheck asks before creating anything — so
// it is resolved to the deepest existing ancestor first.
//
// Bavail (blocks available to an unprivileged process) is the comparable
// number: it is total minus the root reserve, which is the space this app can
// actually use. Linux and macOS put it in the same field, so one implementation
// covers both.
func diskFreeBytes(path string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(existingAncestor(path), &st); err != nil {
		return 0, err
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil
}

// existingAncestor returns p when it exists, otherwise the nearest ancestor
// that does. The filesystem root always exists, so this terminates.
func existingAncestor(p string) string {
	p = filepath.Clean(p)
	for {
		if _, err := os.Stat(p); err == nil {
			return p
		}
		parent := filepath.Dir(p)
		if parent == p {
			return p
		}
		p = parent
	}
}

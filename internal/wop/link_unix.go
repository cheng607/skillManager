//go:build !windows

package wop

import (
	"os"
	"path/filepath"

	"skillm/internal/codes"
)

// LinkKind is the value written into plans and the ledger for a projection
// this platform creates.
func LinkKind() string { return "symlink" }

// IsLink reports whether path is a symlink. os.Lstat is required: os.Stat
// follows the link and would answer for the target instead.
func IsLink(path string) bool {
	fi, err := os.Lstat(path)
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeSymlink != 0
}

// CreateLink creates the projection atomically: a private temporary name
// followed by a rename. os.Symlink cannot replace an existing entry, and a
// half-written link inside a tool's skills folder is worse than a clean
// failure. The target is absolutised first so the projection survives the
// repository moving within its volume.
func CreateLink(linkPath, target string) error {
	if err := os.MkdirAll(filepath.Dir(linkPath), 0o755); err != nil {
		return err
	}
	abs := filepath.FromSlash(target)
	if !filepath.IsAbs(abs) {
		var err error
		if abs, err = filepath.Abs(abs); err != nil {
			return codes.Errorf(codes.LinkFailed, "resolve target %s: %w", target, err)
		}
	}
	tmp := filepath.Join(filepath.Dir(linkPath), "."+filepath.Base(linkPath)+".skillm-tmp")
	_ = removeAny(tmp)
	if err := os.Symlink(abs, tmp); err != nil {
		return codes.Errorf(codes.LinkFailed, "symlink %s -> %s: %w", linkPath, abs, err)
	}
	if !IsLink(tmp) {
		_ = removeAny(tmp)
		return codes.Errorf(codes.LinkFailed, "temporary link %s is not a symlink", tmp)
	}
	if err := os.Rename(tmp, linkPath); err != nil {
		_ = removeAny(tmp)
		return codes.Errorf(codes.LinkFailed, "rename temp link to %s: %w", linkPath, err)
	}
	return nil
}

//go:build windows

package wop

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"skillm/internal/codes"
)

const reparsePoint = 0x400

// LinkKind is the value written into plans and the ledger for a projection
// this platform creates.
func LinkKind() string { return "junction" }

// IsLink reports whether path is a Windows directory junction. A plain
// reparse-point bit is not enough: symlinks are reparse points too, and a
// symlink to a directory must not be mistaken for a junction (its target can
// be a file, and policy forbids symlink-based projections). os.Lstat marks
// symlinks with ModeSymlink but leaves junctions as ordinary directories.
func IsLink(path string) bool {
	fi, err := os.Lstat(path)
	if err != nil {
		return false
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return false
	}
	attrs, ok := fi.Sys().(*syscall.Win32FileAttributeData)
	if !ok {
		return false
	}
	return attrs.FileAttributes&reparsePoint != 0
}

// CreateLink creates a directory junction atomically via a temporary name
// followed by rename. mklink itself is a cmd builtin, so cmd.exe is required.
func CreateLink(linkPath, target string) error {
	if err := os.MkdirAll(filepath.Dir(linkPath), 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(filepath.Dir(linkPath), "."+filepath.Base(linkPath)+".skillm-tmp")
	_ = removeAny(tmp)
	cmd := exec.Command("cmd", "/c", "mklink", "/J", tmp, filepath.FromSlash(target))
	out, err := cmd.CombinedOutput()
	if err != nil {
		return codes.Errorf(codes.LinkFailed, "mklink /J %s -> %s: %v: %s", linkPath, target, err, strings.TrimSpace(string(out)))
	}
	if !IsLink(tmp) {
		_ = removeAny(tmp)
		return codes.Errorf(codes.LinkFailed, "temporary link %s is not a junction", tmp)
	}
	if err = os.Rename(tmp, linkPath); err != nil {
		_ = removeAny(tmp)
		return codes.Errorf(codes.LinkFailed, "rename temp link to %s: %w", linkPath, err)
	}
	return nil
}

//go:build !windows

package util

import (
	"fmt"
	"os"
	"syscall"
)

// DirKey returns a stable identity for an existing directory: device number
// plus inode, the same pair os.SameFile compares. Two paths that reach one
// directory (a symlink, a relative path, a different mount alias) produce the
// same key, and the key needs no knowledge of the path.
//
// The "id:" prefix keeps these keys from colliding with path keys when both
// live in one map. The key is only ever used as an in-process map key, so its
// exact spelling does not have to match the Windows form ("id:vol:index").
func DirKey(p string) (string, bool) {
	fi, err := os.Stat(p)
	if err != nil || !fi.IsDir() {
		return "", false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return "", false
	}
	return fmt.Sprintf("id:%x:%x", st.Dev, st.Ino), true
}

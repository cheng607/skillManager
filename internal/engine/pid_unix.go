//go:build !windows

package engine

import "syscall"

// pidAlive reports whether pid is still a running process. Signal 0 runs the
// existence and permission checks without delivering anything.
//
// EPERM means the process exists but belongs to another user — still alive as
// far as a stale-lock decision is concerned, so it counts as alive; ESRCH is
// the only answer that means "gone".
func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

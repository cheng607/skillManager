//go:build !windows

package main

import (
	"os"
	"syscall"
)

// hardKill removes the process with no chance to clean up, which is the point:
// the gate has to prove the kernel releases the lock on an unclean death, not
// that the process politely unlocks on SIGTERM.
func hardKill(p *os.Process) error {
	if p == nil {
		return nil
	}
	return p.Signal(syscall.SIGKILL)
}

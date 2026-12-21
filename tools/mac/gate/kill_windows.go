//go:build windows

package main

import "os"

// hardKill is TerminateProcess on Windows: no DLL detach, no deferred cleanup,
// which is the equivalent of SIGKILL and the only honest way to ask whether
// LockFileEx is released when the holder dies.
func hardKill(p *os.Process) error {
	if p == nil {
		return nil
	}
	return p.Kill()
}

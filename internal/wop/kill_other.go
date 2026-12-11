//go:build !windows

package wop

import "os"

// killTree falls back to killing the process itself: on Unix a killed parent's
// children get SIGPIPE as soon as they write to the closed pipe, so the tree
// does not survive for long anyway.
func killTree(p *os.Process) error {
	return p.Kill()
}

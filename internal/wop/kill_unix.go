//go:build !windows

package wop

import (
	"os"
	"syscall"
)

// killTree kills git and every helper it spawned, by signalling the whole
// process group. Killing only git is not enough: `git clone` over http runs
// git-remote-https (and curl) in the same tree, and those keep the output pipe
// — and the half-written target directory — open, so Wait would not return.
//
// This only works because GitRun starts git in its own group (Setpgid, see
// procattr_unix.go): a negative pid addresses the group, and the group is
// exactly git plus its children. If the group is already gone the call fails
// with ESRCH and killing the process directly gives the same answer.
func killTree(p *os.Process) error {
	if p == nil {
		return nil
	}
	if err := syscall.Kill(-p.Pid, syscall.SIGKILL); err == nil {
		return nil
	}
	return p.Kill()
}

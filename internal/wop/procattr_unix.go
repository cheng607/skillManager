//go:build !windows

package wop

import (
	"os/exec"
	"syscall"
)

// setGitProcessGroup puts git in a process group of its own. killTree then
// addresses the whole group with one negative-pid signal, which is the unix
// equivalent of `taskkill /T`: git's helpers (git-remote-https, ssh, a
// credential helper) are killed with it instead of keeping the output pipe
// open after the deadline fires.
//
// No foreground process group is involved (the GUI never allocates a tty), so
// all children of one git call share this group and nothing else does.
func setGitProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

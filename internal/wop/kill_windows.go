//go:build windows

package wop

import (
	"os"
	"os/exec"
	"strconv"
	"syscall"
)

// killTree kills git and every helper it spawned. Killing only git is not
// enough: `git clone` over http runs git-remote-https (and curl) as children,
// and those keep the output pipe — and the half-written target directory —
// open. That is why a timed-out clone used to leave a directory nobody could
// delete and a Wait that only returned when WaitDelay expired.
//
// taskkill /T walks the process tree; /F skips any graceful shutdown because a
// stuck helper has nothing useful to flush.
func killTree(p *os.Process) error {
	k := exec.Command("taskkill", "/F", "/T", "/PID", strconv.Itoa(p.Pid))
	k.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := k.Run(); err == nil {
		return nil
	}
	return p.Kill()
}

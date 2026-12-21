//go:build windows

package wop

import "os/exec"

// setGitProcessGroup leaves the child in this process's group on Windows:
// taskkill /T walks the tree by parent pid, so a separate group would only add
// a second mechanism. The hook exists so git.go does not need a platform
// branch, and the no-op keeps Windows behaviour byte-for-byte identical.
func setGitProcessGroup(cmd *exec.Cmd) {}

package wop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Timeouts for every git invocation. Local plumbing only touches the disk, so a
// tight budget is fine; network work gets more room but never an unlimited one.
// Before this, an unreachable host left the window stuck on "执行中" until the
// process was killed by hand.
const (
	GitLocalTimeout  = 20 * time.Second
	GitRemoteTimeout = 60 * time.Second
	GitCloneTimeout  = 2 * time.Minute
)

// ErrGitTimeout marks a call that was killed at its deadline, so callers can
// tell "slow or unreachable network" apart from "git said no".
var ErrGitTimeout = errors.New("git 超时")

// GitRun runs git with a bounded deadline and returns the trimmed output, the
// exit code and an error. Every git call in skillm goes through here, because
// two Windows traps are easiest to fix once:
//
//   - Prompts. An https repo without cached credentials used to make git open a
//     terminal or GCM dialog behind the window, or block the CLI forever.
//     GIT_TERMINAL_PROMPT=0 plus GCM_INTERACTIVE=never turn that into an
//     ordinary E_GIT_SOURCE failure the user can read.
//   - Hung helpers. Cancelling the deadline only kills git itself; an ssh or
//     credential helper still holding the output pipe kept Wait blocked. WaitDelay
//     closes the pipes, so the call is guaranteed to return.
func GitRun(d time.Duration, dir string, args ...string) (string, int, error) {
	if d <= 0 {
		d = GitLocalTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()

	cmd := exec.CommandContext(ctx, "git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = gitEnv()
	// Give the child its own process group (unix) before it starts, so the
	// cancel below can take down helpers too. On Windows this is a no-op —
	// taskkill /T already walks by parent pid.
	setGitProcessGroup(cmd)
	// Kill the whole tree, not just git: a helper that keeps the pipe open would
	// otherwise hold Wait hostage until WaitDelay expires.
	cmd.Cancel = func() error { return killTree(cmd.Process) }
	// Safety net only. With the tree killed the pipes close at once, but if
	// taskkill is unavailable the call still returns instead of hanging.
	cmd.WaitDelay = 2 * time.Second

	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	if ctx.Err() == context.DeadlineExceeded {
		return text, -1, fmt.Errorf("%w（%s 内未完成，已终止）: git %s", ErrGitTimeout, d, strings.Join(args, " "))
	}
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		} else {
			code = -1
		}
		msg := fmt.Sprintf("git %s: %v", strings.Join(args, " "), err)
		if text != "" {
			msg += ": " + text
		}
		return text, code, errors.New(msg)
	}
	return text, 0, nil
}

// gitEnv is the environment for every git call: what the user configured, minus
// the prompt switches that would turn an unattended run into a hang.
func gitEnv() []string {
	src := os.Environ()
	env := make([]string, 0, len(src)+4)
	sshSet := false
	for _, kv := range src {
		switch {
		case hasEnvKey(kv, "GIT_TERMINAL_PROMPT"), hasEnvKey(kv, "GCM_INTERACTIVE"):
			continue
		case hasEnvKey(kv, "GIT_SSH_COMMAND"):
			sshSet = true
		}
		env = append(env, kv)
	}
	env = append(env, "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never")
	// BatchMode stops ssh from asking for a password with nobody to answer; keys
	// and the agent still work. Two guards keep this from breaking working
	// setups: a GIT_SSH_COMMAND the user set (plink, a wrapper) is never
	// overridden, and the default is only injected when `ssh` is actually on
	// PATH — Git for Windows ships ssh in its own usr/bin, off PATH, and
	// pointing GIT_SSH_COMMAND at a bare "ssh" there would turn a working
	// git@ clone into "command not found".
	if !sshSet {
		if _, err := exec.LookPath("ssh"); err == nil {
			env = append(env, "GIT_SSH_COMMAND=ssh -o BatchMode=yes")
		}
	}
	return env
}

// hasEnvKey reports whether kv is "KEY=…", compared case-insensitively the way
// Windows treats environment variable names.
func hasEnvKey(kv, key string) bool {
	return len(kv) > len(key) && kv[len(key)] == '=' && strings.EqualFold(kv[:len(key)], key)
}

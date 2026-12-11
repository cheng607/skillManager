package wop

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"skillm/internal/model"
)

func TestGitCloneRejectsOptionInjection(t *testing.T) {
	cases := []struct {
		op   model.WriteOp
		want string
	}{
		{model.WriteOp{Op: "git.clone", Path: "--upload-pack=evil", Target: "x"}, "invalid repository URL"},
		{model.WriteOp{Op: "git.clone", Path: "https://x/y", Target: "x", Kind: "--upload-pack=evil"}, "invalid ref"},
		{model.WriteOp{Op: "git.clone", Path: "relative/path", Target: "x"}, "absolute path"},
	}
	for _, c := range cases {
		err := gitClone(c.op)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("op %+v: expected %q error, got %v", c.op, c.want, err)
		}
	}
}

// blackhole listens on loopback and never answers. It is the cheapest faithful
// stand-in for "host unreachable": git connects, sends the request, and waits
// for a response that never comes — exactly the state that used to freeze the
// window. No real network and no DNS are involved.
func blackhole(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	var mu sync.Mutex
	var held []net.Conn
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			held = append(held, c) // keep the connection open, answer nothing
			mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range held {
			_ = c.Close()
		}
	})
	return ln.Addr().String()
}

func requireGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
}

// A remote that stalls must produce ErrGitTimeout within the deadline instead
// of blocking the caller forever.
func TestGitRunStopsAtTheDeadline(t *testing.T) {
	requireGit(t)
	addr := blackhole(t)
	target := filepath.Join(t.TempDir(), "clone")

	start := time.Now()
	_, code, err := GitRun(700*time.Millisecond, t.TempDir(),
		"clone", "--depth", "1", "--", "http://"+addr+"/repo.git", target)
	elapsed := time.Since(start)

	if !errors.Is(err, ErrGitTimeout) {
		t.Fatalf("期望 ErrGitTimeout，得到 %v（code=%d）", err, code)
	}
	if !strings.Contains(err.Error(), "700ms") {
		t.Fatalf("错误里应写明实际预算，得到 %v", err)
	}
	// 700ms plus git startup; anything near a minute means the kill did not work.
	if elapsed > 15*time.Second {
		t.Fatalf("需要 %s 才返回，说明超时没有生效", elapsed)
	}
	// The clone target must be deletable right away: a helper still holding it
	// open is what leaves a half-written skill directory nobody can remove.
	if err := removeAny(target); err != nil {
		t.Fatalf("超时后目标目录仍被占用：%v", err)
	}
}

// A local failure is not a timeout: the exit code has to survive so that
// ls-remote can still tell "no such ref" (2) from "cannot reach".
func TestGitRunKeepsExitCodeForPlainFailures(t *testing.T) {
	requireGit(t)
	_, code, err := GitRun(GitLocalTimeout, t.TempDir(), "rev-parse", "HEAD")
	if err == nil {
		t.Fatalf("非仓库里 rev-parse 应当失败")
	}
	if code == 0 || code == -1 {
		t.Fatalf("期望 git 自己的退出码，得到 %d（%v）", code, err)
	}
	if errors.Is(err, ErrGitTimeout) {
		t.Fatalf("普通失败被误判成超时：%v", err)
	}
	if !strings.Contains(err.Error(), "rev-parse") {
		t.Fatalf("错误里应带上执行的 git 子命令，得到 %v", err)
	}
}

// Inherited prompt switches must not win: a shell with GIT_TERMINAL_PROMPT=1
// used to hand the decision back to git, which then waited for input.
func TestGitEnvNeutralisesPromptSwitches(t *testing.T) {
	t.Setenv("GIT_TERMINAL_PROMPT", "1")
	t.Setenv("GCM_INTERACTIVE", "always")

	env := gitEnv()
	seen := map[string]int{}
	for _, kv := range env {
		for _, key := range []string{"GIT_TERMINAL_PROMPT", "GCM_INTERACTIVE"} {
			if hasEnvKey(kv, key) {
				seen[key]++
			}
		}
	}
	for key, want := range map[string]string{
		"GIT_TERMINAL_PROMPT": "GIT_TERMINAL_PROMPT=0",
		"GCM_INTERACTIVE":     "GCM_INTERACTIVE=never",
	} {
		if seen[key] != 1 {
			t.Fatalf("%s 出现 %d 次，期望恰好 1 次（重复项在 Windows 上行为不确定）", key, seen[key])
		}
		found := false
		for _, kv := range env {
			if strings.EqualFold(kv, want) {
				found = true
			}
		}
		if !found {
			t.Fatalf("环境里缺少 %s", want)
		}
	}
}

// ssh prompts have their own switch: without BatchMode an ssh:// clone asks for
// a password that nobody can type. An explicit user setting still wins, because
// overriding it would break working plink/wrapper setups.
func TestGitEnvSSHPolicy(t *testing.T) {
	t.Run("没设置时按 PATH 决定", func(t *testing.T) {
		unsetenv(t, "GIT_SSH_COMMAND")
		_, lookErr := exec.LookPath("ssh")
		env := gitEnv()
		joined := strings.Join(env, "\n")
		got := strings.Contains(joined, "GIT_SSH_COMMAND=ssh -o BatchMode=yes")
		if lookErr == nil && !got {
			t.Fatalf("PATH 里有 ssh，却没补 BatchMode：%v", env)
		}
		// 没有 ssh 时必须什么都不加：Git for Windows 自带的那份不在 PATH 上，
		// 写成裸 "ssh" 会把能用的 git@ 克隆变成 command not found。
		if lookErr != nil && got {
			t.Fatalf("PATH 里没有 ssh，却注入了 GIT_SSH_COMMAND：%v", env)
		}
	})

	t.Run("用户设置优先", func(t *testing.T) {
		t.Setenv("GIT_SSH_COMMAND", "plink.exe -batch")
		env := gitEnv()
		n := 0
		for _, kv := range env {
			if hasEnvKey(kv, "GIT_SSH_COMMAND") {
				n++
				if kv != "GIT_SSH_COMMAND=plink.exe -batch" {
					t.Fatalf("用户值被改写成 %q", kv)
				}
			}
		}
		if n != 1 {
			t.Fatalf("GIT_SSH_COMMAND 出现 %d 次", n)
		}
	})
}

// unsetenv clears key for the test and restores it afterwards; t.Setenv can only
// set a value, and "unset" is the case under test here.
func unsetenv(t *testing.T, key string) {
	t.Helper()
	old, had := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if had {
			_ = os.Setenv(key, old)
		} else {
			_ = os.Unsetenv(key)
		}
	})
}

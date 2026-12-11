package engine

import (
	"errors"
	"net"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

// blackhole accepts connections and never answers: git connects, asks, and
// waits forever. It reproduces "host unreachable" without touching the network.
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
			held = append(held, c)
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

// A stalled remote must fail the plan as E_GIT_SOURCE with a network hint.
// Before the deadline existed, planning hung until the user killed the window;
// the generic "无法访问仓库" branch would also have blamed the URL.
func TestSkillGitPlanReportsTimeout(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	e, _ := testEngine(t)
	url := "http://" + blackhole(t) + "/repo.git"

	start := time.Now()
	err := e.checkGitSourceWithin(700*time.Millisecond, url, "")
	if elapsed := time.Since(start); elapsed > 15*time.Second {
		t.Fatalf("计划阶段等了 %s，说明超时没有生效", elapsed)
	}
	if got := errCode(err); got != "E_GIT_SOURCE" {
		t.Fatalf("错误码 %q，期望 E_GIT_SOURCE（%v）", got, err)
	}
	var be *BizError
	if !errors.As(err, &be) {
		t.Fatalf("期望带 hint 的 BizError，得到 %T", err)
	}
	if !strings.Contains(be.Msg, "超时") || !strings.Contains(be.Msg, url) {
		t.Fatalf("消息没有说清是超时：%q", be.Msg)
	}
	if be.Hint == "" || !strings.Contains(be.Hint, "网络") {
		t.Fatalf("hint 应指向网络而不是 URL 或 ref：%q", be.Hint)
	}
}

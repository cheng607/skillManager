package util

import (
	"path/filepath"
	"runtime"
	"testing"
)

// The state root is the only path defined per platform, and a wrong answer is
// not cosmetic: the ledger lives there, so a Mac reading the Windows path (or
// silently falling back to the working directory) starts with an empty ledger
// and treats every existing link as foreign.

func TestLocalDirHonorsLocalAppData(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	got, err := LocalDir()
	if err != nil {
		t.Fatalf("LocalDir 在设置了 LOCALAPPDATA 时不应失败：%v", err)
	}
	if want := filepath.Join(root, "skillm"); got != want {
		t.Fatalf("LocalDir = %q，want %q", got, want)
	}
}

func TestLocalDirDefaultBase(t *testing.T) {
	home := t.TempDir()
	t.Setenv("LOCALAPPDATA", "")
	var want string
	switch runtime.GOOS {
	case "windows":
		t.Setenv("USERPROFILE", home)
		want = filepath.Join(home, "AppData", "Local", "skillm")
	case "darwin":
		t.Setenv("HOME", home)
		want = filepath.Join(home, "Library", "Application Support", "skillm")
	default:
		t.Skip("Linux 不是目标平台，XDG 目录不在本测试的约定内")
	}
	got, err := LocalDir()
	if err != nil {
		t.Fatalf("LocalDir 在只有默认基目录时不应失败：%v", err)
	}
	if got != want {
		t.Fatalf("LocalDir = %q，want %q", got, want)
	}
}

func TestLocalDirRefusesToGuess(t *testing.T) {
	t.Setenv("LOCALAPPDATA", "")
	t.Setenv("USERPROFILE", "")
	t.Setenv("HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	if got, err := LocalDir(); err == nil {
		t.Fatalf("没有任何基目录时必须报错，实际返回 %q", got)
	}
}

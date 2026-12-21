package util

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// makeJunction creates a directory link at link pointing at target. Junction
// creation needs no elevation on Windows, which is exactly the case these tests
// exist for: ~/.pi and ~/.workbuddy are junctions on this machine.
func makeJunction(t *testing.T, link, target string) {
	t.Helper()
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatalf("mkdir target: %v", err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(target, link); err != nil {
			t.Skipf("symlink unsupported: %v", err)
		}
		return
	}
	out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput()
	if err != nil {
		t.Skipf("mklink /J failed: %v (%s)", err, out)
	}
	t.Cleanup(func() {
		// Remove the link itself; never recurse into the target.
		os.Remove(link)
	})
}

func TestRealPathMissingTail(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "no-such-dir", "deeper")
	got, exact := RealPath(missing)
	if exact {
		t.Fatalf("exact = true for a missing path (%q)", got)
	}
	if Norm(got) != Norm(missing) {
		t.Fatalf("RealPath = %q, want %q", got, missing)
	}
}

func TestSameDir(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real")
	link := filepath.Join(dir, "home", ".tool")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	makeJunction(t, link, target)
	if err := os.MkdirAll(filepath.Join(target, "skills"), 0o755); err != nil {
		t.Fatal(err)
	}

	if !SameDir(link, target) {
		t.Error("junction and its target must be the same directory")
	}
	if !SameDir(filepath.Join(link, "skills"), filepath.Join(target, "skills")) {
		t.Error("children reached through a junction must match the target children")
	}
	if SameDir(target, filepath.Join(dir, "other")) {
		t.Error("different directories must not match")
	}
	if SameDir("", target) {
		t.Error("empty path must not match")
	}
}

func TestDirKeyIdentifiesSameDirectory(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real")
	link := filepath.Join(dir, "home", ".tool")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	makeJunction(t, link, target)

	ka, okA := DirKey(link)
	kb, okB := DirKey(target)
	if !okA || !okB {
		t.Skip("file identity unavailable on this platform")
	}
	if ka != kb {
		t.Fatalf("DirKey(link) = %q, DirKey(target) = %q", ka, kb)
	}
	if _, ok := DirKey(filepath.Join(dir, "missing")); ok {
		t.Error("DirKey must fail for a missing directory")
	}
}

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

func TestRealPathThroughJunction(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real", "skills")
	link := filepath.Join(dir, "home", ".tool")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	makeJunction(t, link, filepath.Join(dir, "real"))
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}

	got, exact := RealPath(filepath.Join(link, "skills"))
	if !exact {
		t.Fatalf("exact = false for an existing path: got %q want %q", got, target)
	}
	if want := Norm(target); Norm(got) != want {
		t.Fatalf("RealPath = %q, want %q", got, want)
	}
	if !IsDirFollow(link) {
		t.Fatalf("IsDirFollow(%q) = false; a junction must count as a directory", link)
	}
	// DirEntry.IsDir() is false for a junction on Windows — the reason the scan
	// needs a stat instead of trusting the entry.
	entries, err := os.ReadDir(filepath.Dir(link))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() {
			t.Errorf("entry %q reported IsDir=true; this test assumes junction IsDir()==false", e.Name())
		}
	}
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

func TestRealPathDanglingJunction(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "gone")
	link := filepath.Join(dir, "home", ".dangling")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	makeJunction(t, link, target)
	if err := os.RemoveAll(target); err != nil {
		t.Fatal(err)
	}

	got, exact := RealPath(link)
	if exact {
		t.Fatalf("exact = true for a dangling junction (%q)", got)
	}
	// The resolved prefix is still reported, so the caller can show where the
	// link pointed instead of the link's own path.
	if Norm(got) != Norm(target) {
		t.Fatalf("RealPath = %q, want the target %q", got, target)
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

//go:build !windows

package util

import (
	"os"
	"path/filepath"
	"testing"
)

// On macOS a projection is a directory symlink. resolvePrefix uses
// EvalSymlinks, which folds /var into /private/var and reports exact=false
// when the tail is missing. These assertions describe that contract; the
// junction-specific behaviour lives in path_windows_test.go.
func TestRealPathThroughSymlink(t *testing.T) {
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

	want, err := filepath.EvalSymlinks(target)
	if err != nil {
		t.Fatal(err)
	}
	got, exact := RealPath(filepath.Join(link, "skills"))
	if !exact {
		t.Fatalf("exact = false for an existing path: got %q want %q", got, want)
	}
	if Norm(got) != Norm(want) {
		t.Fatalf("RealPath = %q, want %q", got, want)
	}
	if !IsDirFollow(link) {
		t.Fatalf("IsDirFollow(%q) = false; a symlink to a directory must count as a directory", link)
	}
	entries, err := os.ReadDir(filepath.Dir(link))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() {
			t.Errorf("entry %q reported IsDir=true; this test assumes symlink IsDir()==false", e.Name())
		}
	}
}

func TestRealPathDanglingSymlink(t *testing.T) {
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
		t.Fatalf("exact = true for a dangling symlink (%q)", got)
	}
	// EvalSymlinks fails on a dangling link, so RealPath falls back to the
	// cleaned input. wop.ReadTarget (os.Readlink) is the way to see the target.
	if Norm(got) != Norm(link) {
		t.Fatalf("RealPath = %q, want the input %q", got, link)
	}
	readTarget, err := os.Readlink(link)
	if err != nil {
		t.Fatalf("Readlink: %v", err)
	}
	if Norm(readTarget) != Norm(target) {
		t.Fatalf("Readlink = %q, want %q", readTarget, target)
	}
}

//go:build windows

package util

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func shortPath(p string) string {
	long, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		return ""
	}
	buf := make([]uint16, 512)
	n, err := syscall.GetShortPathName(long, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 || int(n) > len(buf) {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

// A path carrying an 8.3 short name (…\ADMINI~1\…) makes filepath.EvalSymlinks
// report "already resolved" for a junction it never followed. RealPath must
// still land on the target, which is why it walks components itself.
func TestRealPathThroughShortName(t *testing.T) {
	dir := t.TempDir()
	short := shortPath(dir)
	if short == "" || strings.EqualFold(short, dir) {
		t.Skip("this volume has no 8.3 alias for the temp dir")
	}
	link := filepath.Join(dir, "home", ".tool")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	makeJunction(t, link, filepath.Join(dir, "real"))
	if err := os.MkdirAll(filepath.Join(dir, "real", "skills"), 0o755); err != nil {
		t.Fatal(err)
	}

	viaShort := filepath.Join(short, "home", ".tool", "skills")
	want := filepath.Join(dir, "real", "skills")
	got, exact := RealPath(viaShort)
	if !exact {
		t.Fatalf("RealPath(%q) reported exact = false", viaShort)
	}
	if !SameDir(got, want) {
		t.Fatalf("RealPath = %q, want %q", got, want)
	}
	if !SameDir(viaShort, want) {
		t.Error("short and long forms must resolve to the same directory")
	}
}

// A junction is a Windows reparse point: EvalSymlinks cannot resolve it, so
// RealPath walks components itself and reports the target even when it is gone.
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

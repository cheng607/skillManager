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

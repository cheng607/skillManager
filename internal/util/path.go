package util

import (
	"os"
	"path/filepath"
)

// Path identity helpers. Four separate questions, four separate answers:
// whether something is a directory (os.Stat), where a directory really lives
// for display (RealPath), which single spelling every alias of a directory
// shares (Canonical), and whether two paths are the same directory (SameDir).
// Mixing them up is what makes junction points on Windows look broken.

// Canonical returns the one spelling that every alias of a directory shares:
// 8.3 short names expanded, junctions and symlinks followed, subst drives
// resolved to the volume they live on. Use it as an identity key. It is not a
// display string — RealPath is — because the expansion can look nothing like
// what the user typed.
//
// ok is false when part of the path does not exist, which happens to every
// ledger entry whose folder was deleted. The returned value is then canonical
// only down to the deepest existing ancestor, with the missing tail kept
// verbatim: alias forms live in the prefix, so this is still better than the
// input, but callers must not treat it as a key.
func Canonical(p string) (string, bool) {
	if p == "" {
		return "", false
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.ToSlash(p), false
	}
	abs = filepath.Clean(abs)
	tail := ""
	for cur := abs; ; {
		if real, ok := canonicalStep(cur); ok {
			return filepath.ToSlash(filepath.Join(real, tail)), tail == ""
		}
		parent := filepath.Dir(cur)
		if parent == cur { // reached a drive root that would not open
			return filepath.ToSlash(abs), false
		}
		tail = filepath.Join(filepath.Base(cur), tail)
		cur = parent
	}
}

// RealPath resolves p to the physical path it refers to. exact is false when
// some component could not be resolved — a missing tail, a junction whose
// target is gone, or a path past MAX_PATH. The returned value is then a best
// guess and must only be displayed, never used as an identity key.
func RealPath(p string) (string, bool) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return p, false
	}
	return resolvePrefix(abs)
}

// SameDir reports whether a and b denote the same physical directory. A string
// comparison is the fast path; os.SameFile (volume serial + file index on
// Windows) settles junctions, 8.3 names, subst drives and hard links.
func SameDir(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if Norm(a) == Norm(b) {
		return true
	}
	ra, oka := RealPath(a)
	rb, okb := RealPath(b)
	if oka && okb && Norm(ra) == Norm(rb) {
		return true
	}
	fa, ea := os.Stat(a)
	fb, eb := os.Stat(b)
	if ea != nil || eb != nil {
		return false
	}
	return os.SameFile(fa, fb)
}

// RealDir is RealPath for display: always returns something usable, and
// quietly falls back to the cleaned absolute path when resolution fails.
func RealDir(p string) string {
	r, _ := RealPath(p)
	return r
}

// IsDirFollow reports whether p behaves like a directory. DirEntry.IsDir() is
// false for a Windows junction, so an entry must be stat'ed when it carries a
// reparse bit — that is exactly how ~/.pi and ~/.workbuddy are set up.
func IsDirFollow(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

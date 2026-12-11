package util

import (
	"os"
	"path/filepath"
	"strings"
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

// resolvePrefix walks one component at a time, following reparse points. It
// deliberately does not use filepath.EvalSymlinks: on Windows that returns the
// input unchanged (nil error) for a path containing an 8.3 short name such as
// …\ADMINI~1\…, so a junction there is reported as "already resolved" while it
// is not — and for the same reason it fails outright on a junction whose target
// is missing. os.Lstat + os.Readlink keep working in both cases.
func resolvePrefix(abs string) (string, bool) {
	vol := filepath.VolumeName(abs)
	cur := vol + string(filepath.Separator)
	parts := strings.Split(strings.TrimPrefix(abs, cur), string(filepath.Separator))
	exact := true
	for i, part := range parts {
		if part == "" {
			continue
		}
		cur = filepath.Join(cur, part)
		next, ok := resolveStep(cur)
		cur = next
		if !ok {
			exact = false
			if i+1 < len(parts) {
				cur = filepath.Clean(filepath.Join(append([]string{cur}, parts[i+1:]...)...))
			}
			break
		}
	}
	return filepath.ToSlash(filepath.Clean(cur)), exact
}

// resolveStep follows reparse points until it reaches a plain component. ok is
// false when the component does not exist — including a junction whose target
// has been deleted, where the returned path is the (now missing) target.
func resolveStep(cur string) (string, bool) {
	for hop := 0; hop < 8; hop++ {
		fi, err := os.Lstat(cur)
		if err != nil {
			return cur, false
		}
		// A junction reached through an 8.3 short name reports ModeIrregular
		// instead of ModeSymlink, so both bits have to be tried.
		if fi.Mode()&(os.ModeSymlink|os.ModeIrregular) == 0 {
			return cur, true
		}
		t, err := os.Readlink(cur)
		if err != nil {
			// A reparse point os.Readlink refuses (or a plain directory that
			// happens to carry the bit): treat it as final rather than missing.
			return cur, true
		}
		if !filepath.IsAbs(t) {
			t = filepath.Join(filepath.Dir(cur), t)
		}
		cur = filepath.Clean(t)
	}
	return cur, true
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

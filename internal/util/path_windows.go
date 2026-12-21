//go:build windows

package util

import (
	"os"
	"path/filepath"
	"strings"
)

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

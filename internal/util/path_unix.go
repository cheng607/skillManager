//go:build !windows

package util

import "path/filepath"

// resolvePrefix resolves every component in one call. POSIX has none of the
// Windows aliasing that forced the component-by-component walk: no 8.3 short
// names, no subst drives and no junction-versus-symlink distinction, so
// EvalSymlinks is the whole job. It also follows the one macOS alias that
// matters, /tmp -> /private/tmp, and reports an error instead of a half answer
// when a component is missing — the caller keeps the best guess then.
func resolvePrefix(abs string) (string, bool) {
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return filepath.ToSlash(filepath.Clean(abs)), false
	}
	return filepath.ToSlash(filepath.Clean(real)), true
}

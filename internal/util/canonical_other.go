//go:build !windows

package util

import "path/filepath"

// canonicalStep resolves symlinks for one existing path. There are no 8.3 short
// names or subst drives to worry about here, so EvalSymlinks is the whole job.
func canonicalStep(cur string) (string, bool) {
	real, err := filepath.EvalSymlinks(cur)
	if err != nil {
		return "", false
	}
	return real, true
}

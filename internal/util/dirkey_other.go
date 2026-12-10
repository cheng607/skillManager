//go:build !windows

package util

// DirKey has no portable equivalent; callers fall back to RealPath keys.
func DirKey(string) (string, bool) { return "", false }

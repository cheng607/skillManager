//go:build !windows

package util

import (
	"fmt"
	"os"
	"path/filepath"
)

// LocalDir is ~/Library/Application Support/skillm on macOS — exactly what
// os.UserConfigDir resolves to. Apple treats that directory as the per-user
// home for application data, so a signed, sandboxed build writes there without
// asking; ~/Library/Logs is the optional split we deliberately do not take.
//
// Linux is not a target platform; it keeps working through the same call
// ($XDG_CONFIG_HOME or ~/.config), which is close enough that a developer
// build needs no special case.
//
// LOCALAPPDATA is honored first as the test hook, not as a user-facing knob:
// the suite isolates machine state by pointing it at t.TempDir() on every
// platform (that is what the Windows build means by state root). Without this
// branch `go test` on a Mac would write into the developer's real
// Application Support, which is the one thing test isolation must never do.
func LocalDir() (string, error) {
	if v := os.Getenv("LOCALAPPDATA"); v != "" {
		return filepath.Join(v, "skillm"), nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("cannot locate Application Support: %w", err)
	}
	return filepath.Join(base, "skillm"), nil
}

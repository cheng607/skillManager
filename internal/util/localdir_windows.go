//go:build windows

package util

import (
	"fmt"
	"os"
	"path/filepath"
)

// LocalDir is %LOCALAPPDATA%\skillm, the machine-level state root. It is not
// per-user-profile data because it holds the link ledger, which is machine
// scoped; the ledger path must not change for existing installs.
func LocalDir() (string, error) {
	if v := os.Getenv("LOCALAPPDATA"); v != "" {
		return filepath.Join(v, "skillm"), nil
	}
	if v := os.Getenv("USERPROFILE"); v != "" {
		return filepath.Join(v, "AppData", "Local", "skillm"), nil
	}
	return "", fmt.Errorf("cannot locate LOCALAPPDATA")
}

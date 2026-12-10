//go:build !windows

package store

import (
	"errors"
	"os"
	"path/filepath"
)

// errOSLocked means another process already holds the global write lock.
var errOSLocked = errors.New("global write lock is held")

// osLock is the non-Windows fallback. The shipped product is Windows-only
// (junction projection), but keeping this buildable makes unit tests portable.
type osLock struct {
	f    *os.File
	path string
}

func acquireOSLock(path string) (*osLock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o644)
	if err != nil {
		if os.IsExist(err) {
			return nil, errOSLocked
		}
		return nil, err
	}
	return &osLock{f: f, path: path}, nil
}

func (l *osLock) release() error {
	err := l.f.Close()
	if err == nil {
		err = os.Remove(l.path)
	}
	return err
}

func lockHeld(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func clearOSLock(path string) error {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

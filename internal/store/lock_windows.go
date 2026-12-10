//go:build windows

package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// errOSLocked means another process already holds the global write lock.
var errOSLocked = errors.New("global write lock is held")

// osLock owns a kernel-level lock on the lock file. Windows releases it
// automatically when the process exits, so a killed writer cannot leave a
// stale lock that blocks every later command.
type osLock struct {
	f *os.File
}

func acquireOSLock(path string) (*osLock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	var ol windows.Overlapped
	err = windows.LockFileEx(
		windows.Handle(f.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY,
		0, 1, 0, &ol,
	)
	if err != nil {
		f.Close()
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, errOSLocked
		}
		return nil, fmt.Errorf("LockFileEx: %w", err)
	}
	return &osLock{f: f}, nil
}

func (l *osLock) release() error {
	defer l.f.Close()
	var ol windows.Overlapped
	err := windows.UnlockFileEx(windows.Handle(l.f.Fd()), 0, 1, 0, &ol)
	if err != nil && !errors.Is(err, windows.ERROR_NOT_LOCKED) {
		return fmt.Errorf("UnlockFileEx: %w", err)
	}
	return nil
}

// lockHeld reports whether some process currently holds the lock. It never
// leaves the lock held and does not modify the lock file.
func lockHeld(path string) bool {
	if _, err := os.Stat(path); err != nil {
		return false
	}
	l, err := acquireOSLock(path)
	if err != nil {
		return errors.Is(err, errOSLocked)
	}
	_ = l.release()
	return false
}

// clearOSLock is used only after confirming nobody holds the lock.
func clearOSLock(path string) error {
	l, err := acquireOSLock(path)
	if err != nil {
		return err
	}
	return l.release()
}

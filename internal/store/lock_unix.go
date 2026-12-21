//go:build !windows

package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// errOSLocked means another process already holds the global write lock.
var errOSLocked = errors.New("global write lock is held")

// osLock owns a kernel-level flock on the lock file. Closing the descriptor —
// including the close the kernel does when the process dies — releases it, so
// a killed writer cannot leave a stale lock that blocks every later command.
// That is the same guarantee LockFileEx gives on Windows, which is why this
// replaced the old O_EXCL file: that one leaked a lock on every crash and the
// comment on it said it only existed to keep unit tests portable.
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
	// LOCK_NB: a second writer must fail at once with E_LOCKED, not block the
	// window until the first one exits.
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, errOSLocked
		}
		return nil, fmt.Errorf("flock: %w", err)
	}
	return &osLock{f: f}, nil
}

func (l *osLock) release() error {
	defer l.f.Close()
	if err := syscall.Flock(int(l.f.Fd()), syscall.LOCK_UN); err != nil && !errors.Is(err, syscall.EBADF) {
		return fmt.Errorf("flock unlock: %w", err)
	}
	return nil
}

// lockHeld reports whether some process currently holds the lock. It never
// leaves the lock held: acquiring it is the only honest way to ask, because
// the lock file itself stays on disk by design (deleting it would let a second
// process lock a different inode).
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

// clearOSLock is used only after confirming nobody holds the lock. The lock
// file is left in place on purpose, exactly like the Windows branch.
func clearOSLock(path string) error {
	l, err := acquireOSLock(path)
	if err != nil {
		return err
	}
	return l.release()
}

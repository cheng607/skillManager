//go:build !windows

package util

import "os"

// syncDir fsyncs the directory so the rename above survives a power cut.
//
// POSIX requires this: fsync on the file only makes the content durable, while
// the directory entry created by rename lives in the directory's own inode.
// The project ships Windows-only, but the helper stays correct where it can be
// so a Linux/macOS build (tests, tooling) does not silently lose the guarantee.
func syncDir(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

//go:build windows

package util

import (
	"fmt"
	"syscall"
)

// DirKey returns a stable identity for an existing directory: volume serial
// number plus file index, the same pair os.SameFile compares. Two paths that
// reach one directory (junction, 8.3 short name, subst drive, mapped network
// drive) produce the same key, and the key needs no knowledge of the path.
//
// The "id:" prefix keeps these keys from colliding with path keys when both
// live in one map.
func DirKey(p string) (string, bool) {
	ptr, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		return "", false
	}
	// FILE_FLAG_BACKUP_SEMANTICS is required to open a directory handle.
	h, err := syscall.CreateFile(ptr, 0,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
		nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return "", false
	}
	defer syscall.CloseHandle(h)

	var info syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(h, &info); err != nil {
		return "", false
	}
	index := uint64(info.FileIndexHigh)<<32 | uint64(info.FileIndexLow)
	return fmt.Sprintf("id:%x:%016x", info.VolumeSerialNumber, index), true
}

//go:build windows

package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

// diskFreeBytes returns free bytes on the volume that would contain path.
// path need not exist; its volume root is enough.
func diskFreeBytes(path string) (uint64, error) {
	root := filepath.VolumeName(filepath.Clean(path))
	if root == "" {
		return 0, fmt.Errorf("cannot determine volume of %s", path)
	}
	if !strings.HasSuffix(root, string(os.PathSeparator)) {
		root += string(os.PathSeparator)
	}
	p, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		return 0, err
	}
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GetDiskFreeSpaceExW")
	var free, total, totalFree uint64
	r, _, e := proc.Call(uintptr(unsafe.Pointer(p)),
		uintptr(unsafe.Pointer(&free)),
		uintptr(unsafe.Pointer(&total)),
		uintptr(unsafe.Pointer(&totalFree)))
	if r == 0 {
		return 0, e
	}
	return free, nil
}

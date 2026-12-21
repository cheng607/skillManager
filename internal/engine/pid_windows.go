//go:build windows

package engine

import "syscall"

// pidAlive uses a query-only OpenProcess handle; it never signals the process.
func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	k32 := syscall.NewLazyDLL("kernel32.dll")
	open := k32.NewProc("OpenProcess")
	h, _, _ := open.Call(uintptr(0x1000), 0, uintptr(pid)) // PROCESS_QUERY_LIMITED_INFORMATION
	if h == 0 {
		return false
	}
	closeP := k32.NewProc("CloseHandle")
	closeP.Call(h)
	return true
}

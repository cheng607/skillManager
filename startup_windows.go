//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

var (
	user32       = syscall.NewLazyDLL("user32.dll")
	procMessageB = user32.NewProc("MessageBoxW")
)

// fatal reports a startup failure to someone who double-clicked the exe.
// The binary is linked with -H windowsgui, so there is no console to print to:
// drop a log beside the exe and raise a message box instead.
func fatal(title string, err error) {
	msg := err.Error()
	if exe, e := os.Executable(); e == nil {
		log := filepath.Join(filepath.Dir(exe), "skillm-desktop.log")
		if werr := os.WriteFile(log, []byte(title+"\n"+msg+"\n"), 0o644); werr == nil {
			msg += "\n\n详情已写入 " + log
		}
	}
	fmt.Fprintln(os.Stderr, title, msg)
	messageBox(title, msg)
	os.Exit(1)
}

func messageBox(title, text string) {
	t, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return
	}
	b, err := syscall.UTF16PtrFromString(text)
	if err != nil {
		return
	}
	const mbIconError = 0x00000010
	_, _, _ = procMessageB.Call(0,
		uintptr(unsafe.Pointer(b)), uintptr(unsafe.Pointer(t)), mbIconError)
}

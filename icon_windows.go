//go:build windows

package main

import (
	"log"
	"os"
	"syscall"
	"time"
	"unsafe"
)

// 为什么需要这个文件：
//
// Wails v2 的窗口类在 winc.RegisterClass 里写死 wc.Icon / wc.IconSm = IDI_APPLICATION
// （32512，系统默认的"窗口"占位图标：白框里一块蓝）。窗口创建后再做一次
// SetIcon(0, ico)，而那个 ico 来自 LoadIcon(instance, MAKEINTRESOURCE(winc.AppIconID))，
// 生产构建下 AppIconID = 3。
//
// 我们的图标组是 go-winres 按默认规则编的 **ID 1**，LoadIcon(3) 取不到 → 返回 error →
// Wails 静默跳过、不设图标 → 窗口停在类图标 IDI_APPLICATION。所以无论怎么重出
// appicon.ico / syso，任务栏、标题栏、Alt-Tab 永远是那个占位图。
//
// 修法：等 wailsWindow 出现后自己接管——
//  1. WM_SETICON 设 ICON_BIG / ICON_SMALL；
//  2. SetClassLongPtr 改类图标，让之后新建的同 className 窗口（含对话框）也用上。
// 按类名找窗口，不要用"第一个可见窗口"：WebView2 会另开 Chrome_WidgetWin 顶层窗口，
// 按顺序取会拿错句柄。

var (
	modUser32  = syscall.NewLazyDLL("user32.dll")
	modShell32 = syscall.NewLazyDLL("shell32.dll")

	procEnumWindows              = modUser32.NewProc("EnumWindows")
	procGetWindowThreadProcessID = modUser32.NewProc("GetWindowThreadProcessId")
	procGetClassNameW            = modUser32.NewProc("GetClassNameW")
	procSendMessageW             = modUser32.NewProc("SendMessageW")
	procSetClassLongPtrW         = modUser32.NewProc("SetClassLongPtrW")
	procExtractIconExW           = modShell32.NewProc("ExtractIconExW")
)

const (
	wmSetIcon = 0x0080
	wmGetIcon = 0x007F
	iconSmall = 0
	iconBig   = 1

	// Wails 的默认窗口类名（options.Windows.WindowClassName 未指定时）
	wailsWindowClass = "wailsWindow"
)

// 负数类索引必须经变量转 uintptr：常量转换会被 Go 判为 overflows uintptr。
var (
	gclpHiconIdx   int32 = -14 // GCLP_HICON
	gclpHiconSmIdx int32 = -34 // GCLP_HICONSM
)

func debugf(format string, a ...any) {
	if os.Getenv("SKILLM_DESKTOP_DEBUG") == "1" {
		log.Printf(format, a...)
	}
}

// installWindowIcon 异步接管窗口图标，不阻塞 wails.Run。
// 持续重试约 15 秒：窗口可能在 OnStartup 之后才就绪，也可能因 DPI 变化被重建。
func installWindowIcon() {
	go func() {
		big, small := extractAppIcons()
		if big == 0 && small == 0 {
			debugf("icon: exe 里取不到图标组")
			return
		}
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			if hwnd := findWailsWindow(); hwnd != 0 {
				if applyIcon(hwnd, big, small) {
					debugf("icon: 已接管 hwnd=%#x big=%#x small=%#x", hwnd, big, small)
					return
				}
			}
			time.Sleep(120 * time.Millisecond)
		}
		debugf("icon: 15s 内没能接管窗口图标")
	}()
}

// applyIcon 给窗口设大小图标并改类图标；用 WM_GETICON 回读确认生效。
func applyIcon(hwnd, big, small uintptr) bool {
	if small == 0 {
		small = big
	}
	procSendMessageW.Call(hwnd, wmSetIcon, iconBig, big)
	procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, small)
	procSetClassLongPtrW.Call(hwnd, uintptr(gclpHiconIdx), big)
	procSetClassLongPtrW.Call(hwnd, uintptr(gclpHiconSmIdx), small)
	got, _, _ := procSendMessageW.Call(hwnd, wmGetIcon, iconSmall, 0)
	return got != 0
}

// findWailsWindow 按类名 + 本进程 pid 找主窗口。
func findWailsWindow() uintptr {
	pid := uint32(os.Getpid())
	var found uintptr
	cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		var wpid uint32
		procGetWindowThreadProcessID.Call(hwnd, uintptr(unsafe.Pointer(&wpid)))
		if wpid != pid {
			return 1
		}
		var cls [128]uint16
		procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&cls[0])), 128)
		if !equalFold(utf16ToString(cls[:]), wailsWindowClass) {
			return 1
		}
		found = hwnd
		return 0
	})
	procEnumWindows.Call(cb, 0)
	return found
}

func utf16ToString(s []uint16) string {
	for i, v := range s {
		if v == 0 {
			return string(syscall.UTF16ToString(s[:i]))
		}
	}
	return string(syscall.UTF16ToString(s))
}

// equalFold 只用于 ASCII 类名比较，避免为此引入 strings 的大小写规则。
func equalFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if 'A' <= ca && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if 'A' <= cb && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}

// extractAppIcons 从自身 exe 的图标组取大（32）/小（16）两个 HICON。
func extractAppIcons() (big, small uintptr) {
	exe, err := os.Executable()
	if err != nil {
		return 0, 0
	}
	p, err := syscall.UTF16PtrFromString(exe)
	if err != nil {
		return 0, 0
	}
	procExtractIconExW.Call(uintptr(unsafe.Pointer(p)), 0,
		uintptr(unsafe.Pointer(&big)), uintptr(unsafe.Pointer(&small)), 1)
	return big, small
}

//go:build windows

// winicon 读取**运行中窗口**的图标并导出 PNG——即任务栏/标题栏实际显示的那张。
//
// 为什么需要它：exe 里的 RT_GROUP_ICON 和窗口图标是两回事（Wails 把窗口类图标
// 写死成 IDI_APPLICATION）。只看 ico 文件无法判断任务栏会显示什么，必须问窗口本身：
// WM_GETICON 取不到时再退到类图标 GCLP_HICON / GCLP_HICONSM。
//
// 用法：go run ./tools/winicon <pid> <outdir>
package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"unsafe"
)

var (
	modUser32 = syscall.NewLazyDLL("user32.dll")
	modGdi32  = syscall.NewLazyDLL("gdi32.dll")

	procEnumWindows              = modUser32.NewProc("EnumWindows")
	procGetWindowThreadProcessID = modUser32.NewProc("GetWindowThreadProcessId")
	procIsWindowVisible          = modUser32.NewProc("IsWindowVisible")
	procGetWindowTextLengthW     = modUser32.NewProc("GetWindowTextLengthW")
	procSendMessageW             = modUser32.NewProc("SendMessageW")
	procGetClassLongPtrW         = modUser32.NewProc("GetClassLongPtrW")
	procGetClassNameW            = modUser32.NewProc("GetClassNameW")
	procGetWindowTextW           = modUser32.NewProc("GetWindowTextW")
	procDrawIconEx               = modUser32.NewProc("DrawIconEx")
	procCreateCompatibleDC       = modGdi32.NewProc("CreateCompatibleDC")
	procCreateDIBSection         = modGdi32.NewProc("CreateDIBSection")
	procSelectObject             = modGdi32.NewProc("SelectObject")
	procDeleteDC                 = modGdi32.NewProc("DeleteDC")
	procDeleteObject             = modGdi32.NewProc("DeleteObject")
)

// 负数索引不能写成常量到 uintptr 的转换（Go 会报 constant overflows uintptr）
var (
	idxBig int32 = -14
	idxSm  int32 = -34
)

const (
	wmGetIcon    = 0x007F
	iconSmall    = 0
	iconBig      = 1
	gclpHicon    = -14
	gclpHiconSm  = -34
	diNormal     = 3
	dibRGBColors = 0
)

func main() {
	if len(os.Args) == 3 && os.Args[1] == "list" {
		pid, err := strconv.Atoi(os.Args[2])
		if err != nil {
			os.Exit(2)
		}
		list(uint32(pid))
		return
	}
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "用法: winicon <pid> <outdir> | winicon list <pid>")
		os.Exit(2)
	}
	pid, err := strconv.Atoi(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "pid 非法")
		os.Exit(2)
	}
	dir := os.Args[2]

	hwnd := findWindow(uint32(pid))
	if hwnd == 0 {
		fmt.Println("没找到该进程的可见窗口")
		os.Exit(1)
	}
	fmt.Printf("窗口句柄 %#x\n", hwnd)

	jobs := []struct {
		name  string
		which uintptr
		class int32
		size  int
	}{
		{"small", iconSmall, gclpHiconSm, 16},
		{"big", iconBig, gclpHicon, 32},
	}
	for _, j := range jobs {
		h, _, _ := procSendMessageW.Call(hwnd, wmGetIcon, j.which, 0)
		src := "WM_GETICON"
		if h == 0 {
			h, _, _ = procGetClassLongPtrW.Call(hwnd, uintptr(int32(j.class)))
			src = "GetClassLongPtr"
		}
		if h == 0 {
			fmt.Printf("  %s: 窗口没有图标（会显示系统占位图）\n", j.name)
			continue
		}
		if err := render(dir, j.name, h, j.size); err != nil {
			fmt.Printf("  %s: 渲染失败 %v\n", j.name, err)
			continue
		}
		fmt.Printf("  %s: 来源 %s，已导出 %s\n", j.name, src, filepath.Join(dir, "window-"+j.name+".png"))
	}
}

// list 打印本进程所有顶层窗口：类名、标题、WM_GETICON 与类图标是否就绪。
// 排查"设了图标却还是占位图"时必须先看清有几个窗口、类名是什么。
func list(pid uint32) {
	n := 0
	cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		var wpid uint32
		procGetWindowThreadProcessID.Call(hwnd, uintptr(unsafe.Pointer(&wpid)))
		if wpid != pid {
			return 1
		}
		var cls [256]uint16
		procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&cls[0])), 256)
		var txt [256]uint16
		procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&txt[0])), 256)
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		giS, _, _ := procSendMessageW.Call(hwnd, wmGetIcon, iconSmall, 0)
		giB, _, _ := procSendMessageW.Call(hwnd, wmGetIcon, iconBig, 0)
		clS, _, _ := procGetClassLongPtrW.Call(hwnd, uintptr(idxSm))
		clB, _, _ := procGetClassLongPtrW.Call(hwnd, uintptr(idxBig))
		n++
		fmt.Printf("%#x  vis=%d  class=%s\n      title=%q\n      WM_GETICON small=%#x big=%#x | class small=%#x big=%#x\n",
			hwnd, vis, windowsUTF16ToString(cls[:]), windowsUTF16ToString(txt[:]), giS, giB, clS, clB)
		return 1
	})
	procEnumWindows.Call(cb, 0)
	fmt.Printf("共 %d 个顶层窗口\n", n)
}

func windowsUTF16ToString(s []uint16) string {
	for i, v := range s {
		if v == 0 {
			return string(syscall.UTF16ToString(s[:i]))
		}
	}
	return string(syscall.UTF16ToString(s))
}

// findWindow 优先取 Wails 的主窗口（类名 wailsWindow），否则退到第一个可见带标题的窗口。
// 必须优先：进程里往往还有 WebView2 的错误对话框、IME 窗口等，按顺序取会拿错。
func findWindow(pid uint32) uintptr {
	var fallback, main uintptr
	cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		var wpid uint32
		procGetWindowThreadProcessID.Call(hwnd, uintptr(unsafe.Pointer(&wpid)))
		if wpid != pid {
			return 1
		}
		if v, _, _ := procIsWindowVisible.Call(hwnd); v == 0 {
			return 1
		}
		if n, _, _ := procGetWindowTextLengthW.Call(hwnd); n == 0 {
			return 1
		}
		var cls [128]uint16
		procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&cls[0])), 128)
		if windowsUTF16ToString(cls[:]) == "wailsWindow" {
			main = hwnd
			return 0
		}
		if fallback == 0 {
			fallback = hwnd
		}
		return 1
	})
	procEnumWindows.Call(cb, 0)
	if main != 0 {
		return main
	}
	return fallback
}

type bmiHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

func render(dir, name string, hIcon uintptr, size int) error {
	hdc, _, _ := procCreateCompatibleDC.Call(0)
	if hdc == 0 {
		return fmt.Errorf("CreateCompatibleDC")
	}
	defer procDeleteDC.Call(hdc)

	hdr := bmiHeader{Size: 40, Width: int32(size), Height: int32(-size), Planes: 1, BitCount: 32}
	var bits unsafe.Pointer
	hbmp, _, _ := procCreateDIBSection.Call(hdc, uintptr(unsafe.Pointer(&hdr)), dibRGBColors,
		uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hbmp == 0 || bits == nil {
		return fmt.Errorf("CreateDIBSection")
	}
	defer procDeleteObject.Call(hbmp)
	procSelectObject.Call(hdc, hbmp)

	buf := unsafe.Slice((*byte)(bits), size*size*4)
	for i := 0; i < size*size; i++ { // 洋红底，用来判断透明区
		buf[i*4+0], buf[i*4+1], buf[i*4+2], buf[i*4+3] = 255, 0, 255, 255
	}
	if r, _, _ := procDrawIconEx.Call(hdc, 0, 0, hIcon, uintptr(size), uintptr(size), 0, 0, diNormal); r == 0 {
		return fmt.Errorf("DrawIconEx")
	}

	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			i := (y*size + x) * 4
			img.SetNRGBA(x, y, color.NRGBA{R: buf[i+2], G: buf[i+1], B: buf[i+0], A: 255})
		}
	}
	f, err := os.Create(filepath.Join(dir, "window-"+name+".png"))
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

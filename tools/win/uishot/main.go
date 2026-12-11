//go:build windows

// Command uishot captures a top-level window to PNG, addressed by process id.
//
// It exists because the usual automated checks can only read numbers out of a
// window (position, size, title) and never see what the dialog actually looks
// like: headless Chrome can render web/, but an MSI/NSIS wizard or the Wails
// shell is drawn by Win32. This tool grabs the real pixels so a change to a
// dialog can be reviewed instead of assumed.
//
//	go run ./tools/win/uishot -pid 1234 -out shot.png
//	go run ./tools/win/uishot -pid 1234 -out shot.png -enter 2   # 先按两次回车
package main

import (
	"flag"
	"fmt"
	"image"
	"image/png"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

var (
	modUser32 = syscall.NewLazyDLL("user32.dll")
	modGDI32  = syscall.NewLazyDLL("gdi32.dll")

	procEnumWindows     = modUser32.NewProc("EnumWindows")
	procGetWindowThread = modUser32.NewProc("GetWindowThreadProcessId")
	procIsWindowVisible = modUser32.NewProc("IsWindowVisible")
	procGetWindowTextW  = modUser32.NewProc("GetWindowTextW")
	procGetWindowRect   = modUser32.NewProc("GetWindowRect")
	procPrintWindow     = modUser32.NewProc("PrintWindow")
	procSetForeground   = modUser32.NewProc("SetForegroundWindow")
	procKeybdEvent      = modUser32.NewProc("keybd_event")
	procEnumChildWin    = modUser32.NewProc("EnumChildWindows")
	procSetCursorPos    = modUser32.NewProc("SetCursorPos")
	procMouseEvent      = modUser32.NewProc("mouse_event")
	procSendMessageW    = modUser32.NewProc("SendMessageW")

	procGetWindowDC     = modUser32.NewProc("GetWindowDC")
	procReleaseDC       = modUser32.NewProc("ReleaseDC")
	procCreateCompatDC  = modGDI32.NewProc("CreateCompatibleDC")
	procCreateCompatBmp = modGDI32.NewProc("CreateCompatibleBitmap")
	procSelectObject    = modGDI32.NewProc("SelectObject")
	procBitBlt          = modGDI32.NewProc("BitBlt")
	procGetDIBits       = modGDI32.NewProc("GetDIBits")
	procDeleteObject    = modGDI32.NewProc("DeleteObject")
	procDeleteDC        = modGDI32.NewProc("DeleteDC")
)

type rect struct{ left, top, right, bottom int32 }

type bitmapInfoHeader struct {
	size                         uint32
	width, height                int32
	planes, bitCount             uint16
	compression, sizeImage       uint32
	xPelsPerMeter, yPelsPerMeter int32
	clrUsed, clrImportant        uint32
}

type bitmapInfo struct {
	header bitmapInfoHeader
	colors [1]uint32
}

func main() {
	pid := flag.Uint("pid", 0, "目标进程 id")
	out := flag.String("out", "shot.png", "输出 PNG 路径")
	enter := flag.Int("enter", 0, "截图前向窗口发送几次回车")
	btn := flag.String("btn", "", "截图前点击文字包含该字样的按钮（发 BM_CLICK）")
	real := flag.String("realbtn", "", "同上，但移动鼠标并真实点击（更接近人手）")
	delay := flag.Int("delay", 350, "每次操作后等待的毫秒数")
	flag.Parse()

	if *pid == 0 {
		fatalf("需要 -pid")
	}
	hwnd, title := findWindow(uint32(*pid))
	if hwnd == 0 {
		fatalf("进程 %d 没有可见的顶层窗口", *pid)
	}
	procSetForeground.Call(hwnd)

	if *real != "" {
		if b := findButton(hwnd, *real); b != 0 {
			realClick(b)
		} else {
			fatalf("找不到文字包含 %q 的按钮", *real)
		}
		sleepMS(*delay)
	}

	if *btn != "" {
		if b := findButton(hwnd, *btn); b != 0 {
			const bmClick, wmCommand = 0x00F5, 0x0111
			procSendMessageW.Call(b, bmClick, 0, 0)
			_ = wmCommand
		} else {
			fatalf("找不到文字包含 %q 的按钮", *btn)
		}
		sleepMS(*delay)
	}

	for i := 0; i < *enter; i++ {
		const (
			vkReturn = 0x0D
			keyUp    = 0x0002
		)
		procKeybdEvent.Call(vkReturn, 0, 0, 0)
		procKeybdEvent.Call(vkReturn, 0, keyUp, 0)
		sleepMS(*delay)
	}

	img, err := capture(hwnd)
	if err != nil {
		fatalf("%v", err)
	}
	f, err := os.Create(*out)
	if err != nil {
		fatalf("%v", err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		fatalf("%v", err)
	}
	b := img.Bounds()
	fmt.Printf("%s  %dx%d  %q\n", *out, b.Dx(), b.Dy(), title)
}

func fatalf(format string, a ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", a...)
	os.Exit(1)
}

// findWindow returns the largest visible top-level window owned by pid, which
// skips message-only windows and the invisible helpers Wails creates.
func findWindow(pid uint32) (uintptr, string) {
	var best uintptr
	var bestTitle string
	var bestArea int32
	cb := syscall.NewCallback(func(h uintptr, _ uintptr) uintptr {
		var owner uint32
		procGetWindowThread.Call(h, uintptr(unsafe.Pointer(&owner)))
		if owner != pid {
			return 1
		}
		if ok, _, _ := procIsWindowVisible.Call(h); ok == 0 {
			return 1
		}
		var r rect
		procGetWindowRect.Call(h, uintptr(unsafe.Pointer(&r)))
		area := (r.right - r.left) * (r.bottom - r.top)
		if area <= bestArea {
			return 1
		}
		var buf [512]uint16
		n, _, _ := procGetWindowTextW.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		title := syscall.UTF16ToString(buf[:n])
		if title == "" {
			return 1
		}
		best, bestTitle, bestArea = h, title, area
		return 1
	})
	procEnumWindows.Call(cb, 0)
	return best, bestTitle
}

// realClick moves the pointer to the control's centre and taps the left button,
// which is what a person does — some wizard pages only read state from a real
// click, not from a posted BM_CLICK.
func realClick(h uintptr) {
	var r rect
	procGetWindowRect.Call(h, uintptr(unsafe.Pointer(&r)))
	procSetCursorPos.Call(uintptr((r.left+r.right)/2), uintptr((r.top+r.bottom)/2))
	sleepMS(60)
	const down, up = 0x0002, 0x0004
	procMouseEvent.Call(down, 0, 0, 0, 0)
	procMouseEvent.Call(up, 0, 0, 0, 0)
}

// findButton returns the first child button whose caption contains want.
func findButton(parent uintptr, want string) uintptr {
	var found uintptr
	cb := syscall.NewCallback(func(h uintptr, _ uintptr) uintptr {
		var buf [256]uint16
		n, _, _ := procGetWindowTextW.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if n > 0 {
			t := syscall.UTF16ToString(buf[:n])
			if strings.Contains(t, want) {
				found = h
				return 0
			}
		}
		return 1
	})
	procEnumChildWin.Call(parent, cb, 0)
	return found
}

func capture(hwnd uintptr) (image.Image, error) {
	var r rect
	procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	w, h := int(r.right-r.left), int(r.bottom-r.top)
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("窗口尺寸异常 %dx%d", w, h)
	}

	screenDC, _, _ := procGetWindowDC.Call(hwnd)
	if screenDC == 0 {
		return nil, fmt.Errorf("取不到窗口 DC")
	}
	defer procReleaseDC.Call(hwnd, screenDC)

	memDC, _, _ := procCreateCompatDC.Call(screenDC)
	if memDC == 0 {
		return nil, fmt.Errorf("CreateCompatibleDC 失败")
	}
	defer procDeleteDC.Call(memDC)

	bmp, _, _ := procCreateCompatBmp.Call(screenDC, uintptr(w), uintptr(h))
	if bmp == 0 {
		return nil, fmt.Errorf("CreateCompatibleBitmap 失败")
	}
	defer procDeleteObject.Call(bmp)
	procSelectObject.Call(memDC, bmp)

	// PW_RENDERFULLCONTENT(2) 才能取到 DWM 合成后的内容；失败再退回 BitBlt。
	const pwRenderFullContent = 2
	const srcCopy = 0x00CC0020
	if ok, _, _ := procPrintWindow.Call(hwnd, memDC, pwRenderFullContent); ok == 0 {
		procBitBlt.Call(memDC, 0, 0, uintptr(w), uintptr(h), screenDC, 0, 0, srcCopy)
	}

	hdr := bitmapInfo{
		header: bitmapInfoHeader{
			width:       int32(w),
			height:      -int32(h), // 负数 = 自上而下，省一次翻转
			planes:      1,
			bitCount:    32,
			compression: 0, // BI_RGB
		},
	}
	hdr.header.size = uint32(unsafe.Sizeof(hdr.header))
	buf := make([]byte, w*h*4)
	n, _, _ := procGetDIBits.Call(memDC, bmp, 0, uintptr(h),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&hdr)), 0)
	if n == 0 {
		return nil, fmt.Errorf("GetDIBits 失败")
	}

	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < w*h; i++ {
		b, g, r0, a := buf[i*4], buf[i*4+1], buf[i*4+2], buf[i*4+3]
		img.Pix[i*4], img.Pix[i*4+1], img.Pix[i*4+2], img.Pix[i*4+3] = r0, g, b, a
	}
	return img, nil
}

var procSleep = syscall.NewLazyDLL("kernel32.dll").NewProc("Sleep")

func sleepMS(ms int) { procSleep.Call(uintptr(uint32(ms))) }

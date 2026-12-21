//go:build windows

// icoprobe 用 Windows 自己的 API 验证 exe 里的图标能否被加载、实际渲染成什么样。
//
// 为什么需要它：ico 的帧格式错了（例如把小尺寸也写成内嵌 PNG），结构检查是过得去的，
// 但 Shell 用 LoadImage/ExtractIconEx 取图时会失败，界面就退化成系统默认占位图标。
// 这里直接把系统画出来的 16/32 图标导出成 PNG，肉眼即可判定。
//
// 用法：go run ./tools/icoprobe <exe 路径> <输出目录>
package main

import (
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	pExtract = shell32.NewProc("ExtractIconExW")
	pDraw    = user32.NewProc("DrawIconEx")
	pMemDC   = gdi32.NewProc("CreateCompatibleDC")
	pDIBSec  = gdi32.NewProc("CreateDIBSection")
	pSelObj  = gdi32.NewProc("SelectObject")
	pDelDC   = gdi32.NewProc("DeleteDC")
	pDelObj  = gdi32.NewProc("DeleteObject")
)

const (
	diNormal     = 3
	dibRGBColors = 0
)

type bitmapInfoHeader struct {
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

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "用法: icoprobe <exe> <outdir>")
		os.Exit(2)
	}
	exe, err := syscall.UTF16PtrFromString(os.Args[1])
	if err != nil {
		panic(err)
	}
	dir := os.Args[2]

	total, _, _ := pExtract.Call(uintptr(unsafe.Pointer(exe)), ^uintptr(0), 0, 0, 0)
	fmt.Printf("ExtractIconEx 报告图标数：%d\n", int32(total))

	var large, small uintptr
	got, _, _ := pExtract.Call(uintptr(unsafe.Pointer(exe)), 0,
		uintptr(unsafe.Pointer(&large)), uintptr(unsafe.Pointer(&small)), 1)
	fmt.Printf("取第 0 组：返回 %d，large=%#x small=%#x\n", int32(got), large, small)
	if large == 0 && small == 0 {
		fmt.Println("结论：系统加载不到图标（这就是退化成默认占位图标的原因）")
		os.Exit(1)
	}

	for _, job := range []struct {
		name string
		h    uintptr
		size int
	}{{"large", large, 32}, {"small", small, 16}} {
		if job.h == 0 {
			continue
		}
		if err := render(dir, job.name, job.h, job.size); err != nil {
			fmt.Printf("  渲染 %s 失败：%v\n", job.name, err)
			continue
		}
		fmt.Printf("  已导出 %s（%dpx）\n", filepath.Join(dir, "win-"+job.name+".png"), job.size)
	}
}

// render 把 HICON 画进 32bpp DIB 并写成 PNG，像素与桌面真实渲染一致。
func render(dir, name string, hIcon uintptr, size int) error {
	hdc, _, _ := pMemDC.Call(0)
	if hdc == 0 {
		return fmt.Errorf("CreateCompatibleDC 失败")
	}
	defer pDelDC.Call(hdc)

	hdr := bitmapInfoHeader{
		Size:     40,
		Width:    int32(size),
		Height:   int32(-size), // 负高度 = 自上而下
		Planes:   1,
		BitCount: 32,
	}
	var bits unsafe.Pointer
	hbmp, _, _ := pDIBSec.Call(hdc, uintptr(unsafe.Pointer(&hdr)), dibRGBColors,
		uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hbmp == 0 || bits == nil {
		return fmt.Errorf("CreateDIBSection 失败")
	}
	defer pDelObj.Call(hbmp)
	pSelObj.Call(hdc, hbmp)

	// 铺一层洋红底：图标里透明的地方会露出底色，便于判断圆角外的透明区是否正确
	buf := unsafe.Slice((*byte)(bits), size*size*4)
	for i := 0; i < size*size; i++ {
		buf[i*4+0], buf[i*4+1], buf[i*4+2], buf[i*4+3] = 255, 0, 255, 255
	}

	ret, _, _ := pDraw.Call(hdc, 0, 0, hIcon, uintptr(size), uintptr(size), 0, 0, diNormal)
	if ret == 0 {
		return fmt.Errorf("DrawIconEx 失败")
	}

	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			i := (y*size + x) * 4
			img.SetNRGBA(x, y, color.NRGBA{R: buf[i+2], G: buf[i+1], B: buf[i+0], A: 255})
		}
	}
	f, err := os.Create(filepath.Join(dir, "win-"+name+".png"))
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

var _ = binary.LittleEndian

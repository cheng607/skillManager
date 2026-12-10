// mkico 把若干张 PNG 拼成一个 Windows .ico。
//
// 为什么不用内嵌 PNG：Windows 的 GRPICON 只在 256×256 这一档可靠支持 PNG 压缩帧，
// 16/32/48/64/128 必须是传统的 BMP/DIB 帧（BITMAPINFOHEADER + BGRA + AND 掩码），
// 否则 Shell 与 LoadImage 会加载失败，退化成系统默认的"窗口"占位图标。
//
// 用法：go run ./tools/mkico out.ico 16:16.png 32:32.png ...
// 256 及以上的帧仍用 PNG（体积小、Windows 支持），其余写成 DIB。
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"os"
	"sort"
	"strconv"
	"strings"
)

type frame struct {
	size int
	data []byte
}

func fail(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "mkico: "+format+"\n", a...)
	os.Exit(1)
}

// encodeDIB 生成 32bpp 的图标位图：BITMAPINFOHEADER(biHeight 为 2×h) + 自下而上的 BGRA + 1bpp AND 掩码。
func encodeDIB(src image.Image) []byte {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()

	rowXOR := w * 4
	rowAND := ((w + 31) / 32) * 4
	imgSize := rowXOR*h + rowAND*h

	out := make([]byte, 40+imgSize)
	le := binary.LittleEndian
	le.PutUint32(out[0:], 40)               // biSize
	le.PutUint32(out[4:], uint32(w))        // biWidth
	le.PutUint32(out[8:], uint32(h)*2)      // biHeight = XOR + AND
	le.PutUint16(out[12:], 1)               // biPlanes
	le.PutUint16(out[14:], 32)              // biBitCount
	le.PutUint32(out[16:], 0)               // biCompression = BI_RGB
	le.PutUint32(out[20:], uint32(imgSize)) // biSizeImage

	xor := out[40 : 40+rowXOR*h]
	and := out[40+rowXOR*h:]

	for y := 0; y < h; y++ {
		srcY := b.Min.Y + (h - 1 - y) // 位图自下而上
		xorRow := xor[y*rowXOR:]
		andRow := and[y*rowAND:]
		for x := 0; x < w; x++ {
			r, g, bl, a := src.At(b.Min.X+x, srcY).RGBA()
			i := x * 4
			xorRow[i+0] = byte(bl >> 8)
			xorRow[i+1] = byte(g >> 8)
			xorRow[i+2] = byte(r >> 8)
			xorRow[i+3] = byte(a >> 8)
			if a == 0 { // 全透明处把 AND 掩码置 1，供忽略 alpha 的渲染器使用
				andRow[x/8] |= 0x80 >> (uint(x) % 8)
			}
		}
	}
	return out
}

func main() {
	if len(os.Args) < 3 {
		fail("用法: mkico out.ico 16:16.png 32:32.png ...")
	}

	frames := make([]frame, 0, len(os.Args)-2)
	for _, spec := range os.Args[2:] {
		parts := strings.SplitN(spec, ":", 2)
		if len(parts) != 2 {
			fail("参数格式应为 <尺寸>:<png 路径>，收到 %q", spec)
		}
		size, err := strconv.Atoi(parts[0])
		if err != nil || size <= 0 || size > 256 {
			fail("尺寸非法：%q", parts[0])
		}
		raw, err := os.ReadFile(parts[1])
		if err != nil {
			fail("读取 %s 失败：%v", parts[1], err)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(raw))
		if err != nil {
			fail("%s 不是有效 PNG：%v", parts[1], err)
		}
		if cfg.Width != size || cfg.Height != size {
			fail("%s 是 %d×%d，与声明的 %d 不符", parts[1], cfg.Width, cfg.Height, size)
		}

		data := raw // 256 直接内嵌 PNG
		if size < 256 {
			img, err := png.Decode(bytes.NewReader(raw))
			if err != nil {
				fail("解码 %s 失败：%v", parts[1], err)
			}
			data = encodeDIB(img)
		}
		frames = append(frames, frame{size: size, data: data})
	}

	sort.Slice(frames, func(i, j int) bool { return frames[i].size < frames[j].size })

	le := binary.LittleEndian
	var buf bytes.Buffer
	hdr := make([]byte, 6)
	le.PutUint16(hdr[0:], 0) // reserved
	le.PutUint16(hdr[2:], 1) // type = icon
	le.PutUint16(hdr[4:], uint16(len(frames)))
	buf.Write(hdr)

	offset := 6 + 16*len(frames)
	entries := make([]byte, 0, 16*len(frames))
	for _, f := range frames {
		dim := byte(f.size)
		if f.size >= 256 {
			dim = 0
		}
		e := make([]byte, 16)
		e[0] = dim                               // width
		e[1] = dim                               // height
		e[2] = 0                                 // 调色板数
		e[3] = 0                                 // reserved
		le.PutUint16(e[4:], 1)                   // planes
		le.PutUint16(e[6:], 32)                  // bitcount
		le.PutUint32(e[8:], uint32(len(f.data))) // bytes
		le.PutUint32(e[12:], uint32(offset))     // offset
		entries = append(entries, e...)
		offset += len(f.data)
	}
	buf.Write(entries)
	for _, f := range frames {
		buf.Write(f.data)
	}

	if err := os.WriteFile(os.Args[1], buf.Bytes(), 0o644); err != nil {
		fail("写入 %s 失败：%v", os.Args[1], err)
	}
	names := make([]string, len(frames))
	for i, f := range frames {
		kind := "DIB"
		if f.size >= 256 {
			kind = "PNG"
		}
		names[i] = fmt.Sprintf("%d(%s,%dB)", f.size, kind, len(f.data))
	}
	fmt.Printf("ico %s: %s\n", os.Args[1], strings.Join(names, " "))
}

package main

// The logo (embedded PNG, drawn with its transparency) and the orange-to-purple gradients.

import (
	"bytes"
	_ "embed"
	"image"
	"image/draw"
	"image/png"
	"syscall"
	"unsafe"
)

var (
	//go:embed assets/logo_68.png
	logo68 []byte
	//go:embed assets/logo_102.png
	logo102 []byte
	//go:embed assets/logo_136.png
	logo136 []byte

	msimg32       = syscall.NewLazyDLL("msimg32.dll")
	pAlphaBlend   = msimg32.NewProc("AlphaBlend")
	pGradientFill = msimg32.NewProc("GradientFill")
	pCreateDIB    = gdi.NewProc("CreateDIBSection")
	pRoundRgn     = gdi.NewProc("CreateRoundRectRgn")
	pSelectClip   = gdi.NewProc("SelectClipRgn")
	pLoadImage    = user32.NewProc("LoadImageW")

	logoDC     uintptr
	logoW      int
	logoH      int
	logoLoaded bool
)

type bitmapInfoHeader struct {
	size          uint32
	width, height int32
	planes, bits  uint16
	compression   uint32
	sizeImage     uint32
	xppm, yppm    int32
	clrUsed       uint32
	clrImportant  uint32
}

// loadLogo decodes the size nearest the screen's scale into a premultiplied 32-bit bitmap.
func loadLogo() {
	logoLoaded = true
	src := logo68
	if dpi > 120 {
		src = logo102
	}
	if dpi > 144 {
		src = logo136
	}
	im, err := png.Decode(bytes.NewReader(src))
	if err != nil {
		return
	}
	b := im.Bounds()
	rgba := image.NewNRGBA(b)
	draw.Draw(rgba, b, im, b.Min, draw.Src)
	w, h := b.Dx(), b.Dy()
	bi := bitmapInfoHeader{width: int32(w), height: -int32(h), planes: 1, bits: 32}
	bi.size = uint32(unsafe.Sizeof(bi))
	var bits unsafe.Pointer
	bmp, _, _ := pCreateDIB.Call(0, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 || bits == nil {
		return
	}
	px := unsafe.Slice((*byte)(bits), w*h*4)
	for i := 0; i < w*h; i++ {
		r, g, bl, a := uint32(rgba.Pix[4*i]), uint32(rgba.Pix[4*i+1]), uint32(rgba.Pix[4*i+2]), uint32(rgba.Pix[4*i+3])
		px[4*i], px[4*i+1], px[4*i+2], px[4*i+3] = byte(bl*a/255), byte(g*a/255), byte(r*a/255), byte(a)
	}
	dc, _, _ := pCompatDC.Call(0)
	pSelectObj.Call(dc, bmp)
	logoDC, logoW, logoH = dc, w, h
}

// drawLogo draws the logo h pixels tall at x, y and returns its width.
func drawLogo(dc uintptr, x, y, h int) int {
	if !logoLoaded {
		loadLogo()
	}
	if logoDC == 0 {
		return 0
	}
	w := logoW * h / logoH
	pAlphaBlend.Call(dc, uintptr(x), uintptr(y), uintptr(w), uintptr(h), logoDC, 0, 0, uintptr(logoW), uintptr(logoH), 0x01FF0000)
	return w
}

type triVertex struct {
	x, y                    int32
	red, green, blue, alpha uint16
}

func vertex(x, y int32, c uintptr) triVertex {
	return triVertex{x, y, uint16(c&0xff) << 8, uint16(c>>8&0xff) << 8, uint16(c>>16&0xff) << 8, 0}
}

// gradient fills rc from c1 on the left to c2 on the right, rounded when radius > 0.
func gradient(dc uintptr, rc rect, c1, c2 uintptr, radius int) {
	if rc.right <= rc.left || rc.bottom <= rc.top {
		return
	}
	var rgn uintptr
	if radius > 0 {
		r := scale(radius)
		rgn, _, _ = pRoundRgn.Call(uintptr(rc.left), uintptr(rc.top), uintptr(rc.right+1), uintptr(rc.bottom+1), uintptr(r), uintptr(r))
		pSelectClip.Call(dc, rgn)
	}
	v := [2]triVertex{vertex(rc.left, rc.top, c1), vertex(rc.right, rc.bottom, c2)}
	mesh := [2]uint32{0, 1}
	pGradientFill.Call(dc, uintptr(unsafe.Pointer(&v[0])), 2, uintptr(unsafe.Pointer(&mesh[0])), 1, 0) // GRADIENT_FILL_RECT_H
	if rgn != 0 {
		pSelectClip.Call(dc, 0)
		pDeleteObj.Call(rgn)
	}
}

// mix blends two colours, f = 0 gives a.
func mix(a, b uintptr, f float64) uintptr {
	c := func(s uint) uintptr {
		x, y := float64(a>>s&0xff), float64(b>>s&0xff)
		return uintptr(x+(y-x)*f) & 0xff << s
	}
	return c(0) | c(8) | c(16)
}

// appIcon loads the icon of the .exe at a size.
func appIcon(inst uintptr, size int) uintptr {
	h, _, _ := pLoadImage.Call(inst, 3, 1, uintptr(size), uintptr(size), 0) // icon group 3, see tools/mkres
	return h
}

package dxgicap

import (
	"image"
	"image/color"
	"sync"
	"time"
)

type PixelFormat int

const (
	PixelFormatBGRA8 PixelFormat = iota
)

type MoveRect struct {
	Source      image.Point
	Destination image.Rectangle
}

type PointerInfo struct {
	Visible  bool
	Position image.Point
}

type Frame struct {
	Bounds     image.Rectangle
	SourceRect image.Rectangle
	Format     PixelFormat
	Stride     int
	Pix        []byte

	AcquiredAt time.Time
	Timestamp  time.Time
	Duration   time.Duration
	Sequence   uint64
	Repeated   bool

	DirtyRects []image.Rectangle
	MoveRects  []MoveRect
	Pointer    PointerInfo

	closeOnce sync.Once
	close     func() error
	closeErr  error
}

func (f *Frame) BGRA() *BGRA {
	if f == nil {
		return nil
	}
	return &BGRA{
		Pix:    f.Pix,
		Stride: f.Stride,
		Rect:   f.Bounds,
	}
}

func (f *Frame) ToRGBA(dst *image.RGBA) *image.RGBA {
	if f == nil {
		return nil
	}

	bounds := f.Bounds
	if dst == nil || !bounds.In(dst.Bounds()) {
		dst = image.NewRGBA(bounds)
	}

	width := bounds.Dx()
	height := bounds.Dy()
	for y := 0; y < height; y++ {
		src := f.Pix[y*f.Stride:]
		dstRow := dst.Pix[(y+bounds.Min.Y-dst.Rect.Min.Y)*dst.Stride+
			(bounds.Min.X-dst.Rect.Min.X)*4:]
		for x := 0; x < width; x++ {
			s := x * 4
			d := x * 4
			dstRow[d+0] = src[s+2]
			dstRow[d+1] = src[s+1]
			dstRow[d+2] = src[s+0]
			dstRow[d+3] = src[s+3]
		}
	}
	return dst
}

func (f *Frame) CopyBGRA(dst []byte) []byte {
	if f == nil {
		return dst
	}
	needed := f.Bounds.Dy() * f.Stride
	if cap(dst) < needed {
		dst = make([]byte, needed)
	} else {
		dst = dst[:needed]
	}
	copy(dst, f.Pix)
	return dst
}

func makeBGRAOpaque(pix []byte, stride, width, height int) {
	if width <= 0 || height <= 0 || stride < width*4 {
		return
	}
	for y := 0; y < height; y++ {
		row := pix[y*stride:]
		for x := 0; x < width; x++ {
			row[x*4+3] = 0xff
		}
	}
}

func (f *Frame) Close() error {
	if f == nil {
		return nil
	}
	f.closeOnce.Do(func() {
		if f.close != nil {
			f.closeErr = f.close()
		}
	})
	return f.closeErr
}

type BGRA struct {
	Pix    []byte
	Stride int
	Rect   image.Rectangle
}

func (img *BGRA) ColorModel() color.Model {
	return color.RGBAModel
}

func (img *BGRA) Bounds() image.Rectangle {
	if img == nil {
		return image.Rectangle{}
	}
	return img.Rect
}

func (img *BGRA) At(x, y int) color.Color {
	pt := image.Point{X: x, Y: y}
	if img == nil || !pt.In(img.Rect) {
		return color.RGBA{}
	}
	i := (y-img.Rect.Min.Y)*img.Stride + (x-img.Rect.Min.X)*4
	if i < 0 || i+3 >= len(img.Pix) {
		return color.RGBA{}
	}
	return color.RGBA{
		R: img.Pix[i+2],
		G: img.Pix[i+1],
		B: img.Pix[i+0],
		A: img.Pix[i+3],
	}
}

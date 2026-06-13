package dxgicap

import (
	"image"
	"image/color"
	"testing"
)

func TestFrameToRGBA(t *testing.T) {
	frame := &Frame{
		Bounds: image.Rect(0, 0, 2, 1),
		Format: PixelFormatBGRA8,
		Stride: 8,
		Pix: []byte{
			30, 20, 10, 255,
			60, 50, 40, 128,
		},
	}

	got := frame.ToRGBA(nil)
	want := []byte{
		10, 20, 30, 255,
		40, 50, 60, 128,
	}
	if string(got.Pix[:8]) != string(want) {
		t.Fatalf("unexpected RGBA pixels: got %v want %v", got.Pix[:8], want)
	}
}

func TestBGRABoundsAndAt(t *testing.T) {
	img := (&Frame{
		Bounds: image.Rect(0, 0, 1, 1),
		Format: PixelFormatBGRA8,
		Stride: 4,
		Pix:    []byte{3, 2, 1, 4},
	}).BGRA()

	if img.Bounds() != image.Rect(0, 0, 1, 1) {
		t.Fatalf("unexpected bounds: %v", img.Bounds())
	}

	got := img.At(0, 0)
	want := color.RGBA{R: 1, G: 2, B: 3, A: 4}
	if got != want {
		t.Fatalf("unexpected color: got %v want %v", got, want)
	}
}

func TestCopyBGRAReusesDestination(t *testing.T) {
	frame := &Frame{
		Bounds: image.Rect(0, 0, 1, 2),
		Format: PixelFormatBGRA8,
		Stride: 4,
		Pix:    []byte{1, 2, 3, 4, 5, 6, 7, 8},
	}

	dst := make([]byte, 0, 8)
	got := frame.CopyBGRA(dst)
	if len(got) != 8 {
		t.Fatalf("unexpected length: %d", len(got))
	}
	if &got[:1][0] != &dst[:cap(dst)][0] {
		t.Fatal("expected destination backing array to be reused")
	}
}

func TestMakeBGRAOpaque(t *testing.T) {
	pix := []byte{
		1, 2, 3, 0,
		4, 5, 6, 128,
		99, 99, 99, 99,
		7, 8, 9, 1,
		10, 11, 12, 2,
		99, 99, 99, 99,
	}

	makeBGRAOpaque(pix, 12, 2, 2)

	want := []byte{
		1, 2, 3, 255,
		4, 5, 6, 255,
		99, 99, 99, 99,
		7, 8, 9, 255,
		10, 11, 12, 255,
		99, 99, 99, 99,
	}
	if string(pix) != string(want) {
		t.Fatalf("unexpected pixels: got %v want %v", pix, want)
	}
}

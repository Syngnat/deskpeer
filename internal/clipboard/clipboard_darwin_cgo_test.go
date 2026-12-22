//go:build darwin && cgo

package clipboard

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestDarwinUniquePasteboardPNGAndTIFFRoundTrip(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	img.Set(0, 0, color.RGBA{R: 200, G: 40, B: 80, A: 255})
	img.Set(2, 1, color.RGBA{R: 20, G: 180, B: 240, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	want := buf.Bytes()

	gotPNG, err := darwinUniquePasteboardPNGRoundTrip(want, false)
	if err != nil {
		t.Fatalf("PNG round-trip: %v", err)
	}
	if !bytes.Equal(gotPNG, want) {
		t.Fatalf("PNG round-trip mismatch: got %d bytes, want %d bytes", len(gotPNG), len(want))
	}

	gotFromTIFF, err := darwinUniquePasteboardPNGRoundTrip(want, true)
	if err != nil {
		t.Fatalf("TIFF->PNG round-trip: %v", err)
	}
	decoded, err := png.Decode(bytes.NewReader(gotFromTIFF))
	if err != nil {
		t.Fatalf("decode TIFF->PNG output: %v", err)
	}
	if decoded.Bounds().Dx() != 3 || decoded.Bounds().Dy() != 2 {
		t.Fatalf("decoded bounds = %v, want 3x2", decoded.Bounds())
	}
}

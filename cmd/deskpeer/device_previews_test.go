package main

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestDevicePreviewRoundTrip(t *testing.T) {
	t.Setenv("DESKPEER_PREVIEW_DIR", t.TempDir())
	path, err := devicePreviewPath("user@example.com", "device-1")
	if err != nil {
		t.Fatalf("devicePreviewPath: %v", err)
	}
	otherPath, err := devicePreviewPath("other@example.com", "device-1")
	if err != nil {
		t.Fatalf("devicePreviewPath other account: %v", err)
	}
	if path == otherPath {
		t.Fatal("preview paths for different accounts must not collide")
	}

	src := image.NewRGBA(image.Rect(0, 0, 80, 45))
	for y := 0; y < 45; y++ {
		for x := 0; x < 80; x++ {
			src.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 140, A: 255})
		}
	}
	if err := writeDevicePreview(path, src); err != nil {
		t.Fatalf("writeDevicePreview: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat preview: %v", err)
	}
	if got := info.Mode().Perm(); runtime.GOOS != "windows" && got != 0o600 {
		t.Fatalf("preview mode = %o, want 600", got)
	}

	preview, ok := loadDevicePreview("user@example.com", "device-1")
	if !ok || preview.Bitmap == nil {
		t.Fatal("loadDevicePreview did not return a bitmap")
	}
	if width, height := preview.Bitmap.Size(); width != 80 || height != 45 {
		t.Fatalf("preview size = %dx%d, want 80x45", width, height)
	}
}

func TestScaleDevicePreviewCapsSize(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	got := scaleDevicePreview(src)
	width, height := got.Bounds().Dx(), got.Bounds().Dy()
	if width > devicePreviewMaxWidth || height > devicePreviewMaxHeight {
		t.Fatalf("scaled preview = %dx%d, exceeds limits", width, height)
	}
	if width <= 0 || height <= 0 {
		t.Fatalf("scaled preview has empty size %dx%d", width, height)
	}
}

func TestYUVImageToImageCopiesI420Planes(t *testing.T) {
	src := &ui.YUVImage{
		Format: ui.I420,
		Width:  4,
		Height: 2,
		Planes: [3][]byte{
			{10, 20, 30, 40, 50, 60, 70, 80},
			{90, 100},
			{110, 120},
		},
		Strides: [3]int{4, 2, 2},
		Matrix:  ui.BT709,
	}
	dst, ok := yuvImageToImage(src).(*image.YCbCr)
	if !ok || dst == nil {
		t.Fatal("yuvImageToImage did not return YCbCr")
	}
	if dst.Rect.Dx() != 4 || dst.Rect.Dy() != 2 {
		t.Fatalf("converted size = %v, want 4x2", dst.Rect)
	}
	if dst.Y[0] != 10 || dst.Y[7] != 80 {
		t.Fatalf("converted luma = %v", dst.Y[:8])
	}
	if dst.Cb[0] != 90 || dst.Cr[1] != 120 {
		t.Fatalf("converted chroma = %v / %v", dst.Cb[:2], dst.Cr[:2])
	}
}

func TestDevicePreviewPathStaysUnderRoot(t *testing.T) {
	root := t.TempDir()
	t.Setenv("DESKPEER_PREVIEW_DIR", root)
	path, err := devicePreviewPath("../user@example.com", "../../device")
	if err != nil {
		t.Fatalf("devicePreviewPath: %v", err)
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		t.Fatalf("filepath.Rel: %v", err)
	}
	if rel == ".." || len(rel) >= 3 && rel[:3] == ".."+string(filepath.Separator) {
		t.Fatalf("preview path escaped root: %s", path)
	}
}

func TestYUVImageToThumbnailSubsamplesNV12Directly(t *testing.T) {
	const w, h = 2560, 1440
	y := make([]byte, w*h)
	uv := make([]byte, w*(h/2))
	for i := range y {
		y[i] = 180
	}
	for i := 0; i+1 < len(uv); i += 2 {
		uv[i] = 64
		uv[i+1] = 200
	}
	src := &ui.YUVImage{
		Format:  ui.NV12,
		Width:   w,
		Height:  h,
		Planes:  [3][]byte{y, uv, nil},
		Strides: [3]int{w, w, 0},
		Matrix:  ui.BT709,
	}
	thumb := yuvImageToThumbnail(src, devicePreviewMaxWidth, devicePreviewMaxHeight)
	if thumb == nil {
		t.Fatal("yuvImageToThumbnail returned nil")
	}
	if thumb.Rect.Dx() != 1600 || thumb.Rect.Dy() != 900 {
		t.Fatalf("thumbnail bounds = %dx%d, want 1600x900", thumb.Rect.Dx(), thumb.Rect.Dy())
	}
	wantR, wantG, wantB := yuvSampleToRGB(180, 64, 200, false, false)
	got := thumb.RGBAAt(0, 0)
	if got.R != wantR || got.G != wantG || got.B != wantB || got.A != 255 {
		t.Fatalf("thumbnail RGBA = %+v, want (%d,%d,%d,255)", got, wantR, wantG, wantB)
	}
}

func TestYUVImageToThumbnailBoxAveragesContrastStripes(t *testing.T) {
	// 3200x1800 -> 1600x900 exact 2x2 downscale: alternating luma columns (200 and 100) must average ~150
	const w, h = 3200, 1800
	y := make([]byte, w*h)
	uv := make([]byte, w*(h/2))
	for py := 0; py < h; py++ {
		for px := 0; px < w; px++ {
			if px%2 == 0 {
				y[py*w+px] = 200
			} else {
				y[py*w+px] = 100
			}
		}
	}
	for i := range uv {
		uv[i] = 128
	}
	src := &ui.YUVImage{
		Format:    ui.NV12,
		Width:     w,
		Height:    h,
		Planes:    [3][]byte{y, uv, nil},
		Strides:   [3]int{w, w, 0},
		Matrix:    ui.BT709,
		FullRange: true,
	}
	thumb := yuvImageToThumbnail(src, devicePreviewMaxWidth, devicePreviewMaxHeight)
	if thumb == nil || thumb.Rect.Dx() != 1600 || thumb.Rect.Dy() != 900 {
		t.Fatalf("unexpected thumb: %v", thumb)
	}
	px := thumb.RGBAAt(10, 10)
	if px.R < 145 || px.R > 155 {
		t.Fatalf("expected box-averaged luma ~150, got R=%d", px.R)
	}
}

func TestCloneYUVImageMakesIndependentCopy(t *testing.T) {
	t.Run("nv12", func(t *testing.T) {
		y := []byte{10, 20, 30, 40, 99, 50, 60, 70, 80, 99}
		uv := []byte{11, 22, 33, 44, 99}
		src := &ui.YUVImage{
			Format:    ui.NV12,
			Width:     4,
			Height:    2,
			Planes:    [3][]byte{y, uv, nil},
			Strides:   [3]int{5, 5, 0},
			Matrix:    ui.BT709,
			FullRange: true,
		}
		cloned := cloneYUVImage(src)
		if cloned == nil {
			t.Fatal("cloneYUVImage(NV12) returned nil")
		}
		y[0], uv[0] = 255, 255
		if cloned.Planes[0][0] != 10 || cloned.Planes[0][4] != 50 || cloned.Planes[1][0] != 11 {
			t.Fatalf("cloned NV12 planes shared or mis-strided memory: Y=%v UV=%v", cloned.Planes[0], cloned.Planes[1])
		}
		if cloned.Strides != [3]int{4, 4, 0} || !cloned.FullRange {
			t.Fatalf("unexpected cloned NV12 metadata: %+v", cloned)
		}
	})

	t.Run("i420", func(t *testing.T) {
		y := []byte{1, 2, 3, 4, 5, 6, 7, 8}
		u := []byte{20, 30}
		v := []byte{40, 50}
		src := &ui.YUVImage{
			Format:  ui.I420,
			Width:   4,
			Height:  2,
			Planes:  [3][]byte{y, u, v},
			Strides: [3]int{4, 2, 2},
			Matrix:  ui.BT601,
		}
		cloned := cloneYUVImage(src)
		if cloned == nil {
			t.Fatal("cloneYUVImage(I420) returned nil")
		}
		y[0], u[0], v[0] = 200, 200, 200
		if cloned.Planes[0][0] != 1 || cloned.Planes[1][0] != 20 || cloned.Planes[2][0] != 40 {
			t.Fatalf("cloned I420 planes mutated with source")
		}
		if thumb := yuvImageToThumbnail(cloned, 4, 2); thumb == nil {
			t.Fatal("yuvImageToThumbnail failed on cloned I420 image")
		}
	})
}

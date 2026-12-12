package display

import (
	"os"
	"strings"
	"testing"
)

// Regression guard for the 2026-12-12 "AV1/HEVC/H.264 grey picture" report:
// the D3D11 VideoProcessorBlt path must set both the stream (input) and output
// color spaces. Without them the processor assumes BT.601 limited for a BT.709
// limited NV12 input and renders the whole frame grey/dark.
func TestWindowsVideoProcessorSetsColorSpaces(t *testing.T) {
	src, err := os.ReadFile("presenter_d3d11_windows.go")
	if err != nil {
		t.Fatal(err)
	}
	body := string(src)
	start := strings.Index(body, "func (p *windowsPresenter) videoProcessorBlitLocked(")
	if start < 0 {
		t.Fatal("videoProcessorBlitLocked not found")
	}
	end := strings.Index(body[start:], "\n}\n")
	fn := body[start : start+end]
	// vtable slot 28 = VideoProcessorSetStreamColorSpace, 15 = VideoProcessorSetOutputColorSpace.
	if !strings.Contains(fn, "vtbl[28]") || !strings.Contains(fn, "bt709LimitedYCbCrInput") {
		t.Fatalf("videoProcessorBlitLocked must set the stream color space (vtbl[28] + bt709LimitedYCbCrInput):\n%s", fn)
	}
	if !strings.Contains(fn, "vtbl[15]") || !strings.Contains(fn, "bt709FullRGBOutput") {
		t.Fatalf("videoProcessorBlitLocked must set the output color space (vtbl[15] + bt709FullRGBOutput):\n%s", fn)
	}
}

// The packed color-space constants must match the D3D11_VIDEO_PROCESSOR_COLOR_SPACE
// bitfield layout: Usage:1, RGBRange:1, YCbCrMatrix:1, YCbCr_xvYCC:1, NominalRange:2.
func TestVideoProcessorColorSpaceBitLayout(t *testing.T) {
	if bt709LimitedYCbCrInput != 1<<2|1<<4 {
		t.Fatalf("bt709LimitedYCbCrInput = %#x, want YCbCrMatrix=1 + NominalRange=normal(1<<4)", bt709LimitedYCbCrInput)
	}
	if bt709FullRGBOutput != 1<<1|2<<4 {
		t.Fatalf("bt709FullRGBOutput = %#x, want RGBRange=1 + NominalRange=full(2<<4)", bt709FullRGBOutput)
	}
}

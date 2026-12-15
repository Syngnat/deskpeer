package media

import (
	"bytes"
	"testing"
)

func TestCopyNV12FromStagingPackedAndPitched(t *testing.T) {
	// 1. Tightly packed fast path (pitch == width, e.g. 2560x1440 / 1920x1080).
	const w, h = 8, 4
	frameSize := nv12FrameByteSize(w, h)
	if frameSize != 48 {
		t.Fatalf("nv12FrameByteSize(8, 4) = %d, want 48", frameSize)
	}
	packed := make([]byte, frameSize)
	for i := range packed {
		packed[i] = byte(16 + i)
	}
	dst := make([]byte, frameSize)
	if err := copyNV12FromStaging(dst, packed, w, w, h); err != nil {
		t.Fatalf("copyNV12FromStaging(packed) failed: %v", err)
	}
	if !bytes.Equal(dst, packed) {
		t.Fatalf("packed copy mismatch")
	}

	// 2. Pitched staging path (pitch > width, e.g. 1366x768 padded to 256B alignment).
	const pitch = 16
	src := make([]byte, pitch*(h+h/2))
	// Fill padding bytes with sentinel 0xEE so any stride bug shows up immediately.
	for i := range src {
		src[i] = 0xEE
	}
	for y := 0; y < h; y++ {
		copy(src[y*pitch:y*pitch+w], packed[y*w:(y+1)*w])
	}
	for y := 0; y < h/2; y++ {
		copy(src[(h+y)*pitch:(h+y)*pitch+w], packed[w*h+y*w:w*h+(y+1)*w])
	}
	dst2 := make([]byte, frameSize)
	if err := copyNV12FromStaging(dst2, src, pitch, w, h); err != nil {
		t.Fatalf("copyNV12FromStaging(pitched) failed: %v", err)
	}
	if !bytes.Equal(dst2, packed) {
		t.Fatalf("pitched copy mismatch:\ngot  %x\nwant %x", dst2, packed)
	}

	// 3. Invalid inputs must fail cleanly without panicking.
	if err := copyNV12FromStaging(dst2, src, w-1, w, h); err == nil {
		t.Fatal("expected error when pitch < width")
	}
	if err := copyNV12FromStaging(dst2[:10], src, pitch, w, h); err == nil {
		t.Fatal("expected error when dst is too small")
	}
	if err := copyNV12FromStaging(dst2, src[:10], pitch, w, h); err == nil {
		t.Fatal("expected error when src is too small")
	}
	if nv12FrameByteSize(1921, 1080) != 0 {
		t.Fatal("expected odd dimensions to return 0 NV12 frame size")
	}
}

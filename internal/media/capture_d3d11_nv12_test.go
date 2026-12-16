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

func TestCopyYUV420PFromStagingPackedPitchedAndTail(t *testing.T) {
	// Exercise both the 8-sample unrolled inner loop (halfW=9 -> 8 + 1 tail)
	// and pitched staging alignment (pitch=32 > w=18).
	const (
		w     = 18
		h     = 6
		pitch = 32
	)
	halfW := w / 2
	uvH := h / 2
	ySize := w * h
	uvPlane := halfW * uvH
	frameSize := nv12FrameByteSize(w, h)
	if frameSize != ySize+2*uvPlane {
		t.Fatalf("frameSize = %d, want %d", frameSize, ySize+2*uvPlane)
	}

	wantY := make([]byte, ySize)
	wantU := make([]byte, uvPlane)
	wantV := make([]byte, uvPlane)
	for i := range wantY {
		wantY[i] = byte((i*13 + 16) & 0xff)
	}
	for i := range wantU {
		wantU[i] = byte((i*7 + 32) & 0xff)
		wantV[i] = byte((i*11 + 140) & 0xff)
	}
	want := make([]byte, 0, frameSize)
	want = append(want, wantY...)
	want = append(want, wantU...)
	want = append(want, wantV...)

	// 1. Packed (pitch == w)
	packedNV12 := make([]byte, frameSize)
	copy(packedNV12[:ySize], wantY)
	for y := 0; y < uvH; y++ {
		for x := 0; x < halfW; x++ {
			packedNV12[ySize+y*w+x*2] = wantU[y*halfW+x]
			packedNV12[ySize+y*w+x*2+1] = wantV[y*halfW+x]
		}
	}
	gotPacked := make([]byte, frameSize)
	if err := copyYUV420PFromStaging(gotPacked, packedNV12, w, w, h); err != nil {
		t.Fatalf("copyYUV420PFromStaging(packed) failed: %v", err)
	}
	if !bytes.Equal(gotPacked, want) {
		t.Fatalf("packed YUV420P mismatch:\ngot  %x\nwant %x", gotPacked, want)
	}

	// 2. Pitched (pitch > w with 0xEE sentinel padding)
	pitchedNV12 := make([]byte, pitch*(h+uvH))
	for i := range pitchedNV12 {
		pitchedNV12[i] = 0xEE
	}
	for y := 0; y < h; y++ {
		copy(pitchedNV12[y*pitch:y*pitch+w], wantY[y*w:(y+1)*w])
	}
	for y := 0; y < uvH; y++ {
		for x := 0; x < halfW; x++ {
			pitchedNV12[(h+y)*pitch+x*2] = wantU[y*halfW+x]
			pitchedNV12[(h+y)*pitch+x*2+1] = wantV[y*halfW+x]
		}
	}
	gotPitched := make([]byte, frameSize)
	if err := copyYUV420PFromStaging(gotPitched, pitchedNV12, pitch, w, h); err != nil {
		t.Fatalf("copyYUV420PFromStaging(pitched) failed: %v", err)
	}
	if !bytes.Equal(gotPitched, want) {
		t.Fatalf("pitched YUV420P mismatch:\ngot  %x\nwant %x", gotPitched, want)
	}

	// 3. Error validation
	if err := copyYUV420PFromStaging(gotPitched, pitchedNV12, w-1, w, h); err == nil {
		t.Fatal("expected error when pitch < width")
	}
	if err := copyYUV420PFromStaging(gotPitched[:10], pitchedNV12, pitch, w, h); err == nil {
		t.Fatal("expected error when dst is too small")
	}
	if err := copyYUV420PFromStaging(gotPitched, pitchedNV12[:10], pitch, w, h); err == nil {
		t.Fatal("expected error when src is too small")
	}
	if err := copyYUV420PFromStaging(gotPitched, pitchedNV12, pitch, 19, h); err == nil {
		t.Fatal("expected error for odd width")
	}
}

func BenchmarkCopyYUV420PFromStaging2K(b *testing.B) {
	const w, h = 2560, 1440
	sz := nv12FrameByteSize(w, h)
	src := make([]byte, sz)
	dst := make([]byte, sz)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := copyYUV420PFromStaging(dst, src, w, w, h); err != nil {
			b.Fatal(err)
		}
	}
}

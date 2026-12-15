package main

import (
	"bytes"
	"testing"
)

func TestBGRAToNV12AndAYUVExactMatchReference(t *testing.T) {
	const w, h = 64, 48
	src := make([]byte, w*h*4)
	// Cover extreme corners (0,0,0), (255,255,255), pure R/G/B and varied RGB values.
	for i := 0; i < w*h; i++ {
		off := i * 4
		switch i {
		case 0:
			src[off], src[off+1], src[off+2], src[off+3] = 0, 0, 0, 255
		case 1:
			src[off], src[off+1], src[off+2], src[off+3] = 255, 255, 255, 255
		case 2:
			src[off], src[off+1], src[off+2], src[off+3] = 0, 0, 255, 255
		case 3:
			src[off], src[off+1], src[off+2], src[off+3] = 0, 255, 0, 255
		case 4:
			src[off], src[off+1], src[off+2], src[off+3] = 255, 0, 0, 255
		default:
			src[off] = byte((i * 37) & 0xff)
			src[off+1] = byte((i * 73) & 0xff)
			src[off+2] = byte((i * 151) & 0xff)
			src[off+3] = 255
		}
	}

	gotNV12 := make([]byte, w*h*3/2)
	wantNV12 := make([]byte, w*h*3/2)
	bgraToNV12Scaled(src, w, h, gotNV12, w, h)
	bgraToNV12ScaledRows(src, w, h, wantNV12, w, h, 0, h)
	if !bytes.Equal(gotNV12, wantNV12) {
		t.Fatalf("bgraToNV12ExactRows diverged from bgraToNV12ScaledRows")
	}

	gotAYUV := make([]byte, w*h*4)
	wantAYUV := make([]byte, w*h*4)
	bgraToAYUVScaled(src, w, h, gotAYUV, w, h)
	bgraToAYUVScaledRows(src, w, h, wantAYUV, w, h, 0, h)
	if !bytes.Equal(gotAYUV, wantAYUV) {
		t.Fatalf("bgraToAYUVExactRows diverged from bgraToAYUVScaledRows")
	}
}

func TestBGRAToNV12ExactLargeFrameParallel(t *testing.T) {
	const w, h = 1920, 1080
	src := make([]byte, w*h*4)
	for i := 0; i < w*h; i++ {
		off := i * 4
		src[off] = byte(i)
		src[off+1] = byte(i >> 2)
		src[off+2] = byte(i >> 4)
		src[off+3] = 255
	}
	got := make([]byte, w*h*3/2)
	want := make([]byte, w*h*3/2)
	bgraToNV12Scaled(src, w, h, got, w, h)
	bgraToNV12ScaledRows(src, w, h, want, w, h, 0, h)
	if !bytes.Equal(got, want) {
		t.Fatalf("parallel 1080p bgraToNV12ExactRows diverged from reference")
	}
}

func BenchmarkBGRAToNV12_1440p(b *testing.B) {
	const w, h = 2560, 1440
	src := make([]byte, w*h*4)
	dst := make([]byte, w*h*3/2)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		bgraToNV12Scaled(src, w, h, dst, w, h)
	}
}

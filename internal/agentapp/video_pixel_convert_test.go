package agentapp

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

func TestBGRAToYUV420PExactAndScaledMatchNV12Deinterleaved(t *testing.T) {
	check := func(t *testing.T, srcW, srcH, dstW, dstH int) {
		t.Helper()
		src := make([]byte, srcW*srcH*4)
		for i := 0; i < srcW*srcH; i++ {
			off := i * 4
			src[off] = byte((i * 37) & 0xff)
			src[off+1] = byte((i * 73) & 0xff)
			src[off+2] = byte((i * 151) & 0xff)
			src[off+3] = 255
		}
		nv12 := make([]byte, dstW*dstH*3/2)
		yuv420p := make([]byte, dstW*dstH*3/2)
		bgraToNV12Scaled(src, srcW, srcH, nv12, dstW, dstH)
		bgraToYUV420PScaled(src, srcW, srcH, yuv420p, dstW, dstH)

		ySize := dstW * dstH
		if !bytes.Equal(yuv420p[:ySize], nv12[:ySize]) {
			t.Fatalf("%dx%d->%dx%d Y plane diverged from NV12", srcW, srcH, dstW, dstH)
		}
		halfW := dstW / 2
		halfH := dstH / 2
		uvPlane := halfW * halfH
		uPlane := yuv420p[ySize : ySize+uvPlane]
		vPlane := yuv420p[ySize+uvPlane:]
		uvInterleaved := nv12[ySize:]
		for y := 0; y < halfH; y++ {
			for x := 0; x < halfW; x++ {
				wantU := uvInterleaved[y*dstW+x*2]
				wantV := uvInterleaved[y*dstW+x*2+1]
				if uPlane[y*halfW+x] != wantU || vPlane[y*halfW+x] != wantV {
					t.Fatalf("%dx%d->%dx%d UV(%d,%d) = (%d,%d), want (%d,%d)", srcW, srcH, dstW, dstH, x, y, uPlane[y*halfW+x], vPlane[y*halfW+x], wantU, wantV)
				}
			}
		}
	}
	check(t, 64, 48, 64, 48)
	check(t, 1920, 1080, 1920, 1080)
	check(t, 96, 64, 64, 48)
}

func BenchmarkBGRAToYUV420P_1440p(b *testing.B) {
	const w, h = 2560, 1440
	src := make([]byte, w*h*4)
	dst := make([]byte, w*h*3/2)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		bgraToYUV420PScaled(src, w, h, dst, w, h)
	}
}

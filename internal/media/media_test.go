package media

import (
	"bytes"
	"context"
	"errors"
	"image"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestFallbackBoundaries(t *testing.T) {
	for _, codec := range []Codec{CodecVP8, CodecVP9} {
		if _, err := NewVideoEncoder(EncoderConfig{Codec: codec, Width: 1280, Height: 720, FPS: 60}); !errors.Is(err, ErrNativeUnavailable) {
			t.Fatalf("NewVideoEncoder(%s) err = %v, want ErrNativeUnavailable", codec, err)
		}
		if _, err := NewVideoDecoder(DecoderConfig{Codec: codec, Width: 1280, Height: 720}); !errors.Is(err, ErrNativeUnavailable) {
			t.Fatalf("NewVideoDecoder(%s) err = %v, want ErrNativeUnavailable", codec, err)
		}
	}

	if _, err := NewVideoEncoder(EncoderConfig{
		Codec:         CodecH264,
		Width:         1280,
		Height:        720,
		FPS:           60,
		PreferBackend: "ffmpeg-fallback",
	}); !errors.Is(err, ErrNativeUnavailable) {
		t.Fatalf("PreferBackend=ffmpeg-fallback err = %v, want ErrNativeUnavailable", err)
	}

	if _, err := NewVideoDecoder(DecoderConfig{
		Codec:         CodecHEVC,
		Width:         1280,
		Height:        720,
		PreferBackend: "ffmpeg-fallback",
	}); !errors.Is(err, ErrNativeUnavailable) {
		t.Fatalf("Decoder PreferBackend=ffmpeg-fallback err = %v, want ErrNativeUnavailable", err)
	}

	t.Setenv("DESKPEER_MEDIA_NATIVE", "0")
	if !IsNativeDisabled() {
		t.Fatal("expected IsNativeDisabled() == true when DESKPEER_MEDIA_NATIVE=0")
	}
	if _, err := NewVideoEncoder(EncoderConfig{Codec: CodecH264, Width: 1280, Height: 720}); !errors.Is(err, ErrNativeUnavailable) {
		t.Fatalf("DESKPEER_MEDIA_NATIVE=0 encoder err = %v, want ErrNativeUnavailable", err)
	}
	if _, err := NewVideoDecoder(DecoderConfig{Codec: CodecH264, Width: 1280, Height: 720}); !errors.Is(err, ErrNativeUnavailable) {
		t.Fatalf("DESKPEER_MEDIA_NATIVE=0 decoder err = %v, want ErrNativeUnavailable", err)
	}
}

func TestCPUFrameSurfaceLifecycle(t *testing.T) {
	released := 0
	y := make([]byte, 64*64)
	uv := make([]byte, 64*32)
	rects := []DirtyRect{{X: 4, Y: 8, Width: 16, Height: 16}}
	surf := &CPUFrameSurface{
		Width:     64,
		Height:    64,
		PixelFmt:  PixelFormatNV12,
		PTS:       16 * time.Millisecond,
		Rects:     rects,
		Planes:    [][]byte{y, uv},
		Strides:   []int{64, 64},
		ReleaseFn: func() { released++ },
	}
	w, h := surf.Size()
	if w != 64 || h != 64 {
		t.Fatalf("Size = %dx%d, want 64x64", w, h)
	}
	if surf.Format() != PixelFormatNV12 {
		t.Fatalf("Format = %v, want nv12", surf.Format())
	}
	if surf.Timestamp() != 16*time.Millisecond {
		t.Fatalf("Timestamp = %v, want 16ms", surf.Timestamp())
	}
	if len(surf.DirtyRects()) != 1 || surf.DirtyRects()[0] != rects[0] {
		t.Fatalf("DirtyRects = %+v, want %+v", surf.DirtyRects(), rects)
	}
	if surf.NativeHandle() != 0 {
		t.Fatalf("NativeHandle = %d, want 0", surf.NativeHandle())
	}
	planes, strides, ok := surf.CPUPlanes()
	if !ok || len(planes) != 2 || strides[0] != 64 {
		t.Fatalf("CPUPlanes = (%d, %v, %v), want 2 planes", len(planes), strides, ok)
	}
	surf.Release()
	surf.Release()
	if released != 1 {
		t.Fatalf("ReleaseFn called %d times, want 1", released)
	}
}

func makeTestNV12Frame(w, h int, frameIdx int) *CPUFrameSurface {
	y := make([]byte, w*h)
	uv := make([]byte, w*(h/2))
	luma := byte((40 + frameIdx*25) & 0xff)
	for i := range y {
		y[i] = luma
	}
	for i := range uv {
		uv[i] = 128
	}
	return &CPUFrameSurface{
		Width:    w,
		Height:   h,
		PixelFmt: PixelFormatNV12,
		PTS:      time.Duration(frameIdx) * 16666 * time.Microsecond,
		Rects:    []DirtyRect{{X: 0, Y: 0, Width: int32(w / 2), Height: int32(h / 2)}},
		Planes:   [][]byte{y, uv},
		Strides:  []int{w, w},
	}
}

func TestNativeEncodeDecodeRoundtrip(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("host-specific VideoToolbox roundtrip runs on darwin")
	}
	for _, codec := range []Codec{CodecH264, CodecHEVC} {
		t.Run(string(codec), func(t *testing.T) {
			enc, err := NewVideoEncoder(EncoderConfig{
				Codec:              codec,
				Width:              640,
				Height:             360,
				FPS:                60,
				BitrateBps:         2_500_000,
				LowLatency:         true,
				IntraRefreshFrames: 60,
			})
			if errors.Is(err, ErrNativeUnavailable) {
				t.Skipf("native encoder unavailable for %s: %v", codec, err)
			}
			if err != nil {
				t.Fatalf("NewVideoEncoder(%s) failed: %v", codec, err)
			}
			defer enc.Close()

			dec, err := NewVideoDecoder(DecoderConfig{
				Codec:      codec,
				Width:      640,
				Height:     360,
				LowLatency: true,
			})
			if errors.Is(err, ErrNativeUnavailable) {
				t.Skipf("native decoder unavailable for %s: %v", codec, err)
			}
			if err != nil {
				t.Fatalf("NewVideoDecoder(%s) failed: %v", codec, err)
			}
			defer dec.Close()

			ctx := context.Background()
			startCode := []byte{0x00, 0x00, 0x00, 0x01}

			var decodedCount int
			for i := 0; i < 6; i++ {
				if i == 2 {
					if err := enc.SetBitrate(4_000_000); err != nil {
						t.Fatalf("SetBitrate failed: %v", err)
					}
					if err := enc.SetIntraRefresh(30); err != nil {
						t.Fatalf("SetIntraRefresh(30) failed: %v", err)
					}
					if err := enc.SetIntraRefresh(0); err != nil {
						t.Fatalf("SetIntraRefresh(0) failed: %v", err)
					}
				}
				if i == 4 {
					if err := enc.ForceIDR(); err != nil {
						t.Fatalf("ForceIDR failed: %v", err)
					}
				}
				f := makeTestNV12Frame(640, 360, i)
				pkt, err := enc.Encode(ctx, f)
				f.Release()
				if err != nil {
					t.Fatalf("Encode(%d) failed: %v", i, err)
				}
				if len(pkt.Data) == 0 {
					t.Fatalf("Encode(%d) returned empty packet", i)
				}
				if !bytes.HasPrefix(pkt.Data, startCode) {
					t.Fatalf("Encode(%d) output does not start with Annex-B start code: %x", i, pkt.Data[:min(8, len(pkt.Data))])
				}
				if (i == 0 || i == 4) && !pkt.IsKeyframe {
					t.Fatalf("Encode(%d) expected keyframe", i)
				}

				surfaces, err := dec.Decode(ctx, pkt.Data, pkt.PTS, pkt.IsKeyframe)
				if pkt.Release != nil {
					pkt.Release()
				}
				if err != nil {
					t.Fatalf("Decode(%d) failed: %v", i, err)
				}
				for _, s := range surfaces {
					decodedCount++
					w, h := s.Size()
					if w != 640 || h != 360 {
						t.Fatalf("decoded size = %dx%d, want 640x360", w, h)
					}
					if s.TextureHandle() == 0 {
						t.Fatalf("decoded TextureHandle() == 0, expected IOSurface-backed CVPixelBufferRef")
					}
					if planes, strides, ok := s.CPUPlanes(); !ok || len(planes) < 2 || strides[0] < 640 {
						t.Fatalf("decoded CPUPlanes failed: ok=%v planes=%d strides=%v", ok, len(planes), strides)
					}
					s.Release()
				}
			}
			if decodedCount == 0 {
				t.Fatalf("expected decoded frames > 0 for %s", codec)
			}
			if err := dec.Reset(); err != nil {
				t.Fatalf("Decoder Reset failed: %v", err)
			}
		})
	}
}

func TestHEVCMain444CleanSupportOrFallback(t *testing.T) {
	enc, err := NewVideoEncoder(EncoderConfig{
		Codec:      CodecHEVC,
		Width:      640,
		Height:     360,
		FPS:        60,
		Chroma444:  true,
		LowLatency: true,
	})
	if err != nil {
		if !errors.Is(err, ErrNativeUnavailable) {
			t.Fatalf("unexpected error for HEVC 444: %v", err)
		}
		return
	}
	_ = enc.Close()
}

func TestDisplayAndLockHelpersDoNotPanic(t *testing.T) {
	_, _, _, _ = QueryDisplayPixelSize(0)
	_ = IsScreenLocked()
}

func TestProbeNativeEncoderAndDecoder(t *testing.T) {
	if b, ok := ProbeNativeEncoder(CodecVP8, false); ok || b != "" {
		t.Fatalf("ProbeNativeEncoder(vp8) = (%q, %v), want (\"\", false)", b, ok)
	}
	if b, ok := ProbeNativeDecoder(CodecVP9, false); ok || b != "" {
		t.Fatalf("ProbeNativeDecoder(vp9) = (%q, %v), want (\"\", false)", b, ok)
	}

	if runtime.GOOS == "darwin" {
		if b444, ok444 := ProbeNativeDecoder(CodecH264, true); ok444 || b444 != "" {
			t.Fatalf("ProbeNativeDecoder(h264, 444) = (%q, %v), want (\"\", false)", b444, ok444)
		}
		if av1b444, av1ok444 := ProbeNativeDecoder(CodecAV1, true); av1ok444 || av1b444 != "" {
			t.Fatalf("ProbeNativeDecoder(av1, 444) = (%q, %v), want (\"\", false)", av1b444, av1ok444)
		}
		if av1b, av1ok := ProbeNativeDecoder(CodecAV1, false); av1ok && av1b != "videotoolbox" {
			t.Fatalf("ProbeNativeDecoder(av1) = (%q, %v), want (\"videotoolbox\", true) when HW AV1 decode is supported", av1b, av1ok)
		}
		// HEVC 4:4:4 decoder probe must either report real hardware support or fail cleanly.
		_, _ = ProbeNativeDecoder(CodecHEVC, true)

		b, ok := ProbeNativeEncoder(CodecH264, false)
		if !ok {
			t.Logf("skipping VideoToolbox HW encoder/decoder presence assertions: no hardware VideoToolbox GPU on this macOS host/VM")
		} else {
			if b != "videotoolbox" {
				t.Fatalf("ProbeNativeEncoder(h264) = (%q, %v), want (\"videotoolbox\", true)", b, ok)
			}
			db, dok := ProbeNativeDecoder(CodecH264, false)
			if !dok || db != "videotoolbox" {
				t.Fatalf("ProbeNativeDecoder(h264) = (%q, %v), want (\"videotoolbox\", true)", db, dok)
			}
			eb, eok := ProbeNativeEncoder(CodecHEVC, false)
			if !eok || eb != "videotoolbox" {
				t.Fatalf("ProbeNativeEncoder(hevc) = (%q, %v), want (\"videotoolbox\", true)", eb, eok)
			}
			deb, deok := ProbeNativeDecoder(CodecHEVC, false)
			if !deok || deb != "videotoolbox" {
				t.Fatalf("ProbeNativeDecoder(hevc) = (%q, %v), want (\"videotoolbox\", true)", deb, deok)
			}
		}
	}

	t.Setenv("DESKPEER_MEDIA_NATIVE", "0")
	if b, ok := ProbeNativeEncoder(CodecH264, false); ok || b != "" {
		t.Fatalf("ProbeNativeEncoder(h264) with DESKPEER_MEDIA_NATIVE=0 = (%q, %v), want (\"\", false)", b, ok)
	}
	if b, ok := ProbeNativeDecoder(CodecH264, false); ok || b != "" {
		t.Fatalf("ProbeNativeDecoder(h264) with DESKPEER_MEDIA_NATIVE=0 = (%q, %v), want (\"\", false)", b, ok)
	}
}

func TestDarwinEncoderRejectsInvalidStridesAndConcurrentSurfaceRelease(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("VideoToolbox test runs on darwin")
	}
	enc, err := NewVideoEncoder(EncoderConfig{
		Codec:      CodecH264,
		Width:      64,
		Height:     64,
		FPS:        30,
		BitrateBps: 500_000,
		LowLatency: true,
	})
	if errors.Is(err, ErrNativeUnavailable) {
		t.Skipf("native encoder unavailable: %v", err)
	}
	if err != nil {
		t.Fatalf("NewVideoEncoder: %v", err)
	}
	defer enc.Close()

	bad := &CPUFrameSurface{
		Width:    64,
		Height:   64,
		PixelFmt: PixelFormatBGRA,
		Planes:   [][]byte{make([]byte, 64*64*2)},
		Strides:  []int{64 * 2}, // < 64*4
	}
	if _, err := enc.Encode(context.Background(), bad); err == nil {
		t.Fatal("expected Encode to reject stride < width*4")
	}

	dec, err := NewVideoDecoder(DecoderConfig{Codec: CodecH264, Width: 64, Height: 64, LowLatency: true})
	if errors.Is(err, ErrNativeUnavailable) {
		return
	}
	if err != nil {
		t.Fatalf("NewVideoDecoder: %v", err)
	}
	defer dec.Close()

	good := makeTestNV12Frame(64, 64, 0)
	pkt, err := enc.Encode(context.Background(), good)
	good.Release()
	if err != nil {
		t.Fatalf("Encode good frame: %v", err)
	}
	surfaces, err := dec.Decode(context.Background(), pkt.Data, pkt.PTS, pkt.IsKeyframe)
	if pkt.Release != nil {
		pkt.Release()
	}
	if err != nil || len(surfaces) == 0 {
		t.Fatalf("Decode good frame: len=%d err=%v", len(surfaces), err)
	}
	surf := surfaces[0]
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 20; i++ {
			_ = surf.NativeHandle()
			_ = surf.TextureHandle()
			_, _, _ = surf.CPUPlanes()
		}
	}()
	surf.Release()
	<-done
	surf.Release()
}

func TestWindowsD3D11VAMFTPolicyFlagsPrefilterAndCandidateFallback(t *testing.T) {
	flags := d3d11VADecoderEnumFlags()
	wantBits := []struct {
		name string
		bit  uint32
	}{
		{"SYNCMFT", mftEnumFlagSyncMFT},
		{"ASYNCMFT", mftEnumFlagAsyncMFT},
		{"HARDWARE", mftEnumFlagHardware},
		{"LOCALMFT", mftEnumFlagLocalMFT},
		{"SORTANDFILTER", mftEnumFlagSort},
	}
	for _, tc := range wantBits {
		if flags&tc.bit == 0 {
			t.Fatalf("d3d11VADecoderEnumFlags() = 0x%x, missing %s (0x%x)", flags, tc.name, tc.bit)
		}
	}

	if !d3d11VADecoderUseOutputPrefilter(false) {
		t.Fatal("expected NV12 4:2:0 to keep output prefilter enabled")
	}
	if d3d11VADecoderUseOutputPrefilter(true) {
		t.Fatal("expected 4:4:4 AYUV to relax MFTEnumEx output prefilter")
	}

	devFlags := d3d11DeviceCreateFlagsOrder()
	if len(devFlags) != 2 || devFlags[0] != (d3d11CreateBgraSupport|d3d11CreateVideoSupport) || devFlags[1] != d3d11CreateBgraSupport {
		t.Fatalf("d3d11DeviceCreateFlagsOrder() = %#v, want [BGRA|VIDEO, BGRA]", devFlags)
	}

	// Candidate fallback must continue past earlier failing MFTs and succeed on a later one.
	tried := 0
	got, err := tryMFTCandidates(3, func(idx int) (string, error) {
		tried++
		switch idx {
		case 0:
			return "", errors.New("SET_D3D_MANAGER 0x80004005")
		case 1:
			return "", errors.New("SetInputType 0xc00d36b4")
		default:
			return "CMSH264DecoderMFT", nil
		}
	})
	if err != nil || got != "CMSH264DecoderMFT" || tried != 3 {
		t.Fatalf("tryMFTCandidates = (%q, %v, tried=%d), want (CMSH264DecoderMFT, nil, 3)", got, err, tried)
	}

	// Exhausting all candidates returns ErrNativeUnavailable with every failure detail.
	_, err = tryMFTCandidates(2, func(idx int) (string, error) {
		return "", errors.New("hr=0x800401f0")
	})
	if !errors.Is(err, ErrNativeUnavailable) {
		t.Fatalf("all-failed err = %v, want ErrNativeUnavailable", err)
	}
}

func TestWindowsMediaFoundationGUIDSpecsAndDecodedBindFlags(t *testing.T) {
	cases := []struct {
		name string
		spec mfGUIDSpec
		want string
	}{
		{"MFT_CATEGORY_VIDEO_ENCODER", mftCategoryVideoEncoderSpec, "f79eac7d-e545-4387-bdee-d647d7bde42a"},
		{"MFT_CATEGORY_VIDEO_DECODER", mftCategoryVideoDecoderSpec, "d6c02d4b-6833-45b4-971a-05a4b04bab91"},
		{"CODECAPI_AVEncCommonMaxBitRate", codecAPIMaxBitRateSpec, "9651eae4-39b9-4ebf-85ef-d7f444ec7465"},
		{"CODECAPI_AVLowLatencyMode", codecAPILowLatencyModeSpec, "9c27891a-ed7a-40e1-88e8-b22727a024ee"},
		{"CODECAPI_AVEncMPVDefaultBPictureCount", codecAPIDefaultBPictureCountSpec, "8d390aac-dc5c-4200-b57f-814d04babab2"},
	}
	for _, tc := range cases {
		if got := tc.spec.String(); got != tc.want {
			t.Fatalf("%s GUID = %q, want Microsoft SDK %q", tc.name, got, tc.want)
		}
	}

	if ayuv := d3d11DecodedTextureBindFlagsOrder(100); len(ayuv) != 2 || ayuv[0] != 0x20 || ayuv[1] != 0 {
		t.Fatalf("AYUV decoded BindFlags order = %v, want [0x20 0] (RENDER_TARGET required by CreateVideoProcessorInputView)", ayuv)
	}
	if nv12 := d3d11DecodedTextureBindFlagsOrder(103); len(nv12) != 3 || nv12[0] != 0x28 || nv12[1] != 0x20 || nv12[2] != 0 {
		t.Fatalf("NV12 decoded BindFlags order = %v, want [0x28 0x20 0] with RENDER_TARGET|SHADER_RESOURCE first", nv12)
	}
	if bgra := d3d11DecodedTextureBindFlagsOrder(87); len(bgra) != 3 || bgra[0] != 0x28 || bgra[1] != 0x20 || bgra[2] != 0 {
		t.Fatalf("BGRA decoded BindFlags order = %v, want [0x28 0x20 0]", bgra)
	}

	if runtime.GOOS == "windows" {
		dec, err := NewVideoDecoder(DecoderConfig{Codec: CodecH264, Width: 256, Height: 256, LowLatency: true})
		if dec != nil {
			_ = dec.Close()
		} else if err != nil && strings.Contains(err.Error(), "MFTEnumEx returned 0 candidates") {
			t.Fatalf("Windows built-in H.264 MFT enumeration unexpectedly returned 0 candidates: %v", err)
		}
	}
}

func TestNV12StagingCopyRespectsRowPitchAndValidatesBounds(t *testing.T) {
	const (
		w, h    = 4, 4
		yStride = 6 // padded source Y stride
		uStride = 8 // padded source UV stride
		pitch   = 16
	)
	ySrc := make([]byte, h*yStride)
	for row := 0; row < h; row++ {
		for col := 0; col < w; col++ {
			ySrc[row*yStride+col] = byte(16 + row*10 + col)
		}
	}
	uvH := (h + 1) / 2
	uvSrc := make([]byte, uvH*uStride)
	for row := 0; row < uvH; row++ {
		for col := 0; col < w; col++ {
			uvSrc[row*uStride+col] = byte(128 + row*10 + col)
		}
	}
	dst := make([]byte, pitch*(h+uvH))
	if err := copyNV12ToStaging(dst, pitch, w, h, ySrc, yStride, uvSrc, uStride); err != nil {
		t.Fatalf("copyNV12ToStaging failed: %v", err)
	}
	// Verify Y rows placed at row*pitch and UV rows placed at (h+row)*pitch.
	for row := 0; row < h; row++ {
		for col := 0; col < w; col++ {
			want := byte(16 + row*10 + col)
			if got := dst[row*pitch+col]; got != want {
				t.Fatalf("Y[%d,%d] = %d, want %d", row, col, got, want)
			}
		}
	}
	for row := 0; row < uvH; row++ {
		for col := 0; col < w; col++ {
			want := byte(128 + row*10 + col)
			if got := dst[(h+row)*pitch+col]; got != want {
				t.Fatalf("UV[%d,%d] = %d, want %d", row, col, got, want)
			}
		}
	}
	// Invalid pitch/bounds must return errors instead of panicking.
	if err := copyNV12ToStaging(dst, w-1, w, h, ySrc, yStride, uvSrc, uStride); err == nil {
		t.Fatal("expected error for pitch < width")
	}
	if err := copyNV12ToStaging(dst[:pitch*h], pitch, w, h, ySrc, yStride, uvSrc, uStride); err == nil {
		t.Fatal("expected error for too-small staging dst")
	}
	if err := copyNV12ToStaging(dst, pitch, w, h, ySrc[:w], yStride, uvSrc, uStride); err == nil {
		t.Fatal("expected error for truncated Y plane")
	}
	if err := copyNV12ToStaging(dst, pitch, w, h, ySrc, yStride, uvSrc[:w], uStride); err == nil {
		t.Fatal("expected error for truncated UV plane")
	}
}

func TestMFTOutputQueueFIFONeverDropsIDRAndSurfaceLengthFallback(t *testing.T) {
	var q mftOutputQueue
	// Simulate waitNeedInput draining frame-0 IDR (with VPS+SPS+PPS) and frame-1,
	// followed by waitHaveOutput draining frame-2 during the same Encode call.
	q.Push([]byte{0x00, 0x00, 0x00, 0x01, 0x40}, 10*time.Millisecond, true)
	q.Push([]byte{0x00, 0x00, 0x00, 0x01, 0x02}, 26*time.Millisecond, false)
	q.Push([]byte{0x00, 0x00, 0x00, 0x01, 0x03}, 43*time.Millisecond, false)
	if q.Len() != 3 {
		t.Fatalf("queue len = %d, want 3", q.Len())
	}

	p0, ok := q.Pop()
	if !ok || !p0.isKeyframe || p0.pts != 10*time.Millisecond || p0.data[4] != 0x40 {
		t.Fatalf("pop[0] = (%+v, %v), want frame-0 IDR", p0, ok)
	}
	p1, ok := q.Pop()
	if !ok || p1.isKeyframe || p1.pts != 26*time.Millisecond || p1.data[4] != 0x02 {
		t.Fatalf("pop[1] = (%+v, %v), want frame-1 P-frame", p1, ok)
	}
	p2, ok := q.Pop()
	if !ok || p2.isKeyframe || p2.pts != 43*time.Millisecond || p2.data[4] != 0x03 {
		t.Fatalf("pop[2] = (%+v, %v), want frame-2 P-frame", p2, ok)
	}
	if _, ok := q.Pop(); ok {
		t.Fatal("expected empty queue after draining all packets")
	}

	// Fallback DXGI surface buffer length for SetCurrentLength.
	if got := mfDXGISurfaceBufferLength(1920, 1080, PixelFormatNV12, false); got != 1920*1080*3/2 {
		t.Fatalf("NV12 length = %d, want %d", got, 1920*1080*3/2)
	}
	if got := mfDXGISurfaceBufferLength(1920, 1080, PixelFormatAYUV, true); got != 1920*1080*4 {
		t.Fatalf("AYUV length = %d, want %d", got, 1920*1080*4)
	}
	if got := mfDXGISurfaceBufferLength(1920, 1080, PixelFormatUnknown, false); got != 1920*1080*3/2 {
		t.Fatalf("unknown 4:2:0 fallback length = %d, want %d", got, 1920*1080*3/2)
	}
}

func TestTryMFTCandidatesPreferredTriesD3D11AwareFirstAndFallsThrough(t *testing.T) {
	// Candidate 0 is non-D3D11-aware, candidate 1 is D3D11-aware (fails SET_D3D_MANAGER
	// on wrong Optimus adapter), candidate 2 is D3D11-aware (succeeds).
	var order []int
	got, err := tryMFTCandidatesPreferred(
		3,
		func(idx int) bool { return idx != 0 },
		func(idx int) (string, error) {
			order = append(order, idx)
			if idx == 1 {
				return "", errors.New("SET_D3D_MANAGER 0x887a0001")
			}
			return "IntelQSV_HEVC_MFT", nil
		},
	)
	if err != nil || got != "IntelQSV_HEVC_MFT" {
		t.Fatalf("got (%q, %v), want (IntelQSV_HEVC_MFT, nil)", got, err)
	}
	if len(order) != 2 || order[0] != 1 || order[1] != 2 {
		t.Fatalf("attempt order = %v, want [1 2]", order)
	}

	// If all D3D11-aware candidates fail, fall through to candidate 0.
	order = nil
	got, err = tryMFTCandidatesPreferred(
		3,
		func(idx int) bool { return idx != 0 },
		func(idx int) (string, error) {
			order = append(order, idx)
			if idx != 0 {
				return "", errors.New("SetOutputType 0xc00d36b4")
			}
			return "FallbackHW_MFT", nil
		},
	)
	if err != nil || got != "FallbackHW_MFT" {
		t.Fatalf("fallback got (%q, %v), want (FallbackHW_MFT, nil)", got, err)
	}
	if len(order) != 3 || order[0] != 1 || order[1] != 2 || order[2] != 0 {
		t.Fatalf("fallback order = %v, want [1 2 0]", order)
	}
}

func TestTryMFTCandidatesLazyPreferredActivatesOneAtATimeAndShortCircuits(t *testing.T) {
	// Candidate 0 is non-D3D11-aware, candidate 1 is preferred and succeeds,
	// candidate 2 is preferred and MUST NOT even be activated once candidate 1 wins.
	active := 0
	maxActive := 0
	var activated []int
	var released []int
	got, err := tryMFTCandidatesLazyPreferred(
		3,
		func(idx int) (int, bool, error) {
			active++
			if active > maxActive {
				maxActive = active
			}
			activated = append(activated, idx)
			return idx, idx != 0, nil
		},
		func(idx int, cand int) (string, error) {
			if idx == 1 {
				return "WinnerHW_MFT", nil
			}
			return "", errors.New("unexpected attempt")
		},
		func(idx int, cand int) {
			active--
			released = append(released, idx)
		},
	)
	if err != nil || got != "WinnerHW_MFT" {
		t.Fatalf("got (%q, %v), want (WinnerHW_MFT, nil)", got, err)
	}
	if maxActive != 1 {
		t.Fatalf("max concurrent active MFTs = %d, want 1", maxActive)
	}
	if active != 1 {
		t.Fatalf("final active MFTs (owned winner) = %d, want 1", active)
	}
	if len(activated) != 2 || activated[0] != 0 || activated[1] != 1 {
		t.Fatalf("activated = %v, want [0 1] (candidate 2 must not be activated)", activated)
	}
	if len(released) != 1 || released[0] != 0 {
		t.Fatalf("released = %v, want [0] (deferred candidate 0 must be released before activating 1)", released)
	}

	// When all preferred candidates fail, deferred candidate 0 is re-activated
	// and released cleanly if it also fails (zero leaked activations).
	active, maxActive = 0, 0
	activated, released = nil, nil
	_, err = tryMFTCandidatesLazyPreferred(
		2,
		func(idx int) (int, bool, error) {
			active++
			if active > maxActive {
				maxActive = active
			}
			activated = append(activated, idx)
			return idx, idx == 1, nil
		},
		func(idx int, _ int) (string, error) {
			return "", errors.New("SET_D3D_MANAGER failed")
		},
		func(idx int, _ int) {
			active--
			released = append(released, idx)
		},
	)
	if !errors.Is(err, ErrNativeUnavailable) {
		t.Fatalf("all-fail err = %v, want ErrNativeUnavailable", err)
	}
	if maxActive != 1 || active != 0 {
		t.Fatalf("all-fail active=%d maxActive=%d, want (0, 1)", active, maxActive)
	}
	if len(activated) != 3 || activated[0] != 0 || activated[1] != 1 || activated[2] != 0 {
		t.Fatalf("all-fail activated = %v, want [0 1 0]", activated)
	}
	if len(released) != 3 {
		t.Fatalf("all-fail released count = %d, want 3", len(released))
	}
}

func TestD3D11AcquireFrameClassificationOutputBoundsAndBlackSampling(t *testing.T) {
	// 1. Pre-present / mouse-only acquire before first real present MUST be ignored
	// so bgraTex is never primed with zeroed BGRA(0,0,0,0) -> NV12(16,128,128) pure black.
	copyDesk, emit := classifyD3D11AcquireFrame(false, 0, 0, false, true)
	if copyDesk || emit {
		t.Fatalf("pre-present mouse-only = (copy=%v, emit=%v), want (false, false)", copyDesk, emit)
	}
	// 2. First real desktop present copies and emits.
	copyDesk, emit = classifyD3D11AcquireFrame(false, 12345, 1, false, false)
	if !copyDesk || !emit {
		t.Fatalf("first real present = (copy=%v, emit=%v), want (true, true)", copyDesk, emit)
	}
	// 3. After first frame, cursor-only update (LastPresentTime==0) MUST NOT overwrite bgraTex.
	copyDesk, emit = classifyD3D11AcquireFrame(true, 0, 0, false, true)
	if copyDesk || !emit {
		t.Fatalf("cursor-only update = (copy=%v, emit=%v), want (false, true)", copyDesk, emit)
	}
	// 4. Cursor-only update when hideCursor=true does neither copy nor emit.
	copyDesk, emit = classifyD3D11AcquireFrame(true, 0, 0, true, true)
	if copyDesk || emit {
		t.Fatalf("hidden-cursor update = (copy=%v, emit=%v), want (false, false)", copyDesk, emit)
	}
	// 5. Subsequent real desktop present copies and emits.
	copyDesk, emit = classifyD3D11AcquireFrame(true, 99999, 1, true, false)
	if !copyDesk || !emit {
		t.Fatalf("desktop update = (copy=%v, emit=%v), want (true, true)", copyDesk, emit)
	}

	// Output matching by DesktopCoordinates rather than flat displayIndex.
	outputs := []image.Rectangle{
		image.Rect(0, 0, 1920, 1080),
		image.Rect(1920, 0, 4480, 1440),
	}
	if idx := matchD3D11OutputIndex(outputs, image.Rect(1920, 0, 4480, 1440), 0); idx != 1 {
		t.Fatalf("matchD3D11OutputIndex exact = %d, want 1", idx)
	}
	if idx := matchD3D11OutputIndex(outputs, image.Rect(1920, 0, 3840, 1080), 0); idx != 1 {
		t.Fatalf("matchD3D11OutputIndex origin = %d, want 1", idx)
	}
	if idx := matchD3D11OutputIndex(outputs, image.Rectangle{}, 1); idx != 1 {
		t.Fatalf("matchD3D11OutputIndex displayIndex = %d, want 1", idx)
	}

	// GPU scaling cursor & dirty rects (2560x1440 -> 1920x1080).
	l, top, r, b := scaleD3D11CursorDestRect(1280, 720, 32, 32, 2560, 1440, 1920, 1080)
	if l != 960 || top != 540 || r-l != 24 || b-top != 24 {
		t.Fatalf("scaled cursor rect = (%d,%d,%d,%d), want (960,540,984,564)", l, top, r, b)
	}
	// Edge/negative/off-screen cursor clipping must keep source and destination rects
	// strictly inside bounds (and even-aligned for NV12) so VideoProcessorBlt never
	// returns E_INVALIDARG (0x80070057).
	if sl, st, sr, sb, dl, dt, dr, db, ok := clipD3D11CursorRects(-8, 100, 32, 32, 2560, 1440, 2560, 1440, true); !ok ||
		sl != 8 || st != 0 || sr != 32 || sb != 32 || dl != 0 || dt != 100 || dr != 24 || db != 132 {
		t.Fatalf("negative-left clip = src(%d,%d,%d,%d) dst(%d,%d,%d,%d) ok=%v", sl, st, sr, sb, dl, dt, dr, db, ok)
	}
	if sl, st, sr, sb, dl, dt, dr, db, ok := clipD3D11CursorRects(2555, 1435, 32, 32, 2560, 1440, 2560, 1440, true); !ok ||
		sl < 0 || sr > 32 || sl >= sr || st < 0 || sb > 32 || st >= sb ||
		dl < 0 || dr > 2560 || dl >= dr || dt < 0 || db > 1440 || dt >= db ||
		dl%2 != 0 || dr%2 != 0 || dt%2 != 0 || db%2 != 0 {
		t.Fatalf("bottom-right NV12 clip invalid: src(%d,%d,%d,%d) dst(%d,%d,%d,%d) ok=%v", sl, st, sr, sb, dl, dt, dr, db, ok)
	}
	for _, off := range [][2]int{{2560, 500}, {-32, 500}, {500, 1440}, {500, -32}} {
		if _, _, _, _, _, _, _, _, ok := clipD3D11CursorRects(off[0], off[1], 32, 32, 2560, 1440, 2560, 1440, true); ok {
			t.Fatalf("off-screen cursor (%d,%d) must return visible=false", off[0], off[1])
		}
	}
	scaledRects := scaleD3D11DirtyRects([]DirtyRect{{X: 1280, Y: 720, Width: 1280, Height: 720}}, 2560, 1440, 1920, 1080)
	if len(scaledRects) != 1 || scaledRects[0] != (DirtyRect{X: 960, Y: 540, Width: 960, Height: 540}) {
		t.Fatalf("scaled dirty rects = %+v", scaledRects)
	}

	// NV12 and BGRA black-frame sampling.
	blackNV12 := &CPUFrameSurface{
		Width:    64,
		Height:   64,
		PixelFmt: PixelFormatNV12,
		Planes:   [][]byte{bytes.Repeat([]byte{16}, 64*64), bytes.Repeat([]byte{128}, 64*32)},
		Strides:  []int{64, 64},
	}
	if isBlack, ok := IsSurfaceMostlyBlack(blackNV12); !ok || !isBlack {
		t.Fatalf("IsSurfaceMostlyBlack(blackNV12) = (%v, %v), want (true, true)", isBlack, ok)
	}
	brightNV12 := makeTestNV12Frame(64, 64, 2) // luma = 90
	if isBlack, ok := IsSurfaceMostlyBlack(brightNV12); !ok || isBlack {
		t.Fatalf("IsSurfaceMostlyBlack(brightNV12) = (%v, %v), want (false, true)", isBlack, ok)
	}
}

func TestMFAsyncBackoffVideoProcessorFPSAndDecodedSlotPool(t *testing.T) {
	// Async MFT polling must yield immediately for fast HW completions before
	// sleeping 500us, and keep need-input grace <= 1ms for 120fps (8.33ms budget).
	for i := 0; i < mfAsyncPollYieldSpins; i++ {
		if got := mfAsyncPollBackoff(i); got != 0 {
			t.Fatalf("mfAsyncPollBackoff(%d) = %v, want 0 (yield)", i, got)
		}
	}
	if got := mfAsyncPollBackoff(mfAsyncPollYieldSpins); got != mfAsyncPollSleep || got > time.Millisecond {
		t.Fatalf("mfAsyncPollBackoff(%d) = %v, want %v (<=1ms)", mfAsyncPollYieldSpins, got, mfAsyncPollSleep)
	}
	if mfAsyncNeedInputOutputGrace <= 0 || mfAsyncNeedInputOutputGrace > time.Millisecond {
		t.Fatalf("mfAsyncNeedInputOutputGrace = %v, want (0, 1ms]", mfAsyncNeedInputOutputGrace)
	}

	// D3D11 VideoProcessor FPS normalization must preserve 120/144fps instead of hardcoding 60.
	if got := d3d11VideoProcessorFPS(0); got != 60 {
		t.Fatalf("d3d11VideoProcessorFPS(0) = %d, want 60", got)
	}
	if got := d3d11VideoProcessorFPS(120); got != 120 {
		t.Fatalf("d3d11VideoProcessorFPS(120) = %d, want 120", got)
	}
	if got := d3d11VideoProcessorFPS(144); got != 144 {
		t.Fatalf("d3d11VideoProcessorFPS(144) = %d, want 144", got)
	}
	if got := d3d11VideoProcessorFPS(500); got != 240 {
		t.Fatalf("d3d11VideoProcessorFPS(500) = %d, want 240", got)
	}

	// Decoded surface texture pool must reuse slots without reallocating on steady
	// frames, fall back cleanly when exhausted, and release old textures on resize.
	var pool decodedSlotPool[int]
	nextID := 0
	var released []int
	alloc := func() (int, error) {
		nextID++
		return nextID, nil
	}
	release := func(id int) {
		released = append(released, id)
	}

	if err := pool.ensure(1920, 1080, 1, 3, alloc, release); err != nil {
		t.Fatalf("ensure(1920x1080) err = %v", err)
	}
	if nextID != 3 {
		t.Fatalf("initial alloc count = %d, want 3", nextID)
	}
	// Repeating ensure with unchanged dimensions/format must not reallocate.
	if err := pool.ensure(1920, 1080, 1, 3, alloc, release); err != nil {
		t.Fatalf("repeat ensure err = %v", err)
	}
	if nextID != 3 || len(released) != 0 {
		t.Fatalf("repeat ensure alloc=%d released=%d, want (3, 0)", nextID, len(released))
	}

	id1, rel1, ok := pool.acquire()
	if !ok || id1 != 1 {
		t.Fatalf("acquire #1 = (%d, %v), want (1, true)", id1, ok)
	}
	id2, rel2, ok := pool.acquire()
	if !ok || id2 != 2 {
		t.Fatalf("acquire #2 = (%d, %v), want (2, true)", id2, ok)
	}
	id3, rel3, ok := pool.acquire()
	if !ok || id3 != 3 {
		t.Fatalf("acquire #3 = (%d, %v), want (3, true)", id3, ok)
	}
	if _, _, ok := pool.acquire(); ok {
		t.Fatal("expected acquire #4 to report exhausted (false)")
	}

	// Releasing slot 2 makes it immediately reusable with zero new allocations.
	rel2()
	idReuse, relReuse, ok := pool.acquire()
	if !ok || idReuse != 2 {
		t.Fatalf("reuse acquire = (%d, %v), want (2, true)", idReuse, ok)
	}
	if nextID != 3 {
		t.Fatalf("alloc count after reuse = %d, want 3", nextID)
	}

	// Resize releases all 3 old pool slots and allocates 3 new ones; releasing an
	// already-checked-out old slot afterwards must remain safe.
	if err := pool.ensure(2560, 1440, 1, 3, alloc, release); err != nil {
		t.Fatalf("resize ensure err = %v", err)
	}
	if len(released) != 3 || nextID != 6 {
		t.Fatalf("after resize released=%d alloc=%d, want (3, 6)", len(released), nextID)
	}
	rel1()
	rel3()
	relReuse()

	pool.clear(release)
	if len(released) != 6 {
		t.Fatalf("after clear released=%d, want 6", len(released))
	}
}

func TestNVENCBufferFormatPolicyAndCompatibility(t *testing.T) {
	// Zero-copy 4:4:4 tries AYUV first (matching D3D11CaptureStream) then ARGB.
	sameGPU := nvencBufferFormatCandidatesForSession(true, false)
	if len(sameGPU) != 2 || sameGPU[0] != nvencBufFmtAYUVPolicy || sameGPU[1] != nvencBufFmtARGBPolicy {
		t.Fatalf("same-GPU 4:4:4 candidates = %#x, want [AYUV ARGB]", sameGPU)
	}
	// Optimus cross-adapter 4:4:4 prefers ARGB (DXGI BGRA) first to skip CPU YUV math.
	optimus := nvencBufferFormatCandidatesForSession(true, true)
	if len(optimus) != 2 || optimus[0] != nvencBufFmtARGBPolicy || optimus[1] != nvencBufFmtAYUVPolicy {
		t.Fatalf("optimus 4:4:4 candidates = %#x, want [ARGB AYUV]", optimus)
	}
	// 4:2:0 always picks NV12 regardless of preferBGRA.
	nv12 := nvencBufferFormatCandidatesForSession(false, true)
	if len(nv12) != 1 || nv12[0] != nvencBufFmtNV12Policy {
		t.Fatalf("4:2:0 candidates = %#x, want [NV12]", nv12)
	}

	// Register validation rejects mismatched input formats rather than feeding
	// AYUV to an ARGB session or BGRA to an AYUV session.
	if fmtCode, ok := nvencRegisterBufferFormat(nvencBufFmtARGBPolicy, PixelFormatBGRA); !ok || fmtCode != nvencBufFmtARGBPolicy {
		t.Fatalf("ARGB+BGRA = (0x%x, %v), want (0x%x, true)", fmtCode, ok, nvencBufFmtARGBPolicy)
	}
	if _, ok := nvencRegisterBufferFormat(nvencBufFmtARGBPolicy, PixelFormatAYUV); ok {
		t.Fatal("expected ARGB session to reject AYUV input surface")
	}
	if _, ok := nvencRegisterBufferFormat(nvencBufFmtAYUVPolicy, PixelFormatBGRA); ok {
		t.Fatal("expected AYUV session to reject BGRA input surface")
	}
	if pf := nvencPreferredCPUFormat(nvencBufFmtARGBPolicy); pf != PixelFormatBGRA {
		t.Fatalf("nvencPreferredCPUFormat(ARGB) = %v, want BGRA", pf)
	}
	if pf := nvencPreferredCPUFormat(nvencBufFmtAYUVPolicy); pf != PixelFormatAYUV {
		t.Fatalf("nvencPreferredCPUFormat(AYUV) = %v, want AYUV", pf)
	}
}

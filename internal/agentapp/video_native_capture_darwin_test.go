//go:build darwin

package agentapp

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/protocol"
)

type fakeDarwinLockedStream struct {
	frameSize int
	calls     atomic.Int32
	closed    atomic.Bool
}

func (f *fakeDarwinLockedStream) ReadFrame(buf []byte, _ int) (bool, error) {
	if len(buf) < f.frameSize {
		return false, errors.New("buffer too small")
	}
	n := f.calls.Add(1)
	buf[0] = byte(n)
	buf[f.frameSize-1] = 0xAB
	return true, nil
}

func (f *fakeDarwinLockedStream) FrameSize() int { return f.frameSize }
func (f *fakeDarwinLockedStream) Close() error {
	f.closed.Store(true)
	return nil
}

func TestRunNativeMediaVideoRunChecksProbeBeforeOpeningCapture(t *testing.T) {
	origProbe := probeNativeVideoEncoderFn
	origOpen := openNativeVideoCaptureSourceFn
	t.Cleanup(func() {
		probeNativeVideoEncoderFn = origProbe
		openNativeVideoCaptureSourceFn = origOpen
	})

	probeCalled := false
	openCalled := false
	probeNativeVideoEncoderFn = func(codec media.Codec, chroma444 bool) (string, bool) {
		probeCalled = true
		if codec != media.CodecAV1 {
			t.Fatalf("unexpected probed codec %q", codec)
		}
		return "", false
	}
	openNativeVideoCaptureSourceFn = func(context.Context, capture.Monitor, int, int, int, bool, bool) (nativeVideoCaptureSource, error) {
		openCalled = true
		return nil, errVideoCaptureTransient
	}

	s := &liveSession{}
	err := s.runNativeMediaVideoRun(
		context.Background(),
		protocol.VideoCodecAV1,
		capture.Monitor{ID: 0},
		1280, 720, 60, 8_000_000,
		false, false, false, 0,
		videoEncoderFingerprint{},
		nil, nil,
	)
	if !probeCalled {
		t.Fatal("expected ProbeNativeEncoder to be called before opening capture")
	}
	if openCalled {
		t.Fatal("openNativeVideoCaptureSource was called despite ProbeNativeEncoder returning unavailable")
	}
	if !errors.Is(err, errNativePipelineFallback) {
		t.Fatalf("runNativeMediaVideoRun(AV1) err = %v, want errNativePipelineFallback", err)
	}
}

func TestOpenNativeVideoCaptureSourceSupportsLockedScreenBGRAAndUnlockTransition(t *testing.T) {
	origLocked := darwinNativeScreenLockedFn
	origStart := startLockedDarwinNativeStreamFn
	t.Cleanup(func() {
		darwinNativeScreenLockedFn = origLocked
		startLockedDarwinNativeStreamFn = origStart
	})

	var locked atomic.Bool
	locked.Store(true)
	darwinNativeScreenLockedFn = locked.Load

	fakeStream := &fakeDarwinLockedStream{frameSize: 128 * 64 * 4}
	startLockedDarwinNativeStreamFn = func(_ context.Context, _ int, w, h, _ int) (darwinLockedFrameStream, int, int, error) {
		return fakeStream, 128, 64, nil
	}

	// Works for both chroma444=false and chroma444=true when screen is locked.
	for _, chroma444 := range []bool{false, true} {
		locked.Store(true)
		src, err := openNativeVideoCaptureSource(context.Background(), capture.Monitor{ID: 0}, 128, 64, 60, chroma444, false)
		if err != nil {
			t.Fatalf("openNativeVideoCaptureSource(locked, chroma444=%v) err = %v", chroma444, err)
		}
		if src.Backend() != "cgdisplay" {
			t.Fatalf("locked native capture backend = %q, want cgdisplay", src.Backend())
		}
		if !isPollingCapture(src) {
			t.Fatal("locked native capture source must report IsPollingCapture()=true to avoid 60fps synthetic repeats")
		}
		surf, err := src.ReadSurface(context.Background(), 20)
		if err != nil || surf == nil {
			t.Fatalf("ReadSurface(locked) = (%v, %v), want non-nil surface", surf, err)
		}
		if surf.Format() != media.PixelFormatBGRA {
			t.Fatalf("surface format = %v, want BGRA", surf.Format())
		}
		w, h := surf.Size()
		if w != 128 || h != 64 {
			t.Fatalf("surface size = %dx%d, want 128x64", w, h)
		}
		planes, strides, ok := surf.CPUPlanes()
		if !ok || len(planes) != 1 || strides[0] != 128*4 {
			t.Fatalf("invalid CPUPlanes: ok=%v planes=%d strides=%v", ok, len(planes), strides)
		}

		// Simulate screen unlock: after lockMonitor 250ms debounce, ReadSurface
		// returns errVideoCaptureTransient so rtpVideoLoop transitions to SCK.
		lockedSrc := src.(*lockedDarwinNativeCaptureSource)
		lockedSrc.lockMonitor.lastCheck = time.Now().Add(-time.Second)
		locked.Store(false)
		_, err = src.ReadSurface(context.Background(), 20)
		if !errors.Is(err, errVideoCaptureTransient) {
			t.Fatalf("ReadSurface after unlock err = %v, want errVideoCaptureTransient", err)
		}
		_ = src.Close()
	}

	// Verify real macOS VideoToolbox encodes a BGRA CPUFrameSurface for H.264
	// and HEVC (both 4:2:0 and 4:4:4) when hardware VideoToolbox is available.
	for _, tc := range []struct {
		codec     media.Codec
		chroma444 bool
	}{
		{media.CodecH264, false},
		{media.CodecHEVC, false},
		{media.CodecHEVC, true},
	} {
		enc, err := media.NewVideoEncoder(media.EncoderConfig{
			Codec:      tc.codec,
			Width:      256,
			Height:     128,
			FPS:        30,
			BitrateBps: 2_000_000,
			Chroma444:  tc.chroma444,
			LowLatency: true,
		})
		if errors.Is(err, media.ErrNativeUnavailable) {
			continue
		}
		if err != nil {
			t.Fatalf("NewVideoEncoder(%s, 444=%v): %v", tc.codec, tc.chroma444, err)
		}
		bgra := make([]byte, 256*128*4)
		for i := 0; i < len(bgra); i += 4 {
			bgra[i], bgra[i+1], bgra[i+2], bgra[i+3] = 0x20, 0x60, 0xA0, 0xFF
		}
		surf := &media.CPUFrameSurface{
			Width:    256,
			Height:   128,
			PixelFmt: media.PixelFormatBGRA,
			PTS:      time.Millisecond,
			Planes:   [][]byte{bgra},
			Strides:  []int{256 * 4},
		}
		pkt, err := enc.Encode(context.Background(), surf)
		if pkt.Release != nil {
			pkt.Release()
		}
		_ = enc.Close()
		if err != nil || len(pkt.Data) == 0 {
			t.Fatalf("VideoToolbox Encode(BGRA, %s, 444=%v) = (len=%d, err=%v)", tc.codec, tc.chroma444, len(pkt.Data), err)
		}
	}
}

func TestSwitchToCPUKeepsZeroCopyStreamWhenCPUStreamFailsToOpen(t *testing.T) {
	orig := openDarwinSCKEntryFn
	t.Cleanup(func() { openDarwinSCKEntryFn = orig })

	zeroCopyStream := &fakeDarwinLockedStream{frameSize: 640 * 480 * 4}
	src := &sckNativeCaptureSource{
		entry:     &cachedDarwinStream{stream: zeroCopyStream, width: 640, height: 480},
		monitorID: 0,
		fps:       60,
		chroma444: true,
	}
	src.zeroCopy.Store(true)
	openDarwinSCKEntryFn = func(context.Context, int, int, int, int, bool, bool, bool) (*cachedDarwinStream, error) {
		return nil, errors.New("screen capture unavailable")
	}

	if src.SwitchToCPU() {
		t.Fatal("SwitchToCPU() = true, want false when the CPU stream cannot open")
	}
	if !src.zeroCopy.Load() {
		t.Fatal("zero-copy must stay enabled; clearing it leaves ReadSurface polling an empty CPU buffer (permanent 0 fps)")
	}
	if src.entry == nil || src.entry.stream != zeroCopyStream {
		t.Fatal("zero-copy entry must not be replaced on a failed switch")
	}
	if zeroCopyStream.closed.Load() {
		t.Fatal("live zero-copy stream must not be closed on a failed switch")
	}

	// A later retry must still be possible after the transient failure.
	openDarwinSCKEntryFn = func(context.Context, int, int, int, int, bool, bool, bool) (*cachedDarwinStream, error) {
		return &cachedDarwinStream{stream: &fakeDarwinLockedStream{frameSize: 640 * 480 * 3 / 2}, width: 640, height: 480}, nil
	}
	if !src.SwitchToCPU() {
		t.Fatal("SwitchToCPU() = false on retry, want true")
	}
}

func TestSwitchToCPUReplacesZeroCopyStreamOnlyAfterCPUStreamOpens(t *testing.T) {
	orig := openDarwinSCKEntryFn
	t.Cleanup(func() { openDarwinSCKEntryFn = orig })

	zeroCopyStream := &fakeDarwinLockedStream{frameSize: 640 * 480 * 4}
	cpuStream := &fakeDarwinLockedStream{frameSize: 640 * 480 * 3 / 2}
	src := &sckNativeCaptureSource{
		entry:     &cachedDarwinStream{stream: zeroCopyStream, width: 640, height: 480},
		monitorID: 0,
		fps:       60,
		chroma444: false,
	}
	src.zeroCopy.Store(true)
	openDarwinSCKEntryFn = func(context.Context, int, int, int, int, bool, bool, bool) (*cachedDarwinStream, error) {
		return &cachedDarwinStream{stream: cpuStream, width: 640, height: 480}, nil
	}

	if !src.SwitchToCPU() {
		t.Fatal("SwitchToCPU() = false, want true when the CPU stream opens")
	}
	if src.zeroCopy.Load() {
		t.Fatal("zero-copy must be disabled after a successful switch")
	}
	if src.entry == nil || src.entry.stream != cpuStream {
		t.Fatal("entry was not replaced with the CPU stream")
	}
	if !zeroCopyStream.closed.Load() {
		t.Fatal("old zero-copy stream must be closed after a successful switch")
	}
	if len(src.slotPool.slots) != 3 || src.slotPool.size != cpuStream.frameSize {
		t.Fatalf("slot pool = %d slots × %d bytes, want 3 × %d", len(src.slotPool.slots), src.slotPool.size, cpuStream.frameSize)
	}
}

type fakeDarwinZeroCopyStream struct {
	fakeDarwinLockedStream
}

func (f *fakeDarwinZeroCopyStream) ReadPixelBuffer(_ int) (uintptr, bool, int, int, bool, error) {
	return 0, false, 0, 0, false, errors.New("zero-copy stream closed")
}

func TestSwitchToCPUIsRaceFreeWithConcurrentReadSurface(t *testing.T) {
	orig := openDarwinSCKEntryFn
	t.Cleanup(func() { openDarwinSCKEntryFn = orig })

	zc := &fakeDarwinZeroCopyStream{fakeDarwinLockedStream: fakeDarwinLockedStream{frameSize: 64 * 64 * 4}}
	src := &sckNativeCaptureSource{
		entry:       &cachedDarwinStream{stream: zc, width: 64, height: 64},
		monitorID:   0,
		fps:         60,
		chroma444:   false,
		lockMonitor: darwinLockMonitor{primed: true},
	}
	src.zeroCopy.Store(true)
	openDarwinSCKEntryFn = func(context.Context, int, int, int, int, bool, bool, bool) (*cachedDarwinStream, error) {
		return &cachedDarwinStream{stream: &fakeDarwinLockedStream{frameSize: 64 * 64 * 3 / 2}, width: 64, height: 64}, nil
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 200; i++ {
			_, _ = src.ReadSurface(context.Background(), 0)
		}
	}()
	if !src.SwitchToCPU() {
		t.Fatal("SwitchToCPU() = false, want true")
	}
	<-done

	// Reads started before the switch must never tear the entry interface or
	// panic; after the switch every read is served by the CPU stream.
	if _, err := src.ReadSurface(context.Background(), 0); err != nil {
		t.Fatalf("ReadSurface after switch: %v", err)
	}
}

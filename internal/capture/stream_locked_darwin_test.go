//go:build darwin && cgo

package capture

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestLockedDisplayStreamReadFrameDoesNotBlockOnSlowCapture(t *testing.T) {
	var calls atomic.Int32
	stream, err := startLockedDisplayStreamWithCaptureFn(64, 64, 30, 500*time.Millisecond, func(out []byte) bool {
		n := calls.Add(1)
		if n > 1 {
			// Simulate WindowServer throttling CGDisplayCreateImage to ~3 fps (300ms/call).
			time.Sleep(300 * time.Millisecond)
		}
		for i := range out {
			out[i] = byte(n)
		}
		return true
	})
	if err != nil {
		t.Fatalf("startLockedDisplayStreamWithCaptureFn: %v", err)
	}
	defer func() { _ = stream.Close() }()

	if want := 64 * 64 * 3 / 2; stream.FrameSize() != want {
		t.Fatalf("FrameSize() = %d, want %d (yuv420p)", stream.FrameSize(), want)
	}

	buf := make([]byte, stream.FrameSize())
	got, err := stream.ReadFrame(buf, 50)
	if err != nil || !got || buf[0] != 1 {
		t.Fatalf("initial ReadFrame = (got=%v, err=%v, b0=%d), want (true, nil, 1)", got, err, buf[0])
	}

	// Next ReadFrame with 30ms timeout must return promptly even while the
	// background producer is blocked inside a 300ms CGDisplayCreateImage call.
	start := time.Now()
	got, err = stream.ReadFrame(buf, 30)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("ReadFrame during slow capture returned err: %v", err)
	}
	if got {
		t.Fatalf("expected timeout without new frame during 300ms slow capture")
	}
	if elapsed > 120*time.Millisecond {
		t.Fatalf("ReadFrame blocked on slow capture for %s (want ~30ms)", elapsed)
	}

	// Non-blocking peek (timeoutMs <= 0) must return immediately without creating a timer.
	peekStart := time.Now()
	got, err = stream.ReadFrame(buf, 0)
	peekElapsed := time.Since(peekStart)
	if err != nil || got {
		t.Fatalf("ReadFrame(0) during slow capture = (got=%v, err=%v), want (false, nil)", got, err)
	}
	if peekElapsed > 5*time.Millisecond {
		t.Fatalf("ReadFrame(0) slept for %s, want immediate non-blocking return", peekElapsed)
	}
}

func TestLockedDisplayStreamToleratesTransientMissesAndFailsWhenPersistent(t *testing.T) {
	var calls atomic.Int32
	stream, err := startLockedDisplayStreamWithCaptureFn(32, 32, 60, 120*time.Millisecond, func(out []byte) bool {
		n := calls.Add(1)
		if n == 1 {
			out[0] = 42
			return true
		}
		// 2 transient misses then recover.
		if n <= 3 {
			return false
		}
		if n == 4 {
			out[0] = 99
			return true
		}
		// Persistent failure thereafter.
		return false
	})
	if err != nil {
		t.Fatalf("startLockedDisplayStreamWithCaptureFn: %v", err)
	}
	defer func() { _ = stream.Close() }()

	buf := make([]byte, stream.FrameSize())
	if got, err := stream.ReadFrame(buf, 50); err != nil || !got || buf[0] != 42 {
		t.Fatalf("frame 1 = (%v, %v, %d)", got, err, buf[0])
	}

	// Wait for recovery frame (99) after 2 transient misses.
	sawRecovered := false
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		got, err := stream.ReadFrame(buf, 40)
		if err != nil {
			t.Fatalf("transient misses should not fail stream: %v", err)
		}
		if got && buf[0] == 99 {
			sawRecovered = true
			break
		}
	}
	if !sawRecovered {
		t.Fatal("did not receive recovered frame after transient misses")
	}

	// Persistent failure past missLimit (120ms) must surface an error.
	deadline = time.Now().Add(time.Second)
	var gotErr error
	for time.Now().Before(deadline) {
		_, err := stream.ReadFrame(buf, 40)
		if err != nil {
			gotErr = err
			break
		}
	}
	if gotErr == nil {
		t.Fatal("expected error after persistent capture misses")
	}
}

func TestLockedDisplayStreamCaptureLoopKeepsTargetCadenceWithSlowCapture(t *testing.T) {
	const (
		fps          = 50
		captureDelay = 15 * time.Millisecond
		runFor       = 600 * time.Millisecond
	)
	base := time.Unix(1_700_000_000, 0)
	now := base
	var calls atomic.Int32
	captureFn := func(out []byte) bool {
		n := calls.Add(1)
		if n > 1 {
			now = now.Add(captureDelay)
		}
		out[0] = byte(n)
		return true
	}
	stream, err := startLockedDisplayStreamWithScheduler(
		16, 16, fps, 16*16*3/2, 500*time.Millisecond, captureFn,
		lockedCaptureScheduler{
			now: func() time.Time { return now },
			wait: func(d time.Duration, stopCh <-chan struct{}) bool {
				select {
				case <-stopCh:
					return false
				default:
				}
				if now.Add(d).After(base.Add(runFor)) {
					return false
				}
				now = now.Add(d)
				return true
			},
		},
	)
	if err != nil {
		t.Fatalf("startLockedDisplayStreamWithScheduler: %v", err)
	}
	select {
	case <-stream.doneCh:
	case <-time.After(2 * time.Second):
		_ = stream.Close()
		t.Fatal("locked capture loop did not finish within virtual run")
	}
	_ = stream.Close()

	// Fixed 20ms slots let 15ms captures start every 20ms: 31 snapshots
	// including the initial probe in 600ms of virtual time. The old
	// "sleep interval after capture" loop took 35ms per frame (~17 snapshots)
	// and fails this threshold without depending on CI wall-clock jitter.
	if got := calls.Load(); got < 29 {
		t.Fatalf("locked capture produced %d snapshots in %s, want >= 29 (fixed-rate ~%d fps cadence)", got, runFor, fps)
	}
}

func TestCaptureLockedYUV420PFrameConvertsViaVImage(t *testing.T) {
	const w, h = 640, 360
	bgra := make([]byte, w*h*4)
	yuv := make([]byte, w*h*3/2)
	start := time.Now()
	ok := captureLockedYUV420PFrame(0, w, h, bgra, yuv)
	elapsed := time.Since(start)
	if !ok {
		t.Skip("CGDisplayCreateImage unavailable in this headless/unpermitted environment")
	}
	t.Logf("captureLockedYUV420PFrame(640x360) succeeded in %s", elapsed)
	nonZero := false
	for _, b := range yuv[:w*h] {
		if b != 0 && b != 16 {
			nonZero = true
			break
		}
	}
	if !nonZero {
		t.Fatal("expected non-blank Y plane from captureLockedYUV420PFrame")
	}
}

func TestLockedDisplayStreamBGRAFrameSizeAndDelivery(t *testing.T) {
	const w, h = 64, 32
	frameSize := w * h * 4
	var calls int
	stream, err := startLockedDisplayStreamWithFrameSize(w, h, 30, frameSize, 200*time.Millisecond, func(out []byte) bool {
		if len(out) != frameSize {
			return false
		}
		calls++
		out[0] = byte(calls)
		out[frameSize-1] = 0xff
		return true
	})
	if err != nil {
		t.Fatalf("startLockedDisplayStreamWithFrameSize(BGRA): %v", err)
	}
	defer stream.Close()

	if stream.FrameSize() != frameSize {
		t.Fatalf("BGRA FrameSize() = %d, want %d", stream.FrameSize(), frameSize)
	}
	buf := make([]byte, frameSize)
	got, err := stream.ReadFrame(buf, 50)
	if err != nil || !got {
		t.Fatalf("ReadFrame(BGRA) = (%v, %v), want (true, nil)", got, err)
	}
	if buf[0] != 1 || buf[frameSize-1] != 0xff {
		t.Fatalf("unexpected BGRA frame bytes: first=%d last=0x%x", buf[0], buf[frameSize-1])
	}
}

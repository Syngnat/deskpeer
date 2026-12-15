package media

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestMonotonicEncoderPTS(t *testing.T) {
	var tracker monotonicEncoderPTS
	epoch := time.Duration(1_797_290_000_000_000_000)

	// Frame 0 re-bases 57-year Unix epoch to 0.
	got0 := tracker.next(epoch, 60)
	if got0 != 0 {
		t.Fatalf("frame 0 PTS = %v, want 0", got0)
	}

	// Duplicate repeat timestamps must strictly increase by 1/fps.
	step60 := time.Second / 60
	got1 := tracker.next(epoch, 60)
	if got1 != step60 {
		t.Fatalf("duplicate frame 1 PTS = %v, want %v", got1, step60)
	}
	got2 := tracker.next(epoch, 60)
	if got2 != 2*step60 {
		t.Fatalf("duplicate frame 2 PTS = %v, want %v", got2, 2*step60)
	}

	// Backward clock jump must still advance monotonically by 1/fps.
	got3 := tracker.next(epoch-50*time.Millisecond, 60)
	if got3 != 3*step60 {
		t.Fatalf("backward jump PTS = %v, want %v", got3, 3*step60)
	}

	// Healthy forward delta (<= 2s) is preserved relative to previous output.
	got4 := tracker.next(epoch-30*time.Millisecond, 60)
	if got4 != 3*step60+20*time.Millisecond {
		t.Fatalf("normal delta PTS = %v, want %v", got4, 3*step60+20*time.Millisecond)
	}

	// Giant wall-clock step (> 2s) is clamped to 1/fps instead of stalling VBV.
	got5 := tracker.next(epoch+10*time.Second, 60)
	if got5 != got4+step60 {
		t.Fatalf("large jump PTS = %v, want %v", got5, got4+step60)
	}
}

func TestMFEncoderSampleTimeAndDuration100ns(t *testing.T) {
	if got := mfEncoderSampleTime100ns(0, 60); got != 0 {
		t.Fatalf("frame 0 sample time = %d, want 0", got)
	}
	if got := mfEncoderSampleTime100ns(60, 60); got != 10_000_000 {
		t.Fatalf("frame 60 sample time at 60fps = %d, want 10000000 (1s exact)", got)
	}
	if got := mfEncoderSampleDuration100ns(60); got != 166_666 {
		t.Fatalf("60fps duration = %d, want 166666", got)
	}
	if got := mfEncoderSampleDuration100ns(120); got != 83_333 {
		t.Fatalf("120fps duration = %d, want 83333", got)
	}
	// Strictly increasing across 120 frames at 60fps and 120fps.
	for _, fps := range []int{0, 30, 60, 120} {
		prev := mfEncoderSampleTime100ns(0, fps)
		for idx := uint64(1); idx <= 120; idx++ {
			cur := mfEncoderSampleTime100ns(idx, fps)
			if cur <= prev {
				t.Fatalf("fps=%d frame %d sample time %d <= prev %d", fps, idx, cur, prev)
			}
			prev = cur
		}
	}
}

func TestMFAsyncHaveOutputWaitTimeout(t *testing.T) {
	// With no pre-issued NeedInput credits, preserve caller's full timeout.
	if got := mfAsyncHaveOutputWaitTimeout(50*time.Millisecond, 0); got != 50*time.Millisecond {
		t.Fatalf("pendingNeedInput=0 got %v, want 50ms", got)
	}
	// With pre-issued NeedInput credits, cap long 50ms/20ms timeouts so async
	// MFTs cannot stall 50ms/frame (~13 fps) on buffered/skipped frames.
	if got := mfAsyncHaveOutputWaitTimeout(50*time.Millisecond, 1); got != mfAsyncPendingNeedInputWait {
		t.Fatalf("pendingNeedInput=1 timeout=50ms got %v, want %v", got, mfAsyncPendingNeedInputWait)
	}
	if got := mfAsyncHaveOutputWaitTimeout(20*time.Millisecond, 2); got != mfAsyncPendingNeedInputWait {
		t.Fatalf("pendingNeedInput=2 timeout=20ms got %v, want %v", got, mfAsyncPendingNeedInputWait)
	}
	// Never extend a caller timeout already shorter than mfAsyncPendingNeedInputWait.
	if got := mfAsyncHaveOutputWaitTimeout(2*time.Millisecond, 1); got != 2*time.Millisecond {
		t.Fatalf("pendingNeedInput=1 timeout=2ms got %v, want 2ms", got)
	}
}

func TestMFEncoderOutputWaitTimeout(t *testing.T) {
	if got := mfEncoderOutputWaitTimeout(60, false); got != 50*time.Millisecond {
		t.Fatalf("cold start timeout = %v, want 50ms", got)
	}
	if got := mfEncoderOutputWaitTimeout(60, true); got != time.Second/60 {
		t.Fatalf("60fps steady timeout = %v, want %v", got, time.Second/60)
	}
	if got := mfEncoderOutputWaitTimeout(120, true); got != 12*time.Millisecond {
		t.Fatalf("120fps steady timeout = %v, want 12ms", got)
	}
	if got := mfEncoderOutputWaitTimeout(24, true); got != 25*time.Millisecond {
		t.Fatalf("24fps steady timeout = %v, want 25ms", got)
	}
}

func TestCodecAPIQualityVsSpeedGUID(t *testing.T) {
	// Verified against Windows SDK codecapi.h: CODECAPI_AVEncCommonQualityVsSpeed.
	const want = "98332df8-03cd-476b-89fa-3f9e442dec9f"
	if got := codecAPIQualityVsSpeedSpec.String(); got != want {
		t.Fatalf("codecAPIQualityVsSpeedSpec = %q, want %q", got, want)
	}
}

func TestWindowsNativeEncoderCadenceWiring(t *testing.T) {
	checks := []struct {
		path    string
		needles []string
	}{
		{
			path: "encoder_d3d11_mft_windows.go",
			needles: []string{
				"codecAPIQualityVsSpeed",
				"mfEncoderSampleTime100ns(",
				"mfEncoderSampleDuration100ns(",
				"mfEncoderOutputWaitTimeout(",
				"e.frameIdx++",
				"e.hasEmittedOutput = true",
			},
		},
		{
			path: "mf_async_windows.go",
			needles: []string{
				"mfAsyncHaveOutputWaitTimeout(timeout, d.pendingNeedInput)",
			},
		},
		{
			path: "encoder_nvenc_windows.go",
			needles: []string{
				"d3d11CPUUploader{ringSize: 3}",
				"e.ptsTracker.next(",
				"InputDuration:",
			},
		},
		{
			path: "com_windows.go",
			needles: []string{
				"stagingTex    [2]*comObject",
				"ContentIdentitySurface",
				"u.lastContentID",
			},
		},
	}
	for _, tc := range checks {
		data, err := os.ReadFile(tc.path)
		if err != nil {
			t.Fatalf("read %s: %v", tc.path, err)
		}
		src := string(data)
		for _, needle := range tc.needles {
			if !strings.Contains(src, needle) {
				t.Errorf("%s missing expected cadence fix %q", tc.path, needle)
			}
		}
	}
}

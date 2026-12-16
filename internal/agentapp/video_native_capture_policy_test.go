package agentapp

import (
	"testing"
	"time"
)

func TestNativeCaptureDecimationPolicyPrevents120FPSBeatDropOn144To180Hz(t *testing.T) {
	// On 120/144/165/180 Hz displays targeting 120 fps (refreshHz < 2*fps),
	// sleeping 0.75*interval (6.25ms + ~1ms Windows timer overshoot) skips
	// adjacent display VSyncs and collapses 120 fps to 72-90 fps.
	for _, tc := range []struct {
		refreshHz int
		fps       int
	}{
		{120, 120},
		{144, 120},
		{165, 120},
		{180, 120},
		{60, 60},
		{75, 60},
		{90, 60},
		{100, 60},
		{144, 90},
	} {
		decimate, minInt := nativeCaptureDecimationPolicy(tc.refreshHz, tc.fps)
		if decimate || minInt != 0 {
			t.Fatalf("%dHz->%dfps: got (decimate=%v, minInt=%v), want (false, 0)", tc.refreshHz, tc.fps, decimate, minInt)
		}
	}

	// Only >=2x refresh displays (e.g. 240Hz->120fps, 120/144/240Hz->60fps) decimate,
	// waking at least one display VSync ahead of the target slot.
	for _, tc := range []struct {
		refreshHz int
		fps       int
	}{
		{240, 120},
		{120, 60},
		{144, 60},
		{240, 60},
		{120, 30},
	} {
		decimate, minInt := nativeCaptureDecimationPolicy(tc.refreshHz, tc.fps)
		target := time.Second / time.Duration(tc.fps)
		display := time.Second / time.Duration(tc.refreshHz)
		if !decimate {
			t.Fatalf("%dHz->%dfps: expected decimate=true", tc.refreshHz, tc.fps)
		}
		if minInt < target/2 || minInt > target-display {
			t.Fatalf("%dHz->%dfps: minInterval=%v outside [%v, %v]", tc.refreshHz, tc.fps, minInt, target/2, target-display)
		}
	}
}

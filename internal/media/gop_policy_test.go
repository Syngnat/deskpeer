package media

import "testing"

func TestGOPSizeForPeriodicIntraRefreshPrevents2sIDRSawtooth(t *testing.T) {
	// Normal 60fps rolling intra-refresh request (120 frames = 2s) must map to a
	// calm 20s GOP (1200 frames) on GOP-only encoders (VideoToolbox / MFT)
	// instead of emitting full-frame IDR bursts every 2 seconds.
	if got := gopSizeForPeriodicIntraRefresh(60, 120, true); got != 1200 {
		t.Fatalf("VideoToolbox 60fps normal GOP = %d, want 1200 (20s)", got)
	}
	if got := gopSizeForPeriodicIntraRefresh(120, 240, true); got != 2400 {
		t.Fatalf("VideoToolbox 120fps normal GOP = %d, want 2400 (20s)", got)
	}
	if got := gopSizeForPeriodicIntraRefresh(30, 120, true); got != 600 {
		t.Fatalf("VideoToolbox 30fps normal GOP = %d, want 600 (20s)", got)
	}

	// Elevated RTCP loss (>= 5%, intraRefreshFrames == fps) shortens the safety-net
	// periodic IDR to 5s (300 frames @ 60fps) without 1s IDR storms.
	if got := gopSizeForPeriodicIntraRefresh(60, 60, true); got != 300 {
		t.Fatalf("VideoToolbox 60fps high-loss GOP = %d, want 300 (5s)", got)
	}

	// Explicitly disabled (0): VideoToolbox keeps unlimited (0); MFT uses 20s GOP.
	if got := gopSizeForPeriodicIntraRefresh(60, 0, true); got != 0 {
		t.Fatalf("VideoToolbox unlimited GOP = %d, want 0", got)
	}
	if got := gopSizeForPeriodicIntraRefresh(60, 0, false); got != 1200 {
		t.Fatalf("MFT default GOP = %d, want 1200 (20s)", got)
	}
	if got := gopSizeForPeriodicIntraRefresh(60, 120, false); got != 1200 {
		t.Fatalf("MFT 60fps normal GOP = %d, want 1200 (20s)", got)
	}

	// Explicitly larger GOP requests are preserved untouched.
	if got := gopSizeForPeriodicIntraRefresh(60, 3600, true); got != 3600 {
		t.Fatalf("explicit large GOP = %d, want 3600", got)
	}
}

package session

import (
	"testing"

	"github.com/pion/webrtc/v4"
)

func TestSelectInboundVideoTelemetrySurvivesCodecFallbackWithoutZeroBitrate(t *testing.T) {
	prev := make(map[webrtc.SSRC]uint64)

	// Tick 1: initial AV1 track carries 100 MB with 5 ms jitter and 12 lost packets.
	av1 := webrtc.InboundRTPStreamStats{
		Kind:            "video",
		SSRC:            1001,
		BytesReceived:   100_000_000,
		PacketsReceived: 80_000,
		PacketsLost:     12,
		Jitter:          0.005,
	}
	audio := webrtc.InboundRTPStreamStats{
		Kind:          "audio",
		SSRC:          9001,
		BytesReceived: 500_000_000,
	}
	total1, sel1, ok1 := selectInboundVideoTelemetry([]webrtc.InboundRTPStreamStats{audio, av1}, prev)
	if !ok1 || total1 != 100_000_000 || sel1.SSRC != 1001 {
		t.Fatalf("tick1 = (%d, ssrc=%d, ok=%v), want (100000000, 1001, true)", total1, sel1.SSRC, ok1)
	}

	// Tick 2: session falls back from AV1 to VP9 (SSRC 2002). AV1 bytes freeze
	// at 100 MB while VP9 receives 2 MB (16 Mbps over 1s). Total bytes must
	// advance to 102 MB (not stall at 100 MB -> 0.00 Mbps) and jitter/loss must
	// switch to the live VP9 SSRC.
	vp9Tick2 := webrtc.InboundRTPStreamStats{
		Kind:            "video",
		SSRC:            2002,
		BytesReceived:   2_000_000,
		PacketsReceived: 1_600,
		PacketsLost:     0,
		Jitter:          0.0007,
	}
	total2, sel2, ok2 := selectInboundVideoTelemetry([]webrtc.InboundRTPStreamStats{av1, vp9Tick2}, prev)
	if !ok2 || total2 != 102_000_000 || sel2.SSRC != 2002 {
		t.Fatalf("tick2 = (%d, ssrc=%d, ok=%v), want (102000000, 2002, true)", total2, sel2.SSRC, ok2)
	}
	if delta := total2 - total1; delta != 2_000_000 {
		t.Fatalf("tick2 byte delta = %d, want 2000000 (16.00 Mbps)", delta)
	}
	if sel2.Jitter != 0.0007 || sel2.PacketsLost != 0 {
		t.Fatalf("tick2 selected stats = (jitter=%v, lost=%d), want live VP9 (0.0007, 0)", sel2.Jitter, sel2.PacketsLost)
	}

	// Tick 3: VP9 continues receiving another 2.5 MB -> delta must remain exact.
	vp9Tick3 := vp9Tick2
	vp9Tick3.BytesReceived = 4_500_000
	vp9Tick3.PacketsReceived = 3_600
	total3, sel3, ok3 := selectInboundVideoTelemetry([]webrtc.InboundRTPStreamStats{av1, vp9Tick3}, prev)
	if !ok3 || total3 != 104_500_000 || sel3.SSRC != 2002 || total3-total2 != 2_500_000 {
		t.Fatalf("tick3 = (%d, delta=%d, ssrc=%d, ok=%v), want (104500000, 2500000, 2002, true)", total3, total3-total2, sel3.SSRC, ok3)
	}

	// Tick 4: stream pauses (no SSRC advances) -> totalBytes stays monotonic (delta=0).
	total4, _, ok4 := selectInboundVideoTelemetry([]webrtc.InboundRTPStreamStats{av1, vp9Tick3}, prev)
	if !ok4 || total4 != total3 {
		t.Fatalf("tick4 idle = (%d, ok=%v), want (%d, true)", total4, ok4, total3)
	}
}

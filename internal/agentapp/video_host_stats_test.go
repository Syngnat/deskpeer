package agentapp

import (
	"testing"
	"time"
)

func TestHostVideoStatsTrackerWindowAndSummary(t *testing.T) {
	tr := newHostVideoStatsTracker("nvenc-d3d11", "dxgi-d3d11-zerocopy", true, 60, 66_355_200)
	base := tr.startedAt

	// Simulate 2 seconds at 60 fps: 20 fresh + 100 repeats + 1 empty packet.
	for i := 0; i < 20; i++ {
		tr.RecordCapture(2 * time.Millisecond)
		tr.RecordEncode(time.Duration(1500+i*50)*time.Microsecond, false, false)
	}
	for i := 0; i < 100; i++ {
		tr.RecordEncode(1200*time.Microsecond, true, false)
	}
	tr.RecordEncode(500*time.Microsecond, true, true)

	// Too early (< 500ms): no snapshot yet.
	if _, ok := tr.SnapshotWindow(base.Add(200 * time.Millisecond)); ok {
		t.Fatal("expected SnapshotWindow < 500ms to return ok=false")
	}

	snap, ok := tr.SnapshotWindow(base.Add(2 * time.Second))
	if !ok {
		t.Fatal("expected SnapshotWindow at 2s to succeed")
	}
	if snap.Encoder != "nvenc-d3d11" || snap.Capture != "dxgi-d3d11-zerocopy" || !snap.Serialized {
		t.Fatalf("unexpected identity fields: %+v", snap)
	}
	if snap.EncodeFPS != 60.0 || snap.CaptureFPS != 10.0 || snap.RepeatFPS != 50.0 {
		t.Fatalf("rates = (enc=%.1f cap=%.1f rep=%.1f), want (60.0 10.0 50.0)", snap.EncodeFPS, snap.CaptureFPS, snap.RepeatFPS)
	}
	if snap.EmptyPackets != 1 || snap.BitrateKbps != 66355 || snap.TargetFPS != 60 {
		t.Fatalf("unexpected counters: %+v", snap)
	}
	if snap.EncodeMeanMs <= 0 || snap.EncodeP95Ms < snap.EncodeMeanMs || snap.CaptureMeanMs != 2.0 {
		t.Fatalf("unexpected latency metrics: encMean=%.1f encP95=%.1f capMean=%.1f", snap.EncodeMeanMs, snap.EncodeP95Ms, snap.CaptureMeanMs)
	}

	// Capture mode & bitrate update reflected on next window.
	tr.SetCaptureMode("dxgi-cpu", false)
	tr.SetBitrateBps(24_000_000)
	tr.RecordEncode(3*time.Millisecond, true, false)
	snap2, ok := tr.SnapshotWindow(base.Add(3 * time.Second))
	if !ok {
		t.Fatal("expected second SnapshotWindow to succeed")
	}
	if snap2.Capture != "dxgi-cpu" || snap2.Serialized || snap2.BitrateKbps != 24000 || snap2.EmptyPackets != 0 {
		t.Fatalf("second window = %+v", snap2)
	}

	summary, total := tr.TeardownSummary(base.Add(3 * time.Second))
	if total != 121 || summary.EmptyPackets != 1 || summary.Capture != "dxgi-cpu" {
		t.Fatalf("teardown summary = (%+v, total=%d)", summary, total)
	}
}

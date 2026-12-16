package capture

import (
	"testing"
	"time"
)

func TestLockedCapturePacerKeepsCadenceWithSlowCapture(t *testing.T) {
	p := newLockedCapturePacer(30) // 33.33ms target interval
	t0 := time.Unix(1_700_000_000, 0)
	p.markCaptured(t0)

	// A 23.8ms CGDisplayCreateImage + CGContextDrawImage capture fits within
	// the 33.33ms slot: the next capture must wait only the remaining ~9.5ms,
	// not a full additional interval.
	start := t0.Add(33*time.Millisecond + time.Millisecond/3)
	end := start.Add(238 * time.Millisecond / 10)
	p.markCapturedAt(start, end)
	if wait := p.waitDuration(end); wait < 9*time.Millisecond || wait > 10*time.Millisecond {
		t.Fatalf("wait after 23.8ms capture = %v, want ~9.5ms", wait)
	}
}

func TestLockedCapturePacerStartsImmediatelyAfterOverrun(t *testing.T) {
	p := newLockedCapturePacer(30)
	t0 := time.Unix(1_700_000_000, 0)
	p.markCaptured(t0)

	start := t0.Add(33*time.Millisecond + time.Millisecond/3)
	end := start.Add(40 * time.Millisecond)
	p.markCapturedAt(start, end)
	if wait := p.waitDuration(end); wait != 0 {
		t.Fatalf("wait after 40ms overrun capture = %v, want 0", wait)
	}

	// A fast frame right after the overrun resumes the steady schedule without
	// accumulating burst credit: next slot is end1 + interval.
	fastEnd := end.Add(10 * time.Millisecond)
	p.markCapturedAt(end, fastEnd)
	if wait := p.waitDuration(fastEnd); wait < 23*time.Millisecond || wait > 24*time.Millisecond {
		t.Fatalf("wait after recovery 10ms capture = %v, want ~23.33ms", wait)
	}
}

func TestLockedCapturePacerLongStallResetsWithoutBurst(t *testing.T) {
	p := newLockedCapturePacer(30)
	t0 := time.Unix(1_700_000_000, 0)
	p.markCaptured(t0)

	// Simulate a 500ms scheduling stall.
	start := t0.Add(500 * time.Millisecond)
	end := start.Add(10 * time.Millisecond)
	p.markCapturedAt(start, end)
	if wait := p.waitDuration(end); wait < 23*time.Millisecond || wait > 24*time.Millisecond {
		t.Fatalf("wait after long stall = %v, want ~23.33ms (single re-anchored slot, no burst)", wait)
	}
}

func TestNewLockedCapturePacerDefaultsTo30FPS(t *testing.T) {
	for _, fps := range []int{0, -5} {
		p := newLockedCapturePacer(fps)
		if p.interval != time.Second/30 {
			t.Fatalf("newLockedCapturePacer(%d).interval = %v, want %v", fps, p.interval, time.Second/30)
		}
	}
}

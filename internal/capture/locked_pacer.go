package capture

import "time"

// lockedCapturePacer spaces lock-screen snapshots on a stable target cadence.
// The next slot is anchored to the planned schedule (not to the end of a slow
// capture), so CGDisplayCreateImage + CGContextDrawImage time does not stack on
// top of a full extra interval of idle sleep.
type lockedCapturePacer struct {
	interval time.Duration
	nextAt   time.Time
}

func newLockedCapturePacer(fps int) lockedCapturePacer {
	if fps <= 0 {
		fps = 30
	}
	return newLockedCapturePacerForInterval(time.Second / time.Duration(fps))
}

func newLockedCapturePacerForInterval(interval time.Duration) lockedCapturePacer {
	if interval <= 0 {
		interval = time.Second / 30
	}
	return lockedCapturePacer{interval: interval}
}

// waitDuration returns how long to wait before starting the next capture.
func (p *lockedCapturePacer) waitDuration(now time.Time) time.Duration {
	if p == nil || p.interval <= 0 || p.nextAt.IsZero() || !now.Before(p.nextAt) {
		return 0
	}
	return p.nextAt.Sub(now)
}

// markCaptured advances the next slot after an instantaneous capture at now.
func (p *lockedCapturePacer) markCaptured(now time.Time) {
	p.markCapturedAt(now, now)
}

// markCapturedAt advances the next slot from the scheduled cadence. When a
// capture overruns its interval, the next capture starts immediately at
// captureEnd (0ms idle penalty) without accumulating burst credit.
func (p *lockedCapturePacer) markCapturedAt(captureStart, captureEnd time.Time) {
	if p == nil || p.interval <= 0 {
		return
	}
	if captureStart.IsZero() || captureEnd.Before(captureStart) {
		captureStart = captureEnd
	}
	var next time.Time
	if p.nextAt.IsZero() || captureStart.Sub(p.nextAt) > 2*p.interval {
		next = captureStart.Add(p.interval)
	} else {
		next = p.nextAt.Add(p.interval)
	}
	if !next.After(captureEnd) {
		p.nextAt = captureEnd
		return
	}
	p.nextAt = next
}

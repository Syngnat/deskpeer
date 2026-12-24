package main

import "time"

// awaitPresenterHideCompositionWith waits for at least one compositor flush
// after WM_PAINT/Present before hiding the native child HWND, bounded by
// [minWait, maxWait]. If the first flush returns faster than minWait (e.g.
// high-refresh 120-240Hz display where MyGo used deferred presentLater, or
// DwmFlush returned immediately), it runs one more flush within the remaining
// budget and pads up to minWait so the fallback frame is composed on screen
// before the native overlay disappears.
func awaitPresenterHideCompositionWith(flushFn func(), minWait, maxWait time.Duration) {
	if maxWait <= 0 {
		return
	}
	if minWait < 0 {
		minWait = 0
	}
	if minWait > maxWait {
		minWait = maxWait
	}
	start := time.Now()
	waitFlush := func(budget time.Duration) bool {
		if flushFn == nil || budget <= 0 {
			return false
		}
		done := make(chan struct{})
		go func() {
			flushFn()
			close(done)
		}()
		timer := time.NewTimer(budget)
		defer timer.Stop()
		select {
		case <-done:
			return true
		case <-timer.C:
			return false
		}
	}

	if flushFn != nil {
		if waitFlush(maxWait) {
			if rem := maxWait - time.Since(start); time.Since(start) < minWait && rem > 0 {
				waitFlush(rem)
			}
		}
	}
	if pad := minWait - time.Since(start); pad > 0 {
		if rem := maxWait - time.Since(start); rem > 0 {
			if pad > rem {
				pad = rem
			}
			time.Sleep(pad)
		}
	}
}

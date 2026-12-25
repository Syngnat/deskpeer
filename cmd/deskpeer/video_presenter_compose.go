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
	awaitPresenterHideCompositionWithDrain(flushFn, nil, minWait, maxWait)
}

// awaitPresenterHideCompositionWithDrain waits for a compositor flush, then
// optionally drains the UI main-thread queue (executing MyGo d3d11.Renderer's
// deferred presentPending -> Present1(1, 0) callback when !r.lat.ready()), and
// then waits for another compositor flush so DWM scans out the freshly
// presented fallback surface before hiding childHWND. When minWait > 0, it
// runs at least 2 drain+flush cycles (up to 4 within maxWait) so that even on
// 60Hz DRR displays—where DwmFlush #1 (~16ms) + #2 (~33ms) already exceed
// minWait—a DXGI waitable-object callback signaled right after drain #1 is
// still drained and composed by DWM before hide. All waits share maxWait.
func awaitPresenterHideCompositionWithDrain(flushFn, drainMainFn func(), minWait, maxWait time.Duration) {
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
	waitBounded := func(fn func(), budget time.Duration) bool {
		if fn == nil || budget <= 0 {
			return false
		}
		done := make(chan struct{})
		go func() {
			fn()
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
		if waitBounded(flushFn, maxWait) {
			if drainMainFn != nil {
				minDrainRounds := 1
				if minWait > 0 {
					minDrainRounds = 2
				}
				const maxDrainRounds = 4
				for round := 0; round < maxDrainRounds; round++ {
					rem := maxWait - time.Since(start)
					if rem <= 0 {
						break
					}
					drainBudget := rem
					if drainBudget > 25*time.Millisecond {
						drainBudget = 25 * time.Millisecond
					}
					waitBounded(drainMainFn, drainBudget)
					rem = maxWait - time.Since(start)
					if rem <= 0 {
						break
					}
					flushStart := time.Now()
					if !waitBounded(flushFn, rem) {
						break
					}
					if round+1 >= minDrainRounds && time.Since(start) >= minWait {
						break
					}
					// If DwmFlush returned nearly immediately (idle DWM), pace
					// slightly so DXGI waitable-object callbacks can post.
					if time.Since(flushStart) < time.Millisecond && round+1 < maxDrainRounds {
						sleepDur := min(4*time.Millisecond, maxWait-time.Since(start))
						if sleepDur > 0 {
							time.Sleep(sleepDur)
						}
					}
				}
			} else if rem := maxWait - time.Since(start); time.Since(start) < minWait && rem > 0 {
				waitBounded(flushFn, rem)
			}
		}
	} else if drainMainFn != nil {
		waitBounded(drainMainFn, maxWait)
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

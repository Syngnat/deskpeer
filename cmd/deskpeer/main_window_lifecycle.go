package main

import (
	"sync"

	"github.com/egoist/mygo"
)

// mainUpdateQueue serializes asynchronous UI state mutations onto the MyGo main
// thread in strict FIFO order even when a.win has been destroyed while hidden
// in the tray / menu bar. Background goroutines enqueue without blocking and
// never touch a.win directly, avoiding both data races and lock inversions.
type mainUpdateQueue struct {
	mu      sync.Mutex
	cond    *sync.Cond
	items   []func()
	started bool
	closed  bool
	runMain func(func())
}

func (q *mainUpdateQueue) start(runMain func(func())) {
	if runMain == nil {
		return
	}
	q.mu.Lock()
	if q.started || q.closed {
		q.mu.Unlock()
		return
	}
	q.runMain = runMain
	q.cond = sync.NewCond(&q.mu)
	q.started = true
	q.mu.Unlock()

	go q.drainLoop()
}

func (q *mainUpdateQueue) drainLoop() {
	for {
		q.mu.Lock()
		for len(q.items) == 0 && !q.closed {
			q.cond.Wait()
		}
		if q.closed {
			q.items = nil
			q.mu.Unlock()
			return
		}
		fn := q.items[0]
		q.items[0] = nil
		q.items = q.items[1:]
		if len(q.items) == 0 && cap(q.items) > 64 {
			q.items = nil
		}
		runMain := q.runMain
		q.mu.Unlock()

		if fn != nil && runMain != nil {
			runMain(fn)
		}
	}
}

func (q *mainUpdateQueue) enqueue(fn func()) bool {
	if fn == nil {
		return false
	}
	q.mu.Lock()
	if !q.started || q.closed {
		q.mu.Unlock()
		return false
	}
	q.items = append(q.items, fn)
	q.cond.Signal()
	q.mu.Unlock()
	return true
}

func (q *mainUpdateQueue) active() bool {
	q.mu.Lock()
	ok := q.started && !q.closed
	q.mu.Unlock()
	return ok
}

func (q *mainUpdateQueue) close() {
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return
	}
	q.closed = true
	q.items = nil
	if q.cond != nil {
		q.cond.Broadcast()
	}
	q.mu.Unlock()
}

func (a *app) shouldKeepAliveWithoutWindows() bool {
	if a == nil || a.quitting.Load() {
		return false
	}
	return a.closeToTray && a.tray != nil
}

func (a *app) canReleaseMainWindowForTray() bool {
	if a == nil {
		return false
	}
	return a.shouldKeepAliveWithoutWindows() && (a.createMainWindowFn != nil || a.trayMainWinDestroyFn != nil)
}

func (a *app) releaseMainWindowForTray() {
	if a == nil {
		return
	}
	// Release decoded 1600x1000 preview bitmaps while hidden in the tray;
	// showMainWindow reloads them asynchronously from disk when reopened.
	a.devicePreviews = nil

	if a.trayMainWinDestroyFn != nil {
		a.trayMainWinDestroyFn()
		releaseSessionOSMemory()
		return
	}
	if a.win != nil {
		if a.canReleaseMainWindowForTray() {
			win := a.win
			a.win = nil
			// Hide immediately for instant visual feedback, then Destroy on the
			// next main-loop pass so we never re-enter AppKit windowShouldClose:
			// or Win32 WM_CLOSE synchronously while releasing IOSurfaces/Metal.
			win.Hide()
			a.scheduleDeferredMainWindowDestroy(win)
		} else {
			a.win.Hide()
		}
	}
	releaseSessionOSMemory()
}

func (a *app) scheduleDeferredMainWindowDestroy(win *mygo.Window) {
	if win == nil {
		return
	}
	destroy := func() {
		if !win.IsDestroyed() {
			win.Destroy()
		}
	}
	if a.mainUpdates.enqueue(destroy) {
		return
	}
	destroy()
}

func (a *app) ensureMainWindow() bool {
	if a == nil || a.quitting.Load() {
		return false
	}
	if a.win != nil && !a.win.IsDestroyed() {
		return false
	}
	if a.createMainWindowFn == nil {
		return false
	}
	a.win = a.createMainWindowFn()
	return a.win != nil
}

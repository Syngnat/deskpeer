package main

import (
	"context"
	"errors"
	"image"
	"log"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/display"
	"syngnat.top/deskpeer/internal/media"
)

type presenterBridgeState struct {
	mu             sync.Mutex
	presenter      display.VideoPresenter
	initAttempted  bool
	initRetryCount int
	initRetryAfter time.Time
	nativeHandleFn func() uintptr   // optional test hook overriding sessionWin.NativeHandle()
	initNowFn      func() time.Time // optional test hook overriding wall clock for init retry cooldown
	unavailable    atomic.Bool
	visible        bool
	directActive   atomic.Bool
	bitmapSynced   bool
	needsPresent   bool
	presentedFrame *decodedVideoFrame
	presentedSeq   uint64
	nextFrameSeq   atomic.Uint64
	lastVP         display.ViewportState
	hasVP          bool
	lastVPErrLogAt time.Time
	holeActive     bool
	holeX          int
	holeY          int
	holeW           int
	holeH           int
	chromeRepaint          directChromeRepaintState
	hideGen                uint64
	deferredHide           bool
	fallbackDrawn          bool
	hideFallbackRetries    int
	uiPaintGen             uint64
	hideArmedPaintGen      uint64
	deferHidePostFn            func(func()) // optional test hook overriding post-present hide dispatch
	deferHideComposeWaitFn     func()       // optional test hook overriding off-main-thread DWM compose barrier
	deferHideInvalidateFn      func()       // optional test hook overriding fallback repaint invalidation
	pendingViewport            display.ViewportState
	hasPendingViewport         bool
	viewportGen                uint64
	deferViewportPostFn        func(func()) // optional test hook overriding post-present viewport-shrink dispatch
	deferViewportComposeWaitFn func()       // optional test hook overriding off-main-thread DWM barrier before viewport shrink
	chromeExitHoldUntil        time.Time
	chromeExitHoldActive       atomic.Bool
	lastChromeOverlayMask      uint8
	forceChromeExitHold        bool // optional test hook enabling live-window overlay exit holds without a real OS window
}

var (
	newVideoPresenterFn                  = display.NewVideoPresenter
	deferredHideFallbackRepaintTimeout = 50 * time.Millisecond
	nativePresenterTransientRetryMax     = 3
	nativePresenterTransientRetryCooldown = time.Second
)

func (cs *controllerSession) initNativePresenterBridge() {
	if cs == nil || cs.isNonDesktopMode() {
		return
	}
	cs.SetNativeStageHooks(cs.nativePresentFrameHook, cs.nativeStageDrawHook)
	if cs.sharpVideoShaderAllowed() {
		prewarmSharpVideoShaderAsync()
	}
}

func (cs *controllerSession) nativePresenterUnavailable() bool {
	return cs == nil || cs.presenterBridge.unavailable.Load()
}

func (cs *controllerSession) directDisplayActive() bool {
	return cs != nil && cs.presenterBridge.directActive.Load()
}

func (cs *controllerSession) setDirectDisplayActive(active bool) {
	if cs != nil && cs.presenterBridge.directActive.Swap(active) != active {
		cs.markUIStateDirty()
	}
}

func (cs *controllerSession) closeNativeR3() {
	if cs == nil {
		return
	}
	cs.clearIMEOccludeHold()
	cs.closeNativePresenter()
	cs.drainVideoFree()
	cs.clearFECReaders()
	cs.unlockRelativeMouse()
	cs.stopGamepadPassthrough()
}

func (cs *controllerSession) drainVideoFree() {
	if cs == nil || cs.videoFree == nil {
		return
	}
	for {
		select {
		case <-cs.videoFree:
		default:
			return
		}
	}
}

func (cs *controllerSession) closeNativePresenter() {
	if cs == nil {
		return
	}
	b := &cs.presenterBridge
	b.mu.Lock()
	p := b.presenter
	b.presenter = nil
	b.initAttempted = false
	b.initRetryCount = 0
	b.initRetryAfter = time.Time{}
	b.visible = false
	b.hasVP = false
	b.needsPresent = true
	b.presentedFrame = nil
	b.presentedSeq = 0
	b.hideGen++
	b.deferredHide = false
	b.fallbackDrawn = false
	b.hideFallbackRetries = 0
	b.hasPendingViewport = false
	b.viewportGen++
	b.chromeExitHoldUntil = time.Time{}
	b.chromeExitHoldActive.Store(false)
	b.lastChromeOverlayMask = 0
	b.mu.Unlock()
	b.directActive.Store(false)
	if p != nil {
		p.SetVisible(false)
		_ = p.Close()
	}
}

func (cs *controllerSession) hideNativePresenter() {
	if cs == nil {
		return
	}
	b := &cs.presenterBridge
	b.mu.Lock()
	p, wasVisible := b.presenter, b.visible
	b.visible, b.needsPresent = false, true
	b.hideGen++
	b.deferredHide = false
	b.hasPendingViewport = false
	b.viewportGen++
	b.mu.Unlock()
	if p != nil {
		b.directActive.Store(false)
		if wasVisible {
			p.SetVisible(false)
		}
	}
}

// scheduleOccludedPresenterHide hides the native presenter once occlusion
// engages. When a live desktop window is active (so MyGo is mid-WM_PAINT /
// build and has not yet presented the freshly synced fallback bitmap + overlay
// to its swapchain), we defer SetVisible(false) to the next main-loop tick
// immediately after rt.host.present completes — eliminating the 1-frame black
// stage flash on Windows where hiding childHWND during build exposes an
// unpainted MyGoSurface backbuffer. Headless tests (sessionWin == nil) hide
// synchronously so existing ordering tests remain deterministic.
func (cs *controllerSession) scheduleOccludedPresenterHide() {
	if cs == nil {
		return
	}
	b := &cs.presenterBridge
	b.mu.Lock()
	p := b.presenter
	wasVisible := b.visible
	b.needsPresent = true
	if p == nil || !wasVisible {
		b.deferredHide = false
		b.mu.Unlock()
		if p != nil {
			cs.setDirectDisplayActive(false)
		}
		return
	}
	postFn := b.deferHidePostFn
	composeWait := b.deferHideComposeWaitFn
	invalidateFn := b.deferHideInvalidateFn
	armRepaintTimeout := postFn == nil
	if postFn == nil && cs.app != nil && cs.app.sessionWin.Load() != nil {
		win := cs.app.sessionWin.Load()
		postFn = func(fn func()) { go mygo.RunOnMain(fn) }
		if composeWait == nil && presenterHideNeedsCompositionBarrier {
			composeWait = awaitPresenterHideComposition
		}
		if invalidateFn == nil && win != nil && !win.IsDestroyed() {
			invalidateFn = win.Invalidate
		}
	}
	if postFn == nil {
		b.visible = false
		b.deferredHide = false
		b.hideGen++
		b.hasPendingViewport = false
		b.viewportGen++
		b.mu.Unlock()
		cs.setDirectDisplayActive(false)
		p.SetVisible(false)
		return
	}
	alreadyScheduled := b.deferredHide
	var gen uint64
	if !alreadyScheduled {
		b.deferredHide = true
		b.hideGen++
		gen = b.hideGen
		b.hideArmedPaintGen = b.uiPaintGen
	}
	if b.hasPendingViewport {
		b.hasPendingViewport = false
		b.viewportGen++
	}
	b.mu.Unlock()
	cs.setDirectDisplayActive(false)
	if !alreadyScheduled {
		cs.dispatchDeferredPresenterHide(gen, postFn, composeWait, invalidateFn, armRepaintTimeout)
	}
}

func (cs *controllerSession) markFallbackStageDrawn() {
	if cs == nil {
		return
	}
	b := &cs.presenterBridge
	b.mu.Lock()
	b.fallbackDrawn = true
	b.hideFallbackRetries = 0
	b.mu.Unlock()
}

func (cs *controllerSession) markUIFramePainted() {
	if cs == nil {
		return
	}
	b := &cs.presenterBridge
	b.mu.Lock()
	b.uiPaintGen++
	if b.uiPaintGen > b.hideArmedPaintGen {
		b.hideFallbackRetries = 0
	}
	b.mu.Unlock()
}

func (cs *controllerSession) stageExpectsFallbackVideoDraw() bool {
	if cs == nil || cs.closed.Load() || cs.ended.Load() || !cs.isActiveTab() ||
		cs.isNonDesktopMode() || cs.isFileManagerOpen() || cs.bitmap == nil {
		return false
	}
	return true
}

func (cs *controllerSession) stageExpectsNonVideoUIPaintBeforeHide() bool {
	if cs == nil || cs.closed.Load() || cs.ended.Load() || !cs.isActiveTab() {
		return false
	}
	return cs.isNonDesktopMode() || cs.isFileManagerOpen()
}

func (cs *controllerSession) prepareDeferredHideStage1(gen uint64, hasInvalidate bool) (proceed bool, needRepaint bool) {
	if cs == nil {
		return false, false
	}
	b := &cs.presenterBridge
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.hideGen != gen || !b.deferredHide || b.presenter == nil || !b.visible {
		return false, false
	}
	if !cs.stageOccludedHot() {
		b.deferredHide = false
		b.hideFallbackRetries = 0
		return false, false
	}
	// If occlusion engaged after drawVideoStage already skipped MyGo bitmap
	// painting (or outside WM_PAINT, e.g. from a keyboard shortcut toggling
	// File Manager where wmAppDispatch beats low-priority WM_PAINT), request
	// one UI repaint before hiding childHWND.
	needFallbackDraw := !b.fallbackDrawn && cs.stageExpectsFallbackVideoDraw()
	needNonVideoPaint := b.uiPaintGen <= b.hideArmedPaintGen && cs.stageExpectsNonVideoUIPaintBeforeHide()
	if (needFallbackDraw || needNonVideoPaint) && hasInvalidate && b.hideFallbackRetries == 0 {
		b.deferredHide = false
		b.hideFallbackRetries = 1
		return false, true
	}
	return true, false
}

func (cs *controllerSession) retryDeferredHideAfterRepaintTimeout(gen uint64) {
	if cs == nil {
		return
	}
	b := &cs.presenterBridge
	b.mu.Lock()
	stillWaiting := b.hideGen == gen && !b.deferredHide && b.hideFallbackRetries > 0 && b.presenter != nil && b.visible
	occluded := cs.stageOccludedHot()
	if stillWaiting && !occluded {
		b.hideFallbackRetries = 0
	}
	b.mu.Unlock()
	if !stillWaiting || !occluded {
		return
	}
	cs.scheduleOccludedPresenterHide()
}

func (cs *controllerSession) dispatchDeferredPresenterHide(gen uint64, postFn func(func()), composeWait, invalidateFn func(), armRepaintTimeout bool) {
	// Stage 1 runs on the UI main loop strictly AFTER WM_PAINT (build + paint
	// + rt.host.present) returns. If MyGoSurface has not painted the fallback
	// bitmap yet, request one repaint before hiding; otherwise wait off the
	// main thread for Windows DWM to compose MyGoSurface before hiding
	// childHWND on the main loop.
	postFn(func() {
		proceed, needRepaint := cs.prepareDeferredHideStage1(gen, invalidateFn != nil)
		if needRepaint {
			invalidateFn()
			if armRepaintTimeout {
				if timeout := deferredHideFallbackRepaintTimeout; timeout > 0 {
					time.AfterFunc(timeout, func() {
						postFn(func() {
							cs.retryDeferredHideAfterRepaintTimeout(gen)
						})
					})
				}
			}
			return
		}
		if !proceed {
			return
		}
		if composeWait == nil {
			cs.completeDeferredPresenterHide(gen)
			return
		}
		go func() {
			composeWait()
			postFn(func() {
				cs.completeDeferredPresenterHide(gen)
			})
		}()
	})
}

func (cs *controllerSession) completeDeferredPresenterHide(gen uint64) {
	if cs == nil {
		return
	}
	b := &cs.presenterBridge
	b.mu.Lock()
	if b.hideGen != gen {
		b.mu.Unlock()
		return
	}
	b.deferredHide = false
	b.hideFallbackRetries = 0
	p := b.presenter
	if p == nil || !b.visible || !cs.stageOccludedHot() {
		b.mu.Unlock()
		return
	}
	b.visible = false
	b.needsPresent = true
	b.hasPendingViewport = false
	b.viewportGen++
	b.mu.Unlock()
	cs.setDirectDisplayActive(false)
	p.SetVisible(false)
}

// viewportShrinksCoveredRect reports whether moving from prev to next exposes
// any pixels previously covered by the native child presenter (for example,
// opening the 368px Diagnostics drawer or a top warning banner).
func viewportShrinksCoveredRect(prev, next display.ViewportState) bool {
	if prev.W <= 0 || prev.H <= 0 || next.W <= 0 || next.H <= 0 {
		return false
	}
	return next.X > prev.X || next.Y > prev.Y ||
		next.X+next.W < prev.X+prev.W || next.Y+next.H < prev.Y+prev.H
}

func (cs *controllerSession) dispatchDeferredViewportShrink(gen uint64, postFn func(func()), composeWait func()) {
	postFn(func() {
		if cs == nil {
			return
		}
		b := &cs.presenterBridge
		b.mu.Lock()
		active := b.viewportGen == gen && b.hasPendingViewport && b.presenter != nil && b.visible && !cs.stageOccludedHot()
		b.mu.Unlock()
		if !active {
			return
		}
		if composeWait == nil {
			cs.applyDeferredViewportShrink(gen)
			return
		}
		go func() {
			composeWait()
			postFn(func() {
				cs.applyDeferredViewportShrink(gen)
			})
		}()
	})
}

func (cs *controllerSession) applyDeferredViewportShrink(gen uint64) {
	if cs == nil {
		return
	}
	b := &cs.presenterBridge
	b.mu.Lock()
	if b.viewportGen != gen || !b.hasPendingViewport || b.presenter == nil || !b.visible || cs.stageOccludedHot() {
		b.mu.Unlock()
		return
	}
	p := b.presenter
	vp := b.pendingViewport
	b.hasPendingViewport = false
	b.mu.Unlock()

	pres := cs.pinPresentedFrame()
	if pres == nil {
		return
	}
	defer cs.unpinPresentedFrame(pres)
	surf, ok := pres.nativeSurface.(media.DecodedSurface)
	if !ok || surf == nil {
		return
	}

	if vpErr := p.SetViewport(vp.X, vp.Y, vp.W, vp.H, vp.Mode, vp.PanX, vp.PanY); vpErr != nil {
		b.mu.Lock()
		now := time.Now()
		if now.Sub(b.lastVPErrLogAt) >= 2*time.Second {
			b.lastVPErrLogAt = now
			log.Printf("session %s native presenter deferred SetViewport(%dx%d) failed: %v", cs.id, vp.W, vp.H, vpErr)
		}
		b.mu.Unlock()
		return
	}
	b.mu.Lock()
	if b.presenter == p {
		b.lastVP, b.hasVP = vp, true
	}
	b.mu.Unlock()

	presentSurf := surf
	if latest := cs.pinPresentedFrame(); latest != nil {
		if latest != pres {
			defer cs.unpinPresentedFrame(latest)
			if s2, ok2 := latest.nativeSurface.(media.DecodedSurface); ok2 && s2 != nil {
				presentSurf = s2
			}
		} else {
			cs.unpinPresentedFrame(latest)
		}
	}
	if err := p.PresentSurface(context.Background(), presentSurf); err != nil {
		b.mu.Lock()
		if b.presenter == p {
			b.needsPresent = true
		}
		b.mu.Unlock()
	}
}

// handleOccludedPresenterBeforeHide refreshes the UI-thread occlusion cache and
// copies the latest presented GPU surface into cs.bitmap BEFORE hiding the
// native presenter HWND/layer. Both N4 (renderN4SessionView) and 12T
// (sessionView) call this so opening a popover never hides the native presenter
// before MyGo's fallback bitmap is synced.
func (cs *controllerSession) handleOccludedPresenterBeforeHide() {
	if cs == nil || !cs.refreshOccludedUIPartAndCheck() {
		return
	}
	b := &cs.presenterBridge
	b.mu.Lock()
	needSync := b.presenter != nil && !b.bitmapSynced
	b.mu.Unlock()
	if needSync {
		synced := cs.syncPresentedSurfaceToBitmap()
		b.mu.Lock()
		if synced {
			b.bitmapSynced = true
		}
		b.mu.Unlock()
	}
	cs.scheduleOccludedPresenterHide()
}

func (cs *controllerSession) presenterStatsSnapshot() (display.PresenterStats, bool) {
	if cs == nil {
		return display.PresenterStats{}, false
	}
	b := &cs.presenterBridge
	b.mu.Lock()
	p := b.presenter
	b.mu.Unlock()
	if p == nil {
		return display.PresenterStats{}, false
	}
	return p.Stats(), true
}

// nativePresentPathAvailable reports whether the GPU direct-present path could
// take this frame right now. It mirrors the readiness checks in
// tryPresentNativeFastPath but WITHOUT the occlusion veto: the point is to record
// why the frame did not go direct, not to decide whether it may.
//
// The diagnosis matters because the drawer used to count as stage occlusion:
// opening it switched presentation to the slow UI-thread upload path, the very
// path that shows 26 ms stage→display and collapses to 0 fps on a HiDPI-scaled
// 2560x1440 panel.
func (cs *controllerSession) nativePresentPathAvailable() bool {
	if cs == nil {
		return false
	}
	b := &cs.presenterBridge
	b.mu.Lock()
	ready := b.presenter != nil && b.visible && !b.needsPresent && !b.unavailable.Load()
	b.mu.Unlock()
	return ready
}

// isVideoStageOccludedAtomicOnly holds every occlusion check whose reads are
// all atomics — safe from the video hot-path goroutine (videoDisplayLoop).
func isVideoStageOccludedAtomicOnly(cs *controllerSession) bool {
	if cs == nil || cs.closed.Load() || cs.ended.Load() || !cs.isActiveTab() ||
		!cs.firstFrameReady.Load() || cs.isNonDesktopMode() || cs.isFileManagerOpen() ||
		cs.fileDragOver.Load() || cs.fileTransferVisible.Load() ||
		cs.imeComposingAtomic.Load() || cs.imeOccludeHoldAtomic.Load() ||
		(cs.app != nil && cs.app.pfUI.openAtomic.Load()) ||
		strings.TrimSpace(cs.sessionToastSnapshot()) != "" {
		return true
	}
	// NOTE: the diagnostics drawer is deliberately NOT an occluder. It is a
	// sibling of the video stage (ui.Row -> stage.Grow(1) + drawer.Width(368)),
	// so it never covers a single video pixel. Treating it as occlusion used to
	// drop the GPU direct-present path the moment a user opened the drawer to
	// look at fps, which then presented through the 26 ms UI-thread upload path
	// and collapsed the session to 0 fps. That made the drawer itself the
	// outage, and made every number inside it describe the broken path.
	if _, warn := cs.activeRemoteWarning(); warn != "" {
		return true
	}
	return false
}

// occlusionUIPart reads the plain bools written only on the MyGo UI thread
// (popover bindings and fullscreen chrome state). UI thread only.
func occlusionUIPart(cs *controllerSession) bool {
	if cs == nil {
		return false
	}
	if cs.chromeTooltipVisible || cs.chromePressOcclusionHold || cs.presenterBridge.chromeExitHoldActive.Load() || cs.displayPopoverOpen || cs.audioPopoverOpen || cs.actionsPopoverOpen || cs.codecPrompt.open ||
		(cs.app != nil && cs.app.pfUI.openAtomic.Load()) {
		return true
	}
	return cs.app != nil && (cs.app.fullscreenChromePeek || cs.app.fullscreenHandleDragging || cs.app.sessionClosePromptOpen)
}

// isVideoStageOccluded is the full verdict. UI thread only (reads plain bools).
func isVideoStageOccluded(cs *controllerSession) bool {
	return isVideoStageOccludedAtomicOnly(cs) || occlusionUIPart(cs)
}

// stageOccludedHot is the per-frame hot-path verdict used off the UI thread:
// atomic occlusion checks are evaluated live, the plain-bool part comes from
// occludedUIPart (refreshed once per UI redraw, so at most one frame stale and
// self-correcting because popover/fullscreen changes trigger redraws).
func (cs *controllerSession) stageOccludedHot() bool {
	if cs == nil {
		return true
	}
	if isVideoStageOccludedAtomicOnly(cs) {
		return true
	}
	return cs.occludedUIPart.Load()
}

// refreshOccludedUIPart must be called on the UI thread once per redraw.
func (cs *controllerSession) refreshOccludedUIPart() {
	if cs == nil {
		return
	}
	cs.occludedUIPart.Store(occlusionUIPart(cs))
}

// refreshOccludedUIPartAndCheck refreshes the cached UI-bool occlusion verdict
// (UI thread only) and returns the full verdict. UI draw path uses this.
func (cs *controllerSession) refreshOccludedUIPartAndCheck() bool {
	if cs == nil {
		return true
	}
	cs.refreshOccludedUIPart()
	return isVideoStageOccluded(cs)
}

func mapDisplayScaleMode(fitMode int) display.ScaleMode {
	switch fitMode {
	case sessionFitFill:
		return display.ScaleModeFill
	case sessionFitActual:
		return display.ScaleModeActual
	default:
		return display.ScaleModeFit
	}
}

func (cs *controllerSession) ensureNativePresenterLocked(physW, physH int) display.VideoPresenter {
	b := &cs.presenterBridge
	if b.unavailable.Load() {
		return nil
	}
	if b.presenter != nil {
		return b.presenter
	}
	now := time.Now()
	if b.initNowFn != nil {
		now = b.initNowFn()
	}
	if !b.initRetryAfter.IsZero() && now.Before(b.initRetryAfter) {
		return nil
	}
	if b.initAttempted {
		return nil
	}
	b.initAttempted = true
	var handle uintptr
	if b.nativeHandleFn != nil {
		handle = b.nativeHandleFn()
	} else {
		if cs.app == nil {
			b.unavailable.Store(true)
			return nil
		}
		win := cs.app.sessionWin.Load()
		if win == nil || win.IsDestroyed() {
			b.initAttempted = false
			return nil
		}
		handle = win.NativeHandle()
	}
	if handle == 0 {
		// Window HWND/NSView may not be realized on the very first paint;
		// defer without permanently latching Direct Display unavailable.
		b.initAttempted = false
		return nil
	}
	p := newVideoPresenterFn()
	if err := p.Init(handle, max(1, physW), max(1, physH), true); err != nil {
		_ = p.Close()
		if errors.Is(err, display.ErrPresenterUnavailable) || b.initRetryCount >= nativePresenterTransientRetryMax {
			b.unavailable.Store(true)
			return nil
		}
		b.initRetryCount++
		b.initRetryAfter = now.Add(nativePresenterTransientRetryCooldown)
		b.initAttempted = false
		log.Printf("session %s native presenter transient init failure (attempt %d/%d): %v",
			cs.id, b.initRetryCount, nativePresenterTransientRetryMax, err)
		return nil
	}
	p.SetVisible(false)
	if b.holeActive {
		if hp, ok := p.(display.StageHolePresenter); ok {
			hp.SetStageHole(b.holeX, b.holeY, b.holeW, b.holeH)
		}
	}
	if cs.sharpVideoShaderAllowed() {
		prewarmSharpVideoShaderAsync()
	}
	b.presenter = p
	b.initRetryCount = 0
	b.initRetryAfter = time.Time{}
	b.visible = false
	b.needsPresent = true
	b.presentedFrame = nil
	b.presentedSeq = 0
	return p
}

// setStageHole punches a transparent capsule-shaped hole (window points,
// top-left origin) through the native video layer so the collapsed fullscreen
// pull handle rendered by MyGo stays visible over live video. A zero size
// clears the hole. The value is cached so a presenter created later (first
// native frame, reconnect) inherits it.
func (cs *controllerSession) setStageHole(x, y, w, h int) {
	if cs == nil {
		return
	}
	if w <= 0 || h <= 0 {
		x, y, w, h = 0, 0, 0, 0
	}
	active := w > 0 && h > 0
	b := &cs.presenterBridge
	b.mu.Lock()
	if b.holeActive == active && b.holeX == x && b.holeY == y && b.holeW == w && b.holeH == h {
		b.mu.Unlock()
		return
	}
	b.holeActive, b.holeX, b.holeY, b.holeW, b.holeH = active, x, y, w, h
	p := b.presenter
	b.mu.Unlock()
	if p == nil {
		return
	}
	if hp, ok := p.(display.StageHolePresenter); ok {
		hp.SetStageHole(x, y, w, h)
	}
}

func (cs *controllerSession) ensureFramePresentSeq(frame *decodedVideoFrame) uint64 {
	if cs == nil || frame == nil {
		return 0
	}
	if seq := frame.presentSeq.Load(); seq != 0 {
		return seq
	}
	next := cs.presenterBridge.nextFrameSeq.Add(1)
	if frame.presentSeq.CompareAndSwap(0, next) {
		return next
	}
	return frame.presentSeq.Load()
}

func (cs *controllerSession) nativePresentFrameHook(frame *decodedVideoFrame) bool {
	if cs == nil || frame == nil {
		return false
	}
	b := &cs.presenterBridge
	surf, ok := frame.nativeSurface.(media.DecodedSurface)
	if !ok || surf == nil {
		b.mu.Lock()
		p, hide := b.presenter, b.visible
		if p != nil && hide {
			b.visible = false
		}
		b.bitmapSynced, b.needsPresent = true, true
		b.mu.Unlock()
		if p != nil && hide {
			p.SetVisible(false)
		}
		cs.setDirectDisplayActive(false)
		return false
	}

	occluded := cs.stageOccludedHot() // hot path: atomic checks + UI-cached verdict
	b.mu.Lock()
	p := b.presenter
	if occluded || p == nil || b.unavailable.Load() {
		b.mu.Unlock()
		// Populate CPU planes FIRST while the native presenter is still visible
		// so the GPU readback stall never exposes a blank/stale MyGo surface.
		synced := cs.populateFrameFromDecodedSurface(frame, surf)
		b.mu.Lock()
		if synced {
			b.bitmapSynced = true
		}
		b.mu.Unlock()
		cs.scheduleOccludedPresenterHide()
		cs.setDirectDisplayActive(false)
		return false
	}
	wasVisible := b.visible
	b.mu.Unlock()

	var presentErr error
	madeVisible := false
	if !wasVisible {
		if psp, ok := p.(display.PrimeAndShowPresenter); ok {
			presentErr = psp.PrimeAndShowSurface(context.Background(), surf)
			if presentErr == nil {
				madeVisible = true
			}
		} else if pp, ok := p.(display.PrimeablePresenter); ok {
			presentErr = pp.PrimeSurface(context.Background(), surf)
			if presentErr == nil {
				p.SetVisible(true)
				madeVisible = true
			}
		} else {
			p.SetVisible(true)
			madeVisible = true
			presentErr = p.PresentSurface(context.Background(), surf)
		}
	} else {
		presentErr = p.PresentSurface(context.Background(), surf)
	}
	if presentErr != nil {
		cs.populateFrameFromDecodedSurface(frame, surf)
		b.mu.Lock()
		hide := (b.visible || madeVisible) && b.presenter == p
		if hide {
			b.visible = false
		}
		b.bitmapSynced, b.needsPresent = true, true
		b.mu.Unlock()
		if hide {
			p.SetVisible(false)
		}
		cs.setDirectDisplayActive(false)
		return false
	}
	frameSeq := cs.ensureFramePresentSeq(frame)
	b.mu.Lock()
	if b.presenter != p {
		b.mu.Unlock()
		return false
	}
	b.visible, b.bitmapSynced, b.needsPresent, b.presentedFrame = true, false, false, frame
	if frameSeq > b.presentedSeq {
		b.presentedSeq = frameSeq
	}
	b.hideGen++
	b.deferredHide = false
	b.fallbackDrawn = false
	b.hideFallbackRetries = 0
	b.mu.Unlock()
	cs.setDirectDisplayActive(true)
	return true
}

// tryPresentNativeFastPath submits a decoded GPU surface directly to the
// already-visible Route B native presenter (macOS CAMetalLayer / Windows D3D11
// child HWND swapchain) from videoDisplayLoop, bypassing sessionWin.Invalidate()
// and a full MyGo UI main-thread rebuild + extra VSync hop on every frame.
func (cs *controllerSession) tryPresentNativeFastPath(frame *decodedVideoFrame, nextStatus string) bool {
	if cs == nil || frame == nil || !cs.isActiveTab() || !cs.firstFrameReady.Load() || cs.stageOccludedHot() {
		return false
	}
	surf, ok := frame.nativeSurface.(media.DecodedSurface)
	if !ok || surf == nil {
		return false
	}
	srcW, srcH := frameSourceDimensions(frame)
	if srcW > 0 && srcH > 0 {
		if int32(srcW) != cs.remoteVideoWidth.Load() || int32(srcH) != cs.remoteVideoHeight.Load() {
			// Resolution changed: route through UI commit path so window aspect snaps cleanly.
			return false
		}
	}
	b := &cs.presenterBridge
	b.mu.Lock()
	p := b.presenter
	ready := p != nil && b.visible && !b.needsPresent && !b.unavailable.Load()
	b.mu.Unlock()
	if !ready {
		return false
	}

	cs.videoPresent.mu.Lock()
	hasPending := cs.videoPresent.pending != nil
	prevPres := cs.videoPresent.presented
	cs.videoPresent.mu.Unlock()
	if hasPending {
		return false
	}
	// Stamp the outgoing videoPresent.presented frame BEFORE this newer frame so
	// an idle UI repaint hitting the window between b.presentedFrame update and
	// videoPresent.presented swap cannot mistake prevPres for a newer frame.
	if prevPres != nil {
		cs.ensureFramePresentSeq(prevPres)
	}
	frameSeq := cs.ensureFramePresentSeq(frame)

	stageAt := time.Now()
	if err := p.PresentSurface(context.Background(), surf); err != nil {
		return false
	}
	displayAt := time.Now()

	b.mu.Lock()
	stillActive := b.presenter == p && b.visible && !b.needsPresent && !cs.stageOccludedHot()
	if stillActive {
		b.bitmapSynced = false
		b.fallbackDrawn = false
		b.presentedFrame = frame
		if frameSeq > b.presentedSeq {
			b.presentedSeq = frameSeq
		}
	}
	b.mu.Unlock()
	if !stillActive {
		return false
	}
	// Record direct-present timings only after confirming direct presentation
	// won the race against occlusion, avoiding double-counting with stageVideoFrame.
	cs.videoTimings.markStage(stageAt)
	cs.videoTimings.setFastPathProbe(true)
	cs.videoTimings.markDisplay(displayAt)

	cs.videoPresent.mu.Lock()
	if old := cs.videoPresent.presented; old != nil && (old.rgba != nil || old.image != nil) {
		// Fast path does not overwrite cs.bitmap, so keep old's CPU buffer
		// out of cs.videoFree while cs.bitmap may still alias it.
		old.keepBuffer = true
	}
	prev := cs.retirePresentedFrameLocked(cs.videoPresent.presented)
	cs.videoPresent.presented = frame
	cs.videoPresent.mu.Unlock()
	if prev != nil {
		if prev.keepBuffer {
			if prev.onRecycle != nil {
				fn := prev.onRecycle
				prev.onRecycle = nil
				fn()
			}
		} else if !cs.captureOwnedFramePreview(prev) {
			cs.recycleVideoBuffer(prev)
		}
	}
	cs.renderedFrameCount.Add(1)
	cs.lastRenderedFrameAt.Store(displayAt.UnixNano())
	if cs.hasTransientDesktopWarning.Load() {
		cs.clearTransientDesktopWarningIfActive()
	}
	cs.setDirectDisplayActive(true)
	if nextStatus != "" {
		cs.markUIStateDirty()
		cs.updateSessionUI(func() {
			if cs.app != nil && cs.app.hasSession(cs) {
				cs.status = nextStatus
			}
		})
	}
	return true
}

func (cs *controllerSession) nativeStageDrawHook(r, dstRect ui.Rect, srcW, srcH int, dpr float64, fitMode int, panX, panY float32) bool {
	_ = dstRect
	_ = srcW
	_ = srcH
	if cs == nil || r.W <= 0 || r.H <= 0 {
		return false
	}
	if dpr <= 0 {
		dpr = 1.0
	}
	physX := int(math.Round(float64(r.X) * dpr))
	physY := int(math.Round(float64(r.Y) * dpr))
	physW := max(1, int(math.Round(float64(r.W)*dpr)))
	physH := max(1, int(math.Round(float64(r.H)*dpr)))

	b := &cs.presenterBridge
	if cs.refreshOccludedUIPartAndCheck() {
		b.mu.Lock()
		p := b.presenter
		needSync := p != nil && !b.bitmapSynced
		b.mu.Unlock()
		if needSync {
			// Sync the latest presented GPU surface into cs.bitmap BEFORE hiding
			// the native presenter HWND so MyGo paints a fresh frame immediately
			// instead of flashing blank/stale during GPU readback.
			if cs.syncPresentedSurfaceToBitmap() {
				b.mu.Lock()
				b.bitmapSynced = true
				b.mu.Unlock()
			}
		}
		cs.scheduleOccludedPresenterHide()
		cs.setDirectDisplayActive(false)
		return false
	}

	// Lazily allocate the native presenter ONLY when a real non-nil
	// media.DecodedSurface is actually being presented so VP8/VP9/FFmpeg-AV1
	// and connecting screens never create or show a Metal/DXGI swapchain.
	cs.videoPresent.mu.Lock()
	presCheck := cs.videoPresent.presented
	hasNativeCheck := false
	if presCheck != nil && presCheck.nativeSurface != nil {
		if surfCheck, ok := presCheck.nativeSurface.(media.DecodedSurface); ok && surfCheck != nil {
			hasNativeCheck = true
		}
	}
	cs.videoPresent.mu.Unlock()
	if !hasNativeCheck {
		b.mu.Lock()
		p := b.presenter
		hide := p != nil && b.visible
		if hide {
			b.visible = false
		}
		b.needsPresent = true
		b.mu.Unlock()
		if hide {
			p.SetVisible(false)
		}
		cs.setDirectDisplayActive(false)
		return false
	}

	b.mu.Lock()
	p := cs.ensureNativePresenterLocked(physW, physH)
	if p == nil {
		b.mu.Unlock()
		b.directActive.Store(false)
		return false
	}

	vp := display.ViewportState{
		X: physX, Y: physY, W: physW, H: physH,
		Mode: mapDisplayScaleMode(fitMode), PanX: float64(panX), PanY: float64(panY),
	}
	vpChanged := !b.hasVP || b.lastVP != vp
	wasVisible := b.visible
	needPresent, lastPresented, lastPresentedSeq := !wasVisible || b.needsPresent, b.presentedFrame, b.presentedSeq
	var vpDeferGen uint64
	var vpPostFn func(func())
	var vpComposeWait func()
	vpDeferred := false
	if vpChanged && wasVisible && b.hasVP && viewportShrinksCoveredRect(b.lastVP, vp) {
		postFn := b.deferViewportPostFn
		composeWait := b.deferViewportComposeWaitFn
		if postFn == nil && presenterHideNeedsCompositionBarrier && cs.app != nil && cs.app.sessionWin.Load() != nil {
			postFn = func(fn func()) { go mygo.RunOnMain(fn) }
			if composeWait == nil {
				composeWait = awaitPresenterHideComposition
			}
		}
		if postFn != nil {
			vpDeferred = true
			alreadyPending := b.hasPendingViewport
			b.pendingViewport = vp
			b.hasPendingViewport = true
			if !alreadyPending {
				b.viewportGen++
				vpDeferGen = b.viewportGen
				vpPostFn = postFn
				vpComposeWait = composeWait
			}
		}
	} else if b.hasPendingViewport {
		b.hasPendingViewport = false
		b.viewportGen++
	}
	b.mu.Unlock()

	if vpPostFn != nil {
		cs.dispatchDeferredViewportShrink(vpDeferGen, vpPostFn, vpComposeWait)
	}

	vpApplied := false
	if vpChanged && !vpDeferred {
		if vpErr := p.SetViewport(vp.X, vp.Y, vp.W, vp.H, vp.Mode, vp.PanX, vp.PanY); vpErr == nil {
			vpApplied = true
			b.mu.Lock()
			if b.presenter == p {
				b.lastVP, b.hasVP = vp, true
			}
			b.mu.Unlock()
		} else {
			b.mu.Lock()
			now := time.Now()
			if now.Sub(b.lastVPErrLogAt) >= 2*time.Second {
				b.lastVPErrLogAt = now
				log.Printf("session %s native presenter SetViewport(%dx%d) failed: %v", cs.id, vp.W, vp.H, vpErr)
			}
			b.mu.Unlock()
		}
	}
	// Pin the currently presented frame briefly under cs.videoPresent.mu, then
	// perform all D3D/HWND work (PrimeSurface/PresentSurface/SetVisible) OUTSIDE
	// cs.videoPresent.mu so videoDisplayLoop is never blocked during popover close.
	pres := cs.pinPresentedFrame()
	if pres != nil {
		defer cs.unpinPresentedFrame(pres)
	}
	var surf media.DecodedSurface
	var hasNative bool
	if pres != nil && pres.nativeSurface != nil {
		surf, hasNative = pres.nativeSurface.(media.DecodedSurface)
	}
	var presentErr error
	madeVisible := false
	var presSeq uint64
	if hasNative {
		presSeq = pres.presentSeq.Load()
	}
	stalePresented := presSeq > 0 && lastPresentedSeq > 0 && presSeq < lastPresentedSeq
	// Re-present whenever SetViewport succeeded (Windows ResizeBuffers clears
	// swapchain back buffers), visibility transitioned, or a new frame arrived.
	// Do NOT re-present an older frame over a newer fast-path frame during an
	// idle UI repaint race between b.presentedFrame and videoPresent.presented.
	if hasNative && (needPresent || vpApplied || (pres != lastPresented && !stalePresented)) {
		presSeq = cs.ensureFramePresentSeq(pres)
		if !wasVisible {
			if psp, ok := p.(display.PrimeAndShowPresenter); ok {
				presentErr = psp.PrimeAndShowSurface(context.Background(), surf)
				if presentErr == nil {
					madeVisible = true
				}
			} else if pp, ok := p.(display.PrimeablePresenter); ok {
				presentErr = pp.PrimeSurface(context.Background(), surf)
				if presentErr == nil {
					p.SetVisible(true)
					madeVisible = true
				}
			} else {
				p.SetVisible(true)
				madeVisible = true
				presentErr = p.PresentSurface(context.Background(), surf)
			}
		} else {
			presentErr = p.PresentSurface(context.Background(), surf)
		}
		if presentErr != nil && cs.bitmap != nil {
			if isYUV, ok := syncDecodedSurfaceToBitmap(cs.bitmap, surf); ok {
				cs.bitmapIsYUV.Store(isYUV)
				cs.bitmapFrameGen.Add(1)
			}
		}
	}
	if hasNative && presentErr == nil && !b.unavailable.Load() && cs.refreshOccludedUIPartAndCheck() {
		b.mu.Lock()
		needSync := b.presenter == p && !b.bitmapSynced
		if madeVisible && b.presenter == p {
			b.visible = true
		}
		b.mu.Unlock()
		if needSync {
			if cs.syncPresentedSurfaceToBitmap() {
				b.mu.Lock()
				b.bitmapSynced = true
				b.mu.Unlock()
			}
		}
		cs.scheduleOccludedPresenterHide()
		cs.setDirectDisplayActive(false)
		return false
	}
	if !hasNative || presentErr != nil || b.unavailable.Load() {
		b.mu.Lock()
		hide := (b.visible || madeVisible) && b.presenter == p
		if hide {
			b.visible = false
		}
		b.needsPresent = true
		b.bitmapSynced = b.bitmapSynced || presentErr != nil
		b.mu.Unlock()
		if hide {
			p.SetVisible(false)
		}
		cs.setDirectDisplayActive(false)
		return false
	}
	b.mu.Lock()
	if b.presenter != p {
		b.mu.Unlock()
		return false
	}
	b.visible, b.needsPresent, b.bitmapSynced = true, false, false
	if !stalePresented {
		b.presentedFrame = pres
		if presSeq > b.presentedSeq {
			b.presentedSeq = presSeq
		}
	}
	b.hideGen++
	b.deferredHide = false
	b.fallbackDrawn = false
	b.hideFallbackRetries = 0
	b.mu.Unlock()
	if !wasVisible && !madeVisible {
		p.SetVisible(true)
	}
	cs.setDirectDisplayActive(true)
	return true
}

func (cs *controllerSession) syncPresentedSurfaceToBitmap() bool {
	if cs == nil || cs.bitmap == nil {
		return false
	}
	frame := cs.pinPresentedFrame()
	if frame == nil {
		return false
	}
	defer cs.unpinPresentedFrame(frame)
	// Fast-path direct frames only carry nativeSurface; decode into an
	// isolated local frame rather than mutating the shared pinned frame (which
	// videoDisplayLoop may concurrently retire via tryPresentNativeFastPath)
	// and never pool the buffer aliased by cs.bitmap.
	if surf, ok := frame.nativeSurface.(media.DecodedSurface); ok && surf != nil {
		if isYUV, synced := syncDecodedSurfaceToBitmap(cs.bitmap, surf); synced {
			cs.bitmapIsYUV.Store(isYUV)
			cs.bitmapFrameGen.Add(1)
			return true
		}
	}
	if frame.rgba != nil {
		cs.bitmap.Update(frame.rgba)
		cs.bitmapIsYUV.Store(false)
		cs.bitmapFrameGen.Add(1)
		return true
	} else if frame.image != nil {
		cs.bitmap.UpdateYUV(frame.image)
		cs.bitmapIsYUV.Store(true)
		cs.bitmapFrameGen.Add(1)
		return true
	}
	return false
}

func syncDecodedSurfaceToBitmap(bitmap *ui.Bitmap, surf media.DecodedSurface) (isYUV bool, ok bool) {
	if bitmap == nil || surf == nil {
		return false, false
	}
	var tmp decodedVideoFrame
	if !populateFrameFromDecodedSurfaceWithPool(&tmp, surf, nil) {
		return false, false
	}
	if tmp.rgba != nil {
		bitmap.Update(tmp.rgba)
		return false, true
	}
	if tmp.image != nil {
		bitmap.UpdateYUV(tmp.image)
		return true, true
	}
	return false, false
}

func (cs *controllerSession) populateFrameFromDecodedSurface(df *decodedVideoFrame, surf media.DecodedSurface) bool {
	var pool chan []byte
	if cs != nil {
		pool = cs.videoFree
	}
	return populateFrameFromDecodedSurfaceWithPool(df, surf, pool)
}

func acquireVideoReadbackBuffer(pool chan []byte, need int) []byte {
	if pool != nil {
		select {
		case buf := <-pool:
			if cap(buf) >= need {
				return buf[:need]
			}
		default:
		}
	}
	return make([]byte, need)
}

func returnVideoReadbackBuffer(pool chan []byte, buf []byte) {
	if pool == nil || len(buf) == 0 {
		return
	}
	select {
	case pool <- buf:
	default:
	}
}

func populateFrameFromDecodedSurface(df *decodedVideoFrame, surf media.DecodedSurface) bool {
	return populateFrameFromDecodedSurfaceWithPool(df, surf, nil)
}

func populateFrameFromDecodedSurfaceWithPool(df *decodedVideoFrame, surf media.DecodedSurface, pool chan []byte) bool {
	if df == nil || surf == nil {
		return false
	}
	if df.image != nil || df.rgba != nil {
		return true
	}
	planes, strides, ok := surf.CPUPlanes()
	if !ok || len(planes) == 0 {
		return false
	}
	w, h := surf.Size()
	if w <= 0 || h <= 0 {
		return false
	}
	switch surf.Format() {
	case media.PixelFormatNV12:
		if len(planes) < 2 || len(strides) < 2 {
			return false
		}
		fullRange, bt601 := false, false
		if cm, ok := surf.(media.ColorMetadataSurface); ok {
			fullRange, bt601 = cm.ColorMetadata()
		}
		matrix := ui.BT709
		if bt601 {
			matrix = ui.BT601
		}
		df.image = &ui.YUVImage{
			Format:    ui.NV12,
			Width:     w,
			Height:    h,
			FullRange: fullRange,
			Planes:    [3][]byte{planes[0], planes[1], nil},
			Strides:   [3]int{strides[0], strides[1], 0},
			Matrix:    matrix,
		}
		df.sourceWidth, df.sourceHeight = w, h
		return true
	case media.PixelFormatY444:
		if len(planes) < 2 || len(strides) < 2 {
			return false
		}
		buf := acquireVideoReadbackBuffer(pool, w*h*4)
		if !convertY444BiPlanarToRGBA(buf, planes[0], strides[0], planes[1], strides[1], w, h) {
			returnVideoReadbackBuffer(pool, buf)
			return false
		}
		df.buffer = buf
		df.rgba = &image.RGBA{Pix: buf, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
		df.sourceWidth, df.sourceHeight = w, h
		return true
	case media.PixelFormatAYUV:
		if len(planes) < 1 || len(strides) < 1 {
			return false
		}
		buf := acquireVideoReadbackBuffer(pool, w*h*4)
		if !convertAYUVToRGBA(buf, planes[0], strides[0], w, h) {
			returnVideoReadbackBuffer(pool, buf)
			return false
		}
		df.buffer = buf
		df.rgba = &image.RGBA{Pix: buf, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
		df.sourceWidth, df.sourceHeight = w, h
		return true
	case media.PixelFormatRGBA, media.PixelFormatBGRA:
		buf := acquireVideoReadbackBuffer(pool, w*h*4)
		copyStridedRGBA(buf, planes[0], strides[0], w, h, surf.Format() == media.PixelFormatBGRA)
		df.buffer = buf
		df.rgba = &image.RGBA{Pix: buf, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
		df.sourceWidth, df.sourceHeight = w, h
		return true
	default:
		return false
	}
}

func bt709LimitedYUVToRGB(yVal, uVal, vVal byte) (r, g, b byte) {
	yy := int32(yVal) - 16
	if yy < 0 {
		yy = 0
	}
	yScaled := 76309 * yy
	uu := int32(uVal) - 128
	vv := int32(vVal) - 128
	r = clampByte((yScaled + 117489*vv + 32768) >> 16)
	g = clampByte((yScaled - 13975*uu - 34925*vv + 32768) >> 16)
	b = clampByte((yScaled + 138438*uu + 32768) >> 16)
	return r, g, b
}

func convertY444BiPlanarToRGBA(dst, yPlane []byte, yStride int, uvPlane []byte, uvStride, w, h int) bool {
	if w <= 0 || h <= 0 || yStride < w || uvStride < w*2 ||
		len(dst) < w*h*4 || len(yPlane) < yStride*(h-1)+w || len(uvPlane) < uvStride*(h-1)+w*2 {
		return false
	}
	for y := 0; y < h; y++ {
		yRow := yPlane[y*yStride : y*yStride+w]
		uvRow := uvPlane[y*uvStride : y*uvStride+w*2]
		dRow := dst[y*w*4 : (y+1)*w*4]
		for x := 0; x < w; x++ {
			r, g, b := bt709LimitedYUVToRGB(yRow[x], uvRow[x*2], uvRow[x*2+1])
			off := x * 4
			dRow[off+0] = r
			dRow[off+1] = g
			dRow[off+2] = b
			dRow[off+3] = 255
		}
	}
	return true
}

func convertAYUVToRGBA(dst, src []byte, srcStride, w, h int) bool {
	rowBytes := w * 4
	if w <= 0 || h <= 0 || srcStride < rowBytes || len(dst) < rowBytes*h || len(src) < srcStride*(h-1)+rowBytes {
		return false
	}
	for y := 0; y < h; y++ {
		sRow := src[y*srcStride : y*srcStride+rowBytes]
		dRow := dst[y*rowBytes : (y+1)*rowBytes]
		for x := 0; x < rowBytes; x += 4 {
			// DXGI_FORMAT_AYUV / MFVideoFormat_AYUV little-endian byte order:
			// byte0=V(Cr), byte1=U(Cb), byte2=Y, byte3=A.
			r, g, b := bt709LimitedYUVToRGB(sRow[x+2], sRow[x+1], sRow[x+0])
			dRow[x+0] = r
			dRow[x+1] = g
			dRow[x+2] = b
			dRow[x+3] = 255
		}
	}
	return true
}

func copyStridedRGBA(dst, src []byte, srcStride, w, h int, swapRB bool) {
	rowBytes := w * 4
	if srcStride < rowBytes || len(dst) < rowBytes*h || len(src) < srcStride*(h-1)+rowBytes {
		return
	}
	for y := 0; y < h; y++ {
		s := src[y*srcStride : y*srcStride+rowBytes]
		d := dst[y*rowBytes : (y+1)*rowBytes]
		if !swapRB {
			copy(d, s)
			continue
		}
		for x := 0; x < rowBytes; x += 4 {
			d[x+0], d[x+1], d[x+2], d[x+3] = s[x+2], s[x+1], s[x+0], s[x+3]
		}
	}
}

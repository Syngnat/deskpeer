package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/display"
	"syngnat.top/deskpeer/internal/media"
)

func TestComputeIMECaretRectFitFollowsRemotePointer(t *testing.T) {
	// 1920x1080 source letterboxed in a 1000x1000 stage: draw 1000x562.5 at
	// y=218.75. Remote pointer at (0.5,0.5) must land mid-draw, not (0,0).
	bounds := ui.Rect{X: 0, Y: 0, W: 1000, H: 1000}
	r := computeIMECaretRect(bounds, 0.5, 0.5, sessionFitContain, 1920, 1080, 0, 0, 0, 0, 1)
	if r.X < 499 || r.X > 501 {
		t.Fatalf("fit caret X = %v, want ~500", r.X)
	}
	if r.Y < 499 || r.Y > 501 {
		t.Fatalf("fit caret Y = %v, want ~500", r.Y)
	}
	if r.H != imeCaretHeight {
		t.Fatalf("caret H = %v, want %d", r.H, imeCaretHeight)
	}
}

func TestComputeIMECaretRectFillAndActual(t *testing.T) {
	bounds := ui.Rect{X: 0, Y: 0, W: 800, H: 600}
	fill := computeIMECaretRect(bounds, 0.25, 0.75, sessionFitFill, 1920, 1080, 0, 0, 0, 0, 1)
	if fill.X != 200 || fill.Y != 450 {
		t.Fatalf("fill caret = (%v,%v), want (200,450)", fill.X, fill.Y)
	}
	actual := computeIMECaretRect(bounds, 0.5, 0.5, sessionFitActual, 1920, 1080, 400, 300, 0, 0, 1)
	if actual.X < 399 || actual.X > 401 || actual.Y < 299 || actual.Y > 301 {
		t.Fatalf("actual caret = (%v,%v), want ~(400,300) center of the 400x300 box", actual.X, actual.Y)
	}
}

func TestComputeIMECaretRectClampsAndFallsBack(t *testing.T) {
	// Empty bounds fall back to the top-left so IME never gets NaN.
	r := computeIMECaretRect(ui.Rect{}, 0.9, 0.9, sessionFitContain, 1920, 1080, 0, 0, 0, 0, 1)
	if r.X != 0 || r.Y != 0 {
		t.Fatalf("empty bounds caret = (%v,%v), want (0,0)", r.X, r.Y)
	}
	// Out-of-range normalized input is clamped inside the stage.
	r = computeIMECaretRect(ui.Rect{W: 100, H: 100}, 2, -1, sessionFitFill, 1920, 1080, 0, 0, 0, 0, 1)
	if r.X > 99 || r.Y < 0 {
		t.Fatalf("clamped caret = (%v,%v), want inside [0,99]", r.X, r.Y)
	}
}

func TestIMEPreeditSplitPositionAndLifecycle(t *testing.T) {
	before, after := splitIMEPreeditText("zai'xian", 3)
	if before != "zai" || after != "'xian" {
		t.Fatalf("splitIMEPreeditText mid = (%q,%q), want (zai,'xian)", before, after)
	}
	before, after = splitIMEPreeditText("在线gengxin", 2)
	if before != "在线" || after != "gengxin" {
		t.Fatalf("splitIMEPreeditText rune-safe = (%q,%q), want (在线,gengxin)", before, after)
	}
	before, after = splitIMEPreeditText("nihao", -1)
	if before != "nihao" || after != "" {
		t.Fatalf("splitIMEPreeditText negative caret = (%q,%q), want (nihao,'')", before, after)
	}

	bounds := ui.Rect{W: 1000, H: 700}
	// Normal caret: preedit pill sits directly above the caret (above candidate box).
	left, top := computeIMEPreeditPosition(bounds, ui.Rect{X: 300, Y: 400, W: 1, H: 16}, 120, 30)
	if top >= 400 || left < 8 || left+120 > 1000 {
		t.Fatalf("normal preedit pos = (%v,%v), want above y=400 and inside stage", left, top)
	}
	// Near top edge: flips below caret so it is not clipped off-screen.
	_, topNearEdge := computeIMEPreeditPosition(bounds, ui.Rect{X: 200, Y: 10, W: 1, H: 16}, 120, 30)
	if topNearEdge < 26 {
		t.Fatalf("top-edge preedit top = %v, want flipped below caret (>=26)", topNearEdge)
	}
	// Near right edge: clamps horizontally inside bounds.
	leftNearRight, _ := computeIMEPreeditPosition(bounds, ui.Rect{X: 990, Y: 300, W: 1, H: 16}, 140, 30)
	if leftNearRight+140 > bounds.W {
		t.Fatalf("right-edge preedit left = %v overflows stage width %v", leftNearRight, bounds.W)
	}

	// End-to-end compose -> snapshot + occlusion -> commit clears preedit pill
	// immediately while holding occlusion across rapid word transitions (L-146).
	prevHold := imeComposeHoldDuration
	imeComposeHoldDuration = 35 * time.Millisecond
	t.Cleanup(func() { imeComposeHoldDuration = prevHold })

	cs, _, _ := newTestIMESession(t, false)
	t.Cleanup(cs.clearIMEOccludeHold)
	cs.firstFrameReady.Store(true)
	if isVideoStageOccluded(cs) {
		t.Fatal("idle session should not be occluded")
	}
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputCompose, Text: "zaixian", Caret: 4})
	gotText, gotCaret := cs.imeComposeSnapshot()
	if gotText != "zaixian" || gotCaret != 4 {
		t.Fatalf("imeComposeSnapshot = (%q,%d), want (zaixian,4)", gotText, gotCaret)
	}
	if !isVideoStageOccluded(cs) {
		t.Fatal("active IME composition must occlude native presenter so preedit overlay renders on top")
	}
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputText, Text: "在线"})
	if text, _ := cs.imeComposeSnapshot(); text != "" {
		t.Fatalf("imeComposeSnapshot after commit = %q, want empty", text)
	}
	if !isVideoStageOccluded(cs) {
		t.Fatal("IME commit must hold occlusion across brief word gaps to prevent HWND hide/show flicker")
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && isVideoStageOccluded(cs) {
		time.Sleep(5 * time.Millisecond)
	}
	if isVideoStageOccluded(cs) {
		t.Fatal("IME occlusion hold must clear automatically once typing pauses")
	}
	// Focus loss / releaseHeldKeys must immediately clear both preedit text and hold.
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputCompose, Text: "pinyin", Caret: 6})
	cs.releaseHeldKeys()
	if text, _ := cs.imeComposeSnapshot(); text != "" {
		t.Fatalf("imeComposeSnapshot after releaseHeldKeys = %q, want empty", text)
	}
	if isVideoStageOccluded(cs) {
		t.Fatal("releaseHeldKeys must clear IME occlusion hold immediately")
	}
}

// TestIMEContinuousTypingAvoidsPresenterToggleAndPrimesBeforeShow guards the
// 2026-12-14 field report ("更新了最新版了，现在打字画面一闪一闪的"):
//  1. Syncs bitmap from GPU surface BEFORE calling SetVisible(false).
//  2. Typing multiple consecutive Chinese words + mid-sentence ASCII keeps the
//     native child HWND stably hidden with ZERO hide/show toggles between words.
//  3. After typing pauses, PrimeSurface renders the live frame into the hidden
//     swapchain BEFORE SetVisible(true) so no stale pre-typing buffer flashes.
func TestIMEContinuousTypingAvoidsPresenterToggleAndPrimesBeforeShow(t *testing.T) {
	prevHold := imeComposeHoldDuration
	imeComposeHoldDuration = 250 * time.Millisecond
	t.Cleanup(func() { imeComposeHoldDuration = prevHold })

	mockP := display.NewMockPresenter()
	prevFactory := newVideoPresenterFn
	newVideoPresenterFn = func() display.VideoPresenter { return mockP }
	t.Cleanup(func() { newVideoPresenterFn = prevFactory })

	a := &app{}
	cs, _, _ := newTestIMESession(t, false)
	cs.app = a
	cs.id = "ime-flicker-test"
	cs.done = make(chan struct{})
	t.Cleanup(cs.clearIMEOccludeHold)
	a.session = cs
	a.activeSessionID = cs.id
	a.sessions = []*controllerSession{cs}
	cs.activeTab.Store(true)
	cs.firstFrameReady.Store(true)
	cs.initNativePresenterBridge()
	cs.videoPresent.invalidateFn = func() {}
	cs.presenterBridge.mu.Lock()
	cs.presenterBridge.presenter = mockP
	cs.presenterBridge.initAttempted = true
	cs.presenterBridge.visible = false
	cs.presenterBridge.needsPresent = true
	cs.presenterBridge.mu.Unlock()
	if err := mockP.Init(0xCAFE, 1920, 1080, true); err != nil {
		t.Fatalf("mockP.Init: %v", err)
	}
	mockP.SetVisible(false)

	stageRect := ui.Rect{X: 0, Y: 0, W: 960, H: 540}
	// Verify CPUPlanes() runs while presenter is STILL visible on the initial
	// visible -> occluded transition (prevents blank/stale MyGo flash).
	var cpuPlanesSawVisible bool
	var cpuPlanesChecked bool
	makeSurf := func(id uintptr, checkOrder bool) *decodedVideoFrame {
		var surf media.DecodedSurface = &mockDecodedSurfaceStub{w: 1920, h: 1080, handle: id}
		if checkOrder {
			surf = &orderCheckDecodedSurface{
				mockDecodedSurfaceStub: &mockDecodedSurfaceStub{w: 1920, h: 1080, handle: id},
				onCPUPlanes: func() {
					if !cpuPlanesChecked {
						cpuPlanesChecked = true
						cpuPlanesSawVisible = mockP.Visible()
					}
				},
			}
		}
		return &decodedVideoFrame{
			nativeSurface: surf,
			sourceWidth:   1920,
			sourceHeight:  1080,
		}
	}

	// Idle frame: primes while hidden and then shows presenter cleanly.
	cs.stageVideoFrame(makeSurf(0x1001, false), "", nil)
	cs.commitPendingVideoFrame()
	if !cs.nativeStageDrawHook(stageRect, stageRect, 1920, 1080, 2.0, sessionFitContain, 0.5, 0.5) {
		t.Fatal("expected idle frame to use native presenter")
	}
	if !mockP.Visible() {
		t.Fatal("expected presenter visible on idle frame")
	}
	if mockP.PrimedWhileHidden() != 1 {
		t.Fatalf("initial show PrimedWhileHidden = %d, want 1 (must prime before SetVisible(true))", mockP.PrimedWhileHidden())
	}
	togglesBeforeTyping := mockP.VisibilityToggles()

	// Simulate typing 5 consecutive Chinese words with fresh frames arriving at each step.
	words := []struct{ pinyin, hanzi string }{
		{"gengxin", "更新"},
		{"le", "了"},
		{"zuixin", "最新"},
		{"ban", "版"},
		{"dazi", "打字"},
	}
	for i, w := range words {
		cs.handleInput(nil, ui.InputEvent{Kind: ui.InputCompose, Text: w.pinyin, Caret: len(w.pinyin)})
		cs.stageVideoFrame(makeSurf(uintptr(0x2000+i*2), i == 0), "", nil)
		cs.commitPendingVideoFrame()
		if cs.nativeStageDrawHook(stageRect, stageRect, 1920, 1080, 2.0, sessionFitContain, 0.5, 0.5) {
			t.Fatalf("word %d compose: presenter must stay occluded", i)
		}
		if mockP.Visible() {
			t.Fatalf("word %d compose: presenter unexpectedly visible", i)
		}
		if i == 0 && (!cpuPlanesChecked || !cpuPlanesSawVisible) {
			t.Fatalf("word 0 compose: CPUPlanes must run BEFORE SetVisible(false) (checked=%v sawVisible=%v)", cpuPlanesChecked, cpuPlanesSawVisible)
		}

		// Commit word: preedit disappears immediately, but presenter MUST NOT toggle visible.
		cs.handleInput(nil, ui.InputEvent{Kind: ui.InputText, Text: w.hanzi})
		if txt, _ := cs.imeComposeSnapshot(); txt != "" {
			t.Fatalf("word %d commit: stale preedit %q", i, txt)
		}
		cs.stageVideoFrame(makeSurf(uintptr(0x2001+i*2), false), "", nil)
		cs.commitPendingVideoFrame()
		if cs.nativeStageDrawHook(stageRect, stageRect, 1920, 1080, 2.0, sessionFitContain, 0.5, 0.5) {
			t.Fatalf("word %d commit: presenter toggled back on between words (causes typing flicker)", i)
		}
		if mockP.Visible() {
			t.Fatalf("word %d commit: presenter unexpectedly visible during typing hold", i)
		}
	}

	// Only ONE visibility toggle (visible -> hidden on word 0) across all 5 words!
	if got := mockP.VisibilityToggles() - togglesBeforeTyping; got != 1 {
		t.Fatalf("visibility toggles across 5 typed words = %d, want exactly 1 (zero word-to-word flicker)", got)
	}

	// Once typing pauses past imeComposeHoldDuration, presenter primes the latest
	// frame while hidden and THEN restores visibility without dropping a frame.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && isVideoStageOccluded(cs) {
		time.Sleep(5 * time.Millisecond)
	}
	if isVideoStageOccluded(cs) {
		t.Fatal("IME hold did not expire after typing pause")
	}
	beforePrime := mockP.PrimedWhileHidden()
	beforeDrops := mockP.Stats().DroppedFrames
	cs.stageVideoFrame(makeSurf(0x3001, false), "", nil)
	cs.commitPendingVideoFrame()
	if !cs.nativeStageDrawHook(stageRect, stageRect, 1920, 1080, 2.0, sessionFitContain, 0.5, 0.5) {
		t.Fatal("expected native presenter to resume after typing hold expired")
	}
	if !mockP.Visible() {
		t.Fatal("expected presenter visible after typing hold expired")
	}
	if mockP.PrimedWhileHidden() != beforePrime+1 {
		t.Fatalf("resume after IME hold PrimedWhileHidden = %d -> %d, want +1 (must prime fresh frame before showing)",
			beforePrime, mockP.PrimedWhileHidden())
	}
	if mockP.Stats().DroppedFrames != beforeDrops {
		t.Fatalf("resume after IME hold dropped frames: %d -> %d", beforeDrops, mockP.Stats().DroppedFrames)
	}
}

type orderCheckDecodedSurface struct {
	*mockDecodedSurfaceStub
	onCPUPlanes func()
}

func (s *orderCheckDecodedSurface) CPUPlanes() ([][]byte, []int, bool) {
	if s.onCPUPlanes != nil {
		s.onCPUPlanes()
	}
	return s.mockDecodedSurfaceStub.CPUPlanes()
}

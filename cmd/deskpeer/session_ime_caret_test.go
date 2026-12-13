package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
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

	// End-to-end compose -> snapshot + occlusion -> commit clears both.
	cs, _, _ := newTestIMESession(t, false)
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
	if isVideoStageOccluded(cs) {
		t.Fatal("committing IME text must clear occlusion")
	}
	// Focus loss / releaseHeldKeys must also clear stale preedit text.
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputCompose, Text: "pinyin", Caret: 6})
	cs.releaseHeldKeys()
	if text, _ := cs.imeComposeSnapshot(); text != "" {
		t.Fatalf("imeComposeSnapshot after releaseHeldKeys = %q, want empty", text)
	}
}

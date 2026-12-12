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

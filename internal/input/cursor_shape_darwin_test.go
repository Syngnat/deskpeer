//go:build darwin && cgo

package input

import "testing"

func TestDarwinCursorShapeSupportAndSeedFastPath(t *testing.T) {
	if !CurrentCursorShapeSupported() {
		t.Skip("NSCursor.currentSystemCursor unavailable in this environment")
	}
	shape1, ok1 := CurrentCursorShape()
	if !ok1 || shape1 == "" {
		t.Fatalf("CurrentCursorShape() = (%q, %v), want non-empty shape", shape1, ok1)
	}
	// Second immediate call hits the O(1) CGSCurrentCursorSeed fast path and stays consistent.
	shape2, ok2 := CurrentCursorShape()
	if !ok2 || shape2 != shape1 {
		t.Fatalf("second CurrentCursorShape() = (%q, %v), want (%q, true)", shape2, ok2, shape1)
	}
	// Without calling [NSApplication sharedApplication] (which would poison
	// LaunchServices in DeskPeer --agent, L-209), standard cursor table must
	// still populate both Arrow (default) and IBeam (text) via CGS fallback.
	if !darwinCursorTableHasShape(cursorShapeCodeDefault) {
		t.Fatal("darwin standard cursor table missing default (Arrow) cursor without NSApplication")
	}
	if !darwinCursorTableHasShape(cursorShapeCodeText) {
		t.Fatal("darwin standard cursor table missing text (IBeam) cursor without NSApplication")
	}
}

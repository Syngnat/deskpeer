package input

import "testing"

func TestDarwinMouseMoveDeltaAndHeldClickState(t *testing.T) {
	// First event with no prior position yields zero delta.
	if dx, dy := darwinMouseMoveDelta(false, 0, 0, 320.4, 240.6); dx != 0 || dy != 0 {
		t.Fatalf("initial delta = (%d, %d), want (0, 0)", dx, dy)
	}

	// Slow sub-pixel 250 Hz drag (0.4 pt per step across 10 steps = +4 pt total):
	// integer deltas must accumulate without zero-truncation drift.
	prevX, prevY := 100.0, 200.0
	var sumDX, sumDY int64
	for i := 1; i <= 10; i++ {
		nx := 100.0 + float64(i)*0.4
		ny := 200.0 - float64(i)*0.3
		dx, dy := darwinMouseMoveDelta(true, prevX, prevY, nx, ny)
		sumDX += dx
		sumDY += dy
		prevX, prevY = nx, ny
	}
	if sumDX != 4 || sumDY != -3 {
		t.Fatalf("cumulative sub-pixel drag delta = (%d, %d), want (4, -3)", sumDX, sumDY)
	}

	// Click state mapping for drags: hover -> 0, single/double/triple click drag -> preserved (>= 1).
	states := [3]int64{2, 0, 1}
	if got := darwinHeldClickState(-1, states); got != 0 {
		t.Fatalf("hover clickState = %d, want 0", got)
	}
	if got := darwinHeldClickState(0, states); got != 2 {
		t.Fatalf("left double-click drag clickState = %d, want 2", got)
	}
	if got := darwinHeldClickState(1, states); got != 1 {
		t.Fatalf("right default drag clickState = %d, want 1", got)
	}
}

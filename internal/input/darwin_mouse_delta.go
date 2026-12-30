package input

import "math"

// darwinMouseMoveDelta returns drift-free integer point deltas between the
// previous cursor coordinate and the next coordinate so macOS CGEvent drag and
// move events populate kCGMouseEventDeltaX/Y cleanly even on slow sub-pixel
// high-frequency drags (0.4 pt/event at 250 Hz sums exactly to total distance).
func darwinMouseMoveDelta(hasPrev bool, prevX, prevY, x, y float64) (int64, int64) {
	if !hasPrev {
		return 0, 0
	}
	dx := int64(math.Round(x)) - int64(math.Round(prevX))
	dy := int64(math.Round(y)) - int64(math.Round(prevY))
	return dx, dy
}

func darwinHeldClickState(heldButton int, clickStates [3]int64) int64 {
	if heldButton < 0 || heldButton >= len(clickStates) {
		return 0
	}
	if clickStates[heldButton] > 0 {
		return clickStates[heldButton]
	}
	return 1
}

package uibridge

const (
	FullscreenHandleEdgeTop   uint8 = 0
	FullscreenHandleEdgeLeft  uint8 = 1
	FullscreenHandleEdgeRight uint8 = 2

	FullscreenHandleLongPx       float32 = 68
	FullscreenHandleShortPx      float32 = 22
	FullscreenHandleInsetPx      float32 = 8
	FullscreenHandleMarginX      float32 = 48
	FullscreenHandleMarginTop    float32 = 48
	FullscreenHandleMarginBottom float32 = 72
)

func clampFloat32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// FullscreenHandleRect returns the docked (x, y, w, h) rectangle for the fullscreen
// pull handle on the Top, Left, or Right edge (never Bottom).
func FullscreenHandleRect(edge uint8, pos, winW, winH float32) (x, y, w, h float32) {
	pos = clampFloat32(pos, 0, 1)
	if winW <= 0 {
		winW = 1280
	}
	if winH <= 0 {
		winH = 800
	}
	switch edge {
	case FullscreenHandleEdgeLeft:
		w, h = FullscreenHandleShortPx, FullscreenHandleLongPx
		minY := min(FullscreenHandleMarginTop, max(0, (winH-h)/2))
		maxY := max(minY, winH-h-FullscreenHandleMarginBottom)
		return FullscreenHandleInsetPx, minY + pos*(maxY-minY), w, h
	case FullscreenHandleEdgeRight:
		w, h = FullscreenHandleShortPx, FullscreenHandleLongPx
		minY := min(FullscreenHandleMarginTop, max(0, (winH-h)/2))
		maxY := max(minY, winH-h-FullscreenHandleMarginBottom)
		return max(0, winW-w-FullscreenHandleInsetPx), minY + pos*(maxY-minY), w, h
	default:
		w, h = FullscreenHandleLongPx, FullscreenHandleShortPx
		minX := min(FullscreenHandleMarginX, max(0, (winW-w)/2))
		maxX := max(minX, winW-w-minX)
		return minX + pos*(maxX-minX), FullscreenHandleInsetPx, w, h
	}
}

// SnapFullscreenHandle snaps a dragged handle center point to the nearest allowed
// edge among Top, Left, and Right (never Bottom) and returns its normalized 0..1 position.
func SnapFullscreenHandle(centerX, centerY, winW, winH float32) (edge uint8, pos float32) {
	if winW <= 0 {
		winW = 1280
	}
	if winH <= 0 {
		winH = 800
	}
	dTop := max(centerY, 0)
	dLeft := max(centerX, 0)
	dRight := max(winW-centerX, 0)

	if dTop <= dLeft && dTop <= dRight {
		w := FullscreenHandleLongPx
		minX := min(FullscreenHandleMarginX, max(0, (winW-w)/2))
		maxX := max(minX, winW-w-minX)
		span := max(maxX-minX, 1)
		return FullscreenHandleEdgeTop, clampFloat32((centerX-w/2-minX)/span, 0, 1)
	}
	h := FullscreenHandleLongPx
	minY := min(FullscreenHandleMarginTop, max(0, (winH-h)/2))
	maxY := max(minY, winH-h-FullscreenHandleMarginBottom)
	span := max(maxY-minY, 1)
	p := clampFloat32((centerY-h/2-minY)/span, 0, 1)
	if dLeft <= dRight {
		return FullscreenHandleEdgeLeft, p
	}
	return FullscreenHandleEdgeRight, p
}

// FullscreenSideCapsuleTop computes the clamped Y coordinate for a side-expanded floating
// capsule centered around the handle's vertical position.
func FullscreenSideCapsuleTop(pos, winH, capsuleH float32) float32 {
	if winH <= 0 {
		winH = 800
	}
	_, hy, _, hh := FullscreenHandleRect(FullscreenHandleEdgeLeft, pos, 1280, winH)
	centerY := hy + hh/2
	top := centerY - capsuleH/2
	maxTop := max(12, winH-capsuleH-12)
	return clampFloat32(top, 12, maxTop)
}

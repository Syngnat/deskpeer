package main

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

// cubicBezierPoint evaluates a cubic Bezier curve at parameter t in [0, 1].
func cubicBezierPoint(x0, y0, cx1, cy1, cx2, cy2, x1, y1, t float32) (float32, float32) {
	u := 1 - t
	tt := t * t
	uu := u * u
	uuu := uu * u
	ttt := tt * t
	x := uuu*x0 + 3*uu*t*cx1 + 3*u*tt*cx2 + ttt*x1
	y := uuu*y0 + 3*uu*t*cy1 + 3*u*tt*cy2 + ttt*y1
	return x, y
}

func clampF32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func withAlpha(c ui.Color, alpha float32) ui.Color {
	return ui.RGBA(c.R, c.G, c.B, alpha)
}

func drawFlushSocket(painter *ui.Painter, x, y float32, ringColor, fillColor ui.Color) {
	painter.Fill(ui.Rect{X: x - 5.5, Y: y - 5.5, W: 11, H: 11}, withAlpha(ringColor, 0.14), 5.5)
	painter.Fill(ui.Rect{X: x - 3.5, Y: y - 3.5, W: 7, H: 7}, fillColor, 3.5)
	painter.Stroke(ui.Rect{X: x - 3.5, Y: y - 3.5, W: 7, H: 7}, ringColor, 3.5, 1.4)
	painter.Fill(ui.Rect{X: x - 1.2, Y: y - 1.2, W: 2.4, H: 2.4}, ringColor, 1.2)
}

// hasActiveRemoteSession reports whether this desktop process currently owns an
// open remote-control session window or any live controller session tab.
func (a *app) hasActiveRemoteSession() bool {
	if a == nil {
		return false
	}
	if a.sessionWin.Load() != nil {
		return true
	}
	for _, cs := range a.activeSessionList() {
		if cs != nil && !cs.closed.Load() && !cs.ended.Load() {
			return true
		}
	}
	return false
}

// shouldAnimateBackgroundOptical pauses decorative 60 fps 12T optical-bridge
// animations in the main window while a remote-control session is active
// (controller side: prevents 60 fps main-thread/GPU contention behind
// sessionWin; host side: prevents 60 fps dirty-frame capture storms when the
// main window stays visible on screen after manual guest approval).
func (a *app) shouldAnimateBackgroundOptical() bool {
	if a == nil {
		return true
	}
	return !a.hasActiveRemoteSession() && !a.hostSessionActive && !a.hostSessionActiveAtomic.Load()
}

// shouldPauseGuestShareCountdown suppresses decorative 1 Hz countdown redraws
// of the main window while a remote session is active (thread-safe for the
// background watchGuestShare goroutine). Real code/policy state changes still
// propagate immediately.
func (a *app) shouldPauseGuestShareCountdown() bool {
	if a == nil {
		return false
	}
	return a.sessionWin.Load() != nil || a.hostSessionActiveAtomic.Load()
}

// opticalCorridor renders the compact 12T optical jumper conduit between the left device rail and target stage.
func (a *app) opticalCorridor(c *ui.Context, p palette, width float32) {
	selectedIdx, hoveredIdx, totalVisible := a.corridorAnchorIndices()
	reduceMotion := c.Preferences().ReduceMotion
	turnOn := a.transportMode == 1
	remote := a.filteredWorkbenchDevices()
	_, hasSelected := selectedRemoteDevice(remote, a.selected)

	ui.Column(c).Width(width).HeightPercent(100).Shrink(0).Padding(10, 0).AlignItems(ui.Center).Children(func() {
		// Center Flush Edge-to-Edge Optical Canvas
		canvasBox := ui.Box(c).WidthPercent(100).Grow(1).MinHeight(180)
		canvasBox.Draw(func(painter *ui.Painter, rect ui.Rect) {
			if !hasSelected || totalVisible <= 0 {
				return
			}
			// Subtle architectural dot matrix
			dotColor := ui.RGBA(246, 239, 250, 0.04)
			if !p.Dark {
				dotColor = ui.RGBA(20, 17, 23, 0.05)
			}
			for gx := rect.X + 12; gx < rect.X+rect.W-8; gx += 16 {
				for gy := rect.Y + 14; gy < rect.Y+rect.H-14; gy += 16 {
					dx := (gx - (rect.X + rect.W*0.5)) / max(rect.W*0.5, 1)
					dy := (gy - (rect.Y + rect.H*0.5)) / max(rect.H*0.5, 1)
					if dx*dx+dy*dy < 1.15 {
						painter.Fill(ui.Rect{X: gx, Y: gy, W: 1.2, H: 1.2}, dotColor, 1)
					}
				}
			}

			leftX := rect.X + 1
			rightX := rect.X + rect.W - 1
			span := max(rightX-leftX, 1)
			rawAnchorY := func(idx int) float32 {
				const cardStride = float32(56)
				const headerOffset = float32(97)
				return rect.Y + headerOffset + float32(idx)*cardStride - a.fleetScroll.Y
			}
			anchorY := func(idx int) float32 {
				if idx < 0 || totalVisible <= 0 {
					return rect.Y + rect.H*0.32
				}
				return clampF32(rawAnchorY(idx), rect.Y+28, rect.Y+rect.H-40)
			}

			sy := anchorY(selectedIdx)
			baseRightY := rect.Y + clampF32(rect.H*0.26, 110, 185)
			rightY := clampF32(sy*0.55+baseRightY*0.45, rect.Y+48, rect.Y+rect.H-56)

			startColor := p.Accent
			endColor := p.Amethyst
			if p.Dark {
				endColor = ui.Hex("#F6C08A")
			}
			if turnOn {
				startColor = p.Warning
				endColor = p.Warning
			}

			// Whisper-thin standby ghost strands for non-selected visible devices
			ghostAlpha := float32(0.14)
			if p.Dark {
				ghostAlpha = 0.18
			}
			ghostColor := withAlpha(p.BorderStrong, ghostAlpha)
			for i := 0; i < totalVisible && i < 12; i++ {
				if i == selectedIdx || i == hoveredIdx {
					continue
				}
				rawY := rawAnchorY(i)
				if rawY < rect.Y+24 || rawY > rect.Y+rect.H-36 {
					continue
				}
				gPath := &ui.Path{}
				gPath.MoveTo(leftX, rawY)
				gPath.CubeTo(leftX+span*0.52, rawY, rightX-span*0.52, rightY, rightX, rightY)
				gPath.Cap(ui.RoundCap)
				painter.StrokePath(gPath, 1.0, ghostColor)
				painter.Fill(ui.Rect{X: leftX - 1.5, Y: rawY - 1.5, W: 3, H: 3}, withAlpha(p.BorderStrong, 0.35), 1.5)
			}

			// Hover preview strand in refined dashed Amethyst
			if hoveredIdx >= 0 && hoveredIdx != selectedIdx {
				hy := anchorY(hoveredIdx)
				hPath := &ui.Path{}
				hPath.MoveTo(leftX, hy)
				hPath.CubeTo(leftX+span*0.52, hy, rightX-span*0.52, rightY+6, rightX, rightY+6)
				hPath.Dash(0, 4, 4).Cap(ui.RoundCap)
				painter.StrokePath(hPath, 1.3, withAlpha(p.Amethyst, 0.68))
				painter.Fill(ui.Rect{X: leftX - 3, Y: hy - 3, W: 6, H: 6}, p.CardBG, 3)
				painter.Stroke(ui.Rect{X: leftX - 3, Y: hy - 3, W: 6, H: 6}, p.Amethyst, 3, 1.3)
			}

			// 3-Layer Precision Active Optical Jumper
			cx1 := leftX + span*0.52
			cy1 := sy
			cx2 := rightX - span*0.52
			cy2 := rightY

			wire := &ui.Path{}
			wire.MoveTo(leftX, sy)
			wire.CubeTo(cx1, cy1, cx2, cy2, rightX, rightY)
			wire.Cap(ui.RoundCap)

			auraAlpha, sheathAlpha := float32(0.07), float32(0.16)
			if p.Dark {
				auraAlpha, sheathAlpha = 0.14, 0.24
			}
			painter.StrokePath(wire, 6.0, withAlpha(startColor, auraAlpha))
			painter.StrokePath(wire, 2.8, withAlpha(startColor, sheathAlpha))
			painter.StrokePathGradient(wire, 1.6, ui.LinearGradient{
				From:  startColor,
				To:    endColor,
				Angle: 90,
				Oklab: true,
			})

			// Tapered light-comet pulse (skipped when ReduceMotion or an active remote session is running)
			if !reduceMotion && a.shouldAnimateBackgroundOptical() {
				painter.AnimationFrameRate(60)
				sec := float32(painter.Now().Sub(photonEpoch).Seconds())
				phase := float32(math.Mod(float64(sec*0.32), 1.0))
				fade := min(clampF32(phase/0.12, 0, 1), clampF32((1-phase)/0.12, 0, 1))
				if fade > 0.01 {
					for s := 5; s >= 0; s-- {
						t := phase - float32(s)*0.014
						if t <= 0 {
							continue
						}
						px, py := cubicBezierPoint(leftX, sy, cx1, cy1, cx2, cy2, rightX, rightY, t)
						frac := float32(6-s) / 6.0
						rad := float32(0.9) + frac*1.5
						alpha := (0.06 + frac*0.49) * fade
						painter.Fill(ui.Rect{X: px - rad, Y: py - rad, W: rad * 2, H: rad * 2}, withAlpha(startColor, alpha), rad)
					}
					px, py := cubicBezierPoint(leftX, sy, cx1, cy1, cx2, cy2, rightX, rightY, phase)
					if p.Dark {
						painter.Fill(ui.Rect{X: px - 2.2, Y: py - 2.2, W: 4.4, H: 4.4}, withAlpha(ui.Hex("#FFFFFF"), 0.92*fade), 2.2)
					} else {
						painter.Fill(ui.Rect{X: px - 2.4, Y: py - 2.4, W: 4.8, H: 4.8}, withAlpha(startColor, 0.92*fade), 2.4)
						painter.Fill(ui.Rect{X: px - 1.1, Y: py - 1.1, W: 2.2, H: 2.2}, withAlpha(ui.Hex("#FFFFFF"), fade), 1.1)
					}
				}
			}

			// Flush precision socket terminals at both ends
			drawFlushSocket(painter, leftX, sy, startColor, p.CardBG)
			drawFlushSocket(painter, rightX, rightY, endColor, p.CardBG)
		})
	})
}

var photonEpoch = time.Now()

func (a *app) corridorAnchorIndices() (selectedIdx, hoveredIdx, total int) {
	selectedIdx = -1
	hoveredIdx = -1
	filtered := a.filteredWorkbenchDevices()
	total = len(filtered)
	for i, d := range filtered {
		if d.ID == a.selected {
			selectedIdx = i
		}
		if d.ID == a.hoveredDeviceID {
			hoveredIdx = i
		}
	}
	return selectedIdx, hoveredIdx, total
}

// miniOpticalBridge renders a compact horizontal fiber bridge in inspectors and login heroes.
func miniOpticalBridge(c *ui.Context, p palette, height float32, label string) {
	miniOpticalBridgeWithMotion(c, p, height, label, true)
}

func miniOpticalBridgeWithMotion(c *ui.Context, p palette, height float32, label string, animate bool) {
	box := ui.Row(c).WidthPercent(100).Height(height).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Grow(1).HeightPercent(100).Draw(func(painter *ui.Painter, rect ui.Rect) {
			y := rect.Y + rect.H*0.5
			x0 := rect.X + 8
			x1 := rect.X + rect.W - 8
			if x1 <= x0+16 {
				return
			}
			path := &ui.Path{}
			path.MoveTo(x0, y)
			path.CubeTo(x0+(x1-x0)*0.33, y-12, x0+(x1-x0)*0.67, y+12, x1, y)
			path.Cap(ui.RoundCap)
			painter.StrokePath(path, 5, ui.RGBA(p.Accent.R, p.Accent.G, p.Accent.B, 0.16))
			painter.StrokePathGradient(path, 2, ui.LinearGradient{
				From:  p.Accent,
				To:    p.Amethyst,
				Angle: 90,
				Oklab: true,
			})
			painter.Fill(ui.Rect{X: x0 - 4, Y: y - 4, W: 8, H: 8}, p.Accent, 4)
			painter.Fill(ui.Rect{X: x1 - 4, Y: y - 4, W: 8, H: 8}, p.Amethyst, 4)
			if animate && !painter.Preferences().ReduceMotion {
				painter.AnimationFrameRate(60)
				t := float32(math.Mod(painter.Now().Sub(photonEpoch).Seconds()*0.48, 1.0))
				px, py := cubicBezierPoint(x0, y, x0+(x1-x0)*0.33, y-12, x0+(x1-x0)*0.67, y+12, x1, y, t)
				painter.Fill(ui.Rect{X: px - 2.5, Y: py - 2.5, W: 5, H: 5}, ui.Hex("#FFF7EE"), 2.5)
			}
		})
	})
	if label != "" {
		box.Tooltip(tr(label))
	}
}

// circularProgressRing renders a trimmed circular progress arc with center readout.
func circularProgressRing(c *ui.Context, p palette, size float32, progress float32, ringColor ui.Color, centerText, subText string) {
	circularProgressRingStyled(c, p, size, progress, ringColor, p.FlatTrackBG, p.Text, p.TextMuted, centerText, subText)
}

func circularProgressRingStyled(c *ui.Context, _ palette, size float32, progress float32, ringColor, trackColor, textColor, subColor ui.Color, centerText, subText string) {
	progress = clampF32(progress, 0, 1)
	col := ui.Column(c).Width(size).Height(size).Shrink(0).Center().Gap(1).Draw(func(painter *ui.Painter, rect ui.Rect) {
		cx := rect.X + rect.W*0.5
		cy := rect.Y + rect.H*0.5
		r := min(rect.W, rect.H)*0.5 - 6
		if r <= 4 {
			return
		}
		track := &ui.Path{}
		track.Circle(cx, cy, r)
		painter.StrokePath(track, 5, trackColor)

		if progress > 0.001 {
			arc := &ui.Path{}
			arc.Circle(cx, cy, r)
			arc.Trim(0, progress).Cap(ui.RoundCap)
			painter.StrokePath(arc, 5.5, ringColor)
		}
	})
	col.Children(func() {
		ui.Text(c, centerText).FontSize(size * 0.21).FontWeight(700).TextColor(textColor)
		if subText != "" {
			tText(c, subText).FontSize(max(9.5, size*0.095)).TextColor(subColor)
		}
	})
}

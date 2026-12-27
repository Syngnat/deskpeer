package agentapp

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"strings"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
	"syngnat.top/deskpeer/internal/uiauto"
)

const (
	controlScreenshotChunkBytes   = 32 * 1024 // base64 <= ~43 KiB, safely under 64 KiB SCTP limit (L-051)
	controlScreenshotMaxRawBytes  = 4 << 20   // 4 MiB ceiling per JPEG snapshot
	controlScreenshotDefaultWidth = 1280
	controlScreenshotMinWidth     = 320
	controlScreenshotMaxWidth     = 1920
	controlScreenshotDefaultQual  = 80
	controlScreenshotMinQual      = 35
	controlScreenshotMaxQual      = 95
)

func (s *liveSession) sendControlSerialized(msg protocol.ControlMessage) error {
	dc := s.controlChannel()
	if dc == nil {
		return context.Canceled
	}
	s.controlSendMu.Lock()
	defer s.controlSendMu.Unlock()
	if !waitAgentBackpressure(
		s.sessionContext(),
		func() bool { return dc.ReadyState() == webrtc.DataChannelStateOpen },
		dc.BufferedAmount,
		s.done,
		s.sessionContext().Done(),
		agentBackpressureTimeout,
	) {
		return context.DeadlineExceeded
	}
	return session.SendControl(dc, msg)
}

func (s *liveSession) sendControlScreenshotError(reqID string, code protocol.ErrorCode, message string) {
	_ = s.sendControlSerialized(protocol.ControlMessage{
		Type:      protocol.ControlScreenshotError,
		RequestID: reqID,
		Code:      code,
		Message:   message,
	})
}

func (s *liveSession) screenshotCursorPosition() (int, int, bool) {
	if s != nil && s.agent != nil && s.agent.uiCursorPosFn != nil {
		return s.agent.uiCursorPosFn()
	}
	if s != nil && s.cursorPosFn != nil {
		fx, fy, ok := s.cursorPosFn()
		return int(fx), int(fy), ok
	}
	return uiauto.CursorPosition()
}

func cloneToRGBA(src image.Image) *image.RGBA {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst
}

// mapCursorToFramePixel converts global desktop cursor coordinates into pixel
// coordinates inside the normalized (0,0)-(iw,ih) monitor frame.
func mapCursorToFramePixel(cursorX, cursorY int, monBounds, imgBounds image.Rectangle) (px, py int, inside bool) {
	iw, ih := imgBounds.Dx(), imgBounds.Dy()
	if iw <= 0 || ih <= 0 {
		return 0, 0, false
	}
	bw, bh := monBounds.Dx(), monBounds.Dy()
	if bw <= 0 || bh <= 0 {
		monBounds = image.Rect(0, 0, iw, ih)
		bw, bh = iw, ih
	}
	if cursorX < monBounds.Min.X || cursorX >= monBounds.Max.X || cursorY < monBounds.Min.Y || cursorY >= monBounds.Max.Y {
		return 0, 0, false
	}
	px = (cursorX - monBounds.Min.X) * iw / bw
	py = (cursorY - monBounds.Min.Y) * ih / bh
	return px, py, true
}

// drawCursorReticle renders a high-contrast white-halo + crimson ring and
// crosshair onto dst at (cx, cy) so vision models can pinpoint the exact cursor
// location against both dark and light UI backgrounds.
func drawCursorReticle(dst *image.RGBA, cx, cy int) {
	if dst == nil {
		return
	}
	b := dst.Bounds()
	set := func(x, y int, c color.RGBA) {
		if x >= b.Min.X && x < b.Max.X && y >= b.Min.Y && y < b.Max.Y {
			dst.SetRGBA(x, y, c)
		}
	}

	halo := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	ring := color.RGBA{R: 255, G: 42, B: 42, A: 255}

	// Ring with outer/inner white contrast halo (radius ~11..13px).
	const rOuterHaloSq = 14 * 14
	const rRingMaxSq = 13 * 13
	const rRingMinSq = 10 * 10
	const rInnerHaloSq = 9 * 9
	for dy := -15; dy <= 15; dy++ {
		for dx := -15; dx <= 15; dx++ {
			d2 := dx*dx + dy*dy
			switch {
			case d2 >= rRingMinSq && d2 <= rRingMaxSq:
				set(cx+dx, cy+dy, ring)
			case (d2 >= rInnerHaloSq && d2 < rRingMinSq) || (d2 > rRingMaxSq && d2 <= rOuterHaloSq):
				set(cx+dx, cy+dy, halo)
			}
		}
	}

	// Crosshair arms (gap 4px around center up to 18px) with 1px white outline.
	for d := 4; d <= 18; d++ {
		for _, off := range []int{-1, 1} {
			set(cx+d, cy+off, halo)
			set(cx-d, cy+off, halo)
			set(cx+off, cy+d, halo)
			set(cx+off, cy-d, halo)
		}
		set(cx+d, cy, ring)
		set(cx-d, cy, ring)
		set(cx, cy+d, ring)
		set(cx, cy-d, ring)
	}

	// Crisp center bullseye dot (1px crimson surrounded by 1px white).
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			if dx == 0 && dy == 0 {
				set(cx, cy, ring)
			} else {
				set(cx+dx, cy+dy, halo)
			}
		}
	}
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// cropImageNative clamps (cropX, cropY, cropW, cropH) to src's 0-based pixel
// dimensions and extracts a 1:1 native-pixel sub-image normalized to (0,0)-(w,h).
func cropImageNative(src image.Image, cropX, cropY, cropW, cropH int) (image.Image, bool) {
	b := src.Bounds()
	iw, ih := b.Dx(), b.Dy()
	if iw <= 0 || ih <= 0 {
		return nil, false
	}
	x0 := clampInt(cropX, 0, iw)
	y0 := clampInt(cropY, 0, ih)
	x1 := clampInt(cropX+cropW, 0, iw)
	y1 := clampInt(cropY+cropH, 0, ih)
	if x1 <= x0 || y1 <= y0 {
		return nil, false
	}
	cw, ch := x1-x0, y1-y0
	dst := image.NewRGBA(image.Rect(0, 0, cw, ch))
	draw.Draw(dst, dst.Bounds(), src, image.Pt(b.Min.X+x0, b.Min.Y+y0), draw.Src)
	return dst, true
}

func (s *liveSession) handleControlScreenshotRequest(msg protocol.ControlMessage) {
	if s == nil {
		return
	}
	reqID := strings.TrimSpace(msg.RequestID)
	if !s.currentPermissions().Screen {
		s.sendControlScreenshotError(reqID, protocol.ErrorCodeScreenPermission, "Screen capture permission is disabled for this session.")
		return
	}
	if envFlag("DESKPEER_DISABLE_SNAPSHOT") {
		s.sendControlScreenshotError(reqID, protocol.ErrorCodeScreenCapture, "Host display snapshots are disabled by policy.")
		return
	}
	if !s.screenshotInFlight.CompareAndSwap(false, true) {
		s.sendControlScreenshotError(reqID, protocol.ErrorCodeScreenCapture, "Another screenshot capture is already in progress.")
		return
	}
	defer s.screenshotInFlight.Store(false)

	monitors := s.refreshMonitorList()
	targetMonID := msg.MonitorID
	if targetMonID <= 0 {
		targetMonID = int(s.monitorID.Load())
	}
	if targetMonID <= 0 && len(monitors) > 0 {
		if mon, err := capture.SelectMonitor(monitors, 0); err == nil {
			targetMonID = mon.ID
		}
	}

	ctx, cancel := context.WithTimeout(s.sessionContext(), 8*time.Second)
	defer cancel()
	backend := capture.New()
	if s.agent != nil && s.agent.snapshotCaptureFn != nil {
		backend = s.agent.snapshotCaptureFn()
	}
	frame, err := backend.Capture(ctx, targetMonID)
	if err != nil || frame.Image == nil {
		errText := "No active host display available for screenshot."
		if err != nil {
			errText = err.Error()
		}
		s.sendControlScreenshotError(reqID, protocol.ErrorCodeScreenCapture, errText)
		return
	}

	maxWidth := msg.MaxWidth
	if maxWidth <= 0 {
		maxWidth = controlScreenshotDefaultWidth
	} else if maxWidth < controlScreenshotMinWidth {
		maxWidth = controlScreenshotMinWidth
	} else if maxWidth > controlScreenshotMaxWidth {
		maxWidth = controlScreenshotMaxWidth
	}

	quality := msg.Quality
	if quality <= 0 {
		quality = controlScreenshotDefaultQual
	} else if quality < controlScreenshotMinQual {
		quality = controlScreenshotMinQual
	} else if quality > controlScreenshotMaxQual {
		quality = controlScreenshotMaxQual
	}

	workImg := frame.Image
	var diffChanged *bool
	var diffRatio float64
	effCropX, effCropY, effCropW, effCropH := msg.CropX, msg.CropY, msg.CropW, msg.CropH
	cropped := false

	if msg.CropW > 0 && msg.CropH > 0 {
		if msg.DrawCursor {
			if cx, cy, ok := s.screenshotCursorPosition(); ok {
				if px, py, inside := mapCursorToFramePixel(cx, cy, frame.Bounds, frame.Image.Bounds()); inside {
					rgba := cloneToRGBA(workImg)
					drawCursorReticle(rgba, px, py)
					workImg = rgba
				}
			}
		}
		sub, ok := cropImageNative(workImg, msg.CropX, msg.CropY, msg.CropW, msg.CropH)
		if !ok {
			s.sendControlScreenshotError(reqID, protocol.ErrorCodeScreenCapture, "Requested crop region is outside captured monitor bounds.")
			return
		}
		workImg = sub
		cropped = true
	} else {
		curRGBA := cloneToRGBA(frame.Image)
		if msg.DiffOnly {
			s.lastShotMu.Lock()
			prev := s.lastShotRGBA
			prevMon := s.lastShotMonitorID
			s.lastShotRGBA = curRGBA
			s.lastShotMonitorID = targetMonID
			s.lastShotMu.Unlock()

			if prev != nil && prevMon == targetMonID && prev.Bounds().Dx() == curRGBA.Bounds().Dx() && prev.Bounds().Dy() == curRGBA.Bounds().Dy() {
				changed, ratio, diffRect := computeImageDiffRegion(prev, curRGBA)
				diffRatio = ratio
				if !changed {
					falseVal := false
					diffChanged = &falseVal
					protoMonitors := buildProtoMonitors(monitors)
					_ = s.sendControlSerialized(protocol.ControlMessage{
						Type:        protocol.ControlScreenshotChunk,
						RequestID:   reqID,
						MonitorID:   targetMonID,
						Width:       curRGBA.Bounds().Dx(),
						Height:      curRGBA.Bounds().Dy(),
						MimeType:    "image/jpeg",
						Total:       0,
						ChunkIdx:    0,
						ChunkCnt:    1,
						DiffOnly:    true,
						Changed:     diffChanged,
						ChangeRatio: 0,
						Monitors:    protoMonitors,
					})
					return
				}
				trueVal := true
				diffChanged = &trueVal
				if ratio < 0.65 && diffRect.Dx() > 0 && diffRect.Dx() <= maxWidth && diffRect.Dy() > 0 {
					workImg = curRGBA
					if msg.DrawCursor {
						if cx, cy, ok := s.screenshotCursorPosition(); ok {
							if px, py, inside := mapCursorToFramePixel(cx, cy, frame.Bounds, curRGBA.Bounds()); inside {
								annotated := cloneToRGBA(curRGBA)
								drawCursorReticle(annotated, px, py)
								workImg = annotated
							}
						}
					}
					if sub, ok := cropImageNative(workImg, diffRect.Min.X, diffRect.Min.Y, diffRect.Dx(), diffRect.Dy()); ok {
						workImg = sub
						effCropX, effCropY, effCropW, effCropH = diffRect.Min.X, diffRect.Min.Y, diffRect.Dx(), diffRect.Dy()
						cropped = true
					}
				} else {
					workImg = curRGBA
					if msg.DrawCursor {
						if cx, cy, ok := s.screenshotCursorPosition(); ok {
							if px, py, inside := mapCursorToFramePixel(cx, cy, frame.Bounds, curRGBA.Bounds()); inside {
								annotated := cloneToRGBA(curRGBA)
								drawCursorReticle(annotated, px, py)
								workImg = annotated
							}
						}
					}
				}
			} else {
				trueVal := true
				diffChanged = &trueVal
				diffRatio = 1.0
				workImg = curRGBA
				if msg.DrawCursor {
					if cx, cy, ok := s.screenshotCursorPosition(); ok {
						if px, py, inside := mapCursorToFramePixel(cx, cy, frame.Bounds, curRGBA.Bounds()); inside {
							annotated := cloneToRGBA(curRGBA)
							drawCursorReticle(annotated, px, py)
							workImg = annotated
						}
					}
				}
			}
		} else {
			s.lastShotMu.Lock()
			s.lastShotRGBA = curRGBA
			s.lastShotMonitorID = targetMonID
			s.lastShotMu.Unlock()
			workImg = curRGBA
			if msg.DrawCursor {
				if cx, cy, ok := s.screenshotCursorPosition(); ok {
					if px, py, inside := mapCursorToFramePixel(cx, cy, frame.Bounds, curRGBA.Bounds()); inside {
						annotated := cloneToRGBA(curRGBA)
						drawCursorReticle(annotated, px, py)
						workImg = annotated
					}
				}
			}
		}
	}

	// Keep explicit 1:1 crops and bounded diff crops unscaled so (crop_x + local_px, crop_y + local_py)
	// always maps 1:1 into native monitor pixel coordinates.
	img := workImg
	if !cropped {
		img = downscaleImageWidth(workImg, maxWidth)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		s.sendControlScreenshotError(reqID, protocol.ErrorCodeScreenCapture, "Encode screenshot: "+err.Error())
		return
	}
	raw := buf.Bytes()
	if len(raw) == 0 || len(raw) > controlScreenshotMaxRawBytes {
		s.sendControlScreenshotError(reqID, protocol.ErrorCodeScreenCapture, "Screenshot exceeds maximum allowed size.")
		return
	}

	bounds := img.Bounds()
	if cropped {
		s.recordMCPAuditWithDetail("mcp", "", fmt.Sprintf("MCP captured cropped screenshot (%dx%d)", bounds.Dx(), bounds.Dy()), false)
	} else {
		s.recordMCPAuditWithDetail("mcp", "", fmt.Sprintf("MCP captured screenshot (%dx%d)", bounds.Dx(), bounds.Dy()), false)
	}

	protoMonitors := buildProtoMonitors(monitors)

	totalChunks := (len(raw) + controlScreenshotChunkBytes - 1) / controlScreenshotChunkBytes
	for idx := 0; idx < totalChunks; idx++ {
		start := idx * controlScreenshotChunkBytes
		end := start + controlScreenshotChunkBytes
		if end > len(raw) {
			end = len(raw)
		}
		chunkMsg := protocol.ControlMessage{
			Type:        protocol.ControlScreenshotChunk,
			RequestID:   reqID,
			MonitorID:   targetMonID,
			Width:       bounds.Dx(),
			Height:      bounds.Dy(),
			MimeType:    "image/jpeg",
			Total:       int64(len(raw)),
			ChunkIdx:    idx,
			ChunkCnt:    totalChunks,
			Data:        base64.StdEncoding.EncodeToString(raw[start:end]),
			DiffOnly:    msg.DiffOnly,
			Changed:     diffChanged,
			ChangeRatio: diffRatio,
			CropX:       effCropX,
			CropY:       effCropY,
			CropW:       effCropW,
			CropH:       effCropH,
		}
		if idx == 0 {
			chunkMsg.Monitors = protoMonitors
		}
		if err := s.sendControlSerialized(chunkMsg); err != nil {
			return
		}
	}
}

func buildProtoMonitors(monitors []capture.Monitor) []protocol.MonitorInfo {
	protoMonitors := make([]protocol.MonitorInfo, 0, len(monitors))
	for _, m := range monitors {
		protoMonitors = append(protoMonitors, protocol.MonitorInfo{
			ID:          m.ID,
			Name:        m.Name,
			Width:       m.CaptureWidth(),
			Height:      m.CaptureHeight(),
			RefreshRate: m.RefreshRate,
			Primary:     m.Primary,
		})
	}
	return protoMonitors
}

// computeImageDiffRegion compares two same-sized RGBA images with small-noise
// tolerance and returns whether meaningful pixels changed, the changed ratio,
// and a padded bounding rectangle around changed pixels.
func computeImageDiffRegion(prev, cur *image.RGBA) (bool, float64, image.Rectangle) {
	w, h := cur.Bounds().Dx(), cur.Bounds().Dy()
	if w <= 0 || h <= 0 || prev == nil || prev.Bounds().Dx() != w || prev.Bounds().Dy() != h {
		return true, 1.0, image.Rect(0, 0, w, h)
	}
	const noiseThreshold = 8
	const padPx = 16
	minX, minY := w, h
	maxX, maxY := -1, -1
	changedPixels := 0
	totalPixels := w * h
	for y := 0; y < h; y++ {
		pRow := prev.Pix[y*prev.Stride:]
		cRow := cur.Pix[y*cur.Stride:]
		for x := 0; x < w; x++ {
			off := x * 4
			dr := int(cRow[off]) - int(pRow[off])
			dg := int(cRow[off+1]) - int(pRow[off+1])
			db := int(cRow[off+2]) - int(pRow[off+2])
			if dr < 0 {
				dr = -dr
			}
			if dg < 0 {
				dg = -dg
			}
			if db < 0 {
				db = -db
			}
			if dr > noiseThreshold || dg > noiseThreshold || db > noiseThreshold {
				changedPixels++
				if x < minX {
					minX = x
				}
				if y < minY {
					minY = y
				}
				if x > maxX {
					maxX = x
				}
				if y > maxY {
					maxY = y
				}
			}
		}
	}
	if changedPixels == 0 || maxX < minX || maxY < minY {
		return false, 0, image.Rectangle{}
	}
	ratio := float64(changedPixels) / float64(totalPixels)
	if ratio < 0.0002 && changedPixels < 12 {
		return false, ratio, image.Rectangle{}
	}
	rx0 := clampInt(minX-padPx, 0, w)
	ry0 := clampInt(minY-padPx, 0, h)
	rx1 := clampInt(maxX+1+padPx, 0, w)
	ry1 := clampInt(maxY+1+padPx, 0, h)
	return true, ratio, image.Rect(rx0, ry0, rx1, ry1)
}

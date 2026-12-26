package agentapp

import (
	"bytes"
	"context"
	"encoding/base64"
	"image/jpeg"
	"strings"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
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

	img := downscaleImageWidth(frame.Image, maxWidth)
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

	bounds := img.Bounds()
	totalChunks := (len(raw) + controlScreenshotChunkBytes - 1) / controlScreenshotChunkBytes
	for idx := 0; idx < totalChunks; idx++ {
		start := idx * controlScreenshotChunkBytes
		end := start + controlScreenshotChunkBytes
		if end > len(raw) {
			end = len(raw)
		}
		chunkMsg := protocol.ControlMessage{
			Type:      protocol.ControlScreenshotChunk,
			RequestID: reqID,
			MonitorID: targetMonID,
			Width:     bounds.Dx(),
			Height:    bounds.Dy(),
			MimeType:  "image/jpeg",
			Total:     int64(len(raw)),
			ChunkIdx:  idx,
			ChunkCnt:  totalChunks,
			Data:      base64.StdEncoding.EncodeToString(raw[start:end]),
		}
		if idx == 0 {
			chunkMsg.Monitors = protoMonitors
		}
		if err := s.sendControlSerialized(chunkMsg); err != nil {
			return
		}
	}
}

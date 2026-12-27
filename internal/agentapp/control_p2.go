package agentapp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/mobilebridge"
	"syngnat.top/deskpeer/internal/ocr"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/uiauto"
)

const (
	mcpGuardrailPolicyTTL = 2 * time.Second
	mcpFGWindowCacheTTL   = 400 * time.Millisecond
	mcpGuardrailThrottle  = int64(2 * time.Second)
	maxMobilePayloadBytes = 44 * 1024
)

func (s *liveSession) effectiveMCPGuardrailPath() string {
	if s != nil && s.agent != nil && strings.TrimSpace(s.agent.mcpGuardrailPath) != "" {
		return strings.TrimSpace(s.agent.mcpGuardrailPath)
	}
	return hostsession.EffectiveMCPGuardrailPolicyPath()
}

func (s *liveSession) effectiveMCPAuditPath() string {
	if s != nil && s.agent != nil && strings.TrimSpace(s.agent.mcpAuditPath) != "" {
		return strings.TrimSpace(s.agent.mcpAuditPath)
	}
	return hostsession.EffectiveMCPAuditTimelinePath()
}

func (s *liveSession) recordMCPAuditWithDetail(kind, targetApp, summary string, blocked bool) {
	if !s.isMCPController() || strings.TrimSpace(summary) == "" {
		return
	}
	if strings.TrimSpace(kind) == "" {
		kind = "mcp"
	}
	s.addHostAudit(kind, summary)
	s.publishHostPresence()
	auditPath := s.effectiveMCPAuditPath()
	if strings.TrimSpace(auditPath) != "" {
		_ = hostsession.AppendMCPAuditEntry(auditPath, hostsession.MCPAuditEntry{
			Timestamp:      time.Now().UTC().Unix(),
			SessionID:      s.id,
			ControllerName: s.controllerName,
			Kind:           kind,
			TargetApp:      strings.TrimSpace(targetApp),
			Summary:        summary,
			Blocked:        blocked,
		})
	}
}

func (s *liveSession) loadSessionMCPGuardrailPolicy() hostsession.MCPGuardrailPolicy {
	if s == nil {
		return hostsession.DefaultMCPGuardrailPolicy()
	}
	now := time.Now()
	s.guardrailMu.Lock()
	if !s.guardrailAt.IsZero() && now.Sub(s.guardrailAt) < mcpGuardrailPolicyTTL {
		pol := s.guardrailPolicy
		s.guardrailMu.Unlock()
		return pol
	}
	s.guardrailMu.Unlock()

	pol, err := hostsession.LoadMCPGuardrailPolicy(s.effectiveMCPGuardrailPath())
	if err != nil {
		pol = hostsession.DefaultMCPGuardrailPolicy()
	}
	s.guardrailMu.Lock()
	s.guardrailPolicy = pol
	s.guardrailAt = now
	s.guardrailMu.Unlock()
	return pol
}

func (s *liveSession) checkMCPWindowGuardrail(app, title string) (bool, string) {
	if !s.isMCPController() {
		return true, ""
	}
	pol := s.loadSessionMCPGuardrailPolicy()
	return pol.CheckWindow(app, title)
}

func (s *liveSession) cachedActiveForegroundWindow(ctx context.Context) (protocol.UIWindowInfo, bool) {
	now := time.Now()
	s.guardrailMu.Lock()
	if !s.fgWinAt.IsZero() && now.Sub(s.fgWinAt) < mcpFGWindowCacheTTL {
		w, ok := s.fgWinCached, s.fgWinCachedOK
		s.guardrailMu.Unlock()
		return w, ok
	}
	s.guardrailMu.Unlock()

	var (
		win protocol.UIWindowInfo
		ok  bool
	)
	if s != nil && s.agent != nil && s.agent.uiForegroundWinFn != nil {
		win, ok = s.agent.uiForegroundWinFn(ctx)
	} else {
		win, ok = uiauto.ActiveForegroundWindow(ctx)
	}

	s.guardrailMu.Lock()
	s.fgWinCached = win
	s.fgWinCachedOK = ok
	s.fgWinAt = now
	s.guardrailMu.Unlock()
	return win, ok
}

func (s *liveSession) activeForegroundWindowFresh(ctx context.Context) (protocol.UIWindowInfo, bool) {
	var (
		win protocol.UIWindowInfo
		ok  bool
	)
	if s != nil && s.agent != nil && s.agent.uiForegroundWinFn != nil {
		win, ok = s.agent.uiForegroundWinFn(ctx)
	} else {
		win, ok = uiauto.ActiveForegroundWindow(ctx)
	}
	s.guardrailMu.Lock()
	s.fgWinCached = win
	s.fgWinCachedOK = ok
	s.fgWinAt = time.Now()
	s.guardrailMu.Unlock()
	return win, ok
}

func (s *liveSession) isMCPInputBlockedByGuardrail(raw []byte) bool {
	if !s.isMCPController() || s.paused.Load() {
		return false
	}
	var ev input.Event
	if err := json.Unmarshal(raw, &ev); err != nil {
		return false
	}
	if isMouseMoveEvent(ev) || ev.Action == "up" {
		return false
	}
	ctx, cancel := context.WithTimeout(s.sessionContext(), 500*time.Millisecond)
	defer cancel()
	// Always query active foreground window freshly on non-move input events so
	// switching focus into a protected app cannot bypass guardrails during a cache window.
	win, ok := s.activeForegroundWindowFresh(ctx)
	pol := s.loadSessionMCPGuardrailPolicy()
	if !ok || (strings.TrimSpace(win.App) == "" && strings.TrimSpace(win.Title) == "") {
		if pol.EffectiveMode() == hostsession.MCPGuardrailModeWhitelist {
			s.emitGuardrailInputBlock("unknown", "whitelist")
			return true
		}
		return false
	}
	allowed, rule := pol.CheckWindow(win.App, win.Title)
	if allowed {
		return false
	}
	label := win.App
	if label == "" {
		label = win.Title
	}
	s.emitGuardrailInputBlock(label, rule)
	return true
}

func (s *liveSession) emitGuardrailInputBlock(label, rule string) {
	nowNs := time.Now().UnixNano()
	prev := s.lastGuardrailBlock.Load()
	if prev == 0 || nowNs-prev >= mcpGuardrailThrottle {
		if s.lastGuardrailBlock.CompareAndSwap(prev, nowNs) {
			s.recordMCPAuditWithDetail("guardrail", label, fmt.Sprintf("Guardrail blocked input on %s (rule: %s)", uiauto.TruncateRunes(label, 48), rule), true)
			s.sendControlRequestError("", protocol.ErrorCodePolicyBlocked, fmt.Sprintf("Input blocked by host AI app guardrail (%s): %s", rule, label))
		}
	}
}

func (s *liveSession) moveHostUIWindow(ctx context.Context, windowID, query string, targetBounds image.Rectangle) (protocol.UIWindowInfo, error) {
	if s != nil && s.agent != nil && s.agent.uiMoveWindowFn != nil {
		return s.agent.uiMoveWindowFn(ctx, windowID, query, targetBounds)
	}
	return uiauto.MoveWindowToMonitor(ctx, windowID, query, targetBounds)
}

func (s *liveSession) performHostUIAction(ctx context.Context, opts uiauto.ActionOptions) (protocol.UIActionResult, error) {
	if s != nil && s.agent != nil && s.agent.uiPerformActionFn != nil {
		return s.agent.uiPerformActionFn(ctx, opts)
	}
	return uiauto.PerformUIAction(ctx, opts)
}

func (s *liveSession) recognizeHostOCR(ctx context.Context, img image.Image, opts ocr.Options) ([]protocol.OCRTextBlock, error) {
	if s != nil && s.agent != nil && s.agent.ocrRecognizeFn != nil {
		return s.agent.ocrRecognizeFn(ctx, img, opts)
	}
	return ocr.RecognizeImage(ctx, img, opts)
}

func (s *liveSession) handleControlUIMoveWindow(msg protocol.ControlMessage) {
	if s == nil {
		return
	}
	reqID := strings.TrimSpace(msg.RequestID)
	perms := s.currentPermissions()
	if !perms.Mouse && !perms.Keyboard {
		okFalse := false
		_ = s.sendControlSerialized(protocol.ControlMessage{
			Type:      protocol.ControlUIMoveResult,
			RequestID: reqID,
			Enabled:   &okFalse,
			Code:      protocol.ErrorCodeInput,
			Message:   "Mouse or keyboard input permission is required to move a window.",
		})
		return
	}
	if s.paused.Load() || s.localPreemptActive() {
		okFalse := false
		_ = s.sendControlSerialized(protocol.ControlMessage{
			Type:      protocol.ControlUIMoveResult,
			RequestID: reqID,
			Enabled:   &okFalse,
			Code:      protocol.ErrorCodeInput,
			Message:   "Remote input is currently paused on the host.",
		})
		return
	}

	monitors := s.refreshMonitorList()
	var targetMon *capture.Monitor
	for i := range monitors {
		if monitors[i].ID == msg.MonitorID {
			targetMon = &monitors[i]
			break
		}
	}
	if targetMon == nil {
		okFalse := false
		_ = s.sendControlSerialized(protocol.ControlMessage{
			Type:      protocol.ControlUIMoveResult,
			RequestID: reqID,
			Enabled:   &okFalse,
			Code:      protocol.ErrorCodeScreenCapture,
			Message:   fmt.Sprintf("Target monitor %d not found on host.", msg.MonitorID),
		})
		return
	}

	ctx, cancel := context.WithTimeout(s.sessionContext(), 6*time.Second)
	defer cancel()
	moveWinID := msg.WindowID
	moveWinQuery := msg.WindowQuery
	if s.isMCPController() {
		wins, lErr := s.listHostUIWindows(ctx)
		if lErr != nil {
			s.recordMCPAuditWithDetail("guardrail", "window", "Guardrail failed closed on move_window: unable to enumerate windows", true)
			okFalse := false
			_ = s.sendControlSerialized(protocol.ControlMessage{
				Type:      protocol.ControlUIMoveResult,
				RequestID: reqID,
				Enabled:   &okFalse,
				Code:      protocol.ErrorCodePolicyBlocked,
				Message:   "Unable to verify target window against AI app guardrail policy.",
			})
			return
		}
		cand, ok := uiauto.MatchWindow(wins, msg.WindowID, msg.WindowQuery)
		if !ok {
			okFalse := false
			_ = s.sendControlSerialized(protocol.ControlMessage{
				Type:      protocol.ControlUIMoveResult,
				RequestID: reqID,
				Enabled:   &okFalse,
				Code:      protocol.ErrorCodeInput,
				Message:   "Target window not found.",
			})
			return
		}
		if allowed, rule := s.checkMCPWindowGuardrail(cand.App, cand.Title); !allowed {
			label := cand.App
			if label == "" {
				label = cand.Title
			}
			s.recordMCPAuditWithDetail("guardrail", label, fmt.Sprintf("Guardrail blocked move_window on %s (rule: %s)", uiauto.TruncateRunes(label, 48), rule), true)
			okFalse := false
			_ = s.sendControlSerialized(protocol.ControlMessage{
				Type:      protocol.ControlUIMoveResult,
				RequestID: reqID,
				Enabled:   &okFalse,
				Code:      protocol.ErrorCodePolicyBlocked,
				Message:   fmt.Sprintf("Blocked by host AI app guardrail policy (%s): %s", rule, label),
			})
			return
		}
		if cand.ID != "" {
			moveWinID = cand.ID
			moveWinQuery = ""
		}
	}

	moved, err := s.moveHostUIWindow(ctx, moveWinID, moveWinQuery, targetMon.Bounds)
	if err != nil {
		okFalse := false
		_ = s.sendControlSerialized(protocol.ControlMessage{
			Type:      protocol.ControlUIMoveResult,
			RequestID: reqID,
			Enabled:   &okFalse,
			Code:      protocol.ErrorCodeInput,
			Message:   err.Error(),
		})
		return
	}
	moved = uiauto.SanitizeWindow(moved)
	label := moved.Title
	if label == "" {
		label = moved.App
	}
	s.recordMCPAuditWithDetail("ui", moved.App, fmt.Sprintf("Moved window %q to monitor %d", uiauto.TruncateRunes(label, 36), targetMon.ID), false)
	okTrue := true
	_ = s.sendControlSerialized(protocol.ControlMessage{
		Type:      protocol.ControlUIMoveResult,
		RequestID: reqID,
		MonitorID: targetMon.ID,
		Enabled:   &okTrue,
		Message:   moved.Title,
		UIWindows: []protocol.UIWindowInfo{moved},
	})
}

func (s *liveSession) handleControlUIActionRequest(msg protocol.ControlMessage) {
	if s == nil {
		return
	}
	reqID := strings.TrimSpace(msg.RequestID)
	perms := s.currentPermissions()
	if !perms.Mouse && !perms.Keyboard {
		okFalse := false
		_ = s.sendControlSerialized(protocol.ControlMessage{
			Type:      protocol.ControlUIActionResult,
			RequestID: reqID,
			Enabled:   &okFalse,
			Code:      protocol.ErrorCodeInput,
			Message:   "Mouse or keyboard input permission is required for UI actions.",
		})
		return
	}
	if s.paused.Load() || s.localPreemptActive() {
		okFalse := false
		_ = s.sendControlSerialized(protocol.ControlMessage{
			Type:      protocol.ControlUIActionResult,
			RequestID: reqID,
			Enabled:   &okFalse,
			Code:      protocol.ErrorCodeInput,
			Message:   "Remote input is currently paused on the host.",
		})
		return
	}

	ctx, cancel := context.WithTimeout(s.sessionContext(), 8*time.Second)
	defer cancel()

	targetApp := ""
	resolvedWinID := strings.TrimSpace(msg.WindowID)
	resolvedWinQuery := strings.TrimSpace(msg.WindowQuery)
	if s.isMCPController() {
		var app, title string
		resolved := false
		if resolvedWinID != "" || resolvedWinQuery != "" {
			wins, lErr := s.listHostUIWindows(ctx)
			if lErr != nil {
				s.recordMCPAuditWithDetail("guardrail", "ui", "Guardrail failed closed on ui_action: unable to enumerate windows", true)
				okFalse := false
				_ = s.sendControlSerialized(protocol.ControlMessage{
					Type:      protocol.ControlUIActionResult,
					RequestID: reqID,
					Enabled:   &okFalse,
					Code:      protocol.ErrorCodePolicyBlocked,
					Message:   "Unable to verify target window against AI app guardrail policy.",
				})
				return
			}
			if cand, ok := uiauto.MatchWindow(wins, resolvedWinID, resolvedWinQuery); ok {
				app, title = cand.App, cand.Title
				if cand.ID != "" {
					resolvedWinID = cand.ID
					resolvedWinQuery = ""
				}
				resolved = true
			}
		} else if fg, ok := s.activeForegroundWindowFresh(ctx); ok {
			app, title = fg.App, fg.Title
			if fg.ID != "" {
				resolvedWinID = fg.ID
			}
			resolved = true
		}
		targetApp = app
		pol := s.loadSessionMCPGuardrailPolicy()
		if !resolved || (strings.TrimSpace(app) == "" && strings.TrimSpace(title) == "") {
			if pol.EffectiveMode() == hostsession.MCPGuardrailModeWhitelist || resolvedWinID != "" || resolvedWinQuery != "" {
				s.recordMCPAuditWithDetail("guardrail", "unknown", fmt.Sprintf("Guardrail blocked ui_action %s on unverified window", msg.UIAction), true)
				okFalse := false
				_ = s.sendControlSerialized(protocol.ControlMessage{
					Type:      protocol.ControlUIActionResult,
					RequestID: reqID,
					Enabled:   &okFalse,
					Code:      protocol.ErrorCodePolicyBlocked,
					Message:   "Blocked by host AI app guardrail policy: target window could not be verified.",
				})
				return
			}
		} else if allowed, rule := pol.CheckWindow(app, title); !allowed {
			label := app
			if label == "" {
				label = title
			}
			s.recordMCPAuditWithDetail("guardrail", label, fmt.Sprintf("Guardrail blocked ui_action %s on %s (rule: %s)", msg.UIAction, uiauto.TruncateRunes(label, 40), rule), true)
			okFalse := false
			_ = s.sendControlSerialized(protocol.ControlMessage{
				Type:      protocol.ControlUIActionResult,
				RequestID: reqID,
				Enabled:   &okFalse,
				Code:      protocol.ErrorCodePolicyBlocked,
				Message:   fmt.Sprintf("Blocked by host AI app guardrail policy (%s): %s", rule, label),
			})
			return
		}
	}

	res, err := s.performHostUIAction(ctx, uiauto.ActionOptions{
		WindowID:    resolvedWinID,
		WindowQuery: resolvedWinQuery,
		NodeID:      msg.NodeID,
		Action:      msg.UIAction,
		Value:       msg.UIValue,
	})
	if err != nil {
		okFalse := false
		_ = s.sendControlSerialized(protocol.ControlMessage{
			Type:           protocol.ControlUIActionResult,
			RequestID:      reqID,
			Enabled:        &okFalse,
			Code:           protocol.ErrorCodeInput,
			Message:        err.Error(),
			UIActionResult: &res,
		})
		return
	}
	s.recordMCPAuditWithDetail("ui", targetApp, fmt.Sprintf("UI action %s on %q", res.Action, uiauto.TruncateRunes(res.Name, 32)), false)
	okTrue := true
	_ = s.sendControlSerialized(protocol.ControlMessage{
		Type:           protocol.ControlUIActionResult,
		RequestID:      reqID,
		Enabled:        &okTrue,
		Message:        res.Message,
		UIActionResult: &res,
	})
}

func fitOCRControlMessage(reqID string, monitorID, width, height int, blocks []protocol.OCRTextBlock) protocol.ControlMessage {
	cur := append([]protocol.OCRTextBlock(nil), blocks...)
	for {
		msg := protocol.ControlMessage{
			Type:      protocol.ControlOCRResult,
			RequestID: reqID,
			MonitorID: monitorID,
			Width:     width,
			Height:    height,
			OCRBlocks: cur,
		}
		raw, err := json.Marshal(msg)
		if err == nil && len(raw) <= controlUIAutoMaxFrameBytes {
			return msg
		}
		if len(cur) == 0 {
			return protocol.ControlMessage{
				Type:      protocol.ControlOCRResult,
				RequestID: reqID,
				MonitorID: monitorID,
				Width:     width,
				Height:    height,
			}
		}
		nextLen := len(cur) - 1
		if len(raw) > 0 {
			est := int(int64(len(cur)) * int64(controlUIAutoMaxFrameBytes-256) / int64(len(raw)))
			if est >= 0 && est < nextLen {
				nextLen = est
			}
		}
		cur = cur[:nextLen]
	}
}

func (s *liveSession) handleControlOCRRequest(msg protocol.ControlMessage) {
	if s == nil {
		return
	}
	reqID := strings.TrimSpace(msg.RequestID)
	if !s.currentPermissions().Screen {
		s.sendControlRequestError(reqID, protocol.ErrorCodeScreenPermission, "Screen capture permission is disabled for this session.")
		return
	}
	if envFlag("DESKPEER_DISABLE_SNAPSHOT") {
		s.sendControlRequestError(reqID, protocol.ErrorCodeScreenCapture, "Host display snapshots are disabled by policy.")
		return
	}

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

	ctx, cancel := context.WithTimeout(s.sessionContext(), 12*time.Second)
	defer cancel()
	backend := capture.New()
	if s.agent != nil && s.agent.snapshotCaptureFn != nil {
		backend = s.agent.snapshotCaptureFn()
	}
	frame, err := backend.Capture(ctx, targetMonID)
	if err != nil || frame.Image == nil {
		errText := "No active host display available for OCR."
		if err != nil {
			errText = err.Error()
		}
		s.sendControlRequestError(reqID, protocol.ErrorCodeScreenCapture, errText)
		return
	}

	workImg := frame.Image
	offsetX, offsetY := 0, 0
	if msg.CropW > 0 && msg.CropH > 0 {
		sub, ok := cropImageNative(workImg, msg.CropX, msg.CropY, msg.CropW, msg.CropH)
		if !ok {
			s.sendControlRequestError(reqID, protocol.ErrorCodeScreenCapture, "Requested OCR crop region is outside captured monitor bounds.")
			return
		}
		workImg = sub
		offsetX = clampInt(msg.CropX, 0, frame.Image.Bounds().Dx())
		offsetY = clampInt(msg.CropY, 0, frame.Image.Bounds().Dy())
	}

	blocks, err := s.recognizeHostOCR(ctx, workImg, ocr.Options{
		Language:  msg.OCRLanguage,
		OffsetX:   offsetX,
		OffsetY:   offsetY,
		MaxBlocks: msg.MaxNodes,
	})
	if err != nil {
		s.sendControlRequestError(reqID, protocol.ErrorCodeScreenCapture, err.Error())
		return
	}
	fb := frame.Image.Bounds()
	fitted := fitOCRControlMessage(reqID, targetMonID, fb.Dx(), fb.Dy(), blocks)
	s.recordMCPAuditWithDetail("ocr", "", fmt.Sprintf("Host OCR recognized %d text blocks", len(fitted.OCRBlocks)), false)
	_ = s.sendControlSerialized(fitted)
}

func (s *liveSession) handleControlMobileListRequest(msg protocol.ControlMessage) {
	if s == nil {
		return
	}
	reqID := strings.TrimSpace(msg.RequestID)
	if !s.currentPermissions().Screen {
		s.sendControlRequestError(reqID, protocol.ErrorCodeScreenPermission, "Screen permission is required to inspect attached mobile devices.")
		return
	}
	ctx, cancel := context.WithTimeout(s.sessionContext(), 6*time.Second)
	defer cancel()
	var (
		devs []protocol.MobileDeviceInfo
		err  error
	)
	if s.agent != nil && s.agent.mobileListFn != nil {
		devs, err = s.agent.mobileListFn(ctx)
	} else {
		devs, err = mobilebridge.ListDevices(ctx, nil)
	}
	if err != nil {
		s.sendControlRequestError(reqID, protocol.ErrorCodeScreenCapture, err.Error())
		return
	}
	s.recordMCPAuditWithDetail("mobile", "adb", fmt.Sprintf("Listed %d attached Android ADB devices", len(devs)), false)
	_ = s.sendControlSerialized(protocol.ControlMessage{
		Type:          protocol.ControlMobileListResult,
		RequestID:     reqID,
		MobileDevices: devs,
	})
}

func (s *liveSession) handleControlMobileActionRequest(msg protocol.ControlMessage) {
	if s == nil {
		return
	}
	reqID := strings.TrimSpace(msg.RequestID)
	var req mobilebridge.ActionRequest
	if err := json.Unmarshal([]byte(msg.MobilePayload), &req); err != nil {
		s.sendControlRequestError(reqID, protocol.ErrorCodeInput, "invalid mobile action payload: "+err.Error())
		return
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	isReadOnly := action == "screenshot" || action == "ui_tree"
	perms := s.currentPermissions()
	if isReadOnly {
		if !perms.Screen {
			s.sendControlRequestError(reqID, protocol.ErrorCodeScreenPermission, "Screen permission is required for mobile inspection.")
			return
		}
	} else {
		if !perms.Mouse && !perms.Keyboard {
			s.sendControlRequestError(reqID, protocol.ErrorCodeInput, "Input permission is required for mobile control actions.")
			return
		}
		if action == "shell" && s.isExternalGuest() {
			s.sendControlRequestError(reqID, protocol.ErrorCodePolicyBlocked, "External guest sessions cannot run Android ADB shell commands.")
			return
		}
		if s.paused.Load() || s.localPreemptActive() {
			s.sendControlRequestError(reqID, protocol.ErrorCodeInput, "Remote input is currently paused on the host.")
			return
		}
	}

	ctx, cancel := context.WithTimeout(s.sessionContext(), 15*time.Second)
	defer cancel()
	var (
		resp mobilebridge.ActionResponse
		err  error
	)
	if s.agent != nil && s.agent.mobileActionFn != nil {
		resp, err = s.agent.mobileActionFn(ctx, msg.MobileSerial, req)
	} else {
		resp, err = mobilebridge.ExecuteAction(ctx, msg.MobileSerial, req, nil)
	}
	if err != nil {
		okFalse := false
		_ = s.sendControlSerialized(protocol.ControlMessage{
			Type:         protocol.ControlMobileActionResult,
			RequestID:    reqID,
			MobileSerial: msg.MobileSerial,
			Enabled:      &okFalse,
			Code:         protocol.ErrorCodeInput,
			Message:      err.Error(),
		})
		return
	}

	s.recordMCPAuditWithDetail("mobile", "adb:"+resp.Serial, fmt.Sprintf("Android ADB action %s on %s", action, resp.Serial), false)

	// Send screenshots over chunked ControlScreenshotChunk to stay strictly under 48 KiB SCTP frames (L-051).
	if action == "screenshot" && resp.Base64 != "" {
		rawBytes, decErr := base64.StdEncoding.DecodeString(resp.Base64)
		if decErr != nil {
			s.sendControlRequestError(reqID, protocol.ErrorCodeScreenCapture, "decode mobile screenshot: "+decErr.Error())
			return
		}
		totalChunks := (len(rawBytes) + controlScreenshotChunkBytes - 1) / controlScreenshotChunkBytes
		if totalChunks == 0 {
			totalChunks = 1
		}
		for idx := 0; idx < totalChunks; idx++ {
			start := idx * controlScreenshotChunkBytes
			end := start + controlScreenshotChunkBytes
			if end > len(rawBytes) {
				end = len(rawBytes)
			}
			if err := s.sendControlSerialized(protocol.ControlMessage{
				Type:         protocol.ControlScreenshotChunk,
				RequestID:    reqID,
				MobileSerial: resp.Serial,
				Width:        resp.Width,
				Height:       resp.Height,
				MimeType:     "image/jpeg",
				Total:        int64(len(rawBytes)),
				ChunkIdx:     idx,
				ChunkCnt:     totalChunks,
				Data:         base64.StdEncoding.EncodeToString(rawBytes[start:end]),
			}); err != nil {
				return
			}
		}
		return
	}

	_ = s.sendControlSerialized(fitMobileActionControlMessage(reqID, resp))
}

// fitMobileActionControlMessage bounds the FULL outer ControlMessage JSON frame
// strictly under controlUIAutoMaxFrameBytes (48 KiB) to prevent L-051 SCTP
// overflows and UTF-8 / JSON-escape slice-bounds panics.
func fitMobileActionControlMessage(reqID string, resp mobilebridge.ActionResponse) protocol.ControlMessage {
	cur := resp
	if len(cur.Nodes) > 0 {
		cur.Nodes = append([]protocol.UITreeNode(nil), cur.Nodes...)
	}
	okTrue := true
	build := func(r mobilebridge.ActionResponse) (protocol.ControlMessage, int) {
		inner, _ := json.Marshal(r)
		outer := protocol.ControlMessage{
			Type:          protocol.ControlMobileActionResult,
			RequestID:     reqID,
			MobileSerial:  r.Serial,
			Enabled:       &okTrue,
			Message:       r.Message,
			MobilePayload: string(inner),
		}
		raw, _ := json.Marshal(outer)
		return outer, len(raw)
	}

	for {
		outer, n := build(cur)
		if n <= controlUIAutoMaxFrameBytes {
			return outer
		}
		if len(cur.Nodes) > 0 {
			nextLen := len(cur.Nodes) * 3 / 4
			if nextLen == len(cur.Nodes) {
				nextLen--
			}
			cur.Nodes = cur.Nodes[:nextLen]
			continue
		}
		runes := []rune(cur.Output)
		if len(runes) > 32 {
			nextRunes := len(runes) / 2
			if nextRunes < 16 {
				nextRunes = 16
			}
			cur.Output = string(runes[:nextRunes]) + "\n...[truncated]"
			continue
		}
		cur.Output = ""
		cur.Message = uiauto.TruncateRunes(cur.Message, 200)
		outer, _ = build(cur)
		return outer
	}
}

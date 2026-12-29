package agentapp

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/uiauto"
)

const (
	// controlUIAutoMaxFrameBytes caps ControlUIWindowsResult and ControlUITreeResult
	// JSON frames strictly at 48 KiB, well under the 56/64 KiB WebRTC SCTP safe limit.
	controlUIAutoMaxFrameBytes = 48 * 1024
	mcpInputAuditThrottleNs    = int64(2 * time.Second)
)

func (s *liveSession) isMCPController() bool {
	return s != nil && strings.Contains(strings.ToLower(strings.TrimSpace(s.controllerName)), "mcp")
}

func (s *liveSession) recordMCPAudit(summary string) {
	s.recordMCPAuditWithDetail("mcp", "", summary, false)
}

func (s *liveSession) maybeRecordMCPInputAudit(raw []byte) {
	if !s.isMCPController() || s.paused.Load() {
		return
	}
	nowNs := time.Now().UnixNano()
	prevNs := s.lastMCPInputAuditNs.Load()
	if prevNs > 0 && nowNs-prevNs < mcpInputAuditThrottleNs {
		return
	}
	var ev input.Event
	if err := json.Unmarshal(raw, &ev); err != nil {
		return
	}
	if isMouseMoveEvent(ev) || ev.Action == "up" {
		return
	}
	if !s.inputPermitted(effectiveInputEventType(ev)) {
		return
	}
	var summary string
	switch {
	case ev.Type == "text":
		summary = "MCP 输入了文本内容"
	case ev.Type == "key":
		if k := uiauto.TruncateRunes(ev.Key, 24); k != "" {
			summary = fmt.Sprintf("MCP 按下了按键 %s", k)
		} else {
			summary = "MCP 执行了键盘操作"
		}
	case ev.Type == "mouse" && ev.Action == "wheel":
		summary = "MCP 滚动了屏幕视图"
	case ev.Type == "mouse" && ev.Action == "down":
		btn := strings.TrimSpace(ev.Button)
		if btn == "" {
			btn = "left"
		}
		summary = fmt.Sprintf("MCP 执行了鼠标点击（%s）", btn)
	default:
		return
	}
	if !s.lastMCPInputAuditNs.CompareAndSwap(prevNs, nowNs) {
		return
	}
	s.recordMCPAudit(summary)
}

func (s *liveSession) sendControlRequestError(reqID string, code protocol.ErrorCode, message string) {
	_ = s.sendControlSerialized(protocol.ControlMessage{
		Type:      protocol.ControlError,
		RequestID: reqID,
		Code:      code,
		Message:   message,
	})
}

func (s *liveSession) listHostUIWindows(ctx context.Context) ([]protocol.UIWindowInfo, error) {
	if s != nil && s.agent != nil && s.agent.uiListWindowsFn != nil {
		return s.agent.uiListWindowsFn(ctx)
	}
	return uiauto.ListWindows(ctx)
}

func (s *liveSession) focusHostUIWindow(ctx context.Context, windowID, query string) (protocol.UIWindowInfo, error) {
	if s != nil && s.agent != nil && s.agent.uiFocusWindowFn != nil {
		return s.agent.uiFocusWindowFn(ctx, windowID, query)
	}
	return uiauto.FocusWindow(ctx, windowID, query)
}

func (s *liveSession) inspectHostUITree(ctx context.Context, opts uiauto.TreeOptions) ([]protocol.UITreeNode, error) {
	if s != nil && s.agent != nil && s.agent.uiInspectTreeFn != nil {
		return s.agent.uiInspectTreeFn(ctx, opts)
	}
	return uiauto.InspectTree(ctx, opts)
}

func fitUIWindowsControlMessage(reqID string, wins []protocol.UIWindowInfo) protocol.ControlMessage {
	sanitized := make([]protocol.UIWindowInfo, len(wins))
	for i, w := range wins {
		sanitized[i] = uiauto.SanitizeWindow(w)
	}
	for {
		msg := protocol.ControlMessage{
			Type:      protocol.ControlUIWindowsResult,
			RequestID: reqID,
			UIWindows: sanitized,
		}
		raw, err := json.Marshal(msg)
		if err == nil && len(raw) <= controlUIAutoMaxFrameBytes {
			return msg
		}
		if len(sanitized) == 0 {
			return protocol.ControlMessage{
				Type:      protocol.ControlUIWindowsResult,
				RequestID: reqID,
			}
		}
		nextLen := len(sanitized) - 1
		if len(raw) > 0 {
			est := int(int64(len(sanitized)) * int64(controlUIAutoMaxFrameBytes-256) / int64(len(raw)))
			if est >= 0 && est < nextLen {
				nextLen = est
			}
		}
		sanitized = sanitized[:nextLen]
	}
}

func fitUITreeControlMessage(reqID string, nodes []protocol.UITreeNode) protocol.ControlMessage {
	sanitized := make([]protocol.UITreeNode, len(nodes))
	for i, n := range nodes {
		sanitized[i] = uiauto.SanitizeNode(n)
	}
	for {
		msg := protocol.ControlMessage{
			Type:      protocol.ControlUITreeResult,
			RequestID: reqID,
			UINodes:   sanitized,
		}
		raw, err := json.Marshal(msg)
		if err == nil && len(raw) <= controlUIAutoMaxFrameBytes {
			return msg
		}
		if len(sanitized) == 0 {
			return protocol.ControlMessage{
				Type:      protocol.ControlUITreeResult,
				RequestID: reqID,
			}
		}
		nextLen := len(sanitized) - 1
		if len(raw) > 0 {
			est := int(int64(len(sanitized)) * int64(controlUIAutoMaxFrameBytes-256) / int64(len(raw)))
			if est >= 0 && est < nextLen {
				nextLen = est
			}
		}
		sanitized = sanitized[:nextLen]
	}
}

func (s *liveSession) handleControlUIWindowsRequest(msg protocol.ControlMessage) {
	if s == nil {
		return
	}
	reqID := strings.TrimSpace(msg.RequestID)
	if !s.currentPermissions().Screen {
		s.sendControlRequestError(reqID, protocol.ErrorCodeScreenPermission, "Screen capture permission is disabled for this session.")
		return
	}
	ctx, cancel := context.WithTimeout(s.sessionContext(), 5*time.Second)
	defer cancel()

	wins, err := s.listHostUIWindows(ctx)
	if err != nil {
		s.sendControlRequestError(reqID, protocol.ErrorCodeScreenCapture, err.Error())
		return
	}
	s.recordMCPAudit(fmt.Sprintf("MCP 查看了活动窗口列表（%d 个窗口）", len(wins)))
	_ = s.sendControlSerialized(fitUIWindowsControlMessage(reqID, wins))
}

func (s *liveSession) handleControlUIFocusWindow(msg protocol.ControlMessage) {
	if s == nil {
		return
	}
	reqID := strings.TrimSpace(msg.RequestID)
	perms := s.currentPermissions()
	if !perms.Mouse && !perms.Keyboard {
		ok := false
		_ = s.sendControlSerialized(protocol.ControlMessage{
			Type:      protocol.ControlUIFocusResult,
			RequestID: reqID,
			Enabled:   &ok,
			Code:      protocol.ErrorCodeInput,
			Message:   "Mouse or keyboard input permission is required to focus a window.",
		})
		return
	}
	if s.paused.Load() || s.localPreemptActive() {
		ok := false
		_ = s.sendControlSerialized(protocol.ControlMessage{
			Type:      protocol.ControlUIFocusResult,
			RequestID: reqID,
			Enabled:   &ok,
			Code:      protocol.ErrorCodeInput,
			Message:   "Remote input is currently paused on the host.",
		})
		return
	}

	ctx, cancel := context.WithTimeout(s.sessionContext(), 5*time.Second)
	defer cancel()

	// Check AI app guardrail BEFORE foregrounding a restricted window (fail closed on lookup errors).
	focusWinID := msg.WindowID
	focusWinQuery := msg.WindowQuery
	if s.isMCPController() {
		wins, lErr := s.listHostUIWindows(ctx)
		if lErr != nil {
			s.recordMCPAuditWithDetail("guardrail", "window", "Guardrail failed closed on focus_window: unable to enumerate windows", true)
			okFalse := false
			_ = s.sendControlSerialized(protocol.ControlMessage{
				Type:      protocol.ControlUIFocusResult,
				RequestID: reqID,
				Enabled:   &okFalse,
				Code:      protocol.ErrorCodePolicyBlocked,
				Message:   "Unable to verify target window against AI app guardrail policy.",
			})
			return
		}
		candidate, ok := uiauto.MatchWindow(wins, msg.WindowID, msg.WindowQuery)
		if !ok {
			okFalse := false
			_ = s.sendControlSerialized(protocol.ControlMessage{
				Type:      protocol.ControlUIFocusResult,
				RequestID: reqID,
				Enabled:   &okFalse,
				Code:      protocol.ErrorCodeInput,
				Message:   "Target window not found.",
			})
			return
		}
		if allowed, rule := s.checkMCPWindowGuardrail(candidate.App, candidate.Title); !allowed {
			label := candidate.App
			if label == "" {
				label = candidate.Title
			}
			s.recordMCPAuditWithDetail("guardrail", label, fmt.Sprintf("Guardrail blocked focus_window on %s (rule: %s)", uiauto.TruncateRunes(label, 48), rule), true)
			okFalse := false
			_ = s.sendControlSerialized(protocol.ControlMessage{
				Type:      protocol.ControlUIFocusResult,
				RequestID: reqID,
				Enabled:   &okFalse,
				Code:      protocol.ErrorCodePolicyBlocked,
				Message:   fmt.Sprintf("Blocked by host AI app guardrail policy (%s): %s", rule, label),
			})
			return
		}
		if candidate.ID != "" {
			focusWinID = candidate.ID
			focusWinQuery = ""
		}
	}

	win, err := s.focusHostUIWindow(ctx, focusWinID, focusWinQuery)
	if err != nil {
		ok := false
		_ = s.sendControlSerialized(protocol.ControlMessage{
			Type:      protocol.ControlUIFocusResult,
			RequestID: reqID,
			Enabled:   &ok,
			Code:      protocol.ErrorCodeInput,
			Message:   err.Error(),
		})
		return
	}
	win = uiauto.SanitizeWindow(win)
	label := win.Title
	if label == "" {
		label = win.App
	}
	s.recordMCPAuditWithDetail("ui", win.App, fmt.Sprintf("Focused window %q", uiauto.TruncateRunes(label, 48)), false)

	ok := true
	_ = s.sendControlSerialized(protocol.ControlMessage{
		Type:      protocol.ControlUIFocusResult,
		RequestID: reqID,
		Enabled:   &ok,
		Message:   win.Title,
		UIWindows: []protocol.UIWindowInfo{win},
	})
}

func (s *liveSession) handleControlUITreeRequest(msg protocol.ControlMessage) {
	if s == nil {
		return
	}
	reqID := strings.TrimSpace(msg.RequestID)
	if !s.currentPermissions().Screen {
		s.sendControlRequestError(reqID, protocol.ErrorCodeScreenPermission, "Screen capture permission is disabled for this session.")
		return
	}

	ctx, cancel := context.WithTimeout(s.sessionContext(), 6*time.Second)
	defer cancel()

	// Enforce AI app guardrails before inspecting a targeted or foreground window's UI tree.
	if s.isMCPController() {
		var app, title string
		if msg.WindowID != "" || msg.WindowQuery != "" {
			if wins, lErr := s.listHostUIWindows(ctx); lErr == nil {
				if cand, ok := uiauto.MatchWindow(wins, msg.WindowID, msg.WindowQuery); ok {
					app, title = cand.App, cand.Title
				}
			}
		} else if fg, ok := s.activeForegroundWindowFresh(ctx); ok {
			app, title = fg.App, fg.Title
		}
		if app != "" || title != "" {
			if allowed, rule := s.checkMCPWindowGuardrail(app, title); !allowed {
				label := app
				if label == "" {
					label = title
				}
				s.recordMCPAuditWithDetail("guardrail", label, fmt.Sprintf("Guardrail blocked ui_tree on %s (rule: %s)", uiauto.TruncateRunes(label, 48), rule), true)
				s.sendControlRequestError(reqID, protocol.ErrorCodePolicyBlocked, fmt.Sprintf("Blocked by host AI app guardrail policy (%s): %s", rule, label))
				return
			}
		}
	}

	opts := uiauto.NormalizeTreeOptions(uiauto.TreeOptions{
		WindowID:        msg.WindowID,
		WindowQuery:     msg.WindowQuery,
		MaxDepth:        msg.MaxDepth,
		MaxNodes:        msg.MaxNodes,
		InteractiveOnly: msg.InteractiveOnly,
	})
	nodes, err := s.inspectHostUITree(ctx, opts)
	if err != nil {
		s.sendControlRequestError(reqID, protocol.ErrorCodeScreenCapture, err.Error())
		return
	}
	fitted := fitUITreeControlMessage(reqID, nodes)
	s.recordMCPAuditWithDetail("ui", "", fmt.Sprintf("Inspected UI tree (%d nodes)", len(fitted.UINodes)), false)
	_ = s.sendControlSerialized(fitted)
}

func (s *liveSession) handleControlPrivacyCurtain(msg protocol.ControlMessage) {
	if s == nil {
		return
	}
	reqID := strings.TrimSpace(msg.RequestID)
	perms := s.currentPermissions()
	if !perms.Screen || (!perms.Mouse && !perms.Keyboard) {
		s.sendControlRequestError(reqID, protocol.ErrorCodeScreenPermission, "Screen and input control permissions are required to toggle privacy curtain.")
		return
	}
	if s.isExternalGuest() {
		s.sendControlRequestError(reqID, protocol.ErrorCodePrivacyCurtainUnsupported, "External guest sessions cannot control host privacy curtain.")
		return
	}
	if s.agent == nil {
		return
	}
	enabled := msg.Enabled != nil && *msg.Enabled
	s.agent.setHostPrivacyCurtain(s.id, enabled)
	if enabled {
		s.recordMCPAuditWithDetail("mcp", "", "Enabled host privacy curtain", false)
	} else {
		s.recordMCPAuditWithDetail("mcp", "", "Disabled host privacy curtain", false)
	}
}

func (s *liveSession) handleControlVirtualDisplay(msg protocol.ControlMessage) {
	if s == nil {
		return
	}
	reqID := strings.TrimSpace(msg.RequestID)
	perms := s.currentPermissions()
	if !perms.Screen || (!perms.Mouse && !perms.Keyboard) {
		s.sendControlRequestError(reqID, protocol.ErrorCodeDesktopUnavailable, "Screen and input control permissions are required to toggle virtual display.")
		return
	}
	if s.isExternalGuest() {
		s.sendControlRequestError(reqID, protocol.ErrorCodeDesktopUnavailable, "External guest sessions cannot control host virtual display.")
		return
	}
	enabled := msg.Enabled != nil && *msg.Enabled
	if enabled {
		hasTestStart := s.agent != nil && s.agent.headlessVDD.startFn != nil
		if runtime.GOOS != "windows" && !hasTestStart {
			s.sendControlRequestError(reqID, protocol.ErrorCodeDesktopUnavailable, "Virtual display is only supported on Windows hosts with DeskPeer Virtual Display Driver.")
			return
		}
		if _, err := s.tryActivateHeadlessVDD("control_virtual_display"); err != nil {
			s.sendControlRequestError(reqID, protocol.ErrorCodeDesktopUnavailable, "Virtual display activation failed: "+err.Error())
			return
		}
		s.recordMCPAuditWithDetail("mcp", "", "Enabled host virtual display", false)
		return
	}
	if s.agent != nil && s.agent.isHeadlessVDDActive() {
		s.agent.disableHeadlessVDD()
		s.invalidateMonitorCache()
		s.releaseCachedVideoCapture()
		s.monitorID.Store(-1)
		s.resetNativeCaptureFallbackState()
		s.reexpandVideoOnNextMonitor.Store(true)
		s.sendMonitors()
		s.requestVideoReconfigure()
		s.recordMCPAuditWithDetail("mcp", "", "Disabled host virtual display", false)
	}
}

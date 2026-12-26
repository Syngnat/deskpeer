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
	if !s.isMCPController() || strings.TrimSpace(summary) == "" {
		return
	}
	s.addHostAudit("mcp", summary)
	s.publishHostPresence()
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

	win, err := s.focusHostUIWindow(ctx, msg.WindowID, msg.WindowQuery)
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
	s.recordMCPAudit("MCP 切换焦点至窗口：" + uiauto.TruncateRunes(label, 48))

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
	s.recordMCPAudit(fmt.Sprintf("MCP 读取了界面控件树（%d 个节点）", len(fitted.UINodes)))
	_ = s.sendControlSerialized(fitted)
}

func (s *liveSession) handleControlPrivacyCurtain(msg protocol.ControlMessage) {
	if s == nil {
		return
	}
	reqID := strings.TrimSpace(msg.RequestID)
	if !s.currentPermissions().Screen {
		s.sendControlRequestError(reqID, protocol.ErrorCodeScreenPermission, "Screen permission is required to control privacy curtain.")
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
		s.recordMCPAudit("MCP 开启了本机防窥隐私黑屏")
	} else {
		s.recordMCPAudit("MCP 关闭了本机防窥隐私黑屏")
	}
}

func (s *liveSession) handleControlVirtualDisplay(msg protocol.ControlMessage) {
	if s == nil {
		return
	}
	reqID := strings.TrimSpace(msg.RequestID)
	if !s.currentPermissions().Screen {
		s.sendControlRequestError(reqID, protocol.ErrorCodeScreenPermission, "Screen permission is required to control virtual display.")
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
		s.recordMCPAudit("MCP 挂载了虚拟显示器")
		return
	}
	if s.agent != nil && s.agent.isHeadlessVDDActive() {
		s.agent.disableHeadlessVDD()
		s.invalidateMonitorCache()
		s.releaseCachedVideoCapture()
		s.monitorID.Store(-1)
		s.sendMonitors()
		s.recordMCPAudit("MCP 卸载了虚拟显示器")
	}
}

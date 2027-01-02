package mcpsrv

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/portforward"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

const (
	defaultUITreeMaxDepth   = 6
	maxUITreeMaxDepth       = 16
	defaultUITreeMaxNodes   = 120
	maxUITreeMaxNodes       = 500
	defaultBatchSettleMs    = 250
	maxBatchSettleMs        = 5000
	maxBatchWaitMs          = 5000
	maxBatchActionsPerCall  = 64
	defaultControlRPCTimeout = 10 * time.Second
)

func (s *mcpSession) doneCh() <-chan struct{} {
	if s == nil || s.ctx == nil {
		return nil
	}
	return s.ctx.Done()
}

func (s *mcpSession) waitForChannelOpen(ctx context.Context, dc *webrtc.DataChannel, label string, maxWait time.Duration) error {
	if dc == nil {
		return fmt.Errorf("%s channel is not open", label)
	}
	if dc.ReadyState() == webrtc.DataChannelStateOpen {
		return nil
	}
	if dc.ReadyState() != webrtc.DataChannelStateConnecting {
		return fmt.Errorf("%s channel is not open (state: %s)", label, dc.ReadyState().String())
	}
	waitCtx, cancel := context.WithTimeout(ctx, maxWait)
	defer cancel()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		st := dc.ReadyState()
		if st == webrtc.DataChannelStateOpen {
			return nil
		}
		if st == webrtc.DataChannelStateClosing || st == webrtc.DataChannelStateClosed {
			return fmt.Errorf("%s channel closed before becoming ready", label)
		}
		select {
		case <-ticker.C:
		case <-s.doneCh():
			return errors.New("remote session disconnected")
		case <-waitCtx.Done():
			if dc.ReadyState() == webrtc.DataChannelStateOpen {
				return nil
			}
			return fmt.Errorf("%s channel is not open", label)
		}
	}
}

func (s *mcpSession) sendControlMessage(ctx context.Context, msg protocol.ControlMessage) error {
	if s.controlSendFn != nil {
		return s.controlSendFn(msg)
	}
	if err := s.waitForChannelOpen(ctx, s.channels.Control, "control", 3*time.Second); err != nil {
		return err
	}
	return session.SendControl(s.channels.Control, msg)
}

func (s *mcpSession) sendControlRPC(ctx context.Context, msg protocol.ControlMessage, timeout time.Duration) (protocol.ControlMessage, error) {
	if msg.RequestID == "" {
		msg.RequestID = "ctrl-" + protocol.NewID()[:12]
	}
	ch := make(chan protocol.ControlMessage, 1)
	s.mu.Lock()
	if s.ctrlWaiters == nil {
		s.ctrlWaiters = make(map[string]chan protocol.ControlMessage)
	}
	s.ctrlWaiters[msg.RequestID] = ch
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.ctrlWaiters, msg.RequestID)
		s.mu.Unlock()
	}()

	if err := s.sendControlMessage(ctx, msg); err != nil {
		return protocol.ControlMessage{}, err
	}
	if timeout <= 0 {
		timeout = defaultControlRPCTimeout
	}
	rpcCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	select {
	case resp := <-ch:
		if resp.Type == protocol.ControlError {
			errText := strings.TrimSpace(resp.Message)
			if errText == "" {
				errText = "remote host rejected control request"
			}
			return resp, errors.New(errText)
		}
		return resp, nil
	case <-s.doneCh():
		return protocol.ControlMessage{}, errors.New("remote session disconnected")
	case <-rpcCtx.Done():
		return protocol.ControlMessage{}, fmt.Errorf("remote control request %q timed out", msg.Type)
	}
}

func channelUsable(dc *webrtc.DataChannel) bool {
	if dc == nil {
		return false
	}
	st := dc.ReadyState()
	return st == webrtc.DataChannelStateOpen || st == webrtc.DataChannelStateConnecting
}

func (s *mcpSession) openChannelLabels() []string {
	if s == nil {
		return nil
	}
	var out []string
	addIfOpen := func(label string, dc *webrtc.DataChannel, hasHook bool) {
		if hasHook || (dc != nil && dc.ReadyState() == webrtc.DataChannelStateOpen) {
			out = append(out, label)
		}
	}
	addIfOpen(protocol.DataChannelControl, s.channels.Control, s.controlSendFn != nil)
	addIfOpen(protocol.DataChannelInput, s.channels.Input, s.inputSendFn != nil)
	addIfOpen(protocol.DataChannelClipboard, s.channels.Clipboard, false)
	addIfOpen(protocol.DataChannelFiles, s.channels.Files, false)
	addIfOpen(protocol.DataChannelFS, s.channels.FS, false)
	addIfOpen(protocol.DataChannelTerminal, s.channels.Terminal, s.terminalSendFn != nil)
	addIfOpen(protocol.DataChannelAgent, s.channels.Agent, s.agentSendFn != nil)
	addIfOpen(protocol.DataChannelPortForward, s.channels.PortForward, s.pfTransport != nil)
	return out
}

func (s *mcpSession) isCompatibleFor(requiredKind string, needWrite bool) bool {
	if s == nil || s.closed.Load() {
		return false
	}
	if needWrite && s.viewOnly {
		return false
	}
	s.mu.Lock()
	permsKnown := s.permissionsReceived
	perms := s.permissions
	s.mu.Unlock()

	switch requiredKind {
	case "", protocol.SessionKindDesktop, SessionKindOmni:
		return s.isDesktopLike()
	case protocol.SessionKindShell:
		if s.kind == protocol.SessionKindShell {
			return true
		}
		if !s.isDesktopLike() {
			return false
		}
		if permsKnown && !perms.Terminal {
			return false
		}
		return s.terminalSendFn != nil || channelUsable(s.channels.Terminal)
	case protocol.SessionKindFiles:
		if s.kind == protocol.SessionKindFiles {
			return true
		}
		if !s.isDesktopLike() {
			return false
		}
		if permsKnown && !perms.Files {
			return false
		}
		return s.fsSendFn != nil || channelUsable(s.channels.FS) || channelUsable(s.channels.Files)
	case protocol.SessionKindAgent:
		if permsKnown && !perms.AgentCLI {
			return false
		}
		if s.kind == protocol.SessionKindAgent {
			return true
		}
		if !s.isDesktopLike() {
			return false
		}
		return s.agentSendFn != nil || channelUsable(s.channels.Agent)
	case protocol.SessionKindPortForward:
		if s.kind == protocol.SessionKindPortForward {
			return true
		}
		if !s.isDesktopLike() {
			return false
		}
		if permsKnown && !perms.PortForward {
			return false
		}
		return s.pfTransport != nil || channelUsable(s.channels.PortForward)
	default:
		return s.kind == requiredKind || s.isDesktopLike()
	}
}

func deviceMatchesIDOrCode(d client.Device, idKey string) bool {
	idKey = strings.TrimSpace(idKey)
	if idKey == "" {
		return false
	}
	if d.ID == idKey {
		return true
	}
	norm := normalizeDeviceCodeKey(idKey)
	return d.DeviceCode != "" && normalizeDeviceCodeKey(d.DeviceCode) == norm
}

func pickBestSession(candidates []*mcpSession, requiredKind string) *mcpSession {
	var best *mcpSession
	var bestActive time.Time
	var bestExact bool
	for _, s := range candidates {
		s.mu.Lock()
		active := s.lastActive
		s.mu.Unlock()
		exact := s.kind == requiredKind || (requiredKind == protocol.SessionKindDesktop && s.isDesktopLike())
		if best == nil || (exact && !bestExact) || (exact == bestExact && active.After(bestActive)) {
			best = s
			bestActive = active
			bestExact = exact
		}
	}
	return best
}

func (b *LiveBackend) findOpenSessionsMatchingLocked(deviceID, deviceName string) (matchedDeviceIDs []string, byDevice map[string][]*mcpSession) {
	idKey := strings.TrimSpace(deviceID)
	nameKey := strings.TrimSpace(deviceName)
	byDevice = make(map[string][]*mcpSession)

	if idKey != "" {
		normDigits := normalizeRemoteCodeDigits(idKey)
		for _, s := range b.sessions {
			if s == nil || s.closed.Load() {
				continue
			}
			if deviceMatchesIDOrCode(s.device, idKey) || (normDigits != "" && s.dialCode == normDigits) {
				if _, seen := byDevice[s.device.ID]; !seen {
					matchedDeviceIDs = append(matchedDeviceIDs, s.device.ID)
				}
				byDevice[s.device.ID] = append(byDevice[s.device.ID], s)
			}
		}
		return matchedDeviceIDs, byDevice
	}

	if nameKey == "" {
		return nil, byDevice
	}

	if normDigits := normalizeRemoteCodeDigits(nameKey); normDigits != "" {
		for _, s := range b.sessions {
			if s == nil || s.closed.Load() {
				continue
			}
			if deviceMatchesIDOrCode(s.device, nameKey) || s.dialCode == normDigits {
				if _, seen := byDevice[s.device.ID]; !seen {
					matchedDeviceIDs = append(matchedDeviceIDs, s.device.ID)
				}
				byDevice[s.device.ID] = append(byDevice[s.device.ID], s)
			}
		}
		if len(matchedDeviceIDs) > 0 {
			return matchedDeviceIDs, byDevice
		}
	}

	// Prefer exact case-insensitive device name match before falling back to substring.
	for _, s := range b.sessions {
		if s == nil || s.closed.Load() {
			continue
		}
		if strings.EqualFold(s.device.Name, nameKey) {
			if _, seen := byDevice[s.device.ID]; !seen {
				matchedDeviceIDs = append(matchedDeviceIDs, s.device.ID)
			}
			byDevice[s.device.ID] = append(byDevice[s.device.ID], s)
		}
	}
	if len(matchedDeviceIDs) > 0 {
		return matchedDeviceIDs, byDevice
	}

	lower := strings.ToLower(nameKey)
	for _, s := range b.sessions {
		if s == nil || s.closed.Load() {
			continue
		}
		if strings.Contains(strings.ToLower(s.device.Name), lower) {
			if _, seen := byDevice[s.device.ID]; !seen {
				matchedDeviceIDs = append(matchedDeviceIDs, s.device.ID)
			}
			byDevice[s.device.ID] = append(byDevice[s.device.ID], s)
		}
	}
	return matchedDeviceIDs, byDevice
}

// ResolveSessionID implements PowerBackend so tools can omit session_id when
// device_id or device_name identifies an open session or an auto-connectable device.
func (b *LiveBackend) ResolveSessionID(ctx context.Context, sessionID, deviceID, deviceName, requiredKind string, needWrite bool) (string, error) {
	s, err := b.resolveOrReuseSession(ctx, sessionID, deviceID, deviceName, requiredKind, needWrite)
	if err != nil {
		return "", err
	}
	return s.id, nil
}

func (b *LiveBackend) resolveOrReuseSession(ctx context.Context, sessionID, deviceID, deviceName, requiredKind string, needWrite bool) (*mcpSession, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID != "" {
		return b.getSession(sessionID)
	}
	idKey := strings.TrimSpace(deviceID)
	nameKey := strings.TrimSpace(deviceName)
	if idKey == "" && nameKey == "" {
		return nil, errors.New("session_id (or device_id / device_name) is required")
	}

	// 1. Check already-open compatible sessions first (zero extra network round-trips).
	b.mu.Lock()
	devIDs, byDev := b.findOpenSessionsMatchingLocked(idKey, nameKey)
	if len(devIDs) > 1 {
		b.mu.Unlock()
		return nil, fmt.Errorf("ambiguous device_name %q matched %d active sessions; specify session_id or device_id", nameKey, len(devIDs))
	}
	if len(devIDs) == 1 {
		var compat []*mcpSession
		for _, cand := range byDev[devIDs[0]] {
			if cand.isCompatibleFor(requiredKind, needWrite) {
				compat = append(compat, cand)
			}
		}
		if chosen := pickBestSession(compat, requiredKind); chosen != nil {
			b.mu.Unlock()
			chosen.touch()
			return chosen, nil
		}
	}
	b.mu.Unlock()

	// 2. Serialize auto-connect so concurrent tool calls targeting the same
	// unconnected device share one freshly opened session.
	b.autoConnectMu.Lock()
	defer b.autoConnectMu.Unlock()

	b.mu.Lock()
	devIDs, byDev = b.findOpenSessionsMatchingLocked(idKey, nameKey)
	if len(devIDs) == 1 {
		var compat []*mcpSession
		for _, cand := range byDev[devIDs[0]] {
			if cand.isCompatibleFor(requiredKind, needWrite) {
				compat = append(compat, cand)
			}
		}
		if chosen := pickBestSession(compat, requiredKind); chosen != nil {
			b.mu.Unlock()
			chosen.touch()
			return chosen, nil
		}
	}
	b.mu.Unlock()

	// If a custom connectFn hook is installed (unit tests), delegate directly.
	if b.connectFn != nil {
		dialKind := requiredKind
		if dialKind == "" || dialKind == protocol.SessionKindDesktop {
			dialKind = SessionKindOmni
		}
		resp, err := b.Connect(ctx, ConnectRequest{
			DeviceID:   idKey,
			DeviceName: nameKey,
			Kind:       dialKind,
			ViewOnly:   b.cfg.ReadOnly,
		})
		if err != nil {
			return nil, err
		}
		return b.getSession(resp.SessionID)
	}

	if b.auth == nil {
		return nil, errors.New("no active session found for target device; call deskpeer_connect first")
	}
	codeDigits := remoteCodeFromTarget(idKey, nameKey)
	if _, err := b.auth.EnsureAuthenticated(ctx); err != nil {
		if codeDigits != "" {
			return nil, fmt.Errorf("remote code %q is not connected yet; call deskpeer_connect first (requires remote approval or unattended PIN)", codeDigits)
		}
		return nil, err
	}
	dev, err := b.resolveTargetDevice(ctx, idKey, nameKey)
	if err != nil {
		if codeDigits != "" && errors.Is(err, errDeviceNotFound) {
			return nil, fmt.Errorf("remote code %q is not in your account device list; call deskpeer_connect first (requires remote approval or unattended PIN)", codeDigits)
		}
		return nil, err
	}

	// Re-check open sessions by canonical resolved device ID.
	b.mu.Lock()
	_, byCanonical := b.findOpenSessionsMatchingLocked(dev.ID, "")
	var compat []*mcpSession
	for _, cand := range byCanonical[dev.ID] {
		if cand.isCompatibleFor(requiredKind, needWrite) {
			compat = append(compat, cand)
		}
	}
	if chosen := pickBestSession(compat, requiredKind); chosen != nil {
		b.mu.Unlock()
		chosen.touch()
		return chosen, nil
	}
	b.mu.Unlock()

	policy := strings.ToLower(strings.TrimSpace(dev.AuthPolicy))
	if policy == "pin" || policy == protocol.SessionModeUnattended {
		return nil, fmt.Errorf("device %q requires an unattended PIN; call deskpeer_connect with pin first", dev.Name)
	}
	if dev.IsExternal() && !dev.IsTrustedExternal() {
		return nil, fmt.Errorf("external device %q requires explicit approval or PIN; call deskpeer_connect first", dev.Name)
	}

	dialKind := requiredKind
	if dialKind == "" || dialKind == protocol.SessionKindDesktop {
		dialKind = SessionKindOmni
	}
	resp, err := b.Connect(ctx, ConnectRequest{
		DeviceID: dev.ID,
		Kind:     dialKind,
		ViewOnly: b.cfg.ReadOnly,
	})
	if err != nil {
		return nil, err
	}
	return b.getSession(resp.SessionID)
}

func (s *mcpSession) syncNativeCoordinateSpace() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if mw, mh := s.monitorDimensionsLocked(0); mw > 0 && mh > 0 {
		s.lastShotWidth = mw
		s.lastShotHeight = mh
	}
	s.mu.Unlock()
}

func (b *LiveBackend) ListWindows(ctx context.Context, req ListWindowsRequest) (ListWindowsResponse, error) {
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindDesktop, false)
	if err != nil {
		return ListWindowsResponse{}, err
	}
	if !s.isDesktopLike() {
		return ListWindowsResponse{}, fmt.Errorf("deskpeer_list_windows requires a 'desktop' or 'omni' session (current kind: %s)", s.kind)
	}
	resp, err := s.sendControlRPC(ctx, protocol.ControlMessage{
		Type:      protocol.ControlUIWindowsRequest,
		RequestID: "win-" + protocol.NewID()[:12],
	}, defaultControlRPCTimeout)
	if err != nil {
		return ListWindowsResponse{}, err
	}
	s.syncNativeCoordinateSpace()
	wins := resp.UIWindows
	if wins == nil {
		wins = []protocol.UIWindowInfo{}
	}
	return ListWindowsResponse{
		SessionID: s.id,
		Count:     len(wins),
		Windows:   wins,
	}, nil
}

func (b *LiveBackend) FocusWindow(ctx context.Context, req FocusWindowRequest) (FocusWindowResponse, error) {
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindDesktop, true)
	if err != nil {
		return FocusWindowResponse{}, err
	}
	if s.viewOnly {
		return FocusWindowResponse{}, errors.New("session is view-only; focusing windows is disabled")
	}
	if !s.isDesktopLike() {
		return FocusWindowResponse{}, fmt.Errorf("deskpeer_focus_window requires a 'desktop' or 'omni' session (current kind: %s)", s.kind)
	}
	winID := strings.TrimSpace(req.WindowID)
	query := firstNonEmpty(req.Query, req.WindowQuery)
	if winID == "" && query == "" {
		return FocusWindowResponse{}, errors.New("window_id or query is required")
	}

	resp, err := s.sendControlRPC(ctx, protocol.ControlMessage{
		Type:        protocol.ControlUIFocusWindow,
		RequestID:   "focus-" + protocol.NewID()[:12],
		WindowID:    winID,
		WindowQuery: query,
	}, defaultControlRPCTimeout)
	if err != nil {
		return FocusWindowResponse{}, err
	}
	if resp.Enabled != nil && !*resp.Enabled {
		msg := strings.TrimSpace(resp.Message)
		if msg == "" {
			msg = "failed to focus remote window"
		}
		return FocusWindowResponse{}, errors.New(msg)
	}
	var matched *protocol.UIWindowInfo
	if len(resp.UIWindows) > 0 {
		cp := resp.UIWindows[0]
		matched = &cp
		s.syncNativeCoordinateSpace()
	}
	return FocusWindowResponse{
		OK:        true,
		SessionID: s.id,
		Window:    matched,
		Message:   strings.TrimSpace(resp.Message),
	}, nil
}

func (b *LiveBackend) UITree(ctx context.Context, req UITreeRequest) (UITreeResponse, error) {
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindDesktop, false)
	if err != nil {
		return UITreeResponse{}, err
	}
	if !s.isDesktopLike() {
		return UITreeResponse{}, fmt.Errorf("deskpeer_ui_tree requires a 'desktop' or 'omni' session (current kind: %s)", s.kind)
	}
	winID := strings.TrimSpace(req.WindowID)
	winQuery := firstNonEmpty(req.WindowQuery, req.Query)
	maxDepth := req.MaxDepth
	if maxDepth <= 0 {
		maxDepth = defaultUITreeMaxDepth
	} else if maxDepth > maxUITreeMaxDepth {
		maxDepth = maxUITreeMaxDepth
	}
	maxNodes := req.MaxNodes
	if maxNodes <= 0 {
		maxNodes = defaultUITreeMaxNodes
	} else if maxNodes > maxUITreeMaxNodes {
		maxNodes = maxUITreeMaxNodes
	}
	interactiveOnly := true
	if req.InteractiveOnly != nil {
		interactiveOnly = *req.InteractiveOnly
	}

	resp, err := s.sendControlRPC(ctx, protocol.ControlMessage{
		Type:            protocol.ControlUITreeRequest,
		RequestID:       "tree-" + protocol.NewID()[:12],
		WindowID:        winID,
		WindowQuery:     winQuery,
		MaxDepth:        maxDepth,
		MaxNodes:        maxNodes,
		InteractiveOnly: interactiveOnly,
	}, 12*time.Second)
	if err != nil {
		return UITreeResponse{}, err
	}
	s.syncNativeCoordinateSpace()
	nodes := resp.UINodes
	if nodes == nil {
		nodes = []protocol.UITreeNode{}
	}
	return UITreeResponse{
		SessionID:       s.id,
		Count:           len(nodes),
		WindowID:        winID,
		WindowQuery:     winQuery,
		MaxDepth:        maxDepth,
		MaxNodes:        maxNodes,
		InteractiveOnly: interactiveOnly,
		Nodes:           nodes,
	}, nil
}

func (b *LiveBackend) BatchActions(ctx context.Context, req BatchActionsRequest) (BatchActionsResponse, error) {
	if len(req.Actions) == 0 {
		return BatchActionsResponse{}, errors.New("actions must contain at least one step")
	}
	if len(req.Actions) > maxBatchActionsPerCall {
		return BatchActionsResponse{}, fmt.Errorf("actions exceeds maximum batch size of %d", maxBatchActionsPerCall)
	}
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindDesktop, true)
	if err != nil {
		return BatchActionsResponse{}, err
	}
	if s.viewOnly {
		return BatchActionsResponse{}, errors.New("session is view-only; batch input actions are disabled")
	}
	if !s.isDesktopLike() {
		return BatchActionsResponse{}, fmt.Errorf("deskpeer_batch_actions requires a 'desktop' or 'omni' session (current kind: %s)", s.kind)
	}

	res := BatchActionsResponse{
		SessionID:  s.id,
		TotalSteps: len(req.Actions),
		Steps:      make([]BatchStepResult, 0, len(req.Actions)),
	}

	for idx, act := range req.Actions {
		if err := ctx.Err(); err != nil {
			failedIdx := idx
			res.FailedIndex = &failedIdx
			res.Error = err.Error()
			return res, err
		}
		kind := strings.ToLower(firstNonEmpty(act.Type, act.Action))
		var stepErr error
		var stepMsg string

		switch kind {
		case "move", "mouse_move":
			stepErr = b.MouseMove(ctx, MousePointRequest{
				SessionID: s.id,
				X:         act.X,
				Y:         act.Y,
				PX:        act.PX,
				PY:        act.PY,
			})
		case "click", "mouse_click":
			stepErr = b.MouseClick(ctx, MouseClickRequest{
				SessionID: s.id,
				X:         act.X,
				Y:         act.Y,
				PX:        act.PX,
				PY:        act.PY,
				Button:    act.Button,
				Clicks:    act.Clicks,
				Modifiers: act.Modifiers,
			})
		case "drag", "mouse_drag":
			stepErr = b.MouseDrag(ctx, MouseDragRequest{
				SessionID: s.id,
				StartX:    act.StartX,
				StartY:    act.StartY,
				StartPX:   act.StartPX,
				StartPY:   act.StartPY,
				EndX:      act.EndX,
				EndY:      act.EndY,
				EndPX:     act.EndPX,
				EndPY:     act.EndPY,
				Button:    act.Button,
				Steps:     act.Steps,
			})
		case "scroll", "mouse_scroll":
			stepErr = b.MouseScroll(ctx, MouseScrollRequest{
				SessionID: s.id,
				X:         act.X,
				Y:         act.Y,
				PX:        act.PX,
				PY:        act.PY,
				DeltaY:    act.DeltaY,
				DeltaX:    act.DeltaX,
			})
		case "type", "keyboard_type":
			stepErr = b.KeyboardType(ctx, KeyboardTypeRequest{
				SessionID:  s.id,
				Text:       act.Text,
				PressEnter: act.PressEnter,
			})
		case "press", "keyboard_press":
			stepErr = b.KeyboardPress(ctx, KeyboardPressRequest{
				SessionID: s.id,
				Key:       act.Key,
				Combo:     act.Combo,
				Modifiers: act.Modifiers,
			})
		case "wait", "sleep":
			ms := act.Ms
			if ms < 0 {
				stepErr = errors.New("wait ms cannot be negative")
			} else {
				if ms > maxBatchWaitMs {
					ms = maxBatchWaitMs
				}
				stepErr = sleepWithContext(ctx, time.Duration(ms)*time.Millisecond)
				stepMsg = fmt.Sprintf("waited %dms", ms)
			}
		case "focus_window":
			fRes, fErr := b.FocusWindow(ctx, FocusWindowRequest{
				SessionID:   s.id,
				WindowID:    act.WindowID,
				Query:       act.Query,
				WindowQuery: act.WindowQuery,
			})
			stepErr = fErr
			stepMsg = fRes.Message
		case "screenshot":
			shot, sErr := b.Screenshot(ctx, ScreenshotRequest{
				SessionID:  s.id,
				MonitorID:  act.MonitorID,
				MaxWidth:   act.MaxWidth,
				Quality:    act.Quality,
				CropX:      act.CropX,
				CropY:      act.CropY,
				CropW:      act.CropW,
				CropH:      act.CropH,
				DrawCursor: act.DrawCursor,
			})
			stepErr = sErr
			if sErr == nil {
				res.Screenshots = append(res.Screenshots, shot)
				stepMsg = fmt.Sprintf("%dx%d", shot.Width, shot.Height)
			}
		default:
			stepErr = fmt.Errorf("unsupported batch action type %q", kind)
		}

		if stepErr != nil {
			failedIdx := idx
			res.FailedIndex = &failedIdx
			res.Error = fmt.Sprintf("step %d (%s): %v", idx, kind, stepErr)
			res.Steps = append(res.Steps, BatchStepResult{
				Index:   idx,
				Type:    kind,
				OK:      false,
				Message: stepErr.Error(),
			})
			return res, errors.New(res.Error)
		}
		res.Steps = append(res.Steps, BatchStepResult{
			Index:   idx,
			Type:    kind,
			OK:      true,
			Message: stepMsg,
		})
		res.CompletedSteps = idx + 1
	}

	finalShot := true
	if req.FinalScreenshot != nil {
		finalShot = *req.FinalScreenshot
	}
	if finalShot {
		settleMs := defaultBatchSettleMs
		if req.SettleMs != nil {
			settleMs = *req.SettleMs
			if settleMs < 0 {
				settleMs = 0
			} else if settleMs > maxBatchSettleMs {
				settleMs = maxBatchSettleMs
			}
		}
		if err := sleepWithContext(ctx, time.Duration(settleMs)*time.Millisecond); err != nil {
			res.Error = "actions completed, but settle wait was cancelled: " + err.Error()
			return res, errors.New(res.Error)
		}
		shot, sErr := b.Screenshot(ctx, ScreenshotRequest{
			SessionID:  s.id,
			MaxWidth:   req.MaxWidth,
			Quality:    req.Quality,
			DrawCursor: req.DrawCursor,
		})
		if sErr != nil {
			res.Error = "actions completed, but final_screenshot failed: " + sErr.Error()
			return res, errors.New(res.Error)
		}
		res.Screenshots = append(res.Screenshots, shot)
	}

	res.OK = true
	return res, nil
}

// --- E2EE Port-Forwarding over portforward.Mux ---

func (s *mcpSession) takePreboundListener(addr string) net.Listener {
	s.pfMu.Lock()
	defer s.pfMu.Unlock()
	if s.pfPreboundLn == nil {
		return nil
	}
	ln := s.pfPreboundLn[addr]
	delete(s.pfPreboundLn, addr)
	return ln
}

func (s *mcpSession) getOrCreatePortForwardMuxLocked() *portforward.Mux {
	if s.pfClosed {
		return nil
	}
	if s.pfMux != nil && !s.pfMux.Closed() {
		return s.pfMux
	}
	tr := s.pfTransport
	if tr == nil {
		tr = portforward.DataChannelTransport{DC: s.channels.PortForward}
	}
	s.pfMux = portforward.NewMux(portforward.MuxOptions{
		Role:      portforward.RoleController,
		Transport: tr,
		Listen: func(network, addr string) (net.Listener, error) {
			if ln := s.takePreboundListener(addr); ln != nil {
				return ln, nil
			}
			return net.Listen(network, addr)
		},
	})
	return s.pfMux
}

func (s *mcpSession) handlePortForwardMessage(data []byte) {
	if s == nil || s.closed.Load() {
		return
	}
	s.pfMu.Lock()
	mux := s.getOrCreatePortForwardMuxLocked()
	s.pfMu.Unlock()
	if mux != nil {
		mux.HandleMessage(data)
	}
}

func (s *mcpSession) closePortForward() {
	if s == nil {
		return
	}
	s.pfMu.Lock()
	s.pfClosed = true
	mux := s.pfMux
	s.pfMux = nil
	s.pfRules = nil
	prebound := s.pfPreboundLn
	s.pfPreboundLn = nil
	s.pfMu.Unlock()

	for _, ln := range prebound {
		if ln != nil {
			_ = ln.Close()
		}
	}
	if mux != nil {
		mux.Close()
	}
}

func (s *mcpSession) activePortForwardCount() int {
	if s == nil {
		return 0
	}
	s.pfMu.Lock()
	mux := s.pfMux
	s.pfMu.Unlock()
	if mux == nil || mux.Closed() {
		return 0
	}
	return mux.ActiveCount()
}

func (s *mcpSession) snapshotPortForwardRules() []PortForwardRuleInfo {
	if s == nil || s.closed.Load() {
		return nil
	}
	s.pfMu.Lock()
	rules := append([]portforward.Rule(nil), s.pfRules...)
	mux := s.pfMux
	s.pfMu.Unlock()
	if len(rules) == 0 || mux == nil {
		return nil
	}
	stats := mux.SnapshotStats()
	out := make([]PortForwardRuleInfo, 0, len(rules))
	for _, r := range rules {
		rt := stats[r.ID]
		localAddr := rt.BoundAddr
		if localAddr == "" {
			localAddr = net.JoinHostPort(r.LocalHost, strconv.Itoa(r.LocalPort))
		}
		localPort := r.LocalPort
		if _, portStr, err := net.SplitHostPort(localAddr); err == nil {
			if p, pErr := strconv.Atoi(portStr); pErr == nil && p > 0 {
				localPort = p
			}
		}
		state := rt.State
		if state == "" {
			state = portforward.RuleStatePending
		}
		out = append(out, PortForwardRuleInfo{
			RuleID:      r.ID,
			SessionID:   s.id,
			DeviceID:    s.device.ID,
			DeviceName:  s.device.Name,
			Name:        r.Name,
			LocalAddr:   localAddr,
			LocalPort:   localPort,
			RemoteAddr:  net.JoinHostPort(r.RemoteHost, strconv.Itoa(r.RemotePort)),
			RemoteHost:  r.RemoteHost,
			RemotePort:  r.RemotePort,
			State:       state,
			ActiveConns: rt.ActiveConns,
			TotalConns:  rt.TotalConns,
			BytesSent:   rt.BytesSent,
			BytesRecv:   rt.BytesRecv,
		})
	}
	return out
}

func (b *LiveBackend) PortForwardStart(ctx context.Context, req PortForwardStartRequest) (PortForwardRuleInfo, error) {
	if req.RemotePort < 1 || req.RemotePort > 65535 {
		return PortForwardRuleInfo{}, fmt.Errorf("remote_port %d must be between 1 and 65535", req.RemotePort)
	}
	if req.LocalPort < 0 || req.LocalPort > 65535 {
		return PortForwardRuleInfo{}, fmt.Errorf("local_port %d must be 0 (ephemeral) or between 1 and 65535", req.LocalPort)
	}

	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindPortForward, true)
	if err != nil {
		return PortForwardRuleInfo{}, err
	}
	if s.viewOnly {
		return PortForwardRuleInfo{}, errors.New("session is view-only; port forwarding is disabled")
	}
	if s.kind != protocol.SessionKindPortForward && !s.isDesktopLike() {
		return PortForwardRuleInfo{}, fmt.Errorf("deskpeer_port_forward_start requires a 'desktop', 'omni', or 'port_forward' session (current kind: %s)", s.kind)
	}
	if s.pfTransport == nil {
		if err := s.waitForChannelOpen(ctx, s.channels.PortForward, "port-forward", 3*time.Second); err != nil {
			return PortForwardRuleInfo{}, err
		}
	}

	remoteHost := portforward.NormalizeHost(req.RemoteHost, "127.0.0.1")
	if strings.ContainsAny(remoteHost, " \t\r\n/\\") {
		return PortForwardRuleInfo{}, fmt.Errorf("invalid remote_host %q", req.RemoteHost)
	}

	// Pre-bind ephemeral listener when local_port == 0 so portforward.ValidateRule
	// sees the real OS-assigned port with zero TOCTOU port-stealing window.
	localPort := req.LocalPort
	var prebound net.Listener
	var preboundKey string
	if localPort == 0 {
		ln, lErr := net.Listen("tcp", "127.0.0.1:0")
		if lErr != nil {
			return PortForwardRuleInfo{}, fmt.Errorf("bind ephemeral local port: %w", lErr)
		}
		tcpAddr, ok := ln.Addr().(*net.TCPAddr)
		if !ok || tcpAddr.Port <= 0 {
			_ = ln.Close()
			return PortForwardRuleInfo{}, errors.New("failed to determine ephemeral TCP port")
		}
		localPort = tcpAddr.Port
		prebound = ln
		preboundKey = net.JoinHostPort("127.0.0.1", strconv.Itoa(localPort))
	}

	ruleID := "pf-" + protocol.NewID()[:12]
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = fmt.Sprintf("127.0.0.1:%d->%s:%d", localPort, remoteHost, req.RemotePort)
	}
	rule := portforward.NormalizeRule(portforward.Rule{
		ID:         ruleID,
		DeviceID:   s.device.ID,
		Name:       name,
		Direction:  portforward.DirectionForward,
		LocalHost:  "127.0.0.1",
		LocalPort:  localPort,
		RemoteHost: remoteHost,
		RemotePort: req.RemotePort,
		Enabled:    true,
	})
	if err := portforward.ValidateRule(rule); err != nil {
		if prebound != nil {
			_ = prebound.Close()
		}
		return PortForwardRuleInfo{}, err
	}

	s.pfMu.Lock()
	if s.pfClosed {
		s.pfMu.Unlock()
		if prebound != nil {
			_ = prebound.Close()
		}
		return PortForwardRuleInfo{}, errors.New("session port-forward channel is closed")
	}
	if conflict, hasConflict := portforward.DetectLocalPortConflict(s.pfRules, rule); hasConflict {
		s.pfMu.Unlock()
		if prebound != nil {
			_ = prebound.Close()
		}
		return PortForwardRuleInfo{}, fmt.Errorf("local_port %d is already active on rule %q", localPort, conflict.ID)
	}
	mux := s.getOrCreatePortForwardMuxLocked()
	if caps, known := mux.HostCapabilities(); known && !caps.Enabled {
		s.pfMu.Unlock()
		if prebound != nil {
			_ = prebound.Close()
		}
		return PortForwardRuleInfo{}, errors.New("port forwarding is disabled by remote host policy")
	}
	if prebound != nil {
		if s.pfPreboundLn == nil {
			s.pfPreboundLn = make(map[string]net.Listener)
		}
		s.pfPreboundLn[preboundKey] = prebound
	}
	s.pfRules = append(s.pfRules, rule)
	rulesSnap := append([]portforward.Rule(nil), s.pfRules...)
	s.pfMu.Unlock()

	mux.SyncRules(rulesSnap)

	// Clean up prebound listener if SyncRules aborted before consuming it.
	if leftover := s.takePreboundListener(preboundKey); leftover != nil {
		_ = leftover.Close()
	}

	rt := mux.SnapshotStats()[ruleID]
	if rt.State == portforward.RuleStateError {
		// Roll back failed rule so dead rules do not linger.
		s.pfMu.Lock()
		kept := s.pfRules[:0]
		for _, r := range s.pfRules {
			if r.ID != ruleID {
				kept = append(kept, r)
			}
		}
		s.pfRules = kept
		rollback := append([]portforward.Rule(nil), s.pfRules...)
		s.pfMu.Unlock()
		mux.SyncRules(rollback)
		errText := strings.TrimSpace(rt.Error)
		if errText == "" {
			errText = fmt.Sprintf("failed to bind 127.0.0.1:%d", localPort)
		}
		return PortForwardRuleInfo{}, errors.New(errText)
	}

	boundAddr := rt.BoundAddr
	if boundAddr == "" {
		boundAddr = net.JoinHostPort("127.0.0.1", strconv.Itoa(localPort))
	}
	return PortForwardRuleInfo{
		RuleID:      ruleID,
		SessionID:   s.id,
		DeviceID:    s.device.ID,
		DeviceName:  s.device.Name,
		Name:        rule.Name,
		LocalAddr:   boundAddr,
		LocalPort:   localPort,
		RemoteAddr:  net.JoinHostPort(rule.RemoteHost, strconv.Itoa(rule.RemotePort)),
		RemoteHost:  rule.RemoteHost,
		RemotePort:  rule.RemotePort,
		State:       firstNonEmpty(rt.State, portforward.RuleStateListening),
		ActiveConns: rt.ActiveConns,
		TotalConns:  rt.TotalConns,
		BytesSent:   rt.BytesSent,
		BytesRecv:   rt.BytesRecv,
	}, nil
}

func (b *LiveBackend) matchingOpenSessionsForPortForward(sessionID, deviceID, deviceName string) ([]*mcpSession, error) {
	sid := strings.TrimSpace(sessionID)
	if sid != "" {
		s, err := b.getSession(sid)
		if err != nil {
			return nil, err
		}
		return []*mcpSession{s}, nil
	}
	idKey := strings.TrimSpace(deviceID)
	nameKey := strings.TrimSpace(deviceName)
	b.mu.Lock()
	defer b.mu.Unlock()
	if idKey != "" || nameKey != "" {
		devIDs, byDev := b.findOpenSessionsMatchingLocked(idKey, nameKey)
		if len(devIDs) > 1 {
			return nil, fmt.Errorf("ambiguous device_name %q matched %d active sessions; specify session_id or device_id", nameKey, len(devIDs))
		}
		if len(devIDs) == 0 {
			return nil, nil
		}
		return append([]*mcpSession(nil), byDev[devIDs[0]]...), nil
	}
	out := make([]*mcpSession, 0, len(b.sessions))
	for _, s := range b.sessions {
		if s != nil && !s.closed.Load() {
			out = append(out, s)
		}
	}
	return out, nil
}

func (b *LiveBackend) PortForwardList(_ context.Context, req PortForwardListRequest) ([]PortForwardRuleInfo, error) {
	targets, err := b.matchingOpenSessionsForPortForward(req.SessionID, req.DeviceID, req.DeviceName)
	if err != nil {
		return nil, err
	}
	out := make([]PortForwardRuleInfo, 0)
	for _, s := range targets {
		out = append(out, s.snapshotPortForwardRules()...)
	}
	return out, nil
}

func (b *LiveBackend) PortForwardStop(_ context.Context, req PortForwardStopRequest) (PortForwardStopResponse, error) {
	ruleID := strings.TrimSpace(req.RuleID)
	if ruleID == "" && req.LocalPort <= 0 {
		return PortForwardStopResponse{}, errors.New("rule_id or local_port is required")
	}
	targets, err := b.matchingOpenSessionsForPortForward(req.SessionID, req.DeviceID, req.DeviceName)
	if err != nil {
		return PortForwardStopResponse{}, err
	}
	for _, s := range targets {
		if s.viewOnly {
			continue
		}
		s.pfMu.Lock()
		idx := -1
		var matched portforward.Rule
		for i, r := range s.pfRules {
			if (ruleID != "" && r.ID == ruleID) || (ruleID == "" && req.LocalPort > 0 && r.LocalPort == req.LocalPort) {
				idx = i
				matched = r
				break
			}
		}
		if idx < 0 {
			s.pfMu.Unlock()
			continue
		}
		s.pfRules = append(s.pfRules[:idx], s.pfRules[idx+1:]...)
		remaining := append([]portforward.Rule(nil), s.pfRules...)
		mux := s.pfMux
		s.pfMu.Unlock()

		if mux != nil && !mux.Closed() {
			mux.SyncRules(remaining)
		}
		s.touch()
		return PortForwardStopResponse{
			OK:        true,
			SessionID: s.id,
			RuleID:    matched.ID,
			LocalPort: matched.LocalPort,
		}, nil
	}
	if ruleID != "" {
		return PortForwardStopResponse{}, fmt.Errorf("active port-forward rule %q not found", ruleID)
	}
	return PortForwardStopResponse{}, fmt.Errorf("active port-forward tunnel on local_port %d not found", req.LocalPort)
}

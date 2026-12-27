package mcpsrv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/mobilebridge"
	"syngnat.top/deskpeer/internal/protocol"
)

const (
	defaultOCRMaxBlocks     = 200
	maxOCRMaxBlocks         = 500
	defaultWaitForTimeoutMs = 10000
	minWaitForTimeoutMs     = 500
	maxWaitForTimeoutMs     = 60000
	defaultWaitForPollMs    = 500
	minWaitForPollMs        = 250
	maxWaitForPollMs        = 5000
	defaultWaitForStableMs  = 1200
	minWaitForStableMs      = 400
	maxWaitForStableMs      = 15000
)

func (b *LiveBackend) OCR(ctx context.Context, req OCRRequest) (OCRResponse, error) {
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindDesktop, false)
	if err != nil {
		return OCRResponse{}, err
	}
	if !s.isDesktopLike() {
		return OCRResponse{}, fmt.Errorf("deskpeer_ocr requires a 'desktop' or 'omni' session (current kind: %s)", s.kind)
	}
	if req.CropX < 0 || req.CropY < 0 || req.CropW < 0 || req.CropH < 0 || ((req.CropW > 0) != (req.CropH > 0)) {
		return OCRResponse{}, errors.New("crop_w and crop_h must both be positive (with crop_x, crop_y >= 0) when cropping")
	}
	maxBlocks := req.MaxBlocks
	if maxBlocks <= 0 {
		maxBlocks = defaultOCRMaxBlocks
	} else if maxBlocks > maxOCRMaxBlocks {
		maxBlocks = maxOCRMaxBlocks
	}

	resp, err := s.sendControlRPC(ctx, protocol.ControlMessage{
		Type:        protocol.ControlOCRRequest,
		RequestID:   "ocr-" + protocol.NewID()[:12],
		MonitorID:   req.MonitorID,
		CropX:       req.CropX,
		CropY:       req.CropY,
		CropW:       req.CropW,
		CropH:       req.CropH,
		OCRLanguage: strings.TrimSpace(req.Language),
		MaxNodes:    maxBlocks,
	}, 18*time.Second)
	if err != nil {
		return OCRResponse{}, err
	}
	s.syncNativeCoordinateSpace()
	blocks := resp.OCRBlocks
	if blocks == nil {
		blocks = []protocol.OCRTextBlock{}
	}
	lines := make([]string, 0, len(blocks))
	for _, blk := range blocks {
		if t := strings.TrimSpace(blk.Text); t != "" {
			lines = append(lines, t)
		}
	}
	return OCRResponse{
		SessionID: s.id,
		MonitorID: resp.MonitorID,
		Width:     resp.Width,
		Height:    resp.Height,
		Count:     len(blocks),
		FullText:  strings.Join(lines, "\n"),
		Blocks:    blocks,
	}, nil
}

func (b *LiveBackend) WaitFor(ctx context.Context, req WaitForRequest) (WaitForResponse, error) {
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	switch mode {
	case "ui_node", "ocr_text", "screen_change", "screen_stable":
	default:
		return WaitForResponse{}, fmt.Errorf("mode must be one of 'ui_node', 'ocr_text', 'screen_change', or 'screen_stable' (got %q)", req.Mode)
	}
	query := strings.TrimSpace(req.Query)
	if (mode == "ui_node" || mode == "ocr_text") && query == "" {
		return WaitForResponse{}, fmt.Errorf("query is required for wait_for mode %q", mode)
	}

	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindDesktop, false)
	if err != nil {
		return WaitForResponse{}, err
	}
	if !s.isDesktopLike() {
		return WaitForResponse{}, fmt.Errorf("deskpeer_wait_for requires a 'desktop' or 'omni' session (current kind: %s)", s.kind)
	}

	timeoutMs := req.TimeoutMs
	if timeoutMs <= 0 {
		timeoutMs = defaultWaitForTimeoutMs
	} else if timeoutMs < minWaitForTimeoutMs {
		timeoutMs = minWaitForTimeoutMs
	} else if timeoutMs > maxWaitForTimeoutMs {
		timeoutMs = maxWaitForTimeoutMs
	}
	pollMs := req.PollMs
	if pollMs <= 0 {
		pollMs = defaultWaitForPollMs
	} else if pollMs < minWaitForPollMs {
		pollMs = minWaitForPollMs
	} else if pollMs > maxWaitForPollMs {
		pollMs = maxWaitForPollMs
	}
	stableMs := req.StableMs
	if stableMs <= 0 {
		stableMs = defaultWaitForStableMs
	} else if stableMs < minWaitForStableMs {
		stableMs = minWaitForStableMs
	} else if stableMs > maxWaitForStableMs {
		stableMs = maxWaitForStableMs
	}

	started := time.Now()
	waitCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMs)*time.Millisecond)
	defer cancel()

	// Optional fresh baseline before polling screen_change or screen_stable.
	if (mode == "screen_change" && req.BaselineFirst) || mode == "screen_stable" {
		if _, bErr := b.Screenshot(waitCtx, ScreenshotRequest{
			SessionID: s.id,
			MonitorID: req.MonitorID,
			DiffOnly:  mode == "screen_stable",
		}); bErr != nil {
			return WaitForResponse{}, bErr
		}
	}

	queryLower := strings.ToLower(query)
	roleLower := strings.ToLower(strings.TrimSpace(req.Role))
	lastChangeAt := time.Now()
	polls := 0

	attachShot := func(res *WaitForResponse) {
		if !req.ReturnScreenshot {
			return
		}
		if shot, sErr := b.Screenshot(ctx, ScreenshotRequest{
			SessionID: s.id,
			MonitorID: req.MonitorID,
		}); sErr == nil {
			res.Screenshot = &shot
		}
	}

	makeTimeoutResp := func() WaitForResponse {
		return WaitForResponse{
			Matched:   false,
			TimedOut:  true,
			Mode:      mode,
			SessionID: s.id,
			ElapsedMs: time.Since(started).Milliseconds(),
			Polls:     polls,
			Message:   fmt.Sprintf("Timed out after %dms waiting for %s", timeoutMs, mode),
		}
	}
	handlePollErr := func(pErr error) (WaitForResponse, error, bool) {
		if pErr == nil {
			return WaitForResponse{}, nil, false
		}
		if ctx.Err() != nil {
			return WaitForResponse{}, ctx.Err(), true
		}
		if waitCtx.Err() != nil {
			return makeTimeoutResp(), nil, true
		}
		return WaitForResponse{}, pErr, true
	}

	for {
		polls++
		switch mode {
		case "ui_node":
			tree, tErr := b.UITree(waitCtx, UITreeRequest{
				SessionID:   s.id,
				WindowID:    req.WindowID,
				WindowQuery: req.WindowQuery,
			})
			if r, e, stop := handlePollErr(tErr); stop {
				return r, e
			}
			for i := range tree.Nodes {
				n := tree.Nodes[i]
				if roleLower != "" && !strings.Contains(strings.ToLower(n.Role), roleLower) {
					continue
				}
				hay := strings.ToLower(n.Name + " " + n.Value + " " + n.ID)
				if strings.Contains(hay, queryLower) {
					cp := n
					res := WaitForResponse{
						Matched:     true,
						Mode:        mode,
						SessionID:   s.id,
						ElapsedMs:   time.Since(started).Milliseconds(),
						Polls:       polls,
						MatchedNode: &cp,
						Message:     fmt.Sprintf("Matched UI node %q (%s) at (%d, %d)", n.Name, n.Role, n.CenterX, n.CenterY),
					}
					attachShot(&res)
					return res, nil
				}
			}

		case "ocr_text":
			ocrRes, oErr := b.OCR(waitCtx, OCRRequest{
				SessionID: s.id,
				MonitorID: req.MonitorID,
				CropX:     req.CropX,
				CropY:     req.CropY,
				CropW:     req.CropW,
				CropH:     req.CropH,
				Language:  req.Language,
			})
			if r, e, stop := handlePollErr(oErr); stop {
				return r, e
			}
			for i := range ocrRes.Blocks {
				blk := ocrRes.Blocks[i]
				if strings.Contains(strings.ToLower(blk.Text), queryLower) {
					cp := blk
					res := WaitForResponse{
						Matched:     true,
						Mode:        mode,
						SessionID:   s.id,
						ElapsedMs:   time.Since(started).Milliseconds(),
						Polls:       polls,
						MatchedText: &cp,
						Message:     fmt.Sprintf("Matched OCR text %q at (%d, %d)", blk.Text, blk.CenterX, blk.CenterY),
					}
					attachShot(&res)
					return res, nil
				}
			}
			if strings.Contains(strings.ToLower(ocrRes.FullText), queryLower) {
				res := WaitForResponse{
					Matched:   true,
					Mode:      mode,
					SessionID: s.id,
					ElapsedMs: time.Since(started).Milliseconds(),
					Polls:     polls,
					Message:   fmt.Sprintf("Matched OCR text %q across multiline content", query),
				}
				attachShot(&res)
				return res, nil
			}

		case "screen_change":
			shot, sErr := b.Screenshot(waitCtx, ScreenshotRequest{
				SessionID: s.id,
				MonitorID: req.MonitorID,
				DiffOnly:  true,
			})
			if r, e, stop := handlePollErr(sErr); stop {
				return r, e
			}
			changed := shot.Changed == nil || *shot.Changed
			if changed && shot.ChangeRatio >= req.MinChangeRatio {
				res := WaitForResponse{
					Matched:     true,
					Mode:        mode,
					SessionID:   s.id,
					ElapsedMs:   time.Since(started).Milliseconds(),
					Polls:       polls,
					ChangeRatio: shot.ChangeRatio,
					Message:     fmt.Sprintf("Screen changed (ratio=%.4f)", shot.ChangeRatio),
				}
				if req.ReturnScreenshot {
					if shot.Base64 != "" {
						cp := shot
						res.Screenshot = &cp
					} else {
						attachShot(&res)
					}
				}
				return res, nil
			}

		case "screen_stable":
			shot, sErr := b.Screenshot(waitCtx, ScreenshotRequest{
				SessionID: s.id,
				MonitorID: req.MonitorID,
				DiffOnly:  true,
			})
			if r, e, stop := handlePollErr(sErr); stop {
				return r, e
			}
			if shot.Changed != nil && !*shot.Changed {
				if time.Since(lastChangeAt) >= time.Duration(stableMs)*time.Millisecond {
					res := WaitForResponse{
						Matched:   true,
						Mode:      mode,
						SessionID: s.id,
						ElapsedMs: time.Since(started).Milliseconds(),
						Polls:     polls,
						Message:   fmt.Sprintf("Screen stayed stable for %dms", stableMs),
					}
					attachShot(&res)
					return res, nil
				}
			} else {
				lastChangeAt = time.Now()
			}
		}

		if err := sleepWithContext(waitCtx, time.Duration(pollMs)*time.Millisecond); err != nil {
			if ctx.Err() != nil {
				return WaitForResponse{}, ctx.Err()
			}
			return makeTimeoutResp(), nil
		}
	}
}

func (b *LiveBackend) MoveWindowToMonitor(ctx context.Context, req MoveWindowRequest) (MoveWindowResponse, error) {
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindDesktop, true)
	if err != nil {
		return MoveWindowResponse{}, err
	}
	if s.viewOnly {
		return MoveWindowResponse{}, errors.New("session is view-only; moving windows is disabled")
	}
	if !s.isDesktopLike() {
		return MoveWindowResponse{}, fmt.Errorf("deskpeer_move_window_to_monitor requires a 'desktop' or 'omni' session (current kind: %s)", s.kind)
	}
	if req.MonitorID <= 0 {
		return MoveWindowResponse{}, errors.New("monitor_id must be a positive integer")
	}
	winID := strings.TrimSpace(req.WindowID)
	query := firstNonEmpty(req.Query, req.WindowQuery)
	if winID == "" && query == "" {
		return MoveWindowResponse{}, errors.New("window_id or query is required")
	}

	resp, err := s.sendControlRPC(ctx, protocol.ControlMessage{
		Type:        protocol.ControlUIMoveWindow,
		RequestID:   "move-" + protocol.NewID()[:12],
		WindowID:    winID,
		WindowQuery: query,
		MonitorID:   req.MonitorID,
	}, defaultControlRPCTimeout)
	if err != nil {
		return MoveWindowResponse{}, err
	}
	if resp.Enabled != nil && !*resp.Enabled {
		msg := strings.TrimSpace(resp.Message)
		if msg == "" {
			msg = "failed to move remote window"
		}
		return MoveWindowResponse{}, errors.New(msg)
	}
	var moved *protocol.UIWindowInfo
	if len(resp.UIWindows) > 0 {
		cp := resp.UIWindows[0]
		moved = &cp
	}
	return MoveWindowResponse{
		OK:        true,
		SessionID: s.id,
		MonitorID: req.MonitorID,
		Window:    moved,
		Message:   strings.TrimSpace(resp.Message),
	}, nil
}

func (b *LiveBackend) UIAction(ctx context.Context, req UIActionRequest) (UIActionResponse, error) {
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindDesktop, true)
	if err != nil {
		return UIActionResponse{}, err
	}
	if s.viewOnly {
		return UIActionResponse{}, errors.New("session is view-only; UI actions are disabled")
	}
	if !s.isDesktopLike() {
		return UIActionResponse{}, fmt.Errorf("deskpeer_ui_action requires a 'desktop' or 'omni' session (current kind: %s)", s.kind)
	}
	nodeID := strings.TrimSpace(req.NodeID)
	if nodeID == "" {
		return UIActionResponse{}, errors.New("node_id is required (from deskpeer_ui_tree)")
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	switch action {
	case "invoke", "set_value", "toggle", "select", "focus":
	default:
		return UIActionResponse{}, fmt.Errorf("unsupported ui_action %q (must be invoke, set_value, toggle, select, or focus)", req.Action)
	}

	resp, err := s.sendControlRPC(ctx, protocol.ControlMessage{
		Type:        protocol.ControlUIActionRequest,
		RequestID:   "uiact-" + protocol.NewID()[:12],
		WindowID:    strings.TrimSpace(req.WindowID),
		WindowQuery: strings.TrimSpace(req.WindowQuery),
		NodeID:      nodeID,
		UIAction:    action,
		UIValue:     req.Value,
	}, 12*time.Second)
	if err != nil {
		return UIActionResponse{}, err
	}
	if resp.Enabled != nil && !*resp.Enabled {
		msg := strings.TrimSpace(resp.Message)
		if msg == "" {
			msg = "remote UI action failed"
		}
		return UIActionResponse{}, errors.New(msg)
	}
	return UIActionResponse{
		OK:        true,
		SessionID: s.id,
		Result:    resp.UIActionResult,
		Message:   strings.TrimSpace(resp.Message),
	}, nil
}

// --- Extended Filesystem Operations ---

func (b *LiveBackend) FilesStat(ctx context.Context, req FilesStatRequest) (map[string]any, error) {
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindFiles, false)
	if err != nil {
		return nil, err
	}
	path := strings.TrimSpace(req.Path)
	if path == "" {
		return nil, errors.New("path is required")
	}
	resp, err := s.sendFSAndWait(ctx, filetransfer.FSMessage{
		Type: filetransfer.FSMsgStat,
		Path: path,
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"ok":         true,
		"session_id": s.id,
		"path":       resp.Path,
		"entry":      resp.Entry,
		"sha256":     resp.SHA256,
	}, nil
}

func (b *LiveBackend) FilesSearch(ctx context.Context, req FilesSearchRequest) (map[string]any, error) {
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindFiles, false)
	if err != nil {
		return nil, err
	}
	path := strings.TrimSpace(req.Path)
	query := strings.TrimSpace(req.Query)
	if path == "" || query == "" {
		return nil, errors.New("path and query are required")
	}
	resp, err := s.sendFSAndWait(ctx, filetransfer.FSMessage{
		Type:       filetransfer.FSMsgSearch,
		Path:       path,
		Query:      query,
		MaxResults: req.MaxResults,
	})
	if err != nil {
		return nil, err
	}
	entries := resp.Entries
	if entries == nil {
		entries = []filetransfer.FSEntry{}
	}
	return map[string]any{
		"ok":         true,
		"session_id": s.id,
		"path":       resp.Path,
		"query":      query,
		"count":      len(entries),
		"entries":    entries,
	}, nil
}

func (b *LiveBackend) FilesMove(ctx context.Context, req FilesMoveRequest) (map[string]any, error) {
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindFiles, true)
	if err != nil {
		return nil, err
	}
	if s.viewOnly {
		return nil, errors.New("session is view-only; moving/renaming files is disabled")
	}
	path := strings.TrimSpace(req.Path)
	newPath := strings.TrimSpace(req.NewPath)
	newName := strings.TrimSpace(req.NewName)
	if path == "" || (newPath == "" && newName == "") {
		return nil, errors.New("path and either new_path or new_name are required")
	}
	resp, err := s.sendFSAndWait(ctx, filetransfer.FSMessage{
		Type:    filetransfer.FSMsgRename,
		Path:    path,
		NewPath: newPath,
		Name:    newName,
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"ok":         true,
		"session_id": s.id,
		"old_path":   path,
		"new_path":   resp.NewPath,
	}, nil
}

func (b *LiveBackend) FilesPatch(ctx context.Context, req FilesPatchRequest) (map[string]any, error) {
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindFiles, true)
	if err != nil {
		return nil, err
	}
	if s.viewOnly {
		return nil, errors.New("session is view-only; patching files is disabled")
	}
	path := strings.TrimSpace(req.Path)
	if path == "" || req.OldText == "" {
		return nil, errors.New("path and old_text are required")
	}
	resp, err := s.sendFSAndWait(ctx, filetransfer.FSMessage{
		Type:       filetransfer.FSMsgPatch,
		Path:       path,
		OldText:    req.OldText,
		NewText:    req.NewText,
		ReplaceAll: req.ReplaceAll,
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"ok":         true,
		"session_id": s.id,
		"path":       resp.Path,
		"matches":    resp.Matches,
		"sha256":     resp.SHA256,
		"entry":      resp.Entry,
	}, nil
}

func (b *LiveBackend) FilesDelete(ctx context.Context, req FilesDeleteRequest) (map[string]any, error) {
	if !req.Confirm {
		return nil, errors.New("deskpeer_files_delete requires explicit confirm=true to prevent accidental data loss")
	}
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindFiles, true)
	if err != nil {
		return nil, err
	}
	if s.viewOnly {
		return nil, errors.New("session is view-only; deleting files is disabled")
	}
	var targets []string
	if p := strings.TrimSpace(req.Path); p != "" {
		targets = append(targets, p)
	}
	for _, p := range req.Paths {
		if t := strings.TrimSpace(p); t != "" {
			targets = append(targets, t)
		}
	}
	if len(targets) == 0 {
		return nil, errors.New("path or paths is required")
	}
	useTrash := true
	if req.UseTrash != nil {
		useTrash = *req.UseTrash
	}
	_, err = s.sendFSAndWait(ctx, filetransfer.FSMessage{
		Type:     filetransfer.FSMsgDelete,
		Paths:    targets,
		Confirm:  true,
		UseTrash: useTrash,
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"ok":         true,
		"session_id": s.id,
		"deleted":    targets,
		"use_trash":  useTrash,
	}, nil
}

// --- Android ADB / UI-Automator Host Bridge ---

func (b *LiveBackend) MobileList(ctx context.Context, req MobileListRequest) (MobileListResponse, error) {
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindDesktop, false)
	if err != nil {
		return MobileListResponse{}, err
	}
	if !s.isDesktopLike() {
		return MobileListResponse{}, fmt.Errorf("deskpeer_mobile_list requires a 'desktop' or 'omni' session (current kind: %s)", s.kind)
	}
	resp, err := s.sendControlRPC(ctx, protocol.ControlMessage{
		Type:      protocol.ControlMobileListRequest,
		RequestID: "mlist-" + protocol.NewID()[:12],
	}, 10*time.Second)
	if err != nil {
		return MobileListResponse{}, err
	}
	devs := resp.MobileDevices
	if devs == nil {
		devs = []protocol.MobileDeviceInfo{}
	}
	return MobileListResponse{
		SessionID: s.id,
		Count:     len(devs),
		Devices:   devs,
	}, nil
}

func (b *LiveBackend) MobileScreenshot(ctx context.Context, req MobileScreenshotRequest) (ScreenshotResponse, error) {
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindDesktop, false)
	if err != nil {
		return ScreenshotResponse{}, err
	}
	if !s.isDesktopLike() {
		return ScreenshotResponse{}, fmt.Errorf("deskpeer_mobile_screenshot requires a 'desktop' or 'omni' session (current kind: %s)", s.kind)
	}
	payloadRaw, err := json.Marshal(mobilebridge.ActionRequest{
		Action:   "screenshot",
		MaxWidth: req.MaxWidth,
		Quality:  req.Quality,
	})
	if err != nil {
		return ScreenshotResponse{}, err
	}

	reqID := "mshot-" + protocol.NewID()[:12]
	waiter := make(chan screenshotOutcome, 1)
	s.mu.Lock()
	if s.shotWaiters == nil {
		s.shotWaiters = make(map[string]chan screenshotOutcome)
	}
	if s.shotReqMeta == nil {
		s.shotReqMeta = make(map[string]screenshotRequestMeta)
	}
	s.shotWaiters[reqID] = waiter
	s.shotReqMeta[reqID] = screenshotRequestMeta{isMobile: true}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.shotWaiters, reqID)
		delete(s.shotReqMeta, reqID)
		delete(s.shotAssemblies, reqID)
		s.mu.Unlock()
	}()

	err = s.sendControlMessage(ctx, protocol.ControlMessage{
		Type:          protocol.ControlMobileActionRequest,
		RequestID:     reqID,
		MobileSerial:  strings.TrimSpace(req.Serial),
		MobilePayload: string(payloadRaw),
	})
	if err != nil {
		return ScreenshotResponse{}, err
	}
	shotCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	select {
	case out := <-waiter:
		return out.resp, out.err
	case <-s.doneCh():
		return ScreenshotResponse{}, errors.New("remote session disconnected while capturing mobile screenshot")
	case <-shotCtx.Done():
		return ScreenshotResponse{}, errors.New("mobile screenshot timed out")
	}
}

func (b *LiveBackend) MobileUITree(ctx context.Context, req MobileUITreeRequest) (MobileUITreeResponse, error) {
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindDesktop, false)
	if err != nil {
		return MobileUITreeResponse{}, err
	}
	if !s.isDesktopLike() {
		return MobileUITreeResponse{}, fmt.Errorf("deskpeer_mobile_ui_tree requires a 'desktop' or 'omni' session (current kind: %s)", s.kind)
	}
	payloadRaw, err := json.Marshal(mobilebridge.ActionRequest{
		Action:   "ui_tree",
		MaxNodes: req.MaxNodes,
	})
	if err != nil {
		return MobileUITreeResponse{}, err
	}
	resp, err := s.sendControlRPC(ctx, protocol.ControlMessage{
		Type:          protocol.ControlMobileActionRequest,
		RequestID:     "mtree-" + protocol.NewID()[:12],
		MobileSerial:  strings.TrimSpace(req.Serial),
		MobilePayload: string(payloadRaw),
	}, 20*time.Second)
	if err != nil {
		return MobileUITreeResponse{}, err
	}
	if resp.Enabled != nil && !*resp.Enabled {
		msg := strings.TrimSpace(resp.Message)
		if msg == "" {
			msg = "remote mobile UI tree failed"
		}
		return MobileUITreeResponse{}, errors.New(msg)
	}
	var parsed mobilebridge.ActionResponse
	if strings.TrimSpace(resp.MobilePayload) != "" {
		if err := json.Unmarshal([]byte(resp.MobilePayload), &parsed); err != nil {
			return MobileUITreeResponse{}, fmt.Errorf("decode mobile UI tree: %w", err)
		}
	}
	nodes := parsed.Nodes
	if nodes == nil {
		nodes = []protocol.UITreeNode{}
	}
	serial := firstNonEmpty(parsed.Serial, resp.MobileSerial, req.Serial)
	return MobileUITreeResponse{
		SessionID: s.id,
		Serial:    serial,
		Count:     len(nodes),
		Nodes:     nodes,
	}, nil
}

func (b *LiveBackend) MobileAction(ctx context.Context, req MobileActionRequest) (MobileActionResponse, error) {
	s, err := b.resolveOrReuseSession(ctx, req.SessionID, req.DeviceID, req.DeviceName, protocol.SessionKindDesktop, true)
	if err != nil {
		return MobileActionResponse{}, err
	}
	if s.viewOnly {
		return MobileActionResponse{}, errors.New("session is view-only; mobile control actions are disabled")
	}
	if !s.isDesktopLike() {
		return MobileActionResponse{}, fmt.Errorf("deskpeer_mobile_action requires a 'desktop' or 'omni' session (current kind: %s)", s.kind)
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	switch action {
	case "tap", "swipe", "type", "key", "launch_app", "shell":
	default:
		return MobileActionResponse{}, fmt.Errorf("unsupported mobile action %q (must be tap, swipe, type, key, launch_app, or shell)", req.Action)
	}
	payloadRaw, err := json.Marshal(mobilebridge.ActionRequest{
		Action:     action,
		X:          req.X,
		Y:          req.Y,
		EndX:       req.EndX,
		EndY:       req.EndY,
		DurationMs: req.DurationMs,
		Text:       req.Text,
		Key:        req.Key,
		Package:    req.Package,
		Command:    req.Command,
	})
	if err != nil {
		return MobileActionResponse{}, err
	}
	resp, err := s.sendControlRPC(ctx, protocol.ControlMessage{
		Type:          protocol.ControlMobileActionRequest,
		RequestID:     "mact-" + protocol.NewID()[:12],
		MobileSerial:  strings.TrimSpace(req.Serial),
		MobilePayload: string(payloadRaw),
	}, 20*time.Second)
	if err != nil {
		return MobileActionResponse{}, err
	}
	if resp.Enabled != nil && !*resp.Enabled {
		msg := strings.TrimSpace(resp.Message)
		if msg == "" {
			msg = "remote mobile action failed"
		}
		return MobileActionResponse{}, errors.New(msg)
	}
	var parsed mobilebridge.ActionResponse
	if strings.TrimSpace(resp.MobilePayload) != "" {
		_ = json.Unmarshal([]byte(resp.MobilePayload), &parsed)
	}
	return MobileActionResponse{
		OK:        true,
		SessionID: s.id,
		Serial:    firstNonEmpty(parsed.Serial, resp.MobileSerial, req.Serial),
		Action:    action,
		Output:    parsed.Output,
		Message:   firstNonEmpty(parsed.Message, resp.Message),
	}, nil
}

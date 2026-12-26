package mcpsrv

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

const maxAfterScreenshotMs = 5000

var mutatingTools = map[string]bool{
	"deskpeer_wake_device":        true,
	"deskpeer_focus_window":       true,
	"deskpeer_mouse_move":         true,
	"deskpeer_mouse_click":        true,
	"deskpeer_mouse_drag":         true,
	"deskpeer_mouse_scroll":       true,
	"deskpeer_keyboard_type":      true,
	"deskpeer_keyboard_press":     true,
	"deskpeer_batch_actions":      true,
	"deskpeer_system_action":      true,
	"deskpeer_clipboard_set":      true,
	"deskpeer_shell_exec":         true,
	"deskpeer_files_mkdir":        true,
	"deskpeer_files_upload":       true,
	"deskpeer_agent_run":          true,
	"deskpeer_port_forward_start": true,
	"deskpeer_port_forward_stop":  true,
}

func clampAfterScreenshotMs(ms int) int {
	if ms <= 0 {
		return 0
	}
	if ms > maxAfterScreenshotMs {
		return maxAfterScreenshotMs
	}
	return ms
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func buildScreenshotMetadata(res ScreenshotResponse, extra map[string]any) map[string]any {
	coordDesc := "Pass pixel (px, py) within [0..width, 0..height] OR normalized (x, y) within [0.0..1.0]."
	meta := map[string]any{
		"width":             res.Width,
		"height":            res.Height,
		"bytes":             res.Bytes,
		"monitor_id":        res.MonitorID,
		"monitors":          res.Monitors,
		"coordinate_system": coordDesc,
	}
	if res.SessionID != "" {
		meta["session_id"] = res.SessionID
	}
	if res.DrawCursor {
		meta["draw_cursor"] = true
	}
	if res.CropW > 0 && res.CropH > 0 {
		note := fmt.Sprintf(
			"Cropped 1:1 region at offset (%d, %d); full-screen pixel is (%d + local_px, %d + local_py).",
			res.CropX, res.CropY, res.CropX, res.CropY,
		)
		meta["crop"] = map[string]any{
			"x": res.CropX,
			"y": res.CropY,
			"w": res.CropW,
			"h": res.CropH,
		}
		meta["crop_offset_note"] = note
		meta["coordinate_system"] = note + " Pass full-screen (px, py) or normalized (x, y) in [0.0..1.0] to mouse tools."
	}
	for k, v := range extra {
		meta[k] = v
	}
	return meta
}

func formatScreenshotToolResult(res ScreenshotResponse, extra map[string]any) ToolResult {
	metaJSON, _ := json.MarshalIndent(buildScreenshotMetadata(res, extra), "", "  ")
	mime := res.MimeType
	if mime == "" {
		mime = "image/jpeg"
	}
	return ToolResult{
		Content: []ToolContent{
			{
				Type:     "image",
				Data:     res.Base64,
				MimeType: mime,
			},
			{
				Type: "text",
				Text: string(metaJSON),
			},
		},
	}
}

func (s *Server) resolveSessionArg(ctx context.Context, sessionID, deviceID, deviceName, requiredKind string, needWrite bool) (string, error) {
	sid := strings.TrimSpace(sessionID)
	if sid != "" {
		return sid, nil
	}
	if strings.TrimSpace(deviceID) == "" && strings.TrimSpace(deviceName) == "" {
		return "", nil
	}
	pb, ok := s.backend.(PowerBackend)
	if !ok {
		return "", fmt.Errorf("session_id is required")
	}
	return pb.ResolveSessionID(ctx, sid, deviceID, deviceName, requiredKind, needWrite)
}

func (s *Server) maybePostActionScreenshot(ctx context.Context, sessionID, deviceID, deviceName string, afterMs int) ToolResult {
	delay := clampAfterScreenshotMs(afterMs)
	if delay == 0 {
		res := map[string]any{"ok": true}
		if sessionID != "" {
			res["session_id"] = sessionID
		}
		return toolJSON(res)
	}
	if err := sleepWithContext(ctx, time.Duration(delay)*time.Millisecond); err != nil {
		return toolError("input succeeded, but post-action wait was cancelled: " + err.Error())
	}
	shot, err := s.backend.Screenshot(ctx, ScreenshotRequest{
		SessionID:  sessionID,
		DeviceID:   deviceID,
		DeviceName: deviceName,
	})
	if err != nil {
		return toolError("input succeeded, but post-action screenshot failed: " + err.Error())
	}
	return formatScreenshotToolResult(shot, map[string]any{
		"ok":                  true,
		"after_screenshot_ms": delay,
	})
}

func (s *Server) callTool(ctx context.Context, name string, rawArgs json.RawMessage) ToolResult {
	if s.backend == nil {
		return toolError("DeskPeer MCP backend is not initialized.")
	}
	if s.cfg.ReadOnly && mutatingTools[name] {
		return toolError(fmt.Sprintf("Tool %q is blocked because DeskPeer MCP server is running in --readonly mode.", name))
	}
	unmarshal := func(dst any) error {
		if len(rawArgs) == 0 || strings.TrimSpace(string(rawArgs)) == "" || string(rawArgs) == "null" {
			return nil
		}
		return json.Unmarshal(rawArgs, dst)
	}
	requirePower := func() (PowerBackend, bool) {
		pb, ok := s.backend.(PowerBackend)
		return pb, ok
	}

	switch name {
	case "deskpeer_list_devices":
		var args struct {
			OnlineOnly bool   `json:"online_only"`
			Query      string `json:"query"`
		}
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		devs, err := s.backend.ListDevices(ctx, args.OnlineOnly, args.Query)
		if err != nil {
			return toolError(err.Error())
		}
		return toolJSON(map[string]any{"count": len(devs), "devices": devs})

	case "deskpeer_wake_device":
		var args struct {
			DeviceID   string `json:"device_id"`
			MACAddress string `json:"mac_address"`
		}
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		res, err := s.backend.WakeDevice(ctx, args.DeviceID, args.MACAddress)
		if err != nil {
			return toolError(err.Error())
		}
		return toolJSON(res)

	case "deskpeer_list_sessions":
		sessions := s.backend.ListSessions()
		return toolJSON(map[string]any{"count": len(sessions), "sessions": sessions})

	case "deskpeer_connect":
		var args ConnectRequest
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		if s.cfg.ReadOnly {
			args.ViewOnly = true
			args.PrivacyCurtain = false
			args.VirtualDisplay = false
		}
		res, err := s.backend.Connect(ctx, args)
		if err != nil {
			return toolError(err.Error())
		}
		return toolJSON(res)

	case "deskpeer_disconnect":
		var args struct {
			SessionID string `json:"session_id"`
		}
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		if err := s.backend.Disconnect(args.SessionID); err != nil {
			return toolError(err.Error())
		}
		return toolJSON(map[string]any{"ok": true, "session_id": args.SessionID})

	case "deskpeer_list_windows":
		pb, ok := requirePower()
		if !ok {
			return toolError("deskpeer_list_windows is not supported by this backend")
		}
		var args ListWindowsRequest
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		res, err := pb.ListWindows(ctx, args)
		if err != nil {
			return toolError(err.Error())
		}
		return toolJSON(res)

	case "deskpeer_focus_window":
		pb, ok := requirePower()
		if !ok {
			return toolError("deskpeer_focus_window is not supported by this backend")
		}
		var args FocusWindowRequest
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		res, err := pb.FocusWindow(ctx, args)
		if err != nil {
			return toolError(err.Error())
		}
		return toolJSON(res)

	case "deskpeer_ui_tree":
		pb, ok := requirePower()
		if !ok {
			return toolError("deskpeer_ui_tree is not supported by this backend")
		}
		var args UITreeRequest
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		res, err := pb.UITree(ctx, args)
		if err != nil {
			return toolError(err.Error())
		}
		return toolJSON(res)

	case "deskpeer_screenshot":
		var args ScreenshotRequest
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		sid, err := s.resolveSessionArg(ctx, args.SessionID, args.DeviceID, args.DeviceName, protocol.SessionKindDesktop, false)
		if err != nil {
			return toolError(err.Error())
		}
		args.SessionID = sid
		res, err := s.backend.Screenshot(ctx, args)
		if err != nil {
			return toolError(err.Error())
		}
		return formatScreenshotToolResult(res, nil)

	case "deskpeer_select_monitor":
		var args struct {
			SessionID  string `json:"session_id"`
			DeviceID   string `json:"device_id"`
			DeviceName string `json:"device_name"`
			MonitorID  int    `json:"monitor_id"`
		}
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		sid, err := s.resolveSessionArg(ctx, args.SessionID, args.DeviceID, args.DeviceName, protocol.SessionKindDesktop, false)
		if err != nil {
			return toolError(err.Error())
		}
		res, err := s.backend.SelectMonitor(ctx, sid, args.MonitorID)
		if err != nil {
			return toolError(err.Error())
		}
		return toolJSON(res)

	case "deskpeer_mouse_move":
		var args MousePointRequest
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		sid, err := s.resolveSessionArg(ctx, args.SessionID, args.DeviceID, args.DeviceName, protocol.SessionKindDesktop, true)
		if err != nil {
			return toolError(err.Error())
		}
		args.SessionID = sid
		if err := s.backend.MouseMove(ctx, args); err != nil {
			return toolError(err.Error())
		}
		return toolJSON(map[string]any{"ok": true})

	case "deskpeer_mouse_click":
		var args MouseClickRequest
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		sid, err := s.resolveSessionArg(ctx, args.SessionID, args.DeviceID, args.DeviceName, protocol.SessionKindDesktop, true)
		if err != nil {
			return toolError(err.Error())
		}
		args.SessionID = sid
		if err := s.backend.MouseClick(ctx, args); err != nil {
			return toolError(err.Error())
		}
		return s.maybePostActionScreenshot(ctx, args.SessionID, args.DeviceID, args.DeviceName, args.AfterScreenshotMs)

	case "deskpeer_mouse_drag":
		var args MouseDragRequest
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		sid, err := s.resolveSessionArg(ctx, args.SessionID, args.DeviceID, args.DeviceName, protocol.SessionKindDesktop, true)
		if err != nil {
			return toolError(err.Error())
		}
		args.SessionID = sid
		if err := s.backend.MouseDrag(ctx, args); err != nil {
			return toolError(err.Error())
		}
		return toolJSON(map[string]any{"ok": true})

	case "deskpeer_mouse_scroll":
		var args MouseScrollRequest
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		sid, err := s.resolveSessionArg(ctx, args.SessionID, args.DeviceID, args.DeviceName, protocol.SessionKindDesktop, true)
		if err != nil {
			return toolError(err.Error())
		}
		args.SessionID = sid
		if err := s.backend.MouseScroll(ctx, args); err != nil {
			return toolError(err.Error())
		}
		return toolJSON(map[string]any{"ok": true})

	case "deskpeer_keyboard_type":
		var args KeyboardTypeRequest
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		sid, err := s.resolveSessionArg(ctx, args.SessionID, args.DeviceID, args.DeviceName, protocol.SessionKindDesktop, true)
		if err != nil {
			return toolError(err.Error())
		}
		args.SessionID = sid
		if err := s.backend.KeyboardType(ctx, args); err != nil {
			return toolError(err.Error())
		}
		return s.maybePostActionScreenshot(ctx, args.SessionID, args.DeviceID, args.DeviceName, args.AfterScreenshotMs)

	case "deskpeer_keyboard_press":
		var args KeyboardPressRequest
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		sid, err := s.resolveSessionArg(ctx, args.SessionID, args.DeviceID, args.DeviceName, protocol.SessionKindDesktop, true)
		if err != nil {
			return toolError(err.Error())
		}
		args.SessionID = sid
		if err := s.backend.KeyboardPress(ctx, args); err != nil {
			return toolError(err.Error())
		}
		return s.maybePostActionScreenshot(ctx, args.SessionID, args.DeviceID, args.DeviceName, args.AfterScreenshotMs)

	case "deskpeer_batch_actions":
		pb, ok := requirePower()
		if !ok {
			return toolError("deskpeer_batch_actions is not supported by this backend")
		}
		var args BatchActionsRequest
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		res, err := pb.BatchActions(ctx, args)
		if err != nil && len(res.Steps) == 0 {
			return toolError(err.Error())
		}
		return formatBatchToolResult(res, err)

	case "deskpeer_system_action":
		var args struct {
			SessionID  string `json:"session_id"`
			DeviceID   string `json:"device_id"`
			DeviceName string `json:"device_name"`
			Action     string `json:"action"`
		}
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		sid, err := s.resolveSessionArg(ctx, args.SessionID, args.DeviceID, args.DeviceName, protocol.SessionKindDesktop, true)
		if err != nil {
			return toolError(err.Error())
		}
		if err := s.backend.SystemAction(ctx, sid, args.Action); err != nil {
			return toolError(err.Error())
		}
		return toolJSON(map[string]any{"ok": true, "action": args.Action})

	case "deskpeer_clipboard_get":
		var args struct {
			SessionID  string `json:"session_id"`
			DeviceID   string `json:"device_id"`
			DeviceName string `json:"device_name"`
		}
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		sid, err := s.resolveSessionArg(ctx, args.SessionID, args.DeviceID, args.DeviceName, protocol.SessionKindDesktop, false)
		if err != nil {
			return toolError(err.Error())
		}
		res, err := s.backend.ClipboardGet(ctx, sid)
		if err != nil {
			return toolError(err.Error())
		}
		return toolJSON(res)

	case "deskpeer_clipboard_set":
		var args struct {
			SessionID  string `json:"session_id"`
			DeviceID   string `json:"device_id"`
			DeviceName string `json:"device_name"`
			Text       string `json:"text"`
		}
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		sid, err := s.resolveSessionArg(ctx, args.SessionID, args.DeviceID, args.DeviceName, protocol.SessionKindDesktop, true)
		if err != nil {
			return toolError(err.Error())
		}
		if err := s.backend.ClipboardSet(ctx, sid, args.Text); err != nil {
			return toolError(err.Error())
		}
		return toolJSON(map[string]any{"ok": true})

	case "deskpeer_shell_exec":
		var args ShellExecRequest
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		sid, err := s.resolveSessionArg(ctx, args.SessionID, args.DeviceID, args.DeviceName, protocol.SessionKindShell, true)
		if err != nil {
			return toolError(err.Error())
		}
		args.SessionID = sid
		res, err := s.backend.ShellExec(ctx, args)
		if err != nil {
			return toolError(err.Error())
		}
		return toolJSON(res)

	case "deskpeer_files_list":
		var args struct {
			SessionID  string `json:"session_id"`
			DeviceID   string `json:"device_id"`
			DeviceName string `json:"device_name"`
			Path       string `json:"path"`
		}
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		sid, err := s.resolveSessionArg(ctx, args.SessionID, args.DeviceID, args.DeviceName, protocol.SessionKindFiles, false)
		if err != nil {
			return toolError(err.Error())
		}
		res, err := s.backend.FilesList(ctx, sid, args.Path)
		if err != nil {
			return toolError(err.Error())
		}
		return toolJSON(res)

	case "deskpeer_files_mkdir":
		var args struct {
			SessionID  string `json:"session_id"`
			DeviceID   string `json:"device_id"`
			DeviceName string `json:"device_name"`
			Path       string `json:"path"`
		}
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		sid, err := s.resolveSessionArg(ctx, args.SessionID, args.DeviceID, args.DeviceName, protocol.SessionKindFiles, true)
		if err != nil {
			return toolError(err.Error())
		}
		if err := s.backend.FilesMkdir(ctx, sid, args.Path); err != nil {
			return toolError(err.Error())
		}
		return toolJSON(map[string]any{"ok": true, "path": args.Path})

	case "deskpeer_files_download":
		var args FilesDownloadRequest
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		sid, err := s.resolveSessionArg(ctx, args.SessionID, args.DeviceID, args.DeviceName, protocol.SessionKindFiles, false)
		if err != nil {
			return toolError(err.Error())
		}
		args.SessionID = sid
		res, err := s.backend.FilesDownload(ctx, args)
		if err != nil {
			return toolError(err.Error())
		}
		return toolJSON(res)

	case "deskpeer_files_upload":
		var args FilesUploadRequest
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		sid, err := s.resolveSessionArg(ctx, args.SessionID, args.DeviceID, args.DeviceName, protocol.SessionKindFiles, true)
		if err != nil {
			return toolError(err.Error())
		}
		args.SessionID = sid
		res, err := s.backend.FilesUpload(ctx, args)
		if err != nil {
			return toolError(err.Error())
		}
		return toolJSON(res)

	case "deskpeer_agent_list":
		var args struct {
			SessionID  string `json:"session_id"`
			DeviceID   string `json:"device_id"`
			DeviceName string `json:"device_name"`
		}
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		sid, err := s.resolveSessionArg(ctx, args.SessionID, args.DeviceID, args.DeviceName, protocol.SessionKindAgent, false)
		if err != nil {
			return toolError(err.Error())
		}
		res, err := s.backend.AgentList(ctx, sid)
		if err != nil {
			return toolError(err.Error())
		}
		return toolJSON(res)

	case "deskpeer_agent_run":
		var args AgentRunRequest
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		sid, err := s.resolveSessionArg(ctx, args.SessionID, args.DeviceID, args.DeviceName, protocol.SessionKindAgent, true)
		if err != nil {
			return toolError(err.Error())
		}
		args.SessionID = sid
		res, err := s.backend.AgentRun(ctx, args)
		if err != nil {
			return toolError(err.Error())
		}
		return toolJSON(res)

	case "deskpeer_port_forward_start":
		pb, ok := requirePower()
		if !ok {
			return toolError("deskpeer_port_forward_start is not supported by this backend")
		}
		var args PortForwardStartRequest
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		res, err := pb.PortForwardStart(ctx, args)
		if err != nil {
			return toolError(err.Error())
		}
		return toolJSON(res)

	case "deskpeer_port_forward_list":
		pb, ok := requirePower()
		if !ok {
			return toolError("deskpeer_port_forward_list is not supported by this backend")
		}
		var args PortForwardListRequest
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		tunnels, err := pb.PortForwardList(ctx, args)
		if err != nil {
			return toolError(err.Error())
		}
		if tunnels == nil {
			tunnels = []PortForwardRuleInfo{}
		}
		return toolJSON(map[string]any{"count": len(tunnels), "tunnels": tunnels})

	case "deskpeer_port_forward_stop":
		pb, ok := requirePower()
		if !ok {
			return toolError("deskpeer_port_forward_stop is not supported by this backend")
		}
		var args PortForwardStopRequest
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		res, err := pb.PortForwardStop(ctx, args)
		if err != nil {
			return toolError(err.Error())
		}
		return toolJSON(res)

	default:
		return toolError(fmt.Sprintf("Unknown tool: %s", name))
	}
}

func formatBatchToolResult(res BatchActionsResponse, execErr error) ToolResult {
	var contents []ToolContent
	var shotMetas []map[string]any
	for _, shot := range res.Screenshots {
		mime := shot.MimeType
		if mime == "" {
			mime = "image/jpeg"
		}
		contents = append(contents, ToolContent{
			Type:     "image",
			Data:     shot.Base64,
			MimeType: mime,
		})
		shotMetas = append(shotMetas, buildScreenshotMetadata(shot, nil))
	}

	summary := map[string]any{
		"ok":              res.OK && execErr == nil,
		"session_id":      res.SessionID,
		"completed_steps": res.CompletedSteps,
		"total_steps":     res.TotalSteps,
		"steps":           res.Steps,
	}
	if res.FailedIndex != nil {
		summary["failed_index"] = *res.FailedIndex
	}
	if res.Error != "" {
		summary["error"] = res.Error
	} else if execErr != nil {
		summary["error"] = execErr.Error()
	}
	if len(shotMetas) > 0 {
		summary["screenshots"] = shotMetas
	}
	raw, _ := json.MarshalIndent(summary, "", "  ")
	contents = append(contents, ToolContent{
		Type: "text",
		Text: string(raw),
	})
	return ToolResult{
		Content: contents,
		IsError: !res.OK || execErr != nil,
	}
}

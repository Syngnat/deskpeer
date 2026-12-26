package mcpsrv

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

var mutatingTools = map[string]bool{
	"deskpeer_wake_device":    true,
	"deskpeer_mouse_move":     true,
	"deskpeer_mouse_click":    true,
	"deskpeer_mouse_drag":     true,
	"deskpeer_mouse_scroll":   true,
	"deskpeer_keyboard_type":  true,
	"deskpeer_keyboard_press": true,
	"deskpeer_system_action":  true,
	"deskpeer_clipboard_set":  true,
	"deskpeer_shell_exec":     true,
	"deskpeer_files_mkdir":    true,
	"deskpeer_files_upload":   true,
	"deskpeer_agent_run":      true,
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

	case "deskpeer_screenshot":
		var args ScreenshotRequest
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		res, err := s.backend.Screenshot(ctx, args)
		if err != nil {
			return toolError(err.Error())
		}
		metaJSON, _ := json.MarshalIndent(map[string]any{
			"width":             res.Width,
			"height":            res.Height,
			"bytes":             res.Bytes,
			"monitor_id":        res.MonitorID,
			"monitors":          res.Monitors,
			"coordinate_system": "Pass pixel (px, py) within [0..width, 0..height] OR normalized (x, y) within [0.0..1.0].",
		}, "", "  ")
		return ToolResult{
			Content: []ToolContent{
				{
					Type:     "image",
					Data:     res.Base64,
					MimeType: res.MimeType,
				},
				{
					Type: "text",
					Text: string(metaJSON),
				},
			},
		}

	case "deskpeer_select_monitor":
		var args struct {
			SessionID string `json:"session_id"`
			MonitorID int    `json:"monitor_id"`
		}
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		res, err := s.backend.SelectMonitor(ctx, args.SessionID, args.MonitorID)
		if err != nil {
			return toolError(err.Error())
		}
		return toolJSON(res)

	case "deskpeer_mouse_move":
		var args MousePointRequest
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		if err := s.backend.MouseMove(ctx, args); err != nil {
			return toolError(err.Error())
		}
		return toolJSON(map[string]any{"ok": true})

	case "deskpeer_mouse_click":
		var args MouseClickRequest
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		if err := s.backend.MouseClick(ctx, args); err != nil {
			return toolError(err.Error())
		}
		return toolJSON(map[string]any{"ok": true})

	case "deskpeer_mouse_drag":
		var args MouseDragRequest
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		if err := s.backend.MouseDrag(ctx, args); err != nil {
			return toolError(err.Error())
		}
		return toolJSON(map[string]any{"ok": true})

	case "deskpeer_mouse_scroll":
		var args MouseScrollRequest
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		if err := s.backend.MouseScroll(ctx, args); err != nil {
			return toolError(err.Error())
		}
		return toolJSON(map[string]any{"ok": true})

	case "deskpeer_keyboard_type":
		var args KeyboardTypeRequest
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		if err := s.backend.KeyboardType(ctx, args); err != nil {
			return toolError(err.Error())
		}
		return toolJSON(map[string]any{"ok": true})

	case "deskpeer_keyboard_press":
		var args KeyboardPressRequest
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		if err := s.backend.KeyboardPress(ctx, args); err != nil {
			return toolError(err.Error())
		}
		return toolJSON(map[string]any{"ok": true})

	case "deskpeer_system_action":
		var args struct {
			SessionID string `json:"session_id"`
			Action    string `json:"action"`
		}
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		if err := s.backend.SystemAction(ctx, args.SessionID, args.Action); err != nil {
			return toolError(err.Error())
		}
		return toolJSON(map[string]any{"ok": true, "action": args.Action})

	case "deskpeer_clipboard_get":
		var args struct {
			SessionID string `json:"session_id"`
		}
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		res, err := s.backend.ClipboardGet(ctx, args.SessionID)
		if err != nil {
			return toolError(err.Error())
		}
		return toolJSON(res)

	case "deskpeer_clipboard_set":
		var args struct {
			SessionID string `json:"session_id"`
			Text      string `json:"text"`
		}
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		if err := s.backend.ClipboardSet(ctx, args.SessionID, args.Text); err != nil {
			return toolError(err.Error())
		}
		return toolJSON(map[string]any{"ok": true})

	case "deskpeer_shell_exec":
		var args ShellExecRequest
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		res, err := s.backend.ShellExec(ctx, args)
		if err != nil {
			return toolError(err.Error())
		}
		return toolJSON(res)

	case "deskpeer_files_list":
		var args struct {
			SessionID string `json:"session_id"`
			Path      string `json:"path"`
		}
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		res, err := s.backend.FilesList(ctx, args.SessionID, args.Path)
		if err != nil {
			return toolError(err.Error())
		}
		return toolJSON(res)

	case "deskpeer_files_mkdir":
		var args struct {
			SessionID string `json:"session_id"`
			Path      string `json:"path"`
		}
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		if err := s.backend.FilesMkdir(ctx, args.SessionID, args.Path); err != nil {
			return toolError(err.Error())
		}
		return toolJSON(map[string]any{"ok": true, "path": args.Path})

	case "deskpeer_files_download":
		var args FilesDownloadRequest
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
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
		res, err := s.backend.FilesUpload(ctx, args)
		if err != nil {
			return toolError(err.Error())
		}
		return toolJSON(res)

	case "deskpeer_agent_list":
		var args struct {
			SessionID string `json:"session_id"`
		}
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		res, err := s.backend.AgentList(ctx, args.SessionID)
		if err != nil {
			return toolError(err.Error())
		}
		return toolJSON(res)

	case "deskpeer_agent_run":
		var args AgentRunRequest
		if err := unmarshal(&args); err != nil {
			return toolError("invalid arguments: " + err.Error())
		}
		res, err := s.backend.AgentRun(ctx, args)
		if err != nil {
			return toolError(err.Error())
		}
		return toolJSON(res)

	default:
		return toolError(fmt.Sprintf("Unknown tool: %s", name))
	}
}

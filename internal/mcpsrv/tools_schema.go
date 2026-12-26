package mcpsrv

func (s *Server) toolDefinitions() []ToolDefinition {
	obj := func(props map[string]any, required ...string) map[string]any {
		schema := map[string]any{
			"type":       "object",
			"properties": props,
		}
		if len(required) > 0 {
			schema["required"] = required
		}
		return schema
	}
	str := func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
	num := func(desc string) map[string]any { return map[string]any{"type": "number", "description": desc} }
	integer := func(desc string) map[string]any { return map[string]any{"type": "integer", "description": desc} }
	boolean := func(desc string) map[string]any { return map[string]any{"type": "boolean", "description": desc} }
	strArr := func(desc string) map[string]any {
		return map[string]any{
			"type":        "array",
			"items":       map[string]any{"type": "string"},
			"description": desc,
		}
	}

	return []ToolDefinition{
		{
			Name:        "deskpeer_list_devices",
			Description: "List DeskPeer devices on your account (owned and external grants) with IDs, OS platform, online state, and group.",
			InputSchema: obj(map[string]any{
				"online_only": boolean("When true, return only currently online devices."),
				"query":       str("Optional case-insensitive filter matching device name, ID, platform, or group."),
			}),
		},
		{
			Name:        "deskpeer_wake_device",
			Description: "Send a cross-network Wake-on-LAN magic packet via online LAN peer relays to wake an offline PC.",
			InputSchema: obj(map[string]any{
				"device_id":   str("Target device ID (from deskpeer_list_devices)."),
				"mac_address": str("Optional MAC address override if not stored on the device."),
			}, "device_id"),
		},
		{
			Name:        "deskpeer_list_sessions",
			Description: "List active end-to-end encrypted DeskPeer sessions currently managed by this MCP server.",
			InputSchema: obj(map[string]any{}),
		},
		{
			Name:        "deskpeer_connect",
			Description: "Open an end-to-end encrypted WebRTC remote session to a target DeskPeer device. Choose kind='desktop' for GUI screenshots/mouse/keyboard/clipboard/files, 'shell' for remote terminal commands, 'files' for file browsing/transfers, or 'agent' for delegating tasks to remote AI Agents.",
			InputSchema: obj(map[string]any{
				"device_id":   str("Target device ID or device code (optional if device_name is given)."),
				"device_name": str("Target device name (exact or unique substring match if device_id is omitted)."),
				"kind":        str("Session mode: 'desktop' (default), 'shell', 'files', or 'agent'."),
				"pin":         str("Optional 6-digit unattended PIN (encrypted E2EE via target X25519 key)."),
				"force_relay": boolean("When true, connect over TURN relay instead of direct P2P."),
				"view_only":   boolean("When true (desktop mode), request screen-only inspection without mouse/keyboard control."),
				"initial_cwd": str("Optional initial working directory for shell, files, or agent mode."),
				"timeout_sec": integer("Handshake timeout in seconds (default 35, max 120)."),
			}),
		},
		{
			Name:        "deskpeer_disconnect",
			Description: "Close an active DeskPeer MCP session and release remote host resources.",
			InputSchema: obj(map[string]any{
				"session_id": str("Session ID returned by deskpeer_connect."),
			}, "session_id"),
		},
		{
			Name:        "deskpeer_screenshot",
			Description: "Capture an on-demand JPEG screenshot of the remote desktop over the encrypted Control channel. Returns both an image content block and exact width/height/monitor metadata so subsequent mouse clicks can use (px, py) pixels or normalized (x, y) coordinates.",
			InputSchema: obj(map[string]any{
				"session_id": str("Active 'desktop' session ID."),
				"monitor_id": integer("Optional monitor ID (0 = active monitor)."),
				"max_width":  integer("Max JPEG width in pixels (320-1920, default 1280)."),
				"quality":    integer("JPEG quality (35-95, default 80)."),
			}, "session_id"),
		},
		{
			Name:        "deskpeer_select_monitor",
			Description: "Switch the active monitor on a remote multi-monitor desktop session.",
			InputSchema: obj(map[string]any{
				"session_id": str("Active 'desktop' session ID."),
				"monitor_id": integer("Target monitor ID from deskpeer_screenshot or deskpeer_connect."),
			}, "session_id", "monitor_id"),
		},
		{
			Name:        "deskpeer_mouse_move",
			Description: "Move the remote mouse cursor using either screenshot pixel coordinates (px, py) or normalized (x, y) in [0, 1].",
			InputSchema: obj(map[string]any{
				"session_id": str("Active 'desktop' session ID."),
				"x":          num("Normalized X coordinate in [0.0, 1.0]."),
				"y":          num("Normalized Y coordinate in [0.0, 1.0]."),
				"px":         num("Pixel X coordinate relative to the latest deskpeer_screenshot width."),
				"py":         num("Pixel Y coordinate relative to the latest deskpeer_screenshot height."),
			}, "session_id"),
		},
		{
			Name:        "deskpeer_mouse_click",
			Description: "Click (or double-click) the remote mouse at pixel coordinates (px, py) or normalized (x, y) in [0, 1].",
			InputSchema: obj(map[string]any{
				"session_id": str("Active 'desktop' session ID."),
				"x":          num("Normalized X coordinate in [0.0, 1.0]."),
				"y":          num("Normalized Y coordinate in [0.0, 1.0]."),
				"px":         num("Pixel X coordinate relative to the latest deskpeer_screenshot width."),
				"py":         num("Pixel Y coordinate relative to the latest deskpeer_screenshot height."),
				"button":     str("Mouse button: 'left' (default), 'right', or 'middle'."),
				"clicks":     integer("Click count: 1 (default) or 2 for double-click."),
				"modifiers":  strArr("Optional modifier keys held during click, e.g. ['ctrl'], ['shift']."),
			}, "session_id"),
		},
		{
			Name:        "deskpeer_mouse_drag",
			Description: "Drag the remote mouse from start coordinates to end coordinates (using normalized start_x/y + end_x/y or pixel start_px/py + end_px/py).",
			InputSchema: obj(map[string]any{
				"session_id": str("Active 'desktop' session ID."),
				"start_x":    num("Normalized start X in [0.0, 1.0]."),
				"start_y":    num("Normalized start Y in [0.0, 1.0]."),
				"start_px":   num("Pixel start X relative to latest screenshot."),
				"start_py":   num("Pixel start Y relative to latest screenshot."),
				"end_x":      num("Normalized end X in [0.0, 1.0]."),
				"end_y":      num("Normalized end Y in [0.0, 1.0]."),
				"end_px":     num("Pixel end X relative to latest screenshot."),
				"end_py":     num("Pixel end Y relative to latest screenshot."),
				"button":     str("Mouse button: 'left' (default), 'right', or 'middle'."),
				"steps":      integer("Interpolation steps between start and end (default 10, max 40)."),
			}, "session_id"),
		},
		{
			Name:        "deskpeer_mouse_scroll",
			Description: "Scroll the mouse wheel at the current or specified remote position. Positive delta_y scrolls up; negative scrolls down (120 per standard wheel notch).",
			InputSchema: obj(map[string]any{
				"session_id": str("Active 'desktop' session ID."),
				"x":          num("Optional normalized X to move to before scrolling."),
				"y":          num("Optional normalized Y to move to before scrolling."),
				"px":         num("Optional pixel X to move to before scrolling."),
				"py":         num("Optional pixel Y to move to before scrolling."),
				"delta_y":    integer("Vertical wheel delta (positive=up, negative=down; e.g. -360 scrolls down 3 notches)."),
				"delta_x":    integer("Horizontal wheel delta (optional)."),
			}, "session_id"),
		},
		{
			Name:        "deskpeer_keyboard_type",
			Description: "Type arbitrary Unicode text (English, CJK, symbols) into the currently focused remote window.",
			InputSchema: obj(map[string]any{
				"session_id":  str("Active 'desktop' session ID."),
				"text":        str("UTF-8 text to type."),
				"press_enter": boolean("When true, send Enter after typing."),
			}, "session_id", "text"),
		},
		{
			Name:        "deskpeer_keyboard_press",
			Description: "Press a single key or hotkey combination on the remote desktop (e.g. combo='ctrl+c', 'ctrl+shift+p', 'alt+tab', 'cmd+space', or key='enter').",
			InputSchema: obj(map[string]any{
				"session_id": str("Active 'desktop' session ID."),
				"key":        str("Key name such as 'enter', 'tab', 'escape', 'backspace', 'delete', 'up', 'down', 'left', 'right', 'f1'-'f12', or single character 'a'-'z', '0'-'9'."),
				"modifiers":  strArr("Optional modifier keys: 'ctrl', 'shift', 'alt', 'meta'/'win'/'cmd'."),
				"combo":      str("Alternative shortcut string like 'ctrl+shift+s' or 'alt+f4'."),
			}, "session_id"),
		},
		{
			Name:        "deskpeer_system_action",
			Description: "Trigger a supported remote OS desktop action: 'show_all_windows', 'show_desktop', or 'reveal_password_prompt'.",
			InputSchema: obj(map[string]any{
				"session_id": str("Active 'desktop' session ID."),
				"action":     str("System action name: 'show_all_windows', 'show_desktop', or 'reveal_password_prompt'."),
			}, "session_id", "action"),
		},
		{
			Name:        "deskpeer_clipboard_get",
			Description: "Read the latest UTF-8 clipboard text synchronized from the remote desktop.",
			InputSchema: obj(map[string]any{
				"session_id": str("Active 'desktop' session ID."),
			}, "session_id"),
		},
		{
			Name:        "deskpeer_clipboard_set",
			Description: "Write UTF-8 text to the remote desktop's clipboard (can then be pasted with ctrl+v / cmd+v).",
			InputSchema: obj(map[string]any{
				"session_id": str("Active 'desktop' session ID."),
				"text":       str("Text to place onto the remote clipboard."),
			}, "session_id", "text"),
		},
		{
			Name:        "deskpeer_shell_exec",
			Description: "Execute a command on a remote machine's real PTY shell (bash/zsh/pwsh/cmd) over an active 'shell' session and return stdout/stderr output plus exit code.",
			InputSchema: obj(map[string]any{
				"session_id":  str("Active 'shell' session ID."),
				"command":     str("Shell command to execute."),
				"cwd":         str("Optional working directory to open/cd into."),
				"shell_id":    str("Optional shell profile ID (e.g. 'pwsh', 'bash', 'zsh')."),
				"timeout_sec": integer("Command timeout in seconds (default 30, max 300)."),
			}, "session_id", "command"),
		},
		{
			Name:        "deskpeer_files_list",
			Description: "List remote root drives/shortcuts (when path is empty) or directory entries on an active 'desktop' or 'files' session.",
			InputSchema: obj(map[string]any{
				"session_id": str("Active 'desktop' or 'files' session ID."),
				"path":       str("Remote directory path (leave empty to list drives and quick-access roots)."),
			}, "session_id"),
		},
		{
			Name:        "deskpeer_files_mkdir",
			Description: "Create a directory on the remote machine over an active 'desktop' or 'files' session.",
			InputSchema: obj(map[string]any{
				"session_id": str("Active 'desktop' or 'files' session ID."),
				"path":       str("Full remote directory path to create."),
			}, "session_id", "path"),
		},
		{
			Name:        "deskpeer_files_download",
			Description: "Download a file from the remote machine to a local path, or return small UTF-8 text files inline when inline_max_bytes > 0.",
			InputSchema: obj(map[string]any{
				"session_id":       str("Active 'desktop' or 'files' session ID."),
				"remote_path":      str("Full file path on the remote machine."),
				"local_path":       str("Optional local destination file path (if omitted, saves to temp or returns inline text)."),
				"inline_max_bytes": integer("When > 0 (max 262144), return UTF-8 file text inline in the tool response."),
			}, "session_id", "remote_path"),
		},
		{
			Name:        "deskpeer_files_upload",
			Description: "Upload a local file (via local_path) or inline text (via content + file_name) into a remote directory.",
			InputSchema: obj(map[string]any{
				"session_id": str("Active 'desktop' or 'files' session ID."),
				"remote_dir": str("Target directory path on the remote machine."),
				"local_path": str("Path to a local file to upload (mutually exclusive with content)."),
				"content":    str("Optional inline UTF-8 text content to upload as a new file."),
				"file_name":  str("Target file name when uploading inline content."),
			}, "session_id", "remote_dir"),
		},
		{
			Name:        "deskpeer_agent_list",
			Description: "List installed AI Agents, allowed workspace roots, models, and recent sessions on a remote machine connected in 'agent' mode.",
			InputSchema: obj(map[string]any{
				"session_id": str("Active 'agent' session ID."),
			}, "session_id"),
		},
		{
			Name:        "deskpeer_agent_run",
			Description: "Delegate a prompt/task to an AI Agent running on the remote machine (Antigravity, Codex, Claude Code, Gemini CLI, OpenCode, Cursor, Copilot, Kimi, Qwen, Goose, Kiro, Aider, or custom agents) and wait for its streamed result.",
			InputSchema: obj(map[string]any{
				"session_id":        str("Active 'agent' session ID."),
				"agent_id":          str("Remote agent ID from deskpeer_agent_list (e.g. 'codex', 'claude', 'agy', 'opencode')."),
				"cwd":               str("Remote workspace directory inside allowed roots (optional if host has a default root)."),
				"prompt":            str("Instruction prompt for the remote AI Agent."),
				"model":             str("Optional model ID override."),
				"permission_mode":   str("Optional permission mode ('ask', 'auto_edit', 'yolo', 'plan', etc.)."),
				"remote_session_id": str("Optional conversation/session ID returned by a prior deskpeer_agent_run call to resume context."),
				"use_worktree":      boolean("When true, run the remote agent inside an isolated Git worktree branch."),
				"timeout_sec":       integer("Turn timeout in seconds (default 180, max 600)."),
			}, "session_id", "agent_id", "prompt"),
		},
	}
}

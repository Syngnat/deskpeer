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
	withSessionTarget := func(props map[string]any, sessionDesc string) map[string]any {
		out := map[string]any{
			"session_id":  str(sessionDesc + " (optional if device_id or device_name is given)."),
			"device_id":   str("Optional target device ID or 9-digit device code; reuses an open compatible session or auto-connects when no PIN is required."),
			"device_name": str("Optional target device name (exact or unique substring); reuses an open compatible session or auto-connects when unambiguous."),
		}
		for k, v := range props {
			out[k] = v
		}
		return out
	}

	batchActionItem := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"type":         str("Action type: 'move', 'click', 'drag', 'scroll', 'type', 'press', 'wait', 'focus_window', or 'screenshot'."),
			"x":            num("Normalized X in [0.0, 1.0] (for move/click/scroll)."),
			"y":            num("Normalized Y in [0.0, 1.0] (for move/click/scroll)."),
			"px":           num("Pixel X coordinate (for move/click/scroll)."),
			"py":           num("Pixel Y coordinate (for move/click/scroll)."),
			"start_x":      num("Normalized drag start X."),
			"start_y":      num("Normalized drag start Y."),
			"start_px":     num("Pixel drag start X."),
			"start_py":     num("Pixel drag start Y."),
			"end_x":        num("Normalized drag end X."),
			"end_y":        num("Normalized drag end Y."),
			"end_px":       num("Pixel drag end X."),
			"end_py":       num("Pixel drag end Y."),
			"button":       str("Mouse button: 'left' (default), 'right', or 'middle'."),
			"clicks":       integer("Click count (1 or 2) for 'click'."),
			"steps":        integer("Interpolation steps for 'drag' (default 10, max 40)."),
			"delta_y":      integer("Vertical scroll delta for 'scroll'."),
			"delta_x":      integer("Horizontal scroll delta for 'scroll'."),
			"text":         str("UTF-8 text for 'type'."),
			"press_enter":  boolean("Send Enter after 'type'."),
			"key":          str("Key name for 'press' (e.g. 'enter', 'tab', 'escape')."),
			"combo":        str("Shortcut combo for 'press' (e.g. 'ctrl+l', 'alt+tab')."),
			"modifiers":    strArr("Optional modifier keys for 'click' or 'press'."),
			"ms":           integer("Wait duration in milliseconds for 'wait' (0-5000)."),
			"window_id":    str("Target window ID for 'focus_window'."),
			"query":        str("Case-insensitive window title/app substring for 'focus_window'."),
			"monitor_id":   integer("Optional monitor ID for 'screenshot'."),
			"max_width":    integer("Optional max JPEG width for 'screenshot'."),
			"quality":      integer("Optional JPEG quality for 'screenshot'."),
			"crop_x":       integer("Optional native 1:1 crop X origin for 'screenshot'."),
			"crop_y":       integer("Optional native 1:1 crop Y origin for 'screenshot'."),
			"crop_w":       integer("Optional native 1:1 crop width for 'screenshot'."),
			"crop_h":       integer("Optional native 1:1 crop height for 'screenshot'."),
			"draw_cursor":  boolean("Draw cursor crosshair reticle on 'screenshot'."),
		},
		"required": []string{"type"},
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
			Description: "Open an end-to-end encrypted WebRTC remote session to a target DeskPeer device. Choose kind='desktop' or 'omni' for unified multi-channel GUI + shell + files + AI Agent + port-forwarding over one session, or narrow modes 'shell', 'files', 'agent', or 'port_forward'.",
			InputSchema: obj(map[string]any{
				"device_id":       str("Target device ID, or any 9-digit permanent device code / temporary guest code (supports cross-account devices via remote approval or 6-digit unattended PIN; optional if device_name is given)."),
				"device_name":     str("Target device name (exact or unique substring match if device_id is omitted)."),
				"kind":            str("Session mode: 'desktop' (default, multi-channel), 'omni' (explicit multi-channel alias), 'shell', 'files', 'agent', or 'port_forward'."),
				"pin":             str("Optional 6-digit unattended PIN (encrypted E2EE via target X25519 key)."),
				"force_relay":     boolean("When true, connect over TURN relay instead of direct P2P."),
				"view_only":       boolean("When true (desktop/omni mode), request screen-only inspection without mouse/keyboard/shell/port-forward mutations."),
				"privacy_curtain": boolean("When true on a desktop/omni session, enable host privacy curtain (black out physical screen while operating)."),
				"virtual_display": boolean("When true on a desktop/omni session, activate host virtual display (e.g. headless Windows IddCx VDD)."),
				"initial_cwd":     str("Optional initial working directory for shell, files, or agent mode."),
				"timeout_sec":     integer("Handshake timeout in seconds (default 35, max 120)."),
			}),
		},
		{
			Name:        "deskpeer_disconnect",
			Description: "Close an active DeskPeer MCP session (and any attached port-forward listeners) and release remote host resources.",
			InputSchema: obj(map[string]any{
				"session_id": str("Session ID returned by deskpeer_connect."),
			}, "session_id"),
		},
		{
			Name:        "deskpeer_list_windows",
			Description: "List visible top-level OS windows on the remote desktop with window ID, title, app name, PID, pixel bounds, focused, and minimized state. Read-only safe.",
			InputSchema: obj(withSessionTarget(map[string]any{}, "Active 'desktop' or 'omni' session ID")),
		},
		{
			Name:        "deskpeer_focus_window",
			Description: "Bring a remote OS window to the foreground (and restore if minimized) by window_id or case-insensitive title/app query.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"window_id": str("Exact window ID from deskpeer_list_windows."),
				"query":     str("Case-insensitive window title or app name substring (if window_id is omitted)."),
			}, "Active 'desktop' or 'omni' session ID")),
		},
		{
			Name:        "deskpeer_ui_tree",
			Description: "Inspect the remote desktop's native UI accessibility control tree, returning interactive controls with exact pixel center_x, center_y, bounds, role, name, and value for fast zero-guesswork clicking. Read-only safe.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"window_id":        str("Optional window ID to scope UI tree extraction."),
				"window_query":     str("Optional case-insensitive window title/app substring to scope UI tree extraction."),
				"max_depth":        integer("Maximum traversal depth (default 6, max 16)."),
				"max_nodes":        integer("Maximum returned UI nodes (default 120, max 500)."),
				"interactive_only": boolean("When true (default), return actionable controls (buttons, inputs, links, menus, tabs)."),
			}, "Active 'desktop' or 'omni' session ID")),
		},
		{
			Name:        "deskpeer_screenshot",
			Description: "Capture an on-demand JPEG screenshot of the remote desktop over the encrypted Control channel, with optional native 1:1 region crop (crop_x/y/w/h), cursor crosshair reticle (draw_cursor), and token-saving diff mode (diff_only). Returns image + coordinate metadata (or metadata-only when diff_only finds no screen change).",
			InputSchema: obj(withSessionTarget(map[string]any{
				"monitor_id":  integer("Optional monitor ID (0 = active monitor)."),
				"max_width":   integer("Max JPEG width in pixels (320-1920, default 1280)."),
				"quality":     integer("JPEG quality (35-95, default 80)."),
				"crop_x":      integer("Optional native 1:1 crop X origin in monitor pixels."),
				"crop_y":      integer("Optional native 1:1 crop Y origin in monitor pixels."),
				"crop_w":      integer("Optional native 1:1 crop width in monitor pixels (must pair with crop_h > 0)."),
				"crop_h":      integer("Optional native 1:1 crop height in monitor pixels (must pair with crop_w > 0)."),
				"draw_cursor": boolean("When true, draw a high-contrast crosshair + ring reticle at the remote cursor position."),
				"diff_only":   boolean("When true, compare against the previous screenshot on the same monitor: if unchanged, returns metadata with changed=false and zero image bytes; if partially changed (<65%), crops automatically to the changed region."),
			}, "Active 'desktop' or 'omni' session ID")),
		},
		{
			Name:        "deskpeer_select_monitor",
			Description: "Switch the active monitor on a remote multi-monitor desktop session.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"monitor_id": integer("Target monitor ID from deskpeer_screenshot or deskpeer_connect."),
			}, "Active 'desktop' or 'omni' session ID"), "monitor_id"),
		},
		{
			Name:        "deskpeer_mouse_move",
			Description: "Move the remote mouse cursor using either screenshot/UI-tree pixel coordinates (px, py) or normalized (x, y) in [0, 1].",
			InputSchema: obj(withSessionTarget(map[string]any{
				"x":  num("Normalized X coordinate in [0.0, 1.0]."),
				"y":  num("Normalized Y coordinate in [0.0, 1.0]."),
				"px": num("Pixel X coordinate relative to the active monitor / latest full screenshot width."),
				"py": num("Pixel Y coordinate relative to the active monitor / latest full screenshot height."),
			}, "Active 'desktop' or 'omni' session ID")),
		},
		{
			Name:        "deskpeer_mouse_click",
			Description: "Click (or double-click) the remote mouse at pixel coordinates (px, py) or normalized (x, y) in [0, 1], optionally capturing a post-click screenshot after after_screenshot_ms.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"x":                   num("Normalized X coordinate in [0.0, 1.0]."),
				"y":                   num("Normalized Y coordinate in [0.0, 1.0]."),
				"px":                  num("Pixel X coordinate (e.g. UITreeNode center_x or crop_x + local_px)."),
				"py":                  num("Pixel Y coordinate (e.g. UITreeNode center_y or crop_y + local_py)."),
				"button":              str("Mouse button: 'left' (default), 'right', or 'middle'."),
				"clicks":              integer("Click count: 1 (default) or 2 for double-click."),
				"modifiers":           strArr("Optional modifier keys held during click, e.g. ['ctrl'], ['shift']."),
				"after_screenshot_ms": integer("Optional delay in ms (1-5000, 0=off) to wait and automatically return a fresh screenshot in the same response."),
			}, "Active 'desktop' or 'omni' session ID")),
		},
		{
			Name:        "deskpeer_mouse_drag",
			Description: "Drag the remote mouse from start coordinates to end coordinates (using normalized start_x/y + end_x/y or pixel start_px/py + end_px/py).",
			InputSchema: obj(withSessionTarget(map[string]any{
				"start_x":  num("Normalized start X in [0.0, 1.0]."),
				"start_y":  num("Normalized start Y in [0.0, 1.0]."),
				"start_px": num("Pixel start X relative to active monitor / latest screenshot."),
				"start_py": num("Pixel start Y relative to active monitor / latest screenshot."),
				"end_x":    num("Normalized end X in [0.0, 1.0]."),
				"end_y":    num("Normalized end Y in [0.0, 1.0]."),
				"end_px":   num("Pixel end X relative to active monitor / latest screenshot."),
				"end_py":   num("Pixel end Y relative to active monitor / latest screenshot."),
				"button":   str("Mouse button: 'left' (default), 'right', or 'middle'."),
				"steps":    integer("Interpolation steps between start and end (default 10, max 40)."),
			}, "Active 'desktop' or 'omni' session ID")),
		},
		{
			Name:        "deskpeer_mouse_scroll",
			Description: "Scroll the mouse wheel at the current or specified remote position. Positive delta_y scrolls up; negative scrolls down (120 per standard wheel notch).",
			InputSchema: obj(withSessionTarget(map[string]any{
				"x":       num("Optional normalized X to move to before scrolling."),
				"y":       num("Optional normalized Y to move to before scrolling."),
				"px":      num("Optional pixel X to move to before scrolling."),
				"py":      num("Optional pixel Y to move to before scrolling."),
				"delta_y": integer("Vertical wheel delta (positive=up, negative=down; e.g. -360 scrolls down 3 notches)."),
				"delta_x": integer("Horizontal wheel delta (optional)."),
			}, "Active 'desktop' or 'omni' session ID")),
		},
		{
			Name:        "deskpeer_keyboard_type",
			Description: "Type arbitrary Unicode text (English, CJK, symbols) into the currently focused remote window, optionally capturing a post-action screenshot after after_screenshot_ms.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"text":                str("UTF-8 text to type."),
				"press_enter":         boolean("When true, send Enter after typing."),
				"after_screenshot_ms": integer("Optional delay in ms (1-5000, 0=off) to wait and automatically return a fresh screenshot in the same response."),
			}, "Active 'desktop' or 'omni' session ID"), "text"),
		},
		{
			Name:        "deskpeer_keyboard_press",
			Description: "Press a single key or hotkey combination on the remote desktop (e.g. combo='ctrl+c', 'ctrl+shift+p', 'alt+tab', 'cmd+space', or key='enter'), optionally capturing a post-action screenshot.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"key":                 str("Key name such as 'enter', 'tab', 'escape', 'backspace', 'delete', 'up', 'down', 'left', 'right', 'f1'-'f12', or single character 'a'-'z', '0'-'9'."),
				"modifiers":           strArr("Optional modifier keys: 'ctrl', 'shift', 'alt', 'meta'/'win'/'cmd'."),
				"combo":               str("Alternative shortcut string like 'ctrl+shift+s' or 'alt+f4'."),
				"after_screenshot_ms": integer("Optional delay in ms (1-5000, 0=off) to wait and automatically return a fresh screenshot in the same response."),
			}, "Active 'desktop' or 'omni' session ID")),
		},
		{
			Name:        "deskpeer_batch_actions",
			Description: "Execute an ordered sequence of GUI actions ('move', 'click', 'drag', 'scroll', 'type', 'press', 'wait', 'focus_window', 'screenshot') in one round-trip, stopping early on error and optionally capturing a final screenshot after settle_ms.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"actions": map[string]any{
					"type":        "array",
					"items":       batchActionItem,
					"description": "Ordered list of GUI actions to execute sequentially (stops early on first error).",
				},
				"final_screenshot": boolean("When true (default), wait settle_ms after all actions finish and return a final screenshot."),
				"settle_ms":        integer("Milliseconds to wait before final_screenshot (default 250, max 5000)."),
				"draw_cursor":      boolean("When true, draw cursor crosshair reticle on the final screenshot."),
				"max_width":        integer("Optional max JPEG width for final_screenshot."),
				"quality":          integer("Optional JPEG quality for final_screenshot."),
			}, "Active 'desktop' or 'omni' session ID"), "actions"),
		},
		{
			Name:        "deskpeer_system_action",
			Description: "Trigger a supported remote OS desktop action: 'show_all_windows', 'show_desktop', or 'reveal_password_prompt'.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"action": str("System action name: 'show_all_windows', 'show_desktop', or 'reveal_password_prompt'."),
			}, "Active 'desktop' or 'omni' session ID"), "action"),
		},
		{
			Name:        "deskpeer_clipboard_get",
			Description: "Read the latest UTF-8 clipboard text synchronized from the remote desktop.",
			InputSchema: obj(withSessionTarget(map[string]any{}, "Active 'desktop' or 'omni' session ID")),
		},
		{
			Name:        "deskpeer_clipboard_set",
			Description: "Write UTF-8 text to the remote desktop's clipboard (can then be pasted with ctrl+v / cmd+v).",
			InputSchema: obj(withSessionTarget(map[string]any{
				"text": str("Text to place onto the remote clipboard."),
			}, "Active 'desktop' or 'omni' session ID"), "text"),
		},
		{
			Name:        "deskpeer_shell_exec",
			Description: "Execute a command on a remote machine's real PTY shell (bash/zsh/pwsh/cmd) over an active 'shell', 'desktop', or 'omni' session and return stdout/stderr output plus exit code.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"command":     str("Shell command to execute."),
				"cwd":         str("Optional working directory to open/cd into."),
				"shell_id":    str("Optional shell profile ID (e.g. 'pwsh', 'bash', 'zsh')."),
				"timeout_sec": integer("Command timeout in seconds (default 30, max 300)."),
			}, "Active 'shell', 'desktop', or 'omni' session ID"), "command"),
		},
		{
			Name:        "deskpeer_files_list",
			Description: "List remote root drives/shortcuts (when path is empty) or directory entries on an active 'desktop', 'omni', or 'files' session.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"path": str("Remote directory path (leave empty to list drives and quick-access roots)."),
			}, "Active 'desktop', 'omni', or 'files' session ID")),
		},
		{
			Name:        "deskpeer_files_mkdir",
			Description: "Create a directory on the remote machine over an active 'desktop', 'omni', or 'files' session.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"path": str("Full remote directory path to create."),
			}, "Active 'desktop', 'omni', or 'files' session ID"), "path"),
		},
		{
			Name:        "deskpeer_files_download",
			Description: "Download a file from the remote machine to a local path, or return small UTF-8 text files inline when inline_max_bytes > 0.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"remote_path":      str("Full file path on the remote machine."),
				"local_path":       str("Optional local destination file path (if omitted, saves to temp or returns inline text)."),
				"inline_max_bytes": integer("When > 0 (max 262144), return UTF-8 file text inline in the tool response."),
			}, "Active 'desktop', 'omni', or 'files' session ID"), "remote_path"),
		},
		{
			Name:        "deskpeer_files_upload",
			Description: "Upload a local file (via local_path) or inline text (via content + file_name) into a remote directory.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"remote_dir": str("Target directory path on the remote machine."),
				"local_path": str("Path to a local file to upload (mutually exclusive with content)."),
				"content":    str("Optional inline UTF-8 text content to upload as a new file."),
				"file_name":  str("Target file name when uploading inline content."),
			}, "Active 'desktop', 'omni', or 'files' session ID"), "remote_dir"),
		},
		{
			Name:        "deskpeer_agent_list",
			Description: "List installed AI Agents, allowed workspace roots, models, and recent sessions on a remote machine connected in 'agent', 'desktop', or 'omni' mode.",
			InputSchema: obj(withSessionTarget(map[string]any{}, "Active 'agent', 'desktop', or 'omni' session ID")),
		},
		{
			Name:        "deskpeer_agent_run",
			Description: "Delegate a prompt/task to an AI Agent (or multi-agent Crew DAG when crew_mode=true) running on the remote machine (Antigravity, Codex, Claude Code, Gemini CLI, OpenCode, Cursor, Copilot, Kimi, Qwen, Goose, Kiro, Aider, or custom agents) and wait for its streamed result, launch asynchronously in background, poll buffered replay/Crew status by task_id or crew_id, or cancel an active run.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"agent_id":          str("Remote agent ID from deskpeer_agent_list (e.g. 'codex', 'claude', 'agy', 'opencode'; acts as Coordinator Brain when crew_mode=true)."),
				"cwd":               str("Remote workspace directory inside allowed roots (optional if host has a default root)."),
				"prompt":            str("Instruction prompt for the remote AI Agent (omit when polling an existing task_id/crew_id or when cancel=true)."),
				"model":             str("Optional model ID override."),
				"permission_mode":   str("Optional permission mode ('ask' | 'approve-for-me' | 'full-access'; also accepts 'plan' or legacy 'auto_edit'/'yolo')."),
				"remote_session_id": str("Optional conversation/session ID returned by a prior deskpeer_agent_run call to resume or re-attach context."),
				"use_worktree":      boolean("When true, run the remote agent inside an isolated Git worktree branch."),
				"crew_mode":         boolean("When true, run multi-agent Crew orchestration: agent_id acts as Coordinator Brain decomposing the objective into isolated Git worktree worker tasks and pre-integrating via 3-way merge."),
				"allowed_agents":    strArr("Optional allowlist of worker agent IDs for crew_mode (omit or empty for automatic team selection across enabled host Agent CLIs)."),
				"max_parallel":      integer("Optional max concurrent Crew workers (1-6, default 4) when crew_mode=true."),
				"crew_id":           str("Optional Crew ID returned by a background crew_mode launch to poll live DAG/worker/merge status (omit prompt) or cancel with cancel=true."),
				"background":        boolean("When true, launch the remote AI Agent or Crew run in the background and return task_id/crew_id immediately once startup succeeds so >10m tasks never hit MCP call timeouts."),
				"cancel":            boolean("When true, cancel an active remote AI Agent run, task, or Crew matching crew_id, task_id, run_id, or remote_session_id."),
				"run_id":            str("Optional active run_id to cancel when cancel=true."),
				"task_id":           str("Optional background task_id (or crew_id) to poll status and collect buffered replay/Crew snapshot (omit prompt), or cancel with cancel=true."),
				"timeout_sec":       integer("Turn timeout in seconds (default 180, max 600; for task_id/crew_id polling, 0 returns current status immediately while >0 waits up to timeout_sec)."),
			}, "Active 'agent', 'desktop', or 'omni' session ID")),
		},
		{
			Name:        "deskpeer_port_forward_start",
			Description: "Bind a local TCP listener on 127.0.0.1:<local_port> (0 = ephemeral free port) and forward traffic over E2EE WebRTC port-forward Mux to <remote_host>:<remote_port> (default 127.0.0.1). Listeners close automatically when the session disconnects.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"local_port":  integer("Local TCP port on 127.0.0.1 (0 = allocate an ephemeral free port automatically)."),
				"remote_host": str("Target host reachable from the remote machine (default '127.0.0.1')."),
				"remote_port": integer("Target TCP port on the remote machine (1-65535)."),
				"name":        str("Optional descriptive tunnel name."),
			}, "Active 'desktop', 'omni', or 'port_forward' session ID"), "remote_port"),
		},
		{
			Name:        "deskpeer_port_forward_list",
			Description: "List active E2EE TCP port-forward tunnels across a specific session/device or across all active MCP sessions. Read-only safe.",
			InputSchema: obj(withSessionTarget(map[string]any{}, "Optional session ID filter")),
		},
		{
			Name:        "deskpeer_port_forward_stop",
			Description: "Stop an active E2EE TCP port-forward tunnel by rule_id or local_port.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"rule_id":    str("Rule ID returned by deskpeer_port_forward_start."),
				"local_port": integer("Local TCP port of the tunnel to stop (alternative to rule_id)."),
			}, "Optional session ID filter")),
		},
		{
			Name:        "deskpeer_ocr",
			Description: "Run host-native OS OCR (Windows WinRT OCR, macOS Apple Vision, Linux Tesseract) on the remote screen or a cropped region, returning recognized text blocks with exact full-screen pixel bounds and center_x/center_y without consuming vision tokens. Read-only safe.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"monitor_id": integer("Optional monitor ID (0 = active monitor)."),
				"crop_x":     integer("Optional native crop X origin in monitor pixels."),
				"crop_y":     integer("Optional native crop Y origin in monitor pixels."),
				"crop_w":     integer("Optional native crop width in monitor pixels."),
				"crop_h":     integer("Optional native crop height in monitor pixels."),
				"language":   str("Optional BCP-47 language hint (e.g. 'zh-Hans', 'en-US')."),
				"max_blocks": integer("Maximum returned text blocks (default 200, max 500)."),
			}, "Active 'desktop' or 'omni' session ID")),
		},
		{
			Name:        "deskpeer_wait_for",
			Description: "Smart zero-guesswork waiting on the remote desktop: wait until a UI accessibility node appears ('ui_node'), OCR text appears ('ocr_text'), the screen changes ('screen_change'), or animations/loads finish and the screen stays unchanged ('screen_stable'). Read-only safe.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"mode":              str("Wait condition: 'ui_node', 'ocr_text', 'screen_change', or 'screen_stable'."),
				"query":             str("Case-insensitive substring to match (required for 'ui_node' and 'ocr_text')."),
				"role":              str("Optional UI role filter for 'ui_node' (e.g. 'button', 'edit')."),
				"window_id":         str("Optional window ID scope for 'ui_node'."),
				"window_query":      str("Optional window title/app substring scope for 'ui_node'."),
				"monitor_id":        integer("Optional monitor ID for 'ocr_text', 'screen_change', or 'screen_stable'."),
				"crop_x":            integer("Optional crop X for 'ocr_text'."),
				"crop_y":            integer("Optional crop Y for 'ocr_text'."),
				"crop_w":            integer("Optional crop width for 'ocr_text'."),
				"crop_h":            integer("Optional crop height for 'ocr_text'."),
				"language":          str("Optional OCR language hint for 'ocr_text'."),
				"timeout_ms":        integer("Maximum wait time in ms (500-60000, default 10000)."),
				"poll_ms":           integer("Poll interval in ms (250-5000, default 500)."),
				"stable_ms":         integer("Required quiet period in ms for 'screen_stable' (400-15000, default 1200)."),
				"min_change_ratio":  num("Optional minimum pixel change ratio [0..1] for 'screen_change'."),
				"baseline_first":    boolean("When true in 'screen_change' mode, capture a fresh baseline before waiting for subsequent change."),
				"return_screenshot": boolean("When true, capture and attach a screenshot when the condition matches."),
			}, "Active 'desktop' or 'omni' session ID"), "mode"),
		},
		{
			Name:        "deskpeer_move_window_to_monitor",
			Description: "Move a remote OS window onto a specific monitor (such as a DeskPeer virtual display) without stealing foreground focus from the user's primary display. Respects host AI app guardrails.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"window_id":  str("Exact window ID from deskpeer_list_windows."),
				"query":      str("Case-insensitive window title or app substring (if window_id is omitted)."),
				"monitor_id": integer("Target monitor ID from deskpeer_connect / deskpeer_screenshot."),
			}, "Active 'desktop' or 'omni' session ID"), "monitor_id"),
		},
		{
			Name:        "deskpeer_ui_action",
			Description: "Invoke a native background semantic accessibility action ('invoke', 'set_value', 'toggle', 'select', or 'focus') directly on a UI node from deskpeer_ui_tree without moving the physical mouse cursor. Respects host AI app guardrails.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"window_id":    str("Optional window ID containing the target node."),
				"window_query": str("Optional window title/app substring."),
				"node_id":      str("Node ID returned by deskpeer_ui_tree."),
				"action":       str("Semantic UI action: 'invoke', 'set_value', 'toggle', 'select', or 'focus'."),
				"value":        str("Text value for 'set_value' or item text for 'select'."),
			}, "Active 'desktop' or 'omni' session ID"), "node_id", "action"),
		},
		{
			Name:        "deskpeer_shell_start",
			Description: "Start a persistent interactive PTY shell session (for SSH, Python/Node REPL, interactive CLI prompts, or long-running dev servers) and return a term_id for deskpeer_shell_write/read/close.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"cwd":             str("Optional initial working directory."),
				"shell_id":        str("Optional shell profile ID (e.g. 'pwsh', 'bash', 'zsh')."),
				"cols":            integer("Terminal columns (default 140)."),
				"rows":            integer("Terminal rows (default 40)."),
				"initial_wait_ms": integer("Milliseconds to wait for initial shell banner/prompt (default 250, max 5000)."),
				"strip_ansi":      boolean("When true (default), strip ANSI escape sequences from returned output."),
			}, "Active 'shell', 'desktop', or 'omni' session ID")),
		},
		{
			Name:        "deskpeer_shell_write",
			Description: "Write keystrokes, commands, control signals ('ctrl_c', 'ctrl_d', 'ctrl_z'), or terminal resize events to an active persistent PTY started by deskpeer_shell_start, and return incremental output.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"term_id":    str("Terminal ID returned by deskpeer_shell_start (optional if only one active PTY on the session)."),
				"input":      str("UTF-8 input text to write to the PTY stdin."),
				"send_enter": boolean("When true, append newline/CRLF after input."),
				"signal":     str("Optional control signal to send: 'ctrl_c', 'ctrl_d', or 'ctrl_z'."),
				"cols":       integer("Optional new terminal columns to resize."),
				"rows":       integer("Optional new terminal rows to resize."),
				"wait_ms":    integer("Milliseconds to wait before collecting incremental output (default 200, max 10000)."),
				"strip_ansi": boolean("When true (default), strip ANSI escape sequences."),
			}, "Active 'shell', 'desktop', or 'omni' session ID")),
		},
		{
			Name:        "deskpeer_shell_read",
			Description: "Read unread incremental output (or the full rolling 256 KiB buffer when from_start=true) from a persistent PTY session, optionally waiting up to wait_ms for new output. Read-only safe.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"term_id":    str("Terminal ID returned by deskpeer_shell_start."),
				"wait_ms":    integer("Optional wait time in ms for unread output to arrive (0-15000)."),
				"from_start": boolean("When true, return the entire retained rolling buffer instead of unread delta."),
				"strip_ansi": boolean("When true (default), strip ANSI escape sequences."),
			}, "Active 'shell', 'desktop', or 'omni' session ID")),
		},
		{
			Name:        "deskpeer_shell_close",
			Description: "Close an active persistent PTY session on the remote host.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"term_id": str("Terminal ID returned by deskpeer_shell_start."),
			}, "Active 'shell', 'desktop', or 'omni' session ID")),
		},
		{
			Name:        "deskpeer_files_stat",
			Description: "Inspect metadata (size, mod_time, is_dir, read_only, and SHA-256 for regular files <= 16 MiB) of a remote file or directory. Read-only safe.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"path": str("Absolute path on the remote machine."),
			}, "Active 'desktop', 'omni', or 'files' session ID"), "path"),
		},
		{
			Name:        "deskpeer_files_search",
			Description: "Recursively search for files/directories under a remote directory by substring or glob pattern (bounded depth & count, symlink-safe). Read-only safe.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"path":        str("Absolute remote root directory to search."),
				"query":       str("Case-insensitive name/path substring or glob (e.g. '*.go', 'config')."),
				"max_results": integer("Maximum matched entries to return (default 50, max 200)."),
			}, "Active 'desktop', 'omni', or 'files' session ID"), "path", "query"),
		},
		{
			Name:        "deskpeer_files_move",
			Description: "Move or rename a remote file or directory safely without overwriting existing targets.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"path":     str("Existing absolute remote file or directory path."),
				"new_path": str("Full destination absolute path (for moving across directories or renaming)."),
				"new_name": str("Alternative new basename inside the same directory (if new_path is omitted)."),
			}, "Active 'desktop', 'omni', or 'files' session ID"), "path"),
		},
		{
			Name:        "deskpeer_files_patch",
			Description: "Atomically search-and-replace text inside a remote UTF-8 text file (<= 2 MiB, refuses binary files) without full download/upload round-trips.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"path":        str("Absolute remote path of the text file to patch."),
				"old_text":    str("Exact existing text snippet to match."),
				"new_text":    str("Replacement text."),
				"replace_all": boolean("When true, replace every occurrence; default false replaces only the first match."),
			}, "Active 'desktop', 'omni', or 'files' session ID"), "path", "old_text", "new_text"),
		},
		{
			Name:        "deskpeer_files_delete",
			Description: "Delete one or more remote files/directories. Requires explicit confirm=true, refuses roots/home/OS system paths, respects host guardrail AllowDestructiveFS, and moves to OS Trash/Recycle Bin by default (use_trash=true).",
			InputSchema: obj(withSessionTarget(map[string]any{
				"path":      str("Single remote absolute path to delete (optional if paths is given)."),
				"paths":     strArr("List of remote absolute paths to delete."),
				"confirm":   boolean("MUST be explicitly set to true to execute deletion."),
				"use_trash": boolean("When true (default), move to OS Recycle Bin / Trash instead of permanent removal."),
			}, "Active 'desktop', 'omni', or 'files' session ID"), "confirm"),
		},
		{
			Name:        "deskpeer_job_start",
			Description: "Launch a long-running remote 'shell_exec' or 'agent_run' task asynchronously in the background so you can orchestrate multiple machines in parallel and poll via deskpeer_job_status.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"kind":              str("Job kind: 'shell_exec' or 'agent_run'."),
				"command":           str("Shell command (required when kind='shell_exec')."),
				"cwd":               str("Optional remote working directory."),
				"shell_id":          str("Optional shell profile ID (for kind='shell_exec')."),
				"agent_id":          str("Remote agent ID (required when kind='agent_run')."),
				"prompt":            str("Agent prompt (required when kind='agent_run')."),
				"model":             str("Optional model ID (for kind='agent_run')."),
				"permission_mode":   str("Optional permission mode ('ask' | 'approve-for-me' | 'full-access', for kind='agent_run')."),
				"remote_session_id": str("Optional conversation ID to resume (for kind='agent_run')."),
				"use_worktree":      boolean("Optional Git worktree isolation (for kind='agent_run')."),
				"crew_mode":         boolean("Optional multi-agent Crew orchestration mode (for kind='agent_run')."),
				"allowed_agents":    strArr("Optional allowlist of worker agent IDs when crew_mode=true (for kind='agent_run')."),
				"max_parallel":      integer("Optional max concurrent Crew workers 1-6 when crew_mode=true (for kind='agent_run')."),
				"timeout_sec":       integer("Optional timeout in seconds."),
			}, "Active session ID (optional if device_id or device_name is given)"), "kind"),
		},
		{
			Name:        "deskpeer_job_status",
			Description: "Check the status/result of a background job by job_id (optionally waiting up to wait_ms for completion), or list all jobs when job_id is omitted. Read-only safe.",
			InputSchema: obj(map[string]any{
				"job_id":  str("Job ID returned by deskpeer_job_start (omit to list all jobs)."),
				"wait_ms": integer("Optional milliseconds (0-15000) to wait for job completion before returning."),
			}),
		},
		{
			Name:        "deskpeer_job_cancel",
			Description: "Cancel a running asynchronous background job by job_id.",
			InputSchema: obj(map[string]any{
				"job_id": str("Job ID returned by deskpeer_job_start."),
			}, "job_id"),
		},
		{
			Name:        "deskpeer_mobile_list",
			Description: "List Android phones/tablets/emulators attached to the remote host via ADB (USB or wireless ADB). Read-only safe.",
			InputSchema: obj(withSessionTarget(map[string]any{}, "Active 'desktop' or 'omni' session ID")),
		},
		{
			Name:        "deskpeer_mobile_screenshot",
			Description: "Capture a compressed JPEG screenshot of an Android device connected to the remote host via ADB. Read-only safe.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"serial":    str("Optional Android ADB serial (auto-selects when exactly one device is online)."),
				"max_width": integer("Optional max JPEG width (default 720, range 240-1440)."),
				"quality":   integer("Optional JPEG quality (default 75, range 35-95)."),
			}, "Active 'desktop' or 'omni' session ID")),
		},
		{
			Name:        "deskpeer_mobile_ui_tree",
			Description: "Inspect the Android UI-Automator accessibility hierarchy on an ADB-connected phone/emulator, returning controls with exact pixel center_x/center_y and password fields redacted. Read-only safe.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"serial":    str("Optional Android ADB serial."),
				"max_nodes": integer("Maximum UI nodes to return (default 150, max 400)."),
			}, "Active 'desktop' or 'omni' session ID")),
		},
		{
			Name:        "deskpeer_mobile_action",
			Description: "Execute an Android ADB control action ('tap', 'swipe', 'type', 'key', 'launch_app', or 'shell') on a phone/emulator attached to the remote host.",
			InputSchema: obj(withSessionTarget(map[string]any{
				"serial":      str("Optional Android ADB serial."),
				"action":      str("Action: 'tap', 'swipe', 'type', 'key', 'launch_app', or 'shell'."),
				"x":           integer("X pixel coordinate for 'tap' or 'swipe' start."),
				"y":           integer("Y pixel coordinate for 'tap' or 'swipe' start."),
				"end_x":       integer("End X pixel coordinate for 'swipe'."),
				"end_y":       integer("End Y pixel coordinate for 'swipe'."),
				"duration_ms": integer("Swipe duration in ms (default 300)."),
				"text":        str("Text to type for 'type'."),
				"key":         str("Android key name or keycode for 'key' (e.g. 'home', 'back', 'enter', 'power', 'recents')."),
				"package":     str("Android package name for 'launch_app' (e.g. 'com.android.settings')."),
				"command":     str("ADB shell command for 'shell' (trusted sessions only)."),
			}, "Active 'desktop' or 'omni' session ID"), "action"),
		},
	}
}

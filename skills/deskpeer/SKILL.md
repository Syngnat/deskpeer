---
name: deskpeer
description: >-
  Control, inspect, and automate remote Windows, macOS, and Linux computers end-to-end encrypted via
  DeskPeer MCP. Use whenever the user asks to view or operate another machine's desktop (window
  listing/focusing, UI accessibility tree, GUI screenshots with 1:1 region crop & cursor reticle,
  batched mouse/keyboard actions, monitor switching, clipboard), run shell commands, browse or
  transfer files, open encrypted TCP port-forward tunnels, wake an offline PC via Wake-on-LAN,
  or delegate coding/ops tasks to an AI Agent running on another computer.
---

# DeskPeer Remote Control & Cross-Machine Automation Skill

You have access to the **DeskPeer MCP Server** (`deskpeer_*` tools), which connects over DeskPeer's
end-to-end encrypted P2P/TURN WebRTC data channels while respecting host consent, unattended PINs,
and account permissions.

## 1. Unified Multi-Channel Sessions & Device Auto-Resolution

1. **Discover targets**: Call `deskpeer_list_devices` to inspect device IDs, names, OS platform,
   online state, and access scope (`owned` vs `external`).
2. **One session, all channels (`desktop` / `omni`)**:
   - Calling `deskpeer_connect(device_name=..., kind="desktop")` (or `kind="omni"`) opens a single
     multi-channel WebRTC session supporting **GUI Computer Use**, **PTY Shell** (`deskpeer_shell_exec`),
     **Filesystem & Transfers** (`deskpeer_files_*`), **Remote AI Agents** (`deskpeer_agent_*`), and
     **TCP Port Forwarding** (`deskpeer_port_forward_*`) whenever permitted by the host.
   - Pass `privacy_curtain: true` on `deskpeer_connect` when the user wants the physical remote
     monitor blacked out during automation, or `virtual_display: true` on headless Windows hosts
     with DeskPeer IddCx virtual display installed.
   - Narrow single-purpose modes (`"shell"`, `"files"`, `"agent"`, `"port_forward"`) are also
     available for headless servers or least-privilege tasks.
3. **Device-name auto-reuse (`session_id` is optional)**:
   - Every session-scoped tool accepts `device_id` or `device_name` when `session_id` is omitted,
     automatically reusing an open compatible session (or auto-connecting when unambiguous and no
     PIN/manual approval is required).

> **Rule of thumb**: Prefer `deskpeer_shell_exec`, `deskpeer_files_*`, or `deskpeer_port_forward_*`
> whenever a task can be solved cleanly via CLI, files, or local TCP — it is faster and immune to
> GUI layout changes. Use GUI Computer Use whenever visual inspection or real app interaction is needed.

## 2. Fast, High-Precision Computer-Use Loop (`desktop` / `omni` mode)

Minimize round-trips and avoid coordinate guesswork by combining native UI tree inspection,
batched actions, post-action screenshots, and 1:1 region crops:

1. **Inspect windows & UI controls first (zero-guesswork targeting)**:
   - Call `deskpeer_list_windows` to see all visible windows (`id`, `title`, `app`, bounds, `focused`, `minimized`).
   - Call `deskpeer_focus_window(window_id=...)` or `(query=...)` to restore and foreground the target app.
   - Call `deskpeer_ui_tree(window_id=...)` (or `window_query=...`) to extract interactive controls
     (`role`, `name`, `value`, `enabled`, `focused`) with exact pixel `center_x`, `center_y`!
2. **Execute multi-step interactions in a single round-trip**:
   - Use `deskpeer_batch_actions` to chain `focus_window` -> `click` -> `type` -> `press` -> `wait`
     in one call. It stops early on any step error and automatically returns a `final_screenshot`
     after `settle_ms` (default `250`).
   - For single actions, pass `after_screenshot_ms` (e.g. `250`–`600`) directly on
     `deskpeer_mouse_click`, `deskpeer_keyboard_type`, or `deskpeer_keyboard_press` to receive the
     updated screenshot in the same tool response without an extra round-trip.
3. **Zoom in with native 1:1 crops & cursor reticle when needed**:
   - Pass `crop_x`, `crop_y`, `crop_w`, `crop_h` to `deskpeer_screenshot` for crisp 1:1 pixel detail
     on dense UI controls, small text, or canvas targets, and `draw_cursor: true` to verify exact
     pointer placement with a high-contrast crosshair reticle.
   - When clicking a point `(local_px, local_py)` seen inside a crop at `(crop_x, crop_y)`, pass
     full-screen pixel coordinates `px = crop_x + local_px`, `py = crop_y + local_py`.
   - For multi-monitor hosts, switch displays via `deskpeer_select_monitor(monitor_id=...)`.
   - For long multiline text, `deskpeer_clipboard_set` followed by `ctrl+v` / `cmd+v` is fastest.
4. **Clean up**: Call `deskpeer_disconnect(session_id=...)` when finished so the remote host closes
   the active session banner and releases any attached port-forward listeners.

## 3. Encrypted TCP Port Forwarding (`deskpeer_port_forward_*`)

To access a database, SSH daemon, dev server, or internal web API reachable from the remote host:
1. Call `deskpeer_port_forward_start(device_name=..., remote_port=..., local_port=0, remote_host="127.0.0.1")`
   (`local_port: 0` allocates an ephemeral free port on local `127.0.0.1`).
2. Connect local tools directly to the returned `local_addr` (`127.0.0.1:<local_port>`).
3. Inspect active tunnels with `deskpeer_port_forward_list` and close individual tunnels with
   `deskpeer_port_forward_stop(rule_id=...)` (all listeners also close automatically on disconnect).

## 4. Waking Offline Devices & Delegating to Remote AI Agents

- **Wake-on-LAN**: If `online: false`, call `deskpeer_wake_device(device_id=...)`, wait 15–30s, and
  re-check `deskpeer_list_devices`.
- **Remote AI Agents**: Call `deskpeer_agent_list` to discover installed agents (Antigravity, Codex,
  Claude Code, Gemini CLI, OpenCode, Cursor, Copilot, Kimi, Qwen, Goose, Kiro, Aider, etc.) and
  allowed workspace roots, then `deskpeer_agent_run(agent_id=..., cwd=..., prompt=...)` (pass
  `remote_session_id` to continue turns or `use_worktree: true` for isolated Git branches).

## 5. Safety & Consent Rules

- **Never bypass host consent**: If a host rejects a connection or requires manual approval/PIN,
  report that plainly to the user and ask them to approve or provide the PIN.
- **Ask before destructive remote actions**: Confirm with the user before deleting important files,
  rebooting/shutting down, changing system/firewall settings, sending external messages, or making
  financial/irreversible actions inside remote GUI apps.
- **Never expose secrets**: Do not echo unattended PINs, passwords, API keys, or private tokens in
  summaries or logs.
- **Respect read-only mode**: If the MCP server was launched with `--readonly`, only inspection
  tools (`list_devices`, `list_sessions`, `list_windows`, `ui_tree`, `screenshot`, `files_list`,
  `files_download`, `clipboard_get`, `agent_list`, `port_forward_list`) are permitted; explain
  clearly if a mutating tool is blocked by policy.

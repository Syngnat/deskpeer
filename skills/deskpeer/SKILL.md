---
name: deskpeer
description: >-
  Control, inspect, and automate remote Windows, macOS, and Linux computers end-to-end encrypted via
  DeskPeer MCP. Use whenever the user asks to view or operate another machine's desktop (GUI
  screenshots, mouse clicks, typing, hotkeys, monitor switching, clipboard), run commands on a
  remote computer, browse or transfer files across machines, wake an offline PC via Wake-on-LAN,
  or delegate coding/ops tasks to an AI Agent running on another computer.
---

# DeskPeer Remote Control & Cross-Machine Automation Skill

You have access to the **DeskPeer MCP Server** (`deskpeer_*` tools), which connects over DeskPeer's
end-to-end encrypted P2P/TURN WebRTC data channels while respecting host consent, unattended PINs,
and account permissions.

## 1. Choose the Fastest, Safest Session Mode

Before connecting, call `deskpeer_list_devices` to inspect device IDs, online status, OS platform,
and access scope (`owned` vs `external`). Pick the narrowest session `kind` that fits the job:

| Task | Recommended `kind` | Primary Tools |
| --- | --- | --- |
| Run CLI commands, build/test, inspect services | `shell` | `deskpeer_shell_exec` |
| Read, upload, download, or organize files | `files` (or `desktop`) | `deskpeer_files_list`, `deskpeer_files_download`, `deskpeer_files_upload`, `deskpeer_files_mkdir` |
| Delegate coding/debugging to an AI Agent on the remote PC | `agent` | `deskpeer_agent_list`, `deskpeer_agent_run` |
| Visually inspect or operate GUI apps (browsers, CAD, IDE, OS dialogs) | `desktop` | `deskpeer_screenshot`, `deskpeer_mouse_*`, `deskpeer_keyboard_*`, `deskpeer_clipboard_*`, `deskpeer_select_monitor` |

> **Rule of thumb**: Prefer `shell` or `files` over GUI clicks whenever the task can be solved
> cleanly without the GUI — it is faster, deterministic, and immune to window focus changes.
> Use `desktop` whenever you need visual inspection or real GUI interaction.

## 2. Remote Desktop Computer-Use Loop (`desktop` mode)

When controlling a remote GUI:

1. **Connect once**: `deskpeer_connect(device_id=..., kind="desktop")` (pass `pin` only if the user
   provided an unattended PIN; never guess or brute-force PINs).
2. **Observe first**: Call `deskpeer_screenshot(session_id=...)` BEFORE clicking or typing. Check the
   returned `width`, `height`, and `monitors` metadata.
3. **Target accurately**:
   - Pass pixel coordinates `(px, py)` matching the latest `deskpeer_screenshot` image dimensions,
     OR normalized coordinates `(x, y)` in `[0.0, 1.0]`.
   - Switch displays with `deskpeer_select_monitor(session_id=..., monitor_id=...)` if the target
     window is on a secondary display.
4. **Act deliberately**:
   - Use `deskpeer_mouse_click` to focus a window or text field before typing.
   - Use `deskpeer_keyboard_type` for Unicode text (Chinese, English, symbols) and
     `deskpeer_keyboard_press` for shortcuts (`combo: "ctrl+c"`, `"ctrl+l"`, `"alt+tab"`, `"cmd+space"`).
   - For long text blocks, `deskpeer_clipboard_set` followed by `ctrl+v` / `cmd+v` is faster and
     preserves multiline formatting.
5. **Verify every state change**: After an important click, form submit, or window transition, take
   a fresh `deskpeer_screenshot` to confirm the expected result before continuing.
6. **Clean up**: Call `deskpeer_disconnect(session_id=...)` when finished so the remote host does
   not show an active session banner unnecessarily.

## 3. Waking Offline Devices

If a target device shows `online: false` in `deskpeer_list_devices`:
1. Call `deskpeer_wake_device(device_id=...)` to send a cross-network Wake-on-LAN packet via online
   peer relays on the same LAN.
2. Wait 15–30 seconds and re-check `deskpeer_list_devices` before attempting `deskpeer_connect`.

## 4. Delegating to a Remote AI Agent (`agent` mode)

When the remote computer already has coding agents installed (Antigravity, Codex, Claude Code,
Gemini CLI, OpenCode, Cursor, Copilot, Kimi, Qwen, Goose, Kiro, Aider, etc.):
1. Connect with `deskpeer_connect(device_id=..., kind="agent")`.
2. Call `deskpeer_agent_list(session_id=...)` to discover installed agents and allowed workspace roots.
3. Call `deskpeer_agent_run(session_id=..., agent_id=..., cwd=..., prompt=...)`. Pass the returned
   `remote_session_id` on follow-up turns to keep conversation context, or set `use_worktree: true`
   for isolated Git experiments.

## 5. Safety & Consent Rules

- **Never bypass host consent**: If a host rejects a connection or requires manual approval/PIN,
  report that plainly to the user and ask them to approve or provide the PIN.
- **Ask before destructive remote actions**: Confirm with the user before deleting important files,
  rebooting/shutting down, changing system/firewall settings, sending external messages, or making
  financial/irreversible actions inside remote GUI apps.
- **Never expose secrets**: Do not echo unattended PINs, passwords, API keys, or private tokens in
  summaries or logs.
- **Respect read-only mode**: If the MCP server was launched with `--readonly`, only inspection
  tools (`list_devices`, `screenshot`, `files_list`, `files_download`, `clipboard_get`, `agent_list`)
  are permitted; explain clearly if a write/input tool is blocked by policy.

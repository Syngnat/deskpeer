---
name: deskpeer
description: >-
  Control, inspect, and automate remote Windows, macOS, Linux computers and ADB-connected Android
  devices end-to-end encrypted via DeskPeer MCP. Use whenever the user asks to view or operate
  another machine's desktop (window listing/focusing, virtual-display window routing, UI
  accessibility tree, background semantic UI actions, host-native OS OCR, diff screenshots with 1:1
  region crop & cursor reticle, smart wait_for polling, batched mouse/keyboard actions, monitor
  switching, clipboard), run one-shot or persistent interactive PTY shells, browse/search/patch/
  transfer/trash-delete files, run parallel multi-machine background jobs, open encrypted TCP
  port-forward tunnels, control Android devices via host ADB, wake an offline PC via Wake-on-LAN,
  or delegate coding/ops tasks to an AI Agent running on another computer.
---

# DeskPeer Remote Control & Cross-Machine Automation Skill

You have access to the **DeskPeer MCP Server** (`deskpeer_*` tools, `deskpeer://*` resources, and
built-in MCP workflow prompts), connecting over DeskPeer's end-to-end encrypted P2P/TURN WebRTC
data channels while honoring host consent, unattended PINs, AI app guardrails, and audit logging.

## 1. Unified Multi-Channel Sessions & Device Auto-Resolution

1. **Discover targets or dial 9-digit codes**: Call `deskpeer_list_devices` (or read `deskpeer://devices`) to inspect
   owned and granted external devices. To connect to a cross-account machine not in your device list,
   call `deskpeer_connect(device_id="<9-digit permanent or temporary code>", ...)` directly (requires
   manual host approval or a 6-digit unattended `pin` for permanent device codes).
2. **One session, all channels (`desktop` / `omni`)**:
   - Calling `deskpeer_connect(device_name=..., kind="desktop")` (or `kind="omni"`) opens a single
     multi-channel WebRTC session supporting **GUI Computer Use**, **Host OCR**, **UI Tree &
     Background Semantic UI**, **PTY Shell** (`deskpeer_shell_*`), **Filesystem & Transfers**
     (`deskpeer_files_*`), **Remote AI Agents** (`deskpeer_agent_*`), **TCP Port Forwarding**
     (`deskpeer_port_forward_*`), and **Android ADB Bridge** (`deskpeer_mobile_*`).
   - Pass `privacy_curtain: true` when the user wants the physical monitor blacked out, or
     `virtual_display: true` to attach a dedicated headless virtual monitor (e.g. Windows IddCx
     VDD) and isolate automated apps onto it via `deskpeer_move_window_to_monitor`.
   - Narrow modes (`"shell"`, `"files"`, `"agent"`, `"port_forward"`) remain available for headless
     servers or least-privilege tasks.
3. **Device-name auto-reuse (`session_id` is optional)**:
   - Session-scoped tools accept `device_id` or `device_name` when `session_id` is omitted,
     reusing an open compatible session or auto-connecting when unambiguous and no PIN/approval is
     required.

> **Rule of thumb**: Prefer `deskpeer_shell_*`, `deskpeer_files_*`, or `deskpeer_port_forward_*`
> whenever a task can be solved via CLI, direct file patching, or local TCP. Use GUI Computer Use
> whenever visual verification or real GUI app interaction is required.

## 2. Zero-Guesswork, Token-Efficient Computer-Use Loop

1. **Inspect windows, UI tree, and host-native OCR before taking screenshots**:
   - `deskpeer_list_windows` (or `deskpeer://windows`) lists visible windows (`id`, `title`, `app`,
     PID, bounds, `focused`, `minimized`).
   - `deskpeer_move_window_to_monitor(window_id=..., monitor_id=...)` moves an app onto a dedicated
     virtual or secondary display without disrupting the user's active screen.
   - `deskpeer_ui_tree(window_id=...)` extracts native OS accessibility controls (`id`, `role`,
     `name`, `value`, exact `center_x`, `center_y`).
   - `deskpeer_ocr(monitor_id=..., crop_x/y/w/h=...)` runs host-native OS OCR (Windows WinRT OCR,
     macOS Vision, Linux Tesseract) returning text blocks with exact screen coordinates at zero
     vision-token cost — ideal for canvas apps, dialogs, or non-accessible UIs.
2. **Prefer background semantic UI actions over raw cursor moves**:
   - `deskpeer_ui_action(node_id=..., action="invoke"|"set_value"|"toggle"|"select"|"focus", value=...)`
     operates directly on native controls without stealing the physical mouse cursor.
   - When pixel clicks or hotkeys are required, chain multiple steps in one round-trip with
     `deskpeer_batch_actions`, or pass `after_screenshot_ms` on click/type/press tools.
3. **Eliminate blind sleep loops with `deskpeer_wait_for` and `diff_only` screenshots**:
   - `deskpeer_wait_for(mode="ui_node"|"ocr_text"|"screen_change"|"screen_stable", ...)` waits
     intelligently on the remote host until a control/text appears or UI finishes settling (set
     `return_screenshot: true` to attach the final image).
   - `deskpeer_screenshot(diff_only=true)` compares against the previous frame on the same monitor:
     returns metadata-only (`changed: false`, zero image tokens) when unchanged, or auto-crops to
     the changed bounding box when `< 65%` changed.
   - Use `crop_x/y/w/h` for native 1:1 pixel zoom and `draw_cursor: true` to verify exact pointer
     placement. Convert crop-local clicks with `px = crop_x + local_px`, `py = crop_y + local_py`.
4. **Clean up**: Call `deskpeer_disconnect(session_id=...)` when finished so the host closes the
   session banner and tears down port forwards and PTYs.

## 3. Persistent Interactive PTY Shell & Extended Filesystem Suite

- **One-shot shell**: `deskpeer_shell_exec` runs a single command and returns stdout/stderr + exit
  code.
- **Persistent interactive PTY**: Use `deskpeer_shell_start` -> `deskpeer_shell_write` (supports
  `input`, `send_enter`, `signal: "ctrl_c"|"ctrl_d"|"ctrl_z"`, and resize) -> `deskpeer_shell_read`
  (incremental unread delta or `from_start: true`) -> `deskpeer_shell_close` for interactive SSH,
  Python/Node REPLs, confirmation prompts, or tailing dev servers.
- **Extended remote filesystem**:
  - `deskpeer_files_stat`: metadata + SHA-256 hash (files ≤ 16 MiB).
  - `deskpeer_files_search`: bounded recursive search by substring or glob (`*.go`, `config`).
  - `deskpeer_files_move`: move across directories (`new_path`) or rename (`new_name`) without
    overwriting existing targets.
  - `deskpeer_files_patch`: atomic in-place search-and-replace on UTF-8 text files (≤ 2 MiB)
    without downloading and re-uploading the whole file.
  - `deskpeer_files_delete`: **requires explicit `confirm: true`**, blocks roots/home/OS system
    dirs, honors host `AllowDestructiveFS`, and defaults to OS Trash / Recycle Bin (`use_trash: true`).

## 4. Parallel Multi-Machine Jobs, Port Forwarding, Agents & Android ADB

- **Async background jobs**: Launch long builds, test suites, or remote AI Agent turns across
  several machines in parallel with `deskpeer_job_start(kind="shell_exec"|"agent_run", ...)`,
  inspect or wait with `deskpeer_job_status(job_id=..., wait_ms=...)` (or `deskpeer://jobs`), and
  abort via `deskpeer_job_cancel`.
- **Encrypted TCP port forwarding**: `deskpeer_port_forward_start(remote_port=..., local_port=0)`
  exposes remote databases, SSH, or internal APIs on local `127.0.0.1:<local_port>`. Manage with
  `deskpeer_port_forward_list` and `deskpeer_port_forward_stop`.
- **Wake-on-LAN & Remote AI Agents**: Wake offline PCs with `deskpeer_wake_device`. Discover and
  delegate coding tasks to remote AI Agents via `deskpeer_agent_list` + `deskpeer_agent_run`.
- **Android ADB / UI-Automator Host Bridge**: When an Android phone/emulator is connected to the
  remote host via USB or wireless ADB, inspect devices via `deskpeer_mobile_list`, view screens via
  `deskpeer_mobile_screenshot`, inspect redacted UI trees via `deskpeer_mobile_ui_tree`, and run
  `tap`, `swipe`, `type`, `key`, `launch_app`, or `shell` via `deskpeer_mobile_action`.

## 5. Safety, App Guardrails & Audit Rules

- **Respect host AI App Guardrails**: Hosts enforce a configurable sensitive-app blacklist (e.g.
  password managers, WeChat/Alipay/Telegram, crypto wallets/banks) or strict whitelist mode (read
  `deskpeer://guardrails` and `deskpeer://audit`). If an operation fails with `policy_blocked`,
  never attempt to bypass it — inform the user immediately.
- **Never bypass host consent**: If a host rejects a connection or requires manual approval/PIN,
  report plainly and ask the user to approve or supply the PIN.
- **Confirm destructive actions**: Ask the user before deleting important files (`confirm: true`),
  rebooting/shutting down, changing firewall/system settings, or sending external messages.
- **Never expose secrets**: Do not echo unattended PINs, passwords, API keys, or private tokens.
- **Respect `--readonly` mode**: In read-only mode, only inspection tools (`list_*`, `ui_tree`,
  `ocr`, `wait_for`, `screenshot`, `shell_read`, `files_list/stat/search/download`, `clipboard_get`,
  `agent_list`, `job_status`, `port_forward_list`, `mobile_list/screenshot/ui_tree`) are allowed.

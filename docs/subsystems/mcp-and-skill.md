# DeskPeer MCP Server 与官方 Agent Skill

## 职责与边界

- 负责：
  - 将 DeskPeer 的端到端加密远程控制能力作为标准 **Model Context Protocol (MCP) JSON-RPC 2.0 over stdio** 工具服务暴露给外部 AI 客户端（Claude Code、OpenAI Codex、Antigravity、Cursor、Gemini CLI、OpenCode 等），支持单会话多通道（`desktop` / `omni`）并发承载：
    - **高精度 Computer Use**：OS 顶层窗口列举与聚焦唤醒（`deskpeer_list_windows`、`deskpeer_focus_window`）、原生无障碍 UI 控件树提取（`deskpeer_ui_tree`，返回精确像素 `center_x`/`center_y`）、支持原生 1:1 局部裁剪（`crop_x/y/w/h`）与光标准星（`draw_cursor`）的按需 JPEG 截屏（`deskpeer_screenshot`）、单往返多步批量执行与动作后自动回传截图（`deskpeer_batch_actions`、`after_screenshot_ms`）、多屏切换、键鼠与剪贴板读写，以及建连时按需开启被控端隐私黑屏（`privacy_curtain`）与虚拟显示器（`virtual_display`）；
    - **远程 Shell、文件、AI Agent 与加密端口转发**：跨平台 PTY 命令执行（`deskpeer_shell_exec`）、远端目录浏览与上传下载（`deskpeer_files_*`）、跨机委派 14+ 种 AI Agent（`deskpeer_agent_*`）、端到端加密本地 `127.0.0.1` TCP 端口转发隧道（`deskpeer_port_forward_start/list/stop`，基于 `internal/portforward.Mux`）以及跨公网 Wake-on-LAN（`deskpeer_wake_device`）。
  - 所有会话级工具支持省略 `session_id` 并通过 `device_id` / `device_name` 自动复用已打开的兼容会话（或在同账号/受信任免 PIN 且目标唯一时自动建连）。
  - 提供官方嵌入式 Agent Skill（`skills/deskpeer/SKILL.md` / `internal/mcpsrv/skill_deskpeer.md`，字节级完全一致）与无损安装器（桌面端 **设置 → AI Agent** 或 CLI `--mcp-install` / `deskpeer-agent mcp install`），支持 `--readonly`、`--allow-devices` 与防自控环路（`--allow-self`）；在 Windows（用户 `HKCU\Environment\Path`）/ macOS（`/opt/homebrew/bin`、`/usr/local/bin`、`~/.local/bin` 软链）/ Linux（`~/.local/bin`、`/usr/local/bin` 软链）自动注册跨平台 `deskpeer` CLI 命令，优先输出跨系统通用的 `deskpeer --mcp` 配置；内置 **Magpie**（`~/.config/magpie/library.json`）客户端支持、托管客户端感知（`ManagedBy: "magpie"`，禁用重复直装且一键全装自动跳过）及启动期跨系统路径自愈（保留 Magpie `shared` 本机覆写语义防止破坏尚未升级的对端 WebDAV 同步）。
- 不负责：
  - 不托管或代理第三方大模型 API Key，也不启动任何图形界面/WebView（`internal/mcpsrv` 零 MyGo/purego 依赖，静态 Linux `deskpeer-agent` 同样可用）。
  - 不绕过 DeskPeer 既有的账号信任、Ed25519 身份绑定、权限审批、宿主端口转发策略（`host-policy.json`）与 `permissions.Screen` / `Mouse` / `Keyboard` 门禁。

## 真源

- MCP 服务端、会话池与工具调度：
  - `internal/mcpsrv/server.go`（JSON-RPC 2.0 stdio 服务：`initialize`、`tools/list`、`tools/call`、`resources/list`、`resources/read`）
  - `internal/mcpsrv/types.go`、`internal/mcpsrv/tools_schema.go`、`internal/mcpsrv/tools_exec.go`（28 个 MCP 工具 + 3 个只读资源 `deskpeer://devices`、`deskpeer://sessions`、`deskpeer://skill`）
  - `internal/mcpsrv/auth.go`（独立会话凭据 `mcp-session.json`、身份 `mcp-identity.json` 与设备注册 `mcp-device.json`）
  - `internal/mcpsrv/sessions.go`、`internal/mcpsrv/sessions_ops.go`、`internal/mcpsrv/sessions_power.go`（Pion WebRTC 多通道连接池、`resolveOrReuseSession` 自动复用/建连、窗口与 UI 树控制 RPC、批量动作引擎、截图裁剪坐标保护、`portforward.Mux` 本地 `127.0.0.1` 隧道生命周期管理）
  - `internal/mcpsrv/installer.go`、`internal/mcpsrv/installer_formats.go`、`internal/mcpsrv/installer_magpie.go`、`internal/mcpsrv/installer_selfheal.go`、`internal/mcpsrv/path_cli*.go`、`internal/mcpsrv/cli.go`（14 大 AI 客户端含 Magpie 配置与 Skill 无损安装/卸载/托管感知/跨系统路径诊断、全平台 `deskpeer` PATH 注册及启动路径漂移自愈）
  - `skills/deskpeer/SKILL.md` & `internal/mcpsrv/skill_deskpeer.md`（官方 Agent Skill，随二进制 `//go:embed` 内嵌，单测强制字节一致）
- 入口与宿主机协同：
  - 桌面端入口：`cmd/deskpeer/main.go`（`--mcp`、`--mcp-login`、`--mcp-install`、`--mcp-uninstall`、`--mcp-status`、`--mcp-path-sync`、`--mcp-path-remove`）与设置卡片 `cmd/deskpeer/settings_mcp*.go`、`cmd/deskpeer/ui_n4/settings/panels_mcp_ai_agent.go`
  - 无头被控端入口：`internal/agentapp/main.go`（`deskpeer-agent mcp|mcp-login|mcp-install|mcp-uninstall|mcp-status|mcp-path-sync|mcp-path-remove`，均兼容 `--mcp*` 别名）
  - 宿主机按需截屏、窗口/UI 控件树与黑屏/虚拟屏控制 RPC：`internal/protocol/{datachannel,uiauto}.go`、`internal/agentapp/control_screenshot.go`、`internal/agentapp/control_uiauto.go`、`internal/uiauto/`

## 运行时路径

```text
外部 AI 客户端 (Claude Code / Codex / Antigravity / Cursor / Gemini CLI / OpenCode)
  ├─ 读取官方 Skill (skills/deskpeer/SKILL.md)
  └─ stdio JSON-RPC 2.0 -> `DeskPeer --mcp` 或 `deskpeer-agent mcp`
       ├─ internal/mcpsrv/auth.go (独立 mcp-session.json，绝不轮换桌面端单次 refresh_token)
       ├─ resolveOrReuseSession (按 session_id 或 device_id/device_name 复用多通道会话 / 免 PIN 自动建连)
       └─ Pion WebRTC (P2P 优先 / TURN 兜底，DTLS-SRTP 端到端加密)
            ├─ control DC      -> 按需截屏 (1:1 crop + draw_cursor)、窗口列举/聚焦、UI 无障碍控件树、privacy_curtain / virtual_display
            ├─ input DC        -> 归一化坐标鼠标/拖拽/滚轮/按键/文本输入、deskpeer_batch_actions 顺序批处理
            ├─ clipboard DC    -> 剪贴板读写
            ├─ fs / files DC   -> 远端目录浏览 / 上传 / 下载 / 新建目录
            ├─ terminal DC     -> 远程 PTY Shell 执行（可在 desktop/omni 或 shell 会话直接调用）
            ├─ agent DC        -> 跨机委派内置或自定义 AI Agent（可在 desktop/omni 或 agent 会话直接调用）
            └─ port-forward DC -> internal/portforward.Mux 本地 127.0.0.1:<port> 加密 TCP 隧道（断开会话自动回收监听）
```

## 状态与不变量

- **会话令牌隔离（`L-070`）**：
  - `deskpeer-server` 的 refresh token 为单次消费轮换机制。`internal/mcpsrv/auth.go` 首次无 `mcp-session.json` 时使用桌面端当前 access token 调用 `IssueAgentSessionWithToken` 签发独立令牌对并写入 `mcp-session.json`（`0600`），绝不抢占桌面端 `session.json` 的 refresh token。
- **最小权限与只读护栏**：
  - `--readonly` 模式在 `tools_exec.go` 入口拦截全部写操作工具（含新增的 `deskpeer_focus_window`、`deskpeer_batch_actions`、`deskpeer_port_forward_start`、`deskpeer_port_forward_stop` 以及全部键鼠/系统动作/剪贴板写/Shell/文件写/WoL/AI Agent 执行），并强制 `deskpeer_connect` 以 `ViewOnly: true`（禁用 `privacy_curtain` / `virtual_display`）建连；仅放行 `list_devices`、`list_sessions`、`list_windows`、`ui_tree`、`screenshot`、`clipboard_get`、`files_list`、`files_download`、`agent_list`、`port_forward_list` 等只读检查工具。
  - 默认禁止 MCP 控制本机自身（比对本机 target device ID 防止递归 GUI 自控环路），仅在显式传入 `--allow-self` 时放开；`--allow-devices` 限制可访问设备白名单。
- **局部裁剪不污染全屏坐标基准**：
  - 当 `deskpeer_screenshot` 携带 `crop_w > 0 && crop_h > 0` 时，会话层保持全屏显示器像素尺寸作为 `(px, py)` 归一化基准（绝不用局部裁剪宽高覆盖 `lastShotWidth`/`lastShotHeight`），并在返回元数据中显式标注 `crop_offset_note`，保证 `(crop_x + local_px, crop_y + local_py)` 精确命中目标控件。
- **端口转发仅绑定本机回环并随会话自动销毁**：
  - `deskpeer_port_forward_start` 固定监听控制端 `127.0.0.1:<local_port>`（`0` 时预绑定无竞态分配临时空闲端口后移交 `portforward.Mux`），绝不向局域网裸露 `0.0.0.0`；会话 `Disconnect`、WebRTC 断连或 MCP 进程退出时调用 `closePortForward()` 同步关闭全部本地 TCP `net.Listener` 与活跃流。
- **无静态 UI 污染**：
  - `internal/mcpsrv` 不得导入 `mygo`、`purego` 或 `cmd/deskpeer`，由 `internal/repoguard` 的 `TestStandaloneLinuxAgentDepsExcludeMyGoAndPurego` 强制守护。

## 失败语义

- **未登录 / 令牌失效 / 需 PIN 或人工审批**：返回清晰的 `isError: true` 文本指引；对需要无人值守 PIN 或外部审批的目标设备，`resolveOrReuseSession` 拒绝静默无参直连并提示显式调用 `deskpeer_connect`。
- **批量动作中途报错**：`deskpeer_batch_actions` 严格按序执行并在首个失败步骤立即中止（Early-Stop），返回已完成步数 `completed_steps`、`failed_index`、各步明细与已采集截图，避免在错误界面上盲点后续动作。
- **端口冲突 / 宿主策略禁用**：本地端口已被占用或宿主机关闭端口转发策略时，`deskpeer_port_forward_start` 立即回滚规则并返回绑定/策略错误，不残留僵尸规则。

## 验证

```bash
# MCP 服务端、只读门禁、批量动作、设备名会话复用与 portforward.Mux 环回单测（含竞态检测）
go test -race -v -count=1 ./internal/mcpsrv

# 被控端截屏裁剪/光标准星与窗口/UI 控件树 RPC 单测
go test -v -count=1 ./internal/uiauto ./internal/agentapp

# 仓库契约与静态 Linux Agent 无 purego/mygo 依赖门禁
go test -count=1 ./internal/repoguard
```

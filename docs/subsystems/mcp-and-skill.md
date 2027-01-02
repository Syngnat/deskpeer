# DeskPeer MCP Server 与官方 Agent Skill

## 职责与边界

- 负责：
  - 将 DeskPeer 的端到端加密远程控制能力作为标准 **Model Context Protocol (MCP) JSON-RPC 2.0 over stdio** 工具服务暴露给外部 AI 客户端（Claude Code、OpenAI Codex、Antigravity、Cursor、Gemini CLI、OpenCode 等），支持单会话多通道（`desktop` / `omni`）并发承载：
    - **高精度 Computer Use**：OS 顶层窗口列举与聚焦唤醒（`deskpeer_list_windows`、`deskpeer_focus_window`）、原生无障碍 UI 控件树提取（`deskpeer_ui_tree`）、支持原生 1:1 局部裁剪（`crop_x/y/w/h`）与光标准星（`draw_cursor`）的按需 JPEG 截屏（`deskpeer_screenshot`）、单往返多步批量执行与动作后自动回传截图（`deskpeer_batch_actions`）、多屏切换、键鼠与剪贴板读写，以及建连时按需开启隐私黑屏（`privacy_curtain`）与虚拟显示器（`virtual_display`）；
    - **远程 Shell、文件、AI Agent 与加密端口转发**：跨平台 PTY 命令执行（`deskpeer_shell_exec`）、远端目录浏览与上传下载（`deskpeer_files_*`）、跨机委派 14+ 种 AI Agent（`deskpeer_agent_list` / `deskpeer_agent_run`）、端到端加密本地 `127.0.0.1` TCP 端口转发隧道（`deskpeer_port_forward_start/list/stop`）以及跨公网 Wake-on-LAN（`deskpeer_wake_device`）。
  - **跨机 AI Agent 编排与后台长任务（`deskpeer_agent_list` / `deskpeer_agent_run`）**：
    - `deskpeer_agent_list` 每次显式调用均向远端发送 `Refresh: true` 实时拉取最新可用 Agent、白名单根目录与活跃后台任务，遇 `AgentMsgError` 立即唤醒返回错误而不空等超时；
    - `deskpeer_agent_run` 统一规整 `permission_mode` 为三档标准值 `'ask' | 'approve-for-me' | 'full-access'`（保留只读 `'plan'` / `'read-only'` 并兼容旧别名 `'auto_edit' -> 'approve-for-me'`、`'yolo' -> 'full-access'`）；
    - 无头交互守卫：流式运行收到 `approval_request` 时，仅在当前 `permission_mode` 与风险等级允许自动放行时回传 `allow_once` 审批决策，否则立即回传 `deny` + 取消指令并快速返回可操作错误提示（收到 `question_request` 同样立即回传取消并快速失败，绝不挂死等待人工弹窗）；
    - 后台任务模式与断连续接：支持 `background: true` 在远端任务完成启动/`session_init` 后立即返回 `task_id` 与 `remote_session_id`（突破单次 MCP 调用 `600s` 上限），支持传入 `task_id`（省略 `prompt`）通过 `task_list` + `task_subscribe` 查询状态并收集缓冲回放输出，支持 `cancel: true` 按 `task_id` / `run_id` / `remote_session_id` 取消远端任务；当对已有活跃号主任务的 `remote_session_id` 发起同步调用触发 `run_already_active` 时，自动切换为 `task_subscribe(since_seq=0)` 无缝续接回放与实时流。
  - 所有会话级工具支持省略 `session_id` 并通过 `device_id` / `device_name` 自动复用已打开且满足对应通道权限（含 `permissions.AgentCLI`）的兼容会话；提供官方嵌入式 Agent Skill（`skills/deskpeer/SKILL.md` / `internal/mcpsrv/skill_deskpeer.md`，字节级一致）与 14 大客户端无损安装器（含 Magpie 托管感知与跨系统路径自愈）。
- 不负责：
  - 不托管或代理第三方大模型 API Key，也不启动任何图形界面/WebView（`internal/mcpsrv` 零 MyGo/purego 依赖，静态 Linux `deskpeer-agent` 同样可用）。
  - 不绕过 DeskPeer 既有的账号信任、Ed25519 身份绑定、权限审批、宿主 AI Agent 策略（`isOwnerSession()` 边界）、宿主端口转发策略（`host-policy.json`）与 `permissions.*` 门禁。

## 真源

- MCP 服务端、会话池与工具调度：
  - `internal/mcpsrv/server.go`（JSON-RPC 2.0 stdio 服务：`initialize`、`tools/list`、`tools/call`、`resources/list`、`resources/read`）
  - `internal/mcpsrv/types.go`、`internal/mcpsrv/tools_schema.go`、`internal/mcpsrv/tools_exec.go`
  - `internal/mcpsrv/auth.go`（独立凭据 `mcp-session.json`、身份 `mcp-identity.json` 与设备注册 `mcp-device.json`）
  - `internal/mcpsrv/sessions.go`、`internal/mcpsrv/sessions_ops.go`、`internal/mcpsrv/sessions_power.go`（Pion WebRTC 多通道连接池、`isCompatibleFor` 权限校验、Agent 流式收集器与 `task_subscribe` 后台任务桥接、`portforward.Mux` 隧道管理）
  - `internal/mcpsrv/installer*.go`、`internal/mcpsrv/path_cli*.go`、`internal/mcpsrv/cli.go`、`skills/deskpeer/SKILL.md` & `internal/mcpsrv/skill_deskpeer.md`
- 入口与宿主机协同：
  - 桌面端入口：`cmd/deskpeer/main.go`（`--mcp*`）与设置卡片 `cmd/deskpeer/settings_mcp*.go`、`cmd/deskpeer/ui_n4/settings/panels_mcp_*.go`
  - 无头被控端入口：`internal/agentapp/main.go`（`deskpeer-agent mcp*`）与控制 RPC `internal/agentapp/control_screenshot.go`、`internal/agentapp/control_uiauto.go`、`internal/agentapp/agent_cli_*.go`

## 运行时路径

```text
外部 AI 客户端 (Claude Code / Codex / Antigravity / Cursor / Gemini CLI / OpenCode)
  ├─ 读取官方 Skill (skills/deskpeer/SKILL.md)
  └─ stdio JSON-RPC 2.0 -> `DeskPeer --mcp` 或 `deskpeer-agent mcp`
       ├─ internal/mcpsrv/auth.go (独立 mcp-session.json，绝不轮换桌面端单次 refresh_token)
       ├─ resolveOrReuseSession (校验 permissions.* 复用兼容会话 / 免 PIN 自动建连)
       └─ Pion WebRTC (P2P 优先 / TURN 兜底，DTLS-SRTP 端到端加密)
            ├─ control / input / clipboard / fs / files / terminal / port-forward DC
            └─ agent DC (protocol.MarshalAgentMessage 严格分帧校验)
                 ├─ deskpeer_agent_list -> catalog(refresh=true)
                 └─ deskpeer_agent_run  -> run (同步流 / background=true 立即返回 task_id)
                                        -> task_list + task_subscribe (断连自动续接 / task_id 状态与回放轮询)
                                        -> approval_decision / question_answer / task_cancel
```

## 状态与不变量

- **会话令牌隔离（`L-070`）**：首次无 `mcp-session.json` 时使用桌面端当前 access token 调用 `IssueAgentSessionWithToken` 签发独立令牌对写入 `mcp-session.json`（`0600`），绝不消费桌面端 `session.json` 的单次 refresh token。
- **最小权限、通道门禁与只读护栏**：
  - `--readonly` 模式在 `tools_exec.go` 入口拦截全部写操作工具并强制 `ViewOnly: true` 建连；`isCompatibleFor(SessionKindAgent)` 在宿主机已下发权限时强校验 `permissions.AgentCLI == true`。
  - 默认禁止 MCP 控制本机自身（仅 `--allow-self` 放开）；`--allow-devices` 限制可访问设备白名单。
- **局部裁剪不污染全屏坐标基准**：`deskpeer_screenshot` 局部裁剪保持全屏显示器像素尺寸作为 `(px, py)` 归一化基准，避免污染后续点击坐标。
- **Agent 帧合法性与 UTF-8 截断安全**：`sendAgentMsg` 统一经 `protocol.MarshalAgentMessage` 校验分帧上限；工具状态/摘要/思考文本截断（`truncateText`）严格对齐 UTF-8 rune 边界，绝不切碎多字节字符。
- **无静态 UI 污染**：`internal/mcpsrv` 不导入 `mygo`、`purego` 或 `cmd/deskpeer`，由 `TestStandaloneLinuxAgentDepsExcludeMyGoAndPurego` 守护。

## 失败语义

- **Agent 终态与交互阻断**：`turn_done` 携带非空 `error`、`status == "cancelled"|"error"|"failed"` 或 `exit_code != 0` 时均作为错误返回，绝不伪报 `"ok": true`；无头模式下无法自动批准的审批请求或交互提问在回传拒绝/取消后立即失败返回，不阻塞至 `180–600s` 超时。
- **批量动作与端口转发**：`deskpeer_batch_actions` 首个失败步骤立即 Early-Stop；`deskpeer_port_forward_start` 固定监听 `127.0.0.1` 并在冲突/断连时自动回收本地监听与流。

## 验证

```bash
CGO_ENABLED=1 go test -race -count=1 ./internal/mcpsrv
CGO_ENABLED=1 go test -race -count=1 -run "Test.*(Agent|Omni)" ./internal/agentapp ./internal/mcpsrv
go test -count=1 ./internal/repoguard
```

# DeskPeer MCP Server 与官方 Agent Skill

## 职责与边界

- 负责：
  - 将 DeskPeer 的端到端加密远程控制能力作为标准 **Model Context Protocol (MCP) JSON-RPC 2.0 over stdio** 工具服务暴露给外部 AI 客户端（Claude Code、OpenAI Codex、Antigravity、Cursor、Gemini CLI、OpenCode 等），支持单会话多通道（`desktop` / `omni`）并发承载：
    - **高精度 Computer Use**：OS 顶层窗口列举与聚焦唤醒（`deskpeer_list_windows`、`deskpeer_focus_window`）、跨屏移窗（`deskpeer_move_window_to_monitor`）、原生无障碍 UI 控件树与后台语义动作（`deskpeer_ui_tree`、`deskpeer_ui_action`）、系统原生 OCR（`deskpeer_ocr`）、零猜测智能等待（`deskpeer_wait_for`）、支持局部裁剪/准星/增量差异的 JPEG 截屏（`deskpeer_screenshot`）、批量动作（`deskpeer_batch_actions`）、键鼠剪贴板，以及按需开启隐私黑屏与虚拟显示器；
    - **远程 Shell、文件、AI Agent / Crew 与加密端口转发**：单次与持久交互式 PTY（`deskpeer_shell_exec`、`deskpeer_shell_start/write/read/close`）、远端文件管理与原子补丁/回收站删除（`deskpeer_files_*`）、跨机异步作业池（`deskpeer_job_*`）、宿主 ADB Android 控制（`deskpeer_mobile_*`）、跨机委派 14+ 种 AI Agent 与多智能体 Crew 编排（`deskpeer_agent_list` / `deskpeer_agent_run`）、加密 `127.0.0.1` TCP 端口转发（`deskpeer_port_forward_*`）及跨公网 Wake-on-LAN（`deskpeer_wake_device`）。
  - **跨机 AI Agent 编排、Agent Crew 智脑协同与后台长任务（`deskpeer_agent_list` / `deskpeer_agent_run`）**：
    - `deskpeer_agent_list` 每次显式调用均发送 `Refresh: true` 实时拉取最新可用 Agent、白名单根目录、活跃后台任务及活跃 Crew Run（`supports_crew` / `active_crews`），遇 `AgentMsgError` 立即返回错误；
    - `deskpeer_agent_run` 规整 `permission_mode` 为 `'ask' | 'approve-for-me' | 'full-access'`（兼容 `'plan'` / `'read-only'` 及旧别名 `'auto_edit'` / `'yolo'`），对单 Agent 运行与 `crew_mode: true` 多智能体编排共享无头审批守卫（仅在当前 `permission_mode` 与风险等级允许时自动回传 `allow_once`，否则对阻塞审批/人工提问/决策门禁快速返回含 `crew_id`/`task_id` 的可操作错误提示，绝不挂死超时）；
    - **Agent Crew 模式（`crew_mode: true`）**：支持可选 `allowed_agents`（Worker 团队池）与 `max_parallel`（`1..6`），向远端号主宿主机下发 `crew_start` 并实时跟踪 `crew_snapshot`；支持 `background: true` 在 Crew 启动后立即返回 `crew_id`（同时映射 `task_id`），支持省略 `prompt` 传入 `crew_id` 或 `task_id` 经 `crew_list` + 实时快照轮询 DAG 进度、Worker 状态与三方预集成合并统计（`ready_to_apply`），并支持 `cancel: true` 下发 `crew_action = "cancel"` 终止远端 Crew Run；
    - 单 Agent 后台任务与断连续接：支持 `background: true` 返回 `task_id` 与 `remote_session_id`，支持 `task_id` 状态与缓冲回放轮询，以及 `run_already_active` 时自动切换 `task_subscribe(since_seq=0)` 无缝续接。
  - 所有会话级工具支持省略 `session_id` 并通过 `device_id` / `device_name` 自动复用兼容会话；提供官方嵌入式 Agent Skill（`skills/deskpeer/SKILL.md` / `internal/mcpsrv/skill_deskpeer.md`）与 14 大客户端无损安装器。
- 不负责：
  - 不托管或代理第三方大模型 API Key，也不启动任何图形界面/WebView（`internal/mcpsrv` 零 MyGo/purego 依赖，静态 Linux `deskpeer-agent` 同样可用）。
  - 不绕过 DeskPeer 既有的账号信任、Ed25519 身份绑定、权限审批、宿主 AI Agent 策略（包括 Crew 的 `isOwnerSession()` 号主专属边界）、宿主端口转发策略与 `permissions.*` 门禁。

## 真源

- MCP 服务端、会话池与工具调度：
  - `internal/mcpsrv/server.go`、`internal/mcpsrv/types.go`、`internal/mcpsrv/tools_schema.go`、`internal/mcpsrv/tools_exec.go`
  - `internal/mcpsrv/auth.go`（独立凭据 `mcp-session.json`、身份 `mcp-identity.json` 与设备注册 `mcp-device.json`）
  - `internal/mcpsrv/sessions.go`、`internal/mcpsrv/sessions_ops.go`、`internal/mcpsrv/sessions_crew.go`、`internal/mcpsrv/sessions_power.go`、`internal/mcpsrv/sessions_p2.go`、`internal/mcpsrv/jobs.go`
  - `internal/mcpsrv/installer*.go`、`internal/mcpsrv/path_cli*.go`、`internal/mcpsrv/cli.go`、`skills/deskpeer/SKILL.md` & `internal/mcpsrv/skill_deskpeer.md`
- 入口与宿主机协同：
  - 桌面端入口：`cmd/deskpeer/main.go`（`--mcp*`）与设置卡片 `cmd/deskpeer/settings_mcp*.go`、`cmd/deskpeer/ui_n4/settings/panels_mcp_*.go`
  - 无头被控端入口：`internal/agentapp/main.go`（`deskpeer-agent mcp*`）与控制/Agent/Crew RPC `internal/agentapp/{control_*,agent_cli_*}.go`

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
                 └─ deskpeer_agent_run  ├─ 单 Agent: run / task_list + task_subscribe / task_cancel
                                        └─ Crew 模式: crew_start / crew_snapshot / crew_list / crew_action(cancel)
```

## 状态与不变量

- **会话令牌隔离（`L-070`）**：首次无 `mcp-session.json` 时使用桌面端当前 access token 调用 `IssueAgentSessionWithToken` 签发独立令牌对写入 `mcp-session.json`（`0600`），绝不消费桌面端 `session.json` 的单次 refresh token。
- **最小权限、通道门禁与只读护栏**：
  - `--readonly` 模式在 `tools_exec.go` 入口拦截全部写操作工具（含 `deskpeer_agent_run`）并强制 `ViewOnly: true` 建连；`isCompatibleFor(SessionKindAgent)` 强校验 `permissions.AgentCLI == true`。
  - 默认禁止 MCP 控制本机自身（仅 `--allow-self` 放开）；`--allow-devices` 限制可访问设备白名单。
- **局部裁剪不污染全屏坐标基准**：`deskpeer_screenshot` 局部裁剪保持全屏显示器像素尺寸作为 `(px, py)` 归一化基准。
- **Agent 帧合法性与无静态 UI 污染**：`sendAgentMsg` 统一经 `protocol.MarshalAgentMessage` 校验分帧上限；`internal/mcpsrv` 零 `mygo`/`purego`/`cmd/deskpeer` 依赖，由 `TestStandaloneLinuxAgentDepsExcludeMyGoAndPurego` 守护。

## 失败语义

- **Agent / Crew 终态与交互阻断**：单 Agent `turn_done` 失败或 Crew 进入 `failed`/`cancelled` 均返回错误，绝不伪报 `"ok": true`；同步无头调用期间遇到开放的人类决策门禁（`needs_you`）或无法自动放行的 Worker 工具审批/提问时立即返回明确错误与 `crew_id`，不阻塞至 `180–600s` 超时。
- **批量动作与端口转发**：`deskpeer_batch_actions` 首个失败步骤立即 Early-Stop；`deskpeer_port_forward_start` 固定监听 `127.0.0.1` 并在断连时自动回收。

## 验证

```bash
CGO_ENABLED=1 go test -race -count=1 ./internal/mcpsrv
CGO_ENABLED=1 go test -race -count=1 -run "Test.*(Agent|Crew|Orch|Omni)" ./internal/agentapp ./internal/mcpsrv
go test -count=1 ./internal/repoguard
```

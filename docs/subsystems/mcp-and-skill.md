# DeskPeer MCP Server 与官方 Agent Skill

## 职责与边界

- 负责：
  - 将 DeskPeer 的端到端加密远程控制能力作为标准 **Model Context Protocol (MCP) JSON-RPC 2.0 over stdio** 工具服务暴露给外部 AI 客户端（Claude Code、OpenAI Codex、Antigravity、Cursor、Gemini CLI、OpenCode 等），使任何支持 MCP 的 AI 能够安全地执行跨设备 **Computer Use**（桌面截屏、键鼠点击/拖拽/滚轮、文本输入与组合键、多屏切换、剪贴板读写）、远程 Shell 命令执行、远端文件浏览/上传/下载/建目录、跨公网 Wake-on-LAN 以及跨机委派远程 AI Agent。
  - 提供官方嵌入式 Agent Skill（`skills/deskpeer/SKILL.md` / `internal/mcpsrv/skill_deskpeer.md`）与一键无损安装器（桌面端 **设置 → AI Agent** 或命令行 `DeskPeer --mcp-install` / `deskpeer-agent mcp install`），自动为检测到的 AI 客户端写入 `mcpServers.deskpeer`（保留原有其他配置）与官方 Skill，支持 `--readonly` 只读模式、设备白名单（`--allow-devices`）与自控防护（`--allow-self`）。
  - 提供被控端权限受控的按需截屏控制 RPC（`ControlScreenshotRequest` / `ControlScreenshotChunk` / `ControlScreenshotError`），在 WebRTC `control` DataChannel 上分片回传 JPEG 图像，零视频轨编解码开销。
- 不负责：
  - 不托管或代理第三方大模型 API Key，也不启动任何图形界面/WebView（`internal/mcpsrv` 零 MyGo/purego 依赖，静态 Linux `deskpeer-agent` 同样可用）。
  - 不绕过 DeskPeer 既有的账号信任、Ed25519 身份绑定、权限审批与 `permissions.Screen` 门禁。

## 真源

- MCP 服务端、认证与安装器：
  - `internal/mcpsrv/server.go`（JSON-RPC 2.0 stdio 服务：`initialize`、`tools/list`、`tools/call`、`resources/list`、`resources/read`）
  - `internal/mcpsrv/tools_schema.go`、`internal/mcpsrv/tools_exec.go`（21 个 MCP 工具 + 3 个只读资源 `deskpeer://devices`、`deskpeer://sessions`、`deskpeer://skill`）
  - `internal/mcpsrv/auth.go`（独立会话凭据 `mcp-session.json`、身份 `mcp-identity.json` 与设备注册 `mcp-device.json`）
  - `internal/mcpsrv/sessions.go`、`internal/mcpsrv/sessions_ops.go`（Pion WebRTC 连接池、截图重组、输入/剪贴板/Shell/文件/AI Agent 会话复用）
  - `internal/mcpsrv/installer.go`、`internal/mcpsrv/cli.go`（6 大 AI 客户端配置与 Skill 无损安装/卸载/状态探测）
  - `skills/deskpeer/SKILL.md` & `internal/mcpsrv/skill_deskpeer.md`（官方 Agent Skill，随二进制 `//go:embed` 内嵌）
- 入口与 UI：
  - 桌面端入口：`cmd/deskpeer/main.go`（`--mcp`、`--mcp-login`、`--mcp-install`、`--mcp-uninstall`、`--mcp-status`）
  - 无头被控端入口：`internal/agentapp/main.go`（`deskpeer-agent mcp [login|install|uninstall|status]`）
  - 桌面端一键配置卡片：`cmd/deskpeer/settings_mcp.go`、`cmd/deskpeer/settings_mcp_view.go`、`cmd/deskpeer/ui_n4/settings/panels_mcp_ai_agent.go`
- 宿主机按需截屏 RPC：
  - 协议：`internal/protocol/datachannel.go`（`ControlScreenshotRequest` / `ControlScreenshotChunk` / `ControlScreenshotError`）
  - 宿主机处理：`internal/agentapp/control_screenshot.go`（`handleControlScreenshotRequest`）

## 运行时路径

```text
外部 AI 客户端 (Claude Code / Codex / Antigravity / Cursor / Gemini CLI / OpenCode)
  ├─ 读取官方 Skill (skills/deskpeer/SKILL.md)
  └─ stdio JSON-RPC 2.0 -> `DeskPeer --mcp` 或 `deskpeer-agent mcp`
       ├─ internal/mcpsrv/auth.go (独立 mcp-session.json，绝不轮换桌面端单次 refresh_token)
       ├─ deskpeer-server (REST 设备列表 / WoL / WebSocket 信令协商)
       └─ Pion WebRTC (P2P 优先 / TURN 兜底，DTLS-SRTP 端到端加密)
            ├─ control DC -> control_screenshot.go (permissions.Screen 门禁 -> 32 KiB 分片 JPEG)
            ├─ input DC   -> internal/input (归一化坐标鼠标/拖拽/滚轮/按键/文本输入)
            ├─ clipboard DC -> 剪贴板读写
            ├─ files DC   -> 远端目录浏览 / 上传 / 下载 / 新建目录
            ├─ terminal DC -> 远程 Shell 执行（无视频轨）
            └─ agent DC   -> 跨机委派 14 种内置或自定义 AI Agent
```

## 状态与不变量

- **会话令牌隔离（`L-070`）**：
  - `deskpeer-server` 的 refresh token 为单次消费轮换机制。`internal/mcpsrv/auth.go` 绝不直接使用桌面端 `session.json` 的 refresh token 执行刷新，而是在首次无 `mcp-session.json` 时优先使用桌面端当前 access token 调用 `IssueAgentSessionWithToken` 为 MCP 签发完全独立的一对令牌并持久化到 `mcp-session.json`（权限 `0600`），避免把正在运行的桌面 GUI 踢下线。
  - 若桌面端尚未登录，可通过 `DeskPeer --mcp-login` / `deskpeer-agent mcp login` 独立登录。
- **最小权限与安全护栏**：
  - `--readonly` 模式阻止所有写操作工具（鼠标、键盘、系统操作、剪贴板写入、Shell 执行、文件上传/建目录、WoL、远程 AI Agent 执行），仅保留设备列表、会话查询、截屏与文件浏览/下载。
  - 默认禁止 MCP 控制本机自身（比对本机 target device ID 防止递归自控环路），仅在显式传入 `--allow-self` 时放开。
  - `--allow-devices=<id1,id2>` 可将 MCP 限制在指定设备白名单内。
  - 被控端 `handleControlScreenshotRequest` 严格校验 `sess.permissions.Screen`，通过 `screenshotInFlight` 防止并发截屏堆叠，分片上限 32 KiB（`L-051`），像素上限受 `MaxWidth` 与 `Quality` 约束。
- **无静态 UI 污染**：
  - `internal/mcpsrv` 不得导入 `mygo`、`purego` 或 `cmd/deskpeer`，由 `internal/repoguard` 的 `TestStandaloneLinuxAgentDepsExcludeMyGoAndPurego` 强制守护。

## 失败语义

- **未登录 / 令牌失效**：返回清晰的 JSON-RPC tool error 提示用户在桌面端登录或运行 `DeskPeer --mcp-login`，不崩溃、不破坏桌面端登录态。
- **权限拒绝 / 只读拦截 / 自控拦截**：工具调用返回 `isError: true` 与明确拒绝原因；被控端未授予 `Screen` 权限时回发 `ControlScreenshotError`。
- **连接断连 / 超时**：连接池清理失效 PeerConnection，下次调用透明重连；`desktop_screenshot` 支持 `timeout_ms` 上限并在单次请求结束释放 `screenshotInFlight`。

## 验证

```bash
# MCP 服务端、认证隔离、安装器与工具调度测试
go test -v -count=1 ./internal/mcpsrv

# 被控端截屏 RPC（真实 Pion 环回 + permissions.Screen 门禁）
go test -v -count=1 -run TestHandleControlScreenshotRequest ./internal/agentapp

# 桌面端 Settings -> AI Agent 卡片（12T + N4）与架构门禁
go test -v -count=1 -run TestSettingsAIAgentCategoryShowsMCPCardIn12TAndN4 ./cmd/deskpeer
go test -count=1 ./internal/repoguard
```

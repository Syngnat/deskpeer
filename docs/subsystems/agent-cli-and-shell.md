# 远程 AI Agent 沙箱与远程 Shell 终端

## 职责与边界

- 负责：
  - **远程 AI Agent 模式（`session_kind = "agent"`）**：无画面、无键鼠/音频/自由 Shell，经 WebRTC 可靠 `agent` DataChannel 与被控端白名单 AI Agent（14 个内置 Agent：`claude`、`codex`、`gemini`、`agy`、`dsh`、`grok`、`opencode`、`cursor`、`copilot`、`kimi`、`qwen`、`goose`、`kiro`、`aider`，以及 `custom` 支持通用 `acp` / `prompt_flag` / `pty_only` 三种模式）交互，支持：
    - 通用 JSON-RPC 2.0 ACP stdio 流式引擎（`internal/agentcli/interactive_acp.go`）、结构化行动流、工作区实时 Git Diff（`git_diff`）、单文件还原（`git_revert_file`）、完整 Git 提交闭环（`git_status` / `git_stage` / `git_commit` / `git_checkout`）、有界代码预览（`read_file`）与 `@` 模糊文件检索（`search_files`）；
    - 运行中消息队列与即时转向（Queue & Steer，轮次结束自动顺序派发或打断当前轮次抢占执行）；
    - 零配置免回宿主机：会话内远端主机 AI Agent 管理器（`manage_agent`，支持启停 Agent、增删自定义 ACP/Prompt/PTY Agent、切换外部访客策略与重新探测）及桌面端独立 **设置 → AI Agent** 分类页（含 DeskPeer MCP Server 与官方 Skill 一键安装卡片）；
    - 隔离 Git Worktree 与多 Agent 平行竞技场（`run.use_worktree`、`arena_run`、`worktree_list` / `worktree_apply` / `worktree_remove`，自动写入 `.git/info/exclude` 避免污染仓库）；
    - 脱敏工作区上下文检查器（`workspace_context`：Git 分支/状态、规范文件、Skills、斜杠命令与 **仅含名称不含密钥的 MCP 服务名**）与会话元数据管理（`session_meta_update` 置顶/重命名/删除 + 客户端 Markdown 导出）；
    - 多模态双向输入输出：分片上传暂存（`.deskpeer-attachments`）、按需宿主机屏幕快照（`host_snapshot`，同步暂存为可用附件并分片回传）及产物分片下载（`download_artifact`）；
    - 分级护盾审批（`balanced` / `safe_auto` / `strict` + `approval_request` / `approval_decision`）与无污染每轮 Git 时光机检查点（`git stash create` + 未跟踪快照清单 + `rollback_checkpoint`）；
    - 宿主机持久化后台任务引擎（`AgentTaskManager`）：断连保活、单调 `seq` 增量回放（`task_subscribe` / `since_seq`）与多任务看板（`task_list` / `task_cancel` / `task_delete`）；
    - 多 Agent 接力（`agent_handoff`）与对抗式交叉审查（`agent_cross_review` -> `review_result`）；
    - 无缝升级（`initial_cwd` / `cwd` 透传至同设备 `desktop` / `files` / `shell` 会话）。
  - **远程 Shell 模式（`session_kind = "shell"`）**：无画面、无键鼠/音频/文件传输，经 WebRTC 可靠 `terminal` DataChannel 提供交互式系统 Shell 终端，自动探测本机可用 Shell（Windows 含 PowerShell 7 `pwsh`、Windows PowerShell、CMD、Git Bash、WSL；macOS/Linux 含 zsh、bash、fish、sh），支持宿主机设置与同账号远端配置默认 Shell 及会话内按白名单 ID 实时切换 Shell。
- 不负责：
  - 图形桌面视频流、鼠标/键盘注入、音频采集、隐私黑屏与屏幕自动解锁/锁屏（由桌面模式与媒体/输入子系统负责；`agent` 与 `shell` 会话中桌面控制指令为严格 no-op）。

## 真源

- 协议与权限：
  - `internal/protocol/messages.go`（`SessionKindDesktop` / `SessionKindAgent` / `SessionKindShell`、`NormalizeSessionKind`、`CapabilityAgentCLI`、`CapabilityShell`）
  - `internal/protocol/permissions.go`（`AgentOnlyPermissions()`、`ShellOnlyPermissions()`、`HeadlessPermissions()`）
  - `internal/protocol/agent_cli.go`、`internal/protocol/agent_cli_cockpit.go`、`internal/protocol/agent_cli_upgrade.go`、`internal/protocol/terminal.go`（`ShellProfile`、`TerminalMessage`、`TerminalMsgShells`、`TerminalMsgSetDefault`）
  - 移动端镜像：`android/.../core/model/ProtocolModels.kt`、`ios/DeskPeerCore/Sources/DeskPeerCore/ProtocolModels.swift`
- 宿主机配置与状态文件：
  - AI Agent 策略、历史、会话元数据与后台任务（保持旧文件名兼容）：`agent-cli-policy.json`、`agent-cli-sessions.json`、`agent-cli-session-meta.json`、`agent-cli-tasks.json`（`internal/agentcli/{policy,history,session_meta}.go`、`internal/agentapp/agent_cli_tasks.go`）
  - 宿主机默认 Shell 与活跃会话/审批状态：`host-policy.json`（`DefaultShell`）、`host-session.json`、`host-approval.json`（`internal/hostsession/`）
- 唯一写入点：
  - 策略修改：`internal/agentcli.SavePolicy`（桌面设置页写前重读磁盘合并，被控端处理 `add_root`）、`internal/hostsession.SavePolicy`（桌面设置页与被控端处理同账号 `TerminalMsgSetDefault`）；Windows `LocalSystem` 下统一经 `winlock.WithActiveConsoleUserFS` 模拟配对控制台用户令牌并拒绝重解析点。

## 运行时路径

```text
控制端（Desktop 12T/N4/Minimal · Android N4/Legacy/Minimal · iOS N4/Legacy/Minimal）
  ├─ 入口模式选择：远程桌面 (desktop) | AI Agent (agent) | 远程 Shell (shell) | 文件传输 (files)
  -> deskpeer-server (WebSocket 信令原样保留 session_kind)
  -> deskpeer-agent (main.go -> approval.go / unattended_request.go)
       ├─ agent: AgentOnlyPermissions() -> WebRTC "agent" DC -> agent_cli_session.go / agent_cli_pty.go
       │           -> internal/agentcli (policy + discovery + adapters + runner / restricted PTY)
       └─ shell: ShellOnlyPermissions() -> WebRTC "terminal" DC -> terminal_session.go
                   -> internal/terminal (DiscoverShells / ResolveShellLaunch / PTY / Windows ConPTY)
```

## 状态与不变量

- **权限与审批隔离**：
  - `agent` 仅授予 `AgentCLI: true`；`shell` 仅授予 `Clipboard: true, Terminal: true`；两者均设 `Headless: true` 且零视频轨。
  - **附件暂存与 CLI 能力自适应**：Agent 附件通过 `agent` DataChannel 的 `upload_start`/`upload_chunk`/`upload_finish`/`upload_ack`/`upload_cancel` 分片传输（`32 KiB` 分片、SHA-256 校验、单文件 ≤ `20 MiB`、每条消息 ≤ 8 个），宿主机在 `WithActiveConsoleUserFS` 与 `RejectReparsePointPath` 下写入 `<realCwd>/.deskpeer-attachments/`；`AgentMsgRun` 仅传 `attachment_ids`，宿主机永不信任客户端路径并校验工作区一致，会话结束自动清理暂存文件。`internal/agentcli` 通过缓存的 `--help` 探测自适应上游 CLI 标志变化（如 `codex-cli 0.174+` 用 `--approve-for-me` 替代已移除的 `--full-auto`），并为支持原生图片的 CLI（如 Codex `-i`）直传图片。
  - **Codex 客户端内置 CLI 发现**：`internal/agentcli/discovery_codex*.go`、`discovery_catalog.go` 与 `discovery_paths.go` 在 Windows 除读取 HKCU AppModel `Packages` 的 `PackageRootFolder` 外，于 `LocalSystem` 服务模式下通过 `winlock.ActiveConsoleUserSID()`/`ServiceOwnerSID()`（大小写无关去重）直接读取 `HKEY_USERS\<SID>_Classes\Local Settings\...\AppModel\Repository\Packages`（跨盘符命中，无需枚举 `WindowsApps`），并辅以 `ProgramFiles\WindowsApps`、`codex://` 协议与卸载项、`app\resources` / `app\resources\bin` / `resources` 子目录、独立桌面安装目录（`Programs\OpenAI\Codex`、`Codex\app-*\resources`）以及用户目录解压兜底（`%LOCALAPPDATA%\OpenAI\Codex\bin\<hash>` 按 `ModTime` 倒序、`%LOCALAPPDATA%\OpenAI\Codex\bin` 与 `%LOCALAPPDATA%\Packages\OpenAI.Codex*\LocalCache\Local\OpenAI\Codex\bin`，规避受限 `WindowsApps` ACL）；所有注册表/环境变量路径严格拒绝 UNC（`\\...`、`//...`、`\\?\UNC\...`）与相对路径，用户可写目录与文件读取统一经控制台用户模拟 + `RejectReparsePointPath` 防护；同时覆盖 macOS `/Applications` 与 `~/Applications` 下 `Codex.app`/`ChatGPT.app` 的 `Contents/Resources` 与 `Contents/Resources/bin`、Linux 桌面候选目录、环境变量 `CODEX_CLI_PATH`（含服务模式活动控制台用户环境）、`3s` 版本探测超时 + `2s` 发现期能力探测子预算，并在显式 `binary_path` 指向已因商店升级删除的旧版 `WindowsApps\OpenAI.Codex_*` 时自动回退探测；仅安装 Codex 桌面客户端时仍会把 `codex` 标为可用，并通过 `state_<N>.sqlite`/`thread_history_<N>.sqlite` 识别 `origin=client` 的客户端会话。
  - **工作区发现与侧栏隔离**：原生工作区发现过滤用户主目录本身、CLI 状态目录（`~/.codex`、`~/.claude`、`~/.gemini`、`~/.grok`、`~/.dsh` 等）与 Claude `scratch-workspaces` 临时目录；Codex 仅读取活动线程（`state_<N>.sqlite`）、`sessions/*.jsonl`（含 `.jsonl.zst`）与 `.codex-global-state.json` 的 `local-projects` / `electron-saved-workspace-roots` / `active-workspace-roots`（兼容 `electron-owner-value:*` owner-scoped 键），不把 `config.toml [projects.*]` 历史信任表当作项目。Go/Kotlin/Swift 三端项目树只展示与当前选中 Agent 匹配的 discovered workspaces、当前工作区及该 Agent 最近会话所在工作区；全局 `allowed_roots` 仅在宿主机未返回任何 discovered workspaces 时作为空态兜底。噪音目录同时从原生工作区、最近会话和 `history_list` 原生会话结果中过滤。Codex 归档会话（SQLite `archived=1` 按活动/归档两路独立限额查询，以及 `~/.codex/archived_sessions/*.jsonl` / `*.jsonl.zst` 有界 zstd 解码，恢复时优先 SQLite 索引）标记 `archived=true` 并可由 `history_list` 读取；catalog 只返回活动会话并在合并原生归档状态后过滤，左树提供 Active/Archived/All 与 Show/Hide empty 过滤，归档模式仅展示归档会话所在工作区，Hide empty 仅隐藏 `SessionCount == 0` 的非当前工作区并保留当前工作区，桌面偏好写入 `ui-prefs.json`。
  - 外部访客发起 `shell` 必须经宿主机人工弹窗确认，禁止信任免审批提权，且 `can_manage_shells = false`（不可修改宿主机 `default_shell`）；对 `agent` 与 `shell` 选择「仅查看（`ViewOnly`）」均 fail-closed 拒绝。
- **Windows `LocalSystem` 安全边界**：
  - 绝不以 `NT AUTHORITY\SYSTEM` 执行 AI Agent、版本探测或远程 Shell；启动前必须经 `winlock.VerifyActiveConsoleUserSID` 校验活动控制台用户 SID 等于 SCM 可信 `OwnerSID`，再经 `CreateProcessAsUser` + Job Object 降权运行；进程内读写用户目录亦经 `ImpersonateLoggedOnUser` + `RejectReparsePointPath`。
  - 所有子进程经 `terminal.SanitizeChildEnv` 剥离 `DESKPEER_*`、`CLAUDECODE`、`CLAUDE_CODE_ENTRYPOINT`。
- **路径与世代不变量**：
  - Windows `\\?\` 扩展长度路径统一规整为标准盘符/UNC 路径；`AddAllowedRoot` 仅存 `EvalSymlinks` 后的规范实路径。
  - Agent PTY 与远程 Shell 的 `open`/`close`/`resize`/`set_default` 均串行化并绑定 `request_id` 世代，切 Shell / 切 Agent / 切目录时丢弃旧世代 `output`/`exit`。
  - 三端 VT100 屏幕（Go `internal/terminal/vt.go`、Android `TerminalScreen.kt`、iOS `TerminalScreen.swift`）统一支持备选屏、双宽 CJK/Emoji 与零宽字符，`clear()` 保留 `inAltScreen` 与 `reset()` 语义分离。

## 失败语义

- **校验 / 权限失败**：外部访客尝试 `add_root` 或 `set_default` 返回 `forbidden`；未注册或不可用的 `shell_id` 返回 `shell_not_found`（绝不把客户端路径透传执行）；Windows `LocalSystem` 无匹配活动控制台用户返回 `no_active_console_user`；策略吊销触发单次带匹配 ID 的错误并终止活跃负载。
- **非致命终端错误**：`pty_backpressure` / `pty_resize_failed` / `invalid_pty_input` 仅展示警告，不销毁健康运行中的 PTY。
- **断连 / 后台切换 / TURN 重试**：三端保留 `session_kind`、Agent 会话状态（含 `agent_id`/`cwd`/`conversation_id`）或当前 `shell_id` 及无人值守 PIN；`agent`/`terminal` DataChannel 关闭立即收尾活跃 run/PTY 并同步向宿主机发送 `pty_close`/`close`。

## 验证

```bash
# 全量跨端校验（含 repoguard、Go、Linux/Windows 交叉编译、远程 Linux Docker、Android、iOS）
bash tools/verify-local.sh --all

# 重点包并发竞态检测
go test -race -count=1 ./internal/protocol ./internal/terminal ./internal/agentcli ./internal/hostsession ./internal/winlock ./cmd/deskpeer-service ./cmd/deskpeer-agent ./cmd/deskpeer
```

## 已知边界 / 未确认

- 未确认：Windows 真机多 Shell（PowerShell 7 / Windows PowerShell / CMD / Git Bash / WSL）在 `DeskPeerService`（`LocalSystem`）下的交互式 ConPTY 切换与 iOS Xcode 真机软键盘体验，需发版或 Windows/iOS 真机实测验收。

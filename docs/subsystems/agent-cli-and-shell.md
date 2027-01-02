# 远程 AI Agent 沙箱与远程 Shell 终端

## 职责与边界

- 负责：
  - **远程 AI Agent 模式（`session_kind = "agent"`）**：无画面、无键鼠/音频/自由 Shell，经 WebRTC 可靠 `agent` DataChannel 与被控端白名单 AI Agent（14 个内置 Agent：`claude`、`codex`、`gemini`、`agy`、`dsh`、`grok`、`opencode`、`cursor`、`copilot`、`kimi`、`qwen`、`goose`、`kiro`、`aider`，以及支持 `acp` / `prompt_flag` / `pty_only` 的自定义 Agent）交互，支持：
    - 交互式流式引擎（JSON-RPC 2.0 ACP、`claude stream-json`、`codex app-server`），单会话顺序轮次复用温热 `Runner` 与 3 分钟空闲 TTL 的 `codex app-server` 温热进程池（轮次间 `thread/unsubscribe` 释放写锁，取消/打开 PTY/策略吊销/会话关闭时立即驱逐销毁），并为支持多模态的 ACP（`promptCapabilities.image`）与 Claude 流式会话直传原生 Base64 图片内容块；
    - 子目录与多仓隔离的 Git 闭环（`Git*InRoots`：`git_diff`、`git_status`、`git_stage`、`git_commit`、`git_checkout`、`git_revert_file`），严格通过 `--relative` 与 `-- .` 限定在当前 `realCwd` 子目录，跨全仓写操作（`git_commit` / `git_checkout`）强校验 `--show-toplevel` 位于 `AllowedRoots` 内，且自动过滤并向 `.git/info/exclude` 写入 `.deskpeer-attachments/` 与 `.deskpeer-worktrees/`；
    - 运行中消息队列与即时转向（Queue & Steer）：宿主机在释放 `agentRunInFlight` 与发送 `turn_done` 前先将 `AgentTaskManager` 任务置为终态，取消中的任务标记 `cancelling` 免除同会话忙锁并做有界前序拆解等待；外部本地 CLI 正在写入同一会话（`in_progress = true`）时，三端默认将发送路由至等待队列并在外部轮次结束时自动派发，同时提供显式 `Send Now` 立即接管且自动结算历史流式气泡；
    - 零 I/O 风暴的实时会话监听（`agent_cli_history_watch.go`）：底层转录器维护有界 `.jsonl` 增量字节游标缓存与 `TranscriptResult.ActiveUntil` 活跃截止时间；指纹未变且未达 `ActiveUntil` 时零磁盘/SQLite/zstd 读取，号主轮次结束后自动恢复监听，且按 `AgentHistoryMessage.TotalTools` 锚定工具折叠 ID（`ht-<msg>-<tool>`）以跨 80 条截断保持展开态；
    - 双通道请求并发隔离（`agent_cli_session.go`）：快速元数据与交互查询（`catalog`、`list_dirs`、`add_root`、`history_*`、`read_file`、`search_files`、`git_status`、`git_diff`、`task_list`、`task_subscribe`、`workspace_context`、`session_meta_update`）走独立 `metaSem`，与重型操作（`agent_cross_review`、`arena_run`、`download_artifact`、`host_snapshot`、`worktree_apply`、`worktree_remove`、`manage_agent`）的 `heavyJobSem` 彻底隔离；
    - 隔离 Git Worktree、多 Agent 竞技场（`arena_run`，创建 Worktree 前预检空闲任务槽位，前置失败自动回收 Worktree）、接力（`agent_handoff`）、交叉审查（`agent_cross_review`，接入 2s 策略吊销守卫）、每轮无污染 Git 检查点（`rollback_checkpoint`，活跃任务写期间拒绝并发回滚/还原）及持久化后台任务（`AgentTaskManager`：锁外原子临时文件 `Sync()` + 重试改名落盘，按订阅者 `deliverMu` 严格串行化 `task_subscribed` + `replay` 与实时增量，终态自动压缩回放输出并将错误摘要截断至 1 KiB UTF-8）。
  - **远程 Shell 模式（`session_kind = "shell"`）**：无画面、无键鼠/音频/文件传输，经 `terminal` DataChannel 提供交互式系统 Shell 终端，支持多 Shell 自动探测、同账号默认 Shell 配置与会话内按白名单 ID 实时切换。
- 不负责：
  - 图形桌面视频流、鼠标/键盘注入、音频采集、隐私黑屏与屏幕自动解锁/锁屏（`agent` 与 `shell` 会话中桌面控制指令为严格 no-op，也不触发物理显示器枚举）。

## 真源

- 协议与权限：
  - `internal/protocol/messages.go`、`internal/protocol/permissions.go`、`internal/protocol/agent_cli*.go`、`internal/protocol/terminal.go`
  - 移动端镜像：`android/.../core/model/ProtocolModels.kt`、`ios/DeskPeerCore/Sources/DeskPeerCore/ProtocolModels.swift`
- 宿主机配置与状态文件：
  - `agent-cli-policy.json`、`agent-cli-sessions.json`、`agent-cli-session-meta.json`、`agent-cli-tasks.json`（`internal/agentcli/`、`internal/agentapp/agent_cli_tasks.go`）
  - `host-policy.json`、`host-session.json`、`host-approval.json`（`internal/hostsession/`）
- 唯一写入点：
  - `internal/agentcli.SavePolicy`、`internal/hostsession.SavePolicy`；Windows `LocalSystem` 下统一经 `winlock.WithActiveConsoleUserFS` 模拟活动控制台用户令牌并先于 `EvalSymlinks`/`Stat` 拒绝 UNC/设备路径与重解析点（`RejectReparsePointPath`）。

## 运行时路径

```text
控制端（Desktop 12T/N4 · Android N4 · iOS N4 · DeskPeer MCP）
  -> deskpeer-server (WebSocket 信令透传 session_kind 与 ExternalGrant)
  -> deskpeer-agent (main.go -> approval.go / unattended_request.go / agent_cli_session.go)
       ├─ agent: AgentOnlyPermissions() -> WebRTC "agent" DC (metaSem / heavyJobSem / 56 KiB 分帧裁剪)
       │           -> isOwnerSession() 权限门禁 & sanitizeAgentModeAndPolicy
       │           -> AgentTaskManager & 温热 Runner -> internal/agentcli (ACP / stream-json / app-server / PTY)
       └─ shell: ShellOnlyPermissions() -> WebRTC "terminal" DC -> terminal_session.go -> internal/terminal
```

## 状态与不变量

- **统一号主隔离（`isOwnerSession()`）与空 `AllowedRoots` 失败关闭**：
  - 仅当 `s.trusted && !s.isExternalGuest() && !s.externalGrant` 时判定为可信号主会话（`isOwnerSession() == true`）；跨账号授权（`ExternalGrant`）与 `guest-*` 均归入外部控制端（`isExternalController()`），统一受 `policy.AllowExternalGuest`、`unattended.json` 的 `allow_external` 及独立外部 PIN 限流桶约束。
  - **仅号主会话**在内存中自动展开 `$HOME`、本机物理磁盘根目录（`filetransfer.ListLocalDriveRoots()`）与当次会话 `add_root` 临时目录；任何非号主会话（`guest-*`、`externalGrant`、非信任 `attended`）绝不自动展开 `$HOME` 或磁盘，若 `agent-cli-policy.json` 未显式配置 `allowed_roots` 则严格返回空列表并以 `ErrNoAllowedRoots` 失败关闭。
  - `manage_agent`、`add_root`、`host_snapshot`、`git_revert_file`、`arena_run`、宿主机原生会话历史/转录本/实时 `agentHistoryWatch` 以及号主后台任务/检查点/产物均仅对 `isOwnerSession()` 开放；非号主 `host_browse` 与 `attach_host_file` 严格限制在 `policy.AllowedRoots` 内，且断连时自动取消非号主任务、从不写入号主任务持久化文件。
  - **非号主权限模式钳制**：非号主会话显式请求 `full-access`（含 `yolo` / `danger-full-access` / `bypassPermissions` / `always-approve`）直接返回 `forbidden`，其余非只读模式（含宿主机默认模式）在 `run`、`arena_run`、`handoff`、`pty_open` 全路径强制钳制为 `ask`（审批策略不高于 `balanced`）。
- **附件、路径与分帧安全**：
  - `shortUploadPrefix` 附加完整 `uploadID` 的 4 字节 SHA-256 摘要并以 `O_CREATE|O_EXCL` 拒绝覆盖已有文件；号主断连时若工作区仍有分离运行的后台任务，`.deskpeer-attachments` 延迟至该工作区活跃任务全部结束后自动清理；产物下载与 Worktree 附件镜像均执行 `Lstat` 常规文件/大小校验 + 打开后 `os.SameFile` 防替换校验。
  - `splitAgentMessageToFit` 对 `history_messages`（至少保留最后 1 条截断消息）、`catalog`（含 `active_tasks`）、`task_list_result`、`git_status_result`、`git_action_result`、`file_preview`、`git_diff_result` 执行渐进裁剪，保证单帧 ≤ `56 KiB`；终态控制帧（`turn_done`、`pty_exit`、`error`）享有 `20s` 背压预算，`artifact_chunk` 遇丢帧立即中止且绝不补发虚假 `artifact_done`。
- **Windows `LocalSystem` 安全边界**：
  - 启动前必经 `winlock.VerifyActiveConsoleUserSID` 校验，并以 `CREATE_SUSPENDED` + `AssignProcessToJobObject` + `ResumeThread` 在目标控制台用户令牌下运行；Git 子进程在纯净用户环境块上强制剥离 `GIT_DIR`、`GIT_WORK_TREE`、`GIT_INDEX_FILE`、`GIT_COMMON_DIR`、`GIT_CONFIG*` 等仓库重定向变量（空环境块直接失败关闭），Windows npm `.cmd` shim 解析同样在用户模拟与 `RejectReparsePointPath` 下执行。

## 失败语义

- **校验 / 权限失败**：非号主访问号主专属能力或请求 `full-access` 返回 `forbidden`；未配置白名单目录的非号主请求返回 `no_allowed_roots`；活跃任务写期间执行 `git_revert_file` 或 `rollback_checkpoint`，以及活跃 `task_id` / 会话冲突均返回 `run_already_active`；1s 策略检查缓存按 `(agentID, cwd, policyMtime)` 建键并在 `manage_agent` / `add_root` 时立即失效，吊销策略同步取消会话与 `AgentTaskManager` 中受影响的后台任务。
- **断连与重连恢复**：号主后台任务在 WebRTC 断连后继续运行，三端重连后通过 `task_subscribe(since_seq)` 无缝续接实时流或重拉 `history_load`。

## 验证

```bash
bash tools/verify-local.sh --all
CGO_ENABLED=1 go test -race -count=1 ./internal/protocol ./internal/agentcli
CGO_ENABLED=1 go test -race -count=1 -run "Test.*(Agent|Unattended)" ./internal/agentapp ./cmd/deskpeer
```

## 已知边界 / 未确认

- 未确认：Windows 真机多 Shell 在 `DeskPeerService`（`LocalSystem`）下的交互式 ConPTY 切换与 iOS Xcode 真机软键盘体验，需真机实测验收。

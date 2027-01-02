# 远程 AI Agent 沙箱与远程 Shell 终端

## 职责与边界

- 负责：
  - **远程 AI Agent 模式（`session_kind = "agent"`）**：无画面、无键鼠/音频/自由 Shell，经 WebRTC 可靠 `agent` DataChannel 与被控端白名单 AI Agent（14 个内置 Agent：`claude`、`codex`、`gemini`、`agy`、`dsh`、`grok`、`opencode`、`cursor`、`copilot`、`kimi`、`qwen`、`goose`、`kiro`、`aider`，以及支持 `acp` / `prompt_flag` / `pty_only` 的自定义 Agent）交互，支持：
    - 交互式流式引擎（JSON-RPC 2.0 ACP、`claude stream-json`、`codex app-server`），单会话顺序轮次复用温热 `Runner` 与 3 分钟空闲 TTL 的 `codex app-server` 温热进程池（注入 `OrchEnv` 的 Crew 子进程自动绕过共享温热池以严格隔离单派发令牌），并为支持多模态的 ACP 与 Claude 流式会话直传原生 Base64 图片内容块；
    - **Agent Crew 多智能体智脑编排（号主专属 `isOwnerSession()`）**：
      - 主控智脑（Coordinator Brain）与隔离子工作区 Worker 通过宿主机 `127.0.0.1:0` 环回 HTTP RPC（`deskpeer-agent orch` / `DeskPeer --orch`）协同，按角色下发 256 位随机能力令牌并以 `crypto/subtle.ConstantTimeCompare` 常量时间校验（Coordinator 令牌仅限当前 `crew_id` 的 DAG/派发/合并指令；Worker 令牌严格绑定 `(crew_id, task_id, dispatch_id)` 且仅放行 `note`、`ask`、`done`、`inbox`，跨角色调用一律返回 `forbidden`，嵌套深度硬限为 `1`）；
      - 零轮询 0 Token 休眠与 `800ms` 合并唤醒：Coordinator 首轮通过 `orch fanout` 并发启动至多 `max_parallel`（`1..6`，默认 `4`，宿主机后台任务总槽位上限 `10`）个 `new-child` 隔离 Git Worktree Worker（自动按安全白名单复制 `.worktreeinclude` 常规文件，拒绝符号链接/路径穿越/大小超限）后立即结束轮次（`waiting_workers`）；Worker `note`（`<= 500` 字符）仅推送 `crew_snapshot` 不唤醒智脑，Worker `done`（自动解锁下游 `pending -> ready` DAG 节点）、`ask` 或未调 `done` 异常退出（`escalation: exited`）按 `800ms` 窗口合并（或全部运行中 Worker 落定后立即）以保存的 `conversation_id` 自动唤醒智脑；同一任务连续失败 3 次自动触发 `circuit_broken = true` 熔断；
      - 双层提问与审批冒泡（`Needs You`）：Worker `ask` 先唤醒智脑由 `orch reply` 自动回复并唤醒休眠 Worker，确需人类决策时由智脑调 `orch gate-ask-user` 挂起等待 `crew_gate_resolve`；Worker 运行中未被 `ShouldAutoApproveInteractiveRequest` 自动放行的工具审批/提问同步镜像至 `worker.pending_approval` / `pending_question`（共享底层 `managedAgentTask.broker`），从 Crew Dock 或任务看板任一入口批准即刻放行；支持运行中 `--interrupt` 转向与对 `dormant` 已完成 Worker 基于原 `conversation_id` + Worktree 追加续跑；
      - 预集成三方合并与可回滚应用：`orch merge-check` / `merge-run` 在独立 `deskpeer-wt/<crew>-integration` Worktree 执行三方合并并汇总冲突与总增删统计，`orch finish` 进入 `ready_to_apply` 绝不污染主工作区；用户触发 `apply_integration` 时先在主工作区创建 `GitCheckpoint`（记录 `checkpoint_id` 支持一键回滚），再应用补丁并自动回收非 `keep_open` 子 Worktree；
    - 子目录与多仓隔离的 Git 闭环（`Git*InRoots`）、运行中消息队列与即时转向（Queue & Steer）、零 I/O 风暴的实时会话监听（`agent_cli_history_watch.go`）、双通道请求并发隔离（`metaSem` 与重型 `heavyJobSem`，含 `crew_start` / `crew_action`）、多 Agent 竞技场（`arena_run`）、接力（`agent_handoff`）、交叉审查（`agent_cross_review`）及持久化后台任务（`AgentTaskManager`）。
  - **远程 Shell 模式（`session_kind = "shell"`）**：无画面、无键鼠/音频/文件传输，经 `terminal` DataChannel 提供交互式系统 Shell 终端，支持多 Shell 自动探测、同账号默认 Shell 配置与会话内按白名单 ID 实时切换。
- 不负责：
  - 图形桌面视频流、鼠标/键盘注入、音频采集、隐私黑屏与屏幕自动解锁/锁屏（`agent` 与 `shell` 会话中桌面控制指令为严格 no-op，也不触发物理显示器枚举）。

## 真源

- 协议与权限：
  - `internal/protocol/messages.go`、`internal/protocol/permissions.go`、`internal/protocol/agent_cli*.go`（含 `agent_cli_crew.go`）、`internal/protocol/terminal.go`
  - 移动端镜像：`android/.../core/model/ProtocolModels.kt`、`ios/DeskPeerCore/Sources/DeskPeerCore/ProtocolModels.swift`
- 宿主机编排、配置与状态文件：
  - `internal/agentcli/{orch_rpc,orch_cli,orch_preamble,git_worktree*}.go`、`internal/agentapp/agent_cli_crew_*.go`
  - `agent-cli-policy.json`、`agent-cli-sessions.json`、`agent-cli-session-meta.json`、`agent-cli-tasks.json`（`internal/agentcli/`、`internal/agentapp/agent_cli_tasks.go`）
  - `host-policy.json`、`host-session.json`、`host-approval.json`（`internal/hostsession/`）
- 唯一写入点：
  - `internal/agentcli.SavePolicy`、`internal/hostsession.SavePolicy`；Windows `LocalSystem` 下统一经 `winlock.WithActiveConsoleUserFS` 模拟活动控制台用户令牌并先于 `EvalSymlinks`/`Stat` 拒绝 UNC/设备路径与重解析点（`RejectReparsePointPath`）。

## 运行时路径

```text
控制端（Desktop 12T/N4 · Android N4 · iOS N4 · DeskPeer MCP）
  -> deskpeer-server (WebSocket 信令透传 session_kind 与 ExternalGrant)
  -> deskpeer-agent / DeskPeer --agent (main.go -> agent_cli_session.go)
       ├─ agent: AgentOnlyPermissions() -> WebRTC "agent" DC (metaSem / heavyJobSem / 56 KiB 分帧裁剪)
       │           ├─ 单 Agent / Arena / Handoff -> AgentTaskManager & Runner -> internal/agentcli
       │           └─ Agent Crew (isOwnerSession 专属) -> agentCrewManager (127.0.0.1:0 Loopback /orch RPC)
       │                 -> Coordinator & Worktree Workers (`DESKPEER_ORCH_*` -> `deskpeer-agent orch` / `DeskPeer --orch`)
       └─ shell: ShellOnlyPermissions() -> WebRTC "terminal" DC -> terminal_session.go -> internal/terminal
```

## 状态与不变量

- **统一号主隔离（`isOwnerSession()`）与空 `AllowedRoots` 失败关闭**：
  - 仅当 `s.trusted && !s.isExternalGuest() && !s.externalGrant` 时判定为可信号主会话（`isOwnerSession() == true`）；非号主绝不自动展开 `$HOME` 或本机磁盘，空 `allowed_roots` 严格以 `ErrNoAllowedRoots` 失败关闭。
  - `crew_start`、`crew_action`、`crew_send`、`crew_gate_resolve`、`manage_agent`、`add_root`、`host_snapshot`、`git_revert_file`、`arena_run`、宿主机原生会话历史与号主后台任务/检查点均仅对 `isOwnerSession()` 开放（`Catalog.SupportsCrew == isOwnerSession()`）；非号主权限模式强制拒绝 `full-access` 并钳制为不高于 `ask` / `balanced`。
- **环回 `orch` 能力边界与分帧安全**：
  - `ValidateOrchLoopbackURL` 仅接受显式环回 IP `http://127.0.0.1:<port>/...`，绕过系统 HTTP 代理并禁止重定向防令牌外泄；子进程环境在 `terminal.SanitizeChildEnv` 之后仅覆盖 6 个白名单 `DESKPEER_ORCH_*` 变量。
  - `splitAgentMessageToFit` 对 `history_messages`、`catalog`（含 `active_tasks` 与 `active_crews`）、`task_list_result`、`crew_snapshot`、`crew_list_result`、`git_status_result`、`git_action_result`、`file_preview`、`git_diff_result` 执行渐进裁剪，保证单帧 ≤ `56 KiB`。
- **策略吊销即时收敛**：`revokeAgentSessionsForPolicyChange` 同步吊销受影响的会话任务与活跃 Crew Run（`CancelCrewsForPolicyChange`）并作废对应环回令牌。

## 失败语义

- **校验 / 权限失败**：非号主调用号主专属能力或 Worker 令牌越权调用 Coordinator `orch` 指令均返回 `forbidden`；任务连续 3 次失败触发 `circuit_broken` 拒绝盲目重试；`apply_integration` 遇合并冲突拒绝写入主工作区并保留集成 Worktree 供修复。
- **断连与重连恢复**：号主后台任务与活跃 Crew Run 在 WebRTC 断连后继续运行，控制端重连后经 `catalog.active_crews` / `crew_list` 与 `task_subscribe(since_seq)` 自动恢复完整状态与实时流。

## 验证

```bash
go test -count=1 ./internal/repoguard
CGO_ENABLED=1 go test -race -count=1 ./internal/protocol ./internal/agentcli
CGO_ENABLED=1 go test -race -count=1 -run "Test.*(Agent|Crew|Orch)" ./internal/agentapp ./cmd/deskpeer
```

## 已知边界 / 未确认

- 未确认：Windows 真机多 Shell 在 `DeskPeerService`（`LocalSystem`）下的交互式 ConPTY 切换与 iOS Xcode 真机软键盘体验，需真机实测验收。

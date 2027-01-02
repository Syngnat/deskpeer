# Changelog

## 0.1.76

### 中文

- **新增**：远程 AI Agent 上线「智脑协同」多代理并行模式，支持由一位智脑拆解任务、在独立隔离分支并行调度多名子代理协作开发，并通过三方预检合并一键安全合入主工作区。
- **修复**：彻底解决远程 AI Agent 切换对话、新建对话或切换目录导致运行中任务中断的问题，支持宿主机多对话并发保活、侧边栏实时运行状态徽标与待审批一键切回。
- **修复**：修复网络波动断连导致远程对话失效的问题，全端支持静默自动重连与中继降级续接实时输出，重新连入同一主机可自动恢复上次对话，原生命令行终端支持断线保活续接。
- **修复**：重构单轮回复排版，按真实发生顺序混排思考、正文与连续命令折叠步骤组，从历史记录重载后同样严格保序，彻底解决文字与命令顺序错乱。
- **优化**：锁定流式输出上翻阅读视口不再被强行拉回底部，发送后实时显示准备与启动阶段进度，修复中文输入法回车误发、全画布拖拽附件、默认隐藏空目录与会话标题清洗。

#### 技术细节

- 智脑协同多代理编排（Agent Crew：`internal/protocol/agent_cli_crew.go`、`internal/agentcli/{git_worktree_include,git_worktree_merge,git_worktree_snapshot,orch_cli,orch_preamble,orch_rpc}.go`、`internal/agentapp/agent_cli_crew_*.go`、`internal/mcpsrv/{sessions_crew,sessions_crew_events}.go`、`cmd/deskpeer/{session_agent_crew*,ui_n4/session/agent_crew_*,uibridge/agent_crew_state.go}`、`android/.../{AgentCrewReducer,N4AgentCrew*}.kt`、`ios/.../{AgentCrewState,N4AgentCrew*}.swift`）：
  - 新增三端对齐的 `crew_start`/`crew_action`/`crew_send`/`crew_gate_resolve`/`crew_snapshot`/`crew_list` 协议、`.worktreeinclude` 安全环境文件引导、三方预集成合并与 `GitCheckpoint` 可回滚应用；本地 `127.0.0.1:0` 回环 `orch` 控制面通过 256-bit 令牌严格区分智脑与单 Worker 能力边界；智脑派工后休眠零 Token 消耗、800ms 合并唤醒，全局任务槽扩至 10 路且由 `mergeMu` 与本地磁盘策略 fail-closed 监听护航。
- 跨对话后台保活、非破坏性重连、1:1 时间线分块与体验重构（`L-246`、`L-247`：`internal/protocol/agent_cli.go`、`internal/agentcli/{history_blocks,history_transcript*}.go`、`internal/agentapp/{agent_cli_bg_switch,agent_cli_pty_park,agent_cli_pty,agent_cli_session,agent_cli_control,agent_cli_framing}.go`、`cmd/deskpeer/{session_agent_reattach*,session_agent_reconnect,session_agent_chat,session_agent_view,ui_n4/session/agent_timeline_blocks,ui_n4/session/agent_sidebar_row,uibridge/agent_timeline*,uibridge/agent_ux_helpers}.go`、`android/.../{AgentBackgroundReattach,AgentMessageTimeline,AgentSessionController,AgentStreamReducer,N4AgentMessageTimeline,N4AgentConversationBadges}.kt`、`ios/.../{AgentBackgroundReattach,AgentMessageTimeline,AgentSessionState,N4AgentMessageTimelineView}.swift`）：
  - 三端导航切换改用前景解绑（不再误发 `AgentMsgCancel`），宿主机以按 `runID` 追踪的 `agentActiveRuns` 支持多对话并发并在 `history_load` 自动 `SubscribeAndReplay` 重绑实时流；断线期间保留活跃 `runId`/`taskId` 与运行态，三端支持 3 次静默自动重连（P2P 失败降级 TURN，显式 `TypeSessionEnd` 不触发、后台标签不抢焦点）、每设备最近会话自动恢复与号主 Raw PTY 90 秒驻留（独立 Runner + 64 KiB 保序环缓冲 + `parkGen` 定时器防竞态）。
  - 协议新增向后兼容的 `AgentHistoryToolItem.ID` 与 `AgentHistoryMessage.Blocks`（全解析器落盘保序、56 KiB 分帧裁剪），三端按真实顺序渲染 `thinking → text → collapsible tool_group`，配黏性滚动锁定、80 行/6 KiB 流式工具输出截断、首字前阶段回执（安全检查点 → 启动进程 → 等待响应）、桌面端 `IMEComposing` 回车守卫与单层文件拖拽、空盘符/空目录默认隐藏及 ASCII 安全 `SanitizeConversationTitle`。

### English

- **New**: Added Agent Crew multi-agent orchestration in Remote AI Agent, enabling a coordinator to split tasks across isolated parallel branches and safely preview and merge results back into your workspace.
- **Fixed**: Fixed switching conversations, starting a new chat, or changing folders stopping active AI tasks; multiple conversations now keep running in the background with live sidebar badges and one-tap approval switching.
- **Fixed**: Fixed network drops breaking active AI conversations; all clients now silently auto-reconnect with automatic relay fallback, restore your last session on re-entry, and keep host raw CLI terminals alive across brief drops.
- **Fixed**: Rebuilt assistant turn rendering to interleave thinking, text, and collapsible command step groups in exact chronological order across both live streams and reloaded history.
- **Improved**: Added sticky scroll locking while reading upward, real-time startup stage progress after sending, Chinese IME Enter safety on Desktop, full-pane file drag-and-drop, cleaner workspace lists, and sanitized session titles.

#### Technical Details

- Agent Crew multi-agent orchestration (`internal/protocol/agent_cli_crew.go`, `internal/agentcli/{git_worktree_include,git_worktree_merge,git_worktree_snapshot,orch_cli,orch_preamble,orch_rpc}.go`, `internal/agentapp/agent_cli_crew_*.go`, `internal/mcpsrv/{sessions_crew,sessions_crew_events}.go`, `cmd/deskpeer/{session_agent_crew*,ui_n4/session/agent_crew_*,uibridge/agent_crew_state.go}`, `android/.../{AgentCrewReducer,N4AgentCrew*}.kt`, `ios/.../{AgentCrewState,N4AgentCrew*}.swift`):
  - Adds cross-platform `crew_*` messages, `.worktreeinclude` safe env bootstrapping, 3-way integration merge previews with `GitCheckpoint` rollback, loopback `127.0.0.1:0` `orch` RPC with 256-bit coordinator/worker token isolation, zero-token coordinator sleep with 800ms coalesced wakeups, 10 concurrent host task slots, per-crew `mergeMu` serialization, and fail-closed disk policy watching.
- Background conversation persistence, non-destructive reconnect, chronological timeline blocks, and UX overhaul (`L-246`, `L-247`: `internal/protocol/agent_cli.go`, `internal/agentcli/{history_blocks,history_transcript*}.go`, `internal/agentapp/{agent_cli_bg_switch,agent_cli_pty_park,agent_cli_pty,agent_cli_session,agent_cli_control,agent_cli_framing}.go`, `cmd/deskpeer/**`, `android/**`, `ios/**`):
  - Replaces navigation cancels with foreground detach across all 3 clients, introduces per-`runID` `agentActiveRuns` concurrency and automatic `SubscribeAndReplay` reattach on `history_load`, preserves active run/task state across drops with 3-attempt silent auto-reconnect (P2P-to-TURN fallback, never on explicit `TypeSessionEnd`, no background tab focus steal), adds per-device last-session resume, and parks trusted owner raw PTYs for 90s with dedicated runners and ordered 64 KiB output buffering.
  - Extends `AgentHistoryMessage` with backwards-compatible `Blocks` and tool IDs across all transcript parsers and 56 KiB frame packing, renders chronological `thinking -> text -> tool_group` timelines on Desktop (N4/12T), Android, and iOS, and adds sticky scroll locking, 80-line/6 KiB streaming output caps, pre-first-token host stage milestones, Desktop `IMEComposing` Enter protection, single-layer drag-and-drop, bare OS drive root filtering, and UTF-8-safe `SanitizeConversationTitle`.

## 0.1.75

### 中文

- **修复**：修复 iOS 端远程 AI Agent 在同一对话连续发送第二轮消息后，回复与进度卡住不再刷新的问题，并改善切后台重连后的实时任务续接。
- **新增**：观看远端正在运行的外部 AI 对话时，新消息默认加入等待队列并在当前轮次结束后自动发出，也支持点击「立即发送」直接接管而不残留旧的运行中气泡。
- **新增**：桌面端远程 AI Agent 支持直接拖拽本地文件添加附件与键盘上下键选择命令或文件补全；三端对还原文件、撤销轮次和删除会话统一加入二次确认防误触。
- **优化**：大幅降低长对话实时监听、超长代码差异展开与多图预览的资源占用，连续多轮对话响应更快，移动端空闲时自动释放屏幕常亮并在待审批时提供轻触觉提醒。
- **安全**：全面收紧跨账号授权与访客会话的远程 AI Agent 目录隔离与权限上限，限制单仓子目录代码变更范围，避免越权访问工作区外的目录或自动跳过操作审批。

#### 技术细节

- 统一号主隔离门禁、路径/Git 沙箱与协议修复（`L-245`：`internal/agentapp/{agent_cli_control,agent_cli_session,agent_cli_cockpit,agent_cli_cockpit_tasks,agent_cli_tasks,agent_cli_uploads,agent_cli_git_worktree,agent_cli_host_files,agent_cli_manage,agent_cli_pty,unattended_request}.go`、`internal/agentcli/{git_ops,git_actions,git_checkpoint,git_worktree,runner_windows,win_shim,interactive_codex,approval_gate,fs_guard,policy,risk_classifier}.go`、`internal/protocol/agent_cli.go`、`internal/mcpsrv/{sessions,sessions_ops,sessions_power,tools_schema,types}.go`）：
  - 引入 `(s *liveSession) isOwnerSession()`（`s.trusted && !s.isExternalGuest() && !s.externalGrant`）与 `isExternalController()`，跨账号 `ExternalGrant` 统一纳入 `AllowExternalGuest`、`unattended.json` `allow_external` 及外部 PIN 限流桶；非号主会话在 `AllowedRoots` 为空时严格失败关闭（`ErrNoAllowedRoots`）、拒绝 `full-access`（`forbidden`）并在 `run`/`arena_run`/`handoff`/`pty_open` 全路径钳制为 `ask`；非号主任务与检查点按会话隔离并在断连时立即取消，号主断连时若有活跃后台任务则延迟清理 `.deskpeer-attachments`。
  - 新增 `Git*InRoots` 将 `git_diff`、`git_status`、`git_stage` 限定于 `realCwd`（`--relative` / `-- .`，剥离 `--show-prefix`、排除 `.deskpeer-attachments` 与 `.deskpeer-worktrees` 并支持未诞生 `HEAD` 取消暂存），全仓 `git_commit`/`git_checkout` 强校验 `--show-toplevel` 在 `AllowedRoots` 内；`RollbackGitCheckpoint` 先 `git reset --mixed <HeadSHA>` 回退代理提交与新增暂存并安全清理未跟踪符号链接；Windows `LocalSystem` 子进程与 npm `.cmd` shim 接入用户环境净化、`CREATE_SUSPENDED` 入 Job Object 及先于 `EvalSymlinks`/`Stat` 的 UNC/`RejectReparsePointPath`/`os.SameFile` 校验；补齐壳命令解包与复合管道风险分类器。
  - 修复 iOS `sendAgentPromptInternal` 复用旧 `activeTaskId` 导致第 2 轮起流式冻结的缺陷，同时宿主机 `CreateTask` 显式绑定 `runID`、在释放 `agentRunInFlight` 与发送 `turn_done` 前先置任务终态、锁外原子落盘并经订阅者 `deliverMu` 串行化 `task_subscribed` + `replay` 与实时增量；扩展 `deskpeer_agent_run` 支持无头审批/提问快败或自动放行、`background: true` 异步启动、`task_id` 回放轮询、`cancel: true` 及断连自动 `task_subscribe` 续接。
- 零 I/O 风暴实时监听、温热进程池、双通道并发与三端渲染/交互升级（`internal/agentcli/{history_transcript*,native_codex_sqlite,native_agy*,interactive_codex_warm,interactive_acp,interactive_claude,parser_claude,discovery*,attachments}.go`、`internal/agentapp/{agent_cli_history_watch,agent_cli_framing}.go`、`cmd/deskpeer/**`、`android/**`、`ios/**`）：
  - 新增 `AgentHistoryMessage.TotalTools`（`total_tools` 三端对齐锚定 `ht-<msg>-<tool>` 展开态）、32 槽 `.jsonl` 字节偏移增量游标与 SQLite `PRAGMA`/序号游标缓存、`TranscriptResult.ActiveUntil` 零读取门禁、1 槽 3 分钟空闲 TTL 的 `codex app-server` 温热进程池（轮次间 `thread/unsubscribe` 释放写锁）、`metaSem`/`heavyJobSem` 双通道请求并发隔离，以及 ACP（`promptCapabilities.image`）与 Claude 原生 Base64 图片块直传。
  - 三端支持外部 `in_progress` 安全排队、外部轮次结束自动派发与 `Send Now` 无僵尸气泡接管；桌面端隔离非视频会话显示器枚举（修复 Windows `-race` 默认 `checkptr` 崩溃），新增本地文件拖拽上传、`/` 与 `@` 菜单键盘导航、12T/N4 双主题功能对齐及 Markdown/文件引用/32 项位图 LRU 缓存与单文件 200 行差异折叠；Android 与 iOS 补齐切后台/重连任务恢复、32 MiB 降采样图片预览 LRU 缓存、iOS 前缀缓存流式 Markdown、Android 虚拟化折叠 Diff 列表、动态 `FLAG_KEEP_SCREEN_ON`、待审批轻触觉提醒以及还原/撤销/删除二次确认。

### English

- **Fixed**: Fixed iOS Remote AI Agent freezing on the second and later turns in the same conversation, and improved live task resumption after app backgrounding or reconnection.
- **New**: Sending a message while watching an active external AI conversation now queues automatically until the turn finishes, with a Send Now option for immediate takeover.
- **New**: Added local file drag-and-drop and keyboard navigation for command and file menus on Desktop, plus two-step confirmation for reverting files, undoing turns, and deleting sessions across all platforms.
- **Improved**: Reduced disk, memory, and rendering overhead for live conversation watching, large diffs, and image previews, sped up consecutive turns, and released mobile screen wake locks when idle.
- **Security**: Tightened workspace isolation and permission limits for cross-account grants and guest sessions in Remote AI Agent, scoping subdirectory Git actions strictly within allowed folders.

#### Technical Details

- Unified owner isolation, Git/path sandboxing, and wire lifecycle fixes (`L-245`: `internal/agentapp/{agent_cli_control,agent_cli_session,agent_cli_cockpit,agent_cli_cockpit_tasks,agent_cli_tasks,agent_cli_uploads,agent_cli_git_worktree,agent_cli_host_files,agent_cli_manage,agent_cli_pty,unattended_request}.go`, `internal/agentcli/{git_ops,git_actions,git_checkpoint,git_worktree,runner_windows,win_shim,interactive_codex,approval_gate,fs_guard,policy,risk_classifier}.go`, `internal/protocol/agent_cli.go`, `internal/mcpsrv/{sessions,sessions_ops,sessions_power,tools_schema,types}.go`):
  - Enforces `isOwnerSession()` (`s.trusted && !s.isExternalGuest() && !s.externalGrant`) across session/unattended gates, policy revocation, history/tasks/snapshots, and `host_browse`/`attach_host_file`; fails closed with `ErrNoAllowedRoots` when `AllowedRoots` is empty for any non-owner session, rejects non-owner `full-access` (`forbidden`), and clamps non-owner modes to `ask` across `run`, `arena_run`, `handoff`, and `pty_open`.
  - Adds `Git*InRoots` helpers scoping `git_diff`, `git_status`, and `git_stage` to `realCwd` (`--relative`, `-- .`, excluding `.deskpeer-attachments`/`.deskpeer-worktrees`, unborn-`HEAD` unstage fallback) while verifying `--show-toplevel` containment on `git_commit`/`git_checkout`; upgrades `RollbackGitCheckpoint` to undo agent commits/staged additions and untracked symlinks; hardens Windows `LocalSystem` Git env sanitization, `CREATE_SUSPENDED` Job Object assignment, pre-`EvalSymlinks` UNC/`RejectReparsePointPath`/`os.SameFile` checks, and shell-aware command risk classification.
  - Fixes iOS multi-turn `activeTaskId` rotation (`taskId = runId`, `lastSeq = 0`) and host `CreateTask` explicit `runID` binding, transitions tasks to terminal status before releasing `agentRunInFlight` or emitting `turn_done`, serializes `task_subscribed` + `replay` against live deltas via per-subscriber `deliverMu`, and extends `deskpeer_agent_run` with headless approval/question handling, `background: true`, `task_id` replay polling, `cancel: true`, and `task_subscribe` auto-reattach.
- Zero-I/O live watching, warm process pool, two-lane concurrency, and 3-client UX/rendering upgrades (`internal/agentcli/{history_transcript*,native_codex_sqlite,native_agy*,interactive_codex_warm,interactive_acp,interactive_claude,parser_claude,discovery*,attachments}.go`, `internal/agentapp/{agent_cli_history_watch,agent_cli_framing}.go`, `cmd/deskpeer/**`, `android/**`, `ios/**`):
  - Adds `AgentHistoryMessage.TotalTools` (`total_tools`) disclosure anchoring, a 32-entry `.jsonl` incremental byte-offset cursor & SQLite `PRAGMA`/ordinal cache, `TranscriptResult.ActiveUntil` zero-read gating, a 3-minute idle warm `codex app-server` pool (`thread/unsubscribe` between turns), `metaSem`/`heavyJobSem` request isolation, and native Base64 multimodal image blocks for ACP and Claude.
  - Adds external `in_progress` queueing with auto-drain and zombie-free `Send Now` takeover across Desktop, Android, and iOS; skips Win32 monitor enumeration in non-video Desktop sessions (fixing Windows `-race` default `checkptr` crashes); adds Desktop local file drag-and-drop, `/` & `@` keyboard navigation, 12T/N4 parity, memoized Markdown/file-ref/bitmap caches, and 200-line per-file diff folding; adds mobile background/reconnect task recovery, 32 MiB downsampled image preview LRU caches, iOS prefix-cached streaming Markdown, Android virtualized collapsible diff rows, dynamic `FLAG_KEEP_SCREEN_ON`, pending-approval haptics, and two-step destructive action confirmation.

## 0.1.74

### 中文

- **修复**：修复通过远程 Agent 查看远端桌面正在运行的长任务对话时，误显示为「已完成」且运行中命令状态不准确的问题，覆盖 Codex、Claude Code、Antigravity、Grok 与 DeepSeek。
- **修复**：修复远程 Agent 对话记录中缺失已执行命令与已编辑文件的问题，放宽单轮操作记录容量并直接汇总展示已编辑文件数与已运行命令数。
- **优化**：远程 Agent 查看外部进行中的长任务对话时自动实时推送文字与操作进度更新，无需切换会话再切回，同时保持展开面板与已耗时稳定不闪烁。

#### 技术细节

- 全原生 Agent 活跃轮次探测、完整工具解析与实时推送（`L-244`：`internal/agentcli/{history_transcript_status.go,history_transcript_codex.go,history_transcript.go,native_codex_sqlite.go,native_deepseek_grok.go,parsers.go}`、`internal/agentapp/{agent_cli_history_watch.go,agent_cli_session.go,agent_cli_control.go,agent_cli_framing.go,main.go}`、`internal/protocol/agent_cli.go`）：
  - Codex SQLite 读取 `thread_turns` 最新一轮状态与 `thread_items.completed_at_ms`（排除历史孤立 `inProgress` 轮次，兼容缺失列与 `interrupted` 终态），并补全多文件 `fileChange`、`mcpToolCall.tool`、`webSearch`、`imageView` 与 `collabAgentToolCall`；Codex Rollout 补齐 `custom_tool_call`（`apply_patch` 列 0 匹配拆分多文件）、`local_shell_call`、`web_search_call`、`mcp_tool_call`、`magpie_reasoning`、`event_msg:item_completed` 及按 `latestTS` 优先择新；Claude Code、Antigravity、Grok 与 DeepSeek 统一支持运行中轮次与未闭合工具探测、虚拟时钟活跃窗口（防未来时间漂移）及 DeepSeek 完整工具解析。
  - 单轮工具上限扩至 `80` 项（保留尾部最新操作），转录打包与帧裁剪优先剥离旧工具输出再动工具列表；宿主机新增轻量 `os.Lstat`/WAL 指纹监听并经 `history_messages(refresh=true, in_progress=...)` 增量推送，采用单调递增 `agentHistoryWatchSeq` 防乱序并发覆盖、每轮 tick 复检策略/根目录/Agent 启用态并隔离外部访客。
- 桌面端（12T / N4）、Android 与 iOS 三端协议对齐与无闪烁实时刷新（`cmd/deskpeer/{session_agent_chat.go,session_agent_view.go,i18n.go,ui_n4/session/agent_blocks.go,uibridge/agent_cockpit_helpers.go,uibridge/agent_file_refs.go}`、`android/.../{ProtocolModels.kt,AgentCockpitModels.kt,AgentSessionController.kt,AgentStreamReducer.kt,N4AgentToolGroupCard.kt,N4AgentSessionComponents.kt}`、`ios/.../{ProtocolModels.swift,AgentSessionState.swift,AgentCockpitHelpers.swift,N4AgentChatComponents.swift}`）：
  - 三端同步兼容 `omitempty` / `decodeIfPresent` 的 `in_progress` 与 `"running"` 工具态，按 `total_messages` 绝对偏移锚定消息与工具 ID 保持展开态与实时计时稳定；统一扩展工具分类（覆盖 `commandExecution`、`fileChange`、`apply_patch`、`write_stdin`、`get_file` 等）与多文件编辑拆分计数，在运行态绝不误报「已完成」。

### English

- **Fixed**: Fixed remote Agent views showing external long-running conversations as completed while still running across Codex, Claude Code, Antigravity, Grok, and DeepSeek.
- **Fixed**: Fixed missing executed commands and edited files in remote Agent conversations, increased per-turn action retention, and displayed edited file and command counts directly in the summary bar.
- **Improved**: Added automatic live progress and text refresh when viewing ongoing external Agent conversations, keeping expanded sections and elapsed timers steady without switching conversations.

#### Technical Details

- Cross-agent active turn detection, complete tool parsing, and host live push (`L-244`: `internal/agentcli/{history_transcript_status.go,history_transcript_codex.go,history_transcript.go,native_codex_sqlite.go,native_deepseek_grok.go,parsers.go}`, `internal/agentapp/{agent_cli_history_watch.go,agent_cli_session.go,agent_cli_control.go,agent_cli_framing.go,main.go}`, `internal/protocol/agent_cli.go`):
  - Reads Codex SQLite `thread_turns` (latest turn only, tolerating missing columns and `interrupted` status) and `thread_items.completed_at_ms`, expands multi-file `fileChange`, `mcpToolCall.tool`, `webSearch`, `imageView`, and `collabAgentToolCall`; parses Codex rollout `custom_tool_call` (column-0 `apply_patch` file splitting), `local_shell_call`, `web_search_call`, `mcp_tool_call`, `magpie_reasoning`, and `event_msg:item_completed`, preferring the fresher store by `latestTS`; unifies running-turn/open-tool detection with virtual-clock recency windows across Claude Code, Antigravity, Grok, and DeepSeek (plus full DeepSeek tool restoration).
  - Raises per-turn tool retention to `80` (tail-preserving) and sheds older tool outputs before dropping tools during transcript packing and frame splitting; adds `os.Lstat`/WAL-fingerprinted host watching pushing `history_messages(refresh=true, in_progress=...)` with monotonic `agentHistoryWatchSeq` race protection, per-tick policy/agent/root re-validation, and external-guest exclusion.
- Three-client protocol parity and flicker-free live refresh (`cmd/deskpeer/{session_agent_chat.go,session_agent_view.go,i18n.go,ui_n4/session/agent_blocks.go,uibridge/agent_cockpit_helpers.go,uibridge/agent_file_refs.go}`, `android/.../{ProtocolModels.kt,AgentCockpitModels.kt,AgentSessionController.kt,AgentStreamReducer.kt,N4AgentToolGroupCard.kt,N4AgentSessionComponents.kt}`, `ios/.../{ProtocolModels.swift,AgentSessionState.swift,AgentCockpitHelpers.swift,N4AgentChatComponents.swift}`):
  - Adds backwards-compatible `in_progress` and `"running"` tool status across Go, Android, and iOS; anchors history message/tool IDs to `total_messages` offsets to preserve disclosure state and live elapsed timers; expands cross-agent tool classification (`commandExecution`, `fileChange`, `apply_patch`, `write_stdin`, `get_file`, etc.) with multi-file edit counting and distinct running vs completed activity headers.

## 0.1.73

### 中文

- **修复**：修复远程 AI Agent 运行 Codex 时看不到当前执行命令、输出内容、思考进度以及任务是否仍在运行或已停止的问题，桌面端、Android 与 iOS 同步展示实时进度与终态。
- **优化**：优化 Windows 跨网直连 macOS 与高刷新率显示器直显场景下的画面流畅度，消除周期性关键帧突刺与微丢包导致的间歇顿挫。
- **修复**：修复远控 macOS 时鼠标拖拽发卡、不跟手的问题，补齐拖拽位移与点击状态传递并消除后台权限复查造成的偶发卡顿。

#### 技术细节

- Codex 远程 AI Agent 运行中实时进度可见性（`L-242`：`internal/agentcli/{capabilities.go,codex_format.go,interactive_codex.go,parser_codex.go,parsers.go}`、`internal/agentapp/agent_cli_session.go`、`cmd/deskpeer/{session_agent*.go,i18n.go,uibridge/agent_*,ui_n4/session/agent_*}`、`android/.../{AgentCockpitModels.kt,AgentStreamReducer.kt,N4AgentLiveProgress.kt,N4AgentToolGroupCard.kt,N4AgentSessionComponents.kt,N4AgentComposerAndTools.kt}`、`ios/DeskPeerCore/.../{AgentLiveProgressHelpers.swift,AgentCockpitHelpers.swift,AgentSessionState.swift}`、`ios/DeskPeerApp/UI/N4/Screens/{N4AgentLiveProgressViews.swift,N4AgentChatComponents.swift,N4AgentSessionView.swift}`）：
  - 移除 `codex app-server` 不兼容旧版 CLI 的硬传 `--stdio` 参数，通过 `CodexRootHelpProbed` 阻止 2s 发现期超时写永久负缓存；解包 `pwsh`/`cmd`/`bash -lc` 外壳还原真实命令、格式化 `fileChange` 路径、补齐多段 `reasoning`/`plan` 分段与 `turn/plan/updated`、`item/mcpToolCall/progress`、`error(willRetry)` 等事件转发及 `finalTurnDone` 兜底；三端在运行中自动展开执行步骤、展示运行中命令尾部输出、思考实时预览与底部活动状态+计时，完成后自动折叠并显示明确终态（已完成/已停止/失败）。
- Windows 240 Hz 跨网远控 macOS 画面流畅度与鼠标拖拽修复（`L-243`：`internal/media/{gop_policy.go,darwin_vt.go,encoder_d3d11_mft_windows.go}`、`internal/agentapp/{video_pacing.go,video_rtp_common.go}`、`cmd/deskpeer/{session_video_pacing.go,session_video_rtp.go}`、`internal/input/{darwin_mouse_delta.go,input_darwin.go}`）：
  - 将 GOP-only 硬编（VideoToolbox `MaxKeyFrameInterval` 与 Windows MFT `CODECAPI_AVEncMPVGOPSize`）从 2s 全帧 IDR 调整为稳态 20s 长 GOP（高丢包 ≥5% 缩为 5s）；跨网直连（`wanDirect`）家宽场景封顶突发速率 ≤ 24 Mbps（高速对称光纤持续高码率自适应放行，关键帧仍 ≤ 24 Mbps）并对 ≥ 16 包运动/拖拽 P 帧附带 1 个轻量化 XOR FEC 包实现 0 ms 尾丢包恢复；Direct Display 快路径接入 `nextActionForMode(..., directDisplay)` 消除高刷屏子毫秒覆写；macOS 绝对/相对拖拽补齐无漂移整数 `kCGMouseEventDeltaX/Y` 与 `kCGMouseEventClickState`，`Reset()` 清零残留坐标与点击态，并将 `AXIsProcessTrusted()` 过期复查改为后台异步刷新。

### English

- **Fixed**: Restored live command execution, streaming output, thinking progress, and clear running or stopped indicators for Codex in Remote AI Agent across Desktop, Android, and iOS.
- **Improved**: Improved cross-ISP direct connection smoothness and high-refresh Direct Display frame pacing when controlling macOS from Windows, eliminating periodic keyframe spikes and micro-loss hitches.
- **Fixed**: Fixed laggy mouse dragging on macOS hosts by preserving drag motion deltas and click state and moving periodic accessibility refreshes off the input path.

#### Technical Details

- Remote AI Agent Codex live progress across Go, Desktop, Android, and iOS (`L-242`: `internal/agentcli/{capabilities.go,codex_format.go,interactive_codex.go,parser_codex.go,parsers.go}`, `internal/agentapp/agent_cli_session.go`, `cmd/deskpeer/{session_agent*.go,i18n.go,uibridge/agent_*,ui_n4/session/agent_*}`, `android/.../{AgentCockpitModels.kt,AgentStreamReducer.kt,N4AgentLiveProgress.kt,N4AgentToolGroupCard.kt,N4AgentSessionComponents.kt,N4AgentComposerAndTools.kt}`, `ios/DeskPeerCore/.../{AgentLiveProgressHelpers.swift,AgentCockpitHelpers.swift,AgentSessionState.swift}`, `ios/DeskPeerApp/UI/N4/Screens/{N4AgentLiveProgressViews.swift,N4AgentChatComponents.swift,N4AgentSessionView.swift}`):
  - Drops the incompatible `--stdio` flag on `codex app-server`, prevents 2s discovery timeouts from poisoning capability caches via `CodexRootHelpProbed`, unwraps `pwsh`/`cmd`/`bash -lc` command wrappers, formats `fileChange` paths, preserves multi-part reasoning/plan paragraphs, forwards plan/MCP/retry/status notifications with `finalTurnDone` fallback, and aligns Desktop/Android/iOS live expanded steps, live command tail output, live thinking preview, bottom status/elapsed timer, and settled auto-collapse + terminal badges.
- Windows -> macOS cross-ISP smoothness, Direct Display high-Hz pacing & macOS drag fidelity (`L-243`: `internal/media/{gop_policy.go,darwin_vt.go,encoder_d3d11_mft_windows.go}`, `internal/agentapp/{video_pacing.go,video_rtp_common.go}`, `cmd/deskpeer/{session_video_pacing.go,session_video_rtp.go}`, `internal/input/{darwin_mouse_delta.go,input_darwin.go}`):
  - Maps GOP-only hardware encoders (VideoToolbox and Windows MFT) from 2s full-IDR intervals to a calm 20s periodic GOP (5s under ≥5% loss); caps residential `wanDirect` burst/keyframe pacing at ≤ 24 Mbps while unlocking sustained high-rate non-keyframe flow on fast symmetric fiber and adds 1 lightweight XOR FEC shard to ≥ 16-packet WAN drag/motion P-frames; wires `videoPlayoutPacer.nextActionForMode(..., directDisplay)` to stop sub-millisecond `Present(0, 0)` clobbering on 240 Hz displays; and populates drift-free `kCGMouseEventDeltaX/Y` + `kCGMouseEventClickState` on macOS absolute/relative drags with clean `Reset()` hygiene and async `AXIsProcessTrusted()` refreshes.

## 0.1.72

### 中文

- **新增**：桌面端、Android 与 iOS 全面支持大文件流式传输与双向断点续传，单文件上限提升至 64 GiB，支持断线恢复与一键继续全部任务。
- **新增**：桌面端新增「局域网快传」，开启后生成高对比度二维码与临时访问链接，同一 Wi-Fi 或手机热点下的任意浏览器免装 App 即可互传文件。
- **新增**：Android 与 iOS 文件管理页新增「相册」批量上传入口，一次可选多达 100 张照片或视频直接流式传输，并支持断线续传。
- **修复**：修复设备偏好编码设为 H.264 或 HEVC 时保存丢失的问题，拦截空白设备名修改，并统一桌面端各主题的无人值守授权策略显示文案。

#### 技术细节

- 大文件流式传输与双向断点续传（PR #210、PR #211：`internal/filetransfer/{filetransfer.go,sender.go,receiver.go,receiver_state.go,resume.go,resume_rpc.go,fs_protocol.go,diskspace_*.go}`、`internal/agentapp/{files_fs.go,files_fs_resume.go}`、`cmd/deskpeer/{session_files*.go,ui_n4/session/files_view.go}`、`android/.../core/session/{FileTransferResume.kt,FileTransferReceiver.kt,FileTransferUploadRunner.kt,FileManagerController.kt}`、`ios/DeskPeerCore/.../{FileManagerState.swift,FileTransferResume.swift}`、`ios/DeskPeerApp/Session/{FileTransferCoordinator*.swift,WebRTCSessionEngine+Files.swift}`）：
  - 新增 `fs` 通道能力协商（`resume_v1`、`streaming_sha256`、`large_files`）及向旧端自动回退；单文件上限 64 GiB、文件夹批次 256 GiB，引入 `FastFingerprint`、`ResumeKey`、4 MiB 周期检查点、64 KiB 尾窗校验、磁盘剩余空间预检（+128 MiB 余量）、`skip_rel_paths` 多文件续传去重与 72 小时过期清理，且控制端 `resume_query` 严禁信任远端 `dest_dir`。
- 移动端 100 项批量相册与视频流式上传（PR #211：`android/.../{MediaPickerSupport.kt,FileUploadPickers.kt,LocalFileBrowser.kt}`、`ios/DeskPeerApp/Session/PhotoLibraryFileImporter.swift`）：
  - Android 接入 `PickMultipleVisualMedia` 并实现 `content://` 可寻址 `FileChannel` 断点续传与重名去重；iOS 接入 `PhotosPicker(maxSelectionCount: 100)` 与 `FileRepresentation` 临时分期目录流式上传及退出清理。
- 局域网扫码免装 App 快传与统一矢量二维码（PR #209：`internal/lanshare/*`、`internal/ui/desktop/kit/qrcode.go`、`internal/ui/desktop/styles/palette.go`、`cmd/deskpeer/{lanshare_controller.go,lanshare_view.go,ui_n4/lanshare/modal.go}`）：
  - 默认关闭、随机端口、128-bit 常量时间比对 Token、IP 限流、30 分钟 TTL 自动停服与累加续期、`os.OpenRoot` 下载沙盒、原子 `os.Link` 去重落盘与 4 并发/16 MiB 周期磁盘守卫；内嵌零依赖移动端网页（严格 CSP、`textContent` 防 XSS、原地更新进度条）；桌面端 12T/N4/极简三主题接入弹窗与高对比度单画布矢量 `kit.QRCode`。
- 设备元数据校验收敛、MCP 守卫与桌面策略文案统一（PR #208：`internal/store/{validation.go,store.go}`、`internal/server/handlers.go`、`internal/mcpsrv/sessions_power.go`、`cmd/deskpeer/{uibridge/bridge.go,devices_view.go,ui_n4/devices/page.go,ui_n4/settings/panels_core.go}`）：
  - 收敛 `NormalizeAuthPolicy` / `NormalizeVideoCodec` / `NormalizeDevicePreferredCodec` 与 `ErrInvalidDeviceName`，修复 `h264`/`hevc` 偏好编码丢失并保留外部授权清空别名能力；补齐 `mcpsrv` 对服务端标准值 `"pin"` 的前置守卫，并经 `uibridge.AuthPolicyLabelKey` 对齐 12T/N4 策略展示。

### English

- **New**: Added streaming large-file transfers up to 64 GiB and bidirectional resume across Desktop, Android, and iOS, with per-task Resume and one-click Resume all.
- **New**: Added desktop LAN Quick Share with high-contrast QR codes and temporary browser links for app-free file sharing over local Wi-Fi or phone hotspots.
- **New**: Added batch Photos and Videos upload for up to 100 items in Android and iOS file managers, streaming directly with resumable transfer support.
- **Fixed**: Fixed H.264 and HEVC preferred codec settings not persisting on devices, rejected blank device names, and unified unattended policy labels across desktop themes.

#### Technical Details

- Large-file streaming & bidirectional resume (PR #210, PR #211: `internal/filetransfer/{filetransfer.go,sender.go,receiver.go,receiver_state.go,resume.go,resume_rpc.go,fs_protocol.go,diskspace_*.go}`, `internal/agentapp/{files_fs.go,files_fs_resume.go}`, `cmd/deskpeer/{session_files*.go,ui_n4/session/files_view.go}`, `android/.../core/session/{FileTransferResume.kt,FileTransferReceiver.kt,FileTransferUploadRunner.kt,FileManagerController.kt}`, `ios/DeskPeerCore/.../{FileManagerState.swift,FileTransferResume.swift}`, `ios/DeskPeerApp/Session/{FileTransferCoordinator*.swift,WebRTCSessionEngine+Files.swift}`):
  - Negotiates `resume_v1`, `streaming_sha256`, and `large_files` via `fs` hello with legacy fallback; raises caps to 64 GiB per file / 256 GiB per folder batch; adds `FastFingerprint`, `ResumeKey`, 4 MiB checkpoints, 64 KiB tail checks, +128 MiB free-space guards, `skip_rel_paths` multi-file dedup, 72 h stale cleanup, and strict controller-side `approvedDownloadDirs` isolation on `resume_query`.
- Mobile 100-item batch photo/video streaming upload (PR #211: `android/.../{MediaPickerSupport.kt,FileUploadPickers.kt,LocalFileBrowser.kt}`, `ios/DeskPeerApp/Session/PhotoLibraryFileImporter.swift`):
  - Adds `PickMultipleVisualMedia` with seekable `content://` `FileChannel` resume on Android and `PhotosPicker(maxSelectionCount: 100)` with temporary `FileRepresentation` staging and cleanup on iOS.
- LAN Quick Share & unified vector QR code (PR #209: `internal/lanshare/*`, `internal/ui/desktop/kit/qrcode.go`, `internal/ui/desktop/styles/palette.go`, `cmd/deskpeer/{lanshare_controller.go,lanshare_view.go,ui_n4/lanshare/modal.go}`):
  - Opt-in temporary LAN HTTP server with 128-bit constant-time token auth, per-IP rate limiting, 30-minute auto-expiry with additive renewal, `os.OpenRoot` download sandboxing, atomic `os.Link` unique commits, 4-concurrency & 16 MiB periodic disk checks, embedded CSP-hardened mobile web UI, and high-contrast single-canvas vector `kit.QRCode` across 12T, N4, and Minimal desktop themes.
- Device metadata validation, MCP `"pin"` guard & 12T/N4 policy labels (PR #208: `internal/store/{validation.go,store.go}`, `internal/server/handlers.go`, `internal/mcpsrv/sessions_power.go`, `cmd/deskpeer/{uibridge/bridge.go,devices_view.go,ui_n4/devices/page.go,ui_n4/settings/panels_core.go}`):
  - Consolidates `NormalizeAuthPolicy` / `NormalizeVideoCodec` / `NormalizeDevicePreferredCodec` and `ErrInvalidDeviceName`, persists `h264`/`hevc` preferred codecs while preserving external grant alias clearing, guards canonical `"pin"` in `mcpsrv`, and shares `uibridge.AuthPolicyLabelKey` across 12T and N4 views.

## 0.1.71

### 中文

- **修复**：修复 Windows 安装、升级或重启时闪现黑色命令行窗口，以及重启后误唤醒 OpenCode 等桌面应用随即自动关闭的问题。
- **修复**：修复手机端控制 Windows 时在锁屏界面或部分安卓系统输入法下打字无响应、无法输入密码或 PIN 解锁的问题。

#### 技术细节

- Windows 后台子进程消黑窗与 GUI 应用探测防护（`L-240`：`internal/agentcli/{pe_subsystem.go,win_shim.go,discovery.go,discovery_paths.go,capabilities.go,probe_windows.go,runner_windows.go}`、`cmd/deskpeer/{ui_bridge_settings.go,settings_mcp.go,guest_client.go}`、`cmd/deskpeer-service/setup_install_windows.go`、`packaging/windows/installer.nsh`、`internal/{vdd/vddsetup/install_windows.go,ocr/ocr_windows.go,uiauto/uiauto_actions_windows.go,mobilebridge/adb.go,agentapp/doctor.go}`、`internal/repoguard/windows_subprocess_test.go`）：
  - 在 `resolveLaunchTarget`、`detectBuiltIn` 与 `detectCustom` 统一经 `debug/pe` 拦截 `IMAGE_SUBSYSTEM_WINDOWS_GUI`（含 PE32/PE32+ 与 `.cmd`/`.bat` 解包目标）及 UNC 网络路径，并将专用 CLI 目录排在 `%LOCALAPPDATA%\Programs\<App>` 之前；`probeCommandOutputDirectWithDirs` 挂接 `KILL_ON_JOB_CLOSE` Job Object 并在 `cmd.Cancel` 主动终止子进程树；桌面设置页仅在进入「设置 → AI Agent」时懒加载 MCP/CLI 探测。
  - 为全部 Windows 后台生产 `exec.Command*` 补齐 `CREATE_NO_WINDOW` / `mediaexec.ConfigureProcess`，并将 `installer.nsh` 防火墙规则优先收口至 `-H=windowsgui` 的 `deskpeer-service.exe setup-install/setup-uninstall`，辅以全量 `repoguard` AST 门禁。
- 移动端控制 Windows 锁屏输入与 Android 13/14+ IME 桥接修复（`L-241`：`internal/input/{win_text_policy.go,text_windows.go,input_windows.go,lock_enter.go,system_action_windows.go}`、`internal/winlock/winlock_{windows,other}.go`、`android/.../{LiveTextInput.kt,SystemImeBridge.kt}`）：
  - Windows `injectText` 在收到文本事件时先刷新桌面附着态；解锁桌面维持 `KEYEVENTF_UNICODE` 防中文输入法劫持，在 `Winlogon` 锁屏/UAC 安全桌面改走前台 `HKL` 的 `VkKeyScanExW` + `MapVirtualKeyExW` 硬件扫描码（含 Caps Lock 补偿、AZERTY 等布局兼容、已按修饰键隔离与长批次睡眠上限），`injectKey` 补齐 `WScan`，`ActionRevealPasswordPrompt` 在 `LocalSystem + DisableCAD == 0` 下经 `trySendSAS()` 解除 Ctrl+Alt+Del 屏保。
  - Android `RemoteImeEditText` 补齐 API 33/34 `commitText(..., TextAttribute?)`、`setComposingText(..., TextAttribute?)`、`setComposingRegion(..., TextAttribute?)` 与 `replaceText(...)` 覆写，经 `RemoteImeKeyEventMapper` 与 `ImePassthroughKeyTracker` 转发可打印 `KeyEvent` 同时拦截死键与硬件 `Ctrl`/`Meta`/`Alt` 组合键并消除异步双发。

### English

- **Fixed**: Prevented black console window flashes during Windows installation, upgrade, and restart, and stopped startup checks from waking and closing OpenCode or other desktop apps.
- **Fixed**: Fixed mobile typing and lock-screen PIN or password unlock on Windows, including newer Android keyboards and locked sign-in screens.

#### Technical Details

- Windows console-flash elimination & GUI PE probe protection (`L-240`: `internal/agentcli/{pe_subsystem.go,win_shim.go,discovery.go,discovery_paths.go,capabilities.go,probe_windows.go,runner_windows.go}`, `cmd/deskpeer/{ui_bridge_settings.go,settings_mcp.go,guest_client.go}`, `cmd/deskpeer-service/setup_install_windows.go`, `packaging/windows/installer.nsh`, `internal/{vdd/vddsetup/install_windows.go,ocr/ocr_windows.go,uiauto/uiauto_actions_windows.go,mobilebridge/adb.go,agentapp/doctor.go}`, `internal/repoguard/windows_subprocess_test.go`):
  - Rejects `IMAGE_SUBSYSTEM_WINDOWS_GUI` PE32/PE32+ executables (including `.cmd`/`.bat` unwrapped targets) and UNC paths uniformly across `resolveLaunchTarget`, `detectBuiltIn`, and `detectCustom`; prioritizes CLI bin directories over bare `%LOCALAPPDATA%\Programs\<App>`; attaches a `KILL_ON_JOB_CLOSE` Job Object with `cmd.Cancel` termination to direct Windows probes; and defers MCP/CLI probing until Settings -> AI Agent is opened.
  - Enforces `CREATE_NO_WINDOW` / `mediaexec.ConfigureProcess` across all production Windows background subprocesses with an AST repoguard and delegates installer firewall setup/cleanup to `-H=windowsgui` `deskpeer-service.exe` before falling back to raw `netsh`.
- Mobile-to-Windows lock-screen typing & Android 13/14+ IME bridge fixes (`L-241`: `internal/input/{win_text_policy.go,text_windows.go,input_windows.go,lock_enter.go,system_action_windows.go}`, `internal/winlock/winlock_{windows,other}.go`, `android/.../{LiveTextInput.kt,SystemImeBridge.kt}`):
  - Refreshes active desktop attachment on `"text"` events, preserves `KEYEVENTF_UNICODE` on normal unlocked desktops, and translates `Winlogon`/Lock Screen/UAC text via foreground-HKL `VkKeyScanExW` + `MapVirtualKeyExW` hardware scan codes with Caps Lock compensation, held-modifier isolation, bounded settle delays, `WScan` in `injectKey`, and `trySendSAS()` on `ActionRevealPasswordPrompt` when `DisableCAD == 0`.
  - Overrides Android API 33/34 `commitText`, `setComposingText`, `setComposingRegion`, and `replaceText` on `RemoteImeEditText`, forwards printable soft/numeric `KeyEvent`s while keeping dead keys and hardware `Ctrl`/`Meta`/`Alt` chords intact, and deduplicates async `sendKeyEvent` -> `onKeyDown` passthrough events.

## 0.1.70

### 中文

- **优化**：重写桌面端「本地光标」开关说明，明确标注 0 ms 硬件指针跟手优势及关闭后在高延迟下的卡顿影响。
- **新增**：经中继节点或高延迟连接且本地光标处于关闭状态时，在会话顶部横幅与实时诊断抽屉主动提示并提供一键开启按钮，帮助老用户快速恢复跟手体验。

#### 技术细节

- 桌面端本地光标清晰文案与中继/高延迟一键开启引导（`L-239`：`cmd/deskpeer/{session_local_cursor_hint.go,session_local_cursor_hint_test.go,session_controller.go,session_toolbar.go,session_diagnostics.go,ui_bridge_session.go,i18n.go}`、`cmd/deskpeer/uibridge/session_state.go`、`cmd/deskpeer/ui_n4/session/{popovers.go,lock_banner.go,window.go,diagnostics.go}`）：
  - 在 12T 与 N4 操作浮窗中将「本地光标」说明收紧为紧凑两行并直白揭示关闭后的高延迟发粘代价（避免撑破 296px 浮窗可视区）。
  - 在可交互桌面会话（非只看、非相对鼠标锁定）中检测到 `local=false` 且经 TURN 中继或 `RTT >= 50 ms` 时，通过 12T/N4 顶部可关闭横幅（自动避让锁屏横幅）及诊断抽屉置顶提示卡提供「一键开启本地光标」按钮，点击后持久化 `show_local_cursor=true` 并立即收起提示；Markdown 诊断同步输出 `Cursor Hint`。

### English

- **Improved**: Clarified the desktop Local cursor setting description to highlight its 0 ms hardware pointer feel and the latency impact of turning it off.
- **New**: Added a dismissible top banner and diagnostics card with a one-click enable button when Local cursor is turned off over relay or higher-latency links.

#### Technical Details

- Desktop Local cursor copy upgrade & high-latency/relay one-click enable guidance (`L-239`: `cmd/deskpeer/{session_local_cursor_hint.go,session_local_cursor_hint_test.go,session_controller.go,session_toolbar.go,session_diagnostics.go,ui_bridge_session.go,i18n.go}`, `cmd/deskpeer/uibridge/session_state.go`, `cmd/deskpeer/ui_n4/session/{popovers.go,lock_banner.go,window.go,diagnostics.go}`):
  - Replaces the old Local cursor toggle subtitle in both 12T and N4 popovers with a compact two-line explanation of its 0 ms hardware pointer advantage vs relay video-cursor lag.
  - Detects `local=false` on interactive desktop sessions over TURN relay or `RTT >= 50 ms` (excluding view-only and relative-mouse lock) and surfaces a dismissible top banner (yielding to the remote screen-lock banner) plus an above-the-fold diagnostics drawer card with one-click enable that persists `show_local_cursor=true`; exports `Cursor Hint` in Markdown diagnostics.

## 0.1.69

### 中文

- **优化**：显著加快中继连接首帧出画速度，消除强制中继模式下的额外等待与硬件编码冷启动延迟，大幅缩短停留在「等待远端主机推送画面」的时间。
- **修复**：修复经高带宽中继节点远控时突发大帧与关键帧易触发家用宽带上行丢包并反复冻帧的问题，提升中继链路画面流畅度与指针跟手性。

#### 技术细节

- 中继首帧建连加速与高带宽 TURN 家用上行微突发抑制（`L-238`：`internal/session/peer.go`、`internal/agentapp/{video_rtcp.go,video_pacing.go,video_rtp_common.go}`、`cmd/deskpeer/session_video_watchdog.go`）：
  - `ForceRelay`（`ICETransportPolicyRelay`）经 `relayAcceptanceMinWaitForOptions(true) == 0` 消除 1 s 冗余 ICE 接受等待（自动 P2P+TURN 模式维持 1 s 直连优先）。
  - 为活跃原生硬件编码器（无限 GOP、零重启 `ForceIDR`）引入 `rtcpNativeStartupForceIDRWindow = 800 ms`（带 `videoEncoderRunGen` 代际防陈旧守卫），在不计入 PLI 风暴或触发 ABR 降码率的前提下快速响应首帧 PLI（软件编码器维持 3 s `rtcpEncoderSettleWindow`）；控制端 `runVideoDecoderWatchdog` 在首帧未解码前以 `500 ms` 节奏重试首包 PLI，首帧就绪后切回 `1050 ms`。
  - `rtpStreamPacer` 冷启动平滑计数（`rtpStartupCalmMaxWindow = 6 s`）改为仅在关键帧或突发帧时递减，避免 60 fps 小 P 帧在 50 ms 内烧光配额；高带宽 TURN 冷启动限速 `16 Mbps`，大关键帧与 `> 48 KB / > 40 pkts` 重突发 P 帧及 catch-up 统一限速 `22 Mbps`，且 `paceParity` 通过 `parityRateBps()` 跟随当前帧限速，消除 50–94 Mbps 微突发导致的 `Loss=0.00%` 却反复 `reason=rtp_gap` 冻帧。

### English

- **Improved**: Significantly sped up first-frame startup over relay connections by removing unnecessary relay wait time and hardware encoder cold-start delays before the first screen appears.
- **Fixed**: Fixed intermittent video freezes and pointer sluggishness over high-bandwidth relay nodes caused by large frame and keyframe micro-bursts overflowing residential uplinks.

#### Technical Details

- Faster TURN first-frame startup & wide-TURN residential uplink micro-burst mitigation (`L-238`: `internal/session/peer.go`, `internal/agentapp/{video_rtcp.go,video_pacing.go,video_rtp_common.go}`, `cmd/deskpeer/session_video_watchdog.go`):
  - `relayAcceptanceMinWaitForOptions(true)` sets `0` wait in `ForceRelay` (`ICETransportPolicyRelay`) mode while keeping the `1 s` direct-preference window on Auto P2P+TURN sessions.
  - Introduces `rtcpNativeStartupForceIDRWindow = 800 ms` (with `videoEncoderRunGen` stale-callback protection in `armPendingKeyframeFlush`) so active native hardware encoders serve cold-start PLIs promptly without inflating `pliBurstCount` or triggering ABR halving, while software encoders retain the full `3 s` `rtcpEncoderSettleWindow`; controller `runVideoDecoderWatchdog` retries waiting PLIs every `500 ms` until the first frame decodes, then reverts to `1050 ms`.
  - Counts `startupFramesLeft` strictly on keyframes/burst frames (bounded by `rtpStartupCalmMaxWindow = 6 s`) so 60 fps small P-frames no longer exhaust cold-start calming in 50 ms; caps wide-TURN startup at `16 Mbps`, heavy `> 48 KB / > 40 pkts` P-frame bursts, large keyframes, and catch-up at `22 Mbps`, and aligns `paceParity` with `parityRateBps()` to eliminate mid-stream `rtp_gap` freezes on residential uplinks.

## 0.1.68

### 中文

- **修复**：修复经中继节点且延迟较高时鼠标指针仍被误限频导致的移动发黏、手感沉重问题，无发送积压时恢复原生高刷指针上报并同步提升诊断报告对指针通道与光标模式的可见性。
- **优化**：精简手机端远程 Agent 输入底栏，移除冗余的应用内语音识别按钮及相关麦克风与语音权限申请，统一复用系统输入法自带的语音输入能力。

#### 技术细节

- 桌面控制端高 RTT 无拥塞 TURN 指针节拍修复与光标诊断补全（`L-237`：`cmd/deskpeer/{session_pointer.go,session_diagnostics.go,display_wake_pointer_regression_test.go}`）：将 `pointerMoveCadenceForLink` 替换为按实际 SCTP 发送积压门控的 `pointerMoveCadenceForState`，在 `Pointer` / 拖拽 `Input` 通道 `BufferedAmount <= 4 KiB` 时无论是否走 TURN 或高 RTT 均保持 `4 ms`（250 Hz）/ `2 ms`（≥90 fps 500 Hz），消除 `113.5 ms` 无丢包 TURN 链路下 `12 ms` 节流引入的 `0–12 ms` 合并延迟与 `12 ms` vs `16.67 ms` 拍频抖动，仅在真实出现 `> 4 KiB` / `> 8 KiB` 积压或回退可靠 `Input` 通道时阶梯退避至 `8–16 ms`；诊断报告新增 `Pointer Channel`（打开态与 `input-fallback` 原始通道状态及当前节拍）与 `Cursor Mode`（`local` / `remoteHidden` / `relative`），并以伪时钟 `queueDragMove` 及真实 loopback `Pointer` DataChannel 回归测试锁定。
- Android / iOS 远程 Agent 应用内语音识别完整移除（`L-156`、`L-236`：删除 `android/app/src/main/java/top/syngnat/deskpeer/ui/n4/screens/N4AgentVoiceInput.kt` 与 `ios/DeskPeerApp/UI/N4/Screens/N4AgentVoiceDictation.swift`，清理 `N4AgentComposerAndTools.kt`、`N4AgentSessionScreen.kt`、`N4AgentSessionChrome.swift`、`N4AgentSessionView.swift`、`AndroidManifest.xml` 中 `RECORD_AUDIO` / 语音 `<queries>`、`Info.plist` 中 `NSMicrophoneUsageDescription` / `NSSpeechRecognitionUsageDescription` 及双端本地化字符串）：避免与系统输入法自带语音重复并移除不必要权限。

### English

- **Fixed**: Fixed sluggish and heavy pointer feel over higher-latency relay links by keeping full native pointer reporting whenever the channel has no send backlog, and added pointer channel and cursor mode details to session diagnostics.
- **Improved**: Streamlined the mobile remote Agent composer on Android and iOS by removing the redundant in-app voice button and its microphone/speech permissions in favor of system keyboard dictation.

#### Technical Details

- Desktop pointer cadence fix on uncongested high-RTT TURN links & cursor diagnostics (`L-237`: `cmd/deskpeer/{session_pointer.go,session_diagnostics.go,display_wake_pointer_regression_test.go}`): replaces RTT/relay-only throttling (`pointerMoveCadenceForLink`) with SCTP send-backlog-gated `pointerMoveCadenceForState`, preserving native `4 ms` (250 Hz) / `2 ms` (500 Hz at >=90 fps) cadence whenever `BufferedAmount <= 4 KiB` and stepping down to `8-16 ms` strictly under real send congestion or ordered `Input` fallback; adds `Pointer Channel` (including raw channel state on fallback and active cadence) and `Cursor Mode` (`local`, `remoteHidden`, `relative`) to session diagnostics with fake-clock `queueDragMove` and loopback `Pointer` DataChannel regression tests.
- Mobile remote Agent in-app voice dictation removal (`L-156`, `L-236`: removes `N4AgentVoiceInput.kt`, `N4AgentVoiceDictation.swift`, composer callbacks/buttons, Android `RECORD_AUDIO` / speech `<queries>`, iOS `NSMicrophoneUsageDescription` / `NSSpeechRecognitionUsageDescription`, and localized voice strings across Android and iOS).

## 0.1.67

### 中文

- **修复**：修复 Windows 被控端息屏或合盖状态下连接后分辨率被锁死在 1024×768 的问题，支持屏幕唤醒后自动恢复原生分辨率，且虚拟显示器不再克隆低分辨率模拟屏。
- **优化**：优化 Windows 远控在经过中继节点或屏幕唤醒后的鼠标跟手度与画面流畅度，自动恢复零拷贝采集与直出渲染，避免指针进入被控端后持续卡顿。
- **优化**：重构手机端远程 Agent 输入底栏与模型选择器布局，拆分为独立配置行与无框图标操作栏并改用内描边与自动换行，彻底消除窄屏下的胶囊边框裁切与半截横滑问题。

#### 技术细节

- Windows 息屏/合盖 1024×768 锁死根治、无头/防窥 VDD 防低分克隆与会话级锁存自愈（`L-237`：`internal/vdd/{vdd.go,vdd_headless_windows.go,vdd_ccd_windows.go,vdd_test.go}`、`internal/agentapp/{monitor_sync.go,headless_vdd.go,main.go,video_loop.go,video_rtp_common.go,video_native_pipeline.go,video_native_loop_serialized.go,control_uiauto.go,host_session.go,display_wake_regression_test.go}`、`internal/capture/dxgi_windows.go`、`cmd/deskpeer/{session_controller.go,video_presenter_bridge.go,session_pointer.go,display_wake_pointer_regression_test.go}`、`ios/DeskPeerApp/Session/WebRTCSessionEngine.swift`）：新增主机显示器拓扑动态重同步（含 0 屏建连基线、低分模拟屏异步唤醒与 `gdi-cpu` 运行期 watchdog 轮询），唤醒后自动重展原生 `videoSettings`、清零旧采集回退态并重推 `ControlMonitors`；桌面端 `applyMonitorDefaultsPreservingResolution` 保持 `Native` 随升级不误锁 `720p`，iOS 端在非空显示器同 ID 几何变更时重发设置；`vdd.SelectHeadlessMode` 拒绝 `< 1280×720` 模拟屏并覆盖 `StartHeadlessSession` 与 `StartPrivacySession`，`UpdateModes` 补到达重试且 `switchToVirtualOnly` 先尝试显式 `1920×1080`；将 `DXGI output dimensions changed` 与零尺寸帧归类暂态，区分永久像素格式不兼容与暂态 GDI 回退并支持有界冷却自动恢复 DXGI；串行采集循环区分 `< 1ms` 空转自旋与真实鼠标定时唤醒避免盲睡整帧；控制端 `ensureNativePresenterLocked` 延迟零句柄并支持暂态冷却重试，TURN / 高 RTT 链路自适应 `8–12ms` 指针发送间隔。
- Android / iOS 远程 Agent 窄屏零裁切布局与内描边重构（`L-236`：`android/app/src/main/java/top/syngnat/deskpeer/{core/session/AgentProjectTree.kt,ui/n4/screens/N4Agent*.kt}`、`android/app/src/main/res/{values,values-zh}/strings.xml`、`android/app/src/test/.../AgentProjectTreeTest.kt`、`ios/DeskPeerApp/{Resources/en.lproj/Localizable.strings,UI/N4/Screens/N4Agent*.swift}`、`ios/DeskPeerCore/...`、`internal/repoguard/mobile_agent_layout_test.go`）：将移动端 Agent 输入区拆分为全宽配置行（模型·推理强度 + 权限模式）与无框图标操作行，移除空闲外挂隔离分支条并改用自动换行推理强度胶囊与 SwiftUI 内描边 `strokeBorder`，重构 iOS PTY 顶栏并补齐跨平台 repoguard 守卫。

### English

- **Fixed**: Resolved Windows hosts getting stuck at 1024x768 after display sleep or lid closure; native resolution now recovers automatically on wake and virtual displays avoid low-res fallback modes.
- **Improved**: Improved Windows pointer responsiveness over relay links and after display wake by auto-recovering zero-copy capture and direct rendering instead of locking into slow fallbacks.
- **Improved**: Redesigned the mobile remote Agent composer and model picker into a two-row zero-clipping layout with inset borders and wrapping effort chips on Android and iOS.

#### Technical Details

- Windows sleep/lid-closed 1024x768 recovery, VDD low-res fallback rejection & session-latch self-healing (`L-237`: `internal/vdd/{vdd.go,vdd_headless_windows.go,vdd_ccd_windows.go,vdd_test.go}`, `internal/agentapp/{monitor_sync.go,headless_vdd.go,main.go,video_loop.go,video_rtp_common.go,video_native_pipeline.go,video_native_loop_serialized.go,control_uiauto.go,host_session.go,display_wake_regression_test.go}`, `internal/capture/dxgi_windows.go`, `cmd/deskpeer/{session_controller.go,video_presenter_bridge.go,session_pointer.go,display_wake_pointer_regression_test.go}`, `ios/DeskPeerApp/Session/WebRTCSessionEngine.swift`): adds host display topology re-sync (0-monitor baseline, async wake on simulated `< 1280x720` displays, live watchdog polling during `gdi-cpu`), re-expands native `videoSettings` and pushes `ControlMonitors` on wake, preserves `Native` on desktop monitor upgrades and non-empty same-ID geometry updates on iOS, filters simulated fallback modes in `vdd.SelectHeadlessMode` for both `StartHeadlessSession` and `StartPrivacySession` with `UpdateModes` arrival retries and explicit `1920x1080` CCD fallback, classifies DXGI dimension-change/zero-size errors as transient, adds bounded cooldown auto-recovery from transient GDI fallback, separates `< 1ms` fast-nil spins from timed mouse-move DXGI wakes in serialized capture, defers zero-handle and retries transient Direct Display presenter init, and adapts pointer cadence (`8-12ms`) over TURN/high-RTT links.
- Mobile remote Agent zero-clipping composer & inset-border layout redesign (`L-236`: Android `N4Agent*.kt` + `AgentProjectTree.kt`, iOS `N4Agent*.swift` + `DeskPeerCore`, `internal/repoguard/mobile_agent_layout_test.go`): splits composer into a full-width config row and borderless icon action row, replaces clipped horizontal chip bars with wrapping effort chips and SwiftUI `strokeBorder`, restructures the iOS PTY bar, and adds repoguard layout contracts.

## 0.1.66

### 中文

- **修复**：修复 Windows 远控使用 Codex 续聊时因本机桌面端或旧进程占用会话锁而报错中断的问题，支持短暂重试并在持续占用时自动继承历史上下文分叉继续对话，同时加固进程退出清理与宿主机同会话并发防重。
- **优化**：重构设置页的 Magpie 托管卡片与侧边栏计数，将由 Magpie 统一接入的客户端收纳进主卡内清晰展示（超过 6 个自动折叠并支持一键展开），消除重复托管提示及与本地直写配置冲突的移除按钮。
- **修复**：修复 AI Agent 聊天报错徽章误显示为「检测失败」的问题，以及 N4 主题顶部更新提示和更新抽屉中版本号重复出现两个 v 的显示问题。

#### 技术细节

- Codex 单写者线程锁自动重试、自动分叉、Windows Job 排空与宿主机并发防重（`L-234`：`internal/agentcli/{interactive_codex.go,runner.go,runner_windows.go,adapters.go,capabilities.go,interactive_stream_test.go}`、`internal/agentapp/{agent_cli_tasks.go,agent_cli_session.go,agent_cli_cockpit_tasks.go,agent_cli_cockpit_test.go}`）：识别 `already has an active writer` / `thread-store conflict` / `is closing; retry thread/resume`，禁止盲目 `errInteractiveFallback` 到 `codex exec resume`；在 `app-server` 与 one-shot `codex exec` 双路径实现 3 次短退避重试（全程持有统一 `activeRunState` 保证 `Cancel`/`Close`/`OpenPTY` 互斥）+ 自动 `thread/fork` / `codex exec fork` 继承完整上下文并在确认分叉后发出状态提示，正常轮次结束前尽力发送 `thread/unsubscribe`，清洗 `Reading additional input from stdin` 噪音并加固 `turn/start` 取消收尾；`runner_windows.go` 在 `reap()` 中经 `terminateAndDrainJob` 显式调用 `TerminateJobObject` 并轮询 `QueryInformationJobObject(JobObjectBasicAccountingInformation)` 排空活跃子进程；`agentTaskManager.CreateTask` 拦截同 `(agentID, conversationID)` 活跃并发任务。
- 12T / N4 Magpie 托管主卡重构、超 6 项折叠展开与 UI 文案/版本前缀修复（`L-235`：`cmd/deskpeer/{uibridge/mcp_settings_state.go,settings_mcp.go,settings_mcp_view.go,settings_mcp_magpie_test.go,ui_n4/settings/panels_mcp_magpie.go,ui_n4/settings/panels_mcp_ai_agent.go,ui_n4/settings/page.go,ui_n4/router.go,ui_n4/updater/drawer.go,ui_bridge_settings.go,update_controller.go,update_view.go,remote_update_host.go,update_view_test.go,mac_permissions_view.go,session_agent_chat.go,agent_cli_ui_test.go,i18n.go}`）：新增 `uibridge.EffectiveMCPClientCount` 统一双主题侧边栏有效客户端计数；将健康 `ManagedBy == "magpie"` 客户端收纳至 Magpie 卡片白底描边子面板（> 6 项默认折叠为 `+N 展开 / 收起`，独立局部异常子项仍保留可修复行）；分离 `"Failed"`（「失败」）与 `"Check failed"`（「检测失败」），并统一去重前导 `v/V` 消除 N4 顶部栏与更新抽屉 `vv` 前缀。

### English

- **Fixed**: Resolved Codex thread-writer lock errors on Windows with brief retry, automatic context-preserving fork continuation, cleaner process cleanup, and host same-conversation concurrency protection.
- **Improved**: Redesigned the Settings Magpie card and sidebar count to group managed clients inside the Magpie card (with +N expand/collapse beyond 6 clients) and remove redundant badges or conflicting buttons.
- **Fixed**: Fixed AI Agent error badges showing an incorrect probe-failed Chinese label and eliminated duplicate "vv" version prefixes in the N4 update button and update drawer.

#### Technical Details

- Codex single-writer lock retry, auto-fork, Windows Job Object drain & host task dedup (`L-234`: `internal/agentcli/{interactive_codex.go,runner.go,runner_windows.go,adapters.go,capabilities.go,interactive_stream_test.go}`, `internal/agentapp/{agent_cli_tasks.go,agent_cli_session.go,agent_cli_cockpit_tasks.go,agent_cli_cockpit_test.go}`): detects `already has an active writer` / `thread-store conflict` / `is closing; retry thread/resume`, prevents blind `errInteractiveFallback` to `codex exec resume`, holds a single `activeRunState` across one-shot retry/fork backoff, performs 3 bounded retries before auto-forking via `thread/fork` or `codex exec fork` (deferring the fork notice until thread confirmation), sends best-effort `thread/unsubscribe`, strips benign stdin stderr noise, drains Windows Job Objects via `TerminateJobObject` + `QueryInformationJobObject(JobObjectBasicAccountingInformation)` in `reap()`, and rejects duplicate active `(agentID, conversationID)` runs in `agentTaskManager.CreateTask`.
- 12T / N4 Magpie Hub Card redesign, >6 overflow collapse/expand, i18n separation & version prefix cleanup (`L-235`: `cmd/deskpeer/{uibridge/mcp_settings_state.go,settings_mcp*.go,ui_n4/settings/{panels_mcp_magpie.go,panels_mcp_ai_agent.go,page.go},ui_n4/router.go,ui_n4/updater/drawer.go,ui_bridge_settings.go,update_controller.go,update_view*.go,remote_update_host.go,mac_permissions_view.go,session_agent_chat.go,agent_cli_ui_test.go,i18n.go}`): adds shared `EffectiveMCPClientCount` for deduplicated sidebar counts, folds healthy Magpie-managed clients into a crisp bordered sub-panel with `MaxCollapsedMagpieClients = 6` toggle while surfacing independent local child `ConfigIssue` rows with Repair, separates `"Failed"` from `"Check failed"`, and trims leading `v/V` consistently across N4 and 12T update surfaces.

## 0.1.65

### 中文

- **新增**：跨平台自动将命令行工具注册至用户环境路径，新增与复制的 MCP 启动配置优先采用跨系统通用命令，在 Windows、macOS 与 Linux 之间通过网盘或同步工具共享配置时不再因盘符或安装目录差异报错。
- **新增**：内置对 Magpie 配置库的一键接入、跨系统失效路径诊断与自动修复，并可自动感知已由 Magpie 统一托管的外部 AI 客户端，避免重复安装冲突。
- **优化**：大幅提升 Windows 被控端关闭本地光标时的远端鼠标跟手度与刷新帧率，消除静态桌面移动指针时的采集超时卡顿。
- **修复**：修复关闭本地光标后首帧画面残留本地指针，以及无物理鼠标 Windows 主机上的光标形状隐现抖动问题。

#### 技术细节

- 跨平台 `deskpeer` PATH 注册、Magpie 一等集成与三视角零偏见 CR 加固（`L-233`：`internal/mcpsrv/{path_cli.go,path_cli_unix.go,path_cli_windows.go,path_cli_test.go,installer.go,installer_formats.go,installer_magpie.go,installer_magpie_test.go,installer_selfheal.go,installer_matrix_test.go,cli.go}`、`cmd/deskpeer/{main.go,settings_mcp.go,settings_mcp_view.go,settings_mcp_magpie_test.go,agent_upgrade_ui_test.go,i18n.go,uibridge/mcp_settings_state.go,ui_n4/settings/page.go,ui_n4/settings/panels_mcp_ai_agent.go}`、`internal/agentapp/main.go`、`packaging/windows/installer.nsh`、`internal/repoguard/windows_installer_test.go`、`docs/subsystems/mcp-and-skill.md`、`docs/architecture.md`、`README.md`、`README.zh-CN.md`）：macOS/Linux 自动在可写标准 bin 目录原子维护 `deskpeer` 软链（拒覆盖第三方文件/软链、前置第三方 `PATH` 遮蔽回退绝对路径），Windows 通过 `HKCU\Environment\Path` + `WM_SETTINGCHANGE` 与 NSIS `--mcp-path-sync`/`--mcp-path-remove` 注册 `$INSTDIR`（零额外 `.cmd`/未签名 `.exe`，守住 `L-231`）；支持 `ClientMagpie`（14 客户端矩阵，含 Antigravity `~/.gemini/config/mcp_config.json` 迁移路径），启动后台静默自愈外系统路径并保留 Magpie `shared` 本机覆写（兼容非 `stdio`、保留 `shared` 额外键、双端收敛自动清理），在 12T/N4 与 `--mcp-status` 识别 `ManagedBy="magpie"`、禁用重复直装、跳过一键全装/无损 `SetClientReadOnly` 并在双主题侧边栏同步高亮 `ConfigIssue`。
- Windows 远端光标切片轮询与首帧光标重绘修复（`L-232`，PR #199：`cmd/deskpeer/{session_video_rtp.go,session_pointer_test.go}`、`internal/capture/{dxgi_windows.go,dxgi_cursor_policy.go,dxgi_win32cursor_windows.go,dxgi_cursor_acquire_test.go,dxgi_windows_test.go}`、`internal/media/{capture_d3d11_windows.go,capture_d3d11_cursor_policy.go,capture_d3d11_win32cursor_windows.go,capture_d3d11_cursor_acquire_test.go,capture_d3d11_cursor_windows_test.go}`、`internal/input/{cursor_shape.go,cursor_shape_windows.go,cursor_shape_test.go,cursor_shape_windows_test.go}`）：`D3D11CaptureStream` 与 `DXGIDisplayStream` 在 Win32 光标兜底激活时改用 `0ms` 探测 + `2ms/10ms` 自适应切片轮询并双路径降级陈旧 DXGI 指针；首帧 `firstFrameReady` 翻转补调 `requestCursorRedraw()`；Windows 光标形状查询对称放行 `CURSOR_SUPPRESSED (0x2)`。

### English

- **New**: Automatically registers the DeskPeer CLI on the user PATH across Windows, macOS, and Linux so synced MCP configurations use a portable cross-OS command without drive letters or app bundle paths.
- **New**: Added native Magpie library integration with cross-OS path diagnostics, automatic self-healing, and managed-client detection to prevent duplicate direct MCP installs.
- **Improved**: Dramatically improved remote cursor responsiveness and frame pacing on Windows hosts when Local Cursor is turned off, eliminating timeout stalls during static desktop cursor movement.
- **Fixed**: Resolved stale local cursor arrows lingering on the first frame when Local Cursor is disabled, as well as cursor visibility flicker on headless or mouse-less Windows hosts.

#### Technical Details

- Cross-platform `deskpeer` PATH CLI registration, first-class Magpie support & 3-angle zero-bias CR hardening (`L-233`: `internal/mcpsrv/{path_cli*.go,installer*.go,cli.go}`, `cmd/deskpeer/{main.go,settings_mcp*.go,agent_upgrade_ui_test.go,i18n.go,uibridge/mcp_settings_state.go,ui_n4/settings/{page.go,panels_mcp_ai_agent.go}}`, `internal/agentapp/main.go`, `packaging/windows/installer.nsh`, `internal/repoguard/windows_installer_test.go`, `docs/subsystems/mcp-and-skill.md`, `docs/architecture.md`, `README*.md`): manages atomic `deskpeer` symlinks on macOS/Linux (never clobbering third-party files/links, falling back if shadowed earlier in `PATH`) and `HKCU\Environment\Path` + `WM_SETTINGCHANGE` + NSIS `--mcp-path-sync`/`--mcp-path-remove` on Windows (zero extra `.cmd`/unsigned `.exe`, honoring `L-231`); adds `ClientMagpie` (14-client matrix plus migrated Antigravity config path), serialized startup self-heal (`configWriteMu -> pathCLIMu`, `os.CreateTemp`) preserving Magpie `shared` overrides and non-`stdio` entries, `ManagedBy="magpie"` detection with disabled direct-install buttons, non-destructive `SetClientReadOnly`, and 12T/N4 sidebar `ConfigIssue` parity.
- Windows remote cursor sliced-acquire polling & first-frame cursor redraw (`L-232`, PR #199: `cmd/deskpeer/session_video_rtp.go`, `internal/capture/dxgi_*`, `internal/media/capture_d3d11_*`, `internal/input/cursor_shape*`): replaces full-frame `AcquireNextFrame` timeout blocking with `0ms` probe + adaptive `2ms/10ms` Win32 cursor polling and stale DXGI pointer fallback on both timeout and active-frame paths, triggers `requestCursorRedraw()` on `firstFrameReady` flip, and treats `CURSOR_SUPPRESSED (0x2)` as visible in cursor shape queries.

## 0.1.64

### 中文

- **优化**：大幅降低 Windows 主程序在火绒、冰盾、Defender 等安全软件中的静态与行为误报特征，补齐应用权限清单与完整符号信息，并将虚拟显示器驱动安装权限彻底隔离到系统服务。
- **修复**：修复同账号在手机或桌面端发起远程桌面连接时，偶发被误切入远程终端页面且无法切回桌面的问题。
- **新增**：MCP 连接支持直接输入远端 9 位设备码或临时访客码跨账号发起连接（按需走远端弹窗审批或 6 位无人值守密码，并完整遵循设备白名单与防自控保护）。
- **安全**：新增开源代码签名政策声明，为后续接入 SignPath Foundation 官方免费代码签名证书做好准备。

#### 技术细节

- Windows 防误报二进制卫生加固与三视角 CR 修复（`.github/workflows/release.yml`、`cmd/deskpeer-buildprep/{main.go,winres.go,winres_test.go}`、`cmd/deskpeer-service/{control_pipe_windows.go,setup_install_windows.go,vdd_windows.go}`、`internal/vdd/*`、`internal/vdd/vddsetup/*`、`internal/display/presenter_com_windows.go`、`internal/ocr/ocr_windows.go`、`internal/uiauto/{uiauto_actions_windows.go,uiauto_actions_windows_test.go}`、`internal/screenlock/lock_windows.go`、`internal/repoguard/windows_av_hygiene_test.go`、`CODE-SIGNING-POLICY.md`、`README.md`、`README.zh-CN.md`）：Windows 发布构建为 `DeskPeer.exe` 生成含 `<trustInfo requestedExecutionLevel="asInvoker"/>`、`Common-Controls 6.0`、双语 `VS_VERSION_INFO` 与 `MyGoIdentifier` 的 COFF `.syso` 并注入 `MYGO_LDFLAGS="-s=false -w=false"` 保留符号表与 `.zdebug_info`；将 `crypt32.dll` 证书写入与 `pnputil.exe` 拆入 `internal/vdd/vddsetup` 仅由 `cmd/deskpeer-service` 导入；移除 `ReadProcessMemory`、`rundll32.exe`、主程序冗余 `SeTcbPrivilege`/`AdjustTokenPrivileges` 以及 PowerShell `-WindowStyle Hidden -EncodedCommand` / `[ScriptBlock]::Create`，统一改为去空行 `& { ... }` 单脚本块 `stdin` 原子执行；新增 `repoguard` 传递依赖扫描与 `release.yml` PE/符号扫描门禁。
- 同账号桌面防误切无头终端与 MCP 9 位设备码回退（`L-230`：`internal/agentapp/{terminal_session.go,remote_shell_test.go}`、`cmd/deskpeer/{session_terminal.go,remote_shell_desktop_test.go}`、`android/.../{SessionEngine.kt,TerminalSessionController.kt,TerminalSessionControllerTest.kt}`、`ios/.../WebRTCSessionEngine+Terminal.swift`、`internal/mcpsrv/{guest_connect.go,guest_connect_test.go,sessions.go,sessions_ops.go,sessions_power.go,tools_schema.go,skill_deskpeer.md}`、`skills/deskpeer/SKILL.md`）：被控端仅在 `shellOnly`/`headless` 主动推送 `TerminalMsgShells`，三端客户端仅在收到活跃 PTY `ready`/输出时才提升无头态（同步对齐 iOS 锁内 `headlessMode`）；MCP 在账号设备未命中时对 9 位设备码/访客码走独立非 `trusted` `/api/v1/guest/join` 会话并严格守住 `--allow-devices`/`--allow-self` 与零 Token 泄漏；修复 `internal/updatecache/parallel_test.go` 在高负载 CI runner 上的阈值抖动。

### English

- **Improved**: Greatly reduced Windows antivirus false positives (Huorong, Bingdun, Defender) with a full app manifest, retained symbols, cleaner commands, and service-isolated driver setup.
- **Fixed**: Prevented same-account Remote Desktop sessions on Android, iOS, and Desktop from being hijacked into headless terminal mode when passive shell metadata arrives.
- **New**: Added cross-account 9-digit device code and temporary guest code fallback to MCP connections with host approval or unattended PIN support while honoring device allowlists and self-control guards.
- **Security**: Published DeskPeer's open-source Code Signing Policy to prepare for SignPath Foundation Authenticode signing.

#### Technical Details

- Windows AV hygiene hardening & 3-angle CR fixes (`.github/workflows/release.yml`, `cmd/deskpeer-buildprep/{main.go,winres.go,winres_test.go}`, `cmd/deskpeer-service/{control_pipe_windows.go,setup_install_windows.go,vdd_windows.go}`, `internal/vdd/*`, `internal/vdd/vddsetup/*`, `internal/display/presenter_com_windows.go`, `internal/ocr/ocr_windows.go`, `internal/uiauto/{uiauto_actions_windows.go,uiauto_actions_windows_test.go}`, `internal/screenlock/lock_windows.go`, `internal/repoguard/windows_av_hygiene_test.go`, `CODE-SIGNING-POLICY.md`, `README.md`, `README.zh-CN.md`): embedded a full COFF `.syso` (`asInvoker` `trustInfo`, `Common-Controls 6.0`, bilingual `VS_VERSION_INFO`, `MyGoIdentifier`) into `DeskPeer.exe` and enabled `MYGO_LDFLAGS="-s=false -w=false"` on Windows releases; isolated `crypt32.dll` certificate store writes and `pnputil.exe` into `internal/vdd/vddsetup` (imported only by `cmd/deskpeer-service`); removed `ReadProcessMemory`, `rundll32.exe`, `SeTcbPrivilege`/`AdjustTokenPrivileges` from `DeskPeer.exe`, and replaced PowerShell `-WindowStyle Hidden -EncodedCommand` / `[ScriptBlock]::Create` with atomic single-block `& { ... }` stdin execution; enforced via `repoguard` transitive dependency scans and `release.yml` post-build PE/symbol checks.
- Desktop headless-hijack prevention & MCP 9-digit guest fallback (`L-230`: `internal/agentapp/{terminal_session.go,remote_shell_test.go}`, `cmd/deskpeer/{session_terminal.go,remote_shell_desktop_test.go}`, `android/.../{SessionEngine.kt,TerminalSessionController.kt,TerminalSessionControllerTest.kt}`, `ios/.../WebRTCSessionEngine+Terminal.swift`, `internal/mcpsrv/{guest_connect.go,guest_connect_test.go,sessions.go,sessions_ops.go,sessions_power.go,tools_schema.go,skill_deskpeer.md}`, `skills/deskpeer/SKILL.md`): gated unsolicited `TerminalMsgShells` pushes to `shellOnly`/`headless` sessions, required active PTY `ready`/output on all 3 clients before headless promotion (syncing iOS lock-protected `headlessMode`), added isolated non-`trusted` `/api/v1/guest/join` fallback in `mcpsrv` honoring `--allow-devices`/`--allow-self`, and stabilized `internal/updatecache/parallel_test.go` on noisy CI runners.

## 0.1.63

### 中文

- **新增**：内置 MCP 服务全面升级，新增宿主机本地文字识别、差异省流量截屏与智能等待，让外部 AI 更省算力且无需盲等。
- **新增**：支持将远端应用窗口隔屏移动至虚拟显示器，并新增不抢占物理鼠标焦点的后台语义控件操作与持久化交互式终端。
- **新增**：扩展远程文件套件（详情校验、递归搜索、移动重命名、原地文本替换与回收站安全删除）及多机异步并发后台任务编排。
- **新增**：新增宿主机 Android 设备桥接控制，外部 AI 可直接查看并操作连接在远端电脑上的测试手机与模拟器。
- **安全**：桌面端设置新增应用级安全围栏（默认拦截密码管理器、聊天与钱包类敏感应用，支持切换严格白名单）及本地 AI 操作审计时间线。

#### 技术细节

- DeskPeer MCP + Skill P2+ 全栈升级与三视角零偏见 CR 加固（`internal/protocol/{datachannel.go,uiauto.go}`、`android/.../ProtocolModels.kt`、`ios/.../ProtocolModels.swift`、`internal/ocr/*`、`internal/uiauto/uiauto_actions*`、`internal/mobilebridge/adb.go`、`internal/filetransfer/{fs_protocol.go,fs_extended.go,fs_trash_*}`、`internal/hostsession/{mcp_guardrails.go,mcp_audit.go}`、`internal/agentapp/{main.go,control_p2.go,control_screenshot.go,control_uiauto.go,files_fs.go}`、`internal/mcpsrv/{server.go,types.go,sessions.go,sessions_ops.go,sessions_power.go,sessions_p2.go,shell_pty.go,jobs.go,prompts.go,tools_schema.go,tools_exec.go,skill_deskpeer.md}`、`skills/deskpeer/SKILL.md`、`cmd/deskpeer/{uibridge/mcp_settings_state.go,settings_mcp.go,settings_mcp_guardrails*.go,settings_mcp_view.go,ui_n4/settings/panels_mcp_*,i18n.go}`、`README.md`、`README.zh-CN.md`）：新增 20 个 MCP 工具（总计 49 工具）、4 个实时资源（`deskpeer://audit`、`guardrails`、`jobs`、`windows`）与 4 套内置 Prompt 剧本；实现三端零 CGO 原生 OCR（WinRT OCR / Apple Vision / Tesseract）、`diff_only` 0 视觉 Token / 1:1 裁剪坐标对齐与 `wait_for`（含超时不误报回归）；实现 Windows（Win32 + UIA 回退、`GetAncestor` 窗口归属校验、`runtime.KeepAlive`、自动复选框单次切换）/ macOS（AXUIElement + PID 归属校验）/ Linux（`atspi:` 路径树与操作 + 密码脱敏）后台移窗与语义 UI 操控；补齐持久化 256 KiB 滚动缓存 PTY 状态机与 `RequestID` 隔离、跨平台祖先软链拒绝与无静默永久降级的回收站安全删除、`fitMobileActionControlMessage` 48 KiB 外层 SCTP 帧裁剪、ADB 参数正则防注入与 `LocalSystem` / `SanitizeChildEnv` 加固、桌面端 12T/N4 浅深双主题围栏与审计 UI（含真实点击测试），以及双语 README 与四张架构图更新。

### English

- **New**: Upgraded the built-in MCP server with native host OCR, token-saving diff screenshots, and smart waiting so external AI assistants work faster without blind polling.
- **New**: Added window routing onto virtual or secondary displays, background semantic UI control actions that do not steal the physical cursor, and persistent interactive PTY shells.
- **New**: Added extended remote file tools (metadata with checksums, recursive search, move, atomic text patching, and trash-safe deletion) plus parallel multi-machine async jobs.
- **New**: Added a host Android device bridge so external AI tools can inspect screens, redacted UI trees, and control phones or emulators attached to a remote computer.
- **Security**: Added editable AI app guardrails (default sensitive-app blacklist plus strict whitelist mode) and a local AI action audit timeline in Desktop Settings.

#### Technical Details

- DeskPeer MCP + Skill P2+ full-stack upgrade & 3-angle zero-bias CR hardening (`internal/protocol/{datachannel.go,uiauto.go}`, `android/.../ProtocolModels.kt`, `ios/.../ProtocolModels.swift`, `internal/ocr/*`, `internal/uiauto/uiauto_actions*`, `internal/mobilebridge/adb.go`, `internal/filetransfer/{fs_protocol.go,fs_extended.go,fs_trash_*}`, `internal/hostsession/{mcp_guardrails.go,mcp_audit.go}`, `internal/agentapp/{main.go,control_p2.go,control_screenshot.go,control_uiauto.go,files_fs.go}`, `internal/mcpsrv/{server.go,types.go,sessions.go,sessions_ops.go,sessions_power.go,sessions_p2.go,shell_pty.go,jobs.go,prompts.go,tools_schema.go,tools_exec.go,skill_deskpeer.md}`, `skills/deskpeer/SKILL.md`, `cmd/deskpeer/{uibridge/mcp_settings_state.go,settings_mcp.go,settings_mcp_guardrails*.go,settings_mcp_view.go,ui_n4/settings/panels_mcp_*,i18n.go}`, `README.md`, `README.zh-CN.md`): added 20 MCP tools (49 total), 4 live MCP resources (`deskpeer://audit`, `guardrails`, `jobs`, `windows`), and 4 workflow prompts; implemented zero-CGO native OCR (WinRT OCR / Apple Vision / Tesseract), `diff_only` zero-vision-token snapshots with strict 1:1 crop math, and `wait_for` with timeout regression guards; added Windows (Win32 + UIA fallback, `GetAncestor` containment, `runtime.KeepAlive`, auto-checkbox single-toggle), macOS (AXUIElement + PID containment), and Linux (`atspi:` path tree + action + password redaction) background window routing and semantic UI actions; hardened persistent PTY (`RequestID` matching, `termExecMu` serialization, single-side resize), symlink-chain rejection and non-silent trash delete (`EXDEV` safe cross-device copy), 48 KiB outer SCTP framing (`fitMobileActionControlMessage`), strict ADB injection regex + `LocalSystem`/`SanitizeChildEnv` guards, Desktop 12T/N4 guardrails & audit UI with real `ui.Tester.Click` tests, and bilingual READMEs with 4 architecture illustrations.

## 0.1.62

### 中文

- **修复**：修复远程 AI Agent 模式下 Antigravity 会话列表混入大量隐藏的后台工作流与子代理任务的问题，列表与电脑端保持一致。
- **修复**：修复 Antigravity 已归档会话仍显示在活跃列表中的问题，现可准确同步归档与取消归档状态及重命名标题，支持按活跃与已归档筛选查看。

#### 技术细节

- Antigravity 会话发现与归档注解同步（`internal/agentcli/{native_agy.go,native_agy_annotations.go,native_agy_pbtxt.go,native_agy_import.go,native_workspaces.go,history.go}`）：`scanAntigravityConversationDB` 经单次 fail-closed `sqliteTableColumns` 探测后过滤非空 `agent_name`、`parent_conversation_id`、`spawner_conversation_id`、文本/整数形态的 `non_top_level` 与 `NULL` 安全的 `NOT EXISTS (... conversation_parents)`，跨 `antigravity`/`antigravity-cli` 共享 `hiddenIDs` 防止旧镜像行回流，并以独立活跃/归档配额消除大库截断饿死；新增无依赖 `.pbtxt` 顶层词法解析器读取 `annotations/<id>.pbtxt` 中的 `archived`、`title` 与 `(seconds, nanos)` 归档时间戳，按 `archival_status_timestamp` → `modTime`（导入快照 `os.Chtimes` 保源时间）→ `last_user_view_time` 合并双库注解，统一目录/文件非符号链接与非重解析点校验及打开后 `os.SameFile`/64 KiB 超长拦截，并对落单 DeskPeer `agy` 历史记录补齐归档状态对齐。

### English

- **Fixed**: Filtered hidden background workflow and subagent conversations out of the Remote AI Agent Antigravity session list so it matches the desktop sidebar.
- **Fixed**: Synced Antigravity archived, unarchived, and renamed conversation metadata so archived chats move out of Active and work cleanly with Active and Archived filters.

#### Technical Details

- Antigravity session filtering & annotation archive sync (`internal/agentcli/{native_agy.go,native_agy_annotations.go,native_agy_pbtxt.go,native_agy_import.go,native_workspaces.go,history.go}`): hardened `scanAntigravityConversationDB` with single-pass fail-closed `sqliteTableColumns` checks, filtering non-empty `agent_name`, `parent_conversation_id`, `spawner_conversation_id`, text/int `non_top_level`, and NULL-safe `NOT EXISTS` against `conversation_parents`, sharing `hiddenIDs` across `antigravity`/`antigravity-cli` DBs and tracking independent active/archived quotas to prevent starvation; added a zero-dependency top-level `.pbtxt` scanner for `annotations/<id>.pbtxt` (`archived`, sanitized `title`, `(seconds, nanos)` timestamps) with symmetric non-symlink/non-reparse validation, post-open `os.SameFile` + 64 KiB truncation guards, `ModTime`-preserving import snapshots, and direct DeskPeer-only history reconciliation.

## 0.1.61

### 中文

- **修复**：修复 Windows 上部分智能体工具漏检（包括通过多版本节点管理器安装的工具）以及错误识别其他同名程序的问题。
- **修复**：修复安装 Antigravity 后误报已安装 Gemini 命令行工具的问题，并统一桌面端与命令行工具的客户端检测结果。
- **优化**：优化桌面端 MCP 一键安装界面，未检测到的客户端默认折叠并禁用安装按钮，仅支持 MCP 的工具不再误标技能包。
- **优化**：白名单智能体与 MCP 客户端列表改为优先置顶已检测项目，状态一目了然。

#### 技术细节

- Windows AI Agent 发现与垫片安全加固（`internal/agentcli/{discovery.go,discovery_paths.go,win_shim.go}`）：`ResolveWindowsNpmShim` 新增对现代原生 `.exe` npm 垫片（如 `@anthropic-ai/claude-code` 2.x 的 `"%dp0%\node_modules\...\claude.exe" %*`）的零 `cmd /c` 直接解包，精确校验前缀、`node_modules` 锚定、`Mode().IsRegular()` 与本地盘符路径；`extraSearchDirsForWithWindowsNVM` 补充 `NVM_SYMLINK` / `NVM_HOME` / `%APPDATA%\nvm` 语义化降序版本目录回退扫描（排在 Codex Desktop MSIX 之后以免旧 nvm 覆盖新版 Desktop CLI，含 `LocalSystem` fail-closed 环境变量读取、8.3 短路径规范化、裸盘符与重解析点拦截）；`KindCursor` 通用别名 `agent` 增加相邻父目录与版本横幅分词校验，阻止 `~/.grok/bin/agent.exe`（`grok`）与 `datadog-agent`/`grafana-agent`/`ssh-agent` 等误识别，同时避免按祖先用户名误杀。
- MCP 客户端检测精度、桌面 12T/N4 门控交互与 CLI 对齐（`internal/mcpsrv/{installer.go,cli.go}`、`cmd/deskpeer/{main.go,settings_mcp.go,settings_mcp_view.go,settings_agent_cli.go,ui_n4/settings/panels_mcp_ai_agent.go,uibridge/mcp_settings_state.go,i18n.go}`）：`detectClientPresent` 移除 `ClientGeminiCLI` 对共享 `~/.gemini` 父目录的误判，改用 Gemini CLI 专属配置/凭据标记与公共 `DetectedCLIsFromAgents`/`DetectHostCLIs` 联动；`Install All Detected` 与 `--mcp-install --client=detected` 在零检出时 fail-closed 不再伪造默认配置；桌面 12T/N4 按「已安装 → 已检测 → 未检测到」稳定排序、默认折叠未检测客户端并禁用其安装按钮、无 `SkillPath` 客户端按钮与单/批量成功文案统一区分 `Install MCP` vs `Install MCP + Skill`、零检出提示改用中性态，并同步按已检测优先排序白名单 AI Agent；新增 `settingsStateMu` 消除 `a.agentCLI`/`a.mcp` 跨协程初始化竞态并消除 MCP `Refresh` 双重刷新。

### English

- **Fixed**: Fixed missing AI agent detection on Windows (including tools installed via multi-version Node managers) and prevented unrelated binaries with generic names from being misidentified as Cursor Agent.
- **Fixed**: Stopped reporting Gemini CLI as detected solely because Antigravity created a shared config folder, keeping desktop and CLI client detection consistent.
- **Improved**: Refined the Desktop MCP setup panel so undetected clients collapse by default with disabled buttons, and MCP-only tools no longer show Skill labels.
- **Improved**: Sorted detected entries to the top in both the MCP client installer and the Whitelisted AI Agents list for faster scanning.

#### Technical Details

- Windows AI Agent discovery & native npm shim hardening (`internal/agentcli/{discovery.go,discovery_paths.go,win_shim.go}`): extended `ResolveWindowsNpmShim` to unwrap direct native `.exe` npm shims (such as `@anthropic-ai/claude-code` 2.x `"%dp0%\node_modules\...\claude.exe" %*`) without `cmd /c` while enforcing exact prefix matching, `node_modules` directory-tree anchoring, `Mode().IsRegular()`, and local-drive checks; added `NVM_SYMLINK`/`NVM_HOME`/`%APPDATA%\nvm` semver fallback discovery after Codex Desktop MSIX (with `LocalSystem` fail-closed env lookup, Windows 8.3 short-path canonicalization, bare-drive rejection, and reparse-point guards); added immediate-parent and hyphen/underscore-aware version banner filtering for Cursor's generic `agent` alias to block `~/.grok/bin/agent.exe` and other non-Cursor agents without false-excluding matching ancestor usernames.
- Accurate MCP client presence, Desktop 12T/N4 gating & CLI parity (`internal/mcpsrv/{installer.go,cli.go}`, `cmd/deskpeer/{main.go,settings_mcp.go,settings_mcp_view.go,settings_agent_cli.go,ui_n4/settings/panels_mcp_ai_agent.go,uibridge/mcp_settings_state.go,i18n.go}`): stopped `detectClientPresent` from treating the shared `~/.gemini` parent folder as Gemini CLI, unified host CLI detection via `DetectedCLIsFromAgents`/`DetectHostCLIs` across Desktop and `--mcp-install`/`--mcp-status`, made zero-detected bulk install fail-closed, sorted installed/detected clients and whitelisted agents first, collapsed undetected MCP clients behind a toggle with disabled buttons, distinguished `Install MCP` vs `Install MCP + Skill` labels/messages (with neutral empty-result banners), and synchronized `a.agentCLI`/`a.mcp` access with `settingsStateMu` plus single-flight refresh chaining.

## 0.1.60

### 中文

- **新增**：内置 MCP 服务升级支持窗口列表与聚焦、原生界面控件树、局部高清裁剪与光标定位截屏、多步动作批量执行及加密端口转发。
- **新增**：MCP 一键配置扩展至 13 款主流 AI 编程工具并支持更新后自动修复启动路径，被控端新增 AI 实时控制悬浮提示与快捷键紧急暂停。
- **优化**：MCP 支持单会话同时操作画面、终端、文件、智能体与端口转发并按设备名称自动复用连接，大幅减少多轮操作耗时。
- **优化**：远程 AI Agent 模式支持免配目录白名单直接浏览并选择被控电脑的磁盘与文件夹，连接即用更省心。

#### 技术细节

- 远程 AI Agent 免手动白名单直选宿主机磁盘/目录与零磁盘策略污染（`internal/agentcli/policy.go`、`internal/filetransfer/fs_local.go`、`internal/agentapp/{agent_cli_control.go,approval.go,unattended_request.go}`、Desktop `12T`+`N4` 设置与会话工作区弹窗、Android `AgentProjectTree.kt`、iOS `AgentProjectTree.swift`+`N4`）：受信任机主与获批会话通过 `ExpandOwnerPolicyForHostDrives` + `ListLocalDriveRoots`（Windows 下启用 `SEM_FAILCRITICALERRORS` 跳过 `DRIVE_REMOTE` 网络映射盘并在 `LocalSystem` 下模拟活动控制台用户）在内存中直接开放本机盘符与目录树浏览，`add_root` 仅在会话内存态生效、绝不反写污染磁盘 `agent-cli-policy.json`，停用后台自动扫描 `DiscoveredWorkspaces` 并移除全三端冗余手动目录白名单配置区。
- DeskPeer MCP P0+P1 原生控件树、批处理、全通道复用、13 客户端自愈安装器与被控端 AI 实时状态栏（`internal/protocol/{datachannel.go,uiauto.go}`、`internal/uiauto/*`、`internal/agentapp/{control_screenshot.go,control_uiauto.go,main.go,agent_cli_session.go,terminal_session.go}`、`internal/mcpsrv/{types.go,tools_schema.go,tools_exec.go,sessions.go,sessions_ops.go,sessions_power.go,installer.go,installer_selfheal.go,skill_deskpeer.md}`、`skills/deskpeer/SKILL.md`、`internal/hostsession/ai_mcp.go`、`cmd/deskpeer/{host_session.go,host_overlay_dock.go,host_overlay_ai.go,settings_mcp.go}`、`cmd/deskpeer/ui_n4/host/{overlay.go,overlay_ai.go}`）：新增跨平台顶层窗口列举/唤醒与有界无障碍 UI 控件树（`deskpeer_list_windows`、`deskpeer_focus_window`、`deskpeer_ui_tree`，单帧严格 `≤ 48 KiB`、`LocalSystem` Session 0/`Winlogon` fail-closed、密码框脱敏，并在全屏缩放截图后自动经 `syncNativeCoordinateSpace` 恢复原生显示器像素坐标基准）；`deskpeer_screenshot` 支持原生 1:1 局部裁剪（`crop_x/y/w/h`）与高对比光标准星（`draw_cursor`）；新增遇错即停的 `deskpeer_batch_actions` 与动作后延时回传截图 `after_screenshot_ms`；打通 `desktop`/`omni` 单会话全通道（屏幕键鼠 + PTY Shell + 文件 + 远程 AI Agent + 基于 `portforward.Mux` 仅绑定 `127.0.0.1` 的加密 `deskpeer_port_forward_start/list/stop`）及 `device_name`/`device_id` 会话自动复用、`privacy_curtain` 与 `virtual_display` 建连开关（`--readonly` 全量拦截写工具并强制 `ViewOnly`）；一键无损安装扩展至 13 款客户端（Claude Code、Claude Desktop、Codex、Antigravity、Cursor、Windsurf、VS Code Copilot、Zed、Cline、Roo Code、Continue、Gemini CLI、OpenCode）并在桌面端启动时自动自愈版本化可执行路径漂移；被控端 `12T` 与 `N4` 悬浮窗新增 AI MCP 实时状态徽标、最近动作摘要及 `Ctrl+Alt+P` 紧急暂停输入。

### English

- **New**: Upgraded built-in MCP server with window listing and focusing, native UI control tree inspection, region-cropped cursor screenshots, batch actions, and encrypted port forwarding.
- **New**: Expanded one-click MCP and Skill setup to 13 AI coding tools with automatic path self-healing across app updates, plus a live host AI control HUD with instant hotkey input pause.
- **Improved**: Enabled single-session multi-channel MCP control across desktop, shell, files, AI agents, and port forwarding with automatic session reuse by device name.
- **Improved**: Simplified Remote AI Agent workspace selection with direct host drive and folder browsing, removing manual directory whitelist setup.

#### Technical Details

- Zero-manual-whitelist Remote AI Agent host drive/folder browsing & policy hygiene (`internal/agentcli/policy.go`, `internal/filetransfer/fs_local.go`, `internal/agentapp/{agent_cli_control.go,approval.go,unattended_request.go}`, Desktop `12T`+`N4` settings and workspace modal, Android `AgentProjectTree.kt`, iOS `AgentProjectTree.swift`+`N4`): expanded in-memory host local drive roots for authorized sessions (`ExpandOwnerPolicyForHostDrives` + `ListLocalDriveRoots`, skipping `DRIVE_REMOTE` SMB shares with `SEM_FAILCRITICALERRORS` and console-user impersonation under `LocalSystem`), kept `add_root` transient in memory without polluting `agent-cli-policy.json` on disk, disabled `DiscoveredWorkspaces` auto-scanning, and removed manual directory whitelist cards across Desktop, Android, and iOS.
- DeskPeer MCP P0+P1 UI Accessibility Tree, Batch Actions, Omni Multi-Channel, 13-Client Self-Healing Installer & Host AI HUD (`internal/protocol/{datachannel.go,uiauto.go}`, `internal/uiauto/*`, `internal/agentapp/{control_screenshot.go,control_uiauto.go,main.go,agent_cli_session.go,terminal_session.go}`, `internal/mcpsrv/{types.go,tools_schema.go,tools_exec.go,sessions.go,sessions_ops.go,sessions_power.go,installer.go,installer_selfheal.go,skill_deskpeer.md}`, `skills/deskpeer/SKILL.md`, `internal/hostsession/ai_mcp.go`, `cmd/deskpeer/{host_session.go,host_overlay_dock.go,host_overlay_ai.go,settings_mcp.go}`, `cmd/deskpeer/ui_n4/host/{overlay.go,overlay_ai.go}`): implemented OS window listing/focusing and bounded UI accessibility tree inspection (`deskpeer_list_windows`, `deskpeer_focus_window`, `deskpeer_ui_tree` with 48 KiB SCTP frame cap, `LocalSystem` Session 0/`Winlogon` fail-closed guards, password field redaction, and `syncNativeCoordinateSpace` native coordinate reset after downscaled full screenshots); added native 1:1 region cropping (`crop_x/y/w/h`) and high-contrast cursor reticle (`draw_cursor`) to `deskpeer_screenshot`; added sequential early-stop `deskpeer_batch_actions` and `after_screenshot_ms`; unified `desktop`/`omni` multi-channel sessions (screen/input + PTY shell + files + Remote AI Agent + `127.0.0.1`-only E2EE `deskpeer_port_forward_start/list/stop` via `portforward.Mux`) with `device_name`/`device_id` session auto-reuse and `privacy_curtain` / `virtual_display` connect options (strictly gated under `--readonly`); expanded non-destructive MCP & Skill installer to 13 AI clients with startup binary-path self-healing across Squirrel/AppTranslocation updates; added host `12T` & `N4` live AI MCP status HUD with recent action summary and `Ctrl+Alt+P` emergency input pause.

## 0.1.59

### 中文

- **新增**：内置 MCP 服务与官方 AI 技能包，支持将 DeskPeer 一键接入主流 AI 编程助手，让 AI 通过端到端加密通道远程截屏、键鼠控制、传输文件、执行终端与跨设备委派任务。
- **新增**：远程 AI Agent 模式扩展至 14 款主流内置智能体与通用双向协议自定义接入，新增多智能体隔离分支并行对比竞技场、运行中消息排队与即时打断转向功能。
- **新增**：远程 AI Agent 会话内置完整代码暂存、提交与切分支面板、远端主机智能体管理、脱敏工作区上下文检视、历史会话置顶删除及对话导出能力。
- **优化**：全平台统一更名为「远程 AI Agent」，并在桌面端设置中新增独立「AI Agent」配置页，跨桌面与移动端操作更直观一致。

#### 技术细节

- DeskPeer MCP Server、官方 Agent Skill 与按需屏幕快照控制通道（`internal/mcpsrv/*`、`skills/deskpeer/SKILL.md`、`internal/agentapp/control_screenshot.go`、`cmd/deskpeer/{settings_mcp*,console_windows.go,ui_n4/settings/panels_mcp_ai_agent.go}`）：新增零 UI 纯 Go JSON-RPC 2.0 stdio MCP 服务（`DeskPeer --mcp` / `deskpeer-agent mcp`，提供 21 个工具与 `deskpeer://devices`、`deskpeer://sessions`、`deskpeer://skill` 3 个资源），支持 Claude Code、OpenAI Codex、Antigravity、Cursor、Gemini CLI、OpenCode 六大客户端无损配置合并安装/卸载与 `--read-only` / `--allow-devices` 门禁；`AuthManager` 通过 `/api/v1/auth/agent-session` 派生独立 `deskpeer-mcp-session.json` 会话（遵循 `L-070` 不抢占桌面端单次刷新令牌）；`ControlScreenshotRequest/Chunk/Error` 受 `permissions.Screen` 与隐私屏保护并以 32 KiB 原始分块传输（低于 SCTP 64 KiB 上限，重组端设活跃 waiter 校验与 8 MiB / 256 片安全上限）；Windows `-H=windowsgui` 交互式 `--mcp-*` 命令按需 `AttachConsole(ATTACH_PARENT_PROCESS)` 挂载父终端且不干扰管道。
- 14 款内置 AI Agent、通用 ACP 2.0 双向引擎与全三端会话全面升级（`internal/protocol/{agent_cli.go,agent_cli_upgrade.go,datachannel.go}`、`internal/agentcli/{adapters_extended.go,interactive_acp.go,git_actions.go,git_worktree.go,workspace_context.go,session_meta.go}`、`internal/agentapp/agent_cli_{manage,git_worktree,context_meta,session,uploads}.go`、Desktop 12T+N4、Android `ProtocolModels.kt`+N4、iOS `ProtocolModels.swift`+N4）：扩展内置适配 OpenCode、Cursor、GitHub Copilot、Kimi、Qwen Code、Goose、Kiro、Aider 及自定义 `acp` 模式；新增消息排队与无竞态取消转向（Queue & Steer）、同账号可信主人远程管理主机 Agent（含 `agentPolicyMu`、`LocalSystem` 活跃用户守卫与实时吊销）、完整 Git 暂存/提交/消歧切分支、子目录白名单校验的 Git Worktree 隔离（含附件镜像与 `merge-base` 提交补丁捕获）及多 Agent 竞技场（Arena）、仅暴露服务名零密钥泄露的 `workspace_context`（`L-076`，对非信任会话屏蔽宿主 Home 目录）以及会话置顶/软删与 Markdown 导出。

### English

- **New**: Built-in MCP server and official AI Skill with one-click setup for major AI coding tools, enabling encrypted remote screenshots, mouse and keyboard actions, file transfer, and remote tasks.
- **New**: Expanded Remote AI Agent mode to 14 built-in agents plus universal custom agent support, adding isolated worktree Multi-Agent Arena comparisons, message queuing, and live turn steering.
- **New**: Added in-session staging, commit, and branch switching, remote host agent management, sanitized workspace context inspection, session pinning and deletion, and transcript export.
- **Improved**: Renamed the remote agent mode to Remote AI Agent across Desktop, Android, and iOS, and added a dedicated AI Agent tab in Desktop Settings.

#### Technical Details

- DeskPeer MCP Server, Official Agent Skill & on-demand screenshot RPC (`internal/mcpsrv/*`, `skills/deskpeer/SKILL.md`, `internal/agentapp/control_screenshot.go`, `cmd/deskpeer/{settings_mcp*,console_windows.go,ui_n4/settings/panels_mcp_ai_agent.go}`): implemented a pure-Go zero-UI JSON-RPC 2.0 stdio MCP server (`DeskPeer --mcp` / `deskpeer-agent mcp`) with 21 tools and 3 resources (`deskpeer://devices`, `deskpeer://sessions`, `deskpeer://skill`), non-destructive 6-client installer/uninstaller (Claude Code, Codex, Antigravity, Cursor, Gemini CLI, OpenCode), `--read-only` / `--allow-devices` policy gates, isolated `/api/v1/auth/agent-session` token minting (`deskpeer-mcp-session.json`, preserving `L-070`), `permissions.Screen`-gated 32 KiB chunked JPEG snapshot capture with 8 MiB / 256-chunk bounds, multi-line `cmd.exe`/PowerShell sentinel wrapping, and Windows `-H=windowsgui` parent-console attachment for interactive CLI flags.
- 14 Built-in AI Agents, Universal ACP 2.0 engine & 3-client session upgrades (`internal/protocol/{agent_cli.go,agent_cli_upgrade.go,datachannel.go}`, `internal/agentcli/{adapters_extended.go,interactive_acp.go,git_actions.go,git_worktree.go,workspace_context.go,session_meta.go}`, `internal/agentapp/agent_cli_{manage,git_worktree,context_meta,session,uploads}.go`, Desktop 12T+N4, Android Compose, iOS SwiftUI): added built-in adapters for OpenCode, Cursor, Copilot, Kimi, Qwen, Goose, Kiro, and Aider plus custom `acp` mode; implemented race-free Queue & Steer, owner-gated remote host agent management (`canManageAgentRoots` + `agentPolicyMu` + live workload revocation), Git stage/commit/disambiguated branch checkout, `AllowedRoots`-validated Git worktree isolation with staged attachment mirroring, `merge-base` committed-diff capture, and Multi-Agent Arena, secret-free Workspace Context Inspector (`L-076` with owner-home isolation), session pin/soft-delete metadata, and Markdown transcript export.

## 0.1.58

### 中文

- **修复**：修复 Windows 被控端仅安装 Codex 桌面客户端（未单独安装命令行工具）时，远端 Agent 模式无法选择 Codex 的问题，自动识别桌面客户端内置版本并在更新后保持可用。

#### 技术细节

- Windows/跨平台 Codex Desktop 内置 CLI 发现与服务模式安全加固（`L-227`，`internal/agentcli/{discovery.go,discovery_catalog.go,discovery_codex.go,discovery_codex_paths.go,discovery_codex_windows.go,discovery_codex_other.go,discovery_paths.go}`、`internal/winlock/{console_user_windows.go,console_user_other.go}`）：`DeskPeerService`（`LocalSystem`）下通过 `ActiveConsoleUserSID()` / `ServiceOwnerSID()`（大小写无关去重）直接读取 `HKEY_USERS\<SID>_Classes\Local Settings\...\AppModel\Repository\Packages`（兼容非 C 盘与变体包名，严格排除 `OpenAI.CodexPrimaryRuntime*`），结合 `ProgramFiles\WindowsApps`、`codex://` 协议与卸载项、独立桌面安装目录（`Programs\OpenAI\Codex`、`Codex\app-*\resources`）以及用户目录解压副本（`%LOCALAPPDATA%\OpenAI\Codex\bin\<hash>` 按修改时间倒序与 `LocalCache`），并补充 macOS `Contents/Resources/bin`、Linux 桌面目录、`CODEX_CLI_PATH`（含 `LocalSystem` 活动控制台用户环境 `ActiveConsoleUserEnvVar`）及失效旧版 `WindowsApps\OpenAI.Codex_*` 显式路径自动回退；所有注册表/环境变量路径严格拒绝 UNC（`\\...`、`//...`、`\\?\UNC\...`）与相对路径，用户可写目录与文件读取统一经控制台用户模拟 + `RejectReparsePointPath` 防护；将版本探测超时调整为 `3s` 并为发现期 Codex 能力探测加 `2s` 子预算；同时拆分 `discovery_catalog.go` 与 `discovery_codex_paths.go` 守住单文件行数红线。

### English

- **Fixed**: Fixed Codex showing as unavailable in Remote Agent mode on Windows hosts with only Codex Desktop installed, automatically detecting the bundled binary across service mode and app updates.

#### Technical Details

- Windows & cross-platform Codex Desktop bundled CLI discovery and LocalSystem hardening (`L-227`, `internal/agentcli/{discovery.go,discovery_catalog.go,discovery_codex.go,discovery_codex_paths.go,discovery_codex_windows.go,discovery_codex_other.go,discovery_paths.go}`, `internal/winlock/{console_user_windows.go,console_user_other.go}`): queried `HKEY_USERS\<SID>_Classes\Local Settings\...\AppModel\Repository\Packages` via deduplicated `ActiveConsoleUserSID()` / `ServiceOwnerSID()` when running under `DeskPeerService` (`LocalSystem`), expanded MSIX/standalone/Squirrel/user-relocated (`%LOCALAPPDATA%\OpenAI\Codex\bin\<hash>` ordered newest-mtime first and `LocalCache`) candidates plus macOS `Contents/Resources/bin`, Linux desktop paths, `CODEX_CLI_PATH` (via `ActiveConsoleUserEnvVar`), and automatic fallback recovery for stale versioned `WindowsApps\OpenAI.Codex_*` overrides; strictly rejected UNC (`\\...`, `//...`, `\\?\UNC\...`) and relative paths, wrapped user-writable path reads in console-user impersonation + `RejectReparsePointPath`, tuned version probe timeout to `3s` with a `2s` discovery capability sub-budget, and split `discovery_catalog.go` and `discovery_codex_paths.go` to stay cleanly within file-size guardrails.

## 0.1.57

### 中文

- **修复**：修复 macOS 控制端在远控会话中点击顶部工具栏按钮（诊断、显示、操作、音频、文件传输、端口转发）以及打开或关闭弹窗与抽屉时偶发闪烁一下的问题。

#### 技术细节

- macOS `CAMetalLayer` 隐藏/缩窗合成栅栏、单事务原子显帧与失败回滚（`L-226`，`cmd/deskpeer/{video_presenter_compose_darwin.go,video_presenter_compose_other.go,video_presenter_bridge.go}`、`internal/display/{presenter.go,presenter_darwin.go,presenter_darwin_cgo.h,presenter_darwin_cgo.m}`）：新增 darwin 专用合成栅栏（`presenterHideNeedsCompositionBarrier = true`、`24–120ms` 至少 2 轮 `darwinVSyncWaitOnce + drainMyGoMainOnce`），确保 MyGo `metal.Renderer` 异步预取暂存帧（`finishPending`）排空并经 WindowServer 扫出后再隐藏直出层，同时启用诊断抽屉 `dispatchDeferredViewportShrink` 视口收缩延后提交；可见态 `SetViewport` 尺寸变化延迟至 `PresentSurface`，新增 `PrimeAndShowPresenter`（`PrimeAndShowSurface`）在主线程单个 `CATransaction` 内以 `presentsWithTransaction = YES` 原子提交几何、新帧与 `layer.hidden = NO`，提交后在独立显式 `CATransaction` 立即复位 `presentsWithTransaction = NO`（严禁非主线程改写 `CALayer` 属性），并在 `drawableSize`/`nextDrawable`/`commandBuffer` 失败时同事务回滚几何且不篡改 `p.vp*`，同时在 `SetVisible(false)` 与隐藏态同坐标 `SetViewport` 时立即冲刷残留 `pendingGeom`。

### English

- **Fixed**: Fixed occasional single-frame screen flashes on macOS when clicking session top-bar buttons or toggling popovers and drawers during remote control.

#### Technical Details

- macOS `CAMetalLayer` hide/shrink composition barrier, single-transaction atomic reveal & rollback (`L-226`, `cmd/deskpeer/{video_presenter_compose_darwin.go,video_presenter_compose_other.go,video_presenter_bridge.go}`, `internal/display/{presenter.go,presenter_darwin.go,presenter_darwin_cgo.h,presenter_darwin_cgo.m}`): enabled the darwin composition barrier (`presenterHideNeedsCompositionBarrier = true`, `24–120ms` with at least 2 `darwinVSyncWaitOnce + drainMyGoMainOnce` cycles) to drain MyGo `metal.Renderer` deferred `finishPending` frames and defer diagnostic drawer shrinks via `dispatchDeferredViewportShrink`; deferred visible `SetViewport` resizes until `PresentSurface`, added `PrimeAndShowPresenter` (`PrimeAndShowSurface`) to commit geometry, `[drawable present]`, and `layer.hidden = NO` in one `CATransaction` with `presentsWithTransaction = YES` followed by an explicit-transaction reset to `NO` (never mutating `CALayer` off the main thread), rolled back geometry atomically on `drawableSize`/`nextDrawable`/`commandBuffer` failure without mutating `p.vp*`, and flushed stale `pendingGeom` on `SetVisible(false)` and hidden `SetViewport`.

## 0.1.56

### 中文

- **修复**：修复在远控 Windows 电脑期间关闭「本地光标」后，远端画面中鼠标指针完全消失不见的问题，支持实时切换本地与远端光标且不中断画面。
- **修复**：修复 Windows 控制端点击会话顶部工具栏按钮（诊断、显示、操作、音频、文件传输、端口转发）以及切换或关闭弹窗时画面依然闪烁的问题，并消除首次点击卡顿与黑边跳色。

#### 技术细节

- Windows 远端光标兜底、直通 Alpha 双路合成与热切换（`L-224`，`internal/media/{capture_d3d11_windows.go,capture_d3d11_cursor_windows.go,capture_d3d11_cursor_policy.go,capture_d3d11_win32cursor_windows.go,capture_d3d11_helpers_windows.go,com_windows.go}`、`internal/capture/{dxgi_windows.go,dxgi_cursor_policy.go,dxgi_win32cursor_windows.go}`、`internal/agentapp/{video_control.go,video_native_pipeline.go,video_native_capture_windows.go,video_native_capture_gdi_windows.go}`）：Windows `D3D11CaptureStream` 与 `DXGIDisplayStream` 补齐 Win32 `GetCursorInfo`/`GetIconInfo`/`GetDIBits`（含 `CURSOR_SUPPRESSED`、`LoadCursorW(IDC_ARROW)`、内置 16×16 箭头及 `DXGI_ERROR_MORE_DATA` 扩容重试）兜底，并在静置超时驱动光标更新；3D 光标着色器绘制前清理共享上下文 3D 状态并在不可用时回退至 ~4 KB CPU Staging 直通 Alpha 补丁混合，同时将单色 XOR 像素调为浅/深双底可见高对比中性灰；Windows 原生采集源新增 `SetHideCursor(bool)` 支持在 `runNativeMediaVideoRun` 中原位热切换而不重建 `DuplicateOutput` 与编码器。
- Windows DirectComposition 视觉树原子显隐与顶栏零闪烁体系（`L-225`，`internal/display/{presenter_com_windows.go,presenter_windows.go,presenter_d3d11_windows.go}`、`cmd/deskpeer/{video_presenter_bridge.go,video_presenter_compose.go,video_presenter_compose_windows.go,session_chrome_tooltip.go,session_controller.go,ui_bridge_session.go,session_video_shader.go,session_video_scale.go}`）：`WS_EX_NOREDIRECTIONBITMAP` + DComp 子窗仅首次显示一次 `childWin`，后续显隐纯走 `ID3D11DeviceContext::Flush` + `IDCompositionVisual::SetContent(swapChain / NULL)` + `Commit()`；可见态 `SetViewport` 伴随缩放或未提交缓冲时将 `childWin.SetPos` 延后至 `ResizeBuffers + Present + Flush + Commit` 完成后在设备锁外落位；Windows 隐藏合成栅栏升级为 `24–120ms` 至少 2 轮 `drainMyGoMainOnce + DwmFlush`，实时窗口视口收缩经 `dispatchDeferredViewportShrink` 等抽屉绘制与 DWM 合成后再缩窗；新增受 `b.mu` 保护的浮层退出过渡与顶栏按钮间隙保持（`chromeExitHoldActive` + `c.After`）、会话启动异步预热 `sharpVideoShader`、`syncPresentedSurfaceToBitmap() bool` 失败不锁存及回退 `#000000` 黑边对齐。

### English

- **Fixed**: Fixed the remote mouse pointer disappearing on Windows hosts when turning off “Local cursor” mid-session, with seamless live switching and no stream interruption.
- **Fixed**: Fixed screen flashing on Windows when clicking, switching, or closing session top-bar controls, and eliminated first-click stalls and letterbox color shifts.

#### Technical Details

- Windows remote cursor fallback, dual-path straight-alpha compositing & live toggling (`L-224`, `internal/media/{capture_d3d11_windows.go,capture_d3d11_cursor_windows.go,capture_d3d11_cursor_policy.go,capture_d3d11_win32cursor_windows.go,capture_d3d11_helpers_windows.go,com_windows.go}`, `internal/capture/{dxgi_windows.go,dxgi_cursor_policy.go,dxgi_win32cursor_windows.go}`, `internal/agentapp/{video_control.go,video_native_pipeline.go,video_native_capture_windows.go,video_native_capture_gdi_windows.go}`): added Win32 `GetCursorInfo`/`GetIconInfo`/`GetDIBits` cursor hydration (covering `CURSOR_SUPPRESSED`, `LoadCursorW(IDC_ARROW)`, built-in 16×16 fallback arrow, static timeout emissions, and `DXGI_ERROR_MORE_DATA` resize retry) for both `D3D11CaptureStream` and `DXGIDisplayStream`; sanitized shared 3D pipeline state before cursor shader draws with a ~4 KB CPU staging straight-alpha patch fallback and legible high-contrast monochrome XOR pixels; added in-place `SetHideCursor(bool)` live switching in `runNativeMediaVideoRun` without recreating `DuplicateOutput` or encoders.
- Windows DirectComposition atomic visual visibility & top-bar anti-flicker pipeline (`L-225`, `internal/display/{presenter_com_windows.go,presenter_windows.go,presenter_d3d11_windows.go}`, `cmd/deskpeer/{video_presenter_bridge.go,video_presenter_compose.go,video_presenter_compose_windows.go,session_chrome_tooltip.go,session_controller.go,ui_bridge_session.go,session_video_shader.go,session_video_scale.go}`): switched DComp+`WS_EX_NOREDIRECTIONBITMAP` visibility toggling to one-time HWND reveal plus `ID3D11DeviceContext::Flush` + `IDCompositionVisual::SetContent(swapChain / NULL)` + `Commit()`; deferred `childWin.SetPos` on visible resizes (and follow-up moves while `needsCommit` is set) until `ResizeBuffers + Present + Flush + Commit` finish outside the DXGI device lock; hardened the Windows hide barrier to `24–120ms` with at least 2 `drainMyGoMainOnce + DwmFlush` cycles and deferred shrinking viewports until after drawer composition; added mutex-synchronized live-window overlay exit and button-gap holds (`chromeExitHoldActive` + `c.After`), async `sharpVideoShader` prewarming, `syncPresentedSurfaceToBitmap() bool` latch guard, and `#000000` fallback letterbox matching.

## 0.1.55

### 中文

- **修复**：修复桌面端新建远控会话默认关闭「本地光标」导致高延迟网络下鼠标明显不跟手的问题，恢复默认开启本地硬件光标并支持跨会话记住开关偏好。
- **修复**：修复 Windows 被控端开启远端画面光标显示时，鼠标箭头周围出现纯黑方块的问题，确保远端光标透明边缘清晰还原。
- **修复**：进一步消除 Windows 远控期间切出弹窗、打开端口转发或文件管理器、拖拽文件、调整窗口尺寸及静置等待时残留的单帧闪黑屏问题。

#### 技术细节

- 本地光标默认开启、持久化与无锁同步（`L-221`，`cmd/deskpeer/{local_prefs.go,session_start.go,session_controller.go,session_pointer.go,session_toolbar.go,ui_bridge_session.go}`）：`LocalUIPrefs` 新增 `ShowLocalCursor *bool`（缺省 `nil` 时默认 `true`），新建桌面会话默认开启 `HideRemoteCursor: true` + 0 ms 本地同步光标并在切换时落盘；`cs.showLocalCursor` 收敛为单一 `atomic.Bool`，消除双字段分裂并保持 `activePointerCursor()` 热路径零 `cs.mu` 锁。
- Windows 零拷贝光标直通 Alpha 混合（`L-222`，`internal/media/{capture_d3d11_cursor_windows.go,capture_d3d11_cursor_policy.go,capture_d3d11_cursor_windows_test.go,capture_d3d11_windows.go,ffi_guid_windows_amd64.go,ffi_guid_windows_arm64.go}`）：在单流 `VideoProcessorBlt` 前备份光标区域桌面块，使用 D3D11 3D 管线 `SRC_ALPHA / INV_SRC_ALPHA` 混合直通 Alpha 光标并立即还原桌面块，彻底消除 `VideoProcessorSetStreamAlpha` 默认关闭导致的纯黑光标底块；`updatePointerTextureOnWorker` 在 `CreateVideoProcessorInputView` 失败时仍保留 `s.cursorTex`（支持回退仅 `SHADER_RESOURCE`），并仅在 `videoProcessorEnableStreamAlpha()` 返回 `true`（`amd64`）时允许双流回退（`arm64` 禁用无 Alpha 双流）。
- Windows DirectComposition 去重定向位图、延后提交与排空隐藏栅栏（`L-223`，`internal/display/{presenter_hwnd_windows.go,presenter_com_windows.go,presenter_windows.go,presenter_d3d11_windows.go}`、`cmd/deskpeer/{video_presenter_bridge.go,video_presenter_compose.go,video_presenter_compose_windows.go,port_forward_manager.go,session_drag_drop.go,session_files.go,session_chrome_tooltip.go,session_video_rtp.go}`）：DirectComposition 子窗启用 `WS_EX_NOREDIRECTIONBITMAP` + 自定义 `WndProc`（拦截 `WM_ERASEBKGND` / `WM_NCHITTEST`），回退旧版 `CreateSwapChainForHwnd` 时在同一消息线程重建非 layered 子 HWND 并置顶 `HWND_TOP`（`wakeThread()` 改用原子 `hwndAtomic`）；首次建链与 `ResizeBuffers` 后延后 `IDCompositionDevice::Commit()` 至 `presentSwapChainLocked()` 完成 `Present` 之后；隐藏栅栏升级为最多 3 轮有界 `drainMyGoMainOnce -> DwmFlush`（`minWait=20ms` / `maxWait=80ms`）以排空 MyGo `presentLater` 队列；端口转发、拖拽悬停与文件管理器统一改为同步位图 + 延迟隐藏，引入 `uiPaintGen` 守护异步快捷键重绘与 `presentSeq` 防止旧帧覆写直出新帧。

### English

- **Fixed**: Restored default-on local hardware cursor for new desktop remote sessions (with persistent toggle preference), fixing sluggish pointer feel over higher-latency connections.
- **Fixed**: Fixed solid black squares appearing around the remote mouse cursor on Windows hosts when rendering the cursor into the remote video stream.
- **Fixed**: Eliminated remaining single-frame black flashes on Windows when opening modals, toggling File Manager or Port Forwarding, dragging files, resizing windows, or idling.

#### Technical Details

- Default-on persisted local cursor (`L-221`, `cmd/deskpeer/{local_prefs.go,session_start.go,session_controller.go,session_pointer.go,session_toolbar.go,ui_bridge_session.go}`): added `ShowLocalCursor *bool` to `LocalUIPrefs` (defaulting to `true` when unset) and persisted user toggles; unified `cs.showLocalCursor` into a single `atomic.Bool` so `localCursorEnabled()`, `currentVideoSettings()`, `ControlCursor`, and lock-free `activePointerCursor()` never diverge.
- Windows D3D11 3D straight-alpha cursor compositing (`L-222`, `internal/media/{capture_d3d11_cursor_windows.go,capture_d3d11_cursor_policy.go,capture_d3d11_cursor_windows_test.go,capture_d3d11_windows.go,ffi_guid_windows_amd64.go,ffi_guid_windows_arm64.go}`): added a D3D11 3D `SRC_ALPHA / INV_SRC_ALPHA` cursor compositor with desktop-patch save/restore before single-stream `VideoProcessorBlt`, eliminating opaque black cursor backgrounds caused by disabled stream alpha; preserved `s.cursorTex` (with `SHADER_RESOURCE`-only fallback) when `CreateVideoProcessorInputView` fails and gated the 2-stream fallback on `videoProcessorEnableStreamAlpha() == true` (`amd64` enabled, `arm64` returns `false`), with Windows ABI struct-size tests.
- Windows DirectComposition no-redirection-bitmap, deferred commit & drained hide barrier (`L-223`, `internal/display/{presenter_hwnd_windows.go,presenter_com_windows.go,presenter_windows.go,presenter_d3d11_windows.go}`, `cmd/deskpeer/{video_presenter_bridge.go,video_presenter_compose.go,video_presenter_compose_windows.go,port_forward_manager.go,session_drag_drop.go,session_files.go,session_chrome_tooltip.go,session_video_rtp.go}`): enabled `WS_EX_NOREDIRECTIONBITMAP` with custom `WndProc` (`WM_ERASEBKGND`/`WM_NCHITTEST`) and safe same-thread HWND recreation + `HWND_TOP` ordering when falling back to `CreateSwapChainForHwnd` (atomic `hwndAtomic` in `wakeThread()`); deferred `IDCompositionDevice::Commit()` until `presentSwapChainLocked()` completes `Present`; upgraded the hide barrier to bounded multi-round `drainMyGoMainOnce -> DwmFlush` (`20–80ms`) to flush MyGo `presentLater`; routed Port Forward, drag-over, and File Manager through bitmap sync + deferred hide with `uiPaintGen` repaint guards and monotonic `presentSeq` anti-stale protection.

## 0.1.54

### 中文

- **修复**：修复 Windows 远控 Windows 时剪贴板图片无法粘贴的问题，支持直接在微信、画图、Office 等应用中粘贴远端复制的图片。
- **修复**：彻底解决 Windows 远控期间点击顶部操作栏、起手打字以及静置等待时的黑屏闪烁问题，并完善弹窗遮罩范围与关闭后的键盘焦点恢复。
- **修复**：修复 Windows 控制端关闭「本地光标」后仍然显示本地箭头或出现双光标的问题，并在 N4 主题「操作」弹窗中补齐「本地光标」开关。
- **修复**：修复通过高带宽 TURN 中继节点建连首帧耗时长达数分钟的问题，缩短首帧出画时间并修复代理环境下自定义中继凭据丢失。
- **修复**：修复 Windows 11 动态刷新率高刷显示器（165Hz / 240Hz）在静置时仍被误判为 60Hz 导致远控锁死 60fps 的问题。

#### 技术细节

- Windows 剪贴板图片多格式发布（`L-214`，`internal/clipboard/{dib.go,clipboard_windows.go}`）：`writeClipboardPNG` 在 `OpenClipboard` 前先将 PNG 解码编码为 32-bit `CF_DIBV5`（保留透明通道）与 24-bit `CF_DIB`（叠加白底、自动合成 `CF_BITMAP`）并保留原始 `"PNG"` 字节防回环；读取侧同步兼容 `BITMAPV2INFOHEADER`/`BITMAPV3INFOHEADER` 并在超 `8 MiB` 时自动以 `BestCompression` 重试。
- Windows DirectComposition 视频合成与防闪体系（`L-215`、`L-216`、`L-218`，`internal/display/{presenter_com_windows.go,presenter_hwnd_windows.go,presenter_windows.go,presenter_d3d11_windows.go}`、`cmd/deskpeer/{video_presenter_bridge.go,video_presenter_compose*.go,session_chrome_tooltip.go,session_video_scale.go,session_ime.go}`、`cmd/deskpeer/ui_n4/session/`）：原生直出子窗优先使用 `dcomp.dll!DCompositionCreateDevice` + `CreateSwapChainForComposition` 解耦父子双 Flip 交换链 Z 序竞态消除静置闪屏，失败回退 `CreateSwapChainForHwnd` 时在 MF DXGI 设备锁外切换 `EnsureLegacyFallbackStyle()`（`layered` 原子化）；为 `MyGoSurface` 补齐 `WS_CLIPCHILDREN`；引入顶栏按压期遮挡锁存、两阶段主循环后置 + `DwmFlush` 合成栅栏及 `fallbackDrawn` 重绘守卫，修复 N4 `session-pop-dismiss` 越界遮挡顶栏与关闭弹窗后舞台焦点丢失，并在远端输入法下丢弃冗余 `WM_CHAR`/`InputCompose` 返回 `false`。
- 本地光标语义与 Windows 指针穿透修复（`L-217`，`cmd/deskpeer/{session_controller.go,session_pointer.go,ui_bridge_session.go,ui_n4/session/popovers.go}`、`internal/display/presenter_hwnd_windows.go`）：修正 `HideRemoteCursor: cs.showLocalCursor` 反转语义并消除 `cs.showLocalCursor` 跨协程竞态；DirectComposition 子窗改用 `WS_EX_LAYERED | WS_EX_TRANSPARENT`（移除 `WS_DISABLED`）恢复 `WM_SETCURSOR(HTCLIENT)`，确保关闭本地光标时严格 `ui.CursorNone` 且开启时正确同步光标形态。
- 高带宽 TURN 中继冷启动防突发与凭据修复（`L-219`，`internal/agentapp/{video_pacing.go,video_rtcp.go,video_rtp_common.go}`、`internal/client/client.go`）：对高带宽中继启用与 WAN Direct 一致的启动期缓发（前 4 帧 `<= 20 Mbps`）和大关键帧限速（`<= 28 Mbps`），首轮持续 PLI 风暴即按 `70%` 降档；`rewritePlainICEHosts` 完整保留 `TurnNodes` 的 `Username`/`Credential`/`Custom` 字段，并将 `repairFakeTurnDNS` 多主机探测并发化（`1.5s` 超时）。
- Windows 11 DRR 高刷探测与物理边界对齐（`L-220`，`internal/capture/{refresh_windows.go,refresh_windows_logic.go}`）：`buildCCDRefreshLookup` 对活动 CCD 路径取 `max(targetRate, vSyncFreq)` 绕过 DRR 闲置 60 Hz 地板，`QueryDisplayConfig` 优先传 `QDC_VIRTUAL_MODE_AWARE`，改用 220 字节 `winDisplayDevMode` 读取物理边界并对齐混 DPI 坐标，服务桌面回退探测先在调用线程做同桌面快路径判定（60 Hz 普通桌面零 `LockOSThread` 开销）并限定 `250ms` 超时。

### English

- **Fixed**: Fixed clipboard image pasting in Windows-to-Windows sessions so images copied remotely paste directly into native Windows apps.
- **Fixed**: Eliminated black-stage flashes on Windows when clicking top-bar controls, starting to type, or sitting idle, and improved overlay dismissal and focus restoration.
- **Fixed**: Fixed lingering local arrows and double cursors on Windows when “Local cursor” is disabled, and added the “Local cursor” toggle to the N4 Actions popover.
- **Fixed**: Fixed multi-minute first-frame stalls over high-bandwidth TURN relays on residential uplinks and preserved custom TURN credentials behind proxy hosts.
- **Fixed**: Fixed Windows 11 Dynamic Refresh Rate 165Hz/240Hz displays reporting 60Hz while idle and locking remote sessions to 60 fps.

#### Technical Details

- Multi-format Windows clipboard images (`L-214`, `internal/clipboard/{dib.go,clipboard_windows.go}`): decode and encode PNG into 32-bit `CF_DIBV5` (preserving alpha) and 24-bit `CF_DIB` (white-composited, enabling OS `CF_BITMAP` synthesis) before `OpenClipboard`, alongside original `"PNG"` bytes for echo dedup; extended DIB decoding to `BITMAPV2INFOHEADER`/`BITMAPV3INFOHEADER` with `BestCompression` retry near `8 MiB`.
- Windows DirectComposition & anti-flicker pipeline (`L-215`, `L-216`, `L-218`, `internal/display/{presenter_com_windows.go,presenter_hwnd_windows.go,presenter_windows.go,presenter_d3d11_windows.go}`, `cmd/deskpeer/{video_presenter_bridge.go,video_presenter_compose*.go,session_chrome_tooltip.go,session_video_scale.go,session_ime.go}`, `cmd/deskpeer/ui_n4/session/`): prefer `DCompositionCreateDevice` + `CreateSwapChainForComposition` over nested parent/child `CreateSwapChainForHwnd` Flip swapchains to eliminate idle DWM Z-order flicker, releasing the MF DXGI device lock before cross-thread `EnsureLegacyFallbackStyle()` with atomic `layered` state; enforce `WS_CLIPCHILDREN` on `MyGoSurface`; added press-hold occlusion latching, two-stage post-`WM_PAINT` + `DwmFlush` hide barrier with `fallbackDrawn` repaint guard, non-overlapping N4 `session-pop-dismiss` bounds, post-popover stage focus restoration, and `false` returns on dropped remote-IME `WM_CHAR`/`InputCompose`.
- Local cursor semantics & click-through child HWND (`L-217`, `cmd/deskpeer/{session_controller.go,session_pointer.go,ui_bridge_session.go,ui_n4/session/popovers.go}`, `internal/display/presenter_hwnd_windows.go`): fixed inverted `HideRemoteCursor: cs.showLocalCursor`, synchronized `cs.showLocalCursor` across UI/DataChannel goroutines without locking the pointer hot path, and switched DirectComposition `childHWND` from `WS_DISABLED` to `WS_EX_LAYERED | WS_EX_TRANSPARENT` so `WM_SETCURSOR(HTCLIENT)` reaches `MyGoSurface`.
- Wide-TURN startup pacing & credential preservation (`L-219`, `internal/agentapp/{video_pacing.go,video_rtcp.go,video_rtp_common.go}`, `internal/client/client.go`): enabled WAN-friendly startup pacing (`<= 20 Mbps` for initial 4 frames) and large-keyframe cap (`<= 28 Mbps`) on wide TURN relays with first-storm `70%` PLI step-down; preserved `TurnNodes` `Username`/`Credential`/`Custom` in `rewritePlainICEHosts` and parallelized `repairFakeTurnDNS` with a `1.5s` timeout.
- Windows 11 DRR refresh probing (`L-220`, `internal/capture/{refresh_windows.go,refresh_windows_logic.go}`): updated `buildCCDRefreshLookup` to take `max(targetRate, vSyncFreq)`, enabled `QDC_VIRTUAL_MODE_AWARE`, aligned physical bounds via 220-byte `winDisplayDevMode`, and added a same-desktop fast path (zero `LockOSThread` overhead on 60 Hz interactive PCs) plus a `250ms` worker timeout for input-desktop fallback probing.

## 0.1.53

### 中文

- **新增**：全新两层端口转发体验：在「设置 → 端口转发」集中管理本机被控权限、所有活跃隧道状态与全局端口映射模板，单台设备默认继承全局规则并支持单独开关、覆写端口、恢复默认及补充专属规则，同时自动提示跨设备本地端口冲突。
- **优化**：端口转发全面提升为工作台一级一键直达按钮（12T、极简、N4 全主题覆盖，运行中显示活跃数量），并统一优化正/反向转发方向说明、表单填写顺序与长状态徽章显示。
- **修复**：修复 Windows 高刷新率显示器（如 165Hz / 240Hz）在远控时容易被误判为 60Hz 以及多屏控制端被 60Hz 主屏拖累锁死 60fps 的问题，并在「会话诊断」中直观展示远端与本机刷新率。
- **修复**：修复桌面端开发版本误提示一键更新其他设备的问题，以及弹窗与按钮切换焦点时轻微抖动变宽的界面细节。

#### 技术细节

- 两层端口转发存储与运行时同步（`internal/portforward/store.go`、`cmd/deskpeer/port_forward_global.go`、`port_forward_manager.go`）：升级向后兼容 v2 `StoreData`（`rules` + `global_rules` + `device_configs`），通过 `ResolveEffectiveRules` 合并全局继承、单设备覆写与专属规则；新增 `claimedPorts` 确定性跨设备活跃本地端口冲突检测，并在修改全局模板或断开隧道时自动同步所有已连接设备；12T / Minimal / N4 三套主题同步新增独立「设置 → 端口转发」菜单页、工作台一键「端口转发」按钮、单设备弹窗继承条与覆写表单。
- 端口转发文案、徽章与焦点零偏移修复（`L-211`、`L-213`）：统一正/反向文案为「访问远端服务（本机 → 远端）」/「暴露本机服务（远端 → 本机）」及监听在前字段顺序，12T / Minimal 复合状态胶囊改用 `rawPillBadgeFull`；`internal/ui/desktop/styles/{theme_flat,palette,theme_n4}.go` 与 `internal/ui/desktop/kit/theme/{button,menu}.go` 保持焦点态 `BorderWidth` 不变并改用 `FocusVisible()` + `FocusRingColor`，彻底消除按钮焦点切换时的 `4px–8px` 宽度跳动。
- 开发构建远程更新提示门控（`cmd/deskpeer/remote_update.go`）：新增 `isDevBuild()` 判断（`appIsDev()`、空版本、`dev` 或 `*-dev`），在开发构建下静默抑制工作台与设备卡片的一键更新其他设备提示及触发动作。
- Windows 刷新率探测与多屏帧率上限修复（`L-212`）：`internal/capture/refresh_windows.go` 与 `refresh_windows_logic.go` 改用 `QueryDisplayConfig(QDC_ONLY_ACTIVE_PATHS)` + `DisplayConfigGetDeviceInfo(GET_SOURCE_NAME)` + `EnumDisplaySettingsExW(ENUM_CURRENT_SETTINGS)` 合并探测真实刷新率，旧版 `GetDeviceCaps(VREFRESH)` 仅作最后兜底；`cmd/deskpeer/session_refresh.go` 将控制端 `localDisplayRefreshHz()` 改为全部活动本地显示器最高刷新率（带 3s 缓存），并在会话诊断 Markdown 报告及 12T / N4 实时抽屉中输出双端探测刷新率与 `requested → effective` 夹紧信息。

### English

- **Added**: Two-layer Port Forwarding: manage host permissions, active tunnels, and global rule templates in Settings → Port forwarding, with per-device inheritance, port overrides, and conflict alerts.
- **Improved**: Promoted per-device Port Forwarding to a one-click Workbench button across all three desktop themes, with clearer direction wording, listen-before-target forms, and untruncated status pills.
- **Fixed**: Fixed Windows 165Hz/240Hz displays and multi-monitor setups clamping sessions to 60 fps, and added detected host and controller refresh rates to Session Diagnostics.
- **Fixed**: Suppressed one-click remote host update banners on desktop dev builds and eliminated button width jitter when dialog focus moves across controls.

#### Technical Details

- Two-layer port forwarding storage and live sync (`internal/portforward/store.go`, `cmd/deskpeer/port_forward_global.go`, `port_forward_manager.go`): added backward-compatible v2 `StoreData` (`rules`, `global_rules`, `device_configs`) with `ResolveEffectiveRules` and deterministic `claimedPorts` cross-device local-port collision detection; wired the dedicated Settings → Port forwarding category, one-click Workbench triggers, and per-device inheritance/override modal UI across 12T, Minimal, and N4.
- Port forwarding copy, full-width badges, and zero-shift focus rings (`L-211`, `L-213`): unified forward/reverse wording to listen-to-target direction with listen-before-target form ordering and `rawPillBadgeFull` status pills; updated `internal/ui/desktop/styles/{theme_flat,palette,theme_n4}.go` and `internal/ui/desktop/kit/theme/{button,menu}.go` to keep `BorderWidth` invariant on focus and use `FocusVisible()` + paint-only `FocusRingColor`.
- Dev-build remote update suppression (`cmd/deskpeer/remote_update.go`): added `isDevBuild()` so `dev` / `*-dev` builds suppress remote host update banners and update triggers.
- Windows refresh-rate probing and multi-monitor FPS ceiling (`L-212`): upgraded `internal/capture/refresh_windows.go` (+ cross-platform `refresh_windows_logic.go`) to combine `QueryDisplayConfig(QDC_ONLY_ACTIVE_PATHS)` + `DisplayConfigGetDeviceInfo(GET_SOURCE_NAME)` with `EnumDisplaySettingsExW(ENUM_CURRENT_SETTINGS)` and demoted legacy `GetDeviceCaps(VREFRESH)` to last-resort fallback; updated `cmd/deskpeer/session_refresh.go` so `localDisplayRefreshHz()` uses the highest active local monitor refresh rate (cached 3s TTL) and surfaces host/controller refresh rates plus requested-vs-effective FPS in both Markdown diagnostics and 12T/N4 live drawers.

## 0.1.52

### 中文

- **修复**：修复 macOS 应用内升级完成后未自动重启的问题；更新安装完成后会等待旧进程状态清理并可靠重新拉起应用。
- **修复**：修复 macOS 开启开机自启后台被控服务后，手动打开 DeskPeer 时系统提示应用程序已不能再打开且无法启动的问题。

#### 技术细节

- macOS 统一二进制 `--agent` LaunchServices 隔离与文本光标识别修复（`L-209`）：移除 `internal/agentapp/activation_darwin.go` 中的 `[NSApplication sharedApplication]` 调用（改由 `Info.plist` 的 `LSUIElement=true` 静默无 Dock 运行），避免无事件循环的后台被控进程抢占 `top.syngnat.deskpeer` 的活跃 LaunchServices ASN 导致 Finder/Spotlight/`open` 全部返回 `-600 (procNotFound)`；`internal/input/cursor_shape_darwin.go` 改为规范 `CGImage` RGBA8 像素哈希并在无 `NSApplication` 时通过 `CGSCopyRegisteredCursorImages` 读取 `Arrow` / `IBeam` 全部 Retina 缩放层级以保留文本光标识别能力；新增 `internal/repoguard/macos_bundle_test.go` 源码守卫并修复 `legacyAutostartMigrationConfig("darwin", ...)` 迁移缺失 `DESKPEER_LAUNCHD_AGENT` 的既有统一二进制 plist。
- macOS 应用内更新可靠重启（`L-209`）：新增 `cmd/deskpeer/desktop_updater_darwin.go`（及 `desktop_updater_other.go`、`desktop_updater_darwin_test.go`），在 macOS 更新重启时先拉起独立脱离脚本再调用 `beginQuit()` 让 `mygo-update` 完成原子 `.app` 替换；脱离脚本依次等待旧 PID 退出、`Info.plist` 版本号切换完成与 `lsappinfo info -app "$pid"` 清除旧 ASN，随后刷新 `lsregister -f` 并带退避重试 `/usr/bin/open "$bundle"`（持续失败时回退 `open -n`），彻底消除 `launchservicesd` 异步清理窗口导致的更新后未自动重启。
- iOS CI 提速（`L-210`）：将 5,288 行单文件 `ios/DeskPeerCore/Sources/DeskPeerCoreVerify/main.swift` 拆分为 `DeskPeerCoreVerify.swift` 及 6 个按领域组织的 `Verify*.swift` 文件与 26 个短验证函数（全部 992 条断言完整保留，Apple M4 本地编译由 `56.40s` 降至 `5.86s`）；`ios/scripts/build-unsigned-ipa.sh` 新增 `IOS_BUILD_CONFIGURATION`（默认 `Release`），`.github/workflows/ci.yml` 的 PR 构建传入 `IOS_BUILD_CONFIGURATION=Debug` 跳过 Release WMO，正式发布流水线保持 `Release`。

### English

- **Fixed**: Fixed macOS in-app updates failing to relaunch automatically after installation by waiting for old app state cleanup before reopening DeskPeer.
- **Fixed**: Fixed macOS showing “The application DeskPeer can no longer be opened” when launching manually while the background host autostart agent is running.

#### Technical Details

- macOS unified binary `--agent` LaunchServices isolation and cursor recognition (`L-209`): removed `[NSApplication sharedApplication]` from `internal/agentapp/activation_darwin.go` (relying on `Info.plist` `LSUIElement=true`) so headless `--agent` subprocesses never claim a LaunchServices ASN that causes Finder/Spotlight/`open` to fail with `-600 (procNotFound)`; updated `internal/input/cursor_shape_darwin.go` to hash canonical `CGImage` RGBA8 pixels and fall back to `CGSCopyRegisteredCursorImages` for `Arrow` / `IBeam` across Retina scales when `NSCursor` class singletons are `nil`; added a source guard in `internal/repoguard/macos_bundle_test.go` and fixed `legacyAutostartMigrationConfig("darwin", ...)` to refresh unified-binary plists missing `DESKPEER_LAUNCHD_AGENT`.
- Reliable macOS post-update relaunch (`L-209`): added `cmd/deskpeer/desktop_updater_darwin.go` (with `desktop_updater_other.go` and tests) to launch a detached relaunch helper before `beginQuit()` lets `mygo-update` swap `.app`, waiting for PID exit, `Info.plist` version update, and `lsappinfo` ASN teardown before refreshing `lsregister -f` and retrying `/usr/bin/open` with an `open -n` fallback.
- iOS CI speedup (`L-210`): split the 5,288-line monolithic `ios/DeskPeerCore/Sources/DeskPeerCoreVerify/main.swift` into `DeskPeerCoreVerify.swift` plus six domain-focused `Verify*.swift` files and 26 concise functions (preserving all 992 assertions, cutting Apple M4 compile time from `56.40s` to `5.86s`); added `IOS_BUILD_CONFIGURATION` (defaulting to `Release`) to `ios/scripts/build-unsigned-ipa.sh` and set `IOS_BUILD_CONFIGURATION=Debug` in `.github/workflows/ci.yml` while keeping release workflows on `Release`.

## 0.1.51

### 中文

- **新增**：桌面端支持双向 TCP 端口转发，可将本机端口安全映射到远程设备，或把远程端口映射回本机；支持复用当前远控会话或建立独立加密隧道。
- **优化**：提升未登录远控流畅度；远控进行时暂停主窗口高帧率装饰动画，默认编码在缺少硬件 AV1 时自动优先选择硬件 HEVC 或 H.264。
- **优化**：完善编解码偏好同步与软件 AV1 低帧率提示，同时保留用户的显式编码选择。
- **修复**：修复 iOS 在 VP9 编码下点击「呼出密码框」或输入法无响应的问题；软件编码画面改为后台上传并等图形处理完成后再复用缓冲。

#### 技术细节

- 双向 TCP 端口转发与策略加固（`L-204`）：新增 `internal/portforward` 多路复用、规则同步、策略存储与 Wire 协议，通过 WebRTC `port-forward` DataChannel 支持正向/反向端口映射、远控会话复用与独立 `session_kind=port_forward` 加密隧道；宿主机策略改为 fail-closed（配置损坏或权限异常时总开关关闭且仅允许回环），`host-policy.json` 变更由 500ms watcher 热加载并立即关闭不再允许的反向监听；`CtrlOpen`、反向监听与规则同步加入锁内预占、二次校验和串行化，权限撤销/恢复可重建 Mux；桌面 12T / N4 / Minimal 接入端口转发管理与中英文文案，弹窗按 `main` / `session:<id>` owner 唯一渲染并纳入输入拦截、全屏及原生视频遮挡门控；Android/iOS 同步协议常量与 `port_forward` 权限字段（默认 false/`omitempty`）。
- 未登录远控性能与共享链路对齐（`L-203`）：活跃远控会话（控制端/被控端）期间暂停 12T 主窗 60fps 光桥动画与 1Hz 倒计时整窗重建；出厂默认 AV1 在双方缺少硬件 AV1 时自动优先协商硬件 HEVC / H.264，同时保留用户显式选择；服务端 `/api/v1/share/ice` 在存在唯一已登录对端时复用其 Custom ICE，`runShareOnly` 补齐 `unattendedSem`、`HelloPayload.AppVersion` 与 `keepNATProbeWarm`，并修复访客会话结束后 `refreshTURNNodesAsync` 的活跃 ICE 客户端回退。
- 编解码偏好一致性（`L-205`）：`CodecExplicitlySet` 改为原子读写并在初始化、账号同步、回退与重置路径统一派生；软件 AV1 饥饿提示覆盖 5–9 fps 且仅匹配 `libsvtav1` / `libaom-av1`，不误伤 VP9 软编与静态 0 fps 桌面。
- iOS VP9 后台上传（`L-206`）：`ZoomableMetalVideoView.draw(in:)` 不再于主线程执行 `toI420()` 与纹理替换，新增 `SoftwareFrameUploader` 串行上传队列与三缓冲 `SoftwareFrameUploadRing`，按序号合并过期帧并在 `MTLCommandBuffer` 完成后通过 `retainForDraw` / `releaseAfterDraw` 回收槽位，避免主线程饥饿导致按钮与输入法焦点无响应及纹理复用花屏；新增 `ios_video_render_test.go` 源码守卫与 Core 槽位退休测试。
- 测试与文档：新增 `guest_perf_regression_test.go`、`share_custom_ice_test.go`、`port_forward_*_test.go` 等回归；隐私幕布测试显式桩定主机锁屏态并守卫 Unix 符号链接断言（`L-207`），端口转发流量测试等待 `ActiveConns == 0` 收敛（`L-208`）；同步 `docs/subsystems/port-forwarding.md`、`docs/subsystems/ios.md` 与架构边界文档。

### English

- **Added**: Desktop now supports bidirectional TCP port forwarding, mapping local ports to a remote device or remote ports back to your computer, using either the active remote session or a separate encrypted tunnel.
- **Improved**: Smoother signed-out remote control: high-frame-rate decorative animations pause during sessions, and the default codec prefers hardware HEVC or H.264 when hardware AV1 is unavailable.
- **Improved**: Better codec preference sync and low-frame-rate software AV1 prompts while preserving explicit user codec choices.
- **Fixed**: Fixed unresponsive “Show Password” taps and keyboard focus on iOS with VP9 by moving software frame uploads off the main thread and reusing buffers only after rendering completes.

#### Technical Details

- Bidirectional TCP port forwarding and policy hardening (`L-204`): added `internal/portforward` mux, rule sync, policy store, and wire protocol over the WebRTC `port-forward` DataChannel for forward/reverse mappings, active-session reuse, and standalone `session_kind=port_forward` encrypted tunnels; host policy now fails closed (master switch off and loopback-only on corrupt/unreadable config), with a 500ms `host-policy.json` watcher that closes disallowed reverse listeners immediately; serialized `CtrlOpen`, reverse-listen, and rule-sync paths use in-lock reservation, re-validation, and pending-slot accounting, while permission revoke/regrant can rebuild the Mux; desktop 12T / N4 / Minimal UIs add port-forwarding management with localized copy, per-owner `main` / `session:<id>` modals, and input/fullscreen/native-video occlusion gating; Android/iOS sync wire constants and the `port_forward` permission field (default false/`omitempty`).
- Signed-out remote-control performance and share-path parity (`L-203`): active control/host sessions pause 12T 60fps optical animations and 1Hz countdown rebuilds; factory-default AV1 prefers hardware HEVC / H.264 when hardware AV1 is unavailable on either side without overriding an explicit choice; `/api/v1/share/ice` reuses the sole signed-in peer's Custom ICE, while `runShareOnly` gains `unattendedSem`, `HelloPayload.AppVersion`, and `keepNATProbeWarm`, and `refreshTURNNodesAsync` falls back to the active guest ICE client after guest mode clears.
- Codec preference consistency (`L-205`): `CodecExplicitlySet` is now atomic and derived consistently across init, account sync, fallback, and reset; software AV1 starvation prompts cover 5–9 fps and match only `libsvtav1` / `libaom-av1`, excluding VP9 and static 0 fps desktops.
- iOS VP9 background upload (`L-206`): `ZoomableMetalVideoView.draw(in:)` no longer runs `toI420()` or texture replacement on the main thread; added `SoftwareFrameUploader` serial queue and triple-buffered `SoftwareFrameUploadRing` with sequence-based stale-frame coalescing and `retainForDraw` / `releaseAfterDraw` slot retirement after `MTLCommandBuffer` completion, preventing UI/IME starvation and texture-reuse artifacts; added `ios_video_render_test.go` source guard and Core slot-retirement tests.
- Testing and docs: added `guest_perf_regression_test.go`, `share_custom_ice_test.go`, `port_forward_*_test.go`, and related regressions; privacy-curtain tests now stub host lock state and guard Unix symlink assertions (`L-207`), and port-forward stats tests wait for `ActiveConns == 0` convergence (`L-208`); updated `docs/subsystems/port-forwarding.md`, `docs/subsystems/ios.md`, and architecture boundary docs.

## 0.1.50

### 中文

- **新增**：iOS 控制端支持 VideoToolbox 硬件 HEVC（H.265）解码，远控 MacBook Pro / Windows 主机时可直接选择硬件 HEVC，告别 4K 高帧率软件编解码卡顿。
- **优化**：全端默认首选编码调整为硬件优先的 HEVC（保留 AV1 选项并在对端不支持 HEVC 时自动回落）；移动端画质抽屉新增软件编解码提示与一键切换硬件 HEVC 横幅。
- **优化**：大幅降低 4K60 软件 AV1 编码排队延迟与码率突发，重度滚动帧率显著提升、操作更跟手。
- **修复**：修复移动端解锁后点击聊天软件联系人、侧边栏等非文字输入框区域时系统输入法偶发误弹的问题。

#### 技术细节

- iOS 硬件 HEVC（H.265）解码与协商（`L-202`）：将 `ios/project.yml` 的 `stasel/WebRTC` 依赖升至 `from: 152.0.0`（启用 `rtc_use_h265=true`），在 `DeskPeerCore` 新增 `VideoCodecConfigParser.parseHEVCAnnexBFrame` 与 `HEVCPreDecodeAction`（隔离无 VCL slice 配置包并针对损坏/非 Annex-B 关键帧主动请求 IDR），在 `DeskPeerApp` 新增 `VideoToolboxHEVCDecoder`（`CMVideoFormatDescriptionCreateFromHEVCParameterSets` + `VTDecompressionSession` + 后台生命周期安全门控）并在 `DeskPeerVideoDecoderFactory` 开放 `H265`（`profile-id=1;tier-flag=0;level-id=156;tx-mode=SRST`）协商与硬件解码能力上报。
- 4K60 `libsvtav1` 排队延迟与码控优化（`L-202`）：在 `internal/agentapp/video_pipe_writer.go` 与 `video_rtp_common.go` 引入防死锁 `rawPipeInFlightGate`（`<= 60fps` 上限 2 帧、`> 60fps` 上限 3 帧，`libvpx` 禁用）消除 SVT-AV1 内部 16 帧 FIFO 堆积；在 `video_policy.go` 针对 `>= 2048px` 动态场景将 `max-qp` 放宽至 `56` 并按主机核心数分层设置并行度（`>= 8` 核 `:lp=6`、`6–7` 核 `:lp=4`、`< 6` 核省略）；在 `video_encoder_speed.go` 保持 `>= 6` 核主机 2K/4K 滚动场景锁定 `Balanced (preset 11)`，避免自动降档至关闭垂直滚动 ME 的 `preset 13`。
- 默认编码切换为 HEVC 与移动端硬件编码提示：全端（Desktop / Agent / Client / Store / iOS / Android）默认首选编码与 UI 首位调整为 `HEVC`（含 SQLite `user_preferences.default_codec` 默认值与历史 `auto` 归一化），同时保留 `AV1` 与全路径自动回落；向 iOS/Android 透传远端 `videoCaps.hardwareEncoders`，在 N4 与旧版画质抽屉新增「切换硬件 HEVC」提示横幅（44pt/48dp 触控高度、`Role.Button` 语义、共享文案 helper）。
- 解锁后点击区域焦点命中校验（`L-201`）：在 `internal/input` 新增 `IsFocusedTextInputAt`，Windows 侧基于 UIA `get_CurrentIsOffscreen` + `get_CurrentBoundingRectangle` 做点击坐标命中判定并阻止 Chromium/Electron 顶级 HWND 光标短路，macOS 侧基于 `AXPosition`/`AXSize`/`AXFrame` 与虚拟屏坐标做命中判定；`internal/agentapp/text_input_focus.go` 在 5 轮延迟探针中每次动态重估 `hostScreenLockedFn()`，防止解锁过渡期继续豁免命中校验。

### English

- **Added**: Hardware HEVC (H.265) decoding via Apple VideoToolbox on iOS, enabling smooth hardware-accelerated 4K60 streaming when controlling MacBook Pro and Windows hosts.
- **Improved**: Switched the default preferred video codec to hardware-first HEVC across all platforms (keeping AV1 selectable with automatic fallback) and added a one-tap hardware HEVC switch prompt in mobile quality drawers.
- **Improved**: Eliminated 4K60 software AV1 encoder pipe queueing delay and bitrate spikes, significantly improving scroll frame rate and input responsiveness.
- **Fixed**: Fixed spurious mobile soft-keyboard popups after unlocking when tapping non-input UI such as chat contact lists or sidebars.

#### Technical Details

- iOS VideoToolbox HEVC decoding (`L-202`): bumped `stasel/WebRTC` to `from: 152.0.0` (`rtc_use_h265=true`) in `ios/project.yml`; added `VideoCodecConfigParser.parseHEVCAnnexBFrame` and `HEVCPreDecodeAction` in `DeskPeerCore` to skip slice-less config/SEI access units and request IDR on malformed keyframes; implemented `VideoToolboxHEVCDecoder` (`CMVideoFormatDescriptionCreateFromHEVCParameterSets` + `VTDecompressionSession` + background lifecycle gating) and exposed Main-profile `H265` (`profile-id=1;tier-flag=0;level-id=156;tx-mode=SRST`) in `DeskPeerVideoDecoderFactory`.
- 4K60 `libsvtav1` queueing and CBR control (`L-202`): added deadlock-safe `rawPipeInFlightGate` (2 credits `<= 60fps`, 3 credits `> 60fps`, disabled for `libvpx`) in `internal/agentapp/video_pipe_writer.go` and `video_rtp_common.go` to bound SVT-AV1 internal queueing; raised `max-qp` to `56` and added CPU-scaled parallelism (`:lp=6` on `>= 8` cores, `:lp=4` on `6–7` cores) for `>= 2048px` motion workloads in `video_policy.go`; prevented `>= 6`-core hosts from auto-stepping 2K/4K `libsvtav1` down to scroll-regressing `preset 13` in `video_encoder_speed.go`.
- Hardware-first HEVC default & mobile hardware hints: switched default preferred codec and first UI chip to `HEVC` across Desktop, Agent, Client, Store (SQLite default + legacy `auto` normalization), iOS, and Android while retaining AV1 and automatic fallback; plumbed `videoCaps.hardwareEncoders` into iOS/Android N4 and legacy quality drawers with accessible 44pt/48dp one-tap HEVC recommendation banners.
- Click-point text focus hit-testing (`L-201`): added `IsFocusedTextInputAt` in `internal/input` using Windows UIA `IsOffscreen` + `BoundingRectangle` (blocking Chromium/Electron top-level HWND caret short-circuits) and macOS `AXPosition`/`AXSize`/`AXFrame` against virtual display bounds; re-evaluated `hostScreenLockedFn()` dynamically on every delayed probe in `internal/agentapp/text_input_focus.go`.

## 0.1.49

### 中文

- **修复**：恢复工作台设备预览图高清分辨率，修复上一版本预览画面文字模糊的问题。
- **优化**：关闭主窗口隐藏到菜单栏或系统托盘时自动释放主窗口显存与预览缓存，后台常驻内存显著降低，再次打开原位还原。
- **优化**：桌面端启动稳定后主动归还启动期临时内存，并自动清理已移除设备的过期本地预览图缓存。

#### 技术细节

- 恢复工作台 Retina 高清设备预览并清理过期磁盘缓存（`L-200`）：`cmd/deskpeer/device_previews.go` 将 `devicePreviewMaxWidth` / `devicePreviewMaxHeight` 恢复为 `1600×1000` 以覆盖 2× Retina 工作台主预览区（约 `1560×1040 px`）；新增 `pruneStaleDevicePreviews` 在成功拉取非空设备列表后自动删除超过 24 小时的已移除设备历史 `.jpg` 缓存；隐藏至托盘期间不再将新预览回填进内存位图缓存。
- 隐藏到托盘/菜单栏彻底释放主窗口显存与无竞态主线程派发：`cmd/deskpeer/main_window_lifecycle.go` 新增 `mainUpdateQueue` 单协程 FIFO 主线程派发器与 `releaseMainWindowForTray` / `ensureMainWindow`，在 `main.go` 注册 `mygo.App.OnWindowAllClosed` 保活托盘态，隐藏到托盘时清空 `devicePreviews`、即时 `Hide()` 后于下一主循环节拍异步 `Destroy()` 主窗口以释放全部 `IOSurface`/GPU 表面与 UI 缓存（由 `StateKey: "deskpeer-main"` 自动保存并在 `showMainWindow()` 重建时原位还原窗口与重载高清预览）。
- 启动后即时归还启动峰值堆页：`cmd/deskpeer/memory_limit.go` 新增启动稳定后 `3.5s` 一次性 `releaseStartupOSMemory()` 触发 `debug.FreeOSMemory()`，加速回收启动瞬时分配并回落至低常驻水位。

### English

- **Fixed**: Restored crisp full-resolution workbench device previews, fixing blurry preview text introduced in the previous release.
- **Improved**: Releasing main window graphics surfaces and preview caches when minimizing to the menu bar or system tray significantly reduces background memory usage, restoring the exact window layout on reopen.
- **Improved**: Promptly returns temporary startup memory to the OS once the desktop app settles and automatically prunes stale local preview files for removed devices.

#### Technical Details

- Restored HiDPI workbench preview resolution and stale cache pruning (`L-200`): restored `devicePreviewMaxWidth` / `devicePreviewMaxHeight` to `1600×1000` in `cmd/deskpeer/device_previews.go` to match the 2× Retina workbench hero pane (~`1560×1040 px`); added `pruneStaleDevicePreviews` to remove unreferenced preview JPEGs older than 24 hours after loading a non-empty device list; prevented background preview loads/captures from repopulating in-memory bitmaps while hidden in the tray.
- Hide-to-tray main window teardown and FIFO main-thread dispatch: added `cmd/deskpeer/main_window_lifecycle.go` (`mainUpdateQueue`, `releaseMainWindowForTray`, `ensureMainWindow`) and registered `mygo.App.OnWindowAllClosed` in `cmd/deskpeer/main.go`; hiding to tray clears `devicePreviews`, hides immediately, and defers `win.Destroy()` to the next main-loop pass to release all `IOSurface`/GPU drawables and UI caches while preserving geometry via `StateKey: "deskpeer-main"` and recreating cleanly on `showMainWindow()` / `focusWorkbenchForNewTab()`.
- Post-startup heap release: added a one-shot `3.5s` `releaseStartupOSMemory()` pass in `cmd/deskpeer/memory_limit.go` so Go returns initial startup spike pages promptly to the OS.

## 0.1.48

### 中文

- **修复**：修复 macOS 客户端长时间远控时内存持续上涨（每小时增加数十 MB）的问题。
- **优化**：大幅降低 macOS 桌面端远控期间的显存与内存占用，优化多画布显存复用与空闲自动回收。
- **优化**：优化桌面端 4:4:4 高清画质解码、设备卡片预览与会话结束后的内存释放，整体内存占用更轻量稳定。

#### 技术细节

- macOS Metal 原生呈现零泄漏改造与双缓冲（`L-199`）：`internal/display/presenter_darwin_cgo.m` 与 `internal/media/darwin_vt*_cgo.m` 全部 CGO 入口最外层包裹 `@autoreleasepool`，消除 Go 工作线程缺失 RunLoop 自动释放池导致的每帧 `MTLTextureDescriptorInternal` / `CFString` 持续累积；`deskpeer_display_present_cvpixelbuffer` 改用 `[MTLDevice newTextureWithDescriptor:iosurface:plane:]` 直接零拷贝绑定 `CVPixelBuffer` 底层 `IOSurface` 替代 `CVMetalTextureCacheCreateTextureFromImage`，并将 `CAMetalLayer.maximumDrawableCount` 设为 `2` 减少 4K Retina 窗口冗余显存；配套 Darwin 内存泄漏/双缓冲回归测试与跨平台源码守卫。
- 桌面端 Route B 直显顶栏重绘节流：`cmd/deskpeer/session_chrome_repaint.go` 在原生视频直显且诊断抽屉关闭时对例行 FPS/RTT 抖动执行 5 秒节流与 `±3` 死区（全屏收起顶栏时静默，首帧/卡顿 `0 fps`/恢复/编码切换即时刷新），恢复 MyGo 渲染器 2 秒空闲显存回收机制。
- 桌面端 Go 堆与解码缓冲优化：`internal/media/darwin_vt_decode_cgo.m` / `darwin_vt_decode.go` 改用单次加锁直拷 Go 切片替代 `C.malloc` + `C.GoBytes` 双份大缓冲；`cmd/deskpeer/video_presenter_bridge.go` 与 `session_start.go` 在独占帧路径复用 `videoFree` 并收紧池容量至 `3`；`cmd/deskpeer/device_previews.go` 将设备卡片预览尺寸上限由 `1600×1000` 调整至 `800×500`；`cmd/deskpeer/memory_limit.go` 在未显式配置 `GOMEMLIMIT` 时为桌面 GUI 主进程启用 `128 MiB` 软堆上限，并在会话结束后合并延迟释放系统内存。

### English

- **Fixed**: Fixed a macOS memory leak where long remote desktop sessions steadily grew memory usage over time.
- **Improved**: Significantly reduced macOS desktop memory and GPU surface footprint during remote control with double-buffered Metal presentation and idle surface reclamation.
- **Improved**: Lowered desktop memory overhead for 4:4:4 sharp-text decoding, device preview thumbnails, and post-session memory cleanup.

#### Technical Details

- macOS Metal presenter leak fix and double buffering (`L-199`): wrapped all Objective-C / CoreVideo / Metal CGO entry points in `internal/display/presenter_darwin_cgo.m` and `internal/media/darwin_vt*_cgo.m` with `@autoreleasepool` to prevent unbounded per-frame retention of `MTLTextureDescriptorInternal` and `CFString` on Go worker threads; replaced `CVMetalTextureCacheCreateTextureFromImage` with direct zero-copy `[MTLDevice newTextureWithDescriptor:iosurface:plane:]` binding and set `CAMetalLayer.maximumDrawableCount = 2` to trim redundant 4K IOSurface drawables; added Darwin double-buffer and background-thread leak regression tests plus cross-platform source guards.
- Route B direct-display chrome repaint throttling: added `cmd/deskpeer/session_chrome_repaint.go` to throttle routine FPS/RTT top-bar repaints during direct presentation when the diagnostics drawer is closed (`5s` minimum interval, `±3` deadband, suppressed while fullscreen chrome is collapsed, immediate on first values / `0 fps` stall / recovery / codec switch), allowing MyGo's 2-second idle GPU surface trim to reclaim occluded drawables.
- Desktop Go heap and decode buffer optimizations: replaced `C.malloc` + `C.GoBytes` double-copy in `internal/media/darwin_vt_decode_cgo.m` with direct locked copy into a single Go slice; reused `videoFree` (capped at `3` buffers and drained on close) for exclusive-owned frames while isolating shared pinned frames in `cmd/deskpeer/video_presenter_bridge.go`; lowered device preview caps from `1600×1000` to `800×500` in `cmd/deskpeer/device_previews.go`; applied a default `128 MiB` `GOMEMLIMIT` for the desktop GUI process (when unset) plus coalesced post-session `debug.FreeOSMemory()` release in `cmd/deskpeer/memory_limit.go`.

## 0.1.47

### 中文

- **修复**：修复 iOS 与 Android 控制 Windows / macOS 时，直接点击密码框或输入框无法自动弹出手机键盘的问题。
- **修复**：修复切换系统键盘、微信、搜狗、Gboard 等不同手机输入法时键盘无法呼出或切换瞬间自动收起的问题。

#### 技术细节

- Windows / macOS 宿主机文本焦点探测修复（`L-197`）：`internal/input/text_input_focus.go` 与 `internal/input/text_input_focus_windows.go` 改为仅在 `IsValuePatternAvailable == true` 时通过 `GetCurrentPropertyValueEx(..., ignoreDefaultValue=TRUE)` 读取 `UIA_ValueIsReadOnlyPropertyId`，消除无 `ValuePattern` 控件（Windows `PasswordBox` / `LogonUI` PIN 框、Electron、Chrome `contenteditable`、Win11 记事本、Windows Terminal）返回 UIA 默认 `VARIANT_TRUE` 导致的漏检，并在 `GetGUIThreadInfo` 失败时立即重附着活动输入桌面；`internal/input/text_input_focus_darwin.go` 补充无 AX 时的 `IsSecureEventInputEnabled()` 锁屏密码回退、`AXManualAccessibility`/`AXEnhancedUserInterface` 惰性无障碍树唤醒及终端/可编辑选区识别；`internal/agentapp/text_input_focus.go` 将点击后焦点探测窗延长至累计 `750ms` 以覆盖锁屏壁纸滑开动画。
- Android 端系统 IME 桥接加固：`SystemImeBridge.kt` 将 `RemoteImeEditText.alpha` 调至 `0.01f`，结合 `onAttachedToWindow`/`onWindowFocusChanged`、`imm.restartInput`、`showSoftInput`、`WindowCompat.getInsetsController(...).show(WindowInsetsCompat.Type.ime())` 与单次 `140ms` 重试；`RemoteImeAutoTriggerUi.kt` 对 `WindowInsets.ime == 0` 降沿增加 `250ms` 防抖，避免切换输入法或重连输入时的瞬态 0-inset 帧拆毁键盘桥接。
- iOS 端系统 IME 桥接与视口上移加固：移除 `N4SessionView.swift` 外层叠加在 `SystemImeBridgeField` 上的 `.opacity(0.01)`（此前叠加 `field.alpha=0.015` 跌破 UIKit `0.01` 隐藏阈值），将 `field.alpha` 提至 `0.02`；`RemoteImeTapCoordinator.swift` 与 `SessionView.swift` 新增 `SystemImeResponderHelper` 跟踪键盘实际可见态，在第三方键盘自行隐藏却滞留第一响应者时无抖动循环重获焦点、失败 `80ms` 重试并兜底复位 `isFocused = false`；`MetalVideoView.swift` 补齐 `keyboardWillShowNotification`/`keyboardDidShowNotification` 观察及残余 `keyboardLiftY` 清零守卫。

### English

- **Fixed**: Fixed tapping password boxes or text inputs on Windows and macOS hosts from iOS or Android failing to pop up the mobile keyboard.
- **Fixed**: Fixed system keyboards and third-party mobile IMEs (WeChat, Sogou, Gboard, OEM keyboards) failing to open or dismissing mid-switch.

#### Technical Details

- Windows and macOS host text-focus probe fixes (`L-197`): updated `internal/input/text_input_focus.go` and `internal/input/text_input_focus_windows.go` to read `UIA_ValueIsReadOnlyPropertyId` only when `IsValuePatternAvailable` is true via `GetCurrentPropertyValueEx(..., ignoreDefaultValue=TRUE)`, eliminating false rejections caused by UIA's `VARIANT_TRUE` default on `PasswordBox` / `LogonUI` PIN fields, Electron, Chrome contenteditable, Win11 Notepad, and Windows Terminal, and immediately re-attaching the active input desktop when `GetGUIThreadInfo` fails; updated `internal/input/text_input_focus_darwin.go` with `IsSecureEventInputEnabled()` fallback on lock screens, `AXManualAccessibility`/`AXEnhancedUserInterface` lazy AX wakeup, and terminal/selection-editable recognition; extended post-click probing in `internal/agentapp/text_input_focus.go` to `750ms` cumulative for lock-screen slide-up animations.
- Android system IME bridge hardening: raised `RemoteImeEditText.alpha` to `0.01f` in `SystemImeBridge.kt` and coordinated `onAttachedToWindow`/`onWindowFocusChanged`, `imm.restartInput`, `showSoftInput`, `WindowCompat.getInsetsController(...).show(WindowInsetsCompat.Type.ime())`, and a bounded `140ms` retry; added a `250ms` `WindowInsets.ime == 0` dismiss debounce in `RemoteImeAutoTriggerUi.kt` so transient zero-inset frames during IME switching do not tear down the bridge.
- iOS system IME bridge and viewport lift hardening: removed redundant `.opacity(0.01)` stacked on `SystemImeBridgeField` in `N4SessionView.swift` (which pushed effective alpha to `0.00015 < 0.01`) and raised `field.alpha` to `0.02`; added `SystemImeResponderHelper` in `RemoteImeTapCoordinator.swift` / `SessionView.swift` to track live keyboard visibility, cycle stale first responders without clearing bindings, retry focus after `80ms`, and reset `isFocused = false` on failure; added `keyboardWillShowNotification`/`keyboardDidShowNotification` observers and residual `keyboardLiftY` cleanup in `MetalVideoView.swift`.

## 0.1.46

### 中文

- **优化**：桌面端远控默认启用「远端输入法」直通，打字拼音与候选框直接在被控端输入框内原生呈现，并可在会话操作菜单一键切回本机输入法。
- **修复**：修复远控端截图复制后立即在被控端粘贴，首次粘贴仍为上一次剪贴板内容、需要再次粘贴才生效的问题，并大幅加速 macOS 图片剪贴板同步。
- **修复**：修复 Linux 独立被控端与 OpenWrt / ImmortalWRT 唤醒网关因动态链接 glibc 导致无法在 musl 软路由启动的问题。
- **包含 0.1.45 移动端修复**：移动端控制 Windows 点击输入框自动呼出系统输入法，以及锁屏界面呼出键盘自动上移画面避免遮挡密码框。

#### 技术细节

- 桌面端远端输入法直通（PR #174）：`LocalUIPrefs` 新增 `ime_input_mode`（默认 `"remote"`），`cmd/deskpeer/session_video_scale.go` 在远端输入法模式下关闭舞台 `.TextCaret` 与自绘拼音胶囊，`cmd/deskpeer/session_ime.go` 零延迟透传物理按键并屏蔽重复的本地 `WM_CHAR` / `InputCompose`；12T / N4 / 极简三套桌面主题同步提供「远端输入法 / Remote IME」开关与中英文文案。
- 截图复制首次粘贴同步屏障与 macOS 原生 `NSPasteboard`（PR #175）：Go / Android / iOS 三端协议新增向后兼容控制消息 `clipboard.applied` 与 `clipboard_hash`，被控端完成 `backend.Write` 后回传写入确认；控制端新增 `cmd/deskpeer/session_clipboard_paste_sync.go`，收紧 `ChangeCounter` 平台聚焦轮询至 `150ms`、点击/右键（`InputPointerDown`）立即唤醒同步，并在粘贴快捷键/菜单触发时于后台单次同步并等待远端确认后自动重放（已同步内容 0ms 直通，兼容老版无确认被控端设 300ms 宽限）；`internal/clipboard/clipboard_darwin_files_cgo.go` 在 `darwin && cgo` 下改用原生 AppKit `NSPasteboard`（`NSPasteboardTypePNG` / `TIFF -> PNG` / `NSPasteboardItem`）替代 `osascript` 临时文件读写。
- Linux 独立 Agent 纯静态 ELF 修复与门禁（PR #173，`L-196`）：通过 `internal/updatecache/system_proxy.go` 解耦 `github.com/egoist/mygo/netproxy`（`purego`），仅桌面端在 `cmd/deskpeer/update_controller.go` 注入系统代理探测；`VerifyLinuxAgentELF`、`tools/sign-agent-update`、CI/Release 流水线与 `deploy/linux-agent/install-openwrt.sh` 新增非 `ET_EXEC` / `PT_INTERP` / `PT_DYNAMIC` / `purego` 拦截及升级前可执行冒烟校验。

### English

- **Improved**: Desktop remote sessions now default to Remote IME passthrough for native inline composition inside remote text boxes, with a one-click toggle in the session menu to switch back to Local IME.
- **Fixed**: Fixed copying a screenshot on the controller and immediately pasting into the remote host pasting stale clipboard content on the first attempt, and significantly sped up macOS image clipboard sync.
- **Fixed**: Fixed standalone Linux agents and OpenWrt / ImmortalWRT Wake-on-LAN gateways failing to launch on musl systems due to accidental glibc dynamic linking.
- **Includes 0.1.45 mobile fixes**: Automatic mobile keyboard opening when tapping text inputs on Windows hosts, and locked-screen viewport lift keeping password boxes above the keyboard.

#### Technical Details

- Desktop Remote IME passthrough (PR #174): added `ime_input_mode` (default `"remote"`) in `LocalUIPrefs`; disabled local `.TextCaret` and preedit pill rendering in `cmd/deskpeer/session_video_scale.go` while forwarding physical keys immediately and dropping duplicate local text/compose events in `cmd/deskpeer/session_ime.go`; added synchronized "Remote IME" toggles across 12T, N4, and Minimal themes.
- Clipboard paste sync barrier and native macOS `NSPasteboard` PNG I/O (PR #175): added backwards-compatible `clipboard.applied` and `clipboard_hash` across Go, Android, and iOS protocol models; hosts acknowledge `backend.Write` completion; controllers tighten `ChangeCounter` focused polling to `150ms`, wake immediately on `InputPointerDown`, and serialize fresh paste sync off the UI thread before replaying the remote paste chord (0ms pass-through when already applied, 300ms grace for legacy hosts); replaced macOS `osascript` temp-file PNG I/O with native AppKit `NSPasteboard` (`NSPasteboardTypePNG` / TIFF-to-PNG / `NSPasteboardItem`) under `darwin && cgo`.
- Static Linux standalone agent ELF fix and guardrails (PR #173, `L-196`): decoupled `github.com/egoist/mygo/netproxy` (`purego`) from `internal/updatecache` via `SetSystemProxyFunc` injected only by desktop `cmd/deskpeer/update_controller.go`; tightened `VerifyLinuxAgentELF`, `tools/sign-agent-update`, CI/Release workflows, and `deploy/linux-agent/install-openwrt.sh` to reject `PT_INTERP`/`PT_DYNAMIC`/`purego` and smoke-test before binary swap.

## 0.1.45

### 中文

- **修复**：修复移动端控制 Windows 时直接点击画面输入框无法自动呼出输入法的问题（兼容微信、浏览器、Electron、记事本、终端、搜索框与键入隐藏光标等场景）。
- **修复**：修复远端处于锁屏界面时，iOS（含 Android 同级）呼出输入法画面未上移导致密码框仍被键盘遮挡的问题。

#### 技术细节

- Windows 光标同步加固与宿主机点击文本焦点探针（`L-195`）：`internal/input/cursor_shape_windows.go` 改用附着活动输入桌面的独立 `LockOSThread` 工作线程（兼容 `DeskPeerService` / `Winlogon ↔ Default` 切换）并新增 `GetIconInfo` / `GetBitmapBits` 光标位图指纹缓存匹配；新增纯 Go（`CGO_ENABLED=0`）原生文本焦点探测（Windows `GetGUIThreadInfo` + `CUIAutomation8`/`IUIAutomation2` `200ms` 超时保护，macOS `AXUIElement` 同步支持），在移动端会话主左键抬起后异步多步探测（`35ms → +85ms → +140ms → +220ms`，覆盖 Chromium/Electron 首次 `WM_GETOBJECT` 惰性无障碍激活）并发送向后兼容控制消息 `input.text_focus`，Android/iOS（12T / 极简 / N4）经单调脉冲 `remoteTextInputFocusSeq` 走严格点击门控直呼纯系统 IME。
- iOS/Android 锁屏键盘视口上移修复（`L-179`）：`TouchGestureMath` 新增 `effectiveKeyboardFocusNormY` 在锁屏态将焦点锚点下限钳至远端 OS 密码框区域（Windows/Linux `0.68`、macOS `0.86`）；iOS `SessionView`/`N4SessionView` 视频舞台外层补充 `.ignoresSafeArea(.keyboard)`，`MetalVideoView` 持久化 `lastKeyboardFrameInScreen`、监听 `keyboardDidChangeFrame` 并在每次布局经 `window.convert(..., from: nil)` 动态重算重叠（修复 N4 竖屏分屏触控板收起竞态及 iPhone 横屏安全区窄键盘误判为 iPad 悬浮键盘）。

### English

- **Fixed**: Fixed tapping text inputs on Windows hosts from Android or iOS not automatically opening the mobile keyboard across browsers, Electron apps, chat apps, Notepad, terminals, and hidden pointers.
- **Fixed**: Fixed locked remote screens on iOS (and Android) not shifting upward when opening the keyboard, keeping the password box visible above the keyboard.

#### Technical Details

- Hardened Windows cursor sync and added host post-click text focus probing (`L-195`): moved `CurrentCursorShape` in `internal/input/cursor_shape_windows.go` onto an OS-locked active-input-desktop worker with bitmap/hotspot FNV-1a fingerprint fallback; added pure-Go (`CGO_ENABLED=0`) native focused text-input detection (`GetGUIThreadInfo` + `CUIAutomation8`/`IUIAutomation2` with `200ms` timeouts on Windows, plus `AXUIElement` on macOS) triggered after primary mouse release on mobile sessions with multi-step probing (`35ms → +85ms → +140ms → +220ms`) and backwards-compatible `input.text_focus` control events wired into Android/iOS (12T / Minimal / N4) tap-gated `RemoteImeAutoTrigger`.
- Lock-screen docked keyboard viewport lift (`L-179`): added `TouchGestureMath.effectiveKeyboardFocusNormY` clamping lock-screen lift anchors to the host OS password prompt region (`0.68` on Windows/Linux, `0.86` on macOS); added `.ignoresSafeArea(.keyboard)` to iOS desktop video stages and dynamic screen-to-window keyboard overlap recomputation across `layoutSubviews` and `keyboardDidChangeFrameNotification` in `MetalVideoView` with `isPhone` docked-keyboard handling.

## 0.1.44

### 中文

- **修复**：修复 macOS 开启开机自启或启动客户端后，程序坞出现多个 DeskPeer 图标并反复弹跳的问题。
- **优化**：修复 macOS 与 Linux 开机自启后台服务与主程序同时运行时的重复拉起循环，降低后台 CPU 占用与日志增长。

#### 技术细节

- macOS 单包后台进程防弹跳与锁前零 AppKit 初始化（`L-194`）：在 `mygo.json` 为 `DeskPeer.app` 声明 `LSUIElement=true`（并在 `.github/workflows/release.yml` 与 `internal/repoguard/macos_bundle_test.go` 增加门禁），使 `DeskPeer --agent` 与 `doctor` 出生即 `UIElement`（永不触发 `kLSNotifyApplicationBirth` 的 `Foreground` 广播与 `recent-apps` 重复图标），GUI 主程序启动时仍由 MyGo 主动切回 `NSApplicationActivationPolicyRegular`；同时在 `internal/agentapp/{main,share,doctor}.go` 将 `probeInstanceLock` 提前到凭据读取前，并将 `configureAgentBackgroundPolicyFn` 延后至获取实例锁之后。
- macOS `launchd` 与 Linux `systemd` 自启防重启风暴：新增 `internal/agentapp/autostart_exit.go`，对 `launchd` 托管进程（匹配 `XPC_SERVICE_NAME=top.syngnat.deskpeer.agent` 或 `DESKPEER_LAUNCHD_AGENT=1` 且无 `DESKPEER_PARENT_PID`）在已运行、永久鉴权失效或未登录无凭据时返回退出码 `0` 解除 `KeepAlive.SuccessfulExit=false` 10 秒死循环（瞬态失败仍退出 `1` 重试，GUI 托管子进程与 Windows 服务仍保留退出码 `3`/`4`）；`internal/autostart/render.go` 为 `launchd` plist 补充 `DESKPEER_LAUNCHD_AGENT=1`、为 Linux `systemd` 单元补充 `RestartPreventExitStatus=3 4`，并在 `cmd/deskpeer/account_sync.go` 自动刷新旧版 Linux 桌面单元。

### English

- **Fixed**: Fixed an issue on macOS where enabling autostart or running DeskPeer caused duplicate DeskPeer icons to appear and repeatedly bounce in the Dock.
- **Improved**: Eliminated background restart loops on macOS and Linux when autostart runs alongside the desktop app, reducing idle CPU usage and log growth.

#### Technical Details

- macOS single-bundle background agent isolation & lock-before-AppKit initialization (`L-194`): declared `LSUIElement=true` in `mygo.json` (enforced by `.github/workflows/release.yml` and `internal/repoguard/macos_bundle_test.go`) so `DeskPeer --agent` and `doctor` launch natively as `UIElement` without emitting `Foreground` LaunchServices birth events or polluting Dock `recent-apps`, while the GUI promotes itself to `NSApplicationActivationPolicyRegular`; moved `probeInstanceLock` ahead of credential loading and deferred `configureAgentBackgroundPolicyFn` until after instance-lock acquisition in `internal/agentapp/{main,share,doctor}.go`.
- macOS `launchd` and Linux `systemd` autostart crash-loop prevention: added `internal/agentapp/autostart_exit.go` so `launchd`-managed agents (`XPC_SERVICE_NAME=top.syngnat.deskpeer.agent` or `DESKPEER_LAUNCHD_AGENT=1`, no `DESKPEER_PARENT_PID`) exit `0` on already-running, permanently expired auth, or signed-out missing credentials (preserving exit `1` for transient retries and exit `3`/`4` for GUI children and Windows Service); added `DESKPEER_LAUNCHD_AGENT=1` to `RenderLaunchdPlist`, `RestartPreventExitStatus=3 4` to `RenderSystemdUnit`, and automatic unit refresh in `cmd/deskpeer/account_sync.go`.

## 0.1.43

### 中文

- **新增**：支持从桌面端与移动端对 Linux 独立被控端和 OpenWrt 唤醒网关一键远程升级（含单设备升级与批量更新）。
- **修复**：移动端呼出输入法时不再显示遮挡画面的底部按键条，直接点击远端输入框即可自动呼出系统输入法。
- **优化**：iOS 与 Android 使用停靠键盘（包括横屏第三方输入法）时自动上移远端画面，保持当前输入框清晰可见且点击坐标精准对齐。

#### 技术细节

- 独立 Linux Agent / OpenWrt WoL 网关远程自更新：新增 `tools/sign-agent-update`、`internal/updatecache/selfupdate_agent.go`、`internal/agentapp/remote_update_standalone.go` 及 `reexec_{unix,other}.go`，在 `.github/workflows/release.yml` 产出不含 FFmpeg 的签名轻量更新包（`deskpeer-agent-lite-<version>-linux-{amd64,arm64}.tar.gz` 与 `update-agent-linux-{amd64,arm64}.json`），桌面与移动端（12T / 极简 / N4）同步放开 `wol_relay` 网关节点的远程升级入口与状态展示。
- 移动端输入法与停靠键盘视口上移（`L-179`）：移除 Android `InlineKeyboardBar` 与 iOS `InlineKeyboardAccessoryBar`；新增双端同构 `RemoteImeAutoTrigger` 点击门控状态机（直触等待 `cursor.shape == "text"` / 原位重点击 / 远距确认取消，触控板悬停不误弹）及 `RemoteSystemImeHost` / `SystemImeBridgeField` 重拉起与锁屏 `directInput`；新增 `TouchGestureMath.computeKeyboardViewportLift` 与 `keyboardOverlapInView`，在 iOS `MetalVideoView` 与 Android `SessionViewportState` 同步上移停靠键盘覆盖下的远端画面与点击/光标坐标映射（忽略悬浮键盘，并修复 iOS 竖屏高键盘误翻横屏判定）。

### English

- **New**: One-click remote updates from desktop and mobile for standalone Linux agents and OpenWrt Wake-on-LAN gateways, including bulk updates.
- **Fixed**: Mobile sessions no longer show an obstructing bottom key bar when opening the keyboard, and tapping a remote input box now raises the system IME directly.
- **Improved**: Docked keyboards on iOS and Android (including landscape third-party IMEs) automatically lift the remote viewport so the active input box stays visible and accurately aligned.

#### Technical Details

- Standalone Linux agent / OpenWrt WoL gateway remote self-update: added `tools/sign-agent-update`, `internal/updatecache/selfupdate_agent.go`, `internal/agentapp/remote_update_standalone.go`, and `reexec_{unix,other}.go`; updated `.github/workflows/release.yml` to publish signed FFmpeg-free archives (`deskpeer-agent-lite-<version>-linux-{amd64,arm64}.tar.gz`) and manifests (`update-agent-linux-{amd64,arm64}.json`), with desktop/Android/iOS UI support across 12T, Minimal, and N4 themes.
- Mobile headless IME & docked-keyboard viewport lift (`L-179`): removed Android `InlineKeyboardBar` and iOS `InlineKeyboardAccessoryBar`; added cross-platform `RemoteImeAutoTrigger` tap-gated IME controller with `RemoteSystemImeHost` / `SystemImeBridgeField` re-trigger and lock-screen `directInput`; added `TouchGestureMath.computeKeyboardViewportLift` and `keyboardOverlapInView` in iOS `MetalVideoView` and Android `SessionViewportState` with coordinate/cursor compensation and safe portrait/landscape orientation detection.

## 0.1.42

### 中文

- **修复**：修复切换其他应用再回到 DeskPeer 前台后容易出现 0 FPS 卡顿、需等待十余秒才恢复的问题。
- **修复**：修复 P2P 直连使用 VP9、VP8 或低码率软件编码时，网络抖动丢包可能触发长达 14–20 秒等待关键帧冻帧的问题。
- **优化**：macOS 控制端在后台运行实时会话时不再被系统限频或合并网络定时器，窗口回到前台时可立即刷新最新画面并加速恢复。

#### 技术细节

- 全软编 P2P 5 秒周期关键帧（`L-193`）：`internal/agentapp/video_policy.go` 新增 `periodicKeyframeInterval` 与 `videoEncoderArgsWithTransport`，并接入 `video_raw_args.go` 及 `video_rtp_{windows,darwin,linux}.go` 按 `!isTightRelayPacingForCap` 传参，使 `libvpx-vp9`、`libvpx`、`libsvtav1`、`libaom-av1` 在 P2P / 宽带 TURN 下即使 ABR 降至 `<= 4.8 Mbps`（如 `1.7 Mbps`）也保持 5 秒周期 GOP（窄带 TURN 保留 20 秒 GOP 防呼吸效应），彻底消除与 20 秒 `rtcpSoftwareKeyframeRestartCooldown` 叠加导致的 14–20 秒 0 FPS 死区。
- macOS 控制端后台防限频与回焦恢复：新增 `internal/mediaexec/realtime_darwin.go`（`BeginRealtimeMedia` 按引用计数持有 `NSActivityUserInitiatedAllowingIdleSystemSleep | NSActivityLatencyCritical`）；`cmd/deskpeer/session_video_rtp.go` 与 `win_keyhook_logic.go` 在失焦时放宽 RTP 重排窗口至 `[250ms, 400ms]`、将停滞恢复下限提至 `250ms`，并在 `onSessionWindowFocus` 调用 `nudgeVideoOnFocus` 立即触发待绘制帧重绘与限流 PLI。

### English

- **Fixed**: Switching away to another app and returning to DeskPeer no longer stalls at 0 FPS for 10+ seconds before recovering.
- **Fixed**: P2P sessions using software VP9, VP8, or stepped-down bitrates no longer freeze for 14–20 seconds waiting for a keyframe after packet gaps.
- **Improved**: The macOS desktop viewer now stays off background timer coalescing and CPU throttling during active sessions and refreshes immediately when refocused.

#### Technical Details

- Uniform 5s P2P software GOP (`L-193`): added `periodicKeyframeInterval` and `videoEncoderArgsWithTransport` in `internal/agentapp/video_policy.go`, wired through `video_raw_args.go` and `video_rtp_{windows,darwin,linux}.go` using `!isTightRelayPacingForCap` so `libvpx-vp9`, `libvpx`, `libsvtav1`, and `libaom-av1` keep a 5s periodic GOP on P2P and wide TURN even when ABR steps below `4.8 Mbps` (keeping 20s GOP on narrow TURN).
- macOS realtime media activity & focus recovery: added `internal/mediaexec/realtime_darwin.go` holding refcounted `NSActivityUserInitiatedAllowingIdleSystemSleep | NSActivityLatencyCritical` in `BeginRealtimeMedia`; widened unfocused RTP reorder timeout to `[250ms, 400ms]` and stalled P2P reorder floor to `250ms` in `cmd/deskpeer/session_video_rtp.go`; added `nudgeVideoOnFocus` in `onSessionWindowFocus` to immediately flush staged redraws and request a rate-limited PLI when waiting for a keyframe.

## 0.1.41

### 中文

- **新增**：远控支持 Windows Hello 人脸识别笔记本；自动解锁、点击「呼出密码框」或直接按 Enter 均会临时切到 PIN 或密码，解锁后自动恢复人脸。
- **新增**：Windows 桌面端支持原生 Windows Hello 解锁应用，可在启动恢复及隐藏到托盘后自动锁定，并保留账号密码登录回退。
- **变更**：被控端防窥隐私黑屏改为默认开启；锁屏连接时自动延后至解锁后再启用，已关闭过的配置或不支持的设备会自动跳过。
- **修复**：Windows 系统服务未安装或已停止时自动触发一次安装与启动修复；取消授权后不再重复弹窗，并在主界面与托盘持续提供一键修复入口。
- **优化**：Agent CLI 统一三档审批模式并让 Codex 自动审批真正生效，审批卡片改为按对话顺序内联展示并折叠已处理项。
- **优化**：Agent CLI 桌面端支持快捷键直接粘贴截图与文件，桌面与手机端上传附件均可同时选择本机文件或远端电脑文件。

#### 技术细节

- Windows Hello 人脸识别与锁屏 Enter 切换：新增 `internal/winlock/credential_provider*.go`（`manualRevealCoordinator` 串行管理 `UserTile\<SID>` / `LastLoggedOnProvider` 临时切换、解锁后自动恢复与 `Winlogon` SAS 失败重试）；新增 `internal/input/lock_enter.go`（`lockScreenProbeCache` + `LockStateObserver` 消除解锁态热路径 RPC，并在 `PerformSystemAction` 与 `Enter` 路径统一置 `forceDesktopCheck`）；`internal/winlock/winlock_windows.go` 缓存 `IsRunningAsSystem()`；新增 `internal/winhello` 原生 WinRT `UserConsentVerifier` 与 `winbio.dll!WinBioEnumBiometricUnits(WINBIO_TYPE_FACIAL_FEATURES)` 传感器探测，异步取消后短暂等待脱离 `Started` 再 `Close()`；桌面端（12T / N4）新增 `win_hello*.go`、`ui_n4/auth/biometric_lock.go` 与 `panels_windows_hello.go`，启动恢复/托盘唤醒全走异步 `a.update` 队列并隔离锁定态非审批弹窗与 `Ctrl/Cmd+K`。
- 隐私黑屏默认开启与安全保护：`internal/hostsession/policy.go` 升级 `PolicyVersion = 2` 默认 `PrivacyCurtain: true`；`internal/agentapp/host_session.go`、`unlock_windows.go` 与 `screen_lock_sync.go` 统一在锁屏连接期延迟自动黑屏（含手动解锁）并于解锁后仅启用一次，锁屏期手动关闭则取消延迟，且对 `auto == true` 遇到不兼容后端（如无 VDD 的 `gdigrab`）或 `ErrUnsupported` 静默跳过不弹错；补齐 `headless` 隔离。
- Windows 系统服务自愈（`L-190`）：新增 `cmd/deskpeer/win_service_recovery.go` 与 `managed_agent_service_policy.go` 策略（锁定态与 `BiometricLocked` 态暂缓 UAC，解锁后重新查询真实 SCM 状态再决定恢复，失败分支不再误置 `winServiceMatchesInstall = true`）；三端同步更新安全桌面拦截文案与 `remoteSecureDesktopBlocked` 状态控制。
- Agent CLI 三档审批、内联时间线、粘贴与双源上传（`L-189` / `L-191` / `L-192`）：新增 `internal/agentcli/permission_modes.go`、`internal/agentapp/agent_cli_host_files.go`、`cmd/deskpeer/uibridge/{agent_clipboard,agent_host_files_state,agent_modes,agent_timeline}.go`、`cmd/deskpeer/session_agent_host_files*.go`、`ui_n4/session/agent_host_file_modal.go` 及 Android/iOS 对应 `AgentPermissionMode` / `N4AgentModePicker` / `N4AgentHostFile*` 组件；Codex `app-server` 自动审批传 `approvalPolicy="never"`；工作区文件以 `notOwned: true` 零拷贝引用防误删，外部文件以 `io.LimitReader` 复制到 `.deskpeer-attachments/` 暂存，访客严格锁定在 `AllowedRoots` 内并裁剪 `host_browse_result` `< 58 KiB`。

### English

- **Added**: Remote unlock now supports Windows Hello Face laptops—auto-unlock, "Show password box", and pressing Enter temporarily switch to PIN or password and restore Face afterward.
- **Added**: The Windows desktop client adds native Windows Hello app lock on startup restore and hide-to-tray, with password sign-in fallback.
- **Changed**: Host privacy blackout now defaults to enabled; connections to locked hosts defer blackout until unlock, and unsupported setups skip quietly.
- **Fixed**: Missing or stopped Windows services now trigger one-shot self-recovery without looping prompts; declining keeps a persistent one-click fix in the UI and tray.
- **Improved**: Agent CLI unifies three approval modes across all platforms with working Codex auto-approve, and renders approvals inline with resolved groups collapsed.
- **Improved**: Desktop Agent CLI supports shortcut pasting for screenshots and files, and all clients can attach either controller-local or host-side files directly.

#### Technical Details

- Windows Hello & lock-screen Enter switch: added `internal/winlock/credential_provider*.go` (`manualRevealCoordinator` serializing `UserTile\<SID>` / `LastLoggedOnProvider` switching, restore watcher, and `Winlogon` SAS-failure retry); added `internal/input/lock_enter.go` (`lockScreenProbeCache` + `LockStateObserver` eliminating unlocked hot-path WTS RPCs and forcing `forceDesktopCheck` on both `Enter` and `PerformSystemAction`); cached `winlock.IsRunningAsSystem()`; added `internal/winhello` using WinRT `UserConsentVerifier` and `winbio.dll!WinBioEnumBiometricUnits(WINBIO_TYPE_FACIAL_FEATURES)` with clean cancel-then-close handling; wired desktop lock gates in `win_hello*.go`, `ui_n4/auth/biometric_lock.go`, and `panels_windows_hello.go` using async `a.update` queuing while blocking non-approval overlays and `Ctrl/Cmd+K` when locked.
- Privacy curtain default-ON & safety guards: bumped `hostsession.PolicyVersion = 2` defaulting `PrivacyCurtain: true`; deferred automatic blackout while locked across both auto-unlock and manual-unlock flows via `applyDeferredPrivacyCurtainAfterUnlock` (cleared by manual toggles while locked); skipped incompatible backends (`gdigrab` without VDD) and `ErrUnsupported` quietly when `auto == true`; guarded `headless` sessions.
- Windows service recovery (`L-190`): added `cmd/deskpeer/win_service_recovery.go` and policy updates in `managed_agent_service_policy.go` (deferring UAC during `SessionLocked` or `BiometricLocked`, re-querying live SCM state on resume, preserving `winServiceMatchesInstall` on failed installs); updated cross-platform secure-desktop warnings and `remoteSecureDesktopBlocked` handling.
- Agent CLI approvals, timeline, paste & dual-source uploads (`L-189` / `L-191` / `L-192`): added `internal/agentcli/permission_modes.go`, `internal/agentapp/agent_cli_host_files.go`, desktop `uibridge`/12T/N4 mode & host-file components, and Android/iOS parity screens; passed `approvalPolicy="never"` for Codex `app-server` auto-approve; enforced `notOwned: true` zero-copy references for in-workspace files, `.deskpeer-attachments/` staging for external files, guest `AllowedRoots` confinement, and `< 58 KiB` `host_browse_result` framing.

## 0.1.40

### 中文

- **新增**：远控锁屏电脑（尤其是提示触控 ID 或输入密码的 macOS 锁屏界面）时，全端会自动识别锁屏状态，并提供一键「呼出密码框」入口，解锁后自动收起。
- **优化**：桌面端连入或切换回锁屏会话标签后，画布会自动接管焦点，直接按键盘 Enter 即可快速呼出密码输入框并继续输入密码，无需先用鼠标点击画面。
- **优化**：Android 与 iOS 手机端在远端锁屏时会在画面顶部浮出「呼出密码框」按钮，轻点即可一步唤起远端密码输入框并打开手机键盘，同时在 Mac 快捷条补充了常用 Enter 键。
- **修复**：桌面端开启「仅查看」模式时，同步禁用并拦截所有远端系统动作与「呼出密码框」按钮，避免意外向被控端发送按键。

#### 技术细节

- 跨端锁屏状态同步与系统动作：`internal/protocol/datachannel.go`、Android `ProtocolModels.kt` 与 iOS `ProtocolModels.swift` 新增 `ControlScreenLockState`（`screen.lock_state`，复用可选 `locked` 字段兼容旧端）及 `SystemActionRevealPasswordPrompt`（`reveal_password_prompt`，旧版 Agent 自动回退发送 `Enter`）。
- 被控端检测与硬件按键注入：`internal/agentapp/screen_lock_sync.go` 以 `sync.Once` 幂等轮询锁屏状态并按变更推送——macOS 单次查询 `capture.ScreenLocked()`（`CGSSessionScreenIsLocked`），Windows 经新增 `winlock.IsActiveConsoleLocked()` 仅读取 WTS 会话锁标志以规避 UAC `Winlogon` 安全桌面误报；`internal/input/system_action_darwin.go` 先调用 `capture.WakeDisplay()` 再以 `flags=0` 投递 20ms 保持时长的硬件 `Return`（`CGKeyCode 36`），Windows 在 `system_action_windows.go` 同步调用 `WakeDisplay()` 后发送 `VK_RETURN`。
- 桌面端（12T / N4）焦点与仅查看防线：新增 `cmd/deskpeer/session_screen_lock.go` 与 `cmd/deskpeer/ui_n4/session/lock_banner.go`，在 `session_video_scale.go` 首帧进入可交互态、点击「呼出密码框」按钮及 `session_manager.go` `activateSessionTab` 切回桌面标签时主动交接画布焦点；`session_system_actions.go` 改用 `inputAllowed("key")` 统一拦阻 `localViewOnly` 与无键盘权限态，并同步置灰 12T/N4 提示条及操作菜单按钮。
- 移动端（Android / iOS，12T / N4）浮出按钮与无重叠排布：Android 新增 `N4SessionTopAlerts`（`N4ScreenLockPrompt.kt`）与 12T 单列顶栏容器避免多行警告与胶囊重叠；iOS 将锁屏胶囊合入 `N4SessionWarningBanner` 顶栏 `VStack`（保持 iOS 16 兼容与 `≤ 10` 子项）并同步 legacy `SessionView`；双端点击胶囊均显式执行 `reveal_password_prompt` 并打开系统键盘（遵守 L-179），同时在 `macQuickStrip` 补充 `Enter` 并补齐三端中英文资源与单元测试。

### English

- **Added**: Remote sessions detect locked hosts (including macOS Touch ID / Enter Password lock screens) and show a quick "Show password box" action across desktop and mobile that hides once unlocked.
- **Improved**: Desktop sessions automatically focus the remote canvas on the first frame and when switching back to a locked tab, so pressing Enter reveals the password box without clicking first.
- **Improved**: Android and iOS float a "Show password box" pill while the host is locked—one tap reveals the remote password field and opens the mobile keyboard, and Enter is now on the Mac shortcut strip.
- **Fixed**: Desktop View-only mode now blocks and disables remote system actions and the "Show password box" button so watch-only sessions cannot accidentally send keystrokes.

#### Technical Details

- Cross-platform protocol & action: added `ControlScreenLockState` (`screen.lock_state`, reusing optional `locked`) and `SystemActionRevealPasswordPrompt` (`reveal_password_prompt`, falling back to `Enter` on legacy agents) across Go (`internal/protocol/datachannel.go`), Android (`ProtocolModels.kt` / `InputMappings.kt`), and iOS (`ProtocolModels.swift` / `RemoteCodeFormatter.swift`).
- Host lock polling & input injection: added `internal/agentapp/screen_lock_sync.go` guarded by `screenLockSyncOnce`—macOS polls `capture.ScreenLocked()` once per tick, Windows queries WTS session lock state via `winlock.IsActiveConsoleLocked()` so UAC `Winlogon` prompts are not misclassified as lock screens; `internal/input/system_action_darwin.go` wakes the display and posts a clean `flags=0` hardware `Return` (`CGKeyCode 36`) with a 20ms hold, and `system_action_windows.go` wakes before `VK_RETURN`.
- Desktop (12T / N4) focus & view-only guards: added `cmd/deskpeer/session_screen_lock.go` and `cmd/deskpeer/ui_n4/session/lock_banner.go`, wired canvas focus handoff on first interactive frame, reveal-button click, and `activateSessionTab`, and switched `triggerRemoteSystemAction` to `inputAllowed("key")` while disabling 12T/N4 actions during `localViewOnly`.
- Mobile (Android / iOS, 12T / N4) prompt & layout: stacked top warnings and the lock-screen pill in a single vertical container on Android (`N4SessionTopAlerts` / `SessionScreen.kt`) and iOS (`N4SessionWarningBanner` / `SessionView.swift`) to avoid overlap, opened the IME only on explicit pill tap (preserving L-179), added `Enter` to `macQuickStrip`, and updated localizations and unit tests.

## 0.1.39

### 中文

- **修复**：Agent CLI 左侧项目树现在只显示当前选中 Agent 的工作区，不再把历史目录、主目录或内部临时目录当成项目，解决侧栏出现大量空工作区的问题。
- **新增**：工作区树新增归档过滤与空工作区显隐开关；可按当前 Agent 单独筛选查看归档会话，也可手动隐藏或恢复零会话工作区。
- **新增**：支持读取 Codex 归档会话（含压缩记录），可在 DeskPeer 中筛选并打开查看历史对话。
- **优化**：兼容 Codex 按账号保存的工作区根目录，同时让活动会话优先加载，避免归档会话挤占常用会话列表。
- **优化**：桌面 12T、N4 与 Android、iOS 的项目树和历史过滤保持一致，并完成中英文界面适配。

#### 技术细节

- Agent 工作区隔离与归档过滤（L-188）：移除 Codex `config.toml [projects.*]` 信任表扫描与 `runtime_workspace_roots` 项目导入，新增 `.codex-global-state.json` owner-scoped roots 解析；原生发现统一过滤用户主目录、CLI 隐藏状态目录与 Claude `scratch-workspaces`；Go `uibridge.BuildAgentProjectTree`、Android `AgentProjectTree.kt`、iOS `AgentProjectTree.swift` 同步按 `selectedAgentID` 隔离 discovered workspaces，并仅在无 discovered workspaces 时回退 `allowed_roots`；`AgentHistoryItem` 三端新增 `archived` 字段，Codex SQLite 按活动/归档两路独立限额查询并与 `archived_sessions/*.jsonl` / `*.jsonl.zst` 有界解码结果合并去重（恢复时优先 SQLite 索引），catalog 走 `ListActiveWithNative` 并在合并原生归档状态后过滤，`history_list` 与 frame 裁剪保留活跃/归档配额；空工作区过滤仅隐藏 `SessionCount == 0` 的非当前工作区；客户端刷新 catalog 时合并保留已缓存归档行，避免归档视图被清空；桌面 `ui-prefs.json` 持久化空工作区与归档过滤偏好，新增三端模型、项目树、UI 与 i18n 回归测试。

### English

- **Fixed**: The Agent CLI project sidebar now scopes workspaces to the selected agent and no longer treats history folders, the home directory, or temporary internal folders as projects, eliminating dozens of empty workspaces.
- **Added**: Active, Archived, and All filters plus a toggle to show or hide empty workspaces in the project tree; archived conversations can be filtered per agent, and zero-session workspaces can be hidden or restored manually.
- **Added**: Codex archived conversations (including compressed rollout files) can now be discovered, filtered, and opened in DeskPeer.
- **Improved**: Codex account-scoped workspace roots are supported, while active conversations load first so archived ones do not crowd out recent work.
- **Improved**: Desktop 12T/N4 and Android/iOS now share the same project-tree and history filter behavior, with localized controls.

#### Technical Details

- Agent workspace isolation and archive filtering (L-188): removed Codex `config.toml [projects.*]` trust-registry scanning and `runtime_workspace_roots` project imports; added owner-scoped roots parsing in `.codex-global-state.json`; filtered the user home directory, hidden CLI state directories, and Claude `scratch-workspaces` during native discovery; aligned Go `uibridge.BuildAgentProjectTree`, Android `AgentProjectTree.kt`, and iOS `AgentProjectTree.swift` to scope discovered workspaces by `selectedAgentID` and fall back to `allowed_roots` only when no discovered workspaces are reported; added `archived` to `AgentHistoryItem` across Go/Kotlin/Swift; Codex SQLite now queries active and archived rows with separate bounded limits and merges them with bounded decoding of `archived_sessions/*.jsonl` / `*.jsonl.zst` rollouts (preferring SQLite transcripts on restore); catalog uses `ListActiveWithNative` and filters after merging native archive state, while `history_list` and frame fitting preserve balanced active/archived quotas; hide-empty only hides non-current workspaces with `SessionCount == 0`; clients retain cached archived rows across catalog refreshes; desktop persists empty-workspace and archive filters in `ui-prefs.json`; added model, tree, UI, and i18n regression tests across desktop and mobile.

## 0.1.38

### 中文

- **新增**：远程 Agent 对话流支持实时权限确认选项与 AI 多选提问卡片，全端可直接点选授权或作答，无需切换终端。
- **优化**：macOS 与 Linux 桌面端正式与 Windows 对齐，将后台被控进程合并入主程序，安装包更精简（macOS 应用体积减少约 18 MB），不再包含嵌套应用或独立后台代理文件。
- **优化**：macOS 屏幕录制、辅助功能与麦克风等系统权限统一归属主应用，升级后不再区分主程序与后台助手两套权限，且后台运行时不会出现重复的 Dock 图标。
- **优化**：Windows、macOS 与 Linux 桌面端在升级启动时会自动迁移旧版开机自启配置，Linux 桌面升级会自动清理已退役的旧代理文件，无界面 Linux 服务器与软路由独立包不受影响。
- **修复**：修复 Windows 用户态被控进程下远程 Shell（PowerShell 7 / Windows PowerShell / CMD）连接后立即显示「终端已退出: 0」的问题。
- **修复**：修复 Windows 锁屏界面或鼠标停靠屏幕边缘时偶发黑屏不断重连的问题。
- **修复**：加强 Windows 系统服务保护，避免用户态登录或开发进程抢占、误停在线系统服务导致锁屏自动解锁与 PIN 安全桌面失效。
- **修复**：修复远程唤醒与局域网唤醒网关失效或误报成功的问题，新增唤醒网关选择器与无线网卡提示，关机唤醒更可靠。

#### 技术细节

- Agent CLI 对话流实时权限与 AI 多选提问（L-186）：扩展 `internal/protocol` 支持 `AgentApprovalOption`（`option_id` / `allow_always`）、`AgentQuestionRequest`（`question_request` / `question_resolved` / `question_answer`）与 `awaiting_input` 任务状态；`internal/agentcli` 新增 Unix/Windows 双向 stdin 传输、`QuestionBroker` 与三大交互协议驱动（`agy acp --stdio` 含 `elicitation` 能力声明与 `-32002` 自动回退、`claude --input-format stream-json --permission-prompt-tool stdio`、`codex app-server --stdio`）；`internal/agentapp` 编排实时权限/提问事件与外部访客隔离；桌面端（12T / N4 / 极简）与移动端（Android / iOS）全端新增多选项授权卡片与单选/多选/自定义输入提问卡片。
- 全桌面端单二进制被控合入（L-173）：macOS 淘汰嵌套 `DeskPeerAgent.app`、Linux 桌面淘汰随包 `deskpeer-agent`，三大桌面端统一由主程序 `--agent` 运行托管被控进程；无界面 Linux 服务器与 OpenWrt 独立包继续经 6 行薄入口 `cmd/deskpeer-agent` 构建以保持零 GUI 依赖。
- Windows 远程 Shell ConPTY 修复（L-183）：`internal/terminal/pty_windows.go` 通过 `buildConPTYStartupInfo` 为 `STARTUPINFOEX` 设置 `windows.STARTF_USESTDHANDLES` 并保持 `StdInput/StdOutput/StdError` 为零，避免父进程（用户态托管被控端）重定向的 `NUL`/`io.Discard`/日志句柄被 `NtCreateUserProcess` 复制到子 Shell 导致立即 EOF 退出码 0。
- Windows 锁屏/边缘光标 `VideoProcessorBlt 0x80070057` 修复（L-184）：`internal/media/mf_policy.go` 新增 `clipD3D11CursorRects` 严格裁剪光标源/目标矩形至纹理边界并对齐 NV12 偶数坐标，`capture_d3d11_windows.go` 同步设置 stream 1 `SourceRect`/`DestRect` 并在 2-stream `VideoProcessorBlt` 失败时回退 1-stream 桌面直出。
- Windows 系统服务防抢占与诊断增强（L-185）：`internal/agentapp/instance_lock.go` 的 `replaceLockModeForce` 同样禁止非系统用户态进程抢占在线已登录 `LocalSystem` 服务锁；`cmd/deskpeer/close_behavior.go` 在开发构建与已安装服务不匹配时不再停止生产 `DeskPeerService`；`cmd/deskpeer/managed_agent.go` 在非开发安装短暂 SCM 不匹配时自动调度快速服务对账；`cmd/deskpeer-service` 补充停服与子进程退出码日志。
- 唤醒与唤醒网关全链路修复（L-187）：`internal/wol` 升级为 3 轮×30ms 间隔发包，覆盖 UDP `:9`/`:7` 定向广播、接口绑定（Linux `SO_BINDTODEVICE` / macOS `IP_BOUND_IF`）`255.255.255.255:9/7` 与 L2 广播+单播（`0x0842`），过滤 WAN/软路由代理网卡并通过 Windows `GetAdaptersAddresses` 区分物理有线与 Wi-Fi Direct/蓝牙/虚拟 TAP 网卡；`internal/agentapp` 为 `--wol-relay` 增加 24h 刷新令牌保活、永久 401/SIGTERM 落盘与 LuCI 红色过期横幅，并为被控端增加有线网卡自愈与重连增量刷新；`internal/server/wol.go` 延长中继等待至 4.5s、经 `X-DeskPeer-Local-Device-ID` 排除本机自回显、优先路由专用 `wol_relay` 网关并返回 `relay_role`/`offline_gateways`/`target_mac_wired`；桌面端（12T/N4/极简）与移动端（Android/iOS）全端新增唤醒网关选择、无线 MAC 警示与真实失败/离线状态提示。
- macOS 单包适配：`mygo.json` 移除 `helperEntitlements`，将 `NSAppSleepDisabled=true` 与 `packaging/macos/deskpeer.entitlements.plist`（`com.apple.security.device.audio-input`）直接挂在 `DeskPeer.app`；`cmd/deskpeer-buildprep` 将 macOS FFmpeg 直接写入 `resources/darwin-<arch>/ffmpeg/`（最终落位 `DeskPeer.app/Contents/Resources/ffmpeg/`）；`internal/agentapp/activation_darwin.go` 在活跃 Aqua 会话下设置 `NSApplicationActivationPolicyAccessory` 避免重复 Dock 图标；`cmd/deskpeer/mac_permissions.go` 为 `doctor` 自动补齐 `--agent` 前缀，`internal/permission/permission_darwin.go` 的权限修复同时清理历史 `top.syngnat.deskpeer.agent` TCC 条目。
- 跨平台进程识别与自启迁移：`internal/autostart` 扩展 `IsEmbeddedAgentExecutable`（含 `DeskPeer Dev`）、`MatchesAgentProcessArgv`、`MatchesAgentProcessCommandLine` 及 LaunchAgent/systemd 配置解析；Unix 锁抢占（`internal/agentapp/instance_lock_takeover_unix.go`）与孤儿清理（`cmd/deskpeer/managed_agent_other.go`）强制校验 `--agent` 避免误杀 GUI 进程；`cmd/deskpeer/account_sync.go` 启动时跨 Windows Run、macOS LaunchAgent 与 Linux 桌面 systemd user unit 自动迁移旧配置（Linux 保留独立存在的无界面 `/usr/local/bin/deskpeer-agent`）；`internal/updatecache/selfupdate_swap.go` 放行桌面升级清理退役 `deskpeer-agent`（独立无界面代理仍受 `runningExe` 保护）。
- 发布与文档对齐：`.github/workflows/release.yml` 补充 macOS `.app`/`.dmg`/`.tar.gz` 与 Linux `.deb`/`.tar.gz` 的单二进制及 `--agent status --json` 冒烟门禁；同步更新 `README.md`、`README.zh-CN.md`、`docs/{architecture,platforms,release,agent,agent.en,subsystems/README}.md`、`Makefile`、`deploy/agent/verify-service.ps1` 与 `LESSONS.md`。

### English

- **Added**: Remote Agent chat now shows live permission options and AI multiple-choice question cards across desktop and mobile, so you can approve or answer inline without switching to the raw terminal.
- **Improved**: macOS and Linux desktop packages now match Windows by embedding the background host agent into the main app binary, cutting bundle size (~18 MB smaller on macOS) with no nested helper app.
- **Improved**: macOS Screen Recording, Accessibility, and Microphone permissions now live under the single DeskPeer app with no duplicate Dock icon while running in the background.
- **Improved**: Windows, macOS, and Linux desktop clients automatically migrate legacy autostart entries on upgrade and prune retired desktop agent binaries, while standalone headless Linux and OpenWrt tarballs remain unaffected.
- **Fixed**: fixed Windows Remote Shell (PowerShell 7 / Windows PowerShell / CMD) exiting immediately with code 0 when hosted by a user-mode managed agent.
- **Fixed**: fixed occasional black-screen reconnect loops on Windows lock screens or when the cursor rests near display edges.
- **Fixed**: hardened Windows System Service protection so user-mode sign-in or dev builds cannot preempt or stop a running installed service and break lock-screen auto-unlock or PIN desktop capture.
- **Fixed**: fixed unreliable Wake-on-LAN and false-positive wake confirmations when a gateway is offline or a Wi-Fi adapter is selected, and added a Wake Gateway selector across desktop and mobile.

#### Technical Details

- Interactive Agent CLI permissions & questions in Chat Stream (L-186): extended `internal/protocol` with `AgentApprovalOption` (`option_id`, `allow_always`), `AgentQuestionRequest` (`question_request` / `question_resolved` / `question_answer`), and `awaiting_input` task status; added Unix/Windows bidirectional stdin pipes, `QuestionBroker`, and interactive drivers in `internal/agentcli` (`agy acp --stdio` with `elicitation` capability + automatic `-32002` fallback, `claude --input-format stream-json --permission-prompt-tool stdio`, `codex app-server --stdio`); wired host task orchestration and guest isolation in `internal/agentapp`; added multi-option approval and single/multi-select + custom-input question cards across Desktop (12T / N4 / Minimal), Android, and iOS.
- Unified desktop single-binary host agent (L-173): retired nested `DeskPeerAgent.app` on macOS and bundled `deskpeer-agent` in Linux desktop packages so Windows, macOS, and Linux desktop clients all run `<DeskPeer> --agent`; headless Linux server and OpenWrt tarballs continue building via the 6-line `cmd/deskpeer-agent` wrapper without GUI dependencies.
- Windows ConPTY immediate exit-0 fix (L-183): `internal/terminal/pty_windows.go` now sets `windows.STARTF_USESTDHANDLES` with zeroed `StdInput/StdOutput/StdError` via `buildConPTYStartupInfo` so `NtCreateUserProcess` does not duplicate a user-mode managed agent's redirected `NUL`/`io.Discard`/log handles into ConPTY shells.
- Windows D3D11 `VideoProcessorBlt 0x80070057` fix (L-184): added `clipD3D11CursorRects` in `internal/media/mf_policy.go` to clip cursor source/destination rectangles strictly inside texture bounds with NV12 even alignment, wired stream-1 `SourceRect`/`DestRect` in `capture_d3d11_windows.go`, and added a 1-stream desktop fallback if 2-stream cursor compositing fails.
- Windows `DeskPeerService` lock & lifecycle protection (L-185): guarded `replaceLockModeForce` in `internal/agentapp/instance_lock.go` against non-system preemption of a live signed-in `LocalSystem` service holder, prevented mismatched `mygo dev` builds from stopping the installed production `DeskPeerService` on close in `cmd/deskpeer/close_behavior.go`, scheduled fast service reconciliation on non-dev mismatch in `cmd/deskpeer/managed_agent.go`, and added service stop and child exit-code logging in `cmd/deskpeer-service`.
- End-to-end Wake-on-LAN & WoL Gateway overhaul (L-187): upgraded `internal/wol` to 3×30ms spaced bursts across UDP `:9`/`:7` directed broadcasts, interface-bound (`SO_BINDTODEVICE`/`IP_BOUND_IF`) `255.255.255.255:9/7`, and L2 broadcast+unicast (`0x0842`), filtering WAN/soft-router proxy interfaces and using Windows `GetAdaptersAddresses` to distinguish physical Ethernet from Wi-Fi Direct/Bluetooth/virtual TAP adapters; added 24h refresh-token rotation keepalive, `auth_expired` state persistence + LuCI banner, and wired-MAC auto-healing/reconnect refresh in `internal/agentapp` and `deploy/linux-agent`; raised server relay timeout to 4.5s, excluded same-machine self-echo via `X-DeskPeer-Local-Device-ID`, prioritized dedicated `wol_relay` gateways, and surfaced `relay_role`/`offline_gateways`/`target_mac_wired`; added Wake Gateway pickers, wireless MAC warnings, and honest failure/offline toasts across Desktop (12T/N4/Minimal), Android, and iOS.
- macOS single-bundle integration: replaced `helperEntitlements` in `mygo.json` with app-level `packaging/macos/deskpeer.entitlements.plist` (`com.apple.security.device.audio-input`) and `NSAppSleepDisabled=true`; `cmd/deskpeer-buildprep` places macOS FFmpeg directly in `resources/darwin-<arch>/ffmpeg/` (`DeskPeer.app/Contents/Resources/ffmpeg/`); `internal/agentapp/activation_darwin.go` applies `NSApplicationActivationPolicyAccessory` in active Aqua sessions to avoid duplicate Dock icons; `cmd/deskpeer/mac_permissions.go` prepends `--agent` for `doctor` and `internal/permission/permission_darwin.go` also resets legacy `top.syngnat.deskpeer.agent` TCC records.
- Cross-platform process verification & autostart migration: added `MatchesAgentProcessArgv`, `MatchesAgentProcessCommandLine`, and LaunchAgent/systemd parsers in `internal/autostart`; Unix lock takeover and orphan cleanup require `--agent` when the image is the unified desktop binary so GUI windows are never killed; `cmd/deskpeer/account_sync.go` migrates legacy Windows Run, macOS LaunchAgent, and Linux desktop systemd user units on boot while preserving independent headless `/usr/local/bin/deskpeer-agent` installs; `internal/updatecache/selfupdate_swap.go` allows desktop upgrades to prune retired `deskpeer-agent` while protecting self-updating headless binaries via `runningExe`.
- Release CI & docs alignment: hardened `.github/workflows/release.yml` to verify macOS `.app`/`.dmg`/`.tar.gz` and Linux `.deb`/`.tar.gz` contain no legacy desktop agent binary and pass `--agent status --json` smoke checks; aligned `README.md`, `README.zh-CN.md`, `docs/`, `Makefile`, `deploy/agent/verify-service.ps1`, and `LESSONS.md`.

## 0.1.37

### 中文

- **新增**：被控端有多台显示器时，会话标签栏会直接为每台显示器显示独立标签，点击即可切换画面，不必再打开“显示”菜单；多会话时标签会带设备名区分。
- **优化**：优化 macOS 锁屏时的画面采集节奏，减少重复帧和卡顿，Windows 控制 Mac 锁屏界面更流畅。
- **修复**：修复会话顶栏按钮的悬浮提示被视频画面遮挡的问题，提示消失后视频直出会自动恢复。
- **修复**：修复 12T / 极简会话标签选中时出现双层描边的问题，并统一为更柔和的选中强调样式。
- **优化**：精简「设置」中的分类，移除“视频与通道”入口；编码、码率、文字锐利等画质选项仍可在远控会话的「显示」菜单中调整。
- **优化**：精简系统托盘右键菜单为“打开 DeskPeer”和“完全退出”，避免重复且冗长的退出选项。
- **修复**：移动端直接点击远端输入框时，不再自动弹出键盘模式及其按键横条，只有主动点击键盘按钮或使用三指手势才会进入键盘模式。
- **修复**：远程 Agent 模式现在可自动识别仅安装了 Codex 桌面客户端的主机并显示其 Codex 会话，无需再单独安装命令行版。

#### 技术细节

- 多显示器会话标签（L-178）：新增 `cmd/deskpeer/session_monitor_tabs.go`，将同一桌面会话按显示器展开为独立标签并通过 `:display:` ID 映射回所属会话，保持单路 RTP 与单 WebRTC 会话；`ControlMonitors` 与切换显示器刷新 `tabsVersion`，12T / N4 / 极简及全屏胶囊均支持直接点击切屏；移除 12T/N4 显示弹窗中的屏幕选择列表及 `uibridge.SessionState.Monitors` / `SelectMonitor`；`SessionCount` 按真实会话计数，N4 舞台 Key 改为 `ActiveSessionID`。
- macOS 锁屏采集修复（L-177）：新增 `lockedCapturePacer` 按计划槽位推进 `LockedDisplayStream.runCaptureLoop`，慢帧超预算时零额外休眠续采且不积累突发信用；`lockedDarwinNativeCaptureSource.IsPollingCapture()` 返回 `true`，`nativeEncoderBelowTargetFPS` 豁免 polling 源的低帧率告警，避免 60fps 合成重复帧掩盖 30fps 新鲜帧。
- 会话顶栏 Tooltip 遮挡修复（L-174）：新增零业务依赖 `kit.TooltipWithVisibility`，在 `ui.TooltipBase` 渲染回调中标记 `chromeTooltipVisible`；12T / N4 顶栏按钮统一接入，`sessionView` / `renderN4SessionView` 绘制前后同步 `occludedUIPart`、同步位图并隐藏/恢复原生 presenter；测试补充 presenter 恢复断言。
- 12T 会话标签选中态修复（L-175 / L-176）：激活滑块改为 `hasBorder=false`，杜绝外层 1px + 滑块 1px 叠成 2px 双描边；选中填充 / 描边 / 文字改用 `AccentSoft` / `AccentSoftBorder` / `AccentOnSurface`（高对比度使用 `ControlBorder`）。
- 精简设置与托盘：移除 `settingsCatMedia`、`settingsMediaPanel`、`renderMediaPanel` 及 `SettingsState` / `SettingsActions` 中对应桥接字段；托盘菜单统一为 `Quit DeskPeer`（中文“完全退出”）并移除“仅退出界面（保持后台被控）”路径。
- 测试与门禁：把 `selectMonitor` 移入独立文件使 `cmd/deskpeer/session_controller.go` 回落到 3280 行上限以下；修正 Windows 服务会话测试的 mock 凭证隔离，避免兄弟会话恢复掩盖桌面刷新失败断言。
- Codex 客户端识别（L-180）：`internal/agentcli/discovery_paths.go` 在 Windows 通过 HKCU AppModel `Packages` 的 `PackageRootFolder` 读取 Codex MSIX 包根目录，并在 `ProgramFiles\WindowsApps` 可枚举时回退扫描 `OpenAI.Codex_*`，映射客户端内置 `app\resources\codex.exe`（按包版本降序），同时补充 `%LOCALAPPDATA%\Programs\Codex\resources`、`%LOCALAPPDATA%\Codex\resources` 与 macOS `~/Applications/Codex.app/Contents/Resources`；仅安装 Codex 桌面客户端时 `Detect` 仍将 `codex` 标为可用，远程 Agent 模式因此能展示 `state_<N>.sqlite` 中 `origin=client` 的客户端会话。
- 移动端键盘模式（L-179）：移除 Android 旧版 `SessionScreen` 监听 `remoteCursorShape` 自动置位 `showInlineKeyboard`、Android `RemoteGestureLayer` 单击远端文本光标自动调用 `onOpenKeyboard`、以及 iOS 旧版 `SessionView` 监听 `remoteCursorShape == "text"` 自动置位 `keyboardOpen` 的逻辑；仅保留显式键盘按钮与三指上滑键盘手势，并新增 `internal/repoguard/mobile_keyboard_mode_test.go` 守卫四端视图。
- CI 测试稳定性（L-108 / L-181）：`TestVideoRawAndY4MPipePreserveFrameZero` 在 FFmpeg 启动后等待 500ms 再写入 Y4M 帧并把帧间隔放宽至 100ms，避免 `-use_wallclock_as_timestamps 1` + `-fps_mode vfr` 因慢启动缓冲合并时间戳丢帧，失败信息附带 stderr；`TestLockedDisplayStreamCaptureLoopKeepsTargetCadenceWithSlowCapture` 改为注入 `lockedCaptureScheduler` 虚拟时钟；`TestRunNativeEncodeLoopSharedD3D11SuppressedNilStormDoesNotSpin` 放宽慢 runner 进度窗口并保留 anti-spin 比值断言；`natPunchIntegrationBudget` 提升至 60s 并在失败时输出超时诊断。

### English

- **New**: when the remote host has multiple displays, each display now gets its own session tab for one-click switching instead of using the Display menu; multi-session windows add the device name.
- **Improved**: improved macOS lock-screen capture pacing to reduce duplicate frames and stutter when controlling a locked Mac from Windows.
- **Fixed**: fixed session top-bar tooltips being hidden behind the video surface, with native direct display restored after the tooltip disappears.
- **Fixed**: fixed the double selection outline on active session tabs in 12T and Minimal and unified the highlight with a softer accent style.
- **Improved**: removed the “Video & Channels” category from Settings; codec, bitrate, and Sharp Text options remain available in the session Display menu.
- **Improved**: simplified the tray menu to “Open DeskPeer” and “Quit DeskPeer” (Chinese: “打开 DeskPeer” and “完全退出”).
- **Fixed**: tapping a remote input field on mobile no longer opens keyboard mode or its accessory key strip automatically; use the keyboard button or three-finger gesture explicitly when typing.
- **Fixed**: Remote Agent mode now detects hosts with only the Codex desktop app installed and shows their Codex sessions without requiring a separate command-line install.

#### Technical Details

- Multi-display session tabs (L-178): added `cmd/deskpeer/session_monitor_tabs.go` to project one desktop session into per-display tabs with `:display:` IDs mapped back to the owning session while keeping a single RTP stream and WebRTC connection; `ControlMonitors` and display switches bump `tabsVersion`; 12T, N4, Minimal, and fullscreen capsules all support direct tab switching; removed the screen picker from 12T/N4 Display popovers and removed `uibridge.SessionState.Monitors` / `SelectMonitor`; `SessionCount` now counts real sessions, and the N4 stage key uses `ActiveSessionID`.
- macOS lock-screen capture fix (L-177): added `lockedCapturePacer` so `LockedDisplayStream.runCaptureLoop` advances on planned slots, continues immediately after slow captures without accumulating burst credit, and marks `lockedDarwinNativeCaptureSource.IsPollingCapture() == true`; `nativeEncoderBelowTargetFPS` exempts polling sources from below-target warnings so synthetic 60fps repeats no longer mask 30fps fresh frames.
- Session top-bar tooltip occlusion fix (L-174): added zero-business-import `kit.TooltipWithVisibility` to mark `chromeTooltipVisible` from the `ui.TooltipBase` render callback; all 12T/N4 session top-bar buttons use it, and `sessionView` / `renderN4SessionView` refresh `occludedUIPart`, sync bitmaps, and hide/restore the native presenter around rendering; tests now assert presenter restoration after tooltip dismissal.
- 12T active-tab styling fix (L-175 / L-176): active matched thumb now uses `hasBorder=false` so outer 1px and thumb 1px borders no longer stack into a 2px double outline; selected fill/border/text use `AccentSoft` / `AccentSoftBorder` / `AccentOnSurface` (or `ControlBorder` in high contrast).
- Settings and tray simplification: removed `settingsCatMedia`, `settingsMediaPanel`, `renderMediaPanel`, and corresponding `SettingsState` / `SettingsActions` bridge fields; simplified the tray menu to `Quit DeskPeer` (Chinese “完全退出”) and removed the UI-only quit path.
- Test and guard hygiene: moved `selectMonitor` into its own file so `cmd/deskpeer/session_controller.go` stays under the 3280-line guard; isolated mock service credentials in the Windows service-session test so sibling-session recovery cannot mask the desktop refresh failure assertion.
- Codex desktop-client detection (L-180): Windows discovery now resolves the bundled `codex.exe` from MSIX package roots via the per-user AppModel repository (`PackageRootFolder`) and falls back to enumerating `WindowsApps\OpenAI.Codex_*` when accessible, alongside `%LOCALAPPDATA%\Programs\Codex\resources`, `%LOCALAPPDATA%\Codex\resources`, and macOS `~/Applications/Codex.app/Contents/Resources`; a client-only install now marks Codex available so `state_<N>.sqlite` client sessions (`origin=client`) appear in Remote Agent mode.
- Mobile keyboard mode (L-179): removed auto-entry from remote text-cursor state in Android legacy `SessionScreen`, Android `RemoteGestureLayer` tap handling, and iOS legacy `SessionView`; keyboard mode and its PC-key strip now open only via the explicit keyboard button or three-finger gesture, guarded by `internal/repoguard/mobile_keyboard_mode_test.go`.
- CI test stability (L-108 / L-181): `TestVideoRawAndY4MPipePreserveFrameZero` now waits 500ms for FFmpeg startup and spaces Y4M frames 100ms apart to avoid wallclock/VFR coalescing drops, and includes stderr on failure; the locked-capture cadence test uses an injected virtual clock, the suppressed-nil-storm test allows a generous slow-runner progress floor while keeping its anti-spin ratio check, and `natPunchIntegrationBudget` is raised to 60s with timeout diagnostics.

## 0.1.36

### 中文

- **优化**：Windows 端将独立后台代理合并入主程序，安装目录不再包含单独的后台代理可执行文件，大幅降低火绒等杀毒软件误报并减小安装包体积，旧版在线升级与系统服务自动无感迁移。
- **修复**：修复 Windows 在线更新时因安全软件拦截暂存文件或目录占用导致主程序消失、快捷方式失效的问题，升级前自动校验文件完整性，异常时自动保留或还原旧版本，绝不误删现有安装。
- **修复**：修复 Windows 回退至兼容采集模式时拖拽窗口卡顿如幻灯片且帧率虚高的问题，显著提升操作跟手度并在会话诊断中明确提示当前采集模式与恢复建议。
- **新增**：客户端「安全与托管」设置与远程会话工具栏现支持自由切换断开自动锁屏的生效方式（全局生效或每次单独选择），三套桌面主题均同步支持并实时联动。

#### 技术细节

- Windows 单主程序多模式合并与反误报优化（L-173）：将 `cmd/deskpeer-agent` 核心实现抽取至 `internal/agentapp`（保留 `cmd/deskpeer-agent` 薄入口以维持 macOS `DeskPeerAgent.app` 与 Linux 独立代理兼容，并将 `dpi_windows.go` 改为在 `agentapp.Run` 内按需启用），`cmd/deskpeer` 在入口抢先分发 `--agent` 与 `lock-screen` 子模式；Windows 打包不再生成 `deskpeer-agent.exe`（`cmd/deskpeer-buildprep` 同步清理残留并为 `deskpeer-service.exe` 保留符号表以降低剥离符号启发式误报）；`internal/autostart`、`internal/screenlock`、`cmd/deskpeer/managed_agent`、`cmd/deskpeer-service` 与 NSIS 安装脚本全面切换至 `DeskPeer.exe --agent`，并对 `v0.1.35` 在线升级后仍指向旧 `deskpeer-agent.exe` 的 SCM 系统服务与开机自启注册表项实现自动无感迁移。

- Windows 目录内在线自更新 6 层防“自卸载”加固（L-172）：`internal/updatecache/{selfupdate,selfupdate_swap}.go` 新增解压后全量体积 + SHA-256 校验（`verifyExtractedFiles`）、大小写无关且硬保护核心可执行文件的修剪逻辑（`isProtectedInstallEntry`）、目录/资源先行且主程序 `DeskPeer.exe` 最后换位的有序替换（`orderSwapEntries`）、遇 Windows 句柄锁降级递归逐文件覆盖（`swapDirectoryInPlace`）、非破坏性回滚与换位后核心二进制 SHA-256 复验（`verifyPlacedCoreExecutables`），并在 Windows 上保留核心旧版备份至下次启动校验通过后再清理；`CleanStagingLeftovers`、`prepareStagingDir`、桌面端 `restartForUpdate`/`remote_update_host` 与 `deskpeer-agent` 远程更新退出前均接入 `VerifyOrRecoverExecutable` 自动校验与灾难还原。
- Windows GDI 兼容采集节拍与重复帧队头阻塞修复（L-171）：`gdiCapturePacer.markCapturedAt` 改为锚定采集开始时刻推进下帧截止时间，超预算时零休眠续采；`runNativeEncodeLoopPipelined` 对轮询采集源（`IsPollingCapture() == true`）跳过高刷降频与 60 fps 合成重复帧（仅在空闲超过 `250ms` 保活兜底），`pumpPollingWarmStreamFrames` 去除 `gdi-nv12`/`gdi-yuv420p` 预读空睡并以原始管道丢帧门槛避免把 GDI 采集上限误判为 CPU 编码不足；会话诊断新增 GDI 兼容采集 `Capture Hint`。
- 断开自动锁屏“全局生效 / 每次单独选”双向切换与 `L-028` 布局稳定修复：`LocalUIPrefs` 新增 `AutoLockScope`（默认 `global`，兼容存量用户行为），在设置页（`12T`、`N4`、`极简`）与远程会话操作弹窗双向联动同步 `AccountPreferences`、`host-policy.json` 及活跃桌面会话，`Control.OnOpen` 改为仅在显式开启时下发 `ControlLockOnDisconnect(true)`（不误覆盖宿主机本地策略），重连保留单次开关态并处理仅观看权限切换；同步修复 N4 `RoleListRow` 选中态 1px→2px 描边跳动（`theme_n4.go`）。

### English

- **Improved**: consolidated the Windows background host agent into the main DeskPeer app binary, shrinking installer size and reducing antivirus false positives while migrating existing services and autostart seamlessly.
- **Fixed**: prevented Windows in-place updates from removing the app or breaking shortcuts when antivirus quarantines staged files or holds directory locks; updates now verify files and auto-restore the previous build on error.
- **Fixed**: eliminated slide-show window dragging and inflated FPS readouts when Windows hosts fall back to compatibility capture mode, and added clear capture mode hints to Session Diagnostics.
- **Added**: added a Global vs. Per-session toggle for auto-lock on disconnect in Desktop Settings and the remote session toolbar across all three desktop themes, with live two-way sync.

#### Technical Details

- Windows unified single-binary multi-mode agent (L-173): extracted `cmd/deskpeer-agent` into `internal/agentapp` (keeping `cmd/deskpeer-agent` as a thin wrapper for macOS `DeskPeerAgent.app` and Linux standalone agent builds, and moving Windows DPI awareness init into `agentapp.Run`), dispatched `DeskPeer.exe --agent` and `lock-screen` before GUI initialization in `cmd/deskpeer/main.go`, stopped shipping standalone `deskpeer-agent.exe` on Windows (and retained Go symbols on `deskpeer-service.exe`), updated `internal/autostart`, `internal/screenlock`, `cmd/deskpeer/managed_agent`, `cmd/deskpeer-service`, NSIS installer, and release CI checks, and added automatic SCM & Run-key migration for existing `v0.1.35` online upgrades.

- Windows self-updater 6-layer anti-uninstall hardening (L-172): added pre-swap size + SHA-256 verification (`verifyExtractedFiles`), case-insensitive core executable protection (`isProtectedInstallEntry`), primary-executable-last swap ordering (`orderSwapEntries`), recursive per-file merge fallback for locked directories (`swapDirectoryInPlace`), non-destructive rollback with post-swap SHA-256 re-verification (`verifyPlacedCoreExecutables`), Windows backup retention until next healthy boot, and pre-restart `VerifyOrRecoverExecutable` recovery across `cmd/deskpeer` and `cmd/deskpeer-agent`.
- Windows GDI polling cadence & repeat-frame head-of-line blocking fix (L-171): anchored `gdiCapturePacer.markCapturedAt` to capture start time with zero idle penalty on slow 2K/4K `BitBlt`, disabled 60 fps synthetic repeat flooding on `IsPollingCapture()` sources in `runNativeEncodeLoopPipelined` (keeping 250ms idle keepalive), removed `rawFramePacer` pre-read sleep via `pumpPollingWarmStreamFrames`, gated GDI raw-pipe throughput step-down on actual pipe drops, and added GDI `Capture Hint` to diagnostics.
- Global vs. per-session auto-lock on disconnect & N4 `L-028` border-width fix: added `LocalUIPrefs.AutoLockScope` (`global` default / `session`) with two-way controls in Desktop Settings and Session Actions across `12T`, `N4`, and `Minimal`, preserved host `host-policy.json` on `Control.OnOpen` when controller starts OFF, preserved per-session lock across tab reconnects, guarded view-only (`!Keyboard`) transitions, and kept N4 `RoleListRow` selected borders fixed at 1px (`theme_n4.go`).

## 0.1.35

### 中文

- **优化**：大幅提升 2K 与 4K 分辨率下软件 AV1 编码在页面滚动、代码浏览和弹窗拖动时的帧率稳定性与文字清晰度，显著降低编码 CPU 占用并减少码率突发导致的卡顿。
- **优化**：优化 Windows 与 macOS 被控端的视频采集直通管道，减少编码前的多余格式转换开销，进一步降低软编高帧率场景下的画面抖动与掉帧。

#### 技术细节

- 2K/4K 软编 `libsvtav1` 滚动运动估计断崖修复与 `8×2` 竖长 Tile 优化（L-170）：基于随包 SVT-AV1 v4.3.0 实测，修正 `resolveSVTAV1AutoSpeedForHost` 在 `> 1080p60` 且 `cpus ≥ 6` 主机上直接落入 `Fast`（`preset 12/13`，纵向滚动丢失 ME 导致多耗 16%–41% CPU、CBR 超标 34%–70% 与 `-6.3..-7.4 dB` 模糊）的问题，改为以 `Balanced`（`preset 11`）起步并在持续非滚动过载时自动降至 `Fast`（`≥ 2K` 统一 `preset 13`）；将 `≥ 2K` Motion/Gaming 模式 Tile 拓扑从 `tile-columns=2:tile-rows=2`（4×4）调整为 `tile-columns=3:tile-rows=1`（8×2 竖长 16 Tile，横向边界 3→1，2K60 急滚吞吐 `+17%`、`p95 -20%`、Y-PSNR `+0.23 dB`，通过 VideoToolbox 与 `libdav1d` 2K/4K 校验）。
- Windows / macOS 直出平面 `yuv420p` 管道与零 `-vf` 直通（L-170）：Windows 新增 `copyYUV420PFromStaging` / `ReadYUV420PFrame`（`dxgi-yuv420p`）与并行 `bgraToYUV420PScaled`（`gdi-yuv420p`），macOS ScreenCaptureKit 新增 `StartDisplayStreamPlanarYUV420`，在读回阶段原地解交错 UV 并通过 `videoRawStdinNeedsFilter` 在同尺寸同格式同矩阵下省略 FFmpeg `-vf`（每帧节省约 `2.0 ms/f` 编码进程 CPU）；保留 `av1_mf`/`av1_qsv`/`av1_amf`、`chroma444` 与 BT.601 `libvpx` 原路径。

### English

- **Improved**: significantly improved software AV1 frame pacing, scroll smoothness, and text sharpness at 2K and 4K resolutions while lowering encoder CPU load and preventing bitrate spikes during scrolling and popup drags.
- **Improved**: streamlined Windows and macOS capture-to-encoder pipes to avoid redundant pre-encode pixel conversion, further reducing frame drops and judder at high frame rates.

#### Technical Details

- 2K/4K software `libsvtav1` scroll ME cliff fix & `8x2` tall tile grid (L-170): empirical benchmarks on bundled SVT-AV1 v4.3.0 showed RTC `preset >= 12` loses vertical-scroll motion estimation (+16%–41% CPU, +34%–70% CBR overrun, `-6.3..-7.4 dB` Y-PSNR vs `preset 11`); updated `resolveSVTAV1AutoSpeedForHost` to start capable hosts (`cpus >= 6`) at `Balanced` (`preset 11`) for `> 1080p60` with runtime step-down to `Fast` (`preset 13` at `>= 2K`), and switched `>= 2K` Motion/Gaming tiles from `tile-columns=2:tile-rows=2` to `tile-columns=3:tile-rows=1` (16 tall tiles, reducing horizontal tile seams from 3 to 1; verified on macOS VideoToolbox and `libdav1d` at 2K/4K).
- Direct planar `yuv420p` raw pipes & `-vf` elision (L-170): added `copyYUV420PFromStaging` / `ReadYUV420PFrame` (`dxgi-yuv420p`), parallel `bgraToYUV420PScaled` (`gdi-yuv420p`), macOS ScreenCaptureKit `StartDisplayStreamPlanarYUV420`, and `videoRawStdinNeedsFilter` so planar BT.709 4:2:0 encoders (`libsvtav1`, `libvpx-vp9`, `av1_nvenc`) bypass FFmpeg's single-threaded NV12-to-YUV420P `swscale` pass (~2.0 ms/frame CPU saved) while preserving hardware NV12, 4:4:4, and BT.601 VP8 paths.

## 0.1.34

### 中文

- **修复**：修复 iOS 端点击右上角头像、「输入远控码」卡片及底部「远控码」「设置」入口时的主线程栈溢出闪退，并加固全端页面在 iOS 16 设备上的稳定性。
- **修复**：修复远程控制中点击「展开所有窗口」时出现卡顿、控制通道短暂停滞或 Windows 组合键粘滞的问题，响应更跟手稳定。
- **新增**：移动端工具栏上滑/下滑按钮、N4 单手分屏舱滚轮按钮与虚拟鼠标滚轮条现支持长按持续上滑与持续下滑，轻点单步滚动与工具栏横滑体验保持不变。

#### 技术细节

- iOS `@Environment` 大值类型主题栈溢出根治与全仓 iOS 16 兼容加固（L-169）：针对 `v0.1.33` IPA ARM64 反汇编暴露的 1,045 处 `≥ 4 KB`（最高 65 KB）`___chkstk_darwin` 栈帧问题，将注入 `@Environment` 或被共享组件持有的 `DeskPeerThemeStyle`（原 ~6 KB 结构体）、`DeskPeerSurfaceStyle`、`DeskPeerSliderStyle`、`DeskPeerPalette` 与 `N4Palette` 全部重构为不可变 `final class: Sendable`（8 字节引用）并按预设缓存 12 组静态单例；同步将全仓 `ios/DeskPeerApp/` 剩余 10 处超 10 子项容器（含 `HomeView` 17 项、`GuestCodeView` 16 项、`N4GuestCodeView` 16 项等）拆分为 `≤ 8` 子项 `Group`，并将 `N4AgentImagePreview.swift` 中引入 iOS 17+ 弱外部符号的 `.topBarTrailing` 替换为 iOS 16 原生 `.navigationBarTrailing`；新增 3 项 `repoguard` 自动化守卫（`TestIOSEnvironmentThemeTypesAreReferenceTypes`、`TestIOSAllViewsAvoidOversizedViewBuilders`、`TestIOSAppUsesIOS16CompatibleToolbarPlacement`）。

- 系统动作异步派发、iOS 锁序治理与 Windows 原子组合键（L-168）：iOS `WebRTCSessionEngine` 移除 `withStateLock` 内的 `RTCDataChannel.readyState` 同步读取并将 `sendControl`/`triggerSystemAction` 改为串行 `dataChannelSendQueue` 异步投递（新增 `TestIOSWebRTCEngineDoesNotReadReadyStateInsideStateLock` 守卫），双端补充 350ms 同动作防连击冷却；被控端 `cmd/deskpeer-agent/system_action.go` 改为经 `inputQueue.pushSystemAction` 异步串行执行并对待执行重复动作去重，避免阻塞 Pion `control` 通道 `ping`/`pong`；Windows `internal/input/system_action_windows.go` 改为单次 `runOnInputDesktop` 内批量原子 `SendInput`（含 `MapVirtualKeyW` 硬件扫描码），通用 `injectSystemActionSequence` 遇错按逆序补发已按下键的 `up`。
- 移动端长按连续滚动（L-168）：新增跨端统一 `ScrollHoldPolicy`（轻点 `±120`，长按后每 `75ms` 连发并按 `120 → 180 → 240` 三段加速），Android `SessionScreen.kt` `HudHoldScrollTool` 与 `VirtualMouseOverlay.kt` 经 `awaitEachGesture` 在触发长按前让渡父级 `horizontalScroll`，iOS `SessionView.swift` `HoldRepeatScrollTile`、`VirtualMouseButtonPadLayer` 与 `N4StageComponents.swift` `N4HoldScrollDeckButton` 通过 `ButtonStyle` / 单参数 `.onChange` 在抬指/滑出/禁用/`onDisappear` 强制停止连发，并拆分 `SessionToolRail` 为 `≤ 8` 子项 `Group`（L-166）。

### English

- **Fixed**: fixed iOS main-thread stack-overflow crashes when tapping the header avatar, the Enter Remote Code card, or the Remote Code and Settings bottom tabs, and hardened all screens for iOS 16 stability.
- **Fixed**: fixed stutter, brief control-channel stalls, and stuck modifier keys when tapping Show All Windows during remote sessions.
- **Added**: added press-and-hold continuous scrolling on mobile scroll up/down buttons, the iOS N4 split deck scroll buttons, and the virtual mouse scroll strip while keeping single-tap scrolling and horizontal rail panning smooth.

#### Technical Details

- iOS `@Environment` theme stack-overflow fix & app-wide iOS 16 hardening (L-169): converted `DeskPeerThemeStyle` (previously an inline ~6 KB value-type struct that produced 1,045 `>= 4 KB` stack frames up to 65 KB in the shipped `v0.1.33` ARM64 binary), `DeskPeerSurfaceStyle`, `DeskPeerSliderStyle`, `DeskPeerPalette`, and `N4Palette` into immutable `final class: Sendable` 8-byte references backed by cached static singletons; split all 10 remaining `> 10`-child SwiftUI `@ViewBuilder` containers across `ios/DeskPeerApp/` (including `HomeView`, `GuestCodeView`, and `N4GuestCodeView`) into `<= 8`-child `Group`s; replaced iOS 17+ `.topBarTrailing` with `.navigationBarTrailing` in `N4AgentImagePreview.swift`; added `TestIOSEnvironmentThemeTypesAreReferenceTypes`, `TestIOSAllViewsAvoidOversizedViewBuilders`, and `TestIOSAppUsesIOS16CompatibleToolbarPlacement` in `internal/repoguard/ios_availability_test.go`.

- Async system-action dispatch, iOS lock-order fix & atomic Windows chord injection (L-168): removed `RTCDataChannel.readyState` reads inside `withStateLock` in iOS `WebRTCSessionEngine` and dispatched `sendControl`/`triggerSystemAction` on a dedicated serial `dataChannelSendQueue` (guarded by `TestIOSWebRTCEngineDoesNotReadReadyStateInsideStateLock`), adding a 350ms per-action cooldown on iOS and Android; routed host `handleSystemAction` asynchronously through `inputQueue.pushSystemAction` with duplicate-pending coalescing so Pion control `ping`/`pong` never blocks; updated Windows `PerformSystemAction` to submit the full key chord with `MapVirtualKeyW` scan codes in a single atomic `SendInput` call and ensured `injectSystemActionSequence` unwinds pressed keys on error.
- Mobile press-and-hold continuous scroll (L-168): added cross-platform `ScrollHoldPolicy` (`±120` tap, `75ms` repeat interval with `120 -> 180 -> 240` ramp) across Android `SessionScreen.kt` / `VirtualMouseOverlay.kt` (yielding cleanly to parent `horizontalScroll` before hold activates) and iOS `SessionView.swift` / `N4StageComponents.swift` (using iOS 16 single-parameter `.onChange` and `ButtonStyle` with cancellation on release/drag/disable/disappear, plus splitting `SessionToolRail` into `<= 8`-child `Group`s per L-166).

## 0.1.33

### 中文

- **修复**：修复 Windows 被控端在系统屏幕复制超时时强行隐藏 HEVC / H.264 硬编并跌落至 30 FPS 的问题，自动切换高速兼容采集以继续保持显卡硬编与 60 FPS 流畅体验。
- **修复**：修复 Windows 开启隐私黑屏时阻断合盖虚拟显示器自动挂载、静态亮屏唤醒超时，以及切换编码后诊断面板入站码率卡死 0.00 Mbps 的问题。

#### 技术细节

- Windows 原生硬编快速 GDI 采集兜底与 `gdi-nv12` 软件管道（L-167）：新增 `cmd/deskpeer-agent/video_native_capture_gdi_windows.go`（独立输入桌面线程、复用 top-down 32-bit `CreateDIBSection` + 纯 `SRCCOPY` 无 `CAPTUREBLT` 光标同步开销 + 缓存热点零 GDI 句柄泄漏 + 并行 `bgraToNV12ExactRows`/`bgraToAYUVScaled`），在 DXGI `0x887A0027` 首帧超时或不可用像素格式下通过 `errVideoReconfigure` 原地切换 `gdi-cpu` + `nvenc-d3d11`/`mft-d3d11`，绝不再禁用原生硬编或将 `hevc`/`h264` 移出本会话可选列表；同步为 FFmpeg `AV1`/`VP9` 提供 `gdi-nv12` 并行 NV12 管道并保留 `gdigrab` 终极回退。
- 非 VDD 隐私黑屏解除阻断、真 DWM 唤醒与多轨码率聚合（L-167）：`cmd/deskpeer-agent/headless_vdd.go` 仅在 VDD 隐私模式已接管拓扑（`topologyChanged == true`）时跳过合盖 VDD 挂载并在超时日志输出 `vdd_err` 与 DXGI `adapter`/`output`/`timeouts`/`zeroPresent` 诊断计数；`internal/capture/wake_windows.go` 补充非阻塞 `RedrawWindow` 与 1×1 `alpha=1` 透明无焦点 `STATIC` 分层窗短闪以在静态桌面触发真实 `LastPresentTime != 0` 合成；`internal/session/peer.go` 新增 `selectInboundVideoTelemetry` 汇总全部入站视频轨 `BytesReceived` 并按活跃递增 SSRC 汇报实时抖动与丢包。

### English

- **Fixed**: fixed Windows hosts hiding HEVC/H.264 hardware encoding and dropping to ~30 FPS when Windows screen duplication times out; DeskPeer now switches to fast fallback capture while keeping 60 FPS GPU encoding.
- **Fixed**: fixed Windows privacy blackout blocking automatic headless virtual display recovery, static-screen wake timeouts, and session diagnostics showing 0.00 Mbps inbound bitrate after a codec switch or fallback.

#### Technical Details

- Fast Windows GDI capture fallback for native HW encoders & `gdi-nv12` pipe (L-167): added `cmd/deskpeer-agent/video_native_capture_gdi_windows.go` (dedicated input-desktop thread, reusable top-down 32-bit `CreateDIBSection`, plain `SRCCOPY` without `CAPTUREBLT` cursor sync overhead, cached cursor hotspot with strict `DeleteObject` cleanup, and parallel `bgraToNV12ExactRows`/`bgraToAYUVScaled`), switching native HEVC/H.264 runs on DXGI first-frame timeout (`0x887A0027`) or unsupported DXGI formats via `errVideoReconfigure` to `gdi-cpu` + `nvenc-d3d11`/`mft-d3d11` without disabling the hardware encoder or pruning `hevc`/`h264` from session codecs; added parallel `gdi-nv12` fallback for FFmpeg `AV1`/`VP9` ahead of `gdigrab`.
- Unblocked headless VDD under DWM privacy curtain, real DWM present wake & multi-track video telemetry (L-167): updated `cmd/deskpeer-agent/headless_vdd.go` to skip headless VDD only when a VDD-backed privacy curtain owns display topology (`topologyChanged == true`), logged `vdd_err` plus DXGI `adapter`/`output`/`timeouts`/`zeroPresent` diagnostics on timeout, added non-blocking `RedrawWindow` + 1x1 `alpha=1` layered `STATIC` nudge in `internal/capture/wake_windows.go`, and added `selectInboundVideoTelemetry` in `internal/session/peer.go` to sum inbound video `BytesReceived` across tracks and track the actively advancing SSRC for jitter/loss.

## 0.1.32

### 中文

- **修复**：修复 iOS 端进入设置页面时的闪退隐患，拆分超长页面结构并收敛弹窗呈现逻辑，提升在 iOS 16 及自签设备上的稳定性。
- **优化**：加固 iOS 设置页中继节点测速与更新镜像源测速的后台并发安全性，避免切换页面时因异步测速或异常进度值触发崩溃。

#### 技术细节

- iOS 设置页视图拆分与单一弹窗收敛（L-166）：将 `SettingsView`（原 39 项平铺 `VStack`）、`N4SettingsView`（16 项卡片）、`N4UpdateProxyCard`（12 项）、`UpdateProxyCard`（11 项）与 `UpdatePromptSheet`（11 项）拆分为独立区块子视图，消除 Xcode 16 面向 `iOS 16.0` 的 `>10` 项参数包 `TupleView` 与多层栈分配；将三套设置页（`SettingsView` / `N4SettingsView` / `MinimalMeView`）的多 `.sheet` 堆叠与内嵌 `.sheet` 统一收敛为顶层单一 `.sheet(item:)` 并显式透传主题环境。
- 并发网络探测与数值防御（L-166）：`TurnNodeProber` 移除 `attributes: .concurrent` 共享队列，改为每个 `ProbeConnectionSession` 独立串行 `DispatchQueue` 并在该队列串行释放 `NWConnection`；`UpdateMirrorPolicy` 改用线程安全 `strerror_r`、启用 `SO_NOSIGPIPE` 与单调时钟并新增 `clampedProgress`/`progressPercent`；`UpdateSourceBlock` / `N4UpdateSourceBlock` 改用 `.task` 异步触发测速；`L10n.f` 全量将 64 位 `Int` 占位符由 `%d` 修正为 `%ld`；配套新增 `internal/repoguard/ios_availability_test.go` 3 项静态守卫与 `DeskPeerCore` 回归用例。

### English

- **Fixed**: fixed crash hazards when opening Settings on iOS by breaking up oversized view containers and consolidating modal sheets for better stability on iOS 16 and sideloaded devices.
- **Improved**: hardened background relay and update-mirror probing concurrency and progress clamping on iOS Settings to prevent crashes during tab transitions.

#### Technical Details

- iOS Settings view decomposition & single-sheet consolidation (L-166): refactored `SettingsView` (previously 39 flat children), `N4SettingsView` (16-child card), `N4UpdateProxyCard` (12), `UpdateProxyCard` (11), and `UpdatePromptSheet` (11) into section subviews (`<= 8` direct children per container) to avoid >10-element parameter-pack `TupleView` expansion on `iOS 16.0` deployment targets; consolidated stacked and nested `.sheet` modifiers across `SettingsView`, `N4SettingsView`, and `MinimalMeView` into a single top-level `.sheet(item:)` with explicit palette/theme environment propagation.
- Concurrent probing & formatting hardening (L-166): replaced `TurnNodeProber`'s `.concurrent` queue with a dedicated serial `DispatchQueue` per `ProbeConnectionSession` and serialized `NWConnection` teardown; replaced `strerror` with thread-safe `strerror_r` plus `SO_NOSIGPIPE`, monotonic RTT timing, and `clampedProgress`/`progressPercent` in `UpdateSourceConfig`; switched `UpdateSourceBlock` / `N4UpdateSourceBlock` to `.task`; standardized `L10n.f` Swift `Int` specifiers from `%d` to `%ld`; added 3 static guards in `internal/repoguard/ios_availability_test.go` and unit tests in `DeskPeerCore`.

## 0.1.31

### 中文

- **修复**：根治 P2P 软编 AV1 场景下因 20 秒周期关键帧、36 Mbps 突发尖峰与冷却叠延引发的长时 0 FPS 冻帧，并消除原生硬件解码器在缩放窗口或切换面板时的无谓重建。
- **优化**：为软件编码原始采集管道新增无重启自适应节奏收敛，持续高负载滚动时平滑降频消除丢帧抖动并在空闲后自动回升，同时消除 ABR 末段 99%→100% 无效重启。
- **新增**：跨端协议新增宿主机硬件编码器能力上报，桌面端（N4 / 12T / 极简）显示面板标明软/硬编状态并在高负载软编 AV1 下提供一键切换硬件 HEVC 引导。

#### 技术细节

- P2P `libsvtav1` 5 秒周期 GOP、高码率关键帧突发收紧与 RTCP/ABR 修正（L-165）：`cmd/deskpeer-agent/video_policy.go` 在 `bitrate > 4.8 Mbps` 时将 `libsvtav1` GOP 缩短至 5 秒（`150/300/450/600` 对应 `30/60/90/120 fps`，窄 TURN 仍保持 20s `-g 600`），`>= 16 Mbps` 收紧 `max-intra-bitrate-pct=200` 并对 `> 1080p` 且 `fps > 60` 的软编 AV1 采用亚线性码率上限（`1440p90 = 28 Mbps`、`1440p120 = 32 Mbps`、`4K90 = 42 Mbps`）；`cmd/deskpeer-agent/video_rtcp.go` 记录 `pliSkippedDuringCooldown` 避免 20s 冷却结束后再被 8s `lastPLIRecovery` 退避拖延，同时将 `>= 97%` 放松上限直接归并至 `100%` 并抑制软编 `< 4%` 末段微重启。
- 软件原始管道自适应节奏收敛与原生硬解预缩放隔离（L-165）：`cmd/deskpeer-agent/video_pump_policy.go` 新增 `adaptivePipeCadence` 并接入 Windows DXGI 与 macOS SCK 软件编码泵，在不重启 FFmpeg 的前提下消除持续 `pipeDrop` 抖动；`cmd/deskpeer/session_video_scale.go` 的 `desiredDecoderOutputSizeLocked` 经 `isNativeHardwareDecoderLocked()` 对 H.264 / HEVC 与原生硬解 AV1 恒返回 `(srcW, srcH)`，防止视口缩放触发解码器重建。
- 三端宿主机硬编能力协议与一键切硬件 HEVC 体验（L-165）：在 Go `internal/protocol/video.go`、Android `ProtocolModels.kt` 与 iOS `ProtocolModels.swift` 为 `VideoCodecCapabilities` 新增 `omitempty` `hardware_encoders` 字段并由 `cmd/deskpeer-agent/approval.go` 填充；桌面端在 `cmd/deskpeer/session_codec_prompt.go`、`ui_n4/session/{popovers_quality,codec_prompt,window}.go` 与 `session_toolbar.go` 为 N4 / 12T / 极简三套主题补充软编提示、显示弹窗一键切换按钮及高负载（`>= 2K@90fps` 或 `>= 4K@60fps`）每会话单次确认弹窗，同步接入 `occlusionUIPart` 与 `canCaptureWinKey`。

### English

- **Fixed**: fixed long 0 FPS stalls on P2P software AV1 and stopped native hardware decoders from restarting on window resize or drawer toggles.
- **Improved**: added zero-restart adaptive capture pacing for software encoders to smooth sustained scroll drops, and removed redundant 99%→100% ABR restarts.
- **Added**: surfaced host hardware/software encoder status in Desktop Display settings with one-click Hardware HEVC switching for high-load software AV1.

#### Technical Details

- P2P `libsvtav1` 5s GOP, intra-burst tightening & RTCP/ABR fixes (L-165): shortened `libsvtav1` periodic GOP in `cmd/deskpeer-agent/video_policy.go` to 5s above `narrowTurnEncoderBitrateCeiling` (preserving 20s `-g 600` on narrow TURN), tightened `max-intra-bitrate-pct=200` at `>= 16 Mbps`, and switched `> 1080p` high-FPS software AV1 ceilings to sub-linear scaling (`28 Mbps` at 1440p90, `32 Mbps` at 1440p120, `42 Mbps` at 4K90); updated `cmd/deskpeer-agent/video_rtcp.go` with `pliSkippedDuringCooldown` so post-cooldown recovery is not delayed another 8s, snapped relaxed ceilings `>= 97%` directly to `100%`, and suppressed `< 4%` software ABR micro-restarts.
- Adaptive software raw-pipe cadence & native decoder prescale guard (L-165): added `adaptivePipeCadence` in `cmd/deskpeer-agent/video_pump_policy.go` wired into Windows DXGI and macOS SCK software pumps to eliminate sustained `pipeDrop` judder without restarting FFmpeg; guarded `desiredDecoderOutputSizeLocked` in `cmd/deskpeer/session_video_scale.go` via `isNativeHardwareDecoderLocked()` so H.264/HEVC and native hardware AV1 never restart on viewport resize or drawer toggles.
- Cross-platform `hardware_encoders` capability & Desktop Hardware HEVC switch UX (L-165): extended `VideoCodecCapabilities` with `omitempty` `hardware_encoders` across Go (`internal/protocol/video.go`), Android (`ProtocolModels.kt`), and iOS (`ProtocolModels.swift`), populated by `cmd/deskpeer-agent/approval.go`, and added software-encoder tooltips, inline Display popover Hardware HEVC switching, and a once-per-session high-load (`>= 2K@90fps` or `>= 4K@60fps`) confirmation modal across N4, 12T, and Minimal desktop themes with Direct Display occlusion and Windows keyhook parity.

## 0.1.30

### 中文

- **优化**：Windows AV1 与 VP9 采集管道切换至 GPU NV12 转换并扩容至 16 MiB 缓冲，大幅降低 2K/4K 高刷滚动时的管道丢帧与卡顿。
- **优化**：2K 90fps 及以上与 4K 高刷软编 AV1 解锁更高吞吐速度档位，滚动与窗口交互更流畅。

#### 技术细节

- Windows D3D11 GPU `BGRA→NV12` 采集管道与 16 MiB 缓冲（L-164）：在 `internal/media/{capture_d3d11_windows,capture_d3d11_nv12}.go` 新增 `ReadNV12Frame` / `NV12FrameSize`，复用 `ID3D11VideoProcessor::VideoProcessorBlt` 在 GPU 端完成 BT.709 limited `BGRA→NV12` 转换、缩放与光标合成并以双缓冲 NV12 staging 回拷（单帧从 14.75 MB 降至 5.53 MB，降幅 2.67×）；`cmd/deskpeer-agent/video_capture_dxgi_windows.go` 对 BT.709 4:2:0 FFmpeg 管道（`libsvtav1` / `libvpx-vp9` / 硬件 FFmpeg AV1）优先启用 `dxgi-nv12` 并无缝保留 HDR/不兼容驱动回退 BGRA `dxgi` 与 `capture.IsNV12FrameMostlyBlack` 隐私黑屏检测；`cmd/deskpeer-agent/video_pipe_windows.go` 将 Windows 管道缓冲由 8 MiB 扩容至 16 MiB，消除 4K NV12 与 2K BGRA 单帧写入阻塞。
- 2K90+ / 4K60+ `libsvtav1` `preset 13`（L-164）：在 `cmd/deskpeer-agent/video_encoder_speed.go` 对已开启 `tile-rows=2`（`>= 2K`）且 `fps >= 90` 或 `width >= 3840` 的 `fast` 模式启用 `-preset 13`，实测 2K90 滚动文字 Y-PSNR 持平且额外提升 10%–24% 编码吞吐。

### English

- **Improved**: switched Windows AV1 and VP9 capture pipes to GPU-accelerated NV12 conversion with a 16 MiB pipe buffer, slashing pipe frame drops during 2K/4K high-refresh scrolling.
- **Improved**: unlocked a faster software AV1 preset tier for 2K 90+ fps and 4K high-refresh streams for smoother scrolling and window motion.

#### Technical Details

- Windows D3D11 GPU `BGRA→NV12` capture pipe & 16 MiB buffer (L-164): added `ReadNV12Frame` / `NV12FrameSize` to `internal/media/{capture_d3d11_windows,capture_d3d11_nv12}.go` reusing `ID3D11VideoProcessor::VideoProcessorBlt` for GPU BT.709 limited `BGRA→NV12` conversion, scaling, and cursor compositing with double-buffered NV12 staging readback (`5.53 MB` vs `14.75 MB` BGRA at 2K, 2.67× smaller); routed BT.709 4:2:0 FFmpeg pipelines in `cmd/deskpeer-agent/video_capture_dxgi_windows.go` through `dxgi-nv12` with automatic BGRA fallback and `capture.IsNV12FrameMostlyBlack` privacy-curtain parity, and raised `rawEncoderPipeBufferBytes` in `cmd/deskpeer-agent/video_pipe_windows.go` from 8 MiB to 16 MiB.
- 2K90+ / 4K60+ `libsvtav1` `preset 13` (L-164): updated `rewriteSVTAV1EncoderSpeed` in `cmd/deskpeer-agent/video_encoder_speed.go` to select `-preset 13` in `fast` mode for `>= 2K @ >= 90 fps` and `>= 4K @ >= 60 fps` streams (+10–24% throughput at identical Y-PSNR).

## 0.1.29

### 中文

- **优化**：为 macOS Apple Silicon（M3 / M4 及以上）接入原生 VideoToolbox AV1 硬件解码与零拷贝画面直出，大幅降低 2K/4K AV1 延迟与主线程开销。
- **修复**：修复 2K/4K 下仅使用 AV1 编码时打开弹窗或拖拽窗口掉帧卡顿的问题，优化软编 AV1 并行分块、预设档位与码率上限。
- **改进**：会话诊断报告新增软件编码档位与宿主管道丢帧指标，便于直观定位高分辨率软编瓶颈。

#### 技术细节

- macOS 原生 VideoToolbox AV1 硬件解码与零拷贝直出（L-163）：新增 `internal/media/av1_obu.go` 解析 `OBU_SEQUENCE_HEADER` 生成 ISO BMFF `av1C` 配置记录并做零分配 OBU 规范化；更新 `internal/media/{darwin_vt_cgo.h,darwin_vt_decode_cgo.m,darwin_vt_decode.go}` 支持 `DESKPEER_VT_CODEC_AV1`（经 `VTIsHardwareDecodeSupported(kCMVideoCodecType_AV1)` 自动识别 M3/M4+ 硬件解码，Intel/M1/M2 保持回退 FFmpeg），解码直接产出 `IOSurface` NV12 进入 `metal-cametallayer` 直通（M4 实测 2560×1440 SVT-AV1 解码 `mean=1.05ms / p95=1.47ms`，不再退回 FFmpeg `hwdownload` 与 4K UI 重绘）。
- 2K/4K `libsvtav1` 运动负载调优（L-163）：`cmd/deskpeer-agent/video_policy.go` 将 `libsvtav1` 超过 1080p 的 CBR 上限收敛至 1440p60 `24 Mbps` / 4K60 `36 Mbps`（按帧率线性缩放），并在 `width >= 2048` 运动模式下启用 `tile-columns=2:tile-rows=2`（16 并行 tile）；`cmd/deskpeer-agent/video_encoder_speed.go` 在 x86_64 宿主超过 1080p60 时默认以 `fast`（preset 12）起步，消除 2–4 秒弹窗与拖拽窗口期间的瞬时掉帧。
- 宿主 FFmpeg 管道丢帧与编码档位遥测（L-163）：在 Go `internal/protocol/datachannel.go`、Android `ProtocolModels.kt` 与 iOS `ProtocolModels.swift` 为 `HostVideoStats` 新增可选字段 `pipe_dropped`（完整 `omitempty` 兼容）；`cmd/deskpeer-agent/video_rtp_common.go` 上报 `encoder/speed` 与 `asyncRawPipeWriter.DroppedFrames()` 窗口增量，`cmd/deskpeer/session_host_stats.go` 在诊断报告中渲染 `pipeDrop`。

### English

- **Improved**: added native macOS VideoToolbox AV1 hardware decoding with zero-copy GPU direct display on Apple Silicon (M3/M4+), slashing 2K/4K AV1 latency and UI-thread load.
- **Fixed**: fixed frame drops and stutter when opening popups or dragging windows under 2K/4K AV1 by tuning software AV1 parallel tiles, startup preset, and bitrate ceiling.
- **Improved**: added software encoder speed tier and host pipe-drop telemetry to Session Diagnostics for clearer high-resolution bottleneck visibility.

#### Technical Details

- macOS native VideoToolbox AV1 hardware decode & direct display (L-163): added pure-Go `internal/media/av1_obu.go` to parse `OBU_SEQUENCE_HEADER` into ISO BMFF `av1C` records with zero-allocation OBU normalization, and wired `DESKPEER_VT_CODEC_AV1` in `internal/media/{darwin_vt_cgo.h,darwin_vt_decode_cgo.m,darwin_vt_decode.go}` (`VTIsHardwareDecodeSupported(kCMVideoCodecType_AV1)` gates M3/M4+ hardware while Intel/M1/M2 fall back to FFmpeg), emitting zero-copy `IOSurface` NV12 surfaces to `metal-cametallayer` (measured `mean=1.05ms / p95=1.47ms` on Apple M4 2560×1440 SVT-AV1).
- 2K/4K `libsvtav1` motion tuning (L-163): capped `libsvtav1` CBR quality ceiling above 1080p in `cmd/deskpeer-agent/video_policy.go` to `24 Mbps` at 1440p60 / `36 Mbps` at 4K60 (FPS-scaled) and enabled `tile-columns=2:tile-rows=2` (16 parallel tiles) at `width >= 2048`; updated `resolveSVTAV1AutoSpeedForHost` in `cmd/deskpeer-agent/video_encoder_speed.go` to start x86_64 hosts above 1080p60 at `fast` (preset 12) so 2–4s popup/drag bursts hold 60 fps.
- Host FFmpeg speed-tier & pipe-drop telemetry (L-163): added optional `pipe_dropped` to `HostVideoStats` across Go `internal/protocol/datachannel.go`, Android `ProtocolModels.kt`, and iOS `ProtocolModels.swift` with `omitempty` parity tests, reported `encoder/speed` and `asyncRawPipeWriter.DroppedFrames()` deltas in `cmd/deskpeer-agent/video_rtp_common.go`, and formatted `pipeDrop` in `cmd/deskpeer/session_host_stats.go`.

## 0.1.28

### 中文

- **修复**：根治 Windows 原生硬编（H.264 / HEVC）在静止或日常桌面下掉至 ~11 FPS、仅连续拖拽时恢复 60 FPS 的问题，现可在静态与高刷交互桌面下稳定维持满帧率。
- **改进**：支持在 2K（2560×1440）与 4K（3840×2160）分辨率下手动切换 AV1 编码，自动模式仍保持硬件 HEVC/H.264 优先。
- **新增**：会话诊断报告新增宿主端编码器实时遥测（后端、采集模式、实际帧率与编码耗时等），并同步完善 Android 与 iOS 协议兼容。

#### 技术细节

- Windows 共享 `ID3D11Device` 采集/编码严格串行化（L-162）：新增 `cmd/deskpeer-agent/video_native_loop_serialized.go` 并在 `cmd/deskpeer-agent/video_native_pipeline.go` 按 `src.DeviceHandle() != 0` 分流——共享 GPU 设备句柄时单协程串行执行 `ReadSurface`、`observeNativeCurtainFrame` 与 `enc.Encode`，彻底消除异步协程 `AcquireNextFrame(21ms)` 空转抢占 `ID3D11Multithread` 临界区造成的 ~11 FPS 崩塌；动态期先等待节拍槽再采集（240Hz 屏每 60fps 槽仅 1 次 `VideoProcessorBlt`），静态期按精确剩余预算等待 `AcquireNextFrame(remMs)`（输入即时唤醒且每槽最多 2 次隐光标空帧重试防高回报率鼠标空转），若首帧 Optimus 跨卡触发 `SwitchToCPU()` 使 `DeviceHandle() == 0` 则无缝移交 2 阶段异步流水线。
- 2K/4K 显式 AV1 放行（L-162）：更新 `cmd/deskpeer-agent/video_policy.go` 中 `resolveRequestedVideoCodec`，不再将用户显式选择的 2K/4K AV1 强行改写回 HEVC/H.264，交由既有 `libsvtav1` 自适应速度档位（2K60 preset 11 / 4K60 preset 12 + `tile-columns=2`）运行，同时保留 `autoVideoCodecForHost` 在 `Auto` 下的硬件优先策略。
- 跨端宿主视频遥测与诊断集成（L-162）：`internal/protocol/datachannel.go` 新增轻量控制消息 `video.stats`（`HostVideoStats`），同步更新 Android `ProtocolModels.kt` 与 iOS `ProtocolModels.swift`（完整 `omitempty` 兼容）；`cmd/deskpeer-agent/video_host_stats.go` 与 `cmd/deskpeer/session_host_stats.go` / `session_diagnostics.go` 将宿主实测 FPS、空包与编码耗时直接输出到诊断报告与宿主日志。

### English

- **Fixed**: fixed Windows native H.264/HEVC encoding collapsing to ~11 fps on static desktops while jumping to 60 fps during dragging; both idle and 240 Hz active desktops now hold steady 60 fps.
- **Improved**: enabled explicit AV1 selection at 2K (2560×1440) and 4K (3840×2160) resolutions while keeping Auto mode hardware-first (HEVC/H.264).
- **Added**: added live host encoder telemetry (backend, capture mode, actual frame rate, and encode latency) to Session Diagnostics, with Android and iOS protocol parity.

#### Technical Details

- Serialized shared-`ID3D11Device` capture & encode loop (L-162): added `cmd/deskpeer-agent/video_native_loop_serialized.go` and routed `src.DeviceHandle() != 0` through a strictly non-overlapping serialized loop in `cmd/deskpeer-agent/video_native_pipeline.go`, eliminating `ID3D11Multithread` critical-section contention between idle `AcquireNextFrame(21ms)` timeouts and `NvEncMapInputResource`/`NvEncEncodePicture`/`NvEncUnmapInputResource`; active high-Hz motion sleeps `waitUntilReady` before capture (1 GPU blit per emitted slot on 240 Hz displays), static idle waits inside `AcquireNextFrame(remMs)` for instant input wakeups with a 2-retry cap against high-polling-rate suppressed cursor wakes, and Frame-0 `SwitchToCPU()` seamlessly hands off to the 2-stage async pipelined loop.
- Explicit 2K/4K AV1 selection (L-162): updated `resolveRequestedVideoCodec` in `cmd/deskpeer-agent/video_policy.go` to honor explicit AV1 requests at 2K/4K (using existing `libsvtav1` preset 11/12 + `tile-columns=2` tiers) while preserving hardware-first `autoVideoCodecForHost` selection in `Auto` mode.
- Cross-platform host video telemetry (L-162): added optional `video.stats` (`HostVideoStats`) control message across Go `internal/protocol/datachannel.go`, Android `ProtocolModels.kt`, and iOS `ProtocolModels.swift` with `omitempty` parity tests, wired periodic host stats publishing in `cmd/deskpeer-agent/video_host_stats.go`, and rendered `- **Host Encoder**` in `cmd/deskpeer/session_diagnostics.go`.

## 0.1.27

### 中文

- **修复**：根治 macOS / 跨端控制 Windows 时的原生硬件编码低帧率（如 2K 60fps 跌至 ~13 fps）问题，现可在静止与交互桌面下稳定维持满帧率输出。
- **优化**：为 Windows 原生 Media Foundation 硬件编码开启低延迟实时速度档位并消除异步队列 50ms 空等，大幅提升 2K/高刷编码吞吐。
- **优化**：优化 Windows 双显卡（Optimus）CPU 回退路径，对未变帧跳过重复 PCIe 纹理上传并加速 1:1 BGRA→NV12/AYUV 像素转换。

#### 技术细节

- 0 基准单调帧时间戳与重复帧脏区清理（L-161）：`cmd/deskpeer-agent/video_native_pipeline.go` 新增 `pacedFrameSurface`（实现 `media.ContentIdentitySurface`），为每次 `enc.Encode` 提供严格递增的 0 基准帧时间戳、在 `isRepeat == true` 时清空过期 `DirtyRects()`（避免 NVENC QP-delta ROI 图被旧脏区偏置），并在新帧到达时递增 `ContentID()`；`internal/media/darwin_vt.go` 与 `internal/media/encoder_nvenc_windows.go` 接入 `monotonicEncoderPTS` 防御性规范化时间戳并补齐 NVENC `InputDuration`。
- Windows Media Foundation 异步空等上限与实时速度预设（L-161）：`internal/media/mf_async_windows.go` 的 `waitHaveOutput` 经 `mfAsyncHaveOutputWaitTimeout(timeout, d.pendingNeedInput)` 在入口已有预发 `METransformNeedInput` 令牌时将等待上限收敛至 `6ms`（避免单帧白等 50ms 把 60 fps 压成 ~13 fps）；`internal/media/encoder_d3d11_mft_windows.go` 改用 0 基准 `mfEncoderSampleTime100ns`/`mfEncoderSampleDuration100ns` 严格对齐 `MF_MT_FRAME_RATE`、在 `LowLatency` 下设置 `CODECAPI_AVEncCommonQualityVsSpeed = 0`（`{98332df8-03cd-476b-89fa-3f9e442dec9f}`），并经 `mfEncoderOutputWaitTimeout` 在首帧输出后将稳态等待缩至 `[12ms, 25ms]`。
- Windows CPU 上传缓存与 1:1 快速像素转换（L-161）：`internal/media/com_windows.go` 的 `d3d11CPUUploader` 对同 `ContentID()` 重复帧直接复用 `lastTex`（零 PCIe 拷贝）并将 NV12 staging 升级为双缓冲 `[2]*comObject`，`nvencEncoder` 上传环扩至 `ringSize: 3`；新增 `cmd/deskpeer-agent/video_pixel_convert.go` 为 1:1 分辨率提供零除法 2×2 分块快路径（`bgraToNV12ExactRows`/`bgraToAYUVExactRows`）与 4–8 线程并行（1440p 单帧转换 ~0.88ms）。

### English

- **Fixed**: fixed low frame rates (~13 fps on 1440p60) when controlling Windows hosts using native hardware encoding, restoring steady 60 fps cadence across both static and active desktops.
- **Improved**: enabled low-latency real-time speed preset and eliminated 50ms async output stalls in the Windows Media Foundation hardware encoder for higher 1440p/high-refresh throughput.
- **Improved**: optimized the Windows dual-GPU (Optimus) CPU upload fallback by reusing uploaded GPU textures on unchanged repeat frames and accelerating 1:1 BGRA→NV12/AYUV conversion.

#### Technical Details

- Zero-based monotonic PTS & repeat-frame surface wrapping (L-161): added `media.ContentIdentitySurface` and `pacedFrameSurface` in `cmd/deskpeer-agent/video_native_pipeline.go` to emit strictly increasing 0-based frame timestamps, clear stale `DirtyRects()` on repeat frames (preventing permanent NVENC QP-delta ROI bias), and tag each captured surface with a monotonic `ContentID()`; wired `monotonicEncoderPTS` into `internal/media/darwin_vt.go` and `internal/media/encoder_nvenc_windows.go` (along with NVENC `InputDuration`).
- Windows Media Foundation async wait cap & real-time speed preset (L-161): bounded `mfAsyncDriver.waitHaveOutput` via `mfAsyncHaveOutputWaitTimeout(timeout, d.pendingNeedInput)` (`6ms` when pre-issued `METransformNeedInput` credits are already pending) and `mfEncoderOutputWaitTimeout` (`[12ms, 25ms]` steady state after first output); switched `mftD3D11Encoder` to 0-based `mfEncoderSampleTime100ns`/`mfEncoderSampleDuration100ns` matching `MF_MT_FRAME_RATE` and set `CODECAPI_AVEncCommonQualityVsSpeed = 0` (`{98332df8-03cd-476b-89fa-3f9e442dec9f}`) in low-latency mode.
- Windows CPU upload caching & 1:1 fast pixel conversion (L-161): upgraded `d3d11CPUUploader` in `internal/media/com_windows.go` to reuse `lastTex` on unchanged `ContentID()` repeats, double-buffer NV12 staging textures, and bumped NVENC uploader `ringSize` to `3`; extracted `cmd/deskpeer-agent/video_pixel_convert.go` with division-free 2×2 1:1 `bgraToNV12ExactRows`/`bgraToAYUVExactRows` fast paths and 4–8 worker parallelism (~0.88ms per 1440p frame).

## 0.1.26

### 中文

- **修复**：根治 Windows 控制 macOS 等跨端场景下反复掉 0 FPS、帧率剧烈波动及关闭显示弹窗后画面停滞的问题。
- **修复**：修复 Windows 硬件直出画质发糊以及打开/关闭显示弹窗清晰度反差的问题，直出清晰度与缩放文字锐利度现已对齐。
- **修复**：修复公网直连与弱网下因突发码率过大或微量丢包导致持续掉帧、反复重启编码器及码率锁死的问题。
- **优化**：完善远程会话诊断报告，新增硬件直出状态、解码器异常统计与关键帧等待原因，便于快速定位网络或渲染瓶颈。

#### 技术细节

- 消除重启序号空洞与原生解码队列自毁循环（R1 / L-160）：`cmd/deskpeer-agent/video_rtp_common.go` 改为在 `runPooledPacerLoop` 实际写入 `track.WriteRTP` 前原位写入每编码器单调 `wireSeq.next(codec)`（避免 `procCtx` 取消丢弃 `rtpSendQueue` 留下永久序号空洞），`internal/session/wire_pacer.go` 在 `ResetVideoWirePacer` 时放行已获序号的非重传主包；控制端 `cmd/deskpeer/video_native_decoder.go` 将 `nativeDecodeQueueCap` 扩至 `60` 并新增自包含关键帧低延迟追赶跳过（`nativeDecodeKeyframeCatchupDepth = 4`），防止 150–400ms 停滞重排或正常 NACK 突发在第 9 帧溢出触发无限 PLI 重启。
- Windows D3D11VA 与原生直出并发隔离、清晰度着色器与可见视口裁剪（R2 / R3 / L-160）：`internal/media/mf_helpers_windows.go` 与 `decoder_d3d11va_windows.go` 新增 OS 线程绑定引用计数 `mfDXGIDeviceGuard`（`lockMu` + `runtime.LockOSThread` 守住 `IMFDXGIDeviceManager::LockDevice` 线程亲和性），查询 `IMFTransform::GetOutputCurrentType`（`vtbl[18]`）读取显示光圈与色彩元数据（裁剪 `1920x1088` 等 16/32/64px 对齐填充行并保持奇数可见宽 NV12 偶 UV 步长）；`internal/display/presenter_d3d11_shader_windows.go` 新增 Windows D3D11 3D 16-tap Catmull-Rom + 抗振铃 CAS 着色器（NV12 优先 `0x28` 零额外显存拷贝、回退路径关闭 `VideoProcessorSetStreamAutoProcessingMode(FALSE)`），`WS_CHILD` 交换链改为 `BufferCount=3` 禁用 `ALLOW_TEARING` 与未等待 `WAITABLE_OBJECT`，`Close`/`rebindToDeviceLocked` 实现三段无重叠设备锁；`cmd/deskpeer/video_presenter_bridge.go` 用 `pinPresentedFrame`/`keepBuffer` 移出 UI 锁区并修复 `SetViewport` 后静态桌面重绘。
- 宿主 RTCP 冷却、浮点丢包、WAN Pacing 与 AV1 屏幕内容清晰度（R4 / R5 / L-160）：`cmd/deskpeer-agent/video_rtcp.go` 修复 `skipSoftwareRestart`/`wasPending`/`armKeyframeRescue` 绕过 20s 冷却与地板码率空转重配，保留精确浮点丢包率激活小包 P 帧 FEC 并阻断风暴中误升码率（孤立单包 `fractionLost==1` 缓降计数不锁底），`video_pacing.go` 动态收敛 `srflx`/`prflx` WAN 突发并实时同步晚到 ICE，`video_encoder_speed.go` 引入 `preset 8 + scm=2 + tile-columns=2` 中间档；控制端原生 `runVideoRTPIngestStream` 恢复期强制校验 AV1 `OBU_SEQUENCE_HEADER`，修复 `waitEpoch` 卡顿计时、顶栏 `0 fps` 恢复重绘、N4/12T 先同步位图再隐藏直出及诊断字段补齐。

### English

- **Fixed**: fixed recurring 0 FPS freezes, unstable frame rates, and playback stalling after closing the Display popover when controlling macOS from Windows.
- **Fixed**: fixed blurry Windows native direct display and the sharpness drop when closing the Display popover, bringing crisp text scaling parity across direct and fallback rendering.
- **Fixed**: fixed WAN direct burst spikes and minor packet loss triggering repeated encoder restarts or locking sessions at low bitrate.
- **Improved**: expanded Session Diagnostics with direct display status, decoder counters, presenter stats, and keyframe wait reasons for faster troubleshooting.

#### Technical Details

- Eliminated RTP sequence gaps and native decode queue overflow loops (R1 / L-160): assigned contiguous per-codec wire sequence numbers right before `track.WriteRTP` in `cmd/deskpeer-agent/video_rtp_common.go` (and flushed already-sequenced primary packets on `ResetVideoWirePacer` in `internal/session/wire_pacer.go`), and increased `nativeDecodeQueueCap` to `60` with `ParamSetMissing`-aware keyframe backlog catch-up in `cmd/deskpeer/video_native_decoder.go`.
- Windows D3D11VA / presenter lock isolation, Catmull-Rom + CAS shader, and visible aperture cropping (R2 / R3 / L-160): added OS-thread-pinned `mfDXGIDeviceGuard` (`IMFDXGIDeviceManager::LockDevice`) with retained presenter locking across `SetViewport`, zero-copy/CPU present, `Close`, and non-overlapping 3-phase `rebindToDeviceLocked`; queried `IMFTransform::GetOutputCurrentType` (`vtbl[18]`) for 16/32/64px display aperture cropping (`1920x1088 -> 1920x1080`), even odd-width NV12 UV strides, and color metadata; implemented a D3D11 3D 16-tap Catmull-Rom + anti-ringing CAS pixel shader (`presenter_d3d11_shader_windows.go`, `0x28` NV12 SRV-direct bind flags, `AutoProcessingMode(FALSE)` fallback, `BufferCount=3` child swapchain without tearing/unwaited waitable object); refactored `nativeStageDrawHook` pinning (`keepBuffer`), `vpApplied` re-presents, and N4/12T bitmap-before-hide sync.
- Host RTCP cooldown, fractional loss, WAN pacing, and viewer AV1 recovery & diagnostics (R4 / R5 / L-160): enforced 20s software keyframe cooldown across `skipSoftwareRestart`, `wasPending`, and `armKeyframeRescue`, eliminated no-op floor bitrate applies, used exact `float64(fractionLost)/256.0` for small P-frame FEC and mid-storm ABR upscale gating (with gentle decay on isolated `fractionLost==1`), dynamically synced `wanDirectTransport` pacing caps, added `preset 8 + scm=2 + tile-columns=2` SVT-AV1 step-down (`wireEncoderSpeedActive`), enforced AV1 `OBU_SEQUENCE_HEADER` on native hardware recovery, and fixed `waitEpoch` stall timing, top-bar `0 fps` repaint, and diagnostics fields.

## 0.1.25

### 中文

- **新增**：远程 Agent 新增 DeepSeek Harness 与 Grok Build 支持，覆盖自动探测、模型与推理强度切换及历史会话续接。
- **新增**：远程 Agent 全面支持切换模型与调整推理强度，桌面端与移动端均支持快速选择并兼容旧版受控端。
- **新增**：桌面端、Android 与 iOS 远程 Agent 对话区支持原生 Markdown 富文本渲染（标题、列表、代码块、表格等）。
- **优化**：桌面端远程 Agent 升级为无边框三栏工作台，支持可拖拽记忆宽度的项目会话树、垂直时间线与可折叠概览面板。
- **优化**：Android 与 iOS 远程 Agent 升级为工作区中心与精简对话顶栏布局，并支持对机主默认开箱即用。
- **优化**：验证邮件内嵌真实 DeskPeer 图标；修复 macOS Dock 关闭放大时应用图标偏大的问题。
- **修复**：补齐 Codex 客户端历史会话，修复工具输出展开、文件预览打开、续接标题被覆盖及移动端斜杠命令与语音输入问题。

#### 技术细节

- 远程 Agent 多 CLI 与模型/推理强度体系：在 `internal/protocol/agent_cli.go` 扩展 `model` / `reasoning_effort` / `models` / `reasoning_efforts` 协议字段；新增 `internal/agentcli/models.go`、`models_deepseek_grok.go`、`adapters_deepseek_grok.go`、`parser_deepseek_grok.go`、`native_deepseek_grok.go` 及跨端兜底目录，统一支持 Antigravity、Claude Code、Codex、DeepSeek Harness（`dsh --profile headless --json`）与 Grok Build（`grok --prompt=... --output-format streaming-json`）；新增 `internal/agentcli/native_codex_sqlite.go` 只读扫描 `~/.codex/state_*.sqlite` 与 `thread_history_*.sqlite` 完整呈现 Codex App 会话并回填聊天记录。
- 远程 Agent 默认对机主开放与历史/文件预览健壮性（L-155 / L-159）：`internal/agentcli/policy.go` 升级至 `PolicyVersion = 2`（机主默认可用、30s 缓存工作区发现，访客强制拒绝）；`internal/agentcli/history_transcript.go` 解析 Antigravity `TOOL_RESULT` 输出与兄弟 `transcript_full.jsonl` 还原截断回复、保留原会话显式标题不被续接消息覆盖；新增 `cmd/deskpeer/uibridge/agent_file_refs.go` 解析 Markdown `file://` 链接并剔除截断片段，受控端 `ReadWorkspaceFilePreview` 与控制端 `search_files` 双重补全裸文件名预览（兼容旧版主机）。
- 三端 AGY 风格工作台与原生 Markdown 渲染（L-156 / L-157 / L-158）：桌面端 N4（`cmd/deskpeer/ui_n4/session/`）与 12T（`cmd/deskpeer/session_agent_*_12t.go`）同步实现 `ui.Split` 持久化宽度侧栏（`agent_sidebar_width`）、无边框三栏布局、原地折叠概览面板、时间线圆点导航、级联 `Model · Effort` 菜单与无边框思考/工具流；三端共享纯原生 GFM Markdown 解析器（Go `uibridge/agent_markdown*.go`、Android `AgentMarkdownParser.kt`、iOS `AgentMarkdownParser.swift`）；Android/iOS 补齐全角 `／`/`、` 斜杠命令触发、语音识别权限与多级回退，以及两级工作区中心导航。
- 品牌视觉与邮件模板：为 `internal/mailer` 通过 RFC 2387 `multipart/related` CID 内嵌真实 `deskpeer_logo.png`；按 Apple HIG（824×824 / 1024×1024 安全画布）生成 `packaging/macos/AppIcon.icns` 并由 `mygo.json`（`macos.icon`）与 `internal/repoguard/icon_test.go`（`TestMacOSAppIconHIGPadding`）守护，保持 Windows/Linux 全幅 `resources/icon.png` 不变。

### English

- **New**: added Remote Agent support for DeepSeek Harness and Grok Build, including auto-discovery, model and reasoning effort switching, and session resumption.
- **New**: added Model and Reasoning Effort switching for Remote Agent across Desktop, Android, and iOS, with fallback catalogs for older hosts.
- **New**: added native Markdown rich-text rendering in Remote Agent chat across Desktop, Android, and iOS for headings, lists, code blocks, quotes, and tables.
- **Improved**: redesigned Desktop Remote Agent into a borderless three-column workspace with a resizable project sidebar, timeline rail, and collapsible Overview panel.
- **Improved**: upgraded Android and iOS Remote Agent to a two-screen Workspace Hub layout, and enabled Remote Agent out of the box for authenticated device owners.
- **Improved**: embedded the real DeskPeer logo in verification emails and fixed the macOS Dock icon appearing oversized when Dock magnification is disabled.
- **Fixed**: restored missing Codex Desktop App sessions, fixed tool expansion, file preview chips, and preserved session titles, plus fixed mobile slash commands and voice input.

#### Technical Details

- Multi-CLI Remote Agent & Model/Effort catalogs: extended `internal/protocol/agent_cli.go` with `model` / `reasoning_effort` / `models` / `reasoning_efforts` fields; added `internal/agentcli/models.go`, `models_deepseek_grok.go`, `adapters_deepseek_grok.go`, `parser_deepseek_grok.go`, and `native_deepseek_grok.go` plus client fallback catalogs supporting Antigravity, Claude Code, Codex, DeepSeek Harness (`dsh --profile headless --json`), and Grok Build (`grok --prompt=... --output-format streaming-json`); added `internal/agentcli/native_codex_sqlite.go` to read `~/.codex/state_*.sqlite` and `thread_history_*.sqlite` for full Codex App history and transcript restoration.
- Default-open owner policy & transcript/file-ref hardening (L-155 / L-159): upgraded `internal/agentcli/policy.go` to `PolicyVersion = 2` (open for authenticated owners with 30s cached workspace discovery, fail-closed for guests); updated `internal/agentcli/history_transcript.go` to attach tool outputs, recover truncated replies from sibling `transcript_full.jsonl`, and preserve explicit session titles on follow-up turns; added `cmd/deskpeer/uibridge/agent_file_refs.go` plus host/controller bare-basename resolution so file preview chips work on both current and older hosts.
- Cross-platform AGY workspace & native Markdown (L-156 / L-157 / L-158): implemented persisted `ui.Split` sidebar (`agent_sidebar_width`), borderless canvas, inline collapsible Overview, vertical timeline rail, cascading Model · Effort menu, and borderless Thinking/Tools rendering across both Desktop N4 (`cmd/deskpeer/ui_n4/session/`) and 12T (`cmd/deskpeer/session_agent_*_12t.go`); added zero-WebView GFM Markdown parsers/renderers on Go, Android Compose, and iOS SwiftUI; fixed Android/iOS `/` command triggers, voice dictation fallbacks, and two-view Workspace Hub navigation.
- Branding & email polish: embedded `internal/mailer/deskpeer_logo.png` via RFC 2387 CID in verification emails; added Apple HIG padded `packaging/macos/AppIcon.icns` (824×824 inside 1024×1024) wired via `mygo.json` (`macos.icon`) and enforced by `TestMacOSAppIconHIGPadding` while preserving full-bleed `resources/icon.png` for Windows/Linux.

## 0.1.24

### 中文

- **新增**：桌面端、Android 与 iOS 全面支持注册账号邮箱验证码校验、忘记密码邮箱验证码重置，以及已登录状态下的安全修改密码功能。
- **优化**：全新设计邮箱验证码安全邮件模板，兼容主流邮箱客户端并强化防拦截与一键复制体验，同时为发信接口加入多层共享频率限制（全局/IP/单邮箱 60 秒冷却与 24 小时持久化配额）。
- **修复**：修复远程 Agent 选择历史会话续接后聊天记录空白的问题，现可自动识别并恢复 Antigravity、Claude Code 与 Codex 的历史对话。
- **修复**：修复 Windows 与 Linux 自动更新每次在父目录生成随机路径导致杀毒软件反复拦截的问题，现将更新目录永久固定在安装目录内。

#### 技术细节

- 邮箱验证码注册、重置密码与已登录修改密码：新增零外部依赖自建出站 SMTP 客户端 `internal/mailer`（强制 TLS 1.2+ STARTTLS/SMTPS、`quoted-printable` 与纯表格 XSS 过滤安全双段页眉模板）、SQLite 一次性验证码存储 `internal/store/password_reset.go` 与 `internal/store/email_verification.go`（HMAC-SHA256 摘要、60s 持久化冷却、10min 有效期、5 次错误锁定与原子化核销建号）、服务端接口 `GET /auth/capabilities`、`POST /auth/register/request-code`、`POST /auth/register`（启用 SMTP 时强制核验 6 位验证码，未配置 SMTP 的自建控制面保持向后兼容）、`POST /auth/password-reset/request`、`POST /auth/password-reset/confirm`、`POST /auth/change-password`；注册与重置密码共享 5 层出站发信限流（先单 IP 5 次/15 分钟 + 12 次/24 小时防刷，再单邮箱 60 秒持久化冷却 + 3 次/30 分钟 + 5 封/24 小时持久化上限，实际发信前校验全局 30 封/小时 + 120 封/24 小时 SQLite 持久化总上限），并同步补齐桌面端（N4/12T/极简）、Android 与 iOS 全套界面与单测。
- 远程 Agent 历史会话续接与跨端历史恢复（L-153）：`internal/agentcli/native_agy.go` 与 `native_agy_import.go` 改为双库扫描 Antigravity CLI 与桌面客户端库并在续接前通过只读 `VACUUM INTO`/WAL 折叠安全导入隔离 CLI 目录；在 `internal/protocol/agent_cli.go` 新增 `history_load`/`history_messages` 协议并由 `internal/agentcli/history_transcript.go` 与三端（桌面/Android/iOS）完成历史对话回填；修复三端 PTY 复用判断为精确比对 `ptyConversationID == conversationID`。
- Windows / Linux 更新暂存目录固定化（L-154）：改造 `internal/updatecache/selfupdate.go` 与新增 `cmd/deskpeer/desktop_updater.go`，将 Windows/Linux 桌面手动更新、远程一键更新与 Windows 服务无头更新全部收敛至 `<installDir>/.update-staging/{app,old}`，兼容 `.mygo-files` 清理与 Windows 占用重试，不再写入父目录或生成随机目录名，启动时通过带 `.in-progress` 保护的 `CleanStagingLeftoversAsync` 回收旧二进制；macOS 保持 `mygo.Updater` 用于 `.app` 整包替换。

### English

- **New**: added email verification code checks for account registration, email OTP password reset, and logged-in password change across Desktop, Android, and iOS.
- **Improved**: redesigned verification emails with a clean two-tone security layout compatible with major email clients, and added multi-tier rate limiting (cooldowns plus hourly/daily caps).
- **Fixed**: fixed resuming a remote Agent history session showing a blank conversation; Antigravity, Claude Code, and Codex history messages now restore cleanly across all platforms.
- **Fixed**: fixed Windows and Linux auto-updates creating a new randomized directory next to the install folder on every update, keeping update staging fixed inside the install folder so antivirus exclusions persist.

#### Technical Details

- Email OTP registration, password reset & authenticated password change: added zero-dependency TLS 1.2+ SMTP client `internal/mailer` (STARTTLS/SMTPS, `quoted-printable`, table-based XSS-filter-safe two-tone security template), SQLite OTP stores `internal/store/password_reset.go` and `internal/store/email_verification.go` (HMAC-SHA256 digest, persistent 60s cooldown, 10m TTL, 5-attempt lockout, atomic registration consumption), and server endpoints `/auth/capabilities`, `/auth/register/request-code`, `/auth/register` (enforces 6-digit OTP when SMTP is configured while preserving direct registration for SMTP-less self-hosted deployments), `/auth/password-reset/request`, `/auth/password-reset/confirm`, and `/auth/change-password`; registration and password reset share 5-layer outbound mail throttling (5/15m + 12/24h per IP checked first, 60s persistent cooldown + 3/30m + persistent 5/24h per email, and 30/h + persistent 120/24h global actual-send caps), across Desktop (N4/12T/Minimal), Android, and iOS.
- Remote Agent history restoration (L-153): updated `internal/agentcli/native_agy.go` and `native_agy_import.go` to scan both Antigravity CLI and client DBs and safely import client trajectories via read-only `VACUUM INTO` / WAL folding before `agy --conversation`; added `history_load` / `history_messages` framing (`< 56 KiB`) across host, Desktop, Android, and iOS; tightened PTY reuse to exact `ptyConversationID == conversationID`.
- Fixed in-directory update staging on Windows & Linux (L-154): refactored `internal/updatecache/selfupdate.go` and added `cmd/deskpeer/desktop_updater.go` so all Windows/Linux manual, remote-desktop, and headless-service updates stage inside `<installDir>/.update-staging/{app,old}` with `.mygo-files` pruning, Windows sharing-violation rename retries, and `.in-progress`-guarded startup cleanup, while keeping macOS `.app` bundle replacement on `mygo.Updater`.

## 0.1.23

### 中文

- **新增**：Windows 安装程序首次安装时自动安装并启动后台系统服务与虚拟显示器驱动，开箱支持锁屏、UAC 画面与合盖远程控制。
- **修复**：修复 Windows 笔记本合盖或关闭显示器后虽显示在线却无法连接或断流的问题，自动启用虚拟显示器维持画面并在断连后恢复。
- **修复**：修复 Windows 11 开机自启时桌面弹出黑色终端窗口的问题。
- **修复**：修复 macOS 控制 Windows 时在硬件编码（HEVC / H.264 / AV1）下画面发白过曝的问题，还原准确色彩与亮度。
- **修复**：修复会话中切换到 VP9 后无法切回 AV1、HEVC 或 H.264 的问题。
- **优化**：为 Windows 后台受控端与无人值守服务补齐完整的软件厂商、产品版本、应用图标与标准权限清单信息，使文件属性与主程序保持一致并减少安全软件误报。

#### 技术细节

- Windows 辅助程序 PE 资源嵌入与 GUI 子系统（L-148 / L-149）：在 `cmd/deskpeer-buildprep/winres.go` 实现零依赖纯 Go COFF `.rsrc` 资源生成器，并在 `cmd/deskpeer-buildprep/main.go` 为 `windows/amd64` 与 `windows/arm64` 构建的 `deskpeer-agent.exe` 与 `deskpeer-service.exe` 注入 `deskpeer_winres_windows_<goarch>.syso`（双语 `VS_VERSION_INFO`、16–256px 图标、`asInvoker` + `PerMonitorV2` 清单）与 `-H=windowsgui` 子系统标志，根治 Windows 11 开机自启弹 Windows Terminal 黑框及安装期闪黑框，由 `cmd/deskpeer-buildprep/winres_test.go`（`debug/pe`）与 `.github/workflows/release.yml`（`Verify Windows PE metadata`）双校验。
- Windows 安装一站式服务与虚拟屏驱动及合盖自动兜底（L-150）：新增 `cmd/deskpeer-service/setup_install_windows.go`（`setup-install` / `setup-uninstall`）与 `packaging/windows/installer.nsh` 单次 UAC 自动完成防火墙规则、`DeskPeerService` 与 `DeskPeerIddDriver` 安装；`sessionRunner` 对安装期空 `{}` 占位配置静默待命直至首次登录；新增 `internal/vdd/vdd_headless_windows.go`（`HeadlessSession`）与 `cmd/deskpeer-agent/headless_vdd.go`，在 0 显示器、连续无新帧瞬态采集失败或 DXGI 首帧超时时自动挂载虚拟显示器并在断连后恢复物理拓扑。
- Windows 原生采集色彩空间与 macOS 显示色彩修复（L-151）：在 `internal/media/capture_d3d11_windows.go` 显式关闭 `VideoProcessorSetStreamAutoProcessingMode`（`vtbl[37]=0`）并同时配置 `ID3D11VideoContext` / `ID3D11VideoContext1` 全范围 RGB 输入（`0–255`）与 BT.709 受限范围输出（`16–235` / `DXGI_COLOR_SPACE_YCBCR_STUDIO_G22_LEFT_P709`），在 `encoder_d3d11_mft_windows.go` 与 `encoder_nvenc_windows.go` 写入 BT.709 Limited VUI/MediaType 元数据，并在 macOS `darwin_vt_decode_cgo.m` 遵循 `kCMFormatDescriptionExtension_FullRangeVideo`、`presenter_darwin_cgo.m` 显式设置 `CAMetalLayer.colorspace = kCGColorSpaceSRGB`。
- VP9 切回 AV1 / HEVC / H.264 修复（L-152）：在 `cmd/deskpeer-agent/video_rtp_common.go` 进入 `runNativeMediaVideoRun` 前先调用 `releaseCachedVideoCapture` 释放 VP9 留在 `captureCache` 中的 `DXGIDisplayStream` / `SCStream` 防止重复 `DuplicateOutput` 冲突；在 `cmd/deskpeer/video_native_decoder.go` 切回已用轨时重置共享 FEC 接收环与轨道序号状态，并在首帧遇陈旧包解码失败时先 Reset+PLI 恢复而非一错永久拉黑；在 `cmd/deskpeer/session_controller.go` 改按目标编码计算 `ChromaSubsampling`。

### English

- **New**: the Windows installer now automatically sets up the background system service and virtual display driver on first install for out-of-the-box lock-screen and headless access.
- **Fixed**: fixed closed-lid or monitor-off Windows laptops failing to stream while online by automatically attaching a virtual display and restoring displays on disconnect.
- **Fixed**: fixed Windows 11 popping up a black Windows Terminal console window on boot when autostart is enabled.
- **Fixed**: fixed overexposed and washed-out highlights when controlling Windows from macOS using hardware encoding (HEVC, H.264, or AV1).
- **Fixed**: fixed sessions becoming unable to switch back to AV1, HEVC, or H.264 after switching to VP9.
- **Improved**: added complete publisher, version, icon, and standard manifest metadata to Windows background helpers so their properties match DeskPeer and reduce antivirus false positives.

#### Technical Details

- Windows helper PE resources & GUI subsystem (L-148 / L-149): implemented a zero-dependency pure-Go COFF `.rsrc` generator in `cmd/deskpeer-buildprep/winres.go` and wired `withWindowsResources` plus `-H=windowsgui` into `buildAgent` and `buildWindowsService` in `cmd/deskpeer-buildprep/main.go` for `windows/amd64` and `windows/arm64` (dual-locale `VS_VERSION_INFO`, 16–256px icons, `asInvoker` + `PerMonitorV2` manifest, and `IMAGE_SUBSYSTEM_WINDOWS_GUI` preventing Windows 11 Terminal boot/install popups), verified via `debug/pe` in `cmd/deskpeer-buildprep/winres_test.go` and native `(Get-Item ...).VersionInfo` in `.github/workflows/release.yml`.
- One-shot Windows service/VDD setup & closed-lid auto-VDD recovery (L-150): added `setup-install` / `setup-uninstall` in `cmd/deskpeer-service/setup_install_windows.go` wired into `packaging/windows/installer.nsh` (single elevated UAC configuring firewall rules, `DeskPeerService`, and `DeskPeerIddDriver`), made `sessionRunner` idle quietly on empty `{}` placeholder configs until first sign-in, and added `vdd.HeadlessSession` + `headlessVDDController` in `cmd/deskpeer-agent` to auto-attach a virtual monitor on zero-monitor / stalled DXGI / first-frame timeout and cleanly restore physical topology on disconnect.
- Windows native capture color pipeline & macOS presentation color management (L-151): disabled D3D11 `VideoProcessorSetStreamAutoProcessingMode` (`vtbl[37]=0`) and set explicit full-range RGB -> BT.709 limited-range YCbCr color spaces on both `ID3D11VideoContext` (`vtbl[28]`/`vtbl[15]`) and `ID3D11VideoContext1` (`vtbl[74]`/`vtbl[70]`) in `internal/media/capture_d3d11_windows.go`, tagged BT.709 limited metadata in `encoder_d3d11_mft_windows.go` (with safe fallback) and `encoder_nvenc_windows.go`, honored `kCMFormatDescriptionExtension_FullRangeVideo` in `darwin_vt_decode_cgo.m`, and set `CAMetalLayer.colorspace = kCGColorSpaceSRGB` in `presenter_darwin_cgo.m`.
- VP9-to-AV1/HEVC/H.264 codec switch-back fix (L-152): released warm FFmpeg capture cache (`captureCache`) before entering `runNativeMediaVideoRun` in `cmd/deskpeer-agent/video_rtp_common.go` to eliminate Windows `IDXGIOutputDuplication` collisions, reset shared FEC receiver + cached track sequence state on RTP track switch-back and let `nativeDecodeWorker` recover from a stale first AU via Reset+PLI in `cmd/deskpeer/video_native_decoder.go`, and evaluated `effectiveSharpText444ForCodec` against the target codec in `cmd/deskpeer/session_controller.go`.

## 0.1.22

### 中文

- **修复**：修复 Windows 控制端在硬件解码零拷贝模式下连续打字时画面一闪一闪的问题，打字上屏与停顿切换全程平滑不闪烁。
- **修复**：修复移动端点击单机更新或一键更新全部被控端设备时一直失败的问题。

#### 技术细节

- 远控打字防闪烁与零拷贝原子切换（L-146）：在 `internal/display/presenter.go` 新增 `PrimeablePresenter.PrimeSurface` 并由 `presenter_windows.go`、`presenter_darwin.go` 与 `mock_presenter.go` 实现，恢复零拷贝显示前先将当前最新帧写入隐藏态 SwapChain/Layer 再调用 `SetVisible(true)`；在 `cmd/deskpeer/video_presenter_bridge.go` 将隐藏前的 GPU 表面位图同步（`populateFrameFromDecodedSurface` / `syncPresentedSurfaceToBitmap`）提前至 `SetVisible(false)` 之前执行；在 `cmd/deskpeer/session_ime.go` 新增零分配原子滞回保持窗口 `imeComposeHoldDuration`（2.5s），上屏立即隐藏预编辑浮条但避免词与词之间反复开关 Win32 D3D11 子 HWND。
- 移动端远程更新请求序列化修复（L-147）：在 `android/app/src/main/java/top/syngnat/deskpeer/core/net/ApiClient.kt` 的 `serializeRequestBody` 补齐 `RemoteUpdateDeviceRequest` 与 `RemoteUpdateAllRequest` 分支，修复点击单机或批量更新被控端前抛出 `unsupported request body type` 的问题，并新增 `RemoteUpdateApiSerializationTest.kt` 覆盖全部请求体 DTO 序列化。

### English

- **Fixed**: fixed screen flickering while typing continuously on Windows controllers using zero-copy hardware decoding, keeping transitions smooth during and after composition.
- **Fixed**: fixed one-click single-device and fleet-wide remote host updates always failing on Android.

#### Technical Details

- Typing flicker elimination & atomic native presenter transitions (L-146): added `PrimeablePresenter.PrimeSurface` in `internal/display/presenter.go` (implemented by `presenter_windows.go`, `presenter_darwin.go`, and `mock_presenter.go`) so hidden swapchains/layers receive the live frame before `SetVisible(true)`; moved `populateFrameFromDecodedSurface` / `syncPresentedSurfaceToBitmap` strictly ahead of `SetVisible(false)` in `cmd/deskpeer/video_presenter_bridge.go`; added a lock-free atomic `imeComposeHoldDuration` (2.5s) typing hysteresis window in `cmd/deskpeer/session_ime.go` so multi-word IME input clears the preedit pill immediately without toggling the Win32 D3D11 child HWND between words.
- Android remote-update request serialization fix (L-147): added `RemoteUpdateDeviceRequest` and `RemoteUpdateAllRequest` to `ApiClient.serializeRequestBody` in `android/app/src/main/java/top/syngnat/deskpeer/core/net/ApiClient.kt`, fixing the immediate `unsupported request body type` error on single and batch remote host updates, covered by `RemoteUpdateApiSerializationTest.kt`.

## 0.1.21

### 中文

- **修复**：修复远程控制期间即使画面静止也频繁重启编码器并跌至 0 FPS、码率骤降导致画质发糊的问题。
- **修复**：修复 Windows 控制端在使用输入法打字期间因逐帧重建显存中转纹理引发的卡顿与掉帧问题。
- **修复**：修复 Android 与 iOS 选择自动使用阿里云深圳镜像源检查或下载更新时仍报错失败的问题，开启海外代理时也能优先直连国内镜像。
- **优化**：移动端更新报错提示现按所选更新源准确区分深圳镜像、双源回退与 GitHub，并在双源均失败时同时保留两端诊断信息。

#### 技术细节

- 远控 0 FPS 风暴与画质保底（L-144）：在 `cmd/deskpeer-agent/` 为编码器运行实例引入 `videoEncoderRunGen` 代际号，在 `requestVideoReconfigure`/`requestUrgentVideoReconfigure`/`resetVideoCodecStreamState` 与 `rtpVideoLoop`/`nativeVideoLoop` 入口主动 disarm `keyframeRescueTimer`，根治旧 rescue 定时器在 500ms 后二次击杀新编码器的问题；收紧 `rtcpKeyframeRescuePLIMaxAge` 至 `2750ms` 并在 rescue 触发时刷新冷却与 `pliBurstCount`；为直连 P2P 零丢包 PLI 降码率新增 `rtcpNoLossP2PPLIFloorBps`（5 Mbps）保底，并为 >100 包关键帧默认附带 2 个 RS 校验分片；`libvpx` 仅在窄带 TURN 30fps（2–3 Mbps）启用 `-drop-threshold 20` 与 250ms VBV，60fps 或低码率改用 500ms VBV 且不丢帧；Windows `internal/media/decoder_d3d11va_windows.go` 新增 `d3d11StagingCache` 在 IME 组合态复用单个 `D3D11_USAGE_STAGING` 纹理。
- 移动端深圳镜像更新修复（L-145）：修复 `.github/workflows/release.yml` 在草稿态生成 `mobile-release.json` 时误写 `untagged-<hash>` 临时链接的问题，改为基于 `tag` 确定性合成规范 URL 并由 `internal/repoguard/workflow_contract_test.go` 守卫；Android/iOS 客户端新增 `canonicalizeReleaseUrl` 兜底归一化历史脏链接、国内镜像请求先直连再回退代理、`AUTO` 双源失败保留 `Mirror: ... | GitHub: ...` 组合诊断并让 `UpdateErrorGuide` 按 `sourceMode` 展示对应文案。

### English

- **Fixed**: fixed remote desktop sessions repeatedly restarting the encoder, stalling at 0 FPS even on static screens, and collapsing bitrate and sharpness.
- **Fixed**: fixed frame drops and stalls while typing with an IME on Windows controllers by reusing GPU staging textures during composition overlay rendering.
- **Fixed**: fixed Android and iOS update checks and downloads failing even when Auto (Shenzhen Mirror) was selected, including connecting directly to the domestic mirror when an overseas proxy is active.
- **Improved**: mobile update error diagnostics now accurately reflect Shenzhen Mirror, Auto dual-source fallback, and GitHub modes, preserving both failure reasons when fallback fails.

#### Technical Details

- Remote desktop 0 FPS storm & bitrate floor (L-144): added `videoEncoderRunGen` generation fencing in `cmd/deskpeer-agent/` and disarmed `keyframeRescueTimer` across `requestVideoReconfigure`, `requestUrgentVideoReconfigure`, `resetVideoCodecStreamState`, `rtpVideoLoop`, and `nativeVideoLoop`; tightened `rtcpKeyframeRescuePLIMaxAge` to `2750ms` and updated rescue cooldown timestamps; added `rtcpNoLossP2PPLIFloorBps` (5 Mbps) floor for zero-loss direct P2P PLI storms plus 2 RS parity shards for >100-packet keyframes; restricted `libvpx -drop-threshold 20` and 250ms VBV to narrow 30fps TURN (2–3 Mbps) while keeping 60fps and low-bitrate VP8 drop-free with 500ms VBV; added thread-safe `d3d11StagingCache` reuse in `internal/media/decoder_d3d11va_windows.go` for IME composition CPU readback.
- Mobile Shenzhen mirror update fix (L-145): fixed `.github/workflows/release.yml` to synthesize canonical tag URLs for `mobile-release.json` (guarded against `untagged-` in workflow script and `internal/repoguard/workflow_contract_test.go`); added `canonicalizeReleaseUrl` fallback on Android and iOS, direct-first with proxy-fallback routing for domestic mirror requests, combined `Mirror: ... | GitHub: ...` error reporting in `AUTO` mode, and `sourceMode`-aware `UpdateErrorGuide` messaging.

## 0.1.20

### 中文

- **优化**：远程 Agent 历史会话严格按所选 Agent 过滤，并同时支持发现 agy CLI 与客户端历史会话，工作区与历史面板新增搜索与多维筛选。
- **修复**：修复对话流与原生终端来回切换时中断正在进行会话的问题，切换视图期间保留活跃对话与终端进程，并新增显式「退出终端」按钮。
- **新增**：对话流自动发现并补全被控端 CLI 斜杠命令，支持按 Tab 补全并直接发送执行。
- **修复**：修复对话流输入一个字符后失焦的问题，并修正补全命令后的光标位置。
- **优化**：为对话流、原生终端、远程终端及工作区/历史/命令弹层补齐高对比度常驻滚动条。
- **新增**：原生终端支持 TUI 鼠标点击、拖拽与滚轮交互（如点击展开思考内容），按住 Shift 拖选可强制本地复制选中。

#### 技术细节

- 远程 Agent 历史与斜杠命令发现（L-143）：新增 `internal/agentcli/native_agy.go` 只读读取 `~/.gemini/antigravity/conversation_summaries.db` 发现 `agy` CLI（`origin="cli"`）与客户端（`origin="client"`）会话及工作区；`ListWithNativeFiltered` 与 `handleAgentHistoryList` 按 `agent_id` 过滤并均衡截断；新增 `internal/agentcli/slash_commands.go` 发现内置与自定义 CLI `/` 命令并随 catalog 下发。
- 会话保活、焦点修复与滚动条（L-143）：桌面端 N4（`cmd/deskpeer/ui_n4/session/agent_composer.go` / `agent_workspace_modal.go` / `agent_history_drawer.go`）、12T（`session_agent_view.go` / `session_agent_cockpit_12t.go`）、Android（`AgentSessionController.kt` / `N4AgentHistoryTab.kt` / `N4AgentWorkspaceTab.kt`）与 iOS（`WebRTCSessionEngine+Agent.swift` / `N4AgentHistorySection.swift` / `N4AgentWorkspaceSections.swift`）同步实现非破坏性视图切换与显式 `exitAgentPTY`；为 MyGo `TextAreaBase` 外层容器及全部动态兄弟节点添加稳定 `.Key(...)` 根治输入失焦，补全后调用 `SetTextSelection(end, end)`；在主题与列表/终端视口全面启用 `KeepScrollbars(true)` 与高对比度 `ScrollbarStyle`。
- VT TUI 鼠标追踪（L-143）：新增 `internal/terminal/mouse.go` 与 `vt.go` 解析 `?9`/`?1000`/`?1002`/`?1003`/`?1006` SGR/X10 鼠标模式，`cmd/deskpeer/uibridge/terminal_mouse.go` 与 `session_terminal_selection.go` 将鼠标点击/拖拽/滚轮转发至远端 PTY（Alt-Screen 无鼠标模式时滚轮转上下方向键，按 `Shift` 强制本地选区）。

### English

- **Improved**: remote Agent history now strictly filters by the selected Agent and discovers both agy CLI and desktop client sessions, with workspace and source filters plus search.
- **Fixed**: switching between Chat Stream and Raw CLI Terminal now preserves active turns and live terminal sessions, with an explicit Exit Terminal control.
- **Added**: Chat Stream now discovers and completes host CLI slash commands with Tab completion and direct execution.
- **Fixed**: fixed the Chat Stream input losing focus after typing one character and fixed caret placement after command completion.
- **Improved**: added permanently visible high-contrast scrollbars across Chat Stream, Raw CLI Terminal, Remote Shell, and Agent picker/history overlays.
- **Added**: added terminal TUI mouse click, drag, and wheel interaction so interactive CLI panels can be clicked directly (hold Shift to force local text selection).

#### Technical Details

- Agent history & CLI slash discovery (L-143): added read-only SQLite scanner `internal/agentcli/native_agy.go` for `~/.gemini/antigravity/conversation_summaries.db` (`cli` + `client` origins and cross-OS workspace URIs); filtered and balanced host history responses by `agent_id`; added `internal/agentcli/slash_commands.go` to surface built-in and custom CLI `/` commands in the catalog.
- Non-destructive mode switching, focus stability & scrollbars (L-143): aligned Desktop (N4 + 12T), Android, and iOS to keep running stream turns and live PTY sessions across view toggles until explicit `exitAgentPTY`/context change; added stable `.Key(...)` wrappers on dynamic siblings and the MyGo composer container plus `SetTextSelection(end, end)` after slash completion; enabled `KeepScrollbars(true)` and themed `ScrollbarStyle` across dark/light scrollable surfaces.
- Terminal TUI mouse forwarding (L-143): added DEC mouse mode tracking (`?9`/`?1000`/`?1002`/`?1003`/`?1006`) in `internal/terminal/mouse.go` and `vt.go`, wired pointer/wheel/Shift-override handling in `cmd/deskpeer/uibridge/terminal_mouse.go` and `session_terminal_selection.go`.

## 0.1.19

### 中文

- **新增**：支持在连接前查看名下每台被控端版本号与可更新状态，并提供单机更新与「一键更新全部」按钮，支持实时查看下载安装进度并在重启后自动重连。
- **新增**：桌面端、Android 与 iOS 统一上线更新下载源切换（自动推荐 / 阿里云深圳镜像 / GitHub 官方源），实时显示各节点延迟并在镜像异常时自动回退 GitHub。
- **修复**：修复桌面端远程控制时拼音输入法看不到已输入字母的问题，在远端输入框上方自绘实时拼音预编辑浮条。
- **修复**：修复控制端在 macOS 锁屏界面或密码框输入时被误判为「安全输入拦截」导致无法解锁的问题，并优化手机软键盘在 macOS 锁屏密码框下的按键投递。

#### 技术细节

- 被控端版本检测与远程一键更新（L-141）：新增 `internal/buildinfo/version.go`（与 `mygo.json`、`internal/server/server.go`、`android`、`ios` 及 `updatecache.OfficialUpdatePublicKey` 共同由 `internal/repoguard` 锁步校验）；`client.hello` 上报 `app_version` 与 `remote_update` 能力并持久化至 SQLite `devices.app_version`；服务端新增仅限账号本人触发且严禁透传 URL 的 `POST /api/v1/devices/{id}/update` 与 `/update-all` 及 `device.update.request`/`device.update.status` WS 协议；被控端强制校验 Ed25519 签名、精确大小与路径安全，支持桌面运行态经 `hostsession` IPC 委托 `mygo.Updater` 与 Windows `DeskPeerService` 无人值守原地原子升级，并自动跳过活跃远控会话；桌面端（12T/N4/Minimal）、Android（N4/经典/Minimal）与 iOS（N4/经典/Minimal）同步接入一键更新横幅、单机更新入口与实时进度胶囊。
- 远控 IME 预编辑与三端镜像测速（L-140）：桌面端在 `session_ime.go`/`session_video_scale.go` 记录 `ui.InputCompose` 拼音预编辑串并纳入 `isVideoStageOccludedAtomicOnly` 让位零拷贝子图层、在 `imeCaretRect` 上方自绘预编辑浮条；桌面/Android/iOS 统一方案 B 更新源节点列表与 TCP 延迟探测，`release.yml` 同步发布 `draft: false` 静态 `mobile-release.json` 至阿里云深圳镜像并在校验/下载失败时自动回退 GitHub。
- macOS 锁屏与密码框输入修复（L-142）：移除 `internal/input/input_darwin.go` 在 `IsSecureEventInputEnabled()` 激活时对 `key`/`text` 的前置拒绝（恢复经 `CGEventPost(kCGHIDEventTap)` 投递以解锁锁屏及密码框），并在安全输入激活期间将移动端 `text` 中的可打印 US-ASCII 字符翻译为真实 `CGKeyCode` + Shift 事件（非 ASCII 仍走 Unicode）。

### English

- **Added**: view every target host's current version and update availability before connecting, with single-host update and one-click "Update all" across Desktop, Android, and iOS plus live progress and automatic reconnect.
- **Added**: unified update download source switcher (Auto / AliCloud Shenzhen Mirror / GitHub Official) with live node latency across Desktop, Android, and iOS and automatic fallback to GitHub.
- **Fixed**: fixed invisible pinyin composition text during remote control by rendering a live IME preedit overlay above the remote input caret on Desktop.
- **Fixed**: fixed macOS lock screen and password fields being falsely blocked as "secure keyboard entry" (restoring desktop and mobile unlock input, with hardware keycode synthesis for mobile ASCII password entry).

#### Technical Details

- Remote host version tracking & one-click self-update (L-141): added `internal/buildinfo/version.go` (lockstep-enforced by `internal/repoguard` alongside `mygo.json`, `internal/server/server.go`, Android, iOS, and `updatecache.OfficialUpdatePublicKey`); `client.hello` reports `app_version` and `remote_update` capability, persisted to SQLite `devices.app_version`; added owner-only, URL-free `POST /api/v1/devices/{id}/update` and `/update-all` plus `device.update.request`/`device.update.status` WS progress events; target hosts enforce Ed25519 signature, exact byte size, and path-safe atomic installation across running Desktop (`hostsession` IPC → `mygo.Updater`) and unattended Windows `DeskPeerService` while safely skipping active sessions; wired across Desktop (12T/N4/Minimal), Android (N4/Classic/Minimal), and iOS (N4/Classic/Minimal).
- Remote IME preedit & cross-platform mirror RTT (L-140): captured `ui.InputCompose` preedit state on Desktop, wired `imeComposingAtomic` into `isVideoStageOccludedAtomicOnly` for zero-copy presenters, and rendered a caret-anchored preedit pill; shipped Proposal B update source list with TCP latency probes and automatic Shenzhen-mirror → GitHub fallback backed by static `draft: false` `mobile-release.json`.
- macOS lock-screen & password field input (L-142): stopped `internal/input/input_darwin.go` from aborting `key`/`text` injection before `CGEventPost(kCGHIDEventTap)` when `IsSecureEventInputEnabled()` is true, and translated printable US-ASCII `text` input into real hardware `CGKeyCode` + Shift events during Secure Event Input so both desktop and mobile controllers can reliably unlock locked Macs.

## 0.1.18

### 中文

- **修复**：修复 Windows 远控硬解渲染 0 FPS 与帧队列溢出后画面卡死，切换编码或分辨率时不再静默无反应。
- **修复**：硬件不支持或未协商的编码直接显示为不可点击，避免点击后立刻回弹并变灰。
- **修复**：修复使用中突然无法输入（含安全输入卡键、快甩鼠标误抢占、通道静默与仅观看状态无出口）。
- **优化**：桌面端与移动端移除无实际效果的「低延迟优先」与「编码速度」设置项，由后台自动策略接管。

#### 技术细节

- Windows 渲染与硬解（L-136）：修复 `presenter_d3d11_windows.go` 中 `VideoProcessorSetStreamColorSpace`/`VideoProcessorSetOutputColorSpace` COM 参数签名与 `void` 返回值误判，以及 `presenter.go` 的 `Nominal_Range` 位域；D3D11VA MFT 补齐 `0x200` 标志识别、异步 `STREAM_CHANGE` 排空、`Drain(ctx)`、`Reset()` 后 `NOTIFY_START_OF_STREAM` 与非 DXGI 显式报错；`ProbeNativeDecoder` 改用零重排单帧 IDR 冒烟解码并支持 Windows 多 MFT 回退及 CLSID 缓存。
- 关键帧与编码切换（L-137）：恢复 `session_video_rtp.go` IVF 溢出关键帧等待复位与限流 PLI，全量接线 `setVideoWaitingKeyframe` 与 Agent `pendingKeyframe` 延迟 `ForceIDR`/rescue；`Software` 解码模式仍允许 HEVC/H.264 硬解探测；`session_codec_policy.go` 禁用未协商编码并避免高亮已阻塞编码；所有视频设置发送失败均回滚并弹危险提示，同屏 `ControlMonitors` 保留所选分辨率，修复 `preferredVideoCodec`/`agentVideoCodecs`/`sharpText444` 锁竞争与回退 `DefaultCodec` 同步。
- 输入稳定性与清理（L-138、L-139）：输入看门狗重连改走 UI 主线程并补齐 `Control` 非 Open/发送阻塞/首包静默检测；macOS `ErrSecureInput` 放行 `KeyUp` 清理修饰键并新增三端对齐 `input_secure_input` 错误码；Agent 节流光标追踪增 `cursorTrackStale` 防误抢占；零拷贝坐标/IME 改读 `remoteFrameSize()`；12T/N4 均支持一键退出 `localViewOnly`；移除桌面与移动端「低延迟优先」「编码速度」UI（协议保留 `omitempty` 兼容）；加固 `internal/session/chunked.go` 单调 `msgID`/截断头/乱序校验。

### English

- **Fixed**: resolved Windows hardware rendering 0 FPS stalls, frame queue overflow freezes, and unresponsive codec or resolution switches.
- **Fixed**: unsupported or unnegotiated video codecs now appear disabled upfront instead of reverting and graying out after being clicked.
- **Fixed**: resolved mid-session input loss caused by secure-input stuck keys, false local mouse preemption, silent control channels, and hidden view-only state.
- **Improved**: removed ineffective Low Latency and Encoder Speed toggles across desktop and mobile UI in favor of automatic backend tuning.

#### Technical Details

- Windows D3D11 & D3D11VA (L-136): fixed `VideoProcessorSetStreamColorSpace`/`VideoProcessorSetOutputColorSpace` COM signatures and void return handling in `presenter_d3d11_windows.go`, plus `Nominal_Range` bitfields in `presenter.go`; handled `MFT_OUTPUT_STREAM_CAN_PROVIDE_SAMPLES (0x200)`, async `STREAM_CHANGE` retries, `Drain(ctx)`, `NOTIFY_START_OF_STREAM` after `Reset()`, and explicit non-DXGI surface errors; `ProbeNativeDecoder` now runs a real zero-reorder single-frame IDR smoke decode with multi-MFT fallback and verified CLSID caching.
- Keyframe recovery & codec/setting switching (L-137): restored IVF overflow keyframe reset + throttled PLI, wired `setVideoWaitingKeyframe` and Agent `pendingKeyframe` settle-expiry `ForceIDR`/rescue; allowed native-only HEVC/H.264 probe under `Software` mode; disabled unnegotiated codecs and prevented selecting blocked codecs; rolled back failed `sendVideoSettingsErr()` across codec/resolution/FPS/bitrate/4:4:4 with toast feedback; preserved resolution on same-monitor `ControlMonitors` refresh; fixed `preferredVideoCodec`/`agentVideoCodecs`/`sharpText444` locking and fallback `DefaultCodec` rollback.
- Input resilience & UI cleanup (L-138, L-139): dispatched input watchdog reconnects onto the UI thread and added Control non-Open/send-blocked/silent-from-start detection; allowed `KeyUp` under macOS Secure Input with cross-platform `input_secure_input` warnings; added `cursorTrackStale` against false local preemption; switched zero-copy pointer/IME mapping to `remoteFrameSize()`; exposed clickable `localViewOnly` exit in both 12T and N4; removed Low Latency and Encoder Speed UI controls across Desktop/Android/iOS (keeping wire `omitempty` compatibility); hardened `internal/session/chunked.go` monotonic `msgID`, truncated headers, and chunk ordering checks.

## 0.1.17

### 中文

- **修复**：剪贴板改为分片传输（大幅图片不再拖慢输入）、macOS 密码框等安全输入场景给出明确提示、解码抖动不再触发整段卡顿、仅观看模式可一键退出。

#### 技术细节

- PR #133：新增 `internal/session/chunked.go`，>48KiB 剪贴板载荷按 `[0x80|kind][msgID][total][index][len][chunk]` 分帧，接收端按 msgID 组装（8MiB 上限 + 15s TTL），发送端 2MiB 背压/5s 超时；16MiB SCTP 窗口降为兜底（L-133）。darwin `Inject` 对 key/text 先查 `IsSecureEventInputEnabled()`，命中返回 `ErrSecureInput` 并上报可读 ControlError（L-135）。`nativeDecodeQueueCap` 4→8；IVF 队列溢出只丢 P 帧不再重置关键帧门闩（L-134）。`encoderSettled()` 前的 PLI 记入 `pendingKeyframe` 并在 settle 结束后兑现（L-134）。`SessionState.ViewOnly` 计入 `localViewOnly`，View only 胶囊可点击 `ClearLocalViewOnly` 恢复输入（L-135）。

### English

- **Fixed**: clipboard payloads are chunked (large screenshots no longer stall input), macOS secure-input blocks are reported, short decoder jitter no longer freezes the stream, and view-only can be exited with one click.

#### Technical Details

- PR #133: new `internal/session/chunked.go` splits >48KiB clipboard payloads into `[0x80|kind][msgID][total][index][len][chunk]` frames reassembled by msgID (8MiB cap, 15s TTL) with 2MiB send backpressure; the 16MiB SCTP window is now only a backstop (L-133). darwin `Inject` checks `IsSecureEventInputEnabled()` for key/text and reports `ErrSecureInput` (L-135). `nativeDecodeQueueCap` 4→8 and IVF queue overflow drops only P-frames without resetting the keyframe latch (L-134). A PLI received during `encoderSettled()` is stored in `pendingKeyframe` and served after settle (L-134). `SessionState.ViewOnly` includes `localViewOnly`, and the View only chip clears it on click (L-135).

## 0.1.16

### 中文

- **修复**：修复输入与画面同时卡死的多个根因（剪贴板大图掲死数据通道、输入闸门卡键、控制通道半死），并修复静止画面被误报为 0 fps。

#### 技术细节

- PR #131：剪贴板单条消息 8MiB 超过 pion SCTP 默认 1MiB 接收窗口（全 association 共享）会掲死 Input+Control 而视频照常——`peer.go` 显式设置 16MiB 接收窗口（L-131）；输入闸门关闭时 `up` 永远放行并一次性 `releaseHeldInputState`（injector.Reset + releaseGamepads），消除跨会话残留修饰键（L-132）；相对鼠标注入后刷新本机抢占基线；IME `TextCaret` 从写死 (0,0) 改为跟随远程光标（L-128）；Control 通道新增 ping/pong 心跳，25s 无 pong 且收到过 pong 才重连（不误杀旧 agent），重连 60s 退避最多 3 次；软件编码器 PLI 风暴冷却期内 3s 关键帧救援重启（L-130）；0fps 判定区分 idle/stalled（等待关键帧 ≥2s 或真静默 ≥10s 才报 stalled，后台 tab 不报）；诊断报告新增 Video Stream 与通道状态；macOS agent 日志落盘 `~/Library/Logs/DeskPeer/agent.log`。

### English

- **Fixed**: fixed several causes of dead keyboard/mouse while video keeps playing (oversized clipboard payloads wedging SCTP, stuck modifier keys, half-dead control channel) and false 0 fps on static screens.

#### Technical Details

- PR #131: clipboard's 8 MiB single message exceeded pion SCTP's 1 MiB shared receive window, wedging Input+Control while RTP video kept flowing — `peer.go` now sets a 16 MiB receive window (L-131); release events always pass a closing input gate and the held state is reset once (L-132); relative-mouse injection refreshes the local-preempt baseline; IME `TextCaret` follows the remote cursor instead of (0,0) (L-128); Control channel gained ping/pong with a 25 s pong deadline only after a pong was ever seen (old agents are not killed), retrying up to 3 times with 60 s backoff; software-encoder PLI-storm cooldown now arms a 3 s keyframe rescue restart (L-130); 0 fps distinguishes idle from stalled (keyframe wait ≥2 s or silence ≥10 s, background tabs excluded); diagnostics show Video Stream and channel state; macOS agent logs to `~/Library/Logs/DeskPeer/agent.log`.

## 0.1.15

### 中文

- **修复**：修复「画面还在但键盘鼠标输入全部失效」的问题——输入通道新增看门狗，10 秒内未就绪或持续阻塞时自动重连一次。

#### 技术细节

- PR #129：controller 新增 `runInputChannelWatchdog`（`cmd/deskpeer/session_input_watchdog.go`，`bindChannels` 启动），监控 input DataChannel 10 秒未打开或 `BufferedAmount` 超过 8MiB 持续 10 秒且媒体正常时，自动重试会话一次；agent `input_queue.go` 工作循环加 recover，防止单次 panic 中断队列；新增 `session_input_watchdog_test.go`；经验条目 L-127。

### English

- **Fixed**: fixed lost keyboard and mouse input while video keeps playing — an input-channel watchdog now reconnects the session once when the channel stalls for 10 seconds.

#### Technical Details

- PR #129: controller `runInputChannelWatchdog` (`cmd/deskpeer/session_input_watchdog.go`, started from `bindChannels`) retries the session once when the input DataChannel is not open for 10s or `BufferedAmount` stays above 8MiB for 10s while media is healthy; agent `input_queue.go` run loop now recovers from panics; added `session_input_watchdog_test.go`; lesson L-127.

## 0.1.14

### 中文

- **修复**：修复 Windows 控制 macOS 时选择 AV1 编码会闪退的问题——D3D11 VideoProcessor 的调用顺序调整为先设置输出/流矩形、再设置色彩空间、最后执行 Blit，避免部分显卡驱动在该路径上访问违规。

#### 技术细节

- PR #126：`videoProcessorBlitLocked` 内 vtable 调用顺序固定为 13(输出目标矩形) → 14(输出背景色) → 30(流源矩形) → 31(流目标矩形) → 28(流色彩空间) → 15(输出色彩空间) → 53(Blt)；槽位判零守卫与 HRESULT 检查保留，失败走 CPU 回退；经验条目 L-126。临时规避：环境变量 `DESKPEER_DISPLAY_NATIVE=0`。

### English

- **Fixed**: fixed a crash on Windows when controlling macOS with AV1 selected — D3D11 VideoProcessor calls are now ordered rects first, then color spaces, then Blt, avoiding an access violation in some GPU drivers.

#### Technical Details

- PR #126: `videoProcessorBlitLocked` vtable call order is now 13 (output target rect) → 14 (output background) → 30 (stream source rect) → 31 (stream dest rect) → 28 (stream color space) → 15 (output color space) → 53 (Blt); null-slot guards and HRESULT checks kept, failures fall back to the CPU path; lesson L-126. Workaround if still crashing: set `DESKPEER_DISPLAY_NATIVE=0`.

## 0.1.13

### 中文

- **修复**：修复 Windows 控制 macOS 时会话每隔几分钟被意外断开的问题——信令连接瞬时抖动不再立即结束健康的 P2P 会话（服务端 60 秒宽限期，媒体仍连通时延迟到真实连接失败再断开）。
- **修复**：修正 Windows GPU 直出路径的色彩空间取值（输入 BT.709 limited、输出全范围 RGB），并加固相关调用，避免部分 Windows 机器远控时闪退。
- **优化**：全端主题组件化落地：桌面、Android、iOS 共用一套语义主题与共享组件，多主题预置统一由 token 生成。
- **运维**：下载镜像同步改为并行多流上传并支持断点续传，修复 CI 向国内镜像机同步时卡死超时的问题。

#### 技术细节

- PR #122：信令服务端 `hub.remove` 改为 60s orphan 宽限期（宽限内重连即恢复、到期才以 `SessionEndReasonSignalingDropped` 通知对端）；Agent 与桌面控制端在 WebRTC 仍连通时 defer 该结束信号，交给 ICE 失败处理；守卫测试 `hub_grace_test.go` / `session_grace_test.go` / `session_signaling_grace_test.go`；经验条目 L-124。
- PR #124：按 d3d11.h 位域修正色彩空间常量（输入 `0x4` = BT.709 + 16_235 limited，输出 `0x10` = RGB 全范围 0_255），`vtbl[28]/vtbl[15]` 增加空槽位守卫和 HRESULT 检查；守卫测试断言位域值。
- PR #123：镜像同步脚本上传改为 `xargs -P` 按文件并行多流（`--whole-file --partial --inplace` 可续传）；经验条目 L-125。
- PR #121：主题组件化全端落地（`styles.ThemeStyle` 语义接口、多预置 token、三端共享组件 kit、页面迁移）；双方 LESSONS 编号冲突已合并解决（本侧条目顺延为 L-114..L-123）。

### English

- **Fixed**: sessions no longer drop a few minutes after connecting when the signaling WebSocket blips — the server now allows a 60-second grace window and both ends defer to real ICE failure while the P2P media is still healthy.
- **Fixed**: corrected the color-space values on the Windows GPU direct-present path (BT.709 limited input, full-range RGB output) and hardened the related calls to avoid crashes when remotely controlling on some Windows machines.
- **Improved**: theme componentization landed across desktop, Android and iOS — one semantic theme interface plus a shared component kit, with multi-preset tokens generated from a single source.
- **Ops**: the download-mirror sync now uploads in parallel streams with resume support, fixing CI syncs to the China mirror hanging until timeout.

#### Technical Details

- PR #122: the signaling server's hub now keeps sessions for a 60s orphan grace window on WebSocket drop (reconnect revives; expiry notifies the peer with `SessionEndReasonSignalingDropped`); the agent and desktop controller defer that end signal while WebRTC is still connected and let ICE failure decide; guard tests in `hub_grace_test.go` / `session_grace_test.go` / `session_signaling_grace_test.go`; lesson L-124.
- PR #124: color-space constants fixed to the d3d11.h bit layout (input `0x4` = BT.709 + 16_235 limited, output `0x10` = full-range RGB 0_255), with null-slot guards and HRESULT checks on the two vtable calls; guard test asserts the bit values.
- PR #123: mirror sync script uploads per-file in parallel (`xargs -P`) with `--whole-file --partial --inplace` resume; lesson L-125.
- PR #121: theme componentization across all platforms (`styles.ThemeStyle`, multi-preset tokens, shared component kit on desktop/Android/iOS, page migrations); LESSONS numbering conflict with main resolved by renumbering to L-114..L-123.

## 0.1.12

### 中文

- **修复**：修复 Windows 控制 macOS 时，AV1 / HEVC / H.264 硬件编码画面整体发灰的问题。GPU 直出路径现在正确标注 BT.709 色彩空间，与 VP9 / VP8 软解路径亮度一致。

#### 技术细节

- PR #119：Windows D3D11 `VideoProcessorBlt` 之前未设置输入/输出色彩空间，VideoProcessor 默认按 BT.601 解码 BT.709 NV12 导致画面发灰；现在 blit 前显式设置 stream 色彩空间为 BT.709 limited、输出为 BT.709 RGB full（vtable 槽位 28/15），并新增源码级守卫测试。

### English

- **Fixed**: Fixed the grey picture when controlling macOS from Windows with AV1 / HEVC / H.264 hardware encoding; the GPU direct path now uses the correct BT.709 color space.

#### Technical Details

- PR #119: the Windows D3D11 `VideoProcessorBlt` path never set input/output color spaces, so the processor assumed BT.601 for BT.709 NV12 input and rendered grey; it now sets the stream color space to BT.709 limited and the output to BT.709 RGB full (vtable slots 28/15) with source-level guard tests.


## 0.1.11

### 中文

- **修复**：修复 P2P 直连高码率下画面卡死在 0 FPS 的问题：单个关键帧丢包会触发持续的关键帧请求风暴，最终画面完全冻结；现在等待关键帧时给迟到补包更宽的重排窗口，码率降档也会真正生效。
- **优化**：远程呈现路径去掉了每帧的额外内存分配与锁竞争，高刷屏下操控更跟手、卡顿更少。
- **优化**：重连与首次连接不再被串行网络探测拖住，断线重连后出画面更快。

#### 技术细节

- PR #114：PLI 风暴跳过重启的分支在冷却到期时补发编码器重配置，让码率降档真正落地（尾部合并，L-104）；控制端等待关键帧时放宽重排窗口，gap 只在进入等待态时触发一次 PLI。新增 L-111。
- PR #115：分段计时改固定环形缓冲（稳态零分配）；遮挡判定热路径只读原子镜像；wire pacer 在 P2P 无限速路径零锁零分配，限速路径定时器进池复用；包池批量回收；拥塞时只丢可合并的纯鼠标移动。新增 L-112。
- PR #116：遮挡判定拆为原子实时部分 + UI 线程每帧刷新的缓存，消除视频协程读 UI 字段的数据竞争；FEC 接收环与 Y4M 解析改为零分配；pending 与缩放缓存改原子镜像；会话关闭停掉所有延迟定时器；NAT 探测与信令并发。新增 L-113。

### English

- **Fixed**: Fixed the remote screen freezing at 0 FPS on high-bitrate P2P links after a lost keyframe packet; keyframe recovery and storm bitrate downgrades now work.
- **Improved**: Removed per-frame allocations and lock contention from the video present path, so control feels smoother on high-refresh-rate displays.
- **Improved**: Reconnects and first connections are no longer blocked by a serial network probe, so the picture appears faster after a reconnect.

#### Technical Details

- PR #114: the PLI-storm skip branch schedules a trailing encoder reconfigure when the cooldown expires so the computed bitrate downgrade is applied (trailing merge, L-104); the controller widens its reorder window while waiting for a keyframe and fires a gap PLI only on entering the waiting state. Added L-111.
- PR #115: stage timing uses a fixed ring buffer (zero steady-state allocations); the occlusion hot path reads only atomic mirrors; the wire pacer is lock-free on uncapped P2P and reuses pooled sleep timers with an atomic max-seq CAS on capped paths; the packet pool gained batched acquire/release; congested input drops only coalescable bare pointer moves. Added L-112.
- PR #116: the occlusion verdict is split into a live all-atomic part plus a per-redraw UI-thread cache, removing a data race where the video goroutine read UI-written booleans; FEC ring and Y4M parsing are zero-alloc; pending and display-scale caches are atomic; session close stops all pending timers; the NAT probe runs concurrently with signaling. Added L-113.



## 0.1.10

### 中文

- **修复**：修复打开诊断抽屉就掉到 0 FPS 的问题。抽屉是视频舞台的兄弟节点、并不遮挡画面，却被当成遮挡而关闭了 GPU 直通，帧改走约 26 ms 的 UI 线程上传路径。
- **新增**：诊断抽屉新增「链路分段耗时」，按帧显示到达→解码、解码→排队、排队→上屏三段的均值与 p95，可直接定位卡顿发生在哪一环。
- **新增**：显示设置新增「低延迟优先」开关（默认关闭），开启后画面一变就立即送编码器、缩短乱序等待、队列过半帧即刻上屏。

#### 技术细节

- `isVideoStageOccluded` 移除 `diagnosticsOpen`；新增 `nativePresentPathAvailable` 与 `UIThreadOnly` 标注，避免把回退路径的数据当成健康基线。
- 新增 `videoPipelineTimings`（EMA + 60 样本 p95），打点于 `writeFrame` / `queueVideoFrame` / `stageVideoFrame` / `commitPendingVideoFrame`。
- 协议新增 `video.settings.low_latency`；P1 采集 `interval/3` 下限、P2 健康 P2P 重排 `1.2*rtt+max(6ms,3*jitter)`、P3 播放半间隔上屏，默认路径保持不变。

### English

- **Fixed**: Fixed 0 FPS when the diagnostics drawer opened. The drawer does not cover the video stage, yet it was treated as occlusion and disabled GPU direct present, falling back to a ~26 ms UI-thread upload path.
- **Added**: The diagnostics drawer now shows per-stage pipeline latency (arrive to decode, decode to stage, stage to display) as mean and p95, so a stall can be located to one hop.
- **Added**: A "Latency priority" toggle in display settings (off by default) that sends frames as soon as they change, shortens the reorder wait, and presents queued frames at half an interval.

#### Technical notes

- `isVideoStageOccluded` no longer treats the diagnostics drawer as an occluder; `nativePresentPathAvailable` and `UIThreadOnly` label fallback samples so they are never read as the healthy baseline.
- `videoPipelineTimings` (EMA plus a 60-sample p95) is marked in `writeFrame`, `queueVideoFrame`, `stageVideoFrame`, and `commitPendingVideoFrame`.
- The wire adds `video.settings.low_latency`; P1 capture gates on `interval/3`, P2 uses `1.2*rtt+max(6ms,3*jitter)` on healthy P2P, and P3 presents at half an interval. Default behavior is unchanged.

## 0.1.9

### 中文

- **修复**：修复 120 fps 会话在 100 Hz 显示器上解码输入队列溢出、反复等待关键帧导致的 0 FPS 停顿；请求帧率会按本机显示器刷新率收敛，解码输入队列由 24 帧扩到 60 帧。
- **修复**：修复切换 HEVC / H.264 / VP9 / VP8 时请求被降级回当前 SDP 中的 AV1、点击无反应的问题；现在按远端 agent 支持的编码下发并重新协商。
- **优化**：FPS tooltip 会显示当前 TURN 节点上限，并说明实际帧率受本机显示器刷新率限制。

#### 技术细节

- `ControlVideo` 发送前用 `clampFPSForLocalDisplay` 将 FPS 收敛到主显示器刷新率；UI 仍保留用户选择。
- `currentVideoCodecPreference` 不再把显式选择降级到当前 SDP；`codecUnavailableReason` 只按本机/agent 能力禁用。
- `videoIVFFrameQueueCap` 24 → 60，吸收 120 fps 突发并减少“等关键帧”停顿。

### English

- **Fixed**: Fixed 0 FPS stalls on 120 fps sessions over a 100 Hz display: the decoder queue overflowed and waited for keyframes. Requested FPS is now clamped to the display refresh and the queue grew from 24 to 60 frames.
- **Fixed**: Fixed HEVC / H.264 / VP9 / VP8 switches being downgraded to the currently negotiated AV1, so the codec buttons looked unresponsive. The explicit choice is now sent to the host for renegotiation.
- **Improved**: The FPS tooltip now shows the active TURN node cap and notes that presented FPS is limited by the local display refresh rate.

## 0.1.8

### 中文

- **修复**：修复 AV1 软件编码下画面突然掉到 0 FPS 且长期不恢复的问题，现在补帧失败不会再反复重启编码器。
- **修复**：修复自适应码率调整时可能把画面卡死在 0 FPS 的问题（内部锁重入导致采集/发送停顿）。
- **修复**：收敛关键帧码率尖峰，大幅降低刷新关键帧时的瞬时冲击与连锁花屏。
- **新增**：手机端远控工具栏新增旋转锁定按钮，旋转后可锁定当前方向，不再被传感器反复翻转。
- **新增**：手机端轻触远端输入框即自动弹出本机输入法，无需先切换到键盘模式。
- **优化**：桌面端不可用的编码与解码选项不再淡到几乎看不见，并收敛冗余的灰色说明文案。
- **新增**：新增阿里云深圳下载镜像，更新与安装包优先从镜像下载，镜像不可用时自动回退 GitHub，可在设置中切换下载源。

#### 技术细节

- AV1 软编（libsvtav1）在 PLI 风暴下每 20 秒最多重启一次，其余情况改为降码率并由周期 GOP 恢复；SVT-AV1 的 max-intra-bitrate-pct 由 800 下调到 300，避免 24 Mbps 档位关键帧瞬时冲到约 192 Mbps。
- 自适应码率（ABR）状态更新与「触发编码器重配」彻底拆到临界区之外：`adjustVideoBitrate` 不再在持有 `bitrateMu` 时回调会重入同一把锁的路径，避免 RTCP 读取与 RTP 发送永久停摆；新增带 5s 超时的死锁回归测试。
- 软件编码器的码率变更改为「尾部合并」：冷却窗口内连续降档只触发一次重配，且在冷却到期时必定补发，避免 34 秒内重启 6 次而又不会把码率永久停在旧值。
- 桌面端新增「下载源」设置（自动 / 镜像 / GitHub）：`internal/updatecache` 对 `github.com/Syngnat/deskpeer[-updates]` 的 manifest 与资源 URL 只做主机改写，镜像 404／超时／TLS 失败自动回退；镜像为 `https://<mirror-host>:8443`（公网 IP 证书，路径与 GitHub 同构），由 `deploy/mirror/sync-deskpeer-mirror.sh` 同步并只保留最新 2 个版本（宿主机 40 GB 且 GoNavi 共用）。
- 新增 cursor.shape 推送（被控端不再仅在隐藏光标时同步），手机端据此在远端文本光标出现时自动拉起 IME；旋转锁定在 Android 使用 SCREEN_ORIENTATION_LOCKED，iOS 将 supportedInterfaceOrientations 收窄到当前轴。

### English

- **Fixed**: Fixed AV1 software-encoded sessions dropping to a permanent 0 FPS instead of recovering from a lost keyframe.
- **Fixed**: Fixed adaptive bitrate updates being able to freeze the picture at 0 FPS (an internal lock re-entry stalled capture and sending).
- **Fixed**: Capped the AV1 keyframe bitrate burst so refreshing a keyframe no longer spikes the link or cascades artefacts.
- **New**: Added a rotation-lock button to the mobile remote tool rail, so a session stays in the orientation you chose after rotating.
- **New**: Tapping a remote text field on mobile now raises the local keyboard immediately instead of requiring keyboard mode first.
- **Improved**: Unavailable codec and decoder options are no longer faded almost invisible, and redundant grey explanation lines were collapsed.
- **New**: Downloads and updates now come from the Alibaba ShenZhen mirror first and fall back to GitHub automatically, with a Download source switch in Settings.

#### Technical Details

- A software AV1 encoder now restarts at most once per 20-second window; further PLI storms only step the bitrate down and recover through the periodic GOP. SVT-AV1's max-intra-bitrate-pct drops from 800 to 300 so a 24 Mbps tier keyframe no longer bursts to ~192 Mbps.
- Added a cursor.shape push that the host now always sends (not only when the cursor is hidden); the mobile client uses it to raise the IME over remote text fields. Rotation lock maps to SCREEN_ORIENTATION_LOCKED on Android and to a narrowed supportedInterfaceOrientations mask on iOS.

## 0.1.7

### 中文

- **优化**：移除冗余的「自动编码」与「自动硬软解」模式，远程会话默认采用高画质 AV1 编码与显卡硬件解码；当某项编码、硬件解码或 4:4:4 文字锐利在当前设备上不可用时不再隐藏消失，统一保留置灰并清晰提示原因。
- **修复**：修复 Windows 控制端无法识别系统原生硬件解码器的问题，全面解锁 Windows 显卡硬件解码与零拷贝画面直出，大幅降低 CPU 占用。
- **修复**：修复 Windows 跨网 P2P 直连控制 Mac 时刚进入会话容易卡在 0 FPS 的问题，以及 4K 高分辨率在 P2P 模式下掉帧至十几帧、性能吃紧卡顿的问题。
- **优化**：为 macOS 被控端原生硬件编码接入零拷贝屏幕采集，并在缩小窗口观看 4K 等超高清软件解码画面时自动预缩放，显著提升高分屏流畅度。

### English

- **Improved**: Removed redundant Auto codec and Auto decoder modes so sessions default directly to high-quality AV1 and GPU hardware decoding, keeping unsupported options grayed out with a clear reason instead of hiding them.
- **Fixed**: Fixed Windows failing to detect system native hardware video decoders, unlocking GPU hardware decoding and direct zero-copy display output with much lower CPU usage.
- **Fixed**: Fixed cross-network P2P sessions from Windows to Mac stalling at 0 FPS on connect, and resolved severe frame drops to ~13 FPS with high CPU load when streaming 4K over P2P.
- **Improved**: Added zero-copy screen capture for macOS hardware encoding and automatic downscaling when viewing 4K software-decoded streams in smaller windows for smoother high-resolution control.

## 0.1.6

### 中文

- **新增**：支持主控端与被控端之间直接拖拽文件/文件夹，以及跨端按需复制粘贴文件，并覆盖远控画面、双栏文件管理与受控悬浮窗。
- **新增**：新增「极简」主题并在桌面端、Android 与 iOS 全面支持浅深配色与账号跨端同步，桌面端同时支持从设备菜单快速发起仅观看模式。
- **优化**：大幅降低远程桌面端到端延迟并提升鼠标跟手性，支持控制 macOS 时同步本地硬件光标，缩短硬件编解码与画面呈帧等待，同时优化全屏胶囊拉手与 120 FPS 帧率稳定性。
- **修复**：修复 Windows 之间远程控制偶发显示 0 FPS 或画面重绘卡住的问题，并消除后台节能限频与双同步等待导致的 120 FPS 掉帧波动。

### English

- **New**: Added bidirectional file and folder drag-and-drop plus on-demand cross-device file copy and paste across the remote desktop view, dual-pane file manager, and host overlay.
- **New**: Added the Minimal theme with light and dark palettes synced across desktop, Android, and iOS, plus quick View-Only session launch from the desktop device menu.
- **Improved**: Reduced remote control latency and improved mouse responsiveness with synced local cursors on macOS hosts, lower-latency hardware video delivery, refined fullscreen capsule controls, and smoother 120 FPS pacing.
- **Fixed**: Fixed Windows-to-Windows sessions occasionally showing 0 FPS or stalling redraws, and resolved 120 FPS drops caused by background power throttling and double VSync waits.

## 0.1.5

### 中文

- **修复**：修复 macOS 与 Windows 桌面端在原生硬件解码直出模式下远控画面黑屏不可见的问题，同时保持窗口按钮与键鼠操控正常响应。
- **修复**：修复 macOS 主窗口与远控会话窗口在全屏状态下关闭或最小化到托盘后残留黑色空白全屏空间的问题，并同步复位全屏顶栏状态。

### English

- **Fixed**: Fixed remote desktop video staying black on macOS and Windows when hardware direct presentation is active, while keeping window controls and mouse input responsive.
- **Fixed**: Fixed closing or minimizing a fullscreen window to the tray on macOS leaving an empty black fullscreen space behind, and properly reset fullscreen top bar state.

## 0.1.4

### 中文

- **优化**：为桌面端、Android 与 iOS 三端的 12T 主题全面补齐弹簧过渡与微交互动效，涵盖导航与分段滑块、胶囊开关、弹窗抽屉及实时诊断数字滚动，并完整兼容系统减少动态效果设置。
- **修复**：统一桌面端 N4 与 12T 主题的诊断报告复制内容与按钮文案，N4 现可一键复制完整诊断报告，同时修复清晰度提示变化时偶发无法点击复制按钮的问题。

### English

- **Improved**: Added fluid spring transitions and tactile micro-interactions to the 12T theme across desktop, Android, and iOS, covering tabs, toggles, drawers, dialogs, and telemetry rolls with Reduce Motion support.
- **Fixed**: Unified the session diagnostics report copy output and button label across desktop N4 and 12T themes, and fixed an issue where N4 diagnostics drawer clicks could be missed when the clarity hint appeared.

## 0.1.3

### 中文

- **新增**：新增桌面端外部设备长期授权与设备列表管理，支持按会话单独开关「断开自动锁屏」，并重做首次登录与新手引导流程。
- **优化**：优化桌面端全屏远控悬浮顶栏与可拖拽侧边把手交互，精简工具栏按钮并保持双主题一致体验。
- **修复**：优化双显卡笔记本高分屏 120 FPS 硬编通路并消除冗余整帧内存拷贝，彻底解决 2K 120 FPS 掉帧不稳、偶发 0 FPS 卡顿以及操作跟手延迟的问题，同时保留高清文字画质与流畅硬件编解码。
- **修复**：修复手机控制 Windows 锁屏或熄屏时持续无画面的问题，自动唤醒熄屏显示并等待安全桌面恢复，避免误触发编码器切换导致卡死。
- **修复**：修复安卓远控在 Windows 锁屏输入密码后输入法候选栏滞留导致点击重复上屏的问题，并在软键盘栏新增「直输/密码」快捷切换模式。
- **修复**：修复 Windows 托盘点击退出 DeskPeer 后后台被控服务或残留进程未退干净、手机仍可继续发起远程控制的问题，并在安装系统服务时提供「仅退出界面」与「完全退出并停止后台服务」选项。

### English

- **New**: Added persistent external-device authorization management, per-session auto-lock-on-disconnect toggles, and a redesigned first-run onboarding guide on desktop.
- **Improved**: Refined the desktop fullscreen floating top bar and draggable edge handle with cleaner controls across both themes.
- **Fixed**: Streamlined dual-GPU high-refresh hardware encoding and eliminated redundant per-frame copies, fixing 2K 120 FPS frame drops, 0 FPS stalls, and input lag while keeping crisp 4:4:4 text.
- **Fixed**: Resolved blank video when controlling a locked or display-off Windows PC from mobile by actively waking the display during recovery and deferring premature codec fallbacks.
- **Fixed**: Fixed Android IME candidate suggestions lingering after lock-screen password entry (which caused duplicate characters on tap) and added a quick Direct/Password toggle in the keyboard bar.
- **Fixed**: Fixed Windows tray quit leaving the background remote-control service or orphaned host process running so remote connections could still start after exiting DeskPeer.

## 0.1.2

### 中文

- **修复**：彻底修复 P2P 直连下持续丢包与 120 FPS 等各档位帧率不稳、骤降的问题，恢复高刷发送节拍与缓冲余量，消除高频关键帧突发与多余前向纠错发包风暴。
- **新增**：手机端（Android 与 iOS）远控会话默认开启自动旋转屏幕，进入会话后可根据手机握持方向自动切换横屏与竖屏，同时保留一键手动旋屏并在手势设置中提供自动旋转开关。
- **优化**：优化桌面端「我的设备」正方形卡片网格、设备别名保存与多网卡唤醒地址自动/手动配置，清理冗余接入按钮并降低接收端高频数据包锁竞争。

### English

- **Fixed**: Resolved continuous P2P packet loss and unstable or plummeting framerates (including 120 FPS) by restoring high-refresh pacing headroom, gating zero-loss parity overhead, and preventing rapid keyframe burst storms.
- **New**: Enabled automatic screen rotation by default in mobile remote sessions on Android and iOS so sessions seamlessly follow portrait or landscape orientation on entry, with manual rotate and an Auto-rotate toggle in Gestures.
- **Improved**: Refined the desktop My Devices square-grid layout, device alias editing, and multi-NIC Wake-on-LAN MAC configuration while cutting receiver lock contention on high-framerate streams.

## 0.1.1

### 中文

- **修复**：彻底解决 Windows 控制 macOS 在公网抖动下退回软件解码、帧率跌至 1 FPS 且反复重启编码器的问题，恢复硬件解码探测、抖动感知重组与拥塞降码率自愈。
- **修复**：修复手机控制已锁屏 Mac 时无法出画面、一直卡在连接中的问题，锁屏状态下现可正常采集并显示解锁界面。
- **修复**：修复 Windows 结束远控并锁屏后，再次解锁时隐私幕布未销毁导致本地桌面黑屏遮挡的问题，并彻底加固幕布生命周期自愈机制。
- **修复**：修复手机控制 Windows 出现 60 FPS 纯黑画面的问题，消除硬件采集首帧空黑屏与编码上传异常，并在首帧视频到达前不再误显远端帧率。
- **优化**：升级高帧率抗丢包前向纠错缓冲与快速关键帧恢复机制，减少大画面下的花屏、定格与突发卡顿，提升跨端远控稳定性。

### English

- **Fixed**: Resolved severe 1 FPS lag and repeated encoder restarts when controlling macOS from Windows over jittery networks by restoring hardware decode probing, jitter-aware packet reassembly, and congestion bitrate recovery.
- **Fixed**: Fixed Android sessions getting stuck while connecting to a locked Mac so the macOS lock screen streams reliably until unlocked.
- **Fixed**: Fixed a Windows black-screen overlay left behind after ending a remote session and unlocking the PC by hardening privacy curtain lifecycle cleanup and stale-window self-destruction.
- **Fixed**: Fixed 60 FPS solid black video when controlling Windows hosts from mobile by eliminating blank pre-present hardware frames, fixing native surface uploads, and hiding FPS readouts until the first video frame arrives.
- **Improved**: Upgraded high-framerate forward error correction buffering and rapid keyframe recovery to reduce macroblocking, stalls, and burst stutter across all platforms.

## 0.1.0

### 中文

- **新增**：全新进程内零拷贝原生硬件编解码与直出显示引擎，支持系统原生 HEVC（含 4:4:4 清晰文字）、H.264 与硬件 AV1 加速，并保持内置免专利编解码体积精简。
- **新增**：桌面端新增 GPU 锐化缩放着色器，全面放行 4K 60/90/120 FPS 与全端 2K/4K 清晰度档位，显著改善非 1:1 窗口及 macOS 缩放高分屏下的文字清晰度。
- **新增**：新增电竞级低延迟能力，包括自适应前向纠错抗轻度丢包、相对鼠标锁定模式（Ctrl+Alt+G / ESC）以及 125 Hz 虚拟游戏手柄透传。
- **新增**：远程 AI 助手全面升级为掌上本地 AI 驾驶舱，支持图片与文件附件上传、粘贴截图、圈画标注、语音输入、实时代码差异与单轮回滚、后台多任务看板及多助手交接审查。
- **优化**：重构采集与播放稳帧节拍，修复 30/60/90/120 FPS 掉帧抖动，放大桌面被控端侧边悬浮窗并全面同步浅深色与主题风格，同时适配新版本地 AI 命令行工具。

### English

- **New**: Introduced an in-process zero-copy native hardware media and direct-to-display engine supporting OS-native HEVC (including 4:4:4 Sharp Text), H.264, and hardware AV1 while keeping bundled binaries lean and royalty-free.
- **New**: Added a desktop GPU sharp-scaling shader and unlocked 4K at 60/90/120 FPS alongside 2K/4K mobile presets for crisp text on scaled windows and macOS HiDPI displays.
- **New**: Added esports-grade remote gaming capabilities, including adaptive forward error correction for minor packet loss, relative mouse lock (Ctrl+Alt+G / ESC), and 125 Hz virtual gamepad passthrough.
- **New**: Upgraded Remote AI Agent into a local AI cockpit with image/file uploads, clipboard paste, mobile annotation and voice input, live diff, turn rollback, background tasks, and cross-review.
- **Improved**: Reworked capture and playout pacing for rock-steady 30/60/90/120 FPS delivery, refreshed the host floating dock to follow Light/Dark themes clearly, and adapted to newer local AI CLI releases.

## 0.0.71

### 中文

- **修复**：彻底修复桌面端移动鼠标时触发高频整窗重绘导致的严重掉帧、悬停高亮延迟与画面不跟手问题，恢复纯视频帧驱动渲染。
- **修复**：收紧被控端编码输出队列并优化高分辨率编码参数与硬件 AV1 探测阈值，显著降低端到端操作与画面响应延迟。
- **修复**：修复开启「清晰文字 4:4:4」后手动切换 AV1 或 VP8 仍被强制切回 VP9 的问题，菜单开关状态现与实际生效编解码保持一致。
- **修复**：统一桌面端诊断面板的渲染帧率与解码帧率统计口径，消除显示帧率高于解码帧率的读数偏差。
- **优化**：改进中继链路发送限速策略，仅在拥塞时丢弃多余重传包，不再静默丢弃主视频帧，提升弱网下画面连续性。

### English

- **Fixed**: Eliminated severe desktop frame drops, hover highlight lag, and sluggish pointer response caused by high-refresh mouse motion triggering full-window redraws; video repaints are strictly frame-driven again.
- **Fixed**: Tightened host output queue depth and fixed high-resolution VP9 4:4:4, software AV1, and hardware AV1 probe settings to cut end-to-end visual latency.
- **Fixed**: Manual AV1 or VP8 codec selection is no longer overridden back to VP9 when Sharp Text 4:4:4 is enabled, and the menu toggle now reflects the actual active mode.
- **Fixed**: Unified desktop Presented and Decoded FPS diagnostics into a single measurement window to prevent mismatched FPS readings.
- **Improved**: Relay pacing now drops only excess retransmission packets under congestion instead of silently dropping primary video frames.

## 0.0.70

### 中文

- **新增**：桌面端全屏远控支持一键「隐藏顶栏」进入无边满屏，并通过顶部常驻展开把手、顶边悬停与快捷键确保随时可恢复或退出。
- **新增**：手机端虚拟鼠标面板底部新增一体化「指针滑动控制区」，支持单指滑动移动指针、轻点左键及多指按住拖拽。
- **优化**：开启手机虚拟指针模式后，自动隐藏左侧黑边按住左/右键并隐藏 Windows / macOS / Linux 被控端系统光标，彻底消除双指针重叠。
- **优化**：第二轮全链路音视频清晰度与丝滑度升级，显著缩短画质重配切换耗时，降低桌面端高帧率渲染占用，并提升 Android 与 iOS 高刷及缩放画面锐度。
- **修复**：修复桌面端最小化误触发画质回退、Android 软件解码黑屏、iOS 短暂切后台后硬解失效及弱网突发卡顿等问题。

### English

- **New**: Desktop fullscreen sessions can now hide the top tab bar and toolbar for edge-to-edge viewing, with a persistent top grab handle, top-edge hover, and shortcuts for fail-safe reveal.
- **New**: Mobile Virtual Mouse now integrates a bottom pointer trackpad inside the floating mouse pad for single-thumb aiming, tap-to-click, and multi-touch drag.
- **Improved**: Virtual Mouse mode automatically hides the side-edge hold L/R capsule and hides the remote OS cursor across Windows, macOS, and Linux hosts to eliminate duplicate cursors.
- **Improved**: Second-round streaming clarity and fluidity upgrade with faster reconfigures, lower desktop CPU usage at 60–120Hz, native 120Hz Android sync, and zero-copy Metal zoom on iOS.
- **Fixed**: Fixed desktop decoder false fallback while minimized, Android blank screen in software decode mode, iOS hardware-decode loss after brief backgrounding, and burst stalls.

## 0.0.69

### 中文

- **新增**：手机横屏远控时，左侧黑边新增「按住左键 / 按住右键」快捷按键，支持左手按住、右手直接拖拽或框选，并可在手势面板随时开关。
- **新增**：桌面端画面显示设置新增「1:1 原尺寸」缩放模式，方便高分屏用户以像素原样清晰浏览文字与代码。
- **优化**：全面升级跨端远控清晰度、流畅度与操作跟手度：修复弱网或丢包后长达数秒的画面定格与码率锁死，消除视频时钟漂移与抖动，优化高刷屏（90/120Hz）与双指原生分辨率缩放清晰度，并降低触控与滚动延迟。
- **优化**：Android 与 iOS 远控会话面板、浮球、工具栏与抽屉全面跟随应用的浅色与深色主题配色，仅远程画面黑边保持深黑。
- **修复**：彻底修复 Windows 后台服务运行中但设备列表仍显示离线的问题——桌面端与后台服务现持有各自独立的登录会话，避免续期冲突与失效锁占，支持一键同步服务凭证并秒级恢复在线。
- **修复**：修复移动端自动编解码误覆盖主机选档、iOS 偶发丢包后永久退回软件解码发热掉帧、桌面端快速点选光标回跳以及高分屏缩放诊断比例偏低等问题。

### English

- **New**: Landscape mobile remote sessions now include press-and-hold Left and Right mouse buttons in the side letterbox bar for effortless two-handed dragging and selection, with a toggle in the Gestures sheet.
- **New**: Added a 1:1 Native Pixel scaling mode in desktop display settings for crisp, unscaled text on matching and high-DPI displays.
- **Improved**: Major clarity, fluidity, and smoothness upgrade across all platforms — faster recovery from packet loss, steadier bitrate and frame pacing, native-resolution zoom, and 90/120Hz mobile support.
- **Improved**: Mobile remote session panels, floating docks, tool rails, and drawers on both Android and iOS now follow your Light or Dark theme while keeping only the video letterbox canvas dark.
- **Fixed**: Resolved an issue where Windows hosts appeared offline even while the background service was running by issuing an independent background service session with automatic recovery and one-click credential sync.
- **Fixed**: Fixed mobile Auto codec overrides, permanent iOS VideoToolbox software fallback after a single lost reference frame, desktop click cursor snap-back, and inaccurate Retina display scale readings in diagnostics.

## 0.0.68

### 中文

- **新增**：当本机后台被控服务停止或掉线时，桌面端将在顶部横幅、状态栏与系统托盘同步提醒，并提供分步排查指引与一键启动、重启及打开日志目录操作。
- **新增**：桌面端实时诊断面板新增画面显示缩放比例与清晰度提示，遇到中继限速或窗口缩放影响文字锐度时可一眼定位并快速优化。
- **优化**：大幅改善远控清晰度与画质稳定性，消除窄带中继下每数秒出现一次的周期性模糊波动，并同步提升点对点大画面传输与硬件编码清晰度。
- **优化**：完善视频流标准色彩标签，并避免自动编码模式在电脑负载偏高时落入模糊档位，保持文字与界面边缘清晰锐利。
- **修复**：修复被控端贴边悬浮条在鼠标悬停时弹出竖排裁切提示文字、遮挡浮窗图标与状态点的问题。

### English

- **New**: Desktop clients now alert you across the top banner, status bar, and system tray whenever this computer's background host service stops or goes offline, with step-by-step guidance and one-click recovery actions.
- **New**: Live session diagnostics now show the current display scaling ratio and actionable clarity tips whenever relay bandwidth limits or window scaling reduce text sharpness.
- **Improved**: Significantly sharper and steadier remote video quality, eliminating periodic blur pulses over relay connections while smoothing large direct peer-to-peer keyframes and hardware AV1 encoding.
- **Improved**: Embed standard color metadata in outgoing streams and automatically switch away from low-clarity software presets under heavy host load to keep desktop text crisp.
- **Fixed**: Prevent clipped vertical hover tooltips from covering the collapsed host floating dock on the screen edge.

## 0.0.67

### 中文

- **新增**：桌面端支持多标签页同时远控多台电脑，可在同一窗口内自由切换、单独静音，后台标签自动暂停省资源。
- **新增**：支持 OpenWrt / iStoreOS 远程唤醒网关，可在路由器一键部署并可视化管理，外出也能唤醒家中离线电脑。
- **新增**：桌面端画面设置新增等比适应、铺满显示与贴合窗口选项，一键消除不同屏幕比例带来的多余黑边。
- **优化**：大幅提升远控画面流畅度与滚轮手感，消除帧率共振导致的周期性卡顿，统一各平台鼠标滚轮与触控板滑动体验。
- **优化**：重构双栏文件传输页面并全面适配浅色与深色主题，文件传输、远程终端与智能体对话拥有各自专属连接提示。
- **优化**：重构画面与显示设置弹窗为分组卡片布局，清晰展示屏幕缩放、画质编解码、码率上限与中继节点测速切换。
- **优化**：优化设备列表展示与去重，手机设备可清晰查看在线与离线状态，自动合并重复登录或重装产生的冗余记录。
- **优化**：应用内更新日志自动按新增、优化与修复分组呈现，界面更清爽易读。
- **修复**：修复重启客户端后默认连接模式回退为中继的问题，现默认优先点对点直连并自动记住你的切换偏好。

### English

- **New**: Control multiple remote computers in a single desktop window with multi-tab sessions, per-tab mute, and automatic background video pause.
- **New**: Add an OpenWrt / iStoreOS Wake-on-LAN gateway with one-command router setup and management to wake offline home PCs over the internet.
- **New**: Add Fit, Fill, and Fit-to-Window scaling modes in desktop display settings to eliminate unwanted black bars across mismatched screen ratios.
- **Improved**: Significantly smoother video pacing and cross-platform mouse wheel and trackpad scrolling without periodic stutter or overscrolling.
- **Improved**: Redesign dual-pane file transfer with full light and dark theme support and dedicated connection status prompts for Files, Shell, and Agent sessions.
- **Improved**: Reorganize desktop display settings into clean grouped cards covering display scaling, codec quality, bitrate limits, and relay latency switching.
- **Improved**: Show accurate online and offline status for mobile devices in the device list and automatically deduplicate repeated login entries.
- **Improved**: Group in-app release notes cleanly into New, Improved, and Fixed sections for everyday readability.
- **Fixed**: Preserve your P2P vs. relay preference across restarts and keep direct P2P as the default connection mode.

## 0.0.66

### 中文

- 紧急修复 `v0.0.65` 实机场景下的硬件解码回退、拖拽粘滞/掉帧与清晰度问题：
  - **精简 FFmpeg 补齐硬件解码与 `rawvideo` 直通管线**：macOS / Windows / Linux 随包精简 FFmpeg 构建脚本与发布流水线统一启用 `rawvideo` 编码器/复用器与 `hwdownload` 滤镜，macOS 新增 `VideoToolbox`（`vp9_videotoolbox` / `av1_videotoolbox`）硬件解码支持，控制端探针同步改为实测运行时 `-f rawvideo -pix_fmt nv12` 管线（旧包缺失时平滑回退 `yuv4mpegpipe`）；
  - **4:4:4 清晰文字解码卸载与 12T 顶栏轻量化**：控制端 4:4:4 软解由 FFmpeg 通过 `scale=<w>:<h>:flags=bilinear:in_color_matrix=bt709,format=rgba` 直接输出原始 RGBA，将 Go 进程 CPU 占用降低约 `81%` 且消除 `fast_bilinear` 白底偏绿；Classic 12T 会话顶栏改用原子状态镜像与快捷键提示缓存，消除逐帧锁竞争与重复内存分配；
  - **拖拽输入保序防回弹**：鼠标按住拖拽期间的 `mouse/move` 改为走有序可靠 `DataChannelInput`（支持队列内就地合并，并在 `mouse/up` 前自动 flush 末尾拖拽坐标），消除跨无序/有序通道乱序导致的拖选延迟与回弹；
  - **窄带 TURN 零堆积低延迟与软编/4:4:4 务实码率上限**：窄带 TURN（`≤ 4M`/`≤ 6M`）采用 `72%` 自动 / `80%` 显式目标、`-undershoot-pct 15 -overshoot-pct 5`、`qmax=63`、紧 VBV（VP9 `buf/8`、VP8 `buf/4`）、`128%`/`94%` pacer 与 `rtpSendQueue(5)`，拖拽排队延迟由 `387–1187 ms` 降至 `64–83 ms` 且保持 `coturn` 零丢包；软件编码器（`0.15 bpp`）与 CPU `yuv444p`（1080p60 `≤ 16M` / 1440p60 `≤ 24M`）在编码器、pacer 与 RTCP 拥塞检测全链路统一上限，1440p60 4:4:4 拖拽编码提速 `+40%`；
  - **跨分辨率清晰度恢复**：所有采集路径统一在跨分辨率缩放（如 `1440p→1080p`）时启用 `bicubic`（ClearType 文字清晰度较 `fast_bilinear` 提升 `+10 dB`），1:1 同分辨率继续保持零损耗高速路径，并收紧 P2P VP9 `qmax`（`32/34/38`）。

### English

- Hotfix `v0.0.65` live-session hardware decoding fallback, drag latency/FPS drops, and cross-resolution sharpness:
  - **Bundled minimal FFmpeg HW decode & `rawvideo` pipeline**: Enable both `rawvideo` encoder/muxer and `hwdownload` across macOS/Windows/Linux minimal FFmpeg builds and `release.yml` smoke checks, enable macOS `VideoToolbox` (`vp9_videotoolbox` / `av1_videotoolbox`) HW decode, and align desktop HW capability probes with the exact `-f rawvideo -pix_fmt nv12` runtime pipeline (falling back cleanly to `yuv4mpegpipe` if unavailable);
  - **FFmpeg SIMD 4:4:4 RGBA offload & lightweight 12T toolbar**: Offload 4:4:4 `yuv444p → rgba` conversion into FFmpeg using `scale=<w>:<h>:flags=bilinear:in_color_matrix=bt709,format=rgba` (`-81%` Go controller CPU while preserving exact white/gray color fidelity); add atomic state mirrors and cached shortcut tooltips/meta to Classic 12T session views to eliminate per-frame lock contention and map allocations;
  - **Ordered drag input without snapback**: Route `mouse/move` events while buttons are held over ordered reliable `DataChannelInput` with in-queue coalescing and pre-`mouse/up` endpoint flushing, eliminating cross-channel reordering during drag-to-select;
  - **Low-latency narrow TURN & realistic SW/4:4:4 ceilings**: Tighten narrow TURN (`≤ 4M`/`≤ 6M`) to `72%` auto / `80%` explicit targets, `-undershoot-pct 15 -overshoot-pct 5`, `qmax=63`, tight VBV (`buf/8` VP9, `buf/4` VP8), `128%`/`94%` pacing, and `rtpSendQueue(5)` (cutting drag queue latency from `387–1187 ms` down to `64–83 ms` at `0.00%` `coturn` loss); unify software (`0.15 bpp`) and CPU `yuv444p` (`≤ 16M` 1080p60 / `≤ 24M` 1440p60) ceilings across encoder, pacer, and RTCP (`+40%` 1440p60 4:4:4 drag encode speed);
  - **Sharper cross-resolution scaling**: Use `bicubic` across all capture paths whenever downscaling/upscaling (`+10 dB` sharper ClearType text vs `fast_bilinear` on `1440p→1080p`) while keeping fast 1:1 `fast_bilinear` (4:2:0) / `bilinear` (4:4:4) and tighter P2P VP9 `qmax` (`32/34/38`).

## 0.0.65

### 中文

- 端到端根治 P2P 模式下「一移动鼠标就掉帧、画面发糊与输入粘滞」并优化自建 TURN 清晰度稳态：
  - **被控端零拷贝跳过与低延迟发送管线**：Windows DXGI 采集对纯鼠标移动未改像素帧免除 GPU→CPU 拷贝并收紧单次 staging copy；`rawFramePacer` 连续重复帧后首帧变化零等待立即出帧；P2P 发送队列收紧为 `cap = 3`（窄带 TURN 保持 `cap = 16`），配合 P2P 双倍速 pacer（常规动图 P 帧 `3×` 速快发、大关键帧 `> 120 KB` 按 `2×` 限速防爆冲），软件缩放松绑为 `fast_bilinear`；macOS `ScreenCaptureKit` 改用无锁 3 槽最新帧与异步 `virtualBounds()` 缓存消除互斥锁争用；硬件原生 NV12 管线锁定显式 `scale=<w>:<h>`，消除切分辨率后编码花屏；
  - **控制端非阻塞上屏与键鼠保序**：桌面控制端视频展示循环改为非阻塞最新帧合并上屏，并缓存 N4 会话 UI 视图快照与独立深拷贝后台预览帧，防止高频鼠标/帧到达阻塞渲染线程；输入发送改用有界保序队列（高频 `mouse/move` 允许合并，绝不丢弃 `key/up` 或 `mouse/up`）；动态收紧 P2P RTP 重排超时并引入 `6ms` NACK 节拍器；
  - **5 秒 GOP 与自建 TURN 不人为锁带宽**：固定 5 秒 GOP（配合 VBV 与 QP 下限收敛运动糊块），并移除对自建 TURN 节点的硬编码低码率/降帧封印，允许自定义中继按链路能力拉满画质。
- 修复 Windows 11 隐私黑屏启用后「鼠标能动但点不动、打不了字」以及 Windows→macOS 剪贴板复制后无法粘贴的问题：
  - **隐私黑屏自动解锁延后与 `WS_DISABLED` 穿透**：被控端处于锁屏/待自动解锁阶段时延后挂载隐私黑屏，待解锁回到 `Default` 桌面后再启用；隐私窗体补齐 `WS_DISABLED` 与 `SWP_FRAMECHANGED | SWP_NOOWNERZORDER`，并强制校验 `GetWindowDisplayAffinity` 防自身遮罩被录屏采集；虚拟显示黑屏窗体隔离子线程不再污染 Go 线程池；`input_windows.go` 在 `SetThreadDesktop` 遇 `ERROR_BUSY (170)` 时自动废弃并重建健康输入工作线程；
  - **剪贴板忙锁重试与 macOS UTF-8 规范化**：Windows `OpenClipboard` 遇其他进程短暂占锁改为返回 `ErrBusy`，被控端轮询遇忙或通道发送失败时绝不提前推进 `lastChange` 序号并在 300ms 后快速重发，防止漏推最新剪贴板内容；macOS `pbcopy`/`pbpaste` 显式注入 `LC_CTYPE=UTF-8` 避免多字节文本乱码。
- 全面升级远程 Shell 与 Agent PTY 交互体验（Desktop Classic 12T + N4 Ceramic、Android、iOS）：
  - **终端区域选中、右键菜单与快捷键复制**：桌面端支持拖拽字符网格选中、双击选词、三击选行、右键菜单与 `Cmd+C` / `Ctrl+Shift+C`（Windows/Linux 有选区时 `Ctrl+C` 复制、无选区时发送 `^C` 中断），同时保持直接键入与系统输入法正常工作；
  - **ANSI 16/256/24-bit TrueColor 与 Nerd Font 图标支持**：完整解析 `;` 与 `:` 分隔的 SGR 色彩/样式并由 `ui.RichText` 分段着色渲染，桌面终端字体栈内置常见 Nerd Font 级联回退，正常显示 Starship / Oh My Posh 等提示符图标与配色；
  - **全端多行命令粘贴保留换行与安全分片**：桌面端、Android 与 iOS 命令输入栏均升级为多行自适应输入框（回车发送、`Shift+Enter` 换行），保留多行粘贴结构，识别远端 `?2004h` 括号粘贴模式、自动规范化 `\r` 换行并按 `42 KiB` 分片发送，彻底修复多行命令粘贴合并为一行导致报错的问题。
- 新增全端「更新下载代理（Update Download Proxy）」与分类更新故障排查指南、自托管 TCP 中继与界面打磨：
  - Desktop（12T + N4）、Android（Classic + N4）与 iOS（Classic + N4）统一支持配置与测试自定义更新代理/镜像地址，更新失败时按网络/代理/校验/权限等原因给出针对性修复建议；
  - 新增自托管 TCP 中继组件（`internal/tcprelay/` 与 `deploy/docker/docker-compose.tcp-relay.yml`）及 Docker `coturn` 初始化脚本优化，同步优化桌面端 12T 工作台布局、Toast 与默认跟随系统外观，合并去重 TURN 设置项。

### English

- Eliminate P2P "moving mouse causes FPS drops, blurriness, and sluggish input" end-to-end and improve custom TURN quality stability:
  - **Host zero-copy skip & low-latency send pipeline**: Skip GPU→CPU staging copies for cursor-only DXGI frames and keep a single staging copy; trigger zero-hold pacing on the first pixel change after repeated frames; tighten P2P `rtpSendQueue` to `cap = 3` (keeping `cap = 16` for narrow TURN) with dual-rate P2P pacing (`3×` for normal motion P-frames, `2×` for `> 120 KB` keyframes) and `fast_bilinear` software scaling; move macOS `ScreenCaptureKit` to a lockless 3-slot latest-frame buffer with async `virtualBounds()` caching; guard raw NV12 hardware encoding with explicit `scale=<w>:<h>` to prevent corruption across resolution switches;
  - **Non-blocking controller present & ordered input delivery**: Coalesce frames non-blockingly in the desktop video display loop, cache N4 session view snapshots, and detach background preview RGBA clones; route pointer/keyboard input through a bounded ordered queue that coalesces high-rate `mouse/move` without ever dropping `key/up` or `mouse/up`; add dynamic P2P RTP reorder timeouts and a `6ms` NACK pacer interceptor;
  - **5s GOP & uncapped custom TURN**: Use a 5-second GOP with VBV/QP bounds to curb motion blur and remove artificial low-bitrate/FPS caps on self-hosted custom TURN servers.
- Fix Windows 11 privacy curtain blocking clicks/typing while cursor moves, and fix Windows→macOS clipboard copy-paste failures:
  - **Deferred auto-unlock curtain & `WS_DISABLED` click-through**: Defer activating the Windows privacy curtain while on the lock screen until auto-unlock returns to `Default` desktop; add `WS_DISABLED` and `SWP_FRAMECHANGED | SWP_NOOWNERZORDER`, verify `GetWindowDisplayAffinity` so the black curtain is never captured into the stream, keep VDD curtain GUI threads off Go's thread pool, and self-heal `input_windows.go` workers when `SetThreadDesktop` hits `ERROR_BUSY (170)`;
  - **Clipboard busy-lock retry & macOS UTF-8**: Return `ErrBusy` when Windows `OpenClipboard` is transiently held by another app, never advance `lastChange` on busy/send errors, retry quickly after 300ms, and pass `LC_CTYPE=UTF-8` to macOS `pbcopy`/`pbpaste`.
- Upgrade Remote Shell and Agent PTY across Desktop (Classic 12T + N4 Ceramic), Android, and iOS:
  - **Text selection, context menu & copy shortcuts**: Support drag selection, double-click word selection, triple-click line selection, right-click copy/paste/select-all menu, and `Cmd+C` / `Ctrl+Shift+C` (plus selection-aware `Ctrl+C` on Windows/Linux) on Desktop while preserving direct typing and native IME;
  - **ANSI 16/256/24-bit TrueColor & Nerd Font cascade**: Parse both `;` and `:` SGR sequences and render styled spans via `ui.RichText` using a Nerd Font-aware monospace fallback stack so Starship and Oh My Posh prompts render faithfully;
  - **Cross-platform multi-line command composer & bracketed paste**: Upgrade command composers on Desktop, Android, and iOS to auto-growing multi-line inputs (`Enter` sends, `Shift+Enter` inserts newline), preserve line breaks on paste, honor remote `?2004h` bracketed paste mode, normalize newlines to `\r`, and chunk large pastes at `42 KiB`.
- Add cross-platform **Update Download Proxy** & categorized **Update Error Guide**, self-hosted TCP relay, and UI refinements:
  - Configure and test custom update proxy/mirror URLs across Desktop, Android, and iOS (Classic + N4) with categorized remediation guidance on download/install failures;
  - Add self-hosted TCP relay (`internal/tcprelay/`, `deploy/docker/docker-compose.tcp-relay.yml`) and Docker `coturn` init improvements; refine Desktop 12T workbench layout/toasts/system-default appearance and deduplicate TURN settings.

## 0.0.64

### 中文

- 彻底修复 Windows 应用内升级后 `DeskPeerService` 仍停留在旧版本进程、导致 `service-session.json` 权限死锁与自动解锁跳过 / PIN 安全桌面黑屏的问题：
  - **`LocalSystem` 被控端启动与轮换写盘自愈共享目录 DACL**：抽离 `internal/winlock/service_dacl*.go` 为唯一 SDDL 策略真源，`LocalSystem` `deskpeer-agent` 在 `run()` 入口（早于 `DESKPEER_SHARE_ONLY`、凭据读取与单实例锁探测）及每次 `persistSession()` 写盘成功后，严格按 SCM 注册的 `--owner-sid`（SCM 查询异常时 fail-closed，且拒绝重解析点）复愈 `C:\ProgramData\DeskPeer`、`service-agent.json` 与 `service-session.json` 权限；即使旧版 `deskpeer-service.exe` 尚未重启，只要拉起新版 `deskpeer-agent.exe` 即可瞬间打破 `Access is denied` 死锁；
  - **`deskpeer-service` 支持应用内更新后的安全空闲自重启**：在安装与启动阶段自动配置并校验 Windows SCM Recovery Actions（1s/2s/5s 重启 + `RecoveryActionsOnNonCrashFailures=true`）；监听 SCM 注册的规范服务可执行路径（不受 `.old-*` 重命名影响），在磁盘二进制变更且确认当前无活跃入站远控会话时优雅停机并以非零服务退出码由 SCM 在 1 秒内拉起新版服务（有活跃会话时延迟至空闲，无 SCM 恢复保障时安全跳过）；同时在 `agentPath` 变更时复愈 DACL；
  - **桌面端快速自愈交接与 `Winlogon` 线程/句柄加固**：`syncWindowsServiceConfig` 失败回退用户态时自动调度 4 秒去重快速重试并在交接时取消在途用户态启动；隐私黑屏 Win32 GUI 线程退出时不归还 Go 线程池以防后续 `SetThreadDesktop(Winlogon)` 报 `ERROR_BUSY`，DXGI 释放桌面句柄前先切回原桌面并在遇忙时异步延迟关闭。
- 修复桌面端控制端已建连（P2P/TURN 均显示 `AV1 stream: 60 fps · 1920x1080`、被控端已显示“远程控制进行中”）却永久卡在「正在等待远端主机推送画面」无画面的问题：
  - **真实 GPU 硬解运行时自检**：`probeDesktopHardwareDecoder` 不再仅凭静态 `ffmpeg -h decoder=<codec>` 误判不支持 AV1/VP9 硬解的显卡（如 GTX 10/16、RTX 20、旧款核显/虚拟机）支持 `d3d11va`，改为通过内嵌 320×180 1 帧 IVF 样本实际验证硬解输出有效 Y4M 帧，未通过时立即走 `libdav1d` / 软解；同时修复 macOS `videotoolbox`（`videotoolbox_vld`）与 Windows `dxva2`（`dxva2_vld`）的 `-hwaccel_output_format` 名称错误；
  - **首帧前卡死看门狗与 `runVideoDecoder` 管道死锁修复**：新增 `isDecoderStartupStalled`（硬件解码 3 秒 / 软解 6 秒内已写入 `≥ 3` 帧仍零渲染输出即判定卡死），并重构 `superviseDecoderPipes` 在喂帧协程报错退出时立即关闭 `stdin` 并终止挂起解码进程以唤醒 `readY4MFrames`，彻底消除 `-c:v av1` 实时管道失败不退出导致的永久黑屏死锁并自动切回软解。

### English

- Fix Windows auto-unlock skipping and PIN secure-desktop black screen caused by in-app updates replacing `deskpeer-service.exe` on disk without restarting the older running service process (leaving `service-session.json` with a broken DACL and trapping `DeskPeer.exe` on the user-mode fallback agent):
  - **Self-healing DACLs inside `LocalSystem` `deskpeer-agent`**: Consolidate shared service directory/file SDDL policy into `internal/winlock/service_dacl*.go`; when running as `LocalSystem`, `deskpeer-agent` now repairs `C:\ProgramData\DeskPeer`, `service-agent.json`, and `service-session.json` DACLs strictly for the SCM-registered `--owner-sid` (fail-closed on SCM query errors, rejecting reparse points) at `run()` entry (before `DESKPEER_SHARE_ONLY` and lock checks) and after every `persistSession()` write, breaking the `Access is denied` deadlock even before an older in-memory `deskpeer-service.exe` restarts;
  - **Safe idle self-restart in `deskpeer-service` on binary update**: Configure and verify Windows SCM Recovery Actions (1s/2s/5s restart + `RecoveryActionsOnNonCrashFailures=true`) on install and startup; watch the canonical SCM-registered service executable path (immune to `.old-*` renames) and cleanly stop the child + exit with a non-zero service-specific code `(true, 1)` once no incoming host session is active so SCM restarts the updated binary within 1s (deferring while a host session is active and skipping if SCM recovery is unavailable); also heal DACLs on `agentPath` updates;
  - **Fast desktop handoff retry & `Winlogon` thread/handle safety**: Schedule a deduplicated 4s fast reconcile retry when `syncWindowsServiceConfig` fails while `DeskPeerService` is running (and cancel any in-flight user-mode launch upon handoff); keep Win32 GUI-tainted privacy curtain OS threads out of Go's thread pool to prevent `SetThreadDesktop(Winlogon)` `ERROR_BUSY`, and detach back to the original desktop with deferred retry before closing `HDESK` in DXGI capture.
- Fix desktop controller permanent black screen stuck on `Waiting for the remote host to send the screen` (`AV1 stream: 60 fps · 1920x1080`) over both P2P and TURN while the host reports an active remote session:
  - **Real GPU hardware decode runtime probe**: Replace static `ffmpeg -h decoder=<codec>` trust in `probeDesktopHardwareDecoder` with a strict 1-frame embedded 320×180 IVF hardware decode self-test verifying actual Y4M frame output, preventing GPUs without AV1/VP9 HW decode (e.g. GTX 10/16, RTX 20, older iGPUs, VMs) from selecting broken `d3d11va` `-c:v av1` and going straight to `libdav1d`; also fix `-hwaccel_output_format` to `videotoolbox_vld` (macOS) and `dxva2_vld` (Windows DXVA2);
  - **Pre-first-frame stall watchdog & `runVideoDecoder` pipe deadlock fix**: Add `isDecoderStartupStalled` (3s hardware / 6s software after `≥ 3` frames written with zero rendered output) and `superviseDecoderPipes` so any feeder stall/error immediately closes `stdin` and terminates a wedged decoder process to unblock `readY4MFrames` and trigger automatic fallback to software decoding.

## 0.0.63

### 中文

- 完成「远程 Shell」、「远程 Agent CLI」与「双栏双向文件传输」全端第三轮深度对抗代码审查与全量加固（Go Core/Agent、Desktop Classic 12T + N4 Ceramic、Android Classic + N4、iOS Classic + N4）：
  - **Windows `LocalSystem` 服务安全与 OneDrive 兼容**：修复 `WithActiveConsoleUserFS` 内嵌套调用 `WTSQueryUserToken` 触发 `ERROR_PRIVILEGE_NOT_HELD (1314)` 的隐患，重解析点检测区分名称代理标签（放行 OneDrive 云占位目录、全路径拦截符号链接与 NTFS Junction），文件传输在模拟态校验打开句柄后于模拟态外流式发送，避免长时间锁定模拟线程；本地盘符枚举禁用系统缺盘弹窗并跳过阻塞的网络驱动器探针；
  - **文件传输安全边界、并发保序与实时吊销**：控制端对未知/已取消/已完成的 `TransferID` 改为严格 fail-closed 并立即吊销 `approvedDownloadDirs`，多文件下载严格等待 `download_ack` 与全部文件完成双重确认，中途失败追加 `download_ack(ok=false)`；被控端 `fs` 变更操作按到达顺序串行化、读/下载并发受限并拒绝重复 `TransferID`、`FSMsgDelete` 响应不再回显大数组以防超 64 KiB SCTP 上限；全端拒绝 UNC / 设备路径 / NTFS ADS / 符号链接子目录并保护家目录禁止重命名，支持 Windows/macOS 仅大小写重命名；实时吊销 `Files` 权限或断开 `files`/`fs` 通道时立即中止在途传输与清理临时文件；
  - **远程 Shell 与 Agent CLI 协议/权限闭环**：`guest-share-policy.json` 严格门控访客 `shell`/`files` 能力与建连；`TerminalMaxChunk` 收紧至 `42 KiB`（Base64 `≤ 56 KiB` 严守 SCTP 上限）并补齐 `ValidateTerminalMessage` 与 SCTP 背压；Unix PTY 启用 `O_NONBLOCK` 防止孤儿子进程阻塞关闭；Windows `LocalSystem` 在用户模拟态探测 Shell 并经 `DisableShellFallback` 直启；桌面/Android/iOS 对齐全部远程 Shell 错误码（`terminal_disabled`/`terminal_unsupported`/`no_active_console_user`/`too_many_requests`/`policy_error`/`terminal_not_active`），修复陈旧 `ready`、`set_default` 报错误拆活终端、`request_id` 透传、Agent PTY 跨世代策略吊销竞态与 `no_allowed_roots` 处理；
  - **全端 UI 与交互修复**：桌面端修复 N4 只读会话下文件传输按钮被误禁用、筛选后隐藏勾选仍被操作、`Alt+Backspace`/Windows/Linux `Alt+<key>` 误吞后续按键、快捷键/Win 键钩子在文件管理器与无头模式下误截获、N4 悬浮球隐藏后无法恢复及 12 条中文翻译补齐；Android 与 iOS 修复文件管理器浮层触摸穿透、WebRTC 回调线程非阻塞队列化磁盘 I/O、JNI/原生 `DataChannel` 释放竞态、断链上传背压死等、移动端 `DECCKM` 应用光标键与软键盘/窄屏排版，并全面本地化文件管理器错误文案。

### English

- Complete Round-3 all-platform adversarial code review and hardening across **Remote Shell**, **Remote Agent CLI**, and **Dual-Pane Bidirectional File Transfer** (Go Core/Agent, Desktop Classic 12T + N4 Ceramic, Android Classic + N4, iOS Classic + N4):
  - **Windows `LocalSystem` & OneDrive compatibility**: Fix nested `WTSQueryUserToken` `ERROR_PRIVILEGE_NOT_HELD (1314)` inside `WithActiveConsoleUserFS`; check `IsReparseTagNameSurrogate` across the full ancestor chain so OneDrive cloud folders work while symlinks/junctions remain blocked; open user files under impersonation and stream outside the locked OS thread; suppress empty-drive modal dialogs and avoid blocking SMB volume probes during drive enumeration;
  - **File transfer security, ordering & live revocation**: Fail closed on unknown/evicted `TransferID` in controller download dir resolution and immediately evict `approvedDownloadDirs` on complete/cancel/failure; finalize multi-file downloads only once both `download_ack` and all files complete, emitting late `download_ack(ok=false)` on mid-batch errors; serialize mutating `fs` ops, cap concurrent reads/downloads, reject duplicate active `TransferID`s, and omit echoed `Paths` on `delete` responses to stay under the 64 KiB SCTP limit; reject UNC/device/ADS/symlink paths, protect home directories from rename, support case-only renames on Windows/macOS, and cancel/clean up in-flight transfers on live `Files` revocation or `files`/`fs` channel close;
  - **Remote Shell & Agent CLI protocol/policy hardening**: Enforce `guest-share-policy.json` for guest `shell`/`files` sessions and capabilities; tighten `TerminalMaxChunk` to `42 KiB` (`≤ 56 KiB` base64) with `ValidateTerminalMessage` and SCTP backpressure; set `O_NONBLOCK` on Unix PTY masters; discover Windows shells under console-user impersonation and launch via `DisableShellFallback`; align all Remote Shell error codes across Desktop/Android/iOS, fix stale `ready` handling, prevent unrelated `set_default` errors from tearing down active shells, tag input/resize/close with `request_id`, and fix Agent PTY cross-epoch policy revocation races and `no_allowed_roots` handling;
  - **Desktop, Android & iOS UX/stability**: Fix N4 View-Only toolbar disabling File Transfer, filter-hidden selection leakage, `Alt+Backspace`/Windows/Linux Alt text suppression, Win-key/shortcut interception in file manager/headless modes, N4 floating-dock restore button, and 12 missing `zh-Hans` strings; fix mobile file-manager overlay touch pass-through, move blocking disk I/O off WebRTC callbacks onto ordered queues, fix native `DataChannel` close races and upload backpressure hangs on disconnect, add mobile `DECCKM` cursor key support, improve keyboard/narrow-screen layouts, and fully localize file-manager errors.

## 0.0.62

### 中文

- 新增全端「左右展开双栏双向文件传输管理器」与独立「文件传输」会话模式（Desktop Classic 12T + N4 Ceramic、Android Classic + N4、iOS Classic + N4、Go 核心与被控端 Agent）：
  - **双入口与四模式建连**：支持在远程桌面会话工具栏一键展开/收起双栏文件管理器（不中断画面流），并在设备列表与远控码页新增独立「文件传输（`session_kind="files"`）」模式（无视频/无音频/无键鼠控制，宿主机审批与悬浮条严格隔离）；
  - **左右双栏高效交互**：桌面端与移动端宽屏/横屏采用 50/50 左右双栏布局（移动端窄屏竖屏切「本机 / 远端设备」双标签并保留双侧路径与勾选态），提供快捷入口/盘符胶囊、`↑ 上级`、可点击面包屑、实时筛选、多选批量上传/下载（支持文件夹递归与空目录保留）、新建/重命名/删除与底部可折叠传输队列；
  - **双通道分离与安全边界**：新增独立 `fs` DataChannel（分片目录列举单帧 `≤ 52 KiB`）避免大文件传输阻塞浏览；Windows `LocalSystem` 服务模式下全量文件操作模拟活动控制台用户并校验重解析点防逃逸，控制端严格按本地已审批 `transfer_id` 目录落盘并拒绝路径穿越与根目录删除，同时对旧版被控端自动保留快速发送兼容入口。
- 新增跨平台独立「远程 Shell」模式并完成「远程 Agent CLI」Round-2 深度代码审查修复：
  - **多终端远程 Shell（`session_kind="shell"`）**：支持无画面低延迟独立远程终端，Windows 自动探测 PowerShell 7（`pwsh`）、Windows PowerShell、CMD、Git Bash、WSL，macOS/Linux 探测 `zsh`/`bash`/`fish`/`sh`，全端支持会话内一键切换终端与设为默认（宿主机设置页也可管理默认远程 Shell）；
  - **Agent CLI Round-2 加固**：消除高危并发与权限边界缺陷，强化 Windows `LocalSystem` 降权与符号链接校验、多终端/会话切换世代隔离与三端 UI/状态同步。
- 优化 macOS 锁屏超低帧率（~1 FPS）与日常远控 FPS/清晰度稳定性：
  - **macOS 锁屏高频采集与自动唤醒**：修复 macOS 锁屏下 `ScreenCaptureKit` 仅约 1 FPS 的问题，接入 `IOPMAssertionDeclareUserActivity` 周期性唤醒防休眠与锁屏高频回退采集流，并统一在 `deskpeer-buildprep` 编译嵌入式 helper 消除构建环境偏差；
  - **日常帧率与清晰度稳态控制**：收紧 SVT-AV1（VBV 码率缓冲）与 VP8/VP9（严格 CBR）码率过冲，优化视频帧发送节拍、软编自动降档与 RTCP/PLI 关键帧恢复策略，降低画面糊块与帧率抖动。
- 优化桌面端 Classic `12T` 更新抽屉下载进度展示：移除重复横条进度条，保留简洁环状百分比进度与速率/剩余时间提示。

### English

- Add cross-platform **Dual-Pane Bidirectional File Manager** and standalone **File Transfer** session mode (`session_kind="files"`) across Desktop (Classic 12T + N4 Ceramic), Android (Classic + N4), iOS (Classic + N4), and Go Core/Agent:
  - **Dual entry & 4-mode session picker**: Toggle the dual-pane file manager directly from an active remote desktop session toolbar without interrupting video, or connect directly in standalone `File Transfer` mode from Devices / Remote Code (no video/audio/input, with strict host approval and floating overlay isolation);
  - **Side-by-side browsing & batch transfers**: 50/50 split Local/Remote panes on Desktop and wide/landscape mobile (responsive 2-tab layout on narrow portrait phones preserving both panes' paths and selections), featuring quick-access/drive pills, parent navigation, clickable breadcrumbs, live filtering, multi-select recursive folder upload/download (preserving empty dirs), mkdir/rename/delete, and a collapsible bottom transfer queue;
  - **Channel separation & security hardening**: Route directory browsing/CRUD over a dedicated `"fs"` DataChannel (chunked `list` frames `≤ 52 KiB`) so bulk transfers on `"files"` never block navigation; run Windows `LocalSystem` file operations under `WithActiveConsoleUserFS` + reparse-point checks, enforce controller-side approved download directories by `transfer_id`, reject path traversal/root deletion, and keep quick-send fallback for older hosts.
- Add cross-platform standalone **Remote Shell** mode (`session_kind="shell"`) and complete **Remote Agent CLI** Round-2 security & concurrency hardening:
  - **Multi-shell discovery & default switching**: Video-free interactive terminal across Windows (PowerShell 7 `pwsh`, Windows PowerShell, CMD, Git Bash, WSL), macOS, and Linux (`zsh`/`bash`/`fish`/`sh`), with live in-session shell switching and host default-shell persistence across Desktop, Android, and iOS;
  - **Agent CLI Round-2 hardening**: Fix concurrency races, generation/session isolation, Windows `LocalSystem` privilege & reparse-point checks, and cross-platform UI/state consistency.
- Fix macOS lock-screen ~1 FPS capture stalls and stabilize daily remote-control FPS & visual sharpness:
  - Add periodic display-activity wake assertions (`IOPMAssertionDeclareUserActivity`) and a high-cadence locked-screen capture fallback path on macOS so lock-screen remote control stays responsive;
  - Tighten SVT-AV1 VBV and VP8/VP9 strict CBR rate control, frame pacing, adaptive software-encoder speed fallback, and RTCP/PLI recovery to stabilize frame rate and clarity.
- Remove the duplicate horizontal progress bar in the Desktop Classic `12T` update drawer, keeping the circular percentage progress indicator.

## 0.0.61

### 中文

- 修复 Windows `DeskPeerService` 系统服务被用户态进程长期挡死导致锁屏自动解锁失效与黑屏的问题：
  - 桌面端在每 30 秒健康巡检（托盘后台同样生效）、入站远控会话结束转空闲、以及服务会话/配置同步完成后自动执行服务自愈交接：只要已登录且无活跃入站会话、检测到 `DeskPeerService` 就绪且存在运行中的用户态托管进程或 `service-agent.json` 仍残留 `DESKPEER_SHARE_ONLY=1` / 非 `force` 抢锁模式，即自动写回账号态配置并停止用户态进程让系统服务接管；
  - 同步服务会话时新增时间戳守卫，避免较旧的 `session.json` 反向覆盖 `DeskPeerService` 已轮换的新 `service-session.json`；写入 `service-agent.json` 保留原文件 DACL 并增加 5 次原子重命名重试，服务侧监听配置变更同步复愈 DACL；
  - 非 `LocalSystem` 已登录用户态 Agent 同样监听 `.yield` 协作让锁（退出码 `3`，不触发桌面端重启循环），同时保护 `LocalSystem` 服务进程不受用户目录 `.yield` 驱逐。
- 修复 Windows 锁屏手动输入报错与安全桌面错误分流：
  - `internal/input` 在 `SendInput` 遇 `ERROR_ACCESS_DENIED` 时先探测 `OpenInputDesktop` 区分安全桌面（`ErrSecureDesktopBlocked`）与管理员前台窗 UIPI（`ErrPrivilegeBlocked`）；`LocalSystem` 遇 `Default ↔ Winlogon` 切屏失败时立即强制重附着活动输入桌面并重试一次，`SetThreadDesktop(Winlogon)` 失败不再静默吞错；
  - 新增专用协议错误码 `input_secure_desktop_required`，在桌面端、Android 与 iOS 三端完整本地化并兼容旧版 `input_privilege_required` 文本回退，避免锁屏界面误提示管理员窗口 UIPI。
- 修复 Windows 锁屏/UAC 切屏期 DXGI 误回退 `gdigrab` 导致黑屏循环与误关隐私黑屏：
  - 将 `AcquireNextFrame` 切屏期返回的 `DXGI_ERROR_INVALID_CALL`（`0x887A0001`）归类为瞬态 `ErrDXGIAccessLost`；
  - `StartDXGIDisplayStream` 遇 `ErrDXGIAccessLost` 时直接按瞬态中断退避等待恢复，不再回退 `gdigrab` 触发 `auto-disabled privacy curtain` 与 `error 5` 重启风暴；锁屏态首帧超时不再永久禁用 DXGI。

### English

- Fix Windows `DeskPeerService` lockout where a user-mode fallback `managed-agent.exe` and a stale `DESKPEER_SHARE_ONLY=1` `service-agent.json` permanently blocked the `LocalSystem` service (preventing lock-screen auto-unlock and manual lock-screen control):
  - Reconcile Windows service handoff automatically on the 30s health monitor (including while hidden in the system tray), when an incoming fallback session becomes idle, and after service session/config syncs—rewriting `service-agent.json` to account mode (`DESKPEER_REPLACE_LOCK_MODE=force`) and stopping the squatting user-mode process once `DeskPeerService` is ready;
  - Guard service-session sync with expiry checks so an older `session.json` never regresses a newer service-rotated `service-session.json`; preserve existing file DACLs and retry atomic renames on `service-agent.json`, with `deskpeer-service` healing shared DACLs on config changes;
  - Enable cooperative `.yield` lock handoff for non-`LocalSystem` signed-in agents (exiting with code `3` without respawn) while preventing unprivileged `.yield` eviction of `LocalSystem` service agents.
- Fix Windows lock-screen input re-attach and secure-desktop error classification across Desktop, Android, and iOS:
  - Probe `OpenInputDesktop` on `SendInput` `ERROR_ACCESS_DENIED` to separate lock-screen/UAC secure desktops (`ErrSecureDesktopBlocked`) from foreground UIPI (`ErrPrivilegeBlocked`), immediately force desktop re-attach and retry once under `LocalSystem` on `Default ↔ Winlogon` transitions, and stop swallowing `SetThreadDesktop(Winlogon)` errors;
  - Introduce dedicated protocol error code `input_secure_desktop_required` with full bilingual localization across Desktop, Android, and iOS (preserving fallback matching for older `input_privilege_required` agents).
- Prevent Windows DXGI desktop-switch transitions from falling back to `gdigrab`:
  - Classify `AcquireNextFrame` `DXGI_ERROR_INVALID_CALL` (`0x887A0001`) as transient `ErrDXGIAccessLost`;
  - Propagate `ErrDXGIAccessLost` from `StartDXGIDisplayStream` as transient capture backoff instead of falling back to `gdigrab` (eliminating spurious `incompatible_capture_backend:gdigrab` privacy-curtain shutdowns and `gdigrab error 5` restart loops), and keep native DXGI enabled on locked-screen first-frame timeouts.

## 0.0.60

### 中文

- 全面修复全端「远程 Agent CLI」可用性、安全边界与并发稳定性（Go `internal/agentcli` / `internal/hostsession` / `deskpeer-agent`、Desktop Classic/N4、Android N4/Legacy、iOS N4/Legacy）：
  - **CLI 探测、原生工作区与同账号授权**：扩展 GUI / 系统服务最小 `PATH`（Homebrew、nvm 语义化排序、fnm/volta/asdf/mise、npm/pnpm/bun、`~/.local/bin`、Windows AppData/ProgramFiles 等）并跳过损坏二进制回退健康候选；支持内置 CLI 路径/默认模型/附加参数覆盖与 `refresh` 实时重扫；只读发现 Claude / Codex / Antigravity 原生工作区与历史会话（严格按白名单过滤，访客端不暴露未授权路径与历史）；受信任同账号控制端支持 `add_root` 一键授权工作目录（Windows `LocalSystem` 下严格解析活动控制台用户家目录并 fail-closed），桌面端与移动端补齐空工作区引导态。
  - **宿主审批隔离与权限防护**：`hostsession` 持久化并透传 `SessionKind`，Agent CLI 审批路径对「仅查看（`ViewOnly`）」决策 fail-closed 拦截；桌面端宿主审批弹窗与悬浮盾按 `SessionKind` 严格隔离，隐藏屏幕共享、只读、信任免审批、暂停输入、文件发送、隐私黑屏与本地输入优先等桌面专属控件，并在 Agent 端将桌面控制命令设为严格 no-op；支持会话中单 Agent / 单目录 / 访客实时吊销与发前取消竞态消除。
  - **PTY 并发保序、适配器与跨端体验**：Go / Desktop / Android / iOS 统一对 `pty_close`/`pty_open`/`pty_resize` 串行化并按 `request_id` 世代匹配，消除乱序与陈旧帧污染，且非 PTY 错误不再误拆健康运行中的 PTY；修复 Claude `--permission-mode`、Codex `--skip-git-repo-check` 与增量 `codexDelta` 工具输出去重、VT100 中文双宽字符渲染；桌面端在 Agent CLI 模式下隔离桌面快捷键、Windows 键盘钩子与剪贴板轮询，支持 PTY 键盘直接输入与输入框回车提交；Android / iOS 补齐经典主题（`12t`）Agent CLI 入口、Windows `C:\` 路径识别、iOS 浅色模式 Sheet 对比度与 `L10n` 中英文对齐。
- 修复 Windows 截图工具（PixPin / Snipaste / 微信）剪贴板触发文件误传并加固剪贴板同步安全：
  - Windows `internal/clipboard` 严格按 `PNG` → `CF_DIBV5` → `CF_DIB`（纯 Go `decodeDIBToPNG` 解码，含维度/像素上限校验与 32-bit BGRX 不透明修正）优先于 `CF_HDROP` 读取，只要剪贴板宣告任意图像格式即永不穿透回退文件；
  - 默认关闭协议 `ClipboardFiles`（保持 JSON 兼容），后台剪贴板轮询严禁自动上传文件；`filetransfer.Receiver` 默认 fail-closed 拒绝 `PurposeClipboard` 清单并通过有界 FIFO 记录拒绝 ID 以静默吸收旧端流水线续帧（不写盘、不报 `unknown file id`、不弹普通文件进度）；
  - 桌面控制端剪贴板外发严格受会话窗口焦点门控（切回窗口立即唤醒同步）并接通 N4 工具栏「剪贴板同步」双向暂停开关。
- 优化全端自定义 STUN/TURN 表单体验（Desktop Classic/N4、Android N4、iOS N4）：
  - 三态模式（服务端默认 / 仅自建 / 合并模式）提供动态语义说明，补齐表单字段显式 `(必填)` / `(可选)` 标签与信令服务器卡片标题及标签；
  - 干净默认态自动隐藏冗余节点表单与操作按钮，切回默认模式时忽略隐藏的未完成草稿以避免阻塞保存。

### English

- Comprehensively harden **Remote Agent CLI** usability, security isolation, and concurrency across Go (`internal/agentcli`, `internal/hostsession`, `deskpeer-agent`), Desktop (Classic + N4), Android (N4 + Legacy), and iOS (N4 + Legacy):
  - **Discovery, native workspaces & owner authorization**: Enrich GUI/service `PATH` probing (Homebrew, semver-sorted nvm, fnm/volta/asdf/mise, npm/pnpm/bun, `~/.local/bin`, Windows AppData/ProgramFiles) and fall through broken binaries to working candidates; add built-in CLI path/model/arg overrides and live `refresh` rescans; safely discover native Claude/Codex/Antigravity workspaces and history (strictly filtered to `AllowedRoots` with zero guest leakage); allow trusted same-account controllers to authorize workspaces via one-click `add_root` (fail-closed console-user home resolution under Windows `LocalSystem`) with empty-workspace onboarding across Desktop and mobile.
  - **Host approval & session-kind isolation**: Persist and propagate `SessionKind` in `hostsession`, reject `ViewOnly` approval decisions fail-closed for Agent CLI sessions, and isolate Desktop host approval modals and floating shield docks so screen, view-only, trust, pause-input, file-send, privacy-curtain, and local-priority controls never leak into Agent CLI sessions (enforced as no-ops in `deskpeer-agent`); add pre-spawn cancel tracking and live mid-session per-agent/per-root/guest revocation.
  - **Serialized PTY lifecycle, adapters & client polish**: Serialize `pty_close`/`pty_open`/`pty_resize` with monotonic `request_id` generation matching across Go, Desktop, Android, and iOS so stale frames never pollute active terminals and non-PTY errors never tear down healthy PTYs; fix Claude `--permission-mode`, Codex `--skip-git-repo-check` and incremental `codexDelta` tool-output dedup, and VT100 CJK double-width rendering; isolate Desktop shortcuts, Windows key hooks, and clipboard sync in Agent CLI mode while enabling direct PTY typing and keyboard submit; add Legacy (`12t`) Agent CLI entry points on Android/iOS, Windows `C:\` path detection, iOS Light Mode sheet contrast fixes, and bilingual localization parity.
- Fix Windows screenshot tools (PixPin / Snipaste / WeChat) triggering unintended file uploads via clipboard and harden clipboard sync safety:
  - Read Windows clipboard strictly in `PNG` → `CF_DIBV5` → `CF_DIB` (pure-Go `decodeDIBToPNG` with dimension/pixel bounds and 32-bit BGRX alpha fix) order ahead of `CF_HDROP`, never falling through to file paths when any image format is advertised;
  - Default `ClipboardFiles` to `false` (preserving wire compatibility) and stop background clipboard loops from auto-uploading files; make `filetransfer.Receiver` fail-closed for `PurposeClipboard` manifests with a bounded FIFO of rejected IDs so pipelined chunks/completes from older peers are absorbed silently without disk writes, `unknown file id` errors, or misleading file-transfer banners;
  - Gate Desktop controller outbound clipboard polling on session window focus (waking immediately on focus) and wire up the N4 toolbar Clipboard Sync toggle to pause both directions cleanly.
- Polish the cross-platform Custom STUN/TURN relay form UX across Desktop (Classic + N4), Android (N4), and iOS (N4):
  - Add dynamic explanatory hints for all three modes (Server Default / Custom Only / Merge), explicit `(Required)` / `(Optional)` field labels, and complete Signaling Server card headers/labels;
  - Hide redundant node editors and action buttons in the clean default state, and ignore hidden incomplete drafts when switching back to Server Default.

## 0.0.59

### 中文

- 新增全端「远程 Agent CLI 模式」（`session_kind="agent"`，覆盖 Server、macOS / Linux / Windows Agent 与 Desktop Classic/N4、Android N4、iOS N4）：
  - 无视频流、零屏幕/键鼠/剪贴板/文件/自由 Shell 权限（`AgentOnlyPermissions`），端到端加密（WebRTC DTLS `agent` DataChannel，单帧 `< 64 KiB`）；支持宿主机设置页与 `deskpeer-agent agents` CLI 配置启停、外部访客开关、允许工作目录白名单（`EvalSymlinks` 严格防穿越与软链接逃逸）及内置/自定义 Agent CLI（`agy`、`codex`、`claude`、`gemini`、`custom`，全链路零 `sh -c`/`cmd /c`、位置 prompt 前置 `--` 防选项注入）；
  - Windows `LocalSystem` 服务态下探测与启动 Agent CLI 强制通过 `WTSQueryUserToken` + `CreateProcessAsUser` 降权至当前活动控制台用户并绑定 `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE` Job Object，自动安全解包 npm `.cmd` 垫片至 PE `node.exe`；新增 Windows ConPTY 实现并将三端 VT 终端升级支持备选屏（`?1049h/l`、`?47h/l`、`?1047h/l`）、DECSTBM 滚动区（`CSI r`）与全屏 TUI 控制序列；
  - 控制端设备列表与远控码入口均支持「远程桌面 | Agent CLI」切换，提供原生流式对话 UI（增量正文、代码块一键复制、可折叠思考与工具调用卡片、工作区目录浏览、历史会话续聊与停止按钮）以及一键携带 `conversation_id` 切换至受限原版 Agent PTY 终端；服务端 `prepareAndValidateSessionRequest` 升级为原始 JSON map 补丁以原样保留 `session_kind` 与未来扩展字段。
- 补齐全端 N4 国际化与语言切换：完成桌面端 N4 中文翻译、Android `values`/`values-zh` 对齐以及 iOS `DeskPeerCore` + `DeskPeerApp` 中英文 `L10n` 本地化，并在三端支持 `system` / `zh-Hans` / `en` 应用内语言切换。
- 修复本机设备自见与自控问题：综合活体 `managed-guest-code.json`、身份文件与公钥指纹识别本机，在桌面端 Classic/N4 设备列表自动隐藏本机，并在建连入口、远控码拨号与被控端 `deskpeer-agent` 实施三层硬拦截，防止自己控制自己。
- 修复 Windows 锁屏自动解锁 `Default → Winlogon` 桌面切换失败与句柄泄漏：解锁状态机在唤醒、`Space`/`SendSAS` 及键入前动态重新附着活动输入桌面，遇 `ERROR_ACCESS_DENIED` 先校验锁屏态避免误向已解锁桌面输入凭据，退出前切回原桌面关闭 `HDESK` 消除 `ERROR_BUSY` 句柄泄漏。
- 优化桌面端安全设置状态展示：无人值守 PIN 与 Windows 自动解锁凭据新增明确的「已配置 / 已启用」状态徽章与操作提示。

### English

- Add cross-platform **Remote Agent CLI Mode** (`session_kind="agent"`) across Server, macOS / Linux / Windows Agents, Desktop (Classic + N4), Android (N4), and iOS (N4):
  - Video-free, strictly sandboxed sessions (`AgentOnlyPermissions`: no screen capture, mouse/keyboard injection, clipboard, file transfer, or unrestricted login shell) over end-to-end encrypted WebRTC DTLS (`DataChannelAgent = "agent"`, `< 64 KiB` safe framing). Host Settings and `deskpeer-agent agents` CLI manage master enable, external guest access, explicit workspace allowlists (`Clean` + `EvalSymlinks` traversal/symlink containment), and built-in/custom Agent CLIs (`agy`, `codex`, `claude`, `gemini`, `custom`) with zero `sh -c`/`cmd /c` shell execution and `--` end-of-options prompt isolation;
  - Under Windows `LocalSystem` (`DeskPeerService`), both `--version` discovery and CLI/PTY execution drop strictly to the active console user via `WTSQueryUserToken` + `CreateProcessAsUser` with `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE` Job Objects and safe zero-shell npm `.cmd` shim resolution to PE `node.exe`. Added Windows ConPTY (impersonating the user token for `CreatePipe`/`CreatePseudoConsole`) and upgraded VT100/xterm emulation across Go, Android, and iOS with alternate screen buffers (`?1049h/l`, `?47h/l`, `?1047h/l`), DECSTBM scroll regions (`CSI r`), and full-screen TUI editing sequences;
  - All three controllers add a `Remote Desktop | Agent CLI` mode picker on both Devices and Remote Code entry points, with a native streaming Chat UI (incremental output, copyable code blocks, collapsible thinking & tool cards, workspace browser, conversation resume, and cancel) plus one-click switching (forwarding `conversation_id`) into a restricted Agent PTY. Updated `deskpeer-server` `prepareAndValidateSessionRequest` to patch raw JSON maps so `session_kind` and future protocol fields are preserved verbatim.
- Complete N4 internationalization and in-app language switching (`system` / `zh-Hans` / `en`) across Desktop, Android, and iOS (`DeskPeerCore` + `DeskPeerApp` `L10n`), guarded by `internal/repoguard` parity checks.
- Fix local self-device visibility and self-control loops: identify the local host using live `managed-guest-code.json`, identity files, and public-key fingerprints; hide the local device in Classic and N4 lists; and block self-control across Desktop connect, Remote Code dialing, and `deskpeer-agent` request validation.
- Fix Windows lock-screen auto-unlock across `Default → Winlogon` desktop transitions and eliminate `HDESK` handle leaks: re-attach the active input desktop at each unlock stage, check `!IsSessionLocked()` before retrying on `ERROR_ACCESS_DENIED` so credentials never leak into an unlocked desktop, and restore the original thread desktop before calling `CloseDesktop`.
- Surface explicit active/configured status badges for Unattended PIN and Windows auto-unlock credentials in Desktop Security Settings.

## 0.0.58

### 中文

- 修复 macOS 锁屏/解锁远控帧率骤降与画面冻结：Agent 每 250 ms 检测 Quartz 会话锁屏状态，锁屏时切换到 `CGDisplayCreateImage` 兼容抓帧（最高 15 fps 新鲜帧，编码器继续按目标 FPS 补帧），解锁后重建 ScreenCaptureKit；补齐 USB HID 小键盘 `0x53–0x67` 映射，修复 Windows 控制端在 macOS 锁屏密码框按小键盘数字失败的问题。
- 新增真实硬件解码能力探测与「自动 / 硬件 / 软件」三态模式（Desktop / Android / iOS）：Windows 仅在随包 FFmpeg 为当前 codec 实际报告 D3D11VA 时显示硬件选项，硬解失败会显式切回自动；Android 按 `MediaCodec.isHardwareAccelerated` 与 VP8 Main / VP9 Profile 0 / AV1 Main8 profile 门控；iOS 按 `VTIsHardwareDecodeSupported` 与 VP9 Profile 0 / AV1 Main 门控，VP8 保持软件解码。Hardware 模式不会静默回退 CPU，质量面板展示实际解码后端。
- 升级 Windows 随包 FFmpeg minimal runtime：libvpx 1.17.0、SVT-AV1 4.3.1、dav1d 1.5.5，启用 D3D11VA AV1/VP9 硬解与 `hwdownload`；新归档 SHA-256 为 `92247cfbecb85d0f5a38276a9b84eadfb2f1aedea324465f077b4f47301a8b0e`，并补齐 SVT-AV1 / dav1d 许可证与 SOURCE 信息。
- 移除用户可见的 ONIE 品牌，TURN 文案统一为通用 TURN；文档更新为广州控制面 `43.139.148.5`、广州 TURN `129.204.155.85` 与 Google HK TURN `35.215.173.32` 的 STUN/TURN 结构，`signal` / `turn` / `stun` 全部保持 DNS-only。
- 修复 Windows 服务态下托管 Agent guest-code 清理测试隔离，以及 WebSocket 审批测试在完整并行测试中的假超时；`go test ./...` 与 `go vet ./...` 全绿。

### English

- Fix macOS lock/unlock remote-control frame-rate collapse and frozen video: the Agent now checks the Quartz session lock state every 250 ms, switches to `CGDisplayCreateImage` fresh-frame capture while locked (up to 15 fps fresh frames while the encoder keeps nominal-FPS cadence), and rebuilds ScreenCaptureKit after unlock. Complete the USB HID keypad `0x53–0x67` mapping so Windows controllers can enter keypad digits into the macOS lock-screen password field.
- Add real hardware-decoder probing and explicit Auto / Hardware / Software modes across Desktop, Android, and iOS. Windows exposes Hardware only when the bundled FFmpeg reports D3D11VA for the active codec and explicitly falls back to Auto on failure; Android gates on `MediaCodec.isHardwareAccelerated` plus VP8 Main / VP9 Profile 0 / AV1 Main8 profiles; iOS gates on `VTIsHardwareDecodeSupported` plus VP9 Profile 0 / AV1 Main. Hardware never silently falls back to CPU, and the quality panel reports the actual backend.
- Upgrade the bundled Windows minimal FFmpeg runtime to libvpx 1.17.0, SVT-AV1 4.3.1, and dav1d 1.5.5, enabling D3D11VA AV1/VP9 decode plus `hwdownload`. The new archive SHA-256 is `92247cfbecb85d0f5a38276a9b84eadfb2f1aedea324465f077b4f47301a8b0e`, with SVT-AV1 / dav1d licenses and SOURCE information included.
- Remove user-visible ONIE branding and standardize TURN copy. Update deployment docs for the Guangzhou control plane (`43.139.148.5`), Guangzhou TURN (`129.204.155.85`), and Google HK TURN (`35.215.173.32`); keep `signal` / `turn` / `stun` DNS-only.
- Stabilize the Windows managed-Agent guest-code cleanup test isolation and the WebSocket approval test under full parallel test load. `go test ./...` and `go vet ./...` now pass.
## 0.0.57

### 中文

- 新增账号级自定义 STUN/TURN 中继支持与全套文档重构（Server / Agent / Desktop / Android / iOS，覆盖 Legacy 与 N4）：
  - 支持「官方 Signal + 自建 STUN/TURN」与「自建 Signal + 账号级自建 STUN/TURN」两种模式，提供「合并模式（与官方节点共同自动测速择优）」和「仅自建模式」；
  - 服务端新增 `GET/PUT/DELETE /api/v1/ice/custom`，密钥以 AES-256-GCM 绑定账号 AAD 加密落库且接口永不回传明文，并在合并模式下为各节点独立签发凭证；Go / Android / iOS 三端按节点凭证拆分 WebRTC `ICEServer`，并在设置页提供表单校验、节点增删改与一键保存测速；
  - 新增仅部署中继的 `deploy/docker/docker-compose.turn-only.yml`，全面重构中英文 `README`、`docs/self-hosting`、`docs/agent` 与 `deploy/docker/README`。
- 全面优化视频帧率稳定性与编解码码控（Windows / macOS / Linux Agent 与 Desktop 控制端）：
  - 统一所有原始采集管道（macOS ScreenCaptureKit、Windows DXGI，含 `libvpx-vp9` / `libvpx` / `libsvtav1` / 硬件 AV1）按标称 `1/fps` 单调无漂移节拍出帧，彻底消除 VP9/VP8 静帧 500 ms 塌陷至 2 fps 的问题；
  - Windows DXGI 推流期间启用 `winmm.dll!timeBeginPeriod(1)` 1 ms 定时器精度并引入三缓冲异步管道写入器，解决 15.625 ms 时钟量化与大帧同步写管道把 60 fps 砍半至 ~31.7 fps 的瓶颈；
  - `libsvtav1` 开启 `rtc=1`（TURN 2.8M 关键帧 349–753 KB 降至 35 KB，提速 ~18%）；放宽 `libvpx-vp9` / `libvpx` `qmax` 并新增 `-overshoot-pct 15`、`-max-intra-rate`、`-static-thresh 1` 与 250 ms VBV 缓冲（关键帧缩减 4×–5×，60 fps 静帧仅 ~32 kbps）；
  - Agent 将 RTP 发包平滑从 FFmpeg `stdout` 读流解耦到异步队列，桌面控制端将 1 秒状态栏 FPS 刷新合并入帧回调减少主线程重排。
- 修复 Windows 10 企业版/LTSC 2019（1809 / Build 17763，`disablecad=0`）与 Windows 11 的系统服务 `Ctrl+Alt+Del`、自动解锁、断开锁屏与隐私黑屏问题：
  - 新增 `LocalSystem` 专用 Session 0 控制命名管道（`\\.\pipe\DeskPeerServiceControl`），由 `deskpeer-service.exe` 在 Session 0 原生代执行 `SendSAS` 与跨会话锁屏（含 `WTSDisconnectSession` 兜底及 `WTSSessionInfoEx` 双重校验）；
  - 修复 `LocalSystem` 托管 Agent 日志固定落盘（`C:\ProgramData\DeskPeer\service-agent.log`）与单实例锁系统态优先权，解决服务升级后反复 `exit_code=3` 互踢；
  - 修复 Windows 10/11 自动解锁：`DisableCAD=0` 自动先发 Session 0 SAS 越过按 `Ctrl+Alt+Del` 界面、改用非零鼠标位移唤醒屏幕、补齐 25 ms 按键时序与焦点就绪等待，并通过标准 ASCII VK + Caps Lock 补偿规避键盘布局/IME 丢字；
  - 隐私黑屏新增三层防护：桌面端设置页拒绝低于 Win10 2004（Build 19041）的主机开启、Windows Agent 在 `gdigrab` 下禁开黑屏，DXGI 实时检测 `ProtectedContentMaskedOut` 与全黑帧并自动熔断关闭恢复画面。
- 全端在线更新升级多连接分段并发下载并修复 Windows 覆盖安装重登（Desktop / Android / iOS）：
  - 桌面端启用 6 路、Android/iOS 启用 4 路独立 HTTP/1.1 分段并发下载与断点续传，支持 60 秒代理 singleflight 缓存、15–20 秒短停滞探测、按有效下载进度重置重试预算及 CDN 过期签名自动回源刷新；消除 iOS 逐字节异步读取开销，桌面端 N4 更新抽屉新增速率/ETA、取消与失败重试/GitHub 入口；
  - 修复 Windows `LocalSystem` 轮换 `service-session.json` 时原子替换剥离交互用户 DACL、启动恢复受 `START_PENDING` 门禁阻断及未登录态误删有效服务会话导致的覆盖安装重登问题。

### English

- Add account-scoped custom STUN/TURN relay support and overhaul bilingual documentation across Server, Agent, Desktop, Android, and iOS (Legacy and N4 UIs):
  - Support both "Official Signal + self-hosted STUN/TURN" and "Self-hosted Signal + per-account custom STUN/TURN" in either Merge mode (auto-probed alongside official relays) or Custom-Only mode;
  - Add `GET/PUT/DELETE /api/v1/ice/custom` with per-user AES-256-GCM AAD-bound secret encryption, masked API responses, and per-node signed credentials in Merge mode; split WebRTC `ICEServer` entries per credential across Go, Android, and iOS and add custom ICE management + save-and-probe UIs on all clients;
  - Add `deploy/docker/docker-compose.turn-only.yml` and restructure bilingual `README`, `docs/self-hosting`, `docs/agent`, and `deploy/docker/README`.
- Overhaul streaming frame-rate stability and encoder rate control across Windows, macOS, and Linux agents plus the Desktop receiver:
  - Pace all raw-pipe encoders (macOS ScreenCaptureKit & Windows DXGI across `libvpx-vp9`, `libvpx`, `libsvtav1`, and hardware AV1) at steady nominal `1/fps` with a drift-free monotonic `rawFramePacer` and `-fps_mode passthrough`, eliminating VP9/VP8 idle collapses to 2 fps;
  - Enable `winmm.dll!timeBeginPeriod(1)` and a triple-buffered `asyncRawPipeWriter` in Windows DXGI capture, lifting 60 fps delivery from ~31.7 fps (under 15.625 ms timer quantization + synchronous pipe writes) to steady 60 fps;
  - Enable SVT-AV1 `rtc=1` (cutting 2.8 Mbps TURN keyframes from 349–753 KB to 35 KB with ~18% faster encoding) and retune `libvpx-vp9`/`libvpx` (`qmax`, `-overshoot-pct 15`, `-max-intra-rate`, `-static-thresh 1`, 250 ms VBV, 3 s GOP) to cut keyframe spikes 4×–5× while keeping static 60 fps at ~32 kbps;
  - Decouple RTP packet pacing from FFmpeg stdout reading via a bounded async queue and coalesce Desktop's 1-second FPS status text update into existing frame UI updates.
- Fix Windows 10 Enterprise / LTSC 2019 (1809, Build 17763, `disablecad=0`) and Windows 11 `Ctrl+Alt+Del`, auto-unlock, auto-lock on disconnect, and privacy curtain:
  - Add a `LocalSystem`-only Session-0 named pipe (`\\.\pipe\DeskPeerServiceControl`) so `deskpeer-service.exe` executes `SendSAS` and cross-session locking (with `WTSDisconnectSession` fallback and `WTSSessionInfoEx` verification) directly in Session 0;
  - Route `LocalSystem` agent diagnostics to a protected `C:\ProgramData\DeskPeer\service-agent.log` and give signed-in `LocalSystem` agents instance-lock priority to stop `exit_code=3` loops after service restarts;
  - Fix Win10/11 auto-unlock with Session-0 SAS when `DisableCAD == 0`, non-zero mouse wake nudges, 25 ms key holds, LogonUI focus waits, and canonical ASCII VK + Caps Lock compensation;
  - Enforce 3-layer privacy curtain safety: reject unsupported hosts (< Build 19041) in Desktop settings, disallow `gdigrab` curtains in Agent, and trip a live DXGI black-frame / `ProtectedContentMaskedOut` circuit breaker that disables the curtain and notifies viewers.
- Upgrade in-app updaters to multi-connection HTTP/1.1 segmented downloads and fix Windows reinstall re-login across Desktop, Android, and iOS:
  - Add 6-way (Desktop) and 4-way (Android/iOS) HTTP/1.1 segmented concurrent downloads with persistent range resume, 60 s singleflight proxy caching, 15–20 s stall detection, progress-based retry resets, expired CDN signature re-resolution, and streaming `URLSessionDataDelegate` reads on iOS; update Desktop N4 updater drawer with speed/ETA, cancel, retry, and GitHub fallback links;
  - Preserve existing DACLs during Windows `sessionstore` atomic renames with service-side ACL healing, allow reading `service-session.json` while `DeskPeerService` is `START_PENDING`, and stop startup guest-mode sync from deleting valid persisted service sessions.

## 0.0.56

### 中文

- 新增服务端 Docker 化部署与 GHCR 多架构镜像发布：提供 `Dockerfile`、`deploy/docker/`（`docker-compose.yml`、`server.env.example`、`turnserver.conf.example` 与中英文指南），并在发布流水线自动构建推送 `ghcr.io/syngnat/deskpeer-server`（`linux/amd64`、`linux/arm64`）；全面升级中英文 `README` 与 `docs/self-hosting` 文档，区分国内云厂商（阿里云 DNS / 腾讯云 DNSPod）与 Cloudflare 解析示例，新增纯公网 IP（Let's Encrypt IP 证书）自部署指南。
- 新增独立 Linux 无桌面 Agent 发行包（`amd64` + `arm64`）与纯 CLI 终端 + 文件传输模式（Go / Desktop / Android / iOS，覆盖 Legacy 与 N4）：
  - `deskpeer-agent` 新增 `login`（支持 `--config` 首次创建与 Unix TTY 无回显密码输入）与 `status [--json]`，发布 `deskpeer-agent-${VERSION}-linux-{amd64,arm64}.tar.gz`（内置 `install.sh`、`deskpeer-xvfb.sh`、`deskpeer-agent.service` 与静态 FFmpeg）；
  - Linux 无 `DISPLAY`/`WAYLAND_DISPLAY` 自动进入纯 CLI 无桌面模式（跳过视频采集，零 CGO 纯 Go PTY 桥接 `terminal` DataChannel 并保留 `files` 文件传输）；Desktop、Android、iOS 控制端均新增交互式 VT100/ANSI 终端界面、快捷按键条、自适应窗口 `resize` 与 33ms 刷新节流。
- 修复 Windows 安全桌面（UAC / 锁屏 / `Ctrl+Alt+Del`）误断线与多屏主屏默认对齐（Agent / Desktop / Android / iOS）：新增非致命错误码 `desktop_unavailable` 取代致命 `video_failed`，三端 Legacy + N4 统一展示顶部警告横幅并在恢复出帧后自动收起；Windows `LocalSystem` 托管 Agent 启用独立桌面附着线程 DXGI 采集并持续确保 `SoftwareSASGeneration`；多显示器场景下 Agent 与三端统一默认打开 `Primary == true` 主屏幕。
- 修复双屏 Windows 隐私黑屏致远控全黑、自动解锁锁屏与断开自动锁屏失效问题：Windows 隐私黑屏校验 Win10 2004+（Build 19041），按每个物理显示器创建独立黑屏窗并回读验证 `WDA_EXCLUDEFROMCAPTURE`，DXGI 遍历全部显卡适配器适配双显卡外接屏；N4 设置页补齐「可信设备连接时自动解锁锁屏」开关并在保存凭据时自动启用 `AutoUnlock`，防旧版服务端与移动端偏好覆写 `auto_lock_on_disconnect`；Windows 自动解锁改用 `VkKeyScanW`+硬件扫描码适配 Windows Hello PIN 并支持唤醒重试，`LocalSystem` 断开自动锁屏原生调用 `deskpeer-agent lock-screen`（`LockWorkStation`）且 `control` 断开即触发。

### English

- Add Dockerized self-hosted server deployment and multi-arch GHCR image publishing: introduce `Dockerfile`, `deploy/docker/` (`docker-compose.yml`, `server.env.example`, `turnserver.conf.example`, and bilingual docs), and automated `linux/amd64,linux/arm64` publishing to `ghcr.io/syngnat/deskpeer-server`; overhaul bilingual `README` and `docs/self-hosting` guides with vendor-neutral DNS rules, separate examples for domestic CN cloud DNS (Alibaba Cloud DNS / Tencent Cloud DNSPod) vs. Cloudflare, and an IP-only self-hosting path using Let's Encrypt IP certificates.
- Add standalone Linux Headless Agent packages (`amd64` + `arm64`) and Pure-CLI Headless Terminal + File Transfer mode across Go, Desktop, Android, and iOS (both Legacy and N4 UIs):
  - Add `deskpeer-agent login` (creating missing `--config` files on first run with no-echo Unix TTY password prompts) and `deskpeer-agent status [--json]`, publishing `deskpeer-agent-${VERSION}-linux-{amd64,arm64}.tar.gz` with `install.sh`, `deskpeer-xvfb.sh`, `deskpeer-agent.service`, and static FFmpeg;
  - Auto-detect monitorless Linux hosts without `DISPLAY`/`WAYLAND_DISPLAY`, skipping video capture to bridge a zero-CGO pure-Go PTY over the `terminal` DataChannel while keeping `files` transfer active; add interactive VT100/ANSI terminal views, soft key strips, dynamic PTY resize, and 33ms coalesced UI refreshes across Desktop, Android, and iOS.
- Fix Windows secure desktop (`UAC` / lock screen / `Ctrl+Alt+Del`) fatal disconnects and multi-monitor primary display selection across Agent, Desktop, Android, and iOS: emit non-fatal `desktop_unavailable` warnings rendered in both Legacy and N4 UIs and cleared automatically once frames resume; enable desktop-attached DXGI capture and `SoftwareSASGeneration` maintenance under Windows `LocalSystem`; align default monitor selection to `Primary == true` across Agent and all three controllers.
- Fix dual-monitor Windows privacy curtain blacking out remote viewers, auto-unlock on connect, and auto-lock on disconnect: enforce Windows 10 2004+ (Build 19041), create one `WDA_EXCLUDEFROMCAPTURE` curtain window per physical monitor with read-back verification, and enumerate all DXGI adapters for multi-GPU setups; add the missing N4 Settings `AutoUnlock` toggle (auto-enabling on credential save) and protect `auto_lock_on_disconnect` from legacy-server or mobile preference overwrites; improve Windows Hello PIN typing (`VkKeyScanW` + hardware scan codes + wake retry) and run native `deskpeer-agent lock-screen` (`LockWorkStation`) immediately on `LocalSystem` disconnect.

## 0.0.55

### 中文

- 全面优化帧率稳定性、720p/1080p 清晰度与 90/120 FPS 适配：Agent 新增按目标码率整形的 RTP 发包平滑器、编码器重启 3 秒冷静期、乘性降/升丢包自适应、重配置防抖合并与 ~0.3 bpp 质量上限，消除关键帧突发丢包与反复重启；有效帧率夹紧被采集显示器真实刷新率（含 macOS ProMotion 兜底），SVT-AV1 与硬件 AV1 原始采集管道按标称帧率补帧，显著提升 1080p 静态/低动态画面清晰度；修复分辨率与刷新率相同的双显示器切换时未重启采集的问题。
- 新增多 TURN 节点自动择优/手动切换与动态节点带宽限速（Server / Agent / Desktop / Android / iOS，覆盖 N4 与旧版界面）：服务端支持 `DESKPEER_TURN_LABELS` 与 `DESKPEER_TURN_MAX_KBPS`（`1000–1000000` kbps，支持 1 Mbps–1 Gbps），下发 `turn_nodes`；三端控制端支持并发 UDP STUN/TCP 测速、自动最低延迟择优与手动锁定节点，并优先单跳中继减半服务器负载；Agent 的中继码率上限、帧率上限（`<8M` 30 fps / `<16M` 60 fps / `≥16M` 120 fps）、Sharp Text 4:4:4（`≥12M` 开放）、文件传输限流与发包整形，以及三端控制界面码率滑块、预设挡位和 `TURN ≤ X Mbps` 徽标均随当前 TURN 节点动态伸缩，窄带节点（≤ 4 Mbps）临时调节不会覆盖 P2P 持久化码率偏好。
- 新增软编速度档自动按性能选档与手动切换（Desktop / Agent / Android / iOS）：默认按被控端 CPU 核数/架构与像素率自动选档（`libsvtav1` preset 8/9/10，高配/低像素率启用屏幕内容工具），持续编码落后时自动降档；三端控制会话菜单新增「自动 / 清晰 / 均衡 / 极速」切换并展示实时生效档位。
- 修复跨平台快捷键与移动端控制体验：桌面端双向支持 Windows/Linux ↔ macOS 自动 `Cmd↔Ctrl` 互换，新增零 CGO Windows 低级键盘钩子（`WH_KEYBOARD_LL`）在活跃会话窗口内捕获 `Win+C/V/Z/A/Space/Tab` 等组合键并去重 `WM_CHAR`，在 Legacy/N4 动作菜单暴露 `Cmd↔Ctrl` 开关，同时修复 macOS `CGEvent` 修饰键发送 `kCGEventFlagsChanged` 与无条件标志位归零；Android 与 iOS（Legacy + N4）快捷键条/修饰键统一按远端平台（`targetPlatform`）动态生成，修复 Android 锁定修饰键下拼音/Gboard 组字无法触发快捷键，Windows 非 `LocalSystem` 服务态下执行 `Ctrl+Alt+Del` 回报明确错误提示。

### English

- Stabilize streaming frame rate, 720p/1080p sharpness, and 90/120 FPS behavior: add target-bitrate RTP packet pacing, a 3-second post-restart RTCP/PLI settle window, multiplicative loss adaptation, debounced video reconfiguration, and a ~0.3 bpp quality ceiling in `deskpeer-agent`; clamp effective FPS to the captured monitor's real refresh rate (including macOS ProMotion fallback), feed nominal-rate keepalive frames to SVT-AV1 and hardware AV1 raw pipelines for crisp 1080p text, and restart capture when switching between identical-mode dual monitors.
- Add multi-TURN relay node selection (Auto lowest-RTT / Manual pin) and dynamic per-node bandwidth scaling across Server, Agent, Desktop, Android, and iOS (both N4 and legacy UIs): advertise `turn_nodes` with `DESKPEER_TURN_LABELS` and `DESKPEER_TURN_MAX_KBPS` (`1,000–1,000,000` kbps, scaling from 1 Mbps up to 1 Gbps), prefer single-leg relay to halve TURN bandwidth load, dynamically scale Agent bitrate/FPS/Sharp Text 4:4:4/file-transfer caps and RTP pacing to the active TURN node, and adapt controller bitrate sliders, presets, and `TURN ≤ X Mbps` badges without clobbering saved P2P preferences on low-bandwidth (`<= 4 Mbps`) nodes.
- Add automatic performance-based software encoder speed selection with manual override (`Auto / Quality / Balanced / Fast`) across Desktop, Agent, Android, and iOS, mapping to `libsvtav1` presets 8/9/10 with runtime throughput step-down and active-speed telemetry.
- Fix cross-OS shortcuts and mobile input: enable bidirectional `Windows/Linux <-> macOS` automatic `Cmd<->Ctrl` swapping, add a zero-CGO Windows `WH_KEYBOARD_LL` hook to capture `Win` chords while the remote session window is active and focused (with `WM_CHAR` deduplication and Legacy/N4 `Cmd<->Ctrl` toggles), fix macOS `CGEvent` modifier `FlagsChanged` and explicit flag clearing, drive Android/iOS (Legacy + N4) shortcut strips and modifier chips from `targetPlatform`, trigger locked-modifier shortcuts during Android IME composition, and surface clear Windows SAS errors when the LocalSystem service is unavailable.

## 0.0.54

### 中文

- 移除 TURN 中继 720p 分辨率硬限制：被控端在 TURN 中继模式下不再强制降分辨率至 `1280×720`（保留全局 `2560×1440` 编码器上限与帧率/码率保护策略），并移除桌面端状态栏与显示菜单中的 `TURN relay cap 720p` 提示。
- 全端将「码率上限」与「视频编码格式」从客户端设置页移至远控会话菜单（Desktop / Android / iOS，覆盖 N4 与旧版界面）：在控制会话的显示/画质菜单中实时调节码率（滑块 + 预设档位 + 自动）与编码格式，改动立即下发 `video.settings` 并同步持久化到账号偏好；设置页收拢为连接与通道等低频默认项。
- 全端控制画面菜单新增「展开所有窗口」与「显示桌面」一键系统操作（Desktop / Agent / Android / iOS）：新增跨端控制协议 `system.action`（`show_all_windows` / `show_desktop`）与 `permissions.system_actions` 能力通告，Windows / macOS / Linux 被控端原生触发系统视图/桌面切换，连接旧版被控端时自动回退至平台快捷键。
- 落地全端 N4 瓷感（Ceramic）前端体系与 UI 架构护栏：Desktop、Android 与 iOS 统一 `ui-spec` 跨端设计 Token 与动效规范，保留旧版界面回退并修复 iOS 远控会话系统输入法桥接编译问题。

### English

- Remove the hard 720p resolution cap over TURN relay: `deskpeer-agent` no longer forces TURN relay streams down to `1280×720` (while keeping the universal `2560×1440` codec cap and relay FPS/bitrate protections), and desktop session status/toolbar UI removes the obsolete `TURN relay cap 720p` badge.
- Move bitrate cap and video codec controls from client Settings into active remote-control session menus across Desktop, Android, and iOS (both N4 and legacy UIs): live adjustments immediately send `video.settings` and sync to account preferences (`default_codec`, `bitrate_cap_mbps`), leaving Settings focused on low-frequency connection and channel defaults.
- Add "Show All Windows" and "Show Desktop" one-click system actions to remote session menus across Desktop, Agent, Android, and iOS via `system.action` (`show_all_windows` / `show_desktop`) and `permissions.system_actions` capability advertisement, with automatic per-OS shortcut fallback for legacy agents.
- Roll out the cross-platform N4 Ceramic UI system and automated `repoguard` UI architecture guardrails across Desktop, Android, and iOS with legacy UI fallback and iOS session IME bridge fixes.

## 0.0.53

### 中文

- 加固 Windows 系统服务安全边界与稳定性：为 `LocalSystem` 态 `deskpeer-agent` 增加 `service-agent.json` 环境变量严格白名单并强制 `ffmpeg.exe` 仅从可执行文件同目录解析，阻断非提权用户借配置劫持提权；收紧 `C:\ProgramData\DeskPeer` 目录 ACL（去除 `FILE_DELETE_CHILD` 保护 `service.log`/`unlock-cred.bin`，仅在未配置 `OwnerSID` 时回落活动控制台用户 SID，且不再覆盖空 SID）；修复 `sessionRunner` 因每 ~15 分钟 `service-session.json` 令牌刷新而误杀在线 Agent 的严重缺陷；将 `.yield` 协作让锁前置到 `OpenProcess` 校验之前以真正打通非提权→`LocalSystem` 跨权限交接，禁止 `shareOnly` 服务态强杀已登录用户态实例并对退出码 `3` 实行退避，同时在认证/刷新令牌前先无损探测实例锁避免烧毁单次 Refresh Token；修复 `waitManagedAgent` 过期子进程误重启、`enableWindowsService` 失败未回退、`SaveCredential` 先落盘后设 ACL 窗口，以及 NSIS 升级停服轮询等待与条件重启。
- 增强多线出口（Multi-WAN / 多公网 IP）与移动端对抗对称 NAT 的 P2P 打洞能力（Go / Android / iOS）：Go 侧 `hardNATPuncher` 按公网 IP 去重本地 `srflx` 套接字（单出口 4 STUN 零放大、双出口自动覆盖双 WAN 套接字）、在 `ObserveRemoteSrflx`（上限 `6`，每 IP 最多 `2`）与生日打洞槽位（`512` 套接字 + 为第二公网 IP 预留 `192` 套接字）防多候选饿死第二出口 IP；Android 与 iOS `PeerNatPunchPlanner` 新增面向 `symmetric-random`（主出口 5 波 320 端口、副出口 5 波 160 端口）与 `unknown`（1.5s 延后试探，不干扰正常 Cone↔Cone）的多 IP 随机生日打洞，并将 P2P 弱连通期 ICE 探测间隔收紧至 `15ms / 20ms`，使手机端直连多出口/随机对称 NAT Windows 无需 TURN 也能完成生日碰撞打通。
- 加固全端 NAT 探测与 IPv6 优先直连（Go / Android / iOS）：对 Offer/Answer SDP 内嵌 `a=candidate:` 行同步执行过滤、优先级重塑与打洞观测，彻底防止原始未降权 IPv4 候选在 Pion/libwebrtc 中永久锁定优先级；将优先级阶梯调整至 RFC 8445 `prflx (110)` 之上（IPv6 host `126` > IPv6 punch `120` > IPv6 srflx `116` > IPv4 host cap `112` > prflx `110` > IPv4 srflx `100` > TCP `99`），并优化双栈等待窗口（Host `250ms` / Srflx `450ms` / Prflx `650ms`）；修复 `natprobe` 主节点 `:3478→:3479` 回退未更新 `pAddr` 导致的对称 NAT 误判、同 IP 回退覆盖多出口 CGNAT、`WaitOrCached` 主键缓存抖动，以及 Android/iOS 缓存代际隔离、DNS 超时保护与 `:3479`/`sameHostAlt` 对齐；修复 IPv6 `srflx` 污染 IPv4 打洞端口、`%zone` 候选漏检、RFC 6890 保留网段与 `.local` mDNS 误判，并补充 Agent/Probe ICE 缓冲与 IPv6 优先队列发送。
- 加固全端应用内更新断点续传与完整性校验（Go / Android / iOS）：桌面端将停滞超时与用户取消彻底解耦（新增 `ErrDownloadStalled` 不再误删 90% `.part` 缓存）、串行化取消与重下防 Windows 文件锁冲突、为 HTTP 重定向增加 `CheckRedirect` 阻止 HTTPS 降级，并按 `L-005` 拆分 `internal/updatecache`；iOS 改为 SHA-256 强制 fail-closed（校验和缺失或元数据丢失一律拒收并持久化至 `Application Support`）、修复 `BackgroundIpaDownloader` 任务 ID 竞态/线程安全/过期预签名 URL `403` 自动重下及 `URLError(.cancelled)` 清理；Android 隔离每任务取消标记、修复 `finally` 误清活跃任务与协程取消；三端统一强 ETag `If-Range`、`206` 一致性校验、`Content-Range` 边界与子分段续传、`Accept-Encoding: identity`、单段安全文件名校验及 1 GiB 上限保护。
- 修复 macOS ScreenCaptureKit 采集、编解码切换与 90/120 FPS 端到端缺陷：显式切换编码时同步清零 `videoFrameSent`/`videoFrameAt`/PLI 风暴计数防止 2.4 秒循环重启；为 iOS 开启 `CADisableMinimumFrameDurationOnPhone` 并动态提高 `MTKView.preferredFramesPerSecond` 真正解锁 ProMotion 90/120 FPS，优化 `SessionQualitySheet` 4 档帧率自适应网格防小屏截断；收紧 macOS SCK 启动等待（`4.5s` 且响应 `ctx` 取消、超时/权限错误不再盲目重试）、对齐 BT.709 `colorMatrix` 与 `SCStreamFrameInfoStatus` 过滤、升级 macOS 14+ `captureSampleBufferWithFilter:` 静止首帧并补齐 macOS 13 兜底、为 `libsvtav1` 启用 `100ms` keepalive 与原生采集首帧超时分层；修复桌面端切屏重置 90/120 FPS 回 60 FPS、工具栏编码下标越界保护、Android/iOS 快速回退被当作过期状态丢弃、macOS 真实刷新率读取与 90/120 FPS P2P 自动码率加成。

### English

- Harden Windows system service security and lifecycle: enforce a strict `LocalSystem` allowlist on `service-agent.json` env vars and restrict `ffmpeg.exe` resolution to the executable directory to eliminate standard-user-to-SYSTEM LPE; drop `FILE_DELETE_CHILD` from the user ACE on `C:\ProgramData\DeskPeer`, stop unioning unrelated console users onto an explicit `OwnerSID`'s `service-session.json`, and stop stripping DACLs when no user SID is present; fix `sessionRunner` killing healthy agents every ~15 minutes on `service-session.json` token refresh; perform cooperative `.yield` handoff before `OpenProcess` verification so non-elevated-to-`LocalSystem` takeover works, prevent `shareOnly` service instances from preempting live signed-in agents with exit-code-3 backoff, and probe the instance lock non-destructively before rotating single-use refresh tokens; fix superseded `waitManagedAgent` respawns, `enableWindowsService` error fallback, `SaveCredential` pre-write DACL protection, and NSIS service-stop polling with conditional restart.
- Strengthen Multi-WAN (multi-public-IP) and mobile-vs-symmetric-NAT P2P hole punching across Go, Android, and iOS: deduplicate Go `hardNATPuncher` local `srflx` sockets per distinct public IP (avoiding single-WAN amplification across multiple STUN servers while retaining one socket per WAN on Multi-WAN hosts), cap remote targets per IP (`max 2/IP`, `6` total) and reserve a dedicated `192`-socket birthday slot for a second WAN IP alongside `512` primary birthday sockets; extend Android and iOS `PeerNatPunchPlanner` to run multi-IP random birthday port sprays against `symmetric-random` (`320` primary / `160` secondary ports across 5 waves) and delayed speculative punching (`>= 1.5s`) against `unknown` peers with faster P2P weak-connectivity ICE pacing (`15ms / 20ms`).
- Harden NAT probing and IPv6-first direct P2P across Go, Android, and iOS: filter, reprioritize, and observe embedded Offer/Answer SDP `a=candidate:` lines so raw uncapped IPv4 candidates never lock in higher priority; rebalance RFC 8445 type preferences above `prflx (110)` (`126 > 120 > 116 > 112 > 110 > 100 > 99`) with `250ms/450ms/650ms` acceptance waits; fix `natprobe` `:3478 -> :3479` fallback updating `pAddr`, same-IP fallback clobbering multi-IP CGNAT, primary-key cache churn, and Android/iOS generation counters, bounded DNS resolution, `NWPathMonitor` invalidation, and `:3479`/`sameHostAlt` parity; prevent IPv6 `srflx` poisoning IPv4 punch state, strip `%zone` IDs, reject RFC 6890 non-global / IPv4-mapped IPv6 and skip `.local` mDNS rewriting, and buffer/sort Agent and Probe ICE candidates IPv6-first.
- Harden resumable in-app update downloads across Go, Android, and iOS: decouple stall timeouts (`ErrDownloadStalled`) from user cancellation so stalls preserve `.part` caches, serialize desktop install/purge against cancel+restart races, enforce HTTPS-safe `CheckRedirect`, and modularize `internal/updatecache` under `L-005`; make iOS SHA-256 verification strictly fail-closed with `Application Support` metadata persistence, fix `BackgroundIpaDownloader` task-ID races, MainActor hashing, expired pre-signed URL `403` auto-retry, and `URLError(.cancelled)` cleanup; fix Android coordinator job clobbering and coroutine cancellation; align strong-ETag `If-Range`, `206` validator/size checks, `Content-Range` bounds and bounded sub-ranges, `Accept-Encoding: identity`, safe filename containment, and 1 GiB caps across all three clients.
- Fix macOS ScreenCaptureKit, codec fallback, and 90/120 FPS end-to-end gaps: reset `videoFrameSent`/`videoFrameAt`/PLI counters on explicit codec switches to avoid 2.4s restart loops; unlock iOS ProMotion 90/120 FPS via `CADisableMinimumFrameDurationOnPhone` and `MTKView.preferredFramesPerSecond`, with a responsive adaptive FPS chip grid in `SessionQualitySheet`; make macOS SCK startup ctx-cancelable within `4.5s` without blind timeout/TCC retries, set BT.709 `colorMatrix`, filter `SCStreamFrameInfoStatus`, adopt macOS 14+ `captureSampleBufferWithFilter:` with macOS 13 fallback, use `100ms` SVT-AV1 keepalive, and tighten native-capture first-frame timeouts without cascading `disableNativeCapture` resets; preserve user 90/120 FPS across desktop monitor switches, guard toolbar codec indices, fix mobile fast-fallback stale-status suppression, report real macOS display refresh rates, and scale P2P auto bitrate for 90/120 FPS.

## 0.0.52

### 中文

- 修复 Windows 临时远控码每 ~10 秒频繁轮换、连入 2 秒即 `peer disconnected` 及账号设备误报离线：移除 `deskpeer-service` 与 `SaveCredential` 对 `C:\ProgramData\DeskPeer` 目录 ACL 的 `SY+BA` 覆盖，服务启动、重装与控制台会话切换自动自愈当前用户 SID 对目录及 `service-agent.json`/`service-session.json` 的读写权限；`deskpeer-agent` 改为先完成账号/Refresh 鉴权再抢占单实例锁（401 不再强杀健康托管实例），新增 `.yield` 协作让锁以解除 `LocalSystem` `shareOnly` 进程与非提权用户态账户 Agent 之间的互锁死锁；修复 `finishAuth` / `restoreSession` 早于用户态设置拉起匿名模式不被替换的问题，并在 NSIS 升级安装后自动拉起 `DeskPeerService` 完成无感自愈。
- 修复国内无第二公网 STUN 节点下的 NAT 误判并优化 P2P 穿透：收紧跨海 STUN 探测预算并将独立国内 STUN 节点（`stun.chat.bilibili.com:3478`）设为 Go / Android / iOS 三端首选回退，防止失效次节点拖垮整个探针；修复 `natprobe` 将同主机 `port+1` 同端口结果误覆写为 `TypeCone` 的缺陷（准确保留 ADM / 多出口对称 CGNAT 为 `symmetric-random` 以便正确触发打洞），同步复用主节点暖缓存并将移动端 P2P 建连宽限期对齐至 `18s`。
- 新增全端 IPv6 优先直连方案（Go / Android / iOS）：过滤 ULA / 代理 Fake-IPv6（`fc00::/7`）、链路本地、Teredo 与 6to4 地址后，按 RFC 8445 对全局单播 IPv6（`2000::/3`）UDP `host`/`srflx` 候选自动提权且优先队列发送；Pion 侧设置 `SrflxAcceptanceMinWait(250ms)` 留出 IPv6 握手窗口，并通过 `ObserveRemoteIPv6` 主动向对端 IPv6 发送 ICE STUN 探针穿通家用路由有状态 SPI 防火墙，在双栈条件下优先走直连 IPv6、单栈场景无缝回落 IPv4。
- macOS ScreenCaptureKit 静止首帧与编解码回退加固：放宽 `SCStream` 启动等待并注入静止桌面第 1 帧种子画面，自动降级或手动切换编解码时重置停顿状态防止锁死，将 Android / iOS 首帧 Watchdog 分别对齐为 AV1 `17s` / VP9·VP8 `12s`。
- 开放 `90 FPS` 与 `120 FPS` 高帧率选项并支持全端更新包断点续传：协议与三端控制界面扩展 `30 / 60 / 90 / 120 FPS`（P2P 下最高 `120 FPS`，默认仍为 `60 FPS`）；Desktop、Android 与 iOS 更新下载器支持断点续传与校验缓存。

### English

- Fix Windows ~10s guest-code churn, `<2s` session `peer disconnected` drops, and false offline state: stop `newServiceLogger` and `SaveCredential` from overwriting `C:\ProgramData\DeskPeer` directory ACLs to `SY+BA`-only, auto-heal shared directory and JSON ACLs on service startup, reinstall, and console session changes, pass `--owner-sid` on service install, and auto-start `DeskPeerService` after NSIS upgrades; authenticate `deskpeer-agent` before acquiring the instance lock so 401 failures never kill a healthy running agent, add cooperative `.yield` lock handoff between `LocalSystem` `shareOnly` and non-elevated account agents, and ensure `managedAgentState` replaces stale `shareOnly` subprocesses upon sign-in.
- Fix multi-IP / ADM NAT misclassification and domestic STUN fallback: tighten cross-region secondary STUN budget and prioritize `stun.chat.bilibili.com:3478` as the first domestic fallback across Go, Android, and iOS; stop overwriting distinct-IP STUN mismatches to `cone` from same-host `port+1` equal-port replies (preserving ADM and multi-IP symmetric NAT classification while retaining primary-host warm-cache fallback), and align mobile P2P grace windows to `18s`.
- Add IPv6-first direct P2P across Go, Android, and iOS: filter ULA/Fake-IPv6 (`fc00::/7`), link-local, Teredo, and 6to4 candidates while prioritizing global unicast IPv6 (`2000::/3`) UDP `host`/`srflx` candidates ahead of IPv4 and sorting buffered candidates IPv6-first; add `SrflxAcceptanceMinWait(250ms)` plus `ObserveRemoteIPv6` SPI pinhole probing on Go so dual-stack peers reliably prefer direct IPv6 paths when available.
- Harden macOS ScreenCaptureKit static-frame startup and codec switching: extend `SCStream` startup timeout, inject an initial seed frame when desktop pixels are static, reset capture fallback lockouts when switching codecs, and raise Android/iOS first-frame watchdogs (`17s` AV1 / `12s` VP9·VP8).
- Add `90 FPS` and `120 FPS` streaming options and resumable app update downloads across Desktop, Android, and iOS (keeping `60 FPS` default and `<= 30 FPS` over TURN/above-1440p).

## 0.0.51

### 中文

- 重构被控端侧边悬浮球与展开面板：修复 Windows 11 DWM 8 DIP 圆角与原 18px 内圆角不一致导致的双层边框露白角问题，按平台对齐窗口圆角（Windows `8`、macOS `14`、Linux `0`）并启用原生 `Panel: true` 浮窗属性；将折叠态收窄为 `34×68` 深曜石贴边胶囊（三点拖拽手势 + DeskPeer 图标 + 独立带光晕实时状态圆点），展开态同步收敛为 `348×156` 紧凑控制台与 `348×436` 护盾面板，亮/暗桌面下对比清晰统一。
- 移动端切后台保活与自动无感重连（iOS & Android）：iOS 在 `willResignActive` / `didEnterBackground` 主线程同步暂停 Metal `MTKView` 与帧代理渲染并持有短暂后台音频会话保护，消除切换微信等 App 时触发 `gpus_ReturnNotPermittedKillClient` 闪退；Android 前台服务新增 10 分钟有界 `PARTIAL_WAKE_LOCK` 防 Doze 断流，双端共享 `SessionBackgroundPolicy` 在后台期间暂缓拆除 WebRTC 会话并于回到前台后原地恢复渲染或为可信设备/无人值守 PIN 会话自动重连。
- 修复 macOS Retina 清晰度与同机重复在线设备：macOS `capture.Monitor` 新增基于 `CGDisplayCopyDisplayMode` 的物理像素宽高（`CaptureWidth`/`CaptureHeight`），同时保留 `Bounds` 逻辑坐标以维持鼠标精准定位，修复 MacBook Pro Retina `1512×982` 逻辑尺寸导致原生与手动切 `1080p` 仍模糊的问题；统一独立/托管 `deskpeer-agent` 默认身份复用及规范单实例锁（`deskpeer-agent.lock`），并在 `ensureDevice` 禁止列表拉取失败时兜底新建、优先按公钥复用既有记录，消除同机重复在线设备。
- 修复 Windows 桌面端已在线但被控 Agent 未连接问题：收紧 `DeskPeerService` 检查逻辑（SCM 查询失败或配置/会话同步因权限受限失败时不再误判退让，直接回退拉起用户态托管 Agent），并将 `instance_lock` `stale` 模式扩展至替换缺失 `server_url` 的历史遗留锁持有进程。
- 修复设置页「最大码率上限」高码率不生效与 Android/iOS 未下发问题：被控端 `effectiveVideoBitrate` 在 P2P 模式下由“仅向下限流”改为按用户显式设定值上下调整（支持 `4–100 Mbps` 实效范围、TURN 保持 `<= 8 Mbps` 保护，`libsvtav1` 同步钳位编码器上限 `<= 100 Mbps`）；桌面端设置滑块与快捷档从虚高的网卡链路速率收敛为真实可生效的 `4–100 Mbps`（`8 / 自动 16 / 50 / 100 Mbps`）；WebRTC SRTP 重放窗口与 NACK 缓冲扩容至 `8192` 包，并新增高码率（`> 32 Mbps`）2 次丢包折半快速降档及 PLI 风暴自动减半保护，避免高码率拥塞卡死；Android 与 iOS `video.settings` 同步携带账号 `bitrate_cap_mbps` 下发的 `max_bitrate_kbps`。
- 1080p 与高分屏锐度升级 + 桌面端可选「文字锐利 (YUV 4:4:4)」无损色度模式：全端缩放滤镜由 `bilinear` 升级为 `lanczos+accurate_rnd+full_chroma_int`，VP9/VP8 按目标码率分段解锁 CRF 与 `qmax`（`>= 24 Mbps` 解锁至 `crf=12 / qmax=32`），同步增强 `libsvtav1` `sharpness=2` 与 Windows `av1_mf -quality 90`；桌面控制端新增「文字锐利 (4:4:4)」开关（设置页 + 会话显示浮层），P2P 下自动协商 VP9 Profile 1 `yuv444p` 编码与 macOS ScreenCaptureKit BGRA / Win DXGI / Linux Y444 采集，控制端自适应解码为 BT.709 RGBA 直绘（TURN 与移动端自动保持 4:2:0 兼容）。
- 优化国内代理分流下的 P2P NAT 探测与对称 NAT 打洞成功率：`natprobe` 在不同 STUN 主机返回不同公网 IP 时先复核主国内 STUN 节点的 `port+1` 同机备选端口，避免分流代理把锥型/顺序对称 NAT 误判为 `symmetric-random`；打洞波次改为墙钟对齐调度以消除 6 轮波次漂移并按多网卡+本地 `srflx` 端口集合协同选卡、将生日套接字预算提升至 `384`（双目标分层限额）、对同对端 IP 去重随机扫描及支持访客无人值守 PIN 会话静默重试一次（ICE 失败超时微调至 `18s`）。
- 加固发布流水线跨海信令服部署：`.github/workflows/release.yml` 的 `deploy-server` 任务改用 `scp -C` 传输压缩，在 `ssh_opts` 增加 `ConnectTimeout=20` / `ServerAliveInterval=15` / `ServerAliveCountMax=4` 保活并将任务超时放宽至 `25` 分钟，配套 `repoguard` 契约校验避免跨海推送触发 10 分钟超时取消。

### English

- Redesign host side-edge floating dock & HUD panel: eliminate Windows 11 DWM double-border corner wedges by aligning frameless window and inner border radii per OS (`8` DIP on Windows, `14` on macOS, `0` on Linux) and enabling native `Panel: true` utility-panel behavior; slim the collapsed dock into a `34×68` dark obsidian capsule (3-dot drag grip + DeskPeer mark + halo live status dot) with matching `348×156` compact and `348×436` shield HUD panels.
- Mobile background session survival and foreground auto-reconnect (iOS & Android): iOS now synchronously pauses Metal `MTKView` and video frame rendering before background suspension with audio/background-task assertion to prevent GPU-kill crashes when switching apps (e.g., WeChat); Android `SessionForegroundService` acquires a bounded 10-minute `PARTIAL_WAKE_LOCK`; both clients adopt `SessionBackgroundPolicy` to defer transient background transport drops and automatically resume or reconnect trusted and unattended-PIN sessions on foreground return.
- Fix macOS Retina capture resolution and duplicate target registrations: track physical Retina pixel dimensions (`CGDisplayCopyDisplayMode` via `CaptureWidth`/`CaptureHeight`) separately from logical DIP `Monitor.Bounds` (preserving cursor accuracy) so Retina Macs no longer clamp native and `1080p` streams to `1512×982`; canonicalize standalone/managed default `deskpeer-agent` locking (`deskpeer-agent.lock`), reuse existing `managed-agent-identity.json`, fail closed when `ListDevices` errors, and adopt existing target devices matching the local public key.
- Fix Windows host agent offline while desktop client is online: fail-safe to the user-mode managed agent whenever querying `DeskPeerService` or syncing service config/session fails (e.g. non-admin `ACCESS_DENIED`), and allow `stale` lock replacement for legacy holders missing `server_url`.
- Make video bitrate cap genuinely effective across all clients: allow explicit P2P bitrate settings to scale both up and down (`4–100 Mbps` in `effectiveVideoBitrate`, keeping `<= 8 Mbps` guard on TURN relay and clamping `libsvtav1` at `<= 100 Mbps`), calibrate Desktop slider bounds and presets to the real `4–100 Mbps` (`8 / Auto 16 / 50 / 100 Mbps`) range instead of inflated NIC link speed, expand SRTP replay and NACK windows to `8192` packets, add fast multiplicative loss backoff (`> 32 Mbps`) plus sustained PLI-storm bitrate halving (`> 24 Mbps`) so high P2P bitrates back off cleanly under congestion, and forward `max_bitrate_kbps` in Android and iOS `video.settings`.
- 1080p text/UI sharpness upgrade & Desktop "Sharp Text (YUV 4:4:4)" mode: upgrade capture scaling from `bilinear` to `lanczos+accurate_rnd+full_chroma_int`, unlock bitrate-tiered VP9/VP8 CRF and `qmax` (`crf=12 / qmax=32` at `>= 24 Mbps`), tune `libsvtav1` `sharpness=2` and Windows `av1_mf -quality 90`, and add a Desktop "Sharp Text (4:4:4)" toggle (Settings + Display popover) that negotiates VP9 Profile 1 `yuv444p` on P2P across macOS ScreenCaptureKit BGRA, Windows DXGI/gdigrab, and Linux x11grab/Wayland with adaptive BT.709 YUV444->RGBA decoding (automatically staying 4:2:0 on TURN and mobile).
- Harden P2P NAT classification and symmetric-random hole punching: re-check the primary STUN host's `port+1` endpoint before classifying cross-host IP differences as `symmetric-random` (preventing split-tunnel proxy misclassifications), switch wave scheduling to wall-clock deadlines to prevent timeout overrun, match multi-NIC outbound routes against all local `srflx` sockets, deduplicate per-IP random scanners, raise birthday sockets to `384` with multi-target caps and 18s ICE failure timeout, and allow silent P2P retry on unattended-PIN guest sessions.
- Harden release server deployment transport: enable `scp -C` compression, SSH keepalives (`ConnectTimeout=20`, `ServerAliveInterval=15`, `ServerAliveCountMax=4`), and raise `timeout-minutes` to `25` on `release.yml` `deploy-server` (guarded by `repoguard`) to prevent cross-border `scp` timeouts.

## 0.0.50

### 中文

- P0 P2P 穿透与多端口国内 STUN 改造：服务端新增 `DESKPEER_STUN_LISTEN` 支持多端口 UDP STUN 监听（国内节点部署 `:3478,:3479` 并将 STUN 探测延时由跨区 ~350ms 降至 ~11ms，TURN 继续保留在既有中继节点）；`natprobe` 支持双不同公网 IP 的 RFC 5780 探测以精准区分真锥型 EIM、地址相关对称 NAT（ADM）与多 IP CGNAT 出口池，移除回退越南硬编码并统一三端探测等待与 45 分钟定期保活；Go 打洞引擎扩展 Windows 虚拟网卡子串过滤、按出网路由确定性选择生日打洞主网卡、降速防洪、修复 `unknown` 对端重复扫描端口、`maxPunchTargets=4` 并补全 RFC 8445 `ICE-CONTROLLING`/`ICE-CONTROLLED`；Android 与 iOS 同步升级双 IP STUN、单飞去重、移除无条件 Cloudflare STUN 抢占、支持 `symmetric-sequential` 对端定向候选注入及 iOS Fake-IP 修复与 11s 建连宽限期，并在三端 P2P 报错附带 `[NAT: ...; srflx: ...]` 诊断摘要。
- Windows 稳定性、崩溃可观测性与防火墙加固：修复 WinMM 音频释放等待 `WAVERR_STILLPLAYING` 防原生 UAF 崩溃、绕开上游 `go-wca` `IMMDevice::Activate` `&ctx` ABI 参数错误并加空指针防护；新增 `internal/crashlog` 捕获 `DeskPeer` 与 `deskpeer-agent` 运行时致命崩溃日志并落盘托管 Agent stderr；消除 `TypeSessionEnd`/`PeerConnectionStateClosed` 静默关窗“伪闪退”；Windows 安装包与卸载脚本自动维护 `DeskPeer.exe` 与 `deskpeer-agent.exe` 入站防火墙规则。
- 桌面端交互、输入法与 1440p60 视频链路优化：新增首次点击关闭按钮的「最小化到托盘 / 直接退出」偏好弹窗与持久化；新增被控端可拖拽/可收起侧边悬浮球；macOS 中文输入法新增 `interpretKeyEvents:` 后延迟按键去重以消除拼音首字母多余输入；WebRTC 会话启用 4096 包 SRTP 重放窗口与 1440p60 NACK 调优，精简 FFmpeg 构建脚本与 CI 烟测修正 SVT-AV1 `-fps_mode passthrough` 参数。
- 移动端未登录常驻导航体验升级：Android 与 iOS 统一改为未登录状态也可通过底部三标签栏直接访问「远控码」与「设置 / 检查更新」。

### English

- P0 P2P traversal and multi-port CN STUN upgrade: `deskpeer-server` adds `DESKPEER_STUN_LISTEN` multi-port UDP STUN support so domestic signaling nodes can serve `:3478,:3479` locally (~11ms RTT vs ~350ms cross-region, keeping TURN on existing relay nodes); `natprobe` pairs distinct-IP STUN endpoints for true RFC 5780 EIM vs ADM symmetric NAT and multi-IP pool classification, removes the hardcoded cross-region STUN override, and aligns wait budgets plus periodic Agent probe warm-up; Go hard-NAT punching expands virtual NIC substring filtering, deterministically picks the default-route socket for birthday punching, paces packet bursts to avoid router/CGNAT flood drops, deduplicates `unknown`-peer port waves, raises `maxPunchTargets=4`, and includes RFC 8445 `ICE-CONTROLLING`/`ICE-CONTROLLED`; Android and iOS align with dual-host STUN resolution, single-flight deduplication, removing unconditional Cloudflare STUN preemption, focused `symmetric-sequential` synthetic candidate injection, iOS Fake-IP URL repair + 11s P2P grace window, and `[NAT: ...; srflx: ...]` diagnostics.
- Windows stability, crash observability, and installer firewall rules: fix WinMM `waveOutUnprepareHeader` / `WAVERR_STILLPLAYING` native UAF hazard and bypass `go-wca` `IMMDevice::Activate(&ctx)` ABI mismatch with nil format guard; add `internal/crashlog` crash dump capture and persist managed agent stderr logs; surface actionable disconnect notices instead of silently closing on unexpected `TypeSessionEnd` / `PeerConnectionStateClosed`; add idempotent Windows Defender firewall allow/cleanup rules in `installer.nsh`.
- Desktop UX, macOS IME, and high-bitrate 1440p60 video polish: add first-close Minimize-to-Tray vs Exit prompt with persistence, draggable collapsible host floating dock, deferred printable-key deduplication for macOS Chinese IMEs (`L-017`), 4096-packet SRTP replay protection window and NACK tuning for 1440p60 keyframes, and SVT-AV1 `-fps_mode passthrough` smoke-test alignment (`L-018`).
- Mobile persistent unauthenticated navigation: Android and iOS now expose the 3-tab bottom bar even before sign-in so users can access Remote Code and Settings/Updates directly.

## 0.0.49

### 中文

- 修复远控视频 `0fps` 冻帧与流中段卡死自愈：桌面端（`cmd/deskpeer`）在 `midBatchGap` 与截断帧进入关键帧等待时立即补发 PLI，并在停滞或等待关键帧期间按 `1200ms` 周期重发 PLI 以跨过被控端 3-PLI 恢复门限；直接解析 AV1 RTP 分片首包支持首帧后的 `OBU_FRAME` 关键帧恢复，并新增持续写入帧却无渲染输出的解码停滞重启与回退；被控端（`cmd/deskpeer-agent`）新增 6s 流中段无帧自愈（连续两次停滞依次回退采集后端或备选编码器），将 `libsvtav1` 下 DXGI 静帧保活调优为 `100ms` 并缩短 PLI 恢复冷却至 `8s`。
- 修复 Android 与 Go 跨区高延迟及复杂 NAT P2P 穿透失败：Android 端 `NatProbe` 放宽跨区 STUN 探测预算（2200ms 总预算、`r1` 650ms / `r2` 700ms / `r3` 550ms），移除失效的 `stun.miwifi.com:3478` 并增加 `WarmUp` 后台预热及与 Go 对齐的 Fake-IP（`198.18.0.0/15`）DNS 修复；Android 会话在 P2P 模式附加 `stun.cloudflare.com:3478` 冗余，并在 `setRemoteDescription` 后提供 `11s` P2P 打洞宽限期以免提前中断 `hardNATPuncher`；Go 端同步放宽 `natprobe` 单次探测超时至 `650ms`/`700ms` 并允许 `SymmetricSequential` 在对端 `NATType` 为 `unknown` 时触发多套接字生日打洞。
- 统一移动端更新弹窗日志本地化显示：Android 与 iOS 同步支持只截取当前界面语言对应的发布说明分段并过滤下载链接清单，与桌面端更新弹窗保持一致。
- 全端身份密钥损坏自愈与可操作报错提示：延续合并自 `main` 的身份密钥完整度/配对校验与自动重建、桌面端单测配置目录隔离，以及多语言 DTLS/身份恢复提示。

### English

- Fix `0fps` mid-stream video freezes and add bidirectional stall recovery: Desktop (`cmd/deskpeer`) now emits immediate PLIs on `midBatchGap`/truncated-frame transitions, sends periodic PLIs every `1200ms` while waiting on keyframes or stalled output to clear the agent's 3-PLI threshold, inspects fragmented AV1 RTP headers to recover on subsequent `OBU_FRAME` keyframes, and restarts/falls back stalled decoders after `6s` without rendered output; Agent (`cmd/deskpeer-agent`) adds a `6s` mid-stream stall watchdog escalating from capture fallback (`dxgi` -> `gdigrab`) to alternate encoders, lowers DXGI keepalive to `100ms` for `libsvtav1` CFR stability, and halves PLI storm recovery backoff to `8s`.
- Fix Android and Go P2P traversal under cross-region STUN latency and hard NAT: raise Android `NatProbe` budgets (`2200ms` overall, `650ms`/`700ms`/`550ms` slices), remove dead `stun.miwifi.com:3478`, add background NAT probe warm-up plus Fake-IP (`198.18.0.0/15`) DNS repair parity, add `stun.cloudflare.com:3478` fallback in P2P mode, and grant an `11s` post-answer P2P grace window before failing on early `IceConnectionState.FAILED`; update Go `natprobe` timeouts (`650ms`/`700ms`) and enable birthday punching for `SymmetricSequential` peers against `unknown` NAT peers.
- Unify localized mobile update release notes: parse the active UI language section and strip `## Downloads` lists on both Android and iOS to match Desktop update dialogs.
- Identity key self-healing and actionable localized auth hints: includes merged `main` improvements for Ed25519/X25519 key validation and recovery, Desktop test config directory isolation, and localized DTLS/identity guidance.

## 0.0.48

### 中文

- 自动迁移历史默认信令地址：Desktop、Agent、Android 与 iOS 统一将旧默认域名（`https://signal.syngnat.top:8443`、`https://signal.syngnat.top`、`https://signal-direct.syngnat.top:8443`、`https://signal-direct.syngnat.top`）识别为默认信令地址，并在启动加载本地配置与同步服务参数时自动清除旧覆盖值、回迁至 `https://43.139.148.5`，避免从 `<= v0.0.45` 升级后与新端落入不同信令服务器导致互相看不到在线。
- 校验 Windows 旧目录 `DeskPeerService` 与监听 Agent 变更重启：`internal/winlock` 与桌面端新增 SCM 启动参数（`--agent` / `--config`）校验，当发现遗留系统服务仍指向旧安装目录或旧 `agent.json` 时不再放任退让而是直接拉起新版托管 Agent；`deskpeer-service` 同步监听 `deskpeer-agent.exe` 文件变化，升级覆盖后自动重启子进程。

### English

- Automatically migrate legacy default signaling server URLs: recognize retired defaults (`https://signal.syngnat.top:8443`, `https://signal.syngnat.top`, `https://signal-direct.syngnat.top:8443`, `https://signal-direct.syngnat.top`) across Desktop, Agent, Android, and iOS, clearing persisted overrides on startup and service config sync back to `https://43.139.148.5` so upgraded clients no longer split across hubs and appear offline to each other.
- Detect stale Windows `DeskPeerService` registrations and restart service-managed agents on binary updates: parse and verify Windows SCM `--agent` and `--config` targets against the active installation and `service-agent.json` so Desktop falls back to launching the current managed agent instead of deferring to stale installations, and watch the `deskpeer-agent` binary fingerprint in `deskpeer-service` to automatically restart on upgrades.

## 0.0.47

### 中文

- 错误提示脱敏与 HTTP/2 连接保活加固：Desktop 与 iOS 客户端对网络超时、不可达及会话失效提示进行友好化归并并屏蔽信令服务器地址，避免前端直接暴露原始 IP 或域名；`internal/client` 收紧 `IdleConnTimeout`/`ResponseHeaderTimeout` 并配置 HTTP/2 Ping 保活，防止系统休眠或网络切换后复用半开连接导致超时。
- 修复双端设备在线状态不同步与 `DeskPeerService` 令牌失步：补齐 Windows `DeskPeerService` 与客户端之间的双向会话及配置同步，避免令牌轮转后后台服务长期处于离线或匿名共享状态；`finishAuth` 改为强制接管同目录残留进程，`instance_lock` 新增 `share_only` 与 `server_url` 感知以自动替换旧模式或旧地址进程；`deskpeer-agent` 启动与 WebSocket `401` 重连接入令牌刷新恢复，临时访客远控码改为仅在信令 WebSocket 在线后生成与刷新，服务端临时码加入接口同步返回实时在线状态。
- 修复 Windows 桌面端与任务栏图标偏小问题：将 [resources/icon.svg](resources/icon.svg) 与 `resources/icon.png` 调整为满画布全出血圆角布局并微调银杏主标比例，消除外围 16px 透明留白，并新增 `repoguard` 契约测试防止回退。

### English

- Redact signaling server addresses in errors and harden HTTP/2 connection health: normalize timeout, unreachable, and session errors while masking raw server IPs/URLs across Desktop and iOS (`internal/client`, `cmd/deskpeer`, `ios/DeskPeerApp`), and configure tighter idle timeouts plus HTTP/2 pings to avoid stalled half-open connections after sleep or network changes.
- Fix asymmetric online presence, Windows service token drift, and offline guest codes: implement bidirectional session and config sync between the Desktop client and `DeskPeerService`, use force takeover on `finishAuth`, make `instance_lock` aware of `share_only` and `server_url` transitions, add startup/WebSocket-401 auth recovery in `deskpeer-agent`, gate temporary guest code creation on active signaling connections, and populate `Target.Online` on temporary guest join responses (`cmd/deskpeer`, `cmd/deskpeer-agent`, `internal/server`).
- Fix undersized Windows desktop and taskbar icon: update the 1024×1024 desktop app icon artwork to a full-bleed rounded tile with balanced mark scaling (`resources/icon.svg`, `resources/icon.png`) and enforce it with `internal/repoguard`.

## 0.0.46

### 中文

- 国内信令直连与自动发版部署：Desktop、Agent、Probe、Android 与 iOS 默认信令切换为国内免备案节点 `https://43.139.148.5`（TURN/STUN 保持 ONIE 独立大带宽节点），`natprobe.DefaultSTUNURLFromServer` 自动为其映射 `stun:stun.syngnat.top:3478`；`deploy/onie/upgrade-server.sh` 与 `.github/workflows/release.yml` 升级为由 CI Runner 校验 `SHA256SUMS` 后经 SCP 直推二进制升级目标主机。
- 统一三端信令预热测速口径并展示 Cloudflare 节点后缀：Desktop、Android 与 iOS 在首次、手动点击或空闲 `>= 60s` 时预热复用 keep-alive 连接以消除冷建连耗时虚高，解析并展示响应头 `CF-Ray` 3 位机场码节点后缀（`· <POP>`），同时补齐手动“测试连接”可达/不可达 Toast 反馈。
- 优化视频静止码率、高丢包自愈与桌面真实帧率展示：`libvpx`/`libvpx-vp9` 取消 `-minrate` 强制填充并启用受限质量模式（VP8 `-crf 22` / VP9 `-crf 24`），高丢包自适应降码率底限下探至 `15%` 且严重丢包（`>= 25%`）可快速降档；桌面端会话窗口左上角改为显示实测解码渲染 FPS，冻帧时如实反映 `0fps`。
- 全链路安全加固与跨端修复：收紧服务端 `CF-Connecting-IP` 与多行 `X-Forwarded-For` 可信代理边界及按账号登录限流；修复对称型 NAT 打洞竞态、`trackedUDPConn` 读超时唤醒与 `WarmUp` 负缓存污染；加固三端原生采集内存安全、硬件 AV1 运行时探活回退、Linux FFmpeg 全量 `libxcb` 静态链接、macOS 权限设置引导以及 Android/iOS 硬解恢复与码流解析边界。

### English

- Direct China signaling endpoint and CI SCP server deployment: switch the default signaling server URL across Desktop, Agent, Probe, Android, and iOS to `https://43.139.148.5` (keeping TURN/STUN on ONIE), map `43.139.148.5` to `stun:stun.syngnat.top:3478` in `natprobe`, and update `deploy/onie/upgrade-server.sh` plus `.github/workflows/release.yml` so the CI runner verifies `SHA256SUMS` and pushes the server binary over SCP.
- Unified warm signaling RTT measurement and Cloudflare POP badge: warm up/reuse HTTP keep-alive connections across Desktop, Android, and iOS on initial, manual, or `>= 60s` idle health pings, parse and display 3-letter `CF-Ray` edge POP suffixes, and add manual reachability toasts.
- Constrained-quality video rate control, faster congestion recovery, and real HUD FPS: replace forced `-minrate` CBR padding on `libvpx`/`libvpx-vp9` with constrained quality (`-crf 22` / `-crf 24`), lower the adaptive bitrate floor to `15%` with rapid severe-loss step-downs (`>= 25%`), and measure real rendered FPS in the Desktop session toolbar (`0fps` on frozen streams).
- Cross-platform hardening and bug fixes: tighten trusted-proxy IP parsing and per-account login rate limits, fix hard-NAT punch socket races and `trackedUDPConn` deadline wakeups, harden native screen capture memory safety and hardware AV1 probing with automatic fallbacks, statically link full `libxcb` archives on Linux, polish macOS permissions setup UX, and harden Android/iOS hardware decoder recovery and bitstream parsing bounds.

## 0.0.45

### 中文

- 全面优化远控视频帧率、码率控制与三端原生采集链路：为 `libvpx`/`libvpx-vp9` 补齐 `minrate == maxrate == b:v` 锁定真正 `VPX_CBR`、VP8 启用 `-slices 4` 并发解码、移除 VP9 `-aq-mode 3` 并提升编码线程与硬件 AV1（`av1_nvenc`/`av1_qsv`/`av1_mf`）优先级；Windows 接入纯 Go DXGI Desktop Duplication（含指针合成）、macOS 接入 ScreenCaptureKit 连续流、Linux 支持 Wayland Portal + PipeWire 流并与 `xcb-shm/xfixes/shape` 对齐（不可用时自动回退原采集器），同时补齐 `transport-cc` 反馈与持续 PLI 风暴恢复（`internal/capture`、`internal/session`、`cmd/deskpeer-agent`）。
- 升级 Android 与 iOS 硬件解码、画质控制及诊断展示：Android 新增 `LowLatencyDefaultVideoDecoderFactory` 为硬件 `MediaCodec` 注入低延迟 `KEY_PRIORITY`/`KEY_OPERATING_RATE` 与 API 30+ `KEY_LOW_LATENCY`；iOS 新增 VP9/AV1 码流头解析器与 `VideoToolbox`（`VTDecompressionSession`）硬解及自动软解回退；两端均阻止 `video.status` 策略帧率覆盖实测 `inbound-rtp` FPS，展示解码器实现与解码/丢帧计数，并在 iOS 新增帧率与分辨率切换控制（Android、`ios/DeskPeerCore`、`ios/DeskPeerApp`）。
- 增强高延迟网络、NAT 穿透与代理部署稳定性：支持 `DESKPEER_TRUST_CF_PROXY` 与 `DESKPEER_TRUSTED_PROXIES` 可信 Cloudflare IP 透传、将 Agent/桌面端信令保活放宽至 20s-25s 两次失败阈值并隔离 Fake-IP STUN/TURN 解析；增强跨区 NAT 探测容错并新增对称型 NAT 生日悖论多端口打洞；新增 `deploy/onie/upgrade-server.sh` 服务端原子升级回滚脚本（`internal/natprobe`、`internal/session`、`internal/server`、`internal/client`、`deploy/onie`）。
- 完善多端连接交互、macOS 唤醒与安装包体验：账号密码策略统一调整为至少 6 位且禁止空白字符；三端拨号页拆分“人工确认临时码”与“无人值守固定码”路径并细化错用提示；修复 macOS 断开自动锁屏导致重连无活动显示器与 Windows 安装包选择同名目录产生双层 `\DeskPeer\DeskPeer` 路径的问题；清理主仓库 Release 清单并在 `release.yml` 补全 Linux 构建依赖（`cmd/deskpeer`、`packaging/windows/installer.nsh`、`internal/repoguard`）。

### English

- Overhaul remote desktop FPS, rate control, and host capture pipelines: enforce true `VPX_CBR` (`minrate == maxrate == b:v`) for `libvpx`/`libvpx-vp9`, enable 4-slice parallel VP8 decoding (`-slices 4`), drop `-aq-mode 3` on VP9, allocate more software encoding threads, and prioritize hardware AV1 encoders (`av1_nvenc`/`av1_qsv`/`av1_mf`); upgrade capture to pure-Go DXGI Desktop Duplication on Windows, continuous ScreenCaptureKit on macOS, and Wayland Portal + PipeWire plus `xcb-shm/xfixes/shape` on Linux with automatic fallback, alongside `transport-cc` feedback and sustained-PLI recovery (`internal/capture`, `internal/session`, `cmd/deskpeer-agent`).
- Upgrade Android and iOS hardware decoding, quality controls, and diagnostics: add `LowLatencyDefaultVideoDecoderFactory` (`KEY_PRIORITY`, `KEY_OPERATING_RATE`, API 30+ `KEY_LOW_LATENCY`) on Android and VP9/AV1 header parsing plus `VideoToolbox` hardware decoding (`VTDecompressionSession`) with transparent software fallback on iOS; prevent `video.status` target FPS from overwriting live `inbound-rtp` FPS, expose decoder/frame/drop telemetry, and add iOS FPS/resolution selectors.
- Strengthen signaling resilience, Cloudflare proxy support, and hard NAT traversal: add `DESKPEER_TRUST_CF_PROXY`/`DESKPEER_TRUSTED_PROXIES` Cloudflare CIDR validation, relax signaling keepalive tolerances under high RTT, isolate Fake-IP TURN/STUN repairs, improve cross-region NAT probe budgets, implement birthday-paradox symmetric NAT punching, and add atomic `deploy/onie/upgrade-server.sh`.
- Refine authentication, connection flows, macOS wake recovery, and packaging: standardize account passwords to >=6 non-whitespace characters across Desktop/Android/iOS, separate manual temp codes from unattended PIN connections, fix macOS display-wake after disconnect lock and duplicate `\DeskPeer\DeskPeer` Windows NSIS directory selection, keep main Release assets clean, and add `libxcb-shape0-dev` to Linux media CI.

## 0.0.44

### 中文

- 支持固定 9 位设备码跨账号直连与独立无人值守 PIN 验证：服务端与被控端隔离同账号免授权与跨账号访客退避计数，支持桌面、Android 与 iOS 直接输入对方固定设备码 + 6 位无人值守 PIN 建立会话（`internal/store`、`internal/unattended`、`internal/server`、`cmd/deskpeer-agent`、`cmd/deskpeer`、Android、iOS）。
- 优化 Mac 控制 Windows 鼠标指针跟手度：协议新增 `HideRemoteCursor` 与 `cursor.shape` 同步消息，Windows 被控端通过 `GetCursorInfo` 差异推送原生光标形状并默认关闭视频画面光标叠加（`-draw_mouse 0`）；桌面控制端将指针发送迁至独立后台合并协程（`4ms` 节拍、严格序号单调）并直接渲染原生硬件光标，同时移除 Windows `mouse/move` 热路径的 UIPI 与 200ms 桌面切换阻塞并节流光标位置轮询（`internal/protocol`、`internal/input`、`cmd/deskpeer-agent`、`cmd/deskpeer`）。
- 修复 Windows 被控端隐私黑屏与断开自动锁屏：在 `internal/privacycurtain` 通过 `magnification.dll`（`MagShowSystemCursor`）在黑屏期间隐藏物理实体鼠标并在退出时可靠恢复；新增跨平台 `internal/screenlock`（支持 Windows `DeskPeerService` `LocalSystem` 服务向活动控制台会话拉起锁屏），并在设置开关变更与所有控制会话结束时正确同步执行。
- 隐藏默认信令服务器地址（`signal.syngnat.top`）：桌面、Android 与 iOS 登录页与设置页在地址未修改或留空时不再明文展示默认地址，置空自动回退默认节点，用户自定义地址正常回显。
- 完善桌面端远控交互、文件传输与服务目录：新增自定义功能快捷键与跨系统键位映射面板、分层会话工具栏浮窗与独立持久化文件传输卡片；修复 Windows `LocalSystem` 服务下载目录误落入 `systemprofile` 的问题（`internal/winlock` 回退到活动控制台用户目录）并将文件分片收紧至 `60 KiB`；支持直接退出完整回收子进程树并禁用 Pion mDNS 组播降低 Agent 空闲 CPU 占用（`internal/filetransfer`、`internal/session`、`LESSONS.md`）。
- 新增 Android 与 iOS 应用内版本检查、后台下载与移动控屏增强：Android 新增 `UpdateDownloadService` 前台下载与 `UpdateDialog` 安装提示弹窗，iOS 在 `DeskPeerCore` 新增 `AppUpdateChecker`、`BackgroundIpaDownloader` 与 `UpdatePromptSheet`，并补齐双端虚拟鼠标模式与手动横竖屏切换。

### English

- Add persistent 9-digit fixed device code cross-account direct connect and standalone unattended PIN verification: isolate internal vs external backoff counters in `internal/store`, `internal/unattended`, `internal/server`, `cmd/deskpeer-agent`, `cmd/deskpeer`, Android, and iOS.
- Eliminate Mac-to-Windows mouse pointer stutter and sluggishness: extend `internal/protocol` with `HideRemoteCursor` and `cursor.shape` sync, have Windows hosts sample OS cursor shapes via `GetCursorInfo` with `-draw_mouse 0` capture, move Desktop pointer coalescing off the Cocoa main thread into a 250 Hz sequential sender rendering synced native hardware cursors, and remove UIPI / 200 ms desktop-switch stalls from the Windows `mouse/move` hot path (`internal/input`, `cmd/deskpeer-agent`, `cmd/deskpeer`).
- Fix Windows privacy curtain cursor leak and auto-lock on disconnect: hide the hardware cursor via Magnification API (`MagShowSystemCursor`) while the privacy blackout curtain is active (`internal/privacycurtain`), and add cross-platform `internal/screenlock` (including Windows `LocalSystem` console-session lock) triggered on last session disconnect with reliable host policy sync.
- Hide the default signaling server URL (`signal.syngnat.top`) across Desktop, Android, and iOS login and settings UIs when unmodified or blank, automatically falling back to the default endpoint while still showing custom user-configured URLs.
- Upgrade Desktop controls, file transfers, and service paths: add customizable remote session shortcuts, layered toolbar popovers, persistent file transfer status cards, `internal/winlock` active console user download directory fallback for `LocalSystem` services, `60 KiB` SCTP-safe file chunking, clean quit process-tree cleanup, and Pion mDNS multicast disablement (`LESSONS.md` L-010).
- Add Android and iOS in-app update checks and downloaders (`UpdateDownloadService` / `UpdateDialog`, `AppUpdateChecker` / `BackgroundIpaDownloader` / `UpdatePromptSheet`) alongside virtual mouse mode and manual screen orientation locking.

## 0.0.43

### 中文

- 修复跨端隐私黑屏在会话断开与并发退出时的恢复问题：确保无活跃会话时 `endSession` / `sessionClosed` 可靠解除黑屏，为 `Enable()` 与卸载竞态加锁保护，允许空会话下发解除黑屏指令，在 macOS/Linux 上跳过保存全零 Gamma LUT（异常时回退到 `CGDisplayRestoreColorSyncSettings` 或线性 XRandR Gamma），并防护 Windows 黑屏遮罩窗口创建（`internal/privacycurtain`、`cmd/deskpeer-agent`、`cmd/deskpeer`）。
- 新增 Windows 锁屏与 UAC 界面远控以及同账号信任自动解锁：将 `DeskPeerService` 升级为 `LocalSystem` 控制台会话拉起模式（支持 `SoftwareSASGeneration`、配置热重启与 NSIS 打包），在 `internal/input` 支持 `OpenInputDesktop`/`SetThreadDesktop` 与 `SendSAS`，支持跨桌面采集及 300ms 桌面切换视频重配（`winsta0\Winlogon` / `winsta0\Default`），并新增基于本机 DPAPI 加密存储的 Windows 登录密码/PIN 自动解锁与桌面设置开关（`internal/winlock`）。
- 优化 Mac 控制 Windows 60 FPS 视频流畅度：调优桌面端 RTP 乱序缓冲、IVF 解码投递、跨端编码协商及按编码区分的 RTCP/PLI 与码率自适应（`cmd/deskpeer`、`cmd/deskpeer-agent`）。
- 提升桌面端、Android 与 iOS 跨端 P2P 建连稳定性：增强 NAT 类型探测与对称型 NAT 预测打洞，细化 ICE 收集与协商超时控制，并在手动 TURN 重试前新增一次无感 P2P 自动重试（`internal/natprobe`、`internal/session`、`cmd/deskpeer`、Android、iOS）。
- 补齐 `CI Gate` 合并/发版门禁校验与仓库工程防线（`ci.yml`、`release.yml`、`internal/repoguard`、`LESSONS.md`、`docs/code-standards.md`）。
- 全方位加固 Go、Android 与 iOS 的 P2P 穿透、信令控制与低延迟媒体链路：按本地网络指纹隔离 NAT/网关缓存、串行化被控端 WebSocket 信令控制避免阻塞心跳、修复码率上限语义与 `av1_qsv` 的 `nv12` 像素格式、消除桌面端静音/EOF 冻帧与 AV1 多 OBU 丢帧、完善 Android/iOS PeerConnection 生命周期保护、合并 iOS 并发 Refresh Token 请求、支持 IPv6/NAT64 STUN 探测、管理前后台 Metal 渲染生命周期并降低触控/音频/输入延迟。

### English

- Fix cross-platform privacy blackout curtain restoration on session disconnect and race conditions: ensure `endSession` / `sessionClosed` disables the curtain reliably when no live session remains, guard `Enable()` against concurrent teardown, allow empty-session disable commands, skip saving all-zero Gamma LUTs on macOS/Linux (falling back to `CGDisplayRestoreColorSyncSettings` or linear XRandR gamma), and guard Windows overlay window creation (`internal/privacycurtain`, `cmd/deskpeer-agent`, `cmd/deskpeer`).
- Add Windows lock screen & UAC remote control plus same-account trusted automatic unlock: upgrade `DeskPeerService` to `LocalSystem` console session launching (`SoftwareSASGeneration`, config hot-restart, NSIS/buildprep packaging), support `OpenInputDesktop`/`SetThreadDesktop` & `SendSAS` in `internal/input`, support cross-desktop capture & 300ms desktop-switch video reconfiguration (`winsta0\Winlogon` / `winsta0\Default`), and add local DPAPI-encrypted Windows sign-in password/PIN storage (`internal/winlock`) with Windows Settings UI toggles.
- Optimize Mac-to-Windows 60 FPS video streaming: tune desktop RTP reorder buffering, IVF decode delivery, cross-platform codec negotiation, and per-codec RTCP/PLI & bitrate adaptation (`cmd/deskpeer`, `cmd/deskpeer-agent`).
- Improve P2P connection stability across Desktop, Android, and iOS: enhance NAT type probing & symmetric NAT predictive port punching, refine ICE gathering & negotiation timeout handling, and add single silent P2P auto-retry before surfacing manual TURN retry (`internal/natprobe`, `internal/session`, `cmd/deskpeer`, Android, iOS).
- Add CI Gate verification and repository engineering guardrails (`ci.yml`, `release.yml`, `internal/repoguard`, `LESSONS.md`, `docs/code-standards.md`).
- Harden P2P, NAT traversal, signaling, and low-latency media across Go, Android, and iOS: isolate NAT/gateway caches by local network fingerprint, serialize agent WS signaling control without blocking heartbeats, fix Bitrate Cap ceiling semantics and `av1_qsv` `nv12` format, prevent silent desktop decoder EOF freezes and AV1 multi-OBU drops, add Android/iOS peer-state safety, iOS rotating refresh-token coalescing, IPv6/NAT64 STUN probing, foreground/background Metal lifecycle management, and lower touch/audio/input latency.

## 0.0.42

- Fix iOS remote control signaling and control channel compatibility across Windows, macOS, and Linux targets: add defensive `decodeIfPresent` parsing for Go `omitempty` JSON fields in `DeskPeerCore`, accept binary SCTP DataChannel control frames from Pion hosts (`WebRTCSessionEngine`), populate controller identity metadata (`controller_name`/`controller_os`/`controller_email`) on session requests, sync live decoded frame resolution/RTT/TURN relay HUD status, and expand cross-platform keyboard shortcut punctuation & macOS platform alias handling (`InputMappings`, `SessionView`, `internal/input/input_windows.go`).
- Display online Android and iOS mobile devices across Desktop, iOS, and Android clients with smartphone icons and non-controllable notices (`手机/平板暂不支持被远程控制`), and add real-time WebSocket presence/preference sync to `AppViewModel.swift`.
- Clean up Desktop UI chrome and layout (`cmd/deskpeer`): hide the optical corridor cable and remove duplicate empty-state cards when no remote devices are present, fix the duplicate offline status label on workbench device cards, and remove redundant header/status/inspector/tray badges.

## 0.0.41

- Add persistent host privacy blackout screen across Windows (capture-excluded overlay), macOS (CoreGraphics hardware Gamma LUT), and Linux X11 (pure-Go XRandR CRTC Gamma LUT), with local `Ctrl+Alt+P` / `Control+Option+P` escape, automatic restore on session end or `SIGINT`/`SIGTERM`, and desktop settings/HUD toggles (`internal/privacycurtain`, `internal/hostsession/policy.go`, `cmd/deskpeer-agent`, `cmd/deskpeer`).
- Redesign Android and iOS remote sessions around a compact draggable edge-snapping floating dock (`FloatingDockMath`), unified Android 12T Optical UI design language on iOS (`DeskPeerTheme`, `DeskPeerComponents`, 9-slot dialer, full settings cards), native system & third-party default IME bridges (`SystemImeBridge` / `RemoteImeTextField`), and desktop QR login approval scanners (`QrScannerDialog` / `QrScannerSheet`).
- Fix iOS connection & stability bugs: CRLF SDP fingerprint parsing (`CryptoError 4`), SDP codec pinning with `a=rtcp-fb:*` preservation, WebSocket keepalive & session cleanup, `WebRTCSessionEngine` terminal state stream ordering and 30s negotiation timeout sync, floating dock drag coordinate space and safe area bounds, and two-finger scroll release drag guard.
- Remove automatic countdown timeout on manual attended connection approval popups, add cross-platform `cmd` key alias parity across macOS/Linux input backends, and expand `release.yml` to build multi-architecture `deskpeer-server` archives for Linux, macOS, and Windows.

## 0.0.40

- Switch default automatic video codec preference, pre-negotiation order, and fallback chain across Desktop, Agent, Android, and iOS to **AV1 → VP9 → VP8** (`internal/protocol/video.go`, `cmd/deskpeer-agent/video_codecs.go`, `cmd/deskpeer/video_capabilities.go`, Android `VideoCodecNegotiation.kt`, iOS `VideoCodecNegotiation.swift`).
- Unlock P2P 60 FPS up to `2560×1440` (including macOS `2048×1152`) across AV1/VP9/VP8, tune SVT-AV1 low-latency multi-tile decode (`fast-decode=1:tile-columns=1:tile-rows=1:lookahead=0`), optimize VP8/VP9 speed presets (`cpu-used 8/7`) and macOS `bilinear` downscaling, and enable Linux `x11grab` RTP capture (`cmd/deskpeer-agent/video_rtp_linux.go`).
- Bundle static **SVT-AV1 4.3.0** and **dav1d 1.5.5** alongside libvpx across macOS, Windows (`windows-media` job in `release.yml`), and Linux minimal FFmpeg build scripts (`tools/build-ffmpeg-minimal*.sh`, `tools/build-ffmpeg-minimal.ps1`).
- Fix Android active-track `inbound-rtp` FPS stats tracking after codec switches (`WebRtcStatsParser.kt`), clear stale track FPS on codec switches, and prevent automatic codec promotion/fallback bounce (`SessionEngine.kt`).
- Add native iOS controller client (`ios/`, `DeskPeerCore`) and unsigned IPA release workflow (`ios-release.yml`) with full AV1/VP9/VP8 multi-mline negotiation, SDP pinning, runtime codec switcher HUD, Turn retry, wheel/text input fixes, and Xcode compile/Swift 6 lock fixes.
- Align 12T desktop UI theme presets, persisted account preferences, bandwidth-adaptive bitrate scaling, and HD device previews.

## 0.0.39

- Fix cross-network P2P direct connection timeouts by raising Pion ICE `MaxBindingRequests` from 7 (~1.4s) to 60 (~12s) and upgrading `internal/session/natpunch.go` from raw `DPNP` probes to authenticated RFC 8445 STUN Binding Requests across 6 waves (covering larger CGNAT port offsets, re-probing `basePort` to revive legacy `v0.0.37` peers, and intercepting matching `BindingSuccess` responses in `trackedUDPConn` to inject discovered remote endpoints immediately).
- Warm up and maintain `internal/natprobe` across desktop controller startup (`cmd/deskpeer/main.go`), anonymous share-code agents (`cmd/deskpeer-agent/share.go`), and incoming session requests with bounded `WaitOrCached` stale-while-revalidate fallback (`internal/natprobe/natprobe.go`).
- Enable desktop controller session logging (`slog.Default()`) and append concise `[NAT: local=..., remote=...; srflx: local=..., remote=...]` diagnostics to P2P timeout errors while keeping P2P-only as the default without silent TURN fallback.

## 0.0.38

- Switch macOS release installers from `.zip` to signed `.dmg` disk images (`deskpeer-0.0.38-macos-arm64.dmg` / `amd64.dmg`) with a drag-to-Applications Finder layout (`mygo.json`, `.github/workflows/release.yml`, `docs/release.md`), and add in-app detection for DMG/App Translocation/read-only runs with a one-click **Move to Applications** prompt (`cmd/deskpeer/mac_install*.go`, `update_controller.go`, `update_view.go`).
- Fix macOS release screen-capture failures (`no decoder found for: rawvideo`) by enabling `rawvideo` and `pcm_f32le`/`pcm_s32le`/`s16le` codecs in the minimal static macOS FFmpeg build (`tools/build-ffmpeg-minimal-macos.sh`) and adding an end-to-end `rawvideo -> libvpx/libvpx-vp9 -> ivf` smoke check to both the build script and release workflow.
- Stop concurrent DeskPeer instances from fighting over the `deskpeer-agent` identity lock every 2 seconds by respawning without lock takeover (`startManagedAgentWithReplaceMode("")`), and keep `go tool mygo dev` attached to the terminal by default while packaged runs still relaunch cleanly via LaunchServices.
- Refresh Desktop and Android branding with the two-tone Ginkgo mark and updated palette accents.

## 0.0.37

- Fix AV1 (`libsvtav1`) RTP encoding on macOS and Windows by setting explicit constant frame-rate capture arguments (`-fps_mode cfr -r <fps>`, avoiding SVT-AV1 4.x `> 240 fps` VFR timebase rejection) and low-delay CBR preset tuning (`-preset 9`, `-svtav1-params rc=2:pred-struct=1`), while keeping `libvpx`/`libvpx-vp9` on `-fps_mode vfr`.
- Sync host codec fallbacks (`fallbackVideoFrom`) with Android `SessionEngine` (`quality.codec`, active codec badge in `QualitySheet`, stale status race guard, and sticky fallback warning banner).
- Redesign Android remote touch, scroll, and zoom ergonomics (`TouchGestureMath`, `RemoteGestureLayer`, `SessionScreen`, `GestureGuideSheet`): disambiguate parallel two-finger natural scrolling (targeting finger centroid in Touch mode and working while zoomed in) from focal pinch-to-zoom, pan zoomed viewports with 1-finger drag (double-tap-and-hold to remote drag), add 3-finger HUD/keyboard swipes and bottom-right `- / 1.0x / +` zoom controls.
- Classify FFmpeg configuration errors cleanly without misreporting macOS screen permission errors, and add safe process-verified stale `deskpeer-agent` lock takeover on upgrade or reload (`DESKPEER_REPLACE_LOCK_MODE=stale|force`).

## 0.0.36

- Fix macOS and Windows RTP screen capture failing on FFmpeg 9.0+ by removing the muxer-only `-thread_queue_size` flag from the input arguments (`cmd/deskpeer-agent/video_rtp_darwin.go`, `cmd/deskpeer-agent/video_rtp_windows.go`) and adding regression checks.

## 0.0.35

- Add `internal/natmap` automatic UPnP IGD v1/v2, NAT-PMP (RFC 6886), and PCP (RFC 6887) UDP port mapping with SSRF private-LAN guards, double-NAT external-IP validation, gateway warm-up caching, and extra `srflx` ICE candidate emission (`Peer.OnExtraICECandidate`).
- Add dual-port STUN NAT type and port-stride classification (`internal/natprobe` on Go and `NatProbe` on Android) plus a built-in stateless alternate-port RFC 5389 UDP STUN responder (`DESKPEER_STUN_ALT_LISTEN`) in `deskpeer-server` so single-IP self-hosted servers support NAT topology probing out of the box.
- Enhance multi-wave hard-NAT UDP hole punching (`internal/session/natpunch.go`) using Pion's live `srflx` socket with peer-hinted port-stride prediction, immediate birthday-paradox sampling for random symmetric NAT, Cone↔Cone initial delay backoff, optional `nat_type`/`nat_port_step` signaling hints, `deskpeer-agent doctor --nat`, and `DESKPEER_DISABLE_NAT_PUNCH` / `DESKPEER_DISABLE_NAT_MAP` safety switches while preserving default P2P-only sessions without silent automatic TURN fallback.
- Include desktop UI, Android client UX/theme, and signaling server hardening refinements.

## 0.0.34

- Enable `MAXBUNDLE` and `RtcpMuxPolicy.REQUIRE` on Android WebRTC (and `BundlePolicyMaxBundle` in Pion) to eliminate redundant multi-socket STUN/TURN allocations across m-lines.
- Filter loopback (`127.0.0.0/8`, `::1`) and unspecified (`0.0.0.0`, `::`) ICE candidates on both Android and Go clients/agents to keep ICE connectivity checks clean.
- Clarify Android WebRTC connection stage status (`Applying remote answer` vs `Negotiating direct P2P connection…` / `Connecting via TURN relay…`) and log `PeerConnection` state transitions.
- Add a one-tap `"Retry with TURN relay"` (`"使用 TURN 中继重试"`) action on Android P2P failure/timeout overlays to manually retry the session over TURN without altering global default P2P-only settings.

## 0.0.33

- Adopt the new C01 origami cat brand icon system across desktop and Android
- Add account-synced UI theme/layout preferences (`12T Optical` default and `Classic` fallback) with `GET/PUT /api/v1/account/preferences` and real-time WebSocket `preferences.update` cross-device sync
- Redesign all desktop views (`D01`–`D11`) and Android screens (`A01`–`A05`) around the 12T Optical workbench & segmented optical guest keypad architecture
- Implement Wake-on-LAN (`internal/wol`), QR login authorization (`internal/server/qr_auth.go`), local preference persistence, agent host system diagnostics, and PIN/ICE session diagnostics

## 0.0.32

- Prevent duplicate Windows agent reconnect storms: update the Windows NSIS installer to terminate `DeskPeer.exe` before `deskpeer-agent.exe`, add per-identity OS file locking with exit code `3` on `deskpeer-agent` (recognized by the managed app to skip respawn loops), and require 30 seconds of stable signaling uptime before resetting reconnect backoff while applying 10s–60s backoff on `StatusPolicyViolation` replacements.
- Prevent split-brain ICE routing on replaced signaling connections: strictly validate active session membership in `deskpeer-server` after authorization so stale `signal.ice` / `signal.offer` / `signal.answer` / `session.accept` messages fail fast instead of hanging until negotiation timeout, idempotently ignore late `session.end` / `session.reject` cleanup, and log connection replacements and WebSocket message errors.
- Fix STUN Fake-IP DNS repair and ICE candidate hygiene: extend `OverrideTurnIP` and `RepairFakeTurnDNS` to rewrite non-TLS `stun:` URLs using sibling records when DNS returns `198.18.0.0/15`, separate STUN vs TURN credentials in both Pion and Android `IceServer` configs, filter `198.18.0.0/15` Fake-IP and mode-mismatched ICE candidates on Android, clarify P2P-only NAT timeout guidance on desktop and Android, and log ICE state and candidate summaries.

## 0.0.31

- Overhaul video capture and RTP streaming stability: align macOS AVFoundation screen index mapping to active CoreGraphics displays, tighten capture queues and BT.709 scaling with VFR output, use wall-clock 90 kHz RTP pacing without mid-frame packet truncation, remove `-max-intra-rate` GOP stalls while restoring VP8/VP9 bitrates and low-latency encoding presets, enable 10 ms Pion NACK intervals, serialize desktop FFmpeg decoder lifecycle with dynamic P2P/TURN reorder deadlines and truncated-frame discard, handle UAC/lock-screen transient capture recovery, preserve FPS/codec across monitor switches, and convert desktop previews to RGB.
- Overhaul keyboard, pointer, IME, and Android touch input: add an unordered `pointer` WebRTC DataChannel with sequence ordering, support macOS-to-Windows/Linux Command-Ctrl swapping and `InputCompose`/`InputText`/`InputCommand` IME-safe handling, fix clamped window drag bounds and window blur button release, unify macOS/Windows/Linux modifier tracking, click-state, 2-axis scroll precision and stuck-input reset, and add Android pinch-zoom/pan, two-axis scroll, long-press right-click, double-tap drag, virtual trackpad cursor, NATIVE resolution default, and lifecycle pause/resume handling.
- Harden session connection and OS integration: add request/WebSocket keepalive timeouts, controller dial-race cancellation, startup session restore ordering before launching the managed agent, Android foreground service synchronization and API 28+ signature fallback, macOS ARC-safe mic permission handling, minimal FFmpeg PCM/aresample build support, unmanaged Win32 audio playback buffers, Session 0 `WTSSendMessageW` service consent fallback on Windows, hardened `deskpeer-service` ACL logging with `TokenLinkedToken` launch fallback, and online-first device lists with remote device deletion.
- Strengthen security, server hygiene, file transfers, self-updates, and CI: add coturn `denied-peer-ip` SSRF protections, fail-closed DTLS fingerprint checks, automatic expired token/audit pruning, controller eviction and LRU rate-limiting, non-blocking agent unattended PIN verification, atomic unique file linking, agent/service shutdown before self-update or Windows installer upgrades, and desktop test coverage across CI and release workflows.

## 0.0.30

- Replace Android `SurfaceViewRenderer` (which painted an opaque black background over the video hole and suffered Compose `NavHost` occlusion) with a hardware-accelerated `TextureViewRenderer` backed by `EglRenderer` + `GlRectDrawer`, and report `onFirstFrameRendered` only after a real EGL buffer swap.
- Add silent and explicit Windows UIPI detection (`input_privilege_required` / `ErrPrivilegeBlocked`) when an elevated administrator window holds foreground focus, keep the local cursor visible while input is blocked, show a persistent non-overwritten warning banner with dismiss controls on desktop, and localize the UIPI guidance on Windows/macOS/Android.
- Stabilize remote FPS across Windows and macOS by adding RTCP loss-streak hysteresis and cooldowns to stop frequent FFmpeg restarts, tuning GOP to 1 second (`-g 60` at 60 fps) with `-max-intra-rate 200`, larger VBV buffer, and `-thread_queue_size 64`, tightening the receiver RTP reorder window to 35 ms, and normalizing reported FPS over actual elapsed time.

## 0.0.29

- Add end-to-end Ed25519 signing and verification for WebRTC SDP DTLS fingerprints across Go desktop controller, Go agent, and Android client.
- Harden control-plane server, SQLite store, and wire protocol validation (WAL/0600 permissions, transactional refresh-token rotation, envelope identifier caps, GCM/unattended guards, clipboard wire validation, and rate/WebSocket hardening).
- Fix Go desktop, agent, Windows service, and media/IO subsystems (network timeouts and redirect guards, file transfer quotas, WASAPI/audio backpressure, multi-platform input/capture/refresh rate fixes, atomic session/window cleanup, RTP keyframe recovery, and queued host commands).
- Fix Android client security, rendering, lifecycle, and gesture bugs (logout old server before switching URL, URL validation, 401 refresh concurrency, fail-closed APK signature verification, aspect-ratio-preserving `VideoStage` touch mapping, single-threaded WebRTC executor and `DataChannel` disposal, stats `type` extraction, foreground service disconnect receiver, and scrollable landscape sheets).

## 0.0.28

- Replace sub-millisecond Windows RTP burst sleeps with a bounded coarse pacing plan (`rtpPacingPlan`) so high-resolution frames no longer stall on Windows 1–15.6 ms timer quantums.
- Fix RTP packet-gap recovery (`rtpFrameAssembler`) so an immediately following VP8/VP9/AV1 keyframe starting at a frame boundary is decoded right away instead of being skipped until the next frame marker.
- Tag FFmpeg desktop capture scaling with `out_color_matrix=bt709` to match the BT.709 receiver pipeline for sharper text and accurate colors, and speed up VP8 encoding with `-cpu-used 10`.
- Add a bounded non-blocking agent input queue that coalesces consecutive pointer moves without reordering clicks or keys, tighten Pion SCTP `RTO.Max` to 400 ms, and add low-latency flags for macOS `ffplay` system/mic audio playback.
- Fix macOS host input injection: cache Accessibility trust and virtual screen bounds for 2 s, emit proper `Dragged` events while mouse buttons are held, preserve negative sign on small scroll deltas, and align Android pointer throttling (8 ms + 16 KB backpressure + click ordering).

## 0.0.27

- Enable WebRTC default interceptors (NACK packet retransmission and RTCP reports) in Pion, widen the RTP reorder window and wait timer, preserve buffered future packets across gaps, and smooth burst pacing so mouse motion and window dragging no longer drop to 1 FPS.
- Restore automatic single-cursor mode once remote video and mouse input are active, with a toolbar “Local cursor” toggle for hosts with hidden system cursors, and stop pointer movement from triggering 120–240 Hz full UI repaints.
- Eliminate 500 ms macOS `osascript`/`pbpaste` and Windows `OpenClipboard` polling overhead via native clipboard change counters, offload I420-to-NV12 chroma interleaving off the UI main thread, route session UI updates directly to the session window, subsample preview thumbnails directly, and optimize capture scaling and input mapping.

## 0.0.26

- Fix desktop RTP video decoding by passing `-fps_mode passthrough` to FFmpeg so 90 kHz IVF streams with large high-resolution keyframes decode 1:1 instead of duplicating frames into 700+ FPS CPU saturation and frozen input feedback.

## 0.0.25

- Keep the local mouse cursor visible over the desktop session canvas so remote control never loses pointer visibility when the target host hides the system cursor or blocks input.
- Harden desktop input channel readiness checks and surface clearer input diagnostics, including Windows UIPI (`ERROR_ACCESS_DENIED`) hints when an elevated window is focused.
- Filter Clash/TUN Fake-IP (`198.18.0.0/15`) local ICE interfaces in Pion WebRTC and avoid prepending `stun.` to IP-literal TURN hosts on both Go and Android.

## 0.0.24

- Fix the Android first-frame black screen and native crash by removing the erroneous `VideoFrame.release()` in `RendererFrameSink`, serializing WebRTC teardown on the main thread, deriving STUN from TURN for P2P, and bounding cold-start session restoration timeout.
- Fix desktop session window resizing so the remote screen stays within the remaining stage height and no longer clips the bottom taskbar.
- Make the host active-session floating overlay draggable and hideable per session, while keeping restore and disconnect controls in the main window banner and system tray menu.
- Improve desktop remote control responsiveness by coalescing high-frequency pointer moves with channel backpressure protection, removing `-fflags nobuffer` from the IVF decoder to stop dropping the initial keyframe, tuning software VP8/VP9 bitrates and multithreading, adding light RTP burst pacing, and deduplicating redundant video settings updates.

## 0.0.23

- Add an Android “Force software decoding” setting for devices whose hardware VP8/VP9 decoder causes a black screen or native crash. Hardware decoding remains the default.

## 0.0.22

- Fix the Android first-frame black screen by releasing every `VideoFrame` delivered to the surface renderer, preventing decoder buffer exhaustion.
- Fix an Android native crash when leaving a session by releasing the surface renderer before the shared `EglBase`.
- Prefer VP8 in automatic mode on desktop and Android; expose AV1 only when the controller has a hardware AV1 decoder, and keep AV1 explicit.
- Enforce capture frame rate with output `-r` on macOS and Windows; this removes the macOS high-frame-rate flood and avoids the `fps` filter that the minimal Windows FFmpeg runtime does not include.
- Make P2P the default and require an explicit P2P/TURN choice; TURN is never selected automatically.
- Add STUN URLs to the ICE response, derive STUN from TURN for older servers, and repair TURN hostnames polluted by `198.18.0.0/15` fake-IP DNS.
- Hide the local pointer over the video surface, show the selected ICE candidate pair, and expose the actual TURN cap/status in the session UI.
- Stop advertising AV1 on desktop when only a software AV1 decoder is available.

## 0.0.20

- Remove the JPEG screen fallback on desktop and Android. VP9/AV1 failures now retry VP8; a VP8 failure stops video with an explicit error instead of silently degrading.
- Prefetch ICE credentials as soon as the Agent accepts a session, reuse the registered controller device ID, keep idle REST connections warm longer, and lower the natural relay nomination wait to 1 second for faster connection setup.
- Build and bundle a signed static minimal FFmpeg runtime with libvpx inside the macOS Agent app, so macOS users no longer need Homebrew FFmpeg.
- Make Android automatic codec selection prefer VP8, gate the first-frame watchdog on the actual Surface renderer callback, show a first-frame waiting state, and stop restarting the Agent encoder before the first frame or on post-first-frame PLI.
- Add controller-side session phase timing logs and release-archive checks for the bundled Agent and libvpx FFmpeg runtime.

## 0.0.19

- Replace the H.264 screen path with VP9 by default, VP8 compatibility fallback, AV1 as an explicit experimental option, and JPEG as the final protection.
- Negotiate VP9/VP8/AV1 capabilities before SDP, pre-negotiate one video m-line per codec, and switch the active track without renegotiating the session.
- Replace the Windows FFmpeg runtime with a libvpx build that encodes VP9/VP8, decodes VP8/VP9/AV1, and outputs IVF.
- Add per-codec renderer-aware first-frame watchdogs, 48dp codec controls, and clear JPEG fallback waiting/status messaging on Android.

## 0.0.18

- Clear the cached macOS permission report before relaunching a terminal-launched app through LaunchServices, preventing Screen Recording and Accessibility from remaining green with the terminal's TCC result.

## 0.0.17

- Fix Mac-to-Windows and Mac-to-Mac media setup by buffering ICE candidates per session until the matching offer is ready, rejecting failed offers instead of leaving the controller waiting, and adding a 30-second answer/ICE negotiation timeout.
- Prefer a valid sibling access token from the shared session file before rotating refresh tokens, fixing session-expired failures when the desktop client and managed Agent refresh concurrently.
- Use ScreenCaptureKit for the macOS controller's screen preview instead of the CoreGraphics capture path that could return black frames.
- Detect stale embedded development Agents and rebuild them before launch, and avoid resetting an already granted Screen Recording permission when an actual capture probe succeeds.
- Move signed auto-update archives and update manifests to `Syngnat/deskpeer-updates`; the main release keeps user installers, platform packages, install scripts, and four small migration manifests for older clients.

## 0.0.16

- Fix macOS permission checks to run through the same managed Agent executable as real capture, prefer the actual capture result over stale TCC preflight, reload the managed Agent after a successful check, and reset both the DeskPeer and DeskPeer Agent TCC entries without moving the pointer.
- Preserve verified permission reports across Agent restarts and stop macOS from selecting the Windows FFmpeg executable, fixing H.264 startup failures and the resulting black JPEG fallback.
- Fix desktop same-account connections to use server-validated `trusted` sessions instead of `attended`, so macOS-to-Windows sessions no longer wait for a local approval that can time out.
- Redesign the macOS permission card with aligned status and action columns, a single explanatory callout, a clearer optional microphone state, and ready/attention UI previews.
- Clarify English and Chinese permission guidance and require a fixed signing identity when testing macOS permissions in development.

## 0.0.15

- Fix macOS reporting Screen Recording and Accessibility as denied after they were already enabled, and add a one-click repair that clears stale TCC entries before requesting permission again.
- Send structured session error codes from the Agent and localize macOS screen/accessibility failures in the Android controller instead of showing raw English text.
- Build both macOS arm64 and amd64 packages with a fixed self-signed certificate, publish their zip/update assets, and verify architecture plus macOS 13 minimum deployment in the release workflow.
- Build native Windows ARM64 clients and Agents alongside amd64, with both installers and architecture-specific update manifests.
- Prepare multi-architecture Agent resources automatically and accept Windows-style backslash paths inside the bundled FFmpeg ZIP.

## 0.0.14

- Refresh the managed Agent's access token immediately before requesting ICE credentials, fixing Android-to-macOS sessions stalling when the long-lived signaling connection outlives the access token.
- Retry ICE credential acquisition once after a 401 by forcing a refresh-token rotation or password fallback.
- Explicitly request Baseline H.264 from the Windows Media Foundation encoder so the encoded profile matches the SDP and Android decoder expectations.
- Detect an Android H.264 renderer that receives no first frame and request the Agent's JPEG compatibility channel instead of leaving the session permanently black.

## 0.0.13

- Redesign the native desktop client around a warm-paper visual system: left workspace navigation, one device list, and a detail inspector, without duplicating devices in the sidebar.
- Show a real last-screen thumbnail in the device inspector, captured from decoded H.264 and JPEG session frames, cached per account with `0600` permissions, and never uploaded to the control plane.
- Align the macOS traffic lights with the custom titlebar mark on both the main and session windows.
- Apply the warm-paper visual system across the Android controller, including welcome, devices, remote code, session controls, settings, launcher foreground, and light system chrome, with less marketing-style copy.
- Add interaction coverage confirming that selecting a device updates the inspector.

## 0.0.12

- Add a dedicated arm64-v8a Android APK that omits x86, x86_64, and 32-bit ARM WebRTC libraries, reducing the Android download from about 62 MiB to about 28 MiB.
- Keep the universal APK for emulators, 32-bit ARM devices, and compatibility fallback.
- Select the arm64 APK automatically on 64-bit ARM devices, with universal fallback when the smaller asset is unavailable.
- Fix the Agent approval state staying busy after a cancelled remote approval, which could block later sessions.

## 0.0.11

- Fix Android H.264 sessions staying black by using one EGL share group for the hardware decoder and `SurfaceViewRenderer`, and release it only after the renderer is detached.
- Add an English default README with `README.zh-CN.md` as the full Simplified Chinese version and language links in both files.
- Add one unified GitHub Actions release workflow for Windows, Android, and the optional self-hosted Server package. Signing keys come only from repository secrets, so releases can be triggered from Windows or macOS.

## 0.0.10

- Publish Windows, Android and the optional self-hosted server package under one `v0.0.10` GitHub Release. Android now follows the desktop version instead of a separate `0.1.x` release line.
- Allow devices signed in to the same account to show server-side online state and connect directly with a server-validated trusted session; account-free guest codes still require local approval.
- Deploy the 0.0.10 control plane with the device `online` field in `/api/v1/devices`, fixing Android showing a connected Windows device as offline.
- Reuse a still-valid persisted access token on restart and recover from refresh-token rotation, keeping desktop sign-in state across restarts and development reloads.
- Add a native Android 8.0+ controller with account login, device lists, guest remote codes, attended approval, encrypted 6-digit unattended PINs, H.264 RTP with JPEG fallback, direct-touch and trackpad input, monitor switching and 720p/1080p/native quality controls.
- Add Android in-app updates against unified `v*` releases, with APK SHA-256 checksum and signer verification before handing installation to the Android system installer.
- Persist Android tokens and Ed25519/X25519 identity material with Android Keystore AES-GCM encryption, and follow the Android system language for English and Simplified Chinese.

## 0.0.9

- Switch Windows builds to a checked-in minimal FFmpeg 8.1 shared runtime (6.2 MiB unpacked, 2.4 MiB archive), reducing the installer from about 60.7 MiB to about 12.6 MiB and the full update archive from about 82.7 MiB to about 16.6 MiB.
- Replace the separate updater window with a right-side update drawer inside DeskPeer, with release notes, signed-build status, download progress/speed/ETA, cancellation, background download, retry, and restart actions.
- Show an indeterminate download state until the server reports the archive size, and retry a failed download without starting a new version check.

## 0.0.8

- Split text/image clipboard and file clipboard into separate host permissions, make file transfer permission explicitly bidirectional, and keep file clipboard latest-wins while showing receiver acknowledgements.
- Add Windows file clipboard support through `CF_HDROP`: copying up to 32 regular files transfers them over the `files` channel and makes them pasteable on the other PC.
- Make explicit file transfer bidirectional, including a Send file action on the controlled PC's session banner and a receiver on the controller.
- Replace the Windows approval popup with a MyGo-native two-column security dialog that shows the requesting device, session, countdown, and per-session permission controls.
- Enforce host-granted mouse, keyboard, clipboard, file, system-audio, and microphone permissions on the Agent, mirror effective permissions to the controller, and keep legacy approval files compatible by defaulting missing permissions to full access.
- Harden H.264 RTP recovery with a 30 ms reorder window, PLI on sequence gaps, dropping partial access units until the next SPS/PPS + IDR, and restarting the controller decoder when the encoded size changes.
- Request JPEG fallback from the Agent after repeated controller decoder failures, retry the fallback request until `video.status` acknowledges the transport change, and bound decoder stderr/fallback details.
- Adapt H.264 bitrate from RTCP Receiver Report loss, temporarily reduce frame rate and bitrate during file transfer, and cap decoded Y4M dimensions plus FFmpeg `max_pixels`.
- Buffer controller and probe ICE candidates until `session.request` and the SDP offer are sent, and retry selected-candidate-pair detection for TURN policy selection.

## 0.0.7

- Move the Windows screen path to H.264 RTP with Media Foundation hardware encoding (`h264_mf`), up to 60 fps, 1-second keyframes, resolution-aware bitrates, and SDP profile levels that match the encoded stream.
- Keep JPEG/DataChannel as an automatic low-latency fallback, with resolution/transport frame caps, a bounded SCTP queue, 500 ms screen retransmits, and stale-frame dropping.
- Bundle a pinned FFmpeg 8.1 LGPL-2.1-or-later shared runtime under `ffmpeg/` in the Windows package, so users no longer need a separate FFmpeg installation.
- Retain the displayed YUV frame until the next `UpdateYUV` upload and accept new Y4M dimensions when the encoder restarts, fixing tearing, corruption, and resolution-change decoder failures.
- Start WebRTC with trickle ICE instead of waiting for full candidate gathering, and buffer early ICE candidates until the remote SDP is ready so first-frame setup is shorter and reliable.
- Decode only the newest received screen frame off the DataChannel callback, so JPEG decoding cannot block input, audio, or control processing.
- Show a persistent topmost controlled-session strip and native notification on the controlled PC, with a local Disconnect action that sends `session.end` to the controller.
- Stage the managed Agent into a private temporary directory in development builds, so `mygo dev` can replace the built Agent on Windows instead of failing on the running executable lock.

## 0.0.6

- Switch unattended access from a free-form password to an exact 6-digit numeric PIN while keeping Argon2id storage, X25519/AES-GCM encryption and the failed-attempt gate.
- Fix remote-code input so 3-digit grouping preserves the caret after the 4th and 7th digits, and pasted spaces or hyphens normalize to the same format.
- Fix successful remote-code joins stopping silently before starting the session; the Connect button now shows a visible connecting state.
- Remove the duplicate language selector from the title bar while keeping language selection in Settings.
- Place new Windows installs in a `DeskPeer` folder below the chosen parent and add an `Uninstall DeskPeer` Start menu shortcut to the generated `Uninstall.exe`.

## 0.0.5

- Add account-free remote-code sharing on both sides. When signed out, the managed Agent now starts in anonymous share mode, registers an ephemeral target, and publishes a temporary code without writing that target into the account device list.
- Add anonymous share registration, share tokens, code creation, TURN credentials, and `/ws/share` signaling routes; ephemeral targets live only in server memory and still require local approval for every session.
- Keep signed-in and signed-out target lifecycles separate: login switches to the persistent target Agent, while sign-out returns to anonymous sharing.
- Fix the stuck “preparing this PC for remote sharing” state by starting the share Agent without an account and logging fatal Agent startup errors.
- Mark local development builds with a `-dev` version suffix so they are distinguishable from packaged releases.
- Deploy the updated control plane with role-aware device registration and anonymous share routes.
## 0.0.4

- Unify signed-in and signed-out navigation into four top-level entries: account/devices, remote code, local PC, and settings.
- Isolate guest remote-code sessions on a separate API client, so entering a guest code cannot overwrite the signed-in account's access or refresh tokens.
- Clear guest session state when leaving remote code while keeping the account chip and sign-out action available.
- Make the managed Agent the sole owner of target-device registration, fixing duplicate identity writes and Windows access-denied races.
- Keep signed update assets in the desktop release, publish full updates only without delta packages, and stop bundling standalone Agent/server archives or duplicate checksum files in the client release.

## 0.0.3

- Add login-free remote code sharing with 9-digit codes, 10-minute expiry, target-side approval and a 12-hour in-memory guest session.
- Add self-service registration with disposable-email detection, per-IP login/registration limits and SQL-injection/security-header hardening.
- Persist refresh tokens securely and restore the main and session window geometry across restarts.
- Ship the managed target Agent inside the desktop client and start it automatically after login; no separate Agent installation or manual start is required.
- Auto-register controller and target devices, hide controller identities and remove manual local-device registration.
- Redesign the native login, devices, local PC and settings screens with theme, language and copy-feedback support.
- Document guest pairing, `/ws/guest` and role-aware device routing.

## 0.0.2

- Add 30/60/120/240 fps target options, defaulting to the highest option at or below the remote monitor refresh rate.
- Add native-ratio resolution presets, defaulting to the remote monitor's native resolution.
- Enforce the 1280x720 relay frame cap and fix the overwritten ICE transport-state callback.
- Report measured fps and the last frame size from the media probe.

## 0.0.1

- First public Windows release.
- P2P-first remote desktop with TURN relay fallback.
- Screen, keyboard, mouse, system audio, microphone, clipboard, file transfer and monitor selection.
- Signed in-app updates from GitHub Releases.

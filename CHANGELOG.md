# Changelog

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
- Redesign Android and iOS remote sessions around a UU Remote-style draggable edge-snapping floating dock (`FloatingDockMath`), unified Android 12T Optical UI design language on iOS (`DeskPeerTheme`, `DeskPeerComponents`, 9-slot dialer, full settings cards), native system & third-party default IME bridges (`SystemImeBridge` / `RemoteImeTextField`), and desktop QR login approval scanners (`QrScannerDialog` / `QrScannerSheet`).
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

<!-- reviewed-through: 2026-12-02 (seed audit; nightly review not started yet) -->
# Lessons from merged work

这份文件只记录“已经发生过、以后还可能再犯”的工程教训（错题本 / 记账本）。每条必须能指向证据：commit、PR、失败 CI、reopen 的 issue，或一次真实的用户复现。

格式：

- **规则**：一句话，能直接执行。
- **原因**：为什么这条规则存在。
- **证据**：具体 commit / PR / run / issue，不接受“感觉”。
- **Seen**：这个错误在多少个不同日期被看到；同一天只算一次。
- **正确做法**：下次应该怎么做。

规则在 **3 个不同日期**被看到后，移入 [`docs/code-standards.md`](docs/code-standards.md)，并尽量落成一个 guard test 或 CI 检查。只写进文档、没有执行机制的规则，优先级低于 guard test。

---

## 种子教训（2026-12-02 仓库审计）

> 这些是本次审计已经能证实的结构性问题，先作为种子记录；夜间复盘开始后，用真实事故证据替换或补充，不要把它们当成“已经验证过很多次”的结论。

### L-001 发布门禁必须验证 `CI Gate`，不能跳过跨平台测试与 Lint

- **规则**：任何正式发版必须等待当前 commit 的 `CI Gate`（汇总桌面三平台测试、交叉编译、Android 单测+Lint、iOS Core 单测与无签名构建）通过；改名/移动检查名先搜全仓引用。
- **原因**：`.github/workflows/ci.yml` 原先没有统一的 `CI Gate` 聚合 job，`.github/workflows/release.yml` 也只校验版本号和签名密钥，未等 `CI Gate` 完成就拉起发布构建，导致多次发版后紧跟 CI / Lint / 平台修复补丁。
- **证据**：`4e0e020` 发版后紧跟 `2fa6187`（Linux 黑屏单测关闭顺序与 Android 编译错误）、`725f945`（Android Compose `LocalContextGetResourceValueCall` Lint）；`060bb24` 发版后紧跟 `6a83c26`（Android 视觉测试签名不匹配与服务端竞态）；`5ceed07` 发版后紧跟 `3e0a29b` / `b4322b4` / `ac9b142`。本次已补齐 `ci.yml` 的 `CI Gate`、`release.yml` 的 `Verify CI Gate` 及 `internal/repoguard` 契约测试。
- **Seen**：1×（2026-12-02，种子审计；后续按真实复发日期累加）
- **正确做法**：`release.yml` 的 `verify` 依赖 `verify_ci`；旧提交重跑仅允许维护者显式传入 `allow_missing_ci`；修改门禁名时同步更新 `ci.yml`、`release.yml`、`tools/apply-branch-protection.sh` 与 `internal/repoguard/workflow_contract_test.go`。

### L-002 跨端 wire 协议变更必须同步 Go / Android / iOS 三端，并防御 `omitempty` 与平台换行差异

- **规则**：修改 `internal/protocol/` 或 WebSocket / DataChannel wire 结构时，必须同步核对 Go、Android、iOS 三端编解码，并显式兼容 Go `omitempty` 缺省字段和 `\r\n` / `\n` 换行。
- **原因**：Go 侧 `omitempty` 会省略空值或零值字段，而 Swift `Codable` 若使用非可选字段会直接解码失败；WebRTC SDP / 二进制 SCTP 帧在不同系统或 Pion 版本下存在 CRLF 与帧类型差异。
- **证据**：`e8feadb`（Go `omitempty` 导致 iOS `ProtocolModels.swift` 解码失败、Pion 二进制 SCTP 控制帧被跳过）；`c05314e`（Swift 按字符拆分 CRLF 导致 SDP 指纹提取失败 `CryptoError 4`）；`b562597`（Android/iOS 偏好同步未保留高码率上限从而覆盖桌面端配置）。
- **Seen**：1×（2026-12-02，种子审计；后续按真实复发日期累加）
- **正确做法**：Swift/Kotlin 对 Go `omitempty` 字段统一使用缺省兼容解码（`decodeIfPresent` / 默认值）；SDP 按 `\r\n` 与 `\n` 归一化拆行；在 `internal/protocol`、Android `ProtocolModelsTest` 与 `ios/DeskPeerCoreTests` 同步补测边界 payload。

### L-003 跨平台测试、Android Compose Lint 与 iOS 跨模块可见性不可互相替代

- **规则**：涉及平台条件编译、Android Compose 或 iOS `DeskPeerCore` 公开接口的修改，必须在对应目标平台检查单元测试、Lint 与跨模块符号可见性，不能只靠本机单端绿灯推定通过。
- **原因**：macOS 本机只跑 `go test ./...` 无法发现 Linux/Windows 无支持路径分支、Android Compose Lint 规则报错，以及 iOS `DeskPeerApp` 引用 `DeskPeerCore` 时缺失 `public` 构造或属性的问题。
- **证据**：`2fa6187`（Linux 无黑屏路径在 `Close` 后才验 `ErrUnsupported`，且 `SystemImeBridge.kt` `apply` 内属性被外层参数遮蔽）；`725f945`（`QrScannerDialog.kt` 触发 Compose `LocalContextGetResourceValueCall` Lint）；`aa3c6d1`（iOS `SessionEndPayload` 缺 `public init`、`VideoCodec.wireValue` 缺失、Windows 单测 15ms 超时抖动）。
- **Seen**：1×（2026-12-02，种子审计；后续按真实复发日期累加）
- **正确做法**：改 Android UI 跑 `./gradlew testDebugUnitTest lintDebug`；改 iOS `DeskPeerCore` 跑 `swift test` 并核对 `public` 成员及 `DeskPeerApp` 调用；平台 stub/unsupported 分支单独测；避免 10–20ms 等易受 CI 计时粒度影响的脆弱超时。

### L-004 精简 FFmpeg 构建脚本与五处版本号必须保持单一契约，避免易拆分的 Shell 引号

- **规则**：发版前五处版本号必须同提交对齐且受 `repoguard` 校验；三端精简 FFmpeg 脚本改动后必须验证编解码器与许可证清单，复杂命令行使用数组/临时脚本而非易拆分的拼接字符串。
- **原因**：DeskPeer 的统一版本分散在 `mygo.json`、`android/app/build.gradle.kts`、`internal/server/server.go`、`ios/project.yml` 和 `CHANGELOG.md`；精简 FFmpeg 跨 bash/PowerShell/MSYS2 运行，参数引号或内置解码器/许可证缺失会直接打断发布流水线。
- **证据**：`3fbfe77`（移除与 FFmpeg 9 不兼容的 `thread_queue_size` 参数）；`0462c83`（补齐精简 FFmpeg `rawvideo` 解码器）；`b4322b4`（PowerShell 引号拆分导致 Windows FFmpeg 运行时 DLL 收集失败，改用临时脚本）；`3e0a29b`（补充 `libvpx` 许可证文件兜底）。
- **Seen**：1×（2026-12-02，种子审计；后续按真实复发日期累加）
- **正确做法**：改版本号前先查五处同步并跑 `go test ./internal/repoguard`；改 `tools/build-ffmpeg-minimal*` 时避免复杂内联引号拼接，并核对编码器、解码器与第三方许可证产物。

### L-005 超大核心文件禁止继续膨胀，新逻辑必须拆文件并配回归测试

- **规则**：`cmd/deskpeer/session_controller.go`、`cmd/deskpeer-agent/main.go`、`SessionEngine.kt`、`SessionView.swift`、`WebRTCSessionEngine.swift`、`SessionScreen.kt`、`devices_view.go` 等超标文件禁止继续净增大量逻辑，新功能或复杂修复必须拆分到独立文件。
- **原因**：核心会话与主界面文件已超过 1000–2900 行，把新状态机、平台补丁和 UI 交互继续堆进同一文件会放大并发与生命周期回归概率，也降低可读性与可测性。
- **证据**：2026-12-02 行数审计：`cmd/deskpeer/session_controller.go`（2978 行）、`cmd/deskpeer-agent/main.go`（2294 行）、`SessionEngine.kt`（2188 行）、`SessionView.swift`（1524 行）、`WebRTCSessionEngine.swift`（1460 行）、`SessionScreen.kt`（1152 行）、`cmd/deskpeer/devices_view.go`（1078 行）。
- **Seen**：1×（2026-12-02，种子审计；后续按真实复发日期累加）
- **正确做法**：新建生产源文件推荐 ≤ 400 行、上限 800 行（新版前端手写文件由 `internal/repoguard/ui_architecture_test.go` 强制限制 `≤ 400` 行且单函数 `≤ 150` 行）；触碰上述超标文件时把新策略/解析/视图拆到同包或同目录新文件，旧文件只做接线，且桌面旧 UI 文件不得突破 `TestLegacyUIFilesDoNotBloat` 行数上限。

### L-006 多端并发状态、锁接管与 UI 线程队列必须显式覆盖竞态

- **规则**：涉及多端状态同步、进程锁接管、WebSocket 推送、媒体轨切换或原生回调生命周期的改动，必须明确线程/协程归属并运行竞态或生命周期测试。
- **原因**：桌面 UI 回调、后台 WebSocket、Agent 单实例锁以及 Android/iOS WebRTC 原生对象销毁之间极易发生竞态或使用已释放对象，且普通单测在无 `-race` 时经常漏过。
- **证据**：`b562597`（桌面端待同步偏好上传移入 UI 线程队列并原子化 `signalingPinged`、Android 切轨回读旧轨与 JNI disposed 竞态）；`6a83c26`（服务端偏好推送竞态）；`0462c83` 与 `d99e8ca`（双实例 Agent 锁互抢与旧进程锁接管）。
- **Seen**：1×（2026-12-02，种子审计；后续按真实复发日期累加）
- **正确做法**：涉及并发状态/锁/通道的 Go 包至少跑 `go test -race`；Android/iOS 异步回调必须检查销毁状态或切回主线程，并补充并发/竞态单测。

### L-007 禁止缺少本地真实编译验证时直推 main 并触发发布，跨平台改动必须通过统一预检

- **规则**：提交和推送前必须执行 `bash tools/verify-local.sh` 并启用 `.githooks/pre-push`；本机缺少对应端完整编译器（如无 Xcode 改 iOS）时禁止直推 `main` 或提前触发 `release.yml`，必须走 PR 分支等 `CI Gate` 绿灯后再合并发布。
- **原因**：批量跨 Go / Android / iOS 提交直推 `main` 且未在本地运行目标端编译器与跨平台交叉单测编译，会导致语法/类型错误或 `*_linux_test.go` 断言错在云端逐层暴露，并连带触发失败的发布工作流。
- **证据**：`1f139aa` / CI `#46904742674`（`SessionEngine.kt` 多余大括号导致 `:app:compileDebugKotlin` 失败、`command_linux_test.go` 断言与 `--latency-msec=20` 失配）与 `3ba525c` / CI `#46912025403`（`WebRtcStatsParser.kt` `Pair` 与 `Map.Entry` 类型退化为 `Any` 导致二次失败）。
- **Seen**：1×（2026-12-02）
- **正确做法**：所有修改均先通过 `tools/verify-local.sh`（覆盖 Go 全量测试、`linux`/`windows` 交叉测试编译与 vet、本地 Android SDK 36 Gradle 单测+Lint+构建、iOS `DeskPeerCoreVerify` + `swiftc -parse`），`main` 开启 `main-protection` 强制 PR 与 `CI Gate`。

### L-008 自定义 `transport.Net.ListenUDP` 包装禁止包裹组播/广播 socket，且原生端 WebRTC 应禁用未使用的 Pion mDNS 监听

- **规则**：为 Pion `SettingEngine.SetNet` 实现自定义 `ListenUDP` 包装（如 NAT 打洞/端口映射拦截）时，必须在调整缓冲区与包装之前同时基于 `locAddr` 和 `c.LocalAddr()` 原样透传所有组播与广播 UDP socket；同时，对于仅含原生 Go/Android/iOS 客户端（不发送浏览器 `.local` mDNS 候选）的会话层，显式调用 `settingEngine.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled)`，并用单测同时验证 `x/net/ipv4.NewPacketConn` 兼容性和 P2P/Relay 会话零 mDNS 协程与 socket。
- **原因**：`pion/ice` 默认启用 `MulticastDNSModeQueryOnly`，会为每个会话（包括 `ForceRelay`）打开 `224.0.0.251:5353` / `[ff02::fb]:5353` 组播连接并交给 `golang.org/x/net/ipv4.NewPacketConn` / `ipv6.NewPacketConn`，后者依赖底层 `*net.UDPConn` 实现 `SyscallConn()` 与 `ReadMsgUDP()`；一旦被 `trackedUDPConn` 包装，`ipv4.PacketConn.ReadFrom` 与 `Close` 都会立即返回 `errInvalidConn`，导致 `pion/mdns/v2.(*Conn).readLoop` 在非 `net.ErrClosed` 错误上无限空转打日志、触发高频 GC 与唤醒，且在会话关闭后永久泄漏无法退出；此外即使不包装，上游 `pion/mdns/v2@v2.2.2` 在遇到持续性 OS 读错（如 macOS 本地网络权限拒绝/防火墙 `EPERM`）时同样无退避空转，且无端接收局域网 Bonjour 广播造成唤醒。
- **证据**：2026-12-03 用户反馈 iOS 控 Mac 时 `deskpeer-agent` 在活动监视器占用 `313.0%` CPU 与 `111,883` 闲置唤醒；本地 `go tool pprof` 复现空载 P2P 会话占用 `264.6%` CPU，热点直指 `github.com/pion/mdns/v2.(*Conn).readLoop`，且每次 `Peer.Close()` 泄漏一个空转 goroutine；进一步复测确认未禁用 mDNS 时 P2P 与 `ForceRelay` 会话各自仍会拉起 4 个 `pion/mdns/v2` 协程。
- **Seen**：1×（2026-12-03）
- **正确做法**：在 `internal/session/peer.go` 中设置 `settingEngine.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled)`，并在 `internal/session/natpunch.go` 的 `punchNet.ListenUDP` 与 `bufferedUDPNet.ListenUDP` 中优先检测 `locAddr` 与 `LocalAddr()` 的组播/广播地址并原样返回底层连接；配套 `TestPunchNetSkipsWrappingMulticastAndBroadcastSockets`、`TestPunchNetMulticastSocketWorksWithIPv4PacketConn`、`TestPeerDisablesMDNSInP2PAndRelayModes` 与 `TestPeerCloseDoesNotLeakMDNSReadLoop` 回归校验。

### L-009 桌面端“直接退出”不能依赖 `lastWindowClosed`，隐藏辅助窗口必须销毁且退出时必须同步回收托管 Agent 进程树

- **规则**：MyGo 桌面应用启用“关闭窗口直接退出”时，主窗口 `OnClose` 必须显式触发 `mygo.App.Quit()` 并在退出钩子中同步等待托管子进程退出；辅助窗口（如 `hostSessionWin`）在会话结束或清理时必须 `Destroy()` 而非仅 `Hide()`；桌面端入口必须启用 `mygo.App.RequestSingleInstanceLock()`，托管 Agent 在 Windows 上绑定 `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE` Job Object、在 Unix 上绑定独立进程组并在退出时回收整棵子进程树。
- **原因**：`hostSessionWin` 以 `SkipTaskbar: true` + `DisableClose: true` 创建并在会话结束后仅调用 `Hide()`，导致 `len(mygo.Windows())` 永久大于 0；主窗口 `handleWindowClose` 在 `!closeToTray` 时未主动调用 `mygo.App.Quit()`，致使 MyGo 的 `lastWindowClosed()` 永不触发、`OnWillQuit` 和 `stopManagedAgent()` 永不执行，`DeskPeer` 与 `deskpeer-agent` 留在后台继续保持信令在线、远控码仍可连接；叠加未启用单实例锁，用户再次启动会产生多个残留 `DeskPeer` 进程。
- **证据**：2026-12-03 用户 Windows 真机复现与任务管理器截图显示：设置“直接退出”关闭窗口后任务管理器仍残留 2 个 `DeskPeer` 进程和 1 个活跃的 `deskpeer-agent` 进程（64.9% CPU / 0.1 Mbps），且控制端输入已退出被控端的远控码仍可发起连接等待被控同意。
- **Seen**：1×（2026-12-03）
- **正确做法**：在 `cmd/deskpeer/close_behavior.go` 的 `handleWindowClose` 中 `!closeToTray` 直接调用 `beginQuit()`（置 `quitting`、销毁托盘与 `hostSessionWin` 并调用 `mygo.App.Quit()`）；在 `cmd/deskpeer/host_session.go` 的非活跃与清理路径销毁 `hostSessionWin`；在 `cmd/deskpeer/main.go` 接入 `RequestSingleInstanceLock()` 与幂等 `shutdown()`（调用 `stopManagedAgentAndWait()`）；在 `managed_agent_windows.go` / `managed_agent_other.go` 分别用 Job Object / 进程组确保子进程树同步回收，并以 `cmd/deskpeer/close_behavior_test.go` 覆盖回归。

### L-010 Windows `LocalSystem` 服务子进程不能依赖 `os.UserHomeDir()` 作为下载目录，会话瞬态反馈不得仅写入会被帧率轮询覆盖的 `cs.status`

- **规则**：由 `DeskPeerService`（`LocalSystem`）在用户会话中拉起 `deskpeer-agent` 时，服务配置与 Agent 必须显式透传并兜底解析活动控制台用户的 Profile 路径，禁止让 `downloadDir()` 静默落入 `systemprofile\Downloads\DeskPeer`；同时，控制端用户主动操作（如文件发送、接收、报错）的进度与结果必须渲染在独立、持久可见的会话浮层/卡片中，不得只依赖每秒会被视频帧率刷新覆盖的 `cs.status`。
- **原因**：`deskpeer-service.exe` 复制自身 `LocalSystem` Token 并用 `CreateEnvironmentBlock` 创建 Agent 环境，若未配置 `DESKPEER_DOWNLOAD_DIR`，`os.UserHomeDir()` 会解析到受系统保护的 `C:\Windows\System32\config\systemprofile`；而控制端 `chooseAndSendFile()` 全程只更新顶部状态栏小字 `cs.status`，`videoDisplayLoop` 每 1 秒都会把 `cs.status` 无条件覆盖为视频流帧率，导致文件传输无论是瞬间完成还是失败报错都像“毫无反应”。
- **证据**：2026-12-03 用户反馈 Mac 控制 Windows 时选择文件传输毫无提示且被控端未收到文件；排查确认 `cmd/deskpeer/win_service_windows.go` 的 `syncWindowsServiceConfig` 未注入 `DownloadDir` / `DESKPEER_DOWNLOAD_DIR`，`cmd/deskpeer-agent/main.go` 的 `downloadDir()` 直接使用 `os.UserHomeDir()`，`cmd/deskpeer/session_controller.go` 的 `chooseAndSendFile()` 未调用 Toast/独立进度卡且被 `cmd/deskpeer/session_video_rtp.go:827` 每秒覆盖。
- **Seen**：1×（2026-12-03）
- **正确做法**：在 `syncWindowsServiceConfig` 注入当前登录用户的 `DESKPEER_DOWNLOAD_DIR` 并在 `cmd/deskpeer-agent/main.go` 的 `resolveDownloadDir` 中对 `LocalSystem` / `systemprofile` 通过 `winlock.ActiveConsoleUserHomeDir()` 回退到活动控制台用户目录（及 `PUBLIC\Downloads\DeskPeer`）；收紧分片 `ChunkSize = 60 << 10`（含 41B 帧头严格 `< 64 KiB`）；控制端使用独立不抢焦点的 `renderFileTransferCard` 展示传输进度、远端保存回执与需关闭才消失的错误提示，被控端在完成后写入 `LastReceivedFile` 并发送 Toast/系统通知。

### L-011 macOS 断开自动锁屏不得直接调用 `pmset displaysleepnow`，息屏重连前必须先唤醒显示管线并轮询活动显示器

- **规则**：macOS 被控端“断开会话自动锁屏”必须通过 `SACLockScreenImmediate`（`login.framework`）锁定当前登录会话，严禁在常态 CGO 构建中直接调用 `pmset displaysleepnow` 将显示器硬件置入休眠；同时，`deskpeer-agent` 在枚举显示器、开启隐私黑屏与远控期间必须通过 `capture.EnsureMonitors()`（触发 `IOPMAssertionDeclareUserActivity` 唤醒并短暂轮询）与 `capture.HoldDisplayAwake()`（`kIOPMAssertionTypePreventUserIdleDisplaySleep`）确保显示器处于活动在线状态。
- **原因**：`pmset displaysleepnow` 会关闭 macOS 显示硬件供电与显示管线，致使 `CGGetActiveDisplayList()`（以及 `screenshot.NumActiveDisplays()`）返回 `0` 个活动显示器；第一次会话退出后若触发该命令，随后所有重连会话在开启隐私黑屏与启动视频采集时都会直接失败（`no active macOS displays found` / `no monitor is available for RTP capture`），并在退出时再次执行 `pmset displaysleepnow` 形成死循环。
- **证据**：2026-12-03 用户反馈 Android 控 Mac 首次正常、退出后第 2/3/4 次重连均报 `RTP screen video failed: no monitor is available for RTP capture`；实机 `managed-agent.log` 记录 `auto-locked workstation on disconnect` 后紧随的 3 次重连均在 `enable privacy curtain failed err="no active macOS displays found"` 与 `no monitor is available for RTP capture` 处中止。
- **Seen**：1×（2026-12-03）
- **正确做法**：在 `internal/screenlock/lock_darwin.go` 动态加载 `SACLockScreenImmediate` 完成即时锁屏而不熄灭活动显示器；在 `internal/capture/wake*.go` 实现跨平台 `EnsureMonitors` / `WakeDisplay` / `HoldDisplayAwake` 并接入 `cmd/deskpeer-agent/main.go` 的 `monitorList()` / `refreshMonitorList()` 与 `cmd/deskpeer-agent/host_session.go` 的 `startHostPresence()`，配套符号加载、显示器唤醒轮询及休眠保持回归测试。

### L-012 改动服务端代码发版后必须同步部署线上信令服务器，禁止客户端新特性先于信令服务端上线

- **规则**：凡涉及 `internal/server/`、`internal/store/`、`internal/unattended/` 或协议字段变更并发布新版本时，必须在 Release 发布完成后同步将线上信令服务器（`signal.syngnat.top`）升级至对应版本并验证 `/healthz` 返回最新版本号；该过程必须由 `.github/workflows/release.yml` 的 `deploy-server` 任务在 `publish` 成功后自动完成（SHA-256 校验、备份 SQLite 与二进制、升级重启、健康探测及失败回滚）。
- **原因**：客户端与被控端发布至 `v0.0.44` 后，若未同步重启升级运行在 `ONIE-VN-HCM` 上的 `/usr/local/bin/deskpeer-server`（仍停留在 `v0.0.36`），服务端既不会迁移 `devices.device_code` 字段也不会路由固定设备码访客请求，导致客户端“固定设备码”卡片长期卡在“启动中”且跨账号 PIN 无法命中。
- **证据**：2026-12-03 用户反馈 `v0.0.44` 桌面端固定设备码一直显示 `启动中`；排查发现 `https://signal.syngnat.top:8443/healthz` 仍返回 `"version":"0.0.36"`，且 `managed-guest-code.json` 缺少 `device_code` 字段，`.github/workflows/release.yml` 仅构建上传 `deskpeer-server-*.zip` 而无自动部署步骤。
- **Seen**：1×（2026-12-03）
- **正确做法**：维护可复用的 `deploy/onie/upgrade-server.sh`（按 `SHA256SUMS` 校验归档、停服备份 SQLite、原子替换并在 `/healthz` 探测失败时自动回滚至 `.prev`），并在 `.github/workflows/release.yml` 的 `publish` 之后追加 `deploy-server` job 通过 GitHub Actions SSH Deploy Key 自动升级线上信令服务器，同时由 `internal/repoguard/workflow_contract_test.go` 守卫该发布契约。

### L-013 Windows NSIS `InstallDir` 未设尾部反斜杠时浏览选同名目录会触发双层 `\DeskPeer\DeskPeer`

- **规则**：Windows 安装包在 `packaging/windows/installer.nsh` 的 `NormalizeDeskPeerInstallDir` 中必须循环裁剪 `$INSTDIR` 末尾所有 `\` 与空格、在不命中既有 `$INSTDIR\DeskPeer.exe` 时折叠重复的末尾 `\DeskPeer\DeskPeer` 段，并在 `.onVerifyInstDir` 触发折叠时通过 `WM_SETTEXT` 同步更新目录页输入框（`#32770` 子控件 `1019`）。
- **原因**：MyGo 生成的 NSIS 脚本使用 `InstallDir "$LOCALAPPDATA\Programs\DeskPeer"`（无尾部 `\`），导致 NSIS 将 `DeskPeer` 设为目录浏览的自动追加子目录名；当用户在安装向导点击“浏览”并选中或新建名为 `DeskPeer` 的目录（如 `D:\DeskPeer`）时，NSIS 会自动追加一层变成 `D:\DeskPeer\DeskPeer`，而原宏仅检查末级目录名是否为 `DeskPeer` 即直接跳过，且仅剥离单次 `\`、未处理尾部空格和空路径，最终造成套娃安装路径 `...\DeskPeer\DeskPeer`。
- **证据**：2026-12-03 用户反馈 Windows 安装选择目录后落入 `\DeskPeer\DeskPeer` 两层目录；核查 `packaging/windows/installer.nsh` 原 `NormalizeDeskPeerInstallDir` 与 `github.com/egoist/mygo@v0.10.0/cmd/mygo/nsis.go` 确认 `InstallDir` 自动追加行为与末级 `StrCmp $0 "DeskPeer" done_${ID}` 盲区。
- **Seen**：1×（2026-12-03）
- **正确做法**：保持 `.onInit` 中的 `!insertmacro NormalizeDeskPeerInstallDir init 0` 与 `.onVerifyInstDir` 中的 `!insertmacro NormalizeDeskPeerInstallDir verify 1`，并通过 `internal/repoguard/windows_installer_test.go` 验证去双层逻辑、UI 同步不死循环及（Windows CI 上的）`makensis` 编译与运行时结果。

### L-014 高延迟下 Agent `5s` 心跳自杀与 Cloudflare 代理接入前的真实 IP / Fake-IP 隔离

- **规则**：`deskpeer-agent` 信令保活不得因单次短超时（5s）直接断连进入 30s 退避循环，必须允许至少连续 2 次心跳失败后再主动断连；同时，将 `signal.` 接入 Cloudflare 橙云/优选前，服务端必须开启可信代理白名单校验（仅对 Cloudflare IP 段信任 `CF-Connecting-IP`），且客户端 `RepairFakeTurnDNS` 禁止将 `signal.` 作为 STUN/TURN 真实 IP 回退候选。
- **原因**：用户 Mac 直连越南信令服务器出现 5000ms+ 波动时，`keepSignalAlive` 原 15s 周期 + 5s 超时在 20s 内自杀断连，未达到 30s 稳定阈值导致退避锁死在 30s，iOS 5G 侧持续收到 `target device is offline`；而若直接给 `signal.` 开启 Cloudflare 橙云，服务端原 `r.RemoteAddr` 限流会让全员共享 CF 回源 IP 触发 `429`，且 `resolveSiblingRealIP` 会把 TURN/STUN 错导至 CF 代理 IP。
- **证据**：2026-12-03 用户实机反馈 iOS（5G）控制跟前 Mac 报 `target device is offline` 且 Mac 端信令测速 5000+ ms / 显示离线；核查 `cmd/deskpeer-agent/main.go:534-552`、`cmd/deskpeer/account_sync.go:314-344`、`internal/server/server.go:264-285` 与 `internal/client/client.go:714-740` 确认上述三处放大链条。
- **Seen**：1×（2026-12-03）
- **正确做法**：在 `cmd/deskpeer-agent/reconnect.go` 通过 `runSignalKeepalive` 使用 `20s` 间隔、`10s` 超时与连续 2 次失败断连，并同步放宽桌面端 `pingSignalingNow()` 超时至 `10s` 且给账号同步 WS 加 `25s` 保活；在 `internal/server/proxy_ip.go` 按 `DESKPEER_TRUST_CF_PROXY=1` 校验 Cloudflare CIDR 后提取 `CF-Connecting-IP`；在 `internal/client/client.go` 仅查 `stun.`/`turn.` 并过滤 Cloudflare CIDR；在三端客户端将 `target device is offline` 本地化为可排查提示。

### L-015 切换默认信令服务器时必须在全端自动迁移本地持久化的旧默认地址

- **规则**：更换客户端默认信令服务器地址（如 `defaultServerURL` / `DEFAULT_SERVER_URL`）时，Desktop、Agent、Android、iOS 必须同步把历代旧默认地址纳入 `isDefaultServerURL` / 入口解析并在启动读取本地配置时自动迁移回当前默认地址（清空自定义覆盖值），禁止仅修改编译期默认常量。
- **原因**：`v0.0.45` 及更早版本会把当时生效的默认地址（`https://signal.syngnat.top:8443`）作为明文持久化写入本地 `ui-prefs.json` 或客户端存储；同时 Windows 客户端在决定是否托管被控端时仅检查 `DeskPeerService` 是否 `Running`，未校验 SCM 中的 `--agent` / `--config` 是否指向当前安装目录的 `deskpeer-agent.exe` 与 `C:\ProgramData\DeskPeer\service-agent.json`。切换默认节点为 `https://43.139.148.5` 后，旧服务若仍指向历史目录（如 `2026/11/28`）与旧 `agent.json`，就会让桌面端连新服而托管 Agent 连旧服，各自在线却处于两个独立内存 `hub`，互相看不到对方在线（脑裂）。
- **证据**：`2d6274b`（2026-12-03 将默认信令切换至 `https://43.139.148.5`）；2026-12-04 用户实机反馈已升至最新 `v0.0.47` 的 Windows 与 Android 同时在线却互相看不到对方在线，实测 `https://signal.syngnat.top:8443/healthz` 仍在运行 `v0.0.45` 而 `https://43.139.148.5/healthz` 运行 `v0.0.47`，且 Windows 上 `DeskPeer.exe` 已连 `43.139.148.5` 而旧安装目录的 `DeskPeerService` / `deskpeer-agent.exe`（读取旧 `agent.json`）仍在连 `https://signal.syngnat.top:8443`。
- **Seen**：1×（2026-12-04）
- **正确做法**：在 `cmd/deskpeer`（`account_sync.go` / `local_prefs.go` / `main.go` / `win_service_windows.go`）、`cmd/deskpeer-agent`（`server_url.go`）、`android/.../ApiClient.kt` 与 `ios/DeskPeerCore/.../ApiClient.swift` 中统一维护历史默认地址迁移清单与启动自动清零回迁；在 `internal/winlock/service_config.go` 与 `win_service_windows.go` 校验 `DeskPeerService` 的 `--agent` 与 `--config` 指向当前安装后再跳过用户态托管，在 `cmd/deskpeer-service/runner.go` 同时监听 `configPath` 与 `agentPath` 变更自动重启，并在全端补充单元测试。

### L-016 `identity.Save` 禁止持久化不完整/损坏密钥，桌面端单测必须隔离用户配置目录且加载与报错需具备自愈与可操作指引

- **规则**：`(*identity.Identity).Save` 必须在落盘前校验 Ed25519 与 X25519 公私钥完整且配对一致；`identity.LoadOrRecover` / Android `IdentityManager` / iOS `SecureStore` 在遇到空文件、畸形 JSON 或残缺/失配密钥时必须隔离备份并自动重建；`cmd/deskpeer` 必须通过 `TestMain` 将所有配置路径环境变量隔离到临时目录，且控制端对身份/签名错误必须给出国际化、可直接按提示操作的恢复指引。
- **原因**：原 `identity.Save` 对零值 `Identity{}` 不做校验直接原子覆盖写入磁盘；`cmd/deskpeer/main.go:identityPath()` 缺少环境变量覆盖且 `cmd/deskpeer` 无 `TestMain` 隔离，导致测试路径或未初始化的 `&identity.Identity{DeviceID: ...}` 调用 `clearLocalDeviceIdentity()` / `Save()` 时会把空密钥 JSON 写入真实用户目录 `identity.json`；叠加 `LoadOrCreate` 仅在 `os.ErrNotExist` 时重建，一旦写入空密钥便永久锁死并在发起远控时直接抛出未翻译的原始错误 `identity is incomplete`。
- **证据**：2026-12-04 用户反馈 Mac 控制 Windows 报错 `identity is incomplete`，实机取证 `~/Library/Application Support/DeskPeer/identity.json.bak`（mtime `2026-12-03 11:21:41`，138 字节）内容为全空字段的标准 `Identity{}` JSON（`ed25519_private: ""` 等，且 `created_at` 为 `"0001-01-01T00:00:00Z"`）。
- **Seen**：1×（2026-12-04）
- **正确做法**：在 `internal/identity/identity.go` 增加 `Validate()`、`ErrIncomplete`、`ErrCorrupted` 与 `LoadOrRecover()`，并在 `Save()` 入口强制校验；在 `cmd/deskpeer` 增加 `DESKPEER_CONTROLLER_IDENTITY_PATH`、`TestMain` 全路径隔离与 `clearLocalDeviceIdentity()` 写入守卫；在 Desktop（`session_auth.go` / `i18n.go`）、Android（`SecureMessageCrypto.isValidIdentity` / `SessionErrorClassifier` / `strings.xml`）与 iOS（`SecureMessageCrypto.isValidIdentity` / `SecureStore` / `SignalErrorFormatter`）统一落地自愈与国际化可操作提示。

### L-017 macOS 控制端必须在 `interpretKeyEvents:` 之后才决定可打印按键的物理键透传，且组合结束后不得禁用同键文本去重

- **规则**：macOS 控制端收到无命令修饰键的可打印 `InputKeyDown` 时，必须先暂存为 `pendingTextKey` 延迟发送，等待随后的 `InputCompose` / `InputText`（或下一个按键）决定其归属：仅当未处于组合态且随后同步 `InputText` 为匹配的单个 ASCII 字符时才补发物理 `KeyDown` 并写入 `heldKeys`（并丢弃未持有按键的孤立 `KeyUp`）；非延迟平台在组合结束后的短窗口内也必须继续对在 `lastComposeEnded` 之后按下且与当前物理键匹配的单一 ASCII `InputText` 执行去重。
- **原因**：`mygo@v0.10.0/internal/darwin/surface.go:1384-1404` 在 `hasMarkedText()` 为空时（如每个拼音音节的首字母 `n`、`h`，以及搜狗/微信/豆包/百度等第三方输入法使用独立悬浮候选窗不写 `markedText` 的全过程），会在调用 AppKit `interpretKeyEvents:` 之前就向应用派发 `KeyPressed`；叠加 `cmd/deskpeer/session_controller.go:1866-1872` 在 `lastComposeEnded` 后 250ms 内无条件关闭 `InputText` 去重，导致控制端把拼音首字母（如输入 `你好` 末尾多出 `h`）、选词空格/数字键、中文标点对应的英文物理键以及组合后紧接的英文按键重复发送到被控端。
- **证据**：2026-12-04 用户真机复现 Mac 控制 Windows 使用第三方中文拼音输入法输入 `你好` 总是重复/多出拼音字母（末尾多出 `h`）；核查 `mygo@v0.10.0/internal/darwin/surface.go:1384-1404`（`if !withheld { s.send(key) }` 先于 `interpretKeys(self, ev)`）与 `cmd/deskpeer/session_controller.go:1866-1872`（`!recentCompose` 一刀切跳过物理键去重）证实两条成因链路。
- **Seen**：1×（2026-12-04）
- **正确做法**：将输入法与延迟物理按键状态机收敛在 `cmd/deskpeer/session_ime.go`（遵守 `L-005` 仅在 `session_controller.go` 接线），以 `shouldDeferTextKeys()` 隔离 `darwin` 延迟判定与 `handles` 逻辑，在 `cmd/deskpeer/session_ime_test.go` 覆盖行内拼音、连续音节、无 `InputCompose` 第三方悬浮窗输入法、中文标点、英文/空格/Shift 符号/连按以及非延迟端组合后按键去重回归。

### L-018 Pion 接收端禁止协商 RTX（会绕过 `nack.GeneratorInterceptor` 引发 7–10× NACK 重传风暴），且 `libsvtav1` 全采集链路禁止叠加 `-fps_mode cfr -r <fps>`

- **规则**：Go 桌面端 Pion `AddVideoReceiver` 的 Offer 必须使用不含 `video/rtx` 的 `VideoReceiverCodecParameters`（同时保留 `newVideoMediaEngine` 中的 `MimeTypeRTX` 以兼容 Android/iOS libwebrtc），并同步将 `SetSRTPReplayProtectionWindow(4096)` 与 `nack.GeneratorInterval(15ms)`、`GeneratorSize(4096)`、`GeneratorSkipLastN(2)`、`GeneratorMaxNacksPerPacket(16)` 及按实测 RTT 动态伸缩的 `videoReorderTimeoutForRTT` 配套配置；同时，`cmd/deskpeer-agent` 对 `libsvtav1` 的全采集路径（DXGI/SCK/Wayland 管道与 `gdigrab`/`avfoundation`/`x11grab` 采集设备）必须统一使用 `-fps_mode passthrough` 并在 `-svtav1-params` 中显式指定 `fps-num=<fps>:fps-denom=1`（原始/Y4M 管道同时省略 `-use_wallclock_as_timestamps 1`），禁止使用 `-fps_mode cfr -r <fps>`。
- **原因**：在 `pion/webrtc/v4@v4.2.29/rtpreceiver.go:704-777` 中，RTX 重传包由独立的 `maybeStartRepairStreamReader` 解包后直接写入 `repairStreamChannel`，完全绕过主轨 `rtpInterceptor` 链上的 `nack.GeneratorInterceptor.receiveLog` 与 RTCP 丢包统计；叠加原 `GeneratorInterval(10ms)`、`GeneratorSize(4096)` 与未设 `GeneratorMaxNacksPerPacket`（默认 0=无限），只要 P2P 链路出现 1–2% 常规丢包，每个丢失包都会在 4096 包窗口内被每 10ms 重复 NACK 数百次，引发 7×–10× UDP 带宽放大风暴、打满 50 槽 `repairStreamChannel` 并拖垮无线/P2P 链路直至 1fps/冻帧；若仅移除 RTX 而不扩大 SRTP 重放保护窗口，RFC 3711 默认 64 包窗口又会在 1440p60（200–400 包关键帧突发）下静默丢弃主 SSRC 重传包；若 NACK 重试预算过短（如 `20ms × 6 = 120ms`）或 P2P 重排超时写死 `100ms`，在 80–110ms 跨区 RTT 下重传包仍会超窗触发关键帧断流/PLI 重启。此外，Windows 精简 FFmpeg 的唯一 AV1 编码器 `libsvtav1` 在原始管道或 `DeskPeerService`（`LocalSystem`）使用的 `gdigrab` 上叠加 `-fps_mode cfr -r 60` 时，一旦采集或 CPU 编码慢于 16.67ms 就会按墙钟跳变指数级复制旧帧，导致真实输入采集帧率从 44→34→19→14→7fps 螺旋塌陷并将单帧突发体积放大 3.5×（299KB vs 84KB）。
- **证据**：2026-12-04 用户反馈 Mac 控 Windows（双端 `v0.0.49`、P2P 1440p、AV1）FPS 从 60 逐步跌至 1fps 并最终冻帧；实测真实 Pion P2P + 1440p60 AV1 + 2% 丢包在修复前产生 `96,704` UDP 包（约 7–8× 放大、`nack=1158`、解码跌至 10fps 并出现 gap），修复后降至 `18,836` UDP 包（1.04×、`nack=218`、全程 50–60fps 且 `gaps=0`）；单测 `TestPeerNACKDoesNotAmplifyUnderLoss` 旧代码 `3.42x` FAIL、新代码 `1.02x` PASS；`TestPeerNACKRecoversUnderWANLatencyAndSeqWraparound` 验证 60ms WAN 丢包+序号回绕与 110ms Relay 10% 二次丢包均 100% 恢复（此前 110ms/10% 漏收 4/1500 包且 80ms P2P 有 22–28% 重传包超过写死的 100ms 重排超时）；`libsvtav1` 15fps 慢墙钟输入实测 `gdigrab` 旧 `-fps_mode cfr -r 60` 复制至 63 帧（4.2×），改为 `-fps_mode passthrough` + `fps-num=<fps>:fps-denom=1` 后在慢墙钟输入（14/15 帧）及真实 macOS `avfoundation`（53 帧、零错误）均无重复帧且不再触发 `240 fps` 限制。
- **Seen**：1×（2026-12-04）
- **正确做法**：在 `internal/session/codec.go` 与 `internal/session/peer.go` 分离 `VideoReceiverCodecParameters`（无 RTX）与 `newVideoMediaEngine`（保留 RTX 给移动端），配套 `SetSRTPReplayProtectionWindow(4096)`、有界 NACK 生成器（`15ms` / `maxNacks=16`）与 `cmd/deskpeer/session_video_rtp.go` 的 `videoReorderTimeoutForRTT`，并用 `internal/session/peer_nack_test.go` 守卫低放大率、250 包关键帧突发恢复、WAN/Relay 延迟丢包+回绕与移动端 RTX 协商；在 `cmd/deskpeer-agent/video_policy.go` 与 `video_raw_args.go` 统一 `videoCaptureFPSArgs`（`libsvtav1` 用 `-fps_mode passthrough` + `fps-num=<fps>:fps-denom=1`）并在 `video_raw_args_test.go` 用真实 FFmpeg 校验原始管道与墙钟采集均无 CFR 复制。

### L-019 移动端切换后台必须在 `willResignActive`/`onStop` 同步暂停 GPU 渲染并在后台期间暂缓拆除 WebRTC 会话，切回前台自动续连

- **规则**：iOS 在收到 `willResignActive` / `didEnterBackground` 时必须在当前主线程 RunLoop 同步停用远端视频渲染、摘除帧代理（以锁护卫帧递交边界）并暂停 `MTKView`，同时声明后台保活窗口（`UIBackgroundTaskIdentifier` + 静音混音 `AVAudioSession`）；Android 需在 `SessionForegroundService` 持有有界 `PARTIAL_WAKE_LOCK`（10 分钟超时、`setReferenceCounted(false)`）并在 `onStop` 同步停用渲染。双端在处于后台且会话曾建连（`everConnected`）期间收到 `.disconnected`/`.failed`/`.closed` 时不得立即结束会话或停止前台服务，而应登记为 `droppedWhileBackgrounded` 延迟到回到前台后由策略状态机（`SessionBackgroundPolicy`）按是否仍连通决定原位恢复渲染或自动无感重连（可信设备 / 访客无人值守 PIN 自动重连，需人工同意的一次性访客仅在明确降落前台后提示）。
- **原因**：iOS 切后台（如切到微信）后 UIKit 随时挂起进程：如果通过 `DispatchQueue.main.async` 异步暂停 Metal/WebRTC 渲染，OS 会在异步块执行前回收 GPU 命令队列权限，后台 libwebrtc 解码线程继续调用 `MTKView` Metal 绘制导致 `gpus_ReturnNotPermittedKillClient` 直接杀掉 App；同时系统冻结套接字触发 WebRTC `disconnected`/`failed`/`closed` 回调，若直接清理会话，`UIBackgroundTask`/前台服务提前销毁，切回时会话已退回设备列表。
- **证据**：2026-12-04 用户反馈 iOS 远控电脑切后台到微信后直接中断控制并闪退（Android 存在同类 Doze/断开计时器撕毁风险）；已在 `ios/DeskPeerCore` `SessionBackgroundPolicy.swift`、`DeskPeerApp` `SessionBackgroundCoordinator.swift` / `WebRTCSessionEngine.swift` / `AppViewModel.swift` 及 `android/...` `SessionBackgroundPolicy.kt` / `SessionForegroundService.kt` / `SessionEngine.kt` / `AppViewModel.kt` 落地并经 `DeskPeerCoreVerify` 与 `testDebugUnitTest` 单测验证。
- **Seen**：1×（2026-12-04）
- **正确做法**：将后台保活与断线延后决策收敛至纯状态机 `SessionBackgroundPolicy`（iOS/Android 双端同名同语义互校）并在单元测试覆盖全部转换矩阵；渲染摘除严格同步于生命周期回调之前，避免后台 GPU 调用。

### L-020 macOS 采集分辨率与逻辑坐标必须物理像素/DIP 分离，且默认 Agent 身份文件与实例锁必须规范对齐、设备注册严禁在列表查询失败时兜底新建

- **规则**：macOS `capture.Monitor.Bounds` 必须保持为 CoreGraphics 逻辑 DIP 点位以服务鼠标坐标映射（`CGEventCreateMouseEvent`），而视频分辨率上限、显示器分辨率汇报与 ScreenCaptureKit/WebRTC 推流尺寸必须读取独立的 `PixelWidth`/`PixelHeight`（经 `Monitor.CaptureWidth()`/`CaptureHeight()` 获取 `CGDisplayModeGetPixelWidth/Height`）；独立运行与客户端托管的 `deskpeer-agent` 在默认身份路径下必须复用既有 `managed-agent-identity.json` 并共用单一规范锁文件 `deskpeer-agent.lock`，且 `ensureDevice` 在 `ListDevices` 失败时必须 fail-closed 返回错误并优先按 `publicKey` 复用已有 `target` 记录，禁止错误兜底新建重复设备；桌面端检查 Windows `DeskPeerService` 时对 SCM 查询失败或服务配置写入失败（如非管理员 `ACCESS_DENIED`）必须fail-safe 回退用户态托管 Agent。
- **原因**：(1) `screenshot.GetDisplayBounds` 在 macOS Retina 下返回 1× 逻辑点位（14" MBP 为 `1512×982`），`sendMonitors` 与 `applyVideoSettings` 直接引用 `Monitor.Bounds` 导致原生分辨率低于 1080p 且手选 `1080p` 也被 `NormalizeVideoSettings` 夹死在 `1512×982`；(2) `managed_agent.go` 用 `managed-agent-identity.json` 而独立 `deskpeer-agent` 用 `agent-identity.json`，`instance_lock` 按身份文件名派生 `.lock` 导致同一台 Mac 并发两个 Agent，叠加 `ensureDevice` 忽略 `ListDevices` 错误兜底 `CreateDevice`，同一台 Mac 在设备列表出现两条在线记录；(3) `windowsServiceMatchesCurrentInstall()` 在 SCM 查询失败时误返 `true`，且 `startManagedAgentWithReplaceMode` 忽略 `syncWindowsServiceConfig` 错误直接退让，导致非管理员桌面端已在线但 Windows 被控服务离线 19 小时却永远不拉起用户态 Agent。
- **证据**：2026-12-04 用户反馈 + 广州信令库与日志核验：`dracula_zz@qq.com` 账号下 `DESKTOP-HME4T6D (controller)` 当日 14:25 在线而 `DESKTOP-HME4T6D` (`target`) 离线约 19 小时零上线记录；`z1078354986@gmail.com` 库中存在两条同机同平台 `zzrdeMacBook-Pro.local` (`8749·C571` 与 `FAE0·0D09`) 且另一 darwin 设备 `2307708b...` 每 4 秒触发 `device connection replaced`；Retina MBP `1512×982` 下手选 `1080p` 仍输出 `1512×982`；`jimboo7339@foxmail.com` 等用户出现 `[NAT: local=symmetric-random, remote=cone; srflx: local=2,remote=2]`（`natprobe` 跨海分流误判及多轮扫描时间漂移超 15s / 生日包总量与多网卡挑选问题）。
- **Seen**：1×（2026-12-04）
- **正确做法**：分治落地并各自配套单测：`internal/capture` 物理/逻辑双尺寸、`cmd/deskpeer-agent/instance_lock.go` 规范锁与 `ensureDevice` 公钥复用/fail-closed、`cmd/deskpeer/managed_agent_service_policy.go` 服务回退判定，以及 `internal/natprobe` 同主机备选端口复核与 `internal/session` 墙钟波次/多网卡 candidate-port 协同打洞。

### L-021 Windows 托盘 `OnRightClick` 禁止手动再调 `PopUpMenu()`，`destroyTray` 必须在 `Destroy()` 前先清空 `SetMenu(nil)`

- **规则**：使用 MyGo 托盘菜单时，`cmd/deskpeer/close_behavior.go` 的 `configureTray` 必须按平台分流：Windows 仅在 `OnRightClick` 中调用 `tray.SetMenu(a.trayMenu())`（不得调用 `tray.PopUpMenu()` 或 `defer tray.SetMenu(nil)`），macOS 仍由 `OnRightClick` 调 `PopUpMenu()` 并 `defer SetMenu(nil)`，Linux 直接 `SetMenu`；同时 `destroyTray()` 必须在调用 `a.tray.Destroy()` 之前先执行 `a.tray.SetMenu(nil)`。
- **原因**：`mygo@v0.10.0/internal/windows/tray.go:405-411` 处理 `WM_RBUTTONUP` 时会先回调 `t.h.RightClicked()`，紧接着只要 `t.menu != nil` 就会自动再调用 `t.PopUpMenu(t.menu)`。此前 Windows 与 macOS 共用回调，在 `OnRightClick` 中手动调用 `tray.PopUpMenu()`；当用户在首个弹窗中点击“退出 DeskPeer”时，`quitFromTray()` → `destroyTray()` 先把 `mygo.Tray.native` 置 `nil`，导致后续 `defer tray.SetMenu(nil)` 被 `Tray.do` 空跳过、底层 Windows `t.menu` 仍为非空，回到 `tray.go:409` 后立即再弹出一轮模态菜单，必须点两次“退出 DeskPeer”才能结束事件循环。
- **证据**：2026-12-04 用户 Windows 实机录屏复现最小化到托盘后右键点“退出 DeskPeer”需点击两次才退出；核查 `github.com/egoist/mygo@v0.10.0/internal/windows/tray.go:405-411` 与 `modules.go:965-971,1020-1025` 证实该二次弹窗链路。
- **Seen**：1×（2026-12-04）
- **正确做法**：通过 `trayController` 接口与 `configureTray(tray, runtime.GOOS)` 隔离 Windows / Darwin / Linux 托盘菜单生命周期，在 `destroyTray()` 中先 `SetMenu(nil)` 再 `Destroy()`，并在 `cmd/deskpeer/close_behavior_test.go` 用模拟 MyGo `Destroy()` 与 `wmRButtonUp` 行为的 `fakeTray` 覆盖回归测试。

### L-022 Windows 共享服务目录禁止被覆盖为仅 `SY+BA` DACL，`deskpeer-agent` 必须先认证再抢锁且支持跨权限 `shareOnly` 协作让锁

- **规则**：`C:\ProgramData\DeskPeer` 共享配置目录及 `service-agent.json`/`service-session.json` 必须通过 `buildSharedServiceSDDL` 同时授予 `SY`、`BA` 与登录用户 SID 完全控制权限（`service.go` 日志与 `unlock-cred.bin` 仅保护文件自身），`DeskPeerService` 启动与活动控制台会话切换时需自动自愈该 DACL；`deskpeer-agent` 账号模式必须先完成 HTTP/Refresh 鉴权再调用 `acquireInstanceLockWithLogger`，禁止在未认证或 401 时强杀运行中的托管实例；`shareOnly` Agent 必须监听 `.yield` 协作让锁标记以便非提权用户态账户 Agent 接管，桌面端 `managedAgentState` 在已登录切回时若当前托管子进程处于 `shareOnly=true` 必须停止替换。
- **原因**：`newServiceLogger()` 与 `SaveCredential()` 对目录调用 `applyServiceDACL(dir)`/`applyLockedFileDACL(dir)` 把目录 DACL 覆盖为 `SY+BA`（而 SCM `run` 参数未传递 `--owner-sid`），导致 UAC 下非提权桌面端写 `service-session.json` 持续 `ACCESS_DENIED`；叠加旧版 `LocalSystem` 服务以 `DESKPEER_REPLACE_LOCK_MODE=force` 启动并在认证前即抢占并 `TerminateProcess` 健康用户态 `deskpeer-agent`，约每 9 秒打断会话（`peer disconnected`）并高频刷新访客码；此外若桌面端在 `finishAuth` / `restoreSession` 早于 `a.user` 赋值写入后台兜底先拉起了 `shareOnly` 子进程，后续 `a.managed.cmd != nil` 会直接早退而锁死在匿名模式或被 `LocalSystem` 持有锁拒绝退避，造成账号设备“离线（`target device is offline`）”。
- **证据**：2026-12-04 `v0.0.51` 发布后 Windows 用户实机反馈 `dracula_zz@qq.com`（`DESKTOP-HME4T6D`）临时远控码每 ~10 秒刷新一次、连入画面 `<2s` 报 `peer disconnected`，且多用户移动端看到 Windows 在线却报错“目标设备当前未连接到信令服务器”。
- **Seen**：1×（2026-12-04）
- **正确做法**：通过 `cmd/deskpeer-service/dacl_policy.go`、`dacl_windows.go` 与 `sessionRunner` 活动会话自愈修补 DACL，在 `packaging/windows/installer.nsh` 升级后拉起服务完成零干预自愈；在 `cmd/deskpeer-agent/main.go` 将 `acquireInstanceLockWithLogger` 移至认证成功之后，在 `instance_lock_yield.go`/`share.go` 实现 `.yield` 协作让锁；在 `cmd/deskpeer/managed_agent.go` 记录 `shareOnly` 并在 `syncWindowsServiceSession` UI 队列安全检查后强制替换模式。

### L-023 `natprobe` 禁止用同 IP 相同端口覆盖多出口结果且 STUN 回退需优先国内节点，双栈默认优先全局 IPv6 直连并主动穿通 SPI

- **规则**：`internal/natprobe` 在 `ip1 != ip2` 时，必须先查询独立 IP 的国内备用 STUN 节点（`stun.chat.bilibili.com:3478`）区分跨海分流与多公网 IP CGNAT，仅当同主机备选端口（`port+1`）确实返回 `portAlt != port1` 时才用于判定 Port-Dependent 对称 NAT，严禁因 `portAlt == port1` 而把多出口对称 NAT / ADM NAT 误判为 `cone`；Go / Android / iOS 三端对全局单播 IPv6 UDP 候选（`2000::/3`，排除 `fc00::/7` 代理 Fake-IPv6、`fe80::`、Teredo `2001:0::/32` 与 6to4 `2002::/16`）自动提升 ICE 优先级高于 IPv4，Pion 侧通过 `SrflxAcceptanceMinWait(250ms)` 与 `ObserveRemoteIPv6` 主动发包穿通有状态 IPv6 SPI 防火墙。
- **原因**：`23.132.252.108:3478`（越南 STUN）与中国直连超时后，`1200ms` 二次 STUN 预算耗尽或跨海代理分流回落到 `stun.cloudflare.com:3478`；而 `natprobe` 将同主机 `43.139.148.5:3479` 返回的同端口结果无条件覆盖为 `TypeCone`，把依赖目的 IP 哈希的多出口对称 NAT / ADM NAT 误标为 `cone` 并关闭端口扫描/丢弃非同端口生日包；同时双栈设备上 IPv4 与全局单播 IPv6 并存时默认未给予 IPv6 绝对优先级与家用路由 SPI 洞口主动打洞。
- **证据**：2026-12-04 实测 `23.132.252.108:3478` 超时、`stun.cloudflare.com:3478` 超时而 `stun.chat.bilibili.com:3478` 稳定 `~58ms` 响应；线上出现 `[NAT: local=symmetric-random, remote=cone; srflx: local=2, remote=2]` 误判；新增 `TestProbeSplitTunnelRecoversViaSameHostAltPort/adm_same_host_alt_same_port_stays_multi_ip_symmetric` 与 `TestPeerIPv6DirectPrioritizedAndPunchesSPIFirewall` 验证误判修复及双栈/SPI 下 IPv6 优先建连。
- **Seen**：1×（2026-12-04）
- **正确做法**：缩减 `secondarySTUNBudget` 至 `380ms` 并将 `stun.chat.bilibili.com:3478` 置为三端首选回退，全端移动端 P2P 宽限期对齐 Go 的 `18s`；在 Go（`internal/session/ipv6_priority.go`）、Android（`IceIpv6Policy.kt`）与 iOS（`IceIpv6Policy.swift`）统一落地全局 IPv6 校验、优先级塑形与队列前置排序。

### L-024 `LocalSystem` 进程绝不能无过滤加载用户可写环境变量，且 `sessionRunner` 与锁探测必须避免误杀在线实例与烧毁单次 Refresh Token

- **规则**：运行于 `NT AUTHORITY\SYSTEM` 的 `deskpeer-agent` 必须通过严格白名单（`agentcfg.ApplySystemSafe`）过滤来自用户可写目录的 `service-agent.json`，且 `ffmpeg.exe` 只能相对于 `os.Executable()` 解析；`C:\ProgramData\DeskPeer` 的用户 ACE 禁止包含 `FILE_DELETE_CHILD`，显式配置 `OwnerSID` 时禁止将其他控制台用户并入 `service-session.json` 权限；`sessionRunner` 在子进程存活期间收到 `service-session.json` 刷新不得杀进程；跨权限 `.yield` 必须先于 `OpenProcess` 校验写入；账户态 Agent 必须在调用 `ensureAuth`/`Refresh` 之前先无损探测实例锁是否允许接管。
- **原因**：给普通用户授予 `C:\ProgramData\DeskPeer` 与 `service-agent.json` `FA` 权限后，无过滤导入 `DESKPEER_FFMPEG_PATH` 会直接构成 `Standard User -> LocalSystem` 本地提权且 `FILE_DELETE_CHILD` 可删 `service.log`/`unlock-cred.bin`；`sessionRunner` 对存活子进程监听 `service-session.json` 变化会在每 ~15 分钟令牌刷新时直接 `TerminateProcess` 正在远控的 Agent；非提权用户对 `LocalSystem` 调用 `OpenProcess` 必返 `ERROR_ACCESS_DENIED` 令 `.yield` 永不可达；先刷令牌再抢锁会烧毁存活服务 Agent 的单次旋转 Refresh Token。
- **证据**：2026-12-04 对 `v0.0.52`（`1a9261f..a5873dc`）全量对抗性 CR 核实上述 8 项阻断级缺陷（commit `b438433`，覆盖 `internal/agentcfg/sanitize_test.go`、`cmd/deskpeer-service/runner_test.go`、`cmd/deskpeer-agent/instance_lock_test.go`、`cmd/deskpeer/managed_agent_test.go`）。
- **Seen**：1×（2026-12-04）
- **正确做法**：坚持最小权限目录/文件分离与 `LocalSystem` 环境变量白名单，运行期令牌刷新仅同步指纹而不强杀健康子进程，跨权限让锁与锁可接管性探测与 OS 强杀解耦。

### L-025 Offer/Answer 内嵌 SDP 候选与断点续传校验必须与 Trickle/完整下载同权防护，显式切编码与 iOS 120FPS 需同步重置渲染与流状态

- **规则**：ICE 候选过滤、RFC 8445 优先级重塑（确保 IPv4 `host` 上限 `112` 高于标准 `prflx=110`）与打洞观测必须同时覆盖 Offer/Answer 内嵌 `a=candidate:` 行与 Trickle 候选，防止 Pion/libwebrtc 因按地址去重而永久锁定原始高优先 IPv4 候选；三端断点续传更新器必须坚持 SHA-256 强制 fail-closed（元数据落 `Application Support`）、将停滞超时（`ErrDownloadStalled`）与用户主动取消（`ctx.Err() != nil`）解耦、在重定向链强制 HTTPS 校验并只对强 ETag 发送 `If-Range`；显式切换编码器必须同步清零 `videoFrameSent`/`videoFrameAt`/PLI 计数，iOS 开放 `90/120 FPS` 必须声明 `CADisableMinimumFrameDurationOnPhone` 并提升 `MTKView.preferredFramesPerSecond`。
- **原因**：`LocalDescription()` 与 `SetRemoteDescription()` 携带的原始 `a=candidate:` 会绕过 trickle 优先级塑形并在 `candidateBase.Equal` 去重下永久锁死；`ipv4HostTypePrefCap=108 < 110` 与 `PrflxAcceptanceMinWait=250ms` 会导致 IPv4 `prflx` 反而压过 LAN IPv4 `host` 与 IPv6 SPI 打洞；`stallReader` 包装 `context.Canceled` 会让上层误判为用户取消并清空 90% `.part` 缓存；iOS 缺 `CADisableMinimumFrameDurationOnPhone` 与 `MTKView` 帧率设置会让 90/120 FPS 静默锁死 60Hz。
- **证据**：2026-12-04 对 `v0.0.52` 全量 CR 核实并修复于 commits `fe3d165`（NAT/IPv6/SDP）、`424b57d`（全端断点续传加固）与 `d65e73c`（SCK/PLI/ProMotion/90-120FPS）。
- **Seen**：1×（2026-12-04）
- **正确做法**：在 Go/Android/iOS 三端提供统一 `SanitizeAndPrioritizeSDP` / `prioritizeAndFilterSdp` 并在发包与收包双侧调用；所有更新下载器统一强校验、强 ETag 与取消隔离；视频编码器切换统一调用 `resetVideoCodecStreamState()`。

### L-026 多线 Multi-WAN / 随机对称 NAT 必须保障多出口 `srflx` 发现、按 IP 公平预留打洞槽位且移动端参与生日端口碰撞

- **规则**：信令侧 `DESKPEER_STUN_URLS` 必须包含多个低延迟国内独立 STUN 端点（如自建 `:3478`/`:3479` 与 `stun.chat.bilibili.com:3478`），确保多线 ECMP/Multi-WAN 宿主机（如同一办公网同时从两个 `/16` 公网 IP 出口）通过 ICE 发现并广播全部公网出口 IP；Go `hardNATPuncher` 必须按本地公网 IP 去重本地 `srflx` 套接字、按对端公网 IP 限额分配 `ObserveRemoteSrflx` 与生日打洞槽位避免第一个 WAN IP 的多端口候选饿死第二 WAN IP；Android / iOS `PeerNatPunchPlanner` 不可只支持 `symmetric-sequential`，必须对 `symmetric-random`（与 `1.5s` 延后的 `unknown`）在最多 2 个对端公网 IP 上分波注入去重随机 `srflx` 候选并收紧弱连通期 `iceCheckMinInterval`/`iceCheckIntervalWeakConnectivity`，才能与被控端生日套接字形成双向生日碰撞。
- **原因**：线上排查 `jimboo7339@foxmail.com`（办公网双 WAN 出口 `222.133.26.227` 与 `222.174.58.11`，且 `default_turn=0`）时发现三处叠加盲区：（1）生产 `DESKPEER_STUN_URLS` 仅含单个国内 STUN 与 `446ms` 越南节点，导致 Multi-WAN 宿主机只广播一个公网 IP，发往对端的 UDP 落到另一条 WAN 时被对端受限锥型 NAT 100% 丢弃；（2）Go 侧 `maxPunchTargets=4` 与 `birthdayTargetsLaunched=2` 未按对端 IP 隔离，单 IP 多端口候选可直接饿死第二 WAN IP；（3）Android/iOS `PeerNatPunchPlanner` 遇到 `symmetric-random`（或旧端 `unknown`）直接返回空列表，导致即使 Windows 侧开启 384/512 个生日套接字，手机端也只打 1 个端口（碰撞概率 `< 0.6%`）。
- **证据**：2026-12-04 广州信令服 `access.log` 与 `audit_events` 实证 `jimboo7339@foxmail.com` 设备 `YW020100010100` 在同一分钟内交替以 `222.133.26.227` 和 `222.174.58.11` 访问 `43.139.148.5`，手机端 `0.0.52` 多次 P2P 在 `18s` ICE 超时断开；新增 Go `TestRecordLocalSrflxWithIPDeduplicatesSingleWANAndPreservesDualWAN`、`TestObserveRemoteSrflxReservesSlotsAcrossDistinctWANIPs`、`TestReserveBirthdaySocketCountForIPNeverStarvesSecondWANIP`，Android `planPeerPunchWavesGeneratesRandomBirthdaySprayForSymmetricRandomAndMultiIp` 与 iOS `testPeerNatPunchPlannerRandomAndMultiIpWaves`。
- **Seen**：1×（2026-12-04）
- **正确做法**：多线/对称 NAT 排查同时核对服务端 STUN 多样性、Go 按 IP 去重与公平配额、移动端随机端口喷射与弱连通 ICE 节奏四环缺一不可。

### L-027 前端改版禁止在旧视图堆叠缝合或页面裸写样式/SVG/动效，必须遵守 `ui-spec` 真源、四层隔离与 AST 门禁

- **规则**：桌面端与移动端同步维护 **12T**、**N4** 与 **极简**（`minimal`，2026-12-10 维护者批准新增的第三主题，桌面 + Android + iOS 三端同构）三套主题前端（`Classic` 预设已下线，历史存储或旧客户端上报的 `"classic"` 在各端与服务端均向后兼容归一化至 `"12t"`）；凡涉及主题配色、会话面板、组件交互或布局调整必须同时核对 **桌面 + Android + iOS 的 12T、N4 与极简** 全部端与主题（远控视频画布黑边/遮罩单独使用 `videoCanvasBg` 保持深黑，其余所有会话 HUD、浮球、工具栏、抽屉/弹窗与非视频会话页的 `stage*` 令牌必须跟随浅色/深色主题，禁止在移动端会话页硬编码深色 `Stage*` 常量、`DeskPeer12TDarkPalette` 或 `.preferredColorScheme(.dark)`），且严禁把多组操作按钮硬塞进 `.Clip()` 单行容器导致窄窗（`1060px`）主操作按钮被裁切；新版 N4 前端继续保持独立目录（`cmd/deskpeer/ui_n4/`、`android/.../ui/n4/`、`ios/.../UI/N4/`）与 12T 共用唯一业务与媒体内核；视觉与动效令牌只允许修改 `ui-spec/` 并由 `tools/gen-ui-spec` 生成，禁止手改 `*_gen.go` / `*Gen.kt` / `*Gen.swift`、禁止 `internal/ui/desktop/` 导入任何业务包、禁止在 `styles` / `icons` / `motion` 外裸写色值、SVG、阴影、渐变或动画参数、禁止 `ui_n4` 跨 feature 子包互引，且手写新 UI 文件严格 `≤ 400` 行、单函数 `≤ 150` 行。
- **原因**：旧版桌面 UI 长期将色值字面量、阴影渐变、内联 SVG、状态桥接与业务渲染混写在超大 `*_view.go` 文件中，导致前端改版容易退化成“半新半旧缝合怪”、三端令牌漂移，且容易出现高频 FPS/RTT 或心跳刷新触发整树重建、窗口隐藏至托盘仍持续后台轮询等问题；同时保留名义上的 `Classic` 预设既误导维护对象（当前维护对象为 `12T`、`N4` 与极简主题，而非 `Classic`），也增加了三端冗余分支；桌面端修完 12T/N4 浅色会话主题后，若未同步清理移动端 `DeskPeer12TLightPalette` / `paper12T` / `N4LightPalette` 中写死的深色 `stage*` 令牌以及 Android `SessionScreen.kt` 的深色 `Stage*` 顶层常量、iOS 会话页 `.preferredColorScheme(.dark)`，就会造成桌面浅色正常而手机端远控会话面板仍停留在深色琥珀金配色。
- **证据**：2026-12-03 N4 前端整理与重构基线（见 [`docs/plans/2026-12-03-ui-standards-and-refactor.md`](docs/plans/2026-12-03-ui-standards-and-refactor.md)、[`ui-spec/README.md`](ui-spec/README.md)、[`ui-spec/motion/README.md`](ui-spec/motion/README.md)）：旧桌面 5 个核心 UI 文件已由 [`internal/repoguard/ui_architecture_test.go`](internal/repoguard/ui_architecture_test.go) 固化 5 项自动化门禁；2026-12-07 用户实机截图反馈 12T 工作台主接入按钮被裁切、中部 TURN 胶囊与底栏重复、同账号设备多余无人值守 PIN、并明确下线 `Classic` 仅保留 `12T` 与 `N4`（配套 `cmd/deskpeer/workbench_layout_test.go` 在 `1060×700`/`1280×800` 中英文断言边界不溢出、Y 坐标不跳动及 12T/N4 双端一致性）；同日用户 Android 12T 浅色横屏远控实机截图反馈手机端会话浮球与工具面板未跟随浅色主题，排查确认 `95c22d1` 仅修了桌面端，Android/iOS 的 12T 与 N4 均遗漏了会话 `stage*` 浅色令牌与硬编码深色覆写（配套 `ThemePaletteTest.kt` 回归断言浅色 `stage*` 跟随主题且 `videoCanvasBg` 保持纯黑）。
- **Seen**：2×（2026-12-04 N4 前端架构规范与 AST 门禁收口；2026-12-07 12T 工作台按钮裁切、同账号 PIN 收敛与全端下线 Classic 仅留 12T/N4）
- **正确做法**：修改样式/动效令牌只编辑 `ui-spec/styles/n4-tokens.json` 与 `ui-spec/motion/motion-tokens.json`，运行 `go run ./tools/gen-ui-spec`（三端用 `-target all`）并用 `-check` 校验同步；桌面新页面仅消费 `internal/ui/desktop/{styles,icons,motion,kit}` 与 `cmd/deskpeer/uibridge` 只读快照/回调；高频指标仅局部更新叶子节点、窗口不可见时停纯视觉轮询并遵循 `ReduceMotion` 降级；提交前必跑 `go test -count=1 ./internal/repoguard`（已纳入 `tools/verify-local.sh` 与 `CI Gate`）。

### L-028 状态切换时布局必须稳定：共享元素不随模式重建，容器高度与兄弟位置要平滑跟随，禁止整块跳动

- **规则**：同一页面内的模式/子标签切换（登录 ↔ 注册 ↔ 扫码、分段控件、条件行显隐）不得让未变化的元素位移、闪烁或重建：
  1. 禁止用模式值作为**整块内容**的 `Key`/`ApplyPageTransition` 键；两种模式共享的输入框、按钮必须保持同一身份，只对“真正不同的内容种类”换键，且换键时只做原位淡入淡出（`motion.ApplyContentSwap`，先出后进、无 Y 位移），禁止新旧内容反向位移叠加；
  2. 条件显隐的行（确认密码、提示文案、错误 Banner）必须用显式 `Key` + `motion.ApplyCollapseTransition` 展开收起，不得插入在未加 `Key` 的兄弟之前导致兄弟身份错位；
  3. 高度会变的容器用 `motion.ApplyHeightFollow` 让高度弹簧跟随，其下方兄弟用 `motion.ApplyLayoutFollow` 平滑位移；MyGo 的 `ElementTransition` 是“布局后插值”（FLIP），父容器和兄弟不会自动跟随，必须各自声明；
  4. 内容高度随模式变化的卡片禁止垂直居中（`.Center()` / `Justify(Center)`），改为顶部锚定，只向下生长；
  5. 随模式改变文案的标题/副标题要预留最大行数高度并用 `motion.ApplyTextSwap` 交叉淡化；选中态不得改变字重/字号等影响宽度的属性（只改颜色与滑块）；
  6. 同一操作区上下堆叠的关联按钮（如 12T 工作台右下角「设备详情」与主连接 CTA）必须共享统一固定宽度与高度，确保左右边缘精确对齐且切换会话模式时宽度与位置不抖动；瞬态 Toast 浮层（12T `toastOverlay` 与 N4 `kit.ToastOverlay`）必须统一锚定在顶栏下方水平居中并启用 `.PassThrough()`，严禁定位在右下角遮挡或拦截主操作按钮。
- **原因**：MyGo 换 `Key` 即视为旧元素离场、新元素入场，旧元素 Exit 副本与新元素 Enter 在同一位置反向运动形成重影；外层 `.Center()` 使卡片高度每变化 `Δ` 顶边就瞬移 `Δ/2`，而 `HeroCard` 未声明高度过渡，导致外框硬切而内容在动画；同时 12T 工作台上下两行右侧按钮各自按内容宽渲染导致错位与切模式横跳，且旧版 12T `toastOverlay` 固定在 `Bottom(38).Right(20)` 且未设 `.PassThrough()`，切换 P2P/TURN 时直接盖住并吃掉「接入桌面」按钮点击。
- **证据**：2026-12-04 用户真机反馈“新版登录页切换创建账户时登录框整个跳来跳去、动效很别扭”。核查 `cmd/deskpeer/ui_n4/auth/page.go`：`motion.ApplyPageTransition(authBody, a.Mode, …)` 以 `Mode` 为键重建整个表单（邮箱/密码框也淡出再上浮）；外层 `ui.Column(c)…MinHeight(580).Center()` 垂直居中，注册比登录高约 88px → 卡片顶边瞬移约 44px，扫码约 +120px → 瞬移约 60px；三种模式副标题长度不同可在 1/2 行间切换；`internal/ui/desktop/kit/actions.go` `SegmentedGroove` 选中项字重 600→700 改变非全宽 Tab 宽度。守卫测试 `cmd/deskpeer/ui_n4/auth/page_test.go`（`TestAuthModeSwitchKeepsCardAndSharedFieldsStill` / `TestAuthModeSwitchKeepsAnchorsWithReduceMotion`）在旧代码上 FAIL：切到“Create account”第 0 帧分段控件 `y=170.5 → 127.2`（瞬移 43.3px）；修复后 PASS：登录 ↔ 注册 ↔ 扫码全程 45 帧锚点位移 `≤ 0.5px`，卡片下方引导条逐帧平滑跟随（`419.7 → 506.3`，无单帧跳变）。2026-12-07 用户实机截图反馈 12T 工作台右下角「设备详情」与「接入桌面」未对齐，且切换 P2P/TURN 弹出的 Toast 直接挡住「接入桌面」按钮（配套 `TestWorkbenchSessionModeSwitchKeepsBottomDockStable` 与 `TestTransportSwitchToastDoesNotOverlapConnectCTAIn12TAndN4` 在旧代码上直接复现错位与矩形相交重叠，修复后全量通过）。
- **Seen**：2×（2026-12-04 N4 登录页模式切换防跳动；2026-12-07 12T 工作台右下角双按钮等宽对齐与顶部居中 `.PassThrough()` Toast 防遮挡）
- **正确做法**：按上述 5 条修改 `auth/page.go` 并在 `internal/ui/desktop/motion/layout.go` 提供 `ApplyHeightFollow` / `ApplyLayoutFollow` / `ApplyContentSwap` / `ApplyTextSwap`；用 `ui.NewTester` + `Advance` 逐帧采样写回归测试，断言模式切换全过程中分段控件与邮箱框的 Y 坐标不变（守卫测试见 `cmd/deskpeer/ui_n4/auth/page_test.go`）。新增页面凡有模式切换，提交前同样补一条“切换前后锚点元素坐标不变”的 Tester 断言。

### L-029 N4 视觉质感：克制立体层级、整数像素、最小字号与悬停不缩放，声明的字体必须真实加载

- **规则**：
  1. 新拟态凸起/凹陷只留给页面主卡片等 1–2 个焦点元素；输入框、分段槽、次级按钮用平面浅填充 + 1px 细线，避免“卡片 → 凹槽 → 滑块 → 凹槽 → 凸按钮”四层以上嵌套浮雕；
  2. 描边、阴影偏移与模糊使用整数像素（1px 描边、禁止 `0.5` 级 blur），字号使用整数（最小 12px，标签 12/500、正文 13–14/400、标题 18–20/600），禁止 10px 粗体中文标签；
  3. 悬停反馈只改颜色/阴影（≤ 120ms），带文字或全宽元素禁止悬停缩放与亚像素位移；按压缩放仅用于小尺寸控件且不低于 0.97；弹簧默认 `bounce = 0`；
  4. 焦点态必须可辨识（2px 实色焦点环或品牌强调色），不得只用灰色渐变倒角表达；
  5. `ui-spec` 声明的字体族必须在对应端真实注册加载，否则令牌改为与实际回退字体一致；
  6. **布尔开关与激活态按钮必须一眼可辨**：桌面端禁止使用 MyGo 原生平面按钮 `ui.Toggle`（浅色下开关态几乎无视觉差异），统一使用带明确轨道/滑块位差与色差的开关组件（12T `compactToggleRow` / `compactToggleSwitch` 激活态使用 `p.Accent` + 柔光底色、关闭态用强描边轨道与清晰滑块；N4 `kit.ToggleRow` / `kit.ToggleSwitch` 关闭态轨道用 `SurfaceGroove`、暗色关闭滑块用 `ColorTextMuted`、开启态用 `SurfacePrimary`），且芯片/工具栏激活按钮（12T `filterChip` / `sessionToolButton` / `sessionCompactPillButton`、N4 `IconKeycap` / 会话顶栏弹出与诊断按钮）激活态必须使用高对比主色填充（`p.Accent` + `p.AccentText` 或 `styles.SurfacePrimary` + `ColorTextOnPrimary`），禁止仅靠极浅同色底或无边框区分开关态。
- **原因**：每个 Surface 同时叠加 145° 渐变填充、1.1–1.5px 渐变倒角描边与 2–3 层黑白对向阴影，一屏数十条明暗边显得脏且过时；小数描边/字号与悬停 `Scale 1.012` 在 Windows 100%/125% 缩放下触发抗锯齿与文字重采样发虚；画布与卡片亮度差过小、焦点环为灰色导致层级与焦点难辨；同时 12T 设置页「文字锐利 (4:4:4)」与 Agent CLI 列表使用原始 `ui.Toggle`、N4 `ToggleRow` 关闭态误用近白 `SurfaceKeycap` 且 `IconKeycap` 激活态用近白 `SurfaceThumb`，导致用户点击启用后完全看不出当前是否处于开启状态。
- **证据**：2026-12-04 用户反馈“新版前端 UI 质感很差”（核查 `ui-spec/styles/n4-tokens.json`、`motion/helpers.go`）；2026-12-07 用户实机截图反馈“有些按钮启用之后根本看不出来有没有启用”，直指 12T 设置「视频与通道 → 文字锐利 (4:4:4)」的 `tToggle`/`ui.Toggle` 平面按钮，并同步排查出 12T `settings_agent_cli_view.go` 的 `tToggle`、无边框 `sessionToolButton`、浅底 `filterChip` 以及 N4 `ToggleRow`/`IconKeycap`/会话顶栏激活态弱对比（配套 `TestSettingsSharpTextToggleUsesSwitchRowIn12TAndN4`）。
- **Seen**：2×（2026-12-04 N4 视觉质感基线；2026-12-07 12T 与 N4 开关及激活态按钮可辨识度修复）
- **正确做法**：质感调整属于跨端令牌变更，只改 `ui-spec/styles/n4-tokens.json` / `ui-spec/motion/motion-tokens.json` 后 `go run ./tools/gen-ui-spec -target all` 并 `-check`，三端同步截图对比验收；`motion.ApplyTactilePose` 去除悬停缩放、弹簧 bounce 归零；在未完成令牌整改前，新页面不得再新增嵌套浮雕层或小于 12px 的文字。

### L-030 实时视频必须按目标码率发包整形，PLI/丢包自适应必须在每次编码器重启后设冷静期，且码率“上限”不得被当作 CBR 目标

- **规则**：Agent RTP 发包必须按编码目标码率的固定倍数（`rtpPacingFactor = 2×`）整形，关键帧允许摊到约 4 个帧间隔（`rtpFrameSendWindowCap`：60fps ≤ 90ms、30fps ≤ ~133ms），禁止把整帧压进 `min(frameInterval/2, 10ms)` 突发；每次 FFmpeg 重启后以“本次编码首帧”起算 `rtcpEncoderSettleWindow = 3s`，期间丢包报告与 PLI 不得触发降码率或“PLI 风暴”重启；丢包自适应用乘性降（每步按丢包比例、最多减半）+ 乘性升（`×1.25+5`，冷却 15s/8 份干净报告）；用户“码率上限”只作上限，P2P 实际目标不超过分辨率×帧率质量天花板（约 0.3 bpp：1080p60 ≈ 37 Mbps，1440p60 ≈ 66 Mbps）；设置类重配置（码率滑块）在 Agent 端合并（静默 200ms、最长 700ms）后只重启一次编码器。
- **原因**：旧发包把 1080p 关键帧（150–300 KB）以 120–240 Mbps 瞬时速率打出，家宽上行/运营商整形/TURN 中继出口队列溢出，关键帧丢包 → 控制端缺口后等待下一关键帧（最长 2s 冻帧）并每 1.2s 发 PLI → Agent 在编码器启动 2.3–2.9s 内就判定“PLI 风暴”，重启编码器（又一个关键帧突发）并把码率减半；接收报告滞后 ~1s 且描述的是上一个进程，叠加固定 `-35/-20` 点步长（相对用户 100 Mbps 上限），12s 内把码率压到 2% 下限，而回升需要 60s/12 份报告/+20 点，导致“帧率非常不稳定、TURN 不到 20 帧、1080P 很模糊”。用户把上限拉到 100 Mbps 时旧逻辑直接按 100 Mbps CBR 编码，必然打满上行。
- **证据**：2026-12-05 用户反馈帧率不稳、TURN < 20fps、1080P 模糊；本机 `~/Library/Application Support/DeskPeer/managed-agent.log`（macOS M4 被控、AV1/libsvtav1、`ui-prefs.json` `bitrate_cap_mbps: 100`）显示 2026-12-04 21:16–21:21 每个 P2P 会话在 `video encoder started` 后 2.3–2.9s 出现 `sustained PLI storm ... restarting video encoder` 与 `halving high video bitrate scale prev_scale=100 next_scale=50`，随后 `fraction_lost=193 loss_percent=75 scale=15`、`fraction_lost=127 loss_percent=49 scale=2`；TURN 会话 2026-12-05 01:23 `fraction_lost=229 loss_percent=89`，且 01:23:43–47 四秒内因滑块连续 5 次 `video encoder started`。守卫测试在 base `3604c49` 上 FAIL、修复后 PASS：`TestRTPPacingDeliversKeyframesThroughBottleneck`（旧：20M/50ms 上行关键帧丢 261/627=41.6%，8M/60ms 中继丢 243/417=58.3%；新：0）、`TestStartupPLIsDoNotTriggerStormRestart`、`TestBitrateRecoversWithinThreeCooldowns`（旧停在 15）、`TestNextVideoBitrateScale`（旧 `15,49%→2`，新 `→7`）、`TestSettleVideoReconfigureCoalescesBursts`。
- **Seen**：1×（2026-12-05）
- **正确做法**：发包整形集中在 `cmd/deskpeer-agent/video_pacing.go`（`writePacedRTP` / `rtpFrameSendOffsets`），自适应与冷静期在 `video_rtcp.go`（`encoderSettled` / `nextVideoBitrateScale`），码率天花板在 `video_policy.go`（`videoQualityCeilingBps`），重配置合并在 `video_control.go`（`settleVideoReconfigure`）；改动发包或自适应参数时先用 `video_pacing_test.go` 的瓶颈模型（drop-tail 链路）回归关键帧丢包，再看真机 `managed-agent.log` 中 `video encoder started` 的重启频率。

### L-031 喂给按标称帧率做码控的编码器（SVT-AV1 / 硬件 AV1）的帧数必须等于标称帧率，且有效帧率不得超过被采集显示器刷新率

- **规则**：DXGI / ScreenCaptureKit 原生采集只在画面变化时出帧；对 `libsvtav1`、`av1_nvenc`、`av1_qsv`、`av1_mf` 等按 `fps-num` / `-framerate` 分配每帧比特的编码器，原始管道 pump 必须每个帧间隔重复上一帧（`rawPipeKeepaliveInterval(encoder, fps)`，libvpx 仍用墙钟时间戳 + 500ms 保活）；`effectiveVideoFPS` 必须夹到被采集显示器的刷新率（`refreshHz ≥ 30` 时），macOS 内建 ProMotion 屏 `CGDisplayModeGetRefreshRate` 返回 0 时用 `CVDisplayLink` 名义周期兜底，避免误夹到 60。
- **原因**：SVT-AV1 CBR 每帧预算 = 目标码率 / 标称帧率，与真实到帧间隔无关；变化驱动只喂 15 帧/秒时，1080p60 12 Mbps 实际只花约 1/4 码率，画面明显发糊、FPS 计数在 10–60 间跳动。60Hz 显示器上选 90/120 fps 时采集仍只有 ≤60 帧，但编码器按 120 fps 每帧只给一半比特、关键帧间隔/打包时间戳也按 120 计算，因此“设置了 90/120 没反应”且更糊。与 L-018（CFR 复制导致帧数过多）同属“编码器实际输入帧率必须与标称帧率一致”。
- **证据**：2026-12-05 用户反馈“90/120 帧设置了没反应”“原生 1080P/手动 1080P 都很模糊”；本机日志 `video settings fps=120 ... refresh_hz=60` 后 `video encoder started ... fps=120`（Mac mini M4 + 1920×1080@60 外接屏）。真实打包 FFmpeg（SVT-AV1 v4.3.0、Agent 同参数 CBR 12 Mbps）实验：同样 60 张 1080p 桌面帧代表 4 秒，变化驱动喂帧仅 0.98 Mbps、PSNR 47.70 dB；按 60fps 重复喂帧 3.37 Mbps、PSNR 54.19 dB（+6.5 dB）。真实 SCK + 新 pump 端到端 60.1 fps。`TestEffectiveVideoFPSClampsToMonitorRefresh` 在 base 上 FAIL（`req=120, refresh=60` 得 120），修复后 PASS；`TestDarwinSCKKeepaliveInterval` / `TestDXGIKeepaliveIntervalFeedsNominalRate` / `TestRawPipeKeepaliveMatchesNominalRateEncoders` 守卫保活策略。
- **Seen**：1×（2026-12-05；同族 L-018 见于 2026-12-04）
- **正确做法**：新增采集后端或编码器时先判断其码控是否依赖标称帧率（`encoderRateControlUsesWallclock`），依赖则在 pump 层按帧间隔补帧（禁止用 FFmpeg `-fps_mode cfr -r` 复制，见 L-018）；任何帧率上限逻辑统一走 `effectiveVideoFPS(..., refreshHz)` 并在 `video encoder started` 日志中带 `refresh_hz` / `bitrate`。

### L-032 视频设置去重必须包含采集源身份，切换显示器不得依赖设置值变化来触发编码器重启

- **规则**：`applyVideoSettings` 的“设置未变则早退”必须同时比较设置所归属的显示器（`videoSettingsMon`）；切换到分辨率/刷新率完全相同的另一块显示器时也必须发出 `videoChanged` 重启采集，同一显示器重复下发相同设置仍保持无操作；Agent 默认采集与三端默认高亮的显示器必须一致（均按 `Primary` 主屏优先、无主屏时回退 `monitors[0]`，详见 `L-037`）。
- **原因**：`protocol.VideoSettings` 不携带显示器标识，`6b1fb20` 引入“相同设置早退”后，两块 1920×1080@60 显示器归一化结果完全相同，`ControlSelectMonitor` 只更新了 `monitorID`（输入映射立即切到新屏）却从不重启编码器，画面停在旧屏、点击落到看不见的屏；iOS 默认高亮 `primary` 而 Agent 采集 `monitors[0]`，两者不同时点高亮项被当作“已选中”吞掉。
- **证据**：2026-12-05 用户反馈“选择显示器点击切换不好使”；`TestSelectSameModeMonitorRestartsCapture` 在 base `3604c49` 上 FAIL（`switching to a same-mode monitor did not request an encoder restart`），修复后 PASS。
- **Seen**：1×（2026-12-05）
- **正确做法**：任何“值未变则跳过重启”的去重都要把所有决定采集结果的身份（显示器、编码器、采集后端）纳入比较键，并补“同模式双显示器切换”回归测试。

### L-033 移动端快捷键条/修饰键必须按被控端平台（targetPlatform）生成，锁定修饰键时不得依赖 IME commit，被控端无法执行的组合必须回报

- **规则**：Android / iOS 所有快捷键条、修饰键芯片、键盘附件条必须从唯一真源 `InputMappings.quickStrip(platform)` / `keyboardQuickShortcuts` / `modifierChips`（iOS `InputMappings.quickStrip(forPlatform:)` / `modifiers(forPlatform:)`）按 `targetPlatform` 生成，禁止在 UI 中硬编码 `ctrl+c` / `alt+tab` / `win` / `ctrl+alt+delete`；未知平台回退 Windows。锁定修饰键时，单个可打印 ASCII 组字（composing）也必须立即触发快捷键，IME 切换为 `VISIBLE_PASSWORD|NO_SUGGESTIONS`。Windows 非 LocalSystem 下的 Ctrl+Alt+Del 必须返回 `input_sas_service_required`，不得静默吞掉。
- **原因**：Agent 在 macOS 上把 `ctrl`→Control、`alt`→Option、`win`→Command（`internal/input/macos_keys.go`），Windows 组合发到 Mac 主机后毫无反应；Gboard / 拼音 IME 用 `setComposingText` 交付字母，`LiveTextInput` 只在 commit 时处理修饰键；Windows 忽略 SendInput 合成的 Ctrl+Alt+Del，`SendSAS(FALSE)` 仅在 LocalSystem 下生效，旧 `trySendSAS` 只检查管理员权限并恒返回成功。
- **证据**：2026-12-05 用户反馈“安卓控制的时候一些快捷键点击没任何反应”。`SessionScreen.kt` 旧快捷条、`N4SessionOverlays.kt` `N4ShortcutStrip`、`SessionSheets.kt` `InlineKeyboardBar` 与 iOS `N4SessionShortcutStrip` 都硬编码 Windows 组合，`SessionUiState.targetPlatform` 无人读取（iOS 旧版 sheet 早已用 `shortcuts(forPlatform:)`，双端/新旧 UI 分叉）。守卫测试 `InputMappingsTest` / `LiveTextInputTest`（旧行为 stub 下 20 个测试中 7 个 FAIL，修复后全部 PASS）、`internal/input/sas_policy_test.go`（旧策略 stub 下 2/3 FAIL）、`DeskPeerCoreVerify`（旧 stub 下 “FAIL: macOS quick strip uses Cmd+C / Cmd+V”）。
- **Seen**：1×（2026-12-05）
- **正确做法**：新增或修改快捷键 UI 时只在 `InputMappings` 加平台表，并为 darwin / windows / linux / unknown 四种平台补测；新旧 UI（legacy + N4）与 Android / iOS 共享同一张表；被控端能力不足时走 `reportInputError` → 专用控制错误码 → 三端本地化提示。

### L-034 TURN 码率/发包/UI 滑块必须随所选节点带宽动态伸缩（1 Mbps–1 Gbps），并按单跳中继减半服务器负载；软编速度档默认按性能自动选档并支持运行时降档

- **规则**：多节点异构 TURN 池（如 3M / 4M / 20M / 200M / 1G）严禁把中继上限硬编码为 3.2 Mbps 或 20 Mbps：服务端通过 `DESKPEER_TURN_MAX_KBPS=host=kbps,...`（合法范围 `1000..1000000` kbps）在 `turn_nodes[i].max_kbps` 下发每节点可用视频码率上限（通常扣减 ~20% 协议与音频余量，未下发时回退默认 3.2 Mbps，环境变量 `DESKPEER_RELAY_MAX_BITRATE_KBPS` 同样支持 `1000..1000000`）。Agent 按当前节点 `max_kbps` 动态决定码率上限（200M/1G 可完整开放至 P2P 100 Mbps 与 0.3 bpp 质量天花板）、帧率上限（`< 8M` 限 30 fps、`< 16M` 限 60 fps、`≥ 16M` 开放 120 fps）、Sharp Text 4:4:4（`≥ 12M` 开放）、文件传输视频限流（`9/16` 比例，`1–4 Mbps`）与发包整形（仅目标码率 ≤ 6 Mbps 的窄带 TURN 使用 `1.1×`/350 ms 紧致整形，高带宽 TURN 走 `2×` 正常整形）。桌面、Android、iOS 控制端滑块区间、预设挡位（`1M/2M`、`1M/2M/3M`、`4M/8M/16M`、`8M/24M/50M/100M`）和 `TURN ≤ X Mbps` 徽标必须与当前节点一致，且低带宽（≤ 4 Mbps）节点上的临时调整不得覆盖用户已持久化的 P2P `bitrate_cap_mbps`。控制器在强制 TURN 模式下保持本地 `ICETransportPolicyRelay` 不变，但允许接受远端直连候选（`srflx`/`host`/`relay`），Agent 侧仅在 `DESKPEER_FORCE_TURN=1` 时锁死本地 relay-only，从而优先走单跳中继（`controller-relay ↔ agent-srflx`）节省一半中继带宽，并在受限网络自动回退双跳。软件编码速度档位默认 `auto`（省略 wire 字段兼容旧端），按 CPU/架构/像素率选档（`libsvtav1` preset 8/9/10，高配/低像素率启用 preset 8 屏幕内容工具），且仅对恒定帧率软编启用吞吐量降档，严禁对墙钟稀疏软编（`libvpx`）按静态帧率误降档，且 `libvpx-vp9` `-cpu-used` 不得超过合法上限 `8`。
- **原因**：用户线上同时存在 4 Mbps（`Tencent-GuangZhou`）与 3 Mbps（`Tencent-GuangZhou-MH`）两台带宽不同的中继节点，后续还会扩容 200 Mbps 或 1 Gbps 中继节点。旧实现把 TURN 死锁在 4 Mbps / 8 Mbps 或硬顶 20 Mbps，既会在 3 Mbps 节点上超发丢包（实测旧逻辑在 4 Mbps 服务器下丢包 89%、帧率不足 20），又会在 200M/1G 高带宽节点上白白浪费带宽并让控制端滑块与 Agent 真实限流脱节；此外直接把窄带 TURN 选中的 `1M/2M` 写回 `AccountPreferences.BitrateCapMbps` 会污染或被 `4..100` 校验夹断用户的 P2P 偏好。另外实测打包 FFmpeg `libvpx-vp9` 对 `-cpu-used 9` 直接报错退出（合法区间 `[-8, 8]`），而 `libsvtav1` preset 9 及以上会禁用屏幕内容工具。
- **证据**：2026-12-05 用户确认 4 Mbps 与 3 Mbps 异构中继节点并要求支持后续 200 Mbps / 1 Gbps 节点动态放开码率。base `3604c49` 复现测试：`TestBaseTURNBitrateFits4MbpsServer` FAIL（auto=`4000000`、100M cap=`8000000`），`TestBaseTURNPacingOver4MbpsRelay` FAIL（4 Mbps/50 ms 丢关键帧 `225/294 = 76.5%`），`TestForceRelayAllowsDirectRemoteCandidatesForSingleLegTURN` FAIL；打包 FFmpeg 实测 `libvpx-vp9 -cpu-used 9` 报 `Value 9.000000 for parameter 'cpu-used' out of range [-8 - 8]`。修复后 `TestPerNodeTURNBitrateCapScalesFrom3MbpsTo1Gbps`、`TestRTPPacingDeliversKeyframesThroughBottleneck`、`TestSessionBitrateRangeAndPresetsFollowTURNNodeBandwidth`、`TestControllerSessionTURNBitratePreservesP2PPrefAndUnlocksHighBW`、`TestForceRelayAllowsDirectRemoteCandidatesForSingleLegTURN`、`TestAutoEncoderSpeedByHostPerformanceAndLoad`、Android `TurnNodeSelectorTest` / `EncoderSpeedTest` 与 iOS `DeskPeerCoreVerify` 全部通过。
- **Seen**：1×（2026-12-05）
- **正确做法**：修改 TURN 码率/发包/UI 滑块时始终用 3M / 4M / 20M / 200M / 1G 五档异构节点同时回归，保证窄带不击穿（含 ~10% 协议头）、高带宽不误限且控制端滑块上限与 Agent 生效上限完全一致；本地/远端 ICE 过滤在 Go/Android/iOS 三端显式区分 `local`（`forceRelay` 只留 relay）与 `remote`（`forceRelay` 允许直连+relay）；新增 FFmpeg 编码参数前先用打包精简 FFmpeg 实测参数合法范围。

### L-035 多 TURN 节点必须共享凭证密钥、验证双向中继端口、兼容旧版服务端并保持节点列表稳定不抖动

- **规则**：多节点 `coturn` 必须与 `deskpeer-server` 的 `DESKPEER_TURN_SECRET` 共用同一个 `static-auth-secret`（切勿打印或写入仓库），上线验收不能只测 `3478` Allocate，必须同时验证双向 UDP 中继端口段（`49000-49500`）的 Send/Data Indication 往返；注意 `coturn` 的 `max-bps` 单位是 **bytes/sec**（如 `400000` = 3.2 Mbps/会话，`1250000` = 10 Mbps/会话）而非 bits/sec。客户端发现节点时必须向后兼容未返回 `turn_nodes` 的旧版服务端（直接从 `urls` 按 host 分组），并发测速结果必须严格保持服务端下发顺序（禁止随 RTT 实时跳动重排列表），自动模式选最低延迟可用节点、全部探测失败时回退保留全部 TURN URL，且控制器通过 `session.request.turn_host`（`omitempty`）通知 Agent 优先同一节点但保留其余节点作跨中继兜底。
- **原因**：仅配置 `3478` Allocate 成功无法发现云安全组拦截 `49000-49500/udp`；若客户端强依赖新版服务端 `turn_nodes` 字段，在仅更新 `server.env` 而未升级线上 `deskpeer-server` 二进制期间（如 `v0.0.54`）会出现“节点列表为空”；若按每次测速 RTT 动态重排选项行，会在用户点击瞬间造成误点（违反 L-028 布局稳定性）。
- **证据**：2026-12-05 新增广州第二台 TURN 服务器 `Tencent-GuangZhou-MH`（`129.204.155.85`）并排查旧节点 `Tencent-GuangZhou`（`43.139.148.5`）`/etc/coturn/turnserver.conf` 时发现旧节点配置了 `max-bps=400000`（3.2 Mbps/session），同时端到端验证了 `129.204.155.85:49326` 双向 Send/Data Indication 转发通过。单测 `internal/server/ice_turn_nodes_test.go`、`internal/client/turn_nodes_test.go`、`cmd/deskpeer/turn_nodes_test.go`、Android `TurnNodeSelectorTest` 与 iOS `DeskPeerCoreVerify` 覆盖旧版 `urls` 分组、新版 `turn_nodes` 标签、UDP STUN/TCP 测速、自动择优与手动锁定。
- **Seen**：1×（2026-12-05）
- **正确做法**：新增 TURN 服务器时始终通过管道同步 `static-auth-secret` 并跑双向 relay 端口验通；多节点选择统一遵循“控制端 `SelectTURNCredentials` 过滤 + Agent 端 `PrioritizeTURNCredentials` 优先 + 探测全败全量兜底”模式。

### L-036 跨平台 Cmd↔Ctrl 映射必须双向生效，Windows 会话需低级捕获 Win 组合键，macOS CGEvent 修饰键必须发 FlagsChanged 并显式归零

- **规则**：桌面端跨平台快捷键映射在自动模式下必须双向支持 `darwin ↔ windows/linux`：控制 macOS 时对称互换 `Control ↔ Super`（`Ctrl+C/V/Z` → `Cmd+C/V/Z`、`Win+C` → `Control+C`），控制 Windows/Linux 时仅 `Super → Control`（保留终端 `Ctrl+C`）；`handleEditCommand` 对 macOS 目标恒发 `super`；Windows 会话窗口在前景聚焦、无弹窗且具键盘权限时必须通过 `WH_KEYBOARD_LL` 捕获 `VK_LWIN`/`VK_RWIN` 及按住 `Win` 时的非修饰键，避免 Windows 劫持 `Win+C/V/Z/A/Space/Tab` 与开始菜单，并在 `session_ime.go` 过滤 `Super+<字母>` 附带的 `WM_CHAR`；macOS `internal/input/input_darwin.go` 必须使用 `kCGEventSourceStatePrivate`，按 `heldKeys` 重算包含左右设备掩码（`NX_DEVICELCMDKEYMASK` 等）的 flags，修饰键发 `kCGEventFlagsChanged`，且对所有事件无条件调用 `CGEventSetFlags(event, flags)`（含 `0`）。
- **原因**：旧实现 `resolveSwapCmdCtrl("auto", "windows", "darwin")` 返回 `false` 且 `handleKey` 仅写死 `Super → Control`，导致 Windows 控制 Mac 按 `Ctrl+C/V/Z` 发送的是 `Control` 而非 `Command`；在 Windows 上直接按 `Win+C/V/Z` 又会被系统剪贴板历史/贴靠布局/Copilot 抢走；同时 macOS 端 `deskpeer_post_key` 对修饰键发 `kCGEventKeyDown/Up` 且 `if (flags != 0)` 跳过了释放与普通按键的 `CGEventSetFlags(0)`。
- **证据**：2026-12-05 用户反馈“用 Windows 控制 Mac，在 Mac 画面中用 cmd 没有任何反应，没法使用复制粘贴撤回”。新增回归单测：`internal/input/input_darwin_test.go`（`TestDarwinModifierFlagsAndCGEventCreation`）、`cmd/deskpeer/shortcuts_test.go`（`TestResolveSwapCmdCtrl` 双向用例）、`cmd/deskpeer/session_ime_test.go`（`TestWindowsToMacCrossOSCmdCtrlShortcutsAndSuperDedup`）与 `cmd/deskpeer/win_keyhook_test.go`（`TestWinKeyHookStateCapturesWinChordsOnlyWhenActiveAndReleasesCleanly`），并跨平台通过 `GOOS=windows go vet` / `go test -c` 与全量 `verify-local.sh`。
- **Seen**：1×（2026-12-05）
- **正确做法**：所有跨 OS 键位/快捷键逻辑必须覆盖 `darwin→windows`、`windows→darwin`、`linux→darwin`、`same-OS` 四象限测试；macOS CGEvent 注入永远显式调用 `CGEventSetFlags` 且区分修饰键（`kCGEventFlagsChanged`）与普通键（`KeyDown/KeyUp`）。

### L-037 瞬态安全桌面不可用严禁发送致命 `video_failed` 断线，Windows LocalSystem 需以线程附着桌面启用 DXGI 采集，多屏默认必须对齐主屏幕

- **规则**：
  1. 被控端在 UAC、锁屏或 `Ctrl+Alt+Del` 切入 `Winlogon` 安全桌面导致采集瞬态中断（`errVideoCaptureTransient`）时，必须发送专用**非致命**错误码 `protocol.ErrorCodeDesktopUnavailable`（`"desktop_unavailable"`），严禁复用致命 `protocol.ErrorCodeVideo`（`"video_failed"`）；桌面、Android、iOS 三端必须将该错误码及旧版 `v0.0.55` 携带 `"temporarily unavailable"`/`"waiting to resume"` 的 `video_failed` 均视为非致命警告（不断线、不停止解码器、恢复出帧即自动消除），且 Android/iOS N4 与 Legacy 会话界面都必须实际渲染 `warning` 横幅；
  2. Windows `LocalSystem` 托管 Agent 不得一刀切禁用 DXGI 采集：`DXGIDisplayStream` 必须在独立 `LockOSThread` 工作线程上调用 `OpenInputDesktop` + `SetThreadDesktop` 附着当前活动输入桌面（`Default` 或 `Winlogon`），将 `E_ACCESSDENIED` / `DXGI_ERROR_ACCESS_LOST` / `DXGI_ERROR_SESSION_DISCONNECTED` / `DXGI_ERROR_NOT_CURRENTLY_AVAILABLE` 归类为 `ErrDXGIAccessLost`（并在 `video_rtp_common.go` 同时检查 `waitErr`），保持 `gdigrab` 为兜底，同时在 `deskpeer-service run` 与 `trySendSAS` 内持续确保 `SoftwareSASGeneration` 服务位启用、发送 SAS 前释放已按下的 `Ctrl`/`Alt` 并刷新输入线程桌面缓存；
  3. 多显示器场景下，Agent（`capture.DefaultMonitor` 覆盖 `currentMonitor`、`mapInput`、`currentRefreshRate` 与 `sendMonitors` 附带的 `monitor_id`）及桌面/Android/iOS 三端在未显式指定屏幕时必须统一默认打开 `Primary == true` 的主屏幕（无主屏标记时回退 `monitors[0]`），若新版客户端连入未上报 `monitor_id` 的旧版 Agent 且主屏不是 `monitors[0]`，控制端自动补发一次 `monitor.select`。
- **原因**：`v0.0.55` 中 `video_loop.go:43` 对瞬态桌面不可用发送了 `protocol.ErrorCodeVideo`（`"video_failed"`），Android/iOS 将其列入 `FATAL_REMOTE_ERROR_CODES` 直接断开会话，桌面端则直接 `stopVideoDecoder()` 并卡死 `videoFallbackPending`；同时 `shouldUseDXGICapture()` 在 `LocalSystem` 下强制关闭 DXGI 退回 `gdigrab`，`SendSAS(FALSE)` 切到 `Winlogon` 后 `gdigrab` 连续失败满 3 秒触发该致命错误，且 N4 移动端会话页此前从未渲染 `warning` 导致用户看不到任何提示；多屏场景下 Windows `EnumDisplayMonitors` 不保证主屏在索引 0，但 Agent `currentMonitor`/`mapInput` 与三端客户端全部写死默认选 `monitors[0]`，导致 Display 2 为主屏时默认总是打开 Display 1。
- **证据**：2026-12-05 用户反馈 `v0.0.55` 两项问题：（1）点击发送 `Ctrl+Alt+Del` 无反应且直接断线报错 `Remote desktop is temporarily unavailable (UAC or lock screen). Waiting to resume...`，导致锁屏无法打开；（2）Display 2 为主屏时远程默认打开 Display 1。新增跨端回归单测：`internal/capture/select_test.go`（`TestDefaultMonitorPrefersPrimaryOverFirst`、`TestClassifyDXGIHRESULTMarksDesktopSwitchErrorsTransient`）、`internal/input/sas_policy_test.go`（`TestSoftwareSASNextValueEnablesServicesBit`、`TestDesktopAccessDeniedErrorRequiresLocalSystem`）、`cmd/deskpeer-agent/video_failure_test.go`（`TestTransientCaptureWarningUsesNonFatalDesktopUnavailableCode`、`TestShouldUseDXGICaptureForEnvAllowsDefaultAndHonorsGdigrabOverride`）、`cmd/deskpeer-agent/monitor_input_test.go`（`TestSessionDefaultsToPrimaryMonitorWhenDisplay2IsPrimary`）、`cmd/deskpeer/session_control_policy_test.go`、Android `RemoteErrorTextTest` / `MonitorSelectionTest` 与 iOS `DeskPeerCoreTests` / `DeskPeerCoreVerify`（均在 base `8cbf6e8` 旧语义上可证伪失败、修复后通过；Windows 真机 `SendSAS` + `Winlogon` DXGI 仍需 Windows 真机验收）。
- **Seen**：1×（2026-12-05）
- **正确做法**：任何可恢复的采集/网络状态都使用独立非致命错误码并在三端 Legacy + N4 UI 渲染且于恢复后自动清除；凡涉及默认屏幕选择均走单一主屏策略 helper 并同步覆盖画面、输入映射、刷新率与三端高亮。

### L-038 无桌面 Linux 终端/Agent 打包与 Docker 发布必须规避 PTY 双 Wait 竞态、Xvfb `exec` 泄漏、权限越权与发布清单漂移

- **规则**：
  1. Pure-Go PTY（`internal/terminal`）严禁在 `Close()` 和 `Wait()` 两侧同时调用 `cmd.Wait()` / `Process.Wait()`：必须在 `Start()` 启动单一 reaper goroutine 关闭 `waitDone`，`Close()` 先关 `master` FD 再向 `-pid` 发 `SIGHUP` 等待 `waitDone`（超时回退 `SIGKILL`），且 `Resize()` 通过 `SyscallConn().Control()` 在 Go poller 保护下执行 `TIOCSWINSZ`，禁止直接 `Fd()` 破坏非阻塞唤醒；
  2. `deploy/linux-agent/deskpeer-xvfb.sh` 严禁在末尾 `exec` 替换 shell 导致 `trap cleanup` 失效、严禁给 `Xvfb` 传 `-ac` 关闭本地 X11 访问控制，必须使用 `-nolisten tcp`、等待并校验 `Xvfb` 进程与 UNIX socket 存活、用后台子进程 + `wait` 保持 trap 回收 `Agent`/`WM`/`Xvfb`；
  3. 无桌面 CLI（`deskpeer-agent login --config <path>`）在目标配置尚不存在时必须容许 `os.ErrNotExist` 并在登录成功后创建，交互密码输入必须关闭 Unix TTY `ECHO`（Linux `TCGETS/TCSETS`、macOS `TIOCGETA/TIOCSETA`）；权限模型中 `intersectPermissions` 必须保留 `Terminal` 位，无桌面会话只清除图形/音频位（`intersectHeadlessPermissions`）严禁无条件覆写放大已拒绝的 `Files`/`Terminal`，无显示设备时 `newApprovalPrompter()` 返回 `nil` 直接给出明确拒绝提示；
  4. 跨端 VT100 解析器（Go `internal/terminal/vt.go`、Android `TerminalScreen.kt`、iOS `TerminalScreen.swift`）在遇到 `ESC ( / ) / * / +` 字符集指令时必须进入单字节消费态避免 `ESC ( B` 漏出字面 `B`，且终端高频输出推送必须经 ~33ms 合并节流；
  5. `Dockerfile` 避免依赖仅 BuildKit 才支持的 `FROM --platform=$BUILDPLATFORM`（兼容传统 `docker build` 与 `buildx` 多架构），`.github/workflows/release.yml` 必须严格区分主仓库独立下载包（`expected`，如 `deskpeer-agent-*.tar.gz`）与更新源仓库资产（`updates_expected`），不得把未上传到 `$UPDATES_REPO` 的资产写入 `updates_expected`。
- **原因**：本轮 CR 在无桌面终端、Linux 独立 Agent 打包与服务端 Docker 化变更中集中暴露上述 5 类工程隐患（双 `Wait` 竞态、Xvfb 孤儿进程泄漏与 `-ac` 暴露、首次 `login --config` 报错且回显明文密码、`intersectPermissions` 丢弃 `Terminal` / `HeadlessPermissions()` 覆盖权限、`ESC ( B` 字符残留及 `release.yml` `updates_expected` 多写未上传资产会导致发版 `publish` 阶段失败）。
- **证据**：2026-12-05 全量代码审查（CR）及回归单测：`internal/terminal/terminal_test.go`（`TestPTYCloseWhileRunningNoRace` `-race`、`TestVTScreenHandlesANSIAndUTF8Chunks` 含 `\x1b(B`/`\x1b)0`）、`cmd/deskpeer-agent/headless_cli_test.go`（`TestApplyAgentConfigPathAllowsMissingOnLoginOnly`、`TestNewApprovalPrompterReturnsNilOnHeadlessWithoutOverride`）、`cmd/deskpeer-agent/permissions_test.go`（`TestLivePermissionUpdatesAndIntersect` 校验 `Terminal` 交集与无桌面不提权）、Android `TerminalScreenTest` 与 iOS `DeskPeerCoreVerify` / `DeskPeerCoreTests`。
- **Seen**：1×（2026-12-05）
- **正确做法**：新增 PTY/进程包装脚本、无桌面 CLI/权限路径、跨端解析器或 Release 资产时，同步跑 `-race` 并发关闭测试、三端解析一致性测试、`repoguard` 合约测试与 `verify-local.sh --all`。

### L-039 Windows 隐私黑屏必须按单屏建窗并校验 Win10 2004+/DWM 排除生效，N4 设置页与系统服务自动解锁/断开锁屏须全链路闭合

- **规则**：
  1. Windows 隐私黑屏（`internal/privacycurtain/curtain_windows.go`）必须先校验系统版本 ≥ Windows 10 2004（Build 19041，`RtlGetVersion`），严禁在旧版本静默退化为 `WDA_MONITOR` 导致远控端黑屏；多显示器必须通过 `EnumDisplayMonitors` 为**每个物理显示器分别创建独立顶层窗口**（禁止跨负坐标/混 DPI/双显卡的单一大窗），并在 `ShowWindow` 前后及 `WM_DISPLAYCHANGE`/定时校验时用 `GetWindowDisplayAffinity` 回读确认实际值等于 `WDA_EXCLUDEFROMCAPTURE`（`0x11`），任一屏降级即销毁全部黑屏窗返回 `ErrUnsupported`；同时 DXGI 采集（`internal/capture/dxgi_windows.go`）必须通过 `CreateDXGIFactory1` 枚举全部显卡适配器匹配目标显示器 Bounds，避免双显卡/外接屏落回 `gdigrab`；
  2. N4 桌面端设置页（`cmd/deskpeer/ui_n4/settings/panels_advanced.go`）必须与 Legacy 设置页保持功能对等：暴露“可信设备连接时自动解锁锁屏”开关（`HostAutoUnlock`/`SetHostAutoUnlock`），明确标注“Windows 登录密码或 PIN”（区别于上方 6 位无人值守 PIN），并在保存解锁凭据时自动开启 `policy.AutoUnlock = true` 及同步 `service-agent.json`；
  3. 桌面端 `UpdatePreferences` 的旧版服务端回退不得携带 `auto_lock_on_disconnect`，客户端反序列化 `AccountPreferences` 需记录 `AutoLockKnown` 以防旧版服务端省略字段把本地 `AutoLockOnDisconnect=true` 覆写为 `false`，且 Android/iOS 移动端保存偏好时必须省略 `auto_lock_on_disconnect`，避免手机修改主题时关掉 Windows 被控端自动锁屏；
  4. Windows 自动解锁（`internal/winlock/winlock_windows.go`）须在独立不归还线程池的 `LockOSThread` 线程上附着 `Winlogon`，唤醒显示后等待 900ms 并执行 `Ctrl+A`+`BackSpace` 清理残留字符，对 ASCII/Windows Hello PIN 优先使用 `VkKeyScanW`+`MapVirtualKeyW` 发送真实虚拟键与硬件扫描码（仅非 ASCII 回退 `KEYEVENTF_UNICODE`），在按 `Enter` 前先检查 `!IsSessionLocked()` 兼容 PIN 自动提交，并支持显示器休眠唤醒后重试 1 次；
  5. Windows 系统服务 `LocalSystem` 断开自动锁屏（`internal/screenlock/lock_windows.go`）须先启用 `SeTcbPrivilege`/`SeAssignPrimaryTokenPrivilege`/`SeIncreaseQuotaPrivilege`，优先以活动控制台用户会话启动 `deskpeer-agent lock-screen` 原生调用 `LockWorkStation()`（规避 `rundll32.exe` 调用约定不匹配，保留 `rundll32` 为兜底）并轮询校验 `winlock.IsSessionLocked()`，严禁吞掉失败错误；Agent 需在 `control` DataChannel `OnClose` 时立即结束会话，并在 `LocalSystem` 下自动将 `systemprofile` 路径兜底解析到活动控制台用户目录（`hostsession.ResolvePolicyPathForAgent`、`winlock.CandidateCredentialPaths`）。
- **原因**：用户反馈 `v0.0.55`：（1）双屏 Windows 开启隐私黑屏后，被控端和安卓控制端同时黑屏（旧代码用跨虚拟桌面单一大窗 + 未校验 Build 19041 与 `GetWindowDisplayAffinity` + 服务模式走 `gdigrab` + DXGI 仅查 Adapter 0）；（2）设置信任、安装系统服务并配置保存后，安卓控制 Windows 既不自动解锁也不自动锁屏（N4 默认设置页完全遗漏 `AutoUnlock` 开关且保存凭据不开启 `policy.AutoUnlock`；Windows Hello PIN 用 `KEYEVENTF_UNICODE` 且未清 `VK_SPACE`；旧服务端/移动端偏好同步可覆盖 `auto_lock_on_disconnect`；`screenlock` 在 `LocalSystem` 下吞掉错误且仅靠 `rundll32.exe`）。
- **证据**：2026-12-05 用户与开发者双双复现反馈。新增回归单测：`internal/privacycurtain/windows_layout_test.go`（Win10 Build 19041 门禁、`GetWindowDisplayAffinity` 降级拒绝、双屏含负坐标拆分主屏优先）、`internal/hostsession/policy_test.go`（`TestResolvePolicyPathForAgentFallsBackFromSystemProfileToConsoleUser`）、`internal/winlock/winlock_test.go`（`TestCandidateCredentialPathsCoversProgramDataAndConsoleUserAppData`）、`cmd/deskpeer/settings_view_test.go`（`TestN4SettingsBridgeExposesAutoUnlockAndLegacyServerPreservesAutoLock`）、`cmd/deskpeer/managed_agent_service_policy_test.go` 及 Android `ProtocolModelsTest.androidPreferencesUpdateOmitsHostAutoLockOnDisconnect`。
- **Seen**：1×（2026-12-05）
- **正确做法**：所有 N4 新页面上线必须逐项核对 Legacy 设置项与持久化字段（避免“存了凭据却漏掉总开关”）；Windows 跨会话/安全桌面/DWM API 必须做版本门禁、回读校验与错误透传。

### L-040 全端在线更新必须采用独立 HTTP/1.1 多连接分段并发与按进度重置重试预算，Windows 系统服务轮换会话必须保留文件 DACL 且升级重启期间不得丢弃或误删服务会话

- **规则**：
  1. 桌面端（`internal/updatecache`）、Android（`ResumableFileDownloader.kt` + `UpdateManager.kt`）与 iOS（`AppUpdateDownloader.swift` + `AppUpdateChecker.swift`）的大体积更新包下载（默认阈值 `≥ 2 MiB`、服务端返回 `Accept-Ranges: bytes` 或 `206`）必须启用**多连接 HTTP/1.1 分段并发下载**（桌面 6 路、移动端 4 路；显式关闭批量传输层 HTTP/2 多路复用，避免多 Range 请求挤在单条 TCP 与 Go/OkHttp HTTP/2 流控窗口里），复用首次请求流零额外握手、缓存已跟随重定向的 CDN URL 并在 `401/403/404/410` 签名过期时自动回源刷新；同时在写入 `.meta.json` 标记 `segmented=true` 后再预分配 `.part`，将完成区间持久化以支持跨失败断点续传；
  2. 全端下载停滞超时收紧至 `15–20s`（桌面默认 `15s`、Android `readTimeout=20s`、iOS `requestTimeout=20s`），桌面端对 `netproxy.Proxy` 做 `60s` TTL + singleflight 缓存避免 Windows 默认 WPAD 自动检测每 5 秒同步阻塞 5 秒；重试预算按**连续无进展失败次数**计数（默认 5 次），每干净推进 `≥ 64 KiB` 即归零连续失败计数（全局总恢复上限 `24–32` 次），严禁用总次数 `3` 锁死整包下载；iOS 严禁使用逐字节 `for try await byte in bytes` 异步循环，必须通过 `URLSessionDataDelegate` 按内核块（`Data`）流式交付；
  3. Windows `sessionstore.writeRecord` 在原子 `os.Rename` 替换已存在会话文件前必须通过 `GetNamedSecurityInfo`/`SetNamedSecurityInfo` 将原文件 DACL（含 `PROTECTED_DACL_SECURITY_INFORMATION`）复制到临时文件，同时 `deskpeer-service` 的 `sessionRunner` 检测到 `service-session.json` 变化时回调复愈 DACL，防止 `LocalSystem` 轮换令牌覆盖丢失交互用户读权限；桌面端 `loadWindowsServiceSession()` 不得要求 `isWindowsServiceRunning()` 才读取 `C:\ProgramData\DeskPeer\service-session.json`，启动 `restoreSession()` 在用户 `session.json` 缺失或令牌已过期/被服务轮换时必须无缝回退/择优使用服务会话，且启动期未登录态同步 `syncWindowsServiceConfig(..., shareOnly=true)` 严禁删除已存在的有效 `service-session.json`（仅用户主动点击退出登录 `signOut()` 时清理）。
- **原因**：用户反馈 `v0.0.56`：（1）客户端内下载更新极慢且易失败，而浏览器直连 GitHub 很快很稳——旧实现三端全走单条 TCP 串行下载、Go 默认启用 HTTP/2 单连接流控 + WinHTTP WPAD 每 5 秒阻塞探测、停滞超时 `60–120s`、整包总重试仅 `3` 次且永不随进度重置，iOS 甚至逐字节 `await` 造成数百万次协程调度开销；（2）GitHub 下载覆盖安装后打开客户端提示重新登录——并非安装器删了 `%APPDATA%\DeskPeer`，而是已安装 `DeskPeerService` 的主机由 `LocalSystem` 每 ~15 分钟轮换 refresh token 写入 `C:\ProgramData\DeskPeer\service-session.json`，因目录用户 ACE 带 `NP`（不继承）导致 `CreateTemp+Rename` 剥离用户读取 ACL，叠加覆盖安装刚 `sc.exe start` 服务尚处 `START_PENDING` 时 `loadWindowsServiceSession()` 因 `isWindowsServiceRunning()==false` 拒绝读服务会话，恢复失败后 `startManagedAgent()` 又以 `shareOnly=true` 调用 `os.Remove(ServiceSessionPath())` 将唯一有效会话永久抹除。
- **证据**：2026-12-05 用户实机连续反馈两项问题。新增回归测试：`internal/updatecache/parallel_test.go`（512 KiB 限速实测单连接 `505ms` vs 6 路并发 `91ms` 提速 **5.56×**、分段持久化续传、CDN 403 签名过期回源刷新、单流 6 次丢包按进度重置恢复、8 并发 proxy singleflight 去重、HTTP/1.1 传输校验）、`cmd/deskpeer/session_persistence_test.go`（缺失用户会话回退服务会话、优先更新的服务会话令牌/免轮换复用）、`cmd/deskpeer/managed_agent_service_policy_test.go`（`shouldPreserveExistingServiceSession`）、`cmd/deskpeer-service/runner_test.go`（`onSessionChanged` 触发不杀子进程）、Android `ResumableFileDownloaderTest`（多连接提速、分段续传、多次丢包重置）与 iOS `DeskPeerCoreVerify` / `DeskPeerCoreTests`。
- **Seen**：1×（2026-12-05）
- **正确做法**：凡跨海大文件拉取统一启用多连接 HTTP/1.1 Range + 短停滞探测 + 进度重置重试 + 缓存代理探测；凡 `LocalSystem` 与普通用户共享的原子替换文件，既要在写入前复制保留源 DACL，也要在服务侧监听变更复愈，并区分“显式注销”与“启动期恢复未完成”。

### L-041 账号级自定义 STUN/TURN 必须加密落库、接口掩码不回传密钥，并在合并模式下按节点独立签发与拆分 WebRTC `ICEServer`

- **规则**：
  1. 支持“官方 Signal + 用户自建 STUN/TURN”与“自建 Signal + 账号级自建 STUN/TURN”的 `GET/PUT/DELETE /api/v1/ice/custom` 必须把用户 `auth_secret` / `password` 使用 AES-256-GCM（密钥由 `DESKPEER_DATA_KEY` 派生、未设时回退 `DESKPEER_TURN_SECRET`，AAD 绑定 `user_id` 防跨账号替换）加密存储于 `user_custom_ice`；`GET`/`PUT` 响应永不回传明文密钥（仅返回 `has_secret` / `has_password`），编辑已有 `host` 且留空密钥时自动保留既有加密值；
  2. `GET /api/v1/ice`（含归属已登录账号的 `/api/v1/guest/ice`）在 `custom_only` 模式将首个自建节点凭证同步写入顶层 `username`/`credential` 保持旧版 Agent 兼容，在 `merge` 模式为 `turn_nodes[i]` 附带各自独立 `username`/`credential` 与 `custom: true`；Go `internal/session/peer.go`、Android `SessionEngine.kt` 与 iOS `WebRTCSessionEngine.swift` 必须按节点独立凭证拆分 WebRTC `ICEServer`，并在 `SelectTURNCredentials` 选中单节点时同步更新顶层凭证；
  3. 桌面/移动端表单点击「保存并测速」时，若草稿输入框非空必须先自动提交草稿再请求 `PUT /api/v1/ice/custom`，并在成功后立即刷新 `/api/v1/ice` 与并发测速；面对旧版服务端（HTTP 404）加载静默降级、保存时给出明确升级提示。
- **原因**：用户需要在不自建 `deskpeer-server` 与域名的前提下挂载自己的高带宽 `coturn`，且不同自建节点与官方节点的 `static-auth-secret` 互不相同；若仍共用单个顶层 `ICEServer` 凭证会导致 `merge` 模式下其中一侧 TURN 401 鉴权失败，若把密钥明文存库或回传前端则会造成密钥泄露。
- **证据**：2026-12-05 实现与回归单测：`internal/store/custom_ice_test.go`（校验 SQLite 密文不含明文密钥、错密钥解密失败、跨账号 AAD 篡改拒绝）、`internal/server/custom_ice_test.go`（掩码校验、`custom_only` 自动推 STUN、`merge` 混合 HMAC + 静态账密 + 官方节点独立验签、留空保留原密钥）、`internal/session/peer_ice_test.go`（`TestBuildICEServersSupportsPerNodeCredentials`）、`cmd/deskpeer/custom_ice_test.go`、Android `ProtocolModelsTest.kt` / `TurnNodeSelectorTest.kt`（173/173 单测通过）与 iOS `DeskPeerCoreVerify/main.swift` / `DeskPeerCoreTests.swift`。
- **Seen**：1×（2026-12-05）
- **正确做法**：凡跨端新增账号托管密钥能力，统一采用“AES-256-GCM + 行级 AAD + 接口掩码 + 留空保原值 + 节点级独立 WebRTC 凭证”模式，并把用户文档按“方案速选 → 最简路径优先”组织避免路线交错。

### L-042 Windows `SendSAS` 与跨会话锁屏必须经由 Session 0 系统服务进程执行，自动解锁须适配 `DisableCAD=0`/Win11 键程与 `WTSSessionInfoEx`，隐私黑屏须防 `gdigrab` 与全黑帧熔断

- **规则**：
  1. `LocalSystem` 托管 `deskpeer-agent.exe` 在 `DESKPEER_LOG_FILE` 被安全清理为空时必须自动写入固定、校验无重解析点、受保护 DACL（`D:P(A;;FA;;;SY)(A;;FA;;;BA)`）的 `C:\ProgramData\DeskPeer\service-agent.log`（5 MiB 轮转），严禁因 `CREATE_NO_WINDOW` 丢失 stderr 陷入排障盲区；实例锁（`instance_lock.go`）在 `stale` 模式下必须赋予已登录 `LocalSystem` Agent 绝对优先权（可随时接管非系统用户态 Agent，反向禁止抢占）；
  2. `sas.dll!SendSAS(FALSE)` 与跨会话断开锁屏必须由运行在 **Session 0** 的 SCM 宿主进程 `deskpeer-service.exe` 通过仅限 `LocalSystem` 访问的命名管道（`\\.\pipe\DeskPeerServiceControl`，`D:P(A;;GA;;;SY)`）代理执行，而非只在 Session 1 子进程 `deskpeer-agent.exe` 中直接调用；断开锁屏在 `deskpeer-agent lock-screen` 与 `rundll32.exe` 之后必须保留 `WTSDisconnectSession(0, sessionID, FALSE)` 作为加固企业版/LTSC 兜底，并结合 `WTSSessionInfoEx`（`SessionFlags == 0` 表示已锁，Win7 反相）与 `OpenInputDesktop=="Winlogon"` 双重校验锁屏态；
  3. Windows 自动解锁（`internal/winlock`）必须读取 `HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System\DisableCAD`：`DisableCAD == 0` 时首轮（及常规重试轮）必须通过 Session 0 发送 `SendSAS` 越过“按 Ctrl+Alt+Del 解锁”屏；唤醒显示用非零相对位移鼠标事件（`+4/-4`）而非 `Dx=0,Dy=0`；每次 `SendInput` 虚拟键按下与抬起间隔 `≥ 25ms` 并等待 `LockApp → LogonUI` 焦点就绪（`1300ms`），ASCII 字母数字直接映射标准 VK 并补偿 Caps Lock 状态（规避 `LocalSystem` 默认键盘布局/IME 偏差），失败重试前清理错误弹窗；日志严禁打印凭据明文；
  4. 隐私黑屏除在底层校验 Windows 10 2004（Build 19041）外，桌面端 Legacy 与 N4 设置页均须在 `!privacycurtain.Supported()` 时拒绝开启/持久化并给出明确版本提示；Windows Agent 侧禁止在 `gdigrab` 后端启用隐私黑屏（回退即自动关闭），并在 DXGI 采集流中持续检测 `ProtectedContentMaskedOut` 与采样全黑帧（`IsBGRAFrameMostlyBlack`），一旦确认黑屏泄漏即自动熔断关闭隐私黑屏并通过非致命错误码 `privacy_curtain_unsupported` 通知控制端恢复画面。
- **原因**：用户实测 `v0.0.56` 在一台 **Windows 10 Enterprise LTSC 2019（1809，Build 17763，`disablecad=0`）** 主机及 Windows 11 主机上反馈：（1）重装系统服务前 `service.log` 每 30 秒报 `exit_code=3`，重装后 `Ctrl+Alt+Del` 虽不再提示缺权限却毫无效果（`SendSAS(FALSE)` 从 Session 1 子进程调用被 Win10 静默丢弃）；（2）Win10 与 Win11 自动解锁均失败（Win10 `disablecad=0` 无法用空格呼出输入框，Win11 0ms 瞬发按键、`Dx=0` 未唤醒显示、焦点未就绪及 Caps Lock/布局偏差导致输入被吞）；（3）Win10 自动锁屏失败；（4）Build 17763 低于 19041 且旧版 Legacy 设置页仍允许写入 `privacy_curtain: true` 并弹绿色成功提示，同时 `gdigrab` 或显卡/MPO 异常黑帧缺乏自动熔断保护。
- **证据**：2026-12-05 用户现场 PowerShell 诊断输出（`Windows 10 Enterprise LTSC 2019 / 1809 / Build 17763`、`SoftwareSASGeneration=3`、`disablecad=0`、`service.log` `16:22:48–16:26:09` 连续 `exit_code=3`、`host-policy.json` 全 `true`）及 Win11 自动解锁复现反馈。新增跨平台回归单测：`internal/winlock/service_ipc_test.go`、`internal/winlock/unlock_policy_test.go`、`cmd/deskpeer-agent/instance_lock_test.go`（`LocalSystem` 锁优先级）、`internal/capture/select_test.go`（`TestIsBGRAFrameMostlyBlack`）、`cmd/deskpeer-agent/host_session_test.go`（`TestCaptureBackendSupportsPrivacyCurtain`、`TestCurtainBlackFrameGuardTripsAndIgnoresNormalDesktop`、`TestAbortPrivacyCurtainDisablesCurtainAndAudits`）、`cmd/deskpeer/settings_view_test.go`（`TestSetPersistentHostPrivacyCurtainRejectsUnsupportedHost`），并通过 `GOOS=windows GOARCH=amd64 go vet` / `go test -c` 与全量 `verify-local.sh` 校验。
- **Seen**：1×（2026-12-05）
- **正确做法**：所有依赖 Windows SCM Session 0 特权的系统调用（`SendSAS`、跨会话控制台锁屏）一律放在 `deskpeer-service.exe` 内 via LocalSystem-only Named Pipe；凡可能影响远控可见性的主机遮罩能力必须带捕获帧自检熔断；服务托管进程一律配备安全固定路径诊断日志。

### L-043 稳帧必须同步根治五处瓶颈：全编码器稳态补帧与无漂移节拍、Windows DXGI 高精度时钟与三缓冲管道、SVT-AV1 `rtc=1`、VP9/VP8 关键帧控峰与异步 RTP 发包解耦

- **规则**：
  1. 原始采集管道（macOS `ScreenCaptureKit` 与 Windows `DXGI`）对 **所有** 编码器（`libsvtav1`、`av1_*`、`libvpx-vp9`、`libvpx`）统一按标称帧间隔补帧（`rawPipeKeepaliveInterval = 1/fps`，禁止再把 `libvpx-vp9`/`libvpx` 留在 `500ms` 导致空闲掉到 2 fps、动态 5–55 fps 剧烈跳动），并统一由单调截止时间节拍器 `rawFramePacer` 调度（避免 `lastWrite = time.Now()` 累计漂移及 `ReadFrame` + `time.NewTimer` 双重等待），同时 `videoRawStdinArgsWithRelayCap` 移除 `-use_wallclock_as_timestamps 1` 统一走 `-fps_mode passthrough`；
  2. Windows `pumpDXGIFrames` 必须在推流期间申请 `winmm.dll!timeBeginPeriod(1)`（结束 `timeEndPeriod(1)`），并将 `8.3+ MB` BGRA `stdin.Write` 放入三缓冲 `asyncRawPipeWriter` 独立写协程，避免默认 15.625 ms 系统时钟粒度和同步写管道把 60 fps 直接砍半到 ~31.7 fps；
  3. `libsvtav1` 必须开启 **`rtc=1`**（`-svtav1-params rtc=1:rc=2:...`），防止 preset ≥ 9 在非 RTC 模式下禁用屏幕内容工具导致关键帧暴涨至 349–753 KB（4M TURN 冻结 >430 ms）；
  4. `libvpx-vp9` / `libvpx` 严禁将 `-qmax` 压死在 `32`/`38` 或将 `-bufsize` 设成整整 1 秒：必须放宽 `-qmax`（50–60）、加 `-overshoot-pct 15`、`-max-intra-rate`（150/180）、`-static-thresh 1` 与 250 ms `-bufsize`，并将 GOP 设为 3s（`min(max(fps*3, 60), 240)`），把 1–2 MB 巨型关键帧压降 3.5×–5× 且保持 60 fps 静态屏仅 ~32 kbps；
  5. Agent 侧必须将 `writePacedRTP` 从 `IVFFrameReader` 读流协程解耦到有界异步发送队列（`cap=4`），防止大帧整形等待反向阻塞 FFmpeg `stdout`/`stdin`；桌面控制端 `videoDisplayLoop` 将每秒一次的 `cs.status` 文案更新合并进当帧已有的 `sessionWin.Update` 回调，减少主线程重复整树重排。
- **原因**：用户实测 `v0.0.56` 仍反馈“帧率真的稳定不住，还很低”。结合本机 `ui-prefs.json`（默认 `vp9` + `sharp_text_444: true` + `100M` 上限）与 `managed-agent.log` 及打包 FFmpeg（SVT-AV1 v4.3.0 / libvpx-vp9）实测基准定位：（1）Windows `pumpDXGIFrames` 在 15.6 ms 时钟粒度 + 未夹紧 `timeoutMs` 下 60 fps 实测掉至 `31.7 fps`；（2）`libvpx-vp9` `500ms` 保活在 30Hz 滚动+静态下测出 `[30, 30, 2, 2] fps` 剧烈抖动；（3）SVT-AV1 缺 `rtc=1` 时 preset 9/10 关键帧高达 `349–753 KB`（4M TURN 触发 432 ms 卡顿与 17 Mbps 突发）；（4）VP9 `-qmax 32/38` + 1s `-bufsize` 导致 1080p 关键帧高达 `989–2,068 KB` 且超发码率 47–150%，在家宽上行或 TURN 触发丢包等待下一个关键帧。
- **证据**：2026-12-05 打包 FFmpeg 实测数据对比：SVT-AV1 加 `rtc=1` 后 TURN 2.8M 关键帧 `349–753 KB → 35 KB`（缩 10–21×）、P2P 12M preset 9 `655 KB → 82 KB`（缩 8×）且提速 ~18%；VP9 放宽 `qmax` + `max-intra-rate` + 250ms `bufsize` + `static-thresh 1` 后 12M 关键帧 `1,229 KB → 292 KB`（缩 4.2×）、TURN 2.8M `989 KB → 196 KB`（缩 5.0×）、稳态 60 fps 静态码率仅 `32.3 kbps`（`67 B/f`）；DXGI 模拟 `31.7 fps → 60.3 fps`。新增回归单测：`TestRawPipeKeepaliveMatchesNominalRateEncoders`、`TestRawFramePacerSustains60FPSWithoutDriftOrOverfeed`、`TestAsyncRawPipeWriterTripleBufferRaceFreeAndPropagatesErrors`（`-race` 通过），并同步更新编码参数合约测试。
- **Seen**：1×（2026-12-05）
- **正确做法**：任何视频帧率/码控改动必须先用打包 FFmpeg 跑出真实滚动桌面 + 静态桌面的关键帧大小（KB）、动态码率（Mbps）、静态码率（kbps）与分秒 FPS 曲线，确认无巨型关键帧突发、无静帧带宽泄漏、无定时器量化漂移后再落代码。

### L-044 Windows 10 1809/LTSC 2019 虚拟显示器隐私黑屏必须以 IddCx 1.2（无 `msvcp140.dll`）构建、收紧 IOCTL ACL 与安装证书校验并确保崩溃/并发退出物理屏自动回滚

- **规则**：
  1. 兼容 Windows 10 1803–1909（含 Enterprise LTSC 2019 Build 17763，UMDF 2.25 + IddCx 1.2）的开源虚拟显示器驱动（`drivers/windows/deskpeer-idd/`，遵循 MS-PL 并在独立目录保留完整 `LICENSE` 与 `NOTICE.md`）必须以 **`IddCx 1.2`** 为目标编译（`UmdfExtensions = IddCx0102`、`<IDDCX_VERSION_MINOR>2</IDDCX_VERSION_MINOR>`、`/DIDDCX_MINIMUM_VERSION_REQUIRED=2`，且 `.vcxproj` 禁止在 `AdditionalOptions` 重复定义 `/DIDDCX_VERSION_*` 以免 WDK `/WX` 触发 `C4005`）；驱动内同步原语必须使用 Win32 `SRWLOCK` 替代 `std::mutex` 且避免 `<vector>`/`<algorithm>` 堆分配，`InitAdapter` 与 `EvtIddCxAdapterInitFinished` 须用独立锁消除异步回调竞态并防 `D0Entry` 重入，`ParseMonitorDescription` 须返回完整常用分辨率表确保 `Monitor Modes ∩ Target Modes` 不裁剪 1366×768/1600×900 等主机屏；
  2. 驱动 INF 必须使用 DeskPeer 专属硬件 ID（`DeskPeerIddDriver`）与专属设备接口 GUID，安全描述符仅授予 `LocalSystem`、`Administrators` 与 UMDF 宿主 `WUDFHost`（`D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;GA;;;UD)`，注意 `UD = S-1-5-84-0-0-0-0-0` 是用户态驱动宿主而非普通用户，严禁授予 `BU`/`AU`/`WD`/`IU`）；提权安装（`deskpeer-service vdd-install`）严禁回退 `os.Getwd()` 或信任任意外部 `--dir`，必须锚定至 `os.Executable()` 同级 `vdd\` 目录，并在导入 `LocalMachine\Root` 前以 `x509.ParseCertificate` 校验主题 CN、有效期且仅含 `CodeSigning` EKU（严禁包含 `ServerAuth`/`ClientAuth`/`Any` 防止 TLS MITM 根证书滥用）；`pnputil` 仅接受 `0`/`259`/`3010` 且解析必须兼容英文、UTF-8 与 CP936/GBK 冒号；
  3. 切入虚拟屏防窥模式（`internal/vdd` + `internal/privacycurtain`）必须满足五道防失联保险：（a）`SwDeviceCreate` 保持 `SWDeviceLifetimeHandle` 并对快速重连时的 `0x800700B7` 重试；（b）`SetDisplayConfig` 先 `SDC_VALIDATE` 且**严禁传 `SDC_SAVE_TO_DATABASE`**；（c）`vddLifecycle` 必须用单调代际号 `gen` + 串行 `opMu` 保护，防止断连 `Disable()` 发生在 `StartPrivacySession()` 在途期间导致断连后主机反而黑屏；（d）退出或熔断先 `RestoreTopology` 再 `adapter.Close()`，若首次恢复失败则在拔除虚拟屏后兜底二次 `RestoreTopology`；（e）若被控机处于锁屏且将执行 `AutoUnlock`，须延后至解锁完成后再调 `SetDisplayConfig`，且切拓扑后给 `curtainBlackFrameGuard` 留 3s 重建宽限期避免误熔断。
- **原因**：Windows 10 2004（Build 19041）以下系统不存在 `WDA_EXCLUDEFROMCAPTURE`，零驱动方案必然使远控端同时黑屏；而社区多数现成 VDD（`Virtual-Display-Driver` 新版、`SudoVDA`）已升至 IddCx 1.4–1.10（Win10 1903/22H2+），`parsec-vdd`/`usbmmidd` 为闭源二进制存在再分发许可风险；上游 `RustDeskIddDriver` 虽为 MS-PL 且 INF 写 `IddCx0102`，但其 `.vcxproj` 写死 `IDDCX_MINIMUM_VERSION_REQUIRED=4` 且 IOCTL 未校验 `BufSize`；同时对抗 CR 排查出 SDDL 误删 `UD`（`WUDFHost` SID）、`IddCxAdapterInitAsync` 回调竞态、`vdd-install --dir`/`os.Getwd()` 根证书注入面、`vddCurtain` 在途 `Disable` 竞态、以及锁屏自动解锁与 `SetDisplayConfig` 并发冲突等阻断级隐患。
- **证据**：2026-12-05 用户确认采用方案 1 并完成全量对抗 CR 与修复。新增跨平台单测与契约守卫：`internal/vdd/vdd_test.go`（OS/架构门禁、IOCTL 编解码、证书 EKU/CN 校验、`pnputil` 退出码与 EN/UTF-8/GBK 解析）、`internal/vdd/vdd_windows_test.go`（Win32 ABI 结构体尺寸）、`internal/privacycurtain/vdd_lifecycle_test.go`（`-race` 覆盖在途 `Disable`、并发 `Enable`、热键回滚与 `Escape`）、`internal/privacycurtain/windows_layout_test.go`、`cmd/deskpeer-agent/host_session_test.go`（CCD 宽限期与锁屏自动解锁延后策略）、`cmd/deskpeer/settings_view_test.go`、`cmd/deskpeer-buildprep/main_test.go` 与 `internal/repoguard/workflow_contract_test.go`（`TestWindowsVirtualDisplayDriverContracts`）。
- **Seen**：1×（2026-12-05）
- **正确做法**：凡涉及 Windows 驱动与显示拓扑变更，必须用 `repoguard` 锁定最低 IddCx 版本、SDDL（保留 `UD`、禁用 `BU/AU/WD`）与无重复宏定义，提权安装严禁信任外部目录或未校 EKU 的根证书，异步硬件开关必须以单调代际号防在途取消竞态，并通过 GitHub Actions `windows-2022` WDK 门禁完成真实 C++ 驱动编译与 `.cat` 签名校验。
### L-045 跨平台 HID 键位表必须覆盖完整小键盘区间，不能只映射主键区

- **规则**：Windows/macOS/Linux 的 HID 键码转换表必须覆盖 `0x53–0x67` 小键盘区间（NumLock/Clear、`/ * - + Enter 1–9 0 . =`），并用表驱动单测逐键锁定；错误信息同时保留 HID code，便于从用户截图直接定位。
- **原因**：Windows 控制端 `ui.KeyCode` 使用 USB HID usage。macOS `hidMacKeycodes` 只包含主键区，锁屏密码框按小键盘数字 1 时 `hidToMacKeycode(0x59)` 返回 false，Agent 直接报 `unsupported macOS key "" or HID code 0x59`，无法完成解锁；同类漏映射会让远端登录/密码输入在特定键盘布局下失效。
- **证据**：2026-12-05 用户截图报错 `Input injection failed: unsupported macOS key "" or HID code 0x59`；`TestMacKeypadMappings` 在旧映射上对 `0x53–0x67` 全部失败，补齐后通过（`go test -count=1 ./internal/input`）。
- **Seen**：1×（2026-12-05）
- **正确做法**：新增/调整键盘后端时，以 USB HID Keyboard/Keypad usage 表为真源，按 MyGo `CodeNumpad*` 常量逐项对照 macOS `kVK_ANSI_Keypad*` / Linux `KEY_KP*`，至少覆盖数字、Enter、四则运算、decimal/equal 与 Clear；测试必须从用户报错的具体 HID code 开始。

### L-046 macOS 锁定/解锁会使 ScreenCaptureKit 会话失效，不能只靠补帧维持锁屏画面

- **规则**：macOS Agent 必须每 250 ms 读取当前 Quartz 会话的 `CGSSessionScreenIsLocked`；锁屏态切换到 `CGDisplayCreateImage` 兼容抓帧（最高 15 fps 新鲜帧），编码器继续按目标 FPS 补帧，解锁后重建 ScreenCaptureKit。`DESKPEER_CAPTURE_BACKEND=sck|avfoundation` 必须保留为人工强制旧路径。
- **原因**：ScreenCaptureKit 的显示流在 macOS 锁定/解锁时可能被系统失效；原有 `rawFramePacer` 只能重复最后一帧，无法让密码框、解锁动画或锁屏状态变化获得新像素，用户看到的就是“FPS 极低/画面冻住”，而解锁后重建采集又突然恢复正常。单纯调编码器 FPS、码率或关键帧不会修复这个问题。
- **证据**：2026-12-05 用户反馈 Windows 控制 Mac 锁屏时 FPS 极低、输入密码解锁后恢复；新增 `TestLockedDarwinCapturePolicy` / `TestLockedDarwinCaptureFPS` 锁定后端选择与 15 fps 上限，`internal/capture` 锁屏采集使用 `CGDisplayCreateImage`，并保留 SCK/AVFoundation 强制覆盖。
- **Seen**：1×（2026-12-05）
- **正确做法**：macOS 锁屏/解锁必须在真机上验证：锁屏后新鲜帧可见、密码点更新、解锁后 SCK 重建、`cgdisplay` 回退失败时不会形成重启风暴；没有 Mac 真机结果时只能声明“代码已实现，待真机验收”，不能宣称锁屏流畅已修复。

### L-047 硬解/软解开关与诊断标签必须由真实解码后端能力驱动，禁止用固定文案冒充“硬件加速”

- **规则**：桌面诊断不得硬编码 `Hardware / Adaptive`；必须显示实际后端（当前桌面端为 `Software (FFmpeg)`）。只有 Android `MediaCodec.isHardwareAccelerated`、iOS `VTIsHardwareDecodeSupported`，或桌面明确枚举并接通硬件解码器时，UI 才可显示“硬解”或提供硬/软切换。编码格式（AV1/VP9/VP8）是否协商与是否硬解是两件事，不能用 codec 支持表推断硬解支持。
- **原因**：用户要求硬/软能力必须真实；旧桌面端固定显示 `Hardware / Adaptive`，但实际 `videoDecoderArgsForCodec` 只走 FFmpeg 软件解码，容易让用户误以为存在硬件解码开关；真正的硬件路径必须能从解码器枚举、实际实现名和回退链得到证据。
- **证据**：2026-12-05 用户指出“软解硬解 是这些编码格式真的支持硬解才能加 不是加个假的开关在那里”；`ui_bridge_session.go` 原硬编码 `Hardware / Adaptive`，已改为 `Software (FFmpeg)`；Android/iOS 路径分别由 `MediaCodec` 硬件枚举与 `VTIsHardwareDecodeSupported` 门控。
- **Seen**：1×（2026-12-05）
- **正确做法**：新增硬解开关前先枚举并实测可用硬件解码器（含 profile/分辨率/色彩格式），无真实实现时只显示实际软件后端或隐藏开关；把 `inbound-rtp.decoderImplementation`、FFmpeg `-decoders` 或平台 VT/MediaCodec 查询作为唯一证据。

### L-048 移动端 N4 用户可见文案必须走本地化通道，禁止在 UI 里硬编码单一语言

- **规则**：Android N4 的文案只能来自 `values/strings.xml` 与 `values-zh/strings.xml`（键必须一一对应）；iOS N4、其共享渲染文件与 `DeskPeerCore` 的中文文案只能写成 `L10n.t/f` 或 `CoreL10n.t/f/key`（中文即键，英文放在 `ios/DeskPeerApp/Resources/en.lproj/Localizable.strings`，格式占位符与键一致；禁止字符串插值进入本地化键，状态比较用 `L10n.matches`）；桌面端 N4（`cmd/deskpeer/ui_n4`）每条 `Translate("...")` 英文键必须在 `cmd/deskpeer/i18n.go` 的 `zhHansMessages` 中有对应中文翻译。
- **原因**：Android 早期按资源做了中英双语，iOS 却完全没有本地化，桌面端 N4 则有 107 条 `Translate(...)` 键遗漏在 `zhHansMessages` 之外导致中文模式回退英文；移动端也缺少与桌面端 `language` 对齐的应用内语言切换。
- **证据**：2026-12-06 全端 N4 国际化审计：Android `values` / `values-zh` 键对齐且 N4 全部使用 `stringResource`；iOS 原无 `.strings` / `NSLocalizedString`；桌面端 N4 缺失 107 条中文翻译。修复后由 `internal/repoguard/mobile_i18n_test.go`（`TestIOSN4UserTextIsLocalized`、`TestAndroidStringsLocaleParity`、`TestAndroidN4HasNoHardcodedChinese`、`TestDesktopN4TranslateKeysInZhHans`）全量守卫。
- **Seen**：1×（2026-12-06）
- **正确做法**：新增文案时同步补齐对应语言表（桌面 `i18n.go`、Android 两份 `strings.xml`、iOS `Localizable.strings`），再写 UI；语言偏好统一用账号字段 `language`（`system` / `zh-Hans` / `en`）；仅遗留的旧版 iOS `Views/*` 暂未本地化，迁移到 N4 时一并纳入守卫范围。

### L-049 本机识别不能只靠静态单文件 `DeviceID` 一次性快照，且桌面控制端与 Agent 必须双向拦截“自己控自己”

- **规则**：桌面端判定本机设备（`isLocalDevice`）不得只依赖启动时一次性读取 `managed-agent-identity.json` 的 `DeviceID`：必须综合活体 `managed-guest-code.json` 的非 `share-*` `TargetID`（及配对 `DeviceCode`）、`managed-agent-identity.json` 与同目录 `agent-identity.json` / Windows `service-agent.json` 配置路径的 `DeviceID` 与 Ed25519+X25519 公钥指纹，并在 `watchGuestShare`（按文件指纹）与 `presence.update` 持续增量同步、遇瞬态读取失败保留既有本机身份且将 `a.selected` 迁离本机；新旧两套桌面 UI（`12t`/`classic` 与 `ui_bridge.go` N4）均须把本机排除出受控设备列表及在线/总数统计；同时，桌面端 `startSessionWithAttempt`、`connectGuestCode`（拨号前校验本机临时码/固定设备码 + 拨号后校验 `result.Target`）以及被控端 `deskpeer-agent` `handleRequest`（校验同机 `identity.json` 控制器 ID 与自身 ID，仅 `DESKPEER_ALLOW_SELF_CONTROL=1` 放行环回测试）必须三层硬拦截本机控本机。
- **原因**：原实现存在四处叠加盲区：（1）`loadLocalAgentState` 只读 `managed-agent-identity.json` 且丢弃公钥、`watchManagedAgentIdentity` 遇到旧非空 `DeviceID` 首轮即早退且仅轮询 20s（短于 Windows `DeskPeerService` 30s `yieldBackoff`）、`presence.update` 命中已有设备时不刷新 `localAgent`、`watchGuestShare` 从不消费活体 `state.TargetID`，一旦本机目标 ID 轮换、由独立/服务 Agent 托管或存在启动竞态，`isLocalDevice` 即返回 `false`；（2）N4 `ui_bridge.go` 的 `filteredN4Devices()` 与 `TotalDeviceCount` 未调 `splitRemoteAndLocal` 过滤本机；（3）`startSessionWithAttempt` 与 `connectGuestCode` 对本机设备与本机远控码均无拦截；（4）控制端与被控端在服务端分属不同 `device_id`，`deskpeer-agent` 原先也未校验来访控制器是否来自同机 `identity.json`，导致桌面端不仅在列表中看到自己在线，还能直接发起 WebRTC 会话自己控制自己。
- **证据**：2026-12-06 用户 Windows（`DESKTOP-P68O8P6`，`v0.0.58`）实机截图反馈“自己看到自己在线，还能自己控制自己”。新建回归测试在基线 `3fa44ef` 全部可证伪 FAIL：`TestIsLocalDeviceRecognizesLiveGuestShareTargetIDAndSiblingIdentities`、`TestN4FilteredDevicesExcludeLocalDevice`、`TestStartSessionBlocksSelfControl`、`TestConnectGuestCodeBlocksLocalCodes`、`TestPresenceUpdateRefreshesLocalAgentAndMovesSelectionOffLocal`、`TestAgentRejectsSelfControlFromSameMachineController`；修复后全部 PASS。
- **Seen**：1×（2026-12-06）
- **正确做法**：本机设备识别始终以加密公钥与运行期活体 `TargetID` 为补充真源（严禁仅凭主机名匹配以免误隐藏同名远端机），在 UI 列表、控制端建连入口、远控码拨号与 Agent `handleRequest` 四层形成闭环拦截，并覆盖 Classic + N4 双前端与 Windows/macOS/Linux 三平台交叉验证。

### L-050 Windows 自动解锁线程严禁只在入口附着一次 `OpenInputDesktop`，`Space`/`SendSAS` 触发 `Default → Winlogon` 切换后必须重新附着且遇 `Access is denied` 须先判锁屏态再重附着

- **规则**：Windows 锁屏自动解锁（`internal/winlock`）不得在 goroutine 入口只调用一次 `OpenInputDesktop` + `SetThreadDesktop` 就贯穿整轮唤醒与键入：（1）在 `WakeDisplay`、`VK_SPACE`、`SendSAS` 之后以及清空输入框/键入前，必须重新探测活动输入桌面并重新 `OpenInputDesktop` + `SetThreadDesktop`（当初始附着在 `Default` 时轮询等待切到 `Winlogon` 并补发兜底 `Space` 防息屏吞键）；（2）任何 `SendInput` 返回 `ERROR_ACCESS_DENIED`（或 `0`）时，**必须先检查 `!IsSessionLocked()`**——若已因 PIN 自动提交或人工解锁切回未锁屏 `Default`，立即成功返回，严禁重新附着到已解锁桌面继续输入密码或回车；若仍处于锁屏态，才强制重附着活动输入桌面并重试（首字符后切桌面则中止本轮由下一轮清框重输，避免半截凭据）；（3）将解锁流程状态机抽离为跨平台 `runUnlockFlow` 以在非 Windows 主机和 CI 上执行可证伪回归测试。
- **原因**：Windows 10/11 锁屏后 `WTSSessionInfoEx` 已报告锁屏（`IsSessionLocked() == true`），但唤醒前 `OpenInputDesktop` 常仍返回 `Default`（如 `LockApp` 锁屏幕布期）；旧实现只在入口附着一次 `Default`，随后发送 `VK_SPACE`（或 `SendSAS`）把活动输入桌面从 `Default` 切换到了 `Winlogon`（`LogonUI` 密码/PIN 框），而解锁线程仍绑在旧 `Default` 句柄上，导致清空框的 `Access is denied` 被 `_ =` 静默吞掉、紧接着键入首字符直接报 `SendInput keydown: Access is denied.` 并立刻中止解锁。
- **证据**：2026-12-06 用户 `DESKTOP-P68O8P6`（`v0.0.58`，`NT AUTHORITY\SYSTEM`）实测 `service-agent.log` 精确记录：`09:49:12.271 attached to lock desktop desktop=Default` → `09:49:13.832 typing unlock credential` → `09:49:13.832 trusted auto-unlock failed err="SendInput keydown: Access is denied."` → `09:49:13.977 video encoder started desktop=Winlogon`。新增跨平台单测 `internal/winlock/unlock_runner_test.go`（8 项：基线单次附着下 5 项复现失败，引入 `runUnlockFlow` 动态重附着与解锁态防护后全量通过；Windows 实机待下次发版/打包验证）。
- **Seen**：1×（2026-12-06）
- **正确做法**：凡跨 `Default ↔ Winlogon` 桌面切换的输入/解锁逻辑，均把桌面重附着内建到状态机每一阶段及 `ERROR_ACCESS_DENIED` 恢复路径，并以 `!IsSessionLocked()` 作为防止凭据/回车泄漏到已解锁用户桌面的硬护栏。

### L-051 远程 Agent CLI 子进程严禁在 `cmd.StdoutPipe()` 未读完前并发 `Wait()`，Windows `LocalSystem` 探测/执行、npm `.cmd` 垫片与 ConPTY 句柄关闭必须全程零 Shell、零提权、零 TOCTOU

- **规则**：
  1. 凡流式读取子进程 `stdout`/`stderr` 且另起回收协程调用 `cmd.Wait()` 的 Go 代码（`internal/agentcli/runner_unix.go`、`runner_windows.go`），**禁止**使用 `cmd.StdoutPipe()`/`cmd.StderrPipe()`——必须改用显式 `os.Pipe()` 并将写端赋给 `cmd.Stdout`/`cmd.Stderr`，`cmd.Start()` 成功后在父进程立即关闭写端，确保 `cmd.Wait()` 永不提前关闭读端 FD；
  2. Windows 下 `winlock.IsRunningAsSystem()` 为真时，**连 `--version` 版本探测也不得**直接用当前 `NT AUTHORITY\SYSTEM` 令牌执行用户可写目录中的二进制（必须经活动控制台用户令牌 `CreateProcessAsUser` + Job Object 执行，无控制台会话则跳过）；解析 npm `.cmd`/`.bat` 垫片严禁使用 `cmd /c`，必须通过 `ResolveWindowsNpmShim` 校验并解包为 PE `node.exe` + 经 `EvalSymlinks` 锚定在垫片目录树内的 `.js/.mjs/.cjs` 入口；
  3. 向 CLI（如 `codex`、`claude`）传递不可信的位置 `prompt` 参数前，必须显式插入 `"--"` 选项终止符，阻断以 `-` 开头的 prompt（如 `--dangerously-skip-permissions`）被解析为命令选项；
  4. Windows ConPTY（`internal/terminal/pty_windows.go`）在 `job == 0` 的兜底清理路径中调用 `windows.TerminateProcess(c.proc, 1)` 时，必须持有 `c.mu` 以防回收协程的 `markExited()` 并发清零并 `CloseHandle(proc)` 引发句柄复用 TOCTOU。
- **原因**：（1）Go 标准库 `(*exec.Cmd).StdoutPipe` 约定 `Wait()` 会在子进程退出时立即关闭读端管道，高负载下快速退出的 CLI 会被并发 `reap()` 截断末尾输出与 `turn_done`；（2）`DeskPeerService` 以 `LocalSystem` 扫描 `%APPDATA%\npm` 与用户策略 JSON 时若直接 `exec.Command(binPath, "--version")` 会形成本地提权面，且 Win32 `CreateProcess`/`CreateProcessAsUser` 直接启动 `.cmd` 报 `ERROR_BAD_EXE_FORMAT`；（3）Clap/Commander 均会将裸位置参数中的 `--flag` 识别为选项；（4）释放 `c.mu` 后再调 `TerminateProcess(proc, 1)` 与 `markExited()` 内的 `CloseHandle(proc)` 构成竞态窗口。
- **证据**：2026-12-06 远程 Agent CLI 实施与对抗审计实测：`VERIFY_REMOTE_LINUX=0 bash tools/verify-local.sh --all` 下 `TestAgentOnlySessionRejectsVideoInputAndFreeShell` 因 `StdoutPipe` 并发 `Wait()` 截断 `turn_done` 超时失败，改用 `os.Pipe()` 后 30 轮高吞吐速退压测 `TestAgentRunnerRapidExitNeverTruncatesStdout` 与 5/5 WebRTC 环回全部零截断通过；同步补齐 `TestProbeBinaryVersionNeverExecutesAsSystem`、`TestAdaptersBlockPromptOptionInjection`、`TestResolveWindowsNpmShimValidAndLaunchTarget` / `RejectsUnsafeBatchFiles` 并修复 `conptyState.terminateAndClose` 锁保护。
- **Seen**：1×（2026-12-06）
- **正确做法**：带异步 reaper 的流式子进程一律用显式 `os.Pipe()`；面向提权服务（`LocalSystem`）的所有二进制探测与启动统一走用户令牌封装并零 `sh -c`/`cmd /c`；所有外部可控位置参数一律前置 `--`；Win32 进程句柄的终止与关闭必须受同一把互斥锁串行保护。

### L-052 信令服务端改写 `session.request` 必须保留未知 JSON 字段，且 Windows ConPTY 提权边界与 `HDESK` 句柄必须显式模拟与回切释放

- **规则**：
  1. `deskpeer-server` 在 `prepareAndValidateSessionRequest` 中改写服务端鉴权字段（`controller_*`）时，**禁止**先反序列化到固定结构体 `protocol.SessionRequestPayload` 再整体 `json.Marshal` 回写 `env.Payload`——必须基于 `map[string]json.RawMessage` 原样保留所有既有与未来扩展字段（如 `session_kind`），并在覆写/删除 `controller_*` 时做大小写不敏感清理以防 `encoding/json` 混大小写伪造；同时仍须遵守 `L-012` 在客户端发版前优先部署新版 `deskpeer-server`；
  2. Windows `internal/terminal.Start` 在 `winlock.IsRunningAsSystem() && opts.Token == 0` 时必须 fail-closed 返回 `ErrSystemTerminalDenied`（杜绝无用户令牌时直接以 `NT AUTHORITY\SYSTEM` 启动交互式 Shell）；传入用户 `opts.Token != 0` 时，必须锁定 OS 线程（`runtime.LockOSThread`）并在 `ImpersonateLoggedOnUser(opts.Token)` 下执行 `CreatePipe` 与 `CreatePseudoConsole`（随后 `RevertToSelf` 再调用 `CreateProcessAsUser`，并显式设置 `StartupInfo.Desktop = "winsta0\\default"`），确保管道 DACL 与 `conhost.exe` 归属交互用户而非 `SYSTEM`；
  3. Windows 锁屏解锁线程（`internal/winlock/winlock_windows.go`）在首次调用 `SetThreadDesktop` 前必须保存 `GetThreadDesktop(windows.GetCurrentThreadId())`，退出清理 `ops.Close()` 时先切回原桌面再 `CloseDesktop(o.hDesk)`（若仍返回 `ERROR_BUSY` 则在线程退出后延迟重试关闭），防止每次自动解锁泄漏一个 `HDESK` 句柄。
- **原因**：（1）类型化结构体二次序列化会静默丢弃旧版服务端不认识的协议字段，使 `session_kind="agent"` 被降级为完整桌面会话且绕过 `agent-cli-policy.json`；（2）在 `LocalSystem` 线程上下文调用 `CreatePipe(nil)`/`CreatePseudoConsole` 会以 `SYSTEM` 身份启动 `conhost.exe` 并附着给非特权子进程，构成权限边界穿透或跨完整性 `ERROR_ACCESS_DENIED`；（3）Win32 `CloseDesktop` 对当前线程仍附着的桌面返回 `ERROR_BUSY (170)`，忽略错误会持续泄漏进程句柄表。
- **证据**：2026-12-06 独立对抗代码审查（CR #33 P0-2 / P0-3 / P2-10）直接定位 `internal/server/ws.go:297`、`internal/terminal/pty_windows.go:89-106` 与 `internal/winlock/winlock_windows.go:406-411`；新增可证伪单测 `TestPrepareAndValidateSessionRequestPreservesUnknownFieldsAndStripsSpoofedCaseVariants`、`TestBuildWindowsEnvBlockUppercaseOrdinalSortAndDoubleNul` 并通过全量 `-race` 与 Windows/Linux 交叉 `go vet` / `go test -c` 验证。
- **Seen**：1×（2026-12-06）
- **正确做法**：凡信令中继/网关层对 JSON payload 做字段注入或脱敏，一律用 `map[string]json.RawMessage` 局部 patch + 大小写折叠防伪造；凡 `LocalSystem` 服务代用户创建内核对象/ConPTY，先 `LockOSThread` + `ImpersonateLoggedOnUser` 再 `RevertToSelf`；凡调用 `SetThreadDesktop` 的线程，清理前先恢复原桌面句柄再 `CloseDesktop`。

### L-053 Windows 剪贴板读取必须图像优先于 `CF_HDROP`，严禁后台自动上传剪贴板文件，且控制端外发剪贴板须严格受会话窗口焦点与开关门控

- **规则**：
  1. Windows `internal/clipboard` 读取剪贴板时，必须严格按 `PNG` → `CF_DIBV5`（`17`，纯 Go `decodeDIBToPNG` 转码）→ `CF_DIB`（`8`，纯 Go `decodeDIBToPNG` 转码）→ `CF_HDROP`（`15`）→ `CF_UNICODETEXT`（`13`）顺序读取；**只要剪贴板宣告了任意图像格式（`PNG`/`CF_DIBV5`/`CF_DIB`），即使图像读取失败、损坏或超限，也绝不允许穿透回退到 `CF_HDROP`**，且 `decodeDIBToPNG` 须校验维度/像素上限并把全零 alpha 的 32-bit BGRX 提升为不透明 `0xFF`；
  2. 禁止控制端与被控端在后台轮询中自动上传 `clipboard.KindFiles`（文件传输须通过显式拖拽/文件按钮触发）：`protocol.AllPermissions()` 与 `DefaultAttendedPermissions()` 保持 `ClipboardFiles` JSON 字段兼容（`L-012`）但默认 `false`；被控端在 `!clipboard.SupportsFiles()` 平台（macOS/Linux）一律强制 `ClipboardFiles = false`；`filetransfer.Receiver` 默认 fail-closed 拒绝 `PurposeClipboard` 清单返回 `ErrClipboardFilesDisabled`，并通过有界 FIFO `rejectedClipboard`（上限 256）记录被拒 `manifest.ID`，使旧版对端流水线续发的 `chunk`/`complete`/`cancel` 帧同样静默返回 `ErrClipboardFilesDisabled` 而非报错 `unknown file id`、不写盘、不发 `ControlError`，且对 `PurposeClipboard` 永不发送 `ControlFileProgress` 触发普通文件传输提示；
  3. 桌面控制端（`cmd/deskpeer/session_clipboard.go`）本地到远端剪贴板轮询必须在调用 `ChangeCount()`/`Read()` **之前**同时满足 `!isAgentMode && perms.Clipboard && clipboardSyncEnabled && sessionWinFocused`；窗口未聚焦时不读取、不推进变更计数、不外发，用户切回 DeskPeer 会话窗口触发 `onSessionWindowFocus()` 时调用 `wakeClipboardSync()` 立即同步最新文本/PNG；N4 工具栏 `ToggleClipboardSync` 必须经 `ui_bridge_session.go` 接通 `setClipboardSyncEnabled(on)`，关闭时同时暂停双向同步、取消残留剪贴板文件传输并发送 `ControlClipboardState`。
- **原因**：（1）PixPin、Snipaste、微信等 Windows 截图工具在 `Ctrl+C` 时会同时写入 `CF_DIB`/`CF_DIBV5` 与指向临时 `.jpg` 文件的 `CF_HDROP`；旧版 `clipboard_windows.go` 既把 `CF_HDROP` 排在图像前又不支持 `CF_DIB`/`CF_DIBV5`，导致截图被当成文件自动上传；（2）旧版默认开启 `ClipboardFiles: true` 且 `controllerSession.clipboardLoop()` 不检查窗口焦点，在被控端（尤其不写回文件剪贴板的 macOS）静默把临时 `.jpg` 落盘到下载目录并触发误导性的 `File sent` 提示；同时若 `Receiver` 只拒绝 `manifest` 而不记录 ID，旧端流水线发出的后续 `chunk`/`complete` 会触发 `unknown file id` 红框告警；（3）N4 工具栏“剪贴板同步”开关原先未接通 `ToggleClipboardSync`，无法双向暂停。
- **证据**：2026-12-06 用户实测 Windows 控制 Mac 时在本地用 PixPin 截图 `Ctrl+C`（未聚焦 DeskPeer 会话窗），竟触发文件传输把 `.jpg` 传到 Mac 并提示发送成功。新增可证伪回归测试全量覆盖：`internal/clipboard/dib_test.go`（DIB v1/v4/v5 24/32-bit `BI_RGB`/`BI_BITFIELDS`/BGRX/17 项畸形载荷、`PNG+HDROP`/`DIB+HDROP`/`badPNG+HDROP` 优先级、`SupportsFilesForOS`）、`internal/protocol/permissions_test.go`（`TestPermissionsDefaultsAndNormalization`）、`internal/filetransfer/filetransfer_test.go`（`TestReceiverRejectsClipboardFilesByDefaultAndWritesNoFiles` 含流水线 `chunk`/`complete`）、`cmd/deskpeer-agent/clipboard_policy_test.go`（`TestClipboardLoopNeverAutoUploadsKindFiles`、`TestControlClipboardStateDisableStopsSyncAndCancelsActiveTransfer`、`TestHandleFileRejectsClipboardPurposeFailClosedWithoutErrorOrProgress`、`TestHandleFileClipboardPurposeNeverEmitsControlFileProgressEvenIfOptedIn`、`TestHostPermissionsHygieneClipboardFiles`）、`cmd/deskpeer/session_clipboard_test.go`（`TestClipboardLoopNeverSendsKindFilesFocusedOrUnfocused`、`TestClipboardLoopFocusGatedAndWakesImmediatelyOnFocus`、`TestClipboardSyncTogglePausesBothDirectionsAndEmitsControl`、`TestBuildN4SessionClipboardSyncToggleBridge`、`TestHandleFileSilentlyIgnoresClipboardFilesDisabledAndAllowsNormalFiles`、`TestHostApprovalModalOmitsObsoleteFileClipboardToggle`）。
- **Seen**：1×（2026-12-06）
- **正确做法**：凡跨端剪贴板支持多种格式，始终把内存图像格式置于文件路径格式之前且禁止图像失败回退文件；后台轮询绝不静默上传本地文件系统路径；控制端外发剪贴板一律受窗口焦点与用户双向开关双重门控；协议拒绝流式清单时同步维护有界拒绝 ID 表以优雅吸收旧端流水线续帧。

### L-054 远程 Agent CLI 探测必须扩展 GUI 最小 `PATH` 并跳过坏二进制，宿主审批必须透传 `SessionKind`，跨端 PTY 生命周期须保序防陈旧帧，目录选择器必须覆盖空工作区态

- **规则**：
  1. `internal/agentcli` 探测与执行本机 CLI 时不得只依赖 GUI / 服务进程的最小 `PATH`（macOS LaunchServices 仅 `/usr/bin:/bin`），必须显式扩展常见包管理/版本管理目录（Homebrew、nvm 语义化排序、fnm/volta/asdf/mise、npm/pnpm/bun、`~/.local/bin`、Windows AppData/ProgramFiles 等）并注入扩展 `PATH`；命中损坏/不可执行二进制时必须标记不可用并继续回退后续可用候选，不得因第一个路径探测失败即短路；
  2. `hostsession.ApprovalState`（及 `hostsession.State`）必须持久化并透传 `SessionKind`（`"desktop"` / `"agent"`）：Agent CLI 审批路径必须对 `ViewOnly` 决策 fail-closed（禁止将只读决策降级/升级为完整桌面或静默放行），且桌面端宿主审批弹窗与悬浮控制条须按 `SessionKind` 严格隔离，不得泄漏屏幕、只读、信任免审批、暂停或隐私黑屏等桌面专属控件；
  3. 跨端（Go `deskpeer-agent`、Desktop、Android、iOS）`pty_close` / `pty_open` / `pty_resize` 必须按单会话串行顺序处理并绑定 `RequestID` 世代：丢弃不属于当前 `ptyActiveRequestID` 的陈旧 `pty_output`/`pty_exit` 帧，且非 PTY 来源的无 `run_id` 错误（如 `add_root`/`list_dirs` 的 `invalid_workspace`）不得拆除健康运行中的 PTY；
  4. 新旧两套桌面 UI（Legacy `session_agent_view.go` 与 N4 `ui_n4/session/`）的目录选择器与会话主视图均必须显式渲染空工作区引导态（含已发现工作区列表与受信任机主 `add_root` 入口），禁止在零授权目录时呈空白列表。
- **原因**：（1）GUI 启动的桌面端与系统服务缺少交互式 Shell 的 `PATH`，导致已安装的 `claude`/`codex` 等 CLI 探测漏检，且坏垫片或残留坏文件排在前面时会遮蔽后方健康二进制；（2）`hostsession.ApprovalState` 原先丢失 `SessionKind`，被控端弹窗与 `approval.go` 无法区分 Agent CLI 与桌面会话，存在 `ViewOnly` 误放行与桌面权限控件外泄风险；（3）`pty_close` 与紧随的 `pty_open`/`pty_resize` 在并发 goroutine/协程下易乱序，且旧世代输出或非 PTY 报错会污染/误拆新 PTY；（4）Legacy 目录选择器缺少零工作区空态导致首次使用时用户不知如何授权目录。
- **证据**：2026-12-06 `v0.0.60` 远程 Agent CLI 全端专项审计与加固 PR（覆盖 `internal/agentcli`、`internal/hostsession`、`cmd/deskpeer-agent`、Desktop Classic/N4、Android 与 iOS），配套回归测试覆盖：`TestExtraSearchDirsUnixNVMSemverAndWindows`、`TestDetectBuiltInMarksBrokenBinaryUnavailableAndFallsThroughToWorkingCandidate`、`TestSessionKindRoundTripAndHelpers`、`TestAttendedAgentRejectsViewOnlyPrompterDecision`、`TestResolveAddRootHomeLocalSystemFailClosed`、`TestAgentPtyCloseThenOpenAndOpenThenResizeOrdering`、`TestAgentEmptyWorkspaceBannersModalErrorAndStaleCwdReset`、`TestAgentStep2PtyOpenForwardsModeAndDropsStalePtyOutput`、`TestAgentCLIHostApprovalAndOverlayIsolation` 及 Android `AgentSessionControllerTest` / iOS `DeskPeerCoreTests`（`DeskPeerCoreVerify`）。
- **Seen**：1×（2026-12-06）
- **正确做法**：凡 GUI/服务态调用外部 CLI，统一通过 `discovery_paths.go` 扩展 `PATH` 并在探测失败时回退下一候选；跨进程 IPC 状态结构（`hostsession`）完整承载 `SessionKind` 并在服务端与 UI 双层隔离；PTY 控制帧采用单队列串行化 + `RequestID` 世代匹配；双套前端所有列表/弹窗同步设计零数据空态与可恢复错误态。

### L-055 Windows 桌面端必须持续自愈交接给 `DeskPeerService`，锁屏输入须区分安全桌面与 UIPI 并支持桌面切换自动重附着，DXGI 瞬态失权严禁回退 `gdigrab`

- **规则**：
  1. Windows 桌面端（`cmd/deskpeer`）在已登录态（`a.user.ID != ""`）绝不能在启动期一次 `isWindowsServiceRunning()==false`（如覆盖升级后 `START_PENDING`）或 `syncWindowsServiceConfig` 瞬态失败后就永久滞留在用户态兜底 `managed-agent.exe`：必须在健康巡检（每 30 秒，托盘隐藏态同样执行）、远控会话结束转空闲、`syncWindowsServiceSession` 与 `syncWindowsServiceConfigIfRunning` 中持续校验——只要无活跃入站会话（`!a.hostSessionActive`）且 `DeskPeerService` 已就绪，若存在运行中的用户态托管进程或 `service-agent.json` 仍残留 `DESKPEER_SHARE_ONLY=1` / 非 `DESKPEER_REPLACE_LOCK_MODE=force`，即自动把最新会话（经 `shouldOverwriteServiceSession` 保护，严禁用较旧 `session.json` 覆盖服务已轮换的新 `service-session.json`）与账号态配置写回 `service-agent.json`（保留原文件 DACL + 5 次原子重命名重试，同时 `deskpeer-service` 监听配置变更同步复愈 DACL）并停止用户态子进程完成交接；
  2. 非 `LocalSystem` 已登录用户态 `deskpeer-agent` 必须同样监听 `.yield` 协作让锁（`LocalSystem` 自身禁止响应用户目录 `.yield` 防非提权驱逐），确保 `DeskPeerService` 接管时以退出码 `3` 优雅退场而不触发用户态重启循环；
  3. `internal/input/input_windows.go` 处理 `SendInput` `ERROR_ACCESS_DENIED` 时必须先探测 `OpenInputDesktop` 区分安全桌面（`ErrSecureDesktopBlocked`）与管理员前台窗（`ErrPrivilegeBlocked` UIPI），且当 `LocalSystem` 在缓存窗口内遇 `Default ↔ Winlogon` 切屏失败时立即强制重附着活动输入桌面并重试一次；被控端与桌面/Android/iOS 三端统一使用独立协议错误码 `input_secure_desktop_required`（同时保留对旧版 `input_privilege_required` + `"lock screen"` 文本回退），避免锁屏界面误报“管理员窗口 UIPI”；
  4. `internal/capture/dxgi_policy.go` 须将 `AcquireNextFrame` 切屏期返回的 `DXGI_ERROR_INVALID_CALL`（`0x887A0001`）归类为瞬态 `ErrDXGIAccessLost`；`video_capture_dxgi_windows.go` 在 `StartDXGIDisplayStream` 返回 `ErrDXGIAccessLost` 时严禁回退 `gdigrab`（否则既会误杀隐私黑屏又触发 `gdigrab Failed to capture image (error 5)` 重启风暴），而是直接透传 `errVideoCaptureTransient`；且锁屏态首帧超时不得永久置位 `disableNativeCapture`。
- **原因**：用户实机 `DESKTOP-P68O8P6`（`v0.0.60`）上 `DeskPeerService` 虽为 `RUNNING`（`LocalSystem`、Owner SID 与活动会话 3 完全匹配、`unlock-cred.bin` 与 `service-session.json` 均在位），但 `C:\ProgramData\DeskPeer\service-agent.json` 卡在 `"DESKPEER_SHARE_ONLY": "1"` + `"DESKPEER_REPLACE_LOCK_MODE": ""`，同时用户态 `managed-agent.exe`（PID `29088`）长期占锁；`DeskPeerService` 每 30 秒以 `shareOnly` 启动即遇占锁返回 `exit_code=3` 退避，而桌面端永不再同步配置或停掉用户态子进程，形成永久死锁。结果导致：（1）自动解锁被跳过（`agent is not running as DeskPeer System Service`）；（2）切到 `Winlogon` 后 `AcquireNextFrame` 报 `0x887a0001`、重启 DXGI 遇 `OpenInputDesktop access denied` 被吞并回退 `gdigrab`，既误关隐私黑屏又循环 `gdigrab error 5` 黑屏；（3）手机在锁屏界面一操作就被 `input_windows.go:650` 误归类为 UIPI `input_privilege_required` 持续报错。
- **证据**：2026-12-06 用户 `DESKTOP-P68O8P6` 两轮 PowerShell（含管理员）实机取证日志：`service.log` / `service-agent.log` 每 30 秒 `share agent already running for identity; exiting` + `exit_code=3`、`service-agent.json` 实存 `"DESKPEER_SHARE_ONLY": "1"`、`managed-agent.log` `17:59:14.480 auto-unlock skipped` / `17:59:18.030 AcquireNextFrame failed: 0x887a0001` / `17:59:18.180 falling back to gdigrab` / `17:59:18.191 auto-disabled privacy curtain` / `17:59:18.664 SendInput blocked by Windows UIPI`。新增全端回归单测：`cmd/deskpeer/managed_agent_service_policy_test.go`（`DESKPEER_REPLACE_LOCK_MODE=force` 判定、`TestShouldOverwriteServiceSessionAndSelectNewerSession`）、`cmd/deskpeer/managed_agent_test.go`（`TestReconcileWindowsServiceAgentHandsOffRunningUserAgentWhenIdle`、`TestReconcileWindowsServiceAgentSkipsWhileHostSessionActive`、`TestReconcileWindowsServiceAgentRepairsStaleShareOnlyConfigWithoutUserAgent`）、`cmd/deskpeer-service/runner_test.go`（`TestSessionRunnerHealsDACLOnConfigChange`）、`cmd/deskpeer-agent/instance_lock_test.go`（`TestShouldWatchInstanceLockYieldProtectsLocalSystem`）、`internal/input/sas_policy_test.go`（`TestClassifySendInputAccessDeniedAndDesktopSwitchRetry`）、`internal/capture/select_test.go`（`AcquireNextFrame 0x887A0001`）、`cmd/deskpeer-agent/video_failure_test.go`（`TestClassifyInputErrorSeparatesSecureDesktopFromUIPI`、`TestDXGIStartTransientErrorDoesNotFallBackToGdigrab`）、`cmd/deskpeer/session_input_test.go`、Android `RemoteErrorTextTest` 与 iOS `DeskPeerCoreTests` / `DeskPeerCoreVerify`。
- **Seen**：1×（2026-12-06）
- **正确做法**：所有提权服务交接必须做成幂等可自愈的状态收敛（而非一次性启动判定），同时用时间戳守卫防止旧会话反向覆盖服务轮换令牌；安全桌面与 UIPI 在输入检测、协议码与三端本地化全程分离；DXGI 瞬态桌面切换错误直接进入退避等待而非降级 `gdigrab`。

### L-056 `LocalSystem` 宿主机读写必须模拟配对用户令牌且剥离 `DESKPEER_*` 子进程环境，MyGo PTY 禁止子文本抢焦点，多 Shell 切换须以白名单与 `request_id` 隔离

- **规则**：
  1. Windows `DeskPeerService`（`NT AUTHORITY\SYSTEM`）不仅在启动子进程时必须降权，**进程内所有代表用户执行的路径检查与文件读写**（`agentcli.SavePolicy`/`RecordHistory`/`ValidateWorkspaceDir`/`ListSubdirs`/`resolveAddRootDir`/`scanNativeHome` 与 `hostsession.SavePolicy`）也必须通过 `winlock.WithActiveConsoleUserFS`（`LockOSThread` + `ImpersonateLoggedOnUser` + `RevertToSelf`）并经 `RejectReparsePointPath` 拦截 NTFS Junction；同时获取控制台用户令牌与家目录前必须校验活动控制台用户 SID 等于 SCM 注册的可信 `OwnerSID`（防多用户快速切换提权），且所有子进程（Agent CLI 与远程 Shell PTY）必须经 `terminal.SanitizeChildEnv` 剥离全部 `DESKPEER_*`（含 `DESKPEER_PASSWORD`）、`CLAUDECODE` 与 `CLAUDE_CODE_ENTRYPOINT`；
  2. Windows 路径匹配与入库必须先经 `stripWindowsVerbatimPrefix` 规整 Rust/Codex 写入的 `\\?\C:\...` 与 `\\?\UNC\...` 扩展长度前缀，且 `AddAllowedRoot` 必须校验并保存 `filepath.EvalSymlinks` 解析后的规范实路径（禁止存未解析软链接以防改指向 `/` 越权）；宿主机设置页每次打开、重扫与修改前必须先重读磁盘 `agent-cli-policy.json`，禁止用旧内存覆盖抹掉远端 `add_root` 授权目录；
  3. MyGo 桌面端 PTY / 远程 Shell 输出区禁止在可聚焦容器内的子 `ui.Text` 上设置 `.Selectable()`（会抢走焦点致直接键盘/IME/快捷键全失效，应由工具栏「复制」提供复制并由外层 `HandleInput` 在 `InputPointerDown` 聚焦），必须处理 `ui.InputCompose`（避免 macOS 每字取消输入法组合）并对 `Option+<key>` 后继 `InputText` 做去重、支持 `Ctrl+Shift+V` / `Shift+Tab` / `Alt+Backspace` / 修饰方向键与 DECCKM；移动端 `TerminalScreen` 必须实现 CJK/Emoji 双宽与零宽组合字符宽度，`clear()` 保留 `inAltScreen` 仅清当前屏（与 `reset()` 分离），且桌面/Android/iOS 非致命 PTY 错误（`pty_backpressure`/`pty_resize_failed`）不得冻结活 PTY；
  4. 远程 Shell 模式（`session_kind = "shell"`、`ShellOnlyPermissions()`）支持同账号直连与外部访客（外部访客必经宿主机显式人工确认、`ViewOnly` fail-closed 且 `can_manage_shells = false` 不可改写宿主机 `default_shell`）；宿主机按平台自动探测白名单 Shell（Windows 含 PowerShell 7 `pwsh`、Windows PowerShell、CMD、Git Bash、WSL；macOS/Linux 含 zsh/bash/fish/sh）并持久化 `hostsession.Policy.DefaultShell`，切换 Shell 严禁接受任意路径参数，必须按白名单 ID 解析并通过 `request_id` 世代过滤丢弃旧 Shell 残帧。
- **原因**：第二轮全端对抗 CR 在 Agent CLI 与 PTY 中集中暴露 20 项阻断级隐患（`LocalSystem` 进程内以 SYSTEM 写 `%APPDATA%` 与跨用户令牌提权、`DESKPEER_PASSWORD` 随 `os.Environ()` 泄漏、Windows Codex `\\?\` 卷名失配、Chat↔PTY 竞态与失败 `run` 孤儿 PTY、MyGo `.Selectable()` 抢焦点与 macOS `InputCompose` 被拒、非致命 PTY 错误冻结活终端、TURN 重试传 `attempt=0` 破坏无人值守 PIN、设置页覆盖远端 `add_root`、Android 断链未收尾 `activeRunId` / 切 TURN 丢会话 / 访客页漏隐藏 PIN、iOS `clear()` 退备选屏 / 缺 `activeRunId` 过滤 / 后台恢复不查 `agentChannel` 等）；同时用户新增跨平台多 Shell 远程终端与默认 Shell 选择需求。
- **证据**：2026-12-06 第二轮 3 路全端对抗 CR 与统一实现 PR（覆盖 `internal/{protocol,terminal,agentcli,hostsession,winlock}`、`cmd/{deskpeer-service,deskpeer-agent,deskpeer}`、`android/`、`ios/`），新增并通过全套回归单测：`internal/agentcli/cr_v2_test.go`、`internal/terminal/shells_test.go`、`internal/terminal/terminal_test.go`、`cmd/deskpeer-agent/agent_cli_cr_v2_test.go`、`cmd/deskpeer-agent/remote_shell_test.go`、`cmd/deskpeer/agent_cli_cr2_test.go`、`cmd/deskpeer/remote_shell_desktop_test.go`、Android `AgentSessionControllerTest` / `AgentStreamReducerTest` / `TerminalScreenTest` / `TerminalSessionControllerTest`（223/223）与 iOS `DeskPeerCoreTests` / `DeskPeerCoreVerify`，并全量通过 `bash tools/verify-local.sh --all`（含远程 Linux Docker 实测）与 `-race`。
- **Seen**：1×（2026-12-06）
- **正确做法**：所有提权服务的“进程内 FS 操作 + 子进程启动”同步落实模拟令牌、重解析点拒绝、OwnerSID 绑定与子进程环境白名单剥离；三端终端引擎共享双宽 VT、焦点/IME 规范与 `request_id` 世代隔离，任何涉及宿主机磁盘策略的设置页一律采用“先重读再合并落盘”。

### L-057 macOS 锁屏 1 FPS 与日常远控 FPS/清晰度抖动的五大根因：App Nap/同步抓屏、SVT-AV1/VP9 码控超调、无状态发包击穿 `coturn` 令牌桶、ABR 15 秒锯齿振荡与 4:4:4 解码开销

- **规则**：
  1. **macOS 锁屏防休眠与异步 YUV420P 采集**：`DeskPeerAgent.app` `Info.plist` 必须声明 `NSAppSleepDisabled=true`；`internal/capture/wake_darwin.go` 远程会话期间必须同时持有 `PreventUserIdleDisplaySleep` + `PreventUserIdleSystemSleep` + `NSProcessInfo` `NSActivityUserInitiated | NSActivityLatencyCritical` 并在会话结束释放（同时修正 `IOPMAssertionDeclareUserActivity` 句柄泄漏），`host_session.go` 在桌面会话启动时主动 `capture.WakeDisplay()` 唤醒息屏；`LockedDisplayStream` 必须在后台独立协程双缓冲抓取并经 Accelerate `vImage` 转为 BT.709 `yuv420p`（3.1 MB vs BGRA 8.3 MB，省去 FFmpeg `swscale`），`ReadFrame` 永不阻塞在慢速 `CGDisplayCreateImage` 上，且 `pumpDarwinFrames`（覆盖 `sck` 与 `cgdisplay`）统一走三缓冲 `asyncRawPipeWriter`，锁屏新鲜帧上限提升至 30 fps；
  2. **严格编码码控（禁止在实时 WebRTC 路径对 `libvpx-vp9`/`libvpx` 启用 `-crf` CQ 模式，SVT-AV1 必须配 VBV 约束）**：`libvpx-vp9`/`libvpx` 必须使用严格 `VPX_CBR`（`-minrate == -maxrate == -b:v`、移除 `-crf`、`-overshoot-pct 5`、`-max-intra-rate 120/160`、`qmin 6/8/10`）；`libsvtav1` 必须附带实测有效的 VBV 参数 `buf-sz=500:buf-initial-sz=250:buf-optimal-sz=350:undershoot-pct=95:overshoot-pct=5`（注意 SVT-AV1 v4.3.0 参数名无多余连字符且低延迟模式忽略 `mbr`）；GOP 收紧至 2 秒（上限 180 帧）以缩短丢包黑屏恢复时间；对 `≤ 4 Mbps` 窄带中继自动码率降至节点上限的 75%（4M/3.2M 节点 `2.4M`，3M/2.4M 节点 `1.8M`）；
  3. **跨帧有状态漏桶线上整形**：RTP 发送必须使用跨帧保持赤字的漏桶整形器 `rtpStreamPacer`（计入 `rtpWireOverheadBytes = 56` B 封装头），窄带 TURN 严格限制连续线上速率 `<= min(relayCapBps*94/100, targetBps*118/100)` 且仅允许 2 包突发，杜绝无状态逐帧整形在 `≤ 4` 包帧上跳过整形与跨帧重叠导致击穿 `coturn max-bps=400000`（3.2 Mbps）令牌桶；
  4. **ABR 拥塞天花板记忆与 4:4:4 编码速度权重**：RTCP 丢包降档或高码率 PLI 风暴减半后必须在 `liveSession` 记录拥塞天花板（`congestedScale * 85%`），抑制 `< 8%` 微幅回升触发的无意义 FFmpeg 重启，仅在持续 90 秒无拥塞后按 `+10%` 向上探测，并在用户手动改码率或 P2P↔TURN 切换时重置天花板；`autoEncoderSpeedForChroma` 对 4:4:4 像素率按 ×2 加权（Apple Silicon 1080p60 4:4:4 自动选 `balanced`/`cpu-used 8` 约 84 fps 而非卡在 `cpu-used 7` 65 fps 边缘），并允许 `dxgi`/`sck`/`cgdisplay` 恒定流上的 `libvpx-vp9`/`libvpx` 参与运行时吞吐降档；
  5. **桌面控制端低延迟解码与 4:4:4 并行转换**：硬解固定 `-threads 1` 避免 `d3d11va`/`videotoolbox` 多 GPU 表面排队延迟，VP9/VP8 软解追加 `-thread_type slice`；`chroma444` 流自动绕过 4:2:0 硬解路径（避免 `hwdownload,format=nv12` 崩溃重连或降采样破坏 4:4:4 清晰度）且不污染 `hardwareDecodeBlocked`；`convertYUV444ToRGBA` 在 `≥ 640×360` 时按行条带最多 4 协程并行转换。
- **原因**：（1）实机 `managed-agent.log`（2026-12-06 `21:18–21:20`，`v0.0.61` 锁屏 Mac 走 `43.139.148.5` TURN）显示：SVT-AV1 2.8M 首秒实际输出 `3.72–4.13 Mbps`（叠加协议头 ~4.5 Mbps），配合无状态逐帧整形直接击穿 `coturn max-bps=400000`（3.2 Mbps / 20 KB 桶），连接 3–6 秒内即产生 `loss_percent=37–45` 与 `PLI storm burst_count=3`，叠加 3 秒 GOP 与 `dropUntilKeyframe` 导致控制端跌至 0.3–1 FPS；（2）`L-043` 曾为 VP9 引入 `-crf` CQ 模式导致码率失控（实测 2.8M 目标输出 `4.19–6.49 Mbps`、首秒 `6.21 Mbps`、`loss_percent=66`、模拟丢包 `20.26%` / 有效帧率 `1.3 fps`）；（3）用户配置 `bitrate_cap_mbps=100` + `sharp_text_444=true` 时，P2P 会话每 15 秒在 37.3M 撞墙 → 减半 18.6M → 25M → 32.8M → 再撞墙无限锯齿振荡（每分钟杀死并重启 FFmpeg + SCK 多达 6 次），导致清晰度与 FPS 剧烈抖动；（4）macOS 锁屏期缺少 `NSAppSleepDisabled`/`NSActivityLatencyCritical` 且 `LockedDisplayStream` 同步阻塞传输 8.3 MB BGRA。
- **证据**：2026-12-06 本机 Apple M4 `~/Library/Application Support/DeskPeer/managed-agent.log` 真实会话日志与随包 FFmpeg（SVT-AV1 v4.3.0 / libvpx）高熵 1080p30 实测对照（3.2 Mbps / 20 KB `coturn` 令牌桶）：旧 SVT-AV1 2.8M + 旧整形 `sec1=3.72M / loss=7.35% / 13.0 fps` → 新 SVT-AV1 2.4M VBV + 有状态整形 `sec1=2.75M / loss=0.00% (0/833) / 30.0 fps`；旧 VP9 2.8M `-crf 24` + 旧整形 `sec1=6.21M / maxF=271KB / loss=20.26% / 1.3 fps` → 新 VP9 2.4M TRUE CBR + 有状态整形 `sec1=3.07M / maxF=190KB / loss=0.00% (0/1032) / 30.0 fps`。新增全套回归单测：`internal/capture/stream_locked_darwin_test.go`、`cmd/deskpeer-agent/video_pacing_test.go`（`TestRTPStreamPacerPreventsCoturnPolicerDrops`）、`cmd/deskpeer-agent/video_rtcp_test.go`（`TestAdaptiveBitrateCeilingPreventsSawtoothOscillation`）、`cmd/deskpeer-agent/video_encoder_speed_test.go`（`TestAutoEncoderSpeedForChromaWeights444Load`、`TestCanAutoStepDownEncoderSpeedForBackend`）、`cmd/deskpeer-agent/video_rtp_darwin_test.go`（`TestPumpDarwinFramesDecouplesSlowPipeWrites`）、`cmd/deskpeer-buildprep/main_test.go` 与 `cmd/deskpeer/session_video_ivf_test.go`（`TestConvertYUV444ToRGBAParallelMatchesScalar`）。
- **Seen**：1×（2026-12-06）
- **正确做法**：所有实时视频编码参数变更必须用随包 FFmpeg + 目标中继令牌桶（3.2 Mbps / 20 KB）做实测验证而非凭经验猜参数；ABR 必须记忆已证实的拥塞墙避免 15 秒周期性重启；macOS 后台 Agent 必须显式防 App Nap 并将慢系统抓屏隔离在后台双缓冲协程中。

### L-058 Windows `LocalSystem` 模拟线程内严禁嵌套调 `WTSQueryUserToken` 且重解析点须区分名称代理标签；全端文件传输与远程 Shell 须守住 fail-closed 下载目录、SCTP 帧上限与回调非阻塞边界

- **规则**：
  1. Windows `DeskPeerService`（`LocalSystem`）在 `winlock.WithActiveConsoleUserFS` 模拟交互用户线程内严禁再调用需要 `SeTcbPrivilege` 的 `WTSQueryUserToken`（否则返回 `ERROR_PRIVILEGE_NOT_HELD (1314)` 导致家目录回退 `systemprofile` 或直接失败）：底层须先以 `OpenThreadToken(..., openAsSelf=true)` 复用已校验的当前模拟令牌，上层亦须在进入 `WithActiveConsoleUserFS` 前解析用户家目录与策略路径并在失败时 fail-closed；同时 `IsReparsePoint` 必须校验 `FindFirstFile` 的 `Reserved0` 重解析标签是否置位 `IsReparseTagNameSurrogate`（`tag & 0x20000000 != 0`）并遍历全路径祖先，既阻止符号链接/NTFS Junction 逃逸又不误伤 OneDrive 云占位文件夹（`IO_REPARSE_TAG_CLOUD_*`）；
  2. 文件流式发送严禁在 `WithActiveConsoleUserFS` 锁定 OS 线程的闭包内执行网络流控发送（须先在模拟态校验并 `os.Open` 打开句柄，再在模拟态外调用 `SendOpenedFileWithOptions` 传输）；控制端 `resolveControllerDownloadDir` 对未知/已失效 `TransferID` 必须 **fail-closed 返回错误**（严禁回退默认下载目录）并在完成/取消/失败后立即吊销 `approvedDownloadDirs[transferID]`；多文件下载须同时满足 `ackReceived && filesDone >= fileCount` 才可置完成，且中途失败由被控端追加 `download_ack(ok=false)`；`files`/`fs` 接收器与 `FSListAssembler` 须拒绝符号链接/UNC/ADS/设备路径并把分片上限锁在 `4096`，`FSMsgDelete` 响应不得回显完整 `Paths` 以防超 64 KiB SCTP 上限；
  3. 远程 Shell 与 Agent CLI 须按 `guest-share-policy.json` 门控访客 `SessionKindShell`/`SessionKindFiles` 能力与建连，`TerminalMaxChunk` 限 `42 KiB`（Base64 `≤ 56 KiB`），Windows `LocalSystem` 探测 Shell 须在用户模拟态执行且不回退 `SYSTEM` `PATH`，启动 Shell 经 `Command + DisableShellFallback` 直启；控制端 `TerminalMsgReady` 须在校验 `request_id` 后再置位 `ready`，非活动 `set_default` 报错不得拆除正在运行的 Shell；移动端（Android/iOS）严禁在 WebRTC 回调线程执行阻塞磁盘 I/O 或在关闭后访问已释放原生 `DataChannel`，文件管理器浮层须吞掉空白区触摸防穿透远控画面。
- **原因**：`v0.0.62` 发布后开展第三轮全端（Go Core/Agent、Desktop Classic+N4、Android Classic+N4、iOS Classic+N4）对抗代码审查，集中暴露上述跨平台高危边界问题：Windows `LocalSystem` 嵌套模拟导致 `ActiveConsoleUserHomeDir` 权限失效及 OneDrive 目录被误判为重解析点拒绝访问；控制端未吊销且 fail-open 的 `approvedDownloadDirs` 可在取消/完成后被陈旧流落盘；多文件下载先于 `download_ack` 完成导致误判；Android/iOS 回调线程阻塞磁盘 I/O 及浮层触摸穿透；远程 Shell 与文件传输在访客策略、实时权限吊销、频道断连清理及 `TerminalMsgError` 错误码上存在多处缺口。
- **证据**：2026-12-07 第三轮 5 路全端对抗代码审查与统一修复（`v0.0.63`）。新增全端回归单测覆盖：`internal/filetransfer/fs_test.go`（Windows 路径/ADS/UNC 拦截、`RenamePathProtected`、符号链接 `RelPath` 拒绝、`CancelByTransferID`、`FSListAssembler` 上限）、`internal/protocol/terminal_test.go`（`42 KiB` SCTP 预算与 `ValidateTerminalMessage`）、`cmd/deskpeer-agent/files_fs_test.go`（访客策略门控、`filesOnly` 隔离、`FSMsgDelete` 去回显）、`cmd/deskpeer/{session_files_test.go,remote_shell_desktop_test.go,agent_cli_cr2_test.go}`、Android `FileManagerControllerTest` / `AgentSessionControllerTest` / `TerminalSessionControllerTest` / `TerminalScreenTest` / `RemoteErrorTextTest`（244/244）与 iOS `DeskPeerCoreTests` / `DeskPeerCoreVerify`。
- **Seen**：1×（2026-12-07）
- **正确做法**：所有提权服务 FS 边界遵循“进入模拟前解析路径 → 模拟态校验并打开句柄 → 模拟外网络流控”；所有跨端流式通道坚持“fail-closed 目录授权 + 双条件完成判定 + 频道关闭/权限吊销即时回收 + 回调线程零阻塞 I/O”。

### L-059 Windows 应用内更新替换磁盘 `deskpeer-service.exe` 不会重启运行中的旧服务进程，导致 `service-session.json` DACL 死锁并滞留用户态 Agent（自动解锁跳过 + PIN 屏黑屏）

- **规则**：
  1. **`LocalSystem` `deskpeer-agent` 必须自带共享服务数据目录 DACL 自愈**：抽离 `internal/winlock/service_dacl*.go` 为唯一 SDDL 策略真源，在 `cmd/deskpeer-agent` `run()` 入口（**早于** `DESKPEER_SHARE_ONLY`、凭据检查与单实例锁探测）以及每次 `persistSession()` 成功写盘后，只要 `winlock.IsRunningAsSystem()` 为真，即严格按 SCM 注册的 `--owner-sid`（绝不与其他控制台用户取并集，防跨用户窃取令牌）复愈 `C:\ProgramData\DeskPeer`、`service-agent.json` 与 `service-session.json` 的受保护 DACL（并校验 `IsReparsePoint`）。这样即使旧版 `deskpeer-service.exe` 在内存中尚未重启，只要其拉起新版 `deskpeer-agent.exe`，也能在退出码 `3` 前瞬间修好残缺 DACL、破除死锁；
  2. **`deskpeer-service` 必须配置 SCM 自动恢复并在空闲时随磁盘二进制更新自重启**：`installService` 与 `serviceHandler.Execute` 启动时配置并校验 Windows SCM Recovery Actions（`ServiceRestart` 1s/2s/5s + `SetRecoveryActionsOnNonCrashFailures(true)`）；`sessionRunner` 监听 SCM 注册的规范服务可执行路径（`QueryServiceBinaryConfig().ServiceExe`，防 `mygo.Updater` 重命名为 `.old-*` 后追踪失效），当磁盘 `deskpeer-service.exe` 指纹变化、SCM 恢复已校验就绪且经 `WithActiveConsoleUserFS` + `RejectReparsePointPath` 确认无活跃入站远控会话时，优雅停止子进程并以非零服务退出码 `(true, 1)` 退出由 SCM 在 1 秒内拉起新版本服务（若 SCM 恢复不可用则仅记录告警绝不自杀，若存在活跃远控会话则延迟至会话结束再自重启）；监听 `agentPath` 变化时同样触发 `onSessionChanged` 复愈 DACL；
  3. **桌面端服务同步失败后触发 4 秒快速自愈重试**：`cmd/deskpeer` 在 `isWindowsServiceRunningFn()==true` 但 `syncWindowsServiceConfigFn` 失败（如瞬态 `Access is denied`）回退用户态 Agent 时，在非 `shareOnly` 模式下调度一次去重的 4 秒快速 `reconcileWindowsServiceAgentAsync` 重试（无需苦等 30 秒周期巡检），并在交接成功时递增 `managed.gen` 取消尚未启动完毕的在途用户态启动协程；
  4. **Windows `Winlogon` OS 线程与 `HDESK` 清理**：`internal/privacycurtain/curtain_windows.go` 的 `runWindowLoop` 一旦触碰 Win32 窗口类/HWND/Magnification API 即标记为 GUI 污染线程，退出时不得调用 `runtime.UnlockOSThread()`（避免被回收到 Go 线程池后使后续 `SetThreadDesktop(Winlogon)` 报 `ERROR_BUSY (170)`）；`internal/capture/dxgi_windows.go` 在 `CloseDesktop(hDesk)` 前必须先 `SetThreadDesktop(origDesk)` 并在仍遇 `ERROR_BUSY` 时异步重试关闭（对齐 `L-052`）。
- **原因**：`DESKTOP-P68O8P6` 升级到 `v0.0.63` 后自动解锁依旧跳过、进入 PIN 输入界⾯立即黑屏并报 `远端桌面视频暂时不可用（正在重新配置采集或处于安全桌面）`。管理员 PowerShell 取证（`deskpeer_diag_v2.txt`）完整证实 4 环因果链：（1）`mygo.Updater`（`swapFiles`）在 `2026/12/7 07:16:30` 将磁盘 `deskpeer-service.exe` 替换为新版并留下 `.deskpeer-service.exe.old-30888`，但**不会重启已运行的 Windows 服务**，导致内存中的 `DeskPeerService`（PID `25300`）仍停留在 `2026/12/5 16:31:05` 启动的旧版 `v0.0.55`（早于 `onSessionChanged` / `onConfigChanged` DACL 复愈与 Session 0 控制管道）；（2）`C:\ProgramData\DeskPeer\service-session.json`（`12/6 13:12:48` 由 `LocalSystem` 写入）因父目录对普通用户仅授 `(NP)` 非继承权限而只含 `SYSTEM` 与 `Administrators` ACE，**完全缺失 `yangguofeng` 权限**；（3）新版 `DeskPeer.exe`（`v0.0.63`）每次启动和每 30 秒巡检在 `syncWindowsServiceConfig()` 里先写 `service-session.json` 即报 `Access is denied`，根本来不及重写卡在 `DESKPEER_SHARE_ONLY=1` 的 `service-agent.json`，被迫滞留用户态 `deskpeer-agent.exe`（PID `37128`）；（4）锁屏远控时用户态进程既无法执行 `LocalSystem` 自动解锁，切到 `Winlogon` PIN 桌面又因 `OpenInputDesktop access denied` 报 `ErrorCodeDesktopUnavailable` 黑屏。
- **证据**：2026-12-07 用户实机 `DESKTOP-P68O8P6`（`v0.0.63`）管理员 PowerShell 7 诊断导出 `deskpeer_diag_v2.txt`（`PID 25300 CreationDate=2026/12/5 16:31:05`、`.deskpeer-service.exe.old-30888`、`icacls service-session.json` 仅 `SY+BA`、`service-agent.json` 仍停留在 `12/6 13:24:17` `DESKPEER_SHARE_ONLY=1`、`managed-agent.log` `07:31:19 auto-unlock skipped` / `07:31:37 AcquireNextFrame 0x887a0001` / `OpenInputDesktop access denied`）。新增回归测试：`internal/winlock/service_dacl_test.go`、`cmd/deskpeer-agent/service_dacl_test.go`（复现 `DESKPEER_SHARE_ONLY=1` + 占锁退出码 `3` 前完成 DACL 自愈）、`cmd/deskpeer-service/runner_test.go`（空闲自重启、活跃会话延迟、无 SCM 恢复保护与 `agentPath` 变更复愈 DACL）与 `cmd/deskpeer/managed_agent_test.go`（`TestStartManagedAgentSchedulesFastReconcileRetryOnServiceSyncFailure`）。
- **Seen**：1×（2026-12-07）
- **正确做法**：凡应用内更新会原地替换 Windows 服务可执行文件的架构，服务进程自身必须具备基于 SCM Recovery Actions 的安全空闲自重启能力，同时由服务拉起的特权子进程也必须在入口自愈共享数据目录 DACL，杜绝“旧服务滞留内存 + 残缺 ACL”造成的永久升级死锁。

### L-060 桌面端硬解探测严禁轻信 `ffmpeg -h decoder` 静态列表，且实时管道解码器必须覆盖首帧前卡死并在喂帧失败时主动关闭 `stdin`/终止子进程

- **规则**：
  1. **真实运行时 1 帧硬解自检**：`cmd/deskpeer/video_capabilities.go` 绝不能把 `ffmpeg -h decoder=<codec>` 打印的编译期 `Supported hardware devices:`（如随包 Windows FFmpeg 恒定列出 `d3d11va`）当作当前 GPU 支持该格式硬解；必须用内嵌的 320×180 1 帧合法 IVF 关键帧（`hardwareProbeAV1IVF` / `hardwareProbeVP9IVF`）以与正式解码完全一致的参数（`-threads 1 -hwaccel <dev> -hwaccel_output_format <fmt> -c:v <codec> -vf hwdownload,format=nv12,format=yuv420p -frames:v 1 -f yuv4mpegpipe pipe:1`）实测并校验输出包含 `YUV4MPEG2` 与非空 `FRAME` 负载，未通过则不启用硬解，直接走 `libdav1d`/软解；若无软解且硬解实测失败则从协商编解码列表剔除该格式；
  2. **准确匹配 FFmpeg 硬件像素格式名**：`hardwareOutputFormat` 必须返回 FFmpeg 真实接受的 `pix_fmt`（`d3d11va → d3d11`、`videotoolbox → videotoolbox_vld`、`dxva2 → dxva2_vld`、`vaapi → vaapi`、`cuda → cuda`、`vulkan → vulkan`），避免因 `Unrecognised hwaccel output format` 导致硬解必然失败；
  3. **首帧前卡死看门狗 + 双向管道解死锁**：FFmpeg 内置 `-c:v av1` 无软解回退，在不支持 AV1 硬解的显卡上配合 `-max_error_rate 1` 读取实时 `pipe:0` 时不会退出，而是对每一帧打印 `Failed to get pixel format / Function not implemented` 并向 `pipe:1` 写出 0 字节；因此 `feedVideoRTP` 必须在 `!firstFrameReady` 且已写入 `≥ 3` 帧后启动首帧看门狗（`isDecoderStartupStalled`：硬解 3 秒 / 软解 6 秒，2.5 秒起补发 PLI），同时 `runVideoDecoder`（`superviseDecoderPipes`）在 `feedVideoRTP` 返回错误时必须立刻关闭 `stdin` 并终止解码子进程（并在 `cmd.Wait()` 前回收 `feedDone` 与 `AfterFunc`），防止 `readY4MFrames` 永久阻塞而无法进入 `tryHardwareDecoderFallback`。
- **原因**：`v0.0.63` 用户双 Windows 实机（`DESKTOP-6EA11O8` 控制 `DESKTOP-HME4T6D`）反馈无论 P2P（`host ↔ host`）还是 TURN，被控端均已显示“远程控制进行中（04:26）”，控制端已收到 `AV1 stream: 60 fps · 1920x1080` 却永久卡在「安全媒体通道已就绪，正在等待远端主机推送画面。」且无任何报错提示。本机随包 FFmpeg 实时管道复现证实：静态 `-h decoder=av1` 误启用了显卡不支持的 `d3d11va` + `-c:v av1`，FFmpeg 持续吞帧零输出不退出；`isDecoderOutputStalled` 因要求 `firstFrameReady == true` 而永不触发；且即便触发，旧版 `runVideoDecoder` 未在喂帧协程退出时关闭 `stdin`/杀死子进程，`readY4MFrames` 依然死锁，同时顺带检出 `videotoolbox`/`dxva2` 输出格式名缺失 `_vld` 后缀。
- **证据**：2026-12-07 用户实机双截图反馈 + 本机 FFmpeg 实时管道复现（`libsvtav1` 经 `pipe:0` 喂入 `-c:v av1 -max_error_rate 1` 持续循环报 `Your platform doesn't support hardware accelerated AV1 decoding / Failed to get pixel format` 仅在管道关闭后退出且零帧输出；`-hwaccel_output_format videotoolbox` 报 `Unrecognised hwaccel output format`，改 `videotoolbox_vld` 后 AV1/VP9 320×180 探针均输出有效 Y4M 帧）。新增可证伪单测：`cmd/deskpeer/video_capabilities_test.go`（`TestProbeDesktopHardwareDecoderRequiresRuntimeVerification`、`TestHasValidY4MFrame`、`TestEmbeddedHardwareProbeBitstreamsDecodeAndRejectUnsupportedHW`）、`cmd/deskpeer/session_video_ivf_test.go`（`videotoolbox_vld`/`dxva2_vld`）、`cmd/deskpeer/session_video_rtp_test.go`（`isDecoderStartupStalled` 与 `TestSuperviseDecoderPipesUnblocksSilentDecoderOnFeedStall`）。
- **Seen**：1×（2026-12-07）
- **正确做法**：任何桌面端 GPU 硬件加速能力必须经实际 1 帧编解码闭环验证而非解析 `--help` 静态列表；任何双向管道驱动的外部媒体子进程必须在任一端异常退出时立刻关闭另一端并终止子进程，且看门狗必须覆盖“已输入数据但首帧未出”的启动静默态。

### L-061 GitHub Actions 秒级完成 job 偶发 Check-Run `status=in_progress` 僵死，`release.yml` 门禁须按 `completed_at` 与父级 `workflow_run` 双重核验

- **规则**：`.github/workflows/release.yml` 的 `Verify CI Gate` 不得仅凭 Check-Run 单字段 `status == "completed"` 决定放行或等待；当最新 `CI Gate` 出现 `status != "completed"` 但 `completed_at` 与 `conclusion` 均非空时，必须从 `details_url` 提取所属 `run_id` 并查询 `repos/${GITHUB_REPOSITORY}/actions/runs/${run_id}`，在确认父级 `workflow_run` 自身 `status == "completed"` 且 `head_sha == $SHA` 后，若二者 `conclusion` 均为 `"success"` 则告警放行，否则立即报错拦截。
- **原因**：PR #47 合入 `main`（`26e4d26`）后，`ci.yml`（`47725003944`）命中 `verified-pr-merge-identical-tree` 快速通道，`CI Gate`（`146321168501`）在 2 秒内完成（`00:50:14Z → 00:50:16Z`）。GitHub Actions 后端出现状态投影乱序：父级 workflow run 已是 `completed / success`，该 check-run 也已写入 `completed_at: 2026-12-07T00:50:16Z` 与 `conclusion: success`，但 `status` 被僵死在 `"in_progress"`，导致 `release.yml`（`47725075271`）卡在第一步轮询 17+ 分钟直到重跑 `ci.yml` 才放行。
- **证据**：2026-12-07 `gh api repos/Syngnat/deskpeer/commits/26e4d26635ba618c666700685ca8106b111b9649/check-runs` 实测返回 `id=146321168501, status="in_progress", conclusion="success", completed_at="2026-12-07T00:50:16Z"`，同时 `gh run view 47725003944` 返回 `status="completed", conclusion="success"`；新增 `internal/repoguard/workflow_contract_test.go` 契约守卫并用真实 JSON 夹具验证新旧脚本行为。
- **Seen**：1×（2026-12-07）
- **正确做法**：所有消费 GitHub Check Runs API 的门禁脚本都应把 `status != "completed" && completed_at != "" && conclusion != ""` 视为潜在平台状态失步，通过反查同 SHA 的父级 `workflow_run` 做出确定性判定，既绝不放过未完成/失败流水线，也不被 GitHub 幽灵状态拖至超时。

### L-062 过紧的 2 秒周期 GOP 与 VBV/QP 边界会诱发周期性清晰度脉动；5 秒 GOP、紧中继 85% 净码率封顶、pre-pacer 吞吐统计与自建不限速 TURN（`custom=true, max_kbps=0`）须全链路闭环对齐

- **规则**：
  1. **5 秒周期 GOP 必须与控制端 PLI 节拍、PLI 风暴阈值及丢包门控同步对齐**：`cmd/deskpeer-agent/video_policy.go` 周期关键帧间隔采用 5 秒且 120 fps 不截断（`keyframe := min(max(fps*5, 150), 600)`）；控制端同步放宽 `videoPeriodicPLIInterval = 2000ms`（`cmd/deskpeer/session_video_rtp.go`）并扩大 `rtpReorderWindow = 4096`（`cmd/deskpeer/rtp_order.go`，匹配 8192 包 NACK 窗口避免 >50 Mbps 提前清空）；Agent 同步将 `rtcpPLIStormWindow = 10s`、`rtcpPLIStormThreshold = 5`，在 `readVideoRTCP` 中先处理 RR 丢包再处理 PLI，且仅当近 10 秒内存在真实 `lastLossPct >= 5%` 时才在 PLI 风暴中砍半高码率；ABR 连续探测撞墙采用指数退避（`90s → 180s → 360s`），用户切换分辨率/帧率/编码器时立即重置 `videoBitrateScale=100`；
  2. **VPX/SVT-AV1/硬件 AV1 码控与 `rtpStreamPacer` 零背压闭环**：
     - 保持 `L-057` 严格 CBR（`-minrate == -maxrate == -b:v`、禁用 `-crf`）与 0.5s VBV（`vpxBufsize = max(bitrate/2, 500_000)`），并将其扩展至 `av1_nvenc`（`-preset p1 -tune ull -rc cbr -zerolatency 1`）、`av1_qsv`（`-async_depth 1`）、`av1_mf`（`-rate_control cbr` + `-maxrate == -b:v`）与 `libaom-av1`（`-usage realtime`）；
     - 高码率 VP9 紧收 `qmax`（`≥24M: 28`、`≥12M: 30`、默认 `38`）压低 5s 关键帧落差；但 `≤ 4M` 窄带 60 fps 下过紧 `qmax` 或无循环刷新 AQ 会导致 `libvpx-vp9` 超发 `+41%..+70%`、`libvpx`（VP8）超发 `2×–3×` 堵死 pacer，因此 `≤ 4M` 时 VP9 必须启用 `qmax=56` + `-aq-mode 3`（`> 4M` 保持关闭）且 `vpxMaxIntraRatePct=150`，VP8 必须启用 `qmax=60` + `-drop-threshold 20`；SVT-AV1（`svtAV1Params`）使用 `scm=2:buf-sz=1000:buf-initial-sz=500:buf-optimal-sz=650:undershoot-pct=95:overshoot-pct=15` 与 `max-qp=50:max-intra-bitrate-pct=400`（`≤4M`）/ `max-qp=46:max-intra-bitrate-pct=800`（`>4M`）；
     - `rtpSendQueue` 容量提升至 `16` 帧，且 `runFrames.Add(1)` 必须在 **IVF reader 侧（pre-pacer）** 计数，严禁将窄带 pacer 背压误判为 CPU 瓶颈导致 SVT-AV1 永久由 `p8`（完整 `scm=2`）降级为 `p9`（`-7.74 dB` PSNR 断崖）；
  3. **紧中继（`≤ 6 Mbps`）85% 视频净码率上限、60 fps 解锁、1080p 封顶与实际选中节点动态刷新**：
     - 全端（Agent `video_policy.go` + Desktop `session_bitrate.go` + Android `TurnNodeSelector.kt` + iOS `SessionMediaState.swift`）统一引入 `turnVideoPayloadCapKbps`：对 `1..6000 kbps` 紧中继按 `85%` 封顶视频净码率（如 3.2M → `2.72M` / 滑块 `1..2M`，2.4M → `2.04M`，6M → `5.1M` / `4..5M`），且 `video_pacing.go` 强制 `min(wireCeiling, max(wireFloor, targetRate))` 确保 94% `wireCeiling` 绝不被 `wireFloor` 覆盖；
     - `< 16 Mbps` TURN 解锁最高 `60 fps`（`≥ 16M` 或未限速自建中继支持 `120 fps`），但 `≤ 4 Mbps` 窄带 TURN 在 `videoFrameSizeForCodecWithRelayCap` 中无条件封顶 `1920×1080`（因桌面/Android/iOS 三端在收到 `ControlMonitors` 后都会对默认 `Native` 预设发送具体显示器像素尺寸，不能依赖 `Width==0 && Height==0` 判定）；`detectRelayTransport` 须按 ICE 实际 `SelectedCandidatePair` 匹配 `iceCreds.TurnNodes` 动态刷新 `relayMaxBitrateKbps`；SharpText 4:4:4 自动切 VP9 在 `≥ 12 Mbps` TURN 上同步放开；
  4. **区分“自建未限速（`custom=true, max_kbps=0`）”与“旧版官方未报上限（`custom=false, max_kbps=0`）”**：Go（`internal/client/turn_nodes.go` `DefaultUncappedCustomTURNMaxKbps = 100_000`）、Android（`TurnNodeSelector.kt` `DEFAULT_UNCAPPED_CUSTOM_TURN_MAX_KBPS`）与 iOS（`TurnNodeSelector.swift` `defaultUncappedCustomTURNMaxKbps`）三端一致将 `custom && max_kbps == 0` 解析为 `100_000`（100 Mbps），仅对非自建旧节点保留 3.2 Mbps 保守回退。
- **原因**：（1）`L-057` 将周期 GOP 收紧到 2s 及过紧 VBV/未设 `max-qp`，导致每 2s 关键帧 PSNR 骤降 `-8.0` 至 `-23.5 dB` 的清晰↔模糊呼吸脉动；（2）自建 TURN 留空限速被当作 `0` 静默降级至 3.2M；（3）随后的独立对抗性 CR 进一步暴露 5s GOP 撞上旧 `1200ms × 3` PLI 会在单包丢失 2.4s 时强制重启 FFmpeg 并砍半码率、3.2M TURN 选 `3M` 预设时 `wireFloor > wireCeiling` 打穿 `coturn`、post-pacer 帧计数把 pacer 背压误杀成 SVT-AV1 `p8 → p9`、`videoAutoResolution` 依赖 `0x0` 在三端真实客户端上恒为 `false`，以及 `≤ 4M` 60 fps 下未开 `-aq-mode 3` 的 VP9（`1.41×–1.70×`）与未开 `-drop-threshold` 的 VP8（`2.09×–2.95×`）严重超发堵死 pacer。
- **证据**：2026-12-07 随包 FFmpeg 9.1（libvpx / SVT-AV1 v4.3.0）12 秒 1080p 高熵桌面文字+滚动实测与 `coturn` 3.2M/20KB 令牌桶对照：（1）30 fps 基线（BEFORE → AFTER）：2.4M/30 VP9 avgPSNR `29.71 → 32.63 dB`、minKF `22.07 → 27.32 dB`；AV1 p8 avgPSNR `33.83 → 43.76 dB`、minKF `20.67 → 39.52 dB`（+18.85 dB）；（2）60 fps 窄带与 P2P 实测：SVT-AV1 `p8`（`scm=2 i400`，由 pre-pacer 计数保住）2.4M/60 达 `47.30 dB` / maxFrame `60.2 KB`（较 `p9` `39.56 dB / 137.8 KB` 胜 `+7.74 dB` / `-56%`）、12M/60 达 `53.64 dB` / minKF `51.04 dB`；VP9 12M/60（`q30`）minKF `33.53 → 36.70 dB`（KF Dip `+15.94 → +12.76`）；VP9 `≤4M` 60 fps 加 `-aq-mode 3` + `qmax=56` 后 2.4M/60 由 `3622k (1.51×, max 328K)` 收敛到 `2427k (1.01×, max 85.4K, 720/720f)`、1.8M/60 由 `3058k (1.70×)` 收敛到 `1857k (1.03×)`；VP8 `≤4M` 60 fps 加 `-drop-threshold 20` + `qmax=60` 后 2.4M/60 由 `7077k (2.95×, queuePeak 503)` 收敛到 `2419k (1.01×, queuePeak 12)`，上述所有档位 `coturn` 丢包均为 `0.00%`。回归测试覆盖：`internal/client/turn_nodes_test.go`、`cmd/deskpeer-agent/{video_policy_test,video_pacing_test,video_rtcp_test,video_raw_args_test,scale_test,video_rtp_*_test}.go`、`cmd/deskpeer/{turn_nodes_test,rtp_order_test,session_video_rtp_test,session_toolbar_test}.go`、Android `TurnNodeSelectorTest.kt` 与 iOS `DeskPeerCoreVerify` / `DeskPeerCoreTests.swift`。
- **Seen**：1×（2026-12-07）
- **正确做法**：实时视频调参必须同时验收整段 avgPSNR、minKF PSNR / KF dip、**实际平均码率与目标码率比（`≤ 1.03×`，防止 pacer 隐式限速掩盖持续背压）**、队列峰值深度与 `coturn` 丢包率；GOP/PLI/NACK/Reorder 窗口与三端中继码率/分辨率封顶必须按真实客户端线上报文做端到端闭环校验。

### L-063 Windows 11 隐私黑屏须延后至自动解锁后启用并带 `WS_DISABLED`/防线程污染自愈，剪贴板遇 `ErrBusy`/发送失败不得推进变更号且 macOS `pbcopy` 须显式 `LC_CTYPE=UTF-8`，桌面终端须用字符网格选区 + SGR `ui.RichText` + Nerd Font 回退链

- **规则**：
  1. **Windows 隐私黑屏与输入线程隔离**：`shouldDeferPrivacyCurtainForAutoUnlock` 必须对**所有** Windows 隐私黑屏模式（含 WDA 黑屏窗口，不仅限于 VDD）在 `policy.PrivacyCurtain && sessionLocked && shouldAttemptAutoUnlock(...)` 时延后至自动解锁完成后再启用（并在 `!winlock.IsSessionLocked()` 提前解锁时兜底拉起）；黑屏窗口（`internal/privacycurtain/curtain_windows.go`）创建样式必须包含 `WS_DISABLED`、重断言点击穿透扩展样式须带 `SWP_FRAMECHANGED | SWP_NOOWNERZORDER`，1.5s 定时器须先 `GetWindowDisplayAffinity` 校验后再按需补设而非无条件重调 `SetWindowDisplayAffinity`；VDD 热键线程触碰 Win32 GUI/消息循环后不得 `UnlockOSThread()`；`internal/input/input_windows.go` 在桌面切换 `SetThreadDesktop` 返回 `ERROR_BUSY (170)` 时必须立即淘汰当前污染线程（不归还 Go 线程池）、清空旧通道并重建干净输入工作线程重试一次，严禁静默吞错；
  2. **跨端剪贴板抗瞬态锁冲突与 macOS UTF-8 环境**：Windows `openClipboard()` 重试窗口须覆盖至少 300ms（20×15ms）并返回哨兵 `clipboard.ErrBusy`；被控端 `pollClipboardOnce`（`cmd/deskpeer-agent/clipboard_policy.go`）与控制端 `clipboardLoop`（`cmd/deskpeer/session_clipboard.go`）在 `Read()` 返回 `ErrBusy` 或 `Send()` 失败时**严禁推进 `lastChange`**，确保下一轮自动重传而非永久丢弃当次复制；macOS `clipboard_darwin.go` 启动 `pbcopy`/`pbpaste` 必须经 `ensureUTF8Env` 保证 `LC_CTYPE=UTF-8`，防止无 `LANG` 的 GUI `.app` 丢弃中文/非 ASCII 剪贴板文本；
  3. **桌面远程 Shell / Agent PTY 选区、SGR 真彩、Nerd Font 与多行命令粘贴**：遵守 `L-056` 不给聚焦 PTY 容器内子文本加 `.Selectable()`，改由外层 `HandleInput` 实现字符网格选区（左键拖拽、双击选词/路径、三击选行、右键返回 `false` 交给 `.ContextMenu` 提供复制/粘贴/全选/清空、有选区时 `Cmd+C`/`Ctrl+Shift+C`/非 macOS `Ctrl+C` 复制选区、无选区时 `Super+C` 透传且普通键入清选区并直达 PTY、Shell 退出后仍可复制）；VT 仿真器（`internal/terminal/vt_style.go` + `vt.go`）保留 16/256/24-bit TrueColor（含 `;` 与 ISO-8613-3 `:` 参数）、样式属性与 `?2004h` 括号粘贴状态，桌面 12T 与 N4 统一用 `ui.RichText` 配合 `styles.TerminalFontFamily`（Nerd Font 家族优先回退链）渲染 Starship / Oh My Posh 提示符；同时全端（桌面 12T/N4 `ui.TextAreaBase` / `kit.CommandTextArea`、Android `singleLine = false, maxLines = 5`、iOS `TextField(..., axis: .vertical).lineLimit(1...5)`）底部命令输入框严禁使用单行输入框（否则粘贴多行脚本会被拼成一行报错），并在提交与直接粘贴路径统一将 `\r\n`/`\n` 规整为 `\r`（直接粘贴在 `?2004h` 启用时剥离嵌入结束符并包裹 `\x1b[200~...\x1b[201~`，发送按 `TerminalMaxChunk` 分片）；
  4. **桌面无头单测隔离 MyGo 主线程钩子**：`cmd/deskpeer/test_main_test.go` 的 `TestMain` 必须在 `m.Run()` 前默认桩化 `appLocale`/`appChosenLocale`/`appSetLocale`/`appVersion`/`appSetThemeSource`/`appSaveAppearance`/`appGetCloseToTrayPref`/`appSetCloseToTrayPref`，防止未启动 `mygo.App.Run()` 时主线程调用或后台协程卡死在 `mygo.onMain` 导致 10 分钟超时。
- **原因**：用户实机（Mac/Android 控制 Windows 11 Build 26300 `DESKTOP-P68O8P6`，`DeskPeerService` `LocalSystem` + `auto_lock_on_disconnect: true` + `auto_unlock: true` + `privacy_curtain: true`）反馈四项问题：（1）画面与鼠标指针正常但完全点不动打不了字——实机二分将 `host-policy.json` 中 `privacy_curtain` 改为 `false`（同进程 PID 22268 未重启）立即恢复操作，日志证实每次重连都在 `Default(LockApp) → Winlogon → Default` 解锁切换中提前拉起缺少 `WS_DISABLED` 的 WDA 隐私黑屏并每 1.5s 刷 `SetWindowDisplayAffinity`；（2）在 Windows 管理员终端复制内容后 Mac 粘贴不出来——瞬态 `clipboard is busy`（原仅 50ms 重试）或发送失败仍提前推进 `lastChange` 永久丢弃，且 macOS `.app` 缺少 `LC_CTYPE=UTF-8`；（3）远程 Shell 无法拖选复制、粘贴多行命令被压成一行报错且 Starship/Oh My Posh 提示符全白无色、图标变方框——`vt.go` 丢弃 `case 'm'` SGR 属性、UI 用单色 `ui.Text` + 裸 `"monospace"` + 单行输入框且无网格选区；（4）12T 默认外观改为 `system` 后 `cmd/deskpeer` 单测触发 `appSetThemeSource` 死锁 `mygo.onMain`。
- **证据**：2026-12-07 用户实机二分验证（关 `privacy_curtain` 即刻恢复点击与打字）与管理员 PowerShell 7 `service-agent.log` 三张截图取证。新增回归测试：`internal/privacycurtain/windows_layout_test.go`、`cmd/deskpeer-agent/host_session_test.go`、`internal/input/sas_policy_test.go`、`internal/clipboard/darwin_helpers_test.go`、`cmd/deskpeer-agent/clipboard_policy_test.go`、`internal/terminal/terminal_test.go`（`TestVTScreenSGRColorsStarshipPromptScrollbackAndAltScreen`、`TestFormatCommandAndPasteInputAndBracketedPasteMode`）、`cmd/deskpeer/uibridge/terminal_render_test.go`、`cmd/deskpeer/session_terminal_selection_test.go`（N4+12T 真拖拽 + 右键菜单复制 + IME `TextInputActive` + 3 行命令粘贴提交闭环）、Android `TerminalScreenTest` 与 iOS `DeskPeerCoreVerify` / `DeskPeerCoreTests`。
- **Seen**：1×（2026-12-07）
- **正确做法**：凡 Windows 覆盖层窗口必须默认 `WS_DISABLED` 且避开 `Winlogon` 自动解锁切换窗口期；剪贴板轮询永远“成功送达后再推进变更序列号”；终端类交互控件坚持“外层网格选区 + `ui.RichText` 样式渲染 + Nerd Font 级联字体 + 自适应多行命令框”，严禁给子文本加 `.Selectable()`。

### L-064 P2P「静止稳 60fps、一动鼠标就掉帧波动且操控粘滞」的端到端十项根因与防护：DXGI 空转拷贝风暴、P2P 队列/双速整形、非阻塞合批呈帧与 NV12 切分辨率防花屏

- **规则**：
  1. **Windows DXGI 零拷贝防鼠标唤醒风暴与 `rawFramePacer` 零扣留**：`internal/capture/dxgi_windows.go` 在 `LastPresentTime == 0 && s.hasFrame` 时，只要 `hideCursor == true` 或 `!hideCursor` 且指针位置/可见性/形状未变化（`shouldSkipDXGIUnchangedFrame`、`dxgiPointerStateChanged`），必须直接 `ReleaseFrame` 返回 `(false, nil)`（0 字节拷贝）；`hideCursor == true` 时将 D3D11 staging 直接单拷贝到 `out`（省掉 `lastBGRA` 双拷，1440p 写入量 `29.4 → 14.7 MB`）；`video_capture_dxgi_windows.go` 与 `video_pump_darwin.go` 在 `pendingSlot >= 0` 时禁止紧循环重复 `ReadFrame`，必须按 `pacer.waitUntilReady(now)` 可取消睡眠至 `minReady` 并在 `minReady` 至多做一次 `0ms` 非阻塞 peek（同步修正 `LockedDisplayStream.ReadFrame` 支持 `timeoutMs <= 0` 立即返回）；`rawFramePacer` 记录 `lastWasRepeat`，一旦上一帧发出 `repeatLatest()` 重复帧，紧随其后的首帧真实新帧必须 `0ms` 立即发射并重锚 `nextTick = now + interval`；
  2. **P2P 队列分层、双速整形、`fast_bilinear` 缩放与 macOS 无锁采集/异步坐标缓存**：
     - `rtpSendQueue` 按路径分容量（`rtpSendQueueCapacity`）：P2P 与宽带（`> 6M`）TURN 限 **`cap = 3`** 防积压 `267ms` 过期运动帧，仅紧 TURN（`≤ 6M`）保留 `cap = 16`；
     - `video_pacing.go` 对 P2P 采用双速整形：普通 P 帧/运动帧（`≤ 120 KB` 且 `≤ 100` 包）以 **`3×`** 低延迟排空，大关键帧（`> 120 KB` 或 `> 100` 包）回落 **`2×`** 并保持至 `debtEnd` 清空（`largeBurstActive`），兼顾运动低延迟与 20–30 Mbps 家宽上行 0% drop-tail 丢包；P2P VP9 `qmax` 回调至 `≥24M: 34` / `≥12M: 38` / `4M–12M: 42`（不动 `≤ 4M` 窄 TURN 的 `qmax=56` + `-aq-mode 3`）；
     - 实时 BGRA/NV12 → YUV420P 路径改用 `fast_bilinear`（仅 `yuv444p` SharpText 保留 `lanczos+accurate_rnd+full_chroma_int`）；`encoderThroughputTracker` 改漏桶衰减（慢窗口 `+2`、健康窗口 `-1`、阈值 `4`），能感知间歇性移动掉帧；
     - macOS SCK（`internal/capture/stream_darwin.go`）降 `queueDepth = 2` 并用无锁 3-slot 缓冲交换将 3.1–14.7 MB `memcpy` 移出 `_mu`；`internal/input/input_darwin.go` 将 `virtualBounds()` 缓存延长至 `30s` 并异步刷新（空矩形结果带 `5s` 退避防合盖/休眠时 125 Hz 协程风暴）；`cmd/deskpeer-agent/main.go` `mapInput` 改 `monitorsMu.RLock()` 并移除 `dc.OnMessage` 重复同步 OS 光标轮询；
  3. **桌面控制端非阻塞合批呈帧、N4 状态缓存、防卡键输入队列与低 RTT 恢复**：
     - `videoDisplayLoop` 彻底移除逐帧 `<-done` 主线程同步阻塞，改由单槽 `videoPresent` 覆写回收 + `redrawQueued.CompareAndSwap(false, true)` 合批唤醒 UI 线程提交位图；
     - `ui_bridge_session.go` 引入 `n4SessionViewCache`（键含 `uiStateVersion`、实时 `fullscreen` 与 `locale`），跳过视频帧热路径上每帧重复执行的 `buildBridgeTURNNodes` / `telemetrySnapshot(60)` / 快捷键重解析；无变化 `ControlCursor` 直接跳过；
     - `orderedInputQueue`（`session_pointer.go`，独立锁、软上限 `256` / 硬上限 `1024`）将点击/滚轮/按键移出 UI 线程按 FIFO 异步发送，过载优先丢弃/合并无状态 `mouse/wheel`，**绝不丢弃 `key/up`/`mouse/up` 防远端卡键/卡拖拽**；`pointerMoveCadence` 改为自适应（无序指针通道 `8ms` / 125 Hz，仅 `≥90 fps` 用 `4ms`，回退可靠 `Input` 通道降为 `16ms` / 60 Hz）+ 同像素去重 + 全原子镜像零 `cs.mu` 锁；
     - P2P `videoReorderTimeoutForRTT` 去掉 `100ms` 硬底改动态 `clamp(2*rtt+25ms, 30ms, 120ms)`（未知 RTT 默认 `50ms`），`packets` 通道扩至 `4096`，`internal/session/peer.go` NACK 周期缩短至 `6ms` 并挂接 `nackPacerInterceptor`（`30ms` 重试冷却防高 RTT 放大重传）；
  4. **硬件解码原始 NV12 输出防切分辨率错位与预览缓冲所有权隔离**：
     - HW 解码改直出原始 NV12（`-vf hwdownload,format=nv12,scale=<w>:<h>:flags=fast_bilinear -flush_packets 1 -f rawvideo -pix_fmt nv12 pipe:1`，**严禁加 `-fflags nobuffer`** 以免吞掉 IVF 首关键帧），显式 `scale=<w>:<h>` 既在同分辨率下 1:1 零缩放直通，又彻底杜绝切分辨率/切显示器时在途旧关键帧抢跑导致无头 `rawvideo` 字节流永久错位花屏；软解线程上限放宽至 `min(max(NumCPU/2, 2), 8)` 并为 `libdav1d` 显式传 `-max_frame_delay 1`；
     - `captureOwnedFramePreview`（`cmd/deskpeer/device_previews.go`）在后台协程中对 `≤ 1600×1000` 原样返回的 `frame.rgba` 必须先克隆独立 `*image.RGBA` 再传给 `ui.NewBitmap`，严禁与归还 `videoFree` 的解码器池缓冲共享底层切片引发 `-race` 与预览图破坏；N4 诊断抽屉 `FPS` 对齐顶栏实测 `cs.renderedFPS.Load()`。
- **原因**：用户实机反馈 P2P 静止画面高帧稳住，一旦移动鼠标操作 FPS 立即波动下滑且操控发粘。双路端到端源码取证与本机 FFmpeg 9.1 实测证实：静止期采集走 0 拷贝缓存帧、编码器走 static skip（仅数 KB/f）、无鼠标抢占主线程；一旦移动鼠标，Agent 侧 250 Hz `SendInput(MOVE)` 在每帧前 70% 窗口触发 DXGI 2–10× 丢弃式 8.3–66 MB 全帧拷贝风暴、`VP9 qmax=30` 运动突发在 `2×` P2P pacer + `cap=16` FIFO 堆出 `150–496 ms` 积压延迟、`rawFramePacer` 扣留真鼠标帧 `10–15.7 ms`；Controller 侧每帧 `<-done` 阻塞 + 全树重建与 `WM_MOUSEMOVE` 抢占唯一 UI 线程、250 Hz 指针热路径每秒抢 `cs.mu` 1500–2300 次、P2P `100ms` 重排硬底与 HW `nv12→yuv420p→nv12` 双重转换共同放大掉帧与延迟。
- **证据**：2026-12-07 本机 FFmpeg 9.1（3s 静止 → 3s 滚动拖拽 @ 60fps）实测对照：VP9 1080p60 12M（`q30, 2×` → `q38, 3×`）Pacer `p95` `14.3 → 8.9 ms`（-38%）；VP9 1440p60 16M `p95` `63.8 → 9.6 ms`（-85%）、运动码率 `18.70 → 16.76M`；SVT-AV1 1440p60 16M `p95` `13.2 → 7.8 ms`（-41%）、`Pmax` `56.8 → 26.8 ms`（-53%）；BGRA → YUV420P `swscale` 1440p 1:1 `246.0 → 330.7 fps`（+34.4%）；HW VP9 1440p60 `videotoolbox` 直出 NV12 较 Y4M 提速 `+6.3%` 且省掉 221 MB UV 二次交织。新增与更新回归测试：`internal/capture/{dxgi_windows_test,stream_locked_darwin_test}.go`、`internal/input/input_darwin_test.go`、`cmd/deskpeer-agent/{video_pacing_test,video_policy_test,video_encoder_speed_test,video_stability_test}.go`（`TestRTPStreamPacerP2PDualRateNormal3xLargeKeyframe2x` 20M/50ms 0/7936 丢包）、`internal/session/peer_nack_test.go`（`6ms` NACK + pacer 1000/1000 恢复 `1.37x`）与 `cmd/deskpeer/{session_video_ivf_test,session_video_rtp_test,session_pointer_test,ui_bridge_test}.go`（含 FFmpeg 9.1 实测 `TestHardwareRawNV12ScaleGuardSurvivesOldResolutionKeyframe`、`-race` `TestCaptureOwnedFramePreviewDetachesRGBAFromRecycledBuffer`、`TestN4SessionStateCacheInvalidatesOnFullscreenAndLocaleChange`、`TestOrderedInputQueueNeverDropsReleaseEventsUnderSaturation`）。
- **Seen**：1×（2026-12-07）
- **正确做法**：所有实时远控性能改动必须同时用“静止 + 活跃鼠标/滚动”双态压测校验采集拷贝量、Pacer `p95`/队列深度、家宽 20M 上行大关键帧 0 丢包与 UI 主线程零阻塞；任何无帧头原始像素管道（`rawvideo`）必须加显式 `scale=<w>:<h>` 守住分辨率切换，任何后台异步消费缓冲池对象必须脱离池生命周期后再交 UI 持有。

### L-065 精简 FFmpeg 必须同步开启 `rawvideo` 编/复用器与硬件加速，窄带 TURN 须以紧 VBV + `overshoot=5` + 5 帧队列杜绝拖拽积压，软编/4:4:4 须设务实码率封顶、跨分辨率须用 `bicubic` 且拖拽走有序通道

- **规则**：
  1. **随包精简 FFmpeg 能力契约与运行时硬解探针一致**：`tools/build-ffmpeg-minimal-{macos,linux}.sh` 与 `tools/build-ffmpeg-minimal.ps1` 必须同时启用 `--enable-encoder=rawvideo` **和** `--enable-muxer=rawvideo`（`ff_rawvideo_muxer` 依赖 `AV_CODEC_ID_RAWVIDEO`）、`hwdownload` 滤镜以及平台硬解（macOS `--enable-videotoolbox` + `--enable-hwaccel=vp9_videotoolbox,av1_videotoolbox`；Windows `d3d11va`），由 `internal/repoguard/ffmpeg_minimal_test.go` 与 `.github/workflows/release.yml` 字节级 `nv12`/`rgba` 冒烟共同守门；控制端 `video_capabilities.go` 须校验 `-muxers` 与 `-encoders` 均含 `rawvideo` 并用与运行时一致的 `-vf hwdownload,format=nv12,scale=64:64:flags=fast_bilinear -f rawvideo -pix_fmt nv12` 做 1 帧硬解实测（缺少 `rawvideo` 时自动回退 `yuv4mpegpipe`）；
  2. **窄带 TURN（`≤ 4M`/`≤ 6M`）严格压制拖拽排队积压**：`cmd/deskpeer-agent/video_policy.go` 窄带 TURN 自动目标收紧至 `72%`（`3.2M → 2.304M`、`2.4M → 1.728M`）、`4M..6M` 用 `75%`，手动显式上限按 `80%`（UI 整数滑块保留 `85%` 使 2.4M 节点保留 `2 Mbps` 档位）；`≤ 4.8M` 时 `libvpx-vp9`/`libvpx` 必须启用 `-undershoot-pct 15 -overshoot-pct 5` + `qmax = 63` + 紧 VBV（VP9 `bufsize = bitrate/8`、VP8 `bitrate/4`），`libsvtav1` 收紧至 `buf-sz=300:buf-initial-sz=150:buf-optimal-sz=200:overshoot-pct=5:max-qp=60:max-intra-bitrate-pct=300`；`video_pacing.go` 将紧中继 `targetRate` 倍数升至 `128%`（仍严格被 `94%` `wireCeiling` 封顶），`rtpSendQueue` 紧中继容量由 `16` 收敛至 `5`（P2P/宽带维持 `3`），避免拖拽期堆出 `389–1187 ms` 队列延迟；
  3. **软编与 CPU `yuv444p` 清晰文字须设务实质量上限并全链路统一**：`effectiveVideoBitrateForEncoderWithRelayCap` 对软件编码器按 `0.15 bpp` 封顶（1080p60 `18.66M`、1440p60 `33.18M`），对 CPU `libvpx-vp9` `yuv444p` 按 FPS 比例封顶 `≤ 16M`（1080p60）/ `≤ 24M`（1440p60），硬件编码器（`av1_nvenc`/`av1_qsv`/`av1_mf`）保留 `0.30 bpp`；编码器、pacer **及 `video_rtcp.go` `currentEffectiveBitrateBps()`** 必须全部调用同一上限函数，防止用户设 `bitrate_cap_mbps = 100` 时把 16M/24M 4:4:4 流错算为 `37–66M` 而在轻度丢包/PLI 时误触发 `>32M` 激进砍半；P2P VP9 `qmax` 收紧至 `≥24M: 32` / `≥12M: 34` / `4.8M..12M: 38`；
  4. **跨分辨率清晰度与 4:4:4 `bilinear` SIMD 卸载**：`videoScaleFilter`（覆盖全部原始管道与 `gdigrab`/`x11grab`/Wayland/`avfoundation`）在 1:1 `4:2:0` 走 `fast_bilinear`、1:1 `4:4:4` 走 `bilinear`（与 `accurate_rnd+full_chroma_int` 比特级一致），**凡跨分辨率缩放（`srcW != dstW || srcH != dstH`）统一用 `bicubic`**（1px ClearType 文字清晰度较 `fast_bilinear` 高 `+10–10.6 dB`）；控制端 4:4:4 软解改由 FFmpeg 直出原始 RGBA（`-vf scale=<w>:<h>:flags=bilinear:in_color_matrix=bt709,format=rgba -f rawvideo -pix_fmt rgba`，**禁用 `fast_bilinear` 以防纯白偏绿 `(251,253,251)`**），将 Go 控制器 CPU 降低 `81.2%`；
  5. **12T 顶栏轻量化缓存与拖拽保序不回弹**：12T `session_controller.go` / `session_toolbar.go` 为 `filesReady`/`path`/`remoteWarning` 补齐原子镜像并缓存 `sessionToolbarCache` 快捷键提示与 `compactSessionMeta`，消除逐帧 `cs.mu` 锁与 map 克隆；鼠标按键按住期间（`heldMouseButtonsCount > 0`）的拖拽 `mouse/move` 必须走有序可靠 `DataChannelInput`（在 `orderedInputQueue` 内就地合并连续拖拽移动，并在 `InputPointerUp` 前 `flushPendingDragMove()`、在 `releaseAll()` 清理拖拽状态），彻底消除跨无序/有序通道乱序导致的拖选卡顿与端点回弹。
- **原因**：`v0.0.65`（`1bb2242`）双端实机升级（Apple Silicon Mac mini 12T 控制 Windows 11 `DESKTOP-HME4T6D`，`bitrate_cap_mbps: 100` + `sharp_text_444: true` + `decoder_mode: auto`）暴露五项现场根因：（1）随包精简 FFmpeg 未编入 `rawvideo` encoder/muxer 且 macOS 缺失 `videotoolbox`/`hwdownload`，导致硬解探针回退软解、Go 进程纯软件转 4:4:4 RGBA 叠加 12T 逐帧重建烧掉 `88%` CPU；（2）窄带 TURN `qmax=56 + o=15 + buf/2 + rtpSendQueue(16)` 在连续拖拽时超发击穿 `118%` pacer 堆出 `387–1187 ms` 延迟；（3）`100M` 上限配合 `0.30 bpp` 把 CPU VP9 4:4:4 推到 `66.4M`（实际拖垮 CPU 到 20–30 fps）；（4）`fast_bilinear` 在 `1440p→1080p` 跨分辨率缩放使细小文字掉 `-10 dB` 模糊（且控制端 `fast_bilinear` YUV444→RGBA 导致纯白偏绿）；（5）拖拽时 `mouse/down`/`mouse/up` 走有序 `Input` 而 `mouse/move` 走无序 `Pointer` 导致跨通道乱序回弹。
- **证据**：2026-12-07 `v0.0.65` 实机 `ps aux`（`DeskPeer 88% CPU`、`ffmpeg 48.9% CPU`）与随包 FFmpeg 9.1 对照实测：（1）窄带 TURN 2s 静止→4s 拖拽：`3.2M 1080p60` VP9-c8 `pacerQ 23 → 4`、`maxLat 386.8 → 64.0 ms`（`2.4M` `1187.3 → 65.6 ms`），`coturn` 丢包全档 `0.00%`；（2）P2P `1440p60` VP9-444（`66.4M q34` → `24.0M q32 bilinear`）纯拖拽编码 `81.8 → 114.2 fps`（+40%）、`maxFrame 658.7 → 422.3 KB`（-36%）；（3）`1440p→1080p` ClearType 文本 `fast_bilinear` → `bicubic` 提升 `+10.0 dB`（4:2:0）/ `+10.6 dB`（4:4:4）；（4）控制端 1440p60 4:4:4 `rawvideo rgba` 卸载降 Go CPU `-81.2%`（`657.5 → 123.4 ms`），`flags=bilinear:in_color_matrix=bt709` 实测纯白精确 `(255,255,255)`。回归测试：`internal/repoguard/ffmpeg_minimal_test.go`、`cmd/deskpeer-agent/{video_policy_test,video_pacing_test,video_rtcp_test,video_raw_args_test,video_rtp_*_test}.go`、`cmd/deskpeer/{video_capabilities_test,session_video_ivf_test,session_video_rtp_test,session_pointer_test,session_toolbar_test}.go`。
- **Seen**：1×（2026-12-07）
- **正确做法**：每次新增 FFmpeg 参数/muxer/hwaccel 都必须同步写入精简构建脚本、`release.yml` 冒烟与 `repoguard` 契约测试；窄带 TURN、软编/4:4:4 上限与 RTCP 拥塞门限必须共用同一码率真源；拖拽期指针移动与按下/抬起必须走同一有序通道并在抬起前 flush 末尾坐标。

### L-066 客户端更新日志必须面向终端用户编写并经结构化清洗，严禁将开发 commit 细节或未清洗的双语 Markdown 直接灌入更新弹窗

- **规则**：`CHANGELOG.md` 的 `### 中文` 与 `### English` 自 `0.0.67` 起必须保持终端用户可读（平实一句话描述功能/体验/修复，禁用反引号代码符号、源码路径、系统 API 常量与缩进技术子段落；工程细节须放入 `#### 技术细节` / `#### Technical Details` 或留在 commit/PR/`LESSONS.md`），由 `internal/repoguard/changelog_contract_test.go` 自动守卫；桌面端 12T 与 N4（`cmd/deskpeer/update_notes.go`、`ui_bridge_settings.go`、`ui_n4/updater/drawer.go`、`update_view.go`）、Android（`UpdateAssets.kt`）与 iOS（`AppUpdateChecker.swift`）必须统一做多语言节选、Markdown 清洗、`Downloads`/`技术细节` 过滤以及历史冗长技术子项折叠，严禁 N4 绕过格式化把 `release.Notes` 原文直出到单个 `ui.Text`。
- **原因**：`mygo build` 与 `.github/workflows/release.yml` 直接将 `CHANGELOG.md` 的 `## <version>` 写入 `update-*.json` 和 GitHub Release；历史版本在 `### 中文`/`### English` 中直接堆积了大量 `rawFramePacer`、`WS_DISABLED`、`ERROR_BUSY` 等工程实现细节，叠加桌面 N4 `ui_bridge_settings.go` 漏掉 `selectLocalizedReleaseNotes`/Markdown 清洗（连同中英文双节和 `**`/`\`` 原样渲染）且 12T 仅渲染 `10.5px` 原始 Markdown，导致用户打开客户端更新弹窗像在读 Git commit 日志。
- **证据**：2026-12-07 用户直接反馈“客户端内的更新日志看起来把 commit message 放进来当日志，实际用户根本看不懂”；核查 `cmd/deskpeer/ui_bridge_settings.go:443` 确认 N4 直传 `a.updates.release.Notes`、`update_view.go:425` 未清洗 Markdown，且 `CHANGELOG.md` `## 0.0.65` 混入大量函数名与 Win32 标志位。新增守卫：`internal/repoguard/changelog_contract_test.go`、`cmd/deskpeer/update_view_test.go`（`TestParseReleaseNotesUserFacingAndTechnicalSeparation`、`TestUpdateDrawerN4And12THideRawMarkdownAndOtherLocale`）、Android `UpdateAssetsTest.kt` 与 iOS `DeskPeerCoreVerify` / `DeskPeerCoreTests.swift`。
- **Seen**：1×（2026-12-07）
- **正确做法**：发版写 `CHANGELOG.md` 时始终站在普通用户视角写 3–8 条简短亮点；新增任何桌面 N4/12T 或移动端视图字段时，所有格式化逻辑统一放在共享桥接/解析层，绝不把原始 Markdown 字符串透传给视图。

### L-067 实时流式丝滑度与滚轮手感五大陷阱：`-f rawvideo` 输出端必须显式 `-threads 1`、macOS `Auto` 跳过伪硬解 VP9、`rawFramePacer` 消弭 VSync 前 `DUP` 共振、软编 `libsvtav1` 队列规避与跨端滚轮 DIP 校准

- **规则**：
  1. **FFmpeg `-f rawvideo` 输出端必须显式传 `-threads 1`**：实时解码管道（`videoDecoderOutputRawNV12`、`videoDecoderOutputRawRGBA`、`videoHardwareProbeArgsForRawVideo`）必须在 `-i` 之后、`-flush_packets 1 -f rawvideo` 之前显式附加输出端 **`-threads 1`**，否则 FFmpeg 自动多线程 `rawvideo` 编码器默认锁死 `1.0000` 整帧（在 60fps/慢变化场景引入 `+16.7–260 ms` 粘滞延迟），由真 FFmpeg 测试 `TestRawVideoDecoderFlushesEachFrameBeforeNextFrameArrives` 守门；
  2. **macOS `Auto` 解码模式跳过伪硬解 `VideoToolbox` VP9**：Apple Silicon 无独立 VP9 硬件解码单元（`VTDecoderXPCService` 实测 `p95 = 27 ms` 远慢于片级软解 `4.8 ms`），`preferSoftwareDecoderInAutoForOS`（`cmd/deskpeer/video_capabilities.go`）在 `darwin` `Auto` 模式下对 `VP9` 自动走片级软解，同时保留 `AV1` `VideoToolbox` 硬解及用户手动显式选择 `Hardware`；
  3. **消除 `59.94/60 Hz` 与高频鼠标唤醒触发的 `120 fps` `F0→DUP→F1→DUP` 周期共振**：`cmd/deskpeer-agent/video_pump_policy.go` 在活跃运动态（`!lastWasRepeat`）下严禁在 `nextTick` 前 2 ms 抢跑发重复帧，必须将重复帧截止线推迟到 `repeatDeadline() = nextTick + repeatGrace()`（`repeatGrace = min(3ms, interval/4)`），DXGI/SCK 阻塞读超时经 `maxReadTimeoutMs(capMs)` 向上取整覆盖 `repeatGrace`（杜绝 `16.67 ms` 截断为 `16 ms` 提前醒来吐 `DUP`），并在新鲜帧晚于 `nextTick` 到达时平缓重锚 `nextTick = now + interval`（由 `TestRawFramePacerEliminatesPreVSyncDUPResonance` 覆盖 59.94/60/75/120/144 Hz + 125 Hz 鼠标唤醒）；
  4. **软编 `libsvtav1` 自动选型规避、吞吐门限 `88%` 与 `v0.0.66` 清晰度校准**：`autoVideoCodecForHost`（`cmd/deskpeer-agent/video_encoder_speed.go`）在硬件 AV1（`av1_nvenc`/`av1_qsv`/`av1_mf`）可用时优先保持 AV1，而对软件 `libsvtav1`/`libaom-av1` 在 `autoEncoderSpeed` 落入 `preset >= 9`（禁用 SCM `-8.24 dB`）或像素率 `> 1920×1080×60`（内部线程队列积压 `66–307 ms`）时自动让位 `libvpx-vp9`；`encoderThroughputMinPct` 由 `75%` 提升至 `88%` 及时捕获 50fps 抖动；窄带 TURN（`≤ 4.8M`）VP9 校准为 `qmax=60` + `-undershoot-pct 50 -overshoot-pct 5` + `-max-intra-rate 200`（实测清晰度 `+0.47–0.62 dB` 且队列 `≤ 3`、`coturn` 丢包 `0.00%`），P2P 软编 4:2:0 上限调回 `0.20 bpp`、CPU `yuv444p` 清晰文字调回 `24M`（1080p60）/ `32M`（1440p60），硬件编码保持 `0.30 bpp`；
  5. **跨 OS 滚轮与触控板 DIP 校准及 Wayland 滚轮前先移指针**：`mygo` `InputScroll` 已把有级滚轮刻度换算为 DIP（macOS `40–120`、Windows `99`、Linux `50`），DeskPeer **绝不可**再对 `ev.DY` 乘以 `40`（导致 `13×–40×` 滚飞）；统一经 `scaleInputScrollDelta`（`cmd/deskpeer/session_scroll.go`）换算为标准 Win32 `WHEEL_DELTA`（Windows `120/99`、Linux `120/50`、macOS `1.2` 且保留 `±40` 单行保底；`Precise` 触控板 `1.2` + 亚像素余数累积 + `8ms` 合批，`maxScrollDelta = ±1200`）；Linux Wayland（`internal/input/input_linux_wayland.go`）发送滚轮前必须先 `ydotool mousemove --absolute` 到 `(event.X, event.Y)`。
- **原因**：`v0.0.66` 实机与 FFmpeg 9.1 逐帧时序测量揭露 5 处隐蔽延迟/画质/手感根因：（1）FFmpeg `-f rawvideo` 未指定输出端 `-threads 1` 导致每帧必等下一帧到达才吐出；（2）macOS `VideoToolbox` 对 VP9 走软件桥接 XPC 服务反而拉高 `p95` 延迟 5.6×；（3）`16.67ms` 截断成 `16ms` 叠加 `2ms` 提前重复宽限，在 59.94/60 Hz 下锁相产生 `120 fps` 交替重复帧共振；（4）软件 `libsvtav1` 在 `≥ 1440p60` 内部队列吃掉 4–18 帧并在 M9+ 关停 SCM；（5）对 `mygo` 已缩放的 `InputScroll` 二次乘 `40` 导致单格滚轮发 `1600–4800` `WHEEL_DELTA`（滚飞 13–40 倍），且 Wayland `ydotool` 未在滚轮前更新光标位置。
- **证据**：2026-12-07 本机 FFmpeg 9.1 逐帧刷新与画质实测：（1）`TestRawVideoDecoderFlushesEachFrameBeforeNextFrameArrives/{rawvideo_rgba_444,rawvideo_nv12_hw}` 实证输出 `-threads 1` 在 `stdin` 保持打开、下一帧未到达前立即冲出当前整帧；（2）窄带 TURN `3.2M`/`2.4M` VP9 `q60 u50/o5 i200` 较 `v0.0.66` `q63 u15/o5 i150` 清晰度提升 `+0.47–0.62 dB`（`Q <= 3`、`coturn 0.00%` 丢包），P2P `1080p60` VP9-444 `24M` 较 `16M` 提升 `+4.13 dB`、`1440p60` `32M` 提升 `+1.64 dB`；（3）新增可证伪回归测试：`cmd/deskpeer/session_scroll_test.go`（12 组跨 OS 滚轮与触控板校准）、`cmd/deskpeer/video_capabilities_test.go`（`TestResolveDesktopDecoderBackendSkipsDarwinVP9InAutoMode`）、`cmd/deskpeer/session_video_ivf_test.go`、`cmd/deskpeer-agent/video_stability_test.go`（`TestRawFramePacerEliminatesPreVSyncDUPResonance`）、`cmd/deskpeer-agent/video_encoder_speed_test.go`（`TestAutoVideoCodecForHostAvoidsSVTAV1M9AndHighPixelRateQueueing`、`TestEncoderThroughputTracker88PctThresholdCatches50FPSStutter`）与 `internal/input/input_linux_wayland_test.go`（`TestWaylandWheelMovesPointerBeforeScrolling`）。
- **Seen**：1×（2026-12-07）
- **正确做法**：所有 FFmpeg 实时解码管道必须做“不关 `stdin` 单帧即时吐出”测试而非仅跑离线整段批处理；跨 OS 输入事件换算必须先核对上游 GUI 框架（`mygo`）的原始单位（DIP vs detent）再写标定系数；采集节拍器在运动期必须给 VSync 抖动留出 `repeatGrace` 并向上取整等待毫秒数。

### L-068 窄小无边框浮窗（如 `32×72` 贴边胶囊）严禁挂接 MyGo `.Tooltip(...)`，以免窗内 Tooltip 竖排折行遮挡整个浮窗

- **规则**：MyGo 的 `.Tooltip(...)` 始终在**当前窗口视口内部**绘制并按窗宽换行。凡独立小型无边框悬浮窗（例如 `cmd/deskpeer/host_overlay_dock.go` 折叠态 `32×72` px 贴边胶囊）严禁给子控件挂接 `.Tooltip(...)`；保留 `.Label(...)` 维持无障碍与点击测试定位即可，操作说明应放在展开态宽面板（如 `320px`）中。
- **原因**：在宽度仅 `32px` 的折叠浮窗中，鼠标悬停在顶部拖拽条或主按钮上触发 `.Tooltip(tr("Drag to move"))` / `.Tooltip(tr("Open remote session controls"))` 时，MyGo 将中文提示气泡强行塞进 `32×72` 窗口内，导致文字按单字竖排折行并裁切（`拖\n动\n...`、`展\n开\n远\n程\n...`），完全遮挡 Logo 与状态圆点。
- **证据**：2026-12-07 用户实机截图反馈被控端折叠悬浮条悬停后出现竖排裁切文字遮挡；移除折叠胶囊两处 `.Tooltip(...)`（保留 `.Label(...)`）并新增无头悬停回归单测 `TestHostOverlayCollapsedDockHoverDoesNotRenderClippedTooltip`（`Move` + `Advance(2s)` 校验悬停不新增 Tooltip 文本、不叠加亮色气泡像素且点击展开不受影响）。
- **Seen**：1×（2026-12-07）
- **正确做法**：给任何独立子窗口加 `.Tooltip(...)` 前先核对窗口最小宽高；窄小浮窗/胶囊一律禁用窗内 Tooltip，只用图形反馈（hover 高亮）+ `.Label(...)`。

### L-069 窄带 TURN 5 秒周期关键帧会令 SVT-AV1 与 VP9 同时周期性砸回 `21 dB` 模糊；须升至 20 秒 GOP + 3-PLI 恢复联动、放宽窄带 SVT-AV1 VBV/QP、禁止 `Auto` 落入 `p9`（关 SCM）并解除 P2P 大帧 `90ms` Pacer 截断

- **规则**：
  1. **20 秒周期 GOP + 3-PLI 恢复联动**：`cmd/deskpeer-agent/video_policy.go` 周期关键帧间隔采用 **20 秒**（`keyframe := min(max(fps*20, 600), 2400)`），在零丢包或 NACK 可恢复链路上彻底消除每 5 秒一次的周期性呼吸模糊（并把 P2P VP9 4:4:4 1+ MB 双帧尖峰频率降低 4×）；同时将 `cmd/deskpeer-agent/video_rtcp.go` 的 `rtcpPLIStormThreshold` 调整为 `3`（`rtcpPLIStormWindow = 8s`，保留 3s 启动稳态期与 `recentLoss >= 5%` 才砍半码率门控），确保真实不可恢复丢包仍在 ~3–4s 内快速重启出关键帧而不必等待 20s；
  2. **窄带 TURN（`≤ 4.8M`）SVT-AV1 与 VP9 差异化护栏**：SVT-AV1 窄带 VBV/QP 从 `buf-sz=300:max-qp=60:max-intra-bitrate-pct=300` 校准为 `buf-sz=600:buf-initial-sz=300:buf-optimal-sz=400:overshoot-pct=5:max-qp=52:max-intra-bitrate-pct=800`（随包 FFmpeg 实测 2.4M/60 滚动下限 `+22.7 dB`、关键帧 `+14.7 dB`、队列深度与延迟均低于旧值且 `coturn` 20 KB 令牌桶 `0.00%` 丢包）；VP9 窄带必须**保留** `qmax=60 / undershoot=50 / overshoot=5 / max-intra-rate=200 / bufsize=max(br/8,250k) / aq-mode=3` 严控拖拽超发（实测放宽 `qmax=52` 会触发 `1.33×` 超发与 1.2s 堆积，而保留紧 VBV 仅靠 20s GOP 即可把超发压至 `1.04×` 同时稳态提升 `+5.2 dB`）；
  3. **禁止运行期 `Auto` 从 SVT-AV1 `p8` 降入关 SCM 的 `p9`，并升级 `av1_nvenc` 与 BT.709 色彩标签**：`cmd/deskpeer-agent/video_rtp_common.go` 在 `encoderThroughputTracker` 触发降档且 `shouldSwitchSVTAV1ToVP9OnStepDown` 为真时直接切至 `libvpx-vp9` 而非停留在关 SCM（`-8.2 dB`）的 `preset 9`；`av1_nvenc` 从最低画质 `-preset p1 -tune ull` 升级为 `-preset p4 -tune ll -rc cbr -spatial-aq 1 -zerolatency 1`；SVT-AV1 附加 `color-primaries=1:transfer-characteristics=1:matrix-coefficients=1:color-range=0`，其余非 VP8 编码器附加 `-color_primaries bt709 -color_trc bt709 -colorspace bt709 -color_range tv`；
  4. **解除 P2P 大关键帧 `90ms` Pacer 截断并补齐桌面端清晰度诊断**：`rtpStreamPacer` 为 `largeBurstActive` 大关键帧（`> 120 KB` / `> 100` 包）设置 `largeFrameMaxBacklog = max(maxBacklog, 350ms)`，避免 1+ MB 4:4:4 关键帧在 90ms 截断后尾包失控倾泻；桌面端 12T 与 N4 诊断面板及 Markdown 导出新增「显示缩放」百分比与「清晰度提示」（主动告知用户窄带 TURN 限速/关 4:4:4 或窗口缩放 `< 95%`）。
- **原因**：`v0.0.67` 实机仍反馈“老是不够清晰，要么就是一下模糊一下清晰”。结合本机 `ui-prefs.json`（`default_turn=true`、`default_codec=av1`、`sharp_text_444=true`）与 `window-state.json`（远控窗 `1238×1014` → 画面缩放 `65%`/`48%`），并用随包 FFmpeg 9.1 实测证实：5 秒强制关键帧叠加 `v0.0.65/66` 窄带极紧 VBV/QP 边界同时把 SVT-AV1 与 VP9 每 5 秒砸回 `21 dB` 并拖出 2–3s 慢恢复；P2P 大关键帧受 90ms `maxBacklog` 截断；且旧诊断面板不提示 TURN 限速或窗口缩放。
- **证据**：2026-12-07 随包 FFmpeg 9.1（SVT-AV1 v4.3.0 / libvpx-vp9）12s 1080p60 交互流 + `coturn` 20 KB 令牌桶对照：`2.4M` SVT-AV1 `v67 (g300 b300 qp60 i300)` `drag=31.9/56.5 dB, f300=31.4 dB, Q=8, lat=131.7ms` → 新配置 `(g1200 b600 qp52 i800)` `drag=54.6/67.0 dB (+22.7/+10.5 dB), f300=68.8 dB, Q=6, lat=97.1ms, drop=0.00%`；`2.4M` VP9 `v67` `avg=1.13x, drag=19.3/27.2, +2s=28.9` → `g1200` `avg=1.04x, drag=27.9/29.9 (+8.6 dB min), +2s=34.1 (+5.2 dB), drop=0.00%`；SVT-AV1 色彩标签实测由 `bt709/unknown/unknown` 升级为 `yuv420p(tv, bt709)`。新增回归单测：`TestShouldSwitchSVTAV1ToVP9OnStepDownPreventsSCMOffPreset9`、`TestRTPStreamPacerDoesNotClampLargeP2PKeyframeAt90ms`、`TestClarityDiagnosticHintForState`、`TestSessionDiagnosticsDrawerShowsScaleAndClarityHintIn12TAndN4`。
- **Seen**：1×（2026-12-07）
- **正确做法**：凡收紧窄带 VBV/QP 抑制拖拽延迟后，必须补跑“含周期关键帧的跨 5–10 秒静止+滚动交互流逐帧 PSNR 曲线”，同时校验拖拽延迟与关键帧恢复曲线，不可只看单次整段平均码率。

### L-070 同机桌面端与 `DeskPeerService` 绝不可共享单次旋转 Refresh Token；永久 401 须主动释放锁退避并由独立会话接口解耦

- **规则**：
  1. **同机独立会话链（`POST /api/v1/auth/agent-session` + `Independent: true`）**：桌面端 `DeskPeer.exe`（`%APPDATA%\DeskPeer\session.json`）与 Windows 服务 `DeskPeerService -> deskpeer-agent.exe`（`C:\ProgramData\DeskPeer\service-session.json`）必须持有各自独立的刷新令牌链。桌面端在交互登录、服务启用/修复或 `service-session.json` 缺失/旧版/标记失效时调用 `POST /api/v1/auth/agent-session`（Bearer `AccessToken`）为服务签发独立会话并标记 `Session.Independent = true`（仅当旧版服务端返回 `404/405` 时才平滑回退共享写入）；常规 `persistSession()` 与 `shouldOverwriteServiceSession` **严禁**用桌面端非独立凭证覆盖已有独立服务会话；`restoreSavedSession()` / `refreshWithFallbackLocked()` 遇到 `Independent: true` 兄弟凭证时 **严禁** 抢先接管或消耗服务的单次刷新令牌，仅在 `session.json` 丢失且兄弟 `AccessToken` 有效时优先用 `/agent-session` 无损衍生新桌面端会话，并在 `signOut()` 时同时吊销桌面端与独立服务会话。
  2. **永久 401 防僵尸锁死锁（`agentExitAuthExpired = 4` + 退避 + `<1s` 指纹唤醒）**：`deskpeer-agent`（`cmd/deskpeer-agent/auth_guard.go` / `main.go`）遇到连续 `3` 次永久 `401`（`errAgentSessionExpired`）且磁盘 `sessionPath` 未发生变化时，若以 `LocalSystem` 运行须写入 `service-auth-status.json` 标记，随后必须主动退出并经 `defer releaseLock()` 释放 `deskpeer-agent.lock`，以专用退出码 `agentExitAuthExpired = 4` 退出（同时桌面端 `waitManagedAgent` 对 exit code 4 也不盲目重启）；`cmd/deskpeer-service/runner.go` 识别退出码 `4` 后进入长退避（默认 `60s` 起、指数退避封顶 `5m`），避免无意义高频打爆服务端 `401` 日志，一旦 `pollInterval`（默认 `750ms`）检测到 `service-session.json` 指纹更新即清零退避并在 `1s` 内拉起新凭证的 `deskpeer-agent.exe`。
  3. **取消 `windowsServiceMatchesCurrentInstall()` 对凭证同步的误拦截，并联动 `host_health.go` 暴露同步/失效状态**：只要 `winlock.IsServiceRunning()` 为真且服务凭证缺失/未独立/过期，桌面端均必须执行 `ensureWindowsServiceSession` 写入 `service-session.json`（保留 `!windowsServiceMatchesCurrentInstall()` 仅用于阻止盲目接管停止用户态兜底 Agent）；写入失败错误 `winServiceSyncErr` 与 `service-auth-status.json` 的 `auth_expired` 状态直接映射为 `hostHealthWinServiceSyncFailed` / `hostHealthWinServiceAuthExpired`，提供优先免 UAC（无权写入时再降级 UAC 修复 DACL）的一键「同步服务凭证」修复路径。
- **原因**：生产日志实锤：用户在 Windows 开启 `DeskPeerService` 后桌面端某次旋转了单次使用的 refresh token（`R1 -> R2`），但 `service-session.json` 因共享令牌竞争或 `windowsServiceMatchesCurrentInstall()`/SCM 查询拦截未能同步；之后长达 11.5 小时里 `LocalSystem` 托管的 `deskpeer-agent.exe` 每 30 秒空转刷新连续打出 215 次 `401` 且永不退出也不释放 `deskpeer-agent.lock`，而用户态兜底 Agent 又因 `instance_lock.go` 禁止非提权进程抢占 `IsSystem=true` 的锁立即以 `exit_code=3` 退出，导致即使重启桌面端续期 `R2 -> R3`，本机被控端依然永久离线直到手动重新安装/重启服务。
- **证据**：2026-12-07 修复并补齐三层可证伪回归 + `-race` 验证：`TestIssueAgentSessionDecouplesDesktopAndServiceRefreshChains`（`internal/server`）、`TestIssueAgentSessionAndRevokeSessionTokensPreserveClientTokens`（`internal/client`）、`TestServiceAuthStatusLifecycleAndFingerprintInvalidation`（`internal/winlock`）、`TestAgentAuthFailureGuardResetsOnDiskChangeAndTransientErrors` / `TestRefreshAgentSessionDistinguishesTransientErrorsFromPermanent401` / `TestRunAccountSignalLoopReleasesLockAndExitsOnConsecutive401` / `TestRunAccountSignalLoopRecoversWhenSessionUpdatedBeforeThird401`（`cmd/deskpeer-agent`）、`TestSessionRunnerAuthExpiredLongBackoffAndInstantWakeOnSessionUpdate` / `TestSessionRunnerAuthExpiredSkipsBackoffWhenSessionAlreadyUpdatedOnExit` / `TestSessionRunnerDefaultPollWakesWithinOneSecondOnSessionChange`（`cmd/deskpeer-service`）、`TestEnsureWindowsServiceSessionMintsIndependentTokenDecoupledFromDesktop` / `TestEnsureWindowsServiceSessionUpgradesLegacySharedClearsAuthExpiredAndFallsBackOn404` / `TestRestoreSavedSessionDecouplesIndependentServiceSession` / `TestSignOutRevokesBothDesktopAndIndependentServiceSessions` / `TestReconcileWindowsServiceAgentSyncsWhenProcessRunningDespiteInstallMismatch` / `TestShouldRespawnManagedAgentStopsOnAuthExpiredExitCode` / `TestEvaluateLocalHostHealthWindowsAuthExpiredAndSyncError`（`cmd/deskpeer`）。
- **Seen**：1×（2026-12-07）
- **正确做法**：所有同机多进程/多权限上下文的后台守护进程必须持有独立认证会话链路；后台守护进程遭遇不可恢复认证失效必须有界重试后释放实例锁并退避，禁止无限空转占锁阻塞兜底链路。

### L-071 远控端到端清晰度、流畅度与平滑度护栏：RTP 时钟锚定、ABR 触底防锁死、全链路整形与零重组/零回退铁律

- **规则**：
  1. **RTP 90kHz 时钟墙钟锚定 + 零播放延迟头扩展**：`internal/videostream/packetizer.go` 的 `PacketizeAt` 必须锚定固定墙钟基准 `baseTime`（碰撞仅 `+1` tick、超 1s 空闲重锚），严禁在 `< 2ms` 微突发时重复累加 `p.step` 导致 RTP 时钟永久超前墙钟漂移；视频 SDP 统一注册并下发 `http://www.webrtc.org/experiments/rtp-hdrext/playout-delay` (`0,0`)，移动端同步启用 `WebRTC-ZeroPlayoutDelay`。
  2. **ABR `scale` 触底禁空转 + 全档位 TURN 含 NACK 重传线速整形**：`cmd/deskpeer-agent/video_rtcp.go` 调整码率前必须校验 `newBps != oldBps` 且动态按 `ceil(minVideoBitrateBps * 100 / baseBps)` 封底 `scale`/`bitrateCeilingScale`，防止触底时连续无意义重启与 6–24 分钟锁死；所有 `relay && relayCapBps > 0`（含 `> 6 Mbps` 宽带 TURN）均套用 `94%` 线速上限，并在 `nack.Responder` 下层通过 `internal/session/wire_pacer.go` 让 NACK 重传共享同一令牌桶；`video_policy.go` 对 VP9/VP8 禁用 `-error-resilient 1` 并为 VP8 对齐 BT.601。
  3. **桌面控制端防死锁、防 4.5s 丢包冻屏与防主线程 `halveInto` 卡顿**：`cmd/deskpeer/session_video_rtp.go` 的卡死看门狗必须在独立协程运行，RTP 收包与阻塞 `stdin.Write` 通过有界 IVF 队列解耦；等关键帧期间 PLI 重试对齐 Agent `1s` 门控（`1050ms`），P2P 重排上限放宽至 `250ms`（保障两轮 NACK）；4:4:4 缩屏 `shrink >= 1.95` 在后台 FFmpeg `lanczos` 预缩以避开 MyGo 主线程标量 `halveInto()` 阻塞，并按真实显示 DPR 计算清晰度缩放诊断；指针 `Seq` 分配必须在持有 `cs.pointerMu` 期间完成，防止点击瞬间光标回拉。
  4. **移动端尊重 `auto` 主机选档、VideoToolbox 缺参考帧可恢复、60–120Hz 零整屏重建与原生纹理缩放**：Android `SessionEngine.kt` 与 iOS `WebRTCSessionEngine.swift` 在 `auto` 模式下严禁覆盖被控端 `autoVideoCodecForHost` 选出的 VP9 或误报回退；iOS `VideoToolboxDecoderFactory.swift` 必须将非关键帧 `-17694` (`kVTVideoDecoderReferenceMissingErr`) 与 `-8969` 视为 `webRTCCodecOKRequestKeyframe` 可恢复错误而非永久切 CPU 软解；Android/iOS 的 60–120Hz 触控/光标/缩放状态必须隔离至叶子节点或原生 `CALayer`、采用 GPU 原生纹理采样缩放，并保障点击/滚轮携带单调 `seq` 与 Android 90/120Hz `preferredDisplayModeId` 申请。
- **原因**：`v0.0.68` 全链路 CR 暴露出多端交互叠加的隐蔽卡顿与发糊根因：Agent `PacketizeAt` 微突发时钟漂移、ABR 1 Mbps 触底空转重启、NACK 绕过 TURN 桶触发雪崩、桌面端 `stdin` 同步阻塞死锁看门狗与 `2s × 3-PLI` 造成单丢包 4.5–5.5s 冻屏、4:4:4 `shrink >= 2` 主线程 CPU `halveInto` 卡顿、移动端 `auto` 覆盖被控端策略以及 iOS `-17694` 单丢包永久退回软解。
- **证据**：2026-12-07 全链路 CR 与回归测试：[`internal/videostream/packetizer_test.go`](internal/videostream/packetizer_test.go)、[`internal/session/wire_pacer_test.go`](internal/session/wire_pacer_test.go)、[`cmd/deskpeer-agent/video_rtcp_test.go`](cmd/deskpeer-agent/video_rtcp_test.go)、[`cmd/deskpeer-agent/video_stability_test.go`](cmd/deskpeer-agent/video_stability_test.go)、[`cmd/deskpeer/session_video_cr_fix_test.go`](cmd/deskpeer/session_video_cr_fix_test.go)、[`cmd/deskpeer/rtp_order_test.go`](cmd/deskpeer/rtp_order_test.go)（`4.76 ns/op, 0 allocs`）、[`android/app/src/test/java/top/syngnat/deskpeer/core/session/MobileMediaCrFixTest.kt`](android/app/src/test/java/top/syngnat/deskpeer/core/session/MobileMediaCrFixTest.kt)、[`android/app/src/test/java/org/webrtc/LowLatencyVideoDecoderSelectionTest.kt`](android/app/src/test/java/org/webrtc/LowLatencyVideoDecoderSelectionTest.kt)、[`ios/DeskPeerCore/Tests/DeskPeerCoreTests/DeskPeerCoreTests.swift`](ios/DeskPeerCore/Tests/DeskPeerCoreTests/DeskPeerCoreTests.swift)。
- **Seen**：1×（2026-12-07）
- **正确做法**：任何远控媒体/输入改动须同时核对 Agent + Desktop + Android + iOS 四端契约，并运行全量 `go test ./...`、`go vet ./...`、`repoguard`、Android `testDebugUnitTest lintDebug` 与 iOS `DeskPeerCoreVerify`。

### L-072 远控第二轮深度护栏：原始管线去 `-fflags nobuffer` 保首帧、桌面看门狗盯每解码器 `decodedFrames` 与 `.Draw()` 局部重绘、移动端软解 `eglBase` / FBO 静屏缩放 / iOS 后台硬解保护与真实 `WebRTC-ZeroPlayoutDelay` 语法

- **规则**：
  1. **FFmpeg 原始视频输入严禁使用 `-fflags nobuffer`**：实测 FFmpeg 9.1 在 `-f rawvideo` / `-f yuv4mpegpipe` 前传 `-fflags nobuffer` 会静默丢弃 `PTS=0` 首帧（Wayland 静屏多等 `500ms`）；必须改为 `-probesize 32 -analyzeduration 0` 以实现第 1 帧零缓冲即出关键帧。
  2. **线速整形可中断防满债同步突发 + RTT 自适应 NACK + 采集保活**：`internal/session/wire_pacer.go` 须支持编码器重启立即唤醒 `Reset()`、超过 `150ms` 线债直接丢弃超额重传包避免并发 NACK 同时苏醒打爆 TURN 桶；`nackPacerInterceptor` 冷却必须按实测 RTT 自适应（`clamp(rtt+10ms, 25ms, 150ms)`，持续 `~1s`）；macOS SCK 与 Windows DXGI 采集流在 `liveSession` 维度按配置键保活并种子缓存静屏帧，消除 ABR/PLI 重启 500–1500ms 冷启动；SCK `minimumFrameInterval` 须留 ~5% VSync 抖动裕量（`1000/(fps*1050)`）；`RTPMTU` 降至 `1160` 兼容 IPv6 1280 最小 MTU。
  3. **桌面看门狗必须盯每解码器 `decodedFrames`，视频舞台走 MyGo `.Draw() + p.AnimationFrame()` 局部重绘**：严禁拿 UI 主线程 `renderedFrameCount` 作为解码器健康探针——窗口最小化/遮挡/切桌面时 MyGo `holdFrame()` 暂停界面重绘会在 6–18 秒内误杀健康解码器并永久拉黑硬解；`feedVideoRTP` 退出前必须 `cancel()` 解除 `stdin.Write` 死锁；视频舞台通过 `.Draw()` + `p.AnimationFrame()` 触发 `engine.repaintParts()` 避开 60–120Hz 整窗重建并直接读取 `p.Scale()`；4:2:0 与 4:4:4 缩屏 `shrink >= 1.95` 统一后台 `lanczos` 预缩（软件 4:2:0 直出 `rawvideo nv12`）；单帧到达零人为滞后（`count == 1 && !hasPending` 立即上屏）。
  4. **移动端软解常驻 `eglBase`、静屏 FBO/原生 Metal 缩放、iOS 后台硬解门控与真参数语法**：Android 视频会话无论 `DecoderMode` 均须初始化 `eglBase`（防止软解黑屏）、`SurfaceView` + `Surface.setFrameRate()` + 原子 `TransformState` + 离屏 FBO 保障静屏 120Hz 缩放、120Hz 屏默认 60fps 保持 120Hz 整数倍刷新、硬解按分辨率查询 `getSupportedFrameRatesFor` 并分级回退；iOS 切后台必须通过 `VideoToolboxLifecycleGate` 静默丢帧保护硬解不被 `-12903/-12911` 永久打死、自定义零拷贝 `ZoomableMetalVideoView` 替代放大低分 `RTCMTLVideoView`、指针背压先于去重判断防丢尾包；双端 `WebRTC-ZeroPlayoutDelay` 必须使用真实参数语法 `min_pacing:0ms,max_decode_queue_size:4`（`Enabled` 在 libwebrtc 中为无效空操作）。
- **原因**：`v0.0.69` 第二轮全链路深度 CR 结合 FFmpeg 9.1 实测、MyGo `v0.10.0` 源码、`libjingle_peerconnection_so.so` 符号核验与 Metal 实测编译，暴露出第一轮遗留与深层架构短板。
- **证据**：2026-12-08 新增与回归验证：`TestVideoRawAndY4MPipePreserveFrameZero`、`TestDarwinWarmCaptureCacheReusesSeedsStaticDesktopAndInvalidates`、`TestDXGIWarmCaptureCacheReusesSeedsAndInvalidates`、`TestNACKPacerRTTAdaptiveCooldownAndPersistence`、`TestSCKMinimumFrameIntervalProvidesVSyncHeadroom`、`TestRTPMTUFitsIPv6MinimumMTUWithExtensionsAndOverhead`、`cmd/deskpeer/session_video_cr_r2_test.go`、`MobileMediaCrFixTest.kt`、`LowLatencyMediaCodecWrapperTest.kt`、`DeskPeerCoreVerify` 与本机 Metal 着色器编译验证。
- **Seen**：1×（2026-12-08）
- **正确做法**：凡涉及 WebRTC field trial、FFmpeg 原始输入标志、UI 渲染看门狗或平台硬件编解码生命周期改动，务必对照底层库源码/实测验证而非凭经验假设参数生效。

### L-073 桌面远控严禁以持续 `p.AnimationFrame()` 驱动高刷空转（`PointerMove` 会击穿局部重绘），被控端编码后缓冲须 ≤ 2 帧、SVT-AV1 禁用越界 `:lp`、VP9 4:4:4 禁用 `-aq-mode 3`、TURN 线速整形禁丢主视频包且显式 AV1 不得被 4:4:4 静默劫持

- **规则**：
  1. **桌面端视频呈帧严格由新视频帧驱动，严禁持续挂起 `p.AnimationFrame()` 空转**：MyGo `v0.10.0`（`ui/input.go`）在每次 `PointerMove` 都会清空 `rt.redraw = false`，若 `drawVideoStage` 在 250 ms 空闲窗口内持续调用 `p.AnimationFrame()`，高刷屏（100–240 Hz）上只要移动鼠标就会把所有空 VSync 全部强制退化为 100–240 Hz 完整 `rt.runFrame()` 整窗重建。必须保留 `.Draw()` 读取 `p.Scale()`，但仅在 `hasPendingVideoFrame()` 为真时才追加一次 `p.AnimationFrame()`，常规呈帧由 `stageVideoFrame()` 经 `redrawQueued` 合批按真实解码帧到达触发，并配带 `PointerMove` 的交互态回归单测。
  2. **被控端编码后 `stampedQueue` 严禁深缓冲（`ivfStampQueueCapacity <= 2`）与单写者 FPS 诊断**：编码后的 P 帧无法丢弃，16 帧 `stampedQueue` 会把 P2P 积压从 3 帧拉大到 19 帧（317 ms 悬停拖尾）并推迟背压上报；同时 `telemetryLoop` 不得与 `videoDisplayLoop` 竞写 `cs.renderedFPS`（仅在视频停滞 ≥ 2s 时清零 `renderedFPS`/`decodedFPS`），消除错位时间窗口导致的 `83 / 59 fps` 假象。
  3. **编解码参数与显式选档必须经真 FFmpeg 实测校验**：`libsvtav1` 的 `lp` 参数是 `[0-6]` 并行等级而非 CPU 线程数，严禁传入 `encoderThreads()`；`libvpx-vp9` 的 `-aq-mode 3 -sharpness 2` 仅用于 4:2:0，严禁用于 `profile=1`（4:4:4），否则在 P2P 触发 +17%–33% CBR 码率超标与 11%–37% 掉速；硬件 AV1 单帧探测（`hardwareProbeArgs`）必须使用 P2P 码率（`8 Mbps`）避免窄带 `bitrate/8`（500 Kbps）VBV 误杀硬编；`sharp_text_444` 仅在编码器偏好为 `Auto` 时自动选择 `VP9`，严禁静默覆盖用户显式选择的 `AV1`/`VP8`。
  4. **TURN `videoWireRateLimiter` 绝不可静默丢弃主视频 RTP 包**：`videoWirePacerInterceptor` 位于 `nack.ResponderInterceptor` 下层，必须按 RFC 3550 16 位序号回绕区分新发主包（`int16(seq-maxSeq) > 0`）与 NACK 重传包（`<= 0`）；超出 `150 ms` 线债时仅丢弃超额 NACK 重传包，主视频包始终限速送出。
- **原因**：`v0.0.70` 发布后用户实机（Apple M4 + `27E2N1500` 100 Hz 屏控 Windows `DESKTOP-P68O8P6`，16.4 ms P2P 零丢包）反馈在 `VP9 4:4:4` 与 `AV1` 下均出现「鼠标移到按钮上高亮明显延迟、鼠标一动狂掉帧」，诊断显示 `Presented / Decoded = 83 / 59 fps` 且切 AV1 被 4:4:4 劫持回 VP9。逐行核对 `aeca9e5..c753c46` 与 MyGo `v0.10.0` 源码并辅以本机 FFmpeg 9.1 实测坐实以上全部根因。
- **证据**：2026-12-08 现场诊断报告 + FFmpeg 9.1 实测（SVT-AV1 `lp=9` 报 `[0-6]` 越界告警；VP9 4:4:4 `-aq-mode 3 -sharpness 2` 实测超标 `+17.4%..+32.7%` 与掉速 `-11.2%..-37.1%`）与回归单测：`TestVideoStagePartialRepaintAnimationFrameIdleAndPainterScale`（含 `interactive=true` + `PointerMove` + `effectiveSharpText444`）、`TestVideoEncoderArgsUseIVFAndAvoidAV1BitrateOverride`（校验无 `lp=`、4:4:4 无 `-aq-mode 3`、8M 探针与 `ivfStampQueueCapacity <= 2`）、`TestApplyVideoSettingsSharpText444OnHighBWTURNAndScaleReset`（显式 AV1 不被劫持）、`TestVideoWireRateLimiterNeverDropsPrimaryPacketsWhileDroppingExcessNACK`。
- **Seen**：1×（2026-12-08）
- **正确做法**：凡引入连续渲染循环、前置 FIFO 队列、编码器新参数或拦截器丢包策略，必须同时用交互态输入事件、真实 FFmpeg 码率/告警输出与主包/重传包区分单测做端到端核验。

### L-074 独立辅助悬浮窗禁止写死单一深色主题或微缩尺寸，必须随 `appearance` + `ThemePreset`（12T/N4）实时同步并保持清晰可辨的尺寸与字号

- **规则**：桌面端独立原生悬浮窗（如被控端侧边悬浮窗 `hostSessionWin`）严禁硬编码单一深色底板（如 `darkPalette` + 固定深色 `BackgroundColor`）或亚 12px 字号与过窄贴边胶囊（`34×68`）；其配色与原生窗口 `BackgroundColor`（`light-dark(...)` 或显式色值）必须同步解析当前 `appearance`（浅色/深色/跟随系统）、系统 `HighContrast` 及 `ThemePreset`（`12T` 走 `lightPalette`/`darkPalette`，`N4` 走 `internal/ui/desktop/styles.Resolve` 令牌），并在 `setAppearance`、`applyAccountPreferences` 与窗口展示路径调用 `syncHostOverlayWindowTheme()` 实时刷新；贴边收起态胶囊须保证清晰易见与可点击尺寸（≥ `48×96`，推荐 `52×104`），同时遵循 `L-068` 不在窄小折叠胶囊内挂接 `.Tooltip(...)`，展开面板所有正文/状态/按钮字号严格遵守 `L-029` 整数 `≥ 12px`。
- **原因**：`08cdc8f` 为修复 Windows 11 圆角双层边框将 `host_overlay_dock.go` 收紧为 `34×68` 贴边胶囊并把 `hostOverlayPalette`、`BackgroundColor` 与按钮悬停/拖拽点全部写死为 `#1B1821` 暗夜紫；导致在浅色模式或 N4 浅色陶瓷主题下：（1）高分屏右侧边缘 `34×68` 胶囊（内含 `16px` 图标与 `5px` 圆点）小到几乎看不清；（2）展开后仍是固定深色紫黑面板、完全不跟随当前浅色/N4 主题色，且状态/审计文字使用 `10px`/`10.5px` 偏小发虚。
- **证据**：2026-12-08 用户实机截图反馈“被控端画面的悬浮窗太小了吧都快看不清了，展开之后发现没跟随当前主题色”；核查 `cmd/deskpeer/host_overlay_dock.go:16-24,233,246-263,307-354,403-506`、`cmd/deskpeer/theme.go:376-387` 与 `cmd/deskpeer/account_sync.go:186-218` 确认硬编码 `34×68`、`darkPalette`、`#1B1821` 以及 `setAppearance`/`applyAccountPreferences` 未同步刷新 `hostSessionWin`。
- **Seen**：1×（2026-12-08）
- **正确做法**：所有独立原生窗口（`a.win`、`sessionWin`、`hostSessionWin`）均统一由主题/外观变化入口同步原生 `BackgroundColor` 并触发重绘；悬浮窗收起态与展开态配色完全由语义 `palette`（12T / N4 × Light / Dark × HighContrast）驱动，禁止裸写仅适配深色的 `ui.RGBA(246, 239, 250, ...)` 或固定 `#1B1821`，并以像素/对比度/尺寸单测覆盖 12T 与 N4 浅深四象限。

### L-075 远程 Agent CLI 严禁硬编码上游易变标志（如 Codex `--full-auto`），须做运行时 `--help` 能力探测、错误单点渲染与工作区受控附件暂存

- **规则**：
  1. **外部 Agent CLI 参数必须运行时探测与版本自适应**：严禁对上游持续演进的 CLI（如 `codex-cli`、`claude`、`agy`、`gemini`）硬编码可能被废弃/更名的审批标志（如 `codex-cli 0.174.0` 已彻底移除 `--full-auto` 并更名为 `--approve-for-me`，直传即 `exit code 2`）；`internal/agentcli` 必须经带缓存的运行时 `--help` 探测（Windows `LocalSystem` 仍经控制台用户令牌隔离）解析实际支持标志，并保持旧目录/旧客户端传入的别名模式（如 `"full-auto"`）向后兼容地映射至实际可用标志（`--approve-for-me` → `--full-auto` → `--sandbox workspace-write`）；非 Windows 后台服务/GUI 启动子进程须确保 `LC_CTYPE=UTF-8`；
  2. **多源流式输出与错误清洗统一兜底**：`claude`/`agy`/`gemini` 流式解析器在未收到增量 `text_delta` 时须回退取 `result.result`/`result.response` 终态文本并提取 `result.errors` 数组；`agy` 解析器须优先解析实机 `{"event":"init"|"step_update"|"result"|"error",...}` 嵌套载荷（以 `step_index` 作为稳定 `tool_id`、读 `step_update.state` 与 `duration_seconds`、识别 `CommandLine`/`Path` 参数）并兼容 Claude 形态与 `AGY_ERROR: {...}`；`codex` 解析器不得把非致命 `item.completed` `{type:"error"}`（如 `Under-development features enabled` 配置告警）作为致命 `AgentEventError` 触发客户端提前丢弃整个 `runID`，仅顶层 `turn.failed`/`error` 才中止流；`stderr` 报错须剥离 ANSI 控制序列且避免与已发 `stdout` 错误事件重复；
  3. **单轮运行错误绝不可在顶部横幅与助手卡片双份重复显示，重试不得污染草稿或偷取未发送附件**：`AgentEventError` / `AgentEventTurnDone(error)` 以及带匹配 `run_id` 的 `AgentMsgError` 归属当前助手气泡（带一键复制与重试按钮，重试须保留原消息附件且不覆盖草稿或清空输入框待发附件），顶部错误横幅仅展示会话/目录/上传/通道级错误；权限模式芯片统一展示本地化可读名称而非裸 CLI 标志名；
  4. **Agent 图片与文件附件必须经宿主机工作区受控暂存且永不信任客户端路径**：附件经现有 `agent` DataChannel 分片上传（`32 KiB` 分片、三端 `bufferedAmount` 背压节流、SHA-256 校验、单文件 ≤ `20 MiB`、单次 ≤ 8 个），宿主机在 `WithActiveConsoleUserFS` + `RejectReparsePointPath` 下写入 `<realCwd>/.deskpeer-attachments/`，配额同时计入在途与已暂存字节且所有上传报错必须回传 `upload_id` 解除客户端上传中阻塞；执行 `AgentMsgRun` 时仅按宿主机内存表解析 `attachment_ids` 并校验工作区一致，Codex 优先经原生 `-i <absPath>` 传图并在提示词中附加工作区相对路径，会话关闭自动清理暂存目录。
- **原因**：用户真机截图反馈远程 Agent 模式发第一句话即报 `agent exited with code 2: error: unexpected argument '--full-auto' found`，且同一大段 CLI 报错同时塞满顶部红色横幅与助手气泡、模式栏裸露 `full-auto`、输入框无法上传图片或文件；进一步实机跑通 `/usr/local/bin/codex`（`0.174.0`）、`/Users/yangguofeng/.local/bin/claude`（`2.1.337`）与 `/Users/yangguofeng/.local/bin/agy`（`1.5.26`）后又揪出：`codex` 每轮都会在 `turn.started` 前发出非致命 `item.completed {type:"error", message:"Under-development features enabled..."}` 被误判为致命 `AgentEventError` 丢弃整轮回复、`agy` 实机使用 `{"event":"step_update","step_update":{...}}` 嵌套协议而非 `"type"` 扁平结构、宿主机上传报错漏带 `upload_id` 导致附件芯片永久卡死上传中，以及重试逻辑漏带/误吞附件。
- **证据**：2026-12-08 本机实测 `/usr/local/bin/codex`（`0.174.0`）、`/Users/yangguofeng/.local/bin/claude`（`2.1.337`）与 `/Users/yangguofeng/.local/bin/agy`（`1.5.26`）完整真实输出流；新增回归测试覆盖：`internal/protocol/agent_cli_test.go`、`internal/agentcli/capabilities_attachments_test.go`（含本机真 `codex`/`claude` 探测与真实 `agy 1.5.26`/`codex 0.174.0` 流回放）、`cmd/deskpeer-agent/agent_cli_uploads_test.go`（含 Pion loopback `upload_id` 报错与在途配额）、`cmd/deskpeer/agent_cli_attachments_test.go`（12T + N4 浅深双主题渲染 + 附件重试不污染草稿/待发队列）、Android `AgentAttachmentsTest.kt`、iOS `DeskPeerCoreTests.swift` & `DeskPeerCoreVerify`。
- **Seen**：1×（2026-12-08）
- **正确做法**：对接任意外部 AI CLI 时，把审批/图片/输出标志都视作可探测能力而非静态常量，并在三端保持「单轮错误归气泡、会话错误归横幅、附件由宿主机按 ID 解析并清理」的统一契约。

### L-076 桌面端 Agent CLI 非视频工作区严禁套用视频黑底 `p.StageBG` 或浅色混暗色代码块，且须收口工具栏层级、区分审批文案并为空回复提供明确引导

- **规则**：
  1. **非视频 Agent 工作区严格跟随主界面浅/深色画布**：12T `renderLegacyAgentStage` 严禁使用远控视频黑底 `p.StageBG`（`#141117`），必须使用 `p.OpaqueBG`（浅色 `#F6F2F9` / 深色 `#17141C`）承托卡片与居中阅读流；N4 浅色模式下的代码块、工具输出、Diff Hunk 与文件预览严禁在浅色卡片内硬套暗黑 `tok.ColorStageSurface`（与浅色 `ColorSuccessSoft`/`ColorDangerSoft` 严重冲突），必须使用随主题自适应的 `kit.Groove`（`styles.SurfaceGroove` + `ColorTextPrimary`/`ColorTextMuted`）。
  2. **禁止多行重复按钮墙与翻译串用**：禁止在顶栏之外叠加 2–3 行重复按钮（如 N4 重复渲染 `History`/`New Chat`/`Diff`）或把未安装 Agent 展开为多枚超宽灰条；Agent 审批策略不得复用宿主机隐私屏的 `"Shield"`（译为「隐私屏」），必须使用独立文案 `"Safety"`（译为「审批」）；12T 的目录/历史/变更/任务/预览/审查/移交面板必须以浮动侧抽屉/弹窗呈现而非内联挤扁聊天区，输入框与模式/附件操作须收敛于同一张底部 Composer 卡片。
  3. **空回复可观测兜底与 Windows BOM 兼容**：`internal/agentcli/parsers.go` 必须剥离行首 UTF-8 BOM（`\ufeff`）避免 Windows CLI 包装脚本破坏 JSON 识别；当助手轮次结束但无文本、无工具且无报错时（如远端被控端仍为旧版 `v0.0.71` 未适配新版 `agy` 嵌套 JSON 协议），气泡内必须展示明确说明（区分旧版被控端提示升级/切原版终端，或提示本次无文本输出）并提供一键切换/重试操作。
- **原因**：2026-12-08 用户实机截图反馈桌面 12T 浅色模式打开远程 Agent CLI 时出现顶栏浅白、主体死黑、满屏刺眼白贴纸按钮、暗灰“方式”字迹难辨、“隐私屏: 均衡”误译以及向未升级 `v0.0.71` Windows 宿主机发“你好”后 13.7s 返回完全空白气泡。
- **证据**：2026-12-08 用户实机截图（`media_1796717642943_f148eb91.png`、`media_1796717744016_5e7acbcb.png`）与本机真实 `agy 1.5.26` 输出核验；重塑 12T 与 N4 桌面 Agent 驾驶舱并新增四象限无头渲染像素与文本回归测试（`cmd/deskpeer/agent_cli_cockpit_test.go`）及渲染截图目检。
- **Seen**：1×（2026-12-08）
- **正确做法**：任何桌面端大页面改造后，必须用 `ui.NewTester` 导出 12T/N4 × 浅/深四象限 PNG 亲自目检背景、文字对比度、按钮分组密度与中文文案，再提交发版。

### L-077 桌面端非 1:1 渲染与 macOS 缩放 HiDPI 不得回落双线性采样，MyGo Kage 消费 NV12 须先 `ui.Canvas` 1:1 转 BGRA，VP9 4:4:4 仅单独开 `-sharpness 2` 且 4K 须放行 60/90/120 FPS

- **规则**：
  1. **桌面端所有非 1:1 缩放与 macOS 非原生 HiDPI 虚拟缩放统一走 GPU Catmull-Rom + 轻度防过冲锐化着色器（仅真实 GPU 窗口启用）**：MyGo `v0.10.0` 默认 `p.Image()` 走硬件双线性过滤（`MTLSamplerMinMagFilterLinear`），而在 macOS 缩放 HiDPI（例如 2K 面板运行 `UI Looks like 2048×1152`、`4096×2304` backing → `0.625×` 缩回 `2560×1440`）下，720p/1080p/2K/4K 全部遭遇双重非整数重采样（实测 2K 文字暴跌 `-21 dB`、锐度掉 `30%–40%`）。凡 `drawPhys != src` 或 `DisplayPanelInfo.IsVirtuallyDownscaled()` 且运行于真实 GPU 窗口（`sharpVideoShaderAllowed()` 排除 `MYGO_GPU=0`、`DESKPEER_SHARP_SHADER=0` 与无头 CPU 光栅器，避免大画布触发 MyGo 纯 Go Kage 解释器每帧秒级卡顿）时（`cmd/deskpeer/session_video_shader.go`），必须经 16-tap `image0At` Catmull-Rom + 局部包络防过冲 CAS 着色器绘制（注意 MyGo Kage `image0Sample` 会展开为 4 次 `__texelAt`，直接 `image0At` 才省带宽）；真原生面板 1:1 则直通 `p.Image()` 零开销。
  2. **MyGo `v0.10.0` `ui/shader` 严禁直接绑定 `UpdateYUV`（NV12）位图**：MyGo `addEffect` 只绑定 `texture(5)`（NV12 的 `R8Unorm` 亮度面）而不绑定 `texture(10)` UV 色度面，直传会导致红/灰无色度错图；对 `bitmapIsYUV == true` 必须按帧代际 `bitmapFrameGen` 先在 GPU 内 1:1 `ui.Canvas.Draw` 转成 `BGRA8Unorm` 再送着色器（4:4:4 RGBA 零拷贝直绑）。
  3. **VP9 4:4:4 仅单独启用 `-sharpness 2`（保持 `qmin=6`、不启用 `-aq-mode 3`）**：真 FFmpeg 9.1 滚动文字压测证明 `qmin=2` 会令 2K 滚动码率暴涨 `+60–62%`，`qmin=2 + -sharpness 2` 会把吞吐打崩到 `9.1 fps`，`-aq-mode 3` 单独开启也会降速；唯独 `-sharpness 2` 独立开启既提速（`38.0 vs 30.3 fps`）又提清晰度（`+0.60–0.68 dB`）。
  4. **P2P 与高带宽 TURN（`≥ 20 Mbps`）放行真 4K（最高 `4096×2400`）与 `60/90/120 FPS`**：`cmd/deskpeer-agent/main.go` 仅对窄带 TURN（`≤ 4 Mbps` → `1080p`）与中带 TURN（`< 20 Mbps` → `1440p`）降分辨率；`video_policy.go` 取消 `> 2560×1440` 锁死 `30 FPS` 的硬限制，补齐 4K P2P 码率基线（`28M @ 60fps`、`36.4M @ 90/120fps`）与 4K 4:4:4 上限（`48M/72M/96M`），并同步 Android / iOS 的 `2K (1440p)` 与 `4K (2160p)` 分辨率档位。
- **原因**：2026-12-08 用户在 `v0.0.71` 下反馈 Mac 控 Windows 720p/1080p/2K 全分辨率不够清晰且文字发虚，并提出 4K 分辨率须支持 60/90/120 FPS；实机 CoreGraphics + FFmpeg 9.1 量化与源码审计一次性定位上述 4 项根因。
- **证据**：2026-12-08 本机 `27E2N1500`（`4096×2304 -> 2560×1440`）FFmpeg 9.1 实测：`160% bilinear -> 0.625x` 跌至 `24.25 dB`（边缘锐度 `70.3%`），`Lanczos + unsharp(0.35)` 拉回至 `31.21 dB`（`+6.96 dB`、锐度 `94.9%`）；单测 `TestDisplayPanelInfoVirtualDownscaleRatio`、`TestSharpVideoShaderCompilesAndPolicyCoversAllScalingCases`、`TestSharpVideoShaderRendersCrispRGBAAndPreservesNV12Chroma`、`TestDiagnosticsReportIncludesStreamResolutionFitModeAndHiDPIPanel`、`TestVideoFrameSizeForCodecAllows4KAndCaps5K`、`TestEffectiveVideoBitrateRespectsUserTargetAndBounds`、Android `MobileMediaCrFixTest` 与 iOS `DeskPeerCoreVerify` 全量通过。
- **Seen**：1×（2026-12-08）
- **正确做法**：桌面端自定义 Kage 着色器必须用 `ui.NewTester` 同时覆盖 RGBA 与 `UpdateYUV`（NV12）彩色帧像素断言；编码调参必须跑静态 + 滚动双场景实测。

### L-078 `v0.1.0` 三大现场回归护栏：高抖动重排/零丢包 PLI 风暴 ABR/FEC 大帧窗口与 Windows MFT 探测、macOS 锁屏原生采集早探针，以及 Windows 隐私黑屏双开与超时孤儿 HWND 隔离

- **规则**：
  1. **高抖动 `rtpReorderer` 超时、PLI 风暴 ABR 防失明、大帧 FEC 交错与 Windows D3D11VA MFT 全枚举**：`cmd/deskpeer/session_video_rtp.go` 的重排超时必须纳入实测抖动（`videoReorderTimeoutForNetwork`：`2*rtt + max(40ms, 3*jitter)`，P2P 上限放宽至 `360ms`、Relay 至 `400ms`）；`cmd/deskpeer-agent/video_rtcp.go` 对高码率 PLI 门限必须使用 `>= 24_000_000`（不得用 `>` 排除 `1080p60 VP9 4:4:4` 的精确 `24 Mbps`）、在 40s 滚动窗口内连续 `>= 2` 次 PLI 风暴时即使 `lastLossPct == 0`（NACK 掩盖晚丢包）也必须降档码率并记录拥塞天花板，且所有编码器重启均须调用 `resetPLIBurstState()`；`video_pacing.go` 收紧 P2P 突发倍率至 `2x` 常规帧 / `1.5x` 大关键帧；FEC 接收端（`cmd/deskpeer/video_native_decoder.go`）必须将 `fecPrimaryRingSize` 提升至 `2048`、缺失序号保留窗 `512`、上限 `256`、重同步阈值 `512`，并在 `onFECPacket` 到达时经 `parityNotify` + `drainRecoverable` 立即主动恢复尾包；发送端按 240 包 FEC 块交错发奇偶校验并对关键帧及 PLI 风暴后流启用 `>= 2..4` RS 分片（同时保持 `0 B/op, 0 allocs/op`）；Windows D3D11VA 解码探测（`internal/media`）必须包含 `MFT_ENUM_FLAG_ASYNCMFT | MFT_ENUM_FLAG_LOCALMFT`、`D3D11_CREATE_DEVICE_VIDEO_SUPPORT`（带 `BGRA_SUPPORT` 回退）、每线程 `CoInitializeEx(COINIT_MULTITHREADED)`、遍历全部候选 MFT、放宽 4:4:4 `AYUV` 预过滤并输出探测失败 HRESULT 日志；
  2. **原生视频管线必须先 `ProbeNativeEncoder` 再开采集，且 macOS 原生采集须原生支持锁屏 `cgdisplay` BGRA**：`cmd/deskpeer-agent/video_native_pipeline.go` 必须在调用 `openNativeVideoCaptureSource` 之前校验 `media.ProbeNativeEncoder(mediaCodec, chroma444)`，否则 macOS 上不支持原生硬编的 `AV1` 在锁屏时会被 `errVideoCaptureTransient` 截胡永不回退 FFmpeg（解锁时也白做 SCK 启停）；同时 `cmd/deskpeer-agent/video_native_capture_darwin.go` 与 `internal/capture/stream_locked_darwin.go` 须通过 `StartLockedDisplayStreamBGRA` 在锁屏期直接输出 BGRA 供 `darwin_vt`（H.264/HEVC 4:2:0 & 4:4:4）编码，并借 `darwinLockMonitor` 在解锁/加锁切换时无感回切 `ScreenCaptureKit`；
  3. **Windows 隐私黑屏严禁 `startHostPresence` 与 `unlock_windows.go` 并发双开，且窗口循环须按代际自毁、每循环隔离状态并禁止超时清零活窗口**：`cmd/deskpeer-agent/host_session.go` 必须把 `deferCurtain` 传入 `maybeAutoUnlockLockedScreen(policy, deferCurtain)`（仅实际延后时才允许解锁协程补开），用 `curtainOpMu` 串行化 `applyPrivacyCurtain`，并在 `sessionClosed` 调用 `maybeAutoLockOnDisconnect()` 前等待在途 `curtainInFlight` 结束并再次关闭黑屏；`internal/privacycurtain/curtain_windows.go` 与 `windows_lifecycle.go` 必须用 `opMu` 串行 `Enable`/`Disable`，将全部 Win32 窗口线程字段收敛进每循环独立 `windowsCurtainLoop` 存入 `curtainInstances`，在 `ShowWindow`/提交前及 `WM_TIMER`/`WM_DISPLAYCHANGE` 内校验 `isStaleGen(myGen)` 立即自毁并 `PostQuitMessage(0)`；`Disable()` 超时绝不可清空 `stopping`/`hwnd`/`done`，`Enable()` 报错仅当 `c.done == done` 才清零。
- **原因**：`v0.1.0` 发布后真实用户同日反馈三大阻塞缺陷：（1）Windows 控 Mac（P2P 34.3ms RTT / 39.26ms Jitter / `VP9 4:4:4 1080p60`）跌至 `1/1 fps` 8.5s 冻屏循环，且 Windows 无法探测到原生 HEVC/H.264 硬解；（2）Android 控锁屏 Mac 一直连不上（0 帧无限重试）；（3）Android 控 Windows 断开自动锁屏后，本机用户解锁出现黑屏（可见鼠标与 Win 菜单，但顶层黑屏窗口未销毁）。
- **证据**：2026-12-08 实机诊断报告与代码审计 + 新增可证伪回归测试：`TestVideoReorderTimeoutForNetworkIncludesJitterHeadroom`、`TestConsecutivePLIStormsStepDownBitrateEvenWithZeroRTCPLoss`、`TestAdaptiveFECParamsWithMinParityAndMultiBlockKeyframeRSRecovery`、`TestVideoFECReceiverLargeKeyframeWindowAndParityWakeRecovery`、`TestWritePooledFrameWithBlockHookInterleavesPerBlockFECAndKeyframeRS`、`TestWindowsD3D11VAMFTPolicyFlagsPrefilterAndCandidateFallback`、`TestRunNativeMediaVideoRunChecksProbeBeforeOpeningCapture`、`TestOpenNativeVideoCaptureSourceSupportsLockedScreenBGRAAndUnlockTransition`、`TestLockedDisplayStreamBGRAFrameSizeAndDelivery`、`TestWinCurtainCoreConcurrentEnableDisableSerializesAndNeverOrphans`、`TestWinCurtainCoreDisableTimeoutPreservesStateAndSelfDestructsStaleGen`、`TestWinCurtainCoreEnableErrorDoesNotClobberNewerLoop`、`TestShouldApplyDeferredPrivacyCurtainPreventsDoubleEnable`、`TestSessionClosedWaitsForInFlightCurtainBeforeAutoLock`。
- **Seen**：1×（2026-12-08）
- **正确做法**：凡涉及实时重排/ABR/FEC 阈值修改必须覆盖高抖动与零 RTCP 丢包场景并验证 0-alloc 基准；原生采集入口必须先做编码器能力探针再开设备并覆盖锁屏/解锁双向切换；Win32 顶层窗口生命周期必须按代际严格隔离每线程状态并用跨平台 `-race` 状态机测试覆盖并发与超时路径。

### L-079 Windows 原生 Route B 60fps 死黑屏六连环与全端回退护栏：禁止对 NV12 调用 `UpdateSubresource`、MFT 须设 `SetCurrentLength` + `Flush` + FIFO 队列 + 多 GPU 枚举、DXGI 须判 `LastPresentTime` 并接黑屏守卫，Android 首帧前禁显示目标 FPS

- **规则**：
  1. **严禁对平面 `DXGI_FORMAT_NV12` `D3D11_USAGE_DEFAULT` 纹理调用 `UpdateSubresource`**：D3D11 对平面 NV12 的 `UpdateSubresource` 会静默丢弃为空操作（导致整帧纯黑）；`internal/media/com_windows.go`（`d3d11CPUUploader`）必须通过配对的 `D3D11_USAGE_STAGING`（`D3D11_CPU_ACCESS_WRITE`、`BindFlags: 0`）执行 `Map(WRITE)` → 按 `mapped.RowPitch` 拷贝 Y 与 `mapped.RowPitch * h` 偏移的 UV → `Unmap` → `CopyResource(defaultTex, stagingTex)` → `devCtx->Flush()` (`vtbl[111]`)；同时 `D3D11CaptureStream` 支持 GPU `VideoProcessor` 缩放（`OutputWidth/Height`），确保 TURN 1080p 降分辨等场景全程零拷贝留驻 GPU；
  2. **`mftD3D11Encoder` 必须设置 `SetCurrentLength`、`Flush`、纹理环与 FIFO `pendingOut` 并逐一懒激活全部硬件 MFT**：调用 `MFCreateDXGISurfaceBuffer` 后必须查询 `IMF2DBuffer::GetContiguousLength`（回退 `w*h*3/2` / `w*h*4`）并调用 `IMFMediaBuffer::SetCurrentLength`（`buf.vtbl[6]`），否则 `CurrentLength == 0` 导致硬编输出空/黑帧；`ProcessInput` 前必须调用 `devCtx->Flush()`，CPU 上传纹理使用 4 槽环形池避免覆盖异步 MFT 在读纹理；用 FIFO `mftOutputQueue` 替换单槽 `preDrained` 并在异步模式下循环排空就绪输出，杜绝帧 0 IDR（含 VPS+SPS+PPS）在 `waitNeedInput`/`waitHaveOutput` 同轮到达时被覆写丢弃；`ForceIDR()` 必须仅置原子标志由 `Encode()` 在 `ProcessInput` 前单次调用 `ICodecAPI`，严禁在 RTCP 协程跨线程调 COM 或触发双倍 IDR；`newMFTD3D11Encoder` 经 `tryEnumeratedMFTsPreferred` 逐一懒激活（同一时刻最多激活 1 个硬件 MFT，失败/延后候选立即 `comRelease` + `IMFActivate::ShutdownObject`）优先尝试全部 `mftIsD3D11Aware` 硬件 MFT 并在 `SET_D3D_MANAGER`/`SetOutputType`/`SetInputType` 失败时顺延下一候选（修复 Optimus 双显卡适配器失配）；
  3. **`D3D11CaptureStream` 必须校验 `LastPresentTime`/`AccumulatedFrames`、复用纹理环池、按 `monitor.Bounds` 匹配输出并接入隐私黑屏守卫**：`!hasFrame` 时忽略 `LastPresentTime == 0 && AccumulatedFrames == 0` 的预呈现/纯鼠标事件防止用全零 `BGRA(0,0,0,0)` 污染首帧，`hasFrame` 后仅 `LastPresentTime != 0` 时才 `CopyResource` 避免纯光标更新覆写 `bgraTex`；`VideoProcessorBlt` 后调用 `devCtx->Flush()` 并复用 6 槽固定 `outPool` 消除每帧 `CreateTexture2D` 与 NVENC `regCache` 抖动；按 `DXGI_OUTPUT_DESC.DesktopCoordinates` 匹配多屏目标并校验 `stream.Width == width && stream.Height == height`；`ReadSurface` 遇 `ErrNativeUnavailable`（如 HDR 不支持格式）干净回退 CPU/FFmpeg，且 `video_rtp_common.go` 回退 FFmpeg 前必须重读 `!s.disableNativeCapture.Load()` 刷新 `allowNative` 与 `activeFP.allowNative`；同时把 `ProtectedContentMaskedOut` 与黑屏抽样接入 `cmd/deskpeer-agent/video_native_pipeline.go` 的 `s.curtainGuard`（空闲 5s 后自动释放 `probeStaging` 回收 VRAM）；
  4. **原生编码首包 PLI 直调 `ForceIDR()`、D3D11VA `Flush()`、桌面解包单帧坏包可恢复与移动端首帧前 HUD 诚实展示**：`cmd/deskpeer-agent/video_rtcp.go` 在原生编码器活跃时首个 PLI 即调用 `s.nativeCtrl.tryForceIDRRateLimited`（`500ms` 限流，不等待 3s 稳态与 3-PLI 重启）；`internal/media/decoder_d3d11va_windows.go` 在 `CopySubresourceRegion` 后调用 `devCtx->Flush()`；`cmd/deskpeer/session_video_rtp.go` 将单帧 H.264/HEVC `depacketizeAnnexBFrame` 错视为 `errRecoverableFrameDrop` + PLI（并在截断帧/批内缺口切换至等待关键帧时立即触发 PLI）而非致命 `markNativeDecodeBlocked`；Android `VideoStatsPolicy.mergeVideoStatusMetrics` 在 `videoFrameSeen == false` 时必须保持 `fps = null`（禁止在黑屏期伪造显示被控端上报的 `60 FPS`）；iOS 硬件解码缺失提示同步移除仅写 `"AV1/VP9"` 的过时措辞。
- **原因**：`v0.1.0` 发布后用户反馈 Android 控 Windows 出现「顶栏显示 60 FPS 但画面全黑」。逐层排查暴露 Windows Route B 从采集（`LastPresentTime==0` 首帧全零与缩放走 CPU）、上传（`UpdateSubresource` 对 NV12 静默空操作）、编码（MFT `SetCurrentLength==0`、缺 `Flush`、单槽 `preDrained` 丢 IDR、Optimus 首 MFT 失配）、隐私黑屏（Route B 未接 `curtainGuard`）、恢复（PLI 卡在 3s 稳态 + 3-PLI 门控）到 Android HUD（`videoFrameSeen == false` 仍渲染被控端目标 60 FPS）的完整黑屏链路。
- **证据**：2026-12-08 根因审计与全量跨端回归单测：`TestNV12StagingCopyRespectsRowPitchAndValidatesBounds`、`TestMFTOutputQueueFIFONeverDropsIDRAndSurfaceLengthFallback`、`TestTryMFTCandidatesPreferredTriesD3D11AwareFirstAndFallsThrough`、`TestTryMFTCandidatesLazyPreferredActivatesOneAtATimeAndShortCircuits`、`TestD3D11AcquireFrameClassificationOutputBoundsAndBlackSampling`、`TestRequestKeyframeTriggersFastNativeForceIDRWithRateLimit`、`TestNativePipelineCurtainGuardObservesProtectedContentAndBlackFrames`、`TestRunNativeMediaVideoRunFallsBackOnReadSurfaceNativeUnavailable`、`TestNativeRTPIngestTreatsSingleBadAnnexBFrameAsRecoverableDropAndRequestsPLI`、`TestRunVideoRTPIngestStreamSurvivesSingleBadH264FrameAndTruncatedFramePLI`、Android `VideoStatsPolicyTest.keepsFpsNullBeforeFirstFrameAndPreservesZeroFpsStallAfterFirstFrame` 与 Windows/Linux 交叉 `go vet` / `verify-local.sh`。
- **Seen**：1×（2026-12-08）
- **正确做法**：所有 Windows D3D11 平面 NV12 上传一律走 `STAGING` + `CopyResource` + `Flush`，异步 MFT 必须设置 `SetCurrentLength`、保留 FIFO 输出队列并做全候选回退；跨端 HUD 在 `videoFrameSeen == false` 前绝不得用目标配置帧率冒充实测渲染帧率。

### L-080 P2P 高帧率严禁把发送限速压至 `1.5x`、在零丢包链路无条件叠加每帧 FEC 或对未稳态流做 500ms `ForceIDR` 风暴

- **规则**：
  1. **P2P 发送限速必须保持常规帧 `3x` / 大关键帧 `2x` 且发送队列保持 `>= 6` 帧缓冲**：`cmd/deskpeer-agent/video_pacing.go` 不可把 P2P 限速压到 `2x / 1.5x`，否则 90/120fps 大帧后 `largeBurstActive` 叠加 RTP/UDP 与 FEC 开销长期无法排空 `debtEnd`，会填满 `rtpSendQueue` 并直接阻塞采集/编码主循环；
  2. **零丢包 P2P 链路禁止对每帧 P 帧无条件发送 FEC 或对关键帧强发 4 片 RS 校验**：`cmd/deskpeer-agent/video_rtp_common.go` 经 `shouldEmitVideoFrameFEC` 与 `fecMinParityForFrame` 仅在关键帧、实测丢包 `> 0.2%` 或近期 PLI 风暴下的多包帧按需发 FEC，避免 120fps 下凭空推高 UDP 发包率引发路由器/Wi-Fi 队列持续丢包；
  3. **原生 `ForceIDR()` 必须位于 `encoderSettled()` 之后且冷却 `>= 2s`，且正常生效时不轻易穿透重启硬件编码器**：`cmd/deskpeer-agent/video_rtcp.go` 禁止在未稳态期或 `500ms` 间隔连发巨型 IDR，且原生硬编正常响应 `ForceIDR()` 时将整路重启门限提升至 `rtcpNativePLIStormThreshold = 5`；
  4. **接收端 `videoFECReceiver` 必须保持无待恢复块时 O(1) 快路径，且 `fecNotify` 消费前必须先排空 `packets` 缓冲通道**：`cmd/deskpeer/video_native_decoder.go` 以 `activeBlocks` 避免每包扫描 128 个 FEC 块并在块未达恢复法定人数时不发无效唤醒，`session_video_rtp.go` 在 `case <-fecNotify:` 内先非阻塞排空 `packets` 再调用 `drainRecoverable()`。
- **原因**：`v0.1.1` 发布后用户实测反馈 P2P 持续丢包且 120fps 与其余档位帧率大幅下跌不稳，根因为 `1.5x` 大帧限速 + 3 帧浅队列 + 零丢包高频 FEC 发包 + 500ms `ForceIDR()` 正反馈自激，叠加接收端高频锁竞争。
- **证据**：2026-12-09 用户 `v0.1.1` 实测反馈与回归测试 `TestRTPStreamPacerP2P3xAndTransportQueueCapacity`、`TestRTPStreamPacerP2PDualRateNormal3xLargeKeyframe2x`、`TestWritePooledFrameWithBlockHookInterleavesPerBlockFECAndKeyframeRS`、`TestRequestKeyframeTriggersFastNativeForceIDRWithRateLimit`、`TestVideoFECReceiverLargeJumpLateArrivalMarkerAndFrameID`。
- **Seen**：1×（2026-12-09）
- **正确做法**：凡调优公网抖动/弱网策略（pacing、FEC、PLI/ForceIDR）必须同时在 120fps 零丢包 P2P 与弱网两种极端工况下核对发包率、队列深度与冷却节拍，避免为救弱网拖垮正常 P2P 高帧率体验。

### L-081 Optimus 4:4:4 零拷贝/零中转上传、Windows 锁屏熄屏唤醒与双端待选词防重及托盘彻底退出护栏

- **规则**：
  1. **Optimus 双显卡 4:4:4 上传优先走 `NV_ENC_BUFFER_FORMAT_ARGB`（DXGI `BGRA` 硬件色域转换）并消除 `d3d11CPUUploader` 整帧临时拷贝**：`internal/media/mf_policy.go`（`nvencBufferFormatCandidatesForSession` / `nvencRegisterBufferFormat`）在跨显卡 CPU 上传路径优先协商 `ARGB` 由 NVENC 硬件完成 `RGB -> YUV444`，禁止对未登记 `BGRA` 的 `AYUV` 会话错传格式；`internal/media/com_windows.go`（`d3d11CPUUploader.Upload`）在 `strides[0] == rowBytes` 时直接 `UpdateSubresource` 源帧并保持 `dxgiFormatAYUV` `BindFlags: 0`，避免每帧 14.75 MB 的多余内存拷贝与锁竞争；采集侧 `cmd/deskpeer-agent/video_native_capture_windows.go` 采用 4 槽 `cpuFrameSlotPool` 与并行行缩放 `runParallelScaledRows`，配合 `videoIVFFrameQueueCap = 24` 与异步硬编解耦消除 2K 120fps 丢帧及 `0fps` 停顿。
  2. **Windows 锁屏/熄屏（含 AMD 核显）必须持续唤醒屏幕与静态首帧，且锁定期间采集/硬编启动失败不得永久禁用原生编码，移动端不得在 `desktop_unavailable` 警告期误触切换编解码器**：`cmd/deskpeer-agent/video_loop.go`、`video_native_pipeline.go` 与 `video_capture_dxgi_windows.go` 经 `wakeDisplayForCaptureFn`（`capture.WakeDisplay`）在 `errVideoCaptureTransient` 重试与静态首帧读取（`>=250ms` 空读 / `>=1500ms` 节流）时主动唤醒熄屏显示；`runNativeMediaVideoRun` 在打开采集源与初始化编码器两处入口均需通过 `isTransientNativePipelineError` / `sessionLockedCheckFn` / `screenLockedCheckFn` 将锁屏与 DXGI/MFT 设备丢失（`0x887a0022`、`0x887a0026`、`0xc00d6d76`）归类为 `errVideoCaptureTransient`；Android（`VideoCodecNegotiation.shouldDeferCodecStallWatchdog` / `SessionEngine.scheduleVideoWatchdog`）与 iOS（`RemoteSessionPolicy.shouldDeferCodecStallWatchdog` / `WebRTCSessionEngine.scheduleVideoWatchdogOnMain`）在远端处于暂时不可用警告期间延后超时看门狗（`4s`），避免在锁屏/切屏切换期误判 `AV1` 无帧并强切 `H.264`。
  3. **Android 远控系统输入法提交或结束候选词后必须重置 IME 状态并提供直输/密码模式**：`android/.../ui/components/SystemImeBridge.kt` 在 `finishComposingText()` 冲刷未上屏字符后调用 `imm.restartInput(targetView)`、`commitText()` 清空 `editableText` 并同步 `updateSelection(0, 0, -1, -1)`、`setComposingRegion()` 覆写为空操作；同时在 `RemoteImeInputPolicy`（`isRawKeyMode` / `shouldRestartImeAfterFinish` / `imeOptions`）与工具栏中提供「直输/密码」开关，防止 Windows 锁屏输密码时点击候选词栏导致密码重复上屏。
  4. **Windows 托盘完全退出必须停止后台系统服务（或处理 UAC 取消）并清理同用户遗留 `deskpeer-agent.lock` 进程**：`cmd/deskpeer-service/main_windows.go`（`stop` 子命令）、`internal/winlock`（`StopService` / `StopServiceElevated`）与 `cmd/deskpeer/close_behavior.go`（`quitCompletely`）在检测到 `DeskPeerService` 运行时于托盘提供「仅退出界面（保持后台被控）」与「完全退出 DeskPeer（停止后台被控）」双选项，若管理员授权被取消则中止退出并提示；同时 `cmd/deskpeer/managed_agent.go` 在 `a.managed.cmd == nil` 时通过 `stopOrphanedManagedAgentLockHolder` 读取 `deskpeer-agent.lock.meta` 温和信号通知或终止同用户遗留 `deskpeer-agent` 进程（严格跳过 `IsSystem == true` 服务进程），杜绝「托盘点退出后手机仍能远程控制」。
- **原因**：`v0.1.2` 发布后用户实测反馈 4 类典型现网缺陷：（1）Mac 控 Optimus 双显卡 Windows 2K 120fps 因首张核显适配器无法打开 NVENC 退回软件 `VP9 4:4:4` 与 `FFmpeg` 软解并伴随 14.75 MB/帧上传阻塞，导致 `61/97 fps` 跌至 `1 fps` 及输入迟滞（另见 1080p 零帧卡顿与 90–100fps 掉帧）；（2）Android 控锁屏/熄屏 AMD Ryzen 7730U Windows 因静态无刷新帧与 `0x887a0026` 误禁原生管线叠加移动端看门狗强切 `H.264` 长期黑屏；（3）Android `finishComposingText()` 冲刷密码字符后未重启输入法连接，候选条滞留导致再次点击重复输入；（4）Windows 托盘仅退出 GUI 未停 `DeskPeerService` 或未清理脱管同用户 `deskpeer-agent` 锁持有进程。
- **证据**：2026-12-09 基线提交 `22cf4b1` 可证伪复现失败日志（`TestReproV012_TrayQuitWithRunningServiceHasNoServiceStopOption`、`TestReproV012_OrphanAgentSurvivesStopManagedAgent`、`TestReproV012_LockedCaptureStartFailsInsteadOfTransient`）与修复后全端通过回归测试：`TestNVENCBufferFormatPolicyAndCompatibility`、`TestScaleBGRAScaledAndPreferBGRA444Propagation`、`TestStaticFirstFrameWakeAndTransientLockClassification`、`TestRunNativeMediaVideoRunDoesNotDisableNativeOnLockedEncoderStartFailure`、`TestWindowsTrayQuitWithRunningServiceStopsServiceAndHandlesCancel`、`TestStopManagedAgentTerminatesOrphanUserAgentViaLockMetaAndIgnoresSystemLock`、Android `VideoCodecNegotiationTest` / `LiveTextInputTest` 与 iOS `DeskPeerCoreVerify`。
- **Seen**：1×（2026-12-09）
- **正确做法**：跨 GPU 会话必须对齐采集像素格式、编码注册格式与零拷贝通路；熄屏/锁屏等暂时性桌面前提错误不得污染原生硬件能力标记或触发移动端过早切换编码器；输入法桥接在提交与结束组合时必须确保编辑状态与候选栏同步重置；Windows 托盘完全退出必须对称回收 GUI 之外的服务与脱管代理进程。

### L-082 12T 自定义弹窗必须使用 `ui.DialogBase`，禁止在 `ui.Modal` 内部再套自定义背景卡片（避免双层白框）

- **规则**：MyGo 的 `ui.Modal(c, &open, fn)` 自带默认白色弹窗外壳（背景、内边距、圆角、阴影）。凡需要自定义宽度、背景色、边框与阴影的 12T 模态弹窗，一律使用 `ui.DialogBase(c, &open, func(backdrop, panel ui.Element) { ... })` 直接样式化 `panel`（N4 则使用 `kit.ModalOverlay`），禁止在 `ui.Modal` 回调里再包一层带 `Background`/`Border`/`Radius`/`Shadow` 的 `ui.Column`。
- **原因**：`addExternalDeviceModal` 与 `onboardingGuideModal` 使用 `ui.Modal` 并内嵌自绘卡片容器，导致渲染出「白底大框套白底小框」的双层多余外壳。
- **证据**：2026-12-09 用户实机截图反馈 `添加外部设备弹窗后面怎么还有个多余的弹窗`；修复见 `cmd/deskpeer/external_devices_view.go` 与 `cmd/deskpeer/onboarding_view.go`。
- **Seen**：1×（2026-12-09）
- **正确做法**：新建 12T 模态框时直接参照 `confirmDeleteDeviceModal` 使用 `ui.DialogBase` 配置 `backdrop` 与 `panel`，并离屏渲染截图核验弹窗边缘无双层外壳。

### L-083 MyGo `Absolute()` 共享几何滑块（`ApplyMatchedThumb`）会后绘覆盖普通流前景文案，必须显式分层 `ZIndex`

- **规则**：在 MyGo 容器内使用 `Absolute().Left(0).Top(0).Right(0).Bottom(0)` 叠加共享几何选中背景滑块（`motion.ApplyMatchedThumb`）时，必须同时满足三项约束：（1）滑块本身带稳定 `Key` 与默认 `ZIndex(0)`；（2）同级前景图标、文字、徽标与光标必须包在显式 `.ZIndex(1)` 容器内，确保前景绘于绝对定位滑块之上；（3）选中项自身设 `ZIndex(1)`、未选中兄弟项设 `ZIndex(2)`，防止滑块跨项滑移瞬间遮盖邻近未选中项文字。同时必须配 `tt.Image()` 像素级单测断言激活态控件区域内存在真实前景文字像素而非纯色色块。
- **原因**：MyGo 绘制阶段会按绝对定位/层级将 `Absolute()` 子节点画在未设 `ZIndex` 的普通流兄弟节点之上；仅把 `render12TMatchedThumb` 放在 `Children` 首位而不给前景包裹 `.ZIndex(1)`，在 DOM 树校验（`tt.HasText`）中文字依然存在，但真实渲染画面里整个激活按钮（顶栏 Tab、分段控件、显示器切换按钮、设置侧栏选中项）会被纯色背景滑块完全盖住变“空白按钮”。
- **证据**：2026-12-09 用户 `mygo dev` 实机 12T 截图反馈顶栏「工作台」「设置」、工作台「主屏 1」「远程桌面」「P2P」以及设置侧栏「视频与通道」选中项全部变成纯色块看不到文字；对照 `internal/ui/desktop/kit/actions.go:285-312` 与 `kit/shell.go:136-163`（均显式设 `seg.ZIndex(1/2)` + 前景 `ui.Row(...).ZIndex(1)`）确认成因，配套像素级回归测试 `Test12TMatchedThumbButtonsRenderVisibleForegroundText`。
- **Seen**：1×（2026-12-09）
- **正确做法**：统一通过 `apply12TMatchedItemZ(el, active)` + `render12TMatchedThumb(...)` + 前景 `.ZIndex(1)` 容器封装所有共享几何滑块控件，凡新增或改动 `Absolute()` 背景装饰层均用 `tt.Image()` 校验前景对比像素可见。

### L-084 macOS 全屏窗口不得直接 Hide/Close，必须先退出全屏再隐藏或关闭

- **规则**：`cmd/deskpeer` 中任何会隐藏或销毁窗口的路径（关闭到托盘、首次关闭选择托盘、关闭远控会话窗、关闭全部标签、会话失败回收窗口）必须经 `runAfterLeavingFullscreen(win, action)`：非全屏时同步直跑 `action`（不得经 `Window.Update` 引入异步延迟或多余重绘），全屏时先 `SetFullScreen(false)`、等 `OnLeaveFullScreen`（上限 `2s` 兜底，且同窗口防重入）后再经 `mygo.RunOnMain` 切回主线程执行；全屏主窗延迟隐藏前必须复核 `quitting`/`hostApprovalOpen`/`closeToTray`/`mainWinShowSeq`，防止退全屏期间弹出的审批或重新唤起的主窗被误藏；全屏单标签会话窗在 `OnClose` 中必须立即 `CompareAndSwap(win, nil)` 摘除并结束会话再退全屏销毁，且 `OnClosed`/`OnFocus`/`OnBlur` 不得覆写已替换的新会话窗口状态。
- **原因**：AppKit 只有在窗口完成退出全屏转场时才回收它占用的全屏 Space；窗口在转场前被隐藏或销毁，Space 会留在桌面上，表现为“留一个空页面容器 / 黑色全屏空间”。同时退全屏转场约持续 `~0.5s`，若不提前摘除垂死 `sessionWin` 或不校核主窗唤起序号，会在动画期内引发新会话被旧窗误杀、旧窗 `OnClosed` 误重置新窗全屏顶栏状态或延迟隐藏吞掉审批框等竞态。
- **证据**：2026-12-08 PR #67（`@DurianPancake` 实机复现，`/Applications/DeskPeer.app` v0.0.70，macOS 26.2）及 2026-12-10 PR #79 CR 跟进修复；回归单测见 `cmd/deskpeer/window_fullscreen_action_test.go`。
- **Seen**：1×（2026-12-08）
- **正确做法**：新增窗口隐藏/销毁入口时统一走 `runAfterLeavingFullscreen`（依赖 `mygo.RunOnMain` 在异步退出全屏后切回主线程），对延迟隐藏校验窗口唤起序号与审批态，对延迟销毁先摘除全局窗口指针后再退全屏；真机验收覆盖“主窗全屏 → 关闭到托盘”与“远控窗全屏 → 断开/关闭”两条路径。

### L-085 桌面端路线 B 原生直出层必须显式高于 MyGo 渲染表面，且不得破坏 MyGo 图层查找或截断键鼠输入

- **规则**：
  1. **macOS（`internal/display/presenter_darwin_cgo.m`）**：挂在 `NSWindow.contentView.layer` 上的直出 `CAMetalLayer` 必须设置 `layer.zPosition = 1000.0`（并在 `deskpeer_display_set_visible(..., 1)` 时维持），确保合成层级高于同级子视图 `MyGoSurfaceView.layer`（默认 `zPosition = 0`）；同时严禁把视频 `CAMetalLayer` 挂入 `MyGoSurfaceView.layer.sublayers`（MyGo `internal/darwin/surface.go:572` 会遍历其子层查找自己的渲染 `CAMetalLayer`）。
  2. **Windows（`internal/display/presenter_hwnd_windows.go`）**：直出子窗口 `DeskPeerDirectDisplayChild` 必须通过 `FindWindowExW(parent, 0, "MyGoSurface", nil)` 挂载为 MyGo 渲染子窗口 `MyGoSurface` 的直接子窗口（找不到时才回退 `parent`），并在 `SetPos` / `SetVisible(true)` 中使用 `SetWindowPos(..., HWND_TOP, ..., SWP_NOACTIVATE | SWP_ASYNCWINDOWPOS)`（不带 `SWP_NOZORDER`）；既避免被同级 `MyGoSurface` 遮挡黑屏、保持位于标题栏按钮与顶边之下，又利用 `WS_DISABLED` 让 Win32 鼠标/滚轮输入 100% 自动落回直接父窗口 `MyGoSurface` 且不引发跨线程 `SetWindowPos` 死锁。
  3. **遮挡避让（`cmd/deskpeer/video_presenter_bridge.go`）**：`isVideoStageOccluded` 同步覆盖 `fullscreenHandleDragging` 等舞台内交互浮层，确保遮挡时及时隐藏原生直出层并同步回 `ui.Bitmap`。
  4. **上屏验收**：判断直出是否真正上屏，必须以窗口截图/像素采样为准；`PresenterStats.PresentedFrames`、`PresentSurface` 返回 `nil`、`first video frame` 日志都只证明 drawable 提交成功，不能证明图层可见。`PresentSurface` 在 `!visible` 时返回 `nil` 也会把丢帧伪装成成功，排查时应同时核对 layer 的 `hidden`、`zPosition` 与兄弟层顺序。
- **原因**：`v0.1.0` 引入路线 B 原生零拷贝直出（`2c2b7d4`）后，命中 `HEVC`/`H.264` 原生硬解的会话会在 `drawVideoStage` 中置 `skipMyGoDraw = true`；但 macOS `presenter_darwin_cgo.m` 未设 `layer.zPosition`，导致 `CAMetalLayer` 被 `contentView` 的子视图 `MyGoSurfaceView` 黑底完全盖住；Windows `presenter_hwnd_windows.go` 懒创建的兄弟 `childHWND` 默认排在 `MyGoSurface` Z-order 底部且 `SetPos` 带 `SWP_NOZORDER`、`SetVisible` 仅 `ShowWindow(SW_SHOWNA)`，存在同源黑屏问题（且若仅把跨线程兄弟 `WS_DISABLED` 窗口提到 `HWND_TOP` 会导致鼠标落给不处理输入的顶层 `w.hwnd`）。
- **证据**：2026-12-10 实机反馈（Mac 控原生 HEVC Windows 持续黑屏、控走位图渲染的 Windows 正常）+ 对照 MyGo `v0.10.0` `internal/darwin/{window,surface}.go` 与 `internal/windows/{window,surface,titlebar,topedge}.go` 源码核验；回归测试覆盖 macOS 真实 AppKit/Metal `CAMetalLayer` 实测（`internal/display/presenter_zorder_darwin_test.go`）、Windows Z-order 参数与宿主解析测试（`internal/display/presenter_zorder_windows_test.go`）及 `cmd/deskpeer` 遮挡守卫测试。另附 2026-12-10 探针复现（`cmd/presenterprobe`，绿色 MyGo 背景 + 品红直出帧）：`PresentedFrames` 持续增长但窗口全绿，lldb 将视频层 `zPosition` 从 0 改为 100 后同一窗口立即变品红；`deskpeer_display_create` 子层顺序为 `<CAMetalLayer(视频, index 0), NSViewBackingLayer(MyGoSurfaceView, index 1)>`。
- **Seen**：1×（2026-12-10）
- **正确做法**：任何在 MyGo 原生窗口上叠加平台图形层（`CALayer` / `HWND`）时，必须先查实 MyGo 窗口树结构（视图/子窗口父子关系、Z-order、事件响应链与跨线程消息规则），并用实机或真实原生对象单测验证可见性与输入穿透。

### L-086 Windows 远控防假 `0fps`/冻帧与 120fps 掉 90fps 五重护栏：关闭后台 EcoQoS、重置首帧/恢复窗口、重发丢失的 `redrawQueued`、禁止 144–180Hz 采集拍频睡眠及消除双 VSync 阻塞

- **规则**：
  1. **Windows 实时视频进程与无窗 `ffmpeg.exe` 子进程必须显式退出 EcoQoS 与计时器降频**：通过 `internal/mediaexec/realtime*.go`（`BeginRealtimeMedia` / `MarkRealtimeChild` / `MarkRealtimeProcessID`）调用 `SetProcessInformation(ProcessPowerThrottling)` 同时清除 `EXECUTION_SPEED (0x1)` 与 `IGNORE_TIMER_RESOLUTION (0x4)`（Windows 10 自动回退仅清除 `0x1`），覆盖 `deskpeer-agent`、`cmd/deskpeer` 解码循环与全部无窗 `ffmpeg.exe` 编解码子进程，避免 Windows 11 将其判为后台进程停到能效核并忽略 `timeBeginPeriod(1)`。
  2. **禁止首帧/恢复空窗污染 FPS 窗口、禁止以 UI 呈现停滞误清零解码 FPS，并对 `redrawQueued` 单次闩锁加超时自愈**：`cmd/deskpeer/session_video_stats.go` 在首帧或 `>= 1s` 停顿恢复时经 `noteDecodedFrameArrival` 重置 `lastReport`/`decodedFrames`/`prevRendered`；`telemetryLoop` 改为依据 `videoDecodeStalled`（`lastDecodedFrameAt`）判断真断流；`videoPresentRearm` 对超 `100ms`（指数退避至 `800ms`）未被消费的 `pending` 帧调用 `forceVideoRedraw` 打破死锁；从 `0fps` 恢复渲染时满足 `250ms` 且 `renderedDelta > 0` 即提前刷新真实帧率并强制 `markUIStateDirty()`。
  3. **原生 GPU 采集仅在 `refreshHz >= 2*fps` 时降采样睡眠**：`cmd/deskpeer-agent/video_native_pipeline.go` 通过 `nativeCaptureDecimationPolicy` 避免在 144/165/180Hz 屏跑 120fps 时睡 `6.25ms` + Windows 计时器过冲而跳过相邻 VSync 跌至 72–90fps；240Hz→120fps 等场景使用单调网格提前一个显示器周期唤醒。
  4. **控制端 120fps 呈帧衔接队列深度且 Windows Direct Display 禁止在 UI 线程二次阻塞 VSync**：`cmd/deskpeer/session_video_scale.go` 以 `hasMoreVideoFramesToDraw()`（`pending != nil || queuedCount > 0`）避免 `frameConsumed` 调度窗口错过 120Hz VSync（空闲仍保持零 `AnimationFrame` 空转，遵守 `L-073`）；`internal/display/presenter_d3d11_windows.go` 非 tearing 下使用 Flip-Discard `Present(0, 0)`（`windowsPresentSyncParams`）避免与 MyGo 主窗口串行双等 VSync。
- **原因**：2026-12-10 用户反馈最新版 Windows 控 Windows 出现顶栏 `1080p · 0fps · 4:4:4 · P2P` 且 120fps 掉至 ~90fps；逐层审计实证上述 Windows 11 EcoQoS/计时器降频、首帧/恢复统计窗口包含连接空窗、`redrawQueued` 闩锁丢失、144–180Hz 原生采集 `capMinInterval` 拍频、控制端队列唤醒错拍与 DXGI 非 tearing 双 VSync 阻塞叠加导致。
- **证据**：2026-12-10 现场诊断报告（`1920×1080 @ 60fps`、`VP9 4:4:4`、`1.10 Mbps`、`Loss 0%`、截图 `1080p · 0fps · 4:4:4 · P2P`）与回归单测：`internal/mediaexec/realtime_test.go`、`realtime_windows_test.go`、`cmd/deskpeer/session_video_stats_test.go`、`cmd/deskpeer-agent/video_native_capture_policy_test.go`、`internal/display/presenter_zorder_windows_test.go`（`TestWindowsPresentSyncParamsNeverDoubleWaitVSync`）。
- **Seen**：1×（2026-12-10）
- **正确做法**：所有 Windows 后台实时媒体进程/子进程统一接入 `mediaexec` 实时声明；高刷采集降采样必须按 `refreshHz >= 2*fps` 门控并单调对齐；控制端 FPS 报告与重绘唤醒均须防空窗污染与单次闩锁丢失。
### L-087 移动端极简主题全屏页面必须自补状态栏 Insets，窄屏等宽 Chips 必须改为固有宽度横向滚动

- **规则**：
  1. Android 自定义全屏极简主题页面（`ui/minimal/MinimalHomeScreen`、`MinimalAssistScreen`、`MinimalMeScreen`、`MinimalWelcomeScreen`）根布局必须在 `.background(...)` 之后、滚动容器之前显式 `.windowInsetsPadding(WindowInsets.statusBars.only(WindowInsetsSides.Top))`；底部导航条由 `MinimalBottomBar` 统一消费 `navigationBars`，页面自身不得重复添加底部 Insets。iOS SwiftUI 页面依赖安全区默认值，背景可 `ignoresSafeArea`，内容不得忽略。
  2. 窄屏（320dp）下三枚权限 Chips 若使用 `Modifier.weight(1f)` / `frame(maxWidth: .infinity)` 均分宽度，中英文长标签会截断为 `Full con…`。必须改为固有宽度 Chip（Android 去掉 `weight`，iOS `MinimalChip(expands: false)`）并放入横向滚动容器；模式选择 2×2 网格可继续等宽。
  3. 极简主题仅由 `themePreset == "minimal"` 激活，12T/N4 分支必须保持原样；极简主题设置页从「我的」以全屏页进入并隐藏底部栏，不得把设置入口散落到主界面。
- **原因**：Android 模拟器实测 `Remote assistance` 标题压住状态栏时钟；320dp 英文环境权限 Chip 全部省略号截断，影响可读性（对应 L-028 布局稳定、L-029 可读性）。
- **证据**：2026-12-09 Android 320×640 模拟器截图（修复前后对比）与 `:app:assembleDebug`/`testDebugUnitTest` 通过、iOS `xcodebuild` 模拟器构建通过。
- **Seen**：1×（2026-12-09）
- **正确做法**：新增移动端全屏页面先套状态栏 Insets 再排版；横向多枚 Chips 一律先按固有宽度验证 320dp 英文文案，再决定是否换行或滚动。

### L-088 开发期 UI 预设环境变量只能作为启动默认值，用户显式切换主题后必须永久让位

- **规则**：
  1. `DESKPEER_UI_PRESET` 只允许在启动时决定初始预设（`initLocalUIPrefs`），并置 `a.presetOverrideActive = true`；`applyAccountPreferences` 只有在 `presetOverrideActive` 仍为 true 时才覆盖服务端下发的预设。
  2. `selectThemePreset`、设置页「恢复默认」等任何用户显式选择必须先清 `presetOverrideActive = false`，再保存本地偏好并上报服务端。
  3. 账号偏好同步（含登录后 `syncAccountPreferences`）不得无条件重放环境变量，否则表现为“点主题有 Toast、界面不变”。
- **原因**：为了预览极简主题在 `applyAccountPreferences` 中无条件强制 `DESKPEER_UI_PRESET`，导致用户在设置页切到 12T 后立刻被账号同步改回极简主题，Toast 正常但界面不换，属于功能级回归而不是样式问题。
- **证据**：2026-12-10 设置页选中极简主题 + “已同步”Toast 截图；回归测试 `TestEnvPresetOverrideEndsAfterExplicitSelection`（`cmd/deskpeer/settings_view_test.go`）。
- **Seen**：1×（2026-12-10）
- **正确做法**：环境变量仅在“从未做过显式选择”的会话里生效；新增任何“开发预览开关”时先回答“用户显式操作后它还会覆盖吗”。

### L-089 MyGo 设备卡片的 ⋮ 菜单必须作为卡片 ButtonBase 的绝对定位兄弟层渲染，不能嵌套在卡片内部

- **规则**：
  1. 每张设备卡片的 `⋮` 热区与 `PopoverBase` 必须挂在卡片外层容器（先建 wrapper，再把 card 与按钮放进同一父级），按钮用 `.Absolute().Right().Top()` 覆盖在卡片右上角，不能放进卡片 `ButtonBase` 的 `Children`。
  2. `PopoverBase` 的锚点必须是被覆盖的按钮本身；菜单打开状态按设备 ID 区分（`minimalCardMenuDevice`），避免列表滚动后所有卡片同时弹出。
  3. 列表/卡片容器统一先建父级再 `Children` 追加子元素；Go 里先 `ui.ButtonBase(...)` 再包外层会得到错误父节点，是同类问题的常见成因。
- **原因**：极简主题设备卡片把 `⋮` 按钮嵌进卡片 `ButtonBase` 内部时，卡片点击区域会吞掉按钮点击，菜单打不开；改挂到卡片外层后菜单、双击进入工作台与筛选都能共存。
- **证据**：2026-12-10 极简主题设备列表截图与 `cmd/deskpeer` 测试、`internal/repoguard` AST 门禁通过。
- **Seen**：1×（2026-12-10）
- **正确做法**：卡片内只放内容；所有悬浮控件（收藏星、⋮、角标）统一由外层绝对定位覆盖并独立处理点击。

### L-090 macOS 直出视频层上的 MyGo 悬浮把手必须用 even-odd mask 打孔，禁止用“悬停时隐藏整层视频”代替可见性

- **规则**：
  1. `internal/display` 的 presenter 通过可选接口 `StageHolePresenter.SetStageHole(x,y,w,h)` 在视频层上打一个胶囊形透明孔（坐标为窗口 points、左上原点；0 尺寸表示清除）。macOS 实现在 `presenter_darwin_cgo.m` 用 `CAShapeLayer` + `kCAFillRuleEvenOdd` 的外矩形 + 圆角矩形路径做 mask，并在 viewport/geometry 变化时重建。
  2. 孔必须比 MyGo 绘制的胶囊内缩 1pt：否则反锯齿边缘会露出舞台底色；孔与胶囊的圆角半径都取 `min(w,h)/2`。
  3. 全屏折叠状态必须由 `syncFullscreenHandleHole` 在两种前端（12T/极简 与 N4）渲染入口统一同步；peek、退出全屏、非桌面模式、文件管理器、会话结束时必须清除孔。
  4. 不得再把 `fullscreenHandleHot` 一类“悬停即隐藏整层视频”放进 `isVideoStageOccluded`：那会让视频闪烁、且用户在悬停前根本看不到把手（本次用户反馈“没看到顶栏的小刘海”即此因）。
  5. 无洞时（`CGRectIsEmpty(hole)`）必须把 `layer.mask` 置为 `nil`，仅在有洞时挂载 mask；初始化也不得常驻 mask，否则 QuartzCore 始终走离屏合成，削弱 Direct Scanout。macOS 探针测试同时校验无洞 / 有洞 / 清除三种 mask 状态。
- **原因**：直出 `CAMetalLayer` 的 `zPosition=1000` 高于全部 MyGo 层（L-085），任何 MyGo 绘制的悬浮把手都会被视频整块盖住；只有把视频层本身挖洞，把手才能常驻可见。
- **证据**：2026-12-10 独立探针（绿底 MyGo 窗口 + 纯蓝视频 + `SetStageHole(300,30,200,44)`）截图中孔内为绿色胶囊、其余为蓝色；`TestFullscreenHandlePunchesStageHoleIn12TAndN4` 覆盖打孔/peek 清除/退出全屏清除；`DESKPEER_RENDER_DIR` 展示图确认胶囊尺寸 68×22、上边距 8。
- **Seen**：1×（2026-12-10）
- **正确做法**：任何要盖在 macOS 直出视频上的 MyGo 元素，先评估“打孔”而不是“藏视频”；新增悬浮元素时同步更新孔的形状与清理时机，并用独立探针截图验证像素。

### L-091 仅观看会话重连必须保留 localViewOnly，离线/不可控设备的连接类菜单必须禁用

- **规则**：
  1. `reconnectSessionTab` 必须通过 `sessionStartParams.viewOnly` 把 `cs.localViewOnly.Load()` 传给 `startSessionInTab`；不得依赖初始连接结束后已清零的 `a.connectViewOnly`。
  2. 设备卡片菜单的 `File transfer` / `View only` / `Remote terminal` 仅在 `device.Online && controllable` 时可用；离线、手机/平板等不可控目标必须显示禁用态并吞掉点击。
  3. 禁用态菜单项使用 `minimalMenuRowEnabled(..., enabled=false)`，文字降为 `TextMuted`；不能只提示“Controller / Device offline”却保留可点击项。
- **原因**：2026-12-10 review 指出仅观看会话在多标签点击重连后会恢复键鼠控制；离线/不可控设备的连接类菜单可点击但静默无反应。
- **证据**：2026-12-10 代码 review（极简主题 PR）；`cmd/deskpeer` 测试与 `internal/repoguard` 通过。
- **Seen**：1×（2026-12-10）
- **正确做法**：跨连接生命周期保留的会话能力必须放进 `sessionStartParams` 显式传递；菜单禁用态与能力判断共用同一 `controllable && online` 条件。

### L-092 `macos-15-intel` 发版构建禁止通过裸 `brew install` 升级预装工具或安装 `meson`

- **规则**：`.github/workflows/release.yml` 的 `macos-media`（含 `macos-15-intel`）安装 FFmpeg 构建依赖时必须设置 `HOMEBREW_NO_AUTO_UPDATE=1`、`HOMEBREW_NO_INSTALL_UPGRADE=1`、`HOMEBREW_NO_INSTALLED_DEPENDENTS_CHECK=1`，仅对 `command -v` 确实缺失的原生二进制工具（`pkg-config` / `nasm` / `cmake` / `ninja`）调用 `brew install`；纯 Python 工具 `meson` 必须用 runner 预装的 Python `≥ 3.10` 在 `$RUNNER_TEMP/meson-venv` 中通过 `pip install --no-cache-dir meson` 安装并写入 `$GITHUB_PATH`，严禁通过 `brew install ... meson` 拉起 `python@3.15` 源码构建链。
- **原因**：Homebrew 已停止为 macOS Intel x86_64 提供预编译 bottle；上游 `meson 1.12.1_1` 将依赖切至 `python@3.15` 后，裸 `brew install pkg-config nasm cmake meson ninja` 会同时从源码重编 10 个公式（含 `cmake`、`openssl@4`、`python@3.15`，耗时 42 分钟），且在 `brew link python@3.15` 阶段因与镜像预装 `/Library/Frameworks/Python.framework/Versions/3.15` 的 `/usr/local/bin/idle3.15` / `python3.15` 符号链接冲突而必然退出码 1。
- **证据**：2026-12-10 `v0.1.6` 发布流 run `48521851987` 中 `macos-media (macos-15-intel, amd64)`（job `149066678528`）在 `Install FFmpeg build dependencies` 编译 42 分钟后死于 `brew link python@3.15` 冲突（对比 4 小时前 `v0.1.5` run `48482470720` 当时 `meson 1.12.0` 仅耗时 12 秒）；新增 `internal/repoguard/workflow_contract_test.go` 守卫在旧 `release.yml` 真实 FAIL、修复后 PASS。
- **Seen**：1×（2026-12-10）
- **正确做法**：macOS CI（尤其是无 Homebrew bottle 的 Intel runner）坚持“先 `command -v` 跳过已预装原生工具 + 禁用 Homebrew 自动升级 + 纯 Python 构建工具走隔离 `venv`”。

### L-093 跨端剪贴板文件复制粘贴须采用独立授权的 `PurposeClipboardPaste` 按需握手，且视频拖拽浮层内部节点必须全链 `.PassThrough()`

- **规则**：
  1. 严格守住 `L-053`（旧版非请求的 `PurposeClipboard` 保持默认 fail-closed，后台轮询永不自动上传剪贴板文件字节）；跨端双向文件复制粘贴必须走显式按需授权的 `PurposeClipboardPaste`（`ControlClipboardFilesPrepare → Accept → 流式传输 → Ready` 与被控端纯元数据 `ControlClipboardFilesOffer → Pull`），接收端按精确 32 位 hex `batchID` 落盘到独立暂存目录 `<downloadDir>/.deskpeer-clipboard/<batchID>`（定期清理仅保留最近 4 批），写入本地 OS 剪贴板前须同步写入一致的 `clipboardHash(KindFiles, data)` 阻断回声循环；
  2. 桌面端（12T / N4 / 极简）远控视频舞台上的文件拖拽提示浮层必须在**外层遮罩与所有内层卡片/图标/文本子元素**上全部声明 `.PassThrough()`，否则鼠标在居中提示卡上松开文件时 MyGo `hitChain` 会命中内层卡片并吞掉底层视频舞台的 `DroppedFiles()`；拖拽经过期间同步把 `cs.fileDragOver` 纳入 `isVideoStageOccluded` 隐藏 Route B 原生直出层。
- **原因**：（1）直接放开 `PurposeClipboard` 会重演截图工具后台上传临时文件的回归，且旧代码 `setClipboardFiles` 使用 `FilesHash` 而 `pollClipboardOnce` 使用 `clipboardHash(KindFiles, data)` 导致写回剪贴板后必然误判变更并回声循环；（2）MyGo `.PassThrough()` 不自动继承到未标记的子元素，居中提示卡片会直接挡住屏幕正中落点。
- **证据**：2026-12-10 双向文件拖拽与复制粘贴开发期实测：`TestVideoDropOverlayRendersInAllThemes` 在 12T/极简首次直接复现居中提示卡吞掉 `tt.DropFiles(480, 320, ...)` FAIL，为内层元素补全 `.PassThrough()` 后三主题全绿；配套 `internal/filetransfer/clipboard_paste_test.go`、`cmd/deskpeer-agent/clipboard_files_paste_test.go`、`cmd/deskpeer/session_drag_drop_clipboard_test.go` 全量 `-race` 通过。
- **Seen**：1×（2026-12-10）
- **正确做法**：凡跨端文件剪贴板均用“元数据通告 + 按需单批授权暂存 + 一致哈希防回声”；凡覆盖在拖拽接收区上的 MyGo 提示浮层，外层与全部子节点一律 `.PassThrough()` 并用 `ui.Tester.DropFiles` 针对正中心坐标写回归测试。

### L-094 远控低延迟与鼠标跟手五重护栏：Route B 直出旁路、macOS 硬件光标形状同步、零抖动指针节拍、编码器零 B 帧/零前瞻与紧解码队列

- **规则**：
  1. **Route B 原生直出旁路 Fast-Path**：当 macOS `CAMetalLayer` 或 Windows D3D11 子 HWND 已初始化可见、未遮挡且分辨率未变时，`videoDisplayLoop` 必须直接调用 `tryPresentNativeFastPath` 提交 GPU 表面上屏，严禁每帧经 `sessionWin.Invalidate()` 绕道 MyGo UI 主线程重建整棵控件树并额外多等 1 个 VSync（状态文案仅每秒变更时按需更新 UI），同时在 `PresentSurface` 后二次复核 `stillActive` 防并发遮挡丢帧；
  2. **macOS 被控端硬件光标形状同步**：`internal/input/cursor_shape_darwin.go` 通过 `CGSCurrentCursorSeed()`（O(1) 零分配快路径）+ `[NSCursor currentSystemCursor]` 运行时探测同步光标形状，使 macOS 被控端与 Windows 一样支持 `HideRemoteCursor=true` + 0ms 本地硬件光标（消除 60–150ms 视频回环光标滞后）；
  3. **指针非阻塞高频发包与防定时器抖动**：`queuePointerMove` 严禁在 UI 主线程同步调用 `sendInput`（避免阻塞在 Pion SCTP 锁并与点击序号竞态），继续经 `pointerSendLoop` 异步发送，但把无序 UDP `pointer` 通道默认节拍收紧至 `4ms`（250Hz）/ 高刷 `2ms`（500Hz）、对 `mouse/move` 使用零反射序列化，且 `armTimer` 在目标时间未变（`≤ 500µs`）时跳过 `Stop/Reset` 消除高频鼠标定时器抖动；
  4. **硬件编码器显式零 B 帧 / 零前瞻**：Windows MFT 编码器在 `SetOutputType`/`SetInputType` 前后双设 `MF_LOW_LATENCY=1`、`CODECAPI_AVLowLatencyMode=true` 与 `CODECAPI_AVEncMPVDefaultBPictureCount=0`；macOS VideoToolbox 编码器在 `lowLatency` 下显式设 `kVTCompressionPropertyKey_MaxFrameDelayCount=0`；
  5. **紧原生解码队列**：`nativeDecodeQueueCap` 封顶为 `4` 帧（60fps ≤ 66ms、120fps ≤ 33ms），防止瞬时解码抖动长期积压出 16 帧（266ms）滞后。
- **原因**：每帧直出走 `sessionWin.Invalidate()` 会额外叠加 16–33ms 队列延迟并让 MyGo 主线程与 `PointerMove` 抢锁；macOS 原先 `CurrentCursorShapeSupported() == false` 导致控制端强制 `ui.CursorNone` 只能看视频里滞后一整个 RTT+采集+编解码周期的远端光标；Windows MFT 与 VideoToolbox 缺少零 B 帧/零前瞻参数在 Intel/AMD/Apple Silicon 硬件上会默认缓存 1–3 帧；`nativeDecodeQueueCap=16` 允许积压超过 250ms。
- **证据**：2026-12-10 端到端低延迟审计与回归测试：`TestDarwinCursorShapeSupportAndSeedFastPath`（本机 macOS 实测通过）、`TestDirectDisplayFastPathBypassesWindowInvalidateAndRespectsOcclusion`（验证 5 帧直出 0 次 `Invalidate()`、遮挡与切分辨率自动回退）、`TestQueuePointerMoveLeadingEdgeImmediateAndFastMarshal`、`TestPointerMoveCadenceAdaptiveAndFallback` 与 `TestPointerSeqNeverInvertsBetweenHoverAndClickUnderConcurrency`（`-race` 全绿）。
- **Seen**：1×（2026-12-10）
- **正确做法**：所有硬件直出呈帧优先走线程安全直出快路径避开 UI 主线程，光标同步遵循“O(1) seed 缓存 + 运行时能力探测”，编码器低延迟属性必须在媒体类型协商前后双设，解码队列严格有界（≤ 4 帧）。

### L-095 Windows Media Foundation GUID 须与 SDK 头文件逐字节校验、编解码选择器移除“自动”并永不隐去不可用项（置灰+原因说明）、默认启用 AV1 与硬解，以及 4K 零拷贝与跨网 P2P 首帧保护

- **规则**：
  1. **Windows Media Foundation / CodecAPI GUID 逐字节校验与 `AYUV`/`NV12` 解码纹理 `BindFlags` 安全回退**：`internal/media/mf_policy.go` 与 `mf_helpers_windows.go` 中的所有 COM/MF GUID 必须与 Windows SDK `mfapi.h` / `codecapi.h` 逐字节一致（`MFT_CATEGORY_VIDEO_DECODER = {d6c02d4b-6833-45b4-971a-05a4b04bab91}`、`CODECAPI_AVEncCommonMaxBitRate = {9651eae4-39b9-4ebf-85ef-d7f444ec7465}`），并由 `TestWindowsMediaFoundationGUIDSpecsAndDecodedBindFlags` 锁死；D3D11VA 解码池与直出上传纹理对 `AYUV`/`NV12` 优先使用 `BindFlags = 0`（兼容 `CopySubresourceRegion` 与 `CreateVideoProcessorInputView`），杜绝 `E_INVALIDARG`；
  2. **跨端移除“自动编码”与“自动硬软解”冗余档位，默认采用 `AV1` + `硬解`，不可用项严禁从界面消失**：桌面（12T / N4 / 极简）、Android 与 iOS 统一固定展示具体编码（`AV1` / `HEVC` / `H.264` / `VP9` / `VP8`，默认 **`AV1`**）与具体解码方式（`硬解` / `软解`，默认 **`硬解`**，兼容历史 `"auto"` 自动归一）；当某项能力在当前设备或码流下不可用（如本机显卡不支持 `AV1` 硬解、`HEVC`/`H.264` 不提供软解、远端无 `HEVC` 硬编，或 `AV1` 下无法开启 `4:4:4`）时，**必须保留原控件位置并置灰（`Disabled` + `0.45` 透明度）+ 展示具体原因文案**（符合 `L-028` 布局稳定与可解释性），底层自动回退当前会话解码方式但绝不覆写篡改用户持久化的 `硬解` 偏好；同时 `internal/server/handlers.go` 放行 `"hevc"`/`"h264"` 偏好持久化并在 `internal/client` 向后兼容旧版自托管服务端；
  3. **SDP Offer 阶段协商 `HEVC444Fmtp`、macOS `ScreenCaptureKit -> CVPixelBufferRef -> VideoToolbox` 零拷贝、跨网 P2P 冷启动重排余量与 >1080p 软解预缩**：`cmd/deskpeer-agent/approval.go` 在 Offer 到达（`videoSettings == nil`）且双端均声明 `HEVC444` + SDP 含 `profile-id=4` 时立即协商 `HEVC444Fmtp` 并对齐 `SessionRequestPayload.VideoCodec` 首帧直起目标编码，遗留 `Auto + 4:4:4` 严禁将硬编 `HEVC` 降级为软编 `VP9 4:4:4` 或在 `> 1080p60` 触发软编 `4:4:4`；macOS 原生管线通过 `StartDisplayStreamZeroCopy`（`queueDepth = 6`）直接传递保留的 `CVPixelBufferRef` 给 VideoToolbox 消除 4K60 每帧 3×33 MB CPU 拷贝；控制端对跨网直连（`srflx`/`prflx`）未测得 RTT/Jitter 的冷启动期提供 `140ms` 重排窗口避免首帧关键帧超时进入 `0fps` 停滞，并对 `> 1080p` 软件解码流在缩小视口（`shrink >= 1.35`，如 4K 缩至 53% 窗口）提前启用 FFmpeg Lanczos 预缩。
- **原因**：`v0.1.6` 发布后现场取证暴露五处叠加缺陷：（1）`mftCatVideoDecoder` 末字节误写为 `0x6a`（应为 `0x91`），导致 Windows CI（job `149139611921`）与所有 Windows 客户端 `MFTEnumEx` 对 `HEVC`/`H.264`/`AV1` 硬解全部返回 0 候选；（2）`setupOfferVideoTracks` 时 `videoSettings` 恒为 `nil` 导致 `HEVC 4:4:4` 永不协商，旧 `Auto + 4:4:4` 把 4K60 会话静默劫持到纯 CPU `VP9 4:4:4`（实测 `13 fps` + 1.97 GB/s RGBA 管道）；（3）跨运营商 P2P 首包期 RTT/Jitter 尚未出炉时重排超时仅 `50ms`，丢帧即卡入 `0fps`；（4）旧 UI 在本机无当前编码硬解（如点击 `AV1`）时直接把「硬解」按钮从界面删掉且篡改用户偏好为「自动」，造成按钮凭空消失、用户完全不知原因。
- **证据**：2026-12-10 Windows CI 日志 `job 149139611921`、本机 `macmini.local` 现场 `managed-agent.log`（会话 `74a2cd2ef8ca6169c0febbcae0f2b8d8`）、4K 用户实机截图（P2P `VP9 4:4:4` `13 fps` vs TURN `AV1` `59 fps`）与 SVT-AV1 / VideoToolbox 4K60 基准实测（4K60 SVT-AV1 `114.4 fps`）；新增跨端回归测试 `TestWindowsMediaFoundationGUIDSpecsAndDecodedBindFlags`、`TestOfferHEVC444NegotiationAndAuto444HardwareFirstGuardrail`、`TestConcreteVideoCodecsAndDecodersNeverDisappearIn12TAndN4`、`TestWANP2PColdStartReorderTimeoutAnd4KSoftwarePrescale`、Android `DecoderModeTest` 与 iOS `DeskPeerCoreTests` / `DeskPeerCoreVerify`。
- **Seen**：1×（2026-12-10）
- **正确做法**：新增平台底层 GUID/常量必写 SDK 字符串断言单测；任何跨端模式/编解码开关严禁因能力缺失而动态删除选项按钮，一律保持固定槽位、置灰禁用并给出可读原因文案。

### L-096 可滚动浮层内的点击测试必须先滚动到目标；macOS 零拷贝采集切 CPU 失败时必须保留零拷贝流

- **规则**：
  1. `ui.Tester.Click(label)` 不会把目标滚动到可视区域，且按标签中心做命中校验；凡目标位于 `ui.Scroll(...).MaxHeight(...)` 浮层底部（如 N4 `Display & quality` 的 `24M` 码率预设），测试必须先以浮层内的坐标 `Scroll(x, y, 0, dy)` 滚到底，再用 `Find` 断言目标 `W/H > 0` 后才点击，禁止依赖某个平台字体度量下“刚好露出几像素”的偶然可见；
  2. `sckNativeCaptureSource.SwitchToCPU()` 必须先成功打开 CPU `SCStream`，再在互斥锁内 `CompareAndSwap` 清除 `zeroCopy` 并换入新 `entry`/`slotPool`；打开失败时必须关闭半成品 CPU 流并保持零拷贝流与 `zeroCopy=true`，否则 `ReadSurface` 会永久轮询空的 CPU 三缓冲，把可恢复的编码器回退变成永久 `0fps`/黑屏；`StartDisplayStreamZeroCopy` 返回 `FrameSize() <= 0` 时也必须先 `Close()` 再回退 CPU 采集，严禁泄漏已打开的流。`entry`/`slotPool` 跨协程读写（`SwitchToCPU` 在编码协程、`ReadSurface`/`Close` 在采集协程）必须用同一把互斥锁保护，接口值赋值不是原子的，无锁换入会产生 torn interface 崩溃；切换期间旧流的读失败必须重试新 CPU 路径而不是终止采集。
- **原因**：MyGo 的文本标签即使被滚动视口裁掉也仍会出现在 `Texts()`/`HasText()` 中，但 `Click` 会以“目标无可见面积”报错；同一浮层内容在 Apple Silicon、Windows 与 macOS Intel runner 上的字体度量略有差异，`24M` 在本地只剩 `8.78px` 高、在 Intel runner 上完全落到视口外，导致同一提交只在 `test (macos-15-intel)` 失败；零拷贝回退则是在 `Encode` 首帧失败时唯一能救活会话的路径，先清标志再开流会把恢复路径变成死路。
- **证据**：2026-12-10 PR #90 `ci` run `48583118704` 的 `test (macos-15-intel)`（job `149282145428`）在 `TestN4SettingsOmitsCodecAndBitrateAndSessionDisplayHasBoth` 失败：`ui: "24M" has no visible area`；本地同测试测得 `24M` rect `H=8.78`（1280×800、y=690），滚动到浮层底部后恢复完整可点；新增 darwin 单测 `TestSwitchToCPUKeepsZeroCopyStreamWhenCPUStreamFailsToOpen`、`TestSwitchToCPUReplacesZeroCopyStreamOnlyAfterCPUStreamOpens` 与并发 `-race` 用例 `TestSwitchToCPUIsRaceFreeWithConcurrentReadSurface`。
- **Seen**：1×（2026-12-10）
- **正确做法**：可滚动浮层内的控件测试一律“先滚动、再断言可见、后点击”；平台采集源切换后端时必须“先建新、后换旧、失败不动旧”，并用可注入的 `openDarwinSCKEntryFn` 覆盖失败与成功两条路径。

### L-097 显式默认 AV1 必须沿用 Auto 的软编可持续性回退；跨网首帧重排下限必须覆盖「已测得 RTT/Jitter 但首帧未到」阶段

- **规则**：
  1. 控制端默认选择 `AV1` 时，主机端 `applyVideoSettings` 必须对显式 `AV1` 请求执行与 `autoVideoCodecForHost` 相同的可持续性判断：当 AV1 只能软件编码（`libsvtav1`/`libaom-av1`）且像素率超过 `1080p60`（SVT-AV1 多帧线程会排队 65–184ms）或自动档位会落到 preset `>= 9`（丢失屏幕内容工具）时，本会话改用**已确认的硬件 HEVC/H.264** 编码，但绝不覆写控制端保存的 AV1 偏好，也绝不降级到另一套软件编码（VP9/VP8）；控制端编码选择器同时展示「本会话因 AV1 软编无法稳定运行而改用硬件编码」的可读提示。
  2. 跨网 P2P（`srflx`/`prflx`）的重排超时不能只在 `rtt == 0 && jitter == 0` 时给 140ms：从连接建立到首帧渲染完成之间（上限 10s）即使 RTCP 已测出小 RTT/Jitter，也必须维持 `max(140ms, 动态值)`；首帧渲染后恢复动态值。`wanDirectActive` 必须在 telemetry 每秒按当前 `SelectedCandidatePair` 刷新，覆盖 relay↔P2P 切换。
- **原因**：现场 `v0.1.6` 的 Windows→Mac 跨网会话在进入时已测得 `RTT 36.9ms / Jitter 55.3ms`，但仍先经历 `0 fps`；仅覆盖「RTT/Jitter 为 0」的冷启动窗口无法保护这一段。另一面，显式 `AV1` 默认绕过了 Auto 早已验证的软编回退策略，在没有 AV1 硬编的 Apple Silicon 主机上会把 4K60 丢给纯 CPU SVT-AV1。
- **证据**：2026-12-10 用户会话诊断 `74a2cd2ef8ca6169c0febbcae0f2b8d8`（P2P `VP9 4:4:4` 1080p60、进入即 0fps）与 `bba2d97366645bac67d723ed817a96b5`（TURN/AV1 0.47Mbps 卡顿）；新增单测 `TestExplicitAV1RequestKeepsAV1OnlyWhenSustainable`、`TestWANP2PColdStartReorderTimeoutAnd4KSoftwarePrescale`（含 RTT 36ms/Jitter 55ms → 237ms 动态值与首帧前 140ms 下限）、`TestCodecUIExplainsAV1SoftwareFallbackToHardware`。
- **Seen**：1×（2026-12-10）
- **正确做法**：产品默认值（AV1/硬解）只决定**偏好**，主机端必须拥有“当前码流不可持续就换硬件编码”的会话级否决权，并把原因回传 UI；任何冷启动网络保护都必须以“首帧是否已渲染”为边界，而不是以“RTT/Jitter 是否已测得”为边界。

### L-098 macOS CI 与发布流水线统一使用零排队 `macos-15-intel` 交叉构建 `arm64`/`amd64` 与无签名 IPA，且 `xcodegen` 禁止走裸 `brew install`

- **规则**：`.github/workflows/ci.yml`（`ios`）与 `.github/workflows/release.yml`（`macos-media` 双架构、`macos` 与 `ios`）统一运行在零排队的 `macos-15-intel`（配备 Xcode 16 通用 macOS/iOS SDK）上：`tools/build-ffmpeg-minimal-macos.sh` 在 `host_arch != platform_arch` 时显式传入 SVT-AV1 `-DCMAKE_SYSTEM_NAME=Darwin -DCMAKE_SYSTEM_PROCESSOR=$platform_arch`、Meson `--cross-file`（`cpu_family = aarch64`）与 FFmpeg `--enable-cross-compile --arch=aarch64 --target-os=darwin` 并校验 `lipo`/`otool`/`nm` 导出符号（同构架构跑完整运行时编解码冒烟）；`xcodegen` 优先复用镜像预装二进制、缺失时校验 SHA-256 下载官方通用二进制压缩包，严禁在 Intel runner 上执行裸 `brew install xcodegen`。
- **原因**：GitHub 托管 `macos-15`（Apple Silicon `arm64`）池在高峰期频繁出现容量枯竭，任务排队满 15m0s 后直接被系统取消（`The job was not acquired by Runner of type hosted even after multiple attempts — Due to capacity constraints, jobs targeting macOS arm64 runners may experience longer queue times`），而 `macos-15-intel` 队列始终秒级分配且自带完整 `arm64`/`x86_64` 交叉编译 SDK。
- **证据**：2026-12-10/11 `v0.1.7` 发布流 run `48590842807`（job `149310220344`）与 run `48594730937` 的 attempt 1（job `149324405775`）、attempt 2（job `149340391340`）连续 3 次在 `macos-15` 排队 15m0s 被取消，而同轮 `macos-15-intel` 均 0 秒分配并在 14m11s 完成编译；本地实测 `DESKPEER_BUILD_HOST_ARCH=x86_64 bash tools/build-ffmpeg-minimal-macos.sh arm64` 完整交叉编译通过（启用 ARM64 `neon_i8mm` 汇编并通过全部 12 项符号与框架校验），配套 `internal/repoguard/workflow_contract_test.go` 拦截裸 `brew install xcodegen`。
- **Seen**：1×（2026-12-11）
- **正确做法**：所有 macOS/iOS 构建与交叉打包统一在稳定可用的 runner 池通过通用 SDK 完成，跨架构构建显式配置 CMake/Meson/Autotools 交叉目标，纯命令行工具优先校验预装与固定 SHA-256 预编译包。

### L-099 macOS PTY 父进程必须持有 slave FD 直至子进程退出且 `TIOCOUTQ == 0`，Linux 进程存活探测必须消解 `/proc/<pid>/stat` 回收 TOCTOU

- **规则**：
  1. `internal/terminal/pty_darwin.go` 在 `cmd.Start()` 后**严禁立即关闭父进程的 `slave` FD**：必须由单一协调 goroutine 持有 `slave` 直至 `<-sess.waitDone`（子进程已退出）且 `unix.IoctlGetInt(slaveFD, unix.TIOCOUTQ) <= 0`（XNU `tp->t_outq` 已完全排入 master 管道，或 `Session.Close()` 显式关闭，辅以 `5s` 安全上限），并在 `sess.closeHook` 中确保 `slave` 与子进程组在 `master.Close()` 之前关闭；
  2. Linux 下通过 `kill(pid, 0)` + `/proc/<pid>/stat` 判断进程是否存活（过滤 `'Z'`/`'X'` 僵尸态）时，若 `os.ReadFile("/proc/<pid>/stat")` 返回 `os.ErrNotExist`/`syscall.ESRCH`，必须判定为**已退出**（而非跳过分支默认返回 `true`），且轮询循环一旦观测到进程已死不得二次无保护探测。
- **原因**：
  1. 在 XNU（`bsd/kern/tty_pty.c`）中，最后一个 `slave` FD 关闭会立即进入 `ptsclose() -> ttyclose() -> ttywait() (~600ms) -> ttyflush(FREAD|FWRITE)`；若父进程在 `cmd.Start()` 后立即 `slave.Close()`，高负载 CI runner 上 Go 调度器延迟 master 读取协程超过 600ms 就会导致短生命周期命令输出被内核清空（`got ""`，耗时恰好 `0.65s`）；
  2. Linux 下孙进程收到 `SIGTERM` 刚变为僵尸态时 `kill(pid, 0)` 返回 `nil`，紧接着被 `PID 1` 回收后 `ReadFile("/proc/<pid>/stat")` 返回 `ENOENT`，忽略错误落入 `return true` 会产生“孙进程存活”假阳性（耗时恰好 `0.41s`）。
- **证据**：2026-12-09 commits `4970176` / `e5c5968` 与 2026-12-11 PR #92 CI run `48604601914`（`test (macos-15-intel)` job `149360046647` `TestPTYDirectCommandNeverFallsBackToShell (0.65s)`、`test (ubuntu-latest)` job `149360046576` `TestAgentRunnerZeroShellInjectionAndProcessGroupCancel (0.41s)`）；新增可证伪回归测试 `TestDarwinPTYRetainsOutputAcrossMasterPumpStall`（注入 750ms 读取延迟：旧代码 100% `got ""` 失败，新代码通过）与 `TestUnixProcessAliveFromLinuxStatHandlesReapTOCTOU`。
- **Seen**：2×（2026-12-09, 2026-12-11）
- **正确做法**：涉及内核 PTY 队列与进程表回收的跨协程/跨进程生命周期代码，必须显式锚定内核引用计数与错误分支，并用注入超过内核超时阈值延迟的确定性回归测试验证。

### L-100 `set -o pipefail` 脚本中禁止用 `printf ... | grep -q` 做符号/字符串包含判断（grep 提前退出会让 printf 收到 SIGPIPE 并产生假失败）

- **规则**：任何 `set -euo pipefail` 的构建/校验脚本，判断变量中是否包含某个字符串时必须改用 here-string（`grep -Fq "$needle" <<<"$haystack"`）或先写入临时文件再 `grep`，严禁 `printf '%s\n' "$haystack" | grep -Fq "$needle"`；`internal/repoguard/workflow_contract_test.go` 的 `TestMacOSFFmpegCrossSymbolCheckAvoidsPipefailSIGPIPE` 锁死该约束。
- **原因**：`grep -q` 命中第一个匹配就关闭管道，若 `printf` 的剩余输出超过管道缓冲（`nm` 输出 10MB 级二进制时必然发生），`printf` 收到 `SIGPIPE` 以 141 退出；`pipefail` 取管道中最右侧非零状态，于是“符号明明存在”却被判为 `missing symbol` 并让整个交叉编译失败。该问题与架构相关的符号表顺序有关，所以同一脚本 amd64 通过、arm64 失败，极难靠肉眼定位。
- **证据**：2026-12-10/11 `v0.1.7` 发布流 run `48616973190` 的 `macos-media (macos-15-intel, arm64)`（job `149404761423`）在 `nm "$dest/ffmpeg"` 后报 `tools/build-ffmpeg-minimal-macos.sh: line 361: printf: write error: Broken pipe` 紧接 `cross-compiled FFmpeg missing symbol: _ff_avfoundation_demuxer`，而同轮 amd64 leg 成功；本地用已发布 arm64 `ffmpeg` 复现同一 `printf | grep -Fq` 返回非零、改为 here-string 后 12 个必需符号全部命中。
- **Seen**：1×（2026-12-11）
- **正确做法**：构建脚本里的“文本包含”判断一律 here-string/临时文件；凡是 `pipefail` + 提前退出的消费者（`grep -q`、`head`）组合都要审查 producer 是否会 SIGPIPE。

### L-101 PLI 风暴不得用反复重启软件编码器来补帧；移动端输入法自动弹出必须由被控端 `cursor.shape` 驱动；iOS 旋转锁只能收窄方向掩码

- **规则**：
  1. **软件编码器（`libsvtav1` / `libvpx-vp9` / `libaom-av1`）的 PLI 补帧重启必须限流到每 `rtcpSoftwareKeyframeRestartCooldown`（20s）最多一次**：风暴计数与 `lastSoftwareKeyframeAt` 必须在同一把 `pliMu` 内判定，超限时只记一条 `skipping PLI storm encoder restart` 警告并**继续执行码率降档**（`videoBitrateScale` step-down 与 `bitrateCeilingScale` 仍然生效），严禁 `return` 掉降档逻辑；原生硬编（ForceIDR）路径不受此限。同时软件编码的关键帧码率尖峰必须封顶（SVT-AV1 `max-intra-bitrate-pct` ≤ 300），因为 800% 的尖峰在 24 Mbps 档位等于瞬时 192 Mbps。
  2. **手机端「点输入框就弹输入法」必须由被控端推送的光标形态驱动**：主机 `runCursorShapeSync` 必须**始终**运行（不能只在 `hideCursor` 时启动），客户端在 `cursor.shape == "text"` 时拉起本机 IME；不得靠"点击后无条件弹键盘"，否则在远端桌面、按钮、视频区域点一下也会强弹键盘。
  3. **iOS 没有 per-app 旋转锁 API**：旋转锁定只能把 `supportedInterfaceOrientations` 收窄到**当前**轴，并避免在锁定瞬间重新请求几何旋转；Android 用 `ActivityInfo.SCREEN_ORIENTATION_LOCKED`（保持当前方向），不要用 `SENSOR_LANDSCAPE`/`PORTRAIT` 顶替，否则锁定会跳轴。
- **原因**：`v0.1.7` 现场日志（会话 `59b1dbcc9fac6f020eb67f3352b1568c`，P2P `srflx`↔`srflx`、AV1、1920x1088@60、`loss_percent=0`）显示 07:22:48 / 07:22:56 / 07:23:19 / 07:23:34 每 8–23s 就有一条 `sustained PLI storm received; restarting video encoder for immediate keyframe`，紧接着是新的 `video encoder started codec=av1 encoder=libsvtav1`：每次重启丢弃全部参考帧 → 下一帧 P 帧无法解码 → 控制端再发 PLI → 再重启，`dropped_frames` 与 `last_blocked_ns` 一路涨到 15.5 ms，画面永久 0 fps；而 `max-intra-bitrate-pct=800` 让 24 Mbps 档位的关键帧瞬间冲击约 192 Mbps，是这条回路的点火器。另一面，手机端此前**完全没有接收光标形态**（`ControlMessage` 无 `cursor` 字段），主机也只在隐藏光标时才同步，所以"点输入框自动弹输入法"在协议层就不可能实现；iOS 若在锁定后仍请求 `requestGeometryUpdate`，会与 `supportedInterfaceOrientations` 收窄冲突并产生跳轴。
- **证据**：2026-12-11 本机 `~/Library/Application Support/DeskPeer/managed-agent.log`（会话 `59b1dbcc9fac6f020eb67f3352b1568c`，07:22:48–07:23:34 四次重启 + `adaptive video bitrate scale=72 ceiling=72`）、用户会话诊断（RTT 12.4ms / Jitter 10.84ms / Loss 0.00% / Inbound 0.00 Mbps / 0 fps）；新增回归测试 `TestSoftwarePLIStormRestartIsCooldownBounded`（首次风暴重启、冷却内两次风暴不重启、冷却后允许重启）、`TestConsecutivePLIStormsStepDownBitrateEvenWithZeroRTCPLoss`（冷却内仍逐级降档 100→70→52）、`TestRequestKeyframeTriggersFastNativeForceIDRWithRateLimit`（原生路径不受软件冷却影响）；移动端 Android `SessionOrientationTest.rotationLockFreezesCurrentOrientationAndUnlocksBackToSensor` 与 iOS `DeskPeerCoreTests` / `DeskPeerCoreVerify` 的 `withRotationLock` 断言。
- **Seen**：1×（2026-12-11）
- **正确做法**：任何一个"补帧 → 重启 → 仍丢帧"的反馈环都必须先限流重启、再靠码率与周期 GOP 自愈；跨端交互能力（输入法、光标、剪贴板）必须先在协议层确认有推送源，再写客户端 UI 反应；平台没有直接 API 的开关（iOS 旋转锁）用"收窄掩码"实现而不是伪造几何请求。

### L-102 iOS 16 部署目标下禁止使用 iOS 17+ 的 SwiftUI `onChange(of:) { old, new in }` 双参数闭包；`swiftc -parse` 不能替代 `xcodebuild` 的可用性校验

- **规则**：`ios/project.yml` 的 `deploymentTarget.iOS = "16.0"`（含 `DeskPeerCore` SwiftPM 包）未升级前，任何 SwiftUI 视图只允许使用**单参数**的 `.onChange(of:) { newValue in … }`；`.onChange(of:) { oldValue, newValue in … }`、`onChange(of:initial:_:)` 等 iOS 17 起才有的重载一律禁止。新增此类用法必须由 `internal/repoguard/ios_availability_test.go` 的 `TestIOSAppUsesIOS16CompatibleOnChange` 拦下；升级部署目标时必须同步删除该守卫并复跑 `ios` job。
- **原因**：`tools/verify-local.sh` 的 `[ios] swiftc -parse DeskPeerApp` 只做**语法**解析，不解析 SDK 的 availability 元数据，因此在仅装 CommandLineTools 的 Mac 上，iOS 17+ API 会“本地全绿、CI 必挂”；而 `xcodebuild -destination 'generic/platform=iOS'` 会直接报 `error: 'onChange(of:initial:_:)' is only available in iOS 17.0 or newer`，并让 `CI Gate` 整体失败、自动合并被阻塞。
- **证据**：2026-12-11 PR #94 `ci` run `48677003564` 的 `ios` job（`149617675769`）在 `Verify unsigned iOS app build` 步骤 `Process completed with exit code 65`，日志唯一编译错误为 `ios/DeskPeerApp/Views/SessionView.swift:115:10: error: 'onChange(of:initial:_:)' is only available in iOS 17.0 or newer`；同一提交的 `bash tools/verify-local.sh --all` 与 `swiftc -parse` 全部通过。新增守卫后，把该行改回 `{ _, shape in }` 立即得到 `ios/DeskPeerApp/Views/SessionView.swift:117 uses .onChange(of:) { old, new in }, which needs iOS 17+`。
- **Seen**：1×（2026-12-11）
- **正确做法**：跨端可用性差异（iOS 部署目标、Android minSdk、Windows 版本）必须在**本机可执行的静态守卫**里固化，而不是依赖只有 CI 才装的完整 SDK；本地 `-parse` 类检查只当作“语法拼写检查”，不当作 API 兼容性证据。

### L-103 持有 `sync.Mutex` 时禁止回调可能重入同一把锁的函数；RTCP/ABR 状态更新与 `requestVideoReconfigure` 必须分离

- **规则**：`adjustVideoBitrate` 等 RTCP/ABR 路径只允许在 `s.bitrateMu` 内**修改状态并算出决策**，一旦要触发 `requestVideoReconfigure()` / `requestUrgentVideoReconfigure()` / `sendVideoPolicy()`（它们会经 `tryApplyNativeDynamicBitrate → syncNativeIntraRefresh → desiredNativeIntraRefreshFrames` 再取 `s.bitrateMu`），必须先解锁再调用。任何“持锁 → 调用会读同一把锁的公共方法”的写法都要改成「闭包内加锁计算、返回决策；闭包外记录日志/触发重启」。新增此类路径必须配一条带超时的回归测试（`go func` + `select { case <-done: case <-time.After(5s): t.Fatal(...) }`），因为自死锁在 CI 里表现为整包超时而不是断言语义错误。
- **原因**：`sync.Mutex` 不可重入。`adjustVideoBitrate` 旧代码在持锁状态下调用 `requestVideoReconfigure()`，原生编码器路径会回到 `desiredNativeIntraRefreshFrames()` 再次 `Lock()`，于是 RTCP 读取协程永久阻塞；其后 RTP pacer 与写帧队列都堵在这把锁上，画面直接停在 0 fps，而主机日志里的编码器仍然“健康运行”、`loss_percent` 甚至为 0——这正是用户反复报的“突然 0fps”最难解释的一种：没有任何错误日志。
- **证据**：2026-12-11 本地用真实代码路径复现（`cmd/deskpeer-agent/video_bitrate_deadlock_test.go`）：旧代码 `--- FAIL: TestNativeAdaptiveBitrateDoesNotDeadlockOnBitrateMutex (5.32s) ... adjustVideoBitrate deadlocked while re-entering s.bitrateMu (permanent 0 fps freeze)`；改为闭包内加锁后同测试 0.15s 通过，`go test -count=1 -race` 亦通过；同期现场日志（会话 `59b1dbcc9fac6f020eb67f3352b1568c`、`00:15:29`–`00:16:03`）显示 ABR 连续降档期间编码器反复重启。
- **Seen**：1×（2026-12-11）
- **正确做法**：把“状态机更新”和“触发副作用”在锁的边界上一次切开；对任何持锁回调都问一句“它会不会走回这把锁”。跨协程可观察的副作用（重启、发策略、打日志）一律放到临界区之外。

### L-104 限流必须用「尾部合并」而不是「丢弃」：被抑制的那次变更必须在冷却到期时补发，否则状态永远停在旧值

- **规则**：任何“每 N 秒最多执行一次”的重活限流（典型：软件编码器改码率/重启、FFmpeg 重配、批量上传触发），被抑制的请求**不得直接 `return` 丢弃**，必须合并成**一次尾部补发（trailing edge）**：记录 `lastRunAt`，冷却内的请求只计算 `remaining = cooldown - (now - lastRunAt)` 并挂一个 `time.AfterFunc(remaining, flush)`；`flush` 重新读取最新期望状态再执行。由于窗口内每个请求的到期时刻都等于 `lastRunAt + cooldown`，同一窗口只需**一个**定时器，重复请求直接复用它。新增该模式必须配一条双向断言测试：①冷却内不立即执行；②冷却到期后补发确实执行且携带最终值。
- **原因**：我曾用最简单的“冷却内跳过重启”实现秒级限流，测试立刻暴露致命缺陷——ABR 在冷却窗口内降到新码率后再无新事件，弥补动作永不发生，编码器会**永久停在旧（过高）码率**，比原本的重启风暴更糟：画面持续被拥塞挤压而不再有任何自愈机会。限流的目的应是“减少执行次数”，绝不能变成“让变更丢失”。
- **证据**：2026-12-11 现场日志会话 `59b1dbcc9fac6f020eb67f3352b1568c` 段 `00:15:29`–`00:16:03`（34 秒内 6 次 `video encoder started codec=av1 encoder=libsvtav1`，`scale 50→43→21→12→6→3`）；先实现的“丢弃式”限流被 `TestSoftwareBitrateRestartCoalescesInsideCooldownAndStillApplies` 直接判失败（把实现改回丢弃后报 `coalesced bitrate change never applied after the cooldown (encoder stuck at the old bitrate)`），改为尾部合并后同测试通过且突发 20 次请求只产生 1 次重启。
- **Seen**：1×（2026-12-11）
- **正确做法**：限流器只回答“现在能不能执行”；不能执行时由调用方/限流器负责**预约**一次补发，并在补发时读取最新状态而不是回放旧参数——这样既能压住重启风暴，又保证最终一致性。

### L-105 横屏会话的工具栏/顶栏是「实体 chrome」而不是黑边装饰：16:9 桌面铺满宽度时禁止用浮层压在画面上，必须按实测栏高收缩交互舞台

- **规则**：当远端画面在横屏视口中**铺满宽度**（`scale = min(w/W, h/H)` 取到宽度比，如 1920×1080 进 1024×466）时，上下没有可借用黑边，顶栏与工具栏会直接盖住真实远端内容。此时只要控件栏处于展开状态（且未进入键盘模式），交互舞台必须按栏的**实际高度**内缩（`padding(top=实测顶栏, bottom=实测底栏)`），并让 `stageSize` 跟随内缩后的舞台测量，保证手势归一化坐标与光标换算仍对齐；栏收起后立即恢复满屏。禁止把固定 dp 的“估算高度”当作长期方案，也禁止用“压低透明度/加模糊”掩盖遮挡。
- **原因**：竖屏时 16:9 画面多有余量、黑边在上下面，浮层恰好压在黑边上看不出来；横屏后同一浮层压的是 macOS Dock / 任务栏 / 远端应用按钮，用户实际表现是“点不到、切不了程序”（本次反馈原话：“发现没办法切程序呢挡住了”“上下都有被挡住”“竖屏能操作”）。这与 `L-028`（布局稳定）不矛盾：内缩只发生在控件栏展开的显式状态，收起即恢复，且高度用实测值避免跳动。
- **证据**：2026-12-11 用户 Android 横屏实机截图两张（1024 宽横屏：顶栏 `P2P · 43ms` 与底部快捷键行 + 工具条同时压住画面，远端 Dock 不可点；同设备竖屏可正常操作）。修复后 12T 用 `onSizeChanged` 实测顶/底栏高度内缩舞台，N4 与 iOS（12T/N4）采用同一规则；Android `compileDebugKotlin` + `testDebugUnitTest`、`TestMobileN4DirectoriesCleanWhenPresent`（N4 文件仍 ≤400 行）与 iOS `swiftc -parse` 均通过。
- **Seen**：1×（2026-12-11）
- **正确做法**：任何“浮层压在视频上”的会话 HUD，都先在目标视口比例下算一遍是否存在黑边可借；没有黑边就必须内缩舞台并同步 `stageSize`，同时保持“展开才内缩、收起即恢复”。

### L-106 更新镜像源必须「路径同构 + 主机改写 + 自动回退」，且镜像磁盘要先算预算再决定保留几个版本

- **规则**：
  1. 镜像**不要**另造目录规范：远端直接复制 GitHub 的 `/<owner>/<repo>/releases[/latest]/download/<file>` 布局，客户端只做 `github.com` → 镜像主机 的**纯主机改写**（`internal/updatecache.MirrorURL`）。这样清单里的相对/绝对资源 URL、`install.sh`、`SHA256SUMS` 全部原样可用，且新增仓库无需改客户端代码。
  2. 下载源必须是**有序候选**而非单点：`自动` = `[镜像, GitHub]`；任一候选 404/403/5xx/超时/TLS 失败就换下一个；`镜像`/`GitHub` 是用户可选的固定档。缓存键保持**按 URL** 计算，镜像与 GitHub 各自续传，互不污染对方 `.part`。
  0. **镜像地址严禁写入公开源码/文档**：含 IP 的镜像地址只能通过 `DESKPEER_MIRROR_BASE`（Release 用仓库变量）由 `deskpeer-buildprep` 生成到 git-ignored 的 `internal/updatecache/mirror_base_build.go`；源码内保持空值（等于只用 GitHub），自建用户用 `DESKPEER_UPDATE_MIRROR` 覆盖。
  3. 镜像容量先预算再同步：本机 40 GB 且 GoNavi 已占 6.1 GB，单版本 DeskPeer 资产约 **532 MB**（deskpeer + deskpeer-updates 两仓库合计），因此同步脚本必须默认只保留最新 2 个版本并自动清理旧 tag 目录。
- **原因**：自建镜像最容易犯的错是“只镜像大文件、清单仍指 GitHub”，结果客户端拿到的下载地址依旧打 GitHub；或者反过来只改清单不改路径，404 后没有回退，更新直接失效。另造目录规范还会让 `install.sh`/`SHA256SUMS` 里的相对链接失效。磁盘不看预算则会把 40 GB 的共用 CDN 机器一次灌满。
- **证据**：2026-12-11 阿里云深圳镜像上线：`https://<mirror-host>:8443/Syngnat/deskpeer-updates/releases/latest/download/update-darwin-arm64.json` 返回 200，APK 分段请求返回 206/1 MiB；v0.1.7 双仓库合计 532 MB；`TestMirrorURLRewritesOnlyDeskPeerReleasePaths`、`TestSourceCandidatesMirrorFirstWithGitHubFallback`、`TestUpdateSourceModeIndexRoundTrip` 锁定改写与三段选择；`deploy/mirror/sync-deskpeer-mirror.sh` 默认 `keep=2`。
- **Seen**：1×（2026-12-11）
- **正确做法**：镜像 = 同构路径 + 主机改写 + 有序回退 + 按磁盘预算的保留策略；把“源选择”做成显式用户设置（自动/镜像/GitHub），而不是写死在某处常量里。

### L-107 CI 长任务必须显式设置 `timeout-minutes`，否则卡死的 runner 会以 6 小时默认值永久占住合并门禁

- **规则**：`.github/workflows/ci.yml` 中所有可能长时间运行的 job（`test` 矩阵、`android`、`ios`、`cross-build`）都必须显式声明 `timeout-minutes`，取值需显著高于正常耗时（当前：`test` 40、`ios` 40、`android` 30、`cross-build` 25、`repoguard` 10），并保留 `windows-vdd` 的 20。新增长任务 job 时同样必须给超时。
- **原因**：GitHub 托管 runner 偶发卡死（今天 `ios` 的 `Verify DeskPeerCore Swift package` 与 `android` 的 `Verify Android client` 各自在一个步骤里停留 30+ 分钟），而未声明超时的 job 默认可跑 **6 小时**；`CI Gate` 只有等全部 job 结束才会执行，于是 PR 永远处于 `BLOCKED`，自动合并与发版被无声拖死，表现为“CI 一直转圈”，与代码失败完全不同。
- **证据**：2026-12-11 PR #96（`feat/mirror-download-source`）run `48689265913`：`ios` 自 `01:29:17Z` 起在 `Verify DeskPeerCore Swift package` 停留 27+ 分钟，`android` 同步骤停留 25+ 分钟；同期 `plan`/`repoguard`/`test (ubuntu-latest)`/`cross-build` 均在数分钟内完成。
- **Seen**：1×（2026-12-11）
- **正确做法**：CI 的每个 job 都当作可能挂死来设计——显式超时 + `fail-fast: false` 保留其余结果；排障时先看 job 的步骤时间戳（`gh api .../actions/jobs/<id>`）确认是“卡在一步”还是“真的慢”，不要凭总时长臆断。

### L-108 断言“时间节奏”的单元测试必须注入假时钟，禁止用 `time.Sleep` 制造窗口

- **规则**：凡是断言“在某时间窗内应/不应触发”的测试（指针拖动 250Hz/120fps 节奏、节流/防抖、重试退避、看门狗），必须通过可注入时钟（`controllerSession.nowFn`、`n4Cache.nowFn` 等既有测试缝）把时间**显式推进**，断言基于确定的虚拟时间；禁止 `time.Sleep(2ms)` + 依赖真实调度间隔落在某个窗口内。新增此类逻辑时同时提供 `nowFn` 注入点。
- **原因**：`time.Sleep` 只保证“至少睡这么久”，在负载高的 CI runner 上两次调用之间的真实间隔可能远超窗口（例如 60fps 的 8ms 窗口被拖到 8ms 以上），于是“应当仍 pending”变成“已经 flush”，测试随机失败且与代码正确性无关。这类抖动会直接卡住发版门禁。
- **证据**：2026-12-11 PR #96 run `48691593235` 的 `test (macos-15-intel)`（job `149670540835`）在 `test and vet desktop UI package` 失败：`--- FAIL: TestQueueDragMoveUses250HzCadenceAtHighFPS (0.01s)`，同测试在 2026-12-10 `v0.1.7` 发版 attempt 1 也曾偶发失败；改为 `cs.nowFn` 假时钟后本地 0.03s 稳定通过。2026-12-16 PR #161 run `49823459982` 的 `test (macos-15-intel)`（job `153512047107`）又出现同类抖动：`TestLockedDisplayStreamCaptureLoopKeepsTargetCadenceWithSlowCapture` 用 `time.Sleep(600ms)` 只得到 23 帧（阈值 24），`TestRunNativeEncodeLoopSharedD3D11SuppressedNilStormDoesNotSpin` 在 240ms 窗口只得到 6 帧（阈值 10）；前者改为注入 `lockedCaptureScheduler` 虚拟时钟（31 帧确定性通过），后者改为 400ms 宽松进度下限仍保留 anti-spin 比值断言。
- **Seen**：3×（2026-12-10, 2026-12-11, 2026-12-16）；已晋升至 [`docs/code-standards.md`](docs/code-standards.md) §3
- **正确做法**：时间相关断言一律“虚拟时间 + 注入时钟”；真实睡眠只用于跨进程/网络集成测试，并且必须留足数量级余量。

### L-109 CI 里的 `go test` 必须显式 `-timeout`，桌面 UI/cgo 测试挂死时默认 10 分钟也不会打印可诊断堆栈

- **规则**：`.github/workflows/ci.yml` 中每个 `go test` 调用都要带 `-count=1` 与显式 `-timeout`（桌面 UI 包 240s，其余按正常耗时的 3–5 倍）。任何人都不要依赖 `go test` 默认的 10 分钟：MyGo UI/cgo 用例可能卡在主线程或原生事件循环里，连 panic 超时都无法展开。
- **原因**：macOS/Windows 的 `test and vet desktop UI package` 步骤在 2026-12-11 多次整段挂死（同一 job 40 分钟超时都未生效），CI Gate 因此永远红/黄，发版被迫停摆；没有显式 `-timeout` 时，失败既不产生可读堆栈，也不产生可重跑的“失败”状态。
- **证据**：2026-12-11 PR #96 run `48693905167`：`test (macos-15-intel)` 自 `01:58:52Z` 起在 `test and vet desktop UI package` 停留 37+ 分钟；`ios` 的 `Verify DeskPeerCore Swift package` 自 `01:54:58Z` 起停留 41+ 分钟；两者均未按 `timeout-minutes` 及时收敛。
- **Seen**：1×（2026-12-11）
- **正确做法**：CI 的 Go 测试一律显式限时；若某平台长期无法在限时内完成，再考虑拆分/降级该平台的该包用例，并单独记录决策与替代覆盖。

附：L-109 落地时把 macOS 的 `cmd/deskpeer` **UI 包测试**限定在 Windows 运行，macOS 改为 `go vet` + `go build ./cmd/deskpeer`。依据是 2026-12-11 多次 `macos-15-intel` job 在 `test and vet desktop UI package` 内挂死 40+ 分钟且 `timeout-minutes` 未生效，导致 PR #96 的 `CI Gate` 反复红灯；Windows 仍跑完整 UI 行为测试，macOS 仍编译全部控制面代码，darwin-only 编译错误依旧会被拦下。

### L-110 延迟优化必须做成可回退、可度量的“预设 + 分段计时”，禁止直接改常态时序参数

- **规则**：任何降低端到端延迟的时序放宽/收紧（采集相位闸门、RTP 重排兜底超时、播放队列节奏）都必须：(1) 默认关闭、由用户显式开启同一枚「低延迟优先」预设，且预设经协议单字段下发；(2) 先落地分段计时（到达→解码→排队→上屏，均值 + p95）作为唯一验收依据；(3) 只在现场已证实的健康场景（P2P 低 RTT、无抖动）内缩短等待，把历史上修过的危险区间（34.3 ms RTT + 39.26 ms 抖动、WAN 冷启动首帧、relay 窄带）写成显式回归断言。
- **原因**：本次（2026-12-11）用户反馈“fps 非常不稳、画面拖影”但 RTT 始终 14 ms，网络指标完全正常；真正的等待藏在采集 70–88% 相位闸门（30 fps 会话 22–31 ms）、健康 P2P 的 68 ms 重排兜底与 2 帧播放队列里。直接全局收紧这些参数会在弱网/高抖动链路上重演 0–1 fps 与 NACK 弃包回归，而仓库此前并无任何分段计时可证明改动的收益，只能靠猜测。
- **证据**：2026-12-11 PR（`feat/low-latency-pipeline`）：`session_low_latency_test.go` 断言低延迟 14 ms RTT 下重排超时 ≤25 ms、且两种模式下 34.3/39.26 ms 抖动场景必须仍 >108.6 ms；`TestReorderTimeoutColdStartFloorSurvivesLowLatency` 锁定 140 ms 冷启动地板与 relay 分支不受预设影响；`TestPlayoutHalfIntervalPresentIsOptIn` 锁定半间隔上屏仅在预设下生效且不得清空 pending；`TestRawFramePacerDamageDrivenReleasesFreshFramesImmediately` 锁定 interval/3 下限与默认闸门不变。
- **Seen**：1×（2026-12-11）
- **正确做法**：先加计时再调参；把“省下的毫秒”写成与场景绑定的可证伪断言；默认路径保持字节级不变，用一枚预设开关同时切换 P1/P2/P3，避免半新半旧地混合时序策略。

### L-114 生成器/手写 UI 文件先按 400 行与 150 行门禁拆文件；禁止对整目录执行 `gofmt -w`

- **规则**：
  1. 新增 UI 代码或生成器逻辑前先做行数预算：单文件 ≤400 行、单函数 ≤150 行。超限时按职责拆文件（例如 `motion_schema.go`、`artifacts.go`），不得靠压缩空行/合并语句规避；移动端 `ui/design`、`UI/Design` 同样受 `internal/repoguard/mobile_design_test.go` 约束。
  2. 只对本次实际改动的 Go 文件执行 `gofmt -w`；严禁 `gofmt -w internal/... cmd/...` 这类整目录格式化。提交前用 `git diff --stat` 检查是否出现无关文件的纯格式 diff，发现后从 `HEAD^` 恢复这些文件再重新提交/amend。
  3. 设计层守卫扫描源码前先剥离行注释，避免注释里的主题名（如 `N4`）被当作代码引用误报。
- **原因**：本次主题组件化中，`internal/uispec/schema.go` 增至 466 行、`emit_mobile.go` 增至 413 行，直接被仓库 UI 行数门禁拦下；同时一次 `gofmt -w internal/ui/desktop cmd/deskpeer` 把 43 个未改动文件的字段对齐全部重排，产生巨大噪声 diff，必须 revert 后 amend 才恢复可评审状态。移动端守卫最初未剥离注释，把组件注释中的“N4”误判为跨主题引用。
- **证据**：2026-12-11 `feat/theme-componentization-all` 分支：`go test ./internal/repoguard` 报 `schema.go: 466 lines exceeds 400-line UI file limit`、`emit_mobile.go: 413 lines`；`gofmt -w` 后 `git diff --stat` 显示 43 个无关文件，恢复并 amend 为 `05f5aea`；`TestMobileDesignLayerIsolation` 在剥离 `//` 注释后通过。
- **Seen**：1×（2026-12-11）
- **正确做法**：行数门禁是设计约束而不是事后补丁信号；格式化只作用于“我改过的文件”，提交前先读 `git diff --stat` 再决定 stage。

### L-115 迁移纯图标按钮到共享 `Button` 时必须显式 `IconOnly`；`Label()` 在 legacy 只做无障碍，在共享组件会变成可见文字

- **规则**：把 `ui.ButtonBase(...).Label(...)` 的纯图标按钮（密码显隐、搜索清除、toolbar icon 等）迁移到 `theme.Button` 时，必须设 `IconOnly: true`（或传空 label）。像素对照测试要显式覆盖纯图标按钮；当差异只落在图标附近时，先分别渲染“图标本身”和“空按钮”，再对比整按钮，避免把文字渲染误判为几何偏移。
- **原因**：legacy MyGo `ButtonBase.Label()` 仅作为无障碍标签，不绘制文字；共享 `Button` 为了普通按钮的文案显示，会在 label 非空时插入 `ui.Text`。迁移时只传了 `ButtonOpts.Icon`，导致密码框的“Show password”和搜索框的“Clear search”被画进 28×28/22×22 的按钮里，图标被挤偏；表面看起来像 1px 布局差异。
- **证据**：2026-12-11 `TestFlatLeavesMatchLegacyRendering/password-*` 与 `search-laptop` 分别报 84–189 个像素差异，范围集中在 `[425,34]–[458,46]`；单独渲染图标完全一致、空按钮也仅差 label 文字区域。补 `IconOnly: true` 后全部逐像素通过。
- **Seen**：1×（2026-12-11）
- **正确做法**：共享组件的 a11y label 与可见文案必须分离；纯图标按钮一律 `IconOnly`，并在迁移清单里把“有图标但无文案”的按钮单独列为一类测试。

### L-116 iOS 新增 Swift 文件后必须先 `xcodegen generate` 再 `xcodebuild`；共享组件命名先全局查重

- **规则**：`ios/DeskPeer.xcodeproj` 由 `ios/project.yml` 生成且被 `.gitignore` 排除，`sources: DeskPeerApp` 会递归收录新文件，但本机旧工程不会自动感知。新增/删除 `ios/DeskPeerApp/**/*.swift` 后，必须先在 `ios/` 执行 `xcodegen generate`，再跑 `xcodebuild`。新增共享组件前先 `rg` 确认没有同名类型，组件名要体现共享层职责（如 `DeskPeerSlider`、`DeskPeerFieldChrome`），避免与既有主题包装重名。
- **原因**：本轮新增 `DeskPeerSlider.swift` 时沿用旧工程直接构建会漏编译；更早的新增 `DeskPeerFieldChrome` 还曾与 `DeskPeerComponents.swift` 中已有的 12T `DeskPeerFieldBox` 重名，触发 `invalid redeclaration`。仅靠 `swiftc -parse` 和 Xcode 文件浏览无法发现这两类问题。
- **证据**：2026-12-11 N4 开关/输入框/滑块迁移：`invalid redeclaration of 'DeskPeerFieldBox'`；执行 `xcodegen generate` 后 `xcodebuild ... build` 输出 `BUILD SUCCEEDED`。
- **Seen**：2×（2026-12-11）
- **正确做法**：iOS 设计层改动后固定执行 `xcodegen generate` → `xcodebuild`；共享组件命名先 `rg` 全目录；不要手改生成且未跟踪的 `project.pbxproj`。

### L-117 删除 kit 包装函数前必须全仓搜索三端引用，包含根 Activity/App 入口与 sheet/预览

- **规则**：删除任何 `N4HeroCard` 一类 kit 包装前，先用 `rg` 对**整个仓库**（不只 `screens/` 目录）搜索符号；至少覆盖根入口（Android `MainActivity`、iOS `DeskPeerApp.swift`）、弹窗/Sheet、预览与测试。编译验证必须放在删除包装之后立即执行，不能等全部页面替换完再跑。
- **原因**：本轮删除 `N4HeroCard`/`N4RaisedCard` 时，只按 `n4/screens` 盘点调用点，漏掉 `MainActivity.kt` 的锁屏卡片；Android 编译立即报 `Unresolved reference 'N4HeroCard'`。若先改完 iOS 再统一编译，问题会被掩盖到批次末尾，增加回滚面。
- **证据**：2026-12-11 页面层直调批次：`bash gradlew :app:compileDebugKotlin` 报 `MainActivity.kt:45:39 Unresolved reference 'N4HeroCard'` 与 `115:37`；补齐 `DesignCard` 直调后同一命令 `BUILD SUCCESSFUL`。
- **Seen**：1×（2026-12-11）
- **正确做法**：包装删除按「全仓 `rg` 清单 → 逐处替换 → 立即编译」闭环；入口级文件（Activity/App/Scene）固定加入检查清单。

### L-118 同一类型的 `private` 静态辅助函数只能按文件共存；扩成 internal 会与别处同名函数冲突

- **规则**：Swift 里同一个类型的多个扩展可以各自持有同名 `private static func`（文件级可见）；但把其中一个改成 internal 后会与其它文件里的同名 `private` 函数形成 `invalid redeclaration`。把配方构造拆到新文件时，不要为了复用把原文件里的 `pick` 扩大可见性，而应在拆出的文件里放一个独立命名的 `n4Pick`，或把辅助函数改成 `fileprivate` 并复制最小实现。
- **原因**：第七批把 N4 控件配方从 `ThemeStyleN4.swift` 拆到 `ThemeStyleN4Controls.swift` 时，为复用 `pick` 把原方法从 `private` 改成 internal，随后 `ThemeStyleMinimal.swift` 里的同名私有方法立刻报重声明；`private` 的“同类型不同文件可同名”特性让这个问题在拆分前完全不可见。
- **证据**：2026-12-11 `xcodebuild` 报 `ThemeStyleMinimal.swift:242:25: error: invalid redeclaration of 'pick'`；改为 `n4Pick` 后 `BUILD SUCCEEDED`，`go test ./internal/repoguard` 通过。
- **Seen**：1×（2026-12-11）
- **正确做法**：类型扩展拆文件时先给新文件里的辅助函数取专属前缀；不要跨文件扩大 `private` 工具函数的可见性来“省一个函数”。

### L-119 主题包装改直调共享组件时，先对齐 init 参数顺序；多行调用不能用行级替换

- **规则**：把 `PaperPanel(highlighted:padding:)` 一类包装替换成共享组件前，先确认共享组件自定义 `init` 的参数顺序能接受原调用点的标签顺序；否则要么调整 `init`，要么逐处重排调用参数。跨文件批量替换必须用括号平衡脚本或逐处编辑，`perl -pi` 的行级替换无法改写 `PrimaryActionButton(\n title: ...)` 这类多行调用。
- **原因**：第九批把 `PaperPanel(highlighted: true, padding: 16)` 机械替换为 `DeskPeerCard(highlighted: true, padding: 16)`，而 `DeskPeerCard.init` 当时声明为 `padding` 在 `highlighted` 之前，Swift 要求实参顺序与形参一致，直接报 `argument 'padding' must precede argument 'highlighted'`。
- **证据**：2026-12-11 `xcodebuild` 报 `SettingsView.swift:102:49: error: argument 'padding' must precede argument 'highlighted'`；把 `highlighted` 提到 `DeskPeerCard.init` 的 `padding` 之前后 `BUILD SUCCEEDED`。
- **Seen**：1×（2026-12-11）
- **正确做法**：迁移前用 `rg 'Wrapper\\('` 盘点单行/多行调用形态；共享组件 init 优先兼容原包装的常用标签顺序；按钮/字段等多行调用用括号平衡脚本或逐处编辑，并在替换后立即编译。

### L-120 批量改写包装调用时，参数名要按“目标组件”映射，不能沿用包装自己的字段名

- **规则**：把主题包装批量替换为共享组件时，先为每个包装列出「包装参数 → 目标参数」映射表，再写改写脚本；不同包装即使语义相同，目标参数名也可能不同（如 `N4PrimaryButton(text=)` → 共享 `Button(label=)`，而 `N4SectionLabel(text=)` → 共享 `SectionLabel(text=)`）。脚本跑完后必须先看一遍 `git diff` 或对目标参数名做一次 `rg` 校验，再编译。
- **原因**：本轮用一个通用改写器把 `text` 统一改成 `label`，结果 6 个 `N4SectionLabel` 站点生成 `DesignSectionLabel(label = ...)`，共享 `SectionLabel` 的形参却是 `text`，会在编译期报错；同时 `N4StatusPill(fg=/bg=)` 这类下一批目标也与 `StatusPill(foregroundColor=/backgroundColor=)` 不同，沿用旧名同样会错。
- **证据**：2026-12-11 Android N4 按钮/分组标题批次，替换后 `rg 'DesignSectionLabel' -A2` 显示 `label = stringResource(R.string.recent_codes_title)`；改为 `text =` 后 `bash gradlew :app:compileDebugKotlin` 通过。
- **Seen**：1×（2026-12-11）
- **正确做法**：改写脚本以每个包装单独的参数映射函数实现；替换后固定执行 `rg '<目标组件>\(' -A3` 抽查参数名，并立即编译；不要用一个全局字段改名函数覆盖所有包装。

### L-121 包装里“由可选参数是否为空决定行为”的语义，直调共享组件时必须显式还原

- **规则**：迁移包装到共享组件前，除了核对默认值与几何，还要逐个检查包装中由 `param != null`、`param.isNotEmpty()` 等推导出的行为开关。共享组件不会继承这层推导，必须在调用点显式传参；本批 `N4StatusPill` 的 `dot = dotColor != null` 就是典型，迁移后无 `dotColor` 的 30 个站点必须补 `dot = false`，否则会多出默认圆点。
- **原因**：`N4StatusPill` 只在调用方传入 `dotColor` 时显示圆点；共享 `StatusPill` 的 `dot` 默认是 `true`，圆点颜色会回退到主题 tone。若只映射 `fg/bg/dotColor` 三个具名参数，大多数站点的视觉会从“无圆点胶囊”变成“带圆点胶囊”，而编译器不会提示。
- **证据**：2026-12-11 Android N4 状态胶囊批次，改写后 `dotColor` 仅 3 处、`dot = false` 30 处；33 个调用点与迁移前 `N4StatusPill` 的圆点数量一一对应。
- **Seen**：1×（2026-12-11）
- **正确做法**：改写脚本按包装实现列出「派生行为」清单，并在目标调用中显式写出（如 `dot = dotColor != null` 或对无颜色站点写 `dot = false`）；替换后统计关键参数的站点数与原包装语义对齐。

### L-122 包装与共享组件的位置参数顺序不同时，批量直调必须先转成具名参数

- **规则**：把包装调用批量改成共享组件直调前，除了映射参数名，还要找出所有**位置参数**调用。包装与共享组件的形参顺序往往不同（`N4TextField(value, onValueChange, label, ...)` 对 `Field(value, onChange, theme, ...)`），直接改函数名会让第 3 个位置实参静默绑定到 `theme`，编译器只会报类型不匹配，甚至可能被同名类型掩盖。改写脚本应统一把位置参数转成具名参数后再编译。
- **原因**：本轮 `N4TextField(editor.username, { ... }, stringResource(...), enabled = !saving)` 若只替换函数名，`label` 表达式会落到共享 `Field` 的 `theme: ThemeStyle` 上；同时 `enabled` 是包装的入参、共享组件是 `disabled`，两个陷阱叠加。
- **证据**：2026-12-11 Android N4 输入框批次，改写脚本把该调用转为 `DesignField(value = ..., onChange = ..., label = ..., disabled = saving)`；`bash gradlew :app:compileDebugKotlin` 一次通过。
- **Seen**：1×（2026-12-11）
- **正确做法**：改写器按「包装签名 → 目标签名」逐参数映射，位置参数一律补标签；替换后 `rg '<目标组件>\(' -A2` 抽查，并立即编译。

### L-123 无窗口的 headless UI 测试里，弹层最大高度回退值必须小于测试窗口，否则滚动视口被窗口裁剪、最后几行永远滚不到

- **规则**：依赖真实窗口尺寸计算弹层高度的函数（如 `displayPopoverMaxHeight`）在没有窗口的 headless 测试中必须回退到“按最小真实窗口计算”的保守值（当前按 600 高减去同款 104 预留），不要回退到与测试器高度相同的数值。可滚动弹层内的目标控件测试仍按 L-096 先滚动再点击。
- **原因**：`ui.NewTester(a.sessionView, 960, 600)` 没有真实窗口，`displayPopoverMaxHeight` 走 600 回退；弹层被窗口裁剪后，Scroll 视口按裁剪后的剩余高度计算，`contentH` 只比视口多几像素，最后一行（Sharp Text）落在视口外且无法滚动到，测试报 “outside the window”。真实窗口路径的 600−104 不会触发该裁剪。
- **证据**：2026-12-11 合入上游 main 后 `TestSessionToolbarPopoversAndCompactLayout` 失败：`"Sharp Text (4:4:4)" is at (300.49023, 617.21814), outside the window`；回退值改为 `600-104` 后，测试先 `Scroll(300, 350, 0, 600)` 再点击即通过。
- **Seen**：1×（2026-12-11）
- **正确做法**：headless 弹层高度回退与真实最小窗口保持同一公式；测试按 L-096 先滚动后点击；真实窗口尺寸可用时仍以实测值为准。
### L-111 PLI 风暴里"跳过重启"的降档必须尾缘补发，且等关键帧期间重排窗口要放宽、gap 不得重复挑 PLI

- **规则**：
  1. `cmd/deskpeer-agent/video_rtcp.go` 的 `requestKeyframe` 在 `rtcpSoftwareKeyframeRestartCooldown`（20s）内跳过软件编码器重启时，**必须**调用 `scheduleSoftwareBitrateApply` 在跳过窗口到期处武装一次尾缘 reconfigure，让已 CAS 成功的 `videoBitrateScale` 真正落到编码器上；软件路径的 `flushSoftwareBitrateReconfigure` 在闸门忙时必须重新武装而不是丢弃（L-104 尾部合并）。软件编码器只能靠重启改码率，"只写 scale 不发 reconfigure" 等于降档永不生效。
  2. `cmd/deskpeer/session_video_rtp.go` 两条接收环路（`feedVideoRTPStream` / `runVideoRTPIngestStream`）在 `assembler.waitingForKeyframe()` 为真时，重排超时必须放宽到 `videoReorderTimeoutWhileStalled`（P2P：`clamp(3*rtt + max(100ms, 3*jitter), 150ms, 400ms)`；relay 上限 400ms），让拥塞路径上排队迟到的 NACK 重传/FEC 恢复包仍能拼完整帧关键帧 AU，而不是 gap 一 flush 就整帧关键帧作废。
  3. gap 驱动的 PLI 只在**进入** waitingForKeyframe 的跃变（或解码队列溢出）时触发（`shouldRequestPLIOnGap`），已经处于等待态时不再因重复 gap 补发 PLI——2s 周期看门狗 PLI 已覆盖恢复；否则每次 gap 都挑 PLI 会喂饱 Agent 的 3-in-8s 风暴检测器，形成"丢关键帧 → PLI → 重启/降档 → 更大关键帧 → 再丢"的正反馈。
- **原因**：2026-12-11 现场：Windows 控制 macOS（v0.1.10），P2P Direct srflx 对（RTT 36.9ms / jitter 10.34ms / loss 0.04%），VP8 1080p60，入站 25.04 Mbps 但 Video FPS 恒 0；同一对端走 TURN 24.88 Mbps 却 2 分钟零 PLI 丝滑。Agent 日志显示切回 P2P 后 PLI 风暴每 ~8.75s 一次（= 8s 窗口 + 8s 恢复退避），且 `video_rtcp.go` 跳过重启的分支直接 return、已算好的降档从不落地，编码器持续以 24.88 Mbps 猛灌整形上行 → 关键帧尾包被 shaper 打掉 → 控制端 reorder gap 把整帧关键帧 AU 丢弃（`pushBatch` gap 分支清空 framePackets 并置 dropUntilKeyframe）→ `decodedFPS=0` → 2s 后 `renderedFPS` 清零 → 顶栏 0 fps；诊断里"健康"的 arrive→decode 6.1ms 是 `markArrive` 在早退前打点留下的残值（单值 `Video FPS:` 分支只在 decodedFPS==0 打印）。TURN 免疫是因为 relay 路径有 94% 线速天花板 + ≤2x 整形 + 窄节点关 FEC + NACK 重传可丢弃。
- **证据**：2026-12-11 用户诊断报告（会话 `85904af6...`）+ macmini `managed-agent.log`（TURN 会话 `5195b12b...` 零 PLI 对照）。可证伪回归：`TestPLIStormSkipStillAppliesScaleAfterCooldown` 与 `TestFlushSoftwareBitrateReconfigureNeverDropsSuppressedScale` 在 base `44765e8` 上 FAIL（3s 超时：降档从未被请求/被丢弃），修复后 PASS；控制端守卫 `TestVideoReorderTimeoutWhileStalledWidensWindow`、`TestShouldRequestPLIOnGapOnlyOnTransitionIntoWaiting`、`TestRTPFrameAssemblerGapLatchFeedsPLISuppression`（`cmd/deskpeer/session_video_pli_gap_test.go`）。
- **Seen**：1×（2026-12-11）
- **正确做法**：任何"限流跳过"的分支都要问一句"被抑制的状态什么时候、靠什么机制补发"（L-104）；改重排/PLI 行为必须同时覆盖"已处于 waitingForKeyframe"的稳态，而不是只看健康路径；P2P 大码率下关键帧 AU 的存活是 0 fps 的分水岭，诊断报告里 decodedFPS==0 的单值 FPS 行就是"一帧都没进解码器"的铁证。

### L-112 远控每帧热路径必须零分配、热路径锁只配原子镜像；阻塞发送要按事件可丢性分流

- **规则**：
  1. 视频接收/呈帧热路径上的每帧采样存储必须用固定环形缓冲（零分配稳态），禁止 append+reslice（会每 N 帧重分配一次且持锁）；`isVideoStageOccluded` 这类每帧调用 2-3 次的判定必须只读 atomic 镜像（`fileTransferVisible`、`sessionToastTextAtomic`、`hasRemoteWarningAtomic`、`fileMgrPtr`），不得为读一个布尔值而拿 `cs.mu` / `fileTransfer.mu`；UI 线程写的普通字段必须同步写 atomic 镜像供热路径读。
  2. `internal/session/wire_pacer.go` 的 P2P 快路径（rateBps<=0）必须在重传判定之前直接放行——每包一次无意义的互斥锁在 9000 包/秒关键帧突发时就是可测的锁竞争；重传判定用 atomic maxSeq（CAS 环）替代互斥锁；限速路径的每包睡眠定时器必须进 sync.Pool 复用而不是每包 NewTimer。
  3. `videostream.PacketPool` 要提供批量接口：`AcquireN` 单锁批量取、`(*PacketPool).ReleaseAll` 单锁批量还，每帧回收路径禁止逐包拿锁。
  4. 有序输入通道的可靠 `Send` 在 SCTP 缓冲拥塞时会阻塞整个排空循环（连带拖住 key/up 释放事件）：拥塞时只允许丢弃"纯 mouse move"（可合并），其余事件一律照发（`shouldSkipCongestedMove`，阈值 64 KiB，L-064 释放事件不可丢）。
- **原因**：2026-12-11 第 1 轮远控性能 CR 发现：514b0a4 新增的三段分段计时每帧各 append+reslice 一次数组且持锁；`isVideoStageOccluded` 每帧 2-3 次拿 `cs.mu`（与 MyGo UI 主线程同一把锁）+ `fileTransfer.mu` 结构体拷贝 + `TrimSpace`；wire pacer 在 P2P 无限速路径上仍为每包判定重传而拿 seqMu，限速路径每包 NewTimer；PacketPool 逐包 Acquire/Release 跨 goroutine 锁；`sendInputOnChannel` 在 16 KiB 以上背压时同步阻塞 Send 可能拖住整个 ordered 队列。以上在 60-120fps × 5-30 包/帧下叠加成可感知的 UI 线程停顿与发送抖动。
- **证据**：2026-12-11 round-1 CR 三份报告（controller / agent send / transport）；守卫测试 `TestTimingRingSteadyStateZeroAlloc`（AllocsPerRun==0）、`TestIsVideoStageOccludedHotPath`（清洁路径 AllocsPerRun==0 且行为不变）、`TestIsVideoStageOccludedUsesAtomicMirrors`（源码级断言热路径只读 atomic）、`TestVideoWirePacerP2PFastPathZeroAlloc`（P2P 每包零分配且逆序 seq 也不分类）、`TestVideoWirePacerCappedRetransmissionStillClassified`（atomic maxSeq 保持 RFC3550 回绕分类）、`TestPacketPoolBatchAcquireReleaseAll`、`TestShouldSkipCongestedMove`。
- **Seen**：1×（2026-12-11）
- **正确做法**：新增每帧执行的代码前先问"它分配吗、拿几次锁、在哪个线程上"；布尔/枚举状态优先 atomic 镜像，结构体快照留给非热路径；计时器进池；批量操作用批量接口；阻塞 IO 按事件可丢性分流并写守卫测试（AllocsPerRun==0 是最便宜的回归网）。

### L-113 第 2 轮热路径/生命周期：跨线程读 UI 字段是数据竞争，遮挡判定要拆成"原子实时读 + UI 线程缓存"；关闭路径必须停掉所有定时器；流水线解析用零分配读

- **规则**：
  1. 视频热路径 goroutine（videoDisplayLoop / present hooks）**禁止直接读**由 MyGo UI 线程写入的 plain bool/string 字段（popover 开关、fullscreen chrome、toast 文本等）——那是数据竞争，且一次误判会把整帧从 GPU 直通踢到 26ms 的 UI 上传路径。做法：原子部分（fileDragOver/fileTransferVisible/toast/warning/fileMgr 指针等）实时读；plain-bool 部分由 UI 线程在每次重绘时算好写入 `occludedUIPart` 缓存，热路径读缓存（最多一帧陈旧，弹层变化本身触发重绘，会自纠正）。`ui.PopoverBase` 需要 `*bool` 的绑定字段保持 plain，不要为了热路径把它们改成 atomic 再反哺代理。
  2. 会话/代理关闭路径（`liveSession.close`、`stopManagedAgentAndWait`）必须 stop 掉所有可能延迟触发的定时器（PR #114 的 `scaleApplyTimer`、`softwareBitrateRestartGate.timer`、managed reconcile retry），否则定时器会在 teardown 后调用已释放的会话（post-close hazard + 高达 20s 的闭包滞留）。
  3. 每帧的流水线解析（Y4M 头扫描）用 `bufio.ReadSlice`（返回内部缓冲视图，零分配）而不是 `ReadString`+TrimSpace；FEC 接收环的主包存储用固定内联数组（`[1500]byte`，覆盖 RTPMTU 1160），recordPrimary 每包零分配。
  4. 首帧/重连延迟：NAT 探测（只喂 LocalNATType hint）必须与信令连接并发、在 NewWithOptions 前 join，不要串行卡住拨号；`WaitOrCached` 的后台探测 goroutine 写缓冲 channel 不泄漏。
  5. `hasPendingVideoFrame` 这类每帧多次调用的 pending 判定用 atomic 镜像（`pendingVideoFrameFlag`，在 videoPresent.mu 临界区内同步写），不要每帧拿 videoPresent.mu；`displayScaleFactor` 的缓存改为 atomic（bits + unixnano），慢路径才查屏幕。
- **原因**：2026-12-11 第 2 轮 CR：`isVideoStageOccluded` 被 videoDisplayLoop goroutine 每帧调用 2-3 次，直接读 6 个 UI 线程写的 plain bool（-race 可证）；FEC recordPrimary 每包 alloc+copy+持锁；Y4M 每帧 ReadString 分配；PR #114 的两个定时器在 close 后仍可能触发；NAT 探测串行 1.2s 拖住每次重连的首帧。
- **证据**：round-2 三份 CR 报告（lifecycle/leaks、decode/present、mobile 跨端）；守卫测试 `TestFECReceiverRecordPrimaryZeroAlloc`（AllocsPerRun==0）、`TestIsVideoStageOccludedUsesAtomicMirrors`（源码级断言 stageOccludedHot 不读 plain bool、原子路径只读镜像）、`TestIsVideoStageOccludedHotPath`、`TestLiveSessionCloseStopsPendingBitrateTimers`、occlusion 行为测试（-race）。附注：`TestHeadlessSessionTerminalSkipsVideoCodecFailureAndRendersBothUIs` 在大集合 -race 下的 isActiveTab 竞争在 origin/main 同样复现，属既有问题，不在本轮引入。
- **Seen**：1×（2026-12-11）
- **正确做法**：跨线程共享的"判定输入"一律 atomic 或 UI 线程缓存；关闭路径枚举所有 AfterFunc/NewTimer 并 stop；解析热路径用 ReadSlice/内联数组；守卫用 AllocsPerRun==0 与源码级断言。

### L-124 信令 WS 瞬断不得立刻掐掉健康的 P2P 会话；服务端断开要给宽限期，对端收到 "signaling disconnected" 且 WebRTC 仍连通时延迟到真实 ICE 失败

- **规则**：(1) 服务端 `hub.remove`（某设备 WebSocket 断开）不得立即删会话并给对端发 `session.end`，必须进入 orphan 宽限期（`defaultOrphanGrace` = 60s）；宽限内设备重连（`hub.add`）则 revive 会话、取消延迟结束；宽限到期才删除会话并通知对端，且 reason 必须用 `protocol.SessionEndReasonSignalingDropped` 与显式结束区分。(2) `hub.add` 在旧连接仍注册时替换（同设备换连）保持原有"立即清会话"的驱逐语义。(3) Agent 与桌面控制端收到该 reason 的 `session.end` 时，若 WebRTC peer 仍处于 Connected，必须 defer（不拆会话），交给 ICE 的 Failed/Closed 处理真正断开。(4) P2P 媒体不经过信令服务器，信令断开 ≠ 会话结束。
- **原因**：2026-12-12 用户反馈 Windows 控制 macOS（v0.1.11）几分钟后自动断开；诊断报告（会话 `134bbc0d…`，P2P Direct srflx↔srflx，RTT 12.6ms / loss 0% / 60fps）显示断开瞬间媒体链路完全健康。根因链路：控制端信令 WS 瞬断 → 旧 `hub.remove` 立即删会话并给 agent 发 `session.end "peer disconnected"` → agent `endSession` 立即 `peer.Close()` → DTLS CloseNotify → 控制端 pion 自动 `pc.Close()`（webrtc v4.2.29 `internalOnCloseHandler`）→ `PeerConnectionStateClosed` → 红色"远端连接意外断开"。v0.1.11 未改动 ICE/信令代码，属既有缺陷。
- **证据**：旧 `internal/server/hub.go` `remove()` 立即 `delete(h.sessions)` + 异步发 `session.end`；守卫测试 `internal/server/hub_grace_test.go`（宽限期内会话保留且不通知、到期删除并以正确 reason 通知、重连 revive、换连仍驱逐、显式 end 取消定时器、同对重注册幂等）、`cmd/deskpeer-agent/session_grace_test.go`、`cmd/deskpeer/session_signaling_grace_test.go`。
- **Seen**：1×（2026-12-12）
- **正确做法**：信令连接只负责路由控制消息，会话生杀以 WebRTC/ICE 状态为准；服务端对 WS 断开做宽限 + 可区分 reason，客户端对"信令断开"的结束语义 defer 到真实 ICE 失败。正向 defer 路径（peer Connected）需 Windows↔macOS 真机验证。

### L-125 镜像同步上传严禁单流 rsync：GitHub runner 到国内镜像机是高 RTT+高重排路径，单 SSH 流会塌到 KB/s；必须按文件并行多流 + 本机（国内）执行优先

- **规则**：(1) `deploy/mirror/sync-deskpeer-mirror.sh` 上传阶段必须按文件并行（`xargs -P`，默认 8 流）且 `--whole-file --partial --inplace`（可续传），禁止整目录单流 rsync；(2) release.yml / sync-mirror.yml 的 sync-mirror job `timeout-minutes` 至少 60；(3) preferred 执行节点是国内主机（本机跑一次 560MB 约 90 秒完成），runner 仅作兜底；(4) 同步脚本要幂等可重入——`--partial --inplace` 让被取消的 job 续传，重跑不产生垃圾。
- **原因**：2026-12-12 v0.1.12 镜像同步在 GitHub runner 上连续三次卡住（run 48817043684 卡 17h；run 48924340542 与 48930999918 均 30min timeout 取消于 "uploading deskpeer assets"）。镜像机自身健康（磁盘 40G 用 47%、写入 1.4GB/s、负载 0.03），从国内 Mac 测速上传 59Mbps、rsync 100MB 仅 14s；而 runner 出口（GCP 172.214.32.160）到深圳镜像机 minRTT≈253ms 且 `rcv_ooopack:7905` 大量重排，单条 rsync/SSH TCP 流被拖到 ~20-30KB/s，560MB 永远跑不完 30min。同一脚本在国内主机上 90 秒完成（实测 v0.1.12 镜像从 0.1.11 翻到 0.1.12）。
- **证据**：镜像机 `ss -tni` 抓包（runner 连接 rtt 260ms、bytes_received 仅 38MB/24min、app_limited）、`du` 观察 v0.1.12 目录 30 分钟只长 172MB、本机 rsync 实测 100MB/14s；本机执行 `bash deploy/mirror/sync-deskpeer-mirror.sh` 后 `update-*.json` 全部翻到 0.1.12 且资产 HTTP 200。
- **两跳中转（推荐给 7×24 可达的固定节点，如 zouter HK 15G 盘）**：脚本支持 `DESKPEER_MIRROR_STAGE_HOST`（staging 的 ssh alias，如 Zouter-HK-BGP-Global）+ `DESKPEER_MIRROR_STAGE_DIR`（默认 /root/deskpeer-stage）。设置后先把资产并行推到 staging（runner/本机→HK 低时延，实测 Mac→zouter 100MB/50s），再由 staging 以 `--publish-only` 模式推到镜像（HK→深圳实测 100MB/24s），完成后自动清理 staging。staging 需要：装 rsync、脚本复制到 /root/sync-deskpeer-mirror.sh、ssh config 里有镜像别名（如 Alibaba-ShenZhen = 47.112.134.33:31987 root）且密钥已加入镜像机 authorized_keys；注意 staging 的 /tmp 若是小 tmpfs 会写满报错，一律用 /root 或 /srv 下的目录。实测 2026-12-12 v0.1.13 全量 560MB 走 Mac→zouter HK→深圳镜像约 12 分钟完成，镜像资产 HTTP 200。
- **Seen**：1×（2026-12-12）
- **正确做法**：大文件跨高时延路径同步一律并行多流 + 超时留足；国内可达的目标优先在国内节点执行；不想依赖个人本机时用"中转节点两跳"（上传方→中转 低时延，中转→深圳 低时延）；任何"上传卡住"先 `ss -tni` 看 RTT/重排/重传确认是网络而非目标盘（注意 tmpfs /tmp 写满也会报错），再决定并行度或换节点。

### L-126 Windows D3D11 VideoProcessor 调用顺序敏感：必须先设置输出/流矩形（vtable 13/14/30/31），再设置色彩空间（15/28），最后 Blt（53）；色彩空间调用前置会让部分显卡驱动在 blit 时访问违规闪退

- **规则**：`videoProcessorBlitLocked` 内 ID3D11VideoContext 的调用顺序固定为：SetOutputTargetRect(13) → SetOutputBackgroundColor(14) → SetStreamSourceRect(30) → SetStreamDestRect(31) → SetStreamColorSpace(28, Enable=1) → SetOutputColorSpace(15, Enable=1) → VideoProcessorBlt(53)。色彩空间两调用严禁放在矩形调用之前；vtable 槽位必须先判零再调用（防御坏指针），返回值 HRESULT 必须检查，失败返回 error 走上层 CPU 回退，不得忽略。
- **原因**：2026-12-12 现场：v0.1.12 在 `videoProcessorBlitLocked` 里把 `vtbl[28]/vtbl[15]` 放在矩形调用之前，Windows 控制 macOS 选 AV1（硬解零拷贝 GPU 纹理走该 blit 路径）且原生 presenter 可见时闪退；打开诊断/弹层时 presenter 隐藏走 CPU 路径不闪退，切到 VP9（软解走 CPU 路径）不闪退——与"仅 GPU blit 路径崩溃"完全吻合。v0.1.11 无这两处调用时同路径不崩（只是画面发灰）。疑似部分驱动在 stream 尚无 source rect 时响应 SetStreamColorSpace(Enable=1) 导致 AV。
- **证据**：`git diff v0.1.11 v0.1.13 -- internal/display/presenter_d3d11_windows.go` 显示该文件唯一增量就是这两处调用；现场现象"AV1 闪退 / 诊断打开不闪退 / VP9 不闪退"与零拷贝 GPU 路径的开关条件一一对应。最终定论需 Windows 真机 crash log（`%APPDATA%\DeskPeer\deskpeer-crash.log` 的 Go panic 堆栈，或事件查看器的 AV 故障模块）。
- **Seen**：1×（2026-12-12）
- **正确做法**：COM vtable 调用按文档依赖顺序来，新增调用要查"被调方要求先决条件"；闪退先拿 crash log 区分 Go panic（crashlog 有堆栈）与系统级 AV（看事件查看器）；临时规避可用 `DESKPEER_DISPLAY_NATIVE=0` 强制 CPU 呈现路径。

### L-127 "画面还在但输入全死了"要有看门狗 + 防 panic：RTP 视频与 SCTP 输入通道相互独立，通道楔死/崩溃只表现为"能看不能控"

- **规则**：(1) 控制端必须有 input 通道看门狗：媒体已连通时，若输入 DataChannel 不是 open 超过 10s、或 `BufferedAmount()` 超过 8MiB 持续 10s（SCTP 发送缓冲楔死，可靠通道的 `Send` 会永久阻塞排空循环），记录日志并自动重建一次会话（新 WebRTC 会话=全新通道），状态提示"输入通道异常，正在重连"。(2) 被控端 input 队列 worker 的事件处理必须包 recover：inject panic（如 macOS 辅助功能权限中途被撤）不得杀死 worker，否则该会话所有输入永久静默而视频继续。(3) 只有裸鼠标移动可在拥塞时丢弃（L-064 释放事件不可丢）。
- **原因**：2026-12-12 现场：Windows 控制 macOS 中途突然无法操作、"像没有权限"，重连远程控制也不行；画面仍在流畅。根因方向：`inputSendLoop` 里 `DataChannel.Send` 在 SCTP 缓冲满后永久阻塞（只有裸 move 在 64KiB 阈值被丢弃），整个有序输入排空循环卡死；或 agent 侧 input 队列 worker 因 inject panic 退出。视频走 RTP 与输入通道相互独立，所以画面不受影响。
- **证据**：`cmd/deskpeer/session_pointer.go` 的 `sendInputOnChannel`/`inputSendLoop` 阻塞路径；`cmd/deskpeer-agent/input_queue.go` 的 `run` 循环无 recover。修复后守卫：`TestInputChannelWatchdogExitsOnDone` / `TestInputChannelWatchdogNoMediaNoRetry`。
- **Seen**：1×（2026-12-12）
- **正确做法**："媒体活着"不等于"控制活着"——对每条 DataChannel 都要有独立看门狗（状态+BufferedAmount），且任何长驻 worker 的回调都要 recover+log；用户侧表现为"能看不能控"时优先查输入通道而不是权限。


### L-128 会话舞台的 IME 候选框位置由 `TextCaret(rect)` 决定：必须把远程指针映射到舞台坐标，写死 (0,0) 会让拼音候选框钉在左上角

- **规则**：MyGo 的 `Element.TextCaret(Rect)` 是"该 element 接管系统输入法"的开关：`rect`（相对 element 盒子）既是输入法 composition/candidate 窗口的位置，也是 `InputText`/`Compose` 事件的来源。远程桌面这类自绘舞台必须每帧传入**当前远程光标在舞台内的映射坐标**（按 fit/fill/actual 三种模式分别映射并 clamp），禁止写死 `ui.Rect{X:0, Y:0, ...}`；同时按键焦点、`InputMethod` 开关与 `TextCaret` 必须成组使用，缺一都会导致候选框位置与键盘行为不一致。
- **原因**：2026-12-12 用户现场：Windows 控制 macOS 用中文输入法，拼音候选框固定显示在会话窗口左上角而不是输入框/光标处。根因：`cmd/deskpeer/session_video_scale.go` 的 `renderVideoStageImage` 里 `TextCaret(ui.Rect{X:0, Y:0, W:1, H:16})` 写死原点；MyGo `surface.placeIME()` 直接按该 caret 调 `ImmSetCompositionWindow`/`ImmSetCandidateWindow`。
- **证据**：MyGo v0.10.0 `internal/windows/surface.go:675-686`（caret→IME 窗口位置）、`ui/handler.go:180-186`（TextCaret 语义）；DeskPeer 旧代码写死 (0,0)。修复后守卫测试 `TestComputeIMECaretRectFitFollowsRemotePointer` / `TestComputeIMECaretRectFillAndActual` / `TestComputeIMECaretRectClampsAndFallsBack`。
- **Seen**：1×（2026-12-12）
- **正确做法**：自绘舞台接入输入法时，caret 坐标当成"远程光标投影"处理（fit 居中、fill 拉伸、actual 偏移+pan 三套公式与指针映射共用一份逻辑）；写 UI 前先 grep 框架里 IME 窗口位置的真实来源，不要假设默认值合理。

### L-129 单通道看门狗不够：Control 通道需 ping/pong 心跳 + 多发退避重连；`ReadyState=open` 不代表 SCTP 还活着

- **规则**：(1) 控制端看门狗同时监控 Input 与 Control 两条 DataChannel：任一通道未 open 或 `BufferedAmount()` 超阈值持续 10s 都要触发重连；Control 通道另加应用层心跳（controller 每 5s 发 `session.ping`，agent 回 `session.pong`），连续 25s 无 pong 且媒体仍连通即判定 SCTP 半死并重连。(2) 重连不得只允许一次：按 60s 退避最多重试 3 次，因为新会话可能落在几分钟后再次失效的路径上。(3) ping 发送必须放后台 goroutine，楔死的 `Send` 不能冻住看门狗本身。(4) 被控端 `handleControl` 必须 recover+log，任何一条控制消息 panic 都不能杀死 Control 通道的读循环。
- **原因**：2026-12-12 现场（v0.1.15，会话 `0503a50f…`，P2P srflx，RTT 34.5ms/jitter 39.63ms/loss 0.2%，视频 60fps 正常）：Windows 控制 macOS 用一会儿后键盘鼠标全失效，且切换编码/分辨率等所有设置"没有任何效果"——视频走 RTP 继续，说明 Input 与 Control 两条 SCTP 通道同时失效。旧看门狗只盯 Input 通道且只重试一次，Control 完全没监控；`ReadyState()==open` 的 SCTP 半死（SACK 丢失/对端读循环卡住）不会报 Send 错误，只有应用层心跳能发现。
- **证据**：旧 `cmd/deskpeer/session_input_watchdog.go`（仅 Input、`retried` 一次性）；`cmd/deskpeer/session_controller.go` 的 `sendVideoSettings()` 走 `session.SendControl` 且错误被 `_ =` 吞掉；agent `handleControl` 无 recover。修复后：`session_input_watchdog.go` 三检测器（Input 未开/Input 拥塞/Control 无 pong）+ 3 次退避重连；`internal/protocol` 新增 `ControlPing`/`ControlPong`；agent 回 pong 并 recover。守卫测试：`TestInputChannelWatchdogExitsOnDone`、`TestInputChannelWatchdogNoMediaNoRetry`。
- **Seen**：1×（2026-12-12）
- **正确做法**：跨传输的健康判定必须"应用层心跳 + 多发重试"；任何"设置无反应"先查控制通道是否还活着，而不是怀疑 UI/编码器；重连类自愈逻辑要写成可重复触发而非一次性开关。

### L-130 软件编码器（VP9/VP8/AV1）在 PLI 风暴冷却期内必须有关键帧救援重启：只排降档不产关键帧会让控制器 0fps 长达 20 秒

- **规则**：`requestKeyframe` 的 `skipSoftwareRestart` 分支除了把降档排到冷却尾缘（L-104/L-111）之外，必须再武装一次短延迟（默认 3s）的"关键帧救援"重启（`armKeyframeRescue`）：软件编码器唯一能产出关键帧的途径是重启编码管线，控制器在等待关键帧时每一秒都是 0fps，不能等 20s 冷却到期。救援重启同时只允许一个（有 pending 时不重复武装），会话 close 时必须 stop（`stopKeyframeRescueTimer`），避免对已拆会话重启。原生编码器路径仍走 `tryForceIDRRateLimited`（2s 冷却），不受影响。
- **原因**：2026-12-12 现场：Windows 控制 macOS 间歇性 0fps（用户多次报告"还是会出现 0fps"）。代码推导：软件编码器收到 PLI 只有 `burstCount>=3 && recovery backoff 过了` 才进入风暴处理；若距上次软件关键帧重启 < `rtcpSoftwareKeyframeRestartCooldown`(20s)，走 `skipSoftwareRestart` 只 CAS 降档并 `return`，**不产生关键帧**；控制器 `waitingForKeyframe` 期间 PLI 每 1050ms 重试，但关键帧最坏要等 20s 冷却结束或 20s 自然 GOP，期间解码器零输出（顶栏 0fps）。
- **证据**：`cmd/deskpeer-agent/video_rtcp.go` 的 `requestKeyframe`（`skipSoftwareRestart` 分支原仅 `scheduleSoftwareBitrateApply`）；`rtcpSoftwareKeyframeRestartCooldown = 20s`、`rtcpPLIStormThreshold = 3/8s`、GOP 20s（`video_policy.go:647`）。守卫测试：`cmd/deskpeer-agent/video_rtcp_rescue_test.go` 的 `TestPLIStormSkipArmsKeyframeRescue`（旧代码在此测试下超时：cooldown 内风暴后 2s 内没有任何重启信号）。
- **Seen**：1×（2026-12-12）
- **正确做法**：任何"等待关键帧"的状态都必须有有界的关键帧产出路径——不能只做码率控制；"重启代价高"不等于"可以 0fps 等 20 秒"；救援定时器要单飞、可停、随会话关闭清理。

### L-131 单条 DataChannel 消息必须远小于 SCTP 接收窗口（全 association 共享）：剪贴板 8MiB 单消息在 pion 默认 1MiB rwnd 下会永久楔死 Input+Control，视频 RTP 照常

- **规则**：(1) `internal/session/peer.go` 必须显式 `settingEngine.SetSCTPMaxReceiveBufferSize(...)`，且窗口至少大于"允许的最大单条消息"（当前 16MiB ≥ 剪贴板 8MiB）；(2) 任何 `dc.Send(...)` 的单条载荷上限必须 ≪ 接收窗口：剪贴板后续必须改分片（≤48–64KiB，参照 FS 通道 `MaxFSFrameBytes` 与文件 60KiB 分片），禁止整张图/整段富文本一条消息发出；(3) 发送侧要有 `BufferedAmount` 背压，不能只靠 OS 剪贴板大小限制。
- **原因**：2026-12-12 现场：Windows 控制 macOS 用一会儿后键鼠全失效、切换编码/分辨率全部无反应，画面流畅；重连后数秒复发。代码推导：pion SCTP 默认 `initialRecvBufSize = 1MiB` 且 `getMyReceiverWindowCredit()` 对**整条 association 的所有流**求和；剪贴板 `MaxBytes = 8<<20` 以**一条消息**发送；接收端 rwnd→0 后新 DATA 被直接丢弃，未完成消息永不释放 → Input/Control 两条流的后续数据全部堆在发送端 pendingQueue，`ReadyState` 仍是 open、`Send` 不报错、Input/Control 的 `BufferedAmount` 只有几 KB（8MiB 拥塞阈值永不触发），T3-rtx "will not fail by design" 永不关闭。重连后剪贴板 hash 清零会立刻重发同一张大图 → "重连也一样"。
- **证据**：`internal/clipboard/clipboard.go`（MaxBytes 8MiB）；`cmd/deskpeer/session_clipboard.go` 与 `cmd/deskpeer-agent/clipboard_policy.go` 的单条 `Send`；`internal/session/frame.go`（整帧到齐才可解码）；`internal/session/peer.go` 原先只设 MaxMessageSize/RTOMax；pion `sctp@v1.12.1/association.go`（initialRecvBufSize、rwnd 求和、信用为 0 丢弃 DATA、T3-rtx 不失败）与 `stream.go`（只有 complete 才 Signal）。修复：peer.go 设 16MiB 接收窗口；剪贴板分片列为后续 P0。
- **Seen**：1×（2026-12-12）
- **正确做法**：把 SCTP 当"有界消息总线"设计：单消息上限与接收窗口一起定义、一起评审；任何大对象走分片/文件通道；"Send 不报错"不能作为"投递成功"的证据，跨流健康必须靠应用层心跳。

### L-132 输入闸门（暂停/本机抢占/权限）关闭时必须放行 up 并释放 held 状态；相对鼠标注入后要刷新本机抢占基线

- **规则**：(1) `handleInputChannelMessage` 与 `dispatchQueuedInput` 对 `Action=="up"` 永远放行（释放事件不可被闸门拦截，L-064 的延伸）；(2) 闸门 true→false 迁移时执行一次 `releaseHeldInputState()`（`injector.Reset()` + `releaseGamepads()`），清掉 macOS/Windows 注入器与 target app 双方残留的修饰键/按键/拖拽状态；闸门状态用 `inputGateOpen atomic.Bool` 去重，避免每个事件都 Reset；(3) `injectRelativeMouse` 成功后必须像普通事件一样刷新 `lastCursorX/Y`（`localPriority` 开启时），否则注入造成的真实光标位移会被下一轮 `localPreemptActive()` 判成"本机操作"，把包括键盘在内的所有输入封锁 1.5s，形成正反馈。
- **原因**：2026-12-12 现场"输入用一会儿就卡住、只能看画面"：远端按住 Ctrl/Cmd 时宿主鼠标动一下或权限/暂停切换，up 事件在闸门处被静默丢弃；injector 是 agent 全局对象，`Reset()` 只在会话 worker 退出时调用 → 修饰键跨会话残留，之后每个按键都变成 Ctrl+X/Cmd+X，重连也不恢复；相对鼠标模式下每次注入移动也会触发本机抢占，持续移动近乎永久封锁输入。
- **证据**：`cmd/deskpeer-agent/input_gamepad.go` 原 `dispatchQueuedInput` 闸门早退（无 up 例外）、`handleInputChannelMessage` 权限早退；`input_queue.go` held 状态只在 `releaseAll()`（worker 退出）释放；`internal/input/input_darwin.go` 的持久 `heldKeys`/`modFlags`；`main.go` 的 `localPreemptActive()` 12px/1500ms。修复后守卫：`TestKeyUpAlwaysDispatchedWhenInputGateCloses`（新增）。
- **Seen**：1×（2026-12-12）
- **正确做法**：输入闸门是"安全性"开关，但释放事件是"恢复一致性"的事件，必须无条件通过；任何会抑制输入的瞬态状态都要在进入/退出时对齐注入器与队列的 held 状态；"注入自己的动作"要能被本地优先级检测识别并忽略。

### L-133 剪贴板必须分片发送（单条 DataChannel 消息 ≤48KiB）；16MiB 接收窗口只是兜底，不是设计上限

- **规则**：任何 >48KiB 的剪贴板载荷必须走 `session.EncodeChunkedFrames`（`[0x80|kind][msgID][total][index][len][chunk]`），接收端用 `session.ChunkAssembler` 按 msgID 组装并受 `clipboard.MaxBytes` 与 15s TTL 约束；发送侧用 `session.SendBoundedFrame` 做 `BufferedAmount` 背压（≤2MiB，5s 超时）。禁用"整张图一条消息"的旧路径。SCTP 接收窗口（`peer.go` 16MiB）只是对端旧版本/异常载荷的兜底。
- **原因**：0.1.16 已把窗口提到 16MiB 防止 8MiB 单消息楔死（L-131），但设计上仍依赖窗口大小与最大消息一致，一旦有人把剪贴板上限调大或窗口被改小就复发；且单个 8MiB 消息仍会长时间占满共享接收窗口，拖慢 Input/Control。
- **证据**：`internal/session/chunked.go`（新协议）、`session_clipboard.go` / `agent/clipboard_policy.go` 的收发路径；守卫测试 `internal/session/chunked_test.go`（round-trip、legacy 直通、超限拒绝、TTL 丢弃）。
- **Seen**：1×（2026-12-12）
- **正确做法**：把"单条消息上限"写进协议并加守卫；大对象一律分片 + 背压 + 组装上限/TTL；窗口大小只作为防线，不作为接口契约。

### L-134 短抖动不得重置关键帧门闩：IVF 队列溢出只丢 P 帧、原生解码队列按 8 帧起；settle 窗口内的 PLI 要延迟兑现

- **规则**：(1) `enqueueIVFFrame` 溢出只发生在 P 帧（关键帧会驱逐旧队列），调用方不得 `requestKeyframeReset`/PLI，直接丢该帧保住参考链；(2) `nativeDecodeQueueCap` ≥8（60fps ≈133ms）吸收 GPU/分辨率切换抖动，禁止 4 帧（≈66ms）；(3) agent 在 `encoderSettled()` 之前的 PLI 只置 `pendingKeyframe`，settle 结束后由下一次 PLI 立即兑现，不得静默丢弃。
- **原因**：0fps CR：单次 66ms 抖动即可触发 `errRecoverableFrameDrop → waitingForKeyframe`，软件编码器路径要 3s 救援 + 20s 冷却，4K/AV1 抖动被放大成秒级冻结；首屏关键帧丢失时 settle 窗口丢弃 PLI 又叠加 6–11s 空白。
- **证据**：`session_video_rtp.go` writeFrame 溢出分支（旧：`queueOverflowed=true; requestKeyframeReset(); requestPLI(); return errIVFQueueOverflow`）、`video_native_decoder.go` 队列上限、`video_rtcp.go` 的 settle 早退。守卫：`video_native_decoder_test.go`（按常量）、agent PLI 测试。
- **Seen**：1×（2026-12-12）
- **正确做法**：区分"丢一帧"与"参考链断裂"——只有关键帧缺失才回到等待关键帧；容量常量按帧率/抖动预算设定；任何"暂不处理"的请求要落 pending 并在窗口结束兑现。

### L-135 macOS Secure Input 必须在注入前检测并上报；本地 watch-only 必须可见且可解除

- **规则**：(1) darwin `Inject` 对 key/text 先查 `IsSecureEventInputEnabled()`，命中返回 `input.ErrSecureInput`，agent `classifyInputError` 映射为可读 ControlError（密码框/终端安全输入/1Password 场景），不得让 `CGEventPost` 静默丢弃；(2) `localViewOnly` 必须计入 `SessionState.ViewOnly`，并提供解除入口（View only 胶囊可点击 `ClearLocalViewOnly`），禁止"只置 true 永不置 false"的不可见闸门。
- **原因**：0.1.16 现场仍无法区分"通道没送到"与"注入被系统拒绝"；macOS 密码框/Terminal secure entry 会静默丢弃合成键事件。另 `localViewOnly` 仅设置点无清除点，UI 的 ViewOnly 只按权限推导，误触后键鼠永久无效且重连继承。
- **证据**：`internal/input/input_darwin.go`（`deskpeer_secure_input_enabled` + Key/Text 前置检查）、`internal/input/input.go` 的 `ErrSecureInput`、`cmd/deskpeer-agent/main.go` 的 `classifyInputError`；`ui_bridge_session.go` 的 `st.ViewOnly` 与 `ClearLocalViewOnly` 动作、`ui_n4/session/window.go` 胶囊点击。
- **Seen**：1×（2026-12-12）
- **正确做法**：无返回值的系统 API（CGEventPost）必须配前置状态探针；所有"静默闸门"都要有可见状态 + 解除路径；错误分类要能落到用户可读的原因上。

### L-136 Windows D3D11 VideoProcessor 色彩空间接口无 `Enable` 参数且返回 `void`，且 D3D11VA MFT 须识别 `0x200`、处理异步 `STREAM_CHANGE` 并以真 1 帧解码校验 `ProbeNativeDecoder`

- **规则**：
  1. **严禁手抄未核对的 COM vtable 签名与位域枚举**：`ID3D11VideoContext::VideoProcessorSetStreamColorSpace`（`vtbl[28]`）仅接受 4 参 `(this, vproc, streamIndex, &colorSpace)`，`VideoProcessorSetOutputColorSpace`（`vtbl[15]`）仅接受 3 参 `(this, vproc, &colorSpace)`，二者均无 `BOOL Enable` 参数且返回 `void`（不得把 `SyscallN` 的垃圾 `RAX` 当作 `HRESULT` 判错）；`D3D11_VIDEO_PROCESSOR_COLOR_SPACE.Nominal_Range` 按 Windows SDK `D3D11_VIDEO_PROCESSOR_NOMINAL_RANGE` 枚举为 `0=UNDEFINED, 1=16_235, 2=0_255`（`bt709LimitedYCbCrInput = 0x14`、`bt709FullRGBOutput = 0x20`）。此为 L-126 中传递字面量 `1` 作为 `pColorSpace` 指针引发访问违规（AV）与随机 blit 失败/0 FPS 的真正根因。
  2. **Windows D3D11VA 编解码 MFT 必须同时识别 `MFT_OUTPUT_STREAM_PROVIDES_SAMPLES (0x100)` 与 `MFT_OUTPUT_STREAM_CAN_PROVIDE_SAMPLES (0x200)`，异步输出须在 `MF_E_TRANSFORM_STREAM_CHANGE` 后继续排空，且禁止静默吞掉非 DXGI 输出**：`internal/media/mf_policy.go` 统一经 `mftOutputStreamSelfAllocates(flags)` 判定自管输出样本；异步解码循环经 `drainAsyncMFTOutputStep` 处理格式变更并防止首帧 IDR 滞留；`extractTextureSurface` 缺少 `IMFDXGIBuffer` 时必须显式返回错误而非静默 `(nil, nil)` 丢帧。
  3. **`ProbeNativeDecoder` 必须解码真实单帧零重排 IDR（并在缓冲/冷启动时调用 `MFT_MESSAGE_COMMAND_DRAIN`）校验可用 GPU 纹理输出，且 Software 解码模式下原生专用编码（HEVC/H.264）仍须探测硬解**：`internal/media/fallback.go` 在 `ProbeNativeDecoder` 中用内嵌零重排（`has_b_frames=0`）单帧码流执行 `smokeTestNativeDecoder`（断言 `w > 0 && h > 0 && TextureHandle() != 0`，对异步冷启动或 DPB 缓冲的 D3D11VA MFT 追加 `Drain(ctx)` 防止假阴性），彻底杜绝不支持的 HEVC 在 UI 中显示可点击、点击后立刻回弹 AV1 并变灰的假阳性；`d3d11VADecoder.Reset()` 在 `COMMAND_FLUSH` 后补发 `NOTIFY_START_OF_STREAM` 防止异步 MFT 恢复后 `METransformNeedInput` 超时；同时 `cmd/deskpeer/session_video_rtp.go` 的 `resolveDesktopDecoderForStart` 在 `decoderMode == Software` 下仍为 `isRouteBNativeOnlyCodec(HEVC/H.264)` 探测原生硬解，且 `session_codec_policy.go` 禁止把未协商进入 SDP 轨道的编码标成可点击（DeskPeer 无会话中 SDP 重协商）。
- **原因**：2026-12-13 深度 CR（Windows 11 控 macOS，v0.1.17 反馈 0 FPS、切编码切分辨率无反应、AV1 切 HEVC 马上回弹且 HEVC 变灰）：上述 COM ABI/位域错误、MFT `0x200` 漏判与异步 `STREAM_CHANGE` 漏排、`ProbeNativeDecoder` 仅建/关不解码、以及 `startVideoDecoderLocked` 在 Software 模式下跳过 HEVC 硬解探测，共同导致 HEVC 假可用→切入即失败回弹 AV1→变灰，且有效硬解路径在 blit/输出阶段丢帧 0 FPS。
- **证据**：Microsoft `d3d11.h` 签名核对 + AST 守卫测试 `TestD3D11VideoProcessorColorSpaceABISignature`、`TestD3D11VideoProcessorColorSpaceBitfields`（`internal/display/presenter_colorspace_test.go`）、`TestMFTOutputStreamSelfAllocatesAcceptsProvidesAndCanProvide`、`TestDrainAsyncMFTOutputStepHandlesStreamChangeAndImmediateRetry`、`TestSmokeTestNativeDecoderValidatesNonEmptyDXGISurface`（`internal/media/mf_decoder_policy_test.go`，含 macOS VideoToolbox 真实单帧 HEVC/H.264/HEVC 4:4:4 冒烟解码）、`TestSoftwareDecoderModeStillAllowsNativeOnlyHEVCProbe`、`TestCodecPolicyDisablesUnnegotiatedAndRevertsFailedDefaultCodec`（`cmd/deskpeer/session_cr_fixes_test.go`）。
- **Seen**：1×（2026-12-13）
- **正确做法**：凡通过 `SyscallN` 调 COM vtable 必写 AST/签名测试核对槽位、参数个数与返回值类型；硬件解码能力探测一律带最小真实 1 帧 IDR 冒烟解码，不支持的编码在协商前即过滤置灰。

### L-137 丢弃 P 帧必然破坏帧间参考链（修正 L-134），且延迟键帧请求与看门狗计时器必须真正接线并避免虚假日志

- **规则**：
  1. **修正 L-134 的 IVF 溢出分支**：`videoIVFFrameQueueCap = 60`（60fps 下已可吸收 1s 抖动），一旦队列仍满而丢弃非关键帧（P 帧），VP8/VP9/AV1 的后续 P 帧参考链必然断裂；`cmd/deskpeer/session_video_rtp.go` 必须置 `queueOverflowed = true` 并返回 `errIVFQueueOverflow`，使 `pushBatch` 复位 `waitingForKeyframe`、更新 `setVideoWaitingKeyframe` 时间戳并触发单次限流 PLI（不拆毁解码器）。
  2. **所有 `videoWaitingKeyframe` 写入必须经 `setVideoWaitingKeyframe`**：禁止直接 `cs.videoWaitingKeyframe.Store(...)` 绕过 `videoWaitingKeyframeSince` 记时，否则 `videoDecodeStalled` 对等待关键帧的停滞判定永远失明。
  3. **Agent 的 `pendingKeyframe` 必须在 settle 结束时真实消费，且 `armKeyframeRescue` 须先验新鲜度再打告警**：原生硬编在 `rtcpEncoderSettleWindow` 结束时通过可停定时器（`armPendingKeyframeFlush` / `stopPendingKeyframeTimer`）自动触发 `tryForceIDRRateLimited`；软件编码器在首次 settled PLI 消费 `pendingKeyframe` 时武装 `armKeyframeRescue`；`armKeyframeRescue` 将 PLI 新鲜度阈值放宽至 `rtcpKeyframeRescuePLIMaxAge = 3s`（大于桌面端 2s 周期 PLI + 公网抖动），并在 `Warn` 日志之前校验新鲜度。
- **原因**：2026-12-13 CR 发现 PR #131/#133 留下三处死代码与时序错位：`writeFrame` 吞掉 `enqueueIVFFrame` 溢出使 `queueOverflowed` 死掉并把坏参考链灌给解码器；`setVideoWaitingKeyframe` 全仓 0 调用；`pendingKeyframe` 全仓只写不读；`armKeyframeRescue` 的 1500ms 截断比 2000ms 周期 PLI 更紧且先打日志后早退。
- **证据**：`cmd/deskpeer/session_cr_fixes_test.go`（`TestFeedVideoRTPStreamIVFOverflowResetsKeyframeWaitAndRequestsPLI` 驱动真实 `feedVideoRTPStream`）、`cmd/deskpeer-agent/video_rtcp_rescue_test.go`（`TestPendingKeyframeFlushesNativeForceIDROnSettleExpiry`、`TestPendingKeyframeArmsSoftwareRescueOnFirstSettledPLI`、`TestKeyframeRescueChecksStalePLIBeforeLoggingAndAllows2sPeriodicPLI`）。
- **Seen**：1×（2026-12-13）
- **正确做法**：新增状态字段或辅助函数后立即 grep 确认读写成对；任何涉及 PLI 节拍的阈值必须显式参照控制端 2s 周期 PLI 与 WAN 抖动上界。

### L-138 输入失灵防线补齐：看门狗重连必走 UI 主线程、macOS Secure Input 放行 KeyUp 并独立错误码、节流快甩鼠标防误抢占、零拷贝输入改读 `remoteFrameSize()`

- **规则**：
  1. **输入看门狗重连必须切入 `updateSessionUI` 且覆盖 Control 未打开/首包即死**：`cmd/deskpeer/session_input_watchdog.go` 严禁在后台协程直接调 `reconnectSessionTab`；同时监控 `Control` 通道非 Open（≥10s）、`SendControl` 阻塞（≥10s）及首包即静默（`pongAt==0 && lastControlRecvUnixNano==0` 持续 25s，仍兼容会发常规控制消息的旧版 0.1.15 Agent）。
  2. **macOS `ErrSecureInput` 必须放行 `Action == "up"` 清理 `heldKeys`/`modFlags`，并使用三端对齐的专用错误码 `protocol.ErrorCodeInputSecureInput`**：防止进入密码框前按住的修饰键永久卡死并跨重连残留；控制端 `isInputBlockedWarningCode` 包含 `ErrorCodeInputSecureInput`，自动恢复本机光标并提示用户。
  3. **Agent 50ms 光标追踪节流必须标脏 `cursorTrackStale`，避免把己方快速甩鼠误判为本机抢占**：`dispatchQueuedInput` 节流跳过 `CurrentCursorPosition()` 时置 `cursorTrackStale = true`，`localPreemptActive()` 首次采样时仅刷新基线不触发 1.5s 全局输入冻结。
  4. **零拷贝路线 B 下的鼠标坐标映射与 IME 候选框必须读 `cs.remoteFrameSize()`，且 `localViewOnly` 在 12T/N4 均可见可一键退出、失败启动不得泄漏 `connectViewOnly`**：`normalizedBounds` 与 `imeCaretRect` 严禁直接读可能为空的 `cs.bitmap.Size()`；`startSessionInTab` 入口即消费并清零 `a.connectViewOnly`；12T 与 N4 均对 `localViewOnly` 渲染可点击退出按钮（同时按 L-091 保留手动重连的 watch-only 继承）。
- **原因**：2026-12-13 CR 针对“有权限用着突然没法输入，重连也不行”定位到上述五条相互叠加的隐蔽链路。
- **证据**：`internal/input/input_darwin_test.go`（`TestDarwinSecureInputBlocksKeyDownAndTextButReleasesHeldKeysOnKeyUp`）、`cmd/deskpeer-agent/input_preempt_test.go`（`TestThrottledRemoteMouseFlickDoesNotTriggerFalseLocalPreemption`）、`cmd/deskpeer/session_input_watchdog_test.go`、`cmd/deskpeer/session_cr_fixes_test.go`（`TestZeroCopyRemoteFrameSizeSecureInputWarningAndLocalViewOnlyUX`）、Android `RemoteErrorTextTest`、iOS `DeskPeerCoreVerify`。
- **Seen**：1×（2026-12-13）
- **正确做法**：所有坐标映射统一读 `remoteFrameSize()`；所有输入拦截错误码走三端对齐（L-002）；所有会修改 UI/窗口状态的后台自愈一律派发到主线程。

### L-139 无实际效果或端到端断线的调优开关必须及时下线，禁止在 UI 保留“点了毫无反应”的空壳选项

- **规则**：桌面端与移动端移除无实效的「低延迟优先」（`LowLatency`：`NormalizeVideoSettings` 从未拷贝导致 Agent 永远为 `false`、`ControlSelectMonitor` 丢弃、热切换不生效）与「编码速度」（`EncoderSpeed`：硬件编码 HEVC/H.264/HW AV1 恒固定低延迟档位，软件 VP9 4:4:4 1080p60 下 Balanced/Fast/Auto 同落 `-cpu-used 8`，且 Agent 后端已具备自动选档与吞吐降级能力）UI 控件，并在 Android/iOS 会话启动时固定使用 `AUTO` 避免老版本持久化值卡死用户，仅在协议层保留 `omitempty` 字段向后兼容旧版对端；同步修复 `ControlMonitors` 同屏刷新误把已选分辨率重置回 0、`sendVideoSettings` 静默吞错（分辨率/帧率/编码统一失败回滚并提示）、以及 `internal/session/chunked.go` 时间戳 `msgID` 冲突、截断分片头与未校验分片 `index` 的问题。
- **原因**：2026-12-13 用户实机反馈“切换编码切换分辨率无反应；编码速度和低延迟优先是不是没任何作用，如果没作用就删掉，反正我点击之后就是没任何作用的”。核查代码证实 `LowLatency` 端到端断线、`EncoderSpeed` 在主流硬件/VP9 路径无感且后端已自动管理。
- **证据**：`internal/protocol/video.go`、`cmd/deskpeer/session_cr_fixes_test.go`（`TestControlMonitorsPreservesResolutionOnSameMonitorRefresh`、`TestZeroCopyRemoteFrameSizeSecureInputWarningAndLocalViewOnlyUX`）、`internal/session/chunked_test.go`（`TestEncodeChunkedFramesAssignsMonotonicUniqueMsgIDs`、`TestChunkAssemblerRejectsDuplicateAndOutOfOrderChunks`）。
- **Seen**：1×（2026-12-13）
- **正确做法**：新增面向用户的设置开关前必须验证其端到端贯通（含 `Normalize*`、热切换、`SendControl` 报错反馈）与真实可感知效果；后端已自动管理的底层旋钮不暴露给用户制造困惑。

### L-140 远控视频舞台的本地 IME 拼音预编辑串须由控制端自绘且让位零拷贝子图层；移动端更新镜像不得把裸 IP 写入源码，且须用静态 `mobile-release.json`（`draft: false`）与自动回退

- **规则**：
  1. **远控视频舞台不是原生文本控件，必须自绘 `ui.InputCompose` 拼音预编辑浮条并纳入零拷贝遮挡判定**：OS 输入法候选框跟随 `imeCaretRect` 锚定到远端输入框后，系统并不会在 `ui.Custom` 视频舞台上代绘未上屏拼音串；桌面端（`cmd/deskpeer/session_ime.go`、`session_ime_caret.go`、`session_video_scale.go`）必须记录 `imeComposeText`/`imeComposeCaret`/`imeComposingAtomic`，将 `imeComposingAtomic.Load()` 纳入零拷贝热路径无分配遮挡判定 `isVideoStageOccludedAtomicOnly`（令 Windows D3D11 / macOS Metal 子图层在组字期间回退至同步位图底层），并在 `renderVideoStageImage` 中紧贴 `imeCaretRect` 上方绘制带光标竖线的预编辑胶囊（兼容 12T 与 N4 浅深主题）。
  2. **三端更新镜像源保持一致的构建期注入、静态清单与零技术词 UI 约束**：Android（`BuildConfig.DESKPEER_MIRROR_BASE`）与 iOS（`build-unsigned-ipa.sh` 构建期 `PlistBuddy` 写入 `Info.plist` `DeskPeerMirrorBase`）严禁在公开源码或测试中提交真实镜像 IP（测试统一用 RFC 5737 `203.0.113.10`）；`release.yml` `publish` 作业必须在发布正文定稿后生成静态 `mobile-release.json`（显式写入 `"draft": false, "prerelease": false`，防止因发布前仍处于 draft 态被移动端过滤），并由 `sync-deskpeer-mirror.sh` 同步至 `deskpeer/releases/latest/download/mobile-release.json`；桌面与移动端统一采用方案 B 三行节点列表（自动推荐/阿里云深圳镜像/GitHub 官方源），底层经 TCP 握手测得实时延迟但 UI 文案**禁止出现 `TCPing` 技术术语**，默认 `AUTO` 优先深圳镜像并在清单、校验和或安装包任一步骤失败时自动回退 GitHub。
- **原因**：2026-12-13 用户反馈：（1）拼音候选框已贴近输入框但看不到已敲的字母拼音；（2）Android/iOS 缺少更新镜像源选择与自动回退，且希望客户端与手机端均可见节点延迟（选用方案 B 且不显示 `TCPing`）。
- **证据**：新增回归测试 `cmd/deskpeer/session_ime_caret_test.go`（`TestIMEPreeditOverlayRendersAndOccludesZeroCopyPresenter`）、`internal/updatecache/source_probe_test.go`、`cmd/deskpeer/update_source_mode_test.go`（断言 12T/N4 无 `tcping` 字样）、Android `UpdateSourceConfigTest.kt` 与 iOS `DeskPeerCoreVerify`/`DeskPeerCoreTests.swift`（覆盖单对象 `mobile-release.json` 解析、TCP 探测及 `AUTO` 502 自动回退 GitHub）。
- **Seen**：1×（2026-12-13）
- **正确做法**：所有需要覆盖在视频画面上的交互浮层（包括 IME 预编辑）必须同步接入 `isVideoStageOccludedAtomicOnly`；凡依赖 GitHub Releases API 的移动端更新链路接入静态镜像时，必须配套静态清单发布与 `draft: false` 契约校验。

### L-141 被控端远程一键更新严禁透传 URL、必验 Ed25519 签名并保护活跃会话，且桌面端 `a.update` 单测须模拟异步队列避免 `showToast` 嵌套死锁

- **规则**：
  1. **零 URL 透传 + Ed25519 公钥锁步守卫**：远程更新指令（`device.update.request` 与 `POST /api/v1/devices/{id}/update` / `/update-all`）仅限同账号自有设备触发且绝不携带下载 URL；`internal/buildinfo/version.go`（`Version`）与 `internal/updatecache/selfupdate.go`（`OfficialUpdatePublicKey`）必须由 `internal/repoguard`（`TestReleaseVersionSyncContract`）与 `mygo.json` 锁步校验；若被控端正有活跃远控会话须返回 `skipped` 而非断开操作者；桌面端拉起托管 Agent 前必须先落盘 `DesktopUpdaterState` 心跳并在退出时清理，避免 Agent 首连 `client.hello` 漏报 `remote_update` 能力。
  2. **桌面端单测注入 `a.updateFn` 严禁直接持非重入互斥锁执行回调**：生产环境 `a.win.Update(fn)` 是异步投递至 UI 事件循环的，因此 `a.update(func() { ... a.showToast(...) })` 内的嵌套 `a.update` 不会阻塞；单测若用 `mu.Lock(); defer mu.Unlock(); fn()` 包装 `a.updateFn` 必在触发 `showToast` 时自死锁，应改用带缓冲 channel（`uiCh <- fn` + `drainUI()`）模拟真实事件队列。
- **原因**：2026-12-13 实现跨端被控端远程一键更新时，遵循安全边界要求将签名公钥与版本纳入 `repoguard` 契约；并在 `TestRemoteUpdateTriggerAllAndLiveStatusSync` 编写过程中踩到非重入 `uiMu` 导致 `triggerAllRemoteUpdates -> a.update -> showToast -> a.update` 死锁。
- **证据**：`internal/repoguard/workflow_contract_test.go`（`TestReleaseVersionSyncContract`）、`internal/updatecache/selfupdate_test.go`、`internal/server/remote_update_test.go`、`cmd/deskpeer-agent/remote_update_test.go`、`cmd/deskpeer/remote_update_host_test.go`、`cmd/deskpeer/remote_update_ui_test.go`、Android `RemoteHostUpdateTest.kt`、iOS `DeskPeerCoreVerify`/`DeskPeerCoreTests.swift`。
- **Seen**：1×（2026-12-13）
- **正确做法**：凡涉及桌面端异步回写 UI 的测试统一使用 channel 队列（`uiCh` + `drainUI`）并退出前设 `a.quitting.Store(true)`；凡涉及自动发版升级链的新常量均写入 `TestReleaseVersionSyncContract` 锁步守护。

### L-142 macOS `IsSecureEventInputEnabled()` 仅防窃听不拦 `CGEventPost`（修正 L-135）：严禁提前拦截锁屏/密码框按键，且安全输入下移动端文本应转为真实 `CGKeyCode`

- **规则**：`internal/input/input_darwin.go` 严禁在 `IsSecureEventInputEnabled()` 为真时提前返回 `ErrSecureInput` 跳过 `CGEventPost(kCGHIDEventTap, ...)`：物理按键（`Type: "key"`）必须照常经 `injectDarwinKey` 投递；移动端软键盘发来的 `Type: "text"` 在安全输入激活期间（如 macOS 锁屏 `loginwindow` 与 `NSSecureTextField` 密码框）须经 `injectDarwinSecureText` 将可打印 US-ASCII 字符翻译为真实硬件 `CGKeyCode` + Shift 事件投递（非 ASCII 字符仍回退 `CGEventKeyboardSetUnicodeString`），避免 `virtualKey=0` Unicode 事件被锁屏界面忽略。协议错误码 `ErrorCodeInputSecureInput` 与控制端提示保持向后兼容旧版被控端。
- **原因**：2026-12-13 用户实机反馈（Windows 与手机控制 macOS 锁屏界面）：`v0.1.17` 按 L-135 在 `Inject` 前置拦截 `IsSecureEventInputEnabled()` 后，误把锁屏密码框当作“系统会静默丢弃”而直接拦截不发 `CGEventPost`，反导致桌面与手机控制端完全无法输入密码解锁 Mac。
- **证据**：`internal/input/input_darwin.go`（移除 `key`/`text` 提前返回 `ErrSecureInput`，新增 `injectDarwinSecureText`）、`internal/input/macos_keys.go`（`asciiRuneToMacKeycode`）、`internal/input/input_darwin_test.go`（`TestDarwinSecureInputPostsKeysAndSynthesizesASCIIForLockScreen` 验证安全输入下物理按键与 `"Ab1!中"` 软键盘文本均真实投递且不返回 `ErrSecureInput`）。
- **Seen**：1×（2026-12-13）
- **正确做法**：macOS `EnableSecureEventInput()` 的真实语义是阻止其他进程经 `CGEventTapCreate` 读取/嗅探按键，而非一律拒绝已获辅助功能权限进程的 `CGEventPost`；凡涉及锁屏/密码框输入路径必须在测试中同时覆盖桌面物理键与移动端 `text` 事件。

### L-143 远程 Agent CLI 焦点稳定性、常显滚动条、非破坏式双视图切换与 `agy` 双来源历史发现

- **规则**：
  1. **MyGo 条件渲染兄弟节点出现在 `TextAreaBase`/`TextInputBase` 之前时，必须为输入框外层容器及所有前置条件横幅/弹层显式绑定稳定 `.Key(...)`**：MyGo 对未加 `.Key` 的节点按父容器子索引生成位置 ID；一旦输入 `/`、`@` 或附件/状态横幅展开改变输入框之前的子节点数量，输入框 ID 立即漂移导致同帧 Pass 1 清零 `rt.focused`（表现成“输入一个字即失焦”）。注意 `.Key` 不可直接挂在 `TextAreaBase` 本身（MyGo `element.go` 规定 widget 构造已初始化状态，须挂在外层 `ui.Box(c).Key(...)` 上）。
  2. **对话流与原生 PTY 之间切换严禁取消进行中的流式任务或关闭活跃 PTY 进程**：`switchAgentViewMode` / `switchAgentInteractionMode` 只切换视图并在匹配 `(agentID, cwd, conversationID)` 时直接复用后台活着的 PTY 与终端画面缓冲；仅当用户显式点击「退出终端」（`exitAgentPTY`）、重启终端、新对话、切换 Agent/工作区或恢复其他历史会话时才关闭旧 PTY。
  3. **滚动容器在对话流、PTY 与选工作区/历史抽屉内必须开启 `.KeepScrollbars(true)` 并配置显式高对比度 `ScrollbarStyle`，且 PTY 须支持 VT/xterm 鼠标追踪（`?9`/`?1000`/`?1002`/`?1003`/`?1006` SGR）与备用屏滚轮回退**：普通模式下交由 MyGo `ui.Scroll` 滚回卷；TUI 开启鼠标追踪时将点击/拖拽/滚轮编码发送至 PTY（按住 `Shift` 保留本地框选复制）；备用屏无鼠标追踪时将滚轮转为上下方向键。
  4. **`agy`（Antigravity）历史会话同时包含 CLI（`source = CORTEX_TRAJECTORY_SOURCE_CLI`）与桌面客户端（IDE）两类记录，统一以只读 SQLite 读取 `~/.gemini/antigravity/conversation_summaries.db`**，标题按 `title -> preview -> raw_summary protobuf field 1` 降级，历史抽屉严格按当前选中的 Agent 过滤（支持「当前工作区 / 全部工作区」与 `CLI / 客户端` 筛选徽章），并在 `/` 补全菜单合并宿主 CLI 斜杠命令与 DeskPeer 快捷指令。
- **原因**：2026-12-13 用户实机反馈远程 Agent CLI 六大痛点：选 `agy` 工作区后历史只见 `codex`/`claude` 而不见 `agy` 的 CLI/客户端会话；对话流↔原生切换把进行中会话退掉重来；无法在对话流用 CLI `/` 命令；输入一个字即失焦；对话流和原生均无滚动条无法滚动；原生 TUI 无法点击思考块等交互元素。
- **证据**：`internal/agentcli/native_agy_test.go`、`internal/terminal/mouse_test.go`、`cmd/deskpeer/agent_cli_ux_fixes_test.go`（覆盖 N4 与 12T 逐字输入及 `/` 弹层不失焦、双视图非破坏式切换与显式退出、SGR/X10 鼠标与滚轮及 Shift 框选、`agy` CLI/客户端历史过滤与工作区优先排序）、Android `AgentStreamReducerTest.kt`、iOS `N4AgentHistorySection.swift`。
- **Seen**：1×（2026-12-13）
- **正确做法**：任何带动态前置弹层/横幅的 MyGo 输入区均须先给外层 `Box` 钉死 `.Key` 并用 `ui.NewTester` 逐字断言 `tt.Focused(...)`；所有高频滚动视口均显式 `.KeepScrollbars(true)` + 主题化 `ScrollbarStyle`。

### L-144 软件编码器 `keyframeRescue` 重启连环杀、零丢包 PLI 码率崩塌与 `libvpx -drop-threshold` 饿死 60fps

- **规则**：
  1. **任何编码器重启入口（`requestVideoReconfigure`、`requestUrgentVideoReconfigure`、`resetVideoCodecStreamState`、`rtpVideoLoop` / `nativeVideoLoop` 新一轮启动）都必须停止并代际隔离 `keyframeRescueTimer`**：通过 `videoEncoderRunGen atomic.Uint64` 拦截旧定时器迟到回调，防止 PLI #1 挂起的 3s rescue 在 PLI 风暴或 `scheduleSoftwareBitrateApply` 重启新编码器 500ms 后把新编码器“二次击杀”（实机日志 80 分钟内触发 357 次重启）；同时 `rtcpKeyframeRescuePLIMaxAge`（2750ms）必须严格小于 `rtcpSoftwareKeyframeRescueDelay`（3s），且 rescue 真正触发重启时须回写 `lastSoftwareKeyframeAt`/`lastPLIRecovery` 并清零 `pliBurstCount`。
  2. **直连 P2P 零丢包（`!recentLoss && !relay`）下的 PLI 风暴降码率必须受 `rtcpNoLossP2PPLIFloorBps`（5 Mbps）保底，且大于 `rtpLargeFramePackets`（100 包）的关键帧即使 0% 丢包也默认附带 2 个 RS 校验分片**：防止跨运营商偶发 2 包突发丢失引发无丢包 PLI 连锁把 1080p60 24.88 Mbps 压到 746 Kbps（画质雪崩）；真实 RTCP 丢包（≥5%）仍可自由降至保底以下。
  3. **`libvpx`（VP8）仅在窄带 TURN 30fps 且码率充足（`2 Mbps ≤ bitrate ≤ 3 Mbps` 且 `bitrate/fps ≥ 65 Kbps/frame`）时启用 `-drop-threshold 20` 与 250ms VBV**：60fps 或 `< 2 Mbps` 时必须省略 `-drop-threshold` 并使用 500ms VBV（实测内嵌 `ffmpeg` 在 `746K@60fps + drop-threshold 20` 下丢弃 93% 帧仅输出 4.2 FPS，移除后稳定 60.0 FPS 零停顿）。
  4. **Windows D3D11VA 在 IME 预编辑让位（L-140）走 `CPUPlanes()` 回读路径时，必须在解码器实例上复用单个 `D3D11_USAGE_STAGING` 纹理（`d3d11StagingCache`）**：禁止每帧重建并释放 1080p/4K GPU staging 纹理，避免打字期间 GPU stall 诱发 0 FPS。
- **原因**：2026-12-13 用户升级 `v0.1.20` 后实机反馈“更新后时不时 0FPS 卡着不动、画质下降、一打字就 0FPS、一动不动也掉 0FPS”。抓查本机 `managed-agent.log` 确认 80 分钟内 357 次 `loss_percent=0` 编码器重启（`keyframeRescue` 二次杀重启 + PLI 风暴把 `scale` 从 100 压到 3 / 746 Kbps + `libvpx -drop-threshold 20` 丢 93% 帧），以及 Windows IME 组合态逐帧新建 D3D11 staging 纹理。
- **证据**：`cmd/deskpeer-agent/video_rtcp_rescue_test.go`（`TestKeyframeRescueDisarmedOnEncoderRestartAndGenerationBump`、`TestZeroLossP2PPLIStormRespectsBitrateFloor`）、`cmd/deskpeer-agent/video_policy_test.go`（`TestVP8DropThresholdOmittedFor60FPSAndLowBitrateToPreventVBVStarvation`）、`cmd/deskpeer-agent/video_pacing_test.go`、`internal/media/decoder_d3d11va_windows.go`（`d3d11StagingCache`）。
- **Seen**：1×（2026-12-13）
- **正确做法**：凡是带延迟回调的恢复定时器都必须绑定运行代际并在所有主动重建路径主动 disarm；凡是修改编码器 VBV / drop-threshold 参数都必须用仓内实际随包 `ffmpeg` 在降码率后的低码率高帧率场景实测输出帧率。

### L-145 移动端更新清单禁止读取 Draft Release 的 `untagged-` URL，国内镜像须直连优先且保留双源报错

- **规则**：
  1. **`.github/workflows/release.yml` 在 `Publish release` 之前生成 `mobile-release.json` 时，必须按规范 tag 自行拼接 `https://github.com/{repo}/releases/download/{tag}/{name}` 与 `https://github.com/{repo}/releases/tag/{tag}`，严禁直接读取草稿 Release API 返回的 `item["url"]` / `rel["url"]`（草稿态为 `.../untagged-<hash>/...`，发布后 404）**，并仅针对 `html_url` 与 `assets[*].browser_download_url` 校验不含 `untagged-`（严禁对包含 `body` 更新日志正文的整段 JSON 做 `"untagged-" in rendered` 子串扫描，否则 `CHANGELOG.md` 提及该词时会误拦发布），配套 `internal/repoguard/workflow_contract_test.go` 守卫。
  2. **Android/iOS 客户端读取 `mobile-release.json` 后须经 `UpdateMirrorPolicy.canonicalizeReleaseUrl` 兜底将历史已发布的 `untagged-<hash>` URL 归一化为 `<tag>`**，确保即使服务端清单含历史脏数据也能正常下载校验。
  3. **国内阿里云深圳镜像 URL 请求须先直连（`Proxy.NO_PROXY` / 直连 `URLSession`）再回退代理客户端（与 `probeSources` 测速一致）**，避免用户开启系统/手动海外代理时测速绿灯而实际更新走代理失败。
  4. **`AUTO` 模式镜像失败回退 GitHub 也失败时，必须拼接并保留 `Mirror: ... | GitHub: ...` 双源错误；`UpdateErrorGuide` 须按 `sourceMode`（`MIRROR` / `AUTO` / `GITHUB`）渲染对应来源的标题、说明与排查建议**，禁止在深圳镜像模式下仍把报错文案硬编码为“连接 GitHub 失败”。
- **原因**：2026-12-13 用户反馈移动端选自动使用深圳镜像源检查更新却失败并提示 GitHub 错误。实测线上 `v0.1.20` 镜像清单发现所有资产下载链接均为 `untagged-1f6f0ed42ca79b4a0568`（404），同时移动端实际请求走代理而非直连、`AUTO` 静默吞掉镜像报错、且 `UpdateErrorGuide` 硬编码 GitHub 文案。
- **证据**：`.github/workflows/release.yml`、`internal/repoguard/workflow_contract_test.go`（`TestReleaseWorkflowMobileManifestUsesCanonicalTagURLs`）、Android `UpdateSourceConfigTest.kt` / `UpdateErrorGuideTest.kt`、iOS `DeskPeerCoreVerify` / `DeskPeerCoreTests.swift`。
- **Seen**：1×（2026-12-13）
- **正确做法**：凡是在 Draft Release 阶段生成的静态清单，所有对外 URL 均从确定性 `tag` 与文件名构造并增加反 `untagged-` 断言；镜像测速与实际请求使用一致的直连优先策略，双源回退严禁吞掉主源根因。

### L-146 零拷贝原生视频子窗在 IME 连续打字期间必须带滞回保持窗口，且隐藏前先同步位图、恢复前先 `PrimeSurface`

- **规则**：
  1. **IME 拼音组合结束（`InputText` / 空 `InputCompose`）时立即隐藏预编辑浮条，但原生子窗让位须保持短暂滞回窗口（`imeComposeHoldDuration = 2.5s`，使用纯 `atomic.Bool` 的 `imeOccludeHoldAtomic` 保持 `isVideoStageOccluded` 零分配热路径）**：连续输入多词中文或中英混输时严禁每上屏一个词就反复 `SetVisible(true)` / `SetVisible(false)` 开关 Windows D3D11 子 HWND；仅在停止输入超过滞回窗口或失焦/`releaseHeldKeys`/关会话时才恢复零拷贝子窗。
  2. **从零拷贝切回 MyGo 遮挡态时，必须先完成 `populateFrameFromDecodedSurface` / `syncPresentedSurfaceToBitmap` 再调用 `SetVisible(false)`**：避免 3–8ms GPU 回读期间子 HWND 已消失而暴露黑屏/陈旧帧。
  3. **从遮挡态恢复零拷贝显示时，必须先调用 `PrimeablePresenter.PrimeSurface` 将当前最新帧写入隐藏态 SwapChain/Layer，成功后再调用 `SetVisible(true)`**：彻底消除 `SetVisible(true)` 先把打字前陈旧 DXGI Front Buffer 亮出来造成闪屏的缺陷。
- **原因**：2026-12-14 用户升级 `v0.1.21` 在 Windows AV1（D3D11VA + D3D11 子 HWND 零拷贝）控制 Mac 时反馈“现在打字画面一闪一闪的”。排查确认每次中文上屏/起打都 1–3 Hz 反复开关子 HWND，且隐藏前未先同步位图、显示前未先 `PrimeSurface` 刷新后台缓冲。
- **证据**：`internal/display/presenter.go`（`PrimeablePresenter`）、`internal/display/presenter_windows.go`、`internal/display/presenter_darwin.go`、`cmd/deskpeer/session_ime.go`、`cmd/deskpeer/video_presenter_bridge.go`、`cmd/deskpeer/session_ime_caret_test.go`（`TestIMEContinuousTypingAvoidsPresenterToggleAndPrimesBeforeShow`）、`internal/display/presenter_test.go`（`TestMockPresenterPrimeSurfaceRendersWhileHidden`）。
- **Seen**：1×（2026-12-14）
- **正确做法**：所有高频间歇性遮挡（如 IME 连续输入）均须加原子滞回窗口，且所有原生视频层显示/隐藏切换必须遵循“隐藏前先回填下层、显示前先 Prime 当前帧”的原子视觉顺序。

### L-147 Android `ApiClient` 新增请求体 DTO 必须同步注册 `serializeRequestBody` 并配单测覆盖

- **规则**：Android `core/net/ApiClient.kt` 采用显式 `when (body)` 分发 `serializeRequestBody`，任何新增 `POST`/`PUT`/`PATCH` 请求模型（如 `RemoteUpdateDeviceRequest`、`RemoteUpdateAllRequest`）都必须同步加入 `serializeRequestBody` 并在 `RemoteUpdateApiSerializationTest.kt` 中覆盖序列化与反序列化测试；严禁只写接口方法与纯策略单测而遗漏 `ApiClient` 序列化入口。
- **原因**：2026-12-14 用户反馈“移动端一键更新别的设备会一直失败”。排查证实 `v0.1.19` 上线远程一键更新时在 `ApiClient.kt` 新增了 `triggerDeviceUpdate` 与 `triggerUpdateAllDevices`，却漏把 `RemoteUpdateDeviceRequest` 与 `RemoteUpdateAllRequest` 加入 `serializeBody`，导致每次点击都在发包前抛出 `IllegalStateException: unsupported request body type`。
- **证据**：`android/app/src/main/java/top/syngnat/deskpeer/core/net/ApiClient.kt`、`android/app/src/test/java/top/syngnat/deskpeer/core/net/RemoteUpdateApiSerializationTest.kt`。
- **Seen**：1×（2026-12-14）
- **正确做法**：新增 Android `ApiClient` 接口时必须同时跑过真实序列化路径测试，验证所有请求体类型均可无异常编码为预期 JSON 字段。

### L-148 Windows 辅助可执行文件（`deskpeer-agent.exe`、`deskpeer-service.exe`）必须嵌入正规 PE 资源（`.syso`）并由 `debug/pe` 与发布门禁双校验

- **规则**：
  1. `cmd/deskpeer-buildprep` 构建 Windows `deskpeer-agent.exe` 与 `deskpeer-service.exe`（`amd64` / `arm64`）时，必须通过纯 Go COFF 资源生成器临时写入 `deskpeer_winres_windows_<goarch>.syso`（`defer` 清理并加入 `.gitignore`），嵌入与 `DeskPeer.exe` 一致的 `VS_VERSION_INFO`（`ProductName`、`CompanyName`、`FileDescription` 中英文双表、`FileVersion`、`ProductVersion`、`InternalName`、`OriginalFilename`、`LegalCopyright`）、`resources/icon.png` 多尺寸图标（`RT_GROUP_ICON` + `RT_ICON` 16–256px）及标准 `asInvoker` + `PerMonitorV2` + Windows 10/11 兼容 `RT_MANIFEST`。
  2. 必须通过 `cmd/deskpeer-buildprep/winres_test.go` 在 `amd64` / `arm64` 真实跨平台 `go build` 后用标准库 `debug/pe` 解析 `.rsrc` 树端到端验证上述资源，并在 `.github/workflows/ci.yml` 与 `.github/workflows/release.yml`（Windows runner 原生 `(Get-Item ...).VersionInfo`）持续守卫。
- **原因**：2026-12-14 用户反馈 Windows 端火绒安全在更新落盘阶段对 `deskpeer-agent.exe` 触发 `Backdoor/Agent.oi` 误报。排查发现主程序 `DeskPeer.exe` 由 MyGo 自动嵌入了完整 PE 版本信息、图标与清单，但同目录的辅助二进制 `deskpeer-agent.exe` 与 `deskpeer-service.exe` 仅用裸 `go build -ldflags "-s -w"` 编译，完全缺失 `.rsrc` 元数据、产品/公司属性、图标与 `asInvoker` 清单。
- **证据**：`cmd/deskpeer-buildprep/winres.go`、`cmd/deskpeer-buildprep/main.go`、`cmd/deskpeer-buildprep/winres_test.go`（`TestBuildWindowsHelpersEmbedsPEResources`）、`.github/workflows/ci.yml`、`.github/workflows/release.yml`（`Verify Windows PE metadata`）。
- **Seen**：1×（2026-12-14）
- **正确做法**：凡随桌面安装包分发或由主程序释放运行的 Windows 辅助 `.exe`，均须在构建期自动嵌入完整正规 PE 身份资源并通过自动化 PE 结构校验，确保文件属性与主程序一致、来源身份透明清晰。

### L-149 Windows 后台辅助程序（`deskpeer-agent.exe`、`deskpeer-service.exe`）必须使用 `-H=windowsgui` 子系统编译，防止 Windows 11 开机或安装期弹出 Windows Terminal 黑框

- **规则**：`cmd/deskpeer-buildprep/main.go` 编译 Windows 目标的 `deskpeer-agent.exe` 与 `deskpeer-service.exe` 时必须传入 `-ldflags "-s -w -H=windowsgui"`，使 PE 可选头子系统为 `IMAGE_SUBSYSTEM_WINDOWS_GUI`（`2`），并由 `cmd/deskpeer-buildprep/winres_test.go` 用 `debug/pe` 强制断言。
- **原因**：2026-12-14 用户反馈 Windows 11 开机后桌面自动弹出 Windows Terminal 窗口打印 `deskpeer-agent.exe` 实时日志。排查证实 `internal/autostart/autostart_windows.go` 将 `deskpeer-agent.exe` 写入 `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`，而 `deskpeer-agent.exe` 此前使用默认控制台子系统（`CUI`），Windows 11 资源管理器启动 `Run` 项时会自动为其拉起默认终端（Windows Terminal）；同时 `installer.nsh` 以 `ExecShellWait "runas"` 拉起 `CUI` 版 `deskpeer-service.exe` 也会闪黑框。
- **证据**：`cmd/deskpeer-buildprep/main.go`、`cmd/deskpeer-buildprep/winres_test.go`（`IMAGE_SUBSYSTEM_WINDOWS_GUI` 断言）。
- **Seen**：1×（2026-12-14）
- **正确做法**：所有面向终端用户后台常驻或开机/安装自启的 Windows 辅助二进制一律使用 `-H=windowsgui`（管道重定向日志与 SCM 服务均不受影响），绝不以默认控制台子系统分发。

### L-150 Windows 安装器必须一站式自动安装 `DeskPeerService` 与虚拟显示器驱动，且合盖/无物理屏主机必须自动拉起 `vdd.HeadlessSession` 兜底

- **规则**：
  1. `packaging/windows/installer.nsh`（基于 MyGo 的 `RequestExecutionLevel user` 模板）在 `customInstall` 须先直接尝试 `deskpeer-service.exe setup-install`（已提权时零 UAC），失败且非静默 `/S` 时通过单次 `ExecShellWait "runas" ... setup-install SW_HIDE` 在一次 UAC 内原子完成：防火墙规则 + 安装启动 `DeskPeerService` + 安装 `DeskPeerIddDriver`；`sessionRunner` 遇到安装期生成的空 `{}` 占位配置须静默待命直到用户登录写入真实配置。
  2. `internal/vdd/vdd_headless_windows.go` 提供无物理屏与合盖场景专用的 `StartHeadlessSession`/`Stop`（不写 `SDC_SAVE_TO_DATABASE`、绑定 `SWDeviceLifetimeHandle`、断连自动恢复拓扑并拔除虚拟屏）。
  3. `cmd/deskpeer-agent` 在 0 显示器（`currentMonitor()` 为空）、连续 3 次无新帧瞬态采集失败或 DXGI 首帧超时时自动触发 `headlessVDDController.Ensure` 挂载虚拟屏（带代际号并发取消保护与冷却防抖，且与隐私黑屏互斥协同）；若驱动未装则回退为可恢复 `errVideoCaptureTransient` 与明确引导提示，严禁 5ms 耗尽编码回退永久杀死视频流。
- **原因**：2026-12-14 用户反馈：（1）新用户首次装完 Windows 版还得手动去设置里安装系统服务；（2）Windows 笔记本合盖后 DeskPeer 显示在线但连不上，必须先连 UU 远程（挂载虚拟屏）才能连上，且 UU 远程一关立刻断。
- **证据**：`cmd/deskpeer-service/setup_install_windows.go`、`cmd/deskpeer-service/runner.go`（`TestSessionRunnerIdlesOnPlaceholderConfigUntilPopulated`）、`packaging/windows/installer.nsh`、`internal/repoguard/windows_installer_test.go`、`internal/vdd/vdd_headless_windows.go`、`cmd/deskpeer-agent/headless_vdd.go`、`cmd/deskpeer-agent/headless_vdd_test.go`。
- **Seen**：1×（2026-12-14）
- **正确做法**：Windows 安装即开箱具备系统服务（锁屏/UAC/开机保活）与虚拟显示器驱动；合盖或无头主机连接与中途合盖均自动走虚拟屏兜底并在断连后干净恢复物理显示拓扑。

### L-151 Windows D3D11 采集 `VideoProcessor` 必须关闭 `AutoProcessingMode` 并显式设置 Full RGB→BT.709 Limited 色彩空间，且编码器与 macOS 渲染层对齐 VUI/sRGB

- **规则**：
  1. `internal/media/capture_d3d11_windows.go` 的 `D3D11CaptureStream` 在每次 `VideoProcessorBlt` 前（先设 rects 再设 color space），必须对每个活动流调用 `VideoProcessorSetStreamAutoProcessingMode(vp, idx, FALSE)`（`vtbl[37]`，D3D11 默认为 `TRUE`，允许 Intel/AMD/NVIDIA 驱动叠加动态对比度/鲜艳增亮导致画面过曝），并同时通过 `ID3D11VideoContext`（`vtbl[28]` Full RGB `0x20` / `vtbl[15]` BT.709 Limited `0x14`）与 `ID3D11VideoContext1`（`vtbl[74]` `DXGI_COLOR_SPACE_RGB_FULL_G22_NONE_P709=0x00` / `vtbl[70]` `DXGI_COLOR_SPACE_YCBCR_STUDIO_G22_LEFT_P709=0x08`）显式声明全范围 RGB 输入与 BT.709 受限范围（16–235）输出。
  2. `encoder_d3d11_mft_windows.go` 与 `encoder_nvenc_windows.go` 必须写入 BT.709 Limited Range 色彩元数据（MFT `SetOutputType`/`SetInputType` 携带 `MF_MT_YUV_MATRIX=1`、`MF_MT_VIDEO_PRIMARIES=2`、`MF_MT_TRANSFER_FUNCTION=5`、`MF_MT_VIDEO_NOMINAL_RANGE=2` 且被厂商 MFT 拒绝时安全回退；NVENC 写入 `H264VUIParameters`/`HevcVUIParameters`）。
  3. macOS `darwin_vt_decode_cgo.m` 须按 `kCMFormatDescriptionExtension_FullRangeVideo` 选择 `420f`/`420v` 防止 full-range 码流在 Metal 着色器被二次拉伸；`presenter_darwin_cgo.m` 须显式设置 `CAMetalLayer.colorspace = kCGColorSpaceSRGB`。
- **原因**：2026-12-14 用户反馈非 HDR Windows 被 Mac 控制时画面过曝，切到 FFmpeg VP9 后立即恢复正常。排查证实 Windows 原生零拷贝采集路径（HEVC/H.264）完全未调用 `VideoProcessorSetStreamAutoProcessingMode(FALSE)` 与 `VideoProcessorSet*ColorSpace(1)`，且 MFT/NVENC 未写 VUI 范围标签，导致驱动视频增亮/全范围 YUV 被 macOS 按 16–235 再次拉伸造成亮部削顶过曝。
- **证据**：`internal/media/capture_d3d11_windows.go`、`internal/media/mf_policy.go`、`internal/media/encoder_d3d11_mft_windows.go`、`internal/media/encoder_nvenc_windows.go`、`internal/media/darwin_vt_decode_cgo.m`、`internal/display/presenter_darwin_cgo.m`、`internal/media/capture_colorspace_test.go`（AST 校验全部 COM vtable 槽位、参数个数与 void 返回忽略）及 `internal/display/presenter_zorder_darwin_test.go`（实测 `CAMetalLayer.colorspace == kCGColorSpaceSRGB`）。
- **Seen**：1×（2026-12-14）
- **正确做法**：所有 D3D11 `VideoProcessor` RGB↔YUV 路径一律显式关闭 `AutoProcessingMode` 并同步配置双版本（v0 + v1）色彩空间、编码 VUI 与显示层 sRGB 色彩管理，辅以跨平台 AST ABI 守卫。

### L-152 从 VP9/FFmpeg 切回原生硬编（HEVC/H.264/AV1）前必须释放 `captureCache`，切回已用 RTP 轨须重置 FEC 环并允许首帧陈旧包 PLI 自愈

- **规则**：
  1. `cmd/deskpeer-agent/video_rtp_common.go` 在进入 `runNativeMediaVideoRun` 之前，必须先调用 `releaseCachedVideoCapture` 释放 FFmpeg 管线（如 VP9）缓存在 `s.captureCache` 中的常驻 `DXGIDisplayStream` / `SCStream`，防止 Windows `D3D11CaptureStream` 再次 `IDXGIOutput1::DuplicateOutput` 时与同进程旧句柄碰撞失败而永远无法从 VP9 切回 HEVC/H.264/AV1。
  2. `cmd/deskpeer/video_native_decoder.go` 的 `wrapRTPReaderWithFEC` 在切换到不同 `TrackRemote`（如 `HEVC → VP9 → HEVC`）时，既要保持同轨闭包复用不重复包装，也必须重置共享 `videoFECReceiver` 与该轨缓存的序号/丢包状态；`nativeDecodeWorker` 在 `decodedFrames == 0` 遇到非 `ErrNativeUnavailable` 的首帧解码错误（如旧轨残留半帧）时必须先 `Reset()` + `requestPLI()` 并在连续 `nativeDecodeMaxConsecErr` 次失败后才触发 `onStartupBlock` 永久拉黑。
  3. `cmd/deskpeer/session_controller.go` 的 `currentVideoSettings()` 必须按目标编码 `effectiveSharpText444ForCodec(codecPref)` 计算 `ChromaSubsampling`，禁止在从 VP9 4:4:4 切回 H.264/AV1/非444-HEVC 时沿用旧 `activeVideoCodec` 继续发送 `444`。
- **原因**：2026-12-14 用户反馈切到 VP9 后无法再切回 AV1、HEVC 或 H.264。排查确认：（1）VP9 留在 `captureCache` 中的 `DXGIDisplayStream` 未关闭，切回原生管线（HEVC/H.264 或无 AV1 硬编主机上由 AV1 映射的 HEVC）时与 `D3D11CaptureStream` 争抢同一显示器 `DuplicateOutput`；（2）控制端切回既有 `TrackRemote` 时 `wrapRTPReaderWithFEC` 命中缓存跳过了 `rx.reset()` 且首帧任一陈旧包错误就永久拉黑编码；（3）`currentVideoSettings` 仍读旧 `activeVideoCodec` 计算 4:4:4。
- **证据**：`cmd/deskpeer-agent/video_rtp_common.go`、`cmd/deskpeer-agent/video_native_pipeline_test.go`（`TestRTPVideoLoopReleasesCaptureCacheBeforeNativeMediaEncode`）、`cmd/deskpeer/video_native_decoder.go`、`cmd/deskpeer/session_controller.go`、`cmd/deskpeer/video_native_decoder_test.go`（`TestWrapRTPReaderWithFECResetsStateOnTrackSwitchBack`、`TestNativeDecodeWorkerRecoversFromStaleFirstAUOnSwitchBack`、`TestCurrentVideoSettingsUsesTargetCodecForSharpText444`）。
- **Seen**：1×（2026-12-14）
- **正确做法**：凡跨管线（FFmpeg ↔ 原生 GPU）切换采集源必先显式释放另一管线的温缓存句柄；跨 RTP 轨切回必清共享 FEC 环与轨状态，且用目标偏好而非旧活动态构造待下发的控制配置。

### L-153 续接 Antigravity 客户端历史会话前必须将轨迹库安全导入隔离 CLI 目录，且全端对话流须经 `history_load` 恢复历史消息、PTY 复用须精确比对 `conversationID`

- **规则**：
  1. **Antigravity 双目录发现与安全导入**：`internal/agentcli/native_agy.go` 必须同时扫描 `~/.gemini/antigravity-cli/conversation_summaries.db` 与 `~/.gemini/antigravity/conversation_summaries.db`，结合 `source`、`app_data_dir` 与 CLI `conversations/<id>.db` 存在性区分 `cli` / `client` 来源；在 `Runner.RunStream` 与 `Runner.OpenPTY` 启动 `agy --conversation <id>` 前，必须通过 `EnsureAgyConversationImported`（先只读 `VACUUM INTO` 快照，失败时仅拷贝 `.db` + `-wal` 折叠校验；绝不锁写源客户端库、绝不覆盖已有 CLI 会话）将仅存在于 `~/.gemini/antigravity/` 的客户端轨迹库与 `brain/<id>` 导入 `~/.gemini/antigravity-cli/`。
  2. **跨端对话流历史回填（`history_load` / `history_messages`）**：选中历史会话时，Desktop / Android / iOS 必须发起 `history_load` 请求（兼容旧版被控端返回 `invalid_message` 时静默降级、按 `request_id` 与 `conversation_id` 防乱序覆盖），被控端经 `LoadConversationTranscript`（覆盖 Antigravity CLI/Client、Claude Code 与 Codex，严格校验访客隔离与 `AllowedRoots` 且单帧封顶 `< 56 KiB`、`splitAgentMessageToFit` 超长时丢最旧保留最新）返回最近历史对话并回填消息列表。
  3. **跨视图切换 PTY 复用必须精确校验 `conversationID`**：Desktop（`session_agent_pty.go`）、Android（`AgentSessionController.kt`）与 iOS（`WebRTCSessionEngine+Agent.swift`）判断复用后台 PTY 时必须比较 `ptyConversationID == conversationID`，禁止写 `|| ptyConversationID == ""`，避免在空 PTY 打开后再产生或续接会话 ID 时切回 PTY 仍滞留空终端。
- **原因**：2026-12-14 用户反馈在远程 Agent CLI（`Antigravity CLI 1.5.26`）中选择历史会话「Pull Code And Install Deskpeer」点继续后界面仅显示空白新提示符、未恢复任何聊天记录。实机日志追踪证实：（1）`agy` CLI 使用独立数据目录 `~/.gemini/antigravity-cli/`，对仅在 `~/.gemini/antigravity/` 的桌面客户端会话 `LoadTrajectory` 报 `not found` 并静默退回空白会话；（2）`native_agy.go` 仅扫客户端库未扫 `antigravity-cli` 库且忽略 `app_data_dir`；（3）三端对话流续接历史时直接清空消息列表且无 `history_load` 协议；（4）三端 PTY 切回复用条件带 `|| ptyConversationID == ""`。
- **证据**：实机 `agy --log-file` 复现与导入验证、`internal/agentcli/native_agy_import.go`、`internal/agentcli/history_transcript.go`、`internal/agentcli/native_agy_test.go`（`TestDiscoverNativeAgyScansBothCLIDBAndClientDBWithAppDataDir`、`TestEnsureAgyConversationImportedClonesLiveWALClientDBWithoutOverwritingCLI`）、`internal/agentcli/history_transcript_test.go`、`cmd/deskpeer-agent/agent_cli_history_load_test.go`、`cmd/deskpeer/agent_cli_ux_fixes_test.go`（`TestAgentSelectHistoryLoadsTranscriptAndRestoresMessagesInN4And12T`、`TestAgentSwitchToPTYRestartsWhenConversationIDBecomesNonEmpty`）、Android `AgentSessionControllerTest.kt` 与 iOS `DeskPeerCoreTests.swift` / `DeskPeerCoreVerify`。
- **Seen**：1×（2026-12-14）
- **正确做法**：凡跨客户端/CLI 双存储目录的外部 Agent 历史续接，必须先核实真实二进制的数据目录隔离机制，并在控制端同步完成 PTY 启动上下文校验与对话流历史消息回填。

### L-154 Windows/Linux 自动更新严禁在安装目录父目录创建随机暂存目录，必须固定落盘在 `<installDir>/.update-staging` 内

- **规则**：Windows 与 Linux 端桌面应用手动更新（`cmd/deskpeer/update_controller.go`）、桌面端远程一键更新（`cmd/deskpeer/remote_update_host.go`）以及 Windows 服务无头自更新（`cmd/deskpeer-agent/remote_update.go`），必须统一经由 `internal/updatecache.InstallSignedArchive` 在固定目录 `<installDir>/.update-staging/`（`update.tar.gz`、`app/`、`old/`）内完成验签、解压与原子替换，严禁在 `filepath.Dir(installDir)` 下通过 `os.MkdirTemp` 创建 `.DeskPeer.update-<rand>` 或 `.deskpeer-remote-update-<rand>` 等随机兄弟目录；`CanWriteInstallDir` 也仅探测安装目录自身；仅 macOS 保留 `mygo.Updater` 用于 `.app` 整包退出后替换与 `relaunchUpdated`。
- **原因**：2026-12-14 用户反馈并附杀软拦截截图显示 `D:\Program_Files\.DeskPeer.update-3309204806\app\DeskPeer.exe` 与 `deskpeer-agent.exe` 每次更新都被杀软干掉，即便将安装目录 `D:\Program_Files\DeskPeer\` 或单次更新路径加入白名单，下次更新目录仍会变化导致信任失效。排查证实：（1）上游 `mygo.Updater`（`updater.go:271`）跨平台统一调用 `os.MkdirTemp(filepath.Dir(target), "."+name+".update-")`，将新二进制解压到安装目录外的随机兄弟路径；（2）`internal/updatecache/selfupdate.go:121` 沿用了 `os.MkdirTemp(filepath.Dir(targetDir), ".deskpeer-remote-update-")` 的同类模式。
- **证据**：2026-12-14 用户实机杀软拦截截图、`internal/updatecache/selfupdate.go`、`internal/updatecache/selfupdate_test.go`（`TestCanWriteInstallDirDoesNotRequireWritableParent`、`TestInstallSignedArchiveStagesInsideFixedSubdirAndNeverTouchesParent`、`TestCleanStagingLeftoversRespectsActiveMarkerAndCleansOldFiles`、`TestInstallSignedArchiveRejectsReservedStagingEntry`）、`cmd/deskpeer/desktop_updater.go`、`cmd/deskpeer/desktop_updater_test.go`（`TestDesktopInDirUpdaterInstallsIntoFixedStagingDirWithoutTouchingParent`、`TestDesktopRemoteHostUpdateUsesInDirStagingOnWindows`）。
- **Seen**：1×（2026-12-14）
- **正确做法**：Windows/Linux 所有自更新路径统一在 `<installDir>/.update-staging/{app,old}` 内完成暂存、`.mygo-files` 清理与 Windows `retryRename` 原子替换，确保杀软对安装目录的信任规则跨版本永久生效，并在重启后通过带 `.in-progress` 保护的 `CleanStagingLeftoversAsync` 回收被旧进程短暂锁住的旧二进制。

### L-155 Codex 桌面客户端历史与迁移会话存储在 `~/.codex/state_<N>.sqlite` 与 `thread_history_<N>.sqlite`，严禁仅扫描 `.jsonl` rollout 文件

- **规则**：
  1. `internal/agentcli/native_codex_sqlite.go` 发现 Codex 历史会话时必须先以只读模式扫描最高版本的 `~/.codex/state_<N>.sqlite`（`threads` 表），再以 `~/.codex/sessions/*.jsonl` 补齐；严格过滤 `archived = 0` 且排除子 Agent 线程（`source` 以 `{` 开头或含 `subagent`），标题按 `name`（Codex App 自定义重命名）→ `title` → `first_user_message` 优先级回退，并将 `vscode`/`app`/`desktop`/`electron` 归类为 `HistoryOriginClient`（`cli`/`exec` 归类为 `HistoryOriginCLI`）。
  2. `LoadConversationTranscript` 遇到 Codex `history_mode='paginated'`（已迁移删除 `.jsonl` rollout 文件）的会话时，必须先按 `state_<N>.sqlite` 校验 `policy.AllowedRoots` 边界，再从 `~/.codex/thread_history_<N>.sqlite`（`thread_items` 按 `rollout_ordinal` 排序）还原 `userMessage`/`agentMessage`/`reasoning`（兼容 `summary` 为 `[]string` 与 `[]object`）/`commandExecution`/`fileChange`/`mcpToolCall` 聊天记录。
  3. 桌面（N4 / 12T / 极简）、Android 与 iOS 的历史会话抽屉只要 `ClientCount > 0` 即自动展示 `全部 / CLI / 客户端` 来源筛选，不再硬编码限定于 `agy`。
- **原因**：2026-12-14 用户反馈远程 Agent 选择 Codex CLI 时，工作区列表显示某目录有几十个会话，但选中该目录后历史会话里只能看到极少数条目、大部分 Codex App 客户端会话全部丢失。实机排查 `~/.codex/` 证实：Codex App 升级后将绝大多数桌面会话（`source='vscode'`）迁移为 `history_mode='paginated'`，原 `rollout_path` 的 `.jsonl` 已被删除，元数据与自定义标题仅留在 `state_5.sqlite`、消息体仅留在 `thread_history_1.sqlite`；同时旧 `.jsonl` 扫描既扫不到已迁移会话，又把上百个子 Agent 线程算进工作区计数。
- **证据**：本机 `~/.codex/state_5.sqlite`（586 条线程，其中 312 未归档、64 条 `vscode` 桌面客户端会话、132 条子 Agent 线程）与 `thread_history_1.sqlite` 实测、`internal/agentcli/native_codex_sqlite.go`、`internal/agentcli/native_codex.go`、`internal/agentcli/native_codex_sqlite_test.go`（`TestCodexStateSQLiteDiscoversAppClientThreadsAndLoadsPaginatedTranscript`）。
- **Seen**：1×（2026-12-14）
- **正确做法**：所有外部 Agent CLI 的原生历史发现与转录回填必须同步覆盖其 SQLite 状态库、分页历史库与 JSONL 轨迹文件，过滤子 Agent 与归档会话，并用只读 SQLite 快照加 `AllowedRoots` 边界测试锁定。

### L-156 Android 11+ 语音识别必须声明 `<queries>` 与 `SpeechRecognizer` 兜底；移动端 `/` 命令须归一中文全角斜杠并合并宿主机 CLI `slash_commands`

- **规则**：
  1. **Android 语音输入包可见性与三层兜底**：`android/app/src/main/AndroidManifest.xml` 必须声明 `<uses-permission android:name="android.permission.RECORD_AUDIO" />` 与 `<queries>`（同时包含 `android.speech.action.RECOGNIZE_SPEECH` 与 `android.speech.RecognitionService`）；`N4AgentVoiceInput.kt` 按三层回退：先尝试 `ACTION_RECOGNIZE_SPEECH` Activity，次回退进程内 `SpeechRecognizer`（按需申请 `RECORD_AUDIO`），仅当系统确实无任何语音服务时提示用户改用键盘麦克风并聚焦输入框。iOS `N4AgentVoiceDictation.swift` 必须同时申请 `SFSpeechRecognizer.requestAuthorization` 与 `AVAudioSession.requestRecordPermission`，并在多语言 Locale 间回退解析 `SFSpeechRecognizer`。
  2. **移动端 `/` 命令兼容中文输入法与宿主机 CLI 命令**：Android（`AgentSlashCommand.matchingAll`）与 iOS（`AgentSlashCommand.matchingAll`）必须反序列化 `AgentDescriptor.slash_commands`、将句首全角 `／`/`、` 归一为 `/`，在对话流与 PTY 底部均可唤起带 `CLI`/`DeskPeer` 角标的可滚动命令菜单，并提供快捷 `/ 命令` 入口芯片。
- **原因**：2026-12-14 用户反馈移动端远程 Agent 输入框无法唤醒 `/` 命令，且点击语音按钮直接提示「当前设备不支持语音识别」。排查证实：（1）`AndroidManifest.xml` 缺失 `<queries>`，导致 Android 11+ 下 `resolveActivity(ACTION_RECOGNIZE_SPEECH)` 恒返回 `null`、`hasRecognizer` 恒为 `false`；（2）Android/iOS 均未解析 `AgentDescriptor.slash_commands` 且未识别中文输入法输出的 `／`/`、`，导致宿主 CLI 斜杠命令与中文键盘 `/` 完全无法唤起。
- **证据**：`android/app/src/main/AndroidManifest.xml`、`android/app/src/main/java/top/syngnat/deskpeer/ui/n4/screens/N4AgentVoiceInput.kt`、`android/app/src/main/java/top/syngnat/deskpeer/core/session/AgentCockpitModels.kt`、`android/app/src/test/java/top/syngnat/deskpeer/core/session/AgentSessionControllerTest.kt`、`ios/DeskPeerCore/Sources/DeskPeerCore/AgentCockpitHelpers.swift`、`ios/DeskPeerApp/UI/N4/Screens/N4AgentVoiceDictation.swift`、`ios/DeskPeerCore/Sources/DeskPeerCoreVerify/main.swift`。
- **Seen**：1×（2026-12-14）
- **正确做法**：凡 Android 11+ 使用隐式 `Intent` 探测或绑定系统服务必配 `<queries>`，iOS 音频采集必先同时申请录音与语音识别双权限；移动端符号触发菜单必须兼容中文全角标点并提供一键触发芯片。

### L-157 远程 Agent 机主默认免授权展开工作区必须缓存发现结果以防策略热路径卡顿，且三端原生 Markdown 须兼容 AI 常见全角标点后空格闭合加粗

- **规则**：
  1. **机主默认开放 + 发现工作区缓存 + 访客保持 fail-closed**：`internal/agentcli/policy.go`（`PolicyVersion = 2`）默认对可信同账号机主开启远程 Agent CLI（并自动平滑升级旧 v1 未开启文件），通过 `ExpandOwnerPolicyForHome()` 动态展开 `$HOME` 与本机已发现工作区，同时必须保持 `AllowExternalGuest: false` 且仅在 `s.canManageAgentRoots()` 为真时才展开；`cmd/deskpeer-agent` 中 `loadEffectiveAgentPolicy()` 在策略热路径（如 PTY resize、mid-session revocation 检查）会被高频调用，必须对 `DiscoverNativeWorkspaces` 结果做 TTL 缓存（30s，在 `forceRefresh` 与 `add_root` 时失效），严禁每次策略校验都同步全量扫描 `~/.codex/state_<N>.sqlite` 与 `~/.gemini/`。
  2. **三端原生 GFM Markdown 渲染（零 WebView）**：Desktop（MyGo `uibridge/agent_markdown*.go` + `ui_n4/session/agent_markdown.go` + `session_agent_markdown_12t.go`）、Android（Compose `AgentMarkdownParser.kt` + `N4AgentMarkdownView.kt`）与 iOS（SwiftUI `AgentMarkdownParser.swift` + `N4AgentMarkdownView.swift`）解析行内 `**...**` 时必须支持：加粗内嵌套行内代码（``**方案 A `log`） **``）、全角标点后紧跟空格再闭合 `**`（真实 LLM 高频输出形态）、中文紧邻加粗，同时保留 `snake_case_name` 不误判为斜体。
- **原因**：2026-12-14 实现机主默认开放远程 Agent CLI 期间，`TestAgentMidSessionPerAgentAndPerRootRevocation` 因每次 `evaluateAgentPolicyStillAllowed` 同步重扫真实 `~/.codex` SQLite 超时 9.14s；同时用户截图显示 AI 回复包含 ``1. **方案 A（推荐，保持统一格式 `YYYY-MM-DD_HH-MM-SS-startup.log`） **``，传统严格 CommonMark 闭合规则会把带尾随空格的 `**` 留成原始星号。
- **证据**：`internal/agentcli/policy.go`、`cmd/deskpeer-agent/agent_cli_session.go`（30s `agentWorkspaces` 缓存）、`cmd/deskpeer-agent/agent_cli_hardening_test.go`、`cmd/deskpeer/uibridge/agent_markdown_test.go`、`android/app/src/test/java/top/syngnat/deskpeer/core/session/AgentMarkdownParserTest.kt`、`ios/DeskPeerCore/Sources/DeskPeerCoreVerify/main.swift`。
- **Seen**：1×（2026-12-14）
- **正确做法**：策略热路径绝不直接触发磁盘/SQLite 发现扫描；所有跨端 Markdown 解析器用同一组真实 AI 输出样本在 Go / Kotlin / Swift 三端跑通回归单测。

### L-158 macOS `.icns` 必须按 Apple HIG 824/1024 独立留白并与 Windows 满幅 `resources/icon.png` 分离

- **规则**：
  1. `resources/icon.png`（1024×1024 满幅圆角图）继续服务 Windows 任务栏/安装包图标、Linux 桌面图标、系统托盘与更新弹窗，由 `TestDesktopAppIconFullBleed` 锁定不得缩小留白。
  2. macOS `.app` 与 DMG 图标必须通过 `mygo.json` 的 `"macos": { "icon": "packaging/macos/AppIcon.icns" }` 提供独立的 Apple Big Sur+ HIG 规范 `.icns`：在 `1024×1024` 透明画布中居中放置 `824×824` 图标本体（四边各留 `100px` 透明边距 + 轻柔底部投影），并放在 `resources/` 之外避免打进 Windows/Linux 安装包。
  3. 必须在 `internal/repoguard/icon_test.go`（`TestMacOSAppIconHIGPadding`）自动校验 `mygo.json` 的 `macos.icon` 路径、`.icns` `ic10` 块的透明外边距与 `810..840px` 居中本体尺寸。
- **原因**：2026-12-14 用户反馈并附实机 Dock 截图：未开启 macOS Dock 放大效果时，DeskPeer 图标比相邻的微信企业版、Telegram、飞书、Docker 等原生应用明显大一圈（上下顶出 Dock 齐平线）。根因是 `mygo build` 默认从满幅 `resources/icon.png` 直接转 `.icns`（0px 内缩），导致 macOS Dock 图标线性放大 `1024/824 ≈ 1.24×`（面积大 ~54%）。
- **证据**：2026-12-14 用户实机 macOS Dock 对比截图、`packaging/macos/AppIcon.icns`（经 `iconutil -c icns` 生成全套 10 尺寸、`ic10` 实测 `x=[100,923] w=824, y=[100,923] h=824`，与 `/Applications/Visual Studio Code.app/Contents/Resources/Code.icns` 逐像素对齐）、`mygo.json`、`internal/repoguard/icon_test.go`（`TestDesktopAppIconFullBleed` + `TestMacOSAppIconHIGPadding`）。
- **Seen**：1×（2026-12-14）
- **正确做法**：跨平台应用图标禁止用同一张满幅 PNG 同时喂给 Windows 任务栏与 macOS Dock；Windows/Linux 用满幅 `resources/icon.png`，macOS 用 `packaging/macos/AppIcon.icns` 独立遵循 Apple HIG 824/1024 网格并用 repoguard 锁定双向契约。

### L-159 远程 Agent 历史还原须对齐工具展开态与 `transcript_full.jsonl`、支持裸文件名解析，并严禁续接提示词覆盖原会话标题

- **规则**：
  1. **工具步骤展开一致性与 Antigravity 转录清洁**：Desktop（N4 `agent_blocks.go` / 12T `session_agent_view.go`）中工具行的展开箭头（`>`）必须严格等价于 `strings.TrimSpace(tc.Output) != ""`，严禁按摘要字符数阈值（如 `len > 64`）制造无输出的伪展开项；Antigravity `transcript.jsonl` 的 `tool_calls[].args` 字符串含嵌套 JSON 转义引号（`"\"d:\\\\Work\\\\...\""`）且含内部状态工具 `update_focus`/`update_steps`，须在主机端 `history_transcript.go` 与控制端 `uibridge` 双向解引号并过滤内部元工具（同时保持 `pendingToolIdx` 与 `GENERIC` 输出行一一对齐）；遇到 `truncated_fields` 含 `"content"` 或 `<truncated N bytes>` 时从同目录 `transcript_full.jsonl` 按 `step_index` 回填完整正文，避免把 Markdown 文件链接拦腰截断出伪片段（如 `or.tsx`）。
  2. **跨版本可打开的文件引用芯片**：Desktop（`uibridge/agent_file_refs.go`）、Android（`AgentCockpitModels.kt`）与 iOS（`AgentCockpitHelpers.swift`）提取文件芯片时须优先解析 Markdown `[label](file:///...#L10-L20)` 真实路径并相对化到 `cwd`、结合 `msg.Tools` 路径表补全裸文件名并剔除 `<truncated N bytes>` 残片；控制端 `openAgentFilePreview` 在遇旧版主机（如 `v0.1.24`）对裸文件名返回 `file_not_found` 时，自动经 `AgentMsgSearchFiles` 精确匹配 basename 并重试 `AgentMsgReadFile`；主机端 `ReadWorkspaceFilePreview` 亦在 `ErrFileNotFound` 且为裸文件名时于 `realCwd` 内有界检索并经 `ResolveWorkspaceFile` 二次校验符号链接/重解析点边界。
  3. **续接既有会话严禁覆盖原标题**：`cmd/deskpeer-agent`（`agent_cli_session.go` / `agent_cli_cockpit_tasks.go`）在 `msg.ConversationID != ""` 续接既有会话时，调 `RecordHistory` 必须传空 `Title`；`internal/agentcli/native_agy.go` 与 `native_workspaces.go` 对跨 `antigravity-cli`/`antigravity` 双库去重的同一会话必须保留显式 `title`（不被 `preview`-only 的较新 CLI 记录覆盖），`history.go` 合并 DeskPeer 与原生会话时亦优先保留原生真实标题。
- **原因**：2026-12-14 用户在 macOS 新版客户端连接 `v0.1.24` Windows 主机实测 AGY 交互布局时连续发现三项真实缺陷：（1）部分工具步骤带 `>` 且展开无输出、部分不带 `>`，源于 `len([]rune(detail)) > 64` 阈值与旧主机无 `Output`；（2）消息底部所有文件芯片点击均报「工作区中未找到该文件。」且出现 `or.tsx` 伪芯片，源于旧正则仅截取裸文件名未解析 Markdown `file://` 链接且 `transcript.jsonl` 截断了长回复；（3）续接「GoNavi 代理与延迟测试异常」发一句「CI 好了吗」后，左侧标题被覆盖成「CI 好了吗」。
- **证据**：2026-12-14 用户实机三组截图、`cmd/deskpeer/uibridge/agent_file_refs.go`、`cmd/deskpeer/session_agent_cockpit.go`、`internal/agentcli/history_transcript.go`、`internal/agentcli/workspace_files.go`、`internal/agentcli/native_agy.go`、`internal/agentcli/history.go` 及回归测试：`TestAgentCockpitHelpersAndMenus`、`TestAgentFilePreviewBareBasenameAutoResolvesViaSearchFilesOnLegacyHost`、`TestLoadConversationTranscriptRestoresToolOutputs`、`TestReadWorkspaceFilePreviewResolvesBareBasenameInsideWorkspace`、`TestResumedAgySessionPreservesOriginalTitleOverFollowUpPromptAndPreview`。
- **Seen**：1×（2026-12-14）
- **正确做法**：凡跨端渲染远程 Agent 历史，必须同时覆盖新旧主机的兼容降级（如旧主机无 `Output`、旧主机未升级裸文件名读取）、严格按真实数据驱动展开态，并让所有元数据归并遵循“显式标题 > 回退摘要 > 续接追问”的优先级。

### L-160 Windows 控制 macOS AV1 0 FPS / 关弹窗即掉帧且模糊的五重联动根因（发送队列序号断层 × 解码队列溢出 × D3D11VA 共享设备争用与 `1920x1088` 裁切 × 宿主 RTCP 冷却绕过 × 接收端 AV1 恢复与遮挡竞态）

- **规则**：
  1. **RTP 线上序号必须在真正 `WriteRTP` 前单调分配，严禁因 `rtpSendQueue` 取消丢包或 TURN `ResetVideoWirePacer` 产生序号缺口**：`cmd/deskpeer-agent/video_rtp_common.go` 跨重启复用 `Packetizer` 时，旧实现于入队前就预分配了 RTP `SequenceNumber`，`procCtx` 取消时 `runPooledPacerLoop` 丢弃未发批次会导致重启首包产生十余个序号空洞并触发接收端 150–400ms 重排超时；必须在 `writePooledFrameWithBlockHookAndSeq` 中 `p.sleep` 成功且 `ctx.Err()==nil` 后、调用 `write(rtpPkt)` 之前原地写入每编码器单调 `wireSeq.next(codec)`（同步令 `onBlock` FEC 读取精确的线上 `blockBaseSeq`），且 TURN `videoWirePacerInterceptor` 遇 `errVideoWirePacerReset` 时须放行已获序号的非重传主包。接收端 `nativeDecodeQueueCap` 须提升至 `60`（对齐 `videoIVFFrameQueueCap`），确保 150–400ms 停滞重排突发不会在第 9 帧溢出触发 `errRecoverableFrameDrop` → `requestKeyframeReset` → PLI 风暴。
  2. **Windows D3D11VA 与 `windowsPresenter` 必须通过 OS 线程绑定的 `IMFDXGIDeviceManager` 互斥锁 + 3D Pixel Shader 解耦，且 `WS_CHILD` 交换链禁用 tearing 与未等待 waitable 对象**：`internal/media/decoder_d3d11va_windows.go` 与 `mf_helpers_windows.go` 通过 `mfDXGIDeviceGuard`（`lockMu` 串行化 + `runtime.LockOSThread`/`UnlockOSThread` 钉住 OS 线程以匹配 Win32 `CRITICAL_SECTION` 语义 + `OpenDeviceHandle`/`LockDevice`/`UnlockDevice`/`CloseDeviceHandle`，且 `MF_E_DXGI_NEW_VIDEO_DEVICE` 关闭旧句柄后必将本地 `hDev` 置 0 避免重试已关闭句柄）保护共享 MF DXGI 设备，并通过 `media.DXGIDeviceLockerRetainer` 让 `windowsPresenter` 在接管解码设备期间对 `SetViewport`（`Flush`+`ResizeBuffers`）、零拷贝渲染（`defer unlockDev()` 防 panic 泄漏）、CPU 回退上传、`PresentBGRA`、`Close`（释放锁后再执行跨线程 `childWin.Close()`）与 `rebindToDeviceLocked`（分阶段分别加锁新/旧设备且永不同时持有两把设备锁）全链路加锁；`windowsPresenter` 对 NV12/BGRA 优先走 `d3dcompiler_47.dll` 编译的 D3D11 3D 16-tap Catmull-Rom + anti-ringing CAS 着色器（`presenter_d3d11_shader_windows.go`，`d3d11BlendDesc` 显式填 `D3D11_DEFAULT` 枚举，NV12 解码与上传纹理优先 `0x28` `RENDER_TARGET|SHADER_RESOURCE` 避免逐帧 `CopySubresourceRegion`，消除与 MF 解码器的 `ID3D11VideoContext` 争用并对齐 macOS Metal / MyGo 清晰度，编译/回退错误必须落日志；`VideoProcessorBlt` 回退同步关闭 `VideoProcessorSetStreamAutoProcessingMode(FALSE)` `vtbl[37]` 并传递 `ColorMetadataSurface` 色彩元数据）；`WS_CHILD` 交换链使用 `BufferCount=3`、`FlipDiscard`、`Flags=0`（不传 `ALLOW_TEARING` 或未等待的 `FRAME_LATENCY_WAITABLE_OBJECT`），`ResizeBuffers` 传 `0` 保留缓冲数；UI 侧 `nativeStageDrawHook` 用 `pinPresentedFrame`/`unpinPresentedFrame` + `keepBuffer` 保护 MyGo `cs.bitmap` 切片别名安全（`SetVisible(false)` 亦须在 `b.mu.Unlock()` 之后调用），仅在 `SetViewport` 返回 `nil` 后才缓存 `lastVP` 并在 `vpApplied` 时立即重绘防止静态桌面黑屏。
  3. **D3D11VA AV1 `1920x1088` 必须按显示光圈裁切至 `1920x1080` 且 NV12 UV 偏移与奇数宽步长均安全**：`selectOutputType` 必须在 `SetOutputType` 后优先查 `IMFTransform::GetOutputCurrentType`（`vtbl[18]`，回退 `mt`）读取 `MF_MT_MINIMUM_DISPLAY_APERTURE` → `MF_MT_GEOMETRIC_APERTURE` → `MF_MT_FRAME_SIZE`（`resolveMFDisplayAperture` 兼容 16/32/64px 宏块/超块对齐）及 `MF_MT_YUV_MATRIX`/`MF_MT_VIDEO_NOMINAL_RANGE`，令 `d3d11DecodedSurface.Size()` 与 `CPUPlanes()` 返回真实可见尺寸（NV12 回读 UV 偏移严格用 `texH*pitch` 且 UV 步长强制取偶 `2*((visW+1)/2)` 防止奇数可见宽触发 MyGo `Bitmap.UpdateYUV` panic），且 3D 着色器用 `UVRect` + `VisMaxTexel` 夹紧防止 16-tap 采样越界读入 `1080..1087` 填充行。宿主 `libsvtav1` 在低码率（`≤ 4 Mbps`）保留 `scm=2`，自动降档先走 `balanced-scm`（`preset 8, scm=2, tile-columns=2`，保持 `< preset 9` 令 SVT-AV1 v4.3.0 真正保留屏幕内容工具且不误触 Auto 切 VP9，线上 `ControlVideoStatus` 规范化为 `balanced`）再降 `scm=0`。
  4. **宿主 RTCP 必须守住 20s 软件关键帧冷却、停止地板码率空转应用、保留浮点丢包率并节制 WAN 启动突发**：`cmd/deskpeer-agent/video_rtcp.go` 中 `skipSoftwareRestart` 不得无条件调用 `armKeyframeRescue()`，仅在 `scaleChanged` 时排程 `scheduleSoftwareBitrateApply`；`wasPending && !nativeActive` 与 `armKeyframeRescue()` 触发回调双侧均须校验 `rtcpSoftwareKeyframeRestartCooldown` 防止 6.2s 无限重启循环或竞态二次重启；保留浮点 `lastLossRate = float64(fractionLost)/256.0` 使 `0.4%–0.8%` 丢包对 `currentPacketLossRate()` / 小 P 帧 FEC 可见，在 `fractionLost >= 2`、活跃 PLI 突发或连续 PLI 风暴期间阻断 ABR 升码率（对无风暴的孤立单包 `fractionLost == 1` 缓降 `lowLossStreak` 而非清零，防止公网常驻底码率）；`srflx`/`prflx` WAN 直连通过 `newRTPStreamPacerForTransport` 节制启动与高码率突发（≤32–37 Mbps 而非 50–75 Mbps），`runPooledPacerLoopWithWriter` 每批动态同步 `wanDirectTransport` 且 `updateStreamPacerRate` 保留 `p.wanDirect`。
  5. **接收端 AV1 原生硬件恢复须校验 `OBU_SEQUENCE_HEADER`、修复单批状态回弹与 N4/12T 先隐藏后同步**：仅原生硬件 `runVideoRTPIngestStream` 启用 `requireAV1SeqHeaderOnRecovery` 拒绝无序列头的 Packet-2 残缺 `OBU_FRAME`（软件 FFmpeg `libdav1d` 保持允许帧头恢复），且 `IsKeyframe` 均要求完整参数集/序列头；`syncVideoWaitingKeyframe` 随 `waitEpoch` 重置 `videoWaitingKeyframeSince`（解码器停止时清零 epoch/reason）避免 `true→false→true` 单批回弹伪报 `stalled (last decoded frame 200ms ago)`；`telemetryLoop` 写入 `0 fps` 时置位 `statusStallOverwritten` 让 `videoDisplayLoop` 恢复时清 `lastStatus` 并 `markUIStateDirty`；N4 与 12T 统一通过 `handleOccludedPresenterBeforeHide()` 先 `refreshOccludedUIPart()` + `syncPresentedSurfaceToBitmap()` 再 `hideNativePresenter()`；`tryPresentNativeFastPath` 记录直通管线耗时，诊断报告输出 `Decoder`/`Direct Display`/`Waiting Keyframe`/`Presenter Stats`，并修正抽屉文案不再误称「诊断抽屉遮挡视频舞台」。
- **原因**：2026-12-14 用户实机诊断报告显示 Windows 控制 macOS（`macmini.local`，P2P Direct `srflx <-> srflx`，AV1 `1920x1088 @ 60 fps`，Display Scale `105%`）出现「关闭显示弹窗即 0 FPS 且画质模糊，打开显示弹窗后 FPS 恢复 35/62 且画质变清晰」。全链路取证证实五个根因互为放大器：重启丢弃 `rtpSendQueue` 制造序号断层触发重排突发撑爆 `nativeDecodeQueueCap=8`；关闭弹窗切回 `windowsPresenter` 引发与 `d3d11VADecoder` 的无锁 DXGI/`ID3D11VideoContext` 争用、未等待 waitable+tearing 交换链卡顿、UI 线程长持 `videoPresent.mu`、未裁切 `1920x1088` 与 `VideoProcessorBlt` 柔化（而打开弹窗退回 MyGo 16-tap Catmull-Rom+CAS 着色器故瞬间变清晰）；宿主双路径绕过 20s 冷却并在 `0.1%–0.8%` 丢包截断为 0 下反复重启与升码率把码率砸到 1.8–2.4 Mbps。
- **证据**：2026-12-14 两组 Windows→macOS 诊断报告、`cmd/deskpeer-agent/{video_rtp_common,video_rtcp,video_pacing,video_policy,video_encoder_speed,video_control}.go`、`internal/media/{interfaces,mf_policy,mf_helpers_windows,decoder_d3d11va_windows}.go`、`internal/display/{presenter,presenter_windows,presenter_d3d11_windows,presenter_com_windows,presenter_d3d11_shader_policy,presenter_d3d11_shader_windows}.go`、`cmd/deskpeer/{video_native_decoder,session_video_rtp,session_video_stats,video_presenter_bridge,ui_bridge_session,session_controller,session_diagnostics,i18n}.go`，及全套回归测试：`cmd/deskpeer-agent/video_r1_r4_regression_test.go`、`internal/media/mf_aperture_and_lock_test.go`、`internal/display/presenter_windows_r2_r3_test.go`、`cmd/deskpeer/session_r1_r2_r3_r5_regression_test.go`。
- **Seen**：1×（2026-12-14）
- **正确做法**：媒体管线变更必须把发送端序号连续性、接收端重排突发与解码队列容量、GPU 共享设备锁与着色器显示光圈裁切、RTCP 冷却/浮点丢包/FEC/Pacing 闭环及诊断可观测性作为一个整体系统联合验证，严禁单点打补丁导致回退路径与直通路径表现分裂。

### L-161 原生硬件编码循环绝不能向编码器提交重复或 Unix 纪元时间戳，且 Windows 异步 MFT 必须处理预发 `pendingNeedInput` 超时、设 `QualityVsSpeed=0` 并缓存未变重复帧的 CPU 上传

- **规则**：
  1. **原生采集循环必须包装 0 基准单调 PTS、清除重复帧过期 `DirtyRects` 并附带内容版本令牌**：`cmd/deskpeer-agent/video_native_pipeline.go` 的 `runNativeEncodeLoop` 不得把同一个 `lastSurf` 原样重复提交给 `enc.Encode`；每次提交必须通过 `pacedFrameSurface` 生成严格递增的 0 基准帧时间戳（`emitFrameIdx * time.Second / nominalFPS`，仅在 `Encode` 成功后递增以兼容首帧 `SwitchToCPU`）、在 `isRepeat == true` 时令 `DirtyRects()` 返回 `nil`（防止 NVENC QP-delta ROI 图被旧脏区永久偏置），并实现 `media.ContentIdentitySurface` 随新采集帧递增 `ContentID()`、在重复帧保持不变。
  2. **三端原生编码器须各自防御性规范化 PTS，Windows MFT 必须使用 0 基准 100ns 样本时间并设实时速度预设**：`mftD3D11Encoder` 须以 `mfEncoderSampleTime100ns(e.frameIdx, e.cfg.FPS)` / `mfEncoderSampleDuration100ns(e.cfg.FPS)` 写入 `IMFSample::SetSampleTime` / `SetSampleDuration`（与 `MF_MT_FRAME_RATE` 严格一致，避免硬件 MFT 遇重复或 57 年 Unix 纪元时间戳静默丢帧或压垮 CBR），并在 `LowLatency` 下设置 `CODECAPI_AVEncCommonQualityVsSpeed = 0`（`{98332df8-03cd-476b-89fa-3f9e442dec9f}`）；`nvencEncoder`（含 `InputDuration`）与 `darwinVTEncoder` 同步接入 `monotonicEncoderPTS` 兜底。
  3. **Windows 异步 MFT `waitHaveOutput` 必须尊重入口已有的 `pendingNeedInput > 0` 并限制稳态等待上限**：`internal/media/mf_async_windows.go` 的 `waitHaveOutput` 必须通过 `mfAsyncHaveOutputWaitTimeout(timeout, d.pendingNeedInput)` 在已有预发输入令牌时将超时封顶到 `mfAsyncPendingNeedInputWait`（6ms），且 `mftD3D11Encoder` 在首帧输出后通过 `mfEncoderOutputWaitTimeout` 将稳态等待由 50ms 缩至 `[12ms, 25ms]` 区间，避免异步 MFT 缓冲或跳帧时每帧白等 50ms 把 60 FPS 砸到 13 FPS。
  4. **Windows 跨 GPU CPU 上传桥与 1:1 像素转换必须避免重复拷贝与逐像素除法**：`d3d11CPUUploader` 对 `ContentIdentitySurface` 命中相同非零 `ContentID()` 的重复帧直接复用 `lastTex`（零 PCIe 上传），NV12 staging 双缓冲避免 CPU `Map(WRITE)` 阻塞，NVENC 上传环提升至 `ringSize: 3`；`cmd/deskpeer-agent/video_pixel_convert.go` 为 `srcW == dstW && srcH == dstH` 提供零除法、2×2 分块与 4–8 线程并行的 `bgraToNV12ExactRows` / `bgraToAYUVExactRows`。
- **原因**：2026-12-15 用户以 macOS 控制 Windows（`DESKTOP-P68O8P6`，P2P Direct，RTT `15.9ms`、Jitter `0.50ms`、Loss `0.00%`，`HEVC 2560x1440 @ 60 fps`，macOS `VIDEOTOOLBOX` + `metal-cametallayer` 全零拷贝且 `Frame→Display` 仅 `2.0/5ms`）实测不再 0 FPS，但帧率稳定在极低的 `13 / 13 fps`（`0.49 Mbps`）。端到端审计排除网络与 macOS 控制端后，定位到宿主原生编码管线四重叠加问题：（1）重复帧原样复用 `lastSurf` 导致提交完全相同的 ~57 年 Unix 纪元时间戳，Windows 硬件 MFT 丢弃重复时间戳样本；（2）`mfAsyncDriver.waitHaveOutput` 未检查入口已有的 `d.pendingNeedInput > 0`，触发单帧 50ms 超时（`1000/(50+16.67+10) ≈ 13 fps`）；（3）MFT 缺失 `CODECAPI_AVEncCommonQualityVsSpeed=0`；（4）Optimus 双显卡 CPU 回退每帧重复经单环单 staging 上传 5.5–14.7 MB 且 1:1 `2560x1440` BGRA→NV12 逐像素做 740 万次整数除法。
- **证据**：2026-12-15 macOS→Windows `v0.1.26` 诊断报告、`cmd/deskpeer-agent/video_native_pipeline.go`、`cmd/deskpeer-agent/video_pixel_convert.go`、`internal/media/{interfaces,mf_policy,mf_helpers_windows,mf_async_windows,encoder_d3d11_mft_windows,encoder_nvenc_windows,com_windows,darwin_vt}.go`，及回归测试：`cmd/deskpeer-agent/video_native_cadence_test.go`（旧代码实测 `FAIL: droppedDup=13 of 14, sent=1` → 修复后 `PASS`）、`cmd/deskpeer-agent/video_pixel_convert_test.go`、`internal/media/encoder_cadence_test.go`、`internal/media/encoder_cadence_darwin_test.go`（实测 macOS VideoToolbox HEVC 硬件编码重复纪元 PTS 12/12 输出且单调 0 基准）。
- **Seen**：1×（2026-12-15）
- **正确做法**：凡面向硬件编码器的原生采集/重复帧保活循环，必须把「0 基准单调时间戳」「重复帧清除脏区」「不可变内容 ID 缓存」「异步事件队列预发令牌上限」作为固定契约并配跨平台单测 + 目标平台交叉编译校验。

### L-162 Windows 共享 `ID3D11Device` 零拷贝采集严禁与 `NVENC`/`MFT` 并发跑在阻塞 `AcquireNextFrame` 异步协程中，显式 2K/4K AV1 选择须放行且宿主编码遥测须进入诊断报告

- **规则**：
  1. **共享 GPU 设备句柄（`src.DeviceHandle() != 0`）的原生采集与编码必须单协程严格串行执行，禁止在后台协程里以 `AcquireNextFrame(21ms)` 空转争抢 `ID3D11Multithread` 设备锁**：Windows `D3D11CaptureStream` 与 `nvenc-d3d11`/`mft-d3d11` 共享同一个 `SetMultithreadProtected(TRUE)` 的 `ID3D11Device`。旧 `runNativeEncodeLoop` 的异步 `capDone` 仅在 `surf != nil` 时休眠 `capMinInterval`（12.5ms），静态桌面下 `AcquireNextFrame(21)` 超时返回 `nil` 后微秒内立刻重入，99.99% 时间霸占 DXGI/D3D11 设备临界区，把编码协程里的 `NvEncMapInputResource`/`NvEncEncodePicture`/`NvEncUnmapInputResource` 每次阻塞在 21ms 之后，硬生生将 60 FPS 静态桌面压到 ~11 FPS（而连续拖拽时因每次返回新帧触发 12.5ms 休眠腾出设备锁，FPS 瞬间飙回 60 FPS）。修复通过 `cmd/deskpeer-agent/video_native_loop_serialized.go` 在 `shouldSerializeNativeCaptureAndEncode(src)` 为真时严格串行调度：动态期先 `waitUntilReady` 再采集（240Hz 屏每 60fps 槽仅 1 次 `VideoProcessorBlt`），静态期用精确剩余预算调用 `ReadSurface(remMs)`（按键/鼠移即时唤醒，到期返回后设备锁 100% 空闲再 `enc.Encode`，并对隐光标抑制空帧限制每槽最多 2 次重试防 4000Hz 鼠标空转）；若 Optimus 跨卡在首帧触发 `SwitchToCPU()` 使 `DeviceHandle() == 0`，再无缝移交 2 阶段异步流水线 `runNativeEncodeLoopPipelined`。
  2. **显式用户选择的 2K/4K AV1 必须放行，仅 `Auto` 模式继续硬件优先**：`cmd/deskpeer-agent/video_policy.go` 的 `resolveRequestedVideoCodec` 不得再将用户显式请求的 `AV1` 在 >1080p60 时强行改写回 `HEVC`/`H.264`；`autoVideoCodecForHost` 继续保持 `Auto` 模式下对硬件 HEVC/H.264 的优先策略，显式 2K/4K AV1 交由已有 `autoEncoderSpeedForChroma` / `svtAV1PresetForSpeedAndFPS`（2K60 preset 11 / 4K60 preset 12，`tile-columns=2`）执行。
  3. **宿主侧采集/编码遥测必须经可选控制消息 `video.stats`（`HostVideoStats`）直达 `Session Diagnostics`**：通过轻量 `ControlVideoStats`（不复用会触发解码器重建的 `ControlVideoStatus`，并在 Go / Android / iOS 三端补齐 `omitempty` 协议模型与反序列化单测）每 2 秒上报 `encoder`、`capture`、`serialized`、实际 `encode_fps`/`capture_fps`/`repeat_fps`、`empty_packets`、`encode_mean_ms`/`encode_p95_ms` 与目标码率，并同步写入宿主日志，避免今后再次无宿主数据盲猜。
- **原因**：2026-12-15 用户升级 `v0.1.27` 后在 macOS 控制 `DESKTOP-P68O8P6`（Windows，RTX 3060 Laptop GPU 直连 `2560x1440 @ 240Hz`，AC 供电）实测 HEVC 与 H.264 静态/日常桌面仍仅 `11 / 11 fps`，而「持续快速拖动窗口 FPS 直接涨到 60 FPS 且很稳定」，同机 VP9/VP8 也达 `56.7 fps`，同时手动在 2K 切 AV1 反复被弹回 HEVC。实机抓包 `nvidia-smi` 显示 `deskpeer-agent` NVENC 利用率仅 `14–28%`、`service-agent.log` 确认运行 `nvenc-d3d11` 零拷贝无报错，精准锁定共享 `ID3D11Device` 上 `AcquireNextFrame(21ms)` 与 `Encode()` 锁竞争根因。
- **证据**：2026-12-15 `DESKTOP-P68O8P6` `service-agent.log` + `nvidia-smi pmon` + 拖拽 60 FPS 对比实证、`cmd/deskpeer-agent/video_native_loop_serialized.go`、`cmd/deskpeer-agent/video_native_pipeline.go`、`cmd/deskpeer-agent/video_host_stats.go`、`cmd/deskpeer-agent/video_policy.go`、`cmd/deskpeer/session_host_stats.go`、`internal/protocol/datachannel.go`、Android/iOS `ProtocolModels`，及可证伪回归测试：`TestRunNativeEncodeLoopSharedD3D11DeviceDoesNotContendOnStaticDesktop`（旧代码实测 `9 concurrent overlaps / 25.0 fps FAIL` → 修复后 `0 overlaps / 60.0 fps PASS`）、`TestRunNativeEncodeLoopSharedD3D11Active240HzDecimatesAndHolds60FPS`（`60.0 fps / 21 reads / 0 overlaps`）、`TestExplicitAV1RequestHonoredAt2KAnd4K`（旧代码实测 `= hevc, want av1 FAIL` → 修复后 `PASS`）。
- **Seen**：1×（2026-12-15）
- **正确做法**：排查跨端性能掉帧必先采集被控端实机日志与 GPU 指标，禁止凭推测发版；任何与 GPU 硬件编码器共享同一 `ID3D11Device` 的阻塞式采集接口必须与 `Encode()` 严格串行，并把宿主编码器实测 FPS 与耗时暴露到 `Session Diagnostics`。

### L-163 macOS Apple Silicon (M3/M4+) AV1 必须接入原生 VideoToolbox 零拷贝直通（`av1C`），2K/4K 软编 `libsvtav1` 须调优 preset/tile/码率上限并暴露管道丢帧遥测

- **规则**：
  1. **macOS 原生 VideoToolbox 解码器必须支持硬件 AV1（`kCMVideoCodecType_AV1` + `av1C` `CMVideoFormatDescription`）以启用 `metal-cametallayer` 零拷贝直通**：`internal/media/darwin_vt_decode_cgo.m` 原先直接对 `DESKPEER_VT_CODEC_AV1` 返回 `kVTCouldNotFindVideoDecoderErr`，导致 M3/M4 Apple Silicon 虽具备原生 AV1 硬件解码单元，AV1 仍被迫退回 FFmpeg `-hwaccel videotoolbox` 子进程 + `hwdownload`（2K60 下 332 MB/s GPU→CPU 拷出）+ stdout 管道 + MyGo UI 主线程每帧 `4096×2304` 重绘（`Direct Display: inactive`，实时管道延迟 `mean=10.5ms / p95=14.6ms / max=96.7ms`，用户侧 `Frame→Display` 恶化到 `7.9/21ms`）。修复新增纯 Go `internal/media/av1_obu.go`（解析 `OBU_SEQUENCE_HEADER` 构造 ISO BMFF `av1C` 及零分配 OBU 规范化），在 `darwin_vt_decode_cgo.m` 通过 `VTIsHardwareDecodeSupported(kCMVideoCodecType_AV1)` 检测硬件能力（Intel/M1/M2 自动回退 FFmpeg `libdav1d`）并用 `CMVideoFormatDescriptionCreate` + `RequireHardwareAcceleratedVideoDecoder` 产出零拷贝 `IOSurface` NV12（实测 M4 `2560x1440` SVT-AV1 解码仅 `mean=1.07ms / p95=1.58ms / max=3.24ms`）。
  2. **2K/4K CPU `libsvtav1` 必须收紧 CBR 上限、启用 4×4=16 并行 tile 并在 x86_64 笔记本直接以 `fast`（`preset 12`）起步**：`videoQualityCeilingBpsForEncoder` 对 `libsvtav1` 超过 1080p 收敛至 `24 Mbps`（1440p60）/ `36 Mbps`（4K60，按 FPS 线性缩放，保留 1080p60 `24.88 Mbps` 不变），避免 44.2–99.5 Mbps CBR 在拖拽/弹窗时产生 350 KB 巨帧与重熵编码；`svtAV1ParamsForDimensions` 在 Motion/Gaming 模式 `width >= 2048` 启用 `tile-columns=2:tile-rows=2`（16 tile）；`resolveSVTAV1AutoSpeedForHost` 在 x86_64（`arch != "arm64"`）且 `> 1080p60` 时默认以 `fast`（`preset 12`）起步，消除 2–4 秒弹窗/拖拽期间 `preset 11` 掉帧到 ~37 FPS 又快于 9s 降档窗口的问题。
  3. **FFmpeg 宿主 `video.stats` 遥测须携带编码档位与 `pipe_dropped`**：在 `protocol.HostVideoStats`（Go / Android / iOS 三端 `omitempty` 对齐）新增 `pipe_dropped` 字段，FFmpeg 路径在 `video_rtp_common.go` 上报 `encoder/speed`（如 `libsvtav1/fast`）及 `asyncRawPipeWriter.DroppedFrames()` 窗口增量，在 `Session Diagnostics` 显示 `pipeDrop N`。
- **原因**：2026-12-15 用户升级 `v0.1.28` 后反馈「HEVC/H.264/VP9/VP8 全部正常，但只要切到 AV1 打开弹窗或拖拽窗口就会掉帧变卡」，实机诊断显示 `DESKTOP-P68O8P6`（Windows，RTX 3060 无硬件 AV1 编码器）以 `libsvtav1 (dxgi)` 44.2 Mbps 目标推送 `2560x1440 @ 60 fps`，而 Apple M4 Mac 控制端落在 `VIDEOTOOLBOX` FFmpeg 子进程回退路径（`Direct Display: inactive`），接收帧率跌至 `37 / 37 fps`、`Frame→Display: 7.9 / 21 ms`。
- **证据**：2026-12-15 `v0.1.28` AV1-only 诊断报告、M4 实机 2560×1440 60fps FFmpeg VT 管道基准（`mean=10.5ms / max=96.7ms`）对比原生 VideoToolbox AV1 实测（`mean=1.07ms / p95=1.58ms / max=3.24ms`，`IOSurface != 0`）、`internal/media/{av1_obu,av1_obu_test,darwin_vt_cgo.h,darwin_vt_decode_cgo.m,darwin_vt_decode,darwin_av1_decode_test}.go`、`cmd/deskpeer-agent/{video_policy,video_encoder_speed,video_rtp_common}.go`、`cmd/deskpeer/{session_host_stats,video_native_decoder_test}.go`、`internal/protocol/datachannel.go`、Android/iOS `ProtocolModels`。
- **Seen**：1×（2026-12-15）
- **正确做法**：凡支持硬件解码的编解码器（H.264/HEVC/AV1）在有原生 GPU API 的平台上都必须打通零拷贝 `DecodedSurface` + `Direct Display`，避免退回 FFmpeg `hwdownload` + UI 主线程 4K 重绘；同时对高分辨率 CPU 软编要匹配并发 tile、合理 CBR 天花板与低延迟起始 preset。

### L-164 Windows FFmpeg 原始管道严禁在 2K/4K 高刷下传输 BGRA 走 CPU `swscale`，须改用 D3D11 GPU `BGRA→NV12`（`dxgi-nv12`）、16 MiB 管道缓冲并在 2K90+/4K60+ SVT-AV1 启用 `preset 13`

- **规则**：
  1. **Windows BT.709 4:2:0 FFmpeg 编码管道必须优先使用 GPU `BGRA→NV12`（`dxgi-nv12`）而非原始 BGRA**：旧 `video_capture_dxgi_windows.go` 对 `libsvtav1` / `libvpx-vp9` 统一通过 `capture.DXGIDisplayStream` 回拷 `14.75 MB/帧` BGRA（2K90 下 `1.33 GB/s`）、写入仅 `8 MiB` 的匿名管道（每帧必阻塞）并在 FFmpeg 内用 4 线程 CPU `swscale`（`bilinear+full_chroma_inp+accurate_rnd`）抢占软编核心。修复在 `internal/media/capture_d3d11_windows.go` 新增 `ReadNV12Frame` / `NV12FrameSize`（复用既有 GPU `ID3D11VideoProcessor::VideoProcessorBlt` 在显卡端完成 BT.709 limited `BGRA→NV12` 转换、缩放与光标合成，并双缓冲 NV12 staging 回拷仅 `5.53 MB/帧`、降幅 `2.67×`），在 `video_capture_dxgi_windows.go` 对非 4:4:4 且非 BT.601 VP8 的 FFmpeg 管道优先启用 `dxgi-nv12`（遇到 HDR 等不支持格式无缝回退 BGRA `dxgi`，锁屏/UAC 继续按瞬态重试），同步补齐 `capture.IsNV12FrameMostlyBlack` 与 `observeCapturedNV12Frame` 保持隐私黑屏守卫一致，并将 Windows 管道缓冲 `rawEncoderPipeBufferBytes` 提升至 `16 MiB`（让 4K NV12 `12.44 MB` 与 2K BGRA `14.75 MB` 均单次非阻塞写入）。
  2. **2K90+ / 4K60+ `libsvtav1` `fast` 档位解锁 `preset 13`**：在 `video_encoder_speed.go` 的 `rewriteSVTAV1EncoderSpeed` 中，对开启 `tile-rows=2`（`>= 2K`）且 `fps >= 90` 或 `width >= 3840` 的 `fast` 模式使用 `-preset 13`（同捆 SVT-AV1 v4.3.0 实测 2K90 滚动文字 Y-PSNR `46.76 dB` 与 `preset 12` `46.57 dB` 持平，吞吐额外提升 `10%–24%`）。
- **原因**：2026-12-15 用户升级 `v0.1.29` 后 macOS M4 端已确认 `Direct Display: active (metal-cametallayer)`（`zeroCopy=1366, dropped=0, arrive→decode=2.1/3ms`），但 `2560x1440 @ 90 fps` AV1 滚动时仍明显掉帧卡顿；新增 `HostVideoStats` 立即给出实锤：`libsvtav1/fast (dxgi) · 59.0 fps / 90 target (pipeDrop 44) · target 36.0 Mbps`（2 秒丢 44 帧）。基准测试证实消除 `BGRA + swscale(4t)` 单独即可将 2K90 SVT-AV1 吞吐从 `137.5 fps (7.27 ms/f)` 提升到 `243.2 fps (4.11 ms/f)`（`+77%`），叠加 `preset 13` 达 `260–271 fps`（近 `2×` 提升）。
- **证据**：2026-12-15 `v0.1.29` `Session Diagnostics`（`pipeDrop 44`）、SVT-AV1 v4.3.0 2K90 滚动对比基准与 Y-PSNR 实测、`internal/media/{capture_d3d11_nv12,capture_d3d11_nv12_test,capture_d3d11_windows}.go`、`internal/capture/{dxgi_policy,select_test}.go`、`cmd/deskpeer-agent/{video_capture_dxgi_windows,video_capture_dxgi_policy,video_pipe_windows,video_encoder_speed,video_encoder_speed_test,curtain_guard,host_session,video_rtp_common}.go`。
- **Seen**：1×（2026-12-15）
- **正确做法**：所有平台高分辨率 FFmpeg 原始输入管道都应在采集端就地输出目标 4:2:0 格式（macOS SCK 与 Windows D3D11 均输出 GPU NV12）并保证管道缓冲大于单帧字节数，避免把 BGRA 像素回拷与 CPU 色彩空间转换叠加到软编进程上。

### L-165 P2P `libsvtav1` 20s 周期 GOP 叠加 20s 重启冷却与 36 Mbps 关键帧突发锁死 0 FPS，原生硬解不得因 `outW/outH` 重启，软编原始管道须自适应降频消抖并提示一键切硬件 HEVC

- **规则**：
  1. **P2P / 宽带 TURN `libsvtav1` 周期 GOP 必须缩短至 5 秒并抑制高码率关键帧尖峰与无效微重启**：`cmd/deskpeer-agent/video_policy.go` 对 `libsvtav1` 在 `bitrate > narrowTurnEncoderBitrateCeiling` 时使用 5 秒周期 GOP（`min(max(fps*5, 150), 600)`，保留窄 TURN `<= 4.8 Mbps` 的 20s `-g 600` 防呼吸效应），在 `bitrate >= 16_000_000` 时收紧 `max-intra-bitrate-pct=200` 并在 `fps > 60` 时对 `>1080p` 软编 AV1 采用亚线性码率天花板（`1440p90 = 28 Mbps`、`1440p120 = 32 Mbps`、`4K90 = 42 Mbps`）；`cmd/deskpeer-agent/video_rtcp.go` 在 20s 软件关键帧冷却期内跳过重启后（`skipSoftwareRestart == true`）须记录 `pliSkippedDuringCooldown` 避免冷却刚结束又被 `rtcpPLIStormRecoveryBackoff` 多卡 8 秒，且软件编码器 ABR 升码率当放松后的 `ceiling >= 97` 时直接归并至 `100` 并拦截 `< 4%` 的末段微重启（杜绝 `99 → 100` 浪费一次完整 FFmpeg 重启）。
  2. **软件原始管道持续 `pipeDrop` 时必须原位自适应收敛采集节奏（零 FFmpeg 重启）**：`cmd/deskpeer-agent/video_pump_policy.go` 新增 `adaptivePipeCadence`（按 1s 窗口统计 `enqueued/dropped`，连续 2 窗口丢帧 `>= 4` 且 `>= 8%` 时平滑下调 `rawFramePacer` 帧间隔至可持续 5fps 整数档，最低 `min(30, targetFPS)`；连续 3 窗口零丢帧时每次回升 `+5 fps` 直至 `targetFPS`），接入 Windows `pumpDXGIFramesWithSeedFormat` 与 macOS `pumpDarwinFramesWithSeed` 的软件编码路径，消除 31% 无规律丢帧抖动与冗余 PCIe 回拷。
  3. **客户端原生硬件解码器绝不能因视口 `outW/outH` 预缩放阈值触发重建**：`runNativeVideoDecoder` 忽略 `outW/outH`，但 `cmd/deskpeer/session_video_scale.go` 的 `desiredDecoderOutputSizeLocked` 原先仍按视口缩小比返回缩放尺寸并在 `syncVideoDecoderLocked` 触发原生解码器重建（`reason=init`）；必须经 `isNativeHardwareDecoderLocked()` 对 H.264/HEVC 及原生硬解 AV1 恒返回 `(srcW, srcH)`。
  4. **宿主机硬件编码能力必须经 `VideoCodecCapabilities.HardwareEncoders` 透传三端，桌面端清晰标注软编并提供高负载一键切硬件 HEVC 引导**：在 `internal/protocol/video.go`、Android `ProtocolModels.kt` 与 iOS `ProtocolModels.swift` 新增 `omitempty` `hardware_encoders`；桌面端（N4 + 12T/极简）显示弹窗标明宿主机软编状态并提供「切换硬件 HEVC」内联快捷操作，用户显式选高负载软编 AV1（`≥ 2K@90fps` 或 `≥ 4K@60fps`）且宿主机支持硬件 HEVC 时每会话至多弹出一次确认框（同步接入 `occlusionUIPart` 与 `canCaptureWinKey`，遵守 `L-027/L-028/L-029/L-082`）。
- **原因**：2026-12-15 用户实测 `v0.1.30`（macOS M4 控 Windows RTX 3060 `DESKTOP-P68O8P6`，P2P Direct，AV1 `2560x1440 @ 90 fps`）出现 12s+ `0 FPS` 冻帧与滚动掉帧。实机 `C:\ProgramData\DeskPeer\service-agent.log` 精确还原了 `17:34:23.230 → 17:34:43.637` 长达 **20.4 秒**的 0 FPS 锁死链路：`libsvtav1` 以 `36 Mbps`、`max-intra-bitrate-pct=300`、`-g 1800`（实测 64 fps 下实际周期 28.1s）运行，首轮 PLI 重启后关键帧突发未能稳住恢复，随后 20s 冷却内两次 `skipSoftwareRestart=true` 期间无任何周期关键帧到达且每次还顺手刷新了 `lastPLIRecovery`，ABR 复升尾段又在 `17:42:50` 为 `99 → 100`（+1%）白白重启一次 FFmpeg；同时滚动时软编仅能消化 ~64 fps，采集端仍强喂 90 fps 造成 `pipeDrop 58`（每 2s 丢 31% 帧）。
- **证据**：2026-12-15 `v0.1.30` `Session Diagnostics`（`Waiting Keyframe: true (reason=init, waiting 11.9s)`、`libsvtav1/fast (dxgi-nv12) · 64.0 fps / 90 target (pipeDrop 58) · target 36.0 Mbps`）与 Windows `service-agent.log`（`17:33–17:42` 全段日志）；修复与回归测试落于 `cmd/deskpeer-agent/{video_policy,video_rtcp,video_pump_policy,video_capture_dxgi_windows,video_pump_darwin,video_capture_sck_darwin,approval}.go`、`internal/protocol/video.go`、Android/iOS `ProtocolModels`、`cmd/deskpeer/{session_video_scale,video_capabilities,video_native_decoder,session_codec_policy,session_codec_prompt,session_bitrate,session_toolbar,session_controller,video_presenter_bridge,win_keyhook_logic,ui_bridge_session,i18n}.go`、`cmd/deskpeer/uibridge/session_state.go` 与 `cmd/deskpeer/ui_n4/session/{popovers_quality,codec_prompt,window}.go`。
- **Seen**：1×（2026-12-15）
- **正确做法**：软件编码器因无法原地 `ForceIDR`，P2P 必须具备短周期 GOP 兜底、合理高刷亚线性码率上限与无重启管道降频消抖；原生硬解路径不得受 FFmpeg 预缩放尺寸驱动重建；跨端向用户如实暴露宿主机软/硬编能力并给出低阻力的硬件 HEVC 一键切换。

### L-166 iOS 16 部署目标下设置页禁止超 10 子项巨型 `TupleView` 与堆叠 `.sheet`，`NWConnection` 严禁传入并发队列，且并发 POSIX 探测须用 `strerror_r` 与异步 `.task`

- **规则**：
  1. **iOS 16 部署目标下 SwiftUI 单个 `@ViewBuilder` 容器严格控制在 `≤ 10` 个直接子视图（推荐 `≤ 8`），并统一单一顶层 `.sheet(item:)`**：Xcode 16.4 在 `deploymentTarget.iOS = "16.0"` 下会通过参数包 `ViewBuilder.buildBlock<each Content>` 展开超过 10 个子项的巨型 `TupleView`（伴随超大类型元数据与多层 `___chkstk_darwin` 栈分配，在 iOS 16 运行时与真机 1 MB 栈空间下存在闪退风险）；`SettingsView`（旧版为 39 项平铺 `VStack`）、`N4SettingsView`（16 项卡片）、`N4UpdateProxyCard`（12 项）、`UpdateProxyCard`（11 项）与 `UpdatePromptSheet`（11 项）必须拆分为独立子区块视图；同一视图严禁在 `ScrollView`/`VStack` 内部嵌套 `.sheet` 或在外层链式堆叠多个 `.sheet(isPresented:)`，必须收敛为顶层单一 `.sheet(item:)` 并显式传递 `deskPeerPalette`/`n4Palette`/`deskPeerThemeStyle` 环境值；
  2. **`NWConnection.start(queue:)` 必须使用独立串行 `DispatchQueue`，严禁传入 `attributes: .concurrent`**：`TurnNodeProber`（进入设置页 `onAppear` 即触发）必须为每个 `ProbeConnectionSession` 分配独立串行队列（多节点仍靠各自独立会话并发探测），且 `stateUpdateHandler = nil` 与 `conn.cancel()` 须回到该串行队列执行，杜绝 `Network.framework` 跨线程乱序回调与释放竞态；
  3. **并发探测与更新状态渲染必须线程安全、异步触发且防非有限浮点陷阱**：`UpdateMirrorPolicy.defaultTCPConnectRTTMs` 在两个并发 `Task.detached` 探测失败时必须用线程安全 `strerror_r` 替代 `strerror`，设置 `SO_NOSIGPIPE`、校验 `ai_addr != nil` 并使用单调时钟 `uptimeNanoseconds`；`UpdateSourceBlock` / `N4UpdateSourceBlock` 通过 `.task` 而非同步 `.onAppear` 触发 `probeUpdateSources`，避免在 Tab 切换动画提交期间同步改写 `@Published`；下载进度经 `UpdateMirrorPolicy.clampedProgress` / `progressPercent` 过滤 `NaN`/`Infinity` 与越界值；`L10n.f` / `CoreL10n.f` 对 Swift 64 位 `Int` 统一使用 `%ld`（禁止 `%d`）。
- **原因**：2026-12-15 用户反馈自签安装 `v0.1.31` IPA 后「点设置就闪退」（维护者无真机 `.ips` 日志）。对线上发布的 `v0.1.31` 无签名 IPA（Mach-O UUID `C46B5C0E-79AE-3FBC-AC1D-8FFED4504EAA`、`minos 16.0`、`sdk 18.5`）及近期改动（`183210da`、`3d938806`）做二进制符号与全路径审计，检出四处集中在设置页入口的实锤隐患：（1）`SettingsView`（39 项平铺，新装默认 12T 及极简「我的 → 设置」必经）、`N4SettingsView`（16 项）、`N4UpdateProxyCard`（`183210da` 新增镜像块后由 10 项升至 12 项）、`UpdateProxyCard`（升至 11 项）与 `UpdatePromptSheet`（11 项）全部突破 10 项触发参数包 `TupleView`；（2）`TurnNodeProber` 将 `.concurrent` 队列直接传给 `NWConnection.start(queue:)`（Darwin 实测复现 `.ready` 抢先于 `.preparing` 乱序交付）；（3）`3d938806` 后三套设置页各存在 3 个 `.sheet` 堆叠（其中 `SettingsView` 还将 `.sheet` 挂在 `VStack` 内层 `DeskPeerCard` 上）；（4）`UpdateSourceConfig` 并发探测调用非线程安全 `strerror(code)` 且 `UpdateSourceBlock.onAppear` 同步改写 `@Published`。
- **证据**：2026-12-15 `v0.1.31` IPA 二进制 `nm`/`swift demangle`/`otool` 审计、Darwin `NWConnection` 并发队列乱序复现、新增 `internal/repoguard/ios_availability_test.go` 守卫（`TestIOSNetworkConnectionsUseSerialQueues`、`TestIOSL10nFormatUsesLongIntForSwiftInt`、`TestIOSSettingsViewsAvoidStackedSheetsAndOversizedViewBuilders`，旧代码均 FAIL、修复后 PASS）及 `DeskPeerCoreVerify`/`DeskPeerCoreTests` 回归用例。
- **Seen**：1×（2026-12-15）
- **正确做法**：凡涉及 iOS 16 部署目标的 SwiftUI 视图保持每个容器 `≤ 8` 子项与单一顶层 `.sheet(item:)`；凡 `Network.framework` 对象一律配独立串行队列；并发 POSIX 探测只用可重入 `strerror_r` 与单调时钟，并用本机可执行的 `internal/repoguard` 守卫拦截同类回归。

### L-167 Windows DXGI `0x887A0027` 持续超时时原生 HEVC/H.264 必须无缝回退 GDI 采集继续走 NVENC/MFT（严禁删出可选编码列表），非 VDD 隐私黑屏不得阻断合盖 VDD 挂载，且多轨入站码率须聚合全部视频轨

- **规则**：
  1. **原生硬件编码管线（HEVC/H.264）遇 Windows DXGI 首帧超时或不可用格式不得直接失败删出 `s.videoCodecs`，必须保留硬编并切换快速 GDI 采集兜底**：Windows 11 + NVIDIA 混合显卡在休眠/锁屏/驱动异常或无虚拟显示驱动合盖下会出现 `DuplicateOutput == S_OK` 但 `AcquireNextFrame` 持续返回 `DXGI_ERROR_WAIT_TIMEOUT (0x887A0027)` 的现网工况。旧 `cmd/deskpeer-agent/video_native_pipeline.go` 在首帧超时后直接返回 `errNativePipelineFallback` → `ErrNativeUnavailable` → `fallbackVideoFrom` 永久将 `hevc`/`h264` 移出本会话可选列表，令宿主机跌落至 ~30 FPS `gdigrab` + CPU `libvpx-vp9` / `libsvtav1`。修复新增 `cmd/deskpeer-agent/video_native_capture_gdi_windows.go`（LockOSThread 附着活动输入桌面、复用 top-down 32-bit `CreateDIBSection` + plain `SRCCOPY` 无 `CAPTUREBLT` 光标同步开销 + 缓存 `GetIconInfo` 热点零 GDI 句柄泄漏 + 并行 `bgraToNV12Scaled`/`bgraToAYUVScaled`/`scaleBGRAScaled` → `CPUFrameSurface`），DXGI 首帧超时或 `ReadSurface` 报 `errNativeCaptureUnavailable` 时置 `s.disableNativeCapture=true` 并返回 `errVideoReconfigure` 原地切至 `gdi-cpu` + `nvenc-d3d11`/`mft-d3d11`（仅在 GDI 自身也超时或硬编 `Encode()` 失败时才走 `errNativePipelineFallback`），同时为 FFmpeg 软件管线提供 `gdi-nv12` 并行 NV12 管道（替代单线程 `gdigrab` + `swscale`，仅在显式 `DESKPEER_CAPTURE_BACKEND=gdigrab` 或失败时回退 `gdigrab`）。
  2. **非 VDD 的 DWM 覆盖隐私黑屏不得阻断 `tryActivateHeadlessVDD`，且须补齐真 DWM 首帧唤醒与 DXGI/VDD 超时诊断日志**：Windows 10 2004+/11 默认启用 `WDA_EXCLUDEFROMCAPTURE` 覆盖层（`topologyChanged == false`），旧 `cmd/deskpeer-agent/headless_vdd.go` 仅凭 `s.privacyCurtain.Load()` 一刀切跳过合盖虚拟显示器挂载且调用点静默丢弃 `vddErr`；必须改为仅在 `s.privacyCurtain.Load() && s.curtainGuard.topologyChanged.Load()`（VDD 隐私模式已接管拓扑）时跳过，并在成功接管后关闭冗余 DWM 覆盖层；`internal/capture/wake_windows.go` 除 `SendInput` 鼠标微动外补充非阻塞 `RedrawWindow(1x1)` 与 1×1 `alpha=1` 透明无焦点 `STATIC` 分层窗短闪（触发真实 `LastPresentTime != 0` DWM 合成并保持 GUI 线程锁定不回池）；`internal/media/capture_d3d11_windows.go` 记录选中 `adapter`/`output`/`bounds` 与 `timeouts`/`zeroPresent`/`emitted` 计数器随超时日志一并输出。
  3. **多编解码器轨道会话的入站码率与抖动统计必须汇总全部视频轨并追踪活跃递增 SSRC**：`internal/session/peer.go` 的 `CollectTelemetry()` 不得仅取累计 `BytesReceived` 最大的单条 `InboundRTPStreamStats`（否则从高累计字节旧轨 `HEVC`/`AV1` 切到新轨 `VP9` 后，旧轨字节冻结导致 `Inbound Video Bitrate` 长期卡死 `0.00 Mbps` 且抖动/丢包滞留旧轨）；必须经 `selectInboundVideoTelemetry` 累加全部 `video` 入站轨 `BytesReceived` 保持码率单调精确，同时选择当期增量最大的活跃 SSRC 汇报 `JitterMs`/`PacketsLost`/`PacketsReceived`。
- **原因**：2026-12-16 用户在 `v0.1.32` 下用 macOS 控开盖亮屏 Windows 11 笔记本（`DESKTOP-P68O8P6`，RTX 3060 Laptop GPU `2560x1440 @ 240Hz`，开启隐私黑屏且未安装 `DeskPeerIddDriver`）反馈「设置 60 FPS 最高仅 30 FPS、时不时 0 FPS、HEVC/H.264 没法选、一连接就弹 `gdigrab` 关闭隐私黑屏提示」，诊断报告同时出现 `28 / 28 fps` 却报 `Inbound Video Bitrate: 0.00 Mbps`。实机 `service-agent.log` 确认 7 次 DXGI 采集全部 5–6s 零帧超时；脱离 DeskPeer 的独立 Win32 DXGI 探针 `[DxgiProbe]::Run()` 实锤该机 `Adapter[0] NVIDIA GeForce RTX 3060 Laptop GPU` `\\.\DISPLAY1` `DuplicateOutput=0x00000000` 但连续 15/15 次 `AcquireNextFrame(100ms)` 均返回 `0x887A0027` (`DXGI_ERROR_WAIT_TIMEOUT`)，而 GDI `BitBlt` 完全正常。
- **证据**：2026-12-16 `DESKTOP-P68O8P6` 实机 `service-agent.log`、`[DxgiProbe]::Run()` 15/15 `0x887A0027` 实测、用户截图与诊断报告；修复落于 `cmd/deskpeer-agent/{video_native_capture_gdi_windows,video_native_capture_gdi_other,video_native_capture_gdi_policy,video_native_pipeline,video_native_loop_serialized,video_native_capture_windows,video_capture_dxgi_windows,video_raw_args,video_rtp_common,video_encoder_speed,headless_vdd}.go`、`internal/media/capture_d3d11_windows.go`、`internal/capture/wake_windows.go` 与 `internal/session/peer.go`，配套可证伪回归测试 `cmd/deskpeer-agent/video_native_gdi_fallback_test.go` 与 `internal/session/peer_telemetry_test.go`。
- **Seen**：1×（2026-12-16）
- **正确做法**：排查 Windows DXGI 零帧必先用独立 Win32 探针区分「DeskPeer 代码缺陷」与「OS/WDDM 输出停止推送 `0x887A0027`」，并始终将「采集后端降级（DXGI → VDD → GDI）」与「硬件编码器可用性（NVENC/MFT HEVC/H.264）」彻底解耦，绝不因采集层超时而永久剥夺硬件编解码器。

### L-168 系统动作「展开所有窗口」禁止在 iOS `withStateLock` 内读 `readyState` 或在宿主控制通道同步阻塞注入，Windows 组合键须原子批量下发防 `Win` 卡键；移动端滚轮按钮须支持不抢横滑的长按连发

- **规则**：
  1. **iOS `WebRTCSessionEngine` 严禁在 `withStateLock` 内读取任何 `RTCDataChannel.readyState`，且 `sendControl`/`triggerSystemAction` 须在串行发送队列异步投递**：`libwebrtc` 的 `RTCDataChannel.readyState` 会同步 `BlockingCall` 到 `signaling_thread`，而 WebRTC 代理回调运行在 `signaling_thread` 上并会获取 `stateLock`，在锁内读 `.readyState` 构成主线程与信令线程 AB-BA 卡顿/死锁隐患；必须先出锁取出通道引用再投递到串行 `dataChannelSendQueue`，并由 `internal/repoguard/ios_availability_test.go`（`TestIOSWebRTCEngineDoesNotReadReadyStateInsideStateLock`）守卫；同时 iOS/Android 对同类系统动作做 350ms 冷却防连击叠加任务视图/调度中心动画。
  2. **被控端 `ControlSystemAction` 禁止在 Pion `control` DataChannel 回调内同步执行 OS 动作，Windows 系统组合键必须单次原子 `SendInput` 批量注入并兜底错误松键**：`cmd/deskpeer-agent/system_action.go` 仅在回调中做无系统调用的 `inputPermitted("key")` 校验，随后经 `inputQueue.pushSystemAction` 异步串行派发（并对队列中重复未执行的同类系统动作去重），避免阻塞控制通道 `ping`/`pong`；Windows `PerformSystemAction` 在单次 `runOnInputDesktop` 内构造含 `MapVirtualKeyW` 扫描码的完整 `[]KEYBD_INPUT` 批量调用 `SendInput`（完成后再检 `checkNonMouseUIPI()`），通用 `injectSystemActionSequence` 遇中途错误按逆序补发全部已按下键的 `up`，彻底杜绝 `VK_LWIN` 卡死按下。
  3. **移动端上滑/下滑按钮必须同时支持轻点单步与长按持续滚动，且不得破坏工具栏横向滚动或在手势中断时卡住连发**：跨端共用 `ScrollHoldPolicy`（轻点 `±120`、长按初始延迟 `280ms`（SwiftUI `ScrollView` 内 `200ms`）、每 `75ms` 连续触发并三段平滑加速 `120 → 180 → 240`）；Android 通过 `awaitEachGesture` 在触发长按前不消费 `down`、手指移动超 `touchSlop` 或被父级 `horizontalScroll` 消费时立即取消；iOS 通过原生 `Button` + `HoldRepeatButtonStyle` 监听 `configuration.isPressed`（单参数 iOS 16 `.onChange`），并在抬指/滑出/禁用/`onDisappear` 强制取消定时任务；同步覆盖 12T/极简工具栏、iOS N4 单手分屏舱（`滚↑`/`滚↓`）与双端虚拟鼠标滚轮条。
- **原因**：2026-12-16 用户反馈移动端点击「展开所有窗口」会卡，且建议上滑/下滑按钮长按时持续上滑/下滑。全链路审计检出四处实锤根因：（1）iOS `WebRTCSessionEngine.triggerSystemAction` 第 718 行（及 `applyBackgroundedOnMain` 第 403–422 行）在 `withStateLock` 内同步读 `controlChannel?.readyState`，且在主线程做两次 `readyState` 阻塞跳线程 + `sendData`；（2）被控端 `handleControl` 同步调用 `handleSystemAction` → `localPreemptActive` OS 光标查询 + `PerformSystemAction`（macOS `CoreDockSendNotification` / Windows 4 次串行 `runOnInputDesktop`），阻塞 `control` 通道 `ping`/`pong`；（3）Windows `injectSystemActionSequence` 分 4 次独立 `SendInput` 且若前 3 步 `checkNonMouseUIPI()` 返回 `ErrPrivilegeBlocked` 直接中止不补发 `VK_LWIN up`，导致 `Win` 键粘滞卡死；（4）双端工具栏与 N4 滚轮按钮均仅绑定单次点击，无长按连发。
- **证据**：2026-12-16 用户反馈及全链路审计；守卫测试 `TestIOSWebRTCEngineDoesNotReadReadyStateInsideStateLock`、`TestLiveSessionHandleSystemActionDoesNotBlockControlPing`、`TestInputQueueCoalescesDuplicatePendingSystemActions`、`TestInjectSystemActionSequenceReleasesModifiersOnMidSequenceError`、Android `InputMappingsTest` 及 iOS `DeskPeerCoreVerify`/`DeskPeerCoreTests`。
- **Seen**：1×（2026-12-16）
- **正确做法**：凡 WebRTC 通道状态查询与发送均先出锁再异步投递，凡宿主 OS 级动作均走异步串行队列且组合键原子/配对释放，凡移动端方向/滚动类工具按钮默认实现轻点+长按连发并严格保证手势中断自动停发。

### L-169 iOS SwiftUI `@Environment` 主题/表面令牌严禁使用大体积值类型 `struct`，须改为不可变 `final class` 单例缓存，并全仓守卫 `≤ 10` 子项与 iOS 16 `ToolbarItemPlacement`

- **规则**：
  1. **注入 SwiftUI `@Environment` 或被共享组件持有的主题/表面令牌（`DeskPeerThemeStyle`、`DeskPeerSurfaceStyle`、`DeskPeerSliderStyle`、`DeskPeerPalette`、`N4Palette`）必须是不可变 `final class: Sendable`（8 字节指针）并按预设返回静态单例缓存，严禁使用值类型 `struct`**：SwiftUI 的 `@Environment(\.key)` 在每个订阅该环境值的 `View` 结构体内部**按值内联**存储 `Value`。当 `DeskPeerThemeStyle` 为值类型 `struct` 时，单实例内嵌 33 个 `Color` + 表面样式 + 全量组件 Recipe 约 **6,104 字节**，致使 `DeskPeerButton`/`DeskPeerChip`/`DeskPeerCard`/`DeskPeerSurface`/`DeskPeerFieldChrome`/`DeskPeerSectionLabel`/`DeskPeerStatusPill`/`DeskPeerBottomBarView`/`SettingsView` 等 20+ 基础组件每个的 `assignWithCopy` 值见证函数高达 `15,120–15,232 B`、单个组件或页面的 `___chkstk_darwin` 栈帧膨胀至 **`55–65 KB`**（仅 3 行的 `DeskPeerSectionLabel.body` 就占 `55,024 B`，全二进制存在 `1,045` 个 `≥ 4 KB` 栈帧函数），在 iOS 主线程固定 1 MB 栈上限下进入含多个 `DeskPeerChip`/`DeskPeerButton`/`DeskPeerFieldChrome` 的 `GuestCodeView` 或 `SettingsView` 时直接栈溢出闪退；改为不可变 `final class` + 12 组静态单例缓存后每个 `@Environment` 降至 8 字节且切页零堆分配；需要派生微调（如 `minimalGrooveSurface`、`DeskPeerFieldChrome` 错误描边）统一走不可变复制方法（`withFocusBorder`/`withErrorBorder`）杜绝共享变异。
  2. **全仓 `ios/DeskPeerApp/` 所有 SwiftUI 容器均受 `≤ 10` 直接子视图守卫（不再仅限 6 个设置文件），且禁止 iOS 17+ `.topBarTrailing`/`.topBarLeading`**：将此前未覆盖的 10 处超 10 子项容器（含 `HomeView` 17 项、`GuestCodeView` 16 项、`N4GuestCodeView` 16 项、`N4SessionQualityDrawer` 13 项、`N4SessionDrawers` 13 项、`WelcomeView` 12 项、`MinimalAssistView` 12 项、`SessionQualitySheet` 11 项、`N4AgentChatComponents` 11 项、`ThemeGalleryView` 11 项）全部拆分为 `≤ 8` 项 `Group`；将 `N4AgentImagePreview.swift` 中引入 iOS 17+ 弱外部符号的 `.topBarTrailing` 替换为 iOS 16 原生 `.navigationBarTrailing`。
- **原因**：2026-12-16 用户反馈 iOS `v0.1.33` 12T 浅色主屏上点击右上角头像、`输入远控码` 卡片、底栏 `远控码` 与底栏 `设置` 四处入口（分别切往 `GuestCodeView` 与 `SettingsView`）全部直接闪退，而主屏 `HomeView` 本身（初始渲染未使用 `DeskPeerButton`/`DeskPeerChip`）勉强未超 1 MB 栈。下载线上 `deskpeer-ios-0.1.33-unsigned.ipa` 对 ARM64 Mach-O 执行 `otool -tV` 与 `nm -mu` 反汇编取证，精确测得 `DeskPeerButton` 析构/拷贝栈帧 `11,952–15,136 B`、`DeskPeerBottomBarView.body` `62,944 B`、`GuestCodeView.body` `61,600 B`、`CustomIceSectionView` `62,400 B`、`UpdateProxyCard` `61,984 B`、`SettingsView` 55 个函数 `≥ 4 KB`（最高 `61,104 B`）、`DeskPeerSectionLabel.body` `55,024 B`，实锤主线程 1 MB 栈溢出为主因，同时检出 10 处漏网 `> 10` 子项 `TupleView` 与 1 处 iOS 17 `.topBarTrailing` 弱符号。
- **证据**：2026-12-16 `deskpeer-ios-0.1.33-unsigned.ipa` ARM64 Mach-O `otool -tV`/`nm -mu` 栈帧审计（`1,045` 个 `≥ 4 KB` `___chkstk_darwin` 调用）；修复落于 `ios/DeskPeerApp/UI/Design/{ThemeStyle,ThemeStyleTwelveT,ThemeStyleMinimal,ThemeStyleN4,ThemeGalleryView}.swift`、`ios/DeskPeerApp/UI/Design/Components/{DeskPeerField,DeskPeerSlider}.swift`、`ios/DeskPeerApp/Theme/DeskPeerTheme.swift`、`ios/DeskPeerApp/UI/N4/Styles/N4Styles.swift`、`ios/DeskPeerApp/UI/N4/Screens/{N4GuestCodeView,N4SessionQualityDrawer,N4SessionDrawers,N4AgentChatComponents,N4AgentImagePreview}.swift`、`ios/DeskPeerApp/UI/Minimal/Screens/MinimalAssistView.swift`、`ios/DeskPeerApp/Views/{HomeView,GuestCodeView,WelcomeView,SessionQualitySheet}.swift`；新增守卫测试 `TestIOSEnvironmentThemeTypesAreReferenceTypes`、`TestIOSAllViewsAvoidOversizedViewBuilders`、`TestIOSAppUsesIOS16CompatibleToolbarPlacement`（旧代码均 FAIL、修复后 PASS）。
- **Seen**：1×（2026-12-16；与 `L-166` 同属 iOS 16 SwiftUI 栈与符号兼容域）
- **正确做法**：所有放进 SwiftUI `EnvironmentKey` 或被 10+ 组件持有的大配置/主题/表面对象一律做成不可变 `final class: Sendable` + 静态缓存单例；每次改 iOS UI 前后均以 `go test -count=1 ./internal/repoguard` 和 `bash tools/verify-local.sh --all` 校验。

### L-170 SVT-AV1 v4.3.0 RTC 模式 `preset ≥ 12` 会丢失纵向滚动运动估计（导致反直觉掉帧、码率爆表与 `-7 dB` 模糊）；2K/4K 软编须以 `preset 11` + `8×2` 竖长 Tile 起步并直出 `yuv420p` 省去 FFmpeg `swscale`

- **规则**：
  1. **2K/4K 软编 `libsvtav1` 自动起步档位必须为 `Balanced`（`preset 11`）而非 `Fast`（`preset 12/13`）**：实测随包 SVT-AV1 v4.3.0（`rtc=1`）在 `preset ≥ 12` 会激进裁减大位移运动搜索范围，导致 IDE/网页纵向滚动（24–64 px/帧）匹配失败并退化为巨量残差/帧内块，触发三重负优化：相比 `preset 11`，`preset 12/13` 反而**多烧 +16%–41% CPU、FPS 跌 -16%–41%、CBR 超标 +34%–70%**（2K60 24M 冲至 35.6M、2K90 28M 冲至 47.7M 顶爆 WAN Pacer）且 **Y-PSNR 暴跌 `-6.3` 至 `-7.4 dB`**（`41.5 → 34.4 dB`）；仅在全屏高噪 3D/游戏视频（无滚动平移）下 `preset 13` 才快于 `preset 11`。`resolveSVTAV1AutoSpeedForHost` 在 `> 1080p60` 且 `cpus ≥ 6`（覆盖 Windows x86_64 笔记本与 Apple Silicon）统一以 `Balanced`（`preset 11`）起步，仅在 `downgrades ≥ 1` 持续非滚动过载时才自动降至 `Fast`（并在 `≥ 2K` 统一映射至 `preset 13`，淘汰被双向支配的 `preset 12`）。
  2. **`≥ 2K` Motion/Gaming SVT-AV1 必须使用 `tile-columns=3:tile-rows=1`（8×2 = 16 竖长 Tile）替代 `tile-columns=2:tile-rows=2`（4×4 方格）**：同等 16 并发 Tile 吃满多核，同时把横向切片边界从 3 条减为 1 条，减少 3× 纵向滚动跨 Tile 运动向量截断（随包 SVT-AV1 v4.3.0 实测 2K60 急滚 `195.7 → 229.0 fps` `+17%`、`p95 7.0 → 5.6 ms` `-20%`、`Y-PSNR +0.23 dB`，3D 高噪场景同样 `+8.5%`，且实测 Apple VideoToolbox 2K/4K 硬解 `131–143 fps` 零报错、`libdav1d` `357–575 fps` 零报错，严格符合 AV1 Level 4.0–5.3 `MaxTileCols=8`）。切回 `Quality`（`scm=2`）时 `rewriteSVTAV1MotionParams` 须同步还原 `tile-columns=3 → 1`。
  3. **Windows（`dxgi-yuv420p`/`gdi-yuv420p`）与 macOS（`sck` `StartDisplayStreamPlanarYUV420`）面向 `yuv420p` 编码器须在读回阶段原地解交错 UV 直出平面 `yuv420p`，并在 `videoRawStdinArgs` 省略冗余 `-vf`**：随包 FFmpeg 内存管道 3 次中位实测表明，将 `nv12 + scale=flags=fast_bilinear...,format=yuv420p` 改为直出 `yuv420p` 且省略 `-vf` 可在 FFmpeg 内部每帧节省 `~2.0 ms/f` CPU（`-10%` 编码进程 CPU、`+5%` 吞吐），而 Go `copyYUV420PFromStaging`（2K 实测 `0.44 ms/op, 0 allocs`）与并行 `bgraToYUV420PScaled`（2K 实测 `0.80 ms/op` vs NV12 `0.67 ms/op`）几乎零额外开销；硬件 NV12 编码器（`av1_mf`/`av1_qsv`/`av1_amf`）、BT.601 `libvpx` 与 `chroma444` 保持原格式与 `-vf`。
- **原因**：2026-12-16 用户在排查完 Windows 远端机显卡输出故障后，要求继续从架构与编码参数根治软编 AV1（`libsvtav1`）在 2K60/2K90 滚动与弹窗拖动下的掉帧卡顿。采用随包 `DeskPeerAgent.app` 真实 `FFmpeg + SVT-AV1 v4.3.0` 对 5 类 2K60/2K90/4K60 真实工况（IDE 24px 滚动+弹窗、网页 64px 急滚、6px 慢滚、复杂视频、突发拖拽及 6 线程后台 CPU 抢占）做 3–5 次中位数实测，意外定位到 `L-163`/`L-164` 把 2K/4K 直接推上 `preset 12/13` 踩中了 SVT-AV1 v4.3.0 RTC 纵向滚动 ME 断崖，以及 4×4 切片与 FFmpeg 单线程 NV12→YUV420P `swscale` 三重损耗。
- **证据**：2026-12-16 随包 SVT-AV1 v4.3.0 内存管道基准（旧 `nv12+scale p12/p13 t2x2` → 新 `yuv420p no-vf p11 t3x1`：2K60 IDE 滚动 `236.0 → 278.7 fps` `+18%`、`cpu 20.0 → 16.4 ms/f`、`Y=34.84 → 41.91 dB` `+7.07 dB`；2K60 网页急滚 `155.1 → 218.3 fps` `+41%`、`cpu 31.0 → 22.6 ms/f` `-27%`、`35.6M → 22.5M`、`Y=34.41 → 41.54 dB` `+7.13 dB`；6 线程 CPU 抢占下 2K60 急滚 `82.4 → 115.3 fps` `+40%`、`p95 17.3 → 13.5 ms`；2K90 急滚 `47.7M → 27.1M`、`Y=34.19 → 40.68 dB` `+6.49 dB`；4K60 滚动 `86.6 → 96.3 fps`、`44.7M → 21.1M`、`Y=36.83 → 40.68 dB`），改动落于 `cmd/deskpeer-agent/{video_policy,video_encoder_speed,video_raw_args,video_rtp_common,curtain_guard,video_capture_dxgi_policy,video_capture_dxgi_windows,video_pixel_convert,video_native_capture_gdi_windows,video_capture_sck_darwin}.go`、`internal/media/{capture_d3d11_nv12,capture_d3d11_windows}.go` 与 `internal/capture/{stream_darwin,stream_darwin_nocgo}.go`，配套回归单测 `TestSVTAV1HighResScrollOptimizationContracts`、`TestSVTAV1DirectYUV420PNoVFAndTallTilesEncodeValidIVF`、`TestCopyYUV420PFromStagingPackedPitchedAndTail`、`TestBGRAToYUV420PExactAndScaledMatchNV12Deinterleaved`。
- **Seen**：1×（2026-12-16）
- **正确做法**：凡评估软件编码器 preset 与 tile 拓扑，严禁只跑慢速/静态/合成视频样例推断“高 preset 必然更快”，必须在随包真实编码器上覆盖快/慢纵向滚动、高噪 3D 与后台 CPU 抢占多组工况，同时核验真实 FPS、CPU `ms/f`、码率合规性与 Y-PSNR/SSIM。

### L-171 慢速轮询采集（Windows GDI 回退）的节拍器必须锚定采集起始时间并禁用 60 fps 虚假重复帧，避免双重空睡与重复帧队头阻塞把 28 fps 拖成 18 fps PPT

- **规则**：
  1. **轮询采集节拍器（`gdiCapturePacer`）必须按 `captureStart` 而非 `captureEnd` 推进下帧截止时间，超时时立即零休眠开始下一帧**：`markCapturedAt(captureStart, captureEnd)` 当 `captureStart + interval <= captureEnd` 时须将 `nextAt` 钳位到 `captureEnd`（0 ms 额外休眠且不积累突发信用），严禁重置为 `captureEnd + interval`；高刷显示器的 `decimateCapture`（`runNativeEncodeLoopPipelined`）与 `rawFramePacer.waitUntilReady` 预休眠（`pumpDXGIFramesWithAdaptiveCadence`）不得叠加到自节拍轮询源（`IsPollingCapture() == true`）上，否则每帧 35 ms 的 2K `BitBlt` 都会被白白叠加 `12.5–16.67 ms` 死等，把 ~28.5 fps 直接拖垮至 `18.5–21.5 fps`。
  2. **连续产帧的慢速轮询采集源（`gdi-cpu`）禁止用 60 fps 合成重复帧填满目标帧率**：在 `runNativeEncodeLoopPipelined` 中，轮询源（`isPollingCapture(src) == true`）一旦收到新帧须立即编码发出（不经 `freshReadyAt()` 重复后抑制），空闲时仅在 `pollingNativeKeepaliveInterval`（默认 `250 ms`）无新帧到达才发低频保活帧；否则每两帧真实 GDI 画面之间塞入 2–3 帧 11–17 ms 的无用 NVENC 重复编码，不仅让新 GDI 帧在 `mailbox` 中被队头阻塞至多 `+17–25 ms`（拖拽窗口严重卡顿如 PPT），还会把顶栏 FPS 粉饰成虚假的 `60 / 60 fps` 掩盖真实的 `18.5 fps` 采集瓶颈。
  3. **会话诊断报告须对 GDI 兼容采集给出明确 `Capture Hint`**：`cmd/deskpeer/session_host_stats.go` 与 `session_diagnostics.go` 检测到 `HostVideoStats.Capture` 处于 `gdi`/`gdi-*`/`gdigrab` 时，直接提示被控端已回退至 GDI CPU 兼容采集并给出恢复 DXGI GPU 零拷贝的路径（重置显卡驱动 / 重启 / 安装 DeskPeer 虚拟显示器驱动）。
- **原因**：2026-12-16 用户在 `v0.1.35`（macOS M4 控未重启的 Windows RTX 3060 `DESKTOP-P68O8P6`，DXGI 超时回退 `gdi-cpu`，2560×1440@60 HEVC）反馈“操作卡卡的像 PPT，拖拽窗口尤其明显，但 FPS 非常稳定”。诊断报告精确显示 `nvenc-d3d11 (gdi-cpu) · 60.0 fps / 60 target (fresh 18.5 / repeat 41.5) · encode 11.0 / 17.0 ms · capture 40.9 ms`、`Video FPS: 60 / 60 fps`：`240Hz -> 60fps` 下外层 `decimateCapture`（`12.5 ms`）与内层 `gdiCapturePacer.markCaptured`（`4.17 ms`）在每次 ~37 ms `BitBlt` 后额外空睡 `16.67 ms`（`37 + 16.67 = 53.7 ms = 18.5 fps`），同时编码线程每秒编码 41.5 帧耗时 11–17 ms 的无用重复帧阻塞真实新帧并伪造 60 FPS；同类兄弟链路 `pumpDXGIFramesWithAdaptiveCadence`（`gdi-nv12`/`gdi-yuv420p`）也因 `waitUntilReady()` 每帧预睡 11.5–14.7 ms 将 AV1/VP9 GDI 回退拖在 `21.5 fps`。
- **证据**：2026-12-16 `v0.1.35` `Session Diagnostics`（session `319817614e94342c3db50d2d5e6ac9b9`）；旧代码复现单测 `TestGDICapturePacerSlowFrameStartsNextImmediatelyWithoutIdlePenalty`（`waitDuration = 16.666666ms, want 0`）与 `TestPollingGDINativeLoopAvoidsDoubleSleepAndFake60FPSRepeatFlood`（420 ms 内仅采 8 帧 `fresh=7, repeats=16`）；修复与回归单测落于 `cmd/deskpeer-agent/{video_native_capture_gdi_policy,video_native_capture_gdi_windows,video_native_pipeline,video_capture_dxgi_windows,video_native_gdi_polling_test}.go` 与 `cmd/deskpeer/{session_host_stats,session_diagnostics,i18n,session_host_stats_test}.go`。
- **Seen**：1×（2026-12-16）
- **正确做法**：所有阻塞型轮询采集循环必须以“采集开始时刻”做节拍基准并在超预算时零休眠续采；不要对连续产帧但帧率低于目标的采集源做高频合成重复帧填充，保活仅作为长暂停兜底。

### L-172 Windows 目录内在线自更新严禁在杀软隔离暂存文件、目录被占用或主程序先换位时把 live `DeskPeer.exe` 误删成“自卸载”

- **规则**：
  1. **解压完成后、触碰安装目录任何文件前，必须对所有归档解压出的文件逐一执行存在性 + 体积 + SHA-256 完整性校验（`verifyExtractedFiles`）**：归档本身签完名并解压成功并不保证暂存目录内的新二进制仍存在——Windows Defender / 360 / 火绒等安全软件常在解压落地瞬间将 `.update-staging/app/DeskPeer.exe` 静默隔离删除。若直接 `os.ReadDir(unpackedDir)` 构造 `ours` 集合，缺失的 `DeskPeer.exe` 不会出现在 `ours` 里，旧清理循环按 `.mygo-files` 清单执行过时文件修剪时会把正在运行的 live `targetDir\DeskPeer.exe` 当成“过时文件”移出并删除，最终 `InstallSignedArchive` 竟返回 `err == nil`，重启即报“快捷方式所指向的项目 DeskPeer.exe 已经更改或移动”。
  2. **过时文件修剪必须大小写无关匹配且硬保护核心安装产物（`isProtectedInstallEntry`）**：Windows NTFS 路径大小写不敏感，`ours` 集合须以 `strings.ToLower` 归一化键名，且永远禁止修剪 `DeskPeer.exe`、`deskpeer-agent.exe`、`deskpeer-service.exe`、`Uninstall.exe`、`deskpeer`、`deskpeer-agent` 与当前运行的 `runningExe` 基名。
  3. **替换顺序必须“目录/资源先行 → 辅助 exe 次之 → 主程序 `DeskPeer.exe` 最后 → `.mygo-files` 压轴”，且目录重命名遇 Windows 文件锁时降级为递归逐文件合并（`swapDirectoryInPlace`）**：按字母序替换会把 `'D'` 开头的 `DeskPeer.exe` 排在最前面换走，一旦后续 `ffmpeg/` 或 `vdd/` 目录因 `deskpeer-agent` / 杀软句柄占用重命名失败，就会把主程序拖入脆弱的回滚窗口；改为辅助目录/资产先行并支持逐文件覆盖，最后一步才触碰主程序。
  4. **回滚必须非破坏性、换位后须二次核验核心 exe 且 Windows 保留旧 exe 备份至下次启动清理，重启前再由 `VerifyOrRecoverExecutable` 兜底**：回滚恢复旧文件若 `os.Rename` 失败须自动退化为原子复制或至少将刚放好的新文件放回，绝不允许把 `targetDir\DeskPeer.exe` 留空；替换完毕但在删除 `.update-staging/old` 之前须再次校验所有核心 exe 真实存在且字节数与 SHA-256 吻合（命中杀软二次秒删即自动还原旧版并报错）；Windows 上保留核心 exe 旧备份至下次进程启动由 `CleanStagingLeftoversAsync` 清理，且 `restartForUpdate()` 在 `mygo.App.Relaunch()` 前最后一次执行 `VerifyOrRecoverExecutable(installDir, startExe)`，若主程序已消失则自动从备份恢复旧版并转为 `updateError` 提示加白名单，禁止退出重启到断链快捷方式。
- **原因**：2026-12-16 Windows 用户反馈执行在线更新安装后桌面快捷方式弹窗“该快捷方式所指向的项目 `DeskPeer.exe` 已经更改或移动，因此该快捷方式无法正常工作”（视觉上等同“更新完自己把自己卸载了”）。核查 `internal/updatecache/selfupdate.go` 发现四大叠加缺陷：（1）解压后无文件完整存在性复验，杀软在 staging 删掉 `DeskPeer.exe` 后旧修剪逻辑直接删除 live `DeskPeer.exe` 并返回成功；（2）`ours` 为大小写敏感 map 且未保护核心二进制；（3）按字母序最先换走 `DeskPeer.exe`，后续整目录 `os.Rename("ffmpeg")` 遇 Windows 锁句柄失败后回滚路径若被杀软/锁干扰直接丢主程序；（4）换位后即刻 `os.RemoveAll(oldDir)`，重启前也未校验 `DeskPeer.exe` 是否仍在。
- **证据**：2026-12-16 用户 Windows 快捷方式失效截图；旧代码实测复现单测 `TestInstallSignedArchiveAbortsBeforeTouchingTargetIfAVRemovesStagedExe`（旧实现直接返回 `err=nil` 且 `DeskPeer.exe` 从 `targetDir` 消失）；6 层加固修复与 `-race` 回归单测落于 `internal/updatecache/{selfupdate,selfupdate_swap,selfupdate_hardening_test}.go`、`cmd/deskpeer/{desktop_updater,update_controller,update_error,desktop_updater_test,update_error_test}.go`。
- **Seen**：1×（2026-12-16）
- **正确做法**：凡实现 Windows 原地热替换自更新，必须满足“staging 完整校验通过前绝不动目标目录 → 主程序最后换位 → 换位后未复验通过绝不删备份 → 重启前再做最终存在性校验与自动还原”，且用单测模拟杀软删 staging / 杀软秒删已换位 exe / 子目录句柄占用三类故障场景。

### L-173 Windows / macOS / Linux 桌面端统一合并受控端进主程序多模式（`DeskPeer --agent`），淘汰桌面独立 `deskpeer-agent` / `DeskPeerAgent.app` 并保障全端自启、权限与进程校验无感迁移

- **规则**：
  1. **三大桌面端（Windows / macOS / Linux 桌面包）不再单独分发 `deskpeer-agent` 或嵌套 `DeskPeerAgent.app`，统一由主程序 `DeskPeer --agent` 承担受控端角色**：受控端核心沉淀在 `internal/agentapp/`（`cmd/deskpeer-agent` 仅保留 6 行薄入口供无界面 Linux 服务器/OpenWrt 独立 tarball 构建）；`cmd/deskpeer/main.go` 入口首行抢先分发 `--agent` / `lock-screen`；严禁在 `internal/agentapp` 内用 `func init()` 抢改进程级状态（Windows `SetProcessDpiAwarenessContext` 与 macOS `NSApplicationActivationPolicyAccessory` 均在 `agentapp.Run` 内显式调用）。
  2. **macOS 单一 `DeskPeer.app` 必须补齐防重复 Dock 图标、防锁屏 App Nap、麦克风 Entitlement 与 `doctor` 参数前缀**：`agentapp.Run` 在进入 `doctor` / 守护进程前检查 `CGSessionCopyCurrentDictionary() != NULL` 后调用 `[NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory]`（等同 `LSUIElement=true` 避免第二个 Dock 图标且不阻塞无 WindowServer 的 CI 冒烟）；`mygo.json` 将 `NSAppSleepDisabled=true` 与 `entitlements: packaging/macos/deskpeer.entitlements.plist`（`com.apple.security.device.audio-input`）直接挂在 `DeskPeer.app` 上；FFmpeg 直接打进 `resources/darwin-<arch>/ffmpeg/`（最终位于 `DeskPeer.app/Contents/Resources/ffmpeg/`）；`cmd/deskpeer/mac_permissions.go` 经 `permissionDoctorCommandArgs` 在嵌入二进制下自动补齐 `--agent` 前缀，`ResetAccess` 同时清理历史 `top.syngnat.deskpeer.agent` TCC 条目。
  3. **跨平台进程校验严禁误杀 GUI 主程序，升级必须无感迁移旧 SCM / Run / LaunchAgent / systemd 项**：Windows（`NtQueryInformationProcess`）与 Unix（`/proc/<pid>/cmdline` + `ps -o args=` 经 `autostart.MatchesAgentProcessArgv` / `MatchesAgentProcessCommandLine`）在孤儿清理和锁抢占时，若镜像是主程序 `DeskPeer` / `deskpeer` / `DeskPeer Dev` 则**必须**校验存在独立 `--agent` 参数；Windows `deskpeer-service.exe`（去掉 `-s -w`）就地刷新旧 SCM `BinaryPathName`，桌面端 `refreshAutostartStatusAsync` 启动时跨 Windows Run、macOS LaunchAgent plist 与 Linux 桌面 systemd user unit 自动迁移旧配置（Linux 保留独立无界面 `/usr/local/bin/deskpeer-agent` 不越权覆盖），`selfupdate_swap.go` 放行桌面升级清理退役 `deskpeer-agent`（无界面独立 `deskpeer-agent` 自更新仍由 `runningExe` 保护）。
- **原因**：2026-12-16 Windows 用户火绒安全日志实录静态误杀独立 `deskpeer-agent.exe`（`Backdoor/Agent.oi`）；2026-12-17 维护者进一步明确要求 macOS 与 Linux 桌面端同步合入主程序，消除 `DeskPeerAgent.app` 双 TCC 身份、双二进制体积膨胀与三端架构割裂。
- **证据**：2026-12-16 火绒安全日志截图（`Backdoor/Agent.oi`，ID `A159F2C17685750E`）与 2026-12-17 macOS `lsappinfo` 实测（`NSApplicationActivationPolicyAccessory` 保持 `type="UIElement"` 零重复 Dock 图标且 `CFBundleIdentifier` 归属单一 `DeskPeer.app`）；实现与测试覆盖 `internal/agentapp/`、`internal/autostart/`、`internal/permission/permission_darwin.go`、`internal/updatecache/selfupdate_swap.go`、`cmd/deskpeer/{main,managed_agent*,mac_permissions*,account_sync,host_health,i18n}.go`、`cmd/deskpeer-service/`、`cmd/deskpeer-buildprep/`、`mygo.json`、`packaging/macos/deskpeer.entitlements.plist`、`Makefile` 与 `.github/workflows/release.yml`。
- **Seen**：2×（2026-12-16、2026-12-17）
- **正确做法**：所有桌面端（Win/macOS/Linux）统一走单主程序多模式（`DeskPeer --agent`），无界面 Linux/OpenWrt 服务器继续由独立 `cmd/deskpeer-agent` 薄入口构建；凡新增受控端子命令或孤儿/锁抢占逻辑，均统一经 `internal/autostart` 校验 `--agent` 边界。

### L-174 原生视频直出层覆盖 MyGo 自绘浮层：会话顶栏 Tooltip 必须在显示帧隐藏/同步原生 presenter，不能直接依赖默认 `.Tooltip`

- **规则**：Windows D3D11 子 HWND / macOS CAMetalLayer 位于 MyGoSurface 之上，凡与视频舞台重叠的 MyGo 浮层（Tooltip/Popover/Toast/拖拽提示）都必须纳入 `isVideoStageOccluded` / `occludedUIPart` 遮挡判定并在 MyGo 绘制前完成 `syncPresentedSurfaceToBitmap` + `hideNativePresenter`。会话顶栏（12T / N4）的 Tooltip 统一通过 `kit.TooltipWithVisibility`（`sessionChromeTooltip` / `sessionTooltip`）在 `ui.TooltipBase` 回调中把当前帧 `chromeTooltipVisible` 置位；`sessionView` / `renderN4SessionView` 每帧先按上一帧判定刷新遮挡并清零，构建后再次调用 `handleOccludedPresenterBeforeHide`，使 presenter 在绘制 Tooltip 前隐藏、提示消失后恢复。
- **原因**：2026-12-16 用户反馈“鼠标放上去之后有悬浮提示，但是被画面遮挡住了”——会话顶栏位于窗口最上方，MyGo 默认 Tooltip 因上方无空间翻到按钮下方，正好落入原生视频直出层的矩形区域；MyGo 自绘 Tooltip 在 MyGoSurface 上，而原生 presenter 子 HWND / CAMetalLayer 始终盖在 MyGoSurface 之上，导致提示不可见。
- **证据**：2026-12-16 用户截图（`macmini.local` 远控窗口顶栏「显示 / 操作」区域）；旧代码在 `TestSessionTopBarTooltipYieldsNativePresenterInAllDesktopThemes` 中 presenter 保持可见而 FAIL；修复后 12T / N4 / 极简三主题均 PASS（`cmd/deskpeer/session_chrome_tooltip_test.go`，另含 `TestSessionTooltipKeepsButtonAccessibleDescription`）。
- **Seen**：1×（2026-12-16）
- **正确做法**：会话内新建任何可能覆盖视频区域的 MyGo 浮层都不能直接依赖裸 `.Tooltip`；改用 `kit.TooltipWithVisibility` 或纳入对应遮挡缓存，并保证“先同步位图、后隐藏 presenter、绘制前生效、离开后恢复”。

### L-175 12T 共享几何滑块不得与激活项外层重复绘制同一描边（避免 2px 双层选中效果）

- **规则**：使用 `render12TMatchedThumb` / `motion.ApplyMatchedThumb` 叠加共享几何滑块时，可见的选中背景与描边只能由其中一层负责：若外层激活项已用 `Border(1, token)` 绘制选中描边，则滑块必须传 `hasBorder=false` 只负责背景滑移；若滑块带 `hasBorder=true`，外层激活项必须使用透明占位边框与透明背景并确保滑块几何与外层对齐。禁止外层激活项与滑块使用相同 `Border`/`Radius` 同时绘制可见描边。
- **原因**：MyGo 子节点的绝对定位以父级 padding box 为基准，外层 `Border(1)` 会内缩内容区 1px；`ad60365f` 给既有带 `AccentBorder` 的 12T 会话标签叠加了同样带 `AccentBorder` 的匹配滑块，导致外层 1px + 滑块 1px 紧邻叠成 2px 深蓝描边，圆角处形成肉眼可见的“双层选中”效果。
- **证据**：2026-12-16 用户会话标签栏截图（激活标签 `macmini.local` 呈双描边）；像素单测 `Test12TActiveSessionTabRendersSingleAccentBorder` 在旧代码上测得顶部激活描边连续 2px `#3730A3`（FAIL），修复为滑块 `hasBorder=false` 后为 1px（PASS）。
- **Seen**：1×（2026-12-16）
- **正确做法**：新增或调整 12T 匹配滑块控件时，明确由外层或滑块单方承担可见描边，并用 `tt.Image()` 像素单测断言直边处描边厚度为 1px。

### L-176 12T 选中标签/芯片必须使用三端统一的 AccentSoft 柔和强调令牌，禁止用深色 AccentBorder 给白底卡片描硬边

- **规则**：12T 会话标签、分段控件、文件管理标签等“选中态胶囊/芯片”必须使用 `AccentSoft` 填充 + `AccentSoftBorder` 1px 柔和描边 + `AccentOnSurface`（或 `Accent`）前景色；高对比度模式下描边改用 `ControlBorder`。`AccentBorder` 仅用于实心 `Accent` 填充按钮/主操作按钮的边框，禁止用于白色或浅色底的选中标签描边。
- **原因**：桌面 12T 会话标签此前在 `CardBG` 白底上直接使用深色 `AccentBorder`，在浅色主题下形成高对比深蓝硬框（深色主题下为亮桃色硬框），与 12T 其余选中控件及 Android/iOS 12T 的选中标签样式不一致，用户反馈“这个选中效果好奇怪看着”。移动端 12T 的 `accentSoft + accentBorder + accent` 选中胶囊对应桌面端即 `AccentSoft + AccentSoftBorder + AccentOnSurface`。
- **证据**：2026-12-16 用户会话标签栏修复后截图反馈；对照 Android `FileManagerScreen.kt` `ClassicPaneTabPill`、iOS `DeskPeerSegmented.swift` 与 `ThemeStyleTwelveT.swift` chip recipe（selectedFill `.accentSoft` / selectedBorder `.accentBorder`[#C2C5FA/#6B4429] / selectedForeground `.accent`）；像素单测 `Test12TActiveSessionTabRendersSingleAccentBorder` 断言选中填充为 `AccentSoft` 且描边为 `AccentSoftBorder` 1px。
- **Seen**：1×（2026-12-16）
- **正确做法**：桌面 12T 新建或调整选中态胶囊/标签时，先核对移动端 12T 的 `selectedFill / selectedBorder / selectedForeground` 语义映射（`AccentSoft / AccentSoftBorder / AccentOnSurface`），高对比度走 `ControlBorder`，并用离屏截图在 12T/极简浅深四套 palette 下核对观感。

### L-177 macOS 锁屏采集固定延迟调度与未标记 polling capture 会把 30fps 新鲜帧拖成 17.5fps 并补发 42fps 重复帧

- **规则**：`LockedDisplayStream.runCaptureLoop` 必须按“采集开始/计划槽位”推进下一帧截止时间（采集耗时超过 interval 时钳位到 captureEnd 立即续采，长时间落后重锚），禁止在采集结束后再 `Add(interval)`；`lockedDarwinNativeCaptureSource` 必须实现 `IsPollingCapture() bool { return true }`，让原生管线按轮询源处理（连续新鲜帧期间不补 60fps 合成重复帧、仅在 250ms 无新帧时发保活帧），并豁免 polling 源的 “below target fps” 告警。
- **原因**：2026-12-16 用户 Windows 控 Mac 锁屏卡顿诊断显示 `videotoolbox (cgdisplay) · 60.0 fps / 60 target (fresh 17.5 / repeat 42.0, empty 0)`。`runCaptureLoop` 在 `captureFn` 结束后才 `nextAt = now.Add(interval)`（30fps 的 33.3ms 间隔 + 实际约 23.8ms 的 CGDisplayCreateImage/CGContextDrawImage 耗时 = 57.1ms → 17.5fps）；同时锁屏源缺少 `IsPollingCapture()`，native 管线仍按 60fps damage-driven 源补发约 42fps 真实编码的重复帧，既浪费编码/码率，又把真实 17.5fps 伪装成 60fps 流并延迟新鲜帧处理。
- **证据**：2026-12-16 用户会话 `0c949f935d8ecfe0da806d837e3b3827` 诊断（fresh 17.5 / repeat 42.0、encode 6.2/10.1ms、capture 12.8ms、presented=4157/dropped=0）+ 代码对照 `internal/capture/stream_locked_darwin.go:403-431`、`internal/agentapp/video_native_capture_darwin.go:288-355`；新增 `TestLockedCapturePacer*`、`TestLockedDisplayStreamCaptureLoopKeepsTargetCadenceWithSlowCapture`、`TestNativeEncoderBelowTargetFPSExemptsPollingCapture` 回归测试。
- **Seen**：1×（2026-12-16）
- **正确做法**：新增轮询型采集源必须实现 `IsPollingCapture()`，并按 L-171 的起始时间节拍模型调度；锁屏兼容采集继续保留 30fps 上限（单帧 CGDisplay 快照约 24ms，强行 60fps 只会得到 1/2 VBlank 抖动），真机验收需确认 fresh 接近 30、repeat 接近 0 且解锁切回 SCK 正常。

### L-178 多显示器切换必须直接展开为会话标签栏显示器 Tab，不能继续藏在“显示”弹窗里，且会话计数/关闭语义不得按视觉 Tab 数计算

- **规则**：桌面控制端（12T / N4 / 极简）检测到被控端上报多个显示器时，必须在会话标签栏为每台显示器生成独立标签（单会话仅显示“显示器 N”，多会话才附加设备名前缀），点击标签直接切换同一 `controllerSession` 的 `selectedMonitor`；不得为每块屏幕新建 WebRTC 连接，也不得在会话标签栏与“显示”菜单重复放屏幕切换列表。关闭任一显示器标签必须明确表示关闭整条远程会话（工具提示“关闭会话”），窗口标题、会话入口徽标与“关闭全部会话”弹窗必须按真实会话数 `SessionCount` 计数而非视觉 Tab 数；`ControlMonitors` 更新后必须刷新 `tabsVersion`，N4 舞台 Key 使用 `ActiveSessionID` 避免同会话切屏重建舞台。
- **原因**：2026-12-16 用户反馈“被控端有多个显示器时不期望点击显示打开菜单去切换屏幕，应该直接新 Tab 标签在那就好了”。屏幕列表藏在“显示”弹窗里操作路径长；若为了显示器 Tab 新建多个 WebRTC 会话，会违反同设备单桌面会话约束并放大带宽/并发消耗；若按 `len(Tabs.Items)` 统计会话，多显示器会让“关闭全部会话”弹窗和窗口标题数量翻倍；若直接使用“设备名 · 显示器 N”作为所有场景的标签标题，单会话下 196px 会话标签会出现“宿主被中间截断”的观感问题。
- **证据**：2026-12-16 用户 Windows 控 Mac 12T 会话截图（“显示”弹窗红框圈出屏幕列表）；新增回归测试 `TestMultiMonitorDesktopSessionShowsDisplayTabsAcrossThemes`、`TestDisplayPopoverNoLongerRendersMonitorPickerAcrossThemes`、`TestControlMonitorsRefreshesDisplayTabsAndFollowsPrimary`、`TestMultiMonitorTabAudioAndCloseMapToOwningSession`、`TestCloseAllTabsModalCountsSessionsNotDisplayTabs`、`TestSelectingBackgroundDisplayTabActivatesSessionAndDisplay` 与 `TestMultiMonitorDisplayTabsWorkInFullscreenCapsules` 均通过；离屏渲染 12T / N4 / 极简浅深六套截图确认单会话标签宽度与选中态正常。
- **Seen**：1×（2026-12-16）
- **正确做法**：把派生显示器 Tab 的 ID 映射、标题规则、选中与关闭/音频映射集中放在独立文件（`cmd/deskpeer/session_monitor_tabs.go`），`buildSessionTabsState` 保持只读投影；新增多显示器 UI 时同时断言视觉 Tab 数、真实会话数、后台会话切屏激活、全屏胶囊点击、关闭标签行为和 `ControlMonitors` 刷新。

### L-179 移动端呼出系统输入法禁止展示底部 PC 键遮挡条，直接点击远端输入框必须经点击门控自动呼出纯输入法

- **规则**：Android（12T/极简 `SessionScreen` 与 N4 `N4SessionScreen`）和 iOS（12T/极简 `SessionView` 与 N4 `N4SessionView`）在呼出系统输入法时，无论入口是直接点击远端输入框、悬浮球/工具栏键盘按钮、三指上滑还是锁屏“呼出密码框”，都**只挂载无界面系统 IME 桥接**（Android `RemoteSystemImeHost` / iOS `SystemImeBridgeField`，清空 iPad `inputAssistantItem` 快捷栏并在锁屏态自动启用 `directInput` 防止密码候选词滞留），**严禁**在屏幕底部或键盘上方渲染遮挡画面或悬浮输入法的 PC 键横条（`InlineKeyboardBar` / `InlineKeyboardAccessoryBar`）；同时，用户在画布单击远端输入框必须通过点击门控状态机 `RemoteImeAutoTrigger` 自动呼出/重新呼出系统输入法（直接触控兼容点击后异步到达的 `cursor.shape == "text"`、原位重点击与远距误触取消；触控板仅点击触发，悬停滑过文本绝不误弹）；当停靠式系统/第三方键盘（如 iOS 豆包输入法横竖屏键盘、Android 停靠键盘）遮挡视频底部时，必须按点击光标位置计算 `computeKeyboardViewportLift` 同步上移视频视口与触控/光标坐标映射（忽略悬浮键盘，且不得把整屏缩成不可读小条；iOS 视频舞台外层 `GeometryReader` 必须声明 `.ignoresSafeArea(.keyboard)` 防止 SwiftUI 自动压扁舞台，`MetalVideoView` 必须保存 `lastKeyboardFrameInScreen` 并在 `layoutSubviews`/`reapplyZoomTransform` 中经 `window.convert(kbScreenFrame, from: nil)` 动态重算重叠以兼容 N4 竖屏分屏触控板收起与 `keyboardDidChangeFrameNotification` 第三方输入法二次变高，对 iPhone 传 `isPhone: true` 防止横屏灵动岛安全区窄键盘被误判为 iPad 悬浮键盘；且在 `remoteScreenLocked == true` 锁屏态通过 `effectiveKeyboardFocusNormY` 将锚点下限钳到远端 OS 密码框区域——Windows/Linux `0.68`、macOS `0.86`——确保点击“呼出密码框”或悬浮球唤起键盘时不会因未点击画布而零上移），悬浮球保持可见并提供键盘收起/切换入口（Android 同时通过 `WindowInsets.ime` 显隐边沿与 `onKeyPreIme` Back 键及 `requestSeq` 兼容停靠键盘与悬浮键盘）。
- **原因**：2026-12-16 用户反馈点击远端输入框时底部“直输/密码/Ctrl/Alt”横条自动弹出并遮挡画面；`228069b2` 误以“彻底禁止点击输入框呼出输入法”一刀切处理，既未移除手动呼出输入法时的底部遮挡横条（在 Android 悬浮输入法与 iOS 横屏豆包输入法下尤为明显），又导致用户 2026-12-22 实机直接点击远端输入框无法呼出输入法；同时 iOS `MetalVideoView` 此前 `.ignoresSafeArea()` 固定铺满键盘后方且无键盘视口上移，导致 iPhone 横屏打开豆包输入法时，上方旧 `InlineKeyboardAccessoryBar` + 下方占屏 ~70% 的停靠键盘将远端输入框彻底埋在键盘后方无法使用；随后同日锁屏实测又暴露 iOS 锁屏界面画面未上移仍遮住密码框：外层 `GeometryReader` 未忽略 `.keyboard`、N4 竖屏分屏板收起前缓存了过期的 `keyboardOverlapHeight = 0`、横屏安全区内缩键盘触发 `< 0.85` 悬浮判定，且点“呼出密码框”未点击画布导致 `lastCursor.y` 停留在 `0.5` 算出 0 上移或上移不足。
- **证据**：2026-12-16 用户反馈；2026-12-22 用户 Android 控 Mac 实机截图与 iOS 横屏豆包输入法实机截图（iOS 上方旧 `InlineKeyboardAccessoryBar` + 下方高键盘几乎遮满整屏且远端输入框被埋在键盘后）；由 `RemoteImeAutoTriggerTest.kt`、`TouchGestureMathTest.kt`、`DeskPeerCoreTests`/`DeskPeerCoreVerify` 与 `internal/repoguard/mobile_keyboard_mode_test.go` 守卫（旧代码 FAIL、修复后 PASS）。
- **Seen**：2×（2026-12-16、2026-12-22）
- **正确做法**：将“系统输入法输入”与“快捷组合键条（已收纳于控制栏 HUD）”彻底解耦：呼出输入法只展示纯系统 IME、绝不附带底部 PC 键横条；点击远端输入框统一走双端同构 `RemoteImeAutoTrigger` 门控并驱动 `requestSeq`/`focusTrigger` 保证停靠与悬浮键盘均可稳定呼出与再次呼出。

### L-180 仅安装 Codex 桌面客户端时也必须通过客户端内置 CLI 识别 Codex 与客户端会话

- **规则**：`internal/agentcli` 的 Codex 探测不能只查 PATH 与独立 CLI 安装目录。Windows 必须从 HKCU AppModel `Packages` 的 `PackageRootFolder`（普通用户无法枚举 `Program Files\WindowsApps`）定位 `OpenAI.Codex_*` MSIX 包，并在 LocalSystem/管理员可枚举 `ProgramFiles\WindowsApps` 时回退扫描，映射到 `<PackageRoot>\app\resources`（按包版本降序）；同时覆盖 `%LOCALAPPDATA%\Programs\Codex\resources`、`%LOCALAPPDATA%\Codex\resources` 与 macOS `~/Applications/Codex.app/Contents/Resources`。仅安装 Codex 桌面客户端、未单独安装 CLI 时，`Detect` 仍须将 `codex` 标为可用，并继续读取 `~/.codex/state_<N>.sqlite`/`thread_history_<N>.sqlite` 中 `origin=client` 的客户端会话。
- **原因**：2026-12-16 用户反馈“远程 Agent 模式的时候，如果没有装 CLI、只装了 Codex 客户端，也要能识别，而不是只能识别 CLI 的会话”。Windows Codex 桌面客户端以 MSIX 安装在 `Program Files\WindowsApps\OpenAI.Codex_<version>_...\app\resources\codex.exe`，普通用户无权枚举 `WindowsApps`，该路径也不在持久化 PATH 中，导致 `codex` 被判为未安装，控制端只能选到其他 CLI 而看不到 Codex 客户端会话。
- **证据**：2026-12-16 本机实测 `codex.exe` 位于 `C:\Program Files\WindowsApps\OpenAI.Codex_26.1212.4238.0_x64__2p2nqsd0c76g0\app\resources\codex.exe`（`--version` 输出 `codex-cli 0.178.0-alpha.5`）；HKCU AppModel `Packages\OpenAI.Codex_26.1212.4238.0_x64__2p2nqsd0c76g0` 含 `PackageRootFolder`；剥离 PATH 中 Codex 目录后 `Detect` 仍返回 `Available=true` 且能力探测成功；新增 `TestCodexAppxResourceDirsOrdersNewestAndSkipsOtherPackages` 与 `TestExtraSearchDirsIncludesCodexClientBundledLocations`。
- **Seen**：1×（2026-12-16）
- **正确做法**：跨平台 Agent 探测必须把“独立 CLI”和“桌面客户端内置 CLI”一视同仁地纳入搜索目录，并区分普通用户（注册表 `PackageRootFolder`）与 LocalSystem/管理员（枚举 WindowsApps）两种可访问性；客户端会话与 CLI 会话统一通过 Codex SQLite/rollout 扫描与 `origin` 标签呈现，不能用二进制可用性反向过滤历史。

### L-181 FFmpeg wallclock+VFR 的 Y4M 集成测试必须等待编码器启动并留足帧间隔

- **规则**：使用 `-use_wallclock_as_timestamps 1` 与 `-fps_mode vfr` 的真实 FFmpeg Y4M stdin 集成测试，必须在写入帧前等待编码器进程启动并阻塞在 stdin（当前测试预热 500ms），且相邻帧间隔要显著大于目标帧间隔（当前 100ms）；失败断言必须附带 stderr。
- **原因**：wallclock 时间戳在 FFmpeg 读取输入包时采样；若 FFmpeg 启动慢，测试写入的多个帧先堆积在 stdin 管道中，随后被连续读入并获得相同/过近时间戳，`-fps_mode vfr` 会为消除重复时间戳丢弃一帧，导致与产品逻辑无关的 `2/3 frames` 假失败。
- **证据**：2026-12-16 本地 `go test -count=20 -run TestVideoRawAndY4MPipePreserveFrameZero ./internal/agentapp` 出现 7 次失败（另一次 `-count=50` 出现 1 次），stderr 为空；临时诊断在 4 个并发进程下于第 32–87 次迭代复现且输出 IVF PTS 恒为 `[0 1]`，0ms 间隔可立即稳定复现；改为 250ms 启动等待 + 50ms 帧间隔后 4×50 次并发运行通过，随后再放宽到 500ms 启动等待 + 100ms 帧间隔并做 4 路并发重复验证。
- **Seen**：1×（2026-12-16）
- **正确做法**：真实编码器集成测试应显式同步进程启动与输入节奏，不把测试端的管道背压/调度抖动当成编码器丢帧回归；若需验证 Frame #0 不被 `-fflags nobuffer` 丢弃，保持真实生产参数并给足启动与帧间隔余量。

### L-182 采集泵测试不得用毫秒级 `context.WithTimeout` 同时充当取消信号与断言窗口

- **规则**：`pumpDarwinFramesWithSeed`、`pumpDXGIFramesWithSeed` 等采集泵的暖缓存单元测试，必须通过可观测事件（如首次管道 `Write` 完成后的 `onWrite` 回调）显式取消上下文；`context.WithTimeout` 只作为 10s 级防挂死兜底，禁止再用 35–50ms 的真实超时来驱动正常退出。
- **原因**：采集泵在 `ReadFrame` 返回 `readErr` 后会先判断 `ctx.Err() != nil`，若超时已到便直接返回 `nil, nil, nil`；高负载 CI runner 上 50ms 可能在进入循环或首次 `ReadFrame` 前就到期，导致 `expected capture readErr to be reported` 假失败并阻断 `release.yml` 的 `macos` job。
- **证据**：2026-12-16 release run `49843067385` attempt 2 的 `macos` job `153605887763`（`Test and vet`）：`video_rtp_darwin_test.go:466: expected capture readErr to be reported`；同测试 run #1/#2 以及 Windows 兄弟测试 `TestDXGIWarmCaptureCacheReusesSeedsAndInvalidates` 仍使用 40ms/35ms 超时。改为写入回调取消后，Windows 版本 `go test -count=50` 稳定通过，darwin 测试完成交叉编译校验。
- **Seen**：1×（2026-12-16）
- **正确做法**：让取消发生在目标行为已经完成之后（例如首次写入回调内），并以 `-count=50` 压测验证稳定性；时间超时只做数量级余量保护，不与业务断言共用同一个毫秒窗口。

### L-183 Windows ConPTY 创建子进程必须设置 `STARTF_USESTDHANDLES` 且保持三路标准句柄为零，防止继承父进程重定向的 `NUL` 输入导致所有 Shell 立刻 `exit 0`

- **规则**：`internal/terminal/pty_windows.go` 通过 `CreatePseudoConsole` + `PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE` 启动子进程时，`StartupInfoEx.StartupInfo.Flags` 必须设置 `windows.STARTF_USESTDHANDLES` 且保持 `StdInput`/`StdOutput`/`StdError` 全为 `0`（对齐微软 `microsoft/terminal` `ConptyConnection::_LaunchAttachedClient`）。禁止省略 `STARTF_USESTDHANDLES`，也禁止把 ConPTY 管道端句柄误填入 `StdInput`/`StdOutput`/`StdError`。
- **原因**：当宿主进程自身标准句柄被重定向到非控制台句柄时（例如桌面端托管的用户态 `managed-agent` 将 `Stdin=nil`→`NUL`、`Stdout=io.Discard`、`Stderr=managed-agent-stderr.log`），Windows `NtCreateUserProcess` 在 `bInheritHandles=false` 且未设置 `STARTF_USESTDHANDLES` 时仍会把父进程的非控制台标准句柄复制到子进程，而 ConPTY 仅关闭控制台类型句柄（`microsoft/terminal#11276`）。结果 `conhost.exe` 刚发出 OSC 0 窗口标题，`pwsh.exe`/`powershell.exe`/`cmd.exe` 就立刻从 `NUL` 读到 EOF 并退出码 `0`，终端只显示 `[终端已退出: 0]`。
- **证据**：2026-12-17 用户在 `DESKTOP-P68O8P6` 用户态被控进程下连接远程 Shell，PowerShell 7 / Windows PowerShell / CMD 均在发出标题栏 `管理员: ...pwsh.exe` 后立即显示 `[终端已退出: 0]`；对照 `microsoft/terminal/src/cascadia/TerminalConnection/ConptyConnection.cpp:34-36` 与 issue `#11276`；新增跨平台 AST 守卫 `TestWindowsConPTYStartupInfoUsesStartfUseStdHandles` 与 Windows 单测 `TestBuildConPTYStartupInfoSetsStartfUseStdHandlesWithZeroStdHandles`（旧代码 FAIL，修复后 PASS）。
- **Seen**：1×（2026-12-17）
- **正确做法**：凡是在 Windows 上以 ConPTY 启动交互终端或 CLI 进程，统一经 `buildConPTYStartupInfo` 构造 `STARTUPINFOEX`，确保服务态（无重定向句柄）与用户态托管进程（重定向至 `NUL`/`io.Discard`/日志文件）行为完全一致。

### L-184 D3D11 `VideoProcessorBlt` 叠加光标流必须将源/目标矩形严格裁剪到纹理边界内（NV12 对齐偶数）并具备 1-stream 回退，防止锁屏/边缘光标触发 `0x80070057` 死循环

- **规则**：`internal/media/capture_d3d11_windows.go` 在 `convertBGRAtoOutputOnWorker` 启用光标流（stream 1）前，必须通过 `clipD3D11CursorRects` 将光标 `DestRect` 严格裁剪到 `[0, dstW]×[0, dstH]`（NV12 输出对齐到偶数边界）并同步按比例裁剪 `SourceRect` 到 `[0, ptrW]×[0, ptrH]`、同时调用 `VideoProcessorSetStreamSourceRect` (`vtbl[30]`) 与 `VideoProcessorSetStreamDestRect` (`vtbl[31]`)；若光标完全越界则跳过 stream 1；若 2-stream `VideoProcessorBlt` 仍失败，必须立即以 `streamCount=1`（仅桌面流）重试，避免因光标合成导致整帧失败。
- **原因**：此前 `scaleD3D11CursorDestRect` 返回未裁剪坐标，锁屏初始或鼠标贴边/负热点时产生负值或超出 `2560×1440` 的 `DestRect` 且未设置 stream 1 `SourceRect`，NVIDIA D3D11 驱动直接返回 `E_INVALIDARG (0x80070057)`；又因锁屏态首帧前错误被归为 `errVideoCaptureTransient`，导致被控端每 ~900ms 无限重启 DXGI+NVENC 且黑屏无帧，直到鼠标移回屏内才恢复。
- **证据**：2026-12-17 `DESKTOP-P68O8P6` `managed-agent.log` lines 437–552 连续 30+ 次 `native hevc capture locked before first frame: VideoProcessorBlt failed: 0x80070057`，鼠标移动后 09:05:04 立刻正常产出 166 帧；新增 `clipD3D11CursorRects` 边界/越界/NV12 偶数对齐单测与 `TestWindowsD3D11CaptureCursorRectClippingAndFallbackABI`（旧代码 FAIL，修复后 PASS）。
- **Seen**：1×（2026-12-17）
- **正确做法**：任何传入 D3D11 `VideoProcessorSetStreamSourceRect`/`DestRect` 的动态矩形都必须先做纯函数边界裁剪与单测覆盖，并把非必需叠加层（光标）放在可降级为 1-stream 的路径上。

### L-185 禁止非系统用户态进程在 `force` 模式下抢占在线 `LocalSystem` 服务锁，且 `mygo dev` 关闭窗口不得停止本机已安装的生产 `DeskPeerService`

- **规则**：(1) `internal/agentapp/instance_lock.go` 的 `shouldReplaceLockHolder` 在 `replaceLockModeForce` 分支同样必须拦截 `!self.IsSystem && holder.IsSystem && !holder.ShareOnly`（仅允许 `LocalSystem` 自身、已登出 `ShareOnly` 服务或服务卸载停服后接管）；(2) `cmd/deskpeer/close_behavior.go` 的 `isBackgroundServiceRunning()` 在 `appIsDev() && !isWindowsServiceRunningFn(a)` 时必须返回 `false`，防止开发窗口退出时调用 `stopWindowsServiceFn` 静默停掉本机生产 `DeskPeerService`；(3) `cmd/deskpeer-service` 收到 `svc.Stop`/`svc.Shutdown` 与子进程退出时必须在 `service.log` 记录停服与退出码。
- **原因**：2026-12-16 20:50:18 `DESKTOP-P68O8P6` 以管理员运行 `mygo dev` 时，登录流程调用 `startManagedAgentWithReplaceMode("force")` 通过无保护的 `replaceLockModeForce` 抢占并杀掉了刚升级 v0.1.37 且在线运行的 `LocalSystem` `DeskPeerService` 子进程（`old_pid=18700`）；随后 `DeskPeerService` 在 20:50:23 自动拉回子进程，但在 20:50:29 开发窗口关闭时 `quitCompletely()` 经 `isWindowsServiceProcessRunningFn(a)` 静默停止了生产 `DeskPeerService`（且 `service.log` 无停服日志），导致机器整夜停留在 `is_system=false` 的 dev 托管代理，次日锁屏无法自动解锁且切入 PIN 安全桌面时因 `OpenInputDesktop access denied` 黑屏。
- **证据**：2026-12-17 现场 `C:\ProgramData\DeskPeer\service.log` lines 5479–5483、`service-agent.log` lines 2165–2194、`managed-agent.log` lines 1–16 与 `deskpeer-agent.lock.meta`（`is_system` 缺失、`exe` 指向 `deskpeer-dev-agent`）；新增/收紧 `TestShouldReplaceLockHolder` 与 `TestDevBuildCloseDoesNotStopInstalledWindowsService`（旧代码 FAIL，修复后 PASS）。
- **Seen**：1×（2026-12-17）
- **正确做法**：保护 `LocalSystem` 系统服务优先权的规则必须同时覆盖 `stale` 和 `force` 两种抢锁模式；开发模式 `mygo dev` 不得在安装路径不匹配时操控或停止生产系统服务；SCM 停服和代理异常退出必须有明确日志落盘。

### L-186 Agent CLI 对话流必须通过双向 stdio 协议（ACP / stream-json control / app-server）承载实时工具授权与 AI 多选提问，不可依赖单向非交互 print 模式

- **规则**：Agent CLI 对话流模式在提供交互回调（`OnApproval` / `OnQuestion`）时，必须优先走各 CLI 的原生双向 stdio 协议：(1) Antigravity 走 `agy acp --stdio` 且必须在 `initialize.clientCapabilities` 声明 `elicitation: {form:{}, url:{}}`（否则 CLI 不会向模型暴露 `ask_question`），遇桌面端专属会话 `-32002` 等前置握手/续接错误时自动回退至传统 `agy --prompt`；(2) Claude Code 走 `--input-format stream-json --output-format stream-json --permission-prompt-tool stdio` 并先发送 `control_request.initialize` 以激活 `can_use_tool`（同时承载工具权限与 `AskUserQuestion`）；(3) Codex 走 `codex app-server --stdio`（处理 `item/*/requestApproval` 与 `item/tool/requestUserInput`）。Windows `CreateProcessAsUser` 启动器仅在 `needStdin=true` 时创建管道并清除父写端 `HANDLE_FLAG_INHERIT`、将子读端加入 `PROC_THREAD_ATTRIBUTE_HANDLE_LIST`，非交互命令/探针仍保留 `NUL` 标准输入。
- **原因**：传统单向 `--prompt` / `-p` / `exec` 模式没有返回通道供用户实时答复 CLI 运行中弹出的多选项权限确认（允许本次 / 本会话允许 / 写入配置永久允许 / 拒绝）或 AI 主动发起的 `ask_question` / `AskUserQuestion` / `request_user_input` 选择题，导致对话流里看不到确认卡片而只能切去原版 PTY 终端；同时在 `ApprovalBroker` 中对非 `agent_run` 动作误做粗粒度 `sessionAllow` 自动放行会绕过 CLI 自身细粒度前缀规则。
- **证据**：2026-12-17 用户反馈远程对话流不展示 CLI 命令多选项授权卡片与 AI 主动多选提问；本机实测 `agy 1.5.32`、`claude 2.1.346`、`codex 0.177.4` 双向协议并新增端到端假子进程测试 `internal/agentcli/interactive_stream_test.go`、宿主机通道测试 `internal/agentapp/agent_cli_cockpit_test.go`、桌面 12T/N4 无头 UI 测试 `cmd/deskpeer/agent_cli_interactive_test.go`、Android `AgentCockpitTest.kt` 与 iOS `DeskPeerCoreVerify` / `DeskPeerCoreTests.swift`。
- **Seen**：1×（2026-12-17）
- **正确做法**：新增或升级 Agent CLI 集成时，先实测该 CLI 的双向 JSON-RPC/stdio 能力探测标志（`CLICapabilities`）并统一映射到 `AgentApprovalRequest.Options`（含 `option_id`、`allow_always`）与 `AgentQuestionRequest`（单选 / 多选 / 推荐标识 / 自定义其他输入 / 跳过），确保桌面（12T / N4 / 极简）与移动端（Android / iOS）全端同步可用且在旧版 CLI 上平滑降级。

### L-187 唤醒网关（WoL Relay）必须隔离专用网关与普通主机回显、定期轮转刷新令牌，且发包与网卡探测必须覆盖多端口/接口绑定/物理有线自愈

- **规则**：(1) 常驻 `--wol-relay` 网关（OpenWrt / iStoreOS）必须每 24h 主动强制刷新一次 `refresh_token`（`runWoLRelayAuthKeepaliveLoop`），防止长连 WebSocket 超过 30 天 `RefreshTTL` 后一旦断线即静默永久 401；遇永久 401 或 `SIGTERM` 退出必须立刻落盘运行态并在 LuCI 展示红色过期横幅，且 `openwrt-init.sh` 需显式启用 `DESKPEER_REPLACE_LOCK_MODE=force` 与 `procd_set_param file` 并在缺失 `agent.json` 时仍可拉起；(2) `POST /api/v1/devices/{id}/wake` 必须支持 `X-DeskPeer-Local-Device-ID` 排除发起端本机同机代理（避免旧服务器/新服务器均兼容 `DisallowUnknownFields`），当账号存在在线专用 `wol_relay` 网关时禁止再把唤醒请求扇出到异地普通主机以免"绿色假成功"掩盖真实网关失败，并在响应中显式返回 `relay_role`、`offline_gateways`、`target_mac_wired` 与 `wired_mac_available`；(3) `internal/wol` 必须以 3 轮 × 30ms 间隔发送 UDP `:9` 与 `:7` 定向广播、接口绑定（Linux `SO_BINDTODEVICE` / macOS `IP_BOUND_IF`）的 `255.255.255.255:9/7` 及 L2 广播 + 目标单播（`0x0842`），过滤 `wan`/`pppoe`/软路由代理网卡（`nikki`/`passwall`/`openclash`/`easytier`/`wintun`）并保留局部失败告警；(4) Windows 网卡识别必须通过 `GetAdaptersAddresses` 区分 `IfType` 与硬件描述，剔除 Wi-Fi Direct（`本地连接*`/`Local Area Connection*`）、蓝牙与虚拟 TAP 网卡，保留未插线物理有线网口供用户预选，并在有线网口接入且获 IP 时自动自愈先前上报的虚拟或本机 Wi-Fi MAC（同时永不覆盖用户手工填写的非本机 MAC）。
- **原因**：用户反馈 Windows 关机后点唤醒完全无反应，CR 暴露出多处叠加失效链路：常驻网关 30 天未轮转 refresh token 导致静默离线、发起端本机 agent 自回显或异地电脑成功广播把真正离线的局域网网关掩盖为绿色成功提示、Windows 绑定了 Wi-Fi 或虚拟网卡 MAC（S5 关机后主板仅响应有线网口）、路由器端仅单发 UDP `:9` 且未绑定接口 `255.255.255.255`/L2 单播以及服务端 `wolReplyTimeout=2.5s` 过短。
- **证据**：2026-12-17 端到端 WoL 代码审查与全栈修复；新增回归测试覆盖 `internal/wol/wol_test.go`（3 轮间隔发包、`:9`/`:7`、接口绑定与权限降级、WAN/软路由排除、Windows 虚拟/未插线有线识别）、`internal/agentapp/wol_relay_test.go` & `openwrt_rpcd_test.go`（24h 令牌保活与 401 落盘、MAC 自愈与重连刷新、`save_config` 拉起停服服务、`test_wake` 诊断）、`internal/server/wol_test.go`（专用网关优先、自回显排除、离线网关与无线 MAC 诊断）、`cmd/deskpeer/wol_wake_test.go`（12T/N4/Minimal 网关选择与提示）、Android `WakeOutcomePolicyTest.kt` 及 iOS `DeskPeerCoreVerify` / `DeskPeerCoreTests.swift`。
- **Seen**：1×（2026-12-17）
- **正确做法**：凡是跨公网依赖局域网中继的异步控制指令（如 WoL），必须在协议响应中区分"专用中继节点"与"同账号普通终端"并如实透出离线节点与失败原因，桌面/移动端 UI 均提供明确的唤醒网关选择器与无线 MAC 风险提示，禁止把局部回退广播伪装成远端唤醒成功。

### L-188 Agent 工作区侧栏必须按当前 Agent 隔离，且不得把 Codex 信任表、主目录或 CLI 内部/临时目录识别为项目工作区

- **规则**：Agent CLI 侧栏项目树必须只接纳与当前选中 Agent 匹配的 `discovered_workspaces`（旧宿主缺少 `agent_ids` 时才兼容放行全部）；Codex 活动工作区来自 `state_<N>.sqlite` 活动线程、`sessions/*.jsonl`（含 `.jsonl.zst`）与 `.codex-global-state.json` 的 `local-projects` / `electron-saved-workspace-roots` / `active-workspace-roots`（同时兼容 `electron-owner-value:<key>:<owner>` owner-scoped 变体），`config.toml` 的 `[projects.*]` 仅是历史信任记录，不得当作项目清单导入；原生工作区发现与会话历史必须过滤用户主目录本身、CLI 状态目录（`~/.codex`、`~/.claude`、`~/.gemini`、`~/.grok`、`~/.dsh` 等）与 Claude `scratch-workspaces` 临时目录。只要宿主机返回了 discovered workspaces，侧栏不得再把全局 `allowed_roots` 当作项目文件夹铺开；`allowed_roots` 仅在旧宿主/空目录未返回任何 discovered workspaces 时兜底。Codex 归档会话（SQLite `archived=1` 与 `~/.codex/archived_sessions/*.jsonl`、`*.jsonl.zst`）必须做有界 zstd 解码并标记 `archived=true`，SQLite 活动/归档必须分两路独立限额查询以避免活动线程饿死归档行，且归档会话不得污染活动 discovered workspaces；左侧树默认只看 Active，提供 Active/Archived/All 归档过滤与 Show/Hide empty workspaces 过滤，归档模式下只展示归档会话所在工作区，`Hide empty` 仅隐藏 `SessionCount == 0` 的非当前工作区（不得误隐藏已有会话但明细尚未加载的工作区）。catalog 只携带活动会话，合并原生状态后过滤已归档项，客户端刷新 catalog 时必须保留已缓存的 archived 行，避免归档过滤在 `history_list` 返回前被清空。
- **原因**：Codex 会为每个曾被信任打开过的目录写入 `config.toml [projects.*]`，长期累积后包含大量已无会话的历史/临时目录；同时 Go / Kotlin / Swift 三端项目树此前只把 `matchesAgent` 用于父目录折叠，却仍把其他 Agent 的 discovered workspaces 与全局允许根全部渲染到当前侧栏，导致选 `agy` 或 Codex 时出现几十个空工作区，而 Antigravity 自身数据库里实际只有两个项目。Codex 的 owner-scoped 根目录与归档 rollout 若未区分活动/归档，还会把历史归档目录重新铺回默认树；Codex 归档 rollout 实际为 `.jsonl.zst` 压缩文件，若只按 `.jsonl` 扫描或恢复会漏掉归档会话，active-first 单查询限额也会在活动线程多时饿死归档行。
- **证据**：2026-12-17 用户反馈并附截图，要求排查“莫名其妙的都给识别出来了，实际上我 agy 就没有这么多工作目录”，并追加要求“0会话的工作区可以手动设置隐藏或者不隐藏……要能看每个agent归档的去过滤”；本机只读复现 `DiscoverNativeWorkspacesForHome` 返回 48 项（其中约 39 项为 Codex `config.toml` 0 会话信任目录），按 `selectedAgentID=agy` 调用 `BuildAgentProjectTree` 返回 47 个分组；进一步检查本机 `~/.codex` 有 835 个 `archived_sessions/*.jsonl.zst` 文件、SQLite 中 831 条 archived 线程，且 `.codex-global-state.json` 的 saved/active roots 位于 `electron-owner-value:*` 键。
- **Seen**：1×（2026-12-17）
- **正确做法**：Go `uibridge.BuildAgentProjectTree`、Android `AgentProjectTree.kt` 与 iOS `AgentProjectTree.swift` 同步按当前 Agent 过滤 discovered workspaces，并仅在 `discovered_workspaces` 为空时才回退铺开 `allowed_roots`；Codex 发现不再读取 `config.toml` 信任表，兼容 owner-scoped roots，并将 `archived` 作为统一历史字段由 SQLite（active/archived 分开限额查询）与 `archived_sessions`（`.jsonl` / `.jsonl.zst` 有界解码，恢复时优先 SQLite transcript）双来源填充；catalog 只带活动会话、合并原生归档状态后过滤，并在客户端刷新时合并保留已缓存的 archived 行，`history_list` 返回活跃/归档并保留配额；工作区、最近会话与 `history_list` 原生会话统一过滤主目录/CLI 状态目录/`scratch-workspaces`；桌面与移动端同步提供 Active/Archived/All 与空工作区过滤（仅隐藏 `SessionCount == 0` 的非当前工作区）并持久化桌面偏好，补充三端回归测试，覆盖跨 Agent 隔离、空 Agent 不泄漏允许根、归档过滤、zstd 归档、SQLite 归档配额与空工作区显隐。

### L-189 Agent CLI 自动审批必须真传 `approvalPolicy="never"` 且保底放行，审批卡片必须按时序内联折叠防刷屏，输入框必须经 `TextAreaBase.OnPaste` 支持快捷键粘贴图片/文件

- **规则**：
  1. **Codex `app-server` 自动审批与宿主机 `OnApproval` 保底**：`internal/agentcli/interactive_codex.go` 的 `mapCodexAppServerMode` 对 `"approve-for-me"` 与 `"full-auto"`（UI 显示为「自动审批」）必须返回 `sandbox="workspace-write", approvalPolicy="never"`（禁止误传 `"on-request"`，且不可依赖仅限 OpenAI 官方会话的 `approvalsReviewer="auto_review"` 导致自定义模型如 DeepSeek 退回 `"user"` 人工审批）；宿主机 `OnApproval` 统一经 `agentcli.ShouldAutoApproveInteractiveRequest` 对自动审批模式或 `safe_auto` 策略下的非高风险 `cli_permission` 以 `allow_once` 自动放行（高风险命令仍人工确认，且绝不静默持久化 `allow_always`）；桌面端运行中禁用模式切换按钮并提示「当前轮次结束后可切换」，避免误导用户以为切换下拉框会改写已在运行的子进程。
  2. **审批/提问卡片按真实时序内联渲染并折叠连续已处理审批**：`agentMessageBlock` / `uibridge.AgentMessageBlock` 必须记录 `"approval"` 与 `"question"` 块并在插入前断开相邻文本块；桌面端（N4 / 12T）统一按 `uibridge.BuildAgentMessageTimeline` 交错渲染文本、待处理审批、已处理审批与提问卡片，禁止把全部审批卡片堆到整条回复最底部；单条已处理审批渲染为单行紧凑条（iOS `N4AgentApprovalCard` 同步紧凑化），连续 `>= 2` 条已处理审批（跨 `"tool"` 块合并）默认折叠为一条可点击展开的摘要行（如「已批准 N 项权限 ▸」），彻底消除单轮多次授权刷屏。
  3. **Agent 输入框快捷键粘贴图片/文件必须走 `TextAreaBase.OnPaste` 与 `Services.ReadClipboardData`（含运行中草稿态）**：桌面端 N4（`agent_composer.go`）与 12T（`session_agent_view.go`）必须在输入框挂载 `.OnPaste` 并在非输入框焦点态配合 `c.OnShortcut(ui.Cmd, ui.KeyV, ...)` 经 `uibridge.TryPasteAgentClipboardMedia` 读取 `transfer.FileList`（优先存在的本地常规文件，避免误把 Finder 文件图标 TIFF 当截图）与 `transfer.PNG`（自动转换 macOS TIFF 与 Windows DIB）；工具栏「粘贴截图」按钮同步优先走 `ReadClipboardData`，且允许在当前轮次运行中继续粘贴/添加下一轮待发附件（仅禁用发送按钮）。
- **原因**：2026-12-18 用户实测 Windows 被控端 `DESKTOP-P68O8P6` 的 Codex CLI 连续反馈 3 处交互缺陷：（1）选了「自动审批」仍对每条 `pwsh.exe` 读文件命令逐条弹黄卡要求手动确认（`mapCodexAppServerMode` 把 `approve-for-me`/`full-auto` 硬编码为 `"on-request"`，叠加 `OnApproval` 忽略模式与策略）；（2）10+ 条已通过的审批卡片全部固定堆在回复最下方刷屏且与每步文字脱离；（3）在输入框按 `Cmd+V`/`Ctrl+V` 粘贴截图毫无反应（`TextAreaBase` 未挂 `.OnPaste`，且运行中还禁用了附件/粘贴按钮）。
- **证据**：2026-12-18 用户实机截图 3 张 + 本机 `codex-cli 0.177.4` `app-server` 探针确认 `"on-request"` 默认 `approvalsReviewer="user"`、`"never"` 直接生效；新增回归测试 `TestInteractiveCodexAppServerAutoApprovePassesNeverPolicy`（旧代码 FAIL，修复后 PASS）、`TestApprovalGateAndBroker`、`TestAgentAutoApprovePolicyHelperSkipsPromptForAutoModeAndSafeAuto`、`TestBuildAgentMessageTimelineInterleavesChronologicallyAndGroupsResolvedApprovals`、`TestAgentApprovalsFollowChronologicalTimelineAndCollapseWhenResolved`（N4/12T 验证纵坐标严格按时序且默认折叠防刷屏）与 `TestAgentComposerCmdVPastesImageAndFilesInN4And12T`（N4/12T 验证空闲与运行中 `Cmd+V` / `paste` 粘贴 PNG 与文件、纯文本照常粘贴）。
- **Seen**：1×（2026-12-18）
- **正确做法**：新增交互式 CLI 模式映射时必须用真实 CLI schema/探针核验线缆字段；对话流中的交互卡片必须纳入统一时序 `Blocks` 并对历史已完成项默认紧凑/折叠；MyGo 文本输入拦截图片/文件粘贴统一使用 `.OnPaste` + `Services.ReadClipboardData(transfer.FileList, transfer.PNG)`（禁止只在 `OnTextKey` 拦截，以免被 macOS Edit→Paste 菜单截胡）。

### L-190 Windows 上 `DeskPeerService` 未安装或已停止时禁止静默降级并掩盖状态：启动/恢复/更新/退出重开后须做一次性 UAC 自愈，控制端不得引导手动去设置开启且需隐藏冲突的锁屏按钮

- **规则**：
  1. **启动 / 恢复会话 / 在线更新重启 / 退出后重开时，检测到 `DeskPeerService` 为 `Stopped`、`Starting` 或 `NotInstalled` 时均不得静默停留用户态 fallback**：`winlock.QueryServiceStatus` 必须把 `svc.StartPending`/`svc.ContinuePending` 映射为独立的 `ServiceStarting`（而非 `ServiceStopped`）；`cmd/deskpeer/win_service_recovery.go` 在 `startManagedAgentWithReplaceMode` 中通过 `shouldAutoRecoverWindowsService` 统一覆盖两种场景：（a）`ServiceStopped`/`ServiceStarting` 且匹配当前安装目录时，先经短暂确认窗（默认 `3s`，避开健康更新时 SCM `1s/2s/5s` 自重启间隙）复核，仍为 `Stopped` 则发起**严格一次性** UAC 提权启动（不再因先前「退出 DeskPeer」停服而永久跳过下次启动自愈）；（b）`ServiceNotInstalled` 且非 `mygo dev`、安装包包含 `deskpeer-service.exe` 时，立即发起一次 UAC 安装并启动（覆盖 `v0.1.23` 前升级、安装期取消 UAC 与免安装目录）。系统已锁屏（`IsSessionLocked()==true`）时先走用户态 fallback 保持可达，待解锁回到窗口后再做一次性恢复；手动卸载服务当次进程内不立即循环重弹。
  2. **用户取消 UAC 时严禁循环弹窗，但在主界面、托盘与设置页持续暴露降级态与一键修复入口**：`enableWindowsServiceWithMode` 在 `InstallServiceElevated` 失败/取消时绝不把 UAC 错误写入 `winServiceSyncErr`（避免误判为凭证同步失败）；`evaluateLocalHostHealth` 在 Windows 且 `(LocalTargetOnline || ManagedRunning)`（排除不匹配的 `mygo dev`）时无视 `LocalTargetOnline` 与 12s 宽限期，对 `ServiceStopped` 返回不可关闭的 `hostHealthWinServiceStoppedDegraded`（「启动服务」），对 `ServiceNotInstalled && WinServiceExeAvailable` 返回不可关闭的 `hostHealthWinServiceNotInstalledDegraded`（「安装并启动服务」），在 12T / N4 / Minimal 主界面、托盘菜单与 Tooltip 同步持久展示。
  3. **控制端去掉“去被控端设置中启用系统服务”的手动引导，并自动隐藏冲突的“呼出密码框”横幅**：`internal/agentapp/main.go` 与 Desktop（12T / N4 / Minimal）、Android（Legacy / N4）、iOS（Legacy / N4）统一将 `input_secure_desktop_required` 与 `input_sas_service_required` 改写为客观状态说明（提示远端系统服务未运行、重启远端 DeskPeer 后将自动恢复，同时兼容旧版 Agent 文案）；收到安全桌面拦截后置位 `remoteSecureDesktopBlocked`（跨三端），在锁屏横幅与操作菜单中自动隐藏会撞墙报错的「呼出密码框」，并在收到 `screen.lock_state(false)` 解锁后自动复位并清除过期的安全桌面告警。
  4. **严守安全边界与 `L-185` 隔离**：严禁放松服务 SDDL 权限或允许非提权进程绕过 UAC 启动服务；`serviceBinaryConfigMatchesCurrentInstall` 仅匹配同安装目录的 `DeskPeer.exe` / 退役同目录 `deskpeer-agent.exe`，`mygo dev` 或其他目录副本永不触碰/拉起生产 `DeskPeerService`，`LocalSystem` 锁保护（`shouldReplaceLockHolder`）与系统代理接管写出 `"is_system":true` 保持完整。
- **原因**：2026-12-18 用户实测 `DESKTOP-P68O8P6`（Windows `v0.1.40`）上 `DeskPeerService` 处于 `STOPPED`（疑似 `v0.1.38` 发布前的旧版 dev 流程停服遗留），后续在线更新与重启仅静默回退到用户态 `DeskPeer.exe --agent`，直到远程锁屏才黑屏报 `OpenInputDesktop access denied`；2026-12-21 用户截图反馈控制端仍弹出黄色「请在被控端「设置」中启用 DeskPeer 系统服务」，下方同时叠着「呼出密码框」蓝色横幅互相冲突，且旧 `L-190` 仍遗漏 `ServiceNotInstalled` 与「退出后再次打开不自动拉起」两个缺口。
- **证据**：2026-12-18 `DESKTOP-P68O8P6` 实机 `managed-agent.log`（`auto-unlock skipped` / `OpenInputDesktop access denied`）与 2026-12-21 控制端双横幅截图；回归测试覆盖 `cmd/deskpeer/win_service_recovery_test.go`（`TestShouldAutoRecoverWindowsServicePolicy`、`TestQuitDeskPeerThenRelaunchAutoRecoversStoppedWindowsService`、`TestNotInstalledWindowsServiceAutoInstallsOnceAndShowsPersistentDegradedAlertOnDecline`）、`cmd/deskpeer/host_health_test.go`（`TestEvaluateLocalHostHealthWindowsServiceNotInstalledDegraded`）、`cmd/deskpeer/session_input_test.go`、`cmd/deskpeer/session_screen_lock_test.go`（`TestSecureDesktopErrorHidesConflictingLockBannerAndClearsOnUnlock`）、`internal/agentapp/video_failure_test.go`、Android `RemoteErrorTextTest` 与 iOS `DeskPeerCoreVerify` / `DeskPeerCoreTests.swift`。
- **Seen**：2×（2026-12-18、2026-12-21）
- **正确做法**：任何具备“高权限服务 + 用户态降级”双形态的宿主机代理，都不能把“用户态进程在线”等价为“宿主机健康（`OK`）”；必须区分「完全离线（`Offline`）」与「降级在线（`Degraded`）」，对 `Stopped` 与 `NotInstalled`（含退出重开）提供有防抖且不循环的一次性自愈，对拒绝提权态提供持久可见的降级告警与一键恢复入口，并在控制端客观说明状态且隐藏相互冲突的操作按钮。

### L-191 远程 Agent CLI 对话流审批模式必须对外呈现统一三档语义外壳，并在宿主机按所选 CLI 映射为真实生效参数与风险分级放行

- **规则**：
  1. **三端统一三档 UI 外壳与规范 wire 值**：所有内置与自定义 Agent CLI（`agy`、`codex`、`claude`、`grok`、`gemini`、`deepseek`、Custom）统一对外暴露三档审批模式：`ask`（**请求批准** — 编辑外部文件和使用互联网时始终询问）、`approve-for-me`（**帮我批准** — 仅对检测到的风险操作请求批准）、`full-access`（**完全访问权限** — 可不受限制地访问互联网和你电脑上的任何文件，以语义警告色区分并带右侧选中对勾）。桌面端（N4 / 12T / 极简）通过 `PopoverMenuButton` 的双行 `Subtitle`+`Content` 渲染，Android 通过 `N4AgentModePickerChip` 下拉菜单渲染，iOS 通过独立单 `.sheet` `N4AgentModePickerButton` 渲染；即使目标 Agent 未返回 `modes` 列表（如旧宿主上的 DeepSeek / Custom）也必须展示统一三档外壳，并在面向旧宿主时自动通过 `ResolveAgentModeWireValue` 折叠到宿主已声明的最接近模式。
  2. **宿主机按目标 CLI 翻译为真实生效标志与 RPC 参数（同时向后兼容旧原始模式字符串）**：`internal/agentcli/permission_modes.go` 将三档规范模式精确翻译给各 CLI：(a) Codex `app-server`：`ask`/`approve-for-me` 用 `sandbox="workspace-write", approvalPolicy="on-request"`（区别在于 `approve-for-me` 由宿主机 `OnApproval` 毫秒级静默放行低/中风险并仅对高风险弹窗，`ask` 全量询问），`full-access` 用 `sandbox="danger-full-access", approvalPolicy="never"`；`exec`/PTY 对应 `--sandbox workspace-write` / `--approve-for-me`（或 `--full-auto`） / `--dangerously-bypass-approvals-and-sandbox`（无该标志时回退 `--sandbox danger-full-access`）；(b) Claude Code：`--permission-mode acceptEdits` / `--permission-mode auto`（旧版回退 `acceptEdits` + 宿主机风险分级自动放行） / `--permission-mode bypassPermissions`（回退 `--dangerously-skip-permissions`）；(c) Antigravity：`accept-edits` / `auto` / `auto` + `--dangerously-skip-permissions`（含 `agy acp --stdio --dangerously-skip-permissions`）；(d) Grok Build：`--permission-mode acceptEdits` / `auto` / `--always-approve`（回退 `bypassPermissions`）；(e) Gemini CLI：默认询问 / `--approval-mode auto_edit` / `--approval-mode yolo`（含 PTY）；(f) DeepSeek / Custom 透传不报错并由宿主机 `EvaluateRunApproval` / `OnApproval` 执行对应放行策略；跨 Agent 审查继续通过 `CrossReviewReadOnlyMode` 使用内部只读模式。
  3. **宿主机审批门禁严格对齐三档语义**：`ask` 对全部 `cli_permission` 始终询问；`approve-for-me` 静默放行低/中风险 `cli_permission` 并仅对检测到的高风险操作请求批准；`full-access` 在非 `strict` 策略下放行预检与全部 `cli_permission`，确保选定即真实生效。
- **原因**：原先各 CLI 各自把底层原始参数名（`workspace-write`、`acceptEdits`、`dontAsk`、`auto_edit`、`sandbox`、`always-approve` 等）直接暴露到客户端 UI，导致不同 CLI 菜单项各异、DeepSeek/Custom 甚至没有审批选择器、缺少完全访问档位且不同端交互不一致（桌面单行菜单无说明、Android 盲轮询切换、iOS 铺一排胶囊）。
- **证据**：2026-12-18 用户提出需求并附三档文案截图，要求外壳描述完全一致且选中后对应 Agent 真实生效；本机实测 `agy acp --stdio --dangerously-skip-permissions`、`claude --permission-mode acceptEdits|auto|bypassPermissions`、`codex --approve-for-me|--dangerously-bypass-approvals-and-sandbox` 与 `grok --help` 参数合法性；新增跨端回归测试 `internal/agentcli/permission_modes_test.go`、`cmd/deskpeer/agent_cli_permission_modes_test.go`、Android `AgentPermissionModeTest.kt` 与 iOS `DeskPeerCoreVerify` / `DeskPeerCoreTests.swift`。
- **Seen**：1×（2026-12-18）
- **正确做法**：新增 Agent CLI 适配器时统一在 `internal/agentcli/permission_modes.go` 登记三档语义翻译与旧模式兼容别名，不向客户端 UI 透出零散的 CLI 内部模式名；三端 UI 始终共用三档规范壳与旧宿主降级映射。

### L-192 Agent CLI 上传附件必须同时支持控制端（本机上传）与被控端（远端直选），并严格保护被控端原始文件不被误删

- **规则**：
  1. **三端双源上传入口**：Agent CLI 对话框的上传附件按钮必须在桌面端（N4 / 12T / 极简 `PopoverMenuButton`）、Android（`N4AgentAttachButton` 下拉菜单）与 iOS（`N4AgentAttachMenuButton` `Menu` + 独立单 `.sheet`）同时提供**控制端本机文件**（现有上传通道）与**被控端远端电脑文件**（`host_browse` → `host_browse_result` → `attach_host_file` → `upload_ack`）。
  2. **被控端暂存与防误删红线**：`internal/agentapp/agent_cli_host_files.go` 收到 `attach_host_file` 时，若目标文件已位于当前工作区 `realCwd` 内，必须以 `notOwned: true` 直接登记工作区相对路径 `RelPath`（零拷贝），且 `handleAgentUploadCancel` 与 `cleanupAgentUploads` **绝不可删除 `notOwned: true` 的真实用户文件**；若目标文件在 `realCwd` 之外（如被控端桌面/下载目录），必须在宿主机本地以 `io.LimitReader` 复制到 `realCwd/.deskpeer-attachments/`（免去 WebRTC 传输且确保沙盒化的 Codex/Claude/Agy/Gemini CLI 可直接读取），取消或清理时只删除 `.deskpeer-attachments/` 中的暂存副本、永不动原始文件。
  3. **安全隔离与帧长/旧宿主兼容**：信任同账号机主可浏览工作区、快捷目录与全部磁盘（Windows `LocalSystem` 场景须经 `WithActiveConsoleUserFS` + `ActiveConsoleUserHomeDir` 访问当前桌面用户目录），外部访客必须严格锁死在 `policy.AllowedRoots` 内且永不暴露 `all_disks` 或主机桌面；目录、非普通文件、符号链接/重解析点、UNC/ADS 路径与超过 `20 MiB` 文件必须拒绝；`host_browse_result` 须裁剪在 `< 58 KiB` 单帧内（`L-010`）；面对不支持 `host_browse` 的旧版宿主机返回 `invalid_message` 时，三端须在远端文件选择器内展示清晰的升级提示。
- **原因**：原先 Agent CLI 上传按钮只唤起控制端本地文件选择器，用户想把被控端电脑桌面/工作区里已有的日志、截图或代码文件发给远程 Agent 时无法直接选取，只能手工打路径或先下载再上传。
- **证据**：2026-12-18 用户提出需求并附截图（控制端点击上传按钮仅弹出本机访达窗口），要求“上传文件按钮要能上传被控端和控制端的”；新增跨端测试 `internal/protocol/agent_cli_cockpit_test.go`、`internal/agentapp/agent_cli_host_files_test.go`（覆盖工作区 `notOwned` 防误删、外部文件本地拷贝暂存防删原文件、目录拒绝与访客目录隔离）、`cmd/deskpeer/agent_cli_host_files_test.go`（N4/12T 无头 UI 菜单双选项与远端浏览/附加/旧宿主提示）、Android `AgentHostFilesTest.kt` 及 iOS `DeskPeerCoreVerify` / `DeskPeerCoreTests.swift`。
- **Seen**：1×（2026-12-18）
- **正确做法**：任何把宿主机已有路径接入“暂存附件”管线的功能，必须用显式所有权标志（`notOwned`）区分引用与副本，并用单测验证 cancel/cleanup 绝不误删用户原文件。

### L-193 切回前端即 0 FPS 冻帧 14–20 秒：`libvpx-vp9` / 低码率 P2P 仍落 20s GOP 叠加重启冷却 × macOS 控制端缺 `NSActivityLatencyCritical` × 失焦重排窗口过窄与聚焦无即时恢复

- **规则**：
  1. **所有 P2P / 宽带 TURN 软编（`libvpx-vp9`、`libvpx`、`libsvtav1`、`libaom-av1`）必须按传输类型（`!isTightRelayPacingForCap`）统一使用 5 秒周期 GOP，禁止按 `bitrate > narrowTurnEncoderBitrateCeiling`（4.8 Mbps）判断**：`L-165` 仅缩短了 `libsvtav1` 在 `> 4.8 Mbps` 时的周期 GOP，`libvpx-vp9` / `libvpx` / `libaom-av1` 仍为 `-g 1200`（20s @ 60fps），且 P2P ABR 降码率至 `1.7 Mbps` 后连 `libsvtav1` 也会退回 20s GOP；叠加 `rtcpSoftwareKeyframeRestartCooldown`（20s）跳过重启后，`rtp_gap` 会让控制端在 0 FPS 卡死 14–20+ 秒。统一经 `videoEncoderArgsWithTransport(..., isTightRelayPacingForCap(relayNodeMaxKbps, relay))` 保证所有 P2P / 宽带 TURN 软编保持 5s 周期 GOP（窄 TURN 仍维持 20s 防呼吸效应），且绝不重开 `skipSoftwareRestart` 内的 `armKeyframeRescue()` 以守住 `L-144`/`L-160`。
  2. **macOS 控制端 `mediaexec.BeginRealtimeMedia()` 必须持有 `NSActivityUserInitiatedAllowingIdleSystemSleep | NSActivityLatencyCritical`**：此前 `realtime_other.go` 在 macOS 为空实现；即使 `Info.plist` 声明了 `NSAppSleepDisabled=true`，切到别的应用时 macOS 仍可能把控制端降级至能效核并合并 NACK/重排/RTCP 定时器，诱发后台 `rtp_gap` 与 ABR 误降档。新增 `internal/mediaexec/realtime_darwin.go` 按引用计数起停活动令牌（不传 `NSActivityIdleDisplaySleepDisabled`，保持控制端正常息屏）。
  3. **失焦期间放宽 RTP 重排窗口、抬高停滞恢复下限，并在 `onSessionWindowFocus()` 主动唤醒重绘与关键帧 PLI**：在 `feedVideoRTPStream` 与 `runVideoRTPIngestStream` 中，失焦（`isVideoWindowUnfocused()` 为真）时经 `videoReorderTimeoutForFocus` 放宽至 `[250ms, 400ms]`；`videoReorderTimeoutWhileStalled` P2P 下限由 `150ms` 提至 `250ms`（避免 110–150 包 VP9 4:4:4 恢复关键帧被提前冲洗）；`onSessionWindowFocus()` 调用 `nudgeVideoOnFocus()`，若仍有待绘制帧立即 `forceVideoRedraw`（跳过 800ms `videoPresentRearm` 退避），若已处于 `videoWaitingKeyframe` 则立即发一次限流 PLI（跳过 1050ms 看门狗等待）。
- **原因**：2026-12-21 用户反馈 `v0.1.40` 切到别的应用再切回前端必现 0 FPS，需等待几秒到十几秒才恢复。实机诊断报告（Session `1d9bb59fb4704a6bded958145127ce5e`，`DESKTOP-HME4T6D`，P2P Direct `host <-> host`，`VP9 4:4:4` `libvpx-vp9/fast`，`1920x1080 @ 60 fps`，`target 1.7 Mbps`，`RTT 30.7 ms / Jitter 8.99 ms / Loss 0.00%`，`Inbound 0.29 Mbps`）显示 `Video Stream: stalled (last decoded frame 14.4s ago)` 与 `Waiting Keyframe: true (reason=rtp_gap, waiting 14.2s)`。
- **证据**：2026-12-21 实机诊断报告与前台切换复现截图；`internal/agentapp/{video_policy,video_raw_args,video_rtp_windows,video_rtp_darwin,video_rtp_linux,video_vp9_recovery_test}.go`、`internal/mediaexec/{realtime,realtime_other,realtime_darwin,realtime_darwin_test}.go`、`cmd/deskpeer/{session_video_rtp,win_keyhook_logic,session_video_focus_recovery_test}.go`。
- **Seen**：1×（2026-12-21）
- **正确做法**：凡依赖周期 GOP 兜底恢复的软编策略必须按传输类型而非瞬时 ABR 码率门控，且覆盖全部软编器；跨端实时媒体保活（反后台限频/定时器合并）须同时覆盖 Windows 与 macOS 控制端；窗口失焦/回焦需配套重排缓冲与即时唤醒。

### L-194 macOS 单包 `DeskPeer --agent` 缺少 `LSUIElement=true` + 抢先初始化 AppKit + `launchd` 非零退出码 `3`，会造成每 10 秒无限弹跳与 Dock 重复图标风暴

- **规则**：
  1. **单一 `.app` 包多模式运行后台子进程（`DeskPeer --agent` / `doctor`）必须在 `mygo.json` 的 `macos.infoPlist` 中声明 `"LSUIElement": true`（并在 `.github/workflows/release.yml` 与 `internal/repoguard/macos_bundle_test.go` 强制门禁）**：在 macOS 上，缺少 `LSUIElement=true` 的 `.app` 内任意子进程只要调用 `[NSApplication sharedApplication]`（即使紧随其后调用 `[app setActivationPolicy:NSApplicationActivationPolicyAccessory]`，或先调用 `TransformProcessType(&psn, kProcessTransformToUIElementApplication)`），LaunchServices 都会先以 `ApplicationType="Foreground"` 广播 `kLSNotifyApplicationCreation` 与 `kLSNotifyApplicationBirth`，立即触发 Dock 新建图标弹跳并污染 `com.apple.dock recent-apps`。声明 `LSUIElement=true` 后，`--agent` 出生即 `UIElement`（零 Foreground 广播、`NSCursor` 仍正常），而 GUI 主进程由 MyGo 在 `Init()` 主动切换 `NSApplicationActivationPolicyRegular` + `activateIgnoringOtherApps:YES` 正常呈现 Dock 图标、菜单栏与前后台焦点。
  2. **`internal/agentapp` 必须在获取实例锁之后才调用 `configureAgentBackgroundPolicyFn()`，且 `probeInstanceLock` 必须早于凭据读取与日志初始化**：任何因另一个 Agent 已持锁而注定退出的重复进程，绝不可在探测锁前触碰 AppKit/WindowServer，也不得在已锁场景被空凭据报错抢先拦截（确保 GUI `share-only` 持锁时自启进程同样命中 `errAgentAlreadyRunning`）。
  3. **`launchd` 与 `systemd` 自启托管 Agent 对不可重试终态（已运行 / 永久未授权 / 未登录无凭据）不得触发无限重启风暴**：macOS `launchd` 的 `KeepAlive: {SuccessfulExit: false}` 对任何非零退出码均每 10 秒强制拉起（无 `RestartPreventExitStatus`），因此 `internal/agentapp/autostart_exit.go` 检测 `isLaunchdAutostartAgent`（`XPC_SERVICE_NAME == top.syngnat.deskpeer.agent` 或 `DESKPEER_LAUNCHD_AGENT=1`，且无 `DESKPEER_PARENT_PID`）时对 `errAgentAlreadyRunning` / `errAgentAuthExit` / `errAgentMissingCredentials` 返回退出码 `0`（既兼容存量未迁移 plist，也保留瞬态错误退出 `1` 自动重试，且不改变 GUI 托管子进程与 Windows Service 的退出码 `3`/`4`）；Linux `RenderSystemdUnit` 补充 `RestartPreventExitStatus=3 4` 并在 `legacyAutostartMigrationConfig` 自动刷新旧版桌面 unit，同时 `isSystemdAutostartAgent` 将无凭据态映射为退出码 `4`。
- **原因**：2026-12-22 用户在升级 `v0.1.43` 后反馈 macOS Dock 出现 3 个 DeskPeer 图标（左侧固定 1 个 + 右侧最近应用 2 个）且不断弹跳。真机诊断（macOS 27.0.1）抓到完整证据链路：`launchctl print gui/501/top.syngnat.deskpeer.agent` 显示 `runs = 997, last exit code = 3, state = spawn scheduled`，`~/Library/Logs/DeskPeer/agent.err.log` 已堆积 999 行 `deskpeer-agent is already running for this identity`；`lsappinfo listen +all forever` 实录每次 10 秒拉起均触发 `kLSNotifyApplicationBirth`（`"ApplicationType"="Foreground"`），且真机对比实验证实 `Fg+shared_then_acc` 与 `Fg+transform_then_shared` 均先广播 `Foreground`，唯独 `LSUIElement=true`（`Ui+shared_then_acc`）全程 `UIElement` 且 `UiGuiTest.app` 切 `Regular` 后 `policy=0 isActive=1 isVisible=1 isKey=1`。
- **证据**：2026-12-22 用户 Dock 截图、`launchctl print`（`runs = 997, last exit code = 3`）、`lsappinfo listen` 实录（`kLSNotifyApplicationBirth ApplicationType="Foreground"`）与 7 组真机 LaunchServices 对比实验；修复与回归测试落于 `mygo.json`、`.github/workflows/release.yml`、`internal/agentapp/{autostart_exit,autostart_exit_test,activation_darwin,main,share,doctor}.go`、`internal/autostart/{render,render_test}.go`、`cmd/deskpeer/{account_sync,managed_agent_test}.go` 与 `internal/repoguard/macos_bundle_test.go`。
- **Seen**：1×（2026-12-22）
- **正确做法**：macOS 单包多模式（GUI + 后台子进程）一律以 `Info.plist` `LSUIElement=true` + GUI 主动升级 `Regular` 实现，禁止指望运行时先 `[NSApplication sharedApplication]` 再降级 `Accessory` 隐藏 Dock；所有 OS 进程守护配置（`launchd` / `systemd` / Windows SCM）都必须对照单实例锁退出码验证与 GUI 托管进程共存不会形成重启风暴。

### L-195 移动端点击 Windows 输入框自动呼出输入法不能仅依赖 `GetCursorInfo` 句柄相等，必须附着活动输入桌面、补光标指纹并叠加宿主机原生焦点探针（`input.text_focus`）

- **规则**：
  1. **Windows `CurrentCursorShape()` 必须运行在附着活动输入桌面的独立 `LockOSThread` 工作线程上，并在 `HCURSOR` 句柄快速命中之外补充位图/热点指纹匹配**：与 `windowsInjector`/`DXGIDisplayStream` 同样通过 `attachActiveInputDesktop`（遇 `ERROR_BUSY(170)` 自动回收并重建线程）跟进 `Default ↔ Winlogon` 切换，并用 `GetIconInfo`/`GetBitmapBits` 缓存指纹识别非共享、DPI 缩放或 Chromium/Electron/Qt 复制的 `IDC_IBEAM` 句柄（始终 `DeleteObject` 防 GDI 泄漏）。
  2. **宿主机在移动端会话（`controllerOS` 为 `android`/`ios`）完成主鼠标左键抬起（`action=="up"`）后，必须异步执行可合并的原生文本焦点探测并发送向后兼容的控制事件 `protocol.ControlTextInputFocus`（`"input.text_focus"`，`enabled: true`）**：Windows 通过纯 Go（`CGO_ENABLED=0`）`GetGUIThreadInfo`（识别活动/闪烁 caret 与可写 `Edit`/`RichEdit*`/`Scintilla`/终端窗口，排除菜单态与 `ES_READONLY`）叠加 `CUIAutomation8`/`IUIAutomation2`（`ConnectionTimeout=200ms`、`TransactionTimeout=200ms`，按 `ControlType=Edit/Document/ComboBox` + `IsTextEditPatternAvailable`/`ValueIsReadOnly`/`IsPassword` 精确排除只读网页与按钮），按 `35ms → +85ms → +140ms → +220ms` 多步探测并在首个命中即止（覆盖 Chromium/Electron 首次点击触发 `WM_GETOBJECT` 惰性无障碍树激活）；macOS 同步提供 `AXUIElement` 焦点探针；绝不向 `cursor.shape` 注入伪造 `"text"` 以免污染桌面控制端硬件光标渲染。
  3. **Android（12T/极简与 N4）与 iOS（12T/极简与 N4）的 `RemoteImeAutoTrigger` 保持严格点击门控**：通过单调计数 `remoteTextInputFocusSeq` 接收 `input.text_focus(enabled=true)`，仅在有效点击窗口（`1200ms`）内放行并立即 `OpenNow`（兼容光标保持 `"default"`/`"pointer"`/`"none"` 的点击、Windows `SPI_GETMOUSEVANISH` 打字隐藏光标后原位重点击、以及跨输入框点击免等确认延迟），无点击时的被动焦点变化一律忽略。
- **原因**：2026-12-22 用户使用最新 `v0.1.44` 移动端控制 Windows，点击画面中的输入框无法自动呼出输入法。排查确认三重叠加缺口：（1）`internal/input/cursor_shape_windows.go` 在普通协程直接调用 `GetCursorInfo()` 且未调用 `OpenInputDesktop`/`SetThreadDesktop`，在 `DeskPeerService`（`LocalSystem`）或桌面切换后无法稳定读取活动桌面光标；（2）`standardCursorMap()` 仅比对 `LoadCursorW(0, IDC_IBEAM)` 原始句柄相等，非共享/DPI 缩放/自定义 I-beam 全部回落 `"default"`；（3）移动端直触在 `<1ms` 内连续注入 `move+down+up`，点击未聚焦窗口、聊天/搜索输入框留白、地址栏、Windows Terminal 或打字后因 `SPI_GETMOUSEVANISH`/无物理鼠标隐藏光标（`"none"`）时，Windows 根本不会把鼠标光标切为 `IDC_IBEAM`，单靠 `cursor.shape == "text"` 必然漏检。
- **证据**：2026-12-22 用户 `v0.1.44` 实机反馈“移动端控制Windows 点击画面中的输入框之后没有呼出输入法”；新增跨端回归测试 `TestResolveCursorShapeFallsBackToFingerprintForCustomNonSharedHandle`、`TestClassifyWin32GUIFocus`、`TestClassifyUIATextInputFocus`、`TestClassifyDarwinAXFocus`、`TestTextInputFocusProberEmitsOnceOnDelayedChromiumUIAWakeup`、`TestTextInputFocusProberCoalescesRapidClicksAndCancelsOnClose`、Android `RemoteImeAutoTriggerTest`、iOS `DeskPeerCoreTests`/`DeskPeerCoreVerify` 及 `TestMobileImeHeadlessAndTapGated`（旧逻辑在自定义句柄、隐藏光标、未聚焦点击与延迟 UIA 场景均 FAIL，修复后全量 PASS）。
- **Seen**：1×（2026-12-22；关联 `L-179`）
- **正确做法**：所有“远端输入焦点感知”都要区分桌面光标呈现（`cursor.shape`，必须保持 OS 真实形态）与移动端软键盘唤起（`input.text_focus`，由点击触发的 OS 原生焦点/UIA/AX 确认信号），并将 Windows COM/Win32 判定拆出纯 Go 分类器实现全平台单测覆盖与 `CGO_ENABLED=0` 交叉校验。

### L-196 独立 Linux `deskpeer-agent` 即使设置 `CGO_ENABLED=0`，只要间接导入 `github.com/ebitengine/purego` 就会被强制生成 glibc 动态链接 ELF 并在 OpenWrt/musl 上变砖

- **规则**：
  1. **共享更新包 `internal/updatecache` 与无界面 `cmd/deskpeer-agent` 严禁直接或间接导入 `github.com/egoist/mygo/...` 或 `github.com/ebitengine/purego/...`**（由 `internal/repoguard/workflow_contract_test.go` 的 `TestUpdateCacheDoesNotImportMyGoOrPurego` 与 `TestStandaloneLinuxAgentDepsExcludeMyGoAndPurego` 共同守卫）：系统代理探测通过 `updatecache.SetSystemProxyFunc`（带 `systemProxyGen` 即时失效缓存）依赖倒置注入——仅桌面端 `cmd/deskpeer/update_controller.go` 在 `init()` 中注入 `netproxy.Proxy`（保留 Windows WPAD / macOS / Linux GIO 体验），无界面与 OpenWrt 包默认使用标准库 `http.ProxyFromEnvironment`。
  2. **静态 Linux ELF 校验必须显式拦截非 `ET_EXEC`、`PT_INTERP`、`PT_DYNAMIC` 与 `ImportedLibraries()`，安装脚本替换前必须做可执行冒烟**：`internal/updatecache/selfupdate_agent.go` 的 `validateLinuxAgentELFFile`（被 `tools/sign-agent-update` 与端侧自更新共同调用）、`.github/workflows/ci.yml`（`test`/`vet` 含 `./tools/...`、`cross-build`）和 `.github/workflows/release.yml`（`linux-agent`）均必须以无管道 SIGPIPE 的 here-string 校验 `deskpeer-agent`（`amd64` 与 `arm64`）不含 `github.com/ebitengine/purego` 且 `readelf -lW` 无 `INTERP`/`DYNAMIC` 段；`deploy/linux-agent/install-openwrt.sh` 在 `mv` 替换前须先执行 `${BIN_DST}.new status --json` 冒烟并在启动后核验 `$INIT_DST running`。
- **原因**：`internal/agentapp` 引入 `internal/updatecache` 后，`proxy.go`/`source.go` 直接导入了 `github.com/egoist/mygo/netproxy`；后者 `system_linux.go`（`linux && !android && (amd64 || arm64)`）导入了 `github.com/ebitengine/purego` 调用 `libgio-2.0.so.0`。因 `purego/internal/fakecgo` 含 `//go:cgo_import_dynamic`，Go 即使在 `CGO_ENABLED=0` 下仍会把产物生成为依赖 `/lib/ld-linux-aarch64.so.1`、`libdl.so.2`、`libpthread.so.0`、`libc.so.6` 的动态链接 ELF（体积从 14.8 MB 涨至 20.5 MB）。在 `ubuntu-latest`（glibc）上运行 `status --json` 无法察觉，发布到 OpenWrt / iStoreOS / ImmortalWRT（musl libc，仅 `/lib/ld-musl-aarch64.so.1`）后直接报 `ash: /usr/bin/deskpeer-agent: not found`。
- **证据**：2026-12-22 软路由 `ImmortalWRT 6.12.79 aarch64` 升级官方 `v0.1.44`（`deskpeer-agent-0.1.44-linux-arm64.tar.gz`）启动失败，`ldd` 报依赖 `/lib/ld-linux-aarch64.so.1`/`libc.so.6`；核验 `v0.1.42`（20.3 MB）、`v0.1.43`（20.5 MB）、`v0.1.44`（20.5 MB）均含 `purego`/`mygo`（`go mod why -m github.com/ebitengine/purego` 指向 `internal/updatecache -> github.com/egoist/mygo/netproxy -> github.com/ebitengine/purego`）；新增 `TestUpdateCacheDoesNotImportMyGoOrPurego`、`TestStaticLinuxAgentWorkflowContracts`、动态 ELF 拒绝单测与签名工具单测（旧代码均真实 FAIL）。
- **Seen**：1×（2026-12-22）
- **正确做法**：任何标称“纯静态 / musl 兼容”的 Go 二进制必须同时在依赖层禁掉 `purego`/桌面 UI 包并在产物层校验零 `PT_INTERP`/`PT_DYNAMIC`，不能只看 `CGO_ENABLED=0` 环境变量或仅在 glibc runner 上冒烟。

### L-197 Windows UIA 默认返回 `ValueIsReadOnly=TRUE` 导致密码框/现代输入框全军覆没，且移动端隐形 IME 桥接不能用 0 透明度/无防抖/无重试唤起

- **规则**：
  1. **Windows UIA 只允许在 `IsValuePatternAvailable == true` 时读取 `UIA_ValueIsReadOnlyPropertyId`，且必须走 `GetCurrentPropertyValueEx(..., ignoreDefaultValue=TRUE)`**：本机 Windows 11 `CUIAutomation8` 实测证实，对任何不实现 `ValuePattern` 的控件（含 Windows `PasswordBox` / `LogonUI` PIN 框、Electron/VS Code/Antigravity、Chrome `contenteditable`、Win11 记事本、Windows Terminal），`GetCurrentPropertyValue(30046)` 会返回 UIA 默认值 `VT_BOOL = -1 (VARIANT_TRUE)`；旧版 `classifyUIATextInputFocus` 在 `if info.IsPassword` 之前就按 `ValueReadOnly` 一票否决，导致这些控件全部不发 `input.text_focus`。必须在 `classifyUIATextInputFocus` 中仅当 `info.IsValuePatternAvailable && info.HasValueReadOnly && info.ValueReadOnly` 时才判只读，在 `queryUIAutomationFocus` 中仅在 `valAvail == true` 时经 `GetCurrentPropertyValueEx`（`vtbl[11]`，`ignoreDefaultValue=1`）查询，并在 `queryWin32GUIFocus` 返回 `!guiOK` 时立即重附着 `attachActiveInputDesktop`（规避 `Default ↔ Winlogon` 500ms 缓存滞后）；`defaultTextFocusProbeDelays` 追加 `+270ms`（累计 `750ms`，仍位于移动端 `1200ms` 门控窗内）以覆盖锁屏壁纸滑开到密码框聚焦动画。
  2. **macOS `IsFocusedTextInput` 必须在 AX 不可用（`loginwindow` 锁屏密码框 / 安全表单）时回退 `IsSecureEventInputEnabled()`，并对惰性 AX 树按需唤醒**：`text_input_focus_darwin.go` 在 `kAXFocusedUIElementAttribute` 失败或仅返回 `AXApplication`/`AXWindow`/`AXWebArea` 时，对当前聚焦应用设置 `AXManualAccessibility=true`（仅对 Chromium 浏览器追加 `AXEnhancedUserInterface=true`）后重查；读取 `kAXEnabledAttribute`、`kAXSelectedTextAttribute` 可写性与终端应用 `bundleIdentifier`（Terminal / iTerm2 / Warp / Ghostty / Kitty / Alacritty / WezTerm 等）。
  3. **Android 无界面 `RemoteImeEditText` 禁止使用 `alpha = 0f` 或裸单次 `showSoftInput`，且 `RemoteSystemImeHost` 必须对 `WindowInsets.ime == 0` 降沿做 `250ms` 防抖**：`alpha` 设为 `0.01f` 防 OEM 输入法框架丢弃焦点/拉起请求；按 `onAttachedToWindow` / `onWindowFocusChanged` 协调 `requestFocus` + `imm.restartInput` + `imm.showSoftInput(0/SHOW_IMPLICIT)` + `WindowCompat.getInsetsController(...).show(WindowInsetsCompat.Type.ime())` 与单次 `140ms` 有界重试；`RemoteSystemImeHost` 在 `wasImeVisible` 转 `false` 时延迟 `IME_DISMISS_DEBOUNCE_MS = 250ms` 再回调 `onDismiss`（`requestSeq` 递增自动取消旧倒计时），避免切换输入法（豆包 ↔ 微信/搜狗/系统输入法）或 `restartInput` 时的瞬态 0-inset 帧直接拆毁桥接。
  4. **iOS `N4SessionView` 严禁在 `SystemImeBridgeField` 外层叠加 `.opacity(0.01)`，且须通过 `SystemImeResponderHelper` 修复第一响应者失效/卡死并补全 `keyboardWillShow`/`keyboardDidShow` 监听**：此前 `N4SessionView` 对 `field.alpha = 0.015` 叠加 `.opacity(0.01)` 使有效透明度跌至 `0.00015 < 0.01`（UIKit 隐藏阈值）；移除外层 `.opacity` 并将 `field.alpha` 提至 `0.02`；`SystemImeResponderHelper` 跟踪键盘实际可见态，在第三方键盘自行隐藏却保留 `isFirstResponder` 时以 `suppressEndEditing` 无抖动循环 `resignFirstResponder → becomeFirstResponder`，布局切换期抢焦失败后 `80ms` 重试一次并在仍失败时复位 `isFocused = false`（避免锁屏态“呼出密码框”胶囊被假 `keyboardOpen=true` 永久隐藏）；`MetalVideoView` 补齐 `keyboardWillShowNotification`/`keyboardDidShowNotification` 及残余 `keyboardLiftY` 清零守卫。
- **原因**：2026-12-22 用户反馈 iOS/Android 控制 Windows/Mac 时，直接点击远端输入框/密码框不弹手机键盘，且不同手机输入法表现割裂（仅豆包输入法偶发/可用，切换其他系统或第三方输入法无法弹起）。Windows 11 实机 `CUIAutomation8` COM 探针实证 `ValueIsReadOnly` 默认返回 `VARIANT_TRUE` 误杀所有无 `ValuePattern` 控件；叠加 macOS 锁屏/惰性 AX 漏检、Android `alpha=0f` + 无 `WindowInsetsControllerCompat` + 无防抖在切换输入法时立刻拆桥、以及 iOS `N4SessionView` 双重透明度（`0.00015`）与无重试/无失同步恢复。
- **证据**：2026-12-22 本机 Windows 11 实机 COM 探针输出（无 `ValuePattern` 控件 `GetCurrentPropertyValue(30046)` 返回 `hr=0x00000000 vt=11 val=-1`，而 `GetCurrentPropertyValueEx(30046, ignoreDefaultValue=1)` 返回 `vt=13`）；4 项新增 `TestClassifyUIATextInputFocus` 子用例在旧代码上全部 FAIL（`= false, want true`），修复后全量 PASS；新增 `TestClassifyDarwinAXFocusInfoExtended`、`TestDefaultTextFocusProbeDelaysCoverLockScreenTransitionWithinTapWindow` 与 `TestMobileImeReliabilityAndHostFocusContracts`。
- **Seen**：1×（2026-12-22；关联 `L-179`、`L-195`）
- **正确做法**：凡读取 Windows UIA 布尔属性且语义依赖“显式声明 vs 未实现”时，必须先确认对应 Pattern 可用并用 `GetCurrentPropertyValueEx(ignoreDefaultValue=1)`；移动端隐形系统 IME 宿主的可见性透明度必须保持在平台阈值以上（绝不内外层叠乘透明），所有拉起路径统一走附着/窗口焦点门控 + 官方 Insets/Responder 重试 + 切换输入法防抖。

### L-198 GitHub Actions `macos-15`（arm64）托管池容量受限时会在 15 分钟无步骤取消 iOS 发布，iOS CI/发布统一改用 `macos-15-intel`

- **规则**：`.github/workflows/ci.yml`、`.github/workflows/release.yml` 与 `.github/workflows/ios-release.yml` 的 iOS 构建任务（`swift test`、`XcodeGen`、`xcodebuild -sdk iphoneos`）统一使用 `runs-on: macos-15-intel`（并由 `internal/repoguard/workflow_contract_test.go` 守卫），与现有 `macos` / `macos-media` 任务保持一致。
- **原因**：2026-12-22 发布 `v0.1.47`（run `51075151680`）期间，GitHub Actions `macos-15`（macOS arm64）托管 runner 池出现容量拥堵，iOS job 连续 3 次在 15m01s 零步骤执行的情况下被平台强制取消（`The job was not acquired by Runner of type hosted even after multiple attempts` / `Due to capacity constraints, jobs targeting macOS arm64 runners may experience longer queue times.`），而同期 `macos-15-intel` 池分配迅速且稳定，且 iOS IPA 编译本身经 `-sdk iphoneos` 交叉产出 arm64 应用包，不依赖宿主机 Apple Silicon。
- **证据**：2026-12-22 `release.yml` run `51075151680` 三次失败记录（job `157705930044`、`157722306392` 及第 3 次重试均于 15 分钟 `steps: []` 取消，GitHub Check Run API annotation 明示 `macos-15` arm64 池容量限制），同期 `macos-media` 与 `macos` 在 `macos-15-intel` 上全部成功。
- **Seen**：1×（2026-12-22）
- **正确做法**：iOS 与 macOS CI/发布任务优先选用排队容量充足的 `macos-15-intel`（遵守 `L-092`/`L-098` 不执行裸 `brew install xcodegen`，直接下载 SHA-256 校验后的 XcodeGen universal zip）。

### L-199 macOS Route B Metal 呈现禁止在 Go 工作线程裸调 `CVMetalTextureCache` / 漏包 `@autoreleasepool`，且直显期不得以 1 Hz 顶栏重绘饿死 MyGo 的 2 秒空闲显存回收

- **规则**：
  1. **macOS `internal/display/presenter_darwin_cgo.m` 与 `internal/media/darwin_vt*_cgo.m` 的所有 CGO 入口必须最外层包裹 `@autoreleasepool`，且 `deskpeer_display_present_cvpixelbuffer` 必须通过 `[dev newTextureWithDescriptor:iosurface:plane:]` 直接零拷贝绑定 `CVPixelBuffer` 底层 `IOSurface`（禁止继续使用 `CVMetalTextureCacheCreateTextureFromImage`）**：Go 托管 OS 线程没有 AppKit RunLoop 和外层 autorelease pool，任何未包裹的 ObjC/CoreVideo 调用都会将 autoreleased `MTLTextureDescriptorInternal`/`CFString`/`NSDate` 永久滞留在线程根池；且 `CVMetalTextureCache` 在处理 VideoToolbox 产出的新 4:4:4 `CVPixelBuffer` 时即使外层有 `@autoreleasepool` 和 `CVMetalTextureCacheFlush` 仍会滞留大量 `CFString` 与纹理缓存对象。同时 Route B `CAMetalLayer` 必须显式设置 `maximumDrawableCount = 2`（双缓冲），避免在 4K Retina 窗口额外常驻一张 ~32 MB `IOSurface`。
  2. **Route B 原生直显（`cs.directDisplayActive() == true`）且诊断抽屉关闭时，顶栏例行 FPS/RTT 抖动必须走 `shouldRepaintDirectChromeTelemetry` 节流（间隔 `≥ 5s` 且变化 `≥ 3`，全屏折叠顶栏时完全抑制），仅首帧/卡顿 `0 fps`/恢复等关键切换立即重绘**：MyGo Metal 渲染器内置 `trimAfter = 2s` 空闲释放机制，每 1 秒因 ±1 fps / ±1 ms RTT 抖动触发 `sessionWin` 重绘会持续打断 2 秒计时器，导致被原生视频层完全遮挡的底层 `4096×2094 × 3`（~98 MB）Swapchain 与缓存纹理永远无法回收。
  3. **macOS `darwinDecodedSurface.CPUPlanes()` 必须通过 `deskpeer_vt_pixel_buffer_copy_planes_into` 直接拷入单个 Go 切片（消除 10+ MB `C.malloc` + `C.GoBytes` 双拷贝），`populateFrameFromDecodedSurface` 须复用 `cs.videoFree`（池容量收紧至 3，会话关闭清空并触发 `debug.FreeOSMemory()`），设备预览缩略图上限控制在 `800×500`，GUI 主进程在未显式配置 `GOMEMLIMIT` 时默认设置 `128 MiB` 软堆上限**。
- **原因**：2026-12-23 用户截图反馈运行 36 分钟的 macOS `DeskPeer v0.1.47`（PID `3894`，`2560×1440` 4:4:4 会话）在活动监视器占用 **578.1 MB** 内存（峰值 **796.6 MB**，CPU 18.5%，GPU 11.6%），而同机 `DeskPeer --agent` 仅占 **18 MB**。现场 `footprint`/`vmmap`/`heap`/`sample` 取证确认四大叠加项：（1）`IOSurface` 241 MB（MyGo `4096×2094×3 = 98.1 MB` + Route B `4096×2008×3 = 95.4 MB` + 主窗 `2344×1740×3 = 47.1 MB`）；（2）`Malloc Small` 75→79 MB 在 159 秒内以严格 1:1 比例净增 `+10,423` `MTLTextureDescriptorInternal` 与 `+10,422` `CFString`（约 70–90 MB/小时线性泄漏，直指未包 `@autoreleasepool` 的 `CVMetalTextureCacheCreateTextureFromImage`）；（3）`Untagged` Go 堆 136–143 MB（含 10.6 MB `Malloc Large` 4:4:4 回读双拷贝、未复用 14.7 MB RGBA、1600×1000 预览图与无 `GOMEMLIMIT`）；（4）GPU 未映射显存 ~98 MB。
- **证据**：2026-12-23 实机 `footprint -p 3894` / `vmmap 3894` / `heap -s 3894` 两次间隔 159 秒采样与 `sample 3894` 调用栈；独立原位复现实验证实 `CVMetalTextureCache` 处理 500 帧新鲜 `444v` `CVPixelBuffer` 无 pool 泄漏 `+23,014 blocks / +4.48 MiB`、仅加 pool 仍滞留 `+22,015 blocks / +4.22 MiB`，改为直绑 `IOSurface` Metal 纹理 + `@autoreleasepool` + 双缓冲后回归测试 `TestDarwinPresenterMetalLayerUsesDoubleBuffering` 与 `TestDarwinPresenterBackgroundPresentDoesNotLeakAutoreleaseObjects` 在旧代码 FAIL（`maximumDrawableCount=3`、`+740 blocks`），新代码 PASS（`maximumDrawableCount=2`、`-4 blocks / -112 bytes`）；同步新增跨平台源码守卫 `TestPlatformPresenterZOrderContracts`、`TestDarwinDecodedSurfaceCPUPlanesDirectCopyIntoGoSlice`、`TestShouldRepaintDirectChromeTelemetry*`、`TestApplyDefaultDesktopMemoryLimitRespectsExplicitEnv` 与 `TestPopulateFrameFromDecodedSurfaceReusesVideoFreeBuffer`。
- **Seen**：1×（2026-12-23）
- **正确做法**：所有从 Go 后台协程进入 Objective-C / CoreVideo / Metal 的 CGO 入口一律最外层加 `@autoreleasepool`，零拷贝 IOSurface 绑定优先使用无状态的 `[MTLDevice newTextureWithDescriptor:iosurface:plane:]`，并确保任何直显叠加架构都不以高频无意义 UI 重绘破坏底层框架的空闲显存回收周期。

### L-200 工作台主预览图严禁按小卡片尺寸压缩至 800×500，且托盘常驻应销毁主窗口而非仅 `Hide()`（同时不得越权改写 MyGo 内部 `CAMetalLayer`）

- **规则**：
  1. **设备预览分辨率上限必须覆盖工作台主预览区的 2× Retina 物理尺寸（`devicePreviewMaxWidth = 1600`、`devicePreviewMaxHeight = 1000`）**：工作台右侧主预览区在 2× Retina 屏上渲染面积可达约 `1560×1040 px`，严禁仅按“我的设备”小卡片尺寸将其缩至 `800×500`（`ui.DecodeBitmapScaled` 会连带把磁盘已有 `1600×900` 缓存图二次下采样后再 2 倍拉伸，导致文字模糊失真、违背 `L-029`）。空间与磁盘治理应通过“仅在主窗口隐藏到托盘时清空内存 `devicePreviews` 并在重新打开时异步重载”以及“成功拉取非空设备列表后自动清理超过 24 小时的已移除设备历史 `.jpg`”实现，绝不牺牲清晰度。
  2. **关闭主窗口隐藏到菜单栏 / 系统托盘时，必须经 `mygo.App.OnWindowAllClosed` 保活并在下一个主循环节拍异步 `Destroy()` 主窗口（同时通过主线程 FIFO 队列保障 `a.win == nil` 期间所有后台 `a.update(fn)` 仍在主线程无竞态执行）**：仅调用 `a.win.Hide()` 会让主窗 `NSWindow`/Metal `Renderer`/`CAMetalLayer` `IOSurface`（`16–47 MB`）与 UI 缓存永久驻留内存；直接同步在 `OnClose`（`windowShouldClose:` / `WM_CLOSE`）内 `Destroy()` 又存在重入风险，因此必须先 `win.Hide()`、清空 `a.win` 与 `a.devicePreviews`，再在下一个主循环节拍 `win.Destroy()`（MyGo 通过 `StateKey: "deskpeer-main"` 自动保存并在 `showMainWindow()` 重建时原位还原窗口位置/尺寸），并配合合并 `debug.FreeOSMemory()` 归还操作系统；启动首屏稳定后（`3.5s`）亦执行一次一次性 `debug.FreeOSMemory()` 尽快回收启动峰值堆页。
  3. **严禁从外部越权修改 MyGo 私有 `CAMetalLayer.maximumDrawableCount` 或 `drawableSize`**：MyGo Metal 渲染器自带后台预取线程（`r.pre`）依赖 3 缓冲维持 120Hz ProMotion 流畅度，且 `r.fit()` 依赖私有 `r.trimmed` 标志恢复 `drawableSize`；同时 MyGo 内置 `trimAfter = 2s` 空闲裁剪已会在窗口空闲后自动将主窗 `IOSurface` 从 3 张（`47 MB`）收紧到 1 张（`16 MB`）。
- **原因**：2026-12-23 `v0.1.48` 上线后用户实机截图反馈工作台预览画面文字明显发糊（根因是 `v0.1.48` 误将 `devicePreviewMaxWidth/Height` 从 `1600×1000` 降至 `800×500` 仅节省约 4.3 MB），且刚打开首分钟内内存显示 `114.7 MB`（实测 10 分钟空闲后 MyGo 自身 `trim()` 与 Go scavenger 已自动回落至 `68 MB`，其中启动瞬时峰值 `174 MB` → `35 MB` 堆页需数分钟才缓慢归还，且隐藏到托盘仍持续保留主窗显存，本地 `previews/` 还残留 8 张旧设备历史截图）。
- **证据**：2026-12-23 用户工作台高清对比截图、`footprint -p 10793` / `vmmap 10793`（刚启动 `110 MB` → 空闲 `68 MB`：`IOSurface 47→16 MB`、`Untagged 35→22 MB`）、本地 `~/Library/Application Support/DeskPeer/previews/` 核实 8 个历史旧文件；新增 `TestDevicePreviewMaxResolutionCoversRetinaWorkbench`、`TestPruneStaleDevicePreviewsKeepsCurrentAndRecentFiles`、`TestHideToTrayReleasesMainWindowAndReopensCleanly` 与 `TestMainUpdateQueuePreservesFIFOOnMainThreadWithoutWindow`。
- **Seen**：1×（2026-12-23；关联 `L-009`、`L-029`、`L-199`）
- **正确做法**：所有跨视图复用的图片/预览上限必须以最大展示位（含 2× Retina）为基准校验；托盘常驻通过 MyGo 官方 `OnWindowAllClosed` + 延迟 `Destroy()` + `StateKey` 重建释放全部主窗显存，绝不越权篡改框架内部 `CAMetalLayer` 状态。

### L-201 解锁后宿主机点击文本焦点探测必须校核点击坐标命中聚焦元素边界（且 Windows 禁止 Chromium/Electron 顶层 Win32 Caret 短路 UIA），仅在锁屏态豁免

- **规则**：
  1. **解锁态的点击文本焦点探测必须携带点击坐标并验证命中聚焦控件的屏幕包围盒**：`internal/agentapp/input_gamepad.go` 必须把已映射的点击事件传入 `maybeProbeTextInputFocusAfterClick(mapped)`，经 `input.IsFocusedTextInputAt(TextInputFocusQuery{HasPoint, NormX, NormY, UseCursorPos, AllowNonHitFocus})` 校验点击落点是否命中当前聚焦可编辑控件的屏幕矩形（Windows UIA 读 `get_CurrentBoundingRectangle` `vtbl[43]` 与 `get_CurrentIsOffscreen` `vtbl[38]`，留 `12px` 边框容差；macOS AX 读 `kAXPositionAttribute`+`kAXSizeAttribute` / `AXFrame`，留 `10pt` 容差；原生 Win32 `Edit`/`RichEdit*`/经典终端查 `GetWindowRect`/`GetClientRect`+`ClientToScreen`）。凡元素离屏、包围盒为空/缺失或点击落点在其外，一律返回 `false`。
  2. **Windows `classifyWin32GUIFocus` 严禁对 Chromium/Electron/Gecko 容器窗口（`Chrome_WidgetWin_*`、`Chrome_RenderWidgetHostHWND`、`CefBrowserWindow*`、`Mozilla*`）或解锁态带点击坐标的自定义窗口以 `CaretBlinking || CaretActiveOnFocus` 短路 UIA**：Electron 聊天软件（飞书/Slack/微信等）将整个窗口宿主在单一 HWND 上，只要右下角消息输入框曾获焦，就会在整窗上挂着 Win32 Caret；必须先让 UIA 校验真正聚焦的子控件类型与 `CurrentBoundingRectangle`，仅在非 Chromium 传统自定义控件且 UIA 不可用或仅返回顶层 `Window`/`Pane` 时，才以屏幕坐标化的 `rcCaret` 几何校验（`win32CaretMatchesClick`）兜底；Windows Terminal（`CASCADIA_HOSTING_WINDOW_CLASS`）在解锁点击时同样先交由 UIA 区分 `TermControl` 与标签栏/设置按钮。
  3. **锁屏密码框自动呼出必须继续豁免点击命中校核，且在每次延迟探针内动态重估锁屏态**：锁屏壁纸点击滑开呼出 PIN/密码框时，点击落点不在尚未显示的密码框内，因此 `hostScreenLockedFn()` 为真（或 Windows 附着 `Winlogon` 桌面、macOS `!AXAvailable && SecureInputEnabled`）时设置 `AllowNonHitFocus=true` 豁免命中检查；并在 `maybeProbeTextInputFocusAfterClick` 的每次延迟探针里实时重调 `hostScreenLockedFn()`（而非在点击瞬间冻结），防止点击锁屏解锁箭头后解锁完成、探针第 2–5 步落到已打开的飞书桌面时误用过期锁屏豁免弹出键盘。
- **原因**：`v0.1.47`（`L-197`）修好 Windows UIA `ValueIsReadOnly` 默认值与 macOS Electron `AXManualAccessibility` 后，锁屏密码框呼出恢复正常，但也使飞书等 Electron 聊天应用的底部消息输入框首次被稳定识别；而旧版 `maybeProbeTextInputFocusAfterClick()` 丢弃了点击坐标仅查“全屏是否存在任意已聚焦输入框”，且 Windows `queryWin32GUIFocus` 在 `Chrome_WidgetWin_1` 上直接按 Win32 Caret 短路返回 `true`。结果用户解锁后点击飞书窗口（恢复底部输入框焦点）、点击左侧联系人（飞书自动将焦点切回右下角输入框）或点击任意非聚焦空白/按钮区域时，宿主机持续下发 `input.text_focus(enabled=true)` 导致手机输入法频繁误弹。
- **证据**：2026-12-23 用户实机反馈“新版本，呼出密码框的修复了；但是解锁之后，输入法会时不时自己弹出来，我点飞书，点左侧联系人，就弹出来一下，我都没点文字输入框呢”；在 base commit 上新增 `TestClassifyWin32GUIFocus/Electron_or_Chromium_window_with_active_Win32_caret_still_falls_through_to_UIA` 真实复现 `FAIL`（`= (true, true), want (false, false)`）；修复后补充 `TestClickPointHitTestingPreventsSpuriousComposerAndStaleFocusPopups`、`TestWin32CaretMatchesClick`、`TestBuildTextInputFocusQueryAndDynamicLockStateReevaluation` 与 `TestMobileImeReliabilityAndHostFocusContracts` 全部 PASS。
- **Seen**：1×（2026-12-23；关联 `L-179`、`L-195`、`L-197`）
- **正确做法**：移动端自动唤起键盘的宿主机焦点探测永远区分「锁屏态自动聚焦（豁免坐标命中）」与「解锁态定向点击（必须命中聚焦控件可见包围盒且禁止顶层容器 Caret 短路 UIA）」。

### L-202 iOS 须在 `DeskPeerVideoDecoderFactory` 主动注册与实现 VideoToolbox HEVC 硬解（上游 `RTCDefaultVideoDecoderFactory` 不含 H.265），且宿主机 `libsvtav1` 须以在途帧信用闸门消除 16 帧内部 FIFO 排队延迟与 `max-qp=46` 码率爆炸

- **规则**：
  1. **iOS `DeskPeerVideoDecoderFactory` 必须主动声明并实现 `VideoToolbox` HEVC（`H265`）硬件解码**：`stasel/WebRTC`（`>= 146.0.0`，`ios/project.yml` 升级至 `from: 152.0.0`）虽编译了 `rtc_use_h265=true`（H.265 SDP 与 RFC 7798 `VideoRtpDepacketizerH265` + `H26xPacketBuffer`），但上游 WebRTC 的 `RTCDefaultVideoDecoderFactory` 在 Apple 平台默认不提供任何 H.265 解码器；`DeskPeerVideoDecoderFactory.supportedCodecs()` 必须在 `mode != .software && VTIsHardwareDecodeSupported(kCMVideoCodecType_HEVC)` 时注册 `RTCVideoCodecInfo(name: "H265", parameters: VideoCodecNegotiation.h265CodecParameters)`（`profile-id=1;tier-flag=0;level-id=156;tx-mode=SRST` 严格匹配 Pion `HEVCMainFmtp`），`hardwareSupportedCodecs()` 同步包含 `.hevc`，`createDecoder(_:)` 返回 `VideoToolboxHEVCDecoder`（经 `VideoCodecConfigParser.parseHEVCAnnexBFrame` 将 Annex-B 拆分为 VPS/SPS/PPS 与 4 字节大端 HVCC 负载并受 `VideoToolboxLifecycleGate` 后台保护）。
  2. **宿主机 `libsvtav1` 原始管道必须启用在途帧信用闸门（`rawPipeInFlightGate`），且 `>= 2K` Motion/Gaming 模式将 `max-qp` 提至 `56` 并设置 `lp=6`**：即便开启 `lookahead=0:rtc=1:pred-struct=1`，SVT-AV1 内部仍维持深达 16 帧的输入 FIFO；`asyncRawPipeWriter` 必须在消费 `latestSlot` 写 stdin 前等待 `rawPipeInFlightGate.Acquire()`（`libsvtav1` 60fps 以下 2 帧、>60fps 3 帧；由 `runPooledStreamToRTPPipeline` 出帧回调 `Release()`；带 1s 安全超时与 `w.close()`/`ctx` 立即唤醒杜绝死锁；严禁对 `libvpx` 启用以免 `-drop-threshold 20` 丢帧饿死信用），确保采集侧持续覆盖最新帧而非在编码器内堆积 350–650 ms 旧帧；同时 `svtAV1ParamsForDimensions` 在 `motionGaming && width >= 2048` 时设 `max-qp=56` 与 `:lp=6`（SVT-AV1 v4.3.0 合法上限 `[0-6]`，零告警；`Quality` 档剥离 `:lp=6`）。
  3. **全端保留 AV1 但将默认首选编码从 `AV1` 切换为 `HEVC`（硬件优先），且 iOS 与 Android 画质抽屉透传 `videoCaps.hardwareEncoders` 并在远端 CPU 软编或本机软解 AV1 时展示「切换硬件 HEVC」一键引导**：桌面、Android、iOS、服务端 `DefaultAccountPreferences` 与 Agent 初始轨选择统一以 `HEVC` 为默认首选（UI 顺序统一为 `HEVC / AV1 / H.264 / VP9 / VP8`；对端无 HEVC 硬编时仍无缝回落至 `AV1 → H.264 → VP9 → VP8`，同时保留 AV1 供 RTX 40/50 / Intel Arc / AMD RX 7000+ / Linux 软编主机与弱网省流手动选用），对齐桌面端 `L-165` 且禁止对省略 `hardware_encoders` 的旧版宿主机误判 AV1 为软编。
- **原因**：2026-12-23 用户反馈「iOS 远控 MacBook Pro，原生 4K60 设 AV1，P2P 延迟 7ms，但帧率掉到 30–40 且操作有明显延迟感，切 HEVC 还不让选择」。逐层核查确认三重叠加根因：（1）`DeskPeerVideoDecoderFactory.supportedCodecs()` 仅透传 `RTCDefaultVideoDecoderFactory` 导致 iOS 永远协商不到 `H265`，画质抽屉中 HEVC 永久置灰，所有 iOS 用户被锁死在 AV1；（2）MacBook Pro 无 AV1 硬件编码器，走 CPU `libsvtav1` 在 4K60 滚动时触发 `max-qp=46` 码率失控（实测 113–163 Mbps 达 28 Mbps 目标的 4–6 倍）并填满 SVT-AV1 16 帧 FIFO，热态掉至 `30.9 fps`、`cap→enc p50 = 472 ms / p95 = 652 ms`；（3）移动端画质抽屉未消费 `hardware_encoders` 且无一键切硬件 HEVC 提示。
- **证据**：2026-12-23 Apple M4 实机使用 `v0.1.49` 内置 FFmpeg（SVT-AV1 v4.3.0）4K60 滚动基准对比：修复前冷态 `46.2 fps / p50 346.2 ms / p95 400.7 ms / 163.7 Mbps / maxInFlight=16`、热态 `30.9 fps / p50 472.0 ms / p95 652.3 ms / 113.6 Mbps / maxInFlight=16`；修复后（`max-qp=56` + `lp=6` + `credit=2`）冷态 `59.9 fps / p50 18.8 ms (-95%) / p95 30.6 ms (-92%) / 36.6 Mbps / maxInFlight=1`、热态 `57.2 fps (+85%) / p50 38.0 ms (-92%) / p95 52.1 ms (-92%) / 35.8 Mbps / maxInFlight=1`，且正常 4K 文本滚动 Y-PSNR 维持 `43.89 dB`（`0.00 dB` 损失）；核验 `stasel/WebRTC` `README.md` 与上游 `RTCDefaultVideoDecoderFactory.m` 确认不含 H.265 解码器、`scripts/build.sh` 自 `146.0.0` 起已编入 `rtc_use_h265=true`；新增 Go `TestSVTAV1HighResCBRAndParallelismParams`、`TestAsyncRawPipeWriterInFlightGateDropsStaleFramesAndAvoidsDeadlock`、`TestSVTAV1InFlightGateEndToEndWithLocalFFmpeg`，iOS `testHevcAnnexBParserAndHostCodecRecommendation` + `DeskPeerCoreVerify` + 实机 Apple VideoToolbox HEVC Annex-B→HVCC→`CVPixelBuffer` 编解码验证，及 Android `resolveHostCodecRecommendationDistinguishesHostSoftwareAndHardwareAV1`。
- **Seen**：1×（2026-12-23；关联 `L-099`、`L-165`、`L-166`、`L-170`）
- **正确做法**：跨端编解码器可用性必须端到端验证底层 WebRTC 工厂是否真有对应平台解码器实现；一切存在深内部输入 FIFO 的软件编码器均须用输出闭环在途帧信用闸门做背压封顶，把丢帧留在采集覆盖槽而非编码器队列内部。

### L-203 未登录远控严禁让主窗 60fps 装饰动画与软编默认 AV1 叠伤帧率，且免登录远控码必须与登录态对齐 ICE/NAT/TURN 路径

- **规则**：
  1. **远控会话活跃期间（控制端 `len(a.sessions) > 0 || a.session != nil` 或被控端 `a.hostSessionActive`），主窗口 12T 装饰性 60fps `AnimationFrameRate(60)`（`quickCodeOpticalBridge`、`opticalCorridor`、`miniOpticalBridge`）与被控态 1 Hz 远控码倒计时整窗重建必须立即暂停，会话结束后恢复**：控制端未登录默认停留在 `12T + navQuickConnect`，被控端手动审批也会主动弹出主窗在被采集桌面顶层；后台 60fps 持续重绘会在控制端与 `sessionWin` 争抢 MyGo 共享主 UI 线程和 GPU 合成器，在被控端更会迫使 DXGI/ScreenCaptureKit 在静态桌面上每秒采集编码 60 帧脏画面。
  2. **出厂默认 `DefaultCodec = "av1"`（`!explicit`）在对方不支持硬件 AV1 编码或本端不支持硬件 AV1 解码（会丢失 Route B 零拷贝直显）时，首帧建链必须自动优先协商双方均支持硬件加速的 `HEVC` / `H.264`（不覆盖持久化的 `accountPrefs.DefaultCodec`）**：显式选择 AV1（`CodecExplicitlySet`）继续 100% 尊重；同时 `HostVideoStats` 检测到软编 AV1 启动过载或帧率饥饿（`PipeDropped > 0` 或活跃运动态 `EncodeFPS < TargetFPS*0.65`）时，主界面必须自动弹出一次一键切 HEVC 提示。
  3. **免登录远控码（`share-only` / `guest`）必须与登录态保持同等 ICE / NAT / TURN 能力**：服务端 `/api/v1/share/ice` 在存在唯一已登录会话对端时须复用对端的 Custom ICE（匿名访客仍保持官方 ICE）；`internal/agentapp/share.go` 的 `runShareOnly` 必须配齐带缓冲的 `unattendedSem`（防 `dispatchRequest` 阻塞信令循环）、`HelloPayload.AppVersion` 与重连/保活 `keepNATProbeWarm(connCtx)`；桌面端 `refreshTURNNodesAsync` 在 `a.guestMode` 清空后须通过 `activeICEClient()` 回退到活跃会话的 `guestClient`。
- **原因**：2026-12-23 用户反馈“DeskPeer 不登录直接远控会非常卡，登录之后远控就不卡”。逐层源码与状态机审计证实这不是单点网络限速，而是四重叠加差异：（1）未登录默认主题为 12T 且只能走 `navQuickConnect`（被控人工同意还弹出主窗），登录态常同步到 N4/极简或 `navFleet` 且走静默无人值守，导致 12T 60fps 光桥动画与 1 Hz 倒计时只在未登录态持续打满主窗重绘和被控桌面采集；（2）未登录出厂默认 `"av1"` 叠加 `14e9db1e` 移除被控端强制降级后，在 RTX 20/30、GTX、老 Intel/AMD 与全系 Apple Silicon 被控端或无硬解 AV1 控制端上直接落入 CPU `libsvtav1` 软编 + 软解，而登录后云端同步了用户已保存的 `"hevc"`/`"h264"`；（3）服务端 `handleShareICE` 忽略已登录控制端的自定义 ICE，且 `runShareOnly` 缺失 NAT 定时保活、`unattendedSem` 与版本号；（4）控制端进入访客会话后清空 `a.guestMode`/`a.guestClient`，使 `refreshTURNNodesAsync` 在活跃访客会话中失效。
- **证据**：2026-12-23 用户实机反馈与五项回归测试（其中四项在旧代码均 RED 复现，修复后全带 `-race` GREEN）：`TestUnloggedBackgroundOpticalAnimationPausesDuringActiveRemoteSession`（旧代码 12T 主窗在活跃控制/被控会话下持续 60fps 重绘）、`TestUnloggedDefaultAV1PrefersHostHardwareHEVCWithoutClobberingExplicitAV1`（旧代码未登录默认 AV1 对软编 AV1 被控端选 `av1` 而非硬编 `hevc`）、`TestActiveGuestSessionCanProbeTURNNodes`（旧代码活跃访客会话忽略 `guestClient` 致 ICE 探测 0 次）、`TestHandleShareICEUsesSignedInPeerCustomICE`（旧代码返回 `turn.syngnat.top` 而非对端自定义 TURN）以及 `TestShareOnlyAgentParityForUnattendedSemAndHelloVersion`。
- **Seen**：1×（2026-12-23；关联 `L-028`、`L-095`、`L-097`、`L-199`）
- **正确做法**：任何常驻主窗装饰性高帧率动画或定时刷新均须绑定“无活跃远控会话（控制/被控）”门控；所有默认媒体参数须区分“出厂默认值”与“用户显式选择”，避免未登录首次体验误入软编/软解；`share-only` 与登录态共用 Agent 初始化和信令/NAT 保活辅助函数，杜绝双路径漂移。

### L-204 端口转发策略必须 fail-closed 并即时回收既有监听，模态框必须按窗口 owner 唯一渲染并纳入输入/遮挡门控

- **规则**：
  1. **宿主策略读取/解码失败必须 fail-closed**：`host-policy.json` 损坏、权限异常或无法解析活动控制台用户文件时，端口转发必须按「总开关关闭 + loopback-only」处理，不得回退到 `DefaultPolicy()` 的默认开启；策略 watcher 必须经 `hostsession.LoadPolicy`（含 Windows 活动用户 FS 权限）检测变化并调用 `Mux.ApplyHostPolicy` 立即关闭不再符合策略的反向监听、重发 Hello capabilities。新 `CtrlOpen` 在 DNS 解析后与拨号完成后都要按最新策略二次校验，远端反向监听建立前后也要校验绑定地址。
  2. **并发限额与规则同步必须有显式预占和串行化**：控制消息 goroutine 以信号量封顶；入站 `CtrlOpen` 先在锁内预占 `pendingIncomingOpens` 并在插入前二次校验 `MaxStreams`；反向监听由 `hostListenMu` 串行校验 `MaxListeners`/同规则替换；`SyncRules` 以 `syncMu` 串行化并丢弃过期请求，`CtrlListenReq` 发送失败必须删除 `reverseRules` 条目以允许后续重试。权限撤销只临时关闭 Mux，重新授权须能在既有 DataChannel 上重建 Mux；仅 session 真正关闭才永久置 `pfClosed`。
  3. **端口转发模态框必须按 `main` / `session:<id>` owner 唯一归属**：N4 主窗、12T/Minimal 主窗与会话窗只能渲染匹配 owner 的模态框；旧会话工具栏不得再以 `main` 打开导致本会话看不到窗口或误杀新通道 Mux。模态框打开时 `pfUI.openAtomic` 必须同时门控 Win 键拦截、屏幕锁定/弹层判定、全屏 chrome 保持与原生视频直显遮挡；宿主开关必须在 12T / Minimal / N4 跨平台安全设置卡片中可见，而不是藏在 Windows Service 卡片内。
- **原因**：端口转发原先只要策略文件读失败就 `DefaultPolicy()` 回退为开启（fail-open），且策略热更新只改文件不通知活跃会话，已存在的 `0.0.0.0` 反向监听不会随「仅允许 `127.0.0.1`」关闭；并发 `CtrlOpen` 在拨号完成前不占名额可突破 `MaxStreams`，`SyncRules` 无串行化会泄漏被删除规则的本地监听器。桌面端另有多窗口共享全局 `pfUI` 导致同一模态框双窗渲染/串设备、会话工具栏以 `main` owner 打开后在会话窗不可见，以及模态框聚焦期间 Win 键/全屏状态未让位。DNS 分支还漏检 `0.0.0.0`/`::` 通配解析结果。
- **证据**：2026-12-23 对 agy 遗留工作区（会话 `edd4c6fa-5ff9-4e49-9e04-d0250d2175b3`）CR 报告中的 16 项问题（2 Blocker / 12 Warning / 2 Suggestion），其中端口转发占 13 项；修复后新增并通过 `TestResolveAndValidateDialTargetRejectsUnspecifiedLiteralAndDNS`、`TestApplyHostPolicyClosesDisallowedReverseListeners`、`TestHostIncomingOpenLimitReservesPendingSlots`、`TestHostListenLimitAndReplacement`、`TestSyncRulesRetriesReverseListenAfterSendFailure`、`TestSyncRulesSerializesAndReleasesDeletedForwardListener`、`TestHostPolicyLoadFailureFailsClosed`、`TestHostPolicyWatcherRefreshesActiveMuxCaps`、`TestHostPermissionsRevokeAndRegrantRestoresPortForwardMux`、`TestTrustedAttendedPortForwardUsesLocalApproval`、`TestPortForwardModalOwnerIsolationAcrossMainAndSessionWindows`、`TestPortForwardModalClosesWhenSessionTabSwitchesOrCloses`、`TestPortForwardModalGuardsSessionInputAndChrome`、`TestPortForwardHostSettingsVisibleOutsideWindows` 与 `TestPortForwardManagerTunnelTeardownAndDuplicateGuard`/`TestFinalizeStandaloneTunnelClearsMuxAndState`。
- **Seen**：1×（2026-12-23；关联 `L-006`、`L-028`、`L-029`、`L-097`）
- **正确做法**：新增任何本地策略/监听型功能前先定义 fail-closed 默认值与热更新回收路径；所有检查-使用竞态都用锁内预占 + 插入前复验 + 串行化；跨窗口模态框必须显式携带 owner，并把“弹窗打开”接入所有输入拦截、全屏与原生直显遮挡判定。

### L-205 账号默认编解码的显式标志必须原子化并由同步/重置统一派生，AV1 软编饥饿检测不得漏掉 5–9 fps 或误伤 VP9

- **规则**：
  1. **`CodecExplicitlySet` 只能由 UI 之外的并发读路径读取 `atomic.Bool`**：`selectInitialSessionCodec` 运行在信令/握手 goroutine，禁止直接读取 UI 所有的 `localPrefs.CodecExplicitlySet`；`initLocalUIPrefs`、`applyAccountPreferences`、`applyVideoCodecChoice` 与回退路径必须同步更新原子值。
  2. **显式 AV1 标志必须随账号同步/重置维护**：既然当前出厂默认编解码是 `hevc`，只要当前账号偏好 `DefaultCodec == "av1"` 就应视为显式选择（包括同值同步到另一台设备、账号偏好推送与服务端回执）；`Reset Defaults` 回到 `hevc` 时必须清除该标志。不得仅靠新旧 `DefaultCodec` 值差异推断而漏掉“本地已是 `av1`、服务端也返回 `av1`”的跨设备同步场景。
  3. **软件 AV1 饥饿检测必须只识别 AV1 软件编码器并覆盖 5–9 fps**：`isSoftwareAV1EncoderName` 仅匹配 `libsvtav1`/`libaom-av1`（不得把 `libvpx-vp9`/`libvpx` 当 AV1）；`isSoftwareAV1Starving` 在 `TargetFPS >= 30` 时对 `PipeDropped > 0` 的低帧率、`CaptureFPS >= 10` 但仍低于 `65%` 目标帧率、以及 `4–9 fps` 严重低帧率均触发提示，`0 fps` 静态桌面不误报；启动提示检查不得被 VP9 软编消耗。
- **原因**：`selectInitialSessionCodec` 在握手 goroutine 直接读 `localPrefs.CodecExplicitlySet`，与 UI 的 `applyVideoCodecChoice` 写入构成 Go race；账号同步只比较 codec 值是否变化，导致设备 B 本地同为 `av1` 但标志仍为 false 时把用户显式 AV1 当默认值强制降级。旧 `isSoftwareAV1Starving` 要求 `EncodeFPS >= 10`，4K60 软编 AV1 掉到 5–9 fps 且 `PipeDropped == 0` 时完全不提示；同时旧 `isSoftwareEncoderName` 把 `libvpx-vp9` 当软件 AV1，让 VP9 会话提前消耗一次启动检查。
- **证据**：2026-12-23 同一次 agy 工作区 CR 的 Warning 13–14 与 Suggestion 15；新增并通过 `TestSelectInitialCodecUsesAtomicExplicitFlag`、`TestApplyAccountPreferencesSyncsExplicitCodecFlag`、`TestSoftwareAV1StarvationThresholdsAndEncoderClassification`（含 `libvpx-vp9`/`libvpx` 不触发、静态 `0 fps` 不误报、`8/60 fps` 触发及 `CaptureFPS=30` 低编码触发），并在 `TestHostPolicyWatcherRefreshesActiveMuxCaps` 等回归中保持原 `HostVideoStats` 诊断行为。
- **Seen**：1×（2026-12-23；关联 `L-165`、`L-202`、`L-203`）
- **正确做法**：跨 goroutine 读取的用户偏好一律用原子快照；显式标志必须由最终生效的账号值派生而非仅由差异推断，并在重置/回退/同步/启动四条路径统一维护；编解码器检测用白名单精确匹配并补低帧率、静态桌面和兄弟编码器反例测试。

### L-206 iOS 软件解码 I420 帧的转换与纹理上传不得在 MTKView 主线程绘制路径执行，必须经三缓冲槽在后台队列上传并延迟到 GPU 完成后复用

- **规则**：
  1. **iOS `ZoomableMetalVideoView.draw(in:)` 只允许做轻量命令编码与呈现，禁止调用 `frame.buffer.toI420()`、`MTLTexture.replace(...)` 或任何整帧 CPU 拷贝**：WebRTC `RTCDefaultVideoDecoderFactory` 的 VP9/VP8 解码器（`RTCVideoDecoderVP9`/`RTCVideoDecoderVP8`）输出 CPU `RTCI420Buffer`，而 AV1/HEVC 硬件解码输出 `RTCCVPixelBuffer` NV12 并走 `CVMetalTextureCache` 零拷贝；VP9 若把 I420 转换与 Y/U/V 三平面上传塞进逐帧主线程 `draw`，在 1080p60/2K/4K 下会持续占满主线程，让 SwiftUI 按钮点击、`openSystemIme()` 和锁屏「呼出密码框」看起来完全无响应。
  2. **软件帧必须由 `SoftwareFrameUploader` 在独立串行队列上传到三缓冲 `SoftwareFrameUploadRing` 槽位，并合并过期帧**：`renderFrame` 只更新待上传最新帧与序号；上传队列取 `toI420()` 并写入当前空闲槽，发布后立即切 `latestFrame` 并调度主线程轻量绘制。三槽全部被在途 GPU 绘制占用时最多在 `NSCondition` 上等待 50 ms 后丢弃当前帧，由后续帧覆盖，绝不在主线程等待或拷贝；不得用 `DispatchSemaphore` 统计槽位，否则 uploader/view 在仍有 active 槽时析构会触发 libdispatch `Disposal of a semaphore that is in use` 崩溃。
  3. **槽位生命周期必须等 `MTLCommandBuffer` 完成后再释放**：正在显示或被缩放/平移重复绘制的软件槽通过 `retainForDraw` 计数；被新软件帧替换或切换到硬件 NV12 帧时只标记 retired，等最后一个 command buffer 完成回调 `releaseAfterDraw` 后才允许重新上传，禁止复用仍被 GPU 采样的 `MTLTexture` 造成花屏/阻塞。
- **原因**：2026-12-23 用户反馈「iOS 控制 MacBook，VP9 时点呼出密码框没反应，换成 AV1 或其他编码就正常」。核查确认 iOS 默认走 WebRTC 软件 VP9，`ZoomableMetalVideoView.draw(in:)` 每帧在主线程执行 `frame.buffer.toI420()` 与三张共享纹理 `replace`，且反复覆盖同一组纹理；硬件 AV1/HEVC 走零拷贝 NV12 路径无此拷贝，因此只有 VP9 出现主线程饥饿（按钮/输入法焦点无法及时处理）。
- **证据**：2026-12-23 代码路径对照 `ios/DeskPeerApp/Session/ZoomableMetalVideoView.swift`、`SoftwareFrameUploader.swift`、上游 `RTCDefaultVideoDecoderFactory.m`（VP9 返回软件 `RTCVideoDecoderVP9`）与 `ZoomableMetalVideoView` 原 `draw(in:)` 的 `toI420`+`uploadI420Textures`；新增 `internal/repoguard/ios_video_render_test.go` 的 `TestIOSSoftwareVideoFramesUploadOffMainThread`（base 代码 FAIL：`draw(in:)` 含 `toI420(` 与 `uploadI420Textures`，缺少后台上传路径；修复后 PASS），新增 iOS Core `testSoftwareFrameUploadRingRetiresSlotsUntilGPUFinishes` 与 `DeskPeerCoreVerify` 槽位退休断言，并用 Swift 5.10 桩环境（含 TSan）实测 `SoftwareFrameUploader` 的慢上传不归零、`invalidate(through:)` 只丢弃旧序号并保留更新待上传帧、乱序提交拒绝、暂停恢复、槽位耗尽背压、GPU 完成回收与析构无崩溃；本机为 Windows，尚未进行 iOS 真机回归。
- **Seen**：1×（2026-12-23；关联 `L-202`）
- **正确做法**：所有移动端视频渲染路径都按输出缓冲类型分流：`CVPixelBuffer` NV12 继续零拷贝；任何 CPU `I420`/需要 `toI420()` 的帧必须先在后台串行上传队列写入环形纹理槽，再在主线程只做 Metal 命令编码；新增渲染器时补源码守卫防止主线程拷贝回潮，并在真机核对高分辨率 VP9 下按钮/输入法响应。

### L-207 依赖真实宿主环境的测试必须显式桩定或按平台隔离，禁止锁屏态与符号链接权限制造 Windows 假红

- **规则**：凡通过 `liveSession.startHostPresence()` 验证自动隐私幕布启用、失败审计或结束清理的测试，必须在用例内显式将 `sessionLockedCheckFn` 与 `hostScreenLockedFn` 桩为期望状态，并用 `t.Cleanup` 恢复；只有锁屏延迟启用路径才桩为 `true`，其余自动启用用例统一桩为 `false`。Windows 宿主上的 JVM 单元测试不得假设无法创建符号链接；仅面向 Unix/macOS 的符号链接断言必须用 `File.separatorChar == '/'` 守卫。
- **原因**：2026-12-23 本地 Windows 会话进入锁屏后，`winlock.IsSessionLocked` 返回 `true`，`startHostPresence` 按设计把隐私幕布标记为延迟启用；5 个未桩定主机锁屏态的自动启用测试因此失败（`expected curtain active ... active=false calls=0`）。同日 Android 单元测试在开启开发者模式的 Windows 宿主成功创建符号链接，进入本应仅面向 Unix/macOS 的断言后因 JVM 路径规范化行为差异失败；两者都与本次业务回归无关，但会让锁屏或具备符号链接权限的开发机/runner 出现假红。
- **证据**：2026-12-23 修复前 `bash tools/verify-local.sh repoguard go android` 在 `internal/agentapp` 失败 5 项、Android `FileManagerControllerTest.localizedErrorResolverAndCanonicalProtectedPathsWork` 失败 1 项；新增 `stubHostUnlockedForTest` 与 Unix 符号链接平台守卫后，`internal/agentapp` 全量、`FileManagerControllerTest` 单测与完整 Android 359 项单测 + `lintDebug` + `assembleDebug` + `assembleDebugAndroidTest` 全部 PASS。
- **Seen**：1×（2026-12-23；关联 `L-108`、`L-206`）
- **正确做法**：涉及真实桌面会话状态（锁屏、前台窗口、输入法焦点、显示器拓扑）的单元测试一律通过包级探测函数注入确定值，禁止让测试结果依赖开发机/runner 当时的 Windows 会话状态。

### L-208 端口转发测试必须在连接收尾与异步记账完成后再断言流量指标，禁止客户端刚读完即立即快照

- **规则**：`Mux` 的 `muxToTCPLoop` 在 `writeAll` 返回后才累加 `BytesRecv`，`closeLocal` 在双端 EOF/关闭后才递减 `ActiveConns`；涉及转发吞吐或连接数的测试在客户端 `ReadFull`/`wg.Wait()` 返回后不得立即断言 `SnapshotStats()`，必须通过带超时的轮询等待 `ActiveConns == 0` 且 `TotalConns`/`BytesSent`/`BytesRecv` 达到期望，再断言收敛结果。
- **原因**：客户端从本机 socket 读到对端写入的 hash 时，转发 goroutine 可能刚执行完 `writeAll`、尚未完成计数器加锁自增；`go test -race` 放慢调度后该窗口被放大，客户端 `wg.Wait()` 后立即快照会看到 `ActiveConns:1`、`BytesRecv` 少最后一次响应，造成与业务正确性无关的偶发失败。
- **证据**：2026-12-23 Docker `golang:1.27.3` 执行 `go test -race ./internal/portforward ...` 时 `TestForwardBannerLargeTransferAndHalfClose` FAIL：`ActiveConns:1 TotalConns:3 BytesSent:4719003 BytesRecv:130`（要求 `>=162`）；新增 `waitForRuleStats` 等待连接收尾与计数收敛后，`go test -race -count=5 -run TestForwardBannerLargeTransferAndHalfClose` 连续 5 次 PASS，且 `internal/portforward`、`protocol`、`session`、`hostsession`、`consent`、`server`、`agentapp` 全部 `-race` PASS。
- **Seen**：1×（2026-12-23；关联 `L-108`、`L-204`）
- **正确做法**：异步转发测试以服务端收尾状态（`ActiveConns == 0`）作为计数完整性的同步点，用 5s 上限与 10ms 轮询容忍调度抖动，不通过降低字节阈值或去掉 `-race` 掩盖问题。

### L-209 macOS 统一二进制的 `--agent` 严禁调用 `[NSApplication sharedApplication]`（否则毒化 LaunchServices 导致 `-600` 无法打开应用），且更新后重启必须等待旧 PID 的 ASN 退出并重试 `open`

- **规则**：
  1. **macOS `DeskPeer --agent`（`internal/agentapp`、`internal/input` 等后台路径）绝对禁止调用 `[NSApplication sharedApplication]` 或 `TransformProcessType`**：`DeskPeer.app/Contents/Info.plist` 已配置 `LSUIElement=true` 防止 Dock 弹跳；一旦无 RunLoop / 无 AppleEvent 循环的 `--agent` 调用 `[NSApplication sharedApplication]`（无论是 `Accessory` 还是 `Prohibited` / `TransformProcessType`），macOS `launchservicesd` 都会将其登记为 `top.syngnat.deskpeer` 的活跃 `!signalled` ASN。只要 GUI 退出或未启动，之后任何 `open /Applications/DeskPeer.app`、Finder 双击、Spotlight 或 Dock 点击都会被路由去向 `--agent` 发送 `'aevt'/'rapp'` 并以 `-600 (procNotFound)` 失败，弹出「应用程序“DeskPeer”已不能再打开。」彻底锁死用户。由 `internal/repoguard/macos_bundle_test.go` 固化源码守卫。
  2. **macOS 后台光标识别在不初始化 `NSApplication` 的前提下须通过 `CGSCopyRegisteredCursorImages` 补齐 `Arrow`/`IBeam` 基准哈希**：不调 `[NSApplication sharedApplication]` 时，`NSCursor.currentSystemCursor` 与其余 12 种光标正常可用，仅 `[NSCursor arrowCursor]` / `[NSCursor IBeamCursor]` 返回 `nil`；`internal/input/cursor_shape_darwin.go` 改用规范 `CGImage` RGBA8 像素哈希并在其为 `nil` 时读取 `com.apple.coregraphics.Arrow` / `com.apple.coregraphics.IBeam` 全部缩放层级，实现零 LaunchServices 登记且 100% 识别文本 IBeam 光标。
  3. **macOS 应用内更新重启（`restartForUpdate`）不得直接依赖 `mygo.App.Relaunch()` 的无重试单次 `/usr/bin/open`**：`mygo@v0.10.0` 的 `installAfterExit` 在 `kill -0 "$pid"` 退出后数毫秒内立即执行 `/usr/bin/open "$target"`（不带 `-n` 且不重试），而 macOS `launchservicesd` 在进程死亡后需约 `300–800 ms` 才异步清除旧 GUI PID 的 ASN，极易直接撞上 `-600 (procNotFound)` 导致更新后静默不重启。macOS 更新重启须改走 `cmd/deskpeer/desktop_updater_darwin.go` 的独立脱离脚本 + `beginQuit()`（仍由 `mygo-update` 完成原子 `.app` 替换）：依次等待旧 PID 退出、`Info.plist` 版本号切换完成、`lsappinfo info -app "$pid"` 清空、刷新 `lsregister -f`，再以退避重试 `/usr/bin/open "$bundle"` 并在持续 `-600` 时回退 `/usr/bin/open -n "$bundle"`。同时 `legacyAutostartMigrationConfig("darwin", ...)` 同步刷新缺失 `DESKPEER_LAUNCHD_AGENT` 的既有统一二进制 plist。
- **原因**：2026-12-24 用户反馈「Mac 升级到 0.1.50 之后没有自动重启，手动打开应用报错（应用程序“DeskPeer”已不能再打开。）」。实机逐毫秒抓取 macOS 统一日志（`08:18:24–08:18:29`）与 `lsappinfo` 证实双重叠加根因：（1）`08:18:24.429` 旧 GUI PID 611 退出后，`08:18:24.812` `mygo-update` 立即执行 `open` 撞上 `launchservicesd` 直到 `08:18:25.099` 才完成的 `QUITTING: pid=611`，触发 `-600 procNotFound` 导致更新后未自动重启；（2）`08:18:29.281` 开机自启 LaunchAgent `top.syngnat.deskpeer.agent`（PID 1725，运行 `0.1.50 --agent`）调用 `activation_darwin.go` 中的 `[NSApplication sharedApplication]`，于 `08:18:29.311` 登记为 `ASN:0x0-0x6f06f !signalled type="UIElement"`，此后每次手动打开 `/Applications/DeskPeer.app` 均向 PID 1725 投递 `'aevt'/'rapp'` 失败返回 `-600`。
- **证据**：2026-12-24 实机截图、`open /Applications/DeskPeer.app` 复现 `_LSOpenURLsWithCompletionHandler() failed with error -600`、`lsappinfo info -app 1725` 与 macOS 统一日志逐毫秒取证；6 组独立 `.app` 实机对比实验证实 `Accessory`、`Prohibited`、`TransformProcessType(BackgroundApplication)` 均触发 `-600`，唯独不调 `NSApplication` 时全部 9 类框架（含 `ScreenCaptureKit`/`VideoToolbox`/`AXUIElement`/`NSPasteboard`/`NSCursor.currentSystemCursor`）均保持 `ls_registered=NO` 且 `open` 返回 `0`；新回归测试 `TestMacOSBundleDeclaresLSUIElementForUnifiedAgent`、`TestLegacyAutostartMigrationConfigAcrossDesktopPlatforms` 在旧代码 FAIL、修复后 PASS，并新增 `TestDarwinCursorShapeSupportAndSeedFastPath`（断言无 `NSApplication` 下仍包含 Arrow/IBeam）与 `TestMacPostUpdateRelaunchScript*`。
- **Seen**：1×（2026-12-24；关联 `L-009`、`L-192`）
- **正确做法**：macOS 统一 `.app` 内任何不运行 `[NSApp run]` 事件循环的子进程/后台代理严禁初始化 `NSApplication`；跨退出边界的 `.app` 重启一律等待 `lsappinfo` 清除旧 PID ASN 并带重试与 `open -n` 兜底。

### L-210 Swift 验证目标禁止把上千行断言塞入单一 `main()` 函数，且 PR iOS CI 应使用 `Debug` 构建避免无谓 Release WMO 拖慢 `CI Gate`

- **规则**：
  1. `ios/DeskPeerCore/Sources/DeskPeerCoreVerify/` 必须按职责拆分为多文件与短函数（每函数建议 `<= 350` 行），并以 `@main struct DeskPeerCoreVerify` 放在 `DeskPeerCoreVerify.swift`（多文件目标不可同时存在同名 `main.swift`），严禁把全部验证断言堆进数千行单一 `async throws` `main()` 函数触发 Swift 编译器类型推导/SIL 优化二次方耗时与单核串行编译。
  2. `ios/scripts/build-unsigned-ipa.sh` 通过 `IOS_BUILD_CONFIGURATION`（默认 `Release`）控制 Xcode 构建配置：`.github/workflows/ci.yml` 的 PR/主分支验证传入 `IOS_BUILD_CONFIGURATION=Debug`（跳过 `-O` Whole-Module Optimization 与 `dsymutil`，按单文件并行编译并照常校验编译、链接与 `.ipa` 打包），而 `.github/workflows/release.yml` 与 `.github/workflows/ios-release.yml` 保持默认 `Release` 产出正式优化包。
- **原因**：2026-12-24 PR #184（run `51473171495`）与 PR #183（run `51380952685`）的 `ios` job 在 `macos-15-intel` 上耗时长达 `17–20` 分钟，拖慢所有 PR 合入；抓取消耗日志发现仅 `Compiling DeskPeerCoreVerify main.swift` 单文件（5,288 行、含 3,305 行 `main()`）就独占 `453–487s`（占 `swift test` 阶段近 80%，而 71 项 XCTest 本身编译仅 `12s`、运行仅 `3.5s`），随后 `build-unsigned-ipa.sh` 以 `Release` WMO 编译 `DeskPeerCore` + `DeskPeer` 再占 `6.8–9.5` 分钟。
- **证据**：2026-12-24 Apple M4 本地全量重编基准：`DeskPeerCoreVerify` 拆分前 `56.40s`（单文件 `main.swift`），拆分为 7 个文件与 26 个短验证函数（全部 992 条 `expect` 断言零删减）后全量重编降至 `5.86s`（提速 `9.6×` / 缩短 `89.6%`）且 `swift run DeskPeerCoreVerify` 输出 `all checks passed`；`.github/workflows/ci.yml` 切 `IOS_BUILD_CONFIGURATION=Debug` 后 `go test -count=1 ./internal/repoguard` 全部通过。
- **Seen**：1×（2026-12-24；关联 `L-098`、`L-198`）
- **正确做法**：新增 `DeskPeerCoreVerify` 断言时按领域归入对应 `Verify*.swift` 文件的新独立函数；PR CI 的无签名 IPA 冒烟默认用 `Debug` 配置验证编译与打包链路，正式发布始终保留 `Release`。

### L-211 端口转发 UI 的方向箭头与表单顺序必须统一按「监听端 → 目标端」流量方向表达，且长状态胶囊禁止复用 `MaxWidth: 120` 的 `rawPillBadge`

- **规则**：
  1. 端口转发弹窗（12T / Minimal `cmd/deskpeer/port_forward_view.go` 与 N4 `cmd/deskpeer/ui_n4/portforward/form.go`）的方向分段按钮、N4 图标、下方提示文案、规则列表徽章（`正向 L→R` / `反向 R→L`）与路径展示（`本机 → 远端` / `远端 → 本机`）必须统一按**真实连接/流量方向（监听端 → 目标端）**表达：正向为「访问远端服务（本机 → 远端）」（`Access remote (Local → Remote)`，N4 图标 `icons.ArrowRight`），反向为「暴露本机服务（远端 → 本机）」（`Expose local (Remote → Local)`，N4 图标 `icons.ArrowLeft`）；表单字段顺序同步为首行「监听端口 + 局域网绑定开关」、次行「目标地址 + 目标端口」，与箭头方向及 `L-028` 切换布局锚点稳定一致。
  2. 12T / Minimal 弹窗顶栏的复合连接状态胶囊（如 `已连接 · 独立隧道 (P2P)` / `Connected · Dedicated tunnel (P2P)`）禁止直接复用带 `MaxWidth: 120` + `TruncateMiddle` 的短标签 `rawPillBadge`，必须使用不设 120px 硬截断的 `rawPillBadgeFull`，避免中文状态被截成 `已连接 · 独...道 (P2P)`（`L-029`）。
- **原因**：2026-12-24 用户在 `v0.1.51` 实机打开端口转发新建弹窗截图反馈“这里的描述是不是有问题”：分段按钮写作「正向映射（远端服务 → 本机端口）」与紧邻其下的「在本机监听端口，将连接转发到远端」以及列表的 `正向 L→R` / `本机 → 远端` 箭头完全相反，且同张截图顶栏状态胶囊因 `rawPillBadge` 硬编码 `MaxWidth: 120` 被截断成 `已连接 · 独...道 (P2P)`。
- **证据**：2026-12-24 用户 `v0.1.51` 实机截图；新增 `TestPortForwardModalDirectionCopyFieldOrderAndFullStatusBadge` 在旧代码 FAIL（旧文案 `Forward (Remote → Local)` 与列表 `L→R` 反向、正向表单目标行位于监听行上方、`Connected · Dedicated tunnel (P2P)` 宽度被 `rawPillBadge` 夹死在 `≤ 120px`），修复后 12T / Minimal / N4 中英文全量 PASS。
- **Seen**：1×（2026-12-24；关联 `L-027`、`L-028`、`L-029`、`L-204`）
- **正确做法**：凡带方向箭头（`→` / `←`）的界面控件、图标、副标题、表单行序与列表徽章必须采用同一语义基准；120px 截断的 `rawPillBadge` 仅用于短分组标签，多词状态胶囊统一用 `rawPillBadgeFull`（12T/Minimal）或 `kit.StatusPill`（N4）。

### L-212 Windows 刷新率探测禁用仅凭 `CreateDC("DISPLAY", ...)+GetDeviceCaps(VREFRESH)`，且控制端多屏刷新率上限禁止只盯 `Primary` 主屏

- **规则**：
  1. Windows 显示器刷新率探测（`internal/capture/refresh_windows.go`）必须优先调用 Windows 10/11 权威显示配置 API `QueryDisplayConfig(QDC_ONLY_ACTIVE_PATHS)`（通过 `DisplayConfigGetDeviceInfo(GET_SOURCE_NAME)` 匹配 `\\.\DISPLAYx` 与源矩形，读取 `TargetInfo.RefreshRate` 并回退 `TargetVideoSignalInfo.vSyncFreq` 有理数四舍五入）和 `EnumDisplaySettingsExW(szDevice, ENUM_CURRENT_SETTINGS, &dm, 0)`（读取当前活动 `DEVMODE.DmDisplayFrequency`），合并时取二者有效值（`>= 24 Hz`）的较大值并做分数帧率归整（`59→60`、`119→120`、`143→144`、`164→165`、`179→180`、`239→240`、`299→300`、`359→360`、`479→480`）；旧版 `CreateDC("DISPLAY", ...)+GetDeviceCaps(VREFRESH)` 仅作为前两者均失败时的兜底，且丢弃 `0`/`1`（硬件默认哨兵值）。
  2. 桌面控制端 `localDisplayRefreshHz()`（`cmd/deskpeer/session_refresh.go`）在多屏环境下必须取全部活动本地显示器的最高刷新率（而非仅取 `Primary` 主屏刷新率），并保留短缓存（3s TTL）避免抽屉重绘频繁枚举系统显示设备；单 60Hz 屏幕仍返回 60Hz 以防止浪费解码。
  3. 会话诊断 Markdown 与实时抽屉（`cmd/deskpeer/session_diagnostics.go`、12T 与 N4 `cmd/deskpeer/ui_n4/session/diagnostics.go`）必须同时展示被控端与控制端实际探测到的刷新率（并在用户请求的帧率被夹紧时标出 `requested X fps → effective Y fps`），确保高刷掉到 60fps 的根因一眼可辨。
- **原因**：2026-12-24 用户实测 165Hz 控制端通过深圳 200Mbps TURN 远控 240Hz Windows 被控端时，即便在「显示」里选中 90fps 且编码目标码率已达 `66.4 Mbps`（证明非中继 16Mbps 门限），画面与编码目标仍锁死在 `60 fps`。排查证实双重叠加根因：（1）`refresh_windows.go` 仅调用 legacy GDI `CreateDC("DISPLAY", ...)+GetDeviceCaps(VREFRESH)`，在现代 WDDM / HDR / DRR / 混合显卡高刷显示器上常返回 60Hz；（2）控制端 `localDisplayRefreshHz()` 只看 `mon.Primary`，多屏中若 60Hz 屏为主屏、165Hz 屏为副屏，发往被控端的 `ControlVideo` 在控制端发出前就被静默压回 60fps。
- **证据**：2026-12-24 用户会话诊断报告（`target 66.4 Mbps`、`Stream Resolution: 2560x1440 @ 60 fps`、`60.0 fps / 60 target`，同时 UI 选中 `90`）；新增纯 Go 与桌面回归测试 `TestWindowsRefreshRateSnappingAndRationalConversion`、`TestResolveWindowsMonitorRefreshHz`、`TestBuildCCDRefreshLookupAndMonitorMatching`、`TestLocalDisplayRefreshHzMultiMonitorUsesHighestRefreshRate`、`TestSessionDiagnosticsIncludesHostAndControllerRefreshRates` 与 Windows ABI 结构体尺寸测试 `TestWindowsRefreshStructABISizes` 全量通过。
- **Seen**：1×（2026-12-24；关联 `L-031`、`L-057`）
- **正确做法**：凡涉及显示刷新率探测与 FPS 上限门控，Windows 必须以 CCD (`QueryDisplayConfig`) + `EnumDisplaySettingsExW` 为真源、控制端按全部本地屏幕最高刷新率计算上限，并在会话诊断中显式输出双端探测到的 Hz 与请求/生效帧率。

### L-213 MyGo 主题焦点态禁止改变布局 `BorderWidth`（如 `0→2` 或 `1→2`），必须保持边框厚度不变并用 `FocusRingColor` + `FocusVisible()` 零偏移绘制焦点环

- **规则**：
  1. `internal/ui/desktop/styles/theme_flat.go`、`palette.go`、`theme_n4.go` 及 `internal/ui/desktop/kit/theme/menu.go` 在 `Focused` 状态下严禁修改元素的布局 `BorderWidth`（例如 `RolePrimary` 从 `0px` 跳到 `2px`，或 `RoleSecondary` / `SurfaceKeycap` / `SurfacePrimary` 从 `1px` 跳到 `2px`）。在 Yoga Flexbox 中，改变 `BorderWidth` 会直接撑大自动宽度按钮 `+2dp`~`+4dp`（Retina 下 `+4px`~`+8px`），造成弹窗首帧自动聚焦与随后移焦时按钮肉眼可见地变宽/变窄跳动（违反 `L-028`）。
  2. 按钮与菜单项应传入 `btn.FocusVisible()`（仅键盘导航显环，不因鼠标点击/弹窗打开残留焦点态），样式层保持静息 `BorderWidth` 不变，仅按需着色既有 1px 边框并通过 MyGo 原生绘制层 `.FocusRingColor(...)` 渲染零布局偏移的外焦点环。
- **原因**：2026-12-24 用户在 12T dev 版本打开端口转发弹窗并点击「继承全局规则」开关后，对比截图发现顶栏「+ 添加映射」按钮长度前后不一致（打开时因 `DialogBase` 自动聚焦触发 `theme_flat.go` 的 `el.Border(2, ColorFocusRing)` 实测宽 `215px`，点击开关移焦后回落为 `207px`，缩窄 `8px`）。
- **证据**：2026-12-24 用户两张实机对比截图像素测量（`addBtn W=215 → 207`）；新增 `TestApplySurfaceFocusDoesNotShiftButtonWidth`（覆盖 12T / Minimal / N4 亮暗 6 套主题 × 7 种 SurfaceRole）及 `TestPortForwardWorkbenchTabSettingsPageAndModalOverrideAcrossThemes` 中点击「继承全局规则」前后按钮宽/坐标 `≤ 0.1px` 断言，修复后全量 PASS。
- **Seen**：1×（2026-12-24；关联 `L-028`、`L-029`）
- **正确做法**：凡为可聚焦元素添加焦点视觉反馈，优先使用零布局成本的 `FocusRingColor` / `FocusRing` / 既有同宽边框改色，绝不在 `Focused` 分支里更改 `BorderWidth`。

### L-214 Windows 剪贴板写入图片必须同时发布 `PNG`、`CF_DIBV5` 与 `CF_DIB`（且在 `OpenClipboard` 前完成解码）

- **规则**：
  1. `internal/clipboard/clipboard_windows.go` 写入 `KindPNG` 时严禁只写入自定义注册格式 `"PNG"`；Windows 仅在 `CF_BITMAP` / `CF_DIB` / `CF_DIBV5` 之间自动合成，从不从自定义 `"PNG"` 合成标准位图格式。必须同时写入：原始 `"PNG"` 字节（保证本机 `readWindowsClipboard` 读回字节完全一致、SHA-256 防回环不失效）、`CF_DIBV5`（124 字节 `BITMAPV5HEADER`、bottom-up 32-bit `BI_BITFIELDS` BGRA `LCS_sRGB`，保留透明通道）与 `CF_DIB`（40 字节 `BITMAPINFOHEADER`、bottom-up 24-bit `BI_RGB` BGR、4 字节行对齐、非不透明像素叠白底，兼容微信/QQ/画图/Office/Snipaste 等所有 Win32/GDI 粘贴目标并自动触发 Windows 合成 `CF_BITMAP`）。
  2. PNG→DIB 解码（`prepareWindowsClipboardImage`）必须在 `OpenClipboard()` / `EmptyClipboard()` 之前完成，避免持有全局剪贴板锁做解码或在损坏 PNG 上误清空用户既有剪贴板。
  3. `decodeDIBToPNG` 同时兼容 `BITMAPV2INFOHEADER`（52B）与 `BITMAPV3INFOHEADER`（56B），并在默认压缩略超 `MaxBytes`（8 MiB）时自动用 `png.BestCompression` 重试一次。
- **原因**：2026-12-24 用户反馈 Windows 控 Windows 时剪贴板里的图片无法粘贴使用。排查确认发送端能读取 `CF_DIB`/`CF_DIBV5` 并传出 `KindPNG`，但接收端 `writeClipboardPNG` 只调用了一次 `SetClipboardData(registerFormat("PNG"), ...)`，导致所有依赖 `CF_DIB`/`CF_DIBV5`/`CF_BITMAP` 的 Windows 应用全部把剪贴板视为空图片。
- **证据**：2026-12-24 用户实机反馈 + `internal/clipboard/clipboard_windows.go` `writeClipboardPNG` 源码核实；新增 `TestEncodePNGToDIBFormatsAndRoundTrip`、`TestDecodeDIBV2AndV3Headers`、`TestPrepareAndWriteWindowsClipboardImagePublishesAllFormats` 全量覆盖。
- **Seen**：1×（2026-12-24；关联 `L-053`）
- **正确做法**：跨平台剪贴板图片写入必须满足目标 OS 生态的通用粘贴格式（Windows = `"PNG"` + `CF_DIBV5` + `CF_DIB`），同时保留原始 `"PNG"` 字节确保双向回环去重。

### L-215 会话顶栏点击防闪：按压期须锁存遮挡防原生 presenter 反弹、窗口态须延后至 MyGo 呈现后隐藏、N4 弹窗遮罩不得盖住顶栏

- **规则**：
  1. **顶栏按压期遮挡锁存（`chromePressOcclusionHold`）**：当上一帧存在 `chromeTooltipVisible` 或会话弹窗（`displayPopoverOpen`/`audioPopoverOpen`/`actionsPopoverOpen`）且当前帧顶栏按钮处于 `Pressed()` 时，`finishSessionChromeOcclusionPass` 必须将 `chromePressOcclusionHold` 保持为 `true` 并纳入 `occlusionUIPart`。否则 `WM_LBUTTONDOWN` 立即关闭 Tooltip（`ui/tooltip.go`）或触发 12T 弹窗 `PressedOutside()` 时，`Clicked()` 要等到 `WM_LBUTTONUP` 才打开新弹窗，按压期间原生视频 presenter 会反弹回 `SetVisible(true)`、松手又立刻 `SetVisible(false)`，造成明显双闪。
  2. **真实窗口下延后隐藏原生 presenter 至本帧 Present 之后（`scheduleOccludedPresenterHide`）**：直出视频期间 `MyGoSurface` 底层未绘制 `cs.bitmap`（呈纯黑舞台底色）；若在 `sessionView`/`renderN4SessionView` 构建阶段同步调用 Win32 `SetWindowPos(childHWND, ..., SWP_HIDEWINDOW)`，DWM 会在 MyGo 完成本帧布局、上传位图与 `SwapChain::Present` 前先暴露 1 帧黑屏。真实窗口（`sessionWin != nil`）须先刷新 `occludedUIPart`、同步 `cs.bitmap` 并让 `drawVideoStage` 绘制位图+弹窗，再通过 `go mygo.RunOnMain` 携带单调 `hideGen` 在 `WM_PAINT` 返回、MyGo 完成 `Present` 后的下一个主循环 tick 执行 `SetVisible(false)`；若期间已解除遮挡或关闭，则按 `hideGen` / `stageOccludedHot()` 丢弃过期回调。
  3. **N4 弹窗背景遮罩（`session-pop-dismiss`）不得覆盖窗口顶栏与全屏浮窗胶囊**：窗口模式下 `session-pop-dismiss` 从顶栏底部开始（`Top(max(TitleBar.Height, 40) + 1)`，Agent 双栏 `+46`），全屏浮窗模式下胶囊置 `ZIndex(11)`、弹窗置 `ZIndex(12)`；同时 N4 非弹窗顶栏动作（诊断/全屏/文件/断开/切标签）统一先调用 `closeAllSessionPopovers()`，确保打开任一弹窗时点其他顶栏按钮一步生效而非被遮罩吞掉。全屏浮窗/侧边胶囊容器补 `.OnClick(func() {})` 防止空白处点击穿透到远端桌面。
- **原因**：2026-12-24 用户反馈 Windows 控 Windows 时「上面的操作列点击就闪一下」。无头 UI 复现与代码排查同时确认三层叠加根因：（1）悬浮出现 Tooltip 或切换 12T 弹窗时，`WM_LBUTTONDOWN` 触发 `childHWND` `false→true→false` 闪烁；（2）`handleOccludedPresenterBeforeHide` 在 Build 阶段提前隐藏 `childHWND`，在 MyGo 完成首帧带位图+弹窗 Present 前暴露 1 帧纯黑 `MyGoSurface`；（3）N4 `session-pop-dismiss` 覆盖 `Top(0)`，开着弹窗点顶栏其他按钮只闪关弹窗不触发目标动作。
- **证据**：2026-12-24 无头复现（`12t`/`minimal`/`n4` `visLog=[true false]` 与 N4 `Display->Controls` 失败）；新增 `TestSessionTopBarTooltipClickDoesNotBounceNativePresenter`、`TestSession12TPopoverSwitchPressDoesNotBounceNativePresenter`、`TestSessionN4TopBarControlsClickableWhilePopoverOpen` 与 `TestDeferredPresenterHideWaitsUntilAfterPaintPresent` 全量验证。
- **Seen**：1×（2026-12-24；关联 `L-028`、`L-174`）
- **正确做法**：凡管理顶栏悬浮/弹窗与原生视频直出层的切换，必须同时保证“按压期不断档、先同步并 Present 后隐藏、点击遮罩不越界覆盖操作栏”。

### L-216 Windows 远控起手打字闪屏：隐藏原生 D3D11 子窗必须经主循环后置 + `DwmFlush` 合成栅栏，`MyGoSurface` 须加 `WS_CLIPCHILDREN` 且关弹窗须归还舞台焦点

- **规则**：
  1. **Windows 延后隐藏原生子窗必须采用两阶段“主循环后置 + `DwmFlush` 合成栅栏”**：`scheduleOccludedPresenterHide`（`cmd/deskpeer/video_presenter_bridge.go`、`video_presenter_compose*.go`）在真实窗口下先经 Stage 1（`go mygo.RunOnMain`）严格等待当前 `WM_PAINT`（含位图同步、首次 `sharpVideoShader` 编译与 `d3d11.Renderer.Render`）返回；随后在 Windows 上于后台协程执行 Stage 2（`awaitPresenterHideComposition`：`dwmapi.dll!DwmFlush`，区间 `[8.3ms, 45ms]`，若首次刷新 `< 8.3ms` 则补等一次刷新覆盖 120–240Hz 及 `presentLater`），待 DWM 将 `MyGoSurface` 新回退帧合成上屏后，再切回主线程校验 `hideGen`/`stageOccludedHot()` 并调用 `SetVisible(false)`。`nativeStageDrawHook` 末段命中晚到遮挡时同样必须先同步位图再走 `scheduleOccludedPresenterHide()`，严禁同步隐藏。
  2. **附着 `DeskPeerDirectDisplayChild` 时必须为 `MyGoSurface` 补齐 `WS_CLIPCHILDREN`**：MyGo 创建 `MyGoSurface` 默认仅设 `WS_CHILD | WS_VISIBLE | WS_CLIPSIBLINGS` 而缺少 `WS_CLIPCHILDREN`（`0x02000000`）；`internal/display/presenter_hwnd_windows.go` 的 `ensureHostClipsChildren(hostParent)` 须在挂载子 HWND 时为 `MyGoSurface` 补齐 `WS_CLIPCHILDREN`，确保键入、光标变更或顶栏重绘触发的 `MyGoSurface` `WM_PAINT` 不把子 HWND 区域纳入父窗绘制/裁剪区。
  3. **远端输入法模式下丢弃的本地 `WM_CHAR`/`InputCompose` 须返回 `false`，且关闭顶栏弹窗须归还视频舞台键盘焦点**：`handleTextInput` 与无状态变更的 `handleComposeInput` 在 `useRemoteIME()` 下返回 `false`，避免每个按键在 `WM_KEYDOWN` 之外额外触发一次无意义的 `rt.requestFrame()` / `WM_PAINT`；`closeAllSessionPopovers()` 在关闭已打开弹窗时置位 `stageFocusPending`，防止焦点滞留在顶栏按钮上导致起手按空格/回车误触顶栏按钮并闪屏。
- **原因**：2026-12-24 用户在 Windows 控 Windows 场景补充反馈「打字的时候会先闪一下」。排查确认三处根因：（1）本地 IME 首键起打触发 `childHWND` → `MyGoSurface` 切换（后续因 2.5s `imeComposeHoldDuration` 不再切换，恰好表现为“先闪一下”），即使延后到单次 `go mygo.RunOnMain`（~0.05ms），仍会抢在 DWM 合成 `MyGoSurface` 新帧与 `d3d11.Renderer` 异步 `presentLater` 之前隐藏 `childHWND`；（2）`MyGoSurface` 缺少 `WS_CLIPCHILDREN` 且远端输入法下丢弃 `WM_CHAR` 仍返回 `true` 反复触发 `WM_PAINT`；（3）关闭顶栏弹窗后键盘焦点未回到远控舞台。
- **证据**：2026-12-24 用户实机反馈 + MyGo `d3d11/d3d11.go`（`presentLater`）与 `windows/surface.go`（`wsChild|wsVisible|wsClipSiblings`、`awaitComposition`）源码核实；新增 `TestAwaitPresenterHideCompositionWithBoundsAndSecondFlush`、`TestDeferredPresenterHideTwoStageDWMComposeBarrierAndFirstKeystrokeIME`、`TestClosingSessionPopoverRestoresStageKeyboardFocus`、`TestRemoteIMEForwardsPhysicalKeysImmediatelyAndDropsDuplicateTextOrCompose`（返回 `false` 断言）及 `internal/display` `TestPlatformPresenterZOrderContracts` / `TestResolvePresenterHostHWNDPrefersMyGoSurfaceChild`（`WS_CLIPCHILDREN` 断言）。
- **Seen**：1×（2026-12-24；关联 `L-146`、`L-174`、`L-215`）
- **正确做法**：Windows 平台隐藏覆盖在 MyGoSurface 上的原生 DXGI 子窗必须跨过 `WM_PAINT` 与 `DwmFlush` 两道边界；父容器托管原生 DXGI 子窗必须具备 `WS_CLIPCHILDREN`；不产生 UI 视觉变化的丢弃输入事件返回 `false`。

### L-217 桌面端「本地光标」语义不可与 `HideRemoteCursor` 反转，且 Windows 原生直出子窗禁止用 `WS_DISABLED` 劫持 `WM_SETCURSOR`

- **规则**：
  1. `cmd/deskpeer/session_controller.go` 的 `currentVideoSettings()` 必须下发 `HideRemoteCursor: cs.showLocalCursor`（而非 `!cs.showLocalCursor`），`activePointerCursor()` 在 `!cs.showLocalCursor` 时必须无条件返回 `(ui.CursorNone, true)` 隐藏本地指针（仅显示视频流内远端光标，彻底杜绝 DWM 软件光标烘焙入 DXGI 帧时的永久双光标）；仅在 `cs.showLocalCursor == true` 时隐藏远端硬件光标并绘制零延迟同步本地光标（非支持平台退化为显示本地箭头），且 N4 `操作` 弹窗与 12T 保持对等提供 `Local cursor` 开关。
  2. Windows `DeskPeerDirectDisplayChild`（`internal/display/presenter_hwnd_windows.go`）在 DirectComposition 模式下必须使用 `WS_EX_NOPARENTNOTIFY | WS_EX_LAYERED | WS_EX_TRANSPARENT` + `WS_CHILD | WS_CLIPSIBLINGS`（并立即 `SetLayeredWindowAttributes(hwnd, 0, 255, LWA_ALPHA)`）而**不得**挂载 `WS_DISABLED`。带 `WS_DISABLED` 的子 HWND 会令 Windows 向父窗 `MyGoSurface` 发送 `LOWORD(lParam) == HTERROR` 的 `WM_SETCURSOR`，绕过 MyGo `if loword(lp) == htClient` 并落入 `DefWindowProcW`，每帧鼠标移动均被强行重置为 `IDC_ARROW`，导致 `ui.CursorNone` 与同步光标形状在 Windows 上全部失效。
- **原因**：2026-12-24 用户在 Windows 控 Windows 实测反馈「设置好像没用，没选显示光标结果还有光标」（同时 Mac 控 Windows 正常）。复盘录屏帧与源码确认双重根因：（1）`HideRemoteCursor: !cs.showLocalCursor` 导致开关关闭和开启时两端都会渲染本地光标，且被控端 DWM 软件光标烘焙入 DXGI 帧时彻底无法消除双光标；（2）Windows 端 `childHWND` 的 `WS_DISABLED` 破坏 `WM_SETCURSOR(HTCLIENT)`，使 `SetCursor(NULL)` 无法隐藏本地光标（macOS 用 `CAMetalLayer` 无子 HWND，故不受此影响）。
- **证据**：2026-12-24 用户 Windows 录屏（`media_1798092930110_03d2430c.mp4` 帧 `15`/`135` 同时可见本地大箭头与远端 57% 缩放小箭头）与 `操作` 弹窗截图（`本地光标` 为关）；新增/更新 `TestSyncedNativeCursorShapeAndFallbackMode`、`TestChildPresenterCreateStylesSelectsClickThroughLayeredForDComp` 与 `TestPlatformPresenterZOrderContracts` 全量验证。
- **Seen**：1×（2026-12-24；关联 `L-028`、`L-215`）
- **正确做法**：本地光标开关关闭 = 绝对隐藏本地指针 + 显示远端光标，开启 = 隐藏远端光标 + 同步本地指针；Windows 鼠标穿透视频覆盖层优先采用 `WS_EX_LAYERED | WS_EX_TRANSPARENT` + DirectComposition 而非 `WS_DISABLED`。

### L-218 Windows 原生视频直出子窗禁止与 `MyGoSurface` 嵌套双 `CreateSwapChainForHwnd` Flip 交换链，必须优先走 DirectComposition (`CreateSwapChainForComposition`)

- **规则**：
  1. `internal/display/presenter_com_windows.go` 与 `presenter_windows.go` 在 Windows 8/10/11 上必须优先通过 `dcomp.dll!DCompositionCreateDevice` + `IDXGIFactory2::CreateSwapChainForComposition`（`DXGI_ALPHA_MODE_IGNORE` 优先，回退 `PREMULTIPLIED`）+ `IDCompositionDevice::CreateTargetForHwnd(childHWND, TRUE)` + `IDCompositionVisual::SetContent` 合成视频帧，并在 `ResizeBuffers` 后调用 `Commit()`、销毁/重绑设备锁内先解除并释放 DirectComposition 对象再释放 `swapChain`。
  2. 仅当 `dcomp.dll` 或 `CreateSwapChainForComposition` 不可用时才回退 `CreateSwapChainForHwnd`，且回退前必须经 `EnsureLegacyFallbackStyle()` 移除 `WS_EX_LAYERED`（DXGI 拒绝在 `WS_EX_LAYERED` 句柄上创建 Flip-model HWND 交换链）。
- **原因**：2026-12-24 用户在 Windows 控 Windows 实测反馈「不动放着过一会也会闪」。排查确认即使无任何键鼠操作，`telemetryLoop` / `videoDisplayLoop` 仍会每 5s 在 RTT/FPS 波动 ≥ 3 时刷新顶栏并调用 `MyGoSurface` 的 `IDXGISwapChain1::Present1()`；当父窗 `MyGoSurface` 与子窗 `DeskPeerDirectDisplayChild` 各自持有 `CreateSwapChainForHwnd` Flip 交换链时，DWM 存在已知父子 Flip 合成 Z 序竞态，会短暂将父窗 `#121212` 背景闪到视频子窗之前。
- **证据**：2026-12-24 用户 Windows 闲置闪屏反馈 + 录屏帧 `194`（顶栏正常、整个舞台单帧闪 `#121212`）+ Microsoft DWM/DXGI 文档核实；新增 `TestWindowsPresenterDirectCompositionTeardownAndFallback` 与 `TestPlatformPresenterZOrderContracts` 契约校验。
- **Seen**：1×（2026-12-24；关联 `L-215`、`L-216`、`L-217`）
- **正确做法**：凡在 `MyGoSurface` 上叠加 Windows 硬件直出视频子窗，必须通过 DirectComposition 视觉树解耦交换链重定向表面，避免父子双 HWND Flip 交换链互相闪覆。

### L-219 高带宽 TURN 中继同样经由公网家庭上行，必须启用启动缓发与大关键帧速率上限，且 `rewritePlainICEHosts` 必须保留自定义节点凭据

- **规则**：
  1. `internal/agentapp/video_pacing.go` 对高带宽 TURN（`relay && !tightRelay`，如 200 Mbps 深圳中继）不得按 `2x` 无上限突发发送关键帧，必须与 WAN Direct 一致启用启动期缓发（前 4 帧 `<= 20 Mbps`）与大关键帧（`> 120 KB`）上限（`<= 28 Mbps`），同时保持普通 P 帧按完整 `rateBps` 低延迟发送；`video_rtcp.go` 对高码率中继链路在首轮持续 PLI 风暴即按 `70%` 阶梯降码率，避免无 RTCP 丢包上报时停留在高码率循环数分钟。
  2. `internal/client/client.go` 的 `rewritePlainICEHosts` 重写 `TurnNodes` 时必须复制保留 `Username`、`Credential` 与 `Custom` 字段；`repairFakeTurnDNS` 对多主机 DNS 探测必须并发且限定短超时（1.5s），不得串行阻塞。
- **原因**：2026-12-24 用户反馈经深圳 200 Mbps TURN（RTT ~100ms）连接长达三四分钟才出画。排查确认 `newRTPStreamPacerForTransport` 仅对 `!relay && wanDirect` 启用启动缓发与大帧限速，高带宽 TURN 的 `startupFrames = 0` 且 `rateBps = largeFrameRateBps = targetBps * 2`（1440p60 目标 66.4 Mbps 时瞬时突发 `132.8 Mbps`，上限仅被 94 Mbps 线速门挡住），直接打爆 30–50 Mbps 家宽上行导致首帧 IDR 持续丢包 `rtp_gap`、控制端永远卡在“等待首帧”，且首轮无丢包确认的 PLI 风暴不降码率，需要连续多轮 20–40s 周期逐步降到可过上行带宽后才出画；此外 `rewritePlainICEHosts` 在代理 Fake-IP 环境会清空自定义 TURN 凭据。
- **证据**：2026-12-24 用户深圳 200M TURN 3–4 分钟连接反馈及前序诊断（`RTT 100.7 ms`、`target 66.4 Mbps`、`lastReason=rtp_gap`）；新增 `TestWideTURNStartupAndLargeKeyframePacingCapsResidentialUplinkBurst`、`TestHighBitrateRelayPLIStormStepsDownOnFirstStormWithoutReportedLoss`、`TestRewritePlainICEHostsPreservesCustomTurnNodeCredentials` 与 `TestRepairFakeTurnDNSRunsConcurrently`。
- **Seen**：1×（2026-12-24；关联 `L-069`、`L-124`）
- **正确做法**：凡走 TURN（无论中继节点带宽标称多高）均视为 WAN 公网路径，冷启动前若干帧与大 IDR 关键帧必须受家宽友好速率门控，ICE 凭据重写遵循整结构体拷贝防止漏字段。

### L-220 Windows 11 DRR 刷新率探测不得被 `TargetInfo.RefreshRate` 60 Hz 闲置档位遮蔽 `vSyncFreq`，且多屏 DPI 需按物理边界并支持服务桌面切换

- **规则**：
  1. `internal/capture/refresh_windows_logic.go` 的 `buildCCDRefreshLookup` 对每条活动 CCD 路径必须取 `max(targetRate, vSyncFreq)`（而不能仅在 `targetRate == 0` 时才读 `vSyncFreq`）。
  2. `internal/capture/refresh_windows.go` 查询 CCD 优先传 `QDC_ONLY_ACTIVE_PATHS | QDC_VIRTUAL_MODE_AWARE`（失败回退 `QDC_ONLY_ACTIVE_PATHS`）；通过 220 字节显示联合体 `winDisplayDevMode` 同时读取 `EnumDisplaySettingsExW` 的物理边界（与 `screenshot.GetDisplayBounds` 对齐，规避混 DPI 逻辑/物理坐标失配）和活动刷新率；当在 `LocalSystem` 服务非活动桌面下返回空或 ≤ 60 Hz 时，在独立 `LockOSThread` 协程中切入 `OpenInputDesktop` 重探。
- **原因**：2026-12-24 升级 v0.1.53 后 165Hz 控制端远控 240Hz Windows 被控端仍锁 60fps。排查确认 Windows 11 动态刷新率（DRR）在桌面静止时会把 `DISPLAYCONFIG_PATH_TARGET_INFO.RefreshRate` 降到 `60 Hz`，而 `DISPLAYCONFIG_TARGET_MODE.targetVideoSignalInfo.vSyncFreq` 仍为真实物理高刷（165/240 Hz）；原代码 `if hz == 0` 写法导致非零的 60 Hz 直接遮蔽 165/240 Hz，使控制端 `localDisplayRefreshHz()` 或被控端 `monitor.RefreshRate` 仍回落 60 Hz。
- **证据**：2026-12-24 用户 v0.1.53 实测反馈「帧数也没解决还是 60」；新增 `TestBuildCCDRefreshLookupPrefersHighVSyncOverDRR60HzFloor` 与 `winDisplayDevMode` ABI 偏移校验 `TestWindowsRefreshStructABISizes`。
- **Seen**：2×（2026-12-24；延续 `L-212`）
- **正确做法**：Windows 活动 CCD 刷新率一律取 `max(targetRate, vSyncFreq)` 并对齐 `DEVMODE` 物理坐标，避免 DRR 闲置 60 Hz 或混 DPI 错配静默锁死高刷会话。

### L-221 桌面端新会话「本地光标」必须默认开启并持久化，且 `showLocalCursor` 跨协程读写必须互斥防竞态

- **规则**：
  1. `cmd/deskpeer/local_prefs.go` 的 `LocalUIPrefs` 必须以 `ShowLocalCursor *bool`（缺省 `nil` 时默认 `true`）持久化用户「本地光标」开关；`cmd/deskpeer/session_start.go` 新建会话必须按 `a.effectiveShowLocalCursor()` 初始化 `showLocalCursor`（默认 `true`，即默认启用 `HideRemoteCursor: true` + 0 ms 本地同步硬件光标），用户手动关闭（如无物理鼠标宿主机存在 DWM 软件光标烘焙时）后跨会话保持 `false`。
  2. `cs.showLocalCursor` 必须收敛为单一 `atomic.Bool` 事实源（`session_start.go` 通过 `cs.showLocalCursor.Store(a.effectiveShowLocalCursor())` 初始化，`toggleLocalCursor()` 通过 CAS 循环无锁翻转，`localCursorEnabled()`、`currentVideoSettings()`、`ControlCursor` 与指针热路径 `activePointerCursor()` 统一调用 `cs.showLocalCursor.Load()`），杜绝双字段脑裂并保持 `activePointerCursor()` 对 `cs.mu` 100% 无锁（受 `TestPointerHotPathIsLockFreeOfSessionMutex` 守卫）。
- **原因**：`v0.1.54`（`08d2f6d5` / `L-217`）在反转 `HideRemoteCursor: cs.showLocalCursor` 极性后，遗漏了在 `session_start.go` 将新建会话的 `showLocalCursor` 默认设为 `true`（留作 Go 零值 `false`），导致所有桌面端会话默认隐藏 0 ms 本地硬件光标（`ui.CursorNone`）、退化为仅展示视频流回环光标；在 ~100 ms RTT 的 TURN 中继链路上光标滞后 120–160 ms，用户立即感到“鼠标没之前跟手了”，且同时触发宿主机 `HideRemoteCursor=false` 合成路径暴露光标黑块（见 `L-222`）。
- **证据**：2026-12-25 用户升级 `v0.1.54` 实测反馈「鼠标也没之前跟手了」并附远端光标黑块截图；新增 `TestNewDesktopSessionDefaultsLocalCursorOnAndPersistsToggle`（旧代码 `FAIL`：新会话 `showLocalCursor` 为 `false` 且切换不落盘，修复后含 `-race` 全量 `PASS`）。
- **Seen**：2×（2026-12-24、2026-12-25；延续 `L-217`）
- **正确做法**：调整布尔开关极性时必须同步审查所有生产构造入口的默认初值与本地持久化兼容（`*bool` 缺省回落期望默认值），严禁让结构体零值悄悄翻转出厂默认体验。

### L-222 Windows 零拷贝 `D3D11CaptureStream` 叠加远端光标禁止依赖默认关闭 Alpha 的 `VideoProcessorBlt` 子流，必须启用 3D `SRC_ALPHA/INV_SRC_ALPHA` 混合（并在子流回退显式开启 `VideoProcessorSetStreamAlpha`）

- **规则**：
  1. `internal/media/capture_d3d11_windows.go` 与 `capture_d3d11_cursor_windows.go` 在 `!s.hideCursor` 合成远端鼠标指针时，主路径必须在 `s.bgraTex` 进入单流 `VideoProcessorBlt` 之前，先用 `CopySubresourceRegion` 备份光标裁剪区底层桌面像素，再通过 D3D11 3D 管线（`D3D11_BLEND_SRC_ALPHA` / `D3D11_BLEND_INV_SRC_ALPHA`）将直通 Alpha 的 `s.cursorTex` 混合到 `s.bgraTex`、解绑 `OMSetRenderTargets` 执行 `VideoProcessorBlt`，随后立即还原备份块以保持 `s.bgraTex` 纯净。
  2. 当 3D 光标着色器不可用回退至双流 `VideoProcessorBlt` 时，必须调用 `ID3D11VideoContext::VideoProcessorSetStreamAlpha(vp, 1, TRUE, 1.0f)`（`vtbl[32]`，`amd64` 经栈槽传递 `1.0f` 返回 `true`；`arm64` 因 AAPCS64 浮点寄存器 `S0` 限制返回 `false` 并跳过双流回退，严禁在未开启 Alpha 时挂载 `streams[1]`）。同时 `updatePointerTextureOnWorker` 在 `CreateVideoProcessorInputView` 失败时仍须保留 `s.cursorTex`（并允许回退仅 `D3D11_BIND_SHADER_RESOURCE`），保证 3D 光标合成不受小纹理 VP 限制影响。
- **原因**：Direct3D 11 `ID3D11VideoContext::VideoProcessorSetStreamAlpha` 的 `Enable` 默认值为 `FALSE`（官方规范明示 *Alpha blending is disabled by default*）；原代码误以为平面 Alpha 默认 `1.0` 即可生效而跳过了 `VideoProcessorSetStreamAlpha`，导致 `ID3D11VideoProcessor` 将 `B8G8R8A8_UNORM` 光标纹理周围 `(0,0,0,0)` 透明像素当作不透明纯黑直接覆盖桌面，且部分显卡驱动根本不支持 `D3D11_VIDEO_PROCESSOR_FEATURE_CAPS_ALPHA_STREAM`。
- **证据**：2026-12-25 用户 `v0.1.54` 实机截图（`media_1798162071229_68ea3ce5.png`：白色桌面上白色箭头光标四周出现 `32×32` 缩放后 `23×23` 的纯黑方块）；新增 `TestWindowsD3D11CaptureCursorAlphaBlendingContract` 与直通 Alpha 合成纯 Go 校验测试（旧代码 `FAIL`，修复后全平台及 `windows/{amd64,arm64}` 交叉测试编译全部 `PASS`）。
- **Seen**：1×（2026-12-25）
- **正确做法**：GPU 叠加带透明通道的 UI/光标图层优先走全显卡通用的 D3D11 3D `ID3D11BlendState`（配合裁剪块备份/恢复与 `OMSetRenderTargets` 解绑防读写冲突）；凡调用含浮点参数的 Windows COM 虚表方法须显式核对 `amd64` `XMM` 与 `arm64` `S/D` 寄存器 ABI。

### L-223 Windows DirectComposition 视频子窗必须携带 `WS_EX_NOREDIRECTIONBITMAP` 并延后首次/缩放 `Commit()` 至 `Present` 之后，且遮挡隐藏必须排空 MyGo `presentLater` 队列与全部中段同步隐藏入口

- **规则**：
  1. `internal/display/presenter_hwnd_windows.go` 在 DirectComposition 模式下创建 `DeskPeerDirectDisplayChild` 必须包含 `WS_EX_NOREDIRECTIONBITMAP`（`0x00200000`，旧内核不支持时回退无该位），由自定义 `WndProc` 拦截 `WM_ERASEBKGND`（返回 `1`）与 `WM_NCHITTEST`（分层穿透态返回 `HTTRANSPARENT`），消除 `SetLayeredWindowAttributes(..., 255, LWA_ALPHA)` 分配的全尺寸纯黑 GDI 重定向位图；同时在 `WS_EX_NOREDIRECTIONBITMAP` 生效时不得因 `SetLayeredWindowAttributes` 返回 `0` 而误毁窗口。此外因 Windows 上 `WS_EX_NOREDIRECTIONBITMAP` 创建后不可通过 `SetWindowLongPtrW` 移除，回退 `CreateSwapChainForHwnd` 时 `EnsureLegacyFallbackStyle() uintptr` 必须在同一消息循环线程上销毁并重建不含 `WS_EX_NOREDIRECTIONBITMAP` / `WS_EX_LAYERED` 的子 HWND（保留父窗、边界与可见性）并返回新 `hwnd`，由 `windowsPresenter` 在创建交换链前更新 `childHWND`（重建失败时清零 `childHWND` 并报错）。
  2. `internal/display/presenter_com_windows.go`、`presenter_windows.go` 与 `presenter_d3d11_windows.go` 不得在新建空白交换链或 `ResizeBuffers` 清零后台缓冲后立即调用 `IDCompositionDevice::Commit()`，必须标记 `needsCommit` 并在 `presentSwapChainLocked()` 完成 `IDXGISwapChain::Present` 后原子 `Commit()`（`Close` 拆除时仍立即提交解绑）。
  3. `cmd/deskpeer/video_presenter_compose_windows.go` 的 `awaitPresenterHideComposition` 在首轮 `DwmFlush` 后必须经带超时的 `mygo.RunOnMain` 排空 MyGo `d3d11.Renderer` 因 `!r.lat.ready()` 延后投递的 `r.presentPending`（`Present1(1, 0)`），再等待至少两轮 DWM 合成（`minWait = 20ms`）后才允许隐藏 `childHWND`；同时端口转发弹窗（`openPortForwardModalWithOwner`）、文件拖拽悬停（`setFileDragOver`）与文件管理器切换（`toggleFileManager`）必须统一经 `handleOccludedPresenterBeforeHide()` 先将 GPU 表面同步至 `cs.bitmap` 再延后隐藏，非视频舞台遮挡（如快捷键在 `WM_PAINT` 外触发 `toggleFileManager()`）须经 `uiPaintGen`/`hideArmedPaintGen` 等待至少一轮 UI 帧绘制（受 `deferredHideFallbackRepaintTimeout` 兜底）后才允许 Stage 1 隐藏 `childHWND`；且 `nativeStageDrawHook` 禁止在空闲顶栏刷新时拿旧序号帧覆盖 `tryPresentNativeFastPath` 已上屏的新帧。
- **原因**：`v0.1.54` 上线后用户反馈「还是会闪黑屏」。逐层核查确认四处残留黑闪缺口：（1）`WS_EX_LAYERED` 子窗缺少 `WS_EX_NOREDIRECTIONBITMAP` 会分配不透明纯黑 GDI 重定向位图，且新建/缩放空白交换链提前 `Commit()` 会在首帧上屏前暴露黑帧；（2）MyGo `d3d11.Renderer` 在顶栏悬停动效后 `!r.lat.ready()` 为真时将 `Present1(1, 0)` 推迟到下一 VSync 的主线程回调 `r.presentLater`，原 `8.3ms` `DwmFlush` 早于 `MyGoSurface` 回退画面上屏就隐藏了 `childHWND`（尤其在 Windows 11 DRR 60Hz 空闲档位需 ~33ms）；（3）端口转发、文件管理器与拖拽入口仍同步调用 `hideNativePresenter()` 裸露 `#141117` 舞台底色；（4）`tryPresentNativeFastPath` 先写 `b.presentedFrame` 后写 `videoPresent.presented` 的窗口期会让 `nativeStageDrawHook` 误触发重复重绘。
- **证据**：2026-12-25 用户升级 `v0.1.54` 实测反馈「还是会闪黑屏」、前序录屏帧 `#141117`（灰度均值 `19.0`）核验及 MyGo `internal/gpu/d3d11/{d3d11,latency}.go` / `internal/windows/titlebar.go` 源码交叉验证；新增 `TestWindowsDirectCompositionNoRedirectionBitmapAndDeferredCommit` 与 `TestSessionMidBuildActionsDeferPresenterHideAndPreventStaleRePresent`（旧代码均真实 `FAIL`，修复后全量 `PASS`）。
- **Seen**：2×（2026-12-24、2026-12-25；延续 `L-215`、`L-216`、`L-218`）
- **正确做法**：Windows DirectComposition 子窗一律配齐 `WS_EX_NOREDIRECTIONBITMAP` 并把 `Commit()` 绑定到真实帧 `Present` 之后；任何从原生直显切换到宿主 UI 画布的隐藏栅栏，都必须严格跨过宿主渲染器的异步 `presentLater` 主线程队列与 DWM 物理扫描周期，且严禁业务按钮在中段绕过栅栏同步隐藏原生层。

### L-224 Windows DXGI 远端光标不可仅依赖 `AcquireNextFrame` 指针元数据与单路径 3D 着色器，须支持热切换 `SetHideCursor`、Win32 `GetCursorInfo` 兜底及 4KB Staging 直通 Alpha 回退

- **规则**：
  1. Windows `D3D11CaptureStream`（`internal/media/capture_d3d11_windows.go`、`capture_d3d11_win32cursor_windows.go`）与 `DXGIDisplayStream`（`internal/capture/dxgi_windows.go`、`dxgi_win32cursor_windows.go`）在 `hideCursor=false` 时不得仅依赖 `DXGI_OUTDUPL_FRAME_INFO.PointerPosition.Visible != 0 && PointerShapeBufferSize > 0`：当 DXGI 报 `Visible=1` 但缺失形状（`PointerShapeBufferSize == 0`）、或 Windows 因无物理鼠标/合盖/虚拟屏/远程 `SendInput` 报 `CURSOR_SUPPRESSED (0x2)`、或新开/刚显露的复制流尚未收到 DXGI 硬件指针且 `GetCursorInfo` 报 `CURSOR_SHOWING (0x1)` 时，必须从 Win32 `GetCursorInfo` + `GetIconInfo` + `GetDIBits`（含 `LoadCursorW(IDC_ARROW)` 与内置 16×16 箭头兜底、按 `HCURSOR` 缓存并按显示器 `srcBounds` 映射热点）补全光标位图与位置，并在静止桌面 `DXGI_ERROR_WAIT_TIMEOUT` 时响应兜底光标移动出帧；`GetFramePointerShape` 遇 `DXGI_ERROR_MORE_DATA`（`0x887A0003`）须按 `reqSize` 扩容重试；GDI 采集同样须放行 `CURSOR_SUPPRESSED`。
  2. `D3D11CaptureStream` 的 3D 光标着色器管线（`capture_d3d11_cursor_windows.go`）在共享 `s.devCtx`（同时供 `NVENC`/`ID3D11VideoContext` 使用）上绘制前必须清零 `GS`/`HS`/`DS`、`OMSetDepthStencilState` 与 `RSSetScissorRects`，并在 3D 管线不可用时优先落到仅拷贝光标裁剪区（~4 KB）的 `blendCursorOntoDesktopCPUStagingOnWorker`（直通 Alpha 混合 + 还原），避免落入在 `AYUV` 4:4:4 或 `arm64` 上被静默回退为单流丢光标的双流 `VideoProcessorBlt`；单色光标 XOR 像素（如浅色界面 I-beam）在直通 Alpha 下须使用浅/深双底可见的高对比中性灰而非纯白。
  3. Windows 原生采集源（`D3D11CaptureStream`、`DXGIDisplayStream`、`gdiCaptureStream`）必须实现 `SetHideCursor(bool)` 并在 `runNativeMediaVideoRun` 中原位热切换光标显隐、立即刷新一帧（含 `DXGIDisplayStream` 经最近 `stagingTex` 一次性水合 `lastBGRA`）并下发 `ControlVideoStatus`，避免开关「本地光标」时重建 `DuplicateOutput` + `NVENC` 丢失 DXGI 指针状态并造成黑屏/无光标窗口。
- **原因**：2026-12-25 用户升级 `v0.1.55` 后在 Mac 远控 Windows 笔记本（`DESKTOP-P68O8P6`，`1440p · 57fps · 4:4:4 · P2P`）实测反馈「关掉本地光标之后直接看不到鼠标了」。根因叠加：（1）`v0.1.55` 默认开启本地光标（`HideRemoteCursor=true`），中途关闭时旧逻辑拆毁并重建 `DuplicateOutput`+`NVENC`，新复制流在远程 `SendInput`/打字隐匿（`SPI_GETMOUSEVANISH`）/无物理鼠标（`CURSOR_SUPPRESSED`）或未变形状时 `PointerPosition.Visible == 0` 或 `PointerShapeBufferSize == 0`，而 DXGI 零拷贝与 CPU 采集均无 Win32 `GetCursorInfo` 兜底，导致 `hasPointer`/`ptrVisible` 持续为假；（2）若 3D 光标着色器在共享 `NVENC` 上下文或特定驱动下失败/被脏 3D 状态吞掉，旧回退走双流 `VideoProcessorBlt` 在 `AYUV` 4:4:4 下易报 `E_INVALIDARG` 并回落单流直接丢弃光标；（3）单色 XOR 文本光标被转成纯白 `(255,255,255,192)` 在浅色 IDE 上完全不可见。
- **证据**：2026-12-25 用户实机截图（`media_1798172639204_9e2ffc4d.jpg`：`操作` 弹窗中 `本地光标` 已关闭、`1440p · 57fps · 4:4:4 · P2P`，画面无任何鼠标指针）；新增 `TestWindowsD3D11CursorWin32FallbackAndCPUStagingContract`、`TestDXGICursorWin32FallbackPolicyAndComposite`、`TestRunNativeMediaVideoRunAppliesHideCursorLiveWithoutRestart` 及 Win32 GDI/Cursor 结构体 ABI 尺寸校验全量通过。
- **Seen**：1×（2026-12-25；延续 `L-217`、`L-221`、`L-222`）
- **正确做法**：Windows 远端光标采集始终坚持「DXGI 硬件指针为主 + Win32 `GetCursorInfo` 兜底（含 `CURSOR_SUPPRESSED` 与静态超时驱动）+ 3D/4KB Staging 双重直通 Alpha 合成 + 原位热切换 `SetHideCursor`」四重保障，杜绝关闭本地光标后两端同时无光标。

### L-225 Windows DirectComposition 显隐禁止反复触发 `SetWindowPos(SWP_HIDEWINDOW/SWP_SHOWWINDOW)`，须改用 `IDCompositionVisual::SetContent` 原子切换、延迟视口收缩、双轮 60Hz 合成栅栏、浮层退出保持与着色器预热

- **规则**：
  1. **DirectComposition 视觉树原子显隐与缩放后置定位**：`internal/display/presenter_com_windows.go`、`presenter_windows.go` 与 `presenter_d3d11_windows.go` 在 `WS_EX_NOREDIRECTIONBITMAP` + DirectComposition 生效时，子 HWND 仅在首次显示且视觉内容为 `NULL` 时调用一次 `childWin.SetVisible(true)`，此后所有隐藏/恢复一律在共享设备锁内执行 `ID3D11DeviceContext::Flush`（`vtbl[111]`）+ `IDCompositionVisual::SetContent(swapChain / NULL)` + `IDCompositionDevice::Commit()`（`dcompChildSurface.setContentVisible`），**严禁**再发跨线程 `SetWindowPos(SWP_HIDEWINDOW / SWP_SHOWWINDOW)` 抖动宿主 `MyGoSurface` 的 `WS_CLIPCHILDREN` 裁剪区；可见态 `SetViewport` 伴随尺寸变化时必须先 `ResizeBuffers` 并延迟 `childWin.SetPos` 至 `Present` + `Flush` + `DComp Commit` 完成后在设备锁外落位（`pendingPos` / `flushPendingPosLocked`），彻底消除 `DXGI_SCALING_STRETCH` 拉伸旧缓冲或暴露清零缓冲。
  2. **双轮 60Hz 隐藏合成栅栏与视口收缩延后提交**：`cmd/deskpeer/video_presenter_compose.go` / `video_presenter_compose_windows.go` 在 `minWait > 0`（`24ms` 起、`120ms` 封顶）时必须执行至少 `2` 轮 `(drainMyGoMainOnce + DwmFlush)`（至多 `4` 轮），避免 Windows 11 DRR 60Hz 空闲档位上 `DwmFlush #1 + #2`（~33ms）早早满足 `minWait` 而漏掉 `drain #1` 之后才到达的 MyGo `d3d11.Renderer` 异步 `r.presentLater`；实时 Windows 窗口发生覆盖区收缩（`viewportShrinksCoveredRect`，如点击诊断按钮展开 368px 抽屉或弹出顶部告警条）时，`nativeStageDrawHook` 必须延后经 `dispatchDeferredViewportShrink` 等 `MyGoSurface` 画完抽屉并经 DWM 合成后再原子执行 `SetViewport + PresentSurface`。
  3. **浮层退出过渡与工具栏按钮间隙保持 + 着色器预热 + 失败不锁存 + 黑边色对齐**：`cmd/deskpeer/session_chrome_tooltip.go` 在实时窗口且直显已隐藏（`!b.visible`）的前提下，关闭弹窗（`ToolbarPopoverExit + 20ms`）、关闭模态框如端口转发（`DurationPopOut + 20ms`）以及指针跨越顶栏按钮 6px/13px 间隙（`120ms`）期间通过 `chromeExitHoldActive` + `c.After(...)` 保持回退画布直至退出动效或间隙结束再一次性原子恢复直显（若待执行隐藏尚未真正隐藏且已被取消则绝不加长保持）；`cmd/deskpeer/session_video_shader.go` 在实时桌面会话启动/首帧即后台调用 `prewarmSharpVideoShaderAsync()` 提前触发 Windows `d3d11.PrecompileEffect`，消除首次点顶栏按钮触发的 100ms–1s `D3DCompile` 卡顿；`syncPresentedSurfaceToBitmap()` 改返回 `bool`，仅在真实写入 `cs.bitmap` 后才锁存 `bitmapSynced = true`；`drawVideoStage` 在回退绘制且存在黑边时填充 `#000000` 与直显底色一致。
- **原因**：`v0.1.55` 实测鼠标与常规黑闪改善后，用户反馈点击顶栏 6 个按钮（诊断、显示、操作、音频、文件传输、端口转发）仍会闪烁。逐路径核查 DeskPeer 与 MyGo `v0.10.0` 源码确认 5 处叠加根因：（1）`SetVisible` 仍在 DComp 子窗反复跨线程调用无 `SWP_NOREDRAW` 的 `SetWindowPos(SWP_SHOWWINDOW/HIDEWINDOW)` 扰动 `MyGoSurface` 裁剪区，且 `PrimeSurface` 未 `Flush` 也未提交；（2）点击诊断按钮收缩 368px 时 `nativeStageDrawHook` 在 `rt.paint()` 中早于 `MyGoSurface` 绘制抽屉就同步缩小 `childHWND`，叠加 `SetPos` 早于 `ResizeBuffers`/`Present` 造成拉伸/清零闪烁；（3）DRR 60Hz 下 `20ms` `minWait` 在第 1 轮 `drain` 后即提前跳出，早于 `MyGo` `r.presentLater` 上屏；（4）关闭弹窗/端口转发时 `ApplyPopoverTransition`（110ms）/ `ApplyModalTransition`（120ms）退出动效尚未结束就被直显在第 0 帧硬切覆盖，且跨越顶栏按钮间隙触发 `Hide → Show → Hide` 抖动；（5）`sharpVideoShader` 在首次回退点击时同步触发 Windows `D3DCompile`，`syncPresentedSurfaceToBitmap` 失败时仍盲目锁存 `bitmapSynced = true`，以及回退黑边 `#141117` 与直显 `#000000` 跳色。
- **证据**：2026-12-25 用户 `v0.1.55` 反馈及顶栏 6 按钮截图（`media_1798176217024_91729599.png`）与 MyGo `v0.10.0` `ui/shader/code_windows.go`、`internal/gpu/d3d11/{d3d11,effectcache}.go` 核验；新增可证伪回归测试 `TestWindowsDirectCompositionAtomicVisualToggleAndDeferredSetPos`、`TestDCompChildSurfaceSetContentVisibleAtomicToggle`、`TestWindowsPresenterDCompVisibilityTogglesVisualWithoutHideWindowAndDefersResizeSetPos`、`TestAwaitPresenterHideComposition60HzRunsTwoDrainFlushRounds`、`TestDeferredViewportShrinkWaitsForCompositionBeforeShrinkingNativePresenter`、`TestChromeOverlayExitAndTooltipGapHoldOnLiveWindow` 与 `TestSyncPresentedSurfaceToBitmapDoesNotLatchOnFailedReadback`。
- **Seen**：2×（2026-12-24、2026-12-25；延续 `L-215`、`L-216`、`L-218`、`L-223`）
- **正确做法**：Windows DComp 直显层坚持「子 HWND 仅首显一次、显隐纯走 `IDCompositionVisual::SetContent + Commit`、缩窗走后置 `SetPos` + 合成栅栏、浮层退出由 `c.After` 护航、GPU 着色器启动即预编译」，彻底消除顶栏按钮交互全周期闪烁。

### L-226 macOS `CAMetalLayer` 直出层同样必须启用主队列排空 + VSync 合成栅栏，并在恢复显帧与可见态 `SetViewport` 缩放时走单事务 `CATransaction + presentsWithTransaction` 原子提交与失败回滚

- **规则**：
  1. `cmd/deskpeer/video_presenter_compose_darwin.go`（`//go:build darwin`）必须设置 `presenterHideNeedsCompositionBarrier = true`，并在 `awaitPresenterHideComposition` 中执行至少 2 轮（`24–120ms`、`18ms` 步长覆盖 60Hz/120Hz）`darwinVSyncWaitOnce + drainMyGoMainOnce`；以此同时覆盖 MyGo macOS `metal.Renderer`（`internal/gpu/metal/{metal,present}.go`）在悬停/按压动效期间因后台预取线程 `!r.pre.ready()` 暂存的 `r.pending`（`finishPending`）排空、WindowServer 回退层扫描输出，以及点击诊断抽屉时 `nativeStageDrawHook` 的 `dispatchDeferredViewportShrink` 视口收缩延后提交。
  2. `internal/display/presenter.go`、`presenter_darwin.go`、`presenter_darwin_cgo.m` 与 `cmd/deskpeer/video_presenter_bridge.go` 在可见态 `SetViewport` 发生尺寸变化（或仍有 `pendingGeom` 未提交）时必须延迟更新 `CAMetalLayer` 的 `frame` / `drawableSize` 至紧随其后的 `PresentSurface`；恢复显示优先走 `display.PrimeAndShowPresenter`（`PrimeAndShowSurface`），在主线程同一个 `[CATransaction begin] ... [CATransaction commit]` 内原子完成几何应用、`layer.presentsWithTransaction = YES`、`[cmdBuf commit]` + `[cmdBuf waitUntilScheduled]` + `[drawable present]` 与 `layer.hidden = NO`，提交后立即在独立显式 `CATransaction` 内复位 `presentsWithTransaction = NO`（非主线程严禁改写 `CALayer` 属性）；若 `drawableSize` / `nextDrawable` / `commandBuffer` 失败，必须在同一事务内回滚几何且不改写 `p.vp*`；同时隐藏态 `SetVisible(false)` 与隐藏态同坐标 `SetViewport` 必须立即冲刷残留 `pendingGeom`。
- **原因**：`v0.1.56` 上线后用户在 Mac 远控 Windows 实测反馈「点击顶部显示那一排按钮还是偶发闪烁一下，不是每次都闪」。对照 MyGo `v0.10.0` `internal/gpu/metal/{metal,present}.go` 核验确认：MyGo macOS Metal 渲染器同样存在后台 `nextDrawable` 预取线程（`r.pre`）；当悬停/按压动效令 `!r.pre.ready()` 时，`Render()` 会走 `r.stash` 延后至主队列 `finishPending` 再异步 `[cb presentDrawable:drawable]`。而此前 `video_presenter_compose_other.go` 将 `!windows` 统一设为 `presenterHideNeedsCompositionBarrier = false`，导致 macOS 上 Stage 1 在 `0ms` 即隐藏 DeskPeer `CAMetalLayer`（早于 MyGo 回退画面上屏），且诊断抽屉收缩与恢复显帧均未与 `CATransaction` 同步，故只要点击撞上 `!r.pre.ready()` 或 GPU 跨越 VSync 边界即偶发闪出 1 帧空舞台底色或旧帧。
- **证据**：2026-12-25 用户 Mac 远控 Windows `v0.1.56` 实测反馈与 MyGo `internal/gpu/metal/{metal,present}.go` 源码核验；新增本机 Apple Silicon 真实 Metal 回归 `TestDarwinPresenterAtomicPrimeAndResizeTransaction`、`TestDarwinPresenterPrimeAndShowAndHiddenPendingGeomFlush`、`TestDarwinPresenterSetViewportDefersResizeWhileVisible`、`TestNativeStageDrawHookPrefersAtomicPrimeAndShowPresenter` 与 `TestPlatformCompositionBarrierEnabledOnDarwinAndWindows`（旧代码 `presenterHideNeedsCompositionBarrier == false` 且无 `pendingGeom`/`PrimeAndShowSurface` 单事务原子提交与失败回滚，修复后全量通过）。
- **Seen**：1×（2026-12-25；延续 `L-223`、`L-225`）
- **正确做法**：凡宿主 UI 渲染器存在异步帧提交队列（Windows D3D11 `presentLater`、macOS Metal `r.pre`/`finishPending`），覆盖其上的原生直出层（DComp / `CAMetalLayer`）在隐藏、视口收缩、恢复显帧与缩放重绘四个切口上必须跨平台对称施加合成栅栏、单事务原子提交与失败回滚。

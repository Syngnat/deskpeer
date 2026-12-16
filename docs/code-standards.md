# DeskPeer 变更验收标准

这份文件是“什么算完成”的硬标准，和 `AGENTS.md`（工作守则）分工不同：`AGENTS.md` 说明工作守则与约束，这里规定**什么时候可以合并/发布**。

## 1. 一个变更只做一个目标

- 一个 PR 只解决一个问题；顺手发现的 bug 单独开 issue/PR。
- 不混入无关重构、格式化、依赖升级或 UI 改版。
- 超大核心文件（`cmd/deskpeer/session_controller.go`、`cmd/deskpeer-agent/main.go`、`SessionEngine.kt`、`SessionView.swift`、`WebRTCSessionEngine.swift`、`SessionScreen.kt`、`devices_view.go`）不继续膨胀；新逻辑优先拆到独立文件（一般生产源文件推荐 ≤ 400 行、上限 800 行；新版 N4 手写 UI 源文件硬上限 `≤ 400` 行且单函数 `≤ 150` 行，旧桌面 UI 5 个文件受 `TestLegacyUIFilesDoNotBloat` 封顶保护），旧文件只保留接线。

## 2. Bug 修复必须能证伪

每个 bug 修复至少要有：

1. **复现**：用报告者的系统、客户端（Desktop / Agent / Server / Android / iOS）、编解码与网络环境复现；
2. **旧代码失败**：把新测试放到 base commit 上，必须出现真实 `FAIL`（不是编译错、不是 skip）；
3. **新代码通过**：回到 head，同一测试通过；
4. **同类兄弟端/兄弟平台**：grep Windows / macOS / Linux 及 Go / Android / iOS 同类实现，确认没有只修单一端。

提交/PR 必须贴出：失败命令与关键输出、通过命令与关键输出。

## 3. 测试分层，不要求每步在本地跑齐全部真机

- **PR 快检**：受影响 Go 包单测、`go vet ./...`、`go test ./internal/repoguard`；涉及桌面 UI / Android / iOS 时分别跑 `go test ./cmd/deskpeer`、`./gradlew testDebugUnitTest lintDebug`、`swift test`。
- **合并门禁**：`CI Gate` 汇总的 `test`（Ubuntu / Windows / macOS）、`cross-build`、`android`（含 `lintDebug` 与 `assembleDebugAndroidTest`）、`ios`（`DeskPeerCore` `swift test` + 无签名 IPA 构建）。
- **发版门禁**：`Verify CI Gate` + 五处版本同步 + `Syngnat/deskpeer` 与 `Syngnat/deskpeer-updates` 全量资产与 `SHA256SUMS` 校验。
- **时间断言与 CI 预算**：断言时间窗/节拍的单元测试必须注入虚拟时钟并显式推进时间，禁止用 `time.Sleep` + 紧阈值制造窗口（见 `LESSONS.md` L-108）；仅跨进程、网络或真实采集集成测试允许真实等待，并必须留出数量级余量、采用宽松帧数下限或显式超时预算，避免慢 CI runner 的调度抖动造成假失败。
- 涉及并发、锁、WebSocket 推送、NAT 打洞、取消或媒体轨切换：受影响 Go 包至少跑 `go test -race`。

## 4. 平台、端与媒体链路不能互相替代

- Windows（DXGI/WGC、Windows Service、安装器）、macOS（ScreenCaptureKit、TCC 权限、DMG 签名）、Linux（X11/Wayland/Portal）互不替代。
- Android Compose Lint / 真机编解码与 iOS `DeskPeerCore` / Xcode 构建互不替代。
- 真实 STUN/TURN 穿透、硬件采集、黑屏隐私幕布不能只靠 mock 宣称“真机已验证”；无法真机验证时，PR 必须明确写“未运行/未验证”，不能写“已修复”。

## 5. 协议、UI 架构门禁与多语言

- 修改 `internal/protocol/` 或 wire payload 时，必须同步检查并测试 Go、Android（`ProtocolModels.kt`）、iOS（`ProtocolModels.swift`），确保兼容 Go `omitempty` 缺省字段。
- 桌面端 UI 变更必须先读 [`LESSONS.md`](../LESSONS.md) 中全部 UI 条目（`L-027` / `L-028` / `L-029` 及后续新增）并适配到 MyGo 原生控件（禁止引入 WebView），并在最终答复中附带 `### UI Lessons` 披露所依据的条目。
- **跨端 UI 规范真源与生成防漂移**（见 [`ui-spec/README.md`](../ui-spec/README.md)、[`ui-spec/motion/README.md`](../ui-spec/motion/README.md) 与 [`docs/plans/2026-12-03-ui-standards-and-refactor.md`](./plans/2026-12-03-ui-standards-and-refactor.md)）：
  - 跨端视觉与动效令牌唯一真源为 `ui-spec/styles/n4-tokens.json` 与 `ui-spec/motion/motion-tokens.json`，**禁止手改** `*_gen.go`、`*Gen.kt`、`*Gen.swift`；改动后必须运行 `go run ./tools/gen-ui-spec`（含移动端时加 `-target all`）并通过 `go run ./tools/gen-ui-spec -check`；
  - 新旧前端并存可切：旧前端（桌面 `12t` / `classic`、移动端 `legacy`）保留兜底，新版 UI 严格放入独立目录（桌面 `cmd/deskpeer/ui_n4/`、Android `ui/n4/`、iOS `UI/N4/`），且与旧版共享唯一业务与媒体内核（桌面端通过 `cmd/deskpeer/uibridge` 暴露只读状态快照与回调，严禁复制业务或媒体逻辑）。
- **自动化 UI 架构门禁**（[`internal/repoguard/ui_architecture_test.go`](../internal/repoguard/ui_architecture_test.go)，随 `go test -count=1 ./internal/repoguard`、`tools/verify-local.sh` 与 `CI Gate` 强制执行）：
  - `TestUISpecGeneratedFilesInSync`：校验 `ui-spec/` JSON 与已生成令牌文件字节级同步；
  - `TestDesktopUIArchitectureRules`：`internal/ui/desktop/...` 严禁依赖业务包；`internal/ui/desktop/styles` 外禁止裸写 `ui.Hex` / `RGB` / `RGBA` / `Oklch`；`internal/ui/desktop/icons` 外禁止裸写 `ui.MustParseSVG` / `ParseSVG`；`cmd/deskpeer/ui_n4/...` 页面禁止直接调用 `.Shadow` / `.InsetShadow` / `.LinearGradient` / `.BorderLinearGradient` / `.Animate` / `.AnimateTo` / `.Spring` 且禁止跨 feature 子包互引；手写 UI 文件 `≤ 400` 行、单函数 `≤ 150` 行；
  - `TestLegacyUIFilesDoNotBloat`：锁死 `session_controller.go`、`devices_view.go`、`components.go`、`quick_connect_view.go`、`home_view.go` 五个旧桌面 UI 文件行数上限；
  - `TestMobileN4DirectoriesCleanWhenPresent`：校验 Android `ui/n4` 与 iOS `UI/N4` 手写文件 `≤ 400` 行且 `styles` 目录外无硬编码十六进制色值。
- **UI 渲染性能与无障碍红线**：远控高频指标（FPS / RTT / 丢帧）仅叶子节点局部刷新且不得覆盖持久化文件传输卡片（守卫 `L-010`）；无数据变化的心跳不触发列表重排或打断动画；主窗口不可见或隐藏至托盘时暂停纯视觉轮询；动效统一接入 `ReduceMotion` 降级契约。
- 用户可见文案同步更新桌面端 `cmd/deskpeer/i18n.go` 与 Android `values/strings.xml`、`values-zh/strings.xml`（及对应多语言资源）；iOS N4 文案走 `L10n.t/f` 并同步 `ios/DeskPeerApp/Resources/en.lproj/Localizable.strings`（见 `LESSONS.md` L-048，由 `internal/repoguard/mobile_i18n_test.go` 守卫）。

## 6. 安全、隐私与 Cloudflare 红线

- 不把私钥、密码、TURN secret、Cloudflare API Token、Android keystore、macOS P12、本地 SQLite 数据库提交进代码、测试、日志、PR 或 issue。
- Cloudflare `turn`、`stun` 记录必须保持 DNS-only（灰云），绝不开橙云代理；`signal` 仅在服务端启用 `DESKPEER_TRUST_CF_PROXY=1` 后允许接入橙云/Cloudflare for SaaS 优选；操作 Cloudflare 优先走 `cf` CLI。
- 不得绕过设备授权/同意流程（`internal/consent`）、安全签名（`internal/securemsg`）、隐私黑屏（`internal/privacycurtain`）和更新签名校验。

## 7. 提交与 PR 记录

- commit 格式：`emoji type(scope): 中文描述`（如 `🐛 fix(ios,input): ...`、`🔧 chore(ci): ...`）。
- commit body 写清：根因、用户可见变化、验证命令、未运行项；不把验证结果只留在聊天里。
- PR 使用 [`.github/pull_request_template.md`](../.github/pull_request_template.md)；没有“旧代码失败/新代码通过”证据的 PR 不进入 review。
- 维护者直接指示发起的 PR 默认创建为 **非草稿（Ready）** 并立即开启 GitHub 自动合并（`gh pr merge --auto --merge`），待 `CI Gate` 全绿后由 GitHub 自动合并入 `main`；无人值守/定时后台巡检（`docs/agents/loops.md`）生成的 PR 仍保持 Draft 且禁止自动合并，正式发版仍需等 `main` 的 `CI Gate` 绿灯。

## 8. 发布契约

- 正式发布统一由 `.github/workflows/release.yml` 从 `main` 触发。
- `mygo.json`、`android/app/build.gradle.kts`（`versionName` 与递增的 `versionCode`）、`internal/server/server.go`（`const Version`）、`ios/project.yml`（`MARKETING_VERSION` 与 `CURRENT_PROJECT_VERSION`）和 `CHANGELOG.md`（`## <version>`）五处必须同提交一致。
- **用户可读更新日志契约**（由 `internal/repoguard/changelog_contract_test.go` 自动化守卫，自 `0.0.66` 起生效）：
  - `CHANGELOG.md` 每个版本的 `### 中文` 与 `### English` 会直接展示在桌面端（12T + N4）、Android 与 iOS 客户端的软件更新弹窗中，面向**普通终端用户**而非开发者；
  - 必须使用平实简明的用户语言描述“新增了什么功能、优化了什么体验、修复了什么问题”，每条建议 1 句话（不超过 120 字 / 220 字符），推荐以 `新增：` / `优化：` / `修复：` / `安全：`（英文 `New:` / `Improved:` / `Fixed:` / `Security:`）或简短 `**标题**：说明` 开头；
  - **严禁**在 `### 中文` / `### English` 正文中堆砌开发实现细节、反引号代码符号（`` `...` ``）、源码/文件路径（如 `*.go`、`*.kt`、`*.swift`、`internal/...`）、系统 API 常量（如 `WS_DISABLED`、`ERROR_BUSY`、`AF_PACKET`）或缩进嵌套的多行技术子项；
  - 如需在 GitHub Release 保留工程实现或底层排查细节，须单独放在 `#### 技术细节` / `#### Technical Details` 小节中（或直接留在 PR 描述、commit body 与 `LESSONS.md`），客户端默认折叠/隐藏该小节，绝不污染用户更新摘要。
- `release.yml` 的 `Verify CI Gate` 未通过时不得创建 tag 或发布资产；历史提交重跑必须由维护者显式传入 `allow_missing_ci: true`。
- 不在本地单独执行 `android-release` / `ios-release` 替代统一发布，也不修改 `Syngnat/deskpeer` 与 `Syngnat/deskpeer-updates` 的统一 `v<version>` 标签契约。

## 9. 规则晋升

- 同一类问题在 [`LESSONS.md`](../LESSONS.md) 中出现 **3 个不同日期**，移入本文件。
- 能自动检测的规则，必须同时落成 `internal/repoguard/` guard test 或 CI 检查；只写文字不算完成。
- 规则或门禁改名/移动时，搜索 `.github/`、`tools/`、`internal/repoguard/`、`AGENTS.md`、`CLAUDE.md` 的全部引用。

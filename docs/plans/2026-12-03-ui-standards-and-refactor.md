# DeskPeer UI 层整理规范与 N4 新旧双前端可切换实施方案

- **更新日期**：2026-12-03（基于 `v0.0.45` 代码基线与 `deskpeer.pen` 全端定稿画板）
- **适用范围**：覆盖电脑端（Go + MyGo 原生控件）、Android（Kotlin + Jetpack Compose）与 iOS（Swift + SwiftUI + Metal）三端 UI 层结构重整、公共样式/动效抽离与性能优化。
- **设计依据**：根目录 `deskpeer.pen` 两大定稿分区（N4 单色柔光陶瓷新拟态 + 145° 重点灰金属倒角 + V3 银杏叶矢量标）：
  - **电脑端设计区（`D01`–`D11`）**：统一 3-Tab 顶栏（已登录：`我的设备 | 远控码 | 系统设置`；未登录：`登录账号 | 远控码 | 系统设置`），`我的设备` 页内同源切换 `D01` 五卡点击弹簧居中转盘与 `D02` 双栏主从列表检视。
  - **手机端设计区（`M01`–`M06`）**：借鉴成熟远控产品的极简移动端布局——竖屏常驻底部 3-Tab（`设备 | 远控连接 | 我的`）+ 主机微缩预览大卡片，横屏零顶栏遮挡全屏舞台 + 桌面级虚拟鼠标箭头 + 右下可拖拽三键滚轮拖拽锁面板 + 右侧吸边双层悬浮球 + 右侧实时硬解诊断抽屉。
- **工程参考与约束**：吸收本机 `Jolu` 项目的令牌自动生成、唯一资产入口、叶子级局部重绘与后台暂停轮询经验；严格遵守 [`AGENTS.md`](../../AGENTS.md)、[`docs/code-standards.md`](../code-standards.md) 与 [`LESSONS.md`](../../LESSONS.md)（L-005 超大文件拆分、L-010 持久反馈独立卡片、禁止引入 WebView）。

---

## 1. 核心架构原则：四层物理隔离与新旧前端并存可切

1. **老前端原样保留、新前端独立建目录、顶层按预设一键整套切换**
   - 依托现有的账号同步 `ThemePreset` 机制（`cmd/deskpeer/theme_presets.go`），保留现有 `12t` 与 `classic` 界面代码原封不动作为稳定兜底分支。
   - 新增 `PresetIDN4 = "n4"`，新版界面全部放入独立目录（电脑端 `cmd/deskpeer/ui_n4/`、Android `ui/n4/`、iOS `UI/N4/`）。顶层窗口入口仅按当前预设分发渲染分支，杜绝过渡期“半新半旧缝合怪”，随时可秒切对比或安全回退。
2. **只分离 UI 皮肤目录，绝不复制业务与媒体内核**
   - WebRTC 连接、信令同步、Agent 托管、文件分片收发及底层视频纹理画布（MyGo 帧画布 / Android `TextureViewRenderer` / iOS `MetalVideoView`）在每端只保留**唯一一份公共内核**。
   - 内核向上暴露只读状态快照（`State`）与操作回调（`Actions`），新旧两套前端共享同一数据源。
3. **跨端公共规范真源 + 各端独立原生样式/动效公共包**
   - 顶层 `ui-spec/` 集中存放平台无关的整体样式 JSON（`styles/n4-tokens.json`）与分级动效 JSON（`motion/motion-tokens.json`，拆分为 `shared` 通用、`desktop` 电脑专属、`mobile` 手机专属），由 `tools/gen-ui-spec` 一键生成三端类型安全常量并支持 `-check` 防漂移。
   - 电脑端、Android、iOS 各自拥有物理隔离的 `styles/`（材质与图标）、`motion/`（本端公共动画函数/修饰符：谁需要谁取）与 `kit/`（零业务基础组件），电脑转盘与手机吸边球互不耦合。
4. **渲染与交互性能铁律（吸收 Jolu 调优实录）**
   - **高频指标叶子订阅**：远控期间每秒跳动的 FPS / RTT / 丢帧统计仅局部刷新 HUD 小字与诊断抽屉数值，绝不整树重建工具栏或覆盖文件传输卡片（守卫 L-010）。
   - **心跳与数据变更分离**：信令保活心跳未改变设备在线或属性时，不触发列表重排或打断 `D01` 转盘弹簧动画。
   - **不可见即停轮询**：主窗口隐藏至托盘或抽屉收起时，暂停纯 UI 装饰轮询与动画计时器，降低后台唤醒。

---

## 2. 全景目录蓝图

```text
deskpeer/
├── ui-spec/                            # 顶层跨端公共标准与令牌真源（零平台业务代码）
│   ├── styles/n4-tokens.json           # N4 浅/深/高对比度色阶、145° 表面与重点灰倒角渐变、阴影、几何、银杏叶路径
│   └── motion/
│       ├── motion-tokens.json          # shared（通用）/ desktop（五卡转盘·浮窗）/ mobile（极简吸边球·波纹·侧抽屉）
│       └── README.md                   # 动效调用规范与 ReduceMotion 降级契约
├── internal/uispec/                    # 严格 JSON Schema 校验器与 Go / Kotlin / Swift 代码发射器
├── tools/gen-ui-spec/main.go           # 代码生成与 -check 一致性检查 CLI
│
├── internal/ui/desktop/                # 【电脑端公共前端底座】（Go 编译器强隔离，零业务依赖）
│   ├── styles/                         # tokens_gen.go + palette.go（N4 瓷雾表面/倒角/阴影一键挂载 + WCAG 对比度单测）
│   ├── icons/                          # 电脑端唯一 SVG 注册表（固定 12/14/16/20 四档尺寸 + V3 双色银杏标）
│   ├── motion/                         # tokens_gen.go + helpers.go（通用微交互 + D01 五卡转盘点击弹簧居中槽位解算器）
│   └── kit/                            # 零业务基础组件库（shell / surface / actions / inputs / data / feedback）
│
├── cmd/deskpeer/
│   ├── (既有业务与会话控制文件)         # 公共业务内核 + UI Bridge（只读 State 快照 + Actions 回调）
│   ├── (既有 *_view.go / chrome.go)    # 【旧版电脑前端】原样保留（选 12t / classic 时走此分支）
│   └── ui_n4/                          # 【新版电脑前端专用目录】（选 n4 时走此分支，对齐 D01–D11）
│       ├── router.go                   # N4 主窗口与会话窗口总入口
│       ├── devices/                    # D01 五卡转盘 + D02 双栏列表同源切换 + D11 空态/更多菜单/移除确认
│       ├── remotecode/                 # D03 左翼本机双码共享 + 右翼人工确认/无人值守双模连接
│       ├── auth/                       # D06 未登录 3-Tab 下的密码登录 / 注册校验 / 手机扫码登录
│       ├── settings/                   # D04–D05 左侧 5 分类侧栏 + 外观/视频/网络托盘/快捷键/服务托管/macOS 权限
│       ├── host/                       # D09 被控授权审批弹窗 / 主窗口横幅 / 660×82 独立悬浮条 / 隐私黑屏态
│       ├── updater/                    # D10 软件更新 4 态抽屉 / 托盘菜单 / macOS 移入 Applications 弹窗
│       ├── session/                    # D07–D08 远控会话分层工具栏 / 368px 诊断抽屉 / 独立持久化文件传输三态卡
│       └── gallery/                    # DESKPEER_UI_GALLERY=1 组件与转盘动效独立预览窗
│
├── android/.../deskpeer/ui/
│   ├── AppRoot.kt                      # 按预设路由至 legacy 或 n4
│   ├── legacy/                         # 原有 Android 界面保留兜底
│   └── n4/{styles,motion,kit,screens}/ # 对齐 M01–M06（极简底部 3-Tab、主机大卡片、吸边球、虚拟鼠标板、APK 更新）
│
└── ios/DeskPeerApp/UI/
    ├── Legacy/                         # 原有 iOS 界面保留兜底
    └── N4/{Styles,Motion,Kit,Screens}/ # 对齐 M01–M06（Metal 舞台、VideoToolbox 诊断抽屉、IPA 系统分享侧载弹窗）
```

---

## 3. 自动化架构门禁（`internal/repoguard/ui_architecture_test.go`）

通过 Go 标准库 `go/parser` + `go/ast` 随 `go test ./...` 与 `CI Gate` 自动强制执行：

1. **`TestUISpecGeneratedFilesInSync`**：校验 `ui-spec/` JSON 与磁盘生成的 `tokens_gen.go`（及后续生成的移动端 `N4*Gen.*`）字节级同步。
2. **`TestDesktopUIArchitectureRules`**：
   - `internal/ui/desktop/...` 严禁依赖任何业务包（`internal/client`、`internal/protocol`、`internal/session`、`cmd/...` 等）；
   - `ui.Hex` / `ui.RGB` / `ui.RGBA` / `ui.Oklch` 仅允许出现在 `internal/ui/desktop/styles`；
   - `ui.MustParseSVG` / `ui.ParseSVG` 仅允许出现在 `internal/ui/desktop/icons`；
   - `cmd/deskpeer/ui_n4/...` 页面禁止直接写 `.Shadow(`、`.InsetShadow(`、`.LinearGradient(`、`.BorderLinearGradient(`、`.Animate(`、`.AnimateTo(`、`.Spring(`，禁止跨 feature 子包互引；
   - 新建手写 UI 源文件严格 `≤ 400` 行，单函数 `≤ 150` 行。
3. **`TestLegacyUIFilesDoNotBloat`**：锁死 `session_controller.go`、`devices_view.go`、`components.go`、`quick_connect_view.go`、`home_view.go` 行数上限，防止旧文件继续膨胀。
4. **`TestMobileN4DirectoriesCleanWhenPresent`**：移动端 `ui/n4` 与 `UI/N4` 目录落位后自动扫描，拦截 `styles` 包之外的任何硬编码十六进制色值与超 400 行文件。

---

## 4. 五步执行计划与当前进度

- [x] **第 1 步：搭建顶层 `ui-spec/` 公共真源、三端代码生成器、电脑端样式/图标/动效公共包与 `repoguard` 门禁**
  - 已完成 `ui-spec/styles/n4-tokens.json`、`ui-spec/motion/motion-tokens.json`、`internal/uispec`、`tools/gen-ui-spec`、`internal/ui/desktop/{styles,icons,motion}`（含 WCAG 对比度测试与 `D01` 五卡转盘槽位解算器）及 `internal/repoguard/ui_architecture_test.go`。
- [x] **第 2 步：打通电脑端 `PresetIDN4` 新旧前端切换开关与只读状态桥接层（1 PR）**
  - 已在 `cmd/deskpeer/theme_presets.go` 与 `internal/server/handlers.go` 注册 `PresetIDN4 = "n4"`（并兼容未升级旧服务端回退），新增纯值桥接包 `cmd/deskpeer/uibridge`、`cmd/deskpeer/ui_bridge.go` 与 `cmd/deskpeer/ui_n4/router.go`，补齐托盘隐藏期间 `isUIVisible()` UI 轮询节流与双向秒切无头 UI 回归测试。
- [x] **第 3 步：构建电脑端零业务基础组件库 `internal/ui/desktop/kit` 与 `DESKPEER_UI_GALLERY=1` 预览窗（1–2 PR）**
  - 已完成 `shell / surface / actions / inputs / data / feedback` 六分区零业务 N4 柔光陶瓷基础组件库、`D01` 五卡点击弹簧居中转盘容器及 `DESKPEER_UI_GALLERY=1` 独立预览窗，并通过无头交互与浅/深色渲染单测。
- [x] **第 4 步：在 `cmd/deskpeer/ui_n4/` 模块化装齐电脑端 `D01`–`D11`（按模块分独立小 PR）**
  - 已按模块落地 `devices`（`D01` 五卡转盘 + `D02` 双栏主从列表 + `D11` 空态/移除二次确认）、`remotecode`（`D03` 双翼本机双码与双模拨号）、`auth`（`D06` 密码/注册/手机扫码）、`settings`（`D04`–`D05` 五分类侧栏全功能）、`host`（`D09` 授权审批弹窗/横幅/独立置顶悬浮条）、`updater`（`D10` 四态更新抽屉与 macOS 移入引导）与 `session`（`D07`–`D08` 远控会话工具栏/三浮窗/368px 实时诊断抽屉/独立持久化文件传输卡），全部通过离屏真机渲染自检与 AST 架构门禁。
- [ ] **第 5 步：同步落地 Android `ui/n4/` 与 iOS `UI/N4/`（`M01`–`M06` 极简风格移动端，4 个独立小 PR）**
  - 运行 `go run ./tools/gen-ui-spec -target all` 生成双端样式与移动端专属动效令牌；原界面归入 `legacy` 保底；在 `n4` 目录实现底部 3-Tab 主机大卡片、双模拨号、APK/IPA 更新弹窗、零顶栏横屏虚拟鼠标与吸边双层悬浮球、右侧多屏/硬解诊断抽屉及竖屏单手拇指触控舱。

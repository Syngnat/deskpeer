# 双向 TCP 端口转发（Port Forwarding）

## 职责与边界

- **负责**：
  - 在控制端与被控端之间通过端到端加密的 WebRTC `port-forward` DataChannel 建立双向 TCP 端口映射：
    - **正向转发（Forward，本地监听 → 远端目标）**：控制端本地监听 TCP 端口，将流量通过加密隧道转发至远端主机可达的 `127.0.0.1` 或远端局域网服务（如 MySQL、SSH、NAS、内网 Web UI）。
    - **反向映射（Reverse，远端监听 → 本地目标）**：远端主机监听 TCP 端口，将流量反向转发至控制端本地服务（如本地开发服务器、调试 Webhook）。
  - **参考 UU 远程的透明隧道复用与无缝交接**：同一台被控端存在已授权的活跃远程桌面会话时直接复用该 WebRTC 连接上的 `port-forward` 通道（零额外建连开销）；无桌面会话或桌面会话关闭但仍有启用规则时，自动建立/无缝切换至轻量无头 `session_kind="port_forward"` 独立隧道（零视频/音频/键鼠采集）。
  - **两层规则与继承模型（全局模板 + 单设备覆写/专属规则）**：
    - **全局层（设置 → 端口转发）**：集中管理本机被控权限开关（允许本机端口转发 / 仅限 `127.0.0.1`）、全部设备活跃隧道总览（占用端口、连接数、实时流量、管理/断开/全部断开）以及可复用的全局映射规则模板（`global_rules`）；修改全局模板实时同步到所有继承中的已连接隧道。
    - **单设备层（工作台一键「端口转发」按钮 / 会话工具栏）**：每台设备在工作台底部操作栏（12T 与设备详情并列）、卡片操作栏（N4 全景/列表、Minimal 一级按钮）及远程会话工具栏均提供一键直达入口（运行中显示活跃规则计数）；默认继承全局规则（`inherit_global=true`，可独立关闭），可在不修改全局模板的前提下对单条继承规则进行本机启停或端口/地址覆写（`global_overrides`，支持一键恢复全局默认），同时可额外补充仅属于当前设备的专属规则；并自动检测同设备与跨设备活跃本地端口冲突。
- **不负责**：
  - 不处理 UDP 转发、SOCKS5 代理、HTTP 隧道或三层 VPN/TUN 组网。
  - 独立 `port_forward` 会话绝不启用屏幕采集、音视频流、键鼠注入、剪贴板、文件传输、远程 Shell、Agent CLI、隐私黑屏或锁屏自动解锁。
  - Android / iOS 端当前仅同步 Wire 协议字段与权限模型，暂未提供移动端端口转发 UI 或本地监听运行时。

## 真源

- **多路复用与二进制帧协议**：`internal/portforward/wire.go`、`internal/portforward/mux.go`、`internal/portforward/mux_rules.go`
  - 10 字节固定帧头（`WireVersion=1`、`FrameControl`/`FrameData`/`FrameWindow`/`FrameEOF`/`FrameReset`），单帧载荷上限 `MaxDataPayload=32 KiB`（远低于 SCTP 64 KiB 安全上限），每流初始流控窗口 `512 KiB`、`64 KiB` 窗口增量回补，通道背压水位 `1 MiB`。
- **宿主机安全策略与防重绑定校验**：`internal/portforward/policy.go`（`HostPolicy`、`ResolveAndValidateDialTarget`、`ValidateReverseBind`、`HostListenerAllowed`）、`internal/hostsession/policy.go`（`PortForwardEnabled` 默认开启、`PortForwardLoopbackOnly` 默认关闭，落盘 `host-policy.json`）、`internal/agentapp/host_policy_watch.go`（500ms 监听策略变化并调用 `Mux.ApplyHostPolicy`）。
- **控制端规则存储**：`internal/portforward/store.go`（`DefaultStorePath`，支持 `DESKPEER_PORT_FORWARDS_PATH` 覆盖，v2 向后兼容格式 `rules` + `global_rules` + `device_configs`，原子 `0600` 写入 `port-forwards.json`；`ResolveEffectiveRules` 合并全局继承、单设备覆写与设备专属规则）。
- **跨端 Wire 常量与权限**：
  - Go：`internal/protocol/messages.go`（`SessionKindPortForward`、`CapabilityPortForward`）、`internal/protocol/datachannel.go`（`DataChannelPortForward="port-forward"`、`ControlPortForwardMode="port_forward.mode"`）、`internal/protocol/permissions.go`（`Permissions.PortForward`、`PortForwardOnlyPermissions()`）、`internal/session/channels.go`。
  - Android：`android/app/src/main/java/top/syngnat/deskpeer/core/model/ProtocolModels.kt`。
  - iOS：`ios/DeskPeerCore/Sources/DeskPeerCore/ProtocolModels.swift`（保留 Wire 常量与 `Permissions.portForward`，不向 SwiftUI 穷举切换的 `SessionKind` 枚举追加未实现 UI 分支）。
- **被控端运行时**：`internal/agentapp/port_forward_session.go`、`internal/agentapp/host_policy_watch.go`（及 `approval.go`、`multi_session.go`、`host_session.go`）。
- **桌面控制端管理器与三套主题 UI**：
  - 状态、两层同步与拨号：`cmd/deskpeer/port_forward_manager.go`、`cmd/deskpeer/port_forward_global.go`、`cmd/deskpeer/port_forward_dial.go`、`cmd/deskpeer/session_files.go`（桌面会话 `bindPortForwardChannel`）。
  - 桥接与 UI：`cmd/deskpeer/uibridge/port_forward_state.go`、`cmd/deskpeer/ui_bridge_port_forward.go`、`cmd/deskpeer/settings_port_forward.go`、`cmd/deskpeer/ui_n4/settings/panels_port_forward*.go`、`cmd/deskpeer/ui_n4/portforward/{modal,form}.go`（N4 Ceramic，经 `ui_n4/router.go` 按 `Owner` 分别挂载于主窗口与会话窗口）、`cmd/deskpeer/port_forward_view.go`（12T / Minimal `ui.DialogBase`）、`cmd/deskpeer/session_agent_view.go` / `cmd/deskpeer/minimal_home_actions.go` / `cmd/deskpeer/ui_n4/devices/{list,carousel}.go`（工作台一级模式入口）、`cmd/deskpeer/session_toolbar.go`、`cmd/deskpeer/ui_n4/session/window.go`。

## 运行时路径

```text
桌面控制端入口（设备列表/卡片动作菜单，或远程桌面会话工具栏）
  -> app.openPortForwardModalWithOwner（主窗 owner="main" / 会话窗 owner="session:<session_id>"）
  -> portForwardManager.connectDevice
       ├─ [复用路径] findReusablePortForwardSession 命中已授权桌面会话
       │     -> attachToDesktopSession（复用既有 PeerConnection 的 port-forward DataChannel）
       │     -> 桌面会话关闭且仍有启用规则时 -> onDesktopSessionClosed 自动切到独立隧道
       └─ [独立路径] startStandaloneTunnel -> ensureSignalMux
             -> session.request(session_kind="port_forward", mode="trusted")
             -> 仅建 control + port-forward 两条 DataChannel（Ed25519 DTLS 指纹签名校验）
  -> 被控端 deskpeer-agent（internal/agentapp/port_forward_session.go）
       -> validatePortForwardSessionRequest（检查 host-policy.json + 同账号/访客审批边界）
       -> attachPortForwardChannel -> portforward.Mux(RoleHost) + sendPortForwardMode
       -> 动态同步 HostCapabilities（enabled / loopback_only / allow_reverse / allow_reverse_lan）
  -> host_policy_watch（500ms）-> refreshPortForwardPolicy
       -> Mux.ApplyHostPolicy（立即回收不再符合策略的反向监听）
       -> notifyPortForwardCapsChanged（向所有活跃 Mux 重发 Hello）
  -> TCP 双向多路复用（portforward.Mux）
       ├─ Forward: 控制端 net.Listen -> CtrlOpen -> 被控端 ResolveAndValidateDialTarget + net.Dial -> CtrlOpenAck -> 双向 Data/Window/EOF
       └─ Reverse: 控制端 CtrlReverseBind -> 被控端 ValidateReverseBind + net.Listen -> 被控端 CtrlOpen(rule_id) -> 控制端按本地 rule_id 表拨号本地目标
```

## 状态与不变量

- **权限与身份隔离**：
  - 同账号（`trusted`）设备在宿主机未关闭端口转发总开关时默认允许端口转发（含访问远端局域网目标与反向映射）；桌面端有人值守审批中，外部授权与访客设备默认 `PortForward: false`，且严禁自动放行外部/访客的 `trusted` 或 `unattended` 独立 `port_forward` 请求，必须由宿主机人工勾选/确认。
  - 已被本地记为 trusted 的外部控制器以 attended 模式请求独立 `port_forward` 时同样进入本地审批弹窗，不静默拒绝也不自动放行；外部/访客的 `trusted` 或 `unattended` 请求仍由 `acceptTrustedRequestWithPayload` 拒绝。
  - `SessionKindPortForward` 会话锁定为 `PortForwardOnlyPermissions()`；`applyHostApproval`、审批框（12T/N4）、活跃宿主横幅与悬浮条均严禁开启 `Screen` 或暴露桌面控制按钮，`toggleHostShieldExpanded` 必须为空操作。
- **反向映射目标不可被被控端篡改**：被控端发来反向 `CtrlOpen` 时，控制端只认 `rule_id` 并从自身已启用的 `reverseRules` 表查本地目标地址，完全忽略线缆上携带的 `target_host`/`target_port`。
- **防 DNS 重绑定与通配地址**：开启「仅允许转发至本机 `127.0.0.1`」时，被控端在 `ResolveAndValidateDialTarget` 中先解析域名并校验全部返回 IP 均满足 `ip.IsLoopback()`，随后直接按校验后的解析 IP 拨号，避免 TOCTOU DNS 重绑定绕过；字面量或 DNS 解析结果出现 `0.0.0.0` / `::`（含 IPv4-mapped）一律拒绝；同时禁用反向 `0.0.0.0` 局域网监听。拨号完成及反向监听建立前后均按最新策略再次校验，防止策略切换竞态。
- **先建流再发 `CtrlOpen`**：`Mux.openOutboundStream` 在发送 `CtrlOpen` 前先把流注册进 `m.streams`，确保有序 DataChannel 上紧随 `CtrlOpenAck` 到达的 server-speaks-first 欢迎报文（如 SSH/MySQL banner）被缓冲而不丢包。
- **不破坏桌面会话**：复用桌面会话时，点击“停止转发”仅关闭/解绑 `portforward.Mux`，绝不关闭底层远程桌面会话；打开端口转发模态框时通过 `a.pfUI.openAtomic` 通知 Route B 原生直显层让位遮挡，并同时门控 Win 键拦截、屏幕锁定/弹出层判定与全屏 chrome 保持逻辑。
- **宿主策略 fail-closed 与热生效**：用户在「设置 → 端口转发」切换总开关或 `127.0.0.1` 限制时，`host_policy_watch` 通过 `hostsession.LoadPolicy` 读取有效策略；读取/解码失败（文件损坏、权限异常等）时明确按「关闭总开关 + loopback-only」处理，绝不回退到默认开启。策略变化时立即调用 `Mux.ApplyHostPolicy` 关闭不再符合策略的反向监听（关闭总开关时全部关闭并阻断新流），并向所有活跃 `Mux` 重发 Hello capabilities。12T / Minimal / N4 均在跨平台的「设置 → 端口转发」页面展示这两个开关，不依赖 Windows Service 卡片。
- **并发限额与规则同步**：`Mux` 以 `ctrlSem` 限制控制消息并发 goroutine，以 `pendingIncomingOpens` 预占拨号名额并在插入前二次限额，反向监听由 `hostListenMu` 串行校验 `MaxListeners` 与同规则替换；`SyncRules` 用 `syncMu` 串行化并按请求序号丢弃过期启动，发送 `CtrlListenReq` 失败时删除 `reverseRules` 条目以允许后续重试。
- **权限撤销与恢复**：会话中途撤销 `PortForward` 时只临时关闭 `Mux`（`stopPortForward`），不清除 `pfClosed` 或 DataChannel；重新授权或新通道挂载时可在既有 `port-forward` DataChannel 上重建/重绑定 Mux。仅 session 真正关闭（`closePortForward`）才永久置 `pfClosed`；旧通道关闭不会关闭已挂载的新 Mux。
- **模态框唯一归属**：`PortForwardState.Owner` / `app.pfUI.modalOwner` 区分 `main` 与 `session:<id>`；N4 主窗仅在 `Owner=="" || Owner=="main"` 时渲染，N4 与 12T/Minimal 会话窗仅渲染所属 `session:<id>` 的模态框，会话工具栏以当前 `session:<id>` 打开；切换或关闭所属会话标签、关闭/登出时清理 owner，避免双窗口重复渲染、隐藏模态残留和设备状态串窗。
- **独立隧道清理**：独立 `port_forward` 隧道在 `port-forward` DataChannel 关闭、PeerConnection Closed/Failed、信令 inbox 关闭或用户断开时，统一取消拨号 context、关闭 Mux、注销信令 session、关闭 peer，并把隧道状态更新为 disconnected/error 后通知 UI；重复连接同一设备的同模式 connecting 隧道会被去重。

## 失败语义

- **策略禁用 / 策略读取失败 / 外部拒绝**：宿主机关闭总开关或 `host-policy.json` 读取/解码失败时，独立 `port_forward` 会话请求被 `session.reject` 拒绝；桌面会话复用通道下 `HostCapabilities.Enabled=false`，UI 顶部展示警告横幅且建流返回 `policy_denied`/`disabled`。
- **端口冲突 / 绑定失败**：保存规则时 `DetectLocalPortConflict` / `DetectRemotePortConflict` 直接阻断重复端口；运行时 OS `bind` 失败仅将该条规则标记为 `error` 并展示具体错误原因，不影响同一隧道上的其他规则。
- **网络 / ICE 失败与超时**：独立隧道 P2P 握手失败或 60 秒超时时在模态框展示失败横幅，并提供「重试」与「通过 TURN 重试」按钮（不静默自动切 TURN）。
- **取消 / 退出清理**：点击「断开隧道」或退出/登出桌面端时 `closeAllPortForwards()` 立即停止轮询协程、清除模态框 owner 并关闭全部监听 socket 与独立隧道，复用会话的桌面连接不受登出外动作误伤。

## 验证

```bash
# Go 核心引擎与并发竞态验证（Windows 需将 gcc 加入 PATH 并启用 CGO_ENABLED=1）
go test -race -count=1 ./internal/portforward ./internal/protocol ./internal/session ./internal/hostsession ./internal/consent ./internal/agentapp ./cmd/deskpeer

# 架构门禁与 UI 规范检查（含 12T / N4 / Minimal 锚点稳定性与审批隔离测试）
go test -count=1 ./internal/repoguard
go test -count=1 ./cmd/deskpeer -run "TestPortForward"

# 全量校验
go test ./... && go vet ./...
bash tools/verify-local.sh
```

## 已知边界 / 未确认

- **移动端**：Android 与 iOS 当前仅保持 Wire 协议与权限模型兼容，未实现移动端本地端口监听与端口转发 UI。
- **平台构建验证**：Windows 环境无法运行 Xcode / `swift test`；iOS `ProtocolModels.swift` 需由 macOS CI Gate 编译与单测验证。

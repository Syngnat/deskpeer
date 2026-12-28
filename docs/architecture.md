# DeskPeer 整体架构

## 1. 结论

DeskPeer 采用“控制面集中、媒体面去中心化”的架构：

- 控制面部署在腾讯云广州（`43.139.148.5`），负责账号、设备、在线状态、会话协商和 TURN 临时凭证。
- 屏幕、声音、键鼠、剪贴板和文件优先通过 WebRTC P2P 直连。
- 直连失败时才使用多个 coturn 节点转发；当前 STUN/TURN 为两个广州节点加一个 Google HK 节点，TURN 不解析媒体内容。
- Windows 桌面端使用 Go + MyGo 原生 UI，Android 控制端使用 Jetpack Compose；两端都不使用 WebView。
- Android 手机只作为控制端，通过账号设备列表或免登录远控码控制桌面 Agent。
- Windows 10 22H2 / Windows 11 是首个发布平台；Android 8.0+ 手机控制端已实现 v1；macOS 13+ 与 Ubuntu 24.04 先完成 Agent 实现和 CI 构建，真机验收后再宣布支持。

当前生产控制面位于广州，TURN/STUN 节点为 `43.139.148.5`、`129.204.155.85` 与 Google HK `35.215.173.32`。P2P 成功率仍是本项目最重要的运行指标之一。

> 当前 Windows 实现、P2P/TURN 实测证据和未完成项见 [实现状态](implementation-status.md)。本节其余部分同时描述当前实现与后续设计目标。

## 2. 目标与非目标

### 2.1 目标

- 个人或小团队自托管，默认不超过 10 个并发会话。
- 账号登录、设备列表、设备授权、一次性密码和无人值守 PIN。
- 屏幕、系统声音、麦克风、键鼠、剪贴板、文件传输、多显示器。
- 默认只使用 P2P 直连；TURN 中继必须由用户手动选择，不做自动切换。
- Windows 首版可安装、可卸载、可开机自启、可无人值守。
- 媒体端到端加密；服务端只保存账号、设备和会话元数据。
- Windows/macOS/Linux Agent 与 Windows/Android 控制端共用协议和核心接口，平台差异封装在 UI、采集、编码和输入后端。

### 2.2 非目标

- 不做商业多租户、计费、运营后台和跨组织权限。
- 不做服务端画面转码或录制；服务端不接触画面和声音内容。
- 首版不做 HDR、4K60、游戏级相对鼠标、手柄和指针锁定。
- 不做 iOS 客户端；Android v1 只做控制端，不做 Android 被控端，也不支持 Android 剪贴板、文件传输和音频。
- 不把 Cloudflare 当作 TURN 代理；Cloudflare 只做 DNS 和可选的 HTTP 入口。

## 3. 总体拓扑

```text
                         Cloudflare DNS
              signal -> Guangzhou; turn / stun -> TURN nodes
                              |
                              v
                 +----------------------------+
                 | Tencent Guangzhou 43.139.148.5 |
                 |                            |
                 |  deskpeer-server :8443     |
                 |    - REST / WebSocket      |
                 |    - SQLite                |
                 |    - 设备与会话状态         |
                 |                            |
                 |  coturn :3478 / :5349      |
                 |    - STUN                  |
                 |    - TURN UDP/TCP/TLS      |
                 +-------------+--------------+
                               |
              +----------------+----------------+
              |                                 |
     WebRTC P2P（优先）                  TURN 中继（兜底）
              |                                 |
       +------+------+                   +------+------+
       | 控制端      |                   | 被控端      |
       | MyGo UI     |<----------------->| Agent       |
       | Pion        |                   | Pion        |
       +-------------+                   +-------------+
```

控制信令走 TLS WebSocket；媒体走 WebRTC RTP/SRTP；键鼠、剪贴板和文件走 WebRTC DataChannel。TURN 只在 ICE 无法建立直连时参与。当前中继节点为广州 `43.139.148.5`、广州 `129.204.155.85` 与 Google HK `35.215.173.32`。

## 4. 组件

### 4.1 `deskpeer-server`

Go 单进程控制面，部署在腾讯云广州 `43.139.148.5`：

- `:8443/tcp` 提供 REST API 和 WebSocket。
- SQLite WAL 数据库，默认存放于 `/var/lib/deskpeer/deskpeer.db`。
- 账号密码使用 Argon2id；访问令牌使用短期 JWT，刷新令牌只存哈希。
- 支持可选自建出站 SMTP（`DESKPEER_SMTP_HOST`/`PORT`/`USERNAME`/`PASSWORD`/`FROM`，`internal/mailer`，强制 TLS 1.2+ STARTTLS/SMTPS，无外部依赖）用于邮箱 6 位验证码重置密码（防账号枚举、60 秒冷却、10 分钟有效、5 次错误锁定、HMAC-SHA256 摘要存储并在重置成功后吊销全部历史令牌），以及已登录状态下的修改密码（校验当前密码后吊销其他设备会话并为当前设备轮换新令牌）。
- 登录和注册在读取凭据前按来源 IP 限流（登录 20 次/5 分钟，注册 10 次/30 分钟）；注册时拒绝已知一次性邮箱域名；邮箱和密码长度在哈希与查询前校验；SQLite 查询全部使用参数绑定，不拼接用户输入。
- 设备使用 Ed25519 身份密钥；设备注册时绑定用户。设备记录区分 `controller` 与 `target`：控制端身份在登录后静默注册并从所有客户端设备列表隐藏；被控端 Agent 启动时自动注册 `target` 设备，UI 只显示本机 Agent 状态，不再要求手动“注册本机”。
- 生成 coturn 的短期 HMAC 凭证，不向客户端下发长期 TURN 密码。
- 可选内置零 UDP 单端口虚拟 TURN-TCP/TLS 中继（`internal/tcprelay`，支持 `deskpeer-server relay` 独立单端口模式与 `DESKPEER_TCP_RELAY_MUX=1` 单端口直连 TLS 复用 HTTPS/WebSocket/`turns://`）：通过纯内存 `VirtualRelayBus` 转发，零宿主机 UDP 端口，严格限制仅允许同总线虚拟 IP 互转（消除 SSRF/开放中继风险），并复用与 `internal/auth/turn.go` 一致的短期 HMAC-SHA1 鉴权；该能力面向无法开放 UDP 端口的受限自部署环境，正常场景仍优先使用 UDP `coturn`。
- 只保存会话开始/结束、设备、字节数等元数据，不保存画面、声音、剪贴板或文件内容。

生产配置由 systemd 管理：

- `deskpeer-server.service`
- `User=deskpeer`
- `EnvironmentFile=/etc/deskpeer/server.env`
- `StateDirectory=deskpeer`
- `NoNewPrivileges=true`
- `ProtectSystem=strict`

### 4.2 `coturn`

独立系统服务，和 sing-box 完全分离：

- STUN/TURN：`3478/udp` 和 `3478/tcp`
- TURN over TLS：`5349/tcp`
- 中继端口：`50000-60000/udp`
- 通过 `use-auth-secret` 使用 `deskpeer-server` 生成的短期凭证
- 每个节点按自身公网/内网地址配置 `external-ip=<公网 IP>/<内网 IP>`；Google HK 当前为 `35.215.173.32/10.170.0.2`
- 禁用 CLI、组播、TLS 1.0/1.1，并限制私有网段作为 peer
- 证书与 `signal.syngnat.top` 共用 Let's Encrypt SAN 证书

Google HK 节点只承载 coturn；广州控制面同时承载 `deskpeer-server`、nginx 与 coturn。各节点只需要放行 `22/8443/3478/5349` 和 TURN relay 端口。

### 4.3 桌面应用

一个安装包同时包含控制端和托管被控端：

- **控制端**：MyGo 原生窗口，登录、设备列表、会话画面、工具栏和设置。
- **托管 Agent**：随客户端安装包分发，负责采集、编码、输入注入、音频、剪贴板和文件。普通用户不需要单独安装或启动它。
- 控制端从实际解码后的会话帧生成最近画面缩略图，按账号隔离保存在本机（文件权限 `0600`），只用于设备页预览，不上传控制面；从未建立过会话的设备显示空状态。

进程模型：

- `deskpeer.exe`：MyGo UI + 托管 Agent 管理器。启动后自动拉起同目录的 `deskpeer-agent.exe`；未登录时 Agent 以匿名分享模式运行，登录后改用账号会话注册持久化 target，并以当前客户端的 PID 作为父进程看门狗。
- `deskpeer-agent.exe`：被控端运行时；可由客户端自动管理，也可在无界面/服务场景独立运行。
- `deskpeer-service.exe`（Windows，可选）：LocalSystem 服务，负责启动用户会话 Agent、UAC 安全桌面输入和受保护操作。
- macOS：`.app` + LaunchAgent；屏幕录制、辅助功能、麦克风权限由系统授权。
- Linux：桌面二进制 + systemd user unit；Wayland 使用 xdg-desktop-portal，X11 使用 XShm/XTest。

Windows 服务与用户 Agent 通过命名管道通信，不把用户令牌写入服务配置。服务只做最小权限操作，不承载 WebRTC 媒体。

### 4.4 MyGo 原生 UI

- Go 1.27.3+，MyGo 原生 `ui` 包，不使用 WebView。
- 视频通过 FFmpeg 解码为 NV12/I420，再用 `ui.Bitmap.UpdateYUV` 推给 GPU；避免 RGBA 转换和每帧新建纹理。
- 登录、设备列表、会话窗口、监控器选择、音频/剪贴板/文件面板、设置和托盘菜单全部用原生控件。
- 主窗口与会话窗口使用 `WindowOptions.StateKey` 保存位置、尺寸和最大化状态；保存坐标不在当前已连接显示器上时回退到可见区域。
- 会话窗口使用绝对鼠标坐标映射；首版不做游戏级指针锁定。
- 文件选择、目录选择、通知、托盘、全局快捷键使用 MyGo 桌面 API。

### 4.5 Android 控制端

- 工程位于 `android/`，Kotlin + Jetpack Compose，包名 `top.syngnat.deskpeer`，最低 Android 8.0（API 26）。
- 使用 `io.github.webrtc-sdk:android:150.7871.09` 接收 HEVC/AV1/H.264/VP9/VP8 RTP，默认优先使用硬件加速普及率最高的 `HEVC`（对端无 HEVC 硬编时自动回落至 AV1/H.264/VP9/VP8，不支持的编码保留固定位置置灰并提示原因，不展示冗余的“自动编码”项）。设置页提供硬件/软件两档解码方式（默认硬件解码）：硬件模式对本机具备 `MediaCodec` 硬解能力的编码优先使用硬件加速，对本机无硬解的编码自动以软件解码兜底；若设备无任何硬件解码器，硬件按钮保持置灰并说明原因。`SurfaceViewRenderer` 与解码器共用同一个 `EglBase` share group，否则硬件解码的 OES 纹理无法显示。首帧 watchdog 只认 `onFirstFrameRendered`，避免解码帧到达但 Surface 未显示时仍被误判为成功。
- REST 负责登录、令牌刷新、设备、ICE 和远控码；WebSocket 使用 `/ws` 或 `/ws/guest`，子协议 `deskpeer.v1`。
- DataChannel 与桌面对齐：`control`、`input`、`clipboard`、`files`、`audio-system`、`audio-mic`；屏幕只走 RTP。
- refresh token、控制器设备 ID 和 Ed25519/X25519 私钥使用 Android Keystore AES-GCM 加密后持久化；不保存密码。
- 输入坐标按当前远端显示器归一化为 `0..1`；直接触控和触控板两种映射都复用同一套 `internal/input.Event` JSON。
- 会话期间使用前台服务维持网络并提供通知栏断开入口；退出会话恢复系统方向和系统栏。

## 5. 连接流程

### 5.1 账号与设备注册

1. 用户可在控制端自助注册账号；管理员也可通过 `deskpeer-server admin create-user` 预建账号。
2. 用户登录控制端，获得短时 access token 和轮换 refresh token。桌面端只持久化受保护会话：Windows 使用当前用户 DPAPI 加密，macOS/Linux 使用 0600 文件；Android 使用 Android Keystore AES-GCM 加密。启动时轮换令牌并恢复会话，不保存密码。
3. 登录成功后，客户端静默注册 `controller` 身份，并使用独立的托管 Agent 身份自动注册本机 `target` 设备；Android 登录后也静默注册隐藏的 `controller`，不要求手动输入设备注册码。独立/无界面 Agent 仍可使用注册码流程。
4. 客户端把同一受保护会话交给随包分发的托管 Agent；Agent 只以当前用户的隐藏子进程运行，并定时续期会话。
5. 服务端绑定 `controller`/`target` 角色和公钥；客户端只在设备页显示本机托管 Agent 状态和可被控设备。
6. 用户退出登录或关闭客户端时，托管 Agent 立即停止；客户端异常退出时，父进程看门狗会在 5 秒内结束 Agent。

### 5.2 发起会话

1. 控制端向服务端请求连接目标设备。
2. 服务端检查账号、设备归属、并发额度和设备在线状态。
3. 同账号的已登录 `controller`/`target` 使用 `trusted` 会话由 Agent 直接接受；访客/远控码仍选择人工同意，无人值守 PIN 单独验证。桌面端（Classic 与 N4）通过本机 Agent 身份文件、公钥指纹及活体 `managed-guest-code.json` 的 `TargetID` 自动隐藏本机，同时桌面建连/远控码拨号与被控端 `deskpeer-agent`（校验同机 `identity.json` 控制器 ID，仅 `DESKPEER_ALLOW_SELF_CONTROL=1` 放行环回测试）双向拒绝本机控本机。
4. 双方通过 WebSocket 交换 WebRTC SDP 和 ICE candidate；SDP 不再等待完整 ICE gathering，候选采用 trickle 方式增量发送，早到的候选在远端描述就绪前缓存。
5. 默认只尝试 host/srflx 直连（双栈环境优先全局单播 IPv6 host/srflx 并主动穿通有状态 IPv6 SPI 防火墙，NAT 探测失效/跨区回退优先使用独立国内 STUN 节点）；TURN 不会被自动启用，仅用户显式选择后才使用短期 TURN 凭证。
6. DTLS 建立后，媒体和 DataChannel 端到端加密传输。
7. 连接建立后，被控端 Agent 把本地受控状态（仅会话 ID、控制器 ID、传输类型和时间）写入用户配置目录并定期心跳。桌面端显示常驻置顶提示条和系统通知；机主可在提示条或主窗口点击断开，命令只由本机 Agent 消费，Agent 向控制端发送 `session.end` 后关闭 PeerConnection。媒体、输入和凭据不会写入该状态文件。

### 5.3 无人值守

- 每台设备可设置独立的 6 位数字无人值守 PIN，PIN 只保存为本机 Argon2id 哈希；Unix 平台状态文件设为 0600，Windows 当前依赖用户配置目录 ACL。无人值守默认关闭，用户必须在设备上显式开启。
- 控制端用目标设备注册的 X25519 公钥加密 PIN，使用 HKDF-SHA256 派生密钥和 AES-GCM 认证加密；服务端无法解密。
- 加密封装绑定 `<session_id>:<controller_device_id>:<target_device_id>`，跨会话、跨设备重放会失败。
- `unattended.json` 支持 `allow_external` 开关（兼容旧文件默认 `true`），可在桌面端“安全与托管”或 `deskpeer-agent unattended allow-external on|off` 切换。关闭后，仅同账号设备允许使用无人值守 PIN；外部 `guest-*` 设备会被 Agent 拒绝（`External unattended access is disabled on this device.`），且不计入错误退避计数。
- Agent 先验证 `allow_external` 与 PIN，再签发 30 秒、单次使用的 offer 授权；错误 PIN、关闭状态或外部禁用均不会创建 PeerConnection。
- 两层限流防护：服务端对 `/ws/guest` 的 `unattended` 会话请求实施双窗口限流（来源 IP `10 次 / 5 分钟`、目标设备 `15 次 / 5 分钟`，超限返回 `too many unattended attempts; try again later`）；Agent 侧 `unattended.Gate` 将同账号与外部 `guest-*` 请求隔离计数，连续 5 次失败后按 `30 秒 / 2 分钟 / 10 分钟 / 30 分钟` 指数退避（成功一次即清零，重启后重置）。

### 5.4 有人值守确认与同账号直连

- 已登录且属于同一账号的 `controller`/`target` 使用 `trusted` 模式；服务端验证双方账号一致，Agent 不弹本地确认，直接按默认 attended 权限接受（麦克风仍默认关闭）。
- `trusted` 模式不接受 guest/share 设备；临时访客码与匿名分享码仍强制 `attended` 和本机确认。
- Agent 收到 `attended` 请求后不会自动接受，而是通过本机审批文件通知 DeskPeer UI；Windows 使用 MyGo 应用内模态框，不弹 Windows 原生窗口。
- 审批框展示控制方、会话、倒计时和授权范围。屏幕查看始终启用；鼠标、键盘、文本/图片剪贴板、文件剪贴板、文件传输、系统声音和麦克风由机主按会话独立勾选。
- 审批结果写入本机审批命令文件，除 `allow` / `reject` 外还携带 `permissions`。用户拒绝或 30 秒超时，Agent 发送 `session.reject`，不创建 PeerConnection。
- Agent 在 `input`、`clipboard`、`files`、`audio-system`、`audio-mic` 通道逐条校验授权，并在通道打开时再次拦截；控制端通过 `control.permissions` 得知实际授权，禁用不可用入口。旧版审批命令缺少权限字段时按全权限兼容。
- 用户同意前收到的 SDP offer 和 ICE candidate 会暂存在 Agent；同意后才创建 PeerConnection、应用 offer 并回放 candidate。
- macOS/Linux 暂无应用内授权编辑器时仍使用系统确认框并按默认授权范围处理。`DESKPEER_AUTO_APPROVE_ATTENDED=1` 只用于 headless/CI 自动化，生产设备不得设置。

### 5.5 免登录远控码与固定设备码

支持“临时访客分享”和“跨账号/免登录固定设备码 + 无人值守 PIN”两种场景：

1. **临时远控码**：目标电脑启动 DeskPeer 后，托管 Agent 即使未登录也会向服务端匿名注册一个临时 share target 并领取 9 位远控码，每 8 分钟刷新一次、有效期 10 分钟；服务端仅在内存保存带随机密钥的 HMAC-SHA256，不写入 SQLite。生成临时码时会避开已分配的永久设备码。
2. **永久固定设备码（`device_code`）**：已登录注册的 `target` 设备（非 `controller`）会在数据库分配唯一的永久 9 位数字 `device_code`（部分唯一索引 `WHERE device_code != ''`），通过 `deviceJSON` 暴露给所属账号客户端，并由托管 Agent 写入本机 `guest-code.json` 供界面展示。
3. **匿名/跨账号加入**：控制端无需退出当前账号（或无需登录）即可在快速连接界面输入 9 位远控码（以及可选 6 位无人值守 PIN）。`POST /api/v1/guest/join` 按来源 IP 限制 20 次 / 5 分钟：
   - 匹配临时远控码时返回 `allow_unattended: false`；
   - 未命中临时码但匹配在线/已注册目标的 `device_code` 时，通过 `sanitizeGuestTarget` 剥离敏感字段并保留目标 `PublicKey`，返回 `allow_unattended: true`、临时 `guest-<opaque>` 设备 ID 与 12 小时内存访客令牌。
4. **信令隔离与模式强制**：访客 WebSocket `/ws/guest` 只能路由到已配对的目标设备；匿名 target 使用 `/ws/share`。`/ws/guest` 始终拒绝 `trusted` 模式：
   - 临时远控码（`allow_unattended=false`）或未填 PIN 时强制走 `attended` 本地确认，不能绕过本机确认；
   - 仅当目标通过固定 `device_code` 加入（`allow_unattended=true`）且目标 `auth_policy != attended` 时，控制端才可通过 `/ws/guest` 发送加密 PIN 的 `unattended` 请求，由目标端 Agent 解密校验 `allow_external` 与 PIN 哈希，并跳过同账号免解锁标记（不会触发受信任自动解锁）。
5. 访客令牌默认 12 小时有效，仅保存在服务端内存；访客 ID 不写入账号设备表，也不参与账号在线状态广播。

## 6. 控制面协议

### 6.1 REST

所有接口前缀 `/api/v1`，JSON，TLS 1.2+：

- `POST /auth/login`
- `POST /auth/register/request-code`（开启注册且配置 SMTP 时，按共享 5 层发信限流向未注册非一次性邮箱发送 6 位注册验证码，60 秒冷却、10 分钟有效）
- `POST /auth/register`（配置 SMTP 时强制校验并原子核销 6 位注册邮箱验证码后建号；未配置 SMTP 时允许直接注册）
- `GET /auth/capabilities`（返回是否启用邮箱找回密码 `password_reset_enabled`、是否开启注册邮箱验证码 `register_email_verification_required` 及注册开关 `registration_open`）
- `POST /auth/password-reset/request`（与注册发码共享全局/IP/单邮箱多层频率限制与 60 秒持久化冷却发送 6 位邮箱验证码，未知邮箱返回同结构防枚举）
- `POST /auth/password-reset/confirm`（校验 6 位验证码与新密码，更新 Argon2id 哈希并吊销该账号全部历史令牌）
- `POST /auth/change-password`（已登录 Bearer 鉴权，校验当前密码后更新密码、吊销旧令牌并向当前设备返回轮换后的新令牌对）
- `POST /auth/refresh`
- `POST /auth/agent-session`（Bearer 鉴权，为同机 `DeskPeerService` 独立签发 `access_token` / `refresh_token`，避免与桌面端共享单次旋转刷新令牌）
- `POST /auth/logout`
- `POST /guest/codes`（目标设备账号认证）
- `POST /guest/join`（匿名）
- `GET /guest/ice`（访客令牌）
- `POST /share/register`（匿名注册临时分享 target）
- `POST /share/codes`（匿名分享令牌）
- `GET /share/ice`（匿名分享令牌）
- `GET /devices`
- `POST /devices/enroll`
- `POST /devices/{id}/wake`（同账号跨公网 Wake-on-LAN 中继唤醒，由服务端向同账号在线 `wol_relay` 能力节点转发 `wol.request` 并聚合 `wol.result` 回执）
- `POST /devices/{id}/update` / `POST /devices/update-all`（仅限设备所属账号本人触发；服务端按在线、具备 `remote_update` 能力、版本落后与未在更新中等条件筛选同账号被控端并经 WS 下发 `device.update.request`，外部授权与访客令牌一律拒绝）
- `POST /devices/{id}/rotate-token`
- `POST /sessions`
- `POST /sessions/{id}/end`
- `GET /ice`
- `GET /ice/custom` / `PUT /ice/custom` / `DELETE /ice/custom`
- `GET /healthz`

`GET /ice`（及 `/guest/ice`、`/share/ice`）返回 STUN/TURN URL、可选的 `turn_nodes` 分组节点列表（按 host 分组，支持通过 `DESKPEER_TURN_LABELS=host=label,...` 附带展示名、`DESKPEER_TURN_MAX_KBPS=host=kbps,...` 按节点下发 `max_kbps`，以及可选的节点级独立 `username`/`credential` 与 `custom` 标记）和默认 12 小时的临时凭证。账号可通过 `GET/PUT/DELETE /api/v1/ice/custom` 配置私有 STUN/TURN 中继（支持 `off` / `custom_only` / `merge` 三模式以及 `coturn` 共享密钥 HMAC 签发或静态账密）；服务端使用 AES-256-GCM（密钥由 `DESKPEER_DATA_KEY` 派生，未配置时回落 `DESKPEER_TURN_SECRET`，AAD 绑定 `user_id`）加密存储于 `user_custom_ice` 表且接口永不回传明文密钥。该配置同时适用于官方信令与自建信令，对该账号下的全部控制端、被控端（含无头 Linux）及访客连入会话自动生效；`merge` 模式下三端 WebRTC 构造 `ICEServer` 时按 `turn_nodes[i]` 携带的独立凭证拆分服务器条目，使自建与官方节点可并行测速与切换。TURN 临时凭证默认 12 小时必须覆盖整个远程会话；用户名格式为 `<expiry>:<user_id>:<nonce>` 避免 `user-quota` 触发 `486 Allocation Quota Reached`。控制端在未返回 `turn_nodes` 的旧版服务端上会自动按 host 对 `turn:`/`turns:` URL 分组，支持并发 UDP STUN Binding Request（TCP 握手回退）测速：自动模式下选择最低延迟可用节点，手动模式锁定用户指定节点，并通过 `session.request.payload.turn_host` 告知 Agent 优先该节点（保留其余节点作为跨中继兜底）；双方均按当前选中节点的 `max_kbps` 动态调整中继码率、帧率、发包整形和 UI 滑块范围。

### 6.2 WebSocket

`wss://signal.syngnat.top:8443/ws`，子协议 `deskpeer.v1`。访客控制端使用 `/ws/guest`；匿名分享 target 使用 `/ws/share`。消息统一为：

```json
{
  "v": 1,
  "id": "uuid",
  "type": "session.offer",
  "ts": 1795847247,
  "session_id": "uuid",
  "device_id": "uuid",
  "payload": {}
}
```

控制消息：

- `client.hello`
- `auth.resume`
- `presence.update`
- `session.request`
- `session.accept`
- `session.reject`
- `signal.offer`
- `signal.answer`
- `signal.ice`
- `session.end`
- `wol.request` / `wol.result`（服务端发起的跨公网 Wake-on-LAN 中继唤醒请求与节点回执）
- `device.update.request` / `device.update.status`（服务端下发的被控端自更新指令与实时阶段进度回执：`queued`/`checking`/`downloading`/`installing`/`restarting`/`up_to_date`/`skipped`/`failed`）
- `ping` / `pong`
- `error`

`session.request.payload.mode` 为 `attended`、`unattended` 或 `trusted`；`trusted` 仅允许同账号的已登录设备。无人值守时，`unattended` 携带已加密的密码封装；服务端只做透明路由，不持有解密密钥。Agent 在创建 PeerConnection 前完成认证，并对通过的请求签发 30 秒、单次使用的 offer 授权。

服务端只做鉴权、路由和状态机，不解析 SDP 内的媒体内容。重复 `id` 的消息按幂等处理。

## 7. 媒体与数据通道

屏幕主链路在自动模式下按 `AV1 → VP9 → VP8` 优先级选择双方共同支持的编码；当某一档失败时按 `AV1 → VP9 → VP8` 自动回退，VP8 再失败就停止视频并显示错误，不再回退 JPEG。Windows 优先使用纯 Go DXGI Desktop Duplication 采集并通过 raw pipe 喂给 FFmpeg（含 `LocalSystem` 独立线程附着 `Default`/`Winlogon` 桌面；不可用时回退 `gdigrab`），macOS 优先使用 ScreenCaptureKit 连续流（回退 `avfoundation`），Linux X11 使用带 SHM 的 `xcbgrab`、Wayland 会话优先通过 `xdg-desktop-portal` + PipeWire 流采集；编码器优先级依次为硬件 AV1（`av1_nvenc`/`av1_qsv`/`av1_mf`）→ `libsvtav1`、`libvpx-vp9`（true CBR）、`libvpx`（true CBR + `-slices 4`），输出 IVF 后由 Go 侧按 RTP 分片。AV1 在编码端与解码端都具备能力时即可协商并作为默认首选。

控制端和 Agent 在 SDP 之前交换 `session.request.video_codecs` 与 `session.accept.video_codecs`。控制端按双方共同能力预建多条 `RECV_ONLY` 视频 m-line（顺序 AV1、VP9、VP8），Agent 为每条被接受的 m-line 建立对应 track；`video.settings.codec` 只切换 active track，不重新协商 SDP。这样 AV1 运行中失败可以切到预协商的 VP9，VP9 失败再切到 VP8。P2P 路径默认 60 fps（可选 90/120，但不超过被采集显示器刷新率；最高到 1440p），默认 1080p 约 12 Mbps、1440p 约 16 Mbps，4K 编码前先降到 1440p/30；TURN 路径不硬限 720p 分辨率（与 P2P 共享 1440p 编码上限），码率、帧率与 4:4:4 随所选节点的 `turn_nodes[i].max_kbps` 动态伸缩（1 Mbps–1 Gbps，未下发时回退默认 3.2 Mbps，可用 `DESKPEER_RELAY_MAX_BITRATE_KBPS` 覆盖）：例如 3M 节点（`2400`）自动 1.8M / 上限 2.4M / 30 fps、4M 节点（`3200`）自动 2.4M / 上限 3.2M / 30 fps（对 `≤ 4 Mbps` 窄带中继保留 25% 协议头与突发余量防 `coturn max-bps` 丢包）、20M 节点（`16000`）开放 4–16M / 60–120 fps 与 Sharp Text 4:4:4、200M/1G 节点开放完整 100 Mbps / 120 fps / 4:4:4；桌面、Android 与 iOS 三端码率滑块、预设挡位和 `TURN ≤ X Mbps` 徽标均同步跟随当前节点，低带宽（≤ 4 Mbps）节点改动不会覆盖用户已保存的 P2P 码率偏好。TURN 模式下控制端仅使用本地 relay 候选并接受 Agent 远端直连候选以优先建立单跳中继（`controller-relay ↔ agent-srflx`），不可达时自动回退双跳中继。VP9 软件编码以 1080p30 作为首要验收档位。关键帧间隔约 2 秒（上限 180 帧）；控制端使用随 RTT 伸缩的 RTP 重排序窗口，缺口时丢弃残缺帧并发送 PLI。Agent 读取 RTCP Receiver Report 的 `FractionLost`，按 7.2 节的乘性降/乘性升、拥塞天花板记忆与编码器重启冷静期调节码率；文件传输期间视频降到 15 fps，P2P 限制约 4 Mbps、TURN 按节点带宽 `9/16` 比例限流（1–4 Mbps）。

键鼠、剪贴板、文件和控制继续走 WebRTC DataChannel；系统声音/麦克风当前仍为 PCM16 DataChannel。AV1 编码失败时 Agent 先把 `video.status.codec` 切到 VP9（无 VP9 时切 VP8），VP9 失败再切 VP8；VP8 再失败时发送明确的视频错误并停止编码，不再建立 JPEG 屏幕通道。控制端解码器连续失败后通过 `video.fallback.codec` 请求下一档编码（AV1 → VP9 → VP8），收到新的 `video.status` 后切换解码器；VP8 解码也失败时停止视频并显示错误。

Windows 安装包携带固定版本、SHA-256 校验的 FFmpeg 8.1 LGPL-2.1-or-later shared runtime，包含 libvpx VP8/VP9 编码、libsvtav1 AV1 编码、libdav1d AV1 解码、原生 VP8/VP9 解码、IVF 容器和 D3D11VA 硬解组件；`cmd/deskpeer-mediaprep` 在构建时从仓库内归档准备 `ffmpeg.exe`、必要 DLL 和许可证，普通用户不需要另装 FFmpeg。H.264 不再协商、编码或解码。当前实际通道、限制与本地验收证据见 [实现状态](implementation-status.md)。

### 7.1 WebRTC 通道

当前 Windows 实现：

| 通道 | 类型 | 用途 |
|---|---|---|
| `video-av1` | RTP AV1 | 双方能力都支持时的自动模式默认首选 |
| `video-vp9` | RTP VP9 | 无 AV1 时的首选或 AV1 失败回退链路；libvpx 软件编码，profile 0 |
| `video-vp8` | RTP VP8 | 通用兼容兜底主链路（AV1/VP9 不可用或失败时回退） |
| `input` | DataChannel reliable | 点击、按键、滚轮等不可丢事件 |
| `pointer` | DataChannel unordered | 高频鼠标移动，允许丢包，只保留最新位置 |
| `clipboard` | DataChannel reliable | 文本和图片剪贴板；文件列表先转为 `files` 批次 |
| `files` | DataChannel reliable | 双向文件、文件夹递归任务与剪贴板文件批次的元数据（含 `dest_dir`/`rel_path`/`transfer_id`）、分块和校验 |
| `fs` | DataChannel reliable | 双向双栏文件管理器控制通道：远端快捷入口/盘符（`hello`/`roots`）、分片目录列举（`list`，单帧 ≤ 52 KiB）、`mkdir`/`rename`/`delete`、远端发起下载（`download`/`download_ack`）与取消（`cancel_transfer`） |
| `audio-system` | DataChannel PCM16 | 被控端系统声音，当前实现 |
| `audio-mic` | DataChannel PCM16 | 被控端麦克风，默认静音，当前实现 |
| `terminal` | DataChannel reliable | 远程 Shell 模式（`session_kind="shell"`）与无桌面（Headless CLI）交互式 PTY 终端（JSON + Base64 字节流，单块 `≤ 42 KiB`、单帧 `≤ 58 KiB < 64 KiB`、多 Shell 探测/切换/默认持久化与窗口缩放），跳过视频采集 |
| `agent` | DataChannel reliable | 远程 AI Agent 模式（`session_kind="agent"`）专用通道：白名单 AI Agent 目录、受限工作区浏览、流式对话事件（`run`/`cancel`/`event`）、本地会话续聊及受限 Agent PTY（单帧上限 `58 KiB < 64 KiB`） |
| `port-forward` | DataChannel reliable | 双向 TCP 端口转发多路复用通道（`internal/portforward`，10 字节二进制帧头 + 32 KiB 分块 + 512 KiB 流控窗口）：支持复用活跃桌面会话或独立无头 `session_kind="port_forward"` 隧道 |
| `control` | DataChannel reliable | 显示器列表、视频策略、音频开关、锁屏状态同步（`screen.lock_state`）与系统动作（`system.action`，含 `show_all_windows`/`show_desktop`/`reveal_password_prompt`）、无头终端模式（`terminal.mode`）、Agent 模式通知（`agent.mode`）、文件传输模式通知（`files.mode`）、端口转发模式通知（`port_forward.mode`）、会话权限结果、状态和错误 |

后续目标通道：

| 通道 | 类型 | 目标 |
|---|---|---|
| `video-text` | RTP VP9 4:4:4 | 后续文字增强模式；不作为默认主链路 |
| `audio-system`、`audio-mic` | RTP Opus | 降低带宽并支持 AEC/NS/AGC |
| `metrics` | DataChannel unreliable | 延迟、丢包、码率、编码耗时 |

AV1/VP9/VP8 轨道在 SDP 中预先协商，但同一时刻只激活一条屏幕主链路。模式切换时先让目标编码器产生关键帧，再切换渲染源，避免黑屏；自动模式和回退链均按 `AV1 → VP9 → VP8` 顺延。

### 7.2 编码策略

- Windows/macOS/Linux 屏幕主链路使用 FFmpeg 硬件 AV1（`av1_nvenc`/`av1_qsv`/`av1_mf`）或 `libsvtav1`（`rtc=1:rc=2` + VBV `buf-sz=500:buf-initial-sz=250:buf-optimal-sz=350:undershoot-pct=95:overshoot-pct=5` 防止首秒/切屏码率超调）、VP9 `libvpx-vp9`、VP8 `libvpx`。`libvpx-vp9`/`libvpx` 通过 `-minrate == -maxrate == -b:v`（不传 `-crf`）锁定严格 `VPX_CBR` 并收紧 `-overshoot-pct 5` 与 `-max-intra-rate 120/160`，VP8 启用 `-slices 4` 并发切片解码，统一默认输出 4:2:0 8-bit（P2P / 高带宽 TURN 可选 VP9 Profile 1 4:4:4）、关闭 B 帧，关键帧间隔约 2 秒（上限 180 帧，持续 PLI 风暴时触发快速恢复）。
- P2P 有效帧率最高 120 fps，但始终不超过被采集显示器的刷新率（60Hz 屏上选 90/120 实际按 60 编码；macOS ProMotion 屏用 `CVDisplayLink` 名义刷新率兜底）；源为 4K 时编码前先缩到 1440p/30。TURN 不再硬限 1280×720 分辨率（最高仍遵循 1440p 编码上限），其码率上限、帧率上限（`< 8M` 限 30 fps、`< 16M` 限 60 fps、`≥ 16M` 开放 120 fps）及 Sharp Text 4:4:4（`≥ 12M` 开放）随所选 TURN 节点的 `max_kbps`（`DESKPEER_TURN_MAX_KBPS`，支持 `1000–1000000` kbps）动态调节；未下发时回退默认 3.2 Mbps 上限 / 2.4 Mbps 自动目标（适配 4 Mbps 服务器 `coturn max-bps=400000` 并为协议头与关键帧保留余量，可通过 `DESKPEER_RELAY_MAX_BITRATE_KBPS` 覆盖），200M/1G 等高带宽中继节点可无缝开放至完整 P2P 100 Mbps 上限。P2P 默认码率约为 720p 8 Mbps、1080p 12 Mbps、1440p 16 Mbps；用户「码率上限」只作上限，P2P 与高带宽 TURN 的实际目标均不超过约 0.3 bpp 的质量天花板（1080p60 ≈ 37 Mbps、1440p60 ≈ 66 Mbps）。
- 软件编码速度档位（`video.settings.encoder_speed`：`""`/`"auto"`、`"quality"`、`"balanced"`、`"fast"`，默认自动；Agent 在 `video.status.video.encoder_speed_active` 回报实际档位）：`libsvtav1` 映射至 `-preset 8/9/10`（8 启用屏幕内容工具、清晰度 +2 dB 且体积省 ~28%），`libvpx-vp9` 映射至 `-cpu-used 7/8/8`，`libvpx` 映射至 `-cpu-used 8/10/12`。自动模式按被控端 CPU 核数/架构、像素率与 4:4:4 负载权重（4:4:4 像素权重 ×2，避免 Apple Silicon 1080p60 4:4:4 卡在 `cpu-used=7` 吞吐边缘）选档，并在恒定帧率软编（含 DXGI / ScreenCaptureKit / CGDisplay 恒定流上的 `libsvtav1`/`libvpx-vp9`/`libvpx`）连续两个 3 秒窗口吞吐低于目标帧率 75% 时自动降档；三端控制会话菜单（Legacy + N4）均提供手动切换并本地持久化。
- 原生采集分两类：DXGI / ScreenCaptureKit 等 damage-driven 源经三缓冲异步管道 `asyncRawPipeWriter` 喂入编码器，按标称帧间隔补发上一帧，使编码器真实输入帧率等于标称帧率，避免静态/低动态画面码率被摊薄或 FPS 跌落；Windows GDI 与 macOS 锁屏 `CGDisplayCreateImage` 等自限速 polling 源标记 `IsPollingCapture()`，新鲜帧到达即编码、不补 60 fps 合成重复帧，仅在 250 ms 无新帧时发保活帧。
- macOS 锁定/解锁会使 ScreenCaptureKit 会话失效。`DeskPeer.app` 声明 `LSUIElement=true` 与 `NSAppSleepDisabled=true`，统一主程序 GUI 由 MyGo 启动时切到 `NSApplicationActivationPolicyRegular`，`DeskPeer --agent` 子进程出生即 `UIElement`（且在获取实例锁后再初始化 AppKit `Accessory` 策略，彻底避免重复 Dock 图标与启动弹跳）提供被控端能力，远程会话期间持有 `PreventUserIdleDisplaySleep` + `PreventUserIdleSystemSleep` + `NSProcessInfo` `NSActivityUserInitiated | NSActivityLatencyCritical` 防止锁屏 App Nap 与能效核限频，并在桌面会话开始时主动唤醒息屏显示器。Agent 每 250 ms 检查 `CGSSessionScreenIsLocked`，锁屏态自动切到后台异步双缓冲 `CGDisplayCreateImage` 采集（按 30 fps 上限固定节拍调度新鲜帧；原生 VideoToolbox 路径走 polling 模式避免合成重复帧，FFmpeg 回退路径经 Accelerate `vImage` 转为 BT.709 `yuv420p` 并按标称帧率补帧；永不阻塞读帧协程），解锁后重建 ScreenCaptureKit；`DESKPEER_CAPTURE_BACKEND=sck|avfoundation` 可强制旧路径。该路径不依赖 root helper 或 Apple 的 Persistent Content Capture entitlement。
- RTP 发包整形（`cmd/deskpeer-agent/video_pacing.go`）：采用跨帧有状态漏桶线上整形器 `rtpStreamPacer`（计入每包 ~56 B 的 IP/UDP/TURN/SRTP 封装头开销）。P2P 及高带宽 TURN（目标码率 > 6 Mbps）按目标码率 2 倍整形（允许 4 包突发）；窄带 TURN（目标码率 ≤ 6 Mbps，如 3M/4M 节点）按 `min(节点上限×94%, 目标码率×118%)` 严格约束连续线上速率（仅允许 2 包突发），跨连续帧持续平滑流量，彻底避免击穿 `coturn max-bps` 令牌桶。
- 低延迟优先预设（`video.settings.low_latency`，桌面端 `SessionDisplay → Latency priority` 开关、`LocalUIPrefs.LowLatency` 持久化）：一次同时收紧三段，默认关闭时行为与下文完全一致。**(P1) 采集**：`rawFramePacer.damageDriven` 让 damaged 新帧只受 `interval/3` 下限约束，跳过常态 70–88% 相位闸门（低延迟模式下 30 fps 会话由 22–31 ms 缩到约 11 ms）；开关经 `withLowLatencyCapture` 以 context 值下传，所有采集后端保持原签名。**(P2) 重排**：健康 P2P 的兜底超时由 `2*rtt + max(40ms, 3*jitter)`（14 ms RTT 时 68 ms）收紧为 `1.2*rtt + max(6ms, 3*jitter)`（下限 20 ms），抖动项仍按 3 倍放大以保住 34.3 ms RTT + 39.26 ms 抖动下 108.6 ms 会丢弃 NACK 的现场回归；`140 ms` WAN 冷启动地板与 relay 分支不受预设影响。**(P3) 播放**：`videoPlayoutPacer.lowLatency` 在队列满 2 帧、`videoPresent.pending` 已排空且已过半个帧间隔时立即上屏，消除连续运动时稳定多出的 0–1 帧显示滞后。
- 链路分段耗时（P0，`cmd/deskpeer/session_video_timing.go`）：控制端按帧记录 `到达 → 解码`（access unit 重组完成到解码输出）、`解码 → 排队`、`排队 → 上屏`（`commitPendingVideoFrame`）三段，各保存 EMA 与 60 样本 p95；12T 诊断抽屉以「链路分段耗时（均值 / p95）」卡片展示，并写入 `Copy diagnostics` 报告。分段值是排查“感觉卡”与网络指标正常同时出现时的第一手证据。
- TURN 单跳中继：控制器请求 `transport=turn` 时仅本地启用 `ICETransportPolicyRelay`（`ForceRelay: true`）并允许接受远端直连候选（`srflx`/`host`/`relay`），Agent 侧仅在显式设置 `DESKPEER_FORCE_TURN` 时强制本地 relay-only，常规 TURN 会话允许同时收集直连与 relay 候选，使 ICE 优先走单跳 `controller-relay ↔ agent-srflx`（节省一半 TURN 带宽与端口开销），受限网络或旧端自动回退双跳 `relay ↔ relay`。
- 分辨率默认目标显示器的原生尺寸，用户可显式选择降档预设。采集帧在编码前缩放到目标尺寸，文字清晰度优先于额外降采样。
- VP8/VP9/AV1 payload 使用 90000 Hz RTP 时钟、1200 字节 MTU、Pion 对应 payloader 和每帧末尾 marker；VP9 4:2:0 锁定 profile 0，4:4:4 使用 profile 1。
- 编码器启动失败、运行中断、FFmpeg 缺失或 10–15 秒内没有首帧时，Agent 按 AV1→VP9→VP8 回退；VP8 仍失败则停止视频并上报 `video_failed`，不再生成 JPEG 帧。控制端显示明确错误，不会停留在“等待画面”或静默降级。
- 文件传输期间降到 15 fps，并将 P2P 码率限制在约 4 Mbps、TURN 限制在约 1.8 Mbps；Agent 读取 RTCP Receiver Report 的 `FractionLost` 做乘性降（丢包 ≥ 10% 时按丢包比例、每步最多减半）/ 乘性升（≤ 2% 时 ×1.25+5，冷却 15 s）。每次丢包降档或高码率 PLI 风暴降档后记录拥塞天花板（发生拥塞档位的 85%）并抑制 < 8% 的微幅回升重启，仅在持续 90 秒无拥塞后才逐步向上探测 +10%，用户手动改码率或 P2P↔TURN 切换时重置天花板，彻底消除每 15 秒一次的码率锯齿与编码器反复重启。每次编码器重启后的首帧起 3 s 为冷静期，期间丢包报告与 PLI 不触发降码率或“PLI 风暴”重启；码率滑块等连续设置变更在 Agent 端合并（静默 200 ms、最长 700 ms）后只重启一次编码器。切换显示器时即使新旧显示器分辨率/刷新率相同也会重启采集。
- 控制端把 RTP 包交给 Pion `ivfwriter` 重建 IVF，再让 FFmpeg 以 `-f ivf` 解码输出 Y4M；硬解固定 `-threads 1` 避免多 GPU 表面排队延迟，VP9/VP8 软解指定 `-thread_type slice` 消除帧级前瞻延迟，4:4:4 流自动绕过 4:2:0 硬解路径并启用多线程并行 `YUV444 → RGBA` 转换。RTP 接收端使用随 RTT 伸缩的重排窗口，缺口时丢弃残缺帧并发送 PLI。控制端拒绝超过 16,777,216 像素的 Y4M 帧，同时把相同上限传给 FFmpeg `max_pixels`。
- 音频当前仍为 PCM16 DataChannel；Opus RTP、AEC/NS/AGC 是后续目标。
- Windows 包内的 FFmpeg 使用按需裁剪的 LGPL-2.1-or-later shared build，源码固定在 FFmpeg commit `8524289d26289716f667e3386378a02c69272332`；仓库内归档在构建时校验 SHA-256。FFmpeg 作为独立进程运行，客户端和 Agent 不静态链接 GPL 组件。
- H.264 不再进入 SDP、不再启动编码器或解码器；旧版本互操作不在本次范围内。

### 7.3 采集后端

| 平台 | 画面 | 系统声音 | 输入 |
|---|---|---|---|
| Windows 10 22H2/11 | DXGI Desktop Duplication + raw pipe（独立线程附着当前输入桌面支持 `Default`/`Winlogon`，不可用时自动回退 FFmpeg `gdigrab`） | WASAPI loopback | SendInput |
| macOS 13+ | ScreenCaptureKit 连续流；锁屏时 `CGDisplayCreateImage` 兼容抓帧（最高 30 fps 固定节拍新鲜帧；原生 VideoToolbox polling 不补合成帧，FFmpeg 回退按目标 FPS 补帧），解锁后重建 SCK；回退 `avfoundation` + `libvpx-vp9`/`libvpx`/`libsvtav1` | AVFoundation/BlackHole | CGEvent |
| Ubuntu 24.04 X11 | FFmpeg `x11grab` / `xcbgrab` (SHM) + XShm 单帧兜底 | PulseAudio/PipeWire monitor | XTest |
| Ubuntu 24.04 Wayland | xdg-desktop-portal ScreenCast + PipeWire (`gst-launch-1.0`)，不可用时回退 `x11grab` | PipeWire monitor | RemoteDesktop portal |

实时屏幕流优先采用上述连续流采集管线（可通过 `DESKPEER_CAPTURE_BACKEND` 覆盖回退），单帧诊断/回退链路保留原有平台实现。

采集接口统一输出：

```go
type Frame struct {
    MonitorID string
    Width     int
    Height    int
    Stride    int
    Format    PixelFormat
    Timestamp time.Time
    Data      []byte
    Cursor    *CursorShape
}
```

### 7.4 解码与显示

- Windows 控制端把 VP9/VP8/AV1 RTP 交给 Pion `ivfwriter` 重建 IVF，再交给随包的 FFmpeg 解码；FFmpeg 输出 Y4M/I420，控制端解析帧后调用 `ui.Bitmap.UpdateYUV`，由 GPU 做颜色转换和缩放。硬解路径使用 FFmpeg 为该 codec 实际报告的 `Supported hardware devices`（Windows 为 D3D11VA，macOS 为 VideoToolbox，Linux 为 VAAPI/Vulkan），并先 `hwdownload` 回 NV12 再交给 MyGo。
- `UpdateYUV` 直接引用 YUV 平面，MyGo 会一直读到下一次更新。显示循环因此延迟一帧回收：当前帧上传成功后，才把上一帧归还复用池，避免花屏、撕裂或错误复用。
- 解码线程只保留最新一帧，视频队列满时丢弃旧帧并回收缓冲，不把网络抖动累积成延迟。
- 编码器因分辨率、显示器、帧率或 codec 变化而重启时，控制端停止并重建对应解码器；Y4M 解析仍接受新的 header，但不会把同一条解码器的旧尺寸继续用于新画面。
- 三端都提供硬/软解码模式：“硬件”只在真实后端枚举到当前 codec 的硬解能力时走硬解：Windows 解析随包 FFmpeg 的 `Supported hardware devices` 并实测 D3D11VA 解码；Android 使用 `MediaCodec.isHardwareAccelerated` 并校验 VP8 Main / VP9 Profile 0 / AV1 Main8；iOS 使用 `VTIsHardwareDecodeSupported` 并校验 VP9 Profile 0 / AV1 Main。VP8 在 Windows D3D11VA 与 iOS VideoToolbox 上没有硬解。Windows 在 Hardware 模式实际解码失败或当前 codec 无硬解时会显式把会话切回 Auto 并持久化；iOS 当前 UI 为硬件/软件两档，硬件模式对具备真实 VideoToolbox 硬解的编码走硬解、对 VP9/VP8 等无硬解路径回退 WebRTC 软件解码，软件模式强制使用 WebRTC CPU 解码；Android 的 Hardware 保持严格并在 UI 明确提示切回 Auto 或 Software。质量面板的“当前解码器”展示实际实现而非固定文案。
- iOS 控制端把硬件解码出的 `RTCCVPixelBuffer` NV12 帧经 `CVMetalTextureCache` 零拷贝渲染；WebRTC 软件解码的 VP9/VP8 等 `RTCI420Buffer` 帧不在 `MTKView.draw(in:)` 主线程里执行 `toI420()` 或覆盖纹理，而是由 `ZoomableMetalVideoView` 持有的 `SoftwareFrameUploader` 串行队列合并最新帧后写入三缓冲 `SoftwareFrameUploadRing` 槽位，主线程仅编码/提交 Metal 命令；槽位须等对应 command buffer 完成后才复用，避免高分辨率 VP9 占满主线程导致点击与「呼出密码框」/输入法焦点无响应。
- 音频目前仍由独立的 DataChannel 接收并用 WinMM 播放；RTCP Sender Report 的 A/V 同步属于 Opus/RTP 后续目标，当前不宣称已实现。

## 8. 核心功能

### 8.1 键鼠

- 绝对坐标映射，支持多显示器选择和 DPI 缩放。
- 键盘发送扫描码/物理键事件；Unicode 文本通过独立文本通道发送，处理输入法组合。
- Windows 的 UAC 安全桌面由 `deskpeer-service.exe` 注入，普通桌面由用户 Agent 注入。
- 首版不做相对鼠标、指针锁定和游戏手柄。

### 8.2 多显示器

- Agent 枚举显示器：稳定 ID、名称、分辨率、刷新率、缩放、主屏标记。未显式指定显示器时，Agent 与三端控制端默认打开主屏幕（`Primary == true`，无主屏标记时回退首屏），控制端选屏时按该显示器刷新率和原生尺寸恢复默认视频档位。
- 桌面控制端（12T / N4 / 极简）在被控端上报多个显示器时，会直接在会话标签栏按显示器展开独立标签（显示器 1、显示器 2……），点击标签即可切换画面并同步输入映射，无需打开“显示”菜单；同时存在多个远程会话时，显示器标签会附带设备名前缀以避免歧义。“显示”菜单仅保留画面缩放、分辨率、帧率、编码/解码、码率与 TURN 等画质设置。
- 同一时刻只传一路画面；切换显示器时重建采集和编码器。切换显示器快捷键（默认 `Ctrl+Alt+M`）保持可用。
- “所有屏幕拼接成一张画布”放到后续版本，不作为 Windows 首版门槛。

### 8.3 剪贴板

- 双向同步文本和 PNG 图片，单次文本/图片上限 8 MiB。
- Windows 支持文件剪贴板：读取 `CF_HDROP`，将最多 32 个普通文件、总计不超过 2 GiB 的文件走 `files` DataChannel 以剪贴板批次传输；接收端落到 `Downloads/DeskPeer` 后重新写入 `CF_HDROP`，可直接在另一端的资源管理器或支持文件粘贴的应用中 `Ctrl+V`。
- 文件剪贴板需要同时获得“文件剪贴板”和“文件传输”两项会话权限；文本/图片同步使用独立的“文本与图片剪贴板”权限；目录、符号链接和设备文件暂不支持。
- macOS/Linux 当前仍只同步文本和 PNG，文件剪贴板待后续平台实现。
- 使用内容哈希和来源标记抑制回环。
- 用户可全局关闭或按会话关闭剪贴板同步。

### 8.4 文件传输

- 支持双入口与全端左右展开双栏文件管理布局（Desktop Classic 12T + N4 Ceramic；Android & iOS 平板/横屏双栏 + 手机竖屏本机/远端双标签，同时兼容旧版被控端快速发送）：
  - **会话内工具栏入口**：远程桌面会话中一键切出/收起双栏文件管理器（不中断画面流）；
  - **独立文件传输模式（`session_kind = "files"`）**：无视频/无音频/无键鼠控制的纯文件会话，被控端在 `client.hello` 通告 `files` 能力并以 `Headless: true`、`Permissions: FilesOnlyPermissions()` 接受，宿主机审批与悬浮条均与桌面控制完全隔离。
- **双通道分离**：浏览与目录操作走独立 `fs` DataChannel（`hello`/`roots`/分片 `list` ≤ 52 KiB/`mkdir`/`rename`/`delete`/`download`/`download_ack`/`cancel_transfer`），大文件数据流走 `files` DataChannel（256 KiB 分块、32 块窗口、SHA-256 校验、支持 `dest_dir`/`rel_path`/`transfer_id` 递归文件夹上传下载，避免阻塞浏览与控制通道）。
- **安全边界**：
  - 接收端拒绝路径穿越（`SafeName` + `SafeRelPath`，深度上限 16，阻断 `..`/`\`/驱动器前缀/保留设备名）与剪贴板批次自定义目录；
  - Windows `LocalSystem`（`DeskPeerService`）运行被控端时，所有 `fs` 操作与 `files` 落盘均经 `winlock.WithActiveConsoleUserFS` 模拟活动控制台用户并经 `winlock.RejectReparsePointPath` 阻断符号链接/Junction 逃逸（遵循 `L-056`）；`delete`/`rename` 硬拦截根目录、盘符根与用户主目录本身；
  - 控制端接收远端下载文件时绝不信任远端发来的 `dest_dir`，仅按控制端本地为该 `transfer_id` 预先批准的目标目录落盘（`SetDestResolver`），默认回退 `Downloads/DeskPeer`。
- 接收端选择不冲突的文件名；完成后校验 SHA-256；失败保留 `.part` 文件供续传；底部提供可折叠传输队列（状态、进度、取消、清空已完成、打开本地目录）。

### 8.5 音频

当前实现：系统声音与麦克风是两条独立 DataChannel，WASAPI 采集后转换为 48 kHz PCM16，控制端用 WinMM 播放；麦克风默认关闭，可由控制端消息开启。

目标设计：

- 系统声音和麦克风是两条独立 Opus 轨道，控制端分别静音/调节。
- 麦克风默认关闭，开启时使用 `webrtc-audio-processing` 做 AEC/NS/AGC。
- 系统声音在 Windows 用 WASAPI loopback，macOS 用 ScreenCaptureKit，Linux 用 PipeWire monitor。

### 8.6 远程 AI Agent 模式

无视频流、严格白名单隔离的远程 AI Agent 会话（`session_kind = "agent"`），覆盖 macOS / Linux / Windows 被控端以及 Desktop（12T + N4 + 极简）、Android（N4 + Legacy + 极简）与 iOS（N4 + Legacy + 极简）控制端：

- **信令与权限锁定**：控制端在 `session.request` 携带 `session_kind: "agent"`，`deskpeer-server` 在 `prepareAndValidateSessionRequest` 中以原始 JSON map 仅覆写服务端鉴权后的 `controller_*` 字段、原样保留 `session_kind` 及未来扩展字段（**遵循 `L-012`**：发版时须先部署包含该改动的 `deskpeer-server`，否则旧版服务端重序列化会剥离 `session_kind`）；开启了本地策略的被控端在 `client.hello` 通告 `agent_cli` 能力，并以 `Headless: true`、`session_kind: "agent"` 及最小权限集 `Permissions.AgentCLI`（`AgentOnlyPermissions()`）接受。进入 `agentOnly` 会话后，双方跳过全部 RTP 视频轨与首帧 watchdog，被控端跳过隐私黑屏与 Windows 锁屏自动解锁，并在通道层硬拒绝 `input`、`pointer`、`clipboard`、`files`、`audio-*` 与自由登录 Shell `terminal`。
- **线缆协议（`DataChannelAgent = "agent"`）**：定义于 `internal/protocol/agent_cli.go`、`agent_cli_cockpit.go`、`agent_cli_upgrade.go`（与 Android `ProtocolModels.kt`、iOS `ProtocolModels.swift` 对齐，单帧严格 `≤ 58 KiB < 64 KiB`、PTY 原始块 `≤ 42 KiB` Base64），覆盖 `catalog`、`list_dirs`/`dirs`、`run`（含 `use_worktree`）/`cancel`/`event`、`history_list`/`history`、`history_load`/`history_messages`、`manage_agent`（会话内远端主机 Agent 管理）、`git_status`/`git_stage`/`git_commit`/`git_checkout`、`arena_run` / `worktree_*`（隔离 Git Worktree 与多 Agent 平行竞技场）、`workspace_context`（仅名称脱敏上下文检查）、`session_meta_update`（置顶/重命名/删除）以及受限 `pty_*`。
- **被控端引擎与安全边界（`internal/agentcli` + `internal/agentapp/agent_cli_session.go`）**：
  - 本地策略 `agent-cli-policy.json` 对可信同账号机主默认开启（`Version: 2`、`Enabled: true`，宿主机已安装的 14 款内置 AI Agent、用户主目录及自动发现的项目工作区默认可用，缺失目录或远端 Agent 策略可在会话内经 `add_root`/`manage_agent` 动态管理，亦可在桌面端独立「设置 → AI Agent」分类页配置），对外来访客仍保持默认关闭（`AllowExternalGuest: false`、`CanManageRoots: false`、`CanManageAgents: false`、严禁暴露宿主目录与历史）；`ValidateWorkspaceDir` 对根与目标均做 `filepath.Clean` + `filepath.EvalSymlinks` 校验，阻断 `..` 与软链接逃逸。
  - 14 款内置适配器（`agy`、`codex`、`claude`、`gemini`、`dsh`、`grok`、`opencode`、`cursor`、`copilot`、`kimi`、`qwen`、`goose`、`kiro`、`aider`）与 `custom`（支持通用 JSON-RPC 2.0 `acp` / `prompt_flag` / `pty_only`）全部采用直接 `argv` 启动（严禁 `sh -c`/`cmd /c`；位置 prompt 参数前加 `--` 防止选项注入；Windows npm `.cmd`/`.bat` 垫片通过 `ResolveWindowsNpmShim` 校验并解包为 PE `node.exe` + 合法 `.js/.mjs/.cjs` 入口），统一将 ACP/NDJSON 与纯文本归约为流式事件；支持宿主机 `deskpeer-agent agents` 管理子命令与本机 `agent-cli-sessions.json` / `agent-cli-session-meta.json` 最近会话索引；针对 Antigravity 双数据目录隔离机制（桌面客户端 `~/.gemini/antigravity/` 与 CLI `~/.gemini/antigravity-cli/`），在发现阶段合并双库元数据并在续接客户端会话前自动执行只读 WAL 快照安全导入（绝不覆盖已有 CLI 会话）。
  - Codex 桌面客户端自带 `codex` 可执行文件：`internal/agentcli` 除 PATH 与独立安装目录外，还会在 Windows 读取 HKCU AppModel `Packages` 的 `PackageRootFolder`（LocalSystem/管理员下回退枚举 `ProgramFiles\WindowsApps\OpenAI.Codex_*`）定位 MSIX 包内 `app\resources\codex.exe`，并扫描 macOS `~/Applications/Codex.app/Contents/Resources`；仅安装 Codex 桌面客户端、未单独安装 CLI 时仍将 `codex` 标为可用，从而识别 `~/.codex/state_<N>.sqlite` 与 `thread_history_<N>.sqlite` 中的 `origin=client` 客户端会话。
  - **工作区发现与侧栏隔离**：原生发现过滤用户主目录、CLI 隐藏状态目录与 Claude `scratch-workspaces`，Codex 仅从活动线程、会话文件与 `local-projects` / `electron-saved-workspace-roots` / `active-workspace-roots`（含 `electron-owner-value:*` owner-scoped 键）读取项目，不把 `config.toml [projects.*]` 历史信任表当作项目；桌面 Go、Android Kotlin 与 iOS Swift 项目树均按 `selectedAgentID` 过滤 discovered workspaces，仅当宿主机未返回任何 discovered workspaces 时才用全局 `allowed_roots` 空态兜底；噪音目录同时从原生工作区发现、catalog 最近会话与 `history_list` 原生会话结果中过滤。Codex 归档会话（SQLite `archived` 与 `~/.codex/archived_sessions/*.jsonl` / `*.jsonl.zst` 有界 zstd 解码）以 `archived=true` 进入 `history_list` 而不污染活动 discovered workspaces，SQLite 活动/归档分两路独立限额查询；catalog 只带活动会话并在合并原生归档状态后过滤，左树提供 Active/Archived/All 与 Show/Hide empty 过滤（Hide empty 仅隐藏 `SessionCount == 0` 的非当前工作区，保留当前工作区），归档模式只展示归档会话所在工作区。
  - 进程隔离与降权：Unix 使用独立进程组（`Setpgid` + `-pgid` 级联清理）；Windows 绑定 `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE` Job Object，且以 `NT AUTHORITY\SYSTEM`（`DeskPeerService`）运行时严禁以 `SYSTEM` 探测或运行任何 AI Agent，必须经 `WTSQueryUserToken` + `CreateEnvironmentBlock` + `CreateProcessAsUser` 降权至当前活动控制台用户（无登录控制台会话时直接拒绝）。
- **双模式控制端与终端升级（`internal/terminal`）**：控制端建连入口提供「远程桌面 | AI Agent | 远程 Shell | 文件传输」切换；默认展示原生对话流 UI（流式正文、代码块复制、可折叠思考与工具卡片、工作目录选择、历史续聊、停止按钮），并可一键携带 `conversation_id` 切换至受限原版 CLI 终端 PTY（`terminal.Options.DisableShellFallback: true` 仅直启白名单 Agent 二进制，绝不回退登录 Shell；新增 Windows ConPTY 实现并将三端 VT 终端升级支持备选屏 `?1049h/l` / `?47h/l` / `?1047h/l`、DECSTBM `CSI r`、`CSI L/M/@/P/X/d` 与 `ESC M`）。

### 8.7 被控端版本检测与远程一键更新

控制端在发起远程连接前即可看到名下每台被控端的当前版本与可更新状态，并支持单机更新或一键批量更新全部在线落后被控端（覆盖桌面端 12T / N4 / Minimal、Android N4 / Classic / Minimal 与 iOS N4 / Classic / Minimal）：

- **版本上报与在线能力通告**：被控端在 `client.hello` 携带 `app_version`（与 `mygo.json` 同步并由 `internal/repoguard` 锁步校验），并在具备安全可写自更新条件时通告 `remote_update` 能力；服务端将 `app_version` 持久化至 SQLite `devices.app_version`，通过 `GET /api/v1/devices` 返回 `app_version` / `remote_update_capable` / `update_status`，并经 `presence.update` 与 `device.update.status` 实时推送至同账号在线控制端。
- **所有权与签名边界**：`POST /api/v1/devices/{id}/update` 与 `POST /api/v1/devices/update-all` 严格校验账号所有权（外部授权设备、访客令牌、客户端自发 `device.update.request` WS 消息一律拒绝）；指令仅携带可选 `target_version` 与 `request_id`，绝不传递下载 URL。被控端仅从官方构建内嵌更新源（遵循本机镜像源与代理配置并支持深圳镜像自动回退 GitHub）拉取 `manifest.json`，并强制使用与 `mygo.json` 锁步一致的 Ed25519 公钥（`internal/updatecache/selfupdate.go` `OfficialUpdatePublicKey`）校验安装包原始 SHA-256 摘要签名与精确字节数，拒绝路径穿越后原子替换安装目录。
- **双路径执行与活跃会话保护**：
  - 桌面端 UI 正在运行（macOS `.app` / Windows / Linux 用户态托管）：`deskpeer-agent` 经 `internal/hostsession` 文件 IPC（`desktop-updater.json` / `remote-update-command.json` / `remote-update-status.json`）委托运行中的 `DeskPeer` 桌面端调用 `mygo.Updater` 完成签名下载、安装与安全重启；
  - Windows `DeskPeerService` 无人值守后台（未打开桌面 UI）：`deskpeer-agent.exe` 在校验安装目录可写后直接执行 `updatecache.CheckSignedManifest` + `InstallSignedArchive` 原子替换并干净退出，由 `deskpeer-service` 既有指纹监控自动拉起新版本；
  - 若被控端正处于活跃远控会话中，收到远程更新请求时安全返回 `phase: "skipped"`，绝不强行踢断正在进行的控制会话。

### 8.8 双向 TCP 端口转发

参考 UU 远程交互模型，在桌面控制端（Classic 12T / N4 Ceramic / Minimal）与跨平台被控端（Windows / macOS / Linux）之间提供端到端加密的双向 TCP 端口映射（详见 [docs/subsystems/port-forwarding.md](subsystems/port-forwarding.md)）：

- **双入口与透明隧道复用**：用户既可在设备列表/卡片菜单直接打开目标设备的「端口转发」面板，也可在远程桌面会话工具栏一键打开。当目标设备已有已授权的活跃桌面会话时，直接复用该 WebRTC 连接上的 `port-forward` DataChannel；若当前无桌面会话，或在桌面窗口关闭后仍存在已启用的映射规则，则自动建立/无缝切换至轻量无头 `session_kind="port_forward"` 独立隧道（仅协商 `control` + `port-forward` 两条 DataChannel，零音视频与键鼠采集），支持手动切换 TURN 中继兜底。
- **双向多路复用与持久化**：支持 **正向转发（本地监听 → 远端 `127.0.0.1` 或远端局域网服务）** 与 **反向映射（远端监听 → 本地目标服务）**；采用 10 字节二进制帧头、`32 KiB` 分片与 `512 KiB` 每流滑动窗口，规则按设备原子持久化至 `port-forwards.json`（`0600`）并自动校验本机/远端端口冲突，面板实时展示每条规则状态、活跃连接数与上下行流量，并支持一键复制访问地址。
- **宿主机安全边界**：同账号设备在宿主机允许端口转发时默认可用，外部授权与访客设备默认关闭且独立端口转发请求必须经过宿主机人工确认（严禁自动提升屏幕/键鼠/文件权限）；已被本地记为 trusted 的外部控制器以 attended 模式请求独立端口转发时同样走本地批准弹窗。宿主机「设置 → 安全与托管」在 12T / Minimal / N4 跨平台提供「允许本机作为端口转发目标」总开关与「仅允许转发至本机 `127.0.0.1`」限制开关（先解析 DNS 再校验全部解析 IP 并直拨解析 IP，阻止 DNS 重绑定与未指定地址；开启限制时同步禁用远端 `0.0.0.0` 反向监听）。`host_policy_watch` 监听 `host-policy.json` 变化并即时调用 `Mux.ApplyHostPolicy` 回收不再符合策略的反向监听、重发 Hello capabilities；策略读取/解码失败一律 fail-closed（关闭总开关 + loopback-only）。反向映射建流时控制端仅依据本地 `rule_id` 查找目标地址，绝不信任被控端线缆发来的目标主机/端口；端口转发模态框按 `main` / `session:<id>` owner 唯一渲染，并纳入 Win 键拦截、屏幕锁定/弹层判定、全屏 chrome 与原生视频遮挡门控。

### 8.9 DeskPeer MCP Server 与官方 Agent Skill

`internal/mcpsrv/` 与 `skills/deskpeer/SKILL.md` 将 DeskPeer 的端到端加密远控、远程 Shell、文件传输、Wake-on-LAN 与跨机 AI Agent 能力封装为纯 Go、零界面依赖的标准 MCP（JSON-RPC 2.0 over stdio）服务端（跨平台 `PATH` 命令 `deskpeer --mcp` / 无头 `deskpeer-agent mcp`），并在桌面端 **设置 → AI Agent** 提供面向 Magpie、Claude Code、OpenAI Codex、Antigravity、Cursor、Gemini CLI、OpenCode、Claude Desktop、Windsurf、VS Code、Cline、Roo Code、Kiro、Zed 共 14 款客户端的一键无损安装、Magpie 托管感知与跨系统路径自愈卡片。独立会话 `mcp-session.json` 通过 `IssueAgentSessionWithToken` 签发，绝不消费桌面端单次 refresh token（`L-070`），内置 `--readonly` 只读模式、设备白名单、自控防护与被控端 `permissions.Screen` 门禁下的 32 KiB 分片 JPEG 截屏 RPC（详见 [docs/subsystems/mcp-and-skill.md](subsystems/mcp-and-skill.md)）。

## 9. 安全模型

### 9.1 信任边界

- 服务端被信任用于鉴权、设备目录和信令路由；不被信任读取媒体内容。
- 同账号直连的 `trusted` 模式由服务端校验设备账号后放行，guest/share 不能使用。
- 媒体通过 DTLS-SRTP 加密，DataChannel 同样由 DTLS 保护。
- 设备公钥在注册时绑定；控制端显示指纹，支持用户核对。
- SDP 中的 DTLS fingerprint 由设备 Ed25519 密钥签名，控制端验证后才接受媒体。

### 9.2 凭证

- 账号密码：Argon2id。
- Access token：15 分钟 JWT。
- Refresh token：30 天，轮换并只存哈希。
- 设备令牌：随机 32 字节，服务端只存哈希，可单独吊销。
- 托管 Agent：同机桌面端通过 `POST /api/v1/auth/agent-session` 为 Windows `DeskPeerService`（`C:\ProgramData\DeskPeer\service-session.json`）签发独立刷新令牌链（标记 `independent: true`，仅旧版服务端不支持时平滑回退共享同步）；用户态随桌面端退出的子进程随客户端退出结束，父进程消失时由看门狗回收；当 `deskpeer-agent` 连续 3 次收到永久 `401` 且磁盘会话未变化时主动释放 `deskpeer-agent.lock` 并以退出码 `4` 退出，`deskpeer-service` 进入 `60s–5m` 退避并在 `service-session.json` 更新后 `<1s` 唤醒重启。
- 访客令牌：随机 32 字节，服务端只存哈希，仅内存保存，默认 12 小时，绑定目标设备；访客远控码使用服务端随机密钥 HMAC-SHA256 保存，加入按 IP 限流。
- 匿名分享令牌：随机 32 字节，服务端只存哈希，仅内存保存；绑定临时匿名 target，不写入账号设备表，默认 7 天后失效。
- TURN：HMAC 短期凭证，默认 12 小时有效，必须覆盖整个会话。
- Cloudflare API Token：只用于 DNS-01 签证书，权限仅 `Zone:DNS:Edit`，放在本机环境变量，不写入仓库。

### 9.3 TURN 防护

- 禁止匿名中继和开放中继。
- 每个账号限制并发会话数；默认 2 个，管理员可调。
- 限制单会话带宽和总中继字节数。
- 禁止转发组播、环回、链路本地和私有网段。
- 记录分配时长、字节数、来源 IP，不记录媒体内容。

### 9.4 审计与隐私

- 保存登录、设备注册、会话开始/结束、失败原因、TURN 字节数，保留 30 天。
- 不保存屏幕、声音、剪贴板、文件名或文件内容。
- 日志中的 token、密码、TURN secret 必须脱敏。

## 10. 部署

### 10.1 DNS

Cloudflare DNS：

| 记录 | 类型 | 值 | 代理 |
|---|---|---|---|
| `signal.syngnat.top` | A | `43.139.148.5` | 关闭（DNS-only；服务端 `DESKPEER_TRUST_CF_PROXY=0`） |
| `turn.syngnat.top` | A | `35.215.173.32` | 关闭（必须灰云） |
| `stun.syngnat.top` | A | `35.215.173.32` | 关闭（必须灰云） |

`signal`、`turn`、`stun` 当前全部为 DNS-only。`turn`/`stun` 指向 Google HK；服务端 `DESKPEER_STUN_URLS`、`DESKPEER_TURN_URLS` 还直接下发两个广州节点。Cloudflare 普通代理不能转发 TURN UDP，因此 `turn`/`stun` 必须保持灰云；`signal` 只有在服务端启用 `DESKPEER_TRUST_CF_PROXY=1` 时才允许开启橙云。

### 10.2 证书

使用 certbot + Cloudflare DNS-01，签发一张包含以下 SAN 的证书：

- `signal.syngnat.top`
- `turn.syngnat.top`
- `stun.syngnat.top`

证书部署到：

- `/etc/deskpeer/tls/fullchain.pem`
- `/etc/deskpeer/tls/privkey.pem`

续期 hook 重载 `deskpeer-server` 和 `coturn`。不占用 80/443，不与 sing-box 的 ACME 冲突。

### 10.3 端口

在 UFW 和供应商防火墙同时放行：

- `8443/tcp`：DeskPeer 控制面
- `3478/udp`、`3478/tcp`：STUN/TURN
- `5349/tcp`：TURN over TLS
- `50000-60000/udp`：TURN 中继

保留：

- `22/tcp`：SSH

### 10.4 coturn 关键配置

```ini
listening-port=3478
tls-listening-port=5349
listening-ip=10.1.1.122
relay-ip=10.1.1.122
external-ip=<public-ip>/<private-ip>
min-port=50000
max-port=60000
realm=syngnat.top
use-auth-secret
no-cli
no-multicast-peers
no-tlsv1
no-tlsv1_1
fingerprint
```

`static-auth-secret` 由 systemd 从 `/etc/deskpeer/turn.env` 注入，文件权限 `0600`，不写入仓库。

### 10.5 备份

- 每日 `sqlite3 .backup` 到 `/var/backups/deskpeer/`，保留 14 天。
- 备份只包含账号、设备和会话元数据，不包含媒体。
- 恢复演练每季度一次；备份文件不放进 Web 根目录。

## 11. 容量与延迟

当前生产节点：

- 控制面：腾讯云广州 `43.139.148.5`，运行 `deskpeer-server`、nginx 与 coturn。
- TURN：广州 `43.139.148.5`（应用层上限 3.2 Mbps）、广州 `129.204.155.85`（2.4 Mbps）、Google HK `35.215.173.32`（8 Mbps）。
- Google HK：`e2-micro`，1 vCPU / 约 964 MiB RAM / 10 GB 磁盘，Standard 网络层级。

容量估算：

- 纯信令：10 个并发会话几乎不占资源。
- TURN：每个 8 Mbps 会话约 3.6 GB/小时；10 个全中继约 36 GB/小时。
- 1 TB 月流量只能支撑约 28 小时的 10 路全中继，因此必须尽量 P2P。
- 4 vCPU/8 GiB 跑 80 Mbps 中继有余量，真正瓶颈是套餐带宽和流量。

运行指标必须暴露：

- P2P 成功率
- TURN 会话占比
- 每会话 RTT、丢包、抖动
- 编码耗时和丢帧
- TURN 节点出站流量

## 12. 构建与发布

### 12.1 工具链

- Go 1.27.3+（仓库固定使用该版本；系统默认 Go 可能更旧）
- MyGo CLI
- Windows：MinGW-w64/MSYS2、NSIS（MyGo 打包）；仓库内最小 FFmpeg 归档由构建命令校验并解压
- macOS：Xcode 16+；Release CI 用 `tools/build-ffmpeg-minimal-macos.sh` 构建静态 minimal FFmpeg 并嵌入 `DeskPeer.app/Contents/Resources/ffmpeg/`，普通用户不需要安装 FFmpeg
- Ubuntu 24.04：build-essential、FFmpeg、PipeWire、X11/XTest 开发库

桌面端需要 CGO，MyGo 构建时显式设置 `CGO_ENABLED=1`；服务端保持 `CGO_ENABLED=0`，便于交叉编译。

### 12.2 依赖边界

- Pion WebRTC：传输、ICE、DTLS、DataChannel、RTP。
- FFmpeg 8.1 LGPL-2.1-or-later 最小运行时：Windows 使用 shared build，macOS 使用静态链接 libvpx/SVT-AV1/dav1d 的 single binary；包含屏幕采集、libvpx VP8/VP9 编码、libsvtav1 AV1 编码、libdav1d AV1 解码、原生 VP8/VP9 解码和 IVF 容器所需组件。以独立进程运行，运行文件、构建配置和 LGPL 许可证随安装包分发。
- `cmd/deskpeer-mediaprep`：校验仓库内最小 FFmpeg 归档的 SHA-256，只提取 `ffmpeg.exe`、必要 DLL、许可证与构建说明；常规构建不需要联网或另装 FFmpeg。重新生成方法见 `third_party/ffmpeg/README.md`。
- `cmd/deskpeer-buildprep -macos-ffmpeg-root`：把对应架构的 macOS minimal FFmpeg 复制进 `resources/darwin-<arch>/ffmpeg/`（最终打入 `DeskPeer.app/Contents/Resources/ffmpeg/`）；主程序与 `--agent` 子进程共享同一运行时，不再生成独立的嵌套 `DeskPeerAgent.app`。
- libvpx：VP9/VP8 编码依赖，静态链接进 FFmpeg 运行时。
- SVT-AV1：AV1 软件编码依赖，静态链接进 FFmpeg 运行时。
- dav1d：AV1 软件解码依赖，静态链接进 FFmpeg 运行时。
- libopus：未来 Opus 音频的依赖。
- `webrtc-audio-processing`：未来 AEC/NS/AGC 的依赖。
- 不使用 libx264，不静态链接 GPL 组件。

### 12.3 发布

- `mygo.json` 的 `buildCommand` 运行 `cmd/deskpeer-buildprep` 准备各桌面端随包 FFmpeg（Windows 额外准备 `deskpeer-service.exe` 与可选 VDD）；Windows / macOS / Linux 桌面客户端均已将受控端合并进主程序（`DeskPeer.exe --agent` / `DeskPeer --agent` / `deskpeer --agent`），不再随桌面包分发独立 `deskpeer-agent` 或 `DeskPeerAgent.app`（仅无界面 Linux 服务器/OpenWrt 独立 tarball 继续由 `cmd/deskpeer-agent` 薄入口构建）。
- Windows：Authenticode 签名；无证书时只出未签名开发包。
- macOS：固定自签名证书，暂不 notarize；本机权限卡提供 TCC 失效记录修复。
- Linux：`.deb` / `.rpm` / tarball；首版不做自动更新。
- 自动更新使用 MyGo 的签名更新引擎；客户端以 DeskPeer 原生右侧抽屉展示 release notes、下载状态和重启操作，更新包必须签名，禁止明文 HTTP。

## 13. 验收

2026-11-28 已完成 Windows P2P 与 forced-TURN 双路径实测，详见 [实现状态](implementation-status.md)。双屏、IME 组字、Windows 服务/UAC 和 2 小时稳定性仍未验收；无人值守已通过真实控制面验收。

### 13.1 单元与集成

- 信令状态机、幂等消息、token 过期和重放。
- TURN 临时凭证 HMAC 正确性和过期。
- 文件路径穿越、符号链接、断点续传和哈希校验。
- 剪贴板大小限制和回环抑制。
- P2P 成功、强制 TURN、网络切换、断线重连。

### 13.2 Windows 首版门槛

- Windows 10 22H2 和 Windows 11 各一台真机。
- 1080p/1440p、单屏和双屏、125%/150% 缩放。
- 键鼠、输入法、系统声音、麦克风、剪贴板、文件传输。
- UAC 安全桌面输入。
- 连续 2 小时会话无内存持续增长；断网 30 秒可恢复。
- P2P 与强制 TURN 两条路径都通过。

### 13.3 TURN 与部署

- 从公网验证 `turn.syngnat.top:3478` 和 `5349`。
- `trickle-ice` 能拿到 relay candidate。
- 关闭 P2P 后实际媒体经选中 TURN 节点转发。
- 10 路 8 Mbps 中继压测，记录 CPU、内存、丢包和流量。
- sing-box、portspoof、SSH 不受影响。

### 13.4 macOS/Linux

- macOS 13+：CI 编译通过；ScreenCaptureKit、辅助功能、麦克风、签名和公证必须在 Mac 真机验收后才宣布支持。
- Ubuntu 24.04：X11 完整验收；Wayland 验收屏幕共享、系统声音和 RemoteDesktop 输入，明确无人值守限制。

## 14. 里程碑

| 阶段 | 交付 |
|---|---|
| M0 | 仓库骨架、协议文档、CI、Go/MyGo 工具链 |
| M1 | 控制面、SQLite、设备注册、WebSocket、coturn、两机 P2P 视频 |
| M2 | Windows 键鼠、系统声音、麦克风、多显示器 |
| M3 | Windows 剪贴板、文件传输、无人值守、服务助手、UAC |
| M4 | 广州控制面部署、Cloudflare DNS、证书、多节点 TURN 压测 |
| M5 | Windows 安装包、签名、2 小时稳定性验收、首个发布 |
| M6 | macOS/Linux 后端与 CI；Mac 真机到位后验收 |
| M7 | 自动更新、审计完善、性能优化 |

## 15. 已知风险

- MyGo 仍是较新的框架，原生模块 API 标注为实验性；固定版本并保留平台原生窗口的回退方案。
- 当前没有 Mac 测试机，macOS 只能先保证编译，不能声称已支持。
- 当前测试机只有一块物理显示器，多显示器协议已实现，但双屏切换和 DPI 矩阵仍需真机复核。
- 当前音频为 PCM16 over DataChannel，尚未达到 Opus/RTP 带宽效率目标。
- 免登录远控码与访客令牌只保存在服务端内存，`deskpeer-server` 重启后必须重新输入远控码；服务端集成测试已覆盖配对与路由，跨账号双机真实画面验收尚未执行。
- 托管 Agent 是客户端子进程；正常退出会立即回收，客户端崩溃时父进程看门狗最多需要 5 秒发现并结束 Agent。
- MyGo 会话窗口已构建通过，但逐按钮的人工交互回归仍未完成。
- AV1 在双方编解码能力同时满足时作为默认首选；VP9/VP8 使用 BSD 许可的 libvpx，不依赖 H.264 专利授权。
- Windows/macOS AV1/VP9/VP8 RTP 依赖外部 FFmpeg 子进程；初始化或运行失败会按 AV1→VP9→VP8 回退，VP8 再失败则停止视频并报错。
- VP9/VP8 的本机编码、RTP 回环、IVF 重建和 FFmpeg 解码已通过；真实双机 P2P/TURN 的 1080p30/60 首帧、帧率、清晰度、输入延迟和丢包恢复仍需验收。
- Windows 采集默认优先使用 DXGI Desktop Duplication；SYSTEM 权限/UAC 安全桌面场景下会回退 `gdigrab`，多 GPU/HDR 与真实 Windows 帧率提升仍需真机验收。
- VP9 4:4:4 文字增强模式仍未默认启用；默认锁定 profile 0（4:2:0），4:4:4 需要单独验证。
- 各 TURN 节点流量套餐与带宽上限不同；Google HK 当前应用层上限 8 Mbps。TURN 全量中继可能很快耗尽月度流量。
- Cloudflare 代理不能承载 TURN；DNS 记录必须保持灰云。
- 没有 Windows 代码签名证书时，SmartScreen 会拦截安装包。
- Cloudflare DNS-01 使用一年期、限定 `syngnat.top` DNS Edit 的专用 Token，保存在广州控制面的 `/etc/letsencrypt/cloudflare.ini`（0600）；需在 2027-11-28 前轮换。

## 16. 默认决策

- 产品名：DeskPeer；仓库名：`deskpeer`。
- 主域名：`syngnat.top`。
- 控制面：腾讯云广州单机（`43.139.148.5`）。
- 数据库：SQLite WAL。
- 信令：JSON over WebSocket。
- 媒体：Pion WebRTC + FFmpeg，默认 P2P 直连，TURN 仅手动选择。
- UI：Go + MyGo 原生 UI，不使用 WebView。
- Windows 先发布；macOS 13+ 和 Ubuntu 24.04 随后验收。

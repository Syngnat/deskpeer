# 实现状态与验收记录

更新时间：2026-12-05
环境：Windows 11 客户端 + 腾讯云广州控制面（`43.139.148.5`）+ 两个广州 TURN 节点 + Google HK TURN 节点（`35.215.173.32`）

> 历史章节中的 ONIE 指 2026-12-05 前旧控制面；当前生产已迁移到广州，并启用两个广州 TURN + 一个 Google HK TURN。

## 1. 结论

Windows 核心会话闭环已打通并通过两条真实传输路径验收：

- P2P：选中 `srflx ↔ host`。
- 强制 TURN：双方均只收集 relay 候选，选中 `relay ↔ relay`。
- 两条路径均验证了 2560×1440 画面、鼠标注入、剪贴板回写、840,000 字节文件、系统声音和麦克风。

这证明控制面、coturn、信令、WebRTC、DataChannel 和 Windows 采集/输入链路不是只通过了单元测试，而是完成了实际转发与会话。

2026-12-01 的媒体链路默认使用 VP8 RTP，VP9 作为手动选择的高压缩率选项，AV1 只在控制端检测到硬件 AV1 解码器且双方都声明支持时显示。VP9/AV1 失败最多回退 VP8；VP8 再失败就停止视频并显示明确错误，JPEG 屏幕路径已删除。Agent 与控制端在 SDP 前交换 codec 能力，预建 VP9/VP8/AV1 多轨，运行中通过 `video.settings.codec` 切 active track，不再重新协商 SDP。H.264 已不再进入 SDP，也不再启动 H.264 编解码器。下文中 2026-11-29 的 H.264 和更早的 JPEG 记录仅作为历史证据保留。

当前已完成的本地证据：

- Windows 随包 FFmpeg 已换成 UCRT64 运行时：`libvpx` 1.17.0、SVT-AV1 4.3.1、dav1d 1.5.5，包含 VP8/VP9/AV1 解码、IVF 容器、`d3d11va`、`av1_d3d11va*`、`vp9_d3d11va*` 和 `hwdownload`；归档 SHA-256 为 `92247cfbecb85d0f5a38276a9b84eadfb2f1aedea324465f077b4f47301a8b0e`。
- 硬件解码相关 Go 测试、`go vet`、Pion 多 m-line 协商测试（VP9 单轨、VP9+VP8 双轨、VP8 RTP 回环）通过；2026-12-05 完整 `go test ./...` 与 `go vet ./...` 已通过。
- 本机 FFmpeg 已验证 VP9/VP8 编码 → IVF → FFmpeg 解码；VP9 与 AV1 的 IVF 帧经 Pion payloader/depayloader 和 `ivfwriter` 重建后仍可解码。
- 2026-12-05 在 Intel Iris Xe + NVIDIA RTX 3060 的 Windows 本机验证：随包 `ffmpeg -h decoder=av1/vp9` 均报告 `d3d11va`，AV1、VP9 均完成真实 D3D11VA → Y4M 解码且退出码为 0；VP8 不报告 D3D11VA 硬解，因此桌面 UI 不显示硬件选项。Android 设置页按 `MediaCodec.isHardwareAccelerated` 与 VP8 Main / VP9 Profile 0 / AV1 Main8 profile 决定是否显示硬件模式；iOS 按 `VTIsHardwareDecodeSupported` 与 VP9 Profile 0 / AV1 Main 门控，VP8 始终软件解码；Windows Hardware 解码失败会显式切回 Auto。Android `testDebugUnitTest` 与 `lintDebug` 已通过，iOS 构建与真机硬解仍需 CI Gate/真机验证。
- 尚未完成两台真实设备之间的 VP9/VP8 P2P/TURN 1080p 首帧、持续帧率、清晰度、输入延迟、丢包恢复和 Android 真机温度验收。
- 连接路径已做低风险预热：Agent 在发送 accept 后预取本会话 ICE 凭证；控制端复用已注册的 controller device ID，点击时不再重复 `ListDevices`；REST 空闲连接保持 5 分钟；自然回落时 relay 候选提名等待从 Pion 默认 2 秒降为 1 秒（`DESKPEER_RELAY_ACCEPTANCE_MS` 可覆盖）。P2P/TURN 首帧 p50/p95 仍需双机复测，不能据此宣称已经达到主流远控工具的速度。

## 2. 控制面与 coturn

- `deskpeer-server.service`：active。
- `coturn.service`：active。
- 公网 `https://signal.syngnat.top:8443/healthz`：HTTP 200。
- Cloudflare DNS：2026-12-05 用 `cf` CLI 复核，`signal` 指向广州 `43.139.148.5`，`turn`/`stun` 指向 Google HK `35.215.173.32`，三条均为 A 记录且 `proxied=false`。
- 证书：Let's Encrypt，SAN 包含 `signal`、`turn`、`stun`，有效期至 2027-02-26；2026-11-28 `certbot renew --dry-run` 成功。
- UFW：8443/tcp、3478/udp、3478/tcp、5349/tcp、50000-60000/udp 已放行。
- `turnutils_uclient`：完成 relay allocation、channel bind，双方各发送/接收 300 字节，丢包 0。
- 10 路 TURN 并发：5 个 `turnutils_uclient` 进程各 2 个 client，10 个 allocation 全部成功，每进程双向 6000 字节，丢包 0。
- 2026-12-05 当前节点复测：Google HK Standard 公网 IP 的 3478/udp、3478/tcp、5349/tcp 可达；STUN 返回公网映射，TURN allocation 的中继地址为新公网 IP；TURN TLS 证书校验通过。

### TURN 配额根因修复

原先 `/ice` 对同一用户每次返回相同 TURN 用户名。Pion 在 offerer 上创建多个 relay allocation 后，answerer 再申请时收到：

```text
486 Allocation Quota Reached
```

修复方式是 TURN 用户名加入每次请求的 8 字节随机 nonce：

```text
<expiry>:<user_id>:<nonce>
```

coturn 的 `user-quota=4`、`total-quota=40` 保持不变；控制器和 Agent 各自获取独立用户名后，forced TURN 成功。回归测试已覆盖“两次 `/ice` 用户名必须不同”。

> 2026-11-29 起无人值守凭据改为 6 位数字 PIN；以下 2026-11-28 的验收记录保留当时原文。

### 无人值守验收

2026-11-28 用真实测试账号、真实 ONIE 控制面和独立 Agent 进程完成：

```text
attended: accepted
correct password: accepted
wrong password: rejected (Unattended access is not enabled or the password is incorrect.)
disabled: rejected (Unattended access is not enabled or the password is incorrect.)
```

- 密码只以 Argon2id 哈希保存在 Agent 本机；Unix 平台写入后设为 0600，Windows 依赖当前用户配置目录 ACL。
- 控制端使用目标设备已注册的 X25519 公钥，以 HKDF-SHA256 + AES-GCM 加密密码。
- 加密封装绑定 `<session_id>:<controller_device_id>:<target_device_id>`，不能跨会话重放。
- Agent 只对通过认证的请求签发 30 秒、单次使用的 offer 授权；错误密码和关闭状态不会创建 PeerConnection。
- 当前 Agent 进程内连续 5 次失败会阻止无人值守尝试 30 秒；重启后计数重置。

### Attended 本地确认验收

2026-11-28 用真实 ONIE 控制面、独立 Agent 和 `DESKPEER_AUTO_APPROVE_ATTENDED=1` 自动化开关完成：

```text
awaiting local approval
session request approved mode=attended
session accepted
peer state=connected
ice local=srflx remote=host
screen frame 2560x1440 jpeg=130697 bytes
```

这验证了 attended 确认状态机、确认前 offer/ICE 暂存、确认后 accept/answer 和真实 WebRTC 画面链路。Windows 生产路径已改为 MyGo 应用内确认模态框，不再阻塞在 `MessageBoxTimeoutW`；本机审批文件现在携带鼠标、键盘、剪贴板、文件、系统声音和麦克风授权，由 Agent 在通道层执行。Linux zenity、macOS osascript 的逐平台人工验收仍需补。

### 文件剪贴板与双向传输验证（2026-11-29）

- Windows `CF_HDROP` 文件剪贴板完成真实写读回环：两个临时文件写入系统剪贴板后，通过 `DragQueryFileW` 读取并恢复原剪贴板。
- 审批窗口已将文本/图片剪贴板与文件剪贴板拆成独立权限，文件传输文案明确为双向。
- 文件剪贴板改为最新批次优先，新复制会取消上一批；接收端会回传完成/错误状态，会话结束清理未完成 `.part` 文件。
- 文件传输批次单测覆盖多文件 manifest、批量索引、分块、SHA-256 和接收端组批。
- 控制端与被控端的 `files` 通道都已绑定接收器；控制端工具栏和被控端受控提示条都能主动发送文件，控制端会向 Agent 回传接收状态或错误。
- 尚未完成两台真机间“复制文件 → 另一端资源管理器粘贴”的人工端到端验收；当前证据是 Windows 系统剪贴板实测、传输批次单测和全仓库测试。

### 单客户端托管 Agent 验收（2026-11-29）

使用本地临时控制面和临时账号，只启动 `build/windows-amd64/DeskPeer.exe` 验证：

- 客户端自动恢复登录，静默注册 controller 和本机 `target` 设备。
- 客户端自动拉起同目录的 `deskpeer-agent.exe`，Agent 日志显示 `session=true`、`agent online`。
- 本机卡片显示“已就绪”，分享卡生成 9 位远控码。
- 退出登录后，托管 Agent 进程数从 1 变为 0。
- 强制杀死客户端进程后，父进程看门狗在 5 秒内回收托管 Agent。
- 本轮未执行真实跨账号双机画面验收。

### 匿名分享验收（2026-11-29）

- 生产控制面曾因旧版本拒绝 `role` 字段导致托管 Agent 登录后反复退出；更新 ONIE 服务端后已恢复。
- 开发客户端退出账号后，托管 Agent 以 `DESKPEER_SHARE_ONLY=1` 启动，日志出现 `starting share agent`、`share target ready`、`share target online`。
- “本机”页生成 9 位远控码，没有再卡在“准备本机远控分享”。
- 使用该远控码调用 `POST /api/v1/guest/join` 成功，返回临时 target、访客设备 ID 和访客令牌。
- 尚未执行匿名分享的跨机真实画面/输入会话验收。

## 3. P2P 验收

结果摘要：

```text
ice local=srflx remote=host
screen frame 2560x1440 jpeg=129816 bytes
screen_frames=46 screen_bytes=5615748
audio_packets=473 audio_bytes=919512
mic_packets=10 mic_bytes=19440
file transfer verified 840000 bytes
input cursor moved (989,389) -> (341,191), restored
clipboard text+PNG verified
```

通过项：

- 浏览器外的 MyGo 会话窗口构建通过。
- 屏幕通道使用 unordered DataChannel，并设 2 秒重传上限；relay 模式自动缩放到 1280×720、降低质量与帧率，避免大 JPEG 分片阻塞音频/控制。
- 鼠标通过 SendInput 注入并恢复原位。
- 剪贴板文本写入远端后被本机读取验证。
- 文件经过分块、`.part`、SHA-256 和目录边界校验后落盘。
- 系统声音和麦克风分别走独立 DataChannel。

### 视频档位与刷新率验收（2026-11-28）

本轮新增目标帧率和分辨率档位后，使用新编译的 Windows Agent、控制端探针和真实 ONIE 控制面复测。测试机显示器上报 `2560×1440 @ 240Hz`。

默认档位（探针不发送 `video.settings`）：

```text
monitor id=0 name="Display 1" size=2560x1440 refresh=240Hz primary=true
video settings fps=240 width=2560 height=1440 refresh_hz=240
first screen frame 2560x1440 header=2560x1440 seq=1
probe result screen_frames=156 screen_bytes=13402040 measured_fps=10.4
```

显式 `--fps 60 --width 1280 --height 720`：

```text
requested video fps=60 size=1280x720
first screen frame 1280x720 header=1280x720 seq=1
probe result screen_frames=125 screen_bytes=3376500 measured_fps=12.6 last_screen=1280x720
```

强制 TURN（`--force-turn`）：

```text
ice local=udp4 relay 23.132.252.108:59236 remote=udp4 relay 23.132.252.108:50837
first screen frame 1280x720 header=1280x720 seq=1 bytes=24601
probe result screen_frames=4 screen_bytes=98404 measured_fps=0.3 last_screen=1280x720
```

Agent 日志同时记录：

```text
peer state=connected
selected transport relay=true
video settings fps=240 width=2560 height=1440 refresh_hz=240
relay frame size capped width=1280 height=720 requested_width=2560 requested_height=1440
```

结论：

- 默认档位会选择不超过刷新率的最高选项；本机 240Hz 实测为 240，分辨率默认为原生 2560×1440。
- 显式 60fps + 1280×720 的控制消息生效，最后收到的画面为 1280×720。
- TURN 下不再发送 2560×1440 大帧，强制中继首帧即为 1280×720。
- 该段记录的是 2026-11-28 的 JPEG 路径；2026-11-29 已切换 H.264 RTP（见上节），这里的 10.4/12.6fps 仅作为 JPEG fallback 的历史上限，不代表新主链路。
- 期间发现 Agent 连续注册两个 `OnConnectionStateChange`，后注册的回调覆盖了中继检测回调，导致 `relayTransport` 永远为 false；已合并为单一回调，并由本次强制 TURN 日志验证。

### H.264 RTP 本机闭环（2026-11-29）

Windows 屏幕主链路已切换为：

```text
gdigrab 1920x1080@60
  -> FFmpeg h264_mf（Media Foundation 硬件编码，Constrained Baseline）
  -> Annex-B access unit -> H.264 RTP（MTU 1200，1 秒关键帧）
  -> 控制端 FFmpeg 解码 -> Y4M/I420 -> ui.Bitmap.UpdateYUV
```

本机实测：

```text
bundle: ffmpeg-n8.1.3-1004-g8524289d26-win64-lgpl-shared-8.1.zip
sha256: 2e38ba854a985c50a7aa75ddff5a7390fb5eadb541854a5e70636eccfdbfdcd3
runtime: 168,219,110 bytes（ffmpeg.exe + 必要 DLL + LGPL 许可证）
profile: Constrained Baseline, level 4.2（1080p60）/ level 5.1（1440p60）
desktop 1080p60 capture: 120 frames / 2 s
desktop 1440p60 capture: 300 frames / 5 s，约 5.26 s wall time
testsrc2 1080p60 encode: 120 frames / 2 s，约 1.43 s wall time
access units: 120 -> 3,938 RTP packets -> 4,634,089 bytes rebuilt -> ffprobe 120 frames
decode 1080p60: 120 frames，约 0.165 s，12.2x realtime
decode 1440p60: 300 frames，24.4x realtime
decode + Y4M output 1440p60: 120 frames，约 0.30 s
Y4M header: YUV4MPEG2 W1920 H1080 F60:1 C420mpeg2
production decoder args over stdin: exit 0（仅提示 probesize 太小无法估算帧率）
```

验证范围：

- 真实采集、`h264_mf` 硬件编码、RTP packetizer、Pion loopback、H.264 depacketizer、FFmpeg 解码和 Y4M 解析均通过。
- SDP 不再声明 `42e01f`；1080p60 使用 `42e02a`，更高分辨率按宏块率选择 Level 5.x。
- `UpdateYUV` 的 YUV 平面保留到下一次更新；视频队列只保留最新帧，编码器重启后的新 Y4M 尺寸也可继续解码。
- 新增纯逻辑测试覆盖 RTP 乱序/序号回绕、H.264 关键帧门控、Y4M 尺寸上限、RTCP 码率缩放和受限 stderr 缓冲；ICE trickle/候选缓冲的构建路径已通过。
- **未完成**：两台真实 Windows 设备之间的 P2P/TURN 1080p60 首帧时间、持续帧率、文字清晰度、输入延迟、丢包恢复和长时间稳定性。

### 最小 FFmpeg 运行时验证（2026-11-29）

- 使用与之前相同的 FFmpeg 8.1 源码提交 `8524289d26289716f667e3386378a02c69272332` 重新构建按需裁剪的 LGPL-2.1-or-later shared runtime。
- 运行时包含 `ffmpeg.exe`、`avcodec`、`avfilter`、`avformat`、`avutil`、`avdevice`、`swscale`、`swresample` 和 `libwinpthread`，共 9 个文件、6,538,942 字节（6.24 MiB）；压缩归档 2,458,266 字节（2.34 MiB）。
- 只启用 `gdigrab`、`h264_mf`、H.264 decoder/parser、raw H.264、`yuv4mpegpipe`/`wrapped_avframe`、`scale`/`format`、`h264_mp4toannexb`、pipe 和 file protocol。
- 真实 Windows 链路 `gdigrab -> h264_mf -> pipe -> H.264 decoder -> yuv4mpegpipe` 编解码通过；最小运行时和完整 FFmpeg 对同一 H.264 采集输出的 Y4M SHA-256 均为 `7275ab790e769c130ef5f616fa81800c4858090156da3d0887a9f42c3f483cdc`。
- 使用该媒体包完成一次测试构建：安装器 13,194,180 字节（12.58 MiB），完整更新归档 17,419,334 字节（16.61 MiB）；同一代码的完整 FFmpeg 安装器为 60.70 MiB、更新归档为 82.73 MiB。
- 该测试构建使用 `0.0.8` 作为版本号，仅用于体积与功能验证；`0.0.9` 正式版已采用相同媒体包并发布。已发布的 0.0.8 安装器仍包含完整 FFmpeg。
- **未完成**：双机会话必须确认日志或 `video.status.transport` 为 `video-h264`，不能只凭画面出现判断；真实双机 1080p60 的帧率、延迟、丢包恢复和长时间稳定性仍待复测。

## 4. 强制 TURN 验收

> 以下为视频档位改动前的早期记录；新版强制 TURN 首帧已限制为 1280×720，结果见上一节。

通过 `DESKPEER_FORCE_TURN=1` 强制双方 relay-only；本机 DNS 被代理 Fake-IP 污染时使用 `DESKPEER_TURN_IP=23.132.252.108` 做诊断覆盖。

结果摘要：

```text
answer candidate lines 6
ice local=relay remote=relay
screen frame 2560x1440 jpeg=112817 bytes
screen_frames=5 screen_bytes=561983
audio_packets=273 audio_bytes=530712
mic_packets=2 mic_bytes=3888
file transfer verified 840000 bytes
input cursor moved (989,389) -> (341,191), restored
clipboard text+PNG verified
```

TURN 下画面帧率明显低于 P2P。文件传输期间 Agent 将画面降到 1 fps、质量降到 40，并限制 screen 缓冲，避免可靠画面帧饿死文件通道。

### TURN 长会话与信令韧性（最终 Agent）

2026-11-28 23:03:07 至 23:14:29，使用最终 Agent 完成 682.6 秒强制 TURN 会话，并在线重启了一次控制面：

- ICE 选中 `relay ↔ relay`，TURN 用户名默认有效期改为 12 小时；旧的 10 分钟值会在第 10 分钟刷新 allocation 时收到 401，已修正。
- 控制面 WebSocket 中断时，探针记录 `signal disconnected; keeping media session`，未结束已建立的媒体；Agent 约 4 秒后重连信令。
- 最终结果：`screen_frames=33`、`screen_bytes=2832534`、`audio_packets=1080`、`audio_bytes=2099520`、`control=1`。
- 12 次分钟采样全部 `Running`，Agent PID 35132 / SessionId 3 始终未变；Agent 内存 19.3–86.7 MB，探针 16.5–26.9 MB。
- 结束时无人值守关闭、临时凭据与身份删除、探针设备删除，设备表恢复为 3 条。
- relay 模式目标为 1280×720、约 2.5 fps；当前 ONIE 中继链路实测吞吐仍明显低于 P2P，33 帧/11.4 分钟，属于可用的低带宽兜底而非高清串流。

## 5. 音频底层验收

本机 WASAPI 混音格式为 48 kHz、双声道、32 位 IEEE float。转换到 PCM16 后：

- 系统回环：193 包，370,560 字节，峰值 32,761。
- 麦克风：139 包，266,880 字节，峰值 1,214。
- WinMM 播放器：无错误。
- 独立 WASAPI 探针与应用内 DataChannel 验收均通过。

当前使用 PCM16 over DataChannel，不依赖 libopus DLL。Opus/RTP、AEC/NS/AGC 属于后续目标。

## 6. 构建与测试

2026-11-29 本轮 H.264 RTP 改造复跑：

```text
go test -count=1 ./...
go vet ./...
go tool mygo vet
CGO_ENABLED=1 CC=C:\msys64\ucrt64\bin\gcc.exe go test -race -count=1 ./internal/session ./internal/videostream ./internal/protocol ./cmd/deskpeer-agent ./cmd/deskpeer
go run ./cmd/deskpeer-mediaprep
CGO_ENABLED=1 CC=C:\msys64\ucrt64\bin\gcc.exe go tool mygo build -skip-installer
CGO_ENABLED=1 CC=C:\msys64\ucrt64\bin\gcc.exe go tool mygo build
```

此前已通过并保留：

```text
DESKPEER_INPUT_E2E=1 go test -count=1 -run TestWindowsInputInjectionE2E -v ./internal/input
DESKPEER_CAPTURE_E2E=1 go test -count=1 -run TestCaptureCurrentMonitorE2E -v ./internal/capture
DESKPEER_CONSENT_E2E=1 go test -count=1 -run TestWindowsConsentDialogClick -v ./internal/consent
CGO_ENABLED=0 GOOS=linux  GOARCH=amd64 go build ./cmd/deskpeer-agent
CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build ./cmd/deskpeer-agent
CGO_ENABLED=0 GOOS=linux  GOARCH=amd64 go build ./cmd/deskpeer-server
```

本轮 `0.0.7` 签名 `mygo build` 已确认 `build/windows-amd64/` 同时包含 `deskpeer-agent.exe`、`ffmpeg/` 和 `deskpeer-setup-0.0.7-amd64.exe`。FFmpeg 运行文件合计 168,219,110 字节，包含 `ffmpeg.exe`、7 个 DLL、`LICENSE.txt` 和 `SOURCE.txt`；NSIS 安装器为 63,588,044 字节（约 60.6 MiB）。完整更新归档为 86,662,406 字节，`update-windows-amd64.json` 中的 Ed25519 签名已用内置公钥验证为 `VALID`，归档内包含 `ffmpeg/ffmpeg.exe`、`LICENSE.txt` 和 `SOURCE.txt`。

Windows 自启注册表闭环已实测：`deskpeer-agent autostart install --config <tmp>` → `status` 返回带引号的启动命令 → `uninstall` → `status` 返回未安装。测试值已清理。

Windows 服务预检已实测：`deskpeer-service check --agent <exe> --config <tmp>` 输出 `check OK` 和最终 Agent 命令；`deploy/agent/verify-service.ps1 -CheckOnly` 也已通过。Agent `log_file` 已用不可达控制面做端到端验证，日志写入 `starting agent` 和 `login failed`。

macOS 真机后端必须在 macOS + CGO 环境构建；本 Windows 环境只验证了 `CGO_ENABLED=0` 的构建骨架，不能视为 macOS 真机通过。

Linux 平台纯逻辑测试已把交叉编译的 `input`、`audio`、`clipboard`、`capture` 测试二进制复制到远程 Linux 服务器（Ubuntu 26.04）执行，全部通过；其中 `TestCaptureWaylandUsesGrim`、Wayland 显示器回退和跨屏坐标映射测试通过。`capture` 的真实桌面 E2E 因服务器无图形会话按预期跳过。

本轮完整签名 `mygo build` 产物：

- `build/windows-amd64/DeskPeer.exe`
- `build/windows-amd64/deskpeer-agent.exe`
- `build/windows-amd64/deskpeer-setup-0.0.7-amd64.exe`（63,588,044 字节）
- `build/windows-amd64/deskpeer-0.0.7-windows-amd64.tar.gz`（86,662,406 字节，签名有效）
- `build/windows-amd64/update-windows-amd64.json`（1,750 字节，无 delta）
- `build/windows-amd64/install.ps1`
- `build/windows-amd64/ffmpeg/ffmpeg.exe`
- `build/windows-amd64/ffmpeg/*.dll`
- `build/windows-amd64/ffmpeg/LICENSE.txt`
- `build/windows-amd64/ffmpeg/SOURCE.txt`
- `build/SHA256SUMS`

安装器、完整更新归档和更新清单均已生成；更新归档签名已验证，安装器和归档都包含 FFmpeg 运行时。

### Windows 服务助手验收

2026-11-28 20:55 管理员安装验证：

- `DeskPeerService`：Running、Automatic、LocalSystem。
- 服务命令行：`"C:\Program Files\DeskPeer\deskpeer-service.exe" run --agent "C:\Program Files\DeskPeer\deskpeer-agent.exe" --config C:\Users\yangguofeng\AppData\Roaming\DeskPeer\agent.json`。
- Agent：`C:\Program Files\DeskPeer\deskpeer-agent.exe`，PID 14652，SessionId 3；`query session` 显示 console session 3 Active。
- Agent 日志：`signed in`、`device ready`、`agent online`。
- 杀 Agent：新 PID 32808，SessionId 3；服务日志记录 `agent exited; restarting`。
- 停止/启动服务：Agent 被结束并重新拉起，PID 14652，SessionId 3。
- HKCU Run `DeskPeer Agent` 已清空。
- 未覆盖：登录界面、锁屏、UAC 安全桌面；开机后无用户登录时不会启动 Agent。

## 7. 能力矩阵

| 能力 | 状态 | 证据 |
|---|---|---|
| 账号/设备 | 已实现并实测 | 登录、设备注册、会话目标设备 |
| 单客户端托管 Agent | 已实现并本地 E2E | 不登录也以匿名 share target 生成远控码；登录后另注册账号 target；杀客户端后 5 秒内回收 |
| 无人值守 | 6 位 PIN 已实现；单测通过 | PIN 的广州控制面端到端复测待补；旧的密码长度版本已实测正确、错误和关闭状态 |
| P2P 优先 | 已实现；trickle ICE 改造构建通过 | 旧版实测 `srflx ↔ host`；现在 SDP 不再等待完整候选收集，早到 ICE 会缓存，双机首帧/重连复测待补 |
| TURN 兜底 | 已实现并实测 | `relay ↔ relay`；11.4 分钟纯中继会话，跨过 10 分钟 TURN 凭据刷新点并经受控制面重启 |
| 屏幕 | VP9/VP8 RTP 本机闭环通过；双机待验收 | 默认 VP9，VP8 兼容回退，AV1 仅在双方能力支持且显式选择时启用；VP9/AV1 失败最多降 VP8，VP8 再失败停止并报错，不回退 JPEG；Windows/macOS 使用 libvpx 软件编码，最高 60fps、1080p 约 16Mbps，4K 先降到 1440p/30；RTP 30ms 重排、PLI、RTCP 自适应码率、文件传输限码率和 Y4M 16MP 上限已实现；双机 P2P/TURN 1080p 帧率、清晰度、丢包恢复和延迟待复测 |
| 本机受控提示 | 已实现；状态通道单测通过 | 置顶浮条 + 主窗口告警 + 系统通知；机主本机断开经 0600 状态/命令文件发送 `session.end`；双机 UI 和断线路径待验收 |
| 鼠标 | 已实现并实测 | 绝对坐标注入并恢复 |
| 键盘 | 已实现并实测 | Unicode 文本 + VK + HID scan-code 写入原生 EDIT；IME 组字待补 |
| Attended 确认 | 状态机已自动 E2E；Windows 弹窗已自动点击 Yes/No | 自动批准下真实 P2P 画面通过；Windows MessageBox 两种返回值通过；默认拒绝、30 秒超时；offer/ICE 在同意前暂存 |
| 系统声音 | 已实现并实测 | WASAPI 回环 + DataChannel + PCM16 |
| 麦克风 | 已实现并实测 | 独立通道默认关闭、控制消息开启 |
| 剪贴板 | 部分实测 | 文本/图片与文件剪贴板已拆分授权；Windows `CF_HDROP` 写读通过；文件批次按大小和修改时间检测变化；跨机文件粘贴待双机验收 |
| 文件传输 | 部分实测 | 控制端→被控端 840 KB/SHA-256 基线通过；双向发送、接收状态回执、未完成文件清理和剪贴板批次单测通过，被控端→控制端双机待验收 |
| 多显示器 | 协议/列表/切换和跨显示器输入映射已实现，映射单测通过；Agent 已设 Per-Monitor V2 | 测试机仅 1 块物理屏，双屏/DPI 矩阵待真机复核 |
| macOS 后端 | 代码已实现，待 Mac 编译/真机 | ScreenCaptureKit/CGEvent/AVFoundation；需 CGO 和系统权限 |
| Linux 后端 | 代码已实现，待真机 | X11 XTEST、Wayland ydotool、Wayland grim/gnome-screenshot/spectacle 截图回退、显式多屏几何、wl-clipboard/xclip、parec/paplay |
| 断线重连 | 已实现并实测 | Agent EOF 后自动重连、刷新/重新登录；控制面重启不会结束已建立媒体 |
| 登录自启 | Windows HKCU Run 已实测；Linux systemd unit 和 macOS LaunchAgent 内容/交叉构建通过，真实登录待真机 | `deskpeer-agent autostart install`；Windows 写 HKCU Run，Linux 写 systemd user unit，macOS 写 LaunchAgent |
| Windows 服务助手 | 已管理员安装并实测 | `DeskPeerService` Automatic/LocalSystem；Agent SessionId=3 与控制台一致；杀进程自动重启；停启服务通过 |
| 应用内更新 | 签名更新引擎已实测；`0.0.9` 抽屉三状态实机预览通过，`0.0.8 → 0.0.9` 安装版升级待执行 | MyGo 签名更新引擎 + DeskPeer 原生右侧抽屉；后台检查、版本徽标、release notes、签名状态、下载进度/速度/剩余时间、取消下载、后台继续和重启安装；保留 Ed25519 归档校验 |

## 8. 尚未完成

- 会话窗口逐按钮人工回归仍未完成；控制端启动和登录页渲染已冒烟通过（`build/windows-amd64/DeskPeer.exe`，窗口标题 DeskPeer，显示 `signal.syngnat.top:8443`）。
- 受控端置顶浮条、系统通知、本机断开，以及新的 trickle ICE、发送节流和最新帧解码策略，仍需两台 Windows 真机做 UI、首帧、断线和网络抖动验收。
- 中文/日文等 IME 组字、死键和复杂组合键矩阵。
- 双物理显示器下的切换和 DPI/缩放矩阵；Agent 已显式设置 Per-Monitor V2，单屏采集/输入 E2E 通过，双屏硬件矩阵待复核。
- Windows 服务助手已管理员安装并实测：`DeskPeerService` Running/Automatic/LocalSystem，Agent SessionId=3 与控制台会话一致，Agent 重启和服务停启通过；UAC 安全桌面输入和未登录桌面仍未实现。登录后 HKCU Run 自启已实现但验收时已移除以避免双开。
- Attended（有人值守）本地确认弹窗：Windows MessageBox 已通过原生 Yes/No 自动点击；Linux zenity、macOS osascript 的真实桌面交互仍待逐平台人工验收。
- Windows/macOS VP9/VP8 RTP 本机编码/解码闭环已通过；两台真实设备的 P2P/TURN 1080p 首帧、持续帧率、清晰度、输入延迟和丢包恢复仍未完成。
- VP9 4:4:4 文字模式、Opus RTP、AEC/NS/AGC 仍是后续工作。JPEG 屏幕回退路径已删除；120/240fps 仍是请求档位，VP9/VP8 当前有效上限为 60fps。
- Linux/macOS 平台后端已实现代码：Linux 已交叉构建并在远程 Linux 服务器执行纯逻辑测试（含 Wayland grim 回退和裁剪测试）；macOS ScreenCaptureKit/CGEvent/AVFoundation FFmpeg 仍待 Mac 上 CGO 编译和真机验收。Linux Wayland ydotool、wl-clipboard/xclip、parec/paplay 的真实桌面行为也待真机。验收步骤见 [平台后端](platforms.md)。
- Authenticode 代码签名和 SmartScreen 体验尚未完成；NSIS 安装包可构建但未签名。应用更新包使用独立的 Ed25519 签名，不等于 Windows Authenticode。
- 长会话稳定性已完成 75.5 分钟 P2P 连续媒体（75 次采样全部正常、Agent PID 未变、29,712 帧、约 6.0 GB 画面、523,671 个音频包），以及 11.4 分钟纯 TURN + 控制面重启测试；未继续跑满 2 小时。断网恢复和 10 路 DeskPeer 全媒体 TURN 压测仍未完成（10 路 coturn allocation/双向小包已通过）。

## 9. 运维注意

- Cloudflare 只为 `syngnat.top` DNS-01 签发提供 DNS Edit Token，需在 2027-11-28 前轮换。
- TURN relay 会消耗各节点的月度流量，部署侧必须以 P2P 成功率作为主要指标。
- TURN 的 `turns:` 仍依赖域名证书，不能用 `DESKPEER_TURN_IP` 替换为 IP。

## 10. 发布与在线更新

- GitHub：`https://github.com/Syngnat/deskpeer`
- 发布页：`https://github.com/Syngnat/deskpeer/releases/tag/v0.0.15`（已发布，latest）。
- 初始版本：`0.0.1`；当前版本：`0.0.15`。
- Windows 安装器：`deskpeer-setup-0.0.15-amd64.exe`、`deskpeer-setup-0.0.15-arm64.exe`。
- 统一 Release 同时包含 Windows amd64/arm64 安装器与更新资产、macOS arm64/amd64 zip 与更新资产、两个 Android APK、可选 Server ZIP 和统一的 `SHA256SUMS`。
- `updates.deltas` 为 `0`，本版不发布 delta；旧客户端直接下载完整签名归档。
- 不再创建 Android/Server 独立 Release；旧 `android-v0.1.0`、`android-v0.1.1`、`server-v0.0.10` 的 Release 和标签已删除，远端只保留统一版本标签。
- 应用内更新：MyGo 签名更新引擎 + GitHub Releases + DeskPeer 原生右侧抽屉；后台检查、release notes、下载/安装/重启和签名校验。
- 更新归档的 Ed25519 签名已用内置公钥本地验证为 `VALID`；0.0.3 及更早版本的 delta 也通过签名验证。
- 签名私钥保存在仓库之外的 `%APPDATA%\DeskPeer\release\update-keys\mygo-update.key`，并已写入 GitHub secret `MYGO_UPDATER_PRIVATE_KEY`；不得提交到仓库。
- 后续发布流程见 [发布与在线更新](release.md)。
- 2026-11-29（旧版原生更新窗口的历史验收）：已安装的 `0.0.1` 点击 Check for updates，原生 Software Update 显示 `DeskPeer 0.0.2 is now available—you have 0.0.1` 及四条 release notes；点击 Install Update 后完成下载/安装/重启，版本显示 `Version 0.0.2`，安装文件 SHA-256 与本机构建一致；再次检查显示 `You’re up to date!`。
- 2026-11-29：`0.0.4` 已上传 5 个发布资产并发布为 latest；安装器、`update-windows-amd64.json`、`SHA256SUMS` 的公开下载均返回 HTTP 200，远端 `SHA256SUMS` 与本地构建一致，更新清单无 delta 且包含签名。`0.0.3` 到 `0.0.4` 的应用内安装升级尚未执行。
- 2026-11-29：`0.0.5` 已上传 5 个发布资产并发布为 latest；安装器、`update-windows-amd64.json`、`SHA256SUMS` 的公开下载均返回 HTTP 200，远端摘要与本地构建一致，更新清单无 delta 且包含签名。`0.0.4` 到 `0.0.5` 的应用内安装升级尚未执行。
- 2026-11-29：ONIE 已替换为支持 `role` 字段和匿名分享路由的新控制面，旧二进制备份在 `/usr/local/bin/deskpeer-server.prev`；`/healthz` 正常，`/api/v1/share/register` 路由已存在。
- 2026-11-29：`0.0.3` 已上传 10 个发布资产并发布为 latest；`0.0.2` 到 `0.0.3` 的应用内安装升级尚未执行。
- 2026-11-29：`0.0.6` 已上传 5 个发布资产并发布为 latest；tag `v0.0.6` 指向版本提交 `128a1c7`，安装器、`update-windows-amd64.json`、`SHA256SUMS` 的公开下载均返回 HTTP 200，远端摘要与本地构建一致，更新清单无 delta 且包含签名。`0.0.5` 到 `0.0.6` 的应用内安装升级和新安装器全新安装尚未执行。
- 2026-11-29：`0.0.7` 已上传 5 个发布资产并发布为 latest；tag `v0.0.7` 指向版本提交 `feb3fcd`。安装器 63,588,044 字节、完整更新归档 86,662,406 字节、更新清单 1,750 字节。5 个公开下载链接均返回 HTTP 200，远端 `update-windows-amd64.json` 与 `SHA256SUMS` 和本地逐字节一致；更新归档 Ed25519 签名验证为有效，归档内包含 `DeskPeer.exe`、Agent 和 `ffmpeg/`。`0.0.6` 到 `0.0.7` 的应用内安装升级仍待执行。
- 2026-11-29：`0.0.8` 已上传 5 个发布资产并发布为 latest；tag `v0.0.8` 指向版本提交 `227e446`。安装器 63,650,809 字节、完整更新归档 86,753,694 字节、更新清单 2,032 字节。5 个公开下载链接均返回 HTTP 200，GitHub Release 资产摘要与本地构建一致；完整更新归档 Ed25519 签名验证为有效。`0.0.7` 到 `0.0.8` 的应用内安装升级和双机文件粘贴/1080p60 媒体验收仍待执行。
- 2026-11-29：`0.0.9` 已发布为 latest；tag `v0.0.9` 指向版本提交 `f9472de`。安装器 12,165,446 字节（11.60 MiB），完整更新归档 15,967,207 字节（15.23 MiB），更新清单 918 字节。5 个公开下载链接均返回 HTTP 200 且下载大小与 Release 资产一致；安装器和更新归档 SHA-256 与本地构建一致，更新归档 Ed25519 签名验证为有效。内置最小 FFmpeg 运行时共 15 个文件、6,573,996 字节，`gdigrab`、`h264_mf` 和 `wrapped_avframe` 检查通过。`0.0.8 → 0.0.9` 的应用内安装升级仍待执行。
- 2026-11-30：`v0.0.10` 统一 Release 已发布为 latest；tag `v0.0.10` 指向 `a7ac12d`。Windows 安装器 12,174,103 字节、完整更新归档 15,974,918 字节、更新清单 677 字节；Android APK 64,632,313 字节、SHA-256 `bc6889977e6b8bde8e2eac544c0243735afc46824ea6b4c4294b05ad970bbd9d`；Server ZIP 5,251,566 字节、SHA-256 `33f179bd946e17c6efa7ef4009837d49ef13c94b3e20cbcc822460b779658e30`。`SHA256SUMS` 586 字节，覆盖 6 个上传资产；各公开下载链接均返回 HTTP 200，远端下载摘要与统一清单逐项一致。旧 Android/Server 独立 Release 与标签已删除。
- 2026-11-30：`v0.0.13` 统一 Release 已发布为 latest；tag `v0.0.13` 指向 `33e01bf`。Windows 安装器 12,292,450 字节（11.72 MiB）、完整更新归档 16,137,723 字节（15.39 MiB）、更新清单 1,100 字节；Android arm64 APK 28,742,401 字节、SHA-256 `d6dfcd56392ae5875ad086a96e239b058f02d8ade4051d727413efc8ba7f7a01`，universal APK 64,616,361 字节、SHA-256 `cc05a808be86539b0f40471aaa7395335e956c5b820e7a35ba624b3e90376896`；Server ZIP 5,160,959 字节、SHA-256 `638879cfccb1ab2971fabf8525b025e87ba79a1edfc233311abbfeaa70f01d4b`。`SHA256SUMS` 684 字节，覆盖 7 个上传资产；各公开下载均返回成功且 Range 响应为 HTTP 206。macOS 构建和签名校验通过并作为 Actions artifact 保留，仍不进入 Release。
- 2026-11-30：`v0.0.14` 补丁 Release 已发布为 latest；tag `v0.0.14` 指向 `2fd6d6e`。修复 Agent 在长连接持有过期 access token 时请求 ICE 返回 401 的 macOS 卡连接问题；Agent 现在会在 ICE 前刷新 token，并在 401 后强制刷新重试。Windows 编码器显式输出 Baseline profile，Android 在 H.264 首帧持续未渲染时请求 JPEG 兼容通道。安装器 12,457,169 字节（11.88 MiB）、完整更新归档 16,296,111 字节（15.54 MiB）、更新清单 941 字节；Android arm64 APK 28,759,681 字节、SHA-256 `d09d9e0783e441a43bb218bd69c1b3a1e6f20fcec61614c4d9d8ba69d0889d8c`，universal APK 64,633,641 字节、SHA-256 `5035e6da8327b63029c6fc7becbc99e84becd9c35afce27046e270f6224ea508`；Server ZIP 5,160,958 字节、SHA-256 `67abf0516eeb49cdfe927db3542da01d844b1c852fee342b9250c43274572776`。`SHA256SUMS` 684 字节，覆盖 7 个上传资产；各公开下载 Range 响应均为 HTTP 206。
- 2026-11-30：`v0.0.15` 统一 Release 已发布为 latest；tag `v0.0.15` 指向 `cabd9bd`，GitHub Actions run `46367232760` 的 verify、Windows、macOS、Android、Server、publish 全部成功。首次在同一 Release 发布 18 个资产：Windows x64/ARM64 安装器分别为 12,458,166 / 10,822,916 字节，完整更新归档 16,298,085 / 14,834,279 字节；macOS arm64/amd64 zip 分别为 12,516,848 / 14,026,278 字节，darwin 更新归档 12,731,194 / 14,175,370 字节；Android arm64/universal APK 28,763,665 / 64,637,625 字节；Server ZIP 5,160,955 字节。`SHA256SUMS` 1,636 字节覆盖全部上传资产，Windows ARM64 安装器和两份 macOS zip 的公网下载实测 HTTP 200。
- 2026-11-30：`v0.0.16` 统一 Release 已发布为 latest；tag `v0.0.16` 指向 `9b32090`，GitHub Actions run `46374210161` 的 verify、Windows、macOS、Android、Server、publish 全部成功。Windows x64/ARM64 安装器分别为 12,461,555 / 10,821,274 字节，完整更新归档 16,298,213 / 14,835,380 字节；macOS arm64/amd64 zip 分别为 12,518,701 / 14,028,315 字节，darwin 更新归档 12,733,650 / 14,177,372 字节；Android arm64/universal APK 28,763,849 / 64,637,809 字节；Server ZIP 5,160,957 字节。`SHA256SUMS` 1,636 字节。正式 macOS arm64 包解压校验主程序与 `DeskPeerAgent.app` 版本均为 `0.0.16`，两者 signed by `DeskPeer Self-Signed`，designated requirement 不是 CDHash-only。
- 2026-11-30：`v0.0.17` 已发布为 latest；tag `v0.0.17` 指向 `3ec4e28`，主 Release 和更新仓库 `Syngnat/deskpeer-updates` 均发布同版本。主 Release 14 个资产：Windows x64/ARM64 安装器 12,470,006 / 10,833,103 字节，macOS arm64/amd64 zip 12,554,571 / 14,061,749 字节，Android arm64/universal APK 28,765,145 / 64,639,105 字节，Server ZIP 5,160,959 字节，另有安装脚本和 4 个迁移清单；主 Release 不包含任何 `.tar.gz`。更新仓库包含 4 个完整更新归档、4 个更新清单、安装脚本和 `SHA256SUMS`，清单 URL 均指向 `Syngnat/deskpeer-updates`。
- 2026-11-30：`v0.0.18` 已发布为 latest；tag `v0.0.18` 指向 `20c6145`，主 Release 和更新仓库均为同版本。主 Release 14 个资产、仍不包含 `.tar.gz`：Windows x64/ARM64 安装器 12,472,350 / 10,832,975 字节，macOS arm64/amd64 zip 12,554,527 / 14,061,775 字节，Android arm64/universal APK 28,765,149 / 64,639,109 字节，Server ZIP 5,160,954 字节；更新仓库包含 4 个完整归档、4 个清单、安装脚本和 `SHA256SUMS`。该版本转交 LaunchServices 前会清除旧终端生成的权限报告，避免继续显示 Tabby 的已授权状态。
- 2026-11-30：`v0.0.19` 已发布为 latest；tag `v0.0.19` 指向 `b1156aa`，GitHub Actions run `46431971912` 的 verify、windows、android、macos、server、publish 全部成功，主 Release 和更新仓库 `Syngnat/deskpeer-updates` 均为同版本。主 Release 14 个资产、不包含任何 `.tar.gz`：Windows x64/ARM64 安装器 13,464,134 / 11,818,189 字节，macOS arm64/amd64 zip 12,610,552 / 14,125,527 字节，Android arm64/universal APK 28,783,833 / 64,657,793 字节，Server ZIP 5,161,619 字节，另有 `install.ps1`、`install.sh`、`SHA256SUMS` 和 4 个迁移清单；6 个主要下载链接的 Range 请求均返回 HTTP 206。更新仓库包含 13 个资产：4 个完整更新归档（Windows x64/ARM64 17,645,638 / 16,173,555 字节，darwin arm64/amd64 12,826,275 / 14,276,502 字节）、2 个安装器、2 个安装脚本、`SHA256SUMS` 和 4 个清单；4 个清单的 `version` 均为 `0.0.19`，URL 均指向更新仓库。该版本将屏幕主链路从 H.264 切换为 VP9，VP8 作为兼容回退，AV1 仅作显式实验选项，JPEG 保留为最后保护。
- 2026-12-01：`v0.0.22` 已发布为 latest；tag `v0.0.22` 指向 `b99b6bc`，GitHub Actions run `46572210243` 的 verify、windows、android、macos、server、publish 全部成功。主 Release 14 个资产、不包含 `.tar.gz`：Windows x64/ARM64 安装器 13,406,067 / 11,767,042 字节，macOS arm64/amd64 zip 14,907,025 / 16,842,589 字节，Android arm64/universal APK 28,786,625 / 64,660,585 字节，Server ZIP 5,162,146 字节，另有安装脚本、`SHA256SUMS` 和 4 个迁移清单。更新仓库 13 个资产：Windows x64/ARM64 归档 17,566,057 / 16,105,836 字节，darwin arm64/amd64 归档 15,262,876 / 17,049,648 字节，以及安装器、安装脚本、`SHA256SUMS` 和 4 个清单。该版本默认 P2P、TURN 手动选择，修复 Android VideoFrame 释放和 EGL 释放顺序，Windows 采集改用输出 `-r` 以适配最小 FFmpeg。
- 2026-11-30：新建公开更新仓库 `Syngnat/deskpeer-updates`，`mygo.json` 的 `updates.github` 指向该仓库；主 Release 只保留安装器、平台安装包、安装脚本和 4 个迁移用 `update-*.json`，大体积 `.tar.gz` 与更新 feed 的 `SHA256SUMS` 只进入更新仓库。旧客户端仍可从主 Release 的迁移清单跳转到更新仓库。
- 2026-11-30：已确认终端启动 dev App 的 TCC 串线根因：从 Tabby 执行 `go tool mygo dev` 时，DeskPeer 进程继承 `__CFBundleIdentifier=org.tabby` 和 `TERM_PROGRAM=Tabby`，macOS 把屏幕录制责任进程算成 Tabby；因此给 DeskPeer 授权无效，给 Tabby 授权反而显示已授权。现在终端启动的 App 会自动通过 LaunchServices `open -n` 重新拉起，旧进程退出；实测新进程 `__CFBundleIdentifier=top.syngnat.deskpeer`，不再继承终端 TCC。`make mac-dev-open` 也作为签名 App 权限验收入口。
- 2026-11-30：ONIE 已部署从当前源码重建的 Server 0.0.10，旧二进制备份为 `/usr/local/bin/deskpeer-server.prev-20261130004445`；`deskpeer-server` 为 active，`/healthz` 返回 200 且版本为 `0.0.10`，`/api/v1/devices` 现在返回 Windows 开发版 `online=true`。旧服务端缺少 `online` 字段是 Android 把已在线 Windows 显示为离线的原因。
- 2026-11-28：使用发布页安装器静默安装 0.0.1，并验证当时最新版本为 up to date。

## 11. Android 控制端 v1

2026-11-30 新增 `android/` Jetpack Compose 控制端，并在 Pixel 7 API 36 模拟器 + Windows 匿名分享 Agent 上完成本地端到端验收。

该节保留 v1 的 H.264 验收记录；当前代码已迁移到 VP9/VP8/AV1 多轨预协商，当前状态以第 1 节为准。

已完成的证据：

- `testDebugUnitTest`：协议 envelope（含必填 `v/id/ts`）、远控码光标映射、视口坐标、WebRTC stats、PIN 加解密和输入 JSON 测试通过。
- `lintDebug`、`assembleDebug`、`assembleRelease`：通过；`connectedDebugAndroidTest` 共 9 项，8 项通过，1 项是需要传入 `guestCode` 的可选端到端测试。
- Debug APK：`top.syngnat.deskpeer.dev`，版本名 `0.0.10-dev`。
- Release APK：使用仓库外自签名 keystore 生成 `dist/deskpeer-android-0.0.10-universal.apk`；版本名 `0.0.10`、versionCode 10，APK Signature Scheme v2 通过，文件 64,632,313 字节，SHA-256 为 `bc6889977e6b8bde8e2eac544c0243735afc46824ea6b4c4294b05ad970bbd9d`。
- Pixel 7 API 36：Welcome、服务器地址 Sheet、Home、远控码、连接方式、Settings 截图通过；首次启动崩溃、远控码光标映射和本地 HTTP 开发服务器均已实测修复。
- 匿名远控码端到端：`/api/v1/guest/join` 只请求一次；信令 WebSocket 建立；`session.request`/offer/ICE 均送达 Agent；有人值守请求自动批准；P2P 选中 `relay=false`；七个 DataChannel 全部 `OPEN`。
- 媒体与输入：Agent 启动 H.264 RTP 编码，Android HUD 实测 `60 fps · 1920×1080`、`P2P · 4–15 ms`；点击 Android HUD 左键后 Agent 收到 `mouse move/down/up (0.5, 0.5)`。
- 截图中的视频区域为黑色仍是 Android `SurfaceView` 不进入 `UiAutomation.takeScreenshot()` 的采集限制，不能据此判断实体机渲染是否正常。
- 语言跟随：Android 系统切换为 `zh-Hans` 时 Welcome 页面显示简体中文，切换为 `en-US` 时显示英文；`values-zh` 作为全部中文 locale 的兜底，`android:localeConfig` 声明英语和简体中文，会话状态与错误文本也已资源化。
- 同账号直连：服务端只放行同账号已登录设备的 `trusted` 请求，Guest/share 仍拒绝该模式；Agent 自动接受并使用默认 attended 权限，Android 连接页显示“直接控制”，并有 UI 行为测试覆盖“直接控制不携带 PIN”。`go test ./internal/server ./cmd/deskpeer-agent`、`go test ./...`、`go vet ./...` 通过。
- 应用内更新：正式 Android 包在设置页检查标签以 `v` 开头且包含 universal APK 的统一 Release，下载 APK 后校验 SHA-256、包名与当前签名，再通过 Android 系统安装器安装；开发版不执行更新。统一标签筛选代码已编译通过；Release 构建、APK 签名校验和 `0.1.1 → 0.0.10` 覆盖安装通过，下一次跨版本下载安装仍待后续版本验收。
- GitHub Release：`v0.0.10` 同时包含 Android APK 和 Server ZIP；APK 与 Server 的公网下载均返回 HTTP 200，远端摘要与统一 `SHA256SUMS` 一致，不再存在 `android-v*` 或 `server-v*` Release。
- Android 版本迁移：Pixel 7 API 36 模拟器已从已安装的 `0.1.1`（versionCode 2）执行覆盖安装，`adb install -r` 成功，包名保持 `top.syngnat.deskpeer`，安装后版本为 `0.0.10`、versionCode 10。

本轮修复的关键问题：

- REST `request()` 成功响应后缺少返回，导致同一请求被重复发送直到限流。
- `Envelope` 的默认字段被 `encodeDefaults=false` 省略，服务端拒绝所有协议消息。
- 远控码连接只入会、不启动 `SessionEngine`。
- OkHttp WebSocket URL 误写为 `ws/wss` scheme。
- 欢迎页无法在登录前修改自托管服务器地址；服务器保存与远控码连接之间存在登出竞态。
- 指针移动增加 60 Hz 合并，避免高采样率触摸刷爆输入 DataChannel。
- Android 实体机黑屏：硬件解码器使用 `SessionEngine` 的 EGL context，而 `SurfaceViewRenderer` 又创建了独立 `EglBase`，解码后的 OES 纹理不在同一个 EGL share group，导致有帧率统计但画面全黑。现已统一使用同一个 EGL context，并在断开后延迟到渲染器释放时再回收；`testDebugUnitTest` 和 `assembleDebug` 通过，实体机画面仍需复测。

已实现的 v1 范围：

- 账号登录、refresh token 轮换、隐藏 `controller` 设备注册、设备列表、在线状态和同账号 `trusted` 直连。
- 免登录远控码 `/ws/guest`；欢迎页可在登录前修改服务器地址。
- 同账号免确认直连、有人值守和 6 位无人值守 PIN；PIN 使用 Android 本地 X25519 + HKDF-SHA256 + AES-GCM。
- VP9/VP8/AV1 RTP 接收和 `SurfaceViewRenderer` 硬件优先解码；VP9/AV1 失败最多回退 VP8，VP8 失败显示明确错误。
- 直接触控/触控板、左/右键、滚轮、软键盘、快捷组合键、多显示器和画质切换。
- 横屏会话、前台服务、通知断开、安全区与深浅色资源跟随系统语言。

尚未完成：

- 实体 Android 手机的 1080p60 实际帧率、温度、Wi-Fi/TURN、切后台和长时间稳定性。
- 真实 Android 与 Windows 0.0.9/0.0.10 的跨版本会话矩阵。
- Android 剪贴板、文件传输、音频和 Android 被控端。
- Google Play/AAB 分发；v1 仅 APK。

## 12. macOS 真机实施（2026-11-30）

环境：macOS 27.0.1 / Apple M4 / arm64，显示器 4096×2304，系统 UI 2048×1152。

已验证：

- `CGO_ENABLED=1 go build ./...` 和 `go test ./...` 通过；Windows/Linux 的 `CGO_ENABLED=0` 客户端交叉构建仍通过。
- `go tool mygo build -skip-dmg -sign "GoNavi Dev Signing"` 生成 28.2 MiB 的 `DeskPeer.app`；`codesign --verify --deep --strict` 通过。
- `cmd/deskpeer-buildprep` 生成 `DeskPeerAgent.app` helper，包含固定 bundle ID `top.syngnat.deskpeer.agent`、`NSScreenCaptureUsageDescription`、`NSMicrophoneUsageDescription` 和 `com.apple.security.device.audio-input` entitlement；helper 由 MyGo 一并签名。
- ScreenCaptureKit 采集在已授权的进程上下文中成功，单帧 2048×1152；`doctor --json` 能报告权限、显示器、实际采集尺寸、黑帧检测和 FFmpeg 编码器状态。
- macOS 已新增与 Windows 对齐的 H.264 RTP 主链路：FFmpeg `avfoundation` 采集 `Capture screen <id>`，`h264_videotoolbox` 输出 Constrained Baseline H.264，复用现有 RTP packetizer、RTCP 码率反馈和 JPEG 回退；8 秒内没有首帧会自动回退。
- FFmpeg 9.1 已验证 `h264_videotoolbox`、`avfoundation` 和 `h264_videotoolbox` 编码输出；本机测试帧为 1280×720 Constrained Baseline，RTP/Android 跨机首帧仍待复测。
- CGEvent 输入注入 E2E 曾在已授权的空闲桌面通过；后续复测时用户正在移动鼠标，坐标校验被干扰，因此尚未形成稳定的自动化结论。
- 应用内新增“本机 → macOS 权限”卡片，读取 `~/Library/Application Support/DeskPeer/permission-status.json`，并提供请求授权、重新检查、打开对应系统设置页和“修改后需重启”的提示。
- 主 App 启动后会拉起 `Contents/Resources/DeskPeerAgent.app` 中的托管 Agent；日志确认 share target 与登录账号 Agent 都能注册并 online。

未完成 / 阻塞：

- 已确认 TCC 显示开启但仍拒绝的根因：macOS 对自签名 app/helper 可能只保存 CDHash；每次重建 CDHash 改变，旧开关就不再生效。项目按用户要求继续使用固定自签名证书，不使用 Apple Developer 认证；macOS 权限检查与请求改为直接运行和实际抓屏相同的托管 Agent，不再通过 LaunchServices 启动另一个进程。检查固定使用 `--input=false`，不会移动鼠标；实际抓屏结果优先于 TCC 预检，授权成功后自动重新加载托管 Agent，`doctor --repair --request` 会无条件清理主程序与 Agent 的旧记录再重新申请。另修复 macOS 误选 `resources/windows-amd64/ffmpeg/ffmpeg.exe` 导致 H.264 启动失败、退回黑屏 JPEG 的跨平台路径错误。真实跨机会话仍需在完成一次复授权后复测。
- 已确认 macOS 桌面控制端同账号连接仍发送 `attended`，导致 Windows Agent 等待本地确认；无人点击时控制器先打开黑屏会话窗口，约 35 秒后收到 `Remote approval timed out or is unavailable.`。桌面端现已与 Android/架构约定一致：已登录同账号设备发送服务端校验的 `trusted`，免登录远控码继续发送 `attended`，无人值守 PIN 仍发送 `unattended`。待用新版双端做真实 Mac→Windows 首帧验收。
- macOS Release CI 已增加独立架构的静态 minimal FFmpeg 构建和嵌入流程：运行时位于 `DeskPeerAgent.app/Contents/Resources/ffmpeg/`，随 App 一起签名，普通用户不再依赖 Homebrew。当前开发机是 Windows，流程本身仍需下一次 macOS CI 验证构建/签名，随后做真机首帧验收。系统声音仍需 BlackHole 等虚拟设备。
- macOS H.264 RTP 的 FFmpeg 编码参数和本机输出已验证，Android 端真实跨机首帧、持续帧率、TCC 授权后的采集、丢包回退和 P2P/TURN 双路径仍待复测。
- pbcopy/pbpaste 文本和 PNG、osascript 确认框、LaunchAgent 登录自启、真实文件传输、P2P/TURN 双路径、2 小时稳定性、Windows ARM64/macOS 双架构包真机验收和 Apple notarization 仍待验收；项目当前按要求使用自签名证书。

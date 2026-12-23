# iOS 控制端与 DeskPeerCore

## 职责与边界

- 负责：iOS 原生 SwiftUI 会话界面（Legacy / N4 / Minimal）、信令与 WebRTC 会话状态机、VideoToolbox/WebRTC 视频解码、Metal 视频渲染、触控/虚拟鼠标/输入法桥接、终端与文件管理、账号与本机偏好持久化。
- 不负责：服务端鉴权与路由、被控端采集编码与 OS 输入注入；这些由桌面 Agent 与服务端各自维护。

## 真源

- 会话状态机、WebRTC、DataChannel 与渲染接入：`ios/DeskPeerApp/Session/WebRTCSessionEngine.swift`
- 解码器工厂与硬件解码器：`ios/DeskPeerApp/Session/VideoToolboxDecoderFactory.swift`、`VideoToolboxHEVCDecoder.swift`
- 视频呈现：`ios/DeskPeerApp/Session/MetalVideoView.swift`、`ZoomableMetalVideoView.swift`、`SoftwareFrameUploader.swift`（软件帧上传队列）与 `DeskPeerCore/SoftwareFrameUploadRing.swift`（三缓冲槽状态机）
- 协议模型、编解码协商、解析与偏好/纯逻辑：`ios/DeskPeerCore/Sources/DeskPeerCore/`
- 会话 UI：Legacy `ios/DeskPeerApp/Views/`、N4 `ios/DeskPeerApp/UI/N4/`、Minimal `ios/DeskPeerApp/UI/Minimal/`

## 运行时路径

```text
iOS UI（SessionView / N4SessionView）
  -> WebRTCSessionEngine（信令、ICE、DataChannel、状态发布）
  -> RTCPeerConnection / RTP video tracks
  -> DeskPeerVideoDecoderFactory
       ├─ 硬件路径：VideoToolbox -> RTCCVPixelBuffer (NV12) -> CVMetalTextureCache 零拷贝
       └─ 软件路径（VP9/VP8 等）：WebRTC CPU decoder -> RTCI420Buffer
            -> renderFrame 记录最新帧序号并 submit 给 SoftwareFrameUploader
            -> 串行上传队列合并最新帧，toI420 + SoftwareFrameUploadRing（3 个 MTLTexture 槽）
            -> 主线程 draw(in:) 仅提交 Metal command buffer，槽位待 command buffer 完成后再复用
  -> 远端输入：system.action -> control DataChannel -> 被控端 PerformSystemAction
  -> 本地输入法：openSystemIme() -> SystemImeBridgeField -> input/text/key DataChannel
```

## 状态与不变量

- `DecoderMode.uiChoices` 为 `[.hardware, .software]`：硬件模式对具备真实 VideoToolbox 硬解的编码优先硬解并无缝回退软件解码；软件模式强制 WebRTC CPU 解码。实际解码实现通过 `decoderImplementation` 暴露给质量面板。
- `ZoomableMetalVideoView.draw(in:)` 只能在主线程做参数计算与 Metal 命令编码/呈现，禁止 `toI420()`、`MTLTexture.replace` 等整帧 CPU 拷贝。
- 软件帧上传槽的生命周期由 `SoftwareFrameUploader` + `SoftwareFrameUploadRing` 管理：一个槽发布为 active 后可持续服务缩放/平移重绘；被新帧替换或切换到 NV12 帧时 retired，必须等所有使用它的 `MTLCommandBuffer` 完成回调后才能复用；空闲槽等待使用 `NSCondition`（不使用会在活动槽未释放时析构崩溃的 `DispatchSemaphore`）。
- `frameSequence`/`latestPublishedSequence` 防止后台上传慢于新帧时旧软件帧覆盖新硬件/软件帧；硬件 NV12 帧按自身序号 `invalidate(through:)`，只作废序号不大于它的软件上传，不误伤并发到达的更新软件帧；暂停时清空待上传软件帧，暂停瞬间已激活的帧仍更新 `latestFrame` 以保持槽位一致但不调度绘制，恢复后重绘最近有效帧。
- `ZoomableMetalVideoView.isUserInteractionEnabled = false`，触控由 `TouchContainerView` 与外层 SwiftUI 浮层处理；因此主线程不得被视频拷贝阻塞。

## 失败语义

- VideoToolbox 配置/解码失败：按 `VideoToolboxErrorPolicy` 先请求关键帧或重建 session，连续失败后由 `DeskPeerFallbackVideoDecoder` 回退 WebRTC 软件解码；硬件与软件均失败时由会话首帧 watchdog 按协商顺序回退编码或报错。
- 软件帧上传：三槽全被在途 GPU 绘制占用时最多在 `NSCondition` 上等待 50 ms，超时丢弃当前帧并继续处理更新帧，不阻塞 WebRTC 解码回调或主线程；上传慢于帧率时仍按上传速率发布帧而非全部丢弃。
- 后台/暂停：清空待上传软件帧并暂停展示，恢复时重绘最近有效帧；不保留无限帧队列。
- 信令/ICE/DataChannel 断开：沿用 `WebRTCSessionEngine` 现有重连与错误态处理；输入法/按钮无响应不得靠重连或切编码掩盖主线程阻塞。

## 验证

```bash
cd ios/DeskPeerCore && swift test
swift run DeskPeerCoreVerify
go test -count=1 ./internal/repoguard
# macOS 上生成工程并校验无签名 IPA 构建
./ios/scripts/build-unsigned-ipa.sh
```

- 真机必须验证：iOS 控制 MacBook 锁屏时 VP9 1080p/2K 下点击「呼出密码框」立即触发宿主密码框与本地输入法；缩放/平移后无花屏或 GPU 竞争；切换 AV1/HEVC/VP8 正常；后台恢复后首帧恢复。

## 已知边界 / 未确认

- 当前未调用 iOS 26.2+ 的 `VTRegisterSupplementalVideoDecoderIfAvailable` 补充解码器注册；VP9 是否走 VideoToolbox 取决于系统 `VTIsHardwareDecodeSupported` 结果，否则走 WebRTC 软件解码并依赖本页软件帧三缓冲路径。
- 无真机或 Xcode 的环境只能跑 `DeskPeerCore` 单测与 repoguard，不能替代 iOS 真机高分辨率 VP9 交互验收。

# macOS 与 Linux 平台后端

状态：代码已实现；Linux 已通过交叉构建和 远程 Linux 纯逻辑测试。macOS 的 CGO 后端已在 Apple Silicon Mac 上编译，ScreenCaptureKit/AVFoundation 采集、CGEvent 输入和权限诊断已做本机验证；锁屏兼容抓帧已实现但尚未完成锁屏/解锁真机验收，真实跨机 P2P/TURN 会话仍在验收。Windows 仍是唯一完成完整真实端到端会话验收的平台。仓库 CI 会在 `macos-latest` 上以 CGO 编译 macOS 后端，并在 `ubuntu-latest` 上执行纯逻辑测试。

## Linux

### 屏幕

- X11：通过 `kbinani/screenshot` 的 Xinerama/X11 后端枚举显示器并截图。
- Wayland：优先 `grim`（wlroots 系）按选中显示器区域截图；没有 `grim` 时回退 `gnome-screenshot` 或 `spectacle` 全屏截图，再按显示器几何裁剪。上述工具都不可用时，`kbinani/screenshot` 仍会尝试 Screenshot portal，但可能每次授权，适合诊断而非持续采集。

```sh
sudo apt install grim
# 或
sudo apt install gnome-screenshot spectacle
```

- 多显示器输入：Agent 先把当前选中显示器的归一化坐标映射到虚拟桌面，再交给平台注入器。

### 输入

X11 默认使用 XTEST：

- 鼠标移动、左/右/中键、滚轮。
- HID 物理键码映射为 X11 keysym，普通按键不依赖 xdotool。
- Unicode 文本若无法由 ASCII 键位映射，则调用 `xdotool type`；需安装 `xdotool`。

Wayland 使用 `ydotool`：

```sh
sudo apt install ydotool
sudo systemctl enable --now ydotoold
# ydotoold 需要访问 /dev/uinput
```

也可以强制选择后端：

```sh
DESKPEER_LINUX_INPUT=x11      # X11 / XWayland
DESKPEER_LINUX_INPUT=ydotool  # Wayland
```

Wayland 下若无法从 XWayland/环境变量得到屏幕尺寸，显式设置：

```sh
DESKPEER_WAYLAND_SCREEN_WIDTH=2560
DESKPEER_WAYLAND_SCREEN_HEIGHT=1440
# 或显式多屏：x,y,w,h;x,y,w,h
DESKPEER_WAYLAND_MONITORS="0,0,2560,1440;2560,0,1920,1080"
```

### Attended 本地确认

- Windows：`MessageBoxTimeoutW`，默认 No，30 秒超时。
- Linux：`zenity --question`；安装：`sudo apt install zenity`。
- macOS：系统 `osascript` 对话框，默认 Reject，30 秒超时。
- `DESKPEER_AUTO_APPROVE_ATTENDED=1` 只用于 headless/CI；正常设备不要设置。

### 剪贴板

- Wayland：`wl-copy` / `wl-paste`，文本和 `image/png`。
- X11：`xclip`，文本和 `image/png`。

```sh
# Wayland
sudo apt install wl-clipboard
# X11
sudo apt install xclip
```

### 音频

使用 PulseAudio/PipeWire 兼容接口：

```sh
sudo apt install pulseaudio-utils   # parec, paplay, pactl
```

- 麦克风：默认 source。
- 系统声音：默认 sink 的 `.monitor` source。
- 播放：`paplay --raw --format=s16le --rate=48000 --channels=2`。

### 登录自启

`deskpeer-agent autostart install --config <path>` 写入 `~/.config/systemd/user/deskpeer-agent.service`，然后执行 `systemctl --user daemon-reload` 和 `enable --now`。需要可用的 systemd user session；无桌面的服务器需先登录用户会话。

## macOS

### 构建

macOS 平台真实后端需要 CGO、Xcode Command Line Tools 和 macOS 13+：

```sh
go run ./cmd/deskpeer-buildprep
go tool mygo build -skip-dmg -sign "DeskPeer Self-Signed"
# 或让 Makefile 选择 DeskPeer Self-Signed / GoNavi Dev Signing：
make mac-dev

# 热重载同样必须固定签名，否则每次重建都会重新申请 TCC 权限：
make mac-dev-open
```

Release 包会内置静态 minimal FFmpeg（含 AVFoundation 输入、libvpx VP8/VP9 编码和 IVF/Y4M）；普通用户不需要安装 Homebrew FFmpeg。本地开发若没有使用 `-macos-ffmpeg-root` 准备随包运行时，才需要：

```sh
brew install ffmpeg
```

macOS 桌面端已将受控端与主程序合并为单一 `DeskPeer.app`：`mygo.json` 在 `Info.plist` 中声明 `LSUIElement=true`（使 `DeskPeer --agent` 与 `doctor` 出生即 `UIElement`，永不以 `Foreground` 登记 LaunchServices、不触发 Dock 图标弹跳或 Recent Apps 重复图标），主程序 GUI 启动时由 MyGo 主动切到 `NSApplicationActivationPolicyRegular` 正常显示 Dock 图标与菜单栏；不再随桌面包生成嵌套的 `DeskPeerAgent.app`。`mygo.json` 直接为 `DeskPeer.app` 声明：

- `Contents/Info.plist`：固定 bundle ID `top.syngnat.deskpeer`、`LSUIElement=true`、`NSAppSleepDisabled=true` 与屏幕/麦克风用途说明。
- `Contents/MacOS/DeskPeer`：使用 CGO 构建的主程序与 ScreenCaptureKit/CGEvent 后端。
- `Contents/Resources/ffmpeg/ffmpeg`：由 `cmd/deskpeer-buildprep -macos-ffmpeg-root` 注入的静态 minimal FFmpeg；控制端与 `--agent` 共用同一运行时。
- 麦克风 entitlement：`packaging/macos/deskpeer.entitlements.plist`（`com.apple.security.device.audio-input`）。

最终单一 `DeskPeer.app` 由 MyGo 统一签名。`CGO_ENABLED=0 GOOS=darwin` 只用于无 Mac 环境的构建骨架/占位检查，不包含 CaptureKit/CGEvent 真实后端。

**开发签名很重要**：DeskPeer 的 macOS 包使用固定的自签名证书，不使用 Apple Developer 认证。`make mac-dev` / `make mac-dev-open` 会优先选择 `DeskPeer Self-Signed`，其次 `GoNavi Dev Signing`，并拒绝 ad-hoc 和 CDHash-only 的 app/helper 签名。`mygo dev` 现在会先执行 `deskpeer-devprep` 重建当前平台 Agent 并准备 Windows FFmpeg，并保持挂载在当前终端以支持持续日志和热重载；若从终端启动打包版（或显式传入 `DESKPEER_MAC_RELAUNCH=1`），App 仍会自动通过 LaunchServices 重新拉起一次。在终端启动时 macOS 会将 TCC 权限归属给终端，因此权限验收建议直接使用 `make mac-dev-open`。

需要注意：macOS 对未受 Apple 信任的自签名代码，TCC 仍可能把授权绑定到本次二进制的 CDHash。升级后系统设置里的开关可能看起来仍然打开，但实际检查会失败。这时在“本机 → macOS 权限”点一次“请求授权”，`doctor --repair --request` 会清理旧记录并重新申请。GitHub Actions 使用 Secret 中的固定自签名证书，保证签名证书本身不会每次变化。

另外，Agent 启动时只做权限状态预检，不再实际抓屏；实际抓屏只发生在你点击“请求授权/重新检查”或开始远程会话时，避免启动和热重载时无意义地触发 TCC。

### 权限

首次运行需在“系统设置 -> 隐私与安全性”授予：

- 屏幕录制：ScreenCaptureKit 连续流；锁屏时回退 `CGDisplayCreateImage`。
- 辅助功能：CGEvent 键鼠注入。
- 麦克风：麦克风采集。

DeskPeer 的“本机”页有 **macOS 权限** 卡片，显示 Screen Recording、Accessibility 和 Microphone 的当前状态，并提供“请求授权 / 重新检查 / 对应设置页”按钮。权限状态由 Agent 写入：

```text
~/Library/Application Support/DeskPeer/permission-status.json
```

抓屏和输入注入由主程序拉起的 `DeskPeer --agent` 子进程完成，与主程序共享同一个 bundle ID `top.syngnat.deskpeer`（不再拆分为 `DeskPeer` 与 `DeskPeer Agent` 两套 TCC 身份）。权限变化后，在“本机 → macOS 权限”点一次“重新检查”：应用会以 `DeskPeer --agent doctor` 重新检查并重新加载托管 Agent；正在进行的远程会话可能因此重新连接。若某一项已经显示打开、但实际抓屏或输入仍失败，点一次“请求授权”：它会无条件清理主程序（及历史残留 `top.syngnat.deskpeer.agent`）的旧 TCC 记录，再重新申请。

可独立运行诊断：

```sh
build/darwin-arm64/DeskPeer.app/Contents/MacOS/DeskPeer \
  --agent doctor --json --input=false --capture-file /tmp/deskpeer-capture.png
```

诊断会输出 bundle ID、权限、显示器数量、实际采集尺寸/是否黑屏和 FFmpeg 编码器检测。应用内检查固定使用 `--input=false`，不会移动鼠标；只有手动诊断并明确传入 `--input=true` 时才会移动并还原指针。`--request` 会请求权限；`--repair` 会清理主程序和 Agent 的旧 TCC 记录；`--write-status` 可指定报告路径。

### 声音

当前使用随包 FFmpeg 的 AVFoundation 后端。Release 用户的查找顺序优先主程序资源 `DeskPeer.app/Contents/Resources/ffmpeg/ffmpeg`（并保留历史嵌套路径与开发目录回退）；系统 `/opt/homebrew/bin/ffmpeg`、`/usr/local/bin/ffmpeg`、`/opt/local/bin/ffmpeg` 只作为本地开发或旧包兼容路径。macOS 屏幕主链路为 `avfoundation + libvpx-vp9/libvpx + VP9/VP8 RTP`；FFmpeg 缺失、VP9 编码失败或首帧超时时，自动降 VP8，VP8 再失败就停止视频并显示错误，不再回退 JPEG。AV1 仅在随包/系统 FFmpeg 提供编码器且控制端支持时作为实验选项。系统声音仍需 BlackHole 等虚拟设备，但不再要求用户另装 FFmpeg。

- 麦克风设备索引默认 `:0`，可用 `DESKPEER_DARWIN_MIC_INPUT` 覆盖。
- macOS 不允许普通进程直接采集系统混音；需安装 BlackHole 等虚拟音频设备，并把其 AVFoundation 设备索引写入：

```sh
DESKPEER_DARWIN_SYSTEM_AUDIO_INPUT=2
```

### 剪贴板

- 文本：系统自带 `pbcopy` / `pbpaste`。
- PNG：通过系统自带 `osascript` 写入/读取 `«class PNGf»`。

### 锁屏采集

- 默认 `ScreenCaptureKit` 连续流在 macOS 锁定/解锁时可能被系统失效。`DeskPeer.app` 的 `Info.plist` 声明 `NSAppSleepDisabled=true`，远程会话期间通过 `IOPMAssertion`（`PreventUserIdleDisplaySleep` + `PreventUserIdleSystemSleep`）与 `NSProcessInfo`（`NSActivityUserInitiated | NSActivityLatencyCritical`）防止锁屏 App Nap / 定时器合并 / 能效核限频，并在接入桌面会话时主动唤醒息屏显示器。
- Agent 每 250 ms 检查当前 Quartz 会话的 `CGSSessionScreenIsLocked`；锁屏态自动切到后台异步双缓冲 `CGDisplayCreateImage` 采集（按 30 fps 上限与固定帧率节拍调度新鲜帧；原生 VideoToolbox 路径标记为 polling capture，新鲜帧到达即编码、不补 60 fps 合成重复帧，仅在 250 ms 无新帧时发保活帧；FFmpeg 回退路径仍经 Accelerate `vImage` 转为 BT.709 `yuv420p` 并通过三缓冲异步管道按标称帧率补帧；永不阻塞读帧与锁屏轮询），解锁后重建 ScreenCaptureKit。同时经 `control` 通道按变更推送 `screen.lock_state`（锁屏/解锁），并支持 `system.action=reveal_password_prompt`（`WakeDisplay()` + 投递硬件 `Return` 键码 `36` 呼出触控 ID/密码锁屏输入框）。
- 该回退不安装 root LaunchDaemon，也不需要 Apple 的 `com.apple.developer.persistent-content-capture` entitlement；它仍使用同一套 Screen Recording TCC 授权。
- 强制旧路径可设置 `DESKPEER_CAPTURE_BACKEND=sck`（始终 ScreenCaptureKit）或 `DESKPEER_CAPTURE_BACKEND=avfoundation`。若锁屏兼容抓帧返回空图，会继续尝试 ScreenCaptureKit/AVFoundation 回退，并把失败留给现有首帧/瞬态恢复逻辑。

### 登录自启

`DeskPeer --agent autostart install --config <path>` 写入 `~/Library/LaunchAgents/top.syngnat.deskpeer.agent.plist`（带 `DESKPEER_LAUNCHD_AGENT=1`，启动旧版桌面自启项时会自动从 `DeskPeerAgent.app` 静默迁移至 `DeskPeer --agent`），通过 `launchctl bootstrap gui/$UID` 加载。当另一个 DeskPeer Agent 已持有实例锁（或会话已登出/永久失效）时，`launchd` 托管进程在触碰 AppKit 之前即探测锁并以退出码 `0` 退出，避免 `KeepAlive.SuccessfulExit=false` 触发 10 秒死循环；瞬态网络/运行时错误仍退出 `1` 由 `launchd` 自动拉起。Linux `systemd --user` 单元同理配置 `RestartPreventExitStatus=3 4`。

## 真机验收清单

- macOS：ScreenCaptureKit 画面、锁屏 `CGDisplayCreateImage` 兼容抓帧与解锁重建、CGEvent 鼠标/键盘/Unicode、三处隐私权限、麦克风和 BlackHole 系统声音、pbcopy/pbpaste PNG、固定开发签名后的 TCC 复授权、单一 `DeskPeer.app` 签名与麦克风 entitlement（`--agent` 不产生重复 Dock 图标）、真实跨机 P2P/TURN 会话。
- Linux X11：Xinerama 双屏、XTEST 鼠标/键盘、xclip 文本和 PNG、PulseAudio monitor 系统声音。
- Linux Wayland：grim 或 gnome-screenshot/spectacle 截图、ydotool/ydotoold 输入、wl-clipboard、显式屏幕尺寸。
- 两端均需补：断网重连、2 小时稳定性、真实文件传输和 P2P/TURN 双路径。

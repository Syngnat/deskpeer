# Android 手机控制端

状态：控制端代码、单元测试、lint、Debug APK、模拟器截图、本地签名 Release APK 已完成；HEVC/AV1/H.264/VP9/VP8 能力探测和多轨预协商已实现，默认使用 HEVC 编码与硬件解码（对端无 HEVC 时自动回落至 AV1/H.264/VP9/VP8；设置页固定保留硬件/软件两档，不可用项置灰并说明原因，不隐藏按钮）。尚未在实体 Android 手机上完成长时间弱网与温升稳定性验收。

## 能力范围

Android 客户端只作为控制端使用，用来控制运行 DeskPeer Agent 的 Windows 电脑：

- 账号登录、设备列表、同账号设备在线状态和免确认直连。
- 免登录 9 位远控码；目标电脑仍必须本地确认。
- 账号设备的 6 位无人值守 PIN；加密在手机本地完成，服务端无法读取 PIN。
- HEVC/AV1/H.264/VP9/VP8 RTP 解码显示（默认 HEVC，对端无 HEVC 时自动回落至 AV1/H.264/VP9/VP8，不可用编码保持置灰并提示原因）；硬件/软件两档由 `DecoderMode` 持久化（默认硬件解码，历史 `auto` 自动迁移至硬件解码；本机无硬解时硬件选项置灰并提示原因，不再隐藏按钮）。首帧 watchdog 只认 `SurfaceViewRenderer.onFirstFrameRendered()`，不再把“解码器产帧”误判为“屏幕已显示”。
- 直接触控和虚拟触控板双模式、左/右键、滚轮、软键盘、组合键、多显示器和 720p/1080p/原生画质切换。
- 前台会话服务、通知栏断开按钮、横屏沉浸会话。

v1 不支持：

- Android 被控端。
- 同账号免确认直连需要更新后的桌面 Agent；旧版 Agent 不支持 `trusted`，会拒绝该模式。
- 手机与电脑之间同步剪贴板。
- Android 文件传输。
- 音频播放或麦克风采集。
- Google Play 分发。

## 安装

Android 0.0.14 已发布，和 Windows 共用同一个 [`v0.0.14` Release](https://github.com/Syngnat/deskpeer/releases/tag/v0.0.14)。

- 推荐：[deskpeer-android-0.0.14-arm64-v8a.apk](https://github.com/Syngnat/deskpeer/releases/download/v0.0.14/deskpeer-android-0.0.14-arm64-v8a.apk)，约 27.43 MiB
- 兼容：[deskpeer-android-0.0.14-universal.apk](https://github.com/Syngnat/deskpeer/releases/download/v0.0.14/deskpeer-android-0.0.14-universal.apk)，约 61.64 MiB

```text
SHA-256 arm64-v8a: d09d9e0783e441a43bb218bd69c1b3a1e6f20fcec61614c4d9d8ba69d0889d8c
SHA-256 universal: 5035e6da8327b63029c6fc7becbc99e84becd9c35afce27046e270f6224ea508
```

> 0.0.10 起 Android 与桌面使用同一版本号和同一个 Release。曾安装 Android 0.1.x 的用户需要手动覆盖安装一次 0.0.10；之后的应用内更新会继续从统一的 `v*` Release 检查。

Android 8.0（API 26）或更新版本可用。界面跟随系统语言，当前提供英文和简体中文。APK 使用项目自签名证书，不走 Google Play，因此系统会要求允许浏览器或文件管理器“安装未知应用”。arm64 包只包含 `arm64-v8a` WebRTC 原生库；universal 包包含 `arm64-v8a`、`armeabi-v7a`、`x86_64` 和 `x86`。

首次启动不再立即请求通知权限；进入第一个远程会话时，Android 13+ 会询问通知权限，用于保持前台会话和提供通知栏断开入口。拒绝通知权限仍可控制电脑，但系统通知可能不可见。

## 使用

### 服务器地址

首次使用自托管控制面时，可在欢迎页右上角打开 **Server**，填写控制面地址并保存。未登录也能修改地址；切换服务器会清除旧服务器的登录状态。正式包的服务器地址必须使用 HTTPS，只有 Debug 包允许本地 `http://` 测试地址。

### 账号控制

1. 用现有 DeskPeer 账号登录。Android 会静默注册一个隐藏的 `controller` 设备，不需要手动“注册本机”。
2. 手机设备列表会显示同账号电脑及其在线状态。
3. 选择在线电脑并点击“直接控制”。同账号设备使用服务端校验的 `trusted` 会话，不再等待电脑端确认。
4. 如需兼容旧版 Agent 或使用无人值守场景，仍可输入目标电脑已开启的 6 位 PIN。
5. 会话默认横屏。顶部握柄可唤出控制栏，5 秒无操作自动隐藏。

### 应用内更新

正式包在“设置 → 应用更新”中检查 GitHub 上最新的统一 DeskPeer Release（`v<version>`）。发现新版本后可下载通用 APK，客户端会校验 SHA-256，并校验 APK 包名与当前应用签名；随后交回 Android 系统安装器。

Android 不允许普通应用静默覆盖自身。第一次安装更新时需要在系统设置中允许 DeskPeer 安装未知应用，之后每次更新仍需在系统安装界面确认。开发版 `top.syngnat.deskpeer.dev` 不执行应用内更新，避免覆盖开发包。

### 远控码

不登录也能进入“远控码”，输入电脑上显示的 9 位远控码。远控码只用于建立临时访客连接，目标电脑仍会弹窗确认；不能绕过无人值守 PIN。

### 会话手势

- 直接触控：单指点按/拖拽，双指轻点右键，双指上下滑动滚轮。
- 触控板：单指拖动移动远端鼠标，轻点左键，双指轻点右键，双指上下滑动滚轮。
- 键盘按钮发送已上屏的文本；拼音组合阶段不会发送到电脑。
- 画质默认 `1080p60`，可在会话控制栏切换 `720p`、`1080p`、原生分辨率和 30/60 帧。

## 本地构建

需要：

- JDK 21。
- Android SDK Platform 36。
- Build Tools 36.0.0。
- Platform Tools 和可选的真机/模拟器。

PowerShell：

```powershell
$env:ANDROID_HOME = 'C:\path\to\Android\Sdk'
$env:ANDROID_SDK_ROOT = $env:ANDROID_HOME

cd android
.\gradlew.bat testDebugUnitTest lintDebug assembleDebug
```

正式双包构建：

```powershell
.\gradlew.bat assembleRelease -PdeskpeerAbiSplits=true
```

输出：

```text
android/app/build/outputs/apk/release/app-arm64-v8a-release.apk
android/app/build/outputs/apk/release/app-universal-release.apk
```

macOS/Linux：

```sh
export ANDROID_HOME="$HOME/Android/Sdk"
export ANDROID_SDK_ROOT="$ANDROID_HOME"
cd android
./gradlew testDebugUnitTest lintDebug assembleDebug
```

正式双包构建：

```sh
./gradlew assembleRelease -PdeskpeerAbiSplits=true
```

Debug APK：

```text
android/app/build/outputs/apk/debug/app-debug.apk
```

Debug 包名是 `top.syngnat.deskpeer.dev`，版本名带 `-dev`，可与正式包并存。

Compose 截图测试在连接了模拟器或真机时运行：

```sh
cd android
./gradlew connectedDebugAndroidTest
```

测试会把 `welcome.png`、`server-settings.png`、`home.png`、`settings.png`、`guest-code.png`、`connection-sheet.png` 写入目标应用的 `files/screens/` 目录。
其中 `GuestSessionE2ETest` 是可选测试，不传参时会跳过。需要本地开发控制面运行在 `10.0.2.2:8080`、分享 Agent 已启动，并传入当前远控码：

```powershell
adb shell am instrument -w -r `
  -e class top.syngnat.deskpeer.ui.GuestSessionE2ETest `
  -e guestCode 123456789 `
  top.syngnat.deskpeer.dev.test/androidx.test.runner.AndroidJUnitRunner
```

该测试会从欢迎页写入本地服务器地址、加入远控码，并等待 `SessionEngine` 进入已连接状态后截图。

## Release 签名

Android 发布必须签名。签名密钥位于仓库之外，例如：

```text
%APPDATA%\DeskPeer\release\android\deskpeer-release.jks
%APPDATA%\DeskPeer\release\android\keystore.properties
```

本地 `android/keystore.properties` 与 keystore 已被 `.gitignore` 排除，不能提交。GitHub Actions 使用以下 secrets：

- `ANDROID_KEYSTORE_BASE64`
- `ANDROID_KEYSTORE_PASSWORD`
- `ANDROID_KEY_ALIAS`
- `ANDROID_KEY_PASSWORD`

Release 工作流：

- 文件：`.github/workflows/android-release.yml`
- 版本：与 Windows、Server 共用 `v<version>`，不再创建 `android-v*` 标签。
- 行为：读取 `android/app/build.gradle.kts` 的版本，构建签名 APK，验证 `versionCode`/`versionName` 后上传到已有的统一 Release。
- 资产：只新增或替换 `deskpeer-android-<version>-universal.apk`，并把 APK 条目合并进已有的统一 `SHA256SUMS`；不创建新 Release，也不修改 latest 状态。
- 版本号：每次发版同步更新 `versionName`，并确保 `versionCode` 严格递增。

## 架构

```text
Android (Jetpack Compose)
  ├── REST: 登录、刷新、设备、ICE、远控码加入
  ├── WebSocket: /ws 或 /ws/guest，协议 deskpeer.v1
  ├── WebRTC: VP9/VP8/AV1 RTP 视频 + control/input DataChannel
  ├── Android Keystore: refresh token、控制器 ID、Ed25519/X25519 身份
  └── Foreground Service: 会话期间保持网络和通知断开入口
```

- 控制器设备使用 Ed25519 + X25519 公钥 bundle 静默注册为 `role=controller`。
- 无人值守 PIN 使用目标设备 X25519 公钥，HKDF-SHA256 + AES-GCM，绑定 `sessionID:controllerID:targetID`。
- 屏幕视频只使用 RTP；不再创建 `screen` DataChannel，也不再解析 `DPS1` JPEG 帧。
- 输入事件沿用桌面端 `internal/input.Event` JSON，坐标按当前远端显示器归一化到 `0..1`。
- Android UI 使用 Jetpack Compose 和 `io.github.webrtc-sdk:android`，不使用 WebView 或 MyGo Android 视频插件。

## 已知限制

- 真实 Android 手机尚未接入本仓库的最终验收环境；模拟器已用于 UI、崩溃回归和 Compose 截图测试。
- 真机 1080p60 实际帧率、解码温度、Wi-Fi 丢包、切后台和长时间连接仍需在至少一台 Android 8.0+ 手机上完成。
- Android 端暂未实现音频兼容、剪贴板和文件传输。
- 手机横屏被系统分屏或多窗口限制时，布局会自动适配；Android 16 大屏设备可能忽略强制横屏请求。

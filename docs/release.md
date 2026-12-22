# 发布与在线更新

DeskPeer 的 Windows 客户端、macOS 客户端、Android 控制端和可选的自托管 Server 包共用一条版本线。用户安装资产发布到 `Syngnat/deskpeer` 的主 Release；应用内更新归档与清单发布到 `Syngnat/deskpeer-updates` 的更新 Release。

一个版本只对应一个标签，例如 `v0.0.11`。主 Release 和更新仓库使用同一个标签；不要创建 `android-v*` 或 `server-v*` 标签，也不要为单个平台另建 Release。这样 Windows、macOS、Android、Server 和自动更新资产的版本号与发布说明始终一致。

## 发布物边界

主 Release `Syngnat/deskpeer` 的 `v<version>` 保留用户安装资产：

| 资产 | 用途 |
| --- | --- |
| `deskpeer-setup-<version>-amd64.exe` | Windows 安装器，普通 Windows 用户只需要这个文件 |
| `deskpeer-setup-<version>-arm64.exe` | Windows ARM64 安装器，原生 ARM64 主程序与 Agent |
| `deskpeer-<version>-macos-arm64.dmg` | macOS 13+ Apple silicon 安装镜像（打开后将 `DeskPeer.app` 拖入 `Applications`） |
| `deskpeer-<version>-macos-amd64.dmg` | macOS 13+ Intel 安装镜像（打开后将 `DeskPeer.app` 拖入 `Applications`） |
| `deskpeer_<version>_amd64.deb` | Debian / Ubuntu Linux x64 安装包 |
| `deskpeer-<version>-1.x86_64.rpm` | Fedora / RHEL / openSUSE Linux x64 安装包 |
| `deskpeer-android-<version>-arm64-v8a.apk` | 64 位 ARM Android 推荐包，实体手机优先使用 |
| `deskpeer-android-<version>-universal.apk` | Android 通用兼容包，供模拟器、32 位 ARM 和旧设备使用 |
| `deskpeer-ios-<version>-unsigned.ipa` | iOS 未签名安装包（供 AltStore / SideStore / TrollStore 自签安装） |
| `deskpeer-server-<version>-linux-amd64.zip` | 可选的自托管控制面包，普通客户端用户不需要下载 |
| `SHA256SUMS` | 同一个 Release 内所有上传资产的统一 SHA-256 清单 |

`Syngnat/deskpeer-updates` 的 `v<version>` 保存应用内更新与脚本安装文件：

| 资产 | 用途 |
| --- | --- |
| `deskpeer-<version>-windows-amd64.tar.gz` | Windows x64 完整签名更新归档 |
| `deskpeer-<version>-windows-arm64.tar.gz` | Windows ARM64 完整签名更新归档 |
| `deskpeer-<version>-darwin-arm64.tar.gz` | macOS arm64 完整签名更新归档 |
| `deskpeer-<version>-darwin-amd64.tar.gz` | macOS amd64 完整签名更新归档 |
| `deskpeer-<version>-linux-amd64.tar.gz` | Linux x64 完整签名更新归档 |
| `deskpeer-agent-lite-<version>-linux-amd64.tar.gz` | Linux x64 独立 Agent / OpenWrt WoL 网关轻量签名更新归档（不含 FFmpeg，含 LuCI 资源） |
| `deskpeer-agent-lite-<version>-linux-arm64.tar.gz` | Linux ARM64 独立 Agent / OpenWrt WoL 网关轻量签名更新归档（不含 FFmpeg，含 LuCI 资源） |
| `deskpeer_<version>_amd64.deb` | Linux x64 更新包 |
| `deskpeer-<version>-1.x86_64.rpm` | Linux x64 更新包 |
| `update-windows-amd64.json` | Windows x64 更新清单 |
| `update-windows-arm64.json` | Windows ARM64 更新清单 |
| `update-darwin-arm64.json` | macOS arm64 更新清单 |
| `update-darwin-amd64.json` | macOS amd64 更新清单 |
| `update-linux-amd64.json` | Linux x64 更新清单 |
| `update-agent-linux-amd64.json` | Linux x64 独立 Agent / WoL 网关签名更新清单 |
| `update-agent-linux-arm64.json` | Linux ARM64 独立 Agent / WoL 网关签名更新清单 |
| `install.ps1`、`install.sh` | 更新仓库对应的一键安装/更新脚本 |
| `SHA256SUMS` | 更新 feed 的校验清单 |

早期版本从主 Release 迁往独立更新仓库 `Syngnat/deskpeer-updates` 的过渡期已经结束；自迁移完成并清理后，`update-*.json`、`install.ps1`、`install.sh` 与各平台 `.tar.gz` 更新归档仅发布在 `Syngnat/deskpeer-updates`，主 Release 不再上传这些更新文件。

macOS 包使用 GitHub Secret 中的固定自签名证书，不使用 Apple Developer 认证，也暂未 notarize。下载后首次启动可能需要到“系统设置 → 隐私与安全性”选择“仍要打开”。macOS 对未受 Apple 信任的自签名代码可能把 TCC 权限绑定到 CDHash；升级后若权限仍显示已开启但无法采集，在本机权限卡点击一次“请求授权”即可清理旧记录并重新授权。

macOS Release 不允许依赖用户的 Homebrew。CI 在两个原生架构 runner 上构建静态 minimal FFmpeg（libvpx VP8/VP9、AVFoundation、IVF/Y4M），把运行时直接放进 `resources/darwin-<arch>/ffmpeg/`（最终位于 `DeskPeer.app/Contents/Resources/ffmpeg/`），签名后再由 MyGo 打进主 App 和更新归档；不再生成嵌套的 `DeskPeerAgent.app`。

Windows ARM64 主程序和 Agent 是原生 AArch64；当前随包的 FFmpeg 仍是 x64 minimal runtime，在 Windows 11 ARM64 上通过 x64 模拟运行。如果模拟或 FFmpeg 启动失败，会停止 RTP 视频并显示明确错误，不再回退 JPEG。

`mygo.json` 将 `updates.github` 指向 `Syngnat/deskpeer-updates`，并把 `updates.deltas` 设为 `0`；后续版本不生成 delta，客户端直接下载完整签名归档。

不要再上传以下文件：

- `deskpeer-agent-<version>-windows-amd64.zip`：托管 Agent 已经内置在安装器中。
- `deskpeer-<version>-CHECKSUMS.txt`：与统一 `SHA256SUMS` 重复。
- 单独的平台 `SHA256SUMS`：统一清单由发布流程持续合并，不要用只包含一个 APK 的文件覆盖它。

GitHub 自动附加的 Source code 压缩包无法关闭；它们不是平台安装包，不需要写进统一校验清单。

## 版本同步

每次发布前同时更新以下位置：

1. `mygo.json` 的 `version`，例如从 `0.0.29` 改为 `0.0.30`。
2. `android/app/build.gradle.kts` 的 `versionName`，必须与 `mygo.json` 完全相同。
3. Android 的 `versionCode`，必须严格递增。当前 `0.0.30` 对应 `30`；不要为了对齐版本号而降低 versionCode。
4. `internal/server/server.go` 的 `Version`，健康检查和 `deskpeer-server version` 必须与统一版本一致。
5. `CHANGELOG.md` 增加完全匹配版本的二级标题，例如 `## 0.0.30`；该段会显示在 DeskPeer 右侧更新抽屉。
6. `README.md`、`README.zh-CN.md`、Android 文档和发布说明里的下载链接、APK 名称与 SHA-256。

平台不各自维护版本线。Android 不再使用 `0.1.x`，Server 不再使用独立的 `server-v*` 版本标签。

## 统一 GitHub Actions 发布

正式发布统一由 `.github/workflows/release.yml` 执行。Windows、macOS 或 Linux 开发机只负责触发和查看结果，不保存签名私钥，也不直接上传资产。

流水线按顺序完成：

1. 校验 `mygo.json`、Android、Server、`CHANGELOG.md` 的版本完全一致，确认目标 Release 尚不存在或仍是 draft，并把 `v<version>` 标签固定到本次构建 SHA，避免并发提交导致源码与资产不一致。
2. 在 `windows-latest` 上运行测试，准备 Windows amd64/arm64 Agent 资源；构建签名资产后，把更新归档、清单和 `install.ps1` 上传到 `Syngnat/deskpeer-updates`，再把用户安装器上传到主 Release。
3. 在 Ubuntu runner 上生成全平台 Server ZIP。
4. 独立 `macos-media` matrix 在 arm64/Intel runner 上分别构建静态 minimal FFmpeg，上传为 workflow artifact；`macos` 作业嵌入并签名 FFmpeg 与 macOS arm64/amd64 `.app`/`.dmg`，把更新归档、清单和 `install.sh` 上传到更新仓库，仅把 `.dmg` 安装镜像上传到主 Release。
5. 在 Ubuntu runner 上解码 GitHub Secret 中的 Android keystore，运行单元测试和 lint，同时构建 `arm64-v8a` 与 universal 两个签名 APK，并用 `apksigner`、`aapt2` 校验 ABI 和版本。
6. 主 Release 仅校验用户安装资产并拦截 `*.tar.gz` / `update-*.json` / `install.ps1` / `install.sh` 泄露，重新生成主 Release 的 `SHA256SUMS`；更新仓库单独校验全量更新归档、清单、安装脚本和 `SHA256SUMS`，确认清单 URL 指向更新仓库后再发布 latest。

### GitHub Actions Secrets

正式发布只从仓库 Secrets 读取以下材料：

| Secret | 用途 |
| --- | --- |
| `MYGO_UPDATER_PRIVATE_KEY` | 签名 Windows 更新归档和更新清单 |
| `UPDATES_REPO_TOKEN` | 对 `Syngnat/deskpeer-updates` 创建 Release、上传更新资产并发布 latest |
| `ANDROID_KEYSTORE_BASE64` | Android Release keystore 的 Base64 内容 |
| `ANDROID_KEYSTORE_PASSWORD` | Android keystore 密码 |
| `ANDROID_KEY_ALIAS` | Android Release key alias |
| `ANDROID_KEY_PASSWORD` | Android Release key 密码 |
| `MACOS_CERTIFICATE_BASE64` | macOS 固定自签名代码签名证书 P12 的 Base64 内容 |
| `MACOS_CERTIFICATE_PASSWORD` | 上述 P12 的密码 |

`MYGO_UPDATER_PRIVATE_KEY` 和 `UPDATES_REPO_TOKEN` 已配置在仓库中。Android 四个 Secret 只需从持有现有 Release keystore 的机器上传一次；上传后，Mac 和 Windows 都可以触发发布。

在 Windows 上执行一次：

```powershell
.\deploy\release\set-android-secrets.ps1
```

脚本从 `%APPDATA%\DeskPeer\release\android\` 读取现有 keystore 和属性文件，直接写入 GitHub Secrets，不生成新的本地副本，也不会输出密钥内容。如果文件不在默认位置，可以传入 `-KeystorePath` 和 `-PropertiesPath`。

### 触发发布

版本同步并推送到 `main` 后，在任意开发机执行：

```bash
gh workflow run release.yml --repo Syngnat/deskpeer
gh run watch --repo Syngnat/deskpeer
```

也可以从 GitHub 网页的 Actions 页面手动运行 `release`。

流水线失败后可以修复并再次运行。如果 `v<version>` draft 已存在，会复用该 draft 并覆盖同名资产；已正式发布的版本不会被覆盖。只有主 Release 安装资产、更新仓库 feed 和各自 `SHA256SUMS` 全部校验通过，工作流才会把两个 Release 发布为 latest。

Android 更新器只检查标签以 `v` 开头、且包含 `*-universal.apk` 的非草稿、非预发布 Release。`android-v*` 和 `server-v*` 不会被识别。

Android `0.1.x` 的旧更新器只查找 `android-v*`。这些独立标签删除后，旧安装必须手动覆盖安装一次 `0.0.10`；`0.0.10` 起的新更新器会读取统一的 `v*` Release。

Android 不允许普通应用静默覆盖自身。首次安装更新时需要在系统设置中允许 DeskPeer 安装未知应用，之后每次更新仍需在系统安装界面确认。开发版 `top.syngnat.deskpeer.dev` 不执行应用内更新。

本地 `go tool mygo build`、Android `assembleRelease` 等命令只用于开发和诊断，不应作为正式发布入口。

## 本地验收

- 关于/登录页显示当前版本，`Check for updates` 能打开右侧更新抽屉。
- 已发布最新版时显示 up to date。
- 发布一个补丁版本后，旧版能显示 release notes、下载并安装。
- 签名错误或文件被篡改时必须拒绝安装。
- 主 Release 中，Windows amd64/ARM64、macOS arm64/amd64、Linux `.deb`/`.rpm`、Android APK、iOS unsigned IPA、Server ZIP 位于同一个 Release；不再出现 `android-v*` 或 `server-v*` Release。
- 主 Release 不包含任何 `.tar.gz`、`update-*.json`、`install.ps1` 或 `install.sh`；更新归档、更新清单和安装脚本全部位于 `Syngnat/deskpeer-updates`。
- 主 Release 与更新仓库各自的 `SHA256SUMS` 都能与双方远端文件摘要一致。
- 新构建的 Windows 安装器应保持体积可控；确认 `resources/windows-amd64/ffmpeg` 来自仓库内的 libvpx 运行时，并确认 `ffmpeg -encoders` 包含 `libvpx-vp9`、`libvpx` 和 `wrapped_avframe`，`ffmpeg -muxers` 包含 `ivf`。不要再把完整 FFmpeg 运行时塞进安装包。
- 新构建的 macOS App 必须在 `DeskPeer.app/Contents/Resources/ffmpeg/ffmpeg` 内含对应架构的已签名 FFmpeg（且不含已退役的 `DeskPeerAgent.app`），`lipo -archs` 与 App 一致，并能列出 `libvpx-vp9`、`libvpx VP8`、AVFoundation、IVF 和 `yuv4mpegpipe`，同时 `DeskPeer --agent status --json` 返回 `darwin`。用户机器上不需要安装 Homebrew FFmpeg。

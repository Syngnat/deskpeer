<div align="center">
  <img src="resources/icon.png" alt="DeskPeer logo" width="88" />
  <h1>DeskPeer</h1>
  <p><strong>轻量原生、P2P 优先、可完全自托管的跨端远程桌面、远程 AI Agent 驾驶舱与 MCP 电脑自动化平台（零 WebView）</strong></p>
  <p>
    <a href="https://github.com/Syngnat/deskpeer/releases/latest">
      <img src="https://img.shields.io/github/v/release/Syngnat/deskpeer?style=flat-square&label=release&color=D97736" alt="Latest Release" />
    </a>
    <a href="https://github.com/Syngnat/deskpeer/actions/workflows/ci.yml">
      <img src="https://img.shields.io/github/actions/workflow/status/Syngnat/deskpeer/ci.yml?branch=main&style=flat-square&label=CI" alt="CI Status" />
    </a>
    <a href="LICENSE">
      <img src="https://img.shields.io/badge/license-MIT-blue.svg?style=flat-square" alt="MIT License" />
    </a>
    <a href="https://awesomemygo.dev/apps/deskpeer">
      <img src="https://awesomemygo.dev/badge.svg" alt="Listed on Awesome MyGo" height="20" />
    </a>
  </p>
  <p><a href="README.md">English</a> | <strong>简体中文</strong></p>
</div>

---

DeskPeer 覆盖 **Windows / macOS / Linux（桌面 & 纯 CLI 服务器）/ Android / iOS** 全平台：默认走 WebRTC P2P 直连（IPv6 优先 + 多出口对称 NAT 打洞），同时支持 **官方服开箱即用**、**官方信令 + 自建 STUN/TURN 中继** 与 **全套私有部署（有域名或纯公网 IP）** 三种模式。

## 3 种使用方式（按需选择）

| 模式 | 需要服务器吗？ | 适合场景 | 如何开始 |
|---|---|---|---|
| **① 开箱即用（官方节点）** | 不需要 | 个人日常远控、临时协助 | 直接下载客户端登录或用 9 位远控码连接 |
| **② 官方信令 + 自建 STUN/TURN** | 只需 1 台 VPS 跑 `coturn`（免域名、免证书） | 想要自己的高带宽中继（如 20M/200M/1G），但不想维护账号与信令服务 | [3 分钟仅部署 TURN 指南](docs/self-hosting.md#2-路线-a官方信令--只自建-stunturn推荐) |
| **③ 完全自部署（Signal + TURN）** | 1 台 VPS（支持 Docker 一键，有域名或纯公网 IP 均可） | 企业/团队/隐私极客，账号、设备与中继全部私有化 | [Docker Compose 一键部署](docs/self-hosting.md#3-路线-b完整自建-signal--stunturn-docker-一键) |

---

## 核心特性

### 1. 全端原生 UI（零 WebView）
- **桌面端**（Go + [MyGo](https://github.com/egoist/mygo)）、**Android**（Jetpack Compose + WebRTC）、**iOS**（SwiftUI + WebRTC + Metal）共享 `ui-spec` N4 瓷感（Ceramic）设计规范并保留旧版界面回退。
- 手机端提供吸边悬浮球、直触/虚拟触控板、双指缩放与滚动、按远端系统自适应的快捷键条、系统输入法桥接与后台保活无感重连。

### 2. P2P 直连优先 + 灵活的多 TURN 动态带宽中继
- **跨网 P2P 穿透**：双端口 STUN NAT 拓扑探测、UPnP/NAT-PMP/PCP 端口映射、IPv6 优先与 SPI 穿通、多 WAN 随机对称型 NAT 生日打洞。
- **单跳中继与多节点测速**：并发测速自动择优或手动锁定节点，优先单跳中继减半服务器负载；中继码率、帧率（30/60/120 fps）、Sharp Text 4:4:4 与控制端滑块均随所选节点带宽（`1 Mbps–1 Gbps`）动态伸缩，低带宽节点临时调节不覆盖 P2P 偏好。
- **账号级自定义 STUN/TURN**：无论连接官方信令还是自建信令，均可直接在客户端 **设置 → 自定义 STUN / TURN 中继** 配置自己的 `coturn`（支持 `仅用自建` 或 `合并自建与服务端`，密钥 AES-256-GCM 加密存储并自动同步至名下全部控制端、被控端与无桌面 Linux 服务器）。

### 3. 2K 30–120 FPS 低延迟画面与跨系统操控
- **高质量编解码（`AV1 → VP9 → VP8`）**：最高 `2560×1440`、30/60/90/120 FPS（夹紧显示器真实刷新率，iOS 解锁 ProMotion 120 FPS），内置精简静态 FFmpeg（`SVT-AV1`、`dav1d`、`libvpx`），支持目标码率发包整形、软编自动/手动选档、Sharp Text 4:4:4 与多屏主屏对齐切换。
- **无缝跨系统快捷键**：桌面端双向自动 `Cmd↔Ctrl` 互换（含零 CGO Windows `WH_KEYBOARD_LL` 捕获 `Win` 组合键），全端支持一键「展开所有窗口 / 显示桌面」、剪贴板同步与双向文件传输。

### 4. 无桌面 Linux 服务器纯 CLI 终端 + 文件模式
- 为无显卡/无显示器的 Linux 云主机与 ARM64 设备提供独立 `deskpeer-agent` 包（`linux/amd64`、`linux/arm64`），免 GUI 直接 `deskpeer-agent login` 登录注册并获取永久设备码。
- 检测到无 `DISPLAY`/`WAYLAND_DISPLAY` 时自动跳过视频采集，零 CGO 纯 Go PTY 桥接 WebRTC `terminal` DataChannel，支持桌面端、Android、iOS 直接打开交互式终端与传输文件；如需虚拟图形桌面亦可用内置 `deskpeer-xvfb.sh` 一键启动。

### 5. 内置 MCP Server 与官方 Agent Skill（50 个端到端加密工具 · 14 款 AI 客户端一键安装）

<p align="center">
  <img src="docs/assets/mcp-computer-use-zh.png" alt="DeskPeer MCP 服务与官方 Agent Skill 架构图" width="100%" />
</p>

通过跨系统通用的 `deskpeer --mcp`（自动注册至 Windows/macOS/Linux 用户 `PATH`，无桌面 Linux 支持 `deskpeer-agent mcp` / `--mcp`），让任意外部 AI（**Magpie、Claude Code、OpenAI Codex、Antigravity、Cursor、Gemini CLI、OpenCode、Claude Desktop、Windsurf、VS Code Copilot、Cline、Roo Code、Kiro、Zed**）经端到端加密通道直接操控你的跨平台设备；在桌面端 **设置 → AI Agent**（或 `--mcp-install`）即可一键无损完成 MCP + 官方 Skill 安装，并内置 Magpie 托管感知与跨系统 WebDAV 同步路径自愈：

- **视觉加速与零盲等**：宿主机原生零 CGO OCR（`deskpeer_ocr` — Windows WinRT OCR / macOS Apple Vision / Linux Tesseract）、省 Token 差异截屏（`deskpeer_screenshot(diff_only=true)` — 画面未变 0 视觉 Token、局部变化自动裁切并支持 1:1 局部放大与光标准星）以及智能条件等待 `deskpeer_wait_for`（`ui_node` / `ocr_text` / `screen_change` / `screen_stable`）。
- **虚拟屏沙箱隔离与后台语义操控**：窗口列表与系统无障碍控件树（`deskpeer_list_windows`、`deskpeer_ui_tree`）、将目标应用隔离至虚拟屏或副屏（`deskpeer_move_window_to_monitor`，联动 Windows IddCx 1.2 虚拟显示器），并支持不抢占物理鼠标焦点的后台语义操控（`deskpeer_ui_action`：`invoke` / `set_value` / `toggle` / `select` / `focus`）以及多步原子批处理（`deskpeer_batch_actions`）。
- **持久化交互式 PTY 与扩展文件套件**：支持单次命令 `deskpeer_shell_exec` 与持久化交互式 PTY 终端（`deskpeer_shell_start` / `write` / `read` / `close`，支持 `Ctrl+C` 等信号与窗口尺寸调整），以及完整远程文件套件（`list`、含 SHA-256 的 `stat`、有界递归 `search`、`mkdir`、`move`、原子文本 `patch`、`upload` / `download` 与强制 `confirm=true` 且默认移入回收站/废纸篓的 `delete`）。
- **多机异步编排、加密 TCP 隧道与 Android ADB 桥接**：跨设备并发启动异步构建/测试或 Agent 任务（`deskpeer_job_start` / `status` / `cancel`）、本地零暴露映射远端数据库/内网服务（`deskpeer_port_forward_*`）、跨网唤醒离线电脑（`deskpeer_wake_device`），并可直接操控连接在远端电脑上的 USB / 无线 ADB Android 手机与模拟器（`deskpeer_mobile_list` / `screenshot` / 密码自动脱敏 `ui_tree` / `action`）。
- **应用级安全围栏、审计时间线、7 类资源与 4 套内置剧本**：内置可编辑的敏感应用黑名单（密码管理器、微信/支付宝/Telegram、钱包与银行）及严格白名单模式，提供 200 条持久化本地 AI 操作审计时间线（桌面端 12T / N4 设置页原生可视化配置），叠加 `--readonly`、`--allow-devices`、防递归自控护栏与独立 `mcp-session.json` 凭据隔离；同时暴露 7 类实时 MCP Resource（`deskpeer://devices`、`sessions`、`windows`、`jobs`、`audit`、`guardrails`、`skill`）与 4 套高频 Prompt 剧本（`cross_machine_qa`、`gui_app_automation`、`remote_db_tunnel`、`remote_support_readonly`）。

### 6. 全端远程 AI Agent 驾驶舱（14 款内置 + 通用 ACP · 零视频流沙箱）

<p align="center">
  <img src="docs/assets/remote-ai-agent-zh.png" alt="DeskPeer 远程 AI Agent 驾驶舱架构图" width="100%" />
</p>

- **桌面端 / Android / iOS 随时驱动远端电脑 AI 编程与运维**：纯数据通道（`agent` DataChannel）零画面传输、不暴露桌面视频或键鼠权限，手机上也能流畅指挥家里/公司主力机写代码、跑测试、排故障。
- **14 款内置主流 AI Agent + 自定义 ACP / PTY**：开箱支持 Claude Code、OpenAI Codex、Gemini CLI、Antigravity、DeepSeek Harness、Grok Build、OpenCode、Cursor Agent、GitHub Copilot、Kimi Code、Qwen Code、Goose、Kiro、Aider，以及通用 **ACP** / 参数流式 / 交互 PTY 自定义 Agent，并支持会话内直接管理宿主机 Agent 白名单。
- **工程级协作闭环**：提供运行中消息队列与即时转向（Queue & Steer）、**多 Agent 平行竞技场**（2–4 个 Agent 在独立 Git Worktree 中并发实现同一任务、直观对比 Diff 并一键应用胜出方案）、完整 Git 暂存/提交/切换与新建分支闭环、脱敏工作区上下文检查（仅展示 MCP 名称，绝不泄露密钥）、会话置顶/删除与 Markdown 导出。

### 7. 加密 TCP 端口转发、虚拟显示器、隐私黑屏、Windows 锁屏控制与跨公网唤醒（WoL）
- **端到端加密 TCP 端口转发**：桌面端、Android、iOS 与 MCP 均可经 WebRTC `port_forward` 多路复用隧道把远端数据库、SSH 或内网开发服务映射至本地 `127.0.0.1`，无需公网暴露任何端口。
- **Windows 虚拟显示器驱动（IddCx 1.2）**：合盖笔记本、无头主机或 AI 后台自动化场景可按需一键挂载虚拟屏。
- **三种授权边界**：9 位临时远控码（需本地弹窗同意）、永久 9 位固定设备码 + 6 位无人值守 PIN、同账号可信直连。
- **本地 + 跨公网代理唤醒（Wake-on-LAN）**：被控端上线自动上报物理有线网卡 MAC（绝不覆盖手动修改）；桌面端（12T / N4）、Android 与 iOS 均支持一键唤醒离线电脑，在家里 OpenWrt / iStoreOS 软路由部署轻量 `--wol-relay` 网关即可在外网/5G 远程开机（仅出站连信令、无需公网 IP 或端口映射）。
- **跨端隐私黑屏**：Windows（Win10 2004+ 按物理屏独立 `WDA_EXCLUDEFROMCAPTURE` 黑屏窗 + 回读校验，防多屏误黑远控）、macOS（CoreGraphics Gamma LUT）、Linux X11（XRandR Gamma LUT），紧急快捷键 `Ctrl+Alt+P` / `Control+Option+P` 随时恢复。
- **Windows 服务态全链路**：`DeskPeerService`（`LocalSystem`）支持 `Winlogon` 安全桌面 DXGI 采集、非致命 `desktop_unavailable` 瞬态恢复、`SendSAS`（`Ctrl+Alt+Del`）、DPAPI 加密自动解锁（支持 Windows Hello PIN）与断开自动锁屏。

---

## 平台与安装包

所有正式安装包与校验文件统一发布在 **[GitHub Releases](https://github.com/Syngnat/deskpeer/releases/latest)**（核对 [SHA256SUMS](https://github.com/Syngnat/deskpeer/releases/latest/download/SHA256SUMS)）。

| 平台 | 角色 | 产物 | 首次运行说明 |
|---|---|---|---|
| **Windows 10/11** | 控制端 & 被控端 | `amd64` / `arm64` `.exe` | 单二进制合入（`DeskPeer.exe --agent`）；默认装入用户目录（免管理员）；开启 `DeskPeerService` 解锁锁屏/UAC。SmartScreen 提示点「更多信息 → 仍要运行」 |
| **macOS 13+** | 控制端 & 被控端 | `arm64` / `amd64` `.dmg` | 单一 `DeskPeer.app`（`DeskPeer --agent`）；拖入「应用程序」，首次在「隐私与安全性」点「仍要打开」并授予屏幕录制与辅助功能权限 |
| **Linux 桌面版** | 控制端 & 被控端 | `amd64` `.deb` / `.rpm` | 单二进制合入（`deskpeer --agent`）；支持 X11（`xcbgrab`/XRandR）与 Wayland（Portal/PipeWire） |
| **Linux 无桌面版** | 被控端（CLI + 文件） | `amd64` / `arm64` `deskpeer-agent-*.tar.gz` | 无需桌面环境；解压 `sudo bash install.sh` 后执行 `deskpeer-agent login` 与 `deskpeer-agent`（详见 [Agent 指南](docs/agent.md)） |
| **OpenWrt / iStoreOS** | 跨公网 WoL 唤醒网关 | `amd64` / `arm64` `deskpeer-agent-*.tar.gz` | 静态编译（`CGO_ENABLED=0`）兼容 musl libc；`sh install-openwrt.sh` 自动跳过 FFmpeg 省 ~30 MB 闪存，配合 `procd` 守护自启 |
| **Android 8.0+** | 控制端 | `arm64-v8a`（推荐）/ `universal` `.apk` | 硬件加速渲染，允许「安装未知应用」后直接安装 |
| **iOS 16.0+** | 控制端 | `arm64` 未签名 `.ipa` | SwiftUI + Metal，通过 AltStore / SideStore / TrollStore 安装 |
| **服务端** | 信令与中继 | `ghcr.io/syngnat/deskpeer-server:latest`（`amd64`/`arm64`）与各平台 `.zip` | 含 `docker-compose.yml` 与 `docker-compose.turn-only.yml` |

### 无桌面 Linux 服务器 4 步快速接入

```bash
tar -xzf deskpeer-agent-*-linux-amd64.tar.gz && cd deskpeer-agent-*-linux-amd64
sudo bash install.sh
deskpeer-agent login --email you@example.com   # 登录注册并打印永久设备码（密码无回显）
deskpeer-agent autostart install               # 安装并启动用户级后台服务（或直接前台运行 deskpeer-agent）
```

### OpenWrt / iStoreOS 软路由跨公网内网唤醒（1 条命令一键部署 + LuCI 网页管理）

无需公网 IP 或入站端口映射。在 OpenWrt / iStoreOS 软路由 SSH 中执行下方 **1 条命令**，脚本会自动识别 `amd64`/`arm64` 架构、下载校验最新静态二进制（自动跳过 FFmpeg 省 ~30 MB 闪存）、自动安装 **LuCI 可视化管理页**（刷新后台即在 **「服务 → DeskPeer 唤醒网关」** 出现）、引导登录并配置 `procd` 开机自启（以 `--wol-relay` 模式常驻，**拒绝所有远控/Shell/文件会话**）：

```sh
curl -fsSL https://raw.githubusercontent.com/Syngnat/deskpeer/main/deploy/linux-agent/install-openwrt.sh | sh
```

常用参数与卸载：

```sh
# 只安装插件与服务、稍后在 iStoreOS 网页后台「服务 → DeskPeer 唤醒网关」可视化登录配置：
curl -fsSL https://raw.githubusercontent.com/Syngnat/deskpeer/main/deploy/linux-agent/install-openwrt.sh | sh -s -- --no-login

# 如国内访问 GitHub 较慢，可加 --gh-proxy 镜像前缀（或通过 --url 指定自建信令、--iface 指定网口）
curl -fsSL https://ghfast.top/https://raw.githubusercontent.com/Syngnat/deskpeer/main/deploy/linux-agent/install-openwrt.sh | \
  sh -s -- --gh-proxy https://ghfast.top/

# 升级：直接再次执行同一条一键命令即可保留登录自动升级
# 卸载（同时清理 LuCI 页面与后台服务）：
curl -fsSL https://raw.githubusercontent.com/Syngnat/deskpeer/main/deploy/linux-agent/install-openwrt.sh | sh -s -- --uninstall
```

#### 可视化管理页（LuCI）使用流程

<p align="center">
  <img src="docs/assets/openwrt-wol-flow-zh.png" alt="OpenWrt / iStoreOS 跨公网唤醒使用流程" width="100%" />
</p>

> **使用要点**：① 网页管理页「**服务 → DeskPeer 唤醒网关**」支持每 5 秒自动刷新在线状态、启停/自启控制、切换账号、修改网口与设备名、**一键局域网唤醒测试**及查看实时日志（默认隐藏官方信令地址）；② 被控电脑需连接有线网并在主板 BIOS + 系统网卡电源管理中开启 Wake-on-LAN；③ 被控端在线后会自动上报物理有线网卡 MAC（也可在桌面端「我的设备 → 右侧属性 → 网络唤醒 MAC 地址」手动填写），详见 [Agent 指南](docs/agent.md#openwrt--istoreos-软路由轻量级跨公网唤醒中继--wol-relay)。

---

## 系统架构

<p align="center">
  <img src="docs/assets/architecture-zh.png" alt="DeskPeer 系统架构图" width="100%" />
</p>

---

## 自部署与中继概览

完整步骤（含安全组端口、阿里云/腾讯云 DNS 与 Cloudflare 分别示例、纯公网 IP 的 Let's Encrypt 证书、多 TURN 节点扩缩容）全部整理在 **[自部署与自建中继指南](docs/self-hosting.md)**：

- **最省事（仅自建 TURN，搭配官方信令）**：只需跑 `deploy/docker/docker-compose.turn-only.yml`，然后在客户端 **设置 → 自定义 STUN / TURN 中继** 填一次 IP 和密钥即可全设备生效。
- **完全自建（Docker Compose 一键）**：运行 `deploy/docker/docker-compose.yml` 拉起 `deskpeer-server` + `coturn`，前置 Caddy/Nginx 提供 HTTPS + WebSocket。
- **域名与纯 IP 均支持**：`stun`/`turn` 必须直连服务器公网 IP（切勿挂 HTTP CDN / Cloudflare 橙云）；没有域名时可直接用 `certbot >= 5.x` 申请免费 Let's Encrypt 公网 IP 证书。

---

## 开发与本地验证

- **环境要求**：Go `1.27.3`、JDK 21 + Android SDK 36（`android/`）、Swift 5.9+ / Xcode 16+（`ios/`）。
- **常用命令**：
  ```sh
  git config core.hooksPath .githooks              # 首次克隆启用 pre-push 门禁
  DESKPEER_DEV=1 go run ./cmd/deskpeer-server serve # 本地启动开发控制面
  go tool mygo dev                                  # 启动桌面端热重载
  bash tools/verify-local.sh                        # 按改动自动运行对应平台校验
  bash tools/verify-local.sh --all                  # 全平台完整校验（Go / Linux Docker / Android / iOS）
  ```

<details>
<summary>查看仓库目录结构</summary>

```text
cmd/
  deskpeer/             统一桌面端 UI（Legacy + N4）、设备工作台、终端视图与内置 `--agent` 被控模式
  deskpeer-agent/       薄命令行入口（封装 `internal/agentapp`），供无桌面 Linux 服务器与 OpenWrt 独立包构建
  deskpeer-server/      自托管信令控制面、账号自定义 ICE 与备用 STUN 服务
  deskpeer-service/     Windows LocalSystem 服务（锁屏 / UAC 安全桌面）
  deskpeer-probe/       无界面媒体链路验收探针
android/                Android 控制端（Jetpack Compose + WebRTC）
ios/                    iOS 控制端与 DeskPeerCore Swift 包（SwiftUI + WebRTC + Metal）
internal/               共享被控端核心（`agentapp`）、协议、NAT 探测/打洞、WebRTC、采集、输入、隐私幕布、PTY/VT、repoguard
deploy/                 Docker Compose（完整版 & 仅 TURN 版）、Linux Agent 安装与 systemd 单元
docs/                   自部署指南、架构设计、无头 Agent、子系统索引与工程规范
ui-spec/                跨端 N4 设计 Token 与动效真源
tools/                  精简 FFmpeg 构建脚本、Token 生成器与 verify-local.sh
```

</details>

---

## 文档导航

- **部署与运维**：[自部署与自建中继指南（路线 A/B/C）](docs/self-hosting.md) · [Docker 部署说明](deploy/docker/README.zh-CN.md) · [无桌面 Linux Agent 指南](docs/agent.md)
- **架构与平台**：[系统架构设计](docs/architecture.md) · [子系统索引](docs/subsystems/README.md) · [Android 说明](docs/android.md) · [macOS / Linux 说明](docs/platforms.md) · [当前实现与验收状态](docs/implementation-status.md)
- **工程与发版**：[发布与应用内更新](docs/release.md) · [代码签名政策](CODE-SIGNING-POLICY.md) · [变更验收标准](docs/code-standards.md) · [工程规范](AGENTS.md) · [错题本（LESSONS）](LESSONS.md) · [第三方组件声明](THIRD_PARTY_NOTICES.md)

## 代码签名政策

Windows 官方发布版本的代码签名申请并遵循 [SignPath.io](https://signpath.io/) 免费开源代码签名服务与 [SignPath Foundation](https://signpath.org/) 证书规范（Free code signing provided by SignPath.io, certificate by SignPath Foundation）。签名产物范围、GitHub Actions 构建溯源、团队审批角色与隐私说明详见 [CODE-SIGNING-POLICY.md](CODE-SIGNING-POLICY.md)。

## 许可证

基于 [MIT License](LICENSE) 开源，Copyright (c) 2026 Syngnat。第三方依赖遵循各自许可证，详见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。

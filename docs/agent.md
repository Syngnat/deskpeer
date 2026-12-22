# Agent 运行与部署

[English](agent.en.md) | **简体中文**

DeskPeer 的桌面客户端已将受控端合并进主程序多模式（Windows 为 `DeskPeer.exe --agent`，macOS 为 `DeskPeer.app/Contents/MacOS/DeskPeer --agent`，Linux 桌面版为 `deskpeer --agent`），不再随桌面安装包分发独立的 `deskpeer-agent` 或 `DeskPeerAgent.app`。普通用户日常使用桌面客户端即可，无需手动部署；本文面向无界面 Linux/OpenWrt 部署、Windows 系统服务、网络诊断与运维人员。

## 托管 Agent

桌面客户端启动时会拉起同包内的托管 Agent，并以客户端进程作为看门狗：客户端正常退出时 Agent 一同退出；客户端异常退出时，看门狗会自动回收 Agent 进程与锁。

两种运行模式：

- **未登录 / 匿名分享模式**：Agent 使用临时 share target，领取 9 位远控码；不会写入账号设备列表。每次通过远控码发起会话仍要求被控端弹窗人工同意。
- **登录模式**：Agent 复用客户端保存的受保护会话凭证，将本机注册为当前账号下持久化的 `target` 设备（含永久 9 位固定 `device_code`），支持设备列表直连、同账号直连与 6 位无人值守 PIN；持久化 `device_code` 也会同步写入 `managed-guest-code.json`。

托管模式的默认状态与日志位置（Windows 为 `%APPDATA%\DeskPeer\`，macOS/Linux 为对应系统用户配置目录）：

- `managed-agent-identity.json`：托管 Agent 的设备身份。
- `managed-guest-code.json`：当前匿名远控码缓存及永久固定 `device_code`。
- `unattended.json`：无人值守状态与 `allow_external` 开关（客户端启动托管 Agent 与同步 Windows 服务配置时均会显式传递 `DESKPEER_UNATTENDED_PATH`）。
- `managed-agent.log`：托管 Agent 运行日志。

排查客户端或 Agent 启动问题时，优先检查日志中是否出现 `share target ready` / `device ready` 与 `agent online`。

## 独立 Agent（含无桌面 Linux 终端 + 文件模式）

Release 提供独立的 Linux 无界面包 `deskpeer-agent-<ver>-linux-amd64.tar.gz` 与 `deskpeer-agent-<ver>-linux-arm64.tar.gz`（内含 `deskpeer-agent`、静态 `ffmpeg`、`install.sh`、`deskpeer-agent.service` 与可选虚拟桌面脚本 `deskpeer-xvfb.sh`）。

### 无桌面 Linux 快速上手

```sh
tar -xzf deskpeer-agent-<ver>-linux-amd64.tar.gz
cd deskpeer-agent-<ver>-linux-amd64
sudo bash install.sh

# 1. 终端登录并注册本机（自动保存受保护会话并输出永久 9 位固定设备码，不保存明文密码）
deskpeer-agent login --url https://signal.example.com --email user@example.com --device-name Prod-Server

# 2. 可选：设置 6 位无人值守 PIN（用于跨账号通过固定设备码连接）
echo "123456" | deskpeer-agent unattended set

# 3. 查看当前设备码、登录状态与自动识别的运行模式（x11 / wayland / headless）
deskpeer-agent status

# 4. 启动（无 X11/Wayland 时自动进入纯 CLI 终端 + 文件传输模式，无需桌面环境）
deskpeer-agent
# 或安装当前用户自启：deskpeer-agent autostart install
# 如确需无显示器图形桌面：deskpeer-xvfb.sh
```

### OpenWrt / iStoreOS 软路由轻量级跨公网唤醒中继（`--wol-relay`）

<p align="center">
  <img src="assets/openwrt-wol-flow-zh.png" alt="OpenWrt / iStoreOS 跨公网唤醒使用流程" width="100%" />
</p>

Linux 独立包（`deskpeer-agent-<ver>-linux-amd64.tar.gz` / `linux-arm64.tar.gz`）中的 `deskpeer-agent` 为静态编译（`CGO_ENABLED=0`，直接兼容 OpenWrt / iStoreOS 的 musl libc），并内置 `install-openwrt.sh` 与 `openwrt-init.sh`（`procd` 服务脚本，安装时跳过 FFmpeg 节省约 30 MB 闪存）。

**在线一键安装 / 升级**（SSH 登录软路由执行 1 条命令，自动检测架构、`br-lan`、SHA-256 校验、安装 LuCI 网页管理页「服务 → DeskPeer 唤醒网关」、引导登录并配置开机自启）：

```sh
curl -fsSL https://raw.githubusercontent.com/Syngnat/deskpeer/main/deploy/linux-agent/install-openwrt.sh | sh

# 跳过 SSH 登录、改在 iStoreOS 网页「服务 → DeskPeer 唤醒网关」可视化登录：
curl -fsSL https://raw.githubusercontent.com/Syngnat/deskpeer/main/deploy/linux-agent/install-openwrt.sh | sh -s -- --no-login

# 可选参数：--url <自建信令> --iface br-lan --name iStoreOS --gh-proxy https://ghfast.top/
# 卸载（同步清理 LuCI 网页与 rpcd 插件）：
curl -fsSL https://raw.githubusercontent.com/Syngnat/deskpeer/main/deploy/linux-agent/install-openwrt.sh | sh -s -- --uninstall
```

**离线手动安装**（已下载独立压缩包时，`sh install-openwrt.sh` 会自动复用同目录二进制，不再联网下载）：

```sh
tar -xzf deskpeer-agent-<ver>-linux-amd64.tar.gz
cd deskpeer-agent-<ver>-linux-amd64
sh install-openwrt.sh
```

特点与安全边界：
- 仅保持与控制面的出站加密 WebSocket 长连接，在收到同账号控制端经 `POST /api/v1/devices/{id}/wake` 转发的 `wol.request` 后，向指定局域网口（如 `br-lan`）同时发送二层以太网 `0x0842` 魔术帧与 UDP 9 广播包。
- 以 `role=wol_relay` 注册，在桌面与移动端「我的设备」中显示为 **WoL 唤醒网关**，拒绝所有桌面/Shell/Agent/文件会话请求，不分配 9 位设备码，也不加载 FFmpeg 或 NAT 探测。
- 支持从桌面端与移动端一键远程升级（含单设备升级与“一键更新全部”）：当 `deskpeer-agent` 二进制所在目录可写（如 OpenWrt `/usr/bin/deskpeer-agent` 或 Linux 独立安装 `/usr/local/lib/deskpeer/deskpeer-agent`）时自动上报 `remote_update` 能力，收到升级指令后拉取不含 FFmpeg 的轻量签名归档（`update-agent-linux-{amd64,arm64}.json` / `deskpeer-agent-lite-*.tar.gz`，优先走下载镜像并自动回退 GitHub），严格校验 Ed25519 签名、SHA-256 与 ELF 头后在同文件系统原子替换二进制（已安装 LuCI 页面时同步更新 LuCI 静态资源并清理缓存），随后原地 `exec` 平滑重启重连（失败时退出交由 `procd`/`systemd` 自动拉起）。老版本网关首次升级需手动执行一次 `install-openwrt.sh`。
- 常规被控端 `deskpeer-agent` 上线时若控制面尚未记录 MAC 地址，会自动检测本机物理有线网卡 MAC 并上报（绝不覆盖用户手动填写的 MAC）。

连接方式：
- **同账号直连**：在桌面端、Android 或 iOS 登录同一账号，在「我的设备」中点击该主机即可直接进入交互式 CLI 终端并支持双向文件传输（P2P 优先，受阻可走 TURN）。
- **跨账号 / 免登录连接**：在任意控制端输入 `deskpeer-agent status` 输出的 **9 位固定设备码 + 6 位无人值守 PIN** 即可直连。
- **自动继承自建 STUN/TURN**：若当前账号已在任意客户端的 **设置 → 自定义 STUN / TURN 中继** 中配置了自建中继，无桌面 Agent 无需本地额外配置，会通过 `/api/v1/ice` 自动获取并使用（参见 [`docs/self-hosting.md`](self-hosting.md)）。

也可以仍通过环境变量或只读凭据文件启动：

```sh
DESKPEER_URL=https://signal.syngnat.top:8443
DESKPEER_EMAIL=user@example.com
DESKPEER_PASSWORD=...
DESKPEER_DEVICE_NAME=Office-PC
deskpeer-agent
```

也可以将账号密码写入仅限当前用户可读的凭据文件：

```text
email=user@example.com
password=...
```

```sh
DESKPEER_CREDENTIALS_FILE=/path/to/credentials.txt deskpeer-agent
```

自带 NAT 拓扑诊断命令（用于排查对称型 NAT、端口步长与 P2P 连通性）：

```sh
deskpeer-agent doctor --nat
```

### 配置 JSON

执行 `deskpeer-agent --config <path>` 可读取 JSON 配置文件；环境变量优先级高于配置文件字段。

```json
{
  "url": "https://signal.syngnat.top:8443",
  "email": "agent@example.com",
  "credentials_file": "credentials.txt",
  "device_name": "Office-PC",
  "force_turn": false,
  "log_file": "agent.log"
}
```

仓库示例文件：

- [`deploy/agent/agent.json.example`](../deploy/agent/agent.json.example)
- [`deploy/agent/credentials.example`](../deploy/agent/credentials.example)

配置中的相对路径按配置文件所在目录解析。切勿将凭据、数据库、私钥或 TURN secret 提交到仓库。

### 常用环境变量

| 变量 | 用途 |
| --- | --- |
| `DESKPEER_URL` | 控制面地址。 |
| `DESKPEER_EMAIL` / `DESKPEER_PASSWORD` | 账号密码认证。 |
| `DESKPEER_CREDENTIALS_FILE` | 包含 `email=` / `password=` 的凭据文件。 |
| `DESKPEER_DEVICE_NAME` | 目标设备显示名称。 |
| `DESKPEER_IDENTITY_PATH` | Agent 身份文件路径。 |
| `DESKPEER_GUEST_CODE_PATH` | 远控码状态文件路径。 |
| `DESKPEER_LOG_FILE` | Agent 日志文件路径。 |
| `DESKPEER_SHARE_ONLY=1` | 不登录，仅运行匿名分享模式。 |
| `DESKPEER_PARENT_PID` | 托管模式的父进程 PID；父进程消失后自动退出。 |
| `DESKPEER_DOWNLOAD_DIR` | 文件接收目录，默认 `Downloads/DeskPeer`。 |
| `DESKPEER_UNATTENDED_PATH` | 无人值守状态文件（含 PIN 哈希与 `allow_external`）；托管 Agent 与 Windows 服务配置文件（`unattended_path` 与 `env`）均由桌面端自动透传，确保读写同一文件。 |
| `DESKPEER_WOL_RELAY=1` | 仅运行轻量级跨公网 Wake-on-LAN 唤醒中继模式（`--wol-relay`），跳过音视频/NAT 探测并拒绝远程桌面/Shell/文件会话，适合 OpenWrt / iStoreOS 软路由。 |
| `DESKPEER_WOL_IFACE` | 指定发送 Wake-on-LAN 魔术包的局域网网口（如 OpenWrt / iStoreOS 的 `br-lan`，对应 `--wol-iface`）。 |
| `DESKPEER_WOL_MAC` | 显式覆盖本机自动上报给控制面的物理网卡 MAC 地址（默认仅在服务端 MAC 为空时自动检测上报，不覆盖手动配置）。 |
| `DESKPEER_DISABLE_WOL_RELAY=1` | 禁止本机作为同账号跨公网 Wake-on-LAN 唤醒中继节点。 |
| `DESKPEER_DISABLE_REMOTE_UPDATE=1` | 禁止独立 Linux `deskpeer-agent` / WoL 唤醒网关上报 `remote_update` 能力与执行远程自更新。 |
| `DESKPEER_FORCE_TURN=1` | 强制仅走 TURN relay，供网络诊断使用。 |
| `DESKPEER_TURN_IP` | 在本地 DNS / Fake-IP（如 `198.18.0.0/15`）干扰时覆盖 TURN 服务器 IP。 |
| `DESKPEER_RELAY_ACCEPTANCE_MS` | 自动回落时允许选中 relay 候选的最短等待（默认 `1000` 毫秒；设为 `2000` 恢复 Pion 原默认）。 |
| `DESKPEER_DISABLE_NAT_PUNCH=1` | 禁用多波次预测 UDP 打洞（排障用）。 |
| `DESKPEER_DISABLE_NAT_MAP=1` | 禁用 UPnP / NAT-PMP / PCP 自动端口映射（排障用）。 |
| `DESKPEER_REPLACE_LOCK_MODE` | 升级或重载时的进程锁接管策略（`stale` / `force`）。 |
| `DESKPEER_AUTO_APPROVE_ATTENDED=1` | 仅限 headless / CI 自动化验收使用，生产设备严禁开启。 |

### 无人值守 CLI 管理

可通过子命令配置或查看无人值守 PIN 与外部设备码访问开关（`allow_external` 默认为 `true`）：

```sh
echo "123456" | DeskPeer.exe --agent unattended set
DeskPeer.exe --agent unattended allow-external off   # 仅允许同账号设备使用无人值守 PIN
DeskPeer.exe --agent unattended allow-external on    # 允许外部固定设备码 + PIN 连接
DeskPeer.exe --agent unattended status               # 输出 enabled=... allow_external=... updated_at=...
DeskPeer.exe --agent unattended disable
```

`SetPassword` 与 `Disable` 会保留已配置的 `allow_external` 偏好。

### 登录后自启（Windows）

```powershell
DeskPeer.exe --agent autostart install --config "$env:APPDATA\DeskPeer\agent.json"
DeskPeer.exe --agent autostart status
DeskPeer.exe --agent autostart uninstall
```

自启写入 `HKCU Run`，仅覆盖当前用户登录后的桌面会话；需要接管锁屏界面和管理员 UAC 弹窗时，请安装下方的 `DeskPeerService`。

## Windows 系统服务助手（`DeskPeerService`）

需要管理员权限安装。`deskpeer-service.exe` 以 `LocalSystem` 运行，负责在当前活动控制台会话（包括锁屏、登录桌面和 UAC 安全桌面）中拉起并守护 `DeskPeer.exe --agent`，支持 `SoftwareSASGeneration`（发送 `Ctrl+Alt+Del` / `SendSAS`）、跨桌面切换（`winsta0\Winlogon` ↔ `winsta0\Default`）与配置热重启；服务本身不承载音视频媒体流。

```powershell
deskpeer-service.exe check --agent "C:\Program Files\DeskPeer\DeskPeer.exe" --config "$env:APPDATA\DeskPeer\agent.json"
deskpeer-service.exe install --agent "C:\Program Files\DeskPeer\DeskPeer.exe" --config "$env:APPDATA\DeskPeer\agent.json"
deskpeer-service.exe status
deskpeer-service.exe uninstall
```

验收脚本位于 [`deploy/agent/verify-service.ps1`](../deploy/agent/verify-service.ps1)：普通权限先跑 `-CheckOnly`，管理员安装验收后可用 `-Uninstall` 清理。

使用说明与边界：

- 安装后，当 Windows 处于锁屏界面或弹出 UAC 安全桌面时，被控端 Agent 会以 ~300ms 检测间隔切换捕获桌面，保障控制端不断流。
- 配合桌面端设置里的“同账号信任自动解锁”（本机 Windows DPAPI 加密存储开机/锁屏密码或 PIN），可在同账号连接锁屏主机时自动完成桌面解锁。
- Windows 服务日志默认位于 `%ProgramData%\DeskPeer\service.log`。

## 诊断清单

1. 先查看 `managed-agent.log` 或配置的 `agent.log`（Windows 服务同时看 `%ProgramData%\DeskPeer\service.log`）。
2. 确认被控端与控制端的 `DESKPEER_URL` 指向同一个控制面地址。
3. 核对日志中是否成功输出 `device ready` 与 `agent online`，可用 `deskpeer-agent doctor --nat` 排查本机 NAT 类型与打洞条件。
4. 排查复杂对称型 NAT 或 UDP 阻断时可临时开启 `DESKPEER_FORCE_TURN=1`（排障后请关闭，不要带入生产默认配置）。
5. 导出或分享日志前，务必先脱敏或清除 token、密码、私钥、远控码及其他敏感字段。

# DeskPeer 下载镜像（Alibaba-ShenZhen）

镜像机：`<mirror-host>`（阿里云深圳，无备案域名，HTTPS 使用 Let's Encrypt 公网 IP 证书，端口 **8443**；`:443` 已由 haproxy 占用）。

## 路径约定（与 GitHub 完全同构）

```
https://<mirror-host>:8443/Syngnat/deskpeer/releases/download/<tag>/<asset>
https://<mirror-host>:8443/Syngnat/deskpeer-updates/releases/download/<tag>/<asset>
https://<mirror-host>:8443/Syngnat/deskpeer-updates/releases/latest/download/update-<os>-<arch>.json
```

客户端只把 `github.com` 换成镜像主机（`internal/updatecache.MirrorURL`），因此清单里的
`install.sh`、`SHA256SUMS`、资源相对链接全部原样可用。

## 客户端行为

桌面端设置 →「更新下载代理」→ **下载源**：

| 选项 | 行为 |
| --- | --- |
| 自动（镜像优先） | 先镜像，404/403/5xx/超时/TLS 失败自动回退 GitHub（默认） |
| 镜像 | 只用镜像 |
| GitHub | 只用 GitHub |

持久化键：`update_source` = `auto` / `mirror` / `github`。

## 同步

```bash
# 最新已发布版本
bash deploy/mirror/sync-deskpeer-mirror.sh

# 指定版本
bash deploy/mirror/sync-deskpeer-mirror.sh v0.1.8
```

要求：本机已登录 `gh`，可 `ssh Alibaba-ShenZhen`，已安装 `rsync`。

脚本会把两个仓库的 release 资产同步到 `/srv/deskpeer-mirror/Syngnat/...`，刷新
`releases/latest/download` 里的滚动元数据（`update-*.json`、`SHA256SUMS`、
`install.sh`、`install.ps1`），并**只保留最新 2 个版本**（`DESKPEER_MIRROR_KEEP_TAGS`）。

## 磁盘预算

宿主机 40 GB，GoNavi CDN 已占约 6.1 GB。单版本 DeskPeer 双仓库资产约 **532 MB**，
默认保留 2 个版本 ≈ 1.1 GB。改保留数量前先 `df -h /` 并确认 GoNavi 余量。

## 服务端初始化（一次性）

```bash
mkdir -p /srv/deskpeer-mirror/Syngnat/{deskpeer,deskpeer-updates}/releases/{download,latest/download}
mkdir -p /var/cache/nginx/deskpeer-nas && chown -R www-data:www-data /var/cache/nginx/deskpeer-nas
# nginx：
#   1. 把 deploy/mirror/deskpeer-nas-cache.conf 放进 /etc/nginx/conf.d/00-deskpeer-nas-cache.conf（http 上下文）
#   2. 把 deploy/mirror/deskpeer-download.conf 放进 /etc/nginx/snippets/，并在 :8443 的 server 块内 include
nginx -t && systemctl reload nginx
curl -fsS https://<mirror-host>:8443/deskpeer-mirror/health
curl -fsS https://<mirror-host>:8443/deskpeer-mirror/nas-health
```

`deskpeer-download.conf` 已包含：`releases/latest/` 不缓存、`releases/download/`
长缓存 + `Accept-Ranges`、只允许 GET、`/deskpeer-mirror/health` 与 `/deskpeer-mirror/nas-health` 健康检查，
以及本地 SSD 未命中时无缝回源 NAS 归档（`@deskpeer_nas_nocache` / `@deskpeer_nas_cached` + 1.5 GB 本地热缓存）。

## NAS 归档回源（可选，保留最新 5 版，纯国内直连）

当镜像机本地盘空间紧张（如 40 GB 仅留最新 2 个版本）时，可挂载一台同区域大盘 NAS 作为只读历史归档源，无需改动任何客户端代码或新增公网安全组端口：

1. **镜像机最小权限隧道账号**（无 Shell、禁用密码、仅允许绑定 `127.0.0.1:18080`，45 秒自动清理僵死隧道）：
   ```bash
   useradd -m -s /usr/sbin/nologin nas-tunnel
   # /home/nas-tunnel/.ssh/authorized_keys:
   #   restrict,port-forwarding,permitlisten="127.0.0.1:18080" ssh-ed25519 <nas-tunnel-pubkey>
   # /etc/ssh/sshd_config.d/99-nas-tunnel.conf:
   #   Match User nas-tunnel
   #       PasswordAuthentication no
   #       PubkeyAuthentication yes
   #       AllowTcpForwarding remote
   #       GatewayPorts no
   #       PermitOpen none
   #       PermitListen 127.0.0.1:18080
   #       X11Forwarding no
   #       AllowAgentForwarding no
   #       PermitTTY no
   #       ClientAliveInterval 15
   #       ClientAliveCountMax 3
   sshd -t && systemctl reload ssh
   ```
2. **NAS 侧隔离只读容器栈**：
   - 使用 `deploy/mirror/nas-origin-nginx.conf` 启动 `nginx:alpine`（仅挂载只读镜像目录、仅监听私有 Docker bridge 网络，零宿主机端口暴露）；
   - 同网络下运行 `alpine:3.21` 反向 SSH 隧道容器（`-N -T -o ServerAliveInterval=15 -o ServerAliveCountMax=3 -o ExitOnForwardFailure=yes -R 127.0.0.1:18080:deskpeer-mirror-nginx:80 nas-tunnel@<mirror-host>`）。
3. **NAS 自动跟进发版归档（每 15 分钟轮询，保留最新 5 版）**：
   ```bash
   # crontab -e
   */15 * * * * DESKPEER_MIRROR_BASE_URL=https://<mirror-host>:8443 DESKPEER_NAS_ROOT=<nas-mirror-root>/Syngnat DESKPEER_NAS_KEEP_TAGS=5 /path/to/sync-nas-from-mirror.sh >> /var/log/deskpeer-nas-sync.log 2>&1
   ```

## 校验

```bash
curl -sI https://<mirror-host>:8443/Syngnat/deskpeer-updates/releases/latest/download/update-darwin-arm64.json | head -1   # 200 (X-DeskPeer-Origin: local)
curl -s -o /dev/null -w '%{http_code} %{size_download}\n' -r 0-1048575 \
  https://<mirror-host>:8443/Syngnat/deskpeer/releases/download/v0.1.8/deskpeer-android-0.1.8-arm64-v8a.apk                  # 206 1048576
curl -fsS https://<mirror-host>:8443/deskpeer-mirror/nas-health                                                            # {"ok":true,"origin":"nas",...}
```

## TURN（同一台机器）

Alibaba-ShenZhen 同时是 TURN 节点（coturn 4.6.1，200 Mbps / 不限流量）：

```
turn:<mirror-host>:3478?transport=udp
turn:<mirror-host>:3478?transport=tcp
```

- `static-auth-secret` 必须与信令服 `DESKPEER_TURN_SECRET` 一致（当前复用广州节点同一密钥）。
- 需要在阿里云安全组放行 **UDP 3478** 与 **UDP 49000-49500**（TCP 3478 可同时放行）；
  放行后可用 STUN 绑定自测：`python3 -c "..."` 见 `docs/self-hosting.md`。
- 信令服侧：`DESKPEER_TURN_LABELS` 增加 `<mirror-host>=深圳 (200M)`，
  `DESKPEER_TURN_MAX_KBPS` 增加 `<mirror-host>=200000`。

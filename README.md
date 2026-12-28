<div align="center">
  <img src="resources/icon.png" alt="DeskPeer logo" width="88" />
  <h1>DeskPeer</h1>
  <p><strong>Native, P2P-first, self-hostable remote desktop, Remote AI Agent Cockpit &amp; MCP Computer-Use Server across Desktop, Android, and iOS — zero WebView.</strong></p>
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
  <p><strong>English</strong> | <a href="README.zh-CN.md">简体中文</a></p>
</div>

---

DeskPeer spans **Windows, macOS, Linux (Desktop & Headless CLI), Android, and iOS**: direct WebRTC P2P by default (IPv6-first + multi-WAN symmetric NAT hole punching), with full flexibility across **official servers**, **official signaling + your own STUN/TURN**, or **100% self-hosted Signal + STUN/TURN** (with a domain or raw public IP).

## 3 Ways to Use DeskPeer

| Mode | Server Needed? | Best For | Start Here |
|---|---|---|---|
| **1. Ready to use (Official)** | None | Everyday remote access & quick support | Download any client and connect via account or 9-digit code |
| **2. Official Signal + Your Own STUN/TURN** | 1 VPS running `coturn` only (no domain, no TLS cert) | High-bandwidth private relays (`20M / 200M / 1G`) without running a control plane | [3-Minute TURN-Only Guide](docs/self-hosting.en.md#2-route-a-official-signal--your-own-stunturn-recommended) |
| **3. Full Self-Hosting (Signal + TURN)** | 1 VPS (Docker Compose; domain or raw public IP) | Full ownership of accounts, devices, and relays | [Docker Compose Guide](docs/self-hosting.en.md#3-route-b-full-self-hosted-signal--stunturn-docker-compose) |

---

## Highlights

### 1. Native N4 UI Everywhere (Zero WebView)
- **Desktop** (Go + [MyGo](https://github.com/egoist/mygo)), **Android** (Jetpack Compose + WebRTC), and **iOS** (SwiftUI + WebRTC + Metal) share `ui-spec` N4 Ceramic tokens with legacy UI fallback.
- Mobile ergonomic suite: snap-to-edge floating dock, direct touch & virtual trackpad, pinch-zoom & two-finger scroll, target-OS-aware shortcut strips, system IME bridge, and background keep-alive auto-reconnect.

### 2. P2P-First + Flexible Multi-TURN Dynamic Bandwidth
- **NAT traversal**: Dual-port STUN topology & stride probing, UPnP/NAT-PMP/PCP port mapping, IPv6-first with SPI pinhole probing, and multi-WAN symmetric-NAT birthday hole punching.
- **Smart multi-TURN (`1 Mbps–1 Gbps`)**: Concurrent RTT probing (auto lowest-latency or manual pin), single-leg relay preference to halve server load, and dynamic per-node bitrate/FPS/Sharp Text 4:4:4 scaling (protecting 3M/4M nodes without overwriting P2P caps while unlocking 100 Mbps / 120 FPS on 200M/1G relays).
- **Per-account Custom STUN/TURN**: Works on **both official and self-hosted signaling servers**. Enter your own `coturn` address and shared secret (or static credentials) once in **Settings → Custom STUN / TURN Relay** (`Custom only` or `Merge with server`); encrypted at rest with AES-256-GCM and automatically synced to every controller, target PC, and headless Linux host under your account.

### 3. Crisp 2K 30–120 FPS Streaming & Cross-OS Controls
- **Real-time RTP video (`AV1 → VP9 → VP8`)**: Up to `2560×1440` at 30/60/90/120 FPS (clamped to real monitor refresh rate; iOS ProMotion 120 FPS unlocked), bundled minimal static FFmpeg (`SVT-AV1`, `dav1d`, `libvpx`), target-bitrate packet pacing, automatic/manual software encoder speed, Sharp Text 4:4:4, and primary-monitor-aligned multi-display switching.
- **Seamless cross-OS shortcuts**: Bidirectional `Cmd↔Ctrl` swapping between Windows/Linux ↔ macOS (with zero-CGO Windows `WH_KEYBOARD_LL` Win-key capture), one-click **Show All Windows / Show Desktop**, clipboard sync, and bidirectional file transfer.

### 4. Headless Linux Pure-CLI Terminal + File Mode
- Standalone `deskpeer-agent` packages (`linux/amd64` & `linux/arm64`) with `deskpeer-agent login` and `deskpeer-agent status` for servers without a display.
- Automatically skips video capture when no `DISPLAY`/`WAYLAND_DISPLAY` is present, bridging a zero-CGO pure-Go PTY over the WebRTC `terminal` DataChannel (plus `files` transfer) across Desktop, Android, and iOS — or launches an on-demand virtual X11 desktop via `deskpeer-xvfb.sh`.

### 5. Built-in MCP Server & Official Agent Skill (50 E2EE Tools · 14 Clients 1-Click Install)

<p align="center">
  <img src="docs/assets/mcp-computer-use-en.png" alt="DeskPeer MCP Server & Official Agent Skill Architecture" width="100%" />
</p>

Turn any external AI (**Magpie, Claude Code, OpenAI Codex, Antigravity, Cursor, Gemini CLI, OpenCode, Claude Desktop, Windsurf, VS Code Copilot, Cline, Roo Code, Kiro, Zed**) into an end-to-end encrypted cross-machine operator via portable cross-OS `deskpeer --mcp` (auto-registered on user `PATH` across Windows/macOS/Linux; `deskpeer-agent mcp` / `--mcp` on headless Linux) — installed in **one non-destructive click** from **Settings → AI Agent** (or `--mcp-install`), with Magpie router awareness and cross-OS sync self-healing:

- **Vision & Zero-Poll Waiting**: Host-native zero-CGO OCR (`deskpeer_ocr` — Windows WinRT OCR, macOS Apple Vision, Linux Tesseract), token-saving diff screenshots (`deskpeer_screenshot(diff_only=true)` — 0 vision tokens when unchanged, auto-cropped diff bounds on partial updates, 1:1 crop & cursor reticle), and smart `deskpeer_wait_for` (`ui_node` / `ocr_text` / `screen_change` / `screen_stable`).
- **Virtual-Display Sandbox & Background Semantic UI**: Inspect OS windows and accessibility trees (`deskpeer_list_windows`, `deskpeer_ui_tree`), isolate automated apps onto a virtual or secondary display (`deskpeer_move_window_to_monitor` with Windows IddCx 1.2 VDD), and trigger native background semantic controls (`deskpeer_ui_action`: `invoke` / `set_value` / `toggle` / `select` / `focus`) without stealing the user's cursor, alongside batched GUI sequences (`deskpeer_batch_actions`).
- **Persistent Interactive PTY & Extended File Suite**: One-shot `deskpeer_shell_exec` plus persistent interactive PTY sessions (`deskpeer_shell_start` / `write` / `read` / `close` with signals & resize), and rich remote file operations (`list`, `stat` with SHA-256, `search`, `mkdir`, `move`, atomic `patch`, `upload`, `download`, and `confirm=true` OS Trash/Recycle-Bin `delete`).
- **Multi-Machine Async Jobs, Encrypted TCP Tunnels & Android ADB Bridge**: Run parallel background shell/agent jobs across devices (`deskpeer_job_start` / `status` / `cancel`), expose remote DBs/APIs locally over E2EE TCP (`deskpeer_port_forward_*`), wake sleeping PCs (`deskpeer_wake_device`), and inspect/automate USB/wireless ADB Android devices attached to remote hosts (`deskpeer_mobile_list` / `screenshot` / `ui_tree` with password redaction / `action`).
- **AI App Guardrails, Audit Timeline, 7 MCP Resources & 4 Workflow Prompts**: Built-in editable sensitive-app blacklist (password managers, WeChat/Alipay/Telegram, crypto wallets/banks) + toggleable strict whitelist mode, persistent 200-entry host audit timeline in **Settings → AI Agent** (both 12T and N4 themes), `--readonly` / `--allow-devices` / self-control protection, isolated `mcp-session.json` auth, live `deskpeer://*` resources (`devices`, `sessions`, `windows`, `jobs`, `audit`, `guardrails`, `skill`), and built-in prompts (`cross_machine_qa`, `gui_app_automation`, `remote_db_tunnel`, `remote_support_readonly`).

### 6. Remote AI Agent Cockpit (14 Built-in Agents + Universal ACP · Zero Video)

<p align="center">
  <img src="docs/assets/remote-ai-agent-en.png" alt="DeskPeer Remote AI Agent Cockpit Architecture" width="100%" />
</p>

- **Drive remote AI coding & ops from Desktop, Android, or iOS** over a zero-video sandboxed WebRTC `agent` DataChannel — no screen streaming, no unintended mouse/keyboard access.
- **14 Built-in AI Agents + Custom ACP / PTY**: Claude Code, OpenAI Codex, Gemini CLI, Antigravity, DeepSeek Harness, Grok Build, OpenCode, Cursor Agent, GitHub Copilot, Kimi Code, Qwen Code, Goose, Kiro, and Aider, plus custom ACP / prompt-flag / PTY agents managed directly in-session.
- **Power Workflows**: Running Message Queue & live Steer, **Multi-Agent Parallel Arena** (dispatch 2–4 agents into isolated Git worktrees, compare diffs, apply the winner in one click), full Git Stage / Commit / Branch loop, Sanitized Workspace Context Inspector (MCP server names only — zero secrets), Session Pin/Delete, and Markdown transcript export.

### 7. Encrypted TCP Port Forwarding, Virtual Display, Privacy Curtain, Lock-Screen Control & WoL
- **E2EE TCP Port Forwarding**: Forward remote databases, SSH, or internal dev servers over the encrypted WebRTC `port_forward` Mux (standalone or alongside desktop sessions) from Desktop, Android, iOS, or MCP — no public exposure needed.
- **Windows Virtual Display Driver (IddCx 1.2)**: On-demand headless virtual display for lid-closed laptops, headless hosts, or isolated AI automation monitors.
- **Three trust models**: Temporary 9-digit Remote Code (local approval required), permanent 9-digit Device Code + 6-digit unattended PIN, or same-account trusted access.
- **Local + Cross-Network Relay Wake-on-LAN**: Target agents auto-report their physical wired NIC MAC address (never overwriting manual overrides). Run the ultra-lightweight `--wol-relay` gateway on an **OpenWrt / iStoreOS** router (outbound encrypted signaling only — no public IP or port forwarding) to wake sleeping/powered-off home PCs remotely from Desktop, Android, or iOS over 5G.
- **Local privacy curtain**: Per-monitor `WDA_EXCLUDEFROMCAPTURE` overlay with read-back verification on Windows 10 2004+ (dual-GPU/multi-monitor safe), CoreGraphics Gamma LUT on macOS, and XRandR Gamma LUT on Linux X11 (emergency restore `Ctrl+Alt+P` / `Control+Option+P`).
- **Windows `DeskPeerService` (`LocalSystem`)**: Desktop-attached DXGI capture across `Winlogon` ↔ `Default`, non-fatal `desktop_unavailable` recovery, `SendSAS` (`Ctrl+Alt+Del`), DPAPI-encrypted auto-unlock (Windows Hello PIN compatible), and native `LockWorkStation` on disconnect.

---

## Platforms & Downloads

Get unified releases from **[GitHub Releases](https://github.com/Syngnat/deskpeer/releases/latest)** and verify checksums with [SHA256SUMS](https://github.com/Syngnat/deskpeer/releases/latest/download/SHA256SUMS).

| Platform | Role | Artifacts | First-Run Notes |
|---|---|---|---|
| **Windows 10/11** | Controller & Target | `amd64`, `arm64` `.exe` | Single binary (`DeskPeer.exe --agent`); per-user install (no admin needed); optional `DeskPeerService` enables lock-screen/UAC control. Click **More info → Run anyway** on SmartScreen |
| **macOS 13+** | Controller & Target | `arm64`, `amd64` `.dmg` | Single `DeskPeer.app` bundle (`DeskPeer --agent`); drag to Applications, allow in **Privacy & Security → Open Anyway**, then grant Screen Recording & Accessibility |
| **Linux Desktop** | Controller & Target | `amd64` `.deb`, `.rpm` | Single `deskpeer` binary (`deskpeer --agent`); X11 (`xcbgrab`/XRandR) & Wayland (Portal/PipeWire) |
| **Linux Headless** | Target (CLI + Files) | `amd64`, `arm64` `deskpeer-agent-*.tar.gz` | No GUI required; `sudo bash install.sh` → `deskpeer-agent login` → `deskpeer-agent` (see [Agent Guide](docs/agent.en.md)) |
| **OpenWrt / iStoreOS** | Cross-Network WoL Gateway | `amd64`, `arm64` `deskpeer-agent-*.tar.gz` | Static `CGO_ENABLED=0` binary (musl-compatible); `sh install-openwrt.sh` skips FFmpeg (~30 MB saved) and installs a `procd` daemon |
| **Android 8.0+** | Controller | `arm64-v8a` (recommended), `universal` `.apk` | Hardware-accelerated renderer; allow installing unknown apps |
| **iOS 16.0+** | Controller | `arm64` unsigned `.ipa` | SwiftUI + Metal; sideload with AltStore, SideStore, or TrollStore |
| **Server** | Self-Hosted Control Plane | `ghcr.io/syngnat/deskpeer-server:latest` (`amd64`/`arm64`) & `.zip` | Ships with `docker-compose.yml` & `docker-compose.turn-only.yml` |

### Headless Linux Quick Start (4 Commands)

```bash
tar -xzf deskpeer-agent-*-linux-amd64.tar.gz && cd deskpeer-agent-*-linux-amd64
sudo bash install.sh
deskpeer-agent login --email you@example.com   # Enrolls host & prints permanent Device Code (no-echo password)
deskpeer-agent autostart install               # Installs systemd user service (or run `deskpeer-agent` directly)
```

### OpenWrt / iStoreOS Router Cross-Network Wake-on-LAN (1-Line Install + LuCI Web UI)

No public IP or inbound port forwarding required. Run this single command over SSH on your OpenWrt / iStoreOS router — it auto-detects `amd64`/`arm64`, downloads and SHA-256 verifies the static binary (skipping FFmpeg to save ~30 MB of flash), installs a native **LuCI web management page** under **Services → DeskPeer 唤醒网关**, walks through login, and enables the `procd` service in lightweight `--wol-relay` mode (**rejects all desktop/shell/file sessions**):

```sh
curl -fsSL https://raw.githubusercontent.com/Syngnat/deskpeer/main/deploy/linux-agent/install-openwrt.sh | sh
```

Common flags & uninstall:

```sh
# Install only and sign in visually from the OpenWrt / iStoreOS LuCI page:
curl -fsSL https://raw.githubusercontent.com/Syngnat/deskpeer/main/deploy/linux-agent/install-openwrt.sh | sh -s -- --no-login

# Optional flags: --url <self-hosted-signal> --iface br-lan --name iStoreOS --gh-proxy <mirror-prefix>
# Re-run the same command anytime to upgrade in place while keeping your saved session.
# Uninstall (also removes the LuCI page and rpcd plugin):
curl -fsSL https://raw.githubusercontent.com/Syngnat/deskpeer/main/deploy/linux-agent/install-openwrt.sh | sh -s -- --uninstall
```

#### LuCI Web Management Workflow

<p align="center">
  <img src="docs/assets/openwrt-wol-flow-en.png" alt="OpenWrt / iStoreOS Remote Wake-on-LAN Flow" width="100%" />
</p>

> **Notes**: (1) **Services → DeskPeer 唤醒网关** auto-refreshes status every 5s and provides start/stop/autostart controls, web sign-in, interface selection, **one-click LAN test wake**, and redacted live logs (default signaling URL hidden); (2) enable Wake-on-LAN in the target PC's BIOS/UEFI and wired NIC power settings; (3) target agents auto-report their physical Ethernet MAC when unset (or edit it in Desktop **My devices → Inspector → Wake-on-LAN MAC**; see [Agent Guide](docs/agent.en.md#openwrt--istoreos-lightweight-cross-network-wake-on-lan-relay---wol-relay)).

---

## Architecture

<p align="center">
  <img src="docs/assets/architecture-en.png" alt="DeskPeer System Architecture" width="100%" />
</p>

---

## Self-Hosting & Custom Relay Overview

See the unified **[Self-Hosting & Custom Relay Guide](docs/self-hosting.en.md)** for copy-pasteable setups across all providers:

- **Fastest (TURN-only with official Signal)**: Run `deploy/docker/docker-compose.turn-only.yml`, then save your IP + secret in **Settings → Custom STUN / TURN Relay**.
- **Full self-hosting (Docker Compose)**: Run `deploy/docker/docker-compose.yml` (`deskpeer-server` + `coturn`) behind Caddy or Nginx.
- **Domain or raw public IP**: Keep `stun`/`turn` direct (`A`/`AAAA`, never behind an HTTP CDN or Cloudflare orange cloud); without a domain, issue a free Let's Encrypt IP certificate (`certbot >= 5.x`).

---

## Development & Verification

- **Toolchains**: Go `1.27.3`, JDK 21 + Android SDK 36 (`android/`), Swift 5.9+ / Xcode 16+ (`ios/`).
- **Commands**:
  ```sh
  git config core.hooksPath .githooks               # Enable pre-push verification hook once
  DESKPEER_DEV=1 go run ./cmd/deskpeer-server serve # Run local dev signaling server
  go tool mygo dev                                  # Run desktop client with hot reload
  bash tools/verify-local.sh                        # Verify changed scopes locally
  bash tools/verify-local.sh --all                  # Full verification (Go / Linux Docker / Android / iOS)
  ```

<details>
<summary>Repository layout</summary>

```text
cmd/
  deskpeer/             Unified Desktop UI (Legacy + N4), workbench, terminal view & embedded `--agent` host mode
  deskpeer-agent/       Thin CLI entrypoint wrapping `internal/agentapp` for standalone headless Linux & OpenWrt tarballs
  deskpeer-server/      Self-hosted signaling control plane, per-user custom ICE & alternate STUN
  deskpeer-service/     Windows LocalSystem service for lock-screen & UAC desktop switching
  deskpeer-probe/       Headless media acceptance probe
android/                Android controller (Jetpack Compose + WebRTC)
ios/                    iOS controller & DeskPeerCore Swift package (SwiftUI + WebRTC + Metal)
internal/               Shared host agent (`agentapp`), protocol, NAT probe/punch, WebRTC, capture, input, privacy, PTY/VT, repoguard
deploy/                 Docker Compose (full & TURN-only), Linux Agent installer & systemd units
docs/                   Self-hosting guide, architecture, headless Agent, subsystems, standards
ui-spec/                Cross-platform N4 design tokens & motion specs
tools/                  Minimal FFmpeg build scripts, token generator, verify-local.sh
```

</details>

---

## Documentation

- **Deployment & Ops**: [Self-Hosting & Custom Relay Guide (Routes A/B/C)](docs/self-hosting.en.md) · [Docker Deployment](deploy/docker/README.md) · [Headless Linux Agent Guide](docs/agent.en.md)
- **Architecture & Platforms**: [Architecture](docs/architecture.md) · [Subsystems Index](docs/subsystems/README.md) · [Android](docs/android.md) · [macOS & Linux](docs/platforms.md) · [Implementation Status](docs/implementation-status.md)
- **Engineering & Releases**: [Release & Updates](docs/release.md) · [Code Signing Policy](CODE-SIGNING-POLICY.md) · [Code Standards](docs/code-standards.md) · [Agent Rules](AGENTS.md) · [Lessons Ledger](LESSONS.md) · [Third-Party Notices](THIRD_PARTY_NOTICES.md)

## Code Signing Policy

Free code signing provided by [SignPath.io](https://signpath.io/), certificate by [SignPath Foundation](https://signpath.org/). See [CODE-SIGNING-POLICY.md](CODE-SIGNING-POLICY.md) for the list of signed Windows artifacts, build provenance, team roles, and privacy policy.

## License

Licensed under the [MIT License](LICENSE), Copyright (c) 2026 Syngnat. Third-party dependencies remain subject to their respective licenses in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

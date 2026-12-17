# Agent Operation and Deployment

**English** | [简体中文](agent.md)

The DeskPeer desktop client embeds the managed target Agent directly inside the main desktop executable (`DeskPeer.exe --agent` on Windows, `DeskPeer.app/Contents/MacOS/DeskPeer --agent` on macOS, and `deskpeer --agent` on Linux desktop), with no separate `deskpeer-agent` binary or nested `DeskPeerAgent.app` bundle in desktop packages. Everyday desktop users do not need to manage it manually; this guide is for headless Linux/OpenWrt deployments, the Windows service helper, NAT diagnostics, and operators.

## Managed Agent

When launched, the desktop client starts the bundled Agent from the same package directory and monitors it with a watchdog: exiting the client stops the Agent, and unexpected crashes clean up the managed process cleanly.

Two operating modes:

- **Signed out / anonymous sharing**: The Agent registers a temporary share target with a rotating 9-digit Remote Code without modifying any account device directory. Every incoming remote-code session still requires local user approval.
- **Signed in**: The Agent reuses the client's protected account session to register a persistent `target` device under the account (including a permanent 9-digit `device_code` synced into `managed-guest-code.json`), supporting device-list connections, trusted same-account access, and 6-digit unattended PINs.

Default state and log files in managed mode (under `%APPDATA%\DeskPeer\` on Windows, or the user config directory on macOS/Linux):

- `managed-agent-identity.json`: Managed Agent device identity.
- `managed-guest-code.json`: Current temporary Remote Code cache and permanent `device_code`.
- `unattended.json`: Unattended PIN state and `allow_external` toggle (`DESKPEER_UNATTENDED_PATH` is explicitly passed by the desktop client when starting the managed Agent and syncing Windows service config).
- `managed-agent.log`: Managed Agent runtime log.

When verifying client or Agent startup changes, confirm that logs contain `share target ready` / `device ready` followed by `agent online`.

## Standalone Agent (Including Headless Linux CLI Terminal + File Mode)

Releases publish standalone Linux Agent tarballs `deskpeer-agent-<ver>-linux-amd64.tar.gz` and `deskpeer-agent-<ver>-linux-arm64.tar.gz` bundling `deskpeer-agent`, static `ffmpeg`, `install.sh`, `deskpeer-agent.service`, and the optional `deskpeer-xvfb.sh` virtual desktop launcher.

### Quick start on headless Linux servers

```sh
tar -xzf deskpeer-agent-<ver>-linux-amd64.tar.gz
cd deskpeer-agent-<ver>-linux-amd64
sudo bash install.sh

# 1. Sign in & enroll (saves protected session + prints permanent 9-digit Device Code; no plaintext password saved)
deskpeer-agent login --url https://signal.example.com --email user@example.com --device-name Prod-Server

# 2. Optional: configure a 6-digit unattended PIN for cross-account access via Device Code
echo "123456" | deskpeer-agent unattended set

# 3. Inspect Device Code, session state, and detected display mode (x11 / wayland / headless)
deskpeer-agent status

# 4. Run (auto-switches to pure CLI PTY terminal + file transfer mode when no X11/Wayland display exists)
deskpeer-agent
# Or install user autostart: deskpeer-agent autostart install
# Or launch a virtual X11 desktop instead: deskpeer-xvfb.sh
```

### OpenWrt / iStoreOS lightweight cross-network Wake-on-LAN relay (`--wol-relay`)

<p align="center">
  <img src="assets/openwrt-wol-flow-en.png" alt="OpenWrt / iStoreOS Remote Wake-on-LAN Flow" width="100%" />
</p>

The standalone Linux tarballs (`deskpeer-agent-<ver>-linux-amd64.tar.gz` / `linux-arm64.tar.gz`) ship a static `CGO_ENABLED=0` `deskpeer-agent` binary compatible with OpenWrt / iStoreOS (musl libc), plus `install-openwrt.sh` and `openwrt-init.sh` (`procd` service script that skips FFmpeg to save ~30 MB of flash).

**One-line online install / upgrade** (auto-detects architecture and `br-lan`, verifies SHA-256, installs the LuCI web UI under **Services → DeskPeer 唤醒网关**, prompts login, and enables `procd` autostart):

```sh
curl -fsSL https://raw.githubusercontent.com/Syngnat/deskpeer/main/deploy/linux-agent/install-openwrt.sh | sh

# Install without CLI login and sign in visually from LuCI:
curl -fsSL https://raw.githubusercontent.com/Syngnat/deskpeer/main/deploy/linux-agent/install-openwrt.sh | sh -s -- --no-login

# Optional flags: --url <self-hosted-signal> --iface br-lan --name iStoreOS --gh-proxy <mirror-prefix>
# Uninstall (also cleans up LuCI files and rpcd plugin):
curl -fsSL https://raw.githubusercontent.com/Syngnat/deskpeer/main/deploy/linux-agent/install-openwrt.sh | sh -s -- --uninstall
```

**Offline tarball install** (reuses the local `deskpeer-agent` binary automatically):

```sh
tar -xzf deskpeer-agent-<ver>-linux-amd64.tar.gz
cd deskpeer-agent-<ver>-linux-amd64
sh install-openwrt.sh
```

Highlights & security boundaries:
- Maintains an outbound encrypted signaling WebSocket only (no inbound port forwarding or public IP needed). When a same-account controller calls `POST /api/v1/devices/{id}/wake`, the router broadcasts both Layer-2 EtherType `0x0842` magic frames and UDP port 9 packets on the target LAN interface (e.g. `br-lan`).
- Enrolls with `role=wol_relay`, appears as a **WoL Gateway** across Desktop, Android, and iOS, rejects all desktop/shell/agent/file sessions, allocates no 9-digit Device Code, and skips FFmpeg/NAT probing.
- Regular target agents automatically detect and report their physical wired NIC MAC address when unset on the control plane (without ever overwriting a user's manual override).

How to connect:
- **Same-account trusted access**: Sign in on Desktop, Android, or iOS and click the host under **My devices** to open an interactive PTY terminal and transfer files over P2P or TURN.
- **Cross-account / guest access**: Enter the host's permanent **9-digit Device Code + 6-digit unattended PIN** from any controller.
- **Automatic Custom STUN/TURN inheritance**: If your account has configured a self-hosted relay under **Settings → Custom STUN / TURN Relay** on any client, headless Agents inherit it automatically via `/api/v1/ice` with no local Agent config needed (see [`docs/self-hosting.en.md`](self-hosting.en.md)).

You can also run with environment variables or a credentials file:

```sh
DESKPEER_URL=https://signal.syngnat.top:8443
DESKPEER_EMAIL=user@example.com
DESKPEER_PASSWORD=...
DESKPEER_DEVICE_NAME=Office-PC
deskpeer-agent
```

Or use a user-readable credentials file (`email=` / `password=`):

```text
email=user@example.com
password=...
```

```sh
DESKPEER_CREDENTIALS_FILE=/path/to/credentials.txt deskpeer-agent
```

Run the built-in NAT topology & punching diagnostic probe:

```sh
deskpeer-agent doctor --nat
```

### JSON configuration

Pass `--config <path>` to load a JSON config file; environment variables take precedence over JSON fields:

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

Examples:

- [`deploy/agent/agent.json.example`](../deploy/agent/agent.json.example)
- [`deploy/agent/credentials.example`](../deploy/agent/credentials.example)

Relative paths inside the JSON file resolve relative to the config file directory. Never commit credentials, databases, private keys, or TURN secrets.

### Common environment variables

| Variable | Purpose |
| --- | --- |
| `DESKPEER_URL` | Control-plane base URL. |
| `DESKPEER_EMAIL` / `DESKPEER_PASSWORD` | Account sign-in credentials. |
| `DESKPEER_CREDENTIALS_FILE` | Credentials file containing `email=` and `password=`. |
| `DESKPEER_DEVICE_NAME` | Target device display name. |
| `DESKPEER_IDENTITY_PATH` | Path to the Agent identity file. |
| `DESKPEER_GUEST_CODE_PATH` | Path to the Remote Code state file. |
| `DESKPEER_LOG_FILE` | Path to the Agent log file. |
| `DESKPEER_SHARE_ONLY=1` | Anonymous sharing mode without signing in. |
| `DESKPEER_PARENT_PID` | Parent PID for managed mode; Agent exits when parent disappears. |
| `DESKPEER_DOWNLOAD_DIR` | File transfer target directory (defaults to `Downloads/DeskPeer`). |
| `DESKPEER_UNATTENDED_PATH` | Unattended state file (PIN hash & `allow_external`); passed automatically by the desktop client to both the managed Agent and Windows service config (`unattended_path` and `env`) so both read/write the same file. |
| `DESKPEER_WOL_RELAY=1` | Run in lightweight Wake-on-LAN relay-only mode (`--wol-relay`), skipping media/NAT subsystems and rejecting remote sessions; tailored for OpenWrt / iStoreOS routers. |
| `DESKPEER_WOL_IFACE` | LAN interface name for Wake-on-LAN broadcasts (e.g. `br-lan` on OpenWrt / iStoreOS; matches `--wol-iface`). |
| `DESKPEER_WOL_MAC` | Explicit MAC address override to auto-report to the control plane (otherwise auto-detected only when the saved MAC is empty). |
| `DESKPEER_DISABLE_WOL_RELAY=1` | Opt this agent out of acting as a same-account Wake-on-LAN relay node. |
| `DESKPEER_FORCE_TURN=1` | Force TURN relay only (diagnostics). |
| `DESKPEER_TURN_IP` | Override TURN IP when local DNS / Fake-IP (`198.18.0.0/15`) interferes. |
| `DESKPEER_RELAY_ACCEPTANCE_MS` | Minimum wait before allowing automatic relay selection (default `1000` ms; `2000` restores Pion default). |
| `DESKPEER_DISABLE_NAT_PUNCH=1` | Disable multi-wave predictive UDP hole punching (diagnostics). |
| `DESKPEER_DISABLE_NAT_MAP=1` | Disable automatic UPnP / NAT-PMP / PCP port mapping (diagnostics). |
| `DESKPEER_REPLACE_LOCK_MODE` | Identity lock takeover mode on upgrade/reload (`stale` or `force`). |
| `DESKPEER_AUTO_APPROVE_ATTENDED=1` | Headless/CI acceptance only; never enable on production machines. |

### Unattended CLI management

Configure or inspect the unattended PIN and external device-code access switch (`allow_external` defaults to `true`):

```sh
echo "123456" | DeskPeer.exe --agent unattended set
DeskPeer.exe --agent unattended allow-external off   # allow unattended PIN from same-account controllers only
DeskPeer.exe --agent unattended allow-external on    # allow external permanent device code + PIN connections
DeskPeer.exe --agent unattended status               # prints enabled=... allow_external=... updated_at=...
DeskPeer.exe --agent unattended disable
```

Both `SetPassword` and `Disable` preserve the configured `allow_external` preference.

### Sign-in autostart (Windows)

```powershell
DeskPeer.exe --agent autostart install --config "$env:APPDATA\DeskPeer\agent.json"
DeskPeer.exe --agent autostart status
DeskPeer.exe --agent autostart uninstall
```

This configures `HKCU Run` for the signed-in user session only; use `DeskPeerService` below for lock-screen and UAC secure-desktop support.

## Windows Service Helper (`DeskPeerService`)

Requires administrator privileges to install. `deskpeer-service.exe` runs under `LocalSystem`, launches and supervises `DeskPeer.exe --agent` inside the active console session (including the Windows lock screen, sign-in desktop, and UAC secure desktop), configures `SoftwareSASGeneration` for `SendSAS` (`Ctrl+Alt+Del`), supports config-change restarts and cross-desktop switching (`winsta0\Winlogon` ↔ `winsta0\Default`), and does not carry media itself.

```powershell
deskpeer-service.exe check --agent "C:\Program Files\DeskPeer\DeskPeer.exe" --config "$env:APPDATA\DeskPeer\agent.json"
deskpeer-service.exe install --agent "C:\Program Files\DeskPeer\DeskPeer.exe" --config "$env:APPDATA\DeskPeer\agent.json"
deskpeer-service.exe status
deskpeer-service.exe uninstall
```

Acceptance helper script: [`deploy/agent/verify-service.ps1`](../deploy/agent/verify-service.ps1) (run `-CheckOnly` unprivileged first, and clean up elevated install verification with `-Uninstall`).

Operational notes:

- During lock-screen or UAC secure-desktop transitions, the target Agent reconfigures desktop capture within ~300 ms to avoid freezing the remote stream.
- When paired with **same-account trusted auto-unlock** in Windows Settings (which encrypts the local Windows password/PIN with DPAPI), trusted same-account sessions automatically unlock the lock screen upon connection.
- Service logs default to `%ProgramData%\DeskPeer\service.log`.

## Troubleshooting checklist

1. Inspect `managed-agent.log` or the configured `agent.log` (and `%ProgramData%\DeskPeer\service.log` when using the Windows service).
2. Confirm both controller and target `DESKPEER_URL` point to the same control plane.
3. Verify logs show `device ready` and `agent online`, and run `deskpeer-agent doctor --nat` to inspect local NAT topology.
4. Use `DESKPEER_FORCE_TURN=1` temporarily if symmetric NAT or UDP filtering blocks direct P2P; remove it from production configs afterwards.
5. Scrub tokens, passwords, private keys, and real remote codes before sharing logs.

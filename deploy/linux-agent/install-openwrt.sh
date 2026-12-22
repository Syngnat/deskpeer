#!/bin/sh
# One-click installer / upgrader / uninstaller for DeskPeer Wake-on-LAN Relay
# on OpenWrt / iStoreOS (BusyBox ash / POSIX sh compatible, zero bash/jq needed).
#
# Quick one-line install on OpenWrt / iStoreOS SSH:
#   curl -fsSL https://raw.githubusercontent.com/Syngnat/deskpeer/main/deploy/linux-agent/install-openwrt.sh | sh
#
# Optional flags (pass via `sh -s -- ...` or `sh install-openwrt.sh ...`):
#   --email <email>       Account email (prompts interactively if omitted)
#   --url <server-url>    Custom signaling server URL (default: DeskPeer official)
#   --iface <ifname>      LAN bridge/interface for WoL (default: auto-detect br-lan)
#   --name <device-name>  Router display name (default: OpenWrt hostname / iStoreOS)
#   --version <vX.Y.Z>    Pin a specific release tag instead of latest
#   --gh-proxy <prefix>   Optional GitHub download mirror prefix (e.g. https://ghfast.top/)
#   --no-login            Install binary & init script without interactive login
#   --uninstall           Stop, disable, and remove the DeskPeer WoL relay service

set -eu

REPO="Syngnat/deskpeer"
BIN_DST="/usr/bin/deskpeer-agent"
INIT_DST="/etc/init.d/deskpeer-wol"
RPCD_DST="/usr/libexec/rpcd/luci.deskpeer_wol"
LUCI_MENU_DST="/usr/share/luci/menu.d/luci-app-deskpeer-wol.json"
LUCI_ACL_DST="/usr/share/rpcd/acl.d/luci-app-deskpeer-wol.json"
LUCI_VIEW_DIR="/www/luci-static/resources/view/deskpeer-wol"
LUCI_VIEW_DST="${LUCI_VIEW_DIR}/overview.js"
CFG_DIR="/etc/deskpeer"
CFG_FILE="${CFG_DIR}/agent.json"
SESSION_FILE="${CFG_DIR}/session.json"
IDENTITY_FILE="${CFG_DIR}/identity.json"
LOG_FILE="/tmp/deskpeer-wol.log"

OPT_URL="${DESKPEER_URL:-}"
OPT_EMAIL="${DESKPEER_EMAIL:-}"
OPT_IFACE="${DESKPEER_WOL_IFACE:-}"
OPT_NAME="${DESKPEER_DEVICE_NAME:-}"
OPT_VERSION="${DESKPEER_VERSION:-}"
OPT_GH_PROXY="${DESKPEER_GH_PROXY:-${GITHUB_PROXY:-}}"
OPT_NO_LOGIN=0
OPT_UNINSTALL=0

usage() {
	cat <<'EOF'
Usage: install-openwrt.sh [options]
  --email <email>       DeskPeer account email
  --url <url>           Signaling server URL (optional)
  --iface <ifname>      LAN interface for WoL (default: br-lan when present)
  --name <name>         Device display name (default: router hostname)
  --version <vX.Y.Z>    Install a specific release version (default: latest)
  --gh-proxy <prefix>   GitHub mirror prefix (e.g. https://ghfast.top/)
  --no-login            Skip interactive login step
  --uninstall           Remove DeskPeer WoL relay service & binary
  -h, --help            Show this help
EOF
}

while [ $# -gt 0 ]; do
	case "$1" in
		--email)
			[ $# -ge 2 ] || { echo "error: --email requires a value" >&2; exit 2; }
			OPT_EMAIL="$2"; shift 2 ;;
		--email=*)
			OPT_EMAIL="${1#--email=}"; shift ;;
		--url)
			[ $# -ge 2 ] || { echo "error: --url requires a value" >&2; exit 2; }
			OPT_URL="$2"; shift 2 ;;
		--url=*)
			OPT_URL="${1#--url=}"; shift ;;
		--iface)
			[ $# -ge 2 ] || { echo "error: --iface requires a value" >&2; exit 2; }
			OPT_IFACE="$2"; shift 2 ;;
		--iface=*)
			OPT_IFACE="${1#--iface=}"; shift ;;
		--name)
			[ $# -ge 2 ] || { echo "error: --name requires a value" >&2; exit 2; }
			OPT_NAME="$2"; shift 2 ;;
		--name=*)
			OPT_NAME="${1#--name=}"; shift ;;
		--version)
			[ $# -ge 2 ] || { echo "error: --version requires a value" >&2; exit 2; }
			OPT_VERSION="$2"; shift 2 ;;
		--version=*)
			OPT_VERSION="${1#--version=}"; shift ;;
		--gh-proxy)
			[ $# -ge 2 ] || { echo "error: --gh-proxy requires a value" >&2; exit 2; }
			OPT_GH_PROXY="$2"; shift 2 ;;
		--gh-proxy=*)
			OPT_GH_PROXY="${1#--gh-proxy=}"; shift ;;
		--no-login)
			OPT_NO_LOGIN=1; shift ;;
		--uninstall)
			OPT_UNINSTALL=1; shift ;;
		-h|--help)
			usage; exit 0 ;;
		*)
			echo "error: unknown option: $1" >&2
			usage >&2
			exit 2 ;;
	esac
done

normalize_proxy() {
	p="$1"
	[ -z "$p" ] && return 0
	case "$p" in
		*/) printf '%s' "$p" ;;
		*)  printf '%s/' "$p" ;;
	esac
}

gh_url() {
	raw="$1"
	prefix="$(normalize_proxy "$OPT_GH_PROXY")"
	printf '%s%s' "$prefix" "$raw"
}

http_get_file() {
	url="$1"
	dst="$2"
	if command -v curl >/dev/null 2>&1; then
		curl -fL --retry 2 --connect-timeout 15 -o "$dst" "$url"
	elif command -v wget >/dev/null 2>&1; then
		wget -O "$dst" "$url"
	else
		echo "error: curl or wget is required" >&2
		exit 1
	fi
}

resolve_latest_tag() {
	if [ -n "$OPT_VERSION" ]; then
		case "$OPT_VERSION" in
			v*) printf '%s' "$OPT_VERSION" ;;
			*)  printf 'v%s' "$OPT_VERSION" ;;
		esac
		return 0
	fi
	latest_url="https://github.com/${REPO}/releases/latest"
	api_url="https://api.github.com/repos/${REPO}/releases/latest"
	tag=""
	if command -v curl >/dev/null 2>&1; then
		# Try direct GitHub redirect/API first, then fall back to --gh-proxy if configured.
		for try_url in "$latest_url" "$(gh_url "$latest_url")"; do
			eff="$(curl -fsSLI -o /dev/null -w '%{url_effective}' --connect-timeout 15 "$try_url" 2>/dev/null || true)"
			tag="$(printf '%s' "$eff" | sed -n 's#.*/releases/tag/\([^/?#]*\).*#\1#p')"
			[ -n "$tag" ] && break
		done
		if [ -z "$tag" ]; then
			for try_api in "$api_url" "$(gh_url "$api_url")"; do
				api_json="$(curl -fsSL --connect-timeout 15 "$try_api" 2>/dev/null || true)"
				tag="$(printf '%s' "$api_json" | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)"
				[ -n "$tag" ] && break
			done
		fi
	elif command -v wget >/dev/null 2>&1; then
		for try_api in "$api_url" "$(gh_url "$api_url")"; do
			api_json="$(wget -qO- "$try_api" 2>/dev/null || true)"
			tag="$(printf '%s' "$api_json" | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)"
			[ -n "$tag" ] && break
		done
	else
		echo "error: curl or wget is required" >&2
		exit 1
	fi
	if [ -z "$tag" ]; then
		echo "error: could not determine latest DeskPeer release tag (try --version vX.Y.Z or --gh-proxy)" >&2
		exit 1
	fi
	printf '%s' "$tag"
}

detect_arch() {
	m="$(uname -m)"
	case "$m" in
		x86_64|amd64)  printf 'amd64' ;;
		aarch64|arm64) printf 'arm64' ;;
		*)
			echo "error: unsupported router CPU architecture '${m}' (supported: x86_64/amd64, aarch64/arm64)" >&2
			exit 1 ;;
	esac
}

detect_lan_iface() {
	if [ -n "$OPT_IFACE" ]; then
		printf '%s' "$OPT_IFACE"
		return 0
	fi
	if [ -d /sys/class/net/br-lan ]; then
		printf 'br-lan'
		return 0
	fi
	if command -v ip >/dev/null 2>&1 && ip link show br-lan >/dev/null 2>&1; then
		printf 'br-lan'
		return 0
	fi
	printf ''
}

detect_device_name() {
	if [ -n "$OPT_NAME" ]; then
		printf '%s' "$OPT_NAME"
		return 0
	fi
	if command -v uci >/dev/null 2>&1; then
		h="$(uci -q get system.@system[0].hostname 2>/dev/null || true)"
		if [ -n "$h" ]; then
			printf '%s' "$h"
			return 0
		fi
	fi
	h="$(hostname 2>/dev/null || true)"
	if [ -n "$h" ] && [ "$h" != "localhost" ]; then
		printf '%s' "$h"
		return 0
	fi
	printf 'iStoreOS'
}

write_init_script() {
	cat <<'EOF' > "$INIT_DST"
#!/bin/sh /etc/rc.common
# OpenWrt / iStoreOS procd init script for DeskPeer Wake-on-LAN relay daemon.

START=95
STOP=10
USE_PROCD=1

PROG=/usr/bin/deskpeer-agent
CONFIG_DIR=/etc/deskpeer
CONFIG_FILE=/etc/deskpeer/agent.json

start_service() {
	[ -x "$PROG" ] || return 1
	[ -s "$CONFIG_DIR/session.json" ] || return 0
	mkdir -p "$CONFIG_DIR"
	procd_open_instance deskpeer_wol
	if [ -f "$CONFIG_FILE" ]; then
		procd_set_param command "$PROG" --wol-relay --config "$CONFIG_FILE"
		procd_set_param file "$CONFIG_FILE"
	else
		procd_set_param command "$PROG" --wol-relay
	fi
	procd_set_param env \
		HOME="$CONFIG_DIR" \
		XDG_CONFIG_HOME="$CONFIG_DIR" \
		DESKPEER_SESSION_PATH="$CONFIG_DIR/session.json" \
		DESKPEER_IDENTITY_PATH="$CONFIG_DIR/identity.json" \
		DESKPEER_LOG_FILE="/tmp/deskpeer-wol.log" \
		DESKPEER_STATUS_FILE="/tmp/deskpeer-wol.state" \
		DESKPEER_REPLACE_LOCK_MODE="force"
	procd_set_param respawn 300 15 0
	procd_set_param stdout 1
	procd_set_param stderr 1
	procd_close_instance
}

service_triggers() {
	procd_add_reload_trigger "network"
}
EOF
	chmod 0755 "$INIT_DST"
}

flush_luci_and_rpcd() {
	rm -rf /tmp/luci-indexcache* /tmp/luci-modulecache 2>/dev/null || true
	if [ -x /etc/init.d/rpcd ]; then
		/etc/init.d/rpcd reload >/dev/null 2>&1 || /etc/init.d/rpcd restart >/dev/null 2>&1 || true
	fi
}

install_luci_ui() {
	luci_src="$1"
	if [ ! -d /www/luci-static/resources/view ] && [ ! -d /usr/share/luci/menu.d ]; then
		echo "==> LuCI web UI not detected; skipping web management page."
		return 0
	fi
	if [ ! -f "${luci_src}/menu.json" ] || [ ! -f "${luci_src}/acl.json" ] || [ ! -f "${luci_src}/overview.js" ]; then
		echo "==> LuCI assets not found in ${luci_src}; skipping web management page."
		return 0
	fi
	mkdir -p /usr/share/luci/menu.d /usr/share/rpcd/acl.d /usr/libexec/rpcd "$LUCI_VIEW_DIR"
	cp "${luci_src}/menu.json" "$LUCI_MENU_DST"
	cp "${luci_src}/acl.json" "$LUCI_ACL_DST"
	cp "${luci_src}/overview.js" "$LUCI_VIEW_DST"
	chmod 0644 "$LUCI_MENU_DST" "$LUCI_ACL_DST" "$LUCI_VIEW_DST"
	cat <<'EOF' > "$RPCD_DST"
#!/bin/sh
exec /usr/bin/deskpeer-agent rpcd "$@"
EOF
	chmod 0755 "$RPCD_DST"
	flush_luci_and_rpcd
	LUCI_INSTALLED=1
	echo "==> Installed LuCI web UI: Services -> DeskPeer 唤醒网关"
}

do_uninstall() {
	echo "==> Uninstalling DeskPeer Wake-on-LAN relay..."
	if [ -x "$INIT_DST" ]; then
		"$INIT_DST" stop >/dev/null 2>&1 || true
		"$INIT_DST" disable >/dev/null 2>&1 || true
		rm -f "$INIT_DST"
	fi
	rm -f "$BIN_DST" "$LOG_FILE" "$RPCD_DST" "$LUCI_MENU_DST" "$LUCI_ACL_DST"
	rm -rf "$LUCI_VIEW_DIR"
	flush_luci_and_rpcd
	echo "Removed ${BIN_DST}, ${INIT_DST}, and LuCI web UI files."
	echo "Saved credentials/config in ${CFG_DIR} were preserved (run 'rm -rf ${CFG_DIR}' to delete them too)."
}

if [ "$OPT_UNINSTALL" = "1" ]; then
	do_uninstall
	exit 0
fi

# Stop existing service cleanly before replacing binary.
if [ -x "$INIT_DST" ]; then
	"$INIT_DST" stop >/dev/null 2>&1 || true
fi

mkdir -p /usr/bin /etc/init.d "$CFG_DIR"

# Support both local extracted tarball execution (including `sh install-openwrt.sh`) and online curl/wget execution.
SCRIPT_DIR=""
if [ -f "$0" ]; then
	case "$0" in
		*/*) SCRIPT_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" 2>/dev/null && pwd || true)" ;;
		*)   SCRIPT_DIR="$(pwd)" ;;
	esac
fi

TMP_DIR=""
cleanup() {
	[ -n "$TMP_DIR" ] && rm -rf "$TMP_DIR"
}
trap cleanup EXIT INT TERM

LUCI_SRC=""
LUCI_INSTALLED=0

verify_staged_binary() {
	cand="$1"
	if ! HOME="$CFG_DIR" \
		XDG_CONFIG_HOME="$CFG_DIR" \
		DESKPEER_SESSION_PATH="$SESSION_FILE" \
		DESKPEER_IDENTITY_PATH="$IDENTITY_FILE" \
		"$cand" status --json >/dev/null 2>&1; then
		echo "error: staged deskpeer-agent binary cannot execute on this router (possible libc/architecture mismatch); preserving existing installation" >&2
		rm -f "$cand"
		if [ -x "$BIN_DST" ] && [ -x "$INIT_DST" ] && [ -s "$SESSION_FILE" ]; then
			"$INIT_DST" start >/dev/null 2>&1 || true
		fi
		exit 1
	fi
}

if [ -n "$SCRIPT_DIR" ] && [ -f "${SCRIPT_DIR}/deskpeer-agent" ]; then
	echo "==> Installing local deskpeer-agent binary from ${SCRIPT_DIR}..."
	cp "${SCRIPT_DIR}/deskpeer-agent" "${BIN_DST}.new"
	chmod 0755 "${BIN_DST}.new"
	verify_staged_binary "${BIN_DST}.new"
	mv "${BIN_DST}.new" "$BIN_DST"
	if [ -d "${SCRIPT_DIR}/luci" ]; then
		LUCI_SRC="${SCRIPT_DIR}/luci"
	fi
else
	ARCH="$(detect_arch)"
	TAG="$(resolve_latest_tag)"
	VER="${TAG#v}"
	ASSET="deskpeer-agent-${VER}-linux-${ARCH}.tar.gz"
	TARBALL_URL="$(gh_url "https://github.com/${REPO}/releases/download/${TAG}/${ASSET}")"
	SUMS_URL="$(gh_url "https://github.com/${REPO}/releases/download/${TAG}/SHA256SUMS")"

	TMP_DIR="/tmp/deskpeer-openwrt.$$"
	mkdir -p "$TMP_DIR"

	echo "==> Downloading DeskPeer ${TAG} (${ARCH})..."
	http_get_file "$TARBALL_URL" "${TMP_DIR}/${ASSET}"

	if command -v sha256sum >/dev/null 2>&1; then
		if ! http_get_file "$SUMS_URL" "${TMP_DIR}/SHA256SUMS" 2>/dev/null; then
			echo "error: failed to download SHA256SUMS for ${TAG}; aborting unverified install" >&2
			exit 1
		fi
		want_sum="$(awk -v a="$ASSET" '{f=$2; sub(/^\*/, "", f); if (f == a) {print $1; exit}}' "${TMP_DIR}/SHA256SUMS")"
		if [ -z "$want_sum" ]; then
			echo "error: SHA256SUMS does not contain an entry for ${ASSET}" >&2
			exit 1
		fi
		got_sum="$(sha256sum "${TMP_DIR}/${ASSET}" | awk '{print $1}')"
		if [ "$got_sum" != "$want_sum" ]; then
			echo "error: SHA-256 checksum mismatch for ${ASSET}" >&2
			exit 1
		fi
		echo "==> Verified SHA-256 checksum."
	fi

	echo "==> Extracting deskpeer-agent & LuCI UI (skipping FFmpeg to save router flash)..."
	ROOT_ENTRY="deskpeer-agent-${VER}-linux-${ARCH}"
	MEMBER_BIN="${ROOT_ENTRY}/deskpeer-agent"
	MEMBER_LUCI="${ROOT_ENTRY}/luci"
	# List explicit files so BusyBox tar (no recursive directory matching) extracts all LuCI assets without unpacking FFmpeg.
	tar -xzf "${TMP_DIR}/${ASSET}" -C "$TMP_DIR" \
		"$MEMBER_BIN" \
		"${MEMBER_LUCI}/menu.json" \
		"${MEMBER_LUCI}/acl.json" \
		"${MEMBER_LUCI}/overview.js" 2>/dev/null || true
	if [ ! -f "${TMP_DIR}/${MEMBER_BIN}" ]; then
		tar -xzf "${TMP_DIR}/${ASSET}" -C "$TMP_DIR" "$MEMBER_BIN" 2>/dev/null || tar -xzf "${TMP_DIR}/${ASSET}" -C "$TMP_DIR"
	fi
	if [ ! -f "${TMP_DIR}/${MEMBER_BIN}" ]; then
		echo "error: deskpeer-agent binary not found inside ${ASSET}" >&2
		exit 1
	fi
	# Stage on target filesystem before atomic rename to avoid cross-FS ETXTBSY while rpcd/LuCI polls.
	cp "${TMP_DIR}/${MEMBER_BIN}" "${BIN_DST}.new"
	chmod 0755 "${BIN_DST}.new"
	verify_staged_binary "${BIN_DST}.new"
	mv "${BIN_DST}.new" "$BIN_DST"
	if [ -f "${TMP_DIR}/${MEMBER_LUCI}/overview.js" ]; then
		LUCI_SRC="${TMP_DIR}/${MEMBER_LUCI}"
	fi
fi

write_init_script
if [ -n "$LUCI_SRC" ]; then
	install_luci_ui "$LUCI_SRC"
fi

LAN_IFACE="$(detect_lan_iface)"
DEV_NAME="$(detect_device_name)"

echo "==> Installed ${BIN_DST} and ${INIT_DST}"
echo "    Device Name: ${DEV_NAME}"
if [ -n "$LAN_IFACE" ]; then
	echo "    WoL Iface:   ${LAN_IFACE}"
else
	echo "    WoL Iface:   auto (all active LAN interfaces)"
fi

NEED_LOGIN=1
if [ "$OPT_NO_LOGIN" = "1" ]; then
	NEED_LOGIN=0
elif [ -s "$SESSION_FILE" ] && [ -s "$CFG_FILE" ] && [ -z "$OPT_EMAIL" ]; then
	echo "==> Existing DeskPeer session found in ${CFG_DIR}; keeping current login (pass --email to re-sign in)."
	NEED_LOGIN=0
fi

if [ "$NEED_LOGIN" = "1" ]; then
	echo
	echo "==> Sign in to enroll this router as a DeskPeer Wake-on-LAN gateway:"
	set -- login --wol-relay --device-name "$DEV_NAME" --write-config "$CFG_FILE"
	if [ -n "$LAN_IFACE" ]; then
		set -- "$@" --wol-iface "$LAN_IFACE"
	fi
	if [ -n "$OPT_URL" ]; then
		set -- "$@" --url "$OPT_URL"
	fi
	if [ -n "$OPT_EMAIL" ]; then
		set -- "$@" --email "$OPT_EMAIL"
	fi

	if [ -t 0 ]; then
		HOME="$CFG_DIR" \
		XDG_CONFIG_HOME="$CFG_DIR" \
		DESKPEER_SESSION_PATH="$SESSION_FILE" \
		DESKPEER_IDENTITY_PATH="$IDENTITY_FILE" \
		"$BIN_DST" "$@"
	elif [ -r /dev/tty ]; then
		HOME="$CFG_DIR" \
		XDG_CONFIG_HOME="$CFG_DIR" \
		DESKPEER_SESSION_PATH="$SESSION_FILE" \
		DESKPEER_IDENTITY_PATH="$IDENTITY_FILE" \
		"$BIN_DST" "$@" </dev/tty
	else
		echo "==> Non-interactive shell detected; skipping CLI sign-in."
	fi
fi

if [ -s "$SESSION_FILE" ]; then
	echo "==> Enabling and starting deskpeer-wol service..."
	"$INIT_DST" enable
	"$INIT_DST" restart 2>/dev/null || "$INIT_DST" start
	sleep 2
	if ! "$INIT_DST" running >/dev/null 2>&1; then
		echo "error: deskpeer-wol service is not running after start; inspect ${LOG_FILE}" >&2
		exit 1
	fi
	echo
	echo "DeskPeer Wake-on-LAN gateway is running!"
	if [ "$LUCI_INSTALLED" = "1" ]; then
		echo "  Web UI:    OpenWrt / iStoreOS -> Services -> DeskPeer 唤醒网关 (refresh page)"
	fi
	echo "  Config:    ${CFG_FILE}"
	echo "  Log:       ${LOG_FILE}"
	echo "  Status:    /etc/init.d/deskpeer-wol status"
	echo "  Uninstall: curl -fsSL https://raw.githubusercontent.com/${REPO}/main/deploy/linux-agent/install-openwrt.sh | sh -s -- --uninstall"
else
	echo
	if [ "$LUCI_INSTALLED" = "1" ]; then
		echo "Installed! Refresh your iStoreOS / OpenWrt web UI and open Services -> DeskPeer 唤醒网关 to sign in and start."
	else
		echo "Binary installed. Complete login once, then run:"
		echo "  /etc/init.d/deskpeer-wol enable && /etc/init.d/deskpeer-wol start"
	fi
fi

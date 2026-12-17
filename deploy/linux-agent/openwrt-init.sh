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

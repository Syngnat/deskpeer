#!/usr/bin/env bash
set -euo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
HOST_OS="$(go env GOHOSTOS 2>/dev/null || true)"
if [[ -n "$HOST_OS" ]]; then
  export GOOS="$HOST_OS"
fi
exec go run "$SCRIPT_DIR/verify_ctl.go" "$@"

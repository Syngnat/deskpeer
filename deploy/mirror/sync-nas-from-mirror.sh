#!/usr/bin/env bash
# Pull newest DeskPeer release assets from the primary mirror host onto a local
# NAS archive, verify SHA256SUMS, refresh latest/ pointers, and prune old tags.
#
# Required env:
#   DESKPEER_MIRROR_BASE_URL  e.g. https://<mirror-host>:8443
#   DESKPEER_NAS_ROOT         e.g. /srv/deskpeer-mirror/Syngnat
# Optional env:
#   DESKPEER_NAS_KEEP_TAGS    number of releases to retain (default: 5)
#   DESKPEER_NAS_LOCK         lock file path (default: /tmp/deskpeer-nas-sync.lock)
set -euo pipefail

BASE="${DESKPEER_MIRROR_BASE_URL:?DESKPEER_MIRROR_BASE_URL is required (e.g. https://<mirror-host>:8443)}"
BASE="${BASE%/}"
ROOT="${DESKPEER_NAS_ROOT:?DESKPEER_NAS_ROOT is required (e.g. /srv/deskpeer-mirror/Syngnat)}"
KEEP_TAGS="${DESKPEER_NAS_KEEP_TAGS:-5}"
LOCK="${DESKPEER_NAS_LOCK:-/tmp/deskpeer-nas-sync.lock}"

exec 9>"$LOCK"
flock -n 9 || exit 0

manifest="$(curl -fsS --connect-timeout 8 --max-time 15 "$BASE/Syngnat/deskpeer-updates/releases/latest/download/update-windows-amd64.json" 2>/dev/null || true)"
version="$(printf '%s' "$manifest" | sed -nE 's/.*"version"[[:space:]]*:[[:space:]]*"v?([0-9]+\.[0-9]+\.[0-9]+[^"]*)".*/\1/p' | head -n 1)"
if [ -z "$version" ]; then
  exit 0
fi
tag="v${version}"

if [ -f "$ROOT/deskpeer-updates/releases/download/$tag/.synced" ] && [ -f "$ROOT/deskpeer/releases/download/$tag/.synced" ]; then
  exit 0
fi

echo "[$(date '+%F %T')] syncing new DeskPeer release $tag from primary mirror (keep=$KEEP_TAGS)"

sync_repo() {
  local repo="$1"
  local dir="$ROOT/$repo/releases/download/$tag"
  mkdir -p "$dir"

  curl -fsS --retry 3 --connect-timeout 15 --max-time 60 \
    -o "$dir/SHA256SUMS.tmp" "$BASE/Syngnat/$repo/releases/download/$tag/SHA256SUMS"
  mv -f "$dir/SHA256SUMS.tmp" "$dir/SHA256SUMS"

  local extras=""
  if [ "$repo" = "deskpeer" ]; then
    extras="mobile-release.json"
  else
    extras="update-windows-amd64.json update-windows-arm64.json update-darwin-amd64.json update-darwin-arm64.json update-linux-amd64.json update-agent-linux-amd64.json update-agent-linux-arm64.json install.sh install.ps1"
  fi

  local files
  files="$(awk '{print $2}' "$dir/SHA256SUMS" | sed 's/^\*//')"
  for f in $files $extras; do
    [ -z "$f" ] && continue
    local dst="$dir/$f"
    if [ -s "$dst" ]; then
      continue
    fi
    local tmp="$dst.part"
    if curl -fsS --retry 3 --retry-delay 2 --connect-timeout 15 --max-time 300 \
         -o "$tmp" "$BASE/Syngnat/$repo/releases/download/$tag/$f"; then
      mv -f "$tmp" "$dst"
    else
      rm -f "$tmp"
    fi
  done

  (cd "$dir" && sha256sum -c SHA256SUMS >/dev/null)
  touch "$dir/.synced"
}

sync_repo deskpeer
sync_repo deskpeer-updates

mkdir -p "$ROOT/deskpeer/releases/latest/download" "$ROOT/deskpeer-updates/releases/latest/download"
for f in SHA256SUMS mobile-release.json; do
  [ -f "$ROOT/deskpeer/releases/download/$tag/$f" ] && cp -f "$ROOT/deskpeer/releases/download/$tag/$f" "$ROOT/deskpeer/releases/latest/download/$f"
done
for f in "$ROOT/deskpeer-updates/releases/download/$tag"/update-*.json \
         "$ROOT/deskpeer-updates/releases/download/$tag"/SHA256SUMS \
         "$ROOT/deskpeer-updates/releases/download/$tag"/install.sh \
         "$ROOT/deskpeer-updates/releases/download/$tag"/install.ps1; do
  [ -f "$f" ] && cp -f "$f" "$ROOT/deskpeer-updates/releases/latest/download/"
done

for repo in deskpeer deskpeer-updates; do
  (
    cd "$ROOT/$repo/releases/download" 2>/dev/null || exit 0
    ls -1d v* 2>/dev/null | sort -rV | tail -n +$((KEEP_TAGS + 1)) | while read -r old; do
      [ -n "$old" ] && rm -rf -- "$old"
    done
  )
done

chmod -R a+rX "$ROOT"
echo "[$(date '+%F %T')] synced $tag successfully (keeping newest $KEEP_TAGS releases)"

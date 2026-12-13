#!/usr/bin/env bash
# Sync DeskPeer release assets to the Alibaba-ShenZhen download mirror.
#
# The mirror keeps GitHub's path layout verbatim:
#   https://<mirror>/<owner>/<repo>/releases/download/<tag>/<asset>
#   https://<mirror>/<owner>/<repo>/releases/latest/download/<asset>
# so clients only rewrite the host (github.com -> mirror) and fall back to GitHub
# whenever the mirror is missing an asset or is unreachable.
#
# Requirements: gh (authenticated), rsync, an SSH host alias for the mirror.
# Usage:
#   bash deploy/mirror/sync-deskpeer-mirror.sh            # newest published release
#   bash deploy/mirror/sync-deskpeer-mirror.sh v0.1.8     # explicit tag
# Env:
#   DESKPEER_MIRROR_HOST   ssh alias (default: Alibaba-ShenZhen)
#   DESKPEER_MIRROR_ROOT   remote root  (default: /srv/deskpeer-mirror/Syngnat)
set -euo pipefail

REPOS=(deskpeer deskpeer-updates)
HOST="${DESKPEER_MIRROR_HOST:-Alibaba-ShenZhen}"
ROOT="${DESKPEER_MIRROR_ROOT:-/srv/deskpeer-mirror/Syngnat}"
SSH_OPTS="${SSH_OPTS:--o ConnectTimeout=15 -o ServerAliveInterval=30 -o ServerAliveCountMax=3}"
ssh_mirror() { ssh $SSH_OPTS "$HOST" "$@"; }
rsync_mirror() { rsync -a --partial --inplace -e "ssh $SSH_OPTS" "$@"; }

# Optional two-hop staging: when DESKPEER_MIRROR_STAGE_HOST is set, assets are first
# pushed to a staging box that is fast to reach from the uploader (e.g. a HK BGP VPS
# for GitHub runners, which have ~250ms RTT + heavy reordering to mainland China),
# then the staging box rsyncs them to the mirror over a low-RTT HK->Shenzhen path.
# The staging box needs: rsync installed, this script at /root/sync-deskpeer-mirror.sh,
# and an SSH alias named by $HOST (default Alibaba-ShenZhen) with key access to the mirror.
STAGE_HOST="${DESKPEER_MIRROR_STAGE_HOST:-}"
STAGE_DIR_BASE="${DESKPEER_MIRROR_STAGE_DIR:-/root/deskpeer-stage}"
STAGE_SSH_OPTS="${DESKPEER_MIRROR_STAGE_SSH_OPTS:--o ConnectTimeout=15 -o ServerAliveInterval=30 -o ServerAliveCountMax=3}"
stage_ssh() { ssh $STAGE_SSH_OPTS "$STAGE_HOST" "$@"; }

resolve_tag() {
  if [[ $# -ge 1 && -n "${1:-}" && "$1" != "latest" ]]; then
    printf '%s\n' "$1"
    return
  fi
  gh release view --repo Syngnat/deskpeer-updates --json tagName,isDraft,isPrerelease \
    -q 'select(.isDraft == false and .isPrerelease == false) | .tagName'
}

publish_assets() {
  # Runs on whatever host holds the downloaded assets in $work; pushes them to the
  # mirror in parallel per-file streams, refreshes latest pointers, prunes old tags.
  ssh_mirror "mkdir -p '$ROOT/deskpeer/releases/download/$tag' '$ROOT/deskpeer-updates/releases/download/$tag' '$ROOT/deskpeer/releases/latest/download' '$ROOT/deskpeer-updates/releases/latest/download'"

  local parallel="${DESKPEER_MIRROR_PARALLEL:-8}"
  for repo in "${REPOS[@]}"; do
    echo "==> uploading $repo assets (x$parallel parallel streams)"
    # One rsync per file in parallel: a single SSH/rsync stream across a high-RTT,
    # high-loss path collapses to KB/s and never finishes inside the job timeout;
    # N parallel streams multiply the effective throughput. --partial --inplace keeps
    # resumability across retries.
    ( cd "$work/$repo" && ls -1 ) | xargs -P "$parallel" -I{} rsync -a --partial --inplace --whole-file -e "ssh $SSH_OPTS" "$work/$repo/{}" "$HOST:$ROOT/$repo/releases/download/$tag/{}"
  done

  # `releases/latest/download` is what the desktop updater and install scripts hit.
  # Only the rolling metadata is refreshed; versioned assets stay in their tag dir.
  echo "==> refreshing latest pointers"
  rsync_mirror \
    --include 'update-*.json' --include 'SHA256SUMS' --include 'install.sh' --include 'install.ps1' \
    --exclude '*' \
    "$work/deskpeer-updates/" "$HOST:$ROOT/deskpeer-updates/releases/latest/download/"

  rsync_mirror \
    --include 'SHA256SUMS' --include 'mobile-release.json' --exclude '*' \
    "$work/deskpeer/" "$HOST:$ROOT/deskpeer/releases/latest/download/"

  # The mirror host is a 40 GB box that GoNavi already uses as a CDN origin, so
  # keep only the newest KEEP_TAGS releases and drop everything older.
  local keep="${DESKPEER_MIRROR_KEEP_TAGS:-2}"
  for repo in "${REPOS[@]}"; do
    ssh_mirror "cd '$ROOT/$repo/releases/download' 2>/dev/null || exit 0
      ls -1dt v* 2>/dev/null | tail -n +$((keep + 1)) | while read -r old; do
        rm -rf -- \"\$old\"
      done"
  done

  ssh_mirror "chown -R www-data:www-data '$ROOT' && chmod -R a+rX '$ROOT' && du -sh '$ROOT'"
  echo "==> done: $tag (keeping newest $keep releases)"
  echo "    https://<mirror>/Syngnat/deskpeer-updates/releases/latest/download/update-<os>-<arch>.json"
}

# --publish-only TAG DIR: staging mode. Assets already downloaded to DIR on this host;
# push them to the mirror, then delete DIR (staging cleanup).
if [ "${1:-}" = "--publish-only" ]; then
  tag="$2"
  work="$3"
  if [ -z "$tag" ] || [ -z "$work" ] || [ ! -d "$work" ]; then
    echo "usage: $0 --publish-only <tag> <staged-dir>" >&2
    exit 2
  fi
  publish_assets
  rm -rf "$work"
  exit 0
fi

tag="$(resolve_tag "${1:-}")"
if [[ -z "$tag" ]]; then
  echo "error: could not resolve a published release tag" >&2
  exit 1
fi
echo "==> mirroring $tag to $HOST:$ROOT"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

for repo in "${REPOS[@]}"; do
  echo "==> downloading Syngnat/$repo $tag"
  mkdir -p "$work/$repo"
  gh release download "$tag" --repo "Syngnat/$repo" --dir "$work/$repo" --clobber
done

if [ -n "$STAGE_HOST" ]; then
  echo "==> staging $tag to $STAGE_HOST:$STAGE_DIR_BASE/$tag"
  stage_ssh "mkdir -p '$STAGE_DIR_BASE/$tag'"
  parallel="${DESKPEER_MIRROR_PARALLEL:-8}"
  for repo in "${REPOS[@]}"; do
    stage_ssh "mkdir -p '$STAGE_DIR_BASE/$tag/$repo'"
    ( cd "$work/$repo" && ls -1 ) | xargs -P "$parallel" -I{} rsync -a --partial --inplace --whole-file -e "ssh $STAGE_SSH_OPTS" "$work/$repo/{}" "$STAGE_HOST:$STAGE_DIR_BASE/$tag/$repo/{}"
  done
  # copy this script so the staging box can run the publish phase itself
  scp -q "$0" "$STAGE_HOST:/root/sync-deskpeer-mirror.sh"
  stage_ssh "bash /root/sync-deskpeer-mirror.sh --publish-only '$tag' '$STAGE_DIR_BASE/$tag'"
  exit 0
fi

publish_assets

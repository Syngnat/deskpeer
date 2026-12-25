---
name: deskpeer-release-workflow
description: >-
  Sync DeskPeer versions across all 6 release locations, write user-facing CHANGELOG highlights,
  create Ready PRs with falsifiable verification evidence and CI Gate auto-merge, and trigger or
  monitor unified release.yml builds across Syngnat/deskpeer and Syngnat/deskpeer-updates.
  Activate whenever the user says '发版', '发新版本', '同步版本号', '提PR', '合入main', '监测CI',
  '触发release', or edits release versions / CHANGELOG.md in DeskPeer.
---

# DeskPeer Release & PR Workflow

## 1. PR Creation & Auto-Merge Rules

- Run local preflight BEFORE pushing:
  ```bash
  go test -count=1 ./internal/repoguard
  bash tools/verify-local.sh
  ```
- Commit format: `emoji type(scope): 中文描述` (e.g. `🐛 fix(desktop,windows): ...`, `🔖 release(vX.Y.Z): 同步 X.Y.Z 版本号与更新日志`).
- PR body MUST follow `.github/pull_request_template.md`, including:
  - Falsifiable evidence: **old code FAIL** command + key output, and **new code PASS** command + key output.
  - Explicit list of **unrun checks** (e.g., macOS/iOS real-device or Xcode when working on Windows).
- Owner-requested PRs: create as **Ready (non-Draft)** and enable auto-merge immediately:
  ```bash
  gh pr merge --auto --merge
  ```
- Unattended / scheduled loop PRs (`docs/agents/loops.md`): MUST remain **Draft** and NEVER auto-merge or trigger release.

## 2. Six-Place Version Sync Contract (Guarded by `TestReleaseVersionSyncContract`)

Every release MUST update all 6 locations in the same commit with identical semver `X.Y.Z` and strictly increasing integer build/versionCode:

1. `mygo.json` → `"version": "X.Y.Z"`
2. `android/app/build.gradle.kts` → `versionName = "X.Y.Z"` and strictly incremented `versionCode = N`
3. `internal/server/server.go` → `const Version = "X.Y.Z"`
4. `internal/buildinfo/version.go` → `const Version = "X.Y.Z"`
5. `ios/project.yml` → `MARKETING_VERSION: "X.Y.Z"` and `CURRENT_PROJECT_VERSION: "N"` (matching Android `versionCode`)
6. `CHANGELOG.md` → exact heading `## X.Y.Z`

Verify immediately with:
```bash
go test -count=1 ./internal/repoguard -run TestReleaseVersionSyncContract
```

## 3. User-Facing `CHANGELOG.md` Contract (Guarded by `TestChangelogUserFacingContract`)

- `### 中文` and `### English` render directly inside Desktop (12T + N4), Android, and iOS in-app update dialogs for **end users**.
- Keep each bullet concise (≤ 120 CJK chars / ≤ 220 Latin chars), starting with `新增：` / `优化：` / `修复：` / `安全：` (`New:` / `Improved:` / `Fixed:` / `Security:`).
- **NEVER** put backticked symbols (`` `...` ``), source file paths (`*.go`, `*.kt`, `*.swift`, `internal/...`), OS API constants, or nested technical sub-bullets inside `### 中文` / `### English`.
- Put engineering/diagnostic notes under `#### 技术细节` / `#### Technical Details` (or leave them in PR body / `LESSONS.md`).

## 4. Triggering & Monitoring Unified Release

- **Hard gate**: NEVER trigger `release.yml` until `CI Gate` is green on the target `main` commit.
- NEVER run `android-release.yml` / `ios-release.yml` or create per-platform tags (`android-v*`, `server-v*`) to bypass unified `v<version>` releases.
- Trigger and watch:
  ```bash
  gh workflow run release.yml --repo Syngnat/deskpeer
  gh run watch --repo Syngnat/deskpeer
  ```
- Verify asset boundary after completion (`docs/release.md`):
  - `Syngnat/deskpeer` (`v<version>`): installers (`.exe`, `.dmg`, `.deb`, `.rpm`, `.apk`, unsigned `.ipa`, server `.zip`) + `SHA256SUMS`; NO `.tar.gz` / `update-*.json` / `install.*`.
  - `Syngnat/deskpeer-updates` (`v<version>`): `.tar.gz` signed update archives, `update-*.json`, `install.ps1`/`install.sh`, Linux `.deb`/`.rpm` + `SHA256SUMS`.
- **Signaling server rule (`L-012`)**: if `internal/server/` changed, deploy the updated `deskpeer-server` before or alongside shipping clients that depend on new server behavior.

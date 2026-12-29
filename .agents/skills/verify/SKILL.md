---
name: verify
description: "Drive and verify DeskPeer end to end across its real control-plane server (cmd/deskpeer-server), WebRTC file-transfer/resume pipeline (internal/agentapp + cmd/deskpeer), and MyGo native desktop UI (12T/N4/minimal). Use whenever proving a feature works, checking a fix against a live isolated instance, or running the maintained feature map."
---

# Verify DeskPeer

DeskPeer has three runnable verification surfaces in this repository:

1. **Primary live service surface — Control Plane (`cmd/deskpeer-server`)**: HTTP + WebSocket signaling, accounts, preferences, device fleet, remote-code sharing, guest sessions, and ICE config. Runs locally with zero external dependencies using SQLite in a disposable temp directory.
2. **Native Desktop UI & P2P Media/File Surface (`cmd/deskpeer`, `internal/agentapp`)**: MyGo native desktop UI (12T, N4, minimal — no WebView) driven headlessly via `ui.NewTester` and real in-memory WebRTC/Pion DataChannel harnesses (`test-drive`).
3. **Mobile Clients (`android/`, `ios/`)**: Verified via PR `CI Gate` when local Android SDK / JDK 17+ or Xcode is unavailable; never claim local proof for mobile builds that did not compile/run locally.

Read [`features/README.md`](./features/README.md) before driving a feature.

## Isolation Rules

- **Never touch production `DeskPeerService`** (Windows service / installed user instance) or default port `:8080`.
- Every run allocates an isolated port (`127.0.0.1:<ephemeral>`), a disposable `run_dir` (`<temp>/deskpeer-verify-run-<run-id>`), and a **separate** `evidence_dir` (`<temp>/deskpeer-verify-evidence/<run-id>` or caller-provided `--evidence-dir`).
- `verify-ctl launch` strips all parent `DESKPEER_*` environment variables so host dev/prod credentials or SMTP settings cannot leak into the verification run.
- Always invoke Go commands through the helper scripts (`verify-ctl.ps1` / `verify-ctl.sh`), which set session-scoped `GOOS=$(go env GOHOSTOS)` without modifying the user's persistent `go env`.

## Launch

Start a clean, isolated `deskpeer-server` instance from an empty SQLite database, wait for both the `READY: control plane listening` log line and `GET /healthz` HTTP `200`, and seed the baseline account (`verify@deskpeer.local`) and device (`Verify Workstation`) through real HTTP registration/device endpoints.

PowerShell (Windows):

```powershell
# Single-shell / interactive terminal:
$launch = .\.agents\skills\verify\scripts\verify-ctl.ps1 launch --run-id demo-01 | ConvertFrom-Json
$STATE = $launch.state_path
$EVIDENCE = $launch.evidence_dir

# Multi-turn agent runner on Windows (Job Object kills detached children on shell exit):
# Start this command as a background daemon (IsDaemon: true); state.json is written to
# "$env:TEMP\deskpeer-verify-run-demo-01\state.json" and the daemon exits cleanly when `cleanup` runs.
.\.agents\skills\verify\scripts\verify-ctl.ps1 launch --foreground --run-id demo-01
```

Bash (macOS / Linux / Git Bash):

```bash
LAUNCH_JSON=$(bash .agents/skills/verify/scripts/verify-ctl.sh launch --run-id demo-01)
STATE=$(printf '%s' "$LAUNCH_JSON" | python3 -c 'import json,sys; print(json.load(sys.stdin)["state_path"])')
EVIDENCE=$(printf '%s' "$LAUNCH_JSON" | python3 -c 'import json,sys; print(json.load(sys.stdin)["evidence_dir"])')
```

Pass `--evidence-dir <absolute-path>` to place proof artifacts in a specific directory (must not be inside `run_dir`). Pass `--port <port>` only when a fixed port is required; default `--port 0` avoids collisions across concurrent runs.

Ready condition verified by `launch`:
- `server.log` contains `READY: control plane listening`.
- `GET /healthz` returns HTTP `200` with `{"status":"ok","service":"deskpeer-server","version":"<ver>"}`.
- Baseline user `verify@deskpeer.local` (`POST /api/v1/auth/register`) and baseline target device `Verify Workstation` (`POST /api/v1/devices`) exist and are readable.

## Doctor

Run this read-only check before driving any feature and whenever something looks wrong:

```powershell
# PowerShell
.\.agents\skills\verify\scripts\verify-ctl.ps1 doctor --state "$STATE"

# Bash
bash .agents/skills/verify/scripts/verify-ctl.sh doctor --state "$STATE"
```

Doctor checks (all read-only):
1. Disposable SQLite DB exists at `state.db_path`.
2. Recorded `pid` is alive.
3. `GET /healthz` returns `200` with `service == "deskpeer-server"` and exact `version == state.version`.
4. `GET /api/v1/auth/capabilities` returns `200` with `registration_open: true`.
5. `GET /api/v1/me` authenticates the seeded user (`verify@deskpeer.local`).
6. `GET /api/v1/devices` lists the seeded baseline device (`Verify Workstation`).

Exit code `0` and `"healthy": true` mean the instance is worth driving. Any non-zero exit aborts the run; run `cleanup` before relaunching.

## Drive

Drive user-facing flows using the feature recipes in [`features/`](./features/README.md).

### 1. Control-plane HTTP journeys (`verify-ctl api`)

`verify-ctl api` sends requests directly to `127.0.0.1` with HTTP proxy bypassed (`Transport.Proxy = nil`), asserts the expected HTTP status, and writes structured proof JSON when `--out` is supplied:

```powershell
.\.agents\skills\verify\scripts\verify-ctl.ps1 api `
  --state "$STATE" `
  --method GET `
  --path /api/v1/devices `
  --auth seeded `
  --expect 200 `
  --feature device-fleet `
  --entry "GET /api/v1/devices" `
  --out device-fleet/list-baseline.json
```

Key flags:
- `--auth none` (default) or `--auth seeded` (uses the seeded account's Bearer token).
- `--token <bearer>` overrides `--auth` for newly registered users, share tokens, or guest tokens.
- `--body -` reads JSON from stdin (recommended on Windows PowerShell 5.1, which strips unescaped double quotes from native argv); `--body-file <path>` reads JSON from a file.
- `--expect <code|0|-1>`: `0` (default) requires any `2xx`; positive integer requires that exact status (e.g. `--expect 401` for rejected auth); `-1` accepts any status.
- `--out <rel-or-abs-path>`: relative paths save under `state.evidence_dir`.

### 2. Native Desktop UI & WebRTC File-Transfer journeys (`verify-ctl test-drive`)

Drive DeskPeer's real MyGo headless UI (`ui.NewTester`) and in-memory Pion WebRTC peer harness with `verify-ctl test-drive`:

```powershell
.\.agents\skills\verify\scripts\verify-ctl.ps1 test-drive `
  --state "$STATE" `
  --pkg "./internal/agentapp ./cmd/deskpeer" `
  --run "TestAgentFSResumeEndToEndUploadAndDownload|TestControllerResumeQuerySecurityBoundaryAndMultiTaskResumeAll|TestDualPaneFileManagerResumeButtons12TAndN4" `
  --feature file-transfer-and-resume `
  --entry "WebRTC E2E + MyGo Dual-Pane UI (12T/N4)" `
  --out file-transfer-and-resume/webrtc-and-ui.txt
```

## Evidence

Proof artifacts are written to `state.evidence_dir` (default: `<os.TempDir()>/deskpeer-verify-evidence/<run-id>`, or `--evidence-dir`). That directory is **outside** the repository working tree and **outside** `state.run_dir`, so `cleanup` never deletes it and `git status` stays clean.

Proof standards:
- Exercise real user endpoints and real UI/WebRTC journeys — never direct SQLite mutations or internal test-only setters.
- Capture both the action and the resulting state: for every mutation (`POST`/`PUT`/`PATCH`/`DELETE`), record a second read-only `GET` proof verifying persistence (or absence after deletion).
- Record `--feature` and `--entry` on every `api` and `test-drive` artifact.
- Include negative-path proofs where applicable (e.g. revoked token returns `401`, invalid theme preset returns `400`).
- Report skipped entry points (such as Android/iOS device builds on a host without SDK/Xcode) explicitly with the unmet precondition — never claim them as verified through Go tests.

## Cleanup

Always tear down every verification run — including after failed iterations — so no background `deskpeer-server` process or port is stranded:

```powershell
# PowerShell
.\.agents\skills\verify\scripts\verify-ctl.ps1 cleanup --state "$STATE"

# Bash
bash .agents/skills/verify/scripts/verify-ctl.sh cleanup --state "$STATE"
```

Cleanup behavior:
1. Refuses to proceed if `evidence_dir` is inside `run_dir`.
2. Kills **only** the exact `state.pid` started by `launch` (never kills by process name).
3. Waits until TCP dial to `state.listen_addr` fails (`port_released: true`).
4. Removes `state.run_dir` (temporary binary, SQLite DB, `server.log`, `state.json`).
5. Preserves `state.evidence_dir` and reports `evidence_preserved: true` with `evidence_file_count`.

## Helpers

All helper scripts live under `.agents/skills/verify/scripts/`:

| Helper | Invocation | Purpose |
| --- | --- | --- |
| [`scripts/verify-ctl.ps1`](./scripts/verify-ctl.ps1) | `.\.agents\skills\verify\scripts\verify-ctl.ps1 <launch\|doctor\|api\|test-drive\|cleanup> [flags]` | Windows PowerShell entrypoint; sets session-scoped `GOOS=$(go env GOHOSTOS)` and executes `verify_ctl.go`. |
| [`scripts/verify-ctl.sh`](./scripts/verify-ctl.sh) | `bash .agents/skills/verify/scripts/verify-ctl.sh <launch\|doctor\|api\|test-drive\|cleanup> [flags]` | macOS / Linux / Git Bash entrypoint; sets session-scoped `GOOS=$(go env GOHOSTOS)` and executes `verify_ctl.go`. |
| [`scripts/verify_ctl.go`](./scripts/verify_ctl.go) | Invoked by the wrappers above (tagged `//go:build ignore` so `go test ./...` skips it) | Cross-platform Go verification controller with proxy-bypassed HTTP client, PID-scoped teardown, and proof writer. |

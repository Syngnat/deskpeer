# DeskPeer verification map

This directory is the maintained source for verifying user-facing behavior in DeskPeer. Read this index before driving the app, then follow the matching feature file as the recipe.

## Baseline preconditions

- Launch an isolated `deskpeer-server` instance via `verify-ctl launch --run-id <id>` (allocates a disposable SQLite DB, an ephemeral `127.0.0.1:<port>`, and a separate `evidence_dir`).
- Baseline seed data created automatically through real user endpoints:
  - User account `verify@deskpeer.local` (password `VerifyPass!2026`).
  - Target device `Verify Workstation` owned by `verify@deskpeer.local`.
- Run `verify-ctl doctor --state "$STATE"` before driving and require `"healthy": true` with expected URL, version, DB, auth, and seeded device.
- Never drive a server instance or `DeskPeerService` that was not started by this verification run.

## Driving conventions

- Start every recipe from the baseline state unless its preconditions state otherwise.
- Treat every command as literal; keep paths, flags, and JSON keys unchanged.
- Drive HTTP control-plane endpoints through `verify-ctl api` (bypasses host `HTTP_PROXY`/`HTTPS_PROXY` on loopback and records structured proof JSON).
- Drive native MyGo desktop UI (`ui.NewTester`) and in-memory Pion WebRTC journeys through `verify-ctl test-drive` (sets session-scoped `GOOS=$(go env GOHOSTOS)` without modifying user `go env`).
- Restore or delete newly created test records when continuing in the same run, or launch a fresh `--run-id`. Never remove `evidence_dir` during cleanup.

## Proof and skip reporting

- Capture both the user action and the resulting state, not only the final state.
- HTTP mutation proofs (`POST`, `PUT`, `PATCH`, `DELETE`) include a second read-only `GET` proof verifying stored state (or `404` after deletion).
- Native UI and WebRTC proofs (`test-drive`) capture the exact command, stdout/stderr transcript, and exit code `0`.
- Record `--feature` and `--entry` on every artifact.
- Report an unreachable path (such as Android/iOS builds on a host without Android SDK/JDK 17+ or Xcode) with the exact unmet precondition. Do not claim a skipped platform entry point is verified through Go tests.

## Feature entry contract

Each feature file starts with an H1 title and one paragraph describing the user-visible behavior. It then uses exactly four H2 sections in this order:

1. `Sub-features` lists short IDs with one line for each behavior.
2. `How to get to it (user POV)` lists every user entry point.
3. `Driving it with verify-ctl` starts with `Preconditions:` and uses labeled bullets pairing each user action with an exact command and observable result.
4. `Gotchas` lists traps that can waste or invalidate a verification run.

Keep internal implementation details out of the map. Name only user paths, stable handles, required state, commands, and observable proof.

## Features

- [Auth and account preferences](./auth-and-account.md) covers auth capabilities, account registration, sign-in, profile read-back, preference sync, refresh rotation, and logout revocation.
- [Device fleet management](./device-fleet.md) covers listing, registering, reading, updating metadata, and deleting devices with persistence read-back.
- [Guest and remote share codes](./guest-and-share-codes.md) covers unauthenticated remote-code sharing, 9-digit temporary code creation, guest join, ICE config, and invalid-code rejection.
- [File transfer and resumable queue](./file-transfer-and-resume.md) covers >2 GiB limits, streaming SHA-256, disconnect/reconnect resumable upload & download, multi-task Resume All, and 12T/N4 dual-pane UI controls.
- [Desktop UI themes and layout guardrails](./desktop-ui-themes.md) covers 12T/N4/minimal theme resolution, light/dark appearance sync, four-way session approval isolation, and repoguard UI rules.

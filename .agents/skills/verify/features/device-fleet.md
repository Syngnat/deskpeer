# Device fleet management

Device management lets an authenticated user list owned and externally granted devices, register targets/controllers/WoL relays, update device metadata (`name`, `group_name`, `favorite`, `auth_policy`, `preferred_codec`, `mac_address`, `mac_candidates`, `last_ip`, `tags`), trigger Wake-on-LAN or remote fleet updates, and remove retired devices.

## Sub-features

- `device-list-baseline` lists devices owned by the signed-in user including the seeded `Verify Workstation`.
- `device-create` registers a new `target`, `controller`, or `wol_relay` device and persists it in SQLite.
- `device-update` edits device metadata (`name`, `group_name`, `favorite`, `auth_policy`, `preferred_codec`, `mac_address`, `tags`, etc.) and rejects invalid policies.
- `device-wake-and-external` dispatches Wake-on-LAN (`POST /api/v1/devices/{id}/wake`) and enforces external-device binding guards (`POST /api/v1/devices/external`, e.g. `409 already_owned`).
- `device-delete` deletes an owned device and ensures subsequent reads return `404`.

## How to get to it (user POV)

- Open the DeskPeer workbench Device List (`GET /api/v1/devices`).
- Enroll a host agent, desktop controller, or WoL relay under the signed-in account (`POST /api/v1/devices`), or add another user's target via its 9-digit code (`POST /api/v1/devices/external`).
- Open a device card's Settings / Rename / Pin / WoL / Remote Update actions (`PATCH /api/v1/devices/{id}`, `POST /api/v1/devices/{id}/wake`, `POST /api/v1/devices/{id}/update`).
- Choose Remove Device from the device menu (`DELETE /api/v1/devices/{id}`).

## Driving it with verify-ctl

Preconditions:

- Isolated `deskpeer-server` is running via `verify-ctl launch` and `verify-ctl doctor --state "$STATE"` reports `"healthy": true`.
- Baseline target device `Verify Workstation` is present under `verify@deskpeer.local`.

- **List baseline devices.** Fetch owned devices. Run `.\.agents\skills\verify\scripts\verify-ctl.ps1 api --state "$STATE" --method GET --path /api/v1/devices --auth seeded --expect 200 --feature device-fleet --entry "GET /api/v1/devices" --out device-fleet/01-list-baseline.json`. Response returns HTTP `200` with `devices` containing `Verify Workstation`.
- **Create a new target device.** Register `Lab Linux Host`. Run `'{"name":"Lab Linux Host","platform":"linux","public_key":"deskpeer-verify-pk-lab","role":"target"}' | .\.agents\skills\verify\scripts\verify-ctl.ps1 api --state "$STATE" --method POST --path /api/v1/devices --auth seeded --body - --expect 201 --feature device-fleet --entry "POST /api/v1/devices" --out device-fleet/02-create.json`. Capture `response.id` as `$DEV_ID` and `response.device_code` as `$DEV_CODE`; response has `role == "target"` and a 9-digit `device_code`.
- **Update metadata and verify persistence.** Patch name, group, favorite, auth policy, preferred codec (`h264`), MAC address, and tags. Run `'{"name":"Lab Linux Host Renamed","group_name":"Engineering","favorite":true,"auth_policy":"pin","preferred_codec":"h264","mac_address":"AA:BB:CC:DD:EE:FF","tags":"lab,linux"}' | .\.agents\skills\verify\scripts\verify-ctl.ps1 api --state "$STATE" --method PATCH --path "/api/v1/devices/$DEV_ID" --auth seeded --body - --expect 200 --feature device-fleet --entry "PATCH /api/v1/devices/{id}" --out device-fleet/03-update.json`. Follow with a read-only `GET /api/v1/devices/$DEV_ID` (`--expect 200`, `--out device-fleet/04-get-after-update.json`) and confirm all seven updated fields (including `preferred_codec == "h264"`) persist.
- **Reject invalid auth policy and blank name.** Submit an unsupported `auth_policy`: `'{"auth_policy":"open-bar"}' | .\.agents\skills\verify\scripts\verify-ctl.ps1 api --state "$STATE" --method PATCH --path "/api/v1/devices/$DEV_ID" --auth seeded --body - --expect 400 --feature device-fleet --entry "PATCH /api/v1/devices/{id} (invalid policy)" --out device-fleet/05-invalid-policy.json` (`400 invalid_request`). Submit a whitespace-only `name`: `'{"name":"   "}' | .\.agents\skills\verify\scripts\verify-ctl.ps1 api --state "$STATE" --method PATCH --path "/api/v1/devices/$DEV_ID" --auth seeded --body - --expect 400 --feature device-fleet --entry "PATCH /api/v1/devices/{id} (blank name)" --out device-fleet/06-blank-name.json` (`400 invalid_request`).
- **Exercise WoL dispatch and external self-bind guard.** Trigger WoL on the offline target: `'{}' | .\.agents\skills\verify\scripts\verify-ctl.ps1 api --state "$STATE" --method POST --path "/api/v1/devices/$DEV_ID/wake" --auth seeded --body - --expect 200 --feature device-fleet --entry "POST /api/v1/devices/{id}/wake" --out device-fleet/07-wake.json` (expects `200 OK` with `relays_tried == 0` when no WoL relays are online). Verify self-binding an owned device code is rejected: `"{\"code\":\"$DEV_CODE\"}" | .\.agents\skills\verify\scripts\verify-ctl.ps1 api --state "$STATE" --method POST --path /api/v1/devices/external --auth seeded --body - --expect 409 --feature device-fleet --entry "POST /api/v1/devices/external (already_owned)" --out device-fleet/08-external-owned.json` (`error.code == "already_owned"`).
- **Delete device and verify removal.** Delete the test device. Run `.\.agents\skills\verify\scripts\verify-ctl.ps1 api --state "$STATE" --method DELETE --path "/api/v1/devices/$DEV_ID" --auth seeded --expect 200 --feature device-fleet --entry "DELETE /api/v1/devices/{id}" --out device-fleet/09-delete.json`. Follow with `GET /api/v1/devices/$DEV_ID` (`--expect 404`, `--out device-fleet/10-get-after-delete.json`) and confirm HTTP `404` (`not_found`).

## Gotchas

- Controller deduplication (`FindAndRefreshControllerDevice`) matches `(platform, public_key)` regardless of `name` when `public_key` is non-empty, and on mobile platforms (`android`, `ios`) also falls back to `(platform, normalized name)`; use `role: "target"` when verifying independent device rows. Only `role: "target"` receives a `device_code` (`controller` and `wol_relay` do not).
- Valid `auth_policy` values are strictly `trusted`, `pin`, and `attended`; valid `preferred_codec` values are `""`, `auto`, `av1`, `hevc`, `h264`, `vp9`, and `vp8` (shared between `internal/server` and `internal/store`). Blank/whitespace `name` is rejected with `400 invalid_request`.
- On Windows PowerShell 5.1, always pipe JSON via stdin (`'...' | verify-ctl.ps1 api ... --body -`) instead of passing raw JSON in `--body '...'`, because PS 5.1 strips unescaped inner double quotes when calling native executables.
- Do not delete the seeded `Verify Workstation` device during shared runs, or subsequent `verify-ctl doctor` checks will fail.

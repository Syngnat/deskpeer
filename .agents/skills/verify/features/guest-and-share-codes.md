# Guest and remote share codes

Temporary remote-code sharing lets an unauthenticated host register a share target and mint a 9-digit temporary assistance code, lets an authenticated user mint a temporary code for an owned target device, and lets a guest controller join with that code and fetch ICE credentials without creating an account.

## Sub-features

- `share-register` registers an account-free share target (`201 Created`, or `200 OK` when resuming an existing persisted token with matching `public_key`) and returns a share token, `device_id`, and persisted `device_code`.
- `share-code-create` mints a 9-digit 10-minute temporary remote assistance code for a share target (`POST /api/v1/share/codes`).
- `user-guest-code-create` mints a 9-digit temporary code for an authenticated user's owned `target`-role device (`POST /api/v1/guest/codes`).
- `guest-join` redeems a 9-digit temporary code (or persistent `device_code`) to obtain a guest session token and sanitized target metadata.
- `guest-ice` fetches WebRTC ICE credentials using the guest token (STUN-only when an account-free share target is offline).
- `guest-invalid-code` rejects malformed or unknown 9-digit codes with HTTP `400` (`invalid_guest_code`).

## How to get to it (user POV)

- On the DeskPeer login screen, click `远控码` / `Remote Code` without signing in to share this computer (`POST /api/v1/share/register`, `POST /api/v1/share/codes`).
- From an authenticated host device card, generate a temporary remote assistance code (`POST /api/v1/guest/codes`).
- On another DeskPeer client's login screen, click `远控码` / `Remote Code` and enter the 9-digit code (`POST /api/v1/guest/join`, `GET /api/v1/guest/ice`).

## Driving it with verify-ctl

Preconditions:

- Isolated `deskpeer-server` is running via `verify-ctl launch` and `verify-ctl doctor --state "$STATE"` reports `"healthy": true`.

- **Register a share host.** Register an account-free host target. Run `'{"name":"Quick Assist PC","platform":"windows","public_key":"deskpeer-verify-pk-share"}' | .\.agents\skills\verify\scripts\verify-ctl.ps1 api --state "$STATE" --method POST --path /api/v1/share/register --body - --expect 201 --feature guest-and-share-codes --entry "POST /api/v1/share/register" --out guest-and-share-codes/01-share-register.json`. Capture `response.token` as `$SHARE_TOKEN`; response returns `device_id` starting with `share-` and a 9-digit `device_code`.
- **Mint a 9-digit share remote code.** Request a temporary assistance code. Run `.\.agents\skills\verify\scripts\verify-ctl.ps1 api --state "$STATE" --method POST --path /api/v1/share/codes --token "$SHARE_TOKEN" --expect 200 --feature guest-and-share-codes --entry "POST /api/v1/share/codes" --out guest-and-share-codes/02-share-code.json`. Capture `response.code` as `$REMOTE_CODE`; verify it is a 9-digit string and `expires_at` is in the future.
- **Join as guest.** Redeem `$REMOTE_CODE` from an unauthenticated client. Run `"{\"code\":\"$REMOTE_CODE\"}" | .\.agents\skills\verify\scripts\verify-ctl.ps1 api --state "$STATE" --method POST --path /api/v1/guest/join --body - --expect 200 --feature guest-and-share-codes --entry "POST /api/v1/guest/join" --out guest-and-share-codes/03-guest-join.json`. Capture `response.token` as `$GUEST_TOKEN`; verify `response.device_id` starts with `guest-` and `response.target.name == "Quick Assist PC"`.
- **Fetch guest ICE config.** Retrieve ICE credentials using `$GUEST_TOKEN`. Run `.\.agents\skills\verify\scripts\verify-ctl.ps1 api --state "$STATE" --method GET --path /api/v1/guest/ice --token "$GUEST_TOKEN" --expect 200 --feature guest-and-share-codes --entry "GET /api/v1/guest/ice" --out guest-and-share-codes/04-guest-ice.json`. Response returns HTTP `200` with `urls` and `expires_at`.
- **Reject invalid code.** Attempt to join with an unknown code. Run `'{"code":"000000000"}' | .\.agents\skills\verify\scripts\verify-ctl.ps1 api --state "$STATE" --method POST --path /api/v1/guest/join --body - --expect 400 --feature guest-and-share-codes --entry "POST /api/v1/guest/join (invalid code)" --out guest-and-share-codes/05-guest-invalid.json`. Response returns HTTP `400` with `error.code == "invalid_guest_code"`.
- **Mint a temporary code for an owned target device.** Using the seeded baseline device `$SEEDED_DEV_ID`, run `"{\"device_id\":\"$SEEDED_DEV_ID\"}" | .\.agents\skills\verify\scripts\verify-ctl.ps1 api --state "$STATE" --method POST --path /api/v1/guest/codes --auth seeded --body - --expect 200 --feature guest-and-share-codes --entry "POST /api/v1/guest/codes" --out guest-and-share-codes/06-user-guest-code.json`. Response returns HTTP `200` with a 9-digit `code` targeting `Verify Workstation`.

## Gotchas

- `POST /api/v1/share/register` requires a non-empty `public_key` (`400 invalid_request` if omitted), and returns `200` (not `201`) when resuming an existing persisted share device with matching `token` and `public_key`.
- Each target can hold at most 2 active temporary codes (`maxCodesPerTarget = 2`); minting a third evicts the oldest code.
- Guest target responses intentionally strip `last_ip`, `mac_address`, `mac_candidates`, `group_name`, `tags`, `favorite`, and `device_code` (`sanitizeGuestTarget`); do not assert those fields on `/api/v1/guest/join`.
- `GET /api/v1/guest/ice` downgrades to STUN-only (empty `username`/`credential`) when an account-free share target is not currently connected on `/ws/share`.
- `POST /api/v1/guest/join` falls back to persistent 9-digit `device_code`s (returning `allow_unattended: true`) and returns `400 invalid_guest_code` (not `404`) for both malformed and unknown codes. It is rate-limited to 20 attempts per 5 minutes per IP.

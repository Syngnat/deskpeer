# Auth and account preferences

Authentication lets a user inspect server registration rules, create an account, sign in with password or cross-device QR approval, mint an independent agent session, change passwords, sync UI/streaming preferences across devices, rotate session tokens, and revoke access on sign-out.

## Sub-features

- `auth-capabilities` reports whether open registration, email registration verification, and password reset are enabled (`registration_open`, `register_email_verification_required`, `password_reset_enabled`).
- `auth-register-login` creates a new user account, blocks duplicate registration (`409 email_taken`), and signs in with password credentials.
- `auth-profile` returns the authenticated user profile and current preferences from `/api/v1/me`.
- `auth-preferences-sync` persists valid preference updates (`theme_preset`, `color_mode`, `language`, `default_codec`, `bitrate_cap_mbps`, and connection booleans) and rejects unsupported values.
- `auth-qr-login` starts a QR login challenge (`201`), polls pending, approves with an authenticated user (`200`), and returns tokens once on poll.
- `auth-agent-and-password` issues an independent headless agent token pair (`POST /api/v1/auth/agent-session`) and rotates/revokes all prior tokens on password change (`POST /api/v1/auth/change-password`).
- `auth-refresh-logout` rotates a refresh token into a fresh pair and invalidates revoked access and refresh tokens after logout.

## How to get to it (user POV)

- Open the DeskPeer desktop or mobile Sign In / Create Account / QR Login screen (`GET /api/v1/auth/capabilities`, `POST /api/v1/auth/register`, `POST /api/v1/auth/login`, `POST /api/v1/auth/qr/*`).
- Open Settings → Appearance / Connection Preferences (`GET/PUT /api/v1/account/preferences`) or Account → Change Password (`POST /api/v1/auth/change-password`).
- Authorize a local host agent session (`POST /api/v1/auth/agent-session`).
- Choose Sign Out in account settings (`POST /api/v1/auth/logout`).

## Driving it with verify-ctl

Preconditions:

- Isolated `deskpeer-server` is running via `verify-ctl launch` and `verify-ctl doctor --state "$STATE"` reports `"healthy": true`.
- SMTP is unconfigured (`DESKPEER_SMTP_HOST` stripped by `launch`) and `DESKPEER_REGISTRATION_OPEN=1`.

- **Check auth capabilities and no-SMTP guards.** Run `.\.agents\skills\verify\scripts\verify-ctl.ps1 api --state "$STATE" --method GET --path /api/v1/auth/capabilities --expect 200 --feature auth-and-account --entry "GET /api/v1/auth/capabilities" --out auth-and-account/01-capabilities.json` (expects `registration_open: true`, `register_email_verification_required: false`, `password_reset_enabled: false`). Verify SMTP-gated routes fail cleanly without SMTP: `'{"email":"alice@deskpeer.local"}' | .\.agents\skills\verify\scripts\verify-ctl.ps1 api --state "$STATE" --method POST --path /api/v1/auth/register/request-code --body - --expect 503 --feature auth-and-account --entry "POST /api/v1/auth/register/request-code (no SMTP)" --out auth-and-account/02-register-code-nosmtp.json` and `'{"email":"alice@deskpeer.local"}' | .\.agents\skills\verify\scripts\verify-ctl.ps1 api --state "$STATE" --method POST --path /api/v1/auth/password-reset/request --body - --expect 503 --feature auth-and-account --entry "POST /api/v1/auth/password-reset/request (no SMTP)" --out auth-and-account/03-pwreset-nosmtp.json` (both return `503 email_not_configured`).
- **Register a new user and reject duplicate.** Run `'{"email":"alice@deskpeer.local","password":"AlicePass!2026"}' | .\.agents\skills\verify\scripts\verify-ctl.ps1 api --state "$STATE" --method POST --path /api/v1/auth/register --body - --expect 201 --feature auth-and-account --entry "POST /api/v1/auth/register" --out auth-and-account/04-register.json`. Submit the same payload again with `--expect 409` (`--out auth-and-account/05-register-duplicate.json`) and confirm `error.code == "email_taken"`.
- **Sign in and inspect profile.** Authenticate via `'{"email":"alice@deskpeer.local","password":"AlicePass!2026"}' | .\.agents\skills\verify\scripts\verify-ctl.ps1 api --state "$STATE" --method POST --path /api/v1/auth/login --body - --expect 200 --feature auth-and-account --entry "POST /api/v1/auth/login" --out auth-and-account/06-login.json`, capture `response.access_token` as `$ALICE_TOKEN`, and run `.\.agents\skills\verify\scripts\verify-ctl.ps1 api --state "$STATE" --method GET --path /api/v1/me --token "$ALICE_TOKEN" --expect 200 --feature auth-and-account --entry "GET /api/v1/me" --out auth-and-account/07-me.json` (`email == "alice@deskpeer.local"`).
- **Update preferences, read back, and reject invalid preset.** Run `'{"theme_preset":"n4","color_mode":"dark","language":"zh-Hans","default_codec":"av1","bitrate_cap_mbps":25}' | .\.agents\skills\verify\scripts\verify-ctl.ps1 api --state "$STATE" --method PUT --path /api/v1/account/preferences --token "$ALICE_TOKEN" --body - --expect 200 --feature auth-and-account --entry "PUT /api/v1/account/preferences" --out auth-and-account/08-prefs-put.json`. Follow with `GET /api/v1/account/preferences` (`--expect 200`, `--out auth-and-account/09-prefs-get.json`) confirming persistence, then send `'{"theme_preset":"nonexistent"}'` (`--expect 400`, `--out auth-and-account/10-prefs-invalid.json`, `error.code == "invalid_theme_preset"`).
- **Drive QR login challenge lifecycle.** Start a QR challenge via `POST /api/v1/auth/qr/start` (`--expect 201`, `--out auth-and-account/11-qr-start.json`), capture `qr_id` and `challenge`, poll `POST /api/v1/auth/qr/$QR_ID/poll` with `{"challenge":"..."}` (`--expect 200`, `status == "pending"`, `--out auth-and-account/12-qr-poll-pending.json`), approve via `POST /api/v1/auth/qr/$QR_ID/approve` with `--token "$ALICE_TOKEN"` (`--expect 200`, `approved == true`, `--out auth-and-account/13-qr-approve.json`), and poll again (`--expect 200`, `status == "approved"` with `access_token`, `--out auth-and-account/14-qr-poll-approved.json`).
- **Mint agent session and change password with full token revocation.** Run `'{}' | .\.agents\skills\verify\scripts\verify-ctl.ps1 api --state "$STATE" --method POST --path /api/v1/auth/agent-session --token "$ALICE_TOKEN" --body - --expect 200 --feature auth-and-account --entry "POST /api/v1/auth/agent-session" --out auth-and-account/15-agent-session.json`. Then change password via `'{"current_password":"AlicePass!2026","new_password":"AlicePass!2027"}'` to `POST /api/v1/auth/change-password` (`--token "$ALICE_TOKEN"`, `--expect 200`, `--out auth-and-account/16-change-password.json`), capture new `$CHG_REFRESH`, and confirm the prior `$ALICE_TOKEN` is immediately revoked (`GET /api/v1/me` returns `401`, `--out auth-and-account/17-old-token-revoked.json`).
- **Rotate refresh token and verify logout revocation.** Rotate `$CHG_REFRESH` via `POST /api/v1/auth/refresh` (`--expect 200`, `--out auth-and-account/18-refresh.json`), capture `$NEW_ACCESS` and `$NEW_REFRESH`, call `POST /api/v1/auth/logout` with `--token "$NEW_ACCESS"` and `{"refresh_token":"$NEW_REFRESH"}` (`--expect 204`, `--out auth-and-account/19-logout.json`), then confirm `GET /api/v1/me` with `--token "$NEW_ACCESS"` returns `401` (`--out auth-and-account/20-me-revoked.json`) and reusing `$NEW_REFRESH` on `POST /api/v1/auth/refresh` returns `401 invalid_refresh_token` (`--out auth-and-account/21-refresh-revoked.json`).

## Gotchas

- `theme_preset: "classic"` is intentionally normalized to `"12t"` for backward compatibility; test invalid preset rejection with a genuinely unknown value such as `"nonexistent"`.
- `default_codec: "auto"` is accepted by `PUT /api/v1/account/preferences` and normalized to `"hevc"` by `store.normalizePreferences`; assert concrete codec IDs (`av1`, `hevc`, `h264`, `vp9`, `vp8`) rather than `"auto"`.
- Disposable email domains (e.g. `mailinator.com`) are rejected with `400 disposable_email`; use `.local` or permanent test domains.
- Login is rate-limited both per IP and per account (`20/10m`); reuse `$STATE`'s seeded token (`--auth seeded`) for non-auth journeys.
- Email verification (`POST /api/v1/auth/register/request-code`) and password reset (`POST /api/v1/auth/password-reset/request`) require configured SMTP and return `503 email_not_configured` in isolated dev runs.

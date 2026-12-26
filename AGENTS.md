# DeskPeer Repository Rules

> **Lean index**: high-frequency red lines and entrypoints only. Detailed workflows live in `.agents/skills/` (loaded on demand) and automated guardrails run via [`.agents/hooks.json`](./.agents/hooks.json) + `internal/repoguard/`.

## 1. Product & Pre-Read Order (`syngnat.top/deskpeer`)

Self-hosted, P2P-first remote desktop (Go + MyGo native desktop UI, Android Compose, iOS SwiftUI). Before editing code, read in order:

1. [`LESSONS.md`](./LESSONS.md) (error ledger; record new recurring pitfalls with evidence & `Seen` date; promote after 3 distinct dates to `docs/code-standards.md` + `internal/repoguard/`)
2. [`docs/code-standards.md`](./docs/code-standards.md) (acceptance / merge / release contract)
3. [`docs/subsystems/README.md`](./docs/subsystems/README.md) & [`docs/architecture.md`](./docs/architecture.md)

## 2. Non-Negotiable Red Lines

- **UI & tokens**: Desktop UI is MyGo native (no WebView; external `modern-web-guidance` skill unused). Read `LESSONS.md` UI entries (`L-027`/`L-028`/`L-029`+) before UI edits and include `### UI Lessons` in the final reply. Token source of truth is [`ui-spec/README.md`](./ui-spec/README.md); never hand-edit generated files (`*_gen.go`, `*Gen.kt`, `*Gen.swift`); obey [`internal/repoguard/ui_architecture_test.go`](./internal/repoguard/ui_architecture_test.go).
- **Engineering & verification**: Enable hooks once per clone (`git config core.hooksPath .githooks`). Run `go test ./...`, `go vet ./...`, and `bash tools/verify-local.sh` (`--all` before release/cross-platform changes); if a target compiler is unavailable locally (e.g. Xcode on Windows/CLT-only Mac), verify via PR `CI Gate` before merging to `main`.
- **PRs & releases**: Use [`.github/pull_request_template.md`](./.github/pull_request_template.md) with falsifiable old-fail/new-pass evidence. Owner-requested PRs open **Ready** with `gh pr merge --auto --merge`; background loop PRs ([`docs/agents/loops.md`](./docs/agents/loops.md)) stay Draft. Never trigger `release.yml` until `CI Gate` is green. Do not commit or push unless explicitly asked. See [`docs/branch-protection.md`](./docs/branch-protection.md).
- **Secrets & Cloudflare**: Keep keys, tokens, TURN secrets, keystores, P12, and `.db` files out of the repo and output. Prefer `cf` CLI (`cf-cli`/`cloudflare` skills); `turn`/`stun` MUST stay DNS-only (grey cloud); `signal` may enable Cloudflare Proxy only with `DESKPEER_TRUST_CF_PROXY=1`.

## 3. On-Demand Project Skills (`.agents/skills/`)

- Release / 6-place version sync / user-facing `CHANGELOG.md` / Ready PR + `CI Gate` → `.agents/skills/deskpeer-release-workflow`
- Desktop MyGo & Mobile N4 UI / `ui-spec` token generation / `### UI Lessons` → `.agents/skills/deskpeer-ui-n4`
- Cross-platform wire protocol (`Go` / `Android` / `iOS`) & sibling OS parity → `.agents/skills/deskpeer-cross-platform-protocol`
- Minimal royalty-free FFmpeg / Windows VDD (IddCx 1.2) / capture & privacy curtain → `.agents/skills/deskpeer-media-ffmpeg-vdd`

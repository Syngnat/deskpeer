---
name: deskpeer-ui-n4
description: >-
  Follow DeskPeer's MyGo native UI, cross-platform ui-spec token generation, four-layer N4 isolation,
  LESSONS.md UI disclosure, and repoguard AST rules. Activate whenever modifying Desktop UI
  (cmd/deskpeer/ui_n4, internal/ui/desktop, legacy views), ui-spec tokens, or Android/iOS N4 UI
  (ui/n4, UI/N4) and localization strings.
---

# DeskPeer Native & N4 UI Workflow

## 1. Mandatory Pre-Read & Disclosure

Before changing any window, dialog, form, list, navigation, theme, accessibility behavior, or interaction state:

1. Read ALL UI entries in `LESSONS.md` (`L-027` architecture & guardrails, `L-028` layout stability & motion, `L-029` visual quality & legibility, plus any later UI entries).
2. Read `ui-spec/README.md`, `ui-spec/motion/README.md`, and `docs/plans/2026-12-03-ui-standards-and-refactor.md` when touching N4 UI or shared tokens.
3. Apply changes strictly to MyGo native widgets on desktop — **NEVER introduce a WebView**.
4. Record newly discovered UI pitfalls in `LESSONS.md` first, then fix.
5. Include a `### UI Lessons` section in the final reply citing every `L-xxx` entry that shaped the change.

## 2. Single Token Source of Truth (`ui-spec/`)

- Edit ONLY `ui-spec/styles/n4-tokens.json` and `ui-spec/motion/motion-tokens.json`.
- **NEVER hand-edit** generated files: `*_gen.go`, `*Gen.kt`, `*Gen.swift`, or `internal/locales/catalog_gen.go`.
- After editing `ui-spec/`, regenerate and check drift:
  ```bash
  go run ./tools/gen-ui-spec -target all
  go run ./tools/gen-ui-spec -check
  ```

## 3. Four-Layer Isolation & AST Guardrails (`internal/repoguard/ui_architecture_test.go`)

- Place new N4 UI strictly in `cmd/deskpeer/ui_n4/`, `android/.../ui/n4/`, and `ios/DeskPeerApp/UI/N4/`. Keep legacy `12t`/`classic` fallback untouched.
- Share one business/media core via `cmd/deskpeer/uibridge` snapshots/callbacks on desktop — NEVER duplicate WebRTC/signaling/agent logic inside UI packages.
- Hard AST rules:
  - Zero business imports in `internal/ui/desktop/`.
  - Zero raw colors (`ui.Hex`/`RGB`/`RGBA`/`Oklch`, or raw hex literals on Android/iOS) outside `styles` packages.
  - Zero raw SVG parsing (`ui.ParseSVG`/`MustParseSVG`) outside `internal/ui/desktop/icons/`.
  - Zero raw `.Shadow`, `.InsetShadow`, `.LinearGradient`, `.BorderLinearGradient`, `.Animate`, `.AnimateTo`, `.Spring`, and zero cross-feature imports inside `cmd/deskpeer/ui_n4/`.
  - Handwritten N4 UI files **≤ 400 lines**; desktop UI functions **≤ 150 lines**.
  - Legacy desktop files MUST NOT exceed `TestLegacyUIFilesDoNotBloat` caps (`session_controller.go` 3280, `devices_view.go` 1085, `components.go` 940, `quick_connect_view.go` 740, `home_view.go` 620).

## 4. Performance, Accessibility & Multi-Language Sync

- High-frequency telemetry (FPS/RTT/drops) updates leaf nodes only and MUST NOT clobber persistent file-transfer cards (`L-010`).
- Unchanged heartbeats MUST NOT re-layout lists or interrupt active animations; pause purely visual polling while the main window is hidden/minimized to tray; respect `ReduceMotion`.
- Sync user-visible copy across:
  - Desktop: `cmd/deskpeer/i18n.go` / `internal/locales/*.json` (and regenerate `catalog_gen.go` via `mygo generate` if locale catalogs change)
  - Android: `values/strings.xml` + `values-zh/strings.xml` (no hardcoded Chinese in Android N4)
  - iOS: `L10n.t/f` + `ios/DeskPeerApp/Resources/en.lproj/Localizable.strings` (`L-048`, `%ld` for Swift `Int`)

## 5. Verification

```bash
go test -count=1 ./internal/repoguard
go test -count=1 -timeout 240s ./cmd/deskpeer
go vet ./cmd/deskpeer ./internal/ui/...
```

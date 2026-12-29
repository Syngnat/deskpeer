# Desktop UI themes and layout guardrails

DeskPeer's native MyGo desktop UI supports three active theme presets — `12t`, `n4`, and `minimal` — with light/dark/system appearance sync, consistent session chrome across all themes, and automated architecture guardrails enforcing layer isolation, generated token sync, preset parity, i18n keys, and file-size caps.

## Sub-features

- `ui-theme-presets` resolves `12t`, `n4`, `minimal`, and legacy `classic` fallbacks cleanly and exposes all active presets in Settings.
- `ui-appearance-sync` syncs light/dark appearance across native theme sources, generated flat palettes, and session windows.
- `ui-session-chrome` renders multi-monitor display tabs, approval dialogs, drag-drop video overlays, and dual-pane file-transfer modals consistently across `12T`, `N4`, and `minimal`.
- `ui-repoguard` enforces desktop 4-layer N4 isolation, legacy UI bloat caps, `ui-spec` generated-token sync, preset parity, mobile design isolation, and desktop N4 zh-Hans translation coverage.

## How to get to it (user POV)

- Open DeskPeer Desktop → Settings → Appearance & Language → switch between `12T`, `N4`, and `Minimal` presets and System / Light / Dark color modes.
- Open a remote desktop session window and inspect top bar controls, multi-monitor display tabs, drag-drop file overlay, file transfer modal, and host approval dialogs.

## Driving it with verify-ctl

Preconditions:

- Go toolchain available on host (`verify-ctl test-drive` handles host `GOOS` automatically).
- Optionally launch `verify-ctl launch` first so `--state "$STATE"` routes proof transcripts into `state.evidence_dir`.

- **Drive theme preset resolution, generated flat palettes, and light/dark appearance sync.** Run `.\.agents\skills\verify\scripts\verify-ctl.ps1 test-drive --state "$STATE" --pkg "./cmd/deskpeer ./internal/ui/desktop/styles" --run "TestThemePresetResolution|TestThemePresetSelectorsOnlyExpose12TAndN4|TestLegacyServerThemePresetFallbackAndPreservation|TestAppearanceSyncsNativeThemeSource|TestSessionWindowFollowsLightAndDarkThemeAndRendersFileTransfer|TestGeneratedFlatThemes" --feature desktop-ui-themes --entry "MyGo desktop presets (12T/N4/Minimal) & appearance sync" --out desktop-ui-themes/01-themes-and-appearance.txt`. Exit code `0`; all preset, generated palette, and light/dark sync checks pass.
- **Drive cross-theme session modals, approval isolation, multi-monitor tabs, and drag-drop overlays.** Run `.\.agents\skills\verify\scripts\verify-ctl.ps1 test-drive --state "$STATE" --pkg "./cmd/deskpeer" --run "TestDualPaneFileManagerUIModalsAndModesClassicAndN4|TestHostApprovalIsolationForFileTransferClassicAndN4|TestMultiMonitorDesktopSessionShowsDisplayTabsAcrossThemes|TestVideoDropOverlayRendersInAllThemes" --feature desktop-ui-themes --entry "MyGo session chrome across 12T, N4, and Minimal" --out desktop-ui-themes/02-session-chrome.txt`. Exit code `0`.
- **Drive UI architecture guardrails (`repoguard`).** Run `.\.agents\skills\verify\scripts\verify-ctl.ps1 test-drive --state "$STATE" --pkg "./internal/repoguard" --run "TestUISpecGeneratedFilesInSync|TestDesktopUIArchitectureRules|TestLegacyUIFilesDoNotBloat|TestMobileN4DirectoriesCleanWhenPresent|TestUIArchitectureASTViolationDetectors|TestUISpecPresetParity|TestMobileDesignLayerIsolation|TestDesktopN4TranslateKeysInZhHans" --feature desktop-ui-themes --entry "internal/repoguard UI architecture, token sync & isolation checks" --out desktop-ui-themes/03-repoguard.txt`. Exit code `0`; explicitly runs all 8 UI architecture, token-sync, preset-parity, file-size, isolation, and i18n checks.

## Gotchas

- DeskPeer's desktop UI is MyGo native (no WebView or DOM); never try to point a browser or Playwright harness at `cmd/deskpeer`.
- Do not use broad placeholder `-run` prefixes on `./internal/repoguard` — list exact test names so Go never silently skips `TestDesktopUIArchitectureRules` or `TestLegacyUIFilesDoNotBloat`.
- On Windows machines with `makensis` installed, running unfiltered `./internal/repoguard` also executes `TestWindowsInstallerNSISCompilesWhenMakensisAvailable` (unrelated NSIS packaging test); use the explicit UI repoguard test list above when verifying UI architecture.
- Never hand-edit generated token files (`*_gen.go`, `*Gen.kt`, `*Gen.swift`); regenerate from `ui-spec/` instead.

---
name: deskpeer-cross-platform-protocol
description: >-
  Enforce 3-client wire protocol parity (Go internal/protocol, Android ProtocolModels.kt, iOS
  ProtocolModels.swift), Go omitempty and CRLF safety, sibling OS implementation checks
  (Windows/macOS/Linux), and cross-platform verification commands. Activate whenever modifying
  internal/protocol, WebRTC/DataChannel/signaling payloads, codec negotiation, input injection,
  or OS-specific desktop/agent/mobile code.
---

# DeskPeer Cross-Platform & Wire Protocol Workflow

## 1. Three-Client Wire Parity (`L-002`)

Whenever adding, renaming, or changing JSON fields/message types in `internal/protocol/` or wire payloads:

1. Inspect and update all three definitions together (or explicitly prove why a platform does not consume the message):
   - Go: `internal/protocol/*.go`
   - Android: `android/app/src/main/java/top/syngnat/deskpeer/core/model/ProtocolModels.kt`
   - iOS: `ios/DeskPeerCore/Sources/DeskPeerCore/ProtocolModels.swift`
2. **Defend against Go `omitempty`**:
   - Zero-value booleans, integers, strings, slices, and maps may be omitted on the wire.
   - Android (kotlinx.serialization / JSON) MUST provide explicit defaults (`= false`, `= 0`, `= ""`, `= emptyList()`); iOS `Codable` MUST use `decodeIfPresent(... ) ?? default` instead of strict `decode(...)` for any optional/omitempty field.
3. **Defend against CRLF vs LF** in SDP, clipboard, terminal, and text payload tests across Windows/macOS/Linux.
4. Keep backwards compatibility with older servers/clients (`L-012`, `L-035`) — never break older peers when negotiating capabilities.

## 2. Sibling Platform & Concurrency Checklist (`L-003`, `L-006`)

- Before finishing a fix in one OS file (`*_windows.go`, `*_darwin.go`, `*_linux.go`, `*_other.go`), grep sibling platform files to verify the same bug does not exist on other OSes.
- Never extrapolate local Windows tests to macOS/Linux/Android/iOS:
  - Windows (DXGI/WGC, Session 0 Service, NSIS) ≠ macOS (ScreenCaptureKit, TCC, CGEvent, DMG) ≠ Linux (X11/Wayland/Portal, static ELF without `purego`).
  - Android Compose Lint / WebRTC decoder ≠ iOS `DeskPeerCore` / Metal / VideoToolbox.
- For any change touching goroutines, locks, WebSocket pushes, NAT hole-punching, cancellation, or media track switches:
  - Inject a virtual clock for unit tests asserting timing windows (NO `time.Sleep` tight thresholds — `L-108`).
  - Run `go test -race -count=1` on affected Go packages.
- Keep `cmd/deskpeer-agent` on Linux strictly static (`CGO_ENABLED=0`) and free of `github.com/ebitengine/purego` (`TestStandaloneLinuxAgentDepsExcludeMyGoAndPurego`).

## 3. Cross-Platform Verification Matrix

Run every applicable check locally before committing/pushing, and explicitly list any unavailable platform check as unrun in the PR:

```bash
# Repo contracts + affected Go packages (add -race for concurrency)
go test -count=1 ./internal/repoguard
go test -race -count=1 ./internal/protocol/... ./internal/session/...

# Unified local preflight (cross-compiles linux/windows GOOS vet + test -c)
bash tools/verify-local.sh

# Android (when android/ or internal/protocol/ changed and Android SDK is installed)
cd android && ./gradlew testDebugUnitTest lintDebug assembleDebug

# iOS (on macOS; if CommandLineTools-only without Xcode, push PR and require CI Gate ios job)
cd ios/DeskPeerCore && swift test
```

# File transfer and resumable queue

Large-file and resumable transfer lets a controller upload and download files up to 64 GiB (and folder batches up to 256 GiB) with streaming SHA-256 verification, preserve partial `.deskpeer-resume-*.part` / `.meta` files on disconnect, resume from verified byte offsets after reconnect, and trigger single-task Resume or queue-header Resume all in the dual-pane file manager across desktop (`12T`, `N4`, `minimal`) and mobile clients.

## Sub-features

- `ft-core-limits-resume` enforces 64 GiB single-file / 256 GiB folder caps, streaming SHA-256, free-disk preflight (+128 MiB headroom), path-traversal rejection, and `.deskpeer-resume-<32-hex>.part` + `.meta` checkpoint validation and 72 h GC.
- `ft-webrtc-bidirectional-resume` interrupts and resumes both controller-to-host uploads and host-to-controller downloads over real Pion WebRTC DataChannels, proving byte-exact final content and range/full SHA-256 verification.
- `ft-security-and-resume-all` rejects unauthorized `transfer_id` resume queries, ignores untrusted remote `DestDir` (pinning strictly to approved download directories), and dispatches multi-task `Resume all` across interrupted transfers.
- `ft-desktop-ui-resume` renders per-task `Resume` (`恢复`) buttons and the queue-header `Resume all` (`继续全部`) button across `12T`, `N4`, and `minimal` desktop themes and dispatches resume callbacks cleanly.
- `ft-mobile-parity` covers Android Compose (`Resume` / `Resume All`, `恢复` / `继续全部`) and iOS SwiftUI (`Resume` / `Resume All`, `恢复` / `继续全部`) large-file streaming + resume UI (requires Android SDK/JDK 17+ or macOS Xcode / PR `CI Gate`).

## How to get to it (user POV)

- Open an active desktop remote session → File Transfer dual-pane window (`12T`, `N4`, or `minimal` theme) → upload/download files, interrupt/reconnect, and click per-task `恢复` / `Resume` or queue-header `继续全部` / `Resume all`.
- On Android or iOS, open the session File Manager → Transfers queue → tap single-task `恢复` / `Resume` or header `继续全部` / `Resume All`.

## Driving it with verify-ctl

Preconditions:

- Go toolchain available on host (`verify-ctl test-drive` sets `GOOS=$(go env GOHOSTOS)` automatically).
- Optionally launch `verify-ctl launch` first so `--state "$STATE"` routes proof transcripts into `state.evidence_dir`.

- **Drive core resume state, disk preflight, path safety, and 64 GiB limits.** Run `.\.agents\skills\verify\scripts\verify-ctl.ps1 test-drive --state "$STATE" --pkg "./internal/filetransfer" --run "TestLargeFileCapsAndDiskSpaceEnforcement|TestStreamingSHA256FreshTransferRoundTripAndMismatch|TestResumableDisconnectAndResumeRoundTrip|TestResumeDirtyCrashTailCorruptionAndSourceMutation|TestResumeCancelVsDisconnectAndConcurrentKeyConflict|TestSweepStaleResumesVirtualClock|TestResumableWireModelsRoundTripAndOmitempty|TestSafeNameRejectsTraversalAndReservedNames|TestSafeRelPathAndValidation" --feature file-transfer-and-resume --entry "internal/filetransfer streaming, traversal & .part/.meta resume engine" --out file-transfer-and-resume/01-core-engine.txt`. Exit code `0` with all core resume, streaming SHA-256, disk preflight, and traversal checks passing.
- **Drive real WebRTC bidirectional upload/download resume E2E.** Run `.\.agents\skills\verify\scripts\verify-ctl.ps1 test-drive --state "$STATE" --pkg "./internal/agentapp" --run "TestAgentFSResumeEndToEndUploadAndDownload" --feature file-transfer-and-resume --entry "WebRTC upload/download disconnect & resume E2E" --out file-transfer-and-resume/02-webrtc-e2e.txt`. Exit code `0`; transcript proves partial preservation and byte-exact completion after reconnect in both directions.
- **Drive controller `DestDir`/`transfer_id` security boundary, multi-task Resume all, and 12T/N4/minimal desktop UI controls.** Run `.\.agents\skills\verify\scripts\verify-ctl.ps1 test-drive --state "$STATE" --pkg "./cmd/deskpeer" --run "TestControllerResumeQuerySecurityBoundaryAndMultiTaskResumeAll|TestDualPaneFileManagerResumeButtons12TAndN4|TestFileTransferFourWaySelectorAndRequestIsolationClassicAndN4" --feature file-transfer-and-resume --entry "Desktop controller Resume all + 12T/N4/minimal MyGo UI" --out file-transfer-and-resume/03-desktop-ui-and-resume-all.txt`. Exit code `0`; transcript confirms unauthorized `transfer_id` rejection, `DestDir` pinning, multi-task `Resume all` dispatch, and interactive button behavior across `n4`, `12t`, and `minimal`.
- **Android / iOS mobile runtime & UI entry points.** On a host with JDK 17+ / Android SDK, run `./gradlew :app:testDebugUnitTest` in `android/`. On macOS with Xcode/Swift, run `swift run DeskPeerCoreVerify` and `swift test` in `ios/DeskPeerCore`. On Windows without Android SDK or Xcode, report both mobile entry points as `verified-unreachable` with the exact unmet local toolchain precondition and verify via PR `CI Gate`.

## Gotchas

- Windows persistent `go env` may have `GOOS=linux`; always run through `verify-ctl test-drive` (or set session `GOOS=windows`) so host tests execute instead of failing with `exec format error`.
- On Windows, closing an open `.part` file handle is mandatory before `os.Remove` during partial reset; always run `internal/filetransfer` tests on Windows when touching resume reset paths.
- Resume sidecar files use `.deskpeer-resume-<32-hex>.part` and `.deskpeer-resume-<32-hex>.meta` across Go, Android, and iOS.
- On iOS, `FileTransferResume` assertions live in `DeskPeerCoreVerify` (`swift run DeskPeerCoreVerify`), not `swift test` (`DeskPeerCoreTests`); run both on macOS.
- Local verification without Android SDK / Xcode cannot prove `android/` or `ios/` compilation — never mark `ft-mobile-parity` passed from Go tests alone.

---
name: deskpeer-media-ffmpeg-vdd
description: >-
  Safeguard DeskPeer's minimal royalty-free FFmpeg build scripts, Windows IddCx 1.2 virtual display
  driver (VDD), privacy curtain, screen capture, frame pacing, and hardware/software video codec
  pipelines. Activate whenever modifying tools/build-ffmpeg-minimal*, drivers/windows/deskpeer-idd,
  tools/build-windows-vdd.ps1, internal/capture, internal/videostream, internal/mediaexec,
  internal/privacycurtain, or iOS/Android video rendering/decoding.
---

# DeskPeer Media, Minimal FFmpeg & Windows VDD Runbook

## 1. Strictly Royalty-Free Route B FFmpeg Contract (`L-004`, `L-018`)

- Guarded by `internal/repoguard/ffmpeg_royalty_free_test.go`, `ffmpeg_minimal_test.go`, and `workflow_contract_test.go`.
- Required encoders/muxers in bundled minimal FFmpeg: `libvpx-vp9`, `libvpx`, `libsvtav1` (where enabled), `wrapped_avframe`, `ivf`, `yuv4mpegpipe` (and `AVFoundation` on macOS).
- **NEVER** depend on Homebrew FFmpeg on macOS releases; bundled FFmpeg ships signed inside `DeskPeer.app/Contents/Resources/ffmpeg/`.
- **NEVER** break CRLF line endings on `tools/build-ffmpeg-minimal.ps1` (`TestMinimalFFmpegSVTAV1SmokeContracts`).
- **Pion & SVT-AV1 invariants (`L-018`, `L-043`)**:
  - NEVER negotiate RTX on the Pion receiver (bypasses `nack.GeneratorInterceptor` and causes 7–10× NACK storms).
  - NEVER stack `-fps_mode cfr -r <fps>` onto `libsvtav1` capture pipelines; keep `rtc=1` and steady non-drifting frame pacing.

## 2. Capture, Privacy Curtain & Lock-Screen Invariants (`L-037`, `L-039`, `L-042`, `L-044`)

- Transient Windows secure desktop / lock-screen unavailability MUST NEVER emit fatal `video_failed` disconnects (`L-037`).
- Windows privacy curtain MUST create per-monitor windows and verify Win10 2004+ / DWM exclusion (`L-039`); guard against `gdigrab` black-frame trips (`L-042`).
- Windows 10 1809 / LTSC 2019 virtual display driver (`drivers/windows/deskpeer-idd/`):
  - Build as IddCx 1.2 without `msvcp140.dll` dependency.
  - Keep strict IOCTL ACL, install cert validation, full MS-PL `LICENSE` (`TestWindowsVirtualDisplayDriverContracts`), and guaranteed rollback to physical displays on crash/concurrent exit (`L-044`).

## 3. Mobile Decode & Render Invariants (`docs/subsystems/ios.md`, `L-019`)

- Never copy full I420 software video frames on the iOS main thread (`ZoomableMetalVideoView.draw(in:)`); software frames must upload off-main-thread via `SoftwareFrameUploader` + 3-slot `SoftwareFrameUploadRing` (`TestIOSSoftwareVideoFramesUploadOffMainThread`).
- Pause GPU rendering synchronously on mobile backgrounding (`willResignActive` / `onStop`) and resume cleanly without tearing down WebRTC prematurely (`L-019`).
- Android first-frame watchdog listens to `SurfaceViewRenderer.onFirstFrameRendered()`, not decoder output alone.

## 4. Verification

```bash
go test -count=1 ./internal/repoguard
go test -race -count=1 ./internal/capture/... ./internal/videostream/... ./internal/privacycurtain/...
```

- Hardware capture, real STUN/TURN traversal, Windows VDD, and mobile VP9/HEVC/AV1 rendering MUST NOT be claimed "device-verified" from mocks alone — explicitly record unverified real-device items in the PR.

# Code Signing Policy

Free code signing provided by [SignPath.io](https://signpath.io/), certificate by [SignPath Foundation](https://signpath.org/).

## Scope of Signed Artifacts

Once approved and enabled in our CI release pipeline, official Windows releases of **DeskPeer** are cryptographically signed with an Authenticode certificate issued to the **SignPath Foundation**:

- `DeskPeer.exe` (Windows `amd64` and `arm64` desktop application built from `./cmd/deskpeer`)
- `deskpeer-service.exe` (Windows `amd64` and `arm64` unattended access service helper built from `./cmd/deskpeer-service`)
- `deskpeer-setup-<version>-amd64.exe` and `deskpeer-setup-<version>-arm64.exe` (NSIS installers packaging the release)

Only original binaries compiled directly from DeskPeer's public MIT-licensed source code in [`Syngnat/deskpeer`](https://github.com/Syngnat/deskpeer) are submitted for SignPath code signing. Third-party executables (such as the bundled minimal FFmpeg runtime) are never submitted for SignPath signing.

## Build Provenance and Release Process

1. **Public Source & Protected Branch**: All release code is publicly auditable under the [MIT License](LICENSE) on the protected `main` branch of `Syngnat/deskpeer`.
2. **Mandatory CI Gate**: Every pull request must pass our automated cross-platform `CI Gate` (`repoguard`, Windows/Linux/macOS Go tests & builds, Android & iOS builds) before merging to `main`.
3. **Reproducible CI Builds**: Official Windows binaries and installers are compiled exclusively inside public GitHub Actions workflows ([`.github/workflows/release.yml`](.github/workflows/release.yml)) — never on local developer machines.
4. **Artifact Provenance & Manual Approval**: Unsigned artifacts are uploaded as GitHub Actions artifacts and submitted to SignPath.io so SignPath verifies their GitHub Actions provenance before signing. Production release signing requests require explicit approval by a project Approver.
5. **HSM Key Protection**: Private signing keys are managed exclusively inside SignPath's hardware security modules (HSMs) and are never exported or exposed to CI runners or maintainers.

## Project Team Roles

- **Authors / Committers / Reviewers**: [@Syngnat](https://github.com/Syngnat)
- **Approvers**: [@Syngnat](https://github.com/Syngnat)

All accounts with repository commit or SignPath approval privileges have multi-factor authentication (2FA/MFA) enabled.

## Privacy Policy

This program will not transfer any information to other networked systems unless specifically requested by the user or the person installing or operating it.

DeskPeer is a self-hosted, P2P-first remote desktop application designed for user sovereignty and transparency:

- **No telemetry, analytics, or advertising**: DeskPeer does not collect usage analytics, crash telemetry, or personal tracking data.
- **Strictly user-initiated network communication**:
  - Signaling and peer discovery connect only to the user's selected signaling server (the public default server or a user-operated self-hosted server).
  - Remote desktop video, audio, input, clipboard, file transfer, terminal, port-forwarding, and AI Agent / MCP sessions are established only when explicitly initiated and authorized by the user (same-account trust, interactive host approval dialog, or user-configured unattended access PIN) and are encrypted end-to-end (`DTLS/SRTP` and `X25519` + `AES-256-GCM`).
  - Optional update checks query signed update manifests hosted on `Syngnat/deskpeer-updates` (or a user-selected mirror) and verify Ed25519 signatures before applying updates.
- **No covert persistence or silent elevation**: Unattended system service installation and optional Windows Virtual Display Driver (VDD) setup are explicitly opted into by the user through standard Windows UAC prompts.

## Security & Vulnerability Reporting

If you discover a security vulnerability or suspect misuse of signed DeskPeer binaries, please report it via [GitHub Security Advisories](https://github.com/Syngnat/deskpeer/security/advisories) or open an issue at [Syngnat/deskpeer/issues](https://github.com/Syngnat/deskpeer/issues).

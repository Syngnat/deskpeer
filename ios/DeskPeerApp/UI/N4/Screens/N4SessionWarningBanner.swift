import DeskPeerCore
import SwiftUI

struct N4SessionWarningBanner: View {
    @Environment(\.n4Palette) private var n4
    let warning: String?
    let controlsVisible: Bool
    let showHint: Bool
    let keyboardOpen: Bool
    let remoteScreenLocked: Bool
    let remoteSecureDesktopBlocked: Bool
    let keyboardAllowed: Bool
    let onDismiss: () -> Void
    let onRevealPasswordBox: () -> Void

    var body: some View {
        let showLockPill = RemoteSessionPolicy.shouldShowRemoteScreenLockPrompt(
            remoteScreenLocked: remoteScreenLocked,
            keyboardAllowed: keyboardAllowed,
            keyboardOpen: keyboardOpen,
            secureDesktopBlocked: remoteSecureDesktopBlocked
        )
        let hasWarning = warning?.isEmpty == false
        VStack(spacing: 8) {
            if let text = warning, !text.isEmpty {
                let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
                Button(action: onDismiss) {
                    HStack(spacing: 8) {
                        Image(systemName: "exclamationmark.triangle.fill")
                            .font(.system(size: 13))
                            .foregroundStyle(n4.stageWarning)
                        Text(text)
                            .font(.system(size: N4TokensGen.textSm))
                            .foregroundStyle(n4.stageText)
                            .multilineTextAlignment(.leading)
                        Image(systemName: "xmark")
                            .font(.system(size: 11, weight: .semibold))
                            .foregroundStyle(n4.stageMuted)
                    }
                    .padding(.horizontal, 12)
                    .padding(.vertical, 8)
                    .background(n4.stageSurface.opacity(0.96), in: shape)
                    .overlay(shape.stroke(n4.stageWarning, lineWidth: 1))
                }
                .buttonStyle(.plain)
                .padding(.horizontal, 16)
                .padding(.top, controlsVisible ? 56 : 14)
            } else if showHint && !showLockPill && !controlsVisible && !keyboardOpen {
                Text(L10n.t("点击右侧悬浮球展开控制舱，或三指下滑切换工具栏"))
                    .font(.system(size: N4TokensGen.textXs, weight: .medium))
                    .foregroundStyle(n4.stageText)
                    .padding(.horizontal, 14)
                    .padding(.vertical, 7)
                    .background(n4.stageSurface.opacity(0.9), in: Capsule())
                    .overlay(Capsule().stroke(n4.stageBorder, lineWidth: 1))
                    .padding(.top, 14)
                    .allowsHitTesting(false)
            }
            if showLockPill {
                Button(action: onRevealPasswordBox) {
                    HStack(spacing: 6) {
                        Image(systemName: "lock.open")
                            .font(.system(size: 13, weight: .semibold))
                            .foregroundStyle(n4.stageAccent)
                        Text(L10n.t("呼出密码框"))
                            .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                            .foregroundStyle(n4.stageText)
                    }
                    .padding(.horizontal, 14)
                    .padding(.vertical, 8)
                    .background(n4.stageSurface.opacity(0.96), in: Capsule())
                    .overlay(Capsule().stroke(n4.stageAccent, lineWidth: 1))
                }
                .buttonStyle(.plain)
                .padding(.top, hasWarning ? 0 : (controlsVisible ? 56 : 14))
            }
            Spacer()
        }
    }
}

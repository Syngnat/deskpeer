import SwiftUI

/// Floating status pill. Anchoring and timing stay in the page shell; the
/// component only renders the themed pill and never intercepts touches.
struct DeskPeerToast: View {
    @Environment(\.deskPeerThemeStyle) private var theme

    let message: String
    var tone: DeskPeerTone = .neutral

    private var palette: DeskPeerTonePalette {
        theme.tone(tone)
    }

    var body: some View {
        DeskPeerSurface(role: .modal, radius: theme.radii.pill) {
            HStack(spacing: theme.spacing.sm) {
                Circle()
                    .fill(palette.dot)
                    .frame(
                        width: theme.recipes.toastDotSize,
                        height: theme.recipes.toastDotSize
                    )
                Text(message)
                    .deskPeerFont(theme.text[.label].weighted(500))
                    .foregroundStyle(theme.colors.textPrimary)
                    .lineLimit(1)
            }
            .padding(.horizontal, theme.recipes.toastPaddingX)
            .padding(.vertical, theme.recipes.toastPaddingY)
        }
        .fixedSize(horizontal: true, vertical: false)
        .allowsHitTesting(false)
        .accessibilityLabel(message)
    }
}

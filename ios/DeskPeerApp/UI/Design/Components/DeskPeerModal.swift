import SwiftUI

struct DeskPeerModalAction {
    let title: String
    var variant: DeskPeerButtonVariant = .primary
    var disabled: Bool = false
    let action: () -> Void

    init(_ title: String, variant: DeskPeerButtonVariant = .primary, disabled: Bool = false, action: @escaping () -> Void) {
        self.title = title
        self.variant = variant
        self.disabled = disabled
        self.action = action
    }
}

/// Theme-aware dialog with scrim, themed surface and optional action row.
/// Present it inside an overlay; the page shell owns presentation state.
struct DeskPeerModal<Content: View>: View {
    @Environment(\.deskPeerThemeStyle) private var theme

    let title: String
    var onDismiss: (() -> Void)?
    var dismissOnBackdrop: Bool = true
    var actions: [DeskPeerModalAction] = []
    private let content: () -> Content

    init(
        title: String,
        onDismiss: (() -> Void)? = nil,
        dismissOnBackdrop: Bool = true,
        actions: [DeskPeerModalAction] = [],
        @ViewBuilder content: @escaping () -> Content
    ) {
        self.title = title
        self.onDismiss = onDismiss
        self.dismissOnBackdrop = dismissOnBackdrop
        self.actions = actions
        self.content = content
    }

    var body: some View {
        ZStack {
            theme.backdrop
                .ignoresSafeArea()
                .onTapGesture {
                    if dismissOnBackdrop {
                        onDismiss?()
                    }
                }
            dialog
                .frame(maxWidth: theme.recipes.modal.maxWidth)
                .padding(theme.spacing.lg)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .accessibilityElement(children: .contain)
    }

    private var dialog: some View {
        DeskPeerSurface(role: .modal, radius: theme.recipes.modal.radius) {
            VStack(alignment: .leading, spacing: theme.spacing.md) {
                header
                content()
                    .frame(maxWidth: .infinity, alignment: .leading)
                if !actions.isEmpty {
                    HStack(spacing: theme.spacing.sm) {
                        ForEach(Array(actions.enumerated()), id: \.offset) { _, action in
                            DeskPeerButton(
                                label: action.title,
                                variant: action.variant,
                                disabled: action.disabled,
                                action: action.action
                            )
                        }
                    }
                    .padding(.top, theme.spacing.xs)
                }
            }
            .padding(theme.recipes.modal.padding)
        }
    }

    private var header: some View {
        HStack(spacing: theme.spacing.sm) {
            Text(title)
                .deskPeerFont(theme.text[.title])
                .foregroundStyle(theme.colors.textPrimary)
                .lineLimit(2)
            Spacer(minLength: 0)
            if let onDismiss {
                Button(action: onDismiss) {
                    Image(systemName: "xmark")
                        .font(.system(size: 13, weight: .semibold))
                        .foregroundStyle(theme.colors.textMuted)
                        .frame(width: 30, height: 30)
                        .background {
                            DeskPeerSurface(role: .keycap, radius: theme.radii.pill) {
                                Color.clear
                            }
                        }
                }
                .buttonStyle(.plain)
                .accessibilityLabel(title)
            }
        }
    }
}

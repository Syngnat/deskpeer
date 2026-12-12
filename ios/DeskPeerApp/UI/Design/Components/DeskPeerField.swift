import SwiftUI

/// Shared text field with label, optional leading icon, secure entry, error
/// text and a 2 px focus/error ring supplied by the theme.
struct DeskPeerField: View {
    @Environment(\.deskPeerThemeStyle) private var theme
    @FocusState private var focused: Bool
    @State private var revealPassword = false

    let value: String
    var label: String?
    var placeholder: String = ""
    var icon: String?
    var password: Bool = false
    var error: String?
    var disabled: Bool = false
    var onChange: ((String) -> Void)?
    var onSubmit: (() -> Void)?

    private var binding: Binding<String> {
        Binding(
            get: { value },
            set: { newValue in onChange?(newValue) }
        )
    }

    private var recipe: DeskPeerFieldRecipe {
        theme.recipes.field
    }

    private var hasError: Bool {
        !(error ?? "").isEmpty
    }

    private var labelColor: Color {
        if hasError { return theme.colors.danger }
        return focused ? theme.colors.focusRing : theme.colors.textMuted
    }

    private var prompt: Text {
        Text(placeholder).foregroundColor(theme.colors.textMuted)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: theme.spacing.xs + 2) {
            if let label, !label.isEmpty {
                Text(label)
                    .deskPeerFont(theme.text[.caption].weighted(600))
                    .foregroundStyle(labelColor)
                    .padding(.leading, 2)
            }
            DeskPeerSurface(
                role: .groove,
                radius: recipe.radius,
                state: fieldState
            ) {
                HStack(spacing: recipe.gap) {
                    if let icon {
                        Image(systemName: icon)
                            .font(.system(size: 15, weight: .medium))
                            .foregroundStyle(focused ? theme.colors.focusRing : theme.colors.textMuted)
                    }
                    field
                    if password {
                        Button {
                            revealPassword.toggle()
                        } label: {
                            Image(systemName: revealPassword ? "eye.slash" : "eye")
                                .font(.system(size: 15, weight: .medium))
                                .foregroundStyle(theme.colors.textMuted)
                                .frame(width: 24, height: 24)
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel(label ?? placeholder)
                    }
                }
                .padding(.horizontal, recipe.paddingX)
                .frame(minHeight: recipe.height)
            }
            .opacity(disabled ? theme.recipes.disabledOpacity : 1)
            if let error, !error.isEmpty {
                Text(error)
                    .deskPeerFont(theme.text[.caption])
                    .foregroundStyle(theme.colors.danger)
                    .padding(.leading, 4)
            }
        }
        .animation(DeskPeerMotion.feedback(reduced: reduceMotion), value: hasError)
        .disabled(disabled)
    }

    @ViewBuilder
    private var field: some View {
        if password && !revealPassword {
            SecureField("", text: binding, prompt: prompt)
                .deskPeerFont(theme.text[.body])
                .foregroundStyle(theme.colors.textPrimary)
                .textFieldStyle(.plain)
                .focused($focused)
                .onSubmit { onSubmit?() }
                .disabled(disabled)
        } else {
            TextField("", text: binding, prompt: prompt)
                .deskPeerFont(theme.text[.body])
                .foregroundStyle(theme.colors.textPrimary)
                .textFieldStyle(.plain)
                .focused($focused)
                .onSubmit { onSubmit?() }
                .disabled(disabled)
        }
    }

    private var fieldState: DeskPeerSurfaceState {
        var state: DeskPeerSurfaceState = []
        if focused { state.insert(.focused) }
        if hasError && !focused { state.insert(.error) }
        return state
    }

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
}

/// Shared field chrome: optional label, semantic groove surface and arbitrary
/// content. Themes can supply a focused/error surface override while the
/// component keeps the label hierarchy consistent.
struct DeskPeerFieldChrome<Content: View>: View {
    @Environment(\.deskPeerThemeStyle) private var theme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var label: String?
    var focused: Bool = false
    var isError: Bool = false
    var error: String?
    /// When false the caller paints focus/error through `styleOverride`.
    var showsState: Bool = true
    var styleOverride: DeskPeerSurfaceStyle?
    var labelStyle: DeskPeerTextStyle?
    var contentPaddingX: CGFloat?
    var contentPaddingY: CGFloat?
    var contentMinHeight: CGFloat?
    var labelGap: CGFloat?
    private let content: () -> Content

    init(
        label: String? = nil,
        focused: Bool = false,
        isError: Bool = false,
        error: String? = nil,
        showsState: Bool = true,
        styleOverride: DeskPeerSurfaceStyle? = nil,
        labelStyle: DeskPeerTextStyle? = nil,
        contentPaddingX: CGFloat? = nil,
        contentPaddingY: CGFloat? = nil,
        contentMinHeight: CGFloat? = nil,
        labelGap: CGFloat? = nil,
        @ViewBuilder content: @escaping () -> Content
    ) {
        self.label = label
        self.focused = focused
        self.isError = isError
        self.error = error
        self.showsState = showsState
        self.styleOverride = styleOverride
        self.labelStyle = labelStyle
        self.contentPaddingX = contentPaddingX
        self.contentPaddingY = contentPaddingY
        self.contentMinHeight = contentMinHeight
        self.labelGap = labelGap
        self.content = content
    }

    private var recipe: DeskPeerFieldRecipe {
        theme.recipes.field
    }

    private var hasError: Bool {
        isError || !(error ?? "").isEmpty
    }

    private var effectiveShowsState: Bool {
        showsState && (recipe.chromeShowsState ?? true)
    }

    private var surfaceState: DeskPeerSurfaceState {
        guard effectiveShowsState else { return [] }
        var state: DeskPeerSurfaceState = []
        if focused { state.insert(.focused) }
        if hasError && !focused { state.insert(.error) }
        return state
    }

    private var resolvedSurfaceStyle: DeskPeerSurfaceStyle? {
        guard var base = styleOverride ?? recipe.chromeSurface else { return styleOverride }
        if hasError {
            base.border = theme.colors.danger
            base.borderGradient = []
            base.borderWidth = max(base.borderWidth, 1)
        }
        return base
    }

    private var labelColor: Color {
        if hasError { return theme.colors.danger }
        if focused { return theme.colors.focusRing }
        if let role = recipe.labelForeground { return theme.foreground(role) }
        return theme.colors.textMuted
    }

    var body: some View {
        VStack(alignment: .leading, spacing: labelGap ?? recipe.labelGap ?? (theme.spacing.xs + 2)) {
            if let label, !label.isEmpty {
                Text(label)
                    .deskPeerFont((labelStyle ?? theme.text[.caption]).weighted(600))
                    .foregroundStyle(labelColor)
                    .padding(.leading, recipe.labelLeadingPadding ?? 2)
            }
            DeskPeerSurface(
                role: .groove,
                radius: recipe.radius,
                state: surfaceState,
                styleOverride: resolvedSurfaceStyle
            ) {
                contentView
                    .foregroundStyle(theme.colors.textPrimary)
                    .padding(.horizontal, contentPaddingX ?? recipe.paddingX)
                    .padding(.vertical, contentPaddingY ?? recipe.contentPaddingY ?? 11)
                    .frame(minHeight: contentMinHeight ?? recipe.contentMinHeight ?? 0)
            }
            if let error, !error.isEmpty {
                Text(error)
                    .deskPeerFont(theme.text[.caption])
                    .foregroundStyle(theme.colors.danger)
                    .padding(.leading, 4)
                    .transition(.opacity.combined(with: .move(edge: .top)))
            }
        }
        .animation(DeskPeerMotion.feedback(reduced: reduceMotion), value: hasError)
    }

    @ViewBuilder
    private var contentView: some View {
        if let fontRole = recipe.contentFontRole {
            content().font(.system(size: theme.text[fontRole].size))
        } else {
            content()
        }
    }
}

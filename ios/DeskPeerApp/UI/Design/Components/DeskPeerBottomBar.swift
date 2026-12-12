import SwiftUI

struct DeskPeerBarItem: Sendable {
    let id: String
    let label: String
    let icon: String
    var badge: String?

    init(id: String, label: String, icon: String, badge: String? = nil) {
        self.id = id
        self.label = label
        self.icon = icon
        self.badge = badge
    }
}

/// Bottom navigation bar. Flat themes render a full-width bar with a divider;
/// ceramic themes render the floating N4 bar. Page shells own safe-area insets.
/// The `View` suffix keeps the legacy 12T bar type name available for its thin
/// compatibility wrapper.
struct DeskPeerBottomBarView: View {
    @Environment(\.deskPeerThemeStyle) private var theme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Namespace private var thumbNamespace

    let items: [DeskPeerBarItem]
    let selected: String
    var selectionAnimation: Animation?
    var pressAnimation: Animation?
    var selectedColor: Color?
    var inactiveColor: Color?
    var dividerColor: Color?
    var backgroundColor: Color?
    var floatingSurfaceStyle: DeskPeerSurfaceStyle?
    let onSelect: (String) -> Void

    private var recipe: DeskPeerBarRecipe {
        theme.recipes.bar
    }

    var body: some View {
        if recipe.kind == .floating {
            barContent
                .padding(5)
                .background {
                    DeskPeerSurface(
                        role: .hero,
                        radius: recipe.radius,
                        styleOverride: floatingSurfaceStyle
                    ) {
                        Color.clear
                    }
                }
        } else {
            VStack(spacing: 0) {
                Rectangle()
                    .fill(dividerColor ?? theme.colors.border)
                    .frame(height: 1)
                barContent
                    .padding(.horizontal, recipe.paddingX)
                    .padding(.vertical, recipe.paddingY)
            }
            .background(backgroundColor ?? theme.colors.surface)
        }
    }

    private var barContent: some View {
        HStack(spacing: recipe.itemSpacing) {
            ForEach(items, id: \.id) { item in
                itemView(item)
            }
        }
        .frame(minHeight: recipe.kind == .floating ? recipe.height : nil)
    }

    private func itemView(_ item: DeskPeerBarItem) -> some View {
        let isSelected = item.id == selected
        let foreground = isSelected
            ? (selectedColor ?? theme.foreground(recipe.selectedForeground))
            : (inactiveColor ?? theme.colors.textMuted)
        let iconWeight = DeskPeerTextStyle(
            size: recipe.iconSize,
            weight: isSelected ? recipe.selectedIconWeight : recipe.unselectedIconWeight
        ).fontWeight
        let textStyle = DeskPeerTextStyle(
            size: recipe.textSize,
            weight: isSelected ? recipe.selectedTextWeight : recipe.unselectedTextWeight
        )
        return Button {
            guard !isSelected else { return }
            withAnimation(
                selectionAnimation ?? DeskPeerMotion.selection(reduced: reduceMotion)
            ) {
                onSelect(item.id)
            }
        } label: {
            VStack(spacing: 3) {
                if recipe.kind == .flat, recipe.showsIndicator {
                    ZStack {
                        Color.clear.frame(width: 24, height: 3)
                        if isSelected {
                            Capsule()
                                .fill(theme.colors.accent)
                                .frame(width: 24, height: 3)
                                .matchedGeometryEffect(id: "deskPeerBarIndicator", in: thumbNamespace)
                        }
                    }
                }
                ZStack(alignment: .topTrailing) {
                    Image(systemName: item.icon)
                        .font(.system(size: recipe.iconSize, weight: iconWeight))
                        .frame(width: 26, height: 20)
                    if let badge = item.badge, !badge.isEmpty {
                        Text(badge)
                            .deskPeerFont(theme.text[.caption].weighted(600))
                            .foregroundStyle(theme.colors.textOnPrimary)
                            .padding(.horizontal, 4)
                            .frame(minWidth: 14, minHeight: 14)
                            .background(theme.colors.danger, in: Capsule())
                            .offset(x: 8, y: -4)
                    }
                }
                Text(item.label)
                    .deskPeerFont(textStyle)
                    .lineLimit(1)
            }
            .foregroundStyle(foreground)
            .frame(maxWidth: .infinity, minHeight: recipe.itemHeight)
            .padding(.vertical, recipe.itemPaddingV)
            .background {
                if isSelected && recipe.kind == .floating {
                    DeskPeerSurface(role: .thumb, radius: theme.radii.lg) {
                        Color.clear
                    }
                    .matchedGeometryEffect(id: "deskPeerBarThumb", in: thumbNamespace)
                }
            }
            .contentShape(Rectangle())
            .animation(
                recipe.showsIndicator ? DeskPeerMotion.feedback(reduced: reduceMotion) : nil,
                value: isSelected
            )
        }
        .buttonStyle(
            DeskPeerPressButtonStyle(
                scale: recipe.pressScale,
                offsetY: recipe.pressOffsetY,
                pressedOpacity: recipe.pressOpacity,
                reducedMotion: reduceMotion,
                animation: pressAnimation
            )
        )
        .accessibilityAddTraits(isSelected ? .isSelected : [])
    }
}

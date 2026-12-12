import SwiftUI
import UIKit

struct DeskPeerSegmentItem: Sendable {
    let label: String
    var icon: String?
    var badge: String?
    var disabled: Bool

    init(_ label: String, icon: String? = nil, badge: String? = nil, disabled: Bool = false) {
        self.label = label
        self.icon = icon
        self.badge = badge
        self.disabled = disabled
    }
}

/// Shared segmented control. The theme recipe chooses the 12T thumb, minimal
/// chips or N4 groove presentation; selection and accessibility semantics stay
/// identical across all three.
struct DeskPeerSegmented: View {
    @Environment(\.deskPeerThemeStyle) private var theme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Namespace private var thumbNamespace
    @State private var hoveredIndex: Int?

    let items: [DeskPeerSegmentItem]
    let selected: Int
    var disabledIndices: Set<Int> = []
    var disabledOpacity: Double?
    var highlightOnHover: Bool?
    var selectionAnimation: Animation?
    let onSelect: (Int) -> Void

    private var recipe: DeskPeerSegmentedRecipe {
        theme.recipes.segmented
    }

    private var resolvedHighlightOnHover: Bool {
        highlightOnHover ?? recipe.highlightOnHover
    }

    private var resolvedDisabledOpacity: Double {
        disabledOpacity ?? recipe.disabledOpacity
    }

    private var resolvedSelectionAnimation: Animation? {
        if let selectionAnimation { return selectionAnimation }
        if reduceMotion, let reducedTime = recipe.selectionReducedTime {
            return .easeOut(duration: reducedTime)
        }
        return recipe.selectionSpring.map(DeskPeerMotion.spring)
    }

    private var textStyle: DeskPeerTextStyle {
        theme.text[recipe.textRole].weighted(recipe.fontWeight)
    }

    var body: some View {
        Group {
            if recipe.kind == .chips {
                HStack(spacing: recipe.gap) {
                    ForEach(Array(items.enumerated()), id: \.offset) { index, item in
                        chip(index: index, item: item)
                    }
                }
                .frame(height: recipe.trackHeight)
            } else {
                DeskPeerSurface(role: .groove, radius: recipe.radius) {
                    HStack(spacing: recipe.gap) {
                        ForEach(Array(items.enumerated()), id: \.offset) { index, item in
                            segment(index: index, item: item)
                        }
                    }
                    .padding(recipe.trackPadding)
                    .frame(height: recipe.trackHeight)
                }
            }
        }
    }

    private func segment(index: Int, item: DeskPeerSegmentItem) -> some View {
        let isDisabled = isItemDisabled(index, item: item)
        let isSelected = index == selected && !isDisabled
        let foreground = segmentForeground(index: index, selected: isSelected, disabled: isDisabled)
        return Button {
            select(index, disabled: isDisabled)
        } label: {
            ZStack {
                if isSelected {
                    DeskPeerSurface(
                        role: .thumb,
                        radius: recipe.itemRadius,
                        state: (resolvedHighlightOnHover && hoveredIndex == index) ? .hovered : []
                    ) {
                        Color.clear
                    }
                    .matchedGeometryEffect(id: "deskPeerSegmentThumb", in: thumbNamespace)
                }
                HStack(spacing: theme.spacing.xs) {
                    if let icon = item.icon {
                        Image(systemName: icon)
                            .font(.system(size: 13, weight: textStyle.fontWeight))
                    }
                    Text(item.label)
                        .deskPeerFont(textStyle)
                        .lineLimit(1)
                        .minimumScaleFactor(0.82)
                    if let badge = item.badge, !badge.isEmpty {
                        badgeView(badge, selected: isSelected)
                    }
                }
                .padding(.horizontal, recipe.itemPaddingX)
                .foregroundStyle(foreground)
                .frame(maxWidth: .infinity, minHeight: recipe.itemHeight)
            }
            .contentShape(RoundedRectangle(cornerRadius: recipe.itemRadius, style: .continuous))
        }
        .buttonStyle(.plain)
        .disabled(isDisabled)
        .opacity(isDisabled ? resolvedDisabledOpacity : 1)
        .onHover { inside in
            guard resolvedHighlightOnHover else { return }
            hoveredIndex = inside ? index : (hoveredIndex == index ? nil : hoveredIndex)
        }
        .accessibilityAddTraits(isSelected ? .isSelected : [])
    }

    private func chip(index: Int, item: DeskPeerSegmentItem) -> some View {
        let isDisabled = isItemDisabled(index, item: item)
        let isSelected = index == selected && !isDisabled
        let foreground = isSelected ? theme.colors.accent : theme.colors.textSecondary
        let background = isSelected ? theme.colors.accentSoft : theme.colors.surfaceAlt
        let border = isSelected ? theme.colors.accentBorder : theme.colors.border
        let shape = Capsule()
        return Button {
            select(index, disabled: isDisabled)
        } label: {
            HStack(spacing: theme.spacing.xs) {
                if let icon = item.icon {
                    Image(systemName: icon)
                        .font(.system(size: 12, weight: textStyle.fontWeight))
                }
                Text(item.label)
                    .deskPeerFont(textStyle)
                    .lineLimit(1)
                    .minimumScaleFactor(0.86)
                if let badge = item.badge, !badge.isEmpty {
                    badgeView(badge, selected: isSelected)
                }
            }
            .foregroundStyle(foreground)
            .padding(.horizontal, recipe.itemPaddingX)
            .frame(maxWidth: .infinity)
            .frame(minHeight: recipe.itemHeight)
            .background(background, in: shape)
            .overlay(shape.stroke(border, lineWidth: 1))
            .contentShape(shape)
        }
        .buttonStyle(.plain)
        .disabled(isDisabled)
        .opacity(isDisabled ? resolvedDisabledOpacity : 1)
        .accessibilityAddTraits(isSelected ? .isSelected : [])
    }

    private func badgeView(_ badge: String, selected: Bool) -> some View {
        Text(badge)
            .deskPeerFont(theme.text[.caption].weighted(600))
            .foregroundStyle(selected ? theme.colors.textOnPrimary : theme.colors.textSecondary)
            .padding(.horizontal, 6)
            .padding(.vertical, 1)
            .background(
                selected ? theme.colors.primaryFill : theme.colors.keycap,
                in: Capsule()
            )
    }

    private func segmentForeground(index: Int, selected: Bool, disabled: Bool) -> Color {
        if disabled { return theme.colors.textMuted }
        let hovered = resolvedHighlightOnHover && hoveredIndex == index
        return (selected || hovered) ? theme.colors.textPrimary : theme.colors.textMuted
    }

    private func isItemDisabled(_ index: Int, item: DeskPeerSegmentItem) -> Bool {
        item.disabled || disabledIndices.contains(index)
    }

    private func select(_ index: Int, disabled: Bool) {
        guard !disabled, index != selected else { return }
        if recipe.hapticOnSelect {
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
        }
        withAnimation(resolvedSelectionAnimation ?? DeskPeerMotion.selection(reduced: reduceMotion)) {
            onSelect(index)
        }
    }
}

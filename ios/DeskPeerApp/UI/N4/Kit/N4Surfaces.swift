import DeskPeerCore
import SwiftUI
import UIKit

/// Tactile N4 press physics ButtonStyle (spring scale + vertical dip + light haptic).
struct N4TactileButtonStyle: ButtonStyle {
    @Environment(\.accessibilityReduceMotion) private var reducedMotion

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .scaleEffect(configuration.isPressed ? N4MotionTokensGen.pressScale : 1.0)
            .offset(y: configuration.isPressed ? 1.5 : 0.0)
            .animation(N4Motion.snappy(reduced: reducedMotion), value: configuration.isPressed)
    }
}

struct N4HeroCard<Content: View>: View {
    @Environment(\.n4Palette) private var n4
    var padding: CGFloat = N4TokensGen.spaceS5
    @ViewBuilder var content: () -> Content

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusXl, style: .continuous)
        VStack(alignment: .leading, spacing: 0) {
            content()
        }
        .padding(padding)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(n4.heroGradient, in: shape)
        .overlay(alignment: .top) {
            Capsule()
                .fill(LinearGradient(colors: [.clear, n4.heroSpecular, n4.heroSpecular, .clear], startPoint: .leading, endPoint: .trailing))
                .frame(height: 1)
                .padding(.horizontal, 16)
                .padding(.top, 1)
        }
        .overlay(shape.stroke(n4.chamferGradient(n4.chamferHero), lineWidth: n4.rimWidth))
        .shadow(color: n4.heroDropFar, radius: N4TokensGen.shadowHeroElevation2Blur * 0.5, x: 0, y: N4TokensGen.shadowHeroElevation2Y)
        .shadow(color: n4.heroDropNear, radius: N4TokensGen.shadowHeroElevation3Blur * 0.5, x: 0, y: N4TokensGen.shadowHeroElevation3Y)
    }
}

struct N4RaisedCard<Content: View>: View {
    @Environment(\.n4Palette) private var n4
    var padding: CGFloat = N4TokensGen.spaceS4
    @ViewBuilder var content: () -> Content

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusLg, style: .continuous)
        VStack(alignment: .leading, spacing: 0) {
            content()
        }
        .padding(padding)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(n4.raisedGradient, in: shape)
        .overlay(alignment: .top) {
            Capsule()
                .fill(LinearGradient(colors: [.clear, n4.cardSpecular, n4.cardSpecular, .clear], startPoint: .leading, endPoint: .trailing))
                .frame(height: 1)
                .padding(.horizontal, 14)
                .padding(.top, 1)
        }
        .overlay(shape.stroke(n4.chamferGradient(n4.chamferRaised), lineWidth: n4.rimWidth))
        .shadow(color: n4.cardDrop, radius: N4TokensGen.shadowCardElevation2Blur * 0.5, x: 0, y: N4TokensGen.shadowCardElevation2Y)
    }
}

struct N4PrimaryButton: View {
    @Environment(\.n4Palette) private var n4
    let title: String
    var icon: String? = nil
    var loading: Bool = false
    var disabled: Bool = false
    let action: () -> Void

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        Button {
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            action()
        } label: {
            HStack(spacing: N4TokensGen.spaceS2) {
                if loading {
                    ProgressView().tint(n4.textOnPrimary)
                } else {
                    if let icon {
                        Image(systemName: icon).font(.system(size: 15, weight: .semibold))
                    }
                    Text(title).font(.system(size: N4TokensGen.textBase, weight: .semibold)).lineLimit(1)
                }
            }
            .foregroundStyle(n4.textOnPrimary)
            .frame(maxWidth: .infinity, minHeight: 48)
            .background(n4.primaryGradient, in: shape)
            .overlay(alignment: .top) {
                Capsule().fill(n4.cardSpecular).frame(height: 1).padding(.horizontal, 14).padding(.top, 1)
            }
            .overlay(shape.stroke(n4.chamferGradient(n4.chamferPrimary), lineWidth: n4.rimWidth))
            .shadow(color: disabled ? .clear : n4.cardDrop, radius: 6, x: 0, y: 3)
            .opacity((disabled && !loading) ? N4MotionTokensGen.disabledOpacity : 1.0)
        }
        .buttonStyle(N4TactileButtonStyle())
        .disabled(disabled || loading)
    }
}

struct N4SecondaryButton: View {
    @Environment(\.n4Palette) private var n4
    let title: String
    var icon: String? = nil
    var danger: Bool = false
    var disabled: Bool = false
    let action: () -> Void

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        let fg = danger ? n4.danger : n4.textPrimary
        Button(action: action) {
            HStack(spacing: N4TokensGen.spaceS2) {
                if let icon {
                    Image(systemName: icon).font(.system(size: 14, weight: .semibold))
                }
                Text(title).font(.system(size: N4TokensGen.textBase, weight: .semibold)).lineLimit(1)
            }
            .foregroundStyle(fg)
            .frame(maxWidth: .infinity, minHeight: 44)
            .background {
                if danger {
                    shape.fill(n4.dangerSoft)
                } else {
                    shape.fill(n4.keycapGradient)
                }
            }
            .overlay {
                if danger {
                    shape.stroke(n4.danger.opacity(0.45), lineWidth: n4.rimWidth)
                } else {
                    shape.stroke(n4.chamferGradient(n4.chamferKeycap), lineWidth: n4.rimWidth)
                }
            }
            .shadow(color: (danger || disabled) ? .clear : n4.thumbDrop, radius: 2, x: 0, y: 1)
            .opacity(disabled ? N4MotionTokensGen.disabledOpacity : 1.0)
        }
        .buttonStyle(N4TactileButtonStyle())
        .disabled(disabled)
    }
}

/// Signature Desktop-grade N4 SegmentedGroove with carved inner shadow and SwiftUI matchedGeometryEffect sliding thumb.
struct N4SegmentedRow: View {
    @Environment(\.n4Palette) private var n4
    @Environment(\.accessibilityReduceMotion) private var reducedMotion
    @Namespace private var thumbNamespace
    let items: [String]
    let selectedIndex: Int
    let onSelect: (Int) -> Void

    var body: some View {
        let grooveShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        let thumbShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        HStack(spacing: 2) {
            ForEach(Array(items.enumerated()), id: \.offset) { idx, label in
                let selected = idx == selectedIndex
                Button {
                    if idx != selectedIndex {
                        UIImpactFeedbackGenerator(style: .light).impactOccurred()
                        withAnimation(N4Motion.snappy(reduced: reducedMotion)) {
                            onSelect(idx)
                        }
                    }
                } label: {
                    Text(label)
                        .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                        .foregroundStyle(selected ? n4.textPrimary : n4.textMuted)
                        .lineLimit(1)
                        .minimumScaleFactor(0.82)
                        .frame(maxWidth: .infinity, minHeight: 36)
                        .padding(.horizontal, N4TokensGen.spaceS2)
                        .background {
                            if selected {
                                thumbShape
                                    .fill(n4.thumbGradient)
                                    .overlay(thumbShape.stroke(n4.chamferGradient(n4.chamferThumb), lineWidth: n4.rimWidth))
                                    .shadow(color: n4.thumbDrop, radius: 2.5, x: 0, y: 1)
                                    .matchedGeometryEffect(id: "segThumb", in: thumbNamespace)
                            }
                        }
                }
                .buttonStyle(.plain)
            }
        }
        .padding(4)
        .background(n4.grooveGradient, in: grooveShape)
        .overlay(alignment: .top) {
            LinearGradient(colors: [n4.grooveInsetShadow, .clear], startPoint: .top, endPoint: .bottom)
                .frame(height: 5)
                .clipShape(grooveShape)
                .allowsHitTesting(false)
        }
        .overlay(grooveShape.stroke(n4.chamferGradient(n4.chamferGroove), lineWidth: n4.rimWidth))
    }
}

struct N4StatusPill: View {
    let text: String
    let fg: Color
    let bg: Color
    var dotColor: Color? = nil

    var body: some View {
        HStack(spacing: 6) {
            if let dotColor { Circle().fill(dotColor).frame(width: 7, height: 7) }
            Text(text).font(.system(size: N4TokensGen.textXs, weight: .semibold)).foregroundStyle(fg).lineLimit(1)
        }
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.vertical, 5)
        .background(bg, in: Capsule())
        .overlay(Capsule().stroke(fg.opacity(0.22), lineWidth: 1))
    }
}

struct N4SectionLabel: View {
    @Environment(\.n4Palette) private var n4
    let text: String

    var body: some View {
        Text(text)
            .font(.system(size: N4TokensGen.textXs, weight: .semibold))
            .foregroundStyle(n4.textMuted)
            .padding(.leading, 4)
            .padding(.bottom, N4TokensGen.spaceS1)
    }
}

struct N4BottomBar: View {
    @Environment(\.n4Palette) private var n4
    @Environment(\.accessibilityReduceMotion) private var reducedMotion
    @Namespace private var navNamespace
    @Binding var selectedTab: AppTab
    let isLoggedIn: Bool

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusXl, style: .continuous)
        HStack(spacing: 4) {
            item(title: isLoggedIn ? L10n.t("设备") : L10n.t("登录"), icon: isLoggedIn ? "desktopcomputer" : "person.crop.circle", tab: .devices)
            item(title: L10n.t("远控码"), icon: "qrcode.viewfinder", tab: .guestCode)
            item(title: L10n.t("设置"), icon: "gearshape", tab: .settings)
        }
        .padding(5)
        .background(n4.heroGradient, in: shape)
        .overlay(shape.stroke(n4.chamferGradient(n4.chamferHero), lineWidth: n4.rimWidth))
        .shadow(color: n4.heroDropNear, radius: 10, x: 0, y: 4)
        .padding(.horizontal, N4TokensGen.spaceS4)
        .padding(.vertical, N4TokensGen.spaceS2)
        .background(n4.canvasBg.ignoresSafeArea(edges: .bottom))
    }

    private func item(title: String, icon: String, tab: AppTab) -> some View {
        let selected = (selectedTab == tab)
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusLg, style: .continuous)
        return Button {
            if selectedTab != tab {
                UIImpactFeedbackGenerator(style: .light).impactOccurred()
                withAnimation(N4Motion.snappy(reduced: reducedMotion)) {
                    selectedTab = tab
                }
            }
        } label: {
            VStack(spacing: 3) {
                Image(systemName: icon).font(.system(size: 17, weight: .semibold))
                Text(title).font(.system(size: N4TokensGen.textXs, weight: .semibold)).lineLimit(1)
            }
            .foregroundStyle(selected ? n4.textPrimary : n4.textMuted)
            .frame(maxWidth: .infinity, minHeight: 46)
            .background {
                if selected {
                    shape
                        .fill(n4.thumbGradient)
                        .overlay(shape.stroke(n4.chamferGradient(n4.chamferThumb), lineWidth: n4.rimWidth))
                        .shadow(color: n4.thumbDrop, radius: 2.5, x: 0, y: 1)
                        .matchedGeometryEffect(id: "navThumb", in: navNamespace)
                }
            }
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}

/// 2x2 Ceramic mode selector for Desktop / File Transfer / Agent CLI / Remote Shell without cramped clipping.
struct N4SessionKindPicker: View {
    @Environment(\.n4Palette) private var n4
    @Environment(\.accessibilityReduceMotion) private var reducedMotion
    @Binding var selection: SessionKind

    private var modes: [(kind: SessionKind, title: String, icon: String)] {
        [
            (.desktop, L10n.t("远程桌面"), "desktopcomputer"),
            (.files, L10n.t("文件管理"), "folder.badge.gearshape"),
            (.agent, "Agent CLI", "sparkles"),
            (.shell, L10n.t("远程 Shell"), "terminal"),
        ]
    }

    var body: some View {
        let grooveShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        let tileShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        let columns = [GridItem(.flexible(), spacing: 6), GridItem(.flexible(), spacing: 6)]

        LazyVGrid(columns: columns, spacing: 6) {
            ForEach(modes, id: \.kind) { mode in
                let selected = (selection == mode.kind)
                Button {
                    if selection != mode.kind {
                        UIImpactFeedbackGenerator(style: .light).impactOccurred()
                        withAnimation(N4Motion.snappy(reduced: reducedMotion)) {
                            selection = mode.kind
                        }
                    }
                } label: {
                    HStack(spacing: 6) {
                        Image(systemName: mode.icon)
                            .font(.system(size: 13, weight: .semibold))
                        Text(mode.title)
                            .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                            .lineLimit(1)
                            .minimumScaleFactor(0.85)
                    }
                    .foregroundStyle(selected ? n4.textPrimary : n4.textMuted)
                    .frame(maxWidth: .infinity, minHeight: 38)
                    .padding(.horizontal, N4TokensGen.spaceS2)
                    .background {
                        if selected {
                            tileShape
                                .fill(n4.thumbGradient)
                                .overlay(tileShape.stroke(n4.chamferGradient(n4.chamferThumb), lineWidth: n4.rimWidth))
                                .shadow(color: n4.thumbDrop, radius: 2, x: 0, y: 1)
                        }
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
        }
        .padding(4)
        .background(n4.grooveGradient, in: grooveShape)
        .overlay(grooveShape.stroke(n4.chamferGradient(n4.chamferGroove), lineWidth: n4.rimWidth))
    }
}

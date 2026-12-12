import DeskPeerCore
import SwiftUI
import UIKit

struct N4BottomBar: View {
    @Environment(\.n4Palette) private var n4
    @Environment(\.accessibilityReduceMotion) private var reducedMotion
    @Binding var selectedTab: AppTab
    let isLoggedIn: Bool

    private var items: [DeskPeerBarItem] {
        [
            DeskPeerBarItem(
                id: AppTab.devices.navigationID,
                label: isLoggedIn ? L10n.t("设备") : L10n.t("登录"),
                icon: isLoggedIn ? "desktopcomputer" : "person.crop.circle"
            ),
            DeskPeerBarItem(id: AppTab.guestCode.navigationID, label: L10n.t("远控码"), icon: "qrcode.viewfinder"),
            DeskPeerBarItem(id: AppTab.settings.navigationID, label: L10n.t("设置"), icon: "gearshape"),
        ]
    }

    private var floatingStyle: DeskPeerSurfaceStyle {
        DeskPeerSurfaceStyle(
            gradient: [n4.heroStart, n4.heroEnd],
            borderGradient: n4.chamferHero,
            borderWidth: n4.rimWidth,
            content: n4.textPrimary,
            shadow: DeskPeerShadow(color: n4.heroDropNear, radius: 10, x: 0, y: 4)
        )
    }

    var body: some View {
        DeskPeerBottomBarView(
            items: items,
            selected: selectedTab.navigationID,
            selectionAnimation: N4Motion.snappy(reduced: reducedMotion),
            selectedColor: n4.textPrimary,
            inactiveColor: n4.textMuted,
            floatingSurfaceStyle: floatingStyle
        ) { id in
            guard let tab = AppTab(navigationID: id), tab != selectedTab else { return }
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            selectedTab = tab
        }
        .padding(.horizontal, N4TokensGen.spaceS4)
        .padding(.vertical, N4TokensGen.spaceS2)
        .background(n4.canvasBg.ignoresSafeArea(edges: .bottom))
        .environment(\.deskPeerThemeStyle, .n4(dark: n4.dark, highContrast: false))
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

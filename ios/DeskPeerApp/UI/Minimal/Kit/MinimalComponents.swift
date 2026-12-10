import DeskPeerCore
import SwiftUI

struct MinimalCard<Content: View>: View {
    @Environment(\.deskPeerPalette) private var p
    var padding: CGFloat = 16
    var background: Color? = nil
    var borderColor: Color? = nil
    var radius: CGFloat = 16
    var onTap: (() -> Void)? = nil
    @ViewBuilder var content: () -> Content

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: radius, style: .continuous)
        VStack(alignment: .leading, spacing: 0, content: content)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(padding)
            .background(background ?? p.surface, in: shape)
            .overlay(shape.stroke(borderColor ?? p.border, lineWidth: 1))
            .contentShape(shape)
            .onTapGesture { onTap?() }
    }
}

struct MinimalSectionHeader: View {
    @Environment(\.deskPeerPalette) private var p
    let title: String
    var count: Int? = nil
    var expanded: Bool? = nil
    var onTap: (() -> Void)? = nil

    var body: some View {
        HStack(spacing: 8) {
            Text(title)
                .font(.system(size: 12, weight: .semibold))
                .foregroundStyle(p.textSecondary)
                .lineLimit(1)
            if let count {
                Text("\(count)")
                    .font(.system(size: 12, weight: .medium))
                    .foregroundStyle(p.textMuted)
            }
            Spacer(minLength: 0)
            if let expanded {
                Image(systemName: expanded ? "chevron.down" : "chevron.right")
                    .font(.system(size: 12, weight: .semibold))
                    .foregroundStyle(p.textMuted)
            }
        }
        .padding(.horizontal, 2)
        .padding(.vertical, 4)
        .contentShape(Rectangle())
        .onTapGesture { onTap?() }
    }
}

struct MinimalPillButton: View {
    @Environment(\.deskPeerPalette) private var p
    let title: String
    var icon: String? = nil
    var filled: Bool = true
    var disabled: Bool = false
    var loading: Bool = false
    var expands: Bool = false
    var action: () -> Void

    private var foreground: Color {
        if !filled { return disabled ? p.textMuted : p.textPrimary }
        return p.accentText
    }

    private var background: Color {
        if !filled { return p.surface }
        return disabled ? p.accent.opacity(0.35) : p.accent
    }

    var body: some View {
        Button(action: action) {
            HStack(spacing: 7) {
                if loading {
                    ProgressView()
                        .tint(foreground)
                        .scaleEffect(0.65)
                        .frame(width: 16, height: 16)
                } else if let icon {
                    Image(systemName: icon)
                        .font(.system(size: 14, weight: .semibold))
                }
                Text(title)
                    .font(.system(size: 13, weight: .semibold))
                    .lineLimit(1)
            }
            .foregroundStyle(foreground)
            .padding(.horizontal, 18)
            .frame(maxWidth: expands ? .infinity : nil, minHeight: 44)
            .background(background, in: Capsule())
            .overlay(Capsule().stroke(filled ? Color.clear : p.border, lineWidth: 1))
            .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .disabled(disabled || loading)
    }
}

struct MinimalIconButton: View {
    @Environment(\.deskPeerPalette) private var p
    let icon: String
    let label: String
    var disabled: Bool = false
    var action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: icon)
                .font(.system(size: 16, weight: .medium))
                .foregroundStyle(disabled ? p.textMuted : p.textSecondary)
                .frame(width: 38, height: 38)
                .background(p.surface, in: Circle())
                .overlay(Circle().stroke(p.border, lineWidth: 1))
        }
        .buttonStyle(.plain)
        .disabled(disabled)
        .accessibilityLabel(label)
    }
}

struct MinimalStatusPill: View {
    @Environment(\.deskPeerPalette) private var p
    let text: String
    var dotColor: Color? = nil
    var background: Color? = nil
    var foreground: Color? = nil

    var body: some View {
        HStack(spacing: 5) {
            if let dotColor {
                Circle().fill(dotColor).frame(width: 6, height: 6)
            }
            Text(text)
                .font(.system(size: 12, weight: .medium))
                .foregroundStyle(foreground ?? p.textPrimary)
                .lineLimit(1)
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 5)
        .background(background ?? p.surface, in: Capsule())
        .overlay(Capsule().stroke(p.border, lineWidth: 1))
    }
}

struct MinimalChip: View {
    @Environment(\.deskPeerPalette) private var p
    let text: String
    let selected: Bool
    var expands: Bool = true
    var action: () -> Void

    var body: some View {
        Button(action: action) {
            Text(text)
                .font(.system(size: 12, weight: .semibold))
                .foregroundStyle(selected ? p.accent : p.textSecondary)
                .lineLimit(1)
                .minimumScaleFactor(0.86)
                .padding(.horizontal, 12)
                .frame(maxWidth: expands ? .infinity : nil, minHeight: 38)
                .background(selected ? p.accentSoft : p.surfaceAlt, in: Capsule())
                .overlay(Capsule().stroke(selected ? p.accentBorder : p.border, lineWidth: 1))
                .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}

struct MinimalQuickChip: View {
    @Environment(\.deskPeerPalette) private var p
    let icon: String
    let label: String
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            VStack(spacing: 5) {
                Image(systemName: icon)
                    .font(.system(size: 18, weight: .medium))
                    .foregroundStyle(p.accent)
                Text(label)
                    .font(.system(size: 12, weight: .medium))
                    .foregroundStyle(p.textPrimary)
                    .lineLimit(1)
                    .minimumScaleFactor(0.8)
            }
            .frame(maxWidth: .infinity, minHeight: 68)
            .background(p.surface, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: 14, style: .continuous).stroke(p.border, lineWidth: 1))
            .contentShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
        }
        .buttonStyle(.plain)
    }
}

struct MinimalAvatar: View {
    @Environment(\.deskPeerPalette) private var p
    let label: String
    var size: CGFloat = 56

    var body: some View {
        Text(label)
            .font(.system(size: size * 0.36, weight: .bold))
            .foregroundStyle(p.accent)
            .frame(width: size, height: size)
            .background(p.accentSoft, in: Circle())
            .overlay(Circle().stroke(p.accentBorder, lineWidth: 1))
    }
}

struct MinimalFieldBox<Content: View>: View {
    @Environment(\.deskPeerPalette) private var p
    var focused: Bool = false
    @ViewBuilder var content: () -> Content

    var body: some View {
        content()
            .padding(.horizontal, 13)
            .frame(minHeight: 46)
            .background(p.surfaceAlt, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
            .overlay(
                RoundedRectangle(cornerRadius: 12, style: .continuous)
                    .stroke(focused ? p.accent : Color.clear, lineWidth: 1)
            )
    }
}

struct MinimalToggleRow: View {
    @Environment(\.deskPeerPalette) private var p
    let title: String
    var subtitle: String = ""
    @Binding var isOn: Bool

    var body: some View {
        HStack(spacing: 12) {
            VStack(alignment: .leading, spacing: 2) {
                Text(title)
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(p.textPrimary)
                if !subtitle.isEmpty {
                    Text(subtitle)
                        .font(.system(size: 12))
                        .foregroundStyle(p.textMuted)
                }
            }
            Spacer(minLength: 0)
            Toggle("", isOn: $isOn)
                .labelsHidden()
                .tint(p.accent)
        }
    }
}

func minimalDeviceMetaText(_ device: Device) -> String {
    let platform: String = {
        switch device.platform.lowercased() {
        case "windows": return "Windows"
        case "darwin", "macos": return "macOS"
        case "linux": return "Linux"
        case "android": return "Android"
        case "ios": return "iOS"
        default: return device.platform.isEmpty ? "Unknown" : device.platform
        }
    }()
    let status: String = {
        if device.isWoLRelay { return L10n.t("WoL 网关") }
        if device.role.lowercased() == "controller" { return L10n.t("控制器") }
        return device.online ? L10n.t("在线") : L10n.t("离线")
    }()
    let code = RemoteCodeFormatter.format(device.deviceCode)
    return code.isEmpty ? "\(platform) · \(status)" : "\(platform) · \(status) · \(code)"
}

struct MinimalDeviceRow: View {
    @Environment(\.deskPeerPalette) private var p
    let device: Device
    let onTap: () -> Void
    let onToggleFavorite: () -> Void

    var body: some View {
        HStack(spacing: 11) {
            Image(systemName: device.isMobilePlatform ? "iphone" : "desktopcomputer")
                .font(.system(size: 17, weight: .medium))
                .foregroundStyle(device.online ? p.accent : p.textMuted)
                .frame(width: 38, height: 38)
                .background(
                    device.online ? p.accentSoft : p.surfaceAlt,
                    in: RoundedRectangle(cornerRadius: 11, style: .continuous)
                )

            VStack(alignment: .leading, spacing: 3) {
                Text(device.name)
                    .font(.system(size: 15, weight: .semibold))
                    .foregroundStyle(p.textPrimary)
                    .lineLimit(1)
                Text(minimalDeviceMetaText(device))
                    .font(.system(size: 12))
                    .foregroundStyle(p.textMuted)
                    .lineLimit(1)
            }
            Spacer(minLength: 0)

            Button(action: onToggleFavorite) {
                Image(systemName: device.favorite ? "star.fill" : "star")
                    .font(.system(size: 16, weight: .medium))
                    .foregroundStyle(device.favorite ? p.warning : p.textMuted)
                    .frame(width: 34, height: 34)
            }
            .buttonStyle(.plain)
            .accessibilityLabel(device.favorite ? L10n.t("取消收藏") : L10n.t("收藏"))

            MinimalStatusPill(
                text: device.online ? L10n.t("在线") : L10n.t("离线"),
                dotColor: device.online ? p.success : p.textMuted,
                background: device.online ? p.successSoft : p.surfaceAlt,
                foreground: device.online ? p.success : p.textMuted
            )
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 11)
        .background(p.surface, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: 14, style: .continuous).stroke(p.border, lineWidth: 1))
        .contentShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
        .onTapGesture(perform: onTap)
    }
}

struct MinimalBottomBar: View {
    @Environment(\.deskPeerPalette) private var p
    @Binding var selectedTab: AppTab
    let isLoggedIn: Bool

    var body: some View {
        VStack(spacing: 0) {
            Rectangle().fill(p.border).frame(height: 1)
            HStack(spacing: 8) {
                item(title: L10n.t("我的设备"), icon: "desktopcomputer", tab: .devices)
                item(title: L10n.t("协助"), icon: "qrcode.viewfinder", tab: .guestCode)
                item(title: L10n.t("我的"), icon: "person", tab: .settings)
            }
            .padding(.horizontal, 8)
            .padding(.vertical, 4)
        }
        .background(p.surface.ignoresSafeArea(edges: .bottom))
    }

    private func item(title: String, icon: String, tab: AppTab) -> some View {
        let selected = selectedTab == tab
        return Button {
            withAnimation(.easeOut(duration: 0.18)) {
                selectedTab = tab
            }
        } label: {
            VStack(spacing: 3) {
                Image(systemName: icon)
                    .font(.system(size: 20, weight: selected ? .semibold : .regular))
                Text(title)
                    .font(.system(size: 12, weight: selected ? .semibold : .medium))
                    .lineLimit(1)
            }
            .foregroundStyle(selected ? p.accent : p.textMuted)
            .frame(maxWidth: .infinity, minHeight: 50)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}

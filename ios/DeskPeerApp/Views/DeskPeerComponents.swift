import DeskPeerCore
import SwiftUI

struct BrandLockup: View {
    @Environment(\.deskPeerPalette) private var p
    var compact: Bool = false

    var body: some View {
        HStack(spacing: 9) {
            DeskPeerMark(size: compact ? 28 : 32)
            VStack(alignment: .leading, spacing: 1) {
                Text("DeskPeer")
                    .font(.system(size: compact ? 16 : 18, weight: .semibold))
                    .tracking(-0.2)
                    .foregroundStyle(p.textPrimary)
                    .lineLimit(1)
                if !compact {
                    Text(p.id == "classic" ? "12T CLASSIC" : "12T OPTICAL")
                        .font(.system(size: 9.5, weight: .bold))
                        .tracking(1.2)
                        .foregroundStyle(p.accent)
                        .lineLimit(1)
                }
            }
        }
    }
}

struct PaperPanel<Content: View>: View {
    @Environment(\.deskPeerPalette) private var p
    var highlighted: Bool = false
    var padding: CGFloat = 18
    @ViewBuilder var content: () -> Content

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 18, style: .continuous)
        VStack(alignment: .leading, spacing: 0) {
            content()
        }
        .padding(padding)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(highlighted ? p.surfaceAlt : p.surface)
        .foregroundStyle(p.textPrimary)
        .clipShape(shape)
        .overlay(shape.stroke(highlighted ? p.accentBorder : p.border, lineWidth: 1))
    }
}

struct PrimaryActionButton: View {
    @Environment(\.deskPeerPalette) private var p
    let title: String
    var icon: String? = nil
    var loading: Bool = false
    var disabled: Bool = false
    let action: () -> Void

    var body: some View {
        let active = !disabled
        let shape = RoundedRectangle(cornerRadius: 14, style: .continuous)
        Button(action: action) {
            HStack(spacing: 8) {
                if loading {
                    ProgressView()
                        .tint(active ? p.accentText : p.textMuted)
                        .scaleEffect(0.85)
                } else if let icon {
                    Image(systemName: icon)
                        .font(.subheadline.weight(.semibold))
                }
                Text(title)
                    .font(.system(size: 14.5, weight: .semibold))
                    .lineLimit(1)
                    .minimumScaleFactor(0.85)
            }
            .frame(maxWidth: .infinity, minHeight: 48)
            .padding(.horizontal, 16)
            .background(active ? p.accent : p.surfaceAlt)
            .foregroundStyle(active ? p.accentText : p.textMuted)
            .clipShape(shape)
        }
        .buttonStyle(.plain)
        .disabled(disabled || loading)
    }
}

struct SecondaryActionButton: View {
    @Environment(\.deskPeerPalette) private var p
    let title: String
    var icon: String? = nil
    var disabled: Bool = false
    let action: () -> Void

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 14, style: .continuous)
        Button(action: action) {
            HStack(spacing: 8) {
                if let icon {
                    Image(systemName: icon)
                        .font(.subheadline.weight(.medium))
                        .foregroundStyle(p.accent)
                }
                Text(title)
                    .font(.system(size: 14, weight: .medium))
                    .foregroundStyle(disabled ? p.textMuted : p.textPrimary)
                    .lineLimit(1)
                    .minimumScaleFactor(0.85)
            }
            .frame(maxWidth: .infinity, minHeight: 48)
            .padding(.horizontal, 16)
            .background(p.surfaceAlt)
            .clipShape(shape)
            .overlay(shape.stroke(p.controlBorder.opacity(0.65), lineWidth: 1))
        }
        .buttonStyle(.plain)
        .disabled(disabled)
    }
}

struct StatusPill: View {
    let text: String
    let color: Color

    var body: some View {
        HStack(spacing: 6) {
            Circle()
                .fill(color)
                .frame(width: 6, height: 6)
            Text(text)
                .font(.caption.weight(.medium))
                .foregroundStyle(color)
                .lineLimit(1)
                .fixedSize(horizontal: true, vertical: false)
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 5)
        .background(color.opacity(0.14))
        .clipShape(Capsule())
        .overlay(Capsule().stroke(color.opacity(0.35), lineWidth: 1))
    }
}

struct SectionLabel: View {
    @Environment(\.deskPeerPalette) private var p
    let text: String

    var body: some View {
        Text(text)
            .font(.caption.weight(.semibold))
            .foregroundStyle(p.textMuted)
            .lineLimit(1)
    }
}

struct OptionPillChip: View {
    @Environment(\.deskPeerPalette) private var p
    let label: String
    let selected: Bool
    var filledAccent: Bool = true
    var disabled: Bool = false
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Text(label)
                .font(.caption.weight(.semibold))
                .lineLimit(1)
                .minimumScaleFactor(0.82)
                .frame(maxWidth: .infinity, minHeight: 44)
                .padding(.horizontal, 10)
                .background(
                    selected
                        ? (filledAccent ? p.accent : p.accentSoft)
                        : p.surface
                )
                .foregroundStyle(
                    selected
                        ? (filledAccent ? p.accentText : p.accent)
                        : p.textSecondary
                )
                .clipShape(Capsule())
                .overlay(
                    Capsule().stroke(
                        selected ? (filledAccent ? p.accent : p.accentBorder) : p.border,
                        lineWidth: 1
                    )
                )
                .opacity(disabled ? 0.45 : 1.0)
        }
        .buttonStyle(.plain)
        .disabled(disabled)
    }
}

struct DeskPeerFieldBox<Content: View>: View {
    @Environment(\.deskPeerPalette) private var p
    let label: String
    var error: String? = nil
    @ViewBuilder var content: () -> Content

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 13, style: .continuous)
        VStack(alignment: .leading, spacing: 6) {
            Text(label)
                .font(.caption.weight(.semibold))
                .foregroundStyle(error != nil ? p.danger : p.textSecondary)
            HStack(spacing: 8) {
                content()
            }
            .padding(.horizontal, 13)
            .frame(minHeight: 48)
            .background(p.surfaceAlt)
            .foregroundStyle(p.textPrimary)
            .clipShape(shape)
            .overlay(shape.stroke(error != nil ? p.danger : p.controlBorder.opacity(0.85), lineWidth: 1))
            if let error, !error.isEmpty {
                Text(error)
                    .font(.caption)
                    .foregroundStyle(p.danger)
                    .padding(.leading, 4)
            }
        }
    }
}

struct SessionKindGridPicker: View {
    @Binding var selection: SessionKind

    private let columns = [
        GridItem(.flexible(), spacing: 8),
        GridItem(.flexible(), spacing: 8),
    ]

    var body: some View {
        LazyVGrid(columns: columns, spacing: 8) {
            OptionPillChip(label: L10n.t("远程桌面"), selected: selection == .desktop, filledAccent: true) {
                selection = .desktop
            }
            OptionPillChip(label: L10n.t("文件管理"), selected: selection == .files, filledAccent: true) {
                selection = .files
            }
            OptionPillChip(label: "Agent CLI", selected: selection == .agent, filledAccent: true) {
                selection = .agent
            }
            OptionPillChip(label: L10n.t("远程 Shell"), selected: selection == .shell, filledAccent: true) {
                selection = .shell
            }
        }
    }
}

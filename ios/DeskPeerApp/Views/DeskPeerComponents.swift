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
                    Text("12T OPTICAL")
                        .font(.system(size: 9.5, weight: .bold))
                        .tracking(1.2)
                        .foregroundStyle(p.accent)
                        .lineLimit(1)
                }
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
            DeskPeerChip(label: L10n.t("远程桌面"), selected: selection == .desktop, style: .filled) {
                selection = .desktop
            }
            DeskPeerChip(label: L10n.t("文件管理"), selected: selection == .files, style: .filled) {
                selection = .files
            }
            DeskPeerChip(label: "Agent CLI", selected: selection == .agent, style: .filled) {
                selection = .agent
            }
            DeskPeerChip(label: L10n.t("远程 Shell"), selected: selection == .shell, style: .filled) {
                selection = .shell
            }
        }
    }
}

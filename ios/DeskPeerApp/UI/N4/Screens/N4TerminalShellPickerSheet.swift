import DeskPeerCore
import SwiftUI

struct N4TerminalShellPickerSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.n4Palette) private var n4
    @ObservedObject var terminalStore: SessionTerminalStore
    let onSelectShell: (String) -> Void
    let onSetDefaultShell: (String) -> Void

    private var defaultShellId: String {
        TerminalFramePolicy.effectiveDefaultShellId(
            shells: terminalStore.shells,
            defaultShell: terminalStore.defaultShell
        )
    }

    private var activeShellId: String {
        let current = terminalStore.shellId.trimmingCharacters(in: .whitespacesAndNewlines)
        return current.isEmpty ? defaultShellId : current
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: N4TokensGen.spaceS3) {
                    if terminalStore.shells.isEmpty {
                        Text(L10n.t("暂未获取到目标电脑的可用 Shell 列表。"))
                            .font(.system(size: N4TokensGen.textSm))
                            .foregroundStyle(n4.textMuted)
                            .padding(.vertical, N4TokensGen.spaceS2)
                    } else {
                        DeskPeerSectionLabel(text: L10n.t("选择远程 Shell"))
                        ForEach(terminalStore.shells) { profile in
                            shellRow(profile)
                        }
                    }
                }
                .padding(N4TokensGen.spaceS4)
            }
            .background(n4.canvasBg.ignoresSafeArea())
            .navigationTitle(L10n.t("切换远程 Shell"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbarBackground(n4.canvasBg, for: .navigationBar)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button {
                        dismiss()
                    } label: {
                        Text(L10n.t("关闭"))
                            .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                            .foregroundStyle(n4.textPrimary)
                    }
                }
            }
        }
        .preferredColorScheme(n4.dark ? .dark : .light)
        .tint(n4.focusRing)
    }

    private func shellRow(_ profile: ShellProfile) -> some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        let isActive = (!activeShellId.isEmpty && profile.id == activeShellId)
        let isDefault = (profile.isDefault == true) || (!defaultShellId.isEmpty && profile.id == defaultShellId)

        return HStack(spacing: N4TokensGen.spaceS2) {
            Button {
                onSelectShell(profile.id)
                dismiss()
            } label: {
                VStack(alignment: .leading, spacing: 3) {
                    HStack(spacing: 6) {
                        Image(systemName: "terminal")
                            .font(.system(size: 13, weight: .semibold))
                            .foregroundStyle(isActive ? n4.focusRing : n4.textSecondary)
                        Text(profile.name.isEmpty ? profile.id : profile.name)
                            .font(.system(size: N4TokensGen.textBase, weight: .semibold))
                            .foregroundStyle(n4.textPrimary)
                            .lineLimit(1)
                        if isDefault {
                            Text(L10n.t("默认"))
                                .font(.system(size: N4TokensGen.textXs, weight: .bold))
                                .foregroundStyle(n4.success)
                                .padding(.horizontal, 6)
                                .padding(.vertical, 2)
                                .background(n4.successSoft, in: Capsule())
                        }
                    }
                    if let path = profile.path, !path.isEmpty {
                        Text(path)
                            .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                            .foregroundStyle(n4.textMuted)
                            .lineLimit(1)
                            .truncationMode(.middle)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            if terminalStore.canManageShells && !isDefault {
                Button {
                    onSetDefaultShell(profile.id)
                } label: {
                    Text(L10n.t("设为默认"))
                        .font(.system(size: N4TokensGen.textXs, weight: .bold))
                        .foregroundStyle(n4.focusRing)
                        .lineLimit(1)
                        .fixedSize()
                        .padding(.horizontal, 10)
                        .frame(minHeight: 32)
                        .background(n4.keycapStart, in: Capsule())
                }
                .buttonStyle(.plain)
            }

            if isActive {
                Image(systemName: "checkmark.circle.fill")
                    .foregroundStyle(n4.success)
            }
        }
        .padding(N4TokensGen.spaceS3)
        .background(n4.raisedGradient, in: shape)
        .overlay(shape.stroke(isActive ? n4.focusRing : n4.divider, lineWidth: isActive ? 1.5 : 1))
    }
}

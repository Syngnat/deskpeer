import DeskPeerCore
import SwiftUI

struct N4AgentModePickerButton: View {
    @Environment(\.n4Palette) private var n4
    let modes: [String]
    let selectedMode: String
    let disabled: Bool
    let onSelectMode: (String) -> Void
    @State private var showSheet = false

    private var activeTier: String {
        AgentPermissionMode.normalizeTier(selectedMode)
    }

    private var isFullAccess: Bool {
        activeTier == AgentPermissionMode.fullAccess
    }

    var body: some View {
        Button {
            showSheet = true
        } label: {
            HStack(spacing: 4) {
                Text(AgentModeLabel.localized(for: activeTier))
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                    .foregroundStyle(isFullAccess ? n4.stageWarning : n4.stageText)
                Image(systemName: "chevron.down")
                    .font(.system(size: 10, weight: .semibold))
                    .foregroundStyle(isFullAccess ? n4.stageWarning : n4.stageMuted)
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 5)
            .background(isFullAccess ? n4.stageWarningSoft : n4.stageRaised, in: Capsule())
            .overlay(Capsule().stroke(isFullAccess ? n4.stageWarning : n4.stageBorder, lineWidth: 1))
        }
        .buttonStyle(.plain)
        .disabled(disabled)
        .opacity(disabled ? 0.45 : 1)
        .sheet(isPresented: $showSheet) {
            modeSheetContent
                .presentationDetents([.height(290)])
                .presentationDragIndicator(.visible)
        }
    }

    private var modeSheetContent: some View {
        VStack(alignment: .leading, spacing: 6) {
            ForEach(AgentPermissionMode.allTiers, id: \.self) { tier in
                modeRow(for: tier)
            }
            Spacer(minLength: 0)
        }
        .padding(.horizontal, N4TokensGen.spaceS4)
        .padding(.top, N4TokensGen.spaceS5)
        .padding(.bottom, N4TokensGen.spaceS4)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .background(n4.stageSurface)
        .preferredColorScheme(n4.dark ? .dark : .light)
    }

    private func modeRow(for tier: String) -> some View {
        let selected = (activeTier == tier)
        let dangerous = (tier == AgentPermissionMode.fullAccess)
        let titleColor = dangerous ? n4.stageWarning : n4.stageText
        let descColor = dangerous ? n4.stageWarning : n4.stageMuted
        return Button {
            showSheet = false
            onSelectMode(AgentPermissionMode.resolveWireValue(tier: tier, advertisedModes: modes))
        } label: {
            HStack(alignment: .center, spacing: 12) {
                VStack(alignment: .leading, spacing: 3) {
                    Text(AgentModeLabel.localized(for: tier))
                        .font(.system(size: N4TokensGen.textBase, weight: .medium))
                        .foregroundStyle(titleColor)
                    Text(AgentModeLabel.localizedDescription(for: tier))
                        .font(.system(size: N4TokensGen.textXs))
                        .foregroundStyle(descColor)
                        .fixedSize(horizontal: false, vertical: true)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                if selected {
                    Image(systemName: "checkmark")
                        .font(.system(size: 14, weight: .semibold))
                        .foregroundStyle(titleColor)
                }
            }
            .padding(.horizontal, N4TokensGen.spaceS3)
            .padding(.vertical, 10)
            .background(
                selected ? (dangerous ? n4.stageWarningSoft : n4.stageRaised) : Color.clear,
                in: RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
            )
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}

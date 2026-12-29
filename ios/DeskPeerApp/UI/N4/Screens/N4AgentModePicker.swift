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
                    .lineLimit(1)
                Image(systemName: "chevron.down")
                    .font(.system(size: 10, weight: .semibold))
                    .foregroundStyle(isFullAccess ? n4.stageWarning : n4.stageMuted)
            }
            .fixedSize()
            .padding(.horizontal, 10)
            .padding(.vertical, 6)
            .background(isFullAccess ? n4.stageWarningSoft : n4.stageRaised, in: Capsule())
            .overlay(Capsule().strokeBorder(isFullAccess ? n4.stageWarning : n4.stageBorder, lineWidth: 1))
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

struct N4AgentWrapLayout: Layout {
    var spacing: CGFloat = 6
    var lineSpacing: CGFloat = 6

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let maxWidth = proposal.width ?? .infinity
        let itemProposal = ProposedViewSize(width: maxWidth.isFinite ? maxWidth : nil, height: nil)
        var lineWidth: CGFloat = 0
        var lineHeight: CGFloat = 0
        var totalHeight: CGFloat = 0
        var maxLineWidth: CGFloat = 0
        for subview in subviews {
            let sz = subview.sizeThatFits(itemProposal)
            if lineWidth > 0 && lineWidth + spacing + sz.width > maxWidth {
                maxLineWidth = max(maxLineWidth, lineWidth)
                totalHeight += lineHeight + lineSpacing
                lineWidth = sz.width
                lineHeight = sz.height
            } else {
                lineWidth = lineWidth == 0 ? sz.width : lineWidth + spacing + sz.width
                lineHeight = max(lineHeight, sz.height)
            }
        }
        maxLineWidth = max(maxLineWidth, lineWidth)
        totalHeight += lineHeight
        return CGSize(width: proposal.width ?? maxLineWidth, height: totalHeight)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        let itemProposal = ProposedViewSize(width: bounds.width > 0 ? bounds.width : nil, height: nil)
        var x = bounds.minX
        var y = bounds.minY
        var lineHeight: CGFloat = 0
        for subview in subviews {
            let sz = subview.sizeThatFits(itemProposal)
            if x > bounds.minX && x + sz.width > bounds.maxX + 0.5 {
                x = bounds.minX
                y += lineHeight + lineSpacing
                lineHeight = 0
            }
            subview.place(at: CGPoint(x: x, y: y), proposal: ProposedViewSize(sz))
            x += sz.width + spacing
            lineHeight = max(lineHeight, sz.height)
        }
    }
}

struct N4AgentSlashTriggerButton: View {
    @Environment(\.n4Palette) private var n4
    let disabled: Bool
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Text("/")
                .font(.system(size: N4TokensGen.textBase, weight: .bold, design: .monospaced))
                .foregroundStyle(disabled ? n4.stageMuted.opacity(0.45) : n4.stageAccent)
                .frame(width: 30, height: 32)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(disabled)
        .accessibilityLabel(L10n.t("命令"))
    }
}

struct N4AgentWorktreeToggleButton: View {
    @Environment(\.n4Palette) private var n4
    let active: Bool
    let disabled: Bool
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            if active {
                HStack(spacing: 4) {
                    Image(systemName: "arrow.triangle.branch")
                        .font(.system(size: 11, weight: .semibold))
                    Text(L10n.t("隔离"))
                        .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                        .lineLimit(1)
                }
                .foregroundStyle(n4.stageAccent)
                .padding(.horizontal, 9)
                .frame(height: 30)
                .background(n4.stageAccent.opacity(0.16), in: Capsule())
                .overlay(Capsule().strokeBorder(n4.stageAccent, lineWidth: 1))
                .fixedSize()
            } else {
                Image(systemName: "arrow.triangle.branch")
                    .font(.system(size: 15, weight: .medium))
                    .foregroundStyle(disabled ? n4.stageMuted.opacity(0.45) : n4.stageMuted)
                    .frame(width: 30, height: 32)
                    .contentShape(Rectangle())
            }
        }
        .buttonStyle(.plain)
        .disabled(disabled)
        .accessibilityLabel(active ? L10n.t("隔离分支已开") : L10n.t("隔离分支"))
    }
}

struct N4AgentPtySubHeaderBar: View {
    @Environment(\.n4Palette) private var n4
    let agentState: AgentSessionState
    let subtitleText: String
    let copiedFeedback: Bool
    let hasOutput: Bool
    let canRestart: Bool
    let onBackToChat: () -> Void
    let onOpenModelSheet: () -> Void
    let onCopyOutput: () -> Void
    let onRestart: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 5) {
            HStack(spacing: 6) {
                if agentState.canUseChat {
                    Button(action: onBackToChat) {
                        HStack(spacing: 4) {
                            Image(systemName: "arrow.backward")
                                .font(.system(size: 11, weight: .semibold))
                            Text(L10n.t("对话"))
                                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                                .lineLimit(1)
                        }
                        .foregroundStyle(n4.stageAccent)
                        .padding(.horizontal, 9)
                        .padding(.vertical, 6)
                        .background(n4.stageAccent.opacity(0.16), in: Capsule())
                        .overlay(Capsule().strokeBorder(n4.stageAccent, lineWidth: 1))
                        .fixedSize()
                    }
                    .buttonStyle(.plain)
                    .layoutPriority(1)
                    .accessibilityLabel(L10n.t("返回对话"))
                }

                if agentState.selectedAgent != nil {
                    N4AgentModelEffortPill(
                        agentState: agentState,
                        disabled: false,
                        onTap: onOpenModelSheet
                    )
                }

                Spacer(minLength: 0)

                iconButton(
                    icon: copiedFeedback ? "checkmark" : "doc.on.doc",
                    tint: copiedFeedback ? n4.stageAccent : n4.stageText,
                    label: copiedFeedback ? L10n.t("已复制") : L10n.t("复制"),
                    disabled: !hasOutput,
                    action: onCopyOutput
                )
                .layoutPriority(1)

                iconButton(
                    icon: "arrow.clockwise",
                    tint: n4.stageText,
                    label: L10n.t("重启"),
                    disabled: !canRestart,
                    action: onRestart
                )
                .layoutPriority(1)
            }

            Text(subtitleText)
                .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                .foregroundStyle(n4.stageMuted)
                .lineLimit(1)
        }
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.vertical, 7)
        .background(n4.stageSurface)
        .overlay(alignment: .bottom) {
            Rectangle().fill(n4.stageBorder).frame(height: 1)
        }
    }

    private func iconButton(
        icon: String,
        tint: Color,
        label: String,
        disabled: Bool,
        action: @escaping () -> Void
    ) -> some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        return Button(action: action) {
            Image(systemName: icon)
                .font(.system(size: 13, weight: .semibold))
                .foregroundStyle(disabled ? n4.stageMuted.opacity(0.45) : tint)
                .frame(width: 32, height: 32)
                .background(n4.stageRaised, in: shape)
                .overlay(shape.strokeBorder(n4.stageBorder, lineWidth: 1))
        }
        .buttonStyle(.plain)
        .disabled(disabled)
        .accessibilityLabel(label)
    }
}

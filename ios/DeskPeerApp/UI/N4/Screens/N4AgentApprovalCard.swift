import DeskPeerCore
import SwiftUI

struct N4AgentApprovalCard: View {
    @Environment(\.n4Palette) private var n4
    let approval: AgentApprovalRequest
    let onDecision: (String, String?) -> Void

    private var riskColor: Color {
        switch approval.risk.lowercased() {
        case AgentCockpitPolicy.riskHigh:
            return n4.stageDanger
        case AgentCockpitPolicy.riskLow:
            return n4.stageSuccess
        default:
            return n4.stageWarning
        }
    }

    private var riskLabel: String {
        switch approval.risk.lowercased() {
        case AgentCockpitPolicy.riskHigh:
            return L10n.t("高风险")
        case AgentCockpitPolicy.riskLow:
            return L10n.t("低风险")
        default:
            return L10n.t("中风险")
        }
    }

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        if !approval.decision.isEmpty {
            let isDeny = approval.decision == AgentCockpitPolicy.approvalDeny
            let badgeColor = isDeny ? n4.stageDanger : n4.stageSuccess
            HStack(spacing: 6) {
                Image(systemName: isDeny ? "xmark.circle.fill" : "checkmark.circle.fill")
                    .font(.system(size: 12, weight: .semibold))
                    .foregroundStyle(badgeColor)
                Text(approval.title.isEmpty ? approval.action : approval.title)
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                    .foregroundStyle(n4.stageText)
                    .lineLimit(1)
                if !approval.detail.isEmpty {
                    Text(approval.detail.replacingOccurrences(of: "\n", with: " "))
                        .font(.system(size: 11, design: .monospaced))
                        .foregroundStyle(n4.stageMuted)
                        .lineLimit(1)
                        .truncationMode(.middle)
                } else if let chosen = selectedOptionLabel, !chosen.isEmpty {
                    Text(chosen)
                        .font(.system(size: 11))
                        .foregroundStyle(n4.stageMuted)
                        .lineLimit(1)
                        .truncationMode(.tail)
                }
                Spacer(minLength: 4)
                Text(resolvedDecisionText(approval.decision))
                    .font(.system(size: 10, weight: .semibold))
                    .foregroundStyle(badgeColor)
                    .padding(.horizontal, 6)
                    .padding(.vertical, 2)
                    .background(badgeColor.opacity(0.14), in: Capsule())
            }
            .padding(.horizontal, N4TokensGen.spaceS2)
            .padding(.vertical, 6)
            .background(n4.stageRaised, in: shape)
            .overlay(shape.strokeBorder(n4.stageBorder, lineWidth: 1))
        } else {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 6) {
                Image(systemName: "shield.lefthalf.filled")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(riskColor)
                Text(approval.title.isEmpty ? approval.action : approval.title)
                    .font(.system(size: N4TokensGen.textXs, weight: .bold))
                    .foregroundStyle(n4.stageText)
                Spacer()
                if !approval.toolName.isEmpty {
                    Text(approval.toolName)
                        .font(.system(size: 10, weight: .semibold, design: .monospaced))
                        .foregroundStyle(n4.stageMuted)
                        .padding(.horizontal, 6)
                        .padding(.vertical, 2)
                        .background(n4.stageBg, in: Capsule())
                }
                Text(riskLabel)
                    .font(.system(size: 10, weight: .bold))
                    .foregroundStyle(riskColor)
                    .padding(.horizontal, 7)
                    .padding(.vertical, 2)
                    .background(riskColor.opacity(0.16), in: Capsule())
            }

            if !approval.detail.isEmpty {
                Text(approval.detail)
                    .font(.system(size: 11, design: .monospaced))
                    .foregroundStyle(n4.stageMuted)
                    .lineLimit(5)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(7)
                    .background(n4.stageBg, in: RoundedRectangle(cornerRadius: N4TokensGen.radiusXs, style: .continuous))
            }
            if !approval.reason.isEmpty {
                Text(approval.reason)
                    .font(.system(size: N4TokensGen.textXs))
                    .foregroundStyle(n4.stageMuted)
            }

            if !approval.options.isEmpty {
                VStack(alignment: .leading, spacing: 6) {
                    ForEach(Array(approval.options.enumerated()), id: \.offset) { idx, opt in
                        optionRow(index: idx + 1, option: opt, isPrimary: idx == 0 && opt.decision.lowercased() != AgentCockpitPolicy.approvalDeny)
                    }
                }
            } else {
                HStack(spacing: 6) {
                    decisionButton(title: L10n.t("仅本次允许"), fg: n4.stageAccentText, bg: n4.stageAccent) {
                        onDecision(AgentCockpitPolicy.approvalAllowOnce, nil)
                    }
                    decisionButton(title: L10n.t("本会话放行"), fg: n4.stageText, bg: n4.stageBg) {
                        onDecision(AgentCockpitPolicy.approvalAllowSession, nil)
                    }
                    decisionButton(title: L10n.t("拒绝"), fg: n4.stageDanger, bg: n4.stageDanger.opacity(0.16)) {
                        onDecision(AgentCockpitPolicy.approvalDeny, nil)
                    }
                }
            }
        }
        .padding(N4TokensGen.spaceS2)
        .background(n4.stageRaised, in: shape)
        .overlay(shape.strokeBorder(riskColor.opacity(0.45), lineWidth: 1))
        }
    }

    private var selectedOptionLabel: String? {
        guard !approval.optionId.isEmpty else { return nil }
        return approval.options.first(where: { $0.id == approval.optionId })?.label
    }

    private func optionRow(index: Int, option: AgentApprovalOption, isPrimary: Bool) -> some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        let isDeny = option.decision.lowercased() == AgentCockpitPolicy.approvalDeny
        let accent: Color = isDeny ? n4.stageDanger : (isPrimary ? n4.stageAccent : n4.stageMuted)
        let bg: Color = isDeny ? n4.stageDanger.opacity(0.08) : n4.stageBg
        let border: Color = isDeny ? n4.stageDanger.opacity(0.35) : n4.stageBorder
        let iconName = isDeny ? "xmark" : (isPrimary ? "checkmark" : "shield")

        return Button {
            let dec = option.decision.isEmpty ? AgentCockpitPolicy.approvalAllowOnce : option.decision
            onDecision(dec, option.id.isEmpty ? nil : option.id)
        } label: {
            HStack(alignment: .top, spacing: 8) {
                Text("\(index)")
                    .font(.system(size: 11, weight: .semibold, design: .monospaced))
                    .foregroundStyle(accent)
                    .frame(width: 20, height: 20)
                    .background(n4.stageRaised, in: Circle())
                    .overlay(Circle().strokeBorder(n4.stageBorder, lineWidth: 1))

                VStack(alignment: .leading, spacing: 2) {
                    Text(option.label.isEmpty ? fallbackOptionLabel(option.decision, fallback: option.id) : option.label)
                        .font(.system(size: N4TokensGen.textXs, weight: isPrimary ? .semibold : .medium))
                        .foregroundStyle(isDeny ? n4.stageDanger : n4.stageText)
                        .multilineTextAlignment(.leading)
                    if !option.description.isEmpty {
                        Text(option.description)
                            .font(.system(size: 11))
                            .foregroundStyle(n4.stageMuted)
                            .multilineTextAlignment(.leading)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)

                Image(systemName: iconName)
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundStyle(accent)
                    .padding(.top, 2)
            }
            .padding(.horizontal, 9)
            .padding(.vertical, 7)
            .background(bg, in: shape)
            .overlay(shape.strokeBorder(border, lineWidth: 1))
        }
        .buttonStyle(.plain)
    }

    private func decisionButton(title: String, fg: Color, bg: Color, action: @escaping () -> Void) -> some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        return Button(action: action) {
            Text(title)
                .font(.system(size: 11, weight: .bold))
                .foregroundStyle(fg)
                .padding(.horizontal, 10)
                .padding(.vertical, 6)
                .background(bg, in: shape)
        }
        .buttonStyle(.plain)
    }

    private func fallbackOptionLabel(_ decision: String, fallback: String) -> String {
        switch decision.lowercased() {
        case AgentCockpitPolicy.approvalAllowOnce:
            return L10n.t("仅本次允许")
        case AgentCockpitPolicy.approvalAllowSession:
            return L10n.t("本会话放行")
        case AgentCockpitPolicy.approvalAllowAlways:
            return L10n.t("始终允许")
        case AgentCockpitPolicy.approvalDeny:
            return L10n.t("拒绝")
        default:
            return fallback
        }
    }

    private func resolvedDecisionText(_ decision: String) -> String {
        switch decision {
        case AgentCockpitPolicy.approvalAllowOnce:
            return L10n.t("已允许（仅本次）")
        case AgentCockpitPolicy.approvalAllowSession:
            return L10n.t("已允许（本会话）")
        case AgentCockpitPolicy.approvalAllowAlways:
            return L10n.t("已始终允许")
        case AgentCockpitPolicy.approvalDeny:
            return L10n.t("已拒绝")
        default:
            return decision
        }
    }
}

struct N4AgentApprovalPolicyMenu: View {
    @Environment(\.n4Palette) private var n4
    let selectedPolicy: String
    let onSelect: (String) -> Void

    private let policies = [
        AgentCockpitPolicy.approvalPolicyBalanced,
        AgentCockpitPolicy.approvalPolicySafeAuto,
        AgentCockpitPolicy.approvalPolicyStrict,
    ]

    var body: some View {
        Menu {
            ForEach(policies, id: \.self) { pol in
                Button {
                    onSelect(pol)
                } label: {
                    if pol == selectedPolicy {
                        Label(AgentCockpitPolicy.localizedApprovalPolicyLabel(pol), systemImage: "checkmark")
                    } else {
                        Text(AgentCockpitPolicy.localizedApprovalPolicyLabel(pol))
                    }
                }
            }
        } label: {
            HStack(spacing: 4) {
                Image(systemName: "shield.checkered")
                    .font(.system(size: 11, weight: .semibold))
                Text(AgentCockpitPolicy.localizedApprovalPolicyLabel(selectedPolicy))
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold))
            }
            .foregroundStyle(n4.stageText)
            .padding(.horizontal, 9)
            .padding(.vertical, 5)
            .background(n4.stageRaised, in: Capsule())
            .overlay(Capsule().strokeBorder(n4.stageBorder, lineWidth: 1))
        }
    }
}

import DeskPeerCore
import SwiftUI

struct N4AgentCrewNeedsYouSection: View {
    let crew: AgentCrewRunSummary
    let onResolveGate: (String, String) -> Void
    let onWorkerApprovalDecision: (AgentCrewWorker, String, String, String?) -> Void
    let onWorkerQuestionAnswer: (AgentCrewWorker, String, [AgentQuestionAnswerItem], Bool) -> Void

    var body: some View {
        let gates = AgentCrewReducer.openGates(crew)
        let approvalWorkers = AgentCrewReducer.workersWithPendingApproval(crew)
        let questionWorkers = AgentCrewReducer.workersWithPendingQuestion(crew)
        if !gates.isEmpty || !approvalWorkers.isEmpty || !questionWorkers.isEmpty {
            VStack(alignment: .leading, spacing: 6) {
                ForEach(gates) { gate in
                    N4CrewGateInlineCard(gate: gate) { res in
                        onResolveGate(gate.gateId, res)
                    }
                }
                ForEach(approvalWorkers) { worker in
                    if let ap = worker.pendingApproval {
                        N4CrewWorkerApprovalInlineCard(worker: worker, approval: ap) { dec, optId in
                            onWorkerApprovalDecision(worker, ap.id, dec, optId)
                        }
                    }
                }
                ForEach(questionWorkers) { worker in
                    if let q = worker.pendingQuestion {
                        N4CrewWorkerQuestionInlineCard(worker: worker, question: q) { ans, cancel in
                            onWorkerQuestionAnswer(worker, q.id, ans, cancel)
                        }
                    }
                }
            }
        }
    }
}

private struct N4CrewGateInlineCard: View {
    @Environment(\.n4Palette) private var n4
    let gate: AgentCrewGate
    let onResolve: (String) -> Void
    @State private var customReply: String = ""

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        let inputShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusXs, style: .continuous)
        let tagLabel = gate.workerLabel.isEmpty ? gate.dispatchId : gate.workerLabel
        let trimmedReply = customReply.trimmingCharacters(in: .whitespacesAndNewlines)

        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                if !tagLabel.isEmpty {
                    Text("[Worker: \(tagLabel)]")
                        .font(.system(size: N4TokensGen.textXs, weight: .bold, design: .monospaced))
                        .foregroundStyle(n4.stageWarning)
                }
                Text(L10n.t("待你决策"))
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                    .foregroundStyle(n4.stageWarning)
            }

            Text(gate.question)
                .font(.system(size: N4TokensGen.textXs))
                .foregroundStyle(n4.stageText)
                .lineLimit(4)

            if !gate.options.isEmpty {
                N4AgentWrapLayout(spacing: 6, lineSpacing: 6) {
                    ForEach(gate.options, id: \.self) { opt in
                        N4CrewSmallActionPill(
                            label: opt,
                            fg: n4.stageAccent,
                            bg: n4.stageAccent.opacity(0.16),
                            borderColor: n4.stageAccent
                        ) {
                            onResolve(opt)
                        }
                    }
                }
            }

            HStack(spacing: 6) {
                TextField(L10n.t("输入给主脑/Worker 的决策回复…"), text: $customReply)
                    .font(.system(size: N4TokensGen.textXs))
                    .foregroundStyle(n4.stageText)
                    .padding(.horizontal, 8)
                    .padding(.vertical, 5)
                    .background(n4.stageSurface, in: inputShape)
                    .overlay(inputShape.strokeBorder(n4.stageBorder, lineWidth: 1))

                N4CrewSmallActionPill(
                    label: L10n.t("发送"),
                    fg: !trimmedReply.isEmpty ? n4.stageAccentText : n4.stageMuted,
                    bg: !trimmedReply.isEmpty ? n4.stageAccent : n4.stageRaised,
                    borderColor: !trimmedReply.isEmpty ? n4.stageAccent : n4.stageBorder,
                    disabled: trimmedReply.isEmpty
                ) {
                    let out = trimmedReply
                    guard !out.isEmpty else { return }
                    customReply = ""
                    onResolve(out)
                }
            }
        }
        .padding(8)
        .background(n4.stageWarning.opacity(0.12), in: shape)
        .overlay(shape.strokeBorder(n4.stageWarning.opacity(0.55), lineWidth: 1))
    }
}

private struct N4CrewWorkerApprovalInlineCard: View {
    @Environment(\.n4Palette) private var n4
    let worker: AgentCrewWorker
    let approval: AgentApprovalRequest
    let onDecision: (String, String?) -> Void

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        let tag = worker.label.isEmpty ? (worker.agentName.isEmpty ? worker.dispatchId : worker.agentName) : worker.label
        let actionTitle = approval.title.isEmpty ? approval.action : approval.title

        VStack(alignment: .leading, spacing: 5) {
            Text("[Worker: \(tag)] · \(actionTitle)")
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .foregroundStyle(n4.stageText)
                .lineLimit(2)

            if !approval.detail.isEmpty {
                Text(approval.detail)
                    .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                    .foregroundStyle(n4.stageMuted)
                    .lineLimit(2)
            }

            N4AgentWrapLayout(spacing: 6, lineSpacing: 6) {
                if !approval.options.isEmpty {
                    ForEach(approval.options, id: \.id) { opt in
                        let isDeny = opt.decision.caseInsensitiveCompare(AgentCockpitPolicy.approvalDeny) == .orderedSame
                        let fg = isDeny ? n4.stageDanger : n4.stageSuccess
                        N4CrewSmallActionPill(
                            label: opt.label.isEmpty ? opt.id : opt.label,
                            fg: fg,
                            bg: fg.opacity(0.16),
                            borderColor: fg
                        ) {
                            let dec = opt.decision.isEmpty ? AgentCockpitPolicy.approvalAllowOnce : opt.decision
                            onDecision(dec, opt.id)
                        }
                    }
                } else {
                    N4CrewSmallActionPill(
                        label: L10n.t("允许本次"),
                        fg: n4.stageSuccess,
                        bg: n4.stageSuccess.opacity(0.16),
                        borderColor: n4.stageSuccess
                    ) {
                        onDecision(AgentCockpitPolicy.approvalAllowOnce, nil)
                    }
                    N4CrewSmallActionPill(
                        label: L10n.t("拒绝"),
                        fg: n4.stageDanger,
                        bg: n4.stageDanger.opacity(0.16),
                        borderColor: n4.stageDanger
                    ) {
                        onDecision(AgentCockpitPolicy.approvalDeny, nil)
                    }
                }
            }
        }
        .padding(8)
        .background(n4.stageWarning.opacity(0.12), in: shape)
        .overlay(shape.strokeBorder(n4.stageWarning.opacity(0.55), lineWidth: 1))
    }
}

private struct N4CrewWorkerQuestionInlineCard: View {
    @Environment(\.n4Palette) private var n4
    let worker: AgentCrewWorker
    let question: AgentQuestionRequest
    let onAnswer: ([AgentQuestionAnswerItem], Bool) -> Void

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        let firstItem = question.questions.first
        let tag = worker.label.isEmpty ? (worker.agentName.isEmpty ? worker.dispatchId : worker.agentName) : worker.label
        let fallbackPrompt = question.title.isEmpty ? question.message : question.title
        let promptText = (firstItem?.question.isEmpty == false) ? firstItem!.question : fallbackPrompt

        VStack(alignment: .leading, spacing: 5) {
            Text("[Worker: \(tag)] · \(promptText)")
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .foregroundStyle(n4.stageText)
                .lineLimit(3)

            N4AgentWrapLayout(spacing: 6, lineSpacing: 6) {
                ForEach(firstItem?.options ?? [], id: \.id) { opt in
                    let valToSend = opt.id.isEmpty ? opt.label : opt.id
                    N4CrewSmallActionPill(
                        label: opt.label.isEmpty ? opt.id : opt.label,
                        fg: n4.stageAccent,
                        bg: n4.stageAccent.opacity(0.16),
                        borderColor: n4.stageAccent
                    ) {
                        let item = AgentQuestionAnswerItem(questionId: firstItem?.id ?? "", selected: [valToSend])
                        onAnswer([item], false)
                    }
                }
                N4CrewSmallActionPill(
                    label: L10n.t("跳过提问"),
                    fg: n4.stageMuted,
                    bg: n4.stageRaised,
                    borderColor: n4.stageBorder
                ) {
                    onAnswer([], true)
                }
            }
        }
        .padding(8)
        .background(n4.stageAccent.opacity(0.10), in: shape)
        .overlay(shape.strokeBorder(n4.stageAccent.opacity(0.50), lineWidth: 1))
    }
}

struct N4CrewSmallActionPill: View {
    let label: String
    let fg: Color
    let bg: Color
    let borderColor: Color
    var disabled: Bool = false
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Text(label)
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .foregroundStyle(fg)
                .lineLimit(1)
                .padding(.horizontal, 9)
                .padding(.vertical, 4)
                .background(bg, in: Capsule())
                .overlay(Capsule().strokeBorder(borderColor, lineWidth: 1))
        }
        .buttonStyle(.plain)
        .disabled(disabled)
        .opacity(disabled ? 0.5 : 1)
    }
}

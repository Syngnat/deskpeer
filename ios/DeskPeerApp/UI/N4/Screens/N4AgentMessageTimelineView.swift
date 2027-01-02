import DeskPeerCore
import SwiftUI

struct N4AgentMessageTimelineView: View {
    let message: AgentChatMessage
    let onApprovalDecision: (String, String, String?) -> Void
    let onQuestionAnswer: (String, [AgentQuestionAnswerItem], Bool) -> Void

    var body: some View {
        let items = AgentMessageTimelineBuilder.build(from: message)
        if !items.isEmpty {
            VStack(alignment: .leading, spacing: N4TokensGen.spaceS2) {
                ForEach(items) { item in
                    timelineRow(item)
                }
            }
        }
    }

    @ViewBuilder
    private func timelineRow(_ item: AgentMessageTimelineItem) -> some View {
        switch item {
        case .thinking(let itemId, let text):
            N4AgentLiveThinkingCard(
                messageId: itemId,
                thinking: text,
                isStreaming: message.isStreaming,
                activePhase: message.activePhase
            )

        case .text(_, let text):
            N4AgentMarkdownView(markdown: text)

        case .toolGroup(_, let tools):
            if tools.count == 1, let single = tools.first {
                N4AgentToolCard(tool: single)
            } else if !tools.isEmpty {
                N4AgentToolStepGroupView(
                    tools: tools,
                    isStreaming: message.isStreaming
                )
            }

        case .approval(_, let approval):
            N4AgentApprovalCard(approval: approval) { decision, optionId in
                onApprovalDecision(approval.id, decision, optionId)
            }

        case .question(_, let question):
            N4AgentQuestionCard(
                question: question,
                onSubmit: { answers in onQuestionAnswer(question.id, answers, false) },
                onCancel: { onQuestionAnswer(question.id, [], true) }
            )
        }
    }
}

struct N4AgentToolStepGroupView: View {
    @Environment(\.n4Palette) private var n4
    let tools: [AgentToolItem]
    let isStreaming: Bool

    @State private var expanded: Bool = false

    private var hasRunning: Bool {
        tools.contains { $0.status == .running }
    }

    private var hasFailed: Bool {
        tools.contains { $0.status == .failed }
    }

    private var attentionTools: [AgentToolItem] {
        tools.filter { $0.status == .running || $0.status == .failed }
    }

    private var accentColor: Color {
        if hasRunning { return n4.stageWarning }
        if hasFailed { return n4.stageDanger }
        return n4.stageAccent
    }

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        let summary = AgentToolActivityHelper.summarize(tools: tools, isStreaming: isStreaming)
        let displayedTools = expanded ? tools : attentionTools

        VStack(alignment: .leading, spacing: 6) {
            Button {
                expanded.toggle()
            } label: {
                HStack(spacing: 6) {
                    if hasRunning {
                        ProgressView()
                            .tint(accentColor)
                            .controlSize(.mini)
                    } else {
                        Image(systemName: hasFailed ? "xmark.circle.fill" : "checkmark.circle.fill")
                            .font(.system(size: 12, weight: .semibold))
                            .foregroundStyle(accentColor)
                    }
                    Text(summary)
                        .font(.system(size: N4TokensGen.textXs, weight: .medium))
                        .foregroundStyle(hasRunning ? n4.stageText : n4.stageMuted)
                        .lineLimit(1)
                    Spacer(minLength: 4)
                    Image(systemName: expanded ? "chevron.up" : "chevron.down")
                        .font(.system(size: 10, weight: .semibold))
                        .foregroundStyle(n4.stageMuted)
                }
                .padding(.horizontal, N4TokensGen.spaceS2)
                .padding(.vertical, 7)
                .background(n4.stageRaised, in: shape)
                .overlay(shape.strokeBorder(n4.stageBorder, lineWidth: 1))
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            if !displayedTools.isEmpty {
                ForEach(displayedTools) { tool in
                    N4AgentToolCard(tool: tool)
                }
            }
        }
    }
}

struct N4AgentConversationLiveBadgePill: View {
    @Environment(\.n4Palette) private var n4
    let badge: AgentConversationLiveBadge
    var useStagePalette: Bool = true

    private var info: (label: String, fg: Color, bg: Color) {
        switch badge {
        case .awaitingApproval:
            let c = useStagePalette ? n4.stageWarning : n4.warning
            return (L10n.t("待审批"), c, c.opacity(0.16))
        case .awaitingInput:
            let c = useStagePalette ? n4.stageWarning : n4.warning
            return (L10n.t("待回复"), c, c.opacity(0.16))
        case .running:
            let c = useStagePalette ? n4.stageAccent : n4.focusRing
            return (L10n.t("运行中"), c, c.opacity(0.16))
        case .unreadDone:
            let c = useStagePalette ? n4.stageSuccess : n4.success
            return (L10n.t("新完成"), c, c.opacity(0.16))
        }
    }

    var body: some View {
        let resolved = info
        HStack(spacing: 4) {
            Circle()
                .fill(resolved.fg)
                .frame(width: 6, height: 6)
            Text(resolved.label)
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .foregroundStyle(resolved.fg)
                .lineLimit(1)
        }
        .padding(.horizontal, 7)
        .padding(.vertical, 2)
        .background(resolved.bg, in: Capsule())
        .overlay(Capsule().strokeBorder(resolved.fg.opacity(0.45), lineWidth: 1))
        .fixedSize()
    }
}

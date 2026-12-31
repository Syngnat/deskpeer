import DeskPeerCore
import SwiftUI
import UIKit

struct N4AgentMessageRow: View {
    @Environment(\.n4Palette) private var n4
    let message: AgentChatMessage
    let downloadedArtifacts: [String: AgentDownloadedArtifact]
    let canRetry: Bool
    let onRetry: () -> Void
    let onOpenFile: (String, Int) -> Void
    let onApprovalDecision: (String, String, String?) -> Void
    let onQuestionAnswer: (String, [AgentQuestionAnswerItem], Bool) -> Void
    let onRollbackCheckpoint: (String) -> Void
    let onOpenDiff: () -> Void
    let onDownloadArtifact: (AgentArtifact) -> Void
    let onEscalateHint: (AgentEscalateHint) -> Void

    @State private var thinkingExpanded: Bool = false
    @State private var toolsExpanded: Bool = false

    var body: some View {
        if message.role == .user {
            userBubble
        } else {
            assistantBlock
        }
    }

    private var userBubble: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusLg, style: .continuous)
        return HStack {
            Spacer(minLength: 44)
            VStack(alignment: .leading, spacing: 6) {
                if !message.attachments.isEmpty {
                    N4AgentMessageAttachments(attachments: message.attachments)
                }
                if !message.text.isEmpty {
                    Text(message.text)
                        .font(.system(size: N4TokensGen.textBase))
                        .foregroundStyle(n4.stageAccentText)
                        .textSelection(.enabled)
                }
            }
            .padding(.horizontal, N4TokensGen.spaceS3)
            .padding(.vertical, N4TokensGen.spaceS2)
            .background(n4.stageAccent, in: shape)
        }
    }

    private var assistantBlock: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusLg, style: .continuous)

        // Grouped into <= 8-child blocks for iOS 16 TupleView stack safety (L-166, L-169).
        return VStack(alignment: .leading, spacing: N4TokensGen.spaceS2) {
            Group {
                if !message.agentName.isEmpty || message.isStreaming || !message.model.isEmpty || !message.statusText.isEmpty {
                HStack(spacing: 6) {
                    if !message.agentName.isEmpty {
                        Text(message.agentName)
                            .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                            .foregroundStyle(n4.stageText)
                            .lineLimit(1)
                    }
                    if message.isStreaming {
                        ProgressView().tint(n4.stageAccent).controlSize(.mini)
                    }
                    if !message.statusText.isEmpty {
                        Text(message.statusText)
                            .font(.system(size: N4TokensGen.textXs, weight: .medium))
                            .foregroundStyle(n4.stageAccent)
                            .lineLimit(1)
                    } else if message.isStreaming {
                        Text(message.text.isEmpty && !message.thinking.isEmpty ? L10n.t("思考中…") : L10n.t("生成中…"))
                            .font(.system(size: N4TokensGen.textXs, weight: .medium))
                            .foregroundStyle(n4.stageAccent)
                    }
                    Spacer(minLength: 4)
                    if !message.model.isEmpty {
                        Text(message.model)
                            .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                            .foregroundStyle(n4.stageMuted)
                            .lineLimit(1)
                    }
                }
            }

            if !message.thinking.isEmpty {
                thinkingCard
            }

            let visibleTools = AgentToolActivityHelper.visibleTools(message.tools)
            if !visibleTools.isEmpty {
                VStack(alignment: .leading, spacing: 6) {
                    if visibleTools.count > 1 {
                        let summary = AgentToolActivityHelper.summarize(tools: visibleTools, isStreaming: message.isStreaming)
                        Button { toolsExpanded.toggle() } label: {
                            HStack(spacing: 6) {
                                Text(summary).font(.system(size: N4TokensGen.textXs, weight: .medium)).foregroundStyle(n4.stageMuted).lineLimit(1)
                                Spacer(minLength: 4)
                                Image(systemName: toolsExpanded ? "chevron.up" : "chevron.down").font(.system(size: 10, weight: .semibold)).foregroundStyle(n4.stageMuted)
                            }
                        }
                        .buttonStyle(.plain)
                    }
                    if visibleTools.count == 1 || toolsExpanded {
                        ForEach(visibleTools) { tool in
                            N4AgentToolCard(tool: tool)
                        }
                    }
                }
            }

            if !message.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                N4AgentMarkdownView(markdown: message.text)
            }
            }

            Group {
                let fileRefs = message.isStreaming ? [] : AgentFileLinkParser.extractReferences(from: message.text)
            if !fileRefs.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 6) {
                        ForEach(fileRefs) { ref in
                            Button {
                                onOpenFile(ref.path, ref.line ?? 1)
                            } label: {
                                HStack(spacing: 4) {
                                    Image(systemName: "doc.text.magnifyingglass")
                                        .font(.system(size: 10, weight: .semibold))
                                    Text(ref.displayLabel)
                                        .font(.system(size: 11, design: .monospaced))
                                        .lineLimit(1)
                                }
                                .foregroundStyle(n4.stageAccent)
                                .padding(.horizontal, 8)
                                .padding(.vertical, 4)
                                .background(n4.stageAccent.opacity(0.14), in: Capsule())
                            }
                            .buttonStyle(.plain)
                        }
                    }
                }
            }

            if let approval = message.approval {
                N4AgentApprovalCard(approval: approval) { decision, optionId in
                    onApprovalDecision(approval.id, decision, optionId)
                }
            }

            if let question = message.question {
                N4AgentQuestionCard(
                    question: question,
                    onSubmit: { answers in onQuestionAnswer(question.id, answers, false) },
                    onCancel: { onQuestionAnswer(question.id, [], true) }
                )
            }

            if !message.artifacts.isEmpty {
                N4AgentArtifactsStrip(
                    artifacts: message.artifacts,
                    downloaded: downloadedArtifacts,
                    onDownload: onDownloadArtifact
                )
            }

            if !message.checkpointId.isEmpty {
                checkpointChip
            }

            if let hint = message.escalateHint {
                escalateChip(hint)
            }

            if let err = message.error, !err.isEmpty {
                N4AgentErrorCard(
                    errorText: err,
                    canRetry: canRetry && !message.isStreaming,
                    onRetry: onRetry
                )
            }

            if !message.isStreaming && hasMeta {
                metaFooter
            }
            }
        }
        .padding(N4TokensGen.spaceS3)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(n4.stageSurface, in: shape)
        .overlay(shape.stroke(n4.stageBorder, lineWidth: 1))
    }

    private var checkpointChip: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        return HStack(spacing: 6) {
            Image(systemName: "clock.arrow.2.circlepath")
                .font(.system(size: 11, weight: .semibold))
                .foregroundStyle(n4.stageAccent)
            if message.changedFiles > 0 {
                Text(L10n.f("%ld 文件", message.changedFiles))
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundStyle(n4.stageText)
            }
            if message.additions > 0 || message.deletions > 0 {
                Text("+\(message.additions) -\(message.deletions)")
                    .font(.system(size: 11, design: .monospaced))
                    .foregroundStyle(n4.stageMuted)
            }
            Spacer()
            Button(action: onOpenDiff) {
                Text(L10n.t("查看差异"))
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundStyle(n4.stageAccent)
            }
            .buttonStyle(.plain)
            Button {
                onRollbackCheckpoint(message.checkpointId)
            } label: {
                Text(L10n.t("撤销本轮"))
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundStyle(n4.stageWarning)
                    .padding(.horizontal, 8)
                    .padding(.vertical, 3)
                    .background(n4.stageWarning.opacity(0.16), in: Capsule())
            }
            .buttonStyle(.plain)
        }
        .padding(.horizontal, N4TokensGen.spaceS2)
        .padding(.vertical, 6)
        .background(n4.stageRaised, in: shape)
        .overlay(shape.stroke(n4.stageBorder, lineWidth: 1))
    }

    private func escalateChip(_ hint: AgentEscalateHint) -> some View {
        Button {
            onEscalateHint(hint)
        } label: {
            HStack(spacing: 6) {
                Image(systemName: "arrow.up.forward.app")
                    .font(.system(size: 12, weight: .semibold))
                Text(hint.reason.isEmpty ? L10n.f("切换到 %@", hint.target) : hint.reason)
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                    .lineLimit(1)
            }
            .foregroundStyle(n4.stageAccent)
            .padding(.horizontal, 10)
            .padding(.vertical, 6)
            .background(n4.stageAccent.opacity(0.14), in: Capsule())
        }
        .buttonStyle(.plain)
    }

    private var thinkingCard: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        return VStack(alignment: .leading, spacing: 6) {
            Button {
                thinkingExpanded.toggle()
            } label: {
                HStack(spacing: 6) {
                    Image(systemName: "brain")
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(n4.stageMuted)
                    Text(L10n.t("思考过程"))
                        .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                        .foregroundStyle(n4.stageMuted)
                    Spacer()
                    Image(systemName: thinkingExpanded ? "chevron.up" : "chevron.down")
                        .font(.system(size: 10, weight: .semibold))
                        .foregroundStyle(n4.stageMuted)
                }
            }
            .buttonStyle(.plain)

            if thinkingExpanded {
                Text(message.thinking)
                    .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                    .foregroundStyle(n4.stageMuted)
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
        .padding(N4TokensGen.spaceS2)
        .background(n4.stageRaised, in: shape)
        .overlay(shape.stroke(n4.stageBorder, lineWidth: 1))
    }

    private var hasMeta: Bool {
        message.durationMs > 0 || message.inputTokens > 0 || message.outputTokens > 0 || (message.exitCode != nil && message.exitCode != 0)
    }

    private var metaFooter: some View {
        HStack(spacing: N4TokensGen.spaceS2) {
            if message.durationMs > 0 {
                let dur = message.durationMs >= 1000
                    ? String(format: "%.1fs", Double(message.durationMs) / 1000.0)
                    : "\(message.durationMs)ms"
                Text(dur)
            }
            if message.inputTokens > 0 || message.outputTokens > 0 {
                Text(L10n.f("输入 %ld · 输出 %ld", message.inputTokens, message.outputTokens))
            }
            if let code = message.exitCode, code != 0 {
                Text(L10n.f("退出码 %ld", code))
                    .foregroundStyle(n4.stageDanger)
            }
            Spacer()
        }
        .font(.system(size: N4TokensGen.textXs, design: .monospaced))
        .foregroundStyle(n4.stageMuted)
    }
}

private struct N4AgentToolCard: View {
    @Environment(\.n4Palette) private var n4
    let tool: AgentToolItem
    @State private var expanded: Bool = false

    private var statusColor: Color {
        switch tool.status {
        case .running: return n4.stageWarning
        case .succeeded: return n4.stageAccent
        case .failed: return n4.stageDanger
        }
    }

    private var statusLabel: String {
        switch tool.status {
        case .running: return L10n.t("执行中")
        case .succeeded: return L10n.t("已完成")
        case .failed: return L10n.t("失败")
        }
    }

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        VStack(alignment: .leading, spacing: 6) {
            Button {
                expanded.toggle()
            } label: {
                HStack(spacing: 6) {
                    if tool.status == .running {
                        ProgressView().tint(statusColor).controlSize(.mini)
                    } else {
                        Image(systemName: tool.status == .failed ? "xmark.circle.fill" : "checkmark.circle.fill")
                            .font(.system(size: 12))
                            .foregroundStyle(statusColor)
                    }
                    Text(tool.name)
                        .font(.system(size: N4TokensGen.textXs, weight: .semibold, design: .monospaced))
                        .foregroundStyle(n4.stageText)
                        .lineLimit(1)
                    if !tool.summary.isEmpty {
                        Text(tool.summary)
                            .font(.system(size: N4TokensGen.textXs))
                            .foregroundStyle(n4.stageMuted)
                            .lineLimit(1)
                    }
                    Spacer(minLength: 4)
                    Text(statusLabel)
                        .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                        .foregroundStyle(statusColor)
                    Image(systemName: expanded ? "chevron.up" : "chevron.down")
                        .font(.system(size: 10, weight: .semibold))
                        .foregroundStyle(n4.stageMuted)
                }
            }
            .buttonStyle(.plain)

            if expanded {
                Text(tool.output.isEmpty ? L10n.t("暂无输出") : tool.output)
                    .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                    .foregroundStyle(tool.output.isEmpty ? n4.stageMuted : n4.stageText)
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(N4TokensGen.spaceS2)
                    .background(n4.stageBg, in: RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous))
            }
        }
        .padding(N4TokensGen.spaceS2)
        .background(n4.stageRaised, in: shape)
        .overlay(shape.stroke(n4.stageBorder, lineWidth: 1))
    }
}

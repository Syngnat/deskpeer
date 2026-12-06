import DeskPeerCore
import SwiftUI
import UIKit

struct N4AgentMessageRow: View {
    @Environment(\.n4Palette) private var n4
    let message: AgentChatMessage

    @State private var thinkingExpanded: Bool = false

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
            Text(message.text)
                .font(.system(size: N4TokensGen.textBase))
                .foregroundStyle(n4.stageAccentText)
                .textSelection(.enabled)
                .padding(.horizontal, N4TokensGen.spaceS3)
                .padding(.vertical, N4TokensGen.spaceS2)
                .background(n4.stageAccent, in: shape)
        }
    }

    private var assistantBlock: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusLg, style: .continuous)
        let segments = AgentMarkdownSplitter.split(message.text)

        return VStack(alignment: .leading, spacing: N4TokensGen.spaceS2) {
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

            if !message.tools.isEmpty {
                VStack(spacing: 6) {
                    ForEach(message.tools) { tool in
                        N4AgentToolCard(tool: tool)
                    }
                }
            }

            if !segments.isEmpty {
                VStack(alignment: .leading, spacing: N4TokensGen.spaceS2) {
                    ForEach(Array(segments.enumerated()), id: \.offset) { _, segment in
                        switch segment {
                        case .text(let prose):
                            Text(prose)
                                .font(.system(size: N4TokensGen.textBase))
                                .foregroundStyle(n4.stageText)
                                .lineSpacing(3)
                                .textSelection(.enabled)
                                .frame(maxWidth: .infinity, alignment: .leading)
                        case .code(let lang, let code):
                            N4AgentCodeBlockCard(language: lang, code: code)
                        }
                    }
                }
            }

            if let err = message.error, !err.isEmpty {
                let errShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
                HStack(alignment: .top, spacing: 6) {
                    Image(systemName: "exclamationmark.triangle.fill")
                        .font(.system(size: 12))
                        .foregroundStyle(n4.stageDanger)
                    Text(err)
                        .font(.system(size: N4TokensGen.textXs))
                        .foregroundStyle(n4.stageDanger)
                        .textSelection(.enabled)
                }
                .padding(N4TokensGen.spaceS2)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(n4.stageDanger.opacity(0.14), in: errShape)
            }

            if !message.isStreaming && hasMeta {
                metaFooter
            }
        }
        .padding(N4TokensGen.spaceS3)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(n4.stageSurface, in: shape)
        .overlay(shape.stroke(n4.stageBorder, lineWidth: 1))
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

private struct N4AgentCodeBlockCard: View {
    @Environment(\.n4Palette) private var n4
    let language: String
    let code: String
    @State private var copied: Bool = false

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text(language.isEmpty ? "code" : language)
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold, design: .monospaced))
                    .foregroundStyle(n4.stageMuted)
                Spacer()
                Button {
                    UIPasteboard.general.string = code
                    copied = true
                    Task {
                        try? await Task.sleep(nanoseconds: 1_500_000_000)
                        copied = false
                    }
                } label: {
                    HStack(spacing: 4) {
                        Image(systemName: copied ? "checkmark" : "doc.on.doc").font(.system(size: 11))
                        Text(copied ? L10n.t("已复制") : L10n.t("复制")).font(.system(size: N4TokensGen.textXs, weight: .semibold))
                    }
                    .foregroundStyle(copied ? n4.stageAccent : n4.stageText)
                }
                .buttonStyle(.plain)
            }
            .padding(.horizontal, N4TokensGen.spaceS2)
            .padding(.vertical, 6)
            .background(n4.stageRaised)

            ScrollView(.horizontal, showsIndicators: true) {
                Text(code)
                    .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                    .foregroundStyle(n4.stageText)
                    .textSelection(.enabled)
                    .padding(N4TokensGen.spaceS2)
            }
            .background(n4.stageBg)
        }
        .clipShape(shape)
        .overlay(shape.stroke(n4.stageBorder, lineWidth: 1))
    }
}

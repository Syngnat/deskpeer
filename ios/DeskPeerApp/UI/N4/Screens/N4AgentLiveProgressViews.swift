import DeskPeerCore
import SwiftUI

struct N4AgentLiveThinkingCard: View {
    @Environment(\.n4Palette) private var n4
    let messageId: String
    let thinking: String
    let isStreaming: Bool
    let activePhase: String

    @State private var expanded: Bool = false
    @State private var userToggled: Bool = false

    private var activelyThinking: Bool {
        isStreaming && (activePhase == "thinking" || activePhase.isEmpty)
    }

    private var livePreview: String {
        guard isStreaming && !expanded && !userToggled else { return "" }
        return AgentLiveProgressHelper.liveTailPreview(thinking, maxLines: 4, maxChars: 320)
    }

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        VStack(alignment: .leading, spacing: 6) {
            Button {
                userToggled = true
                expanded.toggle()
            } label: {
                HStack(spacing: 6) {
                    if activelyThinking {
                        ProgressView().tint(n4.stageAccent).controlSize(.mini)
                    } else {
                        Image(systemName: "brain")
                            .font(.system(size: 11, weight: .semibold))
                            .foregroundStyle(n4.stageMuted)
                    }
                    Text(activelyThinking ? L10n.t("思考中…") : L10n.t("思考过程"))
                        .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                        .foregroundStyle(activelyThinking ? n4.stageAccent : n4.stageMuted)
                    Spacer()
                    Image(systemName: expanded ? "chevron.up" : "chevron.down")
                        .font(.system(size: 10, weight: .semibold))
                        .foregroundStyle(n4.stageMuted)
                }
            }
            .buttonStyle(.plain)

            if !livePreview.isEmpty {
                Text(livePreview)
                    .font(.system(size: N4TokensGen.textXs))
                    .foregroundStyle(n4.stageMuted)
                    .lineLimit(4)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }

            if expanded {
                Text(thinking)
                    .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                    .foregroundStyle(n4.stageMuted)
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
        .padding(N4TokensGen.spaceS2)
        .background(n4.stageRaised, in: shape)
        .overlay(shape.strokeBorder(n4.stageBorder, lineWidth: 1))
        .onChange(of: isStreaming) { streaming in
            if !streaming && !userToggled {
                expanded = false
            }
        }
        .onChange(of: messageId) { _ in
            expanded = false
            userToggled = false
        }
    }
}

struct N4AgentLiveElapsedBadge: View {
    @Environment(\.n4Palette) private var n4
    let startedAt: Date?

    @State private var fallbackStart: Date = Date()

    var body: some View {
        let baseStart = startedAt ?? fallbackStart
        TimelineView(.periodic(from: .now, by: 1)) { ctx in
            let elapsedSecs = max(0, Int(ctx.date.timeIntervalSince(baseStart)))
            Text(AgentLiveProgressHelper.formatElapsedClock(seconds: elapsedSecs))
                .font(.system(size: N4TokensGen.textXs, weight: .medium, design: .monospaced))
                .foregroundStyle(n4.stageMuted)
                .lineLimit(1)
        }
    }
}

struct N4AgentLiveActivityFooter: View {
    @Environment(\.n4Palette) private var n4
    let message: AgentChatMessage

    @State private var fallbackStart: Date = Date()

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        let hasRunningTool = message.tools.contains(where: { $0.status == .running })
        let activityText = AgentLiveProgressHelper.liveActivityText(for: message)
        let baseStart = message.startedAt ?? fallbackStart

        TimelineView(.periodic(from: .now, by: 1)) { ctx in
            let elapsedSecs = max(0, Int(ctx.date.timeIntervalSince(baseStart)))
            let elapsedText = AgentLiveProgressHelper.formatElapsedClock(seconds: elapsedSecs)
            HStack(spacing: 8) {
                ProgressView()
                    .tint(hasRunningTool ? n4.stageWarning : n4.stageAccent)
                    .controlSize(.mini)
                Text(activityText)
                    .font(.system(size: N4TokensGen.textXs, weight: .medium))
                    .foregroundStyle(n4.stageText)
                    .lineLimit(2)
                    .frame(maxWidth: .infinity, alignment: .leading)
                if !elapsedText.isEmpty {
                    Text(elapsedText)
                        .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                        .foregroundStyle(n4.stageMuted)
                        .lineLimit(1)
                }
            }
            .padding(.horizontal, N4TokensGen.spaceS2)
            .padding(.vertical, 6)
            .background(n4.stageRaised, in: shape)
            .overlay(shape.strokeBorder(n4.stageBorder, lineWidth: 1))
        }
    }
}

struct N4AgentTerminalStatusPill: View {
    @Environment(\.n4Palette) private var n4
    let message: AgentChatMessage

    private var statusInfo: (text: String, color: Color) {
        if message.isCancelled {
            return (L10n.t("已停止"), n4.stageMuted)
        }
        if let err = message.error, !err.isEmpty {
            return (L10n.t("失败"), n4.stageDanger)
        }
        return (L10n.t("已完成"), n4.stageAccent)
    }

    var body: some View {
        let info = statusInfo
        Text(info.text)
            .font(.system(size: N4TokensGen.textXs, weight: .semibold))
            .foregroundStyle(info.color)
    }
}

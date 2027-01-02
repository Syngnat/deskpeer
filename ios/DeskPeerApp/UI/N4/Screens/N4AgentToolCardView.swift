import DeskPeerCore
import SwiftUI

struct N4AgentToolCard: View {
    @Environment(\.n4Palette) private var n4
    let tool: AgentToolItem
    @State private var expanded: Bool = false
    @State private var userToggled: Bool = false
    @State private var showFullOutput: Bool = false

    private static let expandedOutputCapChars = 2400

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
        let display = AgentLiveProgressHelper.displayTool(tool)
        let livePreview = (tool.status == .running && !tool.output.isEmpty && !expanded && !userToggled)
            ? AgentLiveProgressHelper.liveTailPreview(tool.output, maxLines: 3, maxChars: 200)
            : ""
        VStack(alignment: .leading, spacing: 6) {
            Button {
                userToggled = true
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
                    Text(display.name)
                        .font(.system(size: N4TokensGen.textXs, weight: .semibold, design: .monospaced))
                        .foregroundStyle(n4.stageText)
                        .lineLimit(1)
                    if !display.summary.isEmpty {
                        Text(display.summary)
                            .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                            .foregroundStyle(n4.stageMuted)
                            .lineLimit(tool.status == .running ? 2 : 1)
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

            if !livePreview.isEmpty {
                Text(livePreview)
                    .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                    .foregroundStyle(n4.stageMuted)
                    .lineLimit(3)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(N4TokensGen.spaceS2)
                    .background(n4.stageBg, in: RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous))
            }

            if expanded {
                let capped = (tool.status == .running || !showFullOutput) && tool.output.count > Self.expandedOutputCapChars
                let shownOutput = capped ? "…\n" + String(tool.output.suffix(Self.expandedOutputCapChars)) : tool.output
                VStack(alignment: .leading, spacing: 4) {
                    Text(tool.output.isEmpty ? L10n.t("暂无输出") : shownOutput)
                        .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                        .foregroundStyle(tool.output.isEmpty ? n4.stageMuted : n4.stageText)
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    if capped && tool.status != .running {
                        Button {
                            showFullOutput = true
                        } label: {
                            Text(L10n.t("展开全部输出"))
                                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                                .foregroundStyle(n4.stageAccent)
                        }
                        .buttonStyle(.plain)
                    }
                }
                .padding(N4TokensGen.spaceS2)
                .background(n4.stageBg, in: RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous))
            }
        }
        .padding(N4TokensGen.spaceS2)
        .background(n4.stageRaised, in: shape)
        .overlay(shape.strokeBorder(n4.stageBorder, lineWidth: 1))
    }
}

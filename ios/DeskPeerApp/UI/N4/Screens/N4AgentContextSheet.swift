import DeskPeerCore
import SwiftUI

struct N4AgentContextSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.n4Palette) private var n4
    @ObservedObject var agentStore: SessionAgentStore

    private var st: AgentSessionState { agentStore.state }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: N4TokensGen.spaceS3) {
                    if st.isLoadingWorkspaceContext && st.workspaceContext == nil {
                        ProgressView().tint(n4.focusRing)
                    } else if let ctx = st.workspaceContext {
                        gitSummaryCard(ctx)
                        chipSection(
                            title: L10n.t("规范文件"),
                            items: ctx.ruleFiles.map { $0.relPath.isEmpty ? $0.name : $0.relPath }
                        )
                        chipSection(
                            title: L10n.t("MCP 服务（仅名称，不含密钥）"),
                            items: ctx.mcpServerNames
                        )
                        chipSection(
                            title: L10n.t("技能 (Skills)"),
                            items: ctx.skills
                        )
                    } else {
                        Text(L10n.t("未检测到"))
                            .font(.system(size: N4TokensGen.textSm))
                            .foregroundStyle(n4.textMuted)
                    }
                }
                .padding(N4TokensGen.spaceS4)
            }
            .background(n4.canvasBg.ignoresSafeArea())
            .navigationTitle(L10n.t("工作区上下文"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button {
                        agentStore.requestWorkspaceContext()
                    } label: {
                        Image(systemName: "arrow.clockwise")
                            .foregroundStyle(n4.focusRing)
                    }
                    .disabled(st.isLoadingWorkspaceContext)
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button(L10n.t("关闭")) { dismiss() }
                        .foregroundStyle(n4.textPrimary)
                }
            }
        }
        .preferredColorScheme(n4.dark ? .dark : .light)
        .onAppear {
            agentStore.requestWorkspaceContext()
        }
    }

    private func gitSummaryCard(_ ctx: AgentWorkspaceContext) -> some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        let gitText: String = {
            guard ctx.isGitRepo else { return L10n.t("未检测到") }
            let branch = ctx.branch.isEmpty ? "HEAD" : ctx.branch
            let sha = String(ctx.headSha.prefix(8))
            return "\(branch) (\(sha))\(ctx.dirty ? " · dirty" : "")"
        }()
        return VStack(alignment: .leading, spacing: 4) {
            Text(L10n.t("Git 仓库"))
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .foregroundStyle(n4.textSecondary)
            Text(gitText)
                .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                .foregroundStyle(n4.textPrimary)
        }
        .padding(10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(n4.raisedGradient, in: shape)
        .overlay(shape.strokeBorder(n4.divider, lineWidth: 1))
    }

    private func chipSection(title: String, items: [String]) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(title)
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .foregroundStyle(n4.textSecondary)
            if items.isEmpty {
                Text(L10n.t("未检测到"))
                    .font(.system(size: N4TokensGen.textXs))
                    .foregroundStyle(n4.textMuted)
            } else {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 6) {
                        ForEach(items, id: \.self) { item in
                            Text(item)
                                .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                                .foregroundStyle(n4.textPrimary)
                                .padding(.horizontal, 8)
                                .padding(.vertical, 4)
                                .background(n4.grooveStart, in: Capsule())
                        }
                    }
                }
            }
        }
    }
}

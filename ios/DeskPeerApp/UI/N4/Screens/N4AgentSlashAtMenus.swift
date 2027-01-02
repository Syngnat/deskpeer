import DeskPeerCore
import SwiftUI

struct N4AgentSlashAtMenus: View {
    @Environment(\.n4Palette) private var n4
    let promptText: String
    let cliSlashCommands: [AgentSlashCommandInfo]
    let fileMatches: [AgentFileMatch]
    let isSearchingFiles: Bool
    let onSelectSlash: (AgentSlashSuggestion) -> Void
    let onSelectFileMatch: (AgentFileMatch) -> Void

    var body: some View {
        let slashCommands = AgentSlashCommand.matchingAll(promptText, cliCommands: cliSlashCommands)
        let atQuery = AgentSlashCommand.activeAtQuery(in: promptText)

        if !slashCommands.isEmpty {
            slashMenu(commands: slashCommands)
        } else if atQuery != nil {
            atFileMenu(matches: fileMatches, loading: isSearchingFiles)
        }
    }

    private func slashMenu(commands: [AgentSlashSuggestion]) -> some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        return ScrollView {
            VStack(alignment: .leading, spacing: 2) {
                ForEach(commands) { cmd in
                    Button {
                        onSelectSlash(cmd)
                    } label: {
                        HStack(spacing: 8) {
                            Image(systemName: cmd.builtIn?.iconName ?? "terminal")
                                .font(.system(size: 13, weight: .semibold))
                                .foregroundStyle(n4.stageAccent)
                                .frame(width: 20)
                            Text(cmd.command)
                                .font(.system(size: N4TokensGen.textXs, weight: .bold, design: .monospaced))
                                .foregroundStyle(n4.stageText)
                            Text(cmd.description)
                                .font(.system(size: N4TokensGen.textXs))
                                .foregroundStyle(n4.stageMuted)
                                .lineLimit(1)
                            Spacer(minLength: 4)
                            Text(cmd.isCli ? "CLI" : "DeskPeer")
                                .font(.system(size: 10, weight: .semibold))
                                .foregroundStyle(cmd.isCli ? n4.stageAccent : n4.stageMuted)
                                .padding(.horizontal, 6)
                                .padding(.vertical, 2)
                                .background(cmd.isCli ? n4.stageAccent.opacity(0.16) : n4.stageSurface, in: Capsule())
                        }
                        .padding(.horizontal, N4TokensGen.spaceS2)
                        .padding(.vertical, 7)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
            }
        }
        .frame(maxHeight: 200)
        .padding(4)
        .background(n4.stageRaised, in: shape)
        .overlay(shape.strokeBorder(n4.stageBorder, lineWidth: 1))
    }

    private func atFileMenu(matches: [AgentFileMatch], loading: Bool) -> some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        return VStack(alignment: .leading, spacing: 2) {
            if loading && matches.isEmpty {
                HStack(spacing: 6) {
                    ProgressView().tint(n4.stageAccent).controlSize(.mini)
                    Text(L10n.t("正在搜索工作区文件…"))
                        .font(.system(size: N4TokensGen.textXs))
                        .foregroundStyle(n4.stageMuted)
                }
                .padding(8)
            } else if matches.isEmpty {
                Text(L10n.t("未匹配到工作区文件"))
                    .font(.system(size: N4TokensGen.textXs))
                    .foregroundStyle(n4.stageMuted)
                    .padding(8)
            } else {
                ScrollView {
                    VStack(alignment: .leading, spacing: 2) {
                        ForEach(matches.prefix(8)) { file in
                            Button {
                                onSelectFileMatch(file)
                            } label: {
                                HStack(spacing: 8) {
                                    Image(systemName: "doc.text")
                                        .font(.system(size: 12))
                                        .foregroundStyle(n4.stageAccent)
                                    Text(file.name)
                                        .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                                        .foregroundStyle(n4.stageText)
                                        .lineLimit(1)
                                    Text(file.path)
                                        .font(.system(size: 11, design: .monospaced))
                                        .foregroundStyle(n4.stageMuted)
                                        .lineLimit(1)
                                        .truncationMode(.head)
                                    Spacer()
                                }
                                .padding(.horizontal, N4TokensGen.spaceS2)
                                .padding(.vertical, 6)
                                .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                        }
                    }
                }
                .frame(maxHeight: 180)
            }
        }
        .padding(4)
        .background(n4.stageRaised, in: shape)
        .overlay(shape.strokeBorder(n4.stageBorder, lineWidth: 1))
    }
}

struct N4AgentChatEmptyState: View {
    @Environment(\.n4Palette) private var n4
    let agentState: AgentSessionState
    let activeAgentTitle: String
    let hasWorkspace: Bool
    let onRefreshCatalog: () -> Void
    let onOpenPicker: () -> Void

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusLg, style: .continuous)
        VStack(alignment: .leading, spacing: N4TokensGen.spaceS2) {
            HStack(spacing: N4TokensGen.spaceS2) {
                Image(systemName: "sparkles")
                    .font(.system(size: 16, weight: .semibold))
                    .foregroundStyle(n4.stageAccent)
                Text(activeAgentTitle)
                    .font(.system(size: N4TokensGen.textMd, weight: .bold))
                    .foregroundStyle(n4.stageText)
                if !agentState.conversationId.isEmpty {
                    Text(L10n.t("已续接会话"))
                        .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                        .foregroundStyle(n4.stageAccent)
                        .padding(.horizontal, 8)
                        .padding(.vertical, 2)
                        .background(n4.stageAccent.opacity(0.16), in: Capsule())
                }
            }
            if !agentState.catalogLoaded {
                if agentState.errorBanner != nil {
                    Text(L10n.t("获取远程 Agent 列表失败，请重试。"))
                        .font(.system(size: N4TokensGen.textSm))
                        .foregroundStyle(n4.stageDanger)
                    Button(action: onRefreshCatalog) {
                        Text(L10n.t("重试"))
                            .font(.system(size: N4TokensGen.textXs, weight: .bold))
                            .foregroundStyle(n4.stageAccentText)
                            .padding(.horizontal, 12)
                            .padding(.vertical, 6)
                            .background(n4.stageAccent, in: Capsule())
                    }
                    .buttonStyle(.plain)
                } else {
                    HStack(spacing: N4TokensGen.spaceS2) {
                        ProgressView().tint(n4.stageAccent).controlSize(.small)
                        Text(L10n.t("正在获取远程 Agent 列表…"))
                            .font(.system(size: N4TokensGen.textSm))
                            .foregroundStyle(n4.stageMuted)
                    }
                }
            } else if !agentState.hasSelectableAgent {
                Text(L10n.t("被控端暂未检测到可用的 AI Agent，请确认已安装或点击刷新重试。"))
                    .font(.system(size: N4TokensGen.textSm))
                    .foregroundStyle(n4.stageMuted)
                HStack(spacing: N4TokensGen.spaceS2) {
                    Button(action: onRefreshCatalog) {
                        Text(L10n.t("刷新列表"))
                            .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                            .foregroundStyle(n4.stageText)
                            .padding(.horizontal, 12)
                            .padding(.vertical, 6)
                            .background(n4.stageRaised, in: Capsule())
                    }
                    .buttonStyle(.plain)
                    if !agentState.agents.isEmpty {
                        Button(action: onOpenPicker) {
                            Text(L10n.t("查看状态"))
                                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                                .foregroundStyle(n4.stageAccent)
                        }
                        .buttonStyle(.plain)
                    }
                }
            } else if !hasWorkspace {
                Text(L10n.t("被控端尚未配置允许的工作目录。"))
                    .font(.system(size: N4TokensGen.textSm))
                    .foregroundStyle(n4.stageMuted)
                if agentState.canManageRoots {
                    Button(action: onOpenPicker) {
                        Text(L10n.t("授权目录"))
                            .font(.system(size: N4TokensGen.textXs, weight: .bold))
                            .foregroundStyle(n4.stageAccentText)
                            .padding(.horizontal, 12)
                            .padding(.vertical, 6)
                            .background(n4.stageAccent, in: Capsule())
                    }
                    .buttonStyle(.plain)
                }
            } else {
                Text(L10n.f("向 %@ 发送第一条指令，开始远程编程与排障。", activeAgentTitle))
                    .font(.system(size: N4TokensGen.textSm))
                    .foregroundStyle(n4.stageMuted)
                Text(agentState.selectedCwd)
                    .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                    .foregroundStyle(n4.stageAccent)
                    .lineLimit(2)
            }
        }
        .padding(N4TokensGen.spaceS4)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(n4.stageSurface, in: shape)
        .overlay(shape.strokeBorder(n4.stageBorder, lineWidth: 1))
        .padding(.top, N4TokensGen.spaceS4)
    }
}

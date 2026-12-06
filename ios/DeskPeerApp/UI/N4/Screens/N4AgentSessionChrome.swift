import DeskPeerCore
import SwiftUI

struct N4AgentTopBar: View {
    @Environment(\.n4Palette) private var n4
    @ObservedObject var telemetry: SessionTelemetryStore
    let targetName: String
    let agentState: AgentSessionState
    let activeAgentTitle: String
    let activeWorkspaceShort: String
    let hasWorkspace: Bool
    let onOpenPicker: () -> Void
    let onSwitchMode: (AgentInteractionMode) -> Void
    let onNewConversation: () -> Void
    let onDisconnect: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: N4TokensGen.spaceS2) {
            HStack(spacing: 6) {
                Circle()
                    .fill(agentState.isRunning ? n4.stageWarning : (agentState.catalogLoaded ? n4.stageAccent : n4.stageMuted))
                    .frame(width: 8, height: 8)
                Text(targetName)
                    .font(.system(size: N4TokensGen.textBase, weight: .bold))
                    .foregroundStyle(n4.stageText)
                    .lineLimit(1)
                let rtt = telemetry.rttMs.map { " \($0)ms" } ?? ""
                Text("\(telemetry.pathLabel)\(rtt)")
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold, design: .monospaced))
                    .foregroundStyle(n4.stageText)
                    .padding(.horizontal, 7)
                    .padding(.vertical, 3)
                    .background(n4.stageRaised, in: Capsule())
                Spacer(minLength: 4)
                Button(action: onDisconnect) {
                    let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
                    HStack(spacing: 4) {
                        Image(systemName: "power").font(.system(size: 12, weight: .semibold))
                        Text(L10n.t("断开")).font(.system(size: N4TokensGen.textXs, weight: .semibold))
                    }
                    .foregroundStyle(n4.stageDanger)
                    .padding(.horizontal, N4TokensGen.spaceS2)
                    .frame(minHeight: 32)
                    .background(n4.stageDanger.opacity(0.18), in: shape)
                    .overlay(shape.stroke(n4.stageDanger.opacity(0.4), lineWidth: 1))
                }
                .buttonStyle(.plain)
            }

            HStack(spacing: N4TokensGen.spaceS2) {
                Button(action: onOpenPicker) {
                    let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
                    HStack(spacing: 5) {
                        Image(systemName: "cpu")
                            .font(.system(size: 12, weight: .semibold))
                            .foregroundStyle(n4.stageAccent)
                        Text(activeAgentTitle)
                            .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                            .foregroundStyle(n4.stageText)
                            .lineLimit(1)
                        Text("·").foregroundStyle(n4.stageMuted)
                        Text(activeWorkspaceShort)
                            .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                            .foregroundStyle(n4.stageMuted)
                            .lineLimit(1)
                        Image(systemName: "chevron.down")
                            .font(.system(size: 10, weight: .semibold))
                            .foregroundStyle(n4.stageMuted)
                    }
                    .padding(.horizontal, N4TokensGen.spaceS2)
                    .frame(minHeight: 32)
                    .background(n4.stageRaised, in: shape)
                    .overlay(shape.stroke(n4.stageBorder, lineWidth: 1))
                }
                .buttonStyle(.plain)
                Spacer(minLength: 4)
                modeSwitcher
                if agentState.interactionMode == .chat && (!agentState.messages.isEmpty || !agentState.conversationId.isEmpty) {
                    Button(action: onNewConversation) {
                        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
                        Image(systemName: "square.and.pencil")
                            .font(.system(size: 13, weight: .semibold))
                            .foregroundStyle(n4.stageText)
                            .frame(width: 32, height: 32)
                            .background(n4.stageRaised, in: shape)
                            .overlay(shape.stroke(n4.stageBorder, lineWidth: 1))
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(L10n.t("新对话"))
                }
            }
        }
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.vertical, N4TokensGen.spaceS2)
        .background(n4.stageSurface)
        .overlay(alignment: .bottom) { Rectangle().fill(n4.stageBorder).frame(height: 1) }
    }

    private var modeSwitcher: some View {
        let grooveShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        return HStack(spacing: 2) {
            modeSegmentButton(title: L10n.t("对话"), active: agentState.interactionMode == .chat, enabled: agentState.canUseChat) {
                onSwitchMode(.chat)
            }
            modeSegmentButton(title: L10n.t("终端"), active: agentState.interactionMode == .pty, enabled: agentState.canUsePty && hasWorkspace) {
                onSwitchMode(.pty)
            }
        }
        .padding(2)
        .background(n4.stageBg, in: grooveShape)
        .overlay(grooveShape.stroke(n4.stageBorder, lineWidth: 1))
    }

    private func modeSegmentButton(title: String, active: Bool, enabled: Bool, action: @escaping () -> Void) -> some View {
        let pillShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm - 2, style: .continuous)
        return Button(action: action) {
            Text(title)
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .foregroundStyle(active ? n4.stageAccentText : (enabled ? n4.stageMuted : n4.stageMuted.opacity(0.4)))
                .padding(.horizontal, 10)
                .frame(minHeight: 28)
                .background(active ? n4.stageAccent : Color.clear, in: pillShape)
        }
        .buttonStyle(.plain)
        .disabled(!enabled)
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
                Text(L10n.t("被控端暂未启用可用的 Agent CLI，请在电脑端“设置 → 安全与托管”开启并添加允许目录。"))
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
        .overlay(shape.stroke(n4.stageBorder, lineWidth: 1))
        .padding(.top, N4TokensGen.spaceS4)
    }
}

struct N4AgentChatComposer: View {
    @Environment(\.n4Palette) private var n4
    @Binding var promptText: String
    let modes: [String]
    let selectedMode: String
    let hasAgent: Bool
    let hasWorkspace: Bool
    let isRunning: Bool
    let onSelectMode: (String) -> Void
    let onSend: () -> Void
    let onCancel: () -> Void
    @FocusState private var composerFocused: Bool

    var body: some View {
        let fieldShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        let ready = hasAgent && hasWorkspace
        let canSend = !promptText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && ready && !isRunning
        let placeholder = !hasAgent
            ? L10n.t("请先选择可用的远程 Agent")
            : (!hasWorkspace ? L10n.t("请先配置或选择允许的工作目录") : L10n.t("输入任务或问题，发送给远程 Agent…"))

        VStack(spacing: N4TokensGen.spaceS2) {
            if !modes.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 6) {
                        ForEach(modes, id: \.self) { m in
                            let selected = (m == selectedMode)
                            Button { onSelectMode(m) } label: {
                                Text(m)
                                    .font(.system(size: N4TokensGen.textXs, weight: .semibold, design: .monospaced))
                                    .foregroundStyle(selected ? n4.stageAccentText : n4.stageMuted)
                                    .padding(.horizontal, 10)
                                    .padding(.vertical, 5)
                                    .background(selected ? n4.stageAccent : n4.stageRaised, in: Capsule())
                                    .overlay(Capsule().stroke(selected ? n4.stageAccent : n4.stageBorder, lineWidth: 1))
                            }
                            .buttonStyle(.plain)
                        }
                    }
                }
            }

            HStack(alignment: .bottom, spacing: N4TokensGen.spaceS2) {
                TextField(placeholder, text: $promptText, axis: .vertical)
                    .font(.system(size: N4TokensGen.textBase))
                    .foregroundStyle(n4.stageText)
                    .lineLimit(1...5)
                    .focused($composerFocused)
                    .disabled(!ready && !isRunning)
                    .padding(.horizontal, N4TokensGen.spaceS3)
                    .padding(.vertical, 10)
                    .background(n4.stageBg, in: fieldShape)
                    .overlay(fieldShape.stroke(composerFocused ? n4.stageAccent : n4.stageBorder, lineWidth: 1))

                if isRunning {
                    Button(action: onCancel) {
                        HStack(spacing: 4) {
                            Image(systemName: "stop.fill").font(.system(size: 12, weight: .bold))
                            Text(L10n.t("停止")).font(.system(size: N4TokensGen.textSm, weight: .bold))
                        }
                        .foregroundStyle(n4.stageText)
                        .padding(.horizontal, N4TokensGen.spaceS3)
                        .frame(minHeight: 42)
                        .background(n4.stageDanger, in: fieldShape)
                    }
                    .buttonStyle(.plain)
                } else {
                    Button {
                        composerFocused = false
                        onSend()
                    } label: {
                        HStack(spacing: 4) {
                            Image(systemName: "arrow.up").font(.system(size: 13, weight: .bold))
                            Text(L10n.t("发送")).font(.system(size: N4TokensGen.textSm, weight: .bold))
                        }
                        .foregroundStyle(n4.stageAccentText)
                        .padding(.horizontal, N4TokensGen.spaceS3)
                        .frame(minHeight: 42)
                        .background(n4.stageAccent, in: fieldShape)
                        .opacity(canSend ? 1.0 : 0.45)
                    }
                    .buttonStyle(.plain)
                    .disabled(!canSend)
                }
            }
        }
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.vertical, N4TokensGen.spaceS2)
        .background(n4.stageSurface)
        .overlay(alignment: .top) { Rectangle().fill(n4.stageBorder).frame(height: 1) }
    }
}

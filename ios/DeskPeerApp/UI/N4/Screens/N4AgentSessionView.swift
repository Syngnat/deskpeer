import DeskPeerCore
import SwiftUI
import UIKit

struct N4AgentSessionView: View {
    let engine: WebRTCSessionEngine
    @ObservedObject var chromeStore: SessionChromeStore
    @ObservedObject var agentStore: SessionAgentStore
    @ObservedObject var telemetry: SessionTelemetryStore
    let onRetryWithTurn: () -> Void
    let onDisconnect: () -> Void

    @Environment(\.n4Palette) private var n4
    @Environment(\.scenePhase) private var scenePhase
    @State private var promptText: String = ""
    @State private var showWorkspaceSheet: Bool = false
    @State private var autoFollowBottom: Bool = true

    private var chrome: SessionChromeSnapshot {
        chromeStore.chrome ?? SessionChromeSnapshot(from: engine.state)
    }

    private var agentState: AgentSessionState {
        agentStore.state
    }

    private var hasWorkspace: Bool {
        !agentState.selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    private var activeAgentTitle: String {
        if let agent = agentState.selectedAgent, !agent.name.isEmpty {
            return agent.name
        }
        if !agentState.selectedAgentId.isEmpty {
            return agentState.selectedAgentId
        }
        return "Agent CLI"
    }

    private var activeWorkspaceShort: String {
        let cwd = agentState.selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !cwd.isEmpty else { return L10n.t("未选择工作目录") }
        let last = AgentPathHelper.lastComponent(of: cwd)
        return last.isEmpty ? cwd : last
    }

    private var scrollToken: String {
        let last = agentState.messages.last
        let toolWeight = last?.tools.reduce(0) { $0 + $1.output.count + ($1.status == .running ? 1 : 2) } ?? 0
        return "\(agentState.messages.count):\(last?.text.count ?? 0):\(last?.thinking.count ?? 0):\(last?.tools.count ?? 0):\(toolWeight):\(last?.statusText.count ?? 0):\(last?.error?.count ?? 0):\(last?.isStreaming ?? false)"
    }

    var body: some View {
        let snapshot = chrome
        ZStack {
            n4.stageBg.ignoresSafeArea()
            if snapshot.phase == .connected {
                VStack(spacing: 0) {
                    N4AgentTopBar(
                        telemetry: telemetry,
                        targetName: snapshot.targetName,
                        agentState: agentState,
                        activeAgentTitle: activeAgentTitle,
                        activeWorkspaceShort: activeWorkspaceShort,
                        hasWorkspace: hasWorkspace,
                        onOpenPicker: openWorkspacePicker,
                        onSwitchMode: { agentStore.switchMode($0) },
                        onNewConversation: { agentStore.newConversation() },
                        onDisconnect: onDisconnect
                    )
                    if let banner = resolvedBanner(warning: snapshot.warning) {
                        bannerView(text: banner.text, isError: banner.isError)
                    }
                    if agentState.catalogLoaded && agentState.allowedRoots.isEmpty {
                        emptyWorkspaceBanner
                    }
                    if let status = agentState.statusBanner, !status.isEmpty {
                        statusBannerRow(text: status)
                    }
                    if agentState.interactionMode == .pty {
                        N4AgentPtyView(
                            agentStore: agentStore,
                            activeAgentName: activeAgentTitle,
                            workspaceLabel: activeWorkspaceShort
                        )
                    } else {
                        chatTimeline
                        N4AgentChatComposer(
                            promptText: $promptText,
                            modes: agentState.selectedAgent?.modes ?? [],
                            selectedMode: agentState.selectedMode,
                            hasAgent: agentState.hasSelectableAgent,
                            hasWorkspace: hasWorkspace,
                            isRunning: agentState.isRunning,
                            onSelectMode: { agentStore.selectModeOption($0) },
                            onSend: { submitPrompt() },
                            onCancel: { agentStore.cancelRun() }
                        )
                    }
                }
            } else {
                N4SessionLifecycleOverlay(
                    chrome: snapshot,
                    onRetryWithTurn: onRetryWithTurn,
                    onExit: onDisconnect
                )
            }
        }
        .preferredColorScheme(.dark)
        .sheet(isPresented: $showWorkspaceSheet) {
            N4AgentWorkspaceSheet(agentStore: agentStore)
                .presentationDetents([.medium, .large])
        }
        .onAppear {
            AppOrientationController.shared.resetToDefault()
        }
        .onDisappear {
            AppOrientationController.shared.resetToDefault()
        }
        .onChange(of: scenePhase) { newPhase in
            engine.setBackgrounded(newPhase != .active)
        }
    }

    private func openWorkspacePicker() {
        showWorkspaceSheet = true
        let dir = agentState.selectedCwd.isEmpty ? (agentState.allowedRoots.first ?? "") : agentState.selectedCwd
        if !dir.isEmpty {
            agentStore.listDirs(cwd: dir)
        }
        agentStore.requestHistory()
    }

    private func resolvedBanner(warning: String?) -> (text: String, isError: Bool)? {
        if let err = agentState.errorBanner, !err.isEmpty {
            if agentState.interactionMode == .pty, let ptyErr = agentState.ptyError, !ptyErr.isEmpty {
                // N4AgentPtyView already renders ptyError; avoid stacking duplicate error banners.
            } else {
                return (err, true)
            }
        }
        if let warn = warning, !warn.isEmpty {
            return (warn, false)
        }
        return nil
    }

    private func bannerView(text: String, isError: Bool) -> some View {
        HStack(spacing: N4TokensGen.spaceS2) {
            Image(systemName: isError ? "exclamationmark.triangle.fill" : "exclamationmark.circle")
                .font(.system(size: 13, weight: .semibold))
                .foregroundStyle(isError ? n4.stageDanger : n4.stageWarning)
            Text(text)
                .font(.system(size: N4TokensGen.textXs, weight: .medium))
                .foregroundStyle(n4.stageText)
                .lineLimit(3)
            Spacer(minLength: 4)
            Button {
                if isError { agentStore.clearError() } else { engine.clearWarning() }
            } label: {
                Image(systemName: "xmark")
                    .font(.system(size: 11, weight: .bold))
                    .foregroundStyle(n4.stageMuted)
                    .frame(width: 26, height: 26)
            }
            .buttonStyle(.plain)
        }
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.vertical, N4TokensGen.spaceS2)
        .background(n4.stageRaised)
        .overlay(alignment: .bottom) { Rectangle().fill(n4.stageBorder).frame(height: 1) }
    }

    private var emptyWorkspaceBanner: some View {
        let canAuthorize = agentState.canManageRoots
        return HStack(spacing: N4TokensGen.spaceS2) {
            Image(systemName: "folder.badge.questionmark")
                .font(.system(size: 13, weight: .semibold))
                .foregroundStyle(n4.stageWarning)
            Text(L10n.t("被控端尚未配置允许的工作目录，无法运行指令。"))
                .font(.system(size: N4TokensGen.textXs, weight: .medium))
                .foregroundStyle(n4.stageText)
                .lineLimit(2)
            Spacer(minLength: 4)
            if canAuthorize {
                Button(action: openWorkspacePicker) {
                    Text(L10n.t("授权目录"))
                        .font(.system(size: N4TokensGen.textXs, weight: .bold))
                        .foregroundStyle(n4.stageAccent)
                        .lineLimit(1)
                        .fixedSize()
                }
                .buttonStyle(.plain)
            }
        }
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.vertical, N4TokensGen.spaceS2)
        .background(n4.stageRaised)
        .overlay(alignment: .bottom) { Rectangle().fill(n4.stageBorder).frame(height: 1) }
    }

    private func statusBannerRow(text: String) -> some View {
        HStack(spacing: 6) {
            Image(systemName: "clock.arrow.circlepath")
                .font(.system(size: 11, weight: .semibold))
                .foregroundStyle(n4.stageAccent)
            Text(text)
                .font(.system(size: N4TokensGen.textXs, weight: .medium))
                .foregroundStyle(n4.stageMuted)
                .lineLimit(1)
            Spacer(minLength: 4)
        }
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.vertical, 6)
        .background(n4.stageSurface)
        .overlay(alignment: .bottom) { Rectangle().fill(n4.stageBorder).frame(height: 1) }
    }

    private var chatTimeline: some View {
        ScrollViewReader { proxy in
            ZStack(alignment: .bottomTrailing) {
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: N4TokensGen.spaceS3) {
                        if agentState.messages.isEmpty {
                            N4AgentChatEmptyState(
                                agentState: agentState,
                                activeAgentTitle: activeAgentTitle,
                                hasWorkspace: hasWorkspace,
                                onRefreshCatalog: { agentStore.requestCatalog(refresh: true) },
                                onOpenPicker: openWorkspacePicker
                            )
                        } else {
                            ForEach(agentState.messages) { msg in
                                N4AgentMessageRow(message: msg)
                            }
                        }
                        Color.clear
                            .frame(height: 1)
                            .id("n4-agent-chat-bottom")
                            .onAppear { autoFollowBottom = true }
                    }
                    .padding(.horizontal, N4TokensGen.spaceS3)
                    .padding(.vertical, N4TokensGen.spaceS3)
                }
                .scrollDismissesKeyboard(.interactively)
                .simultaneousGesture(
                    DragGesture(minimumDistance: 8).onChanged { val in
                        if val.translation.height > 12 { autoFollowBottom = false }
                    }
                )
                .onChange(of: scrollToken) { _ in
                    guard autoFollowBottom else { return }
                    withAnimation(.easeOut(duration: 0.16)) {
                        proxy.scrollTo("n4-agent-chat-bottom", anchor: .bottom)
                    }
                }

                if !autoFollowBottom && !agentState.messages.isEmpty {
                    Button {
                        autoFollowBottom = true
                        withAnimation(.easeOut(duration: 0.18)) {
                            proxy.scrollTo("n4-agent-chat-bottom", anchor: .bottom)
                        }
                    } label: {
                        Image(systemName: "arrow.down")
                            .font(.system(size: 13, weight: .bold))
                            .foregroundStyle(n4.stageAccentText)
                            .frame(width: 34, height: 34)
                            .background(n4.stageAccent, in: Circle())
                    }
                    .buttonStyle(.plain)
                    .padding(N4TokensGen.spaceS3)
                    .accessibilityLabel(L10n.t("滚动到底部"))
                }
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(n4.stageBg)
    }

    private func submitPrompt() {
        let trimmed = promptText.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, agentState.canSendPrompt else { return }
        if agentStore.sendPrompt(trimmed) {
            autoFollowBottom = true
            promptText = ""
        }
    }
}

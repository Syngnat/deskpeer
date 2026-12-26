import DeskPeerCore
import PhotosUI
import SwiftUI
import UIKit
import UniformTypeIdentifiers

struct N4AgentSessionView: View {
    let engine: WebRTCSessionEngine
    @ObservedObject var chromeStore: SessionChromeStore
    @ObservedObject var agentStore: SessionAgentStore
    @ObservedObject var telemetry: SessionTelemetryStore
    let onEscalate: (SessionKind, String?) -> Void
    let onRetryWithTurn: () -> Void
    let onDisconnect: () -> Void

    @Environment(\.n4Palette) var n4
    @Environment(\.scenePhase) private var scenePhase
    @StateObject var dictation = N4AgentVoiceDictationController()
    @State var promptText: String = ""
    @State var showWorkspaceHub: Bool = false
    @State var showWorkspaceSheet: Bool = false
    @State var showDiffSheet: Bool = false
    @State var showTaskBoardSheet: Bool = false
    @State var showHandoffSheet: Bool = false
    @State var showCrossReviewSheet: Bool = false
    @State var showModelSheet: Bool = false
    @State var upgradeSheet: N4AgentUpgradeSheet? = nil
    @State var previewFileTarget: AgentFileReference? = nil
    @State var pendingAnnotation: N4AgentPendingImageAnnotation? = nil
    @State var autoFollowBottom: Bool = true
    @State private var pickedPhotoItems: [PhotosPickerItem] = []
    @State private var showFileImporter: Bool = false

    private var chrome: SessionChromeSnapshot {
        chromeStore.chrome ?? SessionChromeSnapshot(from: engine.state)
    }

    var agentState: AgentSessionState {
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
        return "AI Agent"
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
        return "\(agentState.messages.count):\(last?.text.count ?? 0):\(last?.thinking.count ?? 0):\(last?.tools.count ?? 0):\(toolWeight):\(last?.statusText.count ?? 0):\(last?.approval?.id ?? ""):\(last?.approval?.decision ?? ""):\(last?.question?.id ?? ""):\(last?.question?.status ?? ""):\(last?.error?.count ?? 0):\(last?.isStreaming ?? false)"
    }

    var body: some View {
        let snapshot = chrome
        ZStack {
            n4.stageBg.ignoresSafeArea()
            if snapshot.phase == .connected {
                if showWorkspaceHub && agentState.catalogLoaded && !agentState.agents.isEmpty {
                    N4AgentWorkspaceHubView(
                        agentStore: agentStore,
                        onOpenConversation: { item in
                            agentStore.openHistory(item)
                            showWorkspaceHub = false
                        },
                        onNewChatInProject: { group in
                            if group.allowed {
                                agentStore.selectWorkspace(group.path)
                                agentStore.newConversation()
                                showWorkspaceHub = false
                            } else if agentState.canManageRoots {
                                agentStore.addRoot(group.path)
                            }
                        },
                        onOpenDirBrowser: openWorkspacePicker,
                        onBackToChat: { showWorkspaceHub = false },
                        onDisconnect: onDisconnect
                    )
                } else {
                VStack(spacing: 0) {
                    N4AgentTopBar(
                        agentState: agentState,
                        activeAgentTitle: activeAgentTitle,
                        hasWorkspace: hasWorkspace,
                        onBackToWorkspaces: {
                            showWorkspaceHub = true
                            agentStore.requestHistory()
                        },
                        onSwitchMode: { agentStore.switchMode($0) },
                        onNewConversation: { agentStore.newConversation() },
                        onOpenTaskBoard: { showTaskBoardSheet = true },
                        onOpenDiff: { showDiffSheet = true },
                        onOpenReview: { showCrossReviewSheet = true },
                        onOpenHandoff: { showHandoffSheet = true },
                        onOpenUpgradeSheet: { upgradeSheet = $0 },
                        onExportMarkdown: exportTranscriptMarkdown,
                        onSelectApprovalPolicy: { agentStore.setApprovalPolicy($0) },
                        onEscalate: { kind in
                            onEscalate(kind, agentState.selectedCwd.isEmpty ? nil : agentState.selectedCwd)
                        },
                        onDisconnect: onDisconnect
                    )
                    if let banner = resolvedBanner(warning: snapshot.warning) {
                        bannerView(text: banner.text, isError: banner.isError)
                    }
                    if let notice = agentState.cockpitNotice, !notice.isEmpty {
                        cockpitNoticeBanner(text: notice)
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
                            workspaceLabel: activeWorkspaceShort,
                            onOpenModelSheet: { showModelSheet = true }
                        )
                    } else {
                        chatTimeline
                        N4AgentChatComposer(
                            promptText: $promptText,
                            photoItems: $pickedPhotoItems,
                            modes: agentState.selectedAgent?.modes ?? [],
                            selectedMode: agentState.selectedMode,
                            agentState: agentState,
                            pendingAttachments: agentState.pendingAttachments,
                            searchFilesResults: agentState.searchFilesResults,
                            isSearchingFiles: agentState.isSearchingFiles,
                            isCapturingSnapshot: agentState.isCapturingSnapshot,
                            isDictating: dictation.isRecording,
                            hasAgent: agentState.hasSelectableAgent,
                            hasWorkspace: hasWorkspace,
                            isRunning: agentState.isRunning,
                            canSendPrompt: agentState.canSendPrompt,
                            hasReadyAttachments: agentState.hasReadyAttachments,
                            onSelectMode: { agentStore.selectModeOption($0) },
                            onOpenModelSheet: { showModelSheet = true },
                            onOpenFileImporter: { showFileImporter = true },
                            onBrowseHostFiles: { agentStore.browseHostFiles(path: $0, allDisks: $1) },
                            onAttachHostFile: { agentStore.attachHostFile($0) },
                            onRemoveAttachment: { agentStore.removeAttachment($0) },
                            onSelectSlashSuggestion: { item in
                                if let builtIn = item.builtIn {
                                    handleSlashCommand(builtIn)
                                } else {
                                    promptText = "\(item.command) "
                                }
                            },
                            onSelectAtFile: { file in
                                promptText = AgentSlashCommand.replacingActiveAtQuery(in: promptText, with: file.path)
                            },
                            onPeekHost: { agentStore.requestHostSnapshot() },
                            onToggleDictation: {
                                dictation.toggle(currentText: promptText) { updated in
                                    promptText = updated
                                }
                            },
                            onSend: { submitPrompt() },
                            onCancel: { agentStore.cancelRun() },
                            onEnqueue: { if agentStore.enqueuePrompt(promptText) { promptText = "" } },
                            onSteer: { if agentStore.steerPrompt(promptText) { promptText = "" } },
                            onRemoveQueued: { agentStore.removeQueuedPrompt(at: $0) },
                            onClearQueue: { agentStore.clearQueuedPrompts() },
                            onToggleWorktree: { agentStore.setUseWorktree($0) }
                        )
                    }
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
        .preferredColorScheme(n4.dark ? .dark : .light)
        .sheet(isPresented: $showWorkspaceSheet) {
            N4AgentWorkspaceSheet(agentStore: agentStore)
                .presentationDetents([.medium, .large])
        }
        .sheet(isPresented: $showDiffSheet) {
            N4AgentDiffSheet(agentStore: agentStore) { path, line in
                showDiffSheet = false
                previewFileTarget = AgentFileReference(path: path, line: line)
            }
            .presentationDetents([.medium, .large])
        }
        .sheet(item: $previewFileTarget) { target in
            N4AgentFilePreviewSheet(agentStore: agentStore, targetPath: target.path, targetLine: target.line ?? 1)
                .presentationDetents([.medium, .large])
        }
        .sheet(isPresented: $showTaskBoardSheet) {
            N4AgentTaskBoardSheet(agentStore: agentStore)
                .presentationDetents([.medium, .large])
        }
        .sheet(isPresented: $showHandoffSheet) {
            N4AgentHandoffSheet(agentStore: agentStore)
                .presentationDetents([.medium, .large])
        }
        .sheet(isPresented: $showCrossReviewSheet) {
            N4AgentCrossReviewSheet(agentStore: agentStore)
                .presentationDetents([.medium, .large])
        }
        .sheet(isPresented: $showModelSheet) {
            N4AgentModelEffortSheet(agentStore: agentStore).presentationDetents([.medium, .large])
        }
        .sheet(item: $upgradeSheet) { sheet in
            upgradeSheetView(sheet).presentationDetents([.medium, .large])
        }
        .sheet(item: $pendingAnnotation) { pending in
            N4AgentImageAnnotator(pending: pending) { annotatedData, name, mime in
                agentStore.uploadAttachment(name: name, mimeType: mime, data: annotatedData)
            }
        }
        .onChange(of: promptText) { newValue in
            if let q = AgentSlashCommand.activeAtQuery(in: newValue), hasWorkspace {
                agentStore.searchWorkspaceFiles(query: q, limit: 20)
            }
        }
        .onAppear { AppOrientationController.shared.resetToDefault() }
        .onDisappear { AppOrientationController.shared.resetToDefault() }
        .onChange(of: scenePhase) { newPhase in engine.setBackgrounded(newPhase != .active) }
        .onChange(of: pickedPhotoItems) { items in
            guard !items.isEmpty else { return }
            pickedPhotoItems = []
            loadPickedPhotos(items)
        }
        .fileImporter(
            isPresented: $showFileImporter,
            allowedContentTypes: [.item],
            allowsMultipleSelection: true
        ) { result in
            if case .success(let urls) = result {
                loadPickedFiles(urls)
            }
        }
    }

    func openWorkspacePicker() {
        showWorkspaceSheet = true
        let dir = agentState.selectedCwd.isEmpty ? (agentState.allowedRoots.first ?? "") : agentState.selectedCwd
        if !dir.isEmpty {
            agentStore.listDirs(cwd: dir)
        }
        agentStore.requestHistory()
    }

    private func resolvedBanner(warning: String?) -> (text: String, isError: Bool)? {
        if let err = agentState.errorBanner, !err.isEmpty {
            let duplicatedInChat = agentState.interactionMode == .chat && agentState.messages.last?.error == err
            if agentState.interactionMode == .pty, let ptyErr = agentState.ptyError, !ptyErr.isEmpty {
                // N4AgentPtyView already renders ptyError; avoid stacking duplicate error banners.
            } else if duplicatedInChat {
                // Assistant error card already shows this error; avoid duplicate top banner.
            } else {
                return (err, true)
            }
        }
        if let dictErr = dictation.errorMessage, !dictErr.isEmpty {
            return (dictErr, true)
        }
        if let warn = warning, !warn.isEmpty {
            return (warn, false)
        }
        return nil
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
                            if let snap = agentState.latestSnapshot {
                                N4AgentSnapshotCard(snapshot: snap) {
                                    agentStore.attachDownloadedSnapshot(snap)
                                }
                            }
                            ForEach(agentState.messages) { msg in
                                N4AgentMessageRow(
                                    message: msg,
                                    downloadedArtifacts: agentState.downloadedArtifacts,
                                    canRetry: agentState.canSendPrompt,
                                    onRetry: { _ = agentStore.retryMessage(msg.id) },
                                    onOpenFile: { path, line in
                                        previewFileTarget = AgentFileReference(path: path, line: line)
                                    },
                                    onApprovalDecision: { aid, dec, optId in
                                        agentStore.sendApprovalDecision(approvalId: aid, decision: dec, taskId: agentState.activeTaskId, runId: msg.runId, optionId: optId)
                                    },
                                    onQuestionAnswer: { qid, ans, cancel in
                                        agentStore.sendQuestionAnswer(questionId: qid, answers: ans, cancelled: cancel, taskId: agentState.activeTaskId, runId: msg.runId)
                                    },
                                    onRollbackCheckpoint: { cid in
                                        agentStore.rollbackCheckpoint(cid)
                                    },
                                    onOpenDiff: { showDiffSheet = true },
                                    onDownloadArtifact: { art in
                                        agentStore.downloadArtifact(artifactId: art.id, path: art.relPath)
                                    },
                                    onEscalateHint: { hint in
                                        let kind = SessionKind.normalize(hint.target)
                                        let cwd = hint.cwd.isEmpty ? (agentState.selectedCwd.isEmpty ? nil : agentState.selectedCwd) : hint.cwd
                                        onEscalate(kind, cwd)
                                    }
                                )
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
        dictation.stop()
        let trimmed = AgentSlashCommand.normalizeSlashInput(promptText)
            .trimmingCharacters(in: .whitespacesAndNewlines)
        if let cmd = AgentSlashCommand(rawValue: trimmed.lowercased()), !agentState.hasReadyAttachments {
            handleSlashCommand(cmd)
            return
        }
        guard (!trimmed.isEmpty || agentState.hasReadyAttachments), agentState.canSendPrompt else { return }
        if agentStore.sendPrompt(trimmed) {
            autoFollowBottom = true
            promptText = ""
        }
    }
}

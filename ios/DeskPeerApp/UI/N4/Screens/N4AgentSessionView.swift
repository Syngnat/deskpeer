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
    @State var stickyScroll = AgentStickyScrollState()
    @State private var pickedPhotoItems: [PhotosPickerItem] = []
    @State private var showFileImporter: Bool = false
    @State private var lastCuedPromptKey: String = ""
    @State private var lastCrewNeedsYouCount: Int = 0

    private var chrome: SessionChromeSnapshot {
        chromeStore.chrome ?? SessionChromeSnapshot(from: engine.state)
    }

    var agentState: AgentSessionState {
        agentStore.state
    }

    var hasWorkspace: Bool {
        !agentState.selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    var activeAgentTitle: String {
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

    var body: some View {
        let snapshot = chrome
        ZStack {
            n4.stageBg.ignoresSafeArea()
            if snapshot.phase == .connected {
                if showWorkspaceHub && agentState.catalogLoaded && !agentState.agents.isEmpty {
                    N4AgentWorkspaceHubView(
                        agentStore: agentStore,
                        onOpenConversation: { item in
                            stickyScroll.resetToBottom()
                            agentStore.openHistory(item)
                            showWorkspaceHub = false
                        },
                        onNewChatInProject: { group in
                            if group.allowed {
                                stickyScroll.resetToBottom()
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
                        onNewConversation: {
                            stickyScroll.resetToBottom()
                            agentStore.newConversation()
                        },
                        onOpenTaskBoard: { showTaskBoardSheet = true },
                        onOpenDiff: {
                            agentStore.clearGitDiffOverride()
                            showDiffSheet = true
                        },
                        onOpenReview: { showCrossReviewSheet = true },
                        onOpenHandoff: { showHandoffSheet = true },
                        onOpenUpgradeSheet: { sheet in
                            if sheet == .crew {
                                agentStore.setCrewSheetOpen(true)
                            } else {
                                upgradeSheet = sheet
                            }
                        },
                        onExportMarkdown: exportTranscriptMarkdown,
                        onSelectApprovalPolicy: { agentStore.setApprovalPolicy($0) },
                        onEscalate: { kind in
                            onEscalate(kind, agentState.selectedCwd.isEmpty ? nil : agentState.selectedCwd)
                        },
                        onDisconnect: onDisconnect
                    )
                    topBannersStack(warning: snapshot.warning)
                    if agentState.interactionMode == .pty {
                        N4AgentPtyView(
                            agentStore: agentStore,
                            activeAgentName: activeAgentTitle,
                            workspaceLabel: activeWorkspaceShort,
                            onOpenModelSheet: { showModelSheet = true }
                        )
                    } else {
                        chatTimeline
                        if agentState.activeCrew != nil {
                            N4AgentCrewDockView(
                                agentState: agentState,
                                onOpenSheet: { agentStore.setCrewSheetOpen(true) },
                                onInspectWorker: { agentStore.inspectCrewWorkerStream($0) },
                                onBackToBrainStream: { agentStore.inspectCrewCoordinatorStream() },
                                onSteerWorker: { worker in
                                    agentStore.setCrewSteerTarget(dispatchId: worker.dispatchId, interrupt: agentState.steerInterrupt)
                                },
                                onPreviewDiffCwd: { wtPath in
                                    agentStore.requestGitDiff(cwdOverride: wtPath)
                                    showDiffSheet = true
                                },
                                onResolveGate: { gateId, res in
                                    agentStore.resolveCrewGate(gateId: gateId, resolution: res)
                                },
                                onWorkerApprovalDecision: { worker, apId, dec, optId in
                                    let tid = worker.backgroundTaskId.isEmpty ? worker.taskId : worker.backgroundTaskId
                                    agentStore.sendApprovalDecision(approvalId: apId, decision: dec, taskId: tid, optionId: optId)
                                },
                                onWorkerQuestionAnswer: { worker, qId, ans, cancel in
                                    let tid = worker.backgroundTaskId.isEmpty ? worker.taskId : worker.backgroundTaskId
                                    agentStore.sendQuestionAnswer(questionId: qId, answers: ans, cancelled: cancel, taskId: tid)
                                },
                                onConfirmOrArmAction: { action in
                                    _ = agentStore.confirmOrArmCrewAction(action)
                                },
                                onDismissFinished: { agentStore.dismissFinishedCrew() }
                            )
                        }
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
                            onSend: { submitPrompt() },
                            onCancel: { agentStore.cancelRun() },
                            onEnqueue: { if agentStore.enqueuePrompt(promptText) { promptText = "" } },
                            onSteer: { if agentStore.steerPrompt(promptText) { promptText = "" } },
                            onSendNow: {
                                let trimmed = promptText.trimmingCharacters(in: .whitespacesAndNewlines)
                                if agentStore.sendPromptNow(trimmed) {
                                    stickyScroll.resetToBottom()
                                    if !trimmed.isEmpty { promptText = "" }
                                }
                            },
                            onRemoveQueued: { agentStore.removeQueuedPrompt(at: $0) },
                            onClearQueue: { agentStore.clearQueuedPrompts() },
                            onToggleWorktree: { agentStore.setUseWorktree($0) },
                            onToggleCrewMode: { agentStore.setCrewModeEnabled($0) },
                            onOpenCrewSheet: { agentStore.setCrewSheetOpen(true) },
                            onToggleSteerInterrupt: { intr in
                                agentStore.setCrewSteerTarget(dispatchId: agentState.steerTargetDispatchId, interrupt: intr)
                            },
                            onClearSteerTarget: { agentStore.setCrewSteerTarget(dispatchId: nil) }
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
        .sheet(isPresented: $showDiffSheet, onDismiss: { agentStore.clearGitDiffOverride() }) {
            N4AgentDiffSheet(agentStore: agentStore) { path, line in
                showDiffSheet = false
                previewFileTarget = AgentFileReference(path: path, line: line)
            }
            .presentationDetents([.medium, .large])
        }
        .sheet(
            isPresented: Binding(
                get: { agentState.crewSheetOpen },
                set: { agentStore.setCrewSheetOpen($0) }
            )
        ) {
            N4AgentCrewSheet(agentStore: agentStore) { cwd in
                agentStore.setCrewSheetOpen(false)
                agentStore.requestGitDiff(cwdOverride: cwd)
                showDiffSheet = true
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
        .onChange(of: AgentLiveProgressHelper.latestPendingPromptCueKey(in: agentState)) { cueKey in
            if let cueKey, !cueKey.isEmpty, cueKey != lastCuedPromptKey {
                lastCuedPromptKey = cueKey
                UINotificationFeedbackGenerator().notificationOccurred(.warning)
            }
        }
        .onChange(of: AgentCrewReducer.effectiveNeedsYouCount(agentState.activeCrew)) { nextCount in
            if AgentCrewReducer.shouldTriggerNeedsYouHaptic(prevCount: lastCrewNeedsYouCount, nextCount: nextCount) {
                UIImpactFeedbackGenerator(style: .light).impactOccurred()
            }
            lastCrewNeedsYouCount = nextCount
        }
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
}

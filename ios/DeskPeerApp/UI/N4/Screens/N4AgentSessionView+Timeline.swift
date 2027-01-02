import DeskPeerCore
import SwiftUI

extension N4AgentSessionView {
    var scrollToken: String {
        let last = agentState.messages.last
        let toolWeight = last?.tools.reduce(0) { $0 + $1.output.count + ($1.status == .running ? 1 : 2) } ?? 0
        return "\(agentState.messages.count):\(last?.text.count ?? 0):\(last?.thinking.count ?? 0):\(last?.tools.count ?? 0):\(toolWeight):\(last?.statusText.count ?? 0):\(last?.activePhase ?? ""):\(last?.isCancelled ?? false):\(last?.approval?.id ?? ""):\(last?.approval?.decision ?? ""):\(last?.question?.id ?? ""):\(last?.question?.status ?? ""):\(last?.error?.count ?? 0):\(last?.isStreaming ?? false)"
    }

    func resolvedBanner(warning: String?) -> (text: String, isError: Bool)? {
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
        if let warn = warning, !warn.isEmpty {
            return (warn, false)
        }
        return nil
    }

    var chatTimeline: some View {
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

    func submitPrompt() {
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

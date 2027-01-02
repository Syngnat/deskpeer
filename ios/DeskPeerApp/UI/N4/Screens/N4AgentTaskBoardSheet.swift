import DeskPeerCore
import SwiftUI

struct N4AgentTaskBoardSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.n4Palette) private var n4
    @ObservedObject var agentStore: SessionAgentStore

    private var st: AgentSessionState { agentStore.state }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: N4TokensGen.spaceS3) {
                    if st.isLoadingTasks {
                        HStack(spacing: N4TokensGen.spaceS2) {
                            ProgressView().tint(n4.focusRing)
                            Text(L10n.t("正在同步主机后台任务…"))
                                .font(.system(size: N4TokensGen.textSm))
                                .foregroundStyle(n4.textSecondary)
                        }
                        .padding(N4TokensGen.spaceS2)
                    }

                    if st.tasks.isEmpty && !st.isLoadingTasks {
                        emptyCard
                    } else {
                        ForEach(st.tasks) { task in
                            taskCard(task)
                        }
                    }
                }
                .padding(N4TokensGen.spaceS4)
            }
            .background(n4.canvasBg.ignoresSafeArea())
            .navigationTitle(L10n.t("后台任务看板"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button {
                        agentStore.requestTaskList()
                    } label: {
                        Image(systemName: "arrow.clockwise")
                            .foregroundStyle(n4.focusRing)
                    }
                    .disabled(st.isLoadingTasks)
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button(L10n.t("关闭")) { dismiss() }
                        .foregroundStyle(n4.textPrimary)
                }
            }
        }
        .preferredColorScheme(n4.dark ? .dark : .light)
        .onAppear {
            agentStore.requestTaskList()
        }
    }

    private var emptyCard: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        return VStack(alignment: .leading, spacing: 6) {
            Text(L10n.t("暂无后台任务"))
                .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                .foregroundStyle(n4.textPrimary)
            Text(L10n.t("发送指令后，任务将在宿主机后台持续运行并支持断线增量回放。"))
                .font(.system(size: N4TokensGen.textXs))
                .foregroundStyle(n4.textMuted)
        }
        .padding(N4TokensGen.spaceS3)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(n4.raisedGradient, in: shape)
        .overlay(shape.strokeBorder(n4.divider, lineWidth: 1))
    }

    private func taskCard(_ task: AgentTaskSummary) -> some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        let isActive = (st.activeTaskId == task.taskId)
        let color = statusColor(task.status)
        let isRunningOrPending = (task.status == AgentCockpitPolicy.taskStatusRunning ||
            task.status == AgentCockpitPolicy.taskStatusAwaitingApproval ||
            task.status == AgentCockpitPolicy.taskStatusAwaitingInput)

        return VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 6) {
                Circle().fill(color).frame(width: 8, height: 8)
                Text(task.agentName.isEmpty ? task.agentId : task.agentName)
                    .font(.system(size: N4TokensGen.textSm, weight: .bold))
                    .foregroundStyle(n4.textPrimary)
                Spacer()
                Text(statusBadgeText(task))
                    .font(.system(size: 11, weight: .bold))
                    .foregroundStyle(color)
                    .padding(.horizontal, 8)
                    .padding(.vertical, 3)
                    .background(color.opacity(0.16), in: Capsule())
            }

            let cleanTitle = AgentTitleSanitizer.sanitize(task.title, conversationId: task.conversationId)
            if !cleanTitle.isEmpty {
                Text(cleanTitle)
                    .font(.system(size: N4TokensGen.textSm))
                    .foregroundStyle(n4.textPrimary)
                    .lineLimit(2)
            }

            Text(task.cwd)
                .font(.system(size: 11, design: .monospaced))
                .foregroundStyle(n4.textMuted)
                .lineLimit(1)
                .truncationMode(.middle)

            if !task.error.isEmpty {
                Text(task.error)
                    .font(.system(size: N4TokensGen.textXs))
                    .foregroundStyle(n4.danger)
                    .lineLimit(2)
            }

            HStack(spacing: 8) {
                Button {
                    if !isActive &&
                        !task.conversationId.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty &&
                        task.crewRole.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() != "worker" {
                        agentStore.openHistory(
                            AgentHistoryItem(
                                agentId: task.agentId,
                                cwd: task.cwd,
                                conversationId: task.conversationId,
                                title: task.title,
                                updatedAt: max(task.updatedAt, task.createdAt)
                            )
                        )
                    } else {
                        agentStore.subscribeToTask(task.taskId, sinceSeq: isActive ? st.lastSeq : 0)
                    }
                    dismiss()
                } label: {
                    Text(isActive ? L10n.t("当前已接入") : L10n.t("切换接入"))
                        .font(.system(size: N4TokensGen.textXs, weight: .bold))
                        .foregroundStyle(isActive ? n4.focusRing : n4.textOnPrimary)
                        .padding(.horizontal, 10)
                        .padding(.vertical, 6)
                        .background(isActive ? n4.focusRing.opacity(0.14) : n4.primaryStart, in: Capsule())
                }
                .buttonStyle(.plain)

                if isRunningOrPending {
                    Button {
                        agentStore.cancelTask(task.taskId)
                    } label: {
                        Text(L10n.t("停止任务"))
                            .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                            .foregroundStyle(n4.warning)
                            .padding(.horizontal, 10)
                            .padding(.vertical, 6)
                            .background(n4.warningSoft, in: Capsule())
                    }
                    .buttonStyle(.plain)
                } else {
                    Button {
                        agentStore.deleteTask(task.taskId)
                    } label: {
                        Text(L10n.t("删除"))
                            .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                            .foregroundStyle(n4.danger)
                            .padding(.horizontal, 10)
                            .padding(.vertical, 6)
                            .background(n4.dangerSoft, in: Capsule())
                    }
                    .buttonStyle(.plain)
                }
            }
        }
        .padding(N4TokensGen.spaceS3)
        .background(n4.raisedGradient, in: shape)
        .overlay(shape.strokeBorder(isActive ? n4.focusRing : n4.divider, lineWidth: isActive ? 1.5 : 1))
    }

    private func statusColor(_ status: String) -> Color {
        switch status.lowercased() {
        case AgentCockpitPolicy.taskStatusRunning:
            return n4.focusRing
        case AgentCockpitPolicy.taskStatusAwaitingApproval, AgentCockpitPolicy.taskStatusAwaitingInput:
            return n4.warning
        case AgentCockpitPolicy.taskStatusDone:
            return n4.success
        case AgentCockpitPolicy.taskStatusError:
            return n4.danger
        default:
            return n4.textMuted
        }
    }

    private func statusBadgeText(_ task: AgentTaskSummary) -> String {
        let base = AgentCockpitPolicy.localizedTaskStatus(task.status)
        if task.status == AgentCockpitPolicy.taskStatusDone && task.changedFiles > 0 {
            return "\(base) +\(task.changedFiles)"
        }
        return base
    }
}

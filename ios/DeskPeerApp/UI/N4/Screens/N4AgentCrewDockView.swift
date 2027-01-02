import DeskPeerCore
import SwiftUI

struct N4AgentCrewToggleButton: View {
    @Environment(\.n4Palette) private var n4
    let active: Bool
    let disabled: Bool
    let onToggle: () -> Void
    let onOpenSheet: () -> Void

    var body: some View {
        Group {
            if active {
                HStack(spacing: 4) {
                    Text("✦")
                        .font(.system(size: N4TokensGen.textXs, weight: .bold))
                    Text(L10n.t("协同"))
                        .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                        .lineLimit(1)
                }
                .foregroundStyle(n4.stageAccent)
                .padding(.horizontal, 9)
                .frame(height: 30)
                .background(n4.stageAccent.opacity(0.16), in: Capsule())
                .overlay(Capsule().strokeBorder(n4.stageAccent, lineWidth: 1))
                .fixedSize()
            } else {
                Text("✦")
                    .font(.system(size: 15, weight: .bold))
                    .foregroundStyle(disabled ? n4.stageMuted.opacity(0.45) : n4.stageMuted)
                    .frame(width: 30, height: 32)
            }
        }
        .contentShape(Rectangle())
        .onTapGesture {
            if !disabled { onToggle() }
        }
        .onLongPressGesture(minimumDuration: 0.45) {
            if !disabled { onOpenSheet() }
        }
        .opacity(disabled ? 0.45 : 1)
        .accessibilityElement(children: .ignore)
        .accessibilityAddTraits(.isButton)
        .accessibilityLabel(active ? L10n.t("智脑协同已开启") : L10n.t("开启智脑协同"))
    }
}

struct N4AgentCrewPoolHeaderBar: View {
    @Environment(\.n4Palette) private var n4
    let agentState: AgentSessionState
    let onOpenCrewSheet: () -> Void

    var body: some View {
        if agentState.crewModeEnabled && agentState.activeCrew == nil {
            let streamCount = AgentCrewReducer.selectableStreamAgents(agentState.agents).count
            let summary = agentState.crewAllowedAgents.isEmpty
                ? L10n.f("智脑协同 · 自动组队 (%ld 可用) · 并发 %ld", streamCount, agentState.crewMaxParallel)
                : L10n.f("智脑协同 · 已选 %ld 个 Agent · 并发 %ld", agentState.crewAllowedAgents.count, agentState.crewMaxParallel)
            Button(action: onOpenCrewSheet) {
                HStack(spacing: 6) {
                    Text("✦")
                        .font(.system(size: N4TokensGen.textXs, weight: .bold))
                        .foregroundStyle(n4.stageAccent)
                    Text(summary)
                        .font(.system(size: N4TokensGen.textXs, weight: .medium))
                        .foregroundStyle(n4.stageText)
                        .lineLimit(1)
                    Spacer(minLength: 4)
                    Text("▾")
                        .font(.system(size: N4TokensGen.textXs, weight: .bold))
                        .foregroundStyle(n4.stageAccent)
                }
                .padding(.horizontal, 10)
                .padding(.vertical, 5)
                .background(n4.stageSurface, in: Capsule())
                .overlay(Capsule().strokeBorder(n4.stageAccent.opacity(0.55), lineWidth: 1))
            }
            .buttonStyle(.plain)
        }
    }
}

struct N4AgentCrewSteerStrip: View {
    @Environment(\.n4Palette) private var n4
    let agentState: AgentSessionState
    let onToggleInterrupt: (Bool) -> Void
    let onClearSteer: () -> Void

    var body: some View {
        if let targetId = agentState.steerTargetDispatchId, !targetId.isEmpty, let crew = agentState.activeCrew {
            let worker = crew.workers.first(where: { $0.dispatchId == targetId })
            let label = worker.map { $0.label.isEmpty ? ($0.agentName.isEmpty ? targetId : $0.agentName) : $0.label } ?? targetId
            let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
            HStack(spacing: 6) {
                Text(L10n.f("正在向 Worker %@ 发送指令", label))
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                    .foregroundStyle(n4.stageWarning)
                    .lineLimit(1)
                Spacer(minLength: 4)
                N4CrewSmallActionPill(
                    label: L10n.t("打断当前轮"),
                    fg: agentState.steerInterrupt ? n4.stageWarning : n4.stageMuted,
                    bg: agentState.steerInterrupt ? n4.stageWarning.opacity(0.18) : n4.stageRaised,
                    borderColor: agentState.steerInterrupt ? n4.stageWarning : n4.stageBorder
                ) {
                    onToggleInterrupt(!agentState.steerInterrupt)
                }
                Button(action: onClearSteer) {
                    Image(systemName: "xmark")
                        .font(.system(size: 11, weight: .bold))
                        .foregroundStyle(n4.stageMuted)
                        .frame(width: 22, height: 22)
                }
                .buttonStyle(.plain)
            }
            .padding(.horizontal, 9)
            .padding(.vertical, 5)
            .background(n4.stageWarning.opacity(0.14), in: shape)
            .overlay(shape.strokeBorder(n4.stageWarning.opacity(0.55), lineWidth: 1))
        }
    }
}

struct N4AgentCrewDockView: View {
    @Environment(\.n4Palette) private var n4
    let agentState: AgentSessionState
    let onOpenSheet: () -> Void
    let onInspectWorker: (AgentCrewWorker) -> Void
    let onBackToBrainStream: () -> Void
    let onSteerWorker: (AgentCrewWorker) -> Void
    let onPreviewDiffCwd: (String) -> Void
    let onResolveGate: (String, String) -> Void
    let onWorkerApprovalDecision: (AgentCrewWorker, String, String, String?) -> Void
    let onWorkerQuestionAnswer: (AgentCrewWorker, String, [AgentQuestionAnswerItem], Bool) -> Void
    let onConfirmOrArmAction: (String) -> Void
    let onDismissFinished: () -> Void

    @State private var expanded: Bool = true

    var body: some View {
        if let crew = agentState.activeCrew {
            let cardShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
            let needsYou = AgentCrewReducer.effectiveNeedsYouCount(crew)
            let isReady = AgentCrewReducer.isCrewReadyToApply(crew)
            let isTerminal = AgentCrewReducer.isCrewTerminal(crew.status)
            let statusColor: Color = (needsYou > 0 || crew.status.caseInsensitiveCompare(AgentCrewPolicy.statusNeedsYou) == .orderedSame)
                ? n4.stageWarning
                : ((isReady || crew.status.caseInsensitiveCompare(AgentCrewPolicy.statusApplied) == .orderedSame)
                    ? n4.stageSuccess
                    : (crew.status.caseInsensitiveCompare(AgentCrewPolicy.statusFailed) == .orderedSame ? n4.stageDanger : n4.stageAccent))

            VStack(alignment: .leading, spacing: 6) {
                headerRow(crew: crew, statusColor: statusColor, isTerminal: isTerminal)

                N4AgentCrewNeedsYouSection(
                    crew: crew,
                    onResolveGate: onResolveGate,
                    onWorkerApprovalDecision: onWorkerApprovalDecision,
                    onWorkerQuestionAnswer: onWorkerQuestionAnswer
                )

                if expanded {
                    expandedDetails(crew: crew)
                }

                if isReady {
                    Rectangle().fill(n4.stageBorder).frame(height: 1)
                    N4CrewReadyActionBar(
                        crew: crew,
                        armedAction: agentState.armedCrewAction,
                        onPreviewTotalDiff: { onPreviewDiffCwd(crew.integrationPath.isEmpty ? crew.cwd : crew.integrationPath) },
                        onConfirmOrArmAction: onConfirmOrArmAction
                    )
                } else if expanded && !isTerminal {
                    let cancelArmed = agentState.armedCrewAction == AgentCrewPolicy.actionCancel
                    HStack {
                        Spacer(minLength: 0)
                        N4CrewSmallActionPill(
                            label: cancelArmed ? L10n.t("再次点击停止") : L10n.t("停止协同"),
                            fg: n4.stageDanger,
                            bg: n4.stageDanger.opacity(cancelArmed ? 0.24 : 0.12),
                            borderColor: n4.stageDanger
                        ) {
                            onConfirmOrArmAction(AgentCrewPolicy.actionCancel)
                        }
                    }
                }
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 8)
            .background(n4.stageSurface, in: cardShape)
            .overlay(cardShape.strokeBorder(statusColor.opacity(0.55), lineWidth: 1))
            .padding(.horizontal, 10)
            .padding(.vertical, 4)
            .background(n4.stageBg)
        }
    }

    private func headerRow(crew: AgentCrewRunSummary, statusColor: Color, isTerminal: Bool) -> some View {
        let brainName = crew.coordinatorName.isEmpty ? (crew.coordinatorId.isEmpty ? "Brain" : crew.coordinatorId) : crew.coordinatorName
        let doneTasks = AgentCrewReducer.completedTaskCount(crew)
        let totalTasks = crew.tasks.count
        let activeTid = agentState.activeTaskId ?? ""
        let viewingWorker = !crew.coordinatorTaskId.isEmpty && !activeTid.isEmpty && activeTid != crew.coordinatorTaskId &&
            crew.workers.contains(where: { $0.backgroundTaskId == activeTid || $0.taskId == activeTid })

        return HStack(spacing: 6) {
            Button(action: onOpenSheet) {
                HStack(spacing: 5) {
                    Text("✦").font(.system(size: N4TokensGen.textSm, weight: .bold)).foregroundStyle(statusColor)
                    Text(brainName).font(.system(size: N4TokensGen.textXs, weight: .bold)).foregroundStyle(n4.stageText).lineLimit(1)
                    Text(AgentCrewPolicy.localizedStatus(crew.status))
                        .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                        .foregroundStyle(statusColor)
                        .lineLimit(1)
                    if totalTasks > 0 {
                        Text(L10n.f("%ld/%ld 完成", doneTasks, totalTasks))
                            .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                            .foregroundStyle(n4.stageMuted)
                            .lineLimit(1)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .buttonStyle(.plain)

            if viewingWorker {
                N4CrewSmallActionPill(
                    label: L10n.t("主脑流"),
                    fg: n4.stageAccent,
                    bg: n4.stageAccent.opacity(0.16),
                    borderColor: n4.stageAccent,
                    action: onBackToBrainStream
                )
            }

            Button(action: onOpenSheet) {
                Image(systemName: "arrow.up.left.and.arrow.down.right")
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundStyle(n4.stageMuted)
                    .frame(width: 26, height: 26)
            }
            .buttonStyle(.plain)
            .accessibilityLabel(L10n.t("展开协同面板"))

            Button { expanded.toggle() } label: {
                Image(systemName: expanded ? "chevron.up" : "chevron.down")
                    .font(.system(size: 12, weight: .semibold))
                    .foregroundStyle(n4.stageMuted)
                    .frame(width: 26, height: 26)
            }
            .buttonStyle(.plain)

            if isTerminal {
                Button(action: onDismissFinished) {
                    Image(systemName: "xmark")
                        .font(.system(size: 11, weight: .bold))
                        .foregroundStyle(n4.stageMuted)
                        .frame(width: 24, height: 24)
                }
                .buttonStyle(.plain)
            }
        }
    }

    @ViewBuilder
    private func expandedDetails(crew: AgentCrewRunSummary) -> some View {
        if !crew.statusNote.isEmpty || !crew.error.isEmpty {
            Text(crew.error.isEmpty ? crew.statusNote : crew.error)
                .font(.system(size: N4TokensGen.textXs))
                .foregroundStyle(crew.error.isEmpty ? n4.stageMuted : n4.stageDanger)
                .lineLimit(2)
        }
        if !crew.workers.isEmpty {
            ScrollView {
                VStack(spacing: 5) {
                    ForEach(crew.workers) { worker in
                        N4CrewDockWorkerRow(
                            worker: worker,
                            onInspect: { onInspectWorker(worker) },
                            onSteer: { onSteerWorker(worker) },
                            onDiff: { onPreviewDiffCwd(worker.worktreePath) }
                        )
                    }
                }
            }
            .frame(maxHeight: 155)
        }
        if !crew.conflictFiles.isEmpty {
            Text(L10n.f("预集成存在 %ld 个冲突文件：%@", crew.conflictFiles.count, crew.conflictFiles.prefix(3).joined(separator: ", ")))
                .font(.system(size: N4TokensGen.textXs))
                .foregroundStyle(n4.stageDanger)
                .lineLimit(2)
        }
    }
}

private struct N4CrewDockWorkerRow: View {
    @Environment(\.n4Palette) private var n4
    let worker: AgentCrewWorker
    let onInspect: () -> Void
    let onSteer: () -> Void
    let onDiff: () -> Void

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        let dotColor: Color = (!worker.error.isEmpty || worker.outcome.caseInsensitiveCompare("failed") == .orderedSame)
            ? n4.stageDanger
            : (worker.lifecycle.caseInsensitiveCompare(AgentCrewPolicy.workerRunning) == .orderedSame
                ? n4.stageAccent
                : (worker.lifecycle.caseInsensitiveCompare(AgentCrewPolicy.workerDormant) == .orderedSame ? n4.stageWarning : n4.stageSuccess))
        let title = [worker.label.isEmpty ? worker.dispatchId : worker.label, worker.agentName.isEmpty ? worker.agentId : worker.agentName]
            .filter { !$0.isEmpty }
            .joined(separator: " · ")
        let note = !worker.error.isEmpty ? worker.error : (worker.progressNote.isEmpty ? worker.latestMail : worker.progressNote)

        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 6) {
                Circle().fill(dotColor).frame(width: 7, height: 7)
                Text(title)
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                    .foregroundStyle(n4.stageText)
                    .lineLimit(1)
                Spacer(minLength: 4)
                if worker.changedFiles > 0 || worker.additions > 0 || worker.deletions > 0 {
                    Text("+\(worker.additions)/-\(worker.deletions)")
                        .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                        .foregroundStyle(n4.stageMuted)
                }
            }
            if !note.isEmpty {
                Text(note)
                    .font(.system(size: N4TokensGen.textXs))
                    .foregroundStyle(worker.error.isEmpty ? n4.stageMuted : n4.stageDanger)
                    .lineLimit(1)
            }
            N4AgentWrapLayout(spacing: 6, lineSpacing: 4) {
                if !worker.backgroundTaskId.isEmpty || !worker.taskId.isEmpty {
                    N4CrewSmallActionPill(label: L10n.t("查看"), fg: n4.stageAccent, bg: n4.stageAccent.opacity(0.14), borderColor: n4.stageAccent.opacity(0.55), action: onInspect)
                }
                if worker.lifecycle.caseInsensitiveCompare(AgentCrewPolicy.workerExited) != .orderedSame {
                    N4CrewSmallActionPill(label: L10n.t("转向"), fg: n4.stageWarning, bg: n4.stageWarning.opacity(0.14), borderColor: n4.stageWarning.opacity(0.55), action: onSteer)
                }
                if !worker.worktreePath.isEmpty {
                    N4CrewSmallActionPill(label: "Diff", fg: n4.stageText, bg: n4.stageSurface, borderColor: n4.stageBorder, action: onDiff)
                }
            }
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 6)
        .background(n4.stageRaised, in: shape)
        .overlay(shape.strokeBorder(n4.stageBorder, lineWidth: 1))
    }
}

struct N4CrewReadyActionBar: View {
    @Environment(\.n4Palette) private var n4
    let crew: AgentCrewRunSummary
    let armedAction: String
    let onPreviewTotalDiff: () -> Void
    let onConfirmOrArmAction: (String) -> Void

    var body: some View {
        let applyArmed = armedAction == AgentCrewPolicy.actionApplyIntegration
        let discardArmed = armedAction == AgentCrewPolicy.actionDiscard
        VStack(alignment: .leading, spacing: 6) {
            Text(L10n.f("%ld 个文件变更 · +%ld / -%ld", crew.totalChangedFiles, crew.totalAdditions, crew.totalDeletions))
                .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                .foregroundStyle(n4.stageMuted)
            N4AgentWrapLayout(spacing: 6, lineSpacing: 6) {
                N4CrewSmallActionPill(label: L10n.t("预览总 Diff"), fg: n4.stageText, bg: n4.stageRaised, borderColor: n4.stageBorder, action: onPreviewTotalDiff)
                N4CrewSmallActionPill(
                    label: applyArmed ? L10n.t("再次点击应用") : L10n.t("应用到主工作区"),
                    fg: n4.stageAccentText,
                    bg: applyArmed ? n4.stageWarning : n4.stageSuccess,
                    borderColor: applyArmed ? n4.stageWarning : n4.stageSuccess
                ) {
                    onConfirmOrArmAction(AgentCrewPolicy.actionApplyIntegration)
                }
                N4CrewSmallActionPill(
                    label: discardArmed ? L10n.t("再次点击放弃") : L10n.t("放弃协同分支"),
                    fg: n4.stageDanger,
                    bg: n4.stageDanger.opacity(discardArmed ? 0.24 : 0.14),
                    borderColor: n4.stageDanger
                ) {
                    onConfirmOrArmAction(AgentCrewPolicy.actionDiscard)
                }
            }
        }
    }
}

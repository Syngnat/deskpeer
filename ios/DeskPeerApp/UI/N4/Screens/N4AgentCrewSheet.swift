import DeskPeerCore
import SwiftUI

struct N4AgentCrewSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.n4Palette) private var n4
    @ObservedObject var agentStore: SessionAgentStore
    var onOpenDiffForCwd: (String) -> Void = { _ in }

    private var st: AgentSessionState { agentStore.state }
    private var streamAgents: [AgentDescriptor] { AgentCrewReducer.selectableStreamAgents(st.agents) }

    private var brainName: String {
        if let ag = st.selectedAgent, !ag.name.isEmpty { return ag.name }
        return st.selectedAgentId.isEmpty ? "AI Agent" : st.selectedAgentId
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: N4TokensGen.spaceS3) {
                    Text(L10n.t("多 CLI 自动分工 · 独立 Git Worktree 预集成 · 休眠零空转 Token"))
                        .font(.system(size: N4TokensGen.textXs))
                        .foregroundStyle(n4.stageMuted)

                    modeSwitchCard
                    poolSection
                    maxParallelSection
                    activeCrewSection
                    historySection
                }
                .padding(N4TokensGen.spaceS4)
            }
            .background(n4.stageSurface.ignoresSafeArea())
            .navigationTitle(L10n.t("智脑协同"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button {
                        agentStore.requestCrewList()
                    } label: {
                        Image(systemName: "arrow.clockwise")
                            .foregroundStyle(n4.stageAccent)
                    }
                    .accessibilityLabel(L10n.t("刷新"))
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button(L10n.t("关闭")) {
                        agentStore.setCrewSheetOpen(false)
                        dismiss()
                    }
                    .foregroundStyle(n4.stageText)
                }
            }
        }
        .preferredColorScheme(n4.dark ? .dark : .light)
        .onAppear {
            if st.supportsCrew {
                agentStore.requestCrewList()
            }
        }
    }

    private var modeSwitchCard: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        return HStack(spacing: 10) {
            VStack(alignment: .leading, spacing: 2) {
                Text(L10n.t("启用当前对话智脑协同"))
                    .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                    .foregroundStyle(n4.stageText)
                Text(L10n.f("主脑：%@", brainName))
                    .font(.system(size: N4TokensGen.textXs))
                    .foregroundStyle(n4.stageAccent)
            }
            Spacer(minLength: 4)
            Toggle(
                "",
                isOn: Binding(
                    get: { st.crewModeEnabled },
                    set: { agentStore.setCrewModeEnabled($0) }
                )
            )
            .labelsHidden()
            .tint(n4.stageAccent)
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 10)
        .background(n4.stageRaised, in: shape)
        .overlay(shape.strokeBorder(n4.stageBorder, lineWidth: 1))
    }

    private var poolSection: some View {
        let isAuto = st.crewAllowedAgents.isEmpty
        return VStack(alignment: .leading, spacing: 6) {
            Text(L10n.t("Worker 协同池"))
                .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                .foregroundStyle(n4.stageText)
            N4AgentWrapLayout(spacing: 6, lineSpacing: 6) {
                N4CrewSmallActionPill(
                    label: L10n.t("自动组队"),
                    fg: isAuto ? n4.stageAccentText : n4.stageText,
                    bg: isAuto ? n4.stageAccent : n4.stageRaised,
                    borderColor: isAuto ? n4.stageAccent : n4.stageBorder
                ) {
                    agentStore.setCrewAllowedAgents([])
                }
                ForEach(streamAgents, id: \.id) { ag in
                    let selected = st.crewAllowedAgents.contains(ag.id)
                    N4CrewSmallActionPill(
                        label: ag.name.isEmpty ? ag.id : ag.name,
                        fg: selected ? n4.stageAccent : n4.stageText,
                        bg: selected ? n4.stageAccent.opacity(0.16) : n4.stageRaised,
                        borderColor: selected ? n4.stageAccent : n4.stageBorder
                    ) {
                        agentStore.toggleCrewAllowedAgent(ag.id)
                    }
                }
            }
        }
    }

    private var maxParallelSection: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(L10n.t("最大并发 Worker"))
                .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                .foregroundStyle(n4.stageText)
            N4AgentWrapLayout(spacing: 8, lineSpacing: 6) {
                ForEach(1...6, id: \.self) { count in
                    let active = st.crewMaxParallel == count
                    N4CrewSmallActionPill(
                        label: "\(count)",
                        fg: active ? n4.stageAccentText : n4.stageText,
                        bg: active ? n4.stageAccent : n4.stageRaised,
                        borderColor: active ? n4.stageAccent : n4.stageBorder
                    ) {
                        agentStore.setCrewMaxParallel(count)
                    }
                }
            }
        }
    }

    @ViewBuilder
    private var activeCrewSection: some View {
        if let crew = st.activeCrew {
            Divider().background(n4.stageBorder)
            Text(crew.objective.isEmpty ? AgentCrewPolicy.localizedStatus(crew.status) : crew.objective)
                .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                .foregroundStyle(n4.stageText)

            if !crew.tasks.isEmpty {
                Text(L10n.f("DAG 子任务 (%ld)", crew.tasks.count))
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                    .foregroundStyle(n4.stageMuted)
                VStack(spacing: 4) {
                    ForEach(crew.tasks) { task in
                        taskRow(task)
                    }
                }
            }

            if !crew.workers.isEmpty {
                Text(L10n.f("Worker 实例 (%ld)", crew.workers.count))
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                    .foregroundStyle(n4.stageMuted)
                VStack(spacing: 6) {
                    ForEach(crew.workers) { worker in
                        workerCard(worker)
                    }
                }
            }

            if AgentCrewReducer.isCrewReadyToApply(crew) {
                N4CrewReadyActionBar(
                    crew: crew,
                    armedAction: st.armedCrewAction,
                    onPreviewTotalDiff: {
                        onOpenDiffForCwd(crew.integrationPath.isEmpty ? crew.cwd : crew.integrationPath)
                    },
                    onConfirmOrArmAction: { action in
                        _ = agentStore.confirmOrArmCrewAction(action)
                    }
                )
            }
        }
    }

    private func taskRow(_ task: AgentCrewTask) -> some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        let isDone = task.status.caseInsensitiveCompare(AgentCrewPolicy.taskCompleted) == .orderedSame
        return HStack(spacing: 6) {
            Text(task.title.isEmpty ? task.taskId : task.title)
                .font(.system(size: N4TokensGen.textXs, weight: .medium))
                .foregroundStyle(n4.stageText)
                .lineLimit(1)
            Spacer(minLength: 4)
            if task.circuitBroken {
                Text(L10n.t("熔断"))
                    .font(.system(size: N4TokensGen.textXs, weight: .bold))
                    .foregroundStyle(n4.stageDanger)
            }
            Text(AgentCrewPolicy.localizedTaskStatus(task.status))
                .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                .foregroundStyle(isDone ? n4.stageSuccess : n4.stageMuted)
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 6)
        .background(n4.stageRaised, in: shape)
        .overlay(shape.strokeBorder(n4.stageBorder, lineWidth: 1))
    }

    private func workerCard(_ worker: AgentCrewWorker) -> some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        let running = worker.lifecycle.caseInsensitiveCompare(AgentCrewPolicy.workerExited) != .orderedSame
        let title = "\(worker.label.isEmpty ? worker.dispatchId : worker.label) · \(worker.agentName.isEmpty ? worker.agentId : worker.agentName)"
        return VStack(alignment: .leading, spacing: 5) {
            HStack {
                Text(title)
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                    .foregroundStyle(n4.stageText)
                    .lineLimit(1)
                Spacer(minLength: 4)
                Text("+\(worker.additions)/-\(worker.deletions)")
                    .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                    .foregroundStyle(n4.stageMuted)
            }
            N4AgentWrapLayout(spacing: 6, lineSpacing: 4) {
                if !worker.backgroundTaskId.isEmpty || !worker.taskId.isEmpty {
                    N4CrewSmallActionPill(label: L10n.t("查看"), fg: n4.stageAccent, bg: n4.stageAccent.opacity(0.14), borderColor: n4.stageAccent) {
                        agentStore.inspectCrewWorkerStream(worker)
                        agentStore.setCrewSheetOpen(false)
                        dismiss()
                    }
                }
                if running {
                    N4CrewSmallActionPill(label: L10n.t("转向"), fg: n4.stageWarning, bg: n4.stageWarning.opacity(0.14), borderColor: n4.stageWarning) {
                        agentStore.setCrewSteerTarget(dispatchId: worker.dispatchId, interrupt: st.steerInterrupt)
                        agentStore.setCrewSheetOpen(false)
                        dismiss()
                    }
                    N4CrewSmallActionPill(label: L10n.t("停止 Worker"), fg: n4.stageDanger, bg: n4.stageDanger.opacity(0.14), borderColor: n4.stageDanger) {
                        agentStore.sendCrewAction(AgentCrewPolicy.actionStopWorker, dispatchId: worker.dispatchId)
                    }
                }
                if !worker.worktreePath.isEmpty {
                    N4CrewSmallActionPill(label: "Diff", fg: n4.stageText, bg: n4.stageSurface, borderColor: n4.stageBorder) {
                        onOpenDiffForCwd(worker.worktreePath)
                    }
                }
            }
        }
        .padding(8)
        .background(n4.stageRaised, in: shape)
        .overlay(shape.strokeBorder(n4.stageBorder, lineWidth: 1))
    }

    @ViewBuilder
    private var historySection: some View {
        if st.crewHistory.count > 1 || (st.activeCrew == nil && !st.crewHistory.isEmpty) {
            Divider().background(n4.stageBorder)
            Text(L10n.t("最近协同记录"))
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .foregroundStyle(n4.stageMuted)
            ForEach(st.crewHistory.prefix(8)) { item in
                let isCurrent = item.crewId == st.activeCrew?.crewId
                let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
                Button {
                    agentStore.selectActiveCrew(item.crewId)
                } label: {
                    HStack {
                        Text(item.objective.isEmpty ? item.crewId : item.objective)
                            .font(.system(size: N4TokensGen.textXs))
                            .foregroundStyle(n4.stageText)
                            .lineLimit(1)
                        Spacer(minLength: 4)
                        Text(AgentCrewPolicy.localizedStatus(item.status))
                            .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                            .foregroundStyle(n4.stageAccent)
                    }
                    .padding(.horizontal, 10)
                    .padding(.vertical, 7)
                    .background(isCurrent ? n4.stageAccent.opacity(0.14) : n4.stageRaised, in: shape)
                    .overlay(shape.strokeBorder(isCurrent ? n4.stageAccent : n4.stageBorder, lineWidth: 1))
                }
                .buttonStyle(.plain)
            }
        }
    }
}

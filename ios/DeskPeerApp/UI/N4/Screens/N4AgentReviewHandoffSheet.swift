import DeskPeerCore
import SwiftUI

struct N4AgentHandoffSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.n4Palette) private var n4
    @ObservedObject var agentStore: SessionAgentStore

    @State private var targetAgentId: String = ""
    @State private var noteText: String = ""

    private var st: AgentSessionState { agentStore.state }

    private var candidateAgents: [AgentDescriptor] {
        st.agents.filter { $0.isSelectable && $0.supportsStream && $0.id != st.selectedAgentId }
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: N4TokensGen.spaceS3) {
                    DeskPeerSectionLabel(text: L10n.t("选择接力 AI Agent"))
                    if candidateAgents.isEmpty {
                        Text(L10n.t("暂无其他可用的对话型 AI Agent。"))
                            .font(.system(size: N4TokensGen.textSm))
                            .foregroundStyle(n4.textMuted)
                    } else {
                        ForEach(candidateAgents) { agent in
                            let selected = (targetAgentId == agent.id)
                            let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
                            Button {
                                targetAgentId = agent.id
                            } label: {
                                HStack {
                                    VStack(alignment: .leading, spacing: 2) {
                                        Text(agent.name.isEmpty ? agent.id : agent.name)
                                            .font(.system(size: N4TokensGen.textSm, weight: .bold))
                                            .foregroundStyle(n4.textPrimary)
                                        if !agent.version.isEmpty {
                                            Text(agent.version)
                                                .font(.system(size: 11, design: .monospaced))
                                                .foregroundStyle(n4.textMuted)
                                        }
                                    }
                                    Spacer()
                                    if selected {
                                        Image(systemName: "checkmark.circle.fill")
                                            .foregroundStyle(n4.success)
                                    }
                                }
                                .padding(N4TokensGen.spaceS3)
                                .background(n4.raisedGradient, in: shape)
                                .overlay(shape.strokeBorder(selected ? n4.focusRing : n4.divider, lineWidth: 1))
                            }
                            .buttonStyle(.plain)
                        }
                    }

                    DeskPeerSectionLabel(text: L10n.t("交接备注（可选）"))
                    DeskPeerFieldChrome(label: L10n.t("补充上下文或接力指令"), focused: false) {
                        TextField(L10n.t("例如：请继续排查单测失败并修复…"), text: $noteText, axis: .vertical)
                            .lineLimit(2...5)
                            .font(.system(size: N4TokensGen.textSm))
                    }

                    Button {
                        agentStore.handoffAgent(targetAgentId: targetAgentId, prompt: noteText)
                        dismiss()
                    } label: {
                        Text(L10n.t("确认交接"))
                            .font(.system(size: N4TokensGen.textSm, weight: .bold))
                            .foregroundStyle(n4.textOnPrimary)
                            .frame(maxWidth: .infinity, minHeight: 42)
                            .background(n4.primaryStart, in: RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous))
                    }
                    .buttonStyle(.plain)
                    .disabled(targetAgentId.isEmpty)
                    .opacity(targetAgentId.isEmpty ? 0.45 : 1.0)
                }
                .padding(N4TokensGen.spaceS4)
            }
            .background(n4.canvasBg.ignoresSafeArea())
            .navigationTitle(L10n.t("多 Agent 任务交接"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button(L10n.t("关闭")) { dismiss() }
                        .foregroundStyle(n4.textPrimary)
                }
            }
        }
        .preferredColorScheme(n4.dark ? .dark : .light)
        .onAppear {
            if targetAgentId.isEmpty {
                targetAgentId = candidateAgents.first?.id ?? ""
            }
        }
    }
}

struct N4AgentCrossReviewSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.n4Palette) private var n4
    @ObservedObject var agentStore: SessionAgentStore

    @State private var reviewerAgentId: String = ""
    @State private var checkedFindingIds: Set<String> = []

    private var st: AgentSessionState { agentStore.state }

    private var reviewerCandidates: [AgentDescriptor] {
        st.agents.filter { $0.isSelectable && $0.supportsStream && $0.id != st.selectedAgentId }
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: N4TokensGen.spaceS3) {
                    controlsHeader
                    if let err = st.reviewError, !err.isEmpty {
                        Text(err)
                            .font(.system(size: N4TokensGen.textSm))
                            .foregroundStyle(n4.danger)
                            .padding(N4TokensGen.spaceS3)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .background(n4.dangerSoft, in: RoundedRectangle(cornerRadius: N4TokensGen.radiusSm))
                    }
                    if st.isRunningReview {
                        HStack(spacing: N4TokensGen.spaceS2) {
                            ProgressView().tint(n4.focusRing)
                            Text(L10n.t("正在运行交叉代码审查…"))
                                .font(.system(size: N4TokensGen.textSm))
                                .foregroundStyle(n4.textSecondary)
                        }
                        .padding(N4TokensGen.spaceS2)
                    } else if let review = st.reviewResult {
                        reviewBody(review)
                    }
                }
                .padding(N4TokensGen.spaceS4)
            }
            .background(n4.canvasBg.ignoresSafeArea())
            .navigationTitle(L10n.t("对抗性交叉审查"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button(L10n.t("关闭")) { dismiss() }
                        .foregroundStyle(n4.textPrimary)
                }
            }
        }
        .preferredColorScheme(n4.dark ? .dark : .light)
        .onAppear {
            if reviewerAgentId.isEmpty {
                reviewerAgentId = reviewerCandidates.first?.id ?? ""
            }
            if let findings = st.reviewResult?.findings, checkedFindingIds.isEmpty {
                checkedFindingIds = Set(findings.map(\.id))
            }
        }
        .onChange(of: st.reviewResult) { newVal in
            if let findings = newVal?.findings {
                checkedFindingIds = Set(findings.map(\.id))
            }
        }
    }

    private var controlsHeader: some View {
        VStack(alignment: .leading, spacing: 8) {
            if !reviewerCandidates.isEmpty {
                Picker(L10n.t("审查 Agent"), selection: $reviewerAgentId) {
                    ForEach(reviewerCandidates) { ag in
                        Text(ag.name.isEmpty ? ag.id : ag.name).tag(ag.id)
                    }
                }
                .pickerStyle(.menu)
            }
            Button {
                agentStore.runCrossReview(reviewerAgentId: reviewerAgentId.isEmpty ? nil : reviewerAgentId)
            } label: {
                Text(st.isRunningReview ? L10n.t("审查中…") : L10n.t("对当前变更发起交叉审查"))
                    .font(.system(size: N4TokensGen.textSm, weight: .bold))
                    .foregroundStyle(n4.textOnPrimary)
                    .frame(maxWidth: .infinity, minHeight: 40)
                    .background(n4.primaryStart, in: RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous))
            }
            .buttonStyle(.plain)
            .disabled(st.isRunningReview)
        }
    }

    private func reviewBody(_ review: AgentReviewResult) -> some View {
        VStack(alignment: .leading, spacing: N4TokensGen.spaceS2) {
            if !review.summary.isEmpty {
                Text(review.summary)
                    .font(.system(size: N4TokensGen.textSm))
                    .foregroundStyle(n4.textPrimary)
            }
            if review.findings.isEmpty && !review.rawOutput.isEmpty {
                Text(review.rawOutput)
                    .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                    .foregroundStyle(n4.textSecondary)
                    .padding(N4TokensGen.spaceS2)
                    .background(n4.raisedGradient, in: RoundedRectangle(cornerRadius: N4TokensGen.radiusSm))
            } else {
                ForEach(review.findings) { item in
                    findingRow(item)
                }
                if !review.findings.isEmpty {
                    let selected = review.findings.filter { checkedFindingIds.contains($0.id) }
                    Button {
                        let summaryLines = selected.map { f in
                            let loc = f.file.isEmpty ? "" : " (\(f.file)\(f.line > 0 ? ":\(f.line)" : ""))"
                            return "- [\(f.severity)] \(f.title)\(loc): \(f.detail)"
                        }.joined(separator: "\n")
                        let prompt = L10n.f("请修复以下交叉审查发现的问题：\n%@", summaryLines)
                        _ = agentStore.sendPrompt(prompt)
                        dismiss()
                    } label: {
                        Text(L10n.f("修复所选（%ld 项）", selected.count))
                            .font(.system(size: N4TokensGen.textSm, weight: .bold))
                            .foregroundStyle(n4.textOnPrimary)
                            .frame(maxWidth: .infinity, minHeight: 42)
                            .background(n4.primaryStart, in: RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous))
                    }
                    .buttonStyle(.plain)
                    .disabled(selected.isEmpty || !st.canSendPrompt)
                    .opacity((selected.isEmpty || !st.canSendPrompt) ? 0.45 : 1.0)
                }
            }
        }
    }

    private func findingRow(_ item: AgentReviewFinding) -> some View {
        let checked = checkedFindingIds.contains(item.id)
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        return Button {
            if checked { checkedFindingIds.remove(item.id) } else { checkedFindingIds.insert(item.id) }
        } label: {
            HStack(alignment: .top, spacing: 8) {
                Image(systemName: checked ? "checkmark.square.fill" : "square")
                    .font(.system(size: 16))
                    .foregroundStyle(checked ? n4.focusRing : n4.textMuted)
                VStack(alignment: .leading, spacing: 3) {
                    HStack(spacing: 6) {
                        Text(item.severity.uppercased())
                            .font(.system(size: 10, weight: .bold, design: .monospaced))
                            .foregroundStyle(n4.warning)
                        Text(item.title)
                            .font(.system(size: N4TokensGen.textXs, weight: .bold))
                            .foregroundStyle(n4.textPrimary)
                    }
                    if !item.file.isEmpty {
                        Text("\(item.file)\(item.line > 0 ? ":\(item.line)" : "")")
                            .font(.system(size: 11, design: .monospaced))
                            .foregroundStyle(n4.focusRing)
                    }
                    if !item.detail.isEmpty {
                        Text(item.detail)
                            .font(.system(size: N4TokensGen.textXs))
                            .foregroundStyle(n4.textSecondary)
                    }
                }
                Spacer()
            }
            .padding(N4TokensGen.spaceS2)
            .background(n4.raisedGradient, in: shape)
            .overlay(shape.strokeBorder(checked ? n4.focusRing : n4.divider, lineWidth: 1))
        }
        .buttonStyle(.plain)
    }
}

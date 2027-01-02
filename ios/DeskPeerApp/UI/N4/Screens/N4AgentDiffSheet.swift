import DeskPeerCore
import SwiftUI

struct N4AgentDiffSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.n4Palette) private var n4
    @ObservedObject var agentStore: SessionAgentStore
    let onOpenFile: (String, Int) -> Void

    @State private var expandedFiles: Set<String> = []
    @State private var showAllLinesFiles: Set<String> = []
    @State private var confirmRevertPath: String? = nil
    private static let defaultFileLineCap = 200

    private var st: AgentSessionState { agentStore.state }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: N4TokensGen.spaceS3) {
                    if let err = st.diffError, !err.isEmpty {
                        diffBanner(text: err, isError: true)
                    }
                    if st.isLoadingDiff {
                        HStack(spacing: N4TokensGen.spaceS2) {
                            ProgressView().tint(n4.focusRing)
                            Text(L10n.t("正在获取工作区变更差异…"))
                                .font(.system(size: N4TokensGen.textSm))
                                .foregroundStyle(n4.textSecondary)
                        }
                        .padding(N4TokensGen.spaceS3)
                    } else if let diff = st.latestDiff {
                        diffSummaryHeader(diff)
                        if diff.isGitRepo {
                            N4AgentGitActionsPanel(agentStore: agentStore)
                        }
                        if !diff.isGitRepo {
                            diffBanner(text: L10n.t("当前目录不是 Git 仓库，无变更差异可展示。"), isError: false)
                        } else if diff.files.isEmpty {
                            diffBanner(text: L10n.t("当前工作区干净，暂无未提交变更。"), isError: false)
                        } else {
                            ForEach(diff.files) { file in
                                diffFileCard(file)
                            }
                        }
                    } else {
                        diffBanner(text: L10n.t("暂无 Git 差异数据，点击右上角刷新。"), isError: false)
                    }
                }
                .padding(N4TokensGen.spaceS4)
            }
            .background(n4.canvasBg.ignoresSafeArea())
            .navigationTitle(L10n.t("代码变更差异"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button {
                        agentStore.requestGitDiff()
                        agentStore.requestGitStatus()
                    } label: {
                        Image(systemName: "arrow.clockwise")
                            .foregroundStyle(n4.focusRing)
                    }
                    .disabled(st.isLoadingDiff)
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button(L10n.t("关闭")) { dismiss() }
                        .foregroundStyle(n4.textPrimary)
                }
            }
        }
        .preferredColorScheme(n4.dark ? .dark : .light)
        .confirmationDialog(
            L10n.t("还原此文件到修改前？"),
            isPresented: Binding(
                get: { confirmRevertPath != nil },
                set: { if !$0 { confirmRevertPath = nil } }
            ),
            titleVisibility: .visible
        ) {
            if let path = confirmRevertPath {
                Button(L10n.t("确认还原"), role: .destructive) {
                    agentStore.revertGitFile(path: path)
                    confirmRevertPath = nil
                }
            }
            Button(L10n.t("取消"), role: .cancel) {
                confirmRevertPath = nil
            }
        }
        .onAppear {
            if !st.isLoadingDiff {
                agentStore.requestGitDiff()
            }
            agentStore.requestGitStatus()
            if let first = st.latestDiff?.files.first {
                expandedFiles.insert(first.path)
            }
        }
    }

    private func diffBanner(text: String, isError: Bool) -> some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        return Text(text)
            .font(.system(size: N4TokensGen.textSm))
            .foregroundStyle(isError ? n4.danger : n4.textSecondary)
            .padding(N4TokensGen.spaceS3)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(
                Group {
                    if isError {
                        shape.fill(n4.dangerSoft)
                    } else {
                        shape.fill(n4.raisedGradient)
                    }
                }
            )
            .overlay(shape.strokeBorder(isError ? n4.danger.opacity(0.35) : n4.divider, lineWidth: 1))
    }

    private func diffSummaryHeader(_ diff: AgentGitDiff) -> some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        return HStack(spacing: N4TokensGen.spaceS2) {
            if !diff.branch.isEmpty {
                Label(diff.branch, systemImage: "arrow.triangle.branch")
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold, design: .monospaced))
                    .foregroundStyle(n4.focusRing)
            }
            Spacer()
            Text(L10n.f("%ld 个文件", diff.totalFiles))
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .foregroundStyle(n4.textSecondary)
            Text("+\(diff.totalAdditions)")
                .font(.system(size: N4TokensGen.textXs, weight: .bold, design: .monospaced))
                .foregroundStyle(n4.success)
            Text("-\(diff.totalDeletions)")
                .font(.system(size: N4TokensGen.textXs, weight: .bold, design: .monospaced))
                .foregroundStyle(n4.danger)
        }
        .padding(N4TokensGen.spaceS3)
        .background(n4.raisedGradient, in: shape)
        .overlay(shape.strokeBorder(n4.divider, lineWidth: 1))
    }

    private func diffFileCard(_ file: AgentGitFileDiff) -> some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        let expanded = expandedFiles.contains(file.path)
        return VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 6) {
                Button {
                    if expanded { expandedFiles.remove(file.path) } else { expandedFiles.insert(file.path) }
                } label: {
                    HStack(spacing: 6) {
                        Text(file.status)
                            .font(.system(size: 11, weight: .bold, design: .monospaced))
                            .foregroundStyle(statusColor(file.status))
                            .frame(width: 18, height: 18)
                            .background(statusColor(file.status).opacity(0.16), in: RoundedRectangle(cornerRadius: 4))
                        Text(file.path)
                            .font(.system(size: N4TokensGen.textXs, weight: .semibold, design: .monospaced))
                            .foregroundStyle(n4.textPrimary)
                            .lineLimit(1)
                            .truncationMode(.middle)
                        Spacer(minLength: 4)
                        Text("+\(file.additions) -\(file.deletions)")
                            .font(.system(size: 11, design: .monospaced))
                            .foregroundStyle(n4.textMuted)
                        Image(systemName: expanded ? "chevron.up" : "chevron.down")
                            .font(.system(size: 10, weight: .semibold))
                            .foregroundStyle(n4.textMuted)
                    }
                }
                .buttonStyle(.plain)

                Button {
                    onOpenFile(file.path, max(1, file.hunks.first?.newStart ?? 1))
                } label: {
                    Image(systemName: "doc.text")
                        .font(.system(size: 12, weight: .semibold))
                        .foregroundStyle(n4.focusRing)
                        .frame(width: 28, height: 28)
                }
                .buttonStyle(.plain)
                .accessibilityLabel(L10n.t("预览文件"))

                let isStaged = st.gitStatus?.stagedFiles.contains(file.path) == true
                Button {
                    agentStore.stageGitFile(path: file.path, staged: !isStaged)
                } label: {
                    Text(isStaged ? L10n.t("取消暂存") : L10n.t("暂存"))
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(n4.focusRing)
                        .padding(.horizontal, 8)
                        .padding(.vertical, 4)
                        .background(n4.grooveStart, in: Capsule())
                }
                .buttonStyle(.plain)
                .disabled(st.gitActionBusy)

                Button {
                    confirmRevertPath = file.path
                } label: {
                    Text(L10n.t("还原"))
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(n4.danger)
                        .padding(.horizontal, 8)
                        .padding(.vertical, 4)
                        .background(n4.dangerSoft, in: Capsule())
                }
                .buttonStyle(.plain)
            }
            .padding(N4TokensGen.spaceS2)

            if expanded {
                Divider().background(n4.divider)
                if file.binary {
                    Text(L10n.t("二进制文件变更，无法文本对比。"))
                        .font(.system(size: N4TokensGen.textXs))
                        .foregroundStyle(n4.textMuted)
                        .padding(N4TokensGen.spaceS2)
                } else if file.hunks.isEmpty {
                    Text(L10n.t("暂无行级差异内容。"))
                        .font(.system(size: N4TokensGen.textXs))
                        .foregroundStyle(n4.textMuted)
                        .padding(N4TokensGen.spaceS2)
                } else {
                    let totalLines = file.hunks.reduce(0) { $0 + $1.lines.count }
                    let showAll = showAllLinesFiles.contains(file.path) || totalLines <= Self.defaultFileLineCap
                    let displayedHunks = showAll ? file.hunks : cappedHunks(file.hunks, limit: Self.defaultFileLineCap)
                    ScrollView(.horizontal, showsIndicators: true) {
                        VStack(alignment: .leading, spacing: 0) {
                            ForEach(Array(displayedHunks.enumerated()), id: \.offset) { _, hunk in
                                hunkView(hunk)
                            }
                        }
                        .padding(.vertical, 6)
                    }
                    .background(n4.stageBg)
                    if !showAll {
                        Button {
                            showAllLinesFiles.insert(file.path)
                        } label: {
                            Text(L10n.f("展开全部 %ld 行", totalLines))
                                .font(.system(size: 11, weight: .semibold))
                                .foregroundStyle(n4.focusRing)
                                .frame(maxWidth: .infinity, alignment: .center)
                                .padding(.vertical, 7)
                                .background(n4.stageRaised)
                        }
                        .buttonStyle(.plain)
                    }
                }
            }
        }
        .clipShape(shape)
        .background(n4.raisedGradient, in: shape)
        .overlay(shape.strokeBorder(n4.divider, lineWidth: 1))
    }

    private func hunkView(_ hunk: AgentGitDiffHunk) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            if !hunk.header.isEmpty {
                Text(hunk.header)
                    .font(.system(size: 11, weight: .semibold, design: .monospaced))
                    .foregroundStyle(n4.stageAccent)
                    .padding(.horizontal, 8)
                    .padding(.vertical, 3)
            }
            ForEach(Array(hunk.lines.enumerated()), id: \.offset) { _, line in
                let isAdd = line.hasPrefix("+")
                let isDel = line.hasPrefix("-")
                Text(line)
                    .font(.system(size: 11, design: .monospaced))
                    .foregroundStyle(isAdd ? n4.stageSuccess : (isDel ? n4.stageDanger : n4.stageText))
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, 8)
                    .padding(.vertical, 1)
                    .background(isAdd ? n4.stageSuccess.opacity(0.14) : (isDel ? n4.stageDanger.opacity(0.14) : Color.clear))
            }
        }
    }

    private func cappedHunks(_ hunks: [AgentGitDiffHunk], limit: Int) -> [AgentGitDiffHunk] {
        var remaining = max(1, limit)
        var out: [AgentGitDiffHunk] = []
        for hunk in hunks {
            guard remaining > 0 else { break }
            if hunk.lines.count <= remaining {
                out.append(hunk)
                remaining -= hunk.lines.count
            } else {
                var partial = hunk
                partial.lines = Array(hunk.lines.prefix(remaining))
                out.append(partial)
                remaining = 0
            }
        }
        return out
    }

    private func statusColor(_ status: String) -> Color {
        switch status.uppercased() {
        case "A", "?": return n4.success
        case "D": return n4.danger
        default: return n4.warning
        }
    }
}

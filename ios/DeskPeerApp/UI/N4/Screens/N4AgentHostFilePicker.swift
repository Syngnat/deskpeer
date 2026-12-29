import DeskPeerCore
import SwiftUI

struct N4AgentAttachMenuButton: View {
    @Environment(\.n4Palette) private var n4
    let agentState: AgentSessionState
    let enabled: Bool
    let onOpenLocalFiles: () -> Void
    let onBrowseHostFiles: (String?, Bool) -> Void
    let onAttachHostFile: (AgentHostEntry) -> Void
    @State private var showHostFilesSheet = false

    var body: some View {
        Menu {
            Button(action: onOpenLocalFiles) {
                Label(L10n.t("本机文件（控制端）"), systemImage: "doc")
            }
            Button {
                showHostFilesSheet = true
                onBrowseHostFiles(agentState.selectedCwd, false)
            } label: {
                Label(L10n.t("远端电脑文件（被控端）"), systemImage: "desktopcomputer")
            }
        } label: {
            Image(systemName: "paperclip")
                .font(.system(size: 15, weight: .medium))
                .foregroundStyle(enabled ? n4.stageMuted : n4.stageMuted.opacity(0.45))
                .frame(width: 30, height: 32)
        }
        .disabled(!enabled)
        .accessibilityLabel(L10n.t("选择文件"))
        .sheet(isPresented: $showHostFilesSheet) {
            N4AgentHostFileSheet(
                agentState: agentState,
                onBrowse: onBrowseHostFiles,
                onAttach: onAttachHostFile,
                onDismiss: { showHostFilesSheet = false }
            )
            .presentationDetents([.medium, .large])
            .presentationDragIndicator(.visible)
        }
    }
}

private struct N4AgentHostFileSheet: View {
    @Environment(\.n4Palette) private var n4
    let agentState: AgentSessionState
    let onBrowse: (String?, Bool) -> Void
    let onAttach: (AgentHostEntry) -> Void
    let onDismiss: () -> Void
    @State private var query = ""

    private var hasAllDisks: Bool {
        agentState.hostBrowseRoots.contains { $0.kind == "all" || $0.id == "all_disks" }
    }

    private var canGoUp: Bool {
        !agentState.hostBrowsePath.isEmpty && (!agentState.hostBrowseParent.isEmpty || hasAllDisks)
    }

    private var attachedPaths: Set<String> {
        Set(agentState.pendingAttachments.filter { !$0.hostPath.isEmpty && $0.ready && ($0.error ?? "").isEmpty }.map(\.hostPath))
    }

    private var attachingPaths: Set<String> {
        Set(agentState.pendingAttachments.filter { !$0.hostPath.isEmpty && $0.uploading }.map(\.hostPath))
    }

    private var filteredEntries: [AgentHostEntry] {
        let q = query.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !q.isEmpty else { return agentState.hostBrowseEntries }
        return agentState.hostBrowseEntries.filter { $0.name.localizedCaseInsensitiveContains(q) }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            headerBar
            if !agentState.hostBrowseRoots.isEmpty {
                rootsBar
            }
            pathBar
            filterBar
            if let err = agentState.hostBrowseError, !err.isEmpty {
                errorRow(err)
            }
            entryList
        }
        .padding(.horizontal, N4TokensGen.spaceS4)
        .padding(.top, N4TokensGen.spaceS4)
        .padding(.bottom, N4TokensGen.spaceS3)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .background(n4.stageBg)
        .preferredColorScheme(n4.dark ? .dark : .light)
        .onChange(of: agentState.hostBrowsePath) { _ in
            query = ""
        }
    }

    private var headerBar: some View {
        HStack(spacing: 8) {
            Image(systemName: "desktopcomputer")
                .font(.system(size: 15, weight: .semibold))
                .foregroundStyle(n4.stageAccent)
            Text(L10n.t("远端电脑文件（被控端）"))
                .font(.system(size: N4TokensGen.textMd, weight: .bold))
                .foregroundStyle(n4.stageText)
                .lineLimit(1)
            Spacer(minLength: 4)
            Button {
                onBrowse(agentState.hostBrowsePath.isEmpty ? nil : agentState.hostBrowsePath, agentState.hostBrowsePath.isEmpty)
            } label: {
                Image(systemName: "arrow.clockwise")
                    .font(.system(size: 14, weight: .medium))
                    .foregroundStyle(n4.stageText)
                    .frame(width: 30, height: 30)
                    .background(n4.stageRaised, in: RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous))
            }
            .buttonStyle(.plain)
            .accessibilityLabel(L10n.t("刷新"))

            Button(action: onDismiss) {
                Text(L10n.t("完成"))
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                    .foregroundStyle(n4.stageAccentText)
                    .padding(.horizontal, 12)
                    .padding(.vertical, 6)
                    .background(n4.stageAccent, in: Capsule())
            }
            .buttonStyle(.plain)
        }
    }

    private var rootsBar: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 6) {
                ForEach(agentState.hostBrowseRoots) { root in
                    let isAll = root.kind == "all" || root.id == "all_disks"
                    let active = (isAll && agentState.hostBrowsePath.isEmpty) ||
                        (!isAll && !root.path.isEmpty && root.path.caseInsensitiveCompare(agentState.hostBrowsePath) == .orderedSame)
                    Button {
                        onBrowse(root.path.isEmpty ? nil : root.path, isAll)
                    } label: {
                        Text(localizedRootLabel(root))
                            .font(.system(size: N4TokensGen.textXs, weight: active ? .semibold : .medium))
                            .foregroundStyle(active ? n4.stageAccentText : n4.stageText)
                            .padding(.horizontal, 10)
                            .padding(.vertical, 6)
                            .background(active ? n4.stageAccent : n4.stageRaised, in: Capsule())
                            .overlay(Capsule().strokeBorder(active ? n4.stageAccent : n4.stageBorder, lineWidth: 1))
                    }
                    .buttonStyle(.plain)
                }
            }
        }
    }

    private var pathBar: some View {
        HStack(spacing: 8) {
            Button {
                if !agentState.hostBrowseParent.isEmpty {
                    onBrowse(agentState.hostBrowseParent, false)
                } else {
                    onBrowse(nil, true)
                }
            } label: {
                Image(systemName: "arrow.up")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(canGoUp ? n4.stageText : n4.stageMuted)
                    .frame(width: 32, height: 32)
                    .background(n4.stageRaised, in: RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous))
                    .overlay(RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous).strokeBorder(n4.stageBorder, lineWidth: 1))
            }
            .buttonStyle(.plain)
            .disabled(!canGoUp)
            .accessibilityLabel(L10n.t("上一级"))

            HStack(spacing: 6) {
                Image(systemName: "folder")
                    .font(.system(size: 12))
                    .foregroundStyle(n4.stageMuted)
                Text(agentState.hostBrowsePath.isEmpty ? L10n.t("全部磁盘") : agentState.hostBrowsePath)
                    .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                    .foregroundStyle(n4.stageText)
                    .lineLimit(1)
                    .truncationMode(.middle)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, 10)
            .padding(.vertical, 8)
            .background(n4.stageRaised, in: RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous).strokeBorder(n4.stageBorder, lineWidth: 1))
        }
    }

    private var filterBar: some View {
        HStack(spacing: 8) {
            Image(systemName: "magnifyingglass")
                .font(.system(size: 13))
                .foregroundStyle(n4.stageMuted)
            TextField(L10n.t("筛选当前目录中的文件…"), text: $query)
                .font(.system(size: N4TokensGen.textSm))
                .foregroundStyle(n4.stageText)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 8)
        .background(n4.stageRaised, in: RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous).strokeBorder(n4.stageBorder, lineWidth: 1))
    }

    private func errorRow(_ message: String) -> some View {
        HStack(spacing: 8) {
            Image(systemName: "exclamationmark.triangle.fill")
                .font(.system(size: 13))
                .foregroundStyle(n4.stageDanger)
            Text(message)
                .font(.system(size: N4TokensGen.textXs))
                .foregroundStyle(n4.stageDanger)
                .fixedSize(horizontal: false, vertical: true)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(10)
        .background(n4.stageDanger.opacity(0.14), in: RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous).strokeBorder(n4.stageDanger, lineWidth: 1))
    }

    @ViewBuilder
    private var entryList: some View {
        if agentState.isLoadingHostBrowse && agentState.hostBrowseEntries.isEmpty {
            VStack {
                Spacer()
                ProgressView().tint(n4.stageAccent)
                Spacer()
            }
            .frame(maxWidth: .infinity)
        } else if filteredEntries.isEmpty {
            Text(query.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? L10n.t("当前目录为空。") : L10n.t("没有匹配的文件。"))
                .font(.system(size: N4TokensGen.textSm))
                .foregroundStyle(n4.stageMuted)
                .padding(.vertical, 20)
        } else {
            ScrollView {
                LazyVStack(spacing: 6) {
                    ForEach(filteredEntries) { entry in
                        entryRow(entry)
                    }
                }
            }
        }
    }

    private func entryRow(_ entry: AgentHostEntry) -> some View {
        let isAttached = attachedPaths.contains(entry.path)
        let isAttaching = attachingPaths.contains(entry.path)
        let iconName = entry.isDir ? "folder.fill" : (entry.isImage ? "photo" : "doc")
        return Button {
            if entry.isDir {
                onBrowse(entry.path, false)
            } else if !isAttached && !isAttaching {
                onAttach(entry)
            }
        } label: {
            HStack(spacing: 10) {
                Image(systemName: iconName)
                    .font(.system(size: 15))
                    .foregroundStyle(entry.isDir ? n4.stageAccent : n4.stageMuted)
                    .frame(width: 20)
                VStack(alignment: .leading, spacing: 2) {
                    Text(entry.name)
                        .font(.system(size: N4TokensGen.textSm, weight: .medium))
                        .foregroundStyle(n4.stageText)
                        .lineLimit(1)
                        .truncationMode(.middle)
                    if !entry.isDir && entry.size > 0 {
                        Text(AgentAttachmentHelper.formatCompactFileSize(entry.size))
                            .font(.system(size: N4TokensGen.textXs))
                            .foregroundStyle(n4.stageMuted)
                    }
                }
                Spacer(minLength: 4)
                if entry.isDir {
                    Image(systemName: "chevron.right")
                        .font(.system(size: 12, weight: .semibold))
                        .foregroundStyle(n4.stageMuted)
                } else if isAttached {
                    Text(L10n.t("已添加"))
                        .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                        .foregroundStyle(n4.stageSuccess)
                } else if isAttaching {
                    ProgressView().tint(n4.stageAccent).controlSize(.mini)
                } else {
                    Text(L10n.t("附加"))
                        .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                        .foregroundStyle(n4.stageAccent)
                        .padding(.horizontal, 8)
                        .padding(.vertical, 3)
                        .background(n4.stageAccent.opacity(0.14), in: Capsule())
                }
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 9)
            .background(n4.stageRaised, in: RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous).strokeBorder(isAttached ? n4.stageAccent : n4.stageBorder, lineWidth: 1))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    private func localizedRootLabel(_ root: AgentHostRoot) -> String {
        switch root.id.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "workspace": return L10n.t("当前工作区")
        case "all_disks": return L10n.t("全部磁盘")
        case "desktop": return L10n.t("桌面")
        case "downloads": return L10n.t("下载")
        case "documents": return L10n.t("文档")
        case "pictures": return L10n.t("图片")
        case "home": return L10n.t("主目录")
        default: return root.label.isEmpty ? root.path : root.label
        }
    }
}

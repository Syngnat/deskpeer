import DeskPeerCore
import PhotosUI
import SwiftUI
import UIKit
import UniformTypeIdentifiers

extension N4AgentSessionView {
    @ViewBuilder
    func topBannersStack(warning: String?) -> some View {
        VStack(spacing: 0) {
            if let needsYou = AgentBackgroundStatusHelper.backgroundNeedsYouBanner(in: agentState) {
                backgroundNeedsYouBannerRow(needsYou)
            }
            if let banner = resolvedBanner(warning: warning) {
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
        }
    }

    func backgroundNeedsYouBannerRow(_ item: AgentNeedsYouBannerItem) -> some View {
        let baseText = item.isAwaitingApproval
            ? L10n.f("后台对话“%@”等待审批", item.title)
            : L10n.f("后台对话“%@”等待回复", item.title)
        let display = item.totalCount > 1 ? "\(baseText) (+\(item.totalCount - 1))" : baseText
        return HStack(spacing: N4TokensGen.spaceS2) {
            Image(systemName: "bell.badge.fill")
                .font(.system(size: 13, weight: .semibold))
                .foregroundStyle(n4.stageWarning)
            Text(display)
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .foregroundStyle(n4.stageText)
                .lineLimit(2)
            Spacer(minLength: 4)
            Button {
                switchToBackgroundNeedsYou(item)
            } label: {
                Text(L10n.t("切换处理"))
                    .font(.system(size: N4TokensGen.textXs, weight: .bold))
                    .foregroundStyle(n4.stageWarning)
                    .padding(.horizontal, 10)
                    .padding(.vertical, 5)
                    .background(n4.stageWarning.opacity(0.16), in: Capsule())
                    .overlay(Capsule().strokeBorder(n4.stageWarning.opacity(0.55), lineWidth: 1))
                    .fixedSize()
            }
            .buttonStyle(.plain)
        }
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.vertical, N4TokensGen.spaceS2)
        .background(n4.stageRaised)
        .overlay(alignment: .bottom) { Rectangle().fill(n4.stageBorder).frame(height: 1) }
    }

    private func switchToBackgroundNeedsYou(_ item: AgentNeedsYouBannerItem) {
        showWorkspaceHub = false
        stickyScroll.resetToBottom()
        if !item.conversationId.isEmpty {
            agentStore.openHistory(
                AgentHistoryItem(
                    agentId: item.agentId,
                    cwd: item.cwd,
                    conversationId: item.conversationId,
                    title: item.title,
                    updatedAt: item.updatedAt
                )
            )
        } else {
            if !item.agentId.isEmpty && item.agentId != agentState.selectedAgentId {
                agentStore.selectAgent(item.agentId)
            }
            if !item.cwd.isEmpty && !AgentPathHelper.pathsEqual(item.cwd, agentState.selectedCwd) {
                agentStore.selectWorkspace(item.cwd)
            }
            agentStore.subscribeToTask(item.taskId, sinceSeq: 0)
        }
    }

    func bannerView(text: String, isError: Bool) -> some View {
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

    var emptyWorkspaceBanner: some View {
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

    func statusBannerRow(text: String) -> some View {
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

    func cockpitNoticeBanner(text: String) -> some View {
        HStack(spacing: N4TokensGen.spaceS2) {
            Image(systemName: "checkmark.circle.fill")
                .font(.system(size: 13, weight: .semibold))
                .foregroundStyle(n4.stageSuccess)
            Text(text)
                .font(.system(size: N4TokensGen.textXs, weight: .medium))
                .foregroundStyle(n4.stageText)
                .lineLimit(2)
            Spacer(minLength: 4)
            Button {
                agentStore.clearCockpitNotice()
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

    func handleSlashCommand(_ cmd: AgentSlashCommand) {
        promptText = ""
        switch cmd {
        case .diff:
            agentStore.requestGitDiff()
            agentStore.requestGitStatus()
            showDiffSheet = true
        case .test:
            _ = agentStore.sendPrompt(L10n.t("请运行当前工作区的测试套件并汇报结果。"))
            stickyScroll.resetToBottom()
        case .undo:
            if let lastCp = agentState.messages.last(where: { !$0.checkpointId.isEmpty })?.checkpointId {
                agentStore.rollbackCheckpoint(lastCp)
            } else {
                agentStore.showCockpitNotice(L10n.t("当前对话尚无已记录的检查点。"))
            }
        case .status:
            agentStore.requestTaskList()
            showTaskBoardSheet = true
        case .screenshot:
            agentStore.requestHostSnapshot()
        case .review:
            showCrossReviewSheet = true
        case .handoff:
            showHandoffSheet = true
        case .crew:
            agentStore.setCrewModeEnabled(true)
            agentStore.setCrewSheetOpen(true)
        }
    }

    func loadPickedPhotos(_ items: [PhotosPickerItem]) {
        Task {
            for (idx, item) in items.enumerated() {
                guard let data = try? await item.loadTransferable(type: Data.self), !data.isEmpty else {
                    await MainActor.run {
                        agentStore.reportAttachmentError(L10n.t("无法读取所选图片。"))
                    }
                    continue
                }
                if Int64(data.count) > AgentPolicy.maxAttachmentBytes {
                    await MainActor.run {
                        agentStore.reportAttachmentError(L10n.t("单个附件不能超过 20 MB。"))
                    }
                    continue
                }
                let contentType = item.supportedContentTypes.first
                let ext = contentType?.preferredFilenameExtension ?? "jpg"
                let mime = contentType?.preferredMIMEType ?? "image/jpeg"
                let name = "photo-\(Int(Date().timeIntervalSince1970))-\(idx + 1).\(ext)"
                if items.count == 1, let uiImg = UIImage(data: data) {
                    await MainActor.run {
                        pendingAnnotation = N4AgentPendingImageAnnotation(image: uiImg, fileName: name, mimeType: mime)
                    }
                } else {
                    await MainActor.run {
                        agentStore.uploadAttachment(name: name, mimeType: mime, data: data)
                    }
                }
            }
        }
    }

    func loadPickedFiles(_ urls: [URL]) {
        Task.detached(priority: .userInitiated) {
            for url in urls {
                let accessed = url.startAccessingSecurityScopedResource()
                defer { if accessed { url.stopAccessingSecurityScopedResource() } }
                let attrs = try? url.resourceValues(forKeys: [.fileSizeKey, .contentTypeKey, .isDirectoryKey])
                if attrs?.isDirectory == true { continue }
                if let size = attrs?.fileSize, Int64(size) > AgentPolicy.maxAttachmentBytes {
                    await MainActor.run {
                        agentStore.reportAttachmentError(L10n.t("单个附件不能超过 20 MB。"))
                    }
                    continue
                }
                guard let data = try? Data(contentsOf: url, options: .mappedIfSafe) else {
                    await MainActor.run {
                        agentStore.reportAttachmentError(L10n.t("无法读取所选文件。"))
                    }
                    continue
                }
                let name = url.lastPathComponent.isEmpty ? "attachment" : url.lastPathComponent
                let mime = attrs?.contentType?.preferredMIMEType ?? ""
                await MainActor.run {
                    agentStore.uploadAttachment(name: name, mimeType: mime, data: data)
                }
            }
        }
    }

    @ViewBuilder
    func upgradeSheetView(_ sheet: N4AgentUpgradeSheet) -> some View {
        switch sheet {
        case .manage:
            N4AgentManageSheet(agentStore: agentStore)
        case .arena:
            N4AgentArenaSheet(agentStore: agentStore)
        case .context:
            N4AgentContextSheet(agentStore: agentStore)
        case .crew:
            N4AgentCrewSheet(agentStore: agentStore) { cwd in
                upgradeSheet = nil
                agentStore.requestGitDiff(cwdOverride: cwd)
                showDiffSheet = true
            }
        }
    }

    func exportTranscriptMarkdown() {
        let md = agentStore.formatTranscriptMarkdown()
        guard !md.isEmpty else { return }
        UIPasteboard.general.string = md
        agentStore.showCockpitNotice(L10n.t("对话记录已导出为 Markdown 并复制"))
    }
}

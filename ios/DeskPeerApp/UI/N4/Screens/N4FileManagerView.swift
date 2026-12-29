import DeskPeerCore
import SwiftUI
import UIKit
import UniformTypeIdentifiers

struct N4FileManagerView: View {
    let presentation: N4FileManagerPresentation
    let engine: WebRTCSessionEngine
    @ObservedObject var chromeStore: SessionChromeStore
    @ObservedObject var fileStore: SessionFileManagerStore
    let telemetry: SessionTelemetryStore
    let onRetryWithTurn: () -> Void
    let onDisconnect: () -> Void

    @Environment(\.n4Palette) private var n4
    @Environment(\.horizontalSizeClass) private var horizontalSizeClass
    @Environment(\.scenePhase) private var scenePhase

    @State private var activeNarrowTab: FilePaneSide = .remote
    @State private var showFileImporter = false
    @State private var importAutoUpload = false
    @State private var activeSheet: FileManagerSheet?
    @State private var deletePrompt: N4FileManagerDeletePrompt?

    private var chrome: SessionChromeSnapshot {
        chromeStore.chrome ?? SessionChromeSnapshot(from: engine.state)
    }

    var body: some View {
        let snapshot = chrome
        ZStack {
            n4.stageBg.ignoresSafeArea()
            if snapshot.phase != .connected {
                N4SessionLifecycleOverlay(
                    chrome: snapshot,
                    onRetryWithTurn: {
                        if case .overlay(let onClose) = presentation { onClose() }
                        onRetryWithTurn()
                    },
                    onExit: {
                        if case .overlay(let onClose) = presentation { onClose() }
                        onDisconnect()
                    }
                )
            } else {
                connectedBody(chrome: snapshot)
            }
        }
        .preferredColorScheme(n4.dark ? .dark : .light)
        .onAppear {
            fileStore.prepare()
            if presentation.isStandalone {
                AppOrientationController.shared.resetToDefault()
            }
        }
        .onDisappear {
            if presentation.isStandalone {
                AppOrientationController.shared.resetToDefault()
            }
        }
        .onChange(of: scenePhase) { phase in
            if presentation.isStandalone {
                engine.setBackgrounded(phase != .active)
            }
        }
        .background(
            Color.clear
                .fileImporter(
                    isPresented: $showFileImporter,
                    allowedContentTypes: [.item],
                    allowsMultipleSelection: true
                ) { result in
                    if case .success(let urls) = result {
                        fileStore.importLocalFiles(urls: urls, autoUpload: importAutoUpload)
                    }
                }
        )
        .sheet(item: $activeSheet) { sheet in
            switch sheet {
            case .name(let prompt):
                N4FileManagerNameSheet(
                    prompt: prompt,
                    onCancel: { activeSheet = nil },
                    onSubmit: { value in
                        handleNamePromptSubmit(prompt: prompt, value: value)
                        activeSheet = nil
                    }
                )
                .presentationDetents([.height(260), .medium])
            case .share(let item):
                ActivityShareView(fileURL: item.fileURL)
            }
        }
        .alert(
            L10n.t("确认删除"),
            isPresented: Binding(
                get: { deletePrompt != nil },
                set: { if !$0 { deletePrompt = nil } }
            ),
            presenting: deletePrompt
        ) { prompt in
            Button(L10n.t("取消"), role: .cancel) { deletePrompt = nil }
            Button(L10n.t("删除"), role: .destructive) {
                if prompt.isRemote {
                    fileStore.deleteRemote(paths: prompt.paths)
                } else {
                    fileStore.deleteLocal(paths: prompt.paths)
                }
                deletePrompt = nil
            }
        } message: { prompt in
            Text(L10n.f("确定要永久删除选中的 %ld 个项目吗？此操作无法撤销。", prompt.paths.count))
        }
    }

    private func connectedBody(chrome: SessionChromeSnapshot) -> some View {
        let fm = fileStore.state
        let remoteTitle = fm.remoteDeviceName.isEmpty
            ? (chrome.targetName.isEmpty ? L10n.t("远端设备") : chrome.targetName)
            : fm.remoteDeviceName
        let canTransfer = fm.fsReady && fm.filesChannelReady && chrome.permissions.files
        let canMutateRemote = fm.fsReady && chrome.permissions.files

        return VStack(spacing: 0) {
            N4FileManagerTopBar(
                telemetry: telemetry,
                targetName: chrome.targetName,
                presentation: presentation,
                onDisconnect: onDisconnect
            )

            bannerStrip(fm: fm, warning: chrome.warning)

            GeometryReader { geo in
                let isDualPane = horizontalSizeClass == .regular || geo.size.width >= 680
                let paneWidth = isDualPane ? (geo.size.width - 1) / 2 : geo.size.width
                let showModTime = paneWidth >= 420
                if isDualPane {
                    HStack(spacing: 0) {
                        localPaneView(fm: fm, transferEnabled: canTransfer, showModTime: showModTime)
                            .frame(maxWidth: .infinity, maxHeight: .infinity)
                        Rectangle().fill(n4.stageBorder).frame(width: 1)
                        remotePaneView(fm: fm, remoteTitle: remoteTitle, transferEnabled: canTransfer, canMutate: canMutateRemote, showModTime: showModTime)
                            .frame(maxWidth: .infinity, maxHeight: .infinity)
                    }
                } else {
                    VStack(spacing: 0) {
                        narrowTabSwitcher(fm: fm, remoteTitle: remoteTitle)
                        ZStack {
                            localPaneView(fm: fm, transferEnabled: canTransfer, showModTime: showModTime)
                                .frame(maxWidth: .infinity, maxHeight: .infinity)
                                .opacity(activeNarrowTab == .local ? 1 : 0)
                                .allowsHitTesting(activeNarrowTab == .local)
                                .accessibilityHidden(activeNarrowTab != .local)
                            remotePaneView(fm: fm, remoteTitle: remoteTitle, transferEnabled: canTransfer, canMutate: canMutateRemote, showModTime: showModTime)
                                .frame(maxWidth: .infinity, maxHeight: .infinity)
                                .opacity(activeNarrowTab == .remote ? 1 : 0)
                                .allowsHitTesting(activeNarrowTab == .remote)
                                .accessibilityHidden(activeNarrowTab != .remote)
                        }
                    }
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)

            N4FileManagerQueueBar(
                queue: fm.queue,
                canResume: canTransfer,
                onToggleExpanded: { fileStore.setQueueExpanded(!fm.queue.expanded) },
                onClearCompleted: { fileStore.clearCompletedTransfers() },
                onCancelJob: { fileStore.cancelTransfer(id: $0) },
                onResumeJob: { fileStore.resumeTransfer(id: $0) },
                onResumeAll: { fileStore.resumeAllTransfers() }
            )
        }
    }

    @ViewBuilder
    private func bannerStrip(fm: FileManagerState, warning: String?) -> some View {
        if let err = fm.bannerError, !err.isEmpty {
            bannerRow(icon: "exclamationmark.triangle.fill", text: err, tint: n4.stageDanger) {
                fileStore.dismissBanner()
            }
        } else if let notice = fm.bannerNotice, !notice.isEmpty {
            bannerRow(icon: "checkmark.circle.fill", text: notice, tint: n4.stageAccent) {
                fileStore.dismissBanner()
            }
        } else if let warning, !warning.isEmpty {
            bannerRow(icon: "exclamationmark.circle", text: warning, tint: n4.stageWarning) {
                engine.clearWarning()
            }
        }
    }

    private func bannerRow(icon: String, text: String, tint: Color, onDismiss: @escaping () -> Void) -> some View {
        HStack(spacing: N4TokensGen.spaceS2) {
            Image(systemName: icon)
                .font(.system(size: 13, weight: .semibold))
                .foregroundStyle(tint)
            Text(text)
                .font(.system(size: N4TokensGen.textXs, weight: .medium))
                .foregroundStyle(n4.stageText)
                .lineLimit(2)
            Spacer(minLength: 4)
            Button(action: onDismiss) {
                Image(systemName: "xmark")
                    .font(.system(size: 12, weight: .semibold))
                    .foregroundStyle(n4.stageMuted)
                    .frame(width: 26, height: 26)
            }
            .buttonStyle(.plain)
        }
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.vertical, 7)
        .background(tint.opacity(0.14))
        .overlay(alignment: .bottom) {
            Rectangle().fill(tint.opacity(0.32)).frame(height: 1)
        }
    }

    private func narrowTabSwitcher(fm: FileManagerState, remoteTitle: String) -> some View {
        let grooveShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        let tabShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        return HStack(spacing: 4) {
            narrowTabButton(
                title: L10n.t("本机文件"),
                badgeCount: fm.local.selectedPaths.count,
                selected: activeNarrowTab == .local,
                shape: tabShape
            ) { activeNarrowTab = .local }

            narrowTabButton(
                title: remoteTitle,
                badgeCount: fm.remote.selectedPaths.count,
                selected: activeNarrowTab == .remote,
                shape: tabShape
            ) { activeNarrowTab = .remote }
        }
        .padding(4)
        .background(n4.stageBg, in: grooveShape)
        .overlay(grooveShape.stroke(n4.stageBorder, lineWidth: 1))
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.vertical, 6)
        .background(n4.stageSurface)
        .overlay(alignment: .bottom) {
            Rectangle().fill(n4.stageBorder).frame(height: 1)
        }
    }

    private func narrowTabButton(
        title: String,
        badgeCount: Int,
        selected: Bool,
        shape: RoundedRectangle,
        action: @escaping () -> Void
    ) -> some View {
        Button(action: action) {
            HStack(spacing: 6) {
                Text(title)
                    .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                    .lineLimit(1)
                if badgeCount > 0 {
                    Text("\(badgeCount)")
                        .font(.system(size: N4TokensGen.textXs, weight: .semibold, design: .monospaced))
                        .padding(.horizontal, 6)
                        .padding(.vertical, 1)
                        .background(selected ? n4.stageBg.opacity(0.24) : n4.stageAccent.opacity(0.18), in: Capsule())
                }
            }
            .foregroundStyle(selected ? n4.stageAccentText : n4.stageMuted)
            .frame(maxWidth: .infinity, minHeight: 34)
            .background(selected ? n4.stageAccent : Color.clear, in: shape)
        }
        .buttonStyle(.plain)
    }

    private func localPaneView(fm: FileManagerState, transferEnabled: Bool, showModTime: Bool) -> some View {
        N4FileManagerPane(
            side: .local,
            title: L10n.t("本机文件"),
            pane: fm.local,
            breadcrumbs: LocalSandboxFS.buildBreadcrumbs(for: fm.local.currentPath),
            transferEnabled: transferEnabled,
            canMutate: true,
            showModTime: showModTime,
            onSelectRoot: { fileStore.loadLocalDir($0) },
            onGoUp: { fileStore.goUpLocalDir() },
            onSelectBreadcrumb: { fileStore.loadLocalDir($0) },
            onFilterChange: { fileStore.setLocalFilter($0) },
            onRefresh: { fileStore.refreshLocalDir() },
            onToggleSelectAll: { fileStore.toggleLocalSelectAll() },
            onToggleSelection: { fileStore.toggleLocalSelection($0) },
            onOpenDirectory: { fileStore.loadLocalDir($0.path) },
            onPrimaryTransfer: {
                if fm.local.selectedPaths.isEmpty {
                    importAutoUpload = true
                    showFileImporter = true
                } else {
                    fileStore.uploadSelectedLocal()
                }
            },
            onImportLocal: {
                importAutoUpload = false
                showFileImporter = true
            },
            onCreateFolder: {
                activeSheet = .name(N4FileManagerNamePrompt(
                    action: .createLocalDir,
                    title: L10n.t("新建本机文件夹"),
                    placeholder: L10n.t("输入文件夹名称"),
                    initialValue: ""
                ))
            },
            onRenameSingle: { entry in
                activeSheet = .name(N4FileManagerNamePrompt(
                    action: .renameLocal(path: entry.path),
                    title: L10n.t("重命名"),
                    placeholder: L10n.t("输入新名称"),
                    initialValue: entry.name
                ))
            },
            onDeleteSelected: { paths in
                deletePrompt = N4FileManagerDeletePrompt(isRemote: false, paths: paths)
            },
            onShareLocalFile: { entry in
                activeSheet = .share(N4FileManagerShareItem(fileURL: URL(fileURLWithPath: entry.path)))
            }
        )
    }

    private func remotePaneView(fm: FileManagerState, remoteTitle: String, transferEnabled: Bool, canMutate: Bool, showModTime: Bool) -> some View {
        N4FileManagerPane(
            side: .remote,
            title: remoteTitle,
            pane: fm.remote,
            breadcrumbs: fm.remote.breadcrumbs(allLabel: L10n.t("全部")),
            transferEnabled: transferEnabled,
            canMutate: canMutate,
            showModTime: showModTime,
            onSelectRoot: { fileStore.listRemoteDir($0) },
            onGoUp: { fileStore.goUpRemoteDir() },
            onSelectBreadcrumb: { fileStore.listRemoteDir($0) },
            onFilterChange: { fileStore.setRemoteFilter($0) },
            onRefresh: { fileStore.refreshRemoteDir() },
            onToggleSelectAll: { fileStore.toggleRemoteSelectAll() },
            onToggleSelection: { fileStore.toggleRemoteSelection($0) },
            onOpenDirectory: { fileStore.listRemoteDir($0.path) },
            onPrimaryTransfer: { fileStore.downloadSelectedRemote() },
            onImportLocal: nil,
            onCreateFolder: {
                activeSheet = .name(N4FileManagerNamePrompt(
                    action: .createRemoteDir,
                    title: L10n.t("新建远端文件夹"),
                    placeholder: L10n.t("输入文件夹名称"),
                    initialValue: ""
                ))
            },
            onRenameSingle: { entry in
                activeSheet = .name(N4FileManagerNamePrompt(
                    action: .renameRemote(path: entry.path),
                    title: L10n.t("重命名"),
                    placeholder: L10n.t("输入新名称"),
                    initialValue: entry.name
                ))
            },
            onDeleteSelected: { paths in
                deletePrompt = N4FileManagerDeletePrompt(isRemote: true, paths: paths)
            },
            onShareLocalFile: nil
        )
    }

    private func handleNamePromptSubmit(prompt: N4FileManagerNamePrompt, value: String) {
        switch prompt.action {
        case .createLocalDir:
            fileStore.createLocalDir(name: value)
        case .createRemoteDir:
            fileStore.createRemoteDir(name: value)
        case .renameLocal(let path):
            fileStore.renameLocal(path: path, newName: value)
        case .renameRemote(let path):
            fileStore.renameRemote(path: path, newName: value)
        }
    }
}

import DeskPeerCore
import SwiftUI
import UIKit
import UniformTypeIdentifiers

struct ClassicFileManagerView: View {
    let presentation: N4FileManagerPresentation
    let engine: WebRTCSessionEngine
    @ObservedObject var chromeStore: SessionChromeStore
    @ObservedObject var fileStore: SessionFileManagerStore
    let telemetry: SessionTelemetryStore
    let onRetryWithTurn: () -> Void
    let onDisconnect: () -> Void

    @Environment(\.deskPeerPalette) private var p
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
            p.stageBlack.ignoresSafeArea()
            if snapshot.phase != .connected {
                standaloneLifecycleCard(chrome: snapshot)
            } else {
                connectedBody(chrome: snapshot)
            }
        }
        .preferredColorScheme(p.dark ? .dark : .light)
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
                .environment(\.n4Palette, N4Palette.resolve(dark: p.dark))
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
            ClassicFileManagerTopBar(
                telemetry: telemetry,
                targetName: chrome.targetName,
                presentation: presentation,
                onDisconnect: onDisconnect
            )

            if let err = fm.bannerError, !err.isEmpty {
                bannerRow(icon: "exclamationmark.triangle.fill", text: err, tint: p.stageDanger) {
                    fileStore.dismissBanner()
                }
            } else if let notice = fm.bannerNotice, !notice.isEmpty {
                bannerRow(icon: "checkmark.circle.fill", text: notice, tint: p.stageAccent) {
                    fileStore.dismissBanner()
                }
            } else if let warning = chrome.warning, !warning.isEmpty {
                bannerRow(icon: "exclamationmark.circle", text: warning, tint: p.stageWarning) {
                    engine.clearWarning()
                }
            }

            GeometryReader { geo in
                let isDualPane = horizontalSizeClass == .regular || geo.size.width >= 680
                let paneWidth = isDualPane ? (geo.size.width - 1) / 2 : geo.size.width
                let showModTime = paneWidth >= 420
                if isDualPane {
                    HStack(spacing: 0) {
                        localPane(fm: fm, transferEnabled: canTransfer, showModTime: showModTime)
                            .frame(maxWidth: .infinity, maxHeight: .infinity)
                        Rectangle().fill(p.stageBorder).frame(width: 1)
                        remotePane(fm: fm, remoteTitle: remoteTitle, transferEnabled: canTransfer, canMutate: canMutateRemote, showModTime: showModTime)
                            .frame(maxWidth: .infinity, maxHeight: .infinity)
                    }
                } else {
                    VStack(spacing: 0) {
                        narrowTabs(fm: fm, remoteTitle: remoteTitle)
                        ZStack {
                            localPane(fm: fm, transferEnabled: canTransfer, showModTime: showModTime)
                                .frame(maxWidth: .infinity, maxHeight: .infinity)
                                .opacity(activeNarrowTab == .local ? 1 : 0)
                                .allowsHitTesting(activeNarrowTab == .local)
                                .accessibilityHidden(activeNarrowTab != .local)
                            remotePane(fm: fm, remoteTitle: remoteTitle, transferEnabled: canTransfer, canMutate: canMutateRemote, showModTime: showModTime)
                                .frame(maxWidth: .infinity, maxHeight: .infinity)
                                .opacity(activeNarrowTab == .remote ? 1 : 0)
                                .allowsHitTesting(activeNarrowTab == .remote)
                                .accessibilityHidden(activeNarrowTab != .remote)
                        }
                    }
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)

            ClassicFileManagerQueueBar(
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

    private func standaloneLifecycleCard(chrome: SessionChromeSnapshot) -> some View {
        let isTerminal = chrome.phase == .error || chrome.phase == .ended
        let shape = RoundedRectangle(cornerRadius: 20, style: .continuous)
        return VStack(spacing: 16) {
            if !isTerminal {
                ProgressView().tint(p.stageAccent).scaleEffect(1.2)
                Text(L10n.t("正在连接文件传输…"))
                    .font(.headline.weight(.semibold))
                    .foregroundStyle(p.stageText)
                Text(chrome.statusDetail)
                    .font(.subheadline)
                    .foregroundStyle(p.stageMuted)
                    .multilineTextAlignment(.center)
            } else {
                let isErr = chrome.phase == .error
                Image(systemName: isErr ? "exclamationmark.triangle.fill" : "checkmark.circle.fill")
                    .font(.system(size: 30))
                    .foregroundStyle(isErr ? p.stageDanger : p.stageAccent)
                Text(isErr ? L10n.t("文件传输连接中断或未建立") : L10n.t("文件传输会话已结束"))
                    .font(.headline.weight(.semibold))
                    .foregroundStyle(p.stageText)
                Text(chrome.error ?? chrome.statusDetail)
                    .font(.subheadline)
                    .foregroundStyle(p.stageMuted)
                    .multilineTextAlignment(.center)
                if isErr && chrome.canRetryWithTurn {
                    Button {
                        if case .overlay(let onClose) = presentation { onClose() }
                        onRetryWithTurn()
                    } label: {
                        Text(L10n.t("切换 TURN 中继重试"))
                            .font(.subheadline.weight(.bold))
                            .foregroundStyle(p.stageAccentText)
                            .frame(maxWidth: .infinity, minHeight: 44)
                            .background(p.stageAccent, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                    }
                    .buttonStyle(.plain)
                }
            }
            Button {
                if case .overlay(let onClose) = presentation { onClose() }
                onDisconnect()
            } label: {
                Text(isTerminal ? L10n.t("返回设备列表") : L10n.t("取消连接"))
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(p.stageText)
                    .frame(maxWidth: .infinity, minHeight: 44)
                    .background(p.stageRaised, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                    .overlay(RoundedRectangle(cornerRadius: 12, style: .continuous).stroke(p.stageBorder, lineWidth: 1))
            }
            .buttonStyle(.plain)
        }
        .padding(22)
        .frame(maxWidth: 420)
        .background(p.stageSurface, in: shape)
        .overlay(shape.stroke(p.stageBorder, lineWidth: 1))
        .padding(20)
    }

    private func bannerRow(icon: String, text: String, tint: Color, onDismiss: @escaping () -> Void) -> some View {
        HStack(spacing: 8) {
            Image(systemName: icon).font(.system(size: 13, weight: .semibold)).foregroundStyle(tint)
            Text(text).font(.system(size: 12, weight: .medium)).foregroundStyle(p.stageText).lineLimit(2)
            Spacer(minLength: 4)
            Button(action: onDismiss) {
                Image(systemName: "xmark").font(.system(size: 12, weight: .semibold)).foregroundStyle(p.stageMuted).frame(width: 26, height: 26)
            }
            .buttonStyle(.plain)
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 7)
        .background(tint.opacity(0.14))
        .overlay(alignment: .bottom) { Rectangle().fill(tint.opacity(0.32)).frame(height: 1) }
    }

    private func narrowTabs(fm: FileManagerState, remoteTitle: String) -> some View {
        let groove = RoundedRectangle(cornerRadius: 12, style: .continuous)
        let tab = RoundedRectangle(cornerRadius: 9, style: .continuous)
        return HStack(spacing: 4) {
            narrowTabBtn(title: L10n.t("本机文件"), count: fm.local.selectedPaths.count, selected: activeNarrowTab == .local, shape: tab) {
                activeNarrowTab = .local
            }
            narrowTabBtn(title: remoteTitle, count: fm.remote.selectedPaths.count, selected: activeNarrowTab == .remote, shape: tab) {
                activeNarrowTab = .remote
            }
        }
        .padding(4)
        .background(p.stageBlack, in: groove)
        .overlay(groove.stroke(p.stageBorder, lineWidth: 1))
        .padding(.horizontal, 12)
        .padding(.vertical, 6)
        .background(p.stageSurface)
        .overlay(alignment: .bottom) { Rectangle().fill(p.stageBorder).frame(height: 1) }
    }

    private func narrowTabBtn(title: String, count: Int, selected: Bool, shape: RoundedRectangle, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: 6) {
                Text(title).font(.system(size: 13, weight: .semibold)).lineLimit(1)
                if count > 0 {
                    Text("\(count)")
                        .font(.system(size: 12, weight: .semibold, design: .monospaced))
                        .padding(.horizontal, 6)
                        .padding(.vertical, 1)
                        .background(selected ? p.stageBlack.opacity(0.24) : p.stageAccent.opacity(0.18), in: Capsule())
                }
            }
            .foregroundStyle(selected ? p.stageAccentText : p.stageMuted)
            .frame(maxWidth: .infinity, minHeight: 34)
            .background(selected ? p.stageAccent : Color.clear, in: shape)
        }
        .buttonStyle(.plain)
    }

    private func localPane(fm: FileManagerState, transferEnabled: Bool, showModTime: Bool) -> some View {
        ClassicFileManagerPane(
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
            onDeleteSelected: { deletePrompt = N4FileManagerDeletePrompt(isRemote: false, paths: $0) },
            onShareLocalFile: { activeSheet = .share(N4FileManagerShareItem(fileURL: URL(fileURLWithPath: $0.path))) }
        )
    }

    private func remotePane(fm: FileManagerState, remoteTitle: String, transferEnabled: Bool, canMutate: Bool, showModTime: Bool) -> some View {
        ClassicFileManagerPane(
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
            onDeleteSelected: { deletePrompt = N4FileManagerDeletePrompt(isRemote: true, paths: $0) },
            onShareLocalFile: nil
        )
    }

    private func handleNamePromptSubmit(prompt: N4FileManagerNamePrompt, value: String) {
        switch prompt.action {
        case .createLocalDir: fileStore.createLocalDir(name: value)
        case .createRemoteDir: fileStore.createRemoteDir(name: value)
        case .renameLocal(let path): fileStore.renameLocal(path: path, newName: value)
        case .renameRemote(let path): fileStore.renameRemote(path: path, newName: value)
        }
    }
}

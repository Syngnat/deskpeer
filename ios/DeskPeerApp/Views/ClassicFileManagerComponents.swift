import DeskPeerCore
import PhotosUI
import SwiftUI

struct ClassicFileManagerTopBar: View {
    @Environment(\.deskPeerPalette) private var p
    @ObservedObject var telemetry: SessionTelemetryStore
    let targetName: String
    let presentation: N4FileManagerPresentation
    let onDisconnect: () -> Void

    var body: some View {
        HStack(spacing: 8) {
            Circle()
                .fill(p.stageAccent)
                .frame(width: 8, height: 8)

            Text(targetName.isEmpty ? L10n.t("远端设备") : targetName)
                .font(.system(size: 15, weight: .bold))
                .foregroundStyle(p.stageText)
                .lineLimit(1)

            badge(text: L10n.t("文件管理"), fg: p.stageAccent, bg: p.stageAccent.opacity(0.18))
            let rtt = telemetry.rttMs.map { " \($0)ms" } ?? ""
            badge(text: "\(telemetry.pathLabel)\(rtt)", fg: p.stageText, bg: p.stageRaised)

            Spacer(minLength: 4)

            switch presentation {
            case .standalone:
                headerButton(icon: "power", label: L10n.t("断开"), tint: p.stageDanger, danger: true, action: onDisconnect)
            case .overlay(let onClose):
                headerButton(icon: "xmark", label: L10n.t("返回桌面"), tint: p.stageText, danger: false, action: onClose)
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 8)
        .background(p.stageSurface)
        .overlay(alignment: .bottom) {
            Rectangle().fill(p.stageBorder).frame(height: 1)
        }
    }

    private func badge(text: String, fg: Color, bg: Color) -> some View {
        Text(text)
            .font(.system(size: 12, weight: .semibold, design: .monospaced))
            .foregroundStyle(fg)
            .lineLimit(1)
            .padding(.horizontal, 8)
            .padding(.vertical, 4)
            .background(bg, in: Capsule())
    }

    private func headerButton(icon: String, label: String, tint: Color, danger: Bool, action: @escaping () -> Void) -> some View {
        let shape = RoundedRectangle(cornerRadius: 10, style: .continuous)
        return Button(action: action) {
            HStack(spacing: 4) {
                Image(systemName: icon)
                    .font(.system(size: 12, weight: .semibold))
                Text(label)
                    .font(.system(size: 12, weight: .semibold))
                    .lineLimit(1)
            }
            .foregroundStyle(tint)
            .padding(.horizontal, 10)
            .frame(minHeight: 34)
            .background(danger ? p.stageDanger.opacity(0.16) : p.stageRaised, in: shape)
            .overlay(shape.stroke(danger ? p.stageDanger.opacity(0.45) : p.stageBorder, lineWidth: 1))
        }
        .buttonStyle(.plain)
    }
}

struct ClassicFileManagerPane: View {
    @Environment(\.deskPeerPalette) private var p

    let side: FilePaneSide
    let title: String
    let pane: FilePaneState
    let breadcrumbs: [FSBreadcrumb]
    let transferEnabled: Bool
    let canMutate: Bool
    let showModTime: Bool
    let onSelectRoot: (String) -> Void
    let onGoUp: () -> Void
    let onSelectBreadcrumb: (String) -> Void
    let onFilterChange: (String) -> Void
    let onRefresh: () -> Void
    let onToggleSelectAll: () -> Void
    let onToggleSelection: (String) -> Void
    let onOpenDirectory: (FSEntry) -> Void
    let onPrimaryTransfer: () -> Void
    let onImportLocal: (() -> Void)?
    var photoPickerItems: Binding<[PhotosPickerItem]>? = nil
    let onCreateFolder: () -> Void
    let onRenameSingle: (FSEntry) -> Void
    let onDeleteSelected: ([String]) -> Void
    let onShareLocalFile: ((FSEntry) -> Void)?

    private var filtered: [FSEntry] { pane.filteredEntries }
    private var selectedEntries: [FSEntry] { pane.selectedEntries }
    private var allVisibleSelected: Bool {
        !filtered.isEmpty && filtered.allSatisfy { pane.selectedPaths.contains($0.path) }
    }
    private var singleSelected: FSEntry? {
        selectedEntries.count == 1 ? selectedEntries.first : nil
    }
    private var canRenameSelected: Bool {
        guard canMutate, let item = singleSelected else { return false }
        if side == .local && pane.currentPath.isEmpty { return false }
        return !item.path.isEmpty
    }
    private var canDeleteSelected: Bool {
        if !canMutate || pane.selectedPaths.isEmpty { return false }
        if side == .local && pane.currentPath.isEmpty { return false }
        return true
    }

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 8) {
                Image(systemName: side == .local ? "iphone" : "desktopcomputer")
                    .font(.system(size: 14, weight: .semibold))
                    .foregroundStyle(p.stageAccent)
                Text(title)
                    .font(.system(size: 14, weight: .bold))
                    .foregroundStyle(p.stageText)
                    .lineLimit(1)
                if !pane.selectedPaths.isEmpty {
                    Text(L10n.f("已选 %ld 项", pane.selectedPaths.count))
                        .font(.system(size: 12, weight: .semibold))
                        .foregroundStyle(p.stageAccent)
                        .padding(.horizontal, 8)
                        .padding(.vertical, 2)
                        .background(p.stageAccent.opacity(0.16), in: Capsule())
                }
                Spacer(minLength: 4)
                Button(action: onRefresh) {
                    Image(systemName: "arrow.clockwise")
                        .font(.system(size: 14, weight: .semibold))
                        .foregroundStyle(p.stageMuted)
                        .frame(width: 30, height: 30)
                }
                .buttonStyle(.plain)
            }
            .padding(.horizontal, 12)
            .padding(.top, 8)
            .padding(.bottom, 4)
            .background(p.stageSurface)

            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 6) {
                    if side == .local {
                        toolBtn(title: L10n.t("上传 →"), icon: "arrow.up.circle.fill", accent: true, disabled: !transferEnabled, action: onPrimaryTransfer)
                        if let photoPickerItems {
                            PhotosPicker(
                                selection: photoPickerItems,
                                maxSelectionCount: PhotoLibraryFileImporter.maxSelectionCount,
                                matching: .any(of: [.images, .videos])
                            ) {
                                toolLabel(title: L10n.t("相册"), icon: "photo.on.rectangle", disabled: !transferEnabled)
                            }
                            .buttonStyle(.plain)
                            .disabled(!transferEnabled)
                        }
                        if let onImportLocal {
                            toolBtn(title: L10n.t("导入文件"), icon: "square.and.arrow.down", disabled: false, action: onImportLocal)
                        }
                    } else {
                        toolBtn(title: L10n.t("← 下载"), icon: "arrow.down.circle.fill", accent: true, disabled: !transferEnabled || pane.selectedPaths.isEmpty, action: onPrimaryTransfer)
                    }
                    toolBtn(title: L10n.t("新建"), icon: "folder.badge.plus", disabled: !canMutate || (side == .remote && pane.currentPath.isEmpty), action: onCreateFolder)
                    toolBtn(title: L10n.t("重命名"), icon: "pencil", disabled: !canRenameSelected) {
                        if let item = singleSelected { onRenameSingle(item) }
                    }
                    if side == .local, let onShareLocalFile {
                        let canShare = singleSelected != nil && singleSelected?.isDir == false
                        toolBtn(title: L10n.t("分享"), icon: "square.and.arrow.up", disabled: !canShare) {
                            if let item = singleSelected, !item.isDir { onShareLocalFile(item) }
                        }
                    }
                    toolBtn(title: L10n.t("删除"), icon: "trash", danger: true, disabled: !canDeleteSelected) {
                        onDeleteSelected(Array(pane.selectedPaths))
                    }
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 6)
            }
            .background(p.stageSurface)

            if !pane.roots.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 6) {
                        ForEach(pane.roots) { root in
                            let active = root.path == pane.currentPath
                            Button { onSelectRoot(root.path) } label: {
                                Text(FSPathHelper.localizedRootLabel(root))
                                    .font(.system(size: 12, weight: .semibold))
                                    .foregroundStyle(active ? p.stageAccentText : p.stageText)
                                    .lineLimit(1)
                                    .padding(.horizontal, 10)
                                    .frame(minHeight: 28)
                                    .background(active ? p.stageAccent : p.stageRaised, in: Capsule())
                                    .overlay(Capsule().stroke(active ? p.stageAccent : p.stageBorder, lineWidth: 1))
                            }
                            .buttonStyle(.plain)
                        }
                    }
                    .padding(.horizontal, 12)
                    .padding(.bottom, 6)
                }
                .background(p.stageSurface)
            }

            navAndFilterBar
            columnHeader
            Rectangle().fill(p.stageBorder).frame(height: 1)
            entriesList
        }
        .background(p.stageBlack)
    }

    private var navAndFilterBar: some View {
        let box = RoundedRectangle(cornerRadius: 9, style: .continuous)
        return VStack(spacing: 6) {
            HStack(spacing: 6) {
                Button(action: onGoUp) {
                    HStack(spacing: 3) {
                        Image(systemName: "arrow.up").font(.system(size: 12, weight: .semibold))
                        Text(L10n.t("上级")).font(.system(size: 12, weight: .semibold))
                    }
                    .foregroundStyle(pane.canGoUp ? p.stageText : p.stageMuted)
                    .padding(.horizontal, 8)
                    .frame(minHeight: 30)
                    .background(p.stageRaised, in: box)
                    .overlay(box.stroke(p.stageBorder, lineWidth: 1))
                }
                .buttonStyle(.plain)
                .disabled(!pane.canGoUp)
                .opacity(pane.canGoUp ? 1.0 : 0.45)

                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 4) {
                        ForEach(Array(breadcrumbs.enumerated()), id: \.element.id) { idx, crumb in
                            if idx > 0 {
                                Image(systemName: "chevron.right")
                                    .font(.system(size: 11, weight: .semibold))
                                    .foregroundStyle(p.stageMuted)
                            }
                            let isLast = idx == breadcrumbs.count - 1
                            Button { onSelectBreadcrumb(crumb.path) } label: {
                                Text(crumb.label)
                                    .font(.system(size: 12, weight: isLast ? .bold : .medium))
                                    .foregroundStyle(isLast ? p.stageAccent : p.stageText)
                                    .lineLimit(1)
                                    .padding(.horizontal, 6)
                                    .frame(minHeight: 28)
                            }
                            .buttonStyle(.plain)
                        }
                    }
                    .padding(.horizontal, 6)
                }
                .frame(maxWidth: .infinity, minHeight: 30)
                .background(p.stageBlack, in: box)
                .overlay(box.stroke(p.stageBorder, lineWidth: 1))
            }

            HStack(spacing: 6) {
                Image(systemName: "magnifyingglass")
                    .font(.system(size: 12))
                    .foregroundStyle(p.stageMuted)
                TextField(
                    L10n.t("筛选…"),
                    text: Binding(get: { pane.filterQuery }, set: { onFilterChange($0) })
                )
                .font(.system(size: 13))
                .foregroundStyle(p.stageText)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled(true)
                if !pane.filterQuery.isEmpty {
                    Button { onFilterChange("") } label: {
                        Image(systemName: "xmark.circle.fill")
                            .font(.system(size: 14))
                            .foregroundStyle(p.stageMuted)
                    }
                    .buttonStyle(.plain)
                }
            }
            .padding(.horizontal, 8)
            .frame(minHeight: 34)
            .background(p.stageBlack, in: box)
            .overlay(box.stroke(p.stageBorder, lineWidth: 1))
        }
        .padding(.horizontal, 12)
        .padding(.bottom, 8)
        .background(p.stageSurface)
        .overlay(alignment: .bottom) {
            Rectangle().fill(p.stageBorder).frame(height: 1)
        }
    }

    private var columnHeader: some View {
        HStack(spacing: 8) {
            Button(action: onToggleSelectAll) {
                Image(systemName: allVisibleSelected ? "checkmark.square.fill" : "square")
                    .font(.system(size: 16))
                    .foregroundStyle(allVisibleSelected ? p.stageAccent : p.stageMuted)
                    .frame(width: 24, height: 24)
            }
            .buttonStyle(.plain)
            .disabled(filtered.isEmpty)

            Text(L10n.t("名称"))
                .font(.system(size: 12, weight: .semibold))
                .foregroundStyle(p.stageMuted)
                .frame(maxWidth: .infinity, alignment: .leading)
            Text(L10n.t("大小"))
                .font(.system(size: 12, weight: .semibold))
                .foregroundStyle(p.stageMuted)
                .frame(width: 68, alignment: .trailing)
            if showModTime {
                Text(L10n.t("修改时间"))
                    .font(.system(size: 12, weight: .semibold))
                    .foregroundStyle(p.stageMuted)
                    .frame(width: 86, alignment: .trailing)
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 6)
        .background(p.stageSurface)
    }

    @ViewBuilder
    private var entriesList: some View {
        if pane.isLoading && filtered.isEmpty {
            VStack(spacing: 8) {
                ProgressView().tint(p.stageAccent)
                Text(L10n.t("正在加载目录…"))
                    .font(.system(size: 13))
                    .foregroundStyle(p.stageMuted)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if let err = pane.error, !err.isEmpty, filtered.isEmpty {
            VStack(spacing: 8) {
                Image(systemName: "exclamationmark.triangle.fill")
                    .font(.system(size: 24))
                    .foregroundStyle(p.stageDanger)
                Text(err)
                    .font(.system(size: 13))
                    .foregroundStyle(p.stageMuted)
                    .multilineTextAlignment(.center)
                    .padding(.horizontal, 16)
                toolBtn(title: L10n.t("重试"), icon: "arrow.clockwise", accent: true, disabled: false, action: onRefresh)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if filtered.isEmpty {
            VStack(spacing: 8) {
                Image(systemName: "folder")
                    .font(.system(size: 26))
                    .foregroundStyle(p.stageMuted)
                Text(pane.filterQuery.isEmpty ? L10n.t("此目录为空") : L10n.t("没有匹配的文件"))
                    .font(.system(size: 13))
                    .foregroundStyle(p.stageMuted)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else {
            ScrollView {
                LazyVStack(spacing: 0) {
                    ForEach(filtered) { entry in
                        let selected = pane.selectedPaths.contains(entry.path)
                        HStack(spacing: 8) {
                            Button { onToggleSelection(entry.path) } label: {
                                Image(systemName: selected ? "checkmark.square.fill" : "square")
                                    .font(.system(size: 16))
                                    .foregroundStyle(selected ? p.stageAccent : p.stageMuted)
                                    .frame(width: 24, height: 36)
                            }
                            .buttonStyle(.plain)

                            HStack(spacing: 8) {
                                Image(systemName: entry.isDir ? "folder.fill" : "doc.text.fill")
                                    .font(.system(size: 15))
                                    .foregroundStyle(entry.isDir ? p.stageWarning : p.stageMuted)
                                Text(entry.name)
                                    .font(.system(size: 13, weight: entry.isDir ? .semibold : .regular))
                                    .foregroundStyle(p.stageText)
                                    .lineLimit(1)
                                    .truncationMode(.middle)
                            }
                            .frame(maxWidth: .infinity, alignment: .leading)

                            Text(FSPathHelper.formatSize(entry.size, isDir: entry.isDir))
                                .font(.system(size: 12, design: .monospaced))
                                .foregroundStyle(p.stageMuted)
                                .lineLimit(1)
                                .frame(width: 68, alignment: .trailing)

                            if showModTime {
                                Text(FSPathHelper.formatModTime(entry.modTime))
                                    .font(.system(size: 12, design: .monospaced))
                                    .foregroundStyle(p.stageMuted)
                                    .lineLimit(1)
                                    .frame(width: 86, alignment: .trailing)
                            }
                        }
                        .padding(.horizontal, 12)
                        .padding(.vertical, 6)
                        .background(selected ? p.stageAccent.opacity(0.14) : Color.clear)
                        .contentShape(Rectangle())
                        .onTapGesture {
                            if entry.isDir { onOpenDirectory(entry) } else { onToggleSelection(entry.path) }
                        }
                        .contextMenu {
                            if entry.isDir {
                                Button(L10n.t("打开")) { onOpenDirectory(entry) }
                            }
                            if side == .local && !entry.isDir, let onShareLocalFile {
                                Button(L10n.t("分享")) { onShareLocalFile(entry) }
                            }
                            if canMutate && !(side == .local && pane.currentPath.isEmpty) {
                                Button(L10n.t("重命名")) { onRenameSingle(entry) }
                                Button(L10n.t("删除"), role: .destructive) { onDeleteSelected([entry.path]) }
                            }
                        }
                        Rectangle().fill(p.stageBorder.opacity(0.45)).frame(height: 1)
                    }
                }
            }
        }
    }

    private func toolLabel(title: String, icon: String, accent: Bool = false, danger: Bool = false, disabled: Bool) -> some View {
        let shape = RoundedRectangle(cornerRadius: 9, style: .continuous)
        let fg: Color = danger ? p.stageDanger : (accent ? p.stageAccentText : p.stageText)
        let bg: Color = danger ? p.stageDanger.opacity(0.16) : (accent ? p.stageAccent : p.stageRaised)
        let border: Color = danger ? p.stageDanger.opacity(0.45) : (accent ? p.stageAccent : p.stageBorder)
        return HStack(spacing: 4) {
            Image(systemName: icon).font(.system(size: 12, weight: .semibold))
            Text(title).font(.system(size: 12, weight: .semibold)).lineLimit(1)
        }
        .foregroundStyle(fg)
        .padding(.horizontal, 8)
        .frame(minHeight: 32)
        .background(bg, in: shape)
        .overlay(shape.stroke(border, lineWidth: 1))
        .opacity(disabled ? 0.42 : 1.0)
    }

    private func toolBtn(title: String, icon: String, accent: Bool = false, danger: Bool = false, disabled: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            toolLabel(title: title, icon: icon, accent: accent, danger: danger, disabled: disabled)
        }
        .buttonStyle(.plain)
        .disabled(disabled)
    }
}

struct ClassicFileManagerQueueBar: View {
    @Environment(\.deskPeerPalette) private var p
    let queue: FileTransferQueueState
    let canResume: Bool
    let onToggleExpanded: () -> Void
    let onClearCompleted: () -> Void
    let onCancelJob: (String) -> Void
    let onResumeJob: (String) -> Void
    let onResumeAll: () -> Void

    var body: some View {
        VStack(spacing: 0) {
            Rectangle().fill(p.stageBorder).frame(height: 1)

            HStack(spacing: 8) {
                Button(action: onToggleExpanded) {
                    HStack(spacing: 6) {
                        Image(systemName: "arrow.up.arrow.down.circle.fill")
                            .font(.system(size: 14, weight: .semibold))
                            .foregroundStyle(queue.activeCount > 0 ? p.stageAccent : p.stageMuted)
                        Text(L10n.t("传输队列"))
                            .font(.system(size: 13, weight: .semibold))
                            .foregroundStyle(p.stageText)
                        let summary: String = {
                            if queue.jobs.isEmpty { return L10n.t("暂无任务") }
                            if queue.activeCount > 0 { return L10n.f("进行中 %ld", queue.activeCount) }
                            if queue.resumableCount > 0 { return L10n.f("可续传 %ld", queue.resumableCount) }
                            return L10n.f("共 %ld 项", queue.jobs.count)
                        }()
                        let highlight = queue.activeCount > 0 || queue.resumableCount > 0
                        Text(summary)
                            .font(.system(size: 12, weight: .semibold))
                            .foregroundStyle(highlight ? p.stageAccent : p.stageMuted)
                            .padding(.horizontal, 8)
                            .padding(.vertical, 3)
                            .background(highlight ? p.stageAccent.opacity(0.16) : p.stageRaised, in: Capsule())
                    }
                }
                .buttonStyle(.plain)

                Spacer(minLength: 4)

                if queue.hasResumableJobs {
                    let chip = RoundedRectangle(cornerRadius: 8, style: .continuous)
                    Button(action: onResumeAll) {
                        HStack(spacing: 4) {
                            Image(systemName: "play.fill")
                                .font(.system(size: 10, weight: .semibold))
                            Text(L10n.t("继续全部"))
                                .font(.system(size: 12, weight: .semibold))
                        }
                        .foregroundStyle(canResume ? p.stageAccentText : p.stageMuted)
                        .padding(.horizontal, 8)
                        .frame(minHeight: 28)
                        .background(canResume ? p.stageAccent : p.stageRaised, in: chip)
                        .overlay(chip.stroke(canResume ? p.stageAccent : p.stageBorder, lineWidth: 1))
                    }
                    .buttonStyle(.plain)
                    .disabled(!canResume)
                }

                if queue.hasClearableJobs {
                    let chip = RoundedRectangle(cornerRadius: 8, style: .continuous)
                    Button(action: onClearCompleted) {
                        Text(L10n.t("清空已完成"))
                            .font(.system(size: 12, weight: .medium))
                            .foregroundStyle(p.stageMuted)
                            .padding(.horizontal, 8)
                            .frame(minHeight: 28)
                            .background(p.stageRaised, in: chip)
                            .overlay(chip.stroke(p.stageBorder, lineWidth: 1))
                    }
                    .buttonStyle(.plain)
                }

                Button(action: onToggleExpanded) {
                    HStack(spacing: 3) {
                        Text(queue.expanded ? L10n.t("收起") : L10n.t("展开"))
                            .font(.system(size: 12, weight: .semibold))
                        Image(systemName: queue.expanded ? "chevron.down" : "chevron.up")
                            .font(.system(size: 12, weight: .semibold))
                    }
                    .foregroundStyle(p.stageAccent)
                    .padding(.horizontal, 8)
                    .frame(minHeight: 30)
                }
                .buttonStyle(.plain)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 8)

            if queue.expanded {
                Rectangle().fill(p.stageBorder).frame(height: 1)
                if queue.jobs.isEmpty {
                    Text(L10n.t("暂无传输任务，勾选文件后点击上传或下载即可开始。"))
                        .font(.system(size: 12))
                        .foregroundStyle(p.stageMuted)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(12)
                } else {
                    ScrollView {
                        LazyVStack(spacing: 8) {
                            ForEach(queue.jobs) { job in
                                jobRow(job)
                            }
                        }
                        .padding(.horizontal, 12)
                        .padding(.vertical, 8)
                    }
                    .frame(maxHeight: 176)
                }
            }
        }
        .background(p.stageSurface)
    }

    private func jobRow(_ job: FileTransferJob) -> some View {
        let shape = RoundedRectangle(cornerRadius: 11, style: .continuous)
        let dirIcon = job.direction == .upload ? "arrow.up.circle.fill" : "arrow.down.circle.fill"
        let tint: Color = job.status == .failed ? p.stageDanger : (job.status == .canceled ? p.stageWarning : p.stageAccent)
        let pct = Int((job.progress * 100).rounded())
        let detail: String = {
            if let err = job.error, !err.isEmpty, job.status == .failed { return err }
            let arrow = job.direction == .upload ? "→" : "←"
            let dest = job.destSummary.isEmpty ? "" : " \(arrow) \(job.destSummary)"
            if job.totalBytes > 0 {
                return "\(FSPathHelper.formatSize(job.transferredBytes)) / \(FSPathHelper.formatSize(job.totalBytes)) · \(pct)%\(dest)"
            }
            return job.currentFileName.isEmpty ? (dest.isEmpty ? "--" : dest) : "\(job.currentFileName)\(dest)"
        }()

        return VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 8) {
                Image(systemName: dirIcon)
                    .font(.system(size: 16, weight: .semibold))
                    .foregroundStyle(tint)
                VStack(alignment: .leading, spacing: 2) {
                    Text(job.title)
                        .font(.system(size: 13, weight: .semibold))
                        .foregroundStyle(p.stageText)
                        .lineLimit(1)
                    Text(detail)
                        .font(.system(size: 12, design: .monospaced))
                        .foregroundStyle(job.status == .failed ? p.stageDanger : p.stageMuted)
                        .lineLimit(1)
                }
                Spacer(minLength: 4)
                if job.canResume && canResume {
                    let chip = RoundedRectangle(cornerRadius: 8, style: .continuous)
                    Button { onResumeJob(job.id) } label: {
                        HStack(spacing: 3) {
                            Image(systemName: "play.fill")
                                .font(.system(size: 10, weight: .semibold))
                            Text(L10n.t("恢复"))
                                .font(.system(size: 12, weight: .semibold))
                        }
                        .foregroundStyle(p.stageAccent)
                        .padding(.horizontal, 8)
                        .frame(minHeight: 26)
                        .background(p.stageAccent.opacity(0.14), in: chip)
                        .overlay(chip.stroke(p.stageAccent.opacity(0.45), lineWidth: 1))
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(L10n.t("恢复"))
                }
                if job.isActive {
                    Button { onCancelJob(job.id) } label: {
                        Image(systemName: "xmark.circle.fill")
                            .font(.system(size: 18))
                            .foregroundStyle(p.stageMuted)
                            .frame(width: 28, height: 28)
                    }
                    .buttonStyle(.plain)
                }
            }
            if job.isActive {
                ProgressView(value: job.progress, total: 1.0)
                    .tint(p.stageAccent)
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 8)
        .background(p.stageRaised, in: shape)
        .overlay(shape.stroke(job.status == .failed ? p.stageDanger.opacity(0.45) : p.stageBorder, lineWidth: 1))
    }
}

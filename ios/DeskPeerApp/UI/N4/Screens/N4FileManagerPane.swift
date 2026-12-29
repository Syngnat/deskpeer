import DeskPeerCore
import PhotosUI
import SwiftUI

enum FilePaneSide {
    case local
    case remote
}

struct N4FileManagerPane: View {
    @Environment(\.n4Palette) private var n4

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
            paneHeader
            toolbarRow
            if !pane.roots.isEmpty {
                rootsRow
            }
            navigationAndFilterBar
            columnHeaderRow
            Rectangle().fill(n4.stageBorder).frame(height: 1)
            entriesBody
        }
        .background(n4.stageBg)
    }

    private var paneHeader: some View {
        HStack(spacing: N4TokensGen.spaceS2) {
            Image(systemName: side == .local ? "iphone" : "desktopcomputer")
                .font(.system(size: 14, weight: .semibold))
                .foregroundStyle(n4.stageAccent)
            Text(title)
                .font(.system(size: N4TokensGen.textBase, weight: .bold))
                .foregroundStyle(n4.stageText)
                .lineLimit(1)
            if !pane.selectedPaths.isEmpty {
                Text(L10n.f("已选 %ld 项", pane.selectedPaths.count))
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                    .foregroundStyle(n4.stageAccent)
                    .padding(.horizontal, N4TokensGen.spaceS2)
                    .padding(.vertical, 2)
                    .background(n4.stageAccent.opacity(0.16), in: Capsule())
            }
            Spacer(minLength: 4)
            Button(action: onRefresh) {
                Image(systemName: "arrow.clockwise")
                    .font(.system(size: 14, weight: .semibold))
                    .foregroundStyle(n4.stageMuted)
                    .frame(width: 30, height: 30)
            }
            .buttonStyle(.plain)
            .accessibilityLabel(L10n.t("刷新"))
        }
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.top, N4TokensGen.spaceS2)
        .padding(.bottom, N4TokensGen.spaceS1)
        .background(n4.stageSurface)
    }

    private var toolbarRow: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 6) {
                if side == .local {
                    N4FileManagerToolButton(title: L10n.t("上传 →"), icon: "arrow.up.circle.fill", accent: true, disabled: !transferEnabled, action: onPrimaryTransfer)
                    if let photoPickerItems {
                        PhotosPicker(
                            selection: photoPickerItems,
                            maxSelectionCount: PhotoLibraryFileImporter.maxSelectionCount,
                            matching: .any(of: [.images, .videos])
                        ) {
                            N4FileManagerToolLabel(title: L10n.t("相册"), icon: "photo.on.rectangle", disabled: !transferEnabled)
                        }
                        .buttonStyle(.plain)
                        .disabled(!transferEnabled)
                    }
                    if let onImportLocal {
                        N4FileManagerToolButton(title: L10n.t("导入文件"), icon: "square.and.arrow.down", action: onImportLocal)
                    }
                } else {
                    N4FileManagerToolButton(title: L10n.t("← 下载"), icon: "arrow.down.circle.fill", accent: true, disabled: !transferEnabled || pane.selectedPaths.isEmpty, action: onPrimaryTransfer)
                }

                N4FileManagerToolButton(title: L10n.t("新建"), icon: "folder.badge.plus", disabled: !canMutate || (side == .remote && pane.currentPath.isEmpty), action: onCreateFolder)

                N4FileManagerToolButton(title: L10n.t("重命名"), icon: "pencil", disabled: !canRenameSelected) {
                    if let item = singleSelected { onRenameSingle(item) }
                }

                if side == .local, let onShareLocalFile {
                    let canShare = singleSelected != nil && singleSelected?.isDir == false
                    N4FileManagerToolButton(title: L10n.t("分享"), icon: "square.and.arrow.up", disabled: !canShare) {
                        if let item = singleSelected, !item.isDir { onShareLocalFile(item) }
                    }
                }

                N4FileManagerToolButton(title: L10n.t("删除"), icon: "trash", danger: true, disabled: !canDeleteSelected) {
                    onDeleteSelected(Array(pane.selectedPaths))
                }
            }
            .padding(.horizontal, N4TokensGen.spaceS3)
            .padding(.vertical, 6)
        }
        .background(n4.stageSurface)
    }

    private var rootsRow: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 6) {
                ForEach(pane.roots) { root in
                    let active = root.path == pane.currentPath
                    let shape = Capsule()
                    Button {
                        onSelectRoot(root.path)
                    } label: {
                        Text(FSPathHelper.localizedRootLabel(root))
                            .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                            .foregroundStyle(active ? n4.stageAccentText : n4.stageText)
                            .lineLimit(1)
                            .padding(.horizontal, 10)
                            .frame(minHeight: 28)
                            .background(active ? n4.stageAccent : n4.stageRaised, in: shape)
                            .overlay(shape.stroke(active ? n4.stageAccent : n4.stageBorder, lineWidth: 1))
                    }
                    .buttonStyle(.plain)
                }
            }
            .padding(.horizontal, N4TokensGen.spaceS3)
            .padding(.bottom, 6)
        }
        .background(n4.stageSurface)
    }

    private var navigationAndFilterBar: some View {
        let boxShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        return VStack(spacing: 6) {
            HStack(spacing: 6) {
                Button(action: onGoUp) {
                    HStack(spacing: 3) {
                        Image(systemName: "arrow.up")
                            .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                        Text(L10n.t("上级"))
                            .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                    }
                    .foregroundStyle(pane.canGoUp ? n4.stageText : n4.stageMuted)
                    .padding(.horizontal, N4TokensGen.spaceS2)
                    .frame(minHeight: 30)
                    .background(n4.stageRaised, in: boxShape)
                    .overlay(boxShape.stroke(n4.stageBorder, lineWidth: 1))
                }
                .buttonStyle(.plain)
                .disabled(!pane.canGoUp)
                .opacity(pane.canGoUp ? 1.0 : 0.48)

                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 4) {
                        ForEach(Array(breadcrumbs.enumerated()), id: \.element.id) { idx, crumb in
                            if idx > 0 {
                                Image(systemName: "chevron.right")
                                    .font(.system(size: 12, weight: .semibold))
                                    .foregroundStyle(n4.stageMuted)
                            }
                            let isLast = idx == breadcrumbs.count - 1
                            Button {
                                onSelectBreadcrumb(crumb.path)
                            } label: {
                                Text(crumb.label)
                                    .font(.system(size: N4TokensGen.textXs, weight: isLast ? .bold : .medium))
                                    .foregroundStyle(isLast ? n4.stageAccent : n4.stageText)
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
                .background(n4.stageBg, in: boxShape)
                .overlay(boxShape.stroke(n4.stageBorder, lineWidth: 1))
            }

            HStack(spacing: 6) {
                Image(systemName: "magnifyingglass")
                    .font(.system(size: N4TokensGen.textXs))
                    .foregroundStyle(n4.stageMuted)
                TextField(
                    L10n.t("筛选…"),
                    text: Binding(
                        get: { pane.filterQuery },
                        set: { onFilterChange($0) }
                    )
                )
                .font(.system(size: N4TokensGen.textSm))
                .foregroundStyle(n4.stageText)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled(true)

                if !pane.filterQuery.isEmpty {
                    Button {
                        onFilterChange("")
                    } label: {
                        Image(systemName: "xmark.circle.fill")
                            .font(.system(size: 14))
                            .foregroundStyle(n4.stageMuted)
                    }
                    .buttonStyle(.plain)
                }
            }
            .padding(.horizontal, N4TokensGen.spaceS2)
            .frame(minHeight: 34)
            .background(n4.stageBg, in: boxShape)
            .overlay(boxShape.stroke(n4.stageBorder, lineWidth: 1))
        }
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.bottom, N4TokensGen.spaceS2)
        .background(n4.stageSurface)
        .overlay(alignment: .bottom) {
            Rectangle().fill(n4.stageBorder).frame(height: 1)
        }
    }

    private var columnHeaderRow: some View {
        HStack(spacing: N4TokensGen.spaceS2) {
            Button(action: onToggleSelectAll) {
                Image(systemName: allVisibleSelected ? "checkmark.square.fill" : "square")
                    .font(.system(size: 16))
                    .foregroundStyle(allVisibleSelected ? n4.stageAccent : n4.stageMuted)
                    .frame(width: 24, height: 24)
            }
            .buttonStyle(.plain)
            .disabled(filtered.isEmpty)

            Text(L10n.t("名称"))
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .foregroundStyle(n4.stageMuted)
                .frame(maxWidth: .infinity, alignment: .leading)

            Text(L10n.t("大小"))
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .foregroundStyle(n4.stageMuted)
                .frame(width: 68, alignment: .trailing)

            if showModTime {
                Text(L10n.t("修改时间"))
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                    .foregroundStyle(n4.stageMuted)
                    .frame(width: 86, alignment: .trailing)
            }
        }
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.vertical, 6)
        .background(n4.stageSurface)
    }

    @ViewBuilder
    private var entriesBody: some View {
        if pane.isLoading && filtered.isEmpty {
            VStack(spacing: N4TokensGen.spaceS2) {
                ProgressView().tint(n4.stageAccent)
                Text(L10n.t("正在加载目录…"))
                    .font(.system(size: N4TokensGen.textSm))
                    .foregroundStyle(n4.stageMuted)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if let err = pane.error, !err.isEmpty, filtered.isEmpty {
            VStack(spacing: N4TokensGen.spaceS2) {
                Image(systemName: "exclamationmark.triangle.fill")
                    .font(.system(size: 24))
                    .foregroundStyle(n4.stageDanger)
                Text(err)
                    .font(.system(size: N4TokensGen.textSm))
                    .foregroundStyle(n4.stageMuted)
                    .multilineTextAlignment(.center)
                    .padding(.horizontal, N4TokensGen.spaceS4)
                N4FileManagerToolButton(title: L10n.t("重试"), icon: "arrow.clockwise", accent: true, action: onRefresh)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if filtered.isEmpty {
            VStack(spacing: N4TokensGen.spaceS2) {
                Image(systemName: "folder")
                    .font(.system(size: 26))
                    .foregroundStyle(n4.stageMuted)
                Text(pane.filterQuery.isEmpty ? L10n.t("此目录为空") : L10n.t("没有匹配的文件"))
                    .font(.system(size: N4TokensGen.textSm))
                    .foregroundStyle(n4.stageMuted)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else {
            ScrollView {
                LazyVStack(spacing: 0) {
                    ForEach(filtered) { entry in
                        N4FileManagerEntryRow(
                            side: side,
                            entry: entry,
                            selected: pane.selectedPaths.contains(entry.path),
                            isLocalRootView: side == .local && pane.currentPath.isEmpty,
                            canMutate: canMutate,
                            showModTime: showModTime,
                            onToggleSelection: { onToggleSelection(entry.path) },
                            onOpenDirectory: { onOpenDirectory(entry) },
                            onRename: { onRenameSingle(entry) },
                            onDelete: { onDeleteSelected([entry.path]) },
                            onShare: onShareLocalFile.map { cb in { cb(entry) } }
                        )
                        Rectangle().fill(n4.stageBorder.opacity(0.45)).frame(height: 1)
                    }
                }
            }
        }
    }
}

import CoreTransferable
import DeskPeerCore
import Foundation
import PhotosUI
import SwiftUI
import UniformTypeIdentifiers

struct PickedMediaFile: Transferable, Sendable {
    let fileURL: URL

    static var transferRepresentation: some TransferRepresentation {
        FileRepresentation(importedContentType: .movie) { received in
            try Self.stageReceivedFile(received.file, fallbackPrefix: "video", fallbackExt: "mov")
        }
        FileRepresentation(importedContentType: .image) { received in
            try Self.stageReceivedFile(received.file, fallbackPrefix: "photo", fallbackExt: "jpg")
        }
        FileRepresentation(importedContentType: .data) { received in
            try Self.stageReceivedFile(received.file, fallbackPrefix: "media", fallbackExt: "bin")
        }
    }

    private static func stageReceivedFile(
        _ sourceURL: URL,
        fallbackPrefix: String,
        fallbackExt: String
    ) throws -> PickedMediaFile {
        let fm = FileManager.default
        let stageDir = LocalSandboxFS.photoStageRootURL
            .appendingPathComponent("item-\(UUID().uuidString)", isDirectory: true)
        try fm.createDirectory(at: stageDir, withIntermediateDirectories: true)
        let safeName = FileTransferSafety.normalizedMediaImportName(
            rawName: sourceURL.lastPathComponent,
            fallbackPrefix: fallbackPrefix,
            fallbackExtension: fallbackExt
        )
        let destURL = stageDir.appendingPathComponent(safeName)
        try fm.copyItem(at: sourceURL, to: destURL)
        return PickedMediaFile(fileURL: destURL)
    }
}

enum PhotoLibraryFileImporter {
    static let maxSelectionCount = 100

    static func sweepStalePhotoStaging(
        nowSeconds: Int64 = Wire.nowSeconds(),
        ttlSeconds: Int64 = FileTransferWire.resumeTTLSeconds
    ) {
        let fm = FileManager.default
        let root = LocalSandboxFS.photoStageRootURL
        guard let children = try? fm.contentsOfDirectory(atPath: root.path) else { return }
        for child in children {
            let childURL = root.appendingPathComponent(child)
            if FileTransferResume.isSymlink(childURL) {
                try? fm.removeItem(at: childURL)
                continue
            }
            let attrs = try? fm.attributesOfItem(atPath: childURL.path)
            let modSec = (attrs?[.modificationDate] as? Date).map { Int64($0.timeIntervalSince1970) } ?? 0
            if modSec == 0 || (nowSeconds - modSec) > ttlSeconds {
                try? fm.removeItem(at: childURL)
            }
        }
    }

    static func removeStagedBatchDirectoryIfSafe(_ path: String?) {
        guard let raw = path?.trimmingCharacters(in: .whitespacesAndNewlines), !raw.isEmpty else { return }
        let url = URL(fileURLWithPath: raw).standardizedFileURL
        let root = LocalSandboxFS.photoStageRootURL
        guard url.path != root.path,
              FileTransferSafety.isPathInsideContainer(url, container: root) else {
            return
        }
        try? FileManager.default.removeItem(at: url)
    }

    static func importItems(
        _ items: [PhotosPickerItem],
        into preferredDirPath: String,
        stageForAutoUpload: Bool
    ) async -> (importedPaths: [String], stagedBatchDir: String?, firstErrorMessage: String?) {
        sweepStalePhotoStaging()
        let fm = FileManager.default
        let destDir: URL
        let stagedBatchDir: String?
        if stageForAutoUpload {
            let batchURL = LocalSandboxFS.photoStageRootURL
                .appendingPathComponent("batch-\(UUID().uuidString)", isDirectory: true)
                .standardizedFileURL
            do {
                try fm.createDirectory(at: batchURL, withIntermediateDirectories: true)
                destDir = batchURL
                stagedBatchDir = batchURL.path
            } catch {
                return ([], nil, error.localizedDescription)
            }
        } else {
            destDir = LocalSandboxFS.approvedLocalDir(for: preferredDirPath)
            stagedBatchDir = nil
        }

        var imported: [String] = []
        var firstErrorMessage: String?

        for item in items {
            if Task.isCancelled { break }
            do {
                guard let picked = try await item.loadTransferable(type: PickedMediaFile.self) else {
                    if firstErrorMessage == nil {
                        firstErrorMessage = FileManagerErrorText.localImportFailed
                    }
                    continue
                }
                let stageDir = picked.fileURL.deletingLastPathComponent()
                defer { try? fm.removeItem(at: stageDir) }
                if Task.isCancelled { break }

                let safeName = FileTransferSafety.normalizedMediaImportName(
                    rawName: picked.fileURL.lastPathComponent,
                    fallbackPrefix: "media",
                    fallbackExtension: ""
                )
                let target = FileTransferSafety.uniqueDestinationURL(
                    in: destDir,
                    fileName: safeName,
                    fileManager: fm
                )
                do {
                    try fm.moveItem(at: picked.fileURL, to: target)
                } catch {
                    try fm.copyItem(at: picked.fileURL, to: target)
                }
                imported.append(target.standardizedFileURL.path)
            } catch {
                if firstErrorMessage == nil {
                    let desc = error.localizedDescription
                    firstErrorMessage = desc.isEmpty ? FileManagerErrorText.localImportFailed : desc
                }
            }
        }
        if Task.isCancelled || imported.isEmpty {
            removeStagedBatchDirectoryIfSafe(stagedBatchDir)
            return ([], nil, firstErrorMessage)
        }
        return (imported, stagedBatchDir, firstErrorMessage)
    }
}

extension WebRTCSessionEngine {
    public func importPhotoPickerItems(_ items: [PhotosPickerItem], autoUpload: Bool = true) {
        guard !items.isEmpty else { return }
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let curLocal = self.state.fileManagerState.local.currentPath
            let targetLocalDir = curLocal.isEmpty ? LocalSandboxFS.downloadsURL.path : curLocal
            let taskKey = UUID()
            let importTask = Task(priority: .userInitiated) { [weak self] in
                defer {
                    if let self {
                        self.withStateLock {
                            _ = self.photoImportTasks.removeValue(forKey: taskKey)
                        }
                    }
                }
                guard let self, !self.isClosed() else { return }
                let result = await PhotoLibraryFileImporter.importItems(
                    items,
                    into: targetLocalDir,
                    stageForAutoUpload: autoUpload
                )
                if Task.isCancelled || self.isClosed() {
                    PhotoLibraryFileImporter.removeStagedBatchDirectoryIfSafe(result.stagedBatchDir)
                    return
                }
                self.applyImportedLocalPaths(
                    result.importedPaths,
                    in: targetLocalDir,
                    firstErrorMessage: result.firstErrorMessage,
                    autoUpload: autoUpload,
                    stagedCleanupDir: result.stagedBatchDir
                )
            }
            let cancelledEarly: Bool = self.withStateLock {
                if self.closed { return true }
                self.photoImportTasks[taskKey] = importTask
                return false
            }
            if cancelledEarly {
                importTask.cancel()
            }
        }
    }
}

struct FileManagerImportPickersModifier: ViewModifier {
    @Binding var showFileImporter: Bool
    let importAutoUpload: Bool
    @Binding var photoPickerItems: [PhotosPickerItem]
    let transferEnabled: Bool
    let fileStore: SessionFileManagerStore

    func body(content: Content) -> some View {
        content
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
            .onChange(of: photoPickerItems) { selected in
                guard !selected.isEmpty else { return }
                photoPickerItems = []
                fileStore.importPhotoPickerItems(selected, autoUpload: transferEnabled)
            }
    }
}

extension View {
    func fileManagerImportPickers(
        showFileImporter: Binding<Bool>,
        importAutoUpload: Bool,
        photoPickerItems: Binding<[PhotosPickerItem]>,
        transferEnabled: Bool,
        fileStore: SessionFileManagerStore
    ) -> some View {
        modifier(FileManagerImportPickersModifier(
            showFileImporter: showFileImporter,
            importAutoUpload: importAutoUpload,
            photoPickerItems: photoPickerItems,
            transferEnabled: transferEnabled,
            fileStore: fileStore
        ))
    }
}

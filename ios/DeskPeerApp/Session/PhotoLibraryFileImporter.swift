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
        let stageDir = fm.temporaryDirectory
            .appendingPathComponent("deskpeer-photo-stage", isDirectory: true)
            .appendingPathComponent(UUID().uuidString, isDirectory: true)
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

    static func importItems(
        _ items: [PhotosPickerItem],
        into preferredDirPath: String
    ) async -> (importedPaths: [String], firstErrorMessage: String?) {
        let destDir = LocalSandboxFS.approvedLocalDir(for: preferredDirPath)
        let fm = FileManager.default
        var imported: [String] = []
        var firstErrorMessage: String?

        for item in items {
            do {
                guard let picked = try await item.loadTransferable(type: PickedMediaFile.self) else {
                    if firstErrorMessage == nil {
                        firstErrorMessage = FileManagerErrorText.localImportFailed
                    }
                    continue
                }
                let stageDir = picked.fileURL.deletingLastPathComponent()
                defer { try? fm.removeItem(at: stageDir) }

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
        return (imported, firstErrorMessage)
    }
}

extension WebRTCSessionEngine {
    public func importPhotoPickerItems(_ items: [PhotosPickerItem], autoUpload: Bool = true) {
        guard !items.isEmpty else { return }
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let curLocal = self.state.fileManagerState.local.currentPath
            let targetLocalDir = curLocal.isEmpty ? LocalSandboxFS.downloadsURL.path : curLocal
            Task.detached(priority: .userInitiated) { [weak self] in
                guard let self, !self.isClosed() else { return }
                let result = await PhotoLibraryFileImporter.importItems(items, into: targetLocalDir)
                guard !self.isClosed() else { return }
                self.applyImportedLocalPaths(
                    result.importedPaths,
                    in: targetLocalDir,
                    firstErrorMessage: result.firstErrorMessage,
                    autoUpload: autoUpload
                )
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

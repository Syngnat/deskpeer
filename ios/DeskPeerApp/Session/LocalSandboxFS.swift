import DeskPeerCore
import Foundation

struct LocalTransferItem: Sendable {
    let localPath: String
    let relPath: String
    let size: Int64
    let isDir: Bool
}

enum LocalSandboxFSError: LocalizedError {
    case invalidName
    case protectedPath
    case alreadyExists
    case outsideSandbox
    case noTransferableFiles
    case fileTooLarge(String)
    case tooManyFiles
    case batchTooLarge
    case ioFailed(String)

    var errorDescription: String? {
        switch self {
        case .invalidName:
            return FileManagerErrorText.invalidFileName
        case .protectedPath:
            return FileManagerErrorText.protectedPath
        case .alreadyExists:
            return FileManagerErrorText.fileAlreadyExists
        case .outsideSandbox:
            return FileManagerErrorText.invalidRelPath
        case .noTransferableFiles:
            return FileManagerErrorText.selectFilesFirst
        case .fileTooLarge:
            return FileManagerErrorText.localized(code: nil, fallback: "file exceeds 64 GiB")
        case .tooManyFiles:
            return FileManagerErrorText.localized(code: nil, fallback: "too many files")
        case .batchTooLarge:
            return FileManagerErrorText.localized(code: nil, fallback: "exceeds 256 GiB")
        case .ioFailed(let detail):
            return detail.isEmpty ? FileManagerErrorText.localized(code: nil, fallback: nil) : detail
        }
    }
}

enum LocalSandboxFS {
    static let downloadsFolderName = "DeskPeer Downloads"

    static var documentsURL: URL {
        let fm = FileManager.default
        let docs = fm.urls(for: .documentDirectory, in: .userDomainMask).first
            ?? fm.temporaryDirectory.appendingPathComponent("DeskPeerDocuments", isDirectory: true)
        if !fm.fileExists(atPath: docs.path) {
            try? fm.createDirectory(at: docs, withIntermediateDirectories: true)
        }
        return docs.standardizedFileURL
    }

    static var downloadsURL: URL {
        let fm = FileManager.default
        let dl = documentsURL.appendingPathComponent(downloadsFolderName, isDirectory: true).standardizedFileURL
        if !fm.fileExists(atPath: dl.path) {
            try? fm.createDirectory(at: dl, withIntermediateDirectories: true)
        }
        return dl
    }

    static var photoStageRootURL: URL {
        let fm = FileManager.default
        let root = fm.temporaryDirectory
            .appendingPathComponent("deskpeer-photo-stage", isDirectory: true)
            .standardizedFileURL
        if !fm.fileExists(atPath: root.path) {
            try? fm.createDirectory(at: root, withIntermediateDirectories: true)
        }
        return root
    }

    static func roots() -> [FSRoot] {
        let dl = downloadsURL
        let docs = documentsURL
        return [
            FSRoot(id: "local_all", label: "All", path: "", kind: "all"),
            FSRoot(id: "local_downloads", label: "Downloads", path: dl.path, kind: "quick"),
            FSRoot(id: "local_documents", label: "Documents", path: docs.path, kind: "quick"),
        ]
    }

    static func approvedLocalDir(for preferredPath: String) -> URL {
        let fallback = downloadsURL
        let trimmed = preferredPath.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return fallback }
        let candidate = URL(fileURLWithPath: trimmed).standardizedFileURL
        guard FileTransferSafety.isPathInsideContainer(candidate, container: documentsURL) else {
            return fallback
        }
        var isDir: ObjCBool = false
        if FileManager.default.fileExists(atPath: candidate.path, isDirectory: &isDir), isDir.boolValue {
            return candidate
        }
        return fallback
    }

    static func isProtectedRoot(_ url: URL) -> Bool {
        let std = url.standardizedFileURL.resolvingSymlinksInPath().path
        let docs = documentsURL.resolvingSymlinksInPath().path
        let dl = downloadsURL.resolvingSymlinksInPath().path
        return std == docs || std == dl || std == "/" || std.isEmpty
    }

    static func displayLabel(for path: String) -> String {
        let trimmed = path.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return L10n.t("全部") }
        let std = URL(fileURLWithPath: trimmed).standardizedFileURL.resolvingSymlinksInPath().path
        let docs = documentsURL.resolvingSymlinksInPath().path
        let dl = downloadsURL.resolvingSymlinksInPath().path
        if std == dl { return L10n.t("下载") }
        if std == docs { return L10n.t("文档") }
        return URL(fileURLWithPath: trimmed).lastPathComponent
    }

    static func buildBreadcrumbs(for path: String) -> [FSBreadcrumb] {
        var crumbs = [FSBreadcrumb(label: L10n.t("全部"), path: "")]
        let trimmed = path.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return crumbs }

        let targetURL = URL(fileURLWithPath: trimmed).standardizedFileURL
        guard FileTransferSafety.isPathInsideContainer(targetURL, container: documentsURL) else {
            return crumbs
        }
        let targetResolved = targetURL.resolvingSymlinksInPath().path
        let docsResolved = documentsURL.resolvingSymlinksInPath().path
        let dlResolved = downloadsURL.resolvingSymlinksInPath().path

        if targetResolved == dlResolved || targetResolved.hasPrefix(dlResolved + "/") {
            crumbs.append(FSBreadcrumb(label: L10n.t("下载"), path: downloadsURL.path))
            let suffix = String(targetResolved.dropFirst(dlResolved.count))
            var acc = downloadsURL
            for seg in suffix.split(separator: "/", omittingEmptySubsequences: true) {
                let s = String(seg)
                acc = acc.appendingPathComponent(s, isDirectory: true)
                crumbs.append(FSBreadcrumb(label: s, path: acc.path))
            }
            return crumbs
        }

        crumbs.append(FSBreadcrumb(label: L10n.t("文档"), path: documentsURL.path))
        let suffix = String(targetResolved.dropFirst(docsResolved.count))
        var acc = documentsURL
        for seg in suffix.split(separator: "/", omittingEmptySubsequences: true) {
            let s = String(seg)
            acc = acc.appendingPathComponent(s, isDirectory: true)
            crumbs.append(FSBreadcrumb(label: s, path: acc.path))
        }
        return crumbs
    }

    static func listDir(path: String) throws -> (resolved: String, parent: String, entries: [FSEntry]) {
        let fm = FileManager.default
        let docs = documentsURL
        let dl = downloadsURL
        let trimmed = path.trimmingCharacters(in: .whitespacesAndNewlines)

        if trimmed.isEmpty {
            let dlAttrs = try? fm.attributesOfItem(atPath: dl.path)
            let dlMod = (dlAttrs?[.modificationDate] as? Date).map { Int64($0.timeIntervalSince1970) } ?? 0
            let docsAttrs = try? fm.attributesOfItem(atPath: docs.path)
            let docsMod = (docsAttrs?[.modificationDate] as? Date).map { Int64($0.timeIntervalSince1970) } ?? 0
            let entries = [
                FSEntry(name: L10n.t("下载"), path: dl.path, isDir: true, size: 0, modTime: dlMod),
                FSEntry(name: L10n.t("文档"), path: docs.path, isDir: true, size: 0, modTime: docsMod),
            ]
            return ("", "", entries)
        }

        let targetURL = URL(fileURLWithPath: trimmed).standardizedFileURL
        guard FileTransferSafety.isPathInsideContainer(targetURL, container: docs) else {
            throw LocalSandboxFSError.outsideSandbox
        }

        let keys: [URLResourceKey] = [.isDirectoryKey, .fileSizeKey, .contentModificationDateKey, .isHiddenKey]
        let urls = try fm.contentsOfDirectory(at: targetURL, includingPropertiesForKeys: keys, options: [])
        var entries: [FSEntry] = []
        entries.reserveCapacity(urls.count)
        for item in urls {
            let name = item.lastPathComponent
            if FileTransferResume.isTemporaryTransferArtifact(name) { continue }
            if name == ".Trash" || name == ".DS_Store" { continue }
            let vals = try? item.resourceValues(forKeys: Set(keys))
            let isDir = vals?.isDirectory ?? false
            let size = isDir ? Int64(0) : Int64(vals?.fileSize ?? 0)
            let mod = vals?.contentModificationDate.map { Int64($0.timeIntervalSince1970) } ?? 0
            let hidden = vals?.isHidden ?? name.hasPrefix(".")
            entries.append(FSEntry(
                name: name,
                path: item.standardizedFileURL.path,
                isDir: isDir,
                size: size,
                modTime: mod,
                hidden: hidden
            ))
        }
        let sorted = FSPathHelper.sortEntries(entries)
        let targetResolved = targetURL.resolvingSymlinksInPath().path
        let docsResolved = docs.resolvingSymlinksInPath().path
        let parent: String
        if targetResolved == docsResolved {
            parent = ""
        } else {
            let parentURL = targetURL.deletingLastPathComponent().standardizedFileURL
            parent = FileTransferSafety.isPathInsideContainer(parentURL, container: docs) ? parentURL.path : ""
        }
        return (targetURL.path, parent, sorted)
    }

    @discardableResult
    static func makeDir(parentPath: String, name: String) throws -> FSEntry {
        guard let safe = FileTransferSafety.safeName(name) else {
            throw LocalSandboxFSError.invalidName
        }
        let parentURL = approvedLocalDir(for: parentPath)
        let target = parentURL.appendingPathComponent(safe, isDirectory: true).standardizedFileURL
        guard FileTransferSafety.isPathInsideContainer(target, container: documentsURL) else {
            throw LocalSandboxFSError.outsideSandbox
        }
        if FileManager.default.fileExists(atPath: target.path) {
            throw LocalSandboxFSError.alreadyExists
        }
        try FileManager.default.createDirectory(at: target, withIntermediateDirectories: false)
        return FSEntry(
            name: safe,
            path: target.path,
            isDir: true,
            size: 0,
            modTime: Wire.nowSeconds()
        )
    }

    @discardableResult
    static func rename(path: String, newName: String) throws -> String {
        guard let safe = FileTransferSafety.safeName(newName) else {
            throw LocalSandboxFSError.invalidName
        }
        let oldURL = URL(fileURLWithPath: path).standardizedFileURL
        guard FileTransferSafety.isPathInsideContainer(oldURL, container: documentsURL),
              !isProtectedRoot(oldURL) else {
            throw LocalSandboxFSError.protectedPath
        }
        let newURL = oldURL.deletingLastPathComponent().appendingPathComponent(safe).standardizedFileURL
        guard FileTransferSafety.isPathInsideContainer(newURL, container: documentsURL) else {
            throw LocalSandboxFSError.outsideSandbox
        }
        if oldURL.path == newURL.path {
            return newURL.path
        }
        if FileManager.default.fileExists(atPath: newURL.path) {
            throw LocalSandboxFSError.alreadyExists
        }
        try FileManager.default.moveItem(at: oldURL, to: newURL)
        return newURL.path
    }

    static func delete(paths: [String]) throws {
        guard !paths.isEmpty else { throw LocalSandboxFSError.noTransferableFiles }
        let fm = FileManager.default
        for raw in paths {
            let url = URL(fileURLWithPath: raw).standardizedFileURL
            guard FileTransferSafety.isPathInsideContainer(url, container: documentsURL),
                  !isProtectedRoot(url) else {
                throw LocalSandboxFSError.protectedPath
            }
            if fm.fileExists(atPath: url.path) {
                try fm.removeItem(at: url)
            }
        }
    }

    private static func isTemporaryPartFile(_ name: String) -> Bool {
        FileTransferResume.isTemporaryTransferArtifact(name)
    }

    static func importExternalURLs(_ urls: [URL], into preferredDirPath: String) -> (importedPaths: [String], firstErrorMessage: String?) {
        let destDir = approvedLocalDir(for: preferredDirPath)
        let fm = FileManager.default
        let coordinator = NSFileCoordinator(filePresenter: nil)
        var imported: [String] = []
        var firstErrorMessage: String?
        for url in urls {
            let accessed = url.startAccessingSecurityScopedResource()
            defer {
                if accessed {
                    url.stopAccessingSecurityScopedResource()
                }
            }
            var coordError: NSError?
            var copyError: Error?
            var copiedPath: String?
            coordinator.coordinate(readingItemAt: url, options: [], error: &coordError) { coordinatedURL in
                let rawName = coordinatedURL.lastPathComponent.isEmpty ? url.lastPathComponent : coordinatedURL.lastPathComponent
                let safeName = FileTransferSafety.safeName(rawName) ?? "imported-\(Wire.newId().prefix(6))"
                let target = FileTransferSafety.uniqueDestinationURL(in: destDir, fileName: safeName, fileManager: fm)
                do {
                    try fm.copyItem(at: coordinatedURL, to: target)
                    copiedPath = target.standardizedFileURL.path
                } catch {
                    copyError = error
                }
            }
            if let copiedPath {
                imported.append(copiedPath)
            } else if firstErrorMessage == nil {
                let err = copyError ?? coordError
                let desc = err?.localizedDescription ?? ""
                firstErrorMessage = desc.isEmpty ? FileManagerErrorText.localImportFailed : desc
            }
        }
        return (imported, firstErrorMessage)
    }

    static func collectTransferItems(
        paths: [String],
        maxFileSize: Int64 = FileTransferWire.maxFileSize,
        maxFolderBytes: Int64 = FileTransferWire.maxFolderTransferBytes
    ) throws -> (items: [LocalTransferItem], totalBytes: Int64) {
        guard !paths.isEmpty else { throw LocalSandboxFSError.noTransferableFiles }
        let fm = FileManager.default
        var items: [LocalTransferItem] = []
        var totalBytes: Int64 = 0

        for raw in paths {
            let url = URL(fileURLWithPath: raw).standardizedFileURL
            let inDocs = FileTransferSafety.isPathInsideContainer(url, container: documentsURL)
            let inPhotoStage = FileTransferSafety.isPathInsideContainer(url, container: photoStageRootURL)
            guard inDocs || inPhotoStage else {
                throw LocalSandboxFSError.outsideSandbox
            }
            let vals = try url.resourceValues(forKeys: [.isRegularFileKey, .isDirectoryKey, .isSymbolicLinkKey, .fileSizeKey])
            guard let baseName = FileTransferSafety.safeName(url.lastPathComponent) else {
                throw LocalSandboxFSError.invalidName
            }
            if vals.isSymbolicLink == true || isTemporaryPartFile(baseName) {
                continue
            }
            if vals.isRegularFile == true {
                let sz = Int64(vals.fileSize ?? 0)
                if sz > maxFileSize { throw LocalSandboxFSError.fileTooLarge(baseName) }
                totalBytes += sz
                if items.count + 1 > FileTransferWire.maxFolderTransferFiles { throw LocalSandboxFSError.tooManyFiles }
                if totalBytes > maxFolderBytes { throw LocalSandboxFSError.batchTooLarge }
                items.append(LocalTransferItem(localPath: url.path, relPath: baseName, size: sz, isDir: false))
                continue
            }
            guard vals.isDirectory == true else { continue }
            var foundAny = false
            let basePath = url.resolvingSymlinksInPath().path
            let prefix = basePath.hasSuffix("/") ? basePath : basePath + "/"
            if let enumerator = fm.enumerator(
                at: url,
                includingPropertiesForKeys: [.isRegularFileKey, .isDirectoryKey, .isSymbolicLinkKey, .fileSizeKey],
                options: [.skipsPackageDescendants]
            ) {
                while let nextObj = enumerator.nextObject() {
                    guard let curURL = nextObj as? URL else { continue }
                    let curName = curURL.lastPathComponent
                    if isTemporaryPartFile(curName) { continue }
                    let curVals = try? curURL.resourceValues(forKeys: [.isRegularFileKey, .isDirectoryKey, .isSymbolicLinkKey, .fileSizeKey])
                    if curVals?.isSymbolicLink == true {
                        if curVals?.isDirectory == true { enumerator.skipDescendants() }
                        continue
                    }
                    let curPath = curURL.resolvingSymlinksInPath().path
                    guard curPath.hasPrefix(prefix) else { continue }
                    let subRel = String(curPath.dropFirst(prefix.count))
                    guard !subRel.isEmpty,
                          let safeRel = FileTransferSafety.safeRelPath("\(baseName)/\(subRel)") else {
                        if curVals?.isDirectory == true { enumerator.skipDescendants() }
                        continue
                    }
                    if curVals?.isDirectory == true {
                        let children = ((try? fm.contentsOfDirectory(atPath: curURL.path)) ?? [])
                            .filter { !isTemporaryPartFile($0) }
                        if children.isEmpty {
                            if items.count + 1 > FileTransferWire.maxFolderTransferFiles { throw LocalSandboxFSError.tooManyFiles }
                            foundAny = true
                            items.append(LocalTransferItem(localPath: curURL.path, relPath: safeRel, size: 0, isDir: true))
                        }
                        continue
                    }
                    guard curVals?.isRegularFile == true else { continue }
                    let sz = Int64(curVals?.fileSize ?? 0)
                    if sz > maxFileSize { throw LocalSandboxFSError.fileTooLarge(safeRel) }
                    totalBytes += sz
                    if items.count + 1 > FileTransferWire.maxFolderTransferFiles { throw LocalSandboxFSError.tooManyFiles }
                    if totalBytes > maxFolderBytes { throw LocalSandboxFSError.batchTooLarge }
                    foundAny = true
                    items.append(LocalTransferItem(localPath: curURL.path, relPath: safeRel, size: sz, isDir: false))
                }
            }
            if !foundAny {
                if items.count + 1 > FileTransferWire.maxFolderTransferFiles { throw LocalSandboxFSError.tooManyFiles }
                items.append(LocalTransferItem(localPath: url.path, relPath: baseName, size: 0, isDir: true))
            }
        }

        if items.isEmpty {
            throw LocalSandboxFSError.noTransferableFiles
        }
        return (items, totalBytes)
    }
}

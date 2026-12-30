import Foundation

// MARK: - DataChannel "fs" Wire Models (matches internal/filetransfer/fs_protocol.go)

public enum FSMessageType {
    public static let hello = "hello"
    public static let roots = "roots"
    public static let list = "list"
    public static let mkdir = "mkdir"
    public static let rename = "rename"
    public static let delete = "delete"
    public static let download = "download"
    public static let downloadAck = "download_ack"
    public static let cancelTransfer = "cancel_transfer"
    public static let resumeQuery = "resume_query"
    public static let resumeAck = "resume_ack"
}

public enum FSCapability {
    public static let resumeV1 = "resume_v1"
    public static let streamingSHA256 = "streaming_sha256"
    public static let largeFiles = "large_files"
    public static let defaults: [String] = [resumeV1, streamingSHA256, largeFiles]

    public static func has(_ caps: [String]?, _ cap: String) -> Bool {
        guard let caps, !caps.isEmpty else { return false }
        let target = cap.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return caps.contains { $0.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == target }
    }
}

public struct FSRoot: Codable, Identifiable, Equatable, Sendable {
    public var id: String
    public var label: String
    public var path: String
    public var kind: String // "all" | "quick" | "drive"
    public var totalBytes: Int64
    public var freeBytes: Int64

    enum CodingKeys: String, CodingKey {
        case id, label, path, kind
        case totalBytes = "total_bytes"
        case freeBytes = "free_bytes"
    }

    public init(
        id: String,
        label: String,
        path: String,
        kind: String = "quick",
        totalBytes: Int64 = 0,
        freeBytes: Int64 = 0
    ) {
        self.id = id
        self.label = label
        self.path = path
        self.kind = kind
        self.totalBytes = totalBytes
        self.freeBytes = freeBytes
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        label = try c.decodeIfPresent(String.self, forKey: .label) ?? ""
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? "quick"
        totalBytes = try c.decodeIfPresent(Int64.self, forKey: .totalBytes) ?? 0
        freeBytes = try c.decodeIfPresent(Int64.self, forKey: .freeBytes) ?? 0
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(id, forKey: .id)
        try c.encode(label, forKey: .label)
        try c.encode(path, forKey: .path)
        try c.encode(kind, forKey: .kind)
        if totalBytes != 0 { try c.encode(totalBytes, forKey: .totalBytes) }
        if freeBytes != 0 { try c.encode(freeBytes, forKey: .freeBytes) }
    }
}

public struct FSEntry: Codable, Identifiable, Equatable, Sendable {
    public var name: String
    public var path: String
    public var isDir: Bool
    public var size: Int64
    public var modTime: Int64
    public var hidden: Bool
    public var readOnly: Bool

    public var id: String { path.isEmpty ? name : path }

    enum CodingKeys: String, CodingKey {
        case name, path, size, hidden
        case isDir = "is_dir"
        case modTime = "mod_time"
        case readOnly = "read_only"
    }

    public init(
        name: String,
        path: String,
        isDir: Bool = false,
        size: Int64 = 0,
        modTime: Int64 = 0,
        hidden: Bool = false,
        readOnly: Bool = false
    ) {
        self.name = name
        self.path = path
        self.isDir = isDir
        self.size = size
        self.modTime = modTime
        self.hidden = hidden
        self.readOnly = readOnly
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        isDir = try c.decodeIfPresent(Bool.self, forKey: .isDir) ?? false
        size = try c.decodeIfPresent(Int64.self, forKey: .size) ?? 0
        modTime = try c.decodeIfPresent(Int64.self, forKey: .modTime) ?? 0
        hidden = try c.decodeIfPresent(Bool.self, forKey: .hidden) ?? false
        readOnly = try c.decodeIfPresent(Bool.self, forKey: .readOnly) ?? false
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(name, forKey: .name)
        try c.encode(path, forKey: .path)
        try c.encode(isDir, forKey: .isDir)
        try c.encode(size, forKey: .size)
        try c.encode(modTime, forKey: .modTime)
        if hidden { try c.encode(hidden, forKey: .hidden) }
        if readOnly { try c.encode(readOnly, forKey: .readOnly) }
    }
}

public struct FSBreadcrumb: Identifiable, Equatable, Sendable {
    public var label: String
    public var path: String

    public var id: String { "\(path)|\(label)" }

    public init(label: String, path: String) {
        self.label = label
        self.path = path
    }
}

public struct FSMessage: Codable, Equatable, Sendable {
    public var type: String
    public var requestId: String?
    public var path: String?
    public var newPath: String?
    public var name: String?
    public var paths: [String]?
    public var transferId: String?
    public var ok: Bool?
    public var error: String?
    public var errorCode: String?
    public var platform: String?
    public var deviceName: String?
    public var separator: String?
    public var homeDir: String?
    public var downloadDir: String?
    public var roots: [FSRoot]?
    public var parent: String?
    public var entries: [FSEntry]?
    public var entry: FSEntry?
    public var chunkIdx: Int?
    public var chunkCnt: Int?
    public var fileCount: Int?
    public var totalBytes: Int64?
    public var emptyDirs: [String]?
    public var capabilities: [String]?
    public var resumeKey: String?
    public var fingerprint: String?
    public var fileSize: Int64?
    public var destDir: String?
    public var relPath: String?
    public var resumeOffset: Int64?
    public var tailSha256: String?
    public var skipRelPaths: [String]?

    public var isOK: Bool { ok == true }
    public var resolvedChunkIdx: Int { chunkIdx ?? 0 }
    public var resolvedChunkCnt: Int { chunkCnt ?? 1 }

    enum CodingKeys: String, CodingKey {
        case type, path, name, paths, ok, error, platform, separator, roots, parent, entries, entry
        case capabilities, fingerprint
        case requestId = "request_id"
        case newPath = "new_path"
        case transferId = "transfer_id"
        case errorCode = "error_code"
        case deviceName = "device_name"
        case homeDir = "home_dir"
        case downloadDir = "download_dir"
        case chunkIdx = "chunk_idx"
        case chunkCnt = "chunk_cnt"
        case fileCount = "file_count"
        case totalBytes = "total_bytes"
        case emptyDirs = "empty_dirs"
        case resumeKey = "resume_key"
        case fileSize = "file_size"
        case destDir = "dest_dir"
        case relPath = "rel_path"
        case resumeOffset = "resume_offset"
        case tailSha256 = "tail_sha256"
        case skipRelPaths = "skip_rel_paths"
    }

    public init(
        type: String,
        requestId: String? = nil,
        path: String? = nil,
        newPath: String? = nil,
        name: String? = nil,
        paths: [String]? = nil,
        transferId: String? = nil,
        ok: Bool? = nil,
        error: String? = nil,
        errorCode: String? = nil,
        platform: String? = nil,
        deviceName: String? = nil,
        separator: String? = nil,
        homeDir: String? = nil,
        downloadDir: String? = nil,
        roots: [FSRoot]? = nil,
        parent: String? = nil,
        entries: [FSEntry]? = nil,
        entry: FSEntry? = nil,
        chunkIdx: Int? = nil,
        chunkCnt: Int? = nil,
        fileCount: Int? = nil,
        totalBytes: Int64? = nil,
        emptyDirs: [String]? = nil,
        capabilities: [String]? = nil,
        resumeKey: String? = nil,
        fingerprint: String? = nil,
        fileSize: Int64? = nil,
        destDir: String? = nil,
        relPath: String? = nil,
        resumeOffset: Int64? = nil,
        tailSha256: String? = nil,
        skipRelPaths: [String]? = nil
    ) {
        self.type = type
        self.requestId = requestId
        self.path = path
        self.newPath = newPath
        self.name = name
        self.paths = paths
        self.transferId = transferId
        self.ok = ok
        self.error = error
        self.errorCode = errorCode
        self.platform = platform
        self.deviceName = deviceName
        self.separator = separator
        self.homeDir = homeDir
        self.downloadDir = downloadDir
        self.roots = roots
        self.parent = parent
        self.entries = entries
        self.entry = entry
        self.chunkIdx = chunkIdx
        self.chunkCnt = chunkCnt
        self.fileCount = fileCount
        self.totalBytes = totalBytes
        self.emptyDirs = emptyDirs
        self.capabilities = capabilities
        self.resumeKey = resumeKey
        self.fingerprint = fingerprint
        self.fileSize = fileSize
        self.destDir = destDir
        self.relPath = relPath
        self.resumeOffset = resumeOffset
        self.tailSha256 = tailSha256
        self.skipRelPaths = skipRelPaths
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        type = try c.decodeIfPresent(String.self, forKey: .type) ?? ""
        requestId = try c.decodeIfPresent(String.self, forKey: .requestId)
        path = try c.decodeIfPresent(String.self, forKey: .path)
        newPath = try c.decodeIfPresent(String.self, forKey: .newPath)
        name = try c.decodeIfPresent(String.self, forKey: .name)
        paths = try c.decodeIfPresent([String].self, forKey: .paths)
        transferId = try c.decodeIfPresent(String.self, forKey: .transferId)
        ok = try c.decodeIfPresent(Bool.self, forKey: .ok)
        error = try c.decodeIfPresent(String.self, forKey: .error)
        errorCode = try c.decodeIfPresent(String.self, forKey: .errorCode)
        platform = try c.decodeIfPresent(String.self, forKey: .platform)
        deviceName = try c.decodeIfPresent(String.self, forKey: .deviceName)
        separator = try c.decodeIfPresent(String.self, forKey: .separator)
        homeDir = try c.decodeIfPresent(String.self, forKey: .homeDir)
        downloadDir = try c.decodeIfPresent(String.self, forKey: .downloadDir)
        roots = try c.decodeIfPresent([FSRoot].self, forKey: .roots)
        parent = try c.decodeIfPresent(String.self, forKey: .parent)
        entries = try c.decodeIfPresent([FSEntry].self, forKey: .entries)
        entry = try c.decodeIfPresent(FSEntry.self, forKey: .entry)
        chunkIdx = try c.decodeIfPresent(Int.self, forKey: .chunkIdx)
        chunkCnt = try c.decodeIfPresent(Int.self, forKey: .chunkCnt)
        fileCount = try c.decodeIfPresent(Int.self, forKey: .fileCount)
        totalBytes = try c.decodeIfPresent(Int64.self, forKey: .totalBytes)
        emptyDirs = try c.decodeIfPresent([String].self, forKey: .emptyDirs)
        capabilities = try c.decodeIfPresent([String].self, forKey: .capabilities)
        resumeKey = try c.decodeIfPresent(String.self, forKey: .resumeKey)
        fingerprint = try c.decodeIfPresent(String.self, forKey: .fingerprint)
        fileSize = try c.decodeIfPresent(Int64.self, forKey: .fileSize)
        destDir = try c.decodeIfPresent(String.self, forKey: .destDir)
        relPath = try c.decodeIfPresent(String.self, forKey: .relPath)
        resumeOffset = try c.decodeIfPresent(Int64.self, forKey: .resumeOffset)
        tailSha256 = try c.decodeIfPresent(String.self, forKey: .tailSha256)
        skipRelPaths = try c.decodeIfPresent([String].self, forKey: .skipRelPaths)
    }
}

// MARK: - Chunked List Reassembler (matches internal/filetransfer/fs_protocol.go)

public struct FSListAssembler: Sendable {
    private struct PendingList: Sendable {
        var chunks: [Int: [FSEntry]]
        var chunkCnt: Int
    }

    public static let maxPendingAssemblies = 8
    public static let maxChunkCount = 4096
    private var pending: [String: PendingList] = [:]
    private var order: [String] = []

    public init() {}

    /// Ingests a `list` frame. Returns merged entries in chunk order once all chunks arrive, or `nil` while incomplete.
    public mutating func add(_ msg: FSMessage) -> [FSEntry]? {
        let count = msg.resolvedChunkCnt
        let index = msg.resolvedChunkIdx
        let reqId = msg.requestId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        if count <= 1 {
            return msg.entries ?? []
        }
        guard count <= Self.maxChunkCount, index >= 0, index < count, !reqId.isEmpty else {
            return nil
        }
        var state = pending[reqId]
        if state == nil || state?.chunkCnt != count {
            while pending.count >= Self.maxPendingAssemblies && !order.isEmpty {
                let oldest = order.removeFirst()
                pending.removeValue(forKey: oldest)
            }
            state = PendingList(chunks: [:], chunkCnt: count)
            order.removeAll { $0 == reqId }
            order.append(reqId)
        }
        state?.chunks[index] = msg.entries ?? []
        guard let updated = state else { return nil }
        if updated.chunks.count < updated.chunkCnt {
            pending[reqId] = updated
            return nil
        }
        var merged: [FSEntry] = []
        for i in 0..<updated.chunkCnt {
            if let batch = updated.chunks[i] {
                merged.append(contentsOf: batch)
            }
        }
        pending.removeValue(forKey: reqId)
        order.removeAll { $0 == reqId }
        return merged
    }

    public mutating func reset() {
        pending.removeAll()
        order.removeAll()
    }
}

// MARK: - DataChannel "files" Binary Framing & Safety (matches internal/filetransfer/filetransfer.go)

public struct FileTransferManifest: Codable, Equatable, Sendable {
    public var id: String
    public var name: String
    public var size: Int64
    public var sha256: String
    public var modified: String?
    public var purpose: String?
    public var batchId: String?
    public var batchIndex: Int?
    public var batchCount: Int?
    public var destDir: String?
    public var relPath: String?
    public var transferId: String?
    public var offset: Int64?
    public var resumeKey: String?
    public var fingerprint: String?

    public var resolvedOffset: Int64 { offset ?? 0 }

    enum CodingKeys: String, CodingKey {
        case id, name, size, sha256, modified, purpose, offset, fingerprint
        case batchId = "batch_id"
        case batchIndex = "batch_index"
        case batchCount = "batch_count"
        case destDir = "dest_dir"
        case relPath = "rel_path"
        case transferId = "transfer_id"
        case resumeKey = "resume_key"
    }

    public init(
        id: String,
        name: String,
        size: Int64,
        sha256: String = "",
        modified: String? = nil,
        purpose: String? = nil,
        batchId: String? = nil,
        batchIndex: Int? = nil,
        batchCount: Int? = nil,
        destDir: String? = nil,
        relPath: String? = nil,
        transferId: String? = nil,
        offset: Int64? = nil,
        resumeKey: String? = nil,
        fingerprint: String? = nil
    ) {
        self.id = id
        self.name = name
        self.size = size
        self.sha256 = sha256
        self.modified = modified
        self.purpose = purpose
        self.batchId = batchId
        self.batchIndex = batchIndex
        self.batchCount = batchCount
        self.destDir = destDir
        self.relPath = relPath
        self.transferId = transferId
        self.offset = offset
        self.resumeKey = resumeKey
        self.fingerprint = fingerprint
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        size = try c.decodeIfPresent(Int64.self, forKey: .size) ?? 0
        sha256 = try c.decodeIfPresent(String.self, forKey: .sha256) ?? ""
        modified = try c.decodeIfPresent(String.self, forKey: .modified)
        purpose = try c.decodeIfPresent(String.self, forKey: .purpose)
        batchId = try c.decodeIfPresent(String.self, forKey: .batchId)
        batchIndex = try c.decodeIfPresent(Int.self, forKey: .batchIndex)
        batchCount = try c.decodeIfPresent(Int.self, forKey: .batchCount)
        destDir = try c.decodeIfPresent(String.self, forKey: .destDir)
        relPath = try c.decodeIfPresent(String.self, forKey: .relPath)
        transferId = try c.decodeIfPresent(String.self, forKey: .transferId)
        offset = try c.decodeIfPresent(Int64.self, forKey: .offset)
        resumeKey = try c.decodeIfPresent(String.self, forKey: .resumeKey)
        fingerprint = try c.decodeIfPresent(String.self, forKey: .fingerprint)
    }
}

public struct FileTransferComplete: Codable, Equatable, Sendable {
    public var id: String
    public var sha256: String?
    public var rangeSha256: String?

    enum CodingKeys: String, CodingKey {
        case id, sha256
        case rangeSha256 = "range_sha256"
    }

    public init(id: String, sha256: String? = nil, rangeSha256: String? = nil) {
        self.id = id
        self.sha256 = sha256
        self.rangeSha256 = rangeSha256
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        sha256 = try c.decodeIfPresent(String.self, forKey: .sha256)
        rangeSha256 = try c.decodeIfPresent(String.self, forKey: .rangeSha256)
    }
}

public struct FileTransferCancel: Codable, Equatable, Sendable {
    public var id: String
    public var reason: String?

    public init(id: String, reason: String? = nil) {
        self.id = id
        self.reason = reason
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        reason = try c.decodeIfPresent(String.self, forKey: .reason)
    }
}

public enum FileTransferFrame: Equatable, Sendable {
    case manifest(FileTransferManifest)
    case chunk(id: String, offset: Int64, payload: Data)
    case complete(FileTransferComplete)
    case cancel(FileTransferCancel)
}

public enum FileTransferWireError: Error, Equatable, Sendable {
    case emptyFrame
    case unknownFrameType(UInt8)
    case invalidFileId
    case negativeOffset
    case truncatedChunk
    case decodeFailed
}

public enum FileTransferWire {
    public static let chunkSize = 60 * 1024
    public static let maxBufferedBytes: UInt64 = 512 * 1024
    public static let legacyMaxFileSize: Int64 = 2 * 1024 * 1024 * 1024
    public static let maxFileSize: Int64 = 64 * 1024 * 1024 * 1024
    public static let maxFolderTransferFiles = 2000
    public static let legacyMaxFolderTransferBytes: Int64 = 8 * 1024 * 1024 * 1024
    public static let maxFolderTransferBytes: Int64 = 256 * 1024 * 1024 * 1024
    public static let resumeCheckpointBytes: Int64 = 4 * 1024 * 1024
    public static let resumeTailVerifyBytes: Int64 = 64 * 1024
    public static let resumeFreeSpaceHeadroom: Int64 = 128 * 1024 * 1024
    public static let resumeTTLSeconds: Int64 = 72 * 3600
    public static let resumeFingerprintPrefix = "dp-fp-v1:"
    public static let cancelReasonDisconnect = "disconnect"
    public static let maxFSFrameBytes = 52 * 1024
    public static let purposeClipboard = "clipboard"

    public static let frameManifest: UInt8 = 1
    public static let frameChunk: UInt8 = 2
    public static let frameComplete: UInt8 = 3
    public static let frameCancel: UInt8 = 4
    public static let chunkHeaderSize = 1 + 32 + 8

    public static func encodeManifest(_ manifest: FileTransferManifest) throws -> Data {
        let json = try Wire.encoder.encode(manifest)
        var out = Data(capacity: 1 + json.count)
        out.append(frameManifest)
        out.append(json)
        return out
    }

    public static func encodeComplete(_ complete: FileTransferComplete) throws -> Data {
        let json = try Wire.encoder.encode(complete)
        var out = Data(capacity: 1 + json.count)
        out.append(frameComplete)
        out.append(json)
        return out
    }

    public static func encodeCancel(_ cancel: FileTransferCancel) throws -> Data {
        let json = try Wire.encoder.encode(cancel)
        var out = Data(capacity: 1 + json.count)
        out.append(frameCancel)
        out.append(json)
        return out
    }

    public static func encodeChunk(id: String, offset: Int64, payload: Data) throws -> Data {
        let idBytes = Array(id.utf8)
        guard idBytes.count == 32 else { throw FileTransferWireError.invalidFileId }
        guard offset >= 0 else { throw FileTransferWireError.negativeOffset }
        var out = Data(capacity: chunkHeaderSize + payload.count)
        out.append(frameChunk)
        out.append(contentsOf: idBytes)
        var bigEndianOffset = UInt64(offset).bigEndian
        withUnsafeBytes(of: &bigEndianOffset) { out.append(contentsOf: $0) }
        out.append(payload)
        return out
    }

    public static func decodeFrame(_ data: Data) throws -> FileTransferFrame {
        guard let first = data.first else { throw FileTransferWireError.emptyFrame }
        switch first {
        case frameManifest:
            guard let manifest = try? Wire.decoder.decode(FileTransferManifest.self, from: data.dropFirst()) else {
                throw FileTransferWireError.decodeFailed
            }
            return .manifest(manifest)
        case frameComplete:
            guard let complete = try? Wire.decoder.decode(FileTransferComplete.self, from: data.dropFirst()) else {
                throw FileTransferWireError.decodeFailed
            }
            return .complete(complete)
        case frameCancel:
            guard let cancel = try? Wire.decoder.decode(FileTransferCancel.self, from: data.dropFirst()) else {
                throw FileTransferWireError.decodeFailed
            }
            return .cancel(cancel)
        case frameChunk:
            guard data.count >= chunkHeaderSize else { throw FileTransferWireError.truncatedChunk }
            let base = data.startIndex
            let idSlice = data[data.index(base, offsetBy: 1)..<data.index(base, offsetBy: 33)]
            guard let id = String(bytes: idSlice, encoding: .utf8), id.utf8.count == 32 else {
                throw FileTransferWireError.invalidFileId
            }
            var rawOffset: UInt64 = 0
            let offStart = data.index(base, offsetBy: 33)
            let offEnd = data.index(base, offsetBy: 41)
            for b in data[offStart..<offEnd] {
                rawOffset = (rawOffset << 8) | UInt64(b)
            }
            guard rawOffset <= UInt64(Int64.max) else { throw FileTransferWireError.negativeOffset }
            let payload = Data(data[offEnd...])
            return .chunk(id: id, offset: Int64(rawOffset), payload: payload)
        default:
            throw FileTransferWireError.unknownFrameType(first)
        }
    }
}

public enum FileTransferSafety {
    private static let forbiddenChars = CharacterSet(charactersIn: "<>:\"|?*")

    /// Mirrors Go `filetransfer.SafeName`: rejects empty, `.`, `..`, and path separators; sanitizes control/reserved chars.
    public static func safeName(_ raw: String) -> String? {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, trimmed != ".", trimmed != "..",
              !trimmed.contains("/"), !trimmed.contains("\\") else {
            return nil
        }
        var out = ""
        out.reserveCapacity(trimmed.count)
        for scalar in trimmed.unicodeScalars {
            if scalar.value < 0x20 || forbiddenChars.contains(scalar) {
                out.append("_")
            } else {
                out.unicodeScalars.append(scalar)
            }
        }
        let cleaned = out.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !cleaned.isEmpty, cleaned != ".", cleaned != ".." else {
            return nil
        }
        return cleaned
    }

    /// Mirrors Go `filetransfer.SafeRelPath`: validates forward-slash relative paths, rejecting traversal, absolute paths,
    /// backslashes, drive prefixes (`:`), and excessive nesting (> 16).
    public static func safeRelPath(_ raw: String) -> String? {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty,
              !trimmed.hasPrefix("/"),
              !trimmed.hasSuffix("/"),
              !trimmed.contains("\\") else {
            return nil
        }
        let parts = trimmed.split(separator: "/", omittingEmptySubsequences: false).map(String.init)
        guard !parts.isEmpty, parts.count <= 16 else { return nil }
        var cleaned: [String] = []
        cleaned.reserveCapacity(parts.count)
        for part in parts {
            if part.contains(":") { return nil }
            guard let safe = safeName(part) else { return nil }
            cleaned.append(safe)
        }
        return cleaned.joined(separator: "/")
    }

    public static func isValidSHA256Hex(_ value: String) -> Bool {
        guard value.utf8.count == 64 else { return false }
        for b in value.utf8 {
            let isDigit = (b >= 0x30 && b <= 0x39)
            let isLower = (b >= 0x61 && b <= 0x66)
            let isUpper = (b >= 0x41 && b <= 0x46)
            if !(isDigit || isLower || isUpper) { return false }
        }
        return true
    }

    public static func isValidFileId(_ value: String) -> Bool {
        guard value.utf8.count == 32 else { return false }
        for b in value.utf8 {
            let isDigit = (b >= 0x30 && b <= 0x39)
            let isLower = (b >= 0x61 && b <= 0x66)
            let isUpper = (b >= 0x41 && b <= 0x46)
            if !(isDigit || isLower || isUpper) { return false }
        }
        return true
    }

    /// Ensures `candidate` is strictly equal to or inside `container` using standardized paths.
    public static func isPathInsideContainer(_ candidate: URL, container: URL) -> Bool {
        let base = container.standardizedFileURL.resolvingSymlinksInPath().path
        let target = candidate.standardizedFileURL.resolvingSymlinksInPath().path
        if target == base { return true }
        let prefix = base.hasSuffix("/") ? base : base + "/"
        return target.hasPrefix(prefix)
    }

    public static func uniqueDestinationURL(
        in directory: URL,
        fileName: String,
        fileManager: FileManager = .default
    ) -> URL {
        let direct = directory.appendingPathComponent(fileName)
        if !fileManager.fileExists(atPath: direct.path) {
            return direct
        }
        let ext = direct.pathExtension
        let stem = ext.isEmpty ? fileName : String(fileName.dropLast(ext.count + 1))
        for idx in 1...9999 {
            let candidateName = ext.isEmpty ? "\(stem) (\(idx))" : "\(stem) (\(idx)).\(ext)"
            let url = directory.appendingPathComponent(candidateName)
            if !fileManager.fileExists(atPath: url.path) {
                return url
            }
        }
        return directory.appendingPathComponent("\(stem)-\(Wire.newId().prefix(8))\(ext.isEmpty ? "" : ".\(ext)")")
    }

    public static func normalizedMediaImportName(
        rawName: String,
        fallbackPrefix: String = "media",
        fallbackExtension: String = ""
    ) -> String {
        let cleanPrefix = safeName(fallbackPrefix) ?? "media"
        let cleanExt = fallbackExtension
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .trimmingCharacters(in: CharacterSet(charactersIn: "."))
            .lowercased()
        let validExt = (!cleanExt.isEmpty && cleanExt.count <= 8 && cleanExt.unicodeScalars.allSatisfy { CharacterSet.alphanumerics.contains($0) })
            ? cleanExt
            : ""
        let extSuffix = validExt.isEmpty ? "" : ".\(validExt)"

        guard let cleaned = safeName(rawName) else {
            return "\(cleanPrefix)-\(Wire.newId().prefix(8))\(extSuffix)"
        }
        if let dotIdx = cleaned.lastIndex(of: "."),
           dotIdx > cleaned.startIndex,
           cleaned.index(after: dotIdx) < cleaned.endIndex {
            return cleaned
        }
        return "\(cleaned)\(extSuffix)"
    }
}

// MARK: - Breadcrumbs & Formatting Helpers

public enum FSPathHelper {
    /// Mirrors Go `filetransfer.BuildBreadcrumbs` for both Windows (`E:\Desktop`, `\\srv\share\dir`) and POSIX (`/Users/foo`).
    public static func buildBreadcrumbs(
        path: String,
        separator: String,
        allLabel: String = CoreL10n.t("全部")
    ) -> [FSBreadcrumb] {
        var crumbs = [FSBreadcrumb(label: allLabel, path: "")]
        let trimmed = path.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return crumbs }

        let chars = Array(trimmed)
        let hasDrivePrefix = chars.count >= 2 && chars[1] == ":" &&
            ((chars[0] >= "A" && chars[0] <= "Z") || (chars[0] >= "a" && chars[0] <= "z"))
        let isWindows = separator == "\\" || hasDrivePrefix || trimmed.hasPrefix("\\\\")

        if isWindows {
            var norm = trimmed.replacingOccurrences(of: "/", with: "\\")
            while norm.hasSuffix("\\") && norm.count > 2 {
                norm.removeLast()
            }
            if norm.hasSuffix("\\") && norm.count == 3 && Array(norm)[1] == ":" {
                norm.removeLast()
            }
            if norm.count == 2 && Array(norm)[1] == ":" {
                crumbs.append(FSBreadcrumb(label: norm, path: norm + "\\"))
                return crumbs
            }
            if norm.hasPrefix("\\\\") {
                let rest = String(norm.dropFirst(2))
                let parts = rest.split(separator: "\\", omittingEmptySubsequences: false).map(String.init)
                if parts.count >= 2 && !parts[0].isEmpty && !parts[1].isEmpty {
                    var acc = "\\\\\(parts[0])\\\(parts[1])"
                    crumbs.append(FSBreadcrumb(label: acc, path: acc))
                    for seg in parts.dropFirst(2) where !seg.isEmpty {
                        acc += "\\\(seg)"
                        crumbs.append(FSBreadcrumb(label: seg, path: acc))
                    }
                    return crumbs
                }
            }
            let parts = norm.split(separator: "\\", omittingEmptySubsequences: true).map(String.init)
            var acc = ""
            for (i, seg) in parts.enumerated() {
                if i == 0 && seg.count == 2 && Array(seg)[1] == ":" {
                    acc = seg + "\\"
                    crumbs.append(FSBreadcrumb(label: seg, path: acc))
                    continue
                }
                if acc.hasSuffix("\\") {
                    acc += seg
                } else if !acc.isEmpty {
                    acc += "\\\(seg)"
                } else {
                    acc = seg
                }
                crumbs.append(FSBreadcrumb(label: seg, path: acc))
            }
            return crumbs
        }

        // POSIX path
        if trimmed == "/" {
            crumbs.append(FSBreadcrumb(label: "/", path: "/"))
            return crumbs
        }
        let parts = trimmed.split(separator: "/", omittingEmptySubsequences: true).map(String.init)
        var acc = ""
        for seg in parts {
            acc += "/\(seg)"
            crumbs.append(FSBreadcrumb(label: seg, path: acc))
        }
        return crumbs
    }

    public static func formatSize(_ size: Int64, isDir: Bool = false) -> String {
        if isDir { return "--" }
        if size < 0 { return "0 B" }
        let kb: Double = 1024
        let mb: Double = 1024 * kb
        let gb: Double = 1024 * mb
        let value = Double(size)
        if value >= gb { return String(format: "%.1f GB", value / gb) }
        if value >= mb { return String(format: "%.1f MB", value / mb) }
        if value >= kb { return String(format: "%.1f KB", value / kb) }
        return "\(size) B"
    }

    public static func formatModTime(_ unixSec: Int64) -> String {
        guard unixSec > 0 else { return "--" }
        let date = Date(timeIntervalSince1970: TimeInterval(unixSec))
        let cal = Calendar.current
        let comps = cal.dateComponents([.month, .day, .hour, .minute], from: date)
        return String(
            format: "%02d-%02d %02d:%02d",
            comps.month ?? 1,
            comps.day ?? 1,
            comps.hour ?? 0,
            comps.minute ?? 0
        )
    }

    public static func localizedRootLabel(_ root: FSRoot) -> String {
        switch root.id.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "all_disks": return CoreL10n.t("全部磁盘")
        case "local_all": return CoreL10n.t("全部")
        case "desktop": return CoreL10n.t("桌面")
        case "downloads", "local_downloads": return CoreL10n.t("下载")
        case "documents", "local_documents": return CoreL10n.t("文档")
        case "pictures": return CoreL10n.t("图片")
        case "home": return CoreL10n.t("主目录")
        default: return root.label.isEmpty ? root.path : root.label
        }
    }

    public static func sortEntries(_ entries: [FSEntry]) -> [FSEntry] {
        entries.sorted { a, b in
            if a.isDir != b.isDir { return a.isDir }
            let la = a.name.lowercased()
            let lb = b.name.lowercased()
            if la != lb { return la < lb }
            return a.name < b.name
        }
    }

    public static func filterEntries(_ entries: [FSEntry], query: String) -> [FSEntry] {
        let q = query.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !q.isEmpty else { return entries }
        return entries.filter { $0.name.lowercased().contains(q) }
    }

    public static func lastPathComponent(_ path: String, separator: String) -> String {
        let trimmed = path.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return "" }
        let sep: Character = (separator == "\\" || trimmed.contains("\\")) ? "\\" : "/"
        var cleaned = trimmed
        while cleaned.count > 1 && cleaned.last == sep {
            cleaned.removeLast()
        }
        if let idx = cleaned.lastIndex(of: sep) {
            let tail = String(cleaned[cleaned.index(after: idx)...])
            return tail.isEmpty ? cleaned : tail
        }
        return cleaned
    }
}

// MARK: - Transfer Queue & Dual-Pane State Machine

public enum FileTransferDirection: String, Equatable, Sendable {
    case upload
    case download
}

public enum FileTransferStatus: String, Equatable, Sendable {
    case queued
    case running
    case completed
    case failed
    case canceled
}

public struct FileTransferJob: Identifiable, Equatable, Sendable {
    public var id: String
    public var direction: FileTransferDirection
    public var title: String
    public var fileCount: Int
    public var completedFiles: Int
    public var transferredBytes: Int64
    public var totalBytes: Int64
    public var currentFileName: String
    public var destSummary: String
    public var status: FileTransferStatus
    public var error: String?
    public var resumable: Bool
    public var createdAt: Int64

    public init(
        id: String,
        direction: FileTransferDirection,
        title: String,
        fileCount: Int = 1,
        completedFiles: Int = 0,
        transferredBytes: Int64 = 0,
        totalBytes: Int64 = 0,
        currentFileName: String = "",
        destSummary: String = "",
        status: FileTransferStatus = .queued,
        error: String? = nil,
        resumable: Bool = false,
        createdAt: Int64 = Wire.nowSeconds()
    ) {
        self.id = id
        self.direction = direction
        self.title = title
        self.fileCount = fileCount
        self.completedFiles = completedFiles
        self.transferredBytes = transferredBytes
        self.totalBytes = totalBytes
        self.currentFileName = currentFileName
        self.destSummary = destSummary
        self.status = status
        self.error = error
        self.resumable = resumable
        self.createdAt = createdAt
    }

    public var isTerminal: Bool {
        status == .completed || status == .failed || status == .canceled
    }

    public var isActive: Bool {
        status == .queued || status == .running
    }

    public var canResume: Bool {
        status == .failed && resumable
    }

    public var progress: Double {
        if status == .completed { return 1.0 }
        if totalBytes > 0 {
            return min(max(Double(transferredBytes) / Double(totalBytes), 0.0), 1.0)
        }
        if fileCount > 0 && completedFiles > 0 {
            return min(max(Double(completedFiles) / Double(fileCount), 0.0), 1.0)
        }
        return 0.0
    }
}

public struct FileTransferQueueState: Equatable, Sendable {
    public static let maxRetainedJobs = 100

    public var jobs: [FileTransferJob]
    public var expanded: Bool

    public init(jobs: [FileTransferJob] = [], expanded: Bool = false) {
        self.jobs = jobs
        self.expanded = expanded
    }

    public var activeCount: Int {
        jobs.filter(\.isActive).count
    }

    public var completedCount: Int {
        jobs.filter(\.isTerminal).count
    }

    public var hasClearableJobs: Bool {
        jobs.contains(where: \.isTerminal)
    }

    public var resumableCount: Int {
        jobs.filter(\.canResume).count
    }

    public var hasResumableJobs: Bool {
        jobs.contains(where: \.canResume)
    }

    public mutating func enqueue(_ job: FileTransferJob) {
        jobs.insert(job, at: 0)
        if jobs.count > Self.maxRetainedJobs {
            while jobs.count > Self.maxRetainedJobs,
                  let idx = jobs.lastIndex(where: \.isTerminal) {
                jobs.remove(at: idx)
            }
        }
    }

    public mutating func markRunning(transferId: String, currentFileName: String? = nil) {
        guard let idx = jobs.firstIndex(where: { $0.id == transferId }), !jobs[idx].isTerminal else { return }
        jobs[idx].status = .running
        if let name = currentFileName, !name.isEmpty {
            jobs[idx].currentFileName = name
        }
    }

    public mutating func markDownloadAck(
        transferId: String,
        fileCount: Int,
        totalBytes: Int64,
        ok: Bool,
        error: String?,
        baseCompletedFiles: Int = 0,
        baseCompletedBytes: Int64 = 0
    ) {
        guard let idx = jobs.firstIndex(where: { $0.id == transferId }), !jobs[idx].isTerminal else { return }
        if !ok {
            jobs[idx].status = .failed
            jobs[idx].error = FileManagerErrorText.localized(code: nil, fallback: error)
            return
        }
        let totalFiles = max(0, baseCompletedFiles) + max(0, fileCount)
        let totalExpectedBytes = max(0, baseCompletedBytes) + max(0, totalBytes)
        jobs[idx].fileCount = totalFiles
        jobs[idx].totalBytes = max(jobs[idx].totalBytes, totalExpectedBytes)
        if totalFiles == 0 {
            jobs[idx].status = .completed
            jobs[idx].completedFiles = 0
            jobs[idx].transferredBytes = totalExpectedBytes
        } else if jobs[idx].completedFiles >= totalFiles {
            jobs[idx].status = .completed
            if totalExpectedBytes > 0 {
                jobs[idx].transferredBytes = max(jobs[idx].transferredBytes, totalExpectedBytes)
            }
        } else {
            jobs[idx].status = .running
        }
    }

    public mutating func updateProgress(
        transferId: String,
        transferredBytes: Int64,
        totalBytes: Int64? = nil,
        currentFileName: String? = nil
    ) {
        guard let idx = jobs.firstIndex(where: { $0.id == transferId }), !jobs[idx].isTerminal else { return }
        jobs[idx].status = .running
        if let totalBytes, totalBytes >= 0 {
            jobs[idx].totalBytes = totalBytes
        }
        let clamped = jobs[idx].totalBytes > 0
            ? min(max(0, transferredBytes), jobs[idx].totalBytes)
            : max(0, transferredBytes)
        jobs[idx].transferredBytes = clamped
        if let currentFileName, !currentFileName.isEmpty {
            jobs[idx].currentFileName = currentFileName
        }
    }

    public mutating func markFileCompleted(transferId: String, completedBytesTotal: Int64) {
        guard let idx = jobs.firstIndex(where: { $0.id == transferId }), !jobs[idx].isTerminal else { return }
        jobs[idx].completedFiles += 1
        jobs[idx].transferredBytes = max(jobs[idx].transferredBytes, completedBytesTotal)
        if jobs[idx].fileCount > 0 && jobs[idx].completedFiles >= jobs[idx].fileCount {
            jobs[idx].status = .completed
            if jobs[idx].totalBytes > 0 {
                jobs[idx].transferredBytes = jobs[idx].totalBytes
            }
        }
    }

    public mutating func markCompleted(transferId: String) {
        guard let idx = jobs.firstIndex(where: { $0.id == transferId }), !jobs[idx].isTerminal else { return }
        jobs[idx].status = .completed
        jobs[idx].completedFiles = max(jobs[idx].completedFiles, jobs[idx].fileCount)
        if jobs[idx].totalBytes > 0 {
            jobs[idx].transferredBytes = jobs[idx].totalBytes
        }
    }

    public mutating func markFailed(transferId: String, error: String, resumable: Bool = false) {
        guard let idx = jobs.firstIndex(where: { $0.id == transferId }), !jobs[idx].isTerminal else { return }
        jobs[idx].status = .failed
        jobs[idx].error = error
        jobs[idx].resumable = resumable
    }

    public mutating func markCanceled(transferId: String) {
        guard let idx = jobs.firstIndex(where: { $0.id == transferId }), !jobs[idx].isTerminal else { return }
        jobs[idx].status = .canceled
        jobs[idx].resumable = false
    }

    public mutating func markResuming(transferId: String) {
        guard let idx = jobs.firstIndex(where: { $0.id == transferId }), jobs[idx].canResume else { return }
        jobs[idx].status = .queued
        jobs[idx].error = nil
        jobs[idx].resumable = false
        if jobs[idx].direction != .download {
            jobs[idx].completedFiles = 0
        }
    }

    public mutating func failAllActive(direction: FileTransferDirection? = nil, error: String, resumable: Bool = false) {
        for idx in jobs.indices where jobs[idx].isActive {
            if let direction, jobs[idx].direction != direction { continue }
            jobs[idx].status = .failed
            jobs[idx].error = error
            jobs[idx].resumable = resumable
        }
    }

    public mutating func clearCompleted() {
        jobs.removeAll(where: \.isTerminal)
    }
}

public struct FilePaneState: Equatable, Sendable {
    public var roots: [FSRoot]
    public var currentPath: String
    public var parentPath: String
    public var separator: String
    public var entries: [FSEntry]
    public var selectedPaths: Set<String>
    public var filterQuery: String
    public var isLoading: Bool
    public var error: String?

    public init(
        roots: [FSRoot] = [],
        currentPath: String = "",
        parentPath: String = "",
        separator: String = "/",
        entries: [FSEntry] = [],
        selectedPaths: Set<String> = [],
        filterQuery: String = "",
        isLoading: Bool = false,
        error: String? = nil
    ) {
        self.roots = roots
        self.currentPath = currentPath
        self.parentPath = parentPath
        self.separator = separator
        self.entries = entries
        self.selectedPaths = selectedPaths
        self.filterQuery = filterQuery
        self.isLoading = isLoading
        self.error = error
    }

    public var canGoUp: Bool {
        !currentPath.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    public var filteredEntries: [FSEntry] {
        FSPathHelper.filterEntries(entries, query: filterQuery)
    }

    public var selectedEntries: [FSEntry] {
        entries.filter { selectedPaths.contains($0.path) }
    }

    public func breadcrumbs(allLabel: String = CoreL10n.t("全部")) -> [FSBreadcrumb] {
        FSPathHelper.buildBreadcrumbs(path: currentPath, separator: separator, allLabel: allLabel)
    }
}

public struct FileManagerState: Equatable, Sendable {
    public var fsReady: Bool
    public var filesChannelReady: Bool
    public var remotePlatform: String
    public var remoteDeviceName: String
    public var remoteHomeDir: String
    public var remoteDownloadDir: String
    public var local: FilePaneState
    public var remote: FilePaneState
    public var queue: FileTransferQueueState
    public var bannerError: String?
    public var bannerNotice: String?

    public init(
        fsReady: Bool = false,
        filesChannelReady: Bool = false,
        remotePlatform: String = "",
        remoteDeviceName: String = "",
        remoteHomeDir: String = "",
        remoteDownloadDir: String = "",
        local: FilePaneState = FilePaneState(),
        remote: FilePaneState = FilePaneState(),
        queue: FileTransferQueueState = FileTransferQueueState(),
        bannerError: String? = nil,
        bannerNotice: String? = nil
    ) {
        self.fsReady = fsReady
        self.filesChannelReady = filesChannelReady
        self.remotePlatform = remotePlatform
        self.remoteDeviceName = remoteDeviceName
        self.remoteHomeDir = remoteHomeDir
        self.remoteDownloadDir = remoteDownloadDir
        self.local = local
        self.remote = remote
        self.queue = queue
        self.bannerError = bannerError
        self.bannerNotice = bannerNotice
    }
}

public enum FileManagerErrorText {
    public static var channelNotOpen: String { CoreL10n.t("文件传输通道尚未就绪，请稍候重试。") }
    public static var channelClosed: String { CoreL10n.t("文件传输通道已断开。") }
    public static var permissionDisabled: String { CoreL10n.t("目标设备已关闭文件传输权限，请在电脑端开启后重试。") }
    public static var fsNotSupported: String { CoreL10n.t("目标设备的 DeskPeer 版本过旧，暂不支持远程文件浏览，请升级被控端后重试。") }
    public static var selectRemoteDirectoryFirst: String { CoreL10n.t("请先在远端进入一个可写入的目录。") }
    public static var selectFilesFirst: String { CoreL10n.t("请先勾选要操作的文件或文件夹。") }
    public static var invalidFileName: String { CoreL10n.t("名称不能为空且不能包含路径分隔符。") }
    public static var invalidRelPath: String { CoreL10n.t("检测到非法相对路径，已拒绝保存。") }
    public static var checksumMismatch: String { CoreL10n.t("文件校验失败（SHA-256 不匹配）。") }
    public static var fileIncomplete: String { CoreL10n.t("文件传输未完成。") }
    public static var insufficientDiskSpace: String { CoreL10n.t("本地存储剩余空间不足，无法完成文件传输。") }
    public static var resumeConflict: String { CoreL10n.t("该文件已有正在进行的传输任务。") }
    public static var protectedPath: String { CoreL10n.t("无法删除或重命名受保护的根目录。") }
    public static var fileAlreadyExists: String { CoreL10n.t("目标目录已存在同名文件或文件夹。") }
    public static var importedNoticeFormat: String { CoreL10n.t("已导入 %ld 个文件到本机目录") }
    public static var queuedUploadNoticeFormat: String { CoreL10n.t("已加入上传队列（%ld 个文件）") }
    public static var queuedDownloadNoticeFormat: String { CoreL10n.t("已加入下载队列（%ld 项）") }
    public static var transferCanceled: String { CoreL10n.t("文件传输已取消。") }
    public static var localImportFailed: String { CoreL10n.t("导入文件失败，请确认文件可读。") }
    public static var batchItemTitleFormat: String { CoreL10n.t("%@ 等 %ld 项") }

    public static func localized(code: String?, fallback: String?) -> String {
        let lowerCode = (code ?? "").trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let raw = (fallback ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        let lowerMsg = raw.lowercased()
        if lowerCode == Wire.errorCodeFileTransfer && (lowerMsg.contains("disabled") || lowerMsg.contains("permission")) {
            return permissionDisabled
        }
        if lowerMsg.contains("file transfer is disabled") {
            return permissionDisabled
        }
        if lowerMsg.contains("checksum") || lowerMsg.contains("sha256") || lowerMsg.contains("sha-256") {
            return checksumMismatch
        }
        if lowerMsg.contains("select a directory first") {
            return selectRemoteDirectoryFirst
        }
        if lowerMsg.contains("already exists") {
            return fileAlreadyExists
        }
        if lowerMsg.contains("protected path") || lowerMsg.contains("cannot rename this path") {
            return protectedPath
        }
        if lowerMsg.contains("insufficient disk space") {
            return insufficientDiskSpace
        }
        if lowerMsg.contains("resume is already active") {
            return resumeConflict
        }
        if lowerMsg.contains("exceeds 64 gib") {
            return CoreL10n.t("单个文件大小不能超过 64 GiB。")
        }
        if lowerMsg.contains("exceeds 256 gib") {
            return CoreL10n.t("单次批量传输总大小不能超过 256 GiB。")
        }
        if lowerMsg.contains("exceeds 2 gib") {
            return CoreL10n.t("单个文件大小不能超过 2 GiB。")
        }
        if lowerMsg.contains("exceeds 8 gib") {
            return CoreL10n.t("单次批量传输总大小不能超过 8 GiB。")
        }
        if lowerMsg.contains("too many files") {
            return CoreL10n.t("单次批量传输最多支持 2000 个文件。")
        }
        if lowerMsg.contains("channel is not ready") {
            return channelNotOpen
        }
        return raw.isEmpty ? CoreL10n.t("文件操作失败") : raw
    }
}

import CryptoKit
import Foundation

public struct ResumeMeta: Codable, Equatable, Sendable {
    public static let currentVersion = 1

    public var version: Int
    public var resumeKey: String
    public var name: String
    public var relPath: String?
    public var size: Int64
    public var fingerprint: String
    public var received: Int64
    public var tailSha256: String?
    public var updatedAt: Int64

    enum CodingKeys: String, CodingKey {
        case version, name, size, fingerprint, received
        case resumeKey = "resume_key"
        case relPath = "rel_path"
        case tailSha256 = "tail_sha256"
        case updatedAt = "updated_at"
    }

    public init(
        version: Int = ResumeMeta.currentVersion,
        resumeKey: String,
        name: String,
        relPath: String? = nil,
        size: Int64,
        fingerprint: String,
        received: Int64,
        tailSha256: String? = nil,
        updatedAt: Int64 = Wire.nowSeconds()
    ) {
        self.version = version
        self.resumeKey = resumeKey
        self.name = name
        self.relPath = relPath
        self.size = size
        self.fingerprint = fingerprint
        self.received = received
        self.tailSha256 = tailSha256
        self.updatedAt = updatedAt
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        version = try c.decodeIfPresent(Int.self, forKey: .version) ?? 0
        resumeKey = try c.decodeIfPresent(String.self, forKey: .resumeKey) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        relPath = try c.decodeIfPresent(String.self, forKey: .relPath)
        size = try c.decodeIfPresent(Int64.self, forKey: .size) ?? 0
        fingerprint = try c.decodeIfPresent(String.self, forKey: .fingerprint) ?? ""
        received = try c.decodeIfPresent(Int64.self, forKey: .received) ?? 0
        tailSha256 = try c.decodeIfPresent(String.self, forKey: .tailSha256)
        updatedAt = try c.decodeIfPresent(Int64.self, forKey: .updatedAt) ?? 0
    }
}

public struct ResumeProbeResult: Equatable, Sendable {
    public var resumeKey: String
    public var resumeOffset: Int64
    public var tailSha256: String

    public init(resumeKey: String, resumeOffset: Int64 = 0, tailSha256: String = "") {
        self.resumeKey = resumeKey
        self.resumeOffset = resumeOffset
        self.tailSha256 = tailSha256
    }
}

public enum FileTransferResumeError: Error, Equatable, Sendable {
    case invalidSize
    case invalidFingerprint
    case invalidName
    case invalidRelPath
    case readFailed
    case resumeConflict
}

/// Pure Foundation + CryptoKit implementation of DeskPeer's cross-platform
/// resumable file transfer primitives matching Go `internal/filetransfer/resume.go`.
public enum FileTransferResume {
    private static let partPrefix = ".deskpeer-resume-"
    private static let partSuffix = ".part"
    private static let metaSuffix = ".meta"
    private static let maxSweepDepth = 16
    private static let maxSweepDirs = 256

    public static func isTemporaryTransferArtifact(_ name: String) -> Bool {
        (name.hasPrefix(".deskpeer-") && name.hasSuffix(partSuffix)) ||
            (name.hasPrefix(partPrefix) && (name.hasSuffix(partSuffix) || name.hasSuffix(metaSuffix))) ||
            (name.hasPrefix(".deskpeer-meta-") && name.hasSuffix(".tmp"))
    }

    public static func isValidFingerprint(_ fp: String?) -> Bool {
        let trimmed = fp?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        guard trimmed.hasPrefix(FileTransferWire.resumeFingerprintPrefix) else { return false }
        let hexPart = String(trimmed.dropFirst(FileTransferWire.resumeFingerprintPrefix.count))
        return FileTransferSafety.isValidSHA256Hex(hexPart)
    }

    public static func fastFingerprint(url: URL, expectedSize: Int64? = nil) throws -> String {
        let size: Int64
        if let expectedSize {
            size = expectedSize
        } else {
            let attrs = try FileManager.default.attributesOfItem(atPath: url.path)
            size = (attrs[.size] as? NSNumber)?.int64Value ?? -1
        }
        guard size >= 0 else { throw FileTransferResumeError.invalidSize }

        var hasher = SHA256()
        var beSize = UInt64(size).bigEndian
        withUnsafeBytes(of: &beSize) { hasher.update(bufferPointer: $0) }
        if size == 0 {
            return FileTransferWire.resumeFingerprintPrefix + digestHex(hasher.finalize())
        }

        let handle = try FileHandle(forReadingFrom: url)
        defer { try? handle.close() }
        let window = FileTransferWire.resumeTailVerifyBytes
        if size <= 3 * window {
            try handle.seek(toOffset: 0)
            let data = try readExact(handle: handle, count: Int(size))
            hasher.update(data: data)
        } else {
            let offsets: [Int64] = [0, (size - window) / 2, size - window]
            for off in offsets {
                try handle.seek(toOffset: UInt64(off))
                let data = try readExact(handle: handle, count: Int(window))
                hasher.update(data: data)
            }
        }
        return FileTransferWire.resumeFingerprintPrefix + digestHex(hasher.finalize())
    }

    public static func tailSHA256(url: URL, endOffset: Int64) throws -> String {
        guard endOffset >= 0 else { throw FileTransferResumeError.invalidSize }
        if endOffset == 0 { return "" }
        let handle = try FileHandle(forReadingFrom: url)
        defer { try? handle.close() }
        return try tailSHA256(handle: handle, endOffset: endOffset)
    }

    public static func tailSHA256(handle: FileHandle, endOffset: Int64) throws -> String {
        guard endOffset >= 0 else { throw FileTransferResumeError.invalidSize }
        if endOffset == 0 { return "" }
        let start = max(Int64(0), endOffset - FileTransferWire.resumeTailVerifyBytes)
        let length = Int(endOffset - start)
        try handle.seek(toOffset: UInt64(start))
        let data = try readExact(handle: handle, count: length)
        return digestHex(SHA256.hash(data: data))
    }

    public static func computeResumeKey(
        targetDir: URL,
        fileName: String,
        size: Int64,
        fingerprint: String
    ) -> String {
        let canonicalDir = targetDir.standardizedFileURL.resolvingSymlinksInPath().path
        var hasher = SHA256()
        hasher.update(data: Data(canonicalDir.utf8))
        hasher.update(data: Data([0]))
        hasher.update(data: Data(fileName.trimmingCharacters(in: .whitespacesAndNewlines).utf8))
        hasher.update(data: Data([0]))
        var beSize = UInt64(size).bigEndian
        withUnsafeBytes(of: &beSize) { hasher.update(bufferPointer: $0) }
        hasher.update(data: Data([0]))
        hasher.update(data: Data(fingerprint.trimmingCharacters(in: .whitespacesAndNewlines).utf8))
        let digest = Array(hasher.finalize())
        return digest.prefix(16).map { String(format: "%02x", $0) }.joined()
    }

    public static func partURL(in dir: URL, resumeKey: String) -> URL? {
        guard FileTransferSafety.isValidFileId(resumeKey) else { return nil }
        return dir.appendingPathComponent("\(partPrefix)\(resumeKey.lowercased())\(partSuffix)").standardizedFileURL
    }

    public static func metaURL(in dir: URL, resumeKey: String) -> URL? {
        guard FileTransferSafety.isValidFileId(resumeKey) else { return nil }
        return dir.appendingPathComponent("\(partPrefix)\(resumeKey.lowercased())\(metaSuffix)").standardizedFileURL
    }

    public static func writeMetaAtomic(_ meta: ResumeMeta, to metaURL: URL) throws {
        let payload = try Wire.encoder.encode(meta)
        let dir = metaURL.deletingLastPathComponent()
        let tmpURL = dir.appendingPathComponent(".deskpeer-meta-\(Wire.newId().prefix(12)).tmp")
        try payload.write(to: tmpURL, options: [.atomic])
        let fm = FileManager.default
        if fm.fileExists(atPath: metaURL.path) {
            _ = try fm.replaceItemAt(metaURL, withItemAt: tmpURL)
        } else {
            try fm.moveItem(at: tmpURL, to: metaURL)
        }
    }

    public static func readMeta(from metaURL: URL) -> ResumeMeta? {
        let fm = FileManager.default
        guard !isSymlink(metaURL),
              let attrs = try? fm.attributesOfItem(atPath: metaURL.path),
              let fileType = attrs[.type] as? FileAttributeType,
              fileType == .typeRegular,
              let size = (attrs[.size] as? NSNumber)?.int64Value,
              size > 0 && size <= 16 * 1024,
              let data = try? Data(contentsOf: metaURL) else {
            return nil
        }
        return try? Wire.decoder.decode(ResumeMeta.self, from: data)
    }

    public static func probeResume(
        approvedBase: URL,
        relPath: String?,
        name: String,
        size: Int64,
        fingerprint: String,
        nowSeconds: Int64 = Wire.nowSeconds(),
        activeKeys: Set<String> = []
    ) throws -> ResumeProbeResult {
        guard size >= 0 && size <= FileTransferWire.maxFileSize else {
            throw FileTransferResumeError.invalidSize
        }
        let fp = fingerprint.trimmingCharacters(in: .whitespacesAndNewlines)
        guard isValidFingerprint(fp) else {
            throw FileTransferResumeError.invalidFingerprint
        }
        guard let safeBaseName = FileTransferSafety.safeName(name) else {
            throw FileTransferResumeError.invalidName
        }

        var targetDir = approvedBase.standardizedFileURL
        var fileName = safeBaseName
        let rawRel = relPath?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        if !rawRel.isEmpty {
            guard let cleanRel = FileTransferSafety.safeRelPath(rawRel) else {
                throw FileTransferResumeError.invalidRelPath
            }
            let parts = cleanRel.split(separator: "/").map(String.init)
            if let last = parts.last { fileName = last }
            if parts.count > 1 {
                for seg in parts.dropLast() {
                    targetDir = targetDir.appendingPathComponent(seg, isDirectory: true)
                    if isSymlink(targetDir) {
                        throw FileTransferResumeError.invalidRelPath
                    }
                }
            }
        }
        guard FileTransferSafety.isPathInsideContainer(targetDir, container: approvedBase) else {
            throw FileTransferResumeError.invalidRelPath
        }

        let key = computeResumeKey(targetDir: targetDir, fileName: fileName, size: size, fingerprint: fp)
        if activeKeys.contains(where: { $0.lowercased() == key.lowercased() }) {
            throw FileTransferResumeError.resumeConflict
        }
        let fm = FileManager.default
        var isDir: ObjCBool = false
        guard !isSymlink(targetDir),
              fm.fileExists(atPath: targetDir.path, isDirectory: &isDir),
              isDir.boolValue,
              size > 0 else {
            return ResumeProbeResult(resumeKey: key)
        }
        guard let part = partURL(in: targetDir, resumeKey: key),
              let metaPath = metaURL(in: targetDir, resumeKey: key) else {
            return ResumeProbeResult(resumeKey: key)
        }

        func resetPartial() -> ResumeProbeResult {
            try? fm.removeItem(at: part)
            try? fm.removeItem(at: metaPath)
            return ResumeProbeResult(resumeKey: key)
        }

        if isSymlink(part) || isSymlink(metaPath) {
            return resetPartial()
        }
        let partExists = fm.fileExists(atPath: part.path)
        let meta = readMeta(from: metaPath)
        guard partExists, let meta else {
            if partExists || fm.fileExists(atPath: metaPath.path) {
                return resetPartial()
            }
            return ResumeProbeResult(resumeKey: key)
        }
        guard let partAttrs = try? fm.attributesOfItem(atPath: part.path),
              (partAttrs[.type] as? FileAttributeType) == .typeRegular,
              let partLen = (partAttrs[.size] as? NSNumber)?.int64Value else {
            return resetPartial()
        }
        guard meta.version == ResumeMeta.currentVersion,
              meta.resumeKey.lowercased() == key.lowercased(),
              meta.size == size,
              meta.fingerprint == fp,
              meta.received > 0 else {
            return resetPartial()
        }

        var offset = min(partLen, meta.received)
        guard offset > 0 else { return resetPartial() }
        var steppedBack = false
        if offset >= size {
            if size > FileTransferWire.resumeTailVerifyBytes {
                offset = size - FileTransferWire.resumeTailVerifyBytes
                steppedBack = true
            } else {
                return resetPartial()
            }
        }

        let actualTail: String
        do {
            let handle = try FileHandle(forUpdating: part)
            defer { try? handle.close() }
            if partLen != offset {
                try handle.truncate(atOffset: UInt64(offset))
                try handle.synchronize()
            }
            actualTail = try tailSHA256(handle: handle, endOffset: offset)
        } catch {
            return resetPartial()
        }
        guard !actualTail.isEmpty else { return resetPartial() }

        if !steppedBack && offset == meta.received,
           let expectedTail = meta.tailSha256, !expectedTail.isEmpty,
           actualTail.lowercased() != expectedTail.lowercased() {
            return resetPartial()
        }
        if offset != meta.received || actualTail.lowercased() != (meta.tailSha256 ?? "").lowercased() {
            var updated = meta
            updated.received = offset
            updated.tailSha256 = actualTail
            updated.updatedAt = nowSeconds
            do {
                try writeMetaAtomic(updated, to: metaPath)
            } catch {
                return resetPartial()
            }
        }
        return ResumeProbeResult(resumeKey: key, resumeOffset: offset, tailSha256: actualTail)
    }

    @discardableResult
    public static func sweepStaleResumes(
        in dir: URL,
        nowSeconds: Int64 = Wire.nowSeconds(),
        ttlSeconds: Int64 = FileTransferWire.resumeTTLSeconds,
        activeKeys: Set<String> = []
    ) -> Int {
        let lowerActive = Set(activeKeys.map { $0.lowercased() })
        var visited = 0
        return sweepStaleResumesDir(
            dir: dir,
            nowSeconds: nowSeconds,
            ttlSeconds: ttlSeconds,
            lowerActive: lowerActive,
            depth: 0,
            visited: &visited
        )
    }

    private static func sweepStaleResumesDir(
        dir: URL,
        nowSeconds: Int64,
        ttlSeconds: Int64,
        lowerActive: Set<String>,
        depth: Int,
        visited: inout Int
    ) -> Int {
        guard depth <= maxSweepDepth, visited < maxSweepDirs, !isSymlink(dir) else { return 0 }
        let fm = FileManager.default
        guard let names = try? fm.contentsOfDirectory(atPath: dir.path) else { return 0 }
        visited += 1
        var keys: Set<String> = []
        var subdirs: [URL] = []
        for name in names {
            let childURL = dir.appendingPathComponent(name)
            var isChildDir: ObjCBool = false
            if !isSymlink(childURL),
               fm.fileExists(atPath: childURL.path, isDirectory: &isChildDir),
               isChildDir.boolValue {
                if depth < maxSweepDepth && visited + subdirs.count < maxSweepDirs {
                    subdirs.append(childURL)
                }
                continue
            }
            guard name.hasPrefix(partPrefix) else { continue }
            let rest = String(name.dropFirst(partPrefix.count))
            let candidate: String
            if rest.hasSuffix(partSuffix) {
                candidate = String(rest.dropLast(partSuffix.count))
            } else if rest.hasSuffix(metaSuffix) {
                candidate = String(rest.dropLast(metaSuffix.count))
            } else {
                continue
            }
            if FileTransferSafety.isValidFileId(candidate) {
                keys.insert(candidate.lowercased())
            }
        }
        var removed = 0
        for key in keys where !lowerActive.contains(key) {
            guard let part = partURL(in: dir, resumeKey: key),
                  let metaPath = metaURL(in: dir, resumeKey: key) else { continue }
            var latestSec: Int64 = 0
            if let meta = readMeta(from: metaPath), meta.updatedAt > latestSec {
                latestSec = meta.updatedAt
            }
            if !isSymlink(part),
               let attrs = try? fm.attributesOfItem(atPath: part.path),
               let mod = attrs[.modificationDate] as? Date {
                latestSec = max(latestSec, Int64(mod.timeIntervalSince1970))
            }
            if !isSymlink(metaPath),
               let attrs = try? fm.attributesOfItem(atPath: metaPath.path),
               let mod = attrs[.modificationDate] as? Date {
                latestSec = max(latestSec, Int64(mod.timeIntervalSince1970))
            }
            if latestSec == 0 || (nowSeconds - latestSec) > ttlSeconds {
                var deletedAny = false
                if (isSymlink(part) || fm.fileExists(atPath: part.path)), (try? fm.removeItem(at: part)) != nil {
                    deletedAny = true
                }
                if (isSymlink(metaPath) || fm.fileExists(atPath: metaPath.path)), (try? fm.removeItem(at: metaPath)) != nil {
                    deletedAny = true
                }
                if deletedAny { removed += 1 }
            }
        }
        for sub in subdirs {
            if visited >= maxSweepDirs { break }
            removed += sweepStaleResumesDir(
                dir: sub,
                nowSeconds: nowSeconds,
                ttlSeconds: ttlSeconds,
                lowerActive: lowerActive,
                depth: depth + 1,
                visited: &visited
            )
        }
        return removed
    }

    public static func availableDiskSpace(at dir: URL) -> Int64? {
        var cur = dir.standardizedFileURL
        let fm = FileManager.default
        while !fm.fileExists(atPath: cur.path) {
            let parent = cur.deletingLastPathComponent()
            if parent.path == cur.path { break }
            cur = parent
        }
        let keys: Set<URLResourceKey> = [.volumeAvailableCapacityForImportantUsageKey, .volumeAvailableCapacityKey]
        if let vals = try? cur.resourceValues(forKeys: keys) {
            if let important = vals.volumeAvailableCapacityForImportantUsage, important >= 0 {
                return important
            }
            if let avail = vals.volumeAvailableCapacity, avail >= 0 {
                return Int64(avail)
            }
        }
        return nil
    }

    private static func readExact(handle: FileHandle, count: Int) throws -> Data {
        var out = Data(capacity: count)
        while out.count < count {
            let remaining = count - out.count
            guard let chunk = try handle.read(upToCount: remaining), !chunk.isEmpty else {
                throw FileTransferResumeError.readFailed
            }
            out.append(chunk)
        }
        return out
    }

    public static func isSymlink(_ url: URL) -> Bool {
        guard let attrs = try? FileManager.default.attributesOfItem(atPath: url.path),
              let type = attrs[.type] as? FileAttributeType else {
            return false
        }
        return type == .typeSymbolicLink
    }

    private static func digestHex(_ digest: SHA256.Digest) -> String {
        digest.map { String(format: "%02x", $0) }.joined()
    }
}

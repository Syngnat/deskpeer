import Foundation

public struct AgentMarkdownCacheStats: Equatable, Sendable {
    public var exactHits: Int
    public var prefixHits: Int
    public var fullParses: Int

    public init(exactHits: Int = 0, prefixHits: Int = 0, fullParses: Int = 0) {
        self.exactHits = exactHits
        self.prefixHits = prefixHits
        self.fullParses = fullParses
    }
}

public final class AgentMarkdownCache: @unchecked Sendable {
    public static let shared = AgentMarkdownCache(maxEntries: 64)

    private struct Entry {
        var normalized: String
        var blocks: [AgentMarkdownBlock]
        var safePrefix: String
        var safePrefixBlocks: [AgentMarkdownBlock]
    }

    private let lock = NSLock()
    private let maxEntries: Int
    private var entries: [Entry] = []
    private var statsValue = AgentMarkdownCacheStats()

    public init(maxEntries: Int = 64) {
        self.maxEntries = max(4, maxEntries)
    }

    public var stats: AgentMarkdownCacheStats {
        lock.lock()
        defer { lock.unlock() }
        return statsValue
    }

    public func clear() {
        lock.lock()
        entries.removeAll()
        statsValue = AgentMarkdownCacheStats()
        lock.unlock()
    }

    public func parseBlocks(_ raw: String) -> [AgentMarkdownBlock] {
        let normalized = AgentMarkdownParser.normalizeNewlines(raw)
        if normalized.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            return []
        }

        lock.lock()
        if let exactIdx = entries.lastIndex(where: { $0.normalized == normalized }) {
            let hit = entries.remove(at: exactIdx)
            entries.append(hit)
            statsValue.exactHits += 1
            lock.unlock()
            return hit.blocks
        }

        var bestMatchIdx: Int?
        var bestPrefixCount = 0
        for idx in entries.indices.reversed() {
            let candidate = entries[idx]
            let pCount = candidate.safePrefix.utf8.count
            if pCount > bestPrefixCount &&
                normalized.utf8.count > pCount &&
                !candidate.safePrefix.isEmpty &&
                normalized.hasPrefix(candidate.safePrefix) {
                bestMatchIdx = idx
                bestPrefixCount = pCount
            }
        }

        if let matchIdx = bestMatchIdx {
            let base = entries[matchIdx]
            let prefixCharCount = base.safePrefix.count
            lock.unlock()

            let tail = String(normalized.dropFirst(prefixCharCount))
            let tailParsed = AgentMarkdownParser.parseNormalizedWithCheckpoint(tail)
            let combinedBlocks = base.safePrefixBlocks + tailParsed.blocks
            let nextSafePrefix: String
            let nextSafeBlocks: [AgentMarkdownBlock]
            if !tailParsed.safePrefix.isEmpty {
                nextSafePrefix = base.safePrefix + tailParsed.safePrefix
                nextSafeBlocks = base.safePrefixBlocks + tailParsed.safePrefixBlocks
            } else {
                nextSafePrefix = base.safePrefix
                nextSafeBlocks = base.safePrefixBlocks
            }

            lock.lock()
            statsValue.prefixHits += 1
            upsertEntryLocked(
                replacingNormalized: base.normalized,
                entry: Entry(
                    normalized: normalized,
                    blocks: combinedBlocks,
                    safePrefix: nextSafePrefix,
                    safePrefixBlocks: nextSafeBlocks
                )
            )
            lock.unlock()
            return combinedBlocks
        }
        lock.unlock()

        let parsed = AgentMarkdownParser.parseNormalizedWithCheckpoint(normalized)
        lock.lock()
        statsValue.fullParses += 1
        upsertEntryLocked(
            replacingNormalized: nil,
            entry: Entry(
                normalized: normalized,
                blocks: parsed.blocks,
                safePrefix: parsed.safePrefix,
                safePrefixBlocks: parsed.safePrefixBlocks
            )
        )
        lock.unlock()
        return parsed.blocks
    }

    private func upsertEntryLocked(replacingNormalized: String?, entry: Entry) {
        if let replacingNormalized,
           let idx = entries.lastIndex(where: { $0.normalized == replacingNormalized }) {
            entries.remove(at: idx)
        }
        entries.removeAll { $0.normalized == entry.normalized }
        entries.append(entry)
        while entries.count > maxEntries {
            entries.removeFirst()
        }
    }
}

public final class AgentByteBoundedCache<Value>: @unchecked Sendable {
    private struct StoredEntry {
        let value: Value
        let byteCost: Int
    }

    private let lock = NSLock()
    public let maxBytes: Int
    public let maxEntries: Int
    private var entriesById: [String: StoredEntry] = [:]
    private var lruOrder: [String] = []
    private var currentBytes: Int = 0

    public init(maxBytes: Int = 32 * 1024 * 1024, maxEntries: Int = 96) {
        self.maxBytes = max(1024, maxBytes)
        self.maxEntries = max(1, maxEntries)
    }

    public var totalBytes: Int {
        lock.lock()
        defer { lock.unlock() }
        return currentBytes
    }

    public var entryCount: Int {
        lock.lock()
        defer { lock.unlock() }
        return entriesById.count
    }

    @discardableResult
    public func put(id: String, byteCost: Int, value: Value) -> Bool {
        let key = id.trimmingCharacters(in: .whitespacesAndNewlines)
        let cost = max(1, byteCost)
        guard !key.isEmpty, cost <= maxBytes else { return false }

        lock.lock()
        defer { lock.unlock() }
        if let prev = entriesById.removeValue(forKey: key) {
            currentBytes = max(0, currentBytes - prev.byteCost)
            lruOrder.removeAll { $0 == key }
        }
        entriesById[key] = StoredEntry(value: value, byteCost: cost)
        lruOrder.append(key)
        currentBytes += cost
        while (currentBytes > maxBytes || entriesById.count > maxEntries), !lruOrder.isEmpty {
            let evictedKey = lruOrder.removeFirst()
            if let evicted = entriesById.removeValue(forKey: evictedKey) {
                currentBytes = max(0, currentBytes - evicted.byteCost)
            }
        }
        return true
    }

    public func value(for id: String) -> Value? {
        let key = id.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !key.isEmpty else { return nil }
        lock.lock()
        defer { lock.unlock() }
        guard let stored = entriesById[key] else { return nil }
        if lruOrder.last != key {
            lruOrder.removeAll { $0 == key }
            lruOrder.append(key)
        }
        return stored.value
    }

    public func remove(id: String) {
        let key = id.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !key.isEmpty else { return }
        lock.lock()
        defer { lock.unlock() }
        if let removed = entriesById.removeValue(forKey: key) {
            currentBytes = max(0, currentBytes - removed.byteCost)
            lruOrder.removeAll { $0 == key }
        }
    }

    public func clear() {
        lock.lock()
        entriesById.removeAll()
        lruOrder.removeAll()
        currentBytes = 0
        lock.unlock()
    }
}

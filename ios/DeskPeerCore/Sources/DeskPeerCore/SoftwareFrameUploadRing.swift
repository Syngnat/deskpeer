import Foundation

/// Tracks reuse of software-decoded I420 upload textures without stalling the
/// main thread. A published slot stays active until a newer frame replaces it;
/// previously active slots with in-flight Metal command buffers remain retired
/// until the GPU finishes reading them.
public struct SoftwareFrameUploadRing: Equatable, Sendable {
    public let capacity: Int

    private var freeSlots: [Int]
    private var activeSlotIndex: Int?
    private var retiredSlots: Set<Int>
    private var inFlightUses: [Int: Int]

    public init(capacity: Int = 3) {
        let count = max(1, capacity)
        self.capacity = count
        self.freeSlots = Array((0..<count).reversed())
        self.activeSlotIndex = nil
        self.retiredSlots = []
        self.inFlightUses = [:]
    }

    public var activeSlot: Int? {
        activeSlotIndex
    }

    public var freeSlotCount: Int {
        freeSlots.count
    }

    /// Reserves a free upload slot. Returns nil instead of blocking when all
    /// slots are active or still referenced by the GPU.
    public mutating func acquire() -> Int? {
        freeSlots.popLast()
    }

    /// Returns a slot that was acquired but never published.
    public mutating func cancelAcquire(_ slot: Int) {
        guard isValidSlot(slot),
              activeSlotIndex != slot,
              !retiredSlots.contains(slot),
              !freeSlots.contains(slot) else {
            return
        }
        freeSlots.append(slot)
    }

    /// Publishes a freshly uploaded slot. Returns true when the previously
    /// active slot had no GPU readers and became free immediately.
    @discardableResult
    public mutating func activate(_ slot: Int) -> Bool {
        guard isValidSlot(slot),
              activeSlotIndex != slot,
              !retiredSlots.contains(slot),
              !freeSlots.contains(slot) else {
            return false
        }
        let previous = activeSlotIndex
        activeSlotIndex = slot
        guard let previous else { return false }
        retiredSlots.insert(previous)
        return releaseIfIdle(previous)
    }

    /// Marks the active slot as no longer drawable (for example when switching
    /// to a zero-copy hardware NV12 frame). Returns true if it became free now.
    @discardableResult
    public mutating func clearActive() -> Bool {
        guard let active = activeSlotIndex else { return false }
        activeSlotIndex = nil
        retiredSlots.insert(active)
        return releaseIfIdle(active)
    }

    /// Increments the GPU-reader count before encoding a command buffer that
    /// samples the active slot's textures.
    public mutating func retainForDraw(_ slot: Int) {
        guard isValidSlot(slot) else { return }
        inFlightUses[slot, default: 0] += 1
    }

    /// Decrements the GPU-reader count after a command buffer completes.
    /// Returns true when the slot was retired and is now safe to reuse.
    @discardableResult
    public mutating func releaseAfterDraw(_ slot: Int) -> Bool {
        guard let count = inFlightUses[slot], count > 0 else { return false }
        if count == 1 {
            inFlightUses.removeValue(forKey: slot)
        } else {
            inFlightUses[slot] = count - 1
        }
        return releaseIfIdle(slot)
    }

    private func isValidSlot(_ slot: Int) -> Bool {
        slot >= 0 && slot < capacity
    }

    private mutating func releaseIfIdle(_ slot: Int) -> Bool {
        guard retiredSlots.contains(slot), (inFlightUses[slot] ?? 0) == 0 else {
            return false
        }
        retiredSlots.remove(slot)
        if !freeSlots.contains(slot) {
            freeSlots.append(slot)
        }
        return true
    }
}

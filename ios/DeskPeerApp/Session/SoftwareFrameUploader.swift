import DeskPeerCore
import Dispatch
import Foundation
import Metal
import WebRTC

private let softwareUploadSlotCount = 3

private struct PendingSoftwareFrame {
    let frame: RTCVideoFrame
    let sequence: UInt64
}

private final class SoftwareFrameUploadSlot {
    private var yTexture: MTLTexture?
    private var uTexture: MTLTexture?
    private var vTexture: MTLTexture?
    private var lumaWidth = 0
    private var lumaHeight = 0
    private var chromaWidth = 0
    private var chromaHeight = 0

    var textures: (y: MTLTexture, u: MTLTexture, v: MTLTexture)? {
        guard let yTexture, let uTexture, let vTexture else { return nil }
        return (yTexture, uTexture, vTexture)
    }

    func upload(_ i420: RTCI420BufferProtocol, device: MTLDevice) -> Bool {
        let lw = Int(i420.width)
        let lh = Int(i420.height)
        let cw = Int(i420.chromaWidth)
        let ch = Int(i420.chromaHeight)
        guard lw > 0, lh > 0, cw > 0, ch > 0 else { return false }

        if yTexture == nil || lumaWidth != lw || lumaHeight != lh {
            let desc = MTLTextureDescriptor.texture2DDescriptor(
                pixelFormat: .r8Unorm,
                width: lw,
                height: lh,
                mipmapped: false
            )
            desc.usage = .shaderRead
            desc.storageMode = .shared
            guard let texture = device.makeTexture(descriptor: desc) else { return false }
            yTexture = texture
            lumaWidth = lw
            lumaHeight = lh
        }
        if uTexture == nil || vTexture == nil || chromaWidth != cw || chromaHeight != ch {
            let desc = MTLTextureDescriptor.texture2DDescriptor(
                pixelFormat: .r8Unorm,
                width: cw,
                height: ch,
                mipmapped: false
            )
            desc.usage = .shaderRead
            desc.storageMode = .shared
            guard let u = device.makeTexture(descriptor: desc),
                  let v = device.makeTexture(descriptor: desc) else {
                return false
            }
            uTexture = u
            vTexture = v
            chromaWidth = cw
            chromaHeight = ch
        }
        guard let y = yTexture, let u = uTexture, let v = vTexture else { return false }

        y.replace(
            region: MTLRegionMake2D(0, 0, lw, lh),
            mipmapLevel: 0,
            withBytes: i420.dataY,
            bytesPerRow: Int(i420.strideY)
        )
        u.replace(
            region: MTLRegionMake2D(0, 0, cw, ch),
            mipmapLevel: 0,
            withBytes: i420.dataU,
            bytesPerRow: Int(i420.strideU)
        )
        v.replace(
            region: MTLRegionMake2D(0, 0, cw, ch),
            mipmapLevel: 0,
            withBytes: i420.dataV,
            bytesPerRow: Int(i420.strideV)
        )
        return true
    }
}

/// Uploads WebRTC software-decoded I420 frames off the main thread into a
/// triple-buffered Metal texture ring. Slot reuse waits for command-buffer
/// completion so VP9/VP8 never starves SwiftUI touch delivery or IME focus.
final class SoftwareFrameUploader {
    private let device: MTLDevice
    private let queue = DispatchQueue(
        label: "top.syngnat.deskpeer.video-frame-upload",
        qos: .userInteractive
    )
    private let condition = NSCondition()
    private let slots: [SoftwareFrameUploadSlot]
    private let onFrameReady: (RTCVideoFrame, UInt64) -> Void

    private var ring = SoftwareFrameUploadRing(capacity: softwareUploadSlotCount)
    private var pending: PendingSoftwareFrame?
    private var uploadScheduled = false
    private var paused = false
    private var pauseEpoch: UInt64 = 0
    private var latestAcceptedSequence: UInt64 = 0
    private var invalidatedThroughSequence: UInt64 = 0
    private var activeFrame: RTCVideoFrame?
    private var activeSequence: UInt64 = 0

    init(device: MTLDevice, onFrameReady: @escaping (RTCVideoFrame, UInt64) -> Void) {
        self.device = device
        self.slots = (0..<softwareUploadSlotCount).map { _ in SoftwareFrameUploadSlot() }
        self.onFrameReady = onFrameReady
    }

    func submit(_ frame: RTCVideoFrame, sequence: UInt64) {
        var scheduleDrain = false
        condition.lock()
        guard !paused,
              sequence > latestAcceptedSequence,
              sequence > invalidatedThroughSequence else {
            condition.unlock()
            return
        }
        latestAcceptedSequence = sequence
        pending = PendingSoftwareFrame(frame: frame, sequence: sequence)
        if !uploadScheduled {
            uploadScheduled = true
            scheduleDrain = true
        }
        condition.unlock()
        if scheduleDrain {
            queue.async { [weak self] in
                self?.drain()
            }
        }
    }

    func setPaused(_ paused: Bool) {
        condition.lock()
        self.paused = paused
        if paused {
            pauseEpoch &+= 1
            pending = nil
        }
        condition.broadcast()
        condition.unlock()
    }

    /// Drops pending/in-flight software frames through `sequence` and retires
    /// their active slot. Used when a zero-copy hardware NV12 frame takes over.
    func invalidate(through sequence: UInt64) {
        condition.lock()
        invalidatedThroughSequence = max(invalidatedThroughSequence, sequence)
        if let pending, pending.sequence <= invalidatedThroughSequence {
            self.pending = nil
        }
        if ring.activeSlot != nil, activeSequence <= invalidatedThroughSequence {
            activeFrame = nil
            activeSequence = 0
            _ = ring.clearActive()
        }
        condition.broadcast()
        condition.unlock()
    }

    func textures(for frame: RTCVideoFrame) -> (slot: Int, y: MTLTexture, u: MTLTexture, v: MTLTexture)? {
        condition.lock()
        defer { condition.unlock() }
        guard let slot = ring.activeSlot,
              activeFrame === frame,
              let textures = slots[slot].textures else {
            return nil
        }
        ring.retainForDraw(slot)
        return (slot, textures.y, textures.u, textures.v)
    }

    func releaseDraw(slot: Int) {
        condition.lock()
        if ring.releaseAfterDraw(slot) {
            condition.broadcast()
        }
        condition.unlock()
    }

    private func drain() {
        while true {
            condition.lock()
            guard !paused, var current = pending else {
                uploadScheduled = false
                condition.unlock()
                return
            }
            pending = nil
            let expectedPauseEpoch = pauseEpoch

            if current.sequence <= invalidatedThroughSequence {
                let hasPending = pending != nil
                if !hasPending {
                    uploadScheduled = false
                }
                condition.unlock()
                if hasPending { continue }
                return
            }

            let deadline = Date().addingTimeInterval(0.05)
            while !paused,
                  pauseEpoch == expectedPauseEpoch,
                  current.sequence > invalidatedThroughSequence,
                  ring.freeSlotCount == 0 {
                if !condition.wait(until: deadline) {
                    break
                }
            }
            if paused || pauseEpoch != expectedPauseEpoch || current.sequence <= invalidatedThroughSequence {
                let hasPending = !paused && pending != nil
                if !hasPending {
                    uploadScheduled = false
                }
                condition.unlock()
                if hasPending { continue }
                return
            }
            guard let slot = ring.acquire() else {
                let hasPending = pending != nil
                if !hasPending {
                    uploadScheduled = false
                }
                condition.unlock()
                if hasPending { continue }
                return
            }
            if let newer = pending {
                pending = nil
                if newer.sequence > invalidatedThroughSequence {
                    current = newer
                }
            }
            condition.unlock()

            let uploaded: Bool = autoreleasepool {
                let i420 = current.frame.buffer.toI420()
                return slots[slot].upload(i420, device: device)
            }

            var notify = false
            condition.lock()
            if paused || !uploaded || pauseEpoch != expectedPauseEpoch || current.sequence <= invalidatedThroughSequence {
                ring.cancelAcquire(slot)
                condition.broadcast()
            } else {
                if ring.activate(slot) {
                    condition.broadcast()
                }
                activeFrame = current.frame
                activeSequence = current.sequence
                notify = true
            }
            let hasMore = !paused && pending != nil
            if !hasMore {
                uploadScheduled = false
            }
            condition.unlock()

            if notify {
                onFrameReady(current.frame, current.sequence)
            }
            if !hasMore {
                return
            }
        }
    }
}

import CoreMedia
import CoreVideo
import DeskPeerCore
import Foundation
import VideoToolbox
import WebRTC

private let hevcWebRTCCodecOK = 0
private let hevcWebRTCCodecOKRequestKeyframe = 4 // WEBRTC_VIDEO_CODEC_OK_REQUEST_KEYFRAME
private let hevcWebRTCCodecError = -1

protocol VideoToolboxBackgroundAwareDecoder: AnyObject {
    func setBackgrounded(_ backgrounded: Bool)
}

/// Hardware VideoToolbox H.265/HEVC decoder bridging WebRTC's RFC 7798
/// `VideoRtpDepacketizerH265` (Annex-B output) to Apple's `VTDecompressionSession`
/// with zero-copy Metal-compatible `CVPixelBuffer` output and iOS background safety.
final class VideoToolboxHEVCDecoder: NSObject, RTCVideoDecoder, VideoToolboxBackgroundAwareDecoder {
    private let lock = NSLock()
    private var callback: RTCVideoDecoderCallback?
    private var vps: Data?
    private var sps: Data?
    private var pps: Data?
    private var formatDescription: CMVideoFormatDescription?
    private var session: VTDecompressionSession?
    private var lifecycleGate: VideoToolboxLifecycleGate
    private var failed = false
    private var consecutiveResetFailures = 0
    private var consecutiveKeyframeFailures = 0

    init(initiallyBackgrounded: Bool = false) {
        self.lifecycleGate = VideoToolboxLifecycleGate(isBackgrounded: initiallyBackgrounded)
        super.init()
    }

    deinit {
        lock.lock()
        tearDownSessionLocked()
        lock.unlock()
    }

    func setBackgrounded(_ backgrounded: Bool) {
        lock.lock()
        if lifecycleGate.setBackgrounded(backgrounded) {
            tearDownSessionLocked()
        } else if !backgrounded && !failed {
            consecutiveResetFailures = 0
            consecutiveKeyframeFailures = 0
        }
        lock.unlock()
    }

    func setCallback(_ callback: @escaping RTCVideoDecoderCallback) {
        lock.lock()
        self.callback = callback
        lock.unlock()
    }

    func startDecode(withNumberOfCores numberOfCores: Int32) -> Int {
        lock.lock()
        failed = false
        consecutiveResetFailures = 0
        consecutiveKeyframeFailures = 0
        lifecycleGate.resetForStartOrRelease()
        lock.unlock()
        return hevcWebRTCCodecOK
    }

    func release() -> Int {
        lock.lock()
        tearDownSessionLocked()
        vps = nil
        sps = nil
        pps = nil
        callback = nil
        failed = false
        consecutiveResetFailures = 0
        consecutiveKeyframeFailures = 0
        lifecycleGate.resetForStartOrRelease()
        lock.unlock()
        return hevcWebRTCCodecOK
    }

    func implementationName() -> String {
        "VideoToolbox-HEVC"
    }

    func decode(
        _ encodedImage: RTCEncodedImage,
        missingFrames: Bool,
        codecSpecificInfo info: RTCCodecSpecificInfo?,
        renderTimeMs: Int64
    ) -> Int {
        let payload = encodedImage.buffer
        guard !payload.isEmpty else { return hevcWebRTCCodecError }

        let parsed = VideoCodecConfigParser.parseHEVCAnnexBFrame(payload)
        let isKeyframe = encodedImage.frameType == .videoFrameKey || parsed.containsIRAP

        lock.lock()
        if failed {
            lock.unlock()
            return hevcWebRTCCodecError
        }

        switch lifecycleGate.preDecode(isKeyframe: isKeyframe) {
        case .dropWhileBackgrounded:
            if session != nil {
                tearDownSessionLocked()
            }
            lock.unlock()
            return hevcWebRTCCodecOK
        case .requestKeyframeAfterResume:
            lock.unlock()
            return hevcWebRTCCodecOKRequestKeyframe
        case .proceed:
            break
        }

        var paramsChanged = false
        if let newVPS = parsed.vps, newVPS != vps {
            vps = newVPS
            paramsChanged = true
        }
        if let newSPS = parsed.sps, newSPS != sps {
            sps = newSPS
            paramsChanged = true
        }
        if let newPPS = parsed.pps, newPPS != pps {
            pps = newPPS
            paramsChanged = true
        }

        if (paramsChanged || (isKeyframe && (formatDescription == nil || session == nil))),
           let curVPS = vps, let curSPS = sps, let curPPS = pps {
            let configureStatus = configureSessionLocked(vps: curVPS, sps: curSPS, pps: curPPS)
            if configureStatus != noErr {
                if lifecycleGate.isBackgrounded {
                    tearDownSessionLocked()
                    lock.unlock()
                    return hevcWebRTCCodecOK
                }
                let decision = VideoToolboxErrorPolicy.classifyConfigureFailure(
                    status: Int32(configureStatus),
                    consecutiveResetFailures: &consecutiveResetFailures,
                    consecutiveKeyframeFailures: &consecutiveKeyframeFailures
                )
                tearDownSessionLocked()
                switch decision {
                case .requestKeyframe, .resetSessionAndRequestKeyframe:
                    lock.unlock()
                    return hevcWebRTCCodecOKRequestKeyframe
                case .permanentFailure:
                    failed = true
                    lock.unlock()
                    return hevcWebRTCCodecError
                }
            }
        }

        switch parsed.preDecodeAction(isKeyframe: isKeyframe, hasActiveSession: session != nil) {
        case .decode:
            break
        case .acceptWithoutDecode:
            lock.unlock()
            return hevcWebRTCCodecOK
        case .requestKeyframe:
            lock.unlock()
            return hevcWebRTCCodecOKRequestKeyframe
        }

        guard let activeSession = session, let activeFormat = formatDescription else {
            // Delta frame arrived before initial VPS/SPS/PPS keyframe; request IDR.
            lock.unlock()
            return hevcWebRTCCodecOKRequestKeyframe
        }
        let activeCallback = callback
        lock.unlock()

        let hvcc = parsed.hvccPayload
        var blockBuffer: CMBlockBuffer?
        let createStatus = CMBlockBufferCreateWithMemoryBlock(
            allocator: kCFAllocatorDefault,
            memoryBlock: nil,
            blockLength: hvcc.count,
            blockAllocator: kCFAllocatorDefault,
            customBlockSource: nil,
            offsetToData: 0,
            dataLength: hvcc.count,
            flags: 0,
            blockBufferOut: &blockBuffer
        )
        guard createStatus == noErr, let blockBuffer else {
            return hevcWebRTCCodecError
        }

        let copyStatus: OSStatus = hvcc.withUnsafeBytes { rawBuf in
            guard let baseAddress = rawBuf.baseAddress else { return OSStatus(-1) }
            return CMBlockBufferReplaceDataBytes(
                with: baseAddress,
                blockBuffer: blockBuffer,
                offsetIntoDestination: 0,
                dataLength: hvcc.count
            )
        }
        guard copyStatus == noErr else {
            return hevcWebRTCCodecError
        }

        var sampleBuffer: CMSampleBuffer?
        var sampleSize = hvcc.count
        var timing = CMSampleTimingInfo(
            duration: .invalid,
            presentationTimeStamp: CMTime(value: Int64(encodedImage.timeStamp), timescale: 90_000),
            decodeTimeStamp: .invalid
        )
        let sampleStatus = CMSampleBufferCreateReady(
            allocator: kCFAllocatorDefault,
            dataBuffer: blockBuffer,
            formatDescription: activeFormat,
            sampleCount: 1,
            sampleTimingEntryCount: 1,
            sampleTimingArray: &timing,
            sampleSizeEntryCount: 1,
            sampleSizeArray: &sampleSize,
            sampleBufferOut: &sampleBuffer
        )
        guard sampleStatus == noErr, let sampleBuffer else {
            return hevcWebRTCCodecError
        }

        let frameTimestampNs: Int64 = if encodedImage.captureTimeMs > 0 {
            encodedImage.captureTimeMs * 1_000_000
        } else {
            (Int64(encodedImage.timeStamp) * 100_000) / 9
        }

        var decodeStatus: OSStatus = noErr
        var outputFlags = VTDecodeInfoFlags()
        let callStatus = VTDecompressionSessionDecodeFrame(
            activeSession,
            sampleBuffer: sampleBuffer,
            flags: [],
            infoFlagsOut: &outputFlags
        ) { status, _, imageBuffer, _, _ in
            decodeStatus = status
            guard status == noErr, let imageBuffer else { return }
            let rtcBuffer = RTCCVPixelBuffer(pixelBuffer: imageBuffer)
            let frame = RTCVideoFrame(
                buffer: rtcBuffer,
                rotation: encodedImage.rotation,
                timeStampNs: frameTimestampNs
            )
            frame.timeStamp = Int32(bitPattern: encodedImage.timeStamp)
            activeCallback?(frame)
        }

        if callStatus != noErr || decodeStatus != noErr {
            let errStatus = (callStatus != noErr) ? callStatus : decodeStatus
            lock.lock()
            defer { lock.unlock() }
            if lifecycleGate.isBackgrounded {
                tearDownSessionLocked()
                return hevcWebRTCCodecOK
            }
            let decision = VideoToolboxErrorPolicy.classify(
                status: Int32(errStatus),
                isKeyframe: isKeyframe,
                consecutiveResetFailures: &consecutiveResetFailures,
                consecutiveKeyframeFailures: &consecutiveKeyframeFailures
            )
            switch decision {
            case .requestKeyframe:
                return hevcWebRTCCodecOKRequestKeyframe
            case .resetSessionAndRequestKeyframe:
                tearDownSessionLocked()
                return hevcWebRTCCodecOKRequestKeyframe
            case .permanentFailure:
                tearDownSessionLocked()
                failed = true
                return hevcWebRTCCodecError
            }
        }

        lock.lock()
        consecutiveResetFailures = 0
        consecutiveKeyframeFailures = 0
        lock.unlock()
        return hevcWebRTCCodecOK
    }

    private func configureSessionLocked(vps: Data, sps: Data, pps: Data) -> OSStatus {
        var fmt: CMVideoFormatDescription?
        let fmtStatus: OSStatus = vps.withUnsafeBytes { vpsRaw in
            sps.withUnsafeBytes { spsRaw in
                pps.withUnsafeBytes { ppsRaw in
                    guard let vpsPtr = vpsRaw.bindMemory(to: UInt8.self).baseAddress,
                          let spsPtr = spsRaw.bindMemory(to: UInt8.self).baseAddress,
                          let ppsPtr = ppsRaw.bindMemory(to: UInt8.self).baseAddress else {
                        return OSStatus(VideoToolboxErrorPolicy.invalidSessionErr)
                    }
                    let pointers: [UnsafePointer<UInt8>] = [vpsPtr, spsPtr, ppsPtr]
                    let sizes: [Int] = [vps.count, sps.count, pps.count]
                    return CMVideoFormatDescriptionCreateFromHEVCParameterSets(
                        allocator: kCFAllocatorDefault,
                        parameterSetCount: 3,
                        parameterSetPointers: pointers,
                        parameterSetSizes: sizes,
                        nalUnitHeaderLength: 4,
                        extensions: nil,
                        formatDescriptionOut: &fmt
                    )
                }
            }
        }
        guard fmtStatus == noErr, let fmt else {
            return fmtStatus != noErr ? fmtStatus : OSStatus(VideoToolboxErrorPolicy.invalidSessionErr)
        }

        formatDescription = fmt
        if let existing = session, VTDecompressionSessionCanAcceptFormatDescription(existing, formatDescription: fmt) {
            return noErr
        }

        if let existing = session {
            VTDecompressionSessionWaitForAsynchronousFrames(existing)
            VTDecompressionSessionInvalidate(existing)
            session = nil
        }

        var fullRange = false
        if let fullRangeRef = CMFormatDescriptionGetExtension(fmt, extensionKey: kCMFormatDescriptionExtension_FullRangeVideo),
           CFGetTypeID(fullRangeRef) == CFBooleanGetTypeID(),
           let flag = fullRangeRef as? Bool {
            fullRange = flag
        }
        let pixelFormat: OSType = fullRange
            ? kCVPixelFormatType_420YpCbCr8BiPlanarFullRange
            : kCVPixelFormatType_420YpCbCr8BiPlanarVideoRange
        let destinationAttrs: [CFString: Any] = [
            kCVPixelBufferPixelFormatTypeKey: NSNumber(value: pixelFormat),
            kCVPixelBufferMetalCompatibilityKey: kCFBooleanTrue as Any
        ]

        var newSession: VTDecompressionSession?
        let sessStatus = VTDecompressionSessionCreate(
            allocator: kCFAllocatorDefault,
            formatDescription: fmt,
            decoderSpecification: nil,
            imageBufferAttributes: destinationAttrs as CFDictionary,
            outputCallback: nil,
            decompressionSessionOut: &newSession
        )
        guard sessStatus == noErr, let newSession else {
            return sessStatus != noErr ? sessStatus : OSStatus(VideoToolboxErrorPolicy.invalidSessionErr)
        }

        VTSessionSetProperty(newSession, key: kVTDecompressionPropertyKey_RealTime, value: kCFBooleanTrue)
        session = newSession
        return noErr
    }

    private func tearDownSessionLocked() {
        if let activeSession = session {
            VTDecompressionSessionWaitForAsynchronousFrames(activeSession)
            VTDecompressionSessionInvalidate(activeSession)
            session = nil
        }
        formatDescription = nil
    }
}

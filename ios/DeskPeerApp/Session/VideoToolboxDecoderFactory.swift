import CoreMedia
import CoreVideo
import DeskPeerCore
import Foundation
import VideoToolbox
import WebRTC

private let vtCodecTypeAV1: CMVideoCodecType = 0x61763031 // 'av01'
private let vtCodecTypeVP9: CMVideoCodecType = 0x76703039 // 'vp09'
private let webRTCCodecOK = 0
private let webRTCCodecOKRequestKeyframe = 4 // WEBRTC_VIDEO_CODEC_OK_REQUEST_KEYFRAME
private let webRTCCodecError = -1

/// `RTCVideoDecoderFactory` with three explicit modes:
/// - auto: hardware-first and seamless software fallback
/// - hardware: only codecs with a real VideoToolbox hardware decoder
/// - software: WebRTC's CPU decoders only
final class DeskPeerVideoDecoderFactory: NSObject, RTCVideoDecoderFactory {
    private let mode: DecoderMode
    private let baseFactory = RTCDefaultVideoDecoderFactory()
    private let stateLock = NSLock()
    private var isBackgrounded = false
    private let activeDecoders = NSHashTable<AnyObject>.weakObjects()

    init(mode: DecoderMode = .hardware) {
        self.mode = mode
        super.init()
    }

    func setBackgrounded(_ backgrounded: Bool) {
        let decoders: [VideoToolboxBackgroundAwareDecoder]
        stateLock.lock()
        isBackgrounded = backgrounded
        decoders = activeDecoders.allObjects.compactMap { $0 as? VideoToolboxBackgroundAwareDecoder }
        stateLock.unlock()
        for decoder in decoders {
            decoder.setBackgrounded(backgrounded)
        }
    }

    static func hardwareSupportedCodecs() -> Set<VideoCodec> {
        let base = RTCDefaultVideoDecoderFactory()
        var codecs = Set(base.supportedCodecs().compactMap { info -> VideoCodec? in
            guard isHardwareSupported(info) else { return nil }
            return VideoCodec.fromRtpName(info.name)
        })
        if VTIsHardwareDecodeSupported(kCMVideoCodecType_HEVC) {
            codecs.insert(.hevc)
        }
        return codecs
    }

    func supportedCodecs() -> [RTCVideoCodecInfo] {
        var codecs = baseFactory.supportedCodecs()
        // Upstream libwebrtc's RTCDefaultVideoDecoderFactory intentionally omits
        // H.265 on Apple platforms even when compiled with rtc_use_h265=true;
        // advertise Main-profile H265 whenever VideoToolbox HEVC hardware decode
        // is available and software-only decode was not explicitly selected.
        if mode != .software,
           VTIsHardwareDecodeSupported(kCMVideoCodecType_HEVC),
           !codecs.contains(where: { VideoCodec.fromRtpName($0.name) == .hevc }) {
            codecs.insert(
                RTCVideoCodecInfo(
                    name: "H265",
                    parameters: VideoCodecNegotiation.h265CodecParameters
                ),
                at: 0
            )
        }
        return codecs
    }

    func createDecoder(_ info: RTCVideoCodecInfo) -> RTCVideoDecoder? {
        switch mode {
        case .software:
            return baseFactory.createDecoder(info)
        case .hardware, .auto:
            let fallback = baseFactory.createDecoder(info)
            guard let primary = makeHardwareDecoder(info) else { return fallback }
            return fallback.map { DeskPeerFallbackVideoDecoder(primary: primary, fallback: $0) } ?? primary
        }
    }

    private func makeHardwareDecoder(_ info: RTCVideoCodecInfo) -> RTCVideoDecoder? {
        let upper = info.name.uppercased()
        if (upper == "H265" || upper == "HEVC"),
           VTIsHardwareDecodeSupported(kCMVideoCodecType_HEVC) {
            stateLock.lock()
            let bg = isBackgrounded
            let decoder = VideoToolboxHEVCDecoder(initiallyBackgrounded: bg)
            activeDecoders.add(decoder)
            stateLock.unlock()
            return decoder
        }
        guard let kind = Self.hardwareKind(info) else { return nil }
        stateLock.lock()
        let bg = isBackgrounded
        let decoder = VideoToolboxStreamDecoder(kind: kind, initiallyBackgrounded: bg)
        activeDecoders.add(decoder)
        stateLock.unlock()
        return decoder
    }

    private static func isHardwareSupported(_ info: RTCVideoCodecInfo) -> Bool {
        hardwareKind(info) != nil || isNativeBaseHardwareCodec(info)
    }

    private static func isNativeBaseHardwareCodec(_ info: RTCVideoCodecInfo) -> Bool {
        switch info.name.uppercased() {
        case "H265", "HEVC":
            return VTIsHardwareDecodeSupported(kCMVideoCodecType_HEVC)
        case "H264":
            return VTIsHardwareDecodeSupported(kCMVideoCodecType_H264)
        default:
            return false
        }
    }

    private static func hardwareKind(_ info: RTCVideoCodecInfo) -> VideoToolboxCodecKind? {
        switch info.name.uppercased() {
        case "AV1":
            let profile = info.parameters["profile"] ?? info.parameters["profile-id"]
            let isMainProfile = (profile == nil || profile == "0")
            if isMainProfile, #available(iOS 17.0, *), VTIsHardwareDecodeSupported(vtCodecTypeAV1) {
                return .av1
            }
        case "VP9":
            let profile = info.parameters["profile-id"] ?? info.parameters["profile"]
            let isProfileZero = (profile == nil || profile == "0")
            if isProfileZero && VTIsHardwareDecodeSupported(vtCodecTypeVP9) {
                return .vp9
            }
        default:
            break
        }
        return nil
    }
}
private enum VideoToolboxCodecKind {
    case av1
    case vp9

    var cmCodecType: CMVideoCodecType {
        switch self {
        case .av1: return vtCodecTypeAV1
        case .vp9: return vtCodecTypeVP9
        }
    }

    var implementationName: String {
        switch self {
        case .av1: return "VideoToolbox-AV1"
        case .vp9: return "VideoToolbox-VP9"
        }
    }
}

private final class VideoToolboxStreamDecoder: NSObject, RTCVideoDecoder, VideoToolboxBackgroundAwareDecoder {
    private let kind: VideoToolboxCodecKind
    private let lock = NSLock()
    private var callback: RTCVideoDecoderCallback?
    private var formatDescription: CMVideoFormatDescription?
    private var session: VTDecompressionSession?
    private var configuredWidth: Int = 0
    private var configuredHeight: Int = 0
    private var configuredBox: Data?
    private var configuredPrimaries: UInt8 = 1
    private var configuredTransfer: UInt8 = 1
    private var configuredMatrix: UInt8 = 1
    private var configuredFullRange: Bool = false
    private var lifecycleGate: VideoToolboxLifecycleGate
    private var failed = false
    private var consecutiveResetFailures = 0
    private var consecutiveKeyframeFailures = 0

    init(kind: VideoToolboxCodecKind, initiallyBackgrounded: Bool = false) {
        self.kind = kind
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
        return webRTCCodecOK
    }

    func release() -> Int {
        lock.lock()
        tearDownSessionLocked()
        callback = nil
        failed = false
        consecutiveResetFailures = 0
        consecutiveKeyframeFailures = 0
        lifecycleGate.resetForStartOrRelease()
        lock.unlock()
        return webRTCCodecOK
    }

    func implementationName() -> String {
        kind.implementationName
    }

    func decode(
        _ encodedImage: RTCEncodedImage,
        missingFrames: Bool,
        codecSpecificInfo info: RTCCodecSpecificInfo?,
        renderTimeMs: Int64
    ) -> Int {
        let payload = encodedImage.buffer
        guard !payload.isEmpty else { return webRTCCodecError }

        let isKeyframe = encodedImage.frameType == .videoFrameKey

        lock.lock()
        if failed {
            lock.unlock()
            return webRTCCodecError
        }

        switch lifecycleGate.preDecode(isKeyframe: isKeyframe) {
        case .dropWhileBackgrounded:
            if session != nil {
                tearDownSessionLocked()
            }
            lock.unlock()
            return webRTCCodecOK
        case .requestKeyframeAfterResume:
            lock.unlock()
            return webRTCCodecOKRequestKeyframe
        case .proceed:
            break
        }

        if isKeyframe || session == nil {
            if let header = parseConfigHeader(payload) {
                let needsReconfigure = session == nil ||
                    configuredWidth != header.width ||
                    configuredHeight != header.height ||
                    configuredBox != header.configBox ||
                    configuredPrimaries != header.colourPrimaries ||
                    configuredTransfer != header.transferCharacteristics ||
                    configuredMatrix != header.matrixCoefficients ||
                    configuredFullRange != header.fullRange
                if needsReconfigure {
                    let configureStatus = configureSessionLocked(header: header)
                    if configureStatus != noErr {
                        if lifecycleGate.isBackgrounded {
                            tearDownSessionLocked()
                            lock.unlock()
                            return webRTCCodecOK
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
                            return webRTCCodecOKRequestKeyframe
                        case .permanentFailure:
                            failed = true
                            lock.unlock()
                            return webRTCCodecError
                        }
                    }
                }
            }
        }

        guard let activeSession = session, let activeFormat = formatDescription else {
            // Do not permanently fall back on initial delta frames before the first IDR arrives.
            lock.unlock()
            return webRTCCodecOKRequestKeyframe
        }
        let activeCallback = callback
        lock.unlock()

        var blockBuffer: CMBlockBuffer?
        let createStatus = CMBlockBufferCreateWithMemoryBlock(
            allocator: kCFAllocatorDefault,
            memoryBlock: nil,
            blockLength: payload.count,
            blockAllocator: kCFAllocatorDefault,
            customBlockSource: nil,
            offsetToData: 0,
            dataLength: payload.count,
            flags: 0,
            blockBufferOut: &blockBuffer
        )
        guard createStatus == noErr, let blockBuffer else {
            return webRTCCodecError
        }

        let copyStatus: OSStatus = payload.withUnsafeBytes { rawBuf in
            guard let baseAddress = rawBuf.baseAddress else { return OSStatus(-1) }
            return CMBlockBufferReplaceDataBytes(
                with: baseAddress,
                blockBuffer: blockBuffer,
                offsetIntoDestination: 0,
                dataLength: payload.count
            )
        }
        guard copyStatus == noErr else {
            return webRTCCodecError
        }

        var sampleBuffer: CMSampleBuffer?
        var sampleSize = payload.count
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
            return webRTCCodecError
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
                return webRTCCodecOK
            }
            let decision = VideoToolboxErrorPolicy.classify(
                status: Int32(errStatus),
                isKeyframe: isKeyframe,
                consecutiveResetFailures: &consecutiveResetFailures,
                consecutiveKeyframeFailures: &consecutiveKeyframeFailures
            )
            switch decision {
            case .requestKeyframe:
                return webRTCCodecOKRequestKeyframe
            case .resetSessionAndRequestKeyframe:
                tearDownSessionLocked()
                return webRTCCodecOKRequestKeyframe
            case .permanentFailure:
                tearDownSessionLocked()
                failed = true
                return webRTCCodecError
            }
        }

        lock.lock()
        consecutiveResetFailures = 0
        consecutiveKeyframeFailures = 0
        lock.unlock()
        return webRTCCodecOK
    }

    private func parseConfigHeader(_ data: Data) -> ParsedVideoFrameHeader? {
        switch kind {
        case .av1:
            return VideoCodecConfigParser.parseAV1SequenceHeader(data)
        case .vp9:
            return VideoCodecConfigParser.parseVP9Keyframe(data)
        }
    }

    private func configureSessionLocked(header: ParsedVideoFrameHeader) -> OSStatus {
        tearDownSessionLocked()

        let atoms: [String: Data] = [header.configAtomName: header.configBox]
        var extensions: [CFString: Any] = [
            kCMFormatDescriptionExtension_SampleDescriptionExtensionAtoms: atoms as NSDictionary,
            kCMFormatDescriptionExtension_FullRangeVideo: (header.fullRange ? kCFBooleanTrue : kCFBooleanFalse) as Any
        ]
        if let primaries = Self.cmColorPrimaries(for: header.colourPrimaries) {
            extensions[kCMFormatDescriptionExtension_ColorPrimaries] = primaries
        }
        if let transfer = Self.cmTransferFunction(for: header.transferCharacteristics) {
            extensions[kCMFormatDescriptionExtension_TransferFunction] = transfer
        }
        if let matrix = Self.cmYCbCrMatrix(for: header.matrixCoefficients) {
            extensions[kCMFormatDescriptionExtension_YCbCrMatrix] = matrix
        }

        var fmt: CMVideoFormatDescription?
        let fmtStatus = CMVideoFormatDescriptionCreate(
            allocator: kCFAllocatorDefault,
            codecType: kind.cmCodecType,
            width: Int32(header.width),
            height: Int32(header.height),
            extensions: extensions as CFDictionary,
            formatDescriptionOut: &fmt
        )
        guard fmtStatus == noErr, let fmt else {
            return fmtStatus != noErr ? fmtStatus : OSStatus(VideoToolboxErrorPolicy.invalidSessionErr)
        }

        let pixelFormat: OSType = header.fullRange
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
        formatDescription = fmt
        session = newSession
        configuredWidth = header.width
        configuredHeight = header.height
        configuredBox = header.configBox
        configuredPrimaries = header.colourPrimaries
        configuredTransfer = header.transferCharacteristics
        configuredMatrix = header.matrixCoefficients
        configuredFullRange = header.fullRange
        return noErr
    }

    private static func cmColorPrimaries(for code: UInt8) -> CFString? {
        switch code {
        case 1, 2:
            return kCMFormatDescriptionColorPrimaries_ITU_R_709_2
        case 5, 6:
            return kCMFormatDescriptionColorPrimaries_SMPTE_C
        case 9:
            return kCMFormatDescriptionColorPrimaries_ITU_R_2020
        case 12:
            return kCMFormatDescriptionColorPrimaries_P3_D65
        default:
            return nil
        }
    }

    private static func cmTransferFunction(for code: UInt8) -> CFString? {
        switch code {
        case 1, 2, 6, 14, 15:
            return kCMFormatDescriptionTransferFunction_ITU_R_709_2
        case 13:
            return kCMFormatDescriptionTransferFunction_sRGB
        case 16:
            return kCMFormatDescriptionTransferFunction_SMPTE_ST_2084_PQ
        case 18:
            return kCMFormatDescriptionTransferFunction_ITU_R_2100_HLG
        default:
            return nil
        }
    }

    private static func cmYCbCrMatrix(for code: UInt8) -> CFString? {
        switch code {
        case 1, 2:
            return kCMFormatDescriptionYCbCrMatrix_ITU_R_709_2
        case 5, 6:
            return kCMFormatDescriptionYCbCrMatrix_ITU_R_601_4
        case 9:
            return kCMFormatDescriptionYCbCrMatrix_ITU_R_2020
        default:
            return nil
        }
    }

    private func tearDownSessionLocked() {
        if let activeSession = session {
            VTDecompressionSessionWaitForAsynchronousFrames(activeSession)
            VTDecompressionSessionInvalidate(activeSession)
            session = nil
        }
        formatDescription = nil
        configuredWidth = 0
        configuredHeight = 0
        configuredBox = nil
    }
}

private final class DeskPeerFallbackVideoDecoder: NSObject, RTCVideoDecoder {
    private let primary: RTCVideoDecoder
    private let fallback: RTCVideoDecoder
    private let lock = NSLock()
    private var usingFallback = false
    private var savedCallback: RTCVideoDecoderCallback?
    private var savedCores: Int32 = 4

    init(primary: RTCVideoDecoder, fallback: RTCVideoDecoder) {
        self.primary = primary
        self.fallback = fallback
        super.init()
    }

    func setCallback(_ callback: @escaping RTCVideoDecoderCallback) {
        lock.lock()
        savedCallback = callback
        let isFallback = usingFallback
        lock.unlock()
        if isFallback {
            fallback.setCallback(callback)
        } else {
            primary.setCallback(callback)
        }
    }

    func startDecode(withNumberOfCores numberOfCores: Int32) -> Int {
        lock.lock()
        savedCores = numberOfCores
        let isFallback = usingFallback
        lock.unlock()
        if isFallback {
            return fallback.startDecode(withNumberOfCores: numberOfCores)
        }
        let rc = primary.startDecode(withNumberOfCores: numberOfCores)
        if rc < 0 {
            return switchToFallback()
        }
        return rc
    }

    func release() -> Int {
        lock.lock()
        let isFallback = usingFallback
        lock.unlock()
        return isFallback ? fallback.release() : primary.release()
    }

    func implementationName() -> String {
        lock.lock()
        let isFallback = usingFallback
        lock.unlock()
        return isFallback ? fallback.implementationName() : primary.implementationName()
    }

    func decode(
        _ encodedImage: RTCEncodedImage,
        missingFrames: Bool,
        codecSpecificInfo info: RTCCodecSpecificInfo?,
        renderTimeMs: Int64
    ) -> Int {
        lock.lock()
        let isFallback = usingFallback
        lock.unlock()
        if isFallback {
            return fallback.decode(
                encodedImage,
                missingFrames: missingFrames,
                codecSpecificInfo: info,
                renderTimeMs: renderTimeMs
            )
        }
        let rc = primary.decode(
            encodedImage,
            missingFrames: missingFrames,
            codecSpecificInfo: info,
            renderTimeMs: renderTimeMs
        )
        if rc < 0 {
            let fallbackStartRc = switchToFallback()
            if fallbackStartRc < 0 {
                return fallbackStartRc
            }
            if encodedImage.frameType == .videoFrameKey {
                return fallback.decode(
                    encodedImage,
                    missingFrames: missingFrames,
                    codecSpecificInfo: info,
                    renderTimeMs: renderTimeMs
                )
            }
            return webRTCCodecOKRequestKeyframe
        }
        return rc
    }

    @discardableResult
    private func switchToFallback() -> Int {
        lock.lock()
        if usingFallback {
            lock.unlock()
            return webRTCCodecOK
        }
        usingFallback = true
        let cb = savedCallback
        let cores = savedCores
        lock.unlock()
        _ = primary.release()
        if let cb {
            fallback.setCallback(cb)
        }
        return fallback.startDecode(withNumberOfCores: cores)
    }
}

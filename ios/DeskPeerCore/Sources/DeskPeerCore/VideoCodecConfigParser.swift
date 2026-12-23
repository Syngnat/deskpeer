import Foundation

public struct ParsedVideoFrameHeader: Equatable, Sendable {
    public let isKeyframe: Bool
    public let width: Int
    public let height: Int
    public let configBox: Data
    public let configAtomName: String
    public let colourPrimaries: UInt8
    public let transferCharacteristics: UInt8
    public let matrixCoefficients: UInt8
    public let fullRange: Bool

    public init(
        isKeyframe: Bool,
        width: Int,
        height: Int,
        configBox: Data,
        configAtomName: String,
        colourPrimaries: UInt8 = 1,
        transferCharacteristics: UInt8 = 1,
        matrixCoefficients: UInt8 = 1,
        fullRange: Bool = false
    ) {
        self.isKeyframe = isKeyframe
        self.width = width
        self.height = height
        self.configBox = configBox
        self.configAtomName = configAtomName
        self.colourPrimaries = colourPrimaries
        self.transferCharacteristics = transferCharacteristics
        self.matrixCoefficients = matrixCoefficients
        self.fullRange = fullRange
    }
}

public struct ParsedHEVCAnnexBFrame: Equatable, Sendable {
    public let vps: Data?
    public let sps: Data?
    public let pps: Data?
    /// 4-byte big-endian HVCC length-prefixed NALU payload ready for `CMBlockBuffer`
    /// (excluding parameter sets 32/33/34 and delimiter/EOS/EOB 35/36/37).
    public let hvccPayload: Data
    /// True when any NALU in the access unit is an IRAP slice (BLA/IDR/CRA, types 16...23).
    public let containsIRAP: Bool
    /// True when any VCL slice NALU (types 0...31) is present in `hvccPayload`.
    public let hasVCLSlice: Bool

    public init(
        vps: Data? = nil,
        sps: Data? = nil,
        pps: Data? = nil,
        hvccPayload: Data = Data(),
        containsIRAP: Bool = false,
        hasVCLSlice: Bool = false
    ) {
        self.vps = vps
        self.sps = sps
        self.pps = pps
        self.hvccPayload = hvccPayload
        self.containsIRAP = containsIRAP
        self.hasVCLSlice = hasVCLSlice
    }
}

public enum HEVCPreDecodeAction: Equatable, Sendable {
    case decode
    case acceptWithoutDecode
    case requestKeyframe
}

public extension ParsedHEVCAnnexBFrame {
    /// Decides whether a parsed HEVC Annex-B access unit should be submitted to
    /// `VTDecompressionSessionDecodeFrame`:
    /// - Frames with a VCL slice (`hasVCLSlice && !hvccPayload.isEmpty`) decode normally.
    /// - Parameter-set-only (or parameter-set + SEI) packets update cached VPS/SPS/PPS
    ///   without passing a slice-less sample buffer into VideoToolbox.
    /// - Unrecognized/non-Annex-B or slice-less payloads without parameter sets request a
    ///   keyframe when handling a keyframe or before the session exists so recovery never stalls.
    func preDecodeAction(isKeyframe: Bool, hasActiveSession: Bool) -> HEVCPreDecodeAction {
        if hasVCLSlice && !hvccPayload.isEmpty {
            return .decode
        }
        if vps != nil || sps != nil || pps != nil {
            return .acceptWithoutDecode
        }
        return (isKeyframe || !hasActiveSession) ? .requestKeyframe : .acceptWithoutDecode
    }
}

public enum VideoToolboxDecodeGateAction: Equatable, Sendable {
    case dropWhileBackgrounded
    case requestKeyframeAfterResume
    case proceed
}

/// Thread-safe (caller-locked) lifecycle gate preventing VideoToolbox calls while the
/// iOS app is backgrounded/resigning active, and cleanly requesting a keyframe on resume.
public struct VideoToolboxLifecycleGate: Equatable, Sendable {
    public private(set) var isBackgrounded: Bool
    public private(set) var needsKeyframeAfterResume: Bool = false

    public init(isBackgrounded: Bool = false) {
        self.isBackgrounded = isBackgrounded
    }

    /// Returns `true` when transitioning into background and the caller should tear down
    /// its active `VTDecompressionSession`.
    @discardableResult
    public mutating func setBackgrounded(_ backgrounded: Bool) -> Bool {
        if backgrounded {
            let shouldTearDown = !isBackgrounded
            isBackgrounded = true
            return shouldTearDown
        }
        if isBackgrounded {
            isBackgrounded = false
            needsKeyframeAfterResume = true
        }
        return false
    }

    public mutating func preDecode(isKeyframe: Bool) -> VideoToolboxDecodeGateAction {
        if isBackgrounded {
            return .dropWhileBackgrounded
        }
        if needsKeyframeAfterResume {
            if isKeyframe {
                needsKeyframeAfterResume = false
                return .proceed
            }
            return .requestKeyframeAfterResume
        }
        return .proceed
    }

    public mutating func resetForStartOrRelease() {
        needsKeyframeAfterResume = false
    }
}

public enum VideoToolboxDecodeErrorDecision: Equatable, Sendable {
    case requestKeyframe
    case resetSessionAndRequestKeyframe
    case permanentFailure
}

/// Classifies VideoToolbox decode errors into recoverable keyframe-request vs
/// session-reset vs permanent software-fallback decisions.
public enum VideoToolboxErrorPolicy {
    public static let invalidSessionErr: Int32 = -12903
    public static let videoDecoderBadDataErr: Int32 = -12909
    public static let videoDecoderMalfunctionErr: Int32 = -12911
    public static let videoDecoderReferenceMissingErr: Int32 = -17694
    public static let codecBadDataErr: Int32 = -8969
    public static let maxConsecutiveSessionResets = 3
    public static let maxConsecutiveKeyframeFailures = 3

    public static func isRecoverableNonKeyframeStatus(_ status: Int32) -> Bool {
        status == videoDecoderReferenceMissingErr ||
            status == codecBadDataErr ||
            status == videoDecoderBadDataErr
    }

    public static func classifyConfigureFailure(
        status: Int32,
        consecutiveResetFailures: inout Int,
        consecutiveKeyframeFailures: inout Int
    ) -> VideoToolboxDecodeErrorDecision {
        classify(
            status: status,
            isKeyframe: true,
            consecutiveResetFailures: &consecutiveResetFailures,
            consecutiveKeyframeFailures: &consecutiveKeyframeFailures
        )
    }

    public static func classify(
        status: Int32,
        isKeyframe: Bool,
        consecutiveResetFailures: inout Int,
        consecutiveKeyframeFailures: inout Int
    ) -> VideoToolboxDecodeErrorDecision {
        if status == invalidSessionErr || status == videoDecoderMalfunctionErr {
            consecutiveResetFailures += 1
            if consecutiveResetFailures < maxConsecutiveSessionResets {
                return .resetSessionAndRequestKeyframe
            }
            return .permanentFailure
        }
        if !isKeyframe && isRecoverableNonKeyframeStatus(status) {
            return .requestKeyframe
        }
        if isKeyframe {
            consecutiveKeyframeFailures += 1
            if consecutiveKeyframeFailures < maxConsecutiveKeyframeFailures {
                return .resetSessionAndRequestKeyframe
            }
            return .permanentFailure
        }
        consecutiveResetFailures += 1
        if consecutiveResetFailures < maxConsecutiveSessionResets {
            return .resetSessionAndRequestKeyframe
        }
        return .permanentFailure
    }
}

public enum VideoCodecConfigParser {
    /// Splits an Annex-B HEVC access unit (as produced by WebRTC's
    /// `VideoRtpDepacketizerH265`) into cached VPS/SPS/PPS parameter sets and a
    /// 4-byte big-endian HVCC length-prefixed payload for Apple VideoToolbox.
    public static func parseHEVCAnnexBFrame(_ data: Data) -> ParsedHEVCAnnexBFrame {
        let count = data.count
        guard count >= 5 else { return ParsedHEVCAnnexBFrame() }

        return data.withUnsafeBytes { rawBuf -> ParsedHEVCAnnexBFrame in
            guard let ptr = rawBuf.bindMemory(to: UInt8.self).baseAddress else {
                return ParsedHEVCAnnexBFrame()
            }

            func findStartCode(from start: Int) -> (offset: Int, length: Int)? {
                var i = start
                while i + 2 < count {
                    if ptr[i] == 0 && ptr[i + 1] == 0 {
                        if ptr[i + 2] == 1 {
                            return (i, 3)
                        }
                        if i + 3 < count && ptr[i + 2] == 0 && ptr[i + 3] == 1 {
                            return (i, 4)
                        }
                    }
                    i += 1
                }
                return nil
            }

            guard var current = findStartCode(from: 0) else {
                return ParsedHEVCAnnexBFrame()
            }

            var vps: Data?
            var sps: Data?
            var pps: Data?
            var hvcc = Data()
            hvcc.reserveCapacity(count + 16)
            var containsIRAP = false
            var hasVCLSlice = false

            while true {
                let nalStart = current.offset + current.length
                let next = findStartCode(from: nalStart)
                var nalEnd = next?.offset ?? count
                if nalEnd > nalStart + 1 {
                    let nalType = (ptr[nalStart] >> 1) & 0x3F
                    switch nalType {
                    case 32, 33, 34:
                        // Strip Annex-B trailing_zero_8bits padding on parameter sets
                        // (HEVC RBSP always ends with rbsp_stop_one_bit != 0x00).
                        while nalEnd > nalStart + 2 && ptr[nalEnd - 1] == 0 {
                            nalEnd -= 1
                        }
                        let paramData = Data(bytes: ptr + nalStart, count: nalEnd - nalStart)
                        if nalType == 32 {
                            vps = paramData
                        } else if nalType == 33 {
                            sps = paramData
                        } else {
                            pps = paramData
                        }
                    case 35, 36, 37:
                        // Skip AUD / EOS / EOB delimiters before feeding HVCC.
                        break
                    default:
                        let nalLen = nalEnd - nalStart
                        if (16...23).contains(nalType) {
                            containsIRAP = true
                        }
                        if nalType <= 31 {
                            hasVCLSlice = true
                        }
                        var beLen = UInt32(nalLen).bigEndian
                        withUnsafeBytes(of: &beLen) { lenBytes in
                            hvcc.append(contentsOf: lenBytes)
                        }
                        hvcc.append(ptr + nalStart, count: nalLen)
                    }
                }
                guard let nextCode = next else { break }
                current = nextCode
            }

            return ParsedHEVCAnnexBFrame(
                vps: vps,
                sps: sps,
                pps: pps,
                hvccPayload: hvcc,
                containsIRAP: containsIRAP,
                hasVCLSlice: hasVCLSlice
            )
        }
    }

    /// Parses a VP9 uncompressed frame header and returns dimension + `vpcC`
    /// FullBox record if the frame is a standalone VP9 keyframe.
    public static func parseVP9Keyframe(_ data: Data) -> ParsedVideoFrameHeader? {
        guard data.count >= 10 else { return nil }
        var reader = BitReader(data)
        guard let marker = reader.readBits(2), marker == 0b10 else { return nil }
        guard let profileLow = reader.readBits(1),
              let profileHigh = reader.readBits(1) else {
            return nil
        }
        let profile = (profileHigh << 1) | profileLow
        if profile == 3 {
            guard let reserved = reader.readBits(1), reserved == 0 else { return nil }
        }
        guard let showExisting = reader.readBits(1), showExisting == 0 else { return nil }
        guard let frameType = reader.readBits(1), frameType == 0 else { return nil } // 0 == KEY_FRAME
        guard reader.readBits(1) != nil, // show_frame
              reader.readBits(1) != nil else { // error_resilient_mode
            return nil
        }
        guard let sync0 = reader.readBits(8), sync0 == 0x49,
              let sync1 = reader.readBits(8), sync1 == 0x83,
              let sync2 = reader.readBits(8), sync2 == 0x42 else {
            return nil
        }

        // color_config()
        let bitDepth: UInt8
        if profile >= 2 {
            guard let tenOrTwelve = reader.readBits(1) else { return nil }
            bitDepth = (tenOrTwelve == 1) ? 12 : 10
        } else {
            bitDepth = 8
        }
        guard let colorSpace = reader.readBits(3) else { return nil }
        let fullRange: UInt8
        let subsamplingX: Int
        let subsamplingY: Int
        if colorSpace != 7 {
            guard let rangeBit = reader.readBits(1) else { return nil }
            fullRange = UInt8(rangeBit & 1)
            if profile == 1 || profile == 3 {
                guard let sx = reader.readBits(1),
                      let sy = reader.readBits(1),
                      reader.readBits(1) != nil else {
                    return nil
                }
                subsamplingX = sx
                subsamplingY = sy
            } else {
                subsamplingX = 1
                subsamplingY = 1
            }
        } else {
            fullRange = 1
            if profile == 1 || profile == 3 {
                guard reader.readBits(1) != nil else { return nil }
            }
            subsamplingX = 0
            subsamplingY = 0
        }

        // frame_size()
        guard let widthMinus1 = reader.readBits(16),
              let heightMinus1 = reader.readBits(16) else {
            return nil
        }
        let width = widthMinus1 + 1
        let height = heightMinus1 + 1
        guard width > 0, height > 0 else { return nil }

        let chromaSubsampling: UInt8
        switch (subsamplingX, subsamplingY) {
        case (1, 1): chromaSubsampling = 0 // 4:2:0 vertical
        case (1, 0): chromaSubsampling = 2 // 4:2:2
        default: chromaSubsampling = 3 // 4:4:4
        }

        // ISO-BMFF VPCodecConfigurationBox ('vpcC') FullBox payload (12 bytes).
        let level: UInt8 = (width * height > 2_228_224) ? 51 : 41
        let colourPrimaries: UInt8
        let transferCharacteristics: UInt8
        let matrixCoefficients: UInt8
        switch colorSpace {
        case 1, 3: // BT.601 (CS_BT_601) / SMPTE-170M (CS_SMPTE_170)
            colourPrimaries = 6
            transferCharacteristics = 6
            matrixCoefficients = 6
        case 5: // BT.2020 (CS_BT_2020)
            colourPrimaries = 9
            transferCharacteristics = 14
            matrixCoefficients = 9
        case 7: // RGB / sRGB
            colourPrimaries = 1
            transferCharacteristics = 13
            matrixCoefficients = 0
        default: // BT.709 / unspecified
            colourPrimaries = 1
            transferCharacteristics = 1
            matrixCoefficients = 1
        }
        let packedFlags: UInt8 = (bitDepth << 4) | (chromaSubsampling << 1) | (fullRange & 1)
        let vpcc = Data([
            0x01, 0x00, 0x00, 0x00, // FullBox version=1, flags=0
            UInt8(profile & 0xFF),
            level,
            packedFlags,
            colourPrimaries,
            transferCharacteristics,
            matrixCoefficients,
            0x00, 0x00 // codecIntializationDataSize = 0
        ])

        return ParsedVideoFrameHeader(
            isKeyframe: true,
            width: width,
            height: height,
            configBox: vpcc,
            configAtomName: "vpcC",
            colourPrimaries: colourPrimaries,
            transferCharacteristics: transferCharacteristics,
            matrixCoefficients: matrixCoefficients,
            fullRange: fullRange != 0
        )
    }

    /// Scans an AV1 temporal unit for `OBU_SEQUENCE_HEADER` and builds an
    /// ISO-BMFF `av1C` codec configuration record.
    public static func parseAV1SequenceHeader(_ data: Data) -> ParsedVideoFrameHeader? {
        var offset = 0
        while offset < data.count {
            let obuStart = offset
            let headerByte = data[data.index(data.startIndex, offsetBy: offset)]
            offset += 1
            let forbidden = (headerByte >> 7) & 1
            if forbidden != 0 { return nil }
            let obuType = (headerByte >> 3) & 0x0F
            let hasExtension = ((headerByte >> 2) & 1) == 1
            let hasSizeField = ((headerByte >> 1) & 1) == 1
            if hasExtension {
                guard offset < data.count else { return nil }
                offset += 1
            }

            let payloadSize: Int
            if hasSizeField {
                guard let (lebValue, lebBytes) = readLEB128(data, offset: offset) else {
                    return nil
                }
                offset += lebBytes
                guard lebValue <= data.count - offset else { return nil }
                payloadSize = lebValue
            } else {
                payloadSize = data.count - offset
            }

            let payloadEnd = offset + payloadSize
            let base = data.startIndex
            let payload = data.subdata(in: (base + offset)..<(base + payloadEnd))
            let fullOBU = data.subdata(in: (base + obuStart)..<(base + payloadEnd))
            if obuType == 1 { // OBU_SEQUENCE_HEADER
                return decodeAV1SequenceHeader(payload: payload, rawOBU: fullOBU, hadSizeField: hasSizeField)
            }
            offset = payloadEnd
        }
        return nil
    }

    private static func decodeAV1SequenceHeader(payload: Data, rawOBU: Data, hadSizeField: Bool) -> ParsedVideoFrameHeader? {
        var reader = BitReader(payload)
        guard let seqProfile = reader.readBits(3),
              let stillPicture = reader.readBits(1),
              let reducedStillHeader = reader.readBits(1) else {
            return nil
        }

        let seqLevelIdx0: Int
        var seqTier0 = 0
        var decoderModelInfoPresent = 0
        var bufferDelayLengthMinus1 = 0
        var initialDisplayDelayPresent = 0

        if reducedStillHeader == 1 {
            guard let lvl = reader.readBits(5) else { return nil }
            seqLevelIdx0 = lvl
        } else {
            guard let timingInfoPresent = reader.readBits(1) else { return nil }
            if timingInfoPresent == 1 {
                // num_units_in_display_tick (32) + time_scale (32)
                guard reader.skipBits(64) else { return nil }
                guard let equalPicInterval = reader.readBits(1) else { return nil }
                if equalPicInterval == 1 {
                    guard reader.skipUVLC() else { return nil }
                }
                guard let dmPresent = reader.readBits(1) else { return nil }
                decoderModelInfoPresent = dmPresent
                if dmPresent == 1 {
                    guard let bdl = reader.readBits(5) else { return nil }
                    bufferDelayLengthMinus1 = bdl
                    // num_units_in_decoding_tick (32) + buffer_removal_time_length_minus_1 (5) + frame_presentation_time_length_minus_1 (5)
                    guard reader.skipBits(42) else { return nil }
                }
            }
            guard let iddPresent = reader.readBits(1),
                  let opCountMinus1 = reader.readBits(5) else {
                return nil
            }
            initialDisplayDelayPresent = iddPresent
            var firstLevel = 0
            var firstTier = 0
            for i in 0...opCountMinus1 {
                guard reader.skipBits(12) else { return nil } // operating_point_idc
                guard let lvl = reader.readBits(5) else { return nil }
                var tier = 0
                if lvl > 7 {
                    guard let t = reader.readBits(1) else { return nil }
                    tier = t
                }
                if i == 0 {
                    firstLevel = lvl
                    firstTier = tier
                }
                if decoderModelInfoPresent == 1 {
                    guard let presentForOp = reader.readBits(1) else { return nil }
                    if presentForOp == 1 {
                        let bits = 2 * (bufferDelayLengthMinus1 + 1) + 1
                        guard reader.skipBits(bits) else { return nil }
                    }
                }
                if initialDisplayDelayPresent == 1 {
                    guard let presentForOp = reader.readBits(1) else { return nil }
                    if presentForOp == 1 {
                        guard reader.skipBits(4) else { return nil }
                    }
                }
            }
            seqLevelIdx0 = firstLevel
            seqTier0 = firstTier
        }

        guard let widthBitsMinus1 = reader.readBits(4),
              let heightBitsMinus1 = reader.readBits(4),
              let maxWidthMinus1 = reader.readBits(widthBitsMinus1 + 1),
              let maxHeightMinus1 = reader.readBits(heightBitsMinus1 + 1) else {
            return nil
        }
        let width = maxWidthMinus1 + 1
        let height = maxHeightMinus1 + 1
        guard width > 0, height > 0 else { return nil }

        if reducedStillHeader == 0 {
            guard let frameIdNumbersPresent = reader.readBits(1) else { return nil }
            if frameIdNumbersPresent == 1 {
                guard reader.skipBits(7) else { return nil } // delta_frame_id_length_minus_1 (4) + additional_frame_id_length_minus_1 (3)
            }
        }
        // use_128x128_superblock (1) + enable_filter_intra (1) + enable_intra_edge_filter (1)
        guard reader.skipBits(3) else { return nil }
        if reducedStillHeader == 0 {
            // enable_interintra_compound (1) + enable_masked_compound (1) + enable_warped_motion (1) + enable_dual_filter (1)
            guard reader.skipBits(4) else { return nil }
            guard let enableOrderHint = reader.readBits(1) else { return nil }
            if enableOrderHint == 1 {
                guard reader.skipBits(2) else { return nil } // enable_jnt_comp + enable_ref_frame_mvs
            }
            guard let seqChooseScreen = reader.readBits(1) else { return nil }
            var forceScreen = 0
            if seqChooseScreen == 0 {
                guard let f = reader.readBits(1) else { return nil }
                forceScreen = f
            } else {
                forceScreen = 2
            }
            if forceScreen > 0 {
                guard let seqChooseIntMv = reader.readBits(1) else { return nil }
                if seqChooseIntMv == 0 {
                    guard reader.skipBits(1) else { return nil }
                }
            }
            if enableOrderHint == 1 {
                guard reader.skipBits(3) else { return nil } // order_hint_bits_minus_1
            }
        }
        // enable_superres (1) + enable_cdef (1) + enable_restoration (1)
        guard reader.skipBits(3) else { return nil }

        // color_config()
        guard let highBitdepth = reader.readBits(1) else { return nil }
        var twelveBit = 0
        if seqProfile == 2 && highBitdepth == 1 {
            guard let tb = reader.readBits(1) else { return nil }
            twelveBit = tb
        }
        var monoChrome = 0
        if seqProfile != 1 {
            guard let mc = reader.readBits(1) else { return nil }
            monoChrome = mc
        }
        guard let colorDescPresent = reader.readBits(1) else { return nil }
        var colorPrimaries = 2
        var transferCharacteristics = 2
        var matrixCoefficients = 2
        if colorDescPresent == 1 {
            guard let cp = reader.readBits(8),
                  let tc = reader.readBits(8),
                  let mc = reader.readBits(8) else {
                return nil
            }
            colorPrimaries = cp
            transferCharacteristics = tc
            matrixCoefficients = mc
        }
        var subsamplingX = 1
        var subsamplingY = 1
        var chromaSamplePos = 0
        var fullRange = false
        if monoChrome == 1 {
            guard let colorRange = reader.readBits(1) else { return nil }
            fullRange = (colorRange == 1)
            subsamplingX = 1
            subsamplingY = 1
        } else if colorPrimaries == 1 && transferCharacteristics == 13 && matrixCoefficients == 0 {
            fullRange = true
            subsamplingX = 0
            subsamplingY = 0
        } else {
            guard let colorRange = reader.readBits(1) else { return nil }
            fullRange = (colorRange == 1)
            if seqProfile == 0 {
                subsamplingX = 1
                subsamplingY = 1
            } else if seqProfile == 1 {
                subsamplingX = 0
                subsamplingY = 0
            } else {
                if twelveBit == 1 {
                    guard let sx = reader.readBits(1) else { return nil }
                    subsamplingX = sx
                    if sx == 1 {
                        guard let sy = reader.readBits(1) else { return nil }
                        subsamplingY = sy
                    } else {
                        subsamplingY = 0
                    }
                } else {
                    subsamplingX = 1
                    subsamplingY = 0
                }
            }
            if subsamplingX == 1 && subsamplingY == 1 {
                guard let csp = reader.readBits(2) else { return nil }
                chromaSamplePos = csp
            }
        }
        _ = stillPicture

        let byte0: UInt8 = 0x81 // marker=1 (bit 7), version=1 (bits 0..6)
        let byte1: UInt8 = (UInt8(seqProfile & 0x07) << 5) | UInt8(seqLevelIdx0 & 0x1F)
        var byte2: UInt8 = UInt8(seqTier0 & 1) << 7
        byte2 |= UInt8(highBitdepth & 1) << 6
        byte2 |= UInt8(twelveBit & 1) << 5
        byte2 |= UInt8(monoChrome & 1) << 4
        byte2 |= UInt8(subsamplingX & 1) << 3
        byte2 |= UInt8(subsamplingY & 1) << 2
        byte2 |= UInt8(chromaSamplePos & 0x03)
        let byte3: UInt8 = 0x00

        var av1c = Data([byte0, byte1, byte2, byte3])
        if hadSizeField {
            av1c.append(rawOBU)
        } else {
            // Ensure OBU in configOBUs carries obu_has_size_field = 1 as required by ISO-BMFF av1C.
            let origHeader = rawOBU.first ?? 0x0A
            let newHeader = origHeader | 0x02
            av1c.append(newHeader)
            if rawOBU.count > 1 && ((origHeader >> 2) & 1) == 1 {
                av1c.append(rawOBU[rawOBU.index(rawOBU.startIndex, offsetBy: 1)])
            }
            av1c.append(contentsOf: encodeLEB128(payload.count))
            av1c.append(payload)
        }

        return ParsedVideoFrameHeader(
            isKeyframe: true,
            width: width,
            height: height,
            configBox: av1c,
            configAtomName: "av1C",
            colourPrimaries: UInt8(colorPrimaries & 0xFF),
            transferCharacteristics: UInt8(transferCharacteristics & 0xFF),
            matrixCoefficients: UInt8(matrixCoefficients & 0xFF),
            fullRange: fullRange
        )
    }

    private static func readLEB128(_ data: Data, offset: Int) -> (Int, Int)? {
        var value = 0
        var bytes = 0
        for i in 0..<8 {
            let idx = offset + i
            guard idx < data.count else { return nil }
            let byte = Int(data[data.index(data.startIndex, offsetBy: idx)])
            value |= (byte & 0x7F) << (i * 7)
            bytes += 1
            if (byte & 0x80) == 0 {
                return (value, bytes)
            }
        }
        return nil
    }

    private static func encodeLEB128(_ value: Int) -> [UInt8] {
        var v = max(0, value)
        var out: [UInt8] = []
        repeat {
            var byte = UInt8(v & 0x7F)
            v >>= 7
            if v > 0 {
                byte |= 0x80
            }
            out.append(byte)
        } while v > 0
        return out
    }
}

private struct BitReader {
    private let data: Data
    private var bitOffset: Int = 0

    init(_ data: Data) {
        self.data = data
    }

    mutating func readBits(_ count: Int) -> Int? {
        guard count >= 0, count <= 31, bitOffset + count <= data.count * 8 else {
            return nil
        }
        var value = 0
        for _ in 0..<count {
            let byteIndex = bitOffset >> 3
            let bitShift = 7 - (bitOffset & 7)
            let bit = (Int(data[data.index(data.startIndex, offsetBy: byteIndex)]) >> bitShift) & 1
            value = (value << 1) | bit
            bitOffset += 1
        }
        return value
    }

    mutating func skipBits(_ count: Int) -> Bool {
        guard count >= 0, bitOffset + count <= data.count * 8 else {
            return false
        }
        bitOffset += count
        return true
    }

    mutating func skipUVLC() -> Bool {
        var leadingZeros = 0
        while let bit = readBits(1) {
            if bit == 1 {
                return skipBits(leadingZeros)
            }
            leadingZeros += 1
            if leadingZeros > 31 {
                return false
            }
        }
        return false
    }
}

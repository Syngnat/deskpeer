package media

import "math"

const (
	av1OBUSequenceHeader       uint8 = 1
	av1OBUTemporalDelimiter    uint8 = 2
	av1OBUFrameHeader          uint8 = 3
	av1OBUTileGroup            uint8 = 4
	av1OBUMetadata             uint8 = 5
	av1OBUFrame                uint8 = 6
	av1OBURedundantFrameHeader uint8 = 7
	av1OBUTileList             uint8 = 8
	av1OBUPadding              uint8 = 15
)

// AV1SequenceConfig holds parsed sequence-header metadata and the ISO BMFF
// AV1CodecConfigurationRecord ("av1C") payload required to initialize native
// hardware AV1 decoders such as Apple VideoToolbox.
type AV1SequenceConfig struct {
	Profile                 uint8
	LevelIdx0               uint8
	Tier0                   uint8
	HighBitdepth            bool
	TwelveBit               bool
	Monochrome              bool
	SubsamplingX            uint8
	SubsamplingY            uint8
	ChromaSamplePos         uint8
	Width                   int
	Height                  int
	ColorPrimaries          uint8
	TransferCharacteristics uint8
	MatrixCoefficients      uint8
	FullRange               bool
	AV1C                    []byte
}

type av1BitReader struct {
	data   []byte
	bitPos int
}

func (r *av1BitReader) remaining() int {
	return len(r.data)*8 - r.bitPos
}

func (r *av1BitReader) readBit() (uint8, bool) {
	if r.bitPos >= len(r.data)*8 {
		return 0, false
	}
	b := (r.data[r.bitPos>>3] >> uint(7-(r.bitPos&7))) & 1
	r.bitPos++
	return b, true
}

func (r *av1BitReader) readBits(n int) (uint64, bool) {
	if n < 0 || n > 64 || r.remaining() < n {
		return 0, false
	}
	var out uint64
	for i := 0; i < n; i++ {
		bit, ok := r.readBit()
		if !ok {
			return 0, false
		}
		out = (out << 1) | uint64(bit)
	}
	return out, true
}

func (r *av1BitReader) readUVLC() (uint64, bool) {
	leadingZeros := 0
	for {
		done, ok := r.readBit()
		if !ok {
			return 0, false
		}
		if done != 0 {
			break
		}
		leadingZeros++
		if leadingZeros >= 32 {
			return (1 << 32) - 1, true
		}
	}
	if leadingZeros == 0 {
		return 0, true
	}
	val, ok := r.readBits(leadingZeros)
	if !ok {
		return 0, false
	}
	return val + (uint64(1) << uint(leadingZeros)) - 1, true
}

func readAV1LEB128(b []byte) (uint64, int, bool) {
	var val uint64
	for i := 0; i < len(b) && i < 8; i++ {
		by := b[i]
		val |= uint64(by&0x7F) << uint(i*7)
		if by&0x80 == 0 {
			if val > math.MaxUint32 {
				return 0, 0, false
			}
			return val, i + 1, true
		}
	}
	return 0, 0, false
}

func appendAV1LEB128(dst []byte, v uint64) []byte {
	for {
		by := byte(v & 0x7F)
		v >>= 7
		if v != 0 {
			by |= 0x80
		}
		dst = append(dst, by)
		if v == 0 {
			return dst
		}
	}
}

type parsedAV1OBU struct {
	obuType      uint8
	hasExt       bool
	extByte      uint8
	hasSizeField bool
	raw          []byte
	payload      []byte
}

func iterAV1OBUs(data []byte, fn func(parsedAV1OBU) bool) bool {
	offset := 0
	for offset < len(data) {
		start := offset
		hdr := data[offset]
		if hdr&0x80 != 0 {
			// obu_forbidden_bit must be 0.
			return false
		}
		obuType := (hdr >> 3) & 0x0F
		hasExt := (hdr & 0x04) != 0
		hasSize := (hdr & 0x02) != 0
		offset++
		var extByte uint8
		if hasExt {
			if offset >= len(data) {
				return false
			}
			extByte = data[offset]
			offset++
		}
		var payloadEnd int
		if hasSize {
			sz, n, ok := readAV1LEB128(data[offset:])
			if !ok {
				return false
			}
			offset += n
			if sz > uint64(len(data)-offset) {
				return false
			}
			payloadEnd = offset + int(sz)
		} else {
			payloadEnd = len(data)
		}
		obu := parsedAV1OBU{
			obuType:      obuType,
			hasExt:       hasExt,
			extByte:      extByte,
			hasSizeField: hasSize,
			raw:          data[start:payloadEnd],
			payload:      data[offset:payloadEnd],
		}
		offset = payloadEnd
		if !fn(obu) {
			return true
		}
	}
	return true
}

func appendSizeDelimitedOBU(dst []byte, obu parsedAV1OBU) []byte {
	if obu.hasSizeField {
		return append(dst, obu.raw...)
	}
	hdr := (obu.obuType << 3) | 0x02
	if obu.hasExt {
		hdr |= 0x04
	}
	dst = append(dst, hdr)
	if obu.hasExt {
		dst = append(dst, obu.extByte)
	}
	dst = appendAV1LEB128(dst, uint64(len(obu.payload)))
	return append(dst, obu.payload...)
}

func boolToU8(b bool) uint8 {
	if b {
		return 1
	}
	return 0
}

// ParseAV1SequenceHeader locates and parses the first OBU_SEQUENCE_HEADER in
// accessUnit (supporting both size-delimited and unsized trailing OBUs) and
// constructs its ISO BMFF av1C configuration record.
func ParseAV1SequenceHeader(accessUnit []byte) (AV1SequenceConfig, bool) {
	var result AV1SequenceConfig
	var found bool
	ok := iterAV1OBUs(accessUnit, func(obu parsedAV1OBU) bool {
		if obu.obuType != av1OBUSequenceHeader {
			return true
		}
		cfg, parsed := parseAV1SequenceHeaderPayload(obu)
		if parsed {
			result = cfg
			found = true
		}
		return false
	})
	if !ok || !found {
		return AV1SequenceConfig{}, false
	}
	return result, true
}

func parseAV1SequenceHeaderPayload(obu parsedAV1OBU) (AV1SequenceConfig, bool) {
	r := av1BitReader{data: obu.payload}
	profile, ok := r.readBits(3)
	if !ok {
		return AV1SequenceConfig{}, false
	}
	if _, ok := r.readBit(); !ok { // still_picture
		return AV1SequenceConfig{}, false
	}
	reducedStill, ok := r.readBit()
	if !ok {
		return AV1SequenceConfig{}, false
	}

	var levelIdx0 uint8
	var tier0 uint8
	if reducedStill != 0 {
		lvl, ok := r.readBits(5)
		if !ok {
			return AV1SequenceConfig{}, false
		}
		levelIdx0 = uint8(lvl)
	} else {
		timingInfoPresent, ok := r.readBit()
		if !ok {
			return AV1SequenceConfig{}, false
		}
		var decoderModelPresent uint8
		var bufDelayLen int
		if timingInfoPresent != 0 {
			if _, ok := r.readBits(32); !ok { // num_units_in_display_tick
				return AV1SequenceConfig{}, false
			}
			if _, ok := r.readBits(32); !ok { // time_scale
				return AV1SequenceConfig{}, false
			}
			eqPic, ok := r.readBit()
			if !ok {
				return AV1SequenceConfig{}, false
			}
			if eqPic != 0 {
				if _, ok := r.readUVLC(); !ok {
					return AV1SequenceConfig{}, false
				}
			}
			decoderModelPresent, ok = r.readBit()
			if !ok {
				return AV1SequenceConfig{}, false
			}
			if decoderModelPresent != 0 {
				bdl, ok := r.readBits(5)
				if !ok {
					return AV1SequenceConfig{}, false
				}
				bufDelayLen = int(bdl) + 1
				if _, ok := r.readBits(32); !ok { // num_units_in_decoding_tick
					return AV1SequenceConfig{}, false
				}
				if _, ok := r.readBits(5); !ok { // buffer_removal_time_length_minus_1
					return AV1SequenceConfig{}, false
				}
				if _, ok := r.readBits(5); !ok { // frame_presentation_time_length_minus_1
					return AV1SequenceConfig{}, false
				}
			}
		}
		initDelayPresent, ok := r.readBit()
		if !ok {
			return AV1SequenceConfig{}, false
		}
		opCntMinus1, ok := r.readBits(5)
		if !ok {
			return AV1SequenceConfig{}, false
		}
		for i := uint64(0); i <= opCntMinus1; i++ {
			if _, ok := r.readBits(12); !ok { // operating_point_idc
				return AV1SequenceConfig{}, false
			}
			lvl, ok := r.readBits(5)
			if !ok {
				return AV1SequenceConfig{}, false
			}
			var tier uint8
			if lvl > 7 {
				tier, ok = r.readBit()
				if !ok {
					return AV1SequenceConfig{}, false
				}
			}
			if i == 0 {
				levelIdx0 = uint8(lvl)
				tier0 = tier
			}
			if decoderModelPresent != 0 {
				opDecPresent, ok := r.readBit()
				if !ok {
					return AV1SequenceConfig{}, false
				}
				if opDecPresent != 0 {
					if _, ok := r.readBits(bufDelayLen); !ok { // decoder_buffer_delay
						return AV1SequenceConfig{}, false
					}
					if _, ok := r.readBits(bufDelayLen); !ok { // encoder_buffer_delay
						return AV1SequenceConfig{}, false
					}
					if _, ok := r.readBit(); !ok { // low_delay_mode_flag
						return AV1SequenceConfig{}, false
					}
				}
			}
			if initDelayPresent != 0 {
				opInitDelay, ok := r.readBit()
				if !ok {
					return AV1SequenceConfig{}, false
				}
				if opInitDelay != 0 {
					if _, ok := r.readBits(4); !ok { // initial_display_delay_minus_1
						return AV1SequenceConfig{}, false
					}
				}
			}
		}
	}

	wBitsMinus1, ok := r.readBits(4)
	if !ok {
		return AV1SequenceConfig{}, false
	}
	hBitsMinus1, ok := r.readBits(4)
	if !ok {
		return AV1SequenceConfig{}, false
	}
	maxWMinus1, ok := r.readBits(int(wBitsMinus1) + 1)
	if !ok {
		return AV1SequenceConfig{}, false
	}
	maxHMinus1, ok := r.readBits(int(hBitsMinus1) + 1)
	if !ok {
		return AV1SequenceConfig{}, false
	}
	width := int(maxWMinus1) + 1
	height := int(maxHMinus1) + 1
	if width <= 0 || height <= 0 {
		return AV1SequenceConfig{}, false
	}

	if reducedStill == 0 {
		frameIDPresent, ok := r.readBit()
		if !ok {
			return AV1SequenceConfig{}, false
		}
		if frameIDPresent != 0 {
			if _, ok := r.readBits(4); !ok { // delta_frame_id_length_minus_2
				return AV1SequenceConfig{}, false
			}
			if _, ok := r.readBits(3); !ok { // additional_frame_id_length_minus_1
				return AV1SequenceConfig{}, false
			}
		}
	}
	// use_128x128_superblock, enable_filter_intra, enable_intra_edge_filter
	if _, ok := r.readBits(3); !ok {
		return AV1SequenceConfig{}, false
	}
	if reducedStill == 0 {
		// enable_interintra_compound, enable_masked_compound,
		// enable_warped_motion, enable_dual_filter
		if _, ok := r.readBits(4); !ok {
			return AV1SequenceConfig{}, false
		}
		enableOrderHint, ok := r.readBit()
		if !ok {
			return AV1SequenceConfig{}, false
		}
		if enableOrderHint != 0 {
			if _, ok := r.readBits(2); !ok { // enable_jnt_comp, enable_ref_frame_mvs
				return AV1SequenceConfig{}, false
			}
		}
		chooseSCM, ok := r.readBit()
		if !ok {
			return AV1SequenceConfig{}, false
		}
		var forceSCM uint8 = 2 // SELECT_SCREEN_CONTENT_TOOLS
		if chooseSCM == 0 {
			forceSCM, ok = r.readBit()
			if !ok {
				return AV1SequenceConfig{}, false
			}
		}
		if forceSCM > 0 {
			chooseIntMV, ok := r.readBit()
			if !ok {
				return AV1SequenceConfig{}, false
			}
			if chooseIntMV == 0 {
				if _, ok := r.readBit(); !ok { // seq_force_integer_mv
					return AV1SequenceConfig{}, false
				}
			}
		}
		if enableOrderHint != 0 {
			if _, ok := r.readBits(3); !ok { // order_hint_bits_minus_1
				return AV1SequenceConfig{}, false
			}
		}
	}
	// enable_superres, enable_cdef, enable_restoration
	if _, ok := r.readBits(3); !ok {
		return AV1SequenceConfig{}, false
	}

	// color_config()
	highBitdepth, ok := r.readBit()
	if !ok {
		return AV1SequenceConfig{}, false
	}
	var twelveBit uint8
	if profile == 2 && highBitdepth != 0 {
		twelveBit, ok = r.readBit()
		if !ok {
			return AV1SequenceConfig{}, false
		}
	}
	var monochrome uint8
	if profile != 1 {
		monochrome, ok = r.readBit()
		if !ok {
			return AV1SequenceConfig{}, false
		}
	}
	colorDescPresent, ok := r.readBit()
	if !ok {
		return AV1SequenceConfig{}, false
	}
	cp, tc, mc := uint8(2), uint8(2), uint8(2) // CP/TC/MC_UNSPECIFIED
	if colorDescPresent != 0 {
		vCP, ok := r.readBits(8)
		if !ok {
			return AV1SequenceConfig{}, false
		}
		vTC, ok := r.readBits(8)
		if !ok {
			return AV1SequenceConfig{}, false
		}
		vMC, ok := r.readBits(8)
		if !ok {
			return AV1SequenceConfig{}, false
		}
		cp, tc, mc = uint8(vCP), uint8(vTC), uint8(vMC)
	}

	var colorRange uint8
	var subX, subY, chromaPos uint8
	if monochrome != 0 {
		colorRange, ok = r.readBit()
		if !ok {
			return AV1SequenceConfig{}, false
		}
		subX, subY, chromaPos = 1, 1, 0
	} else if cp == 1 && tc == 13 && mc == 0 {
		// sRGB (CP_BT_709, TC_SRGB, MC_IDENTITY)
		colorRange = 1
		subX, subY, chromaPos = 0, 0, 0
	} else {
		colorRange, ok = r.readBit()
		if !ok {
			return AV1SequenceConfig{}, false
		}
		switch profile {
		case 0:
			subX, subY = 1, 1
		case 1:
			subX, subY = 0, 0
		default:
			if twelveBit != 0 {
				subX, ok = r.readBit()
				if !ok {
					return AV1SequenceConfig{}, false
				}
				if subX != 0 {
					subY, ok = r.readBit()
					if !ok {
						return AV1SequenceConfig{}, false
					}
				}
			} else {
				subX, subY = 1, 0
			}
		}
		if subX == 1 && subY == 1 {
			vPos, ok := r.readBits(2)
			if !ok {
				return AV1SequenceConfig{}, false
			}
			chromaPos = uint8(vPos)
		}
	}

	cfg := AV1SequenceConfig{
		Profile:                 uint8(profile),
		LevelIdx0:               levelIdx0,
		Tier0:                   tier0,
		HighBitdepth:            highBitdepth != 0,
		TwelveBit:               twelveBit != 0,
		Monochrome:              monochrome != 0,
		SubsamplingX:            subX,
		SubsamplingY:            subY,
		ChromaSamplePos:         chromaPos,
		Width:                   width,
		Height:                  height,
		ColorPrimaries:          cp,
		TransferCharacteristics: tc,
		MatrixCoefficients:      mc,
		FullRange:               colorRange != 0,
	}

	// Build ISO BMFF av1C: 4-byte header + size-delimited OBU_SEQUENCE_HEADER.
	av1c := make([]byte, 4, 4+len(obu.payload)+8)
	av1c[0] = 0x81 // marker=1, version=1
	av1c[1] = (cfg.Profile << 5) | (cfg.LevelIdx0 & 0x1F)
	av1c[2] = (cfg.Tier0 << 7) |
		(boolToU8(cfg.HighBitdepth) << 6) |
		(boolToU8(cfg.TwelveBit) << 5) |
		(boolToU8(cfg.Monochrome) << 4) |
		((cfg.SubsamplingX & 1) << 3) |
		((cfg.SubsamplingY & 1) << 2) |
		(cfg.ChromaSamplePos & 0x03)
	av1c[3] = 0x00 // reserved=0, initial_presentation_delay_present=0
	av1c = appendSizeDelimitedOBU(av1c, obu)
	cfg.AV1C = av1c
	return cfg, true
}

// NormalizeAV1AccessUnitForVT returns an AV1-ISOBMFF-compatible OBU sample for
// VideoToolbox: every OBU carries obu_has_size_field=1 and temporal-delimiter,
// tile-list, and padding OBUs are stripped. On steady-state RTP streams from
// Pion's AV1Depacketizer (already size-delimited without TDs), this returns
// accessUnit directly with zero allocations.
func NormalizeAV1AccessUnitForVT(accessUnit []byte) (sample []byte, hasFrame bool) {
	if len(accessUnit) == 0 {
		return nil, false
	}
	needsRewrite := false
	valid := iterAV1OBUs(accessUnit, func(obu parsedAV1OBU) bool {
		switch obu.obuType {
		case av1OBUTemporalDelimiter, av1OBUTileList, av1OBUPadding:
			needsRewrite = true
			return true
		case av1OBUFrame, av1OBUFrameHeader, av1OBUTileGroup, av1OBURedundantFrameHeader:
			hasFrame = true
		}
		if !obu.hasSizeField {
			needsRewrite = true
		}
		return true
	})
	if !valid {
		return nil, false
	}
	if !needsRewrite {
		return accessUnit, hasFrame
	}
	out := make([]byte, 0, len(accessUnit)+8)
	iterAV1OBUs(accessUnit, func(obu parsedAV1OBU) bool {
		switch obu.obuType {
		case av1OBUTemporalDelimiter, av1OBUTileList, av1OBUPadding:
			return true
		}
		out = appendSizeDelimitedOBU(out, obu)
		return true
	})
	return out, hasFrame
}

package media

import (
	"fmt"
	"image"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	mftEnumFlagSyncMFT  uint32 = 0x00000001
	mftEnumFlagAsyncMFT uint32 = 0x00000002
	mftEnumFlagHardware uint32 = 0x00000004
	mftEnumFlagLocalMFT uint32 = 0x00000010
	mftEnumFlagSort     uint32 = 0x00000040

	// MFT_OUTPUT_STREAM_INFO_FLAGS (mftransform.h):
	// When either flag is set, passing pSample = NULL to ProcessOutput lets the
	// MFT allocate its own output samples (required for D3D11VA hardware MFTs to
	// return IMFDXGIBuffer GPU textures instead of writing CPU memory).
	mftOutputStreamProvidesSamples   uint32 = 0x00000100
	mftOutputStreamCanProvideSamples uint32 = 0x00000200

	d3d11CreateBgraSupport  uintptr = 0x0020
	d3d11CreateVideoSupport uintptr = 0x0800
)

// mftOutputStreamSelfAllocates reports whether the MFT can/must allocate its
// own ProcessOutput samples (MFT_OUTPUT_STREAM_PROVIDES_SAMPLES |
// MFT_OUTPUT_STREAM_CAN_PROVIDE_SAMPLES). Checking only 0x100 caused hardware
// D3D11VA decoders advertising 0x200 to receive caller-allocated CPU buffers
// instead of returning IMFDXGIBuffer GPU textures (0 fps).
func mftOutputStreamSelfAllocates(flags uint32) bool {
	return (flags & (mftOutputStreamProvidesSamples | mftOutputStreamCanProvideSamples)) != 0
}

type mftOutputStep struct {
	surface       DecodedSurface
	streamChanged bool
	more          bool
}

const (
	maxAsyncMFTStreamChangeRetries = 4
	maxAsyncMFTDrainSteps          = 16
)

// drainAsyncMFTUntilComplete repeatedly consumes METransformHaveOutput events
// after MFT_MESSAGE_COMMAND_DRAIN until METransformDrainComplete or timeout.
// waitDrain receives hasSurface so callers can allow a generous cold-GPU wait
// before the first frame arrives and a short follow-up wait afterward.
func drainAsyncMFTUntilComplete(
	waitDrain func(hasSurface bool) (ready bool, drainComplete bool, err error),
	drainOne func() ([]DecodedSurface, error),
) ([]DecodedSurface, error) {
	var out []DecodedSurface
	for step := 0; step < maxAsyncMFTDrainSteps; step++ {
		ready, done, err := waitDrain(len(out) > 0)
		if err != nil {
			releaseDecodedSurfacesList(out)
			return nil, err
		}
		if done || !ready {
			return out, nil
		}
		surfs, derr := drainOne()
		if derr != nil {
			releaseDecodedSurfacesList(out)
			return nil, derr
		}
		out = append(out, surfs...)
	}
	return out, nil
}

// drainAsyncMFTOutputStep consumes one async METransformHaveOutput token,
// handling MF_E_TRANSFORM_STREAM_CHANGE cleanly for both MFT variants:
//   - MFTs that expect an immediate follow-up ProcessOutput call after
//     SetOutputType without emitting a second METransformHaveOutput event;
//   - Strict async MFTs that emit a second METransformHaveOutput event (or
//     return NEED_MORE_INPUT / E_UNEXPECTED until that event arrives).
func drainAsyncMFTOutputStep(
	processOne func(allowBenignUnexpected bool) (mftOutputStep, error),
	tryConsumeHaveOutput func() (bool, error),
	waitHaveOutput func() (bool, error),
) ([]DecodedSurface, error) {
	var out []DecodedSurface
	step, err := processOne(false)
	if err != nil {
		return nil, err
	}
	if step.surface != nil {
		out = append(out, step.surface)
	}
	if !step.streamChanged {
		return out, nil
	}
	for retries := 0; retries < maxAsyncMFTStreamChangeRetries && step.streamChanged; retries++ {
		if tryConsumeHaveOutput != nil {
			ready, cerr := tryConsumeHaveOutput()
			if cerr != nil {
				releaseDecodedSurfacesList(out)
				return nil, cerr
			}
			if ready {
				step, err = processOne(false)
				if err != nil {
					releaseDecodedSurfacesList(out)
					return nil, err
				}
				if step.surface != nil {
					out = append(out, step.surface)
				}
				continue
			}
		}
		// Some hardware MFTs hold the decoded IDR frame ready right after
		// SetOutputType without firing a second METransformHaveOutput event.
		step, err = processOne(true)
		if err != nil {
			releaseDecodedSurfacesList(out)
			return nil, err
		}
		if step.surface != nil {
			out = append(out, step.surface)
			break
		}
		if step.streamChanged {
			continue
		}
		// Strict async MFT had no immediate sample (returned NEED_MORE_INPUT or
		// E_UNEXPECTED): wait briefly for a follow-up METransformHaveOutput.
		if waitHaveOutput != nil {
			ready, werr := waitHaveOutput()
			if werr != nil {
				releaseDecodedSurfacesList(out)
				return nil, werr
			}
			if ready {
				step, err = processOne(false)
				if err != nil {
					releaseDecodedSurfacesList(out)
					return nil, err
				}
				if step.surface != nil {
					out = append(out, step.surface)
				}
				if step.streamChanged {
					continue
				}
			}
		}
		break
	}
	return out, nil
}

func releaseDecodedSurfacesList(surfaces []DecodedSurface) {
	for _, s := range surfaces {
		if s != nil {
			s.Release()
		}
	}
}

type mfGUIDSpec struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

func (g mfGUIDSpec) String() string {
	return fmt.Sprintf(
		"%08x-%04x-%04x-%02x%02x-%02x%02x%02x%02x%02x%02x",
		g.Data1, g.Data2, g.Data3,
		g.Data4[0], g.Data4[1], g.Data4[2], g.Data4[3],
		g.Data4[4], g.Data4[5], g.Data4[6], g.Data4[7],
	)
}

var (
	// Windows SDK mfapi.h: MFT_CATEGORY_VIDEO_ENCODER {f79eac7d-e545-4387-bdee-d647d7bde42a}
	mftCategoryVideoEncoderSpec = mfGUIDSpec{Data1: 0xf79eac7d, Data2: 0xe545, Data3: 0x4387, Data4: [8]byte{0xbd, 0xee, 0xd6, 0x47, 0xd7, 0xbd, 0xe4, 0x2a}}
	// Windows SDK mfapi.h: MFT_CATEGORY_VIDEO_DECODER {d6c02d4b-6833-45b4-971a-05a4b04bab91}
	mftCategoryVideoDecoderSpec = mfGUIDSpec{Data1: 0xd6c02d4b, Data2: 0x6833, Data3: 0x45b4, Data4: [8]byte{0x97, 0x1a, 0x05, 0xa4, 0xb0, 0x4b, 0xab, 0x91}}
	// Windows SDK mfapi.h: MFT_TRANSFORM_CLSID_Attribute {6821c42b-65a4-4e82-99bc-9a88205ecd0c}
	mftTransformCLSIDAttrSpec = mfGUIDSpec{Data1: 0x6821c42b, Data2: 0x65a4, Data3: 0x4e82, Data4: [8]byte{0x99, 0xbc, 0x9a, 0x88, 0x20, 0x5e, 0xcd, 0x0c}}
	// Windows SDK codecapi.h: CODECAPI_AVEncCommonMaxBitRate {9651eae4-39b9-4ebf-85ef-d7f444ec7465}
	codecAPIMaxBitRateSpec = mfGUIDSpec{Data1: 0x9651eae4, Data2: 0x39b9, Data3: 0x4ebf, Data4: [8]byte{0x85, 0xef, 0xd7, 0xf4, 0x44, 0xec, 0x74, 0x65}}
	// Windows SDK codecapi.h: CODECAPI_AVLowLatencyMode {9c27891a-ed7a-40e1-88e8-b22727a024ee}
	codecAPILowLatencyModeSpec = mfGUIDSpec{Data1: 0x9c27891a, Data2: 0xed7a, Data3: 0x40e1, Data4: [8]byte{0x88, 0xe8, 0xb2, 0x27, 0x27, 0xa0, 0x24, 0xee}}
	// Windows SDK codecapi.h: CODECAPI_AVEncMPVDefaultBPictureCount {8d390aac-dc5c-4200-b57f-814d04babab2}
	codecAPIDefaultBPictureCountSpec = mfGUIDSpec{Data1: 0x8d390aac, Data2: 0xdc5c, Data3: 0x4200, Data4: [8]byte{0xb5, 0x7f, 0x81, 0x4d, 0x04, 0xba, 0xba, 0xb2}}
	// Windows SDK codecapi.h: CODECAPI_AVEncCommonQualityVsSpeed {98332df8-03cd-476b-89fa-3f9e442dec9f}
	codecAPIQualityVsSpeedSpec = mfGUIDSpec{Data1: 0x98332df8, Data2: 0x03cd, Data3: 0x476b, Data4: [8]byte{0x89, 0xfa, 0x3f, 0x9e, 0x44, 0x2d, 0xec, 0x9f}}
	// Windows SDK mfapi.h: MF_MT_MINIMUM_DISPLAY_APERTURE {d7388766-18fe-48c6-a177-ee894867c8c4}
	mfMTMinimumDisplayApertureSpec = mfGUIDSpec{Data1: 0xd7388766, Data2: 0x18fe, Data3: 0x48c6, Data4: [8]byte{0xa1, 0x77, 0xee, 0x89, 0x48, 0x67, 0xc8, 0xc4}}
	// Windows SDK mfapi.h: MF_MT_GEOMETRIC_APERTURE {66758743-7e5f-400d-980a-aa8596c85696}
	mfMTGeometricApertureSpec = mfGUIDSpec{Data1: 0x66758743, Data2: 0x7e5f, Data3: 0x400d, Data4: [8]byte{0x98, 0x0a, 0xaa, 0x85, 0x96, 0xc8, 0x56, 0x96}}
	// Windows SDK d3d11.h: IID_ID3D11Device {db6f6ddb-ac77-4e88-8253-819df9bbf140}
	iidID3D11DeviceSpec = mfGUIDSpec{Data1: 0xdb6f6ddb, Data2: 0xac77, Data3: 0x4e88, Data4: [8]byte{0x82, 0x53, 0x81, 0x9d, 0xf9, 0xbb, 0xf1, 0x40}}
)

const (
	// MF_E_DXGI_NEW_VIDEO_DEVICE / DXVA2_E_NEW_VIDEO_DEVICE (mferror.h / dxva2api.h).
	mfErrDXGINewVideoDevice uint32 = 0x80041001
)

// mfVideoArea mirrors MFVideoArea (16 bytes, mfobjects.h):
//
//	struct MFOffset { WORD fract; short value; };
//	struct MFVideoArea { MFOffset OffsetX; MFOffset OffsetY; SIZE Area; };
type mfVideoArea struct {
	OffsetXFract uint16
	OffsetXValue int16
	OffsetYFract uint16
	OffsetYValue int16
	AreaCX       int32
	AreaCY       int32
}

// resolveMFDisplayAperture determines the visible frame dimensions from Media
// Foundation output media-type metadata so hardware-aligned AV1/HEVC textures
// (e.g. 1920x1088 macroblock-aligned NV12 for a 1920x1080 stream) report and
// crop to their true 1920x1080 visible aperture instead of squashing 1088 rows
// into a 16:9 viewport or ping-ponging 1080 <-> 1088 against ControlVideoStatus.
func resolveMFDisplayAperture(minAperture, geoAperture *mfVideoArea, mfFrameW, mfFrameH, cfgW, cfgH, texW, texH int) (visW, visH int) {
	switch {
	case minAperture != nil && minAperture.AreaCX > 0 && minAperture.AreaCY > 0:
		visW, visH = int(minAperture.AreaCX), int(minAperture.AreaCY)
	case geoAperture != nil && geoAperture.AreaCX > 0 && geoAperture.AreaCY > 0:
		visW, visH = int(geoAperture.AreaCX), int(geoAperture.AreaCY)
	case mfFrameW > 0 && mfFrameH > 0:
		visW, visH = mfFrameW, mfFrameH
		// Some AV1/HEVC MFTs omit both aperture attributes and report macroblock-
		// or CTU/superblock-padded MF_MT_FRAME_SIZE (e.g. 1920x1088, 2560x1472,
		// 1280x768, 1408x768). Fall back to configured dimensions when the delta
		// is pure 16/32/64-pixel codec alignment padding (< 64 px).
		if cfgW > 0 && cfgH > 0 && cfgW <= visW && cfgH <= visH &&
			(visW != cfgW || visH != cfgH) &&
			(visW == cfgW || (visW-cfgW < 64 && visW%16 == 0)) &&
			(visH == cfgH || (visH-cfgH < 64 && visH%16 == 0)) {
			visW, visH = cfgW, cfgH
		}
	case cfgW > 0 && cfgH > 0 &&
		(texW <= 0 || (cfgW <= texW && (texW == cfgW || (texW-cfgW < 64 && texW%16 == 0)))) &&
		(texH <= 0 || (cfgH <= texH && (texH == cfgH || (texH-cfgH < 64 && texH%16 == 0)))):
		visW, visH = cfgW, cfgH
	default:
		visW, visH = texW, texH
	}
	if texW > 0 && visW > texW {
		visW = texW
	}
	if texH > 0 && visH > texH {
		visH = texH
	}
	if visW <= 0 {
		visW = texW
	}
	if visH <= 0 {
		visH = texH
	}
	return visW, visH
}

// copyNV12VisibleFromMapped extracts the visible (visW x visH) Y and UV planes
// from a mapped NV12 staging texture whose GPU height is texH (e.g. texH=1088,
// visH=1080). Critically:
//   - the NV12 UV plane begins at byte offset texH*pitch (NOT visH*pitch);
//   - each UV row holds interleaved (Cb, Cr) pairs, so its visible byte width is
//     visUVStride = 2*((visW+1)/2), keeping even stride even for odd visW.
func copyNV12VisibleFromMapped(dstY, dstUV, src []byte, pitch, texH, visW, visH int) bool {
	visUVStride := 2 * ((visW + 1) / 2)
	if visW <= 0 || visH <= 0 || texH < visH || pitch < visW || pitch < visUVStride {
		return false
	}
	visUVH := (visH + 1) / 2
	texUVH := (texH + 1) / 2
	if len(dstY) < visW*visH || len(dstUV) < visUVStride*visUVH {
		return false
	}
	if len(src) < pitch*(texH+visUVH) || texUVH < visUVH {
		return false
	}
	for y := 0; y < visH; y++ {
		copy(dstY[y*visW:(y+1)*visW], src[y*pitch:y*pitch+visW])
	}
	for y := 0; y < visUVH; y++ {
		off := (texH + y) * pitch
		copy(dstUV[y*visUVStride:(y+1)*visUVStride], src[off:off+visUVStride])
	}
	return true
}

// d3d11DecodedTextureBindFlagsOrder returns the ordered D3D11 BindFlags to try
// when allocating a standalone ArraySize=1 decoded frame texture for
// CopySubresourceRegion + CreateVideoProcessorInputView.
//
// ID3D11VideoDevice::CreateVideoProcessorInputView requires the texture to be
// created with D3D11_BIND_RENDER_TARGET (Microsoft D3D11 docs); SHADER_RESOURCE
// is optional and DXGI_FORMAT_AYUV rejects it on most drivers. Try
// RENDER_TARGET first, then RENDER_TARGET|SHADER_RESOURCE for callers that also
// sample the texture, and only fall back to 0 when a driver refuses a
// render-target NV12/AYUV texture (CopySubresourceRegion still works, but the
// VideoProcessor input view may then be rejected).
func d3d11DecodedTextureBindFlagsOrder(dxgiFormat uint32) []uint32 {
	const (
		dxgiFmtAYUV uint32 = 100
		dxgiFmtNV12 uint32 = 103
		bindShader  uint32 = 0x8
		bindRT      uint32 = 0x20
	)
	switch dxgiFormat {
	case dxgiFmtAYUV:
		return []uint32{bindRT, 0}
	case dxgiFmtNV12:
		// Try RENDER_TARGET|SHADER_RESOURCE first so windowsPresenter's 3D
		// Catmull-Rom + CAS shader can bind R8_UNORM + R8G8_UNORM SRVs directly
		// with zero extra VRAM copy while remaining VideoProcessor-compatible;
		// fall back to RENDER_TARGET alone on drivers that reject NV12 SRVs.
		return []uint32{bindRT | bindShader, bindRT, 0}
	default:
		return []uint32{bindRT | bindShader, bindRT, 0}
	}
}

// d3d11VADecoderEnumFlags returns the MFTEnumEx flags required to discover all
// Windows D3D11VA hardware decoders: built-in sync DXVA MFTs, async vendor HW
// MFTs, and Store-packaged local MFTs (e.g., HEVC Video Extensions).
func d3d11VADecoderEnumFlags() uint32 {
	return mftEnumFlagSyncMFT | mftEnumFlagAsyncMFT | mftEnumFlagHardware | mftEnumFlagLocalMFT | mftEnumFlagSort
}

// d3d11VADecoderUseOutputPrefilter reports whether MFTEnumEx should pre-filter
// by output subtype. For 4:4:4 (AYUV), many HEVC MFTs only advertise NV12 in
// registry metadata and expose AYUV dynamically after SetInputType, so 4:4:4
// omits the MFTEnumEx output filter and verifies AYUV in selectOutputType.
func d3d11VADecoderUseOutputPrefilter(chroma444 bool) bool {
	return !chroma444
}

// d3d11DeviceCreateFlagsOrder returns the ordered D3D11CreateDevice flag sets
// to try: prefer BGRA+VIDEO_SUPPORT for D3D11VA hardware decode, falling back
// to BGRA_SUPPORT alone for drivers/WARP adapters that reject VIDEO_SUPPORT.
func d3d11DeviceCreateFlagsOrder() []uintptr {
	return []uintptr{
		d3d11CreateBgraSupport | d3d11CreateVideoSupport,
		d3d11CreateBgraSupport,
	}
}

// tryMFTCandidates tries every candidate index [0..count) in order and returns
// the first successful result, or an aggregated ErrNativeUnavailable error
// listing every candidate's failure reason.
func tryMFTCandidates[T any](count int, attempt func(idx int) (T, error)) (T, error) {
	var zero T
	if count <= 0 {
		return zero, fmt.Errorf("%w: no MFT candidates enumerated", ErrNativeUnavailable)
	}
	var errs []string
	for i := 0; i < count; i++ {
		res, err := attempt(i)
		if err == nil {
			return res, nil
		}
		errs = append(errs, fmt.Sprintf("mft[%d]: %v", i, err))
	}
	return zero, fmt.Errorf("%w: all %d MFT candidate(s) failed (%s)", ErrNativeUnavailable, count, strings.Join(errs, "; "))
}

// tryMFTCandidatesPreferred tries all preferred candidates first (in original
// order) and falls through to non-preferred candidates if every preferred
// candidate fails.
func tryMFTCandidatesPreferred[T any](count int, isPreferred func(idx int) bool, attempt func(idx int) (T, error)) (T, error) {
	return tryMFTCandidatesLazyPreferred(
		count,
		func(idx int) (int, bool, error) {
			return idx, isPreferred == nil || isPreferred(idx), nil
		},
		func(_ int, cand int) (T, error) {
			return attempt(cand)
		},
		nil,
	)
}

// tryMFTCandidatesLazyPreferred activates at most one candidate at a time:
// Pass 1 probes candidates sequentially; preferred candidates are attempted
// immediately (short-circuiting on the first winner without activating later
// candidates), while non-preferred candidates are released and deferred.
// Pass 2 re-activates deferred candidates only if all preferred candidates fail.
func tryMFTCandidatesLazyPreferred[C any, T any](
	count int,
	activate func(idx int) (cand C, preferred bool, err error),
	attempt func(idx int, cand C) (T, error),
	release func(idx int, cand C),
) (T, error) {
	var zero T
	if count <= 0 {
		return zero, fmt.Errorf("%w: no MFT candidates enumerated", ErrNativeUnavailable)
	}
	var deferred []int
	var errs []string
	for i := 0; i < count; i++ {
		cand, preferred, aerr := activate(i)
		if aerr != nil {
			errs = append(errs, fmt.Sprintf("mft[%d]: %v", i, aerr))
			continue
		}
		if !preferred {
			if release != nil {
				release(i, cand)
			}
			deferred = append(deferred, i)
			continue
		}
		res, err := attempt(i, cand)
		if err == nil {
			return res, nil
		}
		if release != nil {
			release(i, cand)
		}
		errs = append(errs, fmt.Sprintf("mft[%d]: %v", i, err))
	}
	for _, idx := range deferred {
		cand, _, aerr := activate(idx)
		if aerr != nil {
			errs = append(errs, fmt.Sprintf("mft[%d]: %v", idx, aerr))
			continue
		}
		res, err := attempt(idx, cand)
		if err == nil {
			return res, nil
		}
		if release != nil {
			release(idx, cand)
		}
		errs = append(errs, fmt.Sprintf("mft[%d]: %v", idx, err))
	}
	return zero, fmt.Errorf("%w: all %d MFT candidate(s) failed (%s)", ErrNativeUnavailable, count, strings.Join(errs, "; "))
}

// copyNV12ToStaging copies planar NV12 Y and UV planes into a D3D11_USAGE_STAGING
// mapped buffer respecting mapped.RowPitch (Y rows at row*pitch, UV rows at (h+row)*pitch).
func copyNV12ToStaging(dst []byte, pitch, w, h int, yPlane []byte, yStride int, uvPlane []byte, uvStride int) error {
	if w <= 0 || h <= 0 {
		return fmt.Errorf("invalid NV12 dimensions %dx%d", w, h)
	}
	if pitch < w {
		return fmt.Errorf("NV12 staging RowPitch %d < width %d", pitch, w)
	}
	if yStride < w || uvStride < w {
		return fmt.Errorf("NV12 source strides (%d, %d) < width %d", yStride, uvStride, w)
	}
	uvH := (h + 1) / 2
	needDst := pitch * (h + uvH)
	if len(dst) < needDst {
		return fmt.Errorf("NV12 staging buffer too small (%d < %d)", len(dst), needDst)
	}
	if len(yPlane) < (h-1)*yStride+w {
		return fmt.Errorf("NV12 Y plane truncated")
	}
	if uvH > 0 && len(uvPlane) < (uvH-1)*uvStride+w {
		return fmt.Errorf("NV12 UV plane truncated")
	}
	for row := 0; row < h; row++ {
		copy(dst[row*pitch:row*pitch+w], yPlane[row*yStride:row*yStride+w])
	}
	for row := 0; row < uvH; row++ {
		off := (h + row) * pitch
		copy(dst[off:off+w], uvPlane[row*uvStride:row*uvStride+w])
	}
	return nil
}

// mfDXGISurfaceBufferLength computes the fallback contiguous byte length to
// pass to IMFMediaBuffer::SetCurrentLength when IMF2DBuffer::GetContiguousLength
// is unavailable on a DXGI surface buffer.
func mfDXGISurfaceBufferLength(w, h int, format PixelFormat, chroma444 bool) uint32 {
	if w <= 0 || h <= 0 {
		return 0
	}
	switch format {
	case PixelFormatNV12:
		uvH := (h + 1) / 2
		return uint32(w * (h + uvH))
	case PixelFormatAYUV, PixelFormatBGRA, PixelFormatRGBA:
		return uint32(w * h * 4)
	default:
		if chroma444 {
			return uint32(w * h * 4)
		}
		uvH := (h + 1) / 2
		return uint32(w * (h + uvH))
	}
}

type mftQueuedPacket struct {
	data       []byte
	pts        time.Duration
	isKeyframe bool
}

// mftOutputQueue preserves drained MFT encoded packets in strict FIFO order so
// early outputs (especially frame-0 IDR with VPS/SPS/PPS) are never dropped or
// overwritten when additional outputs arrive during the same Encode call.
type mftOutputQueue struct {
	items []mftQueuedPacket
}

func (q *mftOutputQueue) Push(data []byte, pts time.Duration, isKey bool) {
	if len(data) == 0 {
		return
	}
	q.items = append(q.items, mftQueuedPacket{
		data:       data,
		pts:        pts,
		isKeyframe: isKey,
	})
}

func (q *mftOutputQueue) Pop() (mftQueuedPacket, bool) {
	if len(q.items) == 0 {
		return mftQueuedPacket{}, false
	}
	p := q.items[0]
	q.items[0] = mftQueuedPacket{}
	q.items = q.items[1:]
	if len(q.items) == 0 {
		q.items = q.items[:0]
	}
	return p, true
}

func (q *mftOutputQueue) Len() int {
	return len(q.items)
}

func (q *mftOutputQueue) Reset() {
	clear(q.items)
	q.items = q.items[:0]
}

// classifyD3D11AcquireFrame decides whether an AcquireNextFrame result should
// CopyResource into the persistent bgraTex and whether a frame should be blitted.
//   - Before the first real desktop present (!hasFrame): ignore pre-present /
//     mouse-only acquires (LastPresentTime == 0 && AccumulatedFrames == 0) so
//     bgraTex is never primed with zeroed BGRA(0,0,0,0) -> pure black NV12.
//   - After the first real frame (hasFrame): only CopyResource when
//     LastPresentTime != 0 so cursor-only updates never overwrite bgraTex.
func classifyD3D11AcquireFrame(hasFrame bool, lastPresentTime int64, accumulatedFrames uint32, hideCursor, pointerChanged bool) (shouldCopyDesktop bool, shouldEmit bool) {
	if !hasFrame {
		if lastPresentTime == 0 && accumulatedFrames == 0 {
			return false, false
		}
		return true, true
	}
	if lastPresentTime != 0 {
		return true, true
	}
	return false, !hideCursor && pointerChanged
}

// matchD3D11OutputIndex selects the DXGI output matching target bounds
// (DesktopCoordinates), falling back to origin match, displayIndex, or 0.
func matchD3D11OutputIndex(candidates []image.Rectangle, target image.Rectangle, displayIndex int) int {
	if len(candidates) == 0 {
		return -1
	}
	if !target.Empty() {
		for i, c := range candidates {
			if c == target {
				return i
			}
		}
		for i, c := range candidates {
			if c.Min == target.Min {
				return i
			}
		}
	}
	if displayIndex >= 0 && displayIndex < len(candidates) {
		return displayIndex
	}
	return 0
}

func scaleD3D11CursorDestRect(px, py, cw, ch, srcW, srcH, dstW, dstH int) (left, top, right, bottom int32) {
	if srcW <= 0 || srcH <= 0 || dstW <= 0 || dstH <= 0 || (srcW == dstW && srcH == dstH) {
		return int32(px), int32(py), int32(px + cw), int32(py + ch)
	}
	l := px * dstW / srcW
	t := py * dstH / srcH
	sw := max(1, (cw*dstW+srcW/2)/srcW)
	sh := max(1, (ch*dstH+srcH/2)/srcH)
	return int32(l), int32(t), int32(l + sw), int32(t + sh)
}

// clipD3D11CursorRects scales and clips cursor stream source/destination rects
// strictly into [0, cw]x[0, ch] and [0, dstW]x[0, dstH]. Unclamped negative or
// out-of-bounds cursor DestRects (e.g. lock-screen parked or edge cursors) cause
// ID3D11VideoContext::VideoProcessorBlt to fail with E_INVALIDARG (0x80070057).
// When alignEven is true (NV12 4:2:0 output), DestRect edges are aligned to even
// coordinates within [0, dstW&^1]x[0, dstH&^1].
func clipD3D11CursorRects(px, py, cw, ch, srcW, srcH, dstW, dstH int, alignEven bool) (srcL, srcT, srcR, srcB, dstL, dstT, dstR, dstB int32, visible bool) {
	if cw <= 0 || ch <= 0 || srcW <= 0 || srcH <= 0 || dstW <= 0 || dstH <= 0 {
		return 0, 0, 0, 0, 0, 0, 0, 0, false
	}
	rawL32, rawT32, rawR32, rawB32 := scaleD3D11CursorDestRect(px, py, cw, ch, srcW, srcH, dstW, dstH)
	rawL, rawT, rawR, rawB := int(rawL32), int(rawT32), int(rawR32), int(rawB32)
	rawW, rawH := rawR-rawL, rawB-rawT
	if rawW <= 0 || rawH <= 0 {
		return 0, 0, 0, 0, 0, 0, 0, 0, false
	}

	maxW, maxH := dstW, dstH
	if alignEven {
		maxW = dstW &^ 1
		maxH = dstH &^ 1
		if maxW < 2 || maxH < 2 {
			return 0, 0, 0, 0, 0, 0, 0, 0, false
		}
	}

	dl := max(0, rawL)
	dt := max(0, rawT)
	dr := min(maxW, rawR)
	db := min(maxH, rawB)
	if dl >= dr || dt >= db {
		return 0, 0, 0, 0, 0, 0, 0, 0, false
	}

	sl := (dl - rawL) * cw / rawW
	sr := cw - (rawR-dr)*cw/rawW
	st := (dt - rawT) * ch / rawH
	sb := ch - (rawB-db)*ch/rawH

	sl = min(max(0, sl), cw-1)
	sr = min(cw, max(sl+1, sr))
	st = min(max(0, st), ch-1)
	sb = min(ch, max(st+1, sb))

	if alignEven {
		dl = dl &^ 1
		dt = dt &^ 1
		dr = min(maxW, (dr+1)&^1)
		db = min(maxH, (db+1)&^1)
		if dr <= dl {
			if dl >= 2 {
				dl -= 2
			} else {
				dr = min(maxW, dl+2)
			}
		}
		if db <= dt {
			if dt >= 2 {
				dt -= 2
			} else {
				db = min(maxH, dt+2)
			}
		}
		if dl < 0 || dt < 0 || dr > maxW || db > maxH || dl >= dr || dt >= db {
			return 0, 0, 0, 0, 0, 0, 0, 0, false
		}
	}

	return int32(sl), int32(st), int32(sr), int32(sb), int32(dl), int32(dt), int32(dr), int32(db), true
}

func scaleD3D11DirtyRects(rects []DirtyRect, srcW, srcH, dstW, dstH int) []DirtyRect {
	if len(rects) == 0 || srcW <= 0 || srcH <= 0 || dstW <= 0 || dstH <= 0 || (srcW == dstW && srcH == dstH) {
		return rects
	}
	out := make([]DirtyRect, 0, len(rects))
	for _, r := range rects {
		x0 := int(r.X) * dstW / srcW
		y0 := int(r.Y) * dstH / srcH
		x1 := (int(r.X+r.Width)*dstW + srcW - 1) / srcW
		y1 := (int(r.Y+r.Height)*dstH + srcH - 1) / srcH
		if x0 < 0 {
			x0 = 0
		}
		if y0 < 0 {
			y0 = 0
		}
		if x1 > dstW {
			x1 = dstW
		}
		if y1 > dstH {
			y1 = dstH
		}
		if x1 > x0 && y1 > y0 {
			out = append(out, DirtyRect{
				X:      int32(x0),
				Y:      int32(y0),
				Width:  int32(x1 - x0),
				Height: int32(y1 - y0),
			})
		}
	}
	return out
}

// isBGRAPitchedFrameMostlyBlack samples a uniform 16x16 grid across a pitched
// BGRA buffer (matching capture.IsBGRAFrameMostlyBlack, allowing 1 non-black
// sample for a cursor hit).
func isBGRAPitchedFrameMostlyBlack(buf []byte, pitch, width, height int) bool {
	if width <= 0 || height <= 0 || pitch < width*4 {
		return false
	}
	if len(buf) < (height-1)*pitch+width*4 {
		return false
	}
	const grid = 16
	samples := 0
	black := 0
	for gy := 0; gy < grid; gy++ {
		y := (gy*height + height/2) / grid
		if y >= height {
			y = height - 1
		}
		rowOff := y * pitch
		for gx := 0; gx < grid; gx++ {
			x := (gx*width + width/2) / grid
			if x >= width {
				x = width - 1
			}
			off := rowOff + x*4
			if buf[off] <= 8 && buf[off+1] <= 8 && buf[off+2] <= 8 {
				black++
			}
			samples++
		}
	}
	return samples > 0 && black >= samples-1
}

// IsSurfaceMostlyBlack samples a CPU-backed FrameSurface (BGRA, NV12, or AYUV)
// on a uniform 16x16 grid and reports whether the frame is near pure black.
func IsSurfaceMostlyBlack(surf FrameSurface) (bool, bool) {
	if surf == nil {
		return false, false
	}
	planes, strides, ok := surf.CPUPlanes()
	if !ok || len(planes) == 0 || len(strides) == 0 {
		return false, false
	}
	w, h := surf.Size()
	if w <= 0 || h <= 0 {
		return false, false
	}
	switch surf.Format() {
	case PixelFormatBGRA, PixelFormatRGBA:
		return isBGRAPitchedFrameMostlyBlack(planes[0], strides[0], w, h), true
	case PixelFormatNV12:
		pitch := strides[0]
		if pitch < w || len(planes[0]) < (h-1)*pitch+w {
			return false, false
		}
		const grid = 16
		samples := 0
		black := 0
		for gy := 0; gy < grid; gy++ {
			y := (gy*h + h/2) / grid
			if y >= h {
				y = h - 1
			}
			rowOff := y * pitch
			for gx := 0; gx < grid; gx++ {
				x := (gx*w + w/2) / grid
				if x >= w {
					x = w - 1
				}
				if planes[0][rowOff+x] <= 20 {
					black++
				}
				samples++
			}
		}
		return samples > 0 && black >= samples-1, true
	case PixelFormatAYUV:
		pitch := strides[0]
		if pitch < w*4 || len(planes[0]) < (h-1)*pitch+w*4 {
			return false, false
		}
		const grid = 16
		samples := 0
		black := 0
		for gy := 0; gy < grid; gy++ {
			y := (gy*h + h/2) / grid
			if y >= h {
				y = h - 1
			}
			rowOff := y * pitch
			for gx := 0; gx < grid; gx++ {
				x := (gx*w + w/2) / grid
				if x >= w {
					x = w - 1
				}
				// AYUV byte layout: [V, U, Y, A]
				if planes[0][rowOff+x*4+2] <= 20 {
					black++
				}
				samples++
			}
		}
		return samples > 0 && black >= samples-1, true
	default:
		return false, false
	}
}

const (
	mfAsyncPollYieldSpins       = 8
	mfAsyncPollSleep            = 500 * time.Microsecond
	mfAsyncNeedInputOutputGrace = time.Millisecond
	mfAsyncPendingNeedInputWait = 6 * time.Millisecond
	d3d11DecodedPoolSize        = 8

	dxgiVendorIDNVIDIA    uint32 = 0x10DE
	dxgiAdapterFlagSoft   uint32 = 2 // DXGI_ADAPTER_FLAG_SOFTWARE
	nvencBufFmtNV12Policy uint32 = 0x00000001
	nvencBufFmtARGBPolicy uint32 = 0x01000000
	nvencBufFmtAYUVPolicy uint32 = 0x04000000
)

type dxgiAdapterInfo struct {
	VendorID             uint32
	DedicatedVideoMemory uint64
	Flags                uint32
}

// selectNVENCDXGIAdapterIndex chooses the best hardware NVIDIA DXGI adapter on
// multi-GPU / Optimus systems (e.g. Intel/AMD iGPU on Adapter 0 + NVIDIA RTX
// dGPU on Adapter 1), ignoring software adapters and preferring the highest
// dedicated VRAM when multiple NVIDIA GPUs exist.
func selectNVENCDXGIAdapterIndex(adapters []dxgiAdapterInfo) int {
	bestIdx := -1
	var bestVRAM uint64
	for i, a := range adapters {
		if a.Flags&dxgiAdapterFlagSoft != 0 {
			continue
		}
		if a.VendorID != dxgiVendorIDNVIDIA {
			continue
		}
		if bestIdx < 0 || a.DedicatedVideoMemory > bestVRAM {
			bestIdx = i
			bestVRAM = a.DedicatedVideoMemory
		}
	}
	return bestIdx
}

// nvencBufferFormatCandidates returns the ordered NVENC DirectX input buffer
// formats to try during session initialization. For 4:4:4 it tries AYUV first
// (matching D3D11CaptureStream's VideoProcessorBlt output) and falls back to
// ARGB (BGRA8) when a GPU/driver only advertises RGB 4:4:4 input.
func nvencBufferFormatCandidates(chroma444 bool) []uint32 {
	return nvencBufferFormatCandidatesForSession(chroma444, false)
}

// nvencBufferFormatCandidatesForSession chooses NVENC buffer format order:
// when preferBGRA is true on 4:4:4 (cross-adapter Optimus CPU upload from DXGI),
// try ARGB (DXGI_FORMAT_B8G8R8A8_UNORM) first so NVENC performs RGB->YUV444
// in hardware with zero CPU color conversion.
func nvencBufferFormatCandidatesForSession(chroma444, preferBGRA bool) []uint32 {
	if !chroma444 {
		return []uint32{nvencBufFmtNV12Policy}
	}
	if preferBGRA {
		return []uint32{nvencBufFmtARGBPolicy, nvencBufFmtAYUVPolicy}
	}
	return []uint32{nvencBufFmtAYUVPolicy, nvencBufFmtARGBPolicy}
}

// nvencRegisterBufferFormat validates that an incoming FrameSurface format is
// compatible with the NVENC session's initialized BufferFormat.
func nvencRegisterBufferFormat(sessionBufFmt uint32, pf PixelFormat) (uint32, bool) {
	switch sessionBufFmt {
	case nvencBufFmtARGBPolicy:
		if pf == PixelFormatBGRA {
			return nvencBufFmtARGBPolicy, true
		}
	case nvencBufFmtAYUVPolicy:
		if pf == PixelFormatAYUV {
			return nvencBufFmtAYUVPolicy, true
		}
	case nvencBufFmtNV12Policy:
		if pf == PixelFormatNV12 {
			return nvencBufFmtNV12Policy, true
		}
	}
	return 0, false
}

// nvencPreferredCPUFormat maps an initialized NVENC BufferFormat to the CPU
// PixelFormat expected on fallback upload paths.
func nvencPreferredCPUFormat(sessionBufFmt uint32) PixelFormat {
	switch sessionBufFmt {
	case nvencBufFmtARGBPolicy:
		return PixelFormatBGRA
	case nvencBufFmtAYUVPolicy:
		return PixelFormatAYUV
	default:
		return PixelFormatNV12
	}
}

// mfAsyncPollBackoff returns the sleep interval for polling an async Media
// Foundation MFT. It yields briefly first so sub-millisecond hardware decode
// completions return immediately without waiting on an OS timer tick, then
// sleeps 500us (paired with timeBeginPeriod(1) on Windows) to avoid busy spin.
func mfAsyncPollBackoff(iter int) time.Duration {
	if iter < mfAsyncPollYieldSpins {
		return 0
	}
	return mfAsyncPollSleep
}

// d3d11VideoProcessorFPS normalizes the target stream FPS for
// D3D11_VIDEO_PROCESSOR_CONTENT_DESC instead of hardcoding 60fps.
func d3d11VideoProcessorFPS(fps int) uint32 {
	if fps <= 0 {
		return 60
	}
	if fps > 240 {
		return 240
	}
	return uint32(fps)
}

// isTransientD3D11CaptureHRESULT reports whether a DXGI DuplicateOutput or
// AcquireNextFrame HRESULT represents a transient lock-screen, secure-desktop,
// or powered-off display state (ErrScreenLocked) rather than permanent hardware
// unavailability.
func isTransientD3D11CaptureHRESULT(op string, hr uint32) bool {
	switch hr {
	case 0x80070005, // E_ACCESSDENIED (Winlogon / secure desktop)
		0x887A0022, // DXGI_ERROR_NOT_CURRENTLY_AVAILABLE (display off / unavailable)
		0x887A0026, // DXGI_ERROR_ACCESS_LOST (desktop switch)
		0x887A0028: // DXGI_ERROR_SESSION_DISCONNECTED
		return true
	case 0x887A0001: // DXGI_ERROR_INVALID_CALL during desktop switch before ACCESS_LOST
		return op == "AcquireNextFrame"
	default:
		return false
	}
}

type decodedPoolSlot[T any] struct {
	item  T
	inUse atomic.Bool
}

// decodedSlotPool manages a fixed-size ring of reusable GPU textures (or test
// resources) keyed by dimensions and format. Callers retain their own reference
// while a slot is checked out so Clear/Close is safe even with surfaces in flight.
type decodedSlotPool[T any] struct {
	slots []decodedPoolSlot[T]
	w     uint32
	h     uint32
	fmt   uint32
	next  int
}

func (p *decodedSlotPool[T]) ensure(w, h, fmt uint32, size int, alloc func() (T, error), release func(T)) error {
	if size <= 0 || w == 0 || h == 0 {
		return nil
	}
	if len(p.slots) == size && p.w == w && p.h == h && p.fmt == fmt {
		return nil
	}
	p.clear(release)
	slots := make([]decodedPoolSlot[T], size)
	for i := range slots {
		item, err := alloc()
		if err != nil {
			for j := 0; j < i; j++ {
				if release != nil {
					release(slots[j].item)
				}
			}
			return err
		}
		slots[i].item = item
	}
	p.slots = slots
	p.w = w
	p.h = h
	p.fmt = fmt
	p.next = 0
	return nil
}

func (p *decodedSlotPool[T]) acquire() (T, func(), bool) {
	var zero T
	n := len(p.slots)
	if n == 0 {
		return zero, nil, false
	}
	for i := 0; i < n; i++ {
		idx := (p.next + i) % n
		slot := &p.slots[idx]
		if slot.inUse.CompareAndSwap(false, true) {
			p.next = (idx + 1) % n
			return slot.item, func() { slot.inUse.Store(false) }, true
		}
	}
	return zero, nil, false
}

func (p *decodedSlotPool[T]) clear(release func(T)) {
	for i := range p.slots {
		if release != nil {
			release(p.slots[i].item)
		}
	}
	p.slots = nil
	p.w = 0
	p.h = 0
	p.fmt = 0
	p.next = 0
}

// mfDecoderCLSIDPolicy tracks smoke-verified preferred MFT CLSIDs and
// smoke-failed rejected MFT CLSIDs per (codec, chroma444) so probe fallback
// across multi-MFT Windows 11 machines remembers which hardware MFT works and
// live NewVideoDecoder skips broken MFTs without activating them.
type mfDecoderCLSIDPolicy struct {
	mu               sync.Mutex
	preferred        map[probeKey]string
	preferUnfiltered map[probeKey]bool
	rejected         map[probeKey]map[string]bool
}

func newMFDecoderCLSIDPolicy() *mfDecoderCLSIDPolicy {
	return &mfDecoderCLSIDPolicy{
		preferred:        make(map[probeKey]string),
		preferUnfiltered: make(map[probeKey]bool),
		rejected:         make(map[probeKey]map[string]bool),
	}
}

var d3d11VADecoderCLSIDPolicy = newMFDecoderCLSIDPolicy()

func normalizeMFTCLSID(clsid string) string {
	return strings.ToLower(strings.TrimSpace(clsid))
}

func (p *mfDecoderCLSIDPolicy) recordPreferred(codec Codec, chroma444 bool, clsid string) {
	p.recordPreferredPass(codec, chroma444, clsid, false)
}

func (p *mfDecoderCLSIDPolicy) recordPreferredPass(codec Codec, chroma444 bool, clsid string, unfiltered bool) {
	if p == nil {
		return
	}
	id := normalizeMFTCLSID(clsid)
	if id == "" {
		return
	}
	key := probeKey{codec: codec, chroma444: chroma444}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.preferred == nil {
		p.preferred = make(map[probeKey]string)
	}
	if p.preferUnfiltered == nil {
		p.preferUnfiltered = make(map[probeKey]bool)
	}
	p.preferred[key] = id
	p.preferUnfiltered[key] = unfiltered
	if rej := p.rejected[key]; rej != nil {
		delete(rej, id)
	}
}

func (p *mfDecoderCLSIDPolicy) recordRejected(codec Codec, chroma444 bool, clsid string) {
	if p == nil {
		return
	}
	id := normalizeMFTCLSID(clsid)
	if id == "" {
		return
	}
	key := probeKey{codec: codec, chroma444: chroma444}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.rejected == nil {
		p.rejected = make(map[probeKey]map[string]bool)
	}
	if p.rejected[key] == nil {
		p.rejected[key] = make(map[string]bool)
	}
	p.rejected[key][id] = true
	if p.preferred[key] == id {
		delete(p.preferred, key)
		delete(p.preferUnfiltered, key)
	}
}

func (p *mfDecoderCLSIDPolicy) preferredCLSID(codec Codec, chroma444 bool) string {
	if p == nil {
		return ""
	}
	key := probeKey{codec: codec, chroma444: chroma444}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.preferred[key]
}

func (p *mfDecoderCLSIDPolicy) shouldPreferUnfiltered(codec Codec, chroma444 bool) bool {
	if p == nil {
		return false
	}
	key := probeKey{codec: codec, chroma444: chroma444}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.preferUnfiltered[key] && p.preferred[key] != ""
}

func (p *mfDecoderCLSIDPolicy) isRejected(codec Codec, chroma444 bool, clsid string) bool {
	if p == nil {
		return false
	}
	id := normalizeMFTCLSID(clsid)
	if id == "" {
		return false
	}
	key := probeKey{codec: codec, chroma444: chroma444}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.rejected[key][id]
}

// orderCandidateIndices partitions enumerated candidate indices using cached
// CLSID policy: smoke-rejected CLSIDs are placed in skipped (never activated),
// the smoke-verified preferred CLSID is placed first in order, and remaining
// candidates preserve original enumeration order. Empty CLSIDs are never
// matched or skipped.
func (p *mfDecoderCLSIDPolicy) orderCandidateIndices(codec Codec, chroma444 bool, clsids []string) (order []int, skipped []int) {
	if len(clsids) == 0 {
		return nil, nil
	}
	var pref string
	var rej map[string]bool
	if p != nil {
		key := probeKey{codec: codec, chroma444: chroma444}
		p.mu.Lock()
		pref = p.preferred[key]
		if len(p.rejected[key]) > 0 {
			rej = make(map[string]bool, len(p.rejected[key]))
			for k, v := range p.rejected[key] {
				if v {
					rej[k] = true
				}
			}
		}
		p.mu.Unlock()
	}
	var prefIdxs []int
	var otherIdxs []int
	for i, raw := range clsids {
		id := normalizeMFTCLSID(raw)
		if id != "" && rej[id] {
			skipped = append(skipped, i)
			continue
		}
		if id != "" && pref != "" && id == pref {
			prefIdxs = append(prefIdxs, i)
			continue
		}
		otherIdxs = append(otherIdxs, i)
	}
	order = make([]int, 0, len(prefIdxs)+len(otherIdxs))
	order = append(order, prefIdxs...)
	order = append(order, otherIdxs...)
	return order, skipped
}

// tryMFTCandidatesWithCLSIDPolicy orders enumerated candidates by cached
// preferred/rejected CLSIDs before lazily activating at most one candidate at a
// time. On failure, release is called for the activated candidate and iteration
// advances to the next candidate.
func tryMFTCandidatesWithCLSIDPolicy[C any, T any](
	policy *mfDecoderCLSIDPolicy,
	codec Codec,
	chroma444 bool,
	clsids []string,
	activate func(idx int) (C, error),
	attempt func(idx int, clsid string, cand C) (T, error),
	release func(idx int, cand C),
) (T, error) {
	var zero T
	if len(clsids) == 0 {
		return zero, fmt.Errorf("%w: no MFT candidates enumerated", ErrNativeUnavailable)
	}
	order, skipped := policy.orderCandidateIndices(codec, chroma444, clsids)
	var errs []string
	for _, idx := range skipped {
		errs = append(errs, fmt.Sprintf("mft[%d](%s): skipped smoke-failed CLSID", idx, normalizeMFTCLSID(clsids[idx])))
	}
	for _, idx := range order {
		clsid := normalizeMFTCLSID(clsids[idx])
		cand, aerr := activate(idx)
		if aerr != nil {
			errs = append(errs, fmt.Sprintf("mft[%d]: %v", idx, aerr))
			continue
		}
		res, err := attempt(idx, clsid, cand)
		if err == nil {
			return res, nil
		}
		if release != nil {
			release(idx, cand)
		}
		errs = append(errs, fmt.Sprintf("mft[%d]: %v", idx, err))
	}
	return zero, fmt.Errorf("%w: all %d MFT candidate(s) failed (%s)", ErrNativeUnavailable, len(clsids), strings.Join(errs, "; "))
}

// runMFTDecoderCandidateWithPolicy initializes a single candidate and, when
// validate is non-nil (probe mode), runs smoke validation before accepting it.
// On validation failure, clsid is recorded as rejected and cleanupLocal frees
// ONLY candidate-local state (never shared D3D11 device/context/manager).
func runMFTDecoderCandidateWithPolicy[T any](
	policy *mfDecoderCLSIDPolicy,
	codec Codec,
	chroma444 bool,
	clsid string,
	setup func() (T, error),
	validate func(T) error,
	cleanupLocal func(T),
) (T, error) {
	return runMFTDecoderCandidateForPass(policy, codec, chroma444, clsid, false, setup, validate, cleanupLocal)
}

func runMFTDecoderCandidateForPass[T any](
	policy *mfDecoderCLSIDPolicy,
	codec Codec,
	chroma444 bool,
	clsid string,
	unfiltered bool,
	setup func() (T, error),
	validate func(T) error,
	cleanupLocal func(T),
) (T, error) {
	var zero T
	cand, err := setup()
	if err != nil {
		return zero, err
	}
	if validate != nil {
		if verr := validate(cand); verr != nil {
			policy.recordRejected(codec, chroma444, clsid)
			if cleanupLocal != nil {
				cleanupLocal(cand)
			}
			return zero, verr
		}
		policy.recordPreferredPass(codec, chroma444, clsid, unfiltered)
	}
	return cand, nil
}

// tryMFTDecoderPasses runs the output-prefiltered enumeration pass first and
// falls back to the unfiltered pass when tryUnfiltered is non-nil. When
// preferUnfiltered is true (the smoke-verified winner was discovered only in
// the unfiltered pass), the unfiltered pass runs first so an unidentifiable
// candidate in the prefiltered pass cannot preempt the verified winner.
func tryMFTDecoderPasses[T any](
	preferUnfiltered bool,
	tryPrefiltered func() (T, error),
	tryUnfiltered func() (T, error),
) (T, error) {
	if preferUnfiltered && tryUnfiltered != nil {
		dec, err := tryUnfiltered()
		if err == nil || tryPrefiltered == nil {
			return dec, err
		}
		dec2, err2 := tryPrefiltered()
		if err2 == nil {
			return dec2, nil
		}
		var zero T
		return zero, fmt.Errorf("%w (unfiltered: %v; prefiltered: %v)", ErrNativeUnavailable, err, err2)
	}
	dec, err := tryPrefiltered()
	if err == nil || tryUnfiltered == nil {
		return dec, err
	}
	dec2, err2 := tryUnfiltered()
	if err2 == nil {
		return dec2, nil
	}
	var zero T
	return zero, fmt.Errorf("%w (prefiltered: %v; fallback: %v)", ErrNativeUnavailable, err, err2)
}

// d3d11CaptureVideoProcessorColorSpace mirrors D3D11_VIDEO_PROCESSOR_COLOR_SPACE
// (d3d11.h bitfield: Usage:1, RGB_Range:1, YCbCr_Matrix:1, YCbCr_xvYCC:1,
// Nominal_Range:2, Reserved:26).
type d3d11CaptureVideoProcessorColorSpace struct {
	Usage uint32
}

const (
	// d3d11CaptureFullRGBColorSpace declares full-range 0..255 sRGB/BT.709 input
	// (RGB_Range=0, Nominal_Range=2 [D3D11_VIDEO_PROCESSOR_NOMINAL_RANGE_0_255]).
	d3d11CaptureFullRGBColorSpace uint32 = 2 << 4
	// d3d11CaptureBT709LimitedYCbCrColorSpace declares BT.709 studio/limited
	// 16..235 YCbCr output (YCbCr_Matrix=1 [BT.709], Nominal_Range=1 [16_235]).
	d3d11CaptureBT709LimitedYCbCrColorSpace uint32 = (1 << 2) | (1 << 4)

	// DXGI_COLOR_SPACE_TYPE constants for ID3D11VideoContext1::VideoProcessorSet*ColorSpace1.
	dxgiColorSpaceRGBFullG22NoneP709     uint32 = 0x00
	dxgiColorSpaceYCbCrStudioG22LeftP709 uint32 = 0x08

	// Media Foundation color attribute enum values (mfobjects.h).
	mfVideoTransferMatrixBT709 uint32 = 1 // MFVideoTransferMatrix_BT709
	mfVideoTransferMatrixBT601 uint32 = 2 // MFVideoTransferMatrix_BT601
	mfVideoPrimariesBT709      uint32 = 2 // MFVideoPrimaries_BT709
	mfVideoTransFunc709        uint32 = 5 // MFVideoTransFunc_709
	mfNominalRange0_255        uint32 = 1 // MFNominalRange_0_255 (full)
	mfNominalRange16_235       uint32 = 2 // MFNominalRange_16_235 (studio/limited)
)

var (
	// Verified from Windows SDK / Wine mfapi.h.
	mfMTYUVMatrixSpec         = mfGUIDSpec{Data1: 0x3e23d450, Data2: 0x2c75, Data3: 0x4d25, Data4: [8]byte{0xa0, 0x0e, 0xb9, 0x16, 0x70, 0xd1, 0x23, 0x27}}
	mfMTVideoPrimariesSpec    = mfGUIDSpec{Data1: 0xdbfbe4d7, Data2: 0x0740, Data3: 0x4ee0, Data4: [8]byte{0x81, 0x92, 0x85, 0x0a, 0xb0, 0xe2, 0x19, 0x35}}
	mfMTTransferFunctionSpec  = mfGUIDSpec{Data1: 0x5fb0fce9, Data2: 0xbe5c, Data3: 0x4935, Data4: [8]byte{0xa8, 0x11, 0xec, 0x83, 0x8f, 0x8e, 0xed, 0x93}}
	mfMTVideoNominalRangeSpec = mfGUIDSpec{Data1: 0xc21b8ee5, Data2: 0xb956, Data3: 0x4071, Data4: [8]byte{0x8d, 0xaf, 0x32, 0x5e, 0xdf, 0x5c, 0xab, 0x11}}
)

// applyNVENCBT709LimitedVUI writes ITU-T H.264/HEVC Annex E BT.709 limited-range
// (16..235) VUI metadata into NV_ENC_CONFIG_H264_VUI_PARAMETERS (shared layout
// with NV_ENC_CONFIG_HEVC_VUI_PARAMETERS) so downstream decoders never misread
// the color range or matrix as full-range or BT.601.
func applyNVENCBT709LimitedVUI(vui *[28]uint32) {
	if vui == nil {
		return
	}
	vui[2] = 1  // videoSignalTypePresentFlag
	vui[3] = 5  // videoFormat = Unspecified
	vui[4] = 0  // videoFullRangeFlag = 0 (Limited 16..235)
	vui[5] = 1  // colourDescriptionPresentFlag
	vui[6] = 1  // colourPrimaries = BT.709
	vui[7] = 1  // transferCharacteristics = BT.709
	vui[8] = 1  // colourMatrix = BT.709
	vui[9] = 1  // chromaSampleLocationFlag
	vui[10] = 0 // chromaSampleLocationTop = left/cosited
	vui[11] = 0 // chromaSampleLocationBot = left/cosited
}

// monotonicEncoderPTS normalizes raw caller timestamps (which may be 57-year
// Unix epoch values, duplicated on static-screen repeat frames, or jump across
// wall-clock adjustments) into a 0-based, strictly increasing timeline aligned
// with the configured FPS.
type monotonicEncoderPTS struct {
	initialized bool
	lastRaw     time.Duration
	lastOut     time.Duration
}

func (m *monotonicEncoderPTS) next(raw time.Duration, fps int) time.Duration {
	if fps <= 0 {
		fps = 60
	}
	step := time.Second / time.Duration(fps)
	if step <= 0 {
		step = time.Millisecond
	}
	if !m.initialized {
		m.initialized = true
		m.lastRaw = raw
		m.lastOut = 0
		return 0
	}
	delta := raw - m.lastRaw
	m.lastRaw = raw
	if delta <= 0 || delta > 2*time.Second {
		m.lastOut += step
		return m.lastOut
	}
	m.lastOut += delta
	return m.lastOut
}

// mfEncoderSampleTime100ns computes an exact 0-based Media Foundation
// IMFSample::SetSampleTime value in 100-nanosecond ticks matching
// MF_MT_FRAME_RATE = {fps, 1}. Hardware MFT rate controllers (Intel QSV,
// AMD AMF, NVIDIA MF) drop samples or throttle CBR when duplicate or Unix-epoch
// timestamps are submitted across static-desktop repeat frames.
func mfEncoderSampleTime100ns(frameIdx uint64, fps int) int64 {
	if fps <= 0 {
		fps = 60
	}
	return int64(frameIdx) * 10_000_000 / int64(fps)
}

// mfEncoderSampleDuration100ns returns the Media Foundation sample duration
// in 100-nanosecond ticks for fps.
func mfEncoderSampleDuration100ns(fps int) int64 {
	if fps <= 0 {
		fps = 60
	}
	return 10_000_000 / int64(fps)
}

// mfAsyncHaveOutputWaitTimeout bounds waitHaveOutput when an async MFT already
// holds pre-issued METransformNeedInput credits before ProcessInput. Without
// this cap, a pipelined MFT that buffers or skips a frame while
// pendingNeedInput > 0 never emits another METransformNeedInput during the wait
// and stalls for the full 50ms/20ms timeout (~13 fps).
func mfAsyncHaveOutputWaitTimeout(timeout time.Duration, pendingNeedInput int) time.Duration {
	if pendingNeedInput > 0 && timeout > mfAsyncPendingNeedInputWait {
		return mfAsyncPendingNeedInputWait
	}
	return timeout
}

// mfEncoderOutputWaitTimeout chooses the steady-state waitHaveOutput ceiling
// for mftD3D11Encoder: generous 50ms before the very first output frame (cold
// GPU/shader startup) and one nominal frame interval clamped to [12ms, 25ms]
// once flowing so a buffered/skipped sample never stalls multiple frame ticks.
func mfEncoderOutputWaitTimeout(fps int, hasEmittedOutput bool) time.Duration {
	if !hasEmittedOutput {
		return 50 * time.Millisecond
	}
	if fps <= 0 {
		fps = 60
	}
	d := time.Second / time.Duration(fps)
	if d < 12*time.Millisecond {
		return 12 * time.Millisecond
	}
	if d > 25*time.Millisecond {
		return 25 * time.Millisecond
	}
	return d
}

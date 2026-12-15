//go:build windows

package media

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modNVENC            = windows.NewLazySystemDLL("nvEncodeAPI64.dll")
	procNVEncCreateInst = modNVENC.NewProc("NvEncodeAPICreateInstance")
)

type nvencRegEntry struct {
	reg uintptr
	tex *comObject
}

type nvencEncoder struct {
	mu                   sync.Mutex
	cfg                  EncoderConfig
	apiVer               uint32
	fns                  nvEncFunctionList
	encoder              uintptr
	bitstream            uintptr
	device               *comObject
	devCtx               *comObject
	uploader             d3d11CPUUploader
	initParams           nvEncInitializeParams
	encConfig            nvEncConfig
	regCache             map[uintptr]nvencRegEntry
	roiMap               []int8
	frameIdx             uint32
	ptsTracker           monotonicEncoderPTS
	forceIDR             atomic.Bool
	intraPeriod          atomic.Int32
	foreignCaptureDevice bool
	closed               bool
}

func newNVENCEncoder(cfg EncoderConfig) (VideoEncoder, error) {
	if err := procNVEncCreateInst.Find(); err != nil {
		return nil, fmt.Errorf("%w: nvEncodeAPI64.dll unavailable: %v", ErrNativeUnavailable, err)
	}

	tryWithDevice := func(device, devCtx *comObject, foreignCapture bool) (*nvencEncoder, error) {
		e := &nvencEncoder{
			cfg:                  cfg,
			device:               device,
			devCtx:               devCtx,
			uploader:             d3d11CPUUploader{ringSize: 3},
			regCache:             make(map[uintptr]nvencRegEntry),
			foreignCaptureDevice: foreignCapture,
		}
		e.intraPeriod.Store(int32(cfg.IntraRefreshFrames))
		if err := e.initSession(); err != nil {
			e.Close()
			return nil, err
		}
		return e, nil
	}

	// 1. When capture supplied a D3D11 device handle, try zero-copy on that
	// device first (succeeds directly on dGPU / MUX-switched desktops & laptops).
	var firstErr error
	if cfg.DeviceHandle != 0 {
		device, devCtx, err := acquireOrCreateD3D11Device(cfg.DeviceHandle)
		if err == nil {
			enc, initErr := tryWithDevice(device, devCtx, false)
			if initErr == nil {
				return enc, nil
			}
			firstErr = initErr
		} else {
			firstErr = err
		}
	}

	// 2. On Optimus dual-GPU laptops (Adapter 0 = Intel/AMD iGPU, Adapter 1 =
	// NVIDIA RTX) or during device-less probing (DeviceHandle == 0), locate the
	// hardware NVIDIA DXGI adapter explicitly instead of failing on Adapter 0.
	nvDev, nvCtx, nvErr := createNVIDIAD3D11Device()
	if nvErr == nil {
		enc, initErr := tryWithDevice(nvDev, nvCtx, cfg.DeviceHandle != 0)
		if initErr == nil {
			return enc, nil
		}
		firstErr = initErr
	} else if firstErr == nil {
		// Fallback to default adapter if DXGI adapter enumeration failed.
		device, devCtx, err := acquireOrCreateD3D11Device(0)
		if err != nil {
			return nil, nvErr
		}
		return tryWithDevice(device, devCtx, false)
	}
	return nil, firstErr
}

func (e *nvencEncoder) initSession() error {
	// Pin NVENC SDK 12.1 ABI so struct layouts and struct version flags match identically.
	e.fns = nvEncFunctionList{Version: nvEncStructVersion(nvEncAPIVersion, 2)}
	st, _, _ := procNVEncCreateInst.Call(uintptr(unsafe.Pointer(&e.fns)))
	if uint32(st) != nvEncSuccess || e.fns.NvEncOpenEncodeSessionEx == 0 {
		return fmt.Errorf("%w: NvEncodeAPICreateInstance(12.1) failed: %d", ErrNativeUnavailable, uint32(st))
	}
	e.apiVer = nvEncAPIVersion

	openParams := nvEncOpenSessionExParams{
		Version:    nvEncStructVersion(e.apiVer, 1),
		DeviceType: nvEncDeviceTypeDirectX,
		Device:     uintptr(unsafe.Pointer(e.device)),
		APIVersion: e.apiVer,
	}
	st, _, _ = syscall.SyscallN(e.fns.NvEncOpenEncodeSessionEx, uintptr(unsafe.Pointer(&openParams)), uintptr(unsafe.Pointer(&e.encoder)))
	if uint32(st) != nvEncSuccess || e.encoder == 0 {
		return fmt.Errorf("%w: NvEncOpenEncodeSessionEx failed: %d", ErrNativeUnavailable, uint32(st))
	}

	codecGUID, profileGUID, _ := e.selectCodecAndProfile()
	presetCfg := nvEncPresetConfig{
		Version:   nvEncStructVersionFlagged(e.apiVer, 4),
		PresetCfg: nvEncConfig{Version: nvEncStructVersionFlagged(e.apiVer, 8)},
	}
	if e.fns.NvEncGetEncodePresetConfigEx != 0 {
		st = callNVEncGetEncodePresetConfigEx(
			e.fns.NvEncGetEncodePresetConfigEx,
			e.encoder,
			codecGUID,
			nvEncPresetP1,
			nvEncTuningUltraLowLat,
			&presetCfg,
		)
		if uint32(st) != nvEncSuccess {
			return fmt.Errorf("%w: NvEncGetEncodePresetConfigEx failed: %d", ErrNativeUnavailable, uint32(st))
		}
		e.encConfig = presetCfg.PresetCfg
	}
	e.encConfig.Version = nvEncStructVersionFlagged(e.apiVer, 8)
	e.encConfig.ProfileGUID = profileGUID
	e.encConfig.GopLength = 0xffffffff // infinite GOP with IDR/intra-refresh on demand
	e.encConfig.FrameIntervalP = 1     // IPPP zero B-frames
	e.encConfig.RCParams.Version = nvEncStructVersion(e.apiVer, 1)
	e.encConfig.RCParams.RateControlMode = nvEncParamsRC_CBR
	e.encConfig.RCParams.AverageBitRate = uint32(e.cfg.BitrateBps)
	e.encConfig.RCParams.MaxBitRate = uint32(e.cfg.MaxBitrateBps)
	e.encConfig.RCParams.VbvBufferSize = uint32(e.cfg.BitrateBps / int64(max(e.cfg.FPS, 1)))
	e.encConfig.RCParams.VbvInitialDelay = e.encConfig.RCParams.VbvBufferSize
	if e.cfg.Codec != CodecAV1 {
		e.encConfig.RCParams.QpMapMode = nvEncQPMapDelta
	}
	e.applyCodecSpecificConfig()

	var initStatus uint32
	initialized := false
	for _, bufFmt := range nvencBufferFormatCandidatesForSession(e.cfg.Chroma444 && e.cfg.Codec != CodecAV1, e.foreignCaptureDevice) {
		e.initParams = nvEncInitializeParams{
			Version:         nvEncStructVersionFlagged(e.apiVer, 6),
			EncodeGUID:      codecGUID,
			PresetGUID:      nvEncPresetP1,
			EncodeWidth:     uint32(e.cfg.Width),
			EncodeHeight:    uint32(e.cfg.Height),
			DarWidth:        uint32(e.cfg.Width),
			DarHeight:       uint32(e.cfg.Height),
			FrameRateNum:    uint32(e.cfg.FPS),
			FrameRateDen:    1,
			EnablePTD:       1,
			EncodeConfig:    &e.encConfig,
			MaxEncodeWidth:  uint32(e.cfg.Width),
			MaxEncodeHeight: uint32(e.cfg.Height),
			TuningInfo:      nvEncTuningUltraLowLat,
			BufferFormat:    bufFmt,
		}
		st, _, _ = syscall.SyscallN(e.fns.NvEncInitializeEncoder, e.encoder, uintptr(unsafe.Pointer(&e.initParams)))
		initStatus = uint32(st)
		if initStatus == nvEncSuccess {
			initialized = true
			break
		}
	}
	if !initialized {
		return fmt.Errorf("%w: NvEncInitializeEncoder failed: %d", ErrNativeUnavailable, initStatus)
	}

	bsBuf := nvEncCreateBitstreamBuffer{
		Version: nvEncStructVersion(e.apiVer, 1),
	}
	st, _, _ = syscall.SyscallN(e.fns.NvEncCreateBitstreamBuffer, e.encoder, uintptr(unsafe.Pointer(&bsBuf)))
	if uint32(st) != nvEncSuccess || bsBuf.BitstreamBuffer == 0 {
		return fmt.Errorf("%w: NvEncCreateBitstreamBuffer failed: %d", ErrNativeUnavailable, uint32(st))
	}
	e.bitstream = bsBuf.BitstreamBuffer
	return nil
}

func (e *nvencEncoder) selectCodecAndProfile() (windows.GUID, windows.GUID, uint32) {
	bufFmt := nvEncBufferFormatNV12
	if e.cfg.Chroma444 {
		bufFmt = nvEncBufferFormatAYUV
	}
	switch e.cfg.Codec {
	case CodecHEVC:
		prof := nvEncProfileHEVCMain
		if e.cfg.Chroma444 {
			prof = nvEncProfileHEVCMain444
		}
		return nvEncCodecHEVC, prof, bufFmt
	case CodecAV1:
		return nvEncCodecAV1, nvEncProfileAV1Main, nvEncBufferFormatNV12
	default:
		prof := nvEncProfileH264High
		if e.cfg.Chroma444 {
			prof = nvEncProfileH264High444
		}
		return nvEncCodecH264, prof, bufFmt
	}
}

func (e *nvencEncoder) applyCodecSpecificConfig() {
	period := uint32(max(int(e.intraPeriod.Load()), 0))
	switch e.cfg.Codec {
	case CodecH264:
		h264 := (*nvEncConfigH264)(unsafe.Pointer(&e.encConfig.CodecConfigRaw[0]))
		if e.cfg.Chroma444 {
			h264.ChromaFormatIDC = 3
		} else {
			h264.ChromaFormatIDC = 1
		}
		// H264 bitfields: enableIntraRefresh = bit 10, repeatSPSPPS = bit 12.
		h264.BitfieldFlags |= 1 << 12
		applyNVENCBT709LimitedVUI(&h264.H264VUIParameters)
		if period > 0 {
			h264.BitfieldFlags |= 1 << 10
			h264.IntraRefreshPeriod = period
			h264.IntraRefreshCnt = max(period/4, 1)
		} else {
			h264.BitfieldFlags &^= 1 << 10
		}
	case CodecHEVC:
		hevc := (*nvEncConfigHEVC)(unsafe.Pointer(&e.encConfig.CodecConfigRaw[0]))
		// HEVC bitfields: repeatSPSPPS = bit 7, enableIntraRefresh = bit 8, chromaFormatIDC = bits 9..10.
		hevc.BitfieldFlags &^= 3 << 9
		if e.cfg.Chroma444 {
			hevc.BitfieldFlags |= 3 << 9
		} else {
			hevc.BitfieldFlags |= 1 << 9
		}
		hevc.BitfieldFlags |= 1 << 7
		applyNVENCBT709LimitedVUI(&hevc.HevcVUIParameters)
		if period > 0 {
			hevc.BitfieldFlags |= 1 << 8
			hevc.IntraRefreshPeriod = period
			hevc.IntraRefreshCnt = max(period/4, 1)
		} else {
			hevc.BitfieldFlags &^= 1 << 8
		}
	}
}

func (e *nvencEncoder) Backend() string { return "nvenc-d3d11" }

// PreferredCPUFormat returns the CPU pixel format matching the initialized
// NVENC BufferFormat so cross-adapter CPU handoff avoids unnecessary conversion.
func (e *nvencEncoder) PreferredCPUFormat() PixelFormat {
	e.mu.Lock()
	bufFmt := e.initParams.BufferFormat
	e.mu.Unlock()
	return nvencPreferredCPUFormat(bufFmt)
}

func (e *nvencEncoder) SetBitrate(bps int64) error {
	if bps <= 0 {
		return fmt.Errorf("invalid bitrate %d", bps)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed || e.encoder == 0 {
		return errEncoderClosed
	}
	e.cfg.BitrateBps = bps
	e.cfg.MaxBitrateBps = bps * 3 / 2
	e.encConfig.RCParams.AverageBitRate = uint32(e.cfg.BitrateBps)
	e.encConfig.RCParams.MaxBitRate = uint32(e.cfg.MaxBitrateBps)
	e.encConfig.RCParams.VbvBufferSize = uint32(e.cfg.BitrateBps / int64(max(e.cfg.FPS, 1)))
	e.encConfig.RCParams.VbvInitialDelay = e.encConfig.RCParams.VbvBufferSize
	return e.reconfigureLocked(false)
}

func (e *nvencEncoder) ForceIDR() error {
	e.mu.Lock()
	closed := e.closed || e.encoder == 0
	e.mu.Unlock()
	if closed {
		return errEncoderClosed
	}
	e.forceIDR.Store(true)
	return nil
}

func (e *nvencEncoder) SetIntraRefresh(periodFrames int) error {
	if periodFrames < 0 {
		return fmt.Errorf("invalid intra-refresh period %d", periodFrames)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed || e.encoder == 0 {
		return errEncoderClosed
	}
	e.intraPeriod.Store(int32(periodFrames))
	e.applyCodecSpecificConfig()
	return e.reconfigureLocked(false)
}

func (e *nvencEncoder) reconfigureLocked(forceIDR bool) error {
	reconf := nvEncReconfigureParams{
		Version:            nvEncStructVersionFlagged(e.apiVer, 1),
		ReInitEncodeParams: e.initParams,
	}
	if forceIDR {
		reconf.Flags = 0x2
	}
	st, _, _ := syscall.SyscallN(e.fns.NvEncReconfigureEncoder, e.encoder, uintptr(unsafe.Pointer(&reconf)))
	if uint32(st) != nvEncSuccess {
		return fmt.Errorf("NvEncReconfigureEncoder failed: %d", uint32(st))
	}
	return nil
}

func (e *nvencEncoder) Encode(ctx context.Context, frame FrameSurface) (EncodedPacket, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return EncodedPacket{}, err
		}
	}
	if frame == nil {
		return EncodedPacket{}, fmt.Errorf("nil frame surface")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed || e.encoder == 0 {
		return EncodedPacket{}, errEncoderClosed
	}

	texPtr := frame.NativeHandle()
	if texPtr != 0 && e.foreignCaptureDevice {
		return EncodedPacket{}, fmt.Errorf("cross-adapter D3D11 capture surface requires CPU handoff to NVIDIA adapter")
	}
	if texPtr == 0 {
		uploaded, err := e.uploadCPUFrameLocked(frame)
		if err != nil {
			return EncodedPacket{}, err
		}
		texPtr = uintptr(unsafe.Pointer(uploaded))
	}

	regRes, bufFmt, err := e.registerTextureLocked(texPtr, frame.Format())
	if err != nil {
		return EncodedPacket{}, err
	}
	mapRes := nvEncMapInputResource{
		Version:            nvEncStructVersion(e.apiVer, 4),
		RegisteredResource: regRes,
	}
	st, _, _ := syscall.SyscallN(e.fns.NvEncMapInputResource, e.encoder, uintptr(unsafe.Pointer(&mapRes)))
	if uint32(st) != nvEncSuccess {
		return EncodedPacket{}, fmt.Errorf("NvEncMapInputResource failed: %d", uint32(st))
	}
	defer syscall.SyscallN(e.fns.NvEncUnmapInputResource, e.encoder, mapRes.MappedResource)

	w, h := frame.Size()
	if w <= 0 || h <= 0 {
		w, h = e.cfg.Width, e.cfg.Height
	}
	normPTS := e.ptsTracker.next(frame.Timestamp(), e.cfg.FPS)
	frameDurUs := uint64((time.Second / time.Duration(max(e.cfg.FPS, 1))).Microseconds())
	pic := nvEncPicParams{
		Version:         nvEncStructVersionFlagged(e.apiVer, 6),
		InputWidth:      uint32(w),
		InputHeight:     uint32(h),
		InputPitch:      uint32(w),
		FrameIdx:        e.frameIdx,
		InputTimeStamp:  uint64(normPTS.Microseconds()),
		InputDuration:   frameDurUs,
		InputBuffer:     mapRes.MappedResource,
		OutputBitstream: e.bitstream,
		BufferFmt:       bufFmt,
		PictureStruct:   nvEncPicStructFrame,
	}
	isKey := false
	if e.frameIdx == 0 || e.forceIDR.Swap(false) {
		pic.EncodePicFlags = nvEncPicFlagForceIDR | nvEncPicFlagOutputSPSPPS
		isKey = true
	}
	e.frameIdx++

	if e.encConfig.RCParams.QpMapMode == nvEncQPMapDelta {
		e.roiMap = buildDirtyROIMap(frame.DirtyRects(), w, h, e.cfg.Codec, e.roiMap)
		if len(e.roiMap) > 0 {
			pic.QpDeltaMap = uintptr(unsafe.Pointer(&e.roiMap[0]))
			pic.QpDeltaMapSize = uint32(len(e.roiMap))
		}
	}

	start := time.Now()
	st, _, _ = syscall.SyscallN(e.fns.NvEncEncodePicture, e.encoder, uintptr(unsafe.Pointer(&pic)))
	if uint32(st) != nvEncSuccess {
		return EncodedPacket{}, fmt.Errorf("NvEncEncodePicture failed: %d", uint32(st))
	}

	lock := nvEncLockBitstream{
		Version:         nvEncStructVersionFlagged(e.apiVer, 1),
		OutputBitstream: e.bitstream,
	}
	st, _, _ = syscall.SyscallN(e.fns.NvEncLockBitstream, e.encoder, uintptr(unsafe.Pointer(&lock)))
	if uint32(st) != nvEncSuccess {
		return EncodedPacket{}, fmt.Errorf("NvEncLockBitstream failed: %d", uint32(st))
	}
	var data []byte
	if lock.BitstreamBufferPtr != nil && lock.BitstreamSizeInBytes > 0 {
		src := unsafe.Slice((*byte)(lock.BitstreamBufferPtr), lock.BitstreamSizeInBytes)
		data = make([]byte, len(src))
		copy(data, src)
	}
	_, _, _ = syscall.SyscallN(e.fns.NvEncUnlockBitstream, e.encoder, e.bitstream)

	if lock.PictureType == nvEncPicTypeIDR {
		isKey = true
	}
	return EncodedPacket{
		Data:           data,
		PTS:            normPTS,
		IsKeyframe:     isKey,
		EncodeDuration: time.Since(start),
		Release:        func() {},
	}, nil
}

func (e *nvencEncoder) registerTextureLocked(texPtr uintptr, pf PixelFormat) (uintptr, uint32, error) {
	bufFmt, ok := nvencRegisterBufferFormat(e.initParams.BufferFormat, pf)
	if !ok {
		return 0, 0, fmt.Errorf("NVENC surface format %s incompatible with session buffer format 0x%x", pf, e.initParams.BufferFormat)
	}
	if entry, ok := e.regCache[texPtr]; ok {
		return entry.reg, bufFmt, nil
	}
	reg := nvEncRegisterResource{
		Version:            nvEncStructVersion(e.apiVer, 4),
		ResourceType:       nvEncInputResDirectX,
		Width:              uint32(e.cfg.Width),
		Height:             uint32(e.cfg.Height),
		ResourceToRegister: texPtr,
		BufferFormat:       bufFmt,
	}
	st, _, _ := syscall.SyscallN(e.fns.NvEncRegisterResource, e.encoder, uintptr(unsafe.Pointer(&reg)))
	if uint32(st) != nvEncSuccess {
		return 0, 0, fmt.Errorf("NvEncRegisterResource failed: %d", uint32(st))
	}
	if len(e.regCache) >= 8 {
		for k, entry := range e.regCache {
			_, _, _ = syscall.SyscallN(e.fns.NvEncUnregisterResource, e.encoder, entry.reg)
			comRelease(entry.tex)
			delete(e.regCache, k)
			break
		}
	}
	texObj := comObjectFromPtr(texPtr)
	comAddRef(texObj)
	e.regCache[texPtr] = nvencRegEntry{reg: reg.RegisteredResource, tex: texObj}
	return reg.RegisteredResource, bufFmt, nil
}

func (e *nvencEncoder) uploadCPUFrameLocked(frame FrameSurface) (*comObject, error) {
	return e.uploader.Upload(e.device, e.devCtx, frame)
}

func (e *nvencEncoder) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil
	}
	e.closed = true
	if e.encoder != 0 {
		for _, entry := range e.regCache {
			_, _, _ = syscall.SyscallN(e.fns.NvEncUnregisterResource, e.encoder, entry.reg)
			comRelease(entry.tex)
		}
		e.regCache = nil
		if e.bitstream != 0 {
			_, _, _ = syscall.SyscallN(e.fns.NvEncDestroyBitstreamBuffer, e.encoder, e.bitstream)
			e.bitstream = 0
		}
		_, _, _ = syscall.SyscallN(e.fns.NvEncDestroyEncoder, e.encoder)
		e.encoder = 0
	}
	e.uploader.Close()
	comRelease(e.devCtx)
	e.devCtx = nil
	comRelease(e.device)
	e.device = nil
	return nil
}

func buildDirtyROIMap(rects []DirtyRect, w, h int, codec Codec, dst []int8) []int8 {
	blockSize := 16
	if codec == CodecHEVC || codec == CodecAV1 {
		blockSize = 32
	}
	bw := (w + blockSize - 1) / blockSize
	bh := (h + blockSize - 1) / blockSize
	total := bw * bh
	if total <= 0 {
		return nil
	}
	if cap(dst) < total {
		dst = make([]int8, total)
	} else {
		dst = dst[:total]
	}
	if len(rects) == 0 {
		clear(dst)
		return dst
	}
	for i := range dst {
		dst[i] = 2
	}
	for _, r := range rects {
		x0 := max(int(r.X)/blockSize, 0)
		y0 := max(int(r.Y)/blockSize, 0)
		x1 := min((int(r.X)+int(r.Width)+blockSize-1)/blockSize, bw)
		y1 := min((int(r.Y)+int(r.Height)+blockSize-1)/blockSize, bh)
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				dst[y*bw+x] = -4
			}
		}
	}
	return dst
}

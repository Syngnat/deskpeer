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

type mftD3D11Encoder struct {
	mu               sync.Mutex
	cfg              EncoderConfig
	device           *comObject
	devCtx           *comObject
	devMgr           *comObject
	resetToken       uint32
	mft              *comObject
	asyncDrv         mfAsyncDriver
	codecAPI         *comObject
	uploader         d3d11CPUUploader
	pendingOut       mftOutputQueue
	outAllocated     bool
	outBufSize       uint32
	frameIdx         uint64
	hasEmittedOutput bool
	forceIDR         atomic.Bool
	closedFlag       atomic.Bool
	closed           bool
}

func newMFTD3D11Encoder(cfg EncoderConfig) (VideoEncoder, error) {
	subtype, ok := mfCodecSubtype(cfg.Codec)
	if !ok {
		return nil, ErrNativeUnavailable
	}
	if err := ensureMFStarted(); err != nil {
		return nil, err
	}
	inSub := mfVideoFormatNV12
	if cfg.Chroma444 {
		inSub = mfVideoFormatAYUV
	}
	inInfo := mftRegisterTypeInfo{MajorType: mfMediaTypeVideo, Subtype: inSub}
	outInfo := mftRegisterTypeInfo{MajorType: mfMediaTypeVideo, Subtype: subtype}

	device, devCtx, err := acquireOrCreateD3D11Device(cfg.DeviceHandle)
	if err != nil {
		return nil, err
	}
	var resetToken uint32
	var devMgr *comObject
	hr, _, _ := procMFCreateDXGIDevMgr.Call(uintptr(unsafe.Pointer(&resetToken)), uintptr(unsafe.Pointer(&devMgr)))
	if !hresultOK(hr) || devMgr == nil {
		comRelease(devCtx)
		comRelease(device)
		return nil, fmt.Errorf("%w: MFCreateDXGIDeviceManager failed: 0x%08x", ErrNativeUnavailable, uint32(hr))
	}
	// IMFDXGIDeviceManager::ResetDevice is slot 7.
	hr, _, _ = syscall.SyscallN(devMgr.vtbl[7], uintptr(unsafe.Pointer(devMgr)), uintptr(unsafe.Pointer(device)), uintptr(resetToken))
	if !hresultOK(hr) {
		comRelease(devMgr)
		comRelease(devCtx)
		comRelease(device)
		return nil, fmt.Errorf("%w: IMFDXGIDeviceManager.ResetDevice failed: 0x%08x", ErrNativeUnavailable, uint32(hr))
	}

	enc, err := tryEnumeratedMFTsPreferred(
		mftCatVideoEncoder,
		mftEnumFlagHardware|mftEnumFlagSort,
		&inInfo,
		&outInfo,
		mftIsD3D11Aware,
		func(mft *comObject) (VideoEncoder, error) {
			asyncDrv, aerr := initAsyncMFT(mft)
			if aerr != nil {
				return nil, aerr
			}
			// IMFTransform::ProcessMessage(MFT_MESSAGE_SET_D3D_MANAGER)
			d3dHR, _, _ := syscall.SyscallN(mft.vtbl[23], uintptr(unsafe.Pointer(mft)), mftMsgSetD3DManager, uintptr(unsafe.Pointer(devMgr)))
			if !hresultOK(d3dHR) {
				asyncDrv.Close()
				return nil, fmt.Errorf("%w: MFT SET_D3D_MANAGER failed: 0x%08x", ErrNativeUnavailable, uint32(d3dHR))
			}
			cand := &mftD3D11Encoder{
				cfg:        cfg,
				device:     device,
				devCtx:     devCtx,
				devMgr:     devMgr,
				resetToken: resetToken,
				mft:        mft,
				asyncDrv:   asyncDrv,
				uploader:   d3d11CPUUploader{ringSize: 4},
			}
			if api, qhr := comQueryInterface(mft, &iidICodecAPI); hresultOK(qhr) && api != nil {
				cand.codecAPI = api
			}
			if cerr := cand.configureTypesAndParams(inSub, subtype); cerr != nil {
				comRelease(cand.codecAPI)
				cand.codecAPI = nil
				asyncDrv.Close()
				return nil, cerr
			}
			return cand, nil
		},
	)
	if err != nil {
		comRelease(devMgr)
		comRelease(devCtx)
		comRelease(device)
		return nil, err
	}
	return enc, nil
}

func (e *mftD3D11Encoder) applyLowLatencyEncoderHints() {
	if e.cfg.LowLatency {
		var mftAttrs *comObject
		// IMFTransform::GetAttributes is slot 8.
		hr, _, _ := syscall.SyscallN(e.mft.vtbl[8], uintptr(unsafe.Pointer(e.mft)), uintptr(unsafe.Pointer(&mftAttrs)))
		if hresultOK(hr) && mftAttrs != nil {
			_ = mfSetAttributeUINT32(mftAttrs, &mfLowLatencyAttr, 1)
			comRelease(mftAttrs)
		}
	}
	if e.codecAPI != nil && e.cfg.LowLatency {
		_ = codecAPISetBool(e.codecAPI, &codecAPILowLatencyMode, true)
		_ = codecAPISetUI4(e.codecAPI, &codecAPIDefaultBPictureCount, 0)
		_ = codecAPISetUI4(e.codecAPI, &codecAPIQualityVsSpeed, 0)
	}
}

func (e *mftD3D11Encoder) configureTypesAndParams(inSub, outSub windows.GUID) error {
	// Apply low-latency / zero-B-frame hints BEFORE SetOutputType/SetInputType
	// so Intel QSV / AMD AMF / vendor MFTs do not allocate multi-frame B-frame
	// or lookahead buffers during media type negotiation.
	e.applyLowLatencyEncoderHints()

	buildOutType := func(withColor bool) (*comObject, error) {
		var mt *comObject
		hr, _, _ := procMFCreateMediaType.Call(uintptr(unsafe.Pointer(&mt)))
		if !hresultOK(hr) || mt == nil {
			return nil, fmt.Errorf("%w: MFCreateMediaType(out) failed", ErrNativeUnavailable)
		}
		_ = mfSetAttributeGUID(mt, &mfMTMajorType, &mfMediaTypeVideo)
		_ = mfSetAttributeGUID(mt, &mfMTSubtype, &outSub)
		_ = mfSetAttributeUINT32(mt, &mfMTAvgBitrate, uint32(e.cfg.BitrateBps))
		_ = mfSetAttributeUINT64(mt, &mfMTFrameSize, uint32(e.cfg.Width), uint32(e.cfg.Height))
		_ = mfSetAttributeUINT64(mt, &mfMTFrameRate, uint32(e.cfg.FPS), 1)
		_ = mfSetAttributeUINT32(mt, &mfMTInterlaceMode, 2) // MFVideoInterlace_Progressive
		if withColor {
			applyMFBT709LimitedColorAttrs(mt)
		}
		return mt, nil
	}

	outType, err := buildOutType(true)
	if err != nil {
		return err
	}
	// IMFTransform::SetOutputType is slot 16.
	hr, _, _ := syscall.SyscallN(e.mft.vtbl[16], uintptr(unsafe.Pointer(e.mft)), 0, uintptr(unsafe.Pointer(outType)), 0)
	comRelease(outType)
	if !hresultOK(hr) {
		// Some vendor MFTs reject optional color attributes on SetOutputType; retry cleanly without them.
		fallbackOut, ferr := buildOutType(false)
		if ferr != nil {
			return ferr
		}
		hr, _, _ = syscall.SyscallN(e.mft.vtbl[16], uintptr(unsafe.Pointer(e.mft)), 0, uintptr(unsafe.Pointer(fallbackOut)), 0)
		comRelease(fallbackOut)
		if !hresultOK(hr) {
			return fmt.Errorf("%w: MFT SetOutputType failed: 0x%08x", ErrNativeUnavailable, uint32(hr))
		}
	}

	buildInType := func(withColor bool) (*comObject, error) {
		var mt *comObject
		hr, _, _ := procMFCreateMediaType.Call(uintptr(unsafe.Pointer(&mt)))
		if !hresultOK(hr) || mt == nil {
			return nil, fmt.Errorf("%w: MFCreateMediaType(in) failed", ErrNativeUnavailable)
		}
		_ = mfSetAttributeGUID(mt, &mfMTMajorType, &mfMediaTypeVideo)
		_ = mfSetAttributeGUID(mt, &mfMTSubtype, &inSub)
		_ = mfSetAttributeUINT64(mt, &mfMTFrameSize, uint32(e.cfg.Width), uint32(e.cfg.Height))
		_ = mfSetAttributeUINT64(mt, &mfMTFrameRate, uint32(e.cfg.FPS), 1)
		_ = mfSetAttributeUINT32(mt, &mfMTInterlaceMode, 2)
		if withColor {
			applyMFBT709LimitedColorAttrs(mt)
		}
		return mt, nil
	}

	inType, err := buildInType(true)
	if err != nil {
		return err
	}
	// IMFTransform::SetInputType is slot 15.
	hr, _, _ = syscall.SyscallN(e.mft.vtbl[15], uintptr(unsafe.Pointer(e.mft)), 0, uintptr(unsafe.Pointer(inType)), 0)
	comRelease(inType)
	if !hresultOK(hr) {
		fallbackIn, ferr := buildInType(false)
		if ferr != nil {
			return ferr
		}
		hr, _, _ = syscall.SyscallN(e.mft.vtbl[15], uintptr(unsafe.Pointer(e.mft)), 0, uintptr(unsafe.Pointer(fallbackIn)), 0)
		comRelease(fallbackIn)
		if !hresultOK(hr) {
			return fmt.Errorf("%w: MFT SetInputType failed: 0x%08x", ErrNativeUnavailable, uint32(hr))
		}
	}

	if e.codecAPI != nil {
		_ = codecAPISetUI4(e.codecAPI, &codecAPIRateControlMode, 0)
		_ = codecAPISetUI4(e.codecAPI, &codecAPIMeanBitRate, uint32(e.cfg.BitrateBps))
		_ = codecAPISetUI4(e.codecAPI, &codecAPIMaxBitRate, uint32(e.cfg.MaxBitrateBps))
		if e.cfg.LowLatency {
			_ = codecAPISetBool(e.codecAPI, &codecAPILowLatencyMode, true)
			_ = codecAPISetUI4(e.codecAPI, &codecAPIDefaultBPictureCount, 0)
			_ = codecAPISetUI4(e.codecAPI, &codecAPIQualityVsSpeed, 0)
		}
		gop := uint32(gopSizeForPeriodicIntraRefresh(e.cfg.FPS, e.cfg.IntraRefreshFrames, false))
		_ = codecAPISetUI4(e.codecAPI, &codecAPIGOPSize, gop)
	}

	var outInfo mftOutputStreamInfo
	// IMFTransform::GetOutputStreamInfo is slot 7.
	hr, _, _ = syscall.SyscallN(e.mft.vtbl[7], uintptr(unsafe.Pointer(e.mft)), 0, uintptr(unsafe.Pointer(&outInfo)))
	if hresultOK(hr) {
		e.outAllocated = mftOutputStreamSelfAllocates(outInfo.Flags)
		e.outBufSize = outInfo.Size
		if e.outBufSize == 0 {
			e.outBufSize = 1 << 20
		}
	} else {
		e.outBufSize = 1 << 20
	}

	_, _, _ = syscall.SyscallN(e.mft.vtbl[23], uintptr(unsafe.Pointer(e.mft)), mftMsgNotifyBeginStream, 0)
	_, _, _ = syscall.SyscallN(e.mft.vtbl[23], uintptr(unsafe.Pointer(e.mft)), mftMsgNotifyStartOfStrm, 0)
	return nil
}

func (e *mftD3D11Encoder) Backend() string { return "mft-d3d11" }

func (e *mftD3D11Encoder) SetBitrate(bps int64) error {
	if bps <= 0 {
		return fmt.Errorf("invalid bitrate %d", bps)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed || e.mft == nil {
		return errEncoderClosed
	}
	if e.codecAPI == nil {
		return fmt.Errorf("MFT does not expose ICodecAPI")
	}
	if err := codecAPISetUI4(e.codecAPI, &codecAPIMeanBitRate, uint32(bps)); err != nil {
		return err
	}
	_ = codecAPISetUI4(e.codecAPI, &codecAPIMaxBitRate, uint32(bps*3/2))
	e.cfg.BitrateBps = bps
	e.cfg.MaxBitrateBps = bps * 3 / 2
	return nil
}

func (e *mftD3D11Encoder) ForceIDR() error {
	if e.closedFlag.Load() {
		return errEncoderClosed
	}
	// Mark atomically without acquiring e.mu or invoking COM from the RTCP
	// goroutine; Encode() applies CODECAPI_AVEncVideoForceKeyFrame once right
	// before ProcessInput on the encode goroutine.
	e.forceIDR.Store(true)
	return nil
}

func (e *mftD3D11Encoder) SetIntraRefresh(periodFrames int) error {
	if periodFrames < 0 {
		return fmt.Errorf("invalid intra-refresh period %d", periodFrames)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed || e.mft == nil {
		return errEncoderClosed
	}
	if e.codecAPI == nil {
		return fmt.Errorf("MFT does not expose ICodecAPI")
	}
	gop := uint32(gopSizeForPeriodicIntraRefresh(e.cfg.FPS, periodFrames, false))
	return codecAPISetUI4(e.codecAPI, &codecAPIGOPSize, gop)
}

func (e *mftD3D11Encoder) Encode(ctx context.Context, frame FrameSurface) (EncodedPacket, error) {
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
	if e.closed || e.mft == nil {
		return EncodedPacket{}, errEncoderClosed
	}

	texPtr := frame.NativeHandle()
	if texPtr == 0 {
		uploaded, err := e.uploadCPUFrameLocked(frame)
		if err != nil {
			return EncodedPacket{}, err
		}
		texPtr = uintptr(unsafe.Pointer(uploaded))
	}

	var buf *comObject
	hr, _, _ := procMFCreateDXGISurfBuffer.Call(uintptr(unsafe.Pointer(&iidID3D11Texture2D)), texPtr, 0, 0, uintptr(unsafe.Pointer(&buf)))
	if !hresultOK(hr) || buf == nil {
		return EncodedPacket{}, fmt.Errorf("MFCreateDXGISurfaceBuffer failed: 0x%08x", uint32(hr))
	}
	defer comRelease(buf)
	fw, fh := frame.Size()
	if fw <= 0 || fh <= 0 {
		fw, fh = e.cfg.Width, e.cfg.Height
	}
	setDXGISurfaceBufferLength(buf, fw, fh, frame.Format(), e.cfg.Chroma444)

	var sample *comObject
	hr, _, _ = procMFCreateSample.Call(uintptr(unsafe.Pointer(&sample)))
	if !hresultOK(hr) || sample == nil {
		return EncodedPacket{}, fmt.Errorf("MFCreateSample failed: 0x%08x", uint32(hr))
	}
	defer comRelease(sample)

	// IMFSample::AddBuffer (42), SetSampleTime (36), SetSampleDuration (38)
	_, _, _ = syscall.SyscallN(sample.vtbl[42], uintptr(unsafe.Pointer(sample)), uintptr(unsafe.Pointer(buf)))
	pts100ns := mfEncoderSampleTime100ns(e.frameIdx, e.cfg.FPS)
	dur100ns := mfEncoderSampleDuration100ns(e.cfg.FPS)
	fallbackPTS := time.Duration(pts100ns * 100)
	_, _, _ = syscall.SyscallN(sample.vtbl[36], uintptr(unsafe.Pointer(sample)), uintptr(pts100ns))
	_, _, _ = syscall.SyscallN(sample.vtbl[38], uintptr(unsafe.Pointer(sample)), uintptr(dur100ns))

	start := time.Now()
	if err := e.asyncDrv.waitNeedInput(ctx, 100*time.Millisecond, func() error {
		b, outPTS, k, derr := e.drainOutputLocked(fallbackPTS)
		if derr != nil {
			return derr
		}
		if len(b) > 0 {
			e.pendingOut.Push(b, outPTS, k)
		}
		return nil
	}, nil); err != nil {
		return EncodedPacket{}, err
	}

	if e.forceIDR.Swap(false) && e.codecAPI != nil {
		_ = codecAPISetUI4(e.codecAPI, &codecAPIForceKeyFrame, 1)
	}

	// Ensure all prior GPU writes (VideoProcessorBlt / staging CopyResource)
	// are flushed before the MFT encoder reads the D3D11 surface.
	flushD3D11Context(e.devCtx)

	// IMFTransform::ProcessInput is slot 24.
	hr, _, _ = syscall.SyscallN(e.mft.vtbl[24], uintptr(unsafe.Pointer(e.mft)), 0, uintptr(unsafe.Pointer(sample)), 0)
	if !hresultOK(hr) {
		return EncodedPacket{}, fmt.Errorf("MFT ProcessInput failed: 0x%08x", uint32(hr))
	}
	e.frameIdx++

	var haveOut bool
	var outErr error
	if e.pendingOut.Len() == 0 {
		haveOut, outErr = e.asyncDrv.waitHaveOutput(ctx, mfEncoderOutputWaitTimeout(e.cfg.FPS, e.hasEmittedOutput), nil)
	} else {
		haveOut, outErr = e.asyncDrv.tryConsumeHaveOutput(nil)
	}
	if outErr != nil {
		return EncodedPacket{}, outErr
	}
	for drained := 0; haveOut && drained < 8; drained++ {
		b, outPTS, k, derr := e.drainOutputLocked(fallbackPTS)
		if derr != nil {
			return EncodedPacket{}, derr
		}
		if len(b) > 0 {
			e.pendingOut.Push(b, outPTS, k)
		}
		if !e.asyncDrv.async {
			break
		}
		haveOut, outErr = e.asyncDrv.tryConsumeHaveOutput(nil)
		if outErr != nil {
			return EncodedPacket{}, outErr
		}
	}

	if queued, ok := e.pendingOut.Pop(); ok {
		e.hasEmittedOutput = true
		return EncodedPacket{
			Data:           queued.data,
			PTS:            queued.pts,
			IsKeyframe:     queued.isKeyframe,
			EncodeDuration: time.Since(start),
			Release:        func() {},
		}, nil
	}
	return EncodedPacket{
		PTS:            fallbackPTS,
		EncodeDuration: time.Since(start),
		Release:        func() {},
	}, nil
}

func (e *mftD3D11Encoder) drainOutputLocked(fallbackPTS time.Duration) ([]byte, time.Duration, bool, error) {
	var outSample *comObject
	if !e.outAllocated {
		hr, _, _ := procMFCreateSample.Call(uintptr(unsafe.Pointer(&outSample)))
		if !hresultOK(hr) || outSample == nil {
			return nil, fallbackPTS, false, fmt.Errorf("MFCreateSample(out) failed")
		}
		var outBuf *comObject
		hr, _, _ = procMFCreateMemoryBuffer.Call(uintptr(max(e.outBufSize, 1<<20)), uintptr(unsafe.Pointer(&outBuf)))
		if !hresultOK(hr) || outBuf == nil {
			comRelease(outSample)
			return nil, fallbackPTS, false, fmt.Errorf("MFCreateMemoryBuffer failed")
		}
		_, _, _ = syscall.SyscallN(outSample.vtbl[42], uintptr(unsafe.Pointer(outSample)), uintptr(unsafe.Pointer(outBuf)))
		comRelease(outBuf)
	}
	outData := mftOutputDataBuffer{Sample: outSample}
	var status uint32
	// IMFTransform::ProcessOutput is slot 25.
	hr, _, _ := syscall.SyscallN(e.mft.vtbl[25], uintptr(unsafe.Pointer(e.mft)), 0, 1, uintptr(unsafe.Pointer(&outData)), uintptr(unsafe.Pointer(&status)))
	comRelease(outData.Events)
	if uint32(hr) == mfErrTransformNeedMore {
		comRelease(outSample)
		return nil, fallbackPTS, false, nil
	}
	if !hresultOK(hr) {
		comRelease(outSample)
		return nil, fallbackPTS, false, fmt.Errorf("MFT ProcessOutput failed: 0x%08x", uint32(hr))
	}
	usedSample := outData.Sample
	if usedSample == nil {
		return nil, fallbackPTS, false, nil
	}
	defer comRelease(usedSample)

	outPTS := fallbackPTS
	var sampleTime100ns int64
	// IMFSample::GetSampleTime is slot 35.
	if stHR, _, _ := syscall.SyscallN(usedSample.vtbl[35], uintptr(unsafe.Pointer(usedSample)), uintptr(unsafe.Pointer(&sampleTime100ns))); hresultOK(stHR) && sampleTime100ns >= 0 {
		outPTS = time.Duration(sampleTime100ns * 100)
	}

	var cleanPoint uint32
	// IMFAttributes::GetUINT32 is slot 7.
	keyClean := windows.GUID{Data1: 0x9cdf01d8, Data2: 0xa0f0, Data3: 0x43ba, Data4: [8]byte{0xb0, 0x77, 0xea, 0xa0, 0x6c, 0xbd, 0x72, 0x8a}}
	_, _, _ = syscall.SyscallN(usedSample.vtbl[7], uintptr(unsafe.Pointer(usedSample)), uintptr(unsafe.Pointer(&keyClean)), uintptr(unsafe.Pointer(&cleanPoint)))

	var contig *comObject
	// IMFSample::ConvertToContiguousBuffer is slot 41.
	hr, _, _ = syscall.SyscallN(usedSample.vtbl[41], uintptr(unsafe.Pointer(usedSample)), uintptr(unsafe.Pointer(&contig)))
	if !hresultOK(hr) || contig == nil {
		return nil, outPTS, false, fmt.Errorf("ConvertToContiguousBuffer failed: 0x%08x", uint32(hr))
	}
	defer comRelease(contig)

	var ptr unsafe.Pointer
	var maxLen, curLen uint32
	// IMFMediaBuffer::Lock is slot 3, Unlock is slot 4.
	hr, _, _ = syscall.SyscallN(contig.vtbl[3], uintptr(unsafe.Pointer(contig)), uintptr(unsafe.Pointer(&ptr)), uintptr(unsafe.Pointer(&maxLen)), uintptr(unsafe.Pointer(&curLen)))
	if !hresultOK(hr) {
		return nil, outPTS, false, nil
	}
	defer syscall.SyscallN(contig.vtbl[4], uintptr(unsafe.Pointer(contig)))
	if ptr == nil || curLen == 0 {
		return nil, outPTS, false, nil
	}
	outBytes := make([]byte, curLen)
	copy(outBytes, unsafe.Slice((*byte)(ptr), curLen))
	return outBytes, outPTS, cleanPoint != 0, nil
}

func (e *mftD3D11Encoder) uploadCPUFrameLocked(frame FrameSurface) (*comObject, error) {
	return e.uploader.Upload(e.device, e.devCtx, frame)
}

func (e *mftD3D11Encoder) Close() error {
	e.closedFlag.Store(true)
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil
	}
	e.closed = true
	e.asyncDrv.Close()
	e.pendingOut.Reset()
	e.uploader.Close()
	comRelease(e.codecAPI)
	e.codecAPI = nil
	comRelease(e.mft)
	e.mft = nil
	comRelease(e.devMgr)
	e.devMgr = nil
	comRelease(e.devCtx)
	e.devCtx = nil
	comRelease(e.device)
	e.device = nil
	return nil
}

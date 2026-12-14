//go:build windows

package media

import (
	"context"
	"fmt"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type d3d11StagingCache struct {
	mu     sync.Mutex
	closed bool
	tex    *comObject
	w      uint32
	h      uint32
	fmt    uint32
}

// withStaging reuses a single D3D11_USAGE_STAGING texture across CPUPlanes()
// readbacks (e.g. while IME composition occludes the zero-copy child HWND),
// avoiding per-frame CreateTexture2D/Release GPU driver stalls. If the cache is
// nil or already closed (decoder torn down while a surface is still presented),
// it falls back to a one-shot staging texture on device.
func (c *d3d11StagingCache) withStaging(device *comObject, w, h, fmt uint32, fn func(stg *comObject) bool) bool {
	stgDesc := d3d11Texture2DDesc{
		Width:          w,
		Height:         h,
		MipLevels:      1,
		ArraySize:      1,
		Format:         fmt,
		SampleDesc:     dxgiSampleDesc{Count: 1},
		Usage:          d3d11UsageStaging,
		BindFlags:      0,
		CPUAccessFlags: d3d11CPUAccessRead,
		MiscFlags:      0,
	}
	if c == nil {
		stg, err := createD3D11Texture2D(device, &stgDesc)
		if err != nil {
			return false
		}
		defer comRelease(stg)
		return fn(stg)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		stg, err := createD3D11Texture2D(device, &stgDesc)
		if err != nil {
			return false
		}
		defer comRelease(stg)
		return fn(stg)
	}
	if c.tex == nil || c.w != w || c.h != h || c.fmt != fmt {
		stg, err := createD3D11Texture2D(device, &stgDesc)
		if err != nil {
			return false
		}
		comRelease(c.tex)
		c.tex = stg
		c.w = w
		c.h = h
		c.fmt = fmt
	}
	return fn(c.tex)
}

func (c *d3d11StagingCache) close() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.closed = true
	comRelease(c.tex)
	c.tex = nil
	c.w = 0
	c.h = 0
	c.fmt = 0
	c.mu.Unlock()
}

type d3d11DecodedSurface struct {
	mu        sync.Mutex
	tex       *comObject // Dedicated ArraySize=1 ID3D11Texture2D copied from decoder DPB subresource
	onRelease func()
	staging   *d3d11StagingCache
	device    *comObject
	devCtx    *comObject
	devGuard  *mfDXGIDeviceGuard
	width     int
	height    int
	format    PixelFormat
	fullRange bool
	bt601     bool
	pts       time.Duration
}

func (s *d3d11DecodedSurface) Size() (int, int)            { return s.width, s.height }
func (s *d3d11DecodedSurface) Format() PixelFormat         { return s.format }
func (s *d3d11DecodedSurface) Timestamp() time.Duration    { return s.pts }
func (s *d3d11DecodedSurface) DirtyRects() []DirtyRect     { return nil }
func (s *d3d11DecodedSurface) ColorMetadata() (bool, bool) { return s.fullRange, s.bt601 }

// LockDXGIDevice acquires the shared IMFDXGIDeviceManager lock so zero-copy
// presenters on the same D3D11 device never race MF's D3D11VA decode engine.
func (s *d3d11DecodedSurface) LockDXGIDevice() (func(), bool) {
	if s == nil {
		return nil, false
	}
	s.mu.Lock()
	guard := s.devGuard
	if guard != nil {
		guard.addRef()
	}
	s.mu.Unlock()
	if guard == nil {
		return nil, false
	}
	unlock, ok := guard.lock()
	guard.release()
	return unlock, ok
}

// RetainDXGIDeviceLocker returns a lightweight ref-counted DXGIDeviceLocker
// handle bound to the shared MF DXGI device (without pinning the frame texture)
// so presenters can also guard SetViewport/ResizeBuffers/CPU fallback uploads.
func (s *d3d11DecodedSurface) RetainDXGIDeviceLocker() (DXGIDeviceLocker, func()) {
	if s == nil {
		return nil, nil
	}
	s.mu.Lock()
	guard := s.devGuard
	if guard == nil {
		s.mu.Unlock()
		return nil, nil
	}
	locker, release := guard.retainLocker()
	s.mu.Unlock()
	return locker, release
}

func (s *d3d11DecodedSurface) NativeHandle() uintptr {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tex == nil {
		return 0
	}
	return uintptr(unsafe.Pointer(s.tex))
}

func (s *d3d11DecodedSurface) TextureHandle() uintptr { return s.NativeHandle() }

func (s *d3d11DecodedSurface) CPUPlanes() ([][]byte, []int, bool) {
	if s == nil {
		return nil, nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tex == nil || s.device == nil || s.devCtx == nil {
		return nil, nil, false
	}
	var desc d3d11Texture2DDesc
	_, _, _ = syscall.SyscallN(s.tex.vtbl[10], uintptr(unsafe.Pointer(s.tex)), uintptr(unsafe.Pointer(&desc)))
	if desc.Width == 0 || desc.Height == 0 {
		return nil, nil, false
	}
	visW := s.width
	visH := s.height
	if visW <= 0 || visW > int(desc.Width) {
		visW = int(desc.Width)
	}
	if visH <= 0 || visH > int(desc.Height) {
		visH = int(desc.Height)
	}
	if unlock, locked := s.devGuard.lock(); locked {
		defer unlock()
	}
	var planes [][]byte
	var strides []int
	ok := s.staging.withStaging(s.device, desc.Width, desc.Height, desc.Format, func(stg *comObject) bool {
		// ID3D11DeviceContext::CopySubresourceRegion is slot 46.
		_, _, _ = syscall.SyscallN(
			s.devCtx.vtbl[46],
			uintptr(unsafe.Pointer(s.devCtx)),
			uintptr(unsafe.Pointer(stg)), 0, 0, 0, 0,
			uintptr(unsafe.Pointer(s.tex)), 0, 0,
		)
		var mapped d3d11MappedSubresource
		hr, _, _ := syscall.SyscallN(s.devCtx.vtbl[14], uintptr(unsafe.Pointer(s.devCtx)), uintptr(unsafe.Pointer(stg)), 0, d3d11MapRead, 0, uintptr(unsafe.Pointer(&mapped)))
		if !hresultOK(hr) || mapped.PData == nil {
			return false
		}
		defer syscall.SyscallN(s.devCtx.vtbl[15], uintptr(unsafe.Pointer(s.devCtx)), uintptr(unsafe.Pointer(stg)), 0)

		texH := int(desc.Height)
		pitch := int(mapped.RowPitch)
		if desc.Format == dxgiFormatNV12 {
			visUVStride := 2 * ((visW + 1) / 2)
			if pitch < visW || pitch < visUVStride {
				return false
			}
			texUVH := (texH + 1) / 2
			visUVH := (visH + 1) / 2
			yBuf := make([]byte, visW*visH)
			uvBuf := make([]byte, visUVStride*visUVH)
			src := unsafe.Slice((*byte)(mapped.PData), pitch*(texH+texUVH))
			if !copyNV12VisibleFromMapped(yBuf, uvBuf, src, pitch, texH, visW, visH) {
				return false
			}
			planes = [][]byte{yBuf, uvBuf}
			strides = []int{visW, visUVStride}
			return true
		}
		rowBytes := visW * 4
		if pitch < rowBytes {
			return false
		}
		buf := make([]byte, rowBytes*visH)
		src := unsafe.Slice((*byte)(mapped.PData), pitch*texH)
		for y := 0; y < visH; y++ {
			copy(buf[y*rowBytes:(y+1)*rowBytes], src[y*pitch:y*pitch+rowBytes])
		}
		planes = [][]byte{buf}
		strides = []int{rowBytes}
		return true
	})
	return planes, strides, ok
}

func (s *d3d11DecodedSurface) Release() {
	if s == nil {
		return
	}
	s.mu.Lock()
	tex := s.tex
	onRelease := s.onRelease
	devCtx := s.devCtx
	device := s.device
	devGuard := s.devGuard
	s.tex = nil
	s.onRelease = nil
	s.staging = nil
	s.devCtx = nil
	s.device = nil
	s.devGuard = nil
	s.mu.Unlock()
	comRelease(tex)
	if onRelease != nil {
		onRelease()
	}
	devGuard.release()
	comRelease(devCtx)
	comRelease(device)
}

type d3d11VADecoder struct {
	mu             sync.Mutex
	cfg            DecoderConfig
	device         *comObject
	devCtx         *comObject
	devMgr         *comObject
	devGuard       *mfDXGIDeviceGuard
	resetToken     uint32
	mft            *comObject
	asyncDrv       mfAsyncDriver
	outFmt         PixelFormat
	outAllocated   bool
	outBufSize     uint32
	minAperture    *mfVideoArea
	geoAperture    *mfVideoArea
	mfFrameW       int
	mfFrameH       int
	colorFullRange bool
	colorBT601     bool
	outPool        decodedSlotPool[*comObject]
	staging        d3d11StagingCache
	closed         bool
}

func init() {
	platformVideoDecoderProbeFn = probeD3D11VADecoder
}

func probeD3D11VADecoder(cfg DecoderConfig) (string, error) {
	norm, err := normalizeDecoderConfig(cfg)
	if err != nil {
		return "", err
	}
	dec, err := newD3D11VADecoderWithPolicy(norm, d3d11VADecoderCLSIDPolicy, func(cand VideoDecoder) error {
		return smokeTestNativeDecoder(cand, norm.Codec, norm.Chroma444)
	})
	if err != nil || dec == nil {
		return "", err
	}
	backend := dec.Backend()
	_ = dec.Close()
	return backend, nil
}

func newD3D11VADecoder(cfg DecoderConfig) (VideoDecoder, error) {
	return newD3D11VADecoderWithPolicy(cfg, d3d11VADecoderCLSIDPolicy, nil)
}

func newD3D11VADecoderWithPolicy(cfg DecoderConfig, policy *mfDecoderCLSIDPolicy, validate func(VideoDecoder) error) (VideoDecoder, error) {
	subtype, ok := mfCodecSubtype(cfg.Codec)
	if !ok {
		return nil, ErrNativeUnavailable
	}
	outSub := mfVideoFormatNV12
	outFmt := PixelFormatNV12
	if cfg.Chroma444 {
		outSub = mfVideoFormatAYUV
		outFmt = PixelFormatAYUV
	}
	inInfo := mftRegisterTypeInfo{MajorType: mfMediaTypeVideo, Subtype: subtype}
	var outInfoPtr *mftRegisterTypeInfo
	if d3d11VADecoderUseOutputPrefilter(cfg.Chroma444) {
		outInfo := mftRegisterTypeInfo{MajorType: mfMediaTypeVideo, Subtype: outSub}
		outInfoPtr = &outInfo
	}

	// Create the shared D3D11 video device and DXGI device manager once, then
	// try every enumerated matching MFT (sync built-in DXVA, async vendor HW,
	// and Store-packaged local extensions) until one initializes (and passes
	// smoke decode when probing) end-to-end.
	if err := ensureMFStarted(); err != nil {
		return nil, err
	}
	device, devCtx, err := createD3D11Device(nil)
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
	hr, _, _ = syscall.SyscallN(devMgr.vtbl[7], uintptr(unsafe.Pointer(devMgr)), uintptr(unsafe.Pointer(device)), uintptr(resetToken))
	if !hresultOK(hr) {
		comRelease(devMgr)
		comRelease(devCtx)
		comRelease(device)
		return nil, fmt.Errorf("%w: ResetDevice failed: 0x%08x", ErrNativeUnavailable, uint32(hr))
	}
	devGuard := newMFDXGIDeviceGuard(devMgr)

	flags := d3d11VADecoderEnumFlags()
	attemptCandidateForPass := func(unfiltered bool) func(clsid string, mft *comObject) (VideoDecoder, error) {
		return func(clsid string, mft *comObject) (VideoDecoder, error) {
			return runMFTDecoderCandidateForPass(
				policy,
				cfg.Codec,
				cfg.Chroma444,
				clsid,
				unfiltered,
				func() (VideoDecoder, error) {
					if !mftIsD3D11Aware(mft) {
						return nil, fmt.Errorf("MF_SA_D3D11_AWARE=0")
					}
					asyncDrv, aerr := initAsyncMFT(mft)
					if aerr != nil {
						return nil, aerr
					}
					d3dHR, _, _ := syscall.SyscallN(mft.vtbl[23], uintptr(unsafe.Pointer(mft)), mftMsgSetD3DManager, uintptr(unsafe.Pointer(devMgr)))
					if !hresultOK(d3dHR) {
						asyncDrv.Close()
						return nil, fmt.Errorf("D3D11VA SET_D3D_MANAGER failed: 0x%08x", uint32(d3dHR))
					}
					cand := &d3d11VADecoder{
						cfg:        cfg,
						device:     device,
						devCtx:     devCtx,
						devMgr:     devMgr,
						devGuard:   devGuard,
						resetToken: resetToken,
						mft:        mft,
						asyncDrv:   asyncDrv,
						outFmt:     outFmt,
					}
					if cerr := cand.configureTypes(subtype, outSub); cerr != nil {
						cand.releaseLocalState()
						return nil, cerr
					}
					return cand, nil
				},
				validate,
				func(dec VideoDecoder) {
					// CRITICAL COM ownership: release ONLY candidate-local state
					// (outPool + asyncDrv). NEVER call dec.Close() here because
					// device/devCtx/devMgr/devGuard are shared across candidates and
					// tryEnumeratedMFTsWithCLSIDPolicy releases & shuts down mft.
					if d, ok := dec.(*d3d11VADecoder); ok {
						d.releaseLocalState()
					}
				},
			)
		}
	}
	var tryUnfiltered func() (VideoDecoder, error)
	if outInfoPtr != nil {
		// Some Store-packaged or vendor MFTs omit output subtypes in MFTEnumEx
		// registry metadata and only expose NV12 dynamically after SetInputType.
		tryUnfiltered = func() (VideoDecoder, error) {
			return tryEnumeratedMFTsWithCLSIDPolicy(mftCatVideoDecoder, flags, &inInfo, nil, policy, cfg.Codec, cfg.Chroma444, attemptCandidateForPass(true))
		}
	}
	dec, err := tryMFTDecoderPasses(
		outInfoPtr != nil && policy.shouldPreferUnfiltered(cfg.Codec, cfg.Chroma444),
		func() (VideoDecoder, error) {
			return tryEnumeratedMFTsWithCLSIDPolicy(mftCatVideoDecoder, flags, &inInfo, outInfoPtr, policy, cfg.Codec, cfg.Chroma444, attemptCandidateForPass(outInfoPtr == nil))
		},
		tryUnfiltered,
	)
	if err != nil {
		devGuard.release()
		comRelease(devMgr)
		comRelease(devCtx)
		comRelease(device)
		return nil, err
	}
	return dec, nil
}

func (d *d3d11VADecoder) configureTypes(inSub, outSub windows.GUID) error {
	if d.cfg.LowLatency {
		if api, qhr := comQueryInterface(d.mft, &iidICodecAPI); hresultOK(qhr) && api != nil {
			_ = codecAPISetBool(api, &codecAPILowLatencyMode, true)
			comRelease(api)
		}
		var mftAttrs *comObject
		hr, _, _ := syscall.SyscallN(d.mft.vtbl[8], uintptr(unsafe.Pointer(d.mft)), uintptr(unsafe.Pointer(&mftAttrs)))
		if hresultOK(hr) && mftAttrs != nil {
			_ = mfSetAttributeUINT32(mftAttrs, &mfLowLatencyAttr, 1)
			comRelease(mftAttrs)
		}
	}

	var inType *comObject
	hr, _, _ := procMFCreateMediaType.Call(uintptr(unsafe.Pointer(&inType)))
	if !hresultOK(hr) || inType == nil {
		return fmt.Errorf("%w: MFCreateMediaType failed", ErrNativeUnavailable)
	}
	defer comRelease(inType)
	_ = mfSetAttributeGUID(inType, &mfMTMajorType, &mfMediaTypeVideo)
	_ = mfSetAttributeGUID(inType, &mfMTSubtype, &inSub)
	if d.cfg.Width > 0 && d.cfg.Height > 0 {
		_ = mfSetAttributeUINT64(inType, &mfMTFrameSize, uint32(d.cfg.Width), uint32(d.cfg.Height))
	}
	_ = mfSetAttributeUINT32(inType, &mfMTInterlaceMode, 2)
	hr, _, _ = syscall.SyscallN(d.mft.vtbl[15], uintptr(unsafe.Pointer(d.mft)), 0, uintptr(unsafe.Pointer(inType)), 0)
	if !hresultOK(hr) {
		return fmt.Errorf("%w: D3D11VA SetInputType failed: 0x%08x", ErrNativeUnavailable, uint32(hr))
	}

	if err := d.selectOutputType(outSub); err != nil {
		return err
	}
	_, _, _ = syscall.SyscallN(d.mft.vtbl[23], uintptr(unsafe.Pointer(d.mft)), mftMsgNotifyBeginStream, 0)
	_, _, _ = syscall.SyscallN(d.mft.vtbl[23], uintptr(unsafe.Pointer(d.mft)), mftMsgNotifyStartOfStrm, 0)
	return nil
}

func (d *d3d11VADecoder) selectOutputType(preferred windows.GUID) error {
	var checked uint32
	var lastSetHR uintptr
	for idx := uint32(0); idx < 64; idx++ {
		var mt *comObject
		hr, _, _ := syscall.SyscallN(d.mft.vtbl[14], uintptr(unsafe.Pointer(d.mft)), 0, uintptr(idx), uintptr(unsafe.Pointer(&mt)))
		if !hresultOK(hr) || mt == nil {
			break
		}
		checked++
		var sub windows.GUID
		_, _, _ = syscall.SyscallN(mt.vtbl[10], uintptr(unsafe.Pointer(mt)), uintptr(unsafe.Pointer(&mfMTSubtype)), uintptr(unsafe.Pointer(&sub)))
		if sub == preferred {
			hr, _, _ = syscall.SyscallN(d.mft.vtbl[16], uintptr(unsafe.Pointer(d.mft)), 0, uintptr(unsafe.Pointer(mt)), 0)
			if hresultOK(hr) {
				// Query display aperture metadata from IMFTransform::GetOutputCurrentType
				// (vtbl[18], where AV1/HEVC MFTs finalize bitstream apertures) with
				// fallback to the accepted available type mt so 1920x1088 macroblock-
				// aligned textures report their true 1920x1080 visible aperture.
				d.minAperture = nil
				d.geoAperture = nil
				d.mfFrameW = 0
				d.mfFrameH = 0
				d.colorFullRange = false
				d.colorBT601 = false
				var gotMatrix, gotRange bool
				var curMT *comObject
				if d.mft.vtbl[18] != 0 {
					hrCur, _, _ := syscall.SyscallN(d.mft.vtbl[18], uintptr(unsafe.Pointer(d.mft)), 0, uintptr(unsafe.Pointer(&curMT)))
					if !hresultOK(hrCur) {
						comRelease(curMT)
						curMT = nil
					}
				}
				for _, srcMT := range []*comObject{curMT, mt} {
					if srcMT == nil {
						continue
					}
					if d.minAperture == nil {
						if area, ok := mfGetAttributeVideoArea(srcMT, &mfMTMinimumDisplayAperture); ok {
							d.minAperture = area
						}
					}
					if d.geoAperture == nil {
						if area, ok := mfGetAttributeVideoArea(srcMT, &mfMTGeometricAperture); ok {
							d.geoAperture = area
						}
					}
					if d.mfFrameW == 0 || d.mfFrameH == 0 {
						if fw, fh, ok := mfGetAttributeUINT64(srcMT, &mfMTFrameSize); ok && fw > 0 && fh > 0 {
							d.mfFrameW = int(fw)
							d.mfFrameH = int(fh)
						}
					}
					if !gotMatrix {
						if mat, ok := mfGetAttributeUINT32(srcMT, &mfMTYUVMatrix); ok && mat != 0 {
							gotMatrix = true
							d.colorBT601 = mat == mfVideoTransferMatrixBT601
						}
					}
					if !gotRange {
						if rng, ok := mfGetAttributeUINT32(srcMT, &mfMTVideoNominalRange); ok && rng != 0 {
							gotRange = true
							d.colorFullRange = rng == mfNominalRange0_255
						}
					}
				}
				comRelease(curMT)
				comRelease(mt)
				var outInfo mftOutputStreamInfo
				hr2, _, _ := syscall.SyscallN(d.mft.vtbl[7], uintptr(unsafe.Pointer(d.mft)), 0, uintptr(unsafe.Pointer(&outInfo)))
				if hresultOK(hr2) {
					d.outAllocated = mftOutputStreamSelfAllocates(outInfo.Flags)
					d.outBufSize = outInfo.Size
				}
				return nil
			}
			comRelease(mt)
			lastSetHR = hr
			continue
		}
		comRelease(mt)
	}
	if lastSetHR != 0 {
		return fmt.Errorf("%w: D3D11VA SetOutputType failed (checked=%d hr=0x%08x)", ErrNativeUnavailable, checked, uint32(lastSetHR))
	}
	return fmt.Errorf("%w: D3D11VA decoder output subtype unavailable (checked=%d)", ErrNativeUnavailable, checked)
}

func (d *d3d11VADecoder) Backend() string { return "d3d11va" }

func (d *d3d11VADecoder) preferredOutSub() windows.GUID {
	if d.cfg.Chroma444 {
		return mfVideoFormatAYUV
	}
	return mfVideoFormatNV12
}

func (d *d3d11VADecoder) Decode(ctx context.Context, accessUnit []byte, pts time.Duration, isKeyframe bool) ([]DecodedSurface, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	if len(accessUnit) == 0 {
		return nil, nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed || d.mft == nil {
		return nil, errDecoderClosed
	}

	var buf *comObject
	hr, _, _ := procMFCreateMemoryBuffer.Call(uintptr(len(accessUnit)), uintptr(unsafe.Pointer(&buf)))
	if !hresultOK(hr) || buf == nil {
		return nil, fmt.Errorf("MFCreateMemoryBuffer failed: 0x%08x", uint32(hr))
	}
	defer comRelease(buf)

	var ptr unsafe.Pointer
	var maxLen, curLen uint32
	hr, _, _ = syscall.SyscallN(buf.vtbl[3], uintptr(unsafe.Pointer(buf)), uintptr(unsafe.Pointer(&ptr)), uintptr(unsafe.Pointer(&maxLen)), uintptr(unsafe.Pointer(&curLen)))
	if !hresultOK(hr) {
		return nil, fmt.Errorf("IMFMediaBuffer.Lock failed: 0x%08x", uint32(hr))
	}
	if ptr == nil || int(maxLen) < len(accessUnit) {
		_, _, _ = syscall.SyscallN(buf.vtbl[4], uintptr(unsafe.Pointer(buf)))
		return nil, fmt.Errorf("IMFMediaBuffer.Lock returned short buffer (%d < %d)", maxLen, len(accessUnit))
	}
	copy(unsafe.Slice((*byte)(ptr), len(accessUnit)), accessUnit)
	_, _, _ = syscall.SyscallN(buf.vtbl[4], uintptr(unsafe.Pointer(buf)))
	_, _, _ = syscall.SyscallN(buf.vtbl[6], uintptr(unsafe.Pointer(buf)), uintptr(len(accessUnit)))

	var sample *comObject
	hr, _, _ = procMFCreateSample.Call(uintptr(unsafe.Pointer(&sample)))
	if !hresultOK(hr) || sample == nil {
		return nil, fmt.Errorf("MFCreateSample failed: 0x%08x", uint32(hr))
	}
	defer comRelease(sample)
	_, _, _ = syscall.SyscallN(sample.vtbl[42], uintptr(unsafe.Pointer(sample)), uintptr(unsafe.Pointer(buf)))
	_, _, _ = syscall.SyscallN(sample.vtbl[36], uintptr(unsafe.Pointer(sample)), uintptr(pts.Nanoseconds()/100))

	outSub := d.preferredOutSub()
	var out []DecodedSurface
	onStreamChange := func() error { return d.selectOutputType(outSub) }
	if err := d.asyncDrv.waitNeedInput(ctx, 100*time.Millisecond, func() error {
		surfs, perr := d.drainOneAsyncOutputLocked(ctx, pts, outSub, onStreamChange, false)
		if perr != nil {
			return perr
		}
		out = append(out, surfs...)
		return nil
	}, onStreamChange); err != nil {
		releaseDecodedSurfaces(out)
		return nil, err
	}

	hr, _, _ = syscall.SyscallN(d.mft.vtbl[24], uintptr(unsafe.Pointer(d.mft)), 0, uintptr(unsafe.Pointer(sample)), 0)
	if !hresultOK(hr) {
		releaseDecodedSurfaces(out)
		return nil, fmt.Errorf("D3D11VA ProcessInput failed: 0x%08x", uint32(hr))
	}

	more, err := d.drainDecodedOutputsLocked(ctx, pts)
	if err != nil {
		releaseDecodedSurfaces(out)
		return nil, err
	}
	return append(out, more...), nil
}

func (d *d3d11VADecoder) drainOneAsyncOutputLocked(
	ctx context.Context,
	pts time.Duration,
	outSub windows.GUID,
	onStreamChange func() error,
	allowWaitFollowUp bool,
) ([]DecodedSurface, error) {
	var waitFn func() (bool, error)
	if allowWaitFollowUp {
		waitFn = func() (bool, error) {
			return d.asyncDrv.waitHaveOutput(ctx, 20*time.Millisecond, onStreamChange)
		}
	}
	return drainAsyncMFTOutputStep(
		func(allowBenignUnexpected bool) (mftOutputStep, error) {
			return d.processOneOutputLocked(pts, outSub, allowBenignUnexpected)
		},
		func() (bool, error) {
			return d.asyncDrv.tryConsumeHaveOutput(onStreamChange)
		},
		waitFn,
	)
}

func (d *d3d11VADecoder) drainDecodedOutputsLocked(ctx context.Context, pts time.Duration) ([]DecodedSurface, error) {
	var out []DecodedSurface
	outSub := d.preferredOutSub()
	onStreamChange := func() error { return d.selectOutputType(outSub) }

	if d.asyncDrv.async {
		ready, err := d.asyncDrv.waitHaveOutput(ctx, 20*time.Millisecond, onStreamChange)
		if err != nil {
			return nil, err
		}
		for ready {
			surfs, err := d.drainOneAsyncOutputLocked(ctx, pts, outSub, onStreamChange, true)
			if err != nil {
				releaseDecodedSurfaces(out)
				return nil, err
			}
			out = append(out, surfs...)
			ready, err = d.asyncDrv.tryConsumeHaveOutput(onStreamChange)
			if err != nil {
				releaseDecodedSurfaces(out)
				return nil, err
			}
		}
		return out, nil
	}

	for {
		step, err := d.processOneOutputLocked(pts, outSub, false)
		if err != nil {
			releaseDecodedSurfaces(out)
			return nil, err
		}
		if step.surface != nil {
			out = append(out, step.surface)
		}
		if !step.more {
			break
		}
	}
	return out, nil
}

func (d *d3d11VADecoder) processOneOutputLocked(pts time.Duration, outSub windows.GUID, allowBenignUnexpected bool) (mftOutputStep, error) {
	var outSample *comObject
	if !d.outAllocated {
		hr, _, _ := procMFCreateSample.Call(uintptr(unsafe.Pointer(&outSample)))
		if !hresultOK(hr) || outSample == nil {
			return mftOutputStep{}, fmt.Errorf("MFCreateSample(out) failed: 0x%08x", uint32(hr))
		}
		var outBuf *comObject
		bufSize := max(d.outBufSize, 1<<20)
		hr, _, _ = procMFCreateMemoryBuffer.Call(uintptr(bufSize), uintptr(unsafe.Pointer(&outBuf)))
		if !hresultOK(hr) || outBuf == nil {
			comRelease(outSample)
			return mftOutputStep{}, fmt.Errorf("MFCreateMemoryBuffer(out) failed: 0x%08x", uint32(hr))
		}
		_, _, _ = syscall.SyscallN(outSample.vtbl[42], uintptr(unsafe.Pointer(outSample)), uintptr(unsafe.Pointer(outBuf)))
		comRelease(outBuf)
	}
	outData := mftOutputDataBuffer{Sample: outSample}
	var status uint32
	hr, _, _ := syscall.SyscallN(d.mft.vtbl[25], uintptr(unsafe.Pointer(d.mft)), 0, 1, uintptr(unsafe.Pointer(&outData)), uintptr(unsafe.Pointer(&status)))
	comRelease(outData.Events)
	if uint32(hr) == mfErrTransformStreamChg {
		comRelease(outSample)
		if err := d.selectOutputType(outSub); err != nil {
			return mftOutputStep{}, err
		}
		return mftOutputStep{streamChanged: true, more: true}, nil
	}
	if uint32(hr) == mfErrTransformNeedMore || (allowBenignUnexpected && uint32(hr) == mfErrUnexpected) {
		comRelease(outSample)
		return mftOutputStep{}, nil
	}
	if !hresultOK(hr) {
		comRelease(outSample)
		return mftOutputStep{}, fmt.Errorf("D3D11VA ProcessOutput failed: 0x%08x", uint32(hr))
	}
	used := outData.Sample
	if used == nil {
		comRelease(outSample)
		return mftOutputStep{}, nil
	}
	surf, err := d.extractTextureSurface(used, pts)
	comRelease(used)
	if outSample != nil && outSample != used {
		comRelease(outSample)
	}
	if err != nil {
		return mftOutputStep{}, err
	}
	return mftOutputStep{surface: surf, more: true}, nil
}

func (d *d3d11VADecoder) extractTextureSurface(sample *comObject, pts time.Duration) (DecodedSurface, error) {
	var buf *comObject
	hr, _, _ := syscall.SyscallN(sample.vtbl[40], uintptr(unsafe.Pointer(sample)), 0, uintptr(unsafe.Pointer(&buf)))
	if !hresultOK(hr) || buf == nil {
		return nil, fmt.Errorf("D3D11VA output sample GetBufferByIndex failed: 0x%08x", uint32(hr))
	}
	defer comRelease(buf)

	dxgiBuf, qhr := comQueryInterface(buf, &iidIMFDXGIBuffer)
	if !hresultOK(qhr) || dxgiBuf == nil {
		return nil, fmt.Errorf("D3D11VA output sample missing IMFDXGIBuffer (hr=0x%08x)", uint32(qhr))
	}
	defer comRelease(dxgiBuf)

	var tex *comObject
	// IMFDXGIBuffer::GetResource is slot 3; GetSubresourceIndex is slot 4.
	hr, _, _ = syscall.SyscallN(dxgiBuf.vtbl[3], uintptr(unsafe.Pointer(dxgiBuf)), uintptr(unsafe.Pointer(&iidID3D11Texture2D)), uintptr(unsafe.Pointer(&tex)))
	if !hresultOK(hr) || tex == nil {
		return nil, fmt.Errorf("D3D11VA IMFDXGIBuffer::GetResource failed: 0x%08x", uint32(hr))
	}
	defer comRelease(tex)

	var subIdx uint32
	_, _, _ = syscall.SyscallN(dxgiBuf.vtbl[4], uintptr(unsafe.Pointer(dxgiBuf)), uintptr(unsafe.Pointer(&subIdx)))

	var desc d3d11Texture2DDesc
	_, _, _ = syscall.SyscallN(tex.vtbl[10], uintptr(unsafe.Pointer(tex)), uintptr(unsafe.Pointer(&desc)))
	if desc.Width == 0 || desc.Height == 0 {
		return nil, fmt.Errorf("D3D11VA decoded texture has invalid dimensions %dx%d", desc.Width, desc.Height)
	}

	// Copy the single decoded slice into a pooled ArraySize=1 texture so the
	// DPB texture-array slot returns to the decoder pool immediately, callers
	// (presenter + CPUPlanes) always see subresource 0, and 120fps 4:4:4 decode
	// avoids per-frame 8MB VRAM CreateTexture2D/Release churn.
	createDecodedTex := func() (*comObject, error) {
		var lastErr error
		for _, bindFlags := range d3d11DecodedTextureBindFlagsOrder(desc.Format) {
			copyDesc := d3d11Texture2DDesc{
				Width:      desc.Width,
				Height:     desc.Height,
				MipLevels:  1,
				ArraySize:  1,
				Format:     desc.Format,
				SampleDesc: dxgiSampleDesc{Count: 1},
				Usage:      d3d11UsageDefault,
				BindFlags:  bindFlags,
			}
			t, err := createD3D11Texture2D(d.device, &copyDesc)
			if err == nil && t != nil {
				return t, nil
			}
			comRelease(t)
			lastErr = err
		}
		if lastErr == nil {
			lastErr = fmt.Errorf("CreateTexture2D failed for format %d", desc.Format)
		}
		return nil, lastErr
	}
	var ownedTex *comObject
	var onRelease func()
	if err := d.outPool.ensure(desc.Width, desc.Height, desc.Format, d3d11DecodedPoolSize, createDecodedTex, comRelease); err == nil {
		if pooledTex, rel, ok := d.outPool.acquire(); ok && pooledTex != nil {
			comAddRef(pooledTex)
			ownedTex = pooledTex
			onRelease = rel
		}
	}
	if ownedTex == nil {
		var err error
		ownedTex, err = createDecodedTex()
		if err != nil {
			return nil, fmt.Errorf("D3D11VA decoded texture copy allocation failed: %w", err)
		}
	}
	if unlock, locked := d.devGuard.lock(); locked {
		_, _, _ = syscall.SyscallN(
			d.devCtx.vtbl[46],
			uintptr(unsafe.Pointer(d.devCtx)),
			uintptr(unsafe.Pointer(ownedTex)), 0, 0, 0, 0,
			uintptr(unsafe.Pointer(tex)), uintptr(subIdx), 0,
		)
		flushD3D11Context(d.devCtx)
		unlock()
	} else {
		_, _, _ = syscall.SyscallN(
			d.devCtx.vtbl[46],
			uintptr(unsafe.Pointer(d.devCtx)),
			uintptr(unsafe.Pointer(ownedTex)), 0, 0, 0, 0,
			uintptr(unsafe.Pointer(tex)), uintptr(subIdx), 0,
		)
		flushD3D11Context(d.devCtx)
	}

	visW, visH := resolveMFDisplayAperture(d.minAperture, d.geoAperture, d.mfFrameW, d.mfFrameH, d.cfg.Width, d.cfg.Height, int(desc.Width), int(desc.Height))
	comAddRef(d.device)
	comAddRef(d.devCtx)
	d.devGuard.addRef()
	return &d3d11DecodedSurface{
		tex:       ownedTex,
		onRelease: onRelease,
		staging:   &d.staging,
		device:    d.device,
		devCtx:    d.devCtx,
		devGuard:  d.devGuard,
		width:     visW,
		height:    visH,
		format:    d.outFmt,
		fullRange: d.colorFullRange,
		bt601:     d.colorBT601,
		pts:       pts,
	}, nil
}

func releaseDecodedSurfaces(surfaces []DecodedSurface) {
	for _, s := range surfaces {
		if s != nil {
			s.Release()
		}
	}
}

// Drain sends MFT_MESSAGE_COMMAND_DRAIN and collects any decoded frames still
// buffered inside the MFT DPB or async GPU pipeline (critical for single-frame
// ProbeNativeDecoder smoke tests where cold GPU init exceeds the 1ms live-stream
// NeedInput grace window or the MFT buffers frames until drain).
func (d *d3d11VADecoder) Drain(ctx context.Context) ([]DecodedSurface, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed || d.mft == nil {
		return nil, errDecoderClosed
	}

	_, _, _ = syscall.SyscallN(d.mft.vtbl[23], uintptr(unsafe.Pointer(d.mft)), mftMsgCommandDrain, 0)
	outSub := d.preferredOutSub()
	onStreamChange := func() error { return d.selectOutputType(outSub) }

	if d.asyncDrv.async {
		return drainAsyncMFTUntilComplete(
			func(hasSurface bool) (bool, bool, error) {
				wait := 500 * time.Millisecond
				if hasSurface {
					wait = 20 * time.Millisecond
				}
				return d.asyncDrv.waitDrainHaveOutput(ctx, wait, onStreamChange)
			},
			func() ([]DecodedSurface, error) {
				return d.drainOneAsyncOutputLocked(ctx, 0, outSub, onStreamChange, true)
			},
		)
	}

	var out []DecodedSurface
	for stepIdx := 0; stepIdx < maxAsyncMFTDrainSteps; stepIdx++ {
		step, err := d.processOneOutputLocked(0, outSub, false)
		if err != nil {
			releaseDecodedSurfaces(out)
			return nil, err
		}
		if step.surface != nil {
			out = append(out, step.surface)
		}
		if !step.more {
			break
		}
	}
	return out, nil
}

func (d *d3d11VADecoder) Reset() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed || d.mft == nil {
		return errDecoderClosed
	}
	_, _, _ = syscall.SyscallN(d.mft.vtbl[23], uintptr(unsafe.Pointer(d.mft)), mftMsgCommandFlush, 0)
	d.asyncDrv.Reset()
	if d.asyncDrv.async {
		// Async MFTs require NOTIFY_START_OF_STREAM after COMMAND_FLUSH to
		// resume emitting METransformNeedInput events.
		_, _, _ = syscall.SyscallN(d.mft.vtbl[23], uintptr(unsafe.Pointer(d.mft)), mftMsgNotifyStartOfStrm, 0)
	}
	return nil
}

// releaseLocalState releases ONLY candidate-local state (pooled textures and
// async event generator) and detaches the candidate MFT from the shared DXGI
// device manager without releasing shared device/context/manager or mft
// (tryEnumeratedMFTsWithCLSIDPolicy releases and shuts down mft).
func (d *d3d11VADecoder) releaseLocalState() {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closed = true
	if d.mft != nil && d.mft.vtbl != nil && d.mft.vtbl[23] != 0 {
		_, _, _ = syscall.SyscallN(d.mft.vtbl[23], uintptr(unsafe.Pointer(d.mft)), mftMsgCommandFlush, 0)
		_, _, _ = syscall.SyscallN(d.mft.vtbl[23], uintptr(unsafe.Pointer(d.mft)), mftMsgSetD3DManager, 0)
	}
	d.outPool.clear(comRelease)
	d.staging.close()
	d.asyncDrv.Close()
	d.mft = nil
	d.devGuard = nil
	d.devMgr = nil
	d.devCtx = nil
	d.device = nil
}

func (d *d3d11VADecoder) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil
	}
	d.closed = true
	d.outPool.clear(comRelease)
	d.staging.close()
	d.asyncDrv.Close()
	comRelease(d.mft)
	d.mft = nil
	d.devGuard.release()
	d.devGuard = nil
	comRelease(d.devMgr)
	d.devMgr = nil
	comRelease(d.devCtx)
	d.devCtx = nil
	comRelease(d.device)
	d.device = nil
	return nil
}

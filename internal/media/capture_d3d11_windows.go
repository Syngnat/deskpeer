//go:build windows

package media

import (
	"context"
	"errors"
	"fmt"
	"image"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const d3d11CapturePoolSize = 6

type d3d11CapturePoolSlot struct {
	tex     *comObject
	outView *comObject
	inUse   atomic.Bool
}

// D3D11CaptureOptions configures a zero-copy D3D11CaptureStream.
type D3D11CaptureOptions struct {
	DisplayIndex int
	Bounds       image.Rectangle // Optional DesktopCoordinates to match specific monitor
	OutputWidth  int             // Optional scaled output width (0 = native monitor width)
	OutputHeight int             // Optional scaled output height (0 = native monitor height)
	FPS          int             // Optional target FPS for D3D11 video processor (0 = 60)
	HideCursor   bool
	Chroma444    bool
}

// D3D11CaptureStream duplicates a Windows desktop output via DXGI and converts
// BGRA frames into GPU-resident NV12 or AYUV ID3D11Texture2D surfaces via
// ID3D11VideoContext::VideoProcessorBlt without CPU pixel readback.
type D3D11CaptureStream struct {
	Width   int
	Height  int
	Format  PixelFormat
	Desktop string

	srcBounds   image.Rectangle
	srcWidth    int
	srcHeight   int
	adapterName string
	outputName  string

	mu                 sync.Mutex
	device             *comObject
	devCtx             *comObject
	dupl               *comObject
	videoDev           *comObject
	videoCtx           *comObject
	videoCtx1          *comObject
	vpEnum             *comObject
	vp                 *comObject
	bgraTex            *comObject
	bgraInView         *comObject
	cursorTex          *comObject
	cursorView         *comObject
	cursorComp         d3d11CursorCompositor
	probeStaging       *comObject
	probeStagingUsedAt time.Time
	nv12Staging        [2]*comObject
	nv12StagingIdx     int
	outPool            []d3d11CapturePoolSlot
	poolIdx            int

	hideCursor      bool
	chroma444       bool
	fps             int
	hasFrame        bool
	metaBuf         []byte
	pointerBuf      []byte
	cursorBGRA      []byte
	ptrInfo         dxgiOutDuplPointerShapeInfo
	ptrX, ptrY      int
	ptrW, ptrH      int
	ptrVisible      bool
	hasPointer      bool
	seenDXGIVisible bool
	fallbackVisible bool
	fallbackX       int
	fallbackY       int
	win32Cursor           d3d11Win32CursorCache
	staleDXGIPtr          d3d11StaleDXGIPointerTracker
	lastWin32CursorMoveAt time.Time
	queryCursorFn         func() (d3d11Win32CursorInfo, bool)

	reqCh                   chan *d3d11ReadReq
	nv12ReqCh               chan *d3d11NV12ReadReq
	probeCh                 chan *d3d11BlackProbeReq
	closeCh                 chan struct{}
	workerDone              chan struct{}
	closed                  atomic.Bool
	hideCursorAtomic        atomic.Bool
	cursorToggleEmitPending atomic.Bool
	deviceHandle            atomic.Uintptr
	lastFrameMaskedOut      atomic.Bool
	acquireWaitTimeouts atomic.Uint64
	acquireZeroPresent  atomic.Uint64
	acquireEmitted      atomic.Uint64
}

type d3d11ReadReq struct {
	timeoutMs uint32
	surface   FrameSurface
	err       error
	done      chan struct{}
}

type d3d11NV12ReadReq struct {
	out          []byte
	timeoutMs    uint32
	planarYUV420 bool
	got          bool
	err          error
	done         chan struct{}
}

type d3d11BlackProbeReq struct {
	isBlack bool
	ok      bool
	done    chan struct{}
}

type d3d11FrameSurface struct {
	mu        sync.Mutex
	tex       *comObject
	onRelease func()
	width     int
	height    int
	format    PixelFormat
	pts       time.Duration
	rects     []DirtyRect
}

func (s *d3d11FrameSurface) Size() (int, int)         { return s.width, s.height }
func (s *d3d11FrameSurface) Format() PixelFormat      { return s.format }
func (s *d3d11FrameSurface) Timestamp() time.Duration { return s.pts }
func (s *d3d11FrameSurface) DirtyRects() []DirtyRect  { return s.rects }
func (s *d3d11FrameSurface) NativeHandle() uintptr {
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
func (s *d3d11FrameSurface) CPUPlanes() ([][]byte, []int, bool) { return nil, nil, false }
func (s *d3d11FrameSurface) Release() {
	if s == nil {
		return
	}
	s.mu.Lock()
	tex := s.tex
	onRelease := s.onRelease
	s.tex = nil
	s.onRelease = nil
	s.mu.Unlock()
	comRelease(tex)
	if onRelease != nil {
		onRelease()
	}
}

// StartD3D11CaptureStream initializes zero-copy DXGI + VideoProcessorBlt
// capture for displayIndex on a LockOSThread worker attached to the active
// input desktop (supporting LocalSystem Default/Winlogon/UAC switching per L-037).
func StartD3D11CaptureStream(displayIndex int, hideCursor, chroma444 bool) (*D3D11CaptureStream, error) {
	return StartD3D11CaptureStreamWithOptions(D3D11CaptureOptions{
		DisplayIndex: displayIndex,
		HideCursor:   hideCursor,
		Chroma444:    chroma444,
	})
}

// StartD3D11CaptureStreamWithOptions initializes zero-copy DXGI +
// VideoProcessorBlt capture with explicit monitor bounds matching and optional
// GPU scaling to OutputWidth x OutputHeight.
func StartD3D11CaptureStreamWithOptions(opts D3D11CaptureOptions) (*D3D11CaptureStream, error) {
	if err := procD3D11CreateDevice.Find(); err != nil {
		return nil, fmt.Errorf("%w: d3d11.dll unavailable: %v", ErrNativeUnavailable, err)
	}
	outFmt := PixelFormatNV12
	if opts.Chroma444 {
		outFmt = PixelFormatAYUV
	}
	s := &D3D11CaptureStream{
		Format:     outFmt,
		hideCursor: opts.HideCursor,
		chroma444:  opts.Chroma444,
		fps:        opts.FPS,
		reqCh:      make(chan *d3d11ReadReq),
		nv12ReqCh:  make(chan *d3d11NV12ReadReq),
		probeCh:    make(chan *d3d11BlackProbeReq),
		closeCh:    make(chan struct{}),
		workerDone: make(chan struct{}),
	}
	s.hideCursorAtomic.Store(opts.HideCursor)
	initDone := make(chan error, 1)
	go s.runWorker(opts, initDone)
	if err := <-initDone; err != nil {
		<-s.workerDone
		return nil, err
	}
	return s, nil
}

// SetHideCursor updates remote cursor compositing live without tearing down
// IDXGIOutputDuplication or resetting downstream NVENC / MFT encoders.
func (s *D3D11CaptureStream) SetHideCursor(hide bool) {
	if s == nil {
		return
	}
	if s.hideCursorAtomic.Swap(hide) != hide {
		s.cursorToggleEmitPending.Store(true)
	}
}

// DeviceHandle returns the underlying *ID3D11Device pointer so encoders can
// share the same D3D11 device for zero-copy texture registration.
func (s *D3D11CaptureStream) DeviceHandle() uintptr {
	if s == nil {
		return 0
	}
	return s.deviceHandle.Load()
}

// ProtectedContentMaskedOut reports whether the most recently acquired DXGI
// frame flagged ProtectedContentMaskedOut != 0 (e.g. WDA_EXCLUDEFROMCAPTURE
// blackout fallback or DRM-masked output).
func (s *D3D11CaptureStream) ProtectedContentMaskedOut() bool {
	if s == nil {
		return false
	}
	return s.lastFrameMaskedOut.Load()
}

// Diagnostics returns a concise summary of the bound DXGI adapter/output and
// AcquireNextFrame outcome counters for first-frame timeout troubleshooting.
func (s *D3D11CaptureStream) Diagnostics() string {
	if s == nil {
		return ""
	}
	return fmt.Sprintf("adapter=%q output=%q bounds=%dx%d timeouts=%d zeroPresent=%d emitted=%d",
		s.adapterName, s.outputName, s.srcWidth, s.srcHeight,
		s.acquireWaitTimeouts.Load(), s.acquireZeroPresent.Load(), s.acquireEmitted.Load())
}

// SampleLastFrameMostlyBlack performs an on-demand 16x16 grid black-frame
// sample of the latest captured desktop BGRA texture on the worker thread.
// Only invoked while the privacy curtain guard requires sampling.
func (s *D3D11CaptureStream) SampleLastFrameMostlyBlack(ctx context.Context) (bool, bool) {
	if s == nil || s.closed.Load() {
		return false, false
	}
	if ctx != nil && ctx.Err() != nil {
		return false, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed.Load() {
		return false, false
	}
	req := &d3d11BlackProbeReq{done: make(chan struct{})}
	select {
	case s.probeCh <- req:
	case <-s.closeCh:
		return false, false
	}
	<-req.done
	return req.isBlack, req.ok
}

func (s *D3D11CaptureStream) ReadSurface(ctx context.Context, timeoutMs uint32) (FrameSurface, error) {
	if s == nil || s.closed.Load() {
		return nil, errors.New("D3D11 capture stream closed")
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed.Load() {
		return nil, errors.New("D3D11 capture stream closed")
	}
	req := &d3d11ReadReq{timeoutMs: timeoutMs, done: make(chan struct{})}
	select {
	case s.reqCh <- req:
	case <-s.closeCh:
		return nil, errors.New("D3D11 capture stream closed")
	}
	// Once handed to the worker, always wait for completion so any produced COM
	// surface is either returned to the caller or cleanly released on close.
	<-req.done
	if s.closed.Load() {
		if req.surface != nil {
			req.surface.Release()
		}
		return nil, errors.New("D3D11 capture stream closed")
	}
	return req.surface, req.err
}

// NV12FrameSize returns the byte size of a tightly packed NV12 frame emitted
// by ReadNV12Frame, or 0 if this stream is not configured for NV12 output.
func (s *D3D11CaptureStream) NV12FrameSize() int {
	if s == nil || s.Format != PixelFormatNV12 {
		return 0
	}
	return nv12FrameByteSize(s.Width, s.Height)
}

// ReadNV12Frame captures the next DXGI desktop frame, runs GPU BGRA->NV12
// (BT.709 limited-range) + scaling + cursor compositing via VideoProcessorBlt,
// and copies the resulting NV12 surface (2.67x smaller than BGRA) into out.
func (s *D3D11CaptureStream) ReadNV12Frame(out []byte, timeoutMs uint32) (bool, error) {
	return s.read420Frame(out, timeoutMs, false)
}

// ReadYUV420PFrame performs the same GPU BGRA->NV12 VideoProcessorBlt capture
// as ReadNV12Frame and de-interleaves UV directly into planar YUV420P (I420)
// during staging readback so planar FFmpeg encoders (libsvtav1, libvpx-vp9)
// skip their single-threaded NV12->YUV420P swscale pass completely.
func (s *D3D11CaptureStream) ReadYUV420PFrame(out []byte, timeoutMs uint32) (bool, error) {
	return s.read420Frame(out, timeoutMs, true)
}

func (s *D3D11CaptureStream) read420Frame(out []byte, timeoutMs uint32, planarYUV420 bool) (bool, error) {
	if s == nil || s.closed.Load() {
		return false, errors.New("D3D11 capture stream closed")
	}
	need := s.NV12FrameSize()
	if need <= 0 {
		return false, fmt.Errorf("D3D11 capture stream format %v does not support NV12 readback", s.Format)
	}
	if len(out) < need {
		return false, fmt.Errorf("NV12 output buffer too small: %d < %d", len(out), need)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed.Load() {
		return false, errors.New("D3D11 capture stream closed")
	}
	req := &d3d11NV12ReadReq{out: out, timeoutMs: timeoutMs, planarYUV420: planarYUV420, done: make(chan struct{})}
	select {
	case s.nv12ReqCh <- req:
	case <-s.closeCh:
		return false, errors.New("D3D11 capture stream closed")
	}
	// Always wait for completion so the worker never writes into caller-owned out
	// after ReadNV12Frame / ReadYUV420PFrame returns.
	<-req.done
	if s.closed.Load() {
		return false, errors.New("D3D11 capture stream closed")
	}
	return req.got, req.err
}

func (s *D3D11CaptureStream) Close() error {
	if s == nil || !s.closed.CompareAndSwap(false, true) {
		return nil
	}
	close(s.closeCh)
	<-s.workerDone
	return nil
}

func attachCaptureInputDesktop() (uintptr, string, error) {
	hDesk, _, callErr := procOpenInputDesktop.Call(0, 0, uintptr(windows.MAXIMUM_ALLOWED))
	if hDesk == 0 {
		if errno, ok := callErr.(syscall.Errno); ok && errno == windows.ERROR_ACCESS_DENIED {
			return 0, "", fmt.Errorf("%w: OpenInputDesktop access denied", ErrScreenLocked)
		}
		return 0, "", nil
	}
	var buf [128]uint16
	var needed uint32
	name := ""
	if ok, _, _ := procGetUserObjInfoW.Call(hDesk, dxgiUOIDesktopName, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)*2), uintptr(unsafe.Pointer(&needed))); ok != 0 {
		name = windows.UTF16ToString(buf[:])
	}
	if ok, _, setErr := procSetThreadDesktop.Call(hDesk); ok == 0 {
		_, _, _ = procCloseDesktop.Call(hDesk)
		if errno, ok := setErr.(syscall.Errno); ok && errno == windows.ERROR_ACCESS_DENIED {
			return 0, "", fmt.Errorf("%w: SetThreadDesktop access denied", ErrScreenLocked)
		}
		if strings.EqualFold(name, "Winlogon") {
			return 0, "", fmt.Errorf("%w: SetThreadDesktop(Winlogon): %v", ErrScreenLocked, setErr)
		}
		return 0, "", nil
	}
	return hDesk, name, nil
}

func (s *D3D11CaptureStream) runWorker(opts D3D11CaptureOptions, initDone chan<- error) {
	runtime.LockOSThread()
	desktopAttached := false
	defer func() {
		if !desktopAttached {
			runtime.UnlockOSThread()
		}
		close(s.workerDone)
	}()

	origDesk, _, _ := procGetThreadDesktop.Call(uintptr(windows.GetCurrentThreadId()))
	hDesk, deskName, attachErr := attachCaptureInputDesktop()
	if attachErr != nil {
		initDone <- attachErr
		return
	}
	if hDesk != 0 {
		desktopAttached = true
		defer func() {
			if origDesk != 0 && origDesk != hDesk {
				_, _, _ = procSetThreadDesktop.Call(origDesk)
			}
			_, _, _ = procCloseDesktop.Call(hDesk)
		}()
		s.Desktop = deskName
	}

	if err := s.initCOMOnWorker(opts); err != nil {
		s.releaseCOMOnWorker()
		initDone <- err
		return
	}
	defer s.releaseCOMOnWorker()
	initDone <- nil

	for {
		if s.closed.Load() {
			return
		}
		select {
		case <-s.closeCh:
			return
		case req := <-s.reqCh:
			if s.closed.Load() {
				req.err = errors.New("D3D11 capture stream closed")
				close(req.done)
				return
			}
			req.surface, req.err = s.captureFrameOnWorker(req.timeoutMs)
			close(req.done)
		case nreq := <-s.nv12ReqCh:
			if s.closed.Load() {
				nreq.err = errors.New("D3D11 capture stream closed")
				close(nreq.done)
				return
			}
			nreq.got, nreq.err = s.readNV12FrameOnWorker(nreq.out, nreq.timeoutMs, nreq.planarYUV420)
			close(nreq.done)
		case preq := <-s.probeCh:
			if !s.closed.Load() {
				preq.isBlack, preq.ok = s.sampleBGRAMostlyBlackOnWorker()
			}
			close(preq.done)
		}
	}
}

func (s *D3D11CaptureStream) initCOMOnWorker(opts D3D11CaptureOptions) error {
	if err := procCreateDXGIFactory1.Find(); err != nil {
		return fmt.Errorf("%w: dxgi.dll unavailable: %v", ErrNativeUnavailable, err)
	}
	var factory *comObject
	hr, _, _ := procCreateDXGIFactory1.Call(uintptr(unsafe.Pointer(&iidIDXGIFactory1)), uintptr(unsafe.Pointer(&factory)))
	if !hresultOK(hr) || factory == nil {
		return fmt.Errorf("%w: CreateDXGIFactory1 failed: 0x%08x", ErrNativeUnavailable, uint32(hr))
	}
	defer comRelease(factory)

	type outputEntry struct {
		adapter     *comObject
		output      *comObject
		bounds      image.Rectangle
		adapterName string
		outputName  string
	}
	var entries []outputEntry
	var adapters []*comObject
	var candidateBounds []image.Rectangle
	defer func() {
		for _, e := range entries {
			comRelease(e.output)
		}
		for _, a := range adapters {
			comRelease(a)
		}
	}()

	for aIdx := uint32(0); aIdx < 8; aIdx++ {
		var adapter *comObject
		// IDXGIFactory1::EnumAdapters1 is slot 12.
		hr, _, _ = syscall.SyscallN(factory.vtbl[12], uintptr(unsafe.Pointer(factory)), uintptr(aIdx), uintptr(unsafe.Pointer(&adapter)))
		if !hresultOK(hr) || adapter == nil {
			break
		}
		adapters = append(adapters, adapter)
		adapterDescName := ""
		var adDesc dxgiAdapterDesc1
		// IDXGIAdapter1::GetDesc1 is slot 10.
		if dhr, _, _ := syscall.SyscallN(adapter.vtbl[10], uintptr(unsafe.Pointer(adapter)), uintptr(unsafe.Pointer(&adDesc))); hresultOK(dhr) {
			adapterDescName = windows.UTF16ToString(adDesc.Description[:])
		}
		for oIdx := uint32(0); oIdx < 16; oIdx++ {
			var out *comObject
			hr, _, _ = syscall.SyscallN(adapter.vtbl[7], uintptr(unsafe.Pointer(adapter)), uintptr(oIdx), uintptr(unsafe.Pointer(&out)))
			if !hresultOK(hr) || out == nil {
				break
			}
			var desc dxgiOutputDesc
			hr, _, _ = syscall.SyscallN(out.vtbl[7], uintptr(unsafe.Pointer(out)), uintptr(unsafe.Pointer(&desc)))
			if !hresultOK(hr) || desc.AttachedToDesktop == 0 {
				comRelease(out)
				continue
			}
			bounds := image.Rect(
				int(desc.DesktopCoordinates.Left),
				int(desc.DesktopCoordinates.Top),
				int(desc.DesktopCoordinates.Right),
				int(desc.DesktopCoordinates.Bottom),
			)
			entries = append(entries, outputEntry{
				adapter:     adapter,
				output:      out,
				bounds:      bounds,
				adapterName: adapterDescName,
				outputName:  windows.UTF16ToString(desc.DeviceName[:]),
			})
			candidateBounds = append(candidateBounds, bounds)
		}
	}
	if len(entries) == 0 {
		return fmt.Errorf("%w: no attached DXGI output %d", ErrScreenLocked, opts.DisplayIndex)
	}

	picked := matchD3D11OutputIndex(candidateBounds, opts.Bounds, opts.DisplayIndex)
	if picked < 0 || picked >= len(entries) {
		return fmt.Errorf("%w: no attached DXGI output %d", ErrNativeUnavailable, opts.DisplayIndex)
	}
	selAdapter := entries[picked].adapter
	selOutput := entries[picked].output
	selBounds := entries[picked].bounds
	s.adapterName = entries[picked].adapterName
	s.outputName = entries[picked].outputName

	device, devCtx, err := createD3D11Device(selAdapter)
	if err != nil {
		return err
	}
	s.device = device
	s.devCtx = devCtx
	s.deviceHandle.Store(uintptr(unsafe.Pointer(device)))

	output1, hr := comQueryInterface(selOutput, &iidIDXGIOutput1)
	if !hresultOK(hr) || output1 == nil {
		return fmt.Errorf("%w: QueryInterface(IDXGIOutput1) failed: 0x%08x", ErrNativeUnavailable, uint32(hr))
	}
	defer comRelease(output1)

	var dupl *comObject
	hr, _, _ = syscall.SyscallN(output1.vtbl[22], uintptr(unsafe.Pointer(output1)), uintptr(unsafe.Pointer(device)), uintptr(unsafe.Pointer(&dupl)))
	if !hresultOK(hr) || dupl == nil {
		if isTransientD3D11CaptureHRESULT("DuplicateOutput", uint32(hr)) {
			return fmt.Errorf("%w: DuplicateOutput failed: 0x%08x", ErrScreenLocked, uint32(hr))
		}
		return fmt.Errorf("%w: DuplicateOutput failed: 0x%08x", ErrNativeUnavailable, uint32(hr))
	}
	s.dupl = dupl
	s.srcBounds = selBounds
	s.srcWidth = selBounds.Dx()
	s.srcHeight = selBounds.Dy()
	if s.srcWidth <= 0 || s.srcHeight <= 0 {
		return fmt.Errorf("%w: invalid DXGI output bounds %v", ErrNativeUnavailable, selBounds)
	}
	if opts.OutputWidth > 0 && opts.OutputHeight > 0 {
		s.Width = opts.OutputWidth
		s.Height = opts.OutputHeight
	} else {
		s.Width = s.srcWidth
		s.Height = s.srcHeight
	}
	return s.initVideoProcessorOnWorker()
}

func (s *D3D11CaptureStream) initVideoProcessorOnWorker() error {
	vDev, hr := comQueryInterface(s.device, &iidID3D11VideoDevice)
	if !hresultOK(hr) || vDev == nil {
		return fmt.Errorf("%w: QueryInterface(ID3D11VideoDevice) failed: 0x%08x", ErrNativeUnavailable, uint32(hr))
	}
	s.videoDev = vDev

	vCtx, hr := comQueryInterface(s.devCtx, &iidID3D11VideoCtx)
	if !hresultOK(hr) || vCtx == nil {
		return fmt.Errorf("%w: QueryInterface(ID3D11VideoContext) failed: 0x%08x", ErrNativeUnavailable, uint32(hr))
	}
	s.videoCtx = vCtx
	if vCtx1, hr1 := comQueryInterface(vCtx, &iidID3D11VideoCtx1); hresultOK(hr1) && vCtx1 != nil {
		s.videoCtx1 = vCtx1
	}

	vpFPS := d3d11VideoProcessorFPS(s.fps)
	content := d3d11VideoProcessorContentDesc{
		InputFrameRate:  d3d11Rational{Numerator: vpFPS, Denominator: 1},
		InputWidth:      uint32(s.srcWidth),
		InputHeight:     uint32(s.srcHeight),
		OutputFrameRate: d3d11Rational{Numerator: vpFPS, Denominator: 1},
		OutputWidth:     uint32(s.Width),
		OutputHeight:    uint32(s.Height),
		Usage:           1, // D3D11_VIDEO_USAGE_OPTIMAL_SPEED
	}
	// ID3D11VideoDevice::CreateVideoProcessorEnumerator is slot 10.
	hr, _, _ = syscall.SyscallN(vDev.vtbl[10], uintptr(unsafe.Pointer(vDev)), uintptr(unsafe.Pointer(&content)), uintptr(unsafe.Pointer(&s.vpEnum)))
	if !hresultOK(hr) || s.vpEnum == nil {
		return fmt.Errorf("%w: CreateVideoProcessorEnumerator failed: 0x%08x", ErrNativeUnavailable, uint32(hr))
	}
	// ID3D11VideoDevice::CreateVideoProcessor is slot 4.
	hr, _, _ = syscall.SyscallN(vDev.vtbl[4], uintptr(unsafe.Pointer(vDev)), uintptr(unsafe.Pointer(s.vpEnum)), 0, uintptr(unsafe.Pointer(&s.vp)))
	if !hresultOK(hr) || s.vp == nil {
		return fmt.Errorf("%w: CreateVideoProcessor failed: 0x%08x", ErrNativeUnavailable, uint32(hr))
	}

	bgraDesc := d3d11Texture2DDesc{
		Width:      uint32(s.srcWidth),
		Height:     uint32(s.srcHeight),
		MipLevels:  1,
		ArraySize:  1,
		Format:     dxgiFormatBGRA8UNorm,
		SampleDesc: dxgiSampleDesc{Count: 1},
		Usage:      d3d11UsageDefault,
		BindFlags:  d3d11BindShaderRes | d3d11BindRenderTarget,
	}
	bgraTex, err := createD3D11Texture2D(s.device, &bgraDesc)
	if err != nil {
		return err
	}
	s.bgraTex = bgraTex

	inDesc := d3d11VideoProcessorInputViewDesc{ViewDimension: 1}
	// ID3D11VideoDevice::CreateVideoProcessorInputView is slot 8.
	hr, _, _ = syscall.SyscallN(vDev.vtbl[8], uintptr(unsafe.Pointer(vDev)), uintptr(unsafe.Pointer(bgraTex)), uintptr(unsafe.Pointer(s.vpEnum)), uintptr(unsafe.Pointer(&inDesc)), uintptr(unsafe.Pointer(&s.bgraInView)))
	if !hresultOK(hr) || s.bgraInView == nil {
		return fmt.Errorf("%w: CreateVideoProcessorInputView failed: 0x%08x", ErrNativeUnavailable, uint32(hr))
	}

	// Pre-allocate a fixed ring pool of output textures + output views so we
	// never call CreateTexture2D 60x/s or thrash NVENC's regCache.
	dxgiFmt, _ := dxgiFormatForPixelFormat(s.Format)
	outDesc := d3d11Texture2DDesc{
		Width:      uint32(s.Width),
		Height:     uint32(s.Height),
		MipLevels:  1,
		ArraySize:  1,
		Format:     dxgiFmt,
		SampleDesc: dxgiSampleDesc{Count: 1},
		Usage:      d3d11UsageDefault,
		BindFlags:  d3d11BindRenderTarget | d3d11BindShaderRes,
	}
	ovDesc := d3d11VideoProcessorOutputViewDesc{ViewDimension: 1}
	s.outPool = make([]d3d11CapturePoolSlot, d3d11CapturePoolSize)
	for i := range s.outPool {
		tex, terr := createD3D11Texture2D(s.device, &outDesc)
		if terr != nil {
			return fmt.Errorf("%w: CreateTexture2D(pool[%d]) failed: %v", ErrNativeUnavailable, i, terr)
		}
		var outView *comObject
		// ID3D11VideoDevice::CreateVideoProcessorOutputView is slot 9.
		hr, _, _ = syscall.SyscallN(vDev.vtbl[9], uintptr(unsafe.Pointer(vDev)), uintptr(unsafe.Pointer(tex)), uintptr(unsafe.Pointer(s.vpEnum)), uintptr(unsafe.Pointer(&ovDesc)), uintptr(unsafe.Pointer(&outView)))
		if !hresultOK(hr) || outView == nil {
			comRelease(tex)
			return fmt.Errorf("%w: CreateVideoProcessorOutputView(pool[%d]) failed: 0x%08x", ErrNativeUnavailable, i, uint32(hr))
		}
		s.outPool[i].tex = tex
		s.outPool[i].outView = outView
	}
	return nil
}

func (s *D3D11CaptureStream) captureFrameOnWorker(timeoutMs uint32) (FrameSurface, error) {
	s.hideCursor = s.hideCursorAtomic.Load()
	toggleEmit := s.cursorToggleEmitPending.Swap(false)
	if toggleEmit && !s.hideCursor {
		// Invalidate any pre-hide cached pointer texture so revealing the
		// remote cursor mid-session immediately refreshes the live OS cursor
		// shape (and allows Win32 fallback hydration if DXGI hasn't reported
		// a visible hardware sprite yet).
		s.hasPointer = false
		s.win32Cursor.resetUpload()
		if !s.ptrVisible {
			s.seenDXGIVisible = false
		}
		s.lastWin32CursorMoveAt = time.Now()
	}
	if s.hideCursor {
		s.staleDXGIPtr.reset()
	}
	if s.probeStaging != nil && !s.probeStagingUsedAt.IsZero() && time.Since(s.probeStagingUsedAt) > 5*time.Second {
		comRelease(s.probeStaging)
		s.probeStaging = nil
		s.probeStagingUsedAt = time.Time{}
	}

	sliced := shouldUseSlicedAcquireForWin32Cursor(
		s.hideCursor,
		s.hasFrame,
		toggleEmit,
		s.ptrVisible,
		s.seenDXGIVisible,
		s.fallbackVisible,
	)
	sliceMs := selectD3D11Win32CursorAcquireSliceMs(time.Now(), s.lastWin32CursorMoveAt, toggleEmit)

	var resultSurf FrameSurface
	tryAcquire := func(waitMs uint32) (d3d11AcquireAttemptOutcome, error) {
		var frameInfo dxgiOutDuplFrameInfo
		var desktopRes *comObject
		hr, _, _ := syscall.SyscallN(
			s.dupl.vtbl[8],
			uintptr(unsafe.Pointer(s.dupl)),
			uintptr(waitMs),
			uintptr(unsafe.Pointer(&frameInfo)),
			uintptr(unsafe.Pointer(&desktopRes)),
		)
		if uint32(hr) == dxgiErrWaitTimeout {
			return d3d11AcquireTimeout, nil
		}
		if !hresultOK(hr) {
			code := uint32(hr)
			if isTransientD3D11CaptureHRESULT("AcquireNextFrame", code) {
				return d3d11AcquireError, fmt.Errorf("%w: AcquireNextFrame: 0x%08x", ErrScreenLocked, code)
			}
			return d3d11AcquireError, fmt.Errorf("AcquireNextFrame failed: 0x%08x", code)
		}

		var rects []DirtyRect
		if frameInfo.TotalMetadataBufferSize > 0 {
			rects = extractDXGIDirtyAndMoveRects(s.dupl, &s.metaBuf, frameInfo.TotalMetadataBufferSize, s.srcWidth, s.srcHeight)
			if s.Width != s.srcWidth || s.Height != s.srcHeight {
				rects = scaleD3D11DirtyRects(rects, s.srcWidth, s.srcHeight, s.Width, s.Height)
			}
		}
		pointerChanged := false
		if frameInfo.LastMouseUpdateTime != 0 {
			s.staleDXGIPtr.reset()
			newVis := frameInfo.PointerPosition.Visible != 0
			newX := int(frameInfo.PointerPosition.Position.X)
			newY := int(frameInfo.PointerPosition.Position.Y)
			if !s.hideCursor && (frameInfo.PointerShapeBufferSize > 0 || newVis != s.ptrVisible || (newVis && (newX != s.ptrX || newY != s.ptrY))) {
				pointerChanged = true
			}
			if newVis {
				s.seenDXGIVisible = true
				s.fallbackVisible = false
			}
			s.ptrVisible = newVis
			s.ptrX = newX
			s.ptrY = newY
			if !s.hideCursor && frameInfo.PointerShapeBufferSize > 0 {
				s.updatePointerTextureOnWorker(frameInfo.PointerShapeBufferSize)
			}
			if s.syncWin32CursorFallbackOnWorker() {
				pointerChanged = true
				s.lastWin32CursorMoveAt = time.Now()
			}
		} else {
			demoted, fbChanged := s.checkStaleDXGIPointerAndSyncFallbackOnWorker()
			if demoted || fbChanged {
				pointerChanged = true
				s.lastWin32CursorMoveAt = time.Now()
			}
		}

		shouldCopyDesktop, shouldEmit := classifyD3D11AcquireFrame(
			s.hasFrame,
			frameInfo.LastPresentTime,
			frameInfo.AccumulatedFrames,
			s.hideCursor,
			pointerChanged,
		)
		if toggleEmit && s.hasFrame {
			shouldEmit = true
		}

		var copyErr error
		if shouldCopyDesktop && desktopRes != nil {
			if srcTex, qhr := comQueryInterface(desktopRes, &iidID3D11Texture2D); hresultOK(qhr) && srcTex != nil {
				var srcDesc d3d11Texture2DDesc
				// ID3D11Texture2D::GetDesc is slot 10.
				_, _, _ = syscall.SyscallN(srcTex.vtbl[10], uintptr(unsafe.Pointer(srcTex)), uintptr(unsafe.Pointer(&srcDesc)))
				switch {
				case srcDesc.Width == 0 || srcDesc.Height == 0:
					copyErr = errors.New("DXGI frame texture has zero size")
				case srcDesc.Format != dxgiFormatBGRA8UNorm && srcDesc.Format != dxgiFormatBGRA8UNormSRGB:
					copyErr = fmt.Errorf("%w: unsupported DXGI desktop pixel format %d", ErrNativeUnavailable, srcDesc.Format)
				case int(srcDesc.Width) != s.srcWidth || int(srcDesc.Height) != s.srcHeight:
					copyErr = fmt.Errorf("DXGI output dimensions changed (%dx%d -> %dx%d)", s.srcWidth, s.srcHeight, srcDesc.Width, srcDesc.Height)
				default:
					// ID3D11DeviceContext::CopyResource is slot 47.
					_, _, _ = syscall.SyscallN(s.devCtx.vtbl[47], uintptr(unsafe.Pointer(s.devCtx)), uintptr(unsafe.Pointer(s.bgraTex)), uintptr(unsafe.Pointer(srcTex)))
					s.hasFrame = true
					s.lastFrameMaskedOut.Store(frameInfo.ProtectedContentMaskedOut != 0)
				}
				comRelease(srcTex)
			}
		} else if frameInfo.ProtectedContentMaskedOut != 0 {
			s.lastFrameMaskedOut.Store(true)
		}
		if desktopRes != nil {
			comRelease(desktopRes)
		}
		// ReleaseFrame IMMEDIATELY before GPU color-space VideoProcessorBlt!
		_, _, _ = syscall.SyscallN(s.dupl.vtbl[14], uintptr(unsafe.Pointer(s.dupl)))

		if copyErr != nil {
			return d3d11AcquireError, copyErr
		}
		if !s.hasFrame || !shouldEmit {
			s.acquireZeroPresent.Add(1)
			return d3d11AcquireSkipped, nil
		}
		surf, err := s.convertBGRAtoOutputOnWorker(rects)
		if err != nil {
			return d3d11AcquireError, err
		}
		if surf == nil {
			return d3d11AcquireSkipped, nil
		}
		toggleEmit = false
		resultSurf = surf
		s.acquireEmitted.Add(1)
		return d3d11AcquireProduced, nil
	}

	onTimeout := func() (bool, error) {
		if !s.hasFrame {
			return false, nil
		}
		demoted, fallbackChanged := s.checkStaleDXGIPointerAndSyncFallbackOnWorker()
		if demoted || fallbackChanged {
			s.lastWin32CursorMoveAt = time.Now()
		}
		if toggleEmit || (!s.hideCursor && (demoted || fallbackChanged)) {
			surf, err := s.convertBGRAtoOutputOnWorker(nil)
			if err != nil {
				return false, err
			}
			if surf != nil {
				toggleEmit = false
				resultSurf = surf
				s.acquireEmitted.Add(1)
				return true, nil
			}
		}
		return false, nil
	}

	produced, timedOutAll, err := runD3D11SlicedAcquire(
		timeoutMs,
		sliced,
		sliceMs,
		time.Now,
		s.closed.Load,
		tryAcquire,
		onTimeout,
	)
	if err != nil {
		if resultSurf != nil {
			resultSurf.Release()
		}
		return nil, err
	}
	if produced {
		return resultSurf, nil
	}
	if toggleEmit && s.hasFrame {
		// Preserve a live HideCursor toggle across transient pool exhaustion
		// or skip limits so the next ReadSurface retries immediately.
		s.cursorToggleEmitPending.Store(true)
	}
	if timedOutAll {
		s.acquireWaitTimeouts.Add(1)
	}
	return nil, nil
}

func (s *D3D11CaptureStream) updatePointerTextureOnWorker(needed uint32) {
	if needed == 0 || needed > 4<<20 {
		return
	}
	if uint32(len(s.pointerBuf)) < needed {
		s.pointerBuf = make([]byte, needed)
	}
	var reqSize uint32
	hr, _, _ := syscall.SyscallN(
		s.dupl.vtbl[11],
		uintptr(unsafe.Pointer(s.dupl)),
		uintptr(len(s.pointerBuf)),
		uintptr(unsafe.Pointer(&s.pointerBuf[0])),
		uintptr(unsafe.Pointer(&reqSize)),
		uintptr(unsafe.Pointer(&s.ptrInfo)),
	)
	if uint32(hr) == dxgiErrMoreData && reqSize > uint32(len(s.pointerBuf)) && reqSize <= 4<<20 {
		s.pointerBuf = make([]byte, reqSize)
		hr, _, _ = syscall.SyscallN(
			s.dupl.vtbl[11],
			uintptr(unsafe.Pointer(s.dupl)),
			uintptr(len(s.pointerBuf)),
			uintptr(unsafe.Pointer(&s.pointerBuf[0])),
			uintptr(unsafe.Pointer(&reqSize)),
			uintptr(unsafe.Pointer(&s.ptrInfo)),
		)
	}
	if !hresultOK(hr) {
		return
	}
	needPixels := int(s.ptrInfo.Width) * int(s.ptrInfo.Height) * 4
	if needPixels <= 0 {
		return
	}
	if len(s.cursorBGRA) < needPixels {
		s.cursorBGRA = make([]byte, needPixels)
	}
	cw, ch, ok := convertPointerShapeToBGRA(s.ptrInfo, s.pointerBuf, s.cursorBGRA)
	if !ok {
		return
	}
	s.win32Cursor.resetUpload()
	_ = s.uploadCursorBGRATextureOnWorker(s.cursorBGRA[:cw*ch*4], cw, ch)
}

func (s *D3D11CaptureStream) acquireOutputSlotOnWorker() (tex *comObject, outView *comObject, releaseView bool, onRelease func(), err error) {
	if len(s.outPool) > 0 {
		for offset := 0; offset < len(s.outPool); offset++ {
			idx := (s.poolIdx + offset) % len(s.outPool)
			slot := &s.outPool[idx]
			if slot.tex != nil && slot.outView != nil && slot.inUse.CompareAndSwap(false, true) {
				s.poolIdx = (idx + 1) % len(s.outPool)
				comAddRef(slot.tex)
				return slot.tex, slot.outView, false, func() { slot.inUse.Store(false) }, nil
			}
		}
	}
	dxgiFmt, _ := dxgiFormatForPixelFormat(s.Format)
	outDesc := d3d11Texture2DDesc{
		Width:      uint32(s.Width),
		Height:     uint32(s.Height),
		MipLevels:  1,
		ArraySize:  1,
		Format:     dxgiFmt,
		SampleDesc: dxgiSampleDesc{Count: 1},
		Usage:      d3d11UsageDefault,
		BindFlags:  d3d11BindRenderTarget | d3d11BindShaderRes,
	}
	outTex, terr := createD3D11Texture2D(s.device, &outDesc)
	if terr != nil {
		return nil, nil, false, nil, terr
	}
	ovDesc := d3d11VideoProcessorOutputViewDesc{ViewDimension: 1}
	var view *comObject
	hr, _, _ := syscall.SyscallN(s.videoDev.vtbl[9], uintptr(unsafe.Pointer(s.videoDev)), uintptr(unsafe.Pointer(outTex)), uintptr(unsafe.Pointer(s.vpEnum)), uintptr(unsafe.Pointer(&ovDesc)), uintptr(unsafe.Pointer(&view)))
	if !hresultOK(hr) || view == nil {
		comRelease(outTex)
		return nil, nil, false, nil, fmt.Errorf("CreateVideoProcessorOutputView failed: 0x%08x", uint32(hr))
	}
	return outTex, view, true, nil, nil
}

func (s *D3D11CaptureStream) convertBGRAtoOutputOnWorker(rects []DirtyRect) (FrameSurface, error) {
	outTex, outView, releaseView, onRelease, err := s.acquireOutputSlotOnWorker()
	if err != nil {
		return nil, err
	}
	if releaseView {
		defer comRelease(outView)
	}

	targetRect := d3d11Rect{Left: 0, Top: 0, Right: int32(s.Width), Bottom: int32(s.Height)}
	srcRect := d3d11Rect{Left: 0, Top: 0, Right: int32(s.srcWidth), Bottom: int32(s.srcHeight)}
	// VideoProcessorSetOutputTargetRect (13), SetStreamSourceRect (30), SetStreamDestRect (31).
	_, _, _ = syscall.SyscallN(s.videoCtx.vtbl[13], uintptr(unsafe.Pointer(s.videoCtx)), uintptr(unsafe.Pointer(s.vp)), 1, uintptr(unsafe.Pointer(&targetRect)))
	_, _, _ = syscall.SyscallN(s.videoCtx.vtbl[30], uintptr(unsafe.Pointer(s.videoCtx)), uintptr(unsafe.Pointer(s.vp)), 0, 1, uintptr(unsafe.Pointer(&srcRect)))
	_, _, _ = syscall.SyscallN(s.videoCtx.vtbl[31], uintptr(unsafe.Pointer(s.videoCtx)), uintptr(unsafe.Pointer(s.vp)), 0, 1, uintptr(unsafe.Pointer(&targetRect)))

	var streams [2]d3d11VideoProcessorStream
	streams[0] = d3d11VideoProcessorStream{
		Enable:        1,
		PInputSurface: uintptr(unsafe.Pointer(s.bgraInView)),
	}
	streamCount := uintptr(1)
	var restoreCursor func()
	drawCursor := false
	cx, cy := s.ptrX, s.ptrY
	if !s.hideCursor && s.hasPointer && s.cursorTex != nil {
		if s.ptrVisible {
			drawCursor = true
		} else if s.fallbackVisible {
			drawCursor = true
			cx, cy = s.fallbackX, s.fallbackY
		}
	}
	if drawCursor {
		if restore, blended := s.blendCursorOntoDesktopOnWorker(cx, cy, s.ptrW, s.ptrH); blended {
			restoreCursor = restore
			defer func() {
				if restoreCursor != nil {
					restoreCursor()
				}
			}()
		} else if restore, blended := s.blendCursorOntoDesktopCPUStagingOnWorker(cx, cy, s.ptrW, s.ptrH); blended {
			restoreCursor = restore
			defer func() {
				if restoreCursor != nil {
					restoreCursor()
				}
			}()
		} else if s.cursorView != nil {
			if sl, st, sr, sb, dl, dt, dr, db, ok := clipD3D11CursorRects(
				cx, cy, s.ptrW, s.ptrH, s.srcWidth, s.srcHeight, s.Width, s.Height, s.Format == PixelFormatNV12,
			); ok && videoProcessorEnableStreamAlpha(s.videoCtx, s.vp, 1) {
				cursorSrcRect := d3d11Rect{Left: sl, Top: st, Right: sr, Bottom: sb}
				cursorDstRect := d3d11Rect{Left: dl, Top: dt, Right: dr, Bottom: db}
				// ID3D11VideoContext::VideoProcessorSetStreamSourceRect (30) & SetStreamDestRect (31).
				_, _, _ = syscall.SyscallN(s.videoCtx.vtbl[30], uintptr(unsafe.Pointer(s.videoCtx)), uintptr(unsafe.Pointer(s.vp)), 1, 1, uintptr(unsafe.Pointer(&cursorSrcRect)))
				_, _, _ = syscall.SyscallN(s.videoCtx.vtbl[31], uintptr(unsafe.Pointer(s.videoCtx)), uintptr(unsafe.Pointer(s.vp)), 1, 1, uintptr(unsafe.Pointer(&cursorDstRect)))
				streams[1] = d3d11VideoProcessorStream{
					Enable:        1,
					PInputSurface: uintptr(unsafe.Pointer(s.cursorView)),
				}
				streamCount = 2
			}
		}
	}

	s.configureCaptureVideoProcessorColorSpaceOnWorker(streamCount)

	// ID3D11VideoContext::VideoProcessorBlt is slot 53.
	hr, _, _ := syscall.SyscallN(
		s.videoCtx.vtbl[53],
		uintptr(unsafe.Pointer(s.videoCtx)),
		uintptr(unsafe.Pointer(s.vp)),
		uintptr(unsafe.Pointer(outView)),
		0,
		streamCount,
		uintptr(unsafe.Pointer(&streams[0])),
	)
	if !hresultOK(hr) && streamCount > 1 {
		// Some GPU drivers/modes reject cursor alpha stream 1 with E_INVALIDARG
		// (0x80070057). Retry with the desktop stream alone so video never stalls.
		hr, _, _ = syscall.SyscallN(
			s.videoCtx.vtbl[53],
			uintptr(unsafe.Pointer(s.videoCtx)),
			uintptr(unsafe.Pointer(s.vp)),
			uintptr(unsafe.Pointer(outView)),
			0,
			1,
			uintptr(unsafe.Pointer(&streams[0])),
		)
	}
	if restoreCursor != nil {
		restoreCursor()
		restoreCursor = nil
	}
	if !hresultOK(hr) {
		comRelease(outTex)
		if onRelease != nil {
			onRelease()
		}
		return nil, fmt.Errorf("VideoProcessorBlt failed: 0x%08x", uint32(hr))
	}
	// Flush so downstream hardware encoders (NVENC / MFT) observe the completed
	// NV12/AYUV surface immediately without reading stale/zeroed texture data.
	flushD3D11Context(s.devCtx)
	return &d3d11FrameSurface{
		tex:       outTex,
		onRelease: onRelease,
		width:     s.Width,
		height:    s.Height,
		format:    s.Format,
		pts:       time.Duration(time.Now().UnixNano()),
		rects:     rects,
	}, nil
}

// configureCaptureVideoProcessorColorSpaceOnWorker disables GPU driver video
// auto-processing (which defaults to TRUE in D3D11 and lets Intel/AMD/NVIDIA
// dynamic contrast / vivid enhancements overexpose captured desktops) and sets
// explicit full-range RGB (0..255) input -> BT.709 limited-range (16..235) YCbCr
// output color spaces on both ID3D11VideoContext and ID3D11VideoContext1.
//
// All called methods are void COM methods (no Enable arg on ColorSpace setters;
// RAX return value is uninitialized and must be ignored).
func (s *D3D11CaptureStream) configureCaptureVideoProcessorColorSpaceOnWorker(streamCount uintptr) {
	if s.videoCtx == nil || s.videoCtx.vtbl == nil || s.vp == nil {
		return
	}
	inSpace := d3d11CaptureVideoProcessorColorSpace{Usage: d3d11CaptureFullRGBColorSpace}
	outSpace := d3d11CaptureVideoProcessorColorSpace{Usage: d3d11CaptureBT709LimitedYCbCrColorSpace}
	for idx := uintptr(0); idx < streamCount; idx++ {
		// ID3D11VideoContext::VideoProcessorSetStreamAutoProcessingMode(vp, idx, FALSE) is slot 37.
		if s.videoCtx.vtbl[37] != 0 {
			_, _, _ = syscall.SyscallN(s.videoCtx.vtbl[37], uintptr(unsafe.Pointer(s.videoCtx)), uintptr(unsafe.Pointer(s.vp)), idx, 0)
		}
		// ID3D11VideoContext::VideoProcessorSetStreamColorSpace(vp, idx, &inSpace) is slot 28.
		if s.videoCtx.vtbl[28] != 0 {
			_, _, _ = syscall.SyscallN(s.videoCtx.vtbl[28], uintptr(unsafe.Pointer(s.videoCtx)), uintptr(unsafe.Pointer(s.vp)), idx, uintptr(unsafe.Pointer(&inSpace)))
		}
		// ID3D11VideoContext1::VideoProcessorSetStreamColorSpace1(vp, idx, DXGI_COLOR_SPACE_RGB_FULL_G22_NONE_P709) is slot 74.
		if s.videoCtx1 != nil && s.videoCtx1.vtbl != nil && s.videoCtx1.vtbl[74] != 0 {
			_, _, _ = syscall.SyscallN(s.videoCtx1.vtbl[74], uintptr(unsafe.Pointer(s.videoCtx1)), uintptr(unsafe.Pointer(s.vp)), idx, uintptr(dxgiColorSpaceRGBFullG22NoneP709))
		}
	}
	// ID3D11VideoContext::VideoProcessorSetOutputColorSpace(vp, &outSpace) is slot 15.
	if s.videoCtx.vtbl[15] != 0 {
		_, _, _ = syscall.SyscallN(s.videoCtx.vtbl[15], uintptr(unsafe.Pointer(s.videoCtx)), uintptr(unsafe.Pointer(s.vp)), uintptr(unsafe.Pointer(&outSpace)))
	}
	// ID3D11VideoContext1::VideoProcessorSetOutputColorSpace1(vp, DXGI_COLOR_SPACE_YCBCR_STUDIO_G22_LEFT_P709) is slot 70.
	if s.videoCtx1 != nil && s.videoCtx1.vtbl != nil && s.videoCtx1.vtbl[70] != 0 {
		_, _, _ = syscall.SyscallN(s.videoCtx1.vtbl[70], uintptr(unsafe.Pointer(s.videoCtx1)), uintptr(unsafe.Pointer(s.vp)), uintptr(dxgiColorSpaceYCbCrStudioG22LeftP709))
	}
}

func (s *D3D11CaptureStream) sampleBGRAMostlyBlackOnWorker() (bool, bool) {
	if !s.hasFrame || s.bgraTex == nil || s.device == nil || s.devCtx == nil || s.srcWidth <= 0 || s.srcHeight <= 0 {
		return false, false
	}
	if s.probeStaging == nil {
		desc := d3d11Texture2DDesc{
			Width:          uint32(s.srcWidth),
			Height:         uint32(s.srcHeight),
			MipLevels:      1,
			ArraySize:      1,
			Format:         dxgiFormatBGRA8UNorm,
			SampleDesc:     dxgiSampleDesc{Count: 1},
			Usage:          d3d11UsageStaging,
			BindFlags:      0,
			CPUAccessFlags: d3d11CPUAccessRead,
		}
		stg, err := createD3D11Texture2D(s.device, &desc)
		if err != nil {
			return false, false
		}
		s.probeStaging = stg
	}
	s.probeStagingUsedAt = time.Now()
	// ID3D11DeviceContext::CopyResource is slot 47.
	_, _, _ = syscall.SyscallN(s.devCtx.vtbl[47], uintptr(unsafe.Pointer(s.devCtx)), uintptr(unsafe.Pointer(s.probeStaging)), uintptr(unsafe.Pointer(s.bgraTex)))
	var mapped d3d11MappedSubresource
	hr, _, _ := syscall.SyscallN(s.devCtx.vtbl[14], uintptr(unsafe.Pointer(s.devCtx)), uintptr(unsafe.Pointer(s.probeStaging)), 0, d3d11MapRead, 0, uintptr(unsafe.Pointer(&mapped)))
	if !hresultOK(hr) || mapped.PData == nil {
		return false, false
	}
	defer syscall.SyscallN(s.devCtx.vtbl[15], uintptr(unsafe.Pointer(s.devCtx)), uintptr(unsafe.Pointer(s.probeStaging)), 0)
	pitch := int(mapped.RowPitch)
	if pitch < s.srcWidth*4 {
		return false, false
	}
	buf := unsafe.Slice((*byte)(mapped.PData), pitch*s.srcHeight)
	return isBGRAPitchedFrameMostlyBlack(buf, pitch, s.srcWidth, s.srcHeight), true
}

func (s *D3D11CaptureStream) readNV12FrameOnWorker(out []byte, timeoutMs uint32, planarYUV420 bool) (bool, error) {
	if s.Format != PixelFormatNV12 || s.device == nil || s.devCtx == nil {
		return false, fmt.Errorf("D3D11 NV12 readback unavailable for format %v", s.Format)
	}
	surf, err := s.captureFrameOnWorker(timeoutMs)
	if err != nil {
		return false, err
	}
	if surf == nil {
		return false, nil
	}
	d3dSurf, ok := surf.(*d3d11FrameSurface)
	if !ok || d3dSurf.tex == nil {
		surf.Release()
		return false, errors.New("D3D11 capture produced nil NV12 surface")
	}
	if s.nv12Staging[0] == nil || s.nv12Staging[1] == nil {
		stgDesc := d3d11Texture2DDesc{
			Width:          uint32(s.Width),
			Height:         uint32(s.Height),
			MipLevels:      1,
			ArraySize:      1,
			Format:         dxgiFormatNV12,
			SampleDesc:     dxgiSampleDesc{Count: 1},
			Usage:          d3d11UsageStaging,
			BindFlags:      0,
			CPUAccessFlags: d3d11CPUAccessRead,
		}
		for i := range s.nv12Staging {
			if s.nv12Staging[i] != nil {
				continue
			}
			stg, serr := createD3D11Texture2D(s.device, &stgDesc)
			if serr != nil {
				surf.Release()
				return false, fmt.Errorf("CreateTexture2D(nv12Staging[%d]) failed: %w", i, serr)
			}
			s.nv12Staging[i] = stg
		}
	}
	stg := s.nv12Staging[s.nv12StagingIdx]
	s.nv12StagingIdx ^= 1
	// ID3D11DeviceContext::CopyResource is slot 47.
	_, _, _ = syscall.SyscallN(s.devCtx.vtbl[47], uintptr(unsafe.Pointer(s.devCtx)), uintptr(unsafe.Pointer(stg)), uintptr(unsafe.Pointer(d3dSurf.tex)))
	// Release the GPU output pool slot immediately now that CopyResource is queued.
	surf.Release()

	var mapped d3d11MappedSubresource
	// ID3D11DeviceContext::Map is slot 14; Unmap is slot 15.
	hr, _, _ := syscall.SyscallN(s.devCtx.vtbl[14], uintptr(unsafe.Pointer(s.devCtx)), uintptr(unsafe.Pointer(stg)), 0, d3d11MapRead, 0, uintptr(unsafe.Pointer(&mapped)))
	if !hresultOK(hr) || mapped.PData == nil {
		return false, fmt.Errorf("NV12 staging Map(READ) failed: 0x%08x", uint32(hr))
	}
	defer syscall.SyscallN(s.devCtx.vtbl[15], uintptr(unsafe.Pointer(s.devCtx)), uintptr(unsafe.Pointer(stg)), 0)

	pitch := int(mapped.RowPitch)
	uvH := s.Height / 2
	if pitch < s.Width || uvH <= 0 {
		return false, fmt.Errorf("invalid NV12 staging pitch %d for %dx%d", pitch, s.Width, s.Height)
	}
	src := unsafe.Slice((*byte)(mapped.PData), pitch*(s.Height+uvH))
	if planarYUV420 {
		if err := copyYUV420PFromStaging(out, src, pitch, s.Width, s.Height); err != nil {
			return false, err
		}
		return true, nil
	}
	if err := copyNV12FromStaging(out, src, pitch, s.Width, s.Height); err != nil {
		return false, err
	}
	return true, nil
}

func (s *D3D11CaptureStream) releaseCOMOnWorker() {
	s.deviceHandle.Store(0)
	for i := range s.nv12Staging {
		comRelease(s.nv12Staging[i])
		s.nv12Staging[i] = nil
	}
	s.nv12StagingIdx = 0
	for i := range s.outPool {
		comRelease(s.outPool[i].outView)
		s.outPool[i].outView = nil
		comRelease(s.outPool[i].tex)
		s.outPool[i].tex = nil
	}
	s.outPool = nil
	comRelease(s.probeStaging)
	s.probeStaging = nil
	s.cursorComp.release()
	s.win32Cursor.resetUpload()
	comRelease(s.cursorView)
	s.cursorView = nil
	comRelease(s.cursorTex)
	s.cursorTex = nil
	comRelease(s.bgraInView)
	s.bgraInView = nil
	comRelease(s.bgraTex)
	s.bgraTex = nil
	comRelease(s.vp)
	s.vp = nil
	comRelease(s.vpEnum)
	s.vpEnum = nil
	comRelease(s.videoCtx1)
	s.videoCtx1 = nil
	comRelease(s.videoCtx)
	s.videoCtx = nil
	comRelease(s.videoDev)
	s.videoDev = nil
	comRelease(s.dupl)
	s.dupl = nil
	comRelease(s.devCtx)
	s.devCtx = nil
	comRelease(s.device)
	s.device = nil
}

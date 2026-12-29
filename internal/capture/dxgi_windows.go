//go:build windows

package capture

import (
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

const (
	d3dDriverTypeUnknown   uintptr = 0
	d3dDriverTypeHardware  uintptr = 1
	d3d11SDKVersion        uintptr = 7
	d3d11CreateBgraSupport uintptr = 0x20
	d3d11UsageStaging      uint32  = 3
	d3d11CPUAccessRead     uint32  = 0x20000
	d3d11MapRead             uintptr = 1
	dxgiFormatBGRA8UNorm     uint32  = 87
	dxgiFormatBGRA8UNormSRGB uint32  = 91

	dxgiOutDuplPointerMonochrome  uint32 = 1
	dxgiOutDuplPointerColor       uint32 = 2
	dxgiOutDuplPointerMaskedColor uint32 = 4

	dxgiErrWaitTimeout uint32 = 0x887A0027
	dxgiErrAccessLost  uint32 = 0x887A0026
	dxgiUOIDesktopName uintptr = 2
)

var (
	modD3D11               = windows.NewLazySystemDLL("d3d11.dll")
	procD3D11CreateDevice  = modD3D11.NewProc("D3D11CreateDevice")
	modDXGI                = windows.NewLazySystemDLL("dxgi.dll")
	procCreateDXGIFactory1 = modDXGI.NewProc("CreateDXGIFactory1")

	dxgiUser32DLL            = windows.NewLazySystemDLL("user32.dll")
	procDXGIGetThreadDesktop = dxgiUser32DLL.NewProc("GetThreadDesktop")
	procDXGIOpenInputDesktop = dxgiUser32DLL.NewProc("OpenInputDesktop")
	procDXGISetThreadDesktop = dxgiUser32DLL.NewProc("SetThreadDesktop")
	procDXGICloseDesktop     = dxgiUser32DLL.NewProc("CloseDesktop")
	procDXGIGetUserObjInfoW  = dxgiUser32DLL.NewProc("GetUserObjectInformationW")

	iidIDXGIFactory1  = windows.GUID{Data1: 0x770aae78, Data2: 0xf26f, Data3: 0x4dba, Data4: [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}}
	iidIDXGIDevice    = windows.GUID{Data1: 0x54ec77fa, Data2: 0x1377, Data3: 0x44e6, Data4: [8]byte{0x8c, 0x32, 0x88, 0xfd, 0x5f, 0x44, 0xc8, 0x4c}}
	iidIDXGIOutput1   = windows.GUID{Data1: 0x00cddea8, Data2: 0x939b, Data3: 0x4b83, Data4: [8]byte{0xa3, 0x40, 0xa6, 0x85, 0x22, 0x66, 0x66, 0xcc}}
	iidID3D11Texture2 = windows.GUID{Data1: 0x6f15aaf2, Data2: 0xd208, Data3: 0x4e89, Data4: [8]byte{0x9a, 0xb4, 0x48, 0x95, 0x35, 0xd3, 0x4f, 0x9c}}
)

type dxgiRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type dxgiPoint struct {
	X int32
	Y int32
}

type dxgiOutputDesc struct {
	DeviceName         [32]uint16
	DesktopCoordinates dxgiRect
	AttachedToDesktop  int32
	Rotation           uint32
	Monitor            uintptr
}

type dxgiOutDuplPointerPosition struct {
	Position dxgiPoint
	Visible  int32
}

type dxgiOutDuplFrameInfo struct {
	LastPresentTime           int64
	LastMouseUpdateTime       int64
	AccumulatedFrames         uint32
	RectsCoalesced            int32
	ProtectedContentMaskedOut int32
	PointerPosition           dxgiOutDuplPointerPosition
	TotalMetadataBufferSize   uint32
	PointerShapeBufferSize    uint32
}

type dxgiOutDuplPointerShapeInfo struct {
	Type    uint32
	Width   uint32
	Height  uint32
	Pitch   uint32
	HotSpot dxgiPoint
}

type dxgiSampleDesc struct {
	Count   uint32
	Quality uint32
}

type d3d11Texture2DDesc struct {
	Width          uint32
	Height         uint32
	MipLevels      uint32
	ArraySize      uint32
	Format         uint32
	SampleDesc     dxgiSampleDesc
	Usage          uint32
	BindFlags      uint32
	CPUAccessFlags uint32
	MiscFlags      uint32
}

type comObject struct {
	vtbl *[64]uintptr
}

type d3d11MappedSubresource struct {
	PData      unsafe.Pointer
	RowPitch   uint32
	DepthPitch uint32
}

type dxgiReadReq struct {
	out       []byte
	timeoutMs uint32
	got       bool
	err       error
	done      chan struct{}
}

// DXGIDisplayStream continuously duplicates a Windows monitor surface via DXGI
// Desktop Duplication into tightly packed BGRA frames. All COM and Win32
// desktop-attachment calls execute on a dedicated OS-locked worker thread so
// LocalSystem services can attach to Winlogon/UAC desktops cleanly.
type DXGIDisplayStream struct {
	Width   int
	Height  int
	Desktop string

	mu                sync.Mutex
	bounds            image.Rectangle
	device            *comObject
	devCtx            *comObject
	dupl              *comObject
	stagingTex        [2]*comObject
	stagingIdx        int
	lastFilledStaging int
	hideCursor        bool
	hasFrame          bool
	lastBGRA          []byte
	lastBGRAValid     bool
	pointerBuf        []byte
	pointerInfo       dxgiOutDuplPointerShapeInfo
	pointerX          int
	pointerY          int
	pointerVis        bool
	hasPointer        bool
	seenDXGIVisible   bool
	fallbackVis       bool
	fallbackX         int
	fallbackY         int
	fallbackW         int
	fallbackH         int
	fallbackBGRA      []byte
	fallbackHandle    uintptr
	fallbackBuiltin   bool
	win32Cursor           dxgiWin32CursorCache
	staleDXGIPtr          dxgiStalePointerTracker
	lastWin32CursorMoveAt time.Time
	queryCursorFn         func() (dxgiWin32CursorInfo, bool)

	reqCh                   chan *dxgiReadReq
	closeCh                 chan struct{}
	workerDone              chan struct{}
	closed                  atomic.Bool
	hideCursorAtomic        atomic.Bool
	cursorToggleEmitPending atomic.Bool
	lastFrameMaskedOut      atomic.Bool
}

// ProtectedContentMaskedOut reports whether the most recently acquired DXGI
// desktop frame indicated DWM masked out protected/affinity content as black.
func (s *DXGIDisplayStream) ProtectedContentMaskedOut() bool {
	return s != nil && s.lastFrameMaskedOut.Load()
}

// StartDXGIDisplayStream initializes D3D11 + IDXGIOutputDuplication for monitor
// on an OS thread attached to the currently active input desktop.
func StartDXGIDisplayStream(monitor Monitor, hideCursor bool) (*DXGIDisplayStream, error) {
	if err := procD3D11CreateDevice.Find(); err != nil {
		return nil, fmt.Errorf("d3d11.dll unavailable: %w", err)
	}

	s := &DXGIDisplayStream{
		hideCursor:        hideCursor,
		lastFilledStaging: -1,
		reqCh:             make(chan *dxgiReadReq),
		closeCh:           make(chan struct{}),
		workerDone:        make(chan struct{}),
	}
	s.hideCursorAtomic.Store(hideCursor)
	initDone := make(chan error, 1)
	go s.runWorker(monitor, initDone)
	if err := <-initDone; err != nil {
		<-s.workerDone
		return nil, err
	}
	return s, nil
}

// SetHideCursor updates remote cursor compositing live without restarting
// DXGI Desktop Duplication.
func (s *DXGIDisplayStream) SetHideCursor(hide bool) {
	if s == nil {
		return
	}
	if s.hideCursorAtomic.Swap(hide) != hide {
		s.cursorToggleEmitPending.Store(true)
	}
}

func dxgiDesktopName(hDesk uintptr) string {
	var buf [128]uint16
	var needed uint32
	ok, _, _ := procDXGIGetUserObjInfoW.Call(
		hDesk,
		dxgiUOIDesktopName,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)*2),
		uintptr(unsafe.Pointer(&needed)),
	)
	if ok == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:])
}

func attachDXGIInputDesktop() (uintptr, string, error) {
	hDesk, _, callErr := procDXGIOpenInputDesktop.Call(0, 0, uintptr(windows.MAXIMUM_ALLOWED))
	if hDesk == 0 {
		if errno, ok := callErr.(syscall.Errno); ok && errno == windows.ERROR_ACCESS_DENIED {
			return 0, "", fmt.Errorf("%w: OpenInputDesktop access denied", ErrDXGIAccessLost)
		}
		return 0, "", nil
	}
	name := dxgiDesktopName(hDesk)
	if ok, _, setErr := procDXGISetThreadDesktop.Call(hDesk); ok == 0 {
		_, _, _ = procDXGICloseDesktop.Call(hDesk)
		if errno, ok := setErr.(syscall.Errno); ok && errno == windows.ERROR_ACCESS_DENIED {
			return 0, "", fmt.Errorf("%w: SetThreadDesktop access denied", ErrDXGIAccessLost)
		}
		if strings.EqualFold(name, "Winlogon") {
			return 0, "", fmt.Errorf("%w: SetThreadDesktop(Winlogon) failed: %v", ErrDXGIAccessLost, setErr)
		}
		return 0, "", nil
	}
	return hDesk, name, nil
}

func closeDeferredDXGIDesktop(hDesk uintptr) {
	for attempt := 0; attempt < 10; attempt++ {
		if ok, _, _ := procDXGICloseDesktop.Call(hDesk); ok != 0 {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func (s *DXGIDisplayStream) runWorker(monitor Monitor, initDone chan<- error) {
	runtime.LockOSThread()
	desktopAttached := false
	defer func() {
		// If SetThreadDesktop bound this OS thread to a specific desktop (such
		// as Winlogon), keep the thread locked on goroutine exit so Go
		// terminates it instead of returning it to the shared thread pool.
		if !desktopAttached {
			runtime.UnlockOSThread()
		}
		close(s.workerDone)
	}()

	origDesk, _, _ := procDXGIGetThreadDesktop.Call(uintptr(windows.GetCurrentThreadId()))
	hDesk, deskName, attachErr := attachDXGIInputDesktop()
	if attachErr != nil {
		initDone <- attachErr
		return
	}
	if hDesk != 0 {
		desktopAttached = true
		defer func() {
			if origDesk != 0 && origDesk != hDesk {
				_, _, _ = procDXGISetThreadDesktop.Call(origDesk)
			}
			if ok, _, _ := procDXGICloseDesktop.Call(hDesk); ok == 0 {
				go closeDeferredDXGIDesktop(hDesk)
			}
		}()
		s.Desktop = deskName
	}

	if err := s.initOnWorker(monitor); err != nil {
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
				req.err = errors.New("DXGI stream closed")
				close(req.done)
				return
			}
			req.got, req.err = s.readFrameOnWorker(req.out, req.timeoutMs)
			close(req.done)
		}
	}
}

func createD3D11Device(adapter *comObject) (*comObject, *comObject, error) {
	var device, devCtx *comObject
	var featureLevel uintptr
	driverType := d3dDriverTypeHardware
	adapterPtr := uintptr(0)
	if adapter != nil {
		// Per D3D11CreateDevice docs, DriverType MUST be D3D_DRIVER_TYPE_UNKNOWN
		// whenever a non-NULL IDXGIAdapter is provided.
		driverType = d3dDriverTypeUnknown
		adapterPtr = uintptr(unsafe.Pointer(adapter))
	}
	hr, _, _ := procD3D11CreateDevice.Call(
		adapterPtr,
		driverType,
		0,
		d3d11CreateBgraSupport,
		0,
		0,
		d3d11SDKVersion,
		uintptr(unsafe.Pointer(&device)),
		uintptr(unsafe.Pointer(&featureLevel)),
		uintptr(unsafe.Pointer(&devCtx)),
	)
	if !hresultOK(hr) || device == nil || devCtx == nil {
		comRelease(device)
		comRelease(devCtx)
		return nil, nil, fmt.Errorf("D3D11CreateDevice failed: 0x%08x", uint32(hr))
	}
	return device, devCtx, nil
}

func selectDXGIAdapterAndOutput(monitor Monitor) (*comObject, *comObject, image.Rectangle, error) {
	if err := procCreateDXGIFactory1.Find(); err != nil {
		return nil, nil, image.Rectangle{}, err
	}
	var factory *comObject
	hr, _, _ := procCreateDXGIFactory1.Call(uintptr(unsafe.Pointer(&iidIDXGIFactory1)), uintptr(unsafe.Pointer(&factory)))
	if !hresultOK(hr) || factory == nil || factory.vtbl == nil {
		comRelease(factory)
		return nil, nil, image.Rectangle{}, fmt.Errorf("CreateDXGIFactory1 failed: 0x%08x", uint32(hr))
	}
	defer comRelease(factory)

	type entry struct {
		adapter *comObject
		output  *comObject
		bounds  image.Rectangle
	}
	var entries []entry
	var adapters []*comObject
	var candidates []dxgiOutputCandidate
	defer func() {
		for _, e := range entries {
			if e.output != nil {
				comRelease(e.output)
			}
		}
		for _, a := range adapters {
			if a != nil {
				comRelease(a)
			}
		}
	}()

	for aIdx := uint32(0); aIdx < 8; aIdx++ {
		var adapter *comObject
		// IDXGIFactory::EnumAdapters is slot 7.
		hr, _, _ = syscall.SyscallN(factory.vtbl[7], uintptr(unsafe.Pointer(factory)), uintptr(aIdx), uintptr(unsafe.Pointer(&adapter)))
		if !hresultOK(hr) || adapter == nil || adapter.vtbl == nil {
			break
		}
		adapters = append(adapters, adapter)
		for oIdx := uint32(0); oIdx < 16; oIdx++ {
			var out *comObject
			// IDXGIAdapter::EnumOutputs is slot 7.
			hr, _, _ = syscall.SyscallN(adapter.vtbl[7], uintptr(unsafe.Pointer(adapter)), uintptr(oIdx), uintptr(unsafe.Pointer(&out)))
			if !hresultOK(hr) || out == nil {
				break
			}
			var desc dxgiOutputDesc
			if out.vtbl != nil {
				hr, _, _ = syscall.SyscallN(out.vtbl[7], uintptr(unsafe.Pointer(out)), uintptr(unsafe.Pointer(&desc)))
			} else {
				hr = 0x80004003
			}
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
			candidates = append(candidates, dxgiOutputCandidate{index: len(entries), bounds: bounds})
			entries = append(entries, entry{adapter: adapter, output: out, bounds: bounds})
		}
	}
	if len(candidates) == 0 {
		return nil, nil, image.Rectangle{}, fmt.Errorf("%w: no attached DXGI outputs found across adapters", ErrDXGIAccessLost)
	}

	picked := matchDXGIOutputIndex(candidates, monitor)
	selectedAdapter := entries[picked].adapter
	selectedOutput := entries[picked].output
	selectedBounds := entries[picked].bounds
	entries[picked].output = nil
	for i := range adapters {
		if adapters[i] == selectedAdapter {
			adapters[i] = nil
			break
		}
	}
	return selectedAdapter, selectedOutput, selectedBounds, nil
}

func (s *DXGIDisplayStream) initOnWorker(monitor Monitor) error {
	var device, devCtx, adapter, output *comObject
	var outBounds image.Rectangle

	if matchedAdapter, matchedOutput, matchedBounds, err := selectDXGIAdapterAndOutput(monitor); err == nil {
		adapter = matchedAdapter
		output = matchedOutput
		outBounds = matchedBounds
		defer comRelease(adapter)
		defer comRelease(output)
		device, devCtx, err = createD3D11Device(adapter)
		if err != nil {
			return err
		}
	} else {
		var devErr error
		device, devCtx, devErr = createD3D11Device(nil)
		if devErr != nil {
			return devErr
		}
		dxgiDev, hr := comQueryInterface(device, &iidIDXGIDevice)
		if !hresultOK(hr) || dxgiDev == nil {
			comRelease(devCtx)
			comRelease(device)
			return fmt.Errorf("QueryInterface(IDXGIDevice) failed: 0x%08x", uint32(hr))
		}
		defer comRelease(dxgiDev)

		// IDXGIDevice::GetAdapter is slot 7 (IUnknown 3 + IDXGIObject 4).
		if dxgiDev.vtbl != nil {
			hr, _, _ = syscall.SyscallN(dxgiDev.vtbl[7], uintptr(unsafe.Pointer(dxgiDev)), uintptr(unsafe.Pointer(&adapter)))
		}
		if !hresultOK(hr) || adapter == nil {
			comRelease(devCtx)
			comRelease(device)
			return fmt.Errorf("IDXGIDevice.GetAdapter failed: 0x%08x", uint32(hr))
		}
		defer comRelease(adapter)

		output, outBounds, err = selectDXGIOutput(adapter, monitor)
		if err != nil {
			comRelease(devCtx)
			comRelease(device)
			return err
		}
		defer comRelease(output)
	}

	output1, hr := comQueryInterface(output, &iidIDXGIOutput1)
	if !hresultOK(hr) || output1 == nil {
		comRelease(devCtx)
		comRelease(device)
		return fmt.Errorf("QueryInterface(IDXGIOutput1) failed: 0x%08x", uint32(hr))
	}
	defer comRelease(output1)

	// IDXGIOutput1::DuplicateOutput is slot 22.
	var dupl *comObject
	if output1.vtbl != nil {
		hr, _, _ = syscall.SyscallN(output1.vtbl[22], uintptr(unsafe.Pointer(output1)), uintptr(unsafe.Pointer(device)), uintptr(unsafe.Pointer(&dupl)))
	}
	if !hresultOK(hr) || dupl == nil {
		comRelease(devCtx)
		comRelease(device)
		return classifyDXGIHRESULT("IDXGIOutput1.DuplicateOutput", uint32(hr))
	}

	w := outBounds.Dx()
	h := outBounds.Dy()
	if w <= 0 || h <= 0 {
		comRelease(dupl)
		comRelease(devCtx)
		comRelease(device)
		return fmt.Errorf("invalid DXGI output dimensions %dx%d", w, h)
	}

	s.bounds = outBounds
	s.Width = w
	s.Height = h
	s.device = device
	s.devCtx = devCtx
	s.dupl = dupl
	return nil
}

// FrameSize returns the byte size of one BGRA frame.
func (s *DXGIDisplayStream) FrameSize() int {
	return s.Width * s.Height * 4
}

// ReadFrame acquires the next desktop frame up to timeoutMs and writes tightly
// packed BGRA bytes into out. Returns (true, nil) if a new frame was produced,
// (false, nil) on timeout without desktop updates, or an error on lost access / fatal failure.
func (s *DXGIDisplayStream) ReadFrame(out []byte, timeoutMs uint32) (bool, error) {
	if s == nil || s.closed.Load() {
		return false, errors.New("DXGI stream closed")
	}
	if len(out) < s.FrameSize() {
		return false, errors.New("DXGI frame buffer too small")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed.Load() {
		return false, errors.New("DXGI stream closed")
	}
	req := &dxgiReadReq{
		out:       out,
		timeoutMs: timeoutMs,
		done:      make(chan struct{}),
	}
	select {
	case s.reqCh <- req:
	case <-s.closeCh:
		return false, errors.New("DXGI stream closed")
	}
	// Once handed to the worker, always wait for req.done so the worker cannot
	// still be writing into caller-owned out after ReadFrame returns.
	<-req.done
	if s.closed.Load() {
		return false, errors.New("DXGI stream closed")
	}
	return req.got, req.err
}

func (s *DXGIDisplayStream) readFrameOnWorker(out []byte, timeoutMs uint32) (bool, error) {
	if s.closed.Load() || s.dupl == nil || s.dupl.vtbl == nil {
		return false, errors.New("DXGI stream closed")
	}
	s.hideCursor = s.hideCursorAtomic.Load()
	toggleEmit := s.cursorToggleEmitPending.Swap(false)
	if toggleEmit && !s.hideCursor {
		// Invalidate any pre-hide cached pointer shape so revealing the remote
		// cursor mid-session immediately refreshes via Win32 fallback if DXGI
		// does not deliver a fresh shape on the next frame.
		s.hasPointer = false
		if !s.pointerVis {
			s.seenDXGIVisible = false
		}
		s.lastWin32CursorMoveAt = time.Now()
	}

	if s.hideCursor {
		s.staleDXGIPtr.reset()
	}

	sliced := shouldUseSlicedAcquireForDXGIWin32Cursor(
		s.hideCursor,
		s.hasFrame,
		toggleEmit,
		s.pointerVis,
		s.seenDXGIVisible,
		s.fallbackVis,
	)
	sliceMs := selectDXGIWin32CursorAcquireSliceMs(time.Now(), s.lastWin32CursorMoveAt, toggleEmit)

	tryAcquire := func(waitMs uint32) (dxgiAcquireAttemptOutcome, error) {
		var frameInfo dxgiOutDuplFrameInfo
		var desktopRes *comObject
		// IDXGIOutputDuplication::AcquireNextFrame is slot 8.
		hr, _, _ := syscall.SyscallN(
			s.dupl.vtbl[8],
			uintptr(unsafe.Pointer(s.dupl)),
			uintptr(waitMs),
			uintptr(unsafe.Pointer(&frameInfo)),
			uintptr(unsafe.Pointer(&desktopRes)),
		)
		if uint32(hr) == dxgiErrWaitTimeout {
			return dxgiAcquireTimeout, nil
		}
		if !hresultOK(hr) {
			return dxgiAcquireError, classifyDXGIHRESULT("AcquireNextFrame", uint32(hr))
		}
		frameReleased := false
		releaseAcquiredFrame := func() {
			if frameReleased {
				return
			}
			frameReleased = true
			if desktopRes != nil {
				comRelease(desktopRes)
				desktopRes = nil
			}
			// IDXGIOutputDuplication::ReleaseFrame is slot 14.
			if s.dupl != nil && s.dupl.vtbl != nil {
				_, _, _ = syscall.SyscallN(s.dupl.vtbl[14], uintptr(unsafe.Pointer(s.dupl)))
			}
		}
		defer releaseAcquiredFrame()

		pointerChanged := false
		if frameInfo.LastMouseUpdateTime != 0 {
			s.staleDXGIPtr.reset()
			newVis := frameInfo.PointerPosition.Visible != 0
			newX := int(frameInfo.PointerPosition.Position.X)
			newY := int(frameInfo.PointerPosition.Position.Y)
			if !s.hideCursor {
				pointerChanged = dxgiPointerStateChanged(
					s.pointerVis, newVis,
					s.pointerX, s.pointerY, newX, newY,
					frameInfo.PointerShapeBufferSize,
				)
			}
			if newVis {
				s.seenDXGIVisible = true
				if s.hasPointer {
					s.fallbackVis = false
				}
			}
			s.pointerVis = newVis
			s.pointerX = newX
			s.pointerY = newY
			if !s.hideCursor && frameInfo.PointerShapeBufferSize > 0 {
				s.updatePointerShape(frameInfo.PointerShapeBufferSize)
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

		if !toggleEmit && shouldSkipDXGIUnchangedFrame(s.hideCursor, s.hasFrame, frameInfo.LastPresentTime, pointerChanged) {
			return dxgiAcquireSkipped, nil
		}

		needsComposite := dxgiNeedsCursorComposite(s.hideCursor, s.pointerVis, s.hasPointer)
		needsFallbackComposite := !s.hideCursor && !needsComposite && s.fallbackVis && len(s.fallbackBGRA) > 0
		desktopUpdated := frameInfo.LastPresentTime != 0 || !s.hasFrame

		if dxgiShouldBypassBackbuffer(s.hideCursor) {
			// Fast path: hideCursor=true never needs cursor compositing, so copy
			// directly into caller-owned out without allocating s.lastBGRA.
			if desktopUpdated {
				if desktopRes == nil {
					return dxgiAcquireSkipped, nil
				}
				if err := s.copyDesktopResourceIntoLocked(desktopRes, out, releaseAcquiredFrame); err != nil {
					return dxgiAcquireError, err
				}
				s.hasFrame = true
				s.lastBGRAValid = false
				toggleEmit = false
				s.lastFrameMaskedOut.Store(frameInfo.ProtectedContentMaskedOut != 0)
				return dxgiAcquireProduced, nil
			}
			if toggleEmit && s.hydrateLastBGRAFromStagingLocked() {
				toggleEmit = false
				releaseAcquiredFrame()
				copy(out, s.lastBGRA)
				s.lastBGRAValid = false
				return dxgiAcquireProduced, nil
			}
			return dxgiAcquireSkipped, nil
		}

		// When hideCursor=false, always maintain s.lastBGRA on desktop presents
		// even if the hardware cursor is transiently invisible so a subsequent
		// hidden->visible pointer transition with LastPresentTime==0 (and possibly
		// nil desktopRes) still has an up-to-date clean desktop to composite onto.
		if desktopUpdated {
			if desktopRes == nil {
				return dxgiAcquireSkipped, nil
			}
			if len(s.lastBGRA) < s.FrameSize() {
				s.lastBGRA = make([]byte, s.FrameSize())
			}
			if err := s.copyDesktopResourceIntoLocked(desktopRes, s.lastBGRA, releaseAcquiredFrame); err != nil {
				return dxgiAcquireError, err
			}
			s.hasFrame = true
			s.lastBGRAValid = true
		} else if !s.lastBGRAValid {
			releaseAcquiredFrame()
			if !s.hydrateLastBGRAFromStagingLocked() {
				return dxgiAcquireSkipped, nil
			}
		} else {
			releaseAcquiredFrame()
		}

		if !s.hasFrame {
			return dxgiAcquireSkipped, nil
		}
		toggleEmit = false
		s.lastFrameMaskedOut.Store(frameInfo.ProtectedContentMaskedOut != 0)
		copy(out, s.lastBGRA)
		if needsComposite {
			compositeDXGIPointer(out, s.Width, s.Height, s.pointerX, s.pointerY, s.pointerInfo, s.pointerBuf)
		} else if needsFallbackComposite {
			compositeStraightAlphaCursorBGRA(out, s.Width, s.Height, s.fallbackX, s.fallbackY, s.fallbackBGRA, s.fallbackW, s.fallbackH)
		}
		return dxgiAcquireProduced, nil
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
			if s.hydrateLastBGRAFromStagingLocked() {
				toggleEmit = false
				copy(out, s.lastBGRA)
				if !s.hideCursor {
					if dxgiNeedsCursorComposite(s.hideCursor, s.pointerVis, s.hasPointer) {
						compositeDXGIPointer(out, s.Width, s.Height, s.pointerX, s.pointerY, s.pointerInfo, s.pointerBuf)
					} else if s.fallbackVis && len(s.fallbackBGRA) > 0 {
						compositeStraightAlphaCursorBGRA(out, s.Width, s.Height, s.fallbackX, s.fallbackY, s.fallbackBGRA, s.fallbackW, s.fallbackH)
					}
				} else {
					s.lastBGRAValid = false
				}
				return true, nil
			}
		}
		return false, nil
	}

	produced, err := runDXGISlicedAcquire(
		timeoutMs,
		sliced,
		sliceMs,
		time.Now,
		s.closed.Load,
		tryAcquire,
		onTimeout,
	)
	if !produced && err == nil && toggleEmit && s.hasFrame {
		// Preserve a live HideCursor toggle across transient staging-map failure
		// or skip limits so the next ReadFrame retries immediately.
		s.cursorToggleEmitPending.Store(true)
	}
	return produced, err
}

func dxgiShouldBypassBackbuffer(hideCursor bool) bool {
	return hideCursor
}

func dxgiNeedsCursorComposite(hideCursor, pointerVis, hasPointer bool) bool {
	return !hideCursor && pointerVis && hasPointer
}

func dxgiPointerStateChanged(prevVis, newVis bool, prevX, prevY, newX, newY int, shapeBufSize uint32) bool {
	if shapeBufSize > 0 {
		return true
	}
	if prevVis != newVis {
		return true
	}
	return newVis && (prevX != newX || prevY != newY)
}

func shouldSkipDXGIUnchangedFrame(hideCursor, hasFrame bool, lastPresentTime int64, pointerChanged bool) bool {
	if !hasFrame || lastPresentTime != 0 {
		return false
	}
	if hideCursor {
		return true
	}
	return !pointerChanged
}

func (s *DXGIDisplayStream) updatePointerShape(needed uint32) {
	if needed == 0 || needed > 4<<20 || s.dupl == nil || s.dupl.vtbl == nil {
		return
	}
	if uint32(len(s.pointerBuf)) < needed {
		s.pointerBuf = make([]byte, needed)
	}
	var reqSize uint32
	var info dxgiOutDuplPointerShapeInfo
	// IDXGIOutputDuplication::GetFramePointerShape is slot 11.
	hr, _, _ := syscall.SyscallN(
		s.dupl.vtbl[11],
		uintptr(unsafe.Pointer(s.dupl)),
		uintptr(len(s.pointerBuf)),
		uintptr(unsafe.Pointer(&s.pointerBuf[0])),
		uintptr(unsafe.Pointer(&reqSize)),
		uintptr(unsafe.Pointer(&info)),
	)
	if uint32(hr) == dxgiErrMoreData && reqSize > uint32(len(s.pointerBuf)) && reqSize <= 4<<20 {
		s.pointerBuf = make([]byte, reqSize)
		hr, _, _ = syscall.SyscallN(
			s.dupl.vtbl[11],
			uintptr(unsafe.Pointer(s.dupl)),
			uintptr(len(s.pointerBuf)),
			uintptr(unsafe.Pointer(&s.pointerBuf[0])),
			uintptr(unsafe.Pointer(&reqSize)),
			uintptr(unsafe.Pointer(&info)),
		)
	}
	if hresultOK(hr) {
		s.pointerInfo = info
		s.hasPointer = true
		s.fallbackVis = false
	}
}

func (s *DXGIDisplayStream) copyDesktopResourceIntoLocked(desktopRes *comObject, dst []byte, releaseFrame func()) error {
	srcTex, hr := comQueryInterface(desktopRes, &iidID3D11Texture2)
	if !hresultOK(hr) || srcTex == nil || srcTex.vtbl == nil {
		return fmt.Errorf("QueryInterface(ID3D11Texture2D) failed: 0x%08x", uint32(hr))
	}

	var srcDesc d3d11Texture2DDesc
	// ID3D11Texture2D::GetDesc is slot 10.
	_, _, _ = syscall.SyscallN(srcTex.vtbl[10], uintptr(unsafe.Pointer(srcTex)), uintptr(unsafe.Pointer(&srcDesc)))
	if srcDesc.Width == 0 || srcDesc.Height == 0 {
		comRelease(srcTex)
		return fmt.Errorf("%w: DXGI frame texture has zero size", ErrDXGIAccessLost)
	}
	if srcDesc.Format != dxgiFormatBGRA8UNorm && srcDesc.Format != dxgiFormatBGRA8UNormSRGB {
		comRelease(srcTex)
		return fmt.Errorf("unsupported DXGI desktop pixel format: %d", srcDesc.Format)
	}
	if int(srcDesc.Width) != s.Width || int(srcDesc.Height) != s.Height {
		comRelease(srcTex)
		return fmt.Errorf("%w: DXGI output dimensions changed (%dx%d -> %dx%d)", ErrDXGIAccessLost, s.Width, s.Height, srcDesc.Width, srcDesc.Height)
	}

	slot := s.stagingIdx & 1
	if s.stagingTex[slot] == nil {
		if err := s.ensureStagingTextureLocked(slot); err != nil {
			comRelease(srcTex)
			return err
		}
	}
	staging := s.stagingTex[slot]
	if s.devCtx == nil || s.devCtx.vtbl == nil || staging == nil {
		comRelease(srcTex)
		return errors.New("DXGI device context not initialized")
	}

	// ID3D11DeviceContext::CopyResource is slot 47.
	_, _, _ = syscall.SyscallN(s.devCtx.vtbl[47], uintptr(unsafe.Pointer(s.devCtx)), uintptr(unsafe.Pointer(staging)), uintptr(unsafe.Pointer(srcTex)))
	comRelease(srcTex)
	s.lastFilledStaging = slot
	s.stagingIdx = (slot + 1) & 1

	// Release desktopRes and dupl.ReleaseFrame() immediately after CopyResource
	// (and pointer shape grab) BEFORE Map and CPU copy so DWM is never blocked.
	if releaseFrame != nil {
		releaseFrame()
	}

	var mapped d3d11MappedSubresource
	// ID3D11DeviceContext::Map is slot 14.
	hr, _, _ = syscall.SyscallN(s.devCtx.vtbl[14], uintptr(unsafe.Pointer(s.devCtx)), uintptr(unsafe.Pointer(staging)), 0, d3d11MapRead, 0, uintptr(unsafe.Pointer(&mapped)))
	if !hresultOK(hr) || mapped.PData == nil {
		return fmt.Errorf("ID3D11DeviceContext.Map failed: 0x%08x", uint32(hr))
	}
	defer func() {
		// ID3D11DeviceContext::Unmap is slot 15.
		if s.devCtx != nil && s.devCtx.vtbl != nil && staging != nil {
			_, _, _ = syscall.SyscallN(s.devCtx.vtbl[15], uintptr(unsafe.Pointer(s.devCtx)), uintptr(unsafe.Pointer(staging)), 0)
		}
	}()

	rowBytes := s.Width * 4
	pitch := int(mapped.RowPitch)
	if pitch < rowBytes {
		return fmt.Errorf("unexpected DXGI row pitch %d < %d", pitch, rowBytes)
	}
	totalBytes := s.Height * rowBytes
	if len(dst) < totalBytes {
		return errors.New("DXGI frame buffer smaller than frame")
	}
	if mapped.RowPitch == uint32(rowBytes) {
		copy(dst[:totalBytes], unsafe.Slice((*byte)(mapped.PData), totalBytes))
		return nil
	}
	srcBase := unsafe.Slice((*byte)(mapped.PData), pitch*s.Height)
	for row := 0; row < s.Height; row++ {
		copy(dst[row*rowBytes:(row+1)*rowBytes], srcBase[row*pitch:row*pitch+rowBytes])
	}
	return nil
}

func (s *DXGIDisplayStream) ensureStagingTextureLocked(slot int) error {
	if s.device == nil || s.device.vtbl == nil {
		return errors.New("DXGI D3D11 device not initialized")
	}
	if slot < 0 || slot >= len(s.stagingTex) {
		return errors.New("invalid DXGI staging slot")
	}
	desc := d3d11Texture2DDesc{
		Width:          uint32(s.Width),
		Height:         uint32(s.Height),
		MipLevels:      1,
		ArraySize:      1,
		Format:         dxgiFormatBGRA8UNorm,
		SampleDesc:     dxgiSampleDesc{Count: 1, Quality: 0},
		Usage:          d3d11UsageStaging,
		BindFlags:      0,
		CPUAccessFlags: d3d11CPUAccessRead,
		MiscFlags:      0,
	}
	var tex *comObject
	// ID3D11Device::CreateTexture2D is slot 5.
	hr, _, _ := syscall.SyscallN(s.device.vtbl[5], uintptr(unsafe.Pointer(s.device)), uintptr(unsafe.Pointer(&desc)), 0, uintptr(unsafe.Pointer(&tex)))
	if !hresultOK(hr) || tex == nil {
		return fmt.Errorf("ID3D11Device.CreateTexture2D failed: 0x%08x", uint32(hr))
	}
	s.stagingTex[slot] = tex
	return nil
}

// Close stops the DXGI worker thread and releases all DXGI/D3D11 COM
// interfaces and any attached desktop handle.
func (s *DXGIDisplayStream) Close() error {
	if s == nil || !s.closed.CompareAndSwap(false, true) {
		return nil
	}
	close(s.closeCh)
	<-s.workerDone
	return nil
}

func (s *DXGIDisplayStream) releaseCOMOnWorker() {
	s.lastFilledStaging = -1
	for i := range s.stagingTex {
		comRelease(s.stagingTex[i])
		s.stagingTex[i] = nil
	}
	comRelease(s.dupl)
	s.dupl = nil
	comRelease(s.devCtx)
	s.devCtx = nil
	comRelease(s.device)
	s.device = nil
}

type dxgiOutputCandidate struct {
	index  int
	bounds image.Rectangle
}

func selectDXGIOutput(adapter *comObject, monitor Monitor) (*comObject, image.Rectangle, error) {
	var outputs []*comObject
	var candidates []dxgiOutputCandidate
	defer func() {
		for _, ptr := range outputs {
			if ptr != nil {
				comRelease(ptr)
			}
		}
	}()

	if adapter == nil || adapter.vtbl == nil {
		return nil, image.Rectangle{}, errors.New("nil DXGI adapter")
	}
	for idx := uint32(0); idx < 16; idx++ {
		var out *comObject
		// IDXGIAdapter::EnumOutputs is slot 7.
		hr, _, _ := syscall.SyscallN(adapter.vtbl[7], uintptr(unsafe.Pointer(adapter)), uintptr(idx), uintptr(unsafe.Pointer(&out)))
		if !hresultOK(hr) || out == nil {
			break
		}
		var desc dxgiOutputDesc
		// IDXGIOutput::GetDesc is slot 7.
		if out.vtbl != nil {
			hr, _, _ = syscall.SyscallN(out.vtbl[7], uintptr(unsafe.Pointer(out)), uintptr(unsafe.Pointer(&desc)))
		} else {
			hr = 0x80004003
		}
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
		outputs = append(outputs, out)
		candidates = append(candidates, dxgiOutputCandidate{index: int(idx), bounds: bounds})
	}
	if len(candidates) == 0 {
		return nil, image.Rectangle{}, errors.New("no attached DXGI outputs found")
	}

	picked := matchDXGIOutputIndex(candidates, monitor)
	selected := outputs[picked]
	outputs[picked] = nil
	return selected, candidates[picked].bounds, nil
}

func matchDXGIOutputIndex(candidates []dxgiOutputCandidate, monitor Monitor) int {
	for i, c := range candidates {
		if c.bounds == monitor.Bounds {
			return i
		}
	}
	for i, c := range candidates {
		if c.bounds.Min == monitor.Bounds.Min {
			return i
		}
	}
	if monitor.ID >= 0 && monitor.ID < len(candidates) {
		return monitor.ID
	}
	return 0
}

func compositeDXGIPointer(
	bgra []byte,
	width, height int,
	px, py int,
	info dxgiOutDuplPointerShapeInfo,
	shape []byte,
) {
	cw := int(info.Width)
	ch := int(info.Height)
	pitch := int(info.Pitch)
	if width <= 0 || height <= 0 || cw <= 0 || ch <= 0 || pitch <= 0 {
		return
	}
	stride := width * 4
	if len(bgra) < height*stride {
		return
	}
	if info.Type == dxgiOutDuplPointerMonochrome {
		ch /= 2
		if ch <= 0 || (cw+7)/8 > pitch {
			return
		}
	}

	switch info.Type {
	case dxgiOutDuplPointerMonochrome:
		xorOffset := ch * pitch
		if len(shape) < xorOffset*2 {
			return
		}
		for row := 0; row < ch; row++ {
			dy := py + row
			if dy < 0 || dy >= height {
				continue
			}
			for col := 0; col < cw; col++ {
				dx := px + col
				if dx < 0 || dx >= width {
					continue
				}
				byteIdx := col >> 3
				mask := byte(0x80 >> (uint(col) & 7))
				andBit := (shape[row*pitch+byteIdx] & mask) != 0
				xorBit := (shape[xorOffset+row*pitch+byteIdx] & mask) != 0
				off := dy*stride + dx*4
				if !andBit {
					if xorBit {
						bgra[off], bgra[off+1], bgra[off+2], bgra[off+3] = 255, 255, 255, 255
					} else {
						bgra[off], bgra[off+1], bgra[off+2], bgra[off+3] = 0, 0, 0, 255
					}
				} else if xorBit {
					bgra[off] ^= 0xFF
					bgra[off+1] ^= 0xFF
					bgra[off+2] ^= 0xFF
				}
			}
		}
	case dxgiOutDuplPointerColor:
		if len(shape) < ch*pitch {
			return
		}
		for row := 0; row < ch; row++ {
			dy := py + row
			if dy < 0 || dy >= height {
				continue
			}
			for col := 0; col < cw; col++ {
				dx := px + col
				if dx < 0 || dx >= width {
					continue
				}
				sOff := row*pitch + col*4
				if sOff+3 >= len(shape) {
					continue
				}
				alpha := uint32(shape[sOff+3])
				if alpha == 0 {
					continue
				}
				dOff := dy*stride + dx*4
				if alpha == 255 {
					bgra[dOff] = shape[sOff]
					bgra[dOff+1] = shape[sOff+1]
					bgra[dOff+2] = shape[sOff+2]
					bgra[dOff+3] = 255
				} else {
					inv := 255 - alpha
					bgra[dOff] = byte((uint32(shape[sOff])*alpha + uint32(bgra[dOff])*inv) / 255)
					bgra[dOff+1] = byte((uint32(shape[sOff+1])*alpha + uint32(bgra[dOff+1])*inv) / 255)
					bgra[dOff+2] = byte((uint32(shape[sOff+2])*alpha + uint32(bgra[dOff+2])*inv) / 255)
					bgra[dOff+3] = 255
				}
			}
		}
	case dxgiOutDuplPointerMaskedColor:
		if len(shape) < ch*pitch {
			return
		}
		for row := 0; row < ch; row++ {
			dy := py + row
			if dy < 0 || dy >= height {
				continue
			}
			for col := 0; col < cw; col++ {
				dx := px + col
				if dx < 0 || dx >= width {
					continue
				}
				sOff := row*pitch + col*4
				if sOff+3 >= len(shape) {
					continue
				}
				dOff := dy*stride + dx*4
				mask := shape[sOff+3]
				if mask == 0xFF {
					bgra[dOff] ^= shape[sOff]
					bgra[dOff+1] ^= shape[sOff+1]
					bgra[dOff+2] ^= shape[sOff+2]
				} else {
					bgra[dOff] = shape[sOff]
					bgra[dOff+1] = shape[sOff+1]
					bgra[dOff+2] = shape[sOff+2]
					bgra[dOff+3] = 255
				}
			}
		}
	}
}

func hresultOK(hr uintptr) bool {
	return int32(hr) >= 0
}

func comQueryInterface(obj *comObject, iid *windows.GUID) (*comObject, uintptr) {
	if obj == nil || obj.vtbl == nil || iid == nil {
		return nil, 0x80004003
	}
	var out *comObject
	hr, _, _ := syscall.SyscallN(obj.vtbl[0], uintptr(unsafe.Pointer(obj)), uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
	return out, hr
}

func comRelease(obj *comObject) {
	if obj != nil && obj.vtbl != nil {
		_, _, _ = syscall.SyscallN(obj.vtbl[2], uintptr(unsafe.Pointer(obj)))
	}
}

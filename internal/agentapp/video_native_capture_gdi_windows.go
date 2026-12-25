//go:build windows

package agentapp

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

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/media"
)

const (
	gdiSRCCOPY          = 0x00CC0020
	gdiDIBRGBColors     = 0
	gdiCursorShowing    = 0x00000001
	gdiCursorSuppressed = 0x00000002
	gdiIDCArrow         = 32512
	gdiDINormal         = 0x0003
	gdiDICompat         = 0x0004
	gdiUOIDesktopName   = 2
)

var (
	gdiUser32DLL            = windows.NewLazySystemDLL("user32.dll")
	gdiGDI32DLL             = windows.NewLazySystemDLL("gdi32.dll")
	procGDIGetDC            = gdiUser32DLL.NewProc("GetDC")
	procGDIReleaseDC        = gdiUser32DLL.NewProc("ReleaseDC")
	procGDIGetCursorInfo    = gdiUser32DLL.NewProc("GetCursorInfo")
	procGDIGetIconInfo      = gdiUser32DLL.NewProc("GetIconInfo")
	procGDILoadCursorW      = gdiUser32DLL.NewProc("LoadCursorW")
	procGDIDrawIconEx       = gdiUser32DLL.NewProc("DrawIconEx")
	procGDIOpenInputDesktop = gdiUser32DLL.NewProc("OpenInputDesktop")
	procGDIGetThreadDesktop = gdiUser32DLL.NewProc("GetThreadDesktop")
	procGDISetThreadDesktop = gdiUser32DLL.NewProc("SetThreadDesktop")
	procGDICloseDesktop     = gdiUser32DLL.NewProc("CloseDesktop")
	procGDIGetUserObjInfoW  = gdiUser32DLL.NewProc("GetUserObjectInformationW")

	procGDICreateCompatDC   = gdiGDI32DLL.NewProc("CreateCompatibleDC")
	procGDIDeleteDC         = gdiGDI32DLL.NewProc("DeleteDC")
	procGDICreateDIBSection = gdiGDI32DLL.NewProc("CreateDIBSection")
	procGDISelectObject     = gdiGDI32DLL.NewProc("SelectObject")
	procGDIDeleteObject     = gdiGDI32DLL.NewProc("DeleteObject")
	procGDIBitBlt           = gdiGDI32DLL.NewProc("BitBlt")
	procGDIFlush            = gdiGDI32DLL.NewProc("GdiFlush")
)

type gdiBitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

type gdiPoint struct {
	X int32
	Y int32
}

type gdiCursorInfo struct {
	CbSize      uint32
	Flags       uint32
	HCursor     uintptr
	PtScreenPos gdiPoint
}

type gdiIconInfo struct {
	FIcon    int32
	XHotspot uint32
	YHotspot uint32
	HbmMask  uintptr
	HbmColor uintptr
}

type gdiCaptureReq struct {
	convert func(bgra []byte, w, h int)
	err     error
	done    chan struct{}
}

type gdiCaptureStream struct {
	bounds           image.Rectangle
	srcW             int
	srcH             int
	hideCursorAtomic atomic.Bool
	desktop    string

	mu         sync.Mutex
	screenDC   uintptr
	memDC      uintptr
	dib        uintptr
	oldObj     uintptr
	bits       []byte
	lastCursor uintptr
	hotX       int
	hotY       int

	reqCh      chan *gdiCaptureReq
	closeCh    chan struct{}
	workerDone chan struct{}
	closed     atomic.Bool
}

func startGDICaptureStream(monitor capture.Monitor, hideCursor bool) (*gdiCaptureStream, error) {
	w := monitor.Bounds.Dx()
	h := monitor.Bounds.Dy()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("%w: invalid GDI monitor bounds %v", media.ErrNativeUnavailable, monitor.Bounds)
	}
	s := &gdiCaptureStream{
		bounds:     monitor.Bounds,
		srcW:       w,
		srcH:       h,
		reqCh:      make(chan *gdiCaptureReq),
		closeCh:    make(chan struct{}),
		workerDone: make(chan struct{}),
	}
	s.hideCursorAtomic.Store(hideCursor)
	initDone := make(chan error, 1)
	go s.runWorker(initDone)
	if err := <-initDone; err != nil {
		<-s.workerDone
		return nil, err
	}
	return s, nil
}

func attachGDIInputDesktop() (uintptr, string, error) {
	hDesk, _, callErr := procGDIOpenInputDesktop.Call(0, 0, uintptr(windows.MAXIMUM_ALLOWED))
	if hDesk == 0 {
		if errno, ok := callErr.(syscall.Errno); ok && errno == windows.ERROR_ACCESS_DENIED {
			return 0, "", fmt.Errorf("%w: OpenInputDesktop access denied", errVideoCaptureTransient)
		}
		return 0, "", nil
	}
	var buf [128]uint16
	var needed uint32
	name := ""
	if ok, _, _ := procGDIGetUserObjInfoW.Call(hDesk, gdiUOIDesktopName, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)*2), uintptr(unsafe.Pointer(&needed))); ok != 0 {
		name = windows.UTF16ToString(buf[:])
	}
	if ok, _, setErr := procGDISetThreadDesktop.Call(hDesk); ok == 0 {
		_, _, _ = procGDICloseDesktop.Call(hDesk)
		if errno, ok := setErr.(syscall.Errno); ok && errno == windows.ERROR_ACCESS_DENIED {
			return 0, "", fmt.Errorf("%w: SetThreadDesktop access denied", errVideoCaptureTransient)
		}
		if strings.EqualFold(name, "Winlogon") {
			return 0, "", fmt.Errorf("%w: SetThreadDesktop(Winlogon): %v", errVideoCaptureTransient, setErr)
		}
		return 0, "", nil
	}
	return hDesk, name, nil
}

func (s *gdiCaptureStream) runWorker(initDone chan<- error) {
	runtime.LockOSThread()
	desktopAttached := false
	defer func() {
		if !desktopAttached {
			runtime.UnlockOSThread()
		}
		close(s.workerDone)
	}()

	origDesk, _, _ := procGDIGetThreadDesktop.Call(uintptr(windows.GetCurrentThreadId()))
	hDesk, deskName, attachErr := attachGDIInputDesktop()
	if attachErr != nil {
		initDone <- attachErr
		return
	}
	if hDesk != 0 {
		desktopAttached = true
		defer func() {
			if origDesk != 0 && origDesk != hDesk {
				_, _, _ = procGDISetThreadDesktop.Call(origDesk)
			}
			_, _, _ = procGDICloseDesktop.Call(hDesk)
		}()
		s.desktop = deskName
	}

	if err := s.initGDIOnWorker(); err != nil {
		s.releaseGDIOnWorker()
		initDone <- err
		return
	}
	defer s.releaseGDIOnWorker()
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
				req.err = errors.New("GDI capture stream closed")
				close(req.done)
				return
			}
			req.err = s.captureOnWorker(req.convert)
			close(req.done)
		}
	}
}

func (s *gdiCaptureStream) initGDIOnWorker() error {
	screenDC, _, dcErr := procGDIGetDC.Call(0)
	if screenDC == 0 {
		return fmt.Errorf("%w: GetDC(0) failed: %v", errVideoCaptureTransient, dcErr)
	}
	s.screenDC = screenDC

	memDC, _, memErr := procGDICreateCompatDC.Call(screenDC)
	if memDC == 0 {
		return fmt.Errorf("%w: CreateCompatibleDC failed: %v", media.ErrNativeUnavailable, memErr)
	}
	s.memDC = memDC

	hdr := gdiBitmapInfoHeader{
		BiSize:        uint32(unsafe.Sizeof(gdiBitmapInfoHeader{})),
		BiWidth:       int32(s.srcW),
		BiHeight:      -int32(s.srcH), // top-down BGRA
		BiPlanes:      1,
		BiBitCount:    32,
		BiCompression: 0, // BI_RGB
	}
	var bitsPtr unsafe.Pointer
	dib, _, dibErr := procGDICreateDIBSection.Call(
		memDC,
		uintptr(unsafe.Pointer(&hdr)),
		gdiDIBRGBColors,
		uintptr(unsafe.Pointer(&bitsPtr)),
		0,
		0,
	)
	if dib == 0 || bitsPtr == nil {
		return fmt.Errorf("%w: CreateDIBSection(%dx%d) failed: %v", media.ErrNativeUnavailable, s.srcW, s.srcH, dibErr)
	}
	s.dib = dib
	s.oldObj, _, _ = procGDISelectObject.Call(memDC, dib)
	s.bits = unsafe.Slice((*byte)(bitsPtr), s.srcW*s.srcH*4)
	return nil
}

func (s *gdiCaptureStream) releaseGDIOnWorker() {
	if s.memDC != 0 && s.oldObj != 0 {
		_, _, _ = procGDISelectObject.Call(s.memDC, s.oldObj)
		s.oldObj = 0
	}
	if s.dib != 0 {
		_, _, _ = procGDIDeleteObject.Call(s.dib)
		s.dib = 0
	}
	s.bits = nil
	if s.memDC != 0 {
		_, _, _ = procGDIDeleteDC.Call(s.memDC)
		s.memDC = 0
	}
	if s.screenDC != 0 {
		_, _, _ = procGDIReleaseDC.Call(0, s.screenDC)
		s.screenDC = 0
	}
}

func (s *gdiCaptureStream) captureOnWorker(convert func(bgra []byte, w, h int)) error {
	if s.screenDC == 0 || s.memDC == 0 || len(s.bits) == 0 {
		return errors.New("GDI capture stream not initialized")
	}
	ok, _, bltErr := procGDIBitBlt.Call(
		s.memDC,
		0,
		0,
		uintptr(s.srcW),
		uintptr(s.srcH),
		s.screenDC,
		uintptr(s.bounds.Min.X),
		uintptr(s.bounds.Min.Y),
		gdiSRCCOPY,
	)
	if ok == 0 {
		return fmt.Errorf("%w: GDI BitBlt failed: %v", errVideoCaptureTransient, bltErr)
	}
	if !s.hideCursorAtomic.Load() {
		s.drawCursorOnWorker()
	}
	_, _, _ = procGDIFlush.Call()
	if convert != nil {
		convert(s.bits, s.srcW, s.srcH)
	}
	return nil
}

func (s *gdiCaptureStream) drawCursorOnWorker() {
	var ci gdiCursorInfo
	ci.CbSize = uint32(unsafe.Sizeof(ci))
	ok, _, _ := procGDIGetCursorInfo.Call(uintptr(unsafe.Pointer(&ci)))
	if ok == 0 || (ci.Flags&(gdiCursorShowing|gdiCursorSuppressed)) == 0 {
		return
	}
	hCursor := ci.HCursor
	if hCursor == 0 && procGDILoadCursorW.Find() == nil {
		hCursor, _, _ = procGDILoadCursorW.Call(0, gdiIDCArrow)
	}
	if hCursor == 0 {
		return
	}
	if hCursor != s.lastCursor {
		var ii gdiIconInfo
		if iok, _, _ := procGDIGetIconInfo.Call(hCursor, uintptr(unsafe.Pointer(&ii))); iok != 0 {
			s.hotX = int(ii.XHotspot)
			s.hotY = int(ii.YHotspot)
			if ii.HbmMask != 0 {
				_, _, _ = procGDIDeleteObject.Call(ii.HbmMask)
			}
			if ii.HbmColor != 0 {
				_, _, _ = procGDIDeleteObject.Call(ii.HbmColor)
			}
		} else {
			s.hotX = 0
			s.hotY = 0
		}
		s.lastCursor = hCursor
	}
	x, y, vis := gdiCursorDrawPos(int(ci.PtScreenPos.X), int(ci.PtScreenPos.Y), s.hotX, s.hotY, s.bounds)
	if !vis {
		return
	}
	_, _, _ = procGDIDrawIconEx.Call(
		s.memDC,
		uintptr(x),
		uintptr(y),
		hCursor,
		0,
		0,
		0,
		0,
		gdiDINormal|gdiDICompat,
	)
}

func (s *gdiCaptureStream) Capture(ctx context.Context, convert func(bgra []byte, w, h int)) error {
	if s == nil || s.closed.Load() {
		return errors.New("GDI capture stream closed")
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed.Load() {
		return errors.New("GDI capture stream closed")
	}
	req := &gdiCaptureReq{convert: convert, done: make(chan struct{})}
	select {
	case s.reqCh <- req:
	case <-s.closeCh:
		return errors.New("GDI capture stream closed")
	}
	<-req.done
	if s.closed.Load() {
		return errors.New("GDI capture stream closed")
	}
	return req.err
}

func (s *gdiCaptureStream) Close() error {
	if s == nil || !s.closed.CompareAndSwap(false, true) {
		return nil
	}
	close(s.closeCh)
	<-s.workerDone
	return nil
}

// gdiNativeCaptureSource captures the desktop via fast top-down DIB GDI BitBlt
// and converts frames in parallel to NV12 / AYUV / BGRA CPUFrameSurface for
// native hardware encoders (NVENC / MFT) when DXGI Desktop Duplication is
// stalled (e.g. Windows 11 NVIDIA WDDM DDA 0x887A0027 or lid-closed without VDD).
type gdiNativeCaptureSource struct {
	stream        *gdiCaptureStream
	dstW          int
	dstH          int
	chroma444     bool
	preferBGRA444 atomic.Bool
	slotPool      cpuFrameSlotPool
	pacer         gdiCapturePacer
	mu            sync.Mutex
}

func supportsNativeGDICaptureFallback() bool {
	return true
}

func openNativeGDIVideoCaptureSource(_ context.Context, monitor capture.Monitor, width, height, fps int, chroma444, hideCursor bool) (nativeVideoCaptureSource, error) {
	stream, err := startGDICaptureStream(monitor, hideCursor)
	if err != nil {
		return nil, err
	}
	slotBytes := width * height * 3 / 2
	if chroma444 {
		slotBytes = width * height * 4
	}
	return &gdiNativeCaptureSource{
		stream:    stream,
		dstW:      width,
		dstH:      height,
		chroma444: chroma444,
		slotPool:  newCPUFrameSlotPool(4, slotBytes),
		pacer:     newGDICapturePacer(fps),
	}, nil
}

func (s *gdiNativeCaptureSource) SetPreferBGRA444(prefer bool) {
	if s != nil {
		s.preferBGRA444.Store(prefer)
	}
}

func (s *gdiNativeCaptureSource) SetHideCursor(hide bool) {
	if s != nil && s.stream != nil {
		s.stream.hideCursorAtomic.Store(hide)
	}
}

func (s *gdiNativeCaptureSource) ReadSurface(ctx context.Context, _ uint32) (media.FrameSurface, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if wait := s.pacer.waitDuration(time.Now()); wait > 0 {
		if !sleepContext(ctx, wait) {
			return nil, ctx.Err()
		}
	}
	captureStart := time.Now()
	outBuf, releaseSlot := s.slotPool.acquire()
	preferBGRA := s.chroma444 && s.preferBGRA444.Load()
	err := s.stream.Capture(ctx, func(bgra []byte, srcW, srcH int) {
		switch {
		case s.chroma444 && preferBGRA:
			scaleBGRAScaled(bgra, srcW, srcH, outBuf, s.dstW, s.dstH)
		case s.chroma444:
			bgraToAYUVScaled(bgra, srcW, srcH, outBuf, s.dstW, s.dstH)
		default:
			bgraToNV12Scaled(bgra, srcW, srcH, outBuf, s.dstW, s.dstH)
		}
	})
	if err != nil {
		if releaseSlot != nil {
			releaseSlot()
		}
		return nil, err
	}
	now := time.Now()
	s.pacer.markCapturedAt(captureStart, now)
	pts := time.Duration(now.UnixNano())
	if s.chroma444 {
		fmtKind := media.PixelFormatAYUV
		if preferBGRA {
			fmtKind = media.PixelFormatBGRA
		}
		return &media.CPUFrameSurface{
			Width:     s.dstW,
			Height:    s.dstH,
			PixelFmt:  fmtKind,
			PTS:       pts,
			Planes:    [][]byte{outBuf},
			Strides:   []int{s.dstW * 4},
			ReleaseFn: releaseSlot,
		}, nil
	}
	yBytes := s.dstW * s.dstH
	return &media.CPUFrameSurface{
		Width:     s.dstW,
		Height:    s.dstH,
		PixelFmt:  media.PixelFormatNV12,
		PTS:       pts,
		Planes:    [][]byte{outBuf[:yBytes], outBuf[yBytes:]},
		Strides:   []int{s.dstW, s.dstW},
		ReleaseFn: releaseSlot,
	}, nil
}

func (s *gdiNativeCaptureSource) DeviceHandle() uintptr  { return 0 }
func (s *gdiNativeCaptureSource) Backend() string        { return "gdi" }
func (s *gdiNativeCaptureSource) CaptureMode() string    { return "gdi-cpu" }
func (s *gdiNativeCaptureSource) IsPollingCapture() bool { return true }
func (s *gdiNativeCaptureSource) Desktop() string {
	if s == nil || s.stream == nil {
		return ""
	}
	return s.stream.desktop
}
func (s *gdiNativeCaptureSource) Close() error {
	if s == nil || s.stream == nil {
		return nil
	}
	return s.stream.Close()
}

// gdiNV12WarmStream adapts gdiCaptureStream to dxgiWarmStream so software
// FFmpeg codecs (AV1/VP9) also bypass slow single-threaded gdigrab + swscale
// when Windows DXGI Desktop Duplication is stalled.
type gdiNV12WarmStream struct {
	stream       *gdiCaptureStream
	dstW         int
	dstH         int
	planarYUV420 bool
}

func startGDINV12WarmStream(monitor capture.Monitor, width, height int, hideCursor bool) (*gdiNV12WarmStream, error) {
	return startGDIWarmStreamWithFormat(monitor, width, height, hideCursor, false)
}

func startGDIWarmStreamWithFormat(monitor capture.Monitor, width, height int, hideCursor, planarYUV420 bool) (*gdiNV12WarmStream, error) {
	stream, err := startGDICaptureStream(monitor, hideCursor)
	if err != nil {
		return nil, err
	}
	return &gdiNV12WarmStream{
		stream:       stream,
		dstW:         width,
		dstH:         height,
		planarYUV420: planarYUV420,
	}, nil
}

func (s *gdiNV12WarmStream) ReadFrame(out []byte, _ uint32) (bool, error) {
	need := s.FrameSize()
	if need <= 0 || len(out) < need {
		return false, fmt.Errorf("GDI NV12 buffer too small: %d < %d", len(out), need)
	}
	if err := s.stream.Capture(context.Background(), func(bgra []byte, srcW, srcH int) {
		if s.planarYUV420 {
			bgraToYUV420PScaled(bgra, srcW, srcH, out, s.dstW, s.dstH)
			return
		}
		bgraToNV12Scaled(bgra, srcW, srcH, out, s.dstW, s.dstH)
	}); err != nil {
		return false, err
	}
	return true, nil
}

func (s *gdiNV12WarmStream) FrameSize() int {
	if s == nil || s.dstW <= 0 || s.dstH <= 0 {
		return 0
	}
	return s.dstW * s.dstH * 3 / 2
}

func (s *gdiNV12WarmStream) ProtectedContentMaskedOut() bool { return false }
func (s *gdiNV12WarmStream) IsPollingCapture() bool          { return true }

func (s *gdiNV12WarmStream) Desktop() string {
	if s == nil || s.stream == nil {
		return ""
	}
	return s.stream.desktop
}

func (s *gdiNV12WarmStream) Close() error {
	if s == nil || s.stream == nil {
		return nil
	}
	return s.stream.Close()
}

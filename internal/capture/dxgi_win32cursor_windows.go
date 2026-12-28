//go:build windows

package capture

import (
	"image"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	dxgiWin32IDCArrow      uintptr = 32512
	dxgiWin32DIBRGBColors  uintptr = 0
	dxgiWin32MaxCursorSide int     = 256
	dxgiErrMoreData        uint32  = 0x887A0003
)

var (
	dxgiGDI32DLL             = windows.NewLazySystemDLL("gdi32.dll")
	procDXGIGetDC            = dxgiUser32DLL.NewProc("GetDC")
	procDXGIReleaseDC        = dxgiUser32DLL.NewProc("ReleaseDC")
	procDXGIGetCursorInfo    = dxgiUser32DLL.NewProc("GetCursorInfo")
	procDXGIGetIconInfo      = dxgiUser32DLL.NewProc("GetIconInfo")
	procDXGILoadCursorW      = dxgiUser32DLL.NewProc("LoadCursorW")
	procDXGICreateCompatDC   = dxgiGDI32DLL.NewProc("CreateCompatibleDC")
	procDXGIDeleteDC         = dxgiGDI32DLL.NewProc("DeleteDC")
	procDXGIGetObjectW       = dxgiGDI32DLL.NewProc("GetObjectW")
	procDXGIGetDIBits        = dxgiGDI32DLL.NewProc("GetDIBits")
	procDXGIDeleteObject     = dxgiGDI32DLL.NewProc("DeleteObject")
)

type dxgiWin32CursorInfo struct {
	CbSize      uint32
	Flags       uint32
	HCursor     uintptr
	PtScreenPos dxgiPoint
}

type dxgiWin32IconInfo struct {
	FIcon    int32
	XHotspot uint32
	YHotspot uint32
	HbmMask  uintptr
	HbmColor uintptr
}

type dxgiWin32Bitmap struct {
	Type       int32
	Width      int32
	Height     int32
	WidthBytes int32
	Planes     uint16
	BitsPixel  uint16
	Bits       uintptr
}

type dxgiWin32BitmapInfoHeader struct {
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

type dxgiWin32MonoBitmapInfo struct {
	Header dxgiWin32BitmapInfoHeader
	Colors [2]uint32
}

type dxgiWin32CursorCache struct {
	cachedHandle uintptr
	usedBuiltin  bool
	width        int
	height       int
	hotX         int
	hotY         int
	bgra         []byte
	rawColor     []byte
	rawMask      []byte
}

func queryDXGIWin32CursorInfo() (dxgiWin32CursorInfo, bool) {
	var ci dxgiWin32CursorInfo
	if procDXGIGetCursorInfo.Find() != nil {
		return ci, false
	}
	ci.CbSize = uint32(unsafe.Sizeof(ci))
	ok, _, _ := procDXGIGetCursorInfo.Call(uintptr(unsafe.Pointer(&ci)))
	return ci, ok != 0
}

func (c *dxgiWin32CursorCache) resolveBitmap(hCursor uintptr) ([]byte, int, int, int, int, uintptr, bool) {
	target := hCursor
	if target == 0 && procDXGILoadCursorW.Find() == nil {
		target, _, _ = procDXGILoadCursorW.Call(0, dxgiWin32IDCArrow)
	}
	if target != 0 && target == c.cachedHandle && !c.usedBuiltin && c.width > 0 && c.height > 0 && len(c.bgra) >= c.width*c.height*4 {
		return c.bgra[:c.width*c.height*4], c.width, c.height, c.hotX, c.hotY, target, false
	}
	if target != 0 {
		if w, h, hx, hy, ok := c.extractHCursor(target); ok {
			c.cachedHandle = target
			c.usedBuiltin = false
			c.width, c.height, c.hotX, c.hotY = w, h, hx, hy
			return c.bgra[:w*h*4], w, h, hx, hy, target, false
		}
	}
	if !c.usedBuiltin || c.width <= 0 || c.height <= 0 || len(c.bgra) < c.width*c.height*4 {
		bgra, w, h, hx, hy := builtinDXGIFallbackArrowCursorBGRA()
		c.cachedHandle = 0
		c.usedBuiltin = true
		c.width, c.height, c.hotX, c.hotY = w, h, hx, hy
		c.bgra = bgra
	}
	return c.bgra[:c.width*c.height*4], c.width, c.height, c.hotX, c.hotY, 0, true
}

func (c *dxgiWin32CursorCache) extractHCursor(hCursor uintptr) (w, h, hotX, hotY int, ok bool) {
	if hCursor == 0 ||
		procDXGIGetIconInfo.Find() != nil ||
		procDXGIGetObjectW.Find() != nil ||
		procDXGIGetDIBits.Find() != nil ||
		procDXGICreateCompatDC.Find() != nil ||
		procDXGIDeleteObject.Find() != nil ||
		procDXGIDeleteDC.Find() != nil ||
		procDXGIGetDC.Find() != nil ||
		procDXGIReleaseDC.Find() != nil {
		return 0, 0, 0, 0, false
	}
	var ii dxgiWin32IconInfo
	if r, _, _ := procDXGIGetIconInfo.Call(hCursor, uintptr(unsafe.Pointer(&ii))); r == 0 {
		return 0, 0, 0, 0, false
	}
	defer func() {
		if ii.HbmMask != 0 {
			_, _, _ = procDXGIDeleteObject.Call(ii.HbmMask)
		}
		if ii.HbmColor != 0 {
			_, _, _ = procDXGIDeleteObject.Call(ii.HbmColor)
		}
	}()
	refBmp := ii.HbmColor
	isMono := refBmp == 0
	if isMono {
		refBmp = ii.HbmMask
	}
	if refBmp == 0 {
		return 0, 0, 0, 0, false
	}
	var bm dxgiWin32Bitmap
	if n, _, _ := procDXGIGetObjectW.Call(refBmp, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm))); n == 0 {
		return 0, 0, 0, 0, false
	}
	w = int(bm.Width)
	h = int(bm.Height)
	if isMono {
		h /= 2
	}
	if w <= 0 || h <= 0 || w > dxgiWin32MaxCursorSide || h > dxgiWin32MaxCursorSide {
		return 0, 0, 0, 0, false
	}
	hotX = int(ii.XHotspot)
	hotY = int(ii.YHotspot)

	hdcScreen, _, _ := procDXGIGetDC.Call(0)
	if hdcScreen == 0 {
		return 0, 0, 0, 0, false
	}
	defer procDXGIReleaseDC.Call(0, hdcScreen)
	hdcMem, _, _ := procDXGICreateCompatDC.Call(hdcScreen)
	if hdcMem == 0 {
		return 0, 0, 0, 0, false
	}
	defer procDXGIDeleteDC.Call(hdcMem)

	needBGRA := w * h * 4
	if len(c.bgra) < needBGRA {
		c.bgra = make([]byte, needBGRA)
	}
	if !isMono {
		if len(c.rawColor) < needBGRA {
			c.rawColor = make([]byte, needBGRA)
		}
		bmi := dxgiWin32BitmapInfoHeader{
			BiSize:        uint32(unsafe.Sizeof(dxgiWin32BitmapInfoHeader{})),
			BiWidth:       int32(w),
			BiHeight:      -int32(h),
			BiPlanes:      1,
			BiBitCount:    32,
			BiCompression: 0,
		}
		lines, _, _ := procDXGIGetDIBits.Call(
			hdcMem, ii.HbmColor, 0, uintptr(h),
			uintptr(unsafe.Pointer(&c.rawColor[0])),
			uintptr(unsafe.Pointer(&bmi)),
			dxgiWin32DIBRGBColors,
		)
		if lines == 0 {
			return 0, 0, 0, 0, false
		}
		maskStride := ((w + 31) / 32) * 4
		var maskSlice []byte
		if ii.HbmMask != 0 && maskStride > 0 {
			needMask := maskStride * h
			if len(c.rawMask) < needMask {
				c.rawMask = make([]byte, needMask)
			}
			var maskBMI dxgiWin32MonoBitmapInfo
			maskBMI.Header = dxgiWin32BitmapInfoHeader{
				BiSize:        uint32(unsafe.Sizeof(dxgiWin32BitmapInfoHeader{})),
				BiWidth:       int32(w),
				BiHeight:      -int32(h),
				BiPlanes:      1,
				BiBitCount:    1,
				BiCompression: 0,
			}
			mlines, _, _ := procDXGIGetDIBits.Call(
				hdcMem, ii.HbmMask, 0, uintptr(h),
				uintptr(unsafe.Pointer(&c.rawMask[0])),
				uintptr(unsafe.Pointer(&maskBMI)),
				dxgiWin32DIBRGBColors,
			)
			if mlines > 0 {
				maskSlice = c.rawMask[:needMask]
			}
		}
		if !decodeDXGIWin32ColorCursorBGRA(c.bgra[:needBGRA], c.rawColor[:needBGRA], maskSlice, w, h, maskStride) {
			return 0, 0, 0, 0, false
		}
		return w, h, hotX, hotY, true
	}

	fullH := h * 2
	monoStride := ((w + 31) / 32) * 4
	needMono := monoStride * fullH
	if len(c.rawMask) < needMono {
		c.rawMask = make([]byte, needMono)
	}
	var monoBMI dxgiWin32MonoBitmapInfo
	monoBMI.Header = dxgiWin32BitmapInfoHeader{
		BiSize:        uint32(unsafe.Sizeof(dxgiWin32BitmapInfoHeader{})),
		BiWidth:       int32(w),
		BiHeight:      -int32(fullH),
		BiPlanes:      1,
		BiBitCount:    1,
		BiCompression: 0,
	}
	lines, _, _ := procDXGIGetDIBits.Call(
		hdcMem, ii.HbmMask, 0, uintptr(fullH),
		uintptr(unsafe.Pointer(&c.rawMask[0])),
		uintptr(unsafe.Pointer(&monoBMI)),
		dxgiWin32DIBRGBColors,
	)
	if lines == 0 {
		return 0, 0, 0, 0, false
	}
	if !decodeDXGIWin32MonoCursorBGRA(c.bgra[:needBGRA], c.rawMask[:needMono], w, h, monoStride) {
		return 0, 0, 0, 0, false
	}
	return w, h, hotX, hotY, true
}

func (s *DXGIDisplayStream) hydrateLastBGRAFromStagingLocked() bool {
	if s.lastBGRAValid {
		return true
	}
	if !s.hasFrame || s.lastFilledStaging < 0 || s.lastFilledStaging >= len(s.stagingTex) {
		return false
	}
	staging := s.stagingTex[s.lastFilledStaging]
	if staging == nil || s.devCtx == nil || s.devCtx.vtbl == nil {
		return false
	}
	var mapped d3d11MappedSubresource
	hr, _, _ := syscall.SyscallN(s.devCtx.vtbl[14], uintptr(unsafe.Pointer(s.devCtx)), uintptr(unsafe.Pointer(staging)), 0, d3d11MapRead, 0, uintptr(unsafe.Pointer(&mapped)))
	if !hresultOK(hr) || mapped.PData == nil {
		return false
	}
	defer syscall.SyscallN(s.devCtx.vtbl[15], uintptr(unsafe.Pointer(s.devCtx)), uintptr(unsafe.Pointer(staging)), 0)
	rowBytes := s.Width * 4
	pitch := int(mapped.RowPitch)
	if pitch < rowBytes || s.Width <= 0 || s.Height <= 0 {
		return false
	}
	totalBytes := s.Height * rowBytes
	if len(s.lastBGRA) < totalBytes {
		s.lastBGRA = make([]byte, totalBytes)
	}
	if mapped.RowPitch == uint32(rowBytes) {
		copy(s.lastBGRA[:totalBytes], unsafe.Slice((*byte)(mapped.PData), totalBytes))
	} else {
		srcBase := unsafe.Slice((*byte)(mapped.PData), pitch*s.Height)
		for row := 0; row < s.Height; row++ {
			copy(s.lastBGRA[row*rowBytes:(row+1)*rowBytes], srcBase[row*pitch:row*pitch+rowBytes])
		}
	}
	s.lastBGRAValid = true
	return true
}

func (s *DXGIDisplayStream) queryCursorInfoOnWorker() (dxgiWin32CursorInfo, bool) {
	if s.queryCursorFn != nil {
		return s.queryCursorFn()
	}
	return queryDXGIWin32CursorInfo()
}

// checkStaleDXGIPointerAndSyncFallbackOnWorker detects a stale DXGI hardware
// pointer (pointerVis=true with no LastMouseUpdateTime while Win32 cursor
// coordinates keep moving) and refreshes Win32 cursor fallback in a single
// GetCursorInfo call. Called both on AcquireNextFrame timeouts and on active
// desktop frames where LastMouseUpdateTime == 0.
func (s *DXGIDisplayStream) checkStaleDXGIPointerAndSyncFallbackOnWorker() (demoted, fallbackChanged bool) {
	if !s.hideCursor && s.pointerVis && s.hasFrame {
		ci, ok := s.queryCursorInfoOnWorker()
		if s.staleDXGIPtr.observeNoDXGIMouseUpdate(s.pointerVis, ok, ci.Flags, int(ci.PtScreenPos.X), int(ci.PtScreenPos.Y)) {
			s.pointerVis = false
			s.seenDXGIVisible = false
			s.hasPointer = false
			demoted = true
			fallbackChanged = s.syncWin32CursorFallbackWithInfoOnWorker(ci, ok)
			return demoted, fallbackChanged
		}
		if s.hasPointer {
			if s.fallbackVis {
				s.fallbackVis = false
				return false, true
			}
			return false, false
		}
		return false, s.syncWin32CursorFallbackWithInfoOnWorker(ci, ok)
	}
	return false, s.syncWin32CursorFallbackOnWorker()
}

func (s *DXGIDisplayStream) syncWin32CursorFallbackOnWorker() (changed bool) {
	if s.hideCursor {
		if s.fallbackVis {
			s.fallbackVis = false
			return true
		}
		return false
	}
	if s.pointerVis && s.hasPointer {
		if s.fallbackVis {
			s.fallbackVis = false
			return true
		}
		return false
	}
	ci, ok := s.queryCursorInfoOnWorker()
	return s.syncWin32CursorFallbackWithInfoOnWorker(ci, ok)
}

func (s *DXGIDisplayStream) syncWin32CursorFallbackWithInfoOnWorker(ci dxgiWin32CursorInfo, ok bool) (changed bool) {
	mode := resolveDXGICursorSourceMode(
		s.hideCursor,
		s.pointerVis,
		s.hasPointer,
		s.seenDXGIVisible,
		ok,
		ci.Flags,
	)
	switch mode {
	case dxgiCursorDrawWin32ShapeAtDXGIPos:
		bgra, cw, ch, _, _, handle, builtin := s.win32Cursor.resolveBitmap(ci.HCursor)
		wasVis := s.fallbackVis
		oldX, oldY, oldW, oldH := s.fallbackX, s.fallbackY, s.fallbackW, s.fallbackH
		oldHnd, oldB := s.fallbackHandle, s.fallbackBuiltin
		s.fallbackBGRA = bgra
		s.fallbackW, s.fallbackH = cw, ch
		s.fallbackX, s.fallbackY = s.pointerX, s.pointerY
		s.fallbackHandle, s.fallbackBuiltin = handle, builtin
		s.fallbackVis = true
		return !wasVis || oldX != s.fallbackX || oldY != s.fallbackY || oldW != cw || oldH != ch || oldHnd != handle || oldB != builtin
	case dxgiCursorDrawWin32Full:
		bgra, cw, ch, hotX, hotY, handle, builtin := s.win32Cursor.resolveBitmap(ci.HCursor)
		bounds := s.bounds
		if bounds.Empty() {
			bounds = image.Rect(0, 0, s.Width, s.Height)
		}
		px, py, inBounds := mapDXGIWin32CursorToMonitor(
			int(ci.PtScreenPos.X), int(ci.PtScreenPos.Y), hotX, hotY, cw, ch, bounds,
		)
		if !inBounds {
			if s.fallbackVis {
				s.fallbackVis = false
				return true
			}
			return false
		}
		wasVis := s.fallbackVis
		oldX, oldY, oldW, oldH := s.fallbackX, s.fallbackY, s.fallbackW, s.fallbackH
		oldHnd, oldB := s.fallbackHandle, s.fallbackBuiltin
		s.fallbackBGRA = bgra
		s.fallbackW, s.fallbackH = cw, ch
		s.fallbackX, s.fallbackY = px, py
		s.fallbackHandle, s.fallbackBuiltin = handle, builtin
		s.fallbackVis = true
		return !wasVis || oldX != px || oldY != py || oldW != cw || oldH != ch || oldHnd != handle || oldB != builtin
	default:
		if s.fallbackVis {
			s.fallbackVis = false
			return true
		}
		return false
	}
}

//go:build windows

package media

import (
	"image"
	"syscall"
	"unsafe"
)

const (
	d3d11Win32IDCArrow      uintptr = 32512
	d3d11Win32DIBRGBColors  uintptr = 0
	d3d11Win32MaxCursorSide int     = 256
)

var (
	procCapGetCursorInfo    = modUser32.NewProc("GetCursorInfo")
	procCapGetIconInfo      = modUser32.NewProc("GetIconInfo")
	procCapLoadCursorW      = modUser32.NewProc("LoadCursorW")
	procCapCreateCompatDC   = modGDI32.NewProc("CreateCompatibleDC")
	procCapGetObjectW       = modGDI32.NewProc("GetObjectW")
	procCapGetDIBits        = modGDI32.NewProc("GetDIBits")
	procCapDeleteObject     = modGDI32.NewProc("DeleteObject")
)

type d3d11Win32CursorInfo struct {
	CbSize      uint32
	Flags       uint32
	HCursor     uintptr
	PtScreenPos d3d11Point
}

type d3d11Win32IconInfo struct {
	FIcon    int32
	XHotspot uint32
	YHotspot uint32
	HbmMask  uintptr
	HbmColor uintptr
}

type d3d11Win32Bitmap struct {
	Type       int32
	Width      int32
	Height     int32
	WidthBytes int32
	Planes     uint16
	BitsPixel  uint16
	Bits       uintptr
}

type d3d11Win32BitmapInfoHeader struct {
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

// d3d11Win32MonoBitmapInfo reserves the 2-entry RGBQUAD palette table that
// Win32 GetDIBits writes immediately after BITMAPINFOHEADER for 1-bpp DIBs.
type d3d11Win32MonoBitmapInfo struct {
	Header d3d11Win32BitmapInfoHeader
	Colors [2]uint32
}

type d3d11Win32CursorCache struct {
	cachedHandle uintptr
	usedBuiltin  bool
	width        int
	height       int
	hotX         int
	hotY         int
	bgra         []byte
	rawColor     []byte
	rawMask      []byte
	uploadedH    uintptr
	uploadedB    bool
}

func (c *d3d11Win32CursorCache) resetUpload() {
	c.uploadedH = 0
	c.uploadedB = false
}

func queryWin32CursorInfo() (d3d11Win32CursorInfo, bool) {
	var ci d3d11Win32CursorInfo
	if procCapGetCursorInfo.Find() != nil {
		return ci, false
	}
	ci.CbSize = uint32(unsafe.Sizeof(ci))
	ok, _, _ := procCapGetCursorInfo.Call(uintptr(unsafe.Pointer(&ci)))
	return ci, ok != 0
}

func (c *d3d11Win32CursorCache) resolveBitmap(hCursor uintptr) ([]byte, int, int, int, int, uintptr, bool) {
	target := hCursor
	if target == 0 && procCapLoadCursorW.Find() == nil {
		target, _, _ = procCapLoadCursorW.Call(0, d3d11Win32IDCArrow)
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
		bgra, w, h, hx, hy := builtinFallbackArrowCursorBGRA()
		c.cachedHandle = 0
		c.usedBuiltin = true
		c.width, c.height, c.hotX, c.hotY = w, h, hx, hy
		c.bgra = bgra
	}
	return c.bgra[:c.width*c.height*4], c.width, c.height, c.hotX, c.hotY, 0, true
}

func (c *d3d11Win32CursorCache) extractHCursor(hCursor uintptr) (w, h, hotX, hotY int, ok bool) {
	if hCursor == 0 ||
		procCapGetIconInfo.Find() != nil ||
		procCapGetObjectW.Find() != nil ||
		procCapGetDIBits.Find() != nil ||
		procCapCreateCompatDC.Find() != nil ||
		procCapDeleteObject.Find() != nil ||
		procDeleteDC.Find() != nil ||
		procGetDC.Find() != nil ||
		procReleaseDC.Find() != nil {
		return 0, 0, 0, 0, false
	}
	var ii d3d11Win32IconInfo
	if r, _, _ := procCapGetIconInfo.Call(hCursor, uintptr(unsafe.Pointer(&ii))); r == 0 {
		return 0, 0, 0, 0, false
	}
	defer func() {
		if ii.HbmMask != 0 {
			_, _, _ = procCapDeleteObject.Call(ii.HbmMask)
		}
		if ii.HbmColor != 0 {
			_, _, _ = procCapDeleteObject.Call(ii.HbmColor)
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
	var bm d3d11Win32Bitmap
	if n, _, _ := procCapGetObjectW.Call(refBmp, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm))); n == 0 {
		return 0, 0, 0, 0, false
	}
	w = int(bm.Width)
	h = int(bm.Height)
	if isMono {
		h /= 2
	}
	if w <= 0 || h <= 0 || w > d3d11Win32MaxCursorSide || h > d3d11Win32MaxCursorSide {
		return 0, 0, 0, 0, false
	}
	hotX = int(ii.XHotspot)
	hotY = int(ii.YHotspot)

	hdcScreen, _, _ := procGetDC.Call(0)
	if hdcScreen == 0 {
		return 0, 0, 0, 0, false
	}
	defer procReleaseDC.Call(0, hdcScreen)
	hdcMem, _, _ := procCapCreateCompatDC.Call(hdcScreen)
	if hdcMem == 0 {
		return 0, 0, 0, 0, false
	}
	defer procDeleteDC.Call(hdcMem)

	needBGRA := w * h * 4
	if len(c.bgra) < needBGRA {
		c.bgra = make([]byte, needBGRA)
	}

	if !isMono {
		if len(c.rawColor) < needBGRA {
			c.rawColor = make([]byte, needBGRA)
		}
		bmi := d3d11Win32BitmapInfoHeader{
			BiSize:        uint32(unsafe.Sizeof(d3d11Win32BitmapInfoHeader{})),
			BiWidth:       int32(w),
			BiHeight:      -int32(h),
			BiPlanes:      1,
			BiBitCount:    32,
			BiCompression: 0,
		}
		lines, _, _ := procCapGetDIBits.Call(
			hdcMem, ii.HbmColor, 0, uintptr(h),
			uintptr(unsafe.Pointer(&c.rawColor[0])),
			uintptr(unsafe.Pointer(&bmi)),
			d3d11Win32DIBRGBColors,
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
			var maskBMI d3d11Win32MonoBitmapInfo
			maskBMI.Header = d3d11Win32BitmapInfoHeader{
				BiSize:        uint32(unsafe.Sizeof(d3d11Win32BitmapInfoHeader{})),
				BiWidth:       int32(w),
				BiHeight:      -int32(h),
				BiPlanes:      1,
				BiBitCount:    1,
				BiCompression: 0,
			}
			mlines, _, _ := procCapGetDIBits.Call(
				hdcMem, ii.HbmMask, 0, uintptr(h),
				uintptr(unsafe.Pointer(&c.rawMask[0])),
				uintptr(unsafe.Pointer(&maskBMI)),
				d3d11Win32DIBRGBColors,
			)
			if mlines > 0 {
				maskSlice = c.rawMask[:needMask]
			}
		}
		if !decodeWin32ColorCursorBGRA(c.bgra[:needBGRA], c.rawColor[:needBGRA], maskSlice, w, h, maskStride) {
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
	var monoBMI d3d11Win32MonoBitmapInfo
	monoBMI.Header = d3d11Win32BitmapInfoHeader{
		BiSize:        uint32(unsafe.Sizeof(d3d11Win32BitmapInfoHeader{})),
		BiWidth:       int32(w),
		BiHeight:      -int32(fullH),
		BiPlanes:      1,
		BiBitCount:    1,
		BiCompression: 0,
	}
	lines, _, _ := procCapGetDIBits.Call(
		hdcMem, ii.HbmMask, 0, uintptr(fullH),
		uintptr(unsafe.Pointer(&c.rawMask[0])),
		uintptr(unsafe.Pointer(&monoBMI)),
		d3d11Win32DIBRGBColors,
	)
	if lines == 0 {
		return 0, 0, 0, 0, false
	}
	if !decodeWin32MonoCursorBGRA(c.bgra[:needBGRA], c.rawMask[:needMono], w, h, monoStride) {
		return 0, 0, 0, 0, false
	}
	return w, h, hotX, hotY, true
}

func (s *D3D11CaptureStream) uploadCursorBGRATextureOnWorker(bgra []byte, cw, ch int) bool {
	if cw <= 0 || ch <= 0 || len(bgra) < cw*ch*4 || s.device == nil || s.devCtx == nil {
		return false
	}
	if len(s.cursorBGRA) < cw*ch*4 {
		s.cursorBGRA = make([]byte, cw*ch*4)
	}
	copy(s.cursorBGRA[:cw*ch*4], bgra[:cw*ch*4])

	s.cursorComp.invalidateCursorSRV()
	comRelease(s.cursorView)
	s.cursorView = nil
	comRelease(s.cursorTex)
	s.cursorTex = nil
	s.hasPointer = false

	desc := d3d11Texture2DDesc{
		Width:      uint32(cw),
		Height:     uint32(ch),
		MipLevels:  1,
		ArraySize:  1,
		Format:     dxgiFormatBGRA8UNorm,
		SampleDesc: dxgiSampleDesc{Count: 1},
		Usage:      d3d11UsageDefault,
		BindFlags:  d3d11BindShaderRes | d3d11BindRenderTarget,
	}
	tex, err := createD3D11Texture2D(s.device, &desc)
	if err != nil {
		// The primary 3D cursor compositor only requires SHADER_RESOURCE.
		desc.BindFlags = d3d11BindShaderRes
		tex, err = createD3D11Texture2D(s.device, &desc)
		if err != nil {
			return false
		}
	}
	// ID3D11DeviceContext::UpdateSubresource is slot 48.
	_, _, _ = syscall.SyscallN(s.devCtx.vtbl[48], uintptr(unsafe.Pointer(s.devCtx)), uintptr(unsafe.Pointer(tex)), 0, 0, uintptr(unsafe.Pointer(&s.cursorBGRA[0])), uintptr(cw*4), 0)
	// CreateVideoProcessorInputView is only needed for the optional 2-stream
	// fallback; drivers that reject small cursor textures (e.g. 32x32) as VP
	// inputs must still keep s.cursorTex so the primary 3D alpha compositor works.
	var view *comObject
	if desc.BindFlags&d3d11BindRenderTarget != 0 && s.videoDev != nil && s.vpEnum != nil {
		inDesc := d3d11VideoProcessorInputViewDesc{ViewDimension: 1}
		hr, _, _ := syscall.SyscallN(s.videoDev.vtbl[8], uintptr(unsafe.Pointer(s.videoDev)), uintptr(unsafe.Pointer(tex)), uintptr(unsafe.Pointer(s.vpEnum)), uintptr(unsafe.Pointer(&inDesc)), uintptr(unsafe.Pointer(&view)))
		if !hresultOK(hr) || view == nil {
			comRelease(view)
			view = nil
		}
	}
	s.cursorTex = tex
	s.cursorView = view
	s.ptrW = cw
	s.ptrH = ch
	s.hasPointer = true
	return true
}

func (s *D3D11CaptureStream) queryCursorInfoOnWorker() (d3d11Win32CursorInfo, bool) {
	if s.queryCursorFn != nil {
		return s.queryCursorFn()
	}
	return queryWin32CursorInfo()
}

// checkStaleDXGIPointerAndSyncFallbackOnWorker detects a stale DXGI hardware
// pointer (ptrVisible=true with no LastMouseUpdateTime while Win32 cursor
// coordinates keep moving) and refreshes Win32 cursor fallback in a single
// GetCursorInfo call. Called both on AcquireNextFrame timeouts and on active
// desktop frames where LastMouseUpdateTime == 0.
func (s *D3D11CaptureStream) checkStaleDXGIPointerAndSyncFallbackOnWorker() (demoted, fallbackChanged bool) {
	if !s.hideCursor && s.ptrVisible && s.hasFrame {
		ci, ok := s.queryCursorInfoOnWorker()
		if s.staleDXGIPtr.observeNoDXGIMouseUpdate(s.ptrVisible, ok, ci.Flags, int(ci.PtScreenPos.X), int(ci.PtScreenPos.Y)) {
			s.ptrVisible = false
			s.seenDXGIVisible = false
			s.hasPointer = false
			s.win32Cursor.resetUpload()
			demoted = true
			fallbackChanged = s.syncWin32CursorFallbackWithInfoOnWorker(ci, ok)
			return demoted, fallbackChanged
		}
		if s.hasPointer && s.cursorTex != nil {
			if s.fallbackVisible {
				s.fallbackVisible = false
				return false, true
			}
			return false, false
		}
		return false, s.syncWin32CursorFallbackWithInfoOnWorker(ci, ok)
	}
	return false, s.syncWin32CursorFallbackOnWorker()
}

// syncWin32CursorFallbackOnWorker hydrates missing DXGI pointer shapes or
// suppressed/unreported DXGI pointers from Win32 GetCursorInfo + GetIconInfo
// so remote sessions never lose the cursor after mid-session HideCursor toggles,
// typing vanish, or on headless/closed-lid Windows hosts driven via SendInput.
func (s *D3D11CaptureStream) syncWin32CursorFallbackOnWorker() (changed bool) {
	if s.hideCursor {
		if s.fallbackVisible {
			s.fallbackVisible = false
			return true
		}
		return false
	}
	if s.ptrVisible && s.hasPointer && s.cursorTex != nil {
		if s.fallbackVisible {
			s.fallbackVisible = false
			return true
		}
		return false
	}
	ci, ok := s.queryCursorInfoOnWorker()
	return s.syncWin32CursorFallbackWithInfoOnWorker(ci, ok)
}

func (s *D3D11CaptureStream) syncWin32CursorFallbackWithInfoOnWorker(ci d3d11Win32CursorInfo, ok bool) (changed bool) {
	mode := resolveD3D11CursorSourceMode(
		s.hideCursor,
		s.ptrVisible,
		s.hasPointer && s.cursorTex != nil,
		s.seenDXGIVisible,
		ok,
		ci.Flags,
	)
	switch mode {
	case d3d11CursorDrawWin32ShapeAtDXGIPos:
		bgra, cw, ch, _, _, handle, builtin := s.win32Cursor.resolveBitmap(ci.HCursor)
		if s.uploadCursorBGRATextureOnWorker(bgra, cw, ch) {
			s.win32Cursor.uploadedH = handle
			s.win32Cursor.uploadedB = builtin
			s.fallbackVisible = false
			return true
		}
		return false
	case d3d11CursorDrawWin32Full:
		bgra, cw, ch, hotX, hotY, handle, builtin := s.win32Cursor.resolveBitmap(ci.HCursor)
		bounds := s.srcBounds
		if bounds.Empty() {
			bounds = image.Rect(0, 0, s.srcWidth, s.srcHeight)
		}
		px, py, inBounds := mapWin32CursorToMonitor(
			int(ci.PtScreenPos.X), int(ci.PtScreenPos.Y), hotX, hotY, cw, ch, bounds,
		)
		if !inBounds {
			if s.fallbackVisible {
				s.fallbackVisible = false
				return true
			}
			return false
		}
		needUpload := !s.hasPointer || s.cursorTex == nil || s.ptrW != cw || s.ptrH != ch ||
			s.win32Cursor.uploadedH != handle || s.win32Cursor.uploadedB != builtin
		if needUpload {
			if !s.uploadCursorBGRATextureOnWorker(bgra, cw, ch) {
				return false
			}
			s.win32Cursor.uploadedH = handle
			s.win32Cursor.uploadedB = builtin
		}
		wasVis := s.fallbackVisible
		oldX, oldY := s.fallbackX, s.fallbackY
		s.fallbackVisible = true
		s.fallbackX, s.fallbackY = px, py
		return needUpload || !wasVis || oldX != px || oldY != py
	default:
		if s.fallbackVisible {
			s.fallbackVisible = false
			return true
		}
		return false
	}
}

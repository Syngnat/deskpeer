//go:build windows

package input

import (
	"errors"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	winImageCursor     uintptr = 2
	winLRDefaultSize   uintptr = 0x00000040
	winLRShared        uintptr = 0x00008000
	maxCursorBitmapLen         = 64 * 1024
	maxCursorCacheSize         = 256
)

type winCursorInfo struct {
	cbSize      uint32
	flags       uint32
	hCursor     uintptr
	ptScreenPos winPoint
}

type winIconInfo struct {
	fIcon    int32
	xHotspot uint32
	yHotspot uint32
	hbmMask  uintptr
	hbmColor uintptr
}

type winBitmap struct {
	bmType       int32
	bmWidth      int32
	bmHeight     int32
	bmWidthBytes int32
	bmPlanes     uint16
	bmBitsPixel  uint16
	bmBits       uintptr
}

var (
	gdi32Input        = syscall.NewLazyDLL("gdi32.dll")
	procGetCursorInfo = user32Input.NewProc("GetCursorInfo")
	procLoadCursorW   = user32Input.NewProc("LoadCursorW")
	procLoadImageW    = user32Input.NewProc("LoadImageW")
	procGetIconInfo   = user32Input.NewProc("GetIconInfo")
	procGetObjectW    = gdi32Input.NewProc("GetObjectW")
	procGetBitmapBits = gdi32Input.NewProc("GetBitmapBits")
	procDeleteObject  = gdi32Input.NewProc("DeleteObject")

	winCursorWorker = &cursorShapeWorker{}
)

type cursorShapeReq struct {
	done chan cursorShapeResp
}

type cursorShapeResp struct {
	shape   string
	ok      bool
	tainted bool
}

type cursorShapeWorker struct {
	mu    sync.Mutex
	tasks chan cursorShapeReq
}

func (w *cursorShapeWorker) ensure() chan cursorShapeReq {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.tasks != nil {
		return w.tasks
	}
	ch := make(chan cursorShapeReq, 8)
	w.tasks = ch
	go w.run(ch)
	return ch
}

func (w *cursorShapeWorker) retire(ch chan cursorShapeReq) {
	w.mu.Lock()
	if w.tasks == ch {
		w.tasks = nil
	}
	w.mu.Unlock()
	for {
		select {
		case req := <-ch:
			req.done <- cursorShapeResp{tainted: true}
		default:
			return
		}
	}
}

func (w *cursorShapeWorker) query() (string, bool) {
	for attempt := 0; attempt < 2; attempt++ {
		ch := w.ensure()
		respCh := make(chan cursorShapeResp, 1)
		select {
		case ch <- cursorShapeReq{done: respCh}:
		case <-time.After(150 * time.Millisecond):
			return "", false
		}
		select {
		case resp := <-respCh:
			if resp.tainted {
				if attempt == 0 {
					continue
				}
				return "", false
			}
			return resp.shape, resp.ok
		case <-time.After(150 * time.Millisecond):
			return "", false
		}
	}
	return "", false
}

func (w *cursorShapeWorker) run(tasks chan cursorShapeReq) {
	runtime.LockOSThread()
	tainted := false
	defer func() {
		if !tainted {
			runtime.UnlockOSThread()
		}
	}()

	var attachedDesk uintptr
	var attachedName string
	var lastDesktopCheck time.Time
	defer func() {
		if attachedDesk != 0 {
			_, _, _ = procCloseDesktop.Call(attachedDesk)
		}
	}()

	var stdHandles map[uintptr]string
	var stdFingerprints map[uint64]string
	resolvedCache := make(map[uintptr]string, 32)
	refreshStandards := func() {
		stdHandles, stdFingerprints = loadStandardCursorsWin()
		clear(resolvedCache)
	}

	for req := range tasks {
		if attachedDesk == 0 || time.Since(lastDesktopCheck) >= 500*time.Millisecond {
			switched, err := attachActiveInputDesktop(&attachedDesk, &attachedName)
			if err != nil {
				lastDesktopCheck = time.Time{}
				if errors.Is(err, errInputWorkerTainted) {
					tainted = true
					req.done <- cursorShapeResp{tainted: true}
					w.retire(tasks)
					return
				}
			} else {
				lastDesktopCheck = time.Now()
				if switched || stdHandles == nil {
					refreshStandards()
				}
			}
		}
		if stdHandles == nil {
			refreshStandards()
		}

		shape, ok := queryCursorShapeOnDesktop(stdHandles, stdFingerprints, resolvedCache)
		if !ok {
			// Re-attach once immediately in case the active desktop switched
			// (for example Default <-> Winlogon) since the last periodic check.
			lastDesktopCheck = time.Time{}
			switched, err := attachActiveInputDesktop(&attachedDesk, &attachedName)
			if errors.Is(err, errInputWorkerTainted) {
				tainted = true
				req.done <- cursorShapeResp{tainted: true}
				w.retire(tasks)
				return
			}
			if err == nil && switched {
				lastDesktopCheck = time.Now()
				refreshStandards()
				shape, ok = queryCursorShapeOnDesktop(stdHandles, stdFingerprints, resolvedCache)
			}
		}
		req.done <- cursorShapeResp{shape: shape, ok: ok}
	}
}

func queryCursorShapeOnDesktop(
	stdHandles map[uintptr]string,
	stdFingerprints map[uint64]string,
	resolvedCache map[uintptr]string,
) (string, bool) {
	return queryCursorShapeOnDesktopWith(
		func() (winCursorInfo, bool) {
			var ci winCursorInfo
			ci.cbSize = uint32(unsafe.Sizeof(ci))
			ok, _, _ := procGetCursorInfo.Call(uintptr(unsafe.Pointer(&ci)))
			return ci, ok != 0
		},
		stdHandles,
		stdFingerprints,
		resolvedCache,
		cursorHandleFingerprintWin,
	)
}

func queryCursorShapeOnDesktopWith(
	getCursorInfo func() (winCursorInfo, bool),
	stdHandles map[uintptr]string,
	stdFingerprints map[uint64]string,
	resolvedCache map[uintptr]string,
	fingerprintFn func(uintptr) (uint64, bool),
) (string, bool) {
	ci, ok := getCursorInfo()
	if !ok {
		return "", false
	}
	showing := win32CursorFlagsVisible(ci.flags)
	if !showing {
		return CursorNone, true
	}
	if shape, hit := stdHandles[ci.hCursor]; hit && shape != "" {
		return shape, true
	}
	if ci.hCursor != 0 {
		if shape, hit := resolvedCache[ci.hCursor]; hit && shape != "" {
			return shape, true
		}
	}
	shape := resolveCursorShape(true, ci.hCursor, stdHandles, fingerprintFn, stdFingerprints)
	if ci.hCursor != 0 {
		if len(resolvedCache) >= maxCursorCacheSize {
			clear(resolvedCache)
		}
		resolvedCache[ci.hCursor] = shape
	}
	return shape, true
}

func loadStandardCursorsWin() (map[uintptr]string, map[uint64]string) {
	entries := []struct {
		id    uintptr
		shape string
	}{
		{32512, CursorDefault},    // IDC_ARROW
		{32513, CursorText},       // IDC_IBEAM
		{32514, CursorWait},       // IDC_WAIT
		{32515, CursorCrosshair},  // IDC_CROSS
		{32642, CursorResizeNWSE}, // IDC_SIZENWSE
		{32643, CursorResizeNESW}, // IDC_SIZENESW
		{32644, CursorResizeEW},   // IDC_SIZEWE
		{32645, CursorResizeNS},   // IDC_SIZENS
		{32646, CursorMove},       // IDC_SIZEALL
		{32648, CursorNotAllowed}, // IDC_NO
		{32649, CursorPointer},    // IDC_HAND
		{32650, CursorProgress},   // IDC_APPSTARTING
		{32651, CursorHelp},       // IDC_HELP
	}
	handles := make(map[uintptr]string, len(entries)*2)
	fingerprints := make(map[uint64]string, len(entries))
	for _, e := range entries {
		h1, _, _ := procLoadCursorW.Call(0, e.id)
		if h1 != 0 {
			handles[h1] = e.shape
			if fp, ok := cursorHandleFingerprintWin(h1); ok && fp != 0 {
				fingerprints[fp] = e.shape
			}
		}
		if procLoadImageW.Find() == nil {
			h2, _, _ := procLoadImageW.Call(0, e.id, winImageCursor, 0, 0, winLRDefaultSize|winLRShared)
			if h2 != 0 {
				handles[h2] = e.shape
				if fp, ok := cursorHandleFingerprintWin(h2); ok && fp != 0 {
					fingerprints[fp] = e.shape
				}
			}
		}
	}
	return handles, fingerprints
}

func cursorHandleFingerprintWin(hCursor uintptr) (uint64, bool) {
	if hCursor == 0 || procGetIconInfo.Find() != nil || procGetObjectW.Find() != nil || procGetBitmapBits.Find() != nil || procDeleteObject.Find() != nil {
		return 0, false
	}
	var info winIconInfo
	ok, _, _ := procGetIconInfo.Call(hCursor, uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		return 0, false
	}
	defer func() {
		if info.hbmMask != 0 {
			_, _, _ = procDeleteObject.Call(info.hbmMask)
		}
		if info.hbmColor != 0 {
			_, _, _ = procDeleteObject.Call(info.hbmColor)
		}
	}()

	const (
		fnvOffset uint64 = 14695981039346656037
		fnvPrime  uint64 = 1099511628211
	)
	h := fnvOffset
	mixU32 := func(v uint32) {
		h ^= uint64(v)
		h *= fnvPrime
	}
	mixU32(info.xHotspot)
	mixU32(info.yHotspot)

	hashedAny := false
	mixBitmap := func(hbm uintptr) {
		if hbm == 0 {
			mixU32(0)
			return
		}
		var bm winBitmap
		got, _, _ := procGetObjectW.Call(hbm, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm)))
		if got == 0 || bm.bmWidth <= 0 || bm.bmWidthBytes <= 0 {
			mixU32(0)
			return
		}
		height := bm.bmHeight
		if height < 0 {
			height = -height
		}
		if height <= 0 {
			mixU32(0)
			return
		}
		nBytes := int(bm.bmWidthBytes) * int(height)
		if nBytes <= 0 || nBytes > maxCursorBitmapLen {
			mixU32(0)
			return
		}
		buf := make([]byte, nBytes)
		copied, _, _ := procGetBitmapBits.Call(hbm, uintptr(nBytes), uintptr(unsafe.Pointer(&buf[0])))
		if copied == 0 {
			mixU32(0)
			return
		}
		if int(copied) < nBytes {
			buf = buf[:int(copied)]
		}
		mixU32(uint32(bm.bmWidth))
		mixU32(uint32(height))
		mixU32(uint32(bm.bmBitsPixel))
		for _, b := range buf {
			h ^= uint64(b)
			h *= fnvPrime
		}
		hashedAny = true
	}
	mixBitmap(info.hbmMask)
	mixBitmap(info.hbmColor)
	if !hashedAny {
		return 0, false
	}
	return h, true
}

// CurrentCursorShapeSupported reports whether the host platform can query the
// active OS cursor shape for synced hardware cursor rendering.
func CurrentCursorShapeSupported() bool {
	return true
}

// CurrentCursorShape queries the active Windows cursor shape token on the
// active input desktop and reports whether the query succeeded.
func CurrentCursorShape() (string, bool) {
	if err := procGetCursorInfo.Find(); err != nil {
		return "", false
	}
	return winCursorWorker.query()
}

//go:build windows

package input

import (
	"errors"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	winGUICaretBlinking  uint32 = 0x00000001
	winGUIInMenuMode     uint32 = 0x00000004
	winGUISystemMenuMode uint32 = 0x00000008
	winGUIPopupMenuMode  uint32 = 0x00000010
	winGUIAnyMenuMode    uint32 = winGUIInMenuMode | winGUISystemMenuMode | winGUIPopupMenuMode
	winGWLStyle                 = ^uintptr(15) // -16 (GWL_STYLE)
	winESReadOnly        uint32 = 0x00000800

	coinitMultithreaded  uintptr = 0x0
	clsctxInprocServer   uintptr = 0x1
	hrRPCChangedMode     int32   = -2147417850 // 0x80010106
	vtBool               uint16  = 11
	uiaConnectTimeoutMs  uintptr = 200
	uiaTransactTimeoutMs uintptr = 200

	// UI Automation property IDs from Windows SDK UIAutomationClient.idl.
	uiaPropIsTextPatternAvailable     int32 = 30040
	uiaPropIsValuePatternAvailable    int32 = 30043
	uiaPropValueIsReadOnly            int32 = 30046
	uiaPropIsTextEditPatternAvailable int32 = 30149

	// COM vtable slots verified against UIAutomationClient.idl.
	comSlotRelease                     = 2
	uiaSlotGetFocusedElement           = 8  // IUIAutomation (+5)
	uia2SlotPutConnectionTimeout       = 61 // IUIAutomation2 (+3 after 58)
	uia2SlotPutTransactionTimeout      = 63 // IUIAutomation2 (+5 after 58)
	uiaElemSlotGetCurrentPropertyVal   = 10 // IUIAutomationElement (+7)
	uiaElemSlotGetCurrentPropertyValEx = 11 // IUIAutomationElement (+8)
	uiaElemSlotGetCurrentControlType   = 21 // IUIAutomationElement (+18)
	uiaElemSlotGetCurrentIsEnabled     = 28 // IUIAutomationElement (+25)
	uiaElemSlotGetCurrentIsPassword    = 35 // IUIAutomationElement (+32)
	uiaElemSlotGetCurrentIsOffscreen   = 38 // IUIAutomationElement (+35)
	uiaElemSlotGetCurrentBoundingRect  = 43 // IUIAutomationElement (+40)
)

type winGUITHREADINFO struct {
	cbSize        uint32
	flags         uint32
	hwndActive    uintptr
	hwndFocus     uintptr
	hwndCapture   uintptr
	hwndMenuOwner uintptr
	hwndMoveSize  uintptr
	hwndCaret     uintptr
	rcCaret       winRect
}

type comVtblObj struct {
	vtbl *[96]uintptr
}

type comVariant struct {
	vt        uint16
	reserved1 uint16
	reserved2 uint16
	reserved3 uint16
	val       uintptr
	val2      uintptr
}

var (
	ole32Input           = syscall.NewLazyDLL("ole32.dll")
	oleaut32Input        = syscall.NewLazyDLL("oleaut32.dll")
	procGetGUIThreadInfo = user32Input.NewProc("GetGUIThreadInfo")
	procGetClassNameW    = user32Input.NewProc("GetClassNameW")
	procGetWindowLongW   = user32Input.NewProc("GetWindowLongW")
	procGetClientRect    = user32Input.NewProc("GetClientRect")
	procClientToScreen   = user32Input.NewProc("ClientToScreen")
	procCoInitializeEx   = ole32Input.NewProc("CoInitializeEx")
	procCoUninitialize   = ole32Input.NewProc("CoUninitialize")
	procCoCreateInstance = ole32Input.NewProc("CoCreateInstance")
	procVariantClear     = oleaut32Input.NewProc("VariantClear")

	clsidCUIAutomation  = windows.GUID{Data1: 0xff48dba4, Data2: 0x60ef, Data3: 0x4201, Data4: [8]byte{0xaa, 0x87, 0x54, 0x10, 0x3e, 0xef, 0x59, 0x4e}}
	clsidCUIAutomation8 = windows.GUID{Data1: 0xe22ad333, Data2: 0xb25f, Data3: 0x460c, Data4: [8]byte{0x83, 0xd0, 0x05, 0x81, 0x10, 0x73, 0x95, 0xc9}}
	iidIUIAutomation    = windows.GUID{Data1: 0x30cbe57d, Data2: 0xd9d0, Data3: 0x452a, Data4: [8]byte{0xab, 0x13, 0x7a, 0xc5, 0xac, 0x48, 0x25, 0xee}}
	iidIUIAutomation2   = windows.GUID{Data1: 0x34723aff, Data2: 0x0c9d, Data3: 0x49d0, Data4: [8]byte{0x98, 0x96, 0x7a, 0xb5, 0x2d, 0xf8, 0xcd, 0x8a}}

	winTextFocusWorker = &textFocusWorker{}
)

type textFocusReq struct {
	query TextInputFocusQuery
	done  chan textFocusResp
}

type textFocusResp struct {
	focused bool
	ok      bool
	tainted bool
}

type textFocusWorker struct {
	mu    sync.Mutex
	tasks chan textFocusReq
}

func (w *textFocusWorker) ensure() chan textFocusReq {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.tasks != nil {
		return w.tasks
	}
	ch := make(chan textFocusReq, 8)
	w.tasks = ch
	go w.run(ch)
	return ch
}

func (w *textFocusWorker) retire(ch chan textFocusReq) {
	w.mu.Lock()
	if w.tasks == ch {
		w.tasks = nil
	}
	w.mu.Unlock()
	for {
		select {
		case req := <-ch:
			req.done <- textFocusResp{tainted: true}
		default:
			return
		}
	}
}

func (w *textFocusWorker) query(q TextInputFocusQuery) (bool, bool) {
	for attempt := 0; attempt < 2; attempt++ {
		ch := w.ensure()
		respCh := make(chan textFocusResp, 1)
		select {
		case ch <- textFocusReq{query: q, done: respCh}:
		case <-time.After(250 * time.Millisecond):
			return false, false
		}
		select {
		case resp := <-respCh:
			if resp.tainted {
				if attempt == 0 {
					continue
				}
				return false, false
			}
			return resp.focused, resp.ok
		case <-time.After(350 * time.Millisecond):
			return false, false
		}
	}
	return false, false
}

func (w *textFocusWorker) run(tasks chan textFocusReq) {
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
	var comInited bool
	var uia *comVtblObj

	cleanupCOM := func() {
		if uia != nil {
			comRelease(uia)
			uia = nil
		}
		if comInited {
			_, _, _ = procCoUninitialize.Call()
			comInited = false
		}
	}
	defer func() {
		cleanupCOM()
		if attachedDesk != 0 {
			_, _, _ = procCloseDesktop.Call(attachedDesk)
		}
	}()

	ensureUIA := func() *comVtblObj {
		if uia != nil {
			return uia
		}
		if procCoInitializeEx.Find() != nil || procCoCreateInstance.Find() != nil {
			return nil
		}
		if !comInited {
			hr, _, _ := procCoInitializeEx.Call(0, coinitMultithreaded)
			hr32 := int32(hr)
			if hr32 >= 0 {
				comInited = true
			} else if hr32 != hrRPCChangedMode {
				return nil
			}
		}
		uia = createUIAutomationWin()
		return uia
	}

	for req := range tasks {
		if attachedDesk == 0 || time.Since(lastDesktopCheck) >= 500*time.Millisecond {
			switched, err := attachActiveInputDesktop(&attachedDesk, &attachedName)
			if err != nil {
				lastDesktopCheck = time.Time{}
				if errors.Is(err, errInputWorkerTainted) {
					tainted = true
					req.done <- textFocusResp{tainted: true}
					w.retire(tasks)
					return
				}
			} else {
				lastDesktopCheck = time.Now()
				if switched && uia != nil {
					// Desktop switched (e.g. Default <-> Winlogon): recycle COM
					// on a fresh thread bound to the new input desktop.
					tainted = true
					req.done <- textFocusResp{tainted: true}
					w.retire(tasks)
					return
				}
			}
		}

		allowNonHit := req.query.AllowNonHitFocus || strings.EqualFold(attachedName, "Winlogon")
		clickX, clickY, hasClick := resolveClickPointWin(req.query, allowNonHit)

		gui := queryWin32GUIFocus(hasClick, clickX, clickY, allowNonHit)
		if !gui.ok {
			// Active input desktop may have switched (Default <-> Winlogon)
			// within the 500ms cache window; re-attach immediately before UIA.
			lastDesktopCheck = time.Time{}
			switched, err := attachActiveInputDesktop(&attachedDesk, &attachedName)
			if errors.Is(err, errInputWorkerTainted) {
				tainted = true
				req.done <- textFocusResp{tainted: true}
				w.retire(tasks)
				return
			}
			if err == nil {
				lastDesktopCheck = time.Now()
				if switched && uia != nil {
					tainted = true
					req.done <- textFocusResp{tainted: true}
					w.retire(tasks)
					return
				}
				if switched {
					allowNonHit = req.query.AllowNonHitFocus || strings.EqualFold(attachedName, "Winlogon")
					clickX, clickY, hasClick = resolveClickPointWin(req.query, allowNonHit)
					gui = queryWin32GUIFocus(hasClick, clickX, clickY, allowNonHit)
				}
			}
		}
		if gui.ok && gui.conclusive {
			req.done <- textFocusResp{focused: gui.focused, ok: true}
			continue
		}

		auto := ensureUIA()
		var uiaRes uiaQueryResult
		if auto != nil {
			uiaRes = queryUIAutomationFocus(auto, gui.inTerminal, hasClick, clickX, clickY, allowNonHit)
		}
		if uiaRes.ok && uiaRes.conclusive {
			req.done <- textFocusResp{focused: uiaRes.focused, ok: true}
			continue
		}
		if gui.ok {
			if !uiaRes.ok && gui.focusClassLower == "cascadia_hosting_window_class" && gui.hasFocusBounds {
				hit := !hasClick || allowNonHit || gui.focusBounds.containsPoint(clickX, clickY, winFocusHitTolerancePx)
				req.done <- textFocusResp{focused: hit, ok: true}
				continue
			}
			if (gui.caretBlinking || gui.caretActiveOnFocus) &&
				!isWin32ChromiumClass(gui.focusClassLower) &&
				!isWin32ChromiumClass(gui.activeClassLower) {
				if !hasClick || allowNonHit {
					req.done <- textFocusResp{focused: true, ok: true}
					continue
				}
				hit := win32CaretMatchesClick(
					clickX, clickY,
					gui.hasCaretWindowBounds, gui.caretWindowBounds,
					gui.hasCaretScreenBounds, gui.caretScreenBounds,
				)
				req.done <- textFocusResp{focused: hit, ok: true}
				continue
			}
			req.done <- textFocusResp{focused: false, ok: true}
			continue
		}
		req.done <- textFocusResp{focused: uiaRes.focused, ok: uiaRes.ok}
	}
}

type win32GUIFocusResult struct {
	focused              bool
	conclusive           bool
	inTerminal           bool
	ok                   bool
	focusClassLower      string
	activeClassLower     string
	caretBlinking        bool
	caretActiveOnFocus   bool
	hasFocusBounds       bool
	focusBounds          focusBounds
	hasCaretWindowBounds bool
	caretWindowBounds    focusBounds
	hasCaretScreenBounds bool
	caretScreenBounds    focusBounds
}

type uiaQueryResult struct {
	focused    bool
	conclusive bool
	ok         bool
}

func resolveClickPointWin(q TextInputFocusQuery, allowNonHit bool) (x, y float64, ok bool) {
	if allowNonHit {
		return 0, 0, false
	}
	if q.HasPoint {
		if procGetSystemMetrics.Find() == nil {
			vxR, _, _ := procGetSystemMetrics.Call(smXVirtualScreen)
			vyR, _, _ := procGetSystemMetrics.Call(smYVirtualScreen)
			vwR, _, _ := procGetSystemMetrics.Call(smCXVirtualScreen)
			vhR, _, _ := procGetSystemMetrics.Call(smCYVirtualScreen)
			vw, vh := int32(vwR), int32(vhR)
			if vw > 0 && vh > 0 {
				cx, cy := virtualPoint(q.NormX, q.NormY, int32(vxR), int32(vyR), vw, vh)
				return float64(cx), float64(cy), true
			}
		}
	}
	if q.HasPoint || q.UseCursorPos {
		var pt winPoint
		if procGetCursorPos.Find() == nil {
			if r, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt))); r != 0 {
				return float64(pt.X), float64(pt.Y), true
			}
		}
	}
	return 0, 0, false
}

func winWindowBounds(hwnd uintptr) (focusBounds, bool) {
	if hwnd == 0 || procGetWindowRect.Find() != nil {
		return focusBounds{}, false
	}
	var rc winRect
	r, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	if r == 0 {
		return focusBounds{}, false
	}
	b := focusBounds{
		Left:   float64(rc.Left),
		Top:    float64(rc.Top),
		Right:  float64(rc.Right),
		Bottom: float64(rc.Bottom),
	}
	return b, b.valid()
}

func winClientRectToScreen(hwnd uintptr, rc winRect) (focusBounds, bool) {
	if hwnd == 0 || procClientToScreen.Find() != nil {
		return focusBounds{}, false
	}
	tl := winPoint{X: rc.Left, Y: rc.Top}
	br := winPoint{X: rc.Right, Y: rc.Bottom}
	r1, _, _ := procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&tl)))
	r2, _, _ := procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&br)))
	if r1 == 0 || r2 == 0 {
		return focusBounds{}, false
	}
	left, right := float64(tl.X), float64(br.X)
	if left > right {
		left, right = right, left
	}
	top, bottom := float64(tl.Y), float64(br.Y)
	if top > bottom {
		top, bottom = bottom, top
	}
	if right == left && bottom > top {
		right = left + 1
	}
	if bottom == top && right > left {
		bottom = top + 1
	}
	b := focusBounds{Left: left, Top: top, Right: right, Bottom: bottom}
	return b, b.valid()
}

func winClientScreenBounds(hwnd uintptr) (focusBounds, bool) {
	if hwnd == 0 || procGetClientRect.Find() != nil {
		return winWindowBounds(hwnd)
	}
	var rc winRect
	r, _, _ := procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	if r == 0 || rc.Right <= rc.Left || rc.Bottom <= rc.Top {
		return winWindowBounds(hwnd)
	}
	if b, ok := winClientRectToScreen(hwnd, rc); ok {
		return b, true
	}
	return winWindowBounds(hwnd)
}

func winClassName(hwnd uintptr) string {
	if hwnd == 0 || procGetClassNameW.Find() != nil {
		return ""
	}
	var buf [128]uint16
	n, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

func queryWin32GUIFocus(hasClick bool, clickX, clickY float64, allowNonHit bool) win32GUIFocusResult {
	if procGetGUIThreadInfo.Find() != nil {
		return win32GUIFocusResult{}
	}
	var gti winGUITHREADINFO
	gti.cbSize = uint32(unsafe.Sizeof(gti))
	r, _, _ := procGetGUIThreadInfo.Call(0, uintptr(unsafe.Pointer(&gti)))
	if r == 0 {
		return win32GUIFocusResult{}
	}
	focusClass := winClassName(gti.hwndFocus)
	activeClass := winClassName(gti.hwndActive)
	focusLower := strings.ToLower(strings.TrimSpace(focusClass))
	activeLower := strings.ToLower(strings.TrimSpace(activeClass))
	inTerminal := isWin32TerminalClass(activeLower)
	var readOnly bool
	if gti.hwndFocus != 0 && procGetWindowLongW.Find() == nil {
		style, _, _ := procGetWindowLongW.Call(gti.hwndFocus, winGWLStyle)
		readOnly = uint32(style)&winESReadOnly != 0
	}
	var focusBoundsVal focusBounds
	var hasFocusBounds bool
	if gti.hwndFocus != 0 {
		if isWin32TerminalClass(focusLower) {
			focusBoundsVal, hasFocusBounds = winClientScreenBounds(gti.hwndFocus)
		} else {
			focusBoundsVal, hasFocusBounds = winWindowBounds(gti.hwndFocus)
		}
	}
	caretNonEmpty := gti.rcCaret.Right > gti.rcCaret.Left || gti.rcCaret.Bottom > gti.rcCaret.Top
	caretBlinking := gti.hwndCaret != 0 && (gti.flags&winGUICaretBlinking != 0)
	caretOnFocus := gti.hwndCaret != 0 && caretNonEmpty && (gti.hwndCaret == gti.hwndFocus || gti.hwndCaret == gti.hwndActive)
	var caretWinBounds, caretScrBounds focusBounds
	var hasCaretWinBounds, hasCaretScrBounds bool
	if gti.hwndCaret != 0 {
		caretWinBounds, hasCaretWinBounds = winWindowBounds(gti.hwndCaret)
		if caretNonEmpty {
			caretScrBounds, hasCaretScrBounds = winClientRectToScreen(gti.hwndCaret, gti.rcCaret)
		}
	}
	focused, conclusive := classifyWin32GUIFocus(win32GUIFocusInfo{
		InMenuMode:         gti.flags&winGUIAnyMenuMode != 0,
		CaretBlinking:      caretBlinking,
		CaretActiveOnFocus: caretOnFocus,
		FocusClassName:     focusClass,
		ActiveClassName:    activeClass,
		FocusStyleReadOnly: readOnly,
		HasFocusBounds:     hasFocusBounds,
		FocusBounds:        focusBoundsVal,
		HasClickPoint:      hasClick,
		ClickX:             clickX,
		ClickY:             clickY,
		AllowNonHitFocus:   allowNonHit,
	})
	return win32GUIFocusResult{
		focused:              focused,
		conclusive:           conclusive,
		inTerminal:           inTerminal,
		ok:                   true,
		focusClassLower:      focusLower,
		activeClassLower:     activeLower,
		caretBlinking:        caretBlinking,
		caretActiveOnFocus:   caretOnFocus,
		hasFocusBounds:       hasFocusBounds,
		focusBounds:          focusBoundsVal,
		hasCaretWindowBounds: hasCaretWinBounds,
		caretWindowBounds:    caretWinBounds,
		hasCaretScreenBounds: hasCaretScrBounds,
		caretScreenBounds:    caretScrBounds,
	}
}

func createUIAutomationWin() *comVtblObj {
	var obj *comVtblObj
	hr, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidCUIAutomation8)),
		0,
		clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidIUIAutomation2)),
		uintptr(unsafe.Pointer(&obj)),
	)
	if int32(hr) >= 0 && obj != nil {
		_, _, _ = syscall.SyscallN(obj.vtbl[uia2SlotPutConnectionTimeout], uintptr(unsafe.Pointer(obj)), uiaConnectTimeoutMs)
		_, _, _ = syscall.SyscallN(obj.vtbl[uia2SlotPutTransactionTimeout], uintptr(unsafe.Pointer(obj)), uiaTransactTimeoutMs)
		return obj
	}
	obj = nil
	hr, _, _ = procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidCUIAutomation)),
		0,
		clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidIUIAutomation)),
		uintptr(unsafe.Pointer(&obj)),
	)
	if int32(hr) >= 0 && obj != nil {
		return obj
	}
	return nil
}

func queryUIAutomationFocus(uia *comVtblObj, inTerminal, hasClick bool, clickX, clickY float64, allowNonHit bool) uiaQueryResult {
	if uia == nil {
		return uiaQueryResult{}
	}
	var elem *comVtblObj
	hr, _, _ := syscall.SyscallN(
		uia.vtbl[uiaSlotGetFocusedElement],
		uintptr(unsafe.Pointer(uia)),
		uintptr(unsafe.Pointer(&elem)),
	)
	if int32(hr) < 0 || elem == nil {
		return uiaQueryResult{}
	}
	defer comRelease(elem)

	var ctrlType int32
	hr, _, _ = syscall.SyscallN(
		elem.vtbl[uiaElemSlotGetCurrentControlType],
		uintptr(unsafe.Pointer(elem)),
		uintptr(unsafe.Pointer(&ctrlType)),
	)
	if int32(hr) < 0 {
		return uiaQueryResult{}
	}

	var enabled int32 = 1
	hr, _, _ = syscall.SyscallN(
		elem.vtbl[uiaElemSlotGetCurrentIsEnabled],
		uintptr(unsafe.Pointer(elem)),
		uintptr(unsafe.Pointer(&enabled)),
	)
	if int32(hr) < 0 {
		enabled = 1
	}

	var isPassword int32
	_, _, _ = syscall.SyscallN(
		elem.vtbl[uiaElemSlotGetCurrentIsPassword],
		uintptr(unsafe.Pointer(elem)),
		uintptr(unsafe.Pointer(&isPassword)),
	)

	var isOffscreen int32
	hrOff, _, _ := syscall.SyscallN(
		elem.vtbl[uiaElemSlotGetCurrentIsOffscreen],
		uintptr(unsafe.Pointer(elem)),
		uintptr(unsafe.Pointer(&isOffscreen)),
	)
	offscreen := int32(hrOff) >= 0 && isOffscreen != 0

	var rect winRect
	var bounds focusBounds
	var hasBounds bool
	hrRect, _, _ := syscall.SyscallN(
		elem.vtbl[uiaElemSlotGetCurrentBoundingRect],
		uintptr(unsafe.Pointer(elem)),
		uintptr(unsafe.Pointer(&rect)),
	)
	if int32(hrRect) >= 0 {
		bounds = focusBounds{
			Left:   float64(rect.Left),
			Top:    float64(rect.Top),
			Right:  float64(rect.Right),
			Bottom: float64(rect.Bottom),
		}
		hasBounds = bounds.valid()
	}

	textEditAvail, _ := uiaBoolProperty(elem, uiaPropIsTextEditPatternAvailable)
	textAvail, _ := uiaBoolProperty(elem, uiaPropIsTextPatternAvailable)
	valAvail, _ := uiaBoolProperty(elem, uiaPropIsValuePatternAvailable)
	var valReadOnly, hasValReadOnly bool
	if valAvail {
		// Use ignoreDefaultValue=TRUE (GetCurrentPropertyValueEx) and only query
		// when ValuePattern is available: Windows UIA returns VARIANT_TRUE as
		// the default value for ValueIsReadOnly on controls without ValuePattern.
		valReadOnly, hasValReadOnly = uiaBoolPropertyNoDefault(elem, uiaPropValueIsReadOnly)
	}

	focused, conclusive := evaluateUIATextInputFocus(uiaFocusInfo{
		ControlType:                ctrlType,
		Enabled:                    enabled != 0,
		IsPassword:                 isPassword != 0,
		IsOffscreen:                offscreen,
		IsTextEditPatternAvailable: textEditAvail,
		IsTextPatternAvailable:     textAvail,
		IsValuePatternAvailable:    valAvail,
		HasValueReadOnly:           hasValReadOnly,
		ValueReadOnly:              valReadOnly,
		InTerminalWindow:           inTerminal,
		HasBounds:                  hasBounds,
		Bounds:                     bounds,
		HasClickPoint:              hasClick,
		ClickX:                     clickX,
		ClickY:                     clickY,
		AllowNonHitFocus:           allowNonHit,
	})
	return uiaQueryResult{focused: focused, conclusive: conclusive, ok: true}
}

func uiaBoolProperty(elem *comVtblObj, propID int32) (val bool, present bool) {
	if elem == nil {
		return false, false
	}
	var v comVariant
	hr, _, _ := syscall.SyscallN(
		elem.vtbl[uiaElemSlotGetCurrentPropertyVal],
		uintptr(unsafe.Pointer(elem)),
		uintptr(propID),
		uintptr(unsafe.Pointer(&v)),
	)
	if procVariantClear.Find() == nil {
		defer func() {
			_, _, _ = procVariantClear.Call(uintptr(unsafe.Pointer(&v)))
		}()
	}
	if int32(hr) < 0 || v.vt != vtBool {
		return false, false
	}
	return int16(v.val&0xffff) != 0, true
}

func uiaBoolPropertyNoDefault(elem *comVtblObj, propID int32) (val bool, present bool) {
	if elem == nil {
		return false, false
	}
	var v comVariant
	hr, _, _ := syscall.SyscallN(
		elem.vtbl[uiaElemSlotGetCurrentPropertyValEx],
		uintptr(unsafe.Pointer(elem)),
		uintptr(propID),
		1, // ignoreDefaultValue = TRUE -> VT_UNKNOWN (ReservedNotSupportedValue) when absent
		uintptr(unsafe.Pointer(&v)),
	)
	if procVariantClear.Find() == nil {
		defer func() {
			_, _, _ = procVariantClear.Call(uintptr(unsafe.Pointer(&v)))
		}()
	}
	if int32(hr) < 0 || v.vt != vtBool {
		return false, false
	}
	return int16(v.val&0xffff) != 0, true
}

func comRelease(obj *comVtblObj) {
	if obj == nil || obj.vtbl == nil {
		return
	}
	_, _, _ = syscall.SyscallN(obj.vtbl[comSlotRelease], uintptr(unsafe.Pointer(obj)))
}

// FocusedTextInputSupported reports whether the host OS can natively inspect
// whether keyboard focus sits inside an editable text field.
func FocusedTextInputSupported() bool {
	return true
}

// IsFocusedTextInput reports whether the currently focused UI control on the
// active Windows input desktop accepts live text input.
func IsFocusedTextInput() (bool, bool) {
	return IsFocusedTextInputAt(TextInputFocusQuery{})
}

// IsFocusedTextInputAt reports whether the currently focused UI control on the
// active Windows input desktop accepts live text input and (when unlocked with
// click coordinates) visually covers the clicked point.
func IsFocusedTextInputAt(query TextInputFocusQuery) (bool, bool) {
	return winTextFocusWorker.query(query)
}

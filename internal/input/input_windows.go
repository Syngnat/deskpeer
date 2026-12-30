//go:build windows

package input

import (
	"errors"
	"fmt"
	"math"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"
	"unsafe"

	"github.com/lxn/win"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/winlock"
)

var (
	prepareTextInputTileForManualUnlock = winlock.PrepareTextInputTileForManualUnlock
	isSessionLockedForEnter             = winlock.IsSessionLocked
)

const winMouseEventHWheel uint32 = 0x01000

type inputTask struct {
	isMove bool
	fn     func() error
	done   chan error
}

type windowsInjector struct {
	mu          sync.Mutex
	heldButtons     map[string]bool
	heldCodes       map[uint32]bool
	heldKeys        map[string]bool
	suppressEnterUp bool
	lastX       float64
	lastY       float64
	relAcc      relativeMouseAccumulator

	workerMu          sync.Mutex
	tasks             chan inputTask
	forceDesktopCheck atomic.Bool
	desktopIsWinlogon atomic.Bool
	lockProbeCache    lockScreenProbeCache
}

func (w *windowsInjector) SetHostScreenLocked(locked bool) {
	w.lockProbeCache.SetHint(locked)
}

func newPlatformInjector() Injector {
	return &windowsInjector{
		heldButtons: make(map[string]bool),
		heldCodes:   make(map[uint32]bool),
		heldKeys:    make(map[string]bool),
		lastX:       0.5,
		lastY:       0.5,
	}
}

func (w *windowsInjector) ensureWorker() chan inputTask {
	w.workerMu.Lock()
	defer w.workerMu.Unlock()
	if w.tasks != nil {
		return w.tasks
	}
	tasks := make(chan inputTask, 64)
	w.tasks = tasks
	go w.runWorker(tasks)
	return tasks
}

func (w *windowsInjector) retireWorker(tasks chan inputTask) {
	w.workerMu.Lock()
	if w.tasks == tasks {
		w.tasks = nil
	}
	w.workerMu.Unlock()
	for {
		select {
		case pending := <-tasks:
			pending.done <- errInputWorkerTainted
		default:
			return
		}
	}
}

func (w *windowsInjector) runWorker(tasks chan inputTask) {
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
	for task := range tasks {
		checkInterval := 200 * time.Millisecond
		shouldCheck := attachedDesk == 0 || w.forceDesktopCheck.Swap(false)
		if !shouldCheck {
			if task.isMove {
				if currentProcessElevated() {
					checkInterval = 500 * time.Millisecond
					shouldCheck = time.Since(lastDesktopCheck) >= checkInterval
				}
			} else {
				shouldCheck = time.Since(lastDesktopCheck) >= checkInterval
			}
		}
		if shouldCheck {
			if _, err := attachActiveInputDesktop(&attachedDesk, &attachedName); err != nil {
				lastDesktopCheck = time.Time{}
				if errors.Is(err, errInputWorkerTainted) {
					tainted = true
					task.done <- errInputWorkerTainted
					w.retireWorker(tasks)
					return
				}
				task.done <- err
				continue
			}
			w.desktopIsWinlogon.Store(strings.EqualFold(attachedName, "Winlogon"))
			lastDesktopCheck = time.Now()
		}
		err := task.fn()
		if err != nil {
			if errors.Is(err, ErrPrivilegeBlocked) && !errors.Is(err, ErrSASRequiresService) {
				switched, attachErr := attachActiveInputDesktop(&attachedDesk, &attachedName)
				if attachErr != nil {
					if errors.Is(attachErr, errInputWorkerTainted) {
						tainted = true
						task.done <- errInputWorkerTainted
						w.retireWorker(tasks)
						return
					}
					err = attachErr
					lastDesktopCheck = time.Time{}
				} else if shouldRetryInputAfterDesktopSwitch(err, currentProcessIsLocalSystem(), switched) {
					w.desktopIsWinlogon.Store(strings.EqualFold(attachedName, "Winlogon"))
					lastDesktopCheck = time.Now()
					err = task.fn()
					if err != nil {
						lastDesktopCheck = time.Time{}
					}
				} else {
					w.desktopIsWinlogon.Store(strings.EqualFold(attachedName, "Winlogon"))
					lastDesktopCheck = time.Time{}
				}
			} else {
				lastDesktopCheck = time.Time{}
			}
		}
		task.done <- err
	}
}

func (w *windowsInjector) runOnInputDesktop(fn func() error) error {
	return w.runOnInputDesktopMode(false, fn)
}

func (w *windowsInjector) runOnInputDesktopMode(isMove bool, fn func() error) error {
	for attempt := 0; attempt < 2; attempt++ {
		tasks := w.ensureWorker()
		done := make(chan error, 1)
		tasks <- inputTask{isMove: isMove, fn: fn, done: done}
		err := <-done
		if errors.Is(err, errInputWorkerTainted) {
			if attempt == 0 {
				continue
			}
			return desktopAccessDeniedError(currentProcessIsLocalSystem())
		}
		return err
	}
	return desktopAccessDeniedError(currentProcessIsLocalSystem())
}

func (w *windowsInjector) Inject(event Event) error {
	if err := Validate(event); err != nil {
		return err
	}
	switch event.effectiveKind() {
	case "mouse":
		if event.Relative && event.Action == "move" {
			return w.InjectRelativeMouse(event.DX, event.DY)
		}
		return w.runOnInputDesktopMode(event.Action == "move", func() error {
			return w.injectMouseTracked(event)
		})
	case KindMouseMove:
		if event.Relative {
			return w.InjectRelativeMouse(event.DX, event.DY)
		}
		absEv := event
		absEv.Type = "mouse"
		absEv.Action = "move"
		return w.runOnInputDesktopMode(true, func() error {
			return w.injectMouseTracked(absEv)
		})
	case "key":
		return w.runOnInputDesktop(func() error {
			return w.injectKeyTracked(event)
		})
	case "text":
		// Refresh desktop attachment before classifying Winlogon/UAC vs normal
		// desktop so freshly locked sessions or UAC prompts (where session-lock
		// hints stay false) never wait out the 200ms desktop recheck interval.
		w.forceDesktopCheck.Store(true)
		return w.runOnInputDesktop(func() error {
			return w.injectTextForCurrentDesktop(event.Text)
		})
	default:
		return ErrUnsupported
	}
}

func (w *windowsInjector) InjectRelativeMouse(dx, dy float64) error {
	if err := validateRelativeDelta(dx, dy); err != nil {
		return err
	}
	w.mu.Lock()
	ix, iy := w.relAcc.Accumulate(dx, dy)
	w.mu.Unlock()
	if ix == 0 && iy == 0 {
		return nil
	}
	return w.runOnInputDesktopMode(true, func() error {
		return injectRelativeMouseWin(ix, iy)
	})
}

func injectRelativeMouseWin(dx, dy int32) error {
	var mi win.MOUSE_INPUT
	mi.Type = win.INPUT_MOUSE
	mi.Mi.Dx = dx
	mi.Mi.Dy = dy
	mi.Mi.DwFlags = win.MOUSEEVENTF_MOVE
	return sendInput(unsafe.Pointer(&mi), unsafe.Sizeof(mi))
}

func (w *windowsInjector) injectMouseTracked(event Event) error {
	w.mu.Lock()
	if !event.Relative && event.Action != "wheel" {
		w.lastX = clamp01(event.X)
		w.lastY = clamp01(event.Y)
	}
	switch event.Action {
	case "down":
		btn := strings.ToLower(strings.TrimSpace(event.Button))
		if btn == "" {
			btn = "left"
		}
		w.heldButtons[btn] = true
	case "up":
		btn := strings.ToLower(strings.TrimSpace(event.Button))
		if btn == "" {
			btn = "left"
		}
		delete(w.heldButtons, btn)
	}
	w.mu.Unlock()
	return injectMouse(event)
}

func (w *windowsInjector) injectKeyTracked(event Event) error {
	down := event.Action == "down"
	var localSuppress bool
	w.mu.Lock()
	unmodifiedEnterDown := isUnmodifiedEnterKeyDown(event, w.heldCodes, w.heldKeys)
	if down && isEnterKeyEvent(event) {
		w.suppressEnterUp = false
	} else if !down && isEnterKeyEvent(event) && w.suppressEnterUp {
		localSuppress = true
	}
	if event.Code != 0 {
		if down {
			w.heldCodes[event.Code] = true
		} else {
			delete(w.heldCodes, event.Code)
		}
	} else if event.Key != "" {
		k := strings.ToLower(strings.TrimSpace(event.Key))
		if down {
			w.heldKeys[k] = true
		} else {
			delete(w.heldKeys, k)
		}
	}
	sasCombo := down && w.isCtrlAltDeleteHeldLocked()
	var sasHeldCodes []uint32
	var sasHeldKeys []string
	if sasCombo {
		for _, code := range []uint32{0xE0, 0xE4, 0xE2, 0xE6} {
			if w.heldCodes[code] {
				sasHeldCodes = append(sasHeldCodes, code)
			}
		}
		for _, key := range []string{"control", "ctrl", "alt"} {
			if w.heldKeys[key] {
				sasHeldKeys = append(sasHeldKeys, key)
			}
		}
	}
	if localSuppress {
		suppressKey, _ := resolveLockScreenEnterAction(event, false, &localSuppress, nil)
		w.suppressEnterUp = localSuppress
		w.mu.Unlock()
		if suppressKey {
			return nil
		}
		return injectKey(event)
	}
	w.mu.Unlock()
	if sasCombo {
		// Release held Ctrl/Alt modifiers before triggering SAS so they do not
		// stick across the Default -> Winlogon desktop transition, and force
		// the next input event to re-attach to the newly active input desktop.
		for _, code := range sasHeldCodes {
			_ = injectScanCode(code, true)
		}
		for _, key := range sasHeldKeys {
			_ = injectKey(Event{Type: "key", Action: "up", Key: key})
		}
		w.forceDesktopCheck.Store(true)
		// Windows ignores synthesized Ctrl+Alt+Del from SendInput; only SendSAS
		// from LocalSystem works. Report instead of silently dropping it.
		return trySendSAS()
	}
	if unmodifiedEnterDown && w.lockProbeCache.ShouldTryManualUnlock(
		currentProcessIsLocalSystem(),
		w.desktopIsWinlogon.Load(),
		time.Now(),
		isSessionLockedForEnter,
	) {
		suppressKey, forceDesktopRecheck := resolveLockScreenEnterAction(event, true, &localSuppress, prepareTextInputTileForManualUnlock)
		if forceDesktopRecheck {
			capture.WakeDisplay()
			w.forceDesktopCheck.Store(true)
		}
		if suppressKey {
			w.mu.Lock()
			if localSuppress {
				w.suppressEnterUp = true
			}
			if event.Code != 0 {
				delete(w.heldCodes, event.Code)
			} else if event.Key != "" {
				delete(w.heldKeys, strings.ToLower(strings.TrimSpace(event.Key)))
			}
			w.mu.Unlock()
			return nil
		}
	}
	return injectKey(event)
}

func (w *windowsInjector) isCtrlAltDeleteHeldLocked() bool {
	ctrl := w.heldKeys["control"] || w.heldKeys["ctrl"] || w.heldCodes[0xE0] || w.heldCodes[0xE4]
	alt := w.heldKeys["alt"] || w.heldCodes[0xE2] || w.heldCodes[0xE6]
	del := w.heldKeys["delete"] || w.heldKeys["del"] || w.heldCodes[0x4C] || w.heldCodes[0x63]
	return ctrl && alt && del
}

func (w *windowsInjector) Reset() {
	_ = w.runOnInputDesktop(func() error {
		w.mu.Lock()
		buttons := make([]string, 0, len(w.heldButtons))
		for b := range w.heldButtons {
			buttons = append(buttons, b)
		}
		clear(w.heldButtons)
		codes := make([]uint32, 0, len(w.heldCodes))
		for c := range w.heldCodes {
			codes = append(codes, c)
		}
		clear(w.heldCodes)
		keys := make([]string, 0, len(w.heldKeys))
		for k := range w.heldKeys {
			keys = append(keys, k)
		}
		clear(w.heldKeys)
		w.suppressEnterUp = false
		w.relAcc.Reset()
		x, y := w.lastX, w.lastY
		w.mu.Unlock()

		for _, b := range buttons {
			_ = injectMouse(Event{Type: "mouse", Action: "up", Button: b, X: x, Y: y})
		}
		for _, c := range codes {
			_ = injectKey(Event{Type: "key", Action: "up", Code: c})
		}
		for _, k := range keys {
			_ = injectKey(Event{Type: "key", Action: "up", Key: k})
		}
		return nil
	})
}

func injectMouse(event Event) error {
	var nx, ny float64
	var dx, dy int32
	var moveFlags uint32
	if !event.Relative {
		nx = clamp01(event.X)
		ny = clamp01(event.Y)
		dx = int32(math.Round(nx * 65535))
		dy = int32(math.Round(ny * 65535))
		moveFlags = win.MOUSEEVENTF_MOVE | win.MOUSEEVENTF_ABSOLUTE | win.MOUSEEVENTF_VIRTUALDESK
	}
	var mi win.MOUSE_INPUT
	mi.Type = win.INPUT_MOUSE
	mi.Mi.Dx = dx
	mi.Mi.Dy = dy
	if event.Action == "wheel" {
		if event.Delta != 0 {
			mi.Mi.DwFlags = moveFlags | win.MOUSEEVENTF_WHEEL
			mi.Mi.MouseData = uint32(event.Delta)
			if err := sendInput(unsafe.Pointer(&mi), unsafe.Sizeof(mi)); err != nil {
				return err
			}
		}
		if event.DeltaX != 0 {
			var hmi win.MOUSE_INPUT
			hmi.Type = win.INPUT_MOUSE
			hmi.Mi.Dx = dx
			hmi.Mi.Dy = dy
			hmi.Mi.DwFlags = moveFlags | winMouseEventHWheel
			hmi.Mi.MouseData = uint32(event.DeltaX)
			if err := sendInput(unsafe.Pointer(&hmi), unsafe.Sizeof(hmi)); err != nil {
				return err
			}
		}
		if event.Relative {
			return checkCursorMouseUIPI()
		}
		return checkMouseUIPI(nx, ny)
	}
	switch event.Action {
	case "move":
		mi.Mi.DwFlags = win.MOUSEEVENTF_MOVE | win.MOUSEEVENTF_ABSOLUTE | win.MOUSEEVENTF_VIRTUALDESK
	case "down":
		flag, err := mouseButtonFlag(event.Button, true)
		if err != nil {
			return err
		}
		mi.Mi.DwFlags = moveFlags | flag
	case "up":
		flag, err := mouseButtonFlag(event.Button, false)
		if err != nil {
			return err
		}
		mi.Mi.DwFlags = moveFlags | flag
	}
	if err := sendInput(unsafe.Pointer(&mi), unsafe.Sizeof(mi)); err != nil {
		return err
	}
	if event.Action == "move" {
		return nil
	}
	if event.Relative {
		return checkCursorMouseUIPI()
	}
	return checkMouseUIPI(nx, ny)
}

func mouseButtonFlag(button string, down bool) (uint32, error) {
	switch strings.ToLower(button) {
	case "", "left":
		if down {
			return win.MOUSEEVENTF_LEFTDOWN, nil
		}
		return win.MOUSEEVENTF_LEFTUP, nil
	case "right":
		if down {
			return win.MOUSEEVENTF_RIGHTDOWN, nil
		}
		return win.MOUSEEVENTF_RIGHTUP, nil
	case "middle":
		if down {
			return win.MOUSEEVENTF_MIDDLEDOWN, nil
		}
		return win.MOUSEEVENTF_MIDDLEUP, nil
	default:
		return 0, errors.New("unsupported mouse button")
	}
}

func injectKey(event Event) error {
	if event.Code != 0 {
		if err := injectScanCode(event.Code, event.Action == "up"); err != nil {
			return err
		}
		return checkNonMouseUIPI()
	}
	vk, ok := virtualKey(event.Key)
	if !ok {
		return fmt.Errorf("unsupported key %q", event.Key)
	}
	var ki win.KEYBD_INPUT
	ki.Type = win.INPUT_KEYBOARD
	ki.Ki.WVk = vk
	ki.Ki.WScan = scanCodeForVK(vk)
	if isExtendedVK(vk) {
		ki.Ki.DwFlags |= win.KEYEVENTF_EXTENDEDKEY
	}
	if event.Action == "up" {
		ki.Ki.DwFlags |= win.KEYEVENTF_KEYUP
	}
	if err := sendInput(unsafe.Pointer(&ki), unsafe.Sizeof(ki)); err != nil {
		return err
	}
	return checkNonMouseUIPI()
}

func isExtendedVK(vk uint16) bool {
	switch vk {
	case win.VK_LEFT, win.VK_RIGHT, win.VK_UP, win.VK_DOWN,
		win.VK_HOME, win.VK_END, win.VK_PRIOR, win.VK_NEXT,
		win.VK_INSERT, win.VK_DELETE, win.VK_LWIN, win.VK_RWIN,
		win.VK_RCONTROL, win.VK_RMENU, win.VK_DIVIDE:
		return true
	default:
		return false
	}
}

func injectText(text string) error {
	for _, r := range text {
		for _, code := range utf16Units(r) {
			var ki win.KEYBD_INPUT
			ki.Type = win.INPUT_KEYBOARD
			ki.Ki.WScan = code
			ki.Ki.DwFlags = win.KEYEVENTF_UNICODE
			if err := sendInput(unsafe.Pointer(&ki), unsafe.Sizeof(ki)); err != nil {
				return err
			}
			ki.Ki.DwFlags = win.KEYEVENTF_UNICODE | win.KEYEVENTF_KEYUP
			if err := sendInput(unsafe.Pointer(&ki), unsafe.Sizeof(ki)); err != nil {
				return err
			}
		}
	}
	return checkNonMouseUIPI()
}

const (
	winErrorAccessDenied uint32  = 5
	smXVirtualScreen     uintptr = 76
	smYVirtualScreen     uintptr = 77
	smCXVirtualScreen    uintptr = 78
	smCYVirtualScreen    uintptr = 79
)

type winRect struct {
	Left, Top, Right, Bottom int32
}

type winPoint struct {
	X, Y int32
}

var (
	user32Input                  = syscall.NewLazyDLL("user32.dll")
	sasDLL                       = syscall.NewLazyDLL("sas.dll")
	procSendInput                = user32Input.NewProc("SendInput")
	procMapVirtualKeyW           = user32Input.NewProc("MapVirtualKeyW")
	procGetForegroundWindow      = user32Input.NewProc("GetForegroundWindow")
	procGetWindowThreadProcessId = user32Input.NewProc("GetWindowThreadProcessId")
	procGetWindowRect            = user32Input.NewProc("GetWindowRect")
	procGetCursorPos             = user32Input.NewProc("GetCursorPos")
	procGetSystemMetrics         = user32Input.NewProc("GetSystemMetrics")
	procOpenInputDesktop         = user32Input.NewProc("OpenInputDesktop")
	procSetThreadDesktop         = user32Input.NewProc("SetThreadDesktop")
	procCloseDesktop             = user32Input.NewProc("CloseDesktop")
	procGetUserObjectInfoW       = user32Input.NewProc("GetUserObjectInformationW")
	procSendSAS                  = sasDLL.NewProc("SendSAS")

	selfElevatedOnce sync.Once
	selfElevated     bool
	selfPID          = uint32(os.Getpid())

	uipiCacheMu sync.Mutex
	uipiByPID   = make(map[uint32]pidElevationEntry)
)

const uoiDesktopName uintptr = 2

func desktopName(hDesk uintptr) string {
	var buf [128]uint16
	var needed uint32
	ok, _, _ := procGetUserObjectInfoW.Call(
		hDesk,
		uoiDesktopName,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)*2),
		uintptr(unsafe.Pointer(&needed)),
	)
	if ok == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:])
}

func attachActiveInputDesktop(attachedDesk *uintptr, attachedName *string) (bool, error) {
	hDesk, _, callErr := procOpenInputDesktop.Call(0, 0, uintptr(windows.MAXIMUM_ALLOWED))
	if hDesk == 0 {
		if errno, ok := callErr.(syscall.Errno); ok && uint32(errno) == winErrorAccessDenied {
			return false, desktopAccessDeniedError(currentProcessIsLocalSystem())
		}
		return false, nil
	}
	name := desktopName(hDesk)
	if *attachedDesk != 0 && name != "" && strings.EqualFold(name, *attachedName) {
		_, _, _ = procCloseDesktop.Call(hDesk)
		return false, nil
	}
	if ok, _, setErr := procSetThreadDesktop.Call(hDesk); ok == 0 {
		_, _, _ = procCloseDesktop.Call(hDesk)
		errno, okErrno := setErr.(syscall.Errno)
		if okErrno && shouldRespawnInputWorkerOnDesktopSwitchFailure(uint32(errno), name, *attachedName) {
			return false, errInputWorkerTainted
		}
		accessDenied := okErrno && uint32(errno) == winErrorAccessDenied
		if err := setThreadDesktopFailedError(name, accessDenied, currentProcessIsLocalSystem()); err != nil {
			return false, err
		}
		return false, nil
	}
	if *attachedDesk != 0 {
		_, _, _ = procCloseDesktop.Call(*attachedDesk)
	}
	*attachedDesk = hDesk
	*attachedName = name
	return true, nil
}

func probeInputDesktopAccessDenied() bool {
	hDesk, _, callErr := procOpenInputDesktop.Call(0, 0, uintptr(windows.MAXIMUM_ALLOWED))
	if hDesk != 0 {
		_, _, _ = procCloseDesktop.Call(hDesk)
		return false
	}
	errno, ok := callErr.(syscall.Errno)
	return ok && uint32(errno) == winErrorAccessDenied
}

func ensureSoftwareSASGeneration() {
	key, _, err := registry.CreateKey(
		registry.LOCAL_MACHINE,
		`SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System`,
		registry.QUERY_VALUE|registry.SET_VALUE,
	)
	if err != nil {
		return
	}
	defer key.Close()
	cur, _, getErr := key.GetIntegerValue("SoftwareSASGeneration")
	next, needsWrite := softwareSASNextValue(uint32(cur), getErr == nil)
	if needsWrite {
		_ = key.SetDWordValue("SoftwareSASGeneration", next)
	}
}

func trySendSAS() error {
	action, err := sasStrategy(currentProcessElevated(), currentProcessIsLocalSystem())
	if action != sasActionSendAsService {
		return err
	}
	ensureSoftwareSASGeneration()
	// Delegate SendSAS(FALSE) to the Session 0 DeskPeerService process first:
	// Microsoft's sas.dll!SendSAS(FALSE) requires a true SCM service context
	// in Session 0 and can be silently ignored on Windows 10 (e.g. LTSC 2019)
	// when invoked from a Session 1 child process.
	if handled, svcErr := winlock.SendSASViaService(); handled {
		return svcErr
	}
	if err := sasDLL.Load(); err != nil {
		return fmt.Errorf("SendSAS unavailable (sas.dll): %w", err)
	}
	if err := procSendSAS.Find(); err != nil {
		return fmt.Errorf("SendSAS unavailable: %w", err)
	}
	_, _, _ = procSendSAS.Call(0)
	return nil
}

// currentProcessIsLocalSystem is a variable so tests can inject the identity.
var currentProcessIsLocalSystem = func() bool {
	selfSystemOnce.Do(func() {
		user, err := windows.GetCurrentProcessToken().GetTokenUser()
		if err != nil || user == nil || user.User.Sid == nil {
			return
		}
		selfSystem = user.User.Sid.IsWellKnown(windows.WinLocalSystemSid)
	})
	return selfSystem
}

var (
	selfSystemOnce sync.Once
	selfSystem     bool
)

type pidElevationEntry struct {
	elevated  bool
	checkedAt time.Time
}

func currentProcessElevated() bool {
	selfElevatedOnce.Do(func() {
		selfElevated = windows.GetCurrentProcessToken().IsElevated()
	})
	return selfElevated
}

func isProcessElevated(pid uint32) bool {
	if pid == 0 || pid == selfPID {
		return false
	}
	now := time.Now()
	uipiCacheMu.Lock()
	if entry, ok := uipiByPID[pid]; ok && now.Sub(entry.checkedAt) < 2*time.Second {
		uipiCacheMu.Unlock()
		return entry.elevated
	}
	uipiCacheMu.Unlock()

	elevated := queryProcessElevated(pid)

	uipiCacheMu.Lock()
	if len(uipiByPID) > 64 {
		clear(uipiByPID)
	}
	uipiByPID[pid] = pidElevationEntry{elevated: elevated, checkedAt: now}
	uipiCacheMu.Unlock()
	return elevated
}

func queryProcessElevated(pid uint32) bool {
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return errors.Is(err, windows.ERROR_ACCESS_DENIED)
	}
	defer windows.CloseHandle(handle)

	var token windows.Token
	if err := windows.OpenProcessToken(handle, windows.TOKEN_QUERY, &token); err != nil {
		return errors.Is(err, windows.ERROR_ACCESS_DENIED)
	}
	defer token.Close()
	return token.IsElevated()
}

var (
	fgElevatedMu         sync.Mutex
	fgElevatedChecked    time.Time
	fgElevatedCached     bool
	fgElevatedRectCached winRect
)

func foregroundElevatedRect() (bool, winRect) {
	if currentProcessElevated() {
		return false, winRect{}
	}
	fgElevatedMu.Lock()
	if !fgElevatedChecked.IsZero() && time.Since(fgElevatedChecked) < 200*time.Millisecond {
		elevated := fgElevatedCached
		rect := fgElevatedRectCached
		fgElevatedMu.Unlock()
		return elevated, rect
	}
	fgElevatedMu.Unlock()

	hwnd, _, _ := procGetForegroundWindow.Call()
	var elevated bool
	var rect winRect
	if hwnd != 0 {
		var pid uint32
		_, _, _ = procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if isProcessElevated(pid) {
			elevated = true
			if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rect))); ok == 0 {
				rect = winRect{}
			}
		}
	}
	fgElevatedMu.Lock()
	fgElevatedChecked = time.Now()
	fgElevatedCached = elevated
	fgElevatedRectCached = rect
	fgElevatedMu.Unlock()
	return elevated, rect
}

func checkNonMouseUIPI() error {
	elevated, _ := foregroundElevatedRect()
	if elevated {
		return ErrPrivilegeBlocked
	}
	return nil
}

func checkCursorMouseUIPI() error {
	elevated, rect := foregroundElevatedRect()
	if !elevated {
		return nil
	}
	var pt winPoint
	if ok, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt))); ok != 0 {
		if pointInRect(pt.X, pt.Y, rect.Left, rect.Top, rect.Right, rect.Bottom) {
			return ErrPrivilegeBlocked
		}
	}
	return nil
}

func checkMouseUIPI(nx, ny float64) error {
	elevated, rect := foregroundElevatedRect()
	if !elevated {
		return nil
	}
	vxR, _, _ := procGetSystemMetrics.Call(smXVirtualScreen)
	vyR, _, _ := procGetSystemMetrics.Call(smYVirtualScreen)
	vwR, _, _ := procGetSystemMetrics.Call(smCXVirtualScreen)
	vhR, _, _ := procGetSystemMetrics.Call(smCYVirtualScreen)
	tx, ty := virtualPoint(nx, ny, int32(vxR), int32(vyR), int32(vwR), int32(vhR))
	if pointInRect(tx, ty, rect.Left, rect.Top, rect.Right, rect.Bottom) {
		return ErrPrivilegeBlocked
	}
	var pt winPoint
	if ok, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt))); ok != 0 {
		if pointInRect(pt.X, pt.Y, rect.Left, rect.Top, rect.Right, rect.Bottom) {
			return ErrPrivilegeBlocked
		}
	}
	return nil
}

func scanCodeForVK(vk uint16) uint16 {
	const mapvkVKToVSC = 0
	sc, _, _ := procMapVirtualKeyW.Call(uintptr(vk), mapvkVKToVSC)
	return uint16(sc & 0xFF)
}

func sendInput(ptr unsafe.Pointer, size uintptr) error {
	return sendInputBatch(ptr, 1, size)
}

func sendInputBatch(ptr unsafe.Pointer, count int, size uintptr) error {
	if count <= 0 {
		return nil
	}
	sent, _, callErr := procSendInput.Call(uintptr(count), uintptr(ptr), size)
	if sent == 0 {
		if errno, ok := callErr.(syscall.Errno); ok && errno != 0 {
			if uint32(errno) == winErrorAccessDenied {
				return classifySendInputAccessDenied(currentProcessIsLocalSystem(), probeInputDesktopAccessDenied())
			}
			return fmt.Errorf("SendInput failed (win32 error %d)", errno)
		}
		return errors.New("SendInput failed")
	}
	return nil
}

func virtualKey(key string) (uint16, bool) {
	if key == " " {
		return win.VK_SPACE, true
	}
	key = strings.TrimSpace(key)
	if len([]rune(key)) == 1 {
		r := unicode.ToUpper([]rune(key)[0])
		if r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return uint16(r), true
		}
		punctuation := map[rune]uint16{
			'-':  0xBD, // VK_OEM_MINUS
			'=':  0xBB, // VK_OEM_PLUS
			'[':  0xDB, // VK_OEM_4
			']':  0xDD, // VK_OEM_6
			'\\': 0xDC, // VK_OEM_5
			';':  0xBA, // VK_OEM_1
			'\'': 0xDE, // VK_OEM_7
			'`':  0xC0, // VK_OEM_3
			',':  0xBC, // VK_OEM_COMMA
			'.':  0xBE, // VK_OEM_PERIOD
			'/':  0xBF, // VK_OEM_2
		}
		if vk, ok := punctuation[r]; ok {
			return vk, true
		}
	}
	keys := map[string]uint16{
		"enter": win.VK_RETURN, "return": win.VK_RETURN,
		"escape": win.VK_ESCAPE, "esc": win.VK_ESCAPE,
		"tab": win.VK_TAB, "backspace": win.VK_BACK,
		"space": win.VK_SPACE,
		"left":  win.VK_LEFT, "right": win.VK_RIGHT,
		"up": win.VK_UP, "down": win.VK_DOWN,
		"home": win.VK_HOME, "end": win.VK_END,
		"pageup": win.VK_PRIOR, "pagedown": win.VK_NEXT,
		"delete": win.VK_DELETE, "insert": win.VK_INSERT,
		"ctrl": win.VK_CONTROL, "control": win.VK_CONTROL,
		"shift": win.VK_SHIFT, "alt": win.VK_MENU,
		"meta": win.VK_LWIN, "win": win.VK_LWIN, "super": win.VK_LWIN, "cmd": win.VK_LWIN,
		"capslock": win.VK_CAPITAL, "printscreen": win.VK_SNAPSHOT,
		"f1": win.VK_F1, "f2": win.VK_F2, "f3": win.VK_F3, "f4": win.VK_F4,
		"f5": win.VK_F5, "f6": win.VK_F6, "f7": win.VK_F7, "f8": win.VK_F8,
		"f9": win.VK_F9, "f10": win.VK_F10, "f11": win.VK_F11, "f12": win.VK_F12,
	}
	vk, ok := keys[strings.ToLower(key)]
	return vk, ok
}

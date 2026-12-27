//go:build windows

package uiauto

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/winlock"
)

const (
	swShow             uintptr = 5
	swRestore          uintptr = 9
	gwlStyle                   = ^uintptr(15) // -16 (GWL_STYLE)
	gwlExStyle                 = ^uintptr(19) // -20 (GWL_EXSTYLE)
	wsExToolWindow     uint32  = 0x00000080
	wsExAppWindow      uint32  = 0x00040000
	esPassword         uint32  = 0x00000020
	wmGetText          uintptr = 0x000D
	smtoAbortIfHung    uintptr = 0x0002
	gaParent           uintptr = 1
	dwmwaCloaked       uintptr = 14
	maxEnumeratedWins          = 256
	maxChildScanPerWin         = 2048
)

type winPoint struct {
	X int32
	Y int32
}

type winRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type winGUIThreadInfo struct {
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

var (
	user32DLL   = windows.NewLazySystemDLL("user32.dll")
	dwmapiDLL   = windows.NewLazySystemDLL("dwmapi.dll")
	kernel32DLL = windows.NewLazySystemDLL("kernel32.dll")

	procEnumWindows              = user32DLL.NewProc("EnumWindows")
	procEnumChildWindows         = user32DLL.NewProc("EnumChildWindows")
	procIsWindow                 = user32DLL.NewProc("IsWindow")
	procIsWindowVisible          = user32DLL.NewProc("IsWindowVisible")
	procIsWindowEnabled          = user32DLL.NewProc("IsWindowEnabled")
	procIsIconic                 = user32DLL.NewProc("IsIconic")
	procGetWindowTextW           = user32DLL.NewProc("GetWindowTextW")
	procGetWindowRect            = user32DLL.NewProc("GetWindowRect")
	procGetForegroundWindow      = user32DLL.NewProc("GetForegroundWindow")
	procGetWindowThreadProcessId = user32DLL.NewProc("GetWindowThreadProcessId")
	procShowWindow               = user32DLL.NewProc("ShowWindow")
	procSetForegroundWindow      = user32DLL.NewProc("SetForegroundWindow")
	procBringWindowToTop         = user32DLL.NewProc("BringWindowToTop")
	procGetClassNameW            = user32DLL.NewProc("GetClassNameW")
	procRealGetWindowClassW      = user32DLL.NewProc("RealGetWindowClassW")
	procGetCursorPos             = user32DLL.NewProc("GetCursorPos")
	procGetWindowLongW           = user32DLL.NewProc("GetWindowLongW")
	procGetAncestor              = user32DLL.NewProc("GetAncestor")
	procGetGUIThreadInfo         = user32DLL.NewProc("GetGUIThreadInfo")
	procSendMessageTimeoutW      = user32DLL.NewProc("SendMessageTimeoutW")
	procAttachThreadInput        = user32DLL.NewProc("AttachThreadInput")
	procDwmGetWindowAttribute    = dwmapiDLL.NewProc("DwmGetWindowAttribute")
	procGetCurrentThreadId       = kernel32DLL.NewProc("GetCurrentThreadId")

	enumMu        sync.Mutex
	enumNextID    uintptr = 1
	topEnumMap            = make(map[uintptr]*topWindowCollector)
	childEnumMap          = make(map[uintptr]*childWindowCollector)
	topEnumCB             = syscall.NewCallback(enumTopWindowsCallback)
	childEnumCB           = syscall.NewCallback(enumChildWindowsCallback)
)

type topWindowCollector struct {
	ctx      context.Context
	fgHWND   uintptr
	pidNames map[uint32]string
	windows  []protocol.UIWindowInfo
}

type childWindowCollector struct {
	ctx      context.Context
	rootHWND uintptr
	maxDepth int
	maxNodes int
	inter    bool
	focusH   uintptr
	scanned  int
	nodes    []protocol.UITreeNode
}

func checkWindowsSessionInteractive(procSessionID uint32, isSystem, isLocked bool, activeDesktop string, deskErr error) error {
	if procSessionID == 0 {
		return ErrInteractiveDesktopUnavailable
	}
	if isSystem {
		if isLocked || deskErr != nil || !strings.EqualFold(strings.TrimSpace(activeDesktop), "Default") {
			return ErrInteractiveDesktopUnavailable
		}
	}
	return nil
}

func ensureInteractiveDesktop() error {
	var sessionID uint32
	if err := windows.ProcessIdToSessionId(uint32(os.Getpid()), &sessionID); err == nil && sessionID == 0 {
		return ErrInteractiveDesktopUnavailable
	}
	isSys := winlock.IsRunningAsSystem()
	if !isSys {
		return nil
	}
	locked := winlock.IsSessionLocked()
	deskName, deskErr := winlock.ActiveInputDesktopName()
	return checkWindowsSessionInteractive(sessionID, isSys, locked, deskName, deskErr)
}

func formatHWND(hwnd uintptr) string {
	return fmt.Sprintf("0x%x", uint64(hwnd))
}

func isWindowCloaked(hwnd uintptr) bool {
	if hwnd == 0 || procDwmGetWindowAttribute.Find() != nil {
		return false
	}
	var cloaked uint32
	hr, _, _ := procDwmGetWindowAttribute.Call(
		hwnd,
		dwmwaCloaked,
		uintptr(unsafe.Pointer(&cloaked)),
		unsafe.Sizeof(cloaked),
	)
	return int32(hr) >= 0 && cloaked != 0
}

func getWindowTextFast(hwnd uintptr) string {
	if hwnd == 0 {
		return ""
	}
	var buf [256]uint16
	n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

func sendGetTextBounded(hwnd uintptr) string {
	if hwnd == 0 || procSendMessageTimeoutW.Find() != nil {
		return ""
	}
	var buf [256]uint16
	var result uintptr
	ok, _, _ := procSendMessageTimeoutW.Call(
		hwnd,
		wmGetText,
		uintptr(len(buf)),
		uintptr(unsafe.Pointer(&buf[0])),
		smtoAbortIfHung,
		20, // 20ms max per control so hung target windows never stall tree inspection
		uintptr(unsafe.Pointer(&result)),
	)
	if ok == 0 || result == 0 {
		return ""
	}
	if int(result) > len(buf) {
		result = uintptr(len(buf))
	}
	return windows.UTF16ToString(buf[:result])
}

func getClassName(hwnd uintptr) string {
	if hwnd == 0 {
		return ""
	}
	var buf [128]uint16
	n, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

func getRealClassName(hwnd uintptr) string {
	if hwnd == 0 || procRealGetWindowClassW.Find() != nil {
		return ""
	}
	var buf [128]uint16
	n, _, _ := procRealGetWindowClassW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

func getWindowRect(hwnd uintptr) (winRect, bool) {
	if hwnd == 0 {
		return winRect{}, false
	}
	var rc winRect
	r, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	if r == 0 {
		return winRect{}, false
	}
	return rc, true
}

func getWindowStyle(hwnd uintptr) uint32 {
	if hwnd == 0 {
		return 0
	}
	st, _, _ := procGetWindowLongW.Call(hwnd, gwlStyle)
	return uint32(st)
}

func getWindowExStyle(hwnd uintptr) uint32 {
	if hwnd == 0 {
		return 0
	}
	st, _, _ := procGetWindowLongW.Call(hwnd, gwlExStyle)
	return uint32(st)
}

func isWindowVisible(hwnd uintptr) bool {
	r, _, _ := procIsWindowVisible.Call(hwnd)
	return r != 0
}

func isWindowEnabled(hwnd uintptr) bool {
	r, _, _ := procIsWindowEnabled.Call(hwnd)
	return r != 0
}

func isWindowMinimized(hwnd uintptr) bool {
	r, _, _ := procIsIconic.Call(hwnd)
	return r != 0
}

func getWindowPIDAndTID(hwnd uintptr) (uint32, uint32) {
	var pid uint32
	tid, _, _ := procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	return pid, uint32(tid)
}

func processExeName(pid uint32, cache map[uint32]string) string {
	if pid <= 4 {
		return ""
	}
	if cached, ok := cache[pid]; ok {
		return cached
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		cache[pid] = ""
		return ""
	}
	defer windows.CloseHandle(h)

	var buf [windows.MAX_PATH]uint16
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil || size == 0 {
		cache[pid] = ""
		return ""
	}
	name := filepath.Base(windows.UTF16ToString(buf[:size]))
	cache[pid] = name
	return name
}

func buildWin32WindowInfo(hwnd, fgHWND uintptr, pidNames map[uint32]string) (protocol.UIWindowInfo, bool) {
	if hwnd == 0 || !isWindowVisible(hwnd) || isWindowCloaked(hwnd) {
		return protocol.UIWindowInfo{}, false
	}
	exStyle := getWindowExStyle(hwnd)
	if (exStyle&wsExToolWindow != 0) && (exStyle&wsExAppWindow == 0) {
		return protocol.UIWindowInfo{}, false
	}
	title := strings.TrimSpace(getWindowTextFast(hwnd))
	if title == "" {
		return protocol.UIWindowInfo{}, false
	}
	cls := strings.ToLower(getClassName(hwnd))
	if cls == "progman" || cls == "workerw" {
		return protocol.UIWindowInfo{}, false
	}
	rc, ok := getWindowRect(hwnd)
	if !ok {
		return protocol.UIWindowInfo{}, false
	}
	minimized := isWindowMinimized(hwnd)
	w := int(rc.Right - rc.Left)
	h := int(rc.Bottom - rc.Top)
	if !minimized && (w <= 0 || h <= 0) {
		return protocol.UIWindowInfo{}, false
	}
	pid, _ := getWindowPIDAndTID(hwnd)
	app := processExeName(pid, pidNames)
	return SanitizeWindow(protocol.UIWindowInfo{
		ID:        formatHWND(hwnd),
		Title:     title,
		App:       app,
		PID:       int(pid),
		X:         int(rc.Left),
		Y:         int(rc.Top),
		Width:     w,
		Height:    h,
		Focused:   hwnd == fgHWND,
		Minimized: minimized,
	}), true
}

func enumTopWindowsCallback(hwnd, lparam uintptr) uintptr {
	enumMu.Lock()
	col := topEnumMap[lparam]
	enumMu.Unlock()
	if col == nil || col.ctx.Err() != nil || len(col.windows) >= maxEnumeratedWins {
		return 0
	}
	if info, ok := buildWin32WindowInfo(hwnd, col.fgHWND, col.pidNames); ok {
		col.windows = append(col.windows, info)
	}
	return 1
}

func listWindowsOS(ctx context.Context) ([]protocol.UIWindowInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := ensureInteractiveDesktop(); err != nil {
		return nil, err
	}
	fg, _, _ := procGetForegroundWindow.Call()
	col := &topWindowCollector{
		ctx:      ctx,
		fgHWND:   fg,
		pidNames: make(map[uint32]string, 32),
	}
	enumMu.Lock()
	slot := enumNextID
	enumNextID++
	if enumNextID == 0 {
		enumNextID = 1
	}
	topEnumMap[slot] = col
	enumMu.Unlock()
	defer func() {
		enumMu.Lock()
		delete(topEnumMap, slot)
		enumMu.Unlock()
	}()

	_, _, _ = procEnumWindows.Call(topEnumCB, slot)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return col.windows, nil
}

func focusWindowOS(ctx context.Context, windowID, query string) (protocol.UIWindowInfo, error) {
	wins, err := listWindowsOS(ctx)
	if err != nil {
		return protocol.UIWindowInfo{}, err
	}
	matched, ok := MatchWindow(wins, windowID, query)
	if !ok {
		return protocol.UIWindowInfo{}, fmt.Errorf("%w: id=%q query=%q", ErrWindowNotFound, windowID, query)
	}
	numID, ok := NormalizeWindowID(matched.ID)
	if !ok || numID == 0 {
		return protocol.UIWindowInfo{}, fmt.Errorf("%w: invalid window handle %q", ErrWindowNotFound, matched.ID)
	}
	hwnd := uintptr(numID)
	if r, _, _ := procIsWindow.Call(hwnd); r == 0 {
		return protocol.UIWindowInfo{}, fmt.Errorf("%w: window %q closed", ErrWindowNotFound, matched.ID)
	}

	if isWindowMinimized(hwnd) {
		_, _, _ = procShowWindow.Call(hwnd, swRestore)
	} else {
		_, _, _ = procShowWindow.Call(hwnd, swShow)
	}
	_, _, _ = procBringWindowToTop.Call(hwnd)
	_, _, _ = procSetForegroundWindow.Call(hwnd)

	fg, _, _ := procGetForegroundWindow.Call()
	if fg != hwnd && !winlock.IsRunningAsSystem() && procAttachThreadInput.Find() == nil {
		_, fgTID := getWindowPIDAndTID(fg)
		curTID, _, _ := procGetCurrentThreadId.Call()
		if fgTID != 0 && uintptr(fgTID) != curTID {
			attached, _, _ := procAttachThreadInput.Call(uintptr(fgTID), curTID, 1)
			_, _, _ = procBringWindowToTop.Call(hwnd)
			_, _, _ = procSetForegroundWindow.Call(hwnd)
			if attached != 0 {
				_, _, _ = procAttachThreadInput.Call(uintptr(fgTID), curTID, 0)
			}
		}
		fg, _, _ = procGetForegroundWindow.Call()
	}

	pidNames := map[uint32]string{uint32(matched.PID): matched.App}
	if refreshed, ok := buildWin32WindowInfo(hwnd, fg, pidNames); ok {
		return refreshed, nil
	}
	matched.Focused = fg == hwnd
	matched.Minimized = isWindowMinimized(hwnd)
	return matched, nil
}

func childDepthFromRoot(child, root uintptr, limit int) int {
	if child == 0 || child == root {
		return 0
	}
	depth := 0
	cur := child
	for cur != 0 && cur != root && depth < limit {
		depth++
		if procGetAncestor.Find() != nil {
			return 1
		}
		parent, _, _ := procGetAncestor.Call(cur, gaParent)
		if parent == 0 || parent == cur {
			break
		}
		cur = parent
	}
	if depth <= 0 {
		return 1
	}
	return depth
}

func focusedChildHWND(rootHWND uintptr) uintptr {
	if rootHWND == 0 || procGetGUIThreadInfo.Find() != nil {
		return 0
	}
	_, tid := getWindowPIDAndTID(rootHWND)
	if tid == 0 {
		return 0
	}
	var gti winGUIThreadInfo
	gti.cbSize = uint32(unsafe.Sizeof(gti))
	r, _, _ := procGetGUIThreadInfo.Call(uintptr(tid), uintptr(unsafe.Pointer(&gti)))
	if r == 0 {
		return 0
	}
	return gti.hwndFocus
}

func enumChildWindowsCallback(hwnd, lparam uintptr) uintptr {
	enumMu.Lock()
	col := childEnumMap[lparam]
	enumMu.Unlock()
	if col == nil || col.ctx.Err() != nil || len(col.nodes) >= col.maxNodes || col.scanned >= maxChildScanPerWin {
		return 0
	}
	col.scanned++
	if !isWindowVisible(hwnd) {
		return 1
	}
	depth := childDepthFromRoot(hwnd, col.rootHWND, col.maxDepth+1)
	if depth > col.maxDepth {
		return 1
	}
	rc, ok := getWindowRect(hwnd)
	if !ok {
		return 1
	}
	w := int(rc.Right - rc.Left)
	h := int(rc.Bottom - rc.Top)
	if w < 2 || h < 2 {
		return 1
	}
	cls := getClassName(hwnd)
	realCls := getRealClassName(hwnd)
	style := getWindowStyle(hwnd)
	role, interactive := ClassifyWin32Class(cls, realCls, style)
	isFocused := col.focusH != 0 && hwnd == col.focusH

	name := strings.TrimSpace(getWindowTextFast(hwnd))
	val := ""
	if role == "edit" || role == "combobox" {
		if style&esPassword == 0 {
			val = strings.TrimSpace(sendGetTextBounded(hwnd))
			if val == "" {
				val = name
			}
		} else {
			// Never expose password field text in UI tree snapshots.
			name = ""
			val = ""
		}
	}

	if col.inter && !interactive && !isFocused {
		return 1
	}

	col.nodes = append(col.nodes, SanitizeNode(protocol.UITreeNode{
		ID:      formatHWND(hwnd),
		Role:    role,
		Name:    name,
		Value:   val,
		X:       int(rc.Left),
		Y:       int(rc.Top),
		Width:   w,
		Height:  h,
		Enabled: isWindowEnabled(hwnd),
		Focused: isFocused,
		Depth:   depth,
	}))
	if len(col.nodes) >= col.maxNodes {
		return 0
	}
	return 1
}

func inspectTreeOS(ctx context.Context, opts TreeOptions) ([]protocol.UITreeNode, error) {
	wins, err := listWindowsOS(ctx)
	if err != nil {
		return nil, err
	}
	var targets []protocol.UIWindowInfo
	if opts.WindowID != "" || opts.WindowQuery != "" {
		targets = FilterWindows(wins, opts.WindowID, opts.WindowQuery)
		if len(targets) == 0 {
			return nil, fmt.Errorf("%w: id=%q query=%q", ErrWindowNotFound, opts.WindowID, opts.WindowQuery)
		}
		// Scope to best matching window when a filter was explicitly requested.
		targets = targets[:1]
	} else {
		// Prioritize the foreground window first so active controls fit inside MaxNodes.
		for _, w := range wins {
			if w.Focused {
				targets = append(targets, w)
			}
		}
		for _, w := range wins {
			if !w.Focused {
				targets = append(targets, w)
			}
		}
	}

	nodes := make([]protocol.UITreeNode, 0, min(opts.MaxNodes, 64))
	for _, w := range targets {
		if len(nodes) >= opts.MaxNodes {
			break
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		numID, ok := NormalizeWindowID(w.ID)
		if !ok || numID == 0 {
			continue
		}
		rootHWND := uintptr(numID)
		nodes = append(nodes, SanitizeNode(protocol.UITreeNode{
			ID:      w.ID,
			Role:    "window",
			Name:    w.Title,
			Value:   w.App,
			X:       w.X,
			Y:       w.Y,
			Width:   w.Width,
			Height:  w.Height,
			Enabled: isWindowEnabled(rootHWND),
			Focused: w.Focused,
			Depth:   0,
		}))
		if opts.MaxDepth < 1 || w.Minimized || len(nodes) >= opts.MaxNodes {
			continue
		}

		col := &childWindowCollector{
			ctx:      ctx,
			rootHWND: rootHWND,
			maxDepth: opts.MaxDepth,
			maxNodes: opts.MaxNodes - len(nodes),
			inter:    opts.InteractiveOnly,
			focusH:   focusedChildHWND(rootHWND),
		}
		enumMu.Lock()
		slot := enumNextID
		enumNextID++
		if enumNextID == 0 {
			enumNextID = 1
		}
		childEnumMap[slot] = col
		enumMu.Unlock()

		_, _, _ = procEnumChildWindows.Call(rootHWND, childEnumCB, slot)

		enumMu.Lock()
		delete(childEnumMap, slot)
		enumMu.Unlock()

		if len(col.nodes) == 0 && (len(targets) == 1 || w.Focused) {
			// Modern WPF/WinUI/Electron/Chromium apps expose no Win32 child HWNDs;
			// fall back to UI Automation descendant inspection for the focused/targeted window.
			col.nodes = inspectWindowsUIAFallback(ctx, w.ID, opts, opts.MaxNodes-len(nodes))
		}
		nodes = append(nodes, col.nodes...)
	}
	return nodes, nil
}

func cursorPositionOS() (int, int, bool) {
	if ensureInteractiveDesktop() != nil {
		return 0, 0, false
	}
	var pt winPoint
	r, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	if r == 0 {
		return 0, 0, false
	}
	return int(pt.X), int(pt.Y), true
}

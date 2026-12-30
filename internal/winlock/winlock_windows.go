//go:build windows

package winlock

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/lxn/win"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const (
	desktopReadObjects = 0x0001
	uoiName            = 2
	seeMaskNoCloseProc = 0x00000040
	swHide             = 0
	errorAccessDenied  = windows.ERROR_ACCESS_DENIED
	mapVKToVSC         = 0
	esSystemRequired   = 0x00000001
	esDisplayRequired  = 0x00000002
	wtsSessionInfoEx   = 25
)

var (
	dpapiEntropy = []byte("DeskPeer.WinLock.v1")

	user32                       = syscall.NewLazyDLL("user32.dll")
	kernel32                     = syscall.NewLazyDLL("kernel32.dll")
	shell32                      = syscall.NewLazyDLL("shell32.dll")
	wtsapi32                     = syscall.NewLazyDLL("wtsapi32.dll")
	userenv                      = syscall.NewLazyDLL("userenv.dll")
	procOpenInputDesktop         = user32.NewProc("OpenInputDesktop")
	procGetThreadDesktop         = user32.NewProc("GetThreadDesktop")
	procSetThreadDesktop         = user32.NewProc("SetThreadDesktop")
	procCloseDesktop             = user32.NewProc("CloseDesktop")
	procGetUserObjInfoW          = user32.NewProc("GetUserObjectInformationW")
	procSendInput                = user32.NewProc("SendInput")
	procMapVirtualKeyW           = user32.NewProc("MapVirtualKeyW")
	procVkKeyScanW               = user32.NewProc("VkKeyScanW")
	procGetKeyState              = user32.NewProc("GetKeyState")
	procSetThreadExecutionState  = kernel32.NewProc("SetThreadExecutionState")
	procShellExecuteExW          = shell32.NewProc("ShellExecuteExW")
	procWTSQueryUserToken        = wtsapi32.NewProc("WTSQueryUserToken")
	procWTSQuerySessionInfoW     = wtsapi32.NewProc("WTSQuerySessionInformationW")
	procWTSFreeMemory            = wtsapi32.NewProc("WTSFreeMemory")
	procWTSDisconnectSession     = wtsapi32.NewProc("WTSDisconnectSession")
	procGetUserProfileDirectoryW = userenv.NewProc("GetUserProfileDirectoryW")
)

type wtsInfoExLevel1W struct {
	SessionId               uint32
	SessionState            uint32
	SessionFlags            int32
	WinStationName          [33]uint16
	UserName                [21]uint16
	DomainName              [17]uint16
	_                       [2]byte
	LogonTime               int64
	ConnectTime             int64
	DisconnectTime          int64
	LastInputTime           int64
	CurrentTime             int64
	IncomingBytes           uint32
	OutgoingBytes           uint32
	IncomingFrames          uint32
	OutgoingFrames          uint32
	IncomingCompressedBytes uint32
	OutgoingCompressedBytes uint32
}

type wtsInfoExW struct {
	Level uint32
	Data  wtsInfoExLevel1W
}

type shellExecuteInfoW struct {
	CbSize         uint32
	FMask          uint32
	Hwnd           uintptr
	LpVerb         *uint16
	LpFile         *uint16
	LpParameters   *uint16
	LpDirectory    *uint16
	NShow          int32
	HInstApp       uintptr
	LpIDList       uintptr
	LpClass        *uint16
	HkeyClass      uintptr
	DwHotKey       uint32
	HIconOrMonitor uintptr
	HProcess       windows.Handle
}

func Supported() bool { return true }

func CurrentUserSIDString() string {
	tu, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil || tu == nil || tu.User.Sid == nil {
		return ""
	}
	return tu.User.Sid.String()
}

var (
	isRunningAsSystemOnce   sync.Once
	isRunningAsSystemCached bool
)

func IsRunningAsSystem() bool {
	isRunningAsSystemOnce.Do(func() {
		sysSID, err := windows.CreateWellKnownSid(windows.WinLocalSystemSid)
		if err != nil {
			return
		}
		tu, err := windows.GetCurrentProcessToken().GetTokenUser()
		if err != nil || tu == nil || tu.User.Sid == nil {
			return
		}
		isRunningAsSystemCached = tu.User.Sid.Equals(sysSID)
	})
	return isRunningAsSystemCached
}

// ActiveConsoleUserHomeDir resolves the active console user's profile directory
// after verifying that the active console user matches DeskPeerService's SCM
// owner SID (when running as LocalSystem).
func ActiveConsoleUserHomeDir() (string, error) {
	userToken, err := openVerifiedThreadOrConsoleUserToken()
	if err != nil {
		return "", err
	}
	defer userToken.Close()

	buf := make([]uint16, 260)
	size := uint32(len(buf))
	ok, _, err := procGetUserProfileDirectoryW.Call(
		uintptr(userToken),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&size)),
	)
	if ok == 0 {
		if errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) && size > uint32(len(buf)) {
			buf = make([]uint16, size)
			ok, _, err = procGetUserProfileDirectoryW.Call(
				uintptr(userToken),
				uintptr(unsafe.Pointer(&buf[0])),
				uintptr(unsafe.Pointer(&size)),
			)
		}
		if ok == 0 {
			return "", fmt.Errorf("GetUserProfileDirectoryW: %w", err)
		}
	}
	home := strings.TrimSpace(windows.UTF16ToString(buf))
	if home == "" {
		return "", errors.New("empty user profile directory")
	}
	return home, nil
}

func applyLockedFileDACL(path string) error {
	sddl := buildLockedFileSDDL(CurrentUserSIDString())
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return fmt.Errorf("parse locked file SDDL: %w", err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return fmt.Errorf("extract locked file DACL: %w", err)
	}
	if err := windows.SetNamedSecurityInfo(
		path,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil,
		nil,
		dacl,
		nil,
	); err != nil {
		return fmt.Errorf("apply locked file DACL: %w", err)
	}
	return nil
}

func SaveCredential(path, secret string) error {
	if err := ValidateCredential(secret); err != nil {
		return err
	}
	if strings.TrimSpace(path) == "" {
		return errors.New("credential path is required")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create credential directory: %w", err)
	}

	plain := []byte(secret)
	defer clear(plain)
	entropy := windows.DataBlob{Size: uint32(len(dpapiEntropy)), Data: &dpapiEntropy[0]}
	in := windows.DataBlob{Size: uint32(len(plain)), Data: &plain[0]}
	var out windows.DataBlob
	flags := uint32(windows.CRYPTPROTECT_UI_FORBIDDEN | windows.CRYPTPROTECT_LOCAL_MACHINE)
	if err := windows.CryptProtectData(&in, nil, &entropy, 0, nil, flags, &out); err != nil {
		return fmt.Errorf("encrypt Windows unlock credential: %w", err)
	}
	defer func() { _, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data))) }()
	if out.Data == nil || out.Size == 0 {
		return errors.New("encrypt Windows unlock credential returned empty data")
	}
	cipher := append([]byte(nil), unsafe.Slice(out.Data, int(out.Size))...)

	tmp, err := os.CreateTemp(dir, ".unlock-cred-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp credential file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := applyLockedFileDACL(tmpName); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("protect temp credential file: %w", err)
	}
	if _, err := tmp.Write(cipher); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("save unlock credential: %w", err)
	}
	if err := applyLockedFileDACL(path); err != nil {
		return fmt.Errorf("protect unlock credential file: %w", err)
	}
	return nil
}

func LoadCredential(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", errors.New("credential path is required")
	}
	cipher, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if len(cipher) == 0 {
		return "", errors.New("unlock credential file is empty")
	}
	entropy := windows.DataBlob{Size: uint32(len(dpapiEntropy)), Data: &dpapiEntropy[0]}
	in := windows.DataBlob{Size: uint32(len(cipher)), Data: &cipher[0]}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, &entropy, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return "", fmt.Errorf("decrypt Windows unlock credential: %w", err)
	}
	defer func() { _, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data))) }()
	if out.Data == nil || out.Size == 0 {
		return "", errors.New("decrypted unlock credential is empty")
	}
	plain := append([]byte(nil), unsafe.Slice(out.Data, int(out.Size))...)
	secret := string(plain)
	clear(plain)
	return secret, nil
}

func DeleteCredential(path string) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func HasCredential(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Size() > 0
}

func desktopHandleName(hDesk uintptr) (string, error) {
	var buf [128]uint16
	var needed uint32
	ok, _, err := procGetUserObjInfoW.Call(
		hDesk,
		uoiName,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)*2),
		uintptr(unsafe.Pointer(&needed)),
	)
	if ok == 0 {
		return "", fmt.Errorf("GetUserObjectInformationW: %w", err)
	}
	return windows.UTF16ToString(buf[:]), nil
}

func ActiveInputDesktopName() (string, error) {
	hDesk, _, callErr := procOpenInputDesktop.Call(0, 0, uintptr(desktopReadObjects))
	if hDesk == 0 {
		if errno, ok := callErr.(syscall.Errno); ok && errno == errorAccessDenied {
			return "", ErrSecureDesktopDenied
		}
		return "", fmt.Errorf("OpenInputDesktop: %w", callErr)
	}
	defer procCloseDesktop.Call(hDesk)

	return desktopHandleName(hDesk)
}

// IsConsoleSessionLocked queries WTSSessionInfoEx for sessionID so both
// Session 0 services and Session 1 agents can reliably tell whether the active
// interactive console session is locked across Windows 10 and Windows 11.
func IsConsoleSessionLocked(sessionID uint32) (locked bool, known bool) {
	if sessionID == 0 || sessionID == 0xFFFFFFFF {
		return false, false
	}
	var info *wtsInfoExW
	var bytesReturned uint32
	ok, _, _ := procWTSQuerySessionInfoW.Call(
		0, // WTS_CURRENT_SERVER_HANDLE
		uintptr(sessionID),
		wtsSessionInfoEx,
		uintptr(unsafe.Pointer(&info)),
		uintptr(unsafe.Pointer(&bytesReturned)),
	)
	if ok == 0 || info == nil {
		return false, false
	}
	defer procWTSFreeMemory.Call(uintptr(unsafe.Pointer(info)))
	if uintptr(bytesReturned) < unsafe.Sizeof(wtsInfoExW{}) {
		return false, false
	}
	if info.Level != 1 || info.Data.SessionId != sessionID {
		return false, false
	}
	var major, minor uint32 = 10, 0
	if ver := windows.RtlGetVersion(); ver != nil {
		major, minor = ver.MajorVersion, ver.MinorVersion
	}
	return wtsSessionFlagsLocked(major, minor, info.Data.SessionState, info.Data.SessionFlags)
}

// DisconnectConsoleSession disconnects the given console session straight to
// the Winlogon lock screen without logging out or closing user apps.
func DisconnectConsoleSession(sessionID uint32) error {
	if sessionID == 0 || sessionID == 0xFFFFFFFF {
		return errors.New("no active console session to disconnect")
	}
	ok, _, callErr := procWTSDisconnectSession.Call(0, uintptr(sessionID), 0)
	if ok == 0 {
		return fmt.Errorf("WTSDisconnectSession(session %d): %w", sessionID, callErr)
	}
	return nil
}

func IsActiveConsoleLocked() bool {
	locked, known := IsConsoleSessionLocked(windows.WTSGetActiveConsoleSessionId())
	return known && locked
}

func IsSessionLocked() bool {
	name, err := ActiveInputDesktopName()
	if errors.Is(err, ErrSecureDesktopDenied) {
		return true
	}
	if err == nil && strings.EqualFold(name, "Winlogon") {
		return true
	}
	if locked, known := IsConsoleSessionLocked(windows.WTSGetActiveConsoleSessionId()); known {
		return locked
	}
	return false
}

func IsCADRequired() bool {
	return isCADRequiredOnSystem()
}

func isCADRequiredOnSystem() bool {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	val, _, err := key.GetIntegerValue("DisableCAD")
	if err != nil {
		return false
	}
	return requiresCADForUnlock(uint32(val), true)
}

func UnlockLockScreen(secret string) error {
	return UnlockLockScreenWithLog(secret, nil)
}

type winUnlockOps struct {
	origDesk uintptr
	hDesk    uintptr
	deskName string
	attached bool
}

// Close detaches the locked OS thread back to its original desktop before
// closing o.hDesk so CloseDesktop does not fail with ERROR_BUSY (170).
// If CloseDesktop still returns 0 (e.g. SetThreadDesktop(origDesk) failed),
// it returns the unclosed handle so the caller can close it after the locked
// OS thread terminates.
func (o *winUnlockOps) Close() uintptr {
	if o.hDesk == 0 {
		return 0
	}
	if o.origDesk != 0 && o.origDesk != o.hDesk {
		_, _, _ = procSetThreadDesktop.Call(o.origDesk)
	}
	h := o.hDesk
	o.hDesk = 0
	if ok, _, _ := procCloseDesktop.Call(h); ok == 0 {
		return h
	}
	return 0
}

func (o *winUnlockOps) AttachActiveDesktop(force bool) (string, bool, error) {
	if o.origDesk == 0 {
		orig, _, _ := procGetThreadDesktop.Call(uintptr(windows.GetCurrentThreadId()))
		o.origDesk = orig
	}
	var newDesk uintptr
	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		hDesk, _, callErr := procOpenInputDesktop.Call(0, 0, uintptr(windows.MAXIMUM_ALLOWED))
		if hDesk != 0 {
			newDesk = hDesk
			break
		}
		if errno, ok := callErr.(syscall.Errno); ok && errno == errorAccessDenied {
			return "", false, ErrSecureDesktopDenied
		}
		lastErr = callErr
		time.Sleep(60 * time.Millisecond)
	}
	if newDesk == 0 {
		return "", false, fmt.Errorf("OpenInputDesktop: %w", lastErr)
	}

	name, _ := desktopHandleName(newDesk)
	if !force && o.hDesk != 0 && name != "" && strings.EqualFold(name, o.deskName) {
		_, _, _ = procCloseDesktop.Call(newDesk)
		return o.deskName, false, nil
	}

	if ok, _, err := procSetThreadDesktop.Call(newDesk); ok == 0 {
		_, _, _ = procCloseDesktop.Call(newDesk)
		if errno, ok := err.(syscall.Errno); ok && errno == errorAccessDenied {
			return "", false, ErrSecureDesktopDenied
		}
		return "", false, fmt.Errorf("SetThreadDesktop(%s): %w", name, err)
	}
	if o.hDesk != 0 {
		_, _, _ = procCloseDesktop.Call(o.hDesk)
	}
	prev := o.deskName
	o.hDesk = newDesk
	o.deskName = name
	o.attached = true
	switched := prev != "" && !strings.EqualFold(prev, name)
	return name, switched, nil
}

func (o *winUnlockOps) IsSessionLocked() bool {
	return IsSessionLocked()
}

func (o *winUnlockOps) ActiveDesktopName() string {
	name, _ := ActiveInputDesktopName()
	return name
}

func (o *winUnlockOps) WakeDisplay() {
	wakeDisplayForUnlock()
}

func (o *winUnlockOps) SendSAS() (bool, error) {
	return SendSASViaService()
}

func (o *winUnlockOps) SendVK(vk uint16) error {
	return sendVK(vk)
}

func (o *winUnlockOps) ClearInputBox() error {
	return sendClearInputBox()
}

func (o *winUnlockOps) IsCapsLockActive() bool {
	return isCapsLockActive()
}

func (o *winUnlockOps) SendCredentialRune(r rune, capsLockOn bool) error {
	return sendCredentialRune(r, capsLockOn)
}

func (o *winUnlockOps) Sleep(d time.Duration) {
	time.Sleep(d)
}

func (o *winUnlockOps) Now() time.Time {
	return time.Now()
}

func (o *winUnlockOps) QueryLogonProvider() unlockProviderState {
	return queryLogonProvider()
}

func (o *winUnlockOps) SetLogonProvider(userSID, providerGUID string) error {
	return setLogonProvider(userSID, providerGUID)
}

func (o *winUnlockOps) RestoreLogonProvider(userSID, originalUserTile, originalLastLoggedOn string) error {
	return restoreLogonProvider(userSID, originalUserTile, originalLastLoggedOn)
}

func UnlockLockScreenWithLog(secret string, logf func(msg string, args ...any)) error {
	if err := ValidateCredential(secret); err != nil {
		return err
	}
	logStep := func(msg string, args ...any) {
		if logf != nil {
			logf(msg, args...)
		}
	}
	cadRequired := isCADRequiredOnSystem()
	logStep("unlock starting", "cad_required", cadRequired, "secret_len", len([]rune(secret)))

	// Run Winlogon desktop attachment on a dedicated goroutine so that once
	// SetThreadDesktop modifies the OS thread's desktop, we keep the thread
	// locked on exit and Go terminates it instead of returning a Winlogon-bound
	// thread to the shared goroutine pool. Before exiting, ops.Close switches
	// back to the original desktop so CloseDesktop does not leak with ERROR_BUSY.
	resCh := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		ops := &winUnlockOps{}
		defer func() {
			if unclosed := ops.Close(); unclosed != 0 {
				go closeDeferredDesktop(unclosed)
			}
			if !ops.attached {
				runtime.UnlockOSThread()
			}
		}()

		resCh <- runUnlockFlow(secret, cadRequired, ops, defaultUnlockTimings(), logStep)
	}()
	return <-resCh
}

func closeDeferredDesktop(hDesk uintptr) {
	for attempt := 0; attempt < 10; attempt++ {
		if ok, _, _ := procCloseDesktop.Call(hDesk); ok != 0 {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func isCapsLockActive() bool {
	state, _, _ := procGetKeyState.Call(uintptr(win.VK_CAPITAL))
	return (state & 1) != 0
}

func wakeDisplayForUnlock() {
	_, _, _ = procSetThreadExecutionState.Call(esDisplayRequired | esSystemRequired)
	var move win.MOUSE_INPUT
	move.Type = win.INPUT_MOUSE
	move.Mi.Dx = 4
	move.Mi.Dy = 0
	move.Mi.DwFlags = win.MOUSEEVENTF_MOVE
	_, _, _ = procSendInput.Call(1, uintptr(unsafe.Pointer(&move)), unsafe.Sizeof(move))
	time.Sleep(30 * time.Millisecond)
	move.Mi.Dx = -4
	_, _, _ = procSendInput.Call(1, uintptr(unsafe.Pointer(&move)), unsafe.Sizeof(move))
	time.Sleep(250 * time.Millisecond)
}

func wrapSendInputError(op string, err error) error {
	if errno, ok := err.(syscall.Errno); ok && (errno == errorAccessDenied || errno == 0) {
		return fmt.Errorf("SendInput %s: %w (%w)", op, err, errInputDesktopStale)
	}
	return fmt.Errorf("SendInput %s: %w", op, err)
}

func scanCodeForVK(vk uint16) uint16 {
	sc, _, _ := procMapVirtualKeyW.Call(uintptr(vk), mapVKToVSC)
	return uint16(sc)
}

func sendVKEvent(vk uint16, up bool) error {
	var ev win.KEYBD_INPUT
	ev.Type = win.INPUT_KEYBOARD
	ev.Ki.WVk = vk
	ev.Ki.WScan = scanCodeForVK(vk)
	if up {
		ev.Ki.DwFlags = win.KEYEVENTF_KEYUP
	}
	if sent, _, err := procSendInput.Call(1, uintptr(unsafe.Pointer(&ev)), unsafe.Sizeof(ev)); sent == 0 {
		if up {
			return wrapSendInputError("keyup", err)
		}
		return wrapSendInputError("keydown", err)
	}
	return nil
}

func sendVK(vk uint16) error {
	if err := sendVKEvent(vk, false); err != nil {
		return err
	}
	time.Sleep(25 * time.Millisecond)
	return sendVKEvent(vk, true)
}

func sendClearInputBox() error {
	// Ctrl+A followed by BackSpace clears any stray character without affecting
	// an empty PIN/password field.
	if err := sendVKEvent(win.VK_CONTROL, false); err != nil {
		return err
	}
	time.Sleep(20 * time.Millisecond)
	aErr := sendVK('A')
	time.Sleep(20 * time.Millisecond)
	upErr := sendVKEvent(win.VK_CONTROL, true)
	if aErr != nil {
		return aErr
	}
	if upErr != nil {
		return upErr
	}
	time.Sleep(40 * time.Millisecond)
	return sendVK(win.VK_BACK)
}

func sendCredentialRune(r rune, capsLockOn bool) error {
	// 1. Direct canonical VK + hardware scan code for ASCII digits and Latin
	//    letters (independent of LocalSystem thread keyboard layout / IME, and
	//    compensated for Caps Lock state).
	if vk, needShift, ok := asciiDirectVK(r, capsLockOn); ok {
		if needShift {
			if err := sendVKEvent(win.VK_SHIFT, false); err != nil {
				return err
			}
			time.Sleep(15 * time.Millisecond)
		}
		err := sendVK(vk)
		if needShift {
			time.Sleep(15 * time.Millisecond)
			_ = sendVKEvent(win.VK_SHIFT, true)
		}
		return err
	}
	// 2. ASCII punctuation via VkKeyScanW + hardware scan code.
	if r >= 0x20 && r <= 0x7E {
		raw, _, _ := procVkKeyScanW.Call(uintptr(uint16(r)))
		mapped := int16(raw)
		if mapped != -1 {
			vk := uint16(mapped & 0xFF)
			shiftState := uint8((mapped >> 8) & 0xFF)
			if vk != 0 && (shiftState == 0 || shiftState == 1) {
				needShift := shiftState == 1
				if needShift {
					if err := sendVKEvent(win.VK_SHIFT, false); err != nil {
						return err
					}
					time.Sleep(15 * time.Millisecond)
				}
				err := sendVK(vk)
				if needShift {
					time.Sleep(15 * time.Millisecond)
					_ = sendVKEvent(win.VK_SHIFT, true)
				}
				return err
			}
		}
	}
	// 3. Fallback for non-ASCII / symbols not directly mapped on current layout.
	units := utf16.Encode([]rune{r})
	defer clear(units)
	for _, code := range units {
		if err := sendUnicodeUnit(code); err != nil {
			return err
		}
	}
	return nil
}

func sendUnicodeUnit(code uint16) error {
	var down win.KEYBD_INPUT
	down.Type = win.INPUT_KEYBOARD
	down.Ki.WScan = code
	down.Ki.DwFlags = win.KEYEVENTF_UNICODE
	if sent, _, err := procSendInput.Call(1, uintptr(unsafe.Pointer(&down)), unsafe.Sizeof(down)); sent == 0 {
		return wrapSendInputError("unicode down", err)
	}
	var up win.KEYBD_INPUT
	up.Type = win.INPUT_KEYBOARD
	up.Ki.WScan = code
	up.Ki.DwFlags = win.KEYEVENTF_UNICODE | win.KEYEVENTF_KEYUP
	if sent, _, err := procSendInput.Call(1, uintptr(unsafe.Pointer(&up)), unsafe.Sizeof(up)); sent == 0 {
		return wrapSendInputError("unicode up", err)
	}
	return nil
}

func QueryServiceStatus() ServiceStatus {
	handle, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return ServiceUnknown
	}
	m := &mgr.Mgr{Handle: handle}
	defer m.Disconnect()

	sHandle, err := windows.OpenService(m.Handle, windows.StringToUTF16Ptr(ServiceName), windows.SERVICE_QUERY_STATUS)
	if err != nil {
		if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
			return ServiceNotInstalled
		}
		return ServiceUnknown
	}
	service := &mgr.Service{Name: ServiceName, Handle: sHandle}
	defer service.Close()

	st, err := service.Query()
	if err != nil {
		return ServiceUnknown
	}
	switch st.State {
	case svc.Running:
		return ServiceRunning
	case svc.StartPending, svc.ContinuePending:
		return ServiceStarting
	default:
		return ServiceStopped
	}
}

func IsServiceRunning() bool {
	return QueryServiceStatus() == ServiceRunning
}

func QueryServiceBinaryConfig() (ServiceBinaryConfig, error) {
	handle, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return ServiceBinaryConfig{}, err
	}
	m := &mgr.Mgr{Handle: handle}
	defer m.Disconnect()

	sHandle, err := windows.OpenService(m.Handle, windows.StringToUTF16Ptr(ServiceName), windows.SERVICE_QUERY_CONFIG)
	if err != nil {
		return ServiceBinaryConfig{}, err
	}
	service := &mgr.Service{Name: ServiceName, Handle: sHandle}
	defer service.Close()

	cfg, err := service.Config()
	if err != nil {
		return ServiceBinaryConfig{}, err
	}
	return ParseServiceBinaryPath(cfg.BinaryPathName), nil
}

func InstallServiceElevated(serviceExe, agentExe, configPath, ownerSID string) error {
	params := fmt.Sprintf(`install --agent "%s" --config "%s"`, agentExe, configPath)
	if strings.TrimSpace(ownerSID) != "" {
		params += fmt.Sprintf(` --owner-sid "%s"`, strings.TrimSpace(ownerSID))
	}
	return runElevatedCommand(serviceExe, params)
}

func UninstallServiceElevated(serviceExe string) error {
	return runElevatedCommand(serviceExe, "uninstall")
}

// StopService attempts to stop DeskPeerService directly without elevation (for
// example when DeskPeer itself is already elevated or SCM grants access).
func StopService() error {
	handle, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return err
	}
	m := &mgr.Mgr{Handle: handle}
	defer m.Disconnect()

	sHandle, err := windows.OpenService(
		m.Handle,
		windows.StringToUTF16Ptr(ServiceName),
		windows.SERVICE_STOP|windows.SERVICE_QUERY_STATUS,
	)
	if err != nil {
		if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
			return nil
		}
		return err
	}
	service := &mgr.Service{Name: ServiceName, Handle: sHandle}
	defer service.Close()

	st, qErr := service.Query()
	if qErr == nil && st.State == svc.Stopped {
		return nil
	}
	if _, ctlErr := service.Control(svc.Stop); ctlErr != nil && !errors.Is(ctlErr, windows.ERROR_SERVICE_NOT_ACTIVE) {
		return ctlErr
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		cur, err := service.Query()
		if err == nil && cur.State == svc.Stopped {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return errors.New("timed out waiting for DeskPeer service to stop")
}

// StopServiceElevated stops DeskPeerService using UAC elevation without
// uninstalling the service.
func StopServiceElevated(serviceExe string) error {
	return runElevatedCommand(serviceExe, "stop")
}

func InstallVDDElevated(serviceExe, _ string) error {
	// Always let the elevated deskpeer-service binary resolve its own sibling
	// vdd\ directory rather than forwarding an untrusted command-line path.
	return runElevatedCommand(serviceExe, "vdd-install")
}

func UninstallVDDElevated(serviceExe string) error {
	return runElevatedCommand(serviceExe, "vdd-uninstall")
}

func runElevatedCommand(exePath, params string) error {
	verbPtr, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	filePtr, err := windows.UTF16PtrFromString(exePath)
	if err != nil {
		return err
	}
	paramPtr, err := windows.UTF16PtrFromString(params)
	if err != nil {
		return err
	}
	dirPtr, _ := windows.UTF16PtrFromString(filepath.Dir(exePath))
	sei := shellExecuteInfoW{
		CbSize:       uint32(unsafe.Sizeof(shellExecuteInfoW{})),
		FMask:        seeMaskNoCloseProc,
		LpVerb:       verbPtr,
		LpFile:       filePtr,
		LpParameters: paramPtr,
		LpDirectory:  dirPtr,
		NShow:        swHide,
	}
	ok, _, callErr := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&sei)))
	if ok == 0 {
		return fmt.Errorf("UAC elevation failed: %w", callErr)
	}
	if sei.HProcess == 0 {
		return nil
	}
	defer windows.CloseHandle(sei.HProcess)
	event, err := windows.WaitForSingleObject(sei.HProcess, 30*1000)
	if err != nil {
		return err
	}
	if event != windows.WAIT_OBJECT_0 {
		return errors.New("elevated service command timed out")
	}
	var code uint32
	if err := windows.GetExitCodeProcess(sei.HProcess, &code); err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("service command exited with status %d", code)
	}
	return nil
}

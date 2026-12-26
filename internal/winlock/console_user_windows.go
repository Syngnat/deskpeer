//go:build windows

package winlock

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	advapi32Console             = windows.NewLazySystemDLL("advapi32.dll")
	procImpersonateLoggedOnUser = advapi32Console.NewProc("ImpersonateLoggedOnUser")

	serviceOwnerSIDMu     sync.Mutex
	serviceOwnerSIDCached bool
	serviceOwnerSIDValue  string
)

// ServiceOwnerSID returns the trusted --owner-sid registered in the Windows
// Service Control Manager for DeskPeerService (cached after the first
// successful SCM query). Returns "" if unset or not installed.
func ServiceOwnerSID() string {
	sid, _ := serviceOwnerSIDStrict()
	return sid
}

func serviceOwnerSIDStrict() (string, error) {
	serviceOwnerSIDMu.Lock()
	if serviceOwnerSIDCached {
		val := serviceOwnerSIDValue
		serviceOwnerSIDMu.Unlock()
		return val, nil
	}
	serviceOwnerSIDMu.Unlock()

	cfg, err := QueryServiceBinaryConfig()
	if err != nil {
		if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
			return "", nil
		}
		return "", err
	}
	val := strings.TrimSpace(cfg.OwnerSID)
	serviceOwnerSIDMu.Lock()
	serviceOwnerSIDValue = val
	serviceOwnerSIDCached = true
	serviceOwnerSIDMu.Unlock()
	return val, nil
}

// VerifyActiveConsoleUserSID enforces that when running as LocalSystem, the
// active console user SID matches DeskPeerService's SCM-registered OwnerSID.
func VerifyActiveConsoleUserSID(consoleSID string) error {
	if !IsRunningAsSystem() {
		return nil
	}
	ownerSID, err := serviceOwnerSIDStrict()
	if err != nil {
		return fmt.Errorf("query DeskPeerService owner SID: %w", err)
	}
	return VerifyConsoleUserMatchesOwner(ownerSID, consoleSID)
}

func queryVerifiedConsoleUserToken() (windows.Token, error) {
	sessionID := windows.WTSGetActiveConsoleSessionId()
	if sessionID == 0 || sessionID == 0xFFFFFFFF {
		return 0, errors.New("no active Windows console user session")
	}
	var userToken windows.Token
	r1, _, callErr := procWTSQueryUserToken.Call(uintptr(sessionID), uintptr(unsafe.Pointer(&userToken)))
	if r1 == 0 {
		return 0, fmt.Errorf("WTSQueryUserToken: %w", callErr)
	}
	if IsRunningAsSystem() {
		var consoleSID string
		if tu, err := userToken.GetTokenUser(); err == nil && tu != nil && tu.User.Sid != nil {
			consoleSID = tu.User.Sid.String()
		}
		if err := VerifyActiveConsoleUserSID(consoleSID); err != nil {
			_ = userToken.Close()
			return 0, err
		}
	}
	return userToken, nil
}

// openVerifiedThreadOrConsoleUserToken returns a queryable Windows token for
// the verified active console user. If the current OS thread is already
// impersonating (e.g. nested call inside WithActiveConsoleUserFS), it inspects
// the existing thread token via OpenThreadToken(openAsSelf=true) instead of
// calling WTSQueryUserToken (which requires SE_TCB_NAME on the effective token
// and fails with ERROR_PRIVILEGE_NOT_HELD while impersonating).
func openVerifiedThreadOrConsoleUserToken() (windows.Token, error) {
	var threadToken windows.Token
	if err := windows.OpenThreadToken(windows.CurrentThread(), windows.TOKEN_QUERY|windows.TOKEN_DUPLICATE, true, &threadToken); err == nil {
		if IsRunningAsSystem() {
			var consoleSID string
			if tu, uErr := threadToken.GetTokenUser(); uErr == nil && tu != nil && tu.User.Sid != nil {
				consoleSID = tu.User.Sid.String()
			}
			if vErr := VerifyActiveConsoleUserSID(consoleSID); vErr != nil {
				_ = threadToken.Close()
				return 0, vErr
			}
		}
		return threadToken, nil
	}
	return queryVerifiedConsoleUserToken()
}

// ActiveConsoleUserEnvVar returns the expanded value of envName from the active
// interactive console user's environment block, after verifying the console
// user matches DeskPeerService's SCM owner SID.
func ActiveConsoleUserEnvVar(envName string) (string, error) {
	needle := strings.TrimSpace(envName)
	if needle == "" {
		return "", nil
	}
	userToken, err := openVerifiedThreadOrConsoleUserToken()
	if err != nil {
		return "", err
	}
	defer userToken.Close()

	env, err := userToken.Environ(false)
	if err != nil {
		return "", fmt.Errorf("create console user environment: %w", err)
	}
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok && strings.EqualFold(k, needle) {
			return v, nil
		}
	}
	return "", nil
}

// ActiveConsoleUserPath returns the expanded PATH value from the active
// interactive console user's environment block (including HKCU\Environment\Path),
// after verifying the console user matches DeskPeerService's SCM owner SID.
func ActiveConsoleUserPath() (string, error) {
	return ActiveConsoleUserEnvVar("PATH")
}

// isReparseTagNameSurrogate implements the Win32 IsReparseTagNameSurrogate
// macro (bit 29 = 0x20000000). True for symlinks (0xA000000C), mount points /
// NTFS junctions (0xA0000003), and WSL/LX symlinks (0xA000001D); false for
// non-redirection filesystem filter tags such as OneDrive Cloud Files
// (IO_REPARSE_TAG_CLOUD_* = 0x9000xxxx), Deduplication, and WOF.
func isReparseTagNameSurrogate(tag uint32) bool {
	return tag&0x20000000 != 0
}

// IsReparsePoint reports whether path exists and carries a Windows name-
// surrogate reparse point (symlink, NTFS junction/mount point, or LX symlink).
// Non-surrogate reparse points such as OneDrive Files On-Demand cloud folders
// are permitted.
func IsReparsePoint(path string) bool {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return false
	}
	ptr, err := windows.UTF16PtrFromString(trimmed)
	if err != nil {
		return true
	}
	attrs, err := windows.GetFileAttributes(ptr)
	if err != nil {
		return false
	}
	if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 {
		return false
	}
	var findData windows.Win32finddata
	handle, err := windows.FindFirstFile(ptr, &findData)
	if err != nil {
		// Fail closed if the reparse tag cannot be inspected.
		return true
	}
	_ = windows.FindClose(handle)
	return isReparseTagNameSurrogate(findData.Reserved0)
}

// RejectReparsePointPath fails closed if targetPath, its parent directory
// (e.g. %APPDATA%\DeskPeer), or that directory's parent is a symlink or NTFS
// junction reparse point.
func RejectReparsePointPath(targetPath string) error {
	for _, cand := range reparseCheckTargets(targetPath) {
		if IsReparsePoint(cand) {
			return fmt.Errorf("%w: %s", ErrReparsePointPath, cand)
		}
	}
	return nil
}

// WithActiveConsoleUserFS runs fn while the current OS thread impersonates the
// verified active Windows console user whenever the process is running as
// NT AUTHORITY\SYSTEM. Nested invocations on the same OS thread detect the
// active thread token and run fn directly without prematurely reverting.
// On non-System processes it invokes fn directly.
func WithActiveConsoleUserFS(fn func() error) error {
	if fn == nil {
		return nil
	}
	if !IsRunningAsSystem() {
		return fn()
	}
	runtime.LockOSThread()
	var existing windows.Token
	if err := windows.OpenThreadToken(windows.CurrentThread(), windows.TOKEN_QUERY, true, &existing); err == nil {
		_ = existing.Close()
		defer runtime.UnlockOSThread()
		return fn()
	}
	token, err := queryVerifiedConsoleUserToken()
	if err != nil {
		runtime.UnlockOSThread()
		return err
	}
	defer token.Close()

	if r1, _, callErr := procImpersonateLoggedOnUser.Call(uintptr(token)); r1 == 0 {
		runtime.UnlockOSThread()
		return fmt.Errorf("ImpersonateLoggedOnUser: %w", callErr)
	}
	defer func() {
		if rErr := windows.RevertToSelf(); rErr != nil {
			// Leave the OS thread locked so Go destroys it instead of returning
			// an impersonated thread to the goroutine pool.
			return
		}
		runtime.UnlockOSThread()
	}()
	return fn()
}

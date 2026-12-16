//go:build windows

package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"syngnat.top/deskpeer/internal/autostart"
	"syngnat.top/deskpeer/internal/winlock"
)

const (
	pipeAccessDuplex          = 0x00000003
	pipeFlagOverlapped        = 0x40000000
	pipeFlagFirstPipeInstance = 0x00080000
	pipeTypeByte              = 0x00000000
	pipeReadModeByte          = 0x00000000
	pipeWait                  = 0x00000000
)

var (
	svcKernel32       = windows.NewLazySystemDLL("kernel32.dll")
	svcSASDLL         = syscall.NewLazyDLL("sas.dll")
	svcWtsapi32       = windows.NewLazySystemDLL("wtsapi32.dll")
	procCancelIoEx    = svcKernel32.NewProc("CancelIoEx")
	procDisconnectNP  = svcKernel32.NewProc("DisconnectNamedPipe")
	procFlushFileBufs = svcKernel32.NewProc("FlushFileBuffers")
	procSvcSendSAS    = svcSASDLL.NewProc("SendSAS")
	procSvcWTSQuery   = svcWtsapi32.NewProc("WTSQueryUserToken")
)

func runServiceControlPipeServer(ctx context.Context, cfg serviceConfig, logger *slog.Logger) {
	if logger == nil {
		logger = slog.Default()
	}
	sd, err := windows.SecurityDescriptorFromString(winlock.ServiceControlPipeSDDL)
	if err != nil {
		logger.Error("build control pipe security descriptor failed", "err", err)
		return
	}
	sa := windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: sd,
	}
	pipeNamePtr, err := windows.UTF16PtrFromString(winlock.ServiceControlPipeName)
	if err != nil {
		logger.Error("encode control pipe name failed", "err", err)
		return
	}
	stopEvent, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		logger.Error("create control pipe stop event failed", "err", err)
		return
	}
	defer windows.CloseHandle(stopEvent)
	go func() {
		<-ctx.Done()
		_ = windows.SetEvent(stopEvent)
	}()

	first := true
	for ctx.Err() == nil {
		openMode := uint32(pipeAccessDuplex | pipeFlagOverlapped)
		if first {
			openMode |= pipeFlagFirstPipeInstance
		}
		pipeHandle, createErr := windows.CreateNamedPipe(
			pipeNamePtr,
			openMode,
			pipeTypeByte|pipeReadModeByte|pipeWait,
			4,
			1024,
			1024,
			2000,
			&sa,
		)
		if createErr != nil {
			logger.Warn("create service control pipe failed", "err", createErr)
			select {
			case <-ctx.Done():
				return
			case <-time.After(1 * time.Second):
				continue
			}
		}
		first = false

		connectEvent, evErr := windows.CreateEvent(nil, 1, 0, nil)
		if evErr != nil {
			_ = windows.CloseHandle(pipeHandle)
			return
		}
		var ov windows.Overlapped
		ov.HEvent = connectEvent
		connErr := windows.ConnectNamedPipe(pipeHandle, &ov)
		connected := false
		switch {
		case connErr == nil || errors.Is(connErr, windows.ERROR_PIPE_CONNECTED):
			connected = true
		case errors.Is(connErr, windows.ERROR_IO_PENDING):
			handles := []windows.Handle{stopEvent, connectEvent}
			waitRes, _ := windows.WaitForMultipleObjects(handles, false, windows.INFINITE)
			if waitRes == windows.WAIT_OBJECT_0+1 {
				var transferred uint32
				if getErr := windows.GetOverlappedResult(pipeHandle, &ov, &transferred, false); getErr == nil {
					connected = true
				}
			} else {
				_, _, _ = procCancelIoEx.Call(uintptr(pipeHandle), uintptr(unsafe.Pointer(&ov)))
			}
		default:
			logger.Warn("ConnectNamedPipe failed", "err", connErr)
		}
		_ = windows.CloseHandle(connectEvent)

		if !connected || ctx.Err() != nil {
			_ = windows.CloseHandle(pipeHandle)
			continue
		}
		go handleServiceControlClient(pipeHandle, cfg, logger)
	}
}

func handleServiceControlClient(pipeHandle windows.Handle, cfg serviceConfig, logger *slog.Logger) {
	defer func() {
		_, _, _ = procFlushFileBufs.Call(uintptr(pipeHandle))
		_, _, _ = procDisconnectNP.Call(uintptr(pipeHandle))
		_ = windows.CloseHandle(pipeHandle)
	}()

	line, err := readPipeLine(pipeHandle, 2*time.Second)
	if err != nil {
		writePipeResponse(pipeHandle, winlock.ServiceControlResponse{OK: false, Error: err.Error()})
		return
	}
	req, err := winlock.ParseServiceControlRequest(line)
	if err != nil {
		writePipeResponse(pipeHandle, winlock.ServiceControlResponse{OK: false, Error: err.Error()})
		return
	}
	switch req.Action {
	case winlock.ServiceActionSendSAS:
		detail, sasErr := executeSession0SendSAS(logger)
		if sasErr != nil {
			writePipeResponse(pipeHandle, winlock.ServiceControlResponse{OK: false, Error: sasErr.Error()})
			return
		}
		writePipeResponse(pipeHandle, winlock.ServiceControlResponse{OK: true, Detail: detail})
	case winlock.ServiceActionLockSession:
		detail, lockErr := executeSession0LockConsole(cfg, logger)
		if lockErr != nil {
			writePipeResponse(pipeHandle, winlock.ServiceControlResponse{OK: false, Error: lockErr.Error()})
			return
		}
		writePipeResponse(pipeHandle, winlock.ServiceControlResponse{OK: true, Detail: detail})
	default:
		writePipeResponse(pipeHandle, winlock.ServiceControlResponse{OK: false, Error: "unsupported action"})
	}
}

func readPipeLine(h windows.Handle, timeout time.Duration) ([]byte, error) {
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(ev)

	buf := make([]byte, 512)
	var ov windows.Overlapped
	ov.HEvent = ev
	var n uint32
	readErr := windows.ReadFile(h, buf, &n, &ov)
	if errors.Is(readErr, windows.ERROR_IO_PENDING) {
		res, _ := windows.WaitForSingleObject(ev, uint32(timeout/time.Millisecond))
		if res != windows.WAIT_OBJECT_0 {
			_, _, _ = procCancelIoEx.Call(uintptr(h), uintptr(unsafe.Pointer(&ov)))
			return nil, errors.New("service control pipe read timed out")
		}
		readErr = windows.GetOverlappedResult(h, &ov, &n, false)
	}
	if readErr != nil && !errors.Is(readErr, windows.ERROR_MORE_DATA) && n == 0 {
		return nil, readErr
	}
	scanner := bufio.NewScanner(strings.NewReader(string(buf[:n])))
	if !scanner.Scan() {
		return nil, errors.New("empty service control request")
	}
	return []byte(scanner.Text()), nil
}

func writePipeResponse(h windows.Handle, resp winlock.ServiceControlResponse) {
	data := winlock.EncodeServiceControlResponse(resp)
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return
	}
	defer windows.CloseHandle(ev)
	var ov windows.Overlapped
	ov.HEvent = ev
	var written uint32
	writeErr := windows.WriteFile(h, data, &written, &ov)
	if errors.Is(writeErr, windows.ERROR_IO_PENDING) {
		res, _ := windows.WaitForSingleObject(ev, 2000)
		if res == windows.WAIT_OBJECT_0 {
			_ = windows.GetOverlappedResult(h, &ov, &written, false)
		} else {
			_, _, _ = procCancelIoEx.Call(uintptr(h), uintptr(unsafe.Pointer(&ov)))
		}
	}
}

func enableServicePrivileges() {
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &token); err != nil {
		return
	}
	defer token.Close()
	for _, name := range []string{"SeTcbPrivilege", "SeAssignPrimaryTokenPrivilege", "SeIncreaseQuotaPrivilege"} {
		privName, err := windows.UTF16PtrFromString(name)
		if err != nil {
			continue
		}
		var luid windows.LUID
		if err := windows.LookupPrivilegeValue(nil, privName, &luid); err != nil {
			continue
		}
		tp := windows.Tokenprivileges{
			PrivilegeCount: 1,
			Privileges: [1]windows.LUIDAndAttributes{
				{Luid: luid, Attributes: windows.SE_PRIVILEGE_ENABLED},
			},
		}
		_ = windows.AdjustTokenPrivileges(token, false, &tp, 0, nil, nil)
	}
}

func ensureServiceSoftwareSASPolicy() uint32 {
	key, _, err := registry.CreateKey(
		registry.LOCAL_MACHINE,
		`SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System`,
		registry.QUERY_VALUE|registry.SET_VALUE,
	)
	if err != nil {
		return 0
	}
	defer key.Close()
	cur, _, getErr := key.GetIntegerValue("SoftwareSASGeneration")
	val := uint32(cur)
	if getErr != nil || (val&1) == 0 {
		val |= 3
		_ = key.SetDWordValue("SoftwareSASGeneration", val)
	}
	return val
}

func executeSession0SendSAS(logger *slog.Logger) (string, error) {
	enableServicePrivileges()
	sasPolicy := ensureServiceSoftwareSASPolicy()
	if err := svcSASDLL.Load(); err != nil {
		logger.Warn("Session 0 SendSAS load sas.dll failed", "err", err)
		return "", fmt.Errorf("load sas.dll: %w", err)
	}
	if err := procSvcSendSAS.Find(); err != nil {
		logger.Warn("Session 0 SendSAS proc lookup failed", "err", err)
		return "", fmt.Errorf("find SendSAS: %w", err)
	}
	sid := windows.WTSGetActiveConsoleSessionId()
	// Invoke SendSAS(FALSE) directly inside Session 0 SCM service process.
	_, _, _ = procSvcSendSAS.Call(0)
	logger.Info("Session 0 SendSAS(FALSE) dispatched", "console_session", sid, "software_sas_policy", sasPolicy)
	return fmt.Sprintf("session0_sas_sent(console=%d,policy=%d)", sid, sasPolicy), nil
}

func waitConsoleSessionLocked(sessionID uint32, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if locked, known := winlock.IsConsoleSessionLocked(sessionID); known && locked {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func launchSession0UserLockHelper(primary windows.Token, environment *uint16, exePath, cmdLine string) error {
	appName, err := windows.UTF16PtrFromString(exePath)
	if err != nil {
		return err
	}
	cmdLinePtr, err := windows.UTF16PtrFromString(cmdLine)
	if err != nil {
		return err
	}
	desktop, err := windows.UTF16PtrFromString(`winsta0\default`)
	if err != nil {
		return err
	}
	startup := windows.StartupInfo{
		Cb:      uint32(unsafe.Sizeof(windows.StartupInfo{})),
		Desktop: desktop,
	}
	var proc windows.ProcessInformation
	flags := uint32(windows.CREATE_NO_WINDOW | windows.CREATE_UNICODE_ENVIRONMENT)
	if err := windows.CreateProcessAsUser(primary, appName, cmdLinePtr, nil, nil, false, flags, environment, nil, &startup, &proc); err != nil {
		return err
	}
	_ = windows.CloseHandle(proc.Thread)
	defer windows.CloseHandle(proc.Process)
	ev, waitErr := windows.WaitForSingleObject(proc.Process, 3000)
	if waitErr != nil {
		return waitErr
	}
	if ev != windows.WAIT_OBJECT_0 {
		return errors.New("lock helper timed out")
	}
	var code uint32
	if err := windows.GetExitCodeProcess(proc.Process, &code); err == nil && code != 0 {
		return fmt.Errorf("lock helper exited %d", code)
	}
	return nil
}

func executeSession0LockConsole(cfg serviceConfig, logger *slog.Logger) (string, error) {
	enableServicePrivileges()
	sessionID := windows.WTSGetActiveConsoleSessionId()
	if sessionID == 0 || sessionID == 0xFFFFFFFF {
		return "no_active_console", nil
	}
	if locked, known := winlock.IsConsoleSessionLocked(sessionID); known && locked {
		return "already_locked", nil
	}

	var errs []string
	var userToken windows.Token
	ok, _, callErr := procSvcWTSQuery.Call(uintptr(sessionID), uintptr(unsafe.Pointer(&userToken)))
	if ok != 0 && userToken != 0 {
		defer userToken.Close()
		var primary windows.Token
		if dupErr := windows.DuplicateTokenEx(userToken, windows.TOKEN_ALL_ACCESS, nil, windows.SecurityImpersonation, windows.TokenPrimary, &primary); dupErr == nil {
			defer primary.Close()
			var env *uint16
			if envErr := windows.CreateEnvironmentBlock(&env, primary, false); envErr == nil {
				defer windows.DestroyEnvironmentBlock(env)
				agentExe := strings.TrimSpace(cfg.AgentPath)
				if agentExe != "" {
					if _, statErr := os.Stat(agentExe); statErr == nil {
						if err := launchSession0UserLockHelper(primary, env, agentExe, autostart.BuildSubcommand(agentExe, "lock-screen")); err != nil {
							errs = append(errs, fmt.Sprintf("agent-helper: %v", err))
						} else if waitConsoleSessionLocked(sessionID, 1500*time.Millisecond) {
							logger.Info("Session 0 locked console via deskpeer-agent lock-screen", "session", sessionID)
							return "agent_lock_screen", nil
						} else {
							errs = append(errs, "agent-helper exited 0 but session stayed unlocked")
						}
					}
				}
				sysDir, err := windows.GetSystemDirectory()
				if err != nil || sysDir == "" {
					sysDir = `C:\Windows\System32`
				}
				rundll := filepath.Join(sysDir, "rundll32.exe")
				if err := launchSession0UserLockHelper(primary, env, rundll, `"`+rundll+`" user32.dll,LockWorkStation`); err != nil {
					errs = append(errs, fmt.Sprintf("rundll32: %v", err))
				} else if waitConsoleSessionLocked(sessionID, 1500*time.Millisecond) {
					logger.Info("Session 0 locked console via rundll32 LockWorkStation", "session", sessionID)
					return "rundll32_lock", nil
				} else {
					errs = append(errs, "rundll32 exited 0 but session stayed unlocked")
				}
			} else {
				errs = append(errs, fmt.Sprintf("CreateEnvironmentBlock: %v", envErr))
			}
		} else {
			errs = append(errs, fmt.Sprintf("DuplicateTokenEx: %v", dupErr))
		}
	} else {
		errs = append(errs, fmt.Sprintf("WTSQueryUserToken: %v", callErr))
	}

	// Strategy 3: WTSDisconnectSession disconnects the console session straight
	// to the Winlogon lock screen without logging out or closing apps — works
	// reliably even on hardened Windows 10 LTSC / corporate GPO machines.
	if err := winlock.DisconnectConsoleSession(sessionID); err != nil {
		errs = append(errs, fmt.Sprintf("WTSDisconnectSession: %v", err))
		msg := strings.Join(errs, "; ")
		logger.Warn("Session 0 lock console failed", "session", sessionID, "err", msg)
		return "", errors.New(msg)
	}
	if waitConsoleSessionLocked(sessionID, 1500*time.Millisecond) {
		logger.Info("Session 0 locked console via WTSDisconnectSession", "session", sessionID, "prior_errors", strings.Join(errs, "; "))
		return "wts_disconnect", nil
	}
	logger.Info("Session 0 invoked WTSDisconnectSession", "session", sessionID, "prior_errors", strings.Join(errs, "; "))
	return "wts_disconnect_sent", nil
}

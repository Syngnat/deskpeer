//go:build windows

package terminal

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/winlock"
)

// UserToken aliases windows.Token on Windows so callers can pass a primary
// user token directly via Options.Token (e.g. from WTSQueryUserToken).
type UserToken = windows.Token

const procThreadAttributePseudoConsole = 0x00020016

var (
	kernel32DLL                           = windows.NewLazySystemDLL("kernel32.dll")
	advapi32DLL                           = windows.NewLazySystemDLL("advapi32.dll")
	procCreatePseudoConsole               = kernel32DLL.NewProc("CreatePseudoConsole")
	procResizePseudoConsole               = kernel32DLL.NewProc("ResizePseudoConsole")
	procClosePseudoConsole                = kernel32DLL.NewProc("ClosePseudoConsole")
	procInitializeProcThreadAttributeList = kernel32DLL.NewProc("InitializeProcThreadAttributeList")
	procUpdateProcThreadAttribute         = kernel32DLL.NewProc("UpdateProcThreadAttribute")
	procDeleteProcThreadAttributeList     = kernel32DLL.NewProc("DeleteProcThreadAttributeList")
	procImpersonateLoggedOnUser           = advapi32DLL.NewProc("ImpersonateLoggedOnUser")
)

// StartWithToken launches a Windows ConPTY session under the supplied primary
// user token instead of the current process token (for example, when running
// inside a LocalSystem service and dropping to the active console user).
func StartWithToken(opts Options, token windows.Token) (*Session, error) {
	opts.Token = token
	return Start(opts)
}

func checkConPTYAvailable() error {
	for _, proc := range []*windows.LazyProc{
		procCreatePseudoConsole,
		procResizePseudoConsole,
		procClosePseudoConsole,
		procInitializeProcThreadAttributeList,
		procUpdateProcThreadAttribute,
		procDeleteProcThreadAttributeList,
	} {
		if err := proc.Find(); err != nil {
			return ErrUnsupported
		}
	}
	return nil
}

func packConPTYCoord(cols, rows int) uintptr {
	return uintptr(uint32(uint16(cols)) | (uint32(uint16(rows)) << 16))
}

func Start(opts Options) (*Session, error) {
	if opts.Token == 0 && winlock.IsRunningAsSystem() {
		return nil, ErrSystemTerminalDenied
	}
	if err := checkConPTYAvailable(); err != nil {
		return nil, err
	}

	target, args, dir, cols, rows, _, err := resolveExecTarget(opts)
	if err != nil {
		return nil, err
	}

	var baseEnv []string
	if opts.Token != 0 {
		baseEnv, err = opts.Token.Environ(false)
		if err != nil {
			return nil, fmt.Errorf("create user environment block: %w", err)
		}
	} else {
		baseEnv = os.Environ()
	}
	envUTF16, mergedEnv := buildWindowsEnvBlock(SanitizeChildEnv(baseEnv), SanitizeChildEnv(opts.Env))

	hpc, ptyInRead, ptyInWrite, ptyOutRead, ptyOutWrite, err := createConPTYAndPipes(cols, rows, opts.Token)
	if err != nil {
		return nil, err
	}

	cleanupOnErr := func() {
		_, _, _ = procClosePseudoConsole.Call(uintptr(hpc))
		if ptyInRead != 0 {
			_ = windows.CloseHandle(ptyInRead)
		}
		if ptyInWrite != 0 {
			_ = windows.CloseHandle(ptyInWrite)
		}
		if ptyOutRead != 0 {
			_ = windows.CloseHandle(ptyOutRead)
		}
		if ptyOutWrite != 0 {
			_ = windows.CloseHandle(ptyOutWrite)
		}
	}

	var attrSize uintptr
	_, _, _ = procInitializeProcThreadAttributeList.Call(0, 1, 0, uintptr(unsafe.Pointer(&attrSize)))
	if attrSize == 0 {
		cleanupOnErr()
		return nil, errors.New("InitializeProcThreadAttributeList returned zero size")
	}
	attrBuf := make([]byte, attrSize)
	r1, _, callErr := procInitializeProcThreadAttributeList.Call(
		uintptr(unsafe.Pointer(&attrBuf[0])),
		1,
		0,
		uintptr(unsafe.Pointer(&attrSize)),
	)
	if r1 == 0 {
		cleanupOnErr()
		return nil, fmt.Errorf("InitializeProcThreadAttributeList: %w", callErr)
	}
	defer func() {
		_, _, _ = procDeleteProcThreadAttributeList.Call(uintptr(unsafe.Pointer(&attrBuf[0])))
		runtime.KeepAlive(attrBuf)
	}()

	r1, _, callErr = procUpdateProcThreadAttribute.Call(
		uintptr(unsafe.Pointer(&attrBuf[0])),
		0,
		procThreadAttributePseudoConsole,
		uintptr(hpc),
		unsafe.Sizeof(hpc),
		0,
		0,
	)
	if r1 == 0 {
		cleanupOnErr()
		return nil, fmt.Errorf("UpdateProcThreadAttribute(PSEUDOCONSOLE): %w", callErr)
	}

	appName := resolveWindowsExecutable(target, mergedEnv, opts.Token == 0)
	var appNamePtr *uint16
	if appName != "" {
		appNamePtr, err = windows.UTF16PtrFromString(appName)
		if err != nil {
			cleanupOnErr()
			return nil, fmt.Errorf("encode executable path: %w", err)
		}
	}

	argv := make([]string, 0, 1+len(args))
	argv = append(argv, target)
	argv = append(argv, args...)
	cmdLinePtr, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(argv))
	if err != nil {
		cleanupOnErr()
		return nil, fmt.Errorf("encode command line: %w", err)
	}

	var dirPtr *uint16
	if dir == "" && opts.Token != 0 {
		for _, kv := range mergedEnv {
			if k, v, ok := strings.Cut(kv, "="); ok && strings.EqualFold(k, "USERPROFILE") && strings.TrimSpace(v) != "" {
				dir = strings.TrimSpace(v)
				break
			}
		}
	}
	if dir != "" {
		dirPtr, err = windows.UTF16PtrFromString(dir)
		if err != nil {
			cleanupOnErr()
			return nil, fmt.Errorf("encode working directory: %w", err)
		}
	}

	var envPtr *uint16
	if len(envUTF16) > 0 {
		envPtr = &envUTF16[0]
	}

	var desktopPtr *uint16
	if opts.Token != 0 {
		desktopPtr, err = windows.UTF16PtrFromString(`winsta0\default`)
		if err != nil {
			cleanupOnErr()
			return nil, fmt.Errorf("encode desktop name: %w", err)
		}
	}

	siEx := buildConPTYStartupInfo(desktopPtr, (*windows.ProcThreadAttributeList)(unsafe.Pointer(&attrBuf[0])))

	var pi windows.ProcessInformation
	creationFlags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_SUSPENDED)
	if opts.Token != 0 {
		err = windows.CreateProcessAsUser(
			opts.Token,
			appNamePtr,
			cmdLinePtr,
			nil,
			nil,
			false,
			creationFlags,
			envPtr,
			dirPtr,
			&siEx.StartupInfo,
			&pi,
		)
	} else {
		err = windows.CreateProcess(
			appNamePtr,
			cmdLinePtr,
			nil,
			nil,
			false,
			creationFlags,
			envPtr,
			dirPtr,
			&siEx.StartupInfo,
			&pi,
		)
	}
	runtime.KeepAlive(attrBuf)
	runtime.KeepAlive(envUTF16)
	runtime.KeepAlive(appNamePtr)
	runtime.KeepAlive(cmdLinePtr)
	runtime.KeepAlive(dirPtr)
	runtime.KeepAlive(desktopPtr)
	if err != nil {
		cleanupOnErr()
		return nil, fmt.Errorf("start %s: %w", target, err)
	}

	// Close the ConPTY-side pipe ends in the parent so closing the pseudo
	// console reliably delivers EOF on ptyOutRead.
	_ = windows.CloseHandle(ptyInRead)
	ptyInRead = 0
	_ = windows.CloseHandle(ptyOutWrite)
	ptyOutWrite = 0

	// Bind the suspended child to a kill-on-close Job Object before resuming
	// so every descendant process is cleaned up when the session closes.
	job := attachConPTYJobObject(pi.Process)
	if _, rerr := windows.ResumeThread(pi.Thread); rerr != nil {
		_ = windows.TerminateProcess(pi.Process, 1)
		if job != 0 {
			_ = windows.CloseHandle(job)
		}
		_ = windows.CloseHandle(pi.Thread)
		_ = windows.CloseHandle(pi.Process)
		cleanupOnErr()
		return nil, fmt.Errorf("resume %s: %w", target, rerr)
	}
	_ = windows.CloseHandle(pi.Thread)

	state := &conptyState{
		hpc:  hpc,
		job:  job,
		proc: pi.Process,
	}

	sess := &Session{
		shell:    target,
		reader:   os.NewFile(uintptr(ptyOutRead), "conpty-out"),
		writer:   os.NewFile(uintptr(ptyInWrite), "conpty-in"),
		waitDone: make(chan struct{}),
		resizeFn: state.resize,
	}

	go func() {
		defer close(sess.waitDone)
		_, _ = windows.WaitForSingleObject(pi.Process, windows.INFINITE)
		var code uint32
		if gerr := windows.GetExitCodeProcess(pi.Process, &code); gerr != nil {
			sess.waitErr = gerr
			sess.exitCode = -1
		} else {
			sess.exitCode = int(code)
		}
		state.markExited()
		// Close ConPTY asynchronously so Wait() returns immediately even if the
		// caller never drains stdout, while active readers cleanly receive EOF.
		go state.closePseudoConsole()
	}()

	sess.closeHook = func() {
		state.terminateAndClose()
	}
	return sess, nil
}

// buildConPTYStartupInfo constructs the STARTUPINFOEX used to spawn a shell or
// CLI process attached to a Windows ConPTY. Setting STARTF_USESTDHANDLES while
// leaving StdInput/StdOutput/StdError zeroed prevents NtCreateUserProcess from
// duplicating the parent's redirected non-console standard handles (such as NUL
// stdin or io.Discard stdout from managed-agent) into the ConPTY child, which
// would otherwise cause pwsh/powershell/cmd to read immediate EOF and exit 0
// (microsoft/terminal#11276, ConptyConnection::_LaunchAttachedClient).
func buildConPTYStartupInfo(desktopPtr *uint16, attrList *windows.ProcThreadAttributeList) windows.StartupInfoEx {
	var siEx windows.StartupInfoEx
	siEx.StartupInfo.Cb = uint32(unsafe.Sizeof(siEx))
	siEx.StartupInfo.Flags = windows.STARTF_USESTDHANDLES
	siEx.StartupInfo.Desktop = desktopPtr
	siEx.ProcThreadAttributeList = attrList
	return siEx
}

type conptyState struct {
	mu     sync.Mutex
	hpc    windows.Handle
	job    windows.Handle
	proc   windows.Handle
	exited bool
}

func (c *conptyState) resize(cols, rows int) error {
	cols, rows = protocol.ClampTerminalSize(cols, rows)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.hpc == 0 {
		return os.ErrClosed
	}
	hr, _, _ := procResizePseudoConsole.Call(uintptr(c.hpc), packConPTYCoord(cols, rows))
	if hr != 0 {
		return fmt.Errorf("ResizePseudoConsole failed: HRESULT 0x%08x", uint32(hr))
	}
	return nil
}

func (c *conptyState) markExited() {
	c.mu.Lock()
	c.exited = true
	proc := c.proc
	c.proc = 0
	c.mu.Unlock()
	if proc != 0 {
		_ = windows.CloseHandle(proc)
	}
}

func (c *conptyState) closePseudoConsole() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.hpc == 0 {
		return
	}
	_, _, _ = procClosePseudoConsole.Call(uintptr(c.hpc))
	c.hpc = 0
}

func (c *conptyState) terminateAndClose() {
	c.mu.Lock()
	job := c.job
	c.job = 0
	if job == 0 && !c.exited && c.proc != 0 {
		_ = windows.TerminateProcess(c.proc, 1)
	}
	c.mu.Unlock()

	if job != 0 {
		_ = windows.TerminateJobObject(job, 1)
		_ = windows.CloseHandle(job)
	}
	c.closePseudoConsole()
}

func (s *Session) Resize(cols, rows int) error {
	if s == nil {
		return os.ErrClosed
	}
	s.mu.Lock()
	closed := s.closed
	fn := s.resizeFn
	s.mu.Unlock()
	if closed || fn == nil {
		return os.ErrClosed
	}
	return fn(cols, rows)
}

func attachConPTYJobObject(proc windows.Handle) windows.Handle {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
		BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{
			LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
		},
	}
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		_ = windows.CloseHandle(job)
		return 0
	}
	if err := windows.AssignProcessToJobObject(job, proc); err != nil {
		_ = windows.CloseHandle(job)
		return 0
	}
	return job
}

// createConPTYAndPipes allocates the ConPTY pipes and pseudo console. When a
// non-zero user token is supplied (e.g. dropping from LocalSystem to an active
// console user), both CreatePipe and CreatePseudoConsole run while the locked
// OS thread impersonates token so the pipe DACLs and conhost.exe belong to the
// interactive user rather than NT AUTHORITY\SYSTEM. The thread reverts before
// returning so subsequent CreateProcessAsUser calls keep LocalSystem privileges.
func createConPTYAndPipes(cols, rows int, token windows.Token) (hpc, inR, inW, outR, outW windows.Handle, err error) {
	if token != 0 {
		runtime.LockOSThread()
		impersonated := false
		defer func() {
			if impersonated {
				if rErr := windows.RevertToSelf(); rErr != nil {
					// Leave OS thread locked so Go destroys it instead of
					// returning an impersonated thread to the goroutine pool.
					return
				}
			}
			runtime.UnlockOSThread()
		}()
		if r1, _, callErr := procImpersonateLoggedOnUser.Call(uintptr(token)); r1 == 0 {
			return 0, 0, 0, 0, 0, fmt.Errorf("ImpersonateLoggedOnUser: %w", callErr)
		}
		impersonated = true
	}

	if err := windows.CreatePipe(&inR, &inW, nil, 0); err != nil {
		return 0, 0, 0, 0, 0, fmt.Errorf("create conpty input pipe: %w", err)
	}
	if err := windows.CreatePipe(&outR, &outW, nil, 0); err != nil {
		_ = windows.CloseHandle(inR)
		_ = windows.CloseHandle(inW)
		return 0, 0, 0, 0, 0, fmt.Errorf("create conpty output pipe: %w", err)
	}
	hr, _, _ := procCreatePseudoConsole.Call(
		packConPTYCoord(cols, rows),
		uintptr(inR),
		uintptr(outW),
		0,
		uintptr(unsafe.Pointer(&hpc)),
	)
	if hr != 0 {
		_ = windows.CloseHandle(inR)
		_ = windows.CloseHandle(inW)
		_ = windows.CloseHandle(outR)
		_ = windows.CloseHandle(outW)
		return 0, 0, 0, 0, 0, fmt.Errorf("CreatePseudoConsole failed: HRESULT 0x%08x", uint32(hr))
	}
	return hpc, inR, inW, outR, outW, nil
}

func buildWindowsEnvBlock(base, extra []string) ([]uint16, []string) {
	type entry struct {
		key string
		val string
	}
	byUpper := make(map[string]entry, len(base)+len(extra)+4)
	add := func(kv string) {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			return
		}
		byUpper[strings.ToUpper(k)] = entry{key: k, val: v}
	}
	for _, kv := range SanitizeChildEnv(base) {
		add(kv)
	}
	byUpper["TERM"] = entry{key: "TERM", val: "xterm-256color"}
	if _, ok := byUpper["COLORTERM"]; !ok {
		byUpper["COLORTERM"] = entry{key: "COLORTERM", val: "truecolor"}
	}
	for _, kv := range SanitizeChildEnv(extra) {
		add(kv)
	}

	keys := make([]string, 0, len(byUpper))
	for uk := range byUpper {
		keys = append(keys, uk)
	}
	// Windows Unicode environment blocks are sorted in uppercase ordinal order
	// (e.g. 'B' < '_'), matching RtlCompareUnicodeString case-insensitive order.
	sort.Strings(keys)

	merged := make([]string, 0, len(keys))
	var utf16Buf []uint16
	for _, uk := range keys {
		e := byUpper[uk]
		line := e.key + "=" + e.val
		merged = append(merged, line)
		utf16Buf = append(utf16Buf, utf16.Encode([]rune(line))...)
		utf16Buf = append(utf16Buf, 0)
	}
	if len(utf16Buf) == 0 {
		utf16Buf = []uint16{0, 0}
	} else {
		utf16Buf = append(utf16Buf, 0)
	}
	return utf16Buf, merged
}

func resolveWindowsExecutable(target string, env []string, allowHostLookPath bool) string {
	if filepath.IsAbs(target) {
		return target
	}
	var pathVal, pathExt string
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if strings.EqualFold(k, "PATH") {
			pathVal = v
		} else if strings.EqualFold(k, "PATHEXT") {
			pathExt = v
		}
	}
	exts := []string{""}
	if filepath.Ext(target) == "" {
		rawExts := strings.Split(pathExt, ";")
		if len(rawExts) == 0 || pathExt == "" {
			rawExts = []string{".EXE", ".COM"}
		}
		exts = make([]string, 0, len(rawExts)+1)
		for _, ext := range rawExts {
			ext = strings.TrimSpace(ext)
			if ext == "" {
				continue
			}
			// Only resolve directly executable PE formats for lpApplicationName.
			if strings.EqualFold(ext, ".exe") || strings.EqualFold(ext, ".com") {
				exts = append(exts, ext)
			}
		}
		if len(exts) == 0 {
			exts = []string{".exe", ".com"}
		}
	}
	var resolved string
	probe := func() error {
		for _, dir := range filepath.SplitList(pathVal) {
			dir = strings.Trim(strings.TrimSpace(dir), `"`)
			if dir == "" {
				continue
			}
			for _, ext := range exts {
				cand := filepath.Join(dir, target+ext)
				if info, err := os.Stat(cand); err == nil && !info.IsDir() {
					resolved = cand
					return nil
				}
			}
		}
		return nil
	}
	if !allowHostLookPath && winlock.IsRunningAsSystem() {
		_ = winlock.WithActiveConsoleUserFS(probe)
	} else {
		_ = probe()
	}
	if resolved != "" {
		return resolved
	}
	if allowHostLookPath {
		if found, err := exec.LookPath(target); err == nil && found != "" {
			ext := strings.ToLower(filepath.Ext(found))
			if ext == ".exe" || ext == ".com" {
				return found
			}
		}
	}
	return ""
}

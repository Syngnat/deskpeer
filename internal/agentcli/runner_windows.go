//go:build windows

package agentcli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"syngnat.top/deskpeer/internal/terminal"
	"syngnat.top/deskpeer/internal/winlock"
)

var (
	wtsapi32DLL                           = windows.NewLazySystemDLL("wtsapi32.dll")
	procWTSQueryUserToken                 = wtsapi32DLL.NewProc("WTSQueryUserToken")
	kernel32DLL                           = windows.NewLazySystemDLL("kernel32.dll")
	procInitializeProcThreadAttributeList = kernel32DLL.NewProc("InitializeProcThreadAttributeList")
	procUpdateProcThreadAttribute         = kernel32DLL.NewProc("UpdateProcThreadAttribute")
	procDeleteProcThreadAttributeList     = kernel32DLL.NewProc("DeleteProcThreadAttributeList")

	// windowsProcCreateMu serializes inheritable pipe creation,
	// CreateProcessAsUser, and parent closure of child pipe ends so parallel
	// launches (e.g. concurrent DetectWithPolicy version probes) never leak
	// inheritable handles across sibling child processes.
	windowsProcCreateMu sync.Mutex
)

const (
	createNoWindowFlag                 = 0x08000000
	procThreadAttributeHandleList      = 0x00020002
	jobObjectBasicAccountingInfoClass  = 1
	windowsJobDrainTimeout             = 450 * time.Millisecond
	windowsJobDrainPollInterval        = 15 * time.Millisecond
)

// winJobBasicAccountingInfo matches Win32 JOBOBJECT_BASIC_ACCOUNTING_INFORMATION.
type winJobBasicAccountingInfo struct {
	TotalUserTime             int64
	TotalKernelTime           int64
	ThisPeriodTotalUserTime   int64
	ThisPeriodTotalKernelTime int64
	TotalPageFaultCount       uint32
	TotalProcesses            uint32
	ActiveProcesses           uint32
	TotalTerminatedProcesses  uint32
}

// terminateAndDrainJob ensures all surviving child/grandchild processes inside
// a Windows Job Object (such as codex.exe spawned under an npm node.exe shim)
// are terminated and their OS handles (including Codex thread-writer locks) are
// closed before Wait() returns.
func terminateAndDrainJob(job windows.Handle) {
	if job == 0 {
		return
	}
	defer func() { _ = windows.CloseHandle(job) }()
	_ = windows.TerminateJobObject(job, 1)
	deadline := time.Now().Add(windowsJobDrainTimeout)
	for {
		var info winJobBasicAccountingInfo
		if err := windows.QueryInformationJobObject(
			job,
			jobObjectBasicAccountingInfoClass,
			uintptr(unsafe.Pointer(&info)),
			uint32(unsafe.Sizeof(info)),
			nil,
		); err != nil || info.ActiveProcesses == 0 {
			return
		}
		if time.Now().After(deadline) {
			return
		}
		time.Sleep(windowsJobDrainPollInterval)
	}
}

// AcquireActiveConsoleUserToken obtains a primary token for the currently
// logged-in Windows interactive console user so LocalSystem services NEVER
// spawn Agent CLIs or shells as NT AUTHORITY\SYSTEM. Callers must Close() it.
func AcquireActiveConsoleUserToken() (windows.Token, error) {
	return acquireActiveConsoleUserToken()
}

// acquireActiveConsoleUserToken obtains a primary token for the currently
// logged-in Windows interactive console user so LocalSystem services NEVER
// spawn Agent CLIs as NT AUTHORITY\SYSTEM.
func acquireActiveConsoleUserToken() (windows.Token, error) {
	sessionID := windows.WTSGetActiveConsoleSessionId()
	if sessionID == 0 || sessionID == 0xFFFFFFFF {
		return 0, ErrNoActiveConsoleUser
	}
	var userToken windows.Token
	r1, _, callErr := procWTSQueryUserToken.Call(uintptr(sessionID), uintptr(unsafe.Pointer(&userToken)))
	if r1 == 0 {
		return 0, fmt.Errorf("%w: WTSQueryUserToken(session %d): %v", ErrNoActiveConsoleUser, sessionID, callErr)
	}
	defer userToken.Close()

	if winlock.IsRunningAsSystem() {
		var consoleSID string
		if tu, tuErr := userToken.GetTokenUser(); tuErr == nil && tu != nil && tu.User.Sid != nil {
			consoleSID = tu.User.Sid.String()
		}
		if vErr := winlock.VerifyActiveConsoleUserSID(consoleSID); vErr != nil {
			return 0, vErr
		}
	}

	var primary windows.Token
	if err := windows.DuplicateTokenEx(
		userToken,
		windows.TOKEN_ALL_ACCESS,
		nil,
		windows.SecurityImpersonation,
		windows.TokenPrimary,
		&primary,
	); err != nil {
		return 0, fmt.Errorf("duplicate console user token: %w", err)
	}
	return primary, nil
}

func createKillOnCloseJob() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, fmt.Errorf("create job object: %w", err)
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
		return 0, fmt.Errorf("configure job object: %w", err)
	}
	return job, nil
}

type windowsUserStreamProcess struct {
	mu       sync.Mutex
	proc     windows.Handle
	job      windows.Handle
	stdin    *os.File
	stdout   *os.File
	stderr   *os.File
	waitDone chan struct{}
	exitCode int
	waitErr  error
	termOnce sync.Once
}

func startStreamProcess(absBin string, args []string, cwd string, env []string) (streamProcess, error) {
	return startStreamProcessWithStdin(absBin, args, cwd, env, false)
}

func startStreamProcessWithEnvTransform(
	absBin string,
	args []string,
	cwd string,
	env []string,
	transform func([]string) []string,
) (streamProcess, error) {
	if winlock.IsRunningAsSystem() {
		return startStreamProcessAsConsoleUserWithTransform(absBin, args, cwd, false, transform)
	}
	effectiveEnv := env
	if transform != nil {
		effectiveEnv = transform(effectiveEnv)
	}
	return startStreamProcessCurrentUserWithStdin(absBin, args, cwd, effectiveEnv, false)
}

func startInteractiveStreamProcess(absBin string, args []string, cwd string, env []string) (streamProcess, error) {
	return startStreamProcessWithStdin(absBin, args, cwd, env, true)
}

func startStreamProcessWithStdin(absBin string, args []string, cwd string, env []string, needStdin bool) (streamProcess, error) {
	return startStreamProcessWithStdinAndTransform(absBin, args, cwd, env, needStdin, nil)
}

func startStreamProcessWithStdinAndTransform(
	absBin string,
	args []string,
	cwd string,
	env []string,
	needStdin bool,
	transform func([]string) []string,
) (streamProcess, error) {
	if winlock.IsRunningAsSystem() {
		return startStreamProcessAsConsoleUserWithTransform(absBin, args, cwd, needStdin, transform)
	}
	effectiveEnv := env
	if len(effectiveEnv) == 0 {
		effectiveEnv = enrichedEnv()
	}
	if transform != nil {
		effectiveEnv = transform(effectiveEnv)
	}
	return startStreamProcessCurrentUserWithStdin(absBin, args, cwd, effectiveEnv, needStdin)
}

func startStreamProcessCurrentUser(absBin string, args []string, cwd string, env []string) (streamProcess, error) {
	return startStreamProcessCurrentUserWithStdin(absBin, args, cwd, env, false)
}

func startStreamProcessCurrentUserWithStdin(absBin string, args []string, cwd string, env []string, needStdin bool) (streamProcess, error) {
	effectiveEnv := env
	if len(effectiveEnv) == 0 {
		effectiveEnv = enrichedEnv()
	}
	return spawnWindowsJobProcess(0, absBin, args, cwd, effectiveEnv, needStdin)
}

func startStreamProcessAsConsoleUser(absBin string, args []string, cwd string) (streamProcess, error) {
	return startStreamProcessAsConsoleUserWithStdin(absBin, args, cwd, false)
}

func startStreamProcessAsConsoleUserWithStdin(absBin string, args []string, cwd string, needStdin bool) (streamProcess, error) {
	return startStreamProcessAsConsoleUserWithTransform(absBin, args, cwd, needStdin, nil)
}

func startStreamProcessAsConsoleUserWithTransform(
	absBin string,
	args []string,
	cwd string,
	needStdin bool,
	transform func([]string) []string,
) (streamProcess, error) {
	token, err := acquireActiveConsoleUserToken()
	if err != nil {
		return nil, err
	}
	defer token.Close()

	rawUserEnv, envErr := token.Environ(false)
	if envErr != nil {
		return nil, fmt.Errorf("query console user environment block: %w", envErr)
	}
	mergedEnv, prepErr := prepareConsoleUserProcessEnv(rawUserEnv, candidateSearchDirs(), transform)
	if prepErr != nil {
		return nil, prepErr
	}
	return spawnWindowsJobProcess(token, absBin, args, cwd, mergedEnv, needStdin)
}

func spawnWindowsJobProcess(
	token windows.Token,
	absBin string,
	args []string,
	cwd string,
	env []string,
	needStdin bool,
) (streamProcess, error) {
	resolvedBin := strings.TrimSpace(absBin)
	if resolvedBin == "" {
		return nil, errors.New("executable path is required")
	}
	if !filepath.IsAbs(resolvedBin) {
		if lp, err := exec.LookPath(resolvedBin); err == nil && strings.TrimSpace(lp) != "" {
			resolvedBin = lp
		}
	}

	customEnvUTF16 := buildWindowsMergedEnvUTF16(env, nil)
	var envPtr *uint16
	if len(customEnvUTF16) > 0 {
		envPtr = &customEnvUTF16[0]
	}

	appName, err := windows.UTF16PtrFromString(resolvedBin)
	if err != nil {
		return nil, err
	}
	cmdLineStr := windows.ComposeCommandLine(append([]string{resolvedBin}, args...))
	cmdLine, err := windows.UTF16PtrFromString(cmdLineStr)
	if err != nil {
		return nil, err
	}
	var dirPtr *uint16
	if trimmedCwd := strings.TrimSpace(cwd); trimmedCwd != "" {
		dirPtr, err = windows.UTF16PtrFromString(trimmedCwd)
		if err != nil {
			return nil, err
		}
	}

	job, err := createKillOnCloseJob()
	if err != nil {
		return nil, err
	}

	// Serialize inheritable pipe creation + PROC_THREAD_ATTRIBUTE_HANDLE_LIST +
	// CreateProcess(AsUser) + closing child pipe ends so sibling probes or
	// unrelated handles are never inherited by the child process, and start with
	// CREATE_SUSPENDED so the child enters the Job Object before executing.
	windowsProcCreateMu.Lock()

	sa := &windows.SecurityAttributes{
		Length:        uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		InheritHandle: 1,
	}
	var stdoutR, stdoutW windows.Handle
	if err := windows.CreatePipe(&stdoutR, &stdoutW, sa, 0); err != nil {
		windowsProcCreateMu.Unlock()
		_ = windows.CloseHandle(job)
		return nil, fmt.Errorf("create stdout pipe: %w", err)
	}
	_ = windows.SetHandleInformation(stdoutR, windows.HANDLE_FLAG_INHERIT, 0)

	var stderrR, stderrW windows.Handle
	if err := windows.CreatePipe(&stderrR, &stderrW, sa, 0); err != nil {
		windowsProcCreateMu.Unlock()
		_ = windows.CloseHandle(stdoutR)
		_ = windows.CloseHandle(stdoutW)
		_ = windows.CloseHandle(job)
		return nil, fmt.Errorf("create stderr pipe: %w", err)
	}
	_ = windows.SetHandleInformation(stderrR, windows.HANDLE_FLAG_INHERIT, 0)

	var stdinR, stdinW windows.Handle
	if needStdin {
		if err := windows.CreatePipe(&stdinR, &stdinW, sa, 0); err != nil {
			windowsProcCreateMu.Unlock()
			_ = windows.CloseHandle(stdoutR)
			_ = windows.CloseHandle(stdoutW)
			_ = windows.CloseHandle(stderrR)
			_ = windows.CloseHandle(stderrW)
			_ = windows.CloseHandle(job)
			return nil, fmt.Errorf("create stdin pipe: %w", err)
		}
		_ = windows.SetHandleInformation(stdinW, windows.HANDLE_FLAG_INHERIT, 0)
	} else {
		nulPtr, _ := windows.UTF16PtrFromString("NUL")
		stdinR, err = windows.CreateFile(nulPtr, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, sa, windows.OPEN_EXISTING, 0, 0)
		if err != nil {
			windowsProcCreateMu.Unlock()
			_ = windows.CloseHandle(stdoutR)
			_ = windows.CloseHandle(stdoutW)
			_ = windows.CloseHandle(stderrR)
			_ = windows.CloseHandle(stderrW)
			_ = windows.CloseHandle(job)
			return nil, fmt.Errorf("open NUL stdin: %w", err)
		}
	}

	closeChildEnds := func() {
		_ = windows.CloseHandle(stdinR)
		_ = windows.CloseHandle(stdoutW)
		_ = windows.CloseHandle(stderrW)
	}
	closeParentEnds := func() {
		if stdinW != 0 {
			_ = windows.CloseHandle(stdinW)
		}
		_ = windows.CloseHandle(stdoutR)
		_ = windows.CloseHandle(stderrR)
	}

	var attrSize uintptr
	_, _, _ = procInitializeProcThreadAttributeList.Call(0, 1, 0, uintptr(unsafe.Pointer(&attrSize)))
	if attrSize == 0 {
		closeChildEnds()
		windowsProcCreateMu.Unlock()
		closeParentEnds()
		_ = windows.CloseHandle(job)
		return nil, errors.New("InitializeProcThreadAttributeList returned zero size")
	}
	attrBuf := make([]byte, attrSize)
	if r1, _, callErr := procInitializeProcThreadAttributeList.Call(
		uintptr(unsafe.Pointer(&attrBuf[0])),
		1,
		0,
		uintptr(unsafe.Pointer(&attrSize)),
	); r1 == 0 {
		closeChildEnds()
		windowsProcCreateMu.Unlock()
		closeParentEnds()
		_ = windows.CloseHandle(job)
		return nil, fmt.Errorf("InitializeProcThreadAttributeList: %w", callErr)
	}
	handleList := []windows.Handle{stdinR, stdoutW, stderrW}
	if r1, _, callErr := procUpdateProcThreadAttribute.Call(
		uintptr(unsafe.Pointer(&attrBuf[0])),
		0,
		procThreadAttributeHandleList,
		uintptr(unsafe.Pointer(&handleList[0])),
		uintptr(len(handleList))*unsafe.Sizeof(handleList[0]),
		0,
		0,
	); r1 == 0 {
		_, _, _ = procDeleteProcThreadAttributeList.Call(uintptr(unsafe.Pointer(&attrBuf[0])))
		closeChildEnds()
		windowsProcCreateMu.Unlock()
		closeParentEnds()
		_ = windows.CloseHandle(job)
		return nil, fmt.Errorf("UpdateProcThreadAttribute(HANDLE_LIST): %w", callErr)
	}

	var siEx windows.StartupInfoEx
	siEx.StartupInfo.Cb = uint32(unsafe.Sizeof(siEx))
	siEx.StartupInfo.Flags = windows.STARTF_USESTDHANDLES | windows.STARTF_USESHOWWINDOW
	siEx.StartupInfo.ShowWindow = windows.SW_HIDE
	siEx.StartupInfo.StdInput = stdinR
	siEx.StartupInfo.StdOutput = stdoutW
	siEx.StartupInfo.StdErr = stderrW
	siEx.ProcThreadAttributeList = (*windows.ProcThreadAttributeList)(unsafe.Pointer(&attrBuf[0]))

	var pi windows.ProcessInformation
	flags := uint32(createNoWindowFlag | windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_SUSPENDED | windows.EXTENDED_STARTUPINFO_PRESENT)
	var createErr error
	if token != 0 {
		createErr = windows.CreateProcessAsUser(
			token,
			appName,
			cmdLine,
			nil,
			nil,
			true,
			flags,
			envPtr,
			dirPtr,
			&siEx.StartupInfo,
			&pi,
		)
	} else {
		createErr = windows.CreateProcess(
			appName,
			cmdLine,
			nil,
			nil,
			true,
			flags,
			envPtr,
			dirPtr,
			&siEx.StartupInfo,
			&pi,
		)
	}
	runtime.KeepAlive(handleList)
	runtime.KeepAlive(attrBuf)
	runtime.KeepAlive(customEnvUTF16)
	runtime.KeepAlive(appName)
	runtime.KeepAlive(cmdLine)
	runtime.KeepAlive(dirPtr)
	_, _, _ = procDeleteProcThreadAttributeList.Call(uintptr(unsafe.Pointer(&attrBuf[0])))
	closeChildEnds()
	windowsProcCreateMu.Unlock()

	if createErr != nil {
		_ = windows.CloseHandle(job)
		closeParentEnds()
		if token != 0 {
			return nil, fmt.Errorf("CreateProcessAsUser(%s): %w", filepath.Base(resolvedBin), createErr)
		}
		return nil, fmt.Errorf("start agent process (%s): %w", filepath.Base(resolvedBin), createErr)
	}

	if err := windows.AssignProcessToJobObject(job, pi.Process); err != nil {
		_ = windows.TerminateProcess(pi.Process, 1)
		_ = windows.CloseHandle(pi.Thread)
		_ = windows.CloseHandle(pi.Process)
		_ = windows.CloseHandle(job)
		closeParentEnds()
		return nil, fmt.Errorf("assign process to job object: %w", err)
	}
	if _, err := windows.ResumeThread(pi.Thread); err != nil {
		_ = windows.TerminateJobObject(job, 1)
		_ = windows.CloseHandle(pi.Thread)
		_ = windows.CloseHandle(pi.Process)
		_ = windows.CloseHandle(job)
		closeParentEnds()
		return nil, fmt.Errorf("resume process thread: %w", err)
	}
	_ = windows.CloseHandle(pi.Thread)

	var stdinFile *os.File
	if stdinW != 0 {
		stdinFile = os.NewFile(uintptr(stdinW), "agent-stdin")
	}
	p := &windowsUserStreamProcess{
		proc:     pi.Process,
		job:      job,
		stdin:    stdinFile,
		stdout:   os.NewFile(uintptr(stdoutR), "agent-stdout"),
		stderr:   os.NewFile(uintptr(stderrR), "agent-stderr"),
		waitDone: make(chan struct{}),
	}
	go p.reap()
	return p, nil
}

func (p *windowsUserStreamProcess) reap() {
	defer func() {
		p.mu.Lock()
		proc := p.proc
		p.proc = 0
		job := p.job
		p.job = 0
		p.mu.Unlock()
		if proc != 0 {
			_ = windows.CloseHandle(proc)
		}
		if job != 0 {
			terminateAndDrainJob(job)
		}
		close(p.waitDone)
	}()
	if _, err := windows.WaitForSingleObject(p.proc, windows.INFINITE); err != nil {
		p.exitCode = -1
		p.waitErr = err
		return
	}
	var code uint32
	if err := windows.GetExitCodeProcess(p.proc, &code); err != nil {
		p.exitCode = -1
		p.waitErr = err
		return
	}
	p.exitCode = int(code)
}

func (p *windowsUserStreamProcess) Stdin() io.WriteCloser {
	if p.stdin == nil {
		return nil
	}
	return p.stdin
}
func (p *windowsUserStreamProcess) Stdout() io.ReadCloser { return p.stdout }
func (p *windowsUserStreamProcess) Stderr() io.ReadCloser { return p.stderr }

func (p *windowsUserStreamProcess) Wait() (int, error) {
	<-p.waitDone
	return p.exitCode, p.waitErr
}

func (p *windowsUserStreamProcess) Terminate() {
	p.termOnce.Do(func() {
		if p.stdin != nil {
			_ = p.stdin.Close()
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.job != 0 {
			_ = windows.TerminateJobObject(p.job, 1)
			return
		}
		if p.proc != 0 {
			_ = windows.TerminateProcess(p.proc, 1)
		}
	})
}

func startRestrictedPTY(absBin string, args []string, cwd string, cols, rows int, extraEnv []string) (*terminal.Session, error) {
	opts := terminal.Options{
		Command:              absBin,
		Args:                 args,
		DisableShellFallback: true,
		Dir:                  cwd,
		Cols:                 cols,
		Rows:                 rows,
		Env:                  extraEnv,
	}
	if winlock.IsRunningAsSystem() {
		token, err := acquireActiveConsoleUserToken()
		if err != nil {
			return nil, err
		}
		defer token.Close()
		if userEnv, envErr := token.Environ(false); envErr == nil && len(userEnv) > 0 {
			merged := mergePathIntoEnv(userEnv, candidateSearchDirs())
			opts.Env = extractPathOnlyOverlay(merged)
		} else {
			opts.Env = nil
		}
		return terminal.StartWithToken(opts, token)
	}
	return terminal.Start(opts)
}

func extractPathOnlyOverlay(env []string) []string {
	for _, kv := range env {
		if k, _, ok := strings.Cut(kv, "="); ok && strings.EqualFold(k, "PATH") {
			return []string{kv}
		}
	}
	return nil
}

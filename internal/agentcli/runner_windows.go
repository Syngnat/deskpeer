//go:build windows

package agentcli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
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

func startInteractiveStreamProcess(absBin string, args []string, cwd string, env []string) (streamProcess, error) {
	return startStreamProcessWithStdin(absBin, args, cwd, env, true)
}

func startStreamProcessWithStdin(absBin string, args []string, cwd string, env []string, needStdin bool) (streamProcess, error) {
	if winlock.IsRunningAsSystem() {
		return startStreamProcessAsConsoleUserWithStdin(absBin, args, cwd, needStdin)
	}
	return startStreamProcessCurrentUserWithStdin(absBin, args, cwd, env, needStdin)
}

func startStreamProcessCurrentUser(absBin string, args []string, cwd string, env []string) (streamProcess, error) {
	return startStreamProcessCurrentUserWithStdin(absBin, args, cwd, env, false)
}

func startStreamProcessCurrentUserWithStdin(absBin string, args []string, cwd string, env []string, needStdin bool) (streamProcess, error) {
	cmd := exec.Command(absBin, args...)
	cmd.Dir = cwd
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindowFlag,
	}
	var stdinR, stdinW *os.File
	if needStdin {
		var err error
		stdinR, stdinW, err = os.Pipe()
		if err != nil {
			return nil, fmt.Errorf("create stdin pipe: %w", err)
		}
		cmd.Stdin = stdinR
	}
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		if stdinR != nil {
			_ = stdinR.Close()
			_ = stdinW.Close()
		}
		return nil, fmt.Errorf("create stdout pipe: %w", err)
	}
	stderrR, stderrW, err := os.Pipe()
	if err != nil {
		if stdinR != nil {
			_ = stdinR.Close()
			_ = stdinW.Close()
		}
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		return nil, fmt.Errorf("create stderr pipe: %w", err)
	}
	cmd.Stdout = stdoutW
	cmd.Stderr = stderrW
	job, jobErr := createKillOnCloseJob()
	if err := cmd.Start(); err != nil {
		if stdinR != nil {
			_ = stdinR.Close()
			_ = stdinW.Close()
		}
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		_ = stderrR.Close()
		_ = stderrW.Close()
		if job != 0 {
			_ = windows.CloseHandle(job)
		}
		return nil, fmt.Errorf("start agent process: %w", err)
	}
	if stdinR != nil {
		_ = stdinR.Close()
	}
	_ = stdoutW.Close()
	_ = stderrW.Close()
	if jobErr == nil && job != 0 && cmd.Process != nil {
		if hProc, oErr := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid)); oErr == nil {
			if aErr := windows.AssignProcessToJobObject(job, hProc); aErr != nil {
				_ = windows.CloseHandle(job)
				job = 0
			}
			_ = windows.CloseHandle(hProc)
		} else {
			_ = windows.CloseHandle(job)
			job = 0
		}
	}
	p := &windowsExecStreamProcess{
		cmd:      cmd,
		job:      job,
		stdin:    stdinW,
		stdout:   stdoutR,
		stderr:   stderrR,
		waitDone: make(chan struct{}),
	}
	go p.reap()
	return p, nil
}

type windowsExecStreamProcess struct {
	mu       sync.Mutex
	cmd      *exec.Cmd
	job      windows.Handle
	stdin    io.WriteCloser
	stdout   io.ReadCloser
	stderr   io.ReadCloser
	waitDone chan struct{}
	exitCode int
	waitErr  error
	termOnce sync.Once
}

func (p *windowsExecStreamProcess) reap() {
	defer func() {
		p.mu.Lock()
		job := p.job
		p.job = 0
		p.mu.Unlock()
		if job != 0 {
			terminateAndDrainJob(job)
		}
		close(p.waitDone)
	}()
	err := p.cmd.Wait()
	if err == nil {
		p.exitCode = 0
		return
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		p.exitCode = exitErr.ExitCode()
		return
	}
	p.exitCode = -1
	p.waitErr = err
}

func (p *windowsExecStreamProcess) Stdin() io.WriteCloser { return p.stdin }
func (p *windowsExecStreamProcess) Stdout() io.ReadCloser { return p.stdout }
func (p *windowsExecStreamProcess) Stderr() io.ReadCloser { return p.stderr }

func (p *windowsExecStreamProcess) Wait() (int, error) {
	<-p.waitDone
	return p.exitCode, p.waitErr
}

func (p *windowsExecStreamProcess) Terminate() {
	p.termOnce.Do(func() {
		if p.stdin != nil {
			_ = p.stdin.Close()
		}
		p.mu.Lock()
		if p.job != 0 {
			_ = windows.TerminateJobObject(p.job, 1)
			p.mu.Unlock()
			return
		}
		p.mu.Unlock()
		if p.cmd != nil && p.cmd.Process != nil {
			_ = p.cmd.Process.Kill()
		}
	})
}

func startStreamProcessAsConsoleUser(absBin string, args []string, cwd string) (streamProcess, error) {
	return startStreamProcessAsConsoleUserWithStdin(absBin, args, cwd, false)
}

func startStreamProcessAsConsoleUserWithStdin(absBin string, args []string, cwd string, needStdin bool) (streamProcess, error) {
	token, err := acquireActiveConsoleUserToken()
	if err != nil {
		return nil, err
	}
	defer token.Close()

	// token.Environ(false) internally calls CreateEnvironmentBlock once; only
	// fall back to a raw CreateEnvironmentBlock call if Environ returns an error.
	var fallbackEnvBlock *uint16
	var customEnvUTF16 []uint16
	var envPtr *uint16
	if userEnv, envErr := token.Environ(false); envErr == nil && len(userEnv) > 0 {
		merged := mergePathIntoEnv(terminal.SanitizeChildEnv(userEnv), candidateSearchDirs())
		customEnvUTF16 = buildWindowsMergedEnvUTF16(merged, nil)
		if len(customEnvUTF16) > 0 {
			envPtr = &customEnvUTF16[0]
		}
	} else {
		if err := windows.CreateEnvironmentBlock(&fallbackEnvBlock, token, false); err != nil {
			return nil, fmt.Errorf("create console user environment block: %w", err)
		}
		defer windows.DestroyEnvironmentBlock(fallbackEnvBlock)
		envPtr = fallbackEnvBlock
	}

	appName, err := windows.UTF16PtrFromString(absBin)
	if err != nil {
		return nil, err
	}
	cmdLineStr := windows.ComposeCommandLine(append([]string{absBin}, args...))
	cmdLine, err := windows.UTF16PtrFromString(cmdLineStr)
	if err != nil {
		return nil, err
	}
	dirPtr, err := windows.UTF16PtrFromString(cwd)
	if err != nil {
		return nil, err
	}

	job, err := createKillOnCloseJob()
	if err != nil {
		return nil, err
	}

	// Serialize inheritable pipe creation + PROC_THREAD_ATTRIBUTE_HANDLE_LIST +
	// CreateProcessAsUser + closing child pipe ends so sibling probes or
	// unrelated LocalSystem handles are never inherited by the user child.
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
	createErr := windows.CreateProcessAsUser(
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
		return nil, fmt.Errorf("CreateProcessAsUser(%s): %w", filepath.Base(absBin), createErr)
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

func probeVersionDirect(ctx context.Context, execBin string, execArgs []string) (string, bool) {
	return probeVersionDirectWithDirs(ctx, execBin, execArgs, nil)
}

func probeVersionDirectWithDirs(ctx context.Context, execBin string, execArgs []string, searchDirs []string) (string, bool) {
	out, ok := probeCommandOutputDirectWithDirs(ctx, execBin, execArgs, searchDirs, maxVersionProbeBytes)
	if !ok {
		return out, false
	}
	return cleanVersionLine(out), true
}

func probeCommandOutputDirectWithDirs(ctx context.Context, execBin string, execArgs []string, searchDirs []string, maxBytes int) (string, bool) {
	if maxBytes <= 0 {
		maxBytes = maxVersionProbeBytes
	}
	cmd := exec.CommandContext(ctx, execBin, execArgs...)
	extraDirs := candidateSearchDirs()
	if len(searchDirs) > 0 {
		combined := make([]string, 0, len(searchDirs)+len(extraDirs))
		combined = append(combined, searchDirs...)
		combined = append(combined, extraDirs...)
		extraDirs = combined
	}
	cmd.Env = mergePathIntoEnv(terminal.SanitizeChildEnv(os.Environ()), extraDirs)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindowFlag,
	}
	cmd.WaitDelay = 250 * time.Millisecond
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &limitedBuffer{buf: &outBuf, max: maxBytes}
	cmd.Stderr = &limitedBuffer{buf: &errBuf, max: maxBytes}
	if err := cmd.Run(); err != nil {
		return sanitizeProbeFailure(errBuf.String(), outBuf.String(), ctx.Err(), err), false
	}
	if outBuf.Len() == 0 && errBuf.Len() > 0 {
		return errBuf.String(), true
	}
	return outBuf.String(), true
}

// probeVersionAsConsoleUser executes the --version probe strictly under the
// active interactive console user's token (via CreateProcessAsUser + Job Object)
// so a LocalSystem DeskPeerService NEVER executes user-writable binaries as
// NT AUTHORITY\SYSTEM. If no interactive console user session exists, it
// returns ("", false) without launching anything.
func probeVersionAsConsoleUser(ctx context.Context, execBin string, execArgs []string) (string, bool) {
	out, ok := probeCommandOutputAsConsoleUser(ctx, execBin, execArgs, maxVersionProbeBytes)
	if !ok {
		return out, false
	}
	return cleanVersionLine(out), true
}

func probeCommandOutputAsConsoleUser(ctx context.Context, execBin string, execArgs []string, maxBytes int) (string, bool) {
	if maxBytes <= 0 {
		maxBytes = maxVersionProbeBytes
	}
	cwd := filepath.Dir(execBin)
	proc, err := startStreamProcessAsConsoleUser(execBin, execArgs, cwd)
	if err != nil {
		return sanitizeProbeFailure("", "", ctx.Err(), err), false
	}
	stopWatch := make(chan struct{})
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		select {
		case <-ctx.Done():
			proc.Terminate()
		case <-stopWatch:
		}
	}()

	var outBuf, errBuf bytes.Buffer
	var wg sync.WaitGroup
	if stdout := proc.Stdout(); stdout != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer stdout.Close()
			_, _ = io.Copy(&limitedBuffer{buf: &outBuf, max: maxBytes}, stdout)
		}()
	}
	if stderr := proc.Stderr(); stderr != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer stderr.Close()
			_, _ = io.Copy(&limitedBuffer{buf: &errBuf, max: maxBytes}, stderr)
		}()
	}
	wg.Wait()
	code, waitErr := proc.Wait()
	close(stopWatch)
	<-watchDone
	if ctx.Err() != nil || waitErr != nil || code != 0 {
		runErr := waitErr
		if runErr == nil && code != 0 {
			runErr = fmt.Errorf("exit status %d", code)
		}
		return sanitizeProbeFailure(errBuf.String(), outBuf.String(), ctx.Err(), runErr), false
	}
	if outBuf.Len() == 0 && errBuf.Len() > 0 {
		return errBuf.String(), true
	}
	return outBuf.String(), true
}

func buildWindowsMergedEnvUTF16(base, extra []string) []uint16 {
	entries := make(map[string]string, len(base)+len(extra))
	var order []string
	put := func(kv string) {
		k, _, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			return
		}
		upper := strings.ToUpper(k)
		if _, exists := entries[upper]; !exists {
			order = append(order, upper)
		}
		entries[upper] = kv
	}
	for _, kv := range base {
		put(kv)
	}
	for _, kv := range extra {
		put(kv)
	}
	sort.Strings(order)
	if len(order) == 0 {
		return []uint16{0, 0}
	}
	var out []uint16
	for _, k := range order {
		out = append(out, utf16.Encode([]rune(entries[k]))...)
		out = append(out, 0)
	}
	out = append(out, 0)
	return out
}

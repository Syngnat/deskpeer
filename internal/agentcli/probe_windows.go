//go:build windows

package agentcli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"

	"golang.org/x/sys/windows"

	"syngnat.top/deskpeer/internal/terminal"
)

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
	extraDirs := searchDirs
	if len(extraDirs) == 0 {
		extraDirs = candidateSearchDirs()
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

	var (
		jobMu       sync.Mutex
		attachedJob windows.Handle
	)
	cmd.Cancel = func() error {
		jobMu.Lock()
		j := attachedJob
		jobMu.Unlock()
		if j != 0 {
			_ = windows.TerminateJobObject(j, 1)
		}
		if cmd.Process != nil {
			return cmd.Process.Kill()
		}
		return nil
	}

	job, jobErr := createKillOnCloseJob()
	if err := cmd.Start(); err != nil {
		if job != 0 {
			_ = windows.CloseHandle(job)
		}
		return sanitizeProbeFailure(errBuf.String(), outBuf.String(), ctx.Err(), err), false
	}
	if jobErr == nil && job != 0 && cmd.Process != nil {
		if hProc, oErr := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid)); oErr == nil {
			if aErr := windows.AssignProcessToJobObject(job, hProc); aErr != nil {
				_ = windows.CloseHandle(job)
				job = 0
			} else {
				jobMu.Lock()
				attachedJob = job
				jobMu.Unlock()
				if ctx.Err() != nil {
					_ = windows.TerminateJobObject(job, 1)
				}
			}
			_ = windows.CloseHandle(hProc)
		} else {
			_ = windows.CloseHandle(job)
			job = 0
		}
	}
	err := cmd.Wait()
	jobMu.Lock()
	j := attachedJob
	attachedJob = 0
	jobMu.Unlock()
	if j == 0 {
		j = job
	}
	if j != 0 {
		terminateAndDrainJob(j)
	}
	if err != nil {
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
	stdout := proc.Stdout()
	stderr := proc.Stderr()
	var closeStdoutOnce, closeStderrOnce sync.Once
	closeStdout := func() {
		closeStdoutOnce.Do(func() {
			if stdout != nil {
				_ = stdout.Close()
			}
		})
	}
	closeStderr := func() {
		closeStderrOnce.Do(func() {
			if stderr != nil {
				_ = stderr.Close()
			}
		})
	}

	var wg sync.WaitGroup
	if stdout != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer closeStdout()
			_, _ = io.Copy(&limitedBuffer{buf: &outBuf, max: maxBytes}, stdout)
		}()
	}
	if stderr != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer closeStderr()
			_, _ = io.Copy(&limitedBuffer{buf: &errBuf, max: maxBytes}, stderr)
		}()
	}
	ioDone := make(chan struct{})
	go func() {
		wg.Wait()
		close(ioDone)
	}()

	code, waitErr := proc.Wait()
	close(stopWatch)
	<-watchDone

	drainTimer := time.NewTimer(250 * time.Millisecond)
	select {
	case <-ioDone:
		drainTimer.Stop()
	case <-drainTimer.C:
		closeStdout()
		closeStderr()
		<-ioDone
	}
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

//go:build !windows

package agentcli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"syngnat.top/deskpeer/internal/terminal"
)

const (
	unixInterruptGrace = 400 * time.Millisecond
	unixTerminateGrace = 400 * time.Millisecond
)

type unixStreamProcess struct {
	cmd      *exec.Cmd
	stdout   io.ReadCloser
	stderr   io.ReadCloser
	waitOnce sync.Once
	waitDone chan struct{}
	exited   atomic.Bool
	exitCode int
	waitErr  error
	termOnce sync.Once
}

func startStreamProcess(absBin string, args []string, cwd string, env []string) (streamProcess, error) {
	cmd := exec.Command(absBin, args...)
	cmd.Dir = cwd
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true,
	}
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("create stdout pipe: %w", err)
	}
	stderrR, stderrW, err := os.Pipe()
	if err != nil {
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		return nil, fmt.Errorf("create stderr pipe: %w", err)
	}
	cmd.Stdout = stdoutW
	cmd.Stderr = stderrW
	if err := cmd.Start(); err != nil {
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		_ = stderrR.Close()
		_ = stderrW.Close()
		return nil, fmt.Errorf("start agent process: %w", err)
	}
	_ = stdoutW.Close()
	_ = stderrW.Close()
	p := &unixStreamProcess{
		cmd:      cmd,
		stdout:   stdoutR,
		stderr:   stderrR,
		waitDone: make(chan struct{}),
	}
	go p.reap()
	return p, nil
}

func (p *unixStreamProcess) reap() {
	p.waitOnce.Do(func() {
		defer close(p.waitDone)
		err := p.cmd.Wait()
		p.exited.Store(true)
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
	})
}

func (p *unixStreamProcess) hasExited() bool {
	if p.exited.Load() {
		return true
	}
	select {
	case <-p.waitDone:
		return true
	default:
		return false
	}
}

func (p *unixStreamProcess) Stdout() io.ReadCloser { return p.stdout }
func (p *unixStreamProcess) Stderr() io.ReadCloser { return p.stderr }

func (p *unixStreamProcess) Wait() (int, error) {
	<-p.waitDone
	return p.exitCode, p.waitErr
}

// Terminate cleanly shuts down the entire child process group using
// SIGINT -> 400ms -> SIGTERM -> 400ms -> SIGKILL on -pgid, guarding against
// signaling a reused PID/PGID once the child has already been reaped.
func (p *unixStreamProcess) Terminate() {
	p.termOnce.Do(func() {
		if p.cmd == nil || p.cmd.Process == nil || p.cmd.Process.Pid <= 0 {
			return
		}
		pid := p.cmd.Process.Pid
		signalGroup := func(sig syscall.Signal) bool {
			if p.hasExited() {
				return false
			}
			if pg, err := syscall.Getpgid(pid); err != nil || pg != pid {
				return false
			}
			_ = syscall.Kill(-pid, sig)
			return true
		}
		if !signalGroup(syscall.SIGINT) || waitForExit(p.waitDone, unixInterruptGrace) {
			return
		}
		if !signalGroup(syscall.SIGTERM) || waitForExit(p.waitDone, unixTerminateGrace) {
			return
		}
		if !signalGroup(syscall.SIGKILL) {
			return
		}
		waitForExit(p.waitDone, 500*time.Millisecond)
	})
}

func waitForExit(done <-chan struct{}, timeout time.Duration) bool {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
		return true
	case <-timer.C:
		return false
	}
}

func startRestrictedPTY(absBin string, args []string, cwd string, cols, rows int, extraEnv []string) (*terminal.Session, error) {
	return terminal.Start(terminal.Options{
		Command:              absBin,
		Args:                 args,
		DisableShellFallback: true,
		Dir:                  cwd,
		Cols:                 cols,
		Rows:                 rows,
		Env:                  extraEnv,
	})
}

func probeVersionDirect(ctx context.Context, execBin string, execArgs []string) (string, bool) {
	return probeVersionDirectWithDirs(ctx, execBin, execArgs, nil)
}

func probeVersionDirectWithDirs(ctx context.Context, execBin string, execArgs []string, searchDirs []string) (string, bool) {
	cmd := exec.CommandContext(ctx, execBin, execArgs...)
	extraDirs := candidateSearchDirs()
	if len(searchDirs) > 0 {
		combined := make([]string, 0, len(searchDirs)+len(extraDirs))
		combined = append(combined, searchDirs...)
		combined = append(combined, extraDirs...)
		extraDirs = combined
	}
	cmd.Env = mergePathIntoEnv(terminal.SanitizeChildEnv(os.Environ()), extraDirs)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 250 * time.Millisecond
	cmd.Cancel = func() error {
		if cmd.Process != nil && cmd.Process.Pid > 0 {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return cmd.Process.Kill()
	}
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &limitedBuffer{buf: &outBuf, max: maxVersionProbeBytes}
	cmd.Stderr = &limitedBuffer{buf: &errBuf, max: maxVersionProbeBytes}
	if err := cmd.Run(); err != nil {
		return sanitizeProbeFailure(errBuf.String(), outBuf.String(), ctx.Err(), err), false
	}
	return cleanVersionLine(outBuf.String()), true
}

func probeVersionAsConsoleUser(_ context.Context, _ string, _ []string) (string, bool) {
	return "", false
}

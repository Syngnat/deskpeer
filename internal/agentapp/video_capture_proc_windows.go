//go:build windows

package agentapp

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"syngnat.top/deskpeer/internal/mediaexec"
	"syngnat.top/deskpeer/internal/winlock"
)

type captureProcess interface {
	Stdout() io.ReadCloser
	Wait() error
	Desktop() string
}

type execCaptureProcess struct {
	cmd     *exec.Cmd
	stdout  io.ReadCloser
	desktop string
}

func (p *execCaptureProcess) Stdout() io.ReadCloser { return p.stdout }
func (p *execCaptureProcess) Wait() error           { return p.cmd.Wait() }
func (p *execCaptureProcess) Desktop() string       { return p.desktop }

type winDesktopCaptureProcess struct {
	handle     windows.Handle
	stdout     io.ReadCloser
	desktop    string
	stopCancel func() bool
	stderrDone chan struct{}
	waitOnce   sync.Once
	waitErr    error
}

func (p *winDesktopCaptureProcess) Stdout() io.ReadCloser { return p.stdout }
func (p *winDesktopCaptureProcess) Desktop() string       { return p.desktop }

func (p *winDesktopCaptureProcess) Wait() error {
	p.waitOnce.Do(func() {
		_, err := windows.WaitForSingleObject(p.handle, windows.INFINITE)
		if p.stopCancel != nil {
			p.stopCancel()
		}
		var code uint32
		codeErr := windows.GetExitCodeProcess(p.handle, &code)
		_ = windows.CloseHandle(p.handle)
		if p.stdout != nil {
			_ = p.stdout.Close()
		}
		if p.stderrDone != nil {
			<-p.stderrDone
		}
		if err != nil {
			p.waitErr = err
			return
		}
		if codeErr != nil {
			p.waitErr = codeErr
			return
		}
		if code != 0 {
			p.waitErr = fmt.Errorf("exit status %d", code)
		}
	})
	return p.waitErr
}

func startCaptureProcess(ctx context.Context, ffmpegPath string, args []string, stderr io.Writer) (captureProcess, error) {
	if !winlock.IsRunningAsSystem() {
		return startExecCaptureProcess(ctx, ffmpegPath, args, stderr, "")
	}
	desktop, err := winlock.ActiveInputDesktopName()
	if err != nil || strings.TrimSpace(desktop) == "" {
		desktop = "Default"
	}

	outR, outW, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("create stdout pipe: %w", err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		_ = outR.Close()
		_ = outW.Close()
		return nil, fmt.Errorf("create stderr pipe: %w", err)
	}
	if err := windows.SetHandleInformation(windows.Handle(outW.Fd()), windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT); err != nil {
		_ = outR.Close()
		_ = outW.Close()
		_ = errR.Close()
		_ = errW.Close()
		return nil, err
	}
	if err := windows.SetHandleInformation(windows.Handle(errW.Fd()), windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT); err != nil {
		_ = outR.Close()
		_ = outW.Close()
		_ = errR.Close()
		_ = errW.Close()
		return nil, err
	}

	desktopPtr, err := windows.UTF16PtrFromString(`winsta0\` + desktop)
	if err != nil {
		_ = outR.Close()
		_ = outW.Close()
		_ = errR.Close()
		_ = errW.Close()
		return nil, err
	}
	appPtr, err := windows.UTF16PtrFromString(ffmpegPath)
	if err != nil {
		_ = outR.Close()
		_ = outW.Close()
		_ = errR.Close()
		_ = errW.Close()
		return nil, err
	}
	cmdLinePtr, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(append([]string{ffmpegPath}, args...)))
	if err != nil {
		_ = outR.Close()
		_ = outW.Close()
		_ = errR.Close()
		_ = errW.Close()
		return nil, err
	}

	si := windows.StartupInfo{
		Cb:         uint32(unsafe.Sizeof(windows.StartupInfo{})),
		Desktop:    desktopPtr,
		Flags:      windows.STARTF_USESTDHANDLES | windows.STARTF_USESHOWWINDOW,
		ShowWindow: windows.SW_HIDE,
		StdOutput:  windows.Handle(outW.Fd()),
		StdErr:     windows.Handle(errW.Fd()),
	}
	var pi windows.ProcessInformation
	if err := windows.CreateProcess(appPtr, cmdLinePtr, nil, nil, true, windows.CREATE_NO_WINDOW, nil, nil, &si, &pi); err != nil {
		_ = outR.Close()
		_ = outW.Close()
		_ = errR.Close()
		_ = errW.Close()
		return nil, err
	}
	_ = outW.Close()
	_ = errW.Close()
	_ = windows.CloseHandle(pi.Thread)
	_ = mediaexec.MarkRealtimeProcessID(int(pi.ProcessId))

	stderrDone := make(chan struct{})
	go func() {
		defer close(stderrDone)
		if stderr != nil {
			_, _ = io.Copy(stderr, errR)
		} else {
			_, _ = io.Copy(io.Discard, errR)
		}
		_ = errR.Close()
	}()

	proc := &winDesktopCaptureProcess{
		handle:     pi.Process,
		stdout:     outR,
		desktop:    desktop,
		stderrDone: stderrDone,
	}
	proc.stopCancel = context.AfterFunc(ctx, func() {
		_ = windows.TerminateProcess(pi.Process, 1)
	})
	return proc, nil
}

func startExecCaptureProcess(ctx context.Context, ffmpegPath string, args []string, stderr io.Writer, desktop string) (captureProcess, error) {
	cmd := exec.CommandContext(ctx, ffmpegPath, args...)
	mediaexec.ConfigureProcess(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("open ffmpeg stdout: %w", err)
	}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	_ = mediaexec.MarkRealtimeChild(cmd)
	return &execCaptureProcess{cmd: cmd, stdout: stdout, desktop: desktop}, nil
}

func watchDesktopSwitch(ctx context.Context, currentDesktop string, onChange func()) {
	if currentDesktop == "" || onChange == nil || !winlock.IsRunningAsSystem() {
		return
	}
	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			next, err := winlock.ActiveInputDesktopName()
			if err != nil || strings.TrimSpace(next) == "" {
				continue
			}
			if !strings.EqualFold(next, currentDesktop) {
				onChange()
				return
			}
		}
	}
}

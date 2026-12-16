//go:build !windows

package agentapp

import (
	"context"
	"fmt"
	"io"
	"os/exec"

	"syngnat.top/deskpeer/internal/mediaexec"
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

func startCaptureProcess(ctx context.Context, ffmpegPath string, args []string, stderr io.Writer) (captureProcess, error) {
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
	return &execCaptureProcess{cmd: cmd, stdout: stdout}, nil
}

func watchDesktopSwitch(_ context.Context, _ string, _ func()) {}

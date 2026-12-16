//go:build darwin

package agentapp

import (
	"context"
	"fmt"
	"io"
	"log/slog"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/protocol"
)

func startDarwinLockedCapture(
	ctx context.Context,
	logger *slog.Logger,
	ffmpegPath string,
	codec protocol.VideoCodec,
	encoder, speed string,
	monitor capture.Monitor,
	width, height, fps int,
	relay, fileActive bool,
	scale, maxBitrateKbps, relayNodeMaxKbps int,
	chroma444 bool,
	stderr io.Writer,
) (captureProcess, string, error) {
	freshFPS := lockedDarwinCaptureFPS(fps)
	stream, err := capture.StartLockedDisplayStream(ctx, monitor.ID, width, height, freshFPS)
	if err != nil {
		return nil, "", fmt.Errorf("start locked-screen capture: %w", err)
	}
	// Lock-screen capture outputs YUV420P directly (converted once per fresh
	// frame via Accelerate/vImage), avoiding 8.3 MB BGRA pipe writes and
	// per-frame FFmpeg swscale CPU overhead; disable 4:4:4 on the lock screen.
	args := applyEncoderSpeed(videoRawStdinArgsWithRelayCap(
		"yuv420p",
		stream.Width,
		stream.Height,
		codec,
		encoder,
		width,
		height,
		fps,
		relay,
		fileActive,
		scale,
		maxBitrateKbps,
		relayNodeMaxKbps,
		false,
	), encoder, speed)
	keepaliveInterval := rawPipeKeepaliveInterval(encoder, fps)
	pumpCtx, pumpCancel := context.WithCancel(ctx)
	proc, encErr := startRawPipeEncoder(pumpCtx, ffmpegPath, args, stderr, "cgdisplay", func(stdin io.WriteCloser) error {
		return pumpDarwinFrames(pumpCtx, stream, keepaliveInterval, stdin, true)
	}, func() {
		pumpCancel()
		_ = stream.Close()
	})
	if encErr == nil {
		if logger != nil {
			logger.Info("macOS locked-screen display capture active", "fresh_fps", freshFPS, "encoder_fps", fps, "width", stream.Width, "height", stream.Height)
		}
		return proc, "cgdisplay", nil
	}
	pumpCancel()
	_ = stream.Close()
	return nil, "", encErr
}

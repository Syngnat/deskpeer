//go:build darwin

package agentapp

import (
	"context"
	"image"
	"os"
	"os/exec"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/mediaexec"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/videostream"
)

func TestDarwinVP9CaptureE2E(t *testing.T) {
	if os.Getenv("DESKPEER_VIDEO_E2E") != "1" {
		t.Skip("set DESKPEER_VIDEO_E2E=1 to capture and encode the current screen")
	}
	ffmpeg, err := mediaexec.FindFFmpeg()
	if err != nil {
		t.Skipf("ffmpeg is unavailable: %v", err)
	}
	monitor := capture.Monitor{ID: 0, Bounds: image.Rect(0, 0, 2048, 1152)}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpeg, videoCaptureArgs(protocol.VideoCodecVP9, "libvpx-vp9", monitor, 1280, 720, 30, false, false, 100)...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()
	frame, err := videostream.NewIVFFrameReader(stdout, protocol.VideoCodecVP9)
	if err != nil {
		t.Fatalf("open IVF stream: %v", err)
	}
	payload, err := frame.ReadFrame()
	if err != nil {
		t.Fatalf("read VP9 IVF frame: %v", err)
	}
	if len(payload) == 0 {
		t.Fatal("empty VP9 frame")
	}
	packetizer, err := videostream.NewPacketizer(protocol.VideoCodecVP9, 30)
	if err != nil {
		t.Fatal(err)
	}
	if packets := packetizer.Packetize(payload); len(packets) == 0 {
		t.Fatal("VP9 frame produced no RTP packets")
	}
}

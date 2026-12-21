package agentapp

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/pion/rtp/codecs"

	"syngnat.top/deskpeer/internal/mediaexec"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/videostream"
)

func TestP2PSoftwareEncodersUseShortGOPAtAllBitratesIncludingSteppedDownVP9444(t *testing.T) {
	t.Run("p2p_60fps_stepped_down_and_full_scale", func(t *testing.T) {
		encoders := []struct {
			name      string
			codec     protocol.VideoCodec
			encoder   string
			chroma444 bool
		}{
			{"vp9_444", protocol.VideoCodecVP9, "libvpx-vp9", true},
			{"vp9_420", protocol.VideoCodecVP9, "libvpx-vp9", false},
			{"vp8", protocol.VideoCodecVP8, "libvpx", false},
			{"svtav1", protocol.VideoCodecAV1, "libsvtav1", false},
			{"libaom_av1", protocol.VideoCodecAV1, "libaom-av1", false},
		}
		for _, enc := range encoders {
			for _, scale := range []int{14, 100} {
				pixFmt := "yuv420p"
				if enc.chroma444 {
					pixFmt = "yuv444p"
				}
				args := strings.Join(videoRawStdinArgsWithRelayCap(
					pixFmt, 1920, 1080,
					enc.codec, enc.encoder,
					1920, 1080, 60,
					false, false,
					scale, 0, 0,
					enc.chroma444,
				), " ")
				if !strings.Contains(args, "-g 300 -keyint_min 300") {
					t.Errorf("%s scale=%d (P2P 60fps): expected 5s GOP (-g 300 -keyint_min 300), got: %s", enc.name, scale, args)
				}
			}
		}
	})

	t.Run("p2p_30fps_and_120fps", func(t *testing.T) {
		args30 := strings.Join(videoRawStdinArgsWithRelayCap(
			"yuv444p", 1920, 1080,
			protocol.VideoCodecVP9, "libvpx-vp9",
			1920, 1080, 30,
			false, false,
			14, 0, 0,
			true,
		), " ")
		if !strings.Contains(args30, "-g 150 -keyint_min 150") {
			t.Errorf("vp9_444 P2P 30fps stepped-down: expected -g 150 -keyint_min 150, got: %s", args30)
		}

		args120 := strings.Join(videoRawStdinArgsWithRelayCap(
			"yuv444p", 1920, 1080,
			protocol.VideoCodecVP9, "libvpx-vp9",
			1920, 1080, 120,
			false, false,
			100, 0, 0,
			true,
		), " ")
		if !strings.Contains(args120, "-g 600 -keyint_min 600") {
			t.Errorf("vp9_444 P2P 120fps: expected -g 600 -keyint_min 600, got: %s", args120)
		}
	})

	t.Run("narrow_turn_keeps_20s_gop", func(t *testing.T) {
		encoders := []struct {
			codec   protocol.VideoCodec
			encoder string
		}{
			{protocol.VideoCodecVP9, "libvpx-vp9"},
			{protocol.VideoCodecVP8, "libvpx"},
			{protocol.VideoCodecAV1, "libsvtav1"},
		}
		for _, enc := range encoders {
			args30 := strings.Join(videoRawStdinArgsWithRelayCap(
				"yuv420p", 1920, 1080,
				enc.codec, enc.encoder,
				1920, 1080, 30,
				true, false,
				100, 0, 3200,
				false,
			), " ")
			if !strings.Contains(args30, "-g 600 -keyint_min 600") {
				t.Errorf("%s narrow TURN 30fps: expected -g 600 -keyint_min 600, got: %s", enc.encoder, args30)
			}

			args60 := strings.Join(videoRawStdinArgsWithRelayCap(
				"yuv420p", 1920, 1080,
				enc.codec, enc.encoder,
				1920, 1080, 60,
				true, false,
				100, 0, 3200,
				false,
			), " ")
			if !strings.Contains(args60, "-g 1200 -keyint_min 1200") {
				t.Errorf("%s narrow TURN 60fps: expected -g 1200 -keyint_min 1200, got: %s", enc.encoder, args60)
			}
		}
	})

	t.Run("wide_turn_uses_5s_gop", func(t *testing.T) {
		args := strings.Join(videoRawStdinArgsWithRelayCap(
			"yuv444p", 1920, 1080,
			protocol.VideoCodecVP9, "libvpx-vp9",
			1920, 1080, 60,
			true, false,
			100, 0, 20000,
			true,
		), " ")
		if !strings.Contains(args, "-g 300 -keyint_min 300") {
			t.Errorf("vp9_444 wide TURN 60fps: expected -g 300 -keyint_min 300, got: %s", args)
		}
	})
}

func TestLibvpxVP9StaticFramesEmitPeriodicKeyframeAtShortGOP(t *testing.T) {
	ffmpeg, err := mediaexec.FindFFmpeg()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	encArgs := videoEncoderArgsWithTransport(protocol.VideoCodecVP9, "libvpx-vp9", 1920, 1_700_000, 60, true, false)
	if len(encArgs) == 0 {
		t.Fatal("videoEncoderArgsWithTransport returned empty args for libvpx-vp9")
	}
	args := append([]string{
		"-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=size=1920x1080:rate=60:duration=0.1,loop=loop=330:size=1:start=0",
		"-frames:v", "320",
	}, encArgs...)
	out, err := exec.Command(ffmpeg, args...).Output()
	if err != nil {
		t.Fatalf("ffmpeg libvpx-vp9 encode failed: %v", err)
	}

	reader, err := videostream.NewIVFFrameReader(bytes.NewReader(out), protocol.VideoCodecVP9)
	if err != nil {
		t.Fatalf("NewIVFFrameReader: %v", err)
	}
	packetizer, err := videostream.NewPacketizer(protocol.VideoCodecVP9, 60)
	if err != nil {
		t.Fatalf("NewPacketizer: %v", err)
	}
	pool := videostream.NewPacketPool(256)

	var keyFrames []int
	frameIdx := 0
	t0 := time.Now()
	for {
		frame, rerr := reader.ReadFrame()
		if rerr != nil {
			break
		}
		if isEncodedFrameKeyframe(protocol.VideoCodecVP9, frame) {
			keyFrames = append(keyFrames, frameIdx)
			pkts, perr := packetizer.PacketizeAtInto(protocol.VideoCodecVP9, frame, t0.Add(time.Duration(frameIdx)*time.Second/60), videostream.RTPMTU, pool, nil)
			if perr != nil || len(pkts) == 0 {
				t.Fatalf("frame %d PacketizeAtInto failed: pkts=%d err=%v", frameIdx, len(pkts), perr)
			}
			var vp9 codecs.VP9Packet
			if _, uerr := vp9.Unmarshal(pkts[0].Payload()); uerr != nil {
				videostream.ReleaseAll(pkts)
				t.Fatalf("frame %d VP9Packet.Unmarshal failed: %v", frameIdx, uerr)
			}
			if !vp9.B || vp9.P {
				videostream.ReleaseAll(pkts)
				t.Fatalf("frame %d VP9 RTP flags B=%v P=%v, want B=true P=false", frameIdx, vp9.B, vp9.P)
			}
			videostream.ReleaseAll(pkts)
		}
		frameIdx++
	}
	if frameIdx < 301 {
		t.Fatalf("decoded only %d IVF frames, want >= 301", frameIdx)
	}
	found0, found300 := false, false
	for _, idx := range keyFrames {
		if idx == 0 {
			found0 = true
		}
		if idx == 300 {
			found300 = true
		}
	}
	if !found0 || !found300 {
		t.Fatalf("expected keyframes at frames [0, 300], got %v", keyFrames)
	}
}

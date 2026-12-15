//go:build darwin && cgo

package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"os/exec"
	"sort"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/mediaexec"
)

func TestDarwinVideoToolboxAV1DecodeSmokeAndZeroCopySurface(t *testing.T) {
	backend, ok := ProbeNativeDecoder(CodecAV1, false)
	if !ok {
		t.Skip("Apple Silicon hardware AV1 decode (M3/M4+) unavailable on this macOS host")
	}
	if backend != "videotoolbox" {
		t.Fatalf("ProbeNativeDecoder(CodecAV1, false) = (%q, %v), want (\"videotoolbox\", true)", backend, ok)
	}

	dec, err := NewVideoDecoder(DecoderConfig{
		Codec:      CodecAV1,
		Width:      256,
		Height:     256,
		LowLatency: true,
	})
	if err != nil {
		t.Fatalf("NewVideoDecoder(AV1) failed: %v", err)
	}
	defer dec.Close()

	// P-frame / non-sequence garbage before first sequence header must wait cleanly without crashing.
	// Valid 256x256 probeSampleAV1 must decode into a GPU-backed IOSurface NV12 surface.
	surfaces, err := dec.Decode(context.Background(), probeSampleAV1, 0, true)
	if err != nil {
		t.Fatalf("Decode(probeSampleAV1) failed: %v", err)
	}
	if len(surfaces) != 1 {
		t.Fatalf("Decode(probeSampleAV1) returned %d surfaces, want 1", len(surfaces))
	}
	s := surfaces[0]
	defer s.Release()

	w, h := s.Size()
	if w != 256 || h != 256 {
		t.Fatalf("decoded size = %dx%d, want 256x256", w, h)
	}
	if s.Format() != PixelFormatNV12 {
		t.Fatalf("decoded format = %v, want PixelFormatNV12", s.Format())
	}
	if s.TextureHandle() == 0 {
		t.Fatal("decoded AV1 surface lacks IOSurface TextureHandle (zero-copy direct display unavailable)")
	}
	planes, strides, ok := s.CPUPlanes()
	if !ok || len(planes) < 2 || strides[0] < 256 {
		t.Fatalf("CPUPlanes() failed on decoded AV1 surface: ok=%v planes=%d strides=%v", ok, len(planes), strides)
	}

	// Reset must clear cached av1C and cleanly re-initialize on the next keyframe.
	if err := dec.Reset(); err != nil {
		t.Fatalf("Reset() failed: %v", err)
	}
	surfaces2, err := dec.Decode(context.Background(), probeSampleAV1, 16667*time.Microsecond, true)
	if err != nil || len(surfaces2) != 1 {
		t.Fatalf("Decode after Reset failed: err=%v len=%d", err, len(surfaces2))
	}
	surfaces2[0].Release()
}

func TestDarwinVideoToolboxAV1Decode2K60MultiFrameSVTAV1(t *testing.T) {
	if _, ok := ProbeNativeDecoder(CodecAV1, false); !ok {
		t.Skip("Apple Silicon hardware AV1 decode unavailable on this macOS host")
	}
	ffmpeg, err := mediaexec.FindFFmpeg()
	if err != nil {
		t.Skipf("ffmpeg unavailable for live SVT-AV1 2K stream test: %v", err)
	}

	const (
		width  = 2560
		height = 1440
		frames = 30
	)
	// Generate a 30-frame 2560x1440 animated desktop-like NV12 -> SVT-AV1 IVF stream
	// matching DeskPeer's exact libsvtav1 parameters (rtc=1:rc=2:pred-struct=1).
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpeg,
		"-hide_banner", "-loglevel", "error",
		"-f", "rawvideo", "-pix_fmt", "yuv420p", "-s", "2560x1440", "-r", "60", "-i", "pipe:0",
		"-c:v", "libsvtav1", "-pix_fmt", "yuv420p", "-preset", "12",
		"-svtav1-params", "rtc=1:rc=2:scm=0:pred-struct=1:fast-decode=1:tile-columns=2:tile-rows=2:lookahead=0:sharpness=2:buf-sz=1000:buf-initial-sz=500:buf-optimal-sz=650:undershoot-pct=95:overshoot-pct=15:max-qp=46:max-intra-bitrate-pct=300:color-primaries=1:transfer-characteristics=1:matrix-coefficients=1:color-range=0:fps-num=60:fps-denom=1",
		"-b:v", "24000000", "-g", "1200", "-bf", "0", "-f", "ivf", "pipe:1",
	)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	var outBuf bytes.Buffer
	cmd.Stdout = &outBuf
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		defer stdin.Close()
		ySize := width * height
		uvSize := ySize / 2
		frame := make([]byte, ySize+uvSize)
		for i := ySize; i < len(frame); i++ {
			frame[i] = 128
		}
		for f := 0; f < frames; f++ {
			// Moving white window block across dark desktop background.
			boxX := (f * 48) % (width - 640)
			boxY := (f * 24) % (height - 400)
			for i := 0; i < ySize; i++ {
				frame[i] = 32
			}
			for y := boxY; y < boxY+400; y++ {
				row := y * width
				for x := boxX; x < boxX+640; x++ {
					frame[row+x] = byte(180 + ((x + y + f) & 0x3F))
				}
			}
			if _, err := stdin.Write(frame); err != nil {
				return
			}
		}
	}()
	if err := cmd.Wait(); err != nil {
		t.Fatalf("libsvtav1 2K encode failed: %v", err)
	}

	// Parse IVF frames and decode every frame via native VideoToolbox AV1 decoder.
	raw := outBuf.Bytes()
	if len(raw) < 32 || string(raw[:4]) != "DKIF" {
		t.Fatalf("unexpected IVF output len=%d", len(raw))
	}
	dec, err := NewVideoDecoder(DecoderConfig{
		Codec:      CodecAV1,
		Width:      width,
		Height:     height,
		LowLatency: true,
	})
	if err != nil {
		t.Fatalf("NewVideoDecoder(AV1 2K) failed: %v", err)
	}
	defer dec.Close()

	pos := 32
	decoded := 0
	latencies := make([]time.Duration, 0, frames)
	for pos+12 <= len(raw) {
		sz := int(binary.LittleEndian.Uint32(raw[pos : pos+4]))
		pos += 12
		if sz <= 0 || pos+sz > len(raw) {
			break
		}
		au := raw[pos : pos+sz]
		pos += sz
		// Strip TD to mirror Pion AV1Depacketizer output.
		if len(au) >= 2 && au[0] == 0x12 && au[1] == 0x00 {
			au = au[2:]
		}
		start := time.Now()
		surfs, derr := dec.Decode(ctx, au, time.Duration(decoded)*16667*time.Microsecond, decoded == 0)
		dt := time.Since(start)
		if derr != nil {
			t.Fatalf("frame %d decode failed: %v", decoded, derr)
		}
		if len(surfs) != 1 {
			t.Fatalf("frame %d returned %d surfaces, want 1", decoded, len(surfs))
		}
		latencies = append(latencies, dt)
		sw, sh := surfs[0].Size()
		if sw != width || sh != height {
			surfs[0].Release()
			t.Fatalf("frame %d size = %dx%d, want %dx%d", decoded, sw, sh, width, height)
		}
		if surfs[0].TextureHandle() == 0 {
			surfs[0].Release()
			t.Fatalf("frame %d missing IOSurface TextureHandle", decoded)
		}
		if cm, ok := surfs[0].(interface{ ColorMetadata() (bool, bool) }); ok {
			fullRange, bt601 := cm.ColorMetadata()
			if fullRange || bt601 {
				surfs[0].Release()
				t.Fatalf("frame %d color metadata = (fullRange=%v, bt601=%v), want (false, false) BT.709 TV", decoded, fullRange, bt601)
			}
		}
		surfs[0].Release()
		decoded++
	}
	if decoded != frames {
		t.Fatalf("decoded %d frames, want %d (io.EOF=%v)", decoded, frames, io.EOF)
	}
	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	var sum time.Duration
	for _, d := range latencies {
		sum += d
	}
	mean := sum / time.Duration(len(latencies))
	p95 := latencies[(len(latencies)*95)/100]
	maxLat := latencies[len(latencies)-1]
	t.Logf("M4 native VideoToolbox AV1 2560x1440 decode (%d frames): mean=%v p95=%v max=%v", decoded, mean, p95, maxLat)

	// Mid-stream sequence-header change (2560x1440 -> 256x256 probeSampleAV1)
	// must cleanly recreate CMFormatDescription & VTDecompressionSession without error.
	resSwitched, err := dec.Decode(ctx, probeSampleAV1, time.Duration(decoded+1)*16667*time.Microsecond, true)
	if err != nil {
		t.Fatalf("mid-stream resolution switch (2560x1440 -> 256x256) failed: %v", err)
	}
	if len(resSwitched) != 1 {
		t.Fatalf("mid-stream resolution switch returned %d surfaces, want 1", len(resSwitched))
	}
	rw, rh := resSwitched[0].Size()
	resSwitched[0].Release()
	if rw != 256 || rh != 256 {
		t.Fatalf("post-switch decoded size = %dx%d, want 256x256", rw, rh)
	}
}

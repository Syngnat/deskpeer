//go:build darwin && cgo

package media

import (
	"context"
	"testing"
	"time"
)

func TestDarwinVideoToolboxDuplicateEpochPTSNormalizesMonotonically(t *testing.T) {
	enc, err := NewVideoEncoder(EncoderConfig{
		Codec:         CodecHEVC,
		Width:         256,
		Height:        256,
		FPS:           60,
		BitrateBps:    2_000_000,
		MaxBitrateBps: 3_000_000,
		LowLatency:    true,
	})
	if err != nil {
		t.Skipf("VideoToolbox HEVC unavailable on host: %v", err)
	}
	defer enc.Close()

	yPlane := make([]byte, 256*256)
	uvPlane := make([]byte, 256*128)
	for i := range yPlane {
		yPlane[i] = byte(16 + (i % 200))
	}
	for i := range uvPlane {
		uvPlane[i] = 128
	}

	epochPTS := time.Duration(time.Now().UnixNano())
	var prevPTS time.Duration
	for i := 0; i < 12; i++ {
		surf := &CPUFrameSurface{
			Width:    256,
			Height:   256,
			PixelFmt: PixelFormatNV12,
			PTS:      epochPTS, // intentionally duplicated Unix-epoch PTS
			Planes:   [][]byte{yPlane, uvPlane},
			Strides:  []int{256, 256},
		}
		pkt, err := enc.Encode(context.Background(), surf)
		if err != nil {
			t.Fatalf("Encode frame %d failed: %v", i, err)
		}
		if pkt.Release != nil {
			pkt.Release()
		}
		if len(pkt.Data) == 0 {
			t.Fatalf("Encode frame %d returned empty bitstream on duplicate PTS", i)
		}
		if i == 0 {
			if pkt.PTS != 0 {
				t.Fatalf("frame 0 normalized PTS = %v, want 0", pkt.PTS)
			}
		} else if pkt.PTS <= prevPTS {
			t.Fatalf("frame %d normalized PTS %v <= prev %v", i, pkt.PTS, prevPTS)
		}
		prevPTS = pkt.PTS
	}
}

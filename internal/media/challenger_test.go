package media

import (
	"bytes"
	"context"
	"errors"
	"runtime"
	"testing"
)

// inject3ByteStartCodeSEINALUs converts an Annex-B access unit's NALUs to 3-byte
// 0x000001 start codes and inserts `extraNALUs` SEI NALUs (each with a 3-byte
// start code) before the VCL slice so the total NALU count exceeds 80.
func inject3ByteStartCodeSEINALUs(t *testing.T, codec Codec, au []byte, extraNALUs int) []byte {
	t.Helper()
	sc4 := []byte{0x00, 0x00, 0x00, 0x01}
	sc3 := []byte{0x00, 0x00, 0x01}

	// Extract existing NALUs from au.
	var nals [][]byte
	pos := 0
	for pos < len(au) {
		var scStart, scLen int
		found := false
		for i := pos; i+2 < len(au); i++ {
			if au[i] == 0 && au[i+1] == 0 {
				if au[i+2] == 1 {
					scStart, scLen, found = i, 3, true
					break
				}
				if i+3 < len(au) && au[i+2] == 0 && au[i+3] == 1 {
					scStart, scLen, found = i, 4, true
					break
				}
			}
		}
		if !found {
			break
		}
		nalStart := scStart + scLen
		nalEnd := len(au)
		for i := nalStart; i+2 < len(au); i++ {
			if au[i] == 0 && au[i+1] == 0 && (au[i+2] == 1 || (i+3 < len(au) && au[i+2] == 0 && au[i+3] == 1)) {
				nalEnd = i
				break
			}
		}
		if nalEnd > nalStart {
			nals = append(nals, au[nalStart:nalEnd])
		}
		pos = nalEnd
	}
	if len(nals) == 0 {
		t.Fatalf("no NALUs extracted from %s AU (len=%d, prefix=%x)", codec, len(au), bytes.TrimSpace(au[:min(16, len(au))]))
	}
	_ = sc4

	var out []byte
	// Emit parameter sets / prefix NALs first, then extra 3-byte SEI NALUs, then remaining NALs (VCL slices).
	vclStart := len(nals) - 1
	for i := 0; i < vclStart; i++ {
		out = append(out, sc3...)
		out = append(out, nals[i]...)
	}
	for i := 0; i < extraNALUs; i++ {
		out = append(out, sc3...)
		if codec == CodecH264 {
			// H.264 SEI (nal_unit_type = 6), user_data_unregistered minimal valid payload + rbsp_trailing_bits (0x80).
			out = append(out, 0x06, 0x05, 0x01, byte(i), 0x80)
		} else {
			// HEVC PREFIX_SEI_NUT (nal_unit_type = 39 -> header 0x4E 0x01), minimal valid payload + rbsp_trailing_bits.
			out = append(out, 0x4E, 0x01, 0x05, 0x01, byte(i), 0x80)
		}
	}
	for i := vclStart; i < len(nals); i++ {
		out = append(out, sc3...)
		out = append(out, nals[i]...)
	}
	return out
}

func TestDarwinVideoToolboxDecodeOver80NALUs3ByteStartCodes(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("VideoToolbox probe runs on darwin")
	}
	ctx := context.Background()
	for _, codec := range []Codec{CodecH264, CodecHEVC} {
		t.Run(string(codec), func(t *testing.T) {
			enc, err := NewVideoEncoder(EncoderConfig{
				Codec:      codec,
				Width:      640,
				Height:     360,
				FPS:        60,
				BitrateBps: 2_000_000,
				LowLatency: true,
			})
			if errors.Is(err, ErrNativeUnavailable) {
				t.Skipf("native encoder unavailable for %s: %v", codec, err)
			}
			if err != nil {
				t.Fatal(err)
			}
			defer enc.Close()

			dec, err := NewVideoDecoder(DecoderConfig{
				Codec:      codec,
				Width:      640,
				Height:     360,
				LowLatency: true,
			})
			if errors.Is(err, ErrNativeUnavailable) {
				t.Skipf("native decoder unavailable for %s: %v", codec, err)
			}
			if err != nil {
				t.Fatal(err)
			}
			defer dec.Close()

			f := makeTestNV12Frame(640, 360, 0)
			pkt, err := enc.Encode(ctx, f)
			f.Release()
			if err != nil {
				t.Fatalf("Encode: %v", err)
			}
			defer func() {
				if pkt.Release != nil {
					pkt.Release()
				}
			}()

			// Inject 90 SEI NALUs with 3-byte 0x000001 start codes (>80 NALUs total).
			auMany := inject3ByteStartCodeSEINALUs(t, codec, pkt.Data, 90)
			surfaces, err := dec.Decode(ctx, auMany, pkt.PTS, pkt.IsKeyframe)
			if err != nil {
				t.Fatalf("Decode(>90 NALUs with 3-byte start codes) failed: %v", err)
			}
			if len(surfaces) == 0 {
				t.Fatalf("Decode(>90 NALUs) returned 0 surfaces")
			}
			for _, s := range surfaces {
				w, h := s.Size()
				if w != 640 || h != 360 {
					t.Fatalf("decoded size = %dx%d, want 640x360", w, h)
				}
				s.Release()
			}
		})
	}
}

func TestDarwinVideoToolboxBackToBackControlsWithoutRestartAndRouteBProbes(t *testing.T) {
	if b, ok := ProbeNativeEncoder(CodecAV1, false); ok || b != "" {
		if runtime.GOOS == "darwin" {
			t.Fatalf("ProbeNativeEncoder(av1) on darwin = (%q, %v), want (\"\", false)", b, ok)
		}
	}
	if b, ok := ProbeNativeDecoder(CodecAV1, false); ok && runtime.GOOS == "darwin" && b != "videotoolbox" {
		t.Fatalf("ProbeNativeDecoder(av1, false) on darwin = (%q, %v), want videotoolbox when hardware AV1 decode is available", b, ok)
	}
	if b, ok := ProbeNativeDecoder(CodecAV1, true); ok || b != "" {
		if runtime.GOOS == "darwin" {
			t.Fatalf("ProbeNativeDecoder(av1, true) on darwin = (%q, %v), want (\"\", false)", b, ok)
		}
	}

	if runtime.GOOS != "darwin" {
		t.Skip("VideoToolbox probe runs on darwin")
	}
	ctx := context.Background()
	for _, codec := range []Codec{CodecH264, CodecHEVC} {
		t.Run(string(codec), func(t *testing.T) {
			eb, eok := ProbeNativeEncoder(codec, false)
			db, dok := ProbeNativeDecoder(codec, false)
			if !eok || !dok {
				t.Skipf("Route B HW VideoToolbox unavailable on this macOS host/VM for %s: enc=(%q,%v) dec=(%q,%v)", codec, eb, eok, db, dok)
			}
			if eb != "videotoolbox" || db != "videotoolbox" {
				t.Fatalf("Route B HW probe backend mismatch for %s: enc=(%q,%v) dec=(%q,%v)", codec, eb, eok, db, dok)
			}

			enc, err := NewVideoEncoder(EncoderConfig{
				Codec:      codec,
				Width:      640,
				Height:     360,
				FPS:        60,
				BitrateBps: 2_000_000,
				LowLatency: true,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer enc.Close()

			// Back-to-back dynamic controls without restarting encoder.
			if err := enc.SetBitrate(6_000_000); err != nil {
				t.Fatalf("SetBitrate(6M): %v", err)
			}
			if err := enc.SetBitrate(1_500_000); err != nil {
				t.Fatalf("SetBitrate(1.5M): %v", err)
			}
			if err := enc.SetIntraRefresh(30); err != nil {
				t.Fatalf("SetIntraRefresh(30): %v", err)
			}
			if err := enc.SetIntraRefresh(0); err != nil {
				t.Fatalf("SetIntraRefresh(0): %v", err)
			}
			if err := enc.ForceIDR(); err != nil {
				t.Fatalf("ForceIDR: %v", err)
			}
			if enc.Backend() != "videotoolbox" {
				t.Fatalf("Backend() = %q, want videotoolbox", enc.Backend())
			}

			for i := 0; i < 4; i++ {
				if i == 2 {
					if err := enc.ForceIDR(); err != nil {
						t.Fatalf("ForceIDR(frame %d): %v", i, err)
					}
					if err := enc.SetBitrate(4_500_000); err != nil {
						t.Fatalf("SetBitrate(frame %d): %v", i, err)
					}
					if err := enc.SetIntraRefresh(15); err != nil {
						t.Fatalf("SetIntraRefresh(frame %d): %v", i, err)
					}
				}
				f := makeTestNV12Frame(640, 360, i)
				pkt, err := enc.Encode(ctx, f)
				f.Release()
				if err != nil {
					t.Fatalf("Encode(%d) after back-to-back controls: %v", i, err)
				}
				if (i == 0 || i == 2) && !pkt.IsKeyframe {
					t.Fatalf("frame %d expected keyframe after ForceIDR", i)
				}
				if pkt.Release != nil {
					pkt.Release()
				}
			}
		})
	}
}

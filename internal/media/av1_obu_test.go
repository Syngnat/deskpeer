package media

import (
	"bytes"
	"testing"
)

func TestParseAV1SequenceHeaderProbeSampleAndNormalize(t *testing.T) {
	cfg, ok := ParseAV1SequenceHeader(probeSampleAV1)
	if !ok {
		t.Fatal("ParseAV1SequenceHeader(probeSampleAV1) = false, want true")
	}
	if cfg.Width != 256 || cfg.Height != 256 {
		t.Fatalf("probeSampleAV1 size = %dx%d, want 256x256", cfg.Width, cfg.Height)
	}
	if cfg.Profile != 0 || cfg.HighBitdepth || cfg.TwelveBit || cfg.Monochrome {
		t.Fatalf("unexpected profile/bitdepth: %+v", cfg)
	}
	if cfg.SubsamplingX != 1 || cfg.SubsamplingY != 1 || cfg.FullRange {
		t.Fatalf("unexpected chroma/range: %+v", cfg)
	}
	// av1C header: marker=1/version=1 (0x81), profile=0/level=0 (0x00),
	// tier=0/hbd=0/12b=0/mono=0/subX=1/subY=1/pos=0 (0x0C), reserved (0x00).
	wantPrefix := []byte{0x81, 0x00, 0x0c, 0x00, 0x0a, 0x0b}
	if len(cfg.AV1C) < len(wantPrefix) || !bytes.Equal(cfg.AV1C[:len(wantPrefix)], wantPrefix) {
		t.Fatalf("AV1C prefix = %x, want %x", cfg.AV1C, wantPrefix)
	}

	// probeSampleAV1 starts with OBU_TEMPORAL_DELIMITER (0x12 0x00):
	// NormalizeAV1AccessUnitForVT must strip TD while keeping sequence + frame OBUs.
	norm, hasFrame := NormalizeAV1AccessUnitForVT(probeSampleAV1)
	if !hasFrame {
		t.Fatal("NormalizeAV1AccessUnitForVT(probeSampleAV1) reported hasFrame=false")
	}
	if !bytes.Equal(norm, probeSampleAV1[2:]) {
		t.Fatalf("normalized probeSampleAV1 mismatch: got %d bytes, want %d", len(norm), len(probeSampleAV1)-2)
	}

	// Calling again on already-normalized OBUs must take the zero-copy fast path.
	norm2, hasFrame2 := NormalizeAV1AccessUnitForVT(norm)
	if !hasFrame2 || &norm2[0] != &norm[0] || len(norm2) != len(norm) {
		t.Fatalf("expected zero-copy fast path on already-normalized OBUs")
	}

	// Unsized trailing OBU (obu_has_size_field=0) must be rewritten with size field.
	unsizedSeq := append([]byte{0x08}, probeSampleAV1[4:15]...) // obu_type=1, has_size=0
	cfgUnsized, ok := ParseAV1SequenceHeader(unsizedSeq)
	if !ok || cfgUnsized.Width != 256 || cfgUnsized.Height != 256 {
		t.Fatalf("unsized sequence header parse failed: ok=%v cfg=%+v", ok, cfgUnsized)
	}
	if !bytes.Equal(cfgUnsized.AV1C, cfg.AV1C) {
		t.Fatalf("unsized AV1C = %x, want %x", cfgUnsized.AV1C, cfg.AV1C)
	}

	// Malformed forbidden bit must be rejected cleanly.
	if _, ok := ParseAV1SequenceHeader([]byte{0x8A, 0x01, 0x00}); ok {
		t.Fatal("expected forbidden-bit OBU to fail parsing")
	}
	if s, has := NormalizeAV1AccessUnitForVT([]byte{0x8A, 0x01, 0x00}); has || s != nil {
		t.Fatalf("expected forbidden-bit OBU to fail normalization, got (%x, %v)", s, has)
	}
}

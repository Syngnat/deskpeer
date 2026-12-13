package session

import (
	"bytes"
	"testing"
	"time"
)

func TestChunkedFramesRoundTrip(t *testing.T) {
	payload := bytes.Repeat([]byte{0xAB}, MaxChunkPayload*2+123)
	frames := EncodeChunkedFrames(1, payload)
	if len(frames) != 3 {
		t.Fatalf("frames = %d, want 3", len(frames))
	}
	for _, frame := range frames {
		if len(frame) > MaxChunkPayload+chunkHeaderSize {
			t.Fatalf("chunk frame too large: %d bytes", len(frame))
		}
	}
	var assembler ChunkAssembler
	var got []byte
	for _, frame := range frames {
		kind, out, done := assembler.Add(frame, len(payload))
		if done {
			if kind != 1 {
				t.Fatalf("kind = %d, want 1", kind)
			}
			got = out
		}
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("reassembled payload mismatch: got %d bytes, want %d", len(got), len(payload))
	}
}

func TestChunkAssemblerPassesLegacyFrames(t *testing.T) {
	var assembler ChunkAssembler
	kind, payload, done := assembler.Add(EncodeFrame(2, []byte("hello")), 0)
	if !done || kind != 2 || string(payload) != "hello" {
		t.Fatalf("legacy frame = (%d,%q,%v), want (2,hello,true)", kind, payload, done)
	}
}

func TestChunkAssemblerRejectsOversized(t *testing.T) {
	payload := bytes.Repeat([]byte{1}, MaxChunkPayload*2)
	frames := EncodeChunkedFrames(1, payload)
	var assembler ChunkAssembler
	for _, frame := range frames {
		if _, _, done := assembler.Add(frame, MaxChunkPayload*2-1); done {
			t.Fatal("oversized reassembly must be rejected")
		}
	}
	if len(assembler.active) != 0 {
		t.Fatalf("active reassemblies = %d, want 0 after rejection", len(assembler.active))
	}
}

func TestChunkAssemblerDropsIncompleteOnTTL(t *testing.T) {
	var assembler ChunkAssembler
	now := time.Now()
	assembler.now = func() time.Time { return now }
	frames := EncodeChunkedFrames(1, bytes.Repeat([]byte{1}, MaxChunkPayload*2))
	if _, _, done := assembler.Add(frames[0], 0); done {
		t.Fatal("single chunk must not complete the message")
	}
	now = now.Add(ChunkMessageTTL + 1)
	if _, _, done := assembler.Add(frames[1], 0); done {
		t.Fatal("expired assembly must be dropped, not completed")
	}
	if len(assembler.active) != 0 {
		t.Fatalf("active reassemblies after stale mid-stream chunk = %d, want 0", len(assembler.active))
	}
}

func TestEncodeChunkedFramesAssignsMonotonicUniqueMsgIDs(t *testing.T) {
	payload := bytes.Repeat([]byte{0x42}, MaxChunkPayload+16)
	seen := make(map[uint64]bool, 64)
	var prev uint64
	for i := 0; i < 64; i++ {
		frames := EncodeChunkedFrames(1, payload)
		_, msgID, _, _, _, ok, err := DecodeChunkHeader(frames[0])
		if err != nil || !ok {
			t.Fatalf("DecodeChunkHeader(%d) = (%v, %v), want (true, nil)", i, ok, err)
		}
		if msgID == 0 || seen[msgID] || msgID <= prev {
			t.Fatalf("msgID[%d] = %d (prev=%d), want strictly increasing unique ID", i, msgID, prev)
		}
		seen[msgID] = true
		prev = msgID
	}
}

func TestChunkAssemblerRejectsDuplicateAndOutOfOrderChunks(t *testing.T) {
	payload := make([]byte, MaxChunkPayload*2+32)
	for i := range payload {
		payload[i] = byte(i % 251)
	}
	frames := EncodeChunkedFrames(1, payload)
	if len(frames) != 3 {
		t.Fatalf("frames = %d, want 3", len(frames))
	}

	// Duplicate chunk 0 must abort assembly rather than corrupting payload.
	var dupAssembler ChunkAssembler
	if _, _, done := dupAssembler.Add(frames[0], len(payload)); done {
		t.Fatal("chunk 0 must not complete")
	}
	if _, _, done := dupAssembler.Add(frames[0], len(payload)); done {
		t.Fatal("duplicate chunk 0 must not complete")
	}
	if len(dupAssembler.active) != 0 {
		t.Fatalf("duplicate chunk left %d active assemblies, want 0", len(dupAssembler.active))
	}
	if _, _, done := dupAssembler.Add(frames[1], len(payload)); done {
		t.Fatal("orphan chunk 1 after abort must not complete")
	}
	if _, _, done := dupAssembler.Add(frames[2], len(payload)); done {
		t.Fatal("orphan chunk 2 after abort must not complete")
	}

	// Out-of-order chunk (0 -> 2 -> 1) must reject rather than splice wrong order.
	var oooAssembler ChunkAssembler
	if _, _, done := oooAssembler.Add(frames[0], len(payload)); done {
		t.Fatal("chunk 0 must not complete")
	}
	if _, _, done := oooAssembler.Add(frames[2], len(payload)); done {
		t.Fatal("out-of-order chunk 2 must not complete")
	}
	if len(oooAssembler.active) != 0 {
		t.Fatalf("out-of-order chunk left %d active assemblies, want 0", len(oooAssembler.active))
	}
	if _, _, done := oooAssembler.Add(frames[1], len(payload)); done {
		t.Fatal("late chunk 1 must not complete")
	}
}

func TestChunkAssemblerRejectsTruncatedChunkHeaderAndOversizedLegacyFrame(t *testing.T) {
	// A truncated frame with ChunkedKindFlag set must be rejected as an invalid
	// chunked frame rather than falling through to DecodeFrame.
	truncated := []byte{ChunkedKindFlag | 1, 0, 0, 0, 1}
	_, _, _, _, _, chunked, err := DecodeChunkHeader(truncated)
	if !chunked || err != ErrChunkedFrameInvalid {
		t.Fatalf("DecodeChunkHeader(truncated) = (chunked=%v, err=%v), want (true, ErrChunkedFrameInvalid)", chunked, err)
	}
	var assembler ChunkAssembler
	if _, _, done := assembler.Add(truncated, 1024); done {
		t.Fatal("truncated chunked frame must not pass through as legacy frame")
	}

	// Legacy single frame exceeding maxSize must also be dropped.
	legacy := EncodeFrame(1, bytes.Repeat([]byte{'a'}, 128))
	if _, _, done := assembler.Add(legacy, 64); done {
		t.Fatal("oversized legacy frame exceeded maxSize and should be rejected")
	}
	if kind, got, done := assembler.Add(legacy, 128); !done || kind != 1 || len(got) != 128 {
		t.Fatalf("valid legacy frame = (kind=%d, len=%d, done=%v), want (1, 128, true)", kind, len(got), done)
	}
}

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
}

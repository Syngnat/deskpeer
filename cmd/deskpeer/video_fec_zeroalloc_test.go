package main

import (
	"testing"

	"github.com/pion/rtp"
	"syngnat.top/deskpeer/internal/videostream"
)

// TestFECReceiverRecordPrimaryZeroAlloc guards the round-2 perf fix: recording a
// primary RTP packet into the FEC ring must be a plain inline array copy under the
// receiver mutex — zero heap allocations per packet on the RTP hot path (the old
// per-slot []byte via allocResizedBytes allocated once per ring slot per cycle).
func TestFECReceiverRecordPrimaryZeroAlloc(t *testing.T) {
	rx := &videoFECReceiver{decoder: videostream.NewFECDecoder()}
	pkt := &rtp.Packet{
		Header:  rtp.Header{Version: 2, SequenceNumber: 1, Timestamp: 90000},
		Payload: make([]byte, 1160),
	}
	// Warm the ring so slot arrays are "allocated" (inline now) before measuring.
	for i := 0; i < 3000; i++ {
		pkt.Header.SequenceNumber = uint16(i)
		rx.recordPrimary(pkt)
	}
	allocs := testing.AllocsPerRun(2000, func() {
		pkt.Header.SequenceNumber++
		rx.recordPrimary(pkt)
	})
	if allocs != 0 {
		t.Fatalf("recordPrimary allocated %v times per packet, want 0 (inline payload ring)", allocs)
	}
	// Content integrity: the latest packet must be retrievable intact.
	if got := rx.primary[pkt.SequenceNumber%fecPrimaryRingSize]; !got.valid || got.seq != pkt.SequenceNumber || got.payloadLen != len(pkt.Payload) {
		t.Fatalf("ring slot not updated correctly: %+v", got)
	}
}

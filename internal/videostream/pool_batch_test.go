package videostream

import (
	"testing"

	"github.com/pion/rtp"
)

// TestPacketPoolBatchAcquireReleaseAll guards the round-1 perf fix: AcquireN
// must hand out n distinct live packets under one lock acquisition, and the
// pool's ReleaseAll must return all of them under a single lock (the per-frame
// pacer/recycle path used to take the pool mutex once per packet).
func TestPacketPoolBatchAcquireReleaseAll(t *testing.T) {
	p := NewPacketPool(8)
	pkts := p.AcquireN(6)
	if len(pkts) != 6 {
		t.Fatalf("AcquireN(6) returned %d packets, want 6", len(pkts))
	}
	seen := map[*PooledPacket]bool{}
	for _, pkt := range pkts {
		if pkt == nil || pkt.Generation == 0 {
			t.Fatalf("acquired packet not initialized: %+v", pkt)
		}
		if seen[pkt] {
			t.Fatal("AcquireN handed out the same slot twice")
		}
		seen[pkt] = true
		pkt.Header = rtp.Header{Version: 2, SequenceNumber: 7}
		pkt.PayloadLen = 10
	}
	if got := p.Available(); got != 2 {
		t.Fatalf("Available() = %d after AcquireN(6) of cap 8, want 2", got)
	}
	p.ReleaseAll(pkts)
	for i, pkt := range pkts {
		if pkt != nil {
			t.Fatalf("pkts[%d] not cleared after ReleaseAll", i)
		}
	}
	if got := p.Available(); got != 8 {
		t.Fatalf("Available() = %d after ReleaseAll, want 8 (all slots back)", got)
	}
	// Overflow path: ask for more than capacity; the excess must be heap
	// packets that ReleaseAll treats as safe no-ops.
	big := p.AcquireN(10)
	if len(big) != 10 {
		t.Fatalf("AcquireN(10) of cap 8 returned %d, want 10 (overflow fallback)", len(big))
	}
	if got := p.OverflowAllocs(); got != 2 {
		t.Fatalf("OverflowAllocs() = %d, want 2", got)
	}
	p.ReleaseAll(big)
	if got := p.Available(); got != 8 {
		t.Fatalf("Available() = %d after overflow ReleaseAll, want 8", got)
	}
}

package session

import (
	"testing"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtp"
)

// TestVideoWirePacerP2PFastPathZeroAlloc guards the round-1 perf fix: with no
// relay wire cap (P2P default), every primary packet must go straight to the
// wire — no retransmission classification, no locks, no timer, zero allocations —
// even when sequence numbers go backwards (which on the capped path would mean
// NACK retransmissions).
func TestVideoWirePacerP2PFastPathZeroAlloc(t *testing.T) {
	limiter := newVideoWireRateLimiter()
	defer limiter.Close()

	ic, err := (videoWirePacerFactory{limiter: limiter}).NewInterceptor("")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	writer := ic.BindLocalStream(
		&interceptor.StreamInfo{MimeType: "video/VP9", SSRC: 0x11112222},
		interceptor.RTPWriterFunc(func(header *rtp.Header, payload []byte, attributes interceptor.Attributes) (int, error) {
			calls++
			return len(payload), nil
		}))

	payload := make([]byte, 1200)
	// Warm up, then measure: seqs deliberately go backwards to prove the P2P fast
	// path never runs retransmission classification. Headers are pre-built so the
	// measured closure contains only the Write call itself.
	hdrFwd := &rtp.Header{Version: 2, SSRC: 0x11112222, SequenceNumber: 200}
	hdrBack := &rtp.Header{Version: 2, SSRC: 0x11112222, SequenceNumber: 50}
	write := func(hdr *rtp.Header) {
		if _, err := writer.Write(hdr, payload, nil); err != nil {
			t.Fatalf("Write(seq=%d): %v", hdr.SequenceNumber, err)
		}
	}
	write(&rtp.Header{Version: 2, SSRC: 0x11112222, SequenceNumber: 100})
	write(&rtp.Header{Version: 2, SSRC: 0x11112222, SequenceNumber: 99})
	calls = 0
	allocs := testing.AllocsPerRun(500, func() {
		write(hdrFwd)
		write(hdrBack) // backwards: would be a "retransmission" on the capped path
	})
	if allocs != 0 {
		t.Fatalf("uncapped P2P Write allocated %v times per run, want 0", allocs)
	}
	if calls < 1000 {
		t.Fatalf("calls = %d, want every packet straight to the wire (>= 1000)", calls)
	}
}

// TestVideoWirePacerCappedRetransmissionStillClassified guards that the atomic
// maxSeq replacement keeps RFC 3550 wrap-aware classification: on the capped
// path, an out-of-order (seq <= maxSeq) packet is a droppable retransmission and
// must not advance maxSeq, while a fresh seq is a primary packet.
func TestVideoWirePacerCappedRetransmissionStillClassified(t *testing.T) {
	limiter := newVideoWireRateLimiter()
	defer limiter.Close()
	limiter.SetRateBps(3_008_000)

	ic, err := (videoWirePacerFactory{limiter: limiter}).NewInterceptor("")
	if err != nil {
		t.Fatal(err)
	}
	const primarySSRC uint32 = 0x11112222
	written := 0
	writer := ic.BindLocalStream(
		&interceptor.StreamInfo{MimeType: "video/VP9", SSRC: primarySSRC},
		interceptor.RTPWriterFunc(func(header *rtp.Header, payload []byte, attributes interceptor.Attributes) (int, error) {
			written++
			return len(payload), nil
		}))

	payload := make([]byte, 1200)
	saturateDebt := func() {
		limiter.mu.Lock()
		limiter.debtEnd = time.Now().Add(videoWirePacerMaxDebt + wirePacerBurstWindow(3_008_000) + time.Second)
		limiter.mu.Unlock()
	}
	write := func(seq uint16) {
		if _, err := writer.Write(&rtp.Header{Version: 2, SSRC: primarySSRC, SequenceNumber: seq}, payload, nil); err != nil {
			t.Fatalf("Write(%d): %v", seq, err)
		}
	}

	// Establish maxSeq = 100.
	write(100)
	// Saturate debt so droppable retransmissions are dropped and primaries capped.
	saturateDebt()
	before := written
	write(99) // retransmission (seq <= maxSeq): droppable -> dropped under debt
	if written != before {
		t.Fatalf("retransmission seq 99 was written under saturated debt, want dropped (written=%d)", written)
	}
	write(101) // fresh primary: never silently dropped even under debt
	if written != before+1 {
		t.Fatalf("primary seq 101 dropped under saturated debt (written=%d), want written", written)
	}
	// maxSeq must have advanced to 101: seq 100 is now a retransmission again.
	saturateDebt()
	before = written
	write(100)
	if written != before {
		t.Fatalf("seq 100 after maxSeq=101 must be classified as retransmission and dropped (written=%d)", written)
	}
}

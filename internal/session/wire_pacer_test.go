package session

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtp"
)

func TestVideoWireRateLimiterZeroCapIsZeroOverheadPassthrough(t *testing.T) {
	limiter := newVideoWireRateLimiter()
	defer limiter.Close()

	ic, err := (videoWirePacerFactory{limiter: limiter}).NewInterceptor("")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	writer := ic.BindLocalStream(&interceptor.StreamInfo{MimeType: "video/VP9"}, interceptor.RTPWriterFunc(func(header *rtp.Header, payload []byte, attributes interceptor.Attributes) (int, error) {
		calls++
		return len(payload), nil
	}))
	hdr := &rtp.Header{Version: 2, SequenceNumber: 1}
	payload := make([]byte, 1200)
	start := time.Now()
	for i := 0; i < 50; i++ {
		if _, err := writer.Write(hdr, payload, nil); err != nil {
			t.Fatalf("Write(%d): %v", i, err)
		}
	}
	if calls != 50 {
		t.Fatalf("calls = %d, want 50", calls)
	}
	if elapsed := time.Since(start); elapsed > 20*time.Millisecond {
		t.Fatalf("uncapped P2P passthrough took %v, want immediate", elapsed)
	}
}

func TestVideoWireRateLimiterPacesNACKRetransmissionBurstWithinRelayCap(t *testing.T) {
	limiter := newVideoWireRateLimiter()
	defer limiter.Close()
	// 3.2 Mbps coturn node -> 94% wire ceiling = 3.008 Mbps.
	const wireCapBps = 3_008_000
	limiter.SetRateBps(wireCapBps)

	// Simulate 20 back-to-back NACK RTX packets (~25 KB) against a strict
	// 3.2 Mbps / 20 KB coturn token bucket. Without pacing, 25 KB in 0ms
	// overflows the 20 KB bucket immediately; with videoWireRateLimiter,
	// every packet fits with 0 drops.
	t0 := time.Unix(1_700_000_000, 0)
	tokens := 20_000.0
	last := t0
	dropped := 0
	const pktWireBytes = 1160 + 12 + videoWirePacerOverheadBytes
	cursor := t0
	for i := 0; i < 20; i++ {
		sendAt, drop, _, _ := limiter.schedule(cursor, pktWireBytes)
		if drop {
			t.Fatalf("packet %d unexpectedly dropped under normal 20-packet NACK burst", i)
		}
		if sendAt.After(cursor) {
			cursor = sendAt
		}
		if cursor.After(last) {
			tokens += cursor.Sub(last).Seconds() * 3_200_000.0 / 8.0
			if tokens > 20_000.0 {
				tokens = 20_000.0
			}
			last = cursor
		}
		if tokens < float64(pktWireBytes) {
			dropped++
		} else {
			tokens -= float64(pktWireBytes)
		}
	}
	if dropped != 0 {
		t.Fatalf("20-packet NACK RTX burst dropped %d/20 packets in 3.2M/20KB coturn bucket", dropped)
	}
	span := cursor.Sub(t0)
	if span < 45*time.Millisecond {
		t.Fatalf("20-packet RTX burst span = %v, want >= 45ms paced", span)
	}
}

func TestVideoWireRateLimiterConcurrentSafeAndUnblocksOnClose(t *testing.T) {
	limiter := newVideoWireRateLimiter()
	limiter.SetRateBps(1_000_000)

	ic, err := (videoWirePacerFactory{limiter: limiter}).NewInterceptor("")
	if err != nil {
		t.Fatal(err)
	}
	writer := ic.BindLocalStream(&interceptor.StreamInfo{MimeType: "video/AV1"}, interceptor.RTPWriterFunc(func(header *rtp.Header, payload []byte, attributes interceptor.Attributes) (int, error) {
		return len(payload), nil
	}))

	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			hdr := &rtp.Header{Version: 2}
			payload := make([]byte, 1200)
			for i := 0; i < 25; i++ {
				if _, err := writer.Write(hdr, payload, nil); err != nil {
					return
				}
			}
		}()
	}
	time.Sleep(15 * time.Millisecond)
	_ = ic.Close()

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("videoWirePacerInterceptor did not unblock concurrent writers on Close")
	}
}

func TestVideoWireRateLimiterResetUnblocksWaiterImmediately(t *testing.T) {
	limiter := newVideoWireRateLimiter()
	defer limiter.Close()
	// 1 Mbps -> ~10ms per packet; pre-fill ~120ms of debt so next wait sleeps ~120ms.
	limiter.SetRateBps(1_000_000)
	now := time.Now()
	for i := 0; i < 12; i++ {
		_, _, _, _ = limiter.schedule(now, 1200)
	}

	errCh := make(chan error, 1)
	start := time.Now()
	go func() {
		_, err := limiter.wait(1200)
		errCh <- err
	}()

	time.Sleep(10 * time.Millisecond)
	limiter.Reset()

	select {
	case err := <-errCh:
		if !errors.Is(err, errVideoWirePacerReset) {
			t.Fatalf("wait err after Reset = %v, want errVideoWirePacerReset", err)
		}
		if elapsed := time.Since(start); elapsed > 60*time.Millisecond {
			t.Fatalf("Reset took %v to wake sleeping waiter, want < 60ms", elapsed)
		}
	case <-time.After(time.Second):
		t.Fatal("Reset did not unblock sleeping waiter")
	}

	// After Reset, debt must be cleared so the next packet schedules immediately.
	t1 := time.Now()
	sendAt, drop, _, _ := limiter.schedule(t1, 1200)
	if drop || sendAt.After(t1) {
		t.Fatalf("post-Reset schedule = (sendAt=%v, drop=%v), want immediate non-drop", sendAt.Sub(t1), drop)
	}
}

func TestVideoWireRateLimiterMaxDebtDropsExcessWithoutBurstCollapse(t *testing.T) {
	limiter := newVideoWireRateLimiter()
	defer limiter.Close()
	limiter.SetRateBps(3_008_000)

	t0 := time.Unix(1_700_000_000, 0)
	const pktWireBytes = 1160 + 12 + videoWirePacerOverheadBytes
	var admitted []time.Time
	dropped := 0
	// Flood 100 packets at the exact same instant t0 (simulating concurrent NACK goroutines).
	for i := 0; i < 100; i++ {
		sendAt, drop, _, _ := limiter.schedule(t0, pktWireBytes)
		if drop {
			dropped++
			continue
		}
		admitted = append(admitted, sendAt)
	}
	if dropped == 0 {
		t.Fatal("expected excess NACK flood beyond 150ms debt to drop surplus packets")
	}
	if len(admitted) < 10 {
		t.Fatalf("too few packets admitted: %d", len(admitted))
	}
	// After the initial 2-packet burst allowance, every admitted packet must be
	// strictly spaced (never collapsing multiple packets onto a shared clamped instant).
	for i := videoWirePacerBurstPackets + 1; i < len(admitted); i++ {
		gap := admitted[i].Sub(admitted[i-1])
		if gap < 2*time.Millisecond {
			t.Fatalf("burst collapse detected at admitted[%d]: gap=%v (prev=%v cur=%v)", i, gap, admitted[i-1].Sub(t0), admitted[i].Sub(t0))
		}
	}
	if span := admitted[len(admitted)-1].Sub(t0); span > videoWirePacerMaxDebt {
		t.Fatalf("max admitted debt %v exceeded videoWirePacerMaxDebt (%v)", span, videoWirePacerMaxDebt)
	}
}

func TestVideoWireRateLimiterSetRateBpsRecomputesDebtAndUnblocksOnUncap(t *testing.T) {
	limiter := newVideoWireRateLimiter()
	defer limiter.Close()
	limiter.SetRateBps(1_000_000)

	// Build up ~130ms of debt at 1 Mbps.
	now := time.Now()
	for i := 0; i < 13; i++ {
		_, _, _, _ = limiter.schedule(now, 1200)
	}
	// Raising rate to 10 Mbps clamps debtEnd to new maxDebt + smaller burstWindow.
	limiter.SetRateBps(10_000_000)
	limiter.mu.Lock()
	clampedDebt := time.Until(limiter.debtEnd)
	limiter.mu.Unlock()
	maxExpected := videoWirePacerMaxDebt + wirePacerBurstWindow(10_000_000) + 10*time.Millisecond
	if clampedDebt > maxExpected {
		t.Fatalf("SetRateBps did not clamp debtEnd: remaining=%v, maxExpected=%v", clampedDebt, maxExpected)
	}

	// Switching to uncapped P2P (SetRateBps(0)) immediately wakes sleeping waiters with nil error.
	limiter.SetRateBps(1_000_000)
	now = time.Now()
	for i := 0; i < 12; i++ {
		_, _, _, _ = limiter.schedule(now, 1200)
	}
	errCh := make(chan error, 1)
	start := time.Now()
	go func() {
		_, err := limiter.wait(1200)
		errCh <- err
	}()
	time.Sleep(10 * time.Millisecond)
	limiter.SetRateBps(0)
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("wait err after SetRateBps(0) = %v, want nil", err)
		}
		if elapsed := time.Since(start); elapsed > 60*time.Millisecond {
			t.Fatalf("SetRateBps(0) took %v to wake sleeping waiter, want < 60ms", elapsed)
		}
	case <-time.After(time.Second):
		t.Fatal("SetRateBps(0) did not unblock sleeping waiter")
	}
}

func TestVideoWireRateLimiterNeverDropsPrimaryPacketsWhileDroppingExcessNACK(t *testing.T) {
	limiter := newVideoWireRateLimiter()
	defer limiter.Close()
	limiter.SetRateBps(3_008_000)

	// Saturate debt beyond 150ms.
	t0 := time.Unix(1_700_000_000, 0)
	const pktWireBytes = 1160 + 12 + videoWirePacerOverheadBytes
	for i := 0; i < 60; i++ {
		_, _, _, _ = limiter.scheduleWithPolicy(t0, pktWireBytes, true)
	}
	// NACK retransmission (droppable=true) beyond maxDebt must drop cleanly.
	_, rtxDrop, _, _ := limiter.scheduleWithPolicy(t0, pktWireBytes, true)
	if !rtxDrop {
		t.Fatal("expected excess NACK retransmission beyond maxDebt to drop")
	}
	// Primary video packet (droppable=false) must NEVER silently drop.
	sendAt, primaryDrop, _, _ := limiter.scheduleWithPolicy(t0, pktWireBytes, false)
	if primaryDrop {
		t.Fatal("primary video RTP packet was silently dropped above maxDebt")
	}
	if sendAt.Sub(t0) > videoWirePacerMaxDebt {
		t.Fatalf("primary packet wait = %v, want <= %v", sendAt.Sub(t0), videoWirePacerMaxDebt)
	}

	// Verify interceptor classifies advancing seq (including 16-bit wrap) as
	// primary and older seq as retransmission.
	limiter2 := newVideoWireRateLimiter()
	defer limiter2.Close()
	limiter2.SetRateBps(3_008_000)
	ic, err := (videoWirePacerFactory{limiter: limiter2}).NewInterceptor("")
	if err != nil {
		t.Fatal(err)
	}
	var written []uint16
	writer := ic.BindLocalStream(&interceptor.StreamInfo{MimeType: "video/VP9"}, interceptor.RTPWriterFunc(func(header *rtp.Header, payload []byte, attributes interceptor.Attributes) (int, error) {
		written = append(written, header.SequenceNumber)
		return len(payload), nil
	}))
	payload := make([]byte, 1200)
	// Pre-fill debt > videoWirePacerMaxDebt so any droppable packet drops immediately.
	limiter2.mu.Lock()
	limiter2.debtEnd = time.Now().Add(videoWirePacerMaxDebt + wirePacerBurstWindow(3_008_000) + 100*time.Millisecond)
	limiter2.mu.Unlock()
	// First two primary packets wrap across 65535 -> 0 and must both pass.
	if _, err := writer.Write(&rtp.Header{Version: 2, SequenceNumber: 65535}, payload, nil); err != nil {
		t.Fatalf("primary 65535: %v", err)
	}
	if _, err := writer.Write(&rtp.Header{Version: 2, SequenceNumber: 0}, payload, nil); err != nil {
		t.Fatalf("primary 0: %v", err)
	}
	// Re-saturate debt and send retransmission seq 65535 -> dropped cleanly (0, nil).
	limiter2.mu.Lock()
	limiter2.debtEnd = time.Now().Add(videoWirePacerMaxDebt + wirePacerBurstWindow(3_008_000) + 100*time.Millisecond)
	limiter2.mu.Unlock()
	if _, err := writer.Write(&rtp.Header{Version: 2, SequenceNumber: 65535}, payload, nil); err != nil {
		t.Fatalf("retransmit 65535: %v", err)
	}
	if len(written) != 2 || written[0] != 65535 || written[1] != 0 {
		t.Fatalf("written seqs = %v, want [65535 0] (primary kept, excess NACK dropped)", written)
	}
}

func TestVideoWirePacerRTXSSRCDoesNotPoisonPrimaryMaxSeq(t *testing.T) {
	limiter := newVideoWireRateLimiter()
	defer limiter.Close()
	limiter.SetRateBps(3_008_000)

	ic, err := (videoWirePacerFactory{limiter: limiter}).NewInterceptor("")
	if err != nil {
		t.Fatal(err)
	}
	const (
		primarySSRC uint32 = 0x11112222
		rtxSSRC     uint32 = 0x33334444
	)
	var writtenPrimary []uint16
	var writtenRTX []uint16
	writer := ic.BindLocalStream(&interceptor.StreamInfo{
		MimeType:           "video/VP9",
		SSRC:               primarySSRC,
		SSRCRetransmission: rtxSSRC,
	}, interceptor.RTPWriterFunc(func(header *rtp.Header, payload []byte, attributes interceptor.Attributes) (int, error) {
		if header.SSRC == primarySSRC {
			writtenPrimary = append(writtenPrimary, header.SequenceNumber)
		} else {
			writtenRTX = append(writtenRTX, header.SequenceNumber)
		}
		return len(payload), nil
	}))

	payload := make([]byte, 1200)
	saturateDebt := func() {
		limiter.mu.Lock()
		limiter.debtEnd = time.Now().Add(videoWirePacerMaxDebt + wirePacerBurstWindow(3_008_000) + 100*time.Millisecond)
		limiter.mu.Unlock()
	}

	// Establish primary stream around seq 100..110.
	for seq := uint16(100); seq <= 110; seq++ {
		if _, err := writer.Write(&rtp.Header{Version: 2, SSRC: primarySSRC, SequenceNumber: seq}, payload, nil); err != nil {
			t.Fatalf("primary %d: %v", seq, err)
		}
	}

	// Send RTX packet with random seq 20000 under saturated debt: must be treated as
	// droppable retransmission WITHOUT poisoning primary maxSeq.
	saturateDebt()
	if _, err := writer.Write(&rtp.Header{Version: 2, SSRC: rtxSSRC, SequenceNumber: 20000}, payload, nil); err != nil {
		t.Fatalf("rtx 20000: %v", err)
	}
	if len(writtenRTX) != 0 {
		t.Fatalf("expected excess RTX packet to drop under debt, wrote %v", writtenRTX)
	}

	// Subsequent primary packets must ALL pass even under saturated debt
	// (if maxSeq had been poisoned to 20000, 111..200 would have been misclassified as RTX and dropped).
	limiter.SetRateBps(100_000_000)
	for _, seq := range []uint16{111, 125, 150, 175, 200} {
		limiter.mu.Lock()
		limiter.debtEnd = time.Now().Add(videoWirePacerMaxDebt + wirePacerBurstWindow(100_000_000) + 20*time.Millisecond)
		limiter.mu.Unlock()
		if _, err := writer.Write(&rtp.Header{Version: 2, SSRC: primarySSRC, SequenceNumber: seq}, payload, nil); err != nil {
			t.Fatalf("primary %d after RTX: %v", seq, err)
		}
	}
	if len(writtenPrimary) != 16 {
		t.Fatalf("writtenPrimary len = %d (%v), want 16 (100..110 + 5 post-RTX primary packets)", len(writtenPrimary), writtenPrimary)
	}
}

func TestVideoWirePacerInterceptorFlushesPrimaryPacketOnReset(t *testing.T) {
	limiter := newVideoWireRateLimiter()
	defer limiter.Close()
	limiter.SetRateBps(1_000_000)

	ic, err := (videoWirePacerFactory{limiter: limiter}).NewInterceptor("")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var flushed []uint16
	writer := ic.BindLocalStream(&interceptor.StreamInfo{
		MimeType: "video/AV1",
		SSRC:     0x11223344,
	}, interceptor.RTPWriterFunc(func(header *rtp.Header, payload []byte, attributes interceptor.Attributes) (int, error) {
		mu.Lock()
		flushed = append(flushed, header.SequenceNumber)
		mu.Unlock()
		return len(payload), nil
	}))

	// Pre-fill debt so the next primary packet sleeps inside waitWithPolicy.
	now := time.Now()
	for i := 0; i < 12; i++ {
		_, _, _, _ = limiter.schedule(now, 1200)
	}

	errCh := make(chan error, 1)
	go func() {
		_, err := writer.Write(&rtp.Header{Version: 2, SSRC: 0x11223344, SequenceNumber: 42}, make([]byte, 1200), nil)
		errCh <- err
	}()
	time.Sleep(10 * time.Millisecond)
	limiter.Reset()

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("primary packet Write after Reset returned err=%v, want nil (flushed to avoid 1-pkt seq gap)", err)
		}
	case <-time.After(time.Second):
		t.Fatal("primary packet Write did not unblock on Reset")
	}
	mu.Lock()
	got := append([]uint16(nil), flushed...)
	mu.Unlock()
	if len(got) != 1 || got[0] != 42 {
		t.Fatalf("flushed primary seqs = %v, want [42]", got)
	}
}

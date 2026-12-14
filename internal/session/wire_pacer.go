package session

import (
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtp"
)

const (
	videoWirePacerOverheadBytes    = 56
	videoWirePacerBurstPackets     = 2
	videoWirePacerMTU              = 1160
	videoWirePacerMinSleep         = time.Millisecond
	videoWirePacerMaxDebt          = 150 * time.Millisecond
	videoWirePacerFECCapDisableBps = 6_000_000
)

var errVideoWirePacerReset = errors.New("video wire pacer reset")

// videoWireRateLimiter bounds combined outgoing video RTP wire rate (primary
// frames + NACK retransmissions) when a relay wire ceiling is active.
// When rateBps <= 0 (P2P default), the fast path is a single atomic load with
// zero mutex contention or timer allocation.
type videoWireRateLimiter struct {
	rateBps   atomic.Int64
	mu        sync.Mutex
	debtEnd   time.Time
	resetCh   chan struct{}
	wakeCh    chan struct{}
	closeOnce sync.Once
	closed    chan struct{}
	// timerPool recycles the per-packet sleep timers on the capped (TURN) hot
	// path: at 1440p60 that is ~10k packets/s, and a fresh time.NewTimer per
	// packet was pure allocation churn on the encoder send goroutine.
	timerPool sync.Pool
}

func newVideoWireRateLimiter() *videoWireRateLimiter {
	return &videoWireRateLimiter{
		resetCh: make(chan struct{}),
		wakeCh:  make(chan struct{}),
		closed:  make(chan struct{}),
	}
}

func wirePacerBurstWindow(rateBps int64) time.Duration {
	if rateBps <= 0 {
		return 0
	}
	burstBytes := int64(videoWirePacerBurstPackets * (videoWirePacerMTU + videoWirePacerOverheadBytes))
	return time.Duration(burstBytes * 8 * int64(time.Second) / rateBps)
}

func (l *videoWireRateLimiter) SetRateBps(bps int) {
	if l == nil {
		return
	}
	if bps < 0 {
		bps = 0
	}
	l.mu.Lock()
	l.rateBps.Store(int64(bps))
	if bps == 0 {
		l.debtEnd = time.Time{}
		close(l.wakeCh)
		l.wakeCh = make(chan struct{})
	} else if !l.debtEnd.IsZero() {
		now := time.Now()
		if !l.debtEnd.After(now) {
			l.debtEnd = time.Time{}
		} else {
			maxDebtEnd := now.Add(videoWirePacerMaxDebt).Add(wirePacerBurstWindow(int64(bps)))
			if l.debtEnd.After(maxDebtEnd) {
				l.debtEnd = maxDebtEnd
			}
		}
	}
	l.mu.Unlock()
}

// Reset clears accumulated pacing debt and immediately wakes any goroutine
// sleeping in wait() so encoder restarts/teardowns (e.g. urgent PLI recovery)
// never stall waiting for stale pacing timers to expire.
func (l *videoWireRateLimiter) Reset() {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.debtEnd = time.Time{}
	close(l.resetCh)
	l.resetCh = make(chan struct{})
	l.mu.Unlock()
}

func (l *videoWireRateLimiter) Close() {
	if l == nil {
		return
	}
	l.closeOnce.Do(func() {
		close(l.closed)
	})
}

// schedule computes the paced send timestamp for a packet of wireBytes.
// When droppable is true (NACK retransmission packets), excess bursts beyond
// videoWirePacerMaxDebt are dropped cleanly instead of collapsing onto a shared
// wake instant. Primary video packets (droppable == false) are NEVER silently
// dropped because losing a primary packet stalls the receiver's reorderer and
// cascades into further NACKs and PLI frame drops.
func (l *videoWireRateLimiter) schedule(now time.Time, wireBytes int) (sendAt time.Time, drop bool, resetCh, wakeCh <-chan struct{}) {
	return l.scheduleWithPolicy(now, wireBytes, true)
}

func (l *videoWireRateLimiter) scheduleWithPolicy(now time.Time, wireBytes int, droppable bool) (sendAt time.Time, drop bool, resetCh, wakeCh <-chan struct{}) {
	if l == nil || wireBytes <= 0 {
		return now, false, nil, nil
	}
	if l.rateBps.Load() <= 0 {
		return now, false, nil, nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	rateBps := l.rateBps.Load()
	if rateBps <= 0 {
		return now, false, nil, nil
	}
	if l.debtEnd.Before(now) {
		l.debtEnd = now
	}
	burstWindow := wirePacerBurstWindow(rateBps)
	pktDur := time.Duration(int64(wireBytes) * 8 * int64(time.Second) / rateBps)
	sendAt = l.debtEnd.Add(-burstWindow)
	if sendAt.Before(now) {
		sendAt = now
	}
	if sendAt.Sub(now) > videoWirePacerMaxDebt {
		if droppable {
			return now, true, nil, nil
		}
		// Never silently drop primary video RTP packets: cap sendAt at maxDebt
		// and bound debtEnd so primary packets keep flowing smoothly.
		sendAt = now.Add(videoWirePacerMaxDebt)
		maxEnd := sendAt.Add(burstWindow)
		if l.debtEnd.After(maxEnd) {
			l.debtEnd = maxEnd
		}
		return sendAt, false, l.resetCh, l.wakeCh
	}
	l.debtEnd = l.debtEnd.Add(pktDur)
	return sendAt, false, l.resetCh, l.wakeCh
}

// ShouldEmitFEC reports whether outgoing FEC emission is permitted under the
// active TURN wire rate cap. When a relay wire cap <= 6 Mbps is active, FEC is
// disabled so it never starves primary video RTP packets.
func (l *videoWireRateLimiter) ShouldEmitFEC() bool {
	if l == nil {
		return true
	}
	rateBps := l.rateBps.Load()
	return rateBps == 0 || rateBps > videoWirePacerFECCapDisableBps
}

func (l *videoWireRateLimiter) scheduleFEC(now time.Time, wireBytes int) (sendAt time.Time, drop bool, resetCh, wakeCh <-chan struct{}) {
	if l == nil || wireBytes <= 0 {
		return now, false, nil, nil
	}
	rateBps := l.rateBps.Load()
	if rateBps <= 0 {
		return now, false, nil, nil
	}
	if rateBps <= videoWirePacerFECCapDisableBps {
		return now, true, nil, nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	rateBps = l.rateBps.Load()
	if rateBps <= 0 {
		return now, false, nil, nil
	}
	if rateBps <= videoWirePacerFECCapDisableBps {
		return now, true, nil, nil
	}
	if l.debtEnd.Before(now) {
		l.debtEnd = now
	}
	burstWindow := wirePacerBurstWindow(rateBps)
	pktDur := time.Duration(int64(wireBytes) * 8 * int64(time.Second) / rateBps)
	sendAt = l.debtEnd.Add(-burstWindow)
	if sendAt.Before(now) {
		sendAt = now
	}
	if sendAt.Sub(now) >= videoWirePacerMaxDebt || l.debtEnd.Sub(now) >= videoWirePacerMaxDebt {
		return now, true, nil, nil
	}
	l.debtEnd = l.debtEnd.Add(pktDur)
	return sendAt, false, l.resetCh, l.wakeCh
}

func (l *videoWireRateLimiter) wait(wireBytes int) (drop bool, err error) {
	return l.waitWithPolicy(wireBytes, true)
}

func (l *videoWireRateLimiter) waitFEC(wireBytes int) (drop bool, err error) {
	if l == nil || l.rateBps.Load() <= 0 || wireBytes <= 0 {
		return false, nil
	}
	now := time.Now()
	sendAt, drop, resetCh, wakeCh := l.scheduleFEC(now, wireBytes)
	if drop {
		return true, nil
	}
	return l.sleepUntil(now, sendAt, resetCh, wakeCh)
}

func (l *videoWireRateLimiter) waitWithPolicy(wireBytes int, droppable bool) (drop bool, err error) {
	if l == nil || l.rateBps.Load() <= 0 || wireBytes <= 0 {
		return false, nil
	}
	now := time.Now()
	sendAt, drop, resetCh, wakeCh := l.scheduleWithPolicy(now, wireBytes, droppable)
	if drop {
		return true, nil
	}
	return l.sleepUntil(now, sendAt, resetCh, wakeCh)
}

func (l *videoWireRateLimiter) sleepUntil(now, sendAt time.Time, resetCh, wakeCh <-chan struct{}) (drop bool, err error) {
	wait := sendAt.Sub(now)
	if wait < videoWirePacerMinSleep {
		return false, nil
	}
	timer := l.timerPool.Get()
	var t *time.Timer
	if timer == nil {
		t = time.NewTimer(wait)
	} else {
		t = timer.(*time.Timer)
		t.Reset(wait)
	}
	defer func() {
		if !t.Stop() {
			select {
			case <-t.C:
			default:
			}
		}
		l.timerPool.Put(t)
	}()
	select {
	case <-l.closed:
		return false, io.ErrClosedPipe
	case <-resetCh:
		return false, errVideoWirePacerReset
	case <-wakeCh:
		return false, nil
	case <-t.C:
		return false, nil
	}
}

type videoWirePacerFactory struct {
	limiter *videoWireRateLimiter
}

func (f videoWirePacerFactory) NewInterceptor(_ string) (interceptor.Interceptor, error) {
	return &videoWirePacerInterceptor{limiter: f.limiter}, nil
}

// videoWirePacerInterceptor sits below Pion's nack.ResponderInterceptor in
// interceptor.Chain.BindLocalStream so NACK retransmissions share the active
// TURN wire-rate ceiling with primary video packets instead of dumping 25 KB+
// bursts at line rate into coturn's 20 KB token bucket.
type videoWirePacerInterceptor struct {
	interceptor.NoOp
	limiter *videoWireRateLimiter
}

func (p *videoWirePacerInterceptor) BindLocalStream(info *interceptor.StreamInfo, writer interceptor.RTPWriter) interceptor.RTPWriter {
	if p.limiter == nil || info == nil || !strings.HasPrefix(strings.ToLower(info.MimeType), "video/") {
		return writer
	}
	isFECStream := info.PayloadType == uint8(FECPayloadType) || strings.EqualFold(info.MimeType, MimeTypeFEC)
	// Retransmission tracking is only needed on the capped path: keep the P2P
	// fast path (rateBps <= 0) a single atomic load with zero locks/allocs per
	// packet — otherwise every primary packet pays a mutex against the NACK
	// responder's retransmissions for no benefit.
	var maxSeqSet atomic.Bool
	var maxSeq atomic.Uint32
	isRetransmission := func(seq uint16) bool {
		if !maxSeqSet.Load() && maxSeqSet.CompareAndSwap(false, true) {
			maxSeq.Store(uint32(seq))
			return false
		}
		for {
			cur := uint16(maxSeq.Load())
			// RFC 3550 16-bit sequence number wraparound comparison: packets with
			// seq <= maxSeq are retransmissions from nack.ResponderInterceptor.
			if int16(seq-cur) <= 0 {
				return true
			}
			if maxSeq.CompareAndSwap(uint32(cur), uint32(seq)) {
				return false
			}
		}
	}
	return interceptor.RTPWriterFunc(func(header *rtp.Header, payload []byte, attributes interceptor.Attributes) (int, error) {
		isFEC := isFECStream || (header != nil && header.PayloadType == uint8(FECPayloadType))
		if isFEC {
			if p.limiter.rateBps.Load() <= 0 {
				return writer.Write(header, payload, attributes)
			}
			wireBytes := header.MarshalSize() + len(payload) + videoWirePacerOverheadBytes
			drop, err := p.limiter.waitFEC(wireBytes)
			if err != nil {
				return 0, err
			}
			if drop {
				return 0, nil
			}
			return writer.Write(header, payload, attributes)
		}
		// P2P fast path first: no rate cap -> no retransmission classification,
		// no pacing, straight to the wire.
		if p.limiter.rateBps.Load() <= 0 {
			return writer.Write(header, payload, attributes)
		}
		retransmit := false
		if header != nil {
			if (info.SSRCRetransmission != 0 && header.SSRC == info.SSRCRetransmission) || (info.SSRC != 0 && header.SSRC != info.SSRC) {
				retransmit = true
			} else {
				retransmit = isRetransmission(header.SequenceNumber)
			}
		}
		wireBytes := header.MarshalSize() + len(payload) + videoWirePacerOverheadBytes
		drop, err := p.limiter.waitWithPolicy(wireBytes, retransmit)
		if err != nil {
			// A non-retransmission primary packet already has an assigned wire
			// sequence number and is cached in Pion's NACK responder. On a
			// ResetVideoWirePacer() restart, flush that single primary packet
			// instead of silently dropping it and leaving a 1-packet sequence gap.
			if !retransmit && errors.Is(err, errVideoWirePacerReset) {
				return writer.Write(header, payload, attributes)
			}
			return 0, err
		}
		if drop {
			return 0, nil
		}
		return writer.Write(header, payload, attributes)
	})
}

func (p *videoWirePacerInterceptor) Close() error {
	if p.limiter != nil {
		p.limiter.Close()
	}
	return nil
}

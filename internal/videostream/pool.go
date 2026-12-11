package videostream

import (
	"sync"
	"sync/atomic"

	"github.com/pion/rtp"
)

const (
	// DefaultPacketPoolCapacity is the default number of pre-allocated RTP
	// packet buffers in a PacketPool (sized for >1s of 120fps / 4K bursts).
	DefaultPacketPoolCapacity = 2048
	maxPooledPacketBytes      = 1500
)

// PooledPacket holds a fixed-size RTP packet buffer and header pre-allocated
// inside a PacketPool so steady-state RTP packetization and FEC framing perform
// zero heap allocations.
type PooledPacket struct {
	Buf        [maxPooledPacketBytes]byte
	Header     rtp.Header
	PayloadLen int
	Generation uint64

	pool       *PacketPool
	slot       int
	extStorage [1]rtp.Extension
	extPayload [4]byte
}

// Payload returns the active RTP payload slice backed by Buf.
func (p *PooledPacket) Payload() []byte {
	if p == nil || p.PayloadLen <= 0 {
		return nil
	}
	n := p.PayloadLen
	if n > len(p.Buf) {
		n = len(p.Buf)
	}
	return p.Buf[:n]
}

// ReleaseGen returns the packet to its owning PacketPool ONLY if gen still
// matches the slot's active generation. Capturing pkt.Generation at Acquire
// time and releasing via ReleaseGen prevents ABA double-release from freeing a
// slot already re-acquired by another goroutine.
func (p *PooledPacket) ReleaseGen(gen uint64) {
	if p == nil || p.pool == nil || gen == 0 {
		return
	}
	p.pool.releaseGen(p, gen)
}

// Release returns the packet to its owning PacketPool if its Generation still
// matches the slot's active generation. Double-release on an un-reused slot and
// release of heap overflow packets are safe no-ops; callers that retain stale
// pointers across reuse boundaries should capture Generation and use ReleaseGen.
func (p *PooledPacket) Release() {
	if p == nil || p.pool == nil {
		return
	}
	p.pool.release(p)
}

// PacketPool manages a fixed-capacity ring/stack of pre-allocated
// PooledPacket structs with heap overflow fallback and generation tracking.
type PacketPool struct {
	mu             sync.Mutex
	packets        []PooledPacket
	gens           []uint64
	free           []int
	overflowAllocs atomic.Uint64
}

// NewPacketPool pre-allocates capacity PooledPacket slots (defaulting to
// DefaultPacketPoolCapacity when capacity <= 0).
func NewPacketPool(capacity int) *PacketPool {
	if capacity <= 0 {
		capacity = DefaultPacketPoolCapacity
	}
	p := &PacketPool{
		packets: make([]PooledPacket, capacity),
		gens:    make([]uint64, capacity),
		free:    make([]int, capacity),
	}
	for i := 0; i < capacity; i++ {
		p.packets[i].pool = p
		p.packets[i].slot = i
		p.gens[i] = 1
		// Push in reverse so index 0 is acquired first.
		p.free[i] = capacity - 1 - i
	}
	return p
}

// Acquire returns a pre-allocated PooledPacket from the pool, or falls back to
// a heap-allocated PooledPacket (incrementing OverflowAllocs) if exhausted.
func (p *PacketPool) Acquire() *PooledPacket {
	if p == nil {
		return &PooledPacket{
			Header:     rtp.Header{Version: 2},
			Generation: 1,
		}
	}
	p.mu.Lock()
	n := len(p.free)
	if n == 0 {
		p.mu.Unlock()
		p.overflowAllocs.Add(1)
		return &PooledPacket{
			Header:     rtp.Header{Version: 2},
			Generation: 1,
		}
	}
	idx := p.free[n-1]
	p.free = p.free[:n-1]
	gen := p.gens[idx]
	pkt := &p.packets[idx]
	pkt.Generation = gen
	pkt.PayloadLen = 0
	pkt.Header = rtp.Header{Version: 2}
	p.mu.Unlock()
	return pkt
}

// AcquireWithGen acquires a PooledPacket and returns both the packet and its
// generation token for ABA-safe release via pkt.ReleaseGen(gen).
func (p *PacketPool) AcquireWithGen() (*PooledPacket, uint64) {
	pkt := p.Acquire()
	return pkt, pkt.Generation
}

func (p *PacketPool) release(pkt *PooledPacket) {
	idx := pkt.slot
	p.mu.Lock()
	p.releaseGenLocked(pkt, idx, pkt.Generation)
	p.mu.Unlock()
}

func (p *PacketPool) releaseGen(pkt *PooledPacket, gen uint64) {
	idx := pkt.slot
	p.mu.Lock()
	p.releaseGenLocked(pkt, idx, gen)
	p.mu.Unlock()
}

func (p *PacketPool) releaseGenLocked(pkt *PooledPacket, idx int, gen uint64) {
	if idx < 0 || idx >= len(p.packets) || &p.packets[idx] != pkt || gen == 0 || gen != p.gens[idx] || pkt.Generation != gen {
		return
	}
	p.gens[idx]++
	if p.gens[idx] == 0 {
		p.gens[idx] = 1
	}
	pkt.Generation = 0
	pkt.PayloadLen = 0
	pkt.Header = rtp.Header{}
	p.free = append(p.free, idx)
}

// ReleaseAll releases every non-nil packet in pkts and clears the elements.
func ReleaseAll(pkts []*PooledPacket) {
	for i, pkt := range pkts {
		if pkt != nil {
			pkt.Release()
			pkts[i] = nil
		}
	}
}

// AcquireN pops up to n pre-allocated packets in a single lock acquisition and
// returns them (plus heap overflow packets for any shortfall). Batch acquisition
// keeps per-packet pool lock traffic off the packetize hot path.
func (p *PacketPool) AcquireN(n int) []*PooledPacket {
	if n <= 0 {
		return nil
	}
	if p == nil {
		out := make([]*PooledPacket, n)
		for i := range out {
			out[i] = &PooledPacket{Header: rtp.Header{Version: 2}, Generation: 1}
		}
		return out
	}
	p.mu.Lock()
	avail := len(p.free)
	take := n
	if take > avail {
		take = avail
	}
	out := make([]*PooledPacket, 0, n)
	for i := 0; i < take; i++ {
		idx := p.free[len(p.free)-1]
		p.free = p.free[:len(p.free)-1]
		gen := p.gens[idx]
		pkt := &p.packets[idx]
		pkt.Generation = gen
		pkt.PayloadLen = 0
		pkt.Header = rtp.Header{Version: 2}
		out = append(out, pkt)
	}
	p.mu.Unlock()
	for i := take; i < n; i++ {
		p.overflowAllocs.Add(1)
		out = append(out, &PooledPacket{Header: rtp.Header{Version: 2}, Generation: 1})
	}
	return out
}

// ReleaseAll releases every packet in pkts back to this pool under a single
// lock acquisition and clears the slice elements. Packets not owned by this pool
// (heap overflow) are safe no-ops, matching Release semantics. The per-frame
// pacer/recycle path calls this instead of the per-packet free ReleaseAll so a
// 150-packet keyframe costs one lock, not 150.
func (p *PacketPool) ReleaseAll(pkts []*PooledPacket) {
	if p == nil {
		ReleaseAll(pkts)
		return
	}
	p.mu.Lock()
	for i, pkt := range pkts {
		if pkt != nil {
			p.releaseGenLocked(pkt, pkt.slot, pkt.Generation)
			pkts[i] = nil
		}
	}
	p.mu.Unlock()
}

// OverflowAllocs returns the cumulative count of heap allocations triggered
// when Acquire was called on an exhausted pool.
func (p *PacketPool) OverflowAllocs() uint64 {
	if p == nil {
		return 0
	}
	return p.overflowAllocs.Load()
}

// Capacity returns the pre-allocated pool capacity.
func (p *PacketPool) Capacity() int {
	if p == nil {
		return 0
	}
	return len(p.packets)
}

// Available returns the number of currently free pre-allocated slots.
func (p *PacketPool) Available() int {
	if p == nil {
		return 0
	}
	p.mu.Lock()
	n := len(p.free)
	p.mu.Unlock()
	return n
}

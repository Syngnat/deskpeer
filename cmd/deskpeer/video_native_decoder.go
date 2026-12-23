package main

import (
	"context"
	"errors"
	"log"
	"sync"
	"sync/atomic"

	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
	"syngnat.top/deskpeer/internal/videostream"
)

var errNativeStartupFallback = errors.New("native decoder startup fallback to ffmpeg")

func init() { SetNativeVideoDecoderRunner(runNativeVideoDecoder) }

type fecReaderEntry struct {
	fn    func() (*rtp.Packet, error)
	reset func()
}

type nativeMediaState struct {
	mu             sync.Mutex
	backend        string
	blocked        map[protocol.VideoCodec]bool
	remoteCaps     *protocol.VideoCodecCapabilities
	fecEnabled     atomic.Bool
	fecOnce        sync.Once
	fecRx          *videoFECReceiver
	fecReaders     map[*webrtc.TrackRemote]fecReaderEntry
	lastFECTrack   *webrtc.TrackRemote
	queueOverflows    atomic.Uint64
	decodeErrors      atomic.Uint64
	lastDecodeErr     atomic.Value // stores string
	av1FFmpegFallback atomic.Bool
}

func (cs *controllerSession) nativeDecodeStats() (queueOverflows, decodeErrors uint64, lastErr string) {
	if cs == nil {
		return 0, 0, ""
	}
	if v, ok := cs.nativeMedia.lastDecodeErr.Load().(string); ok {
		lastErr = v
	}
	return cs.nativeMedia.queueOverflows.Load(), cs.nativeMedia.decodeErrors.Load(), lastErr
}

func isRouteBNativeOnlyCodec(codec protocol.VideoCodec) bool {
	c := protocol.NormalizeVideoCodec(codec)
	return c == protocol.VideoCodecH264 || c == protocol.VideoCodecHEVC
}

func (cs *controllerSession) ensureFECReceiver() *videoFECReceiver {
	if cs == nil {
		return nil
	}
	cs.nativeMedia.fecOnce.Do(func() { cs.nativeMedia.fecRx = &videoFECReceiver{decoder: videostream.NewFECDecoder()} })
	return cs.nativeMedia.fecRx
}

func (cs *controllerSession) attachVideoFECTrack(track *webrtc.TrackRemote) {
	rx := cs.ensureFECReceiver()
	if rx == nil || track == nil || !session.IsFECTrack(track) {
		return
	}
	cs.nativeMedia.fecEnabled.Store(true)
	cs.markUIStateDirty()
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		select {
		case <-cs.done:
			cancel()
		case <-ctx.Done():
		}
	}()
	go func() {
		defer cancel()
		_ = session.ReadVideoFECTrack(ctx, track, rx.onFECPacket)
	}()
}

func toMediaCodec(codec protocol.VideoCodec) (media.Codec, bool) {
	c, ok := map[protocol.VideoCodec]media.Codec{
		protocol.VideoCodecH264: media.CodecH264,
		protocol.VideoCodecHEVC: media.CodecHEVC,
		protocol.VideoCodecAV1:  media.CodecAV1,
	}[protocol.NormalizeVideoCodec(codec)]
	return c, ok
}

func runNativeVideoDecoder(ctx context.Context, cs *controllerSession, track *webrtc.TrackRemote, codec protocol.VideoCodec, width, height, _, _ int, chroma444 bool, mode, _ string, generation uint64) (bool, error) {
	if cs == nil || track == nil {
		return false, nil
	}
	nativeOnly := isRouteBNativeOnlyCodec(codec)
	if !nativeOnly && (normalizeDesktopDecoderMode(mode) == desktopDecoderModeSoftware || cs.isNativeDecodeBlocked(codec)) {
		return false, nil
	}
	mCodec, ok := toMediaCodec(codec)
	if !ok {
		return false, nil
	}
	dec, err := media.NewVideoDecoder(media.DecoderConfig{Codec: mCodec, Width: width, Height: height, Chroma444: chroma444, LowLatency: true})
	if err != nil {
		if nativeOnly {
			log.Printf("session %s native %s unavailable (%v); switching to royalty-free codec", cs.id, codec, err)
			cs.markNativeDecodeBlocked(codec)
			cs.triggerNativeOnlyCodecFallback(generation, codec, err.Error())
			return true, nil
		}
		if !errors.Is(err, media.ErrNativeUnavailable) {
			cs.markNativeDecodeBlocked(codec)
		}
		if codec == protocol.VideoCodecAV1 {
			cs.nativeMedia.av1FFmpegFallback.Store(true)
		}
		return false, nil
	}
	defer dec.Close()
	if codec == protocol.VideoCodecAV1 {
		cs.nativeMedia.av1FFmpegFallback.Store(false)
	}
	cs.setNativeMediaBackend(dec.Backend())
	defer cs.setNativeMediaBackend("")

	decodeCtx, decodeCancel := context.WithCancel(ctx)
	defer decodeCancel()

	var decodedFrames atomic.Int64
	cs.nativeMedia.queueOverflows.Store(0)
	cs.nativeMedia.decodeErrors.Store(0)
	cs.nativeMedia.lastDecodeErr.Store("")
	worker := newNativeDecodeWorker(nativeDecodeWorkerConfig{
		dec:           dec,
		nativeOnly:    nativeOnly,
		decodedFrames: &decodedFrames,
		requestPLI:    func() { cs.requestVideoKeyframe(track) },
		onStartupBlock: func() {
			cs.markNativeDecodeBlocked(codec)
		},
		onQueueOverflow: func() {
			cs.nativeMedia.queueOverflows.Add(1)
		},
		onDecodeError: func(err error) {
			cs.nativeMedia.decodeErrors.Add(1)
			if err != nil {
				cs.nativeMedia.lastDecodeErr.Store(err.Error())
			}
		},
		cancelIngest: decodeCancel,
		onSurface: func(surf media.DecodedSurface) {
			sw, sh := surf.Size()
			if sw <= 0 || sh <= 0 {
				sw, sh = width, height
			}
			df := &decodedVideoFrame{nativeSurface: surf, onRecycle: surf.Release, sourceWidth: sw, sourceHeight: sh}
			if cs.nativePresenterUnavailable() {
				okPop := cs.populateFrameFromDecodedSurface(df, surf)
				df.nativeSurface, df.onRecycle = nil, nil
				surf.Release()
				if !okPop {
					return
				}
			}
			cs.queueVideoFrame(df)
		},
	})
	worker.Start(decodeCtx)
	defer worker.Close()

	ingestErr := cs.runVideoRTPIngestStream(
		decodeCtx, decodeCancel, cs.wrapRTPReaderWithFEC(track), track.SetReadDeadline,
		func() { cs.requestVideoKeyframe(track) }, codec, true, &decodedFrames,
		worker.Enqueue,
	)
	worker.Close()
	if wErr := worker.FatalErr(); wErr != nil {
		ingestErr = wErr
	}
	if errors.Is(ingestErr, errNativeStartupFallback) && !nativeOnly {
		return false, nil
	}
	if ctx.Err() != nil {
		return true, nil
	}
	if nativeOnly && ingestErr != nil {
		cs.markNativeDecodeBlocked(codec)
		cs.triggerNativeOnlyCodecFallback(generation, codec, ingestErr.Error())
		return true, nil
	}
	return true, ingestErr
}

const (
	// nativeDecodeQueueCap matches videoIVFFrameQueueCap (60 frames = 1s at 60fps
	// / 500ms at 120fps) so worst-case stalled or NACK/jitter reorder bursts
	// (150-400ms = 9-48 frames) never overflow the queue and trigger
	// errRecoverableFrameDrop / requestKeyframeReset / spurious PLI storms.
	// Steady-state hardware decode takes <1ms/frame so normal queue depth stays 0-1.
	nativeDecodeQueueCap             = 60
	nativeDecodeKeyframeCatchupDepth = 4
	nativeDecodeMaxConsecErr         = 4
)

type nativeDecodeWorkerConfig struct {
	dec             media.VideoDecoder
	nativeOnly      bool
	decodedFrames   *atomic.Int64
	requestPLI      func()
	onStartupBlock  func()
	onQueueOverflow func()
	onDecodeError   func(error)
	cancelIngest    context.CancelFunc
	onSurface       func(media.DecodedSurface)
}

// nativeDecodeWorker decouples blocking hardware dec.Decode calls from the RTP
// ingest/FEC/reorder select loop and gates post-Reset error recovery on the
// next keyframe so trailing P-frames after a single packet-loss decode error
// cannot trigger a false 4-error cascade into software fallback.
type nativeDecodeWorker struct {
	cfg              nativeDecodeWorkerConfig
	mu               sync.Mutex
	queue            []VideoAccessUnit
	notifyCh         chan struct{}
	closed           bool
	started          bool
	needKeyframeSync atomic.Bool

	errMu    sync.Mutex
	fatalErr error
	doneCh   chan struct{}
}

func newNativeDecodeWorker(cfg nativeDecodeWorkerConfig) *nativeDecodeWorker {
	if cfg.decodedFrames == nil {
		cfg.decodedFrames = new(atomic.Int64)
	}
	return &nativeDecodeWorker{
		cfg:      cfg,
		queue:    make([]VideoAccessUnit, 0, nativeDecodeQueueCap),
		notifyCh: make(chan struct{}, 1),
		doneCh:   make(chan struct{}),
	}
}

func (w *nativeDecodeWorker) Start(ctx context.Context) {
	w.mu.Lock()
	if w.started {
		w.mu.Unlock()
		return
	}
	w.started = true
	w.mu.Unlock()
	go w.run(ctx)
}

func (w *nativeDecodeWorker) Close() {
	w.mu.Lock()
	wasStarted := w.started
	if !w.closed {
		w.closed = true
		w.signalLocked()
	}
	w.mu.Unlock()
	if w.cfg.cancelIngest != nil {
		w.cfg.cancelIngest()
	}
	if wasStarted {
		<-w.doneCh
	} else {
		w.drainQueue()
	}
}

func (w *nativeDecodeWorker) FatalErr() error {
	w.errMu.Lock()
	defer w.errMu.Unlock()
	return w.fatalErr
}

func (w *nativeDecodeWorker) fail(err error) {
	if err == nil {
		return
	}
	w.errMu.Lock()
	if w.fatalErr == nil {
		w.fatalErr = err
	}
	w.errMu.Unlock()
	if w.cfg.cancelIngest != nil {
		w.cfg.cancelIngest()
	}
}

func (w *nativeDecodeWorker) signalLocked() {
	select {
	case w.notifyCh <- struct{}{}:
	default:
	}
}

func (w *nativeDecodeWorker) drainQueue() {
	w.mu.Lock()
	for i := range w.queue {
		if w.queue[i].Release != nil {
			w.queue[i].Release()
		}
		w.queue[i] = VideoAccessUnit{}
	}
	w.queue = w.queue[:0]
	w.mu.Unlock()
}

func (w *nativeDecodeWorker) dropQueuedUntilKeyframeLocked() {
	for i, queued := range w.queue {
		if queued.IsKeyframe {
			if i > 0 {
				copy(w.queue, w.queue[i:])
				for j := len(w.queue) - i; j < len(w.queue); j++ {
					w.queue[j] = VideoAccessUnit{}
				}
				w.queue = w.queue[:len(w.queue)-i]
			}
			return
		}
		if queued.Release != nil {
			queued.Release()
		}
		w.queue[i] = VideoAccessUnit{}
	}
	w.queue = w.queue[:0]
}

// Enqueue hands an assembled access unit to the decode worker without blocking
// on dec.Decode. On queue overflow or post-Reset keyframe sync, non-keyframes
// return errRecoverableFrameDrop so the RTP assembler resets to waitingForKeyframe.
func (w *nativeDecodeWorker) Enqueue(au VideoAccessUnit) error {
	if err := w.FatalErr(); err != nil {
		if au.Release != nil {
			au.Release()
		}
		return err
	}
	if w.needKeyframeSync.Load() {
		if !au.IsKeyframe {
			if au.Release != nil {
				au.Release()
			}
			return errRecoverableFrameDrop
		}
		w.needKeyframeSync.Store(false)
	}
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		if au.Release != nil {
			au.Release()
		}
		return context.Canceled
	}
	if len(w.queue) >= nativeDecodeQueueCap {
		if w.cfg.onQueueOverflow != nil {
			w.cfg.onQueueOverflow()
		}
		if !au.IsKeyframe {
			w.mu.Unlock()
			if au.Release != nil {
				au.Release()
			}
			return errRecoverableFrameDrop
		}
		for i := range w.queue {
			if w.queue[i].Release != nil {
				w.queue[i].Release()
			}
			w.queue[i] = VideoAccessUnit{}
		}
		w.queue = append(w.queue[:0], au)
		w.signalLocked()
		w.mu.Unlock()
		return nil
	}
	// Low-latency keyframe catch-up: when a fresh self-contained keyframe arrives
	// behind a backlog of stale queued frames, jump straight to the keyframe
	// without triggering overflow or spurious PLIs.
	if au.IsKeyframe && !au.ParamSetMissing && len(w.queue) >= nativeDecodeKeyframeCatchupDepth {
		for i := range w.queue {
			if w.queue[i].Release != nil {
				w.queue[i].Release()
			}
			w.queue[i] = VideoAccessUnit{}
		}
		w.queue = append(w.queue[:0], au)
		w.signalLocked()
		w.mu.Unlock()
		return nil
	}
	w.queue = append(w.queue, au)
	w.signalLocked()
	w.mu.Unlock()
	return nil
}

func (w *nativeDecodeWorker) popNext(ctx context.Context) (VideoAccessUnit, bool) {
	for {
		w.mu.Lock()
		if len(w.queue) > 0 {
			au := w.queue[0]
			copy(w.queue, w.queue[1:])
			w.queue[len(w.queue)-1] = VideoAccessUnit{}
			w.queue = w.queue[:len(w.queue)-1]
			w.mu.Unlock()
			return au, true
		}
		if w.closed {
			w.mu.Unlock()
			return VideoAccessUnit{}, false
		}
		w.mu.Unlock()
		select {
		case <-ctx.Done():
			return VideoAccessUnit{}, false
		case <-w.notifyCh:
		}
	}
}

func (w *nativeDecodeWorker) run(ctx context.Context) {
	defer close(w.doneCh)
	defer w.drainQueue()

	awaitingKeyframe := false
	consecErrors := 0
	for {
		au, ok := w.popNext(ctx)
		if !ok {
			return
		}
		if awaitingKeyframe {
			if !au.IsKeyframe {
				if au.Release != nil {
					au.Release()
				}
				continue
			}
			awaitingKeyframe = false
		}
		surfaces, decErr := w.cfg.dec.Decode(ctx, au.Data, au.PTS, au.IsKeyframe)
		if au.Release != nil {
			au.Release()
		}
		if ctx.Err() != nil {
			for _, surf := range surfaces {
				if surf != nil {
					surf.Release()
				}
			}
			return
		}
		if decErr != nil {
			if w.cfg.onDecodeError != nil {
				w.cfg.onDecodeError(decErr)
			}
			for _, surf := range surfaces {
				if surf != nil {
					surf.Release()
				}
			}
			// Hard decoder unavailability fails immediately; transient decode errors
			// (including a stale/partial AU sitting in a previously-used RTP track
			// right after switching back from VP9 to HEVC/H.264) reset + request a
			// fresh PLI keyframe and only escalate after nativeDecodeMaxConsecErr.
			if errors.Is(decErr, media.ErrNativeUnavailable) {
				if w.cfg.decodedFrames.Load() == 0 && w.cfg.onStartupBlock != nil {
					w.cfg.onStartupBlock()
				}
				if w.cfg.nativeOnly {
					w.fail(decErr)
				} else {
					w.fail(errNativeStartupFallback)
				}
				return
			}
			consecErrors++
			_ = w.cfg.dec.Reset()
			w.mu.Lock()
			w.dropQueuedUntilKeyframeLocked()
			hasQueuedKey := len(w.queue) > 0 && w.queue[0].IsKeyframe
			w.mu.Unlock()
			awaitingKeyframe = true
			if !hasQueuedKey {
				w.needKeyframeSync.Store(true)
			}
			if w.cfg.requestPLI != nil {
				w.cfg.requestPLI()
			}
			if consecErrors >= nativeDecodeMaxConsecErr {
				if w.cfg.decodedFrames.Load() == 0 {
					if w.cfg.onStartupBlock != nil {
						w.cfg.onStartupBlock()
					}
					if !w.cfg.nativeOnly {
						w.fail(errNativeStartupFallback)
						return
					}
				}
				w.fail(decErr)
				return
			}
			continue
		}
		for _, surf := range surfaces {
			if surf == nil {
				continue
			}
			w.cfg.decodedFrames.Add(1)
			consecErrors = 0
			if w.cfg.onSurface != nil {
				w.cfg.onSurface(surf)
			} else {
				surf.Release()
			}
		}
	}
}

const (
	fecPrimaryRingSize   = 2048
	fecBlockRingSize     = 128
	fecDstBufMinCap      = 1600
	fecFlagLastBlock     = 0x01
	fecMaxMissingSeqs    = 256
	fecMissingEvictAge   = 512
	fecSeqJumpResetLimit = 512
)

// fecPrimaryInlineBytes sizes the inline payload array of fecPrimarySlot. It
// covers any RTP packet (RTPMTU is 1160) plus margin, so recordPrimary on the
// hot path is a plain array copy with zero heap allocation (round-2 CR: the
// old per-slot []byte allocResizedBytes allocated once per ring slot per cycle
// under r.mu on every received packet).
const fecPrimaryInlineBytes = 1500

type fecPrimarySlot struct {
	valid      bool
	seq        uint16
	ts         uint32
	payload    [fecPrimaryInlineBytes]byte
	payloadLen int
}

type fecBlockEntry struct {
	valid                  bool
	frameID                uint16
	baseSeq                uint16
	dataCount, parityCount uint8
	reserved               uint8
	seenMask               uint16
	parity                 [videostream.MaxFECParityShards][]byte
}

type videoFECReceiver struct {
	mu               sync.Mutex
	decoder          *videostream.FECDecoder
	primary          [fecPrimaryRingSize]fecPrimarySlot
	blocks           [fecBlockRingSize]fecBlockEntry
	blockAt          int
	activeBlocks     int
	hasLatestPrimary bool
	latestPrimarySeq uint16
	dataBuf, dstBuf  [videostream.MaxFECDataShards][]byte
	rawPars          [videostream.MaxFECParityShards][]byte
	notifyCh         chan struct{}
}

func (r *videoFECReceiver) clearBlockLocked(b *fecBlockEntry) {
	if b.valid {
		b.valid = false
		if r.activeBlocks > 0 {
			r.activeBlocks--
		}
	}
	b.seenMask = 0
}

func (r *videoFECReceiver) blockStatusLocked(b *fecBlockEntry) (missing, present, parCount int) {
	k := int(b.dataCount)
	if !b.valid || b.seenMask == 0 || k <= 0 || k > videostream.MaxFECDataShards {
		return 0, 0, 0
	}
	for p := 0; p < int(b.parityCount) && p < videostream.MaxFECParityShards; p++ {
		if b.seenMask&(1<<p) != 0 {
			parCount++
		}
	}
	for c := 0; c < k; c++ {
		seq := b.baseSeq + uint16(c)
		if slot := &r.primary[seq%fecPrimaryRingSize]; slot.valid && slot.seq == seq {
			present++
		} else {
			missing++
		}
	}
	return missing, present, parCount
}

func (r *videoFECReceiver) parityNotify() <-chan struct{} {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	if r.notifyCh == nil {
		r.notifyCh = make(chan struct{}, 1)
	}
	ch := r.notifyCh
	r.mu.Unlock()
	return ch
}

func (r *videoFECReceiver) isPresent(seq uint16) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	slot := &r.primary[seq%fecPrimaryRingSize]
	present := slot.valid && slot.seq == seq
	r.mu.Unlock()
	return present
}

func (r *videoFECReceiver) reset() {
	if r == nil {
		return
	}
	r.mu.Lock()
	for i := range r.primary {
		r.primary[i].valid = false
	}
	for i := range r.blocks {
		r.blocks[i].valid = false
		r.blocks[i].seenMask = 0
		r.blocks[i].reserved = 0
	}
	r.blockAt = 0
	r.activeBlocks = 0
	r.hasLatestPrimary = false
	r.latestPrimarySeq = 0
	r.mu.Unlock()
}

func allocResizedBytes(dst *[]byte, n int) []byte {
	if cap(*dst) < n {
		*dst = make([]byte, n)
	} else {
		*dst = (*dst)[:n]
	}
	return *dst
}

func (r *videoFECReceiver) recordPrimary(pkt *rtp.Packet) {
	if r == nil || pkt == nil {
		return
	}
	r.mu.Lock()
	slot := &r.primary[pkt.SequenceNumber%fecPrimaryRingSize]
	slot.valid, slot.seq, slot.ts = true, pkt.SequenceNumber, pkt.Timestamp
	n := len(pkt.Payload)
	if n > len(slot.payload) {
		n = len(slot.payload)
	}
	copy(slot.payload[:n], pkt.Payload)
	slot.payloadLen = n
	if !r.hasLatestPrimary || int16(pkt.SequenceNumber-r.latestPrimarySeq) > 0 {
		r.hasLatestPrimary = true
		r.latestPrimarySeq = pkt.SequenceNumber
	}
	// O(1) fast path when no incomplete FEC parity block is pending. Only scan
	// and wake drainRecoverable when a pending parity block covering this seq
	// actually has recoverable missing packet(s); retire complete blocks immediately.
	if r.activeBlocks > 0 && r.notifyCh != nil {
		for i := range r.blocks {
			b := &r.blocks[i]
			if !b.valid || b.seenMask == 0 || b.dataCount == 0 {
				continue
			}
			if int(uint16(pkt.SequenceNumber-b.baseSeq)) < int(b.dataCount) {
				missing, present, parCount := r.blockStatusLocked(b)
				if missing == 0 {
					r.clearBlockLocked(b)
					continue
				}
				if present > 0 && missing <= parCount {
					select {
					case r.notifyCh <- struct{}{}:
					default:
					}
					break
				}
			}
		}
	}
	r.mu.Unlock()
}

func (r *videoFECReceiver) onFECPacket(hdr videostream.FECPacketHeader, payload []byte) {
	if r == nil || len(payload) == 0 || hdr.ShardIdx >= videostream.MaxFECParityShards {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var entry *fecBlockEntry
	for i := range r.blocks {
		b := &r.blocks[i]
		if !b.valid || b.baseSeq != hdr.BaseSeq {
			continue
		}
		if b.frameID == hdr.FrameID && b.dataCount == hdr.DataCount && b.parityCount == hdr.ParityCount {
			entry = b
			break
		}
		// Invalidate stale block for the same BaseSeq from an earlier FrameID/wrap.
		r.clearBlockLocked(b)
	}
	if entry == nil {
		entry = &r.blocks[r.blockAt]
		r.blockAt = (r.blockAt + 1) % fecBlockRingSize
		if !entry.valid {
			r.activeBlocks++
		}
		entry.valid = true
		entry.frameID = hdr.FrameID
		entry.baseSeq = hdr.BaseSeq
		entry.dataCount = hdr.DataCount
		entry.parityCount = hdr.ParityCount
		entry.reserved = hdr.Reserved
		entry.seenMask = 0
	}
	entry.reserved |= hdr.Reserved
	if entry.seenMask&(1<<hdr.ShardIdx) != 0 {
		return
	}
	buf := allocResizedBytes(&entry.parity[hdr.ShardIdx], videostream.FECHeaderSize+len(payload))
	_ = hdr.MarshalTo(buf[:videostream.FECHeaderSize])
	copy(buf[videostream.FECHeaderSize:], payload)
	entry.seenMask |= 1 << hdr.ShardIdx
	missing, present, parCount := r.blockStatusLocked(entry)
	if missing == 0 {
		r.clearBlockLocked(entry)
		return
	}
	if r.notifyCh != nil && present > 0 && missing <= parCount {
		select {
		case r.notifyCh <- struct{}{}:
		default:
		}
	}
}

// drainRecoverable checks all active FEC blocks and immediately recovers any
// missing primary packets (including lost tail packets) as soon as sufficient
// parity shards have arrived, without waiting for the next primary RTP packet.
func (r *videoFECReceiver) drainRecoverable() []*rtp.Packet {
	if r == nil || r.decoder == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.activeBlocks == 0 {
		return nil
	}
	var recovered []*rtp.Packet
	for i := range r.blocks {
		b := &r.blocks[i]
		if !b.valid || b.seenMask == 0 || b.dataCount == 0 {
			continue
		}
		k := int(b.dataCount)
		if k > videostream.MaxFECDataShards {
			continue
		}
		if r.hasLatestPrimary {
			blockLastSeq := b.baseSeq + uint16(k-1)
			if age := int16(r.latestPrimarySeq - blockLastSeq); age > fecMissingEvictAge {
				r.clearBlockLocked(b)
				continue
			}
		}
		parCount := 0
		maxParPayload := fecDstBufMinCap
		for p := 0; p < int(b.parityCount) && p < videostream.MaxFECParityShards; p++ {
			if b.seenMask&(1<<p) != 0 {
				raw := b.parity[p]
				r.rawPars[parCount] = raw
				if len(raw) > maxParPayload {
					maxParPayload = len(raw)
				}
				parCount++
			}
		}
		if parCount == 0 {
			continue
		}
		presentCount := 0
		missingCount := 0
		var blockTS uint32
		var missingCols [videostream.MaxFECParityShards]int
		for c := 0; c < k; c++ {
			seq := b.baseSeq + uint16(c)
			if slot := &r.primary[seq%fecPrimaryRingSize]; slot.valid && slot.seq == seq {
				r.dataBuf[c] = slot.payload[:slot.payloadLen]
				presentCount++
				if blockTS == 0 {
					blockTS = slot.ts
				}
			} else {
				r.dataBuf[c] = nil
				if missingCount < len(missingCols) {
					missingCols[missingCount] = c
				}
				missingCount++
			}
			if cap(r.dstBuf[c]) < maxParPayload {
				r.dstBuf[c] = make([]byte, 0, maxParPayload)
			} else {
				r.dstBuf[c] = r.dstBuf[c][:0]
			}
		}
		if missingCount == 0 {
			r.clearBlockLocked(b)
			continue
		}
		if presentCount == 0 || missingCount > parCount {
			continue
		}
		nRec, err := r.decoder.RecoverRawInto(b.baseSeq, r.dataBuf[:k], r.rawPars[:parCount], r.dstBuf[:k])
		if err != nil || nRec == 0 {
			continue
		}
		isLastBlock := (b.reserved&fecFlagLastBlock) != 0 || (b.reserved == 0 && k < videostream.MaxFECDataShards)
		allRecovered := true
		for m := 0; m < missingCount && m < len(missingCols); m++ {
			c := missingCols[m]
			if r.dataBuf[c] == nil {
				allRecovered = false
				continue
			}
			seq := b.baseSeq + uint16(c)
			recPayload := append([]byte(nil), r.dataBuf[c]...)
			slot := &r.primary[seq%fecPrimaryRingSize]
			slot.valid, slot.seq, slot.ts = true, seq, blockTS
			n := len(recPayload)
			if n > len(slot.payload) {
				n = len(slot.payload)
			}
			copy(slot.payload[:n], recPayload)
			slot.payloadLen = n
			recovered = append(recovered, &rtp.Packet{
				Header:  rtp.Header{Version: 2, SequenceNumber: seq, Timestamp: blockTS, Marker: c == k-1 && isLastBlock},
				Payload: recPayload,
			})
		}
		if allRecovered {
			r.clearBlockLocked(b)
		}
	}
	return recovered
}

func (r *videoFECReceiver) tryRecoverSeq(seq uint16) (*rtp.Packet, bool) {
	if r == nil {
		return nil, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if slot := &r.primary[seq%fecPrimaryRingSize]; slot.valid && slot.seq == seq {
		return nil, false
	}
	var entry *fecBlockEntry
	var targetIdx int
	for i := range r.blocks {
		b := &r.blocks[i]
		if !b.valid || b.seenMask == 0 || b.dataCount == 0 {
			continue
		}
		if offset := int(uint16(seq - b.baseSeq)); offset < int(b.dataCount) {
			entry, targetIdx = b, offset
			break
		}
	}
	if entry == nil {
		return nil, false
	}
	k, parCount, blockTS := int(entry.dataCount), 0, uint32(0)
	maxParPayload := fecDstBufMinCap
	for p := 0; p < int(entry.parityCount) && p < videostream.MaxFECParityShards; p++ {
		if entry.seenMask&(1<<p) != 0 {
			raw := entry.parity[p]
			r.rawPars[parCount] = raw
			if len(raw) > maxParPayload {
				maxParPayload = len(raw)
			}
			parCount++
		}
	}
	if parCount == 0 {
		return nil, false
	}
	for c := 0; c < k; c++ {
		if slot := &r.primary[(entry.baseSeq+uint16(c))%fecPrimaryRingSize]; slot.valid && slot.seq == entry.baseSeq+uint16(c) {
			r.dataBuf[c] = slot.payload[:slot.payloadLen]
			if blockTS == 0 {
				blockTS = slot.ts
			}
		} else {
			r.dataBuf[c] = nil
		}
		if cap(r.dstBuf[c]) < maxParPayload {
			r.dstBuf[c] = make([]byte, 0, maxParPayload)
		} else {
			r.dstBuf[c] = r.dstBuf[c][:0]
		}
	}
	if nRec, err := r.decoder.RecoverRawInto(entry.baseSeq, r.dataBuf[:k], r.rawPars[:parCount], r.dstBuf[:k]); err != nil || nRec == 0 || r.dataBuf[targetIdx] == nil {
		return nil, false
	}
	recPayload := append([]byte(nil), r.dataBuf[targetIdx]...)
	slot := &r.primary[seq%fecPrimaryRingSize]
	slot.valid, slot.seq, slot.ts = true, seq, blockTS
	n := len(recPayload)
	if n > len(slot.payload) {
		n = len(slot.payload)
	}
	copy(slot.payload[:n], recPayload)
	slot.payloadLen = n
	isLastBlock := (entry.reserved&fecFlagLastBlock) != 0 || (entry.reserved == 0 && k < videostream.MaxFECDataShards)
	return &rtp.Packet{
		Header:  rtp.Header{Version: 2, SequenceNumber: seq, Timestamp: blockTS, Marker: targetIdx == k-1 && isLastBlock},
		Payload: recPayload,
	}, true
}

func wrapPacketReaderWithFEC(rx *videoFECReceiver, fecEnabled func() bool, readRTP func() (*rtp.Packet, error)) func() (*rtp.Packet, error) {
	fn, _ := wrapPacketReaderWithFECReset(rx, fecEnabled, readRTP)
	return fn
}

func wrapPacketReaderWithFECReset(rx *videoFECReceiver, fecEnabled func() bool, readRTP func() (*rtp.Packet, error)) (func() (*rtp.Packet, error), func()) {
	var (
		mu          sync.Mutex
		hasExpected bool
		expectedSeq uint16
		pending     []*rtp.Packet
		missing     []uint16
	)
	resetFn := func() {
		mu.Lock()
		hasExpected = false
		expectedSeq = 0
		pending = pending[:0]
		missing = missing[:0]
		mu.Unlock()
	}
	readFn := func() (*rtp.Packet, error) {
		mu.Lock()
		defer mu.Unlock()
		if len(pending) > 0 {
			p := pending[0]
			pending = pending[1:]
			return p, nil
		}
		pkt, err := readRTP()
		if err != nil || rx == nil || (fecEnabled != nil && !fecEnabled()) {
			return pkt, err
		}
		if !hasExpected {
			rx.recordPrimary(pkt)
			hasExpected, expectedSeq = true, pkt.SequenceNumber+1
			return pkt, nil
		}
		diff := int16(pkt.SequenceNumber - expectedSeq)
		switch {
		case diff > fecSeqJumpResetLimit || diff < -fecSeqJumpResetLimit:
			// Large forward or backward sequence jump (e.g. prolonged burst loss
			// or SSRC/track restart): flush stale FEC rings and resync cleanly.
			rx.reset()
			rx.recordPrimary(pkt)
			missing = missing[:0]
			pending = pending[:0]
			expectedSeq = pkt.SequenceNumber + 1
			return pkt, nil
		case diff > 0:
			rx.recordPrimary(pkt)
			for s := expectedSeq; s != pkt.SequenceNumber; s++ {
				if rx.isPresent(s) {
					continue
				}
				if rec, ok := rx.tryRecoverSeq(s); ok {
					pending = append(pending, rec)
				} else if len(missing) < fecMaxMissingSeqs {
					missing = append(missing, s)
				}
			}
			expectedSeq = pkt.SequenceNumber + 1
		case diff == 0:
			rx.recordPrimary(pkt)
			expectedSeq = pkt.SequenceNumber + 1
		default: // -fecSeqJumpResetLimit <= diff < 0: out-of-order late arrival
			rx.recordPrimary(pkt)
			kept := missing[:0]
			for _, mseq := range missing {
				if mseq != pkt.SequenceNumber {
					kept = append(kept, mseq)
				}
			}
			missing = kept
		}
		kept := missing[:0]
		for _, mseq := range missing {
			if rx.isPresent(mseq) {
				continue
			}
			if rec, ok := rx.tryRecoverSeq(mseq); ok {
				pending = append(pending, rec)
			} else if age := int16(expectedSeq - mseq); age >= 0 && age <= fecMissingEvictAge {
				kept = append(kept, mseq)
			}
		}
		missing = kept
		if len(pending) > 0 {
			pending = append(pending, pkt)
			p := pending[0]
			pending = pending[1:]
			return p, nil
		}
		return pkt, nil
	}
	return readFn, resetFn
}

func (cs *controllerSession) wrapRTPReaderWithFEC(track *webrtc.TrackRemote) func() (*rtp.Packet, error) {
	if track == nil {
		return nil
	}
	rx := cs.ensureFECReceiver()
	if cs != nil {
		cs.nativeMedia.mu.Lock()
		switchedTrack := cs.nativeMedia.lastFECTrack != track
		if existing, ok := cs.nativeMedia.fecReaders[track]; ok && existing.fn != nil {
			cs.nativeMedia.lastFECTrack = track
			cs.nativeMedia.mu.Unlock()
			if switchedTrack {
				if existing.reset != nil {
					existing.reset()
				}
				if rx != nil {
					rx.reset()
				}
			}
			return existing.fn
		}
		cs.nativeMedia.mu.Unlock()
	}
	if rx != nil {
		rx.reset()
	}
	var fecEnabled func() bool
	if cs != nil {
		fecEnabled = cs.nativeMedia.fecEnabled.Load
	}
	fn, resetFn := wrapPacketReaderWithFECReset(rx, fecEnabled, func() (*rtp.Packet, error) {
		pkt, _, err := track.ReadRTP()
		return pkt, err
	})
	if cs != nil {
		cs.nativeMedia.mu.Lock()
		if cs.nativeMedia.fecReaders == nil {
			cs.nativeMedia.fecReaders = make(map[*webrtc.TrackRemote]fecReaderEntry)
		} else if len(cs.nativeMedia.fecReaders) >= 8 {
			clear(cs.nativeMedia.fecReaders)
		}
		if existing, ok := cs.nativeMedia.fecReaders[track]; ok && existing.fn != nil {
			switchedTrack := cs.nativeMedia.lastFECTrack != track
			cs.nativeMedia.lastFECTrack = track
			cs.nativeMedia.mu.Unlock()
			if switchedTrack {
				if existing.reset != nil {
					existing.reset()
				}
				if rx != nil {
					rx.reset()
				}
			}
			return existing.fn
		}
		cs.nativeMedia.fecReaders[track] = fecReaderEntry{fn: fn, reset: resetFn}
		cs.nativeMedia.lastFECTrack = track
		cs.nativeMedia.mu.Unlock()
	}
	return fn
}

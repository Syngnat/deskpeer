package main

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/videostream"
)

type fakeDecodedSurface struct {
	id       int
	released atomic.Bool
}

func (s *fakeDecodedSurface) Size() (int, int)                   { return 1920, 1080 }
func (s *fakeDecodedSurface) Format() media.PixelFormat          { return media.PixelFormatAYUV }
func (s *fakeDecodedSurface) Timestamp() time.Duration           { return 0 }
func (s *fakeDecodedSurface) DirtyRects() []media.DirtyRect      { return nil }
func (s *fakeDecodedSurface) NativeHandle() uintptr              { return uintptr(s.id) }
func (s *fakeDecodedSurface) TextureHandle() uintptr             { return uintptr(s.id) }
func (s *fakeDecodedSurface) CPUPlanes() ([][]byte, []int, bool) { return nil, nil, false }
func (s *fakeDecodedSurface) Release()                           { s.released.Store(true) }

type fakeVideoDecoder struct {
	mu       sync.Mutex
	decodeFn func(ctx context.Context, data []byte, pts time.Duration, keyframe bool) ([]media.DecodedSurface, error)
	resets   atomic.Int32
	calls    atomic.Int32
}

func (d *fakeVideoDecoder) Decode(ctx context.Context, data []byte, pts time.Duration, keyframe bool) ([]media.DecodedSurface, error) {
	d.calls.Add(1)
	return d.decodeFn(ctx, data, pts, keyframe)
}
func (d *fakeVideoDecoder) Reset() error    { d.resets.Add(1); return nil }
func (d *fakeVideoDecoder) Backend() string { return "fake-hw" }
func (d *fakeVideoDecoder) Close() error    { return nil }

func TestNativeDecodeWorkerTransientErrorDoesNotCascadeIntoFallback(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var decodedFrames atomic.Int64
	var pliCount atomic.Int32
	var surfacesDelivered atomic.Int32
	keyDecoded := make(chan struct{}, 4)

	dec := &fakeVideoDecoder{
		decodeFn: func(_ context.Context, data []byte, _ time.Duration, keyframe bool) ([]media.DecodedSurface, error) {
			// Simulate corrupted P-frame #2 failing decode; any P-frame fed into a
			// flushed decoder would also fail if not gated by keyframe recovery.
			if len(data) > 0 && data[0] == 2 {
				return nil, errors.New("D3D11VA ProcessOutput failed: 0xc00d36b4")
			}
			if !keyframe && decResetRefRequired(data) {
				return nil, errors.New("reference frame missing after flush")
			}
			return []media.DecodedSurface{&fakeDecodedSurface{id: int(data[0])}}, nil
		},
	}

	w := newNativeDecodeWorker(nativeDecodeWorkerConfig{
		dec:           dec,
		nativeOnly:    true,
		decodedFrames: &decodedFrames,
		requestPLI:    func() { pliCount.Add(1) },
		cancelIngest:  cancel,
		onSurface: func(surf media.DecodedSurface) {
			surf.Release()
			surfacesDelivered.Add(1)
			select {
			case keyDecoded <- struct{}{}:
			default:
			}
		},
	})
	w.Start(ctx)
	defer w.Close()

	var releasedCount atomic.Int32
	makeAU := func(id byte, key bool) VideoAccessUnit {
		var once sync.Once
		return VideoAccessUnit{
			Data:       []byte{id},
			IsKeyframe: key,
			Release: func() {
				once.Do(func() { releasedCount.Add(1) })
			},
		}
	}

	// 1. Initial keyframe decodes cleanly.
	if err := w.Enqueue(makeAU(1, true)); err != nil {
		t.Fatalf("enqueue IDR #1 err = %v", err)
	}
	select {
	case <-keyDecoded:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for IDR #1 decode")
	}

	// 2. Corrupted P-frame #2 fails mid-stream, followed immediately by 8 trailing
	// P-frames before the next IDR arrives. Under the old synchronous decoder,
	// frames #3-#5 failed immediately and tripped decodeErrors >= 4 -> VP9 fallback.
	if err := w.Enqueue(makeAU(2, false)); err != nil {
		t.Fatalf("enqueue P #2 err = %v", err)
	}
	deadline := time.Now().Add(time.Second)
	for dec.resets.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if dec.resets.Load() != 1 {
		t.Fatalf("resets = %d, want 1", dec.resets.Load())
	}

	for i := byte(3); i <= 10; i++ {
		err := w.Enqueue(makeAU(i, false))
		if err != nil && !errors.Is(err, errRecoverableFrameDrop) {
			t.Fatalf("enqueue trailing P #%d unexpected fatal err = %v", i, err)
		}
	}
	if err := w.FatalErr(); err != nil {
		t.Fatalf("transient P-frame error cascaded into fatal error: %v", err)
	}
	if dec.calls.Load() != 2 {
		t.Fatalf("decoder Decode calls = %d, want 2 (trailing P-frames must be gated before Decode)", dec.calls.Load())
	}

	// 3. Recovery IDR #11 clears keyframe gating and resumes normal P-frame decode.
	if err := w.Enqueue(makeAU(11, true)); err != nil {
		t.Fatalf("enqueue recovery IDR #11 err = %v", err)
	}
	select {
	case <-keyDecoded:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for recovery IDR #11")
	}
	if err := w.Enqueue(makeAU(12, false)); err != nil {
		t.Fatalf("enqueue post-recovery P #12 err = %v", err)
	}
	select {
	case <-keyDecoded:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for post-recovery P #12")
	}

	w.Close()
	if err := w.FatalErr(); err != nil {
		t.Fatalf("unexpected fatal err after recovery: %v", err)
	}
	if decodedFrames.Load() != 3 {
		t.Fatalf("decodedFrames = %d, want 3 (IDR #1, IDR #11, P #12)", decodedFrames.Load())
	}
	if pliCount.Load() < 1 {
		t.Fatalf("PLI count = %d, want >= 1", pliCount.Load())
	}
	if releasedCount.Load() != 12 {
		t.Fatalf("AU releases = %d, want 12 (zero leaked access units)", releasedCount.Load())
	}
}

func decResetRefRequired(data []byte) bool {
	return len(data) > 0 && data[0] >= 3 && data[0] <= 10
}

func TestNativeDecodeWorkerSlowDecodeDoesNotBlockIngestAndEvictsForKeyframe(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	var decodedIDs []byte
	var mu sync.Mutex
	keyDone := make(chan struct{}, 1)

	dec := &fakeVideoDecoder{
		decodeFn: func(_ context.Context, data []byte, _ time.Duration, keyframe bool) ([]media.DecodedSurface, error) {
			id := data[0]
			if id == 1 {
				close(firstStarted)
				<-releaseFirst
			}
			mu.Lock()
			decodedIDs = append(decodedIDs, id)
			mu.Unlock()
			if id == 99 {
				select {
				case keyDone <- struct{}{}:
				default:
				}
			}
			return []media.DecodedSurface{&fakeDecodedSurface{id: int(id)}}, nil
		},
	}

	var decodedFrames atomic.Int64
	w := newNativeDecodeWorker(nativeDecodeWorkerConfig{
		dec:           dec,
		nativeOnly:    true,
		decodedFrames: &decodedFrames,
		cancelIngest:  cancel,
		onSurface:     func(surf media.DecodedSurface) { surf.Release() },
	})
	w.Start(ctx)
	defer w.Close()

	var releases atomic.Int32
	makeAU := func(id byte, key bool) VideoAccessUnit {
		var once sync.Once
		return VideoAccessUnit{
			Data:       []byte{id},
			IsKeyframe: key,
			Release: func() {
				once.Do(func() { releases.Add(1) })
			},
		}
	}

	// Frame #1 starts decoding and blocks inside dec.Decode.
	if err := w.Enqueue(makeAU(1, true)); err != nil {
		t.Fatalf("enqueue #1 err = %v", err)
	}
	<-firstStarted

	// Enqueue nativeDecodeQueueCap P-frames; Enqueue MUST return immediately
	// without blocking on the slow decoder.
	start := time.Now()
	for i := 0; i < nativeDecodeQueueCap; i++ {
		if err := w.Enqueue(makeAU(byte(10+i), false)); err != nil {
			t.Fatalf("enqueue P #%d err = %v", i, err)
		}
	}
	// Overflow non-keyframe returns errRecoverableFrameDrop and releases itself.
	if err := w.Enqueue(makeAU(50, false)); !errors.Is(err, errRecoverableFrameDrop) {
		t.Fatalf("overflow P err = %v, want errRecoverableFrameDrop", err)
	}
	// Incoming keyframe evicts stale queued P-frames and enqueues cleanly.
	if err := w.Enqueue(makeAU(99, true)); err != nil {
		t.Fatalf("keyframe eviction enqueue err = %v", err)
	}
	if elapsed := time.Since(start); elapsed > 100*time.Millisecond {
		t.Fatalf("non-blocking enqueue took %v while decoder was blocked", elapsed)
	}

	// Unblock Frame #1; worker must decode keyframe #99 immediately next (stale
	// P-frames 10..17 were evicted and released).
	close(releaseFirst)
	select {
	case <-keyDone:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for evicted-queue keyframe #99")
	}
	w.Close()

	mu.Lock()
	gotIDs := append([]byte(nil), decodedIDs...)
	mu.Unlock()
	if len(gotIDs) != 2 || gotIDs[0] != 1 || gotIDs[1] != 99 {
		t.Fatalf("decoded IDs = %v, want [1 99]", gotIDs)
	}
	wantReleases := int32(1 + nativeDecodeQueueCap + 1 + 1)
	if releases.Load() != wantReleases {
		t.Fatalf("releases = %d, want %d", releases.Load(), wantReleases)
	}
}

func TestRunVideoRTPIngestStreamRecoverableAccessUnitDropResetsAssemblerAndRequestsPLI(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	// Build 4 H.264 frames: initial SPS+PPS+IDR(seq 1..3), P(seq 4), P(seq 5), IDR(seq 6).
	mkPkt := func(seq uint16, ts uint32, marker bool, nalu byte) *rtp.Packet {
		return &rtp.Packet{
			Header: rtp.Header{
				Version:        2,
				SequenceNumber: seq,
				Timestamp:      ts,
				Marker:         marker,
			},
			Payload: []byte{nalu, 0xaa, 0xbb},
		}
	}
	pkts := []*rtp.Packet{
		mkPkt(1, 9000, false, 0x67), // SPS
		mkPkt(2, 9000, false, 0x68), // PPS
		mkPkt(3, 9000, true, 0x65),  // IDR
		mkPkt(4, 12000, true, 0x41), // P -> onAccessUnit returns errRecoverableFrameDrop
		mkPkt(5, 15000, true, 0x41), // P -> MUST be dropped by assembler waitingForKeyframe
		mkPkt(6, 18000, true, 0x65), // Recovery IDR -> delivered!
	}
	var idx atomic.Int32
	readRTP := func() (*rtp.Packet, error) {
		i := int(idx.Add(1) - 1)
		if i < len(pkts) {
			return pkts[i], nil
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}

	var decodedFrames atomic.Int64
	var pliCount atomic.Int32
	var seenKeys []bool
	cs := &controllerSession{id: "test-ingest-recoverable"}
	err := cs.runVideoRTPIngestStream(
		ctx,
		cancel,
		readRTP,
		nil,
		func() { pliCount.Add(1) },
		protocol.VideoCodecH264,
		true,
		&decodedFrames,
		func(au VideoAccessUnit) error {
			seenKeys = append(seenKeys, au.IsKeyframe)
			if len(seenKeys) == 1 {
				decodedFrames.Add(1)
				au.Release()
				return nil
			}
			if !au.IsKeyframe {
				au.Release()
				return errRecoverableFrameDrop
			}
			decodedFrames.Add(1)
			au.Release()
			cancel()
			return nil
		},
	)
	if err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("runVideoRTPIngestStream err = %v, want nil/Canceled", err)
	}
	// Expect exactly: IDR #1, P #2 (returned recoverable drop), IDR #4 (P #3 dropped by assembler).
	if len(seenKeys) != 3 || !seenKeys[0] || seenKeys[1] || !seenKeys[2] {
		t.Fatalf("delivered AU keyframe sequence = %v, want [true false true]", seenKeys)
	}
	if pliCount.Load() < 2 {
		t.Fatalf("PLI count = %d, want >= 2 (initial + recoverable drop)", pliCount.Load())
	}
}

func TestNativeDecodeWorkerRecoversFromStaleFirstAUOnSwitchBack(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var decodedFrames atomic.Int64
	var pliCount atomic.Int32
	var startupBlocked atomic.Bool
	recovered := make(chan struct{}, 1)

	dec := &fakeVideoDecoder{
		decodeFn: func(_ context.Context, data []byte, _ time.Duration, _ bool) ([]media.DecodedSurface, error) {
			// First AU is a stale/truncated frame sitting on a previously-used RTP
			// track right after switching back from VP9 -> HEVC; second IDR succeeds.
			if len(data) > 0 && data[0] == 1 {
				return nil, errors.New("VTDecompressionSessionDecodeFrame status=-12909")
			}
			return []media.DecodedSurface{&fakeDecodedSurface{id: int(data[0])}}, nil
		},
	}

	w := newNativeDecodeWorker(nativeDecodeWorkerConfig{
		dec:            dec,
		nativeOnly:     true,
		decodedFrames:  &decodedFrames,
		requestPLI:     func() { pliCount.Add(1) },
		onStartupBlock: func() { startupBlocked.Store(true) },
		cancelIngest:   cancel,
		onSurface: func(surf media.DecodedSurface) {
			surf.Release()
			select {
			case recovered <- struct{}{}:
			default:
			}
		},
	})
	w.Start(ctx)
	defer w.Close()

	if err := w.Enqueue(VideoAccessUnit{Data: []byte{1}, IsKeyframe: true}); err != nil {
		t.Fatalf("enqueue stale first AU: %v", err)
	}
	deadline := time.Now().Add(time.Second)
	for dec.resets.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if startupBlocked.Load() {
		t.Fatal("single stale first-AU error permanently triggered onStartupBlock instead of resetting + requesting PLI")
	}
	if err := w.FatalErr(); err != nil {
		t.Fatalf("single stale first-AU error aborted worker: %v", err)
	}
	if err := w.Enqueue(VideoAccessUnit{Data: []byte{2}, IsKeyframe: true}); err != nil {
		t.Fatalf("enqueue recovery IDR: %v", err)
	}
	select {
	case <-recovered:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for recovery IDR after stale first AU")
	}
	if decodedFrames.Load() != 1 || pliCount.Load() < 1 || startupBlocked.Load() {
		t.Fatalf("post-recovery state: decoded=%d pli=%d blocked=%v, want decoded=1 pli>=1 blocked=false",
			decodedFrames.Load(), pliCount.Load(), startupBlocked.Load())
	}
}

func TestWrapRTPReaderWithFECResetsStateOnTrackSwitchBack(t *testing.T) {
	cs := &controllerSession{id: "test-fec-switchback"}
	cs.nativeMedia.fecEnabled.Store(true)
	trackHEVC := &webrtc.TrackRemote{}
	trackVP9 := &webrtc.TrackRemote{}

	rHEVC1 := cs.wrapRTPReaderWithFEC(trackHEVC)
	rx := cs.ensureFECReceiver()
	rx.recordPrimary(&rtp.Packet{Header: rtp.Header{SequenceNumber: 100, Timestamp: 9000}, Payload: []byte{1, 2, 3}})
	if !rx.isPresent(100) {
		t.Fatal("expected primary seq 100 recorded before switching to VP9")
	}

	// Switch to VP9 and record a VP9 primary packet into the shared FEC receiver.
	_ = cs.wrapRTPReaderWithFEC(trackVP9)
	rx.recordPrimary(&rtp.Packet{Header: rtp.Header{SequenceNumber: 200, Timestamp: 18000}, Payload: []byte{4, 5, 6}})
	if !rx.isPresent(200) {
		t.Fatal("expected VP9 primary seq 200 recorded before switching back to HEVC")
	}

	// Switching back to HEVC must return the same closure (no double-wrapping) AND
	// clear the stale VP9 packets from the shared FEC receiver.
	rHEVC2 := cs.wrapRTPReaderWithFEC(trackHEVC)
	if reflect.ValueOf(rHEVC1).Pointer() != reflect.ValueOf(rHEVC2).Pointer() {
		t.Fatal("wrapRTPReaderWithFEC returned a different closure for the same track")
	}
	if rx.isPresent(200) {
		t.Fatal("wrapRTPReaderWithFEC did not reset shared FEC receiver when switching back from VP9 to HEVC")
	}
}

func TestCurrentVideoSettingsUsesTargetCodecForSharpText444(t *testing.T) {
	cs := &controllerSession{
		videoFPSIndex:        protocol.FPSIndex(60),
		videoResolutionIndex: 0,
		resolutionPresets:    []protocol.ResolutionPreset{{Name: "1080p", Width: 1920, Height: 1080}},
		activeVideoCodec:     protocol.VideoCodecVP9,
		preferredVideoCodec:  protocol.VideoCodecH264,
		videoCodecChoices:    allDesktopUIVideoCodecs(),
		videoCodecIndex:      uiVideoCodecIndex(protocol.VideoCodecH264),
		sharpText444:         true,
	}
	settings, ok := cs.currentVideoSettings()
	if !ok {
		t.Fatal("currentVideoSettings() returned ok=false")
	}
	if settings.Codec != protocol.VideoCodecH264 {
		t.Fatalf("settings.Codec = %q, want h264", settings.Codec)
	}
	if settings.ChromaSubsampling != "" {
		t.Fatalf("settings.ChromaSubsampling = %q while switching from VP9 4:4:4 to H.264, want empty", settings.ChromaSubsampling)
	}
}

func TestAV1RTPPacketizeDepacketizeNativeDecodeRoundTrip(t *testing.T) {
	backend, ok := media.ProbeNativeDecoder(media.CodecAV1, false)
	if !ok {
		t.Skipf("native AV1 hardware decoder unavailable on this host")
	}
	if backend == "" {
		t.Fatal("ProbeNativeDecoder(CodecAV1, false) returned ok=true with empty backend")
	}
	// 256x256 AV1 Main Profile 0 8-bit 4:2:0 keyframe (TD + Sequence Header + Frame).
	av1Sample := []byte{
		0x12, 0x00, 0x0a, 0x0b, 0x02, 0x00, 0x00, 0x05, 0x5d, 0xff, 0xff, 0xc6, 0xaf, 0x98, 0x04, 0x32,
		0x14, 0x10, 0x00, 0x8e, 0x80, 0x82, 0x08, 0x10, 0x40, 0x40, 0x00, 0x02, 0x00, 0x83, 0xbd, 0xe9,
		0xd2, 0x1c, 0x62, 0xe9, 0x43,
	}
	pktzr, err := videostream.NewPacketizer(protocol.VideoCodecAV1, 60)
	if err != nil {
		t.Fatalf("NewPacketizer(AV1) failed: %v", err)
	}
	pkts := pktzr.Packetize(av1Sample)
	if len(pkts) == 0 {
		t.Fatal("Packetize(AV1) returned 0 RTP packets")
	}
	if !isKeyframeFrameWithSeq(protocol.VideoCodecAV1, pkts, false) {
		t.Fatal("isKeyframeFrameWithSeq(AV1) failed to detect sequence-header keyframe")
	}
	bp, recoverable, err := depacketizeNativeFrameForIngest(protocol.VideoCodecAV1, pkts)
	if err != nil || recoverable || bp == nil || len(*bp) == 0 {
		t.Fatalf("depacketizeNativeFrameForIngest(AV1) = (bp=%v, recoverable=%v, err=%v)", bp != nil, recoverable, err)
	}
	defer releaseIVFFrameBuf(bp)

	dec, err := media.NewVideoDecoder(media.DecoderConfig{
		Codec:      media.CodecAV1,
		Width:      256,
		Height:     256,
		LowLatency: true,
	})
	if err != nil {
		t.Fatalf("NewVideoDecoder(AV1) failed: %v", err)
	}
	defer dec.Close()

	surfs, err := dec.Decode(context.Background(), *bp, 0, true)
	if err != nil {
		t.Fatalf("native AV1 Decode after RTP round-trip failed: %v", err)
	}
	if len(surfs) != 1 {
		t.Fatalf("native AV1 Decode returned %d surfaces, want 1", len(surfs))
	}
	defer surfs[0].Release()
	w, h := surfs[0].Size()
	if w != 256 || h != 256 || surfs[0].TextureHandle() == 0 {
		t.Fatalf("decoded AV1 RTP surface = %dx%d tex=%#x, want 256x256 with non-zero GPU TextureHandle", w, h, surfs[0].TextureHandle())
	}
}

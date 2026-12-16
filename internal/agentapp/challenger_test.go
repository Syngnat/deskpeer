package agentapp

import (
	"context"
	"errors"
	"image"
	"io"
	"log/slog"
	"math"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
	"syngnat.top/deskpeer/internal/videostream"
)

func TestChallengerRawFramePacerRefreshRatesCopyJitterAnd45Hz(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0)

	// 1. Simulate full capture-loop pacing (waitUntilReady -> readTimeoutMs ->
	// ReadFrame with copy jitter -> shouldEmit -> markEmitted/Repeat) across
	// 30/60/90/120 FPS under 144 Hz and 165 Hz refresh rates, plus a 150ms stall
	// verifying fixed-grid recovery and 120 FPS p99 jitter < 1.0 ms.
	for _, refreshHz := range []int{144, 165} {
		vsyncInterval := time.Second / time.Duration(refreshHz)
		for _, targetFPS := range []int{30, 60, 90, 120} {
			interval := time.Second / time.Duration(targetFPS)
			p := newRawFramePacerForRefresh(interval, refreshHz, targetFPS)
			maxTimeoutMs := p.maxReadTimeoutMs(40)

			now := t0
			nextVSync := t0
			stallStart := t0.Add(600 * time.Millisecond)
			stallEnd := stallStart.Add(150 * time.Millisecond)
			stallInjected := false

			var emits []time.Time
			readCalls := 0

			for i := 0; i < targetFPS*2; i++ {
				if !stallInjected && !now.Before(stallStart) {
					stallInjected = true
					now = stallEnd
					for nextVSync.Before(now) {
						nextVSync = nextVSync.Add(vsyncInterval)
					}
				}
				if wait := p.waitUntilReady(now); wait > 0 {
					now = now.Add(wait)
				}
				timeoutMs := p.readTimeoutMs(now, maxTimeoutMs)
				readCalls++
				// Advance VSync cursor up to now; if a VSync already landed since
				// previous emit, ReadFrame returns immediately + copy jitter.
				gotNew := !now.Before(nextVSync)
				if !gotNew {
					deadline := now.Add(time.Duration(timeoutMs) * time.Millisecond)
					if !nextVSync.After(deadline) {
						now = nextVSync
						gotNew = true
					} else {
						now = deadline
					}
				}
				if gotNew {
					for !nextVSync.After(now) {
						nextVSync = nextVSync.Add(vsyncInterval)
					}
					// Deterministic GPU->CPU copy jitter: 0.20..0.55 ms
					copyJitter := time.Duration(200+(i*67)%350) * time.Microsecond
					now = now.Add(copyJitter)
				}
				if !p.shouldEmit(now, gotNew) {
					continue
				}
				if gotNew {
					p.markEmitted(now)
				} else {
					p.markEmittedRepeat(now)
				}
				emits = append(emits, now)
			}

			if len(emits) == 0 {
				t.Fatalf("%dHz->%dfps emitted 0 frames", refreshHz, targetFPS)
			}
			// Single-readback contract: at most 1 ReadFrame per emitted frame (plus at most 1 initial/tail).
			if readCalls > len(emits)+2 {
				t.Fatalf("%dHz->%dfps double readback detected: readCalls=%d emits=%d", refreshHz, targetFPS, readCalls, len(emits))
			}

			// Measure steady-state post-stall fixed-grid jitter (excluding the intentional 150ms stall gap).
			var deltas []float64
			for i := 2; i < len(emits); i++ {
				d := emits[i].Sub(emits[i-1])
				if d > 100*time.Millisecond {
					continue
				}
				deltas = append(deltas, math.Abs(d.Seconds()*1000.0-interval.Seconds()*1000.0))
			}
			sort.Float64s(deltas)
			p99 := deltas[int(float64(len(deltas)-1)*0.99)]
			if targetFPS == 120 && p99 >= 1.0 {
				t.Fatalf("%dHz->120fps p99 jitter = %.3f ms, want < 1.0 ms", refreshHz, p99)
			}
		}
	}

	// 2. 45 Hz game cadence targeting 60 FPS using real waitUntilReady + readTimeoutMs:
	// must NOT produce 45->90 Hz bimodal bursts (every gap >= interval/2 - 1ms).
	interval60 := time.Second / 60
	gameInterval := time.Second / 45
	p45 := newRawFramePacerForRefresh(interval60, 144, 60)
	maxTimeoutMs := p45.maxReadTimeoutMs(40)
	now := t0
	nextGame := t0
	var emit45 []time.Time
	for now.Sub(t0) < 2*time.Second {
		if wait := p45.waitUntilReady(now); wait > 0 {
			now = now.Add(wait)
		}
		timeoutMs := p45.readTimeoutMs(now, maxTimeoutMs)
		gotNew := !now.Before(nextGame)
		if !gotNew {
			deadline := now.Add(time.Duration(timeoutMs) * time.Millisecond)
			if !nextGame.After(deadline) {
				now = nextGame
				gotNew = true
			} else {
				now = deadline
			}
		}
		if gotNew {
			for !nextGame.After(now) {
				nextGame = nextGame.Add(gameInterval)
			}
		}
		if p45.shouldEmit(now, gotNew) {
			if gotNew {
				p45.markEmitted(now)
			} else {
				p45.markEmittedRepeat(now)
			}
			emit45 = append(emit45, now)
		}
	}
	if len(emit45) < 110 || len(emit45) > 126 {
		t.Fatalf("45Hz->60fps emitted %d frames in 2s, want [110..126] (no 90Hz burst)", len(emit45))
	}
	for i := 1; i < len(emit45); i++ {
		if gap := emit45[i].Sub(emit45[i-1]); gap < interval60/2-time.Millisecond {
			t.Fatalf("45Hz->60fps bimodal burst gap[%d] = %v, want >= %v", i, gap, interval60/2)
		}
	}
}

func TestChallengerGamingVsSharpTextModes(t *testing.T) {
	// Gaming/Motion mode (!sharpText444 && fps >= 60): SVT-AV1 Balanced/Fast -> preset 11/12 + scm=0.
	base60 := videoEncoderArgsWithDimensions(protocol.VideoCodecAV1, "libsvtav1", 1920, 12_000_000, 60, false)
	for _, tc := range []struct {
		name     string
		args     []string
		wantSub  []string
		notWant  []string
	}{
		{
			name:    "gaming_60fps_balanced",
			args:    applyEncoderSpeedForMode(base60, "libsvtav1", protocol.EncoderSpeedBalanced, false, 60),
			wantSub: []string{"-preset 11", "scm=0:", "tile-columns=2:tile-rows=1:"},
		},
		{
			name:    "gaming_120fps_fast",
			args:    applyEncoderSpeedForMode(base60, "libsvtav1", protocol.EncoderSpeedFast, false, 120),
			wantSub: []string{"-preset 12", "scm=0:", "tile-columns=2:tile-rows=1:"},
		},
		{
			name:    "gaming_60fps_quality_preserves_L069_L073",
			args:    applyEncoderSpeedForMode(base60, "libsvtav1", protocol.EncoderSpeedQuality, false, 60),
			wantSub: []string{"-preset 8", "scm=2:", "tile-columns=1:"},
		},
		{
			name:    "sharptext444_60fps_balanced_preserves_scm2",
			args:    applyEncoderSpeedForMode(base60, "libsvtav1", protocol.EncoderSpeedBalanced, true, 60),
			wantSub: []string{"-preset 9", "scm=2:", "tile-columns=1:"},
			notWant: []string{"-preset 11", "scm=0:"},
		},
		{
			name:    "fps_30_fast_preserves_preset10_scm2",
			args:    applyEncoderSpeedForMode(videoEncoderArgs(protocol.VideoCodecAV1, "libsvtav1", 12_000_000, 30), "libsvtav1", protocol.EncoderSpeedFast, false, 30),
			wantSub: []string{"-preset 10", "scm=2:", "tile-columns=1:"},
			notWant: []string{"-preset 12", "scm=0:"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			joined := strings.Join(tc.args, " ")
			for _, w := range tc.wantSub {
				if !strings.Contains(joined, w) {
					t.Fatalf("%s missing %q in %s", tc.name, w, joined)
				}
			}
			for _, nw := range tc.notWant {
				if strings.Contains(joined, nw) {
					t.Fatalf("%s unexpectedly contained %q in %s", tc.name, nw, joined)
				}
			}
		})
	}

	// VP9 SharpText 4:4:4 keeps -tune-content screen ONLY at <60 fps; >=60 or 4:2:0 uses default.
	vp9Sharp30 := strings.Join(videoEncoderArgsWithDimensions(protocol.VideoCodecVP9, "libvpx-vp9", 2560, 24_000_000, 30, true), " ")
	if !strings.Contains(vp9Sharp30, "-tune-content screen") {
		t.Fatalf("VP9 4:4:4 <60fps must use -tune-content screen: %s", vp9Sharp30)
	}
	vp9Sharp60 := strings.Join(videoEncoderArgsWithDimensions(protocol.VideoCodecVP9, "libvpx-vp9", 2560, 24_000_000, 60, true), " ")
	if !strings.Contains(vp9Sharp60, "-tune-content default") {
		t.Fatalf("VP9 4:4:4 60fps must use -tune-content default: %s", vp9Sharp60)
	}
	vp9Gaming60 := strings.Join(videoEncoderArgsWithDimensions(protocol.VideoCodecVP9, "libvpx-vp9", 2560, 24_000_000, 60, false), " ")
	if !strings.Contains(vp9Gaming60, "-tune-content default") {
		t.Fatalf("VP9 4:2:0 60fps must use -tune-content default: %s", vp9Gaming60)
	}
}

func TestChallengerInputQueueRelativeMouseCoalescingAndSaturation(t *testing.T) {
	// 1. Consecutive relative moves (mixing KindMouseMove and Type=="mouse", Action=="move",
	// Relative==true) must sum DX/DY and preserve lastX/lastY for releaseAll() (never 0,0).
	done := make(chan struct{})
	q := newInputQueue(done)

	q.push(input.Event{Type: "mouse", Action: "move", X: 0.73, Y: 0.29})
	q.push(input.Event{Type: "mouse", Action: "down", Button: "left", X: 0.73, Y: 0.29})
	q.push(input.Event{Kind: input.KindMouseMove, Relative: true, DX: 12.5, DY: -4.0, Seq: 10})
	q.push(input.Event{Kind: input.KindMouseMove, Relative: true, DX: -2.5, DY: 9.0, Seq: 11})
	q.push(input.Event{Type: "mouse", Action: "move", Relative: true, DX: 5.0, DY: 1.5, Seq: 12})

	var mu sync.Mutex
	var got []input.Event
	allHandled := make(chan struct{})
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		q.run(func(ev input.Event) {
			mu.Lock()
			got = append(got, ev)
			n := len(got)
			mu.Unlock()
			if n == 3 {
				close(allHandled)
			}
		})
	}()

	select {
	case <-allHandled:
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for coalesced relative mouse events")
	}
	close(done)
	select {
	case <-workerDone:
	case <-time.After(time.Second):
		t.Fatal("inputQueue worker did not exit on done")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(got) != 4 {
		t.Fatalf("got %d events, want 4 (abs move, down, summed rel move, releaseAll up): %+v", len(got), got)
	}
	rel := got[2]
	if !rel.Relative || rel.DX != 15.0 || rel.DY != 6.5 || rel.Seq != 12 {
		t.Fatalf("coalesced relative move = %+v, want DX=15.0 DY=6.5 Seq=12", rel)
	}
	relUp := got[3]
	if relUp.Type != "mouse" || relUp.Action != "up" || relUp.Button != "left" {
		t.Fatalf("releaseAll event = %+v, want mouse up left", relUp)
	}
	if relUp.X != 0.73 || relUp.Y != 0.29 {
		t.Fatalf("releaseAll corrupted lastX/lastY to (%.3f, %.3f), want (0.73, 0.29)", relUp.X, relUp.Y)
	}

	// 2. Mixed absolute + relative moves under queue saturation (dropOldestMoveLocked):
	// oldest absolute move is dropped first; when only relative moves exist across non-adjacent
	// slots, DX/DY deltas merge into the next relative move rather than being lost.
	done2 := make(chan struct{})
	defer close(done2)
	q2 := newInputQueue(done2)
	q2.push(input.Event{Type: "mouse", Action: "move", X: 0.1, Y: 0.1})
	q2.push(input.Event{Kind: input.KindMouseMove, Relative: true, DX: 7, DY: -3, Seq: 1})
	q2.push(input.Event{Type: "key", Action: "down", Key: "w"})
	q2.push(input.Event{Kind: input.KindMouseMove, Relative: true, DX: 5, DY: 8, Seq: 2})
	for len(q2.items) < maxQueuedInputEvents {
		q2.push(input.Event{Type: "key", Action: "down", Key: "a"})
	}
	// Overflow 1: drops oldest absolute move (0.1, 0.1), keeping both relative moves intact.
	q2.push(input.Event{Type: "key", Action: "up", Key: "w"})

	// Overflow 2: no absolute moves left -> merges oldest relative (DX=7, DY=-3) into next (DX=5, DY=8).
	q2.push(input.Event{Type: "key", Action: "up", Key: "a"})

	var sumDX, sumDY float64
	var absMoves, upKeys int
	for {
		ev, ok := q2.pop()
		if !ok {
			break
		}
		if isMouseMoveEvent(ev) {
			if ev.Relative {
				sumDX += ev.DX
				sumDY += ev.DY
			} else {
				absMoves++
			}
		}
		if ev.Type == "key" && ev.Action == "up" {
			upKeys++
		}
	}
	if absMoves != 0 {
		t.Fatalf("absMoves remaining after saturation = %d, want 0", absMoves)
	}
	if sumDX != 12 || sumDY != 5 {
		t.Fatalf("summed relative deltas after dropOldestMoveLocked = (%.1f, %.1f), want (12, 5)", sumDX, sumDY)
	}
	if upKeys != 2 {
		t.Fatalf("release upKeys = %d, want 2", upKeys)
	}
}

func TestChallengerRouteBNoFFmpegForH264HEVCAndNativeFallback(t *testing.T) {
	for _, codec := range []protocol.VideoCodec{protocol.VideoCodecH264, protocol.VideoCodecHEVC} {
		if args := videoRawStdinArgsWithRelayCap("bgra", 1920, 1080, codec, "h264_nvenc", 1920, 1080, 60, false, false, 100, 12000, 0, false); strings.Contains(strings.Join(args, " "), "-c:v") {
			t.Fatalf("videoRawStdinArgs emitted encoder flag for %s: %v", codec, args)
		}
		if args := videoY4MStdinArgsWithRelayCap(codec, "hevc_videotoolbox", 1920, 1080, 60, false, false, 100, 12000, 0, false); strings.Contains(strings.Join(args, " "), "-c:v") {
			t.Fatalf("videoY4MStdinArgs emitted encoder flag for %s: %v", codec, args)
		}
	}

	// Native H.264/HEVC unavailability on rtpVideoLoop returns ErrNativeUnavailable without spawning FFmpeg,
	// and fallbackVideoFrom transitions cleanly to AV1 -> VP9 -> VP8.
	t.Setenv("DESKPEER_MEDIA_NATIVE", "0")
	track, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH265}, "video", "deskpeer")
	if err != nil {
		t.Fatalf("NewTrackLocalStaticRTP: %v", err)
	}
	s := newMonitorTestSession([]capture.Monitor{
		{ID: 0, Bounds: image.Rect(0, 0, 1920, 1080), RefreshRate: 60, Primary: true},
	})
	s.agent.log = slog.New(slog.NewTextHandler(io.Discard, nil))
	s.ffmpegPath = "/nonexistent/ffmpeg-must-not-run"
	s.videoTracks = map[protocol.VideoCodec]*webrtc.TrackLocalStaticRTP{
		protocol.VideoCodecHEVC: track,
	}
	s.videoPacketizers = map[protocol.VideoCodec]*videostream.Packetizer{}
	s.videoCodecs = []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecAV1, protocol.VideoCodecVP9}
	s.setVideoCodec(protocol.VideoCodecHEVC)
	s.applyVideoSettings(&protocol.VideoSettings{Width: 1920, Height: 1080, FPS: 60, Codec: protocol.VideoCodecHEVC})
	s.drainVideoChanged()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	runErr := s.rtpVideoLoop(ctx, protocol.VideoCodecHEVC)
	if !errors.Is(runErr, media.ErrNativeUnavailable) {
		t.Fatalf("rtpVideoLoop(HEVC) with native disabled = %v, want ErrNativeUnavailable", runErr)
	}
	if !s.fallbackVideoFrom(protocol.VideoCodecHEVC, runErr.Error(), "") {
		t.Fatal("fallbackVideoFrom(HEVC) returned false, want fallback to AV1")
	}
	if got := s.currentVideoCodec(); got != protocol.VideoCodecAV1 {
		t.Fatalf("codec after HEVC native unavailability fallback = %s, want av1", got)
	}
}

type mockDynamicVideoEncoder struct {
	mu           sync.Mutex
	bitrates     []int64
	intraPeriods []int
	idrCount     atomic.Int32
	closed       atomic.Bool
}

func (m *mockDynamicVideoEncoder) Backend() string { return "mock-native" }
func (m *mockDynamicVideoEncoder) Encode(context.Context, media.FrameSurface) (media.EncodedPacket, error) {
	return media.EncodedPacket{}, nil
}
func (m *mockDynamicVideoEncoder) SetBitrate(bps int64) error {
	m.mu.Lock()
	m.bitrates = append(m.bitrates, bps)
	m.mu.Unlock()
	return nil
}
func (m *mockDynamicVideoEncoder) ForceIDR() error {
	m.idrCount.Add(1)
	return nil
}
func (m *mockDynamicVideoEncoder) SetIntraRefresh(periodFrames int) error {
	m.mu.Lock()
	m.intraPeriods = append(m.intraPeriods, periodFrames)
	m.mu.Unlock()
	return nil
}
func (m *mockDynamicVideoEncoder) Close() error {
	m.closed.Store(true)
	return nil
}

func TestChallengerNativeVideoControlConcurrentRace(t *testing.T) {
	s := newMonitorTestSession([]capture.Monitor{
		{ID: 0, Bounds: image.Rect(0, 0, 1920, 1080), RefreshRate: 60, Primary: true},
	})
	s.monitorID.Store(0)
	s.videoBitrateScale.Store(100)
	s.setVideoCodec(protocol.VideoCodecHEVC)
	s.applyVideoSettings(&protocol.VideoSettings{Width: 1920, Height: 1080, FPS: 60, Codec: protocol.VideoCodecHEVC})
	s.drainVideoChanged()
	s.drainVideoChanged()

	fp, ok := s.currentVideoEncoderFingerprint()
	if !ok {
		t.Fatal("expected valid initial fingerprint")
	}

	enc := &mockDynamicVideoEncoder{}
	var lastPacerBps atomic.Int64
	s.nativeCtrl.setActive(enc, fp, 120, func(bps int64) {
		lastPacerBps.Store(bps)
	})

	// Dynamic bitrate / IntraRefresh / ForceIDR must execute with zero encoder restart (videoChanged empty).
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 40; i++ {
				_ = s.setNativeBitrate(int64(8_000_000 + id*500_000 + i*10_000))
				_ = s.setNativeIntraRefresh(60 + i%4)
				_ = s.forceNativeIDR()
				s.requestUrgentVideoReconfigure()
			}
		}(g)
	}
	wg.Wait()

	select {
	case <-s.videoChanged:
		t.Fatal("dynamic native controls triggered an encoder process restart via videoChanged")
	default:
	}
	if enc.idrCount.Load() < 160 {
		t.Fatalf("ForceIDR count = %d, want >= 160", enc.idrCount.Load())
	}
	if lastPacerBps.Load() <= 0 {
		t.Fatalf("onBitrate callback did not update pacer bitrate: %d", lastPacerBps.Load())
	}

	// Clearing active encoder safely returns ErrNativeUnavailable afterwards.
	s.nativeCtrl.clearActive(enc)
	if err := s.forceNativeIDR(); !errors.Is(err, media.ErrNativeUnavailable) {
		t.Fatalf("forceNativeIDR after clearActive = %v, want ErrNativeUnavailable", err)
	}
	if err := s.setNativeBitrate(10_000_000); !errors.Is(err, media.ErrNativeUnavailable) {
		t.Fatalf("setNativeBitrate after clearActive = %v, want ErrNativeUnavailable", err)
	}
	if err := s.setNativeIntraRefresh(90); !errors.Is(err, media.ErrNativeUnavailable) {
		t.Fatalf("setNativeIntraRefresh after clearActive = %v, want ErrNativeUnavailable", err)
	}
}

type blockingNativeEncoder struct {
	mockDynamicVideoEncoder
	entered    chan struct{}
	release    chan struct{}
	bitrateErr error
}

func (b *blockingNativeEncoder) SetBitrate(bps int64) error {
	if b.entered != nil {
		close(b.entered)
	}
	if b.release != nil {
		<-b.release
	}
	if b.bitrateErr != nil {
		return b.bitrateErr
	}
	return b.mockDynamicVideoEncoder.SetBitrate(bps)
}

func TestCR2NativeVideoControlLockBarrierAndDynamicBitrateSync(t *testing.T) {
	s := newMonitorTestSession([]capture.Monitor{
		{ID: 0, Bounds: image.Rect(0, 0, 1920, 1080), RefreshRate: 60, Primary: true},
	})
	s.monitorID.Store(0)
	s.videoBitrateScale.Store(100)
	s.setVideoCodec(protocol.VideoCodecHEVC)
	s.applyVideoSettings(&protocol.VideoSettings{Width: 1920, Height: 1080, FPS: 60, Codec: protocol.VideoCodecHEVC})
	s.drainVideoChanged()

	fp, ok := s.currentVideoEncoderFingerprint()
	if !ok {
		t.Fatal("expected valid fingerprint")
	}

	// 1. Lock barrier: clearActive(enc) must block until an in-flight SetBitrate completes.
	enc := &blockingNativeEncoder{
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}
	s.nativeCtrl.setActive(enc, fp, 120, nil)

	setDone := make(chan error, 1)
	go func() {
		setDone <- s.setNativeBitrate(6_000_000)
	}()
	<-enc.entered

	clearDone := make(chan struct{})
	go func() {
		s.nativeCtrl.clearActive(enc)
		close(clearDone)
	}()

	select {
	case <-clearDone:
		t.Fatal("clearActive returned while SetBitrate was still in flight (would allow enc.Close UAF)")
	case <-time.After(30 * time.Millisecond):
	}

	close(enc.release)
	if err := <-setDone; err != nil {
		t.Fatalf("setNativeBitrate: %v", err)
	}
	select {
	case <-clearDone:
	case <-time.After(time.Second):
		t.Fatal("clearActive did not unblock after SetBitrate returned")
	}

	// 2. Live fingerprint update & SetBitrate failure propagation.
	failEnc := &blockingNativeEncoder{bitrateErr: errors.New("encoder bitrate unsupported")}
	s.nativeCtrl.setActive(failEnc, fp, 120, nil)
	if err := s.nativeCtrl.setBitrate(5_000_000, nil); err == nil {
		t.Fatal("expected SetBitrate error to propagate")
	}
	liveFP, hasLive := s.nativeCtrl.activeFingerprint()
	if !hasLive || liveFP.bitrateBps != fp.bitrateBps {
		t.Fatalf("failed SetBitrate mutated activeFingerprint: got %d, want %d", liveFP.bitrateBps, fp.bitrateBps)
	}
}

type recordingRelativeInjector struct {
	mu       sync.Mutex
	injected []input.Event
	relMoves [][2]float64
}

func (r *recordingRelativeInjector) Inject(ev input.Event) error {
	r.mu.Lock()
	r.injected = append(r.injected, ev)
	r.mu.Unlock()
	return nil
}

func (r *recordingRelativeInjector) InjectRelativeMouse(dx, dy float64) error {
	r.mu.Lock()
	r.relMoves = append(r.relMoves, [2]float64{dx, dy})
	r.mu.Unlock()
	return nil
}

func TestCR2RelativeMouseClicksNotSwallowedAndOutOfRangeRejected(t *testing.T) {
	inj := &recordingRelativeInjector{}
	s := &liveSession{
		agent:       &agent{injector: inj},
		permissions: protocol.Permissions{Screen: true, Mouse: true, Keyboard: true},
		done:        make(chan struct{}),
	}

	// Relative mouse move routes to InjectRelativeMouse.
	s.dispatchQueuedInput(input.Event{Kind: input.KindMouseMove, Relative: true, DX: 10, DY: -5})
	// Relative mouse clicks and wheel must NOT be swallowed by InjectRelativeMouse; they go to Inject().
	s.dispatchQueuedInput(input.Event{Type: "mouse", Action: "down", Button: "left", Relative: true})
	s.dispatchQueuedInput(input.Event{Type: "mouse", Action: "up", Button: "left", Relative: true})
	s.dispatchQueuedInput(input.Event{Type: "mouse", Action: "wheel", Relative: true, Delta: 120})

	inj.mu.Lock()
	if len(inj.relMoves) != 1 || inj.relMoves[0] != [2]float64{10, -5} {
		inj.mu.Unlock()
		t.Fatalf("relMoves = %v, want [[10 -5]]", inj.relMoves)
	}
	if len(inj.injected) != 3 ||
		inj.injected[0].Action != "down" || !inj.injected[0].Relative ||
		inj.injected[1].Action != "up" || !inj.injected[1].Relative ||
		inj.injected[2].Action != "wheel" || !inj.injected[2].Relative {
		inj.mu.Unlock()
		t.Fatalf("relative click/wheel events were swallowed or mutated: %+v", inj.injected)
	}
	inj.mu.Unlock()

	// Out-of-range relative delta on input channel must be rejected before entering inputQueue.
	s.inputQueue = newInputQueue(s.done)
	s.handleInputChannelMessage([]byte(`{"type":"mouse","action":"move","relative":true,"dx":99999,"dy":0}`))
	if ev, ok := s.inputQueue.pop(); ok {
		t.Fatalf("out-of-range relative mouse event was enqueued: %+v", ev)
	}
}

func TestCR2MonotonicFECFrameIDAndHEVCMainBaselineAndGamepadCap(t *testing.T) {
	// 1. Monotonic fecFrameID across restarts.
	s := &liveSession{}
	id1 := s.nextFECFrameID()
	id2 := s.nextFECFrameID()
	if id1 != 1 || id2 != 2 {
		t.Fatalf("nextFECFrameID = (%d, %d), want (1, 2)", id1, id2)
	}
	s.fecFrameID.Store(0xFFFF)
	if wrapped := s.nextFECFrameID(); wrapped != 0 {
		t.Fatalf("nextFECFrameID wrap = %d, want 0", wrapped)
	}

	// 2. HEVC SDP fmtp preserves profile-id=1 (Main 4:2:0) as baseline unless 4:4:4 is requested.
	caps444 := &protocol.VideoCodecCapabilities{HEVC444: true, H264High: true}
	if got := negotiatedVideoTrackFmtp(protocol.VideoCodecHEVC, caps444, caps444, true, true, false); got != session.HEVCMainFmtp {
		t.Fatalf("default HEVC fmtp = %q, want %q (profile-id=1 baseline)", got, session.HEVCMainFmtp)
	}
	if got := negotiatedVideoTrackFmtp(protocol.VideoCodecHEVC, caps444, caps444, true, true, true); got != session.HEVC444Fmtp {
		t.Fatalf("explicit 4:4:4 HEVC fmtp = %q, want %q (profile-id=4)", got, session.HEVC444Fmtp)
	}
	if got := negotiatedVideoTrackFmtp(protocol.VideoCodecH264, caps444, caps444, true, true, false); got != session.H264HighFmtp {
		t.Fatalf("H264 High fmtp = %q, want %q", got, session.H264HighFmtp)
	}

	// 3. hostVideoCaps().Gamepad is gated on actual platform gamepad injection support.
	a := &agent{}
	hostCaps := a.hostVideoCaps([]protocol.VideoCodec{protocol.VideoCodecVP9})
	if hostCaps.Gamepad != input.GamepadInjectionSupported() {
		t.Fatalf("hostVideoCaps().Gamepad = %v, want %v", hostCaps.Gamepad, input.GamepadInjectionSupported())
	}
}

package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"io"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/pion/rtp"

	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/protocol"
)

// --- P0-5 & P0-6 tests ---

func TestVideoPLIIntervalTightensWhenWaitingForKeyframe(t *testing.T) {
	if got := videoPLIInterval(true); got != 1050*time.Millisecond {
		t.Fatalf("videoPLIInterval(true) = %s, want 1050ms", got)
	}
	if got := videoPLIInterval(false); got != videoPeriodicPLIInterval {
		t.Fatalf("videoPLIInterval(false) = %s, want %s", got, videoPeriodicPLIInterval)
	}
}

func TestIndependentWatchdogCancelsWhenStdinWriteBlocks(t *testing.T) {
	// Pipe with no reader: after the small pipe buffer fills, stdin.Write blocks forever.
	pr, pw := io.Pipe()
	defer pr.Close()
	defer pw.Close()

	// Drain only the 32-byte IVF header so newVideoIVFWriter returns cleanly, then stop reading.
	headerDone := make(chan struct{})
	go func() {
		var hdr [ivfFileHeaderSize]byte
		_, _ = io.ReadFull(pr, hdr[:])
		close(headerDone)
	}()

	writer, err := newVideoIVFWriter(pw, protocol.VideoCodecVP8, 640, 360)
	if err != nil {
		t.Fatalf("newVideoIVFWriter: %v", err)
	}
	<-headerDone

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var counters videoFeedCounters
	counters.waitingForKeyframe.Store(false)
	queue := make(chan queuedIVFFrame, 2)

	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		runVideoIVFStdinWriter(ctx, writer, queue, func(err error) {
			counters.setErr(err)
			cancel()
		})
	}()

	var pliCount atomic.Int32
	watchdogDone := make(chan struct{})
	go func() {
		defer close(watchdogDone)
		runVideoDecoderWatchdog(ctx, &counters, videoWatchdogConfig{
			hardware:           true,
			tickInterval:       15 * time.Millisecond,
			startupTimeout:     80 * time.Millisecond,
			outputTimeout:      200 * time.Millisecond,
			pliWaitingInterval: 30 * time.Millisecond,
			pliIdleInterval:    60 * time.Millisecond,
			firstFrameReady:    func() bool { return false },
			renderedCount:      func() int64 { return 0 },
			requestPLI:         func() { pliCount.Add(1) },
			cancel: func() {
				cancel()
				_ = pw.Close()
			},
		})
	}()

	// Enqueue 5 frames: frame 1 blocks inside pw.Write (unbuffered io.Pipe),
	// frames 2..3 fill the bounded queue, frames 4..5 overflow and drop without blocking!
	dropped := 0
	for i := 0; i < 5; i++ {
		bp := acquireIVFFrameBuf()
		*bp = append(*bp, make([]byte, 128)...)
		counters.noteFrameSubmitted(time.Now())
		if enqueueIVFFrame(queue, queuedIVFFrame{buf: bp, isKeyframe: i == 0}) {
			dropped++
		}
		if i == 0 {
			// Give writer goroutine a moment to dequeue frame 0 and block in pw.Write.
			time.Sleep(10 * time.Millisecond)
		}
	}
	if dropped == 0 {
		t.Fatal("expected bounded queue overflow to drop non-keyframes instead of blocking")
	}

	select {
	case <-watchdogDone:
	case <-time.After(2 * time.Second):
		t.Fatal("independent stall watchdog deadlocked when stdin.Write blocked")
	}
	if ctx.Err() == nil {
		t.Fatal("expected watchdog to cancel context on startup stall")
	}
	if err := counters.err(); err == nil || !strings.Contains(err.Error(), "hardware decoder produced no output") {
		t.Fatalf("stall err = %v, want hardware startup stall error", err)
	}
	close(queue)
	select {
	case <-writerDone:
	case <-time.After(2 * time.Second):
		t.Fatal("stdin writer goroutine did not exit after cancel + pipe close")
	}
}

func TestEnqueueIVFFrameOverflowDropsNonKeyframeAndPreservesKeyframe(t *testing.T) {
	queue := make(chan queuedIVFFrame, 2)
	makeBuf := func(tag byte) *[]byte {
		bp := acquireIVFFrameBuf()
		*bp = append(*bp, tag)
		return bp
	}

	if enqueueIVFFrame(queue, queuedIVFFrame{buf: makeBuf(1), isKeyframe: false}) {
		t.Fatal("unexpected drop on empty queue")
	}
	if enqueueIVFFrame(queue, queuedIVFFrame{buf: makeBuf(2), isKeyframe: false}) {
		t.Fatal("unexpected drop on non-full queue")
	}
	// Full queue + non-keyframe -> dropped (returns true).
	if !enqueueIVFFrame(queue, queuedIVFFrame{buf: makeBuf(3), isKeyframe: false}) {
		t.Fatal("expected non-keyframe to drop when queue is full")
	}
	// Full queue + keyframe -> evicts stale queued frames and enqueues the fresh keyframe.
	if enqueueIVFFrame(queue, queuedIVFFrame{buf: makeBuf(9), isKeyframe: true}) {
		t.Fatal("expected incoming keyframe not to report non-keyframe drop")
	}
	if len(queue) != 1 {
		t.Fatalf("queue len after keyframe eviction = %d, want 1", len(queue))
	}
	got := <-queue
	if !got.isKeyframe || (*got.buf)[0] != 9 {
		t.Fatalf("queued frame = (key=%v tag=%d), want keyframe tag=9", got.isKeyframe, (*got.buf)[0])
	}
	releaseIVFFrameBuf(got.buf)
}

func TestWatchdogColdStartPLIRetriesFasterBeforeFirstFrame(t *testing.T) {
	// Before the first decoded frame arrives, waiting PLIs retry every 500 ms so
	// an initial PLI that raced ahead of the host's Frame #0 recovers promptly.
	if got := videoWatchdogPLIInterval(true, false, false, videoKeyframeRetryPLIInterval, videoPeriodicPLIInterval); got != videoColdStartPLIInterval {
		t.Fatalf("cold-start waiting PLI interval = %s, want %s", got, videoColdStartPLIInterval)
	}
	// Once the first frame is ready, steady-state waiting reverts to 1050 ms.
	if got := videoWatchdogPLIInterval(true, true, false, videoKeyframeRetryPLIInterval, videoPeriodicPLIInterval); got != videoKeyframeRetryPLIInterval {
		t.Fatalf("steady waiting PLI interval = %s, want %s", got, videoKeyframeRetryPLIInterval)
	}
	// Explicit custom waiting interval overrides cold-start shorthand.
	if got := videoWatchdogPLIInterval(true, false, true, 30*time.Millisecond, videoPeriodicPLIInterval); got != 30*time.Millisecond {
		t.Fatalf("custom waiting PLI interval = %s, want 30ms", got)
	}
	// Non-waiting falls back to idle periodic PLI interval.
	if got := videoWatchdogPLIInterval(false, true, false, videoKeyframeRetryPLIInterval, videoPeriodicPLIInterval); got != videoPeriodicPLIInterval {
		t.Fatalf("idle PLI interval = %s, want %s", got, videoPeriodicPLIInterval)
	}

	// End-to-end live watchdog loop with default pliWaitingInterval == 0:
	// fires rapidly on videoColdStartPLIInterval before the first frame, then
	// backs off to videoKeyframeRetryPLIInterval once firstFrameReady flips true.
	prevCold := videoColdStartPLIInterval
	prevRetry := videoKeyframeRetryPLIInterval
	videoColdStartPLIInterval = 35 * time.Millisecond
	videoKeyframeRetryPLIInterval = 180 * time.Millisecond
	t.Cleanup(func() {
		videoColdStartPLIInterval = prevCold
		videoKeyframeRetryPLIInterval = prevRetry
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var counters videoFeedCounters
	counters.waitingForKeyframe.Store(true)
	var firstReady atomic.Bool
	var decoded atomic.Int64
	var pliCount atomic.Int32

	done := make(chan struct{})
	go func() {
		defer close(done)
		runVideoDecoderWatchdog(ctx, &counters, videoWatchdogConfig{
			hardware:        true,
			tickInterval:    10 * time.Millisecond,
			startupTimeout:  2 * time.Second,
			outputTimeout:   2 * time.Second,
			pliIdleInterval: 2 * time.Second,
			firstFrameReady: firstReady.Load,
			decodedCount:    decoded.Load,
			requestPLI:      func() { pliCount.Add(1) },
			cancel:          cancel,
		})
	}()

	// Within 135 ms (< 180 ms steady retry interval), cold-start must fire >= 2 PLIs.
	deadline := time.Now().Add(135 * time.Millisecond)
	for time.Now().Before(deadline) {
		if pliCount.Load() >= 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	coldPLIs := pliCount.Load()
	if coldPLIs < 2 {
		t.Fatalf("cold-start watchdog fired %d PLIs within 135ms, want >= 2 (cold=%s steady=%s)",
			coldPLIs, videoColdStartPLIInterval, videoKeyframeRetryPLIInterval)
	}

	// Mark first frame decoded while keeping waiting=true (simulating mid-stream rtp_gap):
	// over the next 110 ms (< 180 ms steady retry), at most 1 PLI may fire (never 3+ at 35ms).
	decoded.Store(1)
	firstReady.Store(true)
	// Wait one tick so the watchdog observes firstReady=true and settles after the last cold PLI.
	time.Sleep(15 * time.Millisecond)
	basePLIs := pliCount.Load()
	time.Sleep(110 * time.Millisecond)
	steadyDelta := pliCount.Load() - basePLIs
	if steadyDelta > 1 {
		t.Fatalf("post-first-frame watchdog fired %d PLIs in 110ms (want <= 1 at %s steady interval)",
			steadyDelta, videoKeyframeRetryPLIInterval)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("watchdog did not exit on cancel")
	}
}

// --- P0-7 & P1-13 tests ---

func TestCompute444PrescaleTargetAvoidsHalveIntoAndHasHysteresis(t *testing.T) {
	// 4K source in 1440x810 1x viewport: shrink = 2.67 >= 1.95 -> prescale to 1440x810.
	w, h, scaled := compute444PrescaleTarget(3840, 2160, 1440, 810, 0, 0, sessionFitContain)
	if !scaled || w != 1440 || h != 810 {
		t.Fatalf("4K->1440x810 = (%dx%d, scaled=%v), want (1440x810, true)", w, h, scaled)
	}
	// Minor resize within 12% hysteresis keeps 1440x810 without restarting FFmpeg.
	w2, h2, scaled2 := compute444PrescaleTarget(3840, 2160, 1500, 844, w, h, sessionFitContain)
	if !scaled2 || w2 != w || h2 != h {
		t.Fatalf("minor resize = (%dx%d, scaled=%v), want stable (%dx%d, true)", w2, h2, scaled2, w, h)
	}
	// Shrink 1.80 (between 1.75 disengage and 1.95 engage) stays prescaled when previously prescaled.
	_, _, scaledHyst := compute444PrescaleTarget(3840, 2160, 2134, 1200, w, h, sessionFitContain)
	if !scaledHyst {
		t.Fatal("expected shrink 1.80 to remain prescaled while > 1.75 disengage hysteresis")
	}
	// Shrink 1.70 <= 1.75 disengages back to native 3840x2160.
	w3, h3, scaled3 := compute444PrescaleTarget(3840, 2160, 2260, 1272, w, h, sessionFitContain)
	if scaled3 || w3 != 3840 || h3 != 2160 {
		t.Fatalf("disengage at shrink 1.70 = (%dx%d, scaled=%v), want native (3840x2160, false)", w3, h3, scaled3)
	}
	// 1:1 native pixel viewing mode never prescales.
	w4, h4, scaled4 := compute444PrescaleTarget(3840, 2160, 1000, 600, w, h, sessionFitActual)
	if scaled4 || w4 != 3840 || h4 != 2160 {
		t.Fatalf("1:1 mode = (%dx%d, scaled=%v), want native (3840x2160, false)", w4, h4, scaled4)
	}
}

func TestVideoDecoderArgs444PrescaleUsesLanczosAndLibaomUsesSlice(t *testing.T) {
	prescaled := strings.Join(videoDecoderArgsForOptions(videoDecoderOptions{
		Codec:       protocol.VideoCodecVP9,
		Width:       3840,
		Height:      2160,
		OutWidth:    1440,
		OutHeight:   810,
		Chroma444:   true,
		UseRawVideo: true,
	}), " ")
	if !strings.Contains(prescaled, "-vf scale=1440:810:flags=lanczos:in_color_matrix=bt709,format=rgba") {
		t.Fatalf("prescaled 4:4:4 args missing lanczos scale: %s", prescaled)
	}

	av1Libaom := strings.Join(videoDecoderArgsForCodec(protocol.VideoCodecAV1, false), " ")
	if !strings.Contains(av1Libaom, "-thread_type slice") || strings.Contains(av1Libaom, "libdav1d") {
		t.Fatalf("AV1 libaom fallback args = %s, want -thread_type slice without libdav1d", av1Libaom)
	}
}

func TestRenderScaleSnapshotAccountsForRetinaDPR(t *testing.T) {
	stubTestLocale(t, "en")

	dpr := 1.0
	cs := &controllerSession{
		bitmap:         ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1920, 1080))),
		displayScaleFn: func() float64 { return dpr },
		displayPanelFn: func() capture.DisplayPanelInfo { return capture.DisplayPanelInfo{} },
	}
	var ctx *ui.Context
	ui.NewTester(func(c *ui.Context) {
		ctx = c
		ui.Image(c, cs.bitmap).Size(1056, 594).Fit(ui.Contain).Bind(&cs.screen)
	}, 1056, 594)

	// 1x display: 1056/1920 = 55%, triggers downscale clarity hint.
	pct1x, drawW1x, drawH1x := cs.renderScaleSnapshot(ctx)
	if pct1x != 55 || drawW1x != 1056 || drawH1x != 594 {
		t.Fatalf("1x scale = (%d%%, %dx%d), want (55%%, 1056x594)", pct1x, drawW1x, drawH1x)
	}
	if hint := cs.clarityDiagnosticHint(pct1x); hint == "" {
		t.Fatal("expected 1x 55% scale to produce clarity hint")
	}

	// 2x Retina display: (1056*2)/1920 = 110%, NO false downscale blur hint!
	dpr = 2.0
	pct2x, drawW2x, drawH2x := cs.renderScaleSnapshot(ctx)
	if pct2x != 110 || drawW2x != 2112 || drawH2x != 1188 {
		t.Fatalf("2x Retina scale = (%d%%, %dx%d), want (110%%, 2112x1188)", pct2x, drawW2x, drawH2x)
	}
	if hint := cs.clarityDiagnosticHint(pct2x); hint != "" {
		t.Fatalf("Retina 2x 110%% scale produced false clarity hint: %q", hint)
	}

	// 1:1 Actual mode reports exact 100% native resolution.
	cs.setFitMode(sessionFitActual)
	pctAct, drawWAct, drawHAct := cs.renderScaleSnapshot(ctx)
	if pctAct != 100 || drawWAct != 1920 || drawHAct != 1080 {
		t.Fatalf("1:1 actual scale = (%d%%, %dx%d), want (100%%, 1920x1080)", pctAct, drawWAct, drawHAct)
	}
}

func TestActualFitModeMappingAndUIOptionsIn12TAndN4(t *testing.T) {
	// Retina 2x: 1920x1080 remote renders at 960x540 DIPs centered in 1200x800 stage.
	cs := &controllerSession{
		bitmap:         ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1920, 1080))),
		fitMode:        sessionFitActual,
		actualPanX:     0.5,
		actualPanY:     0.5,
		displayScaleFn: func() float64 { return 2.0 },
	}
	var ctx *ui.Context
	ui.NewTester(func(c *ui.Context) {
		ctx = c
		cs.renderVideoStageImage(c, false)
	}, 1200, 800)

	// Center (600, 400) maps to (0.5, 0.5) inside.
	nx, ny, inside, ok := cs.normalizedBounds(ctx, 600, 400)
	if !ok || !inside || math.Abs(nx-0.5) > 0.002 || math.Abs(ny-0.5) > 0.002 {
		t.Fatalf("1:1 center = (%.3f, %.3f, inside=%v, ok=%v), want (0.5, 0.5, true, true)", nx, ny, inside, ok)
	}
	// Margin outside 960x540 centered box (left offset = 120): x=50 is outside.
	if _, _, insideMargin, okMargin := cs.normalizedBounds(ctx, 50, 400); !okMargin || insideMargin {
		t.Fatalf("1:1 margin x=50 got inside=%v ok=%v, want false/true", insideMargin, okMargin)
	}

	// Verify 1:1 option appears in both 12T and N4 Display popovers.
	for _, preset := range []string{PresetID12T, PresetIDN4} {
		t.Run(preset, func(t *testing.T) {
			a := newTestWorkbenchApp(t, "en")
			a.accountPrefs.ThemePreset = preset
			s := &controllerSession{
				app:                a,
				id:                 "sess-fit-1to1",
				targetName:         "Studio",
				bitmap:             ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1920, 1080))),
				displayPopoverOpen: true,
				permissions:        protocol.AllPermissions(),
				done:               make(chan struct{}),
			}
			s.firstFrameReady.Store(true)
			a.session = s
			a.sessions = []*controllerSession{s}
			tt := ui.NewTester(a.sessionView, 1280, 800)
			if !tt.HasText("1:1") {
				t.Fatalf("%s display popover missing 1:1 scaling option", preset)
			}
		})
	}
}

// --- P1-9 & P2-5 tests ---

func TestN4SessionStateCacheStaysActiveWithOpenPopovers(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	a := newSettingsTestApp(appearanceDark)
	a.user.ID = ""
	a.accountPrefs.ThemePreset = PresetIDN4

	cs := &controllerSession{
		app:                    a,
		targetName:             "Studio-Mac",
		bitmap:                 ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1280, 720))),
		monitors:               []protocol.MonitorInfo{{ID: 0, Width: 1920, Height: 1080, RefreshRate: 60, Primary: true}},
		resolutionPresets:      []protocol.ResolutionPreset{{Name: "Native", Width: 1920, Height: 1080}},
		videoFPSIndex:          1,
		videoCodecChoices:      []protocol.VideoCodec{protocol.VideoCodecAuto, protocol.VideoCodecVP9},
		activeVideoCodec:       protocol.VideoCodecVP9,
		videoFree:              make(chan []byte, 4),
		permissions:            protocol.AllPermissions(),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
		startedAt:              time.Now(),
	}
	cs.firstFrameReady.Store(true)
	fakeNow := time.Unix(1_700_000_000, 0)
	cs.n4Cache.nowFn = func() time.Time { return fakeNow }
	a.session = cs

	sessTT := ui.NewTester(a.renderN4SessionView, 1280, 800)

	for _, pop := range []string{"display", "audio", "actions"} {
		cs.closeAllSessionPopovers()
		switch pop {
		case "display":
			cs.displayPopoverOpen = true
		case "audio":
			cs.audioPopoverOpen = true
		case "actions":
			cs.actionsPopoverOpen = true
		}
		cs.markUIStateDirty()
		sessTT.Frame()
		buildsAfterOpen := cs.n4Cache.builds

		// 6 video-only frames within a 100ms window while popover is open must hit cache (0 rebuilds!).
		for i := 0; i < 6; i++ {
			fakeNow = fakeNow.Add(16 * time.Millisecond)
			buf := make([]byte, 6)
			buf[0] = byte(i + 1)
			cs.stageVideoFrame(&decodedVideoFrame{
				image: &ui.YUVImage{
					Format:  ui.NV12,
					Width:   2,
					Height:  2,
					Planes:  [3][]byte{buf[:4], buf[4:], nil},
					Strides: [3]int{2, 2, 0},
					Matrix:  ui.BT709,
				},
				buffer: buf,
			}, "", nil)
			sessTT.Frame()
		}
		if cs.n4Cache.builds != buildsAfterOpen {
			t.Fatalf("popover=%s bypassed N4 cache on video frames: builds=%d, want %d", pop, cs.n4Cache.builds, buildsAfterOpen)
		}

		// 1Hz telemetry tick invalidates cache once.
		cs.telemetryVersion.Add(1)
		sessTT.Frame()
		if cs.n4Cache.builds != buildsAfterOpen+1 {
			t.Fatalf("popover=%s did not rebuild on 1Hz telemetryVersion bump: builds=%d, want %d", pop, cs.n4Cache.builds, buildsAfterOpen+1)
		}
	}
}

func TestN4DiagnosticsShowsActiveCodecAnd444InsteadOfAuto(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	a := newSettingsTestApp(appearanceLight)
	a.accountPrefs.ThemePreset = PresetIDN4
	cs := &controllerSession{
		app:               a,
		id:                "sess-codec-diag",
		targetName:        "Workstation",
		bitmap:            ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1920, 1080))),
		videoCodecChoices: []protocol.VideoCodec{protocol.VideoCodecAuto, protocol.VideoCodecAV1, protocol.VideoCodecVP9},
		videoCodecIndex:   0, // Preference = AUTO
		activeVideoCodec:  protocol.VideoCodecVP9,
		done:              make(chan struct{}),
	}
	cs.firstFrameReady.Store(true)
	cs.videoChroma444Active.Store(true)
	cs.diagnosticsOpen.Store(true)
	a.session = cs

	tt := ui.NewTester(a.renderN4SessionView, 1280, 800)
	if !tt.HasText("VP9 4:4:4") {
		t.Fatalf("N4 diagnostics drawer should show active codec 'VP9 4:4:4', texts=%v", tt.Texts())
	}
	if md := cs.diagnosticsMarkdownReport(); !strings.Contains(md, "**Active Codec**: `VP9 4:4:4`") {
		t.Fatalf("markdown report missing active 4:4:4 codec:\n%s", md)
	}
}

// --- P1-10 tests ---

func TestVideoPlayoutPacerIdleZeroDelayJitterSmoothAndBoundedDrop(t *testing.T) {
	var pacer videoPlayoutPacer
	t0 := time.Unix(1_700_000_000, 0)

	f := func(tag byte) *decodedVideoFrame {
		return &decodedVideoFrame{buffer: []byte{tag}}
	}

	// 1. First frame after idle -> immediate 0-delay emit.
	if dropped := pacer.push(f(1)); dropped != nil {
		t.Fatalf("unexpected drop on first push: %v", dropped)
	}
	if ready, wait := pacer.nextAction(t0, 60, false); !ready || wait != 0 {
		t.Fatalf("idle first frame = (ready=%v, wait=%s), want (true, 0)", ready, wait)
	}
	if got := pacer.pop(t0); got == nil || got.buffer[0] != 1 {
		t.Fatalf("first pop = %v, want tag 1", got)
	}

	// 2a. Single newest frame with NO pending unconsumed frame -> immediate 0-delay emit (no artificial lag!).
	tBurst := t0.Add(2 * time.Millisecond)
	if dropped := pacer.push(f(2)); dropped != nil {
		t.Fatalf("unexpected drop on frame 2: %v", dropped)
	}
	if ready, wait := pacer.nextAction(tBurst, 60, false); !ready || wait != 0 {
		t.Fatalf("single newest frame with pending==nil = (ready=%v, wait=%s), want immediate (true, 0)", ready, wait)
	}

	// 2b. Single frame while prior frame is STILL pending in videoPresent.pending -> waits for frameConsumed (ready=false, wait=0) instead of beat-frequency clobbering!
	ready, wait := pacer.nextAction(tBurst, 60, true)
	if ready || wait != 0 {
		t.Fatalf("2ms burst frame with pending!=nil (depth=1) = (ready=%v, wait=%s), want (false, 0) for VSync handshake", ready, wait)
	}

	// 3. Third frame queues up to cap 2 -> paced even if pending==nil; fourth frame drops oldest (tag 2) keeping [3, 4].
	if dropped := pacer.push(f(3)); dropped != nil {
		t.Fatalf("unexpected drop at depth 2: %v", dropped)
	}
	if ready2, wait2 := pacer.nextAction(tBurst, 60, false); ready2 || wait2 <= 0 {
		t.Fatalf("burst depth 2 = (ready=%v, wait=%s), want paced wait > 0", ready2, wait2)
	}
	dropped := pacer.push(f(4))
	if dropped == nil || dropped.buffer[0] != 2 {
		t.Fatalf("overflow dropped = %v, want oldest tag 2", dropped)
	}
	if pacer.len() != 2 {
		t.Fatalf("pacer len = %d, want bounded 2", pacer.len())
	}

	// 4. After >= 2 frame intervals of idle, presentation is immediately 0-delay again.
	tIdle := t0.Add(40 * time.Millisecond)
	if ready, wait := pacer.nextAction(tIdle, 60, true); !ready || wait != 0 {
		t.Fatalf("idle wakeup = (ready=%v, wait=%s), want (true, 0)", ready, wait)
	}
	if got := pacer.pop(tIdle); got == nil || got.buffer[0] != 3 {
		t.Fatalf("pop after overflow = %v, want tag 3", got)
	}
}

func TestFormatVideoStreamStatusReportsPresentedAndDecodedFPS(t *testing.T) {
	if got := formatVideoStreamStatus(protocol.VideoCodecVP9, true, 60, 60, 1920, 1080); got != "VP9 4:4:4 stream: 60 fps · 1920x1080" {
		t.Fatalf("matching FPS status = %q", got)
	}
	if got := formatVideoStreamStatus(protocol.VideoCodecAV1, false, 41, 60, 2560, 1440); got != "AV1 stream: 41 fps (dec 60) · 2560x1440" {
		t.Fatalf("dropped FPS status = %q", got)
	}
}

// --- P1-11 & P1-12 tests ---

func TestPointerSeqNeverInvertsBetweenHoverAndClickUnderConcurrency(t *testing.T) {
	done := make(chan struct{})
	defer close(done)

	var mu sync.Mutex
	var events []input.Event
	inHoverSend := make(chan struct{}, 1)
	releaseHoverSend := make(chan struct{})

	cs := &controllerSession{
		permissions: protocol.AllPermissions(),
		done:        done,
		inputSender: func(ev input.Event) {
			if ev.Action == "move" {
				select {
				case inHoverSend <- struct{}{}:
					// Hold right after pointerSendLoop unlocked pointerMu to force the exact race window!
					<-releaseHoverSend
				default:
				}
			}
			mu.Lock()
			events = append(events, ev)
			mu.Unlock()
		},
	}
	cs.remoteVideoWidth.Store(1920)
	cs.remoteVideoHeight.Store(1080)

	// Trigger hover move; wait until pointerSendLoop has popped it & unlocked pointerMu.
	cs.queuePointerMove(0.10, 0.10)
	select {
	case <-inHoverSend:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for pointerSendLoop to enter sendInput")
	}

	// While stale hover move is paused after unlocking pointerMu, UI thread handles click!
	downSeq := cs.cancelPendingPointerMoveWithSeq()
	cs.sendInput(input.Event{Type: "mouse", Action: "down", X: 0.80, Y: 0.80, Button: "left", Seq: downSeq})
	close(releaseHoverSend)

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(events)
		mu.Unlock()
		if n >= 2 {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}

	mu.Lock()
	defer mu.Unlock()
	var hoverEv, clickEv *input.Event
	for i := range events {
		switch events[i].Action {
		case "move":
			hoverEv = &events[i]
		case "down":
			clickEv = &events[i]
		}
	}
	if hoverEv == nil || clickEv == nil {
		t.Fatalf("expected both move and down events, got %+v", events)
	}
	if hoverEv.Seq == 0 || clickEv.Seq == 0 {
		t.Fatalf("missing Seq: hover=%+v click=%+v", hoverEv, clickEv)
	}
	if hoverEv.Seq >= clickEv.Seq {
		t.Fatalf("Seq race inverted order: stale hover Seq=%d >= click Seq=%d", hoverEv.Seq, clickEv.Seq)
	}
}

func TestHandleInputScrollReturnsFalseAndForwardsWheel(t *testing.T) {
	var got []input.Event
	cs := &controllerSession{
		bitmap:      ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1920, 1080))),
		permissions: protocol.AllPermissions(),
		inputReady:  true,
		inputSender: func(ev input.Event) {
			got = append(got, ev)
		},
	}
	cs.inputReadyAtomic.Store(true)
	var ctx *ui.Context
	ui.NewTester(func(c *ui.Context) {
		ctx = c
		ui.Image(c, cs.bitmap).Size(1000, 562).Fit(ui.Contain).Bind(&cs.screen)
	}, 1000, 562)

	// Mock channelsBound false + non-nil Input channel via loopback? No, set channels.Input non-nil.
	cs.inputReadyAtomic.Store(true)
	cs.channelsBound.Store(false)
	// Give inputChannelOpen() a ready channel via a minimal peer channel or direct check.
	// Use a test PeerConnection DataChannel so inputChannelOpen() is true.
	inDC, _, cleanup := newLoopbackPointerChannels(t)
	defer cleanup()
	cs.channels.Input = inDC
	cs.bindAtomicInputChannels()
	cs.setInputReady(true)

	ret := cs.handleInput(ctx, ui.InputEvent{
		Kind:    ui.InputScroll,
		X:       500,
		Y:       280,
		DY:      10,
		Precise: false,
	})
	if ret {
		t.Fatal("handleInput(InputScroll) returned true, want false to avoid 60-120Hz full UI rebuilds")
	}
	if len(got) != 1 || got[0].Type != "mouse" || got[0].Action != "wheel" || got[0].Seq == 0 {
		t.Fatalf("wheel events = %+v, want 1 mouse/wheel with non-zero Seq", got)
	}
}

func TestQueueDragMoveUses250HzCadenceAtHighFPS(t *testing.T) {
	cs := &controllerSession{
		permissions: protocol.AllPermissions(),
		done:        nil, // don't start background loop; inspect ordered queue directly
	}
	cs.remoteVideoWidth.Store(1920)
	cs.remoteVideoHeight.Store(1080)

	// Drive the cadence from an injected clock instead of sleeping: wall-clock
	// sleeps made this assertion fail on loaded macOS runners whenever the gap
	// between two calls overshot the 8ms/60fps window (L-108).
	base := time.Unix(1_700_000_000, 0)
	now := base
	cs.nowFn = func() time.Time { return now }

	// At 120fps, drag cadence is 4ms: two moves 5ms apart both enqueue immediately.
	cs.targetVideoFPSAtomic.Store(120)
	cs.queueDragMove(0.1, 0.5)
	now = base.Add(5 * time.Millisecond)
	cs.queueDragMove(0.2, 0.5)
	cs.pointerMu.Lock()
	pendingHigh := cs.dragState.pending
	cs.pointerMu.Unlock()
	if pendingHigh {
		t.Fatal("at 120fps (4ms cadence), a drag move 5ms later should flush immediately, not stay pending")
	}

	// At 60fps, drag cadence is 8ms: a move 2ms later stays pending in dragState.
	cs.targetVideoFPSAtomic.Store(60)
	now = now.Add(2 * time.Millisecond)
	cs.queueDragMove(0.3, 0.5)
	cs.pointerMu.Lock()
	pending60 := cs.dragState.pending
	cs.pointerMu.Unlock()
	if !pending60 {
		t.Fatal("at 60fps (8ms cadence), a drag move 2ms later should remain pending")
	}
}

// --- P2-2 & P2-4 tests ---

func TestResolveDesktopDecoderBackendForStream444PreservesHardwareMode(t *testing.T) {
	// Under Hardware mode + 4:4:4 chroma, decoder must start directly in software
	// (device="", allowStart=true) without mutating Hardware preference.
	dev, ok := resolveDesktopDecoderBackendForStream("windows", desktopDecoderModeHardware, protocol.VideoCodecVP9, false, true, "", false)
	if !ok || dev != "" {
		t.Fatalf("4:4:4 under Hardware mode = (%q, %v), want (\"\", true)", dev, ok)
	}
	// Non-4:4:4 under Hardware mode without HW device still reports unavailable.
	dev2, ok2 := resolveDesktopDecoderBackendForStream("windows", desktopDecoderModeHardware, protocol.VideoCodecVP9, false, false, "", false)
	if ok2 || dev2 != "" {
		t.Fatalf("4:2:0 under Hardware mode without HW = (%q, %v), want (\"\", false)", dev2, ok2)
	}
}

type countingWriter struct {
	buf    bytes.Buffer
	writes int
}

func (c *countingWriter) Write(p []byte) (int, error) {
	c.writes++
	return c.buf.Write(p)
}

func TestIVFStreamWriter64BitPTSUnwrapAndSingleWrite(t *testing.T) {
	cw := &countingWriter{}
	w, err := newVideoIVFWriter(cw, protocol.VideoCodecVP8, 320, 240)
	if err != nil {
		t.Fatal(err)
	}
	if cw.writes != 1 {
		t.Fatalf("header writes = %d, want 1", cw.writes)
	}

	// Advance in 0x40000000 (~3.31h) steps past the 32-bit wraparound (>13.25h)
	// to prove 64-bit unwrapped PTS never wraps back to 0.
	timestamps := []uint32{0x00000000, 0x40000000, 0x80000000, 0xC0000000, 0x00000BB8}
	for i, ts := range timestamps {
		pkt := &rtp.Packet{
			Header:  rtp.Header{SequenceNumber: uint16(i + 1), Timestamp: ts, Marker: true},
			Payload: []byte{0x10, 0x00, 0x00, 0x9d, 0x01, 0x2a, byte(i)},
		}
		if err := w.WriteRTP(pkt); err != nil {
			t.Fatalf("WriteRTP(%d): %v", i, err)
		}
	}
	if cw.writes != 1+len(timestamps) {
		t.Fatalf("total Write calls = %d, want %d (1 header + 1 per frame)", cw.writes, 1+len(timestamps))
	}

	data := cw.buf.Bytes()
	off := ivfFileHeaderSize
	var gotPTS []uint64
	for i := 0; i < len(timestamps); i++ {
		sz := int(binary.LittleEndian.Uint32(data[off : off+4]))
		pts := binary.LittleEndian.Uint64(data[off+4 : off+12])
		gotPTS = append(gotPTS, pts)
		off += ivfFrameHeaderSize + sz
	}
	wantPTS := []uint64{0, 0x40000000, 0x80000000, 0xC0000000, 0x100000BB8}
	for i, want := range wantPTS {
		if gotPTS[i] != want {
			t.Fatalf("PTS[%d] = %#x, want %#x (all=%v)", i, gotPTS[i], want, gotPTS)
		}
	}
}

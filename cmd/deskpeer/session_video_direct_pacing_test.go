package main

import (
	"context"
	"sync"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/display"
	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestVideoPlayoutPacerDirectDisplayPreventsSubMillisecondClobberAndSmoothsBursts(t *testing.T) {
	var pacer videoPlayoutPacer
	interval := playoutFrameInterval(60) // 16.666ms
	pace := interval * time.Duration(videoPlayoutBurstPacePct) / 100
	t0 := time.Unix(1_700_000_000, 0)
	frame := func(tag byte) *decodedVideoFrame { return &decodedVideoFrame{buffer: []byte{tag}} }

	// 1. First frame on Direct Display presents with 0 delay.
	pacer.push(frame(1))
	if ready, wait := pacer.nextActionForMode(t0, 60, false, true); !ready || wait != 0 {
		t.Fatalf("first Direct Display frame = (ready=%v, wait=%s), want (true, 0)", ready, wait)
	}
	pacer.pop(t0)

	// 2. Back-to-back burst frame arriving 0.5 ms later (e.g. post-NACK/jitter
	// burst on a 240 Hz display where Present(0, 0) returns in 0.2 ms with
	// hasPending=false): MUST be paced until 75% interval (12.5 ms @ 60 fps)
	// instead of immediately overwriting frame 1 before a single scanout.
	pacer.push(frame(2))
	tBurst := t0.Add(500 * time.Microsecond)
	ready, wait := pacer.nextActionForMode(tBurst, 60, false, true)
	if ready || wait <= 0 {
		t.Fatalf("Direct Display 0.5ms burst frame = (ready=%v, wait=%s), want paced wait > 0", ready, wait)
	}
	if diff := (tBurst.Add(wait)).Sub(t0.Add(pace)); diff < -time.Microsecond || diff > time.Microsecond {
		t.Fatalf("Direct Display burst wake target off by %s (want %s after t0)", diff, pace)
	}

	// 3. At 75% interval (12.5 ms), frame 2 becomes ready cleanly.
	if ready, wait := pacer.nextActionForMode(t0.Add(pace), 60, false, true); !ready || wait != 0 {
		t.Fatalf("Direct Display at 75%% interval = (ready=%v, wait=%s), want (true, 0)", ready, wait)
	}
	if got := pacer.pop(t0.Add(pace)); got == nil || got.buffer[0] != 2 {
		t.Fatalf("popped frame = %v, want tag 2", got)
	}

	// 4. Normal on-time frame (16.67 ms later) presents with 0 added delay.
	tOnTime := t0.Add(pace + interval)
	pacer.push(frame(3))
	if ready, wait := pacer.nextActionForMode(tOnTime, 60, false, true); !ready || wait != 0 {
		t.Fatalf("Direct Display on-time frame = (ready=%v, wait=%s), want (true, 0)", ready, wait)
	}
	pacer.pop(tOnTime)

	// 5. Idle wakeup (>= 2*interval) presents immediately with 0 delay.
	tIdle := tOnTime.Add(videoPlayoutIdleMultiples * interval)
	pacer.push(frame(4))
	if ready, wait := pacer.nextActionForMode(tIdle, 60, false, true); !ready || wait != 0 {
		t.Fatalf("Direct Display idle wakeup = (ready=%v, wait=%s), want (true, 0)", ready, wait)
	}
	pacer.pop(tIdle)

	// 6. Legacy MyGo VSync path (directDisplay=false) keeps depth-1 immediate behavior.
	pacer.push(frame(5))
	if ready, wait := pacer.nextActionForMode(tIdle.Add(time.Millisecond), 60, false, false); !ready || wait != 0 {
		t.Fatalf("MyGo VSync path depth-1 = (ready=%v, wait=%s), want (true, 0)", ready, wait)
	}
}

type recordingDirectPresenter struct {
	mu    sync.Mutex
	times []time.Time
	gotCh chan struct{}
}

func (p *recordingDirectPresenter) Init(uintptr, int, int, bool) error { return nil }
func (p *recordingDirectPresenter) PresentSurface(_ context.Context, _ media.DecodedSurface) error {
	p.mu.Lock()
	p.times = append(p.times, time.Now())
	p.mu.Unlock()
	select {
	case p.gotCh <- struct{}{}:
	default:
	}
	return nil
}
func (p *recordingDirectPresenter) PresentBGRA(context.Context, []byte, int, int, int) error {
	return nil
}
func (p *recordingDirectPresenter) SetViewport(int, int, int, int, display.ScaleMode, float64, float64) error {
	return nil
}
func (p *recordingDirectPresenter) SetVisible(bool)        {}
func (p *recordingDirectPresenter) SupportsZeroCopy() bool { return true }
func (p *recordingDirectPresenter) Stats() display.PresenterStats {
	p.mu.Lock()
	n := uint64(len(p.times))
	p.mu.Unlock()
	return display.PresenterStats{Backend: "recording-direct", PresentedFrames: n, ZeroCopyFrames: n}
}
func (p *recordingDirectPresenter) Close() error { return nil }

// TestVideoDisplayLoopDirectDisplayPacesBackToBackBursts verifies the real
// controllerSession.videoDisplayLoop -> tryPresentNativeFastPath seam: when 3
// decoded frames arrive 0.5 ms apart while directDisplayActive() is true, the
// loop paces PresentSurface instead of overwriting earlier frames in <1 ms.
func TestVideoDisplayLoopDirectDisplayPacesBackToBackBursts(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)
	a, _ := makeTestAppWithUpdateQueue(t, appearanceLight)

	pres := &recordingDirectPresenter{gotCh: make(chan struct{}, 8)}
	done := make(chan struct{})
	cs := &controllerSession{
		app:         a,
		id:          "sess-direct-loop-pace",
		permissions: protocol.AllPermissions(),
		done:        done,
		videoFrames: make(chan *decodedVideoFrame, 4),
	}
	cs.firstFrameReady.Store(true)
	cs.targetVideoFPSAtomic.Store(60)
	cs.remoteVideoWidth.Store(1920)
	cs.remoteVideoHeight.Store(1080)
	cs.videoPresent.invalidateFn = func() {}
	cs.presenterBridge.presenter = pres
	cs.presenterBridge.visible = true
	cs.presenterBridge.needsPresent = false
	cs.setDirectDisplayActive(true)
	a.session = cs

	loopDone := make(chan struct{})
	go func() {
		defer close(loopDone)
		cs.videoDisplayLoop()
	}()
	defer func() {
		close(done)
		<-loopDone
	}()

	pushFrame := func(id int) {
		surf := &fakeDecodedSurface{id: id}
		cs.videoFrames <- &decodedVideoFrame{
			nativeSurface: surf,
			onRecycle:     surf.Release,
			sourceWidth:   1920,
			sourceHeight:  1080,
		}
	}

	// Push 3 frames ~1 ms apart (simulating post-NACK burst on 240 Hz display).
	pushFrame(1)
	time.Sleep(time.Millisecond)
	pushFrame(2)
	time.Sleep(time.Millisecond)
	pushFrame(3)

	deadline := time.After(2 * time.Second)
	for received := 0; received < 3; {
		select {
		case <-pres.gotCh:
			received++
		case <-deadline:
			pres.mu.Lock()
			got := len(pres.times)
			pres.mu.Unlock()
			t.Fatalf("timed out waiting for 3 paced Direct Display presents (got %d)", got)
		}
	}

	pres.mu.Lock()
	times := append([]time.Time(nil), pres.times...)
	pres.mu.Unlock()
	if len(times) != 3 {
		t.Fatalf("presented count = %d, want 3", len(times))
	}
	gap1 := times[1].Sub(times[0])
	gap2 := times[2].Sub(times[1])
	// 75% of 16.67ms = 12.5ms; allow OS timer jitter slack while strictly ruling out <1ms clobbering.
	if gap1 < 8*time.Millisecond || gap2 < 8*time.Millisecond {
		t.Fatalf("Direct Display burst was not paced: gap1=%s gap2=%s (want >= 8ms each)", gap1, gap2)
	}
}


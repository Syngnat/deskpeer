package main

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

// The watchdog must exit promptly when the session is done, and must not fire
// before media is connected.
func TestInputChannelWatchdogExitsOnDone(t *testing.T) {
	cs := &controllerSession{done: make(chan struct{})}
	close(cs.done)
	done := make(chan struct{})
	go func() { runInputChannelWatchdog(cs); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("watchdog did not exit after session done")
	}
}

func TestInputChannelWatchdogNoMediaNoRetry(t *testing.T) {
	cs := &controllerSession{done: make(chan struct{})}
	// media never connects; watchdog should tick quietly without touching app (nil).
	go runInputChannelWatchdog(cs)
	time.Sleep(300 * time.Millisecond)
	if cs.app != nil {
		t.Fatal("watchdog must not retry before media is connected")
	}
	close(cs.done)
}

func fastTestWatchdogConfig() inputWatchdogConfig {
	return inputWatchdogConfig{
		tick:          15 * time.Millisecond,
		deadAfter:     35 * time.Millisecond,
		congestedByte: inputCongestedBytes,
		congestedDur:  35 * time.Millisecond,
		pongDeadAfter: 55 * time.Millisecond,
		maxRetries:    watchdogMaxRetries,
		retryBackoff:  10 * time.Millisecond,
	}
}

func makeOpenTestDataChannelPair(t *testing.T, label string) (*webrtc.DataChannel, *webrtc.DataChannel, func()) {
	t.Helper()
	pc1, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection 1: %v", err)
	}
	pc2, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		_ = pc1.Close()
		t.Fatalf("NewPeerConnection 2: %v", err)
	}
	dc1, err := pc1.CreateDataChannel(label, nil)
	if err != nil {
		_ = pc1.Close()
		_ = pc2.Close()
		t.Fatalf("CreateDataChannel: %v", err)
	}
	open1 := make(chan struct{})
	dc1.OnOpen(func() { close(open1) })
	got2 := make(chan *webrtc.DataChannel, 1)
	pc2.OnDataChannel(func(dc *webrtc.DataChannel) {
		dc.OnOpen(func() {
			select {
			case got2 <- dc:
			default:
			}
		})
	})

	offer, err := pc1.CreateOffer(nil)
	if err != nil {
		t.Fatalf("CreateOffer: %v", err)
	}
	gather1 := webrtc.GatheringCompletePromise(pc1)
	if err := pc1.SetLocalDescription(offer); err != nil {
		t.Fatalf("SetLocalDescription 1: %v", err)
	}
	<-gather1
	if err := pc2.SetRemoteDescription(*pc1.LocalDescription()); err != nil {
		t.Fatalf("SetRemoteDescription 2: %v", err)
	}
	answer, err := pc2.CreateAnswer(nil)
	if err != nil {
		t.Fatalf("CreateAnswer: %v", err)
	}
	gather2 := webrtc.GatheringCompletePromise(pc2)
	if err := pc2.SetLocalDescription(answer); err != nil {
		t.Fatalf("SetLocalDescription 2: %v", err)
	}
	<-gather2
	if err := pc1.SetRemoteDescription(*pc2.LocalDescription()); err != nil {
		t.Fatalf("SetRemoteDescription 1: %v", err)
	}

	var dc2 *webrtc.DataChannel
	select {
	case <-open1:
	case <-time.After(5 * time.Second):
		t.Fatal("dc1 did not open")
	}
	select {
	case dc2 = <-got2:
	case <-time.After(5 * time.Second):
		t.Fatal("dc2 did not open")
	}
	cleanup := func() {
		_ = pc1.Close()
		_ = pc2.Close()
	}
	t.Cleanup(cleanup)
	return dc1, dc2, cleanup
}

func TestInputWatchdogTriggersOnNonOpenControlChannelViaUIUpdate(t *testing.T) {
	cfg := fastTestWatchdogConfig()

	inDC, _, _ := makeOpenTestDataChannelPair(t, "input")
	cs := &controllerSession{
		id:   "wd-ctrl-dead",
		done: make(chan struct{}),
	}
	cs.channels.Input = inDC
	cs.inputChAtomic.Store(inDC)
	cs.channelsBound.Store(true)
	// Control channel intentionally nil/non-open while media + input are up.
	cs.mediaConnected.Store(true)

	reconnected := make(chan string, 2)
	cs.watchdogReconnectFn = func(reason string) {
		reconnected <- reason
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		runInputChannelWatchdogWithConfig(cs, cfg)
	}()
	defer func() {
		close(cs.done)
		<-done
	}()

	select {
	case reason := <-reconnected:
		if reason != "control channel dead with media up" {
			t.Fatalf("reconnect reason = %q, want control channel dead with media up", reason)
		}
		if cs.uiStateVersion.Load() == 0 {
			t.Fatal("expected watchdog reconnect to dispatch through updateSessionUI (markUIStateDirty)")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("watchdog failed to reconnect when Control channel was non-open while media flowed")
	}
}

func TestInputWatchdogCatchesSilentFromStartWithoutBreakingLegacyAgents(t *testing.T) {
	cfg := fastTestWatchdogConfig()

	ctrlDC, _, _ := makeOpenTestDataChannelPair(t, "control")
	inDC, _, _ := makeOpenTestDataChannelPair(t, "input")

	// 1) Legacy agent (pre-0.1.16): never answers ControlPing (pongAt == 0),
	//    but DID send normal control messages (lastControlRecvUnixNano > 0).
	//    Watchdog must NOT falsely reconnect.
	legacy := &controllerSession{
		id:   "wd-legacy-ok",
		done: make(chan struct{}),
	}
	legacy.channels.Control = ctrlDC
	legacy.channels.Input = inDC
	legacy.inputChAtomic.Store(inDC)
	legacy.channelsBound.Store(true)
	legacy.mediaConnected.Store(true)
	legacy.lastControlRecvUnixNano.Store(time.Now().UnixNano())

	var legacyRetries atomic.Int32
	legacy.watchdogReconnectFn = func(string) { legacyRetries.Add(1) }

	legacyDone := make(chan struct{})
	go func() {
		defer close(legacyDone)
		runInputChannelWatchdogWithConfig(legacy, cfg)
	}()
	time.Sleep(130 * time.Millisecond)
	close(legacy.done)
	<-legacyDone
	if got := legacyRetries.Load(); got != 0 {
		t.Fatalf("legacy agent with active non-pong control traffic triggered %d reconnects, want 0", got)
	}

	// 2) Wedged-from-start session: pongAt == 0 AND recvAt == 0 while media is up.
	//    Watchdog MUST reconnect once controlPongDeadAfter elapses.
	wedged := &controllerSession{
		id:   "wd-silent-start",
		done: make(chan struct{}),
	}
	wedged.channels.Control = ctrlDC
	wedged.channels.Input = inDC
	wedged.inputChAtomic.Store(inDC)
	wedged.channelsBound.Store(true)
	wedged.mediaConnected.Store(true)

	reconnected := make(chan string, 2)
	wedged.watchdogReconnectFn = func(reason string) { reconnected <- reason }

	wedgedDone := make(chan struct{})
	go func() {
		defer close(wedgedDone)
		runInputChannelWatchdogWithConfig(wedged, cfg)
	}()
	defer func() {
		close(wedged.done)
		<-wedgedDone
	}()

	select {
	case reason := <-reconnected:
		if reason != "control channel silent from start" {
			t.Fatalf("reconnect reason = %q, want control channel silent from start", reason)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("watchdog failed to catch control channel silent from start")
	}
}

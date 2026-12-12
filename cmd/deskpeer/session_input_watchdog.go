package main

import (
	"log"
	"sync/atomic"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

const (
	watchdogTick         = 5 * time.Second
	inputDeadAfter       = 10 * time.Second // input channel not open this long while media is up
	inputCongestedBytes  = 8 << 20          // SCTP buffered-amount that counts as wedged
	inputCongestedAfter  = 10 * time.Second
	controlPongDeadAfter = 25 * time.Second // no pong for this long while media is up
	watchdogMaxRetries   = 3
	watchdogRetryBackoff = 60 * time.Second
)

// runInputChannelWatchdog guards the "picture alive but input and settings
// dead" failure mode: RTP video and the SCTP data channels are independent, so
// a wedged SCTP association leaves video flowing while input events and
// control messages (codec/resolution switches) silently vanish — the
// 2026-12-12 field report "什么设置都没反应，也输入不了，只能看到画面".
//
// Three detectors feed one recovery: fresh WebRTC session.
//  1. the Control channel stops answering pings (catches a half-dead
//     association where ReadyState still reads open);
//  2. the Input channel is not open while media flows;
//  3. a channel's SCTP send buffer stays wedged.
//
// The ping deadline only applies once the peer has answered at least one ping:
// older agents (0.1.15 and earlier) do not know ControlPing and would otherwise
// be treated as dead. Recovery is retried up to watchdogMaxRetries times with
// backoff, because a reconnect can land on a path that dies again.
func runInputChannelWatchdog(cs *controllerSession) {
	if cs == nil {
		return
	}
	var deadSince, congestedSince time.Time
	lastPing := time.Time{}
	var pingInFlight atomic.Bool
	retries := 0
	lastRetry := time.Time{}
	pingCh := make(chan string, 1)
	pingDone := make(chan struct{})
	defer close(pingDone)
	// One dedicated sender: a wedged Send must not freeze the watchdog and
	// must not spawn a goroutine per tick.
	go func() {
		for {
			select {
			case <-pingDone:
				return
			case nonce := <-pingCh:
				control := cs.channels.Control
				if control == nil {
					pingInFlight.Store(false)
					continue
				}
				_ = session.SendControl(control, protocol.ControlMessage{Type: protocol.ControlPing, Message: nonce})
				pingInFlight.Store(false)
			}
		}
	}()
	ticker := time.NewTicker(watchdogTick)
	defer ticker.Stop()
	retry := func(reason string) {
		if cs.closed.Load() || cs.app == nil {
			return
		}
		now := time.Now()
		if retries >= watchdogMaxRetries || (!lastRetry.IsZero() && now.Sub(lastRetry) < watchdogRetryBackoff) {
			return
		}
		retries++
		lastRetry = now
		log.Printf("session %s %s; reconnecting session (%d/%d) to get fresh channels", cs.id, reason, retries, watchdogMaxRetries)
		cs.updateSessionUI(func() {
			if cs.app.hasSession(cs) {
				cs.status = tr("Input channel stalled; reconnecting…")
			}
		})
		cs.app.reconnectSessionTab(cs, cs.forceRelay)
	}
	for {
		select {
		case <-cs.done:
			return
		case <-ticker.C:
		}
		if cs.closed.Load() || !cs.mediaConnected.Load() {
			deadSince, congestedSince, lastPing = time.Time{}, time.Time{}, time.Time{}
			continue
		}
		now := time.Now()

		// Control channel first: its health must be checked even when the
		// Input channel is already dead (the two failures are independent).
		if control := cs.channels.Control; control != nil && control.ReadyState() == webrtc.DataChannelStateOpen {
			if buffered := control.BufferedAmount(); buffered > inputCongestedBytes {
				log.Printf("session %s control channel congested: buffered=%d bytes", cs.id, buffered)
				retry("control channel congested (SCTP buffer wedged)")
				continue
			}
			if lastPing.IsZero() || now.Sub(lastPing) >= watchdogTick {
				lastPing = now
				if !pingInFlight.Swap(true) {
					select {
					case pingCh <- now.Format(time.RFC3339Nano):
					default:
						pingInFlight.Store(false)
					}
				}
				// pongAt == 0 means the peer never answered a ping: pre-0.1.16
				// agents silently ignore ControlPing, so do not treat them as
				// dead here (they keep working for input/drag).
				if pongAt := cs.lastControlPongUnixNano.Load(); pongAt > 0 && now.Sub(time.Unix(0, pongAt)) >= controlPongDeadAfter {
					log.Printf("session %s control channel silent for %s despite media", cs.id, now.Sub(time.Unix(0, pongAt)).Round(time.Second))
					retry("control channel unresponsive (no pong)")
				}
			}
		}

		ch := cs.inputDataChannel()
		if ch == nil || ch.ReadyState() != webrtc.DataChannelStateOpen {
			if deadSince.IsZero() {
				state := "nil"
				if ch != nil {
					state = ch.ReadyState().String()
				}
				deadSince = now
				log.Printf("session %s input channel not open (state=%s) while media connected", cs.id, state)
			}
			if now.Sub(deadSince) >= inputDeadAfter {
				retry("input channel dead with media up")
			}
			continue
		}
		deadSince = time.Time{}
		if amt := ch.BufferedAmount(); amt > inputCongestedBytes {
			if congestedSince.IsZero() {
				congestedSince = now
				log.Printf("session %s input channel congested: buffered=%d bytes", cs.id, amt)
			}
			if now.Sub(congestedSince) >= inputCongestedAfter {
				retry("input channel congested (SCTP buffer wedged)")
			}
		} else {
			congestedSince = time.Time{}
		}
	}
}

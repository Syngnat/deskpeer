package main

import (
	"log"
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
//  1. the Input channel is not open while media flows;
//  2. the Input channel's SCTP send buffer stays wedged;
//  3. the Control channel stops answering pings (catches a half-dead
//     association where ReadyState still reads open).
//
// Unlike the first one-shot version, recovery is retried up to
// watchdogMaxRetries times with backoff, because a reconnect can land on a
// network path that dies again minutes later.
func runInputChannelWatchdog(cs *controllerSession) {
	if cs == nil {
		return
	}
	var deadSince, congestedSince time.Time
	lastPing := time.Time{}
	retries := 0
	lastRetry := time.Time{}
	cs.lastControlPongUnixNano.Store(time.Now().UnixNano())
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
		if cs.channels.Control != nil && cs.channels.Control.ReadyState() == webrtc.DataChannelStateOpen {
			if controlBuffered := cs.channels.Control.BufferedAmount(); controlBuffered > inputCongestedBytes {
				log.Printf("session %s control channel congested: buffered=%d bytes", cs.id, controlBuffered)
				retry("control channel congested (SCTP buffer wedged)")
				continue
			}
			if lastPing.IsZero() || now.Sub(lastPing) >= watchdogTick {
				lastPing = now
				pongAt := cs.lastControlPongUnixNano.Load()
				// Ping in the background: a wedged Send must not freeze the watchdog.
				go func(control *webrtc.DataChannel, nonce string) {
					_ = session.SendControl(control, protocol.ControlMessage{Type: protocol.ControlPing, Message: nonce})
				}(cs.channels.Control, now.Format(time.RFC3339Nano))
				if pongAt > 0 && now.Sub(time.Unix(0, pongAt)) >= controlPongDeadAfter {
					log.Printf("session %s control channel silent for %s despite media", cs.id, now.Sub(time.Unix(0, pongAt)).Round(time.Second))
					retry("control channel unresponsive (no pong)")
				}
			}
		}
	}
}

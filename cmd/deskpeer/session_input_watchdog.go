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
	inputDeadAfter       = 10 * time.Second // input or control channel not open this long while media is up
	inputCongestedBytes  = 8 << 20          // SCTP buffered-amount that counts as wedged
	inputCongestedAfter  = 10 * time.Second
	controlPongDeadAfter = 25 * time.Second // no pong (or no control traffic from start) while media is up
	watchdogMaxRetries   = 3
	watchdogRetryBackoff = 60 * time.Second
)

type inputWatchdogConfig struct {
	tick          time.Duration
	deadAfter     time.Duration
	congestedByte uint64
	congestedDur  time.Duration
	pongDeadAfter time.Duration
	maxRetries    int
	retryBackoff  time.Duration
}

func defaultInputWatchdogConfig() inputWatchdogConfig {
	return inputWatchdogConfig{
		tick:          watchdogTick,
		deadAfter:     inputDeadAfter,
		congestedByte: inputCongestedBytes,
		congestedDur:  inputCongestedAfter,
		pongDeadAfter: controlPongDeadAfter,
		maxRetries:    watchdogMaxRetries,
		retryBackoff:  watchdogRetryBackoff,
	}
}

func (cs *controllerSession) controlDataChannel() *webrtc.DataChannel {
	if cs == nil {
		return nil
	}
	cs.mu.Lock()
	ch := cs.channels.Control
	cs.mu.Unlock()
	return ch
}

// runInputChannelWatchdog guards the "picture alive but input and settings
// dead" failure mode: RTP video and the SCTP data channels are independent, so
// a wedged SCTP association leaves video flowing while input events and
// control messages (codec/resolution switches) silently vanish — the
// 2026-12-12 field report "什么设置都没反应，也输入不了，只能看到画面".
//
// Detectors feeding one UI-thread recovery (fresh WebRTC session):
//  1. the Control channel stops answering pings, blocks inside SendControl, is
//     not Open, or receives zero control messages from session start while
//     media flows (pre-0.1.16 agents still send permissions/monitors/status on
//     connect so they remain compatible);
//  2. the Input channel is not open while media flows;
//  3. either channel's SCTP send buffer stays wedged.
//
// Recovery is retried up to watchdogMaxRetries times with backoff and is always
// dispatched onto the UI main thread via updateSessionUI.
func runInputChannelWatchdog(cs *controllerSession) {
	runInputChannelWatchdogWithConfig(cs, defaultInputWatchdogConfig())
}

func runInputChannelWatchdogWithConfig(cs *controllerSession, cfg inputWatchdogConfig) {
	if cs == nil {
		return
	}
	var deadSince, controlDeadSince, congestedSince, mediaUpSince time.Time
	lastPing := time.Time{}
	var pingInFlight atomic.Bool
	var pingSentAt atomic.Int64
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
				control := cs.controlDataChannel()
				if control == nil {
					pingSentAt.Store(0)
					pingInFlight.Store(false)
					continue
				}
				_ = session.SendControl(control, protocol.ControlMessage{Type: protocol.ControlPing, Message: nonce})
				pingSentAt.Store(0)
				pingInFlight.Store(false)
			}
		}
	}()
	// Probe promptly once media connects so pongAt is established right away
	// (narrowing the pre-first-pong blind spot from 5s down to 500ms) before
	// settling into the normal cfg.tick cadence.
	initialTick := min(cfg.tick, 500*time.Millisecond)
	ticker := time.NewTicker(initialTick)
	defer ticker.Stop()
	fastTick := initialTick < cfg.tick
	retry := func(reason string) {
		if cs.closed.Load() {
			return
		}
		if cs.app == nil && cs.watchdogReconnectFn == nil {
			return
		}
		now := time.Now()
		if retries >= cfg.maxRetries || (!lastRetry.IsZero() && now.Sub(lastRetry) < cfg.retryBackoff) {
			return
		}
		retries++
		lastRetry = now
		log.Printf("session %s %s; reconnecting session (%d/%d) to get fresh channels", cs.id, reason, retries, cfg.maxRetries)
		cs.updateSessionUI(func() {
			if cs.closed.Load() {
				return
			}
			if cs.watchdogReconnectFn != nil {
				cs.status = tr("Input channel stalled; reconnecting…")
				cs.watchdogReconnectFn(reason)
				return
			}
			if cs.app != nil && cs.app.hasSession(cs) {
				cs.status = tr("Input channel stalled; reconnecting…")
				cs.app.reconnectSessionTab(cs, cs.forceRelay)
			}
		})
	}
	for {
		select {
		case <-cs.done:
			return
		case <-ticker.C:
		}
		if cs.closed.Load() || !cs.mediaConnected.Load() {
			deadSince, controlDeadSince, congestedSince, mediaUpSince, lastPing = time.Time{}, time.Time{}, time.Time{}, time.Time{}, time.Time{}
			if !fastTick && initialTick < cfg.tick {
				ticker.Reset(initialTick)
				fastTick = true
			}
			continue
		}
		now := time.Now()
		if mediaUpSince.IsZero() {
			mediaUpSince = now
		}

		// Control channel first: its health must be checked even when the
		// Input channel is already dead (the two failures are independent).
		control := cs.controlDataChannel()
		if control == nil || control.ReadyState() != webrtc.DataChannelStateOpen {
			if controlDeadSince.IsZero() {
				state := "nil"
				if control != nil {
					state = control.ReadyState().String()
				}
				controlDeadSince = now
				log.Printf("session %s control channel not open (state=%s) while media connected", cs.id, state)
			}
			if now.Sub(controlDeadSince) >= cfg.deadAfter {
				retry("control channel dead with media up")
			}
		} else {
			controlDeadSince = time.Time{}
			if buffered := control.BufferedAmount(); buffered > cfg.congestedByte {
				log.Printf("session %s control channel congested: buffered=%d bytes", cs.id, buffered)
				retry("control channel congested (SCTP buffer wedged)")
				continue
			}
			if pingInFlight.Load() {
				if sentAt := pingSentAt.Load(); sentAt > 0 && now.Sub(time.Unix(0, sentAt)) >= cfg.congestedDur {
					log.Printf("session %s control ping send blocked for %s", cs.id, now.Sub(time.Unix(0, sentAt)).Round(time.Second))
					retry("control channel send blocked")
					continue
				}
			}
			if lastPing.IsZero() || now.Sub(lastPing) >= cfg.tick {
				lastPing = now
				if fastTick {
					ticker.Reset(cfg.tick)
					fastTick = false
				}
				if !pingInFlight.Swap(true) {
					pingSentAt.Store(now.UnixNano())
					select {
					case pingCh <- now.Format(time.RFC3339Nano):
					default:
						pingSentAt.Store(0)
						pingInFlight.Store(false)
					}
				}
				pongAt := cs.lastControlPongUnixNano.Load()
				recvAt := cs.lastControlRecvUnixNano.Load()
				if pongAt > 0 && now.Sub(time.Unix(0, pongAt)) >= cfg.pongDeadAfter {
					log.Printf("session %s control channel silent for %s despite media", cs.id, now.Sub(time.Unix(0, pongAt)).Round(time.Second))
					retry("control channel unresponsive (no pong)")
				} else if pongAt == 0 && recvAt == 0 && now.Sub(mediaUpSince) >= cfg.pongDeadAfter {
					log.Printf("session %s control channel received zero messages for %s despite media", cs.id, now.Sub(mediaUpSince).Round(time.Second))
					retry("control channel silent from start")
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
			if now.Sub(deadSince) >= cfg.deadAfter {
				retry("input channel dead with media up")
			}
			continue
		}
		deadSince = time.Time{}
		if amt := ch.BufferedAmount(); amt > cfg.congestedByte {
			if congestedSince.IsZero() {
				congestedSince = now
				log.Printf("session %s input channel congested: buffered=%d bytes", cs.id, amt)
			}
			if now.Sub(congestedSince) >= cfg.congestedDur {
				retry("input channel congested (SCTP buffer wedged)")
			}
		} else {
			congestedSince = time.Time{}
		}
	}
}

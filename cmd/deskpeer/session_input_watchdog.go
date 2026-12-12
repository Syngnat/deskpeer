package main

import (
	"log"
	"time"

	"github.com/pion/webrtc/v4"
)

const (
	inputWatchdogTick    = 5 * time.Second
	inputDeadAfter        = 10 * time.Second // input channel not open this long while media is up
	inputCongestedBytes   = 8 << 20         // SCTP buffered-amount that counts as wedged
	inputCongestedAfter   = 10 * time.Second
)

// runInputChannelWatchdog guards the "picture alive but input dead" failure mode:
// RTP video and the SCTP input DataChannel are independent, so a wedged SCTP send
// buffer (DataChannel.Send blocks forever once full) or a silently closed channel
// leaves video flowing while every input event is dropped — the 2026-12-12 field
// report "画面还在但无法操作，重连也一样". Detect it and retry the session once
// so a fresh WebRTC session gets fresh channels.
func runInputChannelWatchdog(cs *controllerSession) {
	if cs == nil {
		return
	}
	var deadSince, congestedSince time.Time
	retried := false
	ticker := time.NewTicker(inputWatchdogTick)
	defer ticker.Stop()
	retry := func(reason string) {
		if retried || cs.closed.Load() || cs.app == nil {
			return
		}
		retried = true
		log.Printf("session %s %s; retrying session once to get fresh channels", cs.id, reason)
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
			deadSince, congestedSince = time.Time{}, time.Time{}
			continue
		}
		ch := cs.inputDataChannel()
		now := time.Now()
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

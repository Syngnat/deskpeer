package main

import (
	"testing"
	"time"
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

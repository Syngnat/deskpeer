package main

import (
	"testing"

	"syngnat.top/deskpeer/internal/protocol"
)

func TestShouldDeferSignalingDropSessionEnd(t *testing.T) {
	cs := &controllerSession{}
	// No media connected / no peer yet: never defer.
	if shouldDeferSignalingDropSessionEnd(protocol.SessionEndReasonSignalingDropped, cs) {
		t.Fatal("must not defer before media is connected")
	}
	cs.mediaConnected.Store(true)
	// Peer object missing: cannot prove the link is healthy, so do not defer.
	if shouldDeferSignalingDropSessionEnd(protocol.SessionEndReasonSignalingDropped, cs) {
		t.Fatal("must not defer with a nil peer")
	}
	// Explicit end reasons must never defer, even with media connected.
	if shouldDeferSignalingDropSessionEnd("controller closed", cs) {
		t.Fatal("explicit session end must not be deferred")
	}
	if shouldDeferSignalingDropSessionEnd("", cs) {
		t.Fatal("empty reason must not be deferred")
	}
	if shouldDeferSignalingDropSessionEnd(protocol.SessionEndReasonSignalingDropped, nil) {
		t.Fatal("nil session must not defer")
	}
}

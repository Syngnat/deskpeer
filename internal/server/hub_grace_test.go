package server

import (
	"sync/atomic"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

func TestHubRemoveOrphansSessionUntilGraceExpires(t *testing.T) {
	h := newHub()
	h.orphanGrace = 40 * time.Millisecond
	var notified atomic.Int32
	var gotReason atomic.Value
	h.notifyOrphanEnd = func(peer *client, sessionID, fromID, reason string) {
		notified.Add(1)
		gotReason.Store(reason)
	}
	ctrl := &client{hub: h, deviceID: "ctrl-1"}
	target := &client{hub: h, deviceID: "target-1"}
	h.add(ctrl)
	h.add(target)
	if err := h.addSession("sess-1", "ctrl-1", "target-1"); err != nil {
		t.Fatal(err)
	}
	if !h.remove(ctrl) {
		t.Fatal("remove should report true for the current client")
	}
	// During the grace window the session stays mapped and the peer is NOT notified.
	if !h.hasSessionFor("ctrl-1") {
		t.Fatal("session must survive the orphan grace window")
	}
	if n := notified.Load(); n != 0 {
		t.Fatalf("peer notified too early (%d times), want 0 during grace", n)
	}
	time.Sleep(200 * time.Millisecond)
	if h.hasSessionFor("ctrl-1") {
		t.Fatal("session must be deleted after the grace window")
	}
	if n := notified.Load(); n != 1 {
		t.Fatalf("expected exactly one delayed notify, got %d", n)
	}
	if r, _ := gotReason.Load().(string); r != protocol.SessionEndReasonSignalingDropped {
		t.Fatalf("notify reason = %q, want %q", r, protocol.SessionEndReasonSignalingDropped)
	}
}

func TestHubReAddWithinGraceRevivesSession(t *testing.T) {
	h := newHub()
	h.orphanGrace = 120 * time.Millisecond
	var notified atomic.Int32
	h.notifyOrphanEnd = func(peer *client, sessionID, fromID, reason string) {
		notified.Add(1)
	}
	ctrl := &client{hub: h, deviceID: "ctrl-1"}
	target := &client{hub: h, deviceID: "target-1"}
	h.add(ctrl)
	h.add(target)
	if err := h.addSession("sess-1", "ctrl-1", "target-1"); err != nil {
		t.Fatal(err)
	}
	h.remove(ctrl)
	// Device reconnects within the grace window: the session is revived, not ended.
	h.add(&client{hub: h, deviceID: "ctrl-1"})
	time.Sleep(300 * time.Millisecond)
	if !h.hasSessionFor("ctrl-1") {
		t.Fatal("session should be revived by re-add within the grace window")
	}
	if n := notified.Load(); n != 0 {
		t.Fatalf("no end should be sent after a revive, got %d", n)
	}
}

func TestHubReplaceWhileConnectedStillDropsSessions(t *testing.T) {
	h := newHub()
	first := &client{hub: h, deviceID: "ctrl-1"}
	h.add(first)
	if err := h.addSession("sess-1", "ctrl-1", "target-1"); err != nil {
		t.Fatal(err)
	}
	// Replacement while the old connection is still registered keeps the historical
	// eviction semantics: sessions are dropped immediately.
	h.add(&client{hub: h, deviceID: "ctrl-1"})
	if h.hasSessionFor("ctrl-1") {
		t.Fatal("replacement while old client registered must still drop sessions")
	}
}

func TestHubRemoveSessionCancelsOrphanTimer(t *testing.T) {
	h := newHub()
	h.orphanGrace = 40 * time.Millisecond
	var notified atomic.Int32
	h.notifyOrphanEnd = func(peer *client, sessionID, fromID, reason string) {
		notified.Add(1)
	}
	ctrl := &client{hub: h, deviceID: "ctrl-1"}
	target := &client{hub: h, deviceID: "target-1"}
	h.add(ctrl)
	h.add(target)
	if err := h.addSession("sess-1", "ctrl-1", "target-1"); err != nil {
		t.Fatal(err)
	}
	h.remove(ctrl)
	// Explicit session.end from either side ends immediately and cancels the pending
	// orphan timer, so no delayed notify may fire later.
	h.removeSession("sess-1", "ctrl-1")
	time.Sleep(200 * time.Millisecond)
	if h.hasSessionFor("ctrl-1") {
		t.Fatal("explicit removeSession must delete the session")
	}
	if n := notified.Load(); n != 0 {
		t.Fatalf("orphan timer must be cancelled by removeSession, got %d notifies", n)
	}
}

func TestHubAddSessionReRegisterIsIdempotent(t *testing.T) {
	h := newHub()
	if err := h.addSession("sess-1", "ctrl-1", "target-1"); err != nil {
		t.Fatal(err)
	}
	if err := h.addSession("sess-1", "ctrl-1", "target-1"); err != nil {
		t.Fatalf("re-registering the same pair must be idempotent: %v", err)
	}
	if err := h.addSession("sess-1", "ctrl-2", "target-1"); err == nil {
		t.Fatal("re-registering the same session for other devices must fail")
	}
}

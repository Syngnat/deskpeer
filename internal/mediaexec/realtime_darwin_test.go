//go:build darwin && cgo

package mediaexec

import "testing"

func TestDarwinRealtimeMediaActivityLifecycle(t *testing.T) {
	if darwinRealtimeActivityActive() {
		t.Fatal("expected darwin realtime activity initially inactive")
	}
	rel1 := BeginRealtimeMedia()
	if !darwinRealtimeActivityActive() {
		t.Fatal("expected darwin realtime activity active after first BeginRealtimeMedia")
	}
	rel2 := BeginRealtimeMedia()
	if !darwinRealtimeActivityActive() {
		t.Fatal("expected darwin realtime activity active after nested BeginRealtimeMedia")
	}
	rel1()
	if !darwinRealtimeActivityActive() {
		t.Fatal("expected darwin realtime activity to remain active until final release")
	}
	rel1()
	if !darwinRealtimeActivityActive() {
		t.Fatal("expected idempotent release not to decrement refcount twice")
	}
	rel2()
	if darwinRealtimeActivityActive() {
		t.Fatal("expected darwin realtime activity inactive after releasing all guards")
	}
	rel2()
	if darwinRealtimeActivityActive() {
		t.Fatal("expected darwin realtime activity to remain inactive on duplicate final release")
	}
}

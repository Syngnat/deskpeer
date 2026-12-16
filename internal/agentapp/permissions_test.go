package agentapp

import (
	"path/filepath"
	"sync"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestLiveSessionInputPermissions(t *testing.T) {
	s := &liveSession{permissions: protocol.Permissions{Screen: true, Keyboard: true}}
	if s.inputAllowed("mouse") {
		t.Fatal("mouse should be denied")
	}
	if !s.inputAllowed("key") || !s.inputAllowed("text") || !s.inputAllowed("gamepad") {
		t.Fatal("keyboard, text, and gamepad input should be allowed when Keyboard=true")
	}
	if s.inputAllowed("unknown") || s.inputAllowed("") {
		t.Fatal("unknown event types must fail closed")
	}
	s.permissions = protocol.Permissions{Screen: true}
	if s.inputAllowed("gamepad") {
		t.Fatal("gamepad must be denied when both Mouse and Keyboard are false")
	}
	s.permissions = protocol.Permissions{Screen: true, Keyboard: true}
	s.paused.Store(true)
	if s.inputAllowed("key") {
		t.Fatal("paused session must block keyboard input")
	}
	s.paused.Store(false)
	if !s.inputAllowed("key") {
		t.Fatal("resumed session should allow keyboard input again")
	}
}

func TestLivePermissionUpdatesAndIntersect(t *testing.T) {
	req := protocol.Permissions{Mouse: false, Keyboard: true, Files: false, Clipboard: true, Terminal: true}
	merged := intersectPermissions(protocol.DefaultAttendedPermissions(), &req)
	if !merged.Screen || merged.Mouse || !merged.Keyboard || merged.Files || !merged.Clipboard || !merged.Terminal {
		t.Fatalf("unexpected intersected permissions: %+v", merged)
	}
	noTermReq := protocol.Permissions{Mouse: false, Keyboard: false, Files: true, Terminal: false}
	noTermMerged := intersectPermissions(protocol.DefaultAttendedPermissions(), &noTermReq)
	if noTermMerged.Terminal || !noTermMerged.Files {
		t.Fatalf("intersectPermissions must preserve explicit terminal=false and files=true: %+v", noTermMerged)
	}
	headlessPerms := intersectHeadlessPermissions(noTermMerged)
	if headlessPerms.Screen || headlessPerms.Mouse || headlessPerms.Keyboard || headlessPerms.Terminal || !headlessPerms.Files {
		t.Fatalf("intersectHeadlessPermissions must clear graphical flags without escalating denied terminal: %+v", headlessPerms)
	}

	dir := t.TempDir()
	a := &agent{
		hostStatePath: filepath.Join(dir, "host-session.json"),
		pending:       make(map[string]*pendingApproval),
	}
	s := &liveSession{
		agent:       a,
		id:          "sess-live-1",
		permissions: protocol.Permissions{Screen: true},
		done:        make(chan struct{}),
	}
	a.current = s
	a.updateHostPermissions("sess-live-1", protocol.Permissions{Mouse: true, Keyboard: true, Clipboard: true, Files: true})
	if !s.currentPermissions().Mouse || !s.currentPermissions().Clipboard {
		t.Fatalf("live re-grant failed: %+v", s.currentPermissions())
	}
	s.localPriority.Store(true)
	s.localPreemptUntil.Store(time.Now().Add(time.Second).UnixMilli())
	if s.inputAllowed("mouse") || s.inputAllowed("key") {
		t.Fatal("localPriority preemption window should block remote input")
	}

	_ = hostsession.SaveState(a.hostStatePath, hostsession.State{SessionID: "sess-live-1", Active: true})
	a.sessionClosed(s)
}

func TestGamepadReleaseOnPauseAndPermissionRevocation(t *testing.T) {
	dir := t.TempDir()
	a := &agent{
		hostStatePath: filepath.Join(dir, "host-session.json"),
		pending:       make(map[string]*pendingApproval),
	}
	var mu sync.Mutex
	var created []*input.MockGamepadBackend
	s := &liveSession{
		agent:       a,
		id:          "sess-gp-1",
		permissions: protocol.Permissions{Screen: true, Mouse: true, Keyboard: true},
		done:        make(chan struct{}),
		gamepads: sessionGamepadManager{
			newBackend: func() input.GamepadBackend {
				b := input.NewMockGamepadBackend()
				mu.Lock()
				created = append(created, b)
				mu.Unlock()
				return b
			},
		},
	}
	a.current = s

	activeReport := input.GamepadReport{
		Index:     0,
		Connected: true,
		Buttons:   input.GamepadButtonA,
		ThumbLX:   16000,
	}
	s.handleGamepadReport(activeReport)
	mu.Lock()
	if len(created) != 1 || !created[0].IsOpen() {
		mu.Unlock()
		t.Fatalf("expected 1 open mock gamepad, got %d", len(created))
	}
	first := created[0]
	mu.Unlock()

	// Pausing input must submit a zeroed/disconnected report and close the backend without latching closed.
	a.setHostInputPaused("sess-gp-1", true)
	if first.IsOpen() {
		t.Fatal("expected gamepad backend to close on session pause")
	}
	if last, ok := first.LastReport(); !ok || last.Connected || last.Buttons != 0 || last.ThumbLX != 0 {
		t.Fatalf("last report on pause = (%+v, %v), want zeroed disconnected", last, ok)
	}

	// Resuming input must allow reopening the virtual gamepad cleanly.
	a.setHostInputPaused("sess-gp-1", false)
	s.handleGamepadReport(activeReport)
	mu.Lock()
	if len(created) != 2 || !created[1].IsOpen() {
		mu.Unlock()
		t.Fatalf("expected reopened mock gamepad after resume, got %d", len(created))
	}
	second := created[1]
	mu.Unlock()

	// Revoking both Mouse and Keyboard must release/close active gamepads too.
	a.updateHostPermissions("sess-gp-1", protocol.Permissions{Screen: true, Mouse: false, Keyboard: false})
	if second.IsOpen() {
		t.Fatal("expected gamepad backend to close when Mouse & Keyboard are both revoked")
	}
	if last, ok := second.LastReport(); !ok || last.Connected || last.Buttons != 0 {
		t.Fatalf("last report on permission revocation = (%+v, %v), want zeroed disconnected", last, ok)
	}

	// Re-granting Mouse allows reopening again.
	a.updateHostPermissions("sess-gp-1", protocol.Permissions{Screen: true, Mouse: true})
	s.handleGamepadReport(activeReport)
	mu.Lock()
	if len(created) != 3 || !created[2].IsOpen() {
		mu.Unlock()
		t.Fatalf("expected reopened mock gamepad after permission re-grant, got %d", len(created))
	}
	mu.Unlock()

	// Permanent close latches closed and ignores future reports.
	s.closeGamepads()
	s.handleGamepadReport(activeReport)
	mu.Lock()
	defer mu.Unlock()
	if len(created) != 3 || created[2].IsOpen() {
		t.Fatalf("expected closeGamepads to latch closed, created=%d open=%v", len(created), created[2].IsOpen())
	}
}

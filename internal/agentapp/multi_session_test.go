package agentapp

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/protocol"
)

type testMultiSessionCurtain struct {
	disableCount atomic.Int32
}

func (c *testMultiSessionCurtain) Enable(func()) error { return nil }
func (c *testMultiSessionCurtain) Disable()            { c.disableCount.Add(1) }
func (c *testMultiSessionCurtain) Active() bool        { return false }
func (c *testMultiSessionCurtain) Close()              {}

func newFakeLiveSession(a *agent, id string, kind string) *liveSession {
	ctx, cancel := context.WithCancel(context.Background())
	s := &liveSession{
		agent:     a,
		id:        id,
		ctx:       ctx,
		cancel:    cancel,
		done:      make(chan struct{}),
		shellOnly: kind == protocol.SessionKindShell,
		agentOnly: kind == protocol.SessionKindAgent,
		filesOnly: kind == protocol.SessionKindFiles,
		headless:  kind != protocol.SessionKindDesktop,
	}
	s.hostStartedAt.Store(time.Now().UTC().Unix())
	return s
}

func TestAgentMultiSessionCoexistsDesktopAndHeadless(t *testing.T) {
	a := &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	desktop1 := newFakeLiveSession(a, "desk-1", protocol.SessionKindDesktop)
	shell1 := newFakeLiveSession(a, "shell-1", protocol.SessionKindShell)
	files1 := newFakeLiveSession(a, "files-1", protocol.SessionKindFiles)

	if replaced, err := a.registerLiveSession(desktop1); err != nil || replaced != nil {
		t.Fatalf("register desktop1: replaced=%v err=%v", replaced, err)
	}
	if replaced, err := a.registerLiveSession(shell1); err != nil || replaced != nil {
		t.Fatalf("register shell1: replaced=%v err=%v", replaced, err)
	}
	if replaced, err := a.registerLiveSession(files1); err != nil || replaced != nil {
		t.Fatalf("register files1: replaced=%v err=%v", replaced, err)
	}

	if got := len(a.allLiveSessionsSnapshot()); got != 3 {
		t.Fatalf("active sessions = %d, want 3", got)
	}
	if a.sessionByID("desk-1") != desktop1 || a.sessionByID("shell-1") != shell1 || a.sessionByID("files-1") != files1 {
		t.Fatal("sessionByID failed to find all concurrent sessions")
	}
	if a.current != desktop1 {
		t.Fatalf("primary current session = %v, want desktop1", a.current)
	}

	// Registering a second desktop session replaces ONLY desktop1, keeping shell1 and files1 alive.
	desktop2 := newFakeLiveSession(a, "desk-2", protocol.SessionKindDesktop)
	replaced, err := a.registerLiveSession(desktop2)
	if err != nil {
		t.Fatalf("register desktop2: %v", err)
	}
	if replaced != desktop1 {
		t.Fatalf("replaced = %v, want desktop1", replaced)
	}
	if a.sessionByID("shell-1") != shell1 || a.sessionByID("files-1") != files1 {
		t.Fatal("replacing desktop session evicted headless sessions")
	}
	if a.current != desktop2 {
		t.Fatalf("primary current = %v, want desktop2", a.current)
	}

	// Ending one shell session leaves desktop2 and files1 untouched.
	a.endSession("shell-1")
	if a.sessionByID("shell-1") != nil {
		t.Fatal("shell-1 still active after endSession")
	}
	if a.sessionByID("desk-2") != desktop2 || a.sessionByID("files-1") != files1 {
		t.Fatal("endSession(shell-1) affected unrelated sessions")
	}

	// Ending with empty ID closes all remaining sessions.
	a.endSession("")
	if got := len(a.allLiveSessionsSnapshot()); got != 0 {
		t.Fatalf("remaining sessions after endSession(\"\") = %d, want 0", got)
	}
}

func TestAgentMultiSessionEnforcesCap(t *testing.T) {
	a := &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	for i := 0; i < maxHostConcurrentSessions; i++ {
		s := newFakeLiveSession(a, "shell-"+string(rune('a'+i)), protocol.SessionKindShell)
		if _, err := a.registerLiveSession(s); err != nil {
			t.Fatalf("register session %d failed unexpectedly: %v", i, err)
		}
	}
	overflow := newFakeLiveSession(a, "shell-overflow", protocol.SessionKindShell)
	if _, err := a.registerLiveSession(overflow); err != errTooManyHostSessions {
		t.Fatalf("overflow error = %v, want errTooManyHostSessions", err)
	}
}

func TestAgentMultiSessionClosingHeadlessPreservesDesktopCurtainAndAutoLock(t *testing.T) {
	dir := t.TempDir()
	policyPath := filepath.Join(dir, "host-policy.json")
	statePath := filepath.Join(dir, "host-session.json")
	if err := hostsession.SavePolicy(policyPath, hostsession.Policy{
		AutoLockOnDisconnect: true,
		PrivacyCurtain:       false,
	}); err != nil {
		t.Fatalf("save policy: %v", err)
	}
	var lockCalls atomic.Int32
	curtain := &testMultiSessionCurtain{}
	a := &agent{
		log:            slog.New(slog.NewTextHandler(io.Discard, nil)),
		hostPolicyPath: policyPath,
		hostStatePath:  statePath,
		curtain:        curtain,
		lockScreen: func() error {
			lockCalls.Add(1)
			return nil
		},
	}
	desktop := newFakeLiveSession(a, "desk-main", protocol.SessionKindDesktop)
	shell := newFakeLiveSession(a, "shell-side", protocol.SessionKindShell)
	_, _ = a.registerLiveSession(desktop)
	_, _ = a.registerLiveSession(shell)
	desktop.publishHostPresence()

	// Closing the side shell session must NOT disable curtain or auto-lock while desktop is live.
	shell.close()
	if curtain.disableCount.Load() != 0 {
		t.Fatalf("closing side shell disabled privacy curtain (%d times)", curtain.disableCount.Load())
	}
	if lockCalls.Load() != 0 {
		t.Fatalf("closing side shell triggered auto-lock (%d times)", lockCalls.Load())
	}

	// Now register another shell and close the desktop session:
	// curtain disables, auto-lock runs, and host-session.json republishes the remaining shell.
	shell2 := newFakeLiveSession(a, "shell-2", protocol.SessionKindShell)
	_, _ = a.registerLiveSession(shell2)
	desktop.close()
	if curtain.disableCount.Load() == 0 {
		t.Fatal("closing desktop session did not disable privacy curtain")
	}
	if lockCalls.Load() != 1 {
		t.Fatalf("closing desktop session lockCalls = %d, want 1", lockCalls.Load())
	}
	state, err := hostsession.LoadState(statePath)
	if err != nil || !state.Active || state.SessionID != "shell-2" {
		t.Fatalf("host-session.json after desktop close = (%+v, %v), want active shell-2", state, err)
	}
	shell2.close()
}

func TestAgentVideoPauseCancelsEncoderWithoutPermanentStop(t *testing.T) {
	a := &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	s := newFakeLiveSession(a, "desk-pause", protocol.SessionKindDesktop)
	var cancelCalls atomic.Int32
	s.videoEverStarted.Store(true)
	s.videoCancel = func() {
		cancelCalls.Add(1)
	}

	s.setVideoPaused(true)
	if !s.videoPaused.Load() {
		t.Fatal("expected videoPaused=true")
	}
	if s.videoStopped.Load() {
		t.Fatal("pause must not set videoStopped=true")
	}
	if cancelCalls.Load() != 1 {
		t.Fatalf("videoCancel calls = %d, want 1", cancelCalls.Load())
	}
	if s.videoCancel != nil {
		t.Fatal("expected videoCancel cleared on pause")
	}

	// Resuming clears videoPaused cleanly (startVideo exits early since no tracks in fake session).
	s.setVideoPaused(false)
	if s.videoPaused.Load() {
		t.Fatal("expected videoPaused=false after resume")
	}
}

func TestAgentCapabilitiesAdvertiseMultiSessionAndVideoPause(t *testing.T) {
	a := &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	acceptCaps := a.sessionAcceptCapabilities()
	if !protocol.HasCapability(acceptCaps, protocol.CapabilityMultiSession) ||
		!protocol.HasCapability(acceptCaps, protocol.CapabilityVideoPause) {
		t.Fatalf("sessionAcceptCapabilities missing multi_session/video_pause: %v", acceptCaps)
	}
	helloCaps := a.agentHelloCapabilities([]string{"screen"})
	if !slices.Contains(helloCaps, protocol.CapabilityMultiSession) ||
		!slices.Contains(helloCaps, protocol.CapabilityVideoPause) {
		t.Fatalf("agentHelloCapabilities missing multi_session/video_pause: %v", helloCaps)
	}
}

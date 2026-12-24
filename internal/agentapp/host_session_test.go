package agentapp

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/privacycurtain"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/unattended"
)

type fakeCurtain struct {
	mu           sync.Mutex
	active       bool
	enableErr    error
	enableCalls  int
	disableCalls int
	escapeFn     func()
}

func (f *fakeCurtain) Enable(onLocalEscape func()) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.enableCalls++
	if f.enableErr != nil {
		return f.enableErr
	}
	f.active = true
	f.escapeFn = onLocalEscape
	return nil
}

func (f *fakeCurtain) Disable() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.disableCalls++
	f.active = false
	f.escapeFn = nil
}

func (f *fakeCurtain) Active() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.active
}

func (f *fakeCurtain) Close() {
	f.Disable()
}

func (f *fakeCurtain) triggerEscape() {
	f.mu.Lock()
	cb := f.escapeFn
	f.active = false
	f.mu.Unlock()
	if cb != nil {
		cb()
	}
}

func TestPublishHostPresenceAndClear(t *testing.T) {
	path := filepath.Join(t.TempDir(), "host-session.json")
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	a := &agent{hostStatePath: path, log: logger}
	s := &liveSession{id: "session-1", controllerID: "controller-1", agent: a}
	s.hostStartedAt.Store(time.Now().UTC().Unix())
	s.publishHostPresence()
	state, err := hostsession.LoadState(path)
	if err != nil {
		t.Fatal(err)
	}
	if !state.Active || state.SessionID != "session-1" || state.ControllerID != "controller-1" || state.Transport != "p2p" {
		t.Fatalf("host state = %#v", state)
	}

	other := &liveSession{id: "session-2", agent: a}
	a.sessionClosed(other)
	if _, err := hostsession.LoadState(path); err != nil {
		t.Fatalf("closing another session cleared state: %v", err)
	}

	a.current = s
	a.sessionClosed(s)
	if _, err := hostsession.LoadState(path); err == nil {
		t.Fatal("closing the active session left state behind")
	}
}

func TestEndSessionIgnoresDifferentSession(t *testing.T) {
	a := &agent{gate: unattended.NewGate(), pending: make(map[string]*pendingApproval)}
	current := &liveSession{id: "new", agent: a, done: make(chan struct{})}
	a.current = current
	a.endSession("old")
	if a.current != current {
		t.Fatal("stale session.end closed the current session")
	}
}

func stubHostUnlockedForTest(t *testing.T) {
	t.Helper()
	origSessionLocked := sessionLockedCheckFn
	origHostLocked := hostScreenLockedFn
	sessionLockedCheckFn = func() bool { return false }
	hostScreenLockedFn = func() bool { return false }
	t.Cleanup(func() {
		sessionLockedCheckFn = origSessionLocked
		hostScreenLockedFn = origHostLocked
	})
}

func TestPersistentPrivacyCurtainAutoEnablesEscapesAndClearsOnClose(t *testing.T) {
	stubHostUnlockedForTest(t)
	dir := t.TempDir()
	statePath := filepath.Join(dir, "host-session.json")
	policyPath := filepath.Join(dir, "host-policy.json")
	if err := hostsession.SavePolicy(policyPath, hostsession.Policy{PrivacyCurtain: true}); err != nil {
		t.Fatal(err)
	}
	curtain := &fakeCurtain{}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	a := &agent{
		hostStatePath:  statePath,
		hostPolicyPath: policyPath,
		curtain:        curtain,
		log:            logger,
	}
	s := &liveSession{
		id:           "session-privacy",
		controllerID: "ctrl-1",
		agent:        a,
		done:         make(chan struct{}),
	}
	a.current = s
	s.startHostPresence()

	if !curtain.Active() || curtain.enableCalls != 1 {
		t.Fatalf("expected curtain active with 1 enable call, active=%v calls=%d", curtain.Active(), curtain.enableCalls)
	}
	state, err := hostsession.LoadState(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if !state.PrivacyCurtain {
		t.Fatalf("expected published PrivacyCurtain=true, got %#v", state)
	}

	curtain.triggerEscape()
	state, err = hostsession.LoadState(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if state.PrivacyCurtain {
		t.Fatalf("expected PrivacyCurtain=false after local escape, got %#v", state)
	}
	policy, err := hostsession.LoadPolicy(policyPath)
	if err != nil {
		t.Fatal(err)
	}
	if !policy.PrivacyCurtain {
		t.Fatal("local escape must preserve persistent PrivacyCurtain policy")
	}

	close(s.done)
	a.sessionClosed(s)
	if curtain.disableCalls == 0 {
		t.Fatal("expected sessionClosed to disable privacy curtain")
	}
}

func TestPrivacyCurtainEnableFailureKeepsStateFalseAndAudits(t *testing.T) {
	stubHostUnlockedForTest(t)
	dir := t.TempDir()
	statePath := filepath.Join(dir, "host-session.json")
	policyPath := filepath.Join(dir, "host-policy.json")
	if err := hostsession.SavePolicy(policyPath, hostsession.Policy{PrivacyCurtain: true}); err != nil {
		t.Fatal(err)
	}
	curtain := &fakeCurtain{enableErr: errors.New("unsupported OS")}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	a := &agent{
		hostStatePath:  statePath,
		hostPolicyPath: policyPath,
		curtain:        curtain,
		log:            logger,
	}
	s := &liveSession{
		id:           "session-fail",
		controllerID: "ctrl-1",
		agent:        a,
		done:         make(chan struct{}),
	}
	a.current = s
	s.startHostPresence()
	close(s.done)

	state, err := hostsession.LoadState(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if state.PrivacyCurtain {
		t.Fatalf("expected PrivacyCurtain=false on enable error, got %#v", state)
	}
	if len(state.AuditEvents) == 0 {
		t.Fatal("expected failure audit event")
	}
}

func TestEndSessionDisablesPrivacyCurtain(t *testing.T) {
	stubHostUnlockedForTest(t)
	dir := t.TempDir()
	statePath := filepath.Join(dir, "host-session.json")
	policyPath := filepath.Join(dir, "host-policy.json")
	if err := hostsession.SavePolicy(policyPath, hostsession.Policy{PrivacyCurtain: true}); err != nil {
		t.Fatal(err)
	}
	curtain := &fakeCurtain{}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	a := &agent{
		hostStatePath:  statePath,
		hostPolicyPath: policyPath,
		curtain:        curtain,
		log:            logger,
		gate:           unattended.NewGate(),
		pending:        make(map[string]*pendingApproval),
	}
	s := &liveSession{
		id:           "session-end-curtain",
		controllerID: "ctrl-mobile",
		agent:        a,
		done:         make(chan struct{}),
	}
	a.current = s
	s.startHostPresence()

	if !curtain.Active() {
		t.Fatal("expected curtain active before endSession")
	}
	// endSession clears a.current before calling s.close() -> sessionClosed(s).
	// Privacy curtain must still be disabled cleanly.
	a.endSession(s.id)
	if curtain.Active() || curtain.disableCalls == 0 {
		t.Fatalf("expected endSession to disable privacy curtain, active=%v disableCalls=%d", curtain.Active(), curtain.disableCalls)
	}
}

type blockingCurtain struct {
	fakeCurtain
	entering chan struct{}
	release  chan struct{}
}

func (b *blockingCurtain) Enable(onLocalEscape func()) error {
	if b.entering != nil {
		close(b.entering)
	}
	if b.release != nil {
		<-b.release
	}
	return b.fakeCurtain.Enable(onLocalEscape)
}

func TestApplyPrivacyCurtainDoesNotStickWhenSessionClosedDuringEnable(t *testing.T) {
	curtain := &blockingCurtain{
		entering: make(chan struct{}),
		release:  make(chan struct{}),
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	a := &agent{
		curtain: curtain,
		log:     logger,
		gate:    unattended.NewGate(),
		pending: make(map[string]*pendingApproval),
	}
	s := &liveSession{
		id:           "session-race",
		controllerID: "ctrl-1",
		agent:        a,
		done:         make(chan struct{}),
	}
	a.current = s

	done := make(chan struct{})
	go func() {
		defer close(done)
		a.applyPrivacyCurtain(s, true, true)
	}()

	<-curtain.entering
	a.endSession(s.id)
	close(curtain.release)
	<-done

	if curtain.Active() {
		t.Fatal("expected privacy curtain not to remain active after session closed during Enable")
	}
}

func TestShouldAttemptAutoUnlock(t *testing.T) {
	if shouldAttemptAutoUnlock(hostsession.Policy{AutoUnlock: false}, true, "ctrl-1") {
		t.Fatal("should not unlock when policy.AutoUnlock is false")
	}
	if shouldAttemptAutoUnlock(hostsession.Policy{AutoUnlock: true}, false, "ctrl-1") {
		t.Fatal("should not unlock when session is not trusted")
	}
	if shouldAttemptAutoUnlock(hostsession.Policy{AutoUnlock: true}, true, "guest-abc") {
		t.Fatal("should not unlock for guest controller")
	}
	if shouldAttemptAutoUnlock(hostsession.Policy{AutoUnlock: true}, true, "") {
		t.Fatal("should not unlock with empty controller ID")
	}
	if !shouldAttemptAutoUnlock(hostsession.Policy{AutoUnlock: true}, true, "dev-iphone-1") {
		t.Fatal("expected auto-unlock allowed for trusted same-account controller when enabled")
	}
}

func TestTakeSessionAutoUnlockTrusted(t *testing.T) {
	a := &agent{
		pending: map[string]*pendingApproval{
			"sess-trusted": {
				controllerID: "dev-phone-1",
				trusted:      true,
			},
			"sess-guest": {
				controllerID: "guest-123",
				trusted:      false,
			},
		},
	}
	a.markSessionAutoUnlockTrusted("sess-unattended", "dev-mac-1")
	a.markSessionAutoUnlockTrusted("sess-guest-unattended", "guest-999")

	if !a.takeSessionAutoUnlockTrusted("sess-trusted", "dev-phone-1") {
		t.Fatal("expected pending trusted session to be recognized")
	}
	if a.takeSessionAutoUnlockTrusted("sess-trusted", "wrong-ctrl") {
		t.Fatal("mismatched controller must not inherit trusted flag")
	}
	if a.takeSessionAutoUnlockTrusted("sess-guest", "guest-123") {
		t.Fatal("guest pending session must never be trusted")
	}
	if !a.takeSessionAutoUnlockTrusted("sess-unattended", "dev-mac-1") {
		t.Fatal("expected same-account unattended session to be trusted for auto-unlock")
	}
	if a.takeSessionAutoUnlockTrusted("sess-unattended", "dev-mac-1") {
		t.Fatal("expected autoUnlockTrusted entry to be consumed on take")
	}
	if a.takeSessionAutoUnlockTrusted("sess-guest-unattended", "guest-999") {
		t.Fatal("guest controller must not be marked auto-unlock trusted")
	}
}

func TestAutoLockOnDisconnectLocksAfterCurtainDisable(t *testing.T) {
	stubHostUnlockedForTest(t)
	dir := t.TempDir()
	statePath := filepath.Join(dir, "host-session.json")
	policyPath := filepath.Join(dir, "host-policy.json")
	if err := hostsession.SavePolicy(policyPath, hostsession.Policy{
		PrivacyCurtain:       true,
		AutoLockOnDisconnect: true,
	}); err != nil {
		t.Fatal(err)
	}

	curtain := &fakeCurtain{}
	var lockCalls int
	var curtainActiveAtLock bool
	a := &agent{
		hostStatePath:  statePath,
		hostPolicyPath: policyPath,
		curtain:        curtain,
		log:            slog.New(slog.NewTextHandler(io.Discard, nil)),
		lockScreen: func() error {
			lockCalls++
			curtainActiveAtLock = curtain.Active()
			return nil
		},
	}

	// Never-started session (hostStartedAt.IsZero()) must not trigger auto-lock.
	unstarted := &liveSession{id: "sess-unstarted", agent: a, done: make(chan struct{})}
	a.current = unstarted
	close(unstarted.done)
	a.sessionClosed(unstarted)
	if lockCalls != 0 {
		t.Fatalf("unstarted session triggered %d lock calls, want 0", lockCalls)
	}

	// Established session with PrivacyCurtain + AutoLockOnDisconnect disables curtain before locking.
	s := &liveSession{id: "sess-lock", controllerID: "ctrl-1", agent: a, done: make(chan struct{})}
	a.current = s
	s.startHostPresence()
	if !curtain.Active() {
		t.Fatal("expected curtain active")
	}
	close(s.done)
	a.sessionClosed(s)
	if lockCalls != 1 {
		t.Fatalf("lockCalls = %d, want 1", lockCalls)
	}
	if curtain.Active() || curtainActiveAtLock {
		t.Fatalf("expected curtain disabled before lock (active=%v atLock=%v)", curtain.Active(), curtainActiveAtLock)
	}

	// If another session is still active, closing an older session must not lock.
	other := &liveSession{id: "sess-old", agent: a}
	other.hostStartedAt.Store(time.Now().UTC().Unix())
	active := &liveSession{id: "sess-new", agent: a}
	active.hostStartedAt.Store(time.Now().UTC().Unix())
	a.current = active
	a.sessionClosed(other)
	if lockCalls != 1 {
		t.Fatalf("stale session close triggered lockCalls = %d, want 1", lockCalls)
	}

	// Disabled policy must not lock.
	if err := hostsession.SavePolicy(policyPath, hostsession.Policy{AutoLockOnDisconnect: false}); err != nil {
		t.Fatal(err)
	}
	a.sessionClosed(active)
	if lockCalls != 1 {
		t.Fatalf("disabled policy triggered lockCalls = %d, want 1", lockCalls)
	}
}

func TestPerSessionControlLockOnDisconnectOverridesHostPolicy(t *testing.T) {
	dir := t.TempDir()
	policyPath := filepath.Join(dir, "host-policy.json")

	lockCalls := 0
	a := &agent{
		log:            slog.New(slog.NewTextHandler(io.Discard, nil)),
		hostPolicyPath: policyPath,
		lockScreen: func() error {
			lockCalls++
			return nil
		},
	}

	sendLockToggle := func(s *liveSession, on bool) {
		raw, err := json.Marshal(protocol.ControlMessage{
			Type:    protocol.ControlLockOnDisconnect,
			Enabled: &on,
		})
		if err != nil {
			t.Fatal(err)
		}
		s.handleControl(raw)
	}

	// 1. Host policy OFF, controller enables lock-on-disconnect for this session -> MUST lock.
	if err := hostsession.SavePolicy(policyPath, hostsession.Policy{AutoLockOnDisconnect: false}); err != nil {
		t.Fatal(err)
	}
	s1 := &liveSession{id: "sess-force-on", agent: a, permissions: protocol.AllPermissions(), done: make(chan struct{})}
	s1.hostStartedAt.Store(time.Now().UTC().Unix())
	a.current = s1
	sendLockToggle(s1, true)
	close(s1.done)
	a.sessionClosed(s1)
	if lockCalls != 1 {
		t.Fatalf("per-session force-on lockCalls = %d, want 1", lockCalls)
	}

	// 2. Host policy ON, controller disables lock-on-disconnect for this session -> MUST NOT lock.
	if err := hostsession.SavePolicy(policyPath, hostsession.Policy{AutoLockOnDisconnect: true}); err != nil {
		t.Fatal(err)
	}
	s2 := &liveSession{id: "sess-force-off", agent: a, permissions: protocol.AllPermissions(), done: make(chan struct{})}
	s2.hostStartedAt.Store(time.Now().UTC().Unix())
	a.current = s2
	sendLockToggle(s2, false)
	close(s2.done)
	a.sessionClosed(s2)
	if lockCalls != 1 {
		t.Fatalf("per-session force-off unexpectedly locked: lockCalls = %d, want 1", lockCalls)
	}

	// 3. View-only session (Keyboard=false) MUST NOT be able to override lock-on-disconnect.
	if err := hostsession.SavePolicy(policyPath, hostsession.Policy{AutoLockOnDisconnect: false}); err != nil {
		t.Fatal(err)
	}
	viewOnly := protocol.Permissions{Screen: true}
	s3 := &liveSession{id: "sess-view-only", agent: a, permissions: viewOnly, done: make(chan struct{})}
	s3.hostStartedAt.Store(time.Now().UTC().Unix())
	a.current = s3
	sendLockToggle(s3, true)
	close(s3.done)
	a.sessionClosed(s3)
	if lockCalls != 1 {
		t.Fatalf("view-only session unexpectedly triggered lock: lockCalls = %d, want 1", lockCalls)
	}
}

func TestCaptureBackendSupportsPrivacyCurtain(t *testing.T) {
	if !captureBackendSupportsPrivacyCurtain("windows", "dxgi") {
		t.Fatal("windows dxgi must support privacy curtain")
	}
	if !captureBackendSupportsPrivacyCurtain("windows", "") {
		t.Fatal("windows unset backend before video start must allow initial policy")
	}
	if captureBackendSupportsPrivacyCurtain("windows", "gdigrab") {
		t.Fatal("windows gdigrab must refuse privacy curtain to prevent remote blackout")
	}
	if !captureBackendSupportsPrivacyCurtain("darwin", "avfoundation") {
		t.Fatal("non-windows platforms use gamma LUT and must remain allowed")
	}
	if !captureBackendSupportsPrivacyCurtain("linux", "x11grab") {
		t.Fatal("linux x11grab must remain allowed")
	}
}

func TestCurtainBlackFrameGuardTripsAndIgnoresNormalDesktop(t *testing.T) {
	var g curtainBlackFrameGuard
	t0 := time.Unix(1700000000, 0)

	// Normal desktop frame before curtain marks seenNonBlack and does not trip.
	if abort, _ := g.observe(t0, false, false, false); abort {
		t.Fatal("normal desktop frame before curtain must not trip")
	}
	if !g.seenNonBlack.Load() {
		t.Fatal("expected seenNonBlack=true after non-black frame")
	}
	if g.shouldSample(false) {
		t.Fatal("steady-state off-curtain frames should skip sampling once non-black seen")
	}

	// DRM masked-out flag on a VISIBLE desktop (isBlack=false) must NOT trip.
	if abort, _ := g.observe(t0.Add(time.Second), true, false, true); abort {
		t.Fatal("visible desktop with DRM region must not trip curtain guard")
	}

	// Brief black flash (<800ms) followed by normal frame must reset without tripping.
	g.resetForEnable()
	if abort, _ := g.observe(t0, true, true, false); abort {
		t.Fatal("first black frame should not trip")
	}
	if abort, _ := g.observe(t0.Add(300*time.Millisecond), true, true, false); abort {
		t.Fatal("short black flash should not trip")
	}
	if abort, _ := g.observe(t0.Add(500*time.Millisecond), true, false, false); abort {
		t.Fatal("normal frame should reset streak")
	}

	// Sustained black frames after curtain on previously visible desktop trips at >=800ms.
	if abort, _ := g.observe(t0.Add(1000*time.Millisecond), true, true, false); abort {
		t.Fatal("frame 1 should not trip")
	}
	if abort, _ := g.observe(t0.Add(1400*time.Millisecond), true, true, false); abort {
		t.Fatal("frame 2 should not trip")
	}
	abort, reason := g.observe(t0.Add(1850*time.Millisecond), true, true, false)
	if !abort || reason != "dxgi_black_frames_after_curtain" {
		t.Fatalf("observe sustained black = (%v, %q), want (true, dxgi_black_frames_after_curtain)", abort, reason)
	}
	// Already tripped: subsequent frames must not double-trip.
	if abort2, _ := g.observe(t0.Add(2200*time.Millisecond), true, true, false); abort2 {
		t.Fatal("guard must trip at most once until resetForEnable")
	}

	// ProtectedContentMaskedOut + solid black trips rapidly (>=300ms, 2 frames).
	var gMasked curtainBlackFrameGuard
	if abort, _ := gMasked.observe(t0, true, true, true); abort {
		t.Fatal("first masked black frame should not trip immediately")
	}
	abort, reason = gMasked.observe(t0.Add(350*time.Millisecond), true, true, true)
	if !abort || reason != "dxgi_protected_content_masked_out" {
		t.Fatalf("observe masked black = (%v, %q), want (true, dxgi_protected_content_masked_out)", abort, reason)
	}

	// Curtain auto-enabled before first frame (seenNonBlack=false) still trips at >=2s.
	var gStartup curtainBlackFrameGuard
	for i := 0; i < 4; i++ {
		if abort, _ := gStartup.observe(t0.Add(time.Duration(i)*400*time.Millisecond), true, true, false); abort {
			t.Fatalf("startup frame %d tripped too early", i)
		}
	}
	abort, reason = gStartup.observe(t0.Add(2100*time.Millisecond), true, true, false)
	if !abort || reason != "dxgi_sustained_black_frames_with_curtain" {
		t.Fatalf("observe startup sustained black = (%v, %q), want (true, dxgi_sustained_black_frames_with_curtain)", abort, reason)
	}
}

func TestAbortPrivacyCurtainDisablesCurtainAndAudits(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "host-session.json")
	curtain := &fakeCurtain{}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	a := &agent{
		hostStatePath: statePath,
		curtain:       curtain,
		log:           logger,
	}
	s := &liveSession{
		id:           "sess-abort",
		controllerID: "ctrl-1",
		agent:        a,
		done:         make(chan struct{}),
	}
	a.current = s
	a.applyPrivacyCurtain(s, true, false)
	if !curtain.Active() || !s.privacyCurtain.Load() {
		t.Fatal("expected curtain active before abort")
	}

	a.abortPrivacyCurtain(s, "dxgi_black_frames_after_curtain", "auto disabled", "remote warning")
	if curtain.Active() || s.privacyCurtain.Load() {
		t.Fatal("expected abortPrivacyCurtain to disable curtain and clear session state")
	}
	state, err := hostsession.LoadState(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if state.PrivacyCurtain {
		t.Fatalf("expected published PrivacyCurtain=false after abort, got %#v", state)
	}
	if len(state.AuditEvents) == 0 {
		t.Fatal("expected abort audit event")
	}
}

func TestCaptureBackendSupportsPrivacyCurtainWithVDDMode(t *testing.T) {
	if captureBackendSupportsPrivacyCurtainWithMode("windows", "gdigrab", false) {
		t.Fatal("DWM privacy curtain must refuse gdigrab on Windows")
	}
	if !captureBackendSupportsPrivacyCurtainWithMode("windows", "gdigrab", true) {
		t.Fatal("Virtual-display privacy mode has no DWM overlay and must allow gdigrab fallback")
	}
	if !captureBackendSupportsPrivacyCurtainWithMode("windows", "dxgi", false) {
		t.Fatal("DXGI must support privacy curtain on Windows")
	}
}

func TestCurtainBlackFrameGuardHonorsTopologySwitchGraceWindow(t *testing.T) {
	var g curtainBlackFrameGuard
	t0 := time.Unix(1700000000, 0)
	// Session already saw normal frames before enabling VDD curtain.
	if abort, _ := g.observe(t0, false, false, false); abort {
		t.Fatal("initial normal frame must not trip")
	}
	// VDD switches CCD display topology; grant 3s reconfigure grace.
	g.resetForEnableWithGrace(t0, 3*time.Second)

	for i := 0; i < 6; i++ {
		if abort, _ := g.observe(t0.Add(time.Duration(i)*400*time.Millisecond), true, true, true); abort {
			t.Fatalf("transient black frame %d during CCD topology grace must not trip", i)
		}
	}
	// Once grace expires, sustained black frames still rescue the remote viewer.
	if abort, _ := g.observe(t0.Add(3100*time.Millisecond), true, true, false); abort {
		t.Fatal("first post-grace black frame should not trip immediately")
	}
	if abort, _ := g.observe(t0.Add(3500*time.Millisecond), true, true, false); abort {
		t.Fatal("second post-grace black frame should not trip yet")
	}
	abort, reason := g.observe(t0.Add(4000*time.Millisecond), true, true, false)
	if !abort || reason != "dxgi_black_frames_after_curtain" {
		t.Fatalf("post-grace sustained black = (%v, %q), want (true, dxgi_black_frames_after_curtain)", abort, reason)
	}
}

func TestShouldDeferPrivacyCurtainForAutoUnlockOnLockedWindowsHost(t *testing.T) {
	policy := hostsession.Policy{PrivacyCurtain: true, AutoUnlock: true}
	if !shouldDeferPrivacyCurtainForAutoUnlock(policy, true, "dev-phone-1", true, true) {
		t.Fatal("locked VDD host with eligible auto-unlock must defer privacy curtain until unlock completes")
	}
	if !shouldDeferPrivacyCurtainForAutoUnlock(policy, true, "dev-phone-1", true, false) {
		t.Fatal("locked WDA_EXCLUDEFROMCAPTURE host with eligible auto-unlock must also defer privacy curtain until unlock completes")
	}
	if shouldDeferPrivacyCurtainForAutoUnlock(policy, true, "dev-phone-1", false, true) {
		t.Fatal("unlocked VDD host must apply privacy curtain immediately")
	}
	if shouldDeferPrivacyCurtainForAutoUnlock(policy, true, "dev-phone-1", false, false) {
		t.Fatal("unlocked WDA_EXCLUDEFROMCAPTURE host must apply privacy curtain immediately")
	}
	if shouldDeferPrivacyCurtainForAutoUnlock(policy, false, "guest-1", true, true) {
		t.Fatal("untrusted/guest session without auto-unlock eligibility must not defer")
	}
	if shouldDeferPrivacyCurtainForAutoUnlock(policy, false, "guest-1", true, false) {
		t.Fatal("untrusted/guest non-VDD session without auto-unlock eligibility must not defer")
	}
}

func TestHostPresenceSessionKindAndAgentOnlyControlNoOps(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "host-session.json")
	curtain := &fakeCurtain{}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	a := &agent{
		hostStatePath: statePath,
		curtain:       curtain,
		log:           logger,
	}

	desktopSess := &liveSession{
		id:           "sess-desktop",
		controllerID: "ctrl-1",
		agent:        a,
		permissions:  protocol.DefaultAttendedPermissions(),
		done:         make(chan struct{}),
	}
	a.current = desktopSess
	desktopSess.hostStartedAt.Store(time.Now().UTC().Unix())
	desktopSess.publishHostPresence()
	gotDesktop, err := hostsession.LoadState(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if gotDesktop.SessionKind != protocol.SessionKindDesktop || gotDesktop.IsAgentCLI() {
		t.Fatalf("desktop state SessionKind = %q, IsAgentCLI = %v, want desktop/false", gotDesktop.SessionKind, gotDesktop.IsAgentCLI())
	}

	agentSess := &liveSession{
		id:           "sess-agent",
		controllerID: "ctrl-1",
		agent:        a,
		agentOnly:    true,
		permissions:  protocol.AgentOnlyPermissions(),
		done:         make(chan struct{}),
	}
	a.current = agentSess
	agentSess.hostStartedAt.Store(time.Now().UTC().Unix())
	agentSess.publishHostPresence()
	gotAgent, err := hostsession.LoadState(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if gotAgent.SessionKind != protocol.SessionKindAgent || !gotAgent.IsAgentCLI() {
		t.Fatalf("agent state SessionKind = %q, IsAgentCLI = %v, want agent/true", gotAgent.SessionKind, gotAgent.IsAgentCLI())
	}

	// Host desktop-only controls MUST be strict no-ops when current.agentOnly == true.
	a.setHostInputPaused(agentSess.id, true)
	a.setHostPrivacyCurtain(agentSess.id, true)
	a.setHostLocalPriority(agentSess.id, true)
	a.updateHostPermissions(agentSess.id, protocol.AllPermissions())

	if agentSess.paused.Load() {
		t.Fatal("setHostInputPaused mutated paused state on agentOnly session")
	}
	if agentSess.privacyCurtain.Load() || curtain.Active() || curtain.enableCalls != 0 {
		t.Fatalf("setHostPrivacyCurtain mutated curtain on agentOnly session: flag=%v active=%v calls=%d", agentSess.privacyCurtain.Load(), curtain.Active(), curtain.enableCalls)
	}
	if agentSess.localPriority.Load() {
		t.Fatal("setHostLocalPriority mutated localPriority on agentOnly session")
	}
	if perms := agentSess.currentPermissions(); perms != protocol.AgentOnlyPermissions() {
		t.Fatalf("updateHostPermissions mutated agentOnly permissions to %#v", perms)
	}
	agentSess.auditMu.Lock()
	auditCount := len(agentSess.auditEvents)
	agentSess.auditMu.Unlock()
	if auditCount != 0 {
		t.Fatalf("agentOnly control no-ops unexpectedly added %d audit events", auditCount)
	}
}

func TestShouldApplyDeferredPrivacyCurtainPreventsDoubleEnable(t *testing.T) {
	// When startHostPresence did NOT defer the curtain (deferCurtain=false),
	// maybeAutoUnlockLockedScreen must never concurrently call applyPrivacyCurtain.
	if shouldApplyDeferredPrivacyCurtain(false, true, false) {
		t.Fatal("must not apply privacy curtain in unlock goroutine when startHostPresence did not defer it")
	}
	if !shouldApplyDeferredPrivacyCurtain(true, true, false) {
		t.Fatal("expected deferred privacy curtain to apply when policy enables it and it is not active yet")
	}
	if shouldApplyDeferredPrivacyCurtain(true, false, false) {
		t.Fatal("must not apply privacy curtain when policy.PrivacyCurtain is false")
	}
	if shouldApplyDeferredPrivacyCurtain(true, true, true) {
		t.Fatal("must not re-apply privacy curtain when already active")
	}
}

func TestSessionClosedWaitsForInFlightCurtainBeforeAutoLock(t *testing.T) {
	dir := t.TempDir()
	policyPath := filepath.Join(dir, "host-policy.json")
	if err := hostsession.SavePolicy(policyPath, hostsession.Policy{
		PrivacyCurtain:       true,
		AutoLockOnDisconnect: true,
	}); err != nil {
		t.Fatal(err)
	}

	curtain := &blockingCurtain{
		entering: make(chan struct{}),
		release:  make(chan struct{}),
	}
	var lockCalledBeforeRelease atomic.Bool
	lockDone := make(chan struct{})
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	a := &agent{
		curtain:        curtain,
		hostPolicyPath: policyPath,
		log:            logger,
		gate:           unattended.NewGate(),
		pending:        make(map[string]*pendingApproval),
		lockScreen: func() error {
			select {
			case <-curtain.release:
			default:
				lockCalledBeforeRelease.Store(true)
			}
			close(lockDone)
			return nil
		},
	}
	s := &liveSession{
		id:           "session-lock-order",
		controllerID: "ctrl-1",
		agent:        a,
		done:         make(chan struct{}),
	}
	s.hostStartedAt.Store(time.Now().UTC().Unix())
	a.current = s

	applyDone := make(chan struct{})
	go func() {
		defer close(applyDone)
		a.applyPrivacyCurtain(s, true, true)
	}()

	<-curtain.entering

	closeDone := make(chan struct{})
	go func() {
		defer close(closeDone)
		a.sessionClosed(s)
	}()

	// Give sessionClosed time to reach waitPrivacyCurtainIdle; auto-lock must
	// NOT fire while applyPrivacyCurtain is still in flight.
	select {
	case <-lockDone:
		t.Fatal("auto-lock fired while applyPrivacyCurtain was still in flight")
	case <-time.After(40 * time.Millisecond):
	}

	close(curtain.release)
	<-applyDone
	<-closeDone

	if lockCalledBeforeRelease.Load() {
		t.Fatal("auto-lock ran before in-flight applyPrivacyCurtain finished")
	}
	if curtain.Active() {
		t.Fatal("privacy curtain remained active after sessionClosed + auto-lock")
	}
}

func TestApplyPrivacyCurtainCanceledEnableDoesNotFlipActiveOrEmitError(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "host-session.json")
	curtain := &fakeCurtain{enableErr: privacycurtain.ErrCanceled}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	a := &agent{
		hostStatePath: statePath,
		curtain:       curtain,
		log:           logger,
		gate:          unattended.NewGate(),
		pending:       make(map[string]*pendingApproval),
	}
	s := &liveSession{
		id:           "session-canceled-enable",
		controllerID: "ctrl-1",
		agent:        a,
		done:         make(chan struct{}),
	}
	a.current = s

	a.applyPrivacyCurtain(s, true, true)
	if s.privacyCurtain.Load() {
		t.Fatal("canceled Enable must not mark s.privacyCurtain=true")
	}
	s.auditMu.Lock()
	auditCount := len(s.auditEvents)
	s.auditMu.Unlock()
	if auditCount != 0 {
		t.Fatalf("canceled Enable must not emit failure audit events, got %d", auditCount)
	}
}

func TestDefaultPrivacyCurtainAutoEnablesWithoutPolicyFile(t *testing.T) {
	stubHostUnlockedForTest(t)
	dir := t.TempDir()
	statePath := filepath.Join(dir, "host-session.json")
	policyPath := filepath.Join(dir, "missing-host-policy.json")
	curtain := &fakeCurtain{}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	a := &agent{
		hostStatePath:  statePath,
		hostPolicyPath: policyPath,
		curtain:        curtain,
		log:            logger,
	}
	s := &liveSession{
		id:           "session-default-curtain",
		controllerID: "ctrl-1",
		agent:        a,
		done:         make(chan struct{}),
	}
	a.current = s
	s.startHostPresence()
	close(s.done)

	if !curtain.Active() || curtain.enableCalls != 1 {
		t.Fatalf("expected default privacy curtain enabled with 1 call, active=%v calls=%d", curtain.Active(), curtain.enableCalls)
	}
	state, err := hostsession.LoadState(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if !state.PrivacyCurtain {
		t.Fatalf("expected published PrivacyCurtain=true without policy file, got %#v", state)
	}
}

func TestDefaultPrivacyCurtainSkipsQuietlyWhenUnsupported(t *testing.T) {
	stubHostUnlockedForTest(t)
	dir := t.TempDir()
	statePath := filepath.Join(dir, "host-session.json")
	policyPath := filepath.Join(dir, "missing-host-policy.json")
	curtain := &fakeCurtain{enableErr: fmt.Errorf("%w: win10 1809", privacycurtain.ErrUnsupported)}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	a := &agent{
		hostStatePath:  statePath,
		hostPolicyPath: policyPath,
		curtain:        curtain,
		log:            logger,
	}
	s := &liveSession{
		id:           "session-unsupported-auto",
		controllerID: "ctrl-1",
		agent:        a,
		done:         make(chan struct{}),
	}
	a.current = s
	s.startHostPresence()

	state, err := hostsession.LoadState(statePath)
	if err != nil {
		t.Fatalf("expected active host state published even when auto curtain is unsupported: %v", err)
	}
	if !state.Active || state.PrivacyCurtain {
		t.Fatalf("expected active=true and PrivacyCurtain=false on unsupported host, got %#v", state)
	}
	if len(state.AuditEvents) != 0 {
		t.Fatalf("auto-enable ErrUnsupported must not record failure audit events, got %#v", state.AuditEvents)
	}

	// Explicit manual toggle on an unsupported host MUST still record a failure audit event.
	a.setHostPrivacyCurtain(s.id, true)
	close(s.done)
	state, err = hostsession.LoadState(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.AuditEvents) == 0 {
		t.Fatal("manual toggle ErrUnsupported must record failure audit event")
	}
}

func TestDefaultPrivacyCurtainSkippedOnHeadlessAndExplicitDisable(t *testing.T) {
	t.Run("headless_skips_auto_curtain", func(t *testing.T) {
		dir := t.TempDir()
		statePath := filepath.Join(dir, "host-session.json")
		policyPath := filepath.Join(dir, "missing-host-policy.json")
		curtain := &fakeCurtain{}
		a := &agent{
			hostStatePath:  statePath,
			hostPolicyPath: policyPath,
			curtain:        curtain,
			log:            slog.New(slog.NewTextHandler(io.Discard, nil)),
		}
		s := &liveSession{
			id:           "session-headless",
			controllerID: "ctrl-1",
			agent:        a,
			headless:     true,
			done:         make(chan struct{}),
		}
		a.current = s
		s.startHostPresence()
		a.setHostPrivacyCurtain(s.id, true)
		close(s.done)

		if curtain.enableCalls != 0 || curtain.Active() {
			t.Fatalf("headless session must not enable privacy curtain, calls=%d active=%v", curtain.enableCalls, curtain.Active())
		}
	})

	t.Run("explicit_v2_disable_skips_auto_curtain", func(t *testing.T) {
		dir := t.TempDir()
		statePath := filepath.Join(dir, "host-session.json")
		policyPath := filepath.Join(dir, "host-policy.json")
		if err := hostsession.SavePolicy(policyPath, hostsession.Policy{PrivacyCurtain: false}); err != nil {
			t.Fatal(err)
		}
		curtain := &fakeCurtain{}
		a := &agent{
			hostStatePath:  statePath,
			hostPolicyPath: policyPath,
			curtain:        curtain,
			log:            slog.New(slog.NewTextHandler(io.Discard, nil)),
		}
		s := &liveSession{
			id:           "session-explicit-off",
			controllerID: "ctrl-1",
			agent:        a,
			done:         make(chan struct{}),
		}
		a.current = s
		s.startHostPresence()
		close(s.done)

		if curtain.enableCalls != 0 || curtain.Active() {
			t.Fatalf("explicit v2 disable must not enable privacy curtain, calls=%d active=%v", curtain.enableCalls, curtain.Active())
		}
	})
}

func TestDefaultPrivacyCurtainDeferredOnLockedHostEvenWithoutAutoUnlock(t *testing.T) {
	origLocked := sessionLockedCheckFn
	origHostLocked := hostScreenLockedFn
	t.Cleanup(func() {
		sessionLockedCheckFn = origLocked
		hostScreenLockedFn = origHostLocked
	})

	t.Run("defers_while_locked_and_applies_once_on_manual_unlock", func(t *testing.T) {
		dir := t.TempDir()
		statePath := filepath.Join(dir, "host-session.json")
		policyPath := filepath.Join(dir, "missing-host-policy.json")
		curtain := &fakeCurtain{}
		a := &agent{
			hostStatePath:  statePath,
			hostPolicyPath: policyPath,
			curtain:        curtain,
			log:            slog.New(slog.NewTextHandler(io.Discard, nil)),
		}
		s := &liveSession{
			id:           "session-locked-manual-unlock",
			controllerID: "ctrl-1",
			agent:        a,
			done:         make(chan struct{}),
		}
		a.current = s

		sessionLockedCheckFn = func() bool { return true }
		s.startHostPresence()

		if curtain.enableCalls != 0 || curtain.Active() || !s.deferredAutoCurtain.Load() {
			t.Fatalf("expected curtain deferred while locked: calls=%d active=%v deferred=%v", curtain.enableCalls, curtain.Active(), s.deferredAutoCurtain.Load())
		}

		// Simulate manual unlock detected by screen lock sync.
		s.applyDeferredPrivacyCurtainAfterUnlock(true, 0)
		s.applyDeferredPrivacyCurtainAfterUnlock(true, 0) // idempotent
		close(s.done)

		if curtain.enableCalls != 1 || !curtain.Active() || s.deferredAutoCurtain.Load() {
			t.Fatalf("expected curtain enabled once after unlock: calls=%d active=%v deferred=%v", curtain.enableCalls, curtain.Active(), s.deferredAutoCurtain.Load())
		}
	})

	t.Run("manual_disable_while_locked_cancels_deferred_enable", func(t *testing.T) {
		dir := t.TempDir()
		statePath := filepath.Join(dir, "host-session.json")
		policyPath := filepath.Join(dir, "missing-host-policy.json")
		curtain := &fakeCurtain{}
		a := &agent{
			hostStatePath:  statePath,
			hostPolicyPath: policyPath,
			curtain:        curtain,
			log:            slog.New(slog.NewTextHandler(io.Discard, nil)),
		}
		s := &liveSession{
			id:           "session-locked-cancel-defer",
			controllerID: "ctrl-1",
			agent:        a,
			done:         make(chan struct{}),
		}
		a.current = s

		sessionLockedCheckFn = func() bool { return true }
		s.startHostPresence()
		a.setHostPrivacyCurtain(s.id, false)
		s.applyDeferredPrivacyCurtainAfterUnlock(true, 0)
		close(s.done)

		if curtain.enableCalls != 0 || curtain.Active() {
			t.Fatalf("manual disable while locked must cancel deferred auto curtain: calls=%d active=%v", curtain.enableCalls, curtain.Active())
		}
	})
}

func TestAutoPrivacyCurtainSkipsQuietlyOnIncompatibleBackend(t *testing.T) {
	if runtime.GOOS != "windows" {
		// Verify pure policy helper across platforms and exercise applyPrivacyCurtain directly.
		if captureBackendSupportsPrivacyCurtainWithMode("windows", "gdigrab", false) {
			t.Fatal("windows gdigrab without VDD must be marked incompatible")
		}
		return
	}
	dir := t.TempDir()
	statePath := filepath.Join(dir, "host-session.json")
	curtain := &fakeCurtain{}
	a := &agent{
		hostStatePath: statePath,
		curtain:       curtain,
		log:           slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	s := &liveSession{
		id:           "session-gdi-auto",
		controllerID: "ctrl-1",
		agent:        a,
		done:         make(chan struct{}),
	}
	s.activeCaptureBackend.Store("gdigrab")
	a.current = s

	a.applyPrivacyCurtain(s, true, true)
	state, err := hostsession.LoadState(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.AuditEvents) != 0 {
		t.Fatalf("auto-enable on incompatible backend must not emit failure audit events, got %#v", state.AuditEvents)
	}

	a.setHostPrivacyCurtain(s.id, true)
	close(s.done)
	state, err = hostsession.LoadState(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.AuditEvents) == 0 {
		t.Fatal("manual enable on incompatible backend must emit failure audit event")
	}
}

package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeSessionSource struct {
	mu sync.RWMutex
	id uint32
	ok bool
}

func (s *fakeSessionSource) ActiveSession() (uint32, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.id, s.ok, nil
}

func (s *fakeSessionSource) set(id uint32, ok bool) {
	s.mu.Lock()
	s.id = id
	s.ok = ok
	s.mu.Unlock()
}

type fakeChild struct {
	done        chan struct{}
	once        sync.Once
	killed      atomic.Bool
	mu          sync.Mutex
	exitCode    uint32
	hasExitCode bool
}

func newFakeChild() *fakeChild {
	return &fakeChild{done: make(chan struct{})}
}

func (c *fakeChild) Done() <-chan struct{} { return c.done }

func (c *fakeChild) ExitCode() (uint32, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.exitCode, c.hasExitCode
}

func (c *fakeChild) Kill() error {
	c.once.Do(func() {
		c.killed.Store(true)
		close(c.done)
	})
	return nil
}

func (c *fakeChild) exit() {
	c.once.Do(func() { close(c.done) })
}

func (c *fakeChild) exitWithCode(code uint32) {
	c.once.Do(func() {
		c.mu.Lock()
		c.exitCode = code
		c.hasExitCode = true
		c.mu.Unlock()
		close(c.done)
	})
}

type fakeLauncher struct {
	launches chan uint32
	mu       sync.Mutex
	children []*fakeChild
	failErr  error
	attempts atomic.Int32
}

func (l *fakeLauncher) Launch(sessionID uint32) (childProcess, error) {
	l.attempts.Add(1)
	l.mu.Lock()
	err := l.failErr
	l.mu.Unlock()
	if err != nil {
		return nil, err
	}
	child := newFakeChild()
	l.mu.Lock()
	l.children = append(l.children, child)
	l.mu.Unlock()
	l.launches <- sessionID
	return child, nil
}

func (l *fakeLauncher) setFail(err error) {
	l.mu.Lock()
	l.failErr = err
	l.mu.Unlock()
}

func (l *fakeLauncher) last() *fakeChild {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.children[len(l.children)-1]
}

func waitLaunch(t *testing.T, ch <-chan uint32, want uint32) {
	t.Helper()
	select {
	case got := <-ch:
		if got != want {
			t.Fatalf("session = %d, want %d", got, want)
		}
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for session %d", want)
	}
}

func waitKilled(t *testing.T, child *fakeChild) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if child.killed.Load() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("child was not killed")
}

func TestSessionRunnerLifecycle(t *testing.T) {
	source := &fakeSessionSource{}
	launcher := &fakeLauncher{launches: make(chan uint32, 8)}
	r := &sessionRunner{
		source:       source,
		launcher:     launcher,
		log:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		pollInterval: 5 * time.Millisecond,
		restartDelay: 20 * time.Millisecond,
	}
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		r.Run(ctx)
		close(finished)
	}()
	source.set(1, true)
	waitLaunch(t, launcher.launches, 1)
	first := launcher.last()

	select {
	case sid := <-launcher.launches:
		t.Fatalf("unexpected duplicate launch in session %d", sid)
	case <-time.After(40 * time.Millisecond):
	}

	source.set(2, true)
	waitLaunch(t, launcher.launches, 2)
	waitKilled(t, first)
	second := launcher.last()

	second.exit()
	waitLaunch(t, launcher.launches, 2)
	third := launcher.last()
	if third == second {
		t.Fatal("exited child was reused")
	}

	cancel()
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("runner did not stop")
	}
}

func TestSessionRunnerRestartsOnConfigOrAgentChange(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "service-agent.json")
	agentPath := filepath.Join(dir, "deskpeer-agent.exe")
	if err := os.WriteFile(cfgPath, []byte(`{"url":"https://43.139.148.5"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(agentPath, []byte("binary-v1"), 0o700); err != nil {
		t.Fatal(err)
	}

	source := &fakeSessionSource{id: 1, ok: true}
	launcher := &fakeLauncher{launches: make(chan uint32, 8)}
	r := &sessionRunner{
		source:       source,
		launcher:     launcher,
		log:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		pollInterval: 5 * time.Millisecond,
		restartDelay: 20 * time.Millisecond,
		configPath:   cfgPath,
		agentPath:    agentPath,
	}
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		r.Run(ctx)
		close(finished)
	}()
	defer func() {
		cancel()
		<-finished
	}()

	waitLaunch(t, launcher.launches, 1)
	first := launcher.last()

	// Modifying configPath restarts the running child.
	if err := os.WriteFile(cfgPath, []byte(`{"url":"https://43.139.148.5","device_name":"PC"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	waitKilled(t, first)
	waitLaunch(t, launcher.launches, 1)
	second := launcher.last()

	// Modifying agentPath also restarts the running child.
	if err := os.WriteFile(agentPath, []byte("binary-v2-longer"), 0o700); err != nil {
		t.Fatal(err)
	}
	waitKilled(t, second)
	waitLaunch(t, launcher.launches, 1)
}

func TestSessionRunnerBacksOffOnRapidExitAndResetsOnSessionUpdate(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "service-agent.json")
	sessionPath := filepath.Join(dir, "service-session.json")
	if err := os.WriteFile(cfgPath, []byte(`{"url":"https://43.139.148.5"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sessionPath, []byte(`{"refresh_token":"old"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	source := &fakeSessionSource{id: 1, ok: true}
	launcher := &fakeLauncher{launches: make(chan uint32, 16)}
	r := &sessionRunner{
		source:       source,
		launcher:     launcher,
		log:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		pollInterval: 5 * time.Millisecond,
		restartDelay: 25 * time.Millisecond,
		configPath:   cfgPath,
	}
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		r.Run(ctx)
		close(finished)
	}()
	defer func() {
		cancel()
		<-finished
	}()

	// Launch #1 and exit immediately (rapid failure 1 -> 25ms backoff).
	waitLaunch(t, launcher.launches, 1)
	launcher.last().exit()

	// Launch #2 and exit immediately (rapid failure 2 -> 50ms backoff).
	waitLaunch(t, launcher.launches, 1)
	launcher.last().exit()

	// Launch #3 and exit immediately (rapid failure 3 -> 100ms backoff).
	waitLaunch(t, launcher.launches, 1)
	launcher.last().exit()

	// Should NOT relaunch immediately within 40ms under backoff.
	select {
	case sid := <-launcher.launches:
		t.Fatalf("unexpected immediate relaunch %d during rapid-exit backoff", sid)
	case <-time.After(40 * time.Millisecond):
	}

	// Updating service-session.json clears backoff and relaunches promptly.
	if err := os.WriteFile(sessionPath, []byte(`{"refresh_token":"fresh-longer-token"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	waitLaunch(t, launcher.launches, 1)
}

func TestSessionRunnerDoesNotKillRunningChildOnSessionRefresh(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "service-agent.json")
	sessionPath := filepath.Join(dir, "service-session.json")
	if err := os.WriteFile(cfgPath, []byte(`{"url":"https://43.139.148.5"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sessionPath, []byte(`{"refresh_token":"token-v1"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	source := &fakeSessionSource{id: 1, ok: true}
	launcher := &fakeLauncher{launches: make(chan uint32, 8)}
	var sessionChanged atomic.Int32
	r := &sessionRunner{
		source:           source,
		launcher:         launcher,
		log:              slog.New(slog.NewTextHandler(io.Discard, nil)),
		pollInterval:     5 * time.Millisecond,
		restartDelay:     25 * time.Millisecond,
		configPath:       cfgPath,
		onSessionChanged: func() { sessionChanged.Add(1) },
	}
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		r.Run(ctx)
		close(finished)
	}()
	defer func() {
		cancel()
		<-finished
	}()

	waitLaunch(t, launcher.launches, 1)
	running := launcher.last()
	beforeRefresh := sessionChanged.Load()

	// Routine ~15m token refreshes rewrite service-session.json; healthy child must NOT be killed,
	// while onSessionChanged must fire so DACLs stay healed.
	if err := os.WriteFile(sessionPath, []byte(`{"refresh_token":"token-v2-refreshed-longer"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case sid := <-launcher.launches:
		t.Fatalf("running child was unexpectedly restarted (session=%d) on routine session refresh", sid)
	case <-time.After(60 * time.Millisecond):
	}
	if running.killed.Load() {
		t.Fatal("running healthy child was killed when service-session.json refreshed")
	}
	if sessionChanged.Load() <= beforeRefresh {
		t.Fatal("expected onSessionChanged callback to fire when service-session.json refreshed")
	}
}

func writeTestFileAtomic(t *testing.T, path string, data []byte) {
	t.Helper()
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		t.Fatal(err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		t.Fatal(err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		t.Fatal(err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		t.Fatal(err)
	}
}

func TestSessionRunnerYieldBackoffOnExitCode3AndResetsOnUpdate(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "service-agent.json")
	sessionPath := filepath.Join(dir, "service-session.json")
	if err := os.WriteFile(cfgPath, []byte(`{"url":"https://43.139.148.5"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sessionPath, []byte(`{"refresh_token":"initial"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	source := &fakeSessionSource{id: 1, ok: true}
	launcher := &fakeLauncher{launches: make(chan uint32, 8)}
	r := &sessionRunner{
		source:       source,
		launcher:     launcher,
		log:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		pollInterval: 5 * time.Millisecond,
		restartDelay: 15 * time.Millisecond,
		yieldBackoff: 300 * time.Millisecond,
		configPath:   cfgPath,
	}
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		r.Run(ctx)
		close(finished)
	}()
	defer func() {
		cancel()
		<-finished
	}()

	waitLaunch(t, launcher.launches, 1)
	launcher.last().exitWithCode(agentExitCodeAlreadyRunning)

	// Must NOT respawn at normal restartDelay (15ms) while in 300ms yield backoff.
	select {
	case sid := <-launcher.launches:
		t.Fatalf("unexpected relaunch (session=%d) during exit-code-3 yield backoff", sid)
	case <-time.After(75 * time.Millisecond):
	}

	// Updating service-session.json resets yield backoff immediately.
	writeTestFileAtomic(t, sessionPath, []byte(`{"refresh_token":"updated-session-token"}`))
	waitLaunch(t, launcher.launches, 1)

	// Yield again and confirm config update also resets yield backoff immediately.
	launcher.last().exitWithCode(agentExitCodeAlreadyRunning)
	select {
	case sid := <-launcher.launches:
		t.Fatalf("unexpected second relaunch (session=%d) during yield backoff", sid)
	case <-time.After(75 * time.Millisecond):
	}
	writeTestFileAtomic(t, cfgPath, []byte(`{"url":"https://43.139.148.5","device_name":"Updated"}`))
	waitLaunch(t, launcher.launches, 1)
}

func TestSessionRunnerUpdatesFingerprintsWhenLaunchFails(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "service-agent.json")
	if err := os.WriteFile(cfgPath, []byte(`{"url":"https://43.139.148.5"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	source := &fakeSessionSource{id: 1, ok: true}
	launcher := &fakeLauncher{launches: make(chan uint32, 8)}
	r := &sessionRunner{
		source:       source,
		launcher:     launcher,
		log:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		pollInterval: 5 * time.Millisecond,
		restartDelay: 120 * time.Millisecond,
		configPath:   cfgPath,
	}
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		r.Run(ctx)
		close(finished)
	}()
	defer func() {
		cancel()
		<-finished
	}()

	waitLaunch(t, launcher.launches, 1)
	first := launcher.last()

	// Make subsequent Launch fail, then modify config.
	launcher.setFail(errors.New("transient createprocess error"))
	before := launcher.attempts.Load()
	if err := os.WriteFile(cfgPath, []byte(`{"url":"https://43.139.148.5","device_name":"Changed"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	waitKilled(t, first)

	// Wait 60ms (< 120ms restartDelay): if lastConfigFP was NOT updated on failure,
	// every 5ms poll would re-detect the config change and hammer Launch (~12 times).
	time.Sleep(60 * time.Millisecond)
	attemptsDuringBackoff := launcher.attempts.Load() - before
	if attemptsDuringBackoff > 2 {
		t.Fatalf("Launch hammered %d times during restartDelay backoff after config change", attemptsDuringBackoff)
	}
}

func TestSessionRunnerRunsInitialTickImmediately(t *testing.T) {
	source := &fakeSessionSource{id: 1, ok: true}
	launcher := &fakeLauncher{launches: make(chan uint32, 4)}
	r := &sessionRunner{
		source:       source,
		launcher:     launcher,
		log:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		pollInterval: 10 * time.Second,
		restartDelay: 5 * time.Second,
	}
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		r.Run(ctx)
		close(finished)
	}()
	defer func() {
		cancel()
		<-finished
	}()

	select {
	case sid := <-launcher.launches:
		if sid != 1 {
			t.Fatalf("session = %d, want 1", sid)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("runner waited for pollInterval instead of running initial tick immediately")
	}
}

func TestSessionRunnerHealsDACLOnConfigChange(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "service-agent.json")
	if err := os.WriteFile(cfgPath, []byte(`{"url":"https://43.139.148.5","env":{"DESKPEER_SHARE_ONLY":"1"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	source := &fakeSessionSource{id: 1, ok: true}
	launcher := &fakeLauncher{launches: make(chan uint32, 4)}
	var heals atomic.Int32
	r := &sessionRunner{
		source:       source,
		launcher:     launcher,
		log:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		pollInterval: 5 * time.Millisecond,
		restartDelay: 10 * time.Millisecond,
		configPath:   cfgPath,
		onSessionChanged: func() {
			heals.Add(1)
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		r.Run(ctx)
		close(finished)
	}()
	defer func() {
		cancel()
		<-finished
	}()

	waitLaunch(t, launcher.launches, 1)
	first := launcher.last()
	before := heals.Load()
	if before < 1 {
		t.Fatalf("expected initial config fingerprint observation to heal DACL, heals=%d", before)
	}
	if err := os.WriteFile(cfgPath, []byte(`{"url":"https://43.139.148.5","env":{"DESKPEER_REPLACE_LOCK_MODE":"force"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	waitKilled(t, first)
	waitLaunch(t, launcher.launches, 1)
	if heals.Load() <= before {
		t.Fatalf("expected config change to re-heal DACL (before=%d after=%d)", before, heals.Load())
	}
}

func TestSessionRunnerSelfRestartsWhenServiceBinaryChangesAndIdle(t *testing.T) {
	dir := t.TempDir()
	svcPath := filepath.Join(dir, "deskpeer-service.exe")
	if err := os.WriteFile(svcPath, []byte("service-v1"), 0o700); err != nil {
		t.Fatal(err)
	}

	source := &fakeSessionSource{id: 1, ok: true}
	launcher := &fakeLauncher{launches: make(chan uint32, 4)}
	var selfRestartCalls atomic.Int32
	r := &sessionRunner{
		source:              source,
		launcher:            launcher,
		log:                 slog.New(slog.NewTextHandler(io.Discard, nil)),
		pollInterval:        5 * time.Millisecond,
		restartDelay:        10 * time.Millisecond,
		servicePath:         svcPath,
		canSelfRestart:      func() bool { return true },
		isHostSessionActive: func() bool { return false },
		onSelfBinaryChanged: func() { selfRestartCalls.Add(1) },
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	finished := make(chan struct{})
	go func() {
		r.Run(ctx)
		close(finished)
	}()

	waitLaunch(t, launcher.launches, 1)
	child := launcher.last()

	writeTestFileAtomic(t, svcPath, []byte("service-v2-updated"))

	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("runner did not exit for SCM self-restart after service binary changed while idle")
	}
	waitKilled(t, child)
	if got := selfRestartCalls.Load(); got != 1 {
		t.Fatalf("onSelfBinaryChanged calls = %d, want 1", got)
	}
}

func TestSessionRunnerDefersSelfRestartWhileHostSessionActive(t *testing.T) {
	dir := t.TempDir()
	svcPath := filepath.Join(dir, "deskpeer-service.exe")
	if err := os.WriteFile(svcPath, []byte("service-v1"), 0o700); err != nil {
		t.Fatal(err)
	}

	source := &fakeSessionSource{id: 1, ok: true}
	launcher := &fakeLauncher{launches: make(chan uint32, 4)}
	var hostActive atomic.Bool
	hostActive.Store(true)
	var selfRestartCalls atomic.Int32
	r := &sessionRunner{
		source:              source,
		launcher:            launcher,
		log:                 slog.New(slog.NewTextHandler(io.Discard, nil)),
		pollInterval:        5 * time.Millisecond,
		restartDelay:        10 * time.Millisecond,
		servicePath:         svcPath,
		canSelfRestart:      func() bool { return true },
		isHostSessionActive: func() bool { return hostActive.Load() },
		onSelfBinaryChanged: func() { selfRestartCalls.Add(1) },
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	finished := make(chan struct{})
	go func() {
		r.Run(ctx)
		close(finished)
	}()

	waitLaunch(t, launcher.launches, 1)
	child := launcher.last()

	writeTestFileAtomic(t, svcPath, []byte("service-v2-updated"))

	select {
	case <-finished:
		t.Fatal("runner exited for self-restart while an incoming host session was active")
	case <-time.After(60 * time.Millisecond):
	}
	if child.killed.Load() || selfRestartCalls.Load() != 0 {
		t.Fatalf("active host session was disrupted: killed=%v calls=%d", child.killed.Load(), selfRestartCalls.Load())
	}

	hostActive.Store(false)
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("runner did not self-restart after active host session ended")
	}
	waitKilled(t, child)
	if got := selfRestartCalls.Load(); got != 1 {
		t.Fatalf("onSelfBinaryChanged calls = %d, want 1", got)
	}
}

func TestSessionRunnerSkipsSelfRestartWhenRecoveryUnavailable(t *testing.T) {
	dir := t.TempDir()
	svcPath := filepath.Join(dir, "deskpeer-service.exe")
	if err := os.WriteFile(svcPath, []byte("service-v1"), 0o700); err != nil {
		t.Fatal(err)
	}

	source := &fakeSessionSource{id: 1, ok: true}
	launcher := &fakeLauncher{launches: make(chan uint32, 4)}
	var selfRestartCalls atomic.Int32
	r := &sessionRunner{
		source:              source,
		launcher:            launcher,
		log:                 slog.New(slog.NewTextHandler(io.Discard, nil)),
		pollInterval:        5 * time.Millisecond,
		restartDelay:        10 * time.Millisecond,
		servicePath:         svcPath,
		canSelfRestart:      func() bool { return false },
		isHostSessionActive: func() bool { return false },
		onSelfBinaryChanged: func() { selfRestartCalls.Add(1) },
	}
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		r.Run(ctx)
		close(finished)
	}()
	defer func() {
		cancel()
		<-finished
	}()

	waitLaunch(t, launcher.launches, 1)
	child := launcher.last()

	writeTestFileAtomic(t, svcPath, []byte("service-v2-updated"))

	select {
	case <-finished:
		t.Fatal("runner exited despite SCM recovery auto-restart being unavailable")
	case <-time.After(60 * time.Millisecond):
	}
	if child.killed.Load() || selfRestartCalls.Load() != 0 {
		t.Fatalf("unexpected restart without SCM recovery: killed=%v calls=%d", child.killed.Load(), selfRestartCalls.Load())
	}
}

func TestSessionRunnerHealsDACLOnAgentBinaryChange(t *testing.T) {
	dir := t.TempDir()
	agentPath := filepath.Join(dir, "deskpeer-agent.exe")
	if err := os.WriteFile(agentPath, []byte("agent-v1"), 0o700); err != nil {
		t.Fatal(err)
	}

	source := &fakeSessionSource{id: 1, ok: true}
	launcher := &fakeLauncher{launches: make(chan uint32, 4)}
	var heals atomic.Int32
	r := &sessionRunner{
		source:           source,
		launcher:         launcher,
		log:              slog.New(slog.NewTextHandler(io.Discard, nil)),
		pollInterval:     5 * time.Millisecond,
		restartDelay:     10 * time.Millisecond,
		agentPath:        agentPath,
		onSessionChanged: func() { heals.Add(1) },
	}
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		r.Run(ctx)
		close(finished)
	}()
	defer func() {
		cancel()
		<-finished
	}()

	waitLaunch(t, launcher.launches, 1)
	first := launcher.last()
	before := heals.Load()
	if before < 1 {
		t.Fatalf("expected initial agent fingerprint observation to heal DACL, heals=%d", before)
	}
	writeTestFileAtomic(t, agentPath, []byte("agent-v2-longer"))
	waitKilled(t, first)
	waitLaunch(t, launcher.launches, 1)
	if heals.Load() <= before {
		t.Fatalf("expected agent binary change to re-heal DACL (before=%d after=%d)", before, heals.Load())
	}
}

func TestSessionRunnerAuthExpiredLongBackoffAndInstantWakeOnSessionUpdate(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "service-agent.json")
	sessionPath := filepath.Join(dir, "service-session.json")
	if err := os.WriteFile(cfgPath, []byte(`{"url":"https://43.139.148.5"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sessionPath, []byte(`{"refresh_token":"expired-r1"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	source := &fakeSessionSource{id: 1, ok: true}
	launcher := &fakeLauncher{launches: make(chan uint32, 16)}
	var heals atomic.Int32
	r := &sessionRunner{
		source:                source,
		launcher:              launcher,
		log:                   slog.New(slog.NewTextHandler(io.Discard, nil)),
		pollInterval:          5 * time.Millisecond,
		restartDelay:          10 * time.Millisecond,
		authExpiredBackoff:    160 * time.Millisecond,
		authExpiredMaxBackoff: 640 * time.Millisecond,
		configPath:            cfgPath,
		onSessionChanged:      func() { heals.Add(1) },
	}
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		r.Run(ctx)
		close(finished)
	}()
	defer func() {
		cancel()
		<-finished
	}()

	// Launch #1 exits with agentExitCodeAuthExpired (4) -> enters 160ms backoff.
	waitLaunch(t, launcher.launches, 1)
	launcher.last().exitWithCode(agentExitCodeAuthExpired)

	select {
	case sid := <-launcher.launches:
		t.Fatalf("unexpected early relaunch %d during auth-expired backoff", sid)
	case <-time.After(80 * time.Millisecond):
	}

	// After 160ms backoff, launch #2 runs and exits with code 4 -> enters 320ms backoff.
	waitLaunch(t, launcher.launches, 1)
	launcher.last().exitWithCode(agentExitCodeAuthExpired)

	select {
	case sid := <-launcher.launches:
		t.Fatalf("unexpected early relaunch %d during second auth-expired backoff", sid)
	case <-time.After(100 * time.Millisecond):
	}

	// Updating service-session.json must clear the 320ms backoff and wake immediately.
	healsBefore := heals.Load()
	writeTestFileAtomic(t, sessionPath, []byte(`{"refresh_token":"fresh-independent-r2"}`))
	waitLaunch(t, launcher.launches, 1)
	if heals.Load() <= healsBefore {
		t.Fatalf("expected onSessionChanged to fire on session update (before=%d after=%d)", healsBefore, heals.Load())
	}
}

func TestSessionRunnerAuthExpiredSkipsBackoffWhenSessionAlreadyUpdatedOnExit(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "service-agent.json")
	sessionPath := filepath.Join(dir, "service-session.json")
	if err := os.WriteFile(cfgPath, []byte(`{"url":"https://43.139.148.5"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sessionPath, []byte(`{"refresh_token":"expired-r1"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	source := &fakeSessionSource{id: 1, ok: true}
	launcher := &fakeLauncher{launches: make(chan uint32, 8)}
	r := &sessionRunner{
		source:                source,
		launcher:              launcher,
		log:                   slog.New(slog.NewTextHandler(io.Discard, nil)),
		pollInterval:          5 * time.Millisecond,
		restartDelay:          10 * time.Millisecond,
		authExpiredBackoff:    5 * time.Second,
		authExpiredMaxBackoff: 10 * time.Second,
		configPath:            cfgPath,
	}
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		r.Run(ctx)
		close(finished)
	}()
	defer func() {
		cancel()
		<-finished
	}()

	waitLaunch(t, launcher.launches, 1)
	first := launcher.last()
	// Desktop writes a fresh session while child #1 is still exiting with code 4.
	writeTestFileAtomic(t, sessionPath, []byte(`{"refresh_token":"fresh-r2-already-on-disk"}`))
	time.Sleep(20 * time.Millisecond)
	first.exitWithCode(agentExitCodeAuthExpired)

	// Must relaunch promptly instead of sleeping 5s.
	select {
	case sid := <-launcher.launches:
		if sid != 1 {
			t.Fatalf("session = %d, want 1", sid)
		}
	case <-time.After(300 * time.Millisecond):
		t.Fatal("runner slept for authExpiredBackoff despite newer service-session.json already on disk")
	}
}

func TestSessionRunnerDefaultPollWakesWithinOneSecondOnSessionChange(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "service-agent.json")
	sessionPath := filepath.Join(dir, "service-session.json")
	if err := os.WriteFile(cfgPath, []byte(`{"url":"https://43.139.148.5"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sessionPath, []byte(`{"refresh_token":"old"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	source := &fakeSessionSource{id: 1, ok: true}
	launcher := &fakeLauncher{launches: make(chan uint32, 8)}
	r := &sessionRunner{
		source:                source,
		launcher:              launcher,
		log:                   slog.New(slog.NewTextHandler(io.Discard, nil)),
		authExpiredBackoff:    30 * time.Second,
		authExpiredMaxBackoff: 5 * time.Minute,
		configPath:            cfgPath,
	}
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		r.Run(ctx)
		close(finished)
	}()
	defer func() {
		cancel()
		<-finished
	}()

	waitLaunch(t, launcher.launches, 1)
	launcher.last().exitWithCode(agentExitCodeAuthExpired)
	time.Sleep(50 * time.Millisecond)

	start := time.Now()
	writeTestFileAtomic(t, sessionPath, []byte(`{"refresh_token":"fresh-token-subsecond"}`))
	select {
	case sid := <-launcher.launches:
		if sid != 1 {
			t.Fatalf("session = %d, want 1", sid)
		}
	case <-time.After(1100 * time.Millisecond):
		t.Fatalf("runner took too long (>1.1s) to wake after service-session.json update")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("wake latency = %v, want <= 1s", elapsed)
	}
}

func TestSessionRunnerIdlesOnPlaceholderConfigUntilPopulated(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "service-agent.json")
	if err := os.WriteFile(cfgPath, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	src := &fakeSessionSource{id: 1, ok: true}
	launcher := &fakeLauncher{launches: make(chan uint32, 4)}
	r := &sessionRunner{
		source:       src,
		launcher:     launcher,
		log:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		pollInterval: 15 * time.Millisecond,
		restartDelay: 20 * time.Millisecond,
		configPath:   cfgPath,
	}
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		r.Run(ctx)
		close(finished)
	}()
	defer func() {
		cancel()
		<-finished
	}()

	// Must remain peacefully idle while service-agent.json is the empty "{}" placeholder.
	select {
	case sid := <-launcher.launches:
		t.Fatalf("unexpected agent launch on empty placeholder config (session %d)", sid)
	case <-time.After(120 * time.Millisecond):
	}

	// Once DeskPeer signs in and populates service-agent.json, runner launches immediately.
	writeTestFileAtomic(t, cfgPath, []byte(`{"url":"https://43.139.148.5","env":{"DESKPEER_SESSION_PATH":"C:\\ProgramData\\DeskPeer\\service-session.json"}}`))
	waitLaunch(t, launcher.launches, 1)
}

func TestSessionRunnerDefersRestartWhileUpdateStagingActive(t *testing.T) {
	dir := t.TempDir()
	svcPath := filepath.Join(dir, "deskpeer-service.exe")
	agentPath := filepath.Join(dir, "DeskPeer.exe")
	if err := os.WriteFile(svcPath, []byte("service-v1"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(agentPath, []byte("agent-v1"), 0o700); err != nil {
		t.Fatal(err)
	}

	source := &fakeSessionSource{id: 1, ok: true}
	launcher := &fakeLauncher{launches: make(chan uint32, 4)}
	var selfRestartCalls atomic.Int32
	r := &sessionRunner{
		source:              source,
		launcher:            launcher,
		log:                 slog.New(slog.NewTextHandler(io.Discard, nil)),
		pollInterval:        5 * time.Millisecond,
		restartDelay:        10 * time.Millisecond,
		servicePath:         svcPath,
		agentPath:           agentPath,
		canSelfRestart:      func() bool { return true },
		isHostSessionActive: func() bool { return false },
		onSelfBinaryChanged: func() { selfRestartCalls.Add(1) },
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	finished := make(chan struct{})
	go func() {
		r.Run(ctx)
		close(finished)
	}()

	waitLaunch(t, launcher.launches, 1)
	child := launcher.last()

	// Simulate an active in-directory update swap by creating .update-staging/.in-progress.
	stagingDir := filepath.Join(dir, ".update-staging")
	if err := os.MkdirAll(stagingDir, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(stagingDir, ".in-progress")
	if err := os.WriteFile(marker, []byte("swapping"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Replace DeskPeer.exe and deskpeer-service.exe while staging marker is active.
	// Neither agent restart nor service self-restart may fire mid-swap.
	writeTestFileAtomic(t, agentPath, []byte("agent-v2-longer"))
	writeTestFileAtomic(t, svcPath, []byte("service-v2-updated"))

	select {
	case <-finished:
		t.Fatal("runner self-restarted while .update-staging/.in-progress was active")
	case sid := <-launcher.launches:
		t.Fatalf("runner restarted agent (session %d) while .update-staging/.in-progress was active", sid)
	case <-time.After(80 * time.Millisecond):
	}
	if child.killed.Load() || selfRestartCalls.Load() != 0 {
		t.Fatalf("update process was killed mid-swap: killed=%v selfRestartCalls=%d", child.killed.Load(), selfRestartCalls.Load())
	}

	// Clearing the staging marker must immediately allow the deferred restart to proceed.
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("runner did not self-restart after .update-staging/.in-progress cleared")
	}
	waitKilled(t, child)
	if got := selfRestartCalls.Load(); got != 1 {
		t.Fatalf("onSelfBinaryChanged calls = %d, want 1", got)
	}
}

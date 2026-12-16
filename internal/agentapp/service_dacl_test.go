package agentapp

import (
	"errors"
	"log/slog"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestHealServiceDataDirIfSystemGuardsOnLocalSystem(t *testing.T) {
	prevIsSystem := agentIsRunningAsSystemFn
	prevHeal := healServiceDataDirForSystemFn
	t.Cleanup(func() {
		agentIsRunningAsSystemFn = prevIsSystem
		healServiceDataDirForSystemFn = prevHeal
	})

	var calls atomic.Int32
	healServiceDataDirForSystemFn = func(_ *slog.Logger) {
		calls.Add(1)
	}

	agentIsRunningAsSystemFn = func() bool { return false }
	healServiceDataDirIfSystem(nil)
	if got := calls.Load(); got != 0 {
		t.Fatalf("non-system agent invoked service DACL heal %d times, want 0", got)
	}

	agentIsRunningAsSystemFn = func() bool { return true }
	healServiceDataDirIfSystem(nil)
	if got := calls.Load(); got != 1 {
		t.Fatalf("LocalSystem agent invoked service DACL heal %d times, want 1", got)
	}
}

func TestRunHealsServiceDataDirBeforeShareOnlyLockExit(t *testing.T) {
	prevIsSystem := agentIsRunningAsSystemFn
	prevHeal := healServiceDataDirForSystemFn
	t.Cleanup(func() {
		agentIsRunningAsSystemFn = prevIsSystem
		healServiceDataDirForSystemFn = prevHeal
	})

	var healCalls atomic.Int32
	agentIsRunningAsSystemFn = func() bool { return true }
	healServiceDataDirForSystemFn = func(_ *slog.Logger) {
		healCalls.Add(1)
	}

	dir := t.TempDir()
	idPath := filepath.Join(dir, "managed-agent-identity.json")
	logPath := filepath.Join(dir, "service-agent.log")
	releaseLock, err := acquireInstanceLock(idPath)
	if err != nil {
		t.Fatalf("acquireInstanceLock: %v", err)
	}
	defer releaseLock()

	t.Setenv("DESKPEER_SHARE_ONLY", "1")
	t.Setenv("DESKPEER_URL", "https://deskpeer.test")
	t.Setenv("DESKPEER_IDENTITY_PATH", idPath)
	t.Setenv("DESKPEER_LOG_FILE", logPath)
	t.Setenv("DESKPEER_REPLACE_LOCK_MODE", "")

	runErr := run()
	if !errors.Is(runErr, errAgentAlreadyRunning) {
		t.Fatalf("run() err = %v, want %v", runErr, errAgentAlreadyRunning)
	}
	if got := healCalls.Load(); got != 1 {
		t.Fatalf("LocalSystem agent exited with errAgentAlreadyRunning after %d DACL heals, want 1", got)
	}
}

func TestRunHealsServiceDataDirBeforeMissingCredentialsExit(t *testing.T) {
	prevIsSystem := agentIsRunningAsSystemFn
	prevHeal := healServiceDataDirForSystemFn
	t.Cleanup(func() {
		agentIsRunningAsSystemFn = prevIsSystem
		healServiceDataDirForSystemFn = prevHeal
	})

	var healCalls atomic.Int32
	agentIsRunningAsSystemFn = func() bool { return true }
	healServiceDataDirForSystemFn = func(_ *slog.Logger) {
		healCalls.Add(1)
	}

	dir := t.TempDir()
	t.Setenv("DESKPEER_SHARE_ONLY", "")
	t.Setenv("DESKPEER_EMAIL", "")
	t.Setenv("DESKPEER_PASSWORD", "")
	t.Setenv("DESKPEER_CREDENTIALS_FILE", "")
	t.Setenv("DESKPEER_SESSION_PATH", filepath.Join(dir, "missing-session.json"))

	if err := run(); err == nil {
		t.Fatal("expected run() to fail when credentials and session are missing")
	}
	if got := healCalls.Load(); got != 1 {
		t.Fatalf("LocalSystem agent invoked service DACL heal %d times before missing-credential exit, want 1", got)
	}
}

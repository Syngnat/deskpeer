package agentapp

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"syngnat.top/deskpeer/internal/autostart"
)

func TestAgentProcessExitCodePreventsLaunchdAndSystemdCrashLoops(t *testing.T) {
	envOf := func(kv map[string]string) func(string) string {
		return func(key string) string { return kv[key] }
	}
	transientErr := errors.New("dial tcp: network unreachable")
	wrappedAuthErr := fmt.Errorf("%w: invalid refresh token", errAgentAuthExit)

	cases := []struct {
		name     string
		goos     string
		env      map[string]string
		err      error
		wantCode int
		wantLog  bool
	}{
		{
			name:     "launchd via XPC_SERVICE_NAME yields cleanly on already-running",
			goos:     "darwin",
			env:      map[string]string{"XPC_SERVICE_NAME": autostart.LaunchdLabel},
			err:      errAgentAlreadyRunning,
			wantCode: 0,
			wantLog:  false,
		},
		{
			name:     "launchd via DESKPEER_LAUNCHD_AGENT yields cleanly on already-running",
			goos:     "darwin",
			env:      map[string]string{"DESKPEER_LAUNCHD_AGENT": "1"},
			err:      errAgentAlreadyRunning,
			wantCode: 0,
			wantLog:  false,
		},
		{
			name:     "launchd exits 0 on permanent auth error instead of 10s loop",
			goos:     "darwin",
			env:      map[string]string{"XPC_SERVICE_NAME": autostart.LaunchdLabel},
			err:      wrappedAuthErr,
			wantCode: 0,
			wantLog:  true,
		},
		{
			name:     "launchd exits 0 when signed out without credentials",
			goos:     "darwin",
			env:      map[string]string{"XPC_SERVICE_NAME": autostart.LaunchdLabel},
			err:      errAgentMissingCredentials,
			wantCode: 0,
			wantLog:  true,
		},
		{
			name:     "launchd still exits 1 on transient failure so KeepAlive retries",
			goos:     "darwin",
			env:      map[string]string{"XPC_SERVICE_NAME": autostart.LaunchdLabel},
			err:      transientErr,
			wantCode: 1,
			wantLog:  true,
		},
		{
			name: "GUI-managed macOS child keeps exit code 3 even if XPC_SERVICE_NAME inherited",
			goos: "darwin",
			env: map[string]string{
				"XPC_SERVICE_NAME":    autostart.LaunchdLabel,
				"DESKPEER_PARENT_PID": "33783",
			},
			err:      errAgentAlreadyRunning,
			wantCode: agentExitAlreadyRunning,
			wantLog:  true,
		},
		{
			name: "GUI-managed macOS child keeps exit code 4 on auth expiry",
			goos: "darwin",
			env: map[string]string{
				"DESKPEER_LAUNCHD_AGENT": "1",
				"DESKPEER_PARENT_PID":    "33783",
			},
			err:      wrappedAuthErr,
			wantCode: agentExitAuthExpired,
			wantLog:  true,
		},
		{
			name:     "linux systemd keeps exit code 3 for RestartPreventExitStatus",
			goos:     "linux",
			env:      map[string]string{"INVOCATION_ID": "abc123"},
			err:      errAgentAlreadyRunning,
			wantCode: agentExitAlreadyRunning,
			wantLog:  true,
		},
		{
			name:     "linux systemd maps missing credentials to exit code 4",
			goos:     "linux",
			env:      map[string]string{"INVOCATION_ID": "abc123"},
			err:      errAgentMissingCredentials,
			wantCode: agentExitAuthExpired,
			wantLog:  true,
		},
		{
			name:     "interactive CLI keeps exit code 1 for missing credentials",
			goos:     "linux",
			env:      map[string]string{},
			err:      errAgentMissingCredentials,
			wantCode: 1,
			wantLog:  true,
		},
		{
			name:     "windows service keeps exit codes 3 and 4",
			goos:     "windows",
			env:      map[string]string{"XPC_SERVICE_NAME": autostart.LaunchdLabel},
			err:      errAgentAlreadyRunning,
			wantCode: agentExitAlreadyRunning,
			wantLog:  true,
		},
		{
			name:     "nil error exits 0 without error logging",
			goos:     "darwin",
			env:      map[string]string{},
			err:      nil,
			wantCode: 0,
			wantLog:  false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := agentProcessExitCode(tc.err, tc.goos, envOf(tc.env))
			if got != tc.wantCode {
				t.Fatalf("agentProcessExitCode = %d, want %d", got, tc.wantCode)
			}
			if gotLog := shouldWriteAgentExitError(tc.err, got); gotLog != tc.wantLog {
				t.Fatalf("shouldWriteAgentExitError = %v, want %v", gotLog, tc.wantLog)
			}
		})
	}
}

func TestRunProbesInstanceLockBeforeAppKitAndCredentials(t *testing.T) {
	dir := t.TempDir()
	idPath := filepath.Join(dir, "agent-identity.json")
	lockPath := instanceLockPath(idPath)

	// Hold the canonical instance lock with a live process metadata entry so a
	// second agent instance without replace permissions must exit immediately.
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatalf("open lock file: %v", err)
	}
	t.Cleanup(func() {
		_ = unlockInstanceFile(f)
		_ = f.Close()
	})
	if err := lockInstanceFile(f); err != nil {
		t.Fatalf("lock instance file: %v", err)
	}
	holder := currentExecutableMeta()
	holder.PID = os.Getpid() + 100000
	writeInstanceLockState(f, lockPath, holder)

	t.Setenv("DESKPEER_IDENTITY_PATH", idPath)
	t.Setenv("DESKPEER_SESSION_PATH", filepath.Join(dir, "missing-session.json"))
	t.Setenv("DESKPEER_EMAIL", "")
	t.Setenv("DESKPEER_PASSWORD", "")
	t.Setenv("DESKPEER_CREDENTIALS_FILE", "")
	t.Setenv("DESKPEER_REPLACE_LOCK_MODE", "")
	t.Setenv("DESKPEER_SHARE_ONLY", "")
	t.Setenv("DESKPEER_LOG_FILE", filepath.Join(dir, "agent.log"))

	origPolicyFn := configureAgentBackgroundPolicyFn
	policyCalls := 0
	configureAgentBackgroundPolicyFn = func() { policyCalls++ }
	t.Cleanup(func() { configureAgentBackgroundPolicyFn = origPolicyFn })

	// Account-mode duplicate must return errAgentAlreadyRunning (not
	// errAgentMissingCredentials) and must never touch AppKit.
	if err := run(); !errors.Is(err, errAgentAlreadyRunning) {
		t.Fatalf("run() err = %v, want errAgentAlreadyRunning", err)
	}
	if policyCalls != 0 {
		t.Fatalf("configureAgentBackgroundPolicyFn called %d times on blocked account agent, want 0", policyCalls)
	}

	// Share-only duplicate must likewise never touch AppKit before acquiring the lock.
	t.Setenv("DESKPEER_SHARE_ONLY", "1")
	if err := run(); !errors.Is(err, errAgentAlreadyRunning) {
		t.Fatalf("run(share-only) err = %v, want errAgentAlreadyRunning", err)
	}
	if policyCalls != 0 {
		t.Fatalf("configureAgentBackgroundPolicyFn called %d times on blocked share-only agent, want 0", policyCalls)
	}
}

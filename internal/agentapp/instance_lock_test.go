package agentapp

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/sessionstore"
)

func TestAcquireInstanceLockPreventsDuplicateSameIdentity(t *testing.T) {
	dir := t.TempDir()
	identityA := filepath.Join(dir, "identity-a.json")
	identityB := filepath.Join(dir, "identity-b.json")

	releaseA, err := acquireInstanceLock(identityA)
	if err != nil {
		t.Fatalf("first acquire failed: %v", err)
	}

	if _, err := acquireInstanceLock(identityA); !errors.Is(err, errAgentAlreadyRunning) {
		t.Fatalf("second acquire err = %v, want errAgentAlreadyRunning", err)
	}

	releaseB, err := acquireInstanceLock(identityB)
	if err != nil {
		t.Fatalf("distinct identity acquire failed: %v", err)
	}
	releaseB()

	releaseA()
	releaseA2, err := acquireInstanceLock(identityA)
	if err != nil {
		t.Fatalf("re-acquire after release failed: %v", err)
	}
	releaseA2()
}

func TestShouldReplaceLockHolder(t *testing.T) {
	self := instanceLockMeta{
		PID:       200,
		Exe:       "/app/deskpeer-agent",
		MTimeNS:   1000,
		Size:      5000,
		ShareOnly: false,
		ServerURL: "https://43.139.148.5",
	}
	sameOtherPID := instanceLockMeta{
		PID:       100,
		Exe:       "/app/deskpeer-agent",
		MTimeNS:   1000,
		Size:      5000,
		ShareOnly: false,
		ServerURL: "https://43.139.148.5",
	}

	if shouldReplaceLockHolder(replaceLockModeNone, sameOtherPID, self) {
		t.Fatal("empty mode must never replace")
	}
	if shouldReplaceLockHolder(replaceLockModeStale, sameOtherPID, self) {
		t.Fatal("stale mode must not replace matching binary (duplicate storm guard)")
	}
	if !shouldReplaceLockHolder(replaceLockModeForce, sameOtherPID, self) {
		t.Fatal("force mode must replace matching binary")
	}
	if shouldReplaceLockHolder(replaceLockModeForce, self, self) {
		t.Fatal("must never replace self PID")
	}
	for name, holder := range map[string]instanceLockMeta{
		"legacy_no_exe":     {PID: 100},
		"different_exe":     {PID: 100, Exe: "/other/deskpeer-agent", MTimeNS: 1000, Size: 5000, ShareOnly: false, ServerURL: "https://43.139.148.5"},
		"different_mtime":   {PID: 100, Exe: "/app/deskpeer-agent", MTimeNS: 999, Size: 5000, ShareOnly: false, ServerURL: "https://43.139.148.5"},
		"different_size":    {PID: 100, Exe: "/app/deskpeer-agent", MTimeNS: 1000, Size: 4999, ShareOnly: false, ServerURL: "https://43.139.148.5"},
		"share_only_vs_acc":   {PID: 100, Exe: "/app/deskpeer-agent", MTimeNS: 1000, Size: 5000, ShareOnly: true, ServerURL: "https://43.139.148.5"},
		"different_server":    {PID: 100, Exe: "/app/deskpeer-agent", MTimeNS: 1000, Size: 5000, ShareOnly: false, ServerURL: "https://old.example"},
		"legacy_empty_server": {PID: 100, Exe: "/app/deskpeer-agent", MTimeNS: 1000, Size: 5000, ShareOnly: false, ServerURL: ""},
	} {
		if !shouldReplaceLockHolder(replaceLockModeStale, holder, self) {
			t.Fatalf("%s: expected stale mode to replace holder %+v", name, holder)
		}
	}

	shareSelf := self
	shareSelf.ShareOnly = true
	if shouldReplaceLockHolder(replaceLockModeStale, sameOtherPID, shareSelf) {
		t.Fatal("stale mode must NOT allow anonymous share-only agent to replace live signed-in account agent")
	}
	mismatchedLiveAccount := instanceLockMeta{
		PID:       100,
		Exe:       "/other/deskpeer-agent",
		MTimeNS:   999,
		Size:      1234,
		ShareOnly: false,
		ServerURL: "https://other.example",
	}
	if shouldReplaceLockHolder(replaceLockModeStale, mismatchedLiveAccount, shareSelf) {
		t.Fatal("stale mode must NOT allow anonymous share-only agent to replace live signed-in account agent even when metadata differs")
	}

	prevAlive := parentProcessAliveFn
	t.Cleanup(func() { parentProcessAliveFn = prevAlive })
	parentProcessAliveFn = func(pid int) bool { return pid == 500 }

	liveParentHolder := instanceLockMeta{
		PID:       100,
		ParentPID: 500,
		Exe:       "/app/deskpeer-agent",
		MTimeNS:   1000,
		Size:      5000,
		ShareOnly: false,
		ServerURL: "https://43.139.148.5",
	}
	if shouldReplaceLockHolder(replaceLockModeStale, liveParentHolder, self) {
		t.Fatal("stale mode must not replace matching binary whose parent DeskPeer is still alive")
	}
	if shouldReplaceLockHolder(replaceLockModeStale, liveParentHolder, shareSelf) {
		t.Fatal("stale mode must not allow share-only to replace account agent whose parent DeskPeer is still alive")
	}

	deadParentHolder := instanceLockMeta{
		PID:       100,
		ParentPID: 501,
		Exe:       "/app/deskpeer-agent",
		MTimeNS:   1000,
		Size:      5000,
		ShareOnly: false,
		ServerURL: "https://43.139.148.5",
	}
	if !shouldReplaceLockHolder(replaceLockModeStale, deadParentHolder, self) {
		t.Fatal("stale mode must replace matching binary whose parent DeskPeer is dead")
	}
	if !shouldReplaceLockHolder(replaceLockModeStale, deadParentHolder, shareSelf) {
		t.Fatal("stale mode should allow share-only to replace orphaned account agent whose parent DeskPeer is dead")
	}

	sysSelf := self
	sysSelf.IsSystem = true
	if !shouldReplaceLockHolder(replaceLockModeStale, liveParentHolder, sysSelf) {
		t.Fatal("signed-in LocalSystem service agent must reclaim lock from live non-system user-mode agent")
	}
	sysHolder := liveParentHolder
	sysHolder.IsSystem = true
	if shouldReplaceLockHolder(replaceLockModeStale, sysHolder, self) {
		t.Fatal("non-system user-mode agent must NOT preempt live signed-in LocalSystem service agent under stale mode")
	}
	if shouldReplaceLockHolder(replaceLockModeForce, sysHolder, self) {
		t.Fatal("non-system user-mode agent must NOT preempt live signed-in LocalSystem service agent even under force mode")
	}
	sysShareOnlyHolder := sysHolder
	sysShareOnlyHolder.ShareOnly = true
	if !shouldReplaceLockHolder(replaceLockModeForce, sysShareOnlyHolder, self) {
		t.Fatal("signed-in user-mode agent must still replace a signed-out ShareOnly LocalSystem holder under force mode")
	}
	if !shouldReplaceLockHolder(replaceLockModeForce, sysHolder, sysSelf) {
		t.Fatal("LocalSystem service agent must still replace an older LocalSystem holder under force mode")
	}
}

func TestReadInstanceLockMetaFallbackToLegacyPID(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "identity.json.lock")
	if err := os.WriteFile(lockPath, []byte("4321\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := readInstanceLockMeta(lockPath)
	if got.PID != 4321 || got.Exe != "" || got.MTimeNS != 0 {
		t.Fatalf("legacy readInstanceLockMeta = %+v", got)
	}

	meta := instanceLockMeta{PID: 9876, Exe: "/opt/deskpeer-agent", MTimeNS: 123456, Size: 789}
	data, err := json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(instanceLockMetaPath(lockPath), data, 0o600); err != nil {
		t.Fatal(err)
	}
	got = readInstanceLockMeta(lockPath)
	if got != meta {
		t.Fatalf("meta readInstanceLockMeta = %+v, want %+v", got, meta)
	}
}

func TestHelperLockHolderProcess(t *testing.T) {
	idPath := os.Getenv("DESKPEER_TEST_LOCK_IDENTITY")
	if idPath == "" {
		return
	}
	release, err := acquireInstanceLock(idPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "helper lock:", err)
		os.Exit(2)
	}
	defer release()
	fmt.Printf("READY %d\n", os.Getpid())
	time.Sleep(15 * time.Second)
}

func TestAcquireInstanceLockReplacesStaleHolderSubprocess(t *testing.T) {
	idPath := filepath.Join(t.TempDir(), "managed-agent-identity.json")
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperLockHolderProcess$")
	cmd.Env = append(os.Environ(), "DESKPEER_TEST_LOCK_IDENTITY="+idPath)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	helperPID := cmd.Process.Pid
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	})

	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatalf("wait helper ready: %v", err)
	}
	if line != fmt.Sprintf("READY %s\n", strconv.Itoa(helperPID)) {
		t.Fatalf("unexpected helper output %q", line)
	}

	prevVerify := verifyAgentProcessFn
	verifyAgentProcessFn = func(pid int) bool { return pid == helperPID }
	t.Cleanup(func() { verifyAgentProcessFn = prevVerify })

	// Matching binary metadata in stale mode must keep the running holder intact.
	if _, err := acquireInstanceLockWithMode(idPath, replaceLockModeStale, nil); !errors.Is(err, errAgentAlreadyRunning) {
		t.Fatalf("stale mode with matching metadata err = %v, want errAgentAlreadyRunning", err)
	}

	// Simulate an outdated binary holding the lock -> stale mode must replace it.
	lockPath := instanceLockPath(idPath)
	meta := readInstanceLockMeta(lockPath)
	meta.MTimeNS -= 1000
	staleBytes, err := json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(instanceLockMetaPath(lockPath), staleBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	release, err := acquireInstanceLockWithMode(idPath, replaceLockModeStale, nil)
	if err != nil {
		t.Fatalf("stale mode with outdated metadata failed: %v", err)
	}
	release()
}

func TestAcquireInstanceLockReplacesOrphanedSameBinarySubprocess(t *testing.T) {
	idPath := filepath.Join(t.TempDir(), "managed-agent-identity.json")
	// Spawn a short-lived dummy parent process so we get a guaranteed-dead PID.
	deadParentCmd := exec.Command(os.Args[0], "-test.run=^TestHelperLockHolderProcess$")
	if err := deadParentCmd.Run(); err != nil {
		t.Fatalf("run dummy parent: %v", err)
	}
	deadParentPID := deadParentCmd.Process.Pid

	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperLockHolderProcess$")
	cmd.Env = append(
		os.Environ(),
		"DESKPEER_TEST_LOCK_IDENTITY="+idPath,
		"DESKPEER_PARENT_PID="+strconv.Itoa(deadParentPID),
	)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	helperPID := cmd.Process.Pid
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	})

	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatalf("wait helper ready: %v", err)
	}
	if line != fmt.Sprintf("READY %s\n", strconv.Itoa(helperPID)) {
		t.Fatalf("unexpected helper output %q", line)
	}

	prevVerify := verifyAgentProcessFn
	verifyAgentProcessFn = func(pid int) bool { return pid == helperPID }
	t.Cleanup(func() { verifyAgentProcessFn = prevVerify })

	// Same binary, same mtime, same size — but its parent DeskPeer PID is dead.
	// Stale mode must take over ownership so DeskPeer can cleanly manage and stop it.
	release, err := acquireInstanceLockWithMode(idPath, replaceLockModeStale, nil)
	if err != nil {
		t.Fatalf("stale mode failed to replace orphaned same-binary agent: %v", err)
	}
	release()
}

func TestAcquireInstanceLockCanonicalizesDefaultAgentIdentities(t *testing.T) {
	dir := t.TempDir()
	managedID := filepath.Join(dir, "managed-agent-identity.json")
	standaloneID := filepath.Join(dir, "agent-identity.json")

	release, err := acquireInstanceLock(managedID)
	if err != nil {
		t.Fatalf("acquire managed identity lock failed: %v", err)
	}
	defer release()

	if _, err := acquireInstanceLock(standaloneID); !errors.Is(err, errAgentAlreadyRunning) {
		t.Fatalf("standalone agent-identity.json acquire err = %v, want errAgentAlreadyRunning", err)
	}
	if got := instanceLockPath(managedID); got != instanceLockPath(standaloneID) {
		t.Fatalf("canonical lock mismatch: %q vs %q", got, instanceLockPath(standaloneID))
	}
}

func TestHelperCooperativeYieldLockHolderProcess(t *testing.T) {
	idPath := os.Getenv("DESKPEER_TEST_COOP_YIELD_IDENTITY")
	if idPath == "" {
		return
	}
	release, err := acquireInstanceLock(idPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "helper coop lock:", err)
		os.Exit(2)
	}
	defer release()
	lockPath := instanceLockPath(idPath)
	var yieldDelay time.Duration
	if raw := os.Getenv("DESKPEER_TEST_COOP_YIELD_DELAY_MS"); raw != "" {
		if ms, err := strconv.Atoi(raw); err == nil && ms > 0 {
			yieldDelay = time.Duration(ms) * time.Millisecond
		}
	}
	fmt.Printf("READY %d\n", os.Getpid())
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if shouldYieldInstanceLock(lockPath, os.Getpid()) {
			if yieldDelay > 0 {
				time.Sleep(yieldDelay)
			}
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func TestAcquireInstanceLockCooperativeYieldWhenTerminateDenied(t *testing.T) {
	idPath := filepath.Join(t.TempDir(), "managed-agent-identity.json")
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperCooperativeYieldLockHolderProcess$")
	cmd.Env = append(os.Environ(), "DESKPEER_TEST_COOP_YIELD_IDENTITY="+idPath)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	helperPID := cmd.Process.Pid
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	})

	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatalf("wait helper ready: %v", err)
	}
	if line != fmt.Sprintf("READY %s\n", strconv.Itoa(helperPID)) {
		t.Fatalf("unexpected helper output %q", line)
	}

	prevVerify := verifyAgentProcessFn
	prevTerminate := terminateAgentProcessFn
	verifyAgentProcessFn = func(pid int) bool { return pid == helperPID }
	terminateAgentProcessFn = func(pid int, force bool) error { return errors.New("access is denied") }
	t.Cleanup(func() {
		verifyAgentProcessFn = prevVerify
		terminateAgentProcessFn = prevTerminate
	})

	release, err := acquireInstanceLockWithMode(idPath, replaceLockModeForce, nil)
	if err != nil {
		t.Fatalf("expected cooperative yield to allow lock acquisition despite TerminateProcess denial: %v", err)
	}
	release()
}

func TestRunAuthenticatesBeforeReplacingExistingInstanceLock(t *testing.T) {
	dir := t.TempDir()
	idPath := filepath.Join(dir, "managed-agent-identity.json")
	sessPath := filepath.Join(dir, "service-session.json")
	logPath := filepath.Join(dir, "agent.log")
	crashPath := filepath.Join(dir, "agent-crash.log")

	if err := sessionstore.SaveSession(sessPath, sessionstore.Session{RefreshToken: "expired-refresh-token"}); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"invalid refresh token"}`, http.StatusUnauthorized)
	}))
	defer srv.Close()

	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperLockHolderProcess$")
	cmd.Env = append(os.Environ(), "DESKPEER_TEST_LOCK_IDENTITY="+idPath)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	helperPID := cmd.Process.Pid
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	})
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatalf("wait helper ready: %v", err)
	}
	if line != fmt.Sprintf("READY %s\n", strconv.Itoa(helperPID)) {
		t.Fatalf("unexpected helper output %q", line)
	}

	var terminateCalls atomic.Int32
	prevVerify := verifyAgentProcessFn
	prevTerminate := terminateAgentProcessFn
	verifyAgentProcessFn = func(pid int) bool { return pid == helperPID }
	terminateAgentProcessFn = func(pid int, force bool) error {
		terminateCalls.Add(1)
		return nil
	}
	t.Cleanup(func() {
		verifyAgentProcessFn = prevVerify
		terminateAgentProcessFn = prevTerminate
	})

	t.Setenv("DESKPEER_SHARE_ONLY", "")
	t.Setenv("DESKPEER_URL", srv.URL)
	t.Setenv("DESKPEER_SESSION_PATH", sessPath)
	t.Setenv("DESKPEER_IDENTITY_PATH", idPath)
	t.Setenv("DESKPEER_LOG_FILE", logPath)
	t.Setenv("DESKPEER_AGENT_CRASH_LOG_PATH", crashPath)
	t.Setenv("DESKPEER_REPLACE_LOCK_MODE", replaceLockModeForce)
	t.Setenv("DESKPEER_PARENT_PID", "")

	if err := run(); err == nil {
		t.Fatal("expected run() to fail with 401 restore error")
	}
	if terminateCalls.Load() != 0 {
		t.Fatalf("401 auth failure displaced existing agent lock holder (%d terminate calls)", terminateCalls.Load())
	}
	if _, err := acquireInstanceLock(idPath); !errors.Is(err, errAgentAlreadyRunning) {
		t.Fatalf("expected helper process to still hold lock, got err=%v", err)
	}
}

func TestAcquireInstanceLockCooperativeYieldWhenVerifyDenied(t *testing.T) {
	for _, tc := range []struct {
		name    string
		delayMS string
	}{
		{name: "immediate_yield_before_verify", delayMS: "0"},
		{name: "delayed_yield_after_verify_denied", delayMS: "550"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			idPath := filepath.Join(t.TempDir(), "managed-agent-identity.json")
			cmd := exec.Command(os.Args[0], "-test.run=^TestHelperCooperativeYieldLockHolderProcess$")
			cmd.Env = append(os.Environ(),
				"DESKPEER_TEST_COOP_YIELD_IDENTITY="+idPath,
				"DESKPEER_TEST_COOP_YIELD_DELAY_MS="+tc.delayMS,
			)
			stdout, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			helperPID := cmd.Process.Pid
			t.Cleanup(func() {
				if cmd.Process != nil {
					_ = cmd.Process.Kill()
				}
				_ = cmd.Wait()
			})

			line, err := bufio.NewReader(stdout).ReadString('\n')
			if err != nil {
				t.Fatalf("wait helper ready: %v", err)
			}
			if line != fmt.Sprintf("READY %s\n", strconv.Itoa(helperPID)) {
				t.Fatalf("unexpected helper output %q", line)
			}

			var verifyCalls atomic.Int32
			var terminateCalls atomic.Int32
			prevVerify := verifyAgentProcessFn
			prevTerminate := terminateAgentProcessFn
			// Simulate Windows ERROR_ACCESS_DENIED on OpenProcess across non-elevated -> LocalSystem.
			verifyAgentProcessFn = func(pid int) bool {
				verifyCalls.Add(1)
				return false
			}
			terminateAgentProcessFn = func(pid int, force bool) error {
				terminateCalls.Add(1)
				return errors.New("terminate should not be called when verify returns false")
			}
			t.Cleanup(func() {
				verifyAgentProcessFn = prevVerify
				terminateAgentProcessFn = prevTerminate
			})

			release, err := acquireInstanceLockWithMode(idPath, replaceLockModeForce, nil)
			if err != nil {
				t.Fatalf("expected cooperative .yield handoff to succeed even when verifyAgentProcessFn returns false: %v", err)
			}
			defer release()
			if terminateCalls.Load() != 0 {
				t.Fatalf("terminateAgentProcessFn was called %d times despite verifyAgentProcessFn returning false", terminateCalls.Load())
			}
			if tc.delayMS == "550" && verifyCalls.Load() == 0 {
				t.Fatal("expected verifyAgentProcessFn to be checked after cooperative grace window")
			}
		})
	}
}

func TestRunProbesInstanceLockBeforeRefreshingToken(t *testing.T) {
	dir := t.TempDir()
	idPath := filepath.Join(dir, "managed-agent-identity.json")
	sessPath := filepath.Join(dir, "service-session.json")
	logPath := filepath.Join(dir, "agent.log")
	crashPath := filepath.Join(dir, "agent-crash.log")

	if err := sessionstore.SaveSession(sessPath, sessionstore.Session{RefreshToken: "single-use-rotating-token"}); err != nil {
		t.Fatal(err)
	}

	var httpCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpCalls.Add(1)
		http.Error(w, `{"error":"should not be called"}`, http.StatusUnauthorized)
	}))
	defer srv.Close()

	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperLockHolderProcess$")
	cmd.Env = append(os.Environ(),
		"DESKPEER_TEST_LOCK_IDENTITY="+idPath,
		"DESKPEER_URL="+srv.URL,
	)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	helperPID := cmd.Process.Pid
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	})
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatalf("wait helper ready: %v", err)
	}
	if line != fmt.Sprintf("READY %s\n", strconv.Itoa(helperPID)) {
		t.Fatalf("unexpected helper output %q", line)
	}

	for _, mode := range []string{replaceLockModeNone, replaceLockModeStale} {
		t.Run("mode_"+mode, func(t *testing.T) {
			httpCalls.Store(0)
			t.Setenv("DESKPEER_SHARE_ONLY", "")
			t.Setenv("DESKPEER_URL", srv.URL)
			t.Setenv("DESKPEER_SESSION_PATH", sessPath)
			t.Setenv("DESKPEER_IDENTITY_PATH", idPath)
			t.Setenv("DESKPEER_LOG_FILE", logPath)
			t.Setenv("DESKPEER_AGENT_CRASH_LOG_PATH", crashPath)
			t.Setenv("DESKPEER_REPLACE_LOCK_MODE", mode)
			t.Setenv("DESKPEER_PARENT_PID", "")

			err := run()
			if !errors.Is(err, errAgentAlreadyRunning) {
				t.Fatalf("run() err = %v, want errAgentAlreadyRunning", err)
			}
			if got := httpCalls.Load(); got != 0 {
				t.Fatalf("run() made %d HTTP auth/refresh requests before lock probe rejected duplicate instance", got)
			}
		})
	}
}

func TestRunShareOnlyYieldCancelsRegisterAndReturnsAlreadyRunning(t *testing.T) {
	dir := t.TempDir()
	idPath := filepath.Join(dir, "managed-agent-identity.json")
	logPath := filepath.Join(dir, "share-agent.log")

	started := make(chan struct{}, 1)
	releaseReq := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
		case <-releaseReq:
		}
	}))
	defer func() {
		close(releaseReq)
		srv.Close()
	}()

	t.Setenv("DESKPEER_IDENTITY_PATH", idPath)
	t.Setenv("DESKPEER_LOG_FILE", logPath)
	t.Setenv("DESKPEER_SHARE_ONLY", "1")
	t.Setenv("DESKPEER_PARENT_PID", "")
	t.Setenv("DESKPEER_HOST_SESSION_PATH", filepath.Join(dir, "host-session.json"))
	t.Setenv("DESKPEER_HOST_SESSION_COMMAND_PATH", filepath.Join(dir, "host-cmd.json"))
	t.Setenv("DESKPEER_HOST_POLICY_PATH", filepath.Join(dir, "host-policy.json"))
	t.Setenv("DESKPEER_PERMISSION_STATUS_PATH", filepath.Join(dir, "perm-status.json"))

	errCh := make(chan error, 1)
	go func() {
		errCh <- runShareOnly(srv.URL)
	}()

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for share registration request")
	}

	lockPath := instanceLockPath(idPath)
	writeInstanceLockYield(lockPath, os.Getpid())
	defer clearInstanceLockYield(lockPath)

	select {
	case err := <-errCh:
		if !errors.Is(err, errAgentAlreadyRunning) {
			t.Fatalf("runShareOnly yield err = %v, want errAgentAlreadyRunning", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("runShareOnly did not cancel registerShare and exit promptly on .yield")
	}
}

func TestShouldWatchInstanceLockYieldProtectsLocalSystem(t *testing.T) {
	if !shouldWatchInstanceLockYield(false) {
		t.Fatal("user-mode signed-in agent must watch .yield so DeskPeerService can take over cleanly")
	}
	if shouldWatchInstanceLockYield(true) {
		t.Fatal("LocalSystem signed-in agent must never honor unprivileged .yield notices in user-writable AppData")
	}
}

func TestSystemAgentReclaimsLockFromUserModeAndWritesIsSystemTrueMeta(t *testing.T) {
	idPath := filepath.Join(t.TempDir(), "managed-agent-identity.json")
	lockPath := instanceLockPath(idPath)

	// 1. Start a user-mode fallback agent holding deskpeer-agent.lock (is_system=false).
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperCooperativeYieldLockHolderProcess$")
	cmd.Env = append(os.Environ(), "DESKPEER_TEST_COOP_YIELD_IDENTITY="+idPath)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	helperPID := cmd.Process.Pid
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		select {
		case <-waitCh:
		case <-time.After(time.Second):
		}
	})

	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatalf("wait user-mode helper ready: %v", err)
	}
	if line != fmt.Sprintf("READY %s\n", strconv.Itoa(helperPID)) {
		t.Fatalf("unexpected helper output %q", line)
	}
	beforeMeta := readInstanceLockMeta(lockPath)
	if beforeMeta.PID != helperPID || beforeMeta.IsSystem {
		t.Fatalf("expected user-mode lock meta with is_system=false, got %+v", beforeMeta)
	}

	// 2. Simulate DeskPeerService starting a LocalSystem agent (is_system=true)
	// with DESKPEER_REPLACE_LOCK_MODE=force: user-mode fallback yields cleanly
	// and deskpeer-agent.lock.meta records "is_system":true.
	prevIsSys := agentIsRunningAsSystemFn
	agentIsRunningAsSystemFn = func() bool { return true }
	t.Cleanup(func() { agentIsRunningAsSystemFn = prevIsSys })

	releaseSys, err := acquireInstanceLockWithMode(idPath, replaceLockModeForce, nil)
	if err != nil {
		t.Fatalf("LocalSystem agent failed to reclaim lock from user-mode fallback: %v", err)
	}
	defer releaseSys()

	select {
	case <-waitCh:
	case <-time.After(2 * time.Second):
		t.Fatal("user-mode fallback agent did not yield and exit after LocalSystem agent took over")
	}

	rawMeta, err := os.ReadFile(instanceLockMetaPath(lockPath))
	if err != nil {
		t.Fatalf("read lock meta after system handoff: %v", err)
	}
	if !json.Valid(rawMeta) {
		t.Fatalf("invalid lock meta JSON: %s", rawMeta)
	}
	afterMeta := readInstanceLockMeta(lockPath)
	if !afterMeta.IsSystem || afterMeta.PID != os.Getpid() {
		t.Fatalf("expected LocalSystem lock meta with is_system=true, got %+v (raw=%s)", afterMeta, rawMeta)
	}

	// 3. Subsequent non-system user-mode agent attempting force replace MUST be
	// rejected (preserving L-185 LocalSystem lock protection).
	agentIsRunningAsSystemFn = func() bool { return false }
	if err := probeInstanceLock(lockPath, replaceLockModeForce, currentExecutableMeta()); !errors.Is(err, errAgentAlreadyRunning) {
		t.Fatalf("user-mode force probe against LocalSystem holder err = %v, want errAgentAlreadyRunning", err)
	}
}

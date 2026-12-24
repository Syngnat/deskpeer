package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/client"
)

func TestManagedAgentCommandMarksAnonymousShareMode(t *testing.T) {
	originalIsDev := appIsDev
	appIsDev = func() bool { return false }
	t.Cleanup(func() { appIsDev = originalIsDev })

	a := &app{client: client.New("https://deskpeer.test")}
	normal, err := a.newManagedAgentCommand("deskpeer-agent.exe", "https://deskpeer.test", false)
	if err != nil {
		t.Fatal(err)
	}
	share, err := a.newManagedAgentCommand("deskpeer-agent.exe", "https://deskpeer.test", true)
	if err != nil {
		t.Fatal(err)
	}
	if envContains(normal.Env, "DESKPEER_SHARE_ONLY=1") {
		t.Fatal("normal managed agent command enabled share-only mode")
	}
	if !envContains(share.Env, "DESKPEER_SHARE_ONLY=1") {
		t.Fatal("share-only managed agent command did not enable share-only mode")
	}
	if !envContains(normal.Env, "DESKPEER_REPLACE_LOCK_MODE=stale") {
		t.Fatal("default managed agent command missing DESKPEER_REPLACE_LOCK_MODE=stale")
	}
	forced, err := a.newManagedAgentCommandWithReplaceMode("deskpeer-agent.exe", "https://deskpeer.test", false, "force")
	if err != nil {
		t.Fatal(err)
	}
	if !envContains(forced.Env, "DESKPEER_REPLACE_LOCK_MODE=force") {
		t.Fatal("forced managed agent command missing DESKPEER_REPLACE_LOCK_MODE=force")
	}
	respawn, err := a.newManagedAgentCommandWithReplaceMode("deskpeer-agent.exe", "https://deskpeer.test", false, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range respawn.Env {
		if strings.HasPrefix(entry, "DESKPEER_REPLACE_LOCK_MODE=") {
			t.Fatalf("empty replace mode unexpectedly set %q", entry)
		}
	}
}

func TestManagedAgentCommandPrependsAgentFlagForUnifiedDesktopBinary(t *testing.T) {
	originalIsDev := appIsDev
	appIsDev = func() bool { return false }
	t.Cleanup(func() { appIsDev = originalIsDev })

	a := &app{client: client.New("https://deskpeer.test")}
	for _, exe := range []string{
		`D:\DeskPeer\DeskPeer.exe`,
		`/Applications/DeskPeer.app/Contents/MacOS/DeskPeer`,
		`/Applications/DeskPeer Dev.app/Contents/MacOS/DeskPeer Dev`,
		`/home/user/.local/lib/deskpeer/deskpeer`,
	} {
		unified, err := a.newManagedAgentCommand(exe, "https://deskpeer.test", false)
		if err != nil {
			t.Fatalf("newManagedAgentCommand(%q): %v", exe, err)
		}
		if len(unified.Args) != 2 || unified.Args[1] != "--agent" {
			t.Fatalf("unified %q args = %v, want [<exe> --agent]", exe, unified.Args)
		}
	}
	for _, exe := range []string{
		`D:\DeskPeer\deskpeer-agent.exe`,
		`/Applications/DeskPeer.app/Contents/Resources/DeskPeerAgent.app/Contents/MacOS/deskpeer-agent`,
		`/usr/local/bin/deskpeer-agent`,
	} {
		legacy, err := a.newManagedAgentCommand(exe, "https://deskpeer.test", false)
		if err != nil {
			t.Fatalf("newManagedAgentCommand(%q): %v", exe, err)
		}
		if len(legacy.Args) != 1 {
			t.Fatalf("standalone %q args = %v, want single argv[0]", exe, legacy.Args)
		}
	}
}

func TestLegacyAutostartMigrationConfigAcrossDesktopPlatforms(t *testing.T) {
	// Windows Run registry entry pointing at retired deskpeer-agent.exe.
	winCfg, winMigrate := legacyAutostartMigrationConfig(
		"windows",
		`"D:\DeskPeer\deskpeer-agent.exe" --config "C:\Users\A\AppData\Roaming\DeskPeer\custom.json"`,
		`D:\DeskPeer\DeskPeer.exe`,
	)
	if !winMigrate || winCfg != `C:\Users\A\AppData\Roaming\DeskPeer\custom.json` {
		t.Fatalf("windows migration = (%q, %v), want custom.json + true", winCfg, winMigrate)
	}
	if _, migrate := legacyAutostartMigrationConfig("windows", `"D:\DeskPeer\DeskPeer.exe" --agent --config "C:\a.json"`, `D:\DeskPeer\DeskPeer.exe`); migrate {
		t.Fatal("already-migrated Windows entry should not re-migrate")
	}

	// macOS LaunchAgent plist pointing at retired DeskPeerAgent.app.
	dir := t.TempDir()
	plistPath := filepath.Join(dir, "top.syngnat.deskpeer.agent.plist")
	legacyPlist := `<plist><dict><key>ProgramArguments</key><array>
		<string>/Applications/DeskPeer.app/Contents/Resources/DeskPeerAgent.app/Contents/MacOS/deskpeer-agent</string>
		<string>--config</string>
		<string>/Users/a/Library/Application Support/DeskPeer/agent.json</string>
	</array></dict></plist>`
	if err := os.WriteFile(plistPath, []byte(legacyPlist), 0o600); err != nil {
		t.Fatal(err)
	}
	macCfg, macMigrate := legacyAutostartMigrationConfig("darwin", plistPath, "/Applications/DeskPeer.app/Contents/MacOS/DeskPeer")
	if !macMigrate || macCfg != "/Users/a/Library/Application Support/DeskPeer/agent.json" {
		t.Fatalf("darwin migration = (%q, %v)", macCfg, macMigrate)
	}
	unhardenedMacPlist := `<plist><dict><key>ProgramArguments</key><array>
		<string>/Applications/DeskPeer.app/Contents/MacOS/DeskPeer</string>
		<string>--agent</string>
		<string>--config</string>
		<string>/Users/a/Library/Application Support/DeskPeer/agent.json</string>
	</array></dict></plist>`
	if err := os.WriteFile(plistPath, []byte(unhardenedMacPlist), 0o600); err != nil {
		t.Fatal(err)
	}
	if cfg, migrate := legacyAutostartMigrationConfig("darwin", plistPath, "/Applications/DeskPeer.app/Contents/MacOS/DeskPeer"); !migrate || cfg != "/Users/a/Library/Application Support/DeskPeer/agent.json" {
		t.Fatalf("unhardened unified macOS plist missing DESKPEER_LAUNCHD_AGENT = (%q, %v), want migration", cfg, migrate)
	}
	migratedPlist := `<plist><dict><key>ProgramArguments</key><array>
		<string>/Applications/DeskPeer.app/Contents/MacOS/DeskPeer</string>
		<string>--agent</string>
		<string>--config</string>
		<string>/Users/a/Library/Application Support/DeskPeer/agent.json</string>
	</array><key>EnvironmentVariables</key><dict><key>DESKPEER_LAUNCHD_AGENT</key><string>1</string></dict></dict></plist>`
	if err := os.WriteFile(plistPath, []byte(migratedPlist), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, migrate := legacyAutostartMigrationConfig("darwin", plistPath, "/Applications/DeskPeer.app/Contents/MacOS/DeskPeer"); migrate {
		t.Fatal("already-migrated macOS plist should not re-migrate")
	}

	// Linux systemd user unit pointing at retired desktop deskpeer-agent (same dir or pruned).
	desktopDir := filepath.Join(dir, "linux-desktop")
	unitPath := filepath.Join(dir, "deskpeer-agent.service")
	legacyUnit := fmt.Sprintf("[Service]\nExecStart=\"%s\" --config \"/home/u/.config/DeskPeer/agent.json\"\n", filepath.Join(desktopDir, "deskpeer-agent"))
	if err := os.WriteFile(unitPath, []byte(legacyUnit), 0o600); err != nil {
		t.Fatal(err)
	}
	linCfg, linMigrate := legacyAutostartMigrationConfig("linux", unitPath, filepath.Join(desktopDir, "deskpeer"))
	if !linMigrate || linCfg != "/home/u/.config/DeskPeer/agent.json" {
		t.Fatalf("linux desktop migration = (%q, %v)", linCfg, linMigrate)
	}

	// Unified Linux desktop unit missing RestartPreventExitStatus=3 4 must be refreshed,
	// while an already-hardened unit must not re-migrate.
	unhardenedUnit := fmt.Sprintf("[Service]\nExecStart=\"%s\" --agent --config \"/home/u/.config/DeskPeer/agent.json\"\nRestart=on-failure\n", filepath.Join(desktopDir, "deskpeer"))
	if err := os.WriteFile(unitPath, []byte(unhardenedUnit), 0o600); err != nil {
		t.Fatal(err)
	}
	if cfg, migrate := legacyAutostartMigrationConfig("linux", unitPath, filepath.Join(desktopDir, "deskpeer")); !migrate || cfg != "/home/u/.config/DeskPeer/agent.json" {
		t.Fatalf("unhardened unified linux unit = (%q, %v), want migration", cfg, migrate)
	}
	hardenedUnit := unhardenedUnit + "RestartPreventExitStatus=3 4\n"
	if err := os.WriteFile(unitPath, []byte(hardenedUnit), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, migrate := legacyAutostartMigrationConfig("linux", unitPath, filepath.Join(desktopDir, "deskpeer")); migrate {
		t.Fatal("already-hardened unified linux unit should not re-migrate")
	}

	// Independent existing standalone headless /usr/local/bin/deskpeer-agent must NOT be overwritten.
	standaloneDir := filepath.Join(dir, "standalone")
	if err := os.MkdirAll(standaloneDir, 0o755); err != nil {
		t.Fatal(err)
	}
	standaloneExe := filepath.Join(standaloneDir, "deskpeer-agent")
	if err := os.WriteFile(standaloneExe, []byte("headless"), 0o755); err != nil {
		t.Fatal(err)
	}
	standaloneUnit := fmt.Sprintf("[Service]\nExecStart=\"%s\" --config \"/etc/deskpeer/agent.json\"\n", standaloneExe)
	if err := os.WriteFile(unitPath, []byte(standaloneUnit), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, migrate := legacyAutostartMigrationConfig("linux", unitPath, filepath.Join(desktopDir, "deskpeer")); migrate {
		t.Fatal("independent existing standalone headless Linux deskpeer-agent must not be migrated")
	}
}

func TestDevelopmentManagedAgentCommandUsesStagedExecutable(t *testing.T) {
	if !shouldStageManagedAgent() {
		t.Skip("this platform replaces a running Agent without staging it")
	}
	originalIsDev := appIsDev
	appIsDev = func() bool { return true }
	t.Cleanup(func() { appIsDev = originalIsDev })

	source := filepath.Join(t.TempDir(), "deskpeer-agent.exe")
	if err := os.WriteFile(source, []byte("agent-binary"), 0o700); err != nil {
		t.Fatal(err)
	}
	a := &app{client: client.New("https://deskpeer.test")}
	cmd, err := a.newManagedAgentCommand(source, "https://deskpeer.test", false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cleanupStagedAgentCommand(cmd) })
	if cmd.Path == source {
		t.Fatal("development command still launches the watched Agent executable")
	}
	dir, ok := stagedDevAgentDir(cmd.Path)
	if !ok || !strings.HasPrefix(filepath.Base(dir), devManagedAgentDirPrefix) {
		t.Fatalf("staged path = %q", cmd.Path)
	}
	data, err := os.ReadFile(cmd.Path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "agent-binary" {
		t.Fatalf("staged content = %q", data)
	}
}

func TestDevAgentStaleDetectsMissingOlderAndUpToDateBinary(t *testing.T) {
	root := t.TempDir()
	agentDir := filepath.Join(root, "cmd", "deskpeer-agent")
	internalDir := filepath.Join(root, "internal", "capture")
	if err := os.MkdirAll(agentDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(internalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(agentDir, "main.go")
	if err := os.WriteFile(src, []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	testSrc := filepath.Join(internalDir, "capture_test.go")
	if err := os.WriteFile(testSrc, []byte("package capture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	srcTime := time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)
	if err := os.Chtimes(src, srcTime, srcTime); err != nil {
		t.Fatal(err)
	}
	// Test files must be ignored even when newer than the binary.
	futureTestTime := srcTime.Add(2 * time.Hour)
	if err := os.Chtimes(testSrc, futureTestTime, futureTestTime); err != nil {
		t.Fatal(err)
	}

	newest, err := devAgentNewestSourceTime(root)
	if err != nil {
		t.Fatal(err)
	}
	if !newest.Equal(srcTime) {
		t.Fatalf("newest = %v, want %v", newest, srcTime)
	}

	binary := filepath.Join(root, "deskpeer-agent")
	if stale, err := devAgentStale(root, binary); err != nil || !stale {
		t.Fatalf("missing binary stale=(%v, %v), want (true, nil)", stale, err)
	}

	if err := os.WriteFile(binary, []byte("bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	older := srcTime.Add(-time.Minute)
	if err := os.Chtimes(binary, older, older); err != nil {
		t.Fatal(err)
	}
	if stale, err := devAgentStale(root, binary); err != nil || !stale {
		t.Fatalf("older binary stale=(%v, %v), want (true, nil)", stale, err)
	}

	newer := srcTime.Add(time.Minute)
	if err := os.Chtimes(binary, newer, newer); err != nil {
		t.Fatal(err)
	}
	if stale, err := devAgentStale(root, binary); err != nil || stale {
		t.Fatalf("up-to-date binary stale=(%v, %v), want (false, nil)", stale, err)
	}
}

func TestHelperManagedAgentExitProcess(t *testing.T) {
	if os.Getenv("DESKPEER_TEST_EXIT_HELPER") != "1" {
		return
	}
	os.Exit(managedAgentExitAlreadyRunning)
}

func TestShouldRespawnManagedAgentSkipsAlreadyRunningExitCode(t *testing.T) {
	if !shouldRespawnManagedAgent(nil) {
		t.Fatal("nil error should allow respawn")
	}
	if !shouldRespawnManagedAgent(errors.New("generic failure")) {
		t.Fatal("generic error should allow respawn")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperManagedAgentExitProcess$")
	cmd.Env = append(os.Environ(), "DESKPEER_TEST_EXIT_HELPER=1")
	err := cmd.Run()
	if err == nil {
		t.Fatal("expected helper process to exit non-zero")
	}
	if shouldRespawnManagedAgent(err) {
		t.Fatalf("shouldRespawnManagedAgent(%v) = true, want false for exit code %d", err, managedAgentExitAlreadyRunning)
	}
}

func TestHelperSleepManagedAgentProcess(t *testing.T) {
	if os.Getenv("DESKPEER_TEST_SLEEP_AGENT") != "1" {
		return
	}
	time.Sleep(10 * time.Second)
}

func TestStartManagedAgentReplacesShareOnlyProcessOnSignIn(t *testing.T) {
	a := &app{client: client.New("https://deskpeer.test")}
	a.user.ID = "user-123"

	sleepCmd := exec.Command(os.Args[0], "-test.run=^TestHelperSleepManagedAgentProcess$")
	sleepCmd.Env = append(os.Environ(), "DESKPEER_TEST_SLEEP_AGENT=1")
	if err := sleepCmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		_ = sleepCmd.Wait()
		close(done)
	}()
	t.Cleanup(func() {
		if sleepCmd.Process != nil {
			_ = sleepCmd.Process.Kill()
		}
		<-done
	})

	a.managed.mu.Lock()
	a.managed.cmd = sleepCmd
	a.managed.done = done
	a.managed.wanted = true
	a.managed.shareOnly = true
	a.managed.mu.Unlock()

	a.startManagedAgentWithReplaceMode("force")

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("startManagedAgentWithReplaceMode did not stop stale shareOnly agent when user signed in")
	}
	a.stopManagedAgent()
}

func TestWaitManagedAgentSkipsRespawnWhenNotCurrent(t *testing.T) {
	prevDelay := managedAgentRespawnDelay
	prevRespawn := managedAgentRespawnFn
	managedAgentRespawnDelay = 15 * time.Millisecond
	var respawnCalls atomic.Int32
	managedAgentRespawnFn = func(_ *app, _ string) {
		respawnCalls.Add(1)
	}
	t.Cleanup(func() {
		managedAgentRespawnDelay = prevDelay
		managedAgentRespawnFn = prevRespawn
	})

	a := &app{client: client.New("https://deskpeer.test")}
	oldCmd := exec.Command(os.Args[0], "-test.run=^TestHelperSleepManagedAgentProcess$")
	oldCmd.Env = append(os.Environ(), "DESKPEER_TEST_SLEEP_AGENT=0")
	if err := oldCmd.Start(); err != nil {
		t.Fatal(err)
	}
	replacementCmd := exec.Command(os.Args[0], "-test.run=^TestHelperSleepManagedAgentProcess$")
	replacementCmd.Env = append(os.Environ(), "DESKPEER_TEST_SLEEP_AGENT=1")
	if err := replacementCmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if replacementCmd.Process != nil {
			_ = replacementCmd.Process.Kill()
		}
		_ = replacementCmd.Wait()
	})

	a.managed.mu.Lock()
	a.managed.cmd = replacementCmd
	a.managed.wanted = true
	a.managed.mu.Unlock()

	oldDone := make(chan struct{})
	a.waitManagedAgent(oldCmd, nil, oldDone)
	<-oldDone

	if got := respawnCalls.Load(); got != 0 {
		t.Fatalf("stale waitManagedAgent triggered %d respawn calls despite !current", got)
	}
	a.managed.mu.Lock()
	defer a.managed.mu.Unlock()
	if a.managed.cmd != replacementCmd || !a.managed.wanted {
		t.Fatalf("stale waitManagedAgent corrupted current state: cmd=%p wanted=%v", a.managed.cmd, a.managed.wanted)
	}
}

func TestWaitManagedAgentRespawnsCurrentWithStaleMode(t *testing.T) {
	prevDelay := managedAgentRespawnDelay
	prevRespawn := managedAgentRespawnFn
	managedAgentRespawnDelay = 10 * time.Millisecond
	respawnModeCh := make(chan string, 1)
	managedAgentRespawnFn = func(_ *app, mode string) {
		respawnModeCh <- mode
	}
	t.Cleanup(func() {
		managedAgentRespawnDelay = prevDelay
		managedAgentRespawnFn = prevRespawn
	})

	a := &app{client: client.New("https://deskpeer.test")}
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperSleepManagedAgentProcess$")
	cmd.Env = append(os.Environ(), "DESKPEER_TEST_SLEEP_AGENT=0")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	a.managed.mu.Lock()
	a.managed.cmd = cmd
	a.managed.done = done
	a.managed.wanted = true
	a.managed.mu.Unlock()

	a.waitManagedAgent(cmd, nil, done)
	select {
	case mode := <-respawnModeCh:
		if mode != "stale" {
			t.Fatalf("respawn mode = %q, want stale", mode)
		}
	case <-time.After(time.Second):
		t.Fatal("waitManagedAgent did not respawn current process")
	}
}

func TestStartManagedAgentDeferToWindowsServiceStopsRunningUserAgent(t *testing.T) {
	prevRunning := isWindowsServiceRunningFn
	prevSync := syncWindowsServiceConfigFn
	isWindowsServiceRunningFn = func(_ *app) bool { return true }
	syncWindowsServiceConfigFn = func(_ *app, _ string, _ bool) error { return nil }
	t.Cleanup(func() {
		isWindowsServiceRunningFn = prevRunning
		syncWindowsServiceConfigFn = prevSync
	})

	a := &app{client: client.New("https://deskpeer.test")}
	sleepCmd := exec.Command(os.Args[0], "-test.run=^TestHelperSleepManagedAgentProcess$")
	sleepCmd.Env = append(os.Environ(), "DESKPEER_TEST_SLEEP_AGENT=1")
	if err := sleepCmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		_ = sleepCmd.Wait()
		close(done)
	}()
	t.Cleanup(func() {
		if sleepCmd.Process != nil {
			_ = sleepCmd.Process.Kill()
		}
		<-done
	})

	a.managed.mu.Lock()
	a.managed.cmd = sleepCmd
	a.managed.done = done
	a.managed.wanted = true
	a.managed.gen = 7
	a.managed.mu.Unlock()

	a.startManagedAgentWithReplaceMode("stale")

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("deferring to Windows service did not stop running user-mode managed agent")
	}

	a.managed.mu.Lock()
	defer a.managed.mu.Unlock()
	if a.managed.cmd != nil {
		t.Fatal("expected a.managed.cmd to be nil after deferring to Windows service")
	}
	if a.managed.gen <= 7 {
		t.Fatalf("expected managed.gen to bump past 7 to cancel in-flight starts, got %d", a.managed.gen)
	}
	if !a.managed.wanted {
		t.Fatal("expected managed.wanted to remain true after deferring to Windows service")
	}
}

func TestReconcileWindowsServiceAgentHandsOffRunningUserAgentWhenIdle(t *testing.T) {
	prevRunning := isWindowsServiceRunningFn
	prevSync := syncWindowsServiceConfigFn
	prevNeeds := windowsServiceConfigNeedsAccountSyncFn
	var syncCalls int
	var gotShareOnly bool
	syncedCh := make(chan struct{}, 1)
	isWindowsServiceRunningFn = func(_ *app) bool { return true }
	syncWindowsServiceConfigFn = func(_ *app, _ string, shareOnly bool) error {
		syncCalls++
		gotShareOnly = shareOnly
		select {
		case syncedCh <- struct{}{}:
		default:
		}
		return nil
	}
	windowsServiceConfigNeedsAccountSyncFn = func(_ string) bool { return true }
	t.Cleanup(func() {
		isWindowsServiceRunningFn = prevRunning
		syncWindowsServiceConfigFn = prevSync
		windowsServiceConfigNeedsAccountSyncFn = prevNeeds
	})

	a := &app{
		client: client.New("https://deskpeer.test"),
		user:   client.User{ID: "u-1", Email: "owner@example.com"},
	}
	sleepCmd := exec.Command(os.Args[0], "-test.run=^TestHelperSleepManagedAgentProcess$")
	sleepCmd.Env = append(os.Environ(), "DESKPEER_TEST_SLEEP_AGENT=1")
	if err := sleepCmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		_ = sleepCmd.Wait()
		close(done)
	}()
	t.Cleanup(func() {
		if sleepCmd.Process != nil {
			_ = sleepCmd.Process.Kill()
		}
		<-done
	})

	a.managed.mu.Lock()
	a.managed.cmd = sleepCmd
	a.managed.done = done
	a.managed.wanted = true
	a.managed.mu.Unlock()

	a.reconcileWindowsServiceAgentAsync()

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("reconcileWindowsServiceAgentAsync did not stop squatting user-mode managed agent once DeskPeerService became ready")
	}
	select {
	case <-syncedCh:
	case <-time.After(time.Second):
		t.Fatal("reconcileWindowsServiceAgentAsync did not sync service-agent.json")
	}
	if syncCalls != 1 || gotShareOnly {
		t.Fatalf("sync calls=%d shareOnly=%v, want 1 / false", syncCalls, gotShareOnly)
	}
	if a.hasRunningUserManagedAgent() {
		t.Fatal("expected user-mode managed agent handle cleared after handoff")
	}
}

func TestReconcileWindowsServiceAgentSkipsWhileHostSessionActive(t *testing.T) {
	prevRunning := isWindowsServiceRunningFn
	prevSync := syncWindowsServiceConfigFn
	prevNeeds := windowsServiceConfigNeedsAccountSyncFn
	var syncCalled bool
	isWindowsServiceRunningFn = func(_ *app) bool { return true }
	syncWindowsServiceConfigFn = func(_ *app, _ string, _ bool) error {
		syncCalled = true
		return nil
	}
	windowsServiceConfigNeedsAccountSyncFn = func(_ string) bool { return true }
	t.Cleanup(func() {
		isWindowsServiceRunningFn = prevRunning
		syncWindowsServiceConfigFn = prevSync
		windowsServiceConfigNeedsAccountSyncFn = prevNeeds
	})

	a := &app{
		client:            client.New("https://deskpeer.test"),
		user:              client.User{ID: "u-1", Email: "owner@example.com"},
		hostSessionActive: true,
	}
	a.reconcileWindowsServiceAgentAsync()
	time.Sleep(50 * time.Millisecond)
	if syncCalled {
		t.Fatal("reconcileWindowsServiceAgentAsync must not preempt an active incoming remote session")
	}
}

func TestReconcileWindowsServiceAgentRepairsStaleShareOnlyConfigWithoutUserAgent(t *testing.T) {
	prevRunning := isWindowsServiceRunningFn
	prevSync := syncWindowsServiceConfigFn
	prevNeeds := windowsServiceConfigNeedsAccountSyncFn
	syncedCh := make(chan bool, 1)
	isWindowsServiceRunningFn = func(_ *app) bool { return true }
	syncWindowsServiceConfigFn = func(_ *app, _ string, shareOnly bool) error {
		syncedCh <- shareOnly
		return nil
	}
	windowsServiceConfigNeedsAccountSyncFn = func(_ string) bool { return true }
	t.Cleanup(func() {
		isWindowsServiceRunningFn = prevRunning
		syncWindowsServiceConfigFn = prevSync
		windowsServiceConfigNeedsAccountSyncFn = prevNeeds
	})

	a := &app{
		client: client.New("https://deskpeer.test"),
		user:   client.User{ID: "u-1", Email: "owner@example.com"},
	}
	a.reconcileWindowsServiceAgentAsync()

	select {
	case shareOnly := <-syncedCh:
		if shareOnly {
			t.Fatal("reconcileWindowsServiceAgentAsync synced with shareOnly=true, want false")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("reconcileWindowsServiceAgentAsync did not repair stale share-only service-agent.json")
	}
}

func TestStartManagedAgentSchedulesFastReconcileRetryOnServiceSyncFailure(t *testing.T) {
	prevRunning := isWindowsServiceRunningFn
	prevSync := syncWindowsServiceConfigFn
	prevNeeds := windowsServiceConfigNeedsAccountSyncFn
	prevDelay := windowsServiceReconcileRetryDelay

	windowsServiceReconcileRetryDelay = 25 * time.Millisecond
	isWindowsServiceRunningFn = func(_ *app) bool { return true }
	windowsServiceConfigNeedsAccountSyncFn = func(_ string) bool { return true }

	var syncCalls atomic.Int32
	reconciledCh := make(chan struct{}, 1)
	syncWindowsServiceConfigFn = func(_ *app, _ string, shareOnly bool) error {
		if shareOnly {
			t.Errorf("expected account-mode sync (shareOnly=false)")
		}
		if syncCalls.Add(1) == 1 {
			return errors.New("Access is denied")
		}
		select {
		case reconciledCh <- struct{}{}:
		default:
		}
		return nil
	}
	t.Cleanup(func() {
		isWindowsServiceRunningFn = prevRunning
		syncWindowsServiceConfigFn = prevSync
		windowsServiceConfigNeedsAccountSyncFn = prevNeeds
		windowsServiceReconcileRetryDelay = prevDelay
	})

	a := &app{
		client: client.New("https://deskpeer.test"),
		user:   client.User{ID: "u-1", Email: "owner@example.com"},
	}
	sleepCmd := exec.Command(os.Args[0], "-test.run=^TestHelperSleepManagedAgentProcess$")
	sleepCmd.Env = append(os.Environ(), "DESKPEER_TEST_SLEEP_AGENT=1")
	if err := sleepCmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		_ = sleepCmd.Wait()
		close(done)
	}()
	t.Cleanup(func() {
		if sleepCmd.Process != nil {
			_ = sleepCmd.Process.Kill()
		}
		<-done
	})

	a.managed.mu.Lock()
	a.managed.cmd = sleepCmd
	a.managed.done = done
	a.managed.wanted = true
	a.managed.shareOnly = false
	a.managed.mu.Unlock()

	a.startManagedAgentWithReplaceMode("stale")

	select {
	case <-reconciledCh:
	case <-time.After(2 * time.Second):
		t.Fatalf("fast Windows service reconcile retry did not fire after initial Access is denied sync failure (calls=%d)", syncCalls.Load())
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("user-mode fallback managed agent was not stopped after fast reconcile retry succeeded")
	}
	if a.hasRunningUserManagedAgent() {
		t.Fatal("expected user-mode managed agent cleared after fast reconcile handoff")
	}
}

func envContains(env []string, want string) bool {
	for _, value := range env {
		if value == want {
			return true
		}
	}
	return false
}

func TestReconcileWindowsServiceAgentSyncsWhenProcessRunningDespiteInstallMismatch(t *testing.T) {
	prevMatched := isWindowsServiceRunningFn
	prevProcRunning := isWindowsServiceProcessRunningFn
	prevSync := syncWindowsServiceConfigFn
	prevCfgNeeds := windowsServiceConfigNeedsAccountSyncFn
	prevSessNeeds := windowsServiceSessionNeedsSyncFn
	prevSvcSess := serviceSessionPathFn
	prevAuthStat := serviceAuthStatusPathFn

	dir := t.TempDir()
	serviceSessionPathFn = func() string { return filepath.Join(dir, "service-session.json") }
	serviceAuthStatusPathFn = func() string { return filepath.Join(dir, "service-auth-status.json") }
	isWindowsServiceRunningFn = func(_ *app) bool { return false }
	isWindowsServiceProcessRunningFn = func(_ *app) bool { return true }
	windowsServiceConfigNeedsAccountSyncFn = func(_ string) bool { return false }
	windowsServiceSessionNeedsSyncFn = func(_ *app) bool { return true }

	syncedCh := make(chan bool, 1)
	syncWindowsServiceConfigFn = func(_ *app, _ string, shareOnly bool) error {
		syncedCh <- shareOnly
		return nil
	}
	t.Cleanup(func() {
		isWindowsServiceRunningFn = prevMatched
		isWindowsServiceProcessRunningFn = prevProcRunning
		syncWindowsServiceConfigFn = prevSync
		windowsServiceConfigNeedsAccountSyncFn = prevCfgNeeds
		windowsServiceSessionNeedsSyncFn = prevSessNeeds
		serviceSessionPathFn = prevSvcSess
		serviceAuthStatusPathFn = prevAuthStat
	})

	a := &app{
		client: client.New("https://deskpeer.test"),
		user:   client.User{ID: "u-1", Email: "owner@example.com"},
	}
	a.reconcileWindowsServiceAgentAsync()

	select {
	case shareOnly := <-syncedCh:
		if shareOnly {
			t.Fatal("expected account-mode sync (shareOnly=false)")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("reconcileWindowsServiceAgentAsync skipped sync when service process was running despite install match returning false")
	}
}

func TestShouldRespawnManagedAgentStopsOnAuthExpiredExitCode(t *testing.T) {
	runExitCode := func(code int) error {
		cmd := exec.Command(os.Args[0], "-test.run=^TestHelperExitCodeProcess$")
		cmd.Env = append(os.Environ(), fmt.Sprintf("DESKPEER_TEST_EXIT_CODE=%d", code))
		return cmd.Run()
	}
	if err := runExitCode(managedAgentExitAlreadyRunning); shouldRespawnManagedAgent(err) {
		t.Fatal("exit code 3 (already running) must not respawn")
	}
	if err := runExitCode(managedAgentExitAuthExpired); shouldRespawnManagedAgent(err) {
		t.Fatal("exit code 4 (auth expired) must not blindly respawn")
	}
	if err := runExitCode(1); !shouldRespawnManagedAgent(err) {
		t.Fatal("generic crash exit code 1 should allow respawn")
	}
}

func TestHelperExitCodeProcess(t *testing.T) {
	raw := os.Getenv("DESKPEER_TEST_EXIT_CODE")
	if raw == "" {
		return
	}
	var code int
	_, _ = fmt.Sscanf(raw, "%d", &code)
	os.Exit(code)
}

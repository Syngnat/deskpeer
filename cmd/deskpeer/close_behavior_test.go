package main

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/guestcode"
	"syngnat.top/deskpeer/internal/hostsession"
)

func stubClosePrefHooks(t *testing.T, hasSaved bool, savedVal bool) *bool {
	t.Helper()
	t.Setenv("DESKPEER_UI_PREFS_PATH", filepath.Join(t.TempDir(), "ui-prefs.json"))
	stored := savedVal
	present := hasSaved
	origGet, origSet := appGetCloseToTrayPref, appSetCloseToTrayPref
	t.Cleanup(func() {
		appGetCloseToTrayPref = origGet
		appSetCloseToTrayPref = origSet
	})
	appGetCloseToTrayPref = func(dst *bool) bool {
		if !present {
			return false
		}
		*dst = stored
		return true
	}
	appSetCloseToTrayPref = func(v bool) error {
		present = true
		stored = v
		return nil
	}
	return &stored
}

func TestHandleWindowCloseExitDirectlyQuitsApp(t *testing.T) {
	quitCalls := 0
	destroyOverlayCalls := 0
	hideCalls := 0
	a := &app{
		closeBehaviorChosen:  true,
		closeToTray:          false,
		quitAppFn:            func() { quitCalls++ },
		destroyHostOverlayFn: func() { destroyOverlayCalls++ },
		hideToTrayFn:         func() { hideCalls++ },
	}

	ev := &mygo.CloseEvent{}
	a.handleWindowClose(ev)

	if ev.DefaultPrevented() {
		t.Fatal("expected close event not to be prevented in exit-directly mode")
	}
	if !a.quitting.Load() {
		t.Fatal("expected quitting to be true after exit-directly window close")
	}
	if quitCalls != 1 {
		t.Fatalf("quitAppFn calls = %d, want 1", quitCalls)
	}
	if destroyOverlayCalls != 1 {
		t.Fatalf("destroyHostOverlayFn calls = %d, want 1", destroyOverlayCalls)
	}
	if hideCalls != 0 {
		t.Fatalf("hideToTrayFn calls = %d, want 0", hideCalls)
	}
}

func TestHandleWindowCloseExitDirectlyWithHostApprovalOpenStillQuits(t *testing.T) {
	quitCalls := 0
	a := &app{
		closeBehaviorChosen: true,
		closeToTray:         false,
		hostApprovalOpen:    true,
		quitAppFn:           func() { quitCalls++ },
	}

	ev := &mygo.CloseEvent{}
	a.handleWindowClose(ev)

	if ev.DefaultPrevented() {
		t.Fatal("expected close event not to be prevented in exit-directly mode even when host approval is open")
	}
	if !a.quitting.Load() {
		t.Fatal("expected quitting to be true")
	}
	if quitCalls != 1 {
		t.Fatalf("quitAppFn calls = %d, want 1", quitCalls)
	}
}

func TestHandleWindowCloseMinimizeToTrayPreventsCloseAndKeepsRunning(t *testing.T) {
	quitCalls := 0
	hideCalls := 0
	a := &app{
		closeBehaviorChosen: true,
		closeToTray:         true,
		quitAppFn:           func() { quitCalls++ },
		hideToTrayFn:        func() { hideCalls++ },
	}

	ev := &mygo.CloseEvent{}
	a.handleWindowClose(ev)

	if !ev.DefaultPrevented() {
		t.Fatal("expected close event to be prevented in minimize-to-tray mode")
	}
	if a.quitting.Load() {
		t.Fatal("expected quitting to remain false in minimize-to-tray mode")
	}
	if quitCalls != 0 {
		t.Fatalf("quitAppFn calls = %d, want 0", quitCalls)
	}
	if hideCalls != 1 {
		t.Fatalf("hideToTrayFn calls = %d, want 1", hideCalls)
	}
}

func TestHandleWindowCloseAlreadyQuittingDoesNotReenterQuit(t *testing.T) {
	quitCalls := 0
	a := &app{
		closeToTray: false,
		quitAppFn:   func() { quitCalls++ },
	}
	a.quitting.Store(true)

	ev := &mygo.CloseEvent{}
	a.handleWindowClose(ev)

	if ev.DefaultPrevented() {
		t.Fatal("expected close event not to be prevented when already quitting")
	}
	if quitCalls != 0 {
		t.Fatalf("quitAppFn calls = %d, want 0 when already quitting", quitCalls)
	}
}

func TestHandleWindowCloseFirstInstallPromptsAndPersists(t *testing.T) {
	storedTray := stubClosePrefHooks(t, false, false)

	// 1. Fresh install: clicking X opens prompt without quitting or hiding (idle and during remote session).
	quitCalls := 0
	hideCalls := 0
	a := &app{
		localPrefs:        defaultLocalUIPrefs(),
		session:           &controllerSession{},
		hostSessionActive: true,
		quitAppFn:         func() { quitCalls++ },
		hideToTrayFn:      func() { hideCalls++ },
	}
	a.loadClosePreference()
	if a.closeBehaviorChosen || a.closeBehavior != -1 {
		t.Fatalf("expected unchosen fresh-install preference, got chosen=%v behavior=%d", a.closeBehaviorChosen, a.closeBehavior)
	}

	ev := &mygo.CloseEvent{}
	a.handleWindowClose(ev)
	if !ev.DefaultPrevented() || !a.closePromptOpen || quitCalls != 0 || hideCalls != 0 {
		t.Fatalf("expected close prevented & prompt opened on fresh install, prevented=%v prompt=%v quit=%d hide=%d", ev.DefaultPrevented(), a.closePromptOpen, quitCalls, hideCalls)
	}

	// 2. Confirm "Minimize to tray": persists to localPrefs & legacy pref, hides immediately.
	a.confirmFirstCloseBehavior(true)
	if a.closePromptOpen || !a.closeBehaviorChosen || !a.closeToTray || a.closeBehavior != 0 {
		t.Fatalf("unexpected state after tray confirm: prompt=%v chosen=%v tray=%v behavior=%d", a.closePromptOpen, a.closeBehaviorChosen, a.closeToTray, a.closeBehavior)
	}
	if !*storedTray || hideCalls != 1 || quitCalls != 0 {
		t.Fatalf("expected storedTray=true hideCalls=1 quitCalls=0, got %v %d %d", *storedTray, hideCalls, quitCalls)
	}

	// Reload into a fresh app instance and close while remote control is active: must minimize to tray without prompting.
	reloaded := &app{
		localPrefs:        loadLocalPrefs(),
		session:           &controllerSession{},
		hostSessionActive: true,
		quitAppFn:         func() { quitCalls++ },
		hideToTrayFn:      func() { hideCalls++ },
	}
	reloaded.loadClosePreference()
	if !reloaded.closeBehaviorChosen || !reloaded.closeToTray || reloaded.closeBehavior != 0 {
		t.Fatalf("expected reloaded tray preference, got chosen=%v tray=%v behavior=%d", reloaded.closeBehaviorChosen, reloaded.closeToTray, reloaded.closeBehavior)
	}
	ev2 := &mygo.CloseEvent{}
	reloaded.handleWindowClose(ev2)
	if !ev2.DefaultPrevented() || reloaded.closePromptOpen || hideCalls != 2 || quitCalls != 0 {
		t.Fatalf("expected direct minimize to tray without prompt during remote control, prevented=%v prompt=%v hide=%d quit=%d", ev2.DefaultPrevented(), reloaded.closePromptOpen, hideCalls, quitCalls)
	}

	// 3. Reset to fresh install and confirm "Exit directly": persists and quits directly on reload even during remote control.
	_ = stubClosePrefHooks(t, false, false)
	aExit := &app{
		localPrefs:   defaultLocalUIPrefs(),
		quitAppFn:    func() { quitCalls++ },
		hideToTrayFn: func() { hideCalls++ },
	}
	aExit.loadClosePreference()
	aExit.confirmFirstCloseBehavior(false)
	if aExit.closePromptOpen || !aExit.closeBehaviorChosen || aExit.closeToTray || aExit.closeBehavior != 1 || quitCalls != 1 {
		t.Fatalf("unexpected exit confirm state: prompt=%v chosen=%v tray=%v behavior=%d quitCalls=%d", aExit.closePromptOpen, aExit.closeBehaviorChosen, aExit.closeToTray, aExit.closeBehavior, quitCalls)
	}

	reloadedExit := &app{
		localPrefs:        loadLocalPrefs(),
		session:           &controllerSession{},
		hostSessionActive: true,
		quitAppFn:         func() { quitCalls++ },
		hideToTrayFn:      func() { hideCalls++ },
	}
	reloadedExit.loadClosePreference()
	if !reloadedExit.closeBehaviorChosen || reloadedExit.closeToTray || reloadedExit.closeBehavior != 1 {
		t.Fatalf("expected reloaded exit preference, got chosen=%v tray=%v behavior=%d", reloadedExit.closeBehaviorChosen, reloadedExit.closeToTray, reloadedExit.closeBehavior)
	}
	ev3 := &mygo.CloseEvent{}
	reloadedExit.handleWindowClose(ev3)
	if ev3.DefaultPrevented() || reloadedExit.closePromptOpen || !reloadedExit.quitting.Load() || quitCalls != 2 {
		t.Fatalf("expected direct exit without prompt during remote control, prevented=%v prompt=%v quitting=%v quitCalls=%d", ev3.DefaultPrevented(), reloadedExit.closePromptOpen, reloadedExit.quitting.Load(), quitCalls)
	}
}

func TestLoadClosePreferenceMigratesLegacyPreference(t *testing.T) {
	// Legacy close_to_tray=true migrates without prompting.
	_ = stubClosePrefHooks(t, true, true)
	aTray := &app{localPrefs: defaultLocalUIPrefs()}
	aTray.loadClosePreference()
	if !aTray.closeBehaviorChosen || !aTray.closeToTray || aTray.closeBehavior != 0 {
		t.Fatalf("expected legacy tray migrated, got chosen=%v tray=%v behavior=%d", aTray.closeBehaviorChosen, aTray.closeToTray, aTray.closeBehavior)
	}
	if got := loadLocalPrefs().CloseBehavior; got != "tray" {
		t.Fatalf("migrated CloseBehavior = %q, want tray", got)
	}

	// Legacy close_to_tray=false migrates without prompting.
	_ = stubClosePrefHooks(t, true, false)
	aExit := &app{localPrefs: defaultLocalUIPrefs()}
	aExit.loadClosePreference()
	if !aExit.closeBehaviorChosen || aExit.closeToTray || aExit.closeBehavior != 1 {
		t.Fatalf("expected legacy exit migrated, got chosen=%v tray=%v behavior=%d", aExit.closeBehaviorChosen, aExit.closeToTray, aExit.closeBehavior)
	}
	if got := loadLocalPrefs().CloseBehavior; got != "exit" {
		t.Fatalf("migrated CloseBehavior = %q, want exit", got)
	}
}

func TestCloseBehaviorPromptModalRendersAndEscDismisses(t *testing.T) {
	stubTestLocale(t, "zh")
	a := &app{
		closePromptOpen: true,
	}
	tt := ui.NewTester(func(c *ui.Context) {
		p := a.resolvePalette(c, false)
		ui.Themed(c, p.uiTheme(c.Preferences())).Fill().Children(func() {
			a.closeBehaviorPromptModal(c, p)
		})
	}, 720, 560)
	if !a.closePromptOpen {
		t.Fatal("expected closePromptOpen true after initial render")
	}
	tt.Key(0, ui.KeyEscape)
	if a.closePromptOpen {
		t.Fatal("expected Escape to dismiss close behavior prompt modal")
	}
	if a.closeBehaviorChosen {
		t.Fatal("expected Escape dismiss not to mark closeBehaviorChosen")
	}
}

func TestApplyHostSessionStateInactiveDestroysOverlayAndGuardsQuitting(t *testing.T) {
	destroyCalls := 0
	a := &app{
		hostSessionActive:    true,
		destroyHostOverlayFn: func() { destroyCalls++ },
	}

	a.applyHostSessionState(hostsession.State{}, false)
	if destroyCalls != 1 {
		t.Fatalf("destroyHostOverlayFn calls after inactive state = %d, want 1", destroyCalls)
	}

	a.clearHostSessionUI()
	if destroyCalls != 2 {
		t.Fatalf("destroyHostOverlayFn calls after clearHostSessionUI = %d, want 2", destroyCalls)
	}

	a.quitting.Store(true)
	a.applyHostSessionState(hostsession.State{SessionID: "sess-1", StartedAt: time.Now().Unix()}, true)
	if a.hostSessionActive {
		t.Fatal("expected applyHostSessionState to ignore active state while quitting")
	}

	ran := false
	a.update(func() { ran = true })
	if ran {
		t.Fatal("expected app.update to drop callbacks while quitting")
	}
}

func TestHelperManagedAgentLifecycleProcess(t *testing.T) {
	mode := os.Getenv("DESKPEER_TEST_MANAGED_MODE")
	if mode == "" {
		return
	}
	switch mode {
	case "sleep":
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "ignore-sigterm":
		ignoreSIGTERMInTestHelper()
		if readyFile := os.Getenv("DESKPEER_TEST_READY_FILE"); readyFile != "" {
			_ = os.WriteFile(readyFile, []byte("ready"), 0o600)
		}
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "spawn-child":
		child := exec.Command(os.Args[0], "-test.run=^TestHelperManagedAgentLifecycleProcess$")
		child.Env = append(os.Environ(), "DESKPEER_TEST_MANAGED_MODE=sleep")
		if err := child.Start(); err != nil {
			os.Exit(2)
		}
		if pidFile := os.Getenv("DESKPEER_TEST_CHILD_PID_FILE"); pidFile != "" {
			_ = os.WriteFile(pidFile, []byte(strconv.Itoa(child.Process.Pid)), 0o600)
		}
		_ = child.Wait()
		os.Exit(0)
	case "spawn-child-ignore-sigterm":
		readyFile := os.Getenv("DESKPEER_TEST_READY_FILE")
		child := exec.Command(os.Args[0], "-test.run=^TestHelperManagedAgentLifecycleProcess$")
		child.Env = append(os.Environ(), "DESKPEER_TEST_MANAGED_MODE=ignore-sigterm", "DESKPEER_TEST_READY_FILE="+readyFile)
		if err := child.Start(); err != nil {
			os.Exit(2)
		}
		if pidFile := os.Getenv("DESKPEER_TEST_CHILD_PID_FILE"); pidFile != "" {
			_ = os.WriteFile(pidFile, []byte(strconv.Itoa(child.Process.Pid)), 0o600)
		}
		// Simulate real deskpeer-agent behavior (signals.go): parent exits immediately on SIGTERM.
		_ = child.Wait()
		os.Exit(0)
	}
}

func startTestManagedProcess(t *testing.T, a *app, mode string, extraEnv ...string) (*exec.Cmd, chan struct{}) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperManagedAgentLifecycleProcess$")
	cmd.Env = append(os.Environ(), append([]string{"DESKPEER_TEST_MANAGED_MODE=" + mode}, extraEnv...)...)
	configureManagedAgentProcess(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start helper process: %v", err)
	}
	guard := attachManagedAgentProcess(cmd)
	done := make(chan struct{})
	a.managed.mu.Lock()
	a.managed.wanted = true
	a.managed.cmd = cmd
	a.managed.guard = guard
	a.managed.done = done
	a.managed.mu.Unlock()
	go a.waitManagedAgent(cmd, guard, done)
	t.Cleanup(func() {
		a.stopManagedAgentAndWait()
	})
	return cmd, done
}

func TestShutdownStopsManagedAgentWaitsForExitAndClearsGuestCode(t *testing.T) {
	dir := t.TempDir()
	guestCodePath := filepath.Join(dir, "managed-guest-code.json")
	statePath := filepath.Join(dir, "host-session.json")
	approvalPath := filepath.Join(dir, "host-approval.json")
	approvalCmdPath := filepath.Join(dir, "host-approval-cmd.json")

	t.Setenv("DESKPEER_MANAGED_AGENT_GUEST_CODE_PATH", guestCodePath)
	t.Setenv("DESKPEER_HOST_SESSION_PATH", statePath)
	t.Setenv("DESKPEER_HOST_APPROVAL_PATH", approvalPath)
	t.Setenv("DESKPEER_HOST_APPROVAL_COMMAND_PATH", approvalCmdPath)

	if err := guestcode.Save(guestCodePath, guestcode.State{
		Code:      "123456789",
		ExpiresAt: time.Now().Add(10 * time.Minute).Unix(),
		UpdatedAt: time.Now().Unix(),
	}); err != nil {
		t.Fatalf("save guest code: %v", err)
	}
	if err := os.WriteFile(statePath, []byte(`{"session_id":"s1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(approvalPath, []byte(`{"session_id":"s1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(approvalCmdPath, []byte(`{"session_id":"s1"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	destroyOverlayCalls := 0
	a := &app{
		destroyHostOverlayFn: func() { destroyOverlayCalls++ },
	}
	_, done := startTestManagedProcess(t, a, "sleep")

	a.shutdown()

	if !a.quitting.Load() {
		t.Fatal("expected quitting to be true after shutdown")
	}
	select {
	case <-done:
	default:
		t.Fatal("expected shutdown() to wait until managed agent process exited")
	}
	if destroyOverlayCalls != 1 {
		t.Fatalf("destroyHostOverlayFn calls = %d, want 1", destroyOverlayCalls)
	}
	for _, p := range []string{guestCodePath, statePath, approvalPath, approvalCmdPath} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("expected %s to be removed on shutdown, stat err=%v", p, err)
		}
	}

	// Idempotent second call.
	a.shutdown()
	if destroyOverlayCalls != 1 {
		t.Fatalf("expected second shutdown() to be idempotent, destroyHostOverlayFn calls = %d", destroyOverlayCalls)
	}
}

func TestStopManagedAgentTerminatesChildProcessTree(t *testing.T) {
	dir := t.TempDir()
	childPIDPath := filepath.Join(dir, "child.pid")
	t.Setenv("DESKPEER_MANAGED_AGENT_GUEST_CODE_PATH", filepath.Join(dir, "managed-guest-code.json"))
	t.Setenv("DESKPEER_HOST_SESSION_PATH", filepath.Join(dir, "host-session.json"))
	t.Setenv("DESKPEER_HOST_APPROVAL_PATH", filepath.Join(dir, "host-approval.json"))
	t.Setenv("DESKPEER_HOST_APPROVAL_COMMAND_PATH", filepath.Join(dir, "host-approval-cmd.json"))

	a := &app{}
	_, done := startTestManagedProcess(t, a, "spawn-child", "DESKPEER_TEST_CHILD_PID_FILE="+childPIDPath)

	var childPID int
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(childPIDPath)
		if err == nil {
			if pid, parseErr := strconv.Atoi(strings.TrimSpace(string(raw))); parseErr == nil && pid > 0 {
				childPID = pid
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	if childPID <= 0 {
		t.Fatal("timed out waiting for helper process to spawn child")
	}

	a.stopManagedAgentAndWait()

	select {
	case <-done:
	default:
		t.Fatal("expected parent managed process to exit after stopManagedAgentAndWait")
	}

	killDeadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(killDeadline) {
		if !testProcessAlive(childPID) {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("expected child process %d to be terminated with managed agent process tree", childPID)
}

func TestStopManagedAgentEscalatesToSIGKILLWhenSIGTERMIsIgnored(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SIGTERM escalation is Unix-specific")
	}
	dir := t.TempDir()
	readyFile := filepath.Join(dir, "ready")
	t.Setenv("DESKPEER_MANAGED_AGENT_GUEST_CODE_PATH", filepath.Join(dir, "managed-guest-code.json"))
	t.Setenv("DESKPEER_HOST_SESSION_PATH", filepath.Join(dir, "host-session.json"))
	t.Setenv("DESKPEER_HOST_APPROVAL_PATH", filepath.Join(dir, "host-approval.json"))
	t.Setenv("DESKPEER_HOST_APPROVAL_COMMAND_PATH", filepath.Join(dir, "host-approval-cmd.json"))

	a := &app{}
	_, done := startTestManagedProcess(t, a, "ignore-sigterm", "DESKPEER_TEST_READY_FILE="+readyFile)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(readyFile); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	a.stopManagedAgentAndWait()

	select {
	case <-done:
	default:
		t.Fatal("expected managed agent ignoring SIGTERM to be killed via SIGKILL escalation")
	}
}

func TestStopManagedAgentTerminatesChildIgnoringSIGTERMWhenParentExitsFast(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SIGTERM escalation is Unix-specific")
	}
	dir := t.TempDir()
	childPIDPath := filepath.Join(dir, "child.pid")
	readyFile := filepath.Join(dir, "ready")
	t.Setenv("DESKPEER_MANAGED_AGENT_GUEST_CODE_PATH", filepath.Join(dir, "managed-guest-code.json"))
	t.Setenv("DESKPEER_HOST_SESSION_PATH", filepath.Join(dir, "host-session.json"))
	t.Setenv("DESKPEER_HOST_APPROVAL_PATH", filepath.Join(dir, "host-approval.json"))
	t.Setenv("DESKPEER_HOST_APPROVAL_COMMAND_PATH", filepath.Join(dir, "host-approval-cmd.json"))

	a := &app{}
	_, done := startTestManagedProcess(
		t,
		a,
		"spawn-child-ignore-sigterm",
		"DESKPEER_TEST_CHILD_PID_FILE="+childPIDPath,
		"DESKPEER_TEST_READY_FILE="+readyFile,
	)

	var childPID int
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(childPIDPath)
		_, readyErr := os.Stat(readyFile)
		if err == nil && readyErr == nil {
			if pid, parseErr := strconv.Atoi(strings.TrimSpace(string(raw))); parseErr == nil && pid > 0 {
				childPID = pid
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	if childPID <= 0 {
		t.Fatal("timed out waiting for child process ignoring SIGTERM to become ready")
	}
	t.Cleanup(func() {
		if testProcessAlive(childPID) {
			if p, err := os.FindProcess(childPID); err == nil {
				_ = p.Kill()
			}
		}
	})

	a.stopManagedAgentAndWait()

	select {
	case <-done:
	default:
		t.Fatal("expected parent managed process to exit after stopManagedAgentAndWait")
	}

	killDeadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(killDeadline) {
		if !testProcessAlive(childPID) {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("expected child process %d ignoring SIGTERM to be killed even when parent exited immediately on SIGTERM", childPID)
}

func TestStopManagedAgentAndWaitClearsGuestCodeWithoutActiveCmd(t *testing.T) {
	prevRunning := isWindowsServiceRunningFn
	isWindowsServiceRunningFn = func(*app) bool { return false }
	t.Cleanup(func() { isWindowsServiceRunningFn = prevRunning })

	dir := t.TempDir()
	guestCodePath := filepath.Join(dir, "managed-guest-code.json")
	statePath := filepath.Join(dir, "host-session.json")
	approvalPath := filepath.Join(dir, "host-approval.json")
	approvalCmdPath := filepath.Join(dir, "host-approval-cmd.json")

	t.Setenv("DESKPEER_MANAGED_AGENT_GUEST_CODE_PATH", guestCodePath)
	t.Setenv("DESKPEER_HOST_SESSION_PATH", statePath)
	t.Setenv("DESKPEER_HOST_APPROVAL_PATH", approvalPath)
	t.Setenv("DESKPEER_HOST_APPROVAL_COMMAND_PATH", approvalCmdPath)

	a := &app{}
	// Simulate an in-flight start/stop holding opMu and writing a final guest code right before releasing opMu.
	a.managed.opMu.Lock()
	doneWrite := make(chan struct{})
	go func() {
		defer close(doneWrite)
		time.Sleep(30 * time.Millisecond)
		_ = guestcode.Save(guestCodePath, guestcode.State{
			Code:      "987654321",
			ExpiresAt: time.Now().Add(10 * time.Minute).Unix(),
			UpdatedAt: time.Now().Unix(),
		})
		a.managed.opMu.Unlock()
	}()

	a.stopManagedAgentAndWait()
	<-doneWrite

	if _, err := os.Stat(guestCodePath); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be removed after stopManagedAgentAndWait even without prevDone, stat err=%v", guestCodePath, err)
	}
}

type fakeTray struct {
	nativeAlive bool
	menu        *mygo.Menu
	nativeMenu  *mygo.Menu
	onClick     []func()
	onRight     []func()
	popupCount  int
	destroyed   bool
	nextChoice  string
}

func newFakeTray(nextChoice string) *fakeTray {
	return &fakeTray{
		nativeAlive: true,
		nextChoice:  nextChoice,
	}
}

func (f *fakeTray) SetMenu(m *mygo.Menu) {
	f.menu = m
	// Mirrors mygo.Tray.do: once Destroy() clears t.native, SetMenu(nil) does not reach the native backend.
	if f.nativeAlive {
		f.nativeMenu = m
	}
}

func (f *fakeTray) PopUpMenu() {
	if !f.nativeAlive || f.menu == nil {
		return
	}
	f.popUpMenu(f.menu)
}

func (f *fakeTray) popUpMenu(m *mygo.Menu) {
	f.popupCount++
	choice := f.nextChoice
	f.nextChoice = ""
	if choice == "" || m == nil {
		return
	}
	for _, item := range m.Items() {
		if item.Label == choice && item.Click != nil {
			item.Click(item, nil)
			return
		}
	}
}

func (f *fakeTray) OnClick(fn func()) func() {
	f.onClick = append(f.onClick, fn)
	return func() {}
}

func (f *fakeTray) OnRightClick(fn func()) func() {
	f.onRight = append(f.onRight, fn)
	return func() {}
}

func (f *fakeTray) Destroy() {
	f.destroyed = true
	f.nativeAlive = false
}

func (f *fakeTray) simulateWindowsRightClick() {
	for _, fn := range f.onRight {
		fn()
	}
	// Mirrors mygo@v0.10.0/internal/windows/tray.go:405-411:
	// wmRButtonUp calls RightClicked(), then calls t.PopUpMenu(t.menu) if t.menu != nil.
	if f.nativeMenu != nil {
		f.popUpMenu(f.nativeMenu)
	}
}

func (f *fakeTray) simulateDarwinRightClick() {
	for _, fn := range f.onRight {
		fn()
	}
}

func (f *fakeTray) simulateLeftClick() {
	for _, fn := range f.onClick {
		fn()
	}
}

func TestWindowsTrayRightClickQuitPopsUpOnceAndQuitsImmediately(t *testing.T) {
	origSvc := isWindowsServiceRunningFn
	origProc := isWindowsServiceProcessRunningFn
	isWindowsServiceRunningFn = func(*app) bool { return false }
	isWindowsServiceProcessRunningFn = func(*app) bool { return false }
	t.Cleanup(func() {
		isWindowsServiceRunningFn = origSvc
		isWindowsServiceProcessRunningFn = origProc
	})
	stubTestLocale(t, "zh")
	quitCalls := 0
	destroyOverlayCalls := 0
	tray := newFakeTray(tr("Quit DeskPeer"))
	a := &app{
		closeBehaviorChosen:  true,
		closeToTray:          true,
		tray:                 tray,
		quitAppFn:            func() { quitCalls++ },
		destroyHostOverlayFn: func() { destroyOverlayCalls++ },
	}
	a.configureTray(tray, "windows")

	tray.simulateWindowsRightClick()

	if tray.popupCount != 1 {
		t.Fatalf("Windows tray popupCount = %d, want 1 (must not reopen a second menu on Quit)", tray.popupCount)
	}
	if quitCalls != 1 {
		t.Fatalf("quitAppFn calls = %d, want 1", quitCalls)
	}
	if !a.quitting.Load() {
		t.Fatal("expected quitting to be true after clicking Quit DeskPeer in Windows tray menu")
	}
	if !tray.destroyed || a.tray != nil {
		t.Fatalf("expected tray destroyed and cleared, destroyed=%v a.tray=%v", tray.destroyed, a.tray)
	}
	if tray.nativeMenu != nil {
		t.Fatal("expected nativeMenu cleared before Destroy() so Windows wmRButtonUp cannot reopen menu")
	}
	if destroyOverlayCalls != 1 {
		t.Fatalf("destroyHostOverlayFn calls = %d, want 1", destroyOverlayCalls)
	}
}

func TestWindowsTrayRightClickOpenAndLeftClick(t *testing.T) {
	stubTestLocale(t, "zh")
	tray := newFakeTray("")
	a := &app{
		tray: tray,
	}
	a.configureTray(tray, "windows")

	tray.simulateLeftClick()
	if tray.popupCount != 0 {
		t.Fatalf("left click popupCount = %d, want 0", tray.popupCount)
	}

	tray.simulateWindowsRightClick()
	if tray.popupCount != 1 {
		t.Fatalf("right click popupCount = %d, want 1", tray.popupCount)
	}
	if tray.nativeMenu == nil || len(tray.nativeMenu.Items()) == 0 {
		t.Fatal("expected Windows right-click to attach dynamic tray menu")
	}
}

func TestDarwinTrayRightClickQuitPopsUpOnceAndClearsMenu(t *testing.T) {
	stubTestLocale(t, "zh")
	quitCalls := 0
	tray := newFakeTray(tr("Quit DeskPeer"))
	a := &app{
		tray:      tray,
		quitAppFn: func() { quitCalls++ },
	}
	a.configureTray(tray, "darwin")

	tray.simulateDarwinRightClick()
	if tray.popupCount != 1 || quitCalls != 1 || !tray.destroyed || tray.nativeMenu != nil {
		t.Fatalf("unexpected darwin quit state: popup=%d quit=%d destroyed=%v nativeMenu=%v", tray.popupCount, quitCalls, tray.destroyed, tray.nativeMenu)
	}

	// Dismissing without clicking an item should also clear menu after PopUpMenu returns.
	tray2 := newFakeTray("")
	a2 := &app{tray: tray2}
	a2.configureTray(tray2, "darwin")
	tray2.simulateDarwinRightClick()
	if tray2.popupCount != 1 || tray2.nativeMenu != nil {
		t.Fatalf("unexpected darwin dismiss state: popup=%d nativeMenu=%v", tray2.popupCount, tray2.nativeMenu)
	}
}

func TestLinuxTraySetsMenuUpFront(t *testing.T) {
	stubTestLocale(t, "zh")
	tray := newFakeTray("")
	a := &app{tray: tray}
	a.configureTray(tray, "linux")
	if tray.nativeMenu == nil || len(tray.nativeMenu.Items()) == 0 {
		t.Fatal("expected Linux tray to attach menu up front")
	}
	if len(tray.onClick) != 0 || len(tray.onRight) != 0 {
		t.Fatalf("expected Linux tray not to register OnClick/OnRightClick, got click=%d right=%d", len(tray.onClick), len(tray.onRight))
	}
}

func TestWindowsTrayQuitWithRunningServiceStopsServiceAndHandlesCancel(t *testing.T) {
	t.Setenv("DESKPEER_UI_PREFS_PATH", filepath.Join(t.TempDir(), "ui-prefs.json"))
	origSvc := isWindowsServiceRunningFn
	origProc := isWindowsServiceProcessRunningFn
	origStop := stopWindowsServiceFn
	origRunStop := runQuitServiceStopFn
	t.Cleanup(func() {
		isWindowsServiceRunningFn = origSvc
		isWindowsServiceProcessRunningFn = origProc
		stopWindowsServiceFn = origStop
		runQuitServiceStopFn = origRunStop
	})
	stubTestLocale(t, "zh")

	svcRunning := true
	isWindowsServiceRunningFn = func(*app) bool { return svcRunning }
	isWindowsServiceProcessRunningFn = func(*app) bool { return false }
	runQuitServiceStopFn = func(a *app) { a.stopBackgroundServiceAndQuit() }

	// 1. If UAC/stop fails, GUI must remain open with an actionable warning rather
	// than closing while background remote control is still active.
	stopCalls := 0
	stopWindowsServiceFn = func(*app) error {
		stopCalls++
		return errors.New("canceled by user")
	}
	quitCalls := 0
	trayCancel := newFakeTray(tr("Quit DeskPeer"))
	aCancel := &app{
		localPrefs:           defaultLocalUIPrefs(),
		closeBehaviorChosen:  true,
		closeToTray:          true,
		tray:                 trayCancel,
		quitAppFn:            func() { quitCalls++ },
		destroyHostOverlayFn: func() {},
	}
	aCancel.mainWinHidden.Store(true)
	aCancel.configureTray(trayCancel, "windows")
	trayCancel.simulateWindowsRightClick()

	if stopCalls != 1 {
		t.Fatalf("stopWindowsServiceFn calls = %d, want 1", stopCalls)
	}
	if quitCalls != 0 || aCancel.quitting.Load() {
		t.Fatalf("app must NOT quit when stopping background service fails (quit=%d quitting=%v)", quitCalls, aCancel.quitting.Load())
	}
	if aCancel.toastTone != badgeDanger || aCancel.toastText == "" {
		t.Fatalf("expected danger warning toast after stop failure, got (%q, %v)", aCancel.toastText, aCancel.toastTone)
	}

	// 2. When stopping service succeeds, app proceeds to quit cleanly.
	stopWindowsServiceFn = func(*app) error {
		stopCalls++
		svcRunning = false
		return nil
	}
	trayCancel.nextChoice = tr("Quit DeskPeer")
	trayCancel.simulateWindowsRightClick()
	if stopCalls != 2 || quitCalls != 1 || !aCancel.quitting.Load() {
		t.Fatalf("expected clean quit after service stop: stopCalls=%d quitCalls=%d quitting=%v", stopCalls, quitCalls, aCancel.quitting.Load())
	}
}

func TestTrayMenuUsesSimpleOpenAndQuitLabels(t *testing.T) {
	origSvc := isWindowsServiceRunningFn
	origProc := isWindowsServiceProcessRunningFn
	t.Cleanup(func() {
		isWindowsServiceRunningFn = origSvc
		isWindowsServiceProcessRunningFn = origProc
	})
	stubTestLocale(t, "zh")

	for _, svcRunning := range []bool{false, true} {
		isWindowsServiceRunningFn = func(*app) bool { return svcRunning }
		isWindowsServiceProcessRunningFn = func(*app) bool { return false }

		a := &app{}
		menu := a.trayMenu()
		if menu == nil {
			t.Fatalf("serviceRunning=%v: expected non-nil tray menu", svcRunning)
		}
		hasOpen, hasQuit := false, false
		for _, item := range menu.Items() {
			switch item.Label {
			case "打开 DeskPeer":
				hasOpen = true
			case "完全退出":
				hasQuit = true
			}
			if strings.Contains(item.Label, "仅退出") || strings.Contains(item.Label, "后台被控") || strings.Contains(item.Label, "（") {
				t.Fatalf("serviceRunning=%v: unexpected verbose tray menu label %q", svcRunning, item.Label)
			}
		}
		if !hasOpen || !hasQuit {
			labels := make([]string, 0, len(menu.Items()))
			for _, item := range menu.Items() {
				if item.Label != "" {
					labels = append(labels, item.Label)
				}
			}
			t.Fatalf("serviceRunning=%v: tray menu labels=%v, want 打开 DeskPeer and 完全退出", svcRunning, labels)
		}
	}
}

func TestStopManagedAgentTerminatesOrphanUserAgentViaLockMetaAndIgnoresSystemLock(t *testing.T) {
	origSvc := isWindowsServiceRunningFn
	origVerify := verifyOrphanManagedAgentProcessFn
	t.Cleanup(func() {
		isWindowsServiceRunningFn = origSvc
		verifyOrphanManagedAgentProcessFn = origVerify
	})
	isWindowsServiceRunningFn = func(*app) bool { return false }

	dir := t.TempDir()
	idPath := filepath.Join(dir, "managed-agent-identity.json")
	lockPath := filepath.Join(dir, "deskpeer-agent.lock")
	t.Setenv("DESKPEER_MANAGED_AGENT_IDENTITY_PATH", idPath)
	t.Setenv("DESKPEER_MANAGED_AGENT_GUEST_CODE_PATH", filepath.Join(dir, "managed-guest-code.json"))
	t.Setenv("DESKPEER_HOST_SESSION_PATH", filepath.Join(dir, "host-session.json"))
	t.Setenv("DESKPEER_HOST_APPROVAL_PATH", filepath.Join(dir, "host-approval.json"))
	t.Setenv("DESKPEER_HOST_APPROVAL_COMMAND_PATH", filepath.Join(dir, "host-approval-cmd.json"))

	// Spawn a detached helper process simulating an untracked local user agent.
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperManagedAgentLifecycleProcess$")
	cmd.Env = append(os.Environ(), "DESKPEER_TEST_MANAGED_MODE=sleep")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start orphan helper: %v", err)
	}
	doneWait := make(chan error, 1)
	go func() { doneWait <- cmd.Wait() }()
	t.Cleanup(func() {
		if testProcessAlive(cmd.Process.Pid) {
			_ = cmd.Process.Kill()
		}
	})

	verifyOrphanManagedAgentProcessFn = func(pid int, _ string) bool {
		return pid == cmd.Process.Pid
	}

	// 1. If meta marks is_system=true, user cleanup MUST NOT terminate it.
	sysMeta, _ := json.Marshal(orphanAgentLockMeta{PID: cmd.Process.Pid, Exe: os.Args[0], IsSystem: true})
	if err := os.WriteFile(lockPath+".meta", sysMeta, 0o600); err != nil {
		t.Fatal(err)
	}
	a := &app{}
	a.stopManagedAgentAndWait()
	if !testProcessAlive(cmd.Process.Pid) {
		t.Fatal("user-mode cleanup must NEVER terminate an is_system lock holder")
	}

	// 2. When meta marks a non-system user agent (is_system=false) even with
	// a.managed.cmd == nil, stopManagedAgentAndWait MUST terminate it cleanly.
	userMeta, _ := json.Marshal(orphanAgentLockMeta{PID: cmd.Process.Pid, Exe: os.Args[0], IsSystem: false})
	if err := os.WriteFile(lockPath+".meta", userMeta, 0o600); err != nil {
		t.Fatal(err)
	}
	a.stopManagedAgentAndWait()
	select {
	case <-doneWait:
	case <-time.After(2 * time.Second):
		t.Fatalf("expected orphaned user-mode lock holder pid=%d to exit on stopManagedAgentAndWait", cmd.Process.Pid)
	}
}

func TestDevBuildCloseDoesNotStopInstalledWindowsService(t *testing.T) {
	origDev := appIsDev
	origSvc := isWindowsServiceRunningFn
	origProc := isWindowsServiceProcessRunningFn
	origStop := stopWindowsServiceFn
	origRunStop := runQuitServiceStopFn
	t.Cleanup(func() {
		appIsDev = origDev
		isWindowsServiceRunningFn = origSvc
		isWindowsServiceProcessRunningFn = origProc
		stopWindowsServiceFn = origStop
		runQuitServiceStopFn = origRunStop
	})

	appIsDev = func() bool { return true }
	isWindowsServiceRunningFn = func(*app) bool { return false }
	isWindowsServiceProcessRunningFn = func(*app) bool { return true }
	runQuitServiceStopFn = func(a *app) { a.stopBackgroundServiceAndQuit() }

	stopCalls := 0
	stopWindowsServiceFn = func(*app) error {
		stopCalls++
		return nil
	}
	quitCalls := 0
	a := &app{
		closeBehaviorChosen:  true,
		closeToTray:          false,
		quitAppFn:            func() { quitCalls++ },
		destroyHostOverlayFn: func() {},
	}
	a.quitCompletely()

	if stopCalls != 0 {
		t.Fatalf("closing a dev build that does not match DeskPeerService must NOT stop production DeskPeerService (stopCalls=%d)", stopCalls)
	}
	if quitCalls != 1 || !a.quitting.Load() {
		t.Fatalf("dev build should still quit cleanly without touching production service (quitCalls=%d quitting=%v)", quitCalls, a.quitting.Load())
	}
}

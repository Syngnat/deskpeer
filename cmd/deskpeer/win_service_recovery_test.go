package main

import (
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/winlock"
)

func stubWindowsRecoveryEnv(t *testing.T) {
	t.Helper()
	t.Setenv("DESKPEER_UI_PREFS_PATH", filepath.Join(t.TempDir(), "ui-prefs.json"))
	origGOOS := hostGOOSFn
	origQuery := queryWindowsServiceStatusFn
	origMatch := windowsServiceMatchesCurrentInstallFn
	origLocked := isWindowsSessionLockedFn
	origHasExe := hasWindowsServiceExecutableFn
	origStart := startWindowsServiceElevatedFn
	origRunning := isWindowsServiceRunningFn
	origProc := isWindowsServiceProcessRunningFn
	origSync := syncWindowsServiceConfigFn
	origConfirm := windowsServiceStoppedConfirmDelay
	origPoll := windowsServiceStoppedPollInterval
	origDev := appIsDev
	t.Cleanup(func() {
		hostGOOSFn = origGOOS
		queryWindowsServiceStatusFn = origQuery
		windowsServiceMatchesCurrentInstallFn = origMatch
		isWindowsSessionLockedFn = origLocked
		hasWindowsServiceExecutableFn = origHasExe
		startWindowsServiceElevatedFn = origStart
		isWindowsServiceRunningFn = origRunning
		isWindowsServiceProcessRunningFn = origProc
		syncWindowsServiceConfigFn = origSync
		windowsServiceStoppedConfirmDelay = origConfirm
		windowsServiceStoppedPollInterval = origPoll
		appIsDev = origDev
	})
	hostGOOSFn = func() string { return "windows" }
	appIsDev = func() bool { return false }
	isWindowsSessionLockedFn = func() bool { return false }
	hasWindowsServiceExecutableFn = func() bool { return true }
	windowsServiceStoppedConfirmDelay = 0
	windowsServiceStoppedPollInterval = 5 * time.Millisecond
	syncWindowsServiceConfigFn = func(_ *app, _ string, _ bool) error { return nil }
}

// testUIDispatcher mirrors mygo.Window.Update's single-threaded asynchronous UI
// queue so nested a.update() calls (such as showToast inside update) never
// deadlock and -race tests serialize all UI state cleanly.
type testUIDispatcher struct {
	a      *app
	mu     sync.Mutex
	closed bool
	ch     chan func()
	exited chan struct{}
}

func attachTestUIDispatcher(t *testing.T, a *app) *testUIDispatcher {
	t.Helper()
	d := &testUIDispatcher{
		a:      a,
		ch:     make(chan func(), 128),
		exited: make(chan struct{}),
	}
	go func() {
		defer close(d.exited)
		for fn := range d.ch {
			if a.quitting.Load() {
				continue
			}
			fn()
		}
	}()
	a.updateFn = func(fn func()) {
		d.post(fn)
	}
	t.Cleanup(func() {
		a.quitting.Store(true)
		d.close()
		deadline := time.Now().Add(time.Second)
		for a.winServiceReconciling.Load() && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		a.stopManagedAgentAndWait()
	})
	return d
}

func (d *testUIDispatcher) post(fn func()) {
	d.mu.Lock()
	if d.closed || d.a.quitting.Load() {
		d.mu.Unlock()
		return
	}
	d.ch <- fn
	d.mu.Unlock()
}

func (d *testUIDispatcher) do(fn func()) {
	done := make(chan struct{})
	d.post(func() {
		defer close(done)
		fn()
	})
	<-done
}

func (d *testUIDispatcher) close() {
	d.mu.Lock()
	if !d.closed {
		d.closed = true
		close(d.ch)
	}
	d.mu.Unlock()
	<-d.exited
}

func TestShouldAutoRecoverWindowsServicePolicy(t *testing.T) {
	stoppedBase := winServiceAutoRecoverInput{
		GOOS:                   "windows",
		ServiceStatus:          winlock.ServiceStopped,
		ServiceMatchesInstall:  true,
		ServiceExeAvailable:    true,
		AlreadyAttemptedLaunch: false,
	}
	if !shouldAutoRecoverWindowsService(stoppedBase) {
		t.Fatal("expected installed+stopped matching Windows service to allow one-shot auto recovery")
	}
	notInstalledBase := winServiceAutoRecoverInput{
		GOOS:                   "windows",
		ServiceStatus:          winlock.ServiceNotInstalled,
		ServiceExeAvailable:    true,
		AlreadyAttemptedLaunch: false,
	}
	if !shouldAutoRecoverWindowsService(notInstalledBase) {
		t.Fatal("expected missing Windows service in prod build with bundled service exe to allow one-shot auto install")
	}
	cases := []struct {
		name string
		base winServiceAutoRecoverInput
		mut  func(*winServiceAutoRecoverInput)
	}{
		{"non_windows", stoppedBase, func(in *winServiceAutoRecoverInput) { in.GOOS = "darwin" }},
		{"quitting", stoppedBase, func(in *winServiceAutoRecoverInput) { in.Quitting = true }},
		{"guest_mode", stoppedBase, func(in *winServiceAutoRecoverInput) { in.GuestMode = true }},
		{"active_host_session", stoppedBase, func(in *winServiceAutoRecoverInput) { in.HostSessionActive = true }},
		{"session_locked", stoppedBase, func(in *winServiceAutoRecoverInput) { in.SessionLocked = true }},
		{"biometric_locked", stoppedBase, func(in *winServiceAutoRecoverInput) { in.BiometricLocked = true }},
		{"already_running", stoppedBase, func(in *winServiceAutoRecoverInput) { in.ServiceStatus = winlock.ServiceRunning }},
		{"starting", stoppedBase, func(in *winServiceAutoRecoverInput) { in.ServiceStatus = winlock.ServiceStarting }},
		{"unknown", stoppedBase, func(in *winServiceAutoRecoverInput) { in.ServiceStatus = winlock.ServiceUnknown }},
		{"install_mismatch_dev_or_other", stoppedBase, func(in *winServiceAutoRecoverInput) { in.ServiceMatchesInstall = false }},
		{"already_attempted_no_loop", stoppedBase, func(in *winServiceAutoRecoverInput) { in.AlreadyAttemptedLaunch = true }},
		{"service_busy", stoppedBase, func(in *winServiceAutoRecoverInput) { in.ServiceBusy = true }},
		{"not_installed_dev_blocked", notInstalledBase, func(in *winServiceAutoRecoverInput) { in.IsDev = true }},
		{"not_installed_no_service_exe", notInstalledBase, func(in *winServiceAutoRecoverInput) { in.ServiceExeAvailable = false }},
		{"not_installed_locked_deferred", notInstalledBase, func(in *winServiceAutoRecoverInput) { in.SessionLocked = true }},
		{"not_installed_already_attempted", notInstalledBase, func(in *winServiceAutoRecoverInput) { in.AlreadyAttemptedLaunch = true }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := tc.base
			tc.mut(&in)
			if shouldAutoRecoverWindowsService(in) {
				t.Fatalf("%s: expected auto recovery to be blocked, got true for %+v", tc.name, in)
			}
		})
	}
}

func TestServiceBinaryConfigMatchesCurrentInstallAcceptsUnifiedAndLegacySiblingButRejectsDev(t *testing.T) {
	cfgPath := `C:\ProgramData\DeskPeer\service-agent.json`
	prodExe := `D:\Personal\Tools\DeskPeer\DeskPeer\DeskPeer.exe`

	unified := winlock.ServiceBinaryConfig{
		ServiceExe: `D:\Personal\Tools\DeskPeer\DeskPeer\deskpeer-service.exe`,
		AgentPath:  prodExe,
		ConfigPath: cfgPath,
	}
	if !serviceBinaryConfigMatchesCurrentInstall(unified, nil, prodExe, cfgPath) {
		t.Fatal("expected exact unified DeskPeer.exe registration to match")
	}

	legacySibling := winlock.ServiceBinaryConfig{
		ServiceExe: `D:\Personal\Tools\DeskPeer\DeskPeer\deskpeer-service.exe`,
		AgentPath:  `D:\Personal\Tools\DeskPeer\DeskPeer\deskpeer-agent.exe`,
		ConfigPath: cfgPath,
	}
	if !serviceBinaryConfigMatchesCurrentInstall(legacySibling, nil, prodExe, cfgPath) {
		t.Fatal("expected legacy sibling deskpeer-agent.exe in same install dir to match")
	}

	devExe := `C:\Users\dev\WorkSpace\deskpeer\build\windows-amd64\DeskPeer.exe`
	if serviceBinaryConfigMatchesCurrentInstall(unified, nil, devExe, cfgPath) {
		t.Fatal("dev build executable must NOT match production DeskPeerService")
	}

	strayOldInstall := `C:\Users\u\AppData\Local\Programs\DeskPeer\DeskPeer.exe`
	if serviceBinaryConfigMatchesCurrentInstall(unified, nil, strayOldInstall, cfgPath) {
		t.Fatal("separate secondary install dir must NOT match production DeskPeerService")
	}

	if serviceBinaryConfigMatchesCurrentInstall(unified, errors.New("access denied"), prodExe, cfgPath) {
		t.Fatal("SCM query error must fail closed to false")
	}
}

func TestStoppedWindowsServiceStartupTriggersOneShotUACAndAcceptRestoresSystemService(t *testing.T) {
	stubWindowsRecoveryEnv(t)
	stubTestLocale(t, "zh")

	var statusMu sync.Mutex
	svcStatus := winlock.ServiceStopped
	getStatus := func() winlock.ServiceStatus {
		statusMu.Lock()
		defer statusMu.Unlock()
		return svcStatus
	}
	setStatus := func(st winlock.ServiceStatus) {
		statusMu.Lock()
		svcStatus = st
		statusMu.Unlock()
	}

	isWindowsServiceRunningFn = func(*app) bool { return getStatus() == winlock.ServiceRunning }
	isWindowsServiceProcessRunningFn = func(*app) bool { return getStatus() == winlock.ServiceRunning }
	queryWindowsServiceStatusFn = func(*app) winlock.ServiceStatus { return getStatus() }
	windowsServiceMatchesCurrentInstallFn = func(*app) bool { return true }

	a := newTestWorkbenchApp(t, "zh-Hans")
	uiDisp := attachTestUIDispatcher(t, a)
	a.localPrefs = defaultLocalUIPrefs()
	a.devicesLoaded = true
	a.signalOnline = true
	a.signalingPinged.Store(true)
	a.localAgent = localAgentState{Configured: true, Registered: true, DeviceID: "local-pc", Email: a.user.Email}
	a.devices = []client.Device{{ID: "local-pc", Name: "DESKTOP-P68O8P6", Platform: "windows", Role: "target", Online: true}}

	uacDone := make(chan bool, 4)
	var uacCalls atomic.Int32
	startWindowsServiceElevatedFn = func(a *app, autoTriggered bool) {
		uacCalls.Add(1)
		go func() {
			setStatus(winlock.ServiceRunning)
			a.handleWindowsServiceEnableResult(autoTriggered, winlock.ServiceRunning, nil, nil, true)
			uiDisp.do(func() {})
			uacDone <- autoTriggered
		}()
	}

	uiDisp.do(func() {
		a.startManagedAgentWithReplaceMode("force")
	})

	select {
	case auto := <-uacDone:
		if !auto {
			t.Fatal("expected startup recovery UAC to be marked autoTriggered=true")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected stopped DeskPeerService at startup/session-restore to trigger one-shot UAC start")
	}

	uiDisp.do(func() {
		if got := uacCalls.Load(); got != 1 {
			t.Fatalf("uacCalls = %d, want 1", got)
		}
		if a.winServiceStatus != winlock.ServiceRunning {
			t.Fatalf("winServiceStatus = %q, want running", a.winServiceStatus)
		}
		if h := a.currentLocalHostHealth(); h.HasAlert() {
			t.Fatalf("expected healthy status after service start, got %+v", h)
		}
		if got := a.trayHealthToolTip(); got != "DeskPeer" {
			t.Fatalf("tray tooltip = %q, want DeskPeer", got)
		}
	})
}

func TestStoppedWindowsServiceUACDeclineDoesNotLoopAndKeepsPersistentUIAndTrayStart(t *testing.T) {
	stubWindowsRecoveryEnv(t)
	stubTestLocale(t, "zh")

	var statusMu sync.Mutex
	svcStatus := winlock.ServiceStopped
	getStatus := func() winlock.ServiceStatus {
		statusMu.Lock()
		defer statusMu.Unlock()
		return svcStatus
	}
	setStatus := func(st winlock.ServiceStatus) {
		statusMu.Lock()
		svcStatus = st
		statusMu.Unlock()
	}

	isWindowsServiceRunningFn = func(*app) bool { return getStatus() == winlock.ServiceRunning }
	isWindowsServiceProcessRunningFn = func(*app) bool { return getStatus() == winlock.ServiceRunning }
	queryWindowsServiceStatusFn = func(*app) winlock.ServiceStatus { return getStatus() }
	windowsServiceMatchesCurrentInstallFn = func(*app) bool { return true }

	a := newTestWorkbenchApp(t, "zh-Hans")
	uiDisp := attachTestUIDispatcher(t, a)
	a.localPrefs = defaultLocalUIPrefs()
	a.devicesLoaded = true
	a.signalOnline = true
	a.signalingPinged.Store(true)
	a.localAgent = localAgentState{Configured: true, Registered: true, DeviceID: "local-pc", Email: a.user.Email}
	a.devices = []client.Device{{ID: "local-pc", Name: "DESKTOP-P68O8P6", Platform: "windows", Role: "target", Online: true}}

	uacDone := make(chan bool, 4)
	var uacCalls atomic.Int32
	startWindowsServiceElevatedFn = func(a *app, autoTriggered bool) {
		n := uacCalls.Add(1)
		go func() {
			if n == 1 {
				// User cancels startup UAC.
				a.handleWindowsServiceEnableResult(autoTriggered, winlock.ServiceStopped, errors.New("UAC elevation failed: canceled by user"), nil, false)
			} else {
				// Explicit user click on "Start Service" in tray -> user accepts.
				setStatus(winlock.ServiceRunning)
				a.handleWindowsServiceEnableResult(autoTriggered, winlock.ServiceRunning, nil, nil, true)
			}
			uiDisp.do(func() {})
			uacDone <- autoTriggered
		}()
	}

	uiDisp.do(func() {
		a.startManagedAgentWithReplaceMode("force")
	})

	select {
	case auto := <-uacDone:
		if !auto {
			t.Fatal("first UAC should be autoTriggered=true")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for initial UAC recovery attempt")
	}

	// Repeated startup/resume/reconcile calls must NEVER loop UAC.
	uiDisp.do(func() {
		a.startManagedAgentWithReplaceMode("stale")
		a.showMainWindow()
		a.maybeAutoRecoverWindowsServiceOnResume()
	})
	a.reconcileWindowsServiceAgentAsync()
	time.Sleep(40 * time.Millisecond)
	uiDisp.do(func() {})

	if got := uacCalls.Load(); got != 1 {
		t.Fatalf("UAC looped after user declined: calls=%d, want 1", got)
	}
	if a.getWinServiceSyncErr() != "" {
		t.Fatalf("UAC decline must not pollute winServiceSyncErr, got %q", a.getWinServiceSyncErr())
	}

	// Host health must surface persistent degraded alert even with LocalTargetOnline=true.
	var tray *fakeTray
	uiDisp.do(func() {
		h := a.currentLocalHostHealth()
		if !h.Degraded || h.Offline || !h.Persistent || !h.BannerVisible || h.Reason != hostHealthWinServiceStoppedDegraded {
			t.Fatalf("unexpected health after UAC decline: %+v", h)
		}
		a.dismissLocalHostBanner()
		if hAfter := a.currentLocalHostHealth(); !hAfter.BannerVisible {
			t.Fatalf("degraded stopped-service banner must remain persistent and non-dismissible: %+v", hAfter)
		}
		if tip := a.trayHealthToolTip(); !strings.Contains(tip, "DeskPeerService 已停止") {
			t.Fatalf("expected tray tooltip to warn about stopped DeskPeerService, got %q", tip)
		}

		// Tray menu must persistently show the stopped warning AND a one-click "Start Service" item.
		tray = newFakeTray(tr("Start Service"))
		a.tray = tray
		a.configureTray(tray, "windows")
		menu := a.trayMenu()
		var sawWarning, sawStart bool
		for _, item := range menu.Items() {
			if item.Disabled && strings.Contains(item.Label, "DeskPeerService 已停止") {
				sawWarning = true
			}
			if !item.Disabled && item.Label == tr("Start Service") {
				sawStart = true
			}
		}
		if !sawWarning || !sawStart {
			t.Fatalf("tray menu missing stopped-service warning (%v) or Start Service action (%v)", sawWarning, sawStart)
		}
		tray.simulateWindowsRightClick()
	})

	// Clicking "Start Service" in the tray starts the service via explicit UAC and clears the alert.
	select {
	case auto := <-uacDone:
		if auto {
			t.Fatal("manual tray Start Service click must have autoTriggered=false")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("clicking Start Service in tray menu did not trigger elevated start")
	}

	uiDisp.do(func() {
		if a.winServiceStatus != winlock.ServiceRunning || a.currentLocalHostHealth().HasAlert() {
			t.Fatalf("expected service running & alert cleared after tray Start Service, status=%q health=%+v", a.winServiceStatus, a.currentLocalHostHealth())
		}
	})
}

func TestQuitDeskPeerThenRelaunchAutoRecoversStoppedWindowsService(t *testing.T) {
	stubWindowsRecoveryEnv(t)
	stubTestLocale(t, "zh")

	origStop := stopWindowsServiceFn
	origRunStop := runQuitServiceStopFn
	t.Cleanup(func() {
		stopWindowsServiceFn = origStop
		runQuitServiceStopFn = origRunStop
	})

	var statusMu sync.Mutex
	svcStatus := winlock.ServiceRunning
	getStatus := func() winlock.ServiceStatus {
		statusMu.Lock()
		defer statusMu.Unlock()
		return svcStatus
	}
	setStatus := func(st winlock.ServiceStatus) {
		statusMu.Lock()
		svcStatus = st
		statusMu.Unlock()
	}

	isWindowsServiceRunningFn = func(*app) bool { return getStatus() == winlock.ServiceRunning }
	isWindowsServiceProcessRunningFn = func(*app) bool { return getStatus() == winlock.ServiceRunning }
	queryWindowsServiceStatusFn = func(*app) winlock.ServiceStatus { return getStatus() }
	windowsServiceMatchesCurrentInstallFn = func(*app) bool { return true }
	runQuitServiceStopFn = func(a *app) { a.stopBackgroundServiceAndQuit() }
	stopWindowsServiceFn = func(*app) error {
		setStatus(winlock.ServiceStopped)
		return nil
	}

	// 1. User stops background service cleanly via "Quit DeskPeer".
	quitCalls := 0
	aQuit := &app{
		localPrefs:           defaultLocalUIPrefs(),
		quitAppFn:            func() { quitCalls++ },
		destroyHostOverlayFn: func() {},
	}
	aQuit.quitCompletely()
	if quitCalls != 1 {
		t.Fatalf("quitCalls = %d, want 1", quitCalls)
	}

	// 2. Next launch automatically attempts one-shot UAC start (no sticky opt-out).
	aNext := newTestWorkbenchApp(t, "zh-Hans")
	uiDisp := attachTestUIDispatcher(t, aNext)
	aNext.localPrefs = loadLocalPrefs()
	aNext.devicesLoaded = true
	aNext.signalOnline = true
	aNext.signalingPinged.Store(true)
	aNext.localAgent = localAgentState{Configured: true, Registered: true, DeviceID: "local-pc", Email: aNext.user.Email}
	aNext.devices = []client.Device{{ID: "local-pc", Name: "DESKTOP-P68O8P6", Platform: "windows", Role: "target", Online: true}}

	uacDone := make(chan bool, 2)
	var uacCalls atomic.Int32
	startWindowsServiceElevatedFn = func(a *app, autoTriggered bool) {
		n := uacCalls.Add(1)
		go func() {
			if n == 1 {
				// Simulate decline on relaunch -> must NOT loop UAC.
				a.handleWindowsServiceEnableResult(autoTriggered, winlock.ServiceStopped, errors.New("canceled"), nil, false)
			} else {
				setStatus(winlock.ServiceRunning)
				a.handleWindowsServiceEnableResult(autoTriggered, winlock.ServiceRunning, nil, nil, true)
			}
			uiDisp.do(func() {})
			uacDone <- autoTriggered
		}()
	}

	uiDisp.do(func() {
		aNext.startManagedAgentWithReplaceMode("force")
	})

	select {
	case auto := <-uacDone:
		if !auto {
			t.Fatal("expected relaunch after Quit DeskPeer to auto-trigger one-shot UAC start")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for auto-UAC recovery on relaunch")
	}

	uiDisp.do(func() {
		aNext.showMainWindow()
		aNext.maybeAutoRecoverWindowsServiceOnResume()
		if h := aNext.currentLocalHostHealth(); !h.Degraded || !h.BannerVisible || h.PrimaryActionLabel != "Start Service" {
			t.Fatalf("expected persistent degraded alert after decline, got %+v", h)
		}
	})
	if got := uacCalls.Load(); got != 1 {
		t.Fatalf("expected 1 auto-UAC prompt without loop, got %d", got)
	}
	// Manual Start Service button still recovers cleanly.
	uiDisp.do(func() { aNext.repairLocalHostPrimary() })
	select {
	case auto := <-uacDone:
		if auto {
			t.Fatal("manual Start Service click must have autoTriggered=false")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for manual Start Service completion")
	}
	uiDisp.do(func() {
		if h := aNext.currentLocalHostHealth(); h.HasAlert() {
			t.Fatalf("expected alert cleared once service is running, got %+v", h)
		}
	})
}

func TestNotInstalledWindowsServiceAutoInstallsOnceAndShowsPersistentDegradedAlertOnDecline(t *testing.T) {
	stubWindowsRecoveryEnv(t)
	stubTestLocale(t, "zh")

	var statusMu sync.Mutex
	svcStatus := winlock.ServiceNotInstalled
	getStatus := func() winlock.ServiceStatus {
		statusMu.Lock()
		defer statusMu.Unlock()
		return svcStatus
	}
	setStatus := func(st winlock.ServiceStatus) {
		statusMu.Lock()
		svcStatus = st
		statusMu.Unlock()
	}

	isWindowsServiceRunningFn = func(*app) bool { return getStatus() == winlock.ServiceRunning }
	isWindowsServiceProcessRunningFn = func(*app) bool { return getStatus() == winlock.ServiceRunning }
	queryWindowsServiceStatusFn = func(*app) winlock.ServiceStatus { return getStatus() }
	windowsServiceMatchesCurrentInstallFn = func(*app) bool { return getStatus() != winlock.ServiceNotInstalled }

	var locked atomic.Bool
	locked.Store(true)
	isWindowsSessionLockedFn = func() bool { return locked.Load() }

	a := newTestWorkbenchApp(t, "zh-Hans")
	uiDisp := attachTestUIDispatcher(t, a)
	a.localPrefs = defaultLocalUIPrefs()
	a.devicesLoaded = true
	a.signalOnline = true
	a.signalingPinged.Store(true)
	a.localAgent = localAgentState{Configured: true, Registered: true, DeviceID: "local-pc", Email: a.user.Email}
	a.devices = []client.Device{{ID: "local-pc", Name: "DESKTOP-P68O8P6", Platform: "windows", Role: "target", Online: true}}

	uacDone := make(chan bool, 2)
	var uacCalls atomic.Int32
	startWindowsServiceElevatedFn = func(a *app, autoTriggered bool) {
		n := uacCalls.Add(1)
		go func() {
			if n == 1 {
				a.handleWindowsServiceEnableResult(autoTriggered, winlock.ServiceNotInstalled, errors.New("canceled"), nil, false)
			} else {
				setStatus(winlock.ServiceRunning)
				a.handleWindowsServiceEnableResult(autoTriggered, winlock.ServiceRunning, nil, nil, true)
			}
			uiDisp.do(func() {})
			uacDone <- autoTriggered
		}()
	}

	// 1. Locked session defers auto-install UAC without consuming budget.
	uiDisp.do(func() { a.startManagedAgentWithReplaceMode("force") })
	time.Sleep(25 * time.Millisecond)
	if uacCalls.Load() != 0 || a.winServiceAutoRecoverAttempted.Load() {
		t.Fatalf("locked session must defer auto-install (calls=%d attempted=%v)", uacCalls.Load(), a.winServiceAutoRecoverAttempted.Load())
	}

	// 2. Unlock + showMainWindow triggers one-shot UAC install.
	locked.Store(false)
	uiDisp.do(func() { a.showMainWindow() })
	select {
	case auto := <-uacDone:
		if !auto {
			t.Fatal("expected unlock-resume auto-install to have autoTriggered=true")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for auto-install UAC on unlock")
	}

	// 3. Decline must not loop, and surfaces persistent degraded banner & tray item.
	uiDisp.do(func() {
		a.showMainWindow()
		a.maybeAutoRecoverWindowsServiceOnResume()
		h := a.currentLocalHostHealth()
		if !h.Degraded || h.Offline || !h.Persistent || !h.BannerVisible || h.Reason != hostHealthWinServiceNotInstalledDegraded {
			t.Fatalf("unexpected health after auto-install decline: %+v", h)
		}
		if h.PrimaryActionLabel != "Install & Start Service" {
			t.Fatalf("PrimaryActionLabel = %q, want Install & Start Service", h.PrimaryActionLabel)
		}
		if tip := a.trayHealthToolTip(); !strings.Contains(tip, "DeskPeerService 未安装") {
			t.Fatalf("expected tray tooltip to mention missing service, got %q", tip)
		}
		tray := newFakeTray(tr("Install & Start Service"))
		a.tray = tray
		a.configureTray(tray, "windows")
		menu := a.trayMenu()
		found := false
		for _, item := range menu.Items() {
			if !item.Disabled && item.Label == tr("Install & Start Service") {
				found = true
			}
		}
		if !found {
			t.Fatalf("tray menu missing one-click %q item", tr("Install & Start Service"))
		}
		tray.simulateWindowsRightClick()
	})

	select {
	case auto := <-uacDone:
		if auto {
			t.Fatal("manual tray Install & Start Service click must have autoTriggered=false")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for tray Install & Start Service")
	}
	if uacCalls.Load() != 2 {
		t.Fatalf("uacCalls = %d, want 2", uacCalls.Load())
	}
	uiDisp.do(func() {
		if h := a.currentLocalHostHealth(); h.HasAlert() {
			t.Fatalf("expected alert cleared after install, got %+v", h)
		}
	})
}

func TestAlreadyRunningWindowsServiceNeverPromptsUAC(t *testing.T) {
	stubWindowsRecoveryEnv(t)

	isWindowsServiceRunningFn = func(*app) bool { return true }
	isWindowsServiceProcessRunningFn = func(*app) bool { return true }
	queryWindowsServiceStatusFn = func(*app) winlock.ServiceStatus { return winlock.ServiceRunning }
	windowsServiceMatchesCurrentInstallFn = func(*app) bool { return true }

	var uacCalls atomic.Int32
	startWindowsServiceElevatedFn = func(*app, bool) { uacCalls.Add(1) }

	a := newTestWorkbenchApp(t, "zh-Hans")
	uiDisp := attachTestUIDispatcher(t, a)
	a.localPrefs = defaultLocalUIPrefs()

	uiDisp.do(func() {
		a.startManagedAgentWithReplaceMode("force")
	})
	time.Sleep(30 * time.Millisecond)

	if got := uacCalls.Load(); got != 0 {
		t.Fatalf("running DeskPeerService must never trigger UAC, got %d calls", got)
	}
	uiDisp.do(func() {
		if a.winServiceStatus != winlock.ServiceRunning {
			t.Fatalf("winServiceStatus = %q, want running", a.winServiceStatus)
		}
	})
}

func TestSCMTransientRestartDuringUpdateConfirmationSkipsSpuriousUAC(t *testing.T) {
	stubWindowsRecoveryEnv(t)

	windowsServiceStoppedConfirmDelay = 120 * time.Millisecond
	windowsServiceStoppedPollInterval = 15 * time.Millisecond

	var polls atomic.Int32
	isWindowsServiceRunningFn = func(*app) bool { return polls.Load() >= 3 }
	isWindowsServiceProcessRunningFn = func(*app) bool { return polls.Load() >= 3 }
	queryWindowsServiceStatusFn = func(*app) winlock.ServiceStatus {
		n := polls.Add(1)
		switch {
		case n == 1:
			return winlock.ServiceStopped // brief 1s SCM recovery gap after update
		case n == 2:
			return winlock.ServiceStarting // SCM starting new binary
		default:
			return winlock.ServiceRunning
		}
	}
	windowsServiceMatchesCurrentInstallFn = func(*app) bool { return true }

	var uacCalls atomic.Int32
	startWindowsServiceElevatedFn = func(*app, bool) { uacCalls.Add(1) }

	a := newTestWorkbenchApp(t, "zh-Hans")
	uiDisp := attachTestUIDispatcher(t, a)
	a.localPrefs = defaultLocalUIPrefs()

	uiDisp.do(func() {
		a.startManagedAgentWithReplaceMode("force")
	})

	deadline := time.Now().Add(2 * time.Second)
	var gotStatus winlock.ServiceStatus
	for time.Now().Before(deadline) {
		uiDisp.do(func() { gotStatus = a.winServiceStatus })
		if gotStatus == winlock.ServiceRunning {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if gotStatus != winlock.ServiceRunning {
		t.Fatalf("expected confirmation poll to observe ServiceRunning, got %q", gotStatus)
	}
	if got := uacCalls.Load(); got != 0 {
		t.Fatalf("transient SCM self-restart must NOT pop UAC, got %d calls", got)
	}
}

func TestLockedSessionDefersAutoUACUntilUnlockResume(t *testing.T) {
	stubWindowsRecoveryEnv(t)

	var locked atomic.Bool
	locked.Store(true)
	isWindowsSessionLockedFn = func() bool { return locked.Load() }
	isWindowsServiceRunningFn = func(*app) bool { return false }
	isWindowsServiceProcessRunningFn = func(*app) bool { return false }
	queryWindowsServiceStatusFn = func(*app) winlock.ServiceStatus { return winlock.ServiceStopped }
	windowsServiceMatchesCurrentInstallFn = func(*app) bool { return true }

	a := newTestWorkbenchApp(t, "zh-Hans")
	uiDisp := attachTestUIDispatcher(t, a)
	a.localPrefs = defaultLocalUIPrefs()

	uacDone := make(chan struct{}, 2)
	var uacCalls atomic.Int32
	startWindowsServiceElevatedFn = func(a *app, autoTriggered bool) {
		uacCalls.Add(1)
		go func() {
			a.handleWindowsServiceEnableResult(autoTriggered, winlock.ServiceRunning, nil, nil, true)
			uiDisp.do(func() {})
			uacDone <- struct{}{}
		}()
	}

	uiDisp.do(func() {
		a.startManagedAgentWithReplaceMode("force")
	})
	time.Sleep(30 * time.Millisecond)
	if got := uacCalls.Load(); got != 0 {
		t.Fatalf("locked Windows session must defer auto-UAC instead of stalling, got %d calls", got)
	}
	if a.winServiceAutoRecoverAttempted.Load() {
		t.Fatal("locked session deferral must NOT consume the one-shot auto-recovery budget")
	}

	// Once user unlocks desktop and shows DeskPeer, one-shot recovery fires cleanly.
	locked.Store(false)
	uiDisp.do(func() {
		a.showMainWindow()
	})
	select {
	case <-uacDone:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for unlock-resume UAC recovery")
	}
	if got := uacCalls.Load(); got != 1 {
		t.Fatalf("expected unlock + showMainWindow to trigger 1 UAC recovery call, got %d", got)
	}
	uiDisp.do(func() {
		a.showMainWindow()
	})
	if got := uacCalls.Load(); got != 1 {
		t.Fatalf("subsequent showMainWindow must not repeat UAC, got %d", got)
	}
}

func TestDevBuildNeverAutoStartsUnrelatedStoppedProductionService(t *testing.T) {
	stubWindowsRecoveryEnv(t)

	isWindowsServiceRunningFn = func(*app) bool { return false }
	isWindowsServiceProcessRunningFn = func(*app) bool { return false }
	queryWindowsServiceStatusFn = func(*app) winlock.ServiceStatus { return winlock.ServiceStopped }
	windowsServiceMatchesCurrentInstallFn = func(*app) bool { return false }

	var uacCalls atomic.Int32
	startWindowsServiceElevatedFn = func(*app, bool) { uacCalls.Add(1) }

	a := newTestWorkbenchApp(t, "zh-Hans")
	// Override after newTestWorkbenchApp (which forces appIsDev=false).
	appIsDev = func() bool { return true }
	uiDisp := attachTestUIDispatcher(t, a)
	a.localPrefs = defaultLocalUIPrefs()
	a.devicesLoaded = true
	a.signalOnline = true
	a.signalingPinged.Store(true)
	a.localAgent = localAgentState{Configured: true, Registered: true, DeviceID: "local-pc", Email: a.user.Email}
	a.devices = []client.Device{{ID: "local-pc", Name: "DESKTOP-P68O8P6", Platform: "windows", Role: "target", Online: true}}

	uiDisp.do(func() {
		a.startManagedAgentWithReplaceMode("force")
	})
	time.Sleep(30 * time.Millisecond)

	if got := uacCalls.Load(); got != 0 {
		t.Fatalf("dev build must NEVER auto-start unrelated production DeskPeerService (calls=%d)", got)
	}
	uiDisp.do(func() {
		if h := a.currentLocalHostHealth(); h.HasAlert() {
			t.Fatalf("dev build with mismatched production service should not show degraded banner, got %+v", h)
		}
	})
}

func TestDegradedWindowsServicePersistentBannerAndSettingsStartButtonIn12TN4AndMinimal(t *testing.T) {
	stubWindowsRecoveryEnv(t)
	stubTestLocale(t, "zh")

	origSettingsOS := currentSettingsOS
	currentSettingsOS = func() string { return "windows" }
	t.Cleanup(func() { currentSettingsOS = origSettingsOS })

	isWindowsServiceRunningFn = func(*app) bool { return false }
	isWindowsServiceProcessRunningFn = func(*app) bool { return false }
	queryWindowsServiceStatusFn = func(*app) winlock.ServiceStatus { return winlock.ServiceStopped }
	windowsServiceMatchesCurrentInstallFn = func(*app) bool { return true }

	for _, preset := range []string{PresetID12T, PresetIDN4, PresetIDMinimal} {
		t.Run(preset, func(t *testing.T) {
			var startClicks atomic.Int32
			startWindowsServiceElevatedFn = func(_ *app, autoTriggered bool) {
				if autoTriggered {
					t.Errorf("%s banner Start Service click must have autoTriggered=false", preset)
				}
				startClicks.Add(1)
			}

			a := newTestWorkbenchApp(t, "zh-Hans")
			uiDisp := attachTestUIDispatcher(t, a)
			a.accountPrefs.ThemePreset = preset
			a.activeNav = navFleet
			a.devicesLoaded = true
			a.signalOnline = true
			a.signalingPinged.Store(true)
			a.winServiceStatus = winlock.ServiceStopped
			a.winServiceMatchesInstall = true
			a.localAgent = localAgentState{Configured: true, Registered: true, DeviceID: "local-pc", Email: a.user.Email}
			a.devices = []client.Device{
				{ID: "local-pc", Name: "DESKTOP-P68O8P6", Platform: "windows", Role: "target", Online: true},
				{ID: "remote-1", Name: "MacBook-Pro", Platform: "darwin", Role: "target", Online: true},
			}

			render := func(c *ui.Context) {
				uiDisp.do(func() {
					a.view(c)
				})
			}
			tt := ui.NewTester(render, 1280, 800)
			// Persistent banner must NOT expose a Dismiss button.
			if err := tt.Click(tr("Dismiss")); err == nil {
				t.Fatalf("%s persistent stopped-service banner must NOT have a Dismiss button", preset)
			}
			// One-click "Start Service" button in banner must work directly.
			if err := tt.Click(tr("Start Service")); err != nil {
				t.Fatalf("%s expected Start Service button on persistent degraded banner: %v", preset, err)
			}
			if got := startClicks.Load(); got != 1 {
				t.Fatalf("%s clicking Start Service in banner triggered %d calls, want 1", preset, got)
			}
			// Troubleshoot guide modal opens and closes cleanly.
			if err := tt.Click(tr("Troubleshoot")); err != nil {
				t.Fatalf("%s expected Troubleshoot button on degraded banner: %v", preset, err)
			}
			var guideOpen bool
			uiDisp.do(func() { guideOpen = a.hostHealthGuideOpen })
			if !guideOpen {
				t.Fatalf("%s clicking Troubleshoot should open host health guide", preset)
			}
			if err := tt.Click(tr("Close")); err != nil {
				t.Fatalf("%s expected Close button in guide modal: %v", preset, err)
			}
		})
	}

	// Verify N4 Settings security/host panel also offers "Start Service" when installed & stopped.
	var settingsStartClicks atomic.Int32
	startWindowsServiceElevatedFn = func(_ *app, autoTriggered bool) {
		if autoTriggered {
			t.Errorf("N4 Settings Start Service click must have autoTriggered=false")
		}
		settingsStartClicks.Add(1)
	}
	aN4 := newTestWorkbenchApp(t, "zh-Hans")
	uiDisp := attachTestUIDispatcher(t, aN4)
	aN4.accountPrefs.ThemePreset = PresetIDN4
	aN4.activeNav = navSettings
	aN4.settingsCategory = settingsCatSecurity
	aN4.winServiceStatus = winlock.ServiceStopped
	aN4.winServiceMatchesInstall = true
	aN4.devicesLoaded = true
	aN4.signalOnline = true
	aN4.signalingPinged.Store(true)
	aN4.localAgent = localAgentState{Configured: true, Registered: true, DeviceID: "local-pc", Email: aN4.user.Email}
	aN4.devices = []client.Device{{ID: "local-pc", Name: "DESKTOP-P68O8P6", Platform: "windows", Role: "target", Online: true}}

	ttN4 := ui.NewTester(func(c *ui.Context) {
		uiDisp.do(func() {
			aN4.view(c)
		})
	}, 1280, 1400)
	if !ttN4.HasText(tr("Installed · Stopped")) {
		t.Fatalf("N4 Settings missing 'Installed · Stopped' pill")
	}
	if err := ttN4.Click(tr("Start Service")); err != nil {
		t.Fatalf("N4 Settings must offer Start Service when DeskPeerService is installed & stopped: %v", err)
	}
	if got := settingsStartClicks.Load(); got != 1 {
		t.Fatalf("clicking Start Service in N4 Settings triggered %d calls, want 1", got)
	}
}

func TestResumeAutoRecoverRespectsBiometricLockAndRefreshesSCM(t *testing.T) {
	stubWindowsRecoveryEnv(t)

	var statusMu sync.Mutex
	svcStatus := winlock.ServiceRunning
	queryWindowsServiceStatusFn = func(*app) winlock.ServiceStatus {
		statusMu.Lock()
		defer statusMu.Unlock()
		return svcStatus
	}
	windowsServiceMatchesCurrentInstallFn = func(*app) bool { return true }

	a := newTestWorkbenchApp(t, "en")
	uiDisp := attachTestUIDispatcher(t, a)
	a.winServiceStatus = winlock.ServiceStopped
	a.winServiceMatchesInstall = true

	var uacCalls atomic.Int32
	startWindowsServiceElevatedFn = func(*app, bool) {
		uacCalls.Add(1)
	}

	// 1. Biometric lock blocks resume UAC even when cached status is Stopped.
	uiDisp.do(func() {
		a.biometricLocked = true
		a.maybeAutoRecoverWindowsServiceOnResume()
		if uacCalls.Load() != 0 {
			t.Fatalf("biometric-locked app must not trigger UAC, got %d", uacCalls.Load())
		}
	})

	// 2. Live SCM refresh showing ServiceRunning avoids spurious UAC and updates cached status.
	uiDisp.do(func() {
		a.biometricLocked = false
		a.maybeAutoRecoverWindowsServiceOnResume()
		if uacCalls.Load() != 0 {
			t.Fatalf("live ServiceRunning must not trigger UAC, got %d", uacCalls.Load())
		}
		if a.winServiceStatus != winlock.ServiceRunning {
			t.Fatalf("expected cached winServiceStatus updated to running, got %q", a.winServiceStatus)
		}
	})

	// 3. When live SCM is still Stopped after unlocking, resume triggers one-shot UAC.
	statusMu.Lock()
	svcStatus = winlock.ServiceStopped
	statusMu.Unlock()
	uiDisp.do(func() {
		a.maybeAutoRecoverWindowsServiceOnResume()
		if uacCalls.Load() != 1 {
			t.Fatalf("expected 1 UAC trigger for live stopped service, got %d", uacCalls.Load())
		}
	})
}

func TestHandleWindowsServiceEnableResultPreservesInstallMismatchOnFailure(t *testing.T) {
	stubWindowsRecoveryEnv(t)
	windowsServiceMatchesCurrentInstallFn = func(*app) bool { return false }

	a := newTestWorkbenchApp(t, "en")
	uiDisp := attachTestUIDispatcher(t, a)
	a.guestMode = true // prevent real agent spawn on fallback
	a.winServiceMatchesInstall = false
	a.winServiceBusy = true

	a.handleWindowsServiceEnableResult(true, winlock.ServiceStopped, errors.New("canceled"), nil, false)
	uiDisp.do(func() {
		if a.winServiceMatchesInstall {
			t.Fatal("failed install must not mark unrelated stopped service as matching current install")
		}
		if a.winServiceBusy {
			t.Fatal("expected winServiceBusy cleared")
		}
	})
}

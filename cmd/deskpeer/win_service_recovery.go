package main

import (
	"log"
	"runtime"
	"time"

	"syngnat.top/deskpeer/internal/winlock"
)

var (
	hostGOOSFn                            = func() string { return runtime.GOOS }
	queryWindowsServiceStatusFn           = func(_ *app) winlock.ServiceStatus { return winlock.QueryServiceStatus() }
	windowsServiceMatchesCurrentInstallFn = func(a *app) bool { return a.windowsServiceMatchesCurrentInstall() }
	isWindowsSessionLockedFn              = func() bool { return winlock.IsSessionLocked() }
	hasWindowsServiceExecutableFn         = func() bool { _, err := windowsServiceExecutable(); return err == nil }
	startWindowsServiceElevatedFn         func(a *app, autoTriggered bool)
	windowsServiceStoppedConfirmDelay     = 3 * time.Second
	windowsServiceStoppedPollInterval     = 250 * time.Millisecond
)

func callStartWindowsServiceElevated(a *app, autoTriggered bool) {
	if startWindowsServiceElevatedFn != nil {
		startWindowsServiceElevatedFn(a, autoTriggered)
		return
	}
	a.enableWindowsServiceWithMode(autoTriggered)
}

type trayToolTipSetter interface {
	SetToolTip(string)
}

func (a *app) trayHealthToolTip() string {
	if a == nil {
		return "DeskPeer"
	}
	h := a.currentLocalHostHealth()
	if h.Reason == hostHealthWinServiceStoppedDegraded || h.Reason == hostHealthWinServiceNotInstalledDegraded {
		return "DeskPeer — " + tr(h.Title)
	}
	if h.Offline {
		return "DeskPeer — " + tr("Host offline")
	}
	return "DeskPeer"
}

func (a *app) syncTrayHealthToolTip() {
	if a == nil || a.tray == nil {
		return
	}
	if setter, ok := a.tray.(trayToolTipSetter); ok {
		setter.SetToolTip(a.trayHealthToolTip())
	}
}

func (a *app) winServiceAutoRecoverInput(status winlock.ServiceStatus, matchesInstall bool) winServiceAutoRecoverInput {
	return winServiceAutoRecoverInput{
		GOOS:                   hostGOOSFn(),
		Quitting:               a.quitting.Load(),
		GuestMode:              a.guestMode,
		HostSessionActive:      a.hostSessionActive,
		SessionLocked:          isWindowsSessionLockedFn(),
		BiometricLocked:        a.biometricLocked,
		IsDev:                  appIsDev(),
		ServiceStatus:          status,
		ServiceMatchesInstall:  matchesInstall,
		ServiceExeAvailable:    hasWindowsServiceExecutableFn(),
		AlreadyAttemptedLaunch: a.winServiceAutoRecoverAttempted.Load(),
		ServiceBusy:            a.winServiceBusy,
	}
}

// confirmAndAutoRecoverWindowsService handles missing, Stopped, or StartPending
// DeskPeerService during startup, session restore, or post-update relaunch.
// Missing services trigger an immediate one-shot UAC install/start (when not
// running a dev build and deskpeer-service.exe is available); Stopped/Starting
// services wait briefly so a normal SCM self-restart (1s/2s/5s recovery action
// after an in-app update) finishes without a spurious UAC prompt, then attempt
// one UAC-elevated start if still Stopped. Returns true when a confirmation or
// recovery flow now owns the startup handoff.
func (a *app) confirmAndAutoRecoverWindowsService(initialStatus winlock.ServiceStatus, initialMatches bool) bool {
	if a == nil || hostGOOSFn() != "windows" || a.quitting.Load() || a.guestMode {
		return false
	}
	if a.winServiceBusy {
		return true
	}
	if initialStatus == winlock.ServiceNotInstalled {
		if !shouldAutoRecoverWindowsService(a.winServiceAutoRecoverInput(initialStatus, false)) {
			return false
		}
		if a.winServiceAutoRecoverAttempted.CompareAndSwap(false, true) {
			log.Printf("DeskPeerService is not installed; requesting one-shot UAC install and start")
			callStartWindowsServiceElevated(a, true)
			return true
		}
		return false
	}
	if initialStatus != winlock.ServiceStopped && initialStatus != winlock.ServiceStarting {
		return false
	}
	if !initialMatches {
		return false
	}
	if initialStatus == winlock.ServiceStopped && !shouldAutoRecoverWindowsService(a.winServiceAutoRecoverInput(initialStatus, initialMatches)) {
		return false
	}
	if !a.winServiceRecoverPending.CompareAndSwap(false, true) {
		return true
	}

	confirmDelay := windowsServiceStoppedConfirmDelay
	pollInterval := windowsServiceStoppedPollInterval
	if pollInterval <= 0 {
		pollInterval = 250 * time.Millisecond
	}

	go func() {
		status := initialStatus
		matched := initialMatches
		if confirmDelay > 0 {
			deadline := time.Now().Add(confirmDelay)
			extended := false
			for time.Now().Before(deadline) {
				if a.quitting.Load() {
					a.winServiceRecoverPending.Store(false)
					return
				}
				sleepFor := pollInterval
				if rem := time.Until(deadline); rem < sleepFor {
					sleepFor = rem
				}
				if sleepFor > 0 {
					time.Sleep(sleepFor)
				}
				status = queryWindowsServiceStatusFn(a)
				if status == winlock.ServiceRunning || status == winlock.ServiceNotInstalled {
					break
				}
				if status == winlock.ServiceStarting && !extended {
					extended = true
					if extra := time.Now().Add(2 * time.Second); extra.After(deadline) {
						deadline = extra
					}
				}
			}
		} else {
			status = queryWindowsServiceStatusFn(a)
		}
		if a.quitting.Load() {
			a.winServiceRecoverPending.Store(false)
			return
		}
		matched = false
		if status == winlock.ServiceRunning || status == winlock.ServiceStopped || status == winlock.ServiceStarting {
			matched = windowsServiceMatchesCurrentInstallFn(a)
		}
		a.winServiceRecoverPending.Store(false)

		a.update(func() {
			if a.quitting.Load() || a.guestMode {
				return
			}
			a.winServiceStatus = status
			a.winServiceMatchesInstall = matched
			if status == winlock.ServiceRunning {
				a.syncTrayHealthToolTip()
				a.startManagedAgentWithReplaceMode("stale")
				return
			}
			a.syncTrayHealthToolTip()
			if shouldAutoRecoverWindowsService(a.winServiceAutoRecoverInput(status, matched)) {
				if a.winServiceAutoRecoverAttempted.CompareAndSwap(false, true) {
					log.Printf("DeskPeerService is %s; requesting one-shot UAC start", status)
					callStartWindowsServiceElevated(a, true)
					return
				}
			}
			a.startManagedAgentWithReplaceMode("stale")
		})
	}()
	return true
}

// maybeAutoRecoverWindowsServiceOnResume retries the one-shot missing/stopped
// service recovery if startup originally occurred while the Windows session was
// locked (so no UAC prompt could be answered) and the user has now unlocked
// their desktop (and DeskPeer's Windows Hello gate, if enabled). It always
// refreshes the live SCM status first so a service that recovered externally
// never triggers a spurious UAC prompt.
func (a *app) maybeAutoRecoverWindowsServiceOnResume() {
	if a == nil || a.winServiceRecoverPending.Load() || a.winServiceAutoRecoverAttempted.Load() || a.winServiceBusy {
		return
	}
	if hostGOOSFn() != "windows" || a.quitting.Load() || a.guestMode || a.hostSessionActive || a.biometricLocked || isWindowsSessionLockedFn() {
		return
	}
	status := queryWindowsServiceStatusFn(a)
	matched := false
	if status == winlock.ServiceRunning || status == winlock.ServiceStopped || status == winlock.ServiceStarting {
		matched = windowsServiceMatchesCurrentInstallFn(a)
	}
	a.winServiceStatus = status
	a.winServiceMatchesInstall = matched
	a.syncTrayHealthToolTip()
	if !shouldAutoRecoverWindowsService(a.winServiceAutoRecoverInput(status, matched)) {
		return
	}
	if !a.winServiceAutoRecoverAttempted.CompareAndSwap(false, true) {
		return
	}
	log.Printf("DeskPeerService remained %s after desktop unlock; requesting one-shot UAC start", status)
	callStartWindowsServiceElevated(a, true)
}

func (a *app) handleWindowsServiceEnableResult(autoTriggered bool, status winlock.ServiceStatus, installErr, postSyncErr error, credOK bool) {
	if a == nil {
		return
	}
	matched := false
	if installErr == nil {
		matched = status == winlock.ServiceRunning || status == winlock.ServiceStopped || status == winlock.ServiceStarting
	} else if status == winlock.ServiceRunning || status == winlock.ServiceStopped || status == winlock.ServiceStarting {
		matched = windowsServiceMatchesCurrentInstallFn(a)
	}
	if installErr != nil {
		// Never pollute winServiceSyncErr with UAC cancellation or install
		// failure; doing so would misclassify a stopped service as a credential
		// sync error while user-mode fallback is connecting.
		a.setWinServiceSyncErr(nil)
	} else if postSyncErr != nil {
		a.setWinServiceSyncErr(postSyncErr)
	} else {
		a.setWinServiceSyncErr(nil)
	}
	a.update(func() {
		a.winServiceBusy = false
		a.winServiceStatus = status
		a.winServiceMatchesInstall = matched
		a.unlockCredConfigured = credOK
		if installErr == nil && postSyncErr == nil {
			if status == winlock.ServiceRunning && a.hasRunningUserManagedAgent() {
				a.stopUserManagedAgentForServiceDefer()
			}
			a.syncTrayHealthToolTip()
			a.showToast(tr("DeskPeer System Service enabled (lock screen & UAC supported)"), badgeSuccess)
			if status == winlock.ServiceRunning && a.user.ID != "" {
				a.reconcileWindowsServiceAgentAsync()
			}
			return
		}
		a.syncTrayHealthToolTip()
		if installErr != nil {
			if autoTriggered {
				a.showToast(tr("DeskPeerService was not started. Lock screen and UAC remote control are unavailable until the service is started."), badgeAccent)
			} else {
				a.showToast(readableError(installErr), badgeDanger)
			}
		} else if postSyncErr != nil {
			a.showToast(readableError(postSyncErr), badgeDanger)
		}
		a.startManagedAgent()
	})
}

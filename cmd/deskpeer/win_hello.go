package main

import (
	"context"
	"time"

	"syngnat.top/deskpeer/internal/winhello"
)

var (
	winHelloCheckStatus = winhello.CheckStatus
	winHelloVerify      = winhello.Verify
)

func (a *app) shouldRequireBiometricOnRestore() bool {
	return a != nil && a.localPrefs.BiometricUnlock && currentSettingsOS() == "windows"
}

func (a *app) mainWindowHWND() uintptr {
	if a == nil || a.win == nil {
		return 0
	}
	return a.win.NativeHandle()
}

func (a *app) refreshBiometricStatusAsync() {
	if a == nil || currentSettingsOS() != "windows" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		st := winHelloCheckStatus(ctx)
		a.update(func() {
			a.biometricStatus = st
			a.biometricStatusLoaded = true
		})
	}()
}

func (a *app) biometricStatusSummary() (string, bool) {
	if a == nil {
		return "Unavailable", false
	}
	st := a.biometricStatus
	if st.IsAvailable() {
		if a.localPrefs.BiometricUnlock {
			return "Enabled", true
		}
		if st.HasFace {
			return "Ready (Face)", true
		}
		return "Available", true
	}
	switch st.Availability {
	case winhello.AvailabilityNotConfiguredForUser:
		return "Not configured", false
	case winhello.AvailabilityDisabledByPolicy:
		return "Disabled by policy", false
	case winhello.AvailabilityDeviceBusy:
		return "Device busy", false
	case winhello.AvailabilityDeviceNotPresent:
		return "Unavailable", false
	default:
		return "Unavailable", false
	}
}

func biometricUnavailableToast(st winhello.Status) string {
	switch st.Availability {
	case winhello.AvailabilityNotConfiguredForUser:
		return tr("Set up Windows Hello (Face, Fingerprint, or PIN) in Windows Settings first.")
	case winhello.AvailabilityDisabledByPolicy:
		return tr("Windows Hello is disabled by system policy.")
	case winhello.AvailabilityDeviceBusy:
		return tr("Windows Hello device is busy. Please try again.")
	default:
		return tr("Windows Hello is not available on this device.")
	}
}

func biometricVerifyErrorMessage(res winhello.VerificationResult, err error) string {
	switch res {
	case winhello.ResultCanceled:
		return tr("Windows Hello verification was canceled.")
	case winhello.ResultRetriesExhausted:
		return tr("Too many failed attempts. Please try again or sign in with your password.")
	case winhello.ResultNotConfiguredForUser:
		return tr("Windows Hello is not configured for this Windows account.")
	case winhello.ResultDisabledByPolicy:
		return tr("Windows Hello is disabled by system policy.")
	case winhello.ResultDeviceBusy:
		return tr("Windows Hello device is busy. Please try again.")
	case winhello.ResultDeviceNotPresent, winhello.ResultUnsupported:
		return tr("Windows Hello is not available on this device.")
	default:
		if err != nil {
			return tr("Windows Hello verification failed: ") + readableError(err)
		}
		return tr("Windows Hello verification failed. Please try again.")
	}
}

func (a *app) setBiometricUnlockEnabled(enable bool) {
	if a == nil || a.biometricBusy || currentSettingsOS() != "windows" {
		return
	}
	a.biometricBusy = true
	hwnd := a.mainWindowHWND()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()

		st := winHelloCheckStatus(ctx)
		if enable {
			if !st.IsAvailable() {
				a.update(func() {
					a.biometricBusy = false
					a.biometricStatus = st
					a.biometricStatusLoaded = true
				})
				a.showToast(biometricUnavailableToast(st), badgeAccent)
				return
			}
			res, err := winHelloVerify(ctx, hwnd, tr("Verify with Windows Hello to enable face unlock for DeskPeer"))
			if err != nil || res != winhello.ResultVerified {
				a.update(func() {
					a.biometricBusy = false
					a.biometricStatus = st
					a.biometricStatusLoaded = true
				})
				a.showToast(biometricVerifyErrorMessage(res, err), badgeAccent)
				return
			}
			a.update(func() {
				a.biometricBusy = false
				a.biometricStatus = st
				a.biometricStatusLoaded = true
				next := a.localPrefs
				next.BiometricUnlock = true
				if saveErr := saveLocalPrefs(next); saveErr != nil {
					a.showToast(readableError(saveErr), badgeDanger)
					return
				}
				a.localPrefs = next
				a.showToast(tr("Windows Hello unlock enabled"), badgeSuccess)
			})
			return
		}

		// When disabling, require Windows Hello confirmation if available;
		// allow direct disable when unavailable to avoid locking the user out.
		if st.IsAvailable() {
			res, err := winHelloVerify(ctx, hwnd, tr("Verify with Windows Hello to disable face unlock for DeskPeer"))
			if err != nil || res != winhello.ResultVerified {
				a.update(func() {
					a.biometricBusy = false
					a.biometricStatus = st
					a.biometricStatusLoaded = true
				})
				a.showToast(biometricVerifyErrorMessage(res, err), badgeAccent)
				return
			}
		}
		a.update(func() {
			a.biometricBusy = false
			a.biometricStatus = st
			a.biometricStatusLoaded = true
			next := a.localPrefs
			next.BiometricUnlock = false
			if saveErr := saveLocalPrefs(next); saveErr != nil {
				a.showToast(readableError(saveErr), badgeDanger)
				return
			}
			a.localPrefs = next
			a.biometricLocked = false
			a.biometricUnlockErr = ""
			a.showToast(tr("Windows Hello unlock disabled"), badgeNeutral)
		})
	}()
}

func (a *app) lockAppWithBiometric() {
	if a == nil || a.user.ID == "" {
		return
	}
	a.biometricLocked = true
	a.biometricLockedEmail = a.user.Email
	a.biometricUnlockErr = ""
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *app) promptBiometricUnlock() {
	if a == nil || !a.biometricLocked || a.biometricBusy {
		return
	}
	a.biometricBusy = true
	a.biometricUnlockErr = ""
	if a.win != nil {
		a.win.Invalidate()
	}
	hwnd := a.mainWindowHWND()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		res, err := winHelloVerify(ctx, hwnd, tr("Verify with Windows Hello to unlock DeskPeer"))
		if err != nil || res != winhello.ResultVerified {
			a.update(func() {
				a.biometricBusy = false
				a.biometricLocked = true
				a.biometricUnlockErr = biometricVerifyErrorMessage(res, err)
			})
			return
		}
		a.update(func() {
			a.biometricBusy = false
			a.biometricLocked = false
			a.biometricUnlockErr = ""
			if a.biometricPendingSess != nil {
				cp := *a.biometricPendingSess
				a.biometricPendingSess = nil
				a.finishRestoreSavedSession(cp)
				return
			}
			a.maybeAutoRecoverWindowsServiceOnResume()
		})
	}()
}

func (a *app) unlockBiometricWithPasswordFallback() {
	if a == nil {
		return
	}
	if a.user.ID != "" {
		a.signOut()
		return
	}
	a.biometricPendingSess = nil
	a.biometricLocked = false
	a.biometricUnlockErr = ""
	a.biometricLockedEmail = ""
	a.biometricBusy = false
	a.clearSession()
	a.authMode = authModeSignIn
	a.status = "Not signed in"
	a.startManagedAgent()
}

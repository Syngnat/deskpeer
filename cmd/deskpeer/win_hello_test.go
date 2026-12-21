package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/sessionstore"
	"syngnat.top/deskpeer/internal/winhello"
)

func setupWinHelloTestEnv(t *testing.T, osName string) {
	t.Helper()
	setupSettingsTestLocale(t, "en")
	origOS := currentSettingsOS
	origCheck := winHelloCheckStatus
	origVerify := winHelloVerify
	t.Cleanup(func() {
		currentSettingsOS = origOS
		winHelloCheckStatus = origCheck
		winHelloVerify = origVerify
	})
	currentSettingsOS = func() string { return osName }
	dir := t.TempDir()
	t.Setenv("DESKPEER_UI_PREFS_PATH", filepath.Join(dir, "ui-prefs.json"))
	t.Setenv("DESKPEER_HOST_POLICY_PATH", filepath.Join(dir, "host-policy.json"))
	t.Setenv("DESKPEER_SESSION_PATH", filepath.Join(dir, "session.json"))
}

func waitCondition(t *testing.T, d *testUIDispatcher, msg string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		ok := false
		d.do(func() {
			ok = cond()
		})
		if ok {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", msg)
}

func TestBiometricUnlockToggleRequiresVerificationAndPersists(t *testing.T) {
	setupWinHelloTestEnv(t, "windows")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	a := newSettingsTestApp(appearanceDark)
	a.client = client.New(srv.URL)
	a.autostartLoaded = true
	a.localPrefs = defaultLocalUIPrefs()
	uiDisp := attachTestUIDispatcher(t, a)

	// 1. Unavailable Windows Hello rejects toggle ON with toast.
	winHelloCheckStatus = func(context.Context) winhello.Status {
		return winhello.Status{Supported: true, Availability: winhello.AvailabilityNotConfiguredForUser}
	}
	var verifyCalls atomic.Int32
	winHelloVerify = func(context.Context, uintptr, string) (winhello.VerificationResult, error) {
		verifyCalls.Add(1)
		return winhello.ResultVerified, nil
	}
	uiDisp.do(func() { a.setBiometricUnlockEnabled(true) })
	waitCondition(t, uiDisp, "unavailable toast", func() bool {
		return !a.biometricBusy && strings.Contains(a.toastText, "Windows Hello")
	})
	uiDisp.do(func() {
		if a.localPrefs.BiometricUnlock || verifyCalls.Load() != 0 {
			t.Fatalf("unavailable enable: enabled=%v verifyCalls=%d toast=%q", a.localPrefs.BiometricUnlock, verifyCalls.Load(), a.toastText)
		}
	})

	// 2. Available + canceled keeps toggle OFF.
	winHelloCheckStatus = func(context.Context) winhello.Status {
		return winhello.Status{Supported: true, Availability: winhello.AvailabilityAvailable, HasFace: true}
	}
	winHelloVerify = func(context.Context, uintptr, string) (winhello.VerificationResult, error) {
		return winhello.ResultCanceled, winhello.ErrCanceled
	}
	uiDisp.do(func() { a.setBiometricUnlockEnabled(true) })
	waitCondition(t, uiDisp, "canceled enable", func() bool { return !a.biometricBusy })
	uiDisp.do(func() {
		if a.localPrefs.BiometricUnlock {
			t.Fatal("canceled verification must keep BiometricUnlock=false")
		}
	})

	// 3. Available + verified persists BiometricUnlock=true.
	winHelloVerify = func(context.Context, uintptr, string) (winhello.VerificationResult, error) {
		return winhello.ResultVerified, nil
	}
	uiDisp.do(func() { a.setBiometricUnlockEnabled(true) })
	waitCondition(t, uiDisp, "verified enable", func() bool {
		return !a.biometricBusy && a.localPrefs.BiometricUnlock
	})
	if !loadLocalPrefs().BiometricUnlock {
		t.Fatal("expected BiometricUnlock=true persisted on disk")
	}

	// 4. Disabling while available requires verification (canceled keeps ON).
	winHelloVerify = func(context.Context, uintptr, string) (winhello.VerificationResult, error) {
		return winhello.ResultCanceled, winhello.ErrCanceled
	}
	uiDisp.do(func() { a.setBiometricUnlockEnabled(false) })
	waitCondition(t, uiDisp, "canceled disable", func() bool { return !a.biometricBusy })
	uiDisp.do(func() {
		if !a.localPrefs.BiometricUnlock {
			t.Fatal("canceled disable must keep BiometricUnlock=true")
		}
	})

	// 5. Disabling when unavailable succeeds directly to prevent lockout.
	winHelloCheckStatus = func(context.Context) winhello.Status {
		return winhello.Status{Supported: true, Availability: winhello.AvailabilityDeviceNotPresent}
	}
	uiDisp.do(func() { a.setBiometricUnlockEnabled(false) })
	waitCondition(t, uiDisp, "unavailable disable", func() bool {
		return !a.biometricBusy && !a.localPrefs.BiometricUnlock
	})
	if loadLocalPrefs().BiometricUnlock {
		t.Fatal("expected BiometricUnlock=false persisted on disk")
	}
}

func TestBiometricUnlockSaveErrorDoesNotEnableToggle(t *testing.T) {
	setupWinHelloTestEnv(t, "windows")
	// Point DESKPEER_UI_PREFS_PATH at an existing directory so saveLocalPrefs fails.
	t.Setenv("DESKPEER_UI_PREFS_PATH", t.TempDir())

	a := newSettingsTestApp(appearanceDark)
	a.autostartLoaded = true
	a.localPrefs = defaultLocalUIPrefs()
	uiDisp := attachTestUIDispatcher(t, a)

	winHelloCheckStatus = func(context.Context) winhello.Status {
		return winhello.Status{Supported: true, Availability: winhello.AvailabilityAvailable, HasFace: true}
	}
	winHelloVerify = func(context.Context, uintptr, string) (winhello.VerificationResult, error) {
		return winhello.ResultVerified, nil
	}

	uiDisp.do(func() { a.setBiometricUnlockEnabled(true) })
	waitCondition(t, uiDisp, "save error toast", func() bool {
		return !a.biometricBusy && a.toastTone == badgeDanger && a.toastText != ""
	})
	uiDisp.do(func() {
		if a.localPrefs.BiometricUnlock {
			t.Fatal("saveLocalPrefs failure must not leave BiometricUnlock=true in memory")
		}
	})
}

func TestStartupRestoreGatesBehindWindowsHelloAndUnlocksAsync(t *testing.T) {
	setupWinHelloTestEnv(t, "windows")

	if err := sessionstore.SaveSession(sessionPath(), sessionstore.Session{
		AccessToken:     "tok-access",
		RefreshToken:    "tok-refresh",
		AccessExpiresAt: time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}

	for _, preset := range []string{PresetIDN4, PresetID12T} {
		t.Run(preset, func(t *testing.T) {
			var restoreHTTPCalls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				restoreHTTPCalls.Add(1)
				w.WriteHeader(http.StatusUnauthorized)
			}))
			t.Cleanup(srv.Close)

			a := &app{
				client:          client.New(srv.URL),
				appearance:      appearanceDark,
				autostartLoaded: true,
				localPrefs:      defaultLocalUIPrefs(),
				accountPrefs:    client.DefaultAccountPreferences(),
				biometricStatus: winhello.Status{Supported: true, Availability: winhello.AvailabilityAvailable, HasFace: true},
			}
			a.accountPrefs.ThemePreset = preset
			a.localPrefs.BiometricUnlock = true
			a.guestMode = true // avoid spawning real managed agent in unit test
			a.siblingSessionLoader = func() (sessionstore.Session, bool) { return sessionstore.Session{}, false }
			uiDisp := attachTestUIDispatcher(t, a)

			prompted := make(chan struct{}, 2)
			verifyCh := make(chan winhello.VerificationResult, 2)
			winHelloVerify = func(context.Context, uintptr, string) (winhello.VerificationResult, error) {
				select {
				case prompted <- struct{}{}:
				default:
				}
				r := <-verifyCh
				if r != winhello.ResultVerified {
					return r, winhello.ErrCanceled
				}
				return r, nil
			}

			if !a.restoreSession() {
				t.Fatal("expected restoreSession to return true with saved session")
			}

			// Under genuine async updateFn, startup MUST still invoke Windows Hello prompt.
			select {
			case <-prompted:
			case <-time.After(3 * time.Second):
				t.Fatal("expected async restoreSession to auto-prompt Windows Hello")
			}

			uiDisp.do(func() {
				if !a.biometricLocked || a.biometricPendingSess == nil || a.user.ID != "" {
					t.Fatalf("expected app gated behind biometric lock: locked=%v pending=%v user=%q", a.biometricLocked, a.biometricPendingSess != nil, a.user.ID)
				}
				tt := ui.NewTester(a.view, 1280, 800)
				if !tt.HasText("Unlock DeskPeer with Windows Hello") {
					t.Fatalf("%s: expected Windows Hello lock screen; texts=%v", preset, tt.Texts())
				}
				if tt.HasText("Settings") && preset == PresetIDN4 {
					t.Fatalf("N4 locked screen must not expose Settings tab; texts=%v", tt.Texts())
				}
			})

			// Canceling keeps lock active with error banner.
			verifyCh <- winhello.ResultCanceled
			waitCondition(t, uiDisp, "cancel error banner", func() bool {
				return !a.biometricBusy && a.biometricLocked && a.biometricUnlockErr != ""
			})

			// Retry and verify -> clears lock AND actually invokes finishRestoreSavedSession over HTTP.
			uiDisp.do(func() { a.promptBiometricUnlock() })
			verifyCh <- winhello.ResultVerified
			waitCondition(t, uiDisp, "restore HTTP call after async unlock", func() bool {
				return !a.biometricLocked && a.biometricPendingSess == nil && restoreHTTPCalls.Load() >= 1
			})
		})
	}
}

func TestBiometricLockBlocksN4OverlayModalsAndShortcut(t *testing.T) {
	setupWinHelloTestEnv(t, "windows")

	a := newSettingsTestApp(appearanceLight)
	a.autostartLoaded = true
	a.accountPrefs.ThemePreset = PresetIDN4
	a.localPrefs = defaultLocalUIPrefs()
	a.localPrefs.BiometricUnlock = true
	a.biometricLocked = true
	a.biometricLockedEmail = "tester@example.com"
	a.onboardingOpen = true
	a.hostHealthGuideOpen = true
	a.addExternalModalOpen = true
	a.closePromptOpen = true

	tt := ui.NewTester(a.view, 1280, 800)
	for _, hidden := range []string{"Quick setup", "Add external device", "Close DeskPeer?"} {
		if tt.HasText(hidden) {
			t.Fatalf("N4 locked screen must hide modal text %q; texts=%v", hidden, tt.Texts())
		}
	}
	if !tt.HasText("Unlock DeskPeer with Windows Hello") {
		t.Fatalf("expected biometric lock screen visible; texts=%v", tt.Texts())
	}

	// Ctrl+K shortcut must not switch tabs or request search focus while locked.
	a.activeNav = navSettings
	a.searchFocusRequested = false
	tt.Key(ui.Ctrl, ui.KeyK)
	if a.searchFocusRequested || a.activeNav != navSettings {
		t.Fatalf("Ctrl+K must be ignored while biometric locked: focus=%v nav=%d", a.searchFocusRequested, a.activeNav)
	}

	// Incoming remote control approval modal remains visible even while biometric-locked.
	a.hostApprovalOpen = true
	a.hostApproval.ControllerName = "RemotePhone"
	ttApproval := ui.NewTester(a.view, 1280, 800)
	if !ttApproval.HasText("RemotePhone") {
		t.Fatalf("expected host approval modal visible while biometric locked; texts=%v", ttApproval.Texts())
	}
}

func TestHideToTrayRelocksAndPasswordFallbackClearsLock(t *testing.T) {
	setupWinHelloTestEnv(t, "windows")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	a := newSettingsTestApp(appearanceDark)
	a.client = client.New(srv.URL)
	a.autostartLoaded = true
	a.localPrefs = defaultLocalUIPrefs()
	a.localPrefs.BiometricUnlock = true
	a.guestMode = true // avoid spawning real managed agent on signOut in unit test
	a.hideToTrayFn = func() {}
	uiDisp := attachTestUIDispatcher(t, a)

	prompted := make(chan struct{}, 1)
	winHelloVerify = func(context.Context, uintptr, string) (winhello.VerificationResult, error) {
		select {
		case prompted <- struct{}{}:
		default:
		}
		return winhello.ResultCanceled, winhello.ErrCanceled
	}

	a.hideToTray()
	if !a.biometricLocked || a.biometricLockedEmail != "tester@example.com" {
		t.Fatalf("expected hideToTray to lock signed-in app, locked=%v email=%q", a.biometricLocked, a.biometricLockedEmail)
	}

	a.showMainWindow()
	select {
	case <-prompted:
	case <-time.After(2 * time.Second):
		t.Fatal("expected showMainWindow to trigger Windows Hello prompt when locked")
	}
	waitCondition(t, uiDisp, "canceled tray unlock", func() bool {
		return !a.biometricBusy && a.biometricLocked
	})

	uiDisp.do(func() {
		a.quitting.Store(true) // avoid spawning real managed agent after signOut clears guestMode
		a.unlockBiometricWithPasswordFallback()
		if a.biometricLocked || a.user.ID != "" || a.authMode != authModeSignIn {
			t.Fatalf("password fallback should sign out and clear lock: locked=%v user=%q mode=%d", a.biometricLocked, a.user.ID, a.authMode)
		}
	})
}

func TestN4And12TWindowsHelloSettingsCardRendersOnWindows(t *testing.T) {
	setupWinHelloTestEnv(t, "windows")

	for _, preset := range []string{PresetIDN4, PresetID12T} {
		t.Run("windows/"+preset, func(t *testing.T) {
			a := newSettingsTestApp(appearanceLight)
			a.autostartLoaded = true
			a.settingsCategory = settingsCatSecurity
			a.accountPrefs.ThemePreset = preset
			a.localPrefs = defaultLocalUIPrefs()
			a.localPrefs.BiometricUnlock = true
			a.biometricStatus = winhello.Status{Supported: true, Availability: winhello.AvailabilityAvailable, HasFace: true}

			tt := ui.NewTester(a.view, 1280, 1400)
			for _, want := range []string{"Windows Hello Face Unlock", "Unlock DeskPeer with Windows Hello", "Lock now"} {
				if !tt.HasText(want) {
					t.Fatalf("preset=%s missing %q; texts=%v", preset, want, tt.Texts())
				}
			}
		})
	}

	for _, osName := range []string{"darwin", "linux"} {
		t.Run("hidden_on_"+osName, func(t *testing.T) {
			currentSettingsOS = func() string { return osName }
			a := newSettingsTestApp(appearanceLight)
			a.autostartLoaded = true
			a.settingsCategory = settingsCatSecurity
			a.accountPrefs.ThemePreset = PresetIDN4
			a.localPrefs = defaultLocalUIPrefs()

			tt := ui.NewTester(a.view, 1280, 1400)
			if tt.HasText("Windows Hello Face Unlock") {
				t.Fatalf("unexpected Windows Hello card rendered on %s", osName)
			}
		})
	}
}

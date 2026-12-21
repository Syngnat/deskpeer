package main

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/permission"
	"syngnat.top/deskpeer/internal/winlock"
)

func TestEvaluateLocalHostHealthStates(t *testing.T) {
	base := localHostHealthInput{
		SignedIn:          true,
		SignalOnline:      true,
		SignalPinged:      true,
		DevicesLoaded:     true,
		LocalTargetFound:  true,
		LocalTargetOnline: false,
		GraceElapsed:      true,
		GOOS:              "windows",
		LogPath:           `C:\ProgramData\DeskPeer\service-agent.log`,
	}

	t.Run("signed_out_is_ok", func(t *testing.T) {
		in := base
		in.SignedIn = false
		if h := evaluateLocalHostHealth(in); h.Offline {
			t.Fatalf("expected signed-out state to stay quiet, got %+v", h)
		}
	})

	t.Run("within_grace_period_is_ok", func(t *testing.T) {
		in := base
		in.GraceElapsed = false
		if h := evaluateLocalHostHealth(in); h.Offline {
			t.Fatalf("expected startup grace period to suppress alert, got %+v", h)
		}
	})

	t.Run("signaling_offline_suppresses_local_host_alert", func(t *testing.T) {
		in := base
		in.SignalOnline = false
		in.SignalPinged = true
		if h := evaluateLocalHostHealth(in); h.Offline {
			t.Fatalf("expected signaling-offline state not to blame local host, got %+v", h)
		}
	})

	t.Run("online_target_is_ok", func(t *testing.T) {
		in := base
		in.LocalTargetOnline = true
		if h := evaluateLocalHostHealth(in); h.Offline {
			t.Fatalf("expected online target to be ok, got %+v", h)
		}
	})

	t.Run("windows_service_stopped_guides_start_and_fallback", func(t *testing.T) {
		in := base
		in.WinServiceStatus = winlock.ServiceStopped
		in.ManagedRunning = false
		h := evaluateLocalHostHealth(in)
		if !h.Offline || !h.BannerVisible || h.Reason != hostHealthWinServiceStopped {
			t.Fatalf("got %+v, want offline win_service_stopped banner visible", h)
		}
		if h.PrimaryActionLabel != "Start Service" || h.SecondaryActionLabel != "Start Temporarily" {
			t.Fatalf("unexpected actions: primary=%q secondary=%q", h.PrimaryActionLabel, h.SecondaryActionLabel)
		}
		if len(h.Steps) < 3 {
			t.Fatalf("expected >= 3 resolution steps, got %d", len(h.Steps))
		}
	})

	t.Run("windows_service_running_but_target_offline", func(t *testing.T) {
		in := base
		in.WinServiceStatus = winlock.ServiceRunning
		h := evaluateLocalHostHealth(in)
		if !h.Offline || h.Reason != hostHealthWinServiceOffline {
			t.Fatalf("got %+v, want win_service_offline", h)
		}
		if h.PrimaryActionLabel != "Restart Service" {
			t.Fatalf("expected Restart Service primary action, got %q", h.PrimaryActionLabel)
		}
	})

	t.Run("managed_agent_error_surfaces_detail", func(t *testing.T) {
		in := base
		in.GOOS = "linux"
		in.ManagedErr = "deskpeer-agent executable missing"
		h := evaluateLocalHostHealth(in)
		if !h.Offline || h.Reason != hostHealthManagedAgentError {
			t.Fatalf("got %+v, want managed_agent_error", h)
		}
		if !strings.Contains(h.Detail, "executable missing") {
			t.Fatalf("expected managed error detail, got %q", h.Detail)
		}
	})

	t.Run("macos_missing_permissions_shows_permission_check", func(t *testing.T) {
		in := base
		in.GOOS = "darwin"
		in.MacPerms = permission.Report{
			ScreenRecording: permission.StatusDenied,
			Accessibility:   permission.StatusGranted,
		}
		h := evaluateLocalHostHealth(in)
		if !h.Offline || !h.ShowMacPerms {
			t.Fatalf("expected macOS missing permissions flag, got %+v", h)
		}
	})

	t.Run("dismissed_banner_hides_strip_but_keeps_offline_indicator", func(t *testing.T) {
		in := base
		in.WinServiceStatus = winlock.ServiceStopped
		in.DismissedReason = hostHealthWinServiceStopped
		h := evaluateLocalHostHealth(in)
		if !h.Offline || h.BannerVisible {
			t.Fatalf("expected Offline=true and BannerVisible=false after dismiss, got %+v", h)
		}
	})
}

func TestLocalHostHealthBannerGuideAndTrayIn12TAndN4(t *testing.T) {
	prevNow := hostHealthNowFn
	fixedNow := time.Date(2026, 12, 7, 20, 20, 0, 0, time.UTC)
	hostHealthNowFn = func() time.Time { return fixedNow }
	t.Cleanup(func() { hostHealthNowFn = prevNow })

	for _, preset := range []string{PresetID12T, PresetIDN4} {
		t.Run(preset, func(t *testing.T) {
			a := newTestWorkbenchApp(t, "zh-Hans")
			a.accountPrefs.ThemePreset = preset
			a.activeNav = navFleet
			a.devicesLoaded = true
			a.signalOnline = true
			a.signalingPinged.Store(true)
			a.hostHealthSince = fixedNow.Add(-30 * time.Second)
			a.localAgent = localAgentState{
				Configured: true,
				Registered: true,
				DeviceID:   "local-win-target",
				Email:      a.user.Email,
			}
			a.devices = []client.Device{
				{ID: "local-win-target", Name: "YW020100010100", Platform: "windows", Role: "target", Online: false},
				{ID: "remote-pc-1", Name: "0CADHJAE-VMFOIS", Platform: "windows", Role: "target", Online: true},
			}

			// Verify tray menu surfaces offline warning item.
			menu := a.trayMenu()
			if menu == nil {
				t.Fatal("expected non-nil tray menu")
			}

			tt := ui.NewTester(a.view, 1280, 800)
			if err := tt.Click(tr("Troubleshoot")); err != nil {
				t.Fatalf("%s expected global offline banner with Troubleshoot button: %v", preset, err)
			}
			if !a.hostHealthGuideOpen {
				t.Fatalf("%s clicking Troubleshoot should open host health guide modal", preset)
			}
			// Re-render modal and verify guide dialog renders cleanly and closes via Close.
			if err := tt.Click(tr("Close")); err != nil {
				t.Fatalf("%s expected Close button in host health guide modal: %v", preset, err)
			}
			if a.hostHealthGuideOpen {
				t.Fatalf("%s clicking Close should close host health guide modal", preset)
			}

			// Dismiss banner -> banner disappears, but offline status stays true.
			a.dismissLocalHostBanner()
			h := a.currentLocalHostHealth()
			if !h.Offline || h.BannerVisible {
				t.Fatalf("%s expected Offline=true BannerVisible=false after dismiss, got %+v", preset, h)
			}

			// When local target comes back online, dismissed state auto-clears.
			a.devices[0].Online = true
			hOnline := a.currentLocalHostHealth()
			if hOnline.Offline || a.hostHealthDismissedFor != "" {
				t.Fatalf("%s expected recovery to clear offline & dismissed state, got %+v (dismissed=%q)", preset, hOnline, a.hostHealthDismissedFor)
			}
		})
	}
}

func TestEvaluateLocalHostHealthWindowsAuthExpiredAndSyncError(t *testing.T) {
	authExpired := evaluateLocalHostHealth(localHostHealthInput{
		SignedIn:              true,
		SignalOnline:          true,
		SignalPinged:          true,
		DevicesLoaded:         false,
		WinServiceStatus:      winlock.ServiceRunning,
		WinServiceAuthExpired: true,
		GOOS:                  "windows",
		GraceElapsed:          true,
	})
	if !authExpired.Offline || authExpired.Reason != hostHealthWinServiceAuthExpired {
		t.Fatalf("expected hostHealthWinServiceAuthExpired, got %+v", authExpired)
	}
	if authExpired.PrimaryActionLabel != "Sync Service Session" {
		t.Fatalf("PrimaryActionLabel = %q, want Sync Service Session", authExpired.PrimaryActionLabel)
	}
	if got := zhHansMessages[authExpired.Title]; got == "" {
		t.Fatalf("missing zh-Hans translation for title %q", authExpired.Title)
	}
	if got := zhHansMessages[authExpired.PrimaryActionLabel]; got == "" {
		t.Fatalf("missing zh-Hans translation for primary action %q", authExpired.PrimaryActionLabel)
	}

	syncErr := evaluateLocalHostHealth(localHostHealthInput{
		SignedIn:          true,
		SignalOnline:      true,
		SignalPinged:      true,
		DevicesLoaded:     true,
		WinServiceStatus:  winlock.ServiceRunning,
		WinServiceSyncErr: "sync service session: Access is denied",
		GOOS:              "windows",
		GraceElapsed:      true,
	})
	if !syncErr.Offline || syncErr.Reason != hostHealthWinServiceSyncFailed {
		t.Fatalf("expected hostHealthWinServiceSyncFailed, got %+v", syncErr)
	}
	if syncErr.Detail != "sync service session: Access is denied" {
		t.Fatalf("Detail = %q, want raw sync error", syncErr.Detail)
	}
	if got := zhHansMessages[syncErr.Title]; got == "" {
		t.Fatalf("missing zh-Hans translation for title %q", syncErr.Title)
	}
}

func TestEvaluateLocalHostHealthWindowsServiceStoppedWithUserFallbackShowsPersistentAlert(t *testing.T) {
	in := localHostHealthInput{
		SignedIn:          true,
		SignalOnline:      true,
		SignalPinged:      true,
		DevicesLoaded:     true,
		LocalTargetFound:  true,
		LocalTargetOnline: true,
		ManagedRunning:    true,
		WinServiceStatus:  winlock.ServiceStopped,
		GOOS:              "windows",
		GraceElapsed:      false,
		LogPath:           `C:\ProgramData\DeskPeer\service-agent.log`,
	}
	h := evaluateLocalHostHealth(in)
	if h.Reason == hostHealthOK || !h.BannerVisible {
		t.Fatalf("expected stopped Windows service in user-mode fallback to surface persistent alert even when LocalTargetOnline=true, got %+v", h)
	}
	if h.Offline {
		t.Fatalf("expected user-mode fallback alert to be degraded (Offline=false), not claim host offline: %+v", h)
	}
	if h.PrimaryActionLabel != "Start Service" {
		t.Fatalf("PrimaryActionLabel = %q, want Start Service", h.PrimaryActionLabel)
	}
	if got := zhHansMessages[h.Title]; got == "" {
		t.Fatalf("missing zh-Hans translation for title %q", h.Title)
	}
}

func TestEvaluateLocalHostHealthWindowsServiceNotInstalledDegraded(t *testing.T) {
	base := localHostHealthInput{
		SignedIn:               true,
		SignalOnline:           true,
		SignalPinged:           true,
		DevicesLoaded:          true,
		LocalTargetFound:       true,
		LocalTargetOnline:      true,
		ManagedRunning:         true,
		WinServiceStatus:       winlock.ServiceNotInstalled,
		WinServiceExeAvailable: true,
		GOOS:                   "windows",
		LogPath:                `C:\ProgramData\DeskPeer\service-agent.log`,
	}
	h := evaluateLocalHostHealth(base)
	if !h.Degraded || h.Offline || !h.Persistent || !h.BannerVisible || h.Reason != hostHealthWinServiceNotInstalledDegraded {
		t.Fatalf("expected persistent degraded alert for missing service with bundled exe, got %+v", h)
	}
	if h.PrimaryActionLabel != "Install & Start Service" {
		t.Fatalf("PrimaryActionLabel = %q, want Install & Start Service", h.PrimaryActionLabel)
	}
	if got := zhHansMessages[h.Title]; got == "" {
		t.Fatalf("missing zh-Hans translation for title %q", h.Title)
	}

	noExe := base
	noExe.WinServiceExeAvailable = false
	if h := evaluateLocalHostHealth(noExe); h.HasAlert() {
		t.Fatalf("missing service without bundled exe must stay quiet when target online, got %+v", h)
	}

	dev := base
	dev.WinServiceIgnoreForDev = true
	if h := evaluateLocalHostHealth(dev); h.HasAlert() {
		t.Fatalf("dev build ignoring service must stay quiet when target online, got %+v", h)
	}
}

package main

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestLANShareModalRendersAndDrivesLiveServerAcrossAllThemes(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	httpClient := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			Proxy: nil,
		},
	}

	for _, preset := range []string{"12t", PresetIDN4, PresetIDMinimal} {
		t.Run(preset, func(t *testing.T) {
			a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
			a.activeNav = navQuickConnect
			a.accountPrefs.ThemePreset = preset
			a.lanShare.dir = t.TempDir()
			a.lanShare.listenAddr = "127.0.0.1:0"
			a.lanShare.selectedIP = "127.0.0.1"
			defer a.stopLANShare()

			// 1. Default state is closed and server is stopped without eagerly allocating srv.
			st0 := a.buildBridgeLANShareState()
			if st0.Open || st0.Running || a.lanShare.srv != nil {
				t.Fatalf("expected closed/stopped/unallocated initial state, got st=%+v srv=%v", st0, a.lanShare.srv)
			}

			// 2. Click the real "LAN Quick Share" entrypoint button to open the modal across each theme.
			tt := ui.NewTester(func(c *ui.Context) {
				drain()
				a.view(c)
			}, 1200, 800)
			if err := tt.Click("LAN Quick Share"); err != nil {
				t.Fatalf("preset=%s: click LAN Quick Share entrypoint: %v; texts=%v", preset, err, tt.Texts())
			}
			tt.Frame()
			if !tt.HasText("Start LAN Share") {
				t.Fatalf("preset=%s: expected Start LAN Share button in stopped modal; texts=%v", preset, tt.Texts())
			}

			// 3. Click real MyGo Start button to launch live HTTP server.
			if err := tt.Click("Start LAN Share"); err != nil {
				t.Fatalf("preset=%s: click Start LAN Share: %v", preset, err)
			}
			tt.Frame()
			st1 := a.buildBridgeLANShareState()
			if !st1.Running || st1.URL == "" || len(st1.QRMatrix) == 0 {
				t.Fatalf("preset=%s: expected running server with QR matrix, got running=%v url=%q qr=%d", preset, st1.Running, st1.URL, len(st1.QRMatrix))
			}

			// 4. Verify live HTTP endpoint serves /api/info JSON, and +30 min extends cumulatively.
			resp, err := httpClient.Get(st1.URL + "/api/info")
			if err != nil {
				t.Fatalf("preset=%s: GET /api/info failed: %v", preset, err)
			}
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"allow_upload":true`) {
				t.Fatalf("preset=%s: unexpected /api/info status=%d body=%s", preset, resp.StatusCode, string(body))
			}
			if err := tt.Click("+30 min"); err != nil {
				t.Fatalf("preset=%s: click +30 min: %v", preset, err)
			}
			tt.Frame()
			if rem := time.Until(a.lanShare.srv.Snapshot().ExpiresAt); rem < 50*time.Minute {
				t.Fatalf("preset=%s: expected +30 min cumulative extension >= 50m remaining, got %v", preset, rem)
			}

			// 5. Verify toggling upload/download permissions enforces 403 live over HTTP.
			a.setLANShareAllowDownload(false)
			resp403, err := httpClient.Get(st1.URL + "/api/files")
			if err != nil {
				t.Fatalf("preset=%s: GET /api/files failed: %v", preset, err)
			}
			_, _ = io.Copy(io.Discard, resp403.Body)
			_ = resp403.Body.Close()
			if resp403.StatusCode != http.StatusForbidden {
				t.Fatalf("preset=%s: download disabled status=%d, want 403", preset, resp403.StatusCode)
			}
			a.setLANShareAllowDownload(true)

			// 6. Verify running controls are rendered in the active theme.
			if !tt.HasText(st1.URL) {
				t.Fatalf("preset=%s: expected live URL %q rendered in running modal; texts=%v", preset, st1.URL, tt.Texts())
			}
			if !tt.HasText("Reset link") || !tt.HasText("Stop") {
				t.Fatalf("preset=%s: expected Reset link and Stop controls; texts=%v", preset, tt.Texts())
			}

			// 6. Click Reset link via real UI -> old URL immediately returns 401.
			oldURL := st1.URL
			if err := tt.Click("Reset link"); err != nil {
				t.Fatalf("preset=%s: click Reset link: %v", preset, err)
			}
			tt.Frame()
			st2 := a.buildBridgeLANShareState()
			if st2.URL == oldURL || st2.URL == "" {
				t.Fatalf("preset=%s: token rotation did not update URL", preset)
			}
			respOld, err := httpClient.Get(oldURL + "/api/info")
			if err != nil {
				t.Fatalf("preset=%s: GET old URL failed: %v", preset, err)
			}
			_, _ = io.Copy(io.Discard, respOld.Body)
			_ = respOld.Body.Close()
			if respOld.StatusCode != http.StatusUnauthorized {
				t.Fatalf("preset=%s: old URL status=%d, want 401", preset, respOld.StatusCode)
			}

			// 7. Verify QR matrix is cached across frames for the same URL and ticker stops on Stop.
			st2Again := a.buildBridgeLANShareState()
			if len(st2Again.QRMatrix) != len(st2.QRMatrix) || a.lanShare.cachedQRURL != st2.URL {
				t.Fatalf("preset=%s: expected cached QR for %q, got %q", preset, st2.URL, a.lanShare.cachedQRURL)
			}

			// 8. Click Stop via real UI -> server and countdown ticker shut down cleanly.
			if err := tt.Click("Stop"); err != nil {
				t.Fatalf("preset=%s: click Stop: %v", preset, err)
			}
			tt.Frame()
			if a.buildBridgeLANShareState().Running {
				t.Fatalf("preset=%s: expected server stopped after clicking Stop", preset)
			}
			a.lanShare.mu.Lock()
			tickerActive := a.lanShare.tickerStop != nil
			a.lanShare.mu.Unlock()
			if tickerActive {
				t.Fatalf("preset=%s: expected countdown ticker stopped after Stop", preset)
			}
		})
	}

	t.Run("n4_dark_qr_renders_cleanly", func(t *testing.T) {
		a, drain := makeTestAppWithUpdateQueue(t, appearanceDark)
		a.activeNav = navQuickConnect
		a.accountPrefs.ThemePreset = PresetIDN4
		a.accountPrefs.ColorMode = "dark"
		a.lanShare.dir = t.TempDir()
		a.lanShare.listenAddr = "127.0.0.1:0"
		a.lanShare.selectedIP = "127.0.0.1"
		defer a.stopLANShare()

		a.openLANShareModal()
		a.startLANShare()
		tt := ui.NewTester(func(c *ui.Context) {
			drain()
			a.view(c)
		}, 1200, 800)
		st := a.buildBridgeLANShareState()
		if !st.Running || len(st.QRMatrix) == 0 || !tt.HasText(st.URL) {
			t.Fatalf("expected N4 dark modal to render running QR and URL; running=%v qr=%d", st.Running, len(st.QRMatrix))
		}
		a.closeLANShareModal()
		a.lanShare.mu.Lock()
		tickerAfterClose := a.lanShare.tickerStop != nil
		a.lanShare.mu.Unlock()
		if tickerAfterClose {
			t.Fatal("expected countdown ticker stopped when modal closes")
		}
	})
}

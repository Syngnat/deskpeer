package main

import (
	"strings"
	"testing"
)

func TestClassifyUpdateErrorAllCategoriesLocalized(t *testing.T) {
	screenshotErr := `mygo: checking for updates: Get "https://github.com/Syngnat/deskpeer-updates/releases/latest/download/update-windows-amd64.json": context deadline exceeded`

	cases := []struct {
		name          string
		rawErr        string
		hasRelease    bool
		wantCategory  updateErrorCategory
		wantTitleEN   string
		wantTitleZH   string
		wantCanResume bool
	}{
		{
			name:          "timeout_check_exact_screenshot",
			rawErr:        screenshotErr,
			hasRelease:    false,
			wantCategory:  updateErrTimeout,
			wantTitleEN:   "Connection to GitHub timed out",
			wantTitleZH:   "连接 GitHub 超时",
			wantCanResume: false,
		},
		{
			name:          "timeout_tls_handshake_download_resumable",
			rawErr:        `Get "https://github.com/Syngnat/deskpeer/releases/download/v0.0.60/deskpeer.zip": net/http: TLS handshake timeout`,
			hasRelease:    true,
			wantCategory:  updateErrTimeout,
			wantTitleEN:   "Connection to GitHub timed out",
			wantTitleZH:   "连接 GitHub 超时",
			wantCanResume: true,
		},
		{
			name:          "proxy_unreachable_proxyconnect",
			rawErr:        `Get "https://github.com/...": proxyconnect tcp: dial tcp 127.0.0.1:7890: connectex: No connection could be made because the target machine actively refused it.`,
			hasRelease:    false,
			wantCategory:  updateErrProxy,
			wantTitleEN:   "System proxy is unreachable",
			wantTitleZH:   "系统代理无法连接",
			wantCanResume: false,
		},
		{
			name:          "proxy_unreachable_localhost_refused",
			rawErr:        `dial tcp 127.0.0.1:10808: connect: connection refused`,
			hasRelease:    true,
			wantCategory:  updateErrProxy,
			wantTitleEN:   "System proxy is unreachable",
			wantTitleZH:   "系统代理无法连接",
			wantCanResume: true,
		},
		{
			name:          "dns_offline",
			rawErr:        `Get "https://github.com/...": dial tcp: lookup github.com: no such host`,
			hasRelease:    false,
			wantCategory:  updateErrDNSOffline,
			wantTitleEN:   "Unable to reach GitHub (DNS / Offline)",
			wantTitleZH:   "无法解析 GitHub 域名或网络未连接",
			wantCanResume: false,
		},
		{
			name:          "interrupted_download_resumable",
			rawErr:        `read tcp 10.0.0.2:55122->140.82.113.3:443: wsarecv: An existing connection was forcibly closed by the remote host (unexpected EOF)`,
			hasRelease:    true,
			wantCategory:  updateErrInterrupted,
			wantTitleEN:   "Connection to GitHub was interrupted",
			wantTitleZH:   "与 GitHub 的连接意外中断",
			wantCanResume: true,
		},
		{
			name:          "interrupted_stream_stalled",
			rawErr:        `update download stream stalled after 30s`,
			hasRelease:    true,
			wantCategory:  updateErrInterrupted,
			wantTitleEN:   "Connection to GitHub was interrupted",
			wantTitleZH:   "与 GitHub 的连接意外中断",
			wantCanResume: true,
		},
		{
			name:          "tls_certificate",
			rawErr:        `Get "https://github.com/...": tls: failed to verify certificate: x509: certificate signed by unknown authority`,
			hasRelease:    false,
			wantCategory:  updateErrTLS,
			wantTitleEN:   "HTTPS certificate verification failed",
			wantTitleZH:   "HTTPS 证书校验失败",
			wantCanResume: false,
		},
		{
			name:          "http_rate_limit",
			rawErr:        `mygo: unexpected HTTP 429 Too Many Requests from github.com`,
			hasRelease:    false,
			wantCategory:  updateErrHTTPStatus,
			wantTitleEN:   "GitHub is temporarily unavailable or rate-limited",
			wantTitleZH:   "GitHub 服务暂不可用或触发限流",
			wantCanResume: false,
		},
		{
			name:          "http_503",
			rawErr:        `unexpected HTTP 503 Service Unavailable`,
			hasRelease:    true,
			wantCategory:  updateErrHTTPStatus,
			wantTitleEN:   "GitHub is temporarily unavailable or rate-limited",
			wantTitleZH:   "GitHub 服务暂不可用或触发限流",
			wantCanResume: true,
		},
		{
			name:          "integrity_signature_failed",
			rawErr:        `ed25519 signature verification failed: sha256 checksum mismatch`,
			hasRelease:    true,
			wantCategory:  updateErrIntegrity,
			wantTitleEN:   "Update package verification failed",
			wantTitleZH:   "更新包校验失败",
			wantCanResume: false,
		},
		{
			name:          "filesystem_locked",
			rawErr:        `rename DeskPeer.exe: The process cannot access the file because it is being used by another process (Access is denied)`,
			hasRelease:    true,
			wantCategory:  updateErrFilesystem,
			wantTitleEN:   "Unable to save or replace local files",
			wantTitleZH:   "本地磁盘空间不足或文件权限受限",
			wantCanResume: false,
		},
		{
			name:          "filesystem_antivirus_quarantine",
			rawErr:        `updated DeskPeer executable vanished (likely quarantined by antivirus); restored previous executable`,
			hasRelease:    true,
			wantCategory:  updateErrFilesystem,
			wantTitleEN:   "Unable to save or replace local files",
			wantTitleZH:   "本地磁盘空间不足或文件权限受限",
			wantCanResume: false,
		},
		{
			name:          "unknown_fallback",
			rawErr:        `some completely unexpected updater error`,
			hasRelease:    false,
			wantCategory:  updateErrUnknown,
			wantTitleEN:   "Unable to complete update",
			wantTitleZH:   "无法完成软件更新",
			wantCanResume: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name+"/en", func(t *testing.T) {
			setupSettingsTestLocale(t, "en")
			g := classifyUpdateError(tc.rawErr, tc.hasRelease)
			if g.Category != tc.wantCategory {
				t.Fatalf("Category = %q, want %q", g.Category, tc.wantCategory)
			}
			if g.Title != tc.wantTitleEN {
				t.Fatalf("Title = %q, want %q", g.Title, tc.wantTitleEN)
			}
			if g.CanResume != tc.wantCanResume {
				t.Fatalf("CanResume = %v, want %v", g.CanResume, tc.wantCanResume)
			}
			if strings.TrimSpace(g.Summary) == "" || len(g.Steps) < 2 {
				t.Fatalf("expected non-empty summary and >=2 steps, got %+v", g)
			}
			if g.TechnicalDetail != strings.TrimSpace(tc.rawErr) {
				t.Fatalf("TechnicalDetail = %q, want %q", g.TechnicalDetail, strings.TrimSpace(tc.rawErr))
			}
		})

		t.Run(tc.name+"/zh-Hans", func(t *testing.T) {
			setupSettingsTestLocale(t, "zh-Hans")
			g := classifyUpdateError(tc.rawErr, tc.hasRelease)
			if g.Category != tc.wantCategory {
				t.Fatalf("Category = %q, want %q", g.Category, tc.wantCategory)
			}
			if g.Title != tc.wantTitleZH {
				t.Fatalf("Title = %q, want %q", g.Title, tc.wantTitleZH)
			}
			if g.CanResume != tc.wantCanResume {
				t.Fatalf("CanResume = %v, want %v", g.CanResume, tc.wantCanResume)
			}
			// Verify summary and every step are genuinely localized into Chinese (not leaked raw English).
			if strings.TrimSpace(g.Summary) == "" || !containsHanRune(g.Summary) {
				t.Fatalf("expected localized Chinese summary, got %q", g.Summary)
			}
			if len(g.Steps) < 2 {
				t.Fatalf("expected >=2 steps, got %+v", g.Steps)
			}
			for i, step := range g.Steps {
				if !containsHanRune(step) {
					t.Fatalf("step %d not localized to Chinese: %q", i, step)
				}
			}
		})
	}
}

func containsHanRune(s string) bool {
	for _, r := range s {
		if r >= 0x4E00 && r <= 0x9FFF {
			return true
		}
	}
	return false
}

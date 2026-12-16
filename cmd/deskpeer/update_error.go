package main

import (
	"strings"

	"syngnat.top/deskpeer/internal/clipboard"
)

type updateErrorCategory string

const (
	updateErrTimeout     updateErrorCategory = "timeout"
	updateErrProxy       updateErrorCategory = "proxy"
	updateErrDNSOffline  updateErrorCategory = "dns_offline"
	updateErrInterrupted updateErrorCategory = "interrupted"
	updateErrTLS         updateErrorCategory = "tls"
	updateErrHTTPStatus  updateErrorCategory = "http_status"
	updateErrIntegrity   updateErrorCategory = "integrity"
	updateErrFilesystem  updateErrorCategory = "filesystem"
	updateErrUnknown     updateErrorCategory = "unknown"
)

type updateErrorGuide struct {
	Category        updateErrorCategory
	Title           string
	Summary         string
	Steps           []string
	TechnicalDetail string
	CanResume       bool
}

func classifyUpdateError(rawErr string, hasRelease bool) updateErrorGuide {
	detail := strings.TrimSpace(rawErr)
	lower := strings.ToLower(detail)

	switch {
	case isUpdateIntegrityError(lower):
		return updateErrorGuide{
			Category: updateErrIntegrity,
			Title:    tr("Update package verification failed"),
			Summary:  tr("The downloaded update file was incomplete or failed Ed25519/SHA-256 signature verification. The cached file has been automatically cleared."),
			Steps: []string{
				tr("Click Retry to download a fresh signed update package."),
				tr("If verification keeps failing, click \"Download on GitHub\" to install manually from the official Releases page."),
			},
			TechnicalDetail: detail,
			CanResume:       false,
		}

	case isUpdateProxyError(lower):
		return updateErrorGuide{
			Category: updateErrProxy,
			Title:    tr("System proxy is unreachable"),
			Summary:  tr("Your system proxy appears to be stopped or configured with an unreachable port, blocking requests to GitHub."),
			Steps: []string{
				tr("Verify that your proxy app is running with the right port, or disable stale system proxy settings."),
				tr("Click Retry, or click \"Download on GitHub\" to download the installer in your browser."),
			},
			TechnicalDetail: detail,
			CanResume:       hasRelease,
		}

	case isUpdateTimeoutError(lower):
		summary := tr("Connecting to GitHub timed out. Direct access to GitHub may be slow or unstable on your current network, or your system proxy timed out.")
		if hasRelease {
			summary = tr("Downloading the update from GitHub timed out. Direct GitHub access can be slow or unstable, or your proxy timed out. Completed progress has been saved for resumable retry.")
		}
		return updateErrorGuide{
			Category: updateErrTimeout,
			Title:    tr("Connection to GitHub timed out"),
			Summary:  summary,
			Steps: []string{
				tr("Check your network or enable/switch a stable system proxy (or TUN mode), then click Retry."),
				tr("Or click \"Download on GitHub\" to download the installer in your browser and install over the existing app (your login & settings are preserved)."),
			},
			TechnicalDetail: detail,
			CanResume:       hasRelease,
		}

	case isUpdateTLSError(lower):
		return updateErrorGuide{
			Category: updateErrTLS,
			Title:    tr("HTTPS certificate verification failed"),
			Summary:  tr("DeskPeer could not verify GitHub's HTTPS certificate. This is usually caused by an incorrect system clock or a corporate/MITM proxy."),
			Steps: []string{
				tr("Check that your system date, time, and timezone are accurate."),
				tr("Switch networks or disable HTTPS-intercepting proxies, then click Retry."),
			},
			TechnicalDetail: detail,
			CanResume:       false,
		}

	case isUpdateHTTPStatusError(lower):
		return updateErrorGuide{
			Category: updateErrHTTPStatus,
			Title:    tr("GitHub is temporarily unavailable or rate-limited"),
			Summary:  tr("GitHub temporarily rejected or rate-limited the update request (HTTP 4xx/5xx)."),
			Steps: []string{
				tr("Wait 1–2 minutes (or switch proxy exit node) and click Retry."),
				tr("Or click \"Download on GitHub\" to download the installer directly in your browser."),
			},
			TechnicalDetail: detail,
			CanResume:       hasRelease,
		}

	case isUpdateFilesystemError(lower):
		return updateErrorGuide{
			Category: updateErrFilesystem,
			Title:    tr("Unable to save or replace local files"),
			Summary:  tr("The operating system blocked writing or replacing DeskPeer's update files (insufficient disk space, antivirus/permission block, or locked files)."),
			Steps: []string{
				tr("Free up disk space and check antivirus or folder write permissions."),
				tr("Close apps locking DeskPeer files and click Retry, or download the installer from GitHub."),
			},
			TechnicalDetail: detail,
			CanResume:       false,
		}

	case isUpdateDNSOfflineError(lower):
		return updateErrorGuide{
			Category: updateErrDNSOffline,
			Title:    tr("Unable to reach GitHub (DNS / Offline)"),
			Summary:  tr("Your device could not resolve github.com or has no active network route."),
			Steps: []string{
				tr("Check your internet connection, DNS settings, or system proxy."),
				tr("Click Retry, or click \"Download on GitHub\" once connected."),
			},
			TechnicalDetail: detail,
			CanResume:       hasRelease,
		}

	case isUpdateInterruptedError(lower):
		summary := tr("The connection to GitHub was reset or interrupted before the check completed.")
		step1 := tr("Click Retry to check for updates again.")
		if hasRelease {
			summary = tr("The connection to GitHub dropped mid-transfer. Downloaded progress is preserved so Retry can resume from where it left off.")
			step1 = tr("Click Retry to resume the download from where it left off.")
		}
		return updateErrorGuide{
			Category: updateErrInterrupted,
			Title:    tr("Connection to GitHub was interrupted"),
			Summary:  summary,
			Steps: []string{
				step1,
				tr("If it keeps dropping, switch to a stable proxy or click \"Download on GitHub\" to install manually."),
			},
			TechnicalDetail: detail,
			CanResume:       hasRelease,
		}

	default:
		return updateErrorGuide{
			Category: updateErrUnknown,
			Title:    tr("Unable to complete update"),
			Summary:  tr("DeskPeer ran into an unexpected error while checking or downloading the update."),
			Steps: []string{
				tr("Check your network connection or system proxy, then click Retry."),
				tr("Or click \"Download on GitHub\" to download the latest installer manually (your login & settings are preserved)."),
			},
			TechnicalDetail: detail,
			CanResume:       hasRelease,
		}
	}
}

func containsAnySubstr(s string, patterns ...string) bool {
	for _, p := range patterns {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

func isUpdateIntegrityError(lower string) bool {
	return containsAnySubstr(lower,
		"signature", "ed25519", "checksum", "sha256", "sha-256",
		"corrupt", "invalid zip", "unexpected manifest", "hash mismatch", "digest mismatch",
	)
}

func isUpdateProxyError(lower string) bool {
	if containsAnySubstr(lower, "proxyconnect", "socks", "http proxy", "https proxy", "proxy error", "proxy authentication", "proxy") {
		return true
	}
	localHost := containsAnySubstr(lower, "127.0.0.1", "localhost", "[::1]")
	refused := containsAnySubstr(lower, "connection refused", "actively refused", "connectex", "no connection could be made")
	return localHost && refused
}

func isUpdateTimeoutError(lower string) bool {
	return containsAnySubstr(lower,
		"context deadline exceeded", "i/o timeout", "client.timeout",
		"tls handshake timeout", "timeout awaiting response headers", "timed out",
	)
}

func isUpdateTLSError(lower string) bool {
	return containsAnySubstr(lower, "x509:", "certificate", "tls:", "unknown authority")
}

func isUpdateHTTPStatusError(lower string) bool {
	return containsAnySubstr(lower,
		"http 403", "http 429", "http 500", "http 502", "http 503", "http 504",
		"status 403", "status 429", "status 500", "status 502", "status 503", "status 504",
		"403 forbidden", "429 too many", "rate limit", "unexpected http",
		"bad gateway", "service unavailable", "gateway timeout",
	)
}

func isUpdateFilesystemError(lower string) bool {
	return containsAnySubstr(lower,
		"no space left", "disk full", "not enough space",
		"access is denied", "permission denied", "being used by another process",
		"read-only file system", "operation not permitted", "sharing violation", "file is locked",
		"antivirus", "quarantined", "vanished",
	)
}

func isUpdateDNSOfflineError(lower string) bool {
	return containsAnySubstr(lower,
		"no such host", "lookup ", "network is unreachable", "no route to host",
		"temporary failure in name resolution", "name resolution", "network unreachable", "offline",
	)
}

func isUpdateInterruptedError(lower string) bool {
	return containsAnySubstr(lower,
		"connection reset", "unexpected eof", "eof", "broken pipe", "forcibly closed",
		"connection refused", "stream stalled", "download stalled", "stalled",
		"wsarecv", "connection aborted", "use of closed network connection",
	)
}

func (a *app) copyUpdateErrorDetail() {
	detail := strings.TrimSpace(a.updates.errorText)
	if detail == "" {
		return
	}
	if err := clipboard.New().Write(clipboard.KindText, []byte(detail)); err != nil {
		a.showToast(tr("Copy failed"), badgeDanger)
		return
	}
	a.showToast(tr("Copied"), badgeSuccess)
}

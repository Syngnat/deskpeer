package repoguard

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestMirrorNASFallbackAndSanitizationContract(t *testing.T) {
	mirrorDir := repoPath("deploy", "mirror")

	readMirrorFile := func(name string) string {
		t.Helper()
		return readRepoFile(t, "deploy", "mirror", name)
	}

	// 1. Nginx upstream + bounded cache config must stay loopback-only.
	cacheConf := readMirrorFile("deskpeer-nas-cache.conf")
	for _, want := range []string{
		"proxy_cache_path /var/cache/nginx/deskpeer-nas",
		"keys_zone=deskpeer_nas:",
		"max_size=1500m",
		"upstream deskpeer_nas_origin",
		"server 127.0.0.1:18080;",
	} {
		if !strings.Contains(cacheConf, want) {
			t.Errorf("deskpeer-nas-cache.conf missing required directive %q", want)
		}
	}

	// 2. Nginx download snippet must keep releases/latest/ uncached and
	// releases/download/ cached with Range support and NAS fallback.
	dlConf := readMirrorFile("deskpeer-download.conf")
	for _, want := range []string{
		"try_files $uri @deskpeer_nas_nocache;",
		"try_files $uri @deskpeer_nas_cached;",
		"location @deskpeer_nas_nocache",
		"proxy_cache off;",
		"location @deskpeer_nas_cached",
		"proxy_cache deskpeer_nas;",
		"proxy_force_ranges on;",
		"proxy_cache_lock on;",
		`location = /deskpeer-mirror/nas-health`,
		`"nas_fallback":true`,
	} {
		if !strings.Contains(dlConf, want) {
			t.Errorf("deskpeer-download.conf missing required NAS fallback directive %q", want)
		}
	}

	// 3. NAS origin read-only Nginx template must serve DeskPeer & GoNavi paths
	// without autoindex and expose /deskpeer-mirror/nas-health.
	nasConf := readMirrorFile("nas-origin-nginx.conf")
	for _, want := range []string{
		"autoindex off;",
		"location = /deskpeer-mirror/nas-health",
		"location ^~ /Syngnat/deskpeer/releases/download/",
		"location ^~ /Syngnat/deskpeer-updates/releases/download/",
		"location ~ ^/(?:gonavi|drivers)/(?:dev/)?releases/download/",
		"limit_except GET { deny all; }",
	} {
		if !strings.Contains(nasConf, want) {
			t.Errorf("nas-origin-nginx.conf missing required directive %q", want)
		}
	}

	// 4. NAS sync script must be parameterized (no hardcoded public IP), locked
	// with flock, verify SHA256SUMS, and default to keeping 5 releases.
	syncScript := readMirrorFile("sync-nas-from-mirror.sh")
	for _, want := range []string{
		"DESKPEER_MIRROR_BASE_URL",
		"DESKPEER_NAS_ROOT",
		`DESKPEER_NAS_KEEP_TAGS:-5`,
		"flock -n",
		"sha256sum -c SHA256SUMS",
	} {
		if !strings.Contains(syncScript, want) {
			t.Errorf("sync-nas-from-mirror.sh missing required contract %q", want)
		}
	}

	// 5. No hardcoded public IPv4 addresses or personal phone numbers anywhere in deploy/mirror/.
	ipPattern := regexp.MustCompile(`\b(?:[0-9]{1,3}\.){3}[0-9]{1,3}\b`)
	allowedIPs := map[string]bool{
		"127.0.0.1": true,
		"0.0.0.0":   true,
	}
	phonePattern := regexp.MustCompile(`\b1[3-9][0-9]{9}\b`)

	entries, err := os.ReadDir(mirrorDir)
	if err != nil {
		t.Fatalf("readdir deploy/mirror: %v", err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		text := readMirrorFile(entry.Name())
		for _, ip := range ipPattern.FindAllString(text, -1) {
			if !allowedIPs[ip] {
				t.Errorf("deploy/mirror/%s contains non-loopback IP %q; use <mirror-host> placeholder or env var", entry.Name(), ip)
			}
		}
		if m := phonePattern.FindString(text); m != "" {
			t.Errorf("deploy/mirror/%s contains personal phone number %q; sanitize before committing", entry.Name(), m)
		}
	}
}

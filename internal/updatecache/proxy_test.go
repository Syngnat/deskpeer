package updatecache

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestProxyConfigNormalizeAndValidate(t *testing.T) {
	urlCfg := ProxyConfig{
		Mode:    "MANUAL",
		Address: "socks5h://alice:s3cr3t@127.0.0.1:1080/",
	}.Normalize()
	if urlCfg.Mode != ProxyModeManual || urlCfg.Scheme != ProxySchemeSOCKS5 ||
		urlCfg.Address != "127.0.0.1:1080" || urlCfg.Username != "alice" || urlCfg.Password != "s3cr3t" {
		t.Fatalf("unexpected normalized URL config: %+v", urlCfg)
	}
	if err := urlCfg.Validate(); err != nil {
		t.Fatalf("Validate(valid socks5): %v", err)
	}
	if summary := urlCfg.DisplaySummary(); summary != "socks5://127.0.0.1:1080" || strings.Contains(summary, "s3cr3t") {
		t.Fatalf("DisplaySummary leaked credentials or wrong format: %q", summary)
	}

	ipv6Cfg := ProxyConfig{Mode: ProxyModeManual, Scheme: ProxySchemeHTTP, Address: "[::1]:7890"}
	if err := ipv6Cfg.Validate(); err != nil {
		t.Fatalf("Validate(ipv6): %v", err)
	}

	for _, bad := range []ProxyConfig{
		{Mode: ProxyModeManual, Scheme: ProxySchemeHTTP, Address: ""},
		{Mode: ProxyModeManual, Scheme: ProxySchemeHTTP, Address: "127.0.0.1"},
		{Mode: ProxyModeManual, Scheme: ProxySchemeHTTP, Address: "127.0.0.1:0"},
		{Mode: ProxyModeManual, Scheme: ProxySchemeHTTP, Address: "127.0.0.1:70000"},
		{Mode: ProxyModeManual, Scheme: ProxySchemeHTTP, Address: "127.0.0.1:7890/path"},
		{Mode: ProxyModeManual, Scheme: ProxySchemeHTTP, Address: "bad host:7890"},
	} {
		if err := bad.Validate(); err == nil {
			t.Fatalf("expected Validate error for %+v", bad)
		}
	}
}

func TestResumableSourceManualProxyLiveSwitchAndRedaction(t *testing.T) {
	const wantBody = `{"version":"0.0.65"}`
	const proxyUser = "deskuser"
	const proxyPass = "SuperSecretPass!"
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte(proxyUser+":"+proxyPass))

	var originHits atomic.Int32
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		originHits.Add(1)
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write([]byte(wantBody))
		}
	}))
	defer origin.Close()

	var proxyHits atomic.Int32
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHits.Add(1)
		if got := r.Header.Get("Proxy-Authorization"); got != wantAuth {
			w.WriteHeader(http.StatusProxyAuthRequired)
			return
		}
		targetReq, err := http.NewRequestWithContext(r.Context(), r.Method, r.RequestURI, nil)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		resp, err := http.DefaultTransport.RoundTrip(targetReq)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		w.WriteHeader(resp.StatusCode)
		if r.Method != http.MethodHead {
			_, _ = io.Copy(w, resp.Body)
		}
	}))
	defer proxySrv.Close()

	proxyAddr := strings.TrimPrefix(proxySrv.URL, "http://")
	manualCfg := ProxyConfig{
		Mode:     ProxyModeManual,
		Scheme:   ProxySchemeHTTP,
		Address:  proxyAddr,
		Username: proxyUser,
		Password: proxyPass,
	}

	// 1. TestProxy routes through manual HTTP proxy with auth.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	rtt, err := TestProxy(ctx, manualCfg, origin.URL)
	if err != nil {
		t.Fatalf("TestProxy via manual HTTP proxy failed: %v", err)
	}
	// On Windows, fast loopback round-trips can complete within a single
	// system timer tick and report rtt == 0; only reject negative durations.
	if rtt < 0 || proxyHits.Load() < 1 || originHits.Load() < 1 {
		t.Fatalf("expected proxy & origin hits, got rtt=%v proxyHits=%d originHits=%d", rtt, proxyHits.Load(), originHits.Load())
	}

	// 2. ResumableSource uses manual proxy initially, then switches live to Direct.
	src := NewResumableSource(Options{
		ManifestURL:      origin.URL,
		CacheDir:         t.TempDir(),
		Proxy:            manualCfg,
		DisableAutoRetry: true,
	})
	rc, err := src.Manifest(ctx, false)
	if err != nil {
		t.Fatalf("Manifest via proxy failed: %v", err)
	}
	gotBytes, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(gotBytes) != wantBody {
		t.Fatalf("Manifest body = %q, want %q", string(gotBytes), wantBody)
	}
	hitsBeforeDirect := proxyHits.Load()

	if err := src.SetProxy(ProxyConfig{Mode: ProxyModeDirect}); err != nil {
		t.Fatalf("SetProxy(direct): %v", err)
	}
	rc2, err := src.Manifest(ctx, false)
	if err != nil {
		t.Fatalf("Manifest after switching to direct failed: %v", err)
	}
	_ = rc2.Close()
	if proxyHits.Load() != hitsBeforeDirect {
		t.Fatalf("direct mode unexpectedly hit proxy (before=%d after=%d)", hitsBeforeDirect, proxyHits.Load())
	}

	// 3. Failed proxy test must redact password from returned error.
	badCfg := ProxyConfig{
		Mode:     ProxyModeManual,
		Scheme:   ProxySchemeHTTP,
		Address:  "127.0.0.1:1",
		Username: proxyUser,
		Password: proxyPass,
	}
	_, err = TestProxy(ctx, badCfg, origin.URL)
	if err == nil {
		t.Fatal("expected error for unreachable proxy port")
	}
	if strings.Contains(err.Error(), proxyPass) {
		t.Fatalf("TestProxy error leaked password: %v", err)
	}
}

func TestSetSystemProxyFuncDefaultsToEnvAndRestores(t *testing.T) {
	t.Cleanup(func() { SetSystemProxyFunc(nil) })

	SetSystemProxyFunc(nil)
	fn, err := ProxyFunc(ProxyConfig{Mode: ProxyModeSystem})
	if err != nil {
		t.Fatalf("ProxyFunc(system): %v", err)
	}
	req, _ := http.NewRequest(http.MethodGet, "http://example.com/manifest.json", nil)
	wantDefault, wantErr := http.ProxyFromEnvironment(req)
	got, err := fn(req)
	if (err == nil) != (wantErr == nil) || (got == nil) != (wantDefault == nil) || (got != nil && got.String() != wantDefault.String()) {
		t.Fatalf("default system proxy = (%v, %v), want http.ProxyFromEnvironment (%v, %v)", got, err, wantDefault, wantErr)
	}

	var calls atomic.Int32
	SetSystemProxyFunc(func(r *http.Request) (*url.URL, error) {
		calls.Add(1)
		return url.Parse("http://127.0.0.1:9900")
	})
	// Same URL must immediately observe the new resolver (not stale 60s cache)
	// and cache subsequent hits within the same generation.
	got, err = fn(req)
	if err != nil || got == nil || got.Host != "127.0.0.1:9900" || calls.Load() != 1 {
		t.Fatalf("injected system proxy = (%v, %v, calls=%d), want 127.0.0.1:9900 / 1", got, err, calls.Load())
	}
	got, err = fn(req)
	if err != nil || got == nil || got.Host != "127.0.0.1:9900" || calls.Load() != 1 {
		t.Fatalf("cached injected system proxy = (%v, %v, calls=%d), want 127.0.0.1:9900 / 1", got, err, calls.Load())
	}

	SetSystemProxyFunc(nil)
	got, err = fn(req)
	if (err == nil) != (wantErr == nil) || (got == nil) != (wantDefault == nil) || (got != nil && got.String() != wantDefault.String()) || calls.Load() != 1 {
		t.Fatalf("restored system proxy = (%v, %v, calls=%d), want (%v, %v, calls=1)", got, err, calls.Load(), wantDefault, wantErr)
	}
}

package updatecache

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	ProxyModeSystem = "system"
	ProxyModeDirect = "direct"
	ProxyModeManual = "manual"

	ProxySchemeHTTP   = "http"
	ProxySchemeHTTPS  = "https"
	ProxySchemeSOCKS5 = "socks5"
)

// ProxyConfig stores per-device proxy settings used exclusively for update
// manifest checks and installer/asset downloads (never for signaling or media).
type ProxyConfig struct {
	Mode     string `json:"mode,omitempty"`
	Scheme   string `json:"scheme,omitempty"`
	Address  string `json:"address,omitempty"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
}

// DefaultProxyConfig returns the default system-proxy configuration.
func DefaultProxyConfig() ProxyConfig {
	return ProxyConfig{
		Mode:   ProxyModeSystem,
		Scheme: ProxySchemeHTTP,
	}
}

// Normalize canonicalizes mode, scheme, and optional URL-formatted address input.
func (c ProxyConfig) Normalize() ProxyConfig {
	out := ProxyConfig{
		Mode:     strings.ToLower(strings.TrimSpace(c.Mode)),
		Scheme:   strings.ToLower(strings.TrimSpace(c.Scheme)),
		Address:  strings.TrimSpace(c.Address),
		Username: strings.TrimSpace(c.Username),
		Password: c.Password,
	}
	switch out.Mode {
	case ProxyModeDirect, ProxyModeManual, ProxyModeSystem:
	default:
		out.Mode = ProxyModeSystem
	}

	if strings.Contains(out.Address, "://") {
		if parsed, err := url.Parse(out.Address); err == nil && parsed.Host != "" {
			if s := normalizeProxyScheme(parsed.Scheme); s != "" {
				out.Scheme = s
			}
			out.Address = parsed.Host
			if parsed.User != nil {
				if out.Username == "" {
					out.Username = parsed.User.Username()
				}
				if out.Password == "" {
					if pw, ok := parsed.User.Password(); ok {
						out.Password = pw
					}
				}
			}
		}
	}
	out.Address = strings.TrimSuffix(out.Address, "/")

	if s := normalizeProxyScheme(out.Scheme); s != "" {
		out.Scheme = s
	} else {
		out.Scheme = ProxySchemeHTTP
	}
	return out
}

func normalizeProxyScheme(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "http":
		return ProxySchemeHTTP
	case "https":
		return ProxySchemeHTTPS
	case "socks5", "socks5h", "socks":
		return ProxySchemeSOCKS5
	default:
		return ""
	}
}

// Validate checks that a manual proxy configuration has a supported scheme,
// valid host, and valid TCP port (1-65535).
func (c ProxyConfig) Validate() error {
	norm := c.Normalize()
	if norm.Mode != ProxyModeManual {
		return nil
	}
	if norm.Address == "" {
		return errors.New("proxy address is required (e.g. 127.0.0.1:7890)")
	}
	if strings.ContainsAny(norm.Address, " \t\r\n/@\\") {
		return errors.New("proxy address must be host:port without spaces or paths")
	}
	host, portStr, err := net.SplitHostPort(norm.Address)
	if err != nil {
		return errors.New("proxy address must be in host:port format (e.g. 127.0.0.1:7890)")
	}
	host = strings.TrimSpace(host)
	if host == "" {
		return errors.New("proxy host is required")
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return errors.New("proxy port must be between 1 and 65535")
	}
	if normalizeProxyScheme(norm.Scheme) == "" {
		return fmt.Errorf("unsupported proxy protocol %q", norm.Scheme)
	}
	return nil
}

// ProxyURL builds the *url.URL for a validated manual proxy configuration.
// Returns (nil, nil) for system or direct modes.
func (c ProxyConfig) ProxyURL() (*url.URL, error) {
	norm := c.Normalize()
	if norm.Mode != ProxyModeManual {
		return nil, nil
	}
	if err := norm.Validate(); err != nil {
		return nil, err
	}
	u := &url.URL{
		Scheme: norm.Scheme,
		Host:   norm.Address,
	}
	if norm.Username != "" || norm.Password != "" {
		u.User = url.UserPassword(norm.Username, norm.Password)
	}
	return u, nil
}

// DisplaySummary returns a credential-free display label for UI badges/logs.
func (c ProxyConfig) DisplaySummary() string {
	norm := c.Normalize()
	if norm.Mode != ProxyModeManual || norm.Address == "" {
		return norm.Mode
	}
	return norm.Scheme + "://" + norm.Address
}

// ProxyFunc resolves ProxyConfig into an http.Transport.Proxy callback.
// For ProxyModeDirect it returns (nil, nil) so Go connects directly without
// inspecting environment or OS proxy settings.
func ProxyFunc(cfg ProxyConfig) (func(*http.Request) (*url.URL, error), error) {
	norm := cfg.Normalize()
	switch norm.Mode {
	case ProxyModeDirect:
		return nil, nil
	case ProxyModeManual:
		u, err := norm.ProxyURL()
		if err != nil {
			return nil, err
		}
		return http.ProxyURL(u), nil
	default:
		return newCachedProxyFunc(resolveSystemProxy, defaultProxyCacheTTL), nil
	}
}

func newBulkDownloadTransportWithProxy(cfg ProxyConfig) (*http.Transport, error) {
	proxyFn, err := ProxyFunc(cfg)
	if err != nil {
		return nil, err
	}
	dialer := &net.Dialer{
		Timeout:       defaultDialTimeout,
		KeepAlive:     15 * time.Second,
		FallbackDelay: 250 * time.Millisecond,
	}
	return &http.Transport{
		Proxy:                 proxyFn,
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     false,
		TLSNextProto:          make(map[string]func(string, *tls.Conn) http.RoundTripper),
		MaxIdleConns:          maxConcurrency * 2,
		MaxIdleConnsPerHost:   maxConcurrency,
		MaxConnsPerHost:       maxConcurrency,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   defaultTLSHandshake,
		ResponseHeaderTimeout: defaultHeaderTimeout,
		ExpectContinueTimeout: 1 * time.Second,
		ReadBufferSize:        diskBufferSize,
		WriteBufferSize:       64 << 10,
	}, nil
}

// TestProxy verifies connectivity to the update manifest endpoint using cfg.
// Credentials are always redacted from any returned error string.
func TestProxy(ctx context.Context, cfg ProxyConfig, testURL string) (time.Duration, error) {
	norm := cfg.Normalize()
	if err := norm.Validate(); err != nil {
		return 0, err
	}
	target := strings.TrimSpace(testURL)
	if target == "" {
		target = DefaultManifestURL(DefaultUpdatesRepo, runtime.GOOS, runtime.GOARCH)
	}
	if err := validateUpdateURL(target); err != nil {
		return 0, err
	}
	proxyFn, err := ProxyFunc(norm)
	if err != nil {
		return 0, err
	}
	dialer := &net.Dialer{Timeout: 8 * time.Second}
	tr := &http.Transport{
		Proxy:                 proxyFn,
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     false,
		TLSNextProto:          make(map[string]func(string, *tls.Conn) http.RoundTripper),
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 8 * time.Second,
	}
	defer tr.CloseIdleConnections()

	client := &http.Client{
		Transport: tr,
		Timeout:   10 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return fmt.Errorf("%w: stopped after %d redirects", errInsecureURL, maxRedirects)
			}
			return validateUpdateURL(req.URL.String())
		},
	}

	probe := func(method string, addRange bool) (*http.Response, time.Duration, error) {
		req, err := http.NewRequestWithContext(ctx, method, target, nil)
		if err != nil {
			return nil, 0, err
		}
		req.Header.Set("User-Agent", defaultUserAgent)
		if addRange {
			req.Header.Set("Range", "bytes=0-0")
		}
		start := time.Now()
		resp, err := client.Do(req)
		return resp, time.Since(start), err
	}

	resp, rtt, err := probe(http.MethodHead, false)
	if err == nil && resp.StatusCode == http.StatusMethodNotAllowed {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		resp, rtt, err = probe(http.MethodGet, true)
	}
	if err != nil {
		return 0, sanitizeProxyError(err, norm)
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()
	if resp.StatusCode >= 400 {
		return rtt, fmt.Errorf("HTTP %d from update server", resp.StatusCode)
	}
	return rtt, nil
}

func sanitizeProxyError(err error, cfg ProxyConfig) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if cfg.Password != "" {
		msg = strings.ReplaceAll(msg, cfg.Password, "***")
		if escaped := url.QueryEscape(cfg.Password); escaped != "" {
			msg = strings.ReplaceAll(msg, escaped, "***")
		}
	}
	if cfg.Username != "" && cfg.Password != "" {
		if u, uErr := cfg.ProxyURL(); uErr == nil && u != nil {
			msg = strings.ReplaceAll(msg, u.String(), u.Redacted())
		}
	}
	return errors.New(msg)
}

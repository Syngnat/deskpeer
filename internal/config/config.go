package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Dev                    bool
	Listen                 string
	DatabasePath           string
	PublicURL              string
	TLSCert                string
	TLSKey                 string
	TURNSecret             string
	DataKey                string
	STUNURLs               []string
	STUNListenAddrs        []string
	STUNAltListen          string
	TURNURLs               []string
	TURNLabels             map[string]string
	TURNMaxKbps            map[string]int
	TCPRelayMux            bool
	TCPRelayListen         string
	TCPRelayTLSCert        string
	TCPRelayTLSKey         string
	TCPRelayPublicIP       string
	TCPRelayMaxKbps        int
	TCPRelayRealm          string
	AccessTTL              time.Duration
	RefreshTTL             time.Duration
	EnrollmentTTL          time.Duration
	TURNTTL                time.Duration
	RegistrationOpen       bool
	TrustCloudflareProxy   bool
	TrustedProxies         []string
	SMTPHost               string
	SMTPPort               int
	SMTPUsername           string
	SMTPPassword           string
	SMTPFrom               string
	SMTPTimeout            time.Duration
	SMTPInsecureSkipVerify bool
}

type RelayConfig struct {
	Dev        bool
	Listen     string
	TURNSecret string
	TLSCert    string
	TLSKey     string
	PublicIP   string
	PublicURL  string
	MaxKbps    int
	Realm      string
}

func Load() (Config, error) {
	tcpRelayMaxKbps, err := envNonNegativeInt("DESKPEER_TCP_RELAY_MAX_KBPS", 0)
	if err != nil {
		return Config{}, err
	}
	smtpPort, err := envNonNegativeInt("DESKPEER_SMTP_PORT", 587)
	if err != nil {
		return Config{}, err
	}
	turnURLsEnvSet := strings.TrimSpace(os.Getenv("DESKPEER_TURN_URLS")) != ""
	cfg := Config{
		Dev:                    envBool("DESKPEER_DEV", false),
		Listen:                 envString("DESKPEER_LISTEN", "127.0.0.1:8080"),
		DatabasePath:           envString("DESKPEER_DB", "./data/deskpeer.db"),
		PublicURL:              strings.TrimRight(envString("DESKPEER_PUBLIC_URL", ""), "/"),
		TLSCert:                envString("DESKPEER_TLS_CERT", ""),
		TLSKey:                 envString("DESKPEER_TLS_KEY", ""),
		TURNSecret:             envString("DESKPEER_TURN_SECRET", ""),
		DataKey:                envString("DESKPEER_DATA_KEY", ""),
		STUNURLs:               splitList(envString("DESKPEER_STUN_URLS", "stun:stun.syngnat.top:3478")),
		STUNListenAddrs:        splitList(envString("DESKPEER_STUN_LISTEN", "")),
		STUNAltListen:          envString("DESKPEER_STUN_ALT_LISTEN", ""),
		TURNURLs:               splitList(envString("DESKPEER_TURN_URLS", "turn:turn.syngnat.top:3478?transport=udp,turn:turn.syngnat.top:3478?transport=tcp,turns:turn.syngnat.top:5349?transport=tcp")),
		TURNLabels:             parseTURNLabels(envString("DESKPEER_TURN_LABELS", "")),
		TURNMaxKbps:            parseTURNMaxKbps(envString("DESKPEER_TURN_MAX_KBPS", "")),
		TCPRelayMux:            envBool("DESKPEER_TCP_RELAY_MUX", false),
		TCPRelayListen:         envString("DESKPEER_TCP_RELAY_LISTEN", ""),
		TCPRelayTLSCert:        envString("DESKPEER_TCP_RELAY_TLS_CERT", ""),
		TCPRelayTLSKey:         envString("DESKPEER_TCP_RELAY_TLS_KEY", ""),
		TCPRelayPublicIP:       envString("DESKPEER_TCP_RELAY_PUBLIC_IP", ""),
		TCPRelayMaxKbps:        tcpRelayMaxKbps,
		TCPRelayRealm:          envString("DESKPEER_TCP_RELAY_REALM", "deskpeer"),
		AccessTTL:              envDuration("DESKPEER_ACCESS_TTL", 15*time.Minute),
		RefreshTTL:             envDuration("DESKPEER_REFRESH_TTL", 30*24*time.Hour),
		EnrollmentTTL:          envDuration("DESKPEER_ENROLLMENT_TTL", 10*time.Minute),
		TURNTTL:                envDuration("DESKPEER_TURN_TTL", 12*time.Hour),
		RegistrationOpen:       envBool("DESKPEER_REGISTRATION_OPEN", true),
		TrustCloudflareProxy:   envBool("DESKPEER_TRUST_CF_PROXY", false),
		TrustedProxies:         splitList(envString("DESKPEER_TRUSTED_PROXIES", "")),
		SMTPHost:               strings.TrimSpace(envString("DESKPEER_SMTP_HOST", "")),
		SMTPPort:               smtpPort,
		SMTPUsername:           strings.TrimSpace(envString("DESKPEER_SMTP_USERNAME", "")),
		SMTPPassword:           envString("DESKPEER_SMTP_PASSWORD", ""),
		SMTPFrom:               strings.TrimSpace(envString("DESKPEER_SMTP_FROM", "")),
		SMTPTimeout:            envDuration("DESKPEER_SMTP_TIMEOUT", 15*time.Second),
		SMTPInsecureSkipVerify: envBool("DESKPEER_SMTP_INSECURE_SKIP_VERIFY", false),
	}
	if cfg.SMTPHost != "" {
		if cfg.SMTPPort <= 0 || cfg.SMTPPort > 65535 {
			return Config{}, errors.New("DESKPEER_SMTP_PORT must be between 1 and 65535")
		}
		if cfg.SMTPFrom == "" {
			cfg.SMTPFrom = cfg.SMTPUsername
		}
		if cfg.SMTPFrom == "" {
			return Config{}, errors.New("DESKPEER_SMTP_FROM (or DESKPEER_SMTP_USERNAME) is required when DESKPEER_SMTP_HOST is set")
		}
		if cfg.SMTPTimeout <= 0 {
			cfg.SMTPTimeout = 15 * time.Second
		}
	}
	if cfg.PublicURL == "" {
		if cfg.TLSCert != "" {
			cfg.PublicURL = "https://" + cfg.Listen
		} else {
			cfg.PublicURL = "http://" + cfg.Listen
		}
	}
	if cfg.Dev && cfg.TURNSecret == "" {
		cfg.TURNSecret = "deskpeer-dev-turn-secret-change-me"
	}
	if cfg.TURNSecret == "" {
		return Config{}, errors.New("DESKPEER_TURN_SECRET is required outside development mode")
	}
	if cfg.TLSCert != "" || cfg.TLSKey != "" {
		if cfg.TLSCert == "" || cfg.TLSKey == "" {
			return Config{}, errors.New("both DESKPEER_TLS_CERT and DESKPEER_TLS_KEY are required for TLS")
		}
	}
	if cfg.TCPRelayTLSCert != "" || cfg.TCPRelayTLSKey != "" {
		if cfg.TCPRelayTLSCert == "" || cfg.TCPRelayTLSKey == "" {
			return Config{}, errors.New("both DESKPEER_TCP_RELAY_TLS_CERT and DESKPEER_TCP_RELAY_TLS_KEY are required for TCP relay TLS")
		}
	}
	if !turnURLsEnvSet && (cfg.TCPRelayMux || cfg.TCPRelayListen != "") {
		if derived := deriveTCPRelayTURNURLs(cfg); len(derived) > 0 {
			cfg.TURNURLs = derived
		}
	}
	if len(cfg.TURNURLs) == 0 {
		return Config{}, errors.New("DESKPEER_TURN_URLS must contain at least one URL")
	}
	if cfg.AccessTTL <= 0 || cfg.RefreshTTL <= 0 || cfg.EnrollmentTTL <= 0 || cfg.TURNTTL <= 0 {
		return Config{}, errors.New("token TTLs must be positive")
	}
	return cfg, nil
}

// LoadRelay loads standalone configuration for `deskpeer-server relay` without
// requiring SQLite database or control-plane settings.
func LoadRelay() (RelayConfig, error) {
	maxKbps, err := envNonNegativeInt("DESKPEER_TCP_RELAY_MAX_KBPS", 0)
	if err != nil {
		return RelayConfig{}, err
	}
	cfg := RelayConfig{
		Dev:        envBool("DESKPEER_DEV", false),
		Listen:     envString("DESKPEER_TCP_RELAY_LISTEN", ":3478"),
		TURNSecret: envString("DESKPEER_TURN_SECRET", ""),
		TLSCert:    envString("DESKPEER_TCP_RELAY_TLS_CERT", ""),
		TLSKey:     envString("DESKPEER_TCP_RELAY_TLS_KEY", ""),
		PublicIP:   envString("DESKPEER_TCP_RELAY_PUBLIC_IP", ""),
		PublicURL:  strings.TrimRight(envString("DESKPEER_PUBLIC_URL", ""), "/"),
		MaxKbps:    maxKbps,
		Realm:      envString("DESKPEER_TCP_RELAY_REALM", "deskpeer"),
	}
	if cfg.Dev && cfg.TURNSecret == "" {
		cfg.TURNSecret = "deskpeer-dev-turn-secret-change-me"
	}
	if cfg.TURNSecret == "" {
		return RelayConfig{}, errors.New("DESKPEER_TURN_SECRET is required outside development mode")
	}
	if cfg.TLSCert != "" || cfg.TLSKey != "" {
		if cfg.TLSCert == "" || cfg.TLSKey == "" {
			return RelayConfig{}, errors.New("both DESKPEER_TCP_RELAY_TLS_CERT and DESKPEER_TCP_RELAY_TLS_KEY are required for TCP relay TLS")
		}
	}
	return cfg, nil
}

func (c Config) TLSConfigured() bool {
	return c.TLSCert != "" && c.TLSKey != ""
}

func (c Config) SMTPConfigured() bool {
	return strings.TrimSpace(c.SMTPHost) != "" && strings.TrimSpace(c.SMTPFrom) != ""
}

func (c Config) TCPRelayTLSConfigured() bool {
	return c.TCPRelayTLSCert != "" && c.TCPRelayTLSKey != ""
}

func (c RelayConfig) TLSConfigured() bool {
	return c.TLSCert != "" && c.TLSKey != ""
}

// EffectiveDataKey returns the secret material used to derive encryption keys
// for encrypted-at-rest account records such as custom STUN/TURN secrets.
func (c Config) EffectiveDataKey() string {
	if strings.TrimSpace(c.DataKey) != "" {
		return c.DataKey
	}
	return c.TURNSecret
}

// EffectiveSTUNListenAddrs returns deduplicated non-empty UDP STUN listen addresses
// combining DESKPEER_STUN_LISTEN and legacy DESKPEER_STUN_ALT_LISTEN in order.
func (c Config) EffectiveSTUNListenAddrs() []string {
	seen := make(map[string]struct{}, len(c.STUNListenAddrs)+1)
	out := make([]string, 0, len(c.STUNListenAddrs)+1)
	add := func(raw string) {
		addr := strings.TrimSpace(raw)
		if addr == "" {
			return
		}
		if _, ok := seen[addr]; ok {
			return
		}
		seen[addr] = struct{}{}
		out = append(out, addr)
	}
	for _, addr := range c.STUNListenAddrs {
		add(addr)
	}
	add(c.STUNAltListen)
	return out
}

func envString(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

func envBool(name string, fallback bool) bool {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func envDuration(name string, fallback time.Duration) time.Duration {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func envNonNegativeInt(name string, fallback int) (int, error) {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < 0 {
		return 0, fmt.Errorf("%s must be a non-negative integer", name)
	}
	return parsed, nil
}

func deriveTCPRelayTURNURLs(cfg Config) []string {
	var out []string
	seen := make(map[string]struct{}, 2)
	add := func(u string) {
		if u == "" {
			return
		}
		if _, ok := seen[u]; ok {
			return
		}
		seen[u] = struct{}{}
		out = append(out, u)
	}

	pubHost, pubPort, pubScheme := parsePublicURLParts(cfg.PublicURL)
	explicitHost := strings.Trim(strings.TrimSpace(cfg.TCPRelayPublicIP), "[]")

	if cfg.TCPRelayMux {
		host := pubHost
		if isWildcardHost(host) && !isWildcardHost(explicitHost) {
			host = explicitHost
		}
		port := pubPort
		if port == "" {
			if _, listenPort, err := net.SplitHostPort(cfg.Listen); err == nil {
				port = listenPort
			}
		}
		if !isWildcardHost(host) && port != "" {
			scheme := "turn"
			if cfg.TLSConfigured() || pubScheme == "https" {
				scheme = "turns"
			}
			add(fmt.Sprintf("%s:%s?transport=tcp", scheme, net.JoinHostPort(host, port)))
		}
	}

	if cfg.TCPRelayListen != "" {
		listenHost, port, err := net.SplitHostPort(cfg.TCPRelayListen)
		if err == nil && port != "" {
			host := explicitHost
			if isWildcardHost(host) && !isWildcardHost(pubHost) {
				host = pubHost
			}
			if isWildcardHost(host) && !isWildcardHost(listenHost) {
				host = strings.Trim(strings.TrimSpace(listenHost), "[]")
			}
			if !isWildcardHost(host) {
				scheme := "turn"
				if cfg.TCPRelayTLSConfigured() {
					scheme = "turns"
				}
				add(fmt.Sprintf("%s:%s?transport=tcp", scheme, net.JoinHostPort(host, port)))
			}
		}
	}

	return out
}

func parsePublicURLParts(raw string) (host, port, scheme string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", ""
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", "", ""
	}
	scheme = strings.ToLower(u.Scheme)
	host = strings.Trim(strings.TrimSpace(u.Hostname()), "[]")
	port = u.Port()
	if port == "" {
		switch scheme {
		case "https":
			port = "443"
		case "http":
			port = "80"
		}
	}
	return host, port, scheme
}

func isWildcardHost(host string) bool {
	h := strings.Trim(strings.TrimSpace(host), "[]")
	return h == "" || h == "0.0.0.0" || h == "::"
}

func splitList(value string) []string {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// parseTURNLabels parses comma-separated "host=label" entries into a lowercase-keyed map.
func parseTURNLabels(value string) map[string]string {
	parts := splitList(value)
	if len(parts) == 0 {
		return nil
	}
	out := make(map[string]string, len(parts))
	for _, part := range parts {
		rawHost, rawLabel, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		host := strings.ToLower(strings.TrimSpace(strings.Trim(rawHost, "[]")))
		label := strings.TrimSpace(rawLabel)
		if host == "" || label == "" {
			continue
		}
		out[host] = label
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// parseTURNMaxKbps parses comma-separated "host=kbps" entries into a lowercase-keyed map.
func parseTURNMaxKbps(value string) map[string]int {
	parts := splitList(value)
	if len(parts) == 0 {
		return nil
	}
	out := make(map[string]int, len(parts))
	for _, part := range parts {
		rawHost, rawVal, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		host := strings.ToLower(strings.TrimSpace(strings.Trim(rawHost, "[]")))
		kbps, err := strconv.Atoi(strings.TrimSpace(rawVal))
		if host == "" || err != nil || kbps < 1000 || kbps > 1_000_000 {
			continue
		}
		out[host] = kbps
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (c Config) String() string {
	return fmt.Sprintf("listen=%s db=%s tls=%t turn_urls=%d", c.Listen, c.DatabasePath, c.TLSConfigured(), len(c.TURNURLs))
}

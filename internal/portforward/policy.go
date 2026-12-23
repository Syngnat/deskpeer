package portforward

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultMaxListeners = 32
	DefaultMaxStreams   = 256
	DefaultDialTimeout  = 10 * time.Second
)

// HostPolicy governs what TCP connections and listeners a host agent permits.
type HostPolicy struct {
	Enabled         bool
	LoopbackOnly    bool
	AllowReverse    bool
	AllowReverseLAN bool
	MaxListeners    int
	MaxStreams      int
	DialTimeout     time.Duration
}

func DefaultHostPolicy() HostPolicy {
	return HostPolicy{
		Enabled:         true,
		LoopbackOnly:    false,
		AllowReverse:    true,
		AllowReverseLAN: true,
		MaxListeners:    DefaultMaxListeners,
		MaxStreams:      DefaultMaxStreams,
		DialTimeout:     DefaultDialTimeout,
	}
}

func (p HostPolicy) Normalized() HostPolicy {
	if p.MaxListeners <= 0 {
		p.MaxListeners = DefaultMaxListeners
	}
	if p.MaxStreams <= 0 {
		p.MaxStreams = DefaultMaxStreams
	}
	if p.DialTimeout <= 0 {
		p.DialTimeout = DefaultDialTimeout
	}
	if p.LoopbackOnly {
		p.AllowReverseLAN = false
	}
	return p
}

func (p HostPolicy) Capabilities() HostCapabilities {
	n := p.Normalized()
	return HostCapabilities{
		Enabled:         n.Enabled,
		LoopbackOnly:    n.LoopbackOnly,
		AllowReverse:    n.Enabled && n.AllowReverse,
		AllowReverseLAN: n.Enabled && n.AllowReverse && n.AllowReverseLAN && !n.LoopbackOnly,
		MaxListeners:    n.MaxListeners,
		MaxStreams:      n.MaxStreams,
	}
}

type PolicyError struct {
	Code    string
	Message string
}

func (e *PolicyError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

// ResolveAndValidateDialTarget validates host:port against policy and returns
// a resolved numeric IP:port literal so DNS rebinding cannot bypass LoopbackOnly.
func ResolveAndValidateDialTarget(ctx context.Context, resolver *net.Resolver, policy HostPolicy, host string, port int) (string, error) {
	policy = policy.Normalized()
	if !policy.Enabled {
		return "", &PolicyError{Code: ErrCodeDisabled, Message: "Port forwarding is disabled on the remote device."}
	}
	if port < 1 || port > 65535 {
		return "", &PolicyError{Code: ErrCodeInvalidRule, Message: fmt.Sprintf("Invalid target port %d.", port)}
	}
	cleanHost := NormalizeHost(host, "127.0.0.1")
	if strings.ContainsAny(cleanHost, " \t\r\n/\\") {
		return "", &PolicyError{Code: ErrCodeInvalidRule, Message: fmt.Sprintf("Invalid target host %q.", host)}
	}
	if ip := net.ParseIP(cleanHost); ip != nil {
		if policy.LoopbackOnly && !ip.IsLoopback() {
			return "", &PolicyError{
				Code:    ErrCodeLoopbackOnly,
				Message: "Remote host restricts port forwarding to 127.0.0.1 (loopback only).",
			}
		}
		if isUnspecifiedIP(ip) {
			return "", &PolicyError{
				Code:    ErrCodeInvalidRule,
				Message: "Target address cannot be an unspecified wildcard address.",
			}
		}
		return net.JoinHostPort(ip.String(), strconv.Itoa(port)), nil
	}

	if resolver == nil {
		resolver = net.DefaultResolver
	}
	ips, err := resolver.LookupIPAddr(ctx, cleanHost)
	if err != nil || len(ips) == 0 {
		if err == nil {
			err = errors.New("no IP addresses found")
		}
		return "", &PolicyError{Code: ErrCodeDialFailed, Message: fmt.Sprintf("Resolve %s failed: %v", cleanHost, err)}
	}
	for _, ipa := range ips {
		if isUnspecifiedIP(ipa.IP) {
			return "", &PolicyError{
				Code:    ErrCodeInvalidRule,
				Message: "Target address cannot resolve to an unspecified wildcard address.",
			}
		}
	}
	if policy.LoopbackOnly {
		for _, ipa := range ips {
			if !ipa.IP.IsLoopback() {
				return "", &PolicyError{
					Code:    ErrCodeLoopbackOnly,
					Message: "Remote host restricts port forwarding to 127.0.0.1 (loopback only).",
				}
			}
		}
	}
	chosen := ips[0].IP
	for _, ipa := range ips {
		if v4 := ipa.IP.To4(); v4 != nil {
			chosen = v4
			break
		}
	}
	return net.JoinHostPort(chosen.String(), strconv.Itoa(port)), nil
}

// ValidateReverseBind validates a requested reverse listen address on the host.
func ValidateReverseBind(policy HostPolicy, bindHost string, bindPort int) (string, error) {
	policy = policy.Normalized()
	if !policy.Enabled {
		return "", &PolicyError{Code: ErrCodeDisabled, Message: "Port forwarding is disabled on the remote device."}
	}
	if !policy.AllowReverse {
		return "", &PolicyError{Code: ErrCodeForbidden, Message: "Reverse port forwarding is not permitted on the remote device."}
	}
	if bindPort < 1 || bindPort > 65535 {
		return "", &PolicyError{Code: ErrCodeInvalidRule, Message: fmt.Sprintf("Invalid remote listen port %d.", bindPort)}
	}
	cleanHost := NormalizeHost(bindHost, "127.0.0.1")
	if strings.EqualFold(cleanHost, "localhost") {
		cleanHost = "127.0.0.1"
	}
	ip := net.ParseIP(cleanHost)
	if ip == nil {
		return "", &PolicyError{Code: ErrCodeInvalidRule, Message: fmt.Sprintf("Reverse listen address %q must be an IP address.", bindHost)}
	}
	if ip.IsLoopback() {
		return net.JoinHostPort(ip.String(), strconv.Itoa(bindPort)), nil
	}
	if policy.LoopbackOnly {
		return "", &PolicyError{
			Code:    ErrCodeLoopbackOnly,
			Message: "Remote host restricts port forwarding to 127.0.0.1 (loopback only).",
		}
	}
	if !policy.AllowReverseLAN {
		return "", &PolicyError{
			Code:    ErrCodeForbidden,
			Message: "Listening on non-loopback interfaces is not permitted for this session.",
		}
	}
	return net.JoinHostPort(ip.String(), strconv.Itoa(bindPort)), nil
}

// IsWildcardBind reports whether host exposes a listener beyond loopback (0.0.0.0 / ::).
func IsWildcardBind(host string) bool {
	h := NormalizeHost(host, "127.0.0.1")
	ip := net.ParseIP(h)
	return ip != nil && isUnspecifiedIP(ip)
}

func isUnspecifiedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		return ip4.Equal(net.IPv4zero)
	}
	return ip.IsUnspecified()
}

// HostListenerAllowed reports whether an existing reverse listener binding
// still satisfies the supplied host policy.
func HostListenerAllowed(policy HostPolicy, bindAddr string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(bindAddr))
	if err != nil {
		return false
	}
	_, err = ValidateReverseBind(policy, host, 1)
	return err == nil
}

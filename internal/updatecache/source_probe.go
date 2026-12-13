package updatecache

import (
	"context"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"
)

// GitHubProbeAddr is the TCP endpoint probed for GitHub release reachability.
const GitHubProbeAddr = "github.com:443"

const defaultSourceProbeTimeout = 3 * time.Second

// SourceProbeResult holds the TCP handshake probe outcome for one update origin.
type SourceProbeResult struct {
	Configured bool
	Reachable  bool
	RTT        time.Duration
	Err        string
}

// SourceProbeSummary holds concurrent TCP probe results for both the official
// mirror and GitHub origin.
type SourceProbeSummary struct {
	Mirror SourceProbeResult
	GitHub SourceProbeResult
}

var probeDialContextFn = func(ctx context.Context, network, addr string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: defaultSourceProbeTimeout}
	return dialer.DialContext(ctx, network, addr)
}

// MirrorDialAddress extracts host:port from a mirror base URL for TCP probing.
func MirrorDialAddress(mirrorBase string) (string, bool) {
	raw := strings.TrimSpace(mirrorBase)
	if raw == "" {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", false
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return "", false
	}
	port := strings.TrimSpace(u.Port())
	if port == "" {
		switch strings.ToLower(strings.TrimSpace(u.Scheme)) {
		case "http":
			port = "80"
		default:
			port = "443"
		}
	}
	return net.JoinHostPort(host, port), true
}

func probeTCPOnce(ctx context.Context, addr string) SourceProbeResult {
	res := SourceProbeResult{Configured: true}
	if ctx == nil {
		ctx = context.Background()
	}
	probeCtx, cancel := context.WithTimeout(ctx, defaultSourceProbeTimeout)
	defer cancel()
	start := time.Now()
	conn, err := probeDialContextFn(probeCtx, "tcp", addr)
	elapsed := time.Since(start)
	if err != nil {
		res.Err = err.Error()
		return res
	}
	_ = conn.Close()
	if elapsed < time.Millisecond {
		elapsed = time.Millisecond
	}
	res.Reachable = true
	res.RTT = elapsed
	return res
}

// ProbeSources measures pure TCP handshake RTT to the Shenzhen mirror (when
// configured) and GitHub in parallel. Empty mirrorBase falls back to the
// build-time DefaultMirrorBase().
func ProbeSources(ctx context.Context, mirrorBase string) SourceProbeSummary {
	if strings.TrimSpace(mirrorBase) == "" {
		mirrorBase = DefaultMirrorBase()
	}
	var out SourceProbeSummary
	mirrorAddr, hasMirror := MirrorDialAddress(mirrorBase)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		out.GitHub = probeTCPOnce(ctx, GitHubProbeAddr)
	}()
	if hasMirror {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out.Mirror = probeTCPOnce(ctx, mirrorAddr)
		}()
	}
	wg.Wait()
	return out
}

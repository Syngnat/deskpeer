package updatecache

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

func TestMirrorDialAddress(t *testing.T) {
	cases := []struct {
		raw    string
		want   string
		wantOK bool
	}{
		{"", "", false},
		{"not a url", "", false},
		{"https://203.0.113.10:8443", "203.0.113.10:8443", true},
		{"https://203.0.113.10:8443/", "203.0.113.10:8443", true},
		{"https://mirror.example.com", "mirror.example.com:443", true},
		{"http://mirror.example.com/base", "mirror.example.com:80", true},
	}
	for _, tc := range cases {
		got, ok := MirrorDialAddress(tc.raw)
		if ok != tc.wantOK || got != tc.want {
			t.Fatalf("MirrorDialAddress(%q) = (%q, %v), want (%q, %v)", tc.raw, got, ok, tc.want, tc.wantOK)
		}
	}
}

func TestProbeSourcesMeasuresMirrorAndGitHubConcurrently(t *testing.T) {
	prev := probeDialContextFn
	t.Cleanup(func() { probeDialContextFn = prev })

	probeDialContextFn = func(ctx context.Context, network, addr string) (net.Conn, error) {
		switch addr {
		case "198.51.100.10:8443":
			time.Sleep(8 * time.Millisecond)
			c1, c2 := net.Pipe()
			_ = c2.Close()
			return c1, nil
		case GitHubProbeAddr:
			time.Sleep(20 * time.Millisecond)
			c1, c2 := net.Pipe()
			_ = c2.Close()
			return c1, nil
		default:
			return nil, errors.New("unexpected addr: " + addr)
		}
	}

	res := ProbeSources(context.Background(), "https://198.51.100.10:8443")
	if !res.Mirror.Configured || !res.Mirror.Reachable || res.Mirror.RTT < 5*time.Millisecond {
		t.Fatalf("unexpected Mirror probe result: %+v", res.Mirror)
	}
	if !res.GitHub.Configured || !res.GitHub.Reachable || res.GitHub.RTT < 15*time.Millisecond {
		t.Fatalf("unexpected GitHub probe result: %+v", res.GitHub)
	}
}

func TestProbeSourcesHandlesUnconfiguredAndUnreachableMirror(t *testing.T) {
	prev := probeDialContextFn
	prevMirror := mirrorBaseDefault
	mirrorBaseDefault = ""
	t.Cleanup(func() {
		probeDialContextFn = prev
		mirrorBaseDefault = prevMirror
	})

	probeDialContextFn = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr == GitHubProbeAddr {
			c1, c2 := net.Pipe()
			_ = c2.Close()
			return c1, nil
		}
		return nil, errors.New("connection refused")
	}

	unconfigured := ProbeSources(context.Background(), "")
	if unconfigured.Mirror.Configured || unconfigured.Mirror.Reachable {
		t.Fatalf("empty mirror should report Configured=false, got %+v", unconfigured.Mirror)
	}
	if !unconfigured.GitHub.Reachable || unconfigured.GitHub.RTT <= 0 {
		t.Fatalf("GitHub should be reachable, got %+v", unconfigured.GitHub)
	}

	unreachable := ProbeSources(context.Background(), "https://198.51.100.99:8443")
	if !unreachable.Mirror.Configured || unreachable.Mirror.Reachable || unreachable.Mirror.Err == "" {
		t.Fatalf("unreachable mirror should report Configured=true, Reachable=false, Err!=empty; got %+v", unreachable.Mirror)
	}
}

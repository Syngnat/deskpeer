package agentapp

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type rawFrameObserver func(frame []byte, width, height int, maskedOut bool)

type rawFrameObserverKey struct{}

type rawNV12FrameObserverKey struct{}

func withRawFrameObserver(ctx context.Context, fn rawFrameObserver) context.Context {
	if ctx == nil || fn == nil {
		return ctx
	}
	return context.WithValue(ctx, rawFrameObserverKey{}, fn)
}

func rawFrameObserverFromContext(ctx context.Context) rawFrameObserver {
	if ctx == nil {
		return nil
	}
	fn, _ := ctx.Value(rawFrameObserverKey{}).(rawFrameObserver)
	return fn
}

func withRawNV12FrameObserver(ctx context.Context, fn rawFrameObserver) context.Context {
	if ctx == nil || fn == nil {
		return ctx
	}
	return context.WithValue(ctx, rawNV12FrameObserverKey{}, fn)
}

func rawNV12FrameObserverFromContext(ctx context.Context) rawFrameObserver {
	if ctx == nil {
		return nil
	}
	fn, _ := ctx.Value(rawNV12FrameObserverKey{}).(rawFrameObserver)
	return fn
}

// captureBackendSupportsPrivacyCurtain reports whether the active screen
// capture backend can reliably omit the local privacy curtain from remote
// video frames. On Windows, WDA_EXCLUDEFROMCAPTURE only works reliably with
// DXGI Desktop Duplication; falling back to legacy GDI BitBlt ("gdigrab") can
// capture the blackout window as solid black on Windows 10 and driver quirks.
func captureBackendSupportsPrivacyCurtain(goos, backend string) bool {
	return captureBackendSupportsPrivacyCurtainWithMode(goos, backend, false)
}

// captureBackendSupportsPrivacyCurtainWithMode extends captureBackendSupportsPrivacyCurtain
// for virtual-display privacy mode (DeskPeerIddDriver), where physical monitors
// are disconnected in hardware/CCD rather than overlaid by a DWM window.
func captureBackendSupportsPrivacyCurtainWithMode(goos, backend string, usesVDD bool) bool {
	if goos != "windows" || usesVDD {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(backend)) {
	case "", "dxgi", "dxgi-nv12", "dxgi-yuv420p":
		return true
	default:
		return false
	}
}

type curtainBlackFrameGuard struct {
	seenNonBlack    atomic.Bool
	topologyChanged atomic.Bool

	mu         sync.Mutex
	blackCount int
	blackSince time.Time
	graceUntil time.Time
	tripped    bool
}

func (g *curtainBlackFrameGuard) shouldSample(curtainActive bool) bool {
	return curtainActive || !g.seenNonBlack.Load()
}

func (g *curtainBlackFrameGuard) resetForEnable() {
	g.resetForEnableWithGrace(time.Time{}, 0)
}

func (g *curtainBlackFrameGuard) resetForEnableWithGrace(now time.Time, grace time.Duration) {
	g.mu.Lock()
	g.blackCount = 0
	g.blackSince = time.Time{}
	if grace > 0 && !now.IsZero() {
		g.graceUntil = now.Add(grace)
	} else {
		g.graceUntil = time.Time{}
	}
	g.tripped = false
	g.mu.Unlock()
}

// observe updates the black-frame safety tripwire and reports whether the
// active privacy curtain should be auto-disabled to rescue the remote viewer
// from a solid-black video stream.
func (g *curtainBlackFrameGuard) observe(now time.Time, curtainActive, isBlack, maskedOut bool) (bool, string) {
	if !isBlack {
		g.seenNonBlack.Store(true)
		g.mu.Lock()
		g.blackCount = 0
		g.blackSince = time.Time{}
		g.graceUntil = time.Time{}
		g.mu.Unlock()
		return false, ""
	}
	if !curtainActive {
		return false, ""
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	if g.tripped {
		return false, ""
	}
	if !g.graceUntil.IsZero() && now.Before(g.graceUntil) {
		return false, ""
	}
	g.blackCount++
	if g.blackSince.IsZero() {
		g.blackSince = now
	}
	elapsed := now.Sub(g.blackSince)
	if maskedOut && g.blackCount >= 2 && elapsed >= 300*time.Millisecond {
		g.tripped = true
		return true, "dxgi_protected_content_masked_out"
	}
	if g.seenNonBlack.Load() && g.blackCount >= 3 && elapsed >= 800*time.Millisecond {
		g.tripped = true
		return true, "dxgi_black_frames_after_curtain"
	}
	if !g.seenNonBlack.Load() && g.blackCount >= 5 && elapsed >= 2*time.Second {
		g.tripped = true
		return true, "dxgi_sustained_black_frames_with_curtain"
	}
	return false, ""
}

package agentapp

import (
	"math"
	"slices"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

const (
	hostVideoStatsPublishInterval = 2 * time.Second
	hostVideoStatsMaxSamples      = 256
)

// hostVideoStatsTracker aggregates live host-side capture and encode cadence
// metrics for both periodic ControlVideoStats telemetry and teardown logging.
type hostVideoStatsTracker struct {
	mu          sync.Mutex
	encoder     string
	capture     string
	serialized  bool
	targetFPS   int
	bitrateKbps int

	startedAt   time.Time
	windowStart time.Time

	windowCaptures      uint64
	windowFreshEncodes  uint64
	windowRepeatEncodes uint64
	windowEmptyPackets  uint64
	windowCaptureSumMs  float64
	windowCaptureCount  uint64
	windowEncodeDursMs  []float64

	totalCaptures      uint64
	totalFreshEncodes  uint64
	totalRepeatEncodes uint64
	totalEmptyPackets  uint64
}

func newHostVideoStatsTracker(encoder, capture string, serialized bool, targetFPS, bitrateBps int) *hostVideoStatsTracker {
	now := time.Now()
	return &hostVideoStatsTracker{
		encoder:            encoder,
		capture:            capture,
		serialized:         serialized,
		targetFPS:          max(targetFPS, 0),
		bitrateKbps:        max(bitrateBps/1000, 0),
		startedAt:          now,
		windowStart:        now,
		windowEncodeDursMs: make([]float64, 0, 128),
	}
}

func (t *hostVideoStatsTracker) SetCaptureMode(captureMode string, serialized bool) {
	if t == nil {
		return
	}
	t.mu.Lock()
	if captureMode != "" {
		t.capture = captureMode
	}
	t.serialized = serialized
	t.mu.Unlock()
}

func (t *hostVideoStatsTracker) SetBitrateBps(bps int64) {
	if t == nil || bps <= 0 {
		return
	}
	t.mu.Lock()
	t.bitrateKbps = int(bps / 1000)
	t.mu.Unlock()
}

func (t *hostVideoStatsTracker) RecordCapture(dur time.Duration) {
	if t == nil {
		return
	}
	ms := float64(dur) / float64(time.Millisecond)
	t.mu.Lock()
	t.windowCaptures++
	t.totalCaptures++
	if ms >= 0 {
		t.windowCaptureSumMs += ms
		t.windowCaptureCount++
	}
	t.mu.Unlock()
}

func (t *hostVideoStatsTracker) RecordEncode(dur time.Duration, isRepeat, emptyPacket bool) {
	if t == nil {
		return
	}
	ms := float64(dur) / float64(time.Millisecond)
	t.mu.Lock()
	if emptyPacket {
		t.windowEmptyPackets++
		t.totalEmptyPackets++
	} else if isRepeat {
		t.windowRepeatEncodes++
		t.totalRepeatEncodes++
	} else {
		t.windowFreshEncodes++
		t.totalFreshEncodes++
	}
	if ms >= 0 {
		if len(t.windowEncodeDursMs) < hostVideoStatsMaxSamples {
			t.windowEncodeDursMs = append(t.windowEncodeDursMs, ms)
		}
	}
	t.mu.Unlock()
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

func summarizeDurationMs(samples []float64) (meanMs, p95Ms float64) {
	n := len(samples)
	if n == 0 {
		return 0, 0
	}
	var sum float64
	for _, v := range samples {
		sum += v
	}
	meanMs = round1(sum / float64(n))
	sorted := make([]float64, n)
	copy(sorted, samples)
	slices.Sort(sorted)
	idx := (n*95 + 99) / 100
	if idx > 0 {
		idx--
	}
	if idx >= n {
		idx = n - 1
	}
	p95Ms = round1(sorted[idx])
	return meanMs, p95Ms
}

// SnapshotWindow computes a rolling-window HostVideoStats snapshot and resets
// the window accumulators. Returns ok=false if elapsed < 500ms or no activity.
func (t *hostVideoStatsTracker) SnapshotWindow(now time.Time) (protocol.HostVideoStats, bool) {
	if t == nil {
		return protocol.HostVideoStats{}, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	elapsed := now.Sub(t.windowStart)
	if elapsed < 500*time.Millisecond {
		return protocol.HostVideoStats{}, false
	}
	dt := elapsed.Seconds()
	emitted := t.windowFreshEncodes + t.windowRepeatEncodes
	if emitted == 0 && t.windowEmptyPackets == 0 && t.windowCaptures == 0 {
		return protocol.HostVideoStats{}, false
	}

	encMean, encP95 := summarizeDurationMs(t.windowEncodeDursMs)
	var capMean float64
	if t.windowCaptureCount > 0 {
		capMean = round1(t.windowCaptureSumMs / float64(t.windowCaptureCount))
	}

	out := protocol.HostVideoStats{
		Encoder:       t.encoder,
		Capture:       t.capture,
		Serialized:    t.serialized,
		TargetFPS:     t.targetFPS,
		EncodeFPS:     round1(float64(emitted) / dt),
		CaptureFPS:    round1(float64(t.windowCaptures) / dt),
		RepeatFPS:     round1(float64(t.windowRepeatEncodes) / dt),
		EmptyPackets:  t.windowEmptyPackets,
		EncodeMeanMs:  encMean,
		EncodeP95Ms:   encP95,
		CaptureMeanMs: capMean,
		BitrateKbps:   t.bitrateKbps,
	}

	t.windowStart = now
	t.windowCaptures = 0
	t.windowFreshEncodes = 0
	t.windowRepeatEncodes = 0
	t.windowEmptyPackets = 0
	t.windowCaptureSumMs = 0
	t.windowCaptureCount = 0
	t.windowEncodeDursMs = t.windowEncodeDursMs[:0]
	return out, true
}

// TeardownSummary returns cumulative run-level metrics for host log inspection.
func (t *hostVideoStatsTracker) TeardownSummary(now time.Time) (protocol.HostVideoStats, uint64) {
	if t == nil {
		return protocol.HostVideoStats{}, 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	dt := now.Sub(t.startedAt).Seconds()
	emitted := t.totalFreshEncodes + t.totalRepeatEncodes
	var encFPS, capFPS, repFPS float64
	if dt >= 0.25 {
		encFPS = round1(float64(emitted) / dt)
		capFPS = round1(float64(t.totalCaptures) / dt)
		repFPS = round1(float64(t.totalRepeatEncodes) / dt)
	}
	return protocol.HostVideoStats{
		Encoder:      t.encoder,
		Capture:      t.capture,
		Serialized:   t.serialized,
		TargetFPS:    t.targetFPS,
		EncodeFPS:    encFPS,
		CaptureFPS:   capFPS,
		RepeatFPS:    repFPS,
		EmptyPackets: t.totalEmptyPackets,
		BitrateKbps:  t.bitrateKbps,
	}, emitted
}

func (s *liveSession) sendHostVideoStats(stats protocol.HostVideoStats) {
	if s == nil || s.headless || s.agentOnly || s.shellOnly || s.filesOnly || s.portForwardOnly {
		return
	}
	control := s.controlChannel()
	if control == nil || control.ReadyState() != webrtc.DataChannelStateOpen {
		return
	}
	_ = session.SendControl(control, protocol.ControlMessage{
		Type:           protocol.ControlVideoStats,
		HostVideoStats: &stats,
	})
}

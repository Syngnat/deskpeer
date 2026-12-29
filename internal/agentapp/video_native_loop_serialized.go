//go:build windows || darwin || linux

package agentapp

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/videostream"
)

const (
	serializedMaxEarlyNilRetries = 2
	serializedMaxTimedNilRetries = 8
	serializedFastNilThreshold   = time.Millisecond
)

// nativeEncodeStatsRecorder receives per-frame capture and encode telemetry
// from runNativeEncodeLoop without coupling the hot loop to wire formatting.
type nativeEncodeStatsRecorder interface {
	SetCaptureMode(captureMode string, serialized bool)
	RecordCapture(dur time.Duration)
	RecordEncode(dur time.Duration, isRepeat, emptyPacket bool)
}

type nativeCaptureModeReporter interface {
	CaptureMode() string
}

func nativeCaptureModeName(src nativeVideoCaptureSource) string {
	if src == nil {
		return ""
	}
	if rep, ok := src.(nativeCaptureModeReporter); ok {
		if mode := rep.CaptureMode(); mode != "" {
			return mode
		}
	}
	return src.Backend()
}

// shouldSerializeNativeCaptureAndEncode reports whether capture and encoding
// share a single OS/GPU device handle (such as Windows D3D11CaptureStream +
// NVENC/MFT on one multithread-protected ID3D11Device). Serializing ReadSurface
// and Encode on shared devices prevents an idle AcquireNextFrame(21ms) wait
// from holding the D3D11 device critical section while Encode() tries to map
// and encode repeat frames (which previously collapsed 60 fps static desktops
// to ~11 fps on RTX 3060 while continuous dragging ran at 60 fps).
func shouldSerializeNativeCaptureAndEncode(src nativeVideoCaptureSource) bool {
	return src != nil && src.DeviceHandle() != 0
}

type nativeEncodeLoopState struct {
	pacer               *rawFramePacer
	maxTimeoutMs        int
	lastSurf            media.FrameSurface
	lastCurtainSampleAt time.Time
	switchedToCPU       bool
	emitFrameIdx        uint64
	lastContentID       uint64
	nominalFPS          int
	stats               nativeEncodeStatsRecorder
}

func (st *nativeEncodeLoopState) release() {
	if st.lastSurf != nil {
		st.lastSurf.Release()
		st.lastSurf = nil
	}
}

func (s *liveSession) emitNativeFrame(
	ctx context.Context,
	src nativeVideoCaptureSource,
	enc media.VideoEncoder,
	codec protocol.VideoCodec,
	packetizer *videostream.Packetizer,
	pool *videostream.PacketPool,
	rtpSendQueue chan<- pooledFrameBatch,
	recycleCh <-chan []*videostream.PooledPacket,
	firstFrameSeen *atomic.Bool,
	lastFrameAt *atomic.Int64,
	firstFrameTimer *time.Timer,
	st *nativeEncodeLoopState,
	pendingSurf media.FrameSurface,
	emitNow time.Time,
) (switched bool, err error) {
	isRepeat := pendingSurf == nil
	var baseSurf media.FrameSurface
	if pendingSurf != nil {
		if st.lastSurf != nil {
			st.lastSurf.Release()
		}
		st.lastSurf = pendingSurf
		st.lastContentID++
		baseSurf = st.lastSurf
	} else if st.lastSurf != nil {
		baseSurf = st.lastSurf
	} else {
		return false, nil
	}

	if st.switchedToCPU && baseSurf.NativeHandle() != 0 {
		st.lastSurf.Release()
		st.lastSurf = nil
		return false, nil
	}

	emitPTS := time.Duration(st.emitFrameIdx) * time.Second / time.Duration(st.nominalFPS)
	encodeSurf := &pacedFrameSurface{
		base:       baseSurf,
		pts:        emitPTS,
		clearDirty: isRepeat,
		contentID:  st.lastContentID,
	}

	s.observeNativeCurtainFrame(ctx, src, encodeSurf, emitNow, &st.lastCurtainSampleAt)

	encStart := time.Now()
	pkt, eerr := enc.Encode(ctx, encodeSurf)
	encDur := time.Since(encStart)
	if eerr != nil {
		if pkt.Release != nil {
			pkt.Release()
		}
		if !firstFrameSeen.Load() && encodeSurf.NativeHandle() != 0 {
			if switcher, ok := src.(interface{ SwitchToCPU() bool }); ok && switcher.SwitchToCPU() {
				st.switchedToCPU = true
				st.lastSurf.Release()
				st.lastSurf = nil
				if st.stats != nil {
					st.stats.SetCaptureMode(nativeCaptureModeName(src), shouldSerializeNativeCaptureAndEncode(src))
				}
				if s.agent != nil && s.agent.log != nil {
					s.agent.log.Info("native video capture switched to CPU handoff",
						"codec", codec, "backend", enc.Backend(), "capture", nativeCaptureModeName(src), "err", eerr)
				}
				return true, nil
			}
		}
		return false, eerr
	}

	st.emitFrameIdx++
	if isRepeat {
		st.pacer.markEmittedRepeat(emitNow)
	} else {
		st.pacer.markEmitted(emitNow)
	}
	emptyPkt := len(pkt.Data) == 0
	if st.stats != nil {
		st.stats.RecordEncode(encDur, isRepeat, emptyPkt)
	}
	if emptyPkt {
		if pkt.Release != nil {
			pkt.Release()
		}
		return false, nil
	}

	now := time.Now()
	lastFrameAt.Store(now.UnixNano())
	if firstFrameSeen.CompareAndSwap(false, true) {
		firstFrameTimer.Stop()
	}

	var dst []*videostream.PooledPacket
	select {
	case dst = <-recycleCh:
	default:
	}
	pkts, perr := packetizer.PacketizeAtInto(codec, pkt.Data, now, videostream.RTPMTU, pool, dst)
	if pkt.Release != nil {
		pkt.Release()
	}
	if perr != nil || len(pkts) == 0 {
		videostream.ReleaseAll(pkts)
		return false, nil
	}
	frameID := s.nextFECFrameID()
	select {
	case rtpSendQueue <- pooledFrameBatch{packets: pkts, frameID: frameID, isKeyframe: pkt.IsKeyframe}:
		return false, nil
	case <-ctx.Done():
		videostream.ReleaseAll(pkts)
		return false, nil
	}
}

func serializedRepeatDeadline(p *rawFramePacer) time.Time {
	if p.lastWasRepeat {
		slack := min(time.Millisecond, p.interval/8)
		return p.nextTick.Add(-slack)
	}
	return p.repeatDeadline()
}

func serializedReadTimeoutMs(rem time.Duration, maxTimeoutMs int) uint32 {
	if rem < time.Millisecond {
		return 0
	}
	ms := int(rem / time.Millisecond)
	if ms > maxTimeoutMs {
		ms = maxTimeoutMs
	}
	return uint32(ms)
}

func (s *liveSession) readNativeSurfaceTimed(
	ctx context.Context,
	src nativeVideoCaptureSource,
	timeoutMs uint32,
	stats nativeEncodeStatsRecorder,
) (media.FrameSurface, error) {
	start := time.Now()
	surf, err := src.ReadSurface(ctx, timeoutMs)
	if err != nil {
		if ctx.Err() != nil {
			if surf != nil {
				surf.Release()
			}
			return nil, nil
		}
		if errors.Is(err, media.ErrNativeUnavailable) {
			s.markNativeCaptureDisabled(isPermanentNativeCaptureError(err))
			err = fmt.Errorf("%w: %w", errNativeCaptureUnavailable, err)
		}
		return nil, err
	}
	if surf != nil && stats != nil {
		stats.RecordCapture(time.Since(start))
	}
	return surf, nil
}

// runNativeEncodeLoopSerialized runs capture and encoding strictly sequentially
// on a single goroutine when both share one ID3D11Device (DeviceHandle != 0).
// If SwitchToCPU() transitions capture onto a separate CPU DXGI device
// (DeviceHandle == 0), it returns handoffToPipelined=true so the caller can
// seamlessly resume in the 2-stage async pipelined loop.
func (s *liveSession) runNativeEncodeLoopSerialized(
	ctx context.Context,
	src nativeVideoCaptureSource,
	enc media.VideoEncoder,
	codec protocol.VideoCodec,
	packetizer *videostream.Packetizer,
	pool *videostream.PacketPool,
	rtpSendQueue chan<- pooledFrameBatch,
	recycleCh <-chan []*videostream.PooledPacket,
	firstFrameSeen *atomic.Bool,
	lastFrameAt *atomic.Int64,
	firstFrameTimer *time.Timer,
	st *nativeEncodeLoopState,
) (handoffToPipelined bool, err error) {
	if st.stats != nil {
		st.stats.SetCaptureMode(nativeCaptureModeName(src), true)
	}
	waitTimer := newStoppedTimer()
	defer waitTimer.Stop()

	sleepUntil := func(d time.Duration) bool {
		if d <= 0 {
			return ctx.Err() == nil
		}
		resetLoopTimer(waitTimer, d)
		select {
		case <-ctx.Done():
			return false
		case <-waitTimer.C:
			return true
		}
	}

	var wakeTracker staticFirstFrameWakeTracker
	for ctx.Err() == nil {
		if !shouldSerializeNativeCaptureAndEncode(src) {
			return true, nil
		}
		if st.lastSurf == nil {
			surf, rerr := s.readNativeSurfaceTimed(ctx, src, uint32(st.maxTimeoutMs), st.stats)
			if rerr != nil {
				return false, rerr
			}
			if ctx.Err() != nil {
				if surf != nil {
					surf.Release()
				}
				return false, nil
			}
			if surf == nil {
				if !firstFrameSeen.Load() && wakeTracker.observeEmpty(time.Now()) {
					go wakeDisplayForCaptureFn()
				}
				continue
			}
			switched, eerr := s.emitNativeFrame(
				ctx, src, enc, codec, packetizer, pool, rtpSendQueue, recycleCh,
				firstFrameSeen, lastFrameAt, firstFrameTimer, st, surf, time.Now(),
			)
			if eerr != nil {
				return false, eerr
			}
			if switched && !shouldSerializeNativeCaptureAndEncode(src) {
				return true, nil
			}
			continue
		}

		// Active motion: wait until the target cadence slot BEFORE entering
		// AcquireNextFrame so high-Hz monitors (e.g. 240 Hz -> 60 fps) perform
		// at most one GPU VideoProcessorBlt per emitted frame instead of 4x.
		if !st.pacer.lastWasRepeat {
			if wait := st.pacer.waitUntilReady(time.Now()); wait > 0 {
				if !sleepUntil(wait) {
					return false, nil
				}
			}
		}

		deadline := serializedRepeatDeadline(st.pacer)
		var pendingSurf media.FrameSurface
		fastNilCount := 0
		timedNilCount := 0
		for ctx.Err() == nil {
			now := time.Now()
			rem := deadline.Sub(now)
			if rem <= 0 {
				// Past deadline: do one non-blocking poll to grab any frame
				// already presented while we encoded/slept before repeating.
				surf, rerr := s.readNativeSurfaceTimed(ctx, src, 0, st.stats)
				if rerr != nil {
					return false, rerr
				}
				pendingSurf = surf
				break
			}
			if rem < time.Millisecond || fastNilCount >= serializedMaxEarlyNilRetries || timedNilCount >= serializedMaxTimedNilRetries {
				if !sleepUntil(rem) {
					return false, nil
				}
				surf, rerr := s.readNativeSurfaceTimed(ctx, src, 0, st.stats)
				if rerr != nil {
					return false, rerr
				}
				pendingSurf = surf
				break
			}

			timeoutMs := serializedReadTimeoutMs(rem, st.maxTimeoutMs)
			readStart := now
			surf, rerr := s.readNativeSurfaceTimed(ctx, src, timeoutMs, st.stats)
			if rerr != nil {
				return false, rerr
			}
			if ctx.Err() != nil {
				if surf != nil {
					surf.Release()
				}
				return false, nil
			}
			if surf != nil {
				pendingSurf = surf
				break
			}
			// Distinguish tight <1ms nil spins (which trip the anti-spin cap
			// after 2 calls) from real timed DXGI wakes on mouse-only moves
			// (LastMouseUpdateTime != 0, LastPresentTime == 0 with hideCursor),
			// so rapid mouse movement does not blindly sleep 10-15ms past real
			// DWM desktop presents.
			if time.Since(readStart) < serializedFastNilThreshold {
				fastNilCount++
			} else {
				timedNilCount++
			}
			if !time.Now().Before(deadline) {
				break
			}
		}
		if ctx.Err() != nil {
			if pendingSurf != nil {
				pendingSurf.Release()
			}
			return false, nil
		}

		// If a fresh frame arrived ahead of freshReadyAt (e.g. user moved mouse
		// mid-idle), sleep until the slot and grab any newer queued frame via
		// non-blocking AcquireNextFrame(0) so input-to-photon latency stays minimal.
		if pendingSurf != nil {
			if wait := st.pacer.waitUntilReady(time.Now()); wait > 0 {
				if !sleepUntil(wait) {
					pendingSurf.Release()
					return false, nil
				}
				newer, rerr := s.readNativeSurfaceTimed(ctx, src, 0, st.stats)
				if rerr != nil {
					pendingSurf.Release()
					return false, rerr
				}
				if newer != nil {
					pendingSurf.Release()
					pendingSurf = newer
				}
			}
		}

		switched, eerr := s.emitNativeFrame(
			ctx, src, enc, codec, packetizer, pool, rtpSendQueue, recycleCh,
			firstFrameSeen, lastFrameAt, firstFrameTimer, st, pendingSurf, time.Now(),
		)
		if eerr != nil {
			return false, eerr
		}
		if switched && !shouldSerializeNativeCaptureAndEncode(src) {
			return true, nil
		}
	}
	return false, nil
}

func newStoppedTimer() *time.Timer {
	t := time.NewTimer(time.Hour)
	if !t.Stop() {
		select {
		case <-t.C:
		default:
		}
	}
	return t
}

func resetLoopTimer(t *time.Timer, d time.Duration) {
	if d < 500*time.Microsecond {
		d = 500 * time.Microsecond
	}
	if !t.Stop() {
		select {
		case <-t.C:
		default:
		}
	}
	t.Reset(d)
}

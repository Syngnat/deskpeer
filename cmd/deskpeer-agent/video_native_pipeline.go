//go:build windows || darwin || linux

package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/videostream"
	"syngnat.top/deskpeer/internal/winlock"
)

var (
	errNativePipelineFallback       = errors.New("native media pipeline fallback required")
	probeNativeVideoEncoderFn       = media.ProbeNativeEncoder
	openNativeVideoCaptureSourceFn  = openNativeVideoCaptureSource
	newNativeVideoEncoderFn         = media.NewVideoEncoder
	releaseCachedVideoCaptureFn     = (*liveSession).releaseCachedVideoCapture
	nativeMidStreamWatchdogInterval = 500 * time.Millisecond
	sessionLockedCheckFn            = winlock.IsSessionLocked
	screenLockedCheckFn             = media.IsScreenLocked
)

func isTransientNativePipelineError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, errVideoCaptureTransient) ||
		errors.Is(err, media.ErrScreenLocked) ||
		errors.Is(err, capture.ErrDXGIAccessLost) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{
		"0x887a0005", // DXGI_ERROR_DEVICE_REMOVED
		"0x887a0006", // DXGI_ERROR_DEVICE_HUNG
		"0x887a0007", // DXGI_ERROR_DEVICE_RESET
		"0x887a0022", // DXGI_ERROR_NOT_CURRENTLY_AVAILABLE
		"0x887a0026", // DXGI_ERROR_ACCESS_LOST
		"0x887a0028", // DXGI_ERROR_SESSION_DISCONNECTED
		"0x80070005", // E_ACCESSDENIED (secure desktop)
		"0xc00d6d76", // MF_E_DXGI_DEVICE_RESET
		"access is denied",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

type cpuFrameSlot struct {
	buf   []byte
	inUse atomic.Bool
}

// cpuFrameSlotPool provides a race-free ring of CPU frame buffers for
// 2-stage capture/encode pipelining so capture never overwrites an in-flight
// buffer still held by the encoder.
type cpuFrameSlotPool struct {
	slots []cpuFrameSlot
	size  int
	next  int
}

func newCPUFrameSlotPool(count, frameSize int) cpuFrameSlotPool {
	if count < 1 {
		count = 3
	}
	slots := make([]cpuFrameSlot, count)
	for i := range slots {
		slots[i].buf = make([]byte, frameSize)
	}
	return cpuFrameSlotPool{slots: slots, size: frameSize}
}

func (p *cpuFrameSlotPool) acquire() ([]byte, func()) {
	n := len(p.slots)
	for i := 0; i < n; i++ {
		idx := (p.next + i) % n
		slot := &p.slots[idx]
		if slot.inUse.CompareAndSwap(false, true) {
			p.next = (idx + 1) % n
			return slot.buf, func() { slot.inUse.Store(false) }
		}
	}
	return make([]byte, p.size), nil
}

type nativeVideoCaptureSource interface {
	ReadSurface(ctx context.Context, timeoutMs uint32) (media.FrameSurface, error)
	DeviceHandle() uintptr
	Backend() string
	Desktop() string
	Close() error
}

type nativeCurtainFrameObserver interface {
	ProtectedContentMaskedOut() bool
	SampleFrameMostlyBlack(ctx context.Context) (isBlack bool, ok bool)
}

const nativeCurtainSampleInterval = 150 * time.Millisecond

func isNativeOnlyPatentCodec(codec protocol.VideoCodec) bool {
	switch protocol.NormalizeVideoCodec(codec) {
	case protocol.VideoCodecH264, protocol.VideoCodecHEVC:
		return true
	default:
		return false
	}
}

func mediaCodecFromProtocol(codec protocol.VideoCodec) (media.Codec, bool) {
	switch protocol.NormalizeVideoCodec(codec) {
	case protocol.VideoCodecH264:
		return media.CodecH264, true
	case protocol.VideoCodecHEVC:
		return media.CodecHEVC, true
	case protocol.VideoCodecAV1:
		return media.CodecAV1, true
	default:
		return "", false
	}
}

func shouldTryNativeMediaEncode(codec protocol.VideoCodec, allowNative bool) bool {
	if isNativeOnlyPatentCodec(codec) {
		// Route B: H.264/HEVC must NEVER execute via bundled FFmpeg.
		return true
	}
	if !allowNative || media.IsNativeDisabled() {
		return false
	}
	_, ok := mediaCodecFromProtocol(codec)
	return ok
}

func (s *liveSession) runNativeMediaVideoRun(
	ctx context.Context,
	codec protocol.VideoCodec,
	monitor capture.Monitor,
	width, height, fps, pacingBps int,
	chroma444, hideCursor, relay bool,
	relayCapKbps int,
	activeFP videoEncoderFingerprint,
	track *webrtc.TrackLocalStaticRTP,
	packetizer *videostream.Packetizer,
) error {
	mediaCodec, ok := mediaCodecFromProtocol(codec)
	if !ok {
		return errNativePipelineFallback
	}
	if s.disableNativeEncoder.Load() || media.IsNativeDisabled() {
		return errNativePipelineFallback
	}
	if _, ok := probeNativeVideoEncoderFn(mediaCodec, chroma444); !ok {
		return fmt.Errorf("%w: native %s encoder unavailable (chroma444=%v)", errNativePipelineFallback, codec, chroma444)
	}
	procCtx, cancel := context.WithCancel(ctx)
	src, err := openNativeVideoCaptureSourceFn(procCtx, monitor, width, height, fps, chroma444, hideCursor)
	if err != nil {
		cancel()
		if errors.Is(err, errVideoCaptureTransient) {
			return err
		}
		if isTransientNativePipelineError(err) || sessionLockedCheckFn() || screenLockedCheckFn() {
			return fmt.Errorf("%w: %v", errVideoCaptureTransient, err)
		}
		return fmt.Errorf("%w: %v", errNativePipelineFallback, err)
	}
	intraRefresh := s.desiredNativeIntraRefreshFrames(fps)
	enc, err := newNativeVideoEncoderFn(media.EncoderConfig{
		Codec:              mediaCodec,
		Width:              width,
		Height:             height,
		FPS:                fps,
		BitrateBps:         int64(pacingBps),
		MaxBitrateBps:      int64(pacingBps) * 3 / 2,
		Chroma444:          chroma444,
		LowLatency:         true,
		IntraRefreshFrames: intraRefresh,
		DeviceHandle:       src.DeviceHandle(),
	})
	if err != nil {
		cancel()
		_ = src.Close()
		if isTransientNativePipelineError(err) || sessionLockedCheckFn() || screenLockedCheckFn() {
			return fmt.Errorf("%w: %v", errVideoCaptureTransient, err)
		}
		return fmt.Errorf("%w: %v", errNativePipelineFallback, err)
	}
	defer enc.Close()

	if prefEnc, ok := enc.(interface{ PreferredCPUFormat() media.PixelFormat }); ok {
		if setter, ok := src.(interface{ SetPreferBGRA444(bool) }); ok {
			setter.SetPreferBGRA444(prefEnc.PreferredCPUFormat() == media.PixelFormatBGRA)
		}
	}

	captureBackend := src.Backend()
	s.setActiveCaptureBackend(captureBackend)
	s.videoEncoderRunGen.Add(1)
	s.videoFrameAt.Store(0)
	s.pendingKeyframe.Store(false)
	s.stopPendingKeyframeTimer()
	s.stopKeyframeRescueTimer()
	s.resetPLIBurstState()

	var pendingPacerBps atomic.Int64
	s.nativeCtrl.setActive(enc, activeFP, intraRefresh, func(bps int64) {
		pendingPacerBps.Store(bps)
	})
	defer s.nativeCtrl.clearActive(enc)

	if s.agent != nil && s.agent.log != nil {
		s.agent.log.Info("native video encoder started", "codec", codec, "backend", enc.Backend(), "capture", captureBackend, "width", width, "height", height, "fps", fps, "bitrate", pacingBps, "chroma444", chroma444)
	}
	// Always publish the remote OS cursor shape: controllers use it to draw the
	// local pointer, and mobile controllers additionally raise their own IME when
	// the shape becomes a text caret (tapping a remote input field must open the
	// phone keyboard without toggling keyboard mode first). The loop is deduped
	// and cheap when the shape does not change.
	go s.runCursorShapeSync(procCtx)
	if desktop := src.Desktop(); desktop != "" {
		go watchDesktopSwitch(procCtx, desktop, func() {
			s.nativeCtrl.desktopSwitch.Store(true)
			s.requestUrgentVideoReconfigure()
		})
	}

	var firstFrameSeen atomic.Bool
	var firstFrameTimedOut atomic.Bool
	var midStreamStalled atomic.Bool
	var lastFrameAt atomic.Int64
	firstFrameTimeout := videoFirstFrameTimeoutForBackend(codec, captureBackend)
	firstFrameTimer := time.AfterFunc(firstFrameTimeout, func() {
		if !firstFrameSeen.Load() {
			firstFrameTimedOut.Store(true)
			cancel()
		}
	})

	watchdogDone := make(chan struct{})
	go func() {
		defer close(watchdogDone)
		interval := nativeMidStreamWatchdogInterval
		if interval <= 0 {
			interval = 500 * time.Millisecond
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-procCtx.Done():
				return
			case now := <-ticker.C:
				if !firstFrameSeen.Load() {
					continue
				}
				last := lastFrameAt.Load()
				if last <= 0 {
					continue
				}
				if stall := now.Sub(time.Unix(0, last)); stall >= videoMidStreamStallTimeout {
					if midStreamStalled.CompareAndSwap(false, true) {
						if s.agent != nil && s.agent.log != nil {
							s.agent.log.Warn("native video pipeline stalled mid-stream; restarting", "codec", codec, "backend", enc.Backend(), "capture", captureBackend, "stall", stall)
						}
						cancel()
					}
					return
				}
			}
		}
	}()

	pool := s.ensureVideoPacketPool()
	qCap := rtpSendQueueCapacity(relay, relayCapKbps)
	rtpSendQueue := make(chan pooledFrameBatch, qCap)
	recycleCh := make(chan []*videostream.PooledPacket, qCap+2)
	done := make(chan error, 2)
	s.syncPeerVideoWireRateCap()
	streamPacer := newRTPStreamPacerForTransport(pacingBps, relayCapKbps, fps, relay, s.wanDirectTransport.Load())

	pacerDone := make(chan struct{})
	go func() {
		defer close(pacerDone)
		s.runPooledPacerLoop(procCtx, codec, streamPacer, pool, rtpSendQueue, recycleCh, &pendingPacerBps, relay, relayCapKbps, fps, track, done)
	}()

	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		defer close(rtpSendQueue)
		done <- s.runNativeEncodeLoop(procCtx, src, enc, codec, monitor.RefreshRate, fps, packetizer, pool, rtpSendQueue, recycleCh, &firstFrameSeen, &lastFrameAt, firstFrameTimer)
	}()

	teardown := func() {
		firstFrameTimer.Stop()
		cancel()
		_ = src.Close()
		if s.peer != nil {
			s.peer.ResetVideoWirePacer()
		}
		<-workerDone
		<-pacerDone
		<-watchdogDone
	}

	classifyExit := func(runErr error) error {
		teardown()
		if ctx.Err() != nil {
			return nil
		}
		if midStreamStalled.Load() {
			return fmt.Errorf("%w: native %s pipeline stalled mid-stream", errVideoCaptureTransient, codec)
		}
		if isTransientNativePipelineError(runErr) {
			return fmt.Errorf("%w: %v", errVideoCaptureTransient, runErr)
		}
		if errors.Is(runErr, media.ErrNativeUnavailable) {
			if sessionLockedCheckFn() || screenLockedCheckFn() {
				return fmt.Errorf("%w: %v", errVideoCaptureTransient, runErr)
			}
			if !firstFrameSeen.Load() {
				s.disableNativeEncoder.Store(true)
			}
			return fmt.Errorf("%w: %v", errNativePipelineFallback, runErr)
		}
		if !firstFrameSeen.Load() {
			if sessionLockedCheckFn() || screenLockedCheckFn() {
				return fmt.Errorf("%w: native %s capture locked before first frame: %v", errVideoCaptureTransient, codec, runErr)
			}
			if firstFrameTimedOut.Load() {
				if activated, _ := s.tryActivateHeadlessVDD("native_first_frame_timeout"); activated {
					return errVideoReconfigure
				}
				return fmt.Errorf("%w: native %s encoder timed out before first frame", errNativePipelineFallback, codec)
			}
			s.disableNativeEncoder.Store(true)
			return fmt.Errorf("%w: native %s encode failed: %v", errNativePipelineFallback, codec, runErr)
		}
		if runErr != nil {
			return fmt.Errorf("%w: native %s stream interrupted: %v", errVideoCaptureTransient, codec, runErr)
		}
		return errVideoReconfigure
	}

	for {
		select {
		case <-ctx.Done():
			teardown()
			return nil
		case <-s.videoChanged:
			urgent, exitErr, exited := s.settleVideoReconfigure(ctx, done)
			if exited {
				return classifyExit(exitErr)
			}
			if !s.nativeCtrl.desktopSwitch.Swap(false) {
				if curFP, hasCur := s.nativeCtrl.activeFingerprint(); hasCur {
					if nextFP, ok := s.currentVideoEncoderFingerprint(); ok && nextFP.sameNativeStructuralConfig(curFP) {
						bitrateOK := true
						if nextFP.bitrateBps != curFP.bitrateBps {
							if berr := s.nativeCtrl.setBitrate(int64(nextFP.bitrateBps), &nextFP); berr != nil {
								bitrateOK = false
							} else {
								s.sendVideoPolicy()
							}
						}
						if bitrateOK {
							if urgent {
								_ = s.nativeCtrl.forceIDR()
							}
							s.syncNativeIntraRefresh(nextFP.fps)
							continue
						}
					}
				}
			}
			teardown()
			if ctx.Err() != nil {
				return nil
			}
			return errVideoReconfigure
		case runErr := <-done:
			return classifyExit(runErr)
		}
	}
}

type nativeFrameMailbox struct {
	mu      sync.Mutex
	pending media.FrameSurface
	closed  bool
	notify  chan struct{}
}

// nativeCaptureDecimationPolicy decides whether the native GPU capture thread
// should sleep between ReadSurface calls. Sleeping for 0.75*interval on
// 144/165/180 Hz displays targeting 120 fps (6.25 ms + ~1 ms Windows timer
// wakeup overshoot > 5.56–6.94 ms display VSync) consistently skips every other
// VSync and collapses effective capture rate to 72–90 fps. Only decimate when
// refreshHz >= 2*fps, and wake at least one display VSync ahead of the target
// slot so ReadSurface catches the exact VSync instead of beating against it.
func nativeCaptureDecimationPolicy(refreshHz, fps int) (decimate bool, minInterval time.Duration) {
	if refreshHz <= 0 || fps <= 0 || refreshHz < fps*2 {
		return false, 0
	}
	targetInterval := time.Second / time.Duration(fps)
	displayInterval := time.Second / time.Duration(refreshHz)
	lead := max(displayInterval, 2*time.Millisecond)
	minInterval = targetInterval - lead
	if minInterval < targetInterval/2 {
		minInterval = targetInterval / 2
	}
	return true, minInterval
}

func newNativeFrameMailbox() *nativeFrameMailbox {
	return &nativeFrameMailbox{notify: make(chan struct{}, 1)}
}

func (m *nativeFrameMailbox) put(surf media.FrameSurface) {
	if surf == nil {
		return
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		surf.Release()
		return
	}
	old := m.pending
	m.pending = surf
	select {
	case m.notify <- struct{}{}:
	default:
	}
	m.mu.Unlock()
	if old != nil {
		old.Release()
	}
}

func (m *nativeFrameMailbox) take() media.FrameSurface {
	m.mu.Lock()
	surf := m.pending
	m.pending = nil
	m.mu.Unlock()
	return surf
}

func (m *nativeFrameMailbox) close() {
	m.mu.Lock()
	m.closed = true
	old := m.pending
	m.pending = nil
	m.mu.Unlock()
	if old != nil {
		old.Release()
	}
}

type pacedFrameSurface struct {
	base       media.FrameSurface
	pts        time.Duration
	clearDirty bool
	contentID  uint64
}

func (f *pacedFrameSurface) Size() (int, int) {
	return f.base.Size()
}

func (f *pacedFrameSurface) Format() media.PixelFormat {
	return f.base.Format()
}

func (f *pacedFrameSurface) Timestamp() time.Duration {
	return f.pts
}

func (f *pacedFrameSurface) DirtyRects() []media.DirtyRect {
	if f.clearDirty {
		return nil
	}
	return f.base.DirtyRects()
}

func (f *pacedFrameSurface) NativeHandle() uintptr {
	return f.base.NativeHandle()
}

func (f *pacedFrameSurface) CPUPlanes() ([][]byte, []int, bool) {
	return f.base.CPUPlanes()
}

func (f *pacedFrameSurface) ContentID() uint64 {
	return f.contentID
}

// Release is intentionally a no-op: runNativeEncodeLoop owns lastSurf and
// releases it when replaced by a newer captured surface or on loop exit.
func (f *pacedFrameSurface) Release() {}

func (s *liveSession) runNativeEncodeLoop(
	ctx context.Context,
	src nativeVideoCaptureSource,
	enc media.VideoEncoder,
	codec protocol.VideoCodec,
	refreshHz, fps int,
	packetizer *videostream.Packetizer,
	pool *videostream.PacketPool,
	rtpSendQueue chan<- pooledFrameBatch,
	recycleCh <-chan []*videostream.PooledPacket,
	firstFrameSeen *atomic.Bool,
	lastFrameAt *atomic.Int64,
	firstFrameTimer *time.Timer,
) error {
	pacer := newRawFramePacerForRefresh(rawPipeKeepaliveInterval("", fps), refreshHz, fps)
	maxTimeoutMs := pacer.maxReadTimeoutMs(40)
	decimateCapture, capMinInterval := nativeCaptureDecimationPolicy(refreshHz, fps)

	capCtx, capCancel := context.WithCancel(ctx)
	mailbox := newNativeFrameMailbox()
	capErrCh := make(chan error, 1)
	capDone := make(chan struct{})
	go func() {
		defer close(capDone)
		var nextCapAt time.Time
		var wakeTracker staticFirstFrameWakeTracker
		for capCtx.Err() == nil {
			if decimateCapture && !nextCapAt.IsZero() {
				if wait := time.Until(nextCapAt); wait > 0 && !sleepContext(capCtx, wait) {
					return
				}
			}
			surf, rerr := src.ReadSurface(capCtx, uint32(maxTimeoutMs))
			if rerr != nil {
				if capCtx.Err() != nil {
					if surf != nil {
						surf.Release()
					}
					return
				}
				if errors.Is(rerr, media.ErrNativeUnavailable) {
					s.disableNativeCapture.Store(true)
				}
				select {
				case capErrCh <- rerr:
				default:
				}
				return
			}
			if surf != nil {
				if decimateCapture {
					now := time.Now()
					if nextCapAt.IsZero() || now.Sub(nextCapAt) > 2*capMinInterval {
						nextCapAt = now.Add(capMinInterval)
					} else {
						nextCapAt = nextCapAt.Add(capMinInterval)
					}
				}
				mailbox.put(surf)
			} else if !firstFrameSeen.Load() && wakeTracker.observeEmpty(time.Now()) {
				go wakeDisplayForCaptureFn()
			}
		}
	}()

	var pendingSurf, lastSurf media.FrameSurface
	var lastCurtainSampleAt time.Time
	var switchedToCPU bool
	var emitFrameIdx uint64
	var lastContentID uint64
	nominalFPS := max(fps, 1)
	waitTimer := time.NewTimer(time.Hour)
	if !waitTimer.Stop() {
		select {
		case <-waitTimer.C:
		default:
		}
	}
	resetWaitTimer := func(d time.Duration) {
		if d < 500*time.Microsecond {
			d = 500 * time.Microsecond
		}
		if !waitTimer.Stop() {
			select {
			case <-waitTimer.C:
			default:
			}
		}
		waitTimer.Reset(d)
	}
	defer func() {
		waitTimer.Stop()
		capCancel()
		mailbox.close()
		<-capDone
		if pendingSurf != nil {
			pendingSurf.Release()
		}
		if lastSurf != nil {
			lastSurf.Release()
		}
	}()

	for ctx.Err() == nil {
		select {
		case rerr := <-capErrCh:
			return rerr
		default:
		}
		if fresh := mailbox.take(); fresh != nil {
			if pendingSurf != nil {
				pendingSurf.Release()
			}
			pendingSurf = fresh
		}

		emitNow := time.Now()
		if pendingSurf != nil {
			if !pacer.shouldEmit(emitNow, true) {
				if wait := pacer.waitUntilReady(emitNow); wait > 0 {
					resetWaitTimer(wait)
					select {
					case <-ctx.Done():
						return nil
					case rerr := <-capErrCh:
						return rerr
					case <-mailbox.notify:
					case <-waitTimer.C:
					}
					continue
				}
			}
		} else {
			if lastSurf == nil {
				select {
				case <-ctx.Done():
					return nil
				case rerr := <-capErrCh:
					return rerr
				case <-mailbox.notify:
				}
				continue
			}
			if !pacer.shouldEmit(emitNow, false) {
				deadline := pacer.repeatDeadline()
				if pacer.lastWasRepeat {
					slack := min(time.Millisecond, pacer.interval/8)
					deadline = pacer.nextTick.Add(-slack)
				}
				if wait := deadline.Sub(emitNow); wait > 0 {
					resetWaitTimer(wait)
					select {
					case <-ctx.Done():
						return nil
					case rerr := <-capErrCh:
						return rerr
					case <-mailbox.notify:
					case <-waitTimer.C:
					}
					continue
				}
			}
		}

		isRepeat := pendingSurf == nil
		var baseSurf media.FrameSurface
		if pendingSurf != nil {
			if lastSurf != nil {
				lastSurf.Release()
			}
			lastSurf = pendingSurf
			pendingSurf = nil
			lastContentID++
			baseSurf = lastSurf
		} else if lastSurf != nil {
			baseSurf = lastSurf
		} else {
			continue
		}

		if switchedToCPU && baseSurf.NativeHandle() != 0 {
			lastSurf.Release()
			lastSurf = nil
			continue
		}

		emitPTS := time.Duration(emitFrameIdx) * time.Second / time.Duration(nominalFPS)
		encodeSurf := &pacedFrameSurface{
			base:       baseSurf,
			pts:        emitPTS,
			clearDirty: isRepeat,
			contentID:  lastContentID,
		}

		s.observeNativeCurtainFrame(ctx, src, encodeSurf, emitNow, &lastCurtainSampleAt)

		pkt, eerr := enc.Encode(ctx, encodeSurf)
		if eerr != nil {
			if pkt.Release != nil {
				pkt.Release()
			}
			if !firstFrameSeen.Load() && encodeSurf.NativeHandle() != 0 {
				if switcher, ok := src.(interface{ SwitchToCPU() bool }); ok && switcher.SwitchToCPU() {
					switchedToCPU = true
					if stale := mailbox.take(); stale != nil {
						stale.Release()
					}
					lastSurf.Release()
					lastSurf = nil
					continue
				}
			}
			return eerr
		}
		emitFrameIdx++
		if isRepeat {
			pacer.markEmittedRepeat(emitNow)
		} else {
			pacer.markEmitted(emitNow)
		}
		if len(pkt.Data) == 0 {
			if pkt.Release != nil {
				pkt.Release()
			}
			continue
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
			continue
		}
		frameID := s.nextFECFrameID()
		select {
		case rtpSendQueue <- pooledFrameBatch{packets: pkts, frameID: frameID, isKeyframe: pkt.IsKeyframe}:
		case <-ctx.Done():
			videostream.ReleaseAll(pkts)
			return nil
		}
	}
	return nil
}

func (s *liveSession) observeNativeCurtainFrame(
	ctx context.Context,
	src nativeVideoCaptureSource,
	surf media.FrameSurface,
	now time.Time,
	lastSampleAt *time.Time,
) {
	if s == nil {
		return
	}
	curtainActive := s.privacyCurtain.Load()
	if !s.curtainGuard.shouldSample(curtainActive) {
		return
	}
	if lastSampleAt != nil && !lastSampleAt.IsZero() && now.Sub(*lastSampleAt) < nativeCurtainSampleInterval {
		return
	}
	var maskedOut, isBlack, ok bool
	if obs, hasObs := src.(nativeCurtainFrameObserver); hasObs {
		maskedOut = obs.ProtectedContentMaskedOut()
		isBlack, ok = obs.SampleFrameMostlyBlack(ctx)
	}
	if !ok {
		isBlack, ok = media.IsSurfaceMostlyBlack(surf)
	}
	if !ok && maskedOut {
		isBlack = true
		ok = true
	}
	if !ok {
		return
	}
	if lastSampleAt != nil {
		*lastSampleAt = now
	}
	s.observeCapturedBlackStateAt(now, isBlack, maskedOut)
}

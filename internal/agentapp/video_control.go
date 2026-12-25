package agentapp

import (
	"context"
	"errors"
	"image"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

type nativeVideoControl struct {
	mu                 sync.RWMutex
	enc                media.VideoEncoder
	fp                 videoEncoderFingerprint
	hasFP              bool
	intraRefreshFrames int
	onBitrate          func(int64)
	desktopSwitch      atomic.Bool
	lastForceIDR       atomic.Int64
}

func (c *nativeVideoControl) setActive(enc media.VideoEncoder, fp videoEncoderFingerprint, intraRefreshFrames int, onBitrate func(int64)) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.enc = enc
	c.fp = fp
	c.hasFP = true
	c.intraRefreshFrames = intraRefreshFrames
	c.onBitrate = onBitrate
	c.lastForceIDR.Store(0)
	c.mu.Unlock()
}

func (c *nativeVideoControl) clearActive(enc media.VideoEncoder) {
	if c == nil {
		return
	}
	c.mu.Lock()
	if c.enc == enc {
		c.enc = nil
		c.hasFP = false
		c.intraRefreshFrames = 0
		c.onBitrate = nil
		c.lastForceIDR.Store(0)
	}
	c.mu.Unlock()
}

func (c *nativeVideoControl) updateFingerprint(fp videoEncoderFingerprint) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.fp = fp
	c.hasFP = true
	c.mu.Unlock()
}

func (c *nativeVideoControl) updateBitrate(fp videoEncoderFingerprint, bps int64) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.fp = fp
	c.hasFP = true
	fn := c.onBitrate
	c.mu.Unlock()
	if fn != nil {
		fn(bps)
	}
}

func (c *nativeVideoControl) activeFingerprint() (videoEncoderFingerprint, bool) {
	if c == nil {
		return videoEncoderFingerprint{}, false
	}
	c.mu.RLock()
	fp := c.fp
	ok := c.hasFP && c.enc != nil
	c.mu.RUnlock()
	return fp, ok
}

// hasActive reports whether a native internal/media encoder owns the stream.
// Native encoders retune bitrate in place, so callers use this to tell a cheap
// in-process change apart from a software-encoder FFmpeg restart.
func (c *nativeVideoControl) hasActive() bool {
	if c == nil {
		return false
	}
	c.mu.RLock()
	ok := c.hasFP && c.enc != nil
	c.mu.RUnlock()
	return ok
}

func (c *nativeVideoControl) setBitrate(bps int64, nextFP *videoEncoderFingerprint) error {
	if c == nil {
		return media.ErrNativeUnavailable
	}
	c.mu.RLock()
	enc := c.enc
	if !c.hasFP || enc == nil {
		c.mu.RUnlock()
		return media.ErrNativeUnavailable
	}
	err := enc.SetBitrate(bps)
	c.mu.RUnlock()
	if err != nil {
		return err
	}
	var fn func(int64)
	c.mu.Lock()
	if c.enc == enc && c.hasFP {
		if nextFP != nil {
			c.fp = *nextFP
		} else {
			c.fp.bitrateBps = int(bps)
		}
		fn = c.onBitrate
	}
	c.mu.Unlock()
	if fn != nil {
		fn(bps)
	}
	return nil
}

func (c *nativeVideoControl) forceIDR() error {
	if c == nil {
		return media.ErrNativeUnavailable
	}
	c.mu.RLock()
	enc := c.enc
	if !c.hasFP || enc == nil {
		c.mu.RUnlock()
		return media.ErrNativeUnavailable
	}
	err := enc.ForceIDR()
	c.mu.RUnlock()
	return err
}

func (c *nativeVideoControl) tryForceIDRRateLimited(now time.Time, cooldown time.Duration) (active bool, triggered bool, err error) {
	if c == nil {
		return false, false, nil
	}
	c.mu.RLock()
	enc := c.enc
	ok := c.hasFP && enc != nil
	if !ok {
		c.mu.RUnlock()
		return false, false, nil
	}
	nowNano := now.UnixNano()
	last := c.lastForceIDR.Load()
	if last != 0 && nowNano-last < int64(cooldown) {
		c.mu.RUnlock()
		return true, false, nil
	}
	if !c.lastForceIDR.CompareAndSwap(last, nowNano) {
		c.mu.RUnlock()
		return true, false, nil
	}
	err = enc.ForceIDR()
	c.mu.RUnlock()
	if err != nil {
		c.lastForceIDR.CompareAndSwap(nowNano, last)
		return true, false, err
	}
	return true, true, nil
}

func (c *nativeVideoControl) applyIntraRefresh(periodFrames int) error {
	if c == nil {
		return media.ErrNativeUnavailable
	}
	c.mu.RLock()
	enc := c.enc
	if !c.hasFP || enc == nil {
		c.mu.RUnlock()
		return media.ErrNativeUnavailable
	}
	err := enc.SetIntraRefresh(periodFrames)
	c.mu.RUnlock()
	if err != nil {
		return err
	}
	c.mu.Lock()
	if c.enc == enc && c.hasFP {
		c.intraRefreshFrames = periodFrames
	}
	c.mu.Unlock()
	return nil
}

func (c *nativeVideoControl) intraRefresh() (int, bool) {
	if c == nil {
		return 0, false
	}
	c.mu.RLock()
	period := c.intraRefreshFrames
	ok := c.hasFP && c.enc != nil
	c.mu.RUnlock()
	return period, ok
}

func (c *nativeVideoControl) setIntraRefresh(periodFrames int) {
	if c == nil {
		return
	}
	c.mu.Lock()
	if c.hasFP && c.enc != nil {
		c.intraRefreshFrames = periodFrames
	}
	c.mu.Unlock()
}

type sessionTransportState struct {
	mu           sync.Mutex
	turnDNSCache map[string][]net.IP
}

var (
	errVideoFallbackRequested = errors.New("video fallback requested")
	errVideoReconfigure       = errors.New("video reconfigure requested")
	errVideoCaptureTransient  = errors.New("transient video capture interruption")
)

func (s *liveSession) tryApplyNativeDynamicBitrate() bool {
	if s == nil {
		return false
	}
	activeFP, ok := s.nativeCtrl.activeFingerprint()
	if !ok {
		return false
	}
	nextFP, fpOK := s.currentVideoEncoderFingerprint()
	if !fpOK || !nextFP.sameNativeStructuralConfig(activeFP) {
		return false
	}
	if nextFP.bitrateBps == activeFP.bitrateBps {
		s.syncNativeIntraRefresh(nextFP.fps)
		return true
	}
	if err := s.nativeCtrl.setBitrate(int64(nextFP.bitrateBps), &nextFP); err != nil {
		return false
	}
	s.syncNativeIntraRefresh(nextFP.fps)
	s.sendVideoPolicy()
	return true
}

func (s *liveSession) setNativeBitrate(bps int64) error {
	if s == nil || bps <= 0 {
		return errors.New("invalid bitrate")
	}
	return s.nativeCtrl.setBitrate(bps, nil)
}

func (s *liveSession) forceNativeIDR() error {
	if s == nil {
		return media.ErrNativeUnavailable
	}
	return s.nativeCtrl.forceIDR()
}

func (s *liveSession) desiredNativeIntraRefreshFrames(fps int) int {
	if fps <= 0 {
		fps = 60
	}
	period := max(fps*4, 120)
	if fps >= 60 {
		period = max(fps*2, 120)
	}
	if s != nil {
		s.bitrateMu.Lock()
		recentLoss := s.lastLossPct
		recentAt := s.lastLossAt
		s.bitrateMu.Unlock()
		if recentLoss >= 5 && !recentAt.IsZero() && time.Since(recentAt) <= 15*time.Second {
			period = max(fps, 60)
		}
	}
	return period
}

func (s *liveSession) syncNativeIntraRefresh(fps int) {
	if s == nil {
		return
	}
	desired := s.desiredNativeIntraRefreshFrames(fps)
	current, ok := s.nativeCtrl.intraRefresh()
	if !ok || current == desired {
		return
	}
	_ = s.setNativeIntraRefresh(desired)
}

func (s *liveSession) setNativeIntraRefresh(periodFrames int) error {
	if s == nil {
		return media.ErrNativeUnavailable
	}
	return s.nativeCtrl.applyIntraRefresh(periodFrames)
}

func (s *liveSession) requestVideoReconfigure() {
	if s == nil {
		return
	}
	if s.tryApplyNativeDynamicBitrate() {
		return
	}
	if s.videoChanged == nil {
		return
	}
	s.stopKeyframeRescueTimer()
	select {
	case s.videoChanged <- struct{}{}:
	default:
	}
}

// requestUrgentVideoReconfigure requests an immediate encoder restart that
// skips the 200ms reconfigure quiet window and fingerprint dedup (used for
// sustained PLI keyframe recovery and Windows desktop/UAC switches).
// When a native internal/media encoder is active without a desktop switch or
// structural change, it routes ForceIDR (and any bitrate drop) directly to the
// active encoder with zero process restart.
func (s *liveSession) requestUrgentVideoReconfigure() {
	if s == nil {
		return
	}
	if s.requestKeyframeInPlace("urgent reconfigure") {
		return
	}
	s.stopKeyframeRescueTimer()
	s.urgentVideoRestart.Store(true)
	if s.videoChanged == nil {
		return
	}
	select {
	case s.videoChanged <- struct{}{}:
	default:
	}
}

// requestKeyframeInPlace asks the already-running encoder for a fresh keyframe
// without tearing down the capture/encode pipeline. Native encoders force an
// IDR directly; software encoders (libsvtav1 / libvpx / libaom) cannot be
// signalled through a raw pipe, so a full restart is the only way to get one —
// and restarts are rate limited below because each one costs the reference
// frames the controller needs to recover.
func (s *liveSession) requestKeyframeInPlace(reason string) bool {
	if s == nil {
		return false
	}
	if !s.nativeCtrl.desktopSwitch.Load() {
		if activeFP, ok := s.nativeCtrl.activeFingerprint(); ok {
			if nextFP, fpOK := s.currentVideoEncoderFingerprint(); fpOK && nextFP.sameNativeStructuralConfig(activeFP) {
				if nextFP.bitrateBps != activeFP.bitrateBps {
					if berr := s.nativeCtrl.setBitrate(int64(nextFP.bitrateBps), &nextFP); berr == nil {
						s.sendVideoPolicy()
					}
				}
				s.syncNativeIntraRefresh(nextFP.fps)
				if ferr := s.nativeCtrl.forceIDR(); ferr == nil {
					return true
				}
			}
		}
	}
	return false
}

// drainVideoChanged consumes any queued reconfigure signal and clears any
// stale urgentVideoRestart flag so a consumed urgent request cannot leak into
// a later normal reconfigure.
func (s *liveSession) drainVideoChanged() bool {
	if s == nil || s.videoChanged == nil {
		return false
	}
	select {
	case <-s.videoChanged:
		s.urgentVideoRestart.Store(false)
		return true
	default:
		return false
	}
}

// Reconfigure requests are coalesced: every FFmpeg restart costs a capture
// restart plus a fresh keyframe burst, so a burst of settings messages (the
// controller's bitrate slider sends one per step; field logs showed five
// restarts in four seconds) must collapse into a single restart.
var (
	videoReconfigureQuiet    = 200 * time.Millisecond
	videoReconfigureMaxDelay = 700 * time.Millisecond
)

// settleVideoReconfigure waits until no further reconfigure request arrived
// for videoReconfigureQuiet (bounded by videoReconfigureMaxDelay) while the
// current encoder keeps streaming. Urgent restarts (e.g. PLI storm recovery)
// bypass the quiet timer immediately. Returns (urgent, exitErr, encoderExited).
func (s *liveSession) settleVideoReconfigure(ctx context.Context, done <-chan error) (urgent bool, exitErr error, exited bool) {
	if s.urgentVideoRestart.Swap(false) {
		select {
		case <-s.videoChanged:
		default:
		}
		return true, nil, false
	}
	quiet := time.NewTimer(videoReconfigureQuiet)
	defer quiet.Stop()
	limit := time.NewTimer(videoReconfigureMaxDelay)
	defer limit.Stop()
	for {
		select {
		case <-ctx.Done():
			return false, nil, false
		case err := <-done:
			return false, err, true
		case <-limit.C:
			return s.urgentVideoRestart.Swap(false), nil, false
		case <-quiet.C:
			return s.urgentVideoRestart.Swap(false), nil, false
		case <-s.videoChanged:
			if s.urgentVideoRestart.Swap(false) {
				return true, nil, false
			}
			if !quiet.Stop() {
				select {
				case <-quiet.C:
				default:
				}
			}
			quiet.Reset(videoReconfigureQuiet)
		}
	}
}

type videoEncoderFingerprint struct {
	codec         protocol.VideoCodec
	encoder       string
	width         int
	height        int
	fps           int
	bitrateBps    int
	chroma444     bool
	hideCursor    bool
	encoderSpeed  string
	monitorID     int
	monitorBounds image.Rectangle
	relay         bool
	relayCapKbps  int
	allowNative   bool
}

func (f videoEncoderFingerprint) sameNativeStructuralConfig(other videoEncoderFingerprint) bool {
	return f.hideCursor == other.hideCursor && f.sameNativeStructuralConfigIgnoringHideCursor(other)
}

func (f videoEncoderFingerprint) sameNativeStructuralConfigIgnoringHideCursor(other videoEncoderFingerprint) bool {
	return f.codec == other.codec &&
		f.width == other.width &&
		f.height == other.height &&
		f.fps == other.fps &&
		f.chroma444 == other.chroma444 &&
		f.monitorID == other.monitorID &&
		f.monitorBounds == other.monitorBounds &&
		f.relay == other.relay &&
		f.relayCapKbps == other.relayCapKbps &&
		f.allowNative == other.allowNative
}

func (s *liveSession) hevc444Negotiated() bool {
	if s == nil {
		return false
	}
	if s.hevc444TrackNegotiated.Load() {
		return true
	}
	return s.peer == nil && s.localVideoCaps != nil && s.localVideoCaps.HEVC444 &&
		s.remoteVideoCaps != nil && s.remoteVideoCaps.HEVC444
}

func (s *liveSession) effectiveSessionChroma444(settings protocol.VideoSettings, codec protocol.VideoCodec, encoder string, relay bool, relayCapKbps int) bool {
	if codec == protocol.VideoCodecHEVC {
		if relay && effectiveRelayCapBps(relayCapKbps) < 12_000_000 {
			return false
		}
		if settings.ChromaSubsampling != protocol.ChromaSubsampling444 {
			return false
		}
		if s != nil && s.peer != nil {
			return s.hevc444TrackNegotiated.Load()
		}
		if s != nil && s.hevc444Negotiated() {
			return true
		}
	}
	return effectiveChroma444WithRelayCap(settings, codec, encoder, relay, relayCapKbps)
}

func (s *liveSession) currentVideoEncoderFingerprint() (videoEncoderFingerprint, bool) {
	if s == nil {
		return videoEncoderFingerprint{}, false
	}
	monitor, ok := s.currentMonitor()
	if !ok {
		return videoEncoderFingerprint{}, false
	}
	codec := s.currentVideoCodec()
	encoder, _ := s.selectVideoEncoder(codec)
	settings := s.currentVideoSettings()
	relay := s.relayTransport.Load()
	relayCapKbps := int(s.relayMaxBitrateKbps.Load())
	fileActive := s.fileTransferActive()
	width, height := videoFrameSizeForCodecWithRelayCap(settings, relay, codec, relayCapKbps)
	fps := effectiveVideoFPSWithRelayCap(codec, settings.FPS, width, height, relay, monitor.RefreshRate, relayCapKbps)
	if fileActive {
		fps = min(fps, 15)
	}
	scale := int(s.videoBitrateScale.Load())
	if scale <= 0 {
		scale = 100
	}
	chroma444 := s.effectiveSessionChroma444(settings, codec, encoder, relay, relayCapKbps)
	bitrateBps := effectiveVideoBitrateForEncoderWithRelayCap(width, height, fps, encoder, chroma444, relay, fileActive, scale, settings.MaxBitrateKbps, relayCapKbps)
	hideCursor := s.effectiveHideRemoteCursor(settings)
	encoderSpeed := s.activeEncoderSpeedWithChroma(encoder, settings, width, height, fps, chroma444)
	return videoEncoderFingerprint{
		codec:         codec,
		encoder:       encoder,
		width:         width,
		height:        height,
		fps:           fps,
		bitrateBps:    bitrateBps,
		chroma444:     chroma444,
		hideCursor:    hideCursor,
		encoderSpeed:  encoderSpeed,
		monitorID:     monitor.ID,
		monitorBounds: monitor.Bounds,
		relay:         relay,
		relayCapKbps:  relayCapKbps,
		allowNative:   !s.disableNativeCapture.Load(),
	}, true
}

// currentRefreshRate returns the refresh rate of the selected monitor from the
// cached monitor list (never enumerating displays), or 0 when unknown.
func (s *liveSession) currentRefreshRate() int {
	if s == nil {
		return 0
	}
	id := int(s.monitorID.Load())
	s.monitorsMu.RLock()
	defer s.monitorsMu.RUnlock()
	if id >= 0 {
		for _, monitor := range s.monitors {
			if monitor.ID == id {
				return monitor.RefreshRate
			}
		}
	}
	if def, ok := capture.DefaultMonitor(s.monitors); ok {
		return def.RefreshRate
	}
	return 0
}

func (s *liveSession) currentVideoCodec() protocol.VideoCodec {
	if value := s.videoCodec.Load(); value != nil {
		if codec, ok := value.(protocol.VideoCodec); ok {
			return codec
		}
	}
	return protocol.VideoCodecAuto
}

func (s *liveSession) snapshotVideoCodecs() []protocol.VideoCodec {
	if s == nil {
		return nil
	}
	s.videoCodecMu.Lock()
	out := append([]protocol.VideoCodec(nil), s.videoCodecs...)
	s.videoCodecMu.Unlock()
	return out
}

func (s *liveSession) setVideoCodec(codec protocol.VideoCodec) {
	s.videoCodec.Store(codec)
}

func (s *liveSession) resetVideoCodecStreamState() {
	s.videoEncoderRunGen.Add(1)
	s.videoFrameSent.Store(false)
	s.videoFrameAt.Store(0)
	s.pendingKeyframe.Store(false)
	s.stopPendingKeyframeTimer()
	s.stopKeyframeRescueTimer()
	s.videoMidStreamStalls.Store(0)
	s.disableNativeEncoder.Store(false)
	s.resetPLIBurstState()
}

func (s *liveSession) fallbackVideo(reason string, requested protocol.VideoCodec) bool {
	return s.fallbackVideoFrom(s.currentVideoCodec(), reason, requested)
}

func (s *liveSession) fallbackVideoFrom(failedCodec protocol.VideoCodec, reason string, requested protocol.VideoCodec) bool {
	s.videoCodecMu.Lock()
	current := s.currentVideoCodec()
	if failedCodec != "" && current != failedCodec {
		s.videoCodecMu.Unlock()
		s.sendVideoPolicy()
		return true
	}
	next := protocol.NormalizeVideoCodec(requested)
	if next != "" && next != protocol.VideoCodecAuto && !protocol.VideoCodecSupported(next, s.videoCodecs) {
		if next != current && len(s.videoCodecs) > 0 && protocol.VideoCodecSupported(current, s.videoCodecs) {
			s.videoCodecMu.Unlock()
			s.sendVideoPolicy()
			return true
		}
		s.videoCodecMu.Unlock()
		s.reportVideoFailure(errors.New(reason))
		return false
	}
	if next == protocol.VideoCodecAuto {
		next = protocol.NextVideoFallback(current, s.videoCodecs)
	}
	if next == protocol.VideoCodecAuto || !protocol.VideoCodecSupported(next, s.videoCodecs) {
		s.videoCodecMu.Unlock()
		s.reportVideoFailure(errors.New(reason))
		return false
	}
	if next == current {
		s.videoCodecMu.Unlock()
		s.sendVideoPolicy()
		return true
	}
	if len(s.videoCodecs) > 1 {
		filtered := make([]protocol.VideoCodec, 0, len(s.videoCodecs)-1)
		for _, c := range s.videoCodecs {
			if c != current {
				filtered = append(filtered, c)
			}
		}
		if len(filtered) > 0 {
			s.videoCodecs = filtered
		}
	}
	s.setVideoCodec(next)
	if prev := s.videoSettings.Load(); prev != nil {
		updated := *prev
		updated.Codec = next
		s.videoSettings.Store(&updated)
	}
	s.resetVideoCodecStreamState()
	s.videoCodecMu.Unlock()
	if s.agent != nil {
		s.agent.log.Warn("video codec fallback", "from", current, "to", next, "reason", reason)
	}
	s.sendVideoPolicy()
	s.requestVideoReconfigure()
	return true
}

func (s *liveSession) fileTransferActive() bool {
	return s.incomingFileActive.Load() || s.outgoingFileActive.Load()
}

func (s *liveSession) setIncomingFileActive(active bool) {
	s.setFileActiveFlag(&s.incomingFileActive, active)
}

func (s *liveSession) setOutgoingFileActive(active bool) {
	s.setFileActiveFlag(&s.outgoingFileActive, active)
}

func (s *liveSession) setFileActiveFlag(flag *atomic.Bool, active bool) {
	if flag.Swap(active) == active {
		return
	}
	if s.headless || s.agentOnly || s.shellOnly || s.filesOnly || s.portForwardOnly {
		return
	}
	s.requestVideoReconfigure()
	s.sendVideoPolicy()
}

func normalizeCandidateHost(raw string) string {
	return strings.ToLower(strings.TrimSpace(strings.Trim(raw, "[]")))
}

// matchTURNNodeMaxKbps resolves the effective TURN node bitrate cap (in kbps)
// for the actually-selected ICE relay candidate address against creds.
// Returns (capKbps, true) when a node matched (capKbps may be 0 for a legacy
// official node whose cap falls back to the 3.2 Mbps default), or (0, false)
// when no node could be identified.
func matchTURNNodeMaxKbps(creds client.ICECredentials, relayAddr string, lookupIP func(string) ([]net.IP, error)) (int, bool) {
	nodes := client.ExtractTURNNodes(creds)
	if len(nodes) == 0 {
		return 0, false
	}
	normAddr := normalizeCandidateHost(relayAddr)
	relayIP := net.ParseIP(normAddr)
	if normAddr != "" {
		for _, n := range nodes {
			nodeHost := normalizeCandidateHost(n.Host)
			if nodeHost == "" {
				continue
			}
			if nodeHost == normAddr {
				return client.TURNNodeMaxKbps(creds, n.Host), true
			}
			if relayIP != nil {
				if nodeIP := net.ParseIP(nodeHost); nodeIP != nil && nodeIP.Equal(relayIP) {
					return client.TURNNodeMaxKbps(creds, n.Host), true
				}
			}
		}
		if relayIP != nil && lookupIP != nil {
			for _, n := range nodes {
				nodeHost := normalizeCandidateHost(n.Host)
				if nodeHost == "" || net.ParseIP(nodeHost) != nil {
					continue
				}
				ips, err := lookupIP(nodeHost)
				if err != nil {
					continue
				}
				for _, ip := range ips {
					if ip != nil && ip.Equal(relayIP) {
						return client.TURNNodeMaxKbps(creds, n.Host), true
					}
				}
			}
		}
	}
	if len(nodes) == 1 {
		return client.TURNNodeMaxKbps(creds, nodes[0].Host), true
	}
	return 0, false
}

func lookupTURNNodeIPs(host string) ([]net.IP, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	return net.DefaultResolver.LookupIP(ctx, "ip", host)
}

func (s *liveSession) syncPeerVideoWireRateCap() {
	if s == nil || s.peer == nil {
		return
	}
	if !s.relayTransport.Load() {
		s.peer.SetVideoWireRateCap(0)
		return
	}
	relayCapBps := effectiveRelayCapBps(int(s.relayMaxBitrateKbps.Load()))
	if relayCapBps <= 0 {
		s.peer.SetVideoWireRateCap(0)
		return
	}
	wireCeiling := max(minVideoBitrateBps, relayCapBps*rtpRelayWireCeilingNum/rtpRelayWireCeilingDen)
	s.peer.SetVideoWireRateCap(wireCeiling)
}

func (s *liveSession) applySelectedCandidatePair(localTyp webrtc.ICECandidateType, localAddr string, remoteTyp webrtc.ICECandidateType, remoteAddr string, lookupIP func(string) ([]net.IP, error)) (relay, changed bool, relayCapKbps int) {
	s.transportState.mu.Lock()
	defer s.transportState.mu.Unlock()

	cachedLookup := lookupIP
	if lookupIP != nil {
		cachedLookup = func(host string) ([]net.IP, error) {
			key := normalizeCandidateHost(host)
			if key != "" && s.transportState.turnDNSCache != nil {
				if ips, ok := s.transportState.turnDNSCache[key]; ok {
					return ips, nil
				}
			}
			ips, err := lookupIP(host)
			if err == nil && len(ips) > 0 && key != "" {
				if s.transportState.turnDNSCache == nil {
					s.transportState.turnDNSCache = make(map[string][]net.IP)
				}
				s.transportState.turnDNSCache[key] = append([]net.IP(nil), ips...)
			}
			return ips, err
		}
	}

	relay = localTyp == webrtc.ICECandidateTypeRelay || remoteTyp == webrtc.ICECandidateTypeRelay
	wanDirect := !relay && (localTyp == webrtc.ICECandidateTypeSrflx || localTyp == webrtc.ICECandidateTypePrflx ||
		remoteTyp == webrtc.ICECandidateTypeSrflx || remoteTyp == webrtc.ICECandidateTypePrflx)
	s.wanDirectTransport.Store(wanDirect)
	relayChanged := s.relayTransport.Swap(relay) != relay
	capChanged := false
	relayCapKbps = int(s.relayMaxBitrateKbps.Load())
	if relay {
		addrs := make([]string, 0, 2)
		if localTyp == webrtc.ICECandidateTypeRelay && strings.TrimSpace(localAddr) != "" {
			addrs = append(addrs, localAddr)
		}
		if remoteTyp == webrtc.ICECandidateTypeRelay && strings.TrimSpace(remoteAddr) != "" {
			addrs = append(addrs, remoteAddr)
		}
		matched := false
		for _, addr := range addrs {
			if matchedCap, ok := matchTURNNodeMaxKbps(s.iceCreds, addr, cachedLookup); ok {
				if int(s.relayMaxBitrateKbps.Swap(int32(matchedCap))) != matchedCap {
					capChanged = true
				}
				relayCapKbps = matchedCap
				matched = true
				break
			}
		}
		if !matched && len(addrs) == 0 {
			if matchedCap, ok := matchTURNNodeMaxKbps(s.iceCreds, "", cachedLookup); ok {
				if int(s.relayMaxBitrateKbps.Swap(int32(matchedCap))) != matchedCap {
					capChanged = true
				}
				relayCapKbps = matchedCap
			}
		}
	}
	changed = relayChanged || capChanged
	s.syncPeerVideoWireRateCap()
	if changed {
		s.resetAdaptiveBitrateCeiling()
		s.videoBitrateScale.Store(100)
		// Re-evaluate applyVideoSettings with the original requested codec so
		// Auto mode can switch (e.g. VP9 -> SVT-AV1 preset 8) when TURN caps
		// resolution from 1440p down to 1080p, or unlock 4:4:4 on wide TURN.
		if !s.headless && !s.agentOnly && !s.shellOnly && !s.filesOnly && !s.portForwardOnly {
			if prev := s.videoSettings.Load(); prev != nil {
				reEval := *prev
				if req, ok := s.requestedVideoCodec.Load().(protocol.VideoCodec); ok && req != "" {
					reEval.Codec = req
				}
				s.applyVideoSettings(&reEval)
			}
		}
		s.requestVideoReconfigure()
		s.sendVideoPolicy()
	}
	return relay, changed, relayCapKbps
}

const startupRelayProbeTimeout = 150 * time.Millisecond

func (s *liveSession) tryApplySelectedCandidatePair(peer *session.Peer) bool {
	if peer == nil {
		return false
	}
	pair, err := peer.SelectedCandidatePair()
	if err != nil || pair == nil || pair.Local == nil || pair.Remote == nil {
		return false
	}
	relay, changed, relayCapKbps := s.applySelectedCandidatePair(
		pair.Local.Typ, pair.Local.Address,
		pair.Remote.Typ, pair.Remote.Address,
		lookupTURNNodeIPs,
	)
	firstDetection := !s.relayTransportDetected.Swap(true)
	if (firstDetection || changed) && s.agent != nil {
		s.agent.log.Info(
			"selected transport",
			"relay", relay,
			"relay_max_bitrate_kbps", relayCapKbps,
			"local_type", pair.Local.Typ.String(),
			"local_addr", pair.Local.Address,
			"local_port", pair.Local.Port,
			"remote_type", pair.Remote.Typ.String(),
			"remote_addr", pair.Remote.Address,
			"remote_port", pair.Remote.Port,
		)
	}
	return true
}

// probeRelayTransportBounded synchronously probes SelectedCandidatePair for up
// to maxWait before starting the first video encoder so Auto-transport TURN
// sessions do not cold-start at P2P 12-16 Mbps only to immediately restart.
func (s *liveSession) probeRelayTransportBounded(ctx context.Context, peer *session.Peer, maxWait time.Duration) bool {
	if peer == nil {
		return false
	}
	if s.tryApplySelectedCandidatePair(peer) {
		return true
	}
	if maxWait <= 0 {
		return false
	}
	deadline := time.Now().Add(maxWait)
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return false
		case <-ticker.C:
			if s.tryApplySelectedCandidatePair(peer) {
				return true
			}
		}
	}
	return false
}

func (s *liveSession) detectRelayTransport(peer *session.Peer) {
	if peer == nil {
		return
	}
	// Always re-check selected candidate pair even if relayTransportDetected
	// was previously set so ICE transitions (e.g. Relay -> P2P) update
	// relayTransport and SetVideoWireRateCap cleanly.
	if s.tryApplySelectedCandidatePair(peer) {
		return
	}
	for attempt := 0; attempt < 10; attempt++ {
		if s.ctx != nil && s.ctx.Err() != nil {
			return
		}
		if s.tryApplySelectedCandidatePair(peer) {
			return
		}
		delay := time.Duration(50*(attempt+1)) * time.Millisecond
		if delay > 300*time.Millisecond {
			delay = 300 * time.Millisecond
		}
		time.Sleep(delay)
	}
	if !s.relayTransportDetected.Load() && s.agent != nil {
		s.agent.log.Warn("could not determine selected transport")
	}
}

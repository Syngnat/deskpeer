package agentapp

import (
	"runtime"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
	"syngnat.top/deskpeer/internal/vdd"
)

var (
	monitorWatchFastInterval            = 2 * time.Second
	monitorWatchSteadyInterval          = 5 * time.Second
	lowResMonitorWakeCooldown           = 3 * time.Second
	nativeCaptureAutoRecoveryCooldowns  = []time.Duration{10 * time.Second, 30 * time.Second}
	shouldAutoWakeLowResMonitorPlatform = func() bool { return runtime.GOOS == "windows" }
)

func monitorInfosFromCapture(monitors []capture.Monitor) []protocol.MonitorInfo {
	out := make([]protocol.MonitorInfo, 0, len(monitors))
	for _, m := range monitors {
		out = append(out, protocol.MonitorInfo{
			ID:          m.ID,
			Name:        m.Name,
			Width:       m.CaptureWidth(),
			Height:      m.CaptureHeight(),
			RefreshRate: m.RefreshRate,
			Primary:     m.Primary,
		})
	}
	return out
}

func monitorSnapshotsEqual(a []protocol.MonitorInfo, activeA int, b []protocol.MonitorInfo, activeB int) bool {
	if activeA != activeB || len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func monitorGeometryChanged(a, b []protocol.MonitorInfo) bool {
	if len(a) != len(b) {
		return true
	}
	for i := range a {
		if a[i].ID != b[i].ID || a[i].Width != b[i].Width || a[i].Height != b[i].Height {
			return true
		}
	}
	return false
}

func isSimulatedFallbackMonitor(m capture.Monitor) bool {
	w, h := m.CaptureWidth(), m.CaptureHeight()
	if w <= 0 || h <= 0 {
		return false
	}
	return vdd.IsLowResFallbackMode(vdd.Mode{Width: uint32(w), Height: uint32(h)})
}

func isPermanentNativeCaptureError(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "unsupported dxgi desktop pixel format")
}

func (s *liveSession) markNativeCaptureDisabled(permanent bool) {
	if s == nil {
		return
	}
	s.disableNativeCapture.Store(true)
	if permanent {
		s.nativeCapturePermanent.Store(true)
		s.nativeCaptureFallbackAt.Store(0)
		return
	}
	s.nativeCaptureFallbackAt.Store(time.Now().UnixNano())
}

func (s *liveSession) resetNativeCaptureFallbackState() {
	if s == nil {
		return
	}
	s.disableNativeCapture.Store(false)
	s.nativeCapturePermanent.Store(false)
	s.nativeCaptureFallbackAt.Store(0)
	s.nativeCaptureRetryCount.Store(0)
}

func (s *liveSession) markNativeCaptureHealthy() {
	if s == nil {
		return
	}
	s.nativeCaptureFallbackAt.Store(0)
	s.nativeCaptureRetryCount.Store(0)
}

func (s *liveSession) tryAutoRecoverNativeCapture(now time.Time) bool {
	if s == nil || !s.disableNativeCapture.Load() || s.nativeCapturePermanent.Load() {
		return false
	}
	if sessionLockedCheckFn() || screenLockedCheckFn() {
		return false
	}
	fallbackAt := s.nativeCaptureFallbackAt.Load()
	if fallbackAt <= 0 {
		return false
	}
	attempts := int(s.nativeCaptureRetryCount.Load())
	if attempts >= len(nativeCaptureAutoRecoveryCooldowns) {
		return false
	}
	cooldown := nativeCaptureAutoRecoveryCooldowns[attempts]
	if now.Sub(time.Unix(0, fallbackAt)) < cooldown {
		return false
	}
	if !s.nativeCaptureRetryCount.CompareAndSwap(int32(attempts), int32(attempts+1)) {
		return false
	}
	s.nativeCaptureFallbackAt.Store(0)
	s.disableNativeCapture.Store(false)
	if s.agent != nil && s.agent.log != nil {
		s.agent.log.Info("retrying native DXGI capture after fallback cooldown",
			"attempt", attempts+1, "cooldown", cooldown)
	}
	return true
}

func (s *liveSession) maybeWakeSimulatedMonitor(monitors []capture.Monitor) {
	if s == nil || !shouldAutoWakeLowResMonitorPlatform() {
		return
	}
	if len(monitors) != 1 || !isSimulatedFallbackMonitor(monitors[0]) {
		return
	}
	now := time.Now().UnixNano()
	prev := s.lastLowResWakeAt.Load()
	if prev > 0 && time.Duration(now-prev) < lowResMonitorWakeCooldown {
		return
	}
	if !s.lastLowResWakeAt.CompareAndSwap(prev, now) {
		return
	}
	go wakeDisplayForCaptureFn()
}

func (s *liveSession) hasMonitorWatchBaseline() bool {
	if s == nil {
		return false
	}
	return s.hasSentMonitors.Load() || s.monitorsProviderFn != nil
}

func (s *liveSession) monitorWatchInterval(mon capture.Monitor) time.Duration {
	if isSimulatedFallbackMonitor(mon) || (s != nil && s.disableNativeCapture.Load()) {
		if monitorWatchFastInterval > 0 {
			return monitorWatchFastInterval
		}
		return 2 * time.Second
	}
	if monitorWatchSteadyInterval > 0 {
		return monitorWatchSteadyInterval
	}
	return 5 * time.Second
}

func (s *liveSession) recordPublishedMonitors(out []protocol.MonitorInfo, activeID int) {
	s.lastSentMonitorsMu.Lock()
	s.lastSentMonitors = append([]protocol.MonitorInfo(nil), out...)
	s.lastSentMonitorID = activeID
	s.hasSentMonitors.Store(true)
	s.lastSentMonitorsMu.Unlock()
}

func (s *liveSession) sendMonitorSnapshot(out []protocol.MonitorInfo, activeID int) {
	control := s.controlChannel()
	if control == nil {
		return
	}
	if err := session.SendControl(control, protocol.ControlMessage{
		Type:      protocol.ControlMonitors,
		Monitors:  out,
		MonitorID: activeID,
	}); err != nil && s.agent != nil && s.agent.log != nil {
		s.agent.log.Debug("send monitors", "err", err)
	}
}

func (s *liveSession) reexpandVideoSettingsForMonitor(activeMon capture.Monitor, force bool) bool {
	if s == nil {
		return false
	}
	nativeW, nativeH := activeMon.CaptureWidth(), activeMon.CaptureHeight()
	if nativeW <= 0 || nativeH <= 0 {
		return false
	}
	prev := s.videoSettings.Load()
	if prev == nil {
		return false
	}
	wasNative := s.videoSettingsWasNative.Load()
	prevWasLowRes := vdd.IsLowResFallbackMode(vdd.Mode{
		Width:  uint32(max(prev.Width, 0)),
		Height: uint32(max(prev.Height, 0)),
	}) && (nativeW > prev.Width || nativeH > prev.Height)
	exceedsNewNative := prev.Width > nativeW || prev.Height > nativeH
	sameAsNewNative := prev.Width == nativeW && prev.Height == nativeH && s.videoSettingsMon.Load() == int32(activeMon.ID)
	if sameAsNewNative {
		return false
	}
	if !force && !wasNative && !prevWasLowRes && !exceedsNewNative {
		return false
	}
	preserved := &protocol.VideoSettings{
		FPS:                   prev.FPS,
		Codec:                 prev.Codec,
		MaxBitrateKbps:        prev.MaxBitrateKbps,
		ChromaSubsampling:     prev.ChromaSubsampling,
		HideRemoteCursor:      prev.HideRemoteCursor,
		ForceHideRemoteCursor: prev.ForceHideRemoteCursor,
		EncoderSpeed:          prev.EncoderSpeed,
	}
	s.applyVideoSettings(preserved)
	return true
}

// syncMonitorsTopology checks whether the host's active display list or native
// resolution changed since the last published ControlMonitors (for example,
// when a sleeping or lid-closed Windows host wakes from its temporary 1024x768
// simulated display to 1920x1080/2560x1440, or when headless VDD attaches).
// On a real change it re-expands native/low-res videoSettings, resets stale
// native-capture fallback latches, releases cached capture streams, and pushes
// an updated ControlMonitors message to the controller.
func (s *liveSession) syncMonitorsTopology(forceRefresh bool) bool {
	if s == nil {
		return false
	}
	var monitors []capture.Monitor
	if forceRefresh {
		monitors = s.refreshMonitorList()
	} else {
		monitors = s.monitorList()
	}
	if len(monitors) == 0 {
		return false
	}
	activeMon, hasActive := s.resolveMonitorLocked(monitors)
	activeID := 0
	if hasActive {
		activeID = activeMon.ID
	}
	out := monitorInfosFromCapture(monitors)
	reexpandRequested := s.reexpandVideoOnNextMonitor.Swap(false)

	s.lastSentMonitorsMu.Lock()
	hadBaseline := s.hasSentMonitors.Load()
	prevList := s.lastSentMonitors
	prevActiveID := s.lastSentMonitorID
	if !hadBaseline {
		s.lastSentMonitors = append([]protocol.MonitorInfo(nil), out...)
		s.lastSentMonitorID = activeID
		s.hasSentMonitors.Store(true)
		s.lastSentMonitorsMu.Unlock()
		if reexpandRequested && hasActive {
			s.reexpandVideoSettingsForMonitor(activeMon, true)
			s.sendMonitorSnapshot(out, activeID)
			return true
		}
		return false
	}
	if !reexpandRequested && monitorSnapshotsEqual(prevList, prevActiveID, out, activeID) {
		s.lastSentMonitorsMu.Unlock()
		return false
	}
	geomChanged := monitorGeometryChanged(prevList, out) || prevActiveID != activeID
	s.lastSentMonitors = append([]protocol.MonitorInfo(nil), out...)
	s.lastSentMonitorID = activeID
	s.lastSentMonitorsMu.Unlock()

	if geomChanged || reexpandRequested {
		s.resetNativeCaptureFallbackState()
		s.releaseCachedVideoCapture()
		if hasActive {
			s.reexpandVideoSettingsForMonitor(activeMon, reexpandRequested)
		}
	}
	if s.agent != nil && s.agent.log != nil && hasActive {
		s.agent.log.Info("host display topology changed; resyncing monitors",
			"monitor_id", activeID, "width", activeMon.CaptureWidth(), "height", activeMon.CaptureHeight(),
			"refresh_hz", activeMon.RefreshRate, "count", len(out))
	}
	s.sendMonitorSnapshot(out, activeID)
	s.maybeWakeSimulatedMonitor(monitors)
	return true
}

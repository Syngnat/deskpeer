package agentapp

import (
	"errors"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/vdd"
)

const (
	defaultHeadlessVDDCooldown        = 15 * time.Second
	headlessTransientTriggerThreshold = 3
	noMonitorDesktopUnavailableMsg    = "No active display detected (laptop lid closed or monitor off). Open the lid, or enable DeskPeer System Service and Virtual Display Driver in Settings on the remote PC."
)

var errHeadlessVDDCooldown = errors.New("headless virtual display retry cooling down")

type headlessVDDHandle interface {
	Stop()
}

type headlessVDDController struct {
	mu           sync.Mutex
	gen          uint64
	active       bool
	handle       headlessVDDHandle
	lastFailedAt time.Time
	cooldown     time.Duration
	startFn      func(vdd.Mode) (headlessVDDHandle, error)
	nowFn        func() time.Time
}

func startDefaultHeadlessVDD(preferred vdd.Mode) (headlessVDDHandle, error) {
	return vdd.StartHeadlessSession(preferred)
}

func (c *headlessVDDController) now() time.Time {
	if c.nowFn != nil {
		return c.nowFn()
	}
	return time.Now()
}

func (c *headlessVDDController) retryCooldown() time.Duration {
	if c.cooldown > 0 {
		return c.cooldown
	}
	return defaultHeadlessVDDCooldown
}

func (c *headlessVDDController) Active() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	active := c.active
	c.mu.Unlock()
	return active
}

// Ensure attaches a DeskPeerIddDriver virtual monitor when no physical display
// is available or capturable (for example, a closed Windows laptop lid or
// headless host). It serializes lifecycle with a monotonic generation counter so
// a concurrent Disable() always tears down an in-flight activation cleanly.
func (c *headlessVDDController) Ensure(preferred vdd.Mode, privacyCurtainActive bool) (bool, error) {
	if c == nil || privacyCurtainActive {
		return false, nil
	}
	now := c.now()
	c.mu.Lock()
	if c.active {
		c.mu.Unlock()
		return false, nil
	}
	if !c.lastFailedAt.IsZero() && now.Sub(c.lastFailedAt) < c.retryCooldown() {
		c.mu.Unlock()
		return false, errHeadlessVDDCooldown
	}
	myGen := c.gen
	startFn := c.startFn
	if startFn == nil {
		startFn = startDefaultHeadlessVDD
	}
	c.mu.Unlock()

	handle, err := startFn(preferred)
	if err != nil {
		if errors.Is(err, vdd.ErrAlreadyVirtual) {
			return false, nil
		}
		c.mu.Lock()
		if c.gen == myGen {
			c.lastFailedAt = c.now()
		}
		c.mu.Unlock()
		return false, err
	}

	c.mu.Lock()
	if c.gen != myGen || c.active {
		c.mu.Unlock()
		if handle != nil {
			handle.Stop()
		}
		return false, nil
	}
	c.handle = handle
	c.active = true
	c.lastFailedAt = time.Time{}
	c.mu.Unlock()
	return true, nil
}

func (c *headlessVDDController) Disable() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.gen++
	handle := c.handle
	c.handle = nil
	c.active = false
	c.lastFailedAt = time.Time{}
	c.mu.Unlock()
	if handle != nil {
		handle.Stop()
	}
}

func (a *agent) isHeadlessVDDActive() bool {
	if a == nil {
		return false
	}
	return a.headlessVDD.Active()
}

func (a *agent) disableHeadlessVDD() {
	if a == nil {
		return
	}
	a.headlessVDD.Disable()
}

func (s *liveSession) invalidateMonitorCache() {
	if s == nil {
		return
	}
	s.monitorsMu.Lock()
	s.monitors = nil
	s.monitorsAt = time.Time{}
	s.monitorsMu.Unlock()
}

func (s *liveSession) preferredHeadlessVDDMode() vdd.Mode {
	mode := vdd.Mode{Width: 1920, Height: 1080, Sync: 60}
	if s == nil {
		return mode
	}
	settings := s.currentVideoSettings()
	if settings.Width > 0 && settings.Height > 0 {
		candidate := vdd.Mode{
			Width:  uint32(settings.Width),
			Height: uint32(settings.Height),
		}
		// Never clone Windows's low-res simulated fallback display (e.g.
		// 1024x768) onto a newly created headless virtual display.
		if !vdd.IsLowResFallbackMode(candidate) {
			mode.Width = candidate.Width
			mode.Height = candidate.Height
		}
	}
	if settings.FPS >= 60 {
		mode.Sync = uint32(settings.FPS)
	}
	return mode
}

func (s *liveSession) tryActivateHeadlessVDD(reason string) (bool, error) {
	if s == nil || s.agent == nil || s.headless || s.agentOnly || s.shellOnly || s.filesOnly || s.portForwardOnly {
		return false, nil
	}
	// Only skip headless VDD when a VDD-backed privacy curtain already owns
	// display topology. A non-VDD DWM overlay curtain (Windows 10 2004+ / Win11
	// WDA_EXCLUDEFROMCAPTURE) does not own display topology and must NOT block
	// automatic virtual-display recovery when DXGI times out on a lid-closed or
	// stalled physical output.
	if s.privacyCurtain.Load() && s.curtainGuard.topologyChanged.Load() {
		return false, nil
	}
	activated, err := s.agent.headlessVDD.Ensure(s.preferredHeadlessVDDMode(), false)
	if err != nil {
		return false, err
	}
	if !activated {
		return false, nil
	}
	if s.privacyCurtain.Load() {
		// Headless VDD disconnects physical displays in hardware/CCD, making
		// the DWM blackout overlay redundant; tear down any DWM overlay cleanly.
		s.agent.disablePrivacyCurtain()
		s.curtainGuard.topologyChanged.Store(true)
	}
	s.invalidateMonitorCache()
	s.releaseCachedVideoCapture()
	s.monitorID.Store(-1)
	s.resetNativeCaptureFallbackState()
	s.reexpandVideoOnNextMonitor.Store(true)
	s.sendMonitors()
	s.addHostAudit("display", "检测到合盖或无可用物理显示器，已自动挂载 DeskPeer 虚拟显示器")
	if s.agent.log != nil {
		s.agent.log.Info("activated headless virtual display", "session_id", s.id, "reason", reason)
	}
	return true, nil
}

func transientCaptureWarningForError(err error) (protocol.ErrorCode, string) {
	if err != nil && errors.Is(err, errNoMonitorAvailable) {
		return protocol.ErrorCodeDesktopUnavailable, noMonitorDesktopUnavailableMsg
	}
	return transientCaptureWarningError()
}

var errNoMonitorAvailable = errors.New("no monitor is available for RTP capture")

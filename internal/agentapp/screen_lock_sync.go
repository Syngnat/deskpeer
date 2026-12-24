package agentapp

import (
	"context"
	"runtime"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
	"syngnat.top/deskpeer/internal/winlock"
)

const screenLockPollInterval = 400 * time.Millisecond

var hostScreenLockedFn = defaultHostScreenLocked

func defaultHostScreenLocked() bool {
	switch runtime.GOOS {
	case "darwin":
		return capture.ScreenLocked()
	case "windows":
		// Query WTS session lock state rather than ActiveInputDesktopName("Winlogon")
		// so Windows UAC elevation prompts are not misclassified as a locked screen.
		return winlock.IsActiveConsoleLocked()
	default:
		return false
	}
}

func (s *liveSession) startScreenLockSync() {
	if s == nil || s.agentOnly || s.filesOnly || s.portForwardOnly || s.headless || s.shellOnly {
		return
	}
	s.screenLockSyncOnce.Do(func() {
		ctx := s.ctx
		if ctx == nil {
			ctx = context.Background()
		}
		go s.runScreenLockSync(ctx)
	})
}

func (s *liveSession) runScreenLockSync(ctx context.Context) {
	ticker := time.NewTicker(screenLockPollInterval)
	defer ticker.Stop()
	pollLocked := func() bool {
		locked := hostScreenLockedFn()
		s.pushHostLockStateHint(locked)
		if !locked && s.deferredAutoCurtain.Load() {
			go s.applyDeferredPrivacyCurtainAfterUnlock(true, 350*time.Millisecond)
		}
		return locked
	}
	runScreenLockSyncLoop(ctx, s.done, ticker.C, pollLocked, func(locked bool) bool {
		control := s.controlChannel()
		if control == nil || control.ReadyState() != webrtc.DataChannelStateOpen {
			return false
		}
		v := locked
		return session.SendControl(control, protocol.ControlMessage{
			Type:   protocol.ControlScreenLockState,
			Locked: &v,
		}) == nil
	})
}

func runScreenLockSyncLoop(
	ctx context.Context,
	done <-chan struct{},
	ticks <-chan time.Time,
	isLockedFn func() bool,
	sendFn func(locked bool) bool,
) {
	if isLockedFn == nil || sendFn == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}

	// Track last reported lock state. Start from unlocked (false) so unlocked
	// sessions emit zero redundant traffic, while already-locked sessions emit
	// locked=true immediately upon control channel open.
	lastKnown := false
	emitIfChanged := func() {
		locked := isLockedFn()
		if locked == lastKnown {
			return
		}
		if sendFn(locked) {
			lastKnown = locked
		}
	}

	emitIfChanged()

	for {
		select {
		case <-ctx.Done():
			return
		case <-done:
			return
		case _, ok := <-ticks:
			if !ok {
				return
			}
			emitIfChanged()
		}
	}
}

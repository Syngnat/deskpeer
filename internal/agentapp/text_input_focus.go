package agentapp

import (
	"context"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

var (
	focusedTextInputSupportedFn = input.FocusedTextInputSupported
	focusedTextInputAtFn        = input.IsFocusedTextInputAt

	// defaultTextFocusProbeDelays defines incremental delays after a primary mouse
	// click release:
	//   - 35ms: fast hit for native Win32 / Notepad / Terminal / active apps
	//   - +85ms (120ms): window activation and async UI focus handoff
	//   - +140ms (260ms) & +220ms (480ms): Chromium/Electron first-click lazy
	//     WM_GETOBJECT accessibility tree activation
	//   - +270ms (750ms): Windows/macOS lock-screen curtain slide-up to password box
	defaultTextFocusProbeDelays = []time.Duration{
		35 * time.Millisecond,
		85 * time.Millisecond,
		140 * time.Millisecond,
		220 * time.Millisecond,
		270 * time.Millisecond,
	}
)

func isMobileControllerOS(controllerOS string) bool {
	switch strings.ToLower(strings.TrimSpace(controllerOS)) {
	case "android", "ios":
		return true
	default:
		return false
	}
}

func isPrimaryMouseRelease(ev input.Event) bool {
	if ev.Type != "mouse" || ev.Action != "up" {
		return false
	}
	btn := strings.ToLower(strings.TrimSpace(ev.Button))
	return btn == "" || btn == "left"
}

type textInputFocusProber struct {
	mu     sync.Mutex
	gen    uint64
	cancel context.CancelFunc

	delays  []time.Duration
	afterFn func(time.Duration) <-chan time.Time
	probeFn func() (bool, bool)
	sendFn  func()
}

func (p *textInputFocusProber) schedule(parent context.Context, probeFn func() (bool, bool), sendFn func()) {
	if p == nil || parent == nil || parent.Err() != nil {
		return
	}
	if probeFn == nil {
		probeFn = p.probeFn
	}
	if probeFn == nil {
		probeFn = input.IsFocusedTextInput
	}
	if sendFn == nil {
		sendFn = p.sendFn
	}
	if sendFn == nil {
		return
	}
	delays := p.delays
	if len(delays) == 0 {
		delays = defaultTextFocusProbeDelays
	}
	afterFn := p.afterFn

	p.mu.Lock()
	if p.cancel != nil {
		p.cancel()
	}
	p.gen++
	myGen := p.gen
	ctx, cancel := context.WithCancel(parent)
	p.cancel = cancel
	p.mu.Unlock()

	go func() {
		defer func() {
			cancel()
			p.mu.Lock()
			if p.gen == myGen {
				p.cancel = nil
			}
			p.mu.Unlock()
		}()
		for _, d := range delays {
			if d > 0 {
				if afterFn != nil {
					select {
					case <-ctx.Done():
						return
					case <-afterFn(d):
					}
				} else {
					timer := time.NewTimer(d)
					select {
					case <-ctx.Done():
						timer.Stop()
						return
					case <-timer.C:
					}
				}
			}
			if ctx.Err() != nil {
				return
			}
			focused, ok := probeFn()
			if ctx.Err() != nil {
				return
			}
			if ok && focused {
				sendFn()
				return
			}
		}
	}()
}

func (s *liveSession) shouldProbeTextInputFocus() bool {
	if s == nil || s.ctx == nil || s.ctx.Err() != nil {
		return false
	}
	if !focusedTextInputSupportedFn() {
		return false
	}
	if !isMobileControllerOS(s.controllerOS) {
		return false
	}
	if s.headless || s.shellOnly || s.filesOnly || s.portForwardOnly || s.agentOnly {
		return false
	}
	return s.inputPermitted("key") || s.inputPermitted("text")
}

func buildTextInputFocusQuery(ev input.Event, hostLocked bool) input.TextInputFocusQuery {
	return input.TextInputFocusQuery{
		HasPoint:         !ev.Relative,
		NormX:            ev.X,
		NormY:            ev.Y,
		UseCursorPos:     ev.Relative,
		AllowNonHitFocus: hostLocked,
	}
}

func (s *liveSession) maybeProbeTextInputFocusAfterClick(ev input.Event) {
	if !s.shouldProbeTextInputFocus() {
		return
	}
	// Re-evaluate hostScreenLockedFn on every delayed probe rather than freezing
	// the lock state at click time: if the user clicked the lock-screen submit
	// arrow and Windows/macOS finishes unlocking before probe 2..5 runs, the
	// newly revealed desktop must immediately enforce click-point hit-testing.
	probeFn := func() (bool, bool) {
		return focusedTextInputAtFn(buildTextInputFocusQuery(ev, hostScreenLockedFn()))
	}
	sendFn := s.textFocusProber.sendFn
	if sendFn == nil {
		sendFn = func() {
			control := s.controlChannel()
			if control == nil {
				return
			}
			enabled := true
			_ = session.SendControl(control, protocol.ControlMessage{
				Type:    protocol.ControlTextInputFocus,
				Enabled: &enabled,
			})
		}
	}
	s.textFocusProber.schedule(s.ctx, probeFn, sendFn)
}

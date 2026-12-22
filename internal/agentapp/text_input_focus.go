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

// defaultTextFocusProbeDelays defines incremental delays after a primary mouse
// click release:
//   - 35ms: fast hit for native Win32 / Notepad / Terminal / active apps
//   - +85ms (120ms): window activation and async UI focus handoff
//   - +140ms (260ms) & +220ms (480ms): Chromium/Electron first-click lazy
//     WM_GETOBJECT accessibility tree activation
//   - +270ms (750ms): Windows/macOS lock-screen curtain slide-up to password box
var defaultTextFocusProbeDelays = []time.Duration{
	35 * time.Millisecond,
	85 * time.Millisecond,
	140 * time.Millisecond,
	220 * time.Millisecond,
	270 * time.Millisecond,
}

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
	if !input.FocusedTextInputSupported() {
		return false
	}
	if !isMobileControllerOS(s.controllerOS) {
		return false
	}
	if s.headless || s.shellOnly || s.filesOnly || s.agentOnly {
		return false
	}
	return s.inputPermitted("key") || s.inputPermitted("text")
}

func (s *liveSession) maybeProbeTextInputFocusAfterClick() {
	if !s.shouldProbeTextInputFocus() {
		return
	}
	s.textFocusProber.schedule(s.ctx, input.IsFocusedTextInput, func() {
		control := s.controlChannel()
		if control == nil {
			return
		}
		enabled := true
		_ = session.SendControl(control, protocol.ControlMessage{
			Type:    protocol.ControlTextInputFocus,
			Enabled: &enabled,
		})
	})
}

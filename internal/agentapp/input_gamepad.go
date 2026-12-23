package agentapp

import (
	"encoding/json"
	"errors"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/protocol"
)

type sessionGamepadManager struct {
	mu         sync.Mutex
	newBackend func() input.GamepadBackend
	backends   [input.MaxGamepads]input.GamepadBackend
	missingErr bool
	warned     bool
	closed     bool
}

func (m *sessionGamepadManager) backendFactory() func() input.GamepadBackend {
	if m.newBackend != nil {
		return m.newBackend
	}
	return input.NewGamepadBackend
}

func (m *sessionGamepadManager) handleReport(report input.GamepadReport) (err error, shouldNotify bool) {
	if err := report.Validate(); err != nil {
		return err, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, false
	}
	if m.missingErr {
		return input.ErrGamepadDriverMissing, false
	}

	idx := int(report.Index)
	backend := m.backends[idx]
	if !report.Connected {
		if backend != nil {
			_ = backend.Submit(report)
			_ = backend.Close()
			m.backends[idx] = nil
		}
		return nil, false
	}

	if backend == nil {
		backend = m.backendFactory()()
		if backend == nil {
			m.missingErr = true
			notify := !m.warned
			m.warned = true
			return input.ErrGamepadDriverMissing, notify
		}
		if err := backend.Open(report.Index); err != nil {
			_ = backend.Close()
			if errors.Is(err, input.ErrGamepadDriverMissing) || errors.Is(err, input.ErrUnsupported) {
				m.missingErr = true
				notify := !m.warned
				m.warned = true
				return err, notify
			}
			return err, false
		}
		m.backends[idx] = backend
	}

	if err := backend.Submit(report); err != nil {
		if errors.Is(err, input.ErrGamepadDriverMissing) || errors.Is(err, input.ErrUnsupported) {
			m.missingErr = true
			notify := !m.warned
			m.warned = true
			return err, notify
		}
		return err, false
	}
	return nil, false
}

func (m *sessionGamepadManager) releaseAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.releaseAllLocked()
}

func (m *sessionGamepadManager) releaseAllLocked() {
	for i, backend := range m.backends {
		if backend == nil {
			continue
		}
		_ = backend.Submit(input.GamepadReport{
			Index:     uint8(i),
			Connected: false,
		})
		_ = backend.Close()
		m.backends[i] = nil
	}
}

func (m *sessionGamepadManager) close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return
	}
	m.closed = true
	m.releaseAllLocked()
}

func effectiveInputEventType(ev input.Event) string {
	switch ev.Kind {
	case input.KindMouseMove:
		return "mouse"
	case input.KindGamepad:
		return "gamepad"
	}
	if ev.Type != "" {
		return ev.Type
	}
	return ev.Kind
}

func (s *liveSession) handleGamepadReport(report input.GamepadReport) {
	if s == nil {
		return
	}
	err, notify := s.gamepads.handleReport(report)
	if err == nil {
		return
	}
	if errors.Is(err, input.ErrGamepadDriverMissing) || errors.Is(err, input.ErrUnsupported) {
		if notify {
			if s.agent != nil && s.agent.log != nil {
				s.agent.log.Warn("virtual gamepad driver unavailable", "err", err)
			}
			s.sendControlError(
				protocol.ErrorCodeInput,
				"Virtual gamepad driver is missing or inaccessible on the remote PC (install ViGEmBus on Windows or enable /dev/uinput on Linux).",
			)
		}
		return
	}
	s.reportInputError(err)
}

func (s *liveSession) releaseGamepads() {
	if s == nil {
		return
	}
	s.gamepads.releaseAll()
}

func (s *liveSession) closeGamepads() {
	if s == nil {
		return
	}
	s.gamepads.close()
}

func (s *liveSession) releaseHeldInputState() {
	if s == nil {
		return
	}
	if s.agent != nil && s.agent.injector != nil {
		if resetter, ok := s.agent.injector.(interface{ Reset() }); ok {
			resetter.Reset()
		}
	}
	s.releaseGamepads()
}

func (s *liveSession) injectRelativeMouse(event input.Event) {
	if s == nil || s.agent == nil || s.agent.injector == nil {
		return
	}
	if err := event.Validate(); err != nil {
		return
	}
	s.lastRemoteMouseAt.Store(time.Now().UnixMilli())
	var err error
	if rel, ok := s.agent.injector.(input.RelativeMouseInjector); ok {
		err = rel.InjectRelativeMouse(event.DX, event.DY)
	} else {
		err = s.agent.injector.Inject(event)
	}
	if err == nil && s.localPriority.Load() {
		// Refresh the local-preempt cursor baseline after injecting a relative
		// move, otherwise the next poll sees this injected movement as a local
		// one >12px and blocks ALL input for 1.5s (L-131).
		if cx, cy, ok := s.currentCursorPosition(); ok {
			s.lastCursorTrackAt.Store(time.Now().UnixMilli())
			s.cursorTrackStale.Store(false)
			s.cursorTrackMu.Lock()
			s.lastCursorX = cx
			s.lastCursorY = cy
			s.hasLastCursor = true
			s.cursorTrackMu.Unlock()
		} else {
			s.cursorTrackStale.Store(true)
		}
	}
	if err != nil {
		s.reportInputError(err)
	}
}

func (s *liveSession) handleInputChannelMessage(data []byte) {
	var event input.Event
	if err := json.Unmarshal(data, &event); err != nil {
		return
	}
	// Release events must always reach the queue: dropping a key/mouse up when
	// the gate closes leaves the injector's held state stuck (Ctrl stuck down
	// after a permission/pause transition, surviving reconnects). L-131.
	if event.Action != "up" && !s.inputPermitted(effectiveInputEventType(event)) {
		return
	}
	if err := event.Validate(); err != nil {
		return
	}
	if (event.Type == "mouse" || event.Kind == input.KindMouseMove) && event.Seq > 0 {
		s.advancePointerSeq(event.Seq)
	}
	s.ensureInputQueue().push(event)
}

func (s *liveSession) dispatchQueuedInput(event input.Event) {
	allowed := s.inputAllowed(effectiveInputEventType(event))
	if !allowed {
		// The gate closed while keys/buttons may be held: release them once so
		// the remote keeps no stuck modifiers (L-132).
		if s.inputGateOpen.Swap(false) {
			s.releaseHeldInputState()
		}
		if event.Action != "up" {
			return
		}
	} else {
		s.inputGateOpen.Store(true)
	}
	if isMouseMoveEvent(event) && event.Relative {
		s.injectRelativeMouse(event)
		return
	}
	if event.Kind == input.KindGamepad && event.Gamepad != nil {
		s.handleGamepadReport(*event.Gamepad)
		return
	}
	mapped, mapErr := s.mapInput(event)
	if mapErr != nil {
		s.reportInputError(mapErr)
		return
	}
	if mapped.Type == "mouse" || mapped.Kind == input.KindMouseMove {
		s.lastRemoteMouseAt.Store(time.Now().UnixMilli())
	}
	if err := s.agent.injector.Inject(mapped); err != nil {
		s.reportInputError(err)
	} else {
		if isPrimaryMouseRelease(mapped) {
			s.maybeProbeTextInputFocusAfterClick(mapped)
		}
		if (mapped.Type == "mouse" || mapped.Kind == input.KindMouseMove) && s.localPriority.Load() {
			nowMs := time.Now().UnixMilli()
			prevTrackMs := s.lastCursorTrackAt.Load()
			if mapped.Action != "move" || nowMs-prevTrackMs >= 50 {
				if cx, cy, ok := s.currentCursorPosition(); ok {
					s.lastCursorTrackAt.Store(nowMs)
					s.cursorTrackStale.Store(false)
					s.cursorTrackMu.Lock()
					s.lastCursorX = cx
					s.lastCursorY = cy
					s.hasLastCursor = true
					s.cursorTrackMu.Unlock()
				} else {
					s.cursorTrackStale.Store(true)
				}
			} else {
				// A throttled remote mouse move changed the OS cursor without
				// updating lastCursorX/Y; mark the baseline stale so
				// localPreemptActive re-syncs once instead of misreading our own
				// fast mouse flick as local operator movement (1.5s input freeze).
				s.cursorTrackStale.Store(true)
			}
		}
	}
}

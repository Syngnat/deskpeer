package agentapp

import (
	"strings"

	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/protocol"
)

func (s *liveSession) handleSystemAction(rawAction string) {
	action := strings.ToLower(strings.TrimSpace(rawAction))
	if !protocol.IsValidSystemAction(action) {
		return
	}
	// Fast, syscall-free permission gate suitable for Pion's control DataChannel
	// callback. Defer OS cursor preemption polling and PerformSystemAction
	// (Windows SendInput / macOS CoreDockSendNotification) to the serialized
	// inputQueue worker so control ping/pong and video controls never stall.
	if !s.inputPermitted("key") {
		return
	}
	if s.agent == nil || s.agent.injector == nil {
		return
	}
	s.ensureInputQueue().pushSystemAction(action)
}

func (s *liveSession) dispatchQueuedSystemAction(action string) {
	if !s.inputAllowed("key") {
		return
	}
	if s.agent == nil || s.agent.injector == nil {
		return
	}
	if err := input.PerformSystemAction(s.agent.injector, action); err != nil {
		s.reportInputError(err)
	}
}

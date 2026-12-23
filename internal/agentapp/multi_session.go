package agentapp

import (
	"errors"

	"syngnat.top/deskpeer/internal/protocol"
)

const maxHostConcurrentSessions = 16

var errTooManyHostSessions = errors.New("too many concurrent remote sessions on this device")

func (a *agent) sessionAcceptCapabilities() []string {
	return []string{
		protocol.CapabilityMultiSession,
		protocol.CapabilityVideoPause,
		protocol.CapabilityPortForward,
	}
}

func isDesktopLiveSession(s *liveSession) bool {
	return s != nil && !s.agentOnly && !s.shellOnly && !s.filesOnly && !s.portForwardOnly
}

func (a *agent) ensureSessionsMapLocked() {
	if a.sessions == nil {
		a.sessions = make(map[string]*liveSession)
	}
	if a.current != nil && a.current.id != "" {
		if _, exists := a.sessions[a.current.id]; !exists {
			a.sessions[a.current.id] = a.current
		}
	}
}

func (a *agent) primaryLiveSessionLocked() *liveSession {
	if a.current != nil {
		if len(a.sessions) == 0 {
			return a.current
		}
		if cur, ok := a.sessions[a.current.id]; ok && cur == a.current && isDesktopLiveSession(cur) {
			return cur
		}
	}
	for _, s := range a.sessions {
		if isDesktopLiveSession(s) {
			return s
		}
	}
	if a.current != nil {
		if cur, ok := a.sessions[a.current.id]; ok && cur == a.current {
			return cur
		}
	}
	var newest *liveSession
	for _, s := range a.sessions {
		if newest == nil || s.hostStartedAt.Load() >= newest.hostStartedAt.Load() {
			newest = s
		}
	}
	return newest
}

func (a *agent) sessionByID(sessionID string) *liveSession {
	if a == nil || sessionID == "" {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if s := a.sessions[sessionID]; s != nil {
		return s
	}
	if a.current != nil && a.current.id == sessionID {
		return a.current
	}
	return nil
}

func (a *agent) hasSessionID(sessionID string) bool {
	return a.sessionByID(sessionID) != nil
}

// registerLiveSession inserts ls into the host's active session table.
// At most one graphical desktop session runs at once; registering a new desktop
// session replaces only the previous desktop session while leaving concurrent
// headless shell/agent/file sessions untouched.
func (a *agent) registerLiveSession(ls *liveSession) (*liveSession, error) {
	if a == nil || ls == nil {
		return nil, errors.New("invalid live session")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureSessionsMapLocked()

	var replaced *liveSession
	if isDesktopLiveSession(ls) {
		for id, existing := range a.sessions {
			if existing != ls && isDesktopLiveSession(existing) {
				replaced = existing
				delete(a.sessions, id)
				break
			}
		}
	}
	if replaced == nil && len(a.sessions) >= maxHostConcurrentSessions {
		return nil, errTooManyHostSessions
	}
	a.sessions[ls.id] = ls
	if isDesktopLiveSession(ls) || a.current == nil || a.current == replaced {
		a.current = ls
	}
	a.current = a.primaryLiveSessionLocked()
	return replaced, nil
}

func (a *agent) unregisterLiveSession(s *liveSession) (remainingDesktop bool, remainingAny bool, nextPrimary *liveSession) {
	if a == nil || s == nil {
		return false, false, nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureSessionsMapLocked()
	if cur := a.sessions[s.id]; cur == s {
		delete(a.sessions, s.id)
	}
	if a.current == s {
		a.current = nil
	}
	a.current = a.primaryLiveSessionLocked()
	for _, existing := range a.sessions {
		if existing != nil {
			remainingAny = true
			if isDesktopLiveSession(existing) {
				remainingDesktop = true
			}
		}
	}
	return remainingDesktop, remainingAny, a.current
}

func (a *agent) takeSessionsToEnd(sessionID string) []*liveSession {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureSessionsMapLocked()
	if sessionID == "" {
		out := make([]*liveSession, 0, len(a.sessions))
		for id, s := range a.sessions {
			if s != nil {
				out = append(out, s)
			}
			delete(a.sessions, id)
		}
		if a.current != nil {
			found := false
			for _, s := range out {
				if s == a.current {
					found = true
					break
				}
			}
			if !found {
				out = append(out, a.current)
			}
		}
		a.current = nil
		return out
	}
	s := a.sessions[sessionID]
	if s == nil && a.current != nil && a.current.id == sessionID {
		s = a.current
	}
	if s == nil {
		return nil
	}
	delete(a.sessions, sessionID)
	if a.current == s {
		a.current = nil
	}
	a.current = a.primaryLiveSessionLocked()
	return []*liveSession{s}
}

func (a *agent) allLiveSessionsSnapshot() []*liveSession {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureSessionsMapLocked()
	out := make([]*liveSession, 0, len(a.sessions))
	for _, s := range a.sessions {
		if s != nil {
			out = append(out, s)
		}
	}
	return out
}

func (s *liveSession) setVideoPaused(paused bool) {
	if s == nil || s.headless || s.agentOnly || s.shellOnly || s.filesOnly || s.portForwardOnly || s.videoStopped.Load() {
		return
	}
	if paused {
		if s.videoPaused.Swap(true) {
			return
		}
		s.videoMu.Lock()
		cancel := s.videoCancel
		s.videoCancel = nil
		s.videoMu.Unlock()
		if cancel != nil {
			cancel()
		}
		if s.agent != nil && s.agent.log != nil {
			s.agent.log.Info("video stream paused by background tab", "session_id", s.id)
		}
		return
	}
	if !s.videoPaused.Swap(false) {
		return
	}
	s.resetVideoCodecStreamState()
	if s.agent != nil && s.agent.log != nil {
		s.agent.log.Info("video stream resumed for active tab", "session_id", s.id)
	}
	if s.videoEverStarted.Load() {
		s.startVideo()
	}
}

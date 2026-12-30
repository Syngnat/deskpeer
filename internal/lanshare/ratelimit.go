package lanshare

import "time"

type authFailBucket struct {
	count   int
	resetAt time.Time
}

func (s *Server) clearAuthFailures() {
	s.failMu.Lock()
	clear(s.authFails)
	s.failMu.Unlock()
}

func (s *Server) pruneAuthFailuresLocked(now time.Time) {
	for ip, bucket := range s.authFails {
		if now.After(bucket.resetAt) {
			delete(s.authFails, ip)
		}
	}
	for len(s.authFails) >= maxTrackedFailIPs {
		var oldestIP string
		var oldestReset time.Time
		for ip, bucket := range s.authFails {
			if oldestIP == "" || bucket.resetAt.Before(oldestReset) {
				oldestIP = ip
				oldestReset = bucket.resetAt
			}
		}
		if oldestIP == "" {
			break
		}
		delete(s.authFails, oldestIP)
	}
}

func (s *Server) allowAuthAttempt(remoteIP string) bool {
	now := s.nowUTC()
	s.failMu.Lock()
	defer s.failMu.Unlock()
	b, ok := s.authFails[remoteIP]
	if !ok {
		return true
	}
	if now.After(b.resetAt) {
		delete(s.authFails, remoteIP)
		return true
	}
	return b.count < maxAuthFailures
}

func (s *Server) recordAuthFailure(remoteIP string) {
	now := s.nowUTC()
	s.failMu.Lock()
	defer s.failMu.Unlock()
	b, ok := s.authFails[remoteIP]
	if !ok || now.After(b.resetAt) {
		if !ok && len(s.authFails) >= maxTrackedFailIPs {
			s.pruneAuthFailuresLocked(now)
		}
		b = authFailBucket{count: 0, resetAt: now.Add(authFailureWindow)}
	}
	b.count++
	s.authFails[remoteIP] = b
}

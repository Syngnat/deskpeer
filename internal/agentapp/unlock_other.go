//go:build !windows

package agentapp

import "syngnat.top/deskpeer/internal/hostsession"

func (s *liveSession) maybeAutoUnlockLockedScreen(_ hostsession.Policy, _ bool) {}

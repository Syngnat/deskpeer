package agentapp

import (
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

func decodeICECandidate(payload protocol.ICEPayload) webrtc.ICECandidateInit {
	mid := payload.SDPMid
	index := payload.SDPMLineIndex
	init := session.PrioritizeICECandidateInit(webrtc.ICECandidateInit{Candidate: payload.Candidate})
	if mid != "" {
		init.SDPMid = &mid
	}
	if index != 0 || mid != "" {
		init.SDPMLineIndex = &index
	}
	return init
}

func (s *liveSession) applyRemoteICE(init webrtc.ICECandidateInit) error {
	if s.addRemoteICEFn != nil {
		return s.addRemoteICEFn(init)
	}
	if s.peer == nil {
		return nil
	}
	return s.peer.AddICECandidate(init)
}

func (s *liveSession) addRemoteICE(init webrtc.ICECandidateInit) error {
	typ, proto, addr := session.SummarizeICECandidate(init.Candidate)
	if s.agent != nil && s.agent.log != nil {
		s.agent.log.Info("remote ice candidate", "type", typ, "protocol", proto, "addr", addr)
	}
	s.iceMu.Lock()
	if !s.remoteOfferReady {
		s.pendingRemoteICE = append(s.pendingRemoteICE, init)
		s.iceMu.Unlock()
		return nil
	}
	s.iceMu.Unlock()
	return s.applyRemoteICE(init)
}

func (s *liveSession) markRemoteOfferReady(queued []protocol.Envelope) {
	all := make([]webrtc.ICECandidateInit, 0, len(queued))
	for _, env := range queued {
		var payload protocol.ICEPayload
		if err := env.DecodePayload(&payload); err != nil {
			continue
		}
		typ, proto, addr := session.SummarizeICECandidate(payload.Candidate)
		if s.agent != nil && s.agent.log != nil {
			s.agent.log.Info("remote ice candidate", "type", typ, "protocol", proto, "addr", addr)
		}
		all = append(all, decodeICECandidate(payload))
	}
	s.iceMu.Lock()
	s.remoteOfferReady = true
	all = append(all, s.pendingRemoteICE...)
	s.pendingRemoteICE = nil
	s.iceMu.Unlock()
	session.SortICECandidatesIPv6First(all)
	for _, candidate := range all {
		if err := s.applyRemoteICE(candidate); err != nil {
			if s.agent != nil && s.agent.log != nil {
				s.agent.log.Debug("replay buffered ICE", "session_id", s.id, "err", err)
			}
		}
	}
}

func (s *liveSession) enqueueLocalICE(init webrtc.ICECandidateInit, send func(webrtc.ICECandidateInit)) {
	init = session.PrioritizeICECandidateInit(init)
	s.iceMu.Lock()
	if !s.localICEReady {
		s.pendingLocalICE = append(s.pendingLocalICE, init)
		s.iceMu.Unlock()
		return
	}
	s.iceMu.Unlock()
	if send != nil {
		send(init)
	}
}

func (s *liveSession) markLocalICEReady(send func(webrtc.ICECandidateInit)) {
	s.iceMu.Lock()
	if s.localICEReady {
		s.iceMu.Unlock()
		return
	}
	s.localICEReady = true
	pending := append([]webrtc.ICECandidateInit(nil), s.pendingLocalICE...)
	s.pendingLocalICE = nil
	s.iceMu.Unlock()
	session.SortICECandidatesIPv6First(pending)
	if send == nil {
		return
	}
	for _, candidate := range pending {
		send(candidate)
	}
}

package agentapp

import (
	"testing"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

func TestMarkRemoteOfferReadyMergesQueuedAndPendingIPv6First(t *testing.T) {
	v4Queued := "candidate:1 1 udp 2122260223 192.168.1.10 50000 typ host"
	v6Queued := "candidate:2 1 udp 2122194687 240e:3b0:1234::1 50001 typ host"
	v4Pending := "candidate:3 1 udp 1686052607 14.216.58.66 50002 typ srflx"
	v6Pending := "candidate:4 1 udp 1685987071 2409:8a00:1::5 50003 typ srflx"

	env1, err := protocol.NewEnvelope(protocol.TypeSignalICE, "s1", "ctrl", "tgt", protocol.ICEPayload{Candidate: v4Queued, SDPMid: "0"})
	if err != nil {
		t.Fatal(err)
	}
	env2, err := protocol.NewEnvelope(protocol.TypeSignalICE, "s1", "ctrl", "tgt", protocol.ICEPayload{Candidate: v6Queued, SDPMid: "0"})
	if err != nil {
		t.Fatal(err)
	}

	var replayed []webrtc.ICECandidateInit
	s := &liveSession{
		id: "s1",
		addRemoteICEFn: func(init webrtc.ICECandidateInit) error {
			replayed = append(replayed, init)
			return nil
		},
	}
	if err := s.addRemoteICE(decodeICECandidate(protocol.ICEPayload{Candidate: v4Pending, SDPMid: "0"})); err != nil {
		t.Fatal(err)
	}
	if err := s.addRemoteICE(decodeICECandidate(protocol.ICEPayload{Candidate: v6Pending, SDPMid: "0"})); err != nil {
		t.Fatal(err)
	}
	if len(replayed) != 0 {
		t.Fatalf("expected candidates buffered before remoteOfferReady, got %d", len(replayed))
	}

	s.markRemoteOfferReady([]protocol.Envelope{env1, env2})
	if len(replayed) != 4 {
		t.Fatalf("replayed len = %d, want 4", len(replayed))
	}
	if !session.IsGlobalIPv6CandidateSDP(replayed[0].Candidate) || !session.IsGlobalIPv6CandidateSDP(replayed[1].Candidate) {
		t.Fatalf("expected global IPv6 candidates from queued+pending first, got: %+v", replayed)
	}
	if session.IsGlobalIPv6CandidateSDP(replayed[2].Candidate) || session.IsGlobalIPv6CandidateSDP(replayed[3].Candidate) {
		t.Fatalf("expected IPv4 candidates after IPv6, got: %+v", replayed)
	}
}

func TestLocalICEBufferedUntilAnswerSentAndFlushedIPv6First(t *testing.T) {
	v4Host := "candidate:1 1 udp 2122260223 192.168.1.10 50000 typ host"
	v6Host := "candidate:2 1 udp 2122194687 240e:3b0:1234::1 50001 typ host"
	v4Srflx := "candidate:3 1 udp 1686052607 14.216.58.66 50002 typ srflx"

	var sent []webrtc.ICECandidateInit
	sender := func(init webrtc.ICECandidateInit) {
		sent = append(sent, init)
	}

	s := &liveSession{id: "s2"}
	s.enqueueLocalICE(webrtc.ICECandidateInit{Candidate: v4Host}, sender)
	s.enqueueLocalICE(webrtc.ICECandidateInit{Candidate: v6Host}, sender)
	if len(sent) != 0 {
		t.Fatalf("local ICE leaked before answer sent: %+v", sent)
	}

	s.markLocalICEReady(sender)
	if len(sent) != 2 {
		t.Fatalf("flushed len = %d, want 2", len(sent))
	}
	if !session.IsGlobalIPv6CandidateSDP(sent[0].Candidate) || session.IsGlobalIPv6CandidateSDP(sent[1].Candidate) {
		t.Fatalf("expected IPv6 flushed before IPv4, got: %+v", sent)
	}

	// Subsequent local candidates send immediately.
	s.enqueueLocalICE(webrtc.ICECandidateInit{Candidate: v4Srflx}, sender)
	if len(sent) != 3 {
		t.Fatalf("post-answer local ICE not sent immediately: len=%d", len(sent))
	}
}

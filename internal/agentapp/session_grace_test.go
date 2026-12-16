package agentapp

import (
	"testing"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/protocol"
)

func TestShouldDeferSignalingDropEnd(t *testing.T) {
	cases := []struct {
		reason string
		state  webrtc.PeerConnectionState
		want   bool
	}{
		{protocol.SessionEndReasonSignalingDropped, webrtc.PeerConnectionStateConnected, true},
		{protocol.SessionEndReasonSignalingDropped, webrtc.PeerConnectionStateFailed, false},
		{protocol.SessionEndReasonSignalingDropped, webrtc.PeerConnectionStateDisconnected, false},
		{protocol.SessionEndReasonSignalingDropped, webrtc.PeerConnectionStateClosed, false},
		{"controller closed", webrtc.PeerConnectionStateConnected, false},
		{"", webrtc.PeerConnectionStateConnected, false},
	}
	for _, c := range cases {
		if got := shouldDeferSignalingDropEnd(c.reason, c.state); got != c.want {
			t.Errorf("shouldDeferSignalingDropEnd(%q, %s) = %v, want %v", c.reason, c.state, got, c.want)
		}
	}
}

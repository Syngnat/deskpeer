package agentapp

import (
	"testing"

	"syngnat.top/deskpeer/internal/protocol"
)

type fakePollingCaptureSource struct {
	polling bool
	backend string
}

func (s fakePollingCaptureSource) IsPollingCapture() bool { return s.polling }
func (s fakePollingCaptureSource) Backend() string        { return s.backend }

func TestNativeEncoderBelowTargetFPSExemptsPollingCapture(t *testing.T) {
	polling := fakePollingCaptureSource{polling: true, backend: "cgdisplay"}
	below := protocol.HostVideoStats{EncodeFPS: 30, TargetFPS: 60}
	if nativeEncoderBelowTargetFPS(polling, below) {
		t.Fatal("polling capture at 30/60 fps must not trigger the below-target warning")
	}
	if !nativeEncoderBelowTargetFPS(fakePollingCaptureSource{polling: false, backend: "sck"}, below) {
		t.Fatal("non-polling capture at 30/60 fps should still trigger the below-target warning")
	}
	if nativeEncoderBelowTargetFPS(polling, protocol.HostVideoStats{EncodeFPS: 0, TargetFPS: 60}) {
		t.Fatal("zero encode fps must not trigger the warning helper")
	}
	if nativeEncoderBelowTargetFPS(polling, protocol.HostVideoStats{EncodeFPS: 55, TargetFPS: 60}) {
		t.Fatal("healthy encode fps must not trigger the warning helper")
	}
}

package protocol

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestHEVCAndH264ProtocolMappingAndNegotiationOrder(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want VideoCodec
	}{
		{"hevc", VideoCodecHEVC},
		{"HEVC", VideoCodecHEVC},
		{"h265", VideoCodecHEVC},
		{"h.265", VideoCodecHEVC},
		{" h264 ", VideoCodecH264},
		{"H.264", VideoCodecH264},
		{"avc", VideoCodecH264},
	} {
		if got := ParseVideoCodec(tc.raw); got != tc.want {
			t.Errorf("ParseVideoCodec(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}

	if got := VideoTransport(VideoCodecHEVC); got != "hevc-rtp" {
		t.Fatalf("VideoTransport(hevc) = %q, want hevc-rtp", got)
	}
	if got := VideoTransport(VideoCodecH264); got != "h264-rtp" {
		t.Fatalf("VideoTransport(h264) = %q, want h264-rtp", got)
	}
	if got := VideoCodecFromTransport("hevc-rtp"); got != VideoCodecHEVC {
		t.Fatalf("VideoCodecFromTransport(hevc-rtp) = %q, want hevc", got)
	}
	if got := VideoCodecFromTransport("h264-rtp"); got != VideoCodecH264 {
		t.Fatalf("VideoCodecFromTransport(h264-rtp) = %q, want h264", got)
	}
	if got := VideoCodecMime(VideoCodecHEVC); got != "video/H265" {
		t.Fatalf("VideoCodecMime(hevc) = %q, want video/H265", got)
	}
	if got := VideoCodecMime(VideoCodecH264); got != "video/H264" {
		t.Fatalf("VideoCodecMime(h264) = %q, want video/H264", got)
	}

	all := []VideoCodec{VideoCodecVP8, VideoCodecVP9, VideoCodecH264, VideoCodecAV1, VideoCodecHEVC}
	wantOrder := []VideoCodec{VideoCodecHEVC, VideoCodecAV1, VideoCodecH264, VideoCodecVP9, VideoCodecVP8}
	if got := VideoCodecNegotiationOrder(all, all); !reflect.DeepEqual(got, wantOrder) {
		t.Fatalf("VideoCodecNegotiationOrder = %v, want %v", got, wantOrder)
	}
	if got := AutoVideoCodec(all); got != VideoCodecHEVC {
		t.Fatalf("AutoVideoCodec(all) = %q, want hevc", got)
	}
	if got := NextVideoFallback(VideoCodecHEVC, all); got != VideoCodecAV1 {
		t.Fatalf("NextVideoFallback(hevc) = %q, want av1", got)
	}
	if got := NextVideoFallback(VideoCodecAV1, all); got != VideoCodecH264 {
		t.Fatalf("NextVideoFallback(av1, all) = %q, want h264", got)
	}
	if got := NextVideoFallback(VideoCodecH264, all); got != VideoCodecVP9 {
		t.Fatalf("NextVideoFallback(h264) = %q, want vp9", got)
	}
}

func TestVideoCapsOmitEmptyBackwardCompatibility(t *testing.T) {
	// Legacy peers omit video_caps completely; unmarshal keeps VideoCaps nil.
	var legacyReq SessionRequestPayload
	if err := json.Unmarshal([]byte(`{"mode":"trusted","video_codecs":["vp9","vp8"]}`), &legacyReq); err != nil {
		t.Fatal(err)
	}
	if legacyReq.VideoCaps != nil {
		t.Fatalf("legacy SessionRequestPayload VideoCaps = %+v, want nil", legacyReq.VideoCaps)
	}
	rawReq, err := json.Marshal(legacyReq)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawReq), "video_caps") {
		t.Fatalf("expected omitted video_caps in legacy marshal, got %s", rawReq)
	}

	// Rich peer includes VideoCaps on SessionRequestPayload, SessionAcceptPayload, and ControlMessage.
	caps := &VideoCodecCapabilities{
		HEVC444:          true,
		H264High:         true,
		FEC:              true,
		RelativeMouse:    true,
		Gamepad:          true,
		HardwareEncoders: []VideoCodec{VideoCodecHEVC, VideoCodecH264},
	}
	accept := SessionAcceptPayload{
		Accepted:    true,
		VideoCodecs: []VideoCodec{VideoCodecHEVC, VideoCodecAV1, VideoCodecH264},
		VideoCaps:   caps,
	}
	rawAccept, err := json.Marshal(accept)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"hevc_444":true`, `"h264_high":true`, `"fec":true`, `"relative_mouse":true`, `"gamepad":true`, `"hardware_encoders":["hevc","h264"]`} {
		if !strings.Contains(string(rawAccept), want) {
			t.Fatalf("SessionAcceptPayload JSON missing %s: %s", want, rawAccept)
		}
	}
	var decodedAccept SessionAcceptPayload
	if err := json.Unmarshal(rawAccept, &decodedAccept); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decodedAccept.VideoCaps, caps) {
		t.Fatalf("decoded VideoCaps = %+v, want %+v", decodedAccept.VideoCaps, caps)
	}
	if !decodedAccept.VideoCaps.HasHardwareEncoder(VideoCodecHEVC) || decodedAccept.VideoCaps.HasHardwareEncoder(VideoCodecAV1) {
		t.Fatalf("HasHardwareEncoder mismatch on %+v", decodedAccept.VideoCaps)
	}
	cloned := decodedAccept.VideoCaps.Clone()
	cloned.HardwareEncoders[0] = VideoCodecAV1
	if decodedAccept.VideoCaps.HardwareEncoders[0] != VideoCodecHEVC {
		t.Fatal("VideoCodecCapabilities.Clone did not deep-copy HardwareEncoders")
	}
	var legacyCaps VideoCodecCapabilities
	if err := json.Unmarshal([]byte(`{"hevc_444":true}`), &legacyCaps); err != nil {
		t.Fatal(err)
	}
	if len(legacyCaps.HardwareEncoders) != 0 || legacyCaps.HasHardwareEncoder(VideoCodecHEVC) {
		t.Fatalf("legacy caps without hardware_encoders decoded as %+v", legacyCaps)
	}

	locked := true
	ctrl := ControlMessage{
		Type:      ControlMouseLock,
		Locked:    &locked,
		VideoCaps: caps,
	}
	rawCtrl, err := json.Marshal(ctrl)
	if err != nil {
		t.Fatal(err)
	}
	var decodedCtrl ControlMessage
	if err := json.Unmarshal(rawCtrl, &decodedCtrl); err != nil {
		t.Fatal(err)
	}
	if decodedCtrl.Type != ControlMouseLock || decodedCtrl.Locked == nil || !*decodedCtrl.Locked {
		t.Fatalf("decoded ControlMouseLock = %+v", decodedCtrl)
	}
	if !reflect.DeepEqual(decodedCtrl.VideoCaps, caps) {
		t.Fatalf("decoded ControlMessage VideoCaps = %+v, want %+v", decodedCtrl.VideoCaps, caps)
	}
}

package protocol

import (
	"encoding/json"
	"testing"
)

func TestControlErrorCodeRoundTrip(t *testing.T) {
	payload, err := json.Marshal(ControlMessage{
		Type:    ControlError,
		Code:    ErrorCodeScreenPermission,
		Message: "permission required",
	})
	if err != nil {
		t.Fatal(err)
	}
	var got ControlMessage
	if err := json.Unmarshal(payload, &got); err != nil {
		t.Fatal(err)
	}
	if got.Type != ControlError || got.Code != ErrorCodeScreenPermission {
		t.Fatalf("decoded = %#v", got)
	}
}

func TestControlVideoCodecRoundTrip(t *testing.T) {
	payload, err := json.Marshal(ControlMessage{
		Type:      ControlVideoStatus,
		Transport: "vp8-rtp",
		Codec:     VideoCodecVP8,
		Codecs:    []VideoCodec{VideoCodecVP9, VideoCodecVP8},
		Video:     &VideoSettings{FPS: 60, Width: 1920, Height: 1080, Codec: VideoCodecVP8},
	})
	if err != nil {
		t.Fatal(err)
	}
	var got ControlMessage
	if err := json.Unmarshal(payload, &got); err != nil {
		t.Fatal(err)
	}
	if got.Codec != VideoCodecVP8 || len(got.Codecs) != 2 || got.Video == nil || got.Video.Codec != VideoCodecVP8 {
		t.Fatalf("decoded = %#v", got)
	}
}

func TestControlCursorRoundTrip(t *testing.T) {
	payload, err := json.Marshal(ControlMessage{
		Type:   ControlCursor,
		Cursor: "resize-nwse",
	})
	if err != nil {
		t.Fatal(err)
	}
	var got ControlMessage
	if err := json.Unmarshal(payload, &got); err != nil {
		t.Fatal(err)
	}
	if got.Type != ControlCursor || got.Cursor != "resize-nwse" {
		t.Fatalf("decoded = %#v", got)
	}
}

func TestControlSystemActionAndPermissionsRoundTrip(t *testing.T) {
	if !IsValidSystemAction(SystemActionShowAllWindows) || !IsValidSystemAction(SystemActionShowDesktop) || !IsValidSystemAction(SystemActionRevealPasswordPrompt) {
		t.Fatal("expected built-in system actions to be valid")
	}
	if IsValidSystemAction("unknown") {
		t.Fatal("unexpected validity for unknown system action")
	}

	actionPayload, err := json.Marshal(ControlMessage{
		Type:   ControlSystemAction,
		Action: SystemActionShowAllWindows,
	})
	if err != nil {
		t.Fatal(err)
	}
	var gotAction ControlMessage
	if err := json.Unmarshal(actionPayload, &gotAction); err != nil {
		t.Fatal(err)
	}
	if gotAction.Type != ControlSystemAction || gotAction.Action != SystemActionShowAllWindows {
		t.Fatalf("decoded action = %#v", gotAction)
	}

	perms := AllPermissions()
	permPayload, err := json.Marshal(ControlMessage{
		Type:          ControlPermissions,
		Permissions:   &perms,
		SystemActions: SupportedSystemActions(),
	})
	if err != nil {
		t.Fatal(err)
	}
	var gotPerm ControlMessage
	if err := json.Unmarshal(permPayload, &gotPerm); err != nil {
		t.Fatal(err)
	}
	if len(gotPerm.SystemActions) != 3 ||
		gotPerm.SystemActions[0] != SystemActionShowAllWindows ||
		gotPerm.SystemActions[1] != SystemActionShowDesktop ||
		gotPerm.SystemActions[2] != SystemActionRevealPasswordPrompt {
		t.Fatalf("decoded system_actions = %#v", gotPerm.SystemActions)
	}

	// Legacy permissions message without system_actions must still decode cleanly.
	var legacyPerm ControlMessage
	if err := json.Unmarshal([]byte(`{"type":"permissions","permissions":{"screen":true,"mouse":true,"keyboard":true}}`), &legacyPerm); err != nil {
		t.Fatal(err)
	}
	if legacyPerm.Permissions == nil || !legacyPerm.Permissions.Keyboard || len(legacyPerm.SystemActions) != 0 {
		t.Fatalf("decoded legacy permissions = %#v", legacyPerm)
	}
}

func TestControlLockOnDisconnectRoundTrip(t *testing.T) {
	on := true
	raw, err := json.Marshal(ControlMessage{
		Type:    ControlLockOnDisconnect,
		Enabled: &on,
	})
	if err != nil {
		t.Fatal(err)
	}
	var got ControlMessage
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Type != ControlLockOnDisconnect || got.Enabled == nil || !*got.Enabled {
		t.Fatalf("decoded lock_on_disconnect = %#v", got)
	}
}

func TestControlScreenLockStateRoundTrip(t *testing.T) {
	for _, want := range []bool{true, false} {
		locked := want
		raw, err := json.Marshal(ControlMessage{
			Type:   ControlScreenLockState,
			Locked: &locked,
		})
		if err != nil {
			t.Fatal(err)
		}
		var got ControlMessage
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		if got.Type != ControlScreenLockState || got.Locked == nil || *got.Locked != want {
			t.Fatalf("decoded screen.lock_state = %#v, want locked=%v", got, want)
		}
	}
}

func TestControlClipboardFilesRoundTrip(t *testing.T) {
	offer := ControlMessage{
		Type:             ControlClipboardFilesOffer,
		ClipboardOfferID: "offer-1",
		Total:            2048,
		FileCount:        2,
		ClipboardFiles: []ClipboardFileMeta{
			{Name: "report.pdf", Size: 1024},
			{Name: "docs", IsDir: true},
		},
	}
	raw, err := json.Marshal(offer)
	if err != nil {
		t.Fatal(err)
	}
	var got ControlMessage
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Type != ControlClipboardFilesOffer || got.ClipboardOfferID != "offer-1" || got.FileCount != 2 || len(got.ClipboardFiles) != 2 || !got.ClipboardFiles[1].IsDir {
		t.Fatalf("decoded offer = %#v", got)
	}

	ok := true
	readyRaw, err := json.Marshal(ControlMessage{
		Type:             ControlClipboardFilesReady,
		ClipboardBatchID: "0123456789abcdef0123456789abcdef",
		Enabled:          &ok,
	})
	if err != nil {
		t.Fatal(err)
	}
	var gotReady ControlMessage
	if err := json.Unmarshal(readyRaw, &gotReady); err != nil {
		t.Fatal(err)
	}
	if gotReady.Type != ControlClipboardFilesReady || gotReady.ClipboardBatchID != "0123456789abcdef0123456789abcdef" || gotReady.Enabled == nil || !*gotReady.Enabled {
		t.Fatalf("decoded ready = %#v", gotReady)
	}

	appliedRaw, err := json.Marshal(ControlMessage{
		Type:          ControlClipboardApplied,
		ClipboardHash: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		Enabled:       &ok,
	})
	if err != nil {
		t.Fatal(err)
	}
	var gotApplied ControlMessage
	if err := json.Unmarshal(appliedRaw, &gotApplied); err != nil {
		t.Fatal(err)
	}
	if gotApplied.Type != ControlClipboardApplied || gotApplied.ClipboardHash != "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" || gotApplied.Enabled == nil || !*gotApplied.Enabled {
		t.Fatalf("decoded applied = %#v", gotApplied)
	}
}

func TestControlHostVideoStatsRoundTripAndOmitEmpty(t *testing.T) {
	full := ControlMessage{
		Type: ControlVideoStats,
		HostVideoStats: &HostVideoStats{
			Encoder:       "nvenc-d3d11",
			Capture:       "dxgi-d3d11-zerocopy",
			Serialized:    true,
			TargetFPS:     60,
			EncodeFPS:     59.8,
			CaptureFPS:    12.4,
			RepeatFPS:     47.4,
			EmptyPackets:  2,
			PipeDropped:   5,
			EncodeMeanMs:  1.6,
			EncodeP95Ms:   2.9,
			CaptureMeanMs: 2.1,
			BitrateKbps:   66355,
		},
	}
	raw, err := json.Marshal(full)
	if err != nil {
		t.Fatal(err)
	}
	var got ControlMessage
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Type != ControlVideoStats || got.HostVideoStats == nil {
		t.Fatalf("decoded = %#v", got)
	}
	if *got.HostVideoStats != *full.HostVideoStats {
		t.Fatalf("decoded host_video_stats = %#v, want %#v", *got.HostVideoStats, *full.HostVideoStats)
	}

	// Sparse payload with Go omitempty zero fields omitted must decode cleanly.
	var sparse ControlMessage
	if err := json.Unmarshal([]byte(`{"type":"video.stats","host_video_stats":{"encoder":"libsvtav1","capture":"dxgi","encode_fps":58.5}}`), &sparse); err != nil {
		t.Fatal(err)
	}
	if sparse.HostVideoStats == nil || sparse.HostVideoStats.Encoder != "libsvtav1" || sparse.HostVideoStats.Serialized || sparse.HostVideoStats.EmptyPackets != 0 {
		t.Fatalf("decoded sparse = %#v", sparse)
	}
}

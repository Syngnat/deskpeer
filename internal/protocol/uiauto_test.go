package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestControlMessageUIAutoRoundTripAndOmitEmpty(t *testing.T) {
	// Zero-value fields must be omitted so existing mobile/desktop peers see unchanged wire frames.
	minimal := ControlMessage{Type: ControlPing}
	rawMin, err := json.Marshal(minimal)
	if err != nil {
		t.Fatalf("marshal minimal ControlMessage: %v", err)
	}
	s := string(rawMin)
	for _, omittedKey := range []string{
		"crop_x", "crop_y", "crop_w", "crop_h", "draw_cursor",
		"window_id", "window_query", "max_depth", "max_nodes", "interactive_only",
		"ui_windows", "ui_nodes",
	} {
		if strings.Contains(s, omittedKey) {
			t.Fatalf("expected zero-value %q to be omitted from %s", omittedKey, s)
		}
	}

	enabled := true
	full := ControlMessage{
		Type:            ControlUITreeResult,
		RequestID:       "req-42",
		Enabled:         &enabled,
		CropX:           10,
		CropY:           20,
		CropW:           300,
		CropH:           200,
		DrawCursor:      true,
		WindowID:        "0x1024",
		WindowQuery:     "Notepad",
		MaxDepth:        4,
		MaxNodes:        120,
		InteractiveOnly: true,
		UIWindows: []UIWindowInfo{
			{
				ID:        "0x1024",
				Title:     "Untitled - Notepad",
				App:       "notepad.exe",
				PID:       4321,
				X:         100,
				Y:         150,
				Width:     800,
				Height:    600,
				Focused:   true,
				Minimized: false,
			},
		},
		UINodes: []UITreeNode{
			{
				ID:      "0x2048",
				Role:    "button",
				Name:    "Save",
				Value:   "",
				X:       120,
				Y:       180,
				Width:   80,
				Height:  30,
				CenterX: 160,
				CenterY: 195,
				Enabled: true,
				Focused: true,
				Depth:   1,
			},
		},
	}

	rawFull, err := json.Marshal(full)
	if err != nil {
		t.Fatalf("marshal full ControlMessage: %v", err)
	}
	var got ControlMessage
	if err := json.Unmarshal(rawFull, &got); err != nil {
		t.Fatalf("unmarshal full ControlMessage: %v", err)
	}
	if got.Type != ControlUITreeResult || got.RequestID != "req-42" {
		t.Fatalf("unexpected header after round-trip: %+v", got)
	}
	if got.CropX != 10 || got.CropY != 20 || got.CropW != 300 || got.CropH != 200 || !got.DrawCursor {
		t.Fatalf("unexpected crop/cursor fields: %+v", got)
	}
	if got.WindowID != "0x1024" || got.WindowQuery != "Notepad" || got.MaxDepth != 4 || got.MaxNodes != 120 || !got.InteractiveOnly {
		t.Fatalf("unexpected UI query fields: %+v", got)
	}
	if len(got.UIWindows) != 1 || got.UIWindows[0].Title != "Untitled - Notepad" || !got.UIWindows[0].Focused {
		t.Fatalf("unexpected UIWindows: %+v", got.UIWindows)
	}
	if len(got.UINodes) != 1 || got.UINodes[0].Role != "button" || got.UINodes[0].CenterX != 160 || got.UINodes[0].CenterY != 195 {
		t.Fatalf("unexpected UINodes: %+v", got.UINodes)
	}
}

func TestUIAutoControlTypeConstants(t *testing.T) {
	cases := map[ControlType]string{
		ControlUIWindowsRequest: "ui.windows.request",
		ControlUIWindowsResult:  "ui.windows.result",
		ControlUIFocusWindow:    "ui.window.focus",
		ControlUIFocusResult:    "ui.window.focus.result",
		ControlUITreeRequest:    "ui.tree.request",
		ControlUITreeResult:     "ui.tree.result",
		ControlPrivacyCurtain:   "privacy.curtain",
		ControlVirtualDisplay:   "display.virtual",
	}
	for got, want := range cases {
		if string(got) != want {
			t.Fatalf("ControlType mismatch: got %q, want %q", got, want)
		}
	}
}

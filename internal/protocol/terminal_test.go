package protocol

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestTerminalMessageEncodingAndSizeClamping(t *testing.T) {
	c, r := ClampTerminalSize(0, 0)
	if c != TerminalDefaultCols || r != TerminalDefaultRows {
		t.Fatalf("default size = (%d,%d), want (%d,%d)", c, r, TerminalDefaultCols, TerminalDefaultRows)
	}
	c, r = ClampTerminalSize(5, 999)
	if c != TerminalMinCols || r != TerminalMaxRows {
		t.Fatalf("clamped size = (%d,%d), want (%d,%d)", c, r, TerminalMinCols, TerminalMaxRows)
	}

	raw := []byte("\x1b[32mhello\x1b[0m\r\n\x03")
	msg := TerminalMessage{
		Type: TerminalMsgOutput,
		Data: EncodeTerminalData(raw),
	}
	wire, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	var decoded TerminalMessage
	if err := json.Unmarshal(wire, &decoded); err != nil {
		t.Fatal(err)
	}
	got, err := DecodeTerminalData(decoded.Data)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, raw) {
		t.Fatalf("decoded = %q, want %q", got, raw)
	}

	oversize := EncodeTerminalData(make([]byte, TerminalMaxChunk+10))
	if _, err := DecodeTerminalData(oversize); err == nil {
		t.Fatal("expected error for oversized terminal chunk")
	}
}

func TestSessionAcceptHeadlessOmitemptyBackCompat(t *testing.T) {
	legacy := SessionAcceptPayload{Accepted: true}
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("headless")) {
		t.Fatalf("non-headless accept should omit headless field: %s", raw)
	}
	headless := SessionAcceptPayload{Accepted: true, Headless: true}
	raw, err = json.Marshal(headless)
	if err != nil {
		t.Fatal(err)
	}
	var parsed SessionAcceptPayload
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	if !parsed.Headless {
		t.Fatalf("expected Headless=true, got %+v", parsed)
	}
}

func TestTerminalMessageShellProfilesAndOmitemptyBackCompat(t *testing.T) {
	// Legacy minimal frame must omit all new optional fields.
	legacyWire, err := json.Marshal(TerminalMessage{Type: TerminalMsgOpen, Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"request_id", "shell_id", "default_shell", "shells", "can_manage_shells", "error_code"} {
		if bytes.Contains(legacyWire, []byte(forbidden)) {
			t.Fatalf("minimal TerminalMessage unexpectedly serialized %q: %s", forbidden, legacyWire)
		}
	}

	// Shells catalog + set_default + error_code round-trip.
	msg := TerminalMessage{
		Type:            TerminalMsgShells,
		RequestID:       "req-shell-1",
		ShellID:         "pwsh",
		DefaultShell:    "pwsh",
		CanManageShells: true,
		ErrorCode:       "shell_not_found",
		Shells: []ShellProfile{
			{ID: "pwsh", Name: "PowerShell 7", Path: `C:\Program Files\PowerShell\7\pwsh.exe`, IsDefault: true},
			{ID: "cmd", Name: "Command Prompt (CMD)", Path: `C:\Windows\System32\cmd.exe`},
		},
	}
	wire, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	var got TerminalMessage
	if err := json.Unmarshal(wire, &got); err != nil {
		t.Fatal(err)
	}
	if got.Type != TerminalMsgShells || got.RequestID != "req-shell-1" || got.ShellID != "pwsh" ||
		got.DefaultShell != "pwsh" || !got.CanManageShells || got.ErrorCode != "shell_not_found" {
		t.Fatalf("round-trip mismatch: %+v", got)
	}
	if len(got.Shells) != 2 || got.Shells[0].ID != "pwsh" || !got.Shells[0].IsDefault || got.Shells[1].ID != "cmd" || got.Shells[1].IsDefault {
		t.Fatalf("shells mismatch: %+v", got.Shells)
	}
	if TerminalMsgSetDefault != "set_default" {
		t.Fatalf("TerminalMsgSetDefault = %q, want set_default", TerminalMsgSetDefault)
	}
}

func TestValidateTerminalMessageAndSCTPChunkLimit(t *testing.T) {
	if TerminalMaxChunk != 42*1024 {
		t.Fatalf("TerminalMaxChunk = %d, want %d (<= 58 KiB SCTP frame)", TerminalMaxChunk, 42*1024)
	}
	maxPayload := TerminalMessage{
		Type:      TerminalMsgOutput,
		RequestID: "req-1",
		ShellID:   "pwsh",
		Data:      EncodeTerminalData(make([]byte, TerminalMaxChunk)),
	}
	wire, err := json.Marshal(maxPayload)
	if err != nil {
		t.Fatal(err)
	}
	if len(wire) > TerminalMaxMessageBytes {
		t.Fatalf("max terminal output JSON = %d bytes > TerminalMaxMessageBytes (%d)", len(wire), TerminalMaxMessageBytes)
	}
	if err := ValidateTerminalMessage(maxPayload); err != nil {
		t.Fatalf("valid terminal message rejected: %v", err)
	}
	for _, bad := range []TerminalMessage{
		{Type: ""},
		{Type: "bogus"},
		{Type: TerminalMsgOpen, RequestID: string(make([]byte, TerminalMaxIDBytes+1))},
		{Type: TerminalMsgOpen, ShellID: "bash\x00evil"},
	} {
		if err := ValidateTerminalMessage(bad); err == nil {
			t.Fatalf("ValidateTerminalMessage(%+v) succeeded, want error", bad)
		}
	}
}

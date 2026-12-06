package protocol

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

const (
	TerminalMsgOpen       = "open"
	TerminalMsgReady      = "ready"
	TerminalMsgInput      = "input"
	TerminalMsgOutput     = "output"
	TerminalMsgResize     = "resize"
	TerminalMsgClose      = "close"
	TerminalMsgExit       = "exit"
	TerminalMsgError      = "error"
	TerminalMsgShells     = "shells"
	TerminalMsgSetDefault = "set_default"

	TerminalDefaultCols = 100
	TerminalDefaultRows = 30
	TerminalMinCols     = 20
	TerminalMaxCols     = 300
	TerminalMinRows         = 5
	TerminalMaxRows         = 120
	TerminalMaxChunk        = 42 * 1024 // base64 <= 56 KiB, safely under 64 KiB SCTP limit
	TerminalMaxMessageBytes = 58 * 1024
	TerminalMaxIDBytes      = 256
)

// ShellProfile describes an available interactive shell discovered on the host.
type ShellProfile struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Path      string `json:"path,omitempty"`
	IsDefault bool   `json:"is_default,omitempty"`
}

// TerminalMessage is exchanged over the reliable "terminal" WebRTC DataChannel
// when controlling a headless CLI target or a Remote Shell session. Binary PTY
// stdin/stdout bytes are base64-encoded in Data so arbitrary ANSI escapes and
// partial UTF-8 chunks travel intact across Go, Android, and iOS clients.
type TerminalMessage struct {
	Type            string         `json:"type"`
	RequestID       string         `json:"request_id,omitempty"`
	Data            string         `json:"data,omitempty"`
	Cols            int            `json:"cols,omitempty"`
	Rows            int            `json:"rows,omitempty"`
	Code            int            `json:"code,omitempty"`
	Shell           string         `json:"shell,omitempty"`
	ShellID         string         `json:"shell_id,omitempty"`
	DefaultShell    string         `json:"default_shell,omitempty"`
	Shells          []ShellProfile `json:"shells,omitempty"`
	CanManageShells bool           `json:"can_manage_shells,omitempty"`
	Error           string         `json:"error,omitempty"`
	ErrorCode       string         `json:"error_code,omitempty"`
}

func ClampTerminalSize(cols, rows int) (int, int) {
	if cols <= 0 {
		cols = TerminalDefaultCols
	} else if cols < TerminalMinCols {
		cols = TerminalMinCols
	} else if cols > TerminalMaxCols {
		cols = TerminalMaxCols
	}
	if rows <= 0 {
		rows = TerminalDefaultRows
	} else if rows < TerminalMinRows {
		rows = TerminalMinRows
	} else if rows > TerminalMaxRows {
		rows = TerminalMaxRows
	}
	return cols, rows
}

func EncodeTerminalData(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	return base64.StdEncoding.EncodeToString(raw)
}

func DecodeTerminalData(encoded string) ([]byte, error) {
	if encoded == "" {
		return nil, nil
	}
	if base64.StdEncoding.DecodedLen(len(encoded)) > TerminalMaxChunk+4 {
		return nil, fmt.Errorf("terminal payload exceeds %d bytes", TerminalMaxChunk)
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, err
	}
	if len(raw) > TerminalMaxChunk {
		return nil, errors.New("terminal payload exceeds maximum chunk size")
	}
	return raw, nil
}

// ValidateTerminalMessage verifies envelope type and metadata bounds so
// invalid types or oversized RequestID/ShellID cannot abuse the terminal channel
// or push serialized output frames past the 64 KiB SCTP limit.
func ValidateTerminalMessage(msg TerminalMessage) error {
	switch strings.ToLower(strings.TrimSpace(msg.Type)) {
	case TerminalMsgOpen, TerminalMsgReady, TerminalMsgInput, TerminalMsgOutput,
		TerminalMsgResize, TerminalMsgClose, TerminalMsgExit, TerminalMsgError,
		TerminalMsgShells, TerminalMsgSetDefault:
	default:
		return errors.New("unknown terminal message type")
	}
	if len(msg.RequestID) > TerminalMaxIDBytes || strings.ContainsRune(msg.RequestID, 0) {
		return errors.New("terminal request_id is invalid")
	}
	if len(msg.ShellID) > TerminalMaxIDBytes || strings.ContainsRune(msg.ShellID, 0) ||
		len(msg.DefaultShell) > TerminalMaxIDBytes || strings.ContainsRune(msg.DefaultShell, 0) {
		return errors.New("terminal shell identifier is invalid")
	}
	if len(msg.Shell) > 1024 || strings.ContainsRune(msg.Shell, 0) {
		return errors.New("terminal shell path is invalid")
	}
	return nil
}

package mcpsrv

import (
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

// DeviceSummary is the sanitized device descriptor returned to MCP clients.
type DeviceSummary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Platform    string `json:"platform"`
	Online      bool   `json:"online"`
	Role        string `json:"role,omitempty"`
	GroupName   string `json:"group_name,omitempty"`
	AccessScope string `json:"access_scope,omitempty"`
	GrantMode   string `json:"grant_mode,omitempty"`
	AppVersion  string `json:"app_version,omitempty"`
	DeviceCode  string `json:"device_code,omitempty"`
	LastSeenAt  string `json:"last_seen_at,omitempty"`
	HasMAC      bool   `json:"has_mac,omitempty"`
}

// SessionSummary describes an active headless WebRTC session managed by MCP.
type SessionSummary struct {
	SessionID   string                 `json:"session_id"`
	DeviceID    string                 `json:"device_id"`
	DeviceName  string                 `json:"device_name"`
	Platform    string                 `json:"platform"`
	Kind        string                 `json:"kind"`
	Transport   string                 `json:"transport,omitempty"`
	Connected   bool                   `json:"connected"`
	ViewOnly    bool                   `json:"view_only,omitempty"`
	Permissions protocol.Permissions   `json:"permissions"`
	Monitors    []protocol.MonitorInfo `json:"monitors,omitempty"`
	IdleSeconds int64                  `json:"idle_seconds"`
	ConnectedAt time.Time              `json:"connected_at"`
}

type ConnectRequest struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Kind       string `json:"kind"` // desktop | shell | files | agent
	PIN        string `json:"pin"`
	ForceRelay bool   `json:"force_relay"`
	ViewOnly   bool   `json:"view_only"`
	InitialCwd string `json:"initial_cwd"`
	TimeoutSec int    `json:"timeout_sec"`
}

type ConnectResponse struct {
	SessionID   string                 `json:"session_id"`
	DeviceID    string                 `json:"device_id"`
	DeviceName  string                 `json:"device_name"`
	Platform    string                 `json:"platform"`
	Kind        string                 `json:"kind"`
	Transport   string                 `json:"transport,omitempty"`
	Permissions protocol.Permissions   `json:"permissions"`
	Monitors    []protocol.MonitorInfo `json:"monitors,omitempty"`
	Message     string                 `json:"message,omitempty"`
}

type ScreenshotRequest struct {
	SessionID string `json:"session_id"`
	MonitorID int    `json:"monitor_id"`
	MaxWidth  int    `json:"max_width"`
	Quality   int    `json:"quality"`
}

type ScreenshotResponse struct {
	MimeType  string                 `json:"mime_type"`
	Base64    string                 `json:"-"`
	Width     int                    `json:"width"`
	Height    int                    `json:"height"`
	Bytes     int                    `json:"bytes"`
	MonitorID int                    `json:"monitor_id"`
	Monitors  []protocol.MonitorInfo `json:"monitors,omitempty"`
}

type MousePointRequest struct {
	SessionID string   `json:"session_id"`
	X         *float64 `json:"x"`
	Y         *float64 `json:"y"`
	PX        *float64 `json:"px"`
	PY        *float64 `json:"py"`
}

type MouseClickRequest struct {
	SessionID string   `json:"session_id"`
	X         *float64 `json:"x"`
	Y         *float64 `json:"y"`
	PX        *float64 `json:"px"`
	PY        *float64 `json:"py"`
	Button    string   `json:"button"` // left | right | middle
	Clicks    int      `json:"clicks"` // 1 or 2
	Modifiers []string `json:"modifiers"`
}

type MouseDragRequest struct {
	SessionID string   `json:"session_id"`
	StartX    *float64 `json:"start_x"`
	StartY    *float64 `json:"start_y"`
	StartPX   *float64 `json:"start_px"`
	StartPY   *float64 `json:"start_py"`
	EndX      *float64 `json:"end_x"`
	EndY      *float64 `json:"end_y"`
	EndPX     *float64 `json:"end_px"`
	EndPY     *float64 `json:"end_py"`
	Button    string   `json:"button"`
	Steps     int      `json:"steps"`
}

type MouseScrollRequest struct {
	SessionID string   `json:"session_id"`
	X         *float64 `json:"x"`
	Y         *float64 `json:"y"`
	PX        *float64 `json:"px"`
	PY        *float64 `json:"py"`
	DeltaY    int32    `json:"delta_y"`
	DeltaX    int32    `json:"delta_x"`
}

type KeyboardTypeRequest struct {
	SessionID  string `json:"session_id"`
	Text       string `json:"text"`
	PressEnter bool   `json:"press_enter"`
}

type KeyboardPressRequest struct {
	SessionID string   `json:"session_id"`
	Key       string   `json:"key"`
	Modifiers []string `json:"modifiers"`
	Combo     string   `json:"combo"`
}

type ShellExecRequest struct {
	SessionID  string `json:"session_id"`
	Command    string `json:"command"`
	Cwd        string `json:"cwd"`
	ShellID    string `json:"shell_id"`
	TimeoutSec int    `json:"timeout_sec"`
}

type ShellExecResponse struct {
	Output     string `json:"output"`
	ExitCode   int    `json:"exit_code"`
	TimedOut   bool   `json:"timed_out,omitempty"`
	DurationMs int64  `json:"duration_ms"`
}

type FilesDownloadRequest struct {
	SessionID      string `json:"session_id"`
	RemotePath     string `json:"remote_path"`
	LocalPath      string `json:"local_path"`
	InlineMaxBytes int    `json:"inline_max_bytes"`
}

type FilesUploadRequest struct {
	SessionID string `json:"session_id"`
	LocalPath string `json:"local_path"`
	RemoteDir string `json:"remote_dir"`
	Content   string `json:"content"`
	FileName  string `json:"file_name"`
}

type AgentRunRequest struct {
	SessionID       string `json:"session_id"`
	AgentID         string `json:"agent_id"`
	Cwd             string `json:"cwd"`
	Prompt          string `json:"prompt"`
	Model           string `json:"model"`
	PermissionMode  string `json:"permission_mode"`
	RemoteSessionID string `json:"remote_session_id"`
	UseWorktree     bool   `json:"use_worktree"`
	TimeoutSec      int    `json:"timeout_sec"`
}

package mcpsrv

import (
	"context"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

// SessionKindOmni is an MCP alias for a multi-channel desktop session that
// opens GUI control/input/clipboard/files alongside terminal, AI agent, and
// TCP port-forwarding DataChannels on a single WebRTC connection.
const SessionKindOmni = "omni"

// PowerBackend extends Backend with OS window/UI-tree inspection, batched GUI
// actions, E2EE TCP port-forwarding tunnels, and device-name session reuse.
type PowerBackend interface {
	Backend
	ResolveSessionID(ctx context.Context, sessionID, deviceID, deviceName, requiredKind string, needWrite bool) (string, error)
	ListWindows(ctx context.Context, req ListWindowsRequest) (ListWindowsResponse, error)
	FocusWindow(ctx context.Context, req FocusWindowRequest) (FocusWindowResponse, error)
	UITree(ctx context.Context, req UITreeRequest) (UITreeResponse, error)
	BatchActions(ctx context.Context, req BatchActionsRequest) (BatchActionsResponse, error)
	PortForwardStart(ctx context.Context, req PortForwardStartRequest) (PortForwardRuleInfo, error)
	PortForwardList(ctx context.Context, req PortForwardListRequest) ([]PortForwardRuleInfo, error)
	PortForwardStop(ctx context.Context, req PortForwardStopRequest) (PortForwardStopResponse, error)
}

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
	SessionID          string                 `json:"session_id"`
	DeviceID           string                 `json:"device_id"`
	DeviceName         string                 `json:"device_name"`
	Platform           string                 `json:"platform"`
	Kind               string                 `json:"kind"`
	Transport          string                 `json:"transport,omitempty"`
	Connected          bool                   `json:"connected"`
	ViewOnly           bool                   `json:"view_only,omitempty"`
	PrivacyCurtain     bool                   `json:"privacy_curtain,omitempty"`
	VirtualDisplay     bool                   `json:"virtual_display,omitempty"`
	OpenChannels       []string               `json:"open_channels,omitempty"`
	ActivePortForwards int                    `json:"active_port_forwards,omitempty"`
	Permissions        protocol.Permissions   `json:"permissions"`
	Monitors           []protocol.MonitorInfo `json:"monitors,omitempty"`
	IdleSeconds        int64                  `json:"idle_seconds"`
	ConnectedAt        time.Time              `json:"connected_at"`
}

type ConnectRequest struct {
	DeviceID       string `json:"device_id"`
	DeviceName     string `json:"device_name"`
	Kind           string `json:"kind"` // desktop | omni | shell | files | agent | port_forward
	PIN            string `json:"pin"`
	ForceRelay     bool   `json:"force_relay"`
	ViewOnly       bool   `json:"view_only"`
	PrivacyCurtain bool   `json:"privacy_curtain"`
	VirtualDisplay bool   `json:"virtual_display"`
	InitialCwd     string `json:"initial_cwd"`
	TimeoutSec     int    `json:"timeout_sec"`
}

type ConnectResponse struct {
	SessionID      string                 `json:"session_id"`
	DeviceID       string                 `json:"device_id"`
	DeviceName     string                 `json:"device_name"`
	Platform       string                 `json:"platform"`
	Kind           string                 `json:"kind"`
	Transport      string                 `json:"transport,omitempty"`
	PrivacyCurtain bool                   `json:"privacy_curtain,omitempty"`
	VirtualDisplay bool                   `json:"virtual_display,omitempty"`
	OpenChannels   []string               `json:"open_channels,omitempty"`
	Permissions    protocol.Permissions   `json:"permissions"`
	Monitors       []protocol.MonitorInfo `json:"monitors,omitempty"`
	Message        string                 `json:"message,omitempty"`
}

type ScreenshotRequest struct {
	SessionID  string `json:"session_id"`
	DeviceID   string `json:"device_id,omitempty"`
	DeviceName string `json:"device_name,omitempty"`
	MonitorID  int    `json:"monitor_id"`
	MaxWidth   int    `json:"max_width"`
	Quality    int    `json:"quality"`
	CropX      int    `json:"crop_x,omitempty"`
	CropY      int    `json:"crop_y,omitempty"`
	CropW      int    `json:"crop_w,omitempty"`
	CropH      int    `json:"crop_h,omitempty"`
	DrawCursor bool   `json:"draw_cursor,omitempty"`
}

type ScreenshotResponse struct {
	SessionID  string                 `json:"session_id,omitempty"`
	MimeType   string                 `json:"mime_type"`
	Base64     string                 `json:"-"`
	Width      int                    `json:"width"`
	Height     int                    `json:"height"`
	Bytes      int                    `json:"bytes"`
	MonitorID  int                    `json:"monitor_id"`
	Monitors   []protocol.MonitorInfo `json:"monitors,omitempty"`
	CropX      int                    `json:"crop_x,omitempty"`
	CropY      int                    `json:"crop_y,omitempty"`
	CropW      int                    `json:"crop_w,omitempty"`
	CropH      int                    `json:"crop_h,omitempty"`
	DrawCursor bool                   `json:"draw_cursor,omitempty"`
}

type ListWindowsRequest struct {
	SessionID  string `json:"session_id,omitempty"`
	DeviceID   string `json:"device_id,omitempty"`
	DeviceName string `json:"device_name,omitempty"`
}

type ListWindowsResponse struct {
	SessionID string                  `json:"session_id"`
	Count     int                     `json:"count"`
	Windows   []protocol.UIWindowInfo `json:"windows"`
}

type FocusWindowRequest struct {
	SessionID   string `json:"session_id,omitempty"`
	DeviceID    string `json:"device_id,omitempty"`
	DeviceName  string `json:"device_name,omitempty"`
	WindowID    string `json:"window_id,omitempty"`
	Query       string `json:"query,omitempty"`
	WindowQuery string `json:"window_query,omitempty"`
}

type FocusWindowResponse struct {
	OK        bool                   `json:"ok"`
	SessionID string                 `json:"session_id"`
	Window    *protocol.UIWindowInfo `json:"window,omitempty"`
	Message   string                 `json:"message,omitempty"`
}

type UITreeRequest struct {
	SessionID       string `json:"session_id,omitempty"`
	DeviceID        string `json:"device_id,omitempty"`
	DeviceName      string `json:"device_name,omitempty"`
	WindowID        string `json:"window_id,omitempty"`
	WindowQuery     string `json:"window_query,omitempty"`
	Query           string `json:"query,omitempty"`
	MaxDepth        int    `json:"max_depth,omitempty"`
	MaxNodes        int    `json:"max_nodes,omitempty"`
	InteractiveOnly *bool  `json:"interactive_only,omitempty"`
}

type UITreeResponse struct {
	SessionID       string                `json:"session_id"`
	Count           int                   `json:"count"`
	WindowID        string                `json:"window_id,omitempty"`
	WindowQuery     string                `json:"window_query,omitempty"`
	MaxDepth        int                   `json:"max_depth"`
	MaxNodes        int                   `json:"max_nodes"`
	InteractiveOnly bool                  `json:"interactive_only"`
	Nodes           []protocol.UITreeNode `json:"nodes"`
}

type MousePointRequest struct {
	SessionID  string   `json:"session_id"`
	DeviceID   string   `json:"device_id,omitempty"`
	DeviceName string   `json:"device_name,omitempty"`
	X          *float64 `json:"x"`
	Y          *float64 `json:"y"`
	PX         *float64 `json:"px"`
	PY         *float64 `json:"py"`
}

type MouseClickRequest struct {
	SessionID         string   `json:"session_id"`
	DeviceID          string   `json:"device_id,omitempty"`
	DeviceName        string   `json:"device_name,omitempty"`
	X                 *float64 `json:"x"`
	Y                 *float64 `json:"y"`
	PX                *float64 `json:"px"`
	PY                *float64 `json:"py"`
	Button            string   `json:"button"` // left | right | middle
	Clicks            int      `json:"clicks"` // 1 or 2
	Modifiers         []string `json:"modifiers"`
	AfterScreenshotMs int      `json:"after_screenshot_ms,omitempty"`
}

type MouseDragRequest struct {
	SessionID  string   `json:"session_id"`
	DeviceID   string   `json:"device_id,omitempty"`
	DeviceName string   `json:"device_name,omitempty"`
	StartX     *float64 `json:"start_x"`
	StartY     *float64 `json:"start_y"`
	StartPX    *float64 `json:"start_px"`
	StartPY    *float64 `json:"start_py"`
	EndX       *float64 `json:"end_x"`
	EndY       *float64 `json:"end_y"`
	EndPX      *float64 `json:"end_px"`
	EndPY      *float64 `json:"end_py"`
	Button     string   `json:"button"`
	Steps      int      `json:"steps"`
}

type MouseScrollRequest struct {
	SessionID  string   `json:"session_id"`
	DeviceID   string   `json:"device_id,omitempty"`
	DeviceName string   `json:"device_name,omitempty"`
	X          *float64 `json:"x"`
	Y          *float64 `json:"y"`
	PX         *float64 `json:"px"`
	PY         *float64 `json:"py"`
	DeltaY     int32    `json:"delta_y"`
	DeltaX     int32    `json:"delta_x"`
}

type KeyboardTypeRequest struct {
	SessionID         string `json:"session_id"`
	DeviceID          string `json:"device_id,omitempty"`
	DeviceName        string `json:"device_name,omitempty"`
	Text              string `json:"text"`
	PressEnter        bool   `json:"press_enter"`
	AfterScreenshotMs int    `json:"after_screenshot_ms,omitempty"`
}

type KeyboardPressRequest struct {
	SessionID         string   `json:"session_id"`
	DeviceID          string   `json:"device_id,omitempty"`
	DeviceName        string   `json:"device_name,omitempty"`
	Key               string   `json:"key"`
	Modifiers         []string `json:"modifiers"`
	Combo             string   `json:"combo"`
	AfterScreenshotMs int      `json:"after_screenshot_ms,omitempty"`
}

type BatchAction struct {
	Type        string   `json:"type"`
	Action      string   `json:"action,omitempty"`
	X           *float64 `json:"x,omitempty"`
	Y           *float64 `json:"y,omitempty"`
	PX          *float64 `json:"px,omitempty"`
	PY          *float64 `json:"py,omitempty"`
	StartX      *float64 `json:"start_x,omitempty"`
	StartY      *float64 `json:"start_y,omitempty"`
	StartPX     *float64 `json:"start_px,omitempty"`
	StartPY     *float64 `json:"start_py,omitempty"`
	EndX        *float64 `json:"end_x,omitempty"`
	EndY        *float64 `json:"end_y,omitempty"`
	EndPX       *float64 `json:"end_px,omitempty"`
	EndPY       *float64 `json:"end_py,omitempty"`
	Button      string   `json:"button,omitempty"`
	Clicks      int      `json:"clicks,omitempty"`
	Steps       int      `json:"steps,omitempty"`
	DeltaY      int32    `json:"delta_y,omitempty"`
	DeltaX      int32    `json:"delta_x,omitempty"`
	Text        string   `json:"text,omitempty"`
	PressEnter  bool     `json:"press_enter,omitempty"`
	Key         string   `json:"key,omitempty"`
	Combo       string   `json:"combo,omitempty"`
	Modifiers   []string `json:"modifiers,omitempty"`
	Ms          int      `json:"ms,omitempty"`
	WindowID    string   `json:"window_id,omitempty"`
	Query       string   `json:"query,omitempty"`
	WindowQuery string   `json:"window_query,omitempty"`
	MonitorID   int      `json:"monitor_id,omitempty"`
	MaxWidth    int      `json:"max_width,omitempty"`
	Quality     int      `json:"quality,omitempty"`
	CropX       int      `json:"crop_x,omitempty"`
	CropY       int      `json:"crop_y,omitempty"`
	CropW       int      `json:"crop_w,omitempty"`
	CropH       int      `json:"crop_h,omitempty"`
	DrawCursor  bool     `json:"draw_cursor,omitempty"`
}

type BatchStepResult struct {
	Index   int    `json:"index"`
	Type    string `json:"type"`
	OK      bool   `json:"ok"`
	Message string `json:"message,omitempty"`
}

type BatchActionsRequest struct {
	SessionID       string        `json:"session_id,omitempty"`
	DeviceID        string        `json:"device_id,omitempty"`
	DeviceName      string        `json:"device_name,omitempty"`
	Actions         []BatchAction `json:"actions"`
	FinalScreenshot *bool         `json:"final_screenshot,omitempty"`
	SettleMs        *int          `json:"settle_ms,omitempty"`
	DrawCursor      bool          `json:"draw_cursor,omitempty"`
	MaxWidth        int           `json:"max_width,omitempty"`
	Quality         int           `json:"quality,omitempty"`
}

type BatchActionsResponse struct {
	OK             bool                 `json:"ok"`
	SessionID      string               `json:"session_id"`
	CompletedSteps int                  `json:"completed_steps"`
	TotalSteps     int                  `json:"total_steps"`
	FailedIndex    *int                 `json:"failed_index,omitempty"`
	Error          string               `json:"error,omitempty"`
	Steps          []BatchStepResult    `json:"steps"`
	Screenshots    []ScreenshotResponse `json:"-"`
}

type ShellExecRequest struct {
	SessionID  string `json:"session_id"`
	DeviceID   string `json:"device_id,omitempty"`
	DeviceName string `json:"device_name,omitempty"`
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
	DeviceID       string `json:"device_id,omitempty"`
	DeviceName     string `json:"device_name,omitempty"`
	RemotePath     string `json:"remote_path"`
	LocalPath      string `json:"local_path"`
	InlineMaxBytes int    `json:"inline_max_bytes"`
}

type FilesUploadRequest struct {
	SessionID  string `json:"session_id"`
	DeviceID   string `json:"device_id,omitempty"`
	DeviceName string `json:"device_name,omitempty"`
	LocalPath  string `json:"local_path"`
	RemoteDir  string `json:"remote_dir"`
	Content    string `json:"content"`
	FileName   string `json:"file_name"`
}

type AgentRunRequest struct {
	SessionID       string `json:"session_id"`
	DeviceID        string `json:"device_id,omitempty"`
	DeviceName      string `json:"device_name,omitempty"`
	AgentID         string `json:"agent_id"`
	Cwd             string `json:"cwd"`
	Prompt          string `json:"prompt"`
	Model           string `json:"model"`
	PermissionMode  string `json:"permission_mode"`
	RemoteSessionID string `json:"remote_session_id"`
	UseWorktree     bool   `json:"use_worktree"`
	TimeoutSec      int    `json:"timeout_sec"`
}

type PortForwardStartRequest struct {
	SessionID  string `json:"session_id,omitempty"`
	DeviceID   string `json:"device_id,omitempty"`
	DeviceName string `json:"device_name,omitempty"`
	LocalPort  int    `json:"local_port,omitempty"` // 0 = ephemeral free port on 127.0.0.1
	RemoteHost string `json:"remote_host,omitempty"`
	RemotePort int    `json:"remote_port"`
	Name       string `json:"name,omitempty"`
}

type PortForwardRuleInfo struct {
	RuleID      string `json:"rule_id"`
	SessionID   string `json:"session_id"`
	DeviceID    string `json:"device_id,omitempty"`
	DeviceName  string `json:"device_name,omitempty"`
	Name        string `json:"name,omitempty"`
	LocalAddr   string `json:"local_addr"`
	LocalPort   int    `json:"local_port"`
	RemoteAddr  string `json:"remote_addr"`
	RemoteHost  string `json:"remote_host"`
	RemotePort  int    `json:"remote_port"`
	State       string `json:"state"`
	ActiveConns int    `json:"active_conns"`
	TotalConns  uint64 `json:"total_conns"`
	BytesSent   uint64 `json:"bytes_sent"`
	BytesRecv   uint64 `json:"bytes_recv"`
}

type PortForwardListRequest struct {
	SessionID  string `json:"session_id,omitempty"`
	DeviceID   string `json:"device_id,omitempty"`
	DeviceName string `json:"device_name,omitempty"`
}

type PortForwardStopRequest struct {
	SessionID  string `json:"session_id,omitempty"`
	DeviceID   string `json:"device_id,omitempty"`
	DeviceName string `json:"device_name,omitempty"`
	RuleID     string `json:"rule_id,omitempty"`
	LocalPort  int    `json:"local_port,omitempty"`
}

type PortForwardStopResponse struct {
	OK        bool   `json:"ok"`
	SessionID string `json:"session_id"`
	RuleID    string `json:"rule_id"`
	LocalPort int    `json:"local_port"`
}

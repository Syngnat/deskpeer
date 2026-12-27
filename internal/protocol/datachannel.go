package protocol

const (
	DataChannelControl     = "control"
	DataChannelInput       = "input"
	DataChannelPointer     = "pointer"
	DataChannelClipboard   = "clipboard"
	DataChannelFiles       = "files"
	DataChannelFS          = "fs"
	DataChannelAudioSystem = "audio-system"
	DataChannelAudioMic    = "audio-mic"
	DataChannelTerminal    = "terminal"
	DataChannelAgent       = "agent"
	DataChannelPortForward = "port-forward"
)

type ControlType string

type ErrorCode string

const (
	ControlMonitors              ControlType = "monitors"
	ControlSelectMonitor         ControlType = "monitor.select"
	ControlClipboardState        ControlType = "clipboard.state"
	ControlClipboardApplied      ControlType = "clipboard.applied"
	ControlClipboardFilesOffer   ControlType = "clipboard.files.offer"
	ControlClipboardFilesPrepare ControlType = "clipboard.files.prepare"
	ControlClipboardFilesAccept  ControlType = "clipboard.files.accept"
	ControlClipboardFilesReady   ControlType = "clipboard.files.ready"
	ControlClipboardFilesPull    ControlType = "clipboard.files.pull"
	ControlAudioSystem           ControlType = "audio.system"
	ControlAudioMic              ControlType = "audio.mic"
	ControlPermissions           ControlType = "permissions"
	ControlVideo                 ControlType = "video.settings"
	ControlVideoStatus           ControlType = "video.status"
	ControlVideoStats            ControlType = "video.stats"
	ControlVideoFallback         ControlType = "video.fallback"
	ControlVideoStop             ControlType = "video.stop"
	ControlVideoPause            ControlType = "video.pause"
	ControlCursor                ControlType = "cursor.shape"
	// ControlTextInputFocus notifies mobile controllers after a primary remote
	// click when the host OS reports an editable focused text input (via native
	// caret/UI Automation on Windows or Accessibility on macOS), covering cases
	// where cursor.shape stays "default"/"pointer"/"none" (unfocused window click,
	// input padding, custom Chromium/Electron cursors, or mouse-vanish while typing).
	ControlTextInputFocus        ControlType = "input.text_focus"
	ControlFileProgress          ControlType = "file.progress"
	ControlSystemAction          ControlType = "system.action"
	ControlTerminalMode          ControlType = "terminal.mode"
	ControlAgentMode             ControlType = "agent.mode"
	ControlFilesMode             ControlType = "files.mode"
	ControlPortForwardMode       ControlType = "port_forward.mode"
	ControlMouseLock             ControlType = "mouse_lock"
	ControlLockOnDisconnect      ControlType = "session.lock_on_disconnect"
	ControlScreenLockState       ControlType = "screen.lock_state"
	// ControlPing/ControlPong keep the Control data channel honest: the
	// controller pings on a timer and only a live agent answers, so a wedged
	// SCTP association (video RTP keeps flowing) is detectable even when
	// DataChannel.Send no longer reports an error (2026-12-12 field report
	// "setting changes and input all silently dead, picture fine").
	ControlPing  ControlType = "session.ping"
	ControlPong  ControlType = "session.pong"
	// ControlScreenshotRequest/Chunk/Error provide on-demand JPEG snapshots
	// over the Control DataChannel (e.g. for headless MCP AI Computer Use
	// sessions that stop the continuous RTP video track). Strictly gated by
	// permissions.Screen on the host.
	ControlScreenshotRequest ControlType = "screen.snapshot.request"
	ControlScreenshotChunk   ControlType = "screen.snapshot.chunk"
	ControlScreenshotError   ControlType = "screen.snapshot.error"
	// ControlUIWindowsRequest/Result, ControlUIFocusWindow/Result, and
	// ControlUITreeRequest/Result support on-demand OS window management and
	// accessibility UI control-tree inspection over the Control DataChannel.
	ControlUIWindowsRequest   ControlType = "ui.windows.request"
	ControlUIWindowsResult    ControlType = "ui.windows.result"
	ControlUIFocusWindow      ControlType = "ui.window.focus"
	ControlUIFocusResult      ControlType = "ui.window.focus.result"
	ControlUIMoveWindow       ControlType = "ui.window.move"
	ControlUIMoveResult       ControlType = "ui.window.move.result"
	ControlUITreeRequest      ControlType = "ui.tree.request"
	ControlUITreeResult       ControlType = "ui.tree.result"
	ControlUIActionRequest    ControlType = "ui.action.request"
	ControlUIActionResult     ControlType = "ui.action.result"
	ControlOCRRequest         ControlType = "screen.ocr.request"
	ControlOCRResult          ControlType = "screen.ocr.result"
	ControlMobileListRequest  ControlType = "mobile.devices.request"
	ControlMobileListResult   ControlType = "mobile.devices.result"
	ControlMobileActionRequest ControlType = "mobile.action.request"
	ControlMobileActionResult  ControlType = "mobile.action.result"
	ControlPrivacyCurtain     ControlType = "privacy.curtain"
	ControlVirtualDisplay     ControlType = "display.virtual"
	ControlError              ControlType = "error"
)

const (
	SystemActionShowAllWindows       = "show_all_windows"
	SystemActionShowDesktop          = "show_desktop"
	SystemActionRevealPasswordPrompt = "reveal_password_prompt"
)

func SupportedSystemActions() []string {
	return []string{
		SystemActionShowAllWindows,
		SystemActionShowDesktop,
		SystemActionRevealPasswordPrompt,
	}
}

func IsValidSystemAction(action string) bool {
	switch action {
	case SystemActionShowAllWindows, SystemActionShowDesktop, SystemActionRevealPasswordPrompt:
		return true
	default:
		return false
	}
}

const (
	ErrorCodeScreenPermission        ErrorCode = "screen_permission_required"
	ErrorCodeAccessibilityPermission ErrorCode = "accessibility_permission_required"
	ErrorCodeScreenCapture           ErrorCode = "screen_capture_failed"
	ErrorCodeVideo                   ErrorCode = "video_failed"
	// ErrorCodeDesktopUnavailable reports a transient, recoverable desktop
	// capture interruption (e.g. Windows UAC prompt, lock screen, or
	// Ctrl+Alt+Del secure desktop switch). Controllers must keep the session
	// alive and auto-clear the warning once video frames resume.
	ErrorCodeDesktopUnavailable ErrorCode = "desktop_unavailable"
	ErrorCodeInput              ErrorCode = "input_failed"
	ErrorCodeInputPrivilege     ErrorCode = "input_privilege_required"
	// ErrorCodeInputSecureInput reports that macOS Secure Event Input is active
	// (e.g. a password field, Touch ID prompt, or terminal Secure Keyboard Entry),
	// so synthesized key presses and text input are blocked by the OS until the
	// remote host leaves that field.
	ErrorCodeInputSecureInput ErrorCode = "input_secure_input"
	// ErrorCodeInputSecureDesktop reports that input injection was blocked by a
	// Windows lock screen or UAC secure desktop because the remote agent is not
	// running under DeskPeer System Service (LocalSystem).
	ErrorCodeInputSecureDesktop ErrorCode = "input_secure_desktop_required"
	// ErrorCodeInputSASService: Ctrl+Alt+Del (SendSAS) only works when the
	// Windows agent runs as LocalSystem under DeskPeer System Service.
	ErrorCodeInputSASService ErrorCode = "input_sas_service_required"
	// ErrorCodePrivacyCurtainUnsupported reports a non-fatal host privacy
	// blackout refusal or safety auto-abort (for example Windows 10 < 2004,
	// non-DXGI gdigrab capture fallback, or DWM/driver black-frame masking).
	ErrorCodePrivacyCurtainUnsupported ErrorCode = "privacy_curtain_unsupported"
	ErrorCodeAudioCapture              ErrorCode = "audio_capture_failed"
	ErrorCodeFileTransfer              ErrorCode = "file_transfer_failed"
	ErrorCodeTerminal                  ErrorCode = "terminal_failed"
	ErrorCodeAgentCLI                  ErrorCode = "agent_cli_failed"
	ErrorCodePortForward               ErrorCode = "port_forward_failed"
	ErrorCodePolicyBlocked             ErrorCode = "policy_blocked"
)

type MonitorInfo struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	RefreshRate int    `json:"refresh_rate,omitempty"`
	Primary     bool   `json:"primary"`
}

type ClipboardFileMeta struct {
	Name  string `json:"name"`
	Size  int64  `json:"size,omitempty"`
	IsDir bool   `json:"is_dir,omitempty"`
}

// HostVideoStats reports live host-side video capture and encoder metrics so
// Session Diagnostics can distinguish host capture/encode bottlenecks from
// transport or viewer decode issues without inspecting remote logs.
type HostVideoStats struct {
	Encoder       string  `json:"encoder,omitempty"`
	Capture       string  `json:"capture,omitempty"`
	Serialized    bool    `json:"serialized,omitempty"`
	TargetFPS     int     `json:"target_fps,omitempty"`
	EncodeFPS     float64 `json:"encode_fps,omitempty"`
	CaptureFPS    float64 `json:"capture_fps,omitempty"`
	RepeatFPS     float64 `json:"repeat_fps,omitempty"`
	EmptyPackets  uint64  `json:"empty_packets,omitempty"`
	PipeDropped   uint64  `json:"pipe_dropped,omitempty"`
	EncodeMeanMs  float64 `json:"encode_mean_ms,omitempty"`
	EncodeP95Ms   float64 `json:"encode_p95_ms,omitempty"`
	CaptureMeanMs float64 `json:"capture_mean_ms,omitempty"`
	BitrateKbps   int     `json:"bitrate_kbps,omitempty"`
}

type ControlMessage struct {
	Type             ControlType             `json:"type"`
	Monitors         []MonitorInfo           `json:"monitors,omitempty"`
	MonitorID        int                     `json:"monitor_id,omitempty"`
	Enabled          *bool                   `json:"enabled,omitempty"`
	Locked           *bool                   `json:"locked,omitempty"`
	Video            *VideoSettings          `json:"video,omitempty"`
	VideoCaps        *VideoCodecCapabilities `json:"video_caps,omitempty"`
	HostVideoStats   *HostVideoStats         `json:"host_video_stats,omitempty"`
	Transport        string                  `json:"transport,omitempty"`
	Relay            bool                    `json:"relay,omitempty"`
	Codec            VideoCodec              `json:"codec,omitempty"`
	Codecs           []VideoCodec            `json:"codecs,omitempty"`
	Message          string                  `json:"message,omitempty"`
	Code             ErrorCode               `json:"code,omitempty"`
	Cursor           string                  `json:"cursor,omitempty"`
	FileID           string                  `json:"file_id,omitempty"`
	FileName         string                  `json:"file_name,omitempty"`
	FilePath         string                  `json:"file_path,omitempty"`
	FileDone         bool                    `json:"file_done,omitempty"`
	Sent             int64                   `json:"sent,omitempty"`
	Total            int64                   `json:"total,omitempty"`
	FileCount        int                     `json:"file_count,omitempty"`
	ClipboardOfferID string                  `json:"clipboard_offer_id,omitempty"`
	ClipboardBatchID string                  `json:"clipboard_batch_id,omitempty"`
	ClipboardHash    string                  `json:"clipboard_hash,omitempty"`
	ClipboardFiles   []ClipboardFileMeta     `json:"clipboard_files,omitempty"`
	Permissions      *Permissions            `json:"permissions,omitempty"`
	Action           string                  `json:"action,omitempty"`
	SystemActions    []string                `json:"system_actions,omitempty"`
	RequestID        string                  `json:"request_id,omitempty"`
	MaxWidth         int                     `json:"max_width,omitempty"`
	Quality          int                     `json:"quality,omitempty"`
	Width            int                     `json:"width,omitempty"`
	Height           int                     `json:"height,omitempty"`
	MimeType         string                  `json:"mime_type,omitempty"`
	ChunkIdx         int                     `json:"chunk_idx,omitempty"`
	ChunkCnt         int                     `json:"chunk_cnt,omitempty"`
	Data             string                  `json:"data,omitempty"`
	CropX            int                     `json:"crop_x,omitempty"`
	CropY            int                     `json:"crop_y,omitempty"`
	CropW           int                `json:"crop_w,omitempty"`
	CropH           int                `json:"crop_h,omitempty"`
	DrawCursor      bool               `json:"draw_cursor,omitempty"`
	DiffOnly        bool               `json:"diff_only,omitempty"`
	Changed         *bool              `json:"changed,omitempty"`
	ChangeRatio     float64            `json:"change_ratio,omitempty"`
	WindowID        string             `json:"window_id,omitempty"`
	WindowQuery     string             `json:"window_query,omitempty"`
	NodeID          string             `json:"node_id,omitempty"`
	UIAction        string             `json:"ui_action,omitempty"`
	UIValue         string             `json:"ui_value,omitempty"`
	UIActionResult  *UIActionResult    `json:"ui_action_result,omitempty"`
	MaxDepth        int                `json:"max_depth,omitempty"`
	MaxNodes        int                `json:"max_nodes,omitempty"`
	InteractiveOnly bool               `json:"interactive_only,omitempty"`
	UIWindows       []UIWindowInfo     `json:"ui_windows,omitempty"`
	UINodes         []UITreeNode       `json:"ui_nodes,omitempty"`
	OCRLanguage     string             `json:"ocr_language,omitempty"`
	OCRBlocks       []OCRTextBlock     `json:"ocr_blocks,omitempty"`
	MobileSerial    string             `json:"mobile_serial,omitempty"`
	MobileDevices   []MobileDeviceInfo `json:"mobile_devices,omitempty"`
	MobilePayload   string             `json:"mobile_payload,omitempty"`
}

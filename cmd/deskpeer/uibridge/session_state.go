package uibridge

type FileTransferCardState struct {
	Visible     bool
	Active      bool
	Direction   string
	FileName    string
	Detail      string
	SentBytes   int64
	TotalBytes  int64
	Tone        ToastTone
	ActionLabel string
	HasAction   bool
}

type SessionDiagnosticsState struct {
	Open        bool
	RTTMs       float64
	FPS         float64
	PacketLoss  float64
	BitrateMbps float64
	CodecLabel   string
	Resolution   string
	RefreshLabel string
	ScaleLabel   string
	ClarityHint  string
	CursorHint   string
	PathLabel   string
	DecodeMode  string
	RTTHistory  []float64
}

type SessionState struct {
	SessionID                  string
	Dark                       bool
	HighContrast               bool
	ReduceMotion               bool
	DeviceName                 string
	StatusText                 string
	StatusDetail               string
	CompactMeta                string
	CompactRTTRange            uint8 // latency bucket: 0 none, 1 good, 2 warning, 3 bad
	Connected                  bool
	HasVideoFrame              bool
	ViewOnly                   bool
	LocalViewOnly              bool
	FilesDisabled              bool
	PortForwardDisabled        bool
	ActivePortForwards         int
	KeyboardAllowed            bool
	UIPIWarningText            string
	ForceRelay                 bool
	FitMode                    int // 0=fit, 1=fill
	QualityPreset              int // legacy alias for SelectedResolutionIdx
	SelectedFPSIdx             int // 0=30, 1=60, 2=90, 3=120
	Resolutions                []string
	SelectedResIdx             int
	ActiveCodec                string
	CodecOptions               []string
	CodecDisabled              []bool
	CodecTooltips              []string
	CodecHint                  string
	CodecRecommendHEVC         bool
	CodecRecommendText         string
	SoftwareAV1PromptOpen      bool
	SoftwareAV1PromptDetail    string
	SelectedCodecIdx           int
	DecoderOptions             []string
	DecoderDisabled            []bool
	DecoderTooltips            []string
	DecoderHint                string
	SelectedDecoderIdx         int
	PreferredTURNNode          string
	TURNNodes                  []TURNNodeItem
	TURNProbeBusy              bool
	ActiveTURNLabel            string
	BitrateMbps                int
	BitrateAuto                bool
	MinBitrateMbps             int
	MaxBitrateMbps             int
	MidBitrateMbps             int
	LinkSpeedLabel             string
	SharpText444               bool
	SharpTextDisabled          bool
	SharpTextSubtitle          string
	AudioEnabled               bool
	MicEnabled                 bool
	MicSupported               bool
	MicLabel                   string
	ClipboardSync              bool
	LocalCursor                bool
	LocalCursorHintText        string
	SwapCmdCtrlVisible         bool
	SwapCmdCtrl                bool
	RemoteIME                  bool
	LockOnDisconnect           bool
	LockOnDisconnectScope      string // "global" or "session"
	CanAddGuestDevice          bool
	AddGuestBusy               bool
	PrivacyCurtain             bool
	PrivacyAvail               bool
	OpenPopover                string // "", "display", "audio", "actions"
	Fullscreen                 bool
	FullscreenChromeHidden     bool
	FullscreenChromePeek       bool
	FullscreenHandleEdge       uint8
	FullscreenHandlePos        float32
	FullscreenHandleDragging   bool
	FullscreenHandleDragX      float32
	FullscreenHandleDragY      float32
	Diagnostics                SessionDiagnosticsState
	FileTransfer               FileTransferCardState
	Files                      FileManagerState
	Terminal                   TerminalSessionState
	Agent                      AgentSessionState
	PortForward                PortForwardState
	ToastText                  string
	ToastTone                  ToastTone
	Tabs                       SessionTabsState
	EndOverlay                 SessionEndOverlayState
	RelativeMouseLocked        bool
	GamepadPassthrough         bool
	DirectDisplayActive        bool
	FECEnabled                 bool
	NativeMediaBackend         string
	RemoteScreenLocked         bool
	RemoteSecureDesktopBlocked bool
	FileDragOver               bool
}

type SessionActions struct {
	Tr                      func(string) string
	MarkTooltipVisible      func()
	MarkChromeButtonPressed func()
	TogglePopover           func(name string)
	ClosePopovers             func()
	SetFitMode                func(mode int)
	SnapWindowToAspect        func()
	SetQualityPreset          func(preset int)
	SetFPSIdx                 func(index int)
	SetResolutionIdx          func(index int)
	SetCodec                  func(codec string)
	SetCodecIdx               func(index int)
	SwitchToHardwareHEVC      func()
	DismissSoftwareAV1Prompt  func()
	SetDecoderIdx             func(index int)
	SelectTURNNode            func(host string)
	RefreshTURNNodes          func()
	ChangeBitrate             func(mbps int)
	CommitBitrate             func(mbps int)
	ResetBitrateAuto          func()
	RefreshLinkSpeed          func()
	ToggleSharpText444        func(bool)
	ToggleAudio               func(bool)
	ToggleMic                 func(bool)
	ToggleClipboardSync       func(bool)
	ToggleLocalCursor         func(bool)
	EnableLocalCursor         func()
	DismissLocalCursorHint    func()
	ToggleSwapCmdCtrl         func(bool)
	ToggleRemoteIME           func(bool)
	ToggleLockOnDisconnect    func(bool)
	SetLockOnDisconnectScope  func(string)
	RequestAddGuestDevice     func()
	TogglePrivacy             func(bool)
	ToggleRelativeMouse       func(bool)
	ToggleGamepad             func(bool)
	SendShowAllWindows        func()
	SendShowDesktop           func()
	SendRevealPasswordPrompt  func()
	SendCtrlAltDel            func()
	SendLockScreen            func()
	SendFile                  func()
	DismissFileTransfer       func()
	TriggerFileTransferAction func()
	ToggleDiagnostics         func()
	// ClearLocalViewOnly exits a watch-only session the user started (the
	// View-only chip is otherwise a dead end: localViewOnly has no other UI).
	ClearLocalViewOnly           func()
	CopyDiagnostics              func()
	ToggleFullscreen             func()
	ToggleFullscreenChromeHidden func()
	SetFullscreenChromePeek      func(bool)
	DragFullscreenHandle         func(dx, dy, winW, winH float32)
	EndFullscreenHandleDrag      func(winW, winH float32, canceled bool) bool
	ReconnectTURN                func()
	Disconnect                   func()
	Files                        FileManagerActions
	Terminal                     TerminalActions
	Agent                        AgentSessionActions
	Tabs                         SessionTabActions
	PortForward                  PortForwardActions
}

func (a SessionActions) Translate(key string) string {
	if a.Tr != nil {
		return a.Tr(key)
	}
	return key
}

func (a SessionActions) Safe() SessionActions {
	out := a
	if out.Tr == nil {
		out.Tr = func(s string) string { return s }
	}
	if out.MarkTooltipVisible == nil {
		out.MarkTooltipVisible = func() {}
	}
	if out.MarkChromeButtonPressed == nil {
		out.MarkChromeButtonPressed = func() {}
	}
	if out.TogglePopover == nil {
		out.TogglePopover = func(string) {}
	}
	if out.ClosePopovers == nil {
		out.ClosePopovers = func() {}
	}
	if out.SetFitMode == nil {
		out.SetFitMode = func(int) {}
	}
	if out.SnapWindowToAspect == nil {
		out.SnapWindowToAspect = func() {}
	}
	if out.SetQualityPreset == nil {
		out.SetQualityPreset = func(int) {}
	}
	if out.SetFPSIdx == nil {
		out.SetFPSIdx = func(int) {}
	}
	if out.SetResolutionIdx == nil {
		out.SetResolutionIdx = out.SetQualityPreset
	}
	if out.SetCodec == nil {
		out.SetCodec = func(string) {}
	}
	if out.SetCodecIdx == nil {
		out.SetCodecIdx = func(int) {}
	}
	if out.SwitchToHardwareHEVC == nil {
		out.SwitchToHardwareHEVC = func() {}
	}
	if out.DismissSoftwareAV1Prompt == nil {
		out.DismissSoftwareAV1Prompt = func() {}
	}
	if out.SetDecoderIdx == nil {
		out.SetDecoderIdx = func(int) {}
	}
	if out.SelectTURNNode == nil {
		out.SelectTURNNode = func(string) {}
	}
	if out.RefreshTURNNodes == nil {
		out.RefreshTURNNodes = func() {}
	}
	if out.ChangeBitrate == nil {
		out.ChangeBitrate = func(int) {}
	}
	if out.CommitBitrate == nil {
		out.CommitBitrate = func(int) {}
	}
	if out.ResetBitrateAuto == nil {
		out.ResetBitrateAuto = func() {}
	}
	if out.RefreshLinkSpeed == nil {
		out.RefreshLinkSpeed = func() {}
	}
	if out.ToggleSharpText444 == nil {
		out.ToggleSharpText444 = func(bool) {}
	}
	if out.ToggleAudio == nil {
		out.ToggleAudio = func(bool) {}
	}
	if out.ToggleMic == nil {
		out.ToggleMic = func(bool) {}
	}
	if out.ToggleClipboardSync == nil {
		out.ToggleClipboardSync = func(bool) {}
	}
	if out.ToggleLocalCursor == nil {
		out.ToggleLocalCursor = func(bool) {}
	}
	if out.EnableLocalCursor == nil {
		out.EnableLocalCursor = func() {}
	}
	if out.DismissLocalCursorHint == nil {
		out.DismissLocalCursorHint = func() {}
	}
	if out.ToggleSwapCmdCtrl == nil {
		out.ToggleSwapCmdCtrl = func(bool) {}
	}
	if out.ToggleRemoteIME == nil {
		out.ToggleRemoteIME = func(bool) {}
	}
	out.fillControlActionDefaults()
	out.Files = out.Files.Safe()
	out.Terminal = out.Terminal.Safe()
	out.Agent = out.Agent.Safe()
	out.Tabs = out.Tabs.Safe()
	out.PortForward = out.PortForward.Safe()
	return out
}

func (a *SessionActions) fillControlActionDefaults() {
	if a.ToggleLockOnDisconnect == nil {
		a.ToggleLockOnDisconnect = func(bool) {}
	}
	if a.SetLockOnDisconnectScope == nil {
		a.SetLockOnDisconnectScope = func(string) {}
	}
	if a.RequestAddGuestDevice == nil {
		a.RequestAddGuestDevice = func() {}
	}
	if a.TogglePrivacy == nil {
		a.TogglePrivacy = func(bool) {}
	}
	if a.ToggleRelativeMouse == nil {
		a.ToggleRelativeMouse = func(bool) {}
	}
	if a.ToggleGamepad == nil {
		a.ToggleGamepad = func(bool) {}
	}
	if a.SendShowAllWindows == nil {
		a.SendShowAllWindows = func() {}
	}
	if a.SendShowDesktop == nil {
		a.SendShowDesktop = func() {}
	}
	if a.SendRevealPasswordPrompt == nil {
		a.SendRevealPasswordPrompt = func() {}
	}
	if a.SendCtrlAltDel == nil {
		a.SendCtrlAltDel = func() {}
	}
	if a.SendLockScreen == nil {
		a.SendLockScreen = func() {}
	}
	if a.SendFile == nil {
		a.SendFile = func() {}
	}
	if a.DismissFileTransfer == nil {
		a.DismissFileTransfer = func() {}
	}
	if a.TriggerFileTransferAction == nil {
		a.TriggerFileTransferAction = func() {}
	}
	if a.ToggleDiagnostics == nil {
		a.ToggleDiagnostics = func() {}
	}
	if a.ClearLocalViewOnly == nil {
		a.ClearLocalViewOnly = func() {}
	}
	if a.CopyDiagnostics == nil {
		a.CopyDiagnostics = func() {}
	}
	if a.ToggleFullscreen == nil {
		a.ToggleFullscreen = func() {}
	}
	if a.ToggleFullscreenChromeHidden == nil {
		a.ToggleFullscreenChromeHidden = func() {}
	}
	if a.SetFullscreenChromePeek == nil {
		a.SetFullscreenChromePeek = func(bool) {}
	}
	if a.DragFullscreenHandle == nil {
		a.DragFullscreenHandle = func(float32, float32, float32, float32) {}
	}
	if a.EndFullscreenHandleDrag == nil {
		a.EndFullscreenHandleDrag = func(float32, float32, bool) bool { return false }
	}
	if a.ReconnectTURN == nil {
		a.ReconnectTURN = func() {}
	}
	if a.Disconnect == nil {
		a.Disconnect = func() {}
	}
}

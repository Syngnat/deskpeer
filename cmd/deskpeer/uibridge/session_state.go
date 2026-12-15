package uibridge

type MonitorOption struct {
	Index  int
	Label  string
	Active bool
}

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
	CodecLabel  string
	Resolution  string
	ScaleLabel  string
	ClarityHint string
	PathLabel   string
	DecodeMode  string
	RTTHistory  []float64
}

type SessionState struct {
	Dark                     bool
	HighContrast             bool
	ReduceMotion             bool
	DeviceName               string
	StatusText               string
	StatusDetail             string
	CompactMeta              string
	CompactRTTRange          uint8 // latency bucket: 0 none, 1 good, 2 warning, 3 bad
	Connected                bool
	HasVideoFrame            bool
	ViewOnly                 bool
	LocalViewOnly            bool
	FilesDisabled            bool
	KeyboardAllowed          bool
	UIPIWarningText          string
	ForceRelay               bool
	FitMode                  int // 0=fit, 1=fill
	QualityPreset            int // legacy alias for SelectedResolutionIdx
	SelectedFPSIdx           int // 0=30, 1=60, 2=90, 3=120
	Resolutions              []string
	SelectedResIdx           int
	ActiveCodec              string
	CodecOptions             []string
	CodecDisabled            []bool
	CodecTooltips            []string
	CodecHint                string
	CodecRecommendHEVC       bool
	CodecRecommendText       string
	SoftwareAV1PromptOpen    bool
	SoftwareAV1PromptDetail  string
	SelectedCodecIdx         int
	DecoderOptions           []string
	DecoderDisabled          []bool
	DecoderTooltips          []string
	DecoderHint              string
	SelectedDecoderIdx       int
	PreferredTURNNode        string
	TURNNodes                []TURNNodeItem
	TURNProbeBusy            bool
	ActiveTURNLabel          string
	BitrateMbps              int
	BitrateAuto              bool
	MinBitrateMbps           int
	MaxBitrateMbps           int
	MidBitrateMbps           int
	LinkSpeedLabel           string
	SharpText444             bool
	SharpTextDisabled        bool
	SharpTextSubtitle        string
	AudioEnabled             bool
	MicEnabled               bool
	MicSupported             bool
	MicLabel                 string
	ClipboardSync            bool
	SwapCmdCtrlVisible       bool
	SwapCmdCtrl              bool
	LockOnDisconnect         bool
	CanAddGuestDevice        bool
	AddGuestBusy             bool
	PrivacyCurtain           bool
	PrivacyAvail             bool
	Monitors                 []MonitorOption
	OpenPopover              string // "", "display", "audio", "actions"
	Fullscreen               bool
	FullscreenChromeHidden   bool
	FullscreenChromePeek     bool
	FullscreenHandleEdge     uint8
	FullscreenHandlePos      float32
	FullscreenHandleDragging bool
	FullscreenHandleDragX    float32
	FullscreenHandleDragY    float32
	Diagnostics              SessionDiagnosticsState
	FileTransfer             FileTransferCardState
	Files                    FileManagerState
	Terminal                 TerminalSessionState
	Agent                    AgentSessionState
	ToastText                string
	ToastTone                ToastTone
	Tabs                     SessionTabsState
	EndOverlay               SessionEndOverlayState
	RelativeMouseLocked      bool
	GamepadPassthrough       bool
	DirectDisplayActive      bool
	FECEnabled               bool
	NativeMediaBackend       string
	FileDragOver             bool
}

type SessionActions struct {
	Tr                        func(string) string
	TogglePopover             func(name string)
	ClosePopovers             func()
	SelectMonitor             func(index int)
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
	ToggleSwapCmdCtrl         func(bool)
	ToggleLockOnDisconnect    func(bool)
	RequestAddGuestDevice     func()
	TogglePrivacy             func(bool)
	ToggleRelativeMouse       func(bool)
	ToggleGamepad             func(bool)
	SendShowAllWindows        func()
	SendShowDesktop           func()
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
	if out.TogglePopover == nil {
		out.TogglePopover = func(string) {}
	}
	if out.ClosePopovers == nil {
		out.ClosePopovers = func() {}
	}
	if out.SelectMonitor == nil {
		out.SelectMonitor = func(int) {}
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
	if out.ToggleSwapCmdCtrl == nil {
		out.ToggleSwapCmdCtrl = func(bool) {}
	}
	if out.ToggleLockOnDisconnect == nil {
		out.ToggleLockOnDisconnect = func(bool) {}
	}
	if out.RequestAddGuestDevice == nil {
		out.RequestAddGuestDevice = func() {}
	}
	if out.TogglePrivacy == nil {
		out.TogglePrivacy = func(bool) {}
	}
	if out.ToggleRelativeMouse == nil {
		out.ToggleRelativeMouse = func(bool) {}
	}
	if out.ToggleGamepad == nil {
		out.ToggleGamepad = func(bool) {}
	}
	if out.SendShowAllWindows == nil {
		out.SendShowAllWindows = func() {}
	}
	if out.SendShowDesktop == nil {
		out.SendShowDesktop = func() {}
	}
	if out.SendCtrlAltDel == nil {
		out.SendCtrlAltDel = func() {}
	}
	if out.SendLockScreen == nil {
		out.SendLockScreen = func() {}
	}
	if out.SendFile == nil {
		out.SendFile = func() {}
	}
	if out.DismissFileTransfer == nil {
		out.DismissFileTransfer = func() {}
	}
	if out.TriggerFileTransferAction == nil {
		out.TriggerFileTransferAction = func() {}
	}
	if out.ToggleDiagnostics == nil {
		out.ToggleDiagnostics = func() {}
	}
	if out.ClearLocalViewOnly == nil {
		out.ClearLocalViewOnly = func() {}
	}
	if out.CopyDiagnostics == nil {
		out.CopyDiagnostics = func() {}
	}
	if out.ToggleFullscreen == nil {
		out.ToggleFullscreen = func() {}
	}
	if out.ToggleFullscreenChromeHidden == nil {
		out.ToggleFullscreenChromeHidden = func() {}
	}
	if out.SetFullscreenChromePeek == nil {
		out.SetFullscreenChromePeek = func(bool) {}
	}
	if out.DragFullscreenHandle == nil {
		out.DragFullscreenHandle = func(float32, float32, float32, float32) {}
	}
	if out.EndFullscreenHandleDrag == nil {
		out.EndFullscreenHandleDrag = func(float32, float32, bool) bool { return false }
	}
	if out.ReconnectTURN == nil {
		out.ReconnectTURN = func() {}
	}
	if out.Disconnect == nil {
		out.Disconnect = func() {}
	}
	out.Files = out.Files.Safe()
	out.Terminal = out.Terminal.Safe()
	out.Agent = out.Agent.Safe()
	out.Tabs = out.Tabs.Safe()
	return out
}

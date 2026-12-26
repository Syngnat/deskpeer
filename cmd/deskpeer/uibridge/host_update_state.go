package uibridge

type HostPermissionToggle struct {
	Key     string
	Label   string
	Enabled bool
	Locked  bool
}

type HostState struct {
	Active              bool
	IsAIMCP             bool
	LatestAIActivity    string
	IsAgentCLI          bool
	IsShell               bool
	IsFiles               bool
	IsPortForward         bool
	ControllerName        string
	ControllerOS        string
	ControllerEmail     string
	SessionID           string
	ElapsedLabel        string
	TransportLabel      string
	RTTMs               float64
	Paused              bool
	Disconnecting       bool
	DisconnectLabel     string
	ShieldExpanded      bool
	OverlayHidden       bool
	PrivacyCurtain      bool
	PrivacySupported    bool
	LocalInputPriority  bool
	ApprovalOpen        bool
	ApprovalIsAgentCLI  bool
	ApprovalIsShell       bool
	ApprovalIsFiles       bool
	ApprovalIsPortForward bool
	ApprovalIsGrant       bool
	ApprovalNote        string
	ApprovalSubmitting  bool
	ApprovalError       string
	ApprovalExpiresSec  int
	ApprovalTrustDevice bool
	ApprovalPerms       []HostPermissionToggle
}

// ApprovalAgentCLI reports whether the active approval modal is for a Remote Agent CLI session.
func (h HostState) ApprovalAgentCLI() bool {
	return h.ApprovalIsAgentCLI || (!h.Active && h.IsAgentCLI)
}

// ApprovalShell reports whether the active approval modal is for a Remote Shell session.
func (h HostState) ApprovalShell() bool {
	return h.ApprovalIsShell || (!h.Active && h.IsShell)
}

// ApprovalFiles reports whether the active approval modal is for a File Transfer session.
func (h HostState) ApprovalFiles() bool {
	return h.ApprovalIsFiles || (!h.Active && h.IsFiles)
}

// ApprovalPortForward reports whether the active approval modal is for a Port Forwarding session.
func (h HostState) ApprovalPortForward() bool {
	return h.ApprovalIsPortForward || (!h.Active && h.IsPortForward)
}

type HostActions struct {
	TogglePause         func()
	SendFile            func()
	ToggleShieldExpand  func()
	RestoreOverlay      func()
	TogglePrivacy       func(bool)
	ToggleLocalPriority func(bool)
	Disconnect          func()
	ToggleApprovalPerm  func(key string, on bool)
	SetApprovalTrust    func(bool)
	ApproveFull          func()
	ApproveViewOnly      func()
	RejectApproval       func()
	ApproveGrantTrusted  func()
	ApproveGrantApproval func()
	RejectGrant          func()
}

func (a HostActions) safe() HostActions {
	out := a
	if out.TogglePause == nil {
		out.TogglePause = func() {}
	}
	if out.SendFile == nil {
		out.SendFile = func() {}
	}
	if out.ToggleShieldExpand == nil {
		out.ToggleShieldExpand = func() {}
	}
	if out.RestoreOverlay == nil {
		out.RestoreOverlay = func() {}
	}
	if out.TogglePrivacy == nil {
		out.TogglePrivacy = func(bool) {}
	}
	if out.ToggleLocalPriority == nil {
		out.ToggleLocalPriority = func(bool) {}
	}
	if out.Disconnect == nil {
		out.Disconnect = func() {}
	}
	if out.ToggleApprovalPerm == nil {
		out.ToggleApprovalPerm = func(string, bool) {}
	}
	if out.SetApprovalTrust == nil {
		out.SetApprovalTrust = func(bool) {}
	}
	if out.ApproveFull == nil {
		out.ApproveFull = func() {}
	}
	if out.ApproveViewOnly == nil {
		out.ApproveViewOnly = func() {}
	}
	if out.RejectApproval == nil {
		out.RejectApproval = func() {}
	}
	if out.ApproveGrantTrusted == nil {
		out.ApproveGrantTrusted = func() {}
	}
	if out.ApproveGrantApproval == nil {
		out.ApproveGrantApproval = func() {}
	}
	if out.RejectGrant == nil {
		out.RejectGrant = func() {}
	}
	return out
}

type UpdatePhase uint8

const (
	UpdatePhaseUpToDate UpdatePhase = iota
	UpdatePhaseChecking
	UpdatePhaseAvailable
	UpdatePhaseDownloading
	UpdatePhaseReady
	UpdatePhaseError
	UpdatePhaseDisabled
)

type ReleaseNoteCategory string

const (
	ReleaseNoteFeature  ReleaseNoteCategory = "feature"
	ReleaseNoteImprove  ReleaseNoteCategory = "improve"
	ReleaseNoteFix      ReleaseNoteCategory = "fix"
	ReleaseNoteSecurity ReleaseNoteCategory = "security"
	ReleaseNoteGeneral  ReleaseNoteCategory = "general"
)

type ReleaseNoteSpan struct {
	Text string
	Bold bool
	Code bool
}

type ReleaseNoteItem struct {
	Category  ReleaseNoteCategory
	Title     string
	Body      string
	BodySpans []ReleaseNoteSpan
}

type UpdateState struct {
	Open                  bool
	HasUpdate             bool
	Phase                 UpdatePhase
	CurrentVersion        string
	AvailableVersion      string
	ReleaseNotes          string
	ReleaseItems          []ReleaseNoteItem
	ReleaseTechnicalNotes string
	ShowTechnicalNotes    bool
	Progress              float64
	ProgressDetail        string
	ErrorText             string
	ErrorTitle            string
	ErrorSummary          string
	ErrorSteps            []string
	ErrorDetail           string
	ErrorCanResume        bool
	DisabledReason        string
	Channel               string
}

type UpdateActions struct {
	Open                 func()
	Close                func()
	CheckNow             func()
	Download             func()
	Retry                func()
	Cancel               func()
	Install              func()
	OpenURL              func()
	CopyErrorDetail      func()
	ToggleTechnicalNotes func()
	SetChannel           func(string)
}

func (a UpdateActions) safe() UpdateActions {
	out := a
	if out.Open == nil {
		out.Open = func() {}
	}
	if out.Close == nil {
		out.Close = func() {}
	}
	if out.CheckNow == nil {
		out.CheckNow = func() {}
	}
	if out.Download == nil {
		out.Download = func() {}
	}
	if out.Retry == nil {
		out.Retry = func() {}
	}
	if out.Cancel == nil {
		out.Cancel = func() {}
	}
	if out.Install == nil {
		out.Install = func() {}
	}
	if out.OpenURL == nil {
		out.OpenURL = func() {}
	}
	if out.CopyErrorDetail == nil {
		out.CopyErrorDetail = func() {}
	}
	if out.ToggleTechnicalNotes == nil {
		out.ToggleTechnicalNotes = func() {}
	}
	if out.SetChannel == nil {
		out.SetChannel = func(string) {}
	}
	return out
}

type MacInstallState struct {
	Open   bool
	Busy   bool
	Detail string
	Error  string
}

type MacInstallActions struct {
	Close   func()
	Install func()
}

func (a MacInstallActions) safe() MacInstallActions {
	out := a
	if out.Close == nil {
		out.Close = func() {}
	}
	if out.Install == nil {
		out.Install = func() {}
	}
	return out
}

type HostHealthState struct {
	Offline              bool
	Degraded             bool
	Persistent           bool
	BannerVisible        bool
	GuideOpen            bool
	Busy                 bool
	Reason               string
	Title                string
	Summary              string
	Detail               string
	PrimaryActionLabel   string
	SecondaryActionLabel string
	ShowMacPerms         bool
	LogPath              string
	Steps                []string
}

func (h HostHealthState) HasAlert() bool {
	return h.Offline || h.Degraded
}

type HostHealthActions struct {
	PrimaryAction   func()
	SecondaryAction func()
	OpenGuide       func()
	CloseGuide      func()
	DismissBanner   func()
	OpenLogFolder   func()
	OpenMacPerms    func()
}

func (a HostHealthActions) safe() HostHealthActions {
	out := a
	if out.PrimaryAction == nil {
		out.PrimaryAction = func() {}
	}
	if out.SecondaryAction == nil {
		out.SecondaryAction = func() {}
	}
	if out.OpenGuide == nil {
		out.OpenGuide = func() {}
	}
	if out.CloseGuide == nil {
		out.CloseGuide = func() {}
	}
	if out.DismissBanner == nil {
		out.DismissBanner = func() {}
	}
	if out.OpenLogFolder == nil {
		out.OpenLogFolder = func() {}
	}
	if out.OpenMacPerms == nil {
		out.OpenMacPerms = func() {}
	}
	return out
}

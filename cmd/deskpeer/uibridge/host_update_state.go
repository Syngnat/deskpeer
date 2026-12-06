package uibridge

type HostPermissionToggle struct {
	Key     string
	Label   string
	Enabled bool
	Locked  bool
}

type HostState struct {
	Active              bool
	IsAgentCLI          bool
	IsShell             bool
	IsFiles             bool
	ControllerName      string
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
	ApprovalIsShell     bool
	ApprovalIsFiles     bool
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
	ApproveFull         func()
	ApproveViewOnly     func()
	RejectApproval      func()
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

type UpdateState struct {
	Open             bool
	HasUpdate        bool
	Phase            UpdatePhase
	CurrentVersion   string
	AvailableVersion string
	ReleaseNotes     string
	Progress         float64
	ProgressDetail   string
	ErrorText        string
	DisabledReason   string
	Channel          string
}

type UpdateActions struct {
	Open       func()
	Close      func()
	CheckNow   func()
	Download   func()
	Retry      func()
	Cancel     func()
	Install    func()
	OpenURL    func()
	SetChannel func(string)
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

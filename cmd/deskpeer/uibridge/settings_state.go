package uibridge

type ShortcutRowState struct {
	ID          string
	Label       string
	Description string
	BindingText string
	Recording   bool
	Custom      bool
}

type MacPermissionItem struct {
	Key     string
	Title   string
	Detail  string
	Granted bool
}

type TURNNodeItem struct {
	Host      string
	Label     string
	RTTMs     int
	Reachable bool
	Probed    bool
	Selected  bool
	Active    bool
	Custom    bool
}

type SettingsState struct {
	Category         int // 0=Appearance, 1=Shortcuts, 2=Network, 3=Security, 4=PortForwarding
	ShowMacPermsPage bool
	IsDarwin         bool
	IsWindows        bool
	Fingerprint      string

	// Shortcuts
	ShortcutsEnabled    bool
	CrossOSMappingMode  int
	RecordingShortcutID string
	ShortcutError       string
	Shortcuts           []ShortcutRowState

	// Network & Window
	ServerURLInput    string
	DefaultTurn       bool
	PreferredTURNNode string
	TURNNodes         []TURNNodeItem
	TURNProbeBusy     bool
	CustomICE         CustomICEState
	UpdateProxy       UpdateProxyState
	CloseBehavior     int // 0=Ask/Tray, 1=Minimize to tray, 2=Quit
	ReleaseChannel    string

	// Security & Host
	AccountEmail            string
	ChangePwCurrent         string
	ChangePwNew             string
	ChangePwConfirm         string
	ShowChangePw            bool
	ChangePwBusy            bool
	ChangePwError           string
	ChangePwSuccess         string
	UnattendedEnabled       bool
	UnattendedAllowExternal bool
	UnattendedPINInput      string
	ShowUnattendedPIN       bool
	AutoLockOnDisconnect    bool
	AutoLockScope           string // "global" or "session"
	PrivacyCurtainSupported bool
	PrivacyCurtainNeedsVDD  bool
	PrivacyCurtainUsesVDD   bool
	PrivacyCurtainDefault   bool
	AutostartEnabled        bool
	AutostartStatusText     string
	WinServiceInstalled     bool
	WinServiceRunning       bool
	WinServiceBusy          bool
	WinVDDSupportedOS       bool
	WinVDDInstalled         bool
	WinVDDBundled           bool
	WinVDDBusy              bool
	HostAutoUnlock              bool
	HostPortForwardEnabled      bool
	HostPortForwardLoopbackOnly bool
	PortForward                 PortForwardGlobalSettingsState
	UnlockCredConfigured        bool
	UnlockPasswordInput     string
	ShowUnlockPassword      bool
	UnlockCredError         string
	BiometricUnlockEnabled  bool
	BiometricAvailable      bool
	BiometricHasFace        bool
	BiometricBusy           bool
	BiometricStatusLabel    string
	BiometricCanLockNow     bool
	SettingsStatus          string
	SettingsError           string
	HostShells              []ShellOption
	HostDefaultShell        string
	AgentCLI                AgentCLISettingsState
	MCP                     MCPSettingsState
	IncomingGrants          []IncomingGrantItem
	IncomingGrantsBusy      bool

	// macOS permissions
	MacPermsBusy   bool
	MacPermsError  string
	MacLaunchHost  string
	MacPermissions []MacPermissionItem
}

type SettingsActions struct {
	SelectCategory            func(int)
	SetShowMacPermsPage       func(bool)
	SetShortcutsEnabled       func(bool)
	SetCrossOSMapping         func(int)
	StartRecordShortcut       func(id string)
	CancelRecordShortcut      func()
	ResetShortcut             func(id string)
	ResetAllShortcuts         func()
	SetServerURLInput         func(string)
	ApplyServerURL            func()
	ResetDefaultServerURL     func()
	SetDefaultTurn            func(bool)
	SelectTURNNode            func(host string)
	RefreshTURNNodes          func()
	CustomICE                 CustomICEActions
	UpdateProxy               UpdateProxyActions
	SetCloseBehavior          func(int)
	SetChangePwCurrent        func(string)
	SetChangePwNew            func(string)
	SetChangePwConfirm        func(string)
	SetShowChangePw           func(bool)
	SubmitChangePassword      func()
	SetUnattendedPINInput     func(string)
	SetShowUnattendedPIN      func(bool)
	SaveUnattendedPIN         func()
	DisableUnattended         func()
	SetUnattendedExternal     func(bool)
	SetAutoLockOnDisconnect   func(bool)
	SetAutoLockScope          func(string)
	SetPrivacyCurtainDefault  func(bool)
	ToggleAutostart           func(bool)
	InstallWinService         func()
	UninstallWinService       func()
	InstallWinVDD             func()
	UninstallWinVDD           func()
	SetHostAutoUnlock              func(bool)
	SetHostPortForwardEnabled      func(bool)
	SetHostPortForwardLoopbackOnly func(bool)
	PortForward                    PortForwardGlobalSettingsActions
	SetUnlockPasswordInput         func(string)
	SetShowUnlockPassword     func(bool)
	SaveUnlockCredential      func()
	ClearUnlockCredential     func()
	SetBiometricUnlock        func(bool)
	RefreshBiometricStatus    func()
	LockAppNow                func()
	CopyFingerprint           func()
	RefreshMacPermissions     func()
	OpenMacPermissionSettings func(key string)
	SetHostDefaultShell       func(string)
	RefreshIncomingGrants     func()
	RevokeIncomingGrant       func(grantID, controllerUserID string)
	AgentCLI                  AgentCLISettingsActions
	MCP                       MCPSettingsActions
}

func (a SettingsActions) safe() SettingsActions {
	out := a
	if out.SelectCategory == nil {
		out.SelectCategory = func(int) {}
	}
	if out.SetShowMacPermsPage == nil {
		out.SetShowMacPermsPage = func(bool) {}
	}
	if out.SetShortcutsEnabled == nil {
		out.SetShortcutsEnabled = func(bool) {}
	}
	if out.SetCrossOSMapping == nil {
		out.SetCrossOSMapping = func(int) {}
	}
	if out.StartRecordShortcut == nil {
		out.StartRecordShortcut = func(string) {}
	}
	if out.CancelRecordShortcut == nil {
		out.CancelRecordShortcut = func() {}
	}
	if out.ResetShortcut == nil {
		out.ResetShortcut = func(string) {}
	}
	if out.ResetAllShortcuts == nil {
		out.ResetAllShortcuts = func() {}
	}
	if out.SetServerURLInput == nil {
		out.SetServerURLInput = func(string) {}
	}
	if out.ApplyServerURL == nil {
		out.ApplyServerURL = func() {}
	}
	if out.ResetDefaultServerURL == nil {
		out.ResetDefaultServerURL = func() {}
	}
	if out.SetDefaultTurn == nil {
		out.SetDefaultTurn = func(bool) {}
	}
	if out.SelectTURNNode == nil {
		out.SelectTURNNode = func(string) {}
	}
	if out.RefreshTURNNodes == nil {
		out.RefreshTURNNodes = func() {}
	}
	if out.SetCloseBehavior == nil {
		out.SetCloseBehavior = func(int) {}
	}
	out.fillAccountPasswordDefaults()
	if out.SetUnattendedPINInput == nil {
		out.SetUnattendedPINInput = func(string) {}
	}
	if out.SetShowUnattendedPIN == nil {
		out.SetShowUnattendedPIN = func(bool) {}
	}
	if out.SaveUnattendedPIN == nil {
		out.SaveUnattendedPIN = func() {}
	}
	if out.DisableUnattended == nil {
		out.DisableUnattended = func() {}
	}
	if out.SetUnattendedExternal == nil {
		out.SetUnattendedExternal = func(bool) {}
	}
	if out.SetAutoLockOnDisconnect == nil {
		out.SetAutoLockOnDisconnect = func(bool) {}
	}
	if out.SetAutoLockScope == nil {
		out.SetAutoLockScope = func(string) {}
	}
	if out.SetPrivacyCurtainDefault == nil {
		out.SetPrivacyCurtainDefault = func(bool) {}
	}
	if out.ToggleAutostart == nil {
		out.ToggleAutostart = func(bool) {}
	}
	if out.InstallWinService == nil {
		out.InstallWinService = func() {}
	}
	if out.UninstallWinService == nil {
		out.UninstallWinService = func() {}
	}
	if out.InstallWinVDD == nil {
		out.InstallWinVDD = func() {}
	}
	if out.UninstallWinVDD == nil {
		out.UninstallWinVDD = func() {}
	}
	if out.SetHostAutoUnlock == nil {
		out.SetHostAutoUnlock = func(bool) {}
	}
	if out.SetHostPortForwardEnabled == nil {
		out.SetHostPortForwardEnabled = func(bool) {}
	}
	if out.SetHostPortForwardLoopbackOnly == nil {
		out.SetHostPortForwardLoopbackOnly = func(bool) {}
	}
	if out.SetUnlockPasswordInput == nil {
		out.SetUnlockPasswordInput = func(string) {}
	}
	if out.SetShowUnlockPassword == nil {
		out.SetShowUnlockPassword = func(bool) {}
	}
	if out.SaveUnlockCredential == nil {
		out.SaveUnlockCredential = func() {}
	}
	if out.ClearUnlockCredential == nil {
		out.ClearUnlockCredential = func() {}
	}
	if out.SetBiometricUnlock == nil {
		out.SetBiometricUnlock = func(bool) {}
	}
	if out.RefreshBiometricStatus == nil {
		out.RefreshBiometricStatus = func() {}
	}
	if out.LockAppNow == nil {
		out.LockAppNow = func() {}
	}
	if out.CopyFingerprint == nil {
		out.CopyFingerprint = func() {}
	}
	if out.RefreshMacPermissions == nil {
		out.RefreshMacPermissions = func() {}
	}
	if out.OpenMacPermissionSettings == nil {
		out.OpenMacPermissionSettings = func(string) {}
	}
	if out.SetHostDefaultShell == nil {
		out.SetHostDefaultShell = func(string) {}
	}
	if out.RefreshIncomingGrants == nil {
		out.RefreshIncomingGrants = func() {}
	}
	if out.RevokeIncomingGrant == nil {
		out.RevokeIncomingGrant = func(string, string) {}
	}
	out.CustomICE = out.CustomICE.safe()
	out.UpdateProxy = out.UpdateProxy.safe()
	out.AgentCLI = out.AgentCLI.safe()
	out.MCP = out.MCP.Safe()
	out.PortForward = out.PortForward.Safe()
	return out
}

func (a *SettingsActions) fillAccountPasswordDefaults() {
	if a.SetChangePwCurrent == nil {
		a.SetChangePwCurrent = func(string) {}
	}
	if a.SetChangePwNew == nil {
		a.SetChangePwNew = func(string) {}
	}
	if a.SetChangePwConfirm == nil {
		a.SetChangePwConfirm = func(string) {}
	}
	if a.SetShowChangePw == nil {
		a.SetShowChangePw = func(bool) {}
	}
	if a.SubmitChangePassword == nil {
		a.SubmitChangePassword = func() {}
	}
}

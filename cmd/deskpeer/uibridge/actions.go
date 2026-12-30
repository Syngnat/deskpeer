package uibridge

// Actions exposes nil-safe intent callbacks from UI views back into the core app.
type Actions struct {
	Tr func(string) string

	// Global navigation & theme
	SelectTab              func(TopTab)
	SetDevicesViewMode     func(DevicesViewMode)
	SelectThemePreset      func(presetID string)
	SetAppearanceMode      func(mode int)
	SetLanguageIdx         func(idx int)
	SignOut                func()
	ConfirmCloseBehavior   func(minimizeToTray bool)
	DismissClosePrompt     func()
	FocusSessions          func()
	OpenOnboarding         func()
	DismissOnboarding      func()
	OpenAddExternal        func()
	CloseAddExternal       func()
	SetAddExternalCode     func(string)
	SetAddExternalAlias    func(string)
	SetAddExternalPIN      func(string)
	SetAddExternalShowPIN  func(bool)
	SubmitAddExternal      func()
	RequestPostGuestAdd    func()
	DismissPostGuestPrompt func()

	// Auth (D06)
	SetAuthMode             func(AuthTab)
	SetAuthEmail            func(string)
	SetAuthPassword         func(string)
	SetAuthConfirmPassword  func(string)
	SetRegisterCode         func(string)
	SendRegistrationCode    func()
	SetAuthShowPassword     func(bool)
	SubmitAuth              func()
	OpenPasswordReset       func()
	ClosePasswordReset      func()
	SetResetCode            func(string)
	SetResetNewPassword     func(string)
	SetResetConfirmPassword func(string)
	SendPasswordResetCode   func()
	SubmitPasswordReset     func()
	RefreshQRAuth             func()
	CopyQRURL                 func()
	OpenMacPermissions        func()
	PromptBiometricUnlock     func()
	FallbackBiometricPassword func()

	// Devices (D01 / D02 / D11)
	SelectDevice           func(deviceID string)
	ConnectDevice          func(deviceID string)
	SetSessionKind         func(int)
	SetForceTURN           func(bool)
	RefreshDevices         func()
	SetDeviceQuery         func(string)
	SetStatusFilter        func(int)
	ToggleSortByName       func()
	SetUnattendedMode      func(bool)
	SetUnattendedPIN       func(string)
	SetShowUnattendedPIN   func(bool)
	WakeDevice             func(deviceID string)
	UpdateRemoteDevice     func(deviceID string)
	UpdateAllRemoteDevices func()
	ToggleFavoriteDevice   func(deviceID string)
	CopyDeviceCode         func(code string)
	RequestDeleteDevice    func(deviceID string)
	CancelDeleteDevice     func()
	ConfirmDeleteDevice    func(deviceID string)
	StartEditInspector     func(deviceID string)
	CancelEditInspector    func()
	SetInspectorName       func(string)
	SetInspectorGroup      func(string)
	SetInspectorMAC        func(string)
	SetInspectorMACMode    func(int)
	SetInspectorPolicy     func(string)
	SetInspectorCodec      func(string)
	SetWakeRelay           func(deviceID, relayID string)
	SaveInspector          func(deviceID string)

	// Remote Code (D03)
	CopyFixedCode        func()
	CopyTempCode         func()
	RotateTempCode       func()
	SetSharePermission   func(key string, on bool)
	SetDialMode          func(int)
	SetDialSessionKind   func(int)
	SetDialPermission    func(int)
	SetDialCode          func(string)
	SetDialPIN           func(string)
	SetShowDialPIN       func(bool)
	ConnectRemoteCode    func()
	OpenSecuritySettings func()

	// Settings / Host / Updater
	Settings    SettingsActions
	Host        HostActions
	HostHealth  HostHealthActions
	Update      UpdateActions
	MacInstall  MacInstallActions
	PortForward PortForwardActions
	LANShare    LANShareActions
}

func (a Actions) Translate(key string) string {
	if a.Tr != nil {
		return a.Tr(key)
	}
	return key
}

func (a Actions) Safe() Actions {
	out := a
	out.fillGlobalDefaults()
	out.fillAuthDefaults()
	out.fillDeviceDefaults()
	out.fillRemoteDefaults()
	out.Settings = out.Settings.safe()
	out.Host = out.Host.safe()
	out.HostHealth = out.HostHealth.safe()
	out.Update = out.Update.safe()
	out.MacInstall = out.MacInstall.safe()
	out.PortForward = out.PortForward.Safe()
	out.LANShare = out.LANShare.Safe()
	return out
}

func (a *Actions) fillGlobalDefaults() {
	if a.Tr == nil {
		a.Tr = func(s string) string { return s }
	}
	if a.SelectTab == nil {
		a.SelectTab = func(TopTab) {}
	}
	if a.SetDevicesViewMode == nil {
		a.SetDevicesViewMode = func(DevicesViewMode) {}
	}
	if a.SelectThemePreset == nil {
		a.SelectThemePreset = func(string) {}
	}
	if a.SetAppearanceMode == nil {
		a.SetAppearanceMode = func(int) {}
	}
	if a.SetLanguageIdx == nil {
		a.SetLanguageIdx = func(int) {}
	}
	if a.SignOut == nil {
		a.SignOut = func() {}
	}
	if a.ConfirmCloseBehavior == nil {
		a.ConfirmCloseBehavior = func(bool) {}
	}
	if a.DismissClosePrompt == nil {
		a.DismissClosePrompt = func() {}
	}
	if a.FocusSessions == nil {
		a.FocusSessions = func() {}
	}
	if a.OpenOnboarding == nil {
		a.OpenOnboarding = func() {}
	}
	if a.DismissOnboarding == nil {
		a.DismissOnboarding = func() {}
	}
	if a.OpenAddExternal == nil {
		a.OpenAddExternal = func() {}
	}
	if a.CloseAddExternal == nil {
		a.CloseAddExternal = func() {}
	}
	if a.SetAddExternalCode == nil {
		a.SetAddExternalCode = func(string) {}
	}
	if a.SetAddExternalAlias == nil {
		a.SetAddExternalAlias = func(string) {}
	}
	if a.SetAddExternalPIN == nil {
		a.SetAddExternalPIN = func(string) {}
	}
	if a.SetAddExternalShowPIN == nil {
		a.SetAddExternalShowPIN = func(bool) {}
	}
	if a.SubmitAddExternal == nil {
		a.SubmitAddExternal = func() {}
	}
	if a.RequestPostGuestAdd == nil {
		a.RequestPostGuestAdd = func() {}
	}
	if a.DismissPostGuestPrompt == nil {
		a.DismissPostGuestPrompt = func() {}
	}
}

func (a *Actions) fillAuthDefaults() {
	if a.SetAuthMode == nil {
		a.SetAuthMode = func(AuthTab) {}
	}
	if a.SetAuthEmail == nil {
		a.SetAuthEmail = func(string) {}
	}
	if a.SetAuthPassword == nil {
		a.SetAuthPassword = func(string) {}
	}
	if a.SetAuthConfirmPassword == nil {
		a.SetAuthConfirmPassword = func(string) {}
	}
	if a.SetAuthShowPassword == nil {
		a.SetAuthShowPassword = func(bool) {}
	}
	if a.SubmitAuth == nil {
		a.SubmitAuth = func() {}
	}
	if a.OpenPasswordReset == nil {
		a.OpenPasswordReset = func() {}
	}
	if a.ClosePasswordReset == nil {
		a.ClosePasswordReset = func() {}
	}
	if a.SetResetCode == nil {
		a.SetResetCode = func(string) {}
	}
	if a.SetResetNewPassword == nil {
		a.SetResetNewPassword = func(string) {}
	}
	if a.SetResetConfirmPassword == nil {
		a.SetResetConfirmPassword = func(string) {}
	}
	if a.SendPasswordResetCode == nil {
		a.SendPasswordResetCode = func() {}
	}
	if a.SubmitPasswordReset == nil {
		a.SubmitPasswordReset = func() {}
	}
	if a.RefreshQRAuth == nil {
		a.RefreshQRAuth = func() {}
	}
	if a.CopyQRURL == nil {
		a.CopyQRURL = func() {}
	}
	if a.OpenMacPermissions == nil {
		a.OpenMacPermissions = func() {}
	}
	if a.PromptBiometricUnlock == nil {
		a.PromptBiometricUnlock = func() {}
	}
	if a.FallbackBiometricPassword == nil {
		a.FallbackBiometricPassword = func() {}
	}
}

func (a *Actions) fillDeviceDefaults() {
	if a.SelectDevice == nil {
		a.SelectDevice = func(string) {}
	}
	if a.ConnectDevice == nil {
		a.ConnectDevice = func(string) {}
	}
	if a.SetSessionKind == nil {
		a.SetSessionKind = func(int) {}
	}
	if a.SetForceTURN == nil {
		a.SetForceTURN = func(bool) {}
	}
	if a.RefreshDevices == nil {
		a.RefreshDevices = func() {}
	}
	if a.SetDeviceQuery == nil {
		a.SetDeviceQuery = func(string) {}
	}
	if a.SetStatusFilter == nil {
		a.SetStatusFilter = func(int) {}
	}
	if a.ToggleSortByName == nil {
		a.ToggleSortByName = func() {}
	}
	if a.SetUnattendedMode == nil {
		a.SetUnattendedMode = func(bool) {}
	}
	if a.SetUnattendedPIN == nil {
		a.SetUnattendedPIN = func(string) {}
	}
	if a.SetShowUnattendedPIN == nil {
		a.SetShowUnattendedPIN = func(bool) {}
	}
	if a.WakeDevice == nil {
		a.WakeDevice = func(string) {}
	}
	if a.UpdateRemoteDevice == nil {
		a.UpdateRemoteDevice = func(string) {}
	}
	if a.UpdateAllRemoteDevices == nil {
		a.UpdateAllRemoteDevices = func() {}
	}
	if a.ToggleFavoriteDevice == nil {
		a.ToggleFavoriteDevice = func(string) {}
	}
	if a.CopyDeviceCode == nil {
		a.CopyDeviceCode = func(string) {}
	}
	if a.RequestDeleteDevice == nil {
		a.RequestDeleteDevice = func(string) {}
	}
	if a.CancelDeleteDevice == nil {
		a.CancelDeleteDevice = func() {}
	}
	if a.ConfirmDeleteDevice == nil {
		a.ConfirmDeleteDevice = func(string) {}
	}
	if a.StartEditInspector == nil {
		a.StartEditInspector = func(string) {}
	}
	if a.CancelEditInspector == nil {
		a.CancelEditInspector = func() {}
	}
	if a.SetInspectorName == nil {
		a.SetInspectorName = func(string) {}
	}
	if a.SetInspectorGroup == nil {
		a.SetInspectorGroup = func(string) {}
	}
	if a.SetInspectorMAC == nil {
		a.SetInspectorMAC = func(string) {}
	}
	if a.SetInspectorMACMode == nil {
		a.SetInspectorMACMode = func(int) {}
	}
	if a.SetInspectorPolicy == nil {
		a.SetInspectorPolicy = func(string) {}
	}
	if a.SetInspectorCodec == nil {
		a.SetInspectorCodec = func(string) {}
	}
	if a.SetWakeRelay == nil {
		a.SetWakeRelay = func(string, string) {}
	}
	if a.SaveInspector == nil {
		a.SaveInspector = func(string) {}
	}
}

func (a *Actions) fillRemoteDefaults() {
	if a.CopyFixedCode == nil {
		a.CopyFixedCode = func() {}
	}
	if a.CopyTempCode == nil {
		a.CopyTempCode = func() {}
	}
	if a.RotateTempCode == nil {
		a.RotateTempCode = func() {}
	}
	if a.SetSharePermission == nil {
		a.SetSharePermission = func(string, bool) {}
	}
	if a.SetDialMode == nil {
		a.SetDialMode = func(int) {}
	}
	if a.SetDialSessionKind == nil {
		a.SetDialSessionKind = func(int) {}
	}
	if a.SetDialPermission == nil {
		a.SetDialPermission = func(int) {}
	}
	if a.SetDialCode == nil {
		a.SetDialCode = func(string) {}
	}
	if a.SetDialPIN == nil {
		a.SetDialPIN = func(string) {}
	}
	if a.SetShowDialPIN == nil {
		a.SetShowDialPIN = func(bool) {}
	}
	if a.ConnectRemoteCode == nil {
		a.ConnectRemoteCode = func() {}
	}
	if a.OpenSecuritySettings == nil {
		a.OpenSecuritySettings = func() {}
	}
}

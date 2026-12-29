package main

import (
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	uin4 "syngnat.top/deskpeer/cmd/deskpeer/ui_n4"
	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/guestcode"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func (a *app) isN4Active() bool {
	return ResolveThemePreset(a.accountPrefs.ThemePreset).ID == PresetIDN4
}

func (a *app) selectThemePreset(presetID string) {
	target := ResolveThemePreset(presetID)
	next := a.accountPrefs
	if ResolveThemePreset(next.ThemePreset).ID == target.ID {
		return
	}
	next.ThemePreset = target.ID
	if target.DefaultAppearance != "" {
		next.ColorMode = target.DefaultAppearance
	}
	// An explicit choice from Settings ends the launch-time env preview.
	a.presetOverrideActive = false
	a.saveAccountPreferencesToServer(next)
}

func (a *app) resolveDarkMode(c *ui.Context) bool {
	dark := false
	if c != nil {
		if base := c.Theme(); base != nil {
			dark = base.Dark
		}
	}
	switch a.appearance {
	case appearanceLight:
		dark = false
	case appearanceDark:
		dark = true
	}
	return dark
}

func mapLegacyNavToTopTab(nav int) uibridge.TopTab {
	switch nav {
	case navQuickConnect, navLocalHost:
		return uibridge.TabRemoteCode
	case navSettings:
		return uibridge.TabSettings
	default:
		return uibridge.TabPrimary
	}
}

func mapBadgeTone(t badgeTone) uibridge.ToastTone {
	switch t {
	case badgeSuccess:
		return uibridge.ToastSuccess
	case badgeAccent:
		return uibridge.ToastWarning
	case badgeDanger:
		return uibridge.ToastDanger
	default:
		return uibridge.ToastNeutral
	}
}

func (a *app) buildN4BridgeState(c *ui.Context) uibridge.AppState {
	locale := appLocale()
	activePreset := ResolveThemePreset(a.accountPrefs.ThemePreset)
	registered := RegisteredThemePresets()
	presetOpts := make([]uibridge.PresetOption, 0, len(registered))
	for _, p := range registered {
		presetOpts = append(presetOpts, uibridge.PresetOption{
			ID:          p.ID,
			Name:        p.DisplayName(locale),
			Description: p.DisplayDescription(locale),
			Active:      p.ID == activePreset.ID,
		})
	}

	filtered := a.filteredN4Devices()
	summaries := make([]uibridge.DeviceSummary, 0, len(filtered))
	for _, d := range filtered {
		lastSeen := tr("Offline")
		if d.Online {
			lastSeen = tr("Online")
		}
		var preview *ui.Bitmap
		if pv, ok := a.devicePreview(d.ID); ok {
			preview = pv.Bitmap
		}
		macCands := make([]uibridge.DeviceMACCandidate, 0, len(d.MACCandidates))
		for _, mc := range d.MACCandidates {
			macCands = append(macCands, uibridge.DeviceMACCandidate{
				MAC:       mc.MAC,
				Interface: mc.Interface,
				IPv4:      mc.IPv4,
				Wired:     mc.Wired,
				Primary:   mc.Primary,
			})
		}
		var upPhase, upTarget, upErr string
		var upProgress int
		if d.UpdateStatus != nil {
			upPhase = d.UpdateStatus.Phase
			upProgress = d.UpdateStatus.Progress
			upTarget = d.UpdateStatus.TargetVersion
			upErr = d.UpdateStatus.Error
		}
		summaries = append(summaries, uibridge.DeviceSummary{
			ID:                  d.ID,
			Name:                d.Name,
			Platform:            d.Platform,
			DeviceCode:          formatRemoteCode(d.DeviceCode),
			Fingerprint:         d.Fingerprint(),
			Online:              d.Online,
			Controllable:        isRemoteControllableDevice(d),
			IsLocal:             a.isLocalDevice(d),
			IsWoLRelay:          isWoLRelayDevice(d),
			Selected:            d.ID == a.selected,
			Favorite:            d.Favorite,
			Group:               d.GroupName,
			AuthPolicy:          d.AuthPolicy,
			WakeMAC:             d.MACAddress,
			MACCandidates:       macCands,
			LastIP:              d.LastIP,
			PreferredCodec:      d.PreferredCodec,
			LastSeenLabel:       lastSeen,
			Preview:             preview,
			ActiveSessionCount:  a.sessionCountForDevice(d.ID),
			ActivePortForwards:  a.portForwardManagerIfCreated().activeRuleCountForDevice(d.ID),
			AppVersion:          d.AppVersion,
			RemoteUpdateCapable: d.RemoteUpdateCapable,
			Outdated:            a.isRemoteHostOutdated(d),
			UpdatePhase:         upPhase,
			UpdateProgress:      upProgress,
			UpdateTargetVersion: upTarget,
			UpdateError:         upErr,
			UpdateBusy:          a.isRemoteDeviceUpdateBusy(d.ID),
			IsExternal:          d.IsExternal(),
			GrantMode:           d.GrantMode,
			GrantID:             d.GrantID,
		})
	}

	allRemote, _ := splitRemoteAndLocal(a.visibleDevices(), a.isLocalDevice)
	totalCnt := 0
	onlineCnt := 0
	for _, d := range allRemote {
		if isWoLRelayDevice(d) {
			continue
		}
		totalCnt++
		if d.Online {
			onlineCnt++
		}
	}

	devMode := uibridge.DevicesViewCarousel
	if a.fleetListView {
		devMode = uibridge.DevicesViewList
	}

	transportLbl := tr("P2P Direct")
	if a.transportMode == 1 {
		transportLbl = tr("TURN Manual")
	}

	var wolGatewayOpts []uibridge.WoLGatewayOption
	for _, gw := range a.wolGatewayDevices() {
		wolGatewayOpts = append(wolGatewayOpts, uibridge.WoLGatewayOption{
			ID:     gw.ID,
			Name:   gw.Name,
			Online: gw.Online,
		})
	}

	return uibridge.AppState{
		Locale:         locale,
		Version:        currentVersion(),
		Dark:           a.resolveDarkMode(c),
		HighContrast:   c.Preferences().HighContrast,
		ReduceMotion:   c.Preferences().ReduceMotion,
		ActivePresetID: activePreset.ID,
		Presets:        presetOpts,
		AppearanceMode: a.appearance,
		LanguageIdx:    a.languageIdx,

		SignedIn:  a.user.ID != "",
		UserID:    a.user.ID,
		UserEmail: a.user.Email,
		Auth:      a.buildN4AuthState(),
		BiometricLock: uibridge.BiometricLockState{
			Locked:    a.biometricLocked,
			Busy:      a.biometricBusy,
			Email:     a.biometricLockedEmail,
			HasFace:   a.biometricStatus.HasFace,
			ErrorText: a.biometricUnlockErr,
		},

		ActiveTab:   mapLegacyNavToTopTab(a.activeNav),
		DevicesMode: devMode,

		Signal: uibridge.SignalTelemetry{
			ServerLabel:    signalingDisplayHost(a.apiClient().BaseURL()),
			Online:         a.signalOnline,
			RTTMs:          a.signalRTTMs,
			TransportLabel: transportLbl,
			ForceTURN:      a.transportMode == 1,
		},
		Devices:           summaries,
		RemoteUpdateFleet: a.remoteUpdateFleetSummary(),
		TotalDeviceCount:  totalCnt,
		OnlineDeviceCount: onlineCnt,
		SelectedDeviceID:  a.selected,
		DeviceQuery:       a.deviceQuery,
		StatusFilter:      a.fleetStatusFilter,
		Connect: uibridge.DeviceConnectState{
			SessionKind:         a.connectSessionKind,
			UnattendedMode:      a.unattendedConnect,
			UnattendedPIN:       a.unattendedPassword,
			ShowPIN:             a.showUnattendedPassword,
			AuthError:           a.sessionAuthErr,
			SortByName:          a.deviceSortByName,
			ConfirmDeleteID:     a.confirmDeleteDeviceID,
			InspectorEditing:    a.fleetInspectorEditing != "" && a.fleetInspectorEditing == a.selected,
			InspectorSaving:     a.fleetInspectorSaving,
			InspectorName:       a.fleetInspectorName,
			InspectorGroup:      a.fleetInspectorGroup,
			InspectorMAC:        a.fleetInspectorMAC,
			InspectorMACMode:    a.fleetInspectorMACMode,
			InspectorPolicy:     a.fleetInspectorPolicy,
			InspectorCodec:      a.fleetInspectorCodec,
			WoLGateways:         wolGatewayOpts,
			SelectedWakeRelayID: a.preferredWakeRelayFor(a.selected),
		},

		LocalShare: a.buildN4LocalShareState(),
		RemoteDial: uibridge.RemoteDialState{
			Mode:             a.quickConnectMode,
			SessionKind:      a.quickConnectSessionKind,
			PermissionPreset: a.quickPermissionMode,
			CodeInput:        a.guestCodeInput,
			PINInput:         a.guestUnattendedPIN,
			ShowPIN:          a.showGuestUnattendedPIN,
			Busy:             a.busy,
			ErrorText:        a.err,
		},
		Settings:       a.buildN4SettingsState(),
		Host:           a.buildN4HostState(),
		HostHealth:     a.buildN4HostHealthState(),
		Update:         a.buildN4UpdateState(),
		MacInstall:     a.buildN4MacInstallState(),
		OnboardingOpen: a.onboardingOpen,
		AddExternal: uibridge.AddExternalModalState{
			Open:      a.addExternalModalOpen,
			Code:      a.addExternalCode,
			Alias:     a.addExternalAlias,
			PIN:       a.addExternalPIN,
			ShowPIN:   a.addExternalShowPIN,
			Busy:      a.addExternalBusy,
			ErrorText: a.addExternalErr,
		},
		PostGuestPrompt:     a.buildPostGuestPromptState(),
		ClosePromptOpen:     a.closePromptOpen,
		ActiveSessionsCount: a.totalSessionCount(),
		PortForward:         a.buildBridgePortForwardState(),
		LANShare:            a.buildBridgeLANShareState(),

		Busy:       a.busy,
		StatusText: a.status,
		ErrorText:  a.err,
		ToastText:  a.toastText,
		ToastTone:  mapBadgeTone(a.toastTone),
	}
}

func (a *app) filteredN4Devices() []client.Device {
	vis, _ := splitRemoteAndLocal(a.visibleDevices(), a.isLocalDevice)
	out := make([]client.Device, 0, len(vis))
	for _, d := range vis {
		switch a.fleetStatusFilter {
		case 1:
			if !d.Online {
				continue
			}
		case 2:
			if !d.Favorite {
				continue
			}
		}
		out = append(out, d)
	}
	return out
}

func (a *app) buildN4AuthState() uibridge.AuthState {
	var matrix [][]bool
	qrURL := ""
	if strings.TrimSpace(a.qrAuthStart.QRID) != "" {
		qrURL = "deskpeer://qr-approve?id=" + strings.TrimSpace(a.qrAuthStart.QRID)
		qm := encodeQRMatrix(qrURL)
		if qm.Size > 0 {
			matrix = make([][]bool, qm.Size)
			for r := 0; r < qm.Size; r++ {
				row := make([]bool, qm.Size)
				for col := 0; col < qm.Size; col++ {
					row[col] = qm.At(r, col)
				}
				matrix[r] = row
			}
		}
	}
	expireLbl := ""
	if ts, err := time.Parse(time.RFC3339, strings.TrimSpace(a.qrAuthStart.ExpiresAt)); err == nil {
		if rem := time.Until(ts); rem > 0 {
			expireLbl = fmt.Sprintf("%02d:%02d", int(rem.Minutes()), int(rem.Seconds())%60)
		}
	}
	return uibridge.AuthState{
		Mode:                 uibridge.AuthTab(a.authMode),
		Email:                a.email,
		Password:             a.password,
		ConfirmPassword:         a.confirmPassword,
		RegisterCode:            a.authRegCode,
		RegisterCodeSending:     a.authRegCodeSending,
		RegisterCodeCooldownSec: a.registerCodeCooldownRemaining(),
		RegisterCodeInfo:        a.authRegCodeInfo,
		RegisterCodeRequired:    !a.authRegCodeOptional,
		ShowPassword:            a.showPassword,
		Busy:                 a.busy,
		ErrorText:            a.err,
		NoticeText:           a.authNotice,
		ResetOpen:            a.authResetOpen,
		ResetCode:            a.authResetCode,
		ResetNewPassword:     a.authResetNewPassword,
		ResetConfirmPassword: a.authResetConfirm,
		ResetSendingCode:     a.authResetSending,
		ResetBusy:            a.authResetBusy,
		ResetCooldownSec:     a.passwordResetCooldownRemaining(),
		ResetError:           a.authResetErr,
		ResetInfo:            a.authResetInfo,
		QRURL:                qrURL,
		QRCode:               a.qrAuthStart.QRID,
		QRMatrix:             matrix,
		QRBusy:               a.qrAuthBusy,
		QRError:              a.qrAuthErr,
		QRExpireLabel:        expireLbl,
		ShowMacPermsBtn:      runtime.GOOS == "darwin",
	}
}

func (a *app) buildN4LocalShareState() uibridge.LocalShareSummary {
	now := time.Now()
	st := a.guestShare
	active := st.Code != "" && !st.Expired(now)
	remSec := int64(0)
	ttlSec := st.ExpiresAt - st.UpdatedAt
	if ttlSec <= 0 {
		ttlSec = 600
	}
	progress := 0.0
	if active {
		remSec = max(int64(0), st.ExpiresAt-now.Unix())
		progress = float64(remSec) / float64(ttlSec)
	}
	policy := guestcode.DefaultSharePolicy()
	if a.guestPolicyLoaded {
		policy = a.guestPolicy
	}
	fixed := a.localFixedDeviceCode()
	if fixed == "" {
		fixed = st.DeviceCode
	}
	return uibridge.LocalShareSummary{
		HostName:          localHostName(),
		FixedDeviceCode:   formatRemoteCode(fixed),
		TempGuestCode:     formatRemoteCode(st.Code),
		TempCodeActive:    active,
		TempRemainingStr:  fmt.Sprintf("%02d:%02d", remSec/60, remSec%60),
		TempProgress:      progress,
		TTLMinutes:        max(1, int((ttlSec+30)/60)),
		UnattendedEnabled: a.localUnattendedEnabled,
		AllowExternal:     a.localUnattendedAllowExternal,
		Fingerprint:       a.localFingerprintShort(),
		AllowInput:        policy.DefaultPermissions.Mouse || policy.DefaultPermissions.Keyboard,
		AllowAudio:        policy.DefaultPermissions.AudioSystem,
		AllowClipboard:    policy.DefaultPermissions.Clipboard,
		AllowFiles:        policy.DefaultPermissions.Files,
		LockOnJoin:        policy.LockOnJoin,
		FixedCopied:       a.fixedCodeCopied != "" && a.fixedCodeCopied == fixed,
		TempCopied:        a.guestCodeCopied != "" && a.guestCodeCopied == st.Code,
	}
}

func (a *app) localFingerprintShort() string {
	if a.identity != nil {
		if pub, err := a.identity.PublicBundle(); err == nil && pub != "" {
			return client.FormatPublicKeyFingerprint(pub)
		}
	}
	return "UNVERIFIED"
}

func (a *app) buildN4BridgeActions() uibridge.Actions {
	return uibridge.Actions{
		Tr: tr,
		SelectTab: func(tab uibridge.TopTab) {
			switch tab {
			case uibridge.TabRemoteCode:
				a.selectNav(navQuickConnect)
			case uibridge.TabSettings:
				a.selectNav(navSettings)
			default:
				if a.user.ID != "" && a.fleetListView {
					a.selectNav(navFleet)
				} else {
					a.selectNav(navWorkspace)
				}
			}
		},
		SetDevicesViewMode: func(mode uibridge.DevicesViewMode) {
			a.fleetListView = mode == uibridge.DevicesViewList
			if a.fleetListView {
				a.activeNav = navFleet
			} else {
				a.activeNav = navWorkspace
			}
		},
		SelectThemePreset: a.selectThemePreset,
		SetAppearanceMode: func(mode int) {
			a.setAppearance(mode)
			next := a.accountPrefs
			next.ColorMode = appearanceModeToString(a.appearance)
			a.saveAccountPreferencesToServer(next)
		},
		SetLanguageIdx: func(idx int) {
			a.languageIdx = idx
			langStr := languageIdxToString(idx)
			setLanguageByIndex(idx)
			a.persistSettingsChange(func(next *client.AccountPreferences) {
				next.Language = langStr
				a.localPrefs.Language = langStr
			})
		},
		SignOut:               a.signOut,
		ConfirmCloseBehavior:  a.confirmFirstCloseBehavior,
		FocusSessions:         a.focusSessionWindow,
		DismissClosePrompt:    func() { a.closePromptOpen = false },
		OpenOnboarding:        a.openOnboardingGuide,
		DismissOnboarding:     a.dismissOnboardingGuide,
		OpenAddExternal:       a.openAddExternalModal,
		CloseAddExternal:      a.closeAddExternalModal,
		SetAddExternalCode:    func(v string) { a.addExternalCode = v; a.addExternalErr = "" },
		SetAddExternalAlias:   func(v string) { a.addExternalAlias = v },
		SetAddExternalPIN:     func(v string) { a.addExternalPIN = v; a.addExternalErr = "" },
		SetAddExternalShowPIN: func(v bool) { a.addExternalShowPIN = v },
		SubmitAddExternal:     a.submitAddExternalDevice,
		RequestPostGuestAdd: func() {
			if a.postGuestPrompt != nil {
				a.requestAddExternalGrant(a.postGuestPrompt.TargetID, a.postGuestPrompt.TargetName, a.postGuestPrompt.GuestToken, nil)
			}
		},
		DismissPostGuestPrompt: a.dismissPostGuestPrompt,

		// Auth (D06)
		SetAuthMode: func(mode uibridge.AuthTab) {
			a.authMode = int(mode)
			a.authResetOpen = false
			a.authResetErr = ""
			a.authResetInfo = ""
			a.err = ""
			a.authNotice = ""
			a.qrAuthErr = ""
			if a.authMode != authModeQR {
				a.cancelQRPolling()
			} else if a.qrAuthStart.QRID == "" && !a.qrAuthBusy {
				a.startQRAuthFlow()
			}
			if a.authMode == authModeRegister {
				a.refreshAuthCapabilitiesAsync()
			}
		},
		SetAuthEmail:            func(v string) { a.email = v; a.authResetErr = "" },
		SetAuthPassword:         func(v string) { a.password = v },
		SetAuthConfirmPassword:  func(v string) { a.confirmPassword = v },
		SetRegisterCode:         func(v string) { a.authRegCode = normalizeDigitsOnly(v, 6); a.err = "" },
		SendRegistrationCode:    a.sendRegistrationCode,
		SetAuthShowPassword:     func(v bool) { a.showPassword = v },
		SubmitAuth:              a.submitAuth,
		OpenPasswordReset:       a.openPasswordReset,
		ClosePasswordReset:      a.closePasswordReset,
		SetResetCode:            func(v string) { a.authResetCode = normalizeDigitsOnly(v, 6); a.authResetErr = "" },
		SetResetNewPassword:     func(v string) { a.authResetNewPassword = v; a.authResetErr = "" },
		SetResetConfirmPassword: func(v string) { a.authResetConfirm = v; a.authResetErr = "" },
		SendPasswordResetCode:   a.sendPasswordResetCode,
		SubmitPasswordReset:     a.submitPasswordReset,
		RefreshQRAuth:           a.startQRAuthFlow,
		CopyQRURL: func() {
			if a.qrAuthStart.QRID != "" {
				_ = clipboard.New().Write(clipboard.KindText, []byte("deskpeer://qr-approve?id="+a.qrAuthStart.QRID))
				a.showToast(tr("QR login link copied"), badgeSuccess)
			}
		},
		OpenMacPermissions: func() {
			a.showMacPermissions = true
			a.selectNav(navSettings)
		},
		PromptBiometricUnlock:     a.promptBiometricUnlock,
		FallbackBiometricPassword: a.unlockBiometricWithPasswordFallback,

		// Devices (D01 / D02 / D11)
		SelectDevice: func(id string) {
			if a.selected != id {
				a.selected = id
				a.fleetInspectorEditing = ""
				for _, d := range a.devices {
					if d.ID == id {
						a.fleetInspectorSyncedID = ""
						a.syncFleetInspectorFields(d)
						break
					}
				}
			}
		},
		ConnectDevice: func(id string) {
			a.selected = id
			a.connectMode = 0
			a.unattendedConnect = false
			a.pinPopoverOpen = false
			a.unattendedPassword = ""
			a.startSession()
		},
		SetSessionKind: func(kind int) {
			if kind < 0 || kind > 3 {
				kind = 0
			}
			a.connectSessionKind = kind
		},
		SetForceTURN: func(force bool) {
			a.setUserTransportMode(force)
		},
		RefreshDevices:  a.refreshDevices,
		SetDeviceQuery:  func(q string) { a.deviceQuery = q },
		SetStatusFilter: func(f int) { a.fleetStatusFilter = f },
		ToggleSortByName: func() {
			a.deviceSortByName = !a.deviceSortByName
		},
		SetUnattendedMode:    func(v bool) { a.unattendedConnect = v },
		SetUnattendedPIN:     func(v string) { a.unattendedPassword = v },
		SetShowUnattendedPIN: func(v bool) { a.showUnattendedPassword = v },
		WakeDevice: func(id string) {
			for _, d := range a.devices {
				if d.ID == id {
					a.wakeSingleDevice(d)
					return
				}
			}
		},
		UpdateRemoteDevice:     a.triggerSingleRemoteUpdate,
		UpdateAllRemoteDevices: a.triggerAllRemoteUpdates,
		ToggleFavoriteDevice: func(id string) {
			for _, d := range a.devices {
				if d.ID == id {
					a.toggleDeviceFavorite(d)
					return
				}
			}
		},
		CopyDeviceCode: a.copyFixedDeviceCode,
		RequestDeleteDevice: func(id string) {
			a.confirmDeleteDeviceID = id
		},
		CancelDeleteDevice: func() {
			a.confirmDeleteDeviceID = ""
		},
		ConfirmDeleteDevice: func(id string) {
			a.confirmDeleteDeviceID = ""
			a.deleteDevice(id)
		},
		StartEditInspector: func(id string) {
			for _, d := range a.devices {
				if d.ID == id {
					a.fleetInspectorEditing = id
					a.fleetInspectorSyncedID = ""
					a.syncFleetInspectorFields(d)
					return
				}
			}
		},
		CancelEditInspector: func() { a.fleetInspectorEditing = "" },
		SetInspectorName:    func(v string) { a.fleetInspectorName = v },
		SetInspectorGroup:   func(v string) { a.fleetInspectorGroup = v },
		SetInspectorMAC:     func(v string) { a.fleetInspectorMAC = v },
		SetInspectorMACMode: func(mode int) {
			for _, d := range a.devices {
				if d.ID == a.selected {
					a.setFleetInspectorMACMode(mode, d)
					return
				}
			}
			a.fleetInspectorMACMode = mode
		},
		SetInspectorPolicy: func(v string) { a.fleetInspectorPolicy = v },
		SetInspectorCodec:  func(v string) { a.fleetInspectorCodec = v },
		SetWakeRelay:       a.setPreferredWakeRelay,
		SaveInspector: func(id string) {
			if a.fleetInspectorEditing != "" && a.fleetInspectorEditing != id {
				return
			}
			a.saveDeviceMetadata(id)
		},

		// Remote Code (D03)
		CopyFixedCode: func() {
			if code := a.localFixedDeviceCode(); code != "" {
				a.copyFixedDeviceCode(code)
			} else if a.guestShare.DeviceCode != "" {
				a.copyFixedDeviceCode(a.guestShare.DeviceCode)
			}
		},
		CopyTempCode: func() {
			if a.guestShare.Code != "" {
				_ = clipboard.New().Write(clipboard.KindText, []byte(formatRemoteCode(a.guestShare.Code)))
				a.guestCodeCopied = a.guestShare.Code
				a.showToast(tr("Temporary share code copied"), badgeSuccess)
			}
		},
		RotateTempCode: func() {
			codePath := managedAgentGuestCodePath()
			_ = guestcode.RequestRotate(guestcode.RotateRequestPathFor(codePath))
			a.showToast(tr("Rotating temporary share code…"), badgeAccent)
		},
		SetSharePermission: a.setN4SharePermission,
		SetDialMode:        func(m int) { a.quickConnectMode = m },
		SetDialSessionKind: func(kind int) {
			if kind < 0 || kind > 3 {
				kind = 0
			}
			a.quickConnectSessionKind = kind
		},
		SetDialPermission: func(p int) { a.quickPermissionMode = p },
		SetDialCode: func(v string) {
			a.guestCodeInput = formatGuestCodeInput(v)
		},
		SetDialPIN:        func(v string) { a.guestUnattendedPIN = v },
		SetShowDialPIN:    func(v bool) { a.showGuestUnattendedPIN = v },
		ConnectRemoteCode: a.connectGuestCode,
		OpenSecuritySettings: func() {
			a.settingsCategory = settingsCatSecurity
			a.selectNav(navSettings)
		},

		Settings:   a.buildN4SettingsActions(),
		Host:       a.buildN4HostActions(),
		HostHealth: a.buildN4HostHealthActions(),
		Update:      a.buildN4UpdateActions(),
		MacInstall:  a.buildN4MacInstallActions(),
		PortForward: a.buildBridgePortForwardActions(),
		LANShare:    a.buildBridgeLANShareActions(),
	}
}

func (a *app) buildN4HostHealthState() uibridge.HostHealthState {
	h := a.currentLocalHostHealth()
	return uibridge.HostHealthState{
		Offline:              h.Offline,
		Degraded:             h.Degraded,
		Persistent:           h.Persistent,
		BannerVisible:        h.BannerVisible,
		GuideOpen:            h.GuideOpen,
		Busy:                 h.Busy,
		Reason:               string(h.Reason),
		Title:                h.Title,
		Summary:              h.Summary,
		Detail:               h.Detail,
		PrimaryActionLabel:   h.PrimaryActionLabel,
		SecondaryActionLabel: h.SecondaryActionLabel,
		ShowMacPerms:         h.ShowMacPerms,
		LogPath:              h.LogPath,
		Steps:                append([]string(nil), h.Steps...),
	}
}

func (a *app) buildN4HostHealthActions() uibridge.HostHealthActions {
	return uibridge.HostHealthActions{
		PrimaryAction:   a.repairLocalHostPrimary,
		SecondaryAction: a.repairLocalHostSecondary,
		OpenGuide:       a.openLocalHostGuide,
		CloseGuide:      a.closeLocalHostGuide,
		DismissBanner:   a.dismissLocalHostBanner,
		OpenLogFolder:   a.openLocalHostLogFolder,
		OpenMacPerms:    a.openMacPermissionsModal,
	}
}

func (a *app) setN4SharePermission(key string, on bool) {
	codePath := managedAgentGuestCodePath()
	policyPath := guestcode.PolicyPathFor(codePath)
	next := guestcode.DefaultSharePolicy()
	if a.guestPolicyLoaded {
		next = a.guestPolicy
	}
	switch key {
	case "input":
		next.DefaultPermissions.Mouse = on
		next.DefaultPermissions.Keyboard = on
	case "clipboard":
		next.DefaultPermissions.Clipboard = on
	case "audio":
		next.DefaultPermissions.AudioSystem = on
	case "files":
		next.DefaultPermissions.Files = on
	}
	a.guestPolicy = next
	a.guestPolicyLoaded = true
	if err := guestcode.SavePolicy(policyPath, next); err != nil {
		a.showToast(readableError(err), badgeDanger)
	}
}

func (a *app) renderN4View(c *ui.Context) {
	st := a.buildN4BridgeState(c)
	act := a.buildN4BridgeActions()
	tok := styles.Resolve(st.Dark, st.HighContrast)

	ui.Themed(c, styles.UITheme(tok, c.Preferences())).Fill().Background(tok.ColorCanvasBG).Children(func() {
		uin4.RenderMainWindow(c, st, act)
	})
}

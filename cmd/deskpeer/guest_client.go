package main

import "syngnat.top/deskpeer/internal/client"

const (
	navWorkspace    = 0
	navLocalHost    = 1
	navSettings     = 2
	navQuickConnect = 3
	navFleet        = 4
)

func (a *app) guestAPI() *client.Client {
	base := a.apiClient().BaseURL()
	if a.guestClient == nil || a.guestClient.BaseURL() != base {
		a.guestClient = client.New(base)
	}
	return a.guestClient
}

func (a *app) sessionClient() *client.Client {
	if a.guestMode && a.guestClient != nil {
		return a.guestClient
	}
	return a.apiClient()
}

func (a *app) clearGuestState() {
	a.guestConnectSeq++
	a.guestMode = false
	a.guestLocalID = ""
	a.guestTarget = client.Device{}
	a.guestSessionPIN = ""
	a.guestJoinAllowUnattended = false
	if a.guestClient != nil {
		a.guestClient.SetTokens("", "")
	}
}

func (a *app) selectNav(nav int) {
	a.cancelQRPolling()
	if nav != navQuickConnect && (a.session == nil || !a.session.guestMode) {
		a.clearGuestState()
	}
	a.activeNav = nav
	a.minimal.mainScroll.X = 0
	a.minimal.mainScroll.Y = 0
	if nav != navSettings {
		a.showMacPermissions = false
		a.recordingShortcutID = ""
		a.shortcutEditErr = ""
	}
	if nav == navSettings {
		a.refreshAutostartStatusAsync()
		a.loadAgentCLISettings()
		a.refreshHostShellOptions()
		if a.settingsCategory == settingsCatNetwork {
			a.probeUpdateSourcesAsync(false)
		} else if a.settingsCategory == settingsCatSecurity {
			a.detectAgentCLIsAsync(false)
		}
	}
	if nav == navLocalHost || nav == navSettings {
		a.loadMacPermissionReport()
	}
}

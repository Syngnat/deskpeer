//go:build windows

package main

import (
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/vdd"
	"syngnat.top/deskpeer/internal/winlock"
)

func (a *app) refreshWindowsVDDStatus() vdd.Status {
	status := vdd.QueryStatus()
	a.winVDDStatus = status
	return status
}

func (a *app) installWindowsVDD() {
	if a.winVDDBusy {
		return
	}
	a.winVDDBusy = true
	go func() {
		serviceExe, err := windowsServiceExecutable()
		if err == nil {
			err = winlock.InstallVDDElevated(serviceExe, "")
		}
		status := vdd.QueryStatus()
		a.update(func() {
			a.winVDDBusy = false
			a.winVDDStatus = status
			if err != nil {
				a.showToast(readableError(err), badgeDanger)
				return
			}
			if policy, loadErr := hostsession.LoadPolicy(hostsession.PolicyPath()); loadErr == nil {
				a.hostPrivacyCurtain = policy.PrivacyCurtain && privacyCurtainSupported()
			}
			a.showToast(tr("DeskPeer Virtual Display Driver installed (Win10 LTSC 2019 / 1809+ privacy blackout enabled)"), badgeSuccess)
		})
	}()
}

func (a *app) uninstallWindowsVDD() {
	if a.winVDDBusy {
		return
	}
	a.winVDDBusy = true
	go func() {
		serviceExe, err := windowsServiceExecutable()
		if err == nil {
			err = winlock.UninstallVDDElevated(serviceExe)
		}
		status := vdd.QueryStatus()
		a.update(func() {
			a.winVDDBusy = false
			a.winVDDStatus = status
			if !privacyCurtainSupported() && a.hostPrivacyCurtain {
				a.hostPrivacyCurtain = false
				if policy, loadErr := hostsession.LoadPolicy(hostsession.PolicyPath()); loadErr == nil && policy.PrivacyCurtain {
					policy.PrivacyCurtain = false
					_ = hostsession.SavePolicy(hostsession.PolicyPath(), policy)
				}
			}
			if err != nil {
				a.showToast(readableError(err), badgeDanger)
				return
			}
			a.showToast(tr("DeskPeer Virtual Display Driver removed"), badgeNeutral)
		})
	}()
}

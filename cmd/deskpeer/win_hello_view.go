package main

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/icons"
)

func (a *app) biometricLockWorkspace(c *ui.Context, p palette) {
	ui.Column(c).Fill().Background(p.WindowBG).AlignItems(ui.Center).Children(func() {
		ui.Column(c).WidthPercent(100).MaxWidth(440).Padding(48, 24, 24, 24).Gap(14).Children(func() {
			elevatedCard(c, p, 22, 24, 14, func() {
				ui.Row(c).WidthPercent(100).Gap(12).AlignItems(ui.Center).Children(func() {
					deskpeerMark(c, p, 38)
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						tText(c, "Unlock DeskPeer with Windows Hello").FontSize(16).FontWeight(700).TextColor(p.Text)
						if a.biometricLockedEmail != "" {
							ui.Text(c, a.biometricLockedEmail).FontSize(11.5).TextColor(p.TextMuted).SingleLine().TruncateMiddle()
						}
					})
				})

				if a.biometricUnlockErr != "" {
					errorBanner(c, p, "Verification required", a.biometricUnlockErr)
				} else {
					desc := "Verify with Windows Hello Face, Fingerprint, or PIN to access your devices."
					if a.biometricStatus.HasFace {
						desc = "Look at your laptop camera or use your Fingerprint / PIN to unlock DeskPeer."
					}
					tText(c, desc).FontSize(12).LineHeight(1.45).TextColor(p.TextMuted)
				}

				ctaLabel := "Verify with Windows Hello"
				if a.biometricBusy {
					ctaLabel = "Verifying…"
				}
				primaryButton(c, p, ctaLabel, shieldSVG, a.biometricBusy, a.promptBiometricUnlock).WidthPercent(100).Height(38)
				secondaryButton(c, p, "Sign in with password instead", icons.SVG(icons.Key), a.biometricBusy, a.unlockBiometricWithPasswordFallback).WidthPercent(100).Height(34)
			})
		})
	})
}

func (a *app) settingsWindowsHelloCard12T(c *ui.Context, p palette) {
	statusLabel, available := a.biometricStatusSummary()
	tone := badgeNeutral
	if a.localPrefs.BiometricUnlock && available {
		tone = badgeSuccess
	} else if available {
		tone = badgeAccent
	}
	elevatedCard(c, p, 14, 16, 10, func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
			tText(c, "Windows Hello Face Unlock").FontSize(13).FontWeight(700).TextColor(p.Text).Grow(1)
			pillBadge(c, p, tr(statusLabel), tone)
		})
		on := a.localPrefs.BiometricUnlock
		desc := "Use Windows Hello Face, Fingerprint, or PIN to unlock DeskPeer on startup and when reopening from the tray."
		if !available {
			desc = "Set up Windows Hello (Face, Fingerprint, or PIN) in Windows Settings to enable app unlock."
		}
		compactToggleRowDisabled(c, p, "Unlock DeskPeer with Windows Hello", desc, &on, a.biometricBusy, func(v bool) {
			a.setBiometricUnlockEnabled(v)
		})
		canLock := a.localPrefs.BiometricUnlock && a.user.ID != "" && !a.biometricLocked
		if canLock || !available {
			ui.Row(c).WidthPercent(100).Gap(8).Children(func() {
				if canLock {
					secondaryButton(c, p, "Lock now", lockSVG, a.biometricBusy, a.lockAppWithBiometric).Height(30)
				}
				if !available {
					secondaryButton(c, p, "Refresh status", refreshSVG, a.biometricBusy, a.refreshBiometricStatusAsync).Height(30)
				}
			})
		}
	})
}

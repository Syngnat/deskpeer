package main

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
)

func (a *app) minimalAssistPage(c *ui.Context, p palette) {
	digits := guestCodeDigits(a.guestCodeInput)
	scroll := ui.Scroll(c).Grow(1).WidthPercent(100).MinHeight(0).TrackScroll(&a.minimal.mainScroll)
	scroll.Children(func() {
		ui.Row(c).WidthPercent(100).Justify(ui.Center).Padding(2, 30, 30, 30).Children(func() {
			ui.Column(c).WidthPercent(100).MaxWidth(760).Gap(16).Children(func() {
				minimalCard(c, p, 28, 30, 16, func() {
					ui.Row(c).WidthPercent(100).Gap(14).AlignItems(ui.Center).Children(func() {
						well := ui.Column(c).Width(44).Height(44).Radius(12).Background(p.AccentSoft).Center().Shrink(0)
						well.Children(func() {
							ui.Icon(c, icons.SVG(icons.Link)).Size(21, 21).TextColor(p.AccentOnSurface)
						})
						ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
							ui.Text(c, tr("Start assisting")).FontSize(21).FontWeight(700).TextColor(p.Text)
							ui.Text(c, tr("Enter the 9-digit code shown on the other device.")).FontSize(12).TextColor(p.TextMuted)
						})
						minimalPillButton(c, p, tr("LAN Quick Share"), icons.SVG(icons.QrCode), a.isLANShareRunning(), false, a.openLANShareModal)
					})

					textInputField(c, p, &a.guestCodeInput, textInputOptions{
						Label:       "Remote code",
						Placeholder: "123 456 789",
						Icon:        icons.SVG(icons.Link),
						Height:      50,
						MaxLength:   11,
						Format:      formatGuestCodeInputWithCaret,
						Selection:   &a.guestCodeSelection,
						Autofill:    ui.AutofillOneTimeCode,
						HasError:    a.err != "",
						OnSubmit:    a.connectGuestCode,
						OnChange: func() {
							if a.err != "" {
								a.err = ""
							}
						},
					})
					if a.err != "" {
						ui.Text(c, a.err).FontSize(12).TextColor(p.Danger)
					}

					ui.Column(c).WidthPercent(100).Gap(7).Children(func() {
						ui.Text(c, tr("Session type")).FontSize(12).FontWeight(600).TextColor(p.TextMuted)
						ui.Row(c).WidthPercent(100).Gap(6).Children(func() {
							minimalChoiceChip(c, p, "Remote desktop", a.quickConnectSessionKind == 0, func() {
								a.quickConnectSessionKind = 0
							})
							minimalChoiceChip(c, p, "AI Agent", a.quickConnectSessionKind == 1, func() {
								a.quickConnectSessionKind = 1
							})
							minimalChoiceChip(c, p, "Remote Shell", a.quickConnectSessionKind == 2, func() {
								a.quickConnectSessionKind = 2
							})
							minimalChoiceChip(c, p, "File transfer", a.quickConnectSessionKind == 3, func() {
								a.quickConnectSessionKind = 3
							})
						})
						if a.quickConnectSessionKind == 0 {
							ui.Column(c).WidthPercent(100).Gap(7).Children(func() {
								ui.Text(c, tr("Access level")).FontSize(12).FontWeight(600).TextColor(p.TextMuted)
								ui.Row(c).WidthPercent(100).Gap(6).Children(func() {
									minimalChoiceChip(c, p, "Full Control", a.quickPermissionMode == 0, func() {
										a.quickPermissionMode = 0
									})
									minimalChoiceChip(c, p, "View only", a.quickPermissionMode == 1, func() {
										a.quickPermissionMode = 1
									})
								})
							})
						}
					})

					label := "Connect"
					if a.busy {
						label = "Connecting…"
					}
					btn := minimalPillButton(c, p, label, icons.SVG(icons.ArrowRight), true, a.busy || len(digits) != 9, a.connectGuestCode)
					btn.WidthPercent(100).Height(44)

					a.minimalRecentDialList(c, p)
				})
				minimalSoftCard(c, p, 16, 18, 0, func() {
					ui.Row(c).WidthPercent(100).Gap(10).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, icons.SVG(icons.Shield)).Size(16, 16).TextColor(p.TextMuted)
						ui.Text(c, tr("Codes are single-use and expire automatically. The other person must approve the connection unless unattended access is enabled.")).
							FontSize(12).TextColor(p.TextMuted).Grow(1)
					})
				})
			})
		})
	})
}

func (a *app) minimalRecentDialList(c *ui.Context, p palette) {
	if len(a.localPrefs.RecentDialCodes) == 0 {
		return
	}
	minimalDivider(c, p)
	minimalSectionLabel(c, p, "Recent codes", -1)
	limit := len(a.localPrefs.RecentDialCodes)
	if limit > 4 {
		limit = 4
	}
	ui.Column(c).WidthPercent(100).Gap(2).Children(func() {
		for _, item := range a.localPrefs.RecentDialCodes[:limit] {
			code := strings.TrimSpace(item.Code)
			if code == "" {
				continue
			}
			row := ui.ButtonBase(c).
				Label(code).
				WidthPercent(100).
				Height(38).
				Padding(0, 10).
				Gap(10).
				Radius(8).
				AlignItems(ui.Center)
			if row.Hovered() {
				row.Background(p.FlatNavHoverBG)
			}
			row.Children(func() {
				ui.Icon(c, icons.SVG(icons.Clock)).Size(14, 14).TextColor(p.TextMuted)
				ui.Text(c, formatRemoteCode(code)).FontSize(12).FontWeight(600).TextColor(p.Text)
				if name := strings.TrimSpace(item.TargetName); name != "" {
					ui.Text(c, name).FontSize(12).TextColor(p.TextMuted).Grow(1).SingleLine().TruncateMiddle()
				} else {
					ui.Box(c).Grow(1)
				}
				ui.Icon(c, icons.SVG(icons.ChevronRight)).Size(12, 12).TextColor(p.TextMuted)
			})
			if row.Clicked() {
				a.guestCodeInput = code
				a.err = ""
			}
		}
	})
}

func (a *app) minimalHostPage(c *ui.Context, p palette) {
	dev, ok := a.localDevice()
	name := localHostName()
	if ok && strings.TrimSpace(dev.Name) != "" {
		name = dev.Name
	}
	fixed := a.localFixedDeviceCode()
	state := a.guestShare
	active := strings.TrimSpace(state.Code) != "" && !state.Expired(time.Now())
	statusLabel, statusBody, statusOK := localAgentStatus(a)

	scroll := ui.Scroll(c).Grow(1).WidthPercent(100).MinHeight(0).TrackScroll(&a.minimal.mainScroll)
	scroll.Children(func() {
		ui.Row(c).WidthPercent(100).Justify(ui.Center).Padding(2, 30, 30, 30).Children(func() {
			ui.Column(c).WidthPercent(100).MaxWidth(760).Gap(16).Children(func() {
				minimalCard(c, p, 24, 26, 12, func() {
					ui.Row(c).WidthPercent(100).Gap(14).AlignItems(ui.Center).Children(func() {
						well := ui.Column(c).Width(52).Height(52).Radius(14).Background(p.AccentSoft).Center().Shrink(0)
						well.Children(func() {
							platform := dev.Platform
							ui.Icon(c, deviceIcon(platform)).Size(25, 25).TextColor(p.AccentOnSurface)
						})
						ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
							ui.Text(c, name).FontSize(20).FontWeight(700).TextColor(p.Text).SingleLine().TruncateMiddle()
							ui.Text(c, tr("This PC")).FontSize(12).TextColor(p.TextMuted)
						})
						statusColor := p.TextMuted
						if statusOK {
							statusColor = p.Success
						}
						ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(4, 10).Radius(999).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
							ui.Box(c).Width(6).Height(6).Radius(3).Background(statusColor)
							ui.Text(c, tr(statusLabel)).FontSize(12).FontWeight(600).TextColor(p.Text)
						})
					})
					ui.Text(c, tr(statusBody)).FontSize(12).TextColor(p.TextMuted)
				})

				minimalCard(c, p, 22, 24, 12, func() {
					ui.Text(c, tr("Share this PC")).FontSize(16).FontWeight(700).TextColor(p.Text)
					a.minimalCodeWell(c, p, "Permanent device code", fixed, len(fixed) == 9, func() {
						a.copyFixedDeviceCode(fixed)
					})
					guestCode := strings.TrimSpace(state.Code)
					a.minimalCodeWell(c, p, "One-time guest code", guestCode, active, func() {
						a.minimalCopyText(guestCode, "Guest code copied")
					})
					ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
						minimalStatusDot(c, p, active, false)
						if active {
							ui.Text(c, tr("Waiting for a helper to connect.")).FontSize(12).TextColor(p.TextMuted)
						} else {
							ui.Text(c, tr("No active guest code. Enable sharing in security settings when needed.")).FontSize(12).TextColor(p.TextMuted)
						}
					})
				})

				minimalSoftCard(c, p, 16, 18, 10, func() {
					ui.Row(c).WidthPercent(100).Gap(10).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, icons.SVG(icons.Settings)).Size(16, 16).TextColor(p.TextMuted)
						ui.Text(c, tr("Permissions, unattended PIN and privacy controls live in Settings → Security & Host.")).
							FontSize(12).TextColor(p.TextMuted).Grow(1)
						minimalPillButton(c, p, "Open settings", icons.SVG(icons.ChevronRight), false, false, func() {
							a.settingsCategory = settingsCatSecurity
							a.selectNav(navSettings)
						})
					})
				})
			})
		})
	})
}

func (a *app) minimalCodeWell(c *ui.Context, p palette, label, code string, hasCode bool, onCopy func()) {
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(12).Padding(12, 14).Radius(10).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Text(c, tr(label)).FontSize(12).FontWeight(600).TextColor(p.TextMuted)
			display := "--- --- ---"
			if hasCode {
				display = formatRemoteCode(code)
			}
			ui.Text(c, display).FontSize(21).FontWeight(700).TextColor(p.Text).SingleLine()
		})
		minimalPillButton(c, p, "Copy", icons.SVG(icons.Copy), false, !hasCode, onCopy)
	})
}

func (a *app) minimalCopyText(raw, success string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return
	}
	if err := clipboard.New().Write(clipboard.KindText, []byte(raw)); err != nil {
		a.showToast(tr("Copy failed"), badgeDanger)
		return
	}
	a.showToast(tr(success), badgeSuccess)
}

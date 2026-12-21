package main

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

func (a *app) localHostHealthBanner(c *ui.Context, p palette) {
	h := a.currentLocalHostHealth()
	if !h.HasAlert() || !h.BannerVisible {
		return
	}
	ui.Column(c).Key("local-host-health-banner").WidthPercent(100).Shrink(0).Children(func() {
		ui.Row(c).
			WidthPercent(100).
			Padding(9, 16).
			Gap(10).
			AlignItems(ui.Center).
			Background(p.AccentSoft).
			Children(func() {
				ui.Box(c).Width(8).Height(8).Radius(4).Background(p.Warning).Shrink(0)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					tText(c, h.Title).FontSize(12).FontWeight(700).TextColor(p.Text).SingleLine().TruncateMiddle()
					tText(c, h.Summary).FontSize(11).TextColor(p.TextMuted).LineHeight(1.35)
				})
				ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
					if h.PrimaryActionLabel != "" {
						primaryLbl := h.PrimaryActionLabel
						if h.Busy {
							primaryLbl = "Working…"
						}
						primaryButton(c, p, primaryLbl, nil, h.Busy, a.repairLocalHostPrimary).Height(28)
					}
					secondaryButton(c, p, "Troubleshoot", nil, false, a.openLocalHostGuide).Height(28)
					if !h.Persistent {
						btn := ui.ButtonBase(c).
							Label(tr("Dismiss")).
							Tooltip(tr("Dismiss")).
							Width(26).
							Height(26).
							Radius(6).
							Center()
						if btn.Hovered() {
							btn.Background(p.SurfaceHover)
						}
						btn.Children(func() {
							ui.Text(c, "×").FontSize(14).FontWeight(600).TextColor(p.TextMuted)
						})
						if btn.Clicked() {
							a.dismissLocalHostBanner()
						}
					}
				})
			})
		ui.Box(c).WidthPercent(100).Height(1).Background(p.AccentBorder)
	})
}

func (a *app) renderLocalHostTelemetryPill(c *ui.Context, p palette) {
	if a.user.ID == "" {
		return
	}
	h := a.currentLocalHostHealth()
	dot := p.Success
	label := tr("Host online")
	fg := p.TextMuted
	if h.Offline {
		dot = p.Warning
		label = tr("Host offline · Fix")
		fg = p.Warning
	} else if h.Degraded {
		dot = p.Warning
		if h.Reason == hostHealthWinServiceNotInstalledDegraded {
			label = tr("Service inactive · Fix")
		} else {
			label = tr("Service stopped · Start")
		}
		fg = p.Warning
	}
	btn := ui.ButtonBase(c).
		Label(label).
		Tooltip(tr("Check local host service status")).
		Padding(2, 6).
		Radius(5).
		Shrink(0)
	if h.HasAlert() {
		if btn.Hovered() {
			btn.Background(p.SurfaceHover)
		}
		btn.Border(1, p.AccentBorder)
	}
	btn.Children(func() {
		ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Width(5).Height(5).Radius(3).Background(dot)
			ui.Text(c, label).FontSize(10).FontWeight(600).TextColor(fg)
		})
	})
	if btn.Clicked() && h.HasAlert() {
		a.openLocalHostGuide()
	}
	ui.Box(c).Width(1).Height(11).Background(p.Border)
}

func (a *app) hostHealthGuideModal(c *ui.Context, p palette) {
	if !a.hostHealthGuideOpen {
		return
	}
	h := a.currentLocalHostHealth()
	open := true
	modal := ui.DialogBase(c, &open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(10, 8, 14, 0.56))
		panel.
			Width(500).
			MaxWidthPercent(92).
			Padding(20).
			Gap(14).
			Background(p.CardBG).
			Border(1, p.Border).
			Radius(16).
			Shadow(0, 16, 40, 0, ui.RGBA(0, 0, 0, 0.42)).
			Children(func() {
				a.renderHostHealthGuideContent(c, p, h)
			})
	})
	modal.Label(tr("Troubleshoot"))
	if !open || modal.Dismissed() {
		a.closeLocalHostGuide()
	}
}

func (a *app) renderHostHealthGuideContent(c *ui.Context, p palette, h localHostHealth) {
	title := h.Title
	summary := h.Summary
	if !h.HasAlert() {
		title = "Background host service is online"
		summary = "This computer is connected to the signaling server and ready for incoming remote control."
	}
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
		dot := p.Success
		if h.HasAlert() {
			dot = p.Warning
		}
		ui.Box(c).Width(10).Height(10).Radius(5).Background(dot).Shrink(0)
		tText(c, title).FontSize(16).FontWeight(700).TextColor(p.Text).Grow(1)
	})
	tText(c, summary).FontSize(12).LineHeight(1.45).TextColor(p.Text)
	if h.Detail != "" && h.HasAlert() {
		ui.Box(c).WidthPercent(100).Padding(10, 12).Radius(10).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
			tText(c, h.Detail).FontSize(11).LineHeight(1.45).TextColor(p.TextMuted)
		})
	}
	if len(h.Steps) > 0 && h.HasAlert() {
		ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
			tText(c, "How to resolve").FontSize(12).FontWeight(700).TextColor(p.Text)
			for i, step := range h.Steps {
				ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Start).Children(func() {
					ui.Text(c, fmt.Sprintf("%d.", i+1)).FontSize(12).FontWeight(700).TextColor(p.Accent).Shrink(0)
					tText(c, step).FontSize(12).LineHeight(1.45).TextColor(p.Text).Grow(1)
				})
			}
		})
	}
	if h.LogPath != "" {
		ui.Column(c).WidthPercent(100).Gap(3).Padding(8, 10).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
			tText(c, "Host log file").FontSize(10).FontWeight(600).TextColor(p.TextMuted)
			ui.Text(c, h.LogPath).FontSize(11).TextColor(p.Text).SingleLine().TruncateMiddle()
		})
	}
	ui.Row(c).WidthPercent(100).Gap(8).Wrap().AlignItems(ui.Center).Justify(ui.End).Children(func() {
		if h.ShowMacPerms {
			secondaryButton(c, p, "Check Permissions", nil, false, func() {
				a.closeLocalHostGuide()
				a.openMacPermissionsModal()
			}).Height(32)
		}
		if h.LogPath != "" && h.SecondaryActionLabel != "Open Log Folder" {
			secondaryButton(c, p, "Open Log Folder", nil, false, a.openLocalHostLogFolder).Height(32)
		}
		if h.HasAlert() && h.SecondaryActionLabel != "" {
			secondaryButton(c, p, h.SecondaryActionLabel, nil, h.Busy, a.repairLocalHostSecondary).Height(32)
		}
		if h.HasAlert() && h.PrimaryActionLabel != "" {
			primaryLbl := h.PrimaryActionLabel
			if h.Busy {
				primaryLbl = "Working…"
			}
			primaryButton(c, p, primaryLbl, nil, h.Busy, a.repairLocalHostPrimary).Height(32)
		}
		secondaryButton(c, p, "Close", nil, false, a.closeLocalHostGuide).Height(32)
	})
}

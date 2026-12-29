package main

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
)

func (a *app) lanShareModal(c *ui.Context, p palette) {
	if a == nil {
		return
	}
	st := a.buildBridgeLANShareState()
	if !st.Open {
		return
	}
	act := a.buildBridgeLANShareActions().Safe()
	open := true
	ui.DialogBase(c, &open, func(backdrop, panel ui.Element) {
		backdrop.Background(p.OverlayBG)
		apply12TDialogMotion(c, "lan-share-modal", backdrop, panel)
		panel.
			Width(720).
			MaxWidthPercent(94).
			Height(540).
			MaxHeightPercent(90).
			Padding(20).
			Gap(12).
			Radius(16).
			Background(p.CardBG).
			Border(1, p.Border).
			Shadow(0, 18, 44, 0, p.CardShadow).
			Children(func() {
				a.renderLegacyLANShareHeader(c, p, st, act)
				a.renderLegacyLANShareBanner(c, p, st)
				ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)
				ui.Row(c).WidthPercent(100).Grow(1).MinHeight(0).Gap(16).Children(func() {
					a.renderLegacyLANShareQR(c, p, st, act)
					a.renderLegacyLANShareControls(c, p, st, act)
				})
			})
	})
	if !open {
		act.Close()
	}
}

func (a *app) renderLegacyLANShareHeader(c *ui.Context, p palette, st uibridge.LANShareState, act uibridge.LANShareActions) {
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(10).Shrink(0).Children(func() {
		ui.Icon(c, icons.SVG(icons.QrCode)).Size(20, 20).TextColor(p.Accent)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, tr("LAN Quick Share")).FontSize(17).FontWeight(700).TextColor(p.Text)
			ui.Text(c, tr("Transfer files with any phone or browser on the same Wi-Fi or hotspot.")).
				FontSize(11.5).TextColor(p.TextMuted).SingleLine()
		})
		if st.Running {
			lbl := tr("Running")
			if st.RemainingText != "" {
				lbl = fmt.Sprintf("%s · %s", lbl, st.RemainingText)
			}
			ui.Text(c, lbl).FontSize(11.5).FontWeight(600).TextColor(p.Success).Padding(4, 10).Radius(999).Background(p.SuccessSoft)
		} else {
			ui.Text(c, tr("Stopped")).FontSize(11.5).FontWeight(600).TextColor(p.TextMuted).Padding(4, 10).Radius(999).Background(p.SurfaceSubtle)
		}
		ui.Button(c, tr("Close")).Height(30).Padding(0, 12).Radius(8).OnClick(func() { act.Close() })
	})
}

func (a *app) renderLegacyLANShareBanner(c *ui.Context, p palette, st uibridge.LANShareState) {
	ui.Row(c).WidthPercent(100).Padding(8, 12).Radius(10).Gap(8).AlignItems(ui.Center).Background(p.SurfaceSubtle).Border(1, p.Border).Shrink(0).Children(func() {
		ui.Icon(c, icons.SVG(icons.Shield)).Size(14, 14).TextColor(p.Warning)
		ui.Text(c, tr("Plain HTTP on local LAN or phone hotspot only. Stops automatically when expired or closed.")).
			FontSize(11.5).TextColor(p.TextMuted).Grow(1)
	})
	if st.ErrorText != "" {
		ui.Row(c).WidthPercent(100).Padding(8, 12).Radius(10).Gap(8).AlignItems(ui.Center).Background(p.DangerSoft).Shrink(0).Children(func() {
			ui.Text(c, st.ErrorText).FontSize(11.5).TextColor(p.Danger).Grow(1)
		})
	}
}

func (a *app) renderLegacyLANShareQR(c *ui.Context, p palette, st uibridge.LANShareState, act uibridge.LANShareActions) {
	ui.Column(c).Width(256).Shrink(0).Gap(10).Children(func() {
		ui.Column(c).WidthPercent(100).Padding(14).Radius(12).Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Gap(10).Children(func() {
			if st.Running && st.URL != "" {
				qrCodeWidget(c, p, st.URL, 168)
				ui.Text(c, st.URL).FontSize(11).TextColor(p.TextMuted).SingleLine().TruncateMiddle()
			} else {
				ui.Box(c).Width(168).Height(168).Radius(10).Background(p.CardBG).Center().Children(func() {
					ui.Icon(c, icons.SVG(icons.QrCode)).Size(56, 56).TextColor(p.TextMuted)
				})
				ui.Text(c, tr("Off by default. Start to generate a temporary QR code and link.")).
					FontSize(11.5).TextColor(p.TextMuted)
			}
		})

		if st.Running {
			copyLbl := tr("Copy link")
			if st.URLCopied {
				copyLbl = tr("Copied")
			}
			ui.Row(c).WidthPercent(100).Gap(8).Children(func() {
				ui.Button(c, copyLbl).Grow(1).Height(32).Radius(8).OnClick(func() { act.CopyURL() })
				ui.Button(c, tr("Reset link")).Grow(1).Height(32).Radius(8).OnClick(func() { act.RotateToken() })
			})
			ui.Row(c).WidthPercent(100).Gap(8).Children(func() {
				ui.Button(c, tr("+30 min")).Grow(1).Height(32).Radius(8).OnClick(func() { act.ExtendTTL() })
				ui.Button(c, tr("Stop")).Grow(1).Height(32).Radius(8).OnClick(func() { act.Stop() })
			})
		} else {
			ui.PrimaryButton(c, tr("Start LAN Share")).WidthPercent(100).Height(36).Radius(10).OnClick(func() { act.Start() })
		}
	})
}

func (a *app) renderLegacyLANShareControls(c *ui.Context, p palette, st uibridge.LANShareState, act uibridge.LANShareActions) {
	ui.Scroll(c).Grow(1).MinWidth(0).HeightPercent(100).Children(func() {
		ui.Column(c).WidthPercent(100).Gap(10).Children(func() {
			ui.Column(c).WidthPercent(100).Padding(10, 12).Radius(10).Background(p.SurfaceSubtle).Border(1, p.Border).Gap(6).Children(func() {
				ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, tr("Shared folder")).FontSize(12).FontWeight(600).TextColor(p.TextMuted).Grow(1)
					ui.Button(c, tr("Open folder")).Height(26).Padding(0, 10).Radius(6).OnClick(func() { act.OpenDir() })
				})
				ui.Text(c, st.Dir).FontSize(11.5).TextColor(p.Text).SingleLine().TruncateMiddle()
			})

			ui.Column(c).WidthPercent(100).Padding(10, 12).Radius(10).Background(p.SurfaceSubtle).Border(1, p.Border).Gap(8).Children(func() {
				ui.Text(c, tr("Browser permissions")).FontSize(12).FontWeight(600).TextColor(p.TextMuted)
				allowUp := st.AllowUpload
				allowDown := st.AllowDownload
				ui.Row(c).WidthPercent(100).Gap(12).Children(func() {
					ui.Checkbox(c, &allowUp, tr("Allow upload")).OnChange(func() { act.SetAllowUpload(allowUp) })
					ui.Checkbox(c, &allowDown, tr("Allow download")).OnChange(func() { act.SetAllowDownload(allowDown) })
				})
			})

			if len(st.Addresses) > 0 {
				ui.Column(c).WidthPercent(100).Padding(10, 12).Radius(10).Background(p.SurfaceSubtle).Border(1, p.Border).Gap(8).Children(func() {
					ui.Text(c, tr("LAN address")).FontSize(12).FontWeight(600).TextColor(p.TextMuted)
					ui.Row(c).WidthPercent(100).Wrap().Gap(6).Children(func() {
						for _, addr := range st.Addresses {
							ip := addr.IP
							lbl := ip
							if addr.InterfaceName != "" {
								lbl = fmt.Sprintf("%s (%s)", ip, addr.InterfaceName)
							}
							btn := ui.Button(c, lbl).Height(26).Padding(0, 10).Radius(6).OnClick(func() { act.SelectIP(ip) })
							if addr.Selected {
								btn.Border(1, p.Accent)
							}
						}
					})
				})
			}

			ui.Column(c).WidthPercent(100).Padding(10, 12).Radius(10).Background(p.SurfaceSubtle).Border(1, p.Border).Gap(6).Children(func() {
				ui.Text(c, tr("Recent activity")).FontSize(12).FontWeight(600).TextColor(p.TextMuted)
				if len(st.RecentEvents) == 0 {
					ui.Text(c, tr("No transfers yet")).FontSize(11.5).TextColor(p.TextMuted)
					return
				}
				for _, ev := range st.RecentEvents {
					arrow := "↓"
					if ev.Direction == "upload" {
						arrow = "↑"
					}
					ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(6).Children(func() {
						ui.Text(c, fmt.Sprintf("%s %s", arrow, ev.FileName)).FontSize(11.5).TextColor(p.Text).Grow(1).SingleLine().TruncateMiddle()
						ui.Text(c, fmt.Sprintf("%s · %s", ev.SizeText, ev.TimeText)).FontSize(11).TextColor(p.TextMuted).SingleLine()
					})
				}
			})
		})
	})
}

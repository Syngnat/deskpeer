package lanshare

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func RenderModal(
	c *ui.Context,
	tok styles.Tokens,
	st uibridge.LANShareState,
	rawAct uibridge.LANShareActions,
	tr func(string) string,
	reduceMotion bool,
) {
	if !st.Open {
		return
	}
	if tr == nil {
		tr = func(s string) string { return s }
	}
	act := rawAct.Safe()

	kit.ModalOverlay(c, tok, tr("LAN Quick Share"), true, act.Close, func() {
		panel := ui.Column(c).
			Width(720).
			MaxWidthPercent(94).
			Height(540).
			MaxHeightPercent(90).
			Padding(22).
			Gap(12).
			Radius(styles.RadiusXL)
		styles.ApplySurface(panel, tok, styles.SurfaceModal, false, false).Children(func() {
			renderHeader(c, tok, st, act, tr, reduceMotion)
			renderSecurityBanner(c, tok, st, tr)
			kit.Divider(c, tok)

			ui.Row(c).WidthPercent(100).Grow(1).MinHeight(0).Gap(16).Children(func() {
				renderQRColumn(c, tok, st, act, tr, reduceMotion)
				renderControlsColumn(c, tok, st, act, tr, reduceMotion)
			})
		})
	})
}

func renderHeader(
	c *ui.Context,
	tok styles.Tokens,
	st uibridge.LANShareState,
	act uibridge.LANShareActions,
	tr func(string) string,
	reduceMotion bool,
) {
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(10).Shrink(0).Children(func() {
		ui.Icon(c, icons.SVG(icons.QrCode)).Size(float32(icons.SizeLG), float32(icons.SizeLG)).TextColor(tok.ColorFocusRingSolid)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, tr("LAN Quick Share")).FontSize(styles.TextMD).FontWeight(700).TextColor(tok.ColorTextPrimary)
			ui.Text(c, tr("Transfer files with any phone or browser on the same Wi-Fi or hotspot.")).
				FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine()
		})
		if st.Running {
			lbl := tr("Running")
			if st.RemainingText != "" {
				lbl = fmt.Sprintf("%s · %s", lbl, st.RemainingText)
			}
			kit.StatusPill(c, tok, lbl, styles.ToneSuccess, true)
		} else {
			kit.StatusPill(c, tok, tr("Stopped"), styles.ToneNeutral, false)
		}
		kit.KeycapButton(c, tok, "", kit.ButtonOpts{
			Icon:         icons.Close,
			Height:       32,
			ReduceMotion: reduceMotion,
		}, act.Close)
	})
}

func renderSecurityBanner(c *ui.Context, tok styles.Tokens, st uibridge.LANShareState, tr func(string) string) {
	kit.GrooveRow(c, tok, 8, 12, 8, styles.RadiusMD, func() {
		ui.Icon(c, icons.SVG(icons.Shield)).Size(float32(icons.SizeSM), float32(icons.SizeSM)).TextColor(tok.ColorWarning)
		ui.Text(c, tr("Plain HTTP on local LAN or phone hotspot only. Stops automatically when expired or closed.")).
			FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).Grow(1).LineHeight(1.3)
	})
	if st.ErrorText != "" {
		kit.GrooveRow(c, tok, 8, 12, 8, styles.RadiusMD, func() {
			ui.Icon(c, icons.SVG(icons.Alert)).Size(float32(icons.SizeSM), float32(icons.SizeSM)).TextColor(tok.ColorDanger)
			ui.Text(c, st.ErrorText).FontSize(styles.TextXS).TextColor(tok.ColorDanger).Grow(1)
		})
	}
}

func renderQRColumn(
	c *ui.Context,
	tok styles.Tokens,
	st uibridge.LANShareState,
	act uibridge.LANShareActions,
	tr func(string) string,
	reduceMotion bool,
) {
	ui.Column(c).Width(258).Shrink(0).Gap(10).Children(func() {
		kit.Groove(c, tok, 14, 14, 10, styles.RadiusLG, func() {
			ui.Column(c).WidthPercent(100).AlignItems(ui.Center).Gap(10).Children(func() {
				if st.Running && len(st.QRMatrix) > 0 {
					renderQRMatrix(c, tok, st.QRMatrix)
					ui.Text(c, st.URL).FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).SingleLine().TruncateMiddle()
				} else {
					ui.Box(c).Width(168).Height(168).Radius(styles.RadiusMD).Background(tok.SurfaceHeroCard.From).Center().Children(func() {
						ui.Icon(c, icons.SVG(icons.QrCode)).Size(56, 56).TextColor(tok.ColorTextMuted)
					})
					ui.Text(c, tr("Off by default. Start to generate a temporary QR code and link.")).
						FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).LineHeight(1.35)
				}
			})
		})

		if st.Running {
			copyLbl := tr("Copy link")
			if st.URLCopied {
				copyLbl = tr("Copied")
			}
			ui.Row(c).WidthPercent(100).Gap(8).Children(func() {
				kit.KeycapButton(c, tok, copyLbl, kit.ButtonOpts{
					Icon:         icons.Copy,
					Height:       32,
					ReduceMotion: reduceMotion,
				}, act.CopyURL)
				kit.KeycapButton(c, tok, tr("Reset link"), kit.ButtonOpts{
					Icon:         icons.Refresh,
					Height:       32,
					ReduceMotion: reduceMotion,
				}, act.RotateToken)
			})
			ui.Row(c).WidthPercent(100).Gap(8).Children(func() {
				kit.KeycapButton(c, tok, tr("+30 min"), kit.ButtonOpts{
					Icon:         icons.Clock,
					Height:       32,
					ReduceMotion: reduceMotion,
				}, act.ExtendTTL)
				kit.DangerButton(c, tok, tr("Stop"), false, kit.ButtonOpts{
					Icon:         icons.Power,
					Height:       32,
					ReduceMotion: reduceMotion,
				}, act.Stop)
			})
		} else {
			kit.PrimaryButton(c, tok, tr("Start LAN Share"), kit.ButtonOpts{
				Icon:         icons.Play,
				Height:       38,
				FullWidth:    true,
				ReduceMotion: reduceMotion,
			}, act.Start)
		}
	})
}

func renderControlsColumn(
	c *ui.Context,
	tok styles.Tokens,
	st uibridge.LANShareState,
	act uibridge.LANShareActions,
	tr func(string) string,
	reduceMotion bool,
) {
	ui.Scroll(c).Grow(1).MinWidth(0).HeightPercent(100).Children(func() {
		ui.Column(c).WidthPercent(100).Gap(10).Children(func() {
			// Shared directory card
			kit.Groove(c, tok, 10, 12, 8, styles.RadiusMD, func() {
				ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, tr("Shared folder")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextSecondary).Grow(1)
					kit.KeycapButton(c, tok, tr("Open folder"), kit.ButtonOpts{
						Icon:         icons.Folder,
						Height:       26,
						ReduceMotion: reduceMotion,
					}, act.OpenDir)
				})
				ui.Text(c, st.Dir).FontSize(styles.TextXS).TextColor(tok.ColorTextPrimary).SingleLine().TruncateMiddle()
			})

			// Permissions card
			kit.Groove(c, tok, 10, 12, 8, styles.RadiusMD, func() {
				ui.Text(c, tr("Browser permissions")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextSecondary)
				ui.Row(c).WidthPercent(100).Gap(8).Children(func() {
					if st.AllowUpload {
						kit.PrimaryButton(c, tok, tr("Allow upload"), kit.ButtonOpts{
							Icon:         icons.FileUpload,
							Height:       30,
							ReduceMotion: reduceMotion,
						}, func() { act.SetAllowUpload(false) })
					} else {
						kit.KeycapButton(c, tok, tr("Allow upload"), kit.ButtonOpts{
							Icon:         icons.FileUpload,
							Height:       30,
							ReduceMotion: reduceMotion,
						}, func() { act.SetAllowUpload(true) })
					}
					if st.AllowDownload {
						kit.PrimaryButton(c, tok, tr("Allow download"), kit.ButtonOpts{
							Icon:         icons.Download,
							Height:       30,
							ReduceMotion: reduceMotion,
						}, func() { act.SetAllowDownload(false) })
					} else {
						kit.KeycapButton(c, tok, tr("Allow download"), kit.ButtonOpts{
							Icon:         icons.Download,
							Height:       30,
							ReduceMotion: reduceMotion,
						}, func() { act.SetAllowDownload(true) })
					}
				})
			})

			// Network interface selector
			if len(st.Addresses) > 0 {
				kit.Groove(c, tok, 10, 12, 8, styles.RadiusMD, func() {
					ui.Text(c, tr("LAN address")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextSecondary)
					ui.Row(c).WidthPercent(100).Wrap().Gap(6).Children(func() {
						for _, addr := range st.Addresses {
							ip := addr.IP
							label := ip
							if addr.InterfaceName != "" {
								label = fmt.Sprintf("%s (%s)", ip, addr.InterfaceName)
							}
							if addr.Selected {
								kit.PrimaryButton(c, tok, label, kit.ButtonOpts{
									Icon:         icons.Wifi,
									Height:       26,
									ReduceMotion: reduceMotion,
								}, func() { act.SelectIP(ip) })
							} else {
								kit.KeycapButton(c, tok, label, kit.ButtonOpts{
									Icon:         icons.Wifi,
									Height:       26,
									ReduceMotion: reduceMotion,
								}, func() { act.SelectIP(ip) })
							}
						}
					})
				})
			}

			// Recent transfers
			kit.Groove(c, tok, 10, 12, 6, styles.RadiusMD, func() {
				ui.Text(c, tr("Recent activity")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextSecondary)
				if len(st.RecentEvents) == 0 {
					ui.Text(c, tr("No transfers yet")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
					return
				}
				for _, ev := range st.RecentEvents {
					arrow := "↓"
					if ev.Direction == "upload" {
						arrow = "↑"
					}
					ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(6).Children(func() {
						ui.Text(c, fmt.Sprintf("%s %s", arrow, ev.FileName)).FontSize(styles.TextXS).TextColor(tok.ColorTextPrimary).Grow(1).SingleLine().TruncateMiddle()
						ui.Text(c, fmt.Sprintf("%s · %s", ev.SizeText, ev.TimeText)).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine()
					})
				}
			})
		})
	})
}

func renderQRMatrix(c *ui.Context, tok styles.Tokens, matrix [][]bool) {
	n := len(matrix)
	if n == 0 {
		return
	}
	cell := float32(168) / float32(n)
	if cell < 3 {
		cell = 3
	}
	quietZone := cell * 4
	lightCol := tok.ColorStageText // #F4F6FA bright white in both N4 light and dark modes
	darkCol := tok.ColorStageBG    // #15171C / #0E1014 near-black in both modes
	ui.Column(c).Padding(quietZone).Radius(styles.RadiusMD).Background(lightCol).Children(func() {
		for _, row := range matrix {
			ui.Row(c).Children(func() {
				for _, darkCell := range row {
					col := lightCol
					if darkCell {
						col = darkCol
					}
					ui.Box(c).Width(cell).Height(cell).Background(col)
				}
			})
		}
	})
}

package session

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// RenderWindow draws D07–D08: the N4 Ceramic remote session chrome around the shared native video canvas slot.
// The persistent file-transfer card renders independently of transient toasts (preserving L-010).
func RenderWindow(
	c *ui.Context,
	st uibridge.SessionState,
	rawAct uibridge.SessionActions,
	renderVideoStage func(),
) {
	act := rawAct.Safe()
	tok := styles.Resolve(st.Dark, st.HighContrast)
	reduceMotion := st.ReduceMotion || c.Preferences().ReduceMotion

	ui.Column(c).Fill().Background(tok.ColorCanvasBG).Children(func() {
		if st.Agent.Active {
			renderAgentTopBar(c, tok, st, act, reduceMotion)
		} else if st.Files.Standalone {
			renderFilesTopBar(c, tok, st, act, reduceMotion)
		} else {
			renderSessionToolbar(c, tok, st, act, reduceMotion)
		}
		renderAlertBanners(c, tok, st, act, reduceMotion)

		ui.Row(c).WidthPercent(100).Grow(1).MinHeight(0).Padding(0, 12, 12, 12).Gap(12).Children(func() {
			// Live Video, Headless CLI Terminal, Dual-Pane File Manager, or Remote Agent CLI Stage Container
			stageBG := tok.ColorStageBG
			if (st.Agent.Active && st.Agent.ViewMode == 0) || st.Files.Open {
				stageBG = tok.ColorCanvasBG
			}
			stage := ui.Box(c).Grow(1).MinWidth(0).HeightPercent(100).Radius(styles.RadiusLG).Background(stageBG).Clip()
			stageKind := styles.SurfaceStage
			if (st.Agent.Active && st.Agent.ViewMode == 0) || st.Files.Open {
				stageKind = styles.SurfaceGroove
			}
			styles.ApplySurface(stage, tok, stageKind, false, false).Children(func() {
				if st.Agent.Active {
					modeKey := fmt.Sprintf("agent-view-%d", st.Agent.ViewMode)
					body := ui.Box(c).Fill()
					motion.ApplyContentSwap(body, modeKey, reduceMotion).Children(func() {
						if st.Agent.ViewMode == 1 {
							renderAgentPTYStage(c, tok, st, act, reduceMotion)
						} else {
							renderAgentChatStage(c, tok, st, act, reduceMotion)
						}
					})
					if !st.Agent.Ready {
						renderWaitingOverlay(c, tok, st, act, reduceMotion)
					}
				} else if st.Files.Open {
					renderFileManagerStage(c, tok, st, act, reduceMotion)
					if st.Files.Standalone && !st.Files.Ready {
						renderWaitingOverlay(c, tok, st, act, reduceMotion)
					}
				} else if st.Terminal.Active {
					renderTerminalStage(c, tok, st, act, reduceMotion)
				} else if renderVideoStage != nil {
					renderVideoStage()
				}
				if !st.Agent.Active && !st.Files.Standalone && !st.Files.Open && !st.HasVideoFrame && !st.Terminal.Ready {
					renderWaitingOverlay(c, tok, st, act, reduceMotion)
				}
				if !st.Agent.Active && !st.Terminal.IsShellSession && !st.Files.Open && st.FileTransfer.Visible {
					renderFileTransferCard(c, tok, st.FileTransfer, act, reduceMotion)
				}
			})

			// Right 368px Diagnostics Drawer (D07)
			if !st.Agent.Active && !st.Terminal.IsShellSession && !st.Files.Standalone && st.Diagnostics.Open {
				renderDiagnosticsDrawer(c, tok, st.Diagnostics, act, reduceMotion)
			}
		})
	})

	kit.OverlayHost(c, func() {
		renderOpenPopover(c, tok, st, act, reduceMotion)
		renderAgentOverlays(c, tok, st, act, reduceMotion)
		renderFileManagerModals(c, tok, st, act, reduceMotion)
		if st.ToastText != "" {
			kit.ToastOverlay(c, tok, st.ToastText, mapToastTone(st.ToastTone))
		}
	})
}

func renderSessionToolbar(c *ui.Context, tok styles.Tokens, st uibridge.SessionState, act uibridge.SessionActions, reduceMotion bool) {
	bar := c.TitleBar()
	h := max(bar.Height+10, float32(50))
	padLeft := max(bar.Left+12, float32(14))
	padRight := max(bar.Right+12, float32(14))

	ui.Row(c).WidthPercent(100).Height(h).Padding(0, padRight, 0, padLeft).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).DragWindow().Children(func() {
			mark := ui.Column(c).Width(28).Height(28).Radius(styles.RadiusXS).Center()
			styles.ApplySurface(mark, tok, styles.SurfacePrimary, false, false).Children(func() {
				ui.Image(c, icons.BrandGinkgoSVG(tok.Dark)).Size(18, 18).Fit(ui.Contain)
			})
			ui.Column(c).Gap(1).Children(func() {
				ui.Text(c, st.DeviceName).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary).SingleLine()
				meta := st.CompactMeta
				if meta == "" {
					meta = st.StatusText
				}
				ui.Text(c, meta).FontSize(styles.TextXS).TextColor(tok.ColorSuccess).SingleLine()
			})
		})

		if st.Terminal.IsShellSession {
			kit.StatusPill(c, tok, act.Translate("Remote Shell"), styles.ToneAccent, st.Terminal.Ready && !st.Terminal.Exited)
			if st.Diagnostics.RTTMs > 0 {
				pathLbl := st.Diagnostics.PathLabel
				if pathLbl == "" {
					pathLbl = "P2P"
				}
				kit.StatusPill(c, tok, fmt.Sprintf("%.0f ms · %s", st.Diagnostics.RTTMs, pathLbl), styles.ToneSuccess, true)
			}
		} else if st.ViewOnly {
			kit.StatusPill(c, tok, act.Translate("View only"), styles.ToneWarning, true)
		}

		ui.Box(c).Grow(1).HeightPercent(100).DragWindow()

		// Right Layered Control Keycaps
		if !st.Terminal.Active {
			kit.KeycapButton(c, tok, act.Translate("Display"), kit.ButtonOpts{
				Icon:         icons.Monitor,
				TrailingIcon: icons.ChevronDown,
				Height:       30,
				ReduceMotion: reduceMotion,
			}, func() { act.TogglePopover("display") })

			audioIc := icons.Volume
			if !st.AudioEnabled {
				audioIc = icons.VolumeOff
			}
			kit.KeycapButton(c, tok, act.Translate("Audio"), kit.ButtonOpts{
				Icon:         audioIc,
				TrailingIcon: icons.ChevronDown,
				Height:       30,
				ReduceMotion: reduceMotion,
			}, func() { act.TogglePopover("audio") })

			kit.KeycapButton(c, tok, act.Translate("Actions"), kit.ButtonOpts{
				Icon:         icons.Sliders,
				TrailingIcon: icons.ChevronDown,
				Height:       30,
				ReduceMotion: reduceMotion,
			}, func() { act.TogglePopover("actions") })
		}

		if !st.Terminal.IsShellSession {
			filesBtnLabel := act.Translate("File Transfer")
			if st.Files.ActiveTaskCount > 0 {
				filesBtnLabel = fmt.Sprintf("%s (%d)", filesBtnLabel, st.Files.ActiveTaskCount)
			}
			if st.Files.Open {
				kit.PrimaryButton(c, tok, filesBtnLabel, kit.ButtonOpts{
					Icon:         icons.Folder,
					Height:       30,
					Disabled:     st.FilesDisabled,
					ReduceMotion: reduceMotion,
				}, act.Files.ToggleOpen)
			} else {
				kit.KeycapButton(c, tok, filesBtnLabel, kit.ButtonOpts{
					Icon:         icons.Folder,
					Height:       30,
					Disabled:     st.FilesDisabled,
					ReduceMotion: reduceMotion,
				}, act.Files.ToggleOpen)
			}

			kit.KeycapButton(c, tok, act.Translate("Diagnostics"), kit.ButtonOpts{
				Icon:         icons.Activity,
				Height:       30,
				ReduceMotion: reduceMotion,
			}, act.ToggleDiagnostics)
		}

		kit.IconKeycap(c, tok, icons.Maximize, act.Translate("Fullscreen"), 30, false, false, reduceMotion, act.ToggleFullscreen)

		kit.DangerButton(c, tok, act.Translate("Disconnect"), true, kit.ButtonOpts{
			Height:       30,
			ReduceMotion: reduceMotion,
		}, act.Disconnect)
	})
}

func renderAlertBanners(c *ui.Context, tok styles.Tokens, st uibridge.SessionState, act uibridge.SessionActions, reduceMotion bool) {
	_ = act
	_ = reduceMotion
	if st.UIPIWarningText != "" {
		ui.Box(c).WidthPercent(100).Padding(0, 12, 8, 12).Shrink(0).Children(func() {
			kit.Banner(c, tok, icons.ShieldAlert, st.UIPIWarningText, "", styles.ToneWarning, nil)
		})
	}
}

func renderWaitingOverlay(c *ui.Context, tok styles.Tokens, st uibridge.SessionState, act uibridge.SessionActions, reduceMotion bool) {
	ui.Column(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Center().Children(func() {
		ui.Column(c).Width(420).MaxWidthPercent(90).Padding(22).Gap(12).Radius(styles.RadiusXL).
			Background(tok.ColorStageSurface).Border(1, tok.ColorStageBorder).Children(func() {
			ui.Row(c).WidthPercent(100).Gap(10).AlignItems(ui.Center).Children(func() {
				waitIcon := icons.Monitor
				if st.Agent.Active || st.Terminal.Active {
					waitIcon = icons.Terminal
				} else if st.Files.Standalone {
					waitIcon = icons.Folder
				}
				ui.Icon(c, icons.SVG(waitIcon)).Size(20, 20).TextColor(tok.ColorStageAccent)
				ui.Text(c, st.DeviceName).FontSize(styles.TextMD).FontWeight(600).TextColor(tok.ColorStageText).Grow(1).SingleLine()
				kit.StatusPill(c, tok, act.Translate("Handshake"), styles.ToneAccent, true)
			})
			ui.Text(c, st.StatusText).FontSize(styles.TextSM).TextColor(tok.ColorStageMuted).LineHeight(1.45)
			kit.ProgressBar(c, tok, 0.55, styles.ToneSuccess)
			ui.Row(c).WidthPercent(100).Gap(8).Justify(ui.End).Children(func() {
				if !st.ForceRelay {
					kit.KeycapButton(c, tok, act.Translate("Retry via TURN"), kit.ButtonOpts{Height: 32, ReduceMotion: reduceMotion}, act.ReconnectTURN)
				}
				kit.DangerButton(c, tok, act.Translate("Cancel"), false, kit.ButtonOpts{Height: 32, ReduceMotion: reduceMotion}, act.Disconnect)
			})
		})
	})
}

func renderDiagnosticsDrawer(c *ui.Context, tok styles.Tokens, d uibridge.SessionDiagnosticsState, act uibridge.SessionActions, reduceMotion bool) {
	drawer := ui.Column(c).Width(368).HeightPercent(100).Shrink(0)
	motion.ApplyDrawerTransition(drawer, "session-diag-drawer", reduceMotion).Children(func() {
		kit.HeroCard(c, tok, 18, 18, 12, func() {
			ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, act.Translate("Live diagnostics")).FontSize(styles.TextMD).FontWeight(700).TextColor(tok.ColorTextPrimary).Grow(1)
				kit.StatusPill(c, tok, d.PathLabel, styles.ToneSuccess, true)
				kit.IconKeycap(c, tok, icons.Close, act.Translate("Close"), 26, true, false, reduceMotion, act.ToggleDiagnostics)
			})

			// 2x2 KPI Ceramic Wells with odometer digit rolling
			ui.Row(c).WidthPercent(100).Gap(8).Children(func() {
				metricWell(c, tok, "RTT", fmt.Sprintf("%.1f ms", d.RTTMs), styles.ToneSuccess, reduceMotion)
				metricWell(c, tok, "FPS", fmt.Sprintf("%.0f fps", d.FPS), styles.ToneNeutral, reduceMotion)
			})
			ui.Row(c).WidthPercent(100).Gap(8).Children(func() {
				metricWell(c, tok, act.Translate("Loss"), fmt.Sprintf("%.2f%%", d.PacketLoss), styles.ToneNeutral, reduceMotion)
				metricWell(c, tok, act.Translate("Bitrate"), fmt.Sprintf("%.1f Mbps", d.BitrateMbps), styles.ToneAccent, reduceMotion)
			})

			kit.Groove(c, tok, 12, 12, 8, styles.RadiusMD, func() {
				ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
					ui.Text(c, act.Translate("RTT jitter trend")).FontSize(styles.TextXS).FontWeight(700).TextColor(tok.ColorTextSecondary).Grow(1)
					ui.Text(c, "60s").FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
				})
				kit.SparklineBars(c, tok, d.RTTHistory, 56)
			})

			kit.Groove(c, tok, 10, 12, 6, styles.RadiusMD, func() {
				diagLine(c, tok, act.Translate("Codec"), d.CodecLabel)
				diagLine(c, tok, act.Translate("Resolution"), d.Resolution)
				diagLine(c, tok, act.Translate("Decoder"), d.DecodeMode)
			})

			ui.Box(c).Grow(1)
			kit.PrimaryButton(c, tok, act.Translate("Copy diagnostics"), kit.ButtonOpts{
				Icon:         icons.Copy,
				Height:       36,
				FullWidth:    true,
				ReduceMotion: reduceMotion,
			}, act.CopyDiagnostics)
		}).Fill()
	})
}

func renderFileTransferCard(c *ui.Context, tok styles.Tokens, ft uibridge.FileTransferCardState, act uibridge.SessionActions, reduceMotion bool) {
	pct := 0.0
	if ft.TotalBytes > 0 {
		pct = float64(ft.SentBytes) / float64(ft.TotalBytes)
	} else if !ft.Active {
		pct = 1.0
	}
	ui.Box(c).Absolute().Right(14).Bottom(14).Width(330).Children(func() {
		card := ui.Column(c).WidthPercent(100).Padding(12, 14).Gap(8).Radius(styles.RadiusLG)
		styles.ApplySurface(card, tok, styles.SurfaceModal, false, false)
		motion.ApplyModalTransition(card, "file-transfer-card", reduceMotion).Children(func() {
			ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.SVG(icons.FileUpload)).Size(14, 14).TextColor(tok.ColorTextPrimary)
				ui.Text(c, ft.FileName).FontSize(styles.TextSM).FontWeight(700).TextColor(tok.ColorTextPrimary).Grow(1).SingleLine().TruncateMiddle()
				kit.IconKeycap(c, tok, icons.Close, act.Translate("Dismiss"), 24, true, false, reduceMotion, act.DismissFileTransfer)
			})
			kit.ProgressBar(c, tok, pct, mapToastTone(ft.Tone))
			ui.Text(c, ft.Detail).FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).SingleLine().TruncateMiddle()
		})
	})
}

func metricWell(c *ui.Context, tok styles.Tokens, label, val string, tone styles.Tone, reduceMotion bool) {
	ui.Box(c).Grow(1).Children(func() {
		kit.Groove(c, tok, 10, 12, 3, styles.RadiusMD, func() {
			ui.Text(c, label).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextMuted)
			fg := tok.ColorTextPrimary
			if tone != styles.ToneNeutral {
				fg = styles.ResolveTone(tok, tone).FG
			}
			txt := ui.Text(c, val).FontSize(styles.TextMD).FontWeight(700).TextColor(fg)
			motion.ApplyNumericTransition(txt, reduceMotion)
		})
	})
}

func diagLine(c *ui.Context, tok styles.Tokens, k, v string) {
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
		ui.Text(c, k).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).Grow(1)
		ui.Text(c, v).FontSize(styles.TextXS).FontWeight(700).TextColor(tok.ColorTextPrimary)
	})
}

func mapToastTone(t uibridge.ToastTone) styles.Tone {
	switch t {
	case uibridge.ToastSuccess:
		return styles.ToneSuccess
	case uibridge.ToastWarning:
		return styles.ToneWarning
	case uibridge.ToastDanger:
		return styles.ToneDanger
	default:
		return styles.ToneNeutral
	}
}

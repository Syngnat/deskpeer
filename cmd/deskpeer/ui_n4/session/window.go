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
		if !st.FullscreenChromeHidden {
			if st.Agent.Active {
				renderSessionTabBar(c, tok, st, act, reduceMotion, nil)
				renderAgentTopBar(c, tok, st, act, reduceMotion)
			} else {
				renderSessionTabBar(c, tok, st, act, reduceMotion, func() {
					renderSessionControls(c, tok, st, act, reduceMotion, false)
				})
			}
			renderAlertBanners(c, tok, st, act, reduceMotion)
		}

		borderlessAgent := st.Agent.Active && st.Agent.ViewMode == 0
		stageRow := ui.Row(c).WidthPercent(100).Grow(1).MinHeight(0).Gap(12)
		if !st.FullscreenChromeHidden && !borderlessAgent {
			if st.Agent.Active {
				stageRow = stageRow.Padding(0, 12, 12, 12)
			} else {
				stageRow = stageRow.Padding(8, 12, 12, 12)
			}
		}
		stageRow.Children(func() {
			// Live Video, Headless CLI Terminal, Dual-Pane File Manager, or Remote Agent CLI Stage Container
			stageBG := tok.ColorStageBG
			if borderlessAgent {
				stageBG = tok.SurfaceRaisedCard.From
			} else if st.Files.Open {
				stageBG = tok.ColorCanvasBG
			}
			stageRadius := styles.RadiusLG
			if st.FullscreenChromeHidden || borderlessAgent {
				stageRadius = 0
			}
			stageKeyID := st.Tabs.ActiveSessionID
			if stageKeyID == "" {
				stageKeyID = st.Tabs.ActiveID
			}
			stage := ui.Box(c).Key("n4-stage-" + stageKeyID).Grow(1).MinWidth(0).HeightPercent(100).Radius(stageRadius).Background(stageBG).Clip()
			stageHost := stage
			if !borderlessAgent {
				stageKind := styles.SurfaceStage
				if st.Files.Open {
					stageKind = styles.SurfaceGroove
				}
				stageHost = styles.ApplySurface(stage, tok, stageKind, false, false)
			}
			stageHost.Children(func() {
				if st.EndOverlay.Visible {
					renderSessionEndOverlay(c, tok, st, act, reduceMotion)
				} else if st.Agent.Active {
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
					if st.FileDragOver {
						renderVideoFileDropOverlay(c, tok, !st.FilesDisabled, act)
					}
				}
				if !st.EndOverlay.Visible && !st.Agent.Active && !st.Files.Standalone && !st.Files.Open && !st.HasVideoFrame && !st.Terminal.Ready {
					renderWaitingOverlay(c, tok, st, act, reduceMotion)
				}
				if !st.EndOverlay.Visible && !st.Agent.Active && !st.Terminal.IsShellSession && !st.Files.Open && st.FileTransfer.Visible {
					renderFileTransferCard(c, tok, st.FileTransfer, act, reduceMotion)
				}
			})

			// Right 368px Diagnostics Drawer (D07)
			if !st.EndOverlay.Visible && !st.Agent.Active && !st.Terminal.IsShellSession && !st.Files.Standalone && st.Diagnostics.Open {
				renderDiagnosticsDrawer(c, tok, st.Diagnostics, act, reduceMotion)
			}
		})
	})

	kit.OverlayHost(c, func() {
		if st.FullscreenChromeHidden {
			if st.FullscreenChromePeek {
				renderFullscreenFloatingChrome(c, tok, st, act, reduceMotion)
			} else {
				renderFullscreenGrabHandle(c, tok, st, act)
			}
		}
		renderOpenPopover(c, tok, st, act, reduceMotion)
		renderAgentOverlays(c, tok, st, act, reduceMotion)
		renderFileManagerModals(c, tok, st, act, reduceMotion)
		renderSoftwareAV1PromptModal(c, tok, st, act, reduceMotion)
		renderCloseAllTabsModal(c, tok, st, act, reduceMotion)
		if st.ToastText != "" {
			kit.ToastOverlay(c, tok, st.ToastText, mapToastTone(st.ToastTone))
		}
	})
}

func renderSessionControls(c *ui.Context, tok styles.Tokens, st uibridge.SessionState, act uibridge.SessionActions, reduceMotion, inFloatingCapsule bool) {
	switch {
	case st.Terminal.IsShellSession:
		kit.StatusPill(c, tok, act.Translate("Remote Shell"), styles.ToneAccent, st.Terminal.Ready && !st.Terminal.Exited)
		if st.Diagnostics.RTTMs > 0 {
			pathLbl := st.Diagnostics.PathLabel
			if pathLbl == "" {
				pathLbl = "P2P"
			}
			kit.StatusPill(c, tok, fmt.Sprintf("%.0f ms · %s", st.Diagnostics.RTTMs, pathLbl), styles.ToneSuccess, true)
		}
	case st.Files.Standalone:
		kit.StatusPill(c, tok, act.Translate("File Transfer"), styles.ToneAccent, st.Files.Ready)
		if st.Diagnostics.RTTMs > 0 {
			pathLbl := st.Diagnostics.PathLabel
			if pathLbl == "" {
				pathLbl = "P2P"
			}
			kit.StatusPill(c, tok, fmt.Sprintf("%.0f ms · %s", st.Diagnostics.RTTMs, pathLbl), styles.ToneSuccess, true)
		}
		fsLabel := act.Translate("Fullscreen")
		if st.Fullscreen {
			fsLabel = act.Translate("Exit fullscreen")
		}
		sessionTooltip(c, tok, act, kit.IconKeycap(c, tok, icons.Maximize, fsLabel, 28, false, st.Fullscreen, reduceMotion, act.ToggleFullscreen), fsLabel)
	default:
		renderDesktopSessionControls(c, tok, st, act, reduceMotion)
	}

	discBtn := kit.DangerButton(c, tok, act.Translate("Disconnect"), true, kit.ButtonOpts{
		Height:       28,
		ReduceMotion: reduceMotion,
	}, act.Disconnect)
	if discBtn.Pressed() {
		act.MarkChromeButtonPressed()
	}

	if inFloatingCapsule && st.FullscreenChromeHidden {
		sessionTooltip(c, tok, act, kit.IconKeycap(c, tok, icons.ChevronUp, act.Translate("Collapse"), 28, false, false, reduceMotion, func() {
			act.ClosePopovers()
			act.SetFullscreenChromePeek(false)
		}), act.Translate("Collapse"))
	}
}

func renderDesktopSessionControls(c *ui.Context, tok styles.Tokens, st uibridge.SessionState, act uibridge.SessionActions, reduceMotion bool) {
	if st.ViewOnly {
		pill := kit.StatusPill(c, tok, act.Translate("View only"), styles.ToneWarning, true)
		if st.LocalViewOnly {
			sessionTooltip(c, tok, act, pill, act.Translate("View-only mode is active. Click to enable mouse & keyboard control.")).OnClick(act.ClearLocalViewOnly)
		}
	}

	// Merged live telemetry + diagnostics toggle.
	diagText := st.CompactMeta
	if diagText == "" {
		diagText = act.Translate("Diagnostics")
	}
	renderDesktopDiagToggle(c, tok, diagText, st, act, reduceMotion)

	kit.VerticalDivider(c, tok, 16)

	if !st.Terminal.Active {
		renderToolbarToggleButton(c, tok, act, act.Translate("Display"), icons.Monitor, icons.ChevronDown, st.OpenPopover == "display", false, reduceMotion, func() { act.TogglePopover("display") })
		renderToolbarToggleButton(c, tok, act, act.Translate("Actions"), icons.Sliders, icons.ChevronDown, st.OpenPopover == "actions", false, reduceMotion, func() { act.TogglePopover("actions") })

		audioIc := icons.Volume
		if !st.AudioEnabled {
			audioIc = icons.VolumeOff
		}
		sessionTooltip(c, tok, act, kit.IconKeycap(c, tok, audioIc, act.Translate("Audio"), 28, false, st.OpenPopover == "audio", reduceMotion, func() { act.TogglePopover("audio") }),
			act.Translate("Audio"))
	}

	if st.Files.ActiveTaskCount > 0 {
		sessionTooltip(c, tok, act, renderToolbarToggleButton(c, tok, act, fmt.Sprintf("%d", st.Files.ActiveTaskCount), icons.Folder, 0, st.Files.Open, st.FilesDisabled, reduceMotion, act.Files.ToggleOpen).
			Label(act.Translate("File Transfer")), act.Translate("File Transfer"))
	} else {
		filesClick := act.Files.ToggleOpen
		if st.FilesDisabled {
			filesClick = nil
		}
		filesBtn := sessionTooltip(c, tok, act, kit.IconKeycap(c, tok, icons.Folder, act.Translate("File Transfer"), 28, false, st.Files.Open, reduceMotion, filesClick).
			Disabled(st.FilesDisabled), act.Translate("File Transfer"))
		if st.FilesDisabled {
			filesBtn.Opacity(motion.DisabledOpacity)
		}
	}

	pfClick := func() { act.PortForward.OpenForDevice("") }
	if st.PortForwardDisabled {
		pfClick = nil
	}
	if st.ActivePortForwards > 0 {
		sessionTooltip(c, tok, act, renderToolbarToggleButton(c, tok, act, fmt.Sprintf("%d", st.ActivePortForwards), icons.PortForward, 0, st.PortForward.Open, st.PortForwardDisabled, reduceMotion, pfClick).
			Label(act.Translate("Port forwarding")), act.Translate("Port forwarding"))
	} else {
		pfBtn := sessionTooltip(c, tok, act, kit.IconKeycap(c, tok, icons.PortForward, act.Translate("Port forwarding"), 28, false, st.PortForward.Open, reduceMotion, pfClick).
			Disabled(st.PortForwardDisabled), act.Translate("Port forwarding"))
		if st.PortForwardDisabled {
			pfBtn.Opacity(motion.DisabledOpacity)
		}
	}

	kit.VerticalDivider(c, tok, 16)

	if st.Fullscreen && !st.Terminal.Active && !st.Agent.Active && !st.Files.Standalone {
		if st.FullscreenChromeHidden {
			sessionTooltip(c, tok, act, kit.IconKeycap(c, tok, icons.ChevronDown, act.Translate("Pin top bar"), 28, false, false, reduceMotion, act.ToggleFullscreenChromeHidden),
				act.Translate("Pin top bar"))
		} else {
			sessionTooltip(c, tok, act, kit.IconKeycap(c, tok, icons.ChevronUp, act.Translate("Hide top bar"), 28, false, false, reduceMotion, act.ToggleFullscreenChromeHidden),
				act.Translate("Hide top bar"))
		}
	}

	fsLabel := act.Translate("Fullscreen")
	if st.Fullscreen {
		fsLabel = act.Translate("Exit fullscreen")
	}
	sessionTooltip(c, tok, act, kit.IconKeycap(c, tok, icons.Maximize, fsLabel, 28, false, st.Fullscreen, reduceMotion, act.ToggleFullscreen), fsLabel)
}

func renderToolbarToggleButton(c *ui.Context, tok styles.Tokens, act uibridge.SessionActions, label string, icon, trailing icons.Name, active, disabled, reduceMotion bool, onClick func()) ui.Element {
	opts := kit.ButtonOpts{
		Icon:         icon,
		TrailingIcon: trailing,
		Height:       28,
		Disabled:     disabled,
		ReduceMotion: reduceMotion,
	}
	var btn ui.Element
	if active {
		btn = kit.PrimaryButton(c, tok, label, opts, onClick)
	} else {
		btn = kit.KeycapButton(c, tok, label, opts, onClick)
	}
	if btn.Pressed() && act.MarkChromeButtonPressed != nil {
		act.MarkChromeButtonPressed()
	}
	return btn
}

func renderAlertBanners(c *ui.Context, tok styles.Tokens, st uibridge.SessionState, act uibridge.SessionActions, reduceMotion bool) {
	if st.UIPIWarningText != "" {
		ui.Box(c).WidthPercent(100).Padding(0, 12, 8, 12).Shrink(0).Children(func() {
			kit.Banner(c, tok, icons.ShieldAlert, st.UIPIWarningText, "", styles.ToneWarning, nil)
		})
	}
	renderScreenLockBanner(c, tok, st, act, reduceMotion)
	renderLocalCursorHintBanner(c, tok, st, act, reduceMotion)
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
			ui.Text(c, st.StatusText).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorStageText).LineHeight(1.4)
			if st.StatusDetail != "" {
				ui.Text(c, st.StatusDetail).FontSize(styles.TextXS).TextColor(tok.ColorStageMuted).LineHeight(1.45)
			}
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

package session

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderSessionTabBar(c *ui.Context, tok styles.Tokens, st uibridge.SessionState, act uibridge.SessionActions, reduceMotion bool, right func()) {
	bar := c.TitleBar()
	h := max(bar.Height, float32(40))
	padLeft := max(bar.Left+10, float32(12))
	padRight := max(bar.Right+10, float32(12))

	ui.Column(c).WidthPercent(100).Shrink(0).Background(tok.ColorCanvasBG).Children(func() {
		ui.Row(c).WidthPercent(100).Height(h).Padding(0, padRight, 0, padLeft).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.ScrollHorizontal(c).Shrink(1).MinWidth(0).Height(30).Scrollbars(false).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Height(30).Children(func() {
					for _, tab := range st.Tabs.Items {
						renderN4SessionTabPill(c, tok, tab, act, reduceMotion)
					}
				})
			})

			sessionTooltip(c, tok, act, kit.IconKeycap(c, tok, icons.Plus, act.Translate("New tab"), 28, false, false, reduceMotion, act.Tabs.NewTab),
				act.Translate("Open another remote session"))

			ui.Box(c).Grow(1).MinWidth(16).HeightPercent(100).DragWindow()

			if right != nil {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(right)
			}
		})
		ui.Box(c).WidthPercent(100).Height(1).Background(tok.ColorDivider)
	})
}

func renderN4SessionTabPill(c *ui.Context, tok styles.Tokens, tab uibridge.SessionTabItem, act uibridge.SessionActions, reduceMotion bool) {
	_ = reduceMotion
	tabID := tab.ID
	surface := styles.SurfaceGroove
	border := tok.ColorDivider
	fg := tok.ColorTextSecondary
	if tab.Active {
		surface = styles.SurfaceKeycap
		border = tok.ColorFocusRingSolid
		fg = tok.ColorTextPrimary
	}

	pill := ui.Row(c).
		Key("n4-session-tab-"+tabID).
		Height(28).
		MinWidth(104).
		MaxWidth(196).
		Padding(0, 6, 0, 9).
		Gap(5).
		AlignItems(ui.Center).
		Radius(styles.RadiusSM).
		Border(1, border).
		Shrink(0)
	styles.ApplySurface(pill, tok, surface, false, false).Children(func() {
		selectBtn := ui.ButtonBase(c).
			Label(tab.Title).
			Grow(1).
			MinWidth(0).
			HeightPercent(100).
			AlignItems(ui.Center).
			Gap(6)
		selectBtn.Children(func() {
			ui.Box(c).Width(6).Height(6).Radius(3).Background(n4TabStatusColor(tok, tab.Status)).Shrink(0)
			ui.Icon(c, icons.SVG(n4TabKindIcon(tab.Kind))).Size(14, 14).TextColor(fg).Shrink(0)
			ui.Text(c, tab.Title).FontSize(styles.TextXS).FontWeight(500).TextColor(fg).SingleLine().TruncateMiddle().Grow(1)
			if tab.Status == uibridge.SessionTabPaused {
				ui.Text(c, act.Translate("Paused")).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorWarning).SingleLine().Shrink(0)
			}
			if tab.ActiveTransferCount > 0 {
				ui.Text(c, fmt.Sprintf("↑%d", tab.ActiveTransferCount)).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorStageAccent).SingleLine().Shrink(0)
			}
		})
		if selectBtn.Clicked() {
			act.Tabs.SelectTab(tabID)
		}

		if tab.HasAudio {
			audioIcon := icons.Volume
			audioColor := tok.ColorSuccess
			audioTip := act.Translate("Mute tab")
			if !tab.AudioAudible {
				audioIcon = icons.VolumeOff
				audioColor = tok.ColorTextMuted
				if tab.BackgroundMuted {
					audioTip = act.Translate("Muted in background — click to keep sound playing")
				} else {
					audioTip = act.Translate("Unmute tab")
				}
			}
			audioLabel := audioTip
			if tab.IsMonitor {
				audioLabel = fmt.Sprintf("%s %s", audioTip, tab.Title)
			}
			audioBtn := ui.ButtonBase(c).
				Label(audioLabel).
				Width(22).Height(22).
				Radius(styles.RadiusXS).
				Center().Shrink(0)
			sessionTooltip(c, tok, act, audioBtn, audioTip)
			if audioBtn.Hovered() {
				audioBtn.Background(tok.ColorSuccessSoft)
			}
			audioBtn.Children(func() {
				ui.Icon(c, icons.SVG(audioIcon)).Size(12, 12).TextColor(audioColor)
			})
			if audioBtn.Clicked() {
				act.Tabs.ToggleTabAudio(tabID)
			}
		}

		closeTip := act.Translate("Close tab")
		if tab.IsMonitor {
			closeTip = act.Translate("Close session")
		}
		closeLabel := fmt.Sprintf("%s %s", closeTip, tab.Title)
		closeBtn := ui.ButtonBase(c).
			Label(closeLabel).
			Width(22).Height(22).
			Radius(styles.RadiusXS).
			Center().Shrink(0)
		sessionTooltip(c, tok, act, closeBtn, closeTip)
		if closeBtn.Hovered() {
			closeBtn.Background(tok.ColorDangerSoft)
		}
		closeBtn.Children(func() {
			closeColor := tok.ColorTextMuted
			if closeBtn.Hovered() {
				closeColor = tok.ColorDanger
			}
			ui.Icon(c, icons.SVG(icons.Close)).Size(12, 12).TextColor(closeColor)
		})
		if closeBtn.Clicked() {
			act.Tabs.CloseTab(tabID)
		}
	})
}

func n4TabKindIcon(kind string) icons.Name {
	switch kind {
	case "shell":
		return icons.Terminal
	case "agent":
		return icons.Cpu
	case "files":
		return icons.Folder
	default:
		return icons.Monitor
	}
}

func n4TabStatusColor(tok styles.Tokens, status uibridge.SessionTabStatus) ui.Color {
	switch status {
	case uibridge.SessionTabConnected:
		return tok.ColorSuccess
	case uibridge.SessionTabPaused:
		return tok.ColorWarning
	case uibridge.SessionTabEnded:
		return tok.ColorDanger
	default:
		return tok.ColorStageAccent
	}
}

func renderSessionEndOverlay(c *ui.Context, tok styles.Tokens, st uibridge.SessionState, act uibridge.SessionActions, reduceMotion bool) {
	ov := st.EndOverlay
	if !ov.Visible {
		return
	}
	ui.Column(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Center().Children(func() {
		ui.Column(c).Width(420).MaxWidthPercent(90).Padding(22).Gap(12).Radius(styles.RadiusXL).
			Background(tok.ColorStageSurface).Border(1, tok.ColorStageBorder).Children(func() {
			ui.Row(c).WidthPercent(100).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.SVG(icons.Alert)).Size(20, 20).TextColor(tok.ColorDanger)
				ui.Text(c, ov.Title).FontSize(styles.TextMD).FontWeight(600).TextColor(tok.ColorStageText).Grow(1).SingleLine()
			})
			ui.Text(c, ov.Reason).FontSize(styles.TextSM).TextColor(tok.ColorStageMuted).LineHeight(1.45)
			ui.Row(c).WidthPercent(100).Gap(8).Justify(ui.End).Children(func() {
				kit.KeycapButton(c, tok, act.Translate("Close tab"), kit.ButtonOpts{Height: 32, ReduceMotion: reduceMotion}, act.Disconnect)
				if ov.CanRetryTURN {
					kit.KeycapButton(c, tok, act.Translate("Retry via TURN"), kit.ButtonOpts{Height: 32, ReduceMotion: reduceMotion}, act.ReconnectTURN)
				}
				kit.PrimaryButton(c, tok, act.Translate("Reconnect"), kit.ButtonOpts{Icon: icons.Refresh, Height: 32, ReduceMotion: reduceMotion}, act.Tabs.ReconnectActive)
			})
		})
	})
}

func renderCloseAllTabsModal(c *ui.Context, tok styles.Tokens, st uibridge.SessionState, act uibridge.SessionActions, reduceMotion bool) {
	if !st.Tabs.CloseAllPromptOpen {
		return
	}
	count := st.Tabs.SessionCount
	if count <= 0 {
		count = len(st.Tabs.Items)
	}
	kit.ModalOverlay(c, tok, act.Translate("Close all active sessions?"), true, act.Tabs.CancelCloseAll, func() {
		ui.Box(c).Width(400).MaxWidthPercent(90).Children(func() {
			kit.HeroCard(c, tok, 22, 22, 14, func() {
				ui.Row(c).WidthPercent(100).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icons.SVG(icons.Alert)).Size(20, 20).TextColor(tok.ColorWarning)
					ui.Text(c, act.Translate("Close all active sessions?")).FontSize(styles.TextMD).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1)
				})
				ui.Text(c, fmt.Sprintf(act.Translate("You currently have %d open remote sessions. Closing this window will disconnect all of them."), count)).
					FontSize(styles.TextSM).TextColor(tok.ColorTextSecondary).LineHeight(1.45)
				ui.Row(c).WidthPercent(100).Gap(8).Justify(ui.End).Children(func() {
					kit.KeycapButton(c, tok, act.Translate("Cancel"), kit.ButtonOpts{Height: 34, ReduceMotion: reduceMotion}, act.Tabs.CancelCloseAll)
					kit.DangerButton(c, tok, act.Translate("Close all"), true, kit.ButtonOpts{Height: 34, ReduceMotion: reduceMotion}, act.Tabs.ConfirmCloseAll)
				})
			})
		})
	})
}

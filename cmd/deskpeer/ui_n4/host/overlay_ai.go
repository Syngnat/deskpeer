package host

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func registerHostPauseShortcut(c *ui.Context, st uibridge.HostState, act uibridge.Actions, nonDesktop bool) {
	if c == nil || !st.Active || nonDesktop || st.Disconnecting {
		return
	}
	c.OnWindowShortcut(ui.Ctrl|ui.Alt, ui.KeyP, func() {
		if c.ShortcutRepeated() {
			return
		}
		act.Host.TogglePause()
	})
}

func pauseButtonTooltip(st uibridge.HostState, act uibridge.Actions) string {
	if st.Paused {
		return act.Translate("Resume remote mouse & keyboard input (Ctrl+Alt+P)")
	}
	return act.Translate("Pause remote mouse & keyboard input (Ctrl+Alt+P)")
}

func aiMCPTitleAndTrail(st uibridge.HostState, act uibridge.Actions) (titlePrefix, trail string) {
	if st.Paused {
		titlePrefix = act.Translate("AI MCP input paused")
	} else {
		titlePrefix = act.Translate("AI MCP controlling")
	}
	trail = strings.TrimSpace(st.LatestAIActivity)
	if trail == "" {
		if st.Paused {
			trail = act.Translate("Remote AI mouse & keyboard paused · Press Ctrl+Alt+P to resume")
		} else {
			trail = act.Translate("End-to-end encrypted AI automation · Press Ctrl+Alt+P to pause input")
		}
	}
	return titlePrefix, trail
}

func aiMCPTone(st uibridge.HostState) styles.Tone {
	if st.Paused {
		return styles.ToneWarning
	}
	return styles.ToneDanger
}

func renderAIMCPPill(c *ui.Context, tok styles.Tokens, tone styles.Tone, act uibridge.Actions) {
	tp := styles.ResolveTone(tok, tone)
	el := ui.Row(c).
		Height(20).
		Padding(0, 8).
		Gap(5).
		Radius(styles.RadiusPill).
		AlignItems(ui.Center).
		Background(tp.BG).
		Border(1, tp.Border).
		Shrink(0)
	motion.ApplySurfaceTransition(el, false)
	el.Children(func() {
		ui.Box(c).Width(6).Height(6).Radius(styles.RadiusPill).Background(tp.Dot).Shrink(0)
		ui.Text(c, act.Translate("AI MCP")).FontSize(styles.TextXS).FontWeight(600).TextColor(tp.FG).SingleLine()
	})
}

func renderPauseControlButton(c *ui.Context, tok styles.Tokens, label string, st uibridge.HostState, act uibridge.Actions, height float32, reduceMotion bool) {
	opts := kit.ButtonOpts{
		Height:       height,
		Tooltip:      pauseButtonTooltip(st, act),
		Disabled:     st.Disconnecting,
		ReduceMotion: reduceMotion,
	}
	if st.Paused {
		kit.PrimaryButton(c, tok, label, opts, act.Host.TogglePause)
		return
	}
	kit.KeycapButton(c, tok, label, opts, act.Host.TogglePause)
}

func renderAIMCPActiveBanner(c *ui.Context, tok styles.Tokens, st uibridge.HostState, act uibridge.Actions, reduceMotion bool) {
	tone := aiMCPTone(st)
	tp := styles.ResolveTone(tok, tone)
	titlePrefix, trail := aiMCPTitleAndTrail(st, act)
	title := fmt.Sprintf("%s · %s · %s", titlePrefix, st.ControllerName, st.ElapsedLabel)

	ui.Row(c).WidthPercent(100).Justify(ui.Center).Padding(0, 20, 4, 20).Shrink(0).Children(func() {
		ui.Box(c).WidthPercent(100).MaxWidth(1160).Children(func() {
			el := ui.Row(c).
				WidthPercent(100).
				Padding(10, 14).
				Gap(10).
				Radius(styles.RadiusMD).
				Background(tp.BG).
				Border(1, tp.Border).
				AlignItems(ui.Center)
			motion.ApplySurfaceTransition(el, reduceMotion)
			el.Children(func() {
				ui.Icon(c, icons.SVG(icons.Cpu)).Size(float32(icons.SizeMD), float32(icons.SizeMD)).TextColor(tp.FG).Shrink(0)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Row(c).WidthPercent(100).Height(20).Gap(6).AlignItems(ui.Center).Children(func() {
						renderAIMCPPill(c, tok, tone, act)
						ui.Text(c, title).FontSize(styles.TextSM).FontWeight(600).TextColor(tp.FG).SingleLine().TruncateMiddle().Grow(1).MinWidth(0)
					})
					ui.Row(c).WidthPercent(100).Height(16).AlignItems(ui.Center).Children(func() {
						ui.Text(c, trail).FontSize(styles.TextXS).TextColor(tp.FG).SingleLine().TruncateMiddle().Grow(1).MinWidth(0)
					})
				})
				ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
					if st.TransportLabel != "" {
						kit.StatusPill(c, tok, act.Translate(st.TransportLabel), styles.ToneNeutral, false)
					}
					if st.OverlayHidden {
						kit.KeycapButton(c, tok, act.Translate("Show floating dock"), kit.ButtonOpts{
							Height:       30,
							ReduceMotion: reduceMotion,
						}, act.Host.RestoreOverlay)
					}
					pauseLbl := act.Translate("Pause input")
					if st.Paused {
						pauseLbl = act.Translate("Resume input")
					}
					renderPauseControlButton(c, tok, pauseLbl, st, act, 30, reduceMotion)
					kit.KeycapButton(c, tok, act.Translate("Send file…"), kit.ButtonOpts{
						Icon:         icons.FileUpload,
						Height:       30,
						Disabled:     st.Disconnecting,
						ReduceMotion: reduceMotion,
					}, act.Host.SendFile)
					kit.DangerButton(c, tok, act.Translate(st.DisconnectLabel), true, kit.ButtonOpts{
						Height:       30,
						Disabled:     st.Disconnecting,
						ReduceMotion: reduceMotion,
					}, act.Host.Disconnect)
				})
			})
		})
	})
}

func renderAIMCPFloatingHeader(c *ui.Context, tok styles.Tokens, st uibridge.HostState, act uibridge.Actions, statusText string) {
	tone := aiMCPTone(st)
	tp := styles.ResolveTone(tok, tone)
	overlayTitle, trail := aiMCPTitleAndTrail(st, act)
	trailColor := tok.ColorTextSecondary
	if st.Paused {
		trailColor = tp.FG
	}

	ui.Row(c).Grow(1).MinWidth(0).Gap(10).AlignItems(ui.Center).DragWindow().Children(func() {
		badge := ui.Column(c).Width(36).Height(36).Radius(styles.RadiusPill).Center().Shrink(0)
		badge.Background(tp.BG).Border(1, tp.Border).Children(func() {
			ui.Icon(c, icons.SVG(icons.Cpu)).Size(float32(icons.SizeMD), float32(icons.SizeMD)).TextColor(tp.FG)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row(c).WidthPercent(100).Height(20).Gap(6).AlignItems(ui.Center).Children(func() {
				renderAIMCPPill(c, tok, tone, act)
				ui.Text(c, overlayTitle).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary).SingleLine().TruncateMiddle().Grow(1).MinWidth(0)
			})
			ui.Row(c).WidthPercent(100).Height(15).AlignItems(ui.Center).Children(func() {
				ui.Text(c, statusText).FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).SingleLine().TruncateMiddle().Grow(1).MinWidth(0)
			})
			ui.Row(c).WidthPercent(100).Height(15).AlignItems(ui.Center).Children(func() {
				ui.Text(c, trail).FontSize(styles.TextXS).TextColor(trailColor).SingleLine().TruncateMiddle().Grow(1).MinWidth(0)
			})
		})
	})
}

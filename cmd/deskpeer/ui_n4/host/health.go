package host

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// RenderHealthBanner draws the global N4 warning strip when this PC's background host service is offline or degraded.
func RenderHealthBanner(c *ui.Context, tok styles.Tokens, st uibridge.HostHealthState, act uibridge.Actions, reduceMotion bool) {
	if !st.HasAlert() || !st.BannerVisible {
		return
	}
	title := act.Translate(st.Title)
	summary := act.Translate(st.Summary)

	ui.Row(c).Key("n4-host-health-banner").WidthPercent(100).Justify(ui.Center).Padding(0, 20, 4, 20).Shrink(0).Children(func() {
		ui.Box(c).WidthPercent(100).MaxWidth(1160).Children(func() {
			kit.Banner(c, tok, icons.Alert, title, summary, styles.ToneWarning, func() {
				if st.PrimaryActionLabel != "" {
					lbl := act.Translate(st.PrimaryActionLabel)
					if st.Busy {
						lbl = act.Translate("Working…")
					}
					kit.PrimaryButton(c, tok, lbl, kit.ButtonOpts{
						Height:       30,
						Disabled:     st.Busy,
						ReduceMotion: reduceMotion,
					}, act.HostHealth.PrimaryAction)
				}
				kit.KeycapButton(c, tok, act.Translate("Troubleshoot"), kit.ButtonOpts{
					Height:       30,
					ReduceMotion: reduceMotion,
				}, act.HostHealth.OpenGuide)
				if !st.Persistent {
					kit.IconKeycap(c, tok, icons.Close, act.Translate("Dismiss"), 28, false, false, reduceMotion, act.HostHealth.DismissBanner)
				}
			})
		})
	})
}

// RenderHealthTopPill draws a compact top-bar warning pill when the local host service is offline or degraded.
func RenderHealthTopPill(c *ui.Context, tok styles.Tokens, st uibridge.HostHealthState, act uibridge.Actions, reduceMotion bool) {
	if !st.HasAlert() {
		return
	}
	pillLabel := act.Translate("Host offline")
	if st.Degraded && !st.Offline {
		if st.Reason == "win_service_not_installed_degraded" {
			pillLabel = act.Translate("Service inactive")
		} else {
			pillLabel = act.Translate("Service stopped")
		}
	}
	kit.KeycapButton(c, tok, pillLabel, kit.ButtonOpts{
		Icon:         icons.Alert,
		Height:       30,
		ReduceMotion: reduceMotion,
	}, act.HostHealth.OpenGuide)
}

// RenderHealthGuideModal draws the step-by-step recovery guide dialog for an offline or degraded local host service.
func RenderHealthGuideModal(c *ui.Context, tok styles.Tokens, st uibridge.HostHealthState, act uibridge.Actions, reduceMotion bool) {
	if !st.GuideOpen {
		return
	}
	title := act.Translate(st.Title)
	summary := act.Translate(st.Summary)
	if !st.HasAlert() {
		title = act.Translate("Background host service is online")
		summary = act.Translate("This computer is connected to the signaling server and ready for incoming remote control.")
	}

	kit.ModalOverlay(c, tok, title, true, act.HostHealth.CloseGuide, func() {
		ui.Box(c).Width(520).MaxWidthPercent(92).Children(func() {
			kit.HeroCard(c, tok, 22, 22, 14, func() {
				tone := styles.ToneSuccess
				pillText := act.Translate("Host online")
				if st.Offline {
					tone = styles.ToneWarning
					pillText = act.Translate("Host offline")
				} else if st.Degraded {
					tone = styles.ToneWarning
					if st.Reason == "win_service_not_installed_degraded" {
						pillText = act.Translate("Service inactive")
					} else {
						pillText = act.Translate("Service stopped")
					}
				}
				ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(10).Children(func() {
					ui.Text(c, title).FontSize(styles.TextLG).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1)
					kit.StatusPill(c, tok, pillText, tone, true)
				})
				ui.Text(c, summary).FontSize(styles.TextSM).TextColor(tok.ColorTextSecondary).LineHeight(1.45)

				if st.HasAlert() && st.Detail != "" {
					well := ui.Column(c).WidthPercent(100).Padding(10, 12).Radius(styles.RadiusMD)
					styles.ApplySurface(well, tok, styles.SurfaceGroove, false, false).Children(func() {
						ui.Text(c, act.Translate(st.Detail)).FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).LineHeight(1.45)
					})
				}

				if st.HasAlert() && len(st.Steps) > 0 {
					ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
						ui.Text(c, act.Translate("How to resolve")).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary)
						for i, step := range st.Steps {
							ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Start).Children(func() {
								ui.Text(c, fmt.Sprintf("%d.", i+1)).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary).Shrink(0)
								ui.Text(c, act.Translate(step)).FontSize(styles.TextSM).TextColor(tok.ColorTextSecondary).LineHeight(1.45).Grow(1)
							})
						}
					})
				}

				if st.LogPath != "" {
					well := ui.Column(c).WidthPercent(100).Padding(8, 12).Radius(styles.RadiusMD).Gap(2)
					styles.ApplySurface(well, tok, styles.SurfaceGroove, false, false).Children(func() {
						ui.Text(c, act.Translate("Host log file")).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextMuted)
						ui.Text(c, st.LogPath).FontSize(styles.TextXS).TextColor(tok.ColorTextPrimary).SingleLine().TruncateMiddle()
					})
				}

				ui.Row(c).WidthPercent(100).Gap(8).Wrap().Justify(ui.End).AlignItems(ui.Center).Children(func() {
					if st.ShowMacPerms {
						kit.KeycapButton(c, tok, act.Translate("Check Permissions"), kit.ButtonOpts{
							Height:       34,
							ReduceMotion: reduceMotion,
						}, func() {
							act.HostHealth.CloseGuide()
							act.HostHealth.OpenMacPerms()
						})
					}
					if st.LogPath != "" && st.SecondaryActionLabel != "Open Log Folder" {
						kit.KeycapButton(c, tok, act.Translate("Open Log Folder"), kit.ButtonOpts{
							Icon:         icons.Folder,
							Height:       34,
							ReduceMotion: reduceMotion,
						}, act.HostHealth.OpenLogFolder)
					}
					if st.HasAlert() && st.SecondaryActionLabel != "" {
						kit.KeycapButton(c, tok, act.Translate(st.SecondaryActionLabel), kit.ButtonOpts{
							Height:       34,
							Disabled:     st.Busy,
							ReduceMotion: reduceMotion,
						}, act.HostHealth.SecondaryAction)
					}
					if st.HasAlert() && st.PrimaryActionLabel != "" {
						lbl := act.Translate(st.PrimaryActionLabel)
						if st.Busy {
							lbl = act.Translate("Working…")
						}
						kit.PrimaryButton(c, tok, lbl, kit.ButtonOpts{
							Height:       34,
							Disabled:     st.Busy,
							ReduceMotion: reduceMotion,
						}, act.HostHealth.PrimaryAction)
					}
					kit.KeycapButton(c, tok, act.Translate("Close"), kit.ButtonOpts{
						Height:       34,
						ReduceMotion: reduceMotion,
					}, act.HostHealth.CloseGuide)
				})
			})
		})
	})
}

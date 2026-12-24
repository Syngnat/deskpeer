package devices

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

func renderCarouselView(c *ui.Context, tok styles.Tokens, st uibridge.AppState, act uibridge.Actions, reduceMotion bool) {
	activeIdx := activeDeviceIndex(st.Devices, st.SelectedDeviceID)

	ui.Column(c).WidthPercent(100).Grow(1).MinHeight(0).Padding(0, 20).Children(func() {
		kit.DeviceCarousel(c, tok, len(st.Devices), activeIdx, reduceMotion, func(next int) {
			if next >= 0 && next < len(st.Devices) {
				act.SelectDevice(st.Devices[next].ID)
			}
		}, func(idx int, pose motion.CarouselSlotPose) {
			dev := st.Devices[idx]
			if pose.Role == motion.SlotCenterHero {
				renderCenterHeroCard(c, tok, st, dev, act, reduceMotion)
			} else {
				renderWingCard(c, tok, dev, pose, act, reduceMotion)
			}
		})
	})
}

func renderCenterHeroCard(c *ui.Context, tok styles.Tokens, st uibridge.AppState, dev uibridge.DeviceSummary, act uibridge.Actions, reduceMotion bool) {
	kit.HeroCard(c, tok, 16, 16, 12, func() {
		statusLbl := act.Translate("Offline")
		if dev.ActiveSessionCount > 0 {
			statusLbl = fmt.Sprintf("%s (%d)", act.Translate("Live"), dev.ActiveSessionCount)
		} else if dev.Online {
			statusLbl = act.Translate("Online")
			if st.Signal.RTTMs > 0 {
				statusLbl = fmt.Sprintf("%s · %dms", statusLbl, st.Signal.RTTMs)
			}
		}
		specLbl := formatPlatformSpec(dev)
		kit.DevicePreviewStage(c, tok, kit.DevicePreviewOpts{
			Bitmap:      dev.Preview,
			Height:      164,
			Online:      dev.Online,
			StatusLabel: statusLbl,
			SpecLabel:   specLbl,
			Platform:    strings.ToUpper(dev.Platform),
			Caption:     dev.LastIP,
		})

		// Recessed 3-column telemetry strip (P2P / TURN status lives once in the global TopBar)
		if dev.IsWoLRelay {
			kit.TelemetryStrip(c, tok, []kit.KVItem{
				{Label: act.Translate("Platform"), Value: displayPlatform(dev.Platform)},
				{Label: act.Translate("Role"), Value: act.Translate("WoL Gateway")},
				{Label: act.Translate("Group"), Value: nonEmpty(dev.Group, act.Translate("Default"))},
			})
		} else {
			codecLbl := strings.ToUpper(strings.TrimSpace(dev.PreferredCodec))
			if codecLbl == "" {
				codecLbl = "AUTO"
			}
			kit.TelemetryStrip(c, tok, []kit.KVItem{
				{Label: act.Translate("Platform"), Value: displayPlatform(dev.Platform)},
				{Label: act.Translate("Codec"), Value: codecLbl},
				{Label: act.Translate("Policy"), Value: displayAuthPolicy(dev.AuthPolicy, act)},
			})
		}

		// Identity & favorite / code header
		ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
					ui.Text(c, dev.Name).FontSize(styles.TextLG).FontWeight(600).TextColor(tok.ColorTextPrimary).SingleLine().TruncateMiddle()
					if dev.IsLocal {
						kit.StatusPill(c, tok, act.Translate("This PC"), styles.ToneAccent, false)
					} else if dev.IsExternal {
						extLbl := act.Translate("External")
						if dev.GrantMode == "trusted" {
							extLbl = act.Translate("External · Direct")
						}
						kit.StatusPill(c, tok, extLbl, styles.ToneNeutral, false)
					} else if dev.IsWoLRelay {
						kit.StatusPill(c, tok, act.Translate("WoL Gateway"), styles.ToneAccent, false)
					} else if dev.Group != "" {
						kit.StatusPill(c, tok, dev.Group, styles.ToneNeutral, false)
					}
					if upLbl, upTone, showUp := deviceUpdatePillVisual(dev, act); showUp {
						kit.StatusPill(c, tok, upLbl, upTone, isUpdatePhaseInFlight(dev.UpdatePhase))
					}
				})
				meta := dev.LastSeenLabel
				if dev.AppVersion != "" {
					meta = fmt.Sprintf("v%s · %s", dev.AppVersion, meta)
				}
				if dev.DeviceCode != "" {
					meta = fmt.Sprintf("%s · %s", dev.DeviceCode, meta)
				}
				ui.Text(c, meta).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine().TruncateMiddle()
			})

			favIc := icons.Star
			if dev.Favorite {
				favIc = icons.StarFilled
			}
			kit.IconKeycap(c, tok, favIc, act.Translate("Favorite"), 32, false, dev.Favorite, reduceMotion, func() {
				act.ToggleFavoriteDevice(dev.ID)
			})
			if !dev.IsLocal && dev.Controllable && !dev.IsWoLRelay {
				pfLbl := act.Translate("Port forwarding")
				if dev.ActivePortForwards > 0 {
					pfLbl = fmt.Sprintf("%s (%d)", pfLbl, dev.ActivePortForwards)
				}
				kit.KeycapButton(c, tok, pfLbl, kit.ButtonOpts{
					Icon:         icons.PortForward,
					Height:       32,
					ReduceMotion: reduceMotion,
				}, func() {
					act.PortForward.OpenForDevice(dev.ID)
				})
			}
			if dev.Controllable && !dev.Online && dev.WakeMAC != "" {
				kit.IconKeycap(c, tok, icons.Power, act.Translate("Wake-on-LAN"), 32, false, false, reduceMotion, func() {
					act.WakeDevice(dev.ID)
				})
			}
			kit.IconKeycap(c, tok, icons.Trash, act.Translate("Remove device"), 32, false, false, reduceMotion, func() {
				act.RequestDeleteDevice(dev.ID)
			})
		})

		if !dev.IsLocal && dev.Controllable {
			renderInspectorRemoteUpdateStrip(c, tok, st, dev, act, reduceMotion)
			kit.SegmentedGrooveDense(c, tok, sessionModeItems(act), st.Connect.SessionKind, true, true, reduceMotion, act.SetSessionKind)
		}

		if dev.IsWoLRelay {
			renderInspectorRemoteUpdateStrip(c, tok, st, dev, act, reduceMotion)
			kit.Groove(c, tok, 10, 12, 4, styles.RadiusMD, func() {
				ui.Text(c, act.Translate("Wake-on-LAN relay node for remote LAN wake")).
					FontSize(styles.TextSM).TextColor(tok.ColorTextSecondary).LineHeight(1.45)
			})
			return
		}

		// Bottom Action Row: Transport (P2P / TURN) + Primary Obsidian CTA.
		// Same-account devices connect directly via SessionModeTrusted without an unattended PIN.
		ui.Row(c).WidthPercent(100).Gap(10).AlignItems(ui.Center).Children(func() {
			turnIdx := 0
			if st.Signal.ForceTURN {
				turnIdx = 1
			}
			kit.SegmentedGroove(c, tok, []kit.SegmentItem{
				{Label: "P2P"},
				{Label: "TURN"},
			}, turnIdx, false, false, reduceMotion, func(idx int) {
				act.SetForceTURN(idx == 1)
			})

			canConnect := dev.Online && dev.Controllable && !dev.IsLocal && !st.Busy
			ctaLabel := connectCTALabel(st, dev, act)
			ui.Box(c).Grow(1).Children(func() {
				kit.PrimaryButton(c, tok, ctaLabel, kit.ButtonOpts{
					Icon:         icons.Play,
					Height:       38,
					Radius:       styles.RadiusMD,
					Disabled:     !canConnect,
					FullWidth:    true,
					ReduceMotion: reduceMotion,
				}, func() {
					act.ConnectDevice(dev.ID)
				})
			})
		})
	}).Fill()
}

func renderWingCard(c *ui.Context, tok styles.Tokens, dev uibridge.DeviceSummary, pose motion.CarouselSlotPose, act uibridge.Actions, reduceMotion bool) {
	compact := pose.Role == motion.SlotRearLeft || pose.Role == motion.SlotRearRight
	btn := ui.ButtonBase(c).
		Label(dev.Name).
		Fill().
		Radius(styles.RadiusXL).
		Padding(14).
		Gap(10)
	motion.ApplyPressScale(btn, btn.Pressed(), reduceMotion)
	motion.ApplySurfaceTransition(btn, reduceMotion)
	styles.ApplySurface(btn, tok, styles.SurfaceRaised, btn.Hovered(), false).Children(func() {
		ui.Column(c).Fill().Gap(10).Children(func() {
			previewH := float32(190)
			if compact {
				previewH = 152
			}
			statusLbl := act.Translate("Offline")
			if dev.Online {
				statusLbl = act.Translate("Online")
			}
			kit.DevicePreviewStage(c, tok, kit.DevicePreviewOpts{
				Bitmap:      dev.Preview,
				Height:      previewH,
				Online:      dev.Online,
				StatusLabel: statusLbl,
				SpecLabel:   displayPlatform(dev.Platform),
				Platform:    strings.ToUpper(dev.Platform),
				Compact:     true,
			})
			ui.Column(c).WidthPercent(100).Gap(4).Children(func() {
				ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, dev.Name).FontSize(styles.TextMD).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1).SingleLine().TruncateMiddle()
					tone := styles.ToneNeutral
					lbl := act.Translate("Offline")
					if dev.Online {
						tone = styles.ToneSuccess
						lbl = act.Translate("Ready")
						if !dev.Controllable {
							lbl = act.Translate("Online")
						}
					}
					kit.StatusPill(c, tok, lbl, tone, true)
				})
				sub := displayPlatform(dev.Platform)
				if dev.Group != "" {
					sub += " · " + dev.Group
				}
				ui.Text(c, sub).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine().TruncateMiddle()
			})
			ui.Box(c).Grow(1)
			ui.Text(c, act.Translate("Click to focus")).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextSecondary)
		})
	})
	if btn.Clicked() {
		act.SelectDevice(dev.ID)
	}
}

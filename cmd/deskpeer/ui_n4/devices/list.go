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

func renderListView(c *ui.Context, tok styles.Tokens, st uibridge.AppState, act uibridge.Actions, reduceMotion bool) {
	selectedIdx := activeDeviceIndex(st.Devices, st.SelectedDeviceID)
	selected := st.Devices[selectedIdx]

	ui.Row(c).WidthPercent(100).Grow(1).MinHeight(0).Justify(ui.Center).Padding(4, 20, 4, 20).Children(func() {
		ui.Row(c).WidthPercent(100).MaxWidth(1160).HeightPercent(100).Gap(18).Children(func() {
			// Left Master Ledger Card
			ui.Column(c).Grow(1).MinWidth(0).HeightPercent(100).Children(func() {
				kit.Card(c, tok, 16, 16, 12, func() {
					ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Text(c, act.Translate("Device ledger")).FontSize(styles.TextMD).FontWeight(600).TextColor(tok.ColorTextPrimary)
						kit.StatusPill(c, tok, fmt.Sprintf("%d/%d %s", st.OnlineDeviceCount, len(st.Devices), act.Translate("online")), styles.ToneSuccess, true)
						ui.Box(c).Grow(1)
						sortIdx := 0
						if st.Connect.SortByName {
							sortIdx = 1
						}
						kit.SegmentedGroove(c, tok, []kit.SegmentItem{
							{Label: act.Translate("Status")},
							{Label: act.Translate("Name")},
						}, sortIdx, false, false, reduceMotion, func(i int) {
							if (i == 1) != st.Connect.SortByName {
								act.ToggleSortByName()
							}
						})
					})

					ui.Scroll(c).Grow(1).WidthPercent(100).MinHeight(0).Children(func() {
						ui.Column(c).WidthPercent(100).Gap(8).Padding(2, 2, 4, 2).Children(func() {
							for _, dev := range st.Devices {
								d := dev
								kit.ListRow(c, tok, d.Name, d.ID == selected.ID, func() {
									act.SelectDevice(d.ID)
								}, func() {
									iconKind := platformIcon(d.Platform)
									badge := ui.Column(c).Width(36).Height(36).Radius(styles.RadiusSM).Center().Shrink(0)
									surf := styles.SurfaceKeycap
									icCol := tok.ColorTextSecondary
									if d.ID == selected.ID {
										surf = styles.SurfacePrimary
										icCol = tok.ColorTextOnPrimary
									}
									styles.ApplySurface(badge, tok, surf, false, false).Children(func() {
										ui.Icon(c, icons.SVG(iconKind)).Size(float32(icons.SizeMD), float32(icons.SizeMD)).TextColor(icCol)
									})

									ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
										ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
											ui.Text(c, d.Name).FontSize(styles.TextBase).FontWeight(600).TextColor(tok.ColorTextPrimary).SingleLine().TruncateMiddle()
											if d.IsExternal {
												kit.StatusPill(c, tok, act.Translate("External"), styles.ToneNeutral, false)
											} else if d.IsWoLRelay {
												kit.StatusPill(c, tok, act.Translate("WoL Gateway"), styles.ToneAccent, false)
											} else if d.Group != "" {
												kit.StatusPill(c, tok, d.Group, styles.ToneNeutral, false)
											}
											if d.Favorite {
												ui.Icon(c, icons.SVG(icons.StarFilled)).Size(float32(icons.SizeXS), float32(icons.SizeXS)).TextColor(tok.ColorWarning)
											}
										})
										sub := fmt.Sprintf("%s · %s", displayPlatform(d.Platform), d.LastSeenLabel)
										if d.AppVersion != "" {
											sub = fmt.Sprintf("v%s · %s", d.AppVersion, sub)
										}
										if d.DeviceCode != "" {
											sub = fmt.Sprintf("%s · %s", d.DeviceCode, sub)
										}
										ui.Text(c, sub).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine().TruncateMiddle()
									})

									if upLbl, upTone, showUp := deviceUpdatePillVisual(d, act); showUp {
										kit.StatusPill(c, tok, upLbl, upTone, isUpdatePhaseInFlight(d.UpdatePhase))
									}
									tone := styles.ToneNeutral
									lbl := act.Translate("Offline")
									if d.ActiveSessionCount > 0 {
										tone = styles.ToneAccent
										lbl = fmt.Sprintf("%s (%d)", act.Translate("Live"), d.ActiveSessionCount)
									} else if d.Online {
										tone = styles.ToneSuccess
										lbl = act.Translate("Online")
									}
									kit.StatusPill(c, tok, lbl, tone, true)
									ui.Icon(c, icons.SVG(icons.ChevronRight)).Size(float32(icons.SizeSM), float32(icons.SizeSM)).TextColor(tok.ColorTextMuted)
								})
							}
						})
					})
				}).Fill()
			})

			// Right Inspector Card (matching D02 440px detail panel with smooth crossfade on selection)
			inspWrap := ui.Column(c).Width(430).Shrink(0).HeightPercent(100)
			motion.ApplyPageTransition(inspWrap, "inspector:"+selected.ID, reduceMotion).Children(func() {
				renderDeviceInspector(c, tok, st, selected, act, reduceMotion)
			})
		})
	})
}

func renderDeviceInspector(c *ui.Context, tok styles.Tokens, st uibridge.AppState, dev uibridge.DeviceSummary, act uibridge.Actions, reduceMotion bool) {
	kit.HeroCard(c, tok, 18, 18, 12, func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, dev.Name).FontSize(styles.TextLG).FontWeight(600).TextColor(tok.ColorTextPrimary).SingleLine().TruncateMiddle()
					tone := styles.ToneNeutral
					lbl := act.Translate("Offline")
					if dev.ActiveSessionCount > 0 {
						tone = styles.ToneAccent
						lbl = fmt.Sprintf("%s (%d)", act.Translate("Live"), dev.ActiveSessionCount)
					} else if dev.Online {
						tone = styles.ToneSuccess
						lbl = act.Translate("Online")
					}
					kit.StatusPill(c, tok, lbl, tone, true)
				})
				ui.Text(c, formatPlatformSpec(dev)).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine()
			})

			favIc := icons.Star
			if dev.Favorite {
				favIc = icons.StarFilled
			}
			kit.IconKeycap(c, tok, favIc, act.Translate("Favorite"), 32, false, dev.Favorite, reduceMotion, func() {
				act.ToggleFavoriteDevice(dev.ID)
			})
			kit.IconKeycap(c, tok, icons.Sliders, act.Translate("Edit metadata"), 32, false, st.Connect.InspectorEditing, reduceMotion, func() {
				if st.Connect.InspectorEditing {
					act.CancelEditInspector()
				} else {
					act.StartEditInspector(dev.ID)
				}
			})
			kit.IconKeycap(c, tok, icons.Trash, act.Translate("Remove device"), 32, false, false, reduceMotion, func() {
				act.RequestDeleteDevice(dev.ID)
			})
		})

		kit.DevicePreviewStage(c, tok, kit.DevicePreviewOpts{
			Bitmap:      dev.Preview,
			Height:      182,
			Online:      dev.Online,
			StatusLabel: dev.LastSeenLabel,
			SpecLabel:   displayPlatform(dev.Platform),
			Platform:    strings.ToUpper(dev.Platform),
			Caption:     dev.LastIP,
		})

		if st.Connect.InspectorEditing {
			renderInspectorEditForm(c, tok, st, dev, act, reduceMotion)
			return
		}

		if dev.IsWoLRelay {
			kit.Groove(c, tok, 10, 12, 8, styles.RadiusMD, func() {
				ui.Row(c).WidthPercent(100).Gap(10).Children(func() {
					inspectorField(c, tok, act.Translate("Role"), act.Translate("WoL Gateway"))
					inspectorField(c, tok, act.Translate("Version"), formatDeviceVersionField(dev, act))
				})
				kit.Divider(c, tok)
				ui.Text(c, act.Translate("Wake-on-LAN relay node for remote LAN wake")).
					FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).LineHeight(1.45)
			})
			renderInspectorRemoteUpdateStrip(c, tok, st, dev, act, reduceMotion)
			ui.Box(c).Grow(1)
			return
		}

		kit.Groove(c, tok, 10, 12, 8, styles.RadiusMD, func() {
			ui.Row(c).WidthPercent(100).Gap(10).Children(func() {
				inspectorField(c, tok, act.Translate("Device code"), nonEmpty(dev.DeviceCode, "—"))
				inspectorField(c, tok, act.Translate("Policy"), displayAuthPolicy(dev.AuthPolicy, act))
			})
			kit.Divider(c, tok)
			ui.Row(c).WidthPercent(100).Gap(10).Children(func() {
				inspectorField(c, tok, act.Translate("Group"), nonEmpty(dev.Group, act.Translate("Default")))
				inspectorField(c, tok, act.Translate("Version"), formatDeviceVersionField(dev, act))
			})
		})

		renderInspectorRemoteUpdateStrip(c, tok, st, dev, act, reduceMotion)

		ui.Box(c).Grow(1)

		renderDeviceInspectorConnectControls(c, tok, st, dev, act, reduceMotion)
	}).Fill()
}

func renderDeviceInspectorConnectControls(c *ui.Context, tok styles.Tokens, st uibridge.AppState, dev uibridge.DeviceSummary, act uibridge.Actions, reduceMotion bool) {
	if !dev.IsLocal && dev.Controllable {
		kit.SegmentedGrooveDense(c, tok, sessionModeItems(act), st.Connect.SessionKind, true, true, reduceMotion, act.SetSessionKind)
	}

	ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
		turnIdx := 0
		if st.Signal.ForceTURN {
			turnIdx = 1
		}
		kit.SegmentedGroove(c, tok, []kit.SegmentItem{
			{Label: "P2P"},
			{Label: "TURN"},
		}, turnIdx, false, false, reduceMotion, func(i int) {
			act.SetForceTURN(i == 1)
		})
		ui.Box(c).Grow(1)
		if !dev.IsLocal && dev.Controllable && !dev.IsWoLRelay {
			pfLbl := act.Translate("Port forwarding")
			if dev.ActivePortForwards > 0 {
				pfLbl = fmt.Sprintf("%s (%d)", pfLbl, dev.ActivePortForwards)
			}
			kit.KeycapButton(c, tok, pfLbl, kit.ButtonOpts{
				Icon:         icons.PortForward,
				Height:       36,
				ReduceMotion: reduceMotion,
			}, func() {
				act.PortForward.OpenForDevice(dev.ID)
			})
		}
		if dev.Controllable && !dev.Online && dev.WakeMAC != "" {
			kit.KeycapButton(c, tok, act.Translate("Wake PC"), kit.ButtonOpts{
				Icon:         icons.Power,
				Height:       36,
				ReduceMotion: reduceMotion,
			}, func() {
				act.WakeDevice(dev.ID)
			})
		} else if dev.DeviceCode != "" {
			kit.KeycapButton(c, tok, act.Translate("Copy code"), kit.ButtonOpts{
				Icon:         icons.Copy,
				Height:       36,
				ReduceMotion: reduceMotion,
			}, func() {
				act.CopyDeviceCode(dev.DeviceCode)
			})
		}
	})

	canConnect := dev.Online && dev.Controllable && !dev.IsLocal && !st.Busy
	ctaLabel := connectCTALabel(st, dev, act)
	kit.PrimaryButton(c, tok, ctaLabel, kit.ButtonOpts{
		Icon:         icons.Play,
		Height:       40,
		Radius:       styles.RadiusMD,
		Disabled:     !canConnect,
		FullWidth:    true,
		ReduceMotion: reduceMotion,
	}, func() {
		act.ConnectDevice(dev.ID)
	})
}

func inspectorField(c *ui.Context, tok styles.Tokens, label, value string) {
	ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
		ui.Text(c, label).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextMuted).SingleLine()
		ui.Text(c, value).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary).SingleLine().TruncateMiddle()
	})
}

func sessionModeItems(act uibridge.Actions) []kit.SegmentItem {
	item := func(fullKey, shortEN string, icon icons.Name) kit.SegmentItem {
		full := act.Translate(fullKey)
		lbl := full
		if lbl == fullKey {
			lbl = shortEN
		}
		return kit.SegmentItem{
			Label:     lbl,
			A11yLabel: full,
			Tooltip:   full,
			Icon:      icon,
		}
	}
	return []kit.SegmentItem{
		item("Remote Desktop", "Desktop", icons.Monitor),
		item("Agent CLI", "Agent CLI", icons.Cpu),
		item("Remote Shell", "Shell", icons.Terminal),
		item("File Transfer", "Files", icons.Folder),
	}
}

func connectCTALabel(st uibridge.AppState, dev uibridge.DeviceSummary, act uibridge.Actions) string {
	if dev.IsWoLRelay {
		return act.Translate("WoL Gateway")
	}
	if dev.IsLocal {
		return act.Translate("Local device")
	}
	if !dev.Online {
		return act.Translate("Offline")
	}
	if !dev.Controllable {
		return act.Translate("Phone / tablet remote control is not supported yet")
	}
	if st.Busy {
		return act.Translate("Connecting…")
	}
	switch st.Connect.SessionKind {
	case 1:
		return act.Translate("Connect Agent CLI")
	case 2:
		return act.Translate("Connect Remote Shell")
	case 3:
		return act.Translate("Connect File Transfer")
	default:
		return act.Translate("Connect now")
	}
}

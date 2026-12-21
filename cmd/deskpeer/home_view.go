package main

import (
	"fmt"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
)

func (a *app) devicesView(c *ui.Context, p palette) {
	ui.Column(c).Fill().Background(p.WindowBG).Children(func() {
		windowTitleBar(c, a, p, workspaceLabel(a.activeNav), nil)
		ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)
		a.hostSessionBanner(c, p)
		a.localHostHealthBanner(c, p)
		a.postGuestAddBanner(c, p)

		stage := ui.Row(c).Grow(1).WidthPercent(100).MinHeight(0)
		motion.ApplyPageTransition(stage, a.activeNav, reduceMotion12T(c)).Children(func() {
			switch a.activeNav {
			case navFleet:
				a.fleetMatrixView(c, p)
			case navQuickConnect:
				a.quickConnectView(c, p)
			case navLocalHost:
				a.localHostView(c, p)
			case navSettings:
				a.settingsView(c, p)
			default:
				a.workbenchView(c, p)
			}
		})

		a.bottomTelemetryBar(c, p)
	})
}

func (a *app) guestView(c *ui.Context, p palette) {
	ui.Column(c).Fill().Background(p.WindowBG).Children(func() {
		windowTitleBar(c, a, p, workspaceNavLabel(true, a.activeNav), nil)
		ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)
		a.hostSessionBanner(c, p)
		a.localHostHealthBanner(c, p)
		a.postGuestAddBanner(c, p)

		stage := ui.Row(c).Grow(1).WidthPercent(100).MinHeight(0)
		motion.ApplyPageTransition(stage, a.activeNav, reduceMotion12T(c)).Children(func() {
			switch a.activeNav {
			case navQuickConnect:
				a.quickConnectView(c, p)
			case navLocalHost:
				a.localHostView(c, p)
			case navSettings:
				a.settingsView(c, p)
			default:
				a.signInWorkspace(c, p)
			}
		})

		a.bottomTelemetryBar(c, p)
	})
}

func (a *app) filteredWorkbenchDevices() []client.Device {
	allVisible := a.visibleDevices()
	remote, _ := splitRemoteAndLocal(allVisible, a.isLocalDevice)
	filtered := filterDevices(remote, a.deviceQuery)
	out := make([]client.Device, 0, len(filtered))
	for _, d := range filtered {
		if a.fleetStatusFilter == 1 && !d.Online {
			continue
		}
		if a.fleetStatusFilter == 2 && !d.Favorite {
			continue
		}
		out = append(out, d)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if a.deviceSortByName {
			return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
		}
		if out[i].Favorite != out[j].Favorite {
			return out[i].Favorite
		}
		if out[i].Online != out[j].Online {
			return out[i].Online
		}
		return out[i].LastSeenAt > out[j].LastSeenAt
	})
	return out
}

// workbenchView implements D01: 12T 3-Column Optical Jumper Workbench.
func (a *app) workbenchView(c *ui.Context, p palette) {
	allRemote, _ := splitRemoteAndLocal(a.visibleDevices(), a.isLocalDevice)
	remote := a.filteredWorkbenchDevices()
	selectedDev, hasSelected := selectedRemoteDevice(remote, a.selected)
	if !hasSelected {
		selectedDev, hasSelected = selectedRemoteDevice(allRemote, a.selected)
	}
	onlineCount := 0
	favCount := 0
	for _, d := range allRemote {
		if d.Favorite {
			favCount++
		}
		if isWoLRelayDevice(d) {
			continue
		}
		if d.Online {
			onlineCount++
		}
	}

	leftWidth := float32(304)
	corridorWidth := float32(64)
	if w, _ := c.Size(); w > 0 && w < 1140 {
		leftWidth = 276
		corridorWidth = 48
	}

	// Reset hover when not hovering left column
	hoveredNow := ""

	ui.Row(c).Fill().Background(p.WindowBG).Children(func() {
		// LEFT COLUMN: Fleet Header + Compact Search + Dense Fleet List
		ui.Column(c).
			Width(leftWidth).
			HeightPercent(100).
			Shrink(0).
			Background(p.SidebarBG).
			Border(1, p.Border).
			Children(func() {
				// 1. Fleet Header + Compact Search + Filter Chips
				ui.Column(c).WidthPercent(100).Padding(8, 10).Gap(6).Children(func() {
					ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(6).Children(func() {
						ui.Box(c).Width(6).Height(6).Radius(3).Background(p.Accent)
						tText(c, "Remote Devices").FontSize(11.5).FontWeight(700).TextColor(p.Text)
						ui.Box(c).Grow(1)
						ui.Text(c, trf("%d online / %d", onlineCount, len(allRemote))).FontSize(10).FontWeight(600).TextColor(p.TextMuted)
					})

					autoFocus := a.searchFocusRequested
					a.searchFocusRequested = false
					ui.Row(c).WidthPercent(100).Gap(5).AlignItems(ui.Center).Children(func() {
						craftedSearchFieldFocus(c, p, &a.deviceQuery, "Search devices", "Search devices…", autoFocus).Grow(1).Height(29)
						sortBtnLabel := "Name"
						if !a.deviceSortByName {
							sortBtnLabel = "Recent first"
						}
						headerIconButton(c, p, sortSVG, sortBtnLabel, func() {
							a.deviceSortByName = !a.deviceSortByName
						})
						headerIconButton(c, p, icons.SVG(icons.Plus), "Add external device", a.openAddExternalModal)
					})

					ui.Row(c).WidthPercent(100).Gap(4).AlignItems(ui.Center).Children(func() {
						filterChip(c, p, fmt.Sprintf("%s %d", tr("All"), len(allRemote)), a.fleetStatusFilter == 0, func() { a.fleetStatusFilter = 0 }).Padding(0, 8).Height(23)
						filterChip(c, p, fmt.Sprintf("%s %d", tr("Online"), onlineCount), a.fleetStatusFilter == 1, func() { a.fleetStatusFilter = 1 }).Padding(0, 8).Height(23)
						filterChip(c, p, fmt.Sprintf("%s %d", tr("Favorites"), favCount), a.fleetStatusFilter == 2, func() { a.fleetStatusFilter = 2 }).Padding(0, 8).Height(23)
					})
				})
				ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)

				// 3. Scrollable Dense Device Rail (tracks fleetScroll & hoveredDeviceID)
				scroll := ui.Scroll(c).Grow(1).WidthPercent(100).TrackScroll(&a.fleetScroll)
				scroll.Children(func() {
					ui.Column(c).WidthPercent(100).Gap(0).Children(func() {
						if len(remote) == 0 {
							return
						}
						for _, d := range remote {
							isSel := d.ID == selectedDev.ID
							useTURN := a.transportMode == 1
							if liveList := a.sessionsForDevice(d.ID); len(liveList) > 0 {
								useTURN = liveList[0].forceRelay
							}
							row := a.workbenchDeviceCard(c, p, d, isSel, useTURN, a.signalRTTMs)
							if row.Hovered() {
								hoveredNow = d.ID
							}
							if row.Clicked() {
								a.selected = d.ID
								a.expandedDeviceID = ""
								a.unattendedPassword = ""
								a.sessionAuthErr = ""
							}
							if row.DoubleClicked() {
								a.connectWorkbenchDevice(d)
							}
						}
					})
				})
				a.hoveredDeviceID = hoveredNow

				// 4. Bottom Rail Footer
				ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)
				ui.Row(c).WidthPercent(100).Height(28).Padding(0, 10).AlignItems(ui.Center).Children(func() {
					startIdx := 0
					if len(remote) > 0 {
						startIdx = 1
					}
					ui.Text(c, trf("Showing %d–%d / %d", startIdx, len(remote), len(allRemote))).FontSize(10).TextColor(p.TextMuted)
					ui.Box(c).Grow(1)
					headerIconButton(c, p, refreshSVG, "Refresh", a.refreshDevices)
				})
			})

		// CENTER COLUMN: Compact Native GPU Optical Corridor (only when a remote device is present/selected)
		rightLeftPad := float32(0)
		if hasSelected {
			a.opticalCorridor(c, p, corridorWidth)
		} else {
			rightLeftPad = 10
		}

		// RIGHT COLUMN: Edge-to-Edge Full-Height Target Stage (Stitch D01)
		ui.Column(c).Grow(1).HeightPercent(100).MinWidth(0).Padding(8, 10, 8, rightLeftPad).Children(func() {
			if a.err != "" && a.err != a.sessionAuthErr {
				errorBanner(c, p, "", a.err)
				ui.Box(c).Height(8)
			}
			a.renderWorkbenchRemoteUpdateBanner(c, p)
			if !hasSelected {
				ui.Column(c).Fill().Center().Padding(12).Children(func() {
					if len(allRemote) == 0 {
						deviceEmptyCard(c, a, p)
					} else {
						ui.Column(c).WidthPercent(100).MaxWidth(420).Children(func() {
							filteredEmptyCard(c, a, p)
						})
					}
				})
				return
			}
			a.workbenchTargetStage(c, p, selectedDev)
		})
	})
	a.confirmDeleteDeviceModal(c, p)
}

func (a *app) workbenchMobileStage(c *ui.Context, p palette, device client.Device) {
	ui.Column(c).
		Fill().
		Background(p.CardBG).
		Border(1, p.Border).
		Radius(10).
		Clip().
		Children(func() {
			ui.Row(c).WidthPercent(100).Height(48).Padding(0, 12).Gap(8).AlignItems(ui.Center).Background(p.CardBG).Shrink(0).Children(func() {
				dot := p.TextMuted
				if device.Online {
					dot = p.Success
				}
				ui.Box(c).Width(8).Height(8).Radius(4).Background(dot).Shrink(0)
				ui.Column(c).Gap(1).MinWidth(0).Shrink(1).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, device.Name).FontSize(13.5).FontWeight(700).TextColor(p.Text).SingleLine().TruncateMiddle()
						if device.IsExternal() {
							extLbl := "External · Ask"
							if device.IsTrustedExternal() {
								extLbl = "External · Direct"
							}
							pillBadge(c, p, extLbl, badgeNeutral)
						}
						if strings.TrimSpace(device.GroupName) != "" {
							rawPillBadge(c, p, strings.TrimSpace(device.GroupName), badgeAccent)
						}
					})
					ui.Text(c, devicePlatformLabel(device.Platform)).FontSize(10).TextColor(p.TextMuted).SingleLine().TruncateMiddle()
				})
				ui.Box(c).Grow(1)
				if device.Online {
					pillBadge(c, p, "Online", badgeSuccess)
				} else {
					pillBadge(c, p, "Offline", badgeNeutral)
				}
				deviceMoreButton(c, a, p, device)
			})
			ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)

			ui.Column(c).WidthPercent(100).Grow(1).Center().Padding(24).Gap(12).Children(func() {
				if isWoLRelayDevice(device) {
					iconWell(c, p, playSVG, 48, device.Online)
					ui.Text(c, device.Name+" · "+tr("WoL Gateway")).FontSize(15).FontWeight(700).TextColor(p.Text)
					ui.Row(c).Padding(8, 14).Radius(8).Gap(8).AlignItems(ui.Center).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
						ui.Icon(c, playSVG).Size(15, 15).TextColor(p.Accent).Shrink(0)
						tText(c, "Wake-on-LAN relay node for remote LAN wake").FontSize(12).TextColor(p.TextMuted)
					})
				} else {
					iconWell(c, p, smartphoneSVG, 48, device.Online)
					ui.Text(c, device.Name+" · "+devicePlatformLabel(device.Platform)).FontSize(15).FontWeight(700).TextColor(p.Text)
					ui.Row(c).Padding(8, 14).Radius(8).Gap(8).AlignItems(ui.Center).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
						ui.Icon(c, smartphoneSVG).Size(15, 15).TextColor(p.TextMuted).Shrink(0)
						tText(c, "Phone / tablet remote control is not supported yet").FontSize(12).TextColor(p.TextMuted)
					})
				}
			})
		})
}

func (a *app) workbenchDeviceCard(c *ui.Context, p palette, device client.Device, selected, useTURN bool, rttMs int) ui.Element {
	bg := p.SidebarBG
	barColor := ui.Transparent
	hovered := false
	row := ui.ButtonBase(c).
		Label(device.Name).
		WidthPercent(100).
		Height(56).
		Padding(0, 10, 0, 0).
		AlignItems(ui.Center)
	if device.Online && isRemoteControllableDevice(device) {
		row.Tooltip(tr("Double-click to connect"))
	}
	if selected {
		bg = p.AccentSoft
		barColor = p.Accent
	} else if row.Hovered() {
		bg = p.SurfaceHover
		barColor = p.Amethyst
		hovered = true
	}
	row.Background(bg)
	apply12TButtonMotion(c, row, false)

	row.Children(func() {
		ui.Column(c).Fill().Children(func() {
			ui.Row(c).WidthPercent(100).Grow(1).AlignItems(ui.Center).Children(func() {
				// 3px Left Active/Hover Indicator Bar (matched-geometry spring glide on selection)
				if selected {
					render12TMatchedAccentRail(c, "12t-workbench-rail", 3, 0, 0, barColor, true)
				} else {
					apply12TSurfaceMotion(c, ui.Box(c).Width(3).HeightPercent(100).Background(barColor).Shrink(0))
				}
				ui.Column(c).Grow(1).MinWidth(0).Padding(0, 2, 0, 9).Gap(3).Children(func() {
					ui.Row(c).WidthPercent(100).Gap(5).AlignItems(ui.Center).Children(func() {
						dot := p.TextMuted
						if device.Online {
							dot = p.Success
						}
						ui.Box(c).Width(6).Height(6).Radius(3).Background(dot).Shrink(0)
						ui.Icon(c, deviceIcon(device.Platform)).Size(12, 12).TextColor(p.TextMuted).Shrink(0)
						ui.Text(c, device.Name).FontSize(12).FontWeight(700).TextColor(p.Text).SingleLine().TruncateMiddle().MinWidth(0).Shrink(1).Tooltip(device.Name)
						if device.Favorite {
							ui.Text(c, "★").FontSize(10.5).TextColor(p.Accent)
						}
						if device.IsExternal() {
							ui.Box(c).Padding(1, 5).Radius(4).Background(p.NeutralBadgeBG).Border(1, p.NeutralBadgeBorder).Children(func() {
								tText(c, "External").FontSize(8.5).FontWeight(700).TextColor(p.TextMuted)
							})
						}
						if isWoLRelayDevice(device) {
							ui.Box(c).Padding(1, 5).Radius(4).Background(p.AccentSoft).Border(1, p.AccentSoftBorder).Children(func() {
								tText(c, "WoL Gateway").FontSize(8.5).FontWeight(700).TextColor(p.Accent)
							})
						} else if selected && isRemoteControllableDevice(device) {
							ui.Box(c).Padding(1, 5).Radius(4).Background(p.AccentSoft).Border(1, p.AccentSoftBorder).Children(func() {
								tText(c, "Active").FontSize(8.5).FontWeight(700).TextColor(p.Accent)
							})
						} else if hovered && device.Online && isRemoteControllableDevice(device) {
							ui.Box(c).Padding(1, 5).Radius(4).Background(p.AmethystSoft).Border(1, p.AmethystBorder).Children(func() {
								tText(c, "Double-click").FontSize(8.5).FontWeight(700).TextColor(p.Amethyst)
							})
						}
						ui.Box(c).Grow(1)
						if selected {
							ringColor := p.Accent
							if !device.Online {
								ui.Text(c, tr("Offline")).FontSize(9).FontWeight(600).TextColor(p.TextMuted).SingleLine().Shrink(0)
							} else if !isRemoteControllableDevice(device) {
								ui.Text(c, tr("Online")).FontSize(9).FontWeight(650).TextColor(p.Success).SingleLine().Shrink(0)
							} else if useTURN {
								ringColor = p.Warning
							}
							ui.Box(c).Width(7).Height(7).Radius(4).Border(1.5, ringColor).Background(p.CardBG).Shrink(0)
						} else {
							if !device.Online {
								tText(c, "Offline").FontSize(9).TextColor(p.TextMuted).SingleLine().Shrink(0)
							}
							if hovered {
								ui.Box(c).Width(7).Height(7).Radius(4).Border(1.5, p.Amethyst).Background(p.CardBG).Shrink(0)
							}
						}
					})

					ui.Row(c).WidthPercent(100).Gap(5).AlignItems(ui.Center).Children(func() {
						meta := devicePlatformLabel(device.Platform)
						if strings.TrimSpace(device.LastIP) != "" {
							meta += " · " + device.LastIP
						} else if device.Online {
							meta += " · " + tr("Online")
						}
						ui.Text(c, meta).FontSize(10).TextColor(p.TextMuted).SingleLine().TruncateMiddle().Grow(1)
						a.renderWorkbenchDeviceUpdateBadge(c, p, device)
						if strings.TrimSpace(device.GroupName) != "" {
							ui.Text(c, strings.TrimSpace(device.GroupName)).FontSize(9.5).TextColor(p.TextMuted).SingleLine().MaxWidth(78)
						}
					})
				})
			})
			ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)
		})
	})
	return row
}

func (a *app) workbenchTargetStage(c *ui.Context, p palette, device client.Device) {
	if !isRemoteControllableDevice(device) {
		a.workbenchMobileStage(c, p, device)
		return
	}
	codecBadge := strings.ToUpper(strings.TrimSpace(device.PreferredCodec))
	if codecBadge == "" || codecBadge == "AUTO" {
		codecBadge = strings.ToUpper(normalizePreferredCodecName(a.accountPrefs.DefaultCodec))
	}
	if codecBadge == "H264" {
		codecBadge = "H.264"
	}
	preview, hasPreview := a.devicePreview(device.ID)
	liveList := a.sessionsForDevice(device.ID)
	live := len(liveList) > 0
	sessionRTTMs := 0
	if live {
		if tel, _, _ := liveList[0].telemetrySnapshot(); tel.RTTMs > 0 {
			sessionRTTMs = int(tel.RTTMs + 0.5)
		}
	}

	ui.Column(c).
		Fill().
		Background(p.CardBG).
		Border(1, p.Border).
		Radius(10).
		Clip().
		Children(func() {
			// 1. Top Telemetry Header Bar (Stitch D01 48px single-row strip)
			ui.Row(c).WidthPercent(100).Height(48).Padding(0, 12).Gap(8).AlignItems(ui.Center).Background(p.CardBG).Shrink(0).Children(func() {
				dot := p.TextMuted
				if device.Online {
					dot = p.Success
				}
				ui.Box(c).Width(8).Height(8).Radius(4).Background(dot).Shrink(0)
				ui.Column(c).Gap(1).MinWidth(0).Shrink(1).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, device.Name).FontSize(13.5).FontWeight(700).TextColor(p.Text).SingleLine().TruncateMiddle()
						if device.IsExternal() {
							extLbl := "External · Ask"
							if device.IsTrustedExternal() {
								extLbl = "External · Direct"
							}
							pillBadge(c, p, extLbl, badgeNeutral)
						}
						if strings.TrimSpace(device.GroupName) != "" {
							rawPillBadge(c, p, strings.TrimSpace(device.GroupName), badgeAccent)
						}
					})
					sub := devicePlatformLabel(device.Platform)
					if strings.TrimSpace(device.AppVersion) != "" {
						sub += " · v" + strings.TrimSpace(device.AppVersion)
					}
					if strings.TrimSpace(device.LastIP) != "" {
						sub += " · " + device.LastIP
					}
					ui.Text(c, sub).FontSize(10).TextColor(p.TextMuted).SingleLine().TruncateMiddle()
				})

				ui.Box(c).Width(1).Height(20).Background(p.Border).Margin(0, 2)
				pillBadge(c, p, codecBadge+" 120fps", badgeNeutral)
				a.renderWorkbenchStageUpdateAction(c, p, device)
				if live && sessionRTTMs > 0 {
					pillBadge(c, p, fmt.Sprintf("%d ms", sessionRTTMs), badgeAccent)
				}

				ui.Box(c).Grow(1)

				// Blocky 2-slot Display Switcher (Primary 1 | All Displays)
				ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
					for idx, lbl := range []string{"Display 1", "All Displays"} {
						slotIdx := idx
						activeSlot := a.selectedMonitorIdx == slotIdx
						slotFG := p.TextMuted
						if activeSlot {
							slotFG = p.AccentText
						}
						btn := ui.ButtonBase(c).
							Label(tr(lbl)).
							Height(28).
							Padding(0, 10).
							Radius(6).
							Center().
							Background(p.FlatButtonBG).
							Border(1, p.Border)
						if !activeSlot && btn.Hovered() {
							btn.Background(p.FlatButtonHoverBG)
						}
						apply12TMatchedItemZ(btn, activeSlot)
						apply12TButtonMotion(c, btn, false)
						btn.Children(func() {
							if activeSlot {
								render12TMatchedThumb(c, "12t-display-slot", 6, p.Accent, p.AccentBorder, true)
							}
							ui.Row(c).AlignItems(ui.Center).ZIndex(1).Children(func() {
								ui.Text(c, tr(lbl)).FontSize(10.5).FontWeight(700).TextColor(slotFG)
							})
						})
						if btn.Clicked() {
							a.selectedMonitorIdx = slotIdx
						}
					}
				})

				deviceMoreButton(c, a, p, device)
			})
			ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)

			// 2. Full-Height Stage Canvas (Grow(1), Stitch D01 centerpiece)
			canvasWrap := ui.Column(c).WidthPercent(100).Grow(1).MinHeight(220).Background(p.StageBG)
			motion.ApplyContentSwap(canvasWrap, "12t-stage-dev:"+device.ID, reduceMotion12T(c)).Children(func() {
				// Top Stream Sub-Header
				ui.Row(c).WidthPercent(100).Height(26).Padding(0, 12).Gap(6).AlignItems(ui.Center).Background(ui.RGBA(12, 10, 15, 0.88)).Children(func() {
					subDot := p.TextMuted
					if live {
						subDot = p.Accent
					} else if device.Online {
						subDot = p.Success
					}
					ui.Box(c).Width(6).Height(6).Radius(3).Background(subDot).Shrink(0)
					if live {
						tText(c, "WebRTC DataChannel [ACTIVE]").FontSize(10).FontWeight(600).TextColor(p.Accent)
					} else if hasPreview {
						tText(c, "Last screen").FontSize(10).FontWeight(600).TextColor(p.OverlayText)
						ui.Text(c, "· "+preview.CapturedAt.Local().Format("15:04")).FontSize(10).TextColor(ui.RGBA(246, 239, 250, 0.65))
					} else {
						tText(c, "WebRTC DataChannel [ACTIVE]").FontSize(10).FontWeight(600).TextColor(ui.RGBA(246, 239, 250, 0.72))
					}
					ui.Box(c).Grow(1)
					rttStr := "—"
					if live && sessionRTTMs > 0 {
						rttStr = fmt.Sprintf("%d ms", sessionRTTMs)
					}
					ui.Text(c, fmt.Sprintf("60 FPS · RTT %s · %s", rttStr, codecBadge)).FontSize(10).FontWeight(600).TextColor(p.Success)
				})

				// Center Screen Canvas (click preview or centered CTA to connect immediately)
				if hasPreview {
					canvasClick := ui.ButtonBase(c).Label(tr("Click to connect")).WidthPercent(100).Grow(1).Clip().Background(p.StageBG)
					canvasClick.Children(func() {
						ui.Image(c, preview.Bitmap).
							Fill().
							Fit(ui.Cover).
							Role(ui.RoleImage).
							Label(tr("Last remote screen captured on this controller."))
						if device.Online && !live {
							pillBG := ui.RGBA(18, 15, 24, 0.78)
							if canvasClick.Hovered() {
								pillBG = p.Accent
							}
							ui.Column(c).Absolute().Bottom(14).Left(0).Right(0).AlignItems(ui.Center).Children(func() {
								ui.Row(c).Padding(7, 16).Radius(999).Gap(7).AlignItems(ui.Center).
									Background(pillBG).
									Border(1, ui.RGBA(255, 255, 255, 0.22)).
									Children(func() {
										ui.Icon(c, playSVG).Size(12, 12).TextColor(p.OverlayText)
										tText(c, "Click preview to connect").FontSize(11.5).FontWeight(700).TextColor(p.OverlayText)
									})
							})
						}
					})
					if canvasClick.Clicked() {
						a.connectWorkbenchDevice(device)
					}
				} else {
					ui.Column(c).WidthPercent(100).Grow(1).Padding(20).Center().Gap(10).Children(func() {
						iconWell(c, p, monitorSVG, 44, device.Online)
						ui.Text(c, device.Name+" · "+devicePlatformLabel(device.Platform)).FontSize(14).FontWeight(700).TextColor(p.OverlayText)
						tText(c, "First connection will save a preview snapshot here.").FontSize(11).TextColor(ui.RGBA(246, 239, 250, 0.68))
						if device.Online {
							primaryButton(c, p, a.legacyConnectCTALabel(), playSVG, a.busy, func() {
								a.connectWorkbenchDevice(device)
							}).Width(workbenchDockActionWidth()).Height(36).PaddingX(10)
						}
					})
				}

				// Bottom Viewport Meta Strip
				ui.Row(c).WidthPercent(100).Height(26).Padding(0, 12).Gap(8).AlignItems(ui.Center).Background(ui.RGBA(12, 10, 15, 0.88)).Children(func() {
					tText(c, "Tip: double-click a device or click Connect below to start").FontSize(10).TextColor(ui.RGBA(246, 239, 250, 0.78))
					ui.Box(c).Grow(1)
					tText(c, "End-to-end encrypted").FontSize(10).FontWeight(600).TextColor(ui.RGBA(110, 231, 183, 0.95))
				})
			})

			ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)

			// 3. Bottom Action Dock (3 balanced rows so all 4 session modes and the
			// primary Connect CTA remain unclipped even at 1060px width)
			a.renderLegacyWorkbenchActionDock(c, p, device)
		})
}

func (a *app) localHostView(c *ui.Context, p palette) {
	a.quickConnectView(c, p)
}

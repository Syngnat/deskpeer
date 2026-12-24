package main

import (
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
)

func (a *app) minimalActionBar(c *ui.Context, p palette, device client.Device) {
	mobile := isMobilePlatform(device.Platform) || !isRemoteControllableDevice(device)
	ui.Row(c).WidthPercent(100).Gap(10).Children(func() {
		if mobile {
			minimalActionChip(c, p, "Start assisting", icons.SVG(icons.Link), false, func() {
				a.selectNav(navQuickConnect)
			}).Grow(1)
			minimalActionChip(c, p, "All devices", icons.SVG(icons.Server), false, func() {
				a.selectNav(navFleet)
			}).Grow(1)
			minimalActionChip(c, p, "Copy device ID", icons.SVG(icons.Copy), false, func() {
				a.minimalCopyDeviceID(device)
			}).Grow(1)
			return
		}
		disabled := !device.Online
		minimalActionChip(c, p, "File transfer", icons.SVG(icons.ArrowLeftRight), disabled, func() {
			a.connectSessionKind = 3
			a.connectViewOnly = false
			a.connectWorkbenchDevice(device)
		}).Grow(1)
		minimalActionChip(c, p, "Agent CLI", icons.SVG(icons.Terminal), disabled, func() {
			a.connectSessionKind = 1
			a.connectViewOnly = false
			a.connectWorkbenchDevice(device)
		}).Grow(1)
		minimalActionChip(c, p, "Remote Shell", icons.SVG(icons.Keyboard), disabled, func() {
			a.connectSessionKind = 2
			a.connectViewOnly = false
			a.connectWorkbenchDevice(device)
		}).Grow(1)
		canPF := isRemoteControllableDevice(device) && !isMobilePlatform(device.Platform) && !a.isLocalDevice(device)
		minimalActionChip(c, p, "Port forwarding", icons.SVG(icons.PortForward), !canPF, func() {
			a.openPortForwardModal(device)
		}).Grow(1)
		a.minimalMoreActions(c, p, device)
	})
}

func (a *app) minimalOptionsPanel(c *ui.Context, p palette) {
	minimalSoftCard(c, p, 12, 14, 10, func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr("Options")).FontSize(12).FontWeight(700).TextColor(p.Text)
			ui.Box(c).Grow(1)
			minimalTextButton(c, p, "Close", func() {
				a.minimal.optionsOpen = false
			})
		})
		a.renderLegacyWorkbenchChannelsRow(c, p)
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, tr("Transport")).FontSize(12).FontWeight(600).TextColor(p.TextMuted).Shrink(0)
			minimalChoiceChip(c, p, "P2P", a.transportMode == 0, func() {
				a.setUserTransportMode(false)
			})
			minimalChoiceChip(c, p, "TURN", a.transportMode == 1, func() {
				a.setUserTransportMode(true)
			})
		})
	})
}

func (a *app) minimalMoreActions(c *ui.Context, p palette, device client.Device) {
	card := minimalActionChip(c, p, "More", icons.SVG(icons.Grid), false, func() {
		a.minimal.deviceMenuOpen = false
		a.minimal.accountMenuOpen = false
		a.minimal.moreActionsOpen = !a.minimal.moreActionsOpen
	})
	card.Grow(1)
	ui.PopoverBase(c, card, &a.minimal.moreActionsOpen, func(panel ui.Element) {
		minimalPopoverPanel(panel, p).AttachTo(card, ui.AnchorBottomEnd, ui.AnchorTopEnd).Margin(4, 0, 0, 0)
		panel.Children(func() {
			closeMenu := func() { a.minimal.moreActionsOpen = false }
			canPF := isRemoteControllableDevice(device) && !isMobilePlatform(device.Platform) && !a.isLocalDevice(device)
			minimalMenuRowEnabled(c, p, icons.SVG(icons.PortForward), "Port forwarding", false, canPF, func() {
				closeMenu()
				a.openPortForwardModal(device)
			})
			minimalMenuRowEnabled(c, p, icons.SVG(icons.Eye), "View only", false, isRemoteControllableDevice(device) && device.Online && !a.busy, func() {
				closeMenu()
				a.connectSessionKind = 0
				a.connectViewOnly = true
				a.connectWorkbenchDevice(device)
				a.connectViewOnly = false
			})
			minimalMenuRow(c, p, icons.SVG(icons.Copy), "Copy device ID", false, func() {
				closeMenu()
				a.minimalCopyDeviceID(device)
			})
			minimalMenuRow(c, p, icons.SVG(icons.Server), "Device details", false, func() {
				closeMenu()
				a.minimal.detailsOpen = true
			})
			optLabel := "Options"
			if a.minimal.optionsOpen {
				optLabel = "Hide options"
			}
			minimalMenuRow(c, p, icons.SVG(icons.Sliders), optLabel, false, func() {
				closeMenu()
				a.minimal.optionsOpen = !a.minimal.optionsOpen
			})
			if !device.Online && strings.TrimSpace(device.MACAddress) != "" {
				minimalMenuRow(c, p, icons.SVG(icons.Power), "Wake", false, func() {
					closeMenu()
					a.wakeSingleDevice(device)
				})
			}
			label, icon := "Add to favorites", icons.Star
			if device.Favorite {
				label, icon = "Remove from favorites", icons.StarFilled
			}
			minimalMenuRow(c, p, icons.SVG(icon), label, false, func() {
				closeMenu()
				a.toggleDeviceFavorite(device)
			})
			minimalMenuRow(c, p, icons.SVG(icons.Edit), "Rename", false, func() {
				closeMenu()
				a.minimal.renameDeviceID = device.ID
				a.fleetInspectorName = device.Name
				a.minimal.renameOpen = true
			})
			minimalDivider(c, p)
			minimalMenuRow(c, p, icons.SVG(icons.Trash), "Remove device", true, func() {
				closeMenu()
				a.minimal.deleteDeviceID = device.ID
				a.minimal.deleteOpen = true
			})
		})
	})
}

func (a *app) minimalRecentSection(c *ui.Context, p palette, all []client.Device, selected client.Device, hasSelected bool) {
	recent := make([]client.Device, 0, len(all))
	for _, d := range all {
		if hasSelected && d.ID == selected.ID {
			continue
		}
		recent = append(recent, d)
	}
	sort.SliceStable(recent, func(i, j int) bool {
		return recent[i].LastSeenAt > recent[j].LastSeenAt
	})
	if len(recent) > 3 {
		recent = recent[:3]
	}

	ui.Column(c).WidthPercent(100).Gap(10).Children(func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
			minimalSectionTitle(c, p, "Recent connections")
			ui.Box(c).Grow(1)
			minimalTextButton(c, p, "View all", func() {
				a.selectNav(navFleet)
			})
		})
		if len(recent) == 0 {
			a.minimalRecentEmptyCard(c, p)
			return
		}
		ui.Row(c).WidthPercent(100).Gap(12).Children(func() {
			for i := 0; i < 3; i++ {
				if i >= len(recent) {
					ui.Box(c).Grow(1)
					continue
				}
				a.minimalRecentCard(c, p, recent[i]).Grow(1)
			}
		})
	})
}

func (a *app) minimalRecentEmptyCard(c *ui.Context, p palette) {
	minimalSoftCard(c, p, 14, 16, 0, func() {
		ui.Row(c).WidthPercent(100).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.SVG(icons.Clock)).Size(18, 18).TextColor(p.TextMuted).Shrink(0)
			tText(c, "No recent connections. Enter a device ID or pick a device on the left to start.").
				FontSize(12).TextColor(p.TextMuted).Grow(1)
			minimalTextButton(c, p, "Enter ID", func() {
				a.selectNav(navQuickConnect)
			})
		})
	})
}

func (a *app) minimalRecentCard(c *ui.Context, p palette, device client.Device) ui.Element {
	card := ui.ButtonBase(c).
		Label(device.Name).
		Height(160).
		Radius(14).
		Clip().
		Background(p.CardBG).
		Border(1, p.Border)
	if card.Hovered() {
		card.Border(1, p.AccentSoftBorder)
	}
	card.Children(func() {
		ui.Column(c).WidthPercent(100).HeightPercent(100).Children(func() {
			preview, hasPreview := a.devicePreview(device.ID)
			well := ui.Column(c).WidthPercent(100).Height(96).Shrink(0).Background(p.AccentSoft).Center()
			if hasPreview {
				well.Children(func() {
					ui.Image(c, preview.Bitmap).Fill().Fit(ui.Cover)
				})
			} else {
				well.Children(func() {
					ui.Icon(c, deviceIcon(device.Platform)).Size(30, 30).TextColor(p.AccentOnSurface)
				})
			}
			ui.Column(c).WidthPercent(100).Grow(1).Padding(9, 12).Gap(3).Children(func() {
				ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
					ui.Text(c, device.Name).FontSize(13).FontWeight(600).TextColor(p.Text).SingleLine().TruncateMiddle().Grow(1)
					ui.Icon(c, icons.SVG(icons.ChevronRight)).Size(14, 14).TextColor(p.TextMuted).Shrink(0)
				})
				ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
					minimalStatusDot(c, p, device.Online, false)
					statusColor := p.TextMuted
					if device.Online {
						statusColor = p.Success
					}
					ui.Text(c, minimalRecentMeta(device)).FontSize(12).TextColor(statusColor).SingleLine().TruncateMiddle()
				})
			})
		})
	})
	if card.Clicked() {
		a.selected = device.ID
		a.fleetStatusFilter = 0
		a.selectNav(navWorkspace)
	}
	if card.DoubleClicked() {
		a.connectViewOnly = false
		a.connectWorkbenchDevice(device)
	}
	return card
}

func minimalRecentMeta(device client.Device) string {
	parts := []string{minimalOnlineLabel(device)}
	if platform := devicePlatformLabel(device.Platform); platform != "" {
		parts = append(parts, platform)
	}
	return strings.Join(parts, " · ")
}

func (a *app) minimalQuickTools(c *ui.Context, p palette) {
	ui.Column(c).WidthPercent(100).Gap(10).Children(func() {
		minimalSectionTitle(c, p, "Quick tools")
		ui.Row(c).WidthPercent(100).Gap(10).Children(func() {
			minimalActionChip(c, p, "Add device", icons.SVG(icons.Plus), false, a.openAddExternalModal).Grow(1)
			minimalActionChip(c, p, "File transfer", icons.SVG(icons.ArrowLeftRight), false, func() {
				a.quickConnectSessionKind = 3
				a.selectNav(navQuickConnect)
			}).Grow(1)
			minimalActionChip(c, p, "Remote assistance", icons.SVG(icons.Shield), false, func() {
				a.quickConnectSessionKind = 0
				a.selectNav(navQuickConnect)
			}).Grow(1)
		})
	})
}

func (a *app) minimalCopyDeviceID(device client.Device) {
	code := strings.TrimSpace(device.DeviceCode)
	if code == "" {
		code = strings.TrimSpace(device.ID)
	}
	if code == "" {
		return
	}
	if err := clipboard.New().Write(clipboard.KindText, []byte(code)); err != nil {
		a.showToast(tr("Copy failed"), badgeDanger)
		return
	}
	a.showToast(tr("Device ID copied"), badgeSuccess)
}

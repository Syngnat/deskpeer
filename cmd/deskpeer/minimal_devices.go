package main

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
)

func (a *app) minimalDevicesPage(c *ui.Context, p palette) {
	_, filtered := a.minimalRemoteDevices()
	onlineCount, favCount := 0, 0
	for _, d := range filtered {
		if d.Online {
			onlineCount++
		}
		if d.Favorite {
			favCount++
		}
	}
	list := make([]client.Device, 0, len(filtered))
	for _, d := range filtered {
		if a.fleetStatusFilter == 1 && !d.Online {
			continue
		}
		if a.fleetStatusFilter == 2 && !d.Favorite {
			continue
		}
		list = append(list, d)
	}

	scroll := ui.Scroll(c).Grow(1).WidthPercent(100).MinHeight(0).TrackScroll(&a.minimal.mainScroll)
	scroll.Children(func() {
		ui.Column(c).WidthPercent(100).Padding(2, 30, 30, 30).Gap(20).Children(func() {
			ui.Row(c).WidthPercent(100).Gap(6).Children(func() {
				minimalChoiceChip(c, p, fmt.Sprintf("%s %d", tr("All"), len(filtered)), a.fleetStatusFilter == 0, func() {
					a.fleetStatusFilter = 0
				})
				minimalChoiceChip(c, p, fmt.Sprintf("%s %d", tr("Online"), onlineCount), a.fleetStatusFilter == 1, func() {
					a.fleetStatusFilter = 1
				})
				minimalChoiceChip(c, p, fmt.Sprintf("%s %d", tr("Favorites"), favCount), a.fleetStatusFilter == 2, func() {
					a.fleetStatusFilter = 2
				})
			})
			a.renderFleetRemoteUpdateBanner(c, p)
			if len(list) == 0 {
				if a.fleetStatusFilter == 2 {
					minimalPageHint(c, p, icons.SVG(icons.Star), "No favorite devices yet",
						"Star a device from its card to keep it close at hand.")
				} else if a.deviceQuery != "" {
					minimalPageHint(c, p, icons.SVG(icons.Search), "No matching devices",
						"Try another device name, platform or ID.")
				} else {
					minimalPageHint(c, p, icons.SVG(icons.Server), "No devices yet",
						"Add a computer or phone to your account to get started.")
					ui.Row(c).Children(func() {
						minimalPillButton(c, p, "Add device", icons.SVG(icons.Plus), true, false, a.openAddExternalModal)
					})
				}
				return
			}

			computers, mobiles := minimalSplitByPlatform(list)
			if len(computers) > 0 {
				ui.Column(c).WidthPercent(100).Gap(10).Children(func() {
					minimalSectionLabel(c, p, "Computers", len(computers))
					a.minimalDeviceGrid(c, p, computers)
				})
			}
			if len(mobiles) > 0 {
				ui.Column(c).WidthPercent(100).Gap(10).Children(func() {
					minimalSectionLabel(c, p, "Phones & tablets", len(mobiles))
					a.minimalDeviceGrid(c, p, mobiles)
				})
			}
		})
	})
}

func minimalSplitByPlatform(list []client.Device) (computers, mobiles []client.Device) {
	for _, d := range list {
		if isMobilePlatform(d.Platform) {
			mobiles = append(mobiles, d)
		} else {
			computers = append(computers, d)
		}
	}
	return computers, mobiles
}

func (a *app) minimalDeviceGrid(c *ui.Context, p palette, list []client.Device) {
	ui.Column(c).WidthPercent(100).Gap(12).Children(func() {
		for start := 0; start < len(list); start += 3 {
			ui.Row(c).WidthPercent(100).Gap(12).Children(func() {
				for slot := 0; slot < 3; slot++ {
					idx := start + slot
					if idx >= len(list) {
						ui.Box(c).Grow(1)
						continue
					}
					a.minimalDeviceCard(c, p, list[idx]).Grow(1)
				}
			})
		}
	})
}

func (a *app) minimalDeviceCard(c *ui.Context, p palette, device client.Device) ui.Element {
	selected := device.ID == a.selected
	wrap := ui.Column(c).Grow(1).Height(146)
	wrap.Children(func() {
		card := ui.ButtonBase(c).
			Label(device.Name).
			WidthPercent(100).
			HeightPercent(100).
			Padding(14, 16).
			Radius(14).
			Background(p.CardBG).
			Border(1, p.Border)
		if selected {
			card.Border(1, p.AccentSoftBorder)
		}
		if card.Hovered() {
			card.Background(p.SurfaceHover).Border(1, p.AccentSoftBorder)
		}
		card.Children(func() {
			ui.Column(c).WidthPercent(100).HeightPercent(100).Gap(7).Children(func() {
				ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
					well := ui.Column(c).Width(38).Height(38).Radius(10).Background(p.AccentSoft).Center().Shrink(0)
					well.Children(func() {
						ui.Icon(c, deviceIcon(device.Platform)).Size(19, 19).TextColor(p.AccentOnSurface)
					})
					ui.Box(c).Grow(1)
					if device.Favorite {
						ui.Icon(c, icons.SVG(icons.StarFilled)).Size(13, 13).TextColor(p.Warning)
					}
					minimalStatusDot(c, p, device.Online, true)
					ui.Box(c).Width(30).Shrink(0)
				})
				ui.Text(c, device.Name).FontSize(14).FontWeight(600).TextColor(p.Text).SingleLine().TruncateMiddle()
				ui.Text(c, minimalDeviceMeta(device)).FontSize(12).TextColor(p.TextMuted).SingleLine().TruncateMiddle()
				ui.Box(c).Grow(1)
				ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(6).Children(func() {
					ui.Text(c, minimalDeviceCardHint(device)).FontSize(12).FontWeight(600).TextColor(p.AccentOnSurface).SingleLine()
					a.renderFleetDeviceUpdatePill(c, p, device)
					ui.Box(c).Grow(1)
					ui.Icon(c, icons.SVG(icons.ArrowRight)).Size(13, 13).TextColor(p.TextMuted)
				})
			})
		})
		if card.Clicked() {
			a.selected = device.ID
			a.selectNav(navWorkspace)
		}
		if card.DoubleClicked() {
			a.connectWorkbenchDevice(device)
		}
		a.minimalDeviceMoreMenu(c, p, device).Absolute().Right(10).Top(10)
	})
	return wrap
}

func minimalDeviceCardHint(device client.Device) string {
	if isWoLRelayDevice(device) {
		return tr("WoL Gateway")
	}
	if isMobilePlatform(device.Platform) {
		return tr("Controller")
	}
	if !isRemoteControllableDevice(device) {
		return tr("Controller")
	}
	if !device.Online {
		return tr("Offline")
	}
	return tr("Open workbench")
}

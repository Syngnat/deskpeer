package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/icons"
)

// minimalView renders the Minimal workbench when the account theme preset is "minimal".
// The rail owns navigation, the canvas owns one selected device, and settings
// live behind the gear in the top bar (mirroring the minimal reference).
func (a *app) minimalView(c *ui.Context, p palette) {
	if a.activeNav == navSettings {
		a.minimalSettingsPage(c, p)
		return
	}
	ui.Row(c).Fill().Background(p.WindowBG).Children(func() {
		a.minimalSidebar(c, p)
		ui.Box(c).Width(1).HeightPercent(100).Background(p.Border).Shrink(0)
		ui.Column(c).Grow(1).HeightPercent(100).MinWidth(0).Children(func() {
			a.minimalTopBar(c, p)
			a.hostSessionBanner(c, p)
			a.localHostHealthBanner(c, p)
			a.postGuestAddBanner(c, p)
			a.minimalMain(c, p)
			a.minimalDeviceModals(c, p)
		})
	})
}

func (a *app) minimalMain(c *ui.Context, p palette) {
	switch a.activeNav {
	case navFleet:
		a.minimalDevicesPage(c, p)
	case navQuickConnect:
		a.minimalAssistPage(c, p)
	case navLocalHost:
		a.minimalHostPage(c, p)
	default:
		a.minimalHomePage(c, p)
	}
}

func (a *app) minimalPageMeta() (title, subtitle string, deviceMenu bool) {
	all, _ := a.minimalRemoteDevices()
	online := 0
	for _, d := range all {
		if d.Online {
			online++
		}
	}
	switch a.activeNav {
	case navFleet:
		if a.fleetStatusFilter == 2 {
			fav := 0
			for _, d := range all {
				if d.Favorite {
					fav++
				}
			}
			return tr("Favorite devices"), trf("%d saved · %d online", fav, online), false
		}
		return tr("All devices"), trf("%d devices · %d online", len(all), online), false
	case navQuickConnect:
		return tr("Start assisting"), tr("Enter a 9-digit code to control another device."), false
	case navLocalHost:
		return tr("Remote assistance"), tr("Share this PC with someone you trust."), false
	default:
		if strings.TrimSpace(a.selected) != "" {
			if sel, ok := selectedRemoteDevice(all, a.selected); ok {
				sub := minimalOnlineLabel(sel)
				if platform := devicePlatformLabel(sel.Platform); platform != "" {
					sub += " · " + platform
				}
				return sel.Name, sub, true
			}
		}
		return tr("My devices"), trf("%d online · %d devices", online, len(all)), false
	}
}

func (a *app) minimalTopBar(c *ui.Context, p palette) {
	title, subtitle, deviceMenu := a.minimalPageMeta()
	ui.Row(c).
		Height(68).
		WidthPercent(100).
		Shrink(0).
		Padding(0, 24, 0, 32).
		Gap(10).
		AlignItems(ui.Center).
		Background(p.WindowBG).
		Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).DragWindow().Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(2).Children(func() {
					ui.Text(c, title).FontSize(24).FontWeight(700).TextColor(p.Text).SingleLine().TruncateMiddle()
					if deviceMenu {
						a.minimalTopBarDeviceMenu(c, p)
					}
				})
				if subtitle != "" {
					ui.Text(c, subtitle).FontSize(12).TextColor(p.TextMuted).SingleLine().TruncateMiddle()
				}
			})
			if a.activeNav == navWorkspace || a.activeNav == navFleet {
				minimalPillButton(c, p, "Add device", icons.SVG(icons.Plus), true, false, a.openAddExternalModal).Height(36)
			}
			minimalCircleButton(c, p, icons.SVG(icons.Bell), "Notifications", a.openUpdateDrawer)
			a.minimalTopBarAccountPill(c, p)
			a.minimalTopBarSettingsMenu(c, p)
		})
}

func (a *app) minimalTopBarDeviceMenu(c *ui.Context, p palette) {
	btn := ui.ButtonBase(c).
		Label(tr("Device actions")).
		Tooltip(tr("Device actions")).
		Width(24).
		Height(24).
		Radius(6).
		Center().
		Shrink(0)
	if btn.Hovered() {
		btn.Background(p.FlatNavHoverBG)
	}
	btn.Children(func() {
		ui.Icon(c, icons.SVG(icons.More)).Size(15, 15).TextColor(p.TextMuted)
	})
	if btn.Clicked() {
		a.minimal.moreActionsOpen = false
		a.minimal.accountMenuOpen = false
		a.minimal.deviceMenuOpen = !a.minimal.deviceMenuOpen
	}
	ui.PopoverBase(c, btn, &a.minimal.deviceMenuOpen, func(panel ui.Element) {
		minimalPopoverPanel(panel, p).AttachTo(btn, ui.AnchorBottomStart, ui.AnchorTopStart).Margin(4, 0, 0, 0)
		panel.Children(func() {
			all, _ := a.minimalRemoteDevices()
			device, ok := selectedRemoteDevice(all, a.selected)
			closeMenu := func() { a.minimal.deviceMenuOpen = false }
			minimalMenuRow(c, p, icons.SVG(icons.Refresh), "Refresh devices", false, func() {
				closeMenu()
				a.requestDeviceRefresh()
				a.showToast(tr("Refreshing device list…"), badgeNeutral)
			})
			minimalMenuRow(c, p, icons.SVG(icons.Copy), "Copy device ID", false, func() {
				closeMenu()
				if ok {
					a.minimalCopyDeviceID(device)
				}
			})
			if ok {
				label, icon := "Add to favorites", icons.Star
				if device.Favorite {
					label, icon = "Remove from favorites", icons.StarFilled
				}
				minimalMenuRow(c, p, icons.SVG(icon), label, false, func() {
					closeMenu()
					a.toggleDeviceFavorite(device)
				})
			}
		})
	})
}

func (a *app) minimalTopBarAccountPill(c *ui.Context, p palette) {
	email := strings.TrimSpace(a.user.Email)
	label := email
	if at := strings.IndexByte(label, '@'); at > 0 {
		label = label[:at]
	}
	if label == "" {
		label = tr("Account")
	}
	btn := ui.ButtonBase(c).
		Label(label).
		Tooltip(label).
		Height(36).
		PaddingX(12).
		Gap(6).
		Radius(999).
		Center().
		Shrink(0)
	bg := p.CardBG
	border := p.Border
	if email != "" {
		bg = p.AccentSoft
		border = p.AccentSoftBorder
	}
	if btn.Pressed() {
		bg = p.SurfacePressed
	} else if btn.Hovered() {
		bg = p.FlatNavHoverBG
	}
	btn.Background(bg).Border(1, border)
	btn.Children(func() {
		ui.Icon(c, icons.SVG(icons.User)).Size(15, 15).TextColor(p.AccentOnSurface).Shrink(0)
		ui.Text(c, label).FontSize(12).FontWeight(600).TextColor(p.Text).SingleLine().MaxWidth(140).TruncateMiddle()
	})
	if btn.Clicked() {
		a.selectNav(navSettings)
	}
}

func (a *app) minimalTopBarSettingsMenu(c *ui.Context, p palette) {
	btn := minimalCircleButton(c, p, icons.SVG(icons.Settings), "Settings", func() {
		a.minimal.deviceMenuOpen = false
		a.minimal.moreActionsOpen = false
		a.minimal.accountMenuOpen = !a.minimal.accountMenuOpen
	})
	ui.PopoverBase(c, btn, &a.minimal.accountMenuOpen, func(panel ui.Element) {
		minimalPopoverPanel(panel, p).AttachTo(btn, ui.AnchorBottomEnd, ui.AnchorTopEnd).Margin(4, 0, 0, 0)
		panel.Children(func() {
			closeMenu := func() { a.minimal.accountMenuOpen = false }
			minimalMenuRow(c, p, icons.SVG(icons.Settings), "Settings", false, func() {
				closeMenu()
				a.selectNav(navSettings)
			})
			minimalMenuRow(c, p, icons.SVG(icons.Shield), "Share this PC", false, func() {
				closeMenu()
				a.selectNav(navLocalHost)
			})
			minimalMenuRow(c, p, icons.SVG(icons.Refresh), "Check for updates", false, func() {
				closeMenu()
				a.openUpdateDrawer()
			})
			minimalDivider(c, p)
			minimalMenuRow(c, p, icons.SVG(icons.LogOut), "Sign out", true, func() {
				closeMenu()
				a.signOut()
			})
		})
	})
}

func (a *app) minimalSettingsPage(c *ui.Context, p palette) {
	ui.Column(c).Fill().Background(p.WindowBG).Children(func() {
		a.minimalSettingsBar(c, p)
		ui.Column(c).Grow(1).WidthPercent(100).MinHeight(0).Children(func() {
			a.settingsView(c, p)
		})
	})
}

func (a *app) minimalSettingsBar(c *ui.Context, p palette) {
	bar := c.TitleBar()
	h := max(bar.Height, float32(44))
	ui.Row(c).
		Height(h).
		WidthPercent(100).
		Shrink(0).
		Padding(0, 18, 0, bar.Left+12).
		Gap(10).
		AlignItems(ui.Center).
		Background(p.WindowBG).
		Children(func() {
			back := ui.ButtonBase(c).
				Label(tr("Back")).
				Tooltip(tr("Back")).
				Width(30).
				Height(30).
				Radius(9).
				Center().
				Shrink(0)
			if back.Pressed() {
				back.Background(p.SurfacePressed)
			} else if back.Hovered() {
				back.Background(p.FlatNavHoverBG)
			}
			back.Children(func() {
				ui.Icon(c, icons.SVG(icons.ArrowLeft)).Size(16, 16).TextColor(p.Text)
			})
			if back.Clicked() {
				a.selectNav(navWorkspace)
			}
			ui.Text(c, tr("Settings")).FontSize(13).FontWeight(700).TextColor(p.Text)
			ui.Box(c).Grow(1).HeightPercent(100).DragWindow()
			ui.Text(c, fmt.Sprintf("v%s", currentVersion())).FontSize(12).TextColor(p.TextMuted)
		})
	minimalDivider(c, p)
}

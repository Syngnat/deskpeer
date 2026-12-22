package main

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
)

func (a *app) minimalHomePage(c *ui.Context, p palette) {
	all, _ := a.minimalRemoteDevices()
	selected, ok := selectedRemoteDevice(all, a.selected)
	if ok && strings.TrimSpace(a.selected) == "" {
		a.selected = selected.ID
	}

	scroll := ui.Scroll(c).Grow(1).WidthPercent(100).MinHeight(0).TrackScroll(&a.minimal.mainScroll)
	scroll.Children(func() {
		ui.Row(c).WidthPercent(100).Justify(ui.Center).Children(func() {
			ui.Column(c).WidthPercent(100).MaxWidth(1120).Padding(2, 32, 32, 32).Children(func() {
				a.renderMinimalRemoteUpdateBanner(c, p)
				a.minimalHero(c, p, selected, ok)
				if ok {
					ui.Box(c).Height(14)
					a.minimalActionBar(c, p, selected)
					if a.minimal.optionsOpen {
						ui.Box(c).Height(10)
						a.minimalOptionsPanel(c, p)
					}
				}
				ui.Box(c).Height(28)
				a.minimalRecentSection(c, p, all, selected, ok)
				ui.Box(c).Height(26)
				a.minimalQuickTools(c, p)
			})
		})
	})
}

func (a *app) minimalHero(c *ui.Context, p palette, device client.Device, ok bool) {
	if !ok {
		a.minimalEmptyHero(c, p)
		return
	}
	preview, hasPreview := a.devicePreview(device.ID)

	card := ui.Column(c).
		WidthPercent(100).
		Height(252).
		Radius(18).
		Clip().
		Border(1, p.Border)
	if hasPreview {
		card.Background(p.StageBG)
	} else {
		card.Background(p.AccentSoft)
	}
	card.Children(func() {
		if hasPreview {
			ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Children(func() {
				ui.Image(c, preview.Bitmap).Fill().Fit(ui.Cover)
			})
		}
		a.minimalHeroStatusPill(c, p, device)
		a.minimalHeroFavorite(c, p, device)
		if hasPreview {
			ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(150).LinearGradient(p.HeroScrim)
			ui.Column(c).Absolute().Left(0).Right(0).Bottom(0).Padding(16, 22).Children(func() {
				ui.Row(c).WidthPercent(100).AlignItems(ui.End).Gap(16).Children(func() {
					a.minimalHeroIdentity(c, p, device, true)
					a.minimalHeroCTA(c, p, device)
				})
			})
			return
		}
		ui.Row(c).WidthPercent(100).HeightPercent(100).Padding(26, 28).AlignItems(ui.Center).Gap(24).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
				ui.Text(c, device.Name).FontSize(22).FontWeight(700).TextColor(p.Text).SingleLine().TruncateMiddle()
				ui.Text(c, minimalHeroMeta(device)).FontSize(12).TextColor(p.TextMuted).SingleLine()
				ui.Text(c, minimalDeviceDescription(device)).FontSize(12).TextColor(p.TextMuted).MaxWidth(520)
				ui.Box(c).Height(6)
				ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
					a.minimalHeroCTA(c, p, device)
				})
			})
			ui.Column(c).Width(96).Height(96).Radius(22).Background(p.CardBG).Border(1, p.Border).Center().Shrink(0).Children(func() {
				ui.Icon(c, deviceIcon(device.Platform)).Size(42, 42).TextColor(p.AccentOnSurface)
			})
		})
	})
}

func (a *app) minimalHeroStatusPill(c *ui.Context, p palette, device client.Device) {
	label := tr("Offline")
	color := p.TextMuted
	if device.Online {
		label = tr("Online")
		color = p.Success
	}
	if isMobilePlatform(device.Platform) {
		label = tr("Controller")
	}
	ui.Row(c).
		Absolute().
		Left(16).
		Top(16).
		Gap(6).
		AlignItems(ui.Center).
		Padding(5, 10).
		Radius(999).
		Background(p.CardBG).
		Children(func() {
			ui.Box(c).Width(6).Height(6).Radius(3).Background(color)
			ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(p.Text)
		})
}

func (a *app) minimalHeroFavorite(c *ui.Context, p palette, device client.Device) {
	label := "Add to favorites"
	icon := icons.Star
	color := p.TextMuted
	if device.Favorite {
		label = "Remove from favorites"
		icon = icons.StarFilled
		color = p.Warning
	}
	btn := ui.ButtonBase(c).
		Label(tr(label)).
		Tooltip(tr(label)).
		Absolute().
		Right(14).
		Top(14).
		Width(34).
		Height(34).
		Radius(999).
		Background(p.CardBG).
		Center()
	if btn.Hovered() {
		btn.Background(p.FlatNavHoverBG)
	}
	btn.Children(func() {
		ui.Icon(c, icons.SVG(icon)).Size(16, 16).TextColor(color)
	})
	if btn.Clicked() {
		a.toggleDeviceFavorite(device)
	}
}

func (a *app) minimalHeroIdentity(c *ui.Context, p palette, device client.Device, onImage bool) {
	fg := p.Text
	metaColor := p.TextMuted
	if onImage {
		fg = p.OverlayText
		metaColor = p.OverlayText
	}
	ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
		ui.Text(c, device.Name).FontSize(22).FontWeight(700).TextColor(fg).SingleLine().TruncateMiddle()
		ui.Text(c, minimalHeroMeta(device)).FontSize(12).TextColor(metaColor).SingleLine()
	})
}

func (a *app) minimalHeroCTA(c *ui.Context, p palette, device client.Device) {
	if isMobilePlatform(device.Platform) {
		minimalPillButton(c, p, "Manage devices", icons.SVG(icons.ArrowRight), false, false, func() {
			a.selectNav(navFleet)
		})
		return
	}
	if isWoLRelayDevice(device) {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
			a.renderMinimalHeroUpdateAction(c, p, device)
			minimalPillButton(c, p, "Manage devices", icons.SVG(icons.ArrowRight), false, false, func() {
				a.selectNav(navFleet)
			})
		})
		return
	}
	if !isRemoteControllableDevice(device) {
		minimalPillButton(c, p, "Manage devices", icons.SVG(icons.ArrowRight), false, false, func() {
			a.selectNav(navFleet)
		})
		return
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		a.renderMinimalHeroUpdateAction(c, p, device)
		if !device.Online && strings.TrimSpace(device.MACAddress) != "" {
			minimalPillButton(c, p, "Wake", icons.SVG(icons.Power), false, false, func() {
				a.wakeSingleDevice(device)
			})
		}
		label := "Enter desktop"
		disabled := !device.Online
		if disabled {
			label = "Device offline"
		}
		minimalPillButton(c, p, label, icons.SVG(icons.Play), true, disabled, func() {
			a.connectSessionKind = 0
			a.connectViewOnly = false
			a.connectWorkbenchDevice(device)
		})
	})
}

func (a *app) minimalEmptyHero(c *ui.Context, p palette) {
	minimalCard(c, p, 28, 30, 0, func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(24).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(8).Children(func() {
				ui.Text(c, tr("Start remote control")).FontSize(22).FontWeight(700).TextColor(p.Text)
				ui.Text(c, tr("Add a computer to your account, or enter a 9-digit code from someone who needs help.")).
					FontSize(12).TextColor(p.TextMuted).MaxWidth(560)
				ui.Box(c).Height(8)
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					minimalPillButton(c, p, "Add device", icons.SVG(icons.Plus), true, false, a.openAddExternalModal)
					minimalPillButton(c, p, "Start assisting", icons.SVG(icons.Link), false, false, func() {
						a.selectNav(navQuickConnect)
					})
				})
			})
			ui.Column(c).Width(96).Height(96).Radius(24).Background(p.CardBG).Border(1, p.Border).Center().Shrink(0).Children(func() {
				ui.Icon(c, icons.SVG(icons.AllWindows)).Size(42, 42).TextColor(p.AccentOnSurface)
			})
		})
	})
}

func minimalHeroMeta(device client.Device) string {
	parts := make([]string, 0, 2)
	code := guestCodeDigits(device.DeviceCode)
	if len(code) == 9 {
		parts = append(parts, formatRemoteCode(code))
	} else if id := strings.TrimSpace(device.ID); id != "" {
		parts = append(parts, id)
	}
	if platform := devicePlatformLabel(device.Platform); platform != "" {
		parts = append(parts, platform)
	}
	if v := strings.TrimSpace(device.AppVersion); v != "" {
		parts = append(parts, "v"+v)
	}
	return strings.Join(parts, " · ")
}

func minimalDeviceMeta(device client.Device) string {
	parts := []string{devicePlatformLabel(device.Platform), minimalOnlineLabel(device)}
	if v := strings.TrimSpace(device.AppVersion); v != "" {
		parts = append(parts, "v"+v)
	}
	if code := guestCodeDigits(device.DeviceCode); len(code) == 9 {
		parts = append(parts, formatRemoteCode(code))
	}
	return strings.Join(parts, " · ")
}

func minimalOnlineLabel(device client.Device) string {
	if device.Online {
		return tr("Online")
	}
	return tr("Offline")
}

func minimalDeviceDescription(device client.Device) string {
	if isMobilePlatform(device.Platform) {
		return tr("This phone is signed in as a controller for your computers.")
	}
	if isWoLRelayDevice(device) {
		return tr("Wake-on-LAN relay node for remote LAN wake")
	}
	if !isRemoteControllableDevice(device) {
		return tr("This device is registered as a controller.")
	}
	if !device.Online {
		return tr("Turn on this device or wake it over the network before connecting.")
	}
	return tr("Ready for remote desktop, file transfer and remote terminal.")
}

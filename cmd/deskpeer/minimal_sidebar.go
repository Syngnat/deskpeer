package main

import (
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
)

func (a *app) minimalSidebarWidth(c *ui.Context) float32 {
	w, _ := c.Size()
	if w <= 0 {
		return 240
	}
	return minimalClampF(w*0.17, 240, 300)
}

func (a *app) minimalRemoteDevices() (all []client.Device, filtered []client.Device) {
	all, _ = splitRemoteAndLocal(a.visibleDevices(), a.isLocalDevice)
	filtered = append([]client.Device(nil), all...)
	if q := strings.TrimSpace(a.deviceQuery); q != "" {
		filtered = filterDevices(filtered, q)
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		if filtered[i].Online != filtered[j].Online {
			return filtered[i].Online
		}
		if filtered[i].Favorite != filtered[j].Favorite {
			return filtered[i].Favorite
		}
		return strings.ToLower(filtered[i].Name) < strings.ToLower(filtered[j].Name)
	})
	return all, filtered
}

// minimalSidebar mirrors the light rail: a drag strip, the device search, the
// device list, and two remote-assistance entries. Account and app actions live
// in the main top bar; settings stay behind the gear there.
func (a *app) minimalSidebar(c *ui.Context, p palette) {
	width := a.minimalSidebarWidth(c)
	all, filtered := a.minimalRemoteDevices()

	ui.Column(c).
		Width(width).
		HeightPercent(100).
		Shrink(0).
		Background(p.SidebarBG).
		Children(func() {
			a.minimalSidebarDragStrip(c)
			ui.Column(c).WidthPercent(100).Padding(0, 12, 8, 12).Children(func() {
				minimalSearchField(c, p, &a.deviceQuery, "Search devices", "Search devices", a.searchFocusRequested)
				a.searchFocusRequested = false
			})
			a.minimalSidebarList(c, p, all, filtered)
		})
}

func (a *app) minimalSidebarDragStrip(c *ui.Context) {
	bar := c.TitleBar()
	h := max(bar.Height, float32(52))
	ui.Row(c).
		Height(h).
		WidthPercent(100).
		Shrink(0).
		Padding(0, 4, 0, bar.Left+4).
		DragWindow()
}

func (a *app) minimalSidebarList(c *ui.Context, p palette, all, filtered []client.Device) {
	scroll := ui.Scroll(c).Grow(1).WidthPercent(100).MinHeight(0).TrackScroll(&a.fleetScroll)
	scroll.Children(func() {
		ui.Column(c).WidthPercent(100).Padding(2, 8, 10, 8).Gap(2).Children(func() {
			a.minimalSidebarSectionHeader(c, p, "My devices", icons.SVG(icons.Monitor), len(all), false, nil)
			if len(filtered) == 0 {
				a.minimalSidebarEmptyHint(c, p)
			}
			a.hoveredDeviceID = ""
			for _, d := range filtered {
				a.minimalSidebarDeviceRow(c, p, d)
			}
			a.minimalSidebarAllDevicesRow(c, p, len(all))

			ui.Box(c).Height(12)
			a.minimalSidebarSectionHeader(c, p, "Remote assistance", icons.SVG(icons.Shield), -1, false, nil)
			a.minimalSidebarAssistRow(c, p, icons.SVG(icons.Link), "Start assisting",
				a.activeNav == navQuickConnect, func() {
					a.selectNav(navQuickConnect)
				})
			a.minimalSidebarAssistRow(c, p, icons.SVG(icons.Star), "Favorite devices",
				a.activeNav == navFleet && a.fleetStatusFilter == 2, func() {
					a.fleetStatusFilter = 2
					a.selectNav(navFleet)
				})
			a.minimalSidebarAssistRow(c, p, icons.SVG(icons.Monitor), "Share this PC",
				a.activeNav == navLocalHost, func() {
					a.selectNav(navLocalHost)
				})
			ui.Box(c).Height(8)
		})
	})
}

func (a *app) minimalSidebarSectionHeader(c *ui.Context, p palette, label string, icon *ui.SVG, count int, active bool, onClick func()) {
	row := ui.ButtonBase(c).
		Label(tr(label)).
		WidthPercent(100).
		Height(34).
		Padding(0, 8).
		Gap(6).
		Radius(8).
		AlignItems(ui.Center).
		Disabled(onClick == nil)
	if active {
		row.Background(p.AccentSoft)
	} else if onClick != nil && row.Hovered() {
		row.Background(p.FlatNavHoverBG)
	}
	row.Children(func() {
		ui.Icon(c, icon).Size(18, 18).TextColor(p.TextMuted).Shrink(0)
		ui.Text(c, tr(label)).FontSize(12).FontWeight(700).TextColor(p.Text).SingleLine().Grow(1)
		if count >= 0 {
			ui.Box(c).Padding(1, 6).Radius(999).Background(p.NeutralBadgeBG).Shrink(0).Children(func() {
				ui.Text(c, strconv.Itoa(count)).FontSize(12).FontWeight(600).TextColor(p.TextMuted)
			})
		}
		ui.Icon(c, icons.SVG(icons.ChevronUp)).Size(13, 13).TextColor(p.TextMuted).Shrink(0)
	})
	if onClick != nil && row.Clicked() {
		onClick()
	}
}

func (a *app) minimalSidebarEmptyHint(c *ui.Context, p palette) {
	ui.Column(c).WidthPercent(100).Padding(10, 10, 8, 10).Gap(3).Children(func() {
		if strings.TrimSpace(a.deviceQuery) != "" {
			tText(c, "No matching devices").FontSize(12).FontWeight(600).TextColor(p.Text)
			tText(c, "Try another name or ID.").FontSize(12).TextColor(p.TextMuted)
			return
		}
		tText(c, "No devices yet").FontSize(12).FontWeight(600).TextColor(p.Text)
		tText(c, "Add a computer or phone to get started.").FontSize(12).TextColor(p.TextMuted)
	})
}

func (a *app) minimalSidebarDeviceRow(c *ui.Context, p palette, d client.Device) {
	selected := d.ID == a.selected && a.activeNav == navWorkspace
	row := ui.ButtonBase(c).
		Label(d.Name).
		Tooltip(d.Name+" · "+devicePlatformLabel(d.Platform)).
		WidthPercent(100).
		Height(44).
		Padding(0, 6).
		Gap(8).
		Radius(8).
		AlignItems(ui.Center)
	if selected {
		row.Background(p.AccentSoft)
	} else if row.Hovered() {
		row.Background(p.FlatNavHoverBG)
		a.hoveredDeviceID = d.ID
	}
	nameColor := p.Text
	if selected {
		nameColor = p.AccentOnSurface
	}
	row.Children(func() {
		minimalStatusDot(c, p, d.Online, false)
		a.minimalSidebarDeviceThumb(c, p, d)
		ui.Text(c, d.Name).FontSize(12).FontWeight(600).TextColor(nameColor).SingleLine().TruncateMiddle().Grow(1)
	})
	if row.Clicked() {
		a.selected = d.ID
		a.connectMode = 0
		a.fleetStatusFilter = 0
		a.selectNav(navWorkspace)
	}
	if row.DoubleClicked() {
		a.connectWorkbenchDevice(d)
	}
}

func (a *app) minimalSidebarDeviceThumb(c *ui.Context, p palette, d client.Device) {
	thumb := ui.Column(c).
		Width(34).
		Height(24).
		Radius(6).
		Background(p.AccentSoft).
		Center().
		Shrink(0).
		Clip()
	if preview, ok := a.devicePreview(d.ID); ok {
		thumb.Children(func() {
			ui.Image(c, preview.Bitmap).Fill().Fit(ui.Cover)
		})
		return
	}
	thumb.Children(func() {
		ui.Icon(c, deviceIcon(d.Platform)).Size(14, 14).TextColor(p.AccentOnSurface)
	})
}

func (a *app) minimalSidebarAllDevicesRow(c *ui.Context, p palette, count int) {
	row := ui.ButtonBase(c).
		Label(tr("All devices")).
		WidthPercent(100).
		Height(38).
		Padding(0, 6).
		Gap(9).
		Radius(8).
		AlignItems(ui.Center)
	active := a.activeNav == navFleet && a.fleetStatusFilter == 0
	if active {
		row.Background(p.AccentSoft)
	} else if row.Hovered() {
		row.Background(p.FlatNavHoverBG)
	}
	fg := p.Text
	if active {
		fg = p.AccentOnSurface
	}
	row.Children(func() {
		ui.Box(c).Width(16).Shrink(0)
		well := ui.Column(c).Width(26).Height(26).Radius(7).Background(p.AccentSoft).Center().Shrink(0)
		well.Children(func() {
			ui.Icon(c, icons.SVG(icons.Grid)).Size(14, 14).TextColor(p.AccentOnSurface)
		})
		ui.Text(c, tr("All devices")).FontSize(12).FontWeight(600).TextColor(fg).Grow(1).SingleLine()
		if count > 0 {
			ui.Text(c, strconv.Itoa(count)).FontSize(12).FontWeight(600).TextColor(p.TextMuted)
		}
	})
	if row.Clicked() {
		a.fleetStatusFilter = 0
		a.selectNav(navFleet)
	}
}

func (a *app) minimalSidebarAssistRow(c *ui.Context, p palette, icon *ui.SVG, label string, active bool, onClick func()) {
	row := ui.ButtonBase(c).
		Label(tr(label)).
		WidthPercent(100).
		Height(38).
		Padding(0, 6).
		Gap(8).
		Radius(8).
		AlignItems(ui.Center)
	if active {
		row.Background(p.AccentSoft)
	} else if row.Hovered() {
		row.Background(p.FlatNavHoverBG)
	}
	fg := p.Text
	iconColor := p.AccentOnSurface
	if active {
		fg = p.AccentOnSurface
	}
	row.Children(func() {
		ui.Box(c).Width(18).Shrink(0)
		ui.Icon(c, icon).Size(17, 17).TextColor(iconColor).Shrink(0)
		ui.Text(c, tr(label)).FontSize(12).FontWeight(600).TextColor(fg).Grow(1).SingleLine()
	})
	if row.Clicked() {
		onClick()
	}
}

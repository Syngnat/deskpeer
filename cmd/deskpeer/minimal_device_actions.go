package main

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
)

// minimalDeviceMoreMenu renders the per-device overflow button used on grid cards.
// It keeps every device operation reachable in the Minimal layout: connect in each
// session kind, wake, copy the ID, rename, favorite and remove.
func (a *app) minimalDeviceMoreMenu(c *ui.Context, p palette, device client.Device) ui.Element {
	btn := ui.ButtonBase(c).
		Label(tr("Device actions")).
		Tooltip(tr("Device actions")).
		Width(26).
		Height(26).
		Radius(7).
		Center().
		Shrink(0)
	if btn.Pressed() {
		btn.Background(p.SurfacePressed)
	} else if btn.Hovered() {
		btn.Background(p.FlatNavHoverBG)
	}
	btn.Children(func() {
		ui.Icon(c, icons.SVG(icons.More)).Size(14, 14).TextColor(p.TextMuted)
	})
	if btn.Clicked() {
		a.minimal.deviceMenuOpen = false
		a.minimal.moreActionsOpen = false
		a.minimal.accountMenuOpen = false
		if a.minimal.cardMenuOpen && a.minimal.cardMenuDevice == device.ID {
			a.minimal.cardMenuOpen = false
		} else {
			a.minimal.cardMenuDevice = device.ID
			a.minimal.cardMenuOpen = true
		}
	}
	if a.minimal.cardMenuDevice == device.ID {
		ui.PopoverBase(c, btn, &a.minimal.cardMenuOpen, func(panel ui.Element) {
			minimalPopoverPanel(panel, p).AttachTo(btn, ui.AnchorBottomEnd, ui.AnchorTopEnd).Margin(4, 0, 0, 0)
			panel.Children(func() {
				a.minimalDeviceMenuRows(c, p, device, func() {
					a.minimal.cardMenuOpen = false
				})
			})
		})
	}
	return btn
}

// minimalDeviceMenuRows is the shared device action list for card and hero menus.
func (a *app) minimalDeviceMenuRows(c *ui.Context, p palette, device client.Device, closeMenu func()) {
	controllable := isRemoteControllableDevice(device) && !isMobilePlatform(device.Platform)
	offline := !device.Online
	canStart := controllable && !offline
	minimalMenuRow(c, p, icons.SVG(icons.Monitor), "Open workbench", false, func() {
		closeMenu()
		a.selected = device.ID
		a.fleetStatusFilter = 0
		a.selectNav(navWorkspace)
	})
	minimalMenuRowEnabled(c, p, icons.SVG(icons.ArrowLeftRight), "File transfer", false, canStart, func() {
		closeMenu()
		a.connectSessionKind = 3
		a.connectViewOnly = false
		a.connectWorkbenchDevice(device)
	})
	minimalMenuRowEnabled(c, p, icons.SVG(icons.Play), "View only", false, canStart, func() {
		closeMenu()
		a.connectSessionKind = 0
		a.connectViewOnly = true
		a.connectWorkbenchDevice(device)
		a.connectViewOnly = false
	})
	minimalMenuRowEnabled(c, p, icons.SVG(icons.Terminal), "Remote terminal", false, canStart, func() {
		closeMenu()
		a.connectSessionKind = 2
		a.connectViewOnly = false
		a.connectWorkbenchDevice(device)
	})
	minimalMenuRowEnabled(c, p, icons.SVG(icons.PortForward), "Port forwarding", false, canStart, func() {
		closeMenu()
		a.openPortForwardModal(device)
	})
	if isWoLRelayDevice(device) {
		a.minimalDeviceMenuNote(c, p, "WoL Gateway")
	} else if !controllable {
		a.minimalDeviceMenuNote(c, p, "Controller")
	} else if offline {
		a.minimalDeviceMenuNote(c, p, "Device offline")
	}
	inFlightUpdate := device.UpdateStatus != nil && protocol.IsRemoteUpdateInFlight(device.UpdateStatus.Phase)
	if a.isOwnedRemoteTargetForUpdate(device) && a.isRemoteHostOutdated(device) && device.Online && device.RemoteUpdateCapable && !inFlightUpdate {
		minimalMenuRow(c, p, icons.SVG(icons.Download), "Update host", false, func() {
			closeMenu()
			a.triggerSingleRemoteUpdate(device.ID)
		})
	}
	if !isWoLRelayDevice(device) && offline && strings.TrimSpace(device.MACAddress) != "" {
		minimalMenuRow(c, p, icons.SVG(icons.Power), "Wake", false, func() {
			closeMenu()
			a.wakeSingleDevice(device)
		})
	}
	minimalMenuRow(c, p, icons.SVG(icons.Copy), "Copy device ID", false, func() {
		closeMenu()
		a.minimalCopyDeviceID(device)
	})
	minimalMenuRow(c, p, icons.SVG(icons.Server), "Device details", false, func() {
		closeMenu()
		a.selected = device.ID
		a.minimal.detailsOpen = true
	})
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
}

func (a *app) minimalDeviceMenuNote(c *ui.Context, p palette, message string) {
	ui.Row(c).WidthPercent(100).Padding(0, 10).Children(func() {
		ui.Text(c, tr(message)).FontSize(12).TextColor(p.TextMuted).SingleLine()
	})
}

// minimalDeviceModals renders the rename, remove and details dialogs for every Minimal page.
func (a *app) minimalDeviceModals(c *ui.Context, p palette) {
	a.minimalRenameModal(c, p)
	a.minimalDeleteModal(c, p)
	a.minimalDetailsModal(c, p)
}

func (a *app) minimalDetailsModal(c *ui.Context, p palette) {
	if !a.minimal.detailsOpen {
		return
	}
	all, _ := a.minimalRemoteDevices()
	device, ok := selectedRemoteDevice(all, a.selected)
	if !ok {
		a.minimal.detailsOpen = false
		return
	}
	rows := [][2]string{
		{"Device name", device.Name},
		{"Status", minimalOnlineLabel(device)},
		{"Platform", devicePlatformLabel(device.Platform)},
		{"Device ID", minimalDeviceCodeLabel(device)},
		{"Version", formatFleetVersionMeta(device)},
		{"Group", strings.TrimSpace(device.GroupName)},
		{"MAC address", strings.TrimSpace(device.MACAddress)},
	}
	ui.DialogBase(c, &a.minimal.detailsOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(p.OverlayBG)
		panel.
			Width(440).
			MaxWidthPercent(92).
			Padding(20).
			Gap(12).
			Background(p.CardBG).
			Border(1, p.Border).
			Radius(16).
			Shadow(0, 16, 40, 0, p.CardShadow).
			Children(func() {
				ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(10).Children(func() {
					well := ui.Column(c).Width(40).Height(40).Radius(11).Background(p.AccentSoft).Center().Shrink(0)
					well.Children(func() {
						ui.Icon(c, deviceIcon(device.Platform)).Size(20, 20).TextColor(p.AccentOnSurface)
					})
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, device.Name).FontSize(16).FontWeight(700).TextColor(p.Text).SingleLine().TruncateMiddle()
						ui.Text(c, minimalDeviceMeta(device)).FontSize(12).TextColor(p.TextMuted).SingleLine().TruncateMiddle()
					})
				})
				minimalDivider(c, p)
				for _, row := range rows {
					if strings.TrimSpace(row[1]) == "" {
						continue
					}
					ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(10).Children(func() {
						ui.Text(c, tr(row[0])).FontSize(12).TextColor(p.TextMuted).Width(110).Shrink(0)
						ui.Text(c, row[1]).FontSize(12).TextColor(p.Text).Grow(1).SingleLine().TruncateMiddle()
					})
				}
				a.renderFleetInspectorRemoteUpdateAction(c, p, device)
				ui.Row(c).WidthPercent(100).Gap(8).Justify(ui.End).Children(func() {
					minimalPillButton(c, p, "Copy device ID", icons.SVG(icons.Copy), false, false, func() {
						a.minimalCopyDeviceID(device)
					}).Height(32)
					minimalPillButton(c, p, "Close", nil, true, false, func() {
						a.minimal.detailsOpen = false
					}).Height(32)
				})
			})
	})
}

func minimalDeviceCodeLabel(device client.Device) string {
	if code := guestCodeDigits(device.DeviceCode); len(code) == 9 {
		return formatRemoteCode(code)
	}
	return strings.TrimSpace(device.ID)
}

func (a *app) minimalRenameModal(c *ui.Context, p palette) {
	if !a.minimal.renameOpen || strings.TrimSpace(a.minimal.renameDeviceID) == "" {
		return
	}
	deviceID := a.minimal.renameDeviceID
	ui.DialogBase(c, &a.minimal.renameOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(p.OverlayBG)
		panel.
			Width(400).
			MaxWidthPercent(92).
			Padding(20).
			Gap(12).
			Background(p.CardBG).
			Border(1, p.Border).
			Radius(16).
			Shadow(0, 16, 40, 0, p.CardShadow).
			Children(func() {
				ui.Text(c, tr("Rename")).FontSize(16).FontWeight(700).TextColor(p.Text)
				textInputField(c, p, &a.fleetInspectorName, textInputOptions{
					Label:       "Device name",
					Placeholder: "Device name",
					Icon:        icons.SVG(icons.Monitor),
					Height:      40,
					AutoFocus:   true,
					OnSubmit:    func() { a.minimalSaveDeviceName(deviceID) },
				})
				ui.Row(c).WidthPercent(100).Gap(8).Justify(ui.End).Children(func() {
					minimalPillButton(c, p, "Cancel", nil, false, false, func() {
						a.minimal.renameOpen = false
					}).Height(32)
					minimalPillButton(c, p, "Save", nil, true, a.fleetInspectorSaving, func() {
						a.minimalSaveDeviceName(deviceID)
					}).Height(32)
				})
			})
	})
}

func (a *app) minimalSaveDeviceName(deviceID string) {
	if a.saveDeviceAlias(deviceID) {
		a.minimal.renameOpen = false
	}
}

func (a *app) minimalDeleteModal(c *ui.Context, p palette) {
	if !a.minimal.deleteOpen || strings.TrimSpace(a.minimal.deleteDeviceID) == "" {
		return
	}
	deviceID := a.minimal.deleteDeviceID
	deviceName := deviceID
	for _, d := range a.devices {
		if d.ID == deviceID {
			deviceName = d.Name
			break
		}
	}
	ui.DialogBase(c, &a.minimal.deleteOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(p.OverlayBG)
		panel.
			Width(420).
			MaxWidthPercent(92).
			Padding(20).
			Gap(12).
			Background(p.CardBG).
			Border(1, p.Border).
			Radius(16).
			Shadow(0, 16, 40, 0, p.CardShadow).
			Children(func() {
				ui.Text(c, tr("Remove device")).FontSize(16).FontWeight(700).TextColor(p.Text)
				ui.Text(c, trf("Remove %s from your account? Unattended sessions from this host will require re-enrollment.", deviceName)).
					FontSize(12).LineHeight(1.45).TextColor(p.TextMuted)
				ui.Row(c).WidthPercent(100).Gap(8).Justify(ui.End).Children(func() {
					minimalPillButton(c, p, "Cancel", nil, false, false, func() {
						a.minimal.deleteOpen = false
					}).Height(32)
					danger := ui.ButtonBase(c).
						Label(tr("Remove device")).
						Height(32).
						PaddingX(14).
						Radius(999).
						Center().
						Shrink(0).
						Disabled(a.busy).
						Background(p.Danger)
					if danger.Hovered() {
						danger.Background(p.Danger)
					}
					danger.Children(func() {
						ui.Text(c, tr("Remove device")).FontSize(12).FontWeight(600).TextColor(p.AccentText).SingleLine()
					})
					if !a.busy && danger.Clicked() {
						a.minimal.deleteOpen = false
						a.deleteDevice(deviceID)
					}
				})
			})
	})
}

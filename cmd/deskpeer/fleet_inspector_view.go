package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
)

const (
	fleetInspectorWidth = float32(336)
	fleetGridGap        = float32(14)
)

// fleetGridCardMetrics computes the column count and square card side length
// for the 12T My Devices grid so cards are generously sized 1:1 squares that
// never overflow the available viewport width.
func fleetGridCardMetrics(winW float32) (cols int, cardSize float32) {
	const (
		padX      = float32(28) // 14 left + 14 right
		scrollPad = float32(8)
		minSquare = float32(268)
		maxSquare = float32(340)
	)
	if winW <= 0 {
		return 2, 290
	}
	innerW := winW - fleetInspectorWidth - padX - scrollPad
	if innerW < minSquare {
		if innerW < 220 {
			return 1, 220
		}
		return 1, float32(int(innerW))
	}
	cols = int((innerW + fleetGridGap) / (minSquare + fleetGridGap))
	if cols < 2 {
		cols = 2
	}
	if cols > 4 {
		cols = 4
	}
	size := float32(int((innerW - float32(cols-1)*fleetGridGap) / float32(cols)))
	if size > maxSquare {
		size = maxSquare
	}
	if size < 220 {
		size = 220
	}
	return cols, size
}

func (a *app) renderFleetInspectorAliasAndGroup(c *ui.Context, p palette, device client.Device) {
	aliasDirty := strings.TrimSpace(a.fleetInspectorName) != strings.TrimSpace(device.Name)
	tField(c, "Device Alias", func() {
		ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Grow(1).MinWidth(0).Children(func() {
				textInputField(c, p, &a.fleetInspectorName, textInputOptions{
					Label:       "Device Alias",
					Placeholder: "Enter device alias",
					Height:      34,
					OnSubmit: func() {
						a.saveDeviceAlias(device.ID)
					},
				})
			})
			if aliasDirty {
				primaryButton(c, p, "Save", checkSVG, a.fleetInspectorSaving, func() {
					a.saveDeviceAlias(device.ID)
				}).Height(34).PaddingX(10).Shrink(0)
			} else {
				secondaryButton(c, p, "Save", checkSVG, a.fleetInspectorSaving, func() {
					a.saveDeviceAlias(device.ID)
				}).Height(34).PaddingX(10).Shrink(0)
			}
		})
	})

	tField(c, "Device Group", func() {
		textInputField(c, p, &a.fleetInspectorGroup, textInputOptions{
			Label:       "Device Group",
			Placeholder: "e.g. Lab / Home / Office",
			Height:      34,
			OnSubmit: func() {
				a.saveDeviceMetadata(device.ID)
			},
		})
	})
}

func (a *app) renderFleetInspectorMACSection(c *ui.Context, p palette, device client.Device) {
	tField(c, "Wake-on-LAN MAC", func() {
		ui.Column(c).WidthPercent(100).Gap(8).Children(func() {
			mode := a.fleetInspectorMACMode
			if craftedSegmentedFull(c, p, &mode, tr("Wake-on-LAN MAC"), "Auto-detect", "Manual input") {
				a.setFleetInspectorMACMode(mode, device)
			}

			macBody := ui.Column(c).WidthPercent(100).Gap(6)
			motion.ApplyContentSwap(macBody, fmt.Sprintf("12t-mac-mode-%d", a.fleetInspectorMACMode), reduceMotion12T(c)).Children(func() {
				if a.fleetInspectorMACMode == fleetMACModeManual {
					textInputField(c, p, &a.fleetInspectorMAC, textInputOptions{
						Label:       "Wake-on-LAN MAC",
						Placeholder: "AA:BB:CC:DD:EE:FF",
						Height:      34,
						OnSubmit: func() {
							a.saveDeviceMetadata(device.ID)
						},
					})
					return
				}

				// Auto-detect mode
				if len(device.MACCandidates) > 0 {
					if len(device.MACCandidates) > 1 {
						tText(c, "Select a detected network adapter").FontSize(11).TextColor(p.TextMuted)
					}
					ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
						for _, cand := range device.MACCandidates {
							mc := cand
							selected := strings.EqualFold(strings.TrimSpace(a.fleetInspectorMAC), strings.TrimSpace(mc.MAC))
							a.renderFleetMACCandidateRow(c, p, mc, selected)
						}
					})
					a.renderFleetWirelessMACHint(c, p, device)
					return
				}

				// No multi-MAC list reported yet (older agent/server or device not yet synced).
				savedMAC := strings.TrimSpace(a.fleetInspectorMAC)
				if savedMAC == "" {
					savedMAC = strings.TrimSpace(device.MACAddress)
				}
				ui.Column(c).WidthPercent(100).Padding(9, 10).Gap(3).Radius(8).Background(p.CardBG).Border(1, p.Border).Children(func() {
					if savedMAC != "" {
						ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Text(c, savedMAC).FontSize(12).FontWeight(650).TextColor(p.Text).SingleLine()
							ui.Box(c).Grow(1)
							pillBadge(c, p, tr("Auto-detected"), badgeAccent)
						})
						tText(c, "Switch to Manual input to enter a MAC address").FontSize(11).TextColor(p.TextMuted)
					} else {
						tText(c, "Waiting for device to report MAC address").FontSize(12).FontWeight(550).TextColor(p.Text)
						tText(c, "Switch to Manual input to enter a MAC address").FontSize(11).TextColor(p.TextMuted)
					}
				})
			})
			a.renderFleetWakeGatewaySelector(c, p, device)
		})
	})
}

func (a *app) renderFleetWirelessMACHint(c *ui.Context, p palette, device client.Device) {
	selectedMAC := strings.TrimSpace(a.fleetInspectorMAC)
	if selectedMAC == "" {
		return
	}
	selectedWireless := false
	for _, cand := range device.MACCandidates {
		if strings.EqualFold(strings.TrimSpace(cand.MAC), selectedMAC) {
			selectedWireless = !cand.Wired
			break
		}
	}
	if !selectedWireless {
		return
	}
	ui.Column(c).WidthPercent(100).Padding(8, 10).Radius(8).Background(p.AccentSoft).Border(1, p.AccentSoftBorder).Children(func() {
		ui.Text(c, tr("Wireless MAC may not wake powered-off PCs; switch to Wired NIC")).
			FontSize(12).TextColor(p.AccentOnSurface).LineHeight(1.35)
	})
}

func (a *app) renderFleetWakeGatewaySelector(c *ui.Context, p palette, device client.Device) {
	gateways := a.wolGatewayDevices()
	if len(gateways) == 0 {
		return
	}
	selectedRelay := a.preferredWakeRelayFor(device.ID)
	ui.Column(c).WidthPercent(100).Gap(6).Padding(4, 0, 0, 0).Children(func() {
		tText(c, "Wake Gateway").FontSize(11).FontWeight(600).TextColor(p.TextMuted)
		ui.Column(c).WidthPercent(100).Gap(4).Children(func() {
			a.renderFleetWakeGatewayRow(c, p, device.ID, "", tr("Auto (prefer online WoL gateway)"), true, true, selectedRelay == "")
			for _, gw := range gateways {
				g := gw
				a.renderFleetWakeGatewayRow(c, p, device.ID, g.ID, g.Name, false, g.Online, selectedRelay == g.ID)
			}
		})
	})
}

func (a *app) renderFleetWakeGatewayRow(c *ui.Context, p palette, deviceID, relayID, label string, isAuto, online, selected bool) {
	bg := p.CardBG
	border := p.Border
	if selected {
		bg = p.AccentSoft
		border = p.Accent
	}
	btn := ui.ButtonBase(c).
		Label(label).
		WidthPercent(100).
		Padding(7, 10).
		Radius(8).
		Background(bg).
		Border(1, border)
	if !selected && btn.Hovered() {
		btn.Background(p.SurfaceHover)
	}
	apply12TButtonMotion(c, btn, false)
	btn.Children(func() {
		ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
			dotBG := p.WindowBG
			dotBorder := p.ControlBorder
			if selected {
				dotBG = p.Accent
				dotBorder = p.Accent
			}
			ui.Box(c).Width(10).Height(10).Radius(5).Background(dotBG).Border(1, dotBorder).Shrink(0)
			ui.Text(c, label).FontSize(12).FontWeight(600).TextColor(p.Text).SingleLine().TruncateMiddle().Grow(1).MinWidth(0)
			if !isAuto {
				if online {
					pillBadge(c, p, tr("Online"), badgeSuccess)
				} else {
					pillBadge(c, p, tr("Offline"), badgeNeutral)
				}
			}
		})
	})
	if btn.Clicked() {
		a.setPreferredWakeRelay(deviceID, relayID)
	}
}

func (a *app) renderFleetMACCandidateRow(c *ui.Context, p palette, mc client.DeviceMACCandidate, selected bool) {
	bg := p.CardBG
	border := p.Border
	if selected {
		bg = p.AccentSoft
		border = p.Accent
	}
	title := strings.TrimSpace(mc.Interface)
	if title == "" {
		title = tr("Auto-detected")
	}
	label := fmt.Sprintf("%s %s", title, mc.MAC)
	btn := ui.ButtonBase(c).
		Label(label).
		WidthPercent(100).
		Padding(8, 10).
		Radius(8).
		Background(bg).
		Border(1, border)
	if !selected && btn.Hovered() {
		btn.Background(p.SurfaceHover)
	}
	apply12TButtonMotion(c, btn, false)
	btn.Children(func() {
		ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
			dotBG := p.WindowBG
			dotBorder := p.ControlBorder
			if selected {
				dotBG = p.Accent
				dotBorder = p.Accent
			}
			ui.Box(c).Width(10).Height(10).Radius(5).Background(dotBG).Border(1, dotBorder).Shrink(0)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).WidthPercent(100).Gap(5).AlignItems(ui.Center).Children(func() {
					ui.Text(c, title).FontSize(12).FontWeight(600).TextColor(p.Text).SingleLine().TruncateMiddle()
					if mc.Wired {
						pillBadge(c, p, tr("Wired"), badgeSuccess)
					} else if strings.TrimSpace(mc.Interface) != "" {
						pillBadge(c, p, tr("Wireless"), badgeNeutral)
					}
					if mc.Primary {
						pillBadge(c, p, tr("Primary"), badgeAccent)
					}
				})
				sub := mc.MAC
				if strings.TrimSpace(mc.IPv4) != "" {
					sub += " · " + mc.IPv4
				}
				ui.Text(c, sub).FontSize(12).FontWeight(550).TextColor(p.TextMuted).SingleLine().TruncateMiddle()
			})
		})
	})
	if btn.Clicked() {
		a.fleetInspectorMAC = mc.MAC
	}
}

package main

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
)

func (a *app) portForwardSidebarMeta() (string, badgeTone) {
	if mgr := a.portForwardManagerIfCreated(); mgr != nil {
		totalActive := 0
		for _, ov := range mgr.activeTunnelOverviews() {
			totalActive += ov.ActiveRules
		}
		if totalActive > 0 {
			return fmt.Sprintf("%d %s", totalActive, tr("active")), badgeSuccess
		}
	}
	if a.hostPortForwardEnabled {
		return tr("On"), badgeSuccess
	}
	return tr("Off"), badgeNeutral
}

func (a *app) settingsPortForwardPanel(c *ui.Context, p palette) {
	pf := a.buildBridgePortForwardGlobalSettingsState()
	act := a.buildBridgePortForwardGlobalSettingsActions().Safe()

	a.settingsPortForwardHostCard(c, p)
	a.settingsPortForwardActiveTunnelsCard(c, p, pf, act)
	a.settingsPortForwardGlobalRulesCard(c, p, pf, act)
}

func (a *app) settingsPortForwardHostCard(c *ui.Context, p palette) {
	elevatedCard(c, p, 16, 18, 12, func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				tText(c, "Host Port Forwarding Permissions").FontSize(13).FontWeight(700).TextColor(p.Text)
				tText(c, "Control whether remote devices can forward TCP ports through this computer.").FontSize(11).TextColor(p.TextMuted)
			})
			if a.hostPortForwardEnabled {
				ringStatusBadge(c, p, "Enabled", true)
			} else {
				ringStatusBadge(c, p, "Disabled", false)
			}
		})

		pfEnabled := a.hostPortForwardEnabled
		compactToggleRow(c, p, "Allow port forwarding on this PC",
			"Allow same-account devices (or explicitly approved external sessions) to forward TCP ports through this host.",
			&pfEnabled, a.setPersistentHostPortForwardEnabled)
		pfLoopOnly := a.hostPortForwardLoopbackOnly
		compactToggleRowDisabled(c, p, "Restrict port forwarding to 127.0.0.1 only",
			"When enabled, port forwarding can only access or bind loopback (127.0.0.1) on this PC and blocks remote LAN targets.",
			&pfLoopOnly, !a.hostPortForwardEnabled, a.setPersistentHostPortForwardLoopbackOnly)
	})
}

func (a *app) settingsPortForwardActiveTunnelsCard(
	c *ui.Context,
	p palette,
	pf uibridge.PortForwardGlobalSettingsState,
	act uibridge.PortForwardGlobalSettingsActions,
) {
	elevatedCard(c, p, 16, 18, 12, func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				tText(c, "Active Port Forwarding Tunnels").FontSize(13).FontWeight(700).TextColor(p.Text)
				tText(c, "Monitor active tunnels, local ports in use, and live traffic across all devices.").FontSize(11).TextColor(p.TextMuted)
			})
			if len(pf.ActiveTunnels) > 0 {
				dangerButton(c, p, "Disconnect all", nil, false, act.DisconnectAll).Height(28)
			} else {
				rawPillBadgeFull(c, p, fmt.Sprintf("0 %s", tr("active")), badgeNeutral)
			}
		})

		if len(pf.ActiveTunnels) == 0 {
			ui.Row(c).WidthPercent(100).Padding(12, 14).Radius(10).Gap(10).AlignItems(ui.Center).
				Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
				ui.Icon(c, icons.SVG(icons.PortForward)).Size(18, 18).TextColor(p.TextMuted).Shrink(0)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					tText(c, "No active port forwarding tunnels.").FontSize(12).FontWeight(650).TextColor(p.Text)
					tText(c, "Select a device in Workbench → Port forwarding to connect a tunnel.").FontSize(11).TextColor(p.TextMuted)
				})
			})
			return
		}

		ui.Column(c).WidthPercent(100).Gap(8).Children(func() {
			for _, ov := range pf.ActiveTunnels {
				devID := ov.DeviceID
				ui.Column(c).WidthPercent(100).Padding(10, 12).Radius(10).Gap(6).
					Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
					ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Text(c, ov.DeviceName).FontSize(12.5).FontWeight(700).TextColor(p.Text).Grow(1).SingleLine().TruncateMiddle()
						badgeLbl, badgeTone := legacyTunnelOverviewBadge(ov)
						rawPillBadgeFull(c, p, badgeLbl, badgeTone)
						secondaryButton(c, p, "Manage", nil, false, func() { act.OpenDevice(devID) }).Height(26)
						dangerButton(c, p, "Disconnect", nil, false, func() { act.DisconnectDevice(devID) }).Height(26)
					})
					ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
						portsText := tr("No active rules")
						if ov.OccupiedPorts != "" {
							portsText = fmt.Sprintf("%s: %s", tr("Ports"), ov.OccupiedPorts)
						}
						ui.Text(c, portsText).FontSize(11.5).FontWeight(600).TextColor(p.TextMuted).Grow(1).SingleLine().TruncateMiddle()
						metrics := fmt.Sprintf("%d %s · ↑%s ↓%s", ov.ActiveConns, tr("conns"), ov.BytesSentText, ov.BytesRecvText)
						ui.Text(c, metrics).FontSize(11.5).TextColor(p.TextMuted).SingleLine().Shrink(0)
					})
				})
			}
		})
	})
}

func legacyTunnelOverviewBadge(ov uibridge.PortForwardTunnelOverview) (string, badgeTone) {
	path := ov.TransportLabel
	if path == "" {
		path = "P2P"
	}
	switch ov.TunnelState {
	case pfTunnelConnected:
		if ov.TunnelMode == pfModeReused {
			return fmt.Sprintf("%s · %s (%s)", tr("Connected"), tr("Reused session"), path), badgeSuccess
		}
		return fmt.Sprintf("%s · %s (%s)", tr("Connected"), tr("Dedicated tunnel"), path), badgeSuccess
	case pfTunnelConnecting:
		return tr("Connecting…"), badgeAccent
	case pfTunnelError:
		return tr("Connection failed"), badgeDanger
	default:
		return tr("Disconnected"), badgeNeutral
	}
}

func (a *app) settingsPortForwardGlobalRulesCard(
	c *ui.Context,
	p palette,
	pf uibridge.PortForwardGlobalSettingsState,
	act uibridge.PortForwardGlobalSettingsActions,
) {
	elevatedCard(c, p, 16, 18, 12, func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				tText(c, "Global Mapping Rules").FontSize(13).FontWeight(700).TextColor(p.Text)
				tText(c, "Shared templates inherited automatically by every device unless overridden or disabled per device.").FontSize(11).TextColor(p.TextMuted)
			})
			if !pf.Editing {
				primaryButton(c, p, "Add global rule", icons.SVG(icons.Plus), false, act.StartNew).Height(30)
			}
		})

		if pf.Editing {
			a.settingsPortForwardGlobalForm(c, p, pf, act)
			return
		}

		if len(pf.GlobalRules) == 0 {
			ui.Column(c).WidthPercent(100).Padding(18, 14).Radius(10).Gap(8).Center().
				Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
				ui.Icon(c, icons.SVG(icons.PortForward)).Size(26, 26).TextColor(p.TextMuted)
				tText(c, "No global mapping rules yet").FontSize(13).FontWeight(700).TextColor(p.Text)
				tText(c, "Create reusable templates (such as SSH 22, MySQL 3306, or local dev server 3000) to inherit across devices.").
					FontSize(11.5).TextColor(p.TextMuted).MaxWidth(460).LineHeight(1.4)
				primaryButton(c, p, "Add first global rule", icons.SVG(icons.Plus), false, act.StartNew).Height(32)
			})
			return
		}

		ui.Column(c).WidthPercent(100).Gap(8).Children(func() {
			for _, item := range pf.GlobalRules {
				gid := item.ID
				ui.Column(c).WidthPercent(100).Padding(10, 12).Radius(10).Gap(6).
					Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
					ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
						dirLbl := tr("Forward L→R")
						dirTone := badgeAccent
						if item.Direction == "reverse" {
							dirLbl = tr("Reverse R→L")
							dirTone = badgeNeutral
						}
						rawPillBadgeFull(c, p, dirLbl, dirTone)
						ui.Text(c, item.Name).FontSize(12.5).FontWeight(700).TextColor(p.Text).Grow(1).SingleLine().TruncateMiddle()
						headerIconButton(c, p, icons.SVG(icons.Edit), "Edit", func() { act.StartEdit(gid) })
						headerIconButton(c, p, icons.SVG(icons.Trash), "Delete", func() { act.DeleteRule(gid) })
						compactToggleSwitch(c, p, item.Name, item.Enabled, false, func(next bool) {
							act.ToggleRule(gid, next)
						})
					})
					var ep string
					if item.Direction == "reverse" {
						ep = fmt.Sprintf("%s %s:%d  →  %s %s:%d", tr("Remote"), item.RemoteHost, item.RemotePort, tr("Local"), item.LocalHost, item.LocalPort)
					} else {
						ep = fmt.Sprintf("%s %s:%d  →  %s %s:%d", tr("Local"), item.LocalHost, item.LocalPort, tr("Remote"), item.RemoteHost, item.RemotePort)
					}
					ui.Text(c, ep).FontSize(11.5).FontWeight(600).TextColor(p.TextMuted).SingleLine().TruncateMiddle()
				})
			}
		})
	})
}

func (a *app) settingsPortForwardGlobalForm(
	c *ui.Context,
	p palette,
	pf uibridge.PortForwardGlobalSettingsState,
	act uibridge.PortForwardGlobalSettingsActions,
) {
	isReverse := pf.FormDirection == "reverse"
	dirIdx := 0
	if isReverse {
		dirIdx = 1
	}

	ui.Column(c).WidthPercent(100).Padding(14).Radius(11).Gap(10).
		Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
		title := "New global mapping rule"
		if pf.EditingID != "" {
			title = "Edit global mapping rule"
		}
		tText(c, title).FontSize(13).FontWeight(700).TextColor(p.Text)

		if craftedSegmentedFull(c, p, &dirIdx, tr("Direction"), "Access remote (Local → Remote)", "Expose local (Remote → Local)") {
			if dirIdx == 1 {
				act.SetDirection("reverse")
			} else {
				act.SetDirection("forward")
			}
		}

		// Fixed 2-line height so Forward <-> Reverse toggle stays anchor-stable (L-028).
		hint := tr("Listen on a local port and forward TCP traffic to a service reachable from the remote host (e.g. remote MySQL, NAS, Web UI).")
		if isReverse {
			hint = tr("Listen on a port on the remote host and forward incoming TCP connections back to a service running on your local computer.")
		}
		ui.Box(c).WidthPercent(100).MinHeight(38).Children(func() {
			ui.Text(c, hint).FontSize(11.5).TextColor(p.TextMuted).LineHeight(1.4)
		})

		textInputField(c, p, &a.pfGlobalUI.formName, textInputOptions{
			Label:       "Rule name",
			Placeholder: "e.g. Office MySQL / Home NAS / Local Dev Server",
			Icon:        icons.SVG(icons.Edit),
			Height:      35,
			OnSubmit:    act.SubmitForm,
			OnChange:    func() { a.pfGlobalUI.formErr = "" },
		})

		if !isReverse {
			ui.Row(c).WidthPercent(100).Gap(10).AlignItems(ui.End).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					tText(c, "Local listen port").FontSize(11.5).FontWeight(600).TextColor(p.TextMuted)
					textInputField(c, p, &a.pfGlobalUI.formLocalPort, textInputOptions{
						Label:       "Local listen port",
						Placeholder: "13306",
						Height:      35,
						OnSubmit:    act.SubmitForm,
						OnChange:    func() { a.pfGlobalUI.formErr = "" },
					})
				})
				ui.Box(c).Grow(2).MinWidth(0).Children(func() {
					lan := a.pfGlobalUI.formLocalExposeLAN
					compactToggleRow(c, p, "Allow local LAN access (0.0.0.0)", "Off binds 127.0.0.1 only (recommended).", &lan, act.SetLocalExposeLAN)
				})
			})
			ui.Row(c).WidthPercent(100).Gap(10).Children(func() {
				ui.Column(c).Grow(2).MinWidth(0).Gap(4).Children(func() {
					tText(c, "Remote target host").FontSize(11.5).FontWeight(600).TextColor(p.TextMuted)
					textInputField(c, p, &a.pfGlobalUI.formRemoteHost, textInputOptions{
						Label:       "Remote target host",
						Placeholder: "127.0.0.1",
						Icon:        serverSVG,
						Height:      35,
						OnSubmit:    act.SubmitForm,
						OnChange:    func() { a.pfGlobalUI.formErr = "" },
					})
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					tText(c, "Remote target port").FontSize(11.5).FontWeight(600).TextColor(p.TextMuted)
					textInputField(c, p, &a.pfGlobalUI.formRemotePort, textInputOptions{
						Label:       "Remote target port",
						Placeholder: "3306",
						Height:      35,
						OnSubmit:    act.SubmitForm,
						OnChange:    func() { a.pfGlobalUI.formErr = "" },
					})
				})
			})
		} else {
			ui.Row(c).WidthPercent(100).Gap(10).AlignItems(ui.End).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					tText(c, "Remote listen port").FontSize(11.5).FontWeight(600).TextColor(p.TextMuted)
					textInputField(c, p, &a.pfGlobalUI.formRemotePort, textInputOptions{
						Label:       "Remote listen port",
						Placeholder: "8080",
						Height:      35,
						OnSubmit:    act.SubmitForm,
						OnChange:    func() { a.pfGlobalUI.formErr = "" },
					})
				})
				ui.Box(c).Grow(2).MinWidth(0).Children(func() {
					lan := a.pfGlobalUI.formRemoteExposeLAN
					compactToggleRow(c, p, "Allow remote LAN access (0.0.0.0)", "Off binds 127.0.0.1 on the remote host.", &lan, act.SetRemoteExposeLAN)
				})
			})
			ui.Row(c).WidthPercent(100).Gap(10).Children(func() {
				ui.Column(c).Grow(2).MinWidth(0).Gap(4).Children(func() {
					tText(c, "Local target host").FontSize(11.5).FontWeight(600).TextColor(p.TextMuted)
					textInputField(c, p, &a.pfGlobalUI.formLocalHost, textInputOptions{
						Label:       "Local target host",
						Placeholder: "127.0.0.1",
						Icon:        icons.SVG(icons.Laptop),
						Height:      35,
						OnSubmit:    act.SubmitForm,
						OnChange:    func() { a.pfGlobalUI.formErr = "" },
					})
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					tText(c, "Local target port").FontSize(11.5).FontWeight(600).TextColor(p.TextMuted)
					textInputField(c, p, &a.pfGlobalUI.formLocalPort, textInputOptions{
						Label:       "Local target port",
						Placeholder: "3000",
						Height:      35,
						OnSubmit:    act.SubmitForm,
						OnChange:    func() { a.pfGlobalUI.formErr = "" },
					})
				})
			})
		}

		enableNow := a.pfGlobalUI.formEnableImmediately
		compactToggleRow(c, p, "Enable by default on inheriting devices",
			"Devices inheriting global rules will start this mapping automatically when connected.",
			&enableNow, act.SetEnableImmediately)

		if pf.FormErr != "" {
			ui.Text(c, pf.FormErr).FontSize(11.5).TextColor(p.Danger)
		}

		ui.Row(c).WidthPercent(100).Gap(8).Justify(ui.End).Children(func() {
			secondaryButton(c, p, "Cancel", nil, false, act.CancelEdit).Height(32)
			primaryButton(c, p, "Save global rule", checkSVG, false, act.SubmitForm).Height(32)
		})
	})
}

package settings

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderPortForwardPanel(c *ui.Context, tok styles.Tokens, st uibridge.AppState, act uibridge.Actions, reduceMotion bool) {
	s := st.Settings
	pf := s.PortForward
	pfAct := act.Settings.PortForward

	renderPortForwardHostPolicyCard(c, tok, s, act, reduceMotion)
	renderPortForwardActiveTunnelsCard(c, tok, pf, act, pfAct, reduceMotion)
	renderPortForwardGlobalRulesCard(c, tok, pf, act, pfAct, reduceMotion)
}

func renderPortForwardHostPolicyCard(
	c *ui.Context,
	tok styles.Tokens,
	s uibridge.SettingsState,
	act uibridge.Actions,
	reduceMotion bool,
) {
	kit.Card(c, tok, 20, 22, 14, func() {
		badgeLbl := act.Translate("Disabled")
		badgeTone := styles.ToneNeutral
		if s.HostPortForwardEnabled {
			badgeLbl = act.Translate("Enabled")
			badgeTone = styles.ToneSuccess
		}
		kit.SectionHeader(c, tok,
			act.Translate("Host Port Forwarding Permissions"),
			act.Translate("Control whether remote devices can forward TCP ports through this computer."),
			func() {
				kit.StatusPill(c, tok, badgeLbl, badgeTone, s.HostPortForwardEnabled)
			},
		)

		kit.ToggleRow(c, tok,
			act.Translate("Allow port forwarding on this PC"),
			act.Translate("Allow same-account devices (or explicitly approved external sessions) to forward TCP ports through this host."),
			s.HostPortForwardEnabled, false, reduceMotion, act.Settings.SetHostPortForwardEnabled,
		)
		kit.ToggleRow(c, tok,
			act.Translate("Restrict port forwarding to 127.0.0.1 only"),
			act.Translate("When enabled, port forwarding can only access or bind loopback (127.0.0.1) on this PC and blocks remote LAN targets."),
			s.HostPortForwardLoopbackOnly, !s.HostPortForwardEnabled, reduceMotion, act.Settings.SetHostPortForwardLoopbackOnly,
		)
	})
}

func renderPortForwardActiveTunnelsCard(
	c *ui.Context,
	tok styles.Tokens,
	pf uibridge.PortForwardGlobalSettingsState,
	act uibridge.Actions,
	pfAct uibridge.PortForwardGlobalSettingsActions,
	reduceMotion bool,
) {
	kit.Card(c, tok, 20, 22, 14, func() {
		kit.SectionHeader(c, tok,
			act.Translate("Active Port Forwarding Tunnels"),
			act.Translate("Monitor active tunnels, local ports in use, and live traffic across all devices."),
			func() {
				if len(pf.ActiveTunnels) > 0 {
					kit.DangerButton(c, tok, act.Translate("Disconnect all"), false, kit.ButtonOpts{
						Height:       30,
						ReduceMotion: reduceMotion,
					}, pfAct.DisconnectAll)
				} else {
					kit.StatusPill(c, tok, fmt.Sprintf("0 %s", act.Translate("active")), styles.ToneNeutral, false)
				}
			},
		)

		if len(pf.ActiveTunnels) == 0 {
			kit.GrooveRow(c, tok, 12, 14, 10, styles.RadiusMD, func() {
				ui.Icon(c, icons.SVG(icons.PortForward)).Size(18, 18).TextColor(tok.ColorTextMuted).Shrink(0)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, act.Translate("No active port forwarding tunnels.")).FontSize(styles.TextSM).FontWeight(650).TextColor(tok.ColorTextPrimary)
					ui.Text(c, act.Translate("Select a device in Workbench → Port forwarding to connect a tunnel.")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
				})
			})
			return
		}

		ui.Column(c).WidthPercent(100).Gap(10).Children(func() {
			for _, ov := range pf.ActiveTunnels {
				devID := ov.DeviceID
				kit.Groove(c, tok, 12, 14, 8, styles.RadiusMD, func() {
					ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Text(c, ov.DeviceName).FontSize(styles.TextSM).FontWeight(700).TextColor(tok.ColorTextPrimary).Grow(1).SingleLine().TruncateMiddle()
						lbl, tone, dot := n4TunnelOverviewPill(ov, act.Translate)
						kit.StatusPill(c, tok, lbl, tone, dot)
						kit.KeycapButton(c, tok, act.Translate("Manage"), kit.ButtonOpts{Height: 28, ReduceMotion: reduceMotion}, func() {
							pfAct.OpenDevice(devID)
						})
						kit.DangerButton(c, tok, act.Translate("Disconnect"), false, kit.ButtonOpts{Height: 28, ReduceMotion: reduceMotion}, func() {
							pfAct.DisconnectDevice(devID)
						})
					})
					ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
						portsText := act.Translate("No active rules")
						if ov.OccupiedPorts != "" {
							portsText = fmt.Sprintf("%s: %s", act.Translate("Ports"), ov.OccupiedPorts)
						}
						ui.Text(c, portsText).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextSecondary).Grow(1).SingleLine().TruncateMiddle()
						metrics := fmt.Sprintf("%d %s · ↑%s ↓%s", ov.ActiveConns, act.Translate("conns"), ov.BytesSentText, ov.BytesRecvText)
						ui.Text(c, metrics).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine().Shrink(0)
					})
				})
			}
		})
	})
}

func n4TunnelOverviewPill(ov uibridge.PortForwardTunnelOverview, tr func(string) string) (string, styles.Tone, bool) {
	path := ov.TransportLabel
	if path == "" {
		path = "P2P"
	}
	switch ov.TunnelState {
	case "connected":
		if ov.TunnelMode == "reused" {
			return fmt.Sprintf("%s · %s (%s)", tr("Connected"), tr("Reused session"), path), styles.ToneSuccess, true
		}
		return fmt.Sprintf("%s · %s (%s)", tr("Connected"), tr("Dedicated tunnel"), path), styles.ToneSuccess, true
	case "connecting":
		return tr("Connecting…"), styles.ToneAccent, true
	case "error":
		return tr("Connection failed"), styles.ToneDanger, true
	default:
		return tr("Disconnected"), styles.ToneNeutral, false
	}
}

func renderPortForwardGlobalRulesCard(
	c *ui.Context,
	tok styles.Tokens,
	pf uibridge.PortForwardGlobalSettingsState,
	act uibridge.Actions,
	pfAct uibridge.PortForwardGlobalSettingsActions,
	reduceMotion bool,
) {
	kit.Card(c, tok, 20, 22, 14, func() {
		kit.SectionHeader(c, tok,
			act.Translate("Global Mapping Rules"),
			act.Translate("Shared templates inherited automatically by every device unless overridden or disabled per device."),
			func() {
				if !pf.Editing {
					kit.PrimaryButton(c, tok, act.Translate("Add global rule"), kit.ButtonOpts{
						Icon:         icons.Plus,
						Height:       32,
						ReduceMotion: reduceMotion,
					}, pfAct.StartNew)
				}
			},
		)

		if pf.Editing {
			renderPortForwardGlobalForm(c, tok, pf, act, pfAct, reduceMotion)
			return
		}

		if len(pf.GlobalRules) == 0 {
			kit.Groove(c, tok, 20, 16, 8, styles.RadiusMD, func() {
				ui.Column(c).WidthPercent(100).Center().Gap(8).Children(func() {
					ui.Icon(c, icons.SVG(icons.PortForward)).Size(28, 28).TextColor(tok.ColorTextMuted)
					ui.Text(c, act.Translate("No global mapping rules yet")).FontSize(styles.TextSM).FontWeight(700).TextColor(tok.ColorTextPrimary)
					ui.Text(c, act.Translate("Create reusable templates (such as SSH 22, MySQL 3306, or local dev server 3000) to inherit across devices.")).
						FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).MaxWidth(460).LineHeight(1.4)
					kit.PrimaryButton(c, tok, act.Translate("Add first global rule"), kit.ButtonOpts{
						Icon:         icons.Plus,
						Height:       34,
						ReduceMotion: reduceMotion,
					}, pfAct.StartNew)
				})
			})
			return
		}

		ui.Column(c).WidthPercent(100).Gap(10).Children(func() {
			for _, item := range pf.GlobalRules {
				gid := item.ID
				kit.Groove(c, tok, 12, 14, 8, styles.RadiusMD, func() {
					ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(10).Children(func() {
						dirLbl := act.Translate("Forward L→R")
						dirTone := styles.ToneAccent
						if item.Direction == "reverse" {
							dirLbl = act.Translate("Reverse R→L")
							dirTone = styles.ToneWarning
						}
						kit.StatusPill(c, tok, dirLbl, dirTone, false)
						ui.Text(c, item.Name).FontSize(styles.TextSM).FontWeight(700).TextColor(tok.ColorTextPrimary).Grow(1).SingleLine().TruncateMiddle()
						kit.IconKeycap(c, tok, icons.Edit, act.Translate("Edit"), 28, false, false, reduceMotion, func() {
							pfAct.StartEdit(gid)
						})
						kit.IconKeycap(c, tok, icons.Trash, act.Translate("Delete"), 28, false, false, reduceMotion, func() {
							pfAct.DeleteRule(gid)
						})
						kit.ToggleSwitch(c, tok, item.Name, item.Enabled, false, reduceMotion, func(next bool) {
							pfAct.ToggleRule(gid, next)
						})
					})
					var ep string
					if item.Direction == "reverse" {
						ep = fmt.Sprintf("%s %s:%d  →  %s %s:%d", act.Translate("Remote"), item.RemoteHost, item.RemotePort, act.Translate("Local"), item.LocalHost, item.LocalPort)
					} else {
						ep = fmt.Sprintf("%s %s:%d  →  %s %s:%d", act.Translate("Local"), item.LocalHost, item.LocalPort, act.Translate("Remote"), item.RemoteHost, item.RemotePort)
					}
					ui.Text(c, ep).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextSecondary).SingleLine().TruncateMiddle()
				})
			}
		})
	})
}

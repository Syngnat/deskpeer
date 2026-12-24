package portforward

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// RenderModal renders the N4 Ceramic bidirectional TCP Port Forwarding modal.
// Shared cleanly by both RenderMainWindow and RenderSessionWindow via ui_n4/router.go.
func RenderModal(
	c *ui.Context,
	tok styles.Tokens,
	st uibridge.PortForwardState,
	act uibridge.PortForwardActions,
	tr func(string) string,
	reduceMotion bool,
) {
	if !st.Open {
		return
	}
	if tr == nil {
		tr = func(s string) string { return s }
	}
	kit.ModalOverlay(c, tok, tr("Port forwarding"), true, act.Close, func() {
		panel := ui.Column(c).
			Width(720).
			MaxWidthPercent(94).
			Height(560).
			MaxHeightPercent(90).
			Padding(22).
			Gap(14).
			Radius(styles.RadiusXL)
		styles.ApplySurface(panel, tok, styles.SurfaceModal, false, false).Children(func() {
			renderHeader(c, tok, st, act, tr, reduceMotion)
			renderTunnelStatusBanner(c, tok, st, act, tr, reduceMotion)
			kit.Divider(c, tok)

			modeKey := "pf-list"
			if st.Editing {
				modeKey = "pf-form"
			}
			body := ui.Column(c).WidthPercent(100).Grow(1).MinHeight(0)
			motion.ApplyContentSwap(body, modeKey, reduceMotion).Children(func() {
				if st.Editing {
					renderRuleForm(c, tok, st, act, tr, reduceMotion)
				} else {
					renderRuleList(c, tok, st, act, tr, reduceMotion)
				}
			})

			renderFooter(c, tok, st, act, tr, reduceMotion)
		})
	})
}

func renderHeader(
	c *ui.Context,
	tok styles.Tokens,
	st uibridge.PortForwardState,
	act uibridge.PortForwardActions,
	tr func(string) string,
	reduceMotion bool,
) {
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(10).Shrink(0).Children(func() {
		well := ui.Column(c).Width(38).Height(38).Radius(styles.RadiusMD).Center().Shrink(0)
		styles.ApplySurface(well, tok, styles.SurfaceKeycap, false, false).Children(func() {
			ui.Icon(c, icons.SVG(icons.PortForward)).Size(18, 18).TextColor(styles.ResolveTone(tok, styles.ToneAccent).FG)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tr("Port forwarding")).FontSize(styles.TextLG).FontWeight(700).TextColor(tok.ColorTextPrimary).SingleLine()
				pillLabel, pillTone, pillDot := tunnelStatusPill(st, tr)
				kit.StatusPill(c, tok, pillLabel, pillTone, pillDot)
			})
			sub := st.DeviceName
			if st.HostCapsKnown && st.HostLoopbackOnly {
				sub += " · " + tr("Remote host 127.0.0.1 only")
			}
			ui.Text(c, sub).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine().TruncateMiddle()
		})
		if !st.Editing {
			kit.PrimaryButton(c, tok, tr("Add mapping"), kit.ButtonOpts{
				Icon:         icons.Plus,
				Height:       34,
				ReduceMotion: reduceMotion,
			}, act.StartNew)
		}
		kit.IconKeycap(c, tok, icons.Close, tr("Close"), 32, true, false, reduceMotion, act.Close)
	})
}

func tunnelStatusPill(st uibridge.PortForwardState, tr func(string) string) (string, styles.Tone, bool) {
	path := st.TransportLabel
	if path == "" {
		path = "P2P"
	}
	switch st.TunnelState {
	case "connected":
		if st.TunnelMode == "reused" {
			return fmt.Sprintf("%s · %s (%s)", tr("Connected"), tr("Reused session"), path), styles.ToneSuccess, true
		}
		return fmt.Sprintf("%s · %s (%s)", tr("Connected"), tr("Dedicated tunnel"), path), styles.ToneSuccess, true
	case "connecting":
		return tr("Connecting…"), styles.ToneAccent, true
	case "error":
		return tr("Connection failed"), styles.ToneDanger, true
	default:
		if !st.DeviceOnline {
			return tr("Offline"), styles.ToneNeutral, false
		}
		return tr("Disconnected"), styles.ToneNeutral, false
	}
}

func renderTunnelStatusBanner(
	c *ui.Context,
	tok styles.Tokens,
	st uibridge.PortForwardState,
	act uibridge.PortForwardActions,
	tr func(string) string,
	reduceMotion bool,
) {
	if st.HostCapsKnown && !st.HostEnabled {
		kit.Banner(c, tok, icons.ShieldAlert,
			tr("Port forwarding disabled on remote host"),
			tr("Enable port forwarding in Settings → Port forwarding on the remote device."),
			styles.ToneWarning, nil,
		)
		return
	}
	if st.TunnelState == "error" && st.ErrorText != "" {
		ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Grow(1).MinWidth(0).Children(func() {
				kit.Banner(c, tok, icons.Alert, tr("Tunnel connection failed"), st.ErrorText, styles.ToneDanger, nil)
			})
			kit.KeycapButton(c, tok, tr("Retry"), kit.ButtonOpts{Height: 32, ReduceMotion: reduceMotion}, func() {
				act.Connect(st.ForceRelay)
			})
			if !st.ForceRelay {
				kit.KeycapButton(c, tok, tr("Retry via TURN"), kit.ButtonOpts{Height: 32, ReduceMotion: reduceMotion}, func() {
					act.Connect(true)
				})
			}
		})
	}
}

func renderRuleList(
	c *ui.Context,
	tok styles.Tokens,
	st uibridge.PortForwardState,
	act uibridge.PortForwardActions,
	tr func(string) string,
	reduceMotion bool,
) {
	ui.Column(c).Fill().Gap(10).Children(func() {
		renderInheritanceBar(c, tok, st, act, tr, reduceMotion)
		if len(st.Rules) == 0 {
			ui.Column(c).WidthPercent(100).Grow(1).Center().Gap(10).Padding(20).Children(func() {
				ui.Icon(c, icons.SVG(icons.PortForward)).Size(34, 34).TextColor(tok.ColorTextMuted)
				ui.Text(c, tr("No port forwarding rules yet")).FontSize(styles.TextMD).FontWeight(600).TextColor(tok.ColorTextPrimary)
				ui.Text(c, tr("Map remote TCP services (MySQL, SSH, NAS, Web UI) to local ports, or expose local services to the remote machine.")).
					FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).MaxWidth(440).LineHeight(1.45)
				kit.PrimaryButton(c, tok, tr("Add first mapping"), kit.ButtonOpts{
					Icon:         icons.Plus,
					Height:       36,
					ReduceMotion: reduceMotion,
				}, act.StartNew)
			})
			return
		}
		ui.Scroll(c).WidthPercent(100).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).WidthPercent(100).Gap(10).Children(func() {
				for _, item := range st.Rules {
					renderRuleRow(c, tok, item, act, tr, reduceMotion)
				}
			})
		})
	})
}

func renderInheritanceBar(
	c *ui.Context,
	tok styles.Tokens,
	st uibridge.PortForwardState,
	act uibridge.PortForwardActions,
	tr func(string) string,
	reduceMotion bool,
) {
	sub := tr("No global rules configured yet")
	if st.GlobalRuleCount > 0 {
		sub = fmt.Sprintf(tr("%d global templates available"), st.GlobalRuleCount)
	}
	kit.GrooveRow(c, tok, 10, 12, 10, styles.RadiusMD, func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, tr("Inherit global rules")).FontSize(styles.TextSM).FontWeight(650).TextColor(tok.ColorTextPrimary).SingleLine()
			ui.Text(c, sub).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine().TruncateMiddle()
		})
		kit.KeycapButton(c, tok, tr("Global rules"), kit.ButtonOpts{
			Icon:         icons.Settings,
			Height:       28,
			ReduceMotion: reduceMotion,
		}, act.OpenGlobalSettings)
		kit.ToggleSwitch(c, tok, tr("Inherit global rules"), st.InheritGlobal, false, reduceMotion, act.SetInheritGlobal)
	})
}

func renderRuleRow(
	c *ui.Context,
	tok styles.Tokens,
	item uibridge.PortForwardRuleItem,
	act uibridge.PortForwardActions,
	tr func(string) string,
	reduceMotion bool,
) {
	ruleID := item.ID
	globalID := item.GlobalRuleID
	kit.Groove(c, tok, 12, 14, 8, styles.RadiusMD, func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
			dirLbl := tr("Forward L→R")
			dirTone := styles.ToneAccent
			if item.Direction == "reverse" {
				dirLbl = tr("Reverse R→L")
				dirTone = styles.ToneWarning
			}
			kit.StatusPill(c, tok, dirLbl, dirTone, false)
			if item.IsGlobal {
				kit.StatusPill(c, tok, tr("Inherited"), styles.ToneNeutral, false)
				if item.Overridden {
					kit.StatusPill(c, tok, tr("Overridden"), styles.ToneAccent, false)
				}
			}
			ui.Text(c, item.Name).FontSize(styles.TextSM).FontWeight(700).TextColor(tok.ColorTextPrimary).Grow(1).SingleLine().TruncateMiddle()

			stLbl, stTone, stDot := ruleStateBadge(item, tr)
			kit.StatusPill(c, tok, stLbl, stTone, stDot)

			copyIc := icons.Copy
			copyTip := tr("Copy access address")
			if item.Copied {
				copyIc = icons.Check
				copyTip = tr("Copied")
			}
			kit.IconKeycap(c, tok, copyIc, copyTip, 28, false, item.Copied, reduceMotion, func() {
				act.CopyAddr(ruleID)
			})
			editTip := tr("Edit")
			if item.IsGlobal {
				editTip = tr("Override for this device")
			}
			kit.IconKeycap(c, tok, icons.Edit, editTip, 28, false, false, reduceMotion, func() {
				act.StartEdit(ruleID)
			})
			if item.IsGlobal {
				if item.Overridden {
					kit.IconKeycap(c, tok, icons.Refresh, tr("Reset to global"), 28, false, false, reduceMotion, func() {
						act.ResetGlobalOverride(globalID)
					})
				}
			} else {
				kit.IconKeycap(c, tok, icons.Trash, tr("Delete"), 28, false, false, reduceMotion, func() {
					act.DeleteRule(ruleID)
				})
			}
			kit.ToggleSwitch(c, tok, item.Name, item.Enabled, false, reduceMotion, func(next bool) {
				act.ToggleRule(ruleID, next)
			})
		})

		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(10).Children(func() {
			mappingText := formatMappingEndpoints(item, tr)
			ui.Text(c, mappingText).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextSecondary).Grow(1).SingleLine().TruncateMiddle()
			if item.State == "listening" {
				metrics := fmt.Sprintf("%d %s · ↑%s ↓%s", item.ActiveConns, tr("conns"), item.BytesSentText, item.BytesRecvText)
				ui.Text(c, metrics).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine().Shrink(0)
			}
		})

		if item.State == "error" && item.ErrorText != "" {
			ui.Text(c, item.ErrorText).FontSize(styles.TextXS).TextColor(styles.ResolveTone(tok, styles.ToneDanger).FG).LineHeight(1.35)
		}
	})
}

func ruleStateBadge(item uibridge.PortForwardRuleItem, tr func(string) string) (string, styles.Tone, bool) {
	switch item.State {
	case "listening":
		return tr("Active"), styles.ToneSuccess, true
	case "pending":
		return tr("Starting…"), styles.ToneAccent, true
	case "error":
		return tr("Error"), styles.ToneDanger, true
	default:
		if item.Enabled {
			return tr("Waiting"), styles.ToneNeutral, false
		}
		return tr("Paused"), styles.ToneNeutral, false
	}
}

func formatMappingEndpoints(item uibridge.PortForwardRuleItem, tr func(string) string) string {
	if item.Direction == "reverse" {
		return fmt.Sprintf("%s %s:%d  →  %s %s:%d", tr("Remote"), item.RemoteHost, item.RemotePort, tr("Local"), item.LocalHost, item.LocalPort)
	}
	return fmt.Sprintf("%s %s:%d  →  %s %s:%d", tr("Local"), item.LocalHost, item.LocalPort, tr("Remote"), item.RemoteHost, item.RemotePort)
}

func renderFooter(
	c *ui.Context,
	tok styles.Tokens,
	st uibridge.PortForwardState,
	act uibridge.PortForwardActions,
	tr func(string) string,
	reduceMotion bool,
) {
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
		if st.ActiveRuleCount > 0 {
			summary := fmt.Sprintf("%d %s · %d %s", st.ActiveRuleCount, tr("active rules"), st.ActiveConnCount, tr("active connections"))
			ui.Text(c, summary).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine()
		} else {
			ui.Text(c, tr("TCP end-to-end encrypted via WebRTC DataChannel")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine()
		}
		ui.Box(c).Grow(1)
		if st.TunnelState == "connected" || st.TunnelState == "connecting" {
			stopLbl := tr("Disconnect tunnel")
			if st.TunnelMode == "reused" {
				stopLbl = tr("Stop forwarding")
			}
			kit.DangerButton(c, tok, stopLbl, false, kit.ButtonOpts{Height: 32, ReduceMotion: reduceMotion}, act.Disconnect)
		} else if st.DeviceOnline {
			kit.KeycapButton(c, tok, tr("Connect tunnel"), kit.ButtonOpts{
				Icon:         icons.Play,
				Height:       32,
				ReduceMotion: reduceMotion,
			}, func() {
				act.Connect(st.ForceRelay)
			})
		}
	})
}

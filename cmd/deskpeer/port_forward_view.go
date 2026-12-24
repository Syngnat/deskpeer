package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
)

// portForwardModal renders the 12T & Minimal Port Forwarding modal using ui.DialogBase (L-082).
func (a *app) portForwardModal(c *ui.Context, p palette) {
	a.renderPortForwardModalForOwner(c, p, "main")
}

func (a *app) portForwardModalForSession(c *ui.Context, p palette, sessionID string) {
	if a == nil || strings.TrimSpace(sessionID) == "" {
		return
	}
	a.renderPortForwardModalForOwner(c, p, "session:"+strings.TrimSpace(sessionID))
}

func (a *app) renderPortForwardModalForOwner(c *ui.Context, p palette, owner string) {
	if a == nil || !a.pfUI.open || a.portForwardModalOwner() != owner {
		return
	}
	st := a.buildBridgePortForwardState()
	act := a.buildBridgePortForwardActions().Safe()
	open := true
	dialog := ui.DialogBase(c, &open, func(backdrop, panel ui.Element) {
		backdrop.Background(p.OverlayBG)
		apply12TDialogMotion(c, "port-forward-modal", backdrop, panel)
		panel.
			Width(720).
			MaxWidthPercent(94).
			Height(560).
			MaxHeightPercent(90).
			Padding(20).
			Gap(12).
			Radius(16).
			Background(p.CardBG).
			Border(1, p.Border).
			Shadow(0, 18, 44, 0, p.CardShadow).
			Children(func() {
				a.renderLegacyPortForwardHeader(c, p, st, act)
				a.renderLegacyPortForwardBanner(c, p, st, act)
				ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)

				modeKey := "12t-pf-list"
				if st.Editing {
					modeKey = "12t-pf-form"
				}
				body := ui.Column(c).WidthPercent(100).Grow(1).MinHeight(0)
				motion.ApplyContentSwap(body, modeKey, reduceMotion12T(c)).Children(func() {
					if st.Editing {
						a.renderLegacyPortForwardForm(c, p, st, act)
					} else {
						a.renderLegacyPortForwardList(c, p, st, act)
					}
				})

				ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)
				a.renderLegacyPortForwardFooter(c, p, st, act)
			})
	})
	dialog.Label(tr("Port forwarding"))
	if !open || dialog.Dismissed() {
		act.Close()
	}
}

func (a *app) renderLegacyPortForwardHeader(c *ui.Context, p palette, st uibridge.PortForwardState, act uibridge.PortForwardActions) {
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(10).Shrink(0).Children(func() {
		iconWell(c, p, icons.SVG(icons.PortForward), 36, st.TunnelState == pfTunnelConnected)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tr("Port forwarding")).FontSize(16).FontWeight(700).TextColor(p.Text).SingleLine()
				pillLbl, pillTone := legacyPortForwardTunnelBadge(st)
				rawPillBadgeFull(c, p, pillLbl, pillTone)
			})
			sub := st.DeviceName
			if st.HostCapsKnown && st.HostLoopbackOnly {
				sub += " · " + tr("Remote host 127.0.0.1 only")
			}
			ui.Text(c, sub).FontSize(12).TextColor(p.TextMuted).SingleLine().TruncateMiddle()
		})
		if !st.Editing {
			primaryButton(c, p, "Add mapping", icons.SVG(icons.Plus), false, act.StartNew).Height(32)
		}
		headerIconButton(c, p, closeSVG, "Close", act.Close)
	})
}

func legacyPortForwardTunnelBadge(st uibridge.PortForwardState) (string, badgeTone) {
	path := st.TransportLabel
	if path == "" {
		path = "P2P"
	}
	switch st.TunnelState {
	case pfTunnelConnected:
		if st.TunnelMode == pfModeReused {
			return fmt.Sprintf("%s · %s (%s)", tr("Connected"), tr("Reused session"), path), badgeSuccess
		}
		return fmt.Sprintf("%s · %s (%s)", tr("Connected"), tr("Dedicated tunnel"), path), badgeSuccess
	case pfTunnelConnecting:
		return tr("Connecting…"), badgeAccent
	case pfTunnelError:
		return tr("Connection failed"), badgeDanger
	default:
		if !st.DeviceOnline {
			return tr("Offline"), badgeNeutral
		}
		return tr("Disconnected"), badgeNeutral
	}
}

func (a *app) renderLegacyPortForwardBanner(c *ui.Context, p palette, st uibridge.PortForwardState, act uibridge.PortForwardActions) {
	if st.HostCapsKnown && !st.HostEnabled {
		ui.Row(c).WidthPercent(100).Padding(9, 12).Radius(9).Gap(8).AlignItems(ui.Center).
			Background(p.WarningSoft).Border(1, p.WarningBorder).Children(func() {
			ui.Icon(c, alertSVG).Size(15, 15).TextColor(p.Warning).Shrink(0)
			ui.Text(c, tr("Port forwarding disabled on remote host")+" — "+tr("Enable port forwarding in Settings → Port forwarding on the remote device.")).
				FontSize(12).TextColor(p.Text).Grow(1)
		})
		return
	}
	if st.TunnelState == pfTunnelError && st.ErrorText != "" {
		ui.Row(c).WidthPercent(100).Padding(9, 12).Radius(9).Gap(8).AlignItems(ui.Center).
			Background(p.DangerSoft).Border(1, p.DangerBorder).Children(func() {
			ui.Icon(c, alertSVG).Size(15, 15).TextColor(p.Danger).Shrink(0)
			ui.Text(c, st.ErrorText).FontSize(12).TextColor(p.Danger).Grow(1)
			secondaryButton(c, p, "Retry", refreshSVG, false, func() { act.Connect(st.ForceRelay) }).Height(28)
			if !st.ForceRelay {
				secondaryButton(c, p, "Retry via TURN", nil, false, func() { act.Connect(true) }).Height(28)
			}
		})
	}
}

func (a *app) renderLegacyPortForwardList(c *ui.Context, p palette, st uibridge.PortForwardState, act uibridge.PortForwardActions) {
	ui.Column(c).Fill().Gap(10).Children(func() {
		a.renderLegacyPortForwardInheritanceBar(c, p, st, act)
		if len(st.Rules) == 0 {
			ui.Column(c).WidthPercent(100).Grow(1).Center().Gap(10).Padding(20).Children(func() {
				ui.Icon(c, icons.SVG(icons.PortForward)).Size(32, 32).TextColor(p.TextMuted)
				tText(c, "No port forwarding rules yet").FontSize(14).FontWeight(700).TextColor(p.Text)
				tText(c, "Map remote TCP services (MySQL, SSH, NAS, Web UI) to local ports, or expose local services to the remote machine.").
					FontSize(12).TextColor(p.TextMuted).MaxWidth(440).LineHeight(1.45)
				primaryButton(c, p, "Add first mapping", icons.SVG(icons.Plus), false, act.StartNew).Height(34)
			})
			return
		}
		ui.Scroll(c).WidthPercent(100).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).WidthPercent(100).Gap(8).Children(func() {
				for _, item := range st.Rules {
					a.renderLegacyPortForwardRow(c, p, item, act)
				}
			})
		})
	})
}

func (a *app) renderLegacyPortForwardInheritanceBar(c *ui.Context, p palette, st uibridge.PortForwardState, act uibridge.PortForwardActions) {
	sub := tr("No global rules configured yet")
	if st.GlobalRuleCount > 0 {
		sub = trf("%d global templates available", st.GlobalRuleCount)
	}
	ui.Row(c).WidthPercent(100).Padding(8, 12).Radius(10).Gap(10).AlignItems(ui.Center).Shrink(0).
		Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			tText(c, "Inherit global rules").FontSize(12.5).FontWeight(650).TextColor(p.Text).SingleLine()
			ui.Text(c, sub).FontSize(11).TextColor(p.TextMuted).SingleLine().TruncateMiddle()
		})
		secondaryButton(c, p, "Global rules", settingsSVG, false, act.OpenGlobalSettings).Height(28)
		compactToggleSwitch(c, p, tr("Inherit global rules"), st.InheritGlobal, false, act.SetInheritGlobal)
	})
}

func (a *app) renderLegacyPortForwardRow(c *ui.Context, p palette, item uibridge.PortForwardRuleItem, act uibridge.PortForwardActions) {
	ruleID := item.ID
	globalID := item.GlobalRuleID
	ui.Column(c).WidthPercent(100).Padding(11, 13).Gap(7).Radius(11).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
			dirLbl := tr("Forward L→R")
			dirTone := badgeAccent
			if item.Direction == "reverse" {
				dirLbl = tr("Reverse R→L")
				dirTone = badgeNeutral
			}
			rawPillBadgeFull(c, p, dirLbl, dirTone)
			if item.IsGlobal {
				rawPillBadgeFull(c, p, tr("Inherited"), badgeNeutral)
				if item.Overridden {
					rawPillBadgeFull(c, p, tr("Overridden"), badgeAccent)
				}
			}
			ui.Text(c, item.Name).FontSize(13).FontWeight(700).TextColor(p.Text).Grow(1).SingleLine().TruncateMiddle()

			stLbl, stTone := legacyPortForwardRuleBadge(item)
			rawPillBadgeFull(c, p, stLbl, stTone)

			copyIc := copySVG
			copyLbl := "Copy access address"
			if item.Copied {
				copyIc = checkSVG
				copyLbl = "Copied"
			}
			headerIconButton(c, p, copyIc, copyLbl, func() { act.CopyAddr(ruleID) })
			editLbl := "Edit"
			if item.IsGlobal {
				editLbl = "Override for this device"
			}
			headerIconButton(c, p, icons.SVG(icons.Edit), editLbl, func() { act.StartEdit(ruleID) })
			if item.IsGlobal {
				if item.Overridden {
					headerIconButton(c, p, refreshSVG, "Reset to global", func() { act.ResetGlobalOverride(globalID) })
				}
			} else {
				headerIconButton(c, p, icons.SVG(icons.Trash), "Delete", func() { act.DeleteRule(ruleID) })
			}
			compactToggleSwitch(c, p, item.Name, item.Enabled, false, func(next bool) {
				act.ToggleRule(ruleID, next)
			})
		})

		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
			var ep string
			if item.Direction == "reverse" {
				ep = fmt.Sprintf("%s %s:%d  →  %s %s:%d", tr("Remote"), item.RemoteHost, item.RemotePort, tr("Local"), item.LocalHost, item.LocalPort)
			} else {
				ep = fmt.Sprintf("%s %s:%d  →  %s %s:%d", tr("Local"), item.LocalHost, item.LocalPort, tr("Remote"), item.RemoteHost, item.RemotePort)
			}
			ui.Text(c, ep).FontSize(12).FontWeight(600).TextColor(p.TextMuted).Grow(1).SingleLine().TruncateMiddle()
			if item.State == "listening" {
				metrics := fmt.Sprintf("%d %s · ↑%s ↓%s", item.ActiveConns, tr("conns"), item.BytesSentText, item.BytesRecvText)
				ui.Text(c, metrics).FontSize(12).TextColor(p.TextMuted).SingleLine().Shrink(0)
			}
		})

		if item.State == "error" && item.ErrorText != "" {
			ui.Text(c, item.ErrorText).FontSize(12).TextColor(p.Danger).LineHeight(1.35)
		}
	})
}

func legacyPortForwardRuleBadge(item uibridge.PortForwardRuleItem) (string, badgeTone) {
	switch item.State {
	case "listening":
		return tr("Active"), badgeSuccess
	case "pending":
		return tr("Starting…"), badgeAccent
	case "error":
		return tr("Error"), badgeDanger
	default:
		if item.Enabled {
			return tr("Waiting"), badgeNeutral
		}
		return tr("Paused"), badgeNeutral
	}
}

func (a *app) renderLegacyPortForwardForm(c *ui.Context, p palette, st uibridge.PortForwardState, act uibridge.PortForwardActions) {
	isReverse := st.FormDirection == "reverse"
	dirIdx := 0
	if isReverse {
		dirIdx = 1
	}
	ui.Scroll(c).WidthPercent(100).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).WidthPercent(100).Gap(10).Children(func() {
			title := "New port forwarding rule"
			if st.EditingGlobalOverride {
				title = "Override global rule (this device only)"
			} else if st.EditingID != "" {
				title = "Edit port forwarding rule"
			}
			tText(c, title).FontSize(14).FontWeight(700).TextColor(p.Text)

			if st.EditingGlobalOverride {
				ui.Column(c).WidthPercent(100).Padding(9, 12).Radius(9).Gap(5).
					Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
					ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
						dirText := tr("Access remote (Local → Remote)")
						dirTone := badgeAccent
						if isReverse {
							dirText = tr("Expose local (Remote → Local)")
							dirTone = badgeNeutral
						}
						rawPillBadgeFull(c, p, dirText, dirTone)
						ui.Text(c, st.FormName).FontSize(13).FontWeight(700).TextColor(p.Text).Grow(1).SingleLine().TruncateMiddle()
					})
					tText(c, "Changes here only apply to this device and will not modify the global template.").
						FontSize(11.5).TextColor(p.TextMuted).LineHeight(1.35)
				})
			} else {
				if craftedSegmentedFull(c, p, &dirIdx, tr("Direction"), "Access remote (Local → Remote)", "Expose local (Remote → Local)") {
					if dirIdx == 1 {
						act.SetDirection("reverse")
					} else {
						act.SetDirection("forward")
					}
				}

				// Reserve fixed 2-line box height so Forward <-> Reverse toggle stays anchor-stable (L-028).
				hint := tr("Listen on a local port and forward TCP traffic to a service reachable from the remote host (e.g. remote MySQL, NAS, Web UI).")
				if isReverse {
					hint = tr("Listen on a port on the remote host and forward incoming TCP connections back to a service running on your local computer.")
				}
				ui.Box(c).WidthPercent(100).MinHeight(38).Children(func() {
					ui.Text(c, hint).FontSize(12).TextColor(p.TextMuted).LineHeight(1.4)
				})

				textInputField(c, p, &a.pfUI.formName, textInputOptions{
					Label:       "Rule name",
					Placeholder: "e.g. Office MySQL / Home NAS / Local Dev Server",
					Icon:        icons.SVG(icons.Edit),
					Height:      36,
					OnSubmit:    act.SubmitForm,
					OnChange:    func() { a.pfUI.formErr = "" },
				})
			}

			if !isReverse {
				ui.Row(c).WidthPercent(100).Gap(10).AlignItems(ui.End).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
						tText(c, "Local listen port").FontSize(12).FontWeight(600).TextColor(p.TextMuted)
						textInputField(c, p, &a.pfUI.formLocalPort, textInputOptions{
							Label:       "Local listen port",
							Placeholder: "13306",
							Height:      36,
							OnSubmit:    act.SubmitForm,
							OnChange:    func() { a.pfUI.formErr = "" },
						})
					})
					ui.Box(c).Grow(2).MinWidth(0).Children(func() {
						lan := a.pfUI.formLocalExposeLAN
						compactToggleRow(c, p, "Allow local LAN access (0.0.0.0)", "Off binds 127.0.0.1 only (recommended).", &lan, act.SetLocalExposeLAN)
					})
				})
				ui.Row(c).WidthPercent(100).Gap(10).Children(func() {
					ui.Column(c).Grow(2).MinWidth(0).Gap(4).Children(func() {
						tText(c, "Remote target host").FontSize(12).FontWeight(600).TextColor(p.TextMuted)
						textInputField(c, p, &a.pfUI.formRemoteHost, textInputOptions{
							Label:       "Remote target host",
							Placeholder: "127.0.0.1",
							Icon:        serverSVG,
							Height:      36,
							OnSubmit:    act.SubmitForm,
							OnChange:    func() { a.pfUI.formErr = "" },
						})
					})
					ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
						tText(c, "Remote target port").FontSize(12).FontWeight(600).TextColor(p.TextMuted)
						textInputField(c, p, &a.pfUI.formRemotePort, textInputOptions{
							Label:       "Remote target port",
							Placeholder: "3306",
							Height:      36,
							OnSubmit:    act.SubmitForm,
							OnChange:    func() { a.pfUI.formErr = "" },
						})
					})
				})
			} else {
				ui.Row(c).WidthPercent(100).Gap(10).AlignItems(ui.End).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
						tText(c, "Remote listen port").FontSize(12).FontWeight(600).TextColor(p.TextMuted)
						textInputField(c, p, &a.pfUI.formRemotePort, textInputOptions{
							Label:       "Remote listen port",
							Placeholder: "8080",
							Height:      36,
							OnSubmit:    act.SubmitForm,
							OnChange:    func() { a.pfUI.formErr = "" },
						})
					})
					ui.Box(c).Grow(2).MinWidth(0).Children(func() {
						lanDisabled := st.HostCapsKnown && (st.HostLoopbackOnly || !st.HostAllowReverseLAN)
						lan := a.pfUI.formRemoteExposeLAN && !lanDisabled
						lanSub := "Off binds 127.0.0.1 on the remote host."
						if lanDisabled {
							lanSub = "Disabled by remote host loopback-only policy."
						}
						compactToggleRowDisabled(c, p, "Allow remote LAN access (0.0.0.0)", lanSub, &lan, lanDisabled, act.SetRemoteExposeLAN)
					})
				})
				ui.Row(c).WidthPercent(100).Gap(10).Children(func() {
					ui.Column(c).Grow(2).MinWidth(0).Gap(4).Children(func() {
						tText(c, "Local target host").FontSize(12).FontWeight(600).TextColor(p.TextMuted)
						textInputField(c, p, &a.pfUI.formLocalHost, textInputOptions{
							Label:       "Local target host",
							Placeholder: "127.0.0.1",
							Icon:        icons.SVG(icons.Laptop),
							Height:      36,
							OnSubmit:    act.SubmitForm,
							OnChange:    func() { a.pfUI.formErr = "" },
						})
					})
					ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
						tText(c, "Local target port").FontSize(12).FontWeight(600).TextColor(p.TextMuted)
						textInputField(c, p, &a.pfUI.formLocalPort, textInputOptions{
							Label:       "Local target port",
							Placeholder: "3000",
							Height:      36,
							OnSubmit:    act.SubmitForm,
							OnChange:    func() { a.pfUI.formErr = "" },
						})
					})
				})
			}

			enableNow := a.pfUI.formEnableImmediately
			enableTitle := "Enable immediately after saving"
			if st.EditingGlobalOverride {
				enableTitle = "Enable on this device"
			}
			compactToggleRow(c, p, enableTitle, "Start forwarding right away as soon as the tunnel is connected.", &enableNow, act.SetEnableImmediately)

			if st.FormErr != "" {
				ui.Text(c, st.FormErr).FontSize(12).TextColor(p.Danger)
			}

			ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
				if st.EditingGlobalOverride && st.EditingGlobalRuleID != "" {
					gid := st.EditingGlobalRuleID
					secondaryButton(c, p, "Reset to global", refreshSVG, false, func() {
						act.ResetGlobalOverride(gid)
					}).Height(34)
				}
				ui.Box(c).Grow(1)
				secondaryButton(c, p, "Cancel", nil, false, act.CancelEdit).Height(34)
				saveLbl := "Save rule"
				if st.EditingGlobalOverride {
					saveLbl = "Save override"
				} else if a.pfUI.formEnableImmediately {
					saveLbl = "Save & enable"
				}
				primaryButton(c, p, saveLbl, checkSVG, false, act.SubmitForm).Height(34)
			})
		})
	})
}

func (a *app) renderLegacyPortForwardFooter(c *ui.Context, p palette, st uibridge.PortForwardState, act uibridge.PortForwardActions) {
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
		if st.ActiveRuleCount > 0 {
			summary := fmt.Sprintf("%d %s · %d %s", st.ActiveRuleCount, tr("active rules"), st.ActiveConnCount, tr("active connections"))
			ui.Text(c, summary).FontSize(12).TextColor(p.TextMuted).SingleLine()
		} else {
			tText(c, "TCP end-to-end encrypted via WebRTC DataChannel").FontSize(12).TextColor(p.TextMuted).SingleLine()
		}
		ui.Box(c).Grow(1)
		if st.TunnelState == pfTunnelConnected || st.TunnelState == pfTunnelConnecting {
			stopLbl := "Disconnect tunnel"
			if st.TunnelMode == pfModeReused {
				stopLbl = "Stop forwarding"
			}
			dangerButton(c, p, stopLbl, nil, false, act.Disconnect).Height(32)
		} else if st.DeviceOnline {
			secondaryButton(c, p, "Connect tunnel", playSVG, false, func() { act.Connect(st.ForceRelay) }).Height(32)
		}
	})
}

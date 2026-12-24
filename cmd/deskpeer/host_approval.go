package main

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/protocol"
)

func (a *app) watchHostApproval() {
	lastOpen := false
	lastSession := ""
	for !a.quitting.Load() {
		state, err := hostsession.LoadApproval(hostsession.ApprovalStatePath())
		open := err == nil && state.Live(time.Now())
		if open != lastOpen || state.SessionID != lastSession {
			lastOpen = open
			lastSession = state.SessionID
			a.update(func() {
				a.applyHostApproval(state, open)
			})
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func (a *app) applyHostApproval(state hostsession.ApprovalState, open bool) {
	if a.quitting.Load() {
		return
	}
	if !open {
		if a.hostApprovalOpen {
			a.hostApprovalOpen = false
			a.hostApproval = hostsession.ApprovalState{}
			a.hostApprovalSubmitting = false
			a.hostApprovalError = ""
			a.hostApprovalPermissions = protocol.Permissions{}
			a.hostApprovalTrust = false
		}
		return
	}
	newRequest := !a.hostApprovalOpen || a.hostApproval.SessionID != state.SessionID
	a.hostApproval = state
	a.hostApprovalOpen = true
	if newRequest {
		a.hostApprovalSubmitting = false
		a.hostApprovalError = ""
		if state.IsAgentCLI() {
			a.hostApprovalPermissions = protocol.AgentOnlyPermissions()
		} else if state.IsShell() {
			a.hostApprovalPermissions = protocol.ShellOnlyPermissions()
		} else if state.IsFiles() {
			a.hostApprovalPermissions = protocol.FilesOnlyPermissions()
		} else if state.IsPortForward() {
			a.hostApprovalPermissions = protocol.PortForwardOnlyPermissions()
		} else {
			a.hostApprovalPermissions = state.Permissions.OrAllWhenEmpty()
		}
		a.hostApprovalTrust = false
		a.updates.open = false
		a.showMainWindow()
		if a.win != nil {
			a.win.Focus()
		}
	}
}

// hostApprovalModal implements D05: 12T Obsidian & Rose-Gold Manual Attended Approval Dialog.
// Clicking the backdrop or pressing Escape never dismisses or rejects the request.
func (a *app) hostApprovalModal(c *ui.Context, p palette) {
	if !a.hostApprovalOpen {
		return
	}
	if a.hostApproval.IsDeviceGrant() {
		a.hostDeviceGrantModal(c, p)
		return
	}
	submitting := a.hostApprovalSubmitting
	isAgent := a.hostApproval.IsAgentCLI()
	isShell := a.hostApproval.IsShell()
	isFiles := a.hostApproval.IsFiles()
	isPF := a.hostApproval.IsPortForward()
	dialogLabel := tr("Remote control request")
	if isAgent {
		dialogLabel = tr("Remote Agent CLI request")
	} else if isShell {
		dialogLabel = tr("Remote Shell request")
	} else if isFiles {
		dialogLabel = tr("Remote File Transfer request")
	} else if isPF {
		dialogLabel = tr("Port Forwarding request")
	}
	ui.Overlay(c, func() {
		backdrop := ui.Box(c).
			Absolute().Left(0).Top(0).Right(0).Bottom(0).
			Center().
			Modal().
			Background(ui.RGBA(10, 8, 14, 0.62))
		backdrop.Children(func() {
			panel := ui.Box(c).
				Role(ui.RoleDialog).
				Label(dialogLabel).
				Width(810).
				MaxWidthPercent(96).
				Height(540).
				MaxHeightPercent(92).
				Background(p.CardBG).
				Border(1, p.AccentSoftBorder).
				Radius(22).
				Shadow(0, 20, 52, 0, ui.RGBA(0, 0, 0, 0.45))
			apply12TDialogMotion(c, "host-approval", backdrop, panel)
			panel.Children(func() {
				ui.Row(c).WidthPercent(100).HeightPercent(100).Children(func() {
					approvalBrandPanel(c, p, isAgent, isShell, isFiles, isPF)
					approvalContentPanel(c, a, p, submitting, isAgent, isShell, isFiles, isPF)
				})
			})
		})
	})
}

func approvalBrandPanel(c *ui.Context, _ palette, isAgent, isShell, isFiles, isPF bool) {
	obsidianTop := ui.Hex("#241B2B")
	obsidianBot := ui.Hex("#141117")
	rose := ui.Hex("#F0A66D")
	textPrimary := ui.Hex("#F6EFFA")
	textMuted := ui.Hex("#A498B0")

	ui.Column(c).
		Width(258).
		HeightPercent(100).
		Padding(24).
		Radius(22, 0, 0, 22).
		LinearGradient(ui.LinearGradient{
			From:  obsidianTop,
			To:    obsidianBot,
			Angle: 155,
			Oklab: true,
		}).
		Children(func() {
			ui.Row(c).Gap(9).AlignItems(ui.Center).Children(func() {
				ui.Column(c).
					Width(30).
					Height(30).
					Radius(9).
					Background(ui.Hex("#FDF9EE")).
					Border(1, ui.Hex("#E8DFCE")).
					Center().
					Children(func() {
						ui.Image(c, deskpeerBrandSVG).Size(23, 23).Fit(ui.Contain)
					})
				ui.Text(c, "DeskPeer · 12T").FontSize(12.5).FontWeight(700).TextColor(textPrimary)
			})

			ui.Box(c).Height(26).Shrink(0)

			ui.Column(c).Gap(7).Children(func() {
				ui.Text(c, tr("ZERO-TRUST ENCLAVE")).FontSize(9).FontWeight(700).LetterSpacing(1.4).TextColor(rose)
				if isAgent {
					tText(c, "Remote Agent CLI request").FontSize(22).FontWeight(700).LineHeight(1.22).TextColor(textPrimary)
					tText(c, "Another device wants to run whitelisted AI CLIs in your allowed workspaces.").FontSize(11).LineHeight(1.5).TextColor(textMuted)
				} else if isShell {
					tText(c, "Remote Shell request (video-free command line)").FontSize(20).FontWeight(700).LineHeight(1.25).TextColor(textPrimary)
					tText(c, "Another device wants to open an interactive command-line shell on this PC without screen sharing.").FontSize(11).LineHeight(1.5).TextColor(textMuted)
				} else if isFiles {
					tText(c, "Remote File Transfer request").FontSize(22).FontWeight(700).LineHeight(1.22).TextColor(textPrimary)
					tText(c, "Another device wants to browse and transfer files on this PC without screen sharing or input control.").FontSize(11).LineHeight(1.5).TextColor(textMuted)
				} else if isPF {
					tText(c, "Port Forwarding request").FontSize(22).FontWeight(700).LineHeight(1.22).TextColor(textPrimary)
					tText(c, "Another device wants to forward TCP ports through this PC without screen sharing, input, or file access.").FontSize(11).LineHeight(1.5).TextColor(textMuted)
				} else {
					tText(c, "Remote control request").FontSize(22).FontWeight(700).LineHeight(1.22).TextColor(textPrimary)
					tText(c, "Another device wants to connect securely and control this PC.").FontSize(11).LineHeight(1.5).TextColor(textMuted)
				}
			})

			ui.Column(c).WidthPercent(100).Grow(1).Center().Children(func() {
				ui.Column(c).
					WidthPercent(100).
					Padding(14, 15).
					Gap(8).
					Radius(14).
					Background(ui.RGBA(255, 255, 255, 0.04)).
					Border(1, ui.RGBA(240, 166, 109, 0.24)).
					Children(func() {
						ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
							ui.Icon(c, shieldSVG).Size(15, 15).TextColor(rose)
							tText(c, "Manual confirmation required").FontSize(12).FontWeight(700).TextColor(textPrimary)
						})
						tText(c, "No automatic decline. Connection only proceeds after you approve.").FontSize(10.5).LineHeight(1.5).TextColor(textMuted)
					})
			})

			ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Width(6).Height(6).Radius(3).Background(ui.Hex("#34D399"))
				tText(c, "P2P · E2EE").FontSize(10).TextColor(textMuted)
			})
		})
}

func approvalContentPanel(c *ui.Context, a *app, p palette, submitting, isAgent, isShell, isFiles, isPF bool) {
	callerName := a.hostApproval.ControllerName
	if callerName == "" {
		callerName = tr("Device") + " " + approvalShortID(a.hostApproval.ControllerID)
	}
	callerSub := trf("Controller · Session %s", approvalShortID(a.hostApproval.SessionID))
	if a.hostApproval.ControllerOS != "" {
		callerSub = devicePlatformLabel(a.hostApproval.ControllerOS) + " · " + callerSub
	}
	if a.hostApproval.ControllerEmail != "" {
		callerSub = a.hostApproval.ControllerEmail + " · " + callerSub
	}
	fp := a.hostApproval.ControllerFingerprint
	if fp == "" {
		fp = "Ed25519 · DTLS-SRTP"
	}

	ui.Column(c).
		Grow(1).
		HeightPercent(100).
		Padding(20, 22, 18, 22).
		Radius(0, 22, 22, 0).
		Background(p.CardBG).
		Children(func() {
			ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
				tText(c, "Security check").FontSize(11).FontWeight(650).TextColor(p.Accent)
				ui.Box(c).Grow(1)
				hint := hostSessionTransport(a.hostApproval.TransportHint)
				if hint == "" {
					hint = "P2P Direct"
				}
				pillBadge(c, p, hint, badgeAccent)
			})

			ui.Box(c).Height(10).Shrink(0)

			// Rich Caller Identity Card
			ui.Column(c).
				WidthPercent(100).
				Padding(11, 13).
				Gap(6).
				Background(p.SurfaceSubtle).
				Border(1, p.Border).
				Radius(12).
				Children(func() {
					ui.Row(c).WidthPercent(100).Gap(10).AlignItems(ui.Center).Children(func() {
						iconWell(c, p, deviceIcon(a.hostApproval.ControllerOS), 36, true)
						ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
							ui.Text(c, callerName).FontSize(13.5).FontWeight(700).TextColor(p.Text).SingleLine().TruncateMiddle()
							ui.Text(c, callerSub).FontSize(10).TextColor(p.TextMuted).SingleLine().TruncateMiddle()
						})
					})
					ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, keySVG).Size(12, 12).TextColor(p.Accent)
						ui.Text(c, tr("Fingerprint: ")+fp).FontSize(10).FontWeight(600).TextColor(p.TextMuted).SingleLine().TruncateMiddle()
					})
				})

			ui.Box(c).Height(12).Shrink(0)
			if isAgent {
				tText(c, "Allow this device to run Agent CLIs?").FontSize(18).FontWeight(700).TextColor(p.Text)
				ui.Box(c).Height(10).Shrink(0)
				ui.Column(c).
					WidthPercent(100).
					Padding(12, 14).
					Gap(6).
					Background(p.AccentSoft).
					Border(1, p.AccentSoftBorder).
					Radius(12).
					Children(func() {
						tText(c, "Remote Agent CLI scope").FontSize(12).FontWeight(700).TextColor(p.Accent)
						tText(c, "Whitelisted AI CLIs in allowed workspaces · No screen/input/shell").FontSize(11.5).LineHeight(1.45).TextColor(p.Text)
					})
			} else if isShell {
				tText(c, "Allow this device to open a Remote Shell?").FontSize(18).FontWeight(700).TextColor(p.Text)
				ui.Box(c).Height(10).Shrink(0)
				ui.Column(c).
					WidthPercent(100).
					Padding(12, 14).
					Gap(6).
					Background(p.AccentSoft).
					Border(1, p.AccentSoftBorder).
					Radius(12).
					Children(func() {
						tText(c, "Remote Shell scope").FontSize(12).FontWeight(700).TextColor(p.Accent)
						tText(c, "Interactive command-line shell · No screen/mouse/keyboard/files").FontSize(11.5).LineHeight(1.45).TextColor(p.Text)
					})
			} else if isFiles {
				tText(c, "Allow this device to transfer files?").FontSize(18).FontWeight(700).TextColor(p.Text)
				ui.Box(c).Height(10).Shrink(0)
				ui.Column(c).
					WidthPercent(100).
					Padding(12, 14).
					Gap(6).
					Background(p.AccentSoft).
					Border(1, p.AccentSoftBorder).
					Radius(12).
					Children(func() {
						tText(c, "Remote File Transfer scope").FontSize(12).FontWeight(700).TextColor(p.Accent)
						tText(c, "Browse and transfer files · No screen/mouse/keyboard/shell").FontSize(11.5).LineHeight(1.45).TextColor(p.Text)
					})
			} else if isPF {
				tText(c, "Allow this device to forward TCP ports?").FontSize(18).FontWeight(700).TextColor(p.Text)
				ui.Box(c).Height(10).Shrink(0)
				ui.Column(c).
					WidthPercent(100).
					Padding(12, 14).
					Gap(6).
					Background(p.AccentSoft).
					Border(1, p.AccentSoftBorder).
					Radius(12).
					Children(func() {
						tText(c, "Port Forwarding scope").FontSize(12).FontWeight(700).TextColor(p.Accent)
						tText(c, "Bidirectional TCP port forwarding · No screen/mouse/keyboard/files").FontSize(11.5).LineHeight(1.45).TextColor(p.Text)
					})
			} else {
				tText(c, "Allow this device to control this PC?").FontSize(18).FontWeight(700).TextColor(p.Text)
				ui.Box(c).Height(6).Shrink(0)

				ui.Row(c).WidthPercent(100).Gap(8).Children(func() {
					approvalPermissionToggle(c, p, &a.hostApprovalPermissions.Mouse, "Mouse control", "Allow pointer movement, clicks, and scrolling.", submitting)
					approvalPermissionToggle(c, p, &a.hostApprovalPermissions.Keyboard, "Keyboard input", "Allow typing and keyboard shortcuts.", submitting)
				})
				ui.Box(c).Height(6).Shrink(0)
				ui.Row(c).WidthPercent(100).Gap(8).Children(func() {
					approvalPermissionToggle(c, p, &a.hostApprovalPermissions.Clipboard, "Text & image clipboard", "Allow copying text and images in both directions.", submitting)
					approvalPermissionToggle(c, p, &a.hostApprovalPermissions.Files, "File transfer", "Allow sending and receiving files from the session toolbar.", submitting)
				})
				ui.Box(c).Height(6).Shrink(0)
				ui.Row(c).WidthPercent(100).Gap(8).Children(func() {
					approvalPermissionToggle(c, p, &a.hostApprovalPermissions.AudioSystem, "System audio", "Allow the controller to hear system audio.", submitting)
					approvalPermissionToggle(c, p, &a.hostApprovalPermissions.PortForward, "Port forwarding", "Allow TCP port forwarding through this PC.", submitting)
				})

				ui.Box(c).Height(8).Shrink(0)
				if !strings.HasPrefix(a.hostApproval.ControllerID, "guest-") {
					tCheckbox(c, &a.hostApprovalTrust, "Trust this controller")
				}
			}

			ui.Box(c).Grow(1)

			if a.hostApprovalError != "" {
				tText(c, a.hostApprovalError).FontSize(10.5).TextColor(p.Danger)
				ui.Box(c).Height(4).Shrink(0)
			}

			ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
				dangerButton(c, p, "Decline Access", closeSVG, submitting, func() {
					a.decideHostApproval(false)
				}).Height(36)
				ui.Box(c).Grow(1)
				if isAgent {
					primaryButton(c, p, "Allow Agent CLI", arrowRightSVG, submitting, func() {
						a.decideHostApproval(true)
					}).Height(36)
				} else if isShell {
					primaryButton(c, p, "Allow Remote Shell", arrowRightSVG, submitting, func() {
						a.decideHostApproval(true)
					}).Height(36)
				} else if isFiles {
					primaryButton(c, p, "Allow File Transfer", arrowRightSVG, submitting, func() {
						a.decideHostApproval(true)
					}).Height(36)
				} else if isPF {
					primaryButton(c, p, "Allow Port Forwarding", arrowRightSVG, submitting, func() {
						a.decideHostApproval(true)
					}).Height(36)
				} else {
					secondaryButton(c, p, "Allow View Only", eyeSVG, submitting, func() {
						a.decideHostApprovalWith(true, protocol.Permissions{Screen: true}, false)
					}).Height(36)
					primaryButton(c, p, "Approve & Connect", arrowRightSVG, submitting, func() {
						a.decideHostApproval(true)
					}).Height(36)
				}
			})
		})
}

func approvalPermissionToggle(c *ui.Context, p palette, value *bool, label, description string, disabled bool) {
	checked := value != nil && *value
	bg := p.SurfaceSubtle
	border := p.Border
	textColor := p.Text
	if checked {
		bg = p.AccentSoft
		border = p.AccentSoftBorder
	}
	row := ui.CheckboxBase(c, value).
		Label(tr(label)).
		Tooltip(tr(description)).
		Disabled(disabled).
		Grow(1).
		Shrink(1).
		MinWidth(0).
		Height(36).
		Padding(0, 10).
		Gap(8).
		Radius(9).
		AlignItems(ui.Center).
		Background(bg).
		Border(1, border)
	if row.Hovered() && !disabled {
		row.Background(p.SurfaceHover)
	}
	if disabled {
		textColor = p.TextMuted
	}
	row.Children(func() {
		mark := ui.Column(c).Width(15).Height(15).Radius(4).Border(1, p.ControlBorder).Center().Shrink(0)
		if checked {
			mark.Background(p.Accent).Border(1, p.AccentBorder)
			mark.Children(func() {
				ui.Icon(c, checkSVG).Size(10, 10).TextColor(p.AccentText)
			})
		}
		ui.Text(c, tr(label)).FontSize(10.5).FontWeight(600).TextColor(textColor).SingleLine().TruncateMiddle()
	})
}

func (a *app) decideHostApproval(allow bool) {
	if a.hostApproval.IsAgentCLI() {
		a.decideHostApprovalWith(allow, protocol.AgentOnlyPermissions(), false)
		return
	}
	if a.hostApproval.IsShell() {
		a.decideHostApprovalWith(allow, protocol.ShellOnlyPermissions(), false)
		return
	}
	if a.hostApproval.IsFiles() {
		a.decideHostApprovalWith(allow, protocol.FilesOnlyPermissions(), false)
		return
	}
	if a.hostApproval.IsPortForward() {
		a.decideHostApprovalWith(allow, protocol.PortForwardOnlyPermissions(), false)
		return
	}
	a.decideHostApprovalWith(allow, a.hostApprovalPermissions.Normalized(), a.hostApprovalTrust)
}

func (a *app) decideHostApprovalWith(allow bool, perms protocol.Permissions, trust bool) {
	if a.hostApprovalSubmitting || a.hostApproval.SessionID == "" {
		return
	}
	action := hostsession.ActionReject
	if allow {
		action = hostsession.ActionAllow
	}
	var resolvedPerms protocol.Permissions
	if a.hostApproval.IsAgentCLI() {
		resolvedPerms = protocol.AgentOnlyPermissions()
		trust = false
	} else if a.hostApproval.IsShell() {
		resolvedPerms = protocol.ShellOnlyPermissions()
		trust = false
	} else if a.hostApproval.IsFiles() {
		resolvedPerms = protocol.FilesOnlyPermissions()
		trust = false
	} else if a.hostApproval.IsPortForward() {
		resolvedPerms = protocol.PortForwardOnlyPermissions()
		trust = false
	} else {
		resolvedPerms = perms.Normalized()
		if strings.HasPrefix(a.hostApproval.ControllerID, "guest-") {
			trust = false
		}
	}
	if err := hostsession.RequestApprovalDecisionFull(
		hostsession.ApprovalCommandPath(),
		a.hostApproval.SessionID,
		action,
		resolvedPerms,
		trust,
	); err != nil {
		a.hostApprovalError = "Could not send the approval decision."
		a.hostApprovalOpen = true
		return
	}
	a.hostApprovalSubmitting = true
	a.hostApprovalError = ""
	a.hostApprovalOpen = true
}

func approvalShortID(value string) string {
	if value == "" {
		return tr("unknown")
	}
	return shortID(value)
}

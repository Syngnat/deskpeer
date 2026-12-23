package host

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// RenderApprovalModal draws D09: Dual-panel Obsidian & N4 Ceramic attended approval modal.
// Backdrop clicks intentionally never dismiss or auto-reject a security approval request.
func RenderApprovalModal(c *ui.Context, tok styles.Tokens, st uibridge.HostState, act uibridge.Actions, reduceMotion bool) {
	if !st.ApprovalOpen {
		return
	}
	if st.ApprovalIsGrant {
		renderDeviceGrantApprovalModal(c, tok, st, act, reduceMotion)
		return
	}
	isAgent := st.ApprovalAgentCLI()
	isShell := st.ApprovalShell()
	isFiles := st.ApprovalFiles()
	isPF := st.ApprovalPortForward()
	modalLabel := act.Translate("Remote control request")
	if isAgent {
		modalLabel = act.Translate("Remote Agent CLI request")
	} else if isShell {
		modalLabel = act.Translate("Remote Shell request")
	} else if isFiles {
		modalLabel = act.Translate("Remote File Transfer request")
	} else if isPF {
		modalLabel = act.Translate("Port Forwarding request")
	}
	kit.ModalOverlay(c, tok, modalLabel, false, nil, func() {
		box := ui.Row(c).Width(800).MaxWidthPercent(94).Height(520).MaxHeightPercent(90).Radius(styles.RadiusXL).Clip()
		styles.ApplySurface(box, tok, styles.SurfaceModal, false, false).Children(func() {
			renderApprovalBrandSidebar(c, tok, act, isAgent, isShell, isFiles, isPF)
			renderApprovalDecisionPanel(c, tok, st, act, isAgent, isShell, isFiles, isPF, reduceMotion)
		})
	})
}

func renderApprovalBrandSidebar(c *ui.Context, tok styles.Tokens, act uibridge.Actions, isAgent, isShell, isFiles, isPF bool) {
	ui.Column(c).Width(248).HeightPercent(100).Shrink(0).Padding(24).Gap(14).Background(tok.ColorStageBG).Children(func() {
		ui.Row(c).Gap(9).AlignItems(ui.Center).Children(func() {
			mark := ui.Column(c).Width(32).Height(32).Radius(styles.RadiusSM).Center().Background(tok.ColorStageRaised)
			mark.Children(func() {
				ui.Image(c, icons.BrandGinkgoSVG(false)).Size(22, 22).Fit(ui.Contain)
			})
			ui.Text(c, "DeskPeer").FontSize(styles.TextMD).FontWeight(700).TextColor(tok.ColorStageText)
		})
		if isAgent {
			ui.Text(c, act.Translate("Remote Agent CLI request")).FontSize(styles.TextLG).FontWeight(700).TextColor(tok.ColorStageText)
			ui.Text(c, act.Translate("Another device wants to run whitelisted AI CLIs in your allowed workspaces.")).
				FontSize(styles.TextSM).TextColor(tok.ColorStageMuted).LineHeight(1.45)
		} else if isShell {
			ui.Text(c, act.Translate("Remote Shell request (video-free command line)")).FontSize(styles.TextLG).FontWeight(700).TextColor(tok.ColorStageText)
			ui.Text(c, act.Translate("Another device wants to open an interactive command-line shell on this PC without screen sharing.")).
				FontSize(styles.TextSM).TextColor(tok.ColorStageMuted).LineHeight(1.45)
		} else if isFiles {
			ui.Text(c, act.Translate("Remote File Transfer request")).FontSize(styles.TextLG).FontWeight(700).TextColor(tok.ColorStageText)
			ui.Text(c, act.Translate("Another device wants to browse and transfer files on this PC without screen sharing or input control.")).
				FontSize(styles.TextSM).TextColor(tok.ColorStageMuted).LineHeight(1.45)
		} else if isPF {
			ui.Text(c, act.Translate("Port Forwarding request")).FontSize(styles.TextLG).FontWeight(700).TextColor(tok.ColorStageText)
			ui.Text(c, act.Translate("Another device wants to forward TCP ports through this PC without screen sharing, input, or file access.")).
				FontSize(styles.TextSM).TextColor(tok.ColorStageMuted).LineHeight(1.45)
		} else {
			ui.Text(c, act.Translate("Incoming connection")).FontSize(styles.TextLG).FontWeight(700).TextColor(tok.ColorStageText)
			ui.Text(c, act.Translate("Review the controller identity and requested permissions before granting access.")).
				FontSize(styles.TextSM).TextColor(tok.ColorStageMuted).LineHeight(1.45)
		}

		ui.Column(c).Grow(1).Center().Children(func() {
			ring := ui.Column(c).Width(78).Height(78).Radius(styles.RadiusPill).Center().
				Background(tok.ColorStageSurface).Border(1, tok.ColorStageBorder)
			ic := icons.Shield
			if isAgent || isShell {
				ic = icons.Terminal
			} else if isFiles {
				ic = icons.Folder
			} else if isPF {
				ic = icons.PortForward
			}
			ring.Children(func() {
				ui.Icon(c, icons.SVG(ic)).Size(30, 30).TextColor(tok.ColorStageAccent)
			})
		})

		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Width(7).Height(7).Radius(styles.RadiusPill).Background(tok.ColorStageAccent)
			ui.Text(c, act.Translate("DTLS + X25519 Encrypted")).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorStageMuted)
		})
	})
}

func renderApprovalDecisionPanel(c *ui.Context, tok styles.Tokens, st uibridge.HostState, act uibridge.Actions, isAgent, isShell, isFiles, isPF, reduceMotion bool) {
	ui.Column(c).Grow(1).MinWidth(0).HeightPercent(100).Padding(24).Gap(14).Children(func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
			heading := act.Translate("Allow this device to control your PC?")
			if isAgent {
				heading = act.Translate("Allow this device to run Agent CLIs?")
			} else if isShell {
				heading = act.Translate("Allow this device to open a Remote Shell?")
			} else if isFiles {
				heading = act.Translate("Allow this device to transfer files?")
			} else if isPF {
				heading = act.Translate("Allow this device to forward TCP ports?")
			}
			ui.Text(c, heading).
				FontSize(styles.TextLG).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1)
			if st.ApprovalExpiresSec > 0 {
				kit.StatusPill(c, tok, fmt.Sprintf("%ds", st.ApprovalExpiresSec), styles.ToneWarning, true)
			}
		})

		// Requester Identity Well
		kit.GrooveRow(c, tok, 10, 14, 10, styles.RadiusMD, func() {
			reqIcon := icons.Monitor
			if isAgent || isShell {
				reqIcon = icons.Terminal
			} else if isFiles {
				reqIcon = icons.Folder
			} else if isPF {
				reqIcon = icons.PortForward
			}
			ui.Icon(c, icons.SVG(reqIcon)).Size(float32(icons.SizeMD), float32(icons.SizeMD)).TextColor(tok.ColorTextPrimary)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				name := strings.TrimSpace(st.ControllerName)
				if name == "" {
					name = act.Translate("Remote controller")
				}
				ui.Text(c, name).FontSize(styles.TextBase).FontWeight(600).TextColor(tok.ColorTextPrimary).SingleLine().TruncateMiddle()
				meta := strings.TrimSpace(st.ControllerEmail)
				if st.ControllerOS != "" {
					if meta != "" {
						meta += " · " + st.ControllerOS
					} else {
						meta = st.ControllerOS
					}
				}
				if meta != "" {
					ui.Text(c, meta).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine().TruncateMiddle()
				}
			})
			kit.StatusPill(c, tok, act.Translate("Verified"), styles.ToneSuccess, true)
		})

		if st.ApprovalError != "" {
			kit.Banner(c, tok, icons.Alert, act.Translate("Approval failed"), st.ApprovalError, styles.ToneDanger, nil)
		}

		renderApprovalScopeBody(c, tok, st, act, isAgent, isShell, isFiles, isPF, reduceMotion)
		renderApprovalDecisionButtons(c, tok, st, act, isAgent, isShell, isFiles, isPF, reduceMotion)
	})
}

func renderApprovalScopeBody(c *ui.Context, tok styles.Tokens, st uibridge.HostState, act uibridge.Actions, isAgent, isShell, isFiles, isPF, reduceMotion bool) {
	if isAgent {
		kit.Banner(c, tok, icons.Shield,
			act.Translate("Remote Agent CLI scope"),
			act.Translate("Whitelisted AI CLIs in allowed workspaces · No screen/input/shell"),
			styles.ToneAccent, nil,
		)
		ui.Box(c).Grow(1)
		return
	}
	if isShell {
		kit.Banner(c, tok, icons.Terminal,
			act.Translate("Remote Shell scope"),
			act.Translate("Interactive command-line shell · No screen/mouse/keyboard/files"),
			styles.ToneAccent, nil,
		)
		ui.Box(c).Grow(1)
		return
	}
	if isFiles {
		kit.Banner(c, tok, icons.Folder,
			act.Translate("Remote File Transfer scope"),
			act.Translate("Browse and transfer files · No screen/mouse/keyboard/shell"),
			styles.ToneAccent, nil,
		)
		ui.Box(c).Grow(1)
		return
	}
	if isPF {
		kit.Banner(c, tok, icons.PortForward,
			act.Translate("Port Forwarding scope"),
			act.Translate("Bidirectional TCP port forwarding · No screen/mouse/keyboard/files"),
			styles.ToneAccent, nil,
		)
		ui.Box(c).Grow(1)
		return
	}
	// Granular Permission 2-Column Grid (Desktop sessions only)
	ui.Scroll(c).Grow(1).WidthPercent(100).MinHeight(0).Children(func() {
		ui.Column(c).WidthPercent(100).Gap(8).Children(func() {
			for i := 0; i < len(st.ApprovalPerms); i += 2 {
				ui.Row(c).WidthPercent(100).Gap(8).Children(func() {
					p1 := st.ApprovalPerms[i]
					ui.Box(c).Grow(1).Children(func() {
						kit.ToggleRow(c, tok, p1.Label, "", p1.Enabled, p1.Locked || st.ApprovalSubmitting, reduceMotion, func(v bool) {
							act.Host.ToggleApprovalPerm(p1.Key, v)
						})
					})
					if i+1 < len(st.ApprovalPerms) {
						p2 := st.ApprovalPerms[i+1]
						ui.Box(c).Grow(1).Children(func() {
							kit.ToggleRow(c, tok, p2.Label, "", p2.Enabled, p2.Locked || st.ApprovalSubmitting, reduceMotion, func(v bool) {
								act.Host.ToggleApprovalPerm(p2.Key, v)
							})
						})
					} else {
						ui.Box(c).Grow(1)
					}
				})
			}
		})
	})

	kit.ToggleRow(c, tok,
		act.Translate("Trust this device for future sessions"),
		act.Translate("Allow future connections from this same verified identity without asking."),
		st.ApprovalTrustDevice, st.ApprovalSubmitting, reduceMotion, act.Host.SetApprovalTrust,
	)
}

func renderApprovalDecisionButtons(c *ui.Context, tok styles.Tokens, st uibridge.HostState, act uibridge.Actions, isAgent, isShell, isFiles, isPF, reduceMotion bool) {
	ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
		kit.DangerButton(c, tok, act.Translate("Decline"), false, kit.ButtonOpts{
			Height:       38,
			Disabled:     st.ApprovalSubmitting,
			ReduceMotion: reduceMotion,
		}, act.Host.RejectApproval)
		ui.Box(c).Grow(1)
		if isAgent {
			kit.PrimaryButton(c, tok, act.Translate("Allow Agent CLI"), kit.ButtonOpts{
				Icon:         icons.Check,
				Height:       38,
				Disabled:     st.ApprovalSubmitting,
				ReduceMotion: reduceMotion,
			}, act.Host.ApproveFull)
		} else if isShell {
			kit.PrimaryButton(c, tok, act.Translate("Allow Remote Shell"), kit.ButtonOpts{
				Icon:         icons.Check,
				Height:       38,
				Disabled:     st.ApprovalSubmitting,
				ReduceMotion: reduceMotion,
			}, act.Host.ApproveFull)
		} else if isFiles {
			kit.PrimaryButton(c, tok, act.Translate("Allow File Transfer"), kit.ButtonOpts{
				Icon:         icons.Check,
				Height:       38,
				Disabled:     st.ApprovalSubmitting,
				ReduceMotion: reduceMotion,
			}, act.Host.ApproveFull)
		} else if isPF {
			kit.PrimaryButton(c, tok, act.Translate("Allow Port Forwarding"), kit.ButtonOpts{
				Icon:         icons.Check,
				Height:       38,
				Disabled:     st.ApprovalSubmitting,
				ReduceMotion: reduceMotion,
			}, act.Host.ApproveFull)
		} else {
			kit.KeycapButton(c, tok, act.Translate("View only"), kit.ButtonOpts{
				Icon:         icons.Eye,
				Height:       38,
				Disabled:     st.ApprovalSubmitting,
				ReduceMotion: reduceMotion,
			}, act.Host.ApproveViewOnly)
			kit.PrimaryButton(c, tok, act.Translate("Allow control"), kit.ButtonOpts{
				Icon:         icons.Check,
				Height:       38,
				Disabled:     st.ApprovalSubmitting,
				ReduceMotion: reduceMotion,
			}, act.Host.ApproveFull)
		}
	})
}

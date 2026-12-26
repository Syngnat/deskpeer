package host

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// RenderActiveBanner draws the D09 main-window red-accent ceramic alert strip while this PC is being controlled.
func RenderActiveBanner(c *ui.Context, tok styles.Tokens, st uibridge.HostState, act uibridge.Actions, reduceMotion bool) {
	if !st.Active {
		return
	}
	nonDesktop := st.IsAgentCLI || st.IsShell || st.IsFiles || st.IsPortForward
	registerHostPauseShortcut(c, st, act, nonDesktop)
	if !nonDesktop && st.IsAIMCP {
		renderAIMCPActiveBanner(c, tok, st, act, reduceMotion)
		return
	}
	titlePrefix := act.Translate("Remote session active")
	sub := act.Translate("Another device is controlling this PC. You can pause input or disconnect anytime.")
	if st.IsAgentCLI {
		titlePrefix = act.Translate("Remote AI Agent active")
		sub = act.Translate("Whitelisted AI Agents in allowed workspaces · No screen/input/shell")
	} else if st.IsShell {
		titlePrefix = act.Translate("Remote Shell active")
		sub = act.Translate("Interactive command-line shell · No screen/mouse/keyboard/files")
	} else if st.IsFiles {
		titlePrefix = act.Translate("Remote File Transfer active")
		sub = act.Translate("Browse and transfer files · No screen/mouse/keyboard/shell")
	} else if st.IsPortForward {
		titlePrefix = act.Translate("Port Forwarding active")
		sub = act.Translate("Bidirectional TCP port forwarding · No screen/mouse/keyboard/files")
	} else if st.Paused {
		sub = act.Translate("Remote mouse & keyboard input paused")
	}
	title := fmt.Sprintf("%s · %s · %s", titlePrefix, st.ControllerName, st.ElapsedLabel)

	ui.Row(c).WidthPercent(100).Justify(ui.Center).Padding(0, 20, 4, 20).Shrink(0).Children(func() {
		ui.Box(c).WidthPercent(100).MaxWidth(1160).Children(func() {
			bannerIcon := icons.ShieldAlert
			if st.IsFiles {
				bannerIcon = icons.Folder
			} else if st.IsPortForward {
				bannerIcon = icons.PortForward
			} else if nonDesktop {
				bannerIcon = icons.Terminal
			}
			kit.Banner(c, tok, bannerIcon, title, sub, styles.ToneDanger, func() {
				if st.TransportLabel != "" {
					kit.StatusPill(c, tok, act.Translate(st.TransportLabel), styles.ToneNeutral, false)
				}
				if st.OverlayHidden {
					kit.KeycapButton(c, tok, act.Translate("Show floating dock"), kit.ButtonOpts{
						Height:       30,
						ReduceMotion: reduceMotion,
					}, act.Host.RestoreOverlay)
				}
				if !nonDesktop {
					pauseLbl := act.Translate("Pause input")
					if st.Paused {
						pauseLbl = act.Translate("Resume input")
					}
					renderPauseControlButton(c, tok, pauseLbl, st, act, 30, reduceMotion)
					kit.KeycapButton(c, tok, act.Translate("Send file…"), kit.ButtonOpts{
						Icon:         icons.FileUpload,
						Height:       30,
						Disabled:     st.Disconnecting,
						ReduceMotion: reduceMotion,
					}, act.Host.SendFile)
				}
				kit.DangerButton(c, tok, act.Translate(st.DisconnectLabel), true, kit.ButtonOpts{
					Height:       30,
					Disabled:     st.Disconnecting,
					ReduceMotion: reduceMotion,
				}, act.Host.Disconnect)
			})
		})
	})
}

// RenderFloatingOverlay draws D09: the always-on-top 660x82 floating ceramic pill and expandable shield console.
func RenderFloatingOverlay(c *ui.Context, tok styles.Tokens, st uibridge.HostState, act uibridge.Actions, reduceMotion bool) {
	statusText := fmt.Sprintf("%s · %s", st.ControllerName, st.ElapsedLabel)
	if st.RTTMs > 0 {
		statusText += fmt.Sprintf(" · %.0fms", st.RTTMs)
	}

	nonDesktop := st.IsAgentCLI || st.IsShell || st.IsFiles || st.IsPortForward
	isAIMCP := !nonDesktop && st.IsAIMCP
	registerHostPauseShortcut(c, st, act, nonDesktop)
	rowH := float32(74)
	rowPadV := float32(10)
	rowGap := float32(10)
	if isAIMCP {
		rowH = 78
		rowPadV = 7
		rowGap = 8
	}
	root := ui.Column(c).Fill().Background(tok.ColorCanvasBG)
	styles.ApplySurface(root, tok, styles.SurfaceHero, false, false).Children(func() {
		ui.Row(c).WidthPercent(100).Height(rowH).Padding(rowPadV, 14).Gap(rowGap).AlignItems(ui.Center).Shrink(0).Children(func() {
			if isAIMCP {
				renderAIMCPFloatingHeader(c, tok, st, act, statusText)
			} else {
				ui.Row(c).Grow(1).MinWidth(0).Gap(10).AlignItems(ui.Center).DragWindow().Children(func() {
					badge := ui.Column(c).Width(36).Height(36).Radius(styles.RadiusPill).Center().Shrink(0)
					tp := styles.ResolveTone(tok, styles.ToneDanger)
					ic := icons.Shield
					if st.IsFiles {
						ic = icons.Folder
					} else if st.IsPortForward {
						ic = icons.PortForward
					} else if nonDesktop {
						ic = icons.Terminal
					}
					badge.Background(tp.BG).Border(1, tp.Border).Children(func() {
						ui.Icon(c, icons.SVG(ic)).Size(float32(icons.SizeMD), float32(icons.SizeMD)).TextColor(tp.FG)
					})
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						overlayTitle := act.Translate("Being controlled")
						if st.IsAgentCLI {
							overlayTitle = act.Translate("Remote AI Agent active")
						} else if st.IsShell {
							overlayTitle = act.Translate("Remote Shell active")
						} else if st.IsFiles {
							overlayTitle = act.Translate("Remote File Transfer active")
						} else if st.IsPortForward {
							overlayTitle = act.Translate("Port Forwarding active")
						}
						ui.Text(c, overlayTitle).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary).SingleLine()
						ui.Text(c, statusText).FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).SingleLine().TruncateMiddle()
					})
				})
			}

			if !nonDesktop {
				pauseLbl := act.Translate("Pause")
				if st.Paused {
					pauseLbl = act.Translate("Resume")
				}
				renderPauseControlButton(c, tok, pauseLbl, st, act, 32, reduceMotion)
				kit.KeycapButton(c, tok, act.Translate("Send file"), kit.ButtonOpts{
					Icon:         icons.FileUpload,
					Height:       32,
					Disabled:     st.Disconnecting,
					ReduceMotion: reduceMotion,
				}, act.Host.SendFile)

				shieldLbl := act.Translate("Shield")
				if st.ShieldExpanded {
					shieldLbl = act.Translate("Collapse")
				}
				kit.KeycapButton(c, tok, shieldLbl, kit.ButtonOpts{
					Icon:         icons.Shield,
					Height:       32,
					ReduceMotion: reduceMotion,
				}, act.Host.ToggleShieldExpand)
			}

			kit.DangerButton(c, tok, act.Translate(st.DisconnectLabel), true, kit.ButtonOpts{
				Height:       32,
				Disabled:     st.Disconnecting,
				ReduceMotion: reduceMotion,
			}, act.Host.Disconnect)
		})

		if !nonDesktop && st.ShieldExpanded {
			kit.Divider(c, tok)
			ui.Column(c).WidthPercent(100).Grow(1).Padding(12, 14).Gap(8).Children(func() {
				if st.PrivacySupported {
					kit.ToggleRow(c, tok,
						act.Translate("Privacy curtain"),
						act.Translate("Blank local screens while controlled (press Ctrl+Alt+P to exit)."),
						st.PrivacyCurtain, false, reduceMotion, act.Host.TogglePrivacy,
					)
				}
				kit.ToggleRow(c, tok,
					act.Translate("Local input priority"),
					act.Translate("Pause remote cursor automatically when local mouse or keyboard moves."),
					st.LocalInputPriority, false, reduceMotion, act.Host.ToggleLocalPriority,
				)
			})
		}
	})
}

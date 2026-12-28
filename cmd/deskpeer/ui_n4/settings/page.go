package settings

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// Render draws D04–D05: 5-category left ceramic sidebar + symmetric right settings pane.
func Render(c *ui.Context, tok styles.Tokens, st uibridge.AppState, act uibridge.Actions, reduceMotion bool) {
	if st.Settings.ShowMacPermsPage && st.Settings.IsDarwin {
		renderMacPermissionsPage(c, tok, st, act, reduceMotion)
		return
	}

	ui.Row(c).WidthPercent(100).Grow(1).MinHeight(0).Justify(ui.Center).Padding(4, 20, 16, 20).Children(func() {
		ui.Row(c).WidthPercent(100).MaxWidth(1160).HeightPercent(100).Gap(18).Children(func() {
			renderSidebar(c, tok, st, act, reduceMotion)
			renderRightPane(c, tok, st, act, reduceMotion)
		})
	})
}

func renderSidebar(c *ui.Context, tok styles.Tokens, st uibridge.AppState, act uibridge.Actions, reduceMotion bool) {
	s := st.Settings
	ui.Column(c).Width(248).HeightPercent(100).Shrink(0).Children(func() {
		kit.Card(c, tok, 16, 14, 12, func() {
			ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Padding(0, 4).Children(func() {
				ui.Text(c, act.Translate("Settings")).FontSize(styles.TextMD).FontWeight(600).TextColor(tok.ColorTextPrimary)
				ui.Box(c).Grow(1)
				ui.Text(c, "v"+st.Version).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextMuted)
			})

			// Account / Node Summary Groove
			kit.Groove(c, tok, 10, 12, 4, styles.RadiusMD, func() {
				acct := act.Translate("Guest mode")
				if st.SignedIn {
					acct = st.UserEmail
				}
				ui.Text(c, acct).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary).SingleLine().TruncateMiddle()
				ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, s.Fingerprint).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).Grow(1).SingleLine().TruncateMiddle()
					kit.IconKeycap(c, tok, icons.Copy, act.Translate("Copy fingerprint"), 22, false, false, reduceMotion, act.Settings.CopyFingerprint)
				})
			})

			ui.Scroll(c).Grow(1).WidthPercent(100).MinHeight(0).Children(func() {
				ui.Column(c).WidthPercent(100).Gap(4).Children(func() {
					ui.Text(c, act.Translate("Preferences")).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextMuted).Padding(4, 6, 2, 6)
					kit.SidebarNavItem(c, tok, icons.Settings, act.Translate("Appearance & Language"), strings.ToUpper(st.ActivePresetID), styles.ToneAccent, s.Category == 0, reduceMotion, func() {
						act.Settings.SelectCategory(0)
					})
					scBadge := act.Translate("Off")
					scTone := styles.ToneNeutral
					if s.ShortcutsEnabled {
						scBadge = act.Translate("On")
						scTone = styles.ToneSuccess
					}
					kit.SidebarNavItem(c, tok, icons.Keyboard, act.Translate("Shortcuts & Keyboard"), scBadge, scTone, s.Category == 1, reduceMotion, func() {
						act.Settings.SelectCategory(1)
					})

					ui.Text(c, act.Translate("System")).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextMuted).Padding(10, 6, 2, 6)
					netBadge := "P2P"
					netTone := styles.ToneNeutral
					if st.Signal.Online && st.Signal.RTTMs > 0 {
						netBadge = fmt.Sprintf("%dms", st.Signal.RTTMs)
						netTone = styles.ToneSuccess
					} else if s.DefaultTurn {
						netBadge = "TURN"
					}
					kit.SidebarNavItem(c, tok, icons.Server, act.Translate("Network & Window"), netBadge, netTone, s.Category == 2, reduceMotion, func() {
						act.Settings.SelectCategory(2)
					})
					secBadge := act.Translate("Off")
					secTone := styles.ToneNeutral
					if s.UnattendedEnabled {
						secBadge = act.Translate("PIN")
						secTone = styles.ToneSuccess
					}
					kit.SidebarNavItem(c, tok, icons.Shield, act.Translate("Security & Host"), secBadge, secTone, s.Category == 3, reduceMotion, func() {
						act.Settings.SelectCategory(3)
					})
					pfBadge := act.Translate("Off")
					pfTone := styles.ToneNeutral
					if s.PortForward.TotalActiveRules > 0 {
						pfBadge = fmt.Sprintf("%d %s", s.PortForward.TotalActiveRules, act.Translate("active"))
						pfTone = styles.ToneSuccess
					} else if s.HostPortForwardEnabled {
						pfBadge = act.Translate("On")
						pfTone = styles.ToneSuccess
					}
					kit.SidebarNavItem(c, tok, icons.PortForward, act.Translate("Port forwarding"), pfBadge, pfTone, s.Category == 4, reduceMotion, func() {
						act.Settings.SelectCategory(4)
					})
					aiBadge := "MCP"
					aiTone := styles.ToneAccent
					mcpInstalled := 0
					mcpHasIssue := false
					for _, cl := range s.MCP.Clients {
						if cl.MCPInstalled {
							mcpInstalled++
							if cl.ConfigIssue != "" {
								mcpHasIssue = true
							}
						}
					}
					if mcpInstalled > 0 {
						aiBadge = fmt.Sprintf("%d MCP", mcpInstalled)
						if mcpHasIssue {
							aiTone = styles.ToneDanger
						} else {
							aiTone = styles.ToneSuccess
						}
					}
					kit.SidebarNavItem(c, tok, icons.Cpu, act.Translate("AI Agent"), aiBadge, aiTone, s.Category == 5, reduceMotion, func() {
						act.Settings.SelectCategory(5)
					})
				})
			})

			kit.Divider(c, tok)

			ui.Column(c).WidthPercent(100).Gap(6).Shrink(0).Children(func() {
				if s.IsDarwin {
					kit.KeycapButton(c, tok, act.Translate("macOS permissions"), kit.ButtonOpts{
						Icon:         icons.Shield,
						Height:       32,
						FullWidth:    true,
						ReduceMotion: reduceMotion,
					}, func() {
						act.Settings.SetShowMacPermsPage(true)
					})
				}
				kit.KeycapButton(c, tok, act.Translate("Check for updates"), kit.ButtonOpts{
					Icon:         icons.Download,
					Height:       32,
					FullWidth:    true,
					ReduceMotion: reduceMotion,
				}, act.Update.Open)
				if st.SignedIn {
					kit.DangerButton(c, tok, act.Translate("Sign out"), false, kit.ButtonOpts{
						Icon:         icons.LogOut,
						Height:       32,
						FullWidth:    true,
						ReduceMotion: reduceMotion,
					}, act.SignOut)
				}
			})
		}).Fill()
	})
}

func renderRightPane(c *ui.Context, tok styles.Tokens, st uibridge.AppState, act uibridge.Actions, reduceMotion bool) {
	ui.Scroll(c).Grow(1).MinWidth(0).HeightPercent(100).Children(func() {
		pane := ui.Column(c).WidthPercent(100).Gap(16).Padding(0, 2, 12, 2)
		motion.ApplyPageTransition(pane, fmt.Sprintf("settings-cat-%d", st.Settings.Category), reduceMotion).Children(func() {
			switch st.Settings.Category {
			case 1:
				renderShortcutsPanel(c, tok, st, act, reduceMotion)
			case 2:
				renderNetworkPanel(c, tok, st, act, reduceMotion)
			case 3:
				renderSecurityPanel(c, tok, st, act, reduceMotion)
			case 4:
				renderPortForwardPanel(c, tok, st, act, reduceMotion)
			case 5:
				renderAIAgentPanel(c, tok, st, act, reduceMotion)
			default:
				renderAppearancePanel(c, tok, st, act, reduceMotion)
			}
		})
	})
}

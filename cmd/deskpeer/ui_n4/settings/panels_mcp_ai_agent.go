package settings

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderAIAgentPanel(c *ui.Context, tok styles.Tokens, st uibridge.AppState, act uibridge.Actions, reduceMotion bool) {
	renderMCPSettingsCard(c, tok, st.Settings, act, reduceMotion)
	renderAgentCLICard(c, tok, st.Settings, act, reduceMotion)
}

func renderMCPSettingsCard(c *ui.Context, tok styles.Tokens, s uibridge.SettingsState, act uibridge.Actions, reduceMotion bool) {
	m := s.MCP
	mAct := act.Settings.MCP

	kit.Card(c, tok, 20, 22, 14, func() {
		authLbl := act.Translate("Sign in required")
		authTone := styles.ToneNeutral
		if m.MCPAuthReady || m.DesktopMintable {
			authLbl = act.Translate("Ready")
			authTone = styles.ToneSuccess
		}
		kit.SectionHeader(c, tok,
			act.Translate("DeskPeer MCP Server & Agent Skill"),
			act.Translate("Let Claude Code, Codex, Antigravity, Cursor, Gemini CLI, and OpenCode securely control remote desktops, shells, files, and AI Agents over DeskPeer E2EE."),
			func() {
				kit.StatusPill(c, tok, authLbl, authTone, m.MCPAuthReady || m.DesktopMintable)
				kit.KeycapButton(c, tok, act.Translate("Refresh"), kit.ButtonOpts{
					Icon:         icons.Refresh,
					Height:       30,
					Disabled:     m.Busy,
					ReduceMotion: reduceMotion,
				}, mAct.Refresh)
				kit.PrimaryButton(c, tok, act.Translate("Install All Detected"), kit.ButtonOpts{
					Icon:         icons.Check,
					Height:       30,
					Disabled:     m.Busy,
					ReduceMotion: reduceMotion,
				}, mAct.InstallAllDetected)
			},
		)

		if m.Error != "" {
			kit.Banner(c, tok, icons.ShieldAlert, act.Translate("MCP install error"), m.Error, styles.ToneDanger, nil)
		} else if m.Status != "" {
			kit.Banner(c, tok, icons.Check, m.Status, "", styles.ToneSuccess, nil)
		}

		kit.GrooveRow(c, tok, 10, 12, 10, styles.RadiusSM, func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Text(c, act.Translate("Stdio MCP Command")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextSecondary)
				ui.Text(c, m.CommandLine).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextPrimary).SingleLine().TruncateMiddle()
			})
			kit.KeycapButton(c, tok, act.Translate("Copy Command"), kit.ButtonOpts{
				Icon:         icons.Copy,
				Height:       28,
				ReduceMotion: reduceMotion,
			}, mAct.CopyCommand)
			kit.KeycapButton(c, tok, act.Translate("Copy MCP Config"), kit.ButtonOpts{
				Icon:         icons.Copy,
				Height:       28,
				ReduceMotion: reduceMotion,
			}, mAct.CopySnippet)
		})

		kit.ToggleRow(c, tok,
			act.Translate("Read-only MCP mode (--readonly)"),
			act.Translate("When installed with read-only mode, external AIs can view screenshots, list devices, and inspect files, while mouse/keyboard/shell/upload/WoL are blocked."),
			m.ReadOnly, false, reduceMotion, mAct.SetReadOnly,
		)

		kit.Divider(c, tok)

		ui.Column(c).WidthPercent(100).Gap(8).Children(func() {
			for _, cl := range m.Clients {
				item := cl
				renderMCPClientRow(c, tok, item, m.Busy, act, mAct, reduceMotion)
			}
		})
	})
}

func renderMCPClientRow(
	c *ui.Context,
	tok styles.Tokens,
	item uibridge.MCPClientItem,
	busy bool,
	act uibridge.Actions,
	mAct uibridge.MCPSettingsActions,
	reduceMotion bool,
) {
	ui.Box(c).Key("n4-mcp-client-" + item.ID).WidthPercent(100).Children(func() {
		kit.GrooveRow(c, tok, 10, 12, 10, styles.RadiusSM, func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, item.Name).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary).SingleLine()
					if item.MCPInstalled {
						kit.StatusPill(c, tok, "MCP", styles.ToneSuccess, true)
					}
					if item.SkillInstalled {
						kit.StatusPill(c, tok, "Skill", styles.ToneAccent, false)
					}
					if !item.MCPInstalled && item.ClientPresent {
						kit.StatusPill(c, tok, act.Translate("Detected"), styles.ToneNeutral, false)
					}
				})
				ui.Text(c, item.ConfigPath).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine().TruncateMiddle()
			})
			if item.MCPInstalled {
				kit.KeycapButton(c, tok, act.Translate("Reinstall"), kit.ButtonOpts{
					Height:       28,
					Disabled:     busy,
					ReduceMotion: reduceMotion,
				}, func() { mAct.InstallClient(item.ID) })
				kit.DangerButton(c, tok, act.Translate("Remove"), false, kit.ButtonOpts{
					Height:       28,
					Disabled:     busy,
					ReduceMotion: reduceMotion,
				}, func() { mAct.UninstallClient(item.ID) })
			} else {
				kit.PrimaryButton(c, tok, act.Translate("Install MCP + Skill"), kit.ButtonOpts{
					Icon:         icons.Plus,
					Height:       28,
					Disabled:     busy,
					ReduceMotion: reduceMotion,
				}, func() { mAct.InstallClient(item.ID) })
			}
		})
	})
}

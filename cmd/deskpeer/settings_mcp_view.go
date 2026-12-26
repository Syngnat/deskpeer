package main

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/icons"
)

func (a *app) settingsAIAgentPanel(c *ui.Context, p palette) {
	a.renderLegacyMCPSettingsCard(c, p)
	a.renderLegacyAgentCLISettingsCard(c, p)
}

func (a *app) renderLegacyMCPSettingsCard(c *ui.Context, p palette) {
	s := a.buildBridgeMCPSettingsState()
	act := a.buildBridgeMCPSettingsActions()

	elevatedCard(c, p, 16, 18, 12, func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
			tText(c, "DeskPeer MCP Server & Agent Skill").FontSize(13).FontWeight(700).TextColor(p.Text)
			ui.Box(c).Grow(1)
			if s.MCPAuthReady || s.DesktopMintable {
				ringStatusBadge(c, p, "Ready", true)
			} else {
				ringStatusBadge(c, p, "Sign in required", false)
			}
			secondaryButton(c, p, "Refresh", refreshSVG, s.Busy, act.Refresh).Height(26)
			primaryButton(c, p, "Install All Detected", checkSVG, s.Busy, act.InstallAllDetected).Height(26)
		})

		tText(c, "Expose DeskPeer's encrypted remote desktop (screenshots, mouse, keyboard, clipboard), shell, files, Wake-on-LAN, and remote AI Agents to external AI clients via MCP + official Skill.").
			FontSize(10.5).LineHeight(1.4).TextColor(p.TextMuted)

		if s.Error != "" {
			ui.Text(c, s.Error).FontSize(11).TextColor(p.Danger)
		} else if s.Status != "" {
			ui.Text(c, s.Status).FontSize(11).TextColor(p.Success)
		}

		ui.Row(c).WidthPercent(100).Padding(8, 10).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				tText(c, "Stdio MCP Command").FontSize(10.5).FontWeight(650).TextColor(p.TextMuted)
				ui.Text(c, s.CommandLine).FontSize(11).TextColor(p.Text).SingleLine().TruncateMiddle()
			})
			secondaryButton(c, p, "Copy Command", icons.SVG(icons.Copy), false, act.CopyCommand).Height(26)
			secondaryButton(c, p, "Copy MCP Config", icons.SVG(icons.Copy), false, act.CopySnippet).Height(26)
		})

		ro := s.ReadOnly
		compactToggleRowDisabled(c, p, "Read-only MCP mode (--readonly)",
			"When installed with read-only mode, external AIs can view screenshots, list devices, and inspect files, while mouse/keyboard/shell/upload/WoL are blocked.",
			&ro, false, act.SetReadOnly)

		ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)

		for _, cl := range s.Clients {
			item := cl
			ui.Row(c).Key("legacy-mcp-client-"+item.ID).WidthPercent(100).Padding(7, 10).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, item.Name).FontSize(11.5).FontWeight(650).TextColor(p.Text)
						if item.MCPInstalled {
							pillBadge(c, p, "MCP", badgeSuccess)
						}
						if item.SkillInstalled {
							pillBadge(c, p, "Skill", badgeAccent)
						}
						if !item.MCPInstalled && item.ClientPresent {
							pillBadge(c, p, tr("Detected"), badgeNeutral)
						}
					})
					ui.Text(c, item.ConfigPath).FontSize(10).TextColor(p.TextMuted).SingleLine().TruncateMiddle()
				})
				if item.MCPInstalled {
					secondaryButton(c, p, "Reinstall", nil, s.Busy, func() { act.InstallClient(item.ID) }).Height(26)
					dangerButton(c, p, "Remove", nil, s.Busy, func() { act.UninstallClient(item.ID) }).Height(26)
				} else {
					primaryButton(c, p, "Install MCP + Skill", nil, s.Busy, func() { act.InstallClient(item.ID) }).Height(26)
				}
			})
		}
	})
}

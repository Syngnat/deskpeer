package main

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
)

func (a *app) settingsAIAgentPanel(c *ui.Context, p palette) {
	a.renderLegacyMCPSettingsCard(c, p)
	a.renderLegacyMCPGuardrailsCard(c, p)
	a.renderLegacyAgentCLISettingsCard(c, p)
}

func splitMCPClients(clients []uibridge.MCPClientItem) (magpieHub *uibridge.MCPClientItem, standalone, undetected []uibridge.MCPClientItem) {
	for i := range clients {
		if clients[i].ID == "magpie" && clients[i].MCPInstalled {
			cp := clients[i]
			magpieHub = &cp
			break
		}
	}
	var managedNames []string
	seenManaged := make(map[string]bool)
	appendManagedName := func(name string) {
		trimmed := strings.TrimSpace(name)
		if trimmed == "" || seenManaged[trimmed] {
			return
		}
		seenManaged[trimmed] = true
		managedNames = append(managedNames, trimmed)
	}
	if magpieHub != nil {
		for _, nm := range magpieHub.ManagedClientNames {
			appendManagedName(nm)
		}
	}
	for _, cl := range clients {
		if magpieHub != nil && cl.ID == "magpie" {
			continue
		}
		if magpieHub != nil && cl.ManagedBy == "magpie" {
			appendManagedName(cl.Name)
			// Keep a Magpie-managed client visible as an actionable standalone row
			// only when it has an independent local ConfigIssue while Magpie itself
			// is healthy, so the sidebar danger indicator and panel stay aligned.
			if cl.MCPInstalled && cl.ConfigIssue != "" && magpieHub.ConfigIssue == "" {
				standalone = append(standalone, cl)
			}
			continue
		}
		if cl.MCPInstalled || cl.ManagedBy != "" || cl.ClientPresent {
			standalone = append(standalone, cl)
		} else {
			undetected = append(undetected, cl)
		}
	}
	if magpieHub != nil {
		magpieHub.ManagedClientNames = managedNames
		if len(managedNames) > magpieHub.ManagedCount {
			magpieHub.ManagedCount = len(managedNames)
		}
	}
	return magpieHub, standalone, undetected
}

func hasBulkInstallableMCPClient(magpieHub *uibridge.MCPClientItem, standalone []uibridge.MCPClientItem) bool {
	if magpieHub != nil && magpieHub.ConfigIssue != "" {
		return true
	}
	for _, cl := range standalone {
		if cl.ManagedBy != "" {
			if cl.MCPInstalled && cl.ConfigIssue != "" {
				return true
			}
			continue
		}
		if cl.ClientPresent || cl.MCPInstalled {
			return true
		}
	}
	return false
}

func legacyMCPConfigIssueLabel(issue string) string {
	switch issue {
	case "foreign_os_path":
		return tr("Cross-OS path error")
	case "missing_executable":
		return tr("Path not found")
	case "command_not_in_path":
		return tr("Not in PATH")
	default:
		return tr("Invalid MCP path")
	}
}

func legacyMCPConfigIssueDetail(issue, cmd string) string {
	switch issue {
	case "foreign_os_path":
		return trf("Synced command belongs to another OS: %s", cmd)
	case "missing_executable":
		return trf("Configured executable not found: %s", cmd)
	case "command_not_in_path":
		return trf("CLI command not found on PATH: %s", cmd)
	default:
		return trf("Invalid MCP command: %s", cmd)
	}
}

func (a *app) renderLegacyMCPSettingsCard(c *ui.Context, p palette) {
	s := a.buildBridgeMCPSettingsState()
	act := a.buildBridgeMCPSettingsActions()
	magpieHub, standalone, undetected := splitMCPClients(s.Clients)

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
			primaryButton(c, p, "Install All Detected", checkSVG, s.Busy || !hasBulkInstallableMCPClient(magpieHub, standalone), act.InstallAllDetected).Height(26)
		})

		tText(c, "Expose DeskPeer's encrypted remote desktop (screenshots, mouse, keyboard, clipboard), shell, files, Wake-on-LAN, and remote AI Agents to external AI clients via MCP + official Skill.").
			FontSize(10.5).LineHeight(1.4).TextColor(p.TextMuted)

		if s.Error != "" {
			ui.Text(c, s.Error).FontSize(11).TextColor(p.Danger)
		} else if s.Status != "" {
			statusColor := p.Success
			if s.StatusNeutral {
				statusColor = p.TextMuted
			}
			ui.Text(c, s.Status).FontSize(11).TextColor(statusColor)
		}

		ui.Row(c).WidthPercent(100).Padding(8, 10).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					tText(c, "Stdio MCP Command").FontSize(10.5).FontWeight(650).TextColor(p.TextMuted)
					if s.PortableCommand {
						pillBadge(c, p, tr("Cross-OS PATH"), badgeSuccess)
					}
				})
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

		if magpieHub == nil && len(standalone) == 0 {
			ui.Row(c).WidthPercent(100).Padding(8, 10).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
				tText(c, "No supported AI clients detected yet. Install a client and click Refresh, or copy the MCP config above.").
					FontSize(11).TextColor(p.TextMuted)
			})
		} else {
			if magpieHub != nil {
				a.renderLegacyMagpieHubCard(c, p, *magpieHub, s.ShowAllMagpieManaged, s.Busy, act)
			}
			if magpieHub != nil && len(standalone) > 0 {
				ui.Row(c).WidthPercent(100).Padding(4, 2, 0, 2).AlignItems(ui.Center).Children(func() {
					tText(c, "Other detected clients").FontSize(10.5).FontWeight(600).TextColor(p.TextMuted)
				})
			}
			for _, cl := range standalone {
				a.renderLegacyMCPClientRow(c, p, cl, s.Busy, act)
			}
		}

		if len(undetected) > 0 {
			toggleLbl := trf("Show undetected clients (%d)", len(undetected))
			toggleIcon := icons.SVG(icons.ChevronRight)
			if s.ShowUndetected {
				toggleLbl = trf("Hide undetected clients (%d)", len(undetected))
				toggleIcon = icons.SVG(icons.ChevronDown)
			}
			ui.Row(c).Key("legacy-mcp-undetected-toggle").WidthPercent(100).AlignItems(ui.Center).Children(func() {
				secondaryButton(c, p, toggleLbl, toggleIcon, false, func() {
					act.SetShowUndetected(!s.ShowUndetected)
				}).Height(26)
			})
			if s.ShowUndetected {
				wrap := ui.Column(c).Key("legacy-mcp-undetected-list").WidthPercent(100).Gap(6)
				motion.ApplyCollapseTransition(wrap, "12t-mcp-undetected-list", reduceMotion12T(c)).Children(func() {
					for _, cl := range undetected {
						a.renderLegacyMCPClientRow(c, p, cl, s.Busy, act)
					}
				})
			}
		}
	})
}

func (a *app) renderLegacyMagpieHubCard(c *ui.Context, p palette, item uibridge.MCPClientItem, showAll, busy bool, act uibridge.MCPSettingsActions) {
	ui.Column(c).Key("legacy-mcp-client-magpie").WidthPercent(100).Padding(10, 12).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).Gap(8).Children(func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, item.Name).FontSize(12).FontWeight(700).TextColor(p.Text)
					if item.ConfigIssue != "" {
						pillBadge(c, p, legacyMCPConfigIssueLabel(item.ConfigIssue), badgeDanger)
					} else {
						pillBadge(c, p, "MCP", badgeSuccess)
					}
					if item.SkillInstalled {
						pillBadge(c, p, "Skill", badgeAccent)
					}
				})
				ui.Text(c, item.ConfigPath).FontSize(10).TextColor(p.TextMuted).SingleLine().TruncateMiddle()
				if item.ConfigIssue != "" && strings.TrimSpace(item.ConfiguredCommand) != "" {
					ui.Text(c, legacyMCPConfigIssueDetail(item.ConfigIssue, item.ConfiguredCommand)).FontSize(10).TextColor(p.Danger).SingleLine().TruncateMiddle()
				}
			})
			if item.ConfigIssue != "" {
				primaryButton(c, p, "Repair", nil, busy, func() { act.InstallClient(item.ID) }).Height(26)
			} else {
				secondaryButton(c, p, "Reinstall", nil, busy, func() { act.InstallClient(item.ID) }).Height(26)
			}
			dangerButton(c, p, "Remove", nil, busy, func() { act.UninstallClient(item.ID) }).Height(26)
		})
		if len(item.ManagedClientNames) > 0 {
			dotColor := p.Success
			if item.ConfigIssue != "" {
				dotColor = p.Danger
			}
			visible := item.ManagedClientNames
			hidden := 0
			if !showAll && len(visible) > uibridge.MaxCollapsedMagpieClients {
				hidden = len(visible) - uibridge.MaxCollapsedMagpieClients
				visible = visible[:uibridge.MaxCollapsedMagpieClients]
			}
			ui.Column(c).WidthPercent(100).Padding(8, 10).Radius(6).Background(p.Surface).Border(1, p.Border).Gap(6).Children(func() {
				ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, trf("Routed via Magpie (%d)", len(item.ManagedClientNames))).FontSize(10.5).FontWeight(600).TextColor(p.TextMuted)
				})
				ui.Row(c).WidthPercent(100).Wrap().Gap(6).AlignItems(ui.Center).Children(func() {
					for _, name := range visible {
						ui.Row(c).Padding(3, 8).Radius(6).Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Gap(5).Children(func() {
							ui.Box(c).Width(5).Height(5).Radius(999).Background(dotColor).Shrink(0)
							ui.Text(c, name).FontSize(10.5).FontWeight(500).TextColor(p.Text).SingleLine()
						})
					}
					if hidden > 0 {
						moreLbl := trf("+%d more", hidden)
						btn := ui.ButtonBase(c).Key("legacy-magpie-managed-more").Label(moreLbl).
							Padding(3, 8).Radius(6).Background(p.AccentSoft).Border(1, p.AccentSoftBorder).Center()
						btn.Children(func() {
							ui.Text(c, moreLbl).FontSize(10.5).FontWeight(600).TextColor(p.Accent).SingleLine()
						})
						if btn.Clicked() {
							act.SetShowAllMagpieManaged(true)
						}
					} else if showAll && len(item.ManagedClientNames) > uibridge.MaxCollapsedMagpieClients {
						colLbl := tr("Collapse")
						btn := ui.ButtonBase(c).Key("legacy-magpie-managed-collapse").Label(colLbl).
							Padding(3, 8).Radius(6).Background(p.SurfaceSubtle).Border(1, p.Border).Center()
						btn.Children(func() {
							ui.Text(c, colLbl).FontSize(10.5).FontWeight(600).TextColor(p.TextMuted).SingleLine()
						})
						if btn.Clicked() {
							act.SetShowAllMagpieManaged(false)
						}
					}
				})
			})
		}
	})
}

func (a *app) renderLegacyMCPClientRow(c *ui.Context, p palette, item uibridge.MCPClientItem, busy bool, act uibridge.MCPSettingsActions) {
	detected := item.ClientPresent || item.MCPInstalled || item.ManagedBy != ""
	nameColor := p.Text
	if !detected {
		nameColor = p.TextMuted
	}
	installLbl := "Install MCP"
	if strings.TrimSpace(item.SkillPath) != "" {
		installLbl = "Install MCP + Skill"
	}
	ui.Row(c).Key("legacy-mcp-client-"+item.ID).WidthPercent(100).Padding(7, 10).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, item.Name).FontSize(11.5).FontWeight(650).TextColor(nameColor)
				if item.MCPInstalled {
					if item.ConfigIssue != "" {
						pillBadge(c, p, legacyMCPConfigIssueLabel(item.ConfigIssue), badgeDanger)
					} else {
						pillBadge(c, p, "MCP", badgeSuccess)
					}
				}
				if item.SkillInstalled {
					pillBadge(c, p, "Skill", badgeAccent)
				}
				if item.ID == "magpie" && item.ManagedCount > 0 {
					pillBadge(c, p, trf("Routing %d clients", item.ManagedCount), badgeAccent)
				}
				if item.ManagedBy != "" {
					tone := badgeAccent
					if item.ConfigIssue != "" {
						tone = badgeDanger
					}
					pillBadge(c, p, tr("Managed by Magpie"), tone)
				}
				if !item.MCPInstalled && item.ManagedBy == "" && item.ClientPresent {
					pillBadge(c, p, tr("Detected"), badgeSuccess)
				}
				if !detected {
					pillBadge(c, p, tr("Not detected"), badgeNeutral)
				}
			})
			ui.Text(c, item.ConfigPath).FontSize(10).TextColor(p.TextMuted).SingleLine().TruncateMiddle()
			if item.MCPInstalled && item.ConfigIssue != "" && strings.TrimSpace(item.ConfiguredCommand) != "" {
				ui.Text(c, legacyMCPConfigIssueDetail(item.ConfigIssue, item.ConfiguredCommand)).FontSize(10).TextColor(p.Danger).SingleLine().TruncateMiddle()
			}
		})
		switch {
		case item.MCPInstalled && item.ConfigIssue != "":
			primaryButton(c, p, "Repair", nil, busy, func() { act.InstallClient(item.ID) }).Height(26)
			dangerButton(c, p, "Remove", nil, busy, func() { act.UninstallClient(item.ID) }).Height(26)
		case item.MCPInstalled && item.ManagedBy != "":
			secondaryButton(c, p, "Managed by Magpie", nil, true, nil).Height(26)
			dangerButton(c, p, "Remove", nil, busy, func() { act.UninstallClient(item.ID) }).Height(26)
		case item.MCPInstalled:
			secondaryButton(c, p, "Reinstall", nil, busy, func() { act.InstallClient(item.ID) }).Height(26)
			dangerButton(c, p, "Remove", nil, busy, func() { act.UninstallClient(item.ID) }).Height(26)
		case item.ManagedBy != "":
			secondaryButton(c, p, "Managed by Magpie", nil, true, nil).Height(26)
		case item.ClientPresent:
			primaryButton(c, p, installLbl, nil, busy, func() { act.InstallClient(item.ID) }).Height(26)
		default:
			secondaryButton(c, p, "Not detected", nil, true, nil).Height(26)
		}
	})
}

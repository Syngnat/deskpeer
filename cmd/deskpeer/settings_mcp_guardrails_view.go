package main

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
)

func (a *app) renderLegacyMCPGuardrailsCard(c *ui.Context, p palette) {
	s := a.buildBridgeMCPSettingsState()
	act := a.buildBridgeMCPSettingsActions()
	isWhitelist := s.GuardrailMode == hostsession.MCPGuardrailModeWhitelist
	modeIdx := 0
	if isWhitelist {
		modeIdx = 1
	}

	elevatedCard(c, p, 16, 18, 12, func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
			tText(c, "AI App Guardrails & Audit").FontSize(13).FontWeight(700).TextColor(p.Text)
			ui.Box(c).Grow(1)
			if isWhitelist {
				pillBadge(c, p, tr("Whitelist only"), badgeAccent)
			} else {
				pillBadge(c, p, tr("Blacklist"), badgeSuccess)
			}
			secondaryButton(c, p, "Reset Defaults", nil, false, act.ResetGuardrails).Height(26)
		})

		tText(c, "Control which apps external AI MCP clients may operate on this PC, and review the local AI action audit timeline.").
			FontSize(10.5).LineHeight(1.4).TextColor(p.TextMuted)

		if s.GuardrailError != "" {
			ui.Text(c, s.GuardrailError).FontSize(11).TextColor(p.Danger)
		} else if s.GuardrailStatus != "" {
			ui.Text(c, s.GuardrailStatus).FontSize(11).TextColor(p.Success)
		}

		ui.Column(c).WidthPercent(100).Gap(4).Children(func() {
			tText(c, "Block sensitive apps by default, or switch to strict whitelist mode.").FontSize(10.5).TextColor(p.TextMuted)
			if craftedSegmentedFull(c, p, &modeIdx, tr("AI Guardrail Mode"), "Blacklist (recommended)", "Whitelist only") {
				if modeIdx == 1 {
					act.SetGuardrailMode(hostsession.MCPGuardrailModeWhitelist)
				} else {
					act.SetGuardrailMode(hostsession.MCPGuardrailModeBlacklist)
				}
			}
		})

		allowDel := s.AllowDestructiveFS
		compactToggleRowDisabled(c, p, "Allow confirmed file deletion",
			"When enabled, AI MCP clients may delete files only with explicit confirm=true (moves to Recycle Bin / Trash by default; system folders always protected).",
			&allowDel, false, act.SetAllowDestructiveFS)

		a.renderLegacyMCPGuardrailRules(c, p, s, act, isWhitelist)

		ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)
		a.renderLegacyMCPAuditTimeline(c, p, s, act)
	})
}

func (a *app) renderLegacyMCPGuardrailRules(c *ui.Context, p palette, s uibridge.MCPSettingsState, act uibridge.MCPSettingsActions, isWhitelist bool) {
	rules := s.BlockedApps
	title := "Protected sensitive apps (blocked)"
	placeholder := "Add app or window keyword (e.g. 1password, wechat, bank)"
	if isWhitelist {
		rules = s.AllowedApps
		title = "Allowed apps (strict whitelist)"
		placeholder = "Add allowed app keyword (e.g. code, chrome, notepad)"
	}

	ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
		tText(c, title).FontSize(11.5).FontWeight(650).TextColor(p.Text)
		draft := s.GuardrailRuleDraft
		ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Grow(1).MinWidth(0).Children(func() {
				textInputField(c, p, &draft, textInputOptions{
					Label:       title,
					Placeholder: placeholder,
					Height:      30,
					OnChange:    func() { act.SetGuardrailRuleDraft(draft) },
				})
			})
			primaryButton(c, p, "Add Rule", nil, strings.TrimSpace(draft) == "", act.AddGuardrailRule).Height(30)
		})

		if len(rules) == 0 {
			emptyMsg := "No blocked apps configured."
			if isWhitelist {
				emptyMsg = "Whitelist is empty — all GUI app interactions from external AI are currently blocked."
			}
			ui.Row(c).WidthPercent(100).Padding(8, 10).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
				tText(c, emptyMsg).FontSize(10.5).TextColor(p.TextMuted)
			})
			return
		}

		ui.Row(c).WidthPercent(100).Wrap().Gap(6).Children(func() {
			for _, r := range rules {
				rule := r
				ui.Row(c).Key("legacy-guardrail-rule-"+rule).Padding(4, 8).Radius(999).Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Gap(6).Children(func() {
					ui.Text(c, rule).Font("monospace").FontSize(10.5).TextColor(p.Text)
					rmBtn := ui.ButtonBase(c).Label(trf("Remove %s", rule)).Padding(1, 4).Radius(999).Center()
					rmBtn.Children(func() {
						ui.Text(c, "×").FontSize(11).FontWeight(700).TextColor(p.TextMuted)
					})
					if rmBtn.Clicked() {
						act.RemoveGuardrailRule(rule)
					}
				})
			}
		})
	})
}

func (a *app) renderLegacyMCPAuditTimeline(c *ui.Context, p palette, s uibridge.MCPSettingsState, act uibridge.MCPSettingsActions) {
	toggleLbl := trf("Show AI Audit Timeline (%d)", len(s.AuditEntries))
	toggleIcon := icons.SVG(icons.ChevronRight)
	if s.ShowAuditTimeline {
		toggleLbl = trf("Hide AI Audit Timeline (%d)", len(s.AuditEntries))
		toggleIcon = icons.SVG(icons.ChevronDown)
	}
	ui.Row(c).Key("legacy-mcp-audit-bar").WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
		secondaryButton(c, p, toggleLbl, toggleIcon, false, func() {
			act.SetShowAuditTimeline(!s.ShowAuditTimeline)
		}).Height(26)
		ui.Box(c).Grow(1)
		if s.ShowAuditTimeline {
			secondaryButton(c, p, "Refresh", refreshSVG, false, act.RefreshAudit).Height(26)
			dangerButton(c, p, "Clear", icons.SVG(icons.Trash), len(s.AuditEntries) == 0, act.ClearAudit).Height(26)
		}
	})

	if !s.ShowAuditTimeline {
		return
	}
	wrap := ui.Column(c).Key("legacy-mcp-audit-list").WidthPercent(100).Gap(6)
	motion.ApplyCollapseTransition(wrap, "12t-mcp-audit-timeline", reduceMotion12T(c)).Children(func() {
		if len(s.AuditEntries) == 0 {
			ui.Row(c).WidthPercent(100).Padding(8, 10).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
				tText(c, "No AI MCP operations recorded on this host yet.").FontSize(10.5).TextColor(p.TextMuted)
			})
			return
		}
		for _, item := range s.AuditEntries {
			ui.Row(c).Key("legacy-audit-"+item.ID).WidthPercent(100).Padding(6, 10).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						if item.TimeLabel != "" {
							ui.Text(c, item.TimeLabel).Font("monospace").FontSize(10).TextColor(p.TextMuted)
						}
						if item.Blocked {
							pillBadge(c, p, tr("Blocked"), badgeDanger)
						} else if item.Kind != "" {
							pillBadge(c, p, strings.ToUpper(item.Kind), badgeNeutral)
						}
						if item.TargetApp != "" {
							ui.Text(c, item.TargetApp).Font("monospace").FontSize(10).FontWeight(650).TextColor(p.Text)
						}
					})
					ui.Text(c, item.Summary).FontSize(11).TextColor(p.Text).SingleLine()
				})
			})
		}
	})
}

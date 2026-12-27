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

func renderMCPGuardrailsCard(c *ui.Context, tok styles.Tokens, s uibridge.SettingsState, act uibridge.Actions, reduceMotion bool) {
	m := s.MCP
	mAct := act.Settings.MCP
	isWhitelist := m.GuardrailMode == uibridge.GuardrailModeWhitelist
	modeIdx := 0
	if isWhitelist {
		modeIdx = 1
	}

	kit.Card(c, tok, 20, 22, 14, func() {
		modeLbl := act.Translate("Blacklist")
		modeTone := styles.ToneSuccess
		if isWhitelist {
			modeLbl = act.Translate("Whitelist only")
			modeTone = styles.ToneAccent
		}
		kit.SectionHeader(c, tok,
			act.Translate("AI App Guardrails & Audit"),
			act.Translate("Control which apps external AI MCP clients may operate on this PC, and review the local AI action audit timeline."),
			func() {
				kit.StatusPill(c, tok, modeLbl, modeTone, true)
				kit.KeycapButton(c, tok, act.Translate("Reset Defaults"), kit.ButtonOpts{
					Icon:         icons.RotateCcw,
					Height:       30,
					ReduceMotion: reduceMotion,
				}, mAct.ResetGuardrails)
			},
		)

		if m.GuardrailError != "" {
			kit.Banner(c, tok, icons.ShieldAlert, act.Translate("AI Guardrails"), m.GuardrailError, styles.ToneDanger, nil)
		} else if m.GuardrailStatus != "" {
			kit.Banner(c, tok, icons.Check, m.GuardrailStatus, "", styles.ToneSuccess, nil)
		}

		kit.GrooveRow(c, tok, 10, 14, 10, styles.RadiusMD, func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, act.Translate("AI Guardrail Mode")).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary)
				ui.Text(c, act.Translate("Block sensitive apps by default, or switch to strict whitelist mode.")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
			})
			kit.SegmentedGroove(c, tok, []kit.SegmentItem{
				{Label: act.Translate("Blacklist (recommended)")},
				{Label: act.Translate("Whitelist only")},
			}, modeIdx, false, true, reduceMotion, func(idx int) {
				if idx == 1 {
					mAct.SetGuardrailMode(uibridge.GuardrailModeWhitelist)
				} else {
					mAct.SetGuardrailMode(uibridge.GuardrailModeBlacklist)
				}
			})
		})

		kit.ToggleRow(c, tok,
			act.Translate("Allow confirmed file deletion"),
			act.Translate("When enabled, AI MCP clients may delete files only with explicit confirm=true (moves to Recycle Bin / Trash by default; system folders always protected)."),
			m.AllowDestructiveFS, false, reduceMotion, mAct.SetAllowDestructiveFS,
		)

		renderN4MCPGuardrailRules(c, tok, m, act, mAct, isWhitelist, reduceMotion)

		kit.Divider(c, tok)
		renderN4MCPAuditTimeline(c, tok, m, act, mAct, reduceMotion)
	})
}

func renderN4MCPGuardrailRules(
	c *ui.Context,
	tok styles.Tokens,
	m uibridge.MCPSettingsState,
	act uibridge.Actions,
	mAct uibridge.MCPSettingsActions,
	isWhitelist bool,
	reduceMotion bool,
) {
	rules := m.BlockedApps
	title := act.Translate("Protected sensitive apps (blocked)")
	placeholder := act.Translate("Add app or window keyword (e.g. 1password, wechat, bank)")
	if isWhitelist {
		rules = m.AllowedApps
		title = act.Translate("Allowed apps (strict whitelist)")
		placeholder = act.Translate("Add allowed app keyword (e.g. code, chrome, notepad)")
	}

	ui.Column(c).WidthPercent(100).Gap(8).Children(func() {
		ui.Text(c, title).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary)
		draft := m.GuardrailRuleDraft
		ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Grow(1).MinWidth(0).Children(func() {
				kit.TextField(c, tok, draft, kit.TextFieldOpts{
					Label:       title,
					Placeholder: placeholder,
					Icon:        icons.Shield,
					Height:      34,
					OnChange: func(v string) {
						draft = v
						mAct.SetGuardrailRuleDraft(v)
					},
				})
			})
			kit.PrimaryButton(c, tok, act.Translate("Add Rule"), kit.ButtonOpts{
				Icon:         icons.Plus,
				Height:       34,
				Disabled:     strings.TrimSpace(draft) == "",
				ReduceMotion: reduceMotion,
			}, mAct.AddGuardrailRule)
		})

		if len(rules) == 0 {
			emptyMsg := act.Translate("No blocked apps configured.")
			if isWhitelist {
				emptyMsg = act.Translate("Whitelist is empty — all GUI app interactions from external AI are currently blocked.")
			}
			kit.Banner(c, tok, icons.Info, emptyMsg, "", styles.ToneNeutral, nil)
			return
		}

		ui.Row(c).WidthPercent(100).Wrap().Gap(6).Children(func() {
			for _, r := range rules {
				rule := r
				ui.Box(c).Key("n4-guardrail-rule-" + rule).Children(func() {
					kit.GrooveRow(c, tok, 4, 10, 6, styles.RadiusPill, func() {
						ui.Text(c, rule).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextPrimary).SingleLine()
						kit.IconKeycap(c, tok, icons.Close, fmt.Sprintf(act.Translate("Remove %s"), rule), 20, false, false, reduceMotion, func() {
							mAct.RemoveGuardrailRule(rule)
						})
					})
				})
			}
		})
	})
}

func renderN4MCPAuditTimeline(
	c *ui.Context,
	tok styles.Tokens,
	m uibridge.MCPSettingsState,
	act uibridge.Actions,
	mAct uibridge.MCPSettingsActions,
	reduceMotion bool,
) {
	toggleLbl := fmt.Sprintf(act.Translate("Show AI Audit Timeline (%d)"), len(m.AuditEntries))
	toggleIcon := icons.ChevronRight
	if m.ShowAuditTimeline {
		toggleLbl = fmt.Sprintf(act.Translate("Hide AI Audit Timeline (%d)"), len(m.AuditEntries))
		toggleIcon = icons.ChevronDown
	}
	ui.Row(c).Key("n4-mcp-audit-bar").WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
		kit.KeycapButton(c, tok, toggleLbl, kit.ButtonOpts{
			Icon:         toggleIcon,
			Height:       28,
			ReduceMotion: reduceMotion,
		}, func() {
			mAct.SetShowAuditTimeline(!m.ShowAuditTimeline)
		})
		ui.Box(c).Grow(1)
		if m.ShowAuditTimeline {
			kit.KeycapButton(c, tok, act.Translate("Refresh"), kit.ButtonOpts{
				Icon:         icons.Refresh,
				Height:       28,
				ReduceMotion: reduceMotion,
			}, mAct.RefreshAudit)
			kit.DangerButton(c, tok, act.Translate("Clear"), false, kit.ButtonOpts{
				Icon:         icons.Trash,
				Height:       28,
				Disabled:     len(m.AuditEntries) == 0,
				ReduceMotion: reduceMotion,
			}, mAct.ClearAudit)
		}
	})

	if !m.ShowAuditTimeline {
		return
	}
	wrap := ui.Column(c).Key("n4-mcp-audit-list").WidthPercent(100).Gap(8)
	motion.ApplyCollapseTransition(wrap, "n4-mcp-audit-collapse", reduceMotion).Children(func() {
		if len(m.AuditEntries) == 0 {
			kit.Banner(c, tok, icons.Clock, act.Translate("No AI MCP operations recorded on this host yet."), "", styles.ToneNeutral, nil)
			return
		}
		for _, item := range m.AuditEntries {
			entry := item
			ui.Box(c).Key("n4-audit-" + entry.ID).WidthPercent(100).Children(func() {
				kit.GrooveRow(c, tok, 8, 12, 8, styles.RadiusSM, func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
						ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
							if entry.TimeLabel != "" {
								ui.Text(c, entry.TimeLabel).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine()
							}
							if entry.Blocked {
								kit.StatusPill(c, tok, act.Translate("Blocked"), styles.ToneDanger, true)
							} else if entry.Kind != "" {
								kit.StatusPill(c, tok, strings.ToUpper(entry.Kind), styles.ToneNeutral, false)
							}
							if entry.TargetApp != "" {
								ui.Text(c, entry.TargetApp).Font(styles.FontMono).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary).SingleLine()
							}
						})
						ui.Text(c, entry.Summary).FontSize(styles.TextSM).TextColor(tok.ColorTextPrimary).SingleLine()
					})
				})
			})
		}
	})
}

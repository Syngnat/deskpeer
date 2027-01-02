package session

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderAgentComposerCockpitTools(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	agentReadyToSend bool,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	_ = agentReadyToSend
	cAct := act.Agent.Cockpit
	ck := ag.Cockpit
	peekLbl := act.Translate("Peek Host")
	if ck.SnapshotLoading {
		peekLbl = act.Translate("Capturing…")
	}
	disabled := ck.SnapshotLoading || !ag.Ready
	c.Key("agent-peek-btn")
	btn := kit.IconKeycap(c, tok, icons.Camera, peekLbl, 26, true, false, reduceMotion, func() {
		if !disabled {
			cAct.CaptureSnapshot()
		}
	}).Tooltip(peekLbl)
	if disabled {
		btn.Disabled(true).Opacity(0.45)
	}
}

func renderAgentSlashMenu(
	c *ui.Context,
	tok styles.Tokens,
	ck uibridge.AgentCockpitState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	if !ck.SlashMenuOpen || len(ck.SlashCommands) == 0 {
		return
	}
	cAct := act.Agent.Cockpit
	kit.Groove(c, tok, 8, 10, 4, styles.RadiusSM, func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(c, act.Translate("Commands")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextMuted).Grow(1)
			ui.Text(c, act.Translate("↑↓ navigate · Tab/Enter select · Esc dismiss")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
		})
		ui.Scroll(c).WidthPercent(100).MaxHeight(200).KeepScrollbars(true).ScrollbarStyle(styles.ScrollbarStyle(tok, false)).Children(func() {
			ui.Column(c).WidthPercent(100).Gap(3).Children(func() {
				for idx, item := range ck.SlashCommands {
					cmd := item
					selected := idx == ck.ActiveMenuIndex
					ui.Box(c).Key("slash-" + cmd.Command).WidthPercent(100).Children(func() {
						kit.ListRow(c, tok, cmd.Command, selected, func() {
							cAct.SelectSlashCommand(cmd.Command)
						}, func() {
							ui.Text(c, cmd.Command).Font(styles.FontMono).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary)
							ui.Text(c, cmd.Description).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).Grow(1).SingleLine().TruncateMiddle()
							if cmd.Scope == "cli" {
								kit.StatusPill(c, tok, "CLI", styles.ToneAccent, false)
							} else {
								kit.StatusPill(c, tok, "DeskPeer", styles.ToneNeutral, false)
							}
						})
					})
				}
			})
		})
	})
	_ = reduceMotion
}

func renderAgentAtMenu(
	c *ui.Context,
	tok styles.Tokens,
	ck uibridge.AgentCockpitState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	if !ck.AtMenuOpen {
		return
	}
	cAct := act.Agent.Cockpit
	kit.Groove(c, tok, 8, 10, 4, styles.RadiusSM, func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(c, act.Translate("Workspace files")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextMuted).Grow(1)
			if ck.AtLoading {
				ui.Text(c, act.Translate("Searching…")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
			}
		})
		if len(ck.AtMatches) == 0 && !ck.AtLoading {
			ui.Text(c, act.Translate("No matching files in workspace.")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
			return
		}
		ui.Scroll(c).WidthPercent(100).MaxHeight(150).KeepScrollbars(true).ScrollbarStyle(styles.ScrollbarStyle(tok, false)).Children(func() {
			ui.Column(c).WidthPercent(100).Gap(3).Children(func() {
				for idx, m := range ck.AtMatches {
					match := m
					selected := idx == ck.ActiveMenuIndex
					ui.Box(c).Key("at-" + match.Path).WidthPercent(100).Children(func() {
						kit.ListRow(c, tok, match.Path, selected, func() {
							cAct.SelectAtFile(match.Path)
						}, func() {
							ui.Icon(c, icons.SVG(icons.FileCode)).Size(13, 13).TextColor(tok.ColorTextSecondary)
							ui.Text(c, match.Path).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextPrimary).Grow(1).SingleLine().TruncateMiddle()
						})
					})
				}
			})
		})
	})
	_ = reduceMotion
}

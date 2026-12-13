package session

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderAgentCockpitStrip(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	cAct := act.Agent.Cockpit
	ck := ag.Cockpit
	tasksLbl := act.Translate("Tasks")
	if len(ck.Tasks) > 0 {
		tasksLbl = fmt.Sprintf("%s (%d)", tasksLbl, len(ck.Tasks))
	}
	diffLbl := act.Translate("Diff")
	if ck.Diff.TotalFiles > 0 {
		diffLbl = fmt.Sprintf("%s (%d)", diffLbl, ck.Diff.TotalFiles)
	}
	policyLbl := uibridge.FormatApprovalPolicyLabel(ck.ApprovalPolicy, act.Translate)
	nextPolicy := "safe_auto"
	switch ck.ApprovalPolicy {
	case "safe_auto":
		nextPolicy = "strict"
	case "strict":
		nextPolicy = "balanced"
	}

	kit.GrooveRow(c, tok, 6, 10, 6, styles.RadiusMD, func() {
		kit.KeycapButton(c, tok, tasksLbl, kit.ButtonOpts{
			Icon: icons.ListChecks, Height: 26, ReduceMotion: reduceMotion,
		}, cAct.ToggleTasksDrawer)
		kit.KeycapButton(c, tok, diffLbl, kit.ButtonOpts{
			Icon: icons.GitDiff, Height: 26, Disabled: ag.CurrentCwd == "", ReduceMotion: reduceMotion,
		}, cAct.OpenDiff)
		kit.KeycapButton(c, tok, act.Translate("Cross-Review"), kit.ButtonOpts{
			Icon: icons.Shield, Height: 26, Disabled: ag.CurrentCwd == "", ReduceMotion: reduceMotion,
		}, func() { cAct.OpenCrossReview("") })
		kit.KeycapButton(c, tok, act.Translate("Handoff"), kit.ButtonOpts{
			Icon: icons.ArrowLeftRight, Height: 26, ReduceMotion: reduceMotion,
		}, cAct.OpenHandoffModal)

		kit.VerticalDivider(c, tok, 18)

		kit.KeycapButton(c, tok, act.Translate("Safety")+": "+policyLbl, kit.ButtonOpts{
			Key:          "agent-policy-btn",
			Icon:         icons.Shield,
			Height:       26,
			ReduceMotion: reduceMotion,
		}, func() { cAct.SelectApprovalPolicy(nextPolicy) })

		ui.Box(c).Grow(1).MinWidth(4)

		if ag.PtyAlive && ag.ViewMode == 0 {
			kit.KeycapButton(c, tok, act.Translate("Terminal running"), kit.ButtonOpts{
				Key:          "n4-bg-pty-pill",
				Icon:         icons.Terminal,
				Height:       26,
				Radius:       styles.RadiusPill,
				ReduceMotion: reduceMotion,
			}, func() { act.Agent.SwitchViewMode(1) })
		}

		if ck.CanEscalate {
			kit.KeycapButton(c, tok, act.Translate("Desktop"), kit.ButtonOpts{
				Icon: icons.Monitor, Tooltip: act.Translate("Open Desktop View"), Height: 26, ReduceMotion: reduceMotion,
			}, func() { cAct.EscalateSession("desktop") })
			kit.KeycapButton(c, tok, act.Translate("Files"), kit.ButtonOpts{
				Icon: icons.Folder, Tooltip: act.Translate("Browse Workspace Files"), Height: 26, ReduceMotion: reduceMotion,
			}, func() { cAct.EscalateSession("files") })
			kit.KeycapButton(c, tok, act.Translate("Shell"), kit.ButtonOpts{
				Icon: icons.Terminal, Tooltip: act.Translate("Open Shell in Workspace"), Height: 26, ReduceMotion: reduceMotion,
			}, func() { cAct.EscalateSession("shell") })
		}
	})
}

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
	kit.KeycapButton(c, tok, peekLbl, kit.ButtonOpts{
		Key:          "agent-peek-btn",
		Icon:         icons.Camera,
		Height:       26,
		Radius:       styles.RadiusPill,
		Disabled:     ck.SnapshotLoading || !ag.Ready,
		ReduceMotion: reduceMotion,
	}, cAct.CaptureSnapshot)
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
			ui.Text(c, act.Translate("Tab to complete · Esc to dismiss")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
		})
		ui.Scroll(c).WidthPercent(100).MaxHeight(200).KeepScrollbars(true).ScrollbarStyle(styles.ScrollbarStyle(tok, false)).Children(func() {
			ui.Column(c).WidthPercent(100).Gap(3).Children(func() {
				for _, item := range ck.SlashCommands {
					cmd := item
					ui.Box(c).Key("slash-" + cmd.Command).WidthPercent(100).Children(func() {
						kit.ListRow(c, tok, cmd.Command, false, func() {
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
				for _, m := range ck.AtMatches {
					match := m
					ui.Box(c).Key("at-" + match.Path).WidthPercent(100).Children(func() {
						kit.ListRow(c, tok, match.Path, false, func() {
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

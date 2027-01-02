package session

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderAgentCrewComposerChip(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	if !ag.SupportsCrew {
		return
	}
	aAct := act.Agent
	lbl := act.Translate("✦ Crew")
	tip := act.Translate("Launch multi-agent AI Crew on an objective")
	if ag.CrewModeEnabled {
		kit.PrimaryButton(c, tok, lbl, kit.ButtonOpts{
			Key:          "n4-agent-crew-toggle",
			Height:       26,
			Radius:       styles.RadiusPill,
			ReduceMotion: reduceMotion,
		}, aAct.ToggleCrewMode).Tooltip(tip)
	} else {
		kit.KeycapButton(c, tok, lbl, kit.ButtonOpts{
			Key:          "n4-agent-crew-toggle",
			Height:       26,
			Radius:       styles.RadiusPill,
			ReduceMotion: reduceMotion,
		}, aAct.ToggleCrewMode).Tooltip(tip)
	}

	poolLbl := uibridge.FormatCrewTeamSummary(ag.CrewAllowedAgents, ag.CrewMaxParallel, act.Translate)
	poolTip := act.Translate("AI Crew Team & Concurrency")
	if ag.CrewPoolOpen {
		kit.PrimaryButton(c, tok, poolLbl, kit.ButtonOpts{
			Key:          "n4-agent-crew-pool-btn",
			Icon:         icons.Sliders,
			Height:       26,
			Radius:       styles.RadiusPill,
			ReduceMotion: reduceMotion,
		}, aAct.ToggleCrewPool).Tooltip(poolTip)
		return
	}
	kit.KeycapButton(c, tok, poolLbl, kit.ButtonOpts{
		Key:          "n4-agent-crew-pool-btn",
		Icon:         icons.Sliders,
		Height:       26,
		Radius:       styles.RadiusPill,
		ReduceMotion: reduceMotion,
	}, aAct.ToggleCrewPool).Tooltip(poolTip)
}

func renderAgentCrewPoolPanel(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	if !ag.CrewPoolOpen || !ag.SupportsCrew {
		return
	}
	aAct := act.Agent
	kit.Groove(c, tok, 8, 10, 8, styles.RadiusSM, func() {
		ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.SVG(icons.Sliders)).Size(14, 14).TextColor(tok.ColorTextSecondary).Shrink(0)
			ui.Text(c, act.Translate("AI Crew Team & Concurrency")).
				FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1)
			kit.IconKeycap(c, tok, icons.Close, act.Translate("Close"), 22, true, false, reduceMotion, aAct.ToggleCrewPool)
		})

		ui.Row(c).WidthPercent(100).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
			autoSelected := len(ag.CrewAllowedAgents) == 0
			autoLbl := act.Translate("Auto Team (All available)")
			if autoSelected {
				kit.PrimaryButton(c, tok, autoLbl, kit.ButtonOpts{
					Key: "n4-crew-pool-auto", Icon: icons.Check, Height: 24, Radius: styles.RadiusPill, ReduceMotion: reduceMotion,
				}, func() { aAct.ToggleCrewAllowedAgent("") })
			} else {
				kit.KeycapButton(c, tok, autoLbl, kit.ButtonOpts{
					Key: "n4-crew-pool-auto", Height: 24, Radius: styles.RadiusPill, ReduceMotion: reduceMotion,
				}, func() { aAct.ToggleCrewAllowedAgent("") })
			}

			for _, item := range ag.Agents {
				if !item.Selectable() || !item.SupportsStream {
					continue
				}
				opt := item
				selected := uibridge.IsCrewAgentSelected(ag.CrewAllowedAgents, opt.ID)
				if selected {
					kit.PrimaryButton(c, tok, opt.Name, kit.ButtonOpts{
						Key: "n4-crew-pool-" + opt.ID, Icon: icons.Check, Height: 24, Radius: styles.RadiusPill, ReduceMotion: reduceMotion,
					}, func() { aAct.ToggleCrewAllowedAgent(opt.ID) })
				} else {
					kit.KeycapButton(c, tok, opt.Name, kit.ButtonOpts{
						Key: "n4-crew-pool-" + opt.ID, Icon: icons.Cpu, Height: 24, Radius: styles.RadiusPill, ReduceMotion: reduceMotion,
					}, func() { aAct.ToggleCrewAllowedAgent(opt.ID) })
				}
			}
		})

		curPar := ag.CrewMaxParallel
		if curPar <= 0 {
			curPar = uibridge.DefaultCrewMaxParallel
		}
		ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, act.Translate("Max parallel workers")).
				FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).Grow(1)
			for n := 1; n <= uibridge.MaxCrewParallel; n++ {
				val := n
				lbl := fmt.Sprintf("%d", val)
				if val == curPar {
					kit.PrimaryButton(c, tok, lbl, kit.ButtonOpts{
						Key: fmt.Sprintf("n4-crew-par-%d", val), Height: 24, ReduceMotion: reduceMotion,
					}, func() { aAct.SetCrewMaxParallel(val) })
				} else {
					kit.KeycapButton(c, tok, lbl, kit.ButtonOpts{
						Key: fmt.Sprintf("n4-crew-par-%d", val), Height: 24, ReduceMotion: reduceMotion,
					}, func() { aAct.SetCrewMaxParallel(val) })
				}
			}
		})
	})
}

func renderAgentCrewInspectBanner(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	w := ag.InspectingCrewWorker
	if w == nil {
		return
	}
	aAct := act.Agent
	title := fmt.Sprintf(act.Translate("Inspecting worker stream: %s"), uibridge.CrewWorkerDisplayTitle(*w))
	detail := strings.TrimSpace(w.ProgressNote)
	ui.Box(c).Key("n4-agent-crew-inspect-banner").WidthPercent(100).Shrink(0).Children(func() {
		kit.Banner(c, tok, icons.Eye, title, detail, styles.ToneAccent, func() {
			if strings.TrimSpace(w.WorktreePath) != "" {
				kit.KeycapButton(c, tok, act.Translate("Diff"), kit.ButtonOpts{
					Key:          "n4-crew-inspect-diff",
					Icon:         icons.GitDiff,
					Height:       26,
					ReduceMotion: reduceMotion,
				}, func() { aAct.PreviewCrewDiff(w.WorktreePath) })
			}
			kit.PrimaryButton(c, tok, act.Translate("← Back to Coordinator"), kit.ButtonOpts{
				Key:          "n4-crew-inspect-back",
				Height:       26,
				ReduceMotion: reduceMotion,
			}, aAct.ExitCrewWorkerInspect)
		})
	})
}

func renderAgentOverviewCrewSection(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	crew := ag.ActiveCrew
	if crew == nil {
		return
	}
	aAct := act.Agent
	expanded := uibridge.IsOverviewSectionExpanded(ag.OverviewExpanded, uibridge.OverviewSectionCrew)
	needsYou := uibridge.EffectiveCrewNeedsYouCount(*crew)
	badgeCount := len(crew.Workers)
	if needsYou > 0 {
		badgeCount = needsYou
	}

	ui.Box(c).WidthPercent(100).Height(1).Background(tok.ColorDivider).Margin(4, 0)
	renderOverviewSectionHeader(c, tok, "n4-ov-crew-hdr", act.Translate("AI Crew"), badgeCount, expanded, nil, func() {
		aAct.ToggleOverviewSection(uibridge.OverviewSectionCrew)
	})
	if !expanded {
		return
	}

	statusLbl, statusTone := uibridge.FormatCrewStatusBadge(crew.Status, act.Translate)
	ui.Column(c).Key("n4-ov-crew-body").WidthPercent(100).Padding(6, 6, 6, 8).Gap(5).
		Background(tok.ColorCanvasBG).Radius(styles.RadiusSM).Children(func() {
		ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
			kit.StatusPill(c, tok, statusLbl, crewToastToneToStyle(statusTone), true)
			if crew.TotalTasks > 0 {
				kit.StatusPill(c, tok, fmt.Sprintf(act.Translate("DAG %d/%d"), crew.CompletedTasks, crew.TotalTasks), styles.ToneNeutral, false)
			}
			if needsYou > 0 {
				kit.StatusPill(c, tok, fmt.Sprintf(act.Translate("%d Needs You"), needsYou), styles.ToneWarning, true)
			}
		})
		for _, item := range crew.Workers {
			w := item
			wTitle := uibridge.CrewWorkerDisplayTitle(w)
			lcLbl, _ := uibridge.FormatCrewWorkerLifecycleBadge(w.Lifecycle, w.Outcome, act.Translate)
			renderOverviewRow(c, tok, "n4-ov-cw-"+w.DispatchID, icons.Cpu, wTitle, false, func() {
				ui.Text(c, lcLbl).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).Shrink(0)
			}, func() {
				aAct.InspectCrewWorker(crew.CrewID, w.DispatchID)
			})
		}
		if strings.TrimSpace(crew.IntegrationPath) != "" {
			kit.KeycapButton(c, tok, act.Translate("Preview Total Diff"), kit.ButtonOpts{
				Key:          "n4-ov-crew-diff",
				Icon:         icons.GitDiff,
				Height:       22,
				FullWidth:    true,
				ReduceMotion: reduceMotion,
			}, func() { aAct.PreviewCrewDiff(crew.IntegrationPath) })
		}
	})
}

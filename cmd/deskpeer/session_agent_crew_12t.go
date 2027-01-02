package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
)

func legacyCrewBadgeTone(tone uibridge.ToastTone) badgeTone {
	switch tone {
	case uibridge.ToastSuccess:
		return badgeSuccess
	case uibridge.ToastWarning:
		return badgeAccent
	case uibridge.ToastDanger:
		return badgeDanger
	default:
		return badgeNeutral
	}
}

func (cs *controllerSession) renderLegacyAgentCrewComposerChip(c *ui.Context, p palette, st uibridge.AgentSessionState) {
	if !st.SupportsCrew {
		return
	}
	variant := agentBtnSubtle
	if st.CrewModeEnabled {
		variant = agentBtnSolidAccent
	}
	c.Key("legacy-agent-crew-toggle")
	legacyAgentIconButton(c, p, 0, tr("✦ Crew"), variant, false, 26, cs.toggleAgentCrewMode).
		Radius(999).Tooltip(tr("Launch multi-agent AI Crew on an objective"))

	poolVariant := agentBtnSubtle
	if st.CrewPoolOpen {
		poolVariant = agentBtnSolidAccent
	}
	poolLbl := uibridge.FormatCrewTeamSummary(st.CrewAllowedAgents, st.CrewMaxParallel, tr)
	c.Key("legacy-agent-crew-pool-btn")
	legacyAgentIconButton(c, p, icons.Sliders, poolLbl, poolVariant, false, 26, cs.toggleAgentCrewPool).
		Radius(999).Tooltip(tr("AI Crew Team & Concurrency"))
}

func (cs *controllerSession) renderLegacyAgentCrewPoolPanel(c *ui.Context, p palette, st uibridge.AgentSessionState) {
	if !st.CrewPoolOpen || !st.SupportsCrew {
		return
	}
	ui.Column(c).Key("legacy-agent-crew-pool").WidthPercent(100).Padding(8, 10).Gap(8).
		Radius(10).Background(p.SurfaceSubtle).Border(1, p.Border).Shrink(0).Children(func() {
		ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.SVG(icons.Sliders)).Size(14, 14).TextColor(p.TextMuted).Shrink(0)
			ui.Text(c, tr("AI Crew Team & Concurrency")).FontSize(12).FontWeight(650).TextColor(p.Text).Grow(1)
			legacyAgentIconOnlyButton(c, p, icons.Close, tr("Close"), false, false, 22, cs.toggleAgentCrewPool)
		})

		ui.Row(c).WidthPercent(100).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
			autoVar := agentBtnSubtle
			autoIc := icons.Name(0)
			if len(st.CrewAllowedAgents) == 0 {
				autoVar = agentBtnSolidAccent
				autoIc = icons.Check
			}
			c.Key("legacy-crew-pool-auto")
			legacyAgentIconButton(c, p, autoIc, tr("Auto Team (All available)"), autoVar, false, 24, func() {
				cs.toggleAgentCrewAllowedAgent("")
			}).Radius(999)

			for _, item := range st.Agents {
				if !item.Selectable() || !item.SupportsStream {
					continue
				}
				opt := item
				selected := uibridge.IsCrewAgentSelected(st.CrewAllowedAgents, opt.ID)
				v := agentBtnSubtle
				ic := icons.Cpu
				if selected {
					v = agentBtnSolidAccent
					ic = icons.Check
				}
				c.Key("legacy-crew-pool-" + opt.ID)
				legacyAgentIconButton(c, p, ic, opt.Name, v, false, 24, func() {
					cs.toggleAgentCrewAllowedAgent(opt.ID)
				}).Radius(999)
			}
		})

		curPar := st.CrewMaxParallel
		if curPar <= 0 {
			curPar = uibridge.DefaultCrewMaxParallel
		}
		ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr("Max parallel workers")).FontSize(12).TextColor(p.TextMuted).Grow(1)
			for n := 1; n <= uibridge.MaxCrewParallel; n++ {
				val := n
				v := agentBtnSubtle
				if val == curPar {
					v = agentBtnSolidAccent
				}
				c.Key(fmt.Sprintf("legacy-crew-par-%d", val))
				legacyAgentIconButton(c, p, 0, fmt.Sprintf("%d", val), v, false, 24, func() {
					cs.setAgentCrewMaxParallel(val)
				})
			}
		})
	})
}

func (cs *controllerSession) renderLegacyAgentCrewInspectBanner(c *ui.Context, p palette, st uibridge.AgentSessionState) {
	w := st.InspectingCrewWorker
	if w == nil {
		return
	}
	title := trf("Inspecting worker stream: %s", uibridge.CrewWorkerDisplayTitle(*w))
	ui.Row(c).Key("legacy-agent-crew-inspect-banner").WidthPercent(100).Padding(8, 12).Gap(8).
		Radius(10).Background(p.AccentSoft).Border(1, p.AccentSoftBorder).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Icon(c, icons.SVG(icons.Eye)).Size(15, 15).TextColor(p.AccentOnSurface).Shrink(0)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(12.5).FontWeight(650).TextColor(p.Text).SingleLine().TruncateMiddle()
			if strings.TrimSpace(w.ProgressNote) != "" {
				ui.Text(c, w.ProgressNote).FontSize(11.5).TextColor(p.TextMuted).SingleLine().TruncateMiddle()
			}
		})
		if strings.TrimSpace(w.WorktreePath) != "" {
			legacyAgentIconButton(c, p, icons.GitDiff, tr("Diff"), agentBtnSubtle, false, 26, func() {
				cs.previewAgentCrewDiff(w.WorktreePath)
			})
		}
		legacyAgentIconButton(c, p, 0, tr("← Back to Coordinator"), agentBtnSolidAccent, false, 26, cs.exitAgentCrewWorkerInspect)
	})
}

func (cs *controllerSession) renderLegacyOverviewCrewSection(c *ui.Context, p palette, st uibridge.AgentSessionState) {
	crew := st.ActiveCrew
	if crew == nil {
		return
	}
	expanded := uibridge.IsOverviewSectionExpanded(st.OverviewExpanded, uibridge.OverviewSectionCrew)
	needsYou := uibridge.EffectiveCrewNeedsYouCount(*crew)
	badgeCount := len(crew.Workers)
	if needsYou > 0 {
		badgeCount = needsYou
	}

	ui.Box(c).WidthPercent(100).Height(1).Background(p.Border).Margin(4, 0)
	cs.renderLegacyOverviewSectionHeader(c, p, "legacy-ov-crew-hdr", tr("AI Crew"), badgeCount, expanded, nil, func() {
		cs.toggleAgentOverviewSection(uibridge.OverviewSectionCrew)
	})
	if !expanded {
		return
	}

	statusLbl, statusTone := uibridge.FormatCrewStatusBadge(crew.Status, tr)
	ui.Column(c).Key("legacy-ov-crew-body").WidthPercent(100).Padding(6, 6, 6, 8).Gap(5).
		Background(p.SurfaceSubtle).Radius(8).Children(func() {
		ui.Row(c).WidthPercent(100).Gap(5).Wrap().AlignItems(ui.Center).Children(func() {
			pillBadge(c, p, statusLbl, legacyCrewBadgeTone(statusTone))
			if crew.TotalTasks > 0 {
				pillBadge(c, p, trf("DAG %d/%d", crew.CompletedTasks, crew.TotalTasks), badgeNeutral)
			}
			if needsYou > 0 {
				pillBadge(c, p, trf("%d Needs You", needsYou), badgeAccent)
			}
		})
		for _, item := range crew.Workers {
			w := item
			wTitle := uibridge.CrewWorkerDisplayTitle(w)
			lcLbl, _ := uibridge.FormatCrewWorkerLifecycleBadge(w.Lifecycle, w.Outcome, tr)
			cs.renderLegacyOverviewRow(c, p, "legacy-ov-cw-"+w.DispatchID, icons.Cpu, wTitle, false, func() {
				ui.Text(c, lcLbl).FontSize(11).TextColor(p.TextMuted).Shrink(0)
			}, func() {
				cs.inspectAgentCrewWorker(crew.CrewID, w.DispatchID)
			})
		}
		if strings.TrimSpace(crew.IntegrationPath) != "" {
			legacyAgentIconButton(c, p, icons.GitDiff, tr("Preview Total Diff"), agentBtnSubtle, false, 22, func() {
				cs.previewAgentCrewDiff(crew.IntegrationPath)
			}).WidthPercent(100)
		}
	})
}

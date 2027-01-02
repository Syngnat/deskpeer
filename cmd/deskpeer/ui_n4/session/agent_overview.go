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

const (
	overviewMaxDiffFiles = 4
	overviewMaxTasks     = 4
	overviewMaxArtifacts = 4
)

func renderAgentOverviewPanel(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	cAct := act.Agent.Cockpit
	ck := ag.Cockpit
	artifacts := uibridge.CollectAgentArtifacts(ag.Messages)

	ui.Column(c).Key("n4-agent-overview-wrap").
		Width(272).
		HeightPercent(100).
		Shrink(0).
		Padding(10, 12, 12, 6).
		Children(func() {
			ui.Scroll(c).Key("n4-agent-overview-scroll").
				WidthPercent(100).
				MaxHeightPercent(100).
				KeepScrollbars(false).
				ScrollbarStyle(styles.ScrollbarStyle(tok, false)).
				Children(func() {
					ui.Column(c).Key("n4-agent-overview-card").
						WidthPercent(100).
						Background(tok.SurfaceRaisedCard.From).
						Border(1, tok.ColorDivider).
						Radius(styles.RadiusMD).
						Padding(10, 10, 10, 10).
						Gap(4).
						Children(func() {
							renderAgentOverviewHeader(c, tok, act, reduceMotion)
							renderAgentOverviewPrimaryActions(c, tok, ag, act, reduceMotion)
							renderAgentOverviewCrewSection(c, tok, ag, act, reduceMotion)
							ui.Box(c).WidthPercent(100).Height(1).Background(tok.ColorDivider).Margin(4, 0)
							renderAgentOverviewCollabSection(c, tok, ag, act, reduceMotion)
							ui.Box(c).WidthPercent(100).Height(1).Background(tok.ColorDivider).Margin(4, 0)
							renderAgentOverviewTasksSection(c, tok, ag, ck, cAct, act, reduceMotion)
							if len(artifacts) > 0 {
								ui.Box(c).WidthPercent(100).Height(1).Background(tok.ColorDivider).Margin(4, 0)
								renderAgentOverviewArtifactsSection(c, tok, ag, artifacts, cAct, act)
							}
						})
				})
		})
}

func renderAgentOverviewHeader(
	c *ui.Context,
	tok styles.Tokens,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Padding(0, 2, 2, 4).Gap(6).Children(func() {
		ui.Text(c, act.Translate("Overview")).
			FontSize(styles.TextXS).
			FontWeight(600).
			TextColor(tok.ColorTextMuted).
			Grow(1)
		kit.IconKeycap(c, tok, icons.Close, act.Translate("Toggle overview"), 22, true, false, reduceMotion, act.Agent.ToggleOverview).
			Tooltip(act.Translate("Toggle overview"))
	})
}

func renderAgentOverviewPrimaryActions(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	cAct := act.Agent.Cockpit
	ck := ag.Cockpit
	reviewOpen := uibridge.IsOverviewSectionExpanded(ag.OverviewExpanded, uibridge.OverviewSectionReview)

	// Review / Git Diff row (+add -del) — expands inline instead of popping a side drawer
	renderOverviewRow(c, tok, "n4-ov-diff", icons.GitDiff, act.Translate("Review"), ag.CurrentCwd == "", func() {
		if ck.Diff.TotalFiles > 0 {
			if ck.Diff.TotalAdditions > 0 {
				ui.Text(c, fmt.Sprintf("+%d", ck.Diff.TotalAdditions)).
					FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorSuccess).Shrink(0)
			}
			if ck.Diff.TotalDeletions > 0 {
				ui.Text(c, fmt.Sprintf("-%d", ck.Diff.TotalDeletions)).
					FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorDanger).Shrink(0)
			}
			if ck.Diff.TotalAdditions == 0 && ck.Diff.TotalDeletions == 0 {
				ui.Text(c, fmt.Sprintf("%d", ck.Diff.TotalFiles)).
					FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).Shrink(0)
			}
		}
		chev := icons.ChevronRight
		if reviewOpen {
			chev = icons.ChevronDown
		}
		ui.Icon(c, icons.SVG(chev)).Size(12, 12).TextColor(tok.ColorTextMuted).Shrink(0)
	}, func() {
		act.Agent.ToggleOverviewSection(uibridge.OverviewSectionReview)
	})
	if reviewOpen {
		renderAgentOverviewReviewInline(c, tok, ag, act, reduceMotion)
	}

	if ck.CanEscalate {
		renderOverviewRow(c, tok, "n4-ov-files", icons.Folder, act.Translate("Files"), false, nil, func() {
			cAct.EscalateSession("files")
		})
		renderOverviewRow(c, tok, "n4-ov-shell", icons.Terminal, act.Translate("Shell"), false, nil, func() {
			cAct.EscalateSession("shell")
		})
		renderOverviewRow(c, tok, "n4-ov-desktop", icons.Monitor, act.Translate("Desktop"), false, nil, func() {
			cAct.EscalateSession("desktop")
		})
	}

	if ag.PtyAlive && ag.ViewMode == 0 {
		renderOverviewRow(c, tok, "n4-bg-pty-pill", icons.Terminal, act.Translate("Terminal running"), false, func() {
			ui.Box(c).Width(7).Height(7).Radius(4).Background(tok.ColorSuccess).Shrink(0)
		}, func() {
			act.Agent.SwitchViewMode(1)
		})
	}
}

func renderAgentOverviewCollabSection(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	ck := ag.Cockpit
	expanded := uibridge.IsOverviewSectionExpanded(ag.OverviewExpanded, uibridge.OverviewSectionCollab)

	renderOverviewSectionHeader(c, tok, "n4-ov-collab-hdr", act.Translate("Collaborate"), 0, expanded, nil, func() {
		act.Agent.ToggleOverviewSection(uibridge.OverviewSectionCollab)
	})
	if !expanded {
		return
	}

	crossOpen := uibridge.IsOverviewSectionExpanded(ag.OverviewExpanded, uibridge.OverviewSectionCrossReview)
	renderOverviewRow(c, tok, "n4-ov-review", icons.Eye, act.Translate("Cross-Review"), ag.CurrentCwd == "", func() {
		if len(ck.Review.Findings) > 0 {
			renderOverviewCountPill(c, tok, len(ck.Review.Findings))
		}
		chev := icons.ChevronRight
		if crossOpen {
			chev = icons.ChevronDown
		}
		ui.Icon(c, icons.SVG(chev)).Size(12, 12).TextColor(tok.ColorTextMuted).Shrink(0)
	}, func() {
		act.Agent.ToggleOverviewSection(uibridge.OverviewSectionCrossReview)
	})
	if crossOpen {
		renderAgentOverviewCrossReviewInline(c, tok, ag, act, reduceMotion)
	}

	handoffOpen := uibridge.IsOverviewSectionExpanded(ag.OverviewExpanded, uibridge.OverviewSectionHandoff)
	renderOverviewRow(c, tok, "n4-ov-handoff", icons.ArrowLeftRight, act.Translate("Handoff"), false, func() {
		chev := icons.ChevronRight
		if handoffOpen {
			chev = icons.ChevronDown
		}
		ui.Icon(c, icons.SVG(chev)).Size(12, 12).TextColor(tok.ColorTextMuted).Shrink(0)
	}, func() {
		act.Agent.ToggleOverviewSection(uibridge.OverviewSectionHandoff)
	})
	if handoffOpen {
		renderAgentOverviewHandoffInline(c, tok, ag, act, reduceMotion)
	}
}

func renderOverviewSectionHeader(
	c *ui.Context,
	tok styles.Tokens,
	key string,
	label string,
	count int,
	expanded bool,
	extraAction func(),
	onToggle func(),
) {
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(2).Children(func() {
		hdr := ui.ButtonBase(c).
			Key(key).
			Label(label).
			Grow(1).
			MinWidth(0).
			Height(26).
			Padding(0, 6).
			Gap(6).
			Radius(styles.RadiusXS).
			AlignItems(ui.Center)
		if hdr.Hovered() {
			hdr.Background(tok.ColorCanvasBG)
		}
		hdr.Children(func() {
			ui.Text(c, label).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextMuted).SingleLine().TruncateMiddle()
			if count > 0 {
				renderOverviewCountPill(c, tok, count)
			}
			ui.Box(c).Grow(1).MinWidth(0)
			chev := icons.ChevronRight
			if expanded {
				chev = icons.ChevronDown
			}
			ui.Icon(c, icons.SVG(chev)).Size(12, 12).TextColor(tok.ColorTextMuted).Shrink(0)
		})
		if hdr.Clicked() && onToggle != nil {
			onToggle()
		}
		if extraAction != nil {
			extraAction()
		}
	})
}

func renderOverviewCountPill(c *ui.Context, tok styles.Tokens, count int) {
	ui.Row(c).Height(18).Padding(0, 6).Radius(styles.RadiusPill).Background(tok.ColorCanvasBG).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, fmt.Sprintf("%d", count)).FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary)
	})
}

func renderOverviewSeeAllToggle(
	c *ui.Context,
	tok styles.Tokens,
	key string,
	showAll bool,
	act uibridge.SessionActions,
	onToggle func(),
) {
	lbl := act.Translate("See all")
	if showAll {
		lbl = act.Translate("Show less")
	}
	btn := ui.ButtonBase(c).Key(key).Label(lbl).WidthPercent(100).Height(22).Padding(0, 6).Radius(styles.RadiusXS).AlignItems(ui.Center)
	if btn.Hovered() {
		btn.Background(tok.ColorCanvasBG)
	}
	btn.Children(func() {
		ui.Text(c, lbl).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
	})
	if btn.Clicked() && onToggle != nil {
		onToggle()
	}
}

func renderOverviewRow(
	c *ui.Context,
	tok styles.Tokens,
	key string,
	ic icons.Name,
	label string,
	disabled bool,
	trailing func(),
	onClick func(),
) {
	btn := ui.ButtonBase(c).
		Key(key).
		Label(label).
		Tooltip(label).
		WidthPercent(100).
		Height(28).
		Padding(0, 6).
		Gap(8).
		Radius(styles.RadiusXS).
		AlignItems(ui.Center).
		Disabled(disabled)
	if disabled {
		btn.Opacity(0.45)
	} else if btn.Hovered() {
		btn.Background(tok.ColorCanvasBG)
	}
	btn.Children(func() {
		ui.Icon(c, icons.SVG(ic)).Size(14, 14).TextColor(tok.ColorTextMuted).Shrink(0)
		ui.Text(c, label).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextPrimary).Grow(1).MinWidth(0).SingleLine().TruncateMiddle()
		if trailing != nil {
			trailing()
		}
	})
	if btn.Clicked() && !disabled && onClick != nil {
		onClick()
	}
}

func renderAgentOverviewArtifactsSection(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	artifacts []uibridge.AgentArtifactState,
	cAct uibridge.AgentCockpitActions,
	act uibridge.SessionActions,
) {
	expanded := uibridge.IsOverviewSectionExpanded(ag.OverviewExpanded, uibridge.OverviewSectionArtifacts)
	renderOverviewSectionHeader(c, tok, "n4-ov-arts-hdr", act.Translate("Artifacts"), len(artifacts), expanded, nil, func() {
		act.Agent.ToggleOverviewSection(uibridge.OverviewSectionArtifacts)
	})
	if !expanded {
		return
	}
	showAll := uibridge.IsOverviewSectionExpanded(ag.OverviewExpanded, uibridge.OverviewSectionArtifactsAll)
	limit := len(artifacts)
	if !showAll && limit > overviewMaxArtifacts {
		limit = overviewMaxArtifacts
	}
	for i := 0; i < limit; i++ {
		art := artifacts[i]
		name := strings.TrimSpace(art.Name)
		if name == "" {
			name = uibridge.ShortPathLabel(art.RelPath)
		}
		ic, _ := icons.ClassifyFile(name, false)
		renderOverviewRow(c, tok, "n4-ov-art-"+art.ID, ic, name, false, nil, func() {
			if art.IsImage {
				cAct.PreviewArtifact(art.ID)
			} else {
				cAct.SaveArtifactLocal(art.ID)
			}
		})
	}
	if len(artifacts) > overviewMaxArtifacts {
		renderOverviewSeeAllToggle(c, tok, "n4-ov-arts-all", showAll, act, func() {
			act.Agent.ToggleOverviewSection(uibridge.OverviewSectionArtifactsAll)
		})
	}
}

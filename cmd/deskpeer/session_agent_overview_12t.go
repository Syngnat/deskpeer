package main

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
)

const (
	legacyOverviewMaxDiffFiles = 4
	legacyOverviewMaxTasks     = 4
	legacyOverviewMaxArtifacts = 4
	legacyTimelineMaxDots      = 28
)

func (cs *controllerSession) renderLegacyAgentOverviewPanel(c *ui.Context, p palette, st uibridge.AgentSessionState) {
	ck := st.Cockpit
	artifacts := uibridge.CollectAgentArtifacts(st.Messages)

	ui.Column(c).Key("legacy-agent-overview-wrap").Width(268).HeightPercent(100).Shrink(0).Padding(10, 12, 12, 6).Children(func() {
		ui.Scroll(c).Key("legacy-agent-overview-scroll").WidthPercent(100).MaxHeightPercent(100).KeepScrollbars(false).ScrollbarStyle(p.scrollbarStyle(false)).Children(func() {
			ui.Column(c).Key("legacy-agent-overview-card").WidthPercent(100).
				Background(p.CardBG).Border(1, p.Border).Radius(12).Padding(10, 10).Gap(4).Children(func() {
				ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Padding(0, 2, 2, 4).Gap(6).Children(func() {
					tText(c, "Overview").FontSize(11.5).FontWeight(700).TextColor(p.TextMuted).Grow(1)
					legacyAgentIconOnlyButton(c, p, icons.Close, tr("Toggle overview"), false, false, 22, cs.toggleAgentOverview)
				})

				reviewOpen := uibridge.IsOverviewSectionExpanded(st.OverviewExpanded, uibridge.OverviewSectionReview)
				cs.renderLegacyOverviewRow(c, p, "legacy-ov-diff", icons.GitDiff, tr("Review"), st.CurrentCwd == "", func() {
					if ck.Diff.TotalFiles > 0 {
						if ck.Diff.TotalAdditions > 0 {
							ui.Text(c, fmt.Sprintf("+%d", ck.Diff.TotalAdditions)).FontSize(11).FontWeight(650).TextColor(p.Success).Shrink(0)
						}
						if ck.Diff.TotalDeletions > 0 {
							ui.Text(c, fmt.Sprintf("-%d", ck.Diff.TotalDeletions)).FontSize(11).FontWeight(650).TextColor(p.Danger).Shrink(0)
						}
						if ck.Diff.TotalAdditions == 0 && ck.Diff.TotalDeletions == 0 {
							ui.Text(c, fmt.Sprintf("%d", ck.Diff.TotalFiles)).FontSize(11).TextColor(p.TextMuted).Shrink(0)
						}
					}
					chev := icons.ChevronRight
					if reviewOpen {
						chev = icons.ChevronDown
					}
					ui.Icon(c, icons.SVG(chev)).Size(12, 12).TextColor(p.TextMuted).Shrink(0)
				}, func() {
					cs.toggleAgentOverviewSection(uibridge.OverviewSectionReview)
				})
				if reviewOpen {
					cs.renderLegacyOverviewReviewInline(c, p, st)
				}

				if ck.CanEscalate {
					cs.renderLegacyOverviewRow(c, p, "legacy-ov-files", icons.Folder, tr("Files"), false, nil, func() {
						cs.escalateAgentSession("files")
					})
					cs.renderLegacyOverviewRow(c, p, "legacy-ov-shell", icons.Terminal, tr("Shell"), false, nil, func() {
						cs.escalateAgentSession("shell")
					})
					cs.renderLegacyOverviewRow(c, p, "legacy-ov-desktop", icons.Monitor, tr("Desktop"), false, nil, func() {
						cs.escalateAgentSession("desktop")
					})
				}

				if st.PtyAlive && st.ViewMode == 0 {
					cs.renderLegacyOverviewRow(c, p, "legacy-ov-pty", icons.Terminal, tr("Terminal running"), false, func() {
						ui.Box(c).Width(7).Height(7).Radius(4).Background(p.Success).Shrink(0)
					}, func() {
						cs.switchAgentViewMode(1)
					})
				}

				cs.renderLegacyOverviewCrewSection(c, p, st)

				ui.Box(c).WidthPercent(100).Height(1).Background(p.Border).Margin(4, 0)
				cs.renderLegacyOverviewCollabSection(c, p, st)

				ui.Box(c).WidthPercent(100).Height(1).Background(p.Border).Margin(4, 0)
				cs.renderLegacyOverviewTasksSection(c, p, st)

				if len(artifacts) > 0 {
					ui.Box(c).WidthPercent(100).Height(1).Background(p.Border).Margin(4, 0)
					cs.renderLegacyOverviewArtifactsSection(c, p, st, artifacts)
				}
			})
		})
	})
}

func (cs *controllerSession) renderLegacyOverviewCollabSection(c *ui.Context, p palette, st uibridge.AgentSessionState) {
	ck := st.Cockpit
	expanded := uibridge.IsOverviewSectionExpanded(st.OverviewExpanded, uibridge.OverviewSectionCollab)
	cs.renderLegacyOverviewSectionHeader(c, p, "legacy-ov-collab-hdr", tr("Collaborate"), 0, expanded, nil, func() {
		cs.toggleAgentOverviewSection(uibridge.OverviewSectionCollab)
	})
	if !expanded {
		return
	}

	crossOpen := uibridge.IsOverviewSectionExpanded(st.OverviewExpanded, uibridge.OverviewSectionCrossReview)
	cs.renderLegacyOverviewRow(c, p, "legacy-ov-review", icons.Eye, tr("Cross-Review"), st.CurrentCwd == "", func() {
		if len(ck.Review.Findings) > 0 {
			renderLegacyOverviewCountPill(c, p, len(ck.Review.Findings))
		}
		chev := icons.ChevronRight
		if crossOpen {
			chev = icons.ChevronDown
		}
		ui.Icon(c, icons.SVG(chev)).Size(12, 12).TextColor(p.TextMuted).Shrink(0)
	}, func() {
		cs.toggleAgentOverviewSection(uibridge.OverviewSectionCrossReview)
	})
	if crossOpen {
		cs.renderLegacyOverviewCrossReviewInline(c, p, st)
	}

	handoffOpen := uibridge.IsOverviewSectionExpanded(st.OverviewExpanded, uibridge.OverviewSectionHandoff)
	cs.renderLegacyOverviewRow(c, p, "legacy-ov-handoff", icons.ArrowLeftRight, tr("Handoff"), false, func() {
		chev := icons.ChevronRight
		if handoffOpen {
			chev = icons.ChevronDown
		}
		ui.Icon(c, icons.SVG(chev)).Size(12, 12).TextColor(p.TextMuted).Shrink(0)
	}, func() {
		cs.toggleAgentOverviewSection(uibridge.OverviewSectionHandoff)
	})
	if handoffOpen {
		cs.renderLegacyOverviewHandoffInline(c, p, st)
	}
}

func (cs *controllerSession) renderLegacyOverviewSectionHeader(
	c *ui.Context,
	p palette,
	key string,
	label string,
	count int,
	expanded bool,
	extraAction func(),
	onToggle func(),
) {
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(2).Children(func() {
		hdr := ui.ButtonBase(c).Key(key).Label(label).
			Grow(1).MinWidth(0).Height(26).Padding(0, 6).Gap(6).Radius(6).AlignItems(ui.Center)
		if hdr.Hovered() {
			hdr.Background(p.SurfaceHover)
		}
		hdr.Children(func() {
			ui.Text(c, label).FontSize(11.5).FontWeight(700).TextColor(p.TextMuted).SingleLine().TruncateMiddle()
			if count > 0 {
				renderLegacyOverviewCountPill(c, p, count)
			}
			ui.Box(c).Grow(1).MinWidth(0)
			chev := icons.ChevronRight
			if expanded {
				chev = icons.ChevronDown
			}
			ui.Icon(c, icons.SVG(chev)).Size(12, 12).TextColor(p.TextMuted).Shrink(0)
		})
		if hdr.Clicked() && onToggle != nil {
			onToggle()
		}
		if extraAction != nil {
			extraAction()
		}
	})
}

func renderLegacyOverviewCountPill(c *ui.Context, p palette, count int) {
	ui.Row(c).Height(18).Padding(0, 6).Radius(999).Background(p.SurfaceSubtle).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, fmt.Sprintf("%d", count)).FontSize(11).TextColor(p.TextMuted)
	})
}

func renderLegacyOverviewSeeAllToggle(c *ui.Context, p palette, key string, showAll bool, onToggle func()) {
	lbl := tr("See all")
	if showAll {
		lbl = tr("Show less")
	}
	btn := ui.ButtonBase(c).Key(key).Label(lbl).WidthPercent(100).Height(22).Padding(0, 6).Radius(6).AlignItems(ui.Center)
	if btn.Hovered() {
		btn.Background(p.SurfaceHover)
	}
	btn.Children(func() {
		ui.Text(c, lbl).FontSize(11.5).TextColor(p.TextMuted)
	})
	if btn.Clicked() && onToggle != nil {
		onToggle()
	}
}

func (cs *controllerSession) renderLegacyOverviewRow(
	c *ui.Context,
	p palette,
	key string,
	ic icons.Name,
	label string,
	disabled bool,
	trailing func(),
	onClick func(),
) {
	btn := ui.ButtonBase(c).Key(key).Label(label).Tooltip(label).
		WidthPercent(100).Height(28).Padding(0, 6).Gap(8).Radius(6).AlignItems(ui.Center).Disabled(disabled)
	if disabled {
		btn.Opacity(0.45)
	} else if btn.Hovered() {
		btn.Background(p.SurfaceHover)
	}
	btn.Children(func() {
		ui.Icon(c, icons.SVG(ic)).Size(14, 14).TextColor(p.TextMuted).Shrink(0)
		ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(p.Text).Grow(1).MinWidth(0).SingleLine().TruncateMiddle()
		if trailing != nil {
			trailing()
		}
	})
	if btn.Clicked() && !disabled && onClick != nil {
		onClick()
	}
}

func (cs *controllerSession) renderLegacyAgentTimelineRail(c *ui.Context, p palette, st uibridge.AgentSessionState) {
	turns := uibridge.ExtractAgentTimelineTurns(st.Messages)
	if len(turns) == 0 {
		return
	}
	visible := turns
	if len(visible) > legacyTimelineMaxDots {
		visible = visible[len(visible)-legacyTimelineMaxDots:]
	}
	activeID := st.ActiveTimelineMsgID
	if activeID == "" {
		activeID = visible[len(visible)-1].MsgID
	}

	var hoveredTurn *uibridge.AgentTimelineTurn
	ui.Box(c).Key("legacy-agent-timeline-rail").Width(22).HeightPercent(100).Shrink(0).Children(func() {
		ui.Column(c).Fill().Justify(ui.Center).AlignItems(ui.Center).Gap(2).Children(func() {
			for i := range visible {
				turn := visible[i]
				isActive := turn.MsgID == activeID
				dotBtn := ui.ButtonBase(c).
					Key("legacy-tl-dot-" + turn.MsgID).
					Label(trf("%d of %d", turn.Index, turn.Total)).
					Tooltip(turn.Snippet).
					Width(18).Height(12).Center()
				hovered := dotBtn.Hovered()
				if hovered {
					tCopy := turn
					hoveredTurn = &tCopy
				}
				dotSize := float32(4)
				dotColor := p.BorderStrong
				if isActive || hovered {
					dotSize = 6
					dotColor = p.Text
				}
				if hovered {
					dotColor = p.Accent
				}
				dotBtn.Children(func() {
					ui.Box(c).Width(dotSize).Height(dotSize).Radius(dotSize / 2).Background(dotColor)
				})
				if dotBtn.Clicked() {
					cs.scrollToAgentMessage(turn.MsgID)
				}
			}
		})
		if hoveredTurn != nil {
			ui.Column(c).Key("legacy-tl-preview").Absolute().Left(22).Bottom(24).Width(236).
				Padding(10, 12).Gap(6).Radius(10).Background(p.CardBG).Border(1, p.Border).Children(func() {
				ui.Text(c, hoveredTurn.Snippet).FontSize(12).FontWeight(600).LineHeight(1.4).TextColor(p.Text)
				ui.Text(c, trf("%d of %d", hoveredTurn.Index, hoveredTurn.Total)).FontSize(11).TextColor(p.TextMuted)
			})
		}
	})
}

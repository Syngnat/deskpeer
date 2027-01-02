package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
)

func (cs *controllerSession) renderLegacyOverviewReviewInline(c *ui.Context, p palette, st uibridge.AgentSessionState) {
	diff := st.Cockpit.Diff
	ui.Column(c).Key("legacy-ov-diff-inline").WidthPercent(100).Padding(5, 6, 6, 8).Gap(4).
		Background(p.SurfaceSubtle).Radius(8).Children(func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(4).Children(func() {
			if diff.Branch != "" {
				pillBadge(c, p, diff.Branch, badgeNeutral)
			}
			ui.Box(c).Grow(1).MinWidth(0)
			if cpID := legacyLatestCheckpointID(st.Messages); cpID != "" && diff.TotalFiles > 0 {
				undoArmed := uibridge.ConfirmKeyUndoCheckpoint(cpID) == st.Cockpit.ArmedConfirmKey
				undoLbl := tr("Undo Turn")
				undoVar := agentBtnSubtle
				if undoArmed {
					undoLbl = tr("Click again to confirm")
					undoVar = agentBtnDanger
				}
				legacyAgentIconButton(c, p, icons.RotateCcw, undoLbl, undoVar, false, 20, func() {
					cs.confirmOrRollbackAgentCheckpoint(cpID)
				})
			}
			legacyAgentIconOnlyButton(c, p, icons.Refresh, tr("Refresh"), false, false, 20, cs.requestAgentDiff)
		})
		if diff.ErrorText != "" {
			ui.Text(c, diff.ErrorText).FontSize(11.5).TextColor(p.Danger)
			return
		}
		if diff.Loading && len(diff.Files) == 0 {
			tText(c, "Loading diff…").FontSize(11.5).TextColor(p.TextMuted)
			return
		}
		if len(diff.Files) == 0 {
			tText(c, "Working tree is clean.").FontSize(11.5).TextColor(p.TextMuted)
			return
		}
		showAll := uibridge.IsOverviewSectionExpanded(st.OverviewExpanded, uibridge.OverviewSectionReviewAll)
		limit := len(diff.Files)
		if !showAll && limit > legacyOverviewMaxDiffFiles {
			limit = legacyOverviewMaxDiffFiles
		}
		for i := 0; i < limit; i++ {
			file := diff.Files[i]
			fileKey := "review_file:" + file.Path
			fileOpen := uibridge.IsOverviewSectionExpanded(st.OverviewExpanded, fileKey)
			cs.renderLegacyOverviewDiffFileItem(c, p, file, fileOpen, st.Cockpit.ArmedConfirmKey, func() {
				cs.toggleAgentOverviewSection(fileKey)
			})
		}
		if len(diff.Files) > legacyOverviewMaxDiffFiles {
			renderLegacyOverviewSeeAllToggle(c, p, "legacy-ov-diff-all", showAll, func() {
				cs.toggleAgentOverviewSection(uibridge.OverviewSectionReviewAll)
			})
		}
	})
}

func (cs *controllerSession) renderLegacyOverviewDiffFileItem(
	c *ui.Context,
	p palette,
	file uibridge.AgentDiffFileState,
	expanded bool,
	armedConfirmKey string,
	onToggle func(),
) {
	row := ui.ButtonBase(c).Key("legacy-ov-df-"+file.Path).Label(file.Path).Tooltip(file.Path).
		WidthPercent(100).Height(24).Padding(0, 4).Gap(5).Radius(5).AlignItems(ui.Center)
	if row.Hovered() {
		row.Background(p.CardBG)
	}
	row.Children(func() {
		chev := icons.ChevronRight
		if expanded {
			chev = icons.ChevronDown
		}
		ui.Icon(c, icons.SVG(chev)).Size(10, 10).TextColor(p.TextMuted).Shrink(0)
		ui.Text(c, file.Path).Font("monospace").FontSize(11).TextColor(p.Text).Grow(1).MinWidth(0).SingleLine().TruncateMiddle()
		if file.Additions > 0 {
			ui.Text(c, fmt.Sprintf("+%d", file.Additions)).Font("monospace").FontSize(11).TextColor(p.Success).Shrink(0)
		}
		if file.Deletions > 0 {
			ui.Text(c, fmt.Sprintf("-%d", file.Deletions)).Font("monospace").FontSize(11).TextColor(p.Danger).Shrink(0)
		}
	})
	if row.Clicked() {
		onToggle()
	}
	if !expanded {
		return
	}
	ui.Column(c).WidthPercent(100).Padding(4, 4, 4, 12).Gap(4).Children(func() {
		ui.Row(c).WidthPercent(100).Gap(4).Children(func() {
			legacyAgentIconButton(c, p, icons.Eye, tr("Preview"), agentBtnSubtle, false, 20, func() {
				cs.openAgentFilePreview(file.Path, 1)
			})
			revArmed := uibridge.ConfirmKeyRevertFile(file.Path) == armedConfirmKey
			revLbl := tr("Revert")
			revVar := agentBtnSubtle
			if revArmed {
				revLbl = tr("Click again to confirm")
				revVar = agentBtnDanger
			}
			legacyAgentIconButton(c, p, icons.RotateCcw, revLbl, revVar, false, 20, func() {
				cs.confirmOrRevertAgentDiffFile(file.Path)
			})
		})
		if file.Binary {
			tText(c, "Binary file changed").FontSize(11).TextColor(p.TextMuted)
			return
		}
		shown := 0
		for _, h := range file.Hunks {
			for _, line := range h.Lines {
				if shown >= 10 {
					ui.Text(c, "…").Font("monospace").FontSize(10.5).TextColor(p.TextMuted)
					return
				}
				fg := p.TextMuted
				if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") {
					fg = p.Success
				} else if strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---") {
					fg = p.Danger
				}
				ui.Text(c, line).Font("monospace").FontSize(10.5).TextColor(fg).SingleLine().TruncateMiddle()
				shown++
			}
		}
	})
}

func (cs *controllerSession) renderLegacyOverviewCrossReviewInline(c *ui.Context, p palette, st uibridge.AgentSessionState) {
	rev := st.Cockpit.Review
	ui.Column(c).Key("legacy-ov-cr-inline").WidthPercent(100).Padding(6, 6, 6, 8).Gap(5).
		Background(p.SurfaceSubtle).Radius(8).Children(func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(4).Children(func() {
			lbl := nonEmptyString(rev.ReviewerAgentName, tr("Cross-Review"))
			ui.Text(c, lbl).FontSize(11.5).FontWeight(650).TextColor(p.TextMuted).Grow(1).MinWidth(0).SingleLine()
			legacyAgentIconOnlyButton(c, p, icons.Refresh, tr("Refresh"), false, false, 20, func() {
				cs.runAgentCrossReviewInline("")
			})
		})
		if rev.Loading {
			tText(c, "Reviewing changes…").FontSize(11.5).TextColor(p.TextMuted)
			return
		}
		if rev.ErrorText != "" {
			ui.Text(c, rev.ErrorText).FontSize(11.5).TextColor(p.Danger)
			return
		}
		if rev.Summary != "" {
			ui.Text(c, rev.Summary).FontSize(11.5).TextColor(p.Text).LineHeight(1.35)
		}
		if len(rev.Findings) == 0 && rev.Summary == "" {
			tText(c, "No findings yet.").FontSize(11.5).TextColor(p.TextMuted)
			return
		}
		selectedCount := 0
		for _, f := range rev.Findings {
			finding := f
			if finding.Selected {
				selectedCount++
			}
			row := ui.ButtonBase(c).Key("legacy-ov-crf-"+finding.ID).Label(finding.Title).WidthPercent(100).Padding(3, 4).Gap(5).Radius(5).AlignItems(ui.Center)
			if row.Hovered() {
				row.Background(p.CardBG)
			}
			row.Children(func() {
				dot := p.Warning
				if strings.EqualFold(finding.Severity, "high") || strings.EqualFold(finding.Severity, "critical") {
					dot = p.Danger
				}
				ui.Box(c).Width(6).Height(6).Radius(3).Background(dot).Shrink(0)
				ui.Text(c, finding.Title).FontSize(11.5).TextColor(p.Text).Grow(1).MinWidth(0).SingleLine().TruncateMiddle()
			})
			if row.Clicked() {
				cs.toggleReviewFinding(finding.ID)
			}
		}
		if selectedCount > 0 {
			legacyAgentIconButton(c, p, icons.Check, tr("Fix selected"), agentBtnSolidAccent, false, 22, cs.fixSelectedReviewFindings).WidthPercent(100)
		}
	})
}

func (cs *controllerSession) renderLegacyOverviewHandoffInline(c *ui.Context, p palette, st uibridge.AgentSessionState) {
	note := st.Cockpit.HandoffNote
	ui.Column(c).Key("legacy-ov-handoff-inline").WidthPercent(100).Padding(6, 6, 6, 8).Gap(6).
		Background(p.SurfaceSubtle).Radius(8).Children(func() {
		ui.Box(c).Key("legacy-ov-handoff-note").WidthPercent(100).Children(func() {
			textInputField(c, p, &note, textInputOptions{
				Placeholder: "Handoff note (optional)…",
				Height:      26,
				OnChange:    func() { cs.setAgentHandoffNote(note) },
			}).WidthPercent(100)
		})
		ui.Row(c).WidthPercent(100).Gap(4).Wrap().Children(func() {
			count := 0
			for _, opt := range st.Agents {
				if !opt.Selectable() || opt.ID == st.SelectedAgentID {
					continue
				}
				target := opt
				count++
				c.Key("legacy-ov-ho-" + target.ID)
				legacyAgentIconButton(c, p, icons.ArrowLeftRight, target.Name, agentBtnSubtle, false, 22, func() {
					cs.handoffToAgent(target.ID, note)
					cs.toggleAgentOverviewSection(uibridge.OverviewSectionHandoff)
				})
			}
			if count == 0 {
				tText(c, "No other available agent.").FontSize(11.5).TextColor(p.TextMuted)
			}
		})
	})
}

func (cs *controllerSession) renderLegacyOverviewTasksSection(c *ui.Context, p palette, st uibridge.AgentSessionState) {
	ck := st.Cockpit
	expanded := uibridge.IsOverviewSectionExpanded(st.OverviewExpanded, uibridge.OverviewSectionTasks)
	cs.renderLegacyOverviewSectionHeader(c, p, "legacy-ov-tasks-hdr", tr("Background Tasks"), len(ck.Tasks), expanded, func() {
		legacyAgentIconOnlyButton(c, p, icons.Refresh, tr("Refresh"), false, false, 20, cs.refreshAgentTasks)
	}, func() {
		cs.toggleAgentOverviewSection(uibridge.OverviewSectionTasks)
	})
	if !expanded {
		return
	}
	if ck.TasksLoading && len(ck.Tasks) == 0 {
		tText(c, "Loading tasks…").FontSize(11.5).TextColor(p.TextMuted).Padding(2, 6)
		return
	}
	if len(ck.Tasks) == 0 {
		tText(c, "No background tasks on host yet.").FontSize(11.5).TextColor(p.TextMuted).Padding(2, 6)
		return
	}
	showAll := uibridge.IsOverviewSectionExpanded(st.OverviewExpanded, uibridge.OverviewSectionTasksAll)
	limit := len(ck.Tasks)
	if !showAll && limit > legacyOverviewMaxTasks {
		limit = legacyOverviewMaxTasks
	}
	for i := 0; i < limit; i++ {
		task := ck.Tasks[i]
		taskKey := "task:" + task.TaskID
		taskOpen := uibridge.IsOverviewSectionExpanded(st.OverviewExpanded, taskKey)
		cs.renderLegacyOverviewTaskRow(c, p, task, ck.ActiveTaskID, taskOpen, func() {
			cs.toggleAgentOverviewSection(taskKey)
		})
	}
	if len(ck.Tasks) > legacyOverviewMaxTasks {
		renderLegacyOverviewSeeAllToggle(c, p, "legacy-ov-tasks-all", showAll, func() {
			cs.toggleAgentOverviewSection(uibridge.OverviewSectionTasksAll)
		})
	}
}

func (cs *controllerSession) renderLegacyOverviewTaskRow(
	c *ui.Context,
	p palette,
	task uibridge.AgentTaskState,
	activeTaskID string,
	expanded bool,
	onToggle func(),
) {
	title := nonEmptyString(strings.TrimSpace(task.Title), task.TaskID)
	dotColor := p.TextMuted
	switch strings.ToLower(task.Status) {
	case "running", "pending":
		dotColor = p.Accent
	case "awaiting_approval", "awaiting_input":
		dotColor = p.Warning
	case "done", "completed", "succeeded":
		dotColor = p.Success
	case "error", "failed":
		dotColor = p.Danger
	}
	row := ui.ButtonBase(c).Key("legacy-ov-task-"+task.TaskID).Label(title).Tooltip(title).
		WidthPercent(100).Height(24).Padding(0, 6).Gap(7).Radius(6).AlignItems(ui.Center)
	if row.Hovered() {
		row.Background(p.SurfaceHover)
	}
	row.Children(func() {
		ui.Box(c).Width(6).Height(6).Radius(3).Background(dotColor).Shrink(0)
		ui.Text(c, title).FontSize(11.5).TextColor(p.Text).Grow(1).MinWidth(0).SingleLine().TruncateMiddle()
		chev := icons.ChevronRight
		if expanded {
			chev = icons.ChevronDown
		}
		ui.Icon(c, icons.SVG(chev)).Size(10, 10).TextColor(p.TextMuted).Shrink(0)
	})
	if row.Clicked() {
		onToggle()
	}
	if !expanded {
		return
	}
	isActive := activeTaskID != "" && activeTaskID == task.TaskID
	statusLbl, _ := uibridge.FormatTaskStatusLabel(task.Status, task.ChangedFiles, tr)
	ui.Column(c).WidthPercent(100).Padding(5, 6, 6, 12).Gap(4).Background(p.SurfaceSubtle).Radius(8).Children(func() {
		meta := statusLbl
		if task.UpdatedLabel != "" {
			meta += " · " + task.UpdatedLabel
		}
		ui.Text(c, meta).FontSize(11).TextColor(p.TextMuted).SingleLine().TruncateMiddle()
		if strings.TrimSpace(task.ErrorText) != "" {
			ui.Text(c, task.ErrorText).FontSize(11).TextColor(p.Danger)
		}
		ui.Row(c).WidthPercent(100).Gap(4).Children(func() {
			if isActive {
				pillBadge(c, p, tr("Attached"), badgeSuccess)
			} else {
				legacyAgentIconButton(c, p, 0, tr("Open"), agentBtnSolidAccent, false, 20, func() {
					cs.subscribeAgentTask(task.TaskID)
				})
			}
			if task.Status == "running" || task.Status == "awaiting_approval" || task.Status == "awaiting_input" {
				legacyAgentIconButton(c, p, 0, tr("Cancel"), agentBtnSubtle, false, 20, func() {
					cs.cancelAgentTask(task.TaskID)
				})
			} else {
				legacyAgentIconButton(c, p, 0, tr("Remove"), agentBtnSubtle, false, 20, func() {
					cs.deleteAgentTask(task.TaskID)
				})
			}
		})
	})
}

func (cs *controllerSession) renderLegacyOverviewArtifactsSection(
	c *ui.Context,
	p palette,
	st uibridge.AgentSessionState,
	artifacts []uibridge.AgentArtifactState,
) {
	expanded := uibridge.IsOverviewSectionExpanded(st.OverviewExpanded, uibridge.OverviewSectionArtifacts)
	cs.renderLegacyOverviewSectionHeader(c, p, "legacy-ov-arts-hdr", tr("Artifacts"), len(artifacts), expanded, nil, func() {
		cs.toggleAgentOverviewSection(uibridge.OverviewSectionArtifacts)
	})
	if !expanded {
		return
	}
	showAll := uibridge.IsOverviewSectionExpanded(st.OverviewExpanded, uibridge.OverviewSectionArtifactsAll)
	limit := len(artifacts)
	if !showAll && limit > legacyOverviewMaxArtifacts {
		limit = legacyOverviewMaxArtifacts
	}
	for i := 0; i < limit; i++ {
		art := artifacts[i]
		name := nonEmptyString(strings.TrimSpace(art.Name), uibridge.ShortPathLabel(art.RelPath))
		ic, _ := icons.ClassifyFile(name, false)
		cs.renderLegacyOverviewRow(c, p, "legacy-ov-art-"+art.ID, ic, name, false, nil, func() {
			if art.IsImage {
				cs.openArtifactPreview(art.ID)
			} else {
				cs.saveArtifactLocal(art.ID)
			}
		})
	}
	if len(artifacts) > legacyOverviewMaxArtifacts {
		renderLegacyOverviewSeeAllToggle(c, p, "legacy-ov-arts-all", showAll, func() {
			cs.toggleAgentOverviewSection(uibridge.OverviewSectionArtifactsAll)
		})
	}
}

func legacyLatestCheckpointID(msgs []uibridge.AgentChatMessageState) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if strings.TrimSpace(msgs[i].CheckpointID) != "" {
			return strings.TrimSpace(msgs[i].CheckpointID)
		}
	}
	return ""
}

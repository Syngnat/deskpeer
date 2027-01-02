package session

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderAgentOverviewCrossReviewInline(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	rev := ag.Cockpit.Review
	cAct := act.Agent.Cockpit
	ui.Column(c).Key("n4-ov-cr-inline").WidthPercent(100).Padding(6, 6, 6, 8).Gap(5).
		Background(tok.ColorCanvasBG).Radius(styles.RadiusSM).Children(func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(4).Children(func() {
			lbl := rev.ReviewerAgentName
			if lbl == "" {
				lbl = act.Translate("Cross-Review")
			}
			ui.Text(c, lbl).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextSecondary).Grow(1).MinWidth(0).SingleLine()
			kit.IconKeycap(c, tok, icons.Refresh, act.Translate("Refresh"), 20, true, false, reduceMotion, func() {
				cAct.RunCrossReviewInline("")
			})
		})
		if rev.Loading {
			ui.Text(c, act.Translate("Reviewing changes…")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
			return
		}
		if rev.ErrorText != "" {
			ui.Text(c, rev.ErrorText).FontSize(styles.TextXS).TextColor(tok.ColorDanger)
			return
		}
		if rev.Summary != "" {
			ui.Text(c, rev.Summary).FontSize(styles.TextXS).TextColor(tok.ColorTextPrimary).LineHeight(1.35)
		}
		if len(rev.Findings) == 0 && rev.Summary == "" {
			ui.Text(c, act.Translate("No findings yet.")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
			return
		}
		selectedCount := 0
		for _, f := range rev.Findings {
			finding := f
			if finding.Selected {
				selectedCount++
			}
			row := ui.ButtonBase(c).Key("n4-ov-crf-"+finding.ID).Label(finding.Title).WidthPercent(100).Padding(3, 4).Gap(4).Radius(styles.RadiusXS).AlignItems(ui.Center)
			if row.Hovered() {
				row.Background(tok.SurfaceRaisedCard.From)
			}
			row.Children(func() {
				dot := tok.ColorWarning
				if strings.EqualFold(finding.Severity, "high") || strings.EqualFold(finding.Severity, "critical") {
					dot = tok.ColorDanger
				}
				ui.Box(c).Width(6).Height(6).Radius(3).Background(dot).Shrink(0)
				ui.Text(c, finding.Title).FontSize(styles.TextXS).TextColor(tok.ColorTextPrimary).Grow(1).MinWidth(0).SingleLine().TruncateMiddle()
			})
			if row.Clicked() {
				cAct.ToggleReviewFinding(finding.ID)
			}
		}
		if selectedCount > 0 {
			kit.PrimaryButton(c, tok, act.Translate("Fix selected"), kit.ButtonOpts{Height: 22, FullWidth: true, ReduceMotion: reduceMotion}, cAct.FixSelectedFindings)
		}
	})
}

func renderAgentOverviewHandoffInline(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	cAct := act.Agent.Cockpit
	note := ag.Cockpit.HandoffNote
	ui.Column(c).Key("n4-ov-handoff-inline").WidthPercent(100).Padding(6, 6, 6, 8).Gap(6).
		Background(tok.ColorCanvasBG).Radius(styles.RadiusSM).Children(func() {
		ui.Box(c).Key("n4-ov-handoff-note").WidthPercent(100).Children(func() {
			kit.TextField(c, tok, note, kit.TextFieldOpts{
				Placeholder: act.Translate("Handoff note (optional)…"),
				Height:      26,
				OnChange:    cAct.ChangeHandoffNote,
			}).WidthPercent(100)
		})
		ui.Row(c).WidthPercent(100).Gap(4).Wrap().Children(func() {
			count := 0
			for _, opt := range ag.Agents {
				if !opt.Selectable() || opt.ID == ag.SelectedAgentID {
					continue
				}
				target := opt
				count++
				kit.KeycapButton(c, tok, target.Name, kit.ButtonOpts{
					Key:          "n4-ov-ho-" + target.ID,
					Height:       22,
					ReduceMotion: reduceMotion,
				}, func() {
					cAct.SubmitHandoff(target.ID, note)
					act.Agent.ToggleOverviewSection(uibridge.OverviewSectionHandoff)
				})
			}
			if count == 0 {
				ui.Text(c, act.Translate("No other available agent.")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
			}
		})
	})
}

func renderAgentOverviewTasksSection(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	ck uibridge.AgentCockpitState,
	cAct uibridge.AgentCockpitActions,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	expanded := uibridge.IsOverviewSectionExpanded(ag.OverviewExpanded, uibridge.OverviewSectionTasks)
	renderOverviewSectionHeader(c, tok, "n4-ov-tasks-hdr", act.Translate("Background Tasks"), len(ck.Tasks), expanded, func() {
		kit.IconKeycap(c, tok, icons.Refresh, act.Translate("Refresh"), 20, true, false, reduceMotion, cAct.RefreshTasks)
	}, func() {
		act.Agent.ToggleOverviewSection(uibridge.OverviewSectionTasks)
	})
	if !expanded {
		return
	}
	if ck.TasksLoading && len(ck.Tasks) == 0 {
		ui.Text(c, act.Translate("Loading tasks…")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).Padding(2, 6)
		return
	}
	if len(ck.Tasks) == 0 {
		ui.Text(c, act.Translate("No background tasks on host yet.")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).Padding(2, 6)
		return
	}
	showAll := uibridge.IsOverviewSectionExpanded(ag.OverviewExpanded, uibridge.OverviewSectionTasksAll)
	limit := len(ck.Tasks)
	if !showAll && limit > overviewMaxTasks {
		limit = overviewMaxTasks
	}
	for i := 0; i < limit; i++ {
		task := ck.Tasks[i]
		taskKey := "task:" + task.TaskID
		taskOpen := uibridge.IsOverviewSectionExpanded(ag.OverviewExpanded, taskKey)
		renderAgentOverviewTaskRow(c, tok, task, ck.ActiveTaskID, taskOpen, cAct, act, reduceMotion, func() {
			act.Agent.ToggleOverviewSection(taskKey)
		})
	}
	if len(ck.Tasks) > overviewMaxTasks {
		renderOverviewSeeAllToggle(c, tok, "n4-ov-tasks-all", showAll, act, func() {
			act.Agent.ToggleOverviewSection(uibridge.OverviewSectionTasksAll)
		})
	}
}

func renderAgentOverviewTaskRow(
	c *ui.Context,
	tok styles.Tokens,
	task uibridge.AgentTaskState,
	activeTaskID string,
	expanded bool,
	cAct uibridge.AgentCockpitActions,
	act uibridge.SessionActions,
	reduceMotion bool,
	onToggle func(),
) {
	title := strings.TrimSpace(task.Title)
	if title == "" {
		title = task.TaskID
	}
	dotColor := tok.ColorTextMuted
	switch strings.ToLower(task.Status) {
	case "running", "pending":
		dotColor = tok.ColorFocusRingSolid
	case "awaiting_approval", "awaiting_input":
		dotColor = tok.ColorWarning
	case "done", "completed", "succeeded":
		dotColor = tok.ColorSuccess
	case "error", "failed":
		dotColor = tok.ColorDanger
	}
	row := ui.ButtonBase(c).Key("n4-ov-task-"+task.TaskID).Label(title).Tooltip(title).
		WidthPercent(100).Height(24).Padding(0, 6).Gap(7).Radius(styles.RadiusXS).AlignItems(ui.Center)
	if row.Hovered() {
		row.Background(tok.ColorCanvasBG)
	}
	row.Children(func() {
		ui.Box(c).Width(6).Height(6).Radius(3).Background(dotColor).Shrink(0)
		ui.Text(c, title).FontSize(styles.TextXS).TextColor(tok.ColorTextPrimary).Grow(1).MinWidth(0).SingleLine().TruncateMiddle()
		chev := icons.ChevronRight
		if expanded {
			chev = icons.ChevronDown
		}
		ui.Icon(c, icons.SVG(chev)).Size(10, 10).TextColor(tok.ColorTextMuted).Shrink(0)
	})
	if row.Clicked() {
		onToggle()
	}
	if !expanded {
		return
	}
	isActive := activeTaskID != "" && activeTaskID == task.TaskID
	statusLbl, _ := uibridge.FormatTaskStatusLabel(task.Status, task.ChangedFiles, act.Translate)
	ui.Column(c).WidthPercent(100).Padding(5, 6, 6, 12).Gap(4).Background(tok.ColorCanvasBG).Radius(styles.RadiusSM).Children(func() {
		meta := statusLbl
		if task.UpdatedLabel != "" {
			meta += " · " + task.UpdatedLabel
		}
		ui.Text(c, meta).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine().TruncateMiddle()
		if strings.TrimSpace(task.ErrorText) != "" {
			ui.Text(c, task.ErrorText).FontSize(styles.TextXS).TextColor(tok.ColorDanger)
		}
		ui.Row(c).WidthPercent(100).Gap(4).Children(func() {
			if isActive {
				kit.StatusPill(c, tok, act.Translate("Attached"), styles.ToneSuccess, true)
			} else {
				kit.PrimaryButton(c, tok, act.Translate("Open"), kit.ButtonOpts{Height: 20, ReduceMotion: reduceMotion}, func() {
					cAct.SubscribeTask(task.TaskID)
				})
			}
			if task.Status == "running" || task.Status == "awaiting_approval" || task.Status == "awaiting_input" {
				kit.DangerButton(c, tok, act.Translate("Cancel"), false, kit.ButtonOpts{Height: 20, ReduceMotion: reduceMotion}, func() {
					cAct.CancelTask(task.TaskID)
				})
			} else {
				kit.KeycapButton(c, tok, act.Translate("Remove"), kit.ButtonOpts{Height: 20, ReduceMotion: reduceMotion}, func() {
					cAct.DeleteTask(task.TaskID)
				})
			}
		})
	})
}

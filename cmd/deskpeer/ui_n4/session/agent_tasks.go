package session

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderAgentTasksDrawer(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	ck := ag.Cockpit
	cAct := act.Agent.Cockpit
	kit.SideDrawerOverlay(c, tok, act.Translate("Background Tasks"), 430, cAct.ToggleTasksDrawer, func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Icon(c, icons.SVG(icons.ListChecks)).Size(16, 16).TextColor(tok.ColorTextPrimary)
			ui.Text(c, act.Translate("Background Tasks")).FontSize(styles.TextMD).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1)
			kit.IconKeycap(c, tok, icons.Refresh, act.Translate("Refresh"), 28, true, false, reduceMotion, cAct.RefreshTasks)
			kit.IconKeycap(c, tok, icons.Close, act.Translate("Close"), 28, true, false, reduceMotion, cAct.ToggleTasksDrawer)
		})

		if ck.TasksLoading {
			kit.Banner(c, tok, icons.Info, act.Translate("Loading tasks…"), "", styles.ToneNeutral, nil)
		}

		ui.Scroll(c).WidthPercent(100).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).WidthPercent(100).Gap(8).Children(func() {
				if len(ck.Tasks) == 0 && !ck.TasksLoading {
					ui.Text(c, act.Translate("No background tasks on host yet.")).FontSize(styles.TextSM).TextColor(tok.ColorTextMuted).Padding(12, 4)
					return
				}
				for _, item := range ck.Tasks {
					renderAgentTaskCard(c, tok, item, ck.ActiveTaskID, act, reduceMotion)
				}
			})
		})
	})
}

func renderAgentTaskCard(
	c *ui.Context,
	tok styles.Tokens,
	task uibridge.AgentTaskState,
	activeTaskID string,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	cAct := act.Agent.Cockpit
	statusLbl, toastTone := uibridge.FormatTaskStatusLabel(task.Status, task.ChangedFiles, act.Translate)
	tone := mapToastTone(toastTone)
	if task.Status == "running" {
		tone = styles.ToneAccent
	}
	isActive := activeTaskID != "" && activeTaskID == task.TaskID
	title := nonEmptyString(strings.TrimSpace(task.Title), task.TaskID)

	ui.Box(c).Key("task-" + task.TaskID).WidthPercent(100).Children(func() {
		kit.Card(c, tok, 10, 12, 8, func() {
			ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
				kit.StatusPill(c, tok, statusLbl, tone, task.Status == "running" || task.Status == "awaiting_approval" || task.Status == "awaiting_input")
				ui.Text(c, title).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1).SingleLine().TruncateMiddle()
			})
			meta := nonEmptyString(task.AgentName, task.AgentID)
			if cwdShort := uibridge.ShortPathLabel(task.Cwd); cwdShort != "" {
				meta += " · " + cwdShort
			}
			if task.UpdatedLabel != "" {
				meta += " · " + task.UpdatedLabel
			}
			ui.Text(c, meta).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine().TruncateMiddle()

			if strings.TrimSpace(task.ErrorText) != "" {
				ui.Text(c, task.ErrorText).FontSize(styles.TextXS).TextColor(tok.ColorDanger).LineHeight(1.35)
			}

			ui.Row(c).WidthPercent(100).Gap(6).Justify(ui.End).Children(func() {
				if task.Status == "running" || task.Status == "awaiting_approval" || task.Status == "awaiting_input" {
					kit.DangerButton(c, tok, act.Translate("Cancel"), false, kit.ButtonOpts{
						Height:       24,
						ReduceMotion: reduceMotion,
					}, func() {
						cAct.CancelTask(task.TaskID)
					})
				} else {
					kit.KeycapButton(c, tok, act.Translate("Remove"), kit.ButtonOpts{
						Icon:         icons.Trash,
						Height:       24,
						ReduceMotion: reduceMotion,
					}, func() {
						cAct.DeleteTask(task.TaskID)
					})
				}
				if isActive {
					kit.StatusPill(c, tok, act.Translate("Attached"), styles.ToneSuccess, true)
				} else {
					kit.PrimaryButton(c, tok, act.Translate("Attach"), kit.ButtonOpts{
						Height:       24,
						ReduceMotion: reduceMotion,
					}, func() {
						cAct.SubscribeTask(task.TaskID)
					})
				}
			})
		})
	})
}

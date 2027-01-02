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

func renderAgentCrewDock(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	if ag.ActiveCrew == nil {
		return
	}
	crew := *ag.ActiveCrew
	ui.Box(c).Key("n4-agent-crew-dock").WidthPercent(100).Children(func() {
		kit.Card(c, tok, 12, 14, 10, func() {
			if len(ag.Crews) > 1 {
				renderAgentCrewRunSwitcher(c, tok, ag.Crews, crew.CrewID, act, reduceMotion)
			}
			renderAgentCrewDockHeader(c, tok, crew, ag.CrewDockCollapsed, ag.Cockpit.ArmedConfirmKey, act, reduceMotion)
			if ag.CrewDockCollapsed {
				return
			}
			if strings.TrimSpace(crew.Objective) != "" {
				ui.Text(c, crew.Objective).FontSize(styles.TextSM).FontWeight(600).
					TextColor(tok.ColorTextPrimary).LineHeight(1.4)
			}
			if strings.TrimSpace(crew.StatusNote) != "" {
				ui.Text(c, crew.StatusNote).FontSize(styles.TextXS).
					TextColor(tok.ColorTextSecondary).LineHeight(1.35)
			}
			if strings.TrimSpace(crew.ErrorText) != "" {
				kit.Banner(c, tok, icons.ShieldAlert, act.Translate("Crew Failed"), crew.ErrorText, styles.ToneDanger, nil)
			}

			renderAgentCrewNeedsYouSection(c, tok, crew, act, reduceMotion)
			renderAgentCrewWorkersSection(c, tok, crew, ag.InspectingCrewWorker, act, reduceMotion)
			renderAgentCrewDAGPills(c, tok, crew, act)
			renderAgentCrewReadyToApplyBar(c, tok, crew, ag.Cockpit.ArmedConfirmKey, act, reduceMotion)
		})
	})
}

func renderAgentCrewRunSwitcher(
	c *ui.Context,
	tok styles.Tokens,
	crews []uibridge.AgentCrewViewState,
	activeCrewID string,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	ui.Row(c).WidthPercent(100).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
		for idx, item := range crews {
			cr := item
			lbl := fmt.Sprintf("#%d", idx+1)
			if obj := strings.TrimSpace(cr.Objective); obj != "" {
				runes := []rune(obj)
				if len(runes) > 18 {
					obj = string(runes[:18]) + "…"
				}
				lbl += " · " + obj
			}
			if cr.CrewID == activeCrewID {
				kit.PrimaryButton(c, tok, lbl, kit.ButtonOpts{
					Key: "n4-crew-run-" + cr.CrewID, Height: 22, Radius: styles.RadiusPill, ReduceMotion: reduceMotion,
				}, func() { act.Agent.SelectCrewRun(cr.CrewID) })
			} else {
				kit.KeycapButton(c, tok, lbl, kit.ButtonOpts{
					Key: "n4-crew-run-" + cr.CrewID, Height: 22, Radius: styles.RadiusPill, ReduceMotion: reduceMotion,
				}, func() { act.Agent.SelectCrewRun(cr.CrewID) })
			}
		}
	})
}

func renderAgentCrewDockHeader(
	c *ui.Context,
	tok styles.Tokens,
	crew uibridge.AgentCrewViewState,
	collapsed bool,
	armedConfirmKey string,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	aAct := act.Agent
	statusLbl, statusTone := uibridge.FormatCrewStatusBadge(crew.Status, act.Translate)
	needsYou := uibridge.EffectiveCrewNeedsYouCount(crew)
	coordName := nonEmptyString(crew.CoordinatorName, crew.CoordinatorID)

	ui.Row(c).WidthPercent(100).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
		ui.Text(c, act.Translate("✦ AI Crew")).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary)
		if coordName != "" {
			kit.StatusPill(c, tok, fmt.Sprintf(act.Translate("Coordinator: %s"), coordName), styles.ToneAccent, false)
		}
		kit.StatusPill(c, tok, statusLbl, crewToastToneToStyle(statusTone), true)
		if crew.TotalTasks > 0 {
			kit.StatusPill(c, tok, fmt.Sprintf(act.Translate("DAG %d/%d"), crew.CompletedTasks, crew.TotalTasks), styles.ToneNeutral, false)
		}
		if needsYou > 0 {
			kit.StatusPill(c, tok, fmt.Sprintf(act.Translate("%d Needs You"), needsYou), styles.ToneWarning, true)
		}

		ui.Box(c).Grow(1).MinWidth(4)

		if !uibridge.IsCrewTerminalStatus(crew.Status) {
			armed := uibridge.ConfirmKeyCrewCancel(crew.CrewID) == armedConfirmKey
			cancelLbl := act.Translate("Cancel Crew")
			if armed {
				cancelLbl = act.Translate("Click again to confirm")
			}
			kit.DangerButton(c, tok, cancelLbl, armed, kit.ButtonOpts{
				Key:          "n4-crew-cancel-" + crew.CrewID,
				Icon:         icons.Close,
				Height:       24,
				ReduceMotion: reduceMotion,
			}, func() {
				aAct.TriggerCrewAction(crew.CrewID, "cancel", "")
			})
		}

		chev := icons.ChevronUp
		tip := act.Translate("Collapse Crew Dock")
		if collapsed {
			chev = icons.ChevronDown
			tip = act.Translate("Expand Crew Dock")
		}
		kit.IconKeycap(c, tok, chev, tip, 24, true, false, reduceMotion, aAct.ToggleCrewDock).Tooltip(tip)
	})
}

func renderAgentCrewWorkersSection(
	c *ui.Context,
	tok styles.Tokens,
	crew uibridge.AgentCrewViewState,
	inspecting *uibridge.AgentCrewWorkerViewState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	if len(crew.Workers) == 0 {
		return
	}
	ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
		for _, item := range crew.Workers {
			w := item
			isInspecting := inspecting != nil && inspecting.DispatchID == w.DispatchID
			renderAgentCrewWorkerRow(c, tok, crew, w, isInspecting, act, reduceMotion)
		}
	})
}

func renderAgentCrewWorkerRow(
	c *ui.Context,
	tok styles.Tokens,
	crew uibridge.AgentCrewViewState,
	w uibridge.AgentCrewWorkerViewState,
	isInspecting bool,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	aAct := act.Agent
	title := uibridge.CrewWorkerDisplayTitle(w)
	lcLbl, lcTone := uibridge.FormatCrewWorkerLifecycleBadge(w.Lifecycle, w.Outcome, act.Translate)
	canInspect := strings.TrimSpace(w.BackgroundTaskID) != "" || strings.TrimSpace(w.TaskID) != ""
	isRunning := strings.EqualFold(strings.TrimSpace(w.Lifecycle), "running")

	kit.Groove(c, tok, 8, 10, 6, styles.RadiusSM, func() {
		ui.Row(c).WidthPercent(100).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.SVG(icons.Cpu)).Size(14, 14).TextColor(tok.ColorTextSecondary).Shrink(0)
			ui.Text(c, title).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary)
			if strings.TrimSpace(w.Role) != "" {
				kit.StatusPill(c, tok, w.Role, styles.ToneNeutral, false)
			}
			kit.StatusPill(c, tok, lcLbl, crewToastToneToStyle(lcTone), isRunning)
			if w.Additions > 0 || w.Deletions > 0 || w.ChangedFiles > 0 {
				ui.Text(c, fmt.Sprintf("+%d / -%d", w.Additions, w.Deletions)).
					Font(styles.FontMono).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorSuccess)
			}
			ui.Box(c).Grow(1).MinWidth(4)

			inspectLbl := act.Translate("Inspect")
			if isInspecting {
				inspectLbl = act.Translate("Inspecting")
				kit.PrimaryButton(c, tok, inspectLbl, kit.ButtonOpts{
					Key: "n4-cw-inspect-" + w.DispatchID, Icon: icons.Eye, Height: 24, ReduceMotion: reduceMotion,
				}, aAct.ExitCrewWorkerInspect)
			} else {
				kit.KeycapButton(c, tok, inspectLbl, kit.ButtonOpts{
					Key: "n4-cw-inspect-" + w.DispatchID, Icon: icons.Eye, Height: 24, Disabled: !canInspect, ReduceMotion: reduceMotion,
				}, func() { aAct.InspectCrewWorker(crew.CrewID, w.DispatchID) })
			}
			if strings.TrimSpace(w.WorktreePath) != "" {
				kit.KeycapButton(c, tok, act.Translate("Diff"), kit.ButtonOpts{
					Key: "n4-cw-diff-" + w.DispatchID, Icon: icons.GitDiff, Height: 24, ReduceMotion: reduceMotion,
				}, func() { aAct.PreviewCrewDiff(w.WorktreePath) })
			}
			if !uibridge.IsCrewTerminalStatus(crew.Status) {
				kit.KeycapButton(c, tok, act.Translate("Steer Worker"), kit.ButtonOpts{
					Key: "n4-cw-steer-toggle-" + w.DispatchID, Icon: icons.ArrowRight, Height: 24, ReduceMotion: reduceMotion,
				}, func() { aAct.ToggleCrewWorkerSteer(w.DispatchID) })
			}
			if isRunning {
				kit.DangerButton(c, tok, act.Translate("Stop"), false, kit.ButtonOpts{
					Key: "n4-cw-stop-" + w.DispatchID, Icon: icons.Close, Height: 24, ReduceMotion: reduceMotion,
				}, func() { aAct.TriggerCrewAction(crew.CrewID, "stop_worker", w.DispatchID) })
			}
		})

		note := nonEmptyString(w.ProgressNote, w.LatestMail)
		if strings.TrimSpace(w.ErrorText) != "" {
			ui.Text(c, w.ErrorText).FontSize(styles.TextXS).TextColor(tok.ColorDanger).LineHeight(1.35)
		} else if strings.TrimSpace(note) != "" {
			ui.Text(c, note).FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary).LineHeight(1.35)
		}

		if w.SteerOpen {
			renderAgentCrewWorkerSteerBar(c, tok, crew.CrewID, w, isRunning, act, reduceMotion)
		}
	})
}

func renderAgentCrewWorkerSteerBar(
	c *ui.Context,
	tok styles.Tokens,
	crewID string,
	w uibridge.AgentCrewWorkerViewState,
	isRunning bool,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	aAct := act.Agent
	canSubmit := strings.TrimSpace(w.SteerDraft) != ""
	ui.Row(c).Key("n4-cw-steer-bar-" + w.DispatchID).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
		kit.TextField(c, tok, w.SteerDraft, kit.TextFieldOpts{
			Label:       act.Translate("Send guidance or follow-up to worker…"),
			Placeholder: act.Translate("Send guidance or follow-up to worker…"),
			Height:      28,
			OnChange:    func(v string) { aAct.ChangeCrewWorkerSteerDraft(w.DispatchID, v) },
			OnSubmit: func() {
				if canSubmit {
					aAct.SendCrewMessage(crewID, w.DispatchID, w.SteerDraft, isRunning)
				}
			},
		}).Grow(1)
		kit.KeycapButton(c, tok, act.Translate("Send Message"), kit.ButtonOpts{
			Key: "n4-cw-msg-" + w.DispatchID, Height: 28, Disabled: !canSubmit, ReduceMotion: reduceMotion,
		}, func() { aAct.SendCrewMessage(crewID, w.DispatchID, w.SteerDraft, false) })
		if isRunning {
			kit.PrimaryButton(c, tok, act.Translate("Steer"), kit.ButtonOpts{
				Key: "n4-cw-interrupt-" + w.DispatchID, Icon: icons.ArrowRight, Height: 28, Disabled: !canSubmit, ReduceMotion: reduceMotion,
			}, func() { aAct.SendCrewMessage(crewID, w.DispatchID, w.SteerDraft, true) })
		}
	})
}

func renderAgentCrewDAGPills(
	c *ui.Context,
	tok styles.Tokens,
	crew uibridge.AgentCrewViewState,
	act uibridge.SessionActions,
) {
	if len(crew.Tasks) == 0 {
		return
	}
	ui.Row(c).WidthPercent(100).Gap(5).Wrap().AlignItems(ui.Center).Children(func() {
		for _, item := range crew.Tasks {
			t := item
			st := strings.ToLower(strings.TrimSpace(t.Status))
			if st == "dispatched" && !t.CircuitBroken {
				continue
			}
			stLbl, stTone := uibridge.FormatCrewTaskStatusLabel(t.Status, t.CircuitBroken, act.Translate)
			title := nonEmptyString(t.Title, t.TaskID)
			kit.StatusPill(c, tok, fmt.Sprintf("%s · %s", title, stLbl), crewToastToneToStyle(stTone), t.CircuitBroken || st == "blocked")
		}
	})
}

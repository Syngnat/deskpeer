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

func crewToastToneToStyle(tone uibridge.ToastTone) styles.Tone {
	switch tone {
	case uibridge.ToastSuccess:
		return styles.ToneSuccess
	case uibridge.ToastWarning:
		return styles.ToneWarning
	case uibridge.ToastDanger:
		return styles.ToneDanger
	default:
		return styles.ToneNeutral
	}
}

func renderAgentCrewNeedsYouSection(
	c *ui.Context,
	tok styles.Tokens,
	crew uibridge.AgentCrewViewState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	for _, item := range crew.Gates {
		g := item
		st := strings.ToLower(strings.TrimSpace(g.Status))
		if st != "" && st != "open" {
			continue
		}
		renderAgentCrewGateCard(c, tok, crew.CrewID, g, act, reduceMotion)
	}
	for _, item := range crew.Workers {
		w := item
		workerTag := fmt.Sprintf(act.Translate("[Worker: %s]"), uibridge.CrewWorkerDisplayTitle(w))
		if w.PendingApproval != nil && strings.TrimSpace(w.PendingApproval.Decision) == "" {
			ui.Column(c).Key("n4-crew-wap-" + w.PendingApproval.ID).WidthPercent(100).Gap(4).Children(func() {
				ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
					kit.StatusPill(c, tok, act.Translate("Needs You"), styles.ToneWarning, true)
					kit.StatusPill(c, tok, workerTag, styles.ToneNeutral, false)
				})
				renderAgentSingleApprovalCard(c, tok, *w.PendingApproval, act, reduceMotion)
			})
		}
		if w.PendingQuestion != nil && strings.TrimSpace(w.PendingQuestion.Status) == "" {
			ui.Column(c).Key("n4-crew-wq-" + w.PendingQuestion.ID).WidthPercent(100).Gap(4).Children(func() {
				ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
					kit.StatusPill(c, tok, act.Translate("Needs You"), styles.ToneWarning, true)
					kit.StatusPill(c, tok, workerTag, styles.ToneNeutral, false)
				})
				renderAgentSingleQuestionCard(c, tok, *w.PendingQuestion, act, reduceMotion)
			})
		}
	}
}

func renderAgentCrewGateCard(
	c *ui.Context,
	tok styles.Tokens,
	crewID string,
	g uibridge.AgentCrewGateViewState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	aAct := act.Agent
	tp := styles.ResolveTone(tok, styles.ToneWarning)
	canReply := strings.TrimSpace(g.ReplyDraft) != ""

	ui.Column(c).Key("n4-crew-gate-"+g.GateID).WidthPercent(100).Padding(10, 12).Gap(8).
		Radius(styles.RadiusMD).Background(tp.BG).Border(1, tp.Border).Children(func() {
		ui.Row(c).WidthPercent(100).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.SVG(icons.Alert)).Size(15, 15).TextColor(tp.FG).Shrink(0)
			kit.StatusPill(c, tok, act.Translate("Needs You"), styles.ToneWarning, true)
			if strings.TrimSpace(g.WorkerLabel) != "" {
				kit.StatusPill(c, tok, fmt.Sprintf(act.Translate("[Worker: %s]"), g.WorkerLabel), styles.ToneNeutral, false)
			}
		})
		if strings.TrimSpace(g.Question) != "" {
			ui.Text(c, g.Question).FontSize(styles.TextSM).FontWeight(600).
				TextColor(tok.ColorTextPrimary).LineHeight(1.45)
		}
		if len(g.Options) > 0 {
			ui.Row(c).WidthPercent(100).Gap(6).Wrap().Children(func() {
				for idx, optText := range g.Options {
					choice := optText
					kit.KeycapButton(c, tok, choice, kit.ButtonOpts{
						Key:          fmt.Sprintf("n4-cgate-opt-%s-%d", g.GateID, idx),
						Icon:         icons.Check,
						Height:       26,
						ReduceMotion: reduceMotion,
					}, func() {
						aAct.ResolveCrewGate(crewID, g.GateID, choice)
					})
				}
			})
		}
		ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
			kit.TextField(c, tok, g.ReplyDraft, kit.TextFieldOpts{
				Label:       act.Translate("Type custom decision or reply…"),
				Placeholder: act.Translate("Type custom decision or reply…"),
				Height:      28,
				OnChange:    func(v string) { aAct.ChangeCrewGateDraft(g.GateID, v) },
				OnSubmit: func() {
					if canReply {
						aAct.ResolveCrewGate(crewID, g.GateID, g.ReplyDraft)
					}
				},
			}).Grow(1)
			kit.PrimaryButton(c, tok, act.Translate("Send Decision"), kit.ButtonOpts{
				Key:          "n4-cgate-send-" + g.GateID,
				Icon:         icons.ArrowRight,
				Height:       28,
				Disabled:     !canReply,
				ReduceMotion: reduceMotion,
			}, func() {
				aAct.ResolveCrewGate(crewID, g.GateID, g.ReplyDraft)
			})
		})
	})
}

func renderAgentCrewReadyToApplyBar(
	c *ui.Context,
	tok styles.Tokens,
	crew uibridge.AgentCrewViewState,
	armedConfirmKey string,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	st := strings.ToLower(strings.TrimSpace(crew.Status))
	hasIntegration := strings.TrimSpace(crew.IntegrationPath) != "" || len(crew.ConflictFiles) > 0
	if st != "ready_to_apply" && st != "applied" && !hasIntegration {
		return
	}
	aAct := act.Agent
	cAct := act.Agent.Cockpit
	hasConflicts := len(crew.ConflictFiles) > 0 && !crew.MergeClean

	kit.Groove(c, tok, 10, 12, 8, styles.RadiusSM, func() {
		ui.Row(c).WidthPercent(100).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.SVG(icons.GitDiff)).Size(15, 15).TextColor(tok.ColorSuccess).Shrink(0)
			stats := fmt.Sprintf(act.Translate("%d files +%d / -%d"), crew.TotalChangedFiles, crew.TotalAdditions, crew.TotalDeletions)
			ui.Text(c, stats).Font(styles.FontMono).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary)
			if st == "applied" {
				kit.StatusPill(c, tok, act.Translate("Applied to workspace"), styles.ToneSuccess, true)
			} else if hasConflicts {
				kit.StatusPill(c, tok, fmt.Sprintf(act.Translate("Merge conflicts (%d)"), len(crew.ConflictFiles)), styles.ToneDanger, true)
			} else if crew.MergeClean || st == "ready_to_apply" {
				kit.StatusPill(c, tok, act.Translate("Clean 3-way merge"), styles.ToneSuccess, false)
			}
			ui.Box(c).Grow(1).MinWidth(4)

			if st == "applied" {
				if cpID := strings.TrimSpace(crew.CheckpointID); cpID != "" {
					armed := uibridge.ConfirmKeyUndoCheckpoint(cpID) == armedConfirmKey
					undoLbl := act.Translate("Undo Turn")
					if armed {
						undoLbl = act.Translate("Click again to confirm")
					}
					kit.DangerButton(c, tok, undoLbl, armed, kit.ButtonOpts{
						Key: "n4-crew-undo-" + cpID, Icon: icons.RotateCcw, Height: 26, ReduceMotion: reduceMotion,
					}, func() { cAct.RollbackCheckpoint(cpID) })
				}
				return
			}

			if strings.TrimSpace(crew.IntegrationPath) != "" {
				kit.KeycapButton(c, tok, act.Translate("Preview Total Diff"), kit.ButtonOpts{
					Key: "n4-crew-preview-diff-" + crew.CrewID, Icon: icons.GitDiff, Height: 26, ReduceMotion: reduceMotion,
				}, func() { aAct.PreviewCrewDiff(crew.IntegrationPath) })
			}

			discardArmed := uibridge.ConfirmKeyCrewDiscard(crew.CrewID) == armedConfirmKey
			discardLbl := act.Translate("Discard")
			if discardArmed {
				discardLbl = act.Translate("Click again to confirm")
			}
			kit.DangerButton(c, tok, discardLbl, discardArmed, kit.ButtonOpts{
				Key: "n4-crew-discard-" + crew.CrewID, Icon: icons.Trash, Height: 26, ReduceMotion: reduceMotion,
			}, func() { aAct.TriggerCrewAction(crew.CrewID, "discard", "") })

			applyArmed := uibridge.ConfirmKeyCrewApply(crew.CrewID) == armedConfirmKey
			applyLbl := act.Translate("Apply to Workspace")
			if applyArmed {
				applyLbl = act.Translate("Click again to confirm")
			}
			kit.PrimaryButton(c, tok, applyLbl, kit.ButtonOpts{
				Key:          "n4-crew-apply-" + crew.CrewID,
				Icon:         icons.Check,
				Height:       26,
				Disabled:     hasConflicts,
				ReduceMotion: reduceMotion,
			}, func() { aAct.TriggerCrewAction(crew.CrewID, "apply_integration", "") })
		})

		if hasConflicts {
			ui.Text(c, fmt.Sprintf(act.Translate("Conflicting files: %s"), strings.Join(crew.ConflictFiles, ", "))).
				FontSize(styles.TextXS).TextColor(tok.ColorDanger).LineHeight(1.35)
		}
	})
}

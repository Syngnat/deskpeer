package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
)

func (cs *controllerSession) renderLegacyAgentCrewDock(c *ui.Context, p palette, st uibridge.AgentSessionState) {
	if st.ActiveCrew == nil {
		return
	}
	crew := *st.ActiveCrew
	statusLbl, statusTone := uibridge.FormatCrewStatusBadge(crew.Status, tr)
	needsYou := uibridge.EffectiveCrewNeedsYouCount(crew)
	coordName := nonEmptyString(crew.CoordinatorName, crew.CoordinatorID)

	ui.Column(c).Key("legacy-agent-crew-dock").WidthPercent(100).Padding(12, 14).Gap(10).
		Radius(12).Background(p.CardBG).Border(1, p.BorderStrong).Children(func() {
		if len(st.Crews) > 1 {
			ui.Row(c).WidthPercent(100).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
				for idx, item := range st.Crews {
					cr := item
					lbl := fmt.Sprintf("#%d", idx+1)
					if obj := strings.TrimSpace(cr.Objective); obj != "" {
						runes := []rune(obj)
						if len(runes) > 18 {
							obj = string(runes[:18]) + "…"
						}
						lbl += " · " + obj
					}
					v := agentBtnSubtle
					if cr.CrewID == crew.CrewID {
						v = agentBtnSolidAccent
					}
					c.Key("legacy-crew-run-" + cr.CrewID)
					legacyAgentIconButton(c, p, 0, lbl, v, false, 22, func() {
						cs.selectAgentCrewRun(cr.CrewID)
					}).Radius(999)
				}
			})
		}

		ui.Row(c).WidthPercent(100).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr("✦ AI Crew")).FontSize(13).FontWeight(700).TextColor(p.Text)
			if coordName != "" {
				pillBadge(c, p, trf("Coordinator: %s", coordName), badgeAccent)
			}
			pillBadge(c, p, statusLbl, legacyCrewBadgeTone(statusTone))
			if crew.TotalTasks > 0 {
				pillBadge(c, p, trf("DAG %d/%d", crew.CompletedTasks, crew.TotalTasks), badgeNeutral)
			}
			if needsYou > 0 {
				pillBadge(c, p, trf("%d Needs You", needsYou), badgeAccent)
			}
			ui.Box(c).Grow(1).MinWidth(4)

			if !uibridge.IsCrewTerminalStatus(crew.Status) {
				armed := uibridge.ConfirmKeyCrewCancel(crew.CrewID) == st.Cockpit.ArmedConfirmKey
				cancelLbl := tr("Cancel Crew")
				if armed {
					cancelLbl = tr("Click again to confirm")
				}
				c.Key("legacy-crew-cancel-" + crew.CrewID)
				legacyAgentIconButton(c, p, icons.Close, cancelLbl, agentBtnDanger, false, 24, func() {
					cs.triggerAgentCrewAction(crew.CrewID, "cancel", "")
				})
			}

			chev := icons.ChevronUp
			tip := tr("Collapse Crew Dock")
			if st.CrewDockCollapsed {
				chev = icons.ChevronDown
				tip = tr("Expand Crew Dock")
			}
			legacyAgentIconOnlyButton(c, p, chev, tip, false, false, 24, cs.toggleAgentCrewDock)
		})

		if st.CrewDockCollapsed {
			return
		}
		if strings.TrimSpace(crew.Objective) != "" {
			ui.Text(c, crew.Objective).FontSize(13).FontWeight(600).LineHeight(1.4).TextColor(p.Text)
		}
		if strings.TrimSpace(crew.StatusNote) != "" {
			ui.Text(c, crew.StatusNote).FontSize(12).LineHeight(1.35).TextColor(p.TextMuted)
		}
		if strings.TrimSpace(crew.ErrorText) != "" {
			ui.Row(c).WidthPercent(100).Padding(8, 10).Gap(8).Radius(8).Background(p.DangerSoft).Border(1, p.DangerBorder).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.SVG(icons.ShieldAlert)).Size(14, 14).TextColor(p.Danger).Shrink(0)
				ui.Text(c, crew.ErrorText).FontSize(12).TextColor(p.Danger).Grow(1)
			})
		}

		cs.renderLegacyAgentCrewNeedsYou(c, p, crew)
		cs.renderLegacyAgentCrewWorkers(c, p, crew, st.InspectingCrewWorker)
		cs.renderLegacyAgentCrewDAGPills(c, p, crew)
		cs.renderLegacyAgentCrewReadyBar(c, p, crew, st.Cockpit.ArmedConfirmKey)
	})
}

func (cs *controllerSession) renderLegacyAgentCrewNeedsYou(c *ui.Context, p palette, crew uibridge.AgentCrewViewState) {
	for _, item := range crew.Gates {
		g := item
		st := strings.ToLower(strings.TrimSpace(g.Status))
		if st != "" && st != "open" {
			continue
		}
		replyVal := g.ReplyDraft
		canReply := strings.TrimSpace(replyVal) != ""
		ui.Column(c).Key("legacy-crew-gate-"+g.GateID).WidthPercent(100).Padding(10, 12).Gap(8).
			Radius(10).Background(p.WarningSoft).Border(1, p.WarningBorder).Children(func() {
			ui.Row(c).WidthPercent(100).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.SVG(icons.Alert)).Size(15, 15).TextColor(p.Warning).Shrink(0)
				pillBadge(c, p, tr("Needs You"), badgeAccent)
				if strings.TrimSpace(g.WorkerLabel) != "" {
					pillBadge(c, p, trf("[Worker: %s]", g.WorkerLabel), badgeNeutral)
				}
			})
			if strings.TrimSpace(g.Question) != "" {
				ui.Text(c, g.Question).FontSize(13).FontWeight(600).LineHeight(1.45).TextColor(p.Text)
			}
			if len(g.Options) > 0 {
				ui.Row(c).WidthPercent(100).Gap(6).Wrap().Children(func() {
					for idx, optText := range g.Options {
						choice := optText
						c.Key(fmt.Sprintf("legacy-cgate-opt-%s-%d", g.GateID, idx))
						legacyAgentIconButton(c, p, icons.Check, choice, agentBtnSubtle, false, 26, func() {
							cs.resolveAgentCrewGate(crew.CrewID, g.GateID, choice)
						})
					}
				})
			}
			ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
				textInputField(c, p, &replyVal, textInputOptions{
					Placeholder: "Type custom decision or reply…",
					Height:      28,
					OnChange:    func() { cs.setAgentCrewGateDraft(g.GateID, replyVal) },
					OnSubmit: func() {
						if strings.TrimSpace(replyVal) != "" {
							cs.resolveAgentCrewGate(crew.CrewID, g.GateID, replyVal)
						}
					},
				}).Grow(1)
				legacyAgentIconButton(c, p, icons.ArrowRight, tr("Send Decision"), agentBtnSolidAccent, !canReply, 28, func() {
					cs.resolveAgentCrewGate(crew.CrewID, g.GateID, replyVal)
				})
			})
		})
	}

	for _, item := range crew.Workers {
		w := item
		workerTag := trf("[Worker: %s]", uibridge.CrewWorkerDisplayTitle(w))
		if w.PendingApproval != nil && strings.TrimSpace(w.PendingApproval.Decision) == "" {
			ui.Column(c).Key("legacy-crew-wap-" + w.PendingApproval.ID).WidthPercent(100).Gap(4).Children(func() {
				ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
					pillBadge(c, p, tr("Needs You"), badgeAccent)
					pillBadge(c, p, workerTag, badgeNeutral)
				})
				cs.renderLegacyAgentSingleApprovalCard(c, p, *w.PendingApproval)
			})
		}
		if w.PendingQuestion != nil && strings.TrimSpace(w.PendingQuestion.Status) == "" {
			ui.Column(c).Key("legacy-crew-wq-" + w.PendingQuestion.ID).WidthPercent(100).Gap(4).Children(func() {
				ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
					pillBadge(c, p, tr("Needs You"), badgeAccent)
					pillBadge(c, p, workerTag, badgeNeutral)
				})
				cs.renderLegacyAgentSingleQuestionCard(c, p, *w.PendingQuestion)
			})
		}
	}
}

func (cs *controllerSession) renderLegacyAgentCrewWorkers(
	c *ui.Context,
	p palette,
	crew uibridge.AgentCrewViewState,
	inspecting *uibridge.AgentCrewWorkerViewState,
) {
	if len(crew.Workers) == 0 {
		return
	}
	ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
		for _, item := range crew.Workers {
			w := item
			isInspecting := inspecting != nil && inspecting.DispatchID == w.DispatchID
			isRunning := strings.EqualFold(strings.TrimSpace(w.Lifecycle), "running")
			canInspect := strings.TrimSpace(w.BackgroundTaskID) != "" || strings.TrimSpace(w.TaskID) != ""
			lcLbl, lcTone := uibridge.FormatCrewWorkerLifecycleBadge(w.Lifecycle, w.Outcome, tr)

			ui.Column(c).Key("legacy-cw-row-"+w.DispatchID).WidthPercent(100).Padding(8, 10).Gap(6).
				Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
				ui.Row(c).WidthPercent(100).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icons.SVG(icons.Cpu)).Size(14, 14).TextColor(p.TextMuted).Shrink(0)
					ui.Text(c, uibridge.CrewWorkerDisplayTitle(w)).FontSize(12).FontWeight(650).TextColor(p.Text)
					if strings.TrimSpace(w.Role) != "" {
						pillBadge(c, p, w.Role, badgeNeutral)
					}
					pillBadge(c, p, lcLbl, legacyCrewBadgeTone(lcTone))
					if w.Additions > 0 || w.Deletions > 0 || w.ChangedFiles > 0 {
						ui.Text(c, fmt.Sprintf("+%d / -%d", w.Additions, w.Deletions)).
							Font("monospace").FontSize(11.5).FontWeight(600).TextColor(p.Success)
					}
					ui.Box(c).Grow(1).MinWidth(4)

					if isInspecting {
						c.Key("legacy-cw-inspect-" + w.DispatchID)
						legacyAgentIconButton(c, p, icons.Eye, tr("Inspecting"), agentBtnSolidAccent, false, 24, cs.exitAgentCrewWorkerInspect)
					} else {
						c.Key("legacy-cw-inspect-" + w.DispatchID)
						legacyAgentIconButton(c, p, icons.Eye, tr("Inspect"), agentBtnSubtle, !canInspect, 24, func() {
							cs.inspectAgentCrewWorker(crew.CrewID, w.DispatchID)
						})
					}
					if strings.TrimSpace(w.WorktreePath) != "" {
						c.Key("legacy-cw-diff-" + w.DispatchID)
						legacyAgentIconButton(c, p, icons.GitDiff, tr("Diff"), agentBtnSubtle, false, 24, func() {
							cs.previewAgentCrewDiff(w.WorktreePath)
						})
					}
					if !uibridge.IsCrewTerminalStatus(crew.Status) {
						c.Key("legacy-cw-steer-toggle-" + w.DispatchID)
						legacyAgentIconButton(c, p, icons.ArrowRight, tr("Steer Worker"), agentBtnSubtle, false, 24, func() {
							cs.toggleAgentCrewWorkerSteer(w.DispatchID)
						})
					}
					if isRunning {
						c.Key("legacy-cw-stop-" + w.DispatchID)
						legacyAgentIconButton(c, p, icons.Close, tr("Stop"), agentBtnDanger, false, 24, func() {
							cs.triggerAgentCrewAction(crew.CrewID, "stop_worker", w.DispatchID)
						})
					}
				})

				note := nonEmptyString(w.ProgressNote, w.LatestMail)
				if strings.TrimSpace(w.ErrorText) != "" {
					ui.Text(c, w.ErrorText).FontSize(11.5).LineHeight(1.35).TextColor(p.Danger)
				} else if strings.TrimSpace(note) != "" {
					ui.Text(c, note).FontSize(11.5).LineHeight(1.35).TextColor(p.TextMuted)
				}

				if w.SteerOpen {
					steerVal := w.SteerDraft
					canSubmit := strings.TrimSpace(steerVal) != ""
					ui.Row(c).Key("legacy-cw-steer-bar-" + w.DispatchID).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
						textInputField(c, p, &steerVal, textInputOptions{
							Placeholder: "Send guidance or follow-up to worker…",
							Height:      28,
							OnChange:    func() { cs.setAgentCrewWorkerSteerDraft(w.DispatchID, steerVal) },
							OnSubmit: func() {
								if strings.TrimSpace(steerVal) != "" {
									cs.sendAgentCrewMessage(crew.CrewID, w.DispatchID, steerVal, isRunning)
								}
							},
						}).Grow(1)
						legacyAgentIconButton(c, p, 0, tr("Send Message"), agentBtnSubtle, !canSubmit, 28, func() {
							cs.sendAgentCrewMessage(crew.CrewID, w.DispatchID, steerVal, false)
						})
						if isRunning {
							legacyAgentIconButton(c, p, icons.ArrowRight, tr("Steer"), agentBtnSolidAccent, !canSubmit, 28, func() {
								cs.sendAgentCrewMessage(crew.CrewID, w.DispatchID, steerVal, true)
							})
						}
					})
				}
			})
		}
	})
}

func (cs *controllerSession) renderLegacyAgentCrewDAGPills(c *ui.Context, p palette, crew uibridge.AgentCrewViewState) {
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
			stLbl, stTone := uibridge.FormatCrewTaskStatusLabel(t.Status, t.CircuitBroken, tr)
			title := nonEmptyString(t.Title, t.TaskID)
			pillBadge(c, p, fmt.Sprintf("%s · %s", title, stLbl), legacyCrewBadgeTone(stTone))
		}
	})
}

func (cs *controllerSession) renderLegacyAgentCrewReadyBar(
	c *ui.Context,
	p palette,
	crew uibridge.AgentCrewViewState,
	armedConfirmKey string,
) {
	st := strings.ToLower(strings.TrimSpace(crew.Status))
	hasIntegration := strings.TrimSpace(crew.IntegrationPath) != "" || len(crew.ConflictFiles) > 0
	if st != "ready_to_apply" && st != "applied" && !hasIntegration {
		return
	}
	hasConflicts := len(crew.ConflictFiles) > 0 && !crew.MergeClean

	ui.Column(c).Key("legacy-crew-ready-bar-"+crew.CrewID).WidthPercent(100).Padding(10, 12).Gap(8).
		Radius(10).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
		ui.Row(c).WidthPercent(100).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.SVG(icons.GitDiff)).Size(15, 15).TextColor(p.Success).Shrink(0)
			stats := trf("%d files +%d / -%d", crew.TotalChangedFiles, crew.TotalAdditions, crew.TotalDeletions)
			ui.Text(c, stats).Font("monospace").FontSize(12).FontWeight(650).TextColor(p.Text)
			if st == "applied" {
				pillBadge(c, p, tr("Applied to workspace"), badgeSuccess)
			} else if hasConflicts {
				pillBadge(c, p, trf("Merge conflicts (%d)", len(crew.ConflictFiles)), badgeDanger)
			} else if crew.MergeClean || st == "ready_to_apply" {
				pillBadge(c, p, tr("Clean 3-way merge"), badgeSuccess)
			}
			ui.Box(c).Grow(1).MinWidth(4)

			if st == "applied" {
				if cpID := strings.TrimSpace(crew.CheckpointID); cpID != "" {
					armed := uibridge.ConfirmKeyUndoCheckpoint(cpID) == armedConfirmKey
					undoLbl := tr("Undo Turn")
					v := agentBtnSubtle
					if armed {
						undoLbl = tr("Click again to confirm")
						v = agentBtnDanger
					}
					c.Key("legacy-crew-undo-" + cpID)
					legacyAgentIconButton(c, p, icons.RotateCcw, undoLbl, v, false, 26, func() {
						cs.confirmOrRollbackAgentCheckpoint(cpID)
					})
				}
				return
			}

			if strings.TrimSpace(crew.IntegrationPath) != "" {
				c.Key("legacy-crew-preview-diff-" + crew.CrewID)
				legacyAgentIconButton(c, p, icons.GitDiff, tr("Preview Total Diff"), agentBtnSubtle, false, 26, func() {
					cs.previewAgentCrewDiff(crew.IntegrationPath)
				})
			}

			discardArmed := uibridge.ConfirmKeyCrewDiscard(crew.CrewID) == armedConfirmKey
			discardLbl := tr("Discard")
			if discardArmed {
				discardLbl = tr("Click again to confirm")
			}
			c.Key("legacy-crew-discard-" + crew.CrewID)
			legacyAgentIconButton(c, p, icons.Trash, discardLbl, agentBtnDanger, false, 26, func() {
				cs.triggerAgentCrewAction(crew.CrewID, "discard", "")
			})

			applyArmed := uibridge.ConfirmKeyCrewApply(crew.CrewID) == armedConfirmKey
			applyLbl := tr("Apply to Workspace")
			if applyArmed {
				applyLbl = tr("Click again to confirm")
			}
			c.Key("legacy-crew-apply-" + crew.CrewID)
			legacyAgentIconButton(c, p, icons.Check, applyLbl, agentBtnSolidAccent, hasConflicts, 26, func() {
				cs.triggerAgentCrewAction(crew.CrewID, "apply_integration", "")
			})
		})

		if hasConflicts {
			ui.Text(c, trf("Conflicting files: %s", strings.Join(crew.ConflictFiles, ", "))).
				FontSize(12).LineHeight(1.35).TextColor(p.Danger)
		}
	})
}

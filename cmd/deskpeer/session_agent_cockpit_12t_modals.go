package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
)

func decodeLegacyArtifactBitmap(art *uibridge.AgentArtifactState) *ui.Bitmap {
	if art == nil || !art.IsImage || len(art.Data) == 0 {
		return nil
	}
	return uibridge.DecodeCachedImageBitmap(art.ID, art.Data)
}

func renderLegacySideDrawer(c *ui.Context, p palette, width float32, onClose func(), body func()) {
	if width <= 0 {
		width = 460
	}
	ui.Row(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Children(func() {
		scrim := ui.ButtonBase(c).Label(tr("Close")).Grow(1).HeightPercent(100).Background(p.OverlayBG)
		if scrim.Clicked() && onClose != nil {
			onClose()
		}
		ui.Column(c).Width(width).MaxWidthPercent(90).HeightPercent(100).Padding(16, 18).Gap(12).
			Background(p.CardBG).Border(1, p.BorderStrong).Shadow(-4, 0, 24, 0, p.CardShadow).Children(body)
	})
}

func renderLegacyCenteredModal(c *ui.Context, p palette, width float32, onClose func(), body func()) {
	if width <= 0 {
		width = 680
	}
	ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Children(func() {
		scrim := ui.ButtonBase(c).Label(tr("Close")).Absolute().Left(0).Top(0).Right(0).Bottom(0).Background(p.OverlayBG)
		if scrim.Clicked() && onClose != nil {
			onClose()
		}
		ui.Column(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Center().Padding(24).PassThrough().Children(func() {
			ui.Column(c).Width(width).MaxWidthPercent(92).MaxHeightPercent(88).Padding(18, 20).Gap(12).Radius(14).
				Background(p.CardBG).Border(1, p.BorderStrong).Shadow(0, 12, 32, 0, p.CardShadow).Children(body)
		})
	})
}

func (cs *controllerSession) renderLegacyAgentCockpitPanels(c *ui.Context, p palette, st uibridge.AgentSessionState) {
	if cs.renderLegacyAgentUpgradeModals(c, p, st) {
		return
	}
	ck := st.Cockpit
	if st.DirPickerOpen {
		renderLegacySideDrawer(c, p, 460, cs.toggleAgentDirPicker, func() {
			cs.renderLegacyAgentDirPicker(c, p, st)
		})
		return
	}
	if st.HistoryOpen {
		renderLegacySideDrawer(c, p, 440, cs.toggleAgentHistory, func() {
			cs.renderLegacyAgentHistory(c, p, st)
		})
		return
	}
	if ck.Diff.Open {
		renderLegacySideDrawer(c, p, 540, cs.closeAgentDiffDrawer, func() {
			cs.renderLegacyAgentDiffPanel(c, p, st)
		})
		return
	}
	if ck.TasksOpen {
		renderLegacySideDrawer(c, p, 440, cs.toggleAgentTasksDrawer, func() {
			cs.renderLegacyAgentTasksPanel(c, p, st)
		})
		return
	}
	if ck.FilePreview.Open {
		renderLegacyCenteredModal(c, p, 740, cs.closeAgentFilePreview, func() {
			cs.renderLegacyAgentFilePreviewPanel(c, p, ck.FilePreview)
		})
		return
	}
	if ck.PreviewArtifact != nil {
		renderLegacyCenteredModal(c, p, 720, cs.closeArtifactPreview, func() {
			cs.renderLegacyAgentArtifactPanel(c, p, ck.PreviewArtifact)
		})
		return
	}
	if ck.HandoffOpen {
		renderLegacyCenteredModal(c, p, 520, cs.closeAgentHandoffModal, func() {
			cs.renderLegacyAgentHandoffPanel(c, p, st)
		})
		return
	}
	if ck.Review.Open {
		renderLegacySideDrawer(c, p, 520, cs.closeAgentCrossReview, func() {
			cs.renderLegacyAgentReviewPanel(c, p, ck.Review)
		})
		return
	}
	if ck.HostFilePicker.Open {
		renderLegacyCenteredModal(c, p, 680, cs.closeAgentHostFilePicker, func() {
			cs.renderLegacyAgentHostFileModal(c, p, ck.HostFilePicker)
		})
	}
}

func (cs *controllerSession) renderLegacyAgentDiffPanel(c *ui.Context, p palette, st uibridge.AgentSessionState) {
	diff := st.Cockpit.Diff
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
		ui.Icon(c, icons.SVG(icons.GitDiff)).Size(16, 16).TextColor(p.Text)
		tText(c, "Workspace Diff").FontSize(15).FontWeight(700).TextColor(p.Text).Grow(1)
		if diff.Branch != "" {
			pillBadge(c, p, diff.Branch, badgeNeutral)
		}
		legacyAgentIconOnlyButton(c, p, icons.Refresh, tr("Refresh"), false, false, 28, cs.requestAgentDiff)
		legacyAgentIconOnlyButton(c, p, icons.Close, tr("Close"), false, false, 28, cs.closeAgentDiffDrawer)
	})
	if diff.ErrorText != "" {
		ui.Text(c, diff.ErrorText).FontSize(12).TextColor(p.Danger)
		return
	}
	if diff.Loading {
		tText(c, "Loading diff…").FontSize(12).TextColor(p.TextMuted)
		return
	}
	cs.renderLegacyAgentGitLoopBar(c, p, st)
	if diff.TotalFiles > 0 {
		ui.Row(c).WidthPercent(100).Padding(8, 10).Gap(8).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Shrink(0).Children(func() {
			summary := trf("%d files changed (+%d / -%d)", diff.TotalFiles, diff.TotalAdditions, diff.TotalDeletions)
			ui.Text(c, summary).FontSize(12).FontWeight(600).TextColor(p.Text).Grow(1)
			if cpID := legacyLatestCheckpointID(st.Messages); cpID != "" {
				undoLbl := tr("Undo Turn")
				if uibridge.ConfirmKeyUndoCheckpoint(cpID) == st.Cockpit.ArmedConfirmKey {
					undoLbl = tr("Click again to confirm")
				}
				legacyAgentIconButton(c, p, icons.RotateCcw, undoLbl, agentBtnDanger, false, 24, func() {
					cs.confirmOrRollbackAgentCheckpoint(cpID)
				})
			}
		})
	}
	if len(diff.Files) == 0 {
		tText(c, "Working tree is clean.").FontSize(13).TextColor(p.TextMuted)
		return
	}
	ui.Scroll(c).WidthPercent(100).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).WidthPercent(100).Gap(10).Children(func() {
			for _, f := range diff.Files {
				file := f
				ui.Column(c).Key("legacy-diff-"+file.Path).WidthPercent(100).Padding(10, 12).Gap(8).Radius(10).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
					ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
						pillBadge(c, p, file.Status, badgeAccent)
						ui.Text(c, file.Path).Font("monospace").FontSize(12).FontWeight(600).TextColor(p.Text).Grow(1).SingleLine().TruncateMiddle()
						ui.Text(c, fmt.Sprintf("+%d", file.Additions)).Font("monospace").FontSize(12).TextColor(p.Success)
						ui.Text(c, fmt.Sprintf("-%d", file.Deletions)).Font("monospace").FontSize(12).TextColor(p.Danger)
						isStaged := false
						if gs := st.Cockpit.Upgrade.GitStatus; gs != nil {
							for _, sf := range gs.StagedFiles {
								if sf == file.Path {
									isStaged = true
									break
								}
							}
						}
						stageLbl := tr("Stage")
						if isStaged {
							stageLbl = tr("Unstage")
						}
						legacyAgentIconButton(c, p, 0, stageLbl, agentBtnSubtle, st.Cockpit.Upgrade.GitBusy, 24, func() {
							cs.stageAgentGitFile(file.Path, !isStaged)
						})
						legacyAgentIconButton(c, p, 0, tr("Preview"), agentBtnSubtle, false, 24, func() {
							cs.openAgentFilePreview(file.Path, 1)
						})
						revArmed := uibridge.ConfirmKeyRevertFile(file.Path) == st.Cockpit.ArmedConfirmKey
						revLbl := tr("Revert")
						revVar := agentBtnSubtle
						if revArmed {
							revLbl = tr("Click again to confirm")
							revVar = agentBtnDanger
						}
						legacyAgentIconButton(c, p, icons.RotateCcw, revLbl, revVar, false, 24, func() {
							cs.confirmOrRevertAgentDiffFile(file.Path)
						})
					})
					if file.Binary {
						tText(c, "Binary file changed").FontSize(12).TextColor(p.TextMuted)
						return
					}
					expandedAll := diff.ExpandedFiles[file.Path]
					totalLines := uibridge.CountDiffFileLines(file)
					if totalLines > uibridge.MaxInitialDiffLinesPerFile {
						moreLbl := trf("Show all %d lines", totalLines)
						if expandedAll {
							moreLbl = tr("Show fewer lines")
						}
						legacyAgentIconButton(c, p, 0, moreLbl, agentBtnSubtle, false, 24, func() {
							cs.toggleAgentDiffFileExpand(file.Path)
						})
					}
					remaining := totalLines
					if !expandedAll && totalLines > uibridge.MaxInitialDiffLinesPerFile {
						remaining = uibridge.MaxInitialDiffLinesPerFile
					}
					for _, h := range file.Hunks {
						if remaining <= 0 {
							break
						}
						lines := h.Lines
						if len(lines) > remaining {
							lines = lines[:remaining]
						}
						remaining -= len(lines)
						ui.Column(c).WidthPercent(100).Padding(6, 8).Gap(2).Radius(6).Background(p.CardBG).Border(1, p.Border).Children(func() {
							if strings.TrimSpace(h.Header) != "" {
								ui.Text(c, h.Header).Font("monospace").FontSize(12).TextColor(p.AccentOnSurface)
							}
							for _, ln := range lines {
								col := p.Text
								bg := ui.Transparent
								if strings.HasPrefix(ln, "+") && !strings.HasPrefix(ln, "+++") {
									col = p.Success
									bg = p.SuccessSoft
								} else if strings.HasPrefix(ln, "-") && !strings.HasPrefix(ln, "---") {
									col = p.Danger
									bg = p.DangerSoft
								}
								ui.Box(c).WidthPercent(100).Padding(1, 4).Radius(4).Background(bg).Children(func() {
									ui.Text(c, ln).Font("monospace").FontSize(12).TextColor(col).Selectable()
								})
							}
						})
					}
				})
			}
		})
	})
}

func (cs *controllerSession) renderLegacyAgentTasksPanel(c *ui.Context, p palette, st uibridge.AgentSessionState) {
	ck := st.Cockpit
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
		ui.Icon(c, icons.SVG(icons.ListChecks)).Size(16, 16).TextColor(p.Text)
		tText(c, "Background Tasks").FontSize(15).FontWeight(700).TextColor(p.Text).Grow(1)
		legacyAgentIconOnlyButton(c, p, icons.Refresh, tr("Refresh"), false, false, 28, cs.refreshAgentTasks)
		legacyAgentIconOnlyButton(c, p, icons.Close, tr("Close"), false, false, 28, cs.toggleAgentTasksDrawer)
	})
	if len(ck.Tasks) == 0 {
		tText(c, "No background tasks on host yet.").FontSize(13).TextColor(p.TextMuted)
		return
	}
	ui.Scroll(c).WidthPercent(100).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).WidthPercent(100).Gap(8).Children(func() {
			for _, t := range ck.Tasks {
				task := t
				lbl, _ := uibridge.FormatTaskStatusLabel(task.Status, task.ChangedFiles, tr)
				tone := badgeNeutral
				if task.Status == "running" || task.Status == "awaiting_approval" || task.Status == "awaiting_input" {
					tone = badgeAccent
				} else if task.Status == "done" {
					tone = badgeSuccess
				} else if task.Status == "error" {
					tone = badgeDanger
				}
				ui.Column(c).Key("legacy-task-"+task.TaskID).WidthPercent(100).Padding(10, 12).Gap(6).Radius(10).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
					ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
						pillBadge(c, p, lbl, tone)
						ui.Text(c, nonEmptyString(task.Title, task.TaskID)).FontSize(13).FontWeight(600).TextColor(p.Text).Grow(1).SingleLine().TruncateMiddle()
					})
					ui.Row(c).WidthPercent(100).Gap(6).Justify(ui.End).Children(func() {
						if task.Status == "running" || task.Status == "awaiting_approval" || task.Status == "awaiting_input" {
							legacyAgentIconButton(c, p, icons.Close, tr("Cancel"), agentBtnDanger, false, 24, func() { cs.cancelAgentTask(task.TaskID) })
						} else {
							legacyAgentIconButton(c, p, icons.Trash, tr("Remove"), agentBtnSubtle, false, 24, func() { cs.deleteAgentTask(task.TaskID) })
						}
						if task.TaskID == ck.ActiveTaskID {
							pillBadge(c, p, tr("Attached"), badgeSuccess)
						} else {
							legacyAgentIconButton(c, p, 0, tr("Attach"), agentBtnSolidAccent, false, 24, func() { cs.subscribeAgentTask(task.TaskID) })
						}
					})
				})
			}
		})
	})
}

func (cs *controllerSession) renderLegacyAgentFilePreviewPanel(c *ui.Context, p palette, fp uibridge.AgentFilePreviewState) {
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
		ui.Icon(c, icons.SVG(icons.FileCode)).Size(16, 16).TextColor(p.Text)
		ui.Text(c, nonEmptyString(fp.Path, tr("File Preview"))).Font("monospace").FontSize(13).FontWeight(700).TextColor(p.Text).Grow(1).SingleLine().TruncateMiddle()
		if strings.TrimSpace(fp.Content) != "" {
			legacyAgentIconButton(c, p, icons.Copy, tr("Copy"), agentBtnSubtle, false, 26, func() { cs.copyAgentText(fp.Content) })
		}
		legacyAgentIconOnlyButton(c, p, icons.Close, tr("Close"), false, false, 28, cs.closeAgentFilePreview)
	})
	if fp.ErrorText != "" {
		ui.Text(c, fp.ErrorText).FontSize(12).TextColor(p.Danger)
		return
	}
	if fp.Loading {
		tText(c, "Loading file…").FontSize(12).TextColor(p.TextMuted)
		return
	}
	ui.Scroll(c).WidthPercent(100).MaxHeight(460).Children(func() {
		ui.Column(c).WidthPercent(100).Padding(10, 12).Gap(2).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
			lines := strings.Split(fp.Content, "\n")
			start := fp.StartLine
			if start <= 0 {
				start = 1
			}
			for i, ln := range lines {
				ui.Text(c, fmt.Sprintf("%4d  %s", start+i, ln)).Font("monospace").FontSize(12).TextColor(p.Text).Selectable()
			}
		})
	})
}

func (cs *controllerSession) renderLegacyAgentArtifactPanel(c *ui.Context, p palette, art *uibridge.AgentArtifactState) {
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
		ui.Icon(c, icons.SVG(icons.FileImage)).Size(16, 16).TextColor(p.Text)
		ui.Text(c, art.Name).FontSize(14).FontWeight(700).TextColor(p.Text).Grow(1).SingleLine().TruncateMiddle()
		if art.AttachmentID != "" {
			legacyAgentIconButton(c, p, icons.Plus, tr("Attach to Prompt"), agentBtnSolidAccent, false, 28, func() {
				cs.attachSnapshotToPrompt(art.ID)
				cs.closeArtifactPreview()
			})
		}
		legacyAgentIconButton(c, p, icons.Download, tr("Save"), agentBtnSubtle, false, 28, func() { cs.saveArtifactLocal(art.ID) })
		legacyAgentIconOnlyButton(c, p, icons.Close, tr("Close"), false, false, 28, cs.closeArtifactPreview)
	})
	if strings.TrimSpace(art.ErrorText) != "" {
		ui.Text(c, art.ErrorText).FontSize(12).TextColor(p.Danger)
		return
	}
	if art.Loading {
		ui.Text(c, tr("Downloading artifact…")).FontSize(12).TextColor(p.TextMuted)
		return
	}
	if bmp := decodeLegacyArtifactBitmap(art); bmp != nil {
		ui.Box(c).WidthPercent(100).MaxHeight(440).Center().Radius(10).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
			ui.Image(c, bmp).MaxWidthPercent(100).MaxHeight(420).Fit(ui.Contain)
		})
		return
	}
	ui.Text(c, tr("Preview unavailable for this artifact type. Use Save to download locally.")).FontSize(12.5).TextColor(p.TextMuted)
}

func (cs *controllerSession) renderLegacyAgentHandoffPanel(c *ui.Context, p palette, st uibridge.AgentSessionState) {
	note := st.Cockpit.HandoffNote
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
		ui.Icon(c, icons.SVG(icons.ArrowLeftRight)).Size(16, 16).TextColor(p.Text)
		tText(c, "Handoff to Agent").FontSize(15).FontWeight(700).TextColor(p.Text).Grow(1)
		legacyAgentIconOnlyButton(c, p, icons.Close, tr("Close"), false, false, 28, cs.closeAgentHandoffModal)
	})
	tText(c, "Packages current goal, recent summary, Git diff, and errors into a target AI Agent.").FontSize(12).TextColor(p.TextMuted).LineHeight(1.45)
	textInputField(c, p, &note, textInputOptions{
		Placeholder: "Optional handoff note or instruction…", Height: 34,
		OnChange: func() { cs.setAgentHandoffNote(note) },
	})
	ui.Row(c).WidthPercent(100).Gap(8).Wrap().Children(func() {
		count := 0
		for _, opt := range st.Agents {
			item := opt
			if !item.Selectable() || item.ID == st.SelectedAgentID {
				continue
			}
			count++
			legacyAgentIconButton(c, p, icons.Cpu, item.Name, agentBtnSolidAccent, false, 30, func() {
				cs.handoffToAgent(item.ID, note)
			})
		}
		if count == 0 {
			tText(c, "No other enabled AI Agents available for handoff.").FontSize(12).TextColor(p.TextMuted)
		}
	})
}

func (cs *controllerSession) renderLegacyAgentReviewPanel(c *ui.Context, p palette, rev uibridge.AgentReviewState) {
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
		ui.Icon(c, icons.SVG(icons.Shield)).Size(16, 16).TextColor(p.Text)
		tText(c, "Cross-Review").FontSize(15).FontWeight(700).TextColor(p.Text).Grow(1)
		legacyAgentIconButton(c, p, icons.Check, tr("Fix Selected"), agentBtnSolidAccent, len(rev.Findings) == 0, 26, cs.fixSelectedReviewFindings)
		legacyAgentIconOnlyButton(c, p, icons.Close, tr("Close"), false, false, 28, cs.closeAgentCrossReview)
	})
	if rev.ErrorText != "" {
		ui.Text(c, rev.ErrorText).FontSize(12).TextColor(p.Danger)
		return
	}
	if rev.Loading {
		tText(c, "Running adversarial review on current diff…").FontSize(12).TextColor(p.TextMuted)
		return
	}
	if len(rev.Findings) == 0 {
		tText(c, "No review findings reported.").FontSize(13).TextColor(p.TextMuted)
		return
	}
	ui.Scroll(c).WidthPercent(100).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).WidthPercent(100).Gap(8).Children(func() {
			for _, item := range rev.Findings {
				f := item
				variant := agentBtnSubtle
				if f.Selected {
					variant = agentBtnSoftAccent
				}
				legacyAgentIconButton(c, p, icons.Check, fmt.Sprintf("[%s] %s", strings.ToUpper(f.Severity), f.Title), variant, false, 30, func() {
					cs.toggleReviewFinding(f.ID)
				}).WidthPercent(100)
			}
		})
	})
}

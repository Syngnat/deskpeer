package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
)

type agentBtnVariant int

const (
	agentBtnGhost agentBtnVariant = iota
	agentBtnSubtle
	agentBtnSoftAccent
	agentBtnSolidAccent
	agentBtnDanger
)

func legacyAgentIconButton(
	c *ui.Context,
	p palette,
	icon icons.Name,
	label string,
	variant agentBtnVariant,
	disabled bool,
	height float32,
	onClick func(),
) ui.Element {
	if height <= 0 {
		height = 28
	}
	btn := ui.ButtonBase(c).
		Label(label).
		Height(height).
		Padding(0, 10).
		Gap(5).
		Radius(8).
		AlignItems(ui.Center).
		Shrink(0).
		Disabled(disabled)

	bg := ui.Transparent
	border := ui.Transparent
	fg := p.Text
	iconCol := p.TextMuted
	fontWeight := 500

	switch variant {
	case agentBtnGhost:
		fg = p.TextMuted
		iconCol = p.TextMuted
		if !disabled {
			if btn.Pressed() {
				bg = p.SurfacePressed
				fg = p.Text
				iconCol = p.Text
			} else if btn.Hovered() {
				bg = p.SurfaceHover
				fg = p.Text
				iconCol = p.Text
			}
		}
	case agentBtnSubtle:
		bg = p.SurfaceSubtle
		border = p.Border
		fg = p.Text
		iconCol = p.TextMuted
		if !disabled {
			if btn.Pressed() {
				bg = p.SurfacePressed
			} else if btn.Hovered() {
				bg = p.SurfaceHover
				border = p.BorderStrong
			}
		}
	case agentBtnSoftAccent:
		bg = p.AccentSoft
		border = p.AccentSoftBorder
		fg = p.AccentOnSurface
		iconCol = p.AccentOnSurface
		fontWeight = 600
		if !disabled && btn.Hovered() {
			border = p.Accent
		}
	case agentBtnSolidAccent:
		bg = p.Accent
		border = p.AccentBorder
		fg = p.AccentText
		iconCol = p.AccentText
		fontWeight = 600
		if !disabled {
			if btn.Pressed() {
				bg = p.AccentPressed
			} else if btn.Hovered() {
				bg = p.AccentHover
			}
		}
	case agentBtnDanger:
		bg = p.DangerSoft
		border = p.DangerBorder
		fg = p.Danger
		iconCol = p.Danger
		fontWeight = 600
	}

	if disabled {
		btn.Opacity(0.45)
	}
	btn.Background(bg)
	if border != ui.Transparent {
		btn.Border(1, border)
	}
	btn.Children(func() {
		if icon != 0 {
			ui.Icon(c, icons.SVG(icon)).Size(14, 14).TextColor(iconCol)
		}
		if label != "" {
			ui.Text(c, label).FontSize(12).FontWeight(fontWeight).TextColor(fg).SingleLine()
		}
	})
	if btn.Clicked() && !disabled && onClick != nil {
		onClick()
	}
	return btn
}

func legacyAgentIconOnlyButton(
	c *ui.Context,
	p palette,
	icon icons.Name,
	tooltip string,
	active bool,
	disabled bool,
	size float32,
	onClick func(),
) ui.Element {
	if size <= 0 {
		size = 28
	}
	btn := ui.ButtonBase(c).
		Label(tooltip).
		Tooltip(tooltip).
		Width(size).
		Height(size).
		Radius(8).
		Center().
		Shrink(0).
		Disabled(disabled)
	bg := ui.Transparent
	border := ui.Transparent
	fg := p.TextMuted
	if active {
		bg = p.AccentSoft
		border = p.AccentSoftBorder
		fg = p.AccentOnSurface
	} else if !disabled {
		if btn.Pressed() {
			bg = p.SurfacePressed
			fg = p.Text
		} else if btn.Hovered() {
			bg = p.SurfaceHover
			fg = p.Text
		}
	}
	if disabled {
		btn.Opacity(0.45)
	}
	btn.Background(bg)
	if border != ui.Transparent {
		btn.Border(1, border)
	}
	btn.Children(func() {
		ui.Icon(c, icons.SVG(icon)).Size(14, 14).TextColor(fg)
	})
	if btn.Clicked() && !disabled && onClick != nil {
		onClick()
	}
	return btn
}

func (cs *controllerSession) renderLegacyAgentHeaderCard(c *ui.Context, p palette, st uibridge.AgentSessionState) {
	ui.Column(c).WidthPercent(100).Radius(12).Background(p.CardBG).Border(1, p.Border).Clip().Shrink(0).Children(func() {
		// Row 1: Agent switcher + Workspace selector + Mode segmented + History / New Chat
		ui.Row(c).WidthPercent(100).Height(44).Padding(0, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			var selectable []uibridge.AgentOption
			var unavailable []uibridge.AgentOption
			for _, item := range st.Agents {
				if item.Selectable() {
					selectable = append(selectable, item)
				} else {
					unavailable = append(unavailable, item)
				}
			}

			ui.ScrollHorizontal(c).Shrink(1).MinWidth(0).Height(30).Scrollbars(false).Children(func() {
				ui.Row(c).Gap(5).AlignItems(ui.Center).Height(30).Children(func() {
					for _, item := range selectable {
						opt := item
						selected := opt.ID == st.SelectedAgentID
						c.Key("legacy-agent-" + opt.ID)
						variant := agentBtnSubtle
						if selected {
							variant = agentBtnSolidAccent
						}
						legacyAgentIconButton(c, p, icons.Cpu, opt.Name, variant, false, 28, func() {
							cs.selectAgent(opt.ID)
						})
					}
					if len(unavailable) > 0 && len(selectable) > 0 {
						summary := legacyUnavailableAgentsSummary(st.Agents)
						ui.Row(c).Height(26).Padding(0, 8).Radius(999).Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Shrink(0).Tooltip(summary).Children(func() {
							ui.Text(c, trf("Other %d unavailable", len(unavailable))).FontSize(12).TextColor(p.TextMuted).SingleLine()
						})
					} else if len(selectable) == 0 && len(unavailable) > 0 {
						for _, item := range unavailable {
							opt := item
							c.Key("legacy-agent-" + opt.ID)
							lbl := opt.Name + " · " + tr("Unavailable")
							if opt.Disabled {
								lbl = opt.Name + " · " + tr("Disabled")
							}
							legacyAgentIconButton(c, p, icons.Cpu, lbl, agentBtnSubtle, true, 28, nil).Tooltip(legacyAgentOptionReason(opt))
						}
					}
				})
			})

			ui.Box(c).Width(1).Height(18).Background(p.Border).Shrink(0)

			cwdVariant := agentBtnSubtle
			if st.DirPickerOpen {
				cwdVariant = agentBtnSoftAccent
			}
			legacyAgentIconButton(c, p, icons.Folder, formatAgentCwdShort(st.CurrentCwd), cwdVariant, false, 28, cs.toggleAgentDirPicker).
				Tooltip(nonEmptyString(st.CurrentCwd, tr("Select workspace")))
			legacyAgentIconOnlyButton(c, p, icons.Refresh, tr("Refresh catalog"), false, false, 28, cs.refreshAgentCatalog)

			ui.Box(c).Grow(1).MinWidth(8)

			modeIdx := st.ViewMode
			if craftedSegmented(c, p, &modeIdx, tr("Agent view mode"), "Chat Stream", "Raw CLI Terminal") {
				cs.switchAgentViewMode(modeIdx)
			}

			histVariant := agentBtnGhost
			if st.HistoryOpen {
				histVariant = agentBtnSoftAccent
			}
			histLbl := tr("History")
			histCount := uibridge.FilterAgentHistory(st.RecentSessions, st.SelectedAgentID, st.CurrentCwd, true, "", "").AllCount
			if histCount > 0 {
				histLbl = fmt.Sprintf("%s (%d)", histLbl, histCount)
			}
			legacyAgentIconButton(c, p, icons.Clock, histLbl, histVariant, false, 28, cs.toggleAgentHistory)
			legacyAgentIconButton(c, p, icons.Plus, tr("New Chat"), agentBtnSubtle, false, 28, cs.startNewAgentChat)
		})

		if st.ViewMode == 0 {
			ui.Box(c).Height(1).WidthPercent(100).Background(p.Border)
			cs.renderLegacyAgentCockpitBar(c, p, st)
		}
	})
}

func legacyAgentOptionReason(item uibridge.AgentOption) string {
	if reason := strings.TrimSpace(item.StatusReason); reason != "" {
		return reason
	}
	if item.Disabled {
		return tr("Disabled in host settings")
	}
	if !item.Available {
		return tr("Not found in PATH")
	}
	return ""
}

func (cs *controllerSession) renderLegacyAgentCockpitBar(c *ui.Context, p palette, st uibridge.AgentSessionState) {
	ck := st.Cockpit
	tasksLbl := tr("Tasks")
	if len(ck.Tasks) > 0 {
		tasksLbl = fmt.Sprintf("%s (%d)", tasksLbl, len(ck.Tasks))
	}
	diffLbl := tr("Diff")
	if ck.Diff.TotalFiles > 0 {
		diffLbl = fmt.Sprintf("%s (%d)", diffLbl, ck.Diff.TotalFiles)
	}
	policyLbl := uibridge.FormatApprovalPolicyLabel(ck.ApprovalPolicy, tr)
	nextPolicy := "safe_auto"
	switch ck.ApprovalPolicy {
	case "safe_auto":
		nextPolicy = "strict"
	case "strict":
		nextPolicy = "balanced"
	}

	ui.Row(c).WidthPercent(100).Height(38).Padding(0, 12).Gap(4).AlignItems(ui.Center).Background(p.SurfaceSubtle).Shrink(0).Children(func() {
		tasksVar := agentBtnGhost
		if ck.TasksOpen {
			tasksVar = agentBtnSoftAccent
		}
		legacyAgentIconButton(c, p, icons.ListChecks, tasksLbl, tasksVar, false, 26, cs.toggleAgentTasksDrawer)

		diffVar := agentBtnGhost
		if ck.Diff.Open {
			diffVar = agentBtnSoftAccent
		}
		legacyAgentIconButton(c, p, icons.GitDiff, diffLbl, diffVar, st.CurrentCwd == "", 26, cs.openAgentDiffDrawer)

		reviewVar := agentBtnGhost
		if ck.Review.Open {
			reviewVar = agentBtnSoftAccent
		}
		legacyAgentIconButton(c, p, icons.Shield, tr("Cross-Review"), reviewVar, st.CurrentCwd == "", 26, func() {
			cs.runAgentCrossReview("")
		})

		handoffVar := agentBtnGhost
		if ck.HandoffOpen {
			handoffVar = agentBtnSoftAccent
		}
		legacyAgentIconButton(c, p, icons.ArrowLeftRight, tr("Handoff"), handoffVar, false, 26, cs.openAgentHandoffModal)

		ui.Box(c).Width(1).Height(16).Background(p.Border).Shrink(0)

		policyVar := agentBtnGhost
		if ck.ApprovalPolicy == "strict" {
			policyVar = agentBtnSoftAccent
		}
		legacyAgentIconButton(c, p, icons.Shield, tr("Safety")+": "+policyLbl, policyVar, false, 26, func() {
			cs.selectApprovalPolicy(nextPolicy)
		})

		if st.PtyAlive && st.ViewMode == 0 {
			legacyAgentIconButton(c, p, icons.Terminal, tr("Terminal running"), agentBtnSoftAccent, false, 26, func() {
				cs.switchAgentViewMode(1)
			})
		}

		if ck.CanEscalate {
			ui.Box(c).Grow(1).MinWidth(8)
			legacyAgentIconButton(c, p, icons.Monitor, tr("Desktop"), agentBtnGhost, false, 26, func() {
				cs.escalateAgentSession("desktop")
			}).Tooltip(tr("Open Desktop View"))
			legacyAgentIconButton(c, p, icons.Folder, tr("Files"), agentBtnGhost, false, 26, func() {
				cs.escalateAgentSession("files")
			}).Tooltip(tr("Browse Workspace Files"))
			legacyAgentIconButton(c, p, icons.Terminal, tr("Shell"), agentBtnGhost, false, 26, func() {
				cs.escalateAgentSession("shell")
			}).Tooltip(tr("Open Shell in Workspace"))
		}
	})
}

func (cs *controllerSession) renderLegacyAgentWelcomeHero(c *ui.Context, p palette, st uibridge.AgentSessionState) {
	var opt uibridge.AgentOption
	var hasOpt bool
	for _, item := range st.Agents {
		if item.ID == st.SelectedAgentID {
			opt = item
			hasOpt = true
			break
		}
	}
	title := tr("Remote Agent CLI")
	if hasOpt && opt.Selectable() && st.CurrentCwd != "" {
		title = fmt.Sprintf("%s · %s", opt.Name, tr("Ready"))
	} else if hasOpt && opt.Name != "" {
		title = opt.Name
	}
	canRun := (!hasOpt || opt.Selectable()) && st.SelectedAgentID != "" && st.CurrentCwd != "" && !st.Running

	ui.Column(c).WidthPercent(100).Padding(48, 16, 24, 16).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Width(560).MaxWidthPercent(100).Padding(24, 26).Gap(14).Radius(14).
			Background(p.CardBG).Border(1, p.Border).Shadow(0, 4, 16, 0, p.CardShadow).Children(func() {
			ui.Row(c).WidthPercent(100).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Width(40).Height(40).Radius(11).Background(p.AccentSoft).Border(1, p.AccentSoftBorder).Center().Shrink(0).Children(func() {
					ui.Icon(c, icons.SVG(icons.Cpu)).Size(20, 20).TextColor(p.AccentOnSurface)
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					ui.Text(c, title).FontSize(16).FontWeight(700).TextColor(p.Text).SingleLine().TruncateMiddle()
					ui.Text(c, tr("Send a prompt to inspect code, edit files, or run tasks inside the allowed workspace. No screen video or free shell is active.")).
						FontSize(12).LineHeight(1.45).TextColor(p.TextMuted)
				})
			})

			if strings.TrimSpace(st.CurrentCwd) != "" {
				btn := ui.ButtonBase(c).Label(st.CurrentCwd).WidthPercent(100).Padding(8, 12).Gap(8).Radius(9).AlignItems(ui.Center).
					Background(p.SurfaceSubtle).Border(1, p.Border)
				if btn.Hovered() {
					btn.Background(p.SurfaceHover)
				}
				btn.Children(func() {
					ui.Icon(c, icons.SVG(icons.Folder)).Size(14, 14).TextColor(p.TextMuted)
					ui.Text(c, st.CurrentCwd).Font("monospace").FontSize(12).TextColor(p.Text).Grow(1).SingleLine().TruncateMiddle()
					ui.Icon(c, icons.SVG(icons.ChevronDown)).Size(14, 14).TextColor(p.TextMuted)
				})
				if btn.Clicked() {
					cs.toggleAgentDirPicker()
				}
			}

			ui.Column(c).WidthPercent(100).Gap(8).Children(func() {
				ui.Text(c, tr("Quick prompts")).FontSize(12).FontWeight(600).TextColor(p.TextMuted)
				ui.Row(c).WidthPercent(100).Gap(8).Wrap().Children(func() {
					legacyAgentIconButton(c, p, icons.GitDiff, tr("Inspect Git changes"), agentBtnSubtle, !canRun, 30, func() {
						cs.openAgentDiffDrawer()
					})
					legacyAgentIconButton(c, p, icons.Terminal, tr("Run project tests"), agentBtnSubtle, !canRun, 30, func() {
						cs.submitAgentDraft("/test")
					})
					legacyAgentIconButton(c, p, icons.FileCode, tr("Summarize this project"), agentBtnSubtle, !canRun, 30, func() {
						cs.submitAgentDraft(tr("Please summarize the current project structure and recent changes."))
					})
				})
			})
		})
	})
}

func (cs *controllerSession) renderLegacyAgentEmptyReplyNotice(c *ui.Context, p palette, st uibridge.AgentSessionState, m uibridge.AgentChatMessageState) {
	msgText := tr("Turn completed with no text output.")
	bg := p.SurfaceSubtle
	border := p.Border
	fg := p.TextMuted
	if !st.Cockpit.SupportsTasks {
		msgText = tr("No text reply received — the remote host is running an older DeskPeer version that does not parse this CLI's streaming output yet. Update DeskPeer on the remote host or switch to Raw CLI Terminal.")
		bg = p.WarningSoft
		border = p.WarningBorder
		fg = p.Warning
	}
	ui.Column(c).WidthPercent(100).Padding(10, 12).Gap(8).Radius(8).Background(bg).Border(1, border).Children(func() {
		ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Start).Children(func() {
			ui.Icon(c, icons.SVG(icons.Alert)).Size(15, 15).TextColor(fg)
			ui.Text(c, msgText).FontSize(12).LineHeight(1.45).TextColor(fg).Grow(1)
		})
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			if !st.Cockpit.SupportsTasks {
				legacyAgentIconButton(c, p, icons.Terminal, tr("Switch to Raw Terminal"), agentBtnSoftAccent, false, 26, func() {
					cs.switchAgentViewMode(1)
				})
			}
			legacyAgentIconButton(c, p, icons.Refresh, tr("Retry"), agentBtnSubtle, false, 26, func() {
				cs.retryAgentMessage(m.ID)
			})
		})
	})
}

func (cs *controllerSession) renderLegacyAgentGroupedTools(c *ui.Context, p palette, m uibridge.AgentChatMessageState) {
	if len(m.Tools) == 0 {
		return
	}
	if len(m.Tools) == 1 {
		cs.renderLegacyAgentToolCard(c, p, m.ID, m.Tools[0])
		return
	}
	summary := uibridge.SummarizeToolsHeader(m.Tools, tr)
	chev := icons.ChevronRight
	if m.ToolsExpanded {
		chev = icons.ChevronDown
	}
	btn := ui.ButtonBase(c).
		Key("legacy-toolgrp-"+m.ID).
		Label(summary).
		WidthPercent(100).
		Padding(7, 10).
		Gap(8).
		Radius(8).
		AlignItems(ui.Center).
		Background(p.SurfaceSubtle).
		Border(1, p.Border)
	if btn.Hovered() {
		btn.Background(p.SurfaceHover)
	}
	btn.Children(func() {
		ui.Icon(c, icons.SVG(icons.Terminal)).Size(14, 14).TextColor(p.TextMuted)
		ui.Text(c, summary).FontSize(12).FontWeight(600).TextColor(p.Text).Grow(1).SingleLine().TruncateMiddle()
		ui.Icon(c, icons.SVG(chev)).Size(14, 14).TextColor(p.TextMuted)
	})
	if btn.Clicked() {
		cs.toggleAgentToolsGroup(m.ID)
	}
	if m.ToolsExpanded {
		for _, tool := range m.Tools {
			cs.renderLegacyAgentToolCard(c, p, m.ID, tool)
		}
	}
}

func (cs *controllerSession) renderLegacyAgentMessageExtras(c *ui.Context, p palette, m uibridge.AgentChatMessageState) {
	if refs := uibridge.ExtractFileRefs(m.Text); len(refs) > 0 {
		ui.Row(c).WidthPercent(100).Gap(6).Wrap().Children(func() {
			for _, ref := range refs {
				r := ref
				legacyAgentIconButton(c, p, icons.FileCode, r.Label, agentBtnSubtle, false, 24, func() {
					cs.openAgentFilePreview(r.Path, r.Line)
				})
			}
		})
	}
	if m.Approval != nil {
		ap := m.Approval
		tone := badgeAccent
		bg := p.WarningSoft
		border := p.WarningBorder
		if ap.Risk == "high" {
			tone = badgeDanger
			bg = p.DangerSoft
			border = p.DangerBorder
		}
		ui.Column(c).Key("legacy-ap-"+ap.ID).WidthPercent(100).Padding(10, 12).Gap(8).Radius(10).Background(bg).Border(1, border).Children(func() {
			ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
				pillBadge(c, p, nonEmptyString(strings.ToUpper(ap.Risk), "SAFETY"), tone)
				ui.Text(c, ap.Title).FontSize(13).FontWeight(700).TextColor(p.Text).Grow(1)
			})
			if strings.TrimSpace(ap.Detail) != "" {
				ui.Box(c).WidthPercent(100).Padding(6, 10).Radius(6).Background(p.CardBG).Border(1, p.Border).Children(func() {
					ui.Text(c, ap.Detail).Font("monospace").FontSize(12).TextColor(p.Text).Selectable()
				})
			}
			if ap.Decision == "" {
				ui.Row(c).Gap(8).Wrap().Children(func() {
					legacyAgentIconButton(c, p, icons.Check, tr("Approve Once"), agentBtnSolidAccent, false, 28, func() {
						cs.submitApprovalDecision(ap.TaskID, ap.RunID, ap.ID, "allow_once")
					})
					legacyAgentIconButton(c, p, icons.Shield, tr("Allow This Session"), agentBtnSubtle, false, 28, func() {
						cs.submitApprovalDecision(ap.TaskID, ap.RunID, ap.ID, "allow_session")
					})
					legacyAgentIconButton(c, p, icons.Close, tr("Reject"), agentBtnDanger, false, 28, func() {
						cs.submitApprovalDecision(ap.TaskID, ap.RunID, ap.ID, "deny")
					})
				})
			} else {
				pillBadge(c, p, ap.Decision, badgeNeutral)
			}
		})
	}
	for _, art := range m.Artifacts {
		a := art
		ic := icons.File
		if a.IsImage {
			ic = icons.FileImage
		}
		ui.Row(c).Key("legacy-art-"+a.ID).WidthPercent(100).Padding(7, 10).Gap(8).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.SVG(ic)).Size(14, 14).TextColor(p.TextMuted)
			ui.Text(c, a.Name).FontSize(12).TextColor(p.Text).Grow(1).SingleLine().TruncateMiddle()
			legacyAgentIconButton(c, p, 0, tr("Preview"), agentBtnSubtle, false, 24, func() { cs.openArtifactPreview(a.ID) })
			legacyAgentIconButton(c, p, icons.Download, tr("Save"), agentBtnSubtle, false, 24, func() { cs.saveArtifactLocal(a.ID) })
		})
	}
	if strings.TrimSpace(m.CheckpointID) != "" || m.ChangedFiles > 0 {
		ui.Row(c).WidthPercent(100).Padding(7, 10).Gap(8).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.SVG(icons.GitDiff)).Size(14, 14).TextColor(p.Success)
			lbl := tr("Checkpoint saved")
			if m.ChangedFiles > 0 {
				lbl = fmt.Sprintf(tr("%d files changed (+%d / -%d)"), m.ChangedFiles, m.Additions, m.Deletions)
			}
			ui.Text(c, lbl).FontSize(12).TextColor(p.TextMuted).Grow(1)
			if m.ChangedFiles > 0 {
				legacyAgentIconButton(c, p, 0, tr("View Diff"), agentBtnSubtle, false, 24, cs.openAgentDiffDrawer)
			}
			if strings.TrimSpace(m.CheckpointID) != "" {
				legacyAgentIconButton(c, p, icons.RotateCcw, tr("Undo Turn"), agentBtnSubtle, false, 24, func() {
					cs.rollbackAgentCheckpoint(m.CheckpointID)
				})
			}
		})
	}
	if m.EscalateHint != nil && strings.TrimSpace(m.EscalateHint.Target) != "" {
		h := m.EscalateHint
		lbl := tr("Open Desktop View")
		ic := icons.Monitor
		if h.Target == "files" {
			lbl = tr("Browse Workspace Files")
			ic = icons.Folder
		} else if h.Target == "shell" {
			lbl = tr("Open Shell in Workspace")
			ic = icons.Terminal
		}
		legacyAgentIconButton(c, p, ic, lbl, agentBtnSoftAccent, false, 26, func() {
			cs.escalateAgentSession(h.Target)
		})
	}
}

func (cs *controllerSession) renderLegacyAgentComposerExtras(c *ui.Context, p palette, st uibridge.AgentSessionState) {
	ck := st.Cockpit
	if ck.LatestSnapshot != nil {
		snap := ck.LatestSnapshot
		ui.Row(c).Key("legacy-agent-snap-banner").WidthPercent(100).Padding(7, 10).Gap(8).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Icon(c, icons.SVG(icons.Camera)).Size(14, 14).TextColor(p.Success)
			ui.Text(c, snap.Name).FontSize(12).FontWeight(600).TextColor(p.Text).Grow(1).SingleLine().TruncateMiddle()
			legacyAgentIconButton(c, p, 0, tr("Preview"), agentBtnSubtle, false, 24, func() { cs.openArtifactPreview(snap.ID) })
			if snap.AttachmentID != "" {
				legacyAgentIconButton(c, p, icons.Plus, tr("Attach to Prompt"), agentBtnSolidAccent, false, 24, func() { cs.attachSnapshotToPrompt(snap.ID) })
			}
		})
	}
	if ck.SlashMenuOpen && len(ck.SlashCommands) > 0 {
		ui.Column(c).Key("legacy-agent-slash-menu").WidthPercent(100).Padding(8, 10).Gap(4).Radius(9).Background(p.SurfaceSubtle).Border(1, p.Border).Shrink(0).Children(func() {
			ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, tr("Commands")).FontSize(12).FontWeight(600).TextColor(p.TextMuted).Grow(1)
				ui.Text(c, tr("Tab to complete · Esc to dismiss")).FontSize(11).TextColor(p.TextMuted)
			})
			ui.Scroll(c).WidthPercent(100).MaxHeight(200).KeepScrollbars(true).ScrollbarStyle(p.scrollbarStyle(false)).Children(func() {
				ui.Column(c).WidthPercent(100).Gap(4).Children(func() {
					for _, cmd := range ck.SlashCommands {
						item := cmd
						ui.Row(c).Key("legacy-slash-"+item.Command).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
							legacyAgentIconButton(c, p, 0, item.Command, agentBtnSoftAccent, false, 24, func() { cs.selectAgentSlashCommand(item.Command) })
							ui.Text(c, item.Description).FontSize(12).TextColor(p.TextMuted).Grow(1).SingleLine().TruncateMiddle()
							if item.Scope == "cli" {
								pillBadge(c, p, "CLI", badgeAccent)
							} else {
								pillBadge(c, p, "DeskPeer", badgeNeutral)
							}
						})
					}
				})
			})
		})
	}
	if ck.AtMenuOpen {
		ui.Column(c).Key("legacy-agent-at-menu").WidthPercent(100).Padding(8, 10).Gap(4).Radius(9).Background(p.SurfaceSubtle).Border(1, p.Border).Shrink(0).Children(func() {
			ui.Text(c, tr("Workspace files")).FontSize(12).FontWeight(600).TextColor(p.TextMuted)
			if len(ck.AtMatches) == 0 {
				tText(c, "No matching files in workspace.").FontSize(12).TextColor(p.TextMuted)
				return
			}
			ui.Scroll(c).WidthPercent(100).MaxHeight(160).KeepScrollbars(true).ScrollbarStyle(p.scrollbarStyle(false)).Children(func() {
				ui.Column(c).WidthPercent(100).Gap(4).Children(func() {
					for _, m := range ck.AtMatches {
						match := m
						ui.Row(c).Key("legacy-at-"+match.Path).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Icon(c, icons.SVG(icons.FileCode)).Size(13, 13).TextColor(p.TextMuted)
							ui.Text(c, match.Path).Font("monospace").FontSize(12).TextColor(p.Text).Grow(1).SingleLine().TruncateMiddle()
							legacyAgentIconButton(c, p, 0, tr("Select"), agentBtnSubtle, false, 24, func() { cs.selectAgentAtFile(match.Path) })
						})
					}
				})
			})
		})
	}
}

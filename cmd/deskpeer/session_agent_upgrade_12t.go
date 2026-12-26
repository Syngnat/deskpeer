package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
)

func (cs *controllerSession) upgradeActions12T() uibridge.AgentUpgradeActions {
	if cs == nil || cs.app == nil {
		return uibridge.AgentUpgradeActions{}
	}
	return cs.app.buildAgentUpgradeActions(cs)
}

func (cs *controllerSession) renderLegacyAgentHeaderUpgradeButtons(c *ui.Context, p palette, st uibridge.AgentSessionState) {
	up := st.Cockpit.Upgrade
	uAct := cs.upgradeActions12T()

	if up.CanManageAgents {
		legacyAgentIconOnlyButton(c, p, icons.Sliders, tr("Manage Host AI Agents"), up.ManageOpen, false, 28, uAct.OpenManager)
	}
	legacyAgentIconOnlyButton(c, p, icons.GitDiff, tr("Multi-Agent Arena"), up.ArenaOpen, false, 28, uAct.OpenArena)
	legacyAgentIconOnlyButton(c, p, icons.FileCode, tr("Workspace Context"), up.ContextOpen, false, 28, uAct.OpenContext)
	if len(st.Messages) > 0 {
		legacyAgentIconOnlyButton(c, p, icons.Download, tr("Export Markdown"), false, false, 28, uAct.ExportMarkdown)
	}
}

func (cs *controllerSession) renderLegacyAgentWorktreeToggle(c *ui.Context, p palette, st uibridge.AgentSessionState) {
	up := st.Cockpit.Upgrade
	uAct := cs.upgradeActions12T()
	variant := agentBtnSubtle
	if up.UseWorktree {
		variant = agentBtnSolidAccent
	}
	legacyAgentIconButton(c, p, icons.GitDiff, tr("Worktree"), variant, false, 26, func() {
		if uAct.ToggleUseWorktree != nil {
			uAct.ToggleUseWorktree(!up.UseWorktree)
		}
	}).Tooltip(tr("Run in isolated Git worktree"))
}

func (cs *controllerSession) renderLegacyAgentQueueStrip(c *ui.Context, p palette, st uibridge.AgentSessionState) {
	up := st.Cockpit.Upgrade
	if len(up.Queue) == 0 && !up.SteerPending {
		return
	}
	uAct := cs.upgradeActions12T()
	ui.Column(c).Key("legacy-agent-queue-strip").WidthPercent(100).Padding(8, 10).Gap(5).Radius(9).
		Background(p.SurfaceSubtle).Border(1, p.Border).Shrink(0).Children(func() {
		ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
			title := fmt.Sprintf("%s (%d)", tr("Queued messages"), len(up.Queue))
			if up.SteerPending {
				title = tr("Steering next turn…")
			}
			ui.Text(c, title).FontSize(12).FontWeight(600).TextColor(p.Text).Grow(1)
			legacyAgentIconButton(c, p, 0, tr("Clear"), agentBtnSubtle, false, 22, uAct.ClearQueue)
		})
		for idx, item := range up.Queue {
			i := idx
			txt := item
			ui.Row(c).Key(fmt.Sprintf("legacy-q-%d", i)).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
				pillBadge(c, p, fmt.Sprintf("#%d", i+1), badgeAccent)
				ui.Text(c, txt).FontSize(12).TextColor(p.TextMuted).Grow(1).SingleLine().TruncateMiddle()
				legacyAgentIconOnlyButton(c, p, icons.Close, tr("Remove"), false, false, 20, func() {
					if uAct.RemoveQueued != nil {
						uAct.RemoveQueued(i)
					}
				})
			})
		}
	})
}

func (cs *controllerSession) renderLegacyAgentGitLoopBar(c *ui.Context, p palette, st uibridge.AgentSessionState) {
	up := st.Cockpit.Upgrade
	uAct := cs.upgradeActions12T()
	commitDraft := up.CommitDraft
	branchDraft := up.BranchDraft

	ui.Column(c).Key("legacy-git-loop-bar").WidthPercent(100).Padding(10, 12).Gap(8).Radius(10).
		Background(p.SurfaceSubtle).Border(1, p.Border).Shrink(0).Children(func() {
		ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr("Git Actions")).FontSize(12).FontWeight(650).TextColor(p.Text).Grow(1)
			if up.GitStatus != nil && up.GitStatus.IsGitRepo && len(up.GitStatus.StagedFiles) > 0 {
				pillBadge(c, p, fmt.Sprintf("%d %s", len(up.GitStatus.StagedFiles), tr("staged")), badgeSuccess)
			}
			legacyAgentIconButton(c, p, 0, tr("Stage all"), agentBtnSubtle, up.GitBusy, 24, func() {
				if uAct.StageGitFile != nil {
					uAct.StageGitFile("", true)
				}
			})
			legacyAgentIconButton(c, p, 0, tr("Unstage all"), agentBtnSubtle, up.GitBusy, 24, func() {
				if uAct.StageGitFile != nil {
					uAct.StageGitFile("", false)
				}
			})
		})

		if up.GitError != "" {
			ui.Text(c, up.GitError).FontSize(12).TextColor(p.Danger)
		} else if up.GitStatusMsg != "" {
			ui.Text(c, up.GitStatusMsg).FontSize(12).TextColor(p.Success)
		}

		ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
			textInputField(c, p, &commitDraft, textInputOptions{
				Placeholder: "Commit message…",
				Height:      30,
				OnChange:    func() { uAct.SetCommitDraft(commitDraft) },
			}).Grow(1)
			legacyAgentIconButton(c, p, icons.Check, tr("Commit"), agentBtnSolidAccent, up.GitBusy || strings.TrimSpace(commitDraft) == "", 30, uAct.SubmitGitCommit)
		})

		ui.Row(c).WidthPercent(100).Gap(6).AlignItems(ui.Center).Children(func() {
			textInputField(c, p, &branchDraft, textInputOptions{
				Placeholder: "Branch name…",
				Height:      30,
				OnChange:    func() { uAct.SetBranchDraft(branchDraft) },
			}).Grow(1)
			legacyAgentIconButton(c, p, 0, tr("Switch branch"), agentBtnSubtle, up.GitBusy || strings.TrimSpace(branchDraft) == "", 30, func() {
				if uAct.SubmitGitCheckout != nil {
					uAct.SubmitGitCheckout(branchDraft, false)
				}
			})
			legacyAgentIconButton(c, p, icons.Plus, tr("New branch"), agentBtnSubtle, up.GitBusy || strings.TrimSpace(branchDraft) == "", 30, func() {
				if uAct.SubmitGitCheckout != nil {
					uAct.SubmitGitCheckout(branchDraft, true)
				}
			})
		})
	})
}

func (cs *controllerSession) renderLegacyAgentUpgradeModals(c *ui.Context, p palette, st uibridge.AgentSessionState) bool {
	up := st.Cockpit.Upgrade
	uAct := cs.upgradeActions12T()
	if up.ManageOpen {
		renderLegacyCenteredModal(c, p, 640, uAct.CloseManager, func() {
			cs.renderLegacyAgentManageModalBody(c, p, st, up, uAct)
		})
		return true
	}
	if up.ArenaOpen {
		renderLegacyCenteredModal(c, p, 640, uAct.CloseArena, func() {
			cs.renderLegacyAgentArenaModalBody(c, p, st, up, uAct)
		})
		return true
	}
	if up.ContextOpen {
		renderLegacySideDrawer(c, p, 440, uAct.CloseContext, func() {
			cs.renderLegacyAgentContextDrawerBody(c, p, up, uAct)
		})
		return true
	}
	return false
}

func (cs *controllerSession) renderLegacyAgentManageModalBody(
	c *ui.Context,
	p palette,
	st uibridge.AgentSessionState,
	up uibridge.AgentUpgradeState,
	uAct uibridge.AgentUpgradeActions,
) {
	ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tr("Manage Host AI Agents")).FontSize(15).FontWeight(700).TextColor(p.Text).Grow(1)
		legacyAgentIconButton(c, p, icons.Refresh, tr("Re-detect"), agentBtnSubtle, up.ManageBusy, 28, uAct.RemoteRedetect)
		addLbl := tr("Add custom Agent")
		if up.ManageAddOpen {
			addLbl = tr("Cancel")
		}
		legacyAgentIconButton(c, p, icons.Plus, addLbl, agentBtnSubtle, false, 28, func() {
			uAct.SetManageAddOpen(!up.ManageAddOpen)
		})
		legacyAgentIconOnlyButton(c, p, icons.Close, tr("Close"), false, false, 28, uAct.CloseManager)
	})
	if up.ManageError != "" {
		ui.Text(c, up.ManageError).FontSize(12).TextColor(p.Danger)
	} else if up.ManageStatus != "" {
		ui.Text(c, up.ManageStatus).FontSize(12).TextColor(p.Success)
	}

	guestOn := up.AllowExternalGuest
	compactToggleRowDisabled(c, p, tr("Allow external guest access"), tr("Allow approved external guests to use Remote AI Agent on this host."), &guestOn, up.ManageBusy, uAct.RemoteSetExternalGuest)

	if up.ManageAddOpen {
		dName := up.ManageDraftName
		dBin := up.ManageDraftBinary
		dArgs := up.ManageDraftArgs
		modeIdx := up.ManageDraftMode
		ui.Column(c).WidthPercent(100).Padding(10, 12).Gap(8).Radius(10).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
			ui.Row(c).WidthPercent(100).Gap(8).Children(func() {
				textInputField(c, p, &dName, textInputOptions{Placeholder: "My ACP Agent", Height: 30, OnChange: func() { uAct.SetManageDraftName(dName) }}).Grow(1)
				textInputField(c, p, &dBin, textInputOptions{Placeholder: "/usr/local/bin/agent", Height: 30, OnChange: func() { uAct.SetManageDraftBinary(dBin) }}).Grow(2)
			})
			if craftedSegmented(c, p, &modeIdx, tr("Execution mode"), "ACP", tr("Prompt flag"), tr("PTY only")) {
				uAct.SetManageDraftMode(modeIdx)
			}
			textInputField(c, p, &dArgs, textInputOptions{Placeholder: "acp --stdio", Height: 30, OnChange: func() { uAct.SetManageDraftArgs(dArgs) }})
			ui.Row(c).WidthPercent(100).Justify(ui.End).Children(func() {
				legacyAgentIconButton(c, p, icons.Check, tr("Save"), agentBtnSolidAccent, up.ManageBusy, 28, uAct.SubmitManageAddCustom)
			})
		})
	}

	var installed, missing []uibridge.AgentOption
	for _, opt := range st.Agents {
		if opt.Available || opt.Custom {
			installed = append(installed, opt)
		} else {
			missing = append(missing, opt)
		}
	}
	ui.Scroll(c).WidthPercent(100).MaxHeight(340).Children(func() {
		ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
			renderRow := func(item uibridge.AgentOption) {
				en := !item.Disabled && item.Available
				ui.Row(c).Key("legacy-mgr-" + item.ID).WidthPercent(100).Padding(8, 10).Gap(8).Radius(8).
					Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Text(c, item.Name).FontSize(13).FontWeight(600).TextColor(p.Text).SingleLine()
							if item.SupportsACP {
								pillBadge(c, p, "ACP", badgeAccent)
							}
							if item.Custom {
								pillBadge(c, p, tr("Custom"), badgeNeutral)
							}
						})
						sub := item.Version
						if !item.Available {
							sub = nonEmptyString(item.InstallHint, tr("Not found in PATH"))
						}
						ui.Text(c, sub).Font("monospace").FontSize(12).TextColor(p.TextMuted).SingleLine().TruncateMiddle()
					})
					if item.Custom {
						legacyAgentIconOnlyButton(c, p, icons.Trash, tr("Remove"), false, up.ManageBusy, 26, func() {
							uAct.RemoteRemoveCustom(item.ID)
						})
					}
					compactToggleSwitch(c, p, item.Name, en, up.ManageBusy || (!item.Available && !item.Custom), func(next bool) {
						uAct.RemoteToggleAgent(item.ID, next)
					})
				})
			}
			for _, opt := range installed {
				renderRow(opt)
			}
			if len(missing) > 0 {
				legacyAgentIconButton(c, p, 0, fmt.Sprintf("%s (%d)", tr("Not installed"), len(missing)), agentBtnSubtle, false, 26, uAct.ToggleShowUnavail)
				if up.ManageShowUnavail {
					for _, opt := range missing {
						renderRow(opt)
					}
				}
			}
		})
	})
}

func (cs *controllerSession) renderLegacyAgentArenaModalBody(
	c *ui.Context,
	p palette,
	st uibridge.AgentSessionState,
	up uibridge.AgentUpgradeState,
	uAct uibridge.AgentUpgradeActions,
) {
	arenaPrompt := up.ArenaPrompt
	ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tr("Multi-Agent Arena")).FontSize(15).FontWeight(700).TextColor(p.Text).Grow(1)
		legacyAgentIconButton(c, p, icons.Refresh, tr("Refresh"), agentBtnSubtle, false, 28, uAct.RefreshWorktrees)
		legacyAgentIconOnlyButton(c, p, icons.Close, tr("Close"), false, false, 28, uAct.CloseArena)
	})
	ui.Text(c, tr("Dispatch the same prompt to 2-4 AI Agents in isolated Git worktrees, compare diffs, and apply the winner with one click.")).
		FontSize(12).TextColor(p.TextMuted)
	if up.ArenaError != "" {
		ui.Text(c, up.ArenaError).FontSize(12).TextColor(p.Danger)
	} else if up.ArenaStatus != "" {
		ui.Text(c, up.ArenaStatus).FontSize(12).TextColor(p.Success)
	}
	ui.Row(c).WidthPercent(100).Gap(6).Wrap().Children(func() {
		for _, opt := range st.Agents {
			if !opt.Selectable() {
				continue
			}
			item := opt
			vr := agentBtnSubtle
			if up.ArenaSelected[item.ID] {
				vr = agentBtnSolidAccent
			}
			legacyAgentIconButton(c, p, icons.Cpu, item.Name, vr, false, 26, func() { uAct.ToggleArenaAgent(item.ID) })
		}
	})
	textInputField(c, p, &arenaPrompt, textInputOptions{
		Placeholder: "Describe the task to run in parallel…",
		Height:      34,
		OnChange:    func() { uAct.SetArenaPrompt(arenaPrompt) },
	})
	ui.Row(c).WidthPercent(100).Justify(ui.End).Children(func() {
		legacyAgentIconButton(c, p, icons.Play, tr("Launch Arena"), agentBtnSolidAccent, up.ArenaBusy, 30, uAct.LaunchArena)
	})
	if len(up.Worktrees) > 0 {
		ui.Box(c).WidthPercent(100).Height(1).Background(p.Border)
		ui.Text(c, tr("Isolated Worktrees")).FontSize(13).FontWeight(650).TextColor(p.Text)
		ui.Scroll(c).WidthPercent(100).MaxHeight(200).Children(func() {
			ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
				for _, wt := range up.Worktrees {
					w := wt
					ui.Row(c).Key("legacy-wt-" + w.ID).WidthPercent(100).Padding(8, 10).Gap(8).Radius(8).
						Background(p.SurfaceSubtle).Border(1, p.Border).AlignItems(ui.Center).Children(func() {
						ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
							ui.Text(c, fmt.Sprintf("%s · %s", w.AgentID, w.Branch)).Font("monospace").FontSize(12).FontWeight(600).TextColor(p.Text).SingleLine().TruncateMiddle()
							ui.Text(c, fmt.Sprintf("%d %s (+%d / -%d)", w.ChangedFiles, tr("files"), w.Additions, w.Deletions)).FontSize(12).TextColor(p.TextMuted)
						})
						legacyAgentIconButton(c, p, icons.Check, tr("Apply"), agentBtnSolidAccent, up.ArenaBusy, 26, func() { uAct.ApplyWorktree(w.Path) })
						legacyAgentIconButton(c, p, icons.Trash, tr("Remove"), agentBtnDanger, up.ArenaBusy, 26, func() { uAct.RemoveWorktree(w.Path) })
					})
				}
			})
		})
	}
}

func (cs *controllerSession) renderLegacyAgentContextDrawerBody(
	c *ui.Context,
	p palette,
	up uibridge.AgentUpgradeState,
	uAct uibridge.AgentUpgradeActions,
) {
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Icon(c, icons.SVG(icons.FileCode)).Size(16, 16).TextColor(p.Text)
		ui.Text(c, tr("Workspace Context")).FontSize(15).FontWeight(700).TextColor(p.Text).Grow(1)
		legacyAgentIconOnlyButton(c, p, icons.Refresh, tr("Refresh"), false, false, 28, uAct.RefreshContext)
		legacyAgentIconOnlyButton(c, p, icons.Close, tr("Close"), false, false, 28, uAct.CloseContext)
	})
	if up.ContextLoading {
		ui.Text(c, tr("Inspecting workspace…")).FontSize(12).TextColor(p.TextMuted)
		return
	}
	if up.ContextError != "" {
		ui.Text(c, up.ContextError).FontSize(12).TextColor(p.Danger)
	}
	ctx := up.Context
	if ctx == nil {
		ui.Text(c, tr("No workspace context loaded.")).FontSize(13).TextColor(p.TextMuted)
		return
	}
	ui.Scroll(c).WidthPercent(100).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).WidthPercent(100).Gap(10).Children(func() {
			if ctx.IsGitRepo {
				ui.Column(c).WidthPercent(100).Padding(8, 10).Gap(3).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
					ui.Text(c, tr("Git Repository")).FontSize(12).FontWeight(650).TextColor(p.Text)
					ui.Text(c, fmt.Sprintf("%s @ %s", ctx.Branch, ctx.HeadSHA)).Font("monospace").FontSize(12).TextColor(p.TextMuted)
				})
			}
			ui.Column(c).WidthPercent(100).Padding(8, 10).Gap(3).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
				ui.Text(c, fmt.Sprintf("%s (%d)", tr("Rule Files"), len(ctx.RuleFiles))).FontSize(12).FontWeight(650).TextColor(p.Text)
				if len(ctx.RuleFiles) == 0 {
					ui.Text(c, tr("None detected")).FontSize(12).TextColor(p.TextMuted)
				}
				for _, rf := range ctx.RuleFiles {
					ui.Text(c, rf.RelPath).Font("monospace").FontSize(12).TextColor(p.TextMuted)
				}
			})
			ui.Column(c).WidthPercent(100).Padding(8, 10).Gap(3).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
				ui.Text(c, fmt.Sprintf("%s (%d)", tr("MCP Servers (names only)"), len(ctx.MCPServerNames))).FontSize(12).FontWeight(650).TextColor(p.Text)
				ui.Text(c, nonEmptyString(strings.Join(ctx.MCPServerNames, ", "), tr("None detected"))).Font("monospace").FontSize(12).TextColor(p.TextMuted)
			})
			ui.Column(c).WidthPercent(100).Padding(8, 10).Gap(3).Radius(8).Background(p.SurfaceSubtle).Border(1, p.Border).Children(func() {
				ui.Text(c, fmt.Sprintf("%s (%d)", tr("Skills"), len(ctx.Skills))).FontSize(12).FontWeight(650).TextColor(p.Text)
				ui.Text(c, nonEmptyString(strings.Join(ctx.Skills, ", "), tr("None detected"))).Font("monospace").FontSize(12).TextColor(p.TextMuted)
			})
		})
	})
}

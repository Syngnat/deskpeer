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

func renderAgentUpgradeOverlays(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	up := ag.Cockpit.Upgrade
	uAct := act.Agent.Cockpit.Upgrade
	if up.ManageOpen {
		renderAgentManageModal(c, tok, ag, up, uAct, act.Translate, reduceMotion)
	}
	if up.ArenaOpen {
		renderAgentArenaModal(c, tok, ag, up, uAct, act.Translate, reduceMotion)
	}
	if up.ContextOpen {
		renderAgentContextDrawer(c, tok, up, uAct, act.Translate, reduceMotion)
	}
}

func renderAgentManageModal(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	up uibridge.AgentUpgradeState,
	uAct uibridge.AgentUpgradeActions,
	tr func(string) string,
	reduceMotion bool,
) {
	kit.ModalOverlay(c, tok, tr("Manage Host AI Agents"), true, uAct.CloseManager, func() {
		kit.Card(c, tok, 16, 18, 12, func() {
		ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr("Manage Host AI Agents")).FontSize(styles.TextMD).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1)
			kit.KeycapButton(c, tok, tr("Re-detect"), kit.ButtonOpts{
				Icon:         icons.Refresh,
				Height:       28,
				Disabled:     up.ManageBusy,
				ReduceMotion: reduceMotion,
			}, uAct.RemoteRedetect)
			addLbl := tr("Add custom Agent")
			if up.ManageAddOpen {
				addLbl = tr("Cancel")
			}
			kit.KeycapButton(c, tok, addLbl, kit.ButtonOpts{
				Icon:         icons.Plus,
				Height:       28,
				ReduceMotion: reduceMotion,
			}, func() { uAct.SetManageAddOpen(!up.ManageAddOpen) })
			kit.IconKeycap(c, tok, icons.Close, tr("Close"), 28, true, false, reduceMotion, uAct.CloseManager)
		})

		if up.ManageError != "" {
			kit.Banner(c, tok, icons.ShieldAlert, tr("Update failed"), up.ManageError, styles.ToneDanger, nil)
		} else if up.ManageStatus != "" {
			kit.Banner(c, tok, icons.Check, up.ManageStatus, "", styles.ToneSuccess, nil)
		}

		kit.ToggleRow(c, tok,
			tr("Allow external guest access"),
			tr("Allow approved external guests to use Remote AI Agent on this host."),
			up.AllowExternalGuest, up.ManageBusy, reduceMotion, uAct.RemoteSetExternalGuest,
		)

		if up.ManageAddOpen {
			renderAgentManageAddForm(c, tok, up, uAct, tr, reduceMotion)
		}

		var installed, missing []uibridge.AgentOption
		for _, opt := range ag.Agents {
			if opt.Available || opt.Custom {
				installed = append(installed, opt)
			} else {
				missing = append(missing, opt)
			}
		}

		ui.Scroll(c).WidthPercent(100).MaxHeight(360).Children(func() {
			ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
				for _, opt := range installed {
					item := opt
					renderAgentManageRow(c, tok, item, up.ManageBusy, uAct, tr, reduceMotion)
				}
				if len(missing) > 0 {
					lbl := fmt.Sprintf("%s (%d)", tr("Not installed"), len(missing))
					kit.KeycapButton(c, tok, lbl, kit.ButtonOpts{
						Height:       26,
						ReduceMotion: reduceMotion,
					}, uAct.ToggleShowUnavail)
					if up.ManageShowUnavail {
						for _, opt := range missing {
							item := opt
							renderAgentManageRow(c, tok, item, up.ManageBusy, uAct, tr, reduceMotion)
						}
					}
				}
			})
		})
		}).Width(640).MaxWidthPercent(92)
	})
}

func renderAgentManageRow(
	c *ui.Context,
	tok styles.Tokens,
	item uibridge.AgentOption,
	busy bool,
	uAct uibridge.AgentUpgradeActions,
	tr func(string) string,
	reduceMotion bool,
) {
	kit.GrooveRow(c, tok, 8, 10, 8, styles.RadiusSM, func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, item.Name).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary).SingleLine()
				if item.SupportsACP {
					kit.StatusPill(c, tok, "ACP", styles.ToneAccent, false)
				}
				if item.SupportsImages {
					kit.StatusPill(c, tok, tr("Images"), styles.ToneNeutral, false)
				}
				if item.Custom {
					kit.StatusPill(c, tok, tr("Custom"), styles.ToneAccent, false)
				}
			})
			sub := item.Version
			if !item.Available {
				sub = item.InstallHint
				if sub == "" {
					sub = tr("Not found in PATH")
				}
			}
			ui.Text(c, sub).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine().TruncateMiddle()
		})
		if item.Custom {
			kit.IconKeycap(c, tok, icons.Trash, tr("Remove"), 26, false, false, reduceMotion, func() {
				uAct.RemoteRemoveCustom(item.ID)
			})
		}
		kit.ToggleSwitch(c, tok, item.Name, !item.Disabled && item.Available, busy || (!item.Available && !item.Custom), reduceMotion, func(on bool) {
			uAct.RemoteToggleAgent(item.ID, on)
		})
	})
}

func renderAgentManageAddForm(
	c *ui.Context,
	tok styles.Tokens,
	up uibridge.AgentUpgradeState,
	uAct uibridge.AgentUpgradeActions,
	tr func(string) string,
	reduceMotion bool,
) {
	kit.Groove(c, tok, 10, 12, 8, styles.RadiusSM, func() {
		ui.Row(c).WidthPercent(100).Gap(8).Children(func() {
			kit.TextField(c, tok, up.ManageDraftName, kit.TextFieldOpts{
				Label: tr("Name"), Placeholder: "My ACP Agent", Height: 32, OnChange: uAct.SetManageDraftName,
			}).Grow(1)
			kit.TextField(c, tok, up.ManageDraftBinary, kit.TextFieldOpts{
				Label: tr("Binary path"), Placeholder: "/usr/local/bin/agent", Height: 32, OnChange: uAct.SetManageDraftBinary,
			}).Grow(2)
		})
		kit.SegmentedGroove(c, tok, []kit.SegmentItem{
			{Label: "ACP"},
			{Label: tr("Prompt flag")},
			{Label: tr("PTY only")},
		}, up.ManageDraftMode, false, true, reduceMotion, uAct.SetManageDraftMode)
		kit.TextField(c, tok, up.ManageDraftArgs, kit.TextFieldOpts{
			Label: tr("Arguments"), Placeholder: "acp --stdio", Height: 32, OnChange: uAct.SetManageDraftArgs,
		})
		ui.Row(c).WidthPercent(100).Justify(ui.End).Children(func() {
			kit.PrimaryButton(c, tok, tr("Save"), kit.ButtonOpts{
				Icon: icons.Check, Height: 28, Disabled: up.ManageBusy, ReduceMotion: reduceMotion,
			}, uAct.SubmitManageAddCustom)
		})
	})
}

func renderAgentArenaModal(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	up uibridge.AgentUpgradeState,
	uAct uibridge.AgentUpgradeActions,
	tr func(string) string,
	reduceMotion bool,
) {
	kit.ModalOverlay(c, tok, tr("Multi-Agent Arena"), true, uAct.CloseArena, func() {
		kit.Card(c, tok, 16, 18, 12, func() {
		ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr("Multi-Agent Arena")).FontSize(styles.TextMD).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1)
			kit.KeycapButton(c, tok, tr("Refresh"), kit.ButtonOpts{
				Icon: icons.Refresh, Height: 28, ReduceMotion: reduceMotion,
			}, uAct.RefreshWorktrees)
			kit.IconKeycap(c, tok, icons.Close, tr("Close"), 28, true, false, reduceMotion, uAct.CloseArena)
		})
		ui.Text(c, tr("Dispatch the same prompt to 2-4 AI Agents in isolated Git worktrees, compare diffs, and apply the winner with one click.")).
			FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)

		if up.ArenaError != "" {
			kit.Banner(c, tok, icons.ShieldAlert, tr("Arena error"), up.ArenaError, styles.ToneDanger, nil)
		} else if up.ArenaStatus != "" {
			kit.Banner(c, tok, icons.Check, up.ArenaStatus, "", styles.ToneSuccess, nil)
		}

		ui.Row(c).WidthPercent(100).Gap(6).Wrap().Children(func() {
			for _, opt := range ag.Agents {
				if !opt.Selectable() {
					continue
				}
				item := opt
				sel := up.ArenaSelected[item.ID]
				if sel {
					kit.PrimaryButton(c, tok, item.Name, kit.ButtonOpts{
						Height: 26, Radius: styles.RadiusPill, ReduceMotion: reduceMotion,
					}, func() { uAct.ToggleArenaAgent(item.ID) })
				} else {
					kit.KeycapButton(c, tok, item.Name, kit.ButtonOpts{
						Height: 26, Radius: styles.RadiusPill, ReduceMotion: reduceMotion,
					}, func() { uAct.ToggleArenaAgent(item.ID) })
				}
			}
		})

		kit.TextField(c, tok, up.ArenaPrompt, kit.TextFieldOpts{
			Label: tr("Arena prompt"), Placeholder: tr("Describe the task to run in parallel…"), Height: 36, OnChange: uAct.SetArenaPrompt,
		})
		ui.Row(c).WidthPercent(100).Justify(ui.End).Children(func() {
			kit.PrimaryButton(c, tok, tr("Launch Arena"), kit.ButtonOpts{
				Icon: icons.Play, Height: 30, Disabled: up.ArenaBusy, ReduceMotion: reduceMotion,
			}, uAct.LaunchArena)
		})

		if len(up.Worktrees) > 0 {
			kit.Divider(c, tok)
			ui.Text(c, tr("Isolated Worktrees")).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary)
			ui.Scroll(c).WidthPercent(100).MaxHeight(200).Children(func() {
				ui.Column(c).WidthPercent(100).Gap(6).Children(func() {
					for _, wt := range up.Worktrees {
						w := wt
						kit.GrooveRow(c, tok, 8, 10, 8, styles.RadiusSM, func() {
							ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
								ui.Text(c, fmt.Sprintf("%s · %s", w.AgentID, w.Branch)).Font(styles.FontMono).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary).SingleLine().TruncateMiddle()
								ui.Text(c, fmt.Sprintf("%d %s (+%d / -%d)", w.ChangedFiles, tr("files"), w.Additions, w.Deletions)).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
							})
							kit.PrimaryButton(c, tok, tr("Apply"), kit.ButtonOpts{
								Icon: icons.Check, Height: 26, Disabled: up.ArenaBusy, ReduceMotion: reduceMotion,
							}, func() { uAct.ApplyWorktree(w.Path) })
							kit.DangerButton(c, tok, tr("Remove"), false, kit.ButtonOpts{
								Height: 26, Disabled: up.ArenaBusy, ReduceMotion: reduceMotion,
							}, func() { uAct.RemoveWorktree(w.Path) })
						})
					}
				})
			})
		}
		}).Width(640).MaxWidthPercent(92)
	})
}

func renderAgentContextDrawer(
	c *ui.Context,
	tok styles.Tokens,
	up uibridge.AgentUpgradeState,
	uAct uibridge.AgentUpgradeActions,
	tr func(string) string,
	reduceMotion bool,
) {
	kit.SideDrawerOverlay(c, tok, tr("Workspace Context"), 440, uAct.CloseContext, func() {
		ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Icon(c, icons.SVG(icons.FileCode)).Size(16, 16).TextColor(tok.ColorTextPrimary)
			ui.Text(c, tr("Workspace Context")).FontSize(styles.TextMD).FontWeight(600).TextColor(tok.ColorTextPrimary).Grow(1)
			kit.IconKeycap(c, tok, icons.Refresh, tr("Refresh"), 28, true, false, reduceMotion, uAct.RefreshContext)
			kit.IconKeycap(c, tok, icons.Close, tr("Close"), 28, true, false, reduceMotion, uAct.CloseContext)
		})
		if strings.TrimSpace(up.ContextError) != "" {
			kit.Banner(c, tok, icons.ShieldAlert, tr("Context error"), up.ContextError, styles.ToneDanger, nil)
			if up.Context == nil {
				return
			}
		}
		if up.ContextLoading {
			kit.Banner(c, tok, icons.Info, tr("Inspecting workspace…"), "", styles.ToneNeutral, nil)
			return
		}
		ctx := up.Context
		if ctx == nil {
			ui.Text(c, tr("No workspace context loaded.")).FontSize(styles.TextSM).TextColor(tok.ColorTextMuted)
			return
		}
		ui.Scroll(c).WidthPercent(100).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).WidthPercent(100).Gap(10).Children(func() {
				if ctx.IsGitRepo {
					kit.Groove(c, tok, 8, 10, 4, styles.RadiusSM, func() {
						ui.Text(c, tr("Git Repository")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary)
						ui.Text(c, fmt.Sprintf("%s @ %s", ctx.Branch, ctx.HeadSHA)).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
					})
				}
				kit.Groove(c, tok, 8, 10, 4, styles.RadiusSM, func() {
					ui.Text(c, fmt.Sprintf("%s (%d)", tr("Rule Files"), len(ctx.RuleFiles))).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary)
					if len(ctx.RuleFiles) == 0 {
						ui.Text(c, tr("None detected")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
					}
					for _, rf := range ctx.RuleFiles {
						ui.Text(c, rf.RelPath).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary)
					}
				})
				kit.Groove(c, tok, 8, 10, 4, styles.RadiusSM, func() {
					ui.Text(c, fmt.Sprintf("%s (%d)", tr("MCP Servers (names only)"), len(ctx.MCPServerNames))).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary)
					if len(ctx.MCPServerNames) == 0 {
						ui.Text(c, tr("None detected")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
					} else {
						ui.Text(c, strings.Join(ctx.MCPServerNames, ", ")).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary)
					}
				})
				kit.Groove(c, tok, 8, 10, 4, styles.RadiusSM, func() {
					ui.Text(c, fmt.Sprintf("%s (%d)", tr("Skills"), len(ctx.Skills))).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextPrimary)
					if len(ctx.Skills) == 0 {
						ui.Text(c, tr("None detected")).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
					} else {
						ui.Text(c, strings.Join(ctx.Skills, ", ")).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextSecondary)
					}
				})
			})
		})
	})
}

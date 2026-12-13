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

func renderAgentChatStage(c *ui.Context, tok styles.Tokens, st uibridge.SessionState, act uibridge.SessionActions, reduceMotion bool) {
	ag := st.Agent
	aAct := act.Agent
	opt, hasOpt := activeAgentOption(ag)

	ui.Column(c).Fill().Background(tok.ColorCanvasBG).Padding(12, 16, 14, 16).Gap(10).Children(func() {
		ui.Box(c).Key("n4-agent-cockpit-strip").WidthPercent(100).Shrink(0).Children(func() {
			renderAgentCockpitStrip(c, tok, ag, act, reduceMotion)
		})

		if ag.CatalogLoaded && !hasSelectableAgent(ag.Agents) {
			ui.Box(c).Key("n4-agent-unavail-banner").WidthPercent(100).Shrink(0).Children(func() {
				kit.Banner(c, tok, icons.Alert,
					act.Translate("No enabled Agent CLIs available"),
					formatUnavailableAgentsSummary(ag.Agents, act.Translate),
					styles.ToneWarning,
					func() {
						kit.KeycapButton(c, tok, act.Translate("Refresh"), kit.ButtonOpts{
							Icon:         icons.Refresh,
							Height:       28,
							ReduceMotion: reduceMotion,
						}, aAct.RefreshCatalog)
					},
				)
			})
		}

		if ag.CatalogLoaded && len(ag.AllowedRoots) == 0 {
			emptyDesc := act.Translate("Add at least one workspace directory in DeskPeer Settings on the remote host.")
			emptyBtn := act.Translate("Select workspace")
			if ag.CanManageRoots {
				emptyDesc = act.Translate("Authorize a discovered workspace or add one in DeskPeer Settings on the remote host.")
				emptyBtn = act.Translate("Authorize workspace")
			}
			ui.Box(c).Key("n4-agent-noroots-banner").WidthPercent(100).Shrink(0).Children(func() {
				kit.Banner(c, tok, icons.Alert,
					act.Translate("No allowed directories on host"),
					emptyDesc,
					styles.ToneWarning,
					func() {
						kit.KeycapButton(c, tok, emptyBtn, kit.ButtonOpts{
							Icon:         icons.Folder,
							Height:       28,
							ReduceMotion: reduceMotion,
						}, aAct.ToggleDirPicker)
					},
				)
			})
		}

		if ag.ErrorText != "" {
			ui.Box(c).Key("n4-agent-status-banner").WidthPercent(100).Shrink(0).Children(func() {
				kit.Banner(c, tok, icons.ShieldAlert, act.Translate("Agent CLI error"), ag.ErrorText, styles.ToneDanger, func() {
					kit.IconKeycap(c, tok, icons.Close, act.Translate("Close"), 24, true, false, reduceMotion, aAct.DismissError)
				})
			})
		} else if ag.StatusBanner != "" {
			ui.Box(c).Key("n4-agent-status-banner").WidthPercent(100).Shrink(0).Children(func() {
				kit.Banner(c, tok, icons.Info, act.Translate("Status"), ag.StatusBanner, styles.ToneNeutral, nil)
			})
		}

		// Scrollable chat timeline with visible themed scrollbar and bottom-pinned auto-scroll
		uibridge.ApplyAutoScroll(ag.ChatScroll, ag.ChatScrollFollow, ag.ChatForceToBottom)
		chatScroll := ui.Scroll(c).Key("n4-agent-chat-scroll").WidthPercent(100).Grow(1).MinHeight(0).
			KeepScrollbars(true).
			ScrollbarStyle(styles.ScrollbarStyle(tok, false))
		if ag.ChatScroll != nil {
			chatScroll.TrackScroll(ag.ChatScroll)
		}
		chatScroll.Children(func() {
			ui.Column(c).WidthPercent(100).AlignItems(ui.Center).Padding(4, 4, 10, 4).Children(func() {
				ui.Column(c).Width(920).MaxWidthPercent(100).Gap(12).Children(func() {
					if len(ag.Messages) == 0 {
						renderAgentChatEmpty(c, tok, ag, opt, hasOpt, act, reduceMotion)
						return
					}
					for idx, m := range ag.Messages {
						renderAgentMessage(c, tok, ag, m, idx > 0 && m.Role == "user", act, reduceMotion)
					}
				})
			})
		})

		renderAgentComposer(c, tok, ag, opt, hasOpt, act, reduceMotion)
	})
}

func renderAgentChatEmpty(c *ui.Context, tok styles.Tokens, ag uibridge.AgentSessionState, opt uibridge.AgentOption, hasOpt bool, act uibridge.SessionActions, reduceMotion bool) {
	canRun := (!hasOpt || opt.Selectable()) && ag.SelectedAgentID != "" && ag.CurrentCwd != "" && !ag.Running
	ui.Column(c).WidthPercent(100).Padding(42, 16, 20, 16).AlignItems(ui.Center).Children(func() {
		kit.Card(c, tok, 24, 26, 14, func() {
			title := act.Translate("Remote Agent CLI")
			if hasOpt && opt.Selectable() && ag.CurrentCwd != "" {
				if opt.Name != "" {
					title = fmt.Sprintf("%s · %s", opt.Name, act.Translate("Ready"))
				} else {
					title = act.Translate("Remote Agent CLI ready")
				}
			}
			ui.Row(c).WidthPercent(100).Gap(12).AlignItems(ui.Center).Children(func() {
				badge := ui.Column(c).Width(40).Height(40).Radius(styles.RadiusMD).Center().Shrink(0)
				styles.ApplySurface(badge, tok, styles.SurfacePrimary, false, false).Children(func() {
					ui.Icon(c, icons.SVG(icons.Cpu)).Size(20, 20).TextColor(tok.ColorTextOnPrimary)
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					ui.Text(c, title).FontSize(styles.TextMD).FontWeight(700).TextColor(tok.ColorTextPrimary).SingleLine().TruncateMiddle()
					ui.Text(c, act.Translate("Send a prompt to inspect code, edit files, or run tasks inside the allowed workspace. No screen video or free shell is active.")).
						FontSize(styles.TextXS).LineHeight(1.45).TextColor(tok.ColorTextSecondary)
				})
			})
			if ag.CurrentCwd != "" {
				kit.ListRow(c, tok, ag.CurrentCwd, false, act.Agent.ToggleDirPicker, func() {
					ui.Icon(c, icons.SVG(icons.Folder)).Size(14, 14).TextColor(tok.ColorTextMuted)
					ui.Text(c, ag.CurrentCwd).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextPrimary).Grow(1).SingleLine().TruncateMiddle()
					ui.Icon(c, icons.SVG(icons.ChevronDown)).Size(14, 14).TextColor(tok.ColorTextMuted)
				})
			}
			ui.Column(c).WidthPercent(100).Gap(8).Children(func() {
				ui.Text(c, act.Translate("Quick prompts")).FontSize(styles.TextXS).FontWeight(600).TextColor(tok.ColorTextMuted)
				ui.Row(c).WidthPercent(100).Gap(8).Wrap().Children(func() {
					kit.KeycapButton(c, tok, act.Translate("Inspect Git changes"), kit.ButtonOpts{
						Icon: icons.GitDiff, Height: 30, Disabled: !canRun, ReduceMotion: reduceMotion,
					}, act.Agent.Cockpit.OpenDiff)
					kit.KeycapButton(c, tok, act.Translate("Run project tests"), kit.ButtonOpts{
						Icon: icons.Terminal, Height: 30, Disabled: !canRun, ReduceMotion: reduceMotion,
					}, func() { act.Agent.SubmitDraft("/test") })
					kit.KeycapButton(c, tok, act.Translate("Summarize this project"), kit.ButtonOpts{
						Icon: icons.FileCode, Height: 30, Disabled: !canRun, ReduceMotion: reduceMotion,
					}, func() { act.Agent.SubmitDraft(act.Translate("Please summarize the current project structure and recent changes.")) })
				})
			})
		}).Width(560).MaxWidthPercent(100)
	})
}

func renderAgentMessage(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	msg uibridge.AgentChatMessageState,
	addTurnGap bool,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	aAct := act.Agent
	if msg.Role == "user" {
		topPad := float32(0)
		if addTurnGap {
			topPad = 10
		}
		ui.Row(c).Key("msg-"+msg.ID).WidthPercent(100).Padding(topPad, 0, 0, 0).Justify(ui.End).Children(func() {
			bubble := ui.Column(c).MaxWidthPercent(76).Padding(11, 14).Gap(6).Radius(styles.RadiusLG)
			styles.ApplySurface(bubble, tok, styles.SurfacePrimary, false, false).Children(func() {
				renderAgentUserAttachments(c, tok, msg.Attachments, act)
				if strings.TrimSpace(msg.Text) != "" {
					ui.Text(c, msg.Text).FontSize(styles.TextBase).LineHeight(1.45).TextColor(tok.ColorTextOnPrimary).Selectable()
				}
			})
		})
		return
	}

	ui.Row(c).Key("msg-"+msg.ID).WidthPercent(100).Justify(ui.Start).Children(func() {
		kit.Card(c, tok, 14, 16, 10, func() {
			ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
				agentName := strings.TrimSpace(msg.AgentName)
				if agentName == "" {
					agentName = strings.TrimSpace(msg.AgentID)
				}
				if agentName == "" {
					agentName = act.Translate("Agent")
				}
				ui.Icon(c, icons.SVG(icons.Cpu)).Size(14, 14).TextColor(tok.ColorTextSecondary)
				ui.Text(c, agentName).FontSize(styles.TextSM).FontWeight(600).TextColor(tok.ColorTextPrimary)
				if msg.Streaming {
					kit.StatusPill(c, tok, act.Translate("Streaming…"), styles.ToneAccent, true)
				} else if msg.ErrorText != "" {
					kit.StatusPill(c, tok, act.Translate("Failed"), styles.ToneDanger, true)
				}
				ui.Box(c).Grow(1)
				if strings.TrimSpace(msg.Text) != "" {
					kit.KeycapButton(c, tok, act.Translate("Copy"), kit.ButtonOpts{
						Icon:         icons.Copy,
						Height:       24,
						ReduceMotion: reduceMotion,
					}, func() { aAct.CopyText(msg.Text) })
				}
			})

			if strings.TrimSpace(msg.Thinking) != "" {
				renderThinkingBlock(c, tok, msg, act, reduceMotion)
			}

			if len(msg.Blocks) > 0 {
				if len(msg.Tools) > 0 {
					renderAgentGroupedTools(c, tok, msg, act, reduceMotion)
				}
				for _, blk := range msg.Blocks {
					if blk.Kind != "tool" && strings.TrimSpace(blk.Text) != "" {
						renderAgentTextSegments(c, tok, blk.Text, act, reduceMotion)
					}
				}
			} else {
				if len(msg.Tools) > 0 {
					renderAgentGroupedTools(c, tok, msg, act, reduceMotion)
				}
				if strings.TrimSpace(msg.Text) != "" {
					renderAgentTextSegments(c, tok, msg.Text, act, reduceMotion)
				}
			}

			renderAgentFileRefsStrip(c, tok, msg.ID, msg.Text, act, reduceMotion)
			renderAgentApprovalCard(c, tok, msg.Approval, act, reduceMotion)
			renderAgentArtifactCards(c, tok, msg.Artifacts, act, reduceMotion)
			renderAgentCheckpointRow(c, tok, msg, act, reduceMotion)
			renderAgentEscalateHint(c, tok, msg.EscalateHint, act, reduceMotion)

			if strings.TrimSpace(msg.StatusText) != "" {
				ui.Text(c, msg.StatusText).FontSize(styles.TextSM).TextColor(tok.ColorTextMuted)
			} else if strings.TrimSpace(msg.Text) == "" && msg.Streaming && len(msg.Tools) == 0 && msg.Thinking == "" {
				ui.Text(c, act.Translate("Waiting for agent output…")).FontSize(styles.TextSM).TextColor(tok.ColorTextMuted)
			} else if !msg.Streaming && strings.TrimSpace(msg.Text) == "" && len(msg.Tools) == 0 && strings.TrimSpace(msg.ErrorText) == "" && msg.Approval == nil && len(msg.Artifacts) == 0 {
				renderAgentEmptyReplyNotice(c, tok, ag, msg, act, reduceMotion)
			}

			if msg.ErrorText != "" {
				renderAgentAssistantErrorBanner(c, tok, msg, act, reduceMotion)
			}

			if meta := formatAgentTurnFooter(msg, act); meta != "" {
				ui.Text(c, meta).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
			}
		}).WidthPercent(100)
	})
}

func renderAgentEmptyReplyNotice(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	msg uibridge.AgentChatMessageState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	tone := styles.ToneNeutral
	detail := act.Translate("Turn completed with no text output.")
	if !ag.Cockpit.SupportsTasks {
		tone = styles.ToneWarning
		detail = act.Translate("No text reply received — the remote host is running an older DeskPeer version that does not parse this CLI's streaming output yet. Update DeskPeer on the remote host or switch to Raw CLI Terminal.")
	}
	kit.Banner(c, tok, icons.Alert, detail, "", tone, func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
			if !ag.Cockpit.SupportsTasks {
				kit.KeycapButton(c, tok, act.Translate("Switch to Raw Terminal"), kit.ButtonOpts{
					Icon: icons.Terminal, Height: 26, ReduceMotion: reduceMotion,
				}, func() { act.Agent.SwitchViewMode(1) })
			}
			kit.KeycapButton(c, tok, act.Translate("Retry"), kit.ButtonOpts{
				Icon: icons.Refresh, Height: 26, ReduceMotion: reduceMotion,
			}, func() { act.Agent.RetryMessage(msg.ID) })
		})
	})
}

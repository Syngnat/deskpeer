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

	if ag.SidebarOpen {
		sbWidth := uibridge.ClampAgentSidebarWidth(ag.SidebarWidth)
		c.Key("n4-agent-split")
		sp := ui.Split(c, &sbWidth, func() {
			renderAgentProjectSidebar(c, tok, ag, act, reduceMotion)
		}, func() {
			renderAgentChatMainPane(c, tok, ag, opt, hasOpt, act, reduceMotion)
		}).Fill().Background(tok.SurfaceRaisedCard.From).SplitReset(uibridge.DefaultAgentSidebarWidth)
		if sp.Changed() {
			aAct.ResizeSidebar(uibridge.ClampAgentSidebarWidth(sbWidth))
		}
		return
	}
	renderAgentChatMainPane(c, tok, ag, opt, hasOpt, act, reduceMotion)
}

func renderAgentChatMainPane(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	opt uibridge.AgentOption,
	hasOpt bool,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	ui.Row(c).Fill().Background(tok.SurfaceRaisedCard.From).Children(func() {
		if len(ag.Messages) > 0 {
			renderAgentTimelineRail(c, tok, ag, act)
		}

		ui.Column(c).Grow(1).MinWidth(0).HeightPercent(100).Background(tok.SurfaceRaisedCard.From).Padding(10, 18, 14, 14).Gap(8).Children(func() {
			renderAgentChatBanners(c, tok, ag, act, reduceMotion)

			// Scrollable airy AGY conversation canvas with bottom-pinned auto-scroll
			if ag.ScrollToMessageID == "" {
				uibridge.ApplyAutoScroll(ag.ChatScroll, ag.ChatScrollFollow, ag.ChatForceToBottom)
			}
			chatScroll := ui.Scroll(c).Key("n4-agent-chat-scroll").WidthPercent(100).Grow(1).MinHeight(0).
				KeepScrollbars(true).
				ScrollbarStyle(styles.ScrollbarStyle(tok, false))
			if ag.ChatScroll != nil {
				chatScroll.TrackScroll(ag.ChatScroll)
			}
			chatScroll.Children(func() {
				ui.Column(c).WidthPercent(100).AlignItems(ui.Center).Padding(8, 14, 20, 6).Children(func() {
					ui.Column(c).Width(780).MaxWidthPercent(100).Gap(18).Children(func() {
						if len(ag.Messages) == 0 {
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

		if ag.OverviewOpen {
			renderAgentOverviewPanel(c, tok, ag, act, reduceMotion)
		}
	})
}

func renderAgentChatBanners(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	aAct := act.Agent
	if ag.CatalogLoaded && !hasSelectableAgent(ag.Agents) {
		ui.Box(c).Key("n4-agent-unavail-banner").WidthPercent(100).Shrink(0).Children(func() {
			kit.Banner(c, tok, icons.Alert,
				act.Translate("No enabled AI Agents available"),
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
		emptyDesc := act.Translate("Add a workspace directory from the sidebar or click below to select one.")
		emptyBtn := act.Translate("Select workspace")
		if ag.CanManageRoots {
			emptyDesc = act.Translate("Add a workspace directory from the sidebar or click below to add one on the remote host.")
			emptyBtn = act.Translate("Add workspace directory")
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
			kit.Banner(c, tok, icons.ShieldAlert, act.Translate("AI Agent error"), ag.ErrorText, styles.ToneDanger, func() {
				kit.IconKeycap(c, tok, icons.Close, act.Translate("Close"), 24, true, false, reduceMotion, aAct.DismissError)
			})
		})
	} else if uibridge.ShouldShowChatStatusBanner(ag) {
		ui.Box(c).Key("n4-agent-status-banner").WidthPercent(100).Shrink(0).Children(func() {
			kit.Banner(c, tok, icons.Info, ag.StatusBanner, "", styles.ToneNeutral, nil)
		})
	}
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
	shouldScroll := ag.ScrollToMessageID != "" && ag.ScrollToMessageID == msg.ID

	if msg.Role == "user" {
		topPad := float32(0)
		if addTurnGap {
			topPad = 10
		}
		row := ui.Row(c).Key("msg-"+msg.ID).WidthPercent(100).Padding(topPad, 0, 0, 0).Justify(ui.End)
		if shouldScroll {
			row.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
		}
		row.Children(func() {
			// AGY soft right-aligned user bubble with subtle outline
			ui.Column(c).MaxWidthPercent(74).Padding(10, 14).Gap(6).Radius(styles.RadiusLG).
				Background(tok.ColorCanvasBG).Border(1, tok.ColorDivider).Children(func() {
				renderAgentUserAttachments(c, tok, msg.Attachments, act)
				if strings.TrimSpace(msg.Text) != "" {
					ui.Text(c, msg.Text).FontSize(styles.TextBase).LineHeight(1.5).TextColor(tok.ColorTextPrimary).Selectable()
				}
			})
		})
		return
	}

	// AGY borderless, airy assistant message flowing directly on the clean canvas
	row := ui.Column(c).Key("msg-"+msg.ID).WidthPercent(100).Gap(10).Padding(2, 2)
	if shouldScroll {
		row.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
	}
	row.Children(func() {
		if msg.Streaming || msg.ErrorText != "" || msg.Cancelled {
			ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Children(func() {
				if msg.Streaming {
					kit.StatusPill(c, tok, act.Translate("Streaming…"), styles.ToneAccent, true)
				} else if msg.ErrorText != "" {
					kit.StatusPill(c, tok, act.Translate("Failed"), styles.ToneDanger, true)
				} else if msg.Cancelled {
					kit.StatusPill(c, tok, act.Translate("Stopped"), styles.ToneNeutral, true)
				}
			})
		}

		if strings.TrimSpace(msg.Thinking) != "" {
			renderThinkingBlock(c, tok, msg, act, reduceMotion)
		}

		if len(msg.Tools) > 0 {
			renderAgentGroupedTools(c, tok, ag.CurrentCwd, msg, act, reduceMotion)
		}

		for itemIdx, item := range uibridge.BuildAgentMessageTimeline(msg) {
			switch item.Kind {
			case "text":
				renderAgentTextSegmentsCached(c, tok, fmt.Sprintf("%s:%d", msg.ID, itemIdx), item.Text, act, reduceMotion)
			case "approval":
				if item.Approval != nil {
					renderAgentSingleApprovalCard(c, tok, *item.Approval, act, reduceMotion)
				}
			case "resolved_approvals":
				renderAgentResolvedApprovalGroup(c, tok, msg, item.GroupKey, item.ResolvedApprovals, act)
			case "question":
				if item.Question != nil {
					renderAgentSingleQuestionCard(c, tok, *item.Question, act, reduceMotion)
				}
			}
		}

		renderAgentFileRefsStrip(c, tok, ag.CurrentCwd, msg, act, reduceMotion)
		renderAgentArtifactCards(c, tok, msg.Artifacts, act, reduceMotion)
		renderAgentCheckpointRow(c, tok, msg, ag.Cockpit.ArmedConfirmKey, act, reduceMotion)
		renderAgentEscalateHint(c, tok, msg.EscalateHint, act, reduceMotion)

		if msg.Streaming {
			renderAgentLiveActivityFooter(c, tok, msg, act)
		} else if strings.TrimSpace(msg.StatusText) != "" && !msg.Cancelled {
			ui.Text(c, msg.StatusText).FontSize(styles.TextSM).TextColor(tok.ColorTextMuted)
		} else if !msg.Streaming && strings.TrimSpace(msg.Text) == "" && len(msg.Tools) == 0 && strings.TrimSpace(msg.ErrorText) == "" && !msg.Cancelled && !uibridge.HasInteractivePrompt(msg) && len(msg.Artifacts) == 0 {
			renderAgentEmptyReplyNotice(c, tok, ag, msg, act, reduceMotion)
		}

		if msg.ErrorText != "" {
			renderAgentAssistantErrorBanner(c, tok, msg, act, reduceMotion)
		}

		meta := formatAgentTurnFooter(msg, act)
		if !msg.Streaming {
			renderAgentSettledFooter(c, tok, msg, meta, aAct, act)
		}
	})
}

func renderAgentLiveActivityFooter(
	c *ui.Context,
	tok styles.Tokens,
	msg uibridge.AgentChatMessageState,
	act uibridge.SessionActions,
) {
	activity := uibridge.FormatAgentLiveActivity(msg, act.Translate)
	elapsed := uibridge.FormatAgentElapsed(msg.ElapsedMs)
	ui.Row(c).Key("msg-live-activity-"+msg.ID).WidthPercent(100).Padding(6, 10).Gap(8).
		Radius(styles.RadiusSM).Background(tok.ColorCanvasBG).Border(1, tok.ColorDivider).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Width(7).Height(7).Radius(4).Background(tok.ColorFocusRingSolid).Shrink(0)
		ui.Text(c, activity).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextPrimary).
			Grow(1).MinWidth(0).SingleLine().TruncateMiddle()
		if elapsed != "" {
			ui.Text(c, elapsed).Font(styles.FontMono).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted).SingleLine().Shrink(0)
		}
	})
}

func renderAgentSettledFooter(
	c *ui.Context,
	tok styles.Tokens,
	msg uibridge.AgentChatMessageState,
	meta string,
	aAct uibridge.AgentSessionActions,
	act uibridge.SessionActions,
) {
	statusLbl, statusTone := uibridge.FormatAgentTerminalStatus(msg, act.Translate)
	if strings.TrimSpace(msg.Text) == "" && meta == "" && statusLbl == "" {
		return
	}
	dotColor := tok.ColorSuccess
	if statusTone == "danger" {
		dotColor = tok.ColorDanger
	} else if statusTone == "neutral" {
		dotColor = tok.ColorTextMuted
	}
	ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).Padding(2, 0, 0, 0).Children(func() {
		if strings.TrimSpace(msg.Text) != "" {
			copyBtn := ui.ButtonBase(c).
				Key("msg-copy-" + msg.ID).
				Label(act.Translate("Copy")).
				Tooltip(act.Translate("Copy")).
				Width(24).
				Height(24).
				Radius(styles.RadiusXS).
				Center()
			if copyBtn.Hovered() {
				copyBtn.Background(tok.ColorCanvasBG)
			}
			copyBtn.Children(func() {
				ui.Icon(c, icons.SVG(icons.Copy)).Size(13, 13).TextColor(tok.ColorTextMuted)
			})
			if copyBtn.Clicked() {
				aAct.CopyText(msg.Text)
			}
		}
		if statusLbl != "" {
			ui.Row(c).Gap(5).AlignItems(ui.Center).Shrink(0).Children(func() {
				ui.Box(c).Width(6).Height(6).Radius(3).Background(dotColor).Shrink(0)
				ui.Text(c, statusLbl).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextMuted).SingleLine()
			})
		}
		if meta != "" {
			ui.Text(c, meta).FontSize(styles.TextXS).TextColor(tok.ColorTextMuted)
		}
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
		detail = act.Translate("No text reply received — the remote host is running an older DeskPeer version that does not parse this Agent's streaming output yet. Update DeskPeer on the remote host or switch to Raw CLI Terminal.")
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

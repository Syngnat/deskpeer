package session

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func renderAgentMessageTimeline(
	c *ui.Context,
	tok styles.Tokens,
	cwd string,
	msg uibridge.AgentChatMessageState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	for itemIdx, item := range uibridge.BuildAgentMessageTimeline(msg) {
		switch item.Kind {
		case "thinking":
			renderTimelineThinkingItem(c, tok, msg, item, act, reduceMotion)
		case "tool_group":
			renderTimelineToolGroupItem(c, tok, cwd, msg, item, act, reduceMotion)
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
}

func renderTimelineThinkingItem(
	c *ui.Context,
	tok styles.Tokens,
	msg uibridge.AgentChatMessageState,
	item uibridge.AgentTimelineItem,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	blockKey := nonEmptyString(item.BlockKey, nonEmptyString(item.GroupKey, msg.ID+":think:1"))
	expanded, showLivePreview := uibridge.ResolveTimelineThinkingState(msg, item)
	ic := icons.ChevronRight
	if expanded {
		ic = icons.ChevronDown
	}
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
		btn := ui.ButtonBase(c).
			Key("think-btn-" + blockKey).
			Label(act.Translate("Thinking")).
			Padding(3, 6, 3, 2).
			Gap(5).
			Radius(styles.RadiusXS).
			AlignItems(ui.Center)
		if btn.Hovered() {
			btn.Background(tok.ColorCanvasBG)
		}
		btn.Children(func() {
			if msg.Streaming && item.StreamingPhase {
				ui.Box(c).Width(6).Height(6).Radius(3).Background(tok.ColorFocusRingSolid).Shrink(0)
			}
			ui.Text(c, act.Translate("Thinking")).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextMuted)
			ui.Icon(c, icons.SVG(ic)).Size(12, 12).TextColor(tok.ColorTextMuted)
		})
		if btn.Clicked() {
			act.Agent.ToggleTimelineGroup(msg.ID, blockKey)
		}
	})
	if expanded {
		wrap := ui.Column(c).WidthPercent(100).Padding(4, 4, 8, 16).Gap(8)
		motion.ApplyCollapseTransition(wrap, "think-body-"+blockKey, reduceMotion).Children(func() {
			for _, para := range uibridge.SplitThinkingParagraphs(item.Text) {
				ui.Text(c, para).FontSize(styles.TextSM).LineHeight(1.55).TextColor(tok.ColorTextSecondary).Selectable()
			}
		})
	} else if showLivePreview {
		if preview := uibridge.LiveThinkingPreview(item.Text, 5, 420); preview != "" {
			ui.Column(c).Key("think-live-"+blockKey).WidthPercent(100).Padding(6, 10).Radius(styles.RadiusSM).
				Background(tok.ColorCanvasBG).Border(1, tok.ColorDivider).Children(func() {
				ui.Text(c, preview).FontSize(styles.TextXS).LineHeight(1.5).TextColor(tok.ColorTextSecondary).Selectable()
			})
		}
	}
}

func renderTimelineToolGroupItem(
	c *ui.Context,
	tok styles.Tokens,
	cwd string,
	msg uibridge.AgentChatMessageState,
	item uibridge.AgentTimelineItem,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	if len(item.Tools) == 0 {
		return
	}
	if len(item.Tools) == 1 {
		renderAgentToolCard(c, tok, cwd, msg.ID, item.Tools[0], act, reduceMotion)
		return
	}
	groupKey := nonEmptyString(item.GroupKey, msg.ID+":tgrp")
	allExpanded, explicitlyCollapsed, groupStreaming := uibridge.ResolveTimelineToolGroupState(msg, item)
	summary := uibridge.SummarizeToolsActivity(item.Tools, groupStreaming, act.Translate)
	chev := icons.ChevronRight
	if allExpanded {
		chev = icons.ChevronDown
	}
	ui.Row(c).WidthPercent(100).AlignItems(ui.Center).Children(func() {
		btn := ui.ButtonBase(c).
			Key("toolgrp-" + groupKey).
			Label(summary).
			MaxWidthPercent(100).
			Padding(3, 6, 3, 2).
			Gap(5).
			Radius(styles.RadiusXS).
			AlignItems(ui.Center)
		if btn.Hovered() {
			btn.Background(tok.ColorCanvasBG)
		}
		btn.Children(func() {
			if groupStreaming {
				ui.Box(c).Width(6).Height(6).Radius(3).Background(tok.ColorFocusRingSolid).Shrink(0)
			}
			ui.Text(c, summary).FontSize(styles.TextXS).FontWeight(500).TextColor(tok.ColorTextMuted).SingleLine().TruncateMiddle().MinWidth(0)
			ui.Icon(c, icons.SVG(chev)).Size(12, 12).TextColor(tok.ColorTextMuted).Shrink(0)
		})
		if btn.Clicked() {
			act.Agent.ToggleTimelineGroup(msg.ID, groupKey)
		}
	})
	if allExpanded {
		wrap := ui.Column(c).WidthPercent(100).Padding(2, 0, 6, 14).Gap(3)
		motion.ApplyCollapseTransition(wrap, "toolgrp-body-"+groupKey, reduceMotion).Children(func() {
			for _, tc := range item.Tools {
				renderAgentToolCard(c, tok, cwd, msg.ID, tc, act, reduceMotion)
			}
		})
		return
	}
	if explicitlyCollapsed {
		return
	}
	var attentionTools []uibridge.AgentToolCardState
	for _, tc := range item.Tools {
		if tc.Status == "running" || tc.Status == "error" {
			attentionTools = append(attentionTools, tc)
		}
	}
	if len(attentionTools) > 0 {
		ui.Column(c).Key("toolgrp-auto-"+groupKey).WidthPercent(100).Padding(2, 0, 6, 14).Gap(3).Children(func() {
			for _, tc := range attentionTools {
				renderAgentToolCard(c, tok, cwd, msg.ID, tc, act, reduceMotion)
			}
		})
	}
}

func renderAgentFloatingScrollPill(
	c *ui.Context,
	tok styles.Tokens,
	ag uibridge.AgentSessionState,
	act uibridge.SessionActions,
	reduceMotion bool,
) {
	if ag.ChatAutoFollow || ag.ChatScroll == nil || ag.ChatScroll.MaxY <= 48 {
		return
	}
	hasNew := ag.ChatHasNewOutput || ag.Running || ag.ExternalInProgress
	lbl := act.Translate("↓ Scroll to bottom")
	if hasNew {
		lbl = act.Translate("↓ New output")
	}
	ui.Row(c).Key("n4-agent-scroll-bottom-overlay").
		Absolute().Left(0).Right(0).Bottom(10).
		Justify(ui.Center).
		PassThrough().
		Children(func() {
			opts := kit.ButtonOpts{
				Key:          "n4-agent-scroll-bottom-pill",
				Height:       28,
				Radius:       styles.RadiusPill,
				ReduceMotion: reduceMotion,
			}
			if hasNew {
				kit.PrimaryButton(c, tok, lbl, opts, act.Agent.ScrollToBottom)
			} else {
				kit.KeycapButton(c, tok, lbl, opts, act.Agent.ScrollToBottom)
			}
		})
}

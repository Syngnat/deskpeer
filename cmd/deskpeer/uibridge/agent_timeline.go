package uibridge

import (
	"fmt"
	"strings"
)

// AgentTimelineItem represents one chronologically ordered item rendered inside
// an assistant message body: thinking block, contiguous collapsible tool step
// group, prose text, active pending approval card, contiguous run of resolved
// approvals (collapsed when >= 2), or question card.
type AgentTimelineItem struct {
	Kind              string // "thinking", "tool_group", "text", "approval", "resolved_approvals", "question"
	BlockKey          string
	Text              string
	StreamingPhase    bool
	Tools             []AgentToolCardState
	Approval          *AgentApprovalState
	ResolvedApprovals []AgentApprovalState
	GroupKey          string
	Question          *AgentQuestionState
}

type timelineBuilder struct {
	msgID            string
	toolByID         map[string]AgentToolCardState
	approvalByID     map[string]AgentApprovalState
	questionByID     map[string]AgentQuestionState
	seenTools        map[string]bool
	seenApprovals    map[string]bool
	seenQuestions    map[string]bool
	items            []AgentTimelineItem
	resolvedRun      []AgentApprovalState
	toolRun          []AgentToolCardState
	thinkSeq         int
	toolGrpSeq       int
	hasThinkingBlock bool
	hasToolBlock     bool
	hasTextBlock     bool
}

func newTimelineBuilder(msg AgentChatMessageState, visibleTools []AgentToolCardState, allApprovals []AgentApprovalState) *timelineBuilder {
	tb := &timelineBuilder{
		msgID:         msg.ID,
		toolByID:      make(map[string]AgentToolCardState, len(visibleTools)),
		approvalByID:  make(map[string]AgentApprovalState, len(allApprovals)),
		questionByID:  make(map[string]AgentQuestionState, len(msg.Questions)),
		seenTools:     make(map[string]bool, len(visibleTools)),
		seenApprovals: make(map[string]bool, len(allApprovals)),
		seenQuestions: make(map[string]bool, len(msg.Questions)),
	}
	for _, tc := range visibleTools {
		if id := strings.TrimSpace(tc.ID); id != "" {
			tb.toolByID[id] = tc
		}
	}
	for _, ap := range allApprovals {
		if id := strings.TrimSpace(ap.ID); id != "" {
			tb.approvalByID[id] = ap
		}
	}
	for _, q := range msg.Questions {
		if id := strings.TrimSpace(q.ID); id != "" {
			tb.questionByID[id] = q
		}
	}
	return tb
}

func (tb *timelineBuilder) flushResolved() {
	if len(tb.resolvedRun) == 0 {
		return
	}
	cp := make([]AgentApprovalState, len(tb.resolvedRun))
	copy(cp, tb.resolvedRun)
	keyPrefix := ":ap:"
	if len(cp) >= 2 {
		keyPrefix = ":apgrp:"
	}
	tb.items = append(tb.items, AgentTimelineItem{
		Kind:              "resolved_approvals",
		ResolvedApprovals: cp,
		GroupKey:          tb.msgID + keyPrefix + cp[0].ID,
	})
	tb.resolvedRun = tb.resolvedRun[:0]
}

func (tb *timelineBuilder) flushTools() {
	if len(tb.toolRun) == 0 {
		return
	}
	cp := make([]AgentToolCardState, len(tb.toolRun))
	copy(cp, tb.toolRun)
	tb.toolGrpSeq++
	firstID := nonEmptyTimelineID(cp[0].ID, fmt.Sprintf("%d", tb.toolGrpSeq))
	key := fmt.Sprintf("%s:tgrp:%s", tb.msgID, firstID)
	running := false
	for _, tc := range cp {
		if tc.Status == "running" {
			running = true
			break
		}
	}
	tb.items = append(tb.items, AgentTimelineItem{
		Kind:           "tool_group",
		BlockKey:       key,
		GroupKey:       key,
		Tools:          cp,
		StreamingPhase: running,
	})
	tb.toolRun = tb.toolRun[:0]
}

func (tb *timelineBuilder) flushPending() {
	tb.flushResolved()
	tb.flushTools()
}

func (tb *timelineBuilder) pushApproval(ap AgentApprovalState) {
	if strings.TrimSpace(ap.Decision) != "" {
		tb.resolvedRun = append(tb.resolvedRun, ap)
		return
	}
	tb.flushPending()
	cp := ap
	tb.items = append(tb.items, AgentTimelineItem{
		Kind:     "approval",
		Approval: &cp,
	})
}

func (tb *timelineBuilder) applyBlock(blk AgentMessageBlock) {
	switch blk.Kind {
	case "thinking":
		if strings.TrimSpace(blk.Text) == "" {
			return
		}
		tb.hasThinkingBlock = true
		tb.flushPending()
		tb.thinkSeq++
		key := fmt.Sprintf("%s:think:%d", tb.msgID, tb.thinkSeq)
		if len(tb.items) > 0 && tb.items[len(tb.items)-1].Kind == "thinking" {
			tb.items[len(tb.items)-1].Text += "\n\n" + blk.Text
			return
		}
		tb.items = append(tb.items, AgentTimelineItem{
			Kind:     "thinking",
			BlockKey: key,
			GroupKey: key,
			Text:     blk.Text,
		})
	case "tool":
		id := strings.TrimSpace(blk.ToolID)
		if id == "" || tb.seenTools[id] {
			return
		}
		tc, ok := tb.toolByID[id]
		if !ok {
			return
		}
		tb.hasToolBlock = true
		tb.seenTools[id] = true
		tb.toolRun = append(tb.toolRun, tc)
	case "approval":
		id := strings.TrimSpace(blk.ApprovalID)
		if id == "" || tb.seenApprovals[id] {
			return
		}
		ap, ok := tb.approvalByID[id]
		if !ok {
			return
		}
		tb.seenApprovals[id] = true
		tb.pushApproval(ap)
	case "question":
		id := strings.TrimSpace(blk.QuestionID)
		if id == "" || tb.seenQuestions[id] {
			return
		}
		q, ok := tb.questionByID[id]
		if !ok {
			return
		}
		tb.seenQuestions[id] = true
		tb.flushPending()
		cp := q
		tb.items = append(tb.items, AgentTimelineItem{
			Kind:     "question",
			Question: &cp,
		})
	default:
		if strings.TrimSpace(blk.Text) == "" {
			return
		}
		tb.hasTextBlock = true
		tb.flushPending()
		if len(tb.items) > 0 && tb.items[len(tb.items)-1].Kind == "text" {
			tb.items[len(tb.items)-1].Text += "\n\n" + blk.Text
			return
		}
		tb.items = append(tb.items, AgentTimelineItem{
			Kind: "text",
			Text: blk.Text,
		})
	}
}

// BuildAgentMessageTimeline interleaves thinking blocks, tool step groups, text
// blocks, approval cards, and question cards in exact 1:1 chronological order.
func BuildAgentMessageTimeline(msg AgentChatMessageState) []AgentTimelineItem {
	visibleTools := FilterVisibleAgentTools(msg.Tools)
	allApprovals := EffectiveMessageApprovals(msg)
	tb := newTimelineBuilder(msg, visibleTools, allApprovals)

	for _, blk := range msg.Blocks {
		tb.applyBlock(blk)
	}
	tb.flushPending()
	tb.items = synthesizeFallbackTimelineBlocks(msg, tb.items, visibleTools, tb.hasThinkingBlock, tb.hasToolBlock, tb.hasTextBlock)

	for _, ap := range allApprovals {
		id := strings.TrimSpace(ap.ID)
		if id != "" && tb.seenApprovals[id] {
			continue
		}
		if id != "" {
			tb.seenApprovals[id] = true
		}
		tb.pushApproval(ap)
	}
	for _, q := range msg.Questions {
		id := strings.TrimSpace(q.ID)
		if id != "" && tb.seenQuestions[id] {
			continue
		}
		if id != "" {
			tb.seenQuestions[id] = true
		}
		tb.flushPending()
		cp := q
		tb.items = append(tb.items, AgentTimelineItem{
			Kind:     "question",
			Question: &cp,
		})
	}
	tb.flushPending()
	markStreamingTimelineTail(msg, tb.items)
	return tb.items
}

func markStreamingTimelineTail(msg AgentChatMessageState, items []AgentTimelineItem) {
	if !msg.Streaming || len(items) == 0 {
		return
	}
	lastIdx := len(items) - 1
	lastThinkIdx := -1
	hasTextAfterLastThink := false
	for i := range items {
		if items[i].Kind == "thinking" {
			lastThinkIdx = i
			hasTextAfterLastThink = false
		} else if items[i].Kind == "text" && lastThinkIdx >= 0 {
			hasTextAfterLastThink = true
		}
	}
	if lastThinkIdx >= 0 && (!hasTextAfterLastThink || msg.ActivePhase == "thinking") {
		items[lastThinkIdx].StreamingPhase = true
	}
	if items[lastIdx].Kind == "tool_group" && items[lastIdx].StreamingPhase {
		items[lastIdx].StreamingPhase = true
	}
}

func synthesizeFallbackTimelineBlocks(
	msg AgentChatMessageState,
	items []AgentTimelineItem,
	visibleTools []AgentToolCardState,
	hasThinkingBlock, hasToolBlock, hasTextBlock bool,
) []AgentTimelineItem {
	var prefix []AgentTimelineItem
	if !hasThinkingBlock && strings.TrimSpace(msg.Thinking) != "" {
		key := msg.ID + ":think:1"
		prefix = append(prefix, AgentTimelineItem{
			Kind:     "thinking",
			BlockKey: key,
			GroupKey: key,
			Text:     msg.Thinking,
		})
	}
	if !hasToolBlock && len(visibleTools) > 0 {
		cp := make([]AgentToolCardState, len(visibleTools))
		copy(cp, visibleTools)
		firstID := nonEmptyTimelineID(cp[0].ID, "1")
		key := fmt.Sprintf("%s:tgrp:%s", msg.ID, firstID)
		running := false
		for _, tc := range cp {
			if tc.Status == "running" {
				running = true
				break
			}
		}
		prefix = append(prefix, AgentTimelineItem{
			Kind:           "tool_group",
			BlockKey:       key,
			GroupKey:       key,
			Tools:          cp,
			StreamingPhase: running,
		})
	}
	if len(prefix) > 0 {
		items = append(prefix, items...)
	}
	if !hasTextBlock && strings.TrimSpace(msg.Text) != "" {
		items = append(items, AgentTimelineItem{
			Kind: "text",
			Text: msg.Text,
		})
	}
	return items
}


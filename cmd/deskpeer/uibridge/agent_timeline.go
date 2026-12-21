package uibridge

import (
	"fmt"
	"strings"
)

// AgentTimelineItem represents one chronologically ordered item rendered inside
// an assistant message body: prose text, an active pending approval card, a
// contiguous run of resolved approvals (collapsed when >= 2), or a question card.
type AgentTimelineItem struct {
	Kind              string // "text", "approval", "resolved_approvals", "question"
	Text              string
	Approval          *AgentApprovalState
	ResolvedApprovals []AgentApprovalState
	GroupKey          string
	Question          *AgentQuestionState
}

// BuildAgentMessageTimeline interleaves text blocks, approval cards, and
// question cards in the chronological order they occurred during the turn.
// Tool blocks do not split contiguous runs of resolved approvals so a sequence
// of approved commands collapses cleanly into one expandable summary row rather
// than flooding the viewport.
func BuildAgentMessageTimeline(msg AgentChatMessageState) []AgentTimelineItem {
	allApprovals := EffectiveMessageApprovals(msg)
	approvalByID := make(map[string]AgentApprovalState, len(allApprovals))
	for _, ap := range allApprovals {
		if id := strings.TrimSpace(ap.ID); id != "" {
			approvalByID[id] = ap
		}
	}
	questionByID := make(map[string]AgentQuestionState, len(msg.Questions))
	for _, q := range msg.Questions {
		if id := strings.TrimSpace(q.ID); id != "" {
			questionByID[id] = q
		}
	}

	seenApprovals := make(map[string]bool, len(allApprovals))
	seenQuestions := make(map[string]bool, len(msg.Questions))
	var (
		items       []AgentTimelineItem
		resolvedRun []AgentApprovalState
	)

	flushResolved := func() {
		if len(resolvedRun) == 0 {
			return
		}
		cp := make([]AgentApprovalState, len(resolvedRun))
		copy(cp, resolvedRun)
		keyPrefix := ":ap:"
		if len(cp) >= 2 {
			keyPrefix = ":apgrp:"
		}
		items = append(items, AgentTimelineItem{
			Kind:              "resolved_approvals",
			ResolvedApprovals: cp,
			GroupKey:          msg.ID + keyPrefix + cp[0].ID,
		})
		resolvedRun = resolvedRun[:0]
	}

	pushApproval := func(ap AgentApprovalState) {
		if strings.TrimSpace(ap.Decision) != "" {
			resolvedRun = append(resolvedRun, ap)
			return
		}
		flushResolved()
		cp := ap
		items = append(items, AgentTimelineItem{
			Kind:     "approval",
			Approval: &cp,
		})
	}

	hasTextBlock := false
	for _, blk := range msg.Blocks {
		switch blk.Kind {
		case "tool":
			// Tools render in the grouped activity header and must not split
			// adjacent resolved approval records.
			continue
		case "approval":
			id := strings.TrimSpace(blk.ApprovalID)
			if id == "" || seenApprovals[id] {
				continue
			}
			ap, ok := approvalByID[id]
			if !ok {
				continue
			}
			seenApprovals[id] = true
			pushApproval(ap)
		case "question":
			id := strings.TrimSpace(blk.QuestionID)
			if id == "" || seenQuestions[id] {
				continue
			}
			q, ok := questionByID[id]
			if !ok {
				continue
			}
			seenQuestions[id] = true
			flushResolved()
			cp := q
			items = append(items, AgentTimelineItem{
				Kind:     "question",
				Question: &cp,
			})
		default:
			if strings.TrimSpace(blk.Text) == "" {
				continue
			}
			hasTextBlock = true
			flushResolved()
			items = append(items, AgentTimelineItem{
				Kind: "text",
				Text: blk.Text,
			})
		}
	}

	if !hasTextBlock && len(msg.Blocks) == 0 && strings.TrimSpace(msg.Text) != "" {
		flushResolved()
		items = append(items, AgentTimelineItem{
			Kind: "text",
			Text: msg.Text,
		})
	}

	// Preserve compatibility with snapshots/tests that populate Approvals or
	// Questions directly without corresponding Blocks entries.
	for _, ap := range allApprovals {
		id := strings.TrimSpace(ap.ID)
		if id != "" && seenApprovals[id] {
			continue
		}
		if id != "" {
			seenApprovals[id] = true
		}
		pushApproval(ap)
	}
	for _, q := range msg.Questions {
		id := strings.TrimSpace(q.ID)
		if id != "" && seenQuestions[id] {
			continue
		}
		if id != "" {
			seenQuestions[id] = true
		}
		flushResolved()
		cp := q
		items = append(items, AgentTimelineItem{
			Kind:     "question",
			Question: &cp,
		})
	}

	flushResolved()
	return items
}

// FormatResolvedApprovalsGroupLabel returns a concise localized summary for a
// collapsed group of resolved approvals.
func FormatResolvedApprovalsGroupLabel(items []AgentApprovalState, tr func(string) string) string {
	if tr == nil {
		tr = func(s string) string { return s }
	}
	total := len(items)
	if total == 0 {
		return ""
	}
	denied := 0
	for _, ap := range items {
		if strings.EqualFold(strings.TrimSpace(ap.Decision), "deny") {
			denied++
		}
	}
	switch {
	case denied == 0:
		return fmt.Sprintf(tr("%d permissions approved"), total)
	case denied == total:
		return fmt.Sprintf(tr("%d permissions rejected"), total)
	default:
		return fmt.Sprintf(tr("%d permissions handled (%d rejected)"), total, denied)
	}
}

// HasAnyDeniedApproval reports whether any resolved approval in items was denied.
func HasAnyDeniedApproval(items []AgentApprovalState) bool {
	for _, ap := range items {
		if strings.EqualFold(strings.TrimSpace(ap.Decision), "deny") {
			return true
		}
	}
	return false
}

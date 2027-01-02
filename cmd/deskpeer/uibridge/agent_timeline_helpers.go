package uibridge

import (
	"fmt"
	"strings"
)

func nonEmptyTimelineID(v, fallback string) string {
	if s := strings.TrimSpace(v); s != "" {
		return s
	}
	return fallback
}

// ResolveTimelineThinkingState resolves per-block expansion and live preview
// visibility for a thinking block, honoring BlockExpanded overrides and
// message-level ThinkingExpanded fallback.
func ResolveTimelineThinkingState(msg AgentChatMessageState, item AgentTimelineItem) (expanded bool, showLivePreview bool) {
	key := nonEmptyTimelineID(item.BlockKey, item.GroupKey)
	if key != "" && msg.BlockExpanded != nil {
		if exp, ok := msg.BlockExpanded[key]; ok {
			return exp, false
		}
	}
	if msg.ThinkingUserToggled {
		return msg.ThinkingExpanded, false
	}
	if msg.ThinkingExpanded {
		return true, false
	}
	return false, msg.Streaming && item.StreamingPhase
}

// ResolveTimelineToolGroupState resolves whether a >=2 tool step group is
// expanded to show all tools, explicitly collapsed by the user, or in auto mode
// (auto-expanding active streaming tool groups, and once finished auto-showing
// only error/running tools inline under the compact group header).
func ResolveTimelineToolGroupState(msg AgentChatMessageState, item AgentTimelineItem) (allExpanded bool, explicitlyCollapsed bool, groupStreaming bool) {
	groupStreaming = item.StreamingPhase
	if !groupStreaming {
		for _, tc := range item.Tools {
			if tc.Status == "running" {
				groupStreaming = true
				break
			}
		}
	}
	key := nonEmptyTimelineID(item.GroupKey, item.BlockKey)
	if key != "" && msg.BlockExpanded != nil {
		if exp, ok := msg.BlockExpanded[key]; ok {
			return exp, !exp, groupStreaming
		}
	}
	if msg.ToolsUserToggled {
		return msg.ToolsExpanded, !msg.ToolsExpanded, groupStreaming
	}
	if msg.Streaming && groupStreaming {
		return true, false, true
	}
	return false, false, groupStreaming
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

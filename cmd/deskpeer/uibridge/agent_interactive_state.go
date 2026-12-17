package uibridge

import (
	"fmt"
	"strings"
)

// AgentApprovalOptionState represents one selectable option on an inline permission card.
type AgentApprovalOptionState struct {
	ID          string
	Label       string
	Description string
	Decision    string // "allow_once", "allow_session", "allow_always", "deny"
}

// AgentQuestionChoiceState represents one selectable choice inside an agent question.
type AgentQuestionChoiceState struct {
	ID          string
	Label       string
	Description string
	Recommended bool
}

// AgentQuestionItemState holds one question prompt, its options, and local user draft selection.
type AgentQuestionItemState struct {
	ID          string
	Header      string
	Question    string
	MultiSelect bool
	AllowOther  bool
	Secret      bool
	Options     []AgentQuestionChoiceState
	SelectedIDs []string
	OtherText   string
}

// AgentQuestionAnswerState captures the submitted answer for one question item.
type AgentQuestionAnswerState struct {
	ID             string
	Question       string
	SelectedIDs    []string
	SelectedLabels []string
	OtherText      string
}

// AgentQuestionState describes an interactive mid-turn multi-choice / input question from an Agent CLI.
type AgentQuestionState struct {
	ID        string
	TaskID    string
	RunID     string
	Title     string
	Message   string
	Questions []AgentQuestionItemState
	ExpiresAt int64
	Status    string // "", "submitted", "cancelled"
	Answers   []AgentQuestionAnswerState
}

// EffectiveMessageApprovals returns all approval cards associated with a message,
// preserving compatibility with legacy single-approval snapshots.
func EffectiveMessageApprovals(msg AgentChatMessageState) []AgentApprovalState {
	if len(msg.Approvals) > 0 {
		return msg.Approvals
	}
	if msg.Approval != nil {
		return []AgentApprovalState{*msg.Approval}
	}
	return nil
}

// HasInteractivePrompt reports whether a message has any approval or question card.
func HasInteractivePrompt(msg AgentChatMessageState) bool {
	return msg.Approval != nil || len(msg.Approvals) > 0 || len(msg.Questions) > 0
}

// FormatApprovalDecisionLabel returns a localized concise status label for an approval decision.
func FormatApprovalDecisionLabel(decision string, tr func(string) string) string {
	if tr == nil {
		tr = func(s string) string { return s }
	}
	switch strings.ToLower(strings.TrimSpace(decision)) {
	case "allow_once":
		return tr("Approved once")
	case "allow_session":
		return tr("Allowed for session")
	case "allow_always":
		return tr("Allowed always")
	case "deny":
		return tr("Rejected")
	default:
		return strings.TrimSpace(decision)
	}
}

// FormatApprovalOptionLabel returns the display label for an approval option,
// falling back to a localized label derived from Decision when Label is empty.
func FormatApprovalOptionLabel(opt AgentApprovalOptionState, tr func(string) string) string {
	if tr == nil {
		tr = func(s string) string { return s }
	}
	if lbl := strings.TrimSpace(opt.Label); lbl != "" {
		return lbl
	}
	switch strings.ToLower(strings.TrimSpace(opt.Decision)) {
	case "allow_once":
		return tr("Approve Once")
	case "allow_session":
		return tr("Allow This Session")
	case "allow_always":
		return tr("Allow Always")
	case "deny":
		return tr("Reject")
	default:
		return strings.TrimSpace(opt.ID)
	}
}

// SelectedApprovalOptionLabel returns the label of the chosen option when available.
func SelectedApprovalOptionLabel(ap AgentApprovalState) string {
	target := strings.TrimSpace(ap.OptionID)
	if target == "" {
		return ""
	}
	for _, opt := range ap.Options {
		if strings.TrimSpace(opt.ID) == target && strings.TrimSpace(opt.Label) != "" {
			return strings.TrimSpace(opt.Label)
		}
	}
	return ""
}

// IsQuestionChoiceSelected reports whether choiceID is currently selected on item.
func IsQuestionChoiceSelected(item AgentQuestionItemState, choiceID string) bool {
	want := strings.TrimSpace(choiceID)
	if want == "" {
		return false
	}
	for _, id := range item.SelectedIDs {
		if strings.TrimSpace(id) == want {
			return true
		}
	}
	return false
}

// CanSubmitAgentQuestion reports whether every question item has a valid selection or custom text.
func CanSubmitAgentQuestion(q AgentQuestionState) bool {
	if strings.TrimSpace(q.Status) != "" || len(q.Questions) == 0 {
		return false
	}
	for _, item := range q.Questions {
		if len(item.SelectedIDs) == 0 && strings.TrimSpace(item.OtherText) == "" {
			return false
		}
	}
	return true
}

// FormatQuestionAnswerSummary formats resolved answers into compact readable lines.
func FormatQuestionAnswerSummary(q AgentQuestionState, tr func(string) string) []string {
	if tr == nil {
		tr = func(s string) string { return s }
	}
	if strings.EqualFold(strings.TrimSpace(q.Status), "cancelled") {
		return []string{tr("Question skipped")}
	}
	qHeaders := make(map[string]string, len(q.Questions))
	choiceLabels := make(map[string]map[string]string, len(q.Questions))
	for _, item := range q.Questions {
		hdr := strings.TrimSpace(item.Header)
		if hdr == "" {
			hdr = strings.TrimSpace(item.Question)
		}
		qHeaders[item.ID] = hdr
		m := make(map[string]string, len(item.Options))
		for _, opt := range item.Options {
			m[opt.ID] = strings.TrimSpace(opt.Label)
		}
		choiceLabels[item.ID] = m
	}

	var lines []string
	for _, ans := range q.Answers {
		parts := make([]string, 0, len(ans.SelectedLabels)+len(ans.SelectedIDs)+1)
		if len(ans.SelectedLabels) > 0 {
			for _, lbl := range ans.SelectedLabels {
				if t := strings.TrimSpace(lbl); t != "" {
					parts = append(parts, t)
				}
			}
		} else {
			cmap := choiceLabels[ans.ID]
			for _, id := range ans.SelectedIDs {
				if lbl := cmap[id]; lbl != "" {
					parts = append(parts, lbl)
				} else if t := strings.TrimSpace(id); t != "" {
					parts = append(parts, t)
				}
			}
		}
		if other := strings.TrimSpace(ans.OtherText); other != "" {
			parts = append(parts, other)
		}
		if len(parts) == 0 {
			continue
		}
		val := strings.Join(parts, ", ")
		hdr := qHeaders[ans.ID]
		if hdr == "" {
			hdr = strings.TrimSpace(ans.Question)
		}
		if len(q.Questions) > 1 && hdr != "" {
			lines = append(lines, fmt.Sprintf("%s: %s", hdr, val))
		} else {
			lines = append(lines, val)
		}
	}
	return lines
}

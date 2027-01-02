package main

import (
	"strings"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/protocol"
)

func approvalStateFromProtocol(taskID, runID string, req *protocol.AgentApprovalRequest) *uibridge.AgentApprovalState {
	if req == nil {
		return nil
	}
	opts := make([]uibridge.AgentApprovalOptionState, 0, len(req.Options))
	for _, opt := range req.Options {
		opts = append(opts, uibridge.AgentApprovalOptionState{
			ID:          strings.TrimSpace(opt.ID),
			Label:       strings.TrimSpace(opt.Label),
			Description: strings.TrimSpace(opt.Description),
			Decision:    strings.TrimSpace(opt.Decision),
		})
	}
	return &uibridge.AgentApprovalState{
		ID:        strings.TrimSpace(req.ID),
		TaskID:    strings.TrimSpace(taskID),
		RunID:     strings.TrimSpace(runID),
		Action:    strings.TrimSpace(req.Action),
		ToolName:  strings.TrimSpace(req.ToolName),
		Title:     strings.TrimSpace(req.Title),
		Detail:    req.Detail,
		Risk:      strings.TrimSpace(req.Risk),
		Reason:    strings.TrimSpace(req.Reason),
		ExpiresAt: req.ExpiresAt,
		Decision:  strings.TrimSpace(req.Decision),
		OptionID:  strings.TrimSpace(req.OptionID),
		Options:   opts,
	}
}

func cloneApprovalState(src *uibridge.AgentApprovalState) *uibridge.AgentApprovalState {
	if src == nil {
		return nil
	}
	cp := *src
	if len(src.Options) > 0 {
		cp.Options = append([]uibridge.AgentApprovalOptionState(nil), src.Options...)
	}
	return &cp
}

func questionStateFromProtocol(taskID, runID string, req *protocol.AgentQuestionRequest) *uibridge.AgentQuestionState {
	if req == nil {
		return nil
	}
	items := make([]uibridge.AgentQuestionItemState, 0, len(req.Questions))
	for _, q := range req.Questions {
		choices := make([]uibridge.AgentQuestionChoiceState, 0, len(q.Options))
		for _, opt := range q.Options {
			choices = append(choices, uibridge.AgentQuestionChoiceState{
				ID:          strings.TrimSpace(opt.ID),
				Label:       strings.TrimSpace(opt.Label),
				Description: strings.TrimSpace(opt.Description),
				Recommended: opt.Recommended,
			})
		}
		items = append(items, uibridge.AgentQuestionItemState{
			ID:          strings.TrimSpace(q.ID),
			Header:      strings.TrimSpace(q.Header),
			Question:    strings.TrimSpace(q.Question),
			MultiSelect: q.MultiSelect,
			AllowOther:  q.AllowOther,
			Secret:      q.Secret,
			Options:     choices,
		})
	}
	answers := make([]uibridge.AgentQuestionAnswerState, 0, len(req.Answers))
	for _, ans := range req.Answers {
		answers = append(answers, uibridge.AgentQuestionAnswerState{
			ID:          strings.TrimSpace(ans.QuestionID),
			SelectedIDs: append([]string(nil), ans.Selected...),
			OtherText:   ans.OtherText,
		})
	}
	return &uibridge.AgentQuestionState{
		ID:        strings.TrimSpace(req.ID),
		TaskID:    strings.TrimSpace(taskID),
		RunID:     strings.TrimSpace(runID),
		Title:     strings.TrimSpace(req.Title),
		Message:   strings.TrimSpace(req.Message),
		Questions: items,
		ExpiresAt: req.ExpiresAt,
		Status:    strings.TrimSpace(req.Status),
		Answers:   answers,
	}
}

func cloneQuestionState(src *uibridge.AgentQuestionState) *uibridge.AgentQuestionState {
	if src == nil {
		return nil
	}
	cp := *src
	if len(src.Questions) > 0 {
		cp.Questions = make([]uibridge.AgentQuestionItemState, len(src.Questions))
		for i, item := range src.Questions {
			ic := item
			if len(item.Options) > 0 {
				ic.Options = append([]uibridge.AgentQuestionChoiceState(nil), item.Options...)
			}
			if len(item.SelectedIDs) > 0 {
				ic.SelectedIDs = append([]string(nil), item.SelectedIDs...)
			}
			cp.Questions[i] = ic
		}
	}
	if len(src.Answers) > 0 {
		cp.Answers = make([]uibridge.AgentQuestionAnswerState, len(src.Answers))
		for i, ans := range src.Answers {
			ac := ans
			if len(ans.SelectedIDs) > 0 {
				ac.SelectedIDs = append([]string(nil), ans.SelectedIDs...)
			}
			if len(ans.SelectedLabels) > 0 {
				ac.SelectedLabels = append([]string(nil), ans.SelectedLabels...)
			}
			cp.Answers[i] = ac
		}
	}
	return &cp
}

func ensureApprovalBlockLocked(msg *agentChatMessage, approvalID string) {
	id := strings.TrimSpace(approvalID)
	if msg == nil || id == "" {
		return
	}
	for _, blk := range msg.blocks {
		if blk.kind == "approval" && blk.approvalID == id {
			return
		}
	}
	if msg.text != "" {
		msg.needTextBreak = true
	}
	msg.blocks = append(msg.blocks, agentMessageBlock{kind: "approval", approvalID: id})
}

func ensureQuestionBlockLocked(msg *agentChatMessage, questionID string) {
	id := strings.TrimSpace(questionID)
	if msg == nil || id == "" {
		return
	}
	for _, blk := range msg.blocks {
		if blk.kind == "question" && blk.questionID == id {
			return
		}
	}
	if msg.text != "" {
		msg.needTextBreak = true
	}
	msg.blocks = append(msg.blocks, agentMessageBlock{kind: "question", questionID: id})
}

func upsertMessageApprovalLocked(msg *agentChatMessage, ap *uibridge.AgentApprovalState) {
	if msg == nil || ap == nil || strings.TrimSpace(ap.ID) == "" {
		return
	}
	for i, existing := range msg.approvals {
		if existing != nil && existing.ID == ap.ID {
			if ap.Decision == "" && existing.Decision != "" {
				ap.Decision = existing.Decision
				if ap.OptionID == "" {
					ap.OptionID = existing.OptionID
				}
			}
			msg.approvals[i] = ap
			msg.approval = ap
			ensureApprovalBlockLocked(msg, ap.ID)
			return
		}
	}
	msg.approvals = append(msg.approvals, ap)
	msg.approval = ap
	ensureApprovalBlockLocked(msg, ap.ID)
}

func resolveMessageApprovalLocked(msg *agentChatMessage, approvalID, decision, optionID string) bool {
	if msg == nil || strings.TrimSpace(approvalID) == "" {
		return false
	}
	changed := false
	for _, existing := range msg.approvals {
		if existing != nil && existing.ID == approvalID {
			existing.Decision = strings.TrimSpace(decision)
			if strings.TrimSpace(optionID) != "" {
				existing.OptionID = strings.TrimSpace(optionID)
			}
			changed = true
		}
	}
	if msg.approval != nil && msg.approval.ID == approvalID {
		msg.approval.Decision = strings.TrimSpace(decision)
		if strings.TrimSpace(optionID) != "" {
			msg.approval.OptionID = strings.TrimSpace(optionID)
		}
		changed = true
	}
	return changed
}

func upsertMessageQuestionLocked(msg *agentChatMessage, q *uibridge.AgentQuestionState) {
	if msg == nil || q == nil || strings.TrimSpace(q.ID) == "" {
		return
	}
	for i, existing := range msg.questions {
		if existing != nil && existing.ID == q.ID {
			if q.Status == "" && existing.Status == "" {
				draftByID := make(map[string]uibridge.AgentQuestionItemState, len(existing.Questions))
				for _, item := range existing.Questions {
					draftByID[item.ID] = item
				}
				for j := range q.Questions {
					if prev, ok := draftByID[q.Questions[j].ID]; ok {
						q.Questions[j].SelectedIDs = append([]string(nil), prev.SelectedIDs...)
						q.Questions[j].OtherText = prev.OtherText
					}
				}
			} else if q.Status == "" && existing.Status != "" {
				q.Status = existing.Status
				q.Answers = append([]uibridge.AgentQuestionAnswerState(nil), existing.Answers...)
			}
			msg.questions[i] = q
			ensureQuestionBlockLocked(msg, q.ID)
			return
		}
	}
	msg.questions = append(msg.questions, q)
	ensureQuestionBlockLocked(msg, q.ID)
}

func resolveMessageQuestionLocked(msg *agentChatMessage, taskID, runID string, req *protocol.AgentQuestionRequest) bool {
	if msg == nil || req == nil || strings.TrimSpace(req.ID) == "" {
		return false
	}
	resolved := questionStateFromProtocol(taskID, runID, req)
	for i, existing := range msg.questions {
		if existing != nil && existing.ID == resolved.ID {
			existing.Status = resolved.Status
			if len(resolved.Answers) > 0 {
				existing.Answers = resolved.Answers
			}
			if len(existing.Questions) == 0 && len(resolved.Questions) > 0 {
				existing.Questions = resolved.Questions
			}
			msg.questions[i] = existing
			ensureQuestionBlockLocked(msg, resolved.ID)
			return true
		}
	}
	msg.questions = append(msg.questions, resolved)
	ensureQuestionBlockLocked(msg, resolved.ID)
	return true
}

func (cs *controllerSession) toggleAgentApprovalsGroup(msgID, groupKey string) {
	as := cs.ensureAgentState()
	mid := strings.TrimSpace(msgID)
	gk := strings.TrimSpace(groupKey)
	if as == nil || mid == "" || gk == "" {
		return
	}
	as.mu.Lock()
	changed := false
	for _, m := range as.messages {
		if m != nil && m.id == mid {
			if m.approvalsExpanded == nil {
				m.approvalsExpanded = make(map[string]bool)
			}
			m.approvalsExpanded[gk] = !m.approvalsExpanded[gk]
			changed = true
			break
		}
	}
	as.mu.Unlock()
	if changed {
		cs.updateSessionUI(func() {})
	}
}

func (cs *controllerSession) submitApprovalDecisionOption(taskID, runID, approvalID, decision, optionID string) {
	as := cs.ensureAgentState()
	aid := strings.TrimSpace(approvalID)
	if as == nil || aid == "" {
		return
	}
	dec := strings.ToLower(strings.TrimSpace(decision))
	if !protocol.IsValidAgentApprovalDecision(dec) {
		return
	}
	optID := strings.TrimSpace(optionID)
	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:       protocol.AgentMsgApprovalDecision,
		RequestID:  protocol.NewID(),
		TaskID:     strings.TrimSpace(taskID),
		RunID:      strings.TrimSpace(runID),
		ApprovalID: aid,
		Decision:   dec,
		OptionID:   optID,
	}); err != nil {
		cs.setAgentErrText(err.Error())
		return
	}
	as.mu.Lock()
	for _, m := range as.messages {
		resolveMessageApprovalLocked(m, aid, dec, optID)
	}
	as.resolveCrewWorkerApprovalLocked(aid, dec, optID)
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) toggleAgentQuestionChoice(questionID, itemID, choiceID string) {
	as := cs.ensureAgentState()
	qid := strings.TrimSpace(questionID)
	iid := strings.TrimSpace(itemID)
	cid := strings.TrimSpace(choiceID)
	if as == nil || qid == "" || iid == "" || cid == "" {
		return
	}
	changed := false
	as.mu.Lock()
	if q := findPendingQuestionLocked(as, qid); q != nil {
		for idx := range q.Questions {
			item := &q.Questions[idx]
			if item.ID != iid {
				continue
			}
			if item.MultiSelect {
				found := -1
				for i, existing := range item.SelectedIDs {
					if existing == cid {
						found = i
						break
					}
				}
				if found >= 0 {
					item.SelectedIDs = append(item.SelectedIDs[:found], item.SelectedIDs[found+1:]...)
				} else {
					item.SelectedIDs = append(item.SelectedIDs, cid)
				}
			} else {
				item.SelectedIDs = []string{cid}
				item.OtherText = ""
			}
			changed = true
			break
		}
	}
	as.mu.Unlock()
	if changed {
		cs.updateSessionUI(func() {})
	}
}

func (cs *controllerSession) setAgentQuestionOtherText(questionID, itemID, text string) {
	as := cs.ensureAgentState()
	qid := strings.TrimSpace(questionID)
	iid := strings.TrimSpace(itemID)
	if as == nil || qid == "" || iid == "" {
		return
	}
	changed := false
	as.mu.Lock()
	if q := findPendingQuestionLocked(as, qid); q != nil {
		for idx := range q.Questions {
			item := &q.Questions[idx]
			if item.ID != iid {
				continue
			}
			if item.OtherText != text {
				item.OtherText = text
				if !item.MultiSelect && strings.TrimSpace(text) != "" {
					item.SelectedIDs = nil
				}
				changed = true
			}
			break
		}
	}
	as.mu.Unlock()
	if changed {
		cs.updateSessionUI(func() {})
	}
}

func (cs *controllerSession) submitAgentQuestionAnswer(taskID, runID, questionID string) {
	as := cs.ensureAgentState()
	qid := strings.TrimSpace(questionID)
	if as == nil || qid == "" {
		return
	}
	var protoAnswers []protocol.AgentQuestionAnswerItem
	var bridgeAnswers []uibridge.AgentQuestionAnswerState
	var effTaskID, effRunID string

	as.mu.Lock()
	q := findPendingQuestionLocked(as, qid)
	if q == nil || !uibridge.CanSubmitAgentQuestion(*q) {
		as.mu.Unlock()
		return
	}
	effTaskID = nonEmptyString(strings.TrimSpace(taskID), q.TaskID)
	effRunID = nonEmptyString(strings.TrimSpace(runID), q.RunID)
	protoAnswers = make([]protocol.AgentQuestionAnswerItem, 0, len(q.Questions))
	bridgeAnswers = make([]uibridge.AgentQuestionAnswerState, 0, len(q.Questions))
	for _, item := range q.Questions {
		labelByID := make(map[string]string, len(item.Options))
		for _, opt := range item.Options {
			labelByID[opt.ID] = opt.Label
		}
		selIDs := append([]string(nil), item.SelectedIDs...)
		selLabels := make([]string, 0, len(selIDs))
		for _, id := range selIDs {
			if lbl := strings.TrimSpace(labelByID[id]); lbl != "" {
				selLabels = append(selLabels, lbl)
			} else {
				selLabels = append(selLabels, id)
			}
		}
		other := strings.TrimSpace(item.OtherText)
		protoAnswers = append(protoAnswers, protocol.AgentQuestionAnswerItem{
			QuestionID: item.ID,
			Selected:   selIDs,
			OtherText:  other,
		})
		bridgeAnswers = append(bridgeAnswers, uibridge.AgentQuestionAnswerState{
			ID:             item.ID,
			Question:       item.Question,
			SelectedIDs:    append([]string(nil), selIDs...),
			SelectedLabels: append([]string(nil), selLabels...),
			OtherText:      other,
		})
	}
	as.mu.Unlock()

	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:       protocol.AgentMsgQuestionAnswer,
		RequestID:  protocol.NewID(),
		TaskID:     effTaskID,
		RunID:      effRunID,
		QuestionID: qid,
		Answers:    protoAnswers,
	}); err != nil {
		cs.setAgentErrText(err.Error())
		return
	}
	as.mu.Lock()
	if q2 := findPendingQuestionLocked(as, qid); q2 != nil {
		q2.Status = protocol.AgentQuestionStatusSubmitted
		q2.Answers = bridgeAnswers
		as.chatScrollSeq++
	}
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) cancelAgentQuestion(taskID, runID, questionID string) {
	as := cs.ensureAgentState()
	qid := strings.TrimSpace(questionID)
	if as == nil || qid == "" {
		return
	}
	as.mu.Lock()
	q := findPendingQuestionLocked(as, qid)
	if q == nil {
		as.mu.Unlock()
		return
	}
	effTaskID := nonEmptyString(strings.TrimSpace(taskID), q.TaskID)
	effRunID := nonEmptyString(strings.TrimSpace(runID), q.RunID)
	as.mu.Unlock()

	if err := cs.sendAgentMsg(protocol.AgentMessage{
		Type:       protocol.AgentMsgQuestionAnswer,
		RequestID:  protocol.NewID(),
		TaskID:     effTaskID,
		RunID:      effRunID,
		QuestionID: qid,
		Cancelled:  true,
	}); err != nil {
		cs.setAgentErrText(err.Error())
		return
	}
	as.mu.Lock()
	if q2 := findPendingQuestionLocked(as, qid); q2 != nil {
		q2.Status = protocol.AgentQuestionStatusCancelled
		as.chatScrollSeq++
	}
	as.mu.Unlock()
	cs.updateSessionUI(func() {})
}

func findPendingQuestionLocked(as *sessionAgentState, questionID string) *uibridge.AgentQuestionState {
	if as == nil || strings.TrimSpace(questionID) == "" {
		return nil
	}
	for i := len(as.messages) - 1; i >= 0; i-- {
		for _, q := range as.messages[i].questions {
			if q != nil && q.ID == questionID && strings.TrimSpace(q.Status) == "" {
				return q
			}
		}
	}
	return as.findCrewWorkerPendingQuestionLocked(questionID)
}

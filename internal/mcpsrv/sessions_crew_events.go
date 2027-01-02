package mcpsrv

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
)

func (s *mcpSession) fetchAgentCrewList(ctx context.Context, cwd string) ([]protocol.AgentCrewRunSummary, error) {
	ch := make(chan agentCrewListWaitResult, 1)
	reqID := "cl-" + protocol.NewID()[:8]
	s.agentMu.Lock()
	s.agentCrewWaiter = append(s.agentCrewWaiter, ch)
	s.agentMu.Unlock()

	removeWaiter := func() {
		s.agentMu.Lock()
		keep := s.agentCrewWaiter[:0]
		for _, w := range s.agentCrewWaiter {
			if w != ch {
				keep = append(keep, w)
			}
		}
		s.agentCrewWaiter = keep
		s.agentMu.Unlock()
	}

	if err := s.sendAgentMsg(ctx, protocol.AgentMessage{
		Type:      protocol.AgentMsgCrewList,
		RequestID: reqID,
		Cwd:       strings.TrimSpace(cwd),
	}); err != nil {
		removeWaiter()
		return nil, err
	}

	waitCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	select {
	case res := <-ch:
		if res.err != nil {
			return nil, res.err
		}
		return res.crews, nil
	case <-s.doneCh():
		removeWaiter()
		return nil, errors.New("remote session disconnected while listing Agent Crew runs")
	case <-waitCtx.Done():
		removeWaiter()
		s.agentMu.Lock()
		out := make([]protocol.AgentCrewRunSummary, 0, len(s.agentCrewCache))
		for _, c := range s.agentCrewCache {
			out = append(out, c)
		}
		s.agentMu.Unlock()
		return out, nil
	}
}

func formatCrewMCPStatus(snap protocol.AgentCrewRunSummary, background, timedOut bool) map[string]any {
	st := strings.ToLower(strings.TrimSpace(snap.Status))
	ok := st != protocol.AgentCrewStatusFailed && st != protocol.AgentCrewStatusCancelled && !timedOut
	completedTasks := 0
	for _, t := range snap.Tasks {
		if strings.EqualFold(strings.TrimSpace(t.Status), protocol.AgentCrewTaskStatusCompleted) {
			completedTasks++
		}
	}
	resp := map[string]any{
		"ok":                  ok,
		"crew_mode":           true,
		"crew_id":             snap.CrewID,
		"task_id":             snap.CrewID,
		"status":              snap.Status,
		"coordinator_id":      snap.CoordinatorID,
		"coordinator_task_id": snap.CoordinatorTaskID,
		"remote_session_id":   snap.ConversationID,
		"completed_tasks":     completedTasks,
		"total_tasks":         len(snap.Tasks),
		"merge_clean":         snap.MergeClean,
		"changed_files":       snap.TotalChangedFiles,
		"additions":           snap.TotalAdditions,
		"deletions":           snap.TotalDeletions,
		"needs_you_count":     snap.NeedsYouCount,
		"output":              snap.StatusNote,
		"crew":                snap,
	}
	if background {
		resp["background"] = true
	}
	if timedOut {
		resp["timed_out"] = true
	}
	if snap.IntegrationPath != "" {
		resp["integration_path"] = snap.IntegrationPath
	}
	if snap.Error != "" {
		resp["error"] = snap.Error
	}
	return resp
}

func (s *mcpSession) handleCrewAgentMessage(msg protocol.AgentMessage) {
	switch msg.Type {
	case protocol.AgentMsgCrewListResult:
		crewsCopy := append([]protocol.AgentCrewRunSummary(nil), msg.Crews...)
		s.agentMu.Lock()
		for _, cr := range crewsCopy {
			s.cacheCrewSummaryLocked(cr)
		}
		waiters := s.agentCrewWaiter
		s.agentCrewWaiter = nil
		s.agentMu.Unlock()
		for _, ch := range waiters {
			select {
			case ch <- agentCrewListWaitResult{reqID: msg.RequestID, crews: crewsCopy}:
			default:
			}
		}

	case protocol.AgentMsgCrewSnapshot:
		if msg.Crew == nil || strings.TrimSpace(msg.Crew.CrewID) == "" {
			return
		}
		snap := *msg.Crew
		var postActions []func()

		s.agentMu.Lock()
		s.cacheCrewSummaryLocked(snap)
		col := s.agentCrewActive
		if col == nil || (col.crewID != "" && col.crewID != snap.CrewID && col.reqID != msg.RequestID) {
			s.agentMu.Unlock()
			return
		}
		col.crewID = snap.CrewID
		col.latest = snap
		col.hasLatest = true
		if !col.startedNotified {
			col.startedNotified = true
			select {
			case col.startedCh <- snap:
			default:
			}
		}

		blockedApproval := ""
		for _, w := range snap.Workers {
			if w.PendingApproval != nil && w.PendingApproval.ID != "" && w.PendingApproval.Decision == "" {
				ap := *w.PendingApproval
				if shouldMCPAutoApprove(col.mode, ap) {
					if !col.autoApprovedIDs[ap.ID] {
						col.autoApprovedIDs[ap.ID] = true
						dec, optID := agentcli.SelectAutoApproveOption(ap)
						if dec == "" {
							dec = protocol.AgentApprovalAllowOnce
						}
						bgID := w.BackgroundTaskID
						postActions = append(postActions, func() {
							_ = s.sendAgentMsg(context.Background(), protocol.AgentMessage{
								Type:       protocol.AgentMsgApprovalDecision,
								TaskID:     bgID,
								ApprovalID: ap.ID,
								Decision:   dec,
								OptionID:   optID,
							})
						})
					}
				} else {
					blockedApproval = fmt.Sprintf("worker %s requested interactive approval (%s)", firstNonEmpty(w.Label, w.DispatchID), firstNonEmpty(ap.Title, ap.Reason, ap.Action))
				}
			}
			if w.PendingQuestion != nil && w.PendingQuestion.ID != "" && w.PendingQuestion.Status == "" {
				blockedApproval = fmt.Sprintf("worker %s asked an interactive question (%s)", firstNonEmpty(w.Label, w.DispatchID), firstNonEmpty(w.PendingQuestion.Title, "clarification required"))
			}
		}

		st := strings.ToLower(strings.TrimSpace(snap.Status))
		var outcome *crewCollectorOutcome
		switch st {
		case protocol.AgentCrewStatusReadyToApply, protocol.AgentCrewStatusApplied:
			outcome = &crewCollectorOutcome{summary: snap, hasSnap: true}
		case protocol.AgentCrewStatusFailed:
			outcome = &crewCollectorOutcome{
				summary: snap, hasSnap: true,
				errMsg: firstNonEmpty(snap.Error, snap.StatusNote, "remote Agent Crew run failed"),
			}
		case protocol.AgentCrewStatusCancelled:
			outcome = &crewCollectorOutcome{
				summary: snap, hasSnap: true,
				errMsg: firstNonEmpty(snap.Error, snap.StatusNote, "remote Agent Crew run was cancelled"),
			}
		case protocol.AgentCrewStatusNeedsYou:
			openGateQ := ""
			for _, g := range snap.Gates {
				if g.Status == "" || g.Status == protocol.AgentCrewGateStatusOpen {
					openGateQ = g.Question
					break
				}
			}
			if openGateQ != "" {
				outcome = &crewCollectorOutcome{
					summary: snap, hasSnap: true,
					errMsg: fmt.Sprintf("remote Agent Crew %s requires user decision gate: %s", snap.CrewID, openGateQ),
				}
			} else if blockedApproval != "" {
				outcome = &crewCollectorOutcome{
					summary: snap, hasSnap: true,
					errMsg: fmt.Sprintf("remote Agent Crew %s paused on interactive prompt (%s); re-run with permission_mode='approve-for-me' or 'full-access' or background=true", snap.CrewID, blockedApproval),
				}
			}
		}
		if outcome != nil {
			s.agentCrewActive = nil
			outVal := *outcome
			postActions = append(postActions, func() {
				select {
				case col.doneCh <- outVal:
				default:
				}
			})
		}
		s.agentMu.Unlock()

		for _, fn := range postActions {
			fn()
		}
	}
}

func (s *mcpSession) handleCrewAgentErrorLocked(msg protocol.AgentMessage, errText string) (func(), bool) {
	if len(s.agentCrewWaiter) > 0 && strings.HasPrefix(msg.RequestID, "cl-") {
		waiters := s.agentCrewWaiter
		s.agentCrewWaiter = nil
		return func() {
			for _, ch := range waiters {
				select {
				case ch <- agentCrewListWaitResult{reqID: msg.RequestID, err: errors.New(errText)}:
				default:
				}
			}
		}, true
	}
	col := s.agentCrewActive
	if col != nil && (strings.HasPrefix(msg.RequestID, "crw-") || (col.reqID != "" && msg.RequestID == col.reqID) || (col.crewID != "" && msg.CrewID == col.crewID)) {
		s.agentCrewActive = nil
		out := crewCollectorOutcome{
			summary:   col.latest,
			hasSnap:   col.hasLatest,
			errorCode: msg.ErrorCode,
			errMsg:    errText,
		}
		return func() {
			select {
			case col.doneCh <- out:
			default:
			}
		}, true
	}
	return nil, false
}

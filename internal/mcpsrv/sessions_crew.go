package mcpsrv

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

type agentCrewListWaitResult struct {
	reqID string
	crews []protocol.AgentCrewRunSummary
	err   error
}

type crewCollectorOutcome struct {
	summary   protocol.AgentCrewRunSummary
	hasSnap   bool
	errorCode string
	errMsg    string
}

type agentCrewCollector struct {
	reqID           string
	crewID          string
	mode            string
	latest          protocol.AgentCrewRunSummary
	hasLatest       bool
	autoApprovedIDs map[string]bool
	startedNotified bool
	startedCh       chan protocol.AgentCrewRunSummary
	doneCh          chan crewCollectorOutcome
}

func isMCPCrewComputeActive(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case protocol.AgentCrewStatusPlanning,
		protocol.AgentCrewStatusWaitingWorkers,
		protocol.AgentCrewStatusWakingBrain,
		protocol.AgentCrewStatusReviewing:
		return true
	default:
		return false
	}
}

func (s *mcpSession) cacheCrewSummaryLocked(sum protocol.AgentCrewRunSummary) {
	id := strings.TrimSpace(sum.CrewID)
	if id == "" {
		return
	}
	if s.agentCrewCache == nil {
		s.agentCrewCache = make(map[string]protocol.AgentCrewRunSummary)
	}
	s.agentCrewCache[id] = sum
}

func (s *mcpSession) isKnownCrewID(id string) bool {
	clean := strings.TrimSpace(id)
	if clean == "" {
		return false
	}
	s.agentMu.Lock()
	defer s.agentMu.Unlock()
	if s.agentCrewActive != nil && s.agentCrewActive.crewID == clean {
		return true
	}
	if s.agentCrewCache != nil {
		_, ok := s.agentCrewCache[clean]
		return ok
	}
	return false
}

func (s *mcpSession) shouldRouteAgentRunToCrew(req AgentRunRequest) bool {
	if req.CrewMode || strings.TrimSpace(req.CrewID) != "" {
		return true
	}
	tid := strings.TrimSpace(req.TaskID)
	if tid != "" && (strings.TrimSpace(req.Prompt) == "" || req.Cancel) {
		if strings.HasPrefix(tid, "crew-") || s.isKnownCrewID(tid) {
			return true
		}
	}
	return false
}

func sanitizeMCPCrewAllowedAgents(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		id := strings.TrimSpace(raw)
		if id == "" || len(id) > 256 {
			continue
		}
		key := strings.ToLower(id)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, id)
		if len(out) >= protocol.AgentMaxCrewAllowedAgents {
			break
		}
	}
	return out
}

func clampMCPCrewMaxParallel(v int) int {
	if v <= 0 {
		return 0
	}
	if v > protocol.AgentMaxCrewParallel {
		return protocol.AgentMaxCrewParallel
	}
	return v
}

func (b *LiveBackend) agentRunCrew(ctx context.Context, s *mcpSession, req AgentRunRequest, normMode string) (map[string]any, error) {
	targetCrewID := firstNonEmpty(req.CrewID, req.TaskID)
	prompt := strings.TrimSpace(req.Prompt)
	agentID := strings.TrimSpace(req.AgentID)

	if req.Cancel {
		if targetCrewID == "" {
			s.agentMu.Lock()
			if s.agentCrewActive != nil {
				targetCrewID = s.agentCrewActive.crewID
			} else {
				for id, cr := range s.agentCrewCache {
					if isMCPCrewComputeActive(cr.Status) || cr.Status == protocol.AgentCrewStatusNeedsYou {
						targetCrewID = id
						break
					}
				}
			}
			s.agentMu.Unlock()
		}
		if targetCrewID == "" {
			return nil, errors.New("crew_id (or task_id) is required to cancel a Crew run")
		}
		if err := s.sendAgentMsg(ctx, protocol.AgentMessage{
			Type:       protocol.AgentMsgCrewAction,
			RequestID:  "crw-" + protocol.NewID()[:8],
			CrewID:     targetCrewID,
			CrewAction: protocol.AgentCrewActionCancel,
		}); err != nil {
			return nil, err
		}
		return map[string]any{
			"ok":        true,
			"cancelled": true,
			"crew_mode": true,
			"crew_id":   targetCrewID,
			"task_id":   targetCrewID,
		}, nil
	}

	if prompt == "" && targetCrewID != "" {
		return b.pollAgentCrewByID(ctx, s, targetCrewID, req.Cwd, normMode, req.TimeoutSec)
	}

	if agentID == "" || prompt == "" {
		return nil, errors.New("agent_id and prompt are required")
	}

	crewID := firstNonEmpty(req.CrewID, req.TaskID, "crew-"+protocol.NewID()[:10])
	reqID := "crw-" + protocol.NewID()[:10]
	col := &agentCrewCollector{
		reqID:           reqID,
		crewID:          crewID,
		mode:            normMode,
		autoApprovedIDs: make(map[string]bool),
		startedCh:       make(chan protocol.AgentCrewRunSummary, 1),
		doneCh:          make(chan crewCollectorOutcome, 1),
	}

	s.agentMu.Lock()
	if s.agentRunActive != nil || s.agentCrewActive != nil {
		s.agentMu.Unlock()
		return nil, errors.New("another remote AI Agent or Crew run is already in progress on this session")
	}
	s.agentCrewActive = col
	s.agentMu.Unlock()

	if err := s.sendAgentMsg(ctx, protocol.AgentMessage{
		Type:           protocol.AgentMsgCrewStart,
		RequestID:      reqID,
		CrewID:         crewID,
		AgentID:        agentID,
		Cwd:            strings.TrimSpace(req.Cwd),
		Prompt:         prompt,
		Model:          strings.TrimSpace(req.Model),
		Mode:           normMode,
		ConversationID: strings.TrimSpace(req.RemoteSessionID),
		AllowedAgents:  sanitizeMCPCrewAllowedAgents(req.AllowedAgents),
		MaxParallel:    clampMCPCrewMaxParallel(req.MaxParallel),
	}); err != nil {
		s.agentMu.Lock()
		if s.agentCrewActive == col {
			s.agentCrewActive = nil
		}
		s.agentMu.Unlock()
		return nil, err
	}

	if req.Background {
		startTimer := time.NewTimer(2500 * time.Millisecond)
		defer startTimer.Stop()
		select {
		case out := <-col.doneCh:
			if out.errMsg != "" {
				return nil, errors.New(out.errMsg)
			}
			return formatCrewMCPStatus(out.summary, true, false), nil
		case snap := <-col.startedCh:
			s.agentMu.Lock()
			if s.agentCrewActive == col {
				s.agentCrewActive = nil
			}
			s.agentMu.Unlock()
			return formatCrewMCPStatus(snap, true, false), nil
		case <-startTimer.C:
			s.agentMu.Lock()
			snap := col.latest
			has := col.hasLatest
			if s.agentCrewActive == col {
				s.agentCrewActive = nil
			}
			s.agentMu.Unlock()
			if has {
				return formatCrewMCPStatus(snap, true, false), nil
			}
			return map[string]any{
				"ok":         true,
				"background": true,
				"crew_mode":  true,
				"crew_id":    crewID,
				"task_id":    crewID,
				"agent_id":   agentID,
				"status":     protocol.AgentCrewStatusPlanning,
			}, nil
		case <-s.doneCh():
			s.agentMu.Lock()
			if s.agentCrewActive == col {
				s.agentCrewActive = nil
			}
			s.agentMu.Unlock()
			return nil, errors.New("remote session disconnected while launching Agent Crew")
		case <-ctx.Done():
			s.agentMu.Lock()
			if s.agentCrewActive == col {
				s.agentCrewActive = nil
			}
			s.agentMu.Unlock()
			return nil, ctx.Err()
		}
	}

	return b.waitCrewCollector(ctx, s, col, req.TimeoutSec, false)
}

func (b *LiveBackend) pollAgentCrewByID(
	ctx context.Context,
	s *mcpSession,
	targetCrewID, cwd, normMode string,
	timeoutSec int,
) (map[string]any, error) {
	crews, err := s.fetchAgentCrewList(ctx, cwd)
	if err != nil {
		return nil, err
	}
	var matched *protocol.AgentCrewRunSummary
	for i := range crews {
		if crews[i].CrewID == targetCrewID || crews[i].CoordinatorTaskID == targetCrewID {
			cp := crews[i]
			matched = &cp
			break
		}
	}
	if matched == nil {
		s.agentMu.Lock()
		if cached, ok := s.agentCrewCache[targetCrewID]; ok {
			cp := cached
			matched = &cp
		}
		s.agentMu.Unlock()
	}
	if matched == nil {
		return nil, fmt.Errorf("agent crew %q not found", targetCrewID)
	}
	if timeoutSec <= 0 || !isMCPCrewComputeActive(matched.Status) {
		return formatCrewMCPStatus(*matched, true, false), nil
	}

	col := &agentCrewCollector{
		crewID:          matched.CrewID,
		mode:            normMode,
		latest:          *matched,
		hasLatest:       true,
		autoApprovedIDs: make(map[string]bool),
		startedCh:       make(chan protocol.AgentCrewRunSummary, 1),
		doneCh:          make(chan crewCollectorOutcome, 1),
	}
	s.agentMu.Lock()
	if s.agentRunActive != nil || s.agentCrewActive != nil {
		s.agentMu.Unlock()
		return formatCrewMCPStatus(*matched, true, false), nil
	}
	s.agentCrewActive = col
	s.agentMu.Unlock()

	return b.waitCrewCollector(ctx, s, col, timeoutSec, true)
}

func (b *LiveBackend) waitCrewCollector(
	ctx context.Context,
	s *mcpSession,
	col *agentCrewCollector,
	timeoutSec int,
	isPoll bool,
) (map[string]any, error) {
	timeout := time.Duration(timeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 180 * time.Second
	} else if timeout > 600*time.Second {
		timeout = 600 * time.Second
	}
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	select {
	case out := <-col.doneCh:
		if out.errMsg != "" {
			if isPoll && out.hasSnap {
				resp := formatCrewMCPStatus(out.summary, true, false)
				resp["ok"] = false
				resp["error"] = out.errMsg
				return resp, nil
			}
			return nil, errors.New(out.errMsg)
		}
		return formatCrewMCPStatus(out.summary, isPoll, false), nil
	case <-s.doneCh():
		s.agentMu.Lock()
		if s.agentCrewActive == col {
			s.agentCrewActive = nil
		}
		s.agentMu.Unlock()
		return nil, errors.New("remote session disconnected during Agent Crew execution")
	case <-waitCtx.Done():
		s.agentMu.Lock()
		snap := col.latest
		has := col.hasLatest
		effID := col.crewID
		if s.agentCrewActive == col {
			s.agentCrewActive = nil
		}
		s.agentMu.Unlock()
		if has {
			return formatCrewMCPStatus(snap, isPoll, true), nil
		}
		return map[string]any{
			"ok":        false,
			"timed_out": true,
			"crew_mode": true,
			"crew_id":   effID,
			"task_id":   effID,
		}, nil
	}
}

package agentapp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
)

var (
	agentHistoryWatchActiveInterval            = 1500 * time.Millisecond
	agentHistoryWatchIdleInterval              = 4 * time.Second
	agentHistoryWatchSlowIdleInterval          = 10 * time.Second
	agentHistoryWatchSlowIdleAfter             = 2 * time.Minute
	agentHistoryWatchInProgressRecheckInterval = 30 * time.Second
	agentHistoryWatchNowFn                     = time.Now
)

type agentHistoryWatchConfig struct {
	activeInterval    time.Duration
	idleInterval      time.Duration
	slowIdleInterval  time.Duration
	slowIdleAfter     time.Duration
	inProgressRecheck time.Duration
	nowFn             func() time.Time
}

func (c agentHistoryWatchConfig) now() time.Time {
	if c.nowFn != nil {
		return c.nowFn()
	}
	return time.Now()
}

func snapshotAgentHistoryWatchConfig() agentHistoryWatchConfig {
	cfg := agentHistoryWatchConfig{
		activeInterval:    agentHistoryWatchActiveInterval,
		idleInterval:      agentHistoryWatchIdleInterval,
		slowIdleInterval:  agentHistoryWatchSlowIdleInterval,
		slowIdleAfter:     agentHistoryWatchSlowIdleAfter,
		inProgressRecheck: agentHistoryWatchInProgressRecheckInterval,
		nowFn:             agentHistoryWatchNowFn,
	}
	if cfg.activeInterval <= 0 {
		cfg.activeInterval = 1500 * time.Millisecond
	}
	if cfg.idleInterval <= 0 {
		cfg.idleInterval = 4 * time.Second
	}
	if cfg.slowIdleInterval <= 0 {
		cfg.slowIdleInterval = 10 * time.Second
	}
	if cfg.slowIdleAfter <= 0 {
		cfg.slowIdleAfter = 2 * time.Minute
	}
	if cfg.inProgressRecheck <= 0 {
		cfg.inProgressRecheck = 30 * time.Second
	}
	if cfg.nowFn == nil {
		cfg.nowFn = time.Now
	}
	return cfg
}

type agentHistoryWatcher struct {
	convID string
	cancel context.CancelFunc
	done   chan struct{}
}

func (s *liveSession) canEmitHistoryWatchSnapshot(watchSeq uint64, agentID, convID string) bool {
	if s == nil || s.isAgentClosed() || s.agentRunInFlight.Load() {
		return false
	}
	s.agentMu.Lock()
	seqOK := s.agentHistoryWatchSeq == watchSeq
	s.agentMu.Unlock()
	if !seqOK {
		return false
	}
	if s.agent != nil && strings.TrimSpace(convID) != "" {
		if mgr := s.agent.ensureAgentTaskManager(); mgr != nil && mgr.HasActiveConversation(agentID, convID) {
			return false
		}
	}
	return true
}

func (s *liveSession) bumpAgentHistoryWatchSeq() uint64 {
	if s == nil {
		return 0
	}
	s.agentMu.Lock()
	s.agentHistoryWatchSeq++
	seq := s.agentHistoryWatchSeq
	s.agentMu.Unlock()
	return seq
}

func (s *liveSession) stopAgentHistoryWatch() {
	if s == nil {
		return
	}
	s.agentMu.Lock()
	s.agentHistoryWatchSeq++
	w := s.agentHistoryWatch
	s.agentHistoryWatch = nil
	s.agentMu.Unlock()
	if w != nil && w.cancel != nil {
		w.cancel()
		if w.done != nil {
			select {
			case <-w.done:
			case <-time.After(500 * time.Millisecond):
			}
		}
	}
}

func (s *liveSession) startAgentHistoryWatch(
	seq uint64,
	agentID, agentKind, realCwd, convID string,
	limit int,
	initial agentcli.TranscriptResult,
	initialFP string,
) {
	if s == nil || s.agent == nil || s.isAgentClosed() || !s.isOwnerSession() || s.agentRunInFlight.Load() {
		return
	}
	convID = strings.TrimSpace(convID)
	if convID == "" {
		s.stopAgentHistoryWatch()
		return
	}
	if mgr := s.agent.ensureAgentTaskManager(); mgr != nil && mgr.HasActiveConversation(agentID, convID) {
		return
	}

	cfg := snapshotAgentHistoryWatchConfig()
	ctx, cancel := context.WithCancel(s.sessionContext())
	done := make(chan struct{})
	next := &agentHistoryWatcher{convID: convID, cancel: cancel, done: done}

	s.agentMu.Lock()
	watchSeq := seq
	if watchSeq == 0 {
		watchSeq = s.agentHistoryWatchSeq
	}
	if s.agentClosed || watchSeq != s.agentHistoryWatchSeq || s.agentRunInFlight.Load() {
		s.agentMu.Unlock()
		cancel()
		close(done)
		return
	}
	prev := s.agentHistoryWatch
	s.agentHistoryWatch = next
	s.agentWG.Add(1)
	s.agentMu.Unlock()

	if prev != nil && prev.cancel != nil {
		prev.cancel()
	}

	go func() {
		defer s.agentWG.Done()
		s.runAgentHistoryWatchLoop(ctx, done, next, watchSeq, cfg, agentID, agentKind, realCwd, convID, limit, initial, initialFP)
	}()
}

func (s *liveSession) runAgentHistoryWatchLoop(
	ctx context.Context,
	done chan struct{},
	self *agentHistoryWatcher,
	watchSeq uint64,
	cfg agentHistoryWatchConfig,
	agentID, agentKind, realCwd, convID string,
	limit int,
	initial agentcli.TranscriptResult,
	initialFP string,
) {
	defer close(done)
	defer func() {
		s.agentMu.Lock()
		if s.agentHistoryWatch == self {
			s.agentHistoryWatch = nil
		}
		s.agentMu.Unlock()
	}()

	lastFP := initialFP
	lastDigest := transcriptResultDigest(initial)
	inProgress := initial.InProgress
	activeUntil := initial.ActiveUntil
	now := cfg.now()
	idleSince := now
	lastFullLoad := now

	nextDelay := func() time.Duration {
		if inProgress {
			if !activeUntil.IsZero() {
				rem := activeUntil.Sub(cfg.now())
				if rem > 0 && rem < cfg.activeInterval {
					if rem < 25*time.Millisecond {
						return 25 * time.Millisecond
					}
					return rem
				}
			}
			return cfg.activeInterval
		}
		if cfg.now().Sub(idleSince) >= cfg.slowIdleAfter {
			return cfg.slowIdleInterval
		}
		return cfg.idleInterval
	}

	timer := time.NewTimer(nextDelay())
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}

		if !s.isOwnerSession() || s.isExternalController() || !s.canEmitHistoryWatchSnapshot(watchSeq, agentID, convID) {
			return
		}
		if _, _, allowed := s.evaluateAgentPolicyStillAllowed(agentID, realCwd); !allowed {
			return
		}
		policy, _, err := s.loadEffectiveAgentPolicy()
		if err != nil || !policy.Enabled {
			return
		}

		fp := s.agent.fingerprintAgentConversationTranscript(policy, agentKind, realCwd, convID)
		if fp == lastFP {
			if !inProgress {
				timer.Reset(nextDelay())
				continue
			}
			currNow := cfg.now()
			if !activeUntil.IsZero() {
				if currNow.Before(activeUntil) {
					timer.Reset(nextDelay())
					continue
				}
			} else if currNow.Sub(lastFullLoad) < cfg.inProgressRecheck {
				timer.Reset(nextDelay())
				continue
			}
		}

		res, err := s.agent.loadAgentConversationTranscript(policy, agentKind, realCwd, convID, limit)
		currNow := cfg.now()
		lastFullLoad = currNow
		if ctx.Err() != nil || !s.canEmitHistoryWatchSnapshot(watchSeq, agentID, convID) {
			return
		}
		if err != nil {
			code := agentCLIErrorCode(err)
			if code == "workspace_not_allowed" || code == "no_allowed_roots" || code == "agent_not_allowed" || code == "disabled" {
				return
			}
			timer.Reset(nextDelay())
			continue
		}

		lastFP = fp
		digest := transcriptResultDigest(res)
		if res.InProgress || digest != lastDigest {
			idleSince = currNow
		}
		inProgress = res.InProgress
		activeUntil = res.ActiveUntil
		if inProgress && !activeUntil.IsZero() && !currNow.Before(activeUntil) {
			activeUntil = currNow.Add(cfg.inProgressRecheck)
		}

		if digest != lastDigest {
			if ctx.Err() != nil || !s.canEmitHistoryWatchSnapshot(watchSeq, agentID, convID) {
				return
			}
			if _, _, allowed := s.evaluateAgentPolicyStillAllowed(agentID, realCwd); !allowed {
				return
			}
			lastDigest = digest
			s.sendAgentMsgCtx(ctx, protocol.AgentMessage{
				Type:           protocol.AgentMsgHistoryMessages,
				Refresh:        true,
				AgentID:        agentID,
				Cwd:            realCwd,
				ConversationID: convID,
				Messages:       res.Messages,
				HasMore:        res.HasMore,
				TotalMessages:  res.TotalMessages,
				InProgress:     res.InProgress,
			})
		}

		timer.Reset(nextDelay())
	}
}

func transcriptResultDigest(res agentcli.TranscriptResult) string {
	payload := struct {
		InProgress    bool                           `json:"in_progress"`
		HasMore       bool                           `json:"has_more"`
		TotalMessages int                            `json:"total_messages"`
		Messages      []protocol.AgentHistoryMessage `json:"messages"`
	}{
		InProgress:    res.InProgress,
		HasMore:       res.HasMore,
		TotalMessages: res.TotalMessages,
		Messages:      res.Messages,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

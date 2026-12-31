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
	agentHistoryWatchActiveInterval   = 1500 * time.Millisecond
	agentHistoryWatchIdleInterval     = 4 * time.Second
	agentHistoryWatchSlowIdleInterval = 10 * time.Second
	agentHistoryWatchSlowIdleAfter    = 2 * time.Minute
)

type agentHistoryWatchConfig struct {
	activeInterval   time.Duration
	idleInterval     time.Duration
	slowIdleInterval time.Duration
	slowIdleAfter    time.Duration
}

func snapshotAgentHistoryWatchConfig() agentHistoryWatchConfig {
	cfg := agentHistoryWatchConfig{
		activeInterval:   agentHistoryWatchActiveInterval,
		idleInterval:     agentHistoryWatchIdleInterval,
		slowIdleInterval: agentHistoryWatchSlowIdleInterval,
		slowIdleAfter:    agentHistoryWatchSlowIdleAfter,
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
	return cfg
}

type agentHistoryWatcher struct {
	convID string
	cancel context.CancelFunc
	done   chan struct{}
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
	if s == nil || s.agent == nil || s.isAgentClosed() || s.isExternalGuest() || s.agentRunInFlight.Load() {
		return
	}
	convID = strings.TrimSpace(convID)
	if convID == "" {
		s.stopAgentHistoryWatch()
		return
	}

	cfg := snapshotAgentHistoryWatchConfig()
	ctx, cancel := context.WithCancel(s.sessionContext())
	done := make(chan struct{})
	next := &agentHistoryWatcher{convID: convID, cancel: cancel, done: done}

	s.agentMu.Lock()
	if s.agentClosed || (seq != 0 && seq != s.agentHistoryWatchSeq) || s.agentRunInFlight.Load() {
		s.agentMu.Unlock()
		cancel()
		close(done)
		return
	}
	prev := s.agentHistoryWatch
	s.agentHistoryWatch = next
	s.agentMu.Unlock()

	if prev != nil && prev.cancel != nil {
		prev.cancel()
	}

	go s.runAgentHistoryWatchLoop(ctx, done, next, cfg, agentID, agentKind, realCwd, convID, limit, initial, initialFP)
}

func (s *liveSession) runAgentHistoryWatchLoop(
	ctx context.Context,
	done chan struct{},
	self *agentHistoryWatcher,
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
	idleSince := time.Now()

	nextDelay := func() time.Duration {
		if inProgress {
			return cfg.activeInterval
		}
		if time.Since(idleSince) >= cfg.slowIdleAfter {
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

		if s.isAgentClosed() || s.isExternalGuest() || s.agentRunInFlight.Load() {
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
		if fp == lastFP && !inProgress {
			timer.Reset(nextDelay())
			continue
		}

		res, err := s.agent.loadAgentConversationTranscript(policy, agentKind, realCwd, convID, limit)
		if ctx.Err() != nil || s.isAgentClosed() || s.agentRunInFlight.Load() {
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
			idleSince = time.Now()
		}
		inProgress = res.InProgress

		if digest != lastDigest {
			if ctx.Err() != nil || s.isAgentClosed() || s.agentRunInFlight.Load() {
				return
			}
			lastDigest = digest
			s.sendAgentMsg(protocol.AgentMessage{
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

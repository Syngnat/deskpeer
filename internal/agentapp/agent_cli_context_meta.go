package agentapp

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
)

func (a *agent) effectiveAgentSessionMetaPath() string {
	if p := strings.TrimSpace(os.Getenv("DESKPEER_AGENT_CLI_SESSION_META_PATH")); p != "" {
		return p
	}
	if a != nil && strings.TrimSpace(a.agentPolicyPath) != "" {
		return filepath.Join(filepath.Dir(strings.TrimSpace(a.agentPolicyPath)), "agent-cli-session-meta.json")
	}
	return agentcli.EffectiveSessionMetaPath()
}

func (s *liveSession) handleAgentWorkspaceContext(msg protocol.AgentMessage) {
	if s.isAgentClosed() {
		return
	}
	_, realCwd, err := s.resolveAgentWorkspaceOnly(msg.Cwd)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", "", agentCLIErrorCode(err), err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(s.sessionContext(), 10*time.Second)
	defer cancel()
	allowUserHome := s.canManageAgentRoots()
	home := ""
	if allowUserHome && s.agent != nil {
		home = s.agent.agentNativeHome
	}
	info := agentcli.InspectWorkspaceContextScoped(ctx, home, realCwd, msg.AgentID, allowUserHome)
	s.sendAgentMsg(protocol.AgentMessage{
		Type:             protocol.AgentMsgWorkspaceContextResult,
		RequestID:        msg.RequestID,
		Cwd:              realCwd,
		AgentID:          msg.AgentID,
		WorkspaceContext: &info,
	})
}

func (s *liveSession) handleAgentSessionMetaUpdate(msg protocol.AgentMessage) {
	if s.isAgentClosed() {
		return
	}
	if !s.canManageAgentRoots() {
		s.sendAgentError(msg.RequestID, "", msg.AgentID, "forbidden", "Session management is restricted to the trusted account owner.")
		return
	}
	var titlePtr *string
	if strings.TrimSpace(msg.Title) != "" || (msg.Pinned == nil && msg.Deleted == nil) {
		t := msg.Title
		titlePtr = &t
	}
	metaPath := s.agent.effectiveAgentSessionMetaPath()
	entry, err := agentcli.UpdateSessionMeta(metaPath, msg.AgentID, msg.ConversationID, msg.Pinned, msg.Deleted, titlePtr)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", msg.AgentID, "invalid_request", err.Error())
		return
	}
	pinCopy := entry.Pinned
	delCopy := entry.Deleted
	s.sendAgentMsg(protocol.AgentMessage{
		Type:           protocol.AgentMsgSessionMetaResult,
		RequestID:      msg.RequestID,
		AgentID:        entry.AgentID,
		ConversationID: entry.ConversationID,
		Pinned:         &pinCopy,
		Deleted:        &delCopy,
		Title:          entry.Title,
		OK:             true,
		Message:        "Updated session metadata.",
	})
}

func (s *liveSession) applySessionMetaToHistory(items []protocol.AgentHistoryItem) []protocol.AgentHistoryItem {
	if len(items) == 0 {
		return items
	}
	var metaPath string
	if s != nil && s.agent != nil {
		metaPath = s.agent.effectiveAgentSessionMetaPath()
	} else {
		metaPath = agentcli.EffectiveSessionMetaPath()
	}
	meta, err := agentcli.LoadSessionMeta(metaPath)
	if err != nil || len(meta) == 0 {
		return items
	}
	return agentcli.ApplySessionMetaOverlay(items, meta)
}

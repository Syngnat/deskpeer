package agentapp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
)

func gitCockpitErrorCode(err error) string {
	if errors.Is(err, agentcli.ErrNotGitRepo) {
		return "not_git_repo"
	}
	code := agentCLIErrorCode(err)
	if code != string(protocol.ErrorCodeAgentCLI) {
		return code
	}
	return "git_error"
}

func (s *liveSession) handleAgentGitStatus(msg protocol.AgentMessage) {
	if s.isAgentClosed() {
		return
	}
	policy, realCwd, err := s.resolveAgentWorkspaceOnly(msg.Cwd)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", "", agentCLIErrorCode(err), err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(s.sessionContext(), 15*time.Second)
	defer cancel()
	st, err := agentcli.GitStatusInfoInRoots(ctx, realCwd, policy.AllowedRoots)
	if err != nil {
		code := agentCLIErrorCode(err)
		if errors.Is(err, agentcli.ErrNotGitRepo) {
			code = "not_git_repo"
		}
		s.sendAgentError(msg.RequestID, "", "", code, err.Error())
		return
	}
	s.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgGitStatusResult,
		RequestID: msg.RequestID,
		Cwd:       realCwd,
		GitStatus: &st,
	})
}

func (s *liveSession) handleAgentGitStage(msg protocol.AgentMessage) {
	if s.isAgentClosed() {
		return
	}
	if !s.canManageAgentRoots() {
		s.sendAgentError(msg.RequestID, "", "", "forbidden", "Git write operations are restricted to the trusted account owner.")
		return
	}
	policy, realCwd, err := s.resolveAgentWorkspaceOnly(msg.Cwd)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", "", agentCLIErrorCode(err), err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(s.sessionContext(), 15*time.Second)
	defer cancel()
	if err := agentcli.GitStageFileInRoots(ctx, realCwd, msg.Path, msg.Staged, policy.AllowedRoots); err != nil {
		s.sendAgentError(msg.RequestID, "", "", gitCockpitErrorCode(err), err.Error())
		return
	}
	st, _ := agentcli.GitStatusInfoInRoots(ctx, realCwd, policy.AllowedRoots)
	verb := "Unstaged"
	if msg.Staged {
		verb = "Staged"
	}
	s.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgGitActionResult,
		RequestID: msg.RequestID,
		Cwd:       realCwd,
		Path:      msg.Path,
		Staged:    msg.Staged,
		OK:        true,
		Message:   verb + " changes.",
		GitStatus: &st,
	})
}

func (s *liveSession) handleAgentGitCommit(msg protocol.AgentMessage) {
	if s.isAgentClosed() {
		return
	}
	if !s.canManageAgentRoots() {
		s.sendAgentError(msg.RequestID, "", "", "forbidden", "Git commit is restricted to the trusted account owner.")
		return
	}
	policy, realCwd, err := s.resolveAgentWorkspaceOnly(msg.Cwd)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", "", agentCLIErrorCode(err), err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(s.sessionContext(), 20*time.Second)
	defer cancel()
	sha, err := agentcli.GitCommitInRoots(ctx, realCwd, msg.CommitMessage, policy.AllowedRoots)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", "", gitCockpitErrorCode(err), err.Error())
		return
	}
	st, _ := agentcli.GitStatusInfoInRoots(ctx, realCwd, policy.AllowedRoots)
	s.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgGitActionResult,
		RequestID: msg.RequestID,
		Cwd:       realCwd,
		CommitSHA: sha,
		OK:        true,
		Message:   "Committed " + sha,
		GitStatus: &st,
	})
}

func (s *liveSession) handleAgentGitCheckout(msg protocol.AgentMessage) {
	if s.isAgentClosed() {
		return
	}
	if !s.canManageAgentRoots() {
		s.sendAgentError(msg.RequestID, "", "", "forbidden", "Git checkout is restricted to the trusted account owner.")
		return
	}
	policy, realCwd, err := s.resolveAgentWorkspaceOnly(msg.Cwd)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", "", agentCLIErrorCode(err), err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(s.sessionContext(), 20*time.Second)
	defer cancel()
	branch, err := agentcli.GitCheckoutBranchInRoots(ctx, realCwd, msg.Branch, msg.CreateBranch, policy.AllowedRoots)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", "", gitCockpitErrorCode(err), err.Error())
		return
	}
	st, _ := agentcli.GitStatusInfoInRoots(ctx, realCwd, policy.AllowedRoots)
	s.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgGitActionResult,
		RequestID: msg.RequestID,
		Cwd:       realCwd,
		Branch:    branch,
		OK:        true,
		Message:   "Switched to branch " + branch,
		GitStatus: &st,
	})
}

func (s *liveSession) handleAgentWorktreeList(msg protocol.AgentMessage) {
	if s.isAgentClosed() {
		return
	}
	policy, realCwd, err := s.resolveAgentWorkspaceOnly(msg.Cwd)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", "", agentCLIErrorCode(err), err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(s.sessionContext(), 15*time.Second)
	defer cancel()
	list, err := agentcli.ListTaskWorktreesInRoots(ctx, realCwd, policy.AllowedRoots)
	if err != nil {
		code := agentCLIErrorCode(err)
		if errors.Is(err, agentcli.ErrNotGitRepo) {
			code = "not_git_repo"
		} else if code == string(protocol.ErrorCodeAgentCLI) {
			code = "worktree_error"
		}
		s.sendAgentError(msg.RequestID, "", "", code, err.Error())
		return
	}
	s.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgWorktreeListResult,
		RequestID: msg.RequestID,
		Cwd:       realCwd,
		Worktrees: list,
	})
}

func (s *liveSession) handleAgentWorktreeApply(msg protocol.AgentMessage) {
	if s.isAgentClosed() {
		return
	}
	if !s.canManageAgentRoots() {
		s.sendAgentError(msg.RequestID, "", "", "forbidden", "Applying worktrees is restricted to the trusted account owner.")
		return
	}
	policy, realCwd, err := s.resolveAgentWorkspaceOnly(msg.Cwd)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", "", agentCLIErrorCode(err), err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(s.sessionContext(), 20*time.Second)
	defer cancel()
	info, err := agentcli.ApplyTaskWorktreeInRoots(ctx, realCwd, msg.WorktreePath, policy.AllowedRoots)
	if err != nil {
		code := agentCLIErrorCode(err)
		if code == string(protocol.ErrorCodeAgentCLI) {
			code = "worktree_error"
		}
		s.sendAgentError(msg.RequestID, "", "", code, err.Error())
		return
	}
	list, _ := agentcli.ListTaskWorktreesInRoots(ctx, realCwd, policy.AllowedRoots)
	s.sendAgentMsg(protocol.AgentMessage{
		Type:         protocol.AgentMsgWorktreeActionResult,
		RequestID:    msg.RequestID,
		Cwd:          realCwd,
		WorktreePath: msg.WorktreePath,
		OK:           true,
		Message:      info,
		Worktrees:    list,
	})
}

func (s *liveSession) handleAgentWorktreeRemove(msg protocol.AgentMessage) {
	if s.isAgentClosed() {
		return
	}
	if !s.canManageAgentRoots() {
		s.sendAgentError(msg.RequestID, "", "", "forbidden", "Removing worktrees is restricted to the trusted account owner.")
		return
	}
	policy, realCwd, err := s.resolveAgentWorkspaceOnly(msg.Cwd)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", "", agentCLIErrorCode(err), err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(s.sessionContext(), 20*time.Second)
	defer cancel()
	if err := agentcli.RemoveTaskWorktreeInRoots(ctx, realCwd, msg.WorktreePath, policy.AllowedRoots); err != nil {
		code := agentCLIErrorCode(err)
		if code == string(protocol.ErrorCodeAgentCLI) {
			code = "worktree_error"
		}
		s.sendAgentError(msg.RequestID, "", "", code, err.Error())
		return
	}
	list, _ := agentcli.ListTaskWorktreesInRoots(ctx, realCwd, policy.AllowedRoots)
	s.sendAgentMsg(protocol.AgentMessage{
		Type:         protocol.AgentMsgWorktreeActionResult,
		RequestID:    msg.RequestID,
		Cwd:          realCwd,
		WorktreePath: msg.WorktreePath,
		OK:           true,
		Message:      "Removed isolated worktree.",
		Worktrees:    list,
	})
}

// handleAgentArenaRun launches 2..4 AI Agents concurrently on the same prompt
// inside isolated Git worktrees so the user can compare outputs and diffs and
// apply the best result with one click.
func (s *liveSession) handleAgentArenaRun(msg protocol.AgentMessage) {
	if s.isAgentClosed() {
		return
	}
	if !s.isOwnerSession() {
		s.sendAgentError(msg.RequestID, "", "", "forbidden", "Multi-Agent Arena is restricted to the trusted account owner.")
		return
	}
	sanitizedMode, sanitizedPolicy, modeErr := s.sanitizeAgentModeAndPolicy(msg.Mode, msg.ApprovalPolicy, nil)
	if modeErr != nil {
		s.sendAgentError(msg.RequestID, "", "", agentCLIErrorCode(modeErr), modeErr.Error())
		return
	}
	msg.Mode = sanitizedMode
	msg.ApprovalPolicy = sanitizedPolicy
	prompt := strings.TrimSpace(msg.Prompt)
	if prompt == "" {
		s.sendAgentError(msg.RequestID, "", "", "invalid_request", "Prompt is required for Multi-Agent Arena.")
		return
	}
	// Deduplicate 2..4 agent IDs.
	seen := make(map[string]bool)
	var agentIDs []string
	for _, raw := range msg.AgentIDs {
		id := strings.ToLower(strings.TrimSpace(raw))
		if id != "" && !seen[id] {
			seen[id] = true
			agentIDs = append(agentIDs, id)
		}
		if len(agentIDs) >= 4 {
			break
		}
	}
	if len(agentIDs) < 2 {
		s.sendAgentError(msg.RequestID, "", "", "invalid_request", "Select at least 2 AI Agents to run an Arena comparison.")
		return
	}

	policy, realCwd, err := s.resolveAgentWorkspaceOnly(msg.Cwd)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", "", agentCLIErrorCode(err), err.Error())
		return
	}
	detectCtx, detectCancel := context.WithTimeout(s.sessionContext(), 5*time.Second)
	detected := s.agent.detectAgentCLIs(detectCtx, policy, false)
	detectCancel()

	arenaID := "arena-" + protocol.NewID()[:10]
	entries := make([]protocol.AgentArenaEntry, 0, len(agentIDs))
	resolvedList := make([]agentcli.DetectedAgent, 0, len(agentIDs))
	for _, id := range agentIDs {
		resolved, rErr := agentcli.ResolveEnabledAgent(detected, id)
		if rErr != nil {
			entries = append(entries, protocol.AgentArenaEntry{
				AgentID: id,
				Status:  protocol.AgentTaskStatusError,
				Error:   rErr.Error(),
			})
			continue
		}
		resolvedList = append(resolvedList, resolved)
	}
	if len(resolvedList) > 0 {
		mgr := s.agent.ensureAgentTaskManager()
		if avail := mgr.AvailableSlots(); len(resolvedList) > avail {
			s.sendAgentError(
				msg.RequestID,
				"",
				"",
				"task_limit",
				fmt.Sprintf("Multi-Agent Arena requires %d available background task slots (%d currently free).", len(resolvedList), avail),
			)
			return
		}
	}
	s.stopAgentHistoryWatchForConversation(msg.ConversationID)

	launchedCount := 0
	for _, resolved := range resolvedList {
		wtCtx, wtCancel := context.WithTimeout(s.sessionContext(), 20*time.Second)
		wtInfo, targetCwd, wtErr := agentcli.CreateTaskWorktreeInRoots(wtCtx, realCwd, resolved.ID, policy.AllowedRoots)
		wtCancel()
		if wtErr != nil {
			// Arena requires isolated Git worktrees; never fall back to running
			// multiple agents concurrently inside the same shared working tree.
			entries = append(entries, protocol.AgentArenaEntry{
				AgentID:   resolved.ID,
				AgentName: resolved.Name,
				Status:    protocol.AgentTaskStatusError,
				Error:     wtErr.Error(),
			})
			continue
		}
		runID := fmt.Sprintf("%s-%s-%s", arenaID, resolved.ID, protocol.NewID()[:6])
		entry := protocol.AgentArenaEntry{
			AgentID:      resolved.ID,
			AgentName:    resolved.Name,
			TaskID:       runID,
			RunID:        runID,
			WorktreePath: wtInfo.Path,
			Branch:       wtInfo.Branch,
			Status:       protocol.AgentTaskStatusRunning,
		}
		entries = append(entries, entry)
		launchedCount++

		runMsg := protocol.AgentMessage{
			Type:           protocol.AgentMsgRun,
			RunID:          runID,
			TaskID:         runID,
			AgentID:        resolved.ID,
			Cwd:            targetCwd,
			Prompt:         prompt,
			Mode:           msg.Mode,
			ApprovalPolicy: msg.ApprovalPolicy,
		}
		runGen, release, ok := s.acquireAgentRunSlot(runID, runID, resolved.ID, "")
		if !ok {
			s.agentMu.Lock()
			runGen = s.agentRunGen
			s.agentMu.Unlock()
		}
		wtPath := wtInfo.Path
		if !s.spawnAgentWorker(func() {
			if release != nil {
				defer release()
			}
			s.handleAgentRunWithWorktree(runMsg, runGen, release, realCwd, wtPath, policy.AllowedRoots)
		}) {
			if release != nil {
				release()
			}
			rmCtx, rmCancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = agentcli.RemoveTaskWorktreeInRoots(rmCtx, realCwd, wtPath, policy.AllowedRoots)
			rmCancel()
		}
	}

	if launchedCount == 0 {
		errDetail := "Failed to create isolated Git worktrees for Multi-Agent Arena (ensure workspace root is an initialized Git repository)."
		if len(entries) > 0 && entries[0].Error != "" {
			errDetail = entries[0].Error
		}
		s.sendAgentMsg(protocol.AgentMessage{
			Type:         protocol.AgentMsgArenaResult,
			RequestID:    msg.RequestID,
			Cwd:          realCwd,
			ArenaID:      arenaID,
			ArenaEntries: entries,
			OK:           false,
			Error:        errDetail,
			Message:      errDetail,
		})
		return
	}

	s.sendAgentMsg(protocol.AgentMessage{
		Type:         protocol.AgentMsgArenaResult,
		RequestID:    msg.RequestID,
		Cwd:          realCwd,
		ArenaID:      arenaID,
		ArenaEntries: entries,
		OK:           true,
		Message:      fmt.Sprintf("Launched %d parallel AI Agents.", launchedCount),
	})
}

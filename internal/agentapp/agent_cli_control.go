package agentapp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/winlock"
)

const agentCancelledRunsCap = 64

var agentPolicyWatchInterval = 2 * time.Second

func (a *agent) detectAgentCLIs(ctx context.Context, policy agentcli.Policy, forceRefresh bool) []agentcli.DetectedAgent {
	if a != nil && a.agentDetectFn != nil {
		return a.agentDetectFn(ctx, policy)
	}
	return agentcli.DetectCached(ctx, policy, forceRefresh)
}

func (s *liveSession) canManageAgentRoots() bool {
	return s != nil && s.trusted && !s.isExternalGuest()
}

func (a *agent) effectiveAgentNativeHome() string {
	if a != nil && strings.TrimSpace(a.agentNativeHome) != "" {
		return strings.TrimSpace(a.agentNativeHome)
	}
	return agentcli.EffectiveUserHomeDir()
}

const agentWorkspacesCacheTTL = 30 * time.Second

func (a *agent) invalidateAgentWorkspacesCache() {
	if a == nil {
		return
	}
	a.agentWorkspacesMu.Lock()
	a.agentWorkspacesAt = time.Time{}
	a.agentWorkspaces = nil
	a.agentWorkspacesMu.Unlock()
}

func cloneDiscoveredWorkspaces(src []protocol.AgentDiscoveredWorkspace) []protocol.AgentDiscoveredWorkspace {
	if len(src) == 0 {
		return nil
	}
	out := make([]protocol.AgentDiscoveredWorkspace, len(src))
	for i, ws := range src {
		cp := ws
		cp.AgentIDs = append([]string(nil), ws.AgentIDs...)
		out[i] = cp
	}
	return out
}

func (a *agent) discoverNativeWorkspacesCached(policy agentcli.Policy, forceRefresh bool) []protocol.AgentDiscoveredWorkspace {
	if a == nil {
		return nil
	}
	if !forceRefresh {
		a.agentWorkspacesMu.Lock()
		fresh := !a.agentWorkspacesAt.IsZero() && time.Since(a.agentWorkspacesAt) < agentWorkspacesCacheTTL
		cached := cloneDiscoveredWorkspaces(a.agentWorkspaces)
		a.agentWorkspacesMu.Unlock()
		if fresh {
			return cached
		}
	}
	found := a.discoverNativeWorkspaces(policy)
	a.agentWorkspacesMu.Lock()
	a.agentWorkspaces = cloneDiscoveredWorkspaces(found)
	a.agentWorkspacesAt = time.Now()
	a.agentWorkspacesMu.Unlock()
	return found
}

// loadEffectiveAgentPolicy loads host policy and expands AllowedRoots in-memory
// to cover the user's home directory and local OS drives so Remote AI Agent
// sessions can browse and select any host directory directly without manual
// whitelist setup or auto-discovering local IDE/CLI workspace history.
func (s *liveSession) loadEffectiveAgentPolicy() (agentcli.Policy, []protocol.AgentDiscoveredWorkspace, error) {
	return s.loadEffectiveAgentPolicyWithRefresh(false)
}

func (s *liveSession) transientAgentRoots() []string {
	if s == nil {
		return nil
	}
	s.agentMu.Lock()
	defer s.agentMu.Unlock()
	return append([]string(nil), s.agentTransientRoots...)
}

func (s *liveSession) addTransientAgentRoot(realDir string) {
	if s == nil || strings.TrimSpace(realDir) == "" {
		return
	}
	s.agentMu.Lock()
	defer s.agentMu.Unlock()
	for _, r := range s.agentTransientRoots {
		if strings.EqualFold(r, realDir) {
			return
		}
	}
	s.agentTransientRoots = append(s.agentTransientRoots, realDir)
}

func (s *liveSession) loadEffectiveAgentPolicyWithRefresh(_ bool) (agentcli.Policy, []protocol.AgentDiscoveredWorkspace, error) {
	if s == nil || s.agent == nil {
		return agentcli.Policy{}, nil, errors.New("agent session is unavailable")
	}
	rawPolicy, err := s.agent.loadAgentCLIPolicy()
	if err != nil {
		return agentcli.Policy{}, nil, err
	}
	home := s.agent.effectiveAgentNativeHome()
	if s.canManageAgentRoots() {
		extra := append(filetransfer.ListLocalDriveRoots(), s.transientAgentRoots()...)
		effective := agentcli.ExpandOwnerPolicyForHostDrives(rawPolicy, home, extra)
		return effective, nil, nil
	}
	if len(rawPolicy.AllowedRoots) > 0 {
		return rawPolicy, nil, nil
	}
	if s.isExternalGuest() {
		return agentcli.ExpandOwnerPolicyForHostDrives(rawPolicy, home, nil), nil, nil
	}
	return agentcli.ExpandOwnerPolicyForHostDrives(rawPolicy, home, filetransfer.ListLocalDriveRoots()), nil, nil
}

func (a *agent) discoverNativeWorkspaces(policy agentcli.Policy) []protocol.AgentDiscoveredWorkspace {
	if a != nil && strings.TrimSpace(a.agentNativeHome) != "" {
		return agentcli.DiscoverNativeWorkspacesForHome(a.agentNativeHome, policy)
	}
	return agentcli.DiscoverNativeWorkspaces(policy)
}

func (a *agent) agentHistoryStore() *agentcli.HistoryStore {
	histPath := a.effectiveAgentHistoryPath()
	if a != nil && strings.TrimSpace(a.agentNativeHome) != "" {
		return agentcli.NewHistoryStoreForHome(histPath, a.agentNativeHome)
	}
	return agentcli.NewHistoryStore(histPath)
}

func (a *agent) loadAgentConversationTranscript(
	policy agentcli.Policy,
	agentKind, cwd, convID string,
	limit int,
) (agentcli.TranscriptResult, error) {
	if a != nil && strings.TrimSpace(a.agentNativeHome) != "" {
		return agentcli.LoadConversationTranscriptForHome(
			a.agentNativeHome,
			policy,
			agentKind,
			cwd,
			convID,
			limit,
			agentcli.DefaultHistoryTranscriptMaxBytes,
		)
	}
	return agentcli.LoadConversationTranscript(
		policy,
		agentKind,
		cwd,
		convID,
		limit,
		agentcli.DefaultHistoryTranscriptMaxBytes,
	)
}

func (a *agent) fingerprintAgentConversationTranscript(
	policy agentcli.Policy,
	agentKind, cwd, convID string,
) string {
	if a != nil && strings.TrimSpace(a.agentNativeHome) != "" {
		return agentcli.TranscriptFingerprintForHome(a.agentNativeHome, policy, agentKind, cwd, convID)
	}
	return agentcli.TranscriptFingerprint(policy, agentKind, cwd, convID)
}

func (a *agent) populateCatalogSlashCommands(cat *protocol.AgentCatalog) {
	if cat == nil {
		return
	}
	homeOverride := ""
	if a != nil {
		homeOverride = strings.TrimSpace(a.agentNativeHome)
	}
	for i := range cat.Agents {
		kind := strings.TrimSpace(cat.Agents[i].Kind)
		if kind == "" {
			kind = strings.TrimSpace(cat.Agents[i].ID)
		}
		if homeOverride != "" {
			cat.Agents[i].SlashCommands = agentcli.DiscoverSlashCommandsForHome(homeOverride, kind)
		} else {
			cat.Agents[i].SlashCommands = agentcli.DiscoverSlashCommands(kind)
		}
	}
}

func resolveAddRootHomeFor(
	goos string,
	homeOverride string,
	isSystem bool,
	userHomeFn func() (string, error),
	activeConsoleHomeFn func() (string, error),
) (string, error) {
	if home := strings.TrimSpace(homeOverride); home != "" {
		return home, nil
	}
	var home string
	if userHomeFn != nil {
		home, _ = userHomeFn()
		home = strings.TrimSpace(home)
	}
	if goos == "windows" && (isSystem || winlock.IsSystemProfileDir(home)) {
		if activeConsoleHomeFn != nil {
			if activeHome, err := activeConsoleHomeFn(); err == nil {
				activeHome = strings.TrimSpace(activeHome)
				if activeHome != "" && !winlock.IsSystemProfileDir(activeHome) {
					return activeHome, nil
				}
			}
		}
		return "", agentcli.ErrNoActiveConsoleUser
	}
	if home == "" {
		return "", errors.New("unable to resolve user home directory")
	}
	return home, nil
}

func stripAgentWindowsVerbatimPrefix(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) < 6 {
		return raw
	}
	if !strings.HasPrefix(s, `\\?\`) && !strings.HasPrefix(s, `//?/`) {
		return raw
	}
	rest := s[4:]
	if len(rest) >= 4 && strings.EqualFold(rest[:3], "UNC") && (rest[3] == '\\' || rest[3] == '/') {
		sep := `\\`
		if strings.HasPrefix(s, `//?/`) {
			sep = `//`
		}
		return sep + rest[4:]
	}
	isASCIIAlpha := func(b byte) bool {
		return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
	}
	if len(rest) >= 2 && isASCIIAlpha(rest[0]) && rest[1] == ':' && (len(rest) == 2 || rest[2] == '\\' || rest[2] == '/') {
		return rest
	}
	return raw
}

func resolveAddRootDir(raw string, homeOverride string) (string, error) {
	return resolveAddRootDirWithFS(raw, homeOverride, agentcli.WithActiveConsoleUserFS)
}

func resolveAddRootDirWithFS(raw string, homeOverride string, withFS func(func() error) error) (string, error) {
	trimmed := stripAgentWindowsVerbatimPrefix(strings.TrimSpace(raw))
	if trimmed == "" || strings.ContainsRune(trimmed, 0) {
		return "", errors.New("workspace directory path is required")
	}
	if trimmed == "~" || strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, `~\`) {
		home, err := resolveAddRootHomeFor(
			runtime.GOOS,
			homeOverride,
			winlock.IsRunningAsSystem(),
			os.UserHomeDir,
			winlock.ActiveConsoleUserHomeDir,
		)
		if err != nil {
			return "", err
		}
		if trimmed == "~" {
			trimmed = home
		} else {
			trimmed = filepath.Join(home, trimmed[2:])
		}
		trimmed = stripAgentWindowsVerbatimPrefix(trimmed)
	}
	if !filepath.IsAbs(trimmed) {
		return "", errors.New("workspace directory path must be absolute")
	}
	cleaned := filepath.Clean(trimmed)
	if withFS == nil {
		withFS = func(fn func() error) error { return fn() }
	}
	var realPath string
	if err := withFS(func() error {
		resolved, err := filepath.EvalSymlinks(cleaned)
		if err != nil {
			return fmt.Errorf("resolve workspace directory: %w", err)
		}
		resolved = stripAgentWindowsVerbatimPrefix(resolved)
		absPath, err := filepath.Abs(filepath.Clean(resolved))
		if err != nil {
			return fmt.Errorf("resolve workspace directory: %w", err)
		}
		absPath = stripAgentWindowsVerbatimPrefix(filepath.Clean(absPath))
		info, err := os.Stat(absPath)
		if err != nil {
			return fmt.Errorf("stat workspace directory: %w", err)
		}
		if !info.IsDir() {
			return fmt.Errorf("%s is not a directory", absPath)
		}
		realPath = absPath
		return nil
	}); err != nil {
		return "", err
	}
	return realPath, nil
}

func (s *liveSession) handleAgentAddRoot(msg protocol.AgentMessage) {
	if s == nil || s.agent == nil || s.isAgentClosed() {
		return
	}
	if !s.canManageAgentRoots() {
		s.sendAgentError(msg.RequestID, "", "", "forbidden", "Only a trusted same-account owner may add allowed workspace roots.")
		return
	}
	// Resolve host policy path and console home BEFORE entering Windows user
	// impersonation so WTSQueryUserToken never runs under an impersonated thread.
	policyPath := s.agent.effectiveAgentPolicyPath()
	if winlock.IsRunningAsSystem() && (strings.TrimSpace(policyPath) == "" || winlock.IsSystemProfileDir(policyPath)) {
		s.sendAgentError(msg.RequestID, "", "", "no_active_console_user", agentcli.ErrNoActiveConsoleUser.Error())
		return
	}
	homeOverride := s.agent.agentNativeHome
	if strings.TrimSpace(homeOverride) == "" && winlock.IsRunningAsSystem() {
		if activeHome, herr := winlock.ActiveConsoleUserHomeDir(); herr == nil && strings.TrimSpace(activeHome) != "" && !winlock.IsSystemProfileDir(activeHome) {
			homeOverride = activeHome
		}
	}
	var addedRoot string
	var errCode string
	var errText string
	var disabledPolicy bool

	s.agent.agentPolicyMu.Lock()
	fsErr := agentcli.WithActiveConsoleUserFS(func() error {
		policy, err := agentcli.LoadPolicy(policyPath)
		if err != nil {
			errCode = "policy_error"
			errText = err.Error()
			return err
		}
		if !policy.Enabled {
			disabledPolicy = true
			errCode = "forbidden"
			errText = "Remote Agent CLI mode is disabled on this device."
			return errAgentCLIDisabled
		}
		realDir, err := resolveAddRootDir(msg.Cwd, homeOverride)
		if err != nil {
			errCode = "invalid_workspace"
			if errors.Is(err, agentcli.ErrNoActiveConsoleUser) || errors.Is(err, winlock.ErrConsoleUserMismatch) {
				errCode = agentCLIErrorCode(err)
			}
			errText = err.Error()
			return err
		}
		var tmpPol agentcli.Policy
		root, err := tmpPol.AddAllowedRoot(realDir)
		if err != nil {
			errCode = "invalid_workspace"
			errText = err.Error()
			return err
		}
		addedRoot = root
		return nil
	})
	s.agent.agentPolicyMu.Unlock()

	if fsErr != nil {
		if disabledPolicy {
			s.stopActiveAgentWorkload()
		}
		if errCode == "" {
			errCode = agentCLIErrorCode(fsErr)
			if errCode == string(protocol.ErrorCodeAgentCLI) {
				errCode = "policy_error"
			}
		}
		if errText == "" {
			errText = fsErr.Error()
		}
		s.sendAgentError(msg.RequestID, "", "", errCode, errText)
		return
	}

	s.addTransientAgentRoot(addedRoot)
	s.agent.invalidateAgentWorkspacesCache()
	s.addHostAudit("agent", fmt.Sprintf("已切换 AI Agent 工作目录：%s", addedRoot))
	s.sendAgentCatalog(msg.RequestID, true)
}

func (s *liveSession) stopAgentCLI() {
	if s == nil {
		return
	}
	s.agentMu.Lock()
	s.agentClosed = true
	s.agentTransientRoots = nil
	s.agentPtyOps = nil
	s.agentPtySeq++
	s.agentPtyCutoffEpoch = s.agentPtySeq
	s.agentPtyActiveEpoch = 0
	s.agentPtyReqID = ""
	s.agentPtyAgentID = ""
	s.agentPtyCwd = ""
	s.agentRunGen++
	var pendingCancels []context.CancelFunc
	for _, fn := range s.agentPendingRuns {
		if fn != nil {
			pendingCancels = append(pendingCancels, fn)
		}
	}
	clear(s.agentPendingRuns)
	runner := s.agentRunner
	s.agentRunner = nil
	writer := s.agentPtyWriter
	s.agentPtyWriter = nil
	s.agentMu.Unlock()
	for _, fn := range pendingCancels {
		fn()
	}
	if writer != nil {
		writer.close()
	}
	if runner != nil {
		_ = runner.Close()
	}
	if s.agent != nil {
		mgr := s.agent.ensureAgentTaskManager()
		if s.isExternalGuest() {
			for _, sum := range mgr.ListForSession(s.id, true) {
				_, _ = mgr.CancelTask(sum.TaskID, s.id, true)
			}
		}
		mgr.DetachSession(s.id)
	}
	s.cleanupAgentUploads()
	s.stopAgentHistoryWatch()
}

// stopActiveAgentWorkload terminates any running stream process and active PTY
// when the host revokes Agent CLI policy, agent, or workspace mid-session.
func (s *liveSession) stopActiveAgentWorkload() {
	if s == nil {
		return
	}
	s.agentMu.Lock()
	s.agentPtyOps = nil
	s.agentPtySeq++
	s.agentPtyCutoffEpoch = s.agentPtySeq
	s.agentPtyActiveEpoch = 0
	s.agentPtyReqID = ""
	s.agentPtyAgentID = ""
	s.agentPtyCwd = ""
	s.agentRunGen++
	var pendingCancels []context.CancelFunc
	for _, fn := range s.agentPendingRuns {
		if fn != nil {
			pendingCancels = append(pendingCancels, fn)
		}
	}
	runner := s.agentRunner
	writer := s.agentPtyWriter
	s.agentPtyWriter = nil
	s.agentHistoryWatchSeq++
	histWatch := s.agentHistoryWatch
	s.agentHistoryWatch = nil
	s.agentMu.Unlock()
	if histWatch != nil && histWatch.cancel != nil {
		histWatch.cancel()
	}
	for _, fn := range pendingCancels {
		fn()
	}
	if writer != nil {
		writer.close()
	}
	if runner != nil {
		runner.Cancel("")
		_ = runner.ClosePTY()
	}
	if s.agent != nil {
		mgr := s.agent.ensureAgentTaskManager()
		for _, sum := range mgr.ListForSession(s.id, s.isExternalGuest()) {
			if isAgentTaskActiveStatus(sum.Status) {
				_, _ = mgr.CancelTask(sum.TaskID, s.id, s.isExternalGuest())
			}
		}
	}
}

func (s *liveSession) captureAgentRunGen() uint64 {
	s.agentMu.Lock()
	defer s.agentMu.Unlock()
	return s.agentRunGen
}

func (s *liveSession) recordAgentCancelSync(runID string) {
	trimmed := strings.TrimSpace(runID)
	var cancels []context.CancelFunc

	s.agentMu.Lock()
	if trimmed == "" {
		s.agentRunGen++
		for _, fn := range s.agentPendingRuns {
			if fn != nil {
				cancels = append(cancels, fn)
			}
		}
	} else {
		if s.agentCancelledRuns == nil {
			s.agentCancelledRuns = make(map[string]struct{})
		}
		if _, exists := s.agentCancelledRuns[trimmed]; !exists {
			if len(s.agentCancelledOrder) >= agentCancelledRunsCap {
				oldest := s.agentCancelledOrder[0]
				s.agentCancelledOrder = s.agentCancelledOrder[1:]
				delete(s.agentCancelledRuns, oldest)
			}
			s.agentCancelledRuns[trimmed] = struct{}{}
			s.agentCancelledOrder = append(s.agentCancelledOrder, trimmed)
		}
		if fn := s.agentPendingRuns[trimmed]; fn != nil {
			cancels = append(cancels, fn)
		}
	}
	s.agentMu.Unlock()

	for _, fn := range cancels {
		fn()
	}
	if runner := s.ensureAgentRunner(); runner != nil {
		runner.Cancel(trimmed)
	}
	if s.agent != nil {
		mgr := s.agent.ensureAgentTaskManager()
		if trimmed != "" {
			_, _ = mgr.CancelTask(trimmed, s.id, s.isExternalGuest())
		} else {
			for _, sum := range mgr.ListForSession(s.id, s.isExternalGuest()) {
				if isAgentTaskActiveStatus(sum.Status) {
					_, _ = mgr.CancelTask(sum.TaskID, s.id, s.isExternalGuest())
				}
			}
		}
	}
}

func (s *liveSession) isAgentExplicitlyCancelled(runID string, runGen uint64) bool {
	s.agentMu.Lock()
	defer s.agentMu.Unlock()
	if s.agentRunGen != runGen {
		return true
	}
	if trimmed := strings.TrimSpace(runID); trimmed != "" && s.agentCancelledRuns != nil {
		if _, ok := s.agentCancelledRuns[trimmed]; ok {
			return true
		}
	}
	return false
}

func (s *liveSession) isAgentRunCancelled(runID string, runGen uint64) bool {
	s.agentMu.Lock()
	defer s.agentMu.Unlock()
	return s.isAgentRunCancelledLocked(runID, runGen)
}

func (s *liveSession) isAgentRunCancelledLocked(runID string, runGen uint64) bool {
	if s.agentClosed || s.agentRunGen != runGen {
		return true
	}
	if trimmed := strings.TrimSpace(runID); trimmed != "" && s.agentCancelledRuns != nil {
		if _, ok := s.agentCancelledRuns[trimmed]; ok {
			return true
		}
	}
	return false
}

// beginAgentPendingRun atomically checks whether runID was cancelled before
// spawn and registers a per-run cancel context so a cancel arriving between
// resolveAgentAndCwd and runner.RunStream immediately aborts before exec.
func (s *liveSession) beginAgentPendingRun(runID string, runGen uint64) (context.Context, func(), bool) {
	runCtx, runCancel := context.WithCancel(s.sessionContext())
	s.agentMu.Lock()
	if s.isAgentRunCancelledLocked(runID, runGen) {
		s.agentMu.Unlock()
		runCancel()
		return nil, nil, false
	}
	if s.agentPendingRuns == nil {
		s.agentPendingRuns = make(map[string]context.CancelFunc)
	}
	s.agentPendingRuns[runID] = runCancel
	s.agentMu.Unlock()

	cleanup := func() {
		runCancel()
		s.agentMu.Lock()
		delete(s.agentPendingRuns, runID)
		s.agentMu.Unlock()
	}
	return runCtx, cleanup, true
}

func (s *liveSession) sendAgentCancelledTurnDone(runID, agentID, conversationID string) {
	s.sendAgentMsg(protocol.AgentMessage{
		Type:    protocol.AgentMsgEvent,
		RunID:   runID,
		AgentID: agentID,
		Event: &protocol.AgentStreamEvent{
			Kind:           protocol.AgentEventTurnDone,
			ConversationID: conversationID,
			Status:         "cancelled",
		},
	})
}

func isBuiltInAgentID(id string) bool {
	return agentcli.IsBuiltInKind(id)
}

func (s *liveSession) evaluateAgentPolicyStillAllowed(agentID, cwd string) (code, errMsg string, ok bool) {
	if s == nil || s.agent == nil {
		return "policy_error", "Agent session is unavailable.", false
	}
	policy, _, err := s.loadEffectiveAgentPolicy()
	if err != nil {
		return "policy_error", err.Error(), false
	}
	if !policy.Enabled {
		return "disabled", "Remote Agent CLI mode is disabled on this device.", false
	}
	if s.isExternalGuest() && !policy.AllowExternalGuest {
		return "disabled", "External guest access to Agent CLI is disabled on this device.", false
	}
	trimmedAgent := strings.ToLower(strings.TrimSpace(agentID))
	if trimmedAgent != "" {
		if cfg, exists := policy.FindAgentConfig(trimmedAgent); exists {
			if !cfg.Enabled {
				return "agent_not_allowed", fmt.Sprintf("Agent %s is disabled on this device.", agentID), false
			}
		} else if !isBuiltInAgentID(trimmedAgent) {
			return "agent_not_allowed", fmt.Sprintf("Agent %s is no longer allowed on this device.", agentID), false
		}
	}
	if strings.TrimSpace(cwd) != "" {
		if _, err := agentcli.ValidateWorkspaceDir(cwd, policy.AllowedRoots); err != nil {
			return agentCLIErrorCode(err), err.Error(), false
		}
	}
	return "", "", true
}

func (s *liveSession) checkAgentRunPolicy(requestID, runID, agentID, cwd string, revoked *atomic.Bool, throttled bool) bool {
	return s.checkAgentRunPolicyCtx(nil, requestID, runID, agentID, cwd, revoked, throttled)
}

func (s *liveSession) checkAgentRunPolicyCtx(runCtx context.Context, requestID, runID, agentID, cwd string, revoked *atomic.Bool, throttled bool) bool {
	if s == nil || s.agent == nil {
		return false
	}
	if runCtx != nil && runCtx.Err() != nil {
		return false
	}
	if revoked != nil && revoked.Load() {
		return false
	}
	if throttled && time.Now().UnixMilli()-s.agentPolicyChkAt.Load() < 1000 {
		return true
	}
	s.agentPolicyChkMu.Lock()
	defer s.agentPolicyChkMu.Unlock()
	if runCtx != nil && runCtx.Err() != nil {
		return false
	}
	if revoked != nil && revoked.Load() {
		return false
	}
	nowMs := time.Now().UnixMilli()
	if throttled && nowMs-s.agentPolicyChkAt.Load() < 1000 {
		return true
	}
	code, errMsg, allowed := s.evaluateAgentPolicyStillAllowed(agentID, cwd)
	if allowed {
		s.agentPolicyChkAt.Store(nowMs)
		return true
	}
	if runCtx != nil && runCtx.Err() != nil {
		return false
	}
	emitErr := true
	if revoked != nil {
		emitErr = revoked.CompareAndSwap(false, true)
	}
	if emitErr {
		if code == "disabled" || strings.TrimSpace(runID) == "" {
			s.stopActiveAgentWorkload()
		} else {
			s.recordAgentCancelSync(runID)
		}
		s.sendAgentError(requestID, runID, agentID, code, errMsg)
	}
	return false
}

func (s *liveSession) stopAgentPtyEpoch(epoch uint64) {
	s.agentMu.Lock()
	if epoch != 0 && s.agentPtyActiveEpoch != epoch {
		s.agentMu.Unlock()
		return
	}
	s.agentPtyOps = nil
	s.agentPtySeq++
	s.agentPtyCutoffEpoch = s.agentPtySeq
	s.agentPtyActiveEpoch = 0
	s.agentPtyReqID = ""
	s.agentPtyAgentID = ""
	s.agentPtyCwd = ""
	runner := s.agentRunner
	writer := s.agentPtyWriter
	s.agentPtyWriter = nil
	s.agentMu.Unlock()
	if writer != nil {
		writer.close()
	}
	if runner != nil {
		_ = runner.ClosePTY()
	}
}

func (s *liveSession) checkAgentPtyPolicy(requestID, agentID, cwd string, epoch uint64, throttled bool) bool {
	if s == nil || s.agent == nil {
		return false
	}
	s.agentMu.Lock()
	alreadyRevoked := s.agentPtyRevoked
	activeReqID := s.agentPtyReqID
	activeEpoch := s.agentPtyActiveEpoch
	s.agentMu.Unlock()
	if epoch != 0 && activeEpoch != epoch {
		return false
	}
	if alreadyRevoked && (epoch == 0 || activeEpoch == 0 || activeEpoch == epoch) {
		return false
	}
	if throttled && time.Now().UnixMilli()-s.agentPolicyChkAt.Load() < 1000 {
		return true
	}
	s.agentPolicyChkMu.Lock()
	defer s.agentPolicyChkMu.Unlock()
	s.agentMu.Lock()
	alreadyRevoked = s.agentPtyRevoked
	activeReqID = s.agentPtyReqID
	activeEpoch = s.agentPtyActiveEpoch
	s.agentMu.Unlock()
	if epoch != 0 && activeEpoch != epoch {
		return false
	}
	if alreadyRevoked && (epoch == 0 || activeEpoch == 0 || activeEpoch == epoch) {
		return false
	}
	nowMs := time.Now().UnixMilli()
	if throttled && nowMs-s.agentPolicyChkAt.Load() < 1000 {
		return true
	}
	code, errMsg, allowed := s.evaluateAgentPolicyStillAllowed(agentID, cwd)
	if allowed {
		s.agentPolicyChkAt.Store(nowMs)
		return true
	}
	s.agentMu.Lock()
	if s.agentPtyRevoked || (epoch != 0 && s.agentPtyActiveEpoch != epoch) {
		s.agentMu.Unlock()
		return false
	}
	s.agentPtyRevoked = true
	if s.agentPtyReqID != "" {
		activeReqID = s.agentPtyReqID
	}
	s.agentMu.Unlock()

	targetReqID := strings.TrimSpace(activeReqID)
	if targetReqID == "" {
		targetReqID = strings.TrimSpace(requestID)
	}
	if code == "disabled" {
		s.stopActiveAgentWorkload()
	} else {
		s.stopAgentPtyEpoch(epoch)
	}
	s.sendAgentError(targetReqID, "", agentID, code, errMsg)
	return false
}

func (s *liveSession) checkAgentPolicyStillEnabledThrottled(requestID, agentID string) bool {
	s.agentMu.Lock()
	activeAgentID := s.agentPtyAgentID
	activeCwd := s.agentPtyCwd
	activeEpoch := s.agentPtyActiveEpoch
	s.agentMu.Unlock()
	if strings.TrimSpace(agentID) == "" {
		agentID = activeAgentID
	}
	return s.checkAgentPtyPolicy(requestID, agentID, activeCwd, activeEpoch, true)
}

func (s *liveSession) checkAgentPolicyStillAllowedThrottled(requestID, runID, agentID, cwd string) bool {
	return s.checkAgentRunPolicy(requestID, runID, agentID, cwd, nil, true)
}

func (s *liveSession) checkAgentPolicyStillAllowed(requestID, runID, agentID, cwd string) bool {
	return s.checkAgentRunPolicy(requestID, runID, agentID, cwd, nil, false)
}

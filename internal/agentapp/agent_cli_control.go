package agentapp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/winlock"
)

const agentCancelledRunsCap = 64

var (
	agentPolicyWatchInterval    = 2 * time.Second
	errAgentFullAccessForbidden = errors.New("full-access permission mode is restricted to the trusted account owner")
)

func (a *agent) detectAgentCLIs(ctx context.Context, policy agentcli.Policy, forceRefresh bool) []agentcli.DetectedAgent {
	if a != nil && a.agentDetectFn != nil {
		return a.agentDetectFn(ctx, policy)
	}
	return agentcli.DetectCached(ctx, policy, forceRefresh)
}

func (s *liveSession) isOwnerSession() bool {
	return s != nil && s.trusted && !s.isExternalGuest() && !s.externalGrant
}

func (s *liveSession) isExternalController() bool {
	return s != nil && (s.isExternalGuest() || s.externalGrant)
}

func (s *liveSession) canManageAgentRoots() bool {
	return s.isOwnerSession()
}

func (s *liveSession) sanitizeAgentModeAndPolicy(
	rawMode string,
	rawApprovalPolicy string,
	resolvedAgent *agentcli.DetectedAgent,
) (string, string, error) {
	trimmedMode := strings.TrimSpace(rawMode)
	if s.isOwnerSession() {
		return trimmedMode, rawApprovalPolicy, nil
	}
	if agentcli.IsFullAccessAgentMode(trimmedMode) {
		return "", "", errAgentFullAccessForbidden
	}
	if resolvedAgent != nil && (agentcli.IsFullAccessAgentMode(resolvedAgent.DefaultMode) || agentcli.IsAutoApproveAgentMode(resolvedAgent.DefaultMode)) {
		resolvedAgent.DefaultMode = agentcli.ModeAsk
	}
	clampedMode := agentcli.ModeAsk
	switch strings.ToLower(trimmedMode) {
	case "plan", "read-only":
		clampedMode = trimmedMode
	}
	clampedPolicy := protocol.AgentApprovalPolicyBalanced
	if strings.EqualFold(strings.TrimSpace(rawApprovalPolicy), protocol.AgentApprovalPolicyStrict) {
		clampedPolicy = protocol.AgentApprovalPolicyStrict
	}
	return clampedMode, clampedPolicy, nil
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
	if s.isOwnerSession() {
		home := s.agent.effectiveAgentNativeHome()
		extra := append(filetransfer.ListLocalDriveRoots(), s.transientAgentRoots()...)
		effective := agentcli.ExpandOwnerPolicyForHostDrives(rawPolicy, home, extra)
		return effective, nil, nil
	}
	// Non-owner sessions (guest-*, externalGrant, or untrusted attended) never
	// auto-expand $HOME or local drives; if rawPolicy.AllowedRoots is empty,
	// workspace checks fail closed with agentcli.ErrNoAllowedRoots.
	return rawPolicy, nil, nil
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

func isAgentUNCOrDevicePathForOS(goos, raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" {
		return false
	}
	if strings.HasPrefix(s, `\\.\`) || strings.HasPrefix(s, `//./`) {
		return true
	}
	if len(s) >= 8 && (strings.HasPrefix(s, `\\?\`) || strings.HasPrefix(s, `//?/`)) {
		rest := s[4:]
		if strings.EqualFold(rest[:3], "UNC") && (rest[3] == '\\' || rest[3] == '/') {
			return true
		}
	}
	stripped := strings.TrimSpace(stripAgentWindowsVerbatimPrefix(s))
	if strings.HasPrefix(stripped, `\\`) {
		return true
	}
	if goos == "windows" && strings.HasPrefix(stripped, `//`) {
		return true
	}
	return false
}

func resolveAddRootDir(raw string, homeOverride string) (string, error) {
	return resolveAddRootDirWithFS(raw, homeOverride, agentcli.WithActiveConsoleUserFS)
}

func resolveAddRootDirWithFS(raw string, homeOverride string, withFS func(func() error) error) (string, error) {
	rawTrimmed := strings.TrimSpace(raw)
	if rawTrimmed == "" || strings.ContainsRune(rawTrimmed, 0) {
		return "", errors.New("workspace directory path is required")
	}
	if isAgentUNCOrDevicePathForOS(runtime.GOOS, rawTrimmed) {
		return "", errors.New("UNC and device workspace paths are not allowed")
	}
	trimmed := stripAgentWindowsVerbatimPrefix(rawTrimmed)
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
		if isAgentUNCOrDevicePathForOS(runtime.GOOS, trimmed) {
			return "", errors.New("UNC and device workspace paths are not allowed")
		}
		trimmed = stripAgentWindowsVerbatimPrefix(trimmed)
	}
	if isAgentUNCOrDevicePathForOS(runtime.GOOS, trimmed) {
		return "", errors.New("UNC and device workspace paths are not allowed")
	}
	if !filepath.IsAbs(trimmed) {
		return "", errors.New("workspace directory path must be absolute")
	}
	cleaned := filepath.Clean(trimmed)
	if isAgentUNCOrDevicePathForOS(runtime.GOOS, cleaned) {
		return "", errors.New("UNC and device workspace paths are not allowed")
	}
	if withFS == nil {
		withFS = func(fn func() error) error { return fn() }
	}
	var realPath string
	if err := withFS(func() error {
		if err := winlock.RejectReparsePointPath(cleaned); err != nil {
			return fmt.Errorf("resolve workspace directory: %w", err)
		}
		resolved, err := filepath.EvalSymlinks(cleaned)
		if err != nil {
			return fmt.Errorf("resolve workspace directory: %w", err)
		}
		if isAgentUNCOrDevicePathForOS(runtime.GOOS, resolved) {
			return errors.New("UNC and device workspace paths are not allowed")
		}
		resolved = stripAgentWindowsVerbatimPrefix(resolved)
		absPath, err := filepath.Abs(filepath.Clean(resolved))
		if err != nil {
			return fmt.Errorf("resolve workspace directory: %w", err)
		}
		absPath = stripAgentWindowsVerbatimPrefix(filepath.Clean(absPath))
		if isAgentUNCOrDevicePathForOS(runtime.GOOS, absPath) {
			return errors.New("UNC and device workspace paths are not allowed")
		}
		if err := winlock.RejectReparsePointPath(absPath); err != nil {
			return fmt.Errorf("resolve workspace directory: %w", err)
		}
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
	s.invalidateAgentPolicyCheckCache()
	s.agent.invalidateAgentWorkspacesCache()
	s.addHostAudit("agent", fmt.Sprintf("已切换 AI Agent 工作目录：%s", addedRoot))
	s.sendAgentCatalog(msg.RequestID, true)
}

func (s *liveSession) stopAgentCLI() {
	if s == nil {
		return
	}
	canParkPTY := s.isOwnerSession() && s.agent != nil && s.agent.backgroundContext().Err() == nil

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
	s.agentPtyConvID = ""
	s.agentRunGen++
	var pendingCancels []context.CancelFunc
	for _, fn := range s.agentPendingRuns {
		if fn != nil {
			pendingCancels = append(pendingCancels, fn)
		}
	}
	clear(s.agentPendingRuns)

	var ptyToPark *agentManagedPTY
	var ptyToClose *agentManagedPTY
	if s.agentPtyManaged != nil {
		if canParkPTY && !s.agentPtyRevoked && s.agentPtyWriter != nil && s.agentPtyManaged.runner != nil {
			ptyToPark = s.agentPtyManaged
			s.agentPtyWriter = nil
		} else {
			ptyToClose = s.agentPtyManaged
		}
		s.agentPtyManaged = nil
	}
	runner := s.agentRunner
	s.agentRunner = nil
	var warmToClose *agentcli.Runner
	if !s.agentWarmRunnerBusy {
		warmToClose = s.agentWarmRunner
	}
	s.agentWarmRunner = nil
	s.agentWarmRunnerBusy = false
	s.agentWarmRunnerRunID = ""
	clear(s.agentActiveRuns)
	writer := s.agentPtyWriter
	s.agentPtyWriter = nil
	s.agentMu.Unlock()

	for _, fn := range pendingCancels {
		fn()
	}
	if ptyToPark != nil {
		if s.agent.isParkedPTYAllowedByDiskPolicy(ptyToPark.agentID, ptyToPark.cwd) && ptyToPark.isAlive() {
			s.agent.parkDetachedOwnerPTY(ptyToPark)
		} else {
			ptyToPark.detachAndClose()
		}
	}
	if ptyToClose != nil {
		ptyToClose.detachAndClose()
	}
	if writer != nil {
		writer.close()
	}
	if runner != nil {
		_ = runner.Close()
	}
	if warmToClose != nil {
		_ = warmToClose.Close()
	}
	if s.agent != nil {
		mgr := s.agent.ensureAgentTaskManager()
		if !s.isOwnerSession() {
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
	s.agentPtyConvID = ""
	s.agentRunGen++
	var pendingCancels []context.CancelFunc
	for _, fn := range s.agentPendingRuns {
		if fn != nil {
			pendingCancels = append(pendingCancels, fn)
		}
	}
	managed := s.agentPtyManaged
	s.agentPtyManaged = nil
	runner := s.agentRunner
	warmRunner := s.agentWarmRunner
	s.agentWarmRunner = nil
	s.agentWarmRunnerBusy = false
	s.agentWarmRunnerRunID = ""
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
	if managed != nil {
		managed.detachAndClose()
	} else if writer != nil {
		writer.close()
	}
	if runner != nil {
		runner.Cancel("")
		_ = runner.ClosePTY()
	}
	if warmRunner != nil {
		_ = warmRunner.Close()
	}
	if s.agent != nil {
		if s.isOwnerSession() {
			s.agent.purgeAllParkedPTYs()
		} else if pol, pErr := s.agent.loadAgentCLIPolicy(); pErr != nil || !pol.Enabled {
			s.agent.purgeAllParkedPTYs()
		}
		mgr := s.agent.ensureAgentTaskManager()
		nonOwner := !s.isOwnerSession()
		var crewMgr *agentCrewManager
		if !nonOwner {
			crewMgr = s.agent.ensureAgentCrewManager()
		}
		for _, sum := range mgr.ListForSession(s.id, nonOwner) {
			if isAgentTaskActiveStatus(sum.Status) {
				if cSum, err := mgr.CancelTask(sum.TaskID, s.id, nonOwner); err == nil && crewMgr != nil {
					crewMgr.notifyTaskOrRunCancelled(&cSum, sum.TaskID, "Cancelled by user.")
				}
			}
		}
		if crewMgr != nil {
			crewMgr.cancelActiveCrewsForOwnerSession(s.id, "Cancelled by user.")
		}
	}
}

func (s *liveSession) captureAgentRunGen() uint64 {
	s.agentMu.Lock()
	defer s.agentMu.Unlock()
	return s.agentRunGen
}

// acquireWarmStreamRunner returns the session's reusable warm Runner for
// sequential owner turns (allowing 3-minute warm codex app-server reuse across
// turns) or spins up an isolated ephemeral Runner when busy or non-owner.
func (s *liveSession) acquireWarmStreamRunner() (*agentcli.Runner, func(evict bool), bool) {
	return s.acquireWarmStreamRunnerForRun("")
}

func (s *liveSession) acquireWarmStreamRunnerForRun(runID string) (*agentcli.Runner, func(evict bool), bool) {
	if s == nil || !s.isOwnerSession() || s.isAgentClosed() {
		ephemeral := agentcli.NewRunner()
		var once sync.Once
		return ephemeral, func(bool) {
			once.Do(func() { _ = ephemeral.Close() })
		}, false
	}

	var createdNew bool
	s.agentMu.Lock()
	if s.agentClosed || s.agentWarmRunnerBusy {
		s.agentMu.Unlock()
		ephemeral := agentcli.NewRunner()
		var once sync.Once
		return ephemeral, func(bool) {
			once.Do(func() { _ = ephemeral.Close() })
		}, false
	}
	if s.agentWarmRunner == nil {
		s.agentWarmRunner = agentcli.NewRunner()
		createdNew = true
	}
	r := s.agentWarmRunner
	s.agentWarmRunnerBusy = true
	s.agentWarmRunnerRunID = strings.TrimSpace(runID)
	s.agentMu.Unlock()

	if createdNew {
		sessCtx := s.sessionContext()
		var bgDone <-chan struct{}
		if s.agent != nil {
			bgDone = s.agent.backgroundContext().Done()
		}
		go func(watched *agentcli.Runner) {
			select {
			case <-sessCtx.Done():
				s.agentMu.Lock()
				var toClose *agentcli.Runner
				if s.agentWarmRunner == watched {
					if !s.agentWarmRunnerBusy {
						toClose = watched
					}
					s.agentWarmRunner = nil
					s.agentWarmRunnerBusy = false
					s.agentWarmRunnerRunID = ""
				}
				s.agentMu.Unlock()
				if toClose != nil {
					_ = toClose.Close()
				}
				if bgDone != nil && toClose == nil {
					<-bgDone
					_ = watched.Close()
				}
			case <-bgDone:
				s.agentMu.Lock()
				if s.agentWarmRunner == watched {
					s.agentWarmRunner = nil
					s.agentWarmRunnerBusy = false
					s.agentWarmRunnerRunID = ""
				}
				s.agentMu.Unlock()
				_ = watched.Close()
			}
		}(r)
	}

	var once sync.Once
	release := func(evict bool) {
		once.Do(func() {
			var toClose *agentcli.Runner
			s.agentMu.Lock()
			if s.agentWarmRunner == r {
				s.agentWarmRunnerBusy = false
				s.agentWarmRunnerRunID = ""
				if evict || s.agentClosed || s.sessionContext().Err() != nil {
					toClose = s.agentWarmRunner
					s.agentWarmRunner = nil
				}
			} else {
				// Detached or superseded while active: close now that the turn finished.
				toClose = r
			}
			s.agentMu.Unlock()
			if toClose != nil {
				_ = toClose.Close()
			}
		})
	}
	return r, release, true
}

func (s *liveSession) evictWarmStreamRunner() {
	if s == nil {
		return
	}
	s.agentMu.Lock()
	var warmToClose *agentcli.Runner
	if !s.agentWarmRunnerBusy {
		warmToClose = s.agentWarmRunner
	}
	s.agentWarmRunner = nil
	s.agentWarmRunnerBusy = false
	s.agentWarmRunnerRunID = ""
	s.agentMu.Unlock()
	if warmToClose != nil {
		_ = warmToClose.Close()
	}
}

func (s *liveSession) recordAgentCancelSync(runID string) {
	trimmed := strings.TrimSpace(runID)
	var cancels []context.CancelFunc
	var waitDones []chan struct{}
	var warmToClose *agentcli.Runner
	var warmToCancel *agentcli.Runner

	s.agentMu.Lock()
	if trimmed == "" {
		s.agentRunGen++
		for _, fn := range s.agentPendingRuns {
			if fn != nil {
				cancels = append(cancels, fn)
			}
		}
		for _, ar := range s.agentActiveRuns {
			if ar != nil && ar.done != nil {
				waitDones = append(waitDones, ar.done)
			}
		}
		warmToClose = s.agentWarmRunner
		s.agentWarmRunner = nil
		s.agentWarmRunnerBusy = false
		s.agentWarmRunnerRunID = ""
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
		if ar := s.agentActiveRuns[trimmed]; ar != nil && ar.done != nil {
			waitDones = append(waitDones, ar.done)
		}
		if !s.agentWarmRunnerBusy {
			warmToClose = s.agentWarmRunner
			s.agentWarmRunner = nil
			s.agentWarmRunnerRunID = ""
		} else if s.agentWarmRunnerRunID == trimmed {
			warmToCancel = s.agentWarmRunner
			s.agentWarmRunner = nil
			s.agentWarmRunnerBusy = false
			s.agentWarmRunnerRunID = ""
		}
	}
	s.agentMu.Unlock()

	for _, fn := range cancels {
		fn()
	}
	if runner := s.ensureAgentRunner(); runner != nil {
		runner.Cancel(trimmed)
	}
	if warmToClose != nil {
		_ = warmToClose.Close()
	}
	if warmToCancel != nil {
		warmToCancel.Cancel(trimmed)
	}
	if s.agent != nil {
		mgr := s.agent.ensureAgentTaskManager()
		nonOwner := !s.isOwnerSession()
		var crewMgr *agentCrewManager
		if !nonOwner {
			crewMgr = s.agent.ensureAgentCrewManager()
		}
		if trimmed != "" {
			if sum, err := mgr.CancelTask(trimmed, s.id, nonOwner); err == nil {
				if crewMgr != nil {
					crewMgr.notifyTaskOrRunCancelled(&sum, trimmed, "Cancelled by user.")
				}
			} else if crewMgr != nil {
				crewMgr.notifyTaskOrRunCancelled(nil, trimmed, "Cancelled by user.")
			}
		} else {
			for _, sum := range mgr.ListForSession(s.id, nonOwner) {
				if isAgentTaskActiveStatus(sum.Status) {
					if cSum, err := mgr.CancelTask(sum.TaskID, s.id, nonOwner); err == nil && crewMgr != nil {
						crewMgr.notifyTaskOrRunCancelled(&cSum, sum.TaskID, "Cancelled by user.")
					}
				}
			}
			if crewMgr != nil {
				crewMgr.cancelActiveCrewsForOwnerSession(s.id, "Cancelled by user.")
			}
		}
	}
	if len(waitDones) > 0 {
		timer := time.NewTimer(500 * time.Millisecond)
		defer timer.Stop()
		for _, waitDone := range waitDones {
			select {
			case <-waitDone:
			case <-s.sessionContext().Done():
				return
			case <-timer.C:
				return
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
	if s.isExternalController() && !policy.AllowExternalGuest {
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

func (a *agent) policyFileModTimeNano() int64 {
	if a == nil {
		return 0
	}
	p := a.effectiveAgentPolicyPath()
	if p == "" {
		return 0
	}
	var mtime int64
	_ = agentcli.WithActiveConsoleUserFS(func() error {
		if info, err := os.Stat(p); err == nil {
			mtime = info.ModTime().UnixNano()
		}
		return nil
	})
	return mtime
}

func buildAgentPolicyCheckKey(agentID, cwd string, mtimeNano int64) string {
	cleanCwd := strings.TrimSpace(cwd)
	if cleanCwd != "" {
		cleanCwd = filepath.Clean(cleanCwd)
		if runtime.GOOS == "windows" {
			cleanCwd = strings.ToLower(cleanCwd)
		}
	}
	return strings.ToLower(strings.TrimSpace(agentID)) + "\x00" + cleanCwd + "\x00" + strconv.FormatInt(mtimeNano, 10)
}

func (s *liveSession) invalidateAgentPolicyCheckCache() {
	if s == nil {
		return
	}
	s.agentPolicyChkAt.Store(0)
	s.agentPolicyChkMu.Lock()
	s.agentPolicyChkKey = ""
	s.agentPolicyChkMu.Unlock()
}

func (a *agent) invalidateAllSessionsPolicyCheckCache() {
	if a == nil {
		return
	}
	a.mu.Lock()
	var targets []*liveSession
	for _, ls := range a.sessions {
		if ls != nil {
			targets = append(targets, ls)
		}
	}
	if a.current != nil {
		targets = append(targets, a.current)
	}
	a.mu.Unlock()
	for _, ls := range targets {
		ls.invalidateAgentPolicyCheckCache()
	}
}

func (s *liveSession) isPolicyCheckCacheHitLocked(nowMs int64, key string) bool {
	chkAt := s.agentPolicyChkAt.Load()
	return chkAt > 0 && nowMs-chkAt < 1000 && s.agentPolicyChkKey == key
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
	s.agentPolicyChkMu.Lock()
	defer s.agentPolicyChkMu.Unlock()
	if runCtx != nil && runCtx.Err() != nil {
		return false
	}
	if revoked != nil && revoked.Load() {
		return false
	}
	nowMs := time.Now().UnixMilli()
	cacheKey := buildAgentPolicyCheckKey(agentID, cwd, s.agent.policyFileModTimeNano())
	if throttled && s.isPolicyCheckCacheHitLocked(nowMs, cacheKey) {
		return true
	}
	code, errMsg, allowed := s.evaluateAgentPolicyStillAllowed(agentID, cwd)
	if allowed {
		s.agentPolicyChkKey = cacheKey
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

func (s *liveSession) checkManagedWorkloadPolicyCtx(
	workCtx context.Context,
	cancelFn func(),
	requestID, runID, agentID, cwd string,
	revoked *atomic.Bool,
	throttled bool,
) bool {
	if s == nil || s.agent == nil {
		return false
	}
	if workCtx != nil && workCtx.Err() != nil {
		return false
	}
	if revoked != nil && revoked.Load() {
		return false
	}
	s.agentPolicyChkMu.Lock()
	defer s.agentPolicyChkMu.Unlock()
	if workCtx != nil && workCtx.Err() != nil {
		return false
	}
	if revoked != nil && revoked.Load() {
		return false
	}
	nowMs := time.Now().UnixMilli()
	cacheKey := buildAgentPolicyCheckKey(agentID, cwd, s.agent.policyFileModTimeNano())
	if throttled && s.isPolicyCheckCacheHitLocked(nowMs, cacheKey) {
		return true
	}
	code, errMsg, allowed := s.evaluateAgentPolicyStillAllowed(agentID, cwd)
	if allowed {
		s.agentPolicyChkKey = cacheKey
		s.agentPolicyChkAt.Store(nowMs)
		return true
	}
	if workCtx != nil && workCtx.Err() != nil {
		return false
	}
	emitErr := true
	if revoked != nil {
		emitErr = revoked.CompareAndSwap(false, true)
	}
	if emitErr {
		if cancelFn != nil {
			cancelFn()
		}
		if code == "disabled" {
			s.stopActiveAgentWorkload()
		}
		if !s.isAgentClosed() {
			s.sendAgentError(requestID, runID, agentID, code, errMsg)
		}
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
	s.agentPtyConvID = ""
	managed := s.agentPtyManaged
	s.agentPtyManaged = nil
	runner := s.agentRunner
	writer := s.agentPtyWriter
	s.agentPtyWriter = nil
	s.agentMu.Unlock()
	if managed != nil {
		managed.detachAndClose()
	} else {
		if writer != nil {
			writer.close()
		}
		if runner != nil {
			_ = runner.ClosePTY()
		}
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
	cacheKey := buildAgentPolicyCheckKey(agentID, cwd, s.agent.policyFileModTimeNano())
	if throttled && s.isPolicyCheckCacheHitLocked(nowMs, cacheKey) {
		return true
	}
	code, errMsg, allowed := s.evaluateAgentPolicyStillAllowed(agentID, cwd)
	if allowed {
		s.agentPolicyChkKey = cacheKey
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

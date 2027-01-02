package agentapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
	"syngnat.top/deskpeer/internal/winlock"
)

const (
	// agentSafeFrameBytes keeps every JSON frame sent over DataChannelAgent
	// strictly below 56 KiB (well under the 58 KiB protocol limit and 64 KiB
	// WebRTC SCTP limit per LESSONS.md L-010).
	agentSafeFrameBytes = 56 * 1024
	// agentPTYReadChunk is capped at 32 KiB raw (~43.7 KiB base64) so framed
	// pty_output JSON always stays comfortably below agentSafeFrameBytes.
	agentPTYReadChunk = 32 * 1024
	// agentMaxBufferedBytes applies SCTP backpressure before queueing more
	// frames onto DataChannelAgent on slow links.
	agentMaxBufferedBytes = 512 * 1024
	// agentMaxConcurrentMetaReqs caps concurrent fast metadata / interactive
	// cockpit queries (catalog, list_dirs, history_*, read_file, search_files,
	// git_status, git_diff, task_list, task_subscribe, workspace_context, etc.).
	agentMaxConcurrentMetaReqs = 8
	// agentMaxConcurrentHeavyReqs isolates long-running or bandwidth-heavy
	// operations (cross_review, arena_run, download_artifact, host_snapshot,
	// worktree_apply, worktree_remove, manage_agent) in a dedicated lane so they
	// can never starve UI navigation or @ autocomplete.
	agentMaxConcurrentHeavyReqs = 4
	// agentPtyInputQueueCap bounds buffered async stdin chunks per active PTY.
	agentPtyInputQueueCap = 64
)

var (
	agentBackpressureTimeout        = 5 * time.Second
	agentControlBackpressureTimeout = 20 * time.Second
	errAgentPTYBackpressure         = errors.New("agent PTY input queue is full")
	errAgentConversationNotAllowed  = errors.New("external guests may only resume conversations started in the current session")
)

func (a *agent) effectiveAgentPolicyPath() string {
	if a != nil && strings.TrimSpace(a.agentPolicyPath) != "" {
		return strings.TrimSpace(a.agentPolicyPath)
	}
	return agentcli.EffectivePolicyPath()
}

func (a *agent) effectiveAgentHistoryPath() string {
	if a != nil && strings.TrimSpace(a.agentHistoryPath) != "" {
		return strings.TrimSpace(a.agentHistoryPath)
	}
	return agentcli.EffectiveHistoryPath()
}

func (a *agent) loadAgentCLIPolicy() (agentcli.Policy, error) {
	return agentcli.LoadPolicy(a.effectiveAgentPolicyPath())
}

func appendCapabilityUnique(caps []string, capName string) []string {
	for _, c := range caps {
		if c == capName {
			return caps
		}
	}
	return append(caps, capName)
}

func hostSupportsRemoteShellFor(goos string, disabled bool) bool {
	if disabled {
		return false
	}
	switch goos {
	case "windows", "darwin", "linux":
		return true
	default:
		return false
	}
}

func hostSupportsRemoteShell() bool {
	return hostSupportsRemoteShellFor(runtime.GOOS, envFlag("DESKPEER_DISABLE_TERMINAL"))
}

func (a *agent) agentHelloCapabilities(base []string) []string {
	caps := append([]string(nil), base...)
	caps = appendCapabilityUnique(caps, protocol.CapabilityFiles)
	caps = appendCapabilityUnique(caps, protocol.CapabilityMultiSession)
	caps = appendCapabilityUnique(caps, protocol.CapabilityVideoPause)
	if wolRelayEnabled() {
		caps = appendCapabilityUnique(caps, protocol.CapabilityWoLRelay)
	}
	if a != nil && a.canRemoteSelfUpdate() {
		caps = appendCapabilityUnique(caps, protocol.CapabilityRemoteUpdate)
	}
	if hostSupportsRemoteShell() {
		caps = appendCapabilityUnique(caps, protocol.CapabilityShell)
	}
	if !envFlag("DESKPEER_DISABLE_PORT_FORWARD") && a.loadHostPolicySafe().EffectivePortForwardEnabled() {
		caps = appendCapabilityUnique(caps, protocol.CapabilityPortForward)
	}
	policy, err := a.loadAgentCLIPolicy()
	if err == nil && policy.Enabled {
		caps = appendCapabilityUnique(caps, protocol.CapabilityAgentCLI)
	}
	return caps
}

func (a *agent) agentHelloCapabilitiesForShare(base []string) []string {
	caps := append([]string(nil), base...)
	caps = appendCapabilityUnique(caps, protocol.CapabilityMultiSession)
	caps = appendCapabilityUnique(caps, protocol.CapabilityVideoPause)
	guestPolicy := a.currentGuestPolicy()
	if guestPolicy.DefaultPermissions.Files {
		caps = appendCapabilityUnique(caps, protocol.CapabilityFiles)
	}
	if hostSupportsRemoteShell() && guestPolicy.DefaultPermissions.Terminal {
		caps = appendCapabilityUnique(caps, protocol.CapabilityShell)
	}
	if !envFlag("DESKPEER_DISABLE_PORT_FORWARD") && a.loadHostPolicySafe().EffectivePortForwardEnabled() && guestPolicy.DefaultPermissions.PortForward {
		caps = appendCapabilityUnique(caps, protocol.CapabilityPortForward)
	}
	policy, err := a.loadAgentCLIPolicy()
	if err == nil && policy.Enabled && policy.AllowExternalGuest {
		caps = appendCapabilityUnique(caps, protocol.CapabilityAgentCLI)
	}
	return caps
}

func (a *agent) validateShellSessionRequest(env protocol.Envelope, req protocol.SessionRequestPayload) error {
	if protocol.NormalizeSessionKind(req.SessionKind) != protocol.SessionKindShell {
		return nil
	}
	if envFlag("DESKPEER_DISABLE_TERMINAL") {
		a.sendReject(env, "Remote shell terminal is disabled on this device.")
		return errors.New("remote shell terminal is disabled")
	}
	if !hostSupportsRemoteShell() {
		a.sendReject(env, "Remote shell terminal is not supported on this operating system.")
		return errors.New("remote shell terminal is unsupported")
	}
	if strings.HasPrefix(env.DeviceID, "guest-") && !a.currentGuestPolicy().DefaultPermissions.Terminal {
		a.sendReject(env, "Remote shell terminal is disabled for guest sessions on this device.")
		return errors.New("remote shell terminal is disabled for guest sessions")
	}
	return nil
}

func (a *agent) validateFilesSessionRequest(env protocol.Envelope, req protocol.SessionRequestPayload) error {
	if protocol.NormalizeSessionKind(req.SessionKind) != protocol.SessionKindFiles {
		return nil
	}
	if strings.HasPrefix(env.DeviceID, "guest-") && !a.currentGuestPolicy().DefaultPermissions.Files {
		a.sendReject(env, "File transfer is disabled for guest sessions on this device.")
		return errors.New("file transfer is disabled for guest sessions")
	}
	return nil
}

func (a *agent) validateSessionKindRequest(env protocol.Envelope, req protocol.SessionRequestPayload) error {
	switch protocol.NormalizeSessionKind(req.SessionKind) {
	case protocol.SessionKindAgent:
		return a.validateAgentSessionRequest(env, req)
	case protocol.SessionKindShell:
		return a.validateShellSessionRequest(env, req)
	case protocol.SessionKindFiles:
		return a.validateFilesSessionRequest(env, req)
	case protocol.SessionKindPortForward:
		return a.validatePortForwardSessionRequest(env, req)
	default:
		return nil
	}
}

// validateAgentSessionRequest enforces host policy before accepting or
// prompting for a session_kind="agent" request.
func (a *agent) validateAgentSessionRequest(env protocol.Envelope, req protocol.SessionRequestPayload) error {
	if protocol.NormalizeSessionKind(req.SessionKind) != protocol.SessionKindAgent {
		return nil
	}
	policy, err := a.loadAgentCLIPolicy()
	if err != nil {
		a.sendReject(env, "Agent CLI policy could not be loaded on this device.")
		return err
	}
	if !policy.Enabled {
		a.sendReject(env, "Remote Agent CLI mode is not enabled on this device.")
		return errors.New("agent cli mode is disabled")
	}
	if (strings.HasPrefix(env.DeviceID, "guest-") || req.ExternalGrant) && !policy.AllowExternalGuest {
		a.sendReject(env, "External guest access to Agent CLI is disabled on this device.")
		return errors.New("external guest agent cli access is disabled")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	detected := a.detectAgentCLIs(ctx, policy, false)
	cancel()
	if len(agentcli.EnabledAvailableAgents(detected)) == 0 {
		a.sendReject(env, "No enabled and available Agent CLIs on this device.")
		return errors.New("no enabled agent clis available")
	}
	return nil
}

func (s *liveSession) isExternalGuest() bool {
	return s != nil && strings.HasPrefix(s.controllerID, "guest-")
}

func (s *liveSession) recordGuestConvID(convID string) {
	convID = strings.TrimSpace(convID)
	if convID == "" || s.isOwnerSession() {
		return
	}
	s.agentMu.Lock()
	if s.agentGuestConvs == nil {
		s.agentGuestConvs = make(map[string]bool)
	}
	s.agentGuestConvs[convID] = true
	s.agentMu.Unlock()
}

func (s *liveSession) validateGuestConversationResume(convID string) error {
	convID = strings.TrimSpace(convID)
	if convID == "" || s.isOwnerSession() {
		return nil
	}
	s.agentMu.Lock()
	allowed := s.agentGuestConvs != nil && s.agentGuestConvs[convID]
	s.agentMu.Unlock()
	if !allowed {
		return errAgentConversationNotAllowed
	}
	return nil
}

func (s *liveSession) agentChannel() *webrtc.DataChannel {
	s.channelsMu.RLock()
	defer s.channelsMu.RUnlock()
	return s.channels.Agent
}

func (s *liveSession) isAgentClosed() bool {
	if s == nil || s.sessionContext().Err() != nil {
		return true
	}
	s.agentMu.Lock()
	closed := s.agentClosed
	s.agentMu.Unlock()
	return closed
}

// ensureAgentRunner returns the session's Runner, or nil if the session has
// already been closed (tombstone check prevents post-close runner resurrection).
func (s *liveSession) ensureAgentRunner() *agentcli.Runner {
	if s == nil || s.sessionContext().Err() != nil {
		return nil
	}
	s.agentMu.Lock()
	defer s.agentMu.Unlock()
	if s.agentClosed {
		return nil
	}
	if s.agentRunner == nil {
		s.agentRunner = agentcli.NewRunner()
	}
	return s.agentRunner
}

func isHeavyAgentRequest(msgType string) bool {
	switch msgType {
	case protocol.AgentMsgCrossReview,
		protocol.AgentMsgArenaRun,
		protocol.AgentMsgCrewStart,
		protocol.AgentMsgCrewAction,
		protocol.AgentMsgDownloadArtifact,
		protocol.AgentMsgHostSnapshot,
		protocol.AgentMsgWorktreeApply,
		protocol.AgentMsgWorktreeRemove,
		protocol.AgentMsgManageAgent:
		return true
	default:
		return false
	}
}

func (s *liveSession) tryAcquireAgentReqSlot() bool {
	return s.tryAcquireAgentMetaSlot()
}

func (s *liveSession) releaseAgentReqSlot() {
	s.releaseAgentMetaSlot()
}

func (s *liveSession) tryAcquireAgentMetaSlot() bool {
	s.agentMu.Lock()
	if s.agentReqSem == nil {
		s.agentReqSem = make(chan struct{}, agentMaxConcurrentMetaReqs)
	}
	sem := s.agentReqSem
	s.agentMu.Unlock()
	select {
	case sem <- struct{}{}:
		return true
	default:
		return false
	}
}

func (s *liveSession) releaseAgentMetaSlot() {
	s.agentMu.Lock()
	sem := s.agentReqSem
	s.agentMu.Unlock()
	if sem != nil {
		<-sem
	}
}

func (s *liveSession) tryAcquireAgentHeavySlot() bool {
	s.agentMu.Lock()
	if s.agentHeavyReqSem == nil {
		s.agentHeavyReqSem = make(chan struct{}, agentMaxConcurrentHeavyReqs)
	}
	sem := s.agentHeavyReqSem
	s.agentMu.Unlock()
	select {
	case sem <- struct{}{}:
		return true
	default:
		return false
	}
}

func (s *liveSession) releaseAgentHeavySlot() {
	s.agentMu.Lock()
	sem := s.agentHeavyReqSem
	s.agentMu.Unlock()
	if sem != nil {
		<-sem
	}
}

func (s *liveSession) sendAgentMode() {
	control := s.controlChannel()
	if control == nil {
		return
	}
	enabled := true
	_ = session.SendControl(control, protocol.ControlMessage{
		Type:    protocol.ControlAgentMode,
		Enabled: &enabled,
		Message: protocol.SessionKindAgent,
	})
}

func (s *liveSession) agentChannelAllowed() bool {
	if s == nil || s.shellOnly || s.filesOnly || s.portForwardOnly {
		return false
	}
	return (s.agentOnly || s.canManageAgentRoots()) && s.currentPermissions().AgentCLI
}

func (s *liveSession) attachAgentChannel(dc *webrtc.DataChannel) {
	if !s.agentChannelAllowed() {
		dc.OnMessage(func(webrtc.DataChannelMessage) {
			s.sendAgentRawError(dc, "", "", "agent_not_enabled", "Agent CLI channel is only available in agent sessions.")
		})
		return
	}
	s.channelsMu.Lock()
	s.channels.Agent = dc
	s.channelsMu.Unlock()

	dc.OnOpen(func() {
		s.spawnAgentWorker(func() {
			s.sendAgentCatalog("", false)
		})
	})
	dc.OnMessage(func(msg webrtc.DataChannelMessage) {
		s.handleAgentMessage(msg.Data)
	})
	dc.OnClose(func() {
		go s.stopAgentCLI()
	})
}

func (s *liveSession) spawnAgentWorker(fn func()) bool {
	if s == nil || fn == nil {
		return false
	}
	s.agentMu.Lock()
	if s.agentClosed {
		s.agentMu.Unlock()
		return false
	}
	s.agentWG.Add(1)
	s.agentMu.Unlock()
	go func() {
		defer s.agentWG.Done()
		fn()
	}()
	return true
}

func (s *liveSession) attachRejectedAgentOnlyTerminalChannel(dc *webrtc.DataChannel) {
	dc.OnMessage(func(webrtc.DataChannelMessage) {
		raw, err := json.Marshal(protocol.TerminalMessage{
			Type:  protocol.TerminalMsgError,
			Error: "Free shell terminal is disabled in agent-only sessions.",
		})
		if err == nil && dc.ReadyState() == webrtc.DataChannelStateOpen {
			_ = dc.SendText(string(raw))
		}
	})
}

func (s *liveSession) sendAgentRawError(dc *webrtc.DataChannel, reqID, runID, code, errText string) {
	if dc == nil || dc.ReadyState() != webrtc.DataChannelStateOpen {
		return
	}
	msg := protocol.AgentMessage{
		Type:      protocol.AgentMsgError,
		RequestID: reqID,
		RunID:     runID,
		ErrorCode: code,
		Error:     errText,
	}
	wire, err := protocol.MarshalAgentMessage(msg)
	if err != nil {
		return
	}
	s.agentSendMu.Lock()
	defer s.agentSendMu.Unlock()
	_ = dc.SendText(string(wire))
}

func (s *liveSession) sendAgentError(reqID, runID, agentID, code, errText string) {
	s.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgError,
		RequestID: reqID,
		RunID:     runID,
		AgentID:   agentID,
		ErrorCode: code,
		Error:     errText,
	})
}

func (s *liveSession) handleAgentMessage(raw []byte) {
	if !s.agentChannelAllowed() || s.isAgentClosed() {
		return
	}
	msg, err := protocol.UnmarshalAgentMessage(raw)
	if err != nil {
		s.sendAgentError("", "", "", "invalid_message", err.Error())
		return
	}
	switch msg.Type {
	case protocol.AgentMsgCatalog:
		if !s.tryAcquireAgentReqSlot() {
			s.sendAgentError(msg.RequestID, "", "", "too_many_requests", "too many concurrent agent requests")
			return
		}
		if !s.spawnAgentWorker(func() {
			defer s.releaseAgentReqSlot()
			s.sendAgentCatalog(msg.RequestID, msg.Refresh)
		}) {
			s.releaseAgentReqSlot()
		}
	case protocol.AgentMsgAddRoot:
		if !s.tryAcquireAgentReqSlot() {
			s.sendAgentError(msg.RequestID, "", "", "too_many_requests", "too many concurrent agent requests")
			return
		}
		if !s.spawnAgentWorker(func() {
			defer s.releaseAgentReqSlot()
			s.handleAgentAddRoot(msg)
		}) {
			s.releaseAgentReqSlot()
		}
	case protocol.AgentMsgListDirs:
		if !s.tryAcquireAgentReqSlot() {
			s.sendAgentError(msg.RequestID, "", "", "too_many_requests", "too many concurrent agent requests")
			return
		}
		if !s.spawnAgentWorker(func() {
			defer s.releaseAgentReqSlot()
			s.handleAgentListDirs(msg)
		}) {
			s.releaseAgentReqSlot()
		}
	case protocol.AgentMsgHistoryList:
		if !s.tryAcquireAgentReqSlot() {
			s.sendAgentError(msg.RequestID, "", msg.AgentID, "too_many_requests", "too many concurrent agent requests")
			return
		}
		if !s.spawnAgentWorker(func() {
			defer s.releaseAgentReqSlot()
			s.handleAgentHistoryList(msg)
		}) {
			s.releaseAgentReqSlot()
		}
	case protocol.AgentMsgHistoryLoad:
		if !s.tryAcquireAgentReqSlot() {
			s.sendAgentError(msg.RequestID, "", msg.AgentID, "too_many_requests", "too many concurrent agent requests")
			return
		}
		watchSeq := s.noteAgentHistoryLoadTarget(msg.AgentID, msg.ConversationID)
		if !s.spawnAgentWorker(func() {
			defer s.releaseAgentReqSlot()
			s.handleAgentHistoryLoad(msg, watchSeq)
		}) {
			s.releaseAgentReqSlot()
		}
	case protocol.AgentMsgRun:
		runID := strings.TrimSpace(msg.RunID)
		if runID == "" {
			runID = protocol.NewID()
		}
		msg.RunID = runID
		runGen, release, ok := s.acquireAgentRunSlot(runID, msg.TaskID, msg.AgentID, msg.ConversationID)
		if !ok {
			s.sendAgentError(msg.RequestID, runID, msg.AgentID, "run_already_active", agentcli.ErrRunAlreadyActive.Error())
			return
		}
		s.noteAgentRunFocus(runID, msg.AgentID, msg.ConversationID)
		s.stopAgentHistoryWatchForConversation(msg.ConversationID)
		if !s.spawnAgentWorker(func() {
			defer release()
			s.handleAgentRun(msg, runGen, release)
		}) {
			release()
		}
	case protocol.AgentMsgCancel:
		s.recordAgentCancelSync(msg.RunID)
	case protocol.AgentMsgPtyOpen:
		if !s.enqueueAgentPtyOp(agentPtyOpOpen, msg) {
			s.sendAgentError(msg.RequestID, "", msg.AgentID, "too_many_requests", "too many pending PTY operations")
		}
	case protocol.AgentMsgPtyInput:
		s.handleAgentPtyInput(msg)
	case protocol.AgentMsgPtyResize:
		if !s.enqueueAgentPtyOp(agentPtyOpResize, msg) {
			s.sendAgentError(msg.RequestID, "", msg.AgentID, "too_many_requests", "too many pending PTY operations")
		}
	case protocol.AgentMsgPtyClose:
		if !s.enqueueAgentPtyOp(agentPtyOpClose, msg) {
			s.sendAgentError(msg.RequestID, "", msg.AgentID, "too_many_requests", "too many pending PTY operations")
		}
	case protocol.AgentMsgUploadStart:
		s.handleAgentUploadStart(msg)
	case protocol.AgentMsgUploadChunk:
		s.handleAgentUploadChunk(msg)
	case protocol.AgentMsgUploadFinish:
		s.handleAgentUploadFinish(msg)
	case protocol.AgentMsgUploadCancel:
		s.handleAgentUploadCancel(msg)
	case protocol.AgentMsgApprovalDecision:
		s.handleAgentApprovalDecision(msg)
	case protocol.AgentMsgQuestionAnswer:
		s.handleAgentQuestionAnswer(msg)
	case protocol.AgentMsgTaskCancel:
		s.handleAgentTaskCancel(msg)
	case protocol.AgentMsgTaskDelete:
		s.handleAgentTaskDelete(msg)
	case protocol.AgentMsgGitDiff,
		protocol.AgentMsgGitRevertFile,
		protocol.AgentMsgGitStatus,
		protocol.AgentMsgGitStage,
		protocol.AgentMsgGitCommit,
		protocol.AgentMsgGitCheckout,
		protocol.AgentMsgReadFile,
		protocol.AgentMsgSearchFiles,
		protocol.AgentMsgHostBrowse,
		protocol.AgentMsgAttachHostFile,
		protocol.AgentMsgHostSnapshot,
		protocol.AgentMsgDownloadArtifact,
		protocol.AgentMsgRollbackCheckpoint,
		protocol.AgentMsgTaskList,
		protocol.AgentMsgTaskSubscribe,
		protocol.AgentMsgHandoff,
		protocol.AgentMsgCrossReview,
		protocol.AgentMsgManageAgent,
		protocol.AgentMsgArenaRun,
		protocol.AgentMsgWorktreeList,
		protocol.AgentMsgWorktreeApply,
		protocol.AgentMsgWorktreeRemove,
		protocol.AgentMsgWorkspaceContext,
		protocol.AgentMsgSessionMetaUpdate,
		protocol.AgentMsgCrewStart,
		protocol.AgentMsgCrewAction,
		protocol.AgentMsgCrewSend,
		protocol.AgentMsgCrewGateResolve,
		protocol.AgentMsgCrewList:
		if isHeavyAgentRequest(msg.Type) {
			if !s.tryAcquireAgentHeavySlot() {
				s.sendAgentError(msg.RequestID, "", msg.AgentID, "too_many_requests", "too many concurrent heavy agent operations")
				return
			}
			if !s.spawnAgentWorker(func() {
				defer s.releaseAgentHeavySlot()
				s.dispatchAgentCockpitReq(msg)
			}) {
				s.releaseAgentHeavySlot()
			}
			return
		}
		if !s.tryAcquireAgentMetaSlot() {
			s.sendAgentError(msg.RequestID, "", msg.AgentID, "too_many_requests", "too many concurrent agent requests")
			return
		}
		if !s.spawnAgentWorker(func() {
			defer s.releaseAgentMetaSlot()
			s.dispatchAgentCockpitReq(msg)
		}) {
			s.releaseAgentMetaSlot()
		}
	}
}

func (s *liveSession) dispatchAgentCockpitReq(msg protocol.AgentMessage) {
	switch msg.Type {
	case protocol.AgentMsgGitDiff:
		s.handleAgentGitDiff(msg)
	case protocol.AgentMsgGitRevertFile:
		s.handleAgentGitRevertFile(msg)
	case protocol.AgentMsgReadFile:
		s.handleAgentReadFile(msg)
	case protocol.AgentMsgSearchFiles:
		s.handleAgentSearchFiles(msg)
	case protocol.AgentMsgHostBrowse:
		s.handleAgentHostBrowse(msg)
	case protocol.AgentMsgAttachHostFile:
		s.handleAgentAttachHostFile(msg)
	case protocol.AgentMsgHostSnapshot:
		s.handleAgentHostSnapshot(msg)
	case protocol.AgentMsgDownloadArtifact:
		s.handleAgentDownloadArtifact(msg)
	case protocol.AgentMsgRollbackCheckpoint:
		s.handleAgentRollbackCheckpoint(msg)
	case protocol.AgentMsgTaskList:
		s.handleAgentTaskList(msg)
	case protocol.AgentMsgTaskSubscribe:
		s.handleAgentTaskSubscribe(msg)
	case protocol.AgentMsgHandoff:
		s.handleAgentHandoff(msg)
	case protocol.AgentMsgCrossReview:
		s.handleAgentCrossReview(msg)
	case protocol.AgentMsgManageAgent:
		s.handleAgentManage(msg)
	case protocol.AgentMsgGitStatus:
		s.handleAgentGitStatus(msg)
	case protocol.AgentMsgGitStage:
		s.handleAgentGitStage(msg)
	case protocol.AgentMsgGitCommit:
		s.handleAgentGitCommit(msg)
	case protocol.AgentMsgGitCheckout:
		s.handleAgentGitCheckout(msg)
	case protocol.AgentMsgArenaRun:
		s.handleAgentArenaRun(msg)
	case protocol.AgentMsgWorktreeList:
		s.handleAgentWorktreeList(msg)
	case protocol.AgentMsgWorktreeApply:
		s.handleAgentWorktreeApply(msg)
	case protocol.AgentMsgWorktreeRemove:
		s.handleAgentWorktreeRemove(msg)
	case protocol.AgentMsgWorkspaceContext:
		s.handleAgentWorkspaceContext(msg)
	case protocol.AgentMsgSessionMetaUpdate:
		s.handleAgentSessionMetaUpdate(msg)
	case protocol.AgentMsgCrewStart:
		s.handleAgentCrewStart(msg)
	case protocol.AgentMsgCrewAction:
		s.handleAgentCrewAction(msg)
	case protocol.AgentMsgCrewSend:
		s.handleAgentCrewSend(msg)
	case protocol.AgentMsgCrewGateResolve:
		s.handleAgentCrewGateResolve(msg)
	case protocol.AgentMsgCrewList:
		s.handleAgentCrewList(msg)
	}
}

func (s *liveSession) sendAgentCatalog(requestID string, forceRefresh bool) {
	if s == nil || s.agent == nil || s.isAgentClosed() {
		return
	}
	seq := s.agentCatalogSeq.Add(1)
	rawPolicy, err := s.agent.loadAgentCLIPolicy()
	if err != nil {
		s.sendAgentError(requestID, "", "", "policy_error", err.Error())
		return
	}
	if !rawPolicy.Enabled {
		s.stopActiveAgentWorkload()
		s.sendAgentError(requestID, "", "", "disabled", "Remote Agent CLI mode is disabled on this device.")
		return
	}
	if s.isExternalController() && !rawPolicy.AllowExternalGuest {
		s.stopActiveAgentWorkload()
		s.sendAgentError(requestID, "", "", "disabled", "External guest access to Agent CLI is disabled on this device.")
		return
	}
	if forceRefresh {
		agentcli.InvalidateDetectCache()
	}
	policy, discovered, err := s.loadEffectiveAgentPolicyWithRefresh(forceRefresh)
	if err != nil {
		s.sendAgentError(requestID, "", "", "policy_error", err.Error())
		return
	}
	isOwner := s.isOwnerSession()
	canManage := s.canManageAgentRoots()
	ctx, cancel := context.WithTimeout(s.sessionContext(), 6*time.Second)
	detected := s.agent.detectAgentCLIs(ctx, policy, forceRefresh)
	if isOwner && s.agent.agentDetectFn == nil {
		agentcli.PopulateDetectedAgentModels(ctx, detected, s.agent.agentNativeHome)
	}
	cancel()
	var history []protocol.AgentHistoryItem
	if isOwner {
		history = s.agent.agentHistoryStore().ListActiveWithNative(policy, "", agentcli.MaxCatalogHistoryItems)
		history = s.applySessionMetaToHistory(history)
	}
	catalog := agentcli.BuildCatalogWithWorkspaces(policy, detected, history, discovered, canManage, canManage)
	catalog.CanManageAgents = canManage
	catalog.AllowExternalGuest = rawPolicy.AllowExternalGuest
	catalog.AgentEnabled = rawPolicy.Enabled
	if len(rawPolicy.AllowedRoots) == 0 && len(catalog.DiscoveredWorkspaces) > 0 && catalog.DiscoveredWorkspaces[0].Allowed {
		catalog.DefaultCwd = catalog.DiscoveredWorkspaces[0].Path
	}
	if isOwner {
		s.agent.populateCatalogSlashCommands(&catalog)
	}
	catalog.DefaultApprovalPolicy = protocol.AgentApprovalPolicyBalanced
	catalog.SupportsSnapshot = isOwner && !envFlag("DESKPEER_DISABLE_SNAPSHOT")
	catalog.SupportsTasks = true
	catalog.ActiveTasks = s.agent.ensureAgentTaskManager().ListForSession(s.id, !isOwner)
	catalog.SupportsCrew = isOwner
	if isOwner {
		catalog.ActiveCrews = s.agent.ensureAgentCrewManager().ListSummaries("")
	}
	fitAgentCatalogToFrame(&catalog, requestID)
	s.agentMu.Lock()
	if requestID == "" && seq < s.agentCatalogSentSeq {
		s.agentMu.Unlock()
		return
	}
	if seq > s.agentCatalogSentSeq {
		s.agentCatalogSentSeq = seq
	}
	s.agentMu.Unlock()
	s.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgCatalog,
		RequestID: requestID,
		Catalog:   &catalog,
	})
}

func (s *liveSession) handleAgentListDirs(msg protocol.AgentMessage) {
	if s.isAgentClosed() {
		return
	}
	policy, _, err := s.loadEffectiveAgentPolicy()
	if err != nil {
		s.sendAgentError(msg.RequestID, "", "", "policy_error", err.Error())
		return
	}
	if !policy.Enabled {
		s.stopActiveAgentWorkload()
		s.sendAgentError(msg.RequestID, "", "", "disabled", "Remote Agent CLI mode is disabled on this device.")
		return
	}
	if s.isExternalController() && !policy.AllowExternalGuest {
		s.stopActiveAgentWorkload()
		s.sendAgentError(msg.RequestID, "", "", "disabled", "External guest access to Agent CLI is disabled on this device.")
		return
	}
	dirs, err := agentcli.ListSubdirs(msg.Cwd, policy.AllowedRoots)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", "", agentCLIErrorCode(err), err.Error())
		return
	}
	s.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgDirs,
		RequestID: msg.RequestID,
		Cwd:       msg.Cwd,
		Dirs:      dirs,
	})
}

func (s *liveSession) handleAgentHistoryList(msg protocol.AgentMessage) {
	if s.isAgentClosed() {
		return
	}
	policy, _, err := s.loadEffectiveAgentPolicy()
	if err != nil {
		s.sendAgentError(msg.RequestID, "", "", "policy_error", err.Error())
		return
	}
	if !policy.Enabled {
		s.stopActiveAgentWorkload()
		s.sendAgentError(msg.RequestID, "", msg.AgentID, "disabled", "Remote Agent CLI mode is disabled on this device.")
		return
	}
	if s.isExternalController() && !policy.AllowExternalGuest {
		s.stopActiveAgentWorkload()
		s.sendAgentError(msg.RequestID, "", msg.AgentID, "disabled", "External guest access to Agent CLI is disabled on this device.")
		return
	}
	// Never expose host owner's local history or prompt titles to non-owner sessions.
	if !s.isOwnerSession() {
		s.sendAgentMsg(protocol.AgentMessage{
			Type:      protocol.AgentMsgHistory,
			RequestID: msg.RequestID,
			AgentID:   msg.AgentID,
		})
		return
	}
	limit := agentcli.MaxCatalogHistoryItems
	if strings.TrimSpace(msg.AgentID) != "" {
		limit = agentcli.MaxHistoryPerAgent
	}
	filtered := s.agent.agentHistoryStore().ListWithNativeFiltered(policy, msg.AgentID, msg.Cwd, limit)
	filtered = s.applySessionMetaToHistory(filtered)
	filtered = fitAgentHistoryToFrame(filtered, msg.RequestID, msg.AgentID, msg.Cwd)
	s.sendAgentMsg(protocol.AgentMessage{
		Type:      protocol.AgentMsgHistory,
		RequestID: msg.RequestID,
		AgentID:   msg.AgentID,
		Cwd:       msg.Cwd,
		Sessions:  filtered,
	})
}

func (s *liveSession) handleAgentHistoryLoad(msg protocol.AgentMessage, watchSeq uint64) {
	if s.isAgentClosed() {
		return
	}
	if err := s.validateGuestConversationResume(msg.ConversationID); err != nil {
		s.sendAgentError(msg.RequestID, "", msg.AgentID, "conversation_not_allowed", err.Error())
		return
	}
	policy, resolvedAgent, realCwd, err := s.resolveAgentAndCwd(msg.AgentID, msg.Cwd)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", msg.AgentID, agentCLIErrorCode(err), err.Error())
		return
	}
	limit := msg.Limit
	if limit <= 0 || limit > agentcli.DefaultHistoryTranscriptMaxMessages {
		limit = agentcli.DefaultHistoryTranscriptMaxMessages
	}
	agentKind := strings.TrimSpace(resolvedAgent.Kind)
	if agentKind == "" {
		agentKind = resolvedAgent.ID
	}
	convID := strings.TrimSpace(msg.ConversationID)
	if !s.isCurrentHistoryWatchSeq(watchSeq) {
		return
	}
	if activeTask := s.findVisibleActiveTaskByConversation(resolvedAgent.ID, convID); activeTask != nil {
		res, loadErr := s.agent.loadAgentConversationTranscript(policy, agentKind, realCwd, convID, limit)
		if loadErr != nil {
			code := agentCLIErrorCode(loadErr)
			if code == "workspace_not_allowed" || code == "no_allowed_roots" || code == "agent_not_allowed" || code == "disabled" {
				s.sendAgentError(msg.RequestID, "", resolvedAgent.ID, code, loadErr.Error())
				return
			}
			res = agentcli.TranscriptResult{}
		}
		res = stripTrailingPartialAssistantMessages(res)
		if !s.isCurrentHistoryWatchSeq(watchSeq) {
			return
		}
		s.agentTaskSubMu.Lock()
		defer s.agentTaskSubMu.Unlock()
		if !s.isCurrentHistoryWatchSeq(watchSeq) {
			return
		}
		s.cancelActiveHistoryWatchKeepSeq()
		if !s.sendAgentMsgCtx(s.sessionContext(), protocol.AgentMessage{
			Type:           protocol.AgentMsgHistoryMessages,
			RequestID:      msg.RequestID,
			Refresh:        msg.Refresh,
			AgentID:        resolvedAgent.ID,
			Cwd:            realCwd,
			ConversationID: convID,
			Messages:       res.Messages,
			HasMore:        res.HasMore,
			TotalMessages:  res.TotalMessages,
			InProgress:     false,
		}) {
			return
		}
		activeTask.SubscribeAndReplay(s.id, "", 0, true, s.isAgentClosed, s.makeTaskSender())
		return
	}
	var fp string
	if s.isOwnerSession() {
		fp = s.agent.fingerprintAgentConversationTranscript(policy, agentKind, realCwd, convID)
	}
	res, err := s.agent.loadAgentConversationTranscript(policy, agentKind, realCwd, convID, limit)
	if err != nil {
		s.sendAgentError(msg.RequestID, "", resolvedAgent.ID, agentCLIErrorCode(err), err.Error())
		return
	}
	if !s.canEmitHistoryWatchSnapshot(watchSeq, resolvedAgent.ID, convID) {
		return
	}
	if !s.sendAgentMsgCtx(s.sessionContext(), protocol.AgentMessage{
		Type:           protocol.AgentMsgHistoryMessages,
		RequestID:      msg.RequestID,
		Refresh:        msg.Refresh,
		AgentID:        resolvedAgent.ID,
		Cwd:            realCwd,
		ConversationID: convID,
		Messages:       res.Messages,
		HasMore:        res.HasMore,
		TotalMessages:  res.TotalMessages,
		InProgress:     res.InProgress,
	}) {
		return
	}
	if s.isOwnerSession() && s.canEmitHistoryWatchSnapshot(watchSeq, resolvedAgent.ID, convID) {
		s.startAgentHistoryWatch(watchSeq, resolvedAgent.ID, agentKind, realCwd, convID, limit, res, fp)
	}
}

func fitAgentCatalogToFrame(catalog *protocol.AgentCatalog, requestID string) {
	if catalog == nil {
		return
	}
	msg := protocol.AgentMessage{
		Type:      protocol.AgentMsgCatalog,
		RequestID: requestID,
		Catalog:   catalog,
	}
	for len(catalog.RecentSessions) > 0 {
		if _, err := protocol.MarshalAgentMessage(msg); err == nil {
			return
		}
		nextLen := len(catalog.RecentSessions) * 3 / 4
		if nextLen == len(catalog.RecentSessions) {
			nextLen--
		}
		catalog.RecentSessions = catalog.RecentSessions[:nextLen]
	}
	if len(catalog.ActiveCrews) > 0 {
		for level := 1; level <= 4; level++ {
			if _, err := protocol.MarshalAgentMessage(msg); err == nil {
				return
			}
			catalog.ActiveCrews = compactCrewSummariesForFrame(catalog.ActiveCrews, level)
		}
		for len(catalog.ActiveCrews) > 0 {
			if _, err := protocol.MarshalAgentMessage(msg); err == nil {
				return
			}
			catalog.ActiveCrews = catalog.ActiveCrews[:len(catalog.ActiveCrews)/2]
		}
	}
}

func fitAgentHistoryToFrame(items []protocol.AgentHistoryItem, requestID, agentID, cwd string) []protocol.AgentHistoryItem {
	out := items
	for len(out) > 0 {
		msg := protocol.AgentMessage{
			Type:      protocol.AgentMsgHistory,
			RequestID: requestID,
			AgentID:   agentID,
			Cwd:       cwd,
			Sessions:  out,
		}
		if _, err := protocol.MarshalAgentMessage(msg); err == nil {
			return out
		}
		nextLen := len(out) * 3 / 4
		if nextLen == len(out) {
			nextLen--
		}
		out = agentcli.CapHistoryPreservingArchive(out, nextLen)
	}
	return out
}

func (s *liveSession) resolveAgentAndCwd(agentID, rawCwd string) (agentcli.Policy, agentcli.DetectedAgent, string, error) {
	policy, _, err := s.loadEffectiveAgentPolicy()
	if err != nil {
		return agentcli.Policy{}, agentcli.DetectedAgent{}, "", err
	}
	if !policy.Enabled {
		s.stopActiveAgentWorkload()
		return agentcli.Policy{}, agentcli.DetectedAgent{}, "", errAgentCLIDisabled
	}
	if s.isExternalController() && !policy.AllowExternalGuest {
		s.stopActiveAgentWorkload()
		return agentcli.Policy{}, agentcli.DetectedAgent{}, "", errAgentCLIGuestDisabled
	}
	ctx, cancel := context.WithTimeout(s.sessionContext(), 5*time.Second)
	detected := s.agent.detectAgentCLIs(ctx, policy, false)
	cancel()
	resolvedAgent, err := agentcli.ResolveEnabledAgent(detected, agentID)
	if err != nil {
		return agentcli.Policy{}, agentcli.DetectedAgent{}, "", err
	}
	cwd := strings.TrimSpace(rawCwd)
	if cwd == "" && len(policy.AllowedRoots) > 0 {
		cwd = policy.AllowedRoots[0]
	}
	realCwd, err := agentcli.ValidateWorkspaceDir(cwd, policy.AllowedRoots)
	if err != nil {
		return agentcli.Policy{}, agentcli.DetectedAgent{}, "", err
	}
	return policy, resolvedAgent, realCwd, nil
}

var (
	errAgentCLIDisabled      = errors.New("Remote Agent CLI mode is disabled on this device.")
	errAgentCLIGuestDisabled = errors.New("External guest access to Agent CLI is disabled on this device.")
)

func (s *liveSession) handleAgentRun(msg protocol.AgentMessage, runGen uint64, releaseInFlight func()) {
	s.handleAgentRunWithWorktree(msg, runGen, releaseInFlight, "", "", nil)
}

func (s *liveSession) handleAgentRunWithWorktree(
	msg protocol.AgentMessage,
	runGen uint64,
	releaseInFlight func(),
	precreatedOrigCwd string,
	precreatedWorktreePath string,
	precreatedAllowedRoots []string,
) {
	createdOrigCwd := precreatedOrigCwd
	createdWorktreePath := precreatedWorktreePath
	createdAllowedRoots := precreatedAllowedRoots
	cleanupCreatedWorktree := func() {
		if createdWorktreePath == "" || createdOrigCwd == "" {
			return
		}
		wtPath := createdWorktreePath
		createdWorktreePath = ""
		rmCtx, rmCancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = agentcli.RemoveTaskWorktreeInRoots(rmCtx, createdOrigCwd, wtPath, createdAllowedRoots)
		rmCancel()
	}

	if s.ensureAgentRunner() == nil {
		cleanupCreatedWorktree()
		return
	}
	runID := strings.TrimSpace(msg.RunID)
	if runID == "" {
		runID = protocol.NewID()
	}
	if s.isAgentRunCancelled(runID, runGen) {
		cleanupCreatedWorktree()
		if releaseInFlight != nil {
			releaseInFlight()
		}
		if !s.isAgentClosed() {
			s.sendAgentCancelledTurnDone(runID, msg.AgentID, msg.ConversationID)
		}
		return
	}
	if err := s.validateGuestConversationResume(msg.ConversationID); err != nil {
		cleanupCreatedWorktree()
		s.sendAgentError(msg.RequestID, runID, msg.AgentID, "conversation_not_allowed", err.Error())
		return
	}
	policy, resolvedAgent, realCwd, err := s.resolveAgentAndCwd(msg.AgentID, msg.Cwd)
	if err != nil {
		cleanupCreatedWorktree()
		s.sendAgentError(msg.RequestID, runID, msg.AgentID, agentCLIErrorCode(err), err.Error())
		return
	}
	createdAllowedRoots = policy.AllowedRoots
	sanitizedMode, sanitizedPolicy, modeErr := s.sanitizeAgentModeAndPolicy(msg.Mode, msg.ApprovalPolicy, &resolvedAgent)
	if modeErr != nil {
		cleanupCreatedWorktree()
		s.sendAgentError(msg.RequestID, runID, resolvedAgent.ID, agentCLIErrorCode(modeErr), modeErr.Error())
		return
	}
	msg.Mode = sanitizedMode
	msg.ApprovalPolicy = sanitizedPolicy
	isOwner := s.isOwnerSession()
	nonOwner := !isOwner
	// Stop any external transcript watcher ONLY for the conversation DeskPeer is
	// taking over, leaving external watchers on other conversations untouched.
	s.stopAgentHistoryWatchForConversation(msg.ConversationID)
	origCwd := realCwd
	if createdOrigCwd == "" {
		createdOrigCwd = origCwd
	}
	stagedAttachments, err := s.resolveStagedAttachments(msg.AttachmentIDs, origCwd)
	if err != nil {
		cleanupCreatedWorktree()
		s.sendAgentError(msg.RequestID, runID, resolvedAgent.ID, "attachment_not_found", err.Error())
		return
	}
	if msg.UseWorktree && s.canManageAgentRoots() && createdWorktreePath == "" {
		wtCtx, wtCancel := context.WithTimeout(s.sessionContext(), 20*time.Second)
		wtInfo, wtRunCwd, wtErr := agentcli.CreateTaskWorktreeInRoots(wtCtx, origCwd, resolvedAgent.ID, policy.AllowedRoots)
		wtCancel()
		if wtErr != nil {
			code := agentCLIErrorCode(wtErr)
			if code == string(protocol.ErrorCodeAgentCLI) {
				code = "worktree_error"
			}
			s.sendAgentError(msg.RequestID, runID, resolvedAgent.ID, code, wtErr.Error())
			return
		}
		createdWorktreePath = wtInfo.Path
		if len(stagedAttachments) > 0 {
			mirrored, mErr := s.mirrorAttachmentsIntoWorktree(stagedAttachments, wtRunCwd)
			if mErr != nil {
				cleanupCreatedWorktree()
				s.sendAgentError(msg.RequestID, runID, resolvedAgent.ID, "attachment_not_found", mErr.Error())
				return
			}
			stagedAttachments = mirrored
		}
		realCwd = wtRunCwd
		s.sendAgentMsg(protocol.AgentMessage{
			Type:         protocol.AgentMsgEvent,
			RunID:        runID,
			AgentID:      resolvedAgent.ID,
			Cwd:          realCwd,
			WorktreePath: wtInfo.Path,
			Branch:       wtInfo.Branch,
			Event: &protocol.AgentStreamEvent{
				Kind:   protocol.AgentEventStatus,
				Status: "Isolated Git worktree ready: " + wtInfo.Branch,
			},
		})
	}
	runCtx, cleanupRun, ok := s.beginAgentPendingRun(runID, runGen)
	if !ok {
		cleanupCreatedWorktree()
		if releaseInFlight != nil {
			releaseInFlight()
		}
		if !s.isAgentClosed() {
			s.sendAgentCancelledTurnDone(runID, resolvedAgent.ID, msg.ConversationID)
		}
		return
	}
	defer cleanupRun()

	mgr := s.agent.ensureAgentTaskManager()
	taskID := strings.TrimSpace(msg.TaskID)
	if taskID == "" {
		taskID = runID
	}
	s.updateActiveRunMeta(runID, taskID, resolvedAgent.ID, msg.ConversationID)
	s.awaitCancelledRunsForSteer(runID, taskID, resolvedAgent.ID, msg.ConversationID)
	if s.isAgentRunCancelled(runID, runGen) {
		cleanupCreatedWorktree()
		if releaseInFlight != nil {
			releaseInFlight()
		}
		if !s.isAgentClosed() {
			s.sendAgentCancelledTurnDone(runID, resolvedAgent.ID, msg.ConversationID)
		}
		return
	}
	taskTitle := agentcli.SanitizeConversationTitle(msg.Prompt, msg.ConversationID)
	if taskTitle == "" && len(stagedAttachments) > 0 {
		taskTitle = agentcli.SanitizeConversationTitle("📎 "+stagedAttachments[0].Name, msg.ConversationID)
	}
	task, taskCtx, taskErr := mgr.CreateTask(
		s.agent.backgroundContext(),
		taskID,
		runID,
		resolvedAgent.ID,
		resolvedAgent.Name,
		realCwd,
		msg.ConversationID,
		taskTitle,
		msg.Mode,
		msg.ApprovalPolicy,
		s.id,
		nonOwner,
	)
	if taskErr != nil {
		cleanupCreatedWorktree()
		errCode := "task_limit"
		if errors.Is(taskErr, errAgentConversationBusy) || errors.Is(taskErr, errAgentTaskIDBusy) {
			errCode = "run_already_active"
		}
		s.sendAgentError(msg.RequestID, runID, resolvedAgent.ID, errCode, taskErr.Error())
		return
	}
	task.SetPromptContext(msg.Prompt, stagedAttachments)
	// Tie explicit cancel/policy revocation on runCtx to taskCtx, while letting
	// normal WebRTC DataChannel disconnect (s.sessionContext()) detach without
	// killing trusted host owner background tasks.
	go func() {
		select {
		case <-taskCtx.Done():
			return
		case <-runCtx.Done():
			if nonOwner || s.isAgentExplicitlyCancelled(runID, runGen) {
				if t, ok := mgr.Get(taskID); ok {
					t.mu.Lock()
					c := t.cancel
					t.mu.Unlock()
					if c != nil {
						c()
					}
				}
			}
		}
	}()
	_, _, _ = task.AttachSubscriber(s.id, 0, true, s.makeTaskSender())

	if aprReq, need := agentcli.EvaluateRunApproval(msg.ApprovalPolicy, msg.Mode, msg.Prompt); need {
		var emittedReq protocol.AgentApprovalRequest
		dec, aErr := task.broker.Request(taskCtx, *aprReq, func(req protocol.AgentApprovalRequest) {
			emittedReq = req
			task.UpdateStatus(mgr, protocol.AgentTaskStatusAwaitingApproval, "", &req)
			task.EmitEvent(mgr, protocol.AgentStreamEvent{
				Kind:     protocol.AgentEventApprovalRequest,
				Approval: &req,
			})
		})
		if aErr != nil {
			cleanupCreatedWorktree()
			resolved := emittedReq
			if resolved.ID == "" {
				resolved = *aprReq
			}
			resolved.Decision = dec
			task.EmitEvent(mgr, protocol.AgentStreamEvent{
				Kind:     protocol.AgentEventApprovalResolved,
				Approval: &resolved,
			})
			status := protocol.AgentTaskStatusError
			if errors.Is(aErr, context.Canceled) {
				status = protocol.AgentTaskStatusCancelled
			}
			task.UpdateStatus(mgr, status, aErr.Error(), nil)
			if releaseInFlight != nil {
				releaseInFlight()
			}
			s.sendAgentError(msg.RequestID, runID, resolvedAgent.ID, "forbidden", aErr.Error())
			return
		}
		task.UpdateStatus(mgr, protocol.AgentTaskStatusRunning, "", nil)
	}

	task.EmitEvent(mgr, protocol.AgentStreamEvent{
		Kind:   protocol.AgentEventStatus,
		Status: "Preparing workspace checkpoint…",
	})

	cpID := "cp-" + runID
	cpCtx, cpCancel := context.WithTimeout(taskCtx, 8*time.Second)
	var cpObj *agentcli.GitCheckpoint
	if cp, cpErr := agentcli.CreateGitCheckpoint(cpCtx, realCwd, cpID); cpErr == nil && cp != nil {
		cp.OwnerSessionID = s.id
		cp.ExternalGuest = nonOwner
		mgr.checkpoints.Put(cp)
		cpObj = cp
	} else {
		cpID = ""
	}
	cpCancel()

	s.addHostAudit("agent", fmt.Sprintf("正在远程使用 AI Agent（%s）", resolvedAgent.ID))
	s.publishHostPresence()

	historyPath := s.agent.effectiveAgentHistoryPath()
	recordedConv := ""
	recordConv := func(convID string) {
		convID = strings.TrimSpace(convID)
		if convID == "" || convID == recordedConv {
			return
		}
		recordedConv = convID
		if nonOwner {
			s.recordGuestConvID(convID)
			return
		}
		historyTitle := agentcli.SanitizeConversationTitle(msg.Prompt, convID)
		if historyTitle == "" && len(stagedAttachments) > 0 {
			historyTitle = agentcli.SanitizeConversationTitle("📎 "+stagedAttachments[0].Name, convID)
		}
		_, _ = agentcli.RecordHistory(historyPath, protocol.AgentHistoryItem{
			AgentID:        resolvedAgent.ID,
			Cwd:            realCwd,
			ConversationID: convID,
			Title:          historyTitle,
			UpdatedAt:      time.Now().UTC().Unix(),
		})
	}

	var runRevoked atomic.Bool
	var turnDoneMu sync.Mutex
	var pendingTurnDone *protocol.AgentStreamEvent

	stopPolicyWatch := make(chan struct{})
	policyWatchDone := make(chan struct{})
	go func() {
		defer close(policyWatchDone)
		interval := agentPolicyWatchInterval
		if interval <= 0 {
			interval = 2 * time.Second
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stopPolicyWatch:
				return
			case <-taskCtx.Done():
				return
			case <-s.agent.backgroundContext().Done():
				return
			case <-ticker.C:
				if !s.checkAgentRunPolicyCtx(taskCtx, msg.RequestID, runID, resolvedAgent.ID, realCwd, &runRevoked, false) {
					return
				}
			}
		}
	}()

	if adapter, aErr := agentcli.AdapterFor(resolvedAgent); aErr == nil && adapter.SupportsStream() {
		if (strings.TrimSpace(msg.Model) != "" || strings.TrimSpace(msg.ReasoningEffort) != "") && s.agent.agentDetectFn == nil {
			agentcli.EnsureAgentModels(runCtx, &resolvedAgent, s.agent.agentNativeHome)
		}
		if _, _, bErr := adapter.BuildStreamCmd(resolvedAgent, agentcli.CommandRequest{
			Cwd:             realCwd,
			Prompt:          msg.Prompt,
			ConversationID:  msg.ConversationID,
			Mode:            msg.Mode,
			Model:           msg.Model,
			ReasoningEffort: msg.ReasoningEffort,
			Attachments:     stagedAttachments,
		}); bErr == nil {
			s.agentMu.Lock()
			s.agentPtySeq++
			s.agentPtyCutoffEpoch = s.agentPtySeq
			s.agentPtyOps = nil
			oldManaged := s.agentPtyManaged
			s.agentPtyManaged = nil
			oldWriter := s.agentPtyWriter
			s.agentPtyWriter = nil
			s.agentPtyActiveEpoch = 0
			s.agentPtyReqID = ""
			s.agentPtyAgentID = ""
			s.agentPtyCwd = ""
			s.agentPtyConvID = ""
			ptyRunner := s.agentRunner
			s.agentMu.Unlock()
			if oldManaged != nil {
				oldManaged.detachAndClose()
			} else if oldWriter != nil {
				oldWriter.close()
			}
			if ptyRunner != nil {
				_ = ptyRunner.ClosePTY()
			}
		}
	}

	effectiveMode := strings.TrimSpace(msg.Mode)
	if effectiveMode == "" {
		effectiveMode = strings.TrimSpace(resolvedAgent.DefaultMode)
	}
	var sessionInitSynced atomic.Bool
	taskRunner, releaseTaskRunner, _ := s.acquireWarmStreamRunnerForRun(runID)
	evictWarm := true
	defer func() {
		releaseTaskRunner(evictWarm)
	}()
	if isOwner && s.agent != nil {
		s.agent.purgeParkedPTYsForRun(resolvedAgent.ID, realCwd, origCwd, msg.ConversationID)
	}
	agentDisplayName := strings.TrimSpace(resolvedAgent.Name)
	if agentDisplayName == "" {
		agentDisplayName = resolvedAgent.ID
	}
	task.EmitEvent(mgr, protocol.AgentStreamEvent{
		Kind:   protocol.AgentEventStatus,
		Status: "Starting " + agentDisplayName + "…",
	})
	res, err := taskRunner.RunStream(taskCtx, agentcli.StreamRunRequest{
		RunID:           runID,
		Agent:           resolvedAgent,
		Cwd:             realCwd,
		AllowedRoots:    policy.AllowedRoots,
		HomeDir:         s.agent.agentNativeHome,
		Prompt:          msg.Prompt,
		ConversationID:  msg.ConversationID,
		Mode:            msg.Mode,
		Model:           msg.Model,
		ReasoningEffort: msg.ReasoningEffort,
		Attachments:     stagedAttachments,
		OnPTYClosed: func() {
			s.agentMu.Lock()
			s.agentPtySeq++
			s.agentPtyCutoffEpoch = s.agentPtySeq
			s.agentPtyOps = nil
			oldManaged := s.agentPtyManaged
			s.agentPtyManaged = nil
			oldWriter := s.agentPtyWriter
			s.agentPtyWriter = nil
			s.agentPtyActiveEpoch = 0
			s.agentPtyReqID = ""
			s.agentPtyAgentID = ""
			s.agentPtyCwd = ""
			s.agentPtyConvID = ""
			ptyRunner := s.agentRunner
			s.agentMu.Unlock()
			if oldManaged != nil {
				oldManaged.detachAndClose()
			} else if oldWriter != nil {
				oldWriter.close()
			}
			if ptyRunner != nil {
				_ = ptyRunner.ClosePTY()
			}
		},
		OnApproval: func(aCtx context.Context, aprReq protocol.AgentApprovalRequest) (string, string, error) {
			if agentcli.ShouldAutoApproveInteractiveRequest(effectiveMode, msg.ApprovalPolicy, aprReq) {
				dec, optID := agentcli.SelectAutoApproveOption(aprReq)
				return dec, optID, nil
			}
			return task.RequestInteractiveApproval(aCtx, mgr, aprReq)
		},
		OnQuestion: func(qCtx context.Context, qReq protocol.AgentQuestionRequest) ([]protocol.AgentQuestionAnswerItem, bool, error) {
			return task.RequestInteractiveQuestion(qCtx, mgr, qReq)
		},
		OnEvent: func(ev protocol.AgentStreamEvent) {
			if ev.Kind == protocol.AgentEventTurnDone {
				evCopy := ev
				turnDoneMu.Lock()
				pendingTurnDone = &evCopy
				turnDoneMu.Unlock()
				return
			}
			if runRevoked.Load() {
				return
			}
			if !s.checkAgentRunPolicyCtx(taskCtx, msg.RequestID, runID, resolvedAgent.ID, realCwd, &runRevoked, true) {
				return
			}
			if ev.Kind == protocol.AgentEventSessionInit && strings.TrimSpace(ev.ConversationID) != "" {
				if nonOwner {
					s.recordGuestConvID(ev.ConversationID)
				}
				s.updateActiveRunMeta(runID, taskID, resolvedAgent.ID, ev.ConversationID)
				s.stopAgentHistoryWatchForConversation(ev.ConversationID)
				sum, changed, notified := task.SetConversationID(mgr, ev.ConversationID)
				if changed || sessionInitSynced.CompareAndSwap(false, true) {
					sessionInitSynced.Store(true)
					s.broadcastOwnerTaskUpdate(task, sum, notified)
				}
			}
			task.EmitEvent(mgr, ev)
		},
	})
	close(stopPolicyWatch)
	<-policyWatchDone
	evictWarm = err != nil || res.Cancelled || runRevoked.Load()

	if err != nil {
		status := protocol.AgentTaskStatusError
		explicitCancel := errors.Is(err, context.Canceled) && s.isAgentExplicitlyCancelled(runID, runGen)
		if runRevoked.Load() || explicitCancel {
			status = protocol.AgentTaskStatusCancelled
		}
		task.SetTurnMetrics(msg.ConversationID, cpID, 0)
		task.UpdateStatus(mgr, status, err.Error(), nil)
		if releaseInFlight != nil {
			releaseInFlight()
		}
		if runRevoked.Load() || explicitCancel {
			task.EmitEvent(mgr, protocol.AgentStreamEvent{
				Kind:         protocol.AgentEventTurnDone,
				Status:       "cancelled",
				CheckpointID: cpID,
			})
			s.resumeOwnerHistoryWatchAfterRun(isOwner, runID, resolvedAgent, policy, realCwd, strings.TrimSpace(msg.ConversationID))
			return
		}
		s.sendAgentError(msg.RequestID, runID, resolvedAgent.ID, agentCLIErrorCode(err), err.Error())
		return
	}

	if res.ConversationID != "" && (res.ConfirmedConversationID || (!res.Cancelled && res.ExitCode == 0)) {
		recordConv(res.ConversationID)
	}

	diffCtx, diffCancel := context.WithTimeout(context.Background(), 6*time.Second)
	diff, _ := agentcli.GitDiffInRoots(diffCtx, realCwd, "", policy.AllowedRoots)
	diffCancel()

	turnDoneMu.Lock()
	finalTurnDone := pendingTurnDone
	turnDoneMu.Unlock()

	finalConvID := strings.TrimSpace(res.ConversationID)
	if finalConvID == "" && finalTurnDone != nil {
		finalConvID = strings.TrimSpace(finalTurnDone.ConversationID)
	}
	if finalConvID == "" {
		finalConvID = strings.TrimSpace(msg.ConversationID)
	}

	if finalTurnDone != nil {
		if runRevoked.Load() {
			finalTurnDone.Status = "cancelled"
		}
		finalTurnDone.CheckpointID = cpID
		finalTurnDone.ChangedFiles = diff.TotalFiles
		finalTurnDone.Additions = diff.TotalAdditions
		finalTurnDone.Deletions = diff.TotalDeletions
		finalTurnDone.Artifacts = collectTurnOutputArtifacts(mgr, realCwd, cpObj, diff, s.id, nonOwner)

		termStatus := protocol.AgentTaskStatusDone
		termErr := ""
		if finalTurnDone.Status == "cancelled" || res.Cancelled {
			termStatus = protocol.AgentTaskStatusCancelled
		} else if res.ExitCode != 0 {
			termStatus = protocol.AgentTaskStatusError
			termErr = finalTurnDone.Error
		}
		task.SetTurnMetrics(finalConvID, cpID, diff.TotalFiles)
		task.UpdateStatus(mgr, termStatus, termErr, nil)
		if releaseInFlight != nil {
			releaseInFlight()
		}
		task.EmitEvent(mgr, *finalTurnDone)
	} else if runRevoked.Load() {
		task.SetTurnMetrics(finalConvID, cpID, 0)
		task.UpdateStatus(mgr, protocol.AgentTaskStatusCancelled, "", nil)
		if releaseInFlight != nil {
			releaseInFlight()
		}
		task.EmitEvent(mgr, protocol.AgentStreamEvent{
			Kind:           protocol.AgentEventTurnDone,
			ConversationID: res.ConversationID,
			Status:         "cancelled",
			CheckpointID:   cpID,
		})
	} else {
		synth := protocol.AgentStreamEvent{
			Kind:           protocol.AgentEventTurnDone,
			ConversationID: res.ConversationID,
			DurationMs:     res.DurationMs,
			ExitCode:       res.ExitCode,
			CheckpointID:   cpID,
			ChangedFiles:   diff.TotalFiles,
			Additions:      diff.TotalAdditions,
			Deletions:      diff.TotalDeletions,
			Artifacts:      collectTurnOutputArtifacts(mgr, realCwd, cpObj, diff, s.id, nonOwner),
		}
		termStatus := protocol.AgentTaskStatusDone
		if res.Cancelled {
			synth.Status = "cancelled"
			termStatus = protocol.AgentTaskStatusCancelled
		} else if res.ExitCode != 0 {
			termStatus = protocol.AgentTaskStatusError
		}
		task.SetTurnMetrics(finalConvID, cpID, diff.TotalFiles)
		task.UpdateStatus(mgr, termStatus, "", nil)
		if releaseInFlight != nil {
			releaseInFlight()
		}
		task.EmitEvent(mgr, synth)
	}

	s.resumeOwnerHistoryWatchAfterRun(isOwner, runID, resolvedAgent, policy, realCwd, finalConvID)
}

func (s *liveSession) resumeOwnerHistoryWatchAfterRun(
	isOwner bool,
	runID string,
	resolvedAgent agentcli.DetectedAgent,
	policy agentcli.Policy,
	realCwd string,
	convID string,
) {
	convID = strings.TrimSpace(convID)
	if !isOwner || convID == "" || s == nil || s.agent == nil || s.isAgentClosed() {
		return
	}
	if s.isConversationActivelyManaged(resolvedAgent.ID, convID) || !s.shouldResumeHistoryWatchForRun(runID, convID) {
		return
	}
	s.agentMu.Lock()
	if s.agentClosed || s.agentHistoryWatch != nil {
		s.agentMu.Unlock()
		return
	}
	s.agentHistoryWatchSeq++
	watchSeq := s.agentHistoryWatchSeq
	s.agentMu.Unlock()

	agentKind := strings.TrimSpace(resolvedAgent.Kind)
	if agentKind == "" {
		agentKind = resolvedAgent.ID
	}
	fp := s.agent.fingerprintAgentConversationTranscript(policy, agentKind, realCwd, convID)
	initial, err := s.agent.loadAgentConversationTranscript(policy, agentKind, realCwd, convID, agentcli.DefaultHistoryTranscriptMaxMessages)
	if err != nil {
		initial = agentcli.TranscriptResult{}
	}
	if !s.canEmitHistoryWatchSnapshot(watchSeq, resolvedAgent.ID, convID) {
		return
	}
	s.startAgentHistoryWatch(watchSeq, resolvedAgent.ID, agentKind, realCwd, convID, agentcli.DefaultHistoryTranscriptMaxMessages, initial, fp)
}

func (s *liveSession) sessionContext() context.Context {
	if s != nil && s.ctx != nil {
		return s.ctx
	}
	return context.Background()
}

func agentCLIErrorCode(err error) string {
	switch {
	case errors.Is(err, errAgentFullAccessForbidden):
		return "forbidden"
	case errors.Is(err, errAgentCLIDisabled), errors.Is(err, errAgentCLIGuestDisabled):
		return "disabled"
	case errors.Is(err, errAgentConversationNotAllowed):
		return "conversation_not_allowed"
	case errors.Is(err, errAgentPTYBackpressure):
		return "pty_input_backpressure"
	case errors.Is(err, agentcli.ErrNoAllowedRoots):
		return "no_allowed_roots"
	case errors.Is(err, agentcli.ErrWorkspaceNotAllowed), errors.Is(err, agentcli.ErrWorkspaceInvalid):
		return "workspace_not_allowed"
	case errors.Is(err, agentcli.ErrAgentNotAllowed):
		return "agent_not_allowed"
	case errors.Is(err, agentcli.ErrStreamNotSupported):
		return "stream_not_supported"
	case errors.Is(err, agentcli.ErrPTYNotSupported):
		return "pty_not_supported"
	case errors.Is(err, agentcli.ErrRunAlreadyActive), errors.Is(err, errAgentConversationBusy), errors.Is(err, errAgentTaskIDBusy):
		return "run_already_active"
	case errors.Is(err, agentcli.ErrPTYNotActive):
		return "pty_not_active"
	case errors.Is(err, agentcli.ErrNoActiveConsoleUser), errors.Is(err, winlock.ErrConsoleUserMismatch):
		return "no_active_console_user"
	case errors.Is(err, winlock.ErrReparsePointPath):
		return "policy_error"
	default:
		return string(protocol.ErrorCodeAgentCLI)
	}
}

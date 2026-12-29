package agentapp

import (
	"context"
	"errors"
	"os"
	"runtime"
	"time"

	"syngnat.top/deskpeer/internal/audio"
	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/privacycurtain"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/screenlock"
	"syngnat.top/deskpeer/internal/winlock"
)

func (a *agent) effectiveHostPolicyPath() string {
	if a == nil {
		return ""
	}
	if !winlock.IsRunningAsSystem() {
		return a.hostPolicyPath
	}
	home, _ := winlock.ActiveConsoleUserHomeDir()
	return hostsession.ResolvePolicyPathForAgent(a.hostPolicyPath, home, true)
}

func (a *agent) watchHostCommands(ctx context.Context) {
	if a.hostCommandPath == "" {
		return
	}
	queueDir := hostsession.CommandQueueDir(a.hostCommandPath)
	dispatch := func(command hostsession.Command) {
		if command.SessionID == "" {
			if command.Action == hostsession.ActionSetPrivacyCurtain && command.Enabled != nil && !*command.Enabled {
				a.disablePrivacyCurtain()
			}
			return
		}
		switch command.Action {
		case hostsession.ActionDisconnect:
			a.disconnectFromHost(command.SessionID)
		case hostsession.ActionSendFile:
			a.sendFileFromHost(command.SessionID, command.Path)
		case hostsession.ActionPauseInput:
			a.setHostInputPaused(command.SessionID, true)
		case hostsession.ActionResumeInput:
			a.setHostInputPaused(command.SessionID, false)
		case hostsession.ActionUpdatePermissions:
			if command.Permissions != nil {
				a.updateHostPermissions(command.SessionID, *command.Permissions)
			}
		case hostsession.ActionSetPrivacyCurtain:
			enabled := command.Enabled != nil && *command.Enabled
			a.setHostPrivacyCurtain(command.SessionID, enabled)
		case hostsession.ActionSetLocalPriority:
			enabled := command.Enabled != nil && *command.Enabled
			a.setHostLocalPriority(command.SessionID, enabled)
		}
	}
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if queued, err := hostsession.LoadQueuedCommands(queueDir); err == nil {
			for _, item := range queued {
				_ = hostsession.RemoveQueuedCommand(item.Path)
				dispatch(item.Command)
			}
		}
		command, err := hostsession.LoadCommand(a.hostCommandPath)
		if err != nil {
			continue
		}
		_ = hostsession.ClearCommand(a.hostCommandPath)
		dispatch(command)
	}
}

func (a *agent) resolvedHostPolicyPath() string {
	return a.effectiveHostPolicyPath()
}

func (a *agent) sendFileFromHost(sessionID, path string) {
	current := a.sessionByID(sessionID)
	if current == nil || current.agentOnly || current.shellOnly || current.portForwardOnly {
		return
	}
	go current.sendFileToController(path)
}

func (a *agent) disconnectFromHost(sessionID string) {
	current := a.sessionByID(sessionID)
	if current == nil {
		return
	}
	a.log.Info("local user disconnected remote session", "session_id", sessionID)
	a.sendSessionEnd(current, "local user disconnected")
	a.endSession(sessionID)
}

func (a *agent) sendSessionEnd(s *liveSession, reason string) {
	ws := a.signalConn()
	if ws == nil || s == nil {
		return
	}
	env, err := protocol.NewEnvelope(protocol.TypeSessionEnd, s.id, a.localDeviceID(), s.controllerID, protocol.SessionEndPayload{Reason: reason})
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := ws.Send(ctx, env); err != nil {
		a.log.Debug("send session end", "session_id", s.id, "err", err)
	}
}

// shouldDeferPrivacyCurtainForAutoUnlock defers enabling Windows privacy
// blackout while an eligible auto-unlock is about to transition the host across
// LockApp (Default) -> Winlogon -> unlocked Default desktop. Applying either a
// WDA_EXCLUDEFROMCAPTURE topmost window + Magnification cursor hide or a VDD
// display topology switch mid-unlock can leave DWM/input state wedged once the
// unlocked desktop returns.
func shouldDeferPrivacyCurtainForAutoUnlock(policy hostsession.Policy, trusted bool, controllerID string, sessionLocked, _ bool) bool {
	if !policy.PrivacyCurtain || !sessionLocked {
		return false
	}
	return shouldAttemptAutoUnlock(policy, trusted, controllerID)
}

func shouldDeferAutoPrivacyCurtainOnConnect(policy hostsession.Policy, sessionLocked bool) bool {
	return policy.PrivacyCurtain && sessionLocked
}

func shouldApplyDeferredPrivacyCurtain(deferCurtain, policyCurtain, alreadyActive bool) bool {
	return deferCurtain && policyCurtain && !alreadyActive
}

func (s *liveSession) pushHostLockStateHint(locked bool) {
	if s == nil || s.agent == nil {
		return
	}
	if obs, ok := s.agent.injector.(input.LockStateObserver); ok {
		obs.SetHostScreenLocked(locked)
	}
}

func (s *liveSession) applyDeferredPrivacyCurtainAfterUnlock(policyCurtain bool, settle time.Duration) {
	if !policyCurtain || s == nil || s.agent == nil || !s.deferredAutoCurtain.Swap(false) {
		return
	}
	if settle > 0 {
		timer := time.NewTimer(settle)
		select {
		case <-s.done:
			timer.Stop()
			return
		case <-timer.C:
		}
	}
	if s.agent.isLiveSessionActive(s) && !s.privacyCurtain.Load() {
		s.agent.applyPrivacyCurtain(s, true, true)
	}
}

func (s *liveSession) startHostPresence() {
	s.hostPresenceOnce.Do(func() {
		s.hostStartedAt.Store(time.Now().UTC().Unix())
		if s.headless || s.agentOnly || s.shellOnly || s.filesOnly || s.portForwardOnly {
			s.publishHostPresence()
			go s.runHostPresenceLoop()
			return
		}
		if s.ctx != nil {
			go capture.WakeDisplay()
			go capture.HoldDisplayAwake(s.ctx)
		}
		if policyPath := s.agent.effectiveHostPolicyPath(); policyPath != "" {
			if policy, err := hostsession.LoadPolicy(policyPath); err == nil {
				sessionLocked := sessionLockedCheckFn()
				s.pushHostLockStateHint(sessionLocked)
				deferCurtain := shouldDeferAutoPrivacyCurtainOnConnect(policy, sessionLocked)
				if deferCurtain {
					s.deferredAutoCurtain.Store(true)
				}
				if policy.AutoUnlock {
					go s.maybeAutoUnlockLockedScreen(policy, deferCurtain)
				}
				if policy.PrivacyCurtain && !deferCurtain {
					select {
					case <-s.done:
						return
					default:
					}
					capture.EnsureMonitors(s.ctx, capture.New(), 2*time.Second)
					s.agent.applyPrivacyCurtain(s, true, true)
					go s.runHostPresenceLoop()
					return
				}
			} else if !errors.Is(err, os.ErrNotExist) && s.agent != nil && s.agent.log != nil {
				s.agent.log.Warn("load host policy failed", "session_id", s.id, "policy_path", policyPath, "err", err)
			}
		}
		s.publishHostPresence()
		go s.runHostPresenceLoop()
	})
}

func (s *liveSession) runHostPresenceLoop() {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-ticker.C:
			s.publishHostPresence()
		}
	}
}

func (a *agent) setHostInputPaused(sessionID string, paused bool) {
	current := a.sessionByID(sessionID)
	if current == nil || current.agentOnly || current.shellOnly || current.filesOnly || current.portForwardOnly {
		return
	}
	current.paused.Store(paused)
	if paused {
		current.releaseGamepads()
		current.addHostAudit("shield", "已暂停远端键鼠控制")
	} else {
		current.addHostAudit("shield", "已恢复远端键鼠控制")
	}
	current.publishHostPresence()
}

func (a *agent) setHostPrivacyCurtain(sessionID string, enabled bool) {
	current := a.sessionByID(sessionID)
	if current == nil || current.headless || current.agentOnly || current.shellOnly || current.filesOnly || current.portForwardOnly {
		return
	}
	current.deferredAutoCurtain.Store(false)
	a.applyPrivacyCurtain(current, enabled, false)
}

func (a *agent) applyPrivacyCurtain(s *liveSession, enabled, auto bool) {
	if a == nil || s == nil || s.headless || s.agentOnly || s.shellOnly || s.filesOnly || s.portForwardOnly {
		return
	}
	a.curtainInFlight.Add(1)
	defer a.curtainInFlight.Done()

	a.curtainOpMu.Lock()
	if enabled {
		if !a.isLiveSessionActive(s) {
			a.curtainOpMu.Unlock()
			a.disablePrivacyCurtain()
			s.privacyCurtain.Store(false)
			return
		}
		usesVDD := privacycurtain.UsesVirtualDisplay()
		if backend := s.currentCaptureBackend(); !captureBackendSupportsPrivacyCurtainWithMode(runtime.GOOS, backend, usesVDD) {
			s.privacyCurtain.Store(false)
			a.curtainOpMu.Unlock()
			if auto {
				if a.log != nil {
					a.log.Info("skipping automatic privacy curtain on incompatible capture backend", "session_id", s.id, "capture", backend)
				}
				s.publishHostPresence()
				return
			}
			if a.log != nil {
				a.log.Warn("refusing privacy curtain on incompatible capture backend", "session_id", s.id, "capture", backend)
			}
			s.addHostAudit("curtain", "当前视频采集模式（"+backend+"）不支持本机隐私黑屏，已避免远端画面变黑")
			s.sendControlError(protocol.ErrorCodePrivacyCurtainUnsupported, "本机当前采集后端不支持隐私黑屏（需要 DXGI 采集），已自动关闭以保持远端画面正常。")
			s.publishHostPresence()
			return
		}
		if a.isHeadlessVDDActive() && usesVDD {
			s.privacyCurtain.Store(true)
			a.curtainOpMu.Unlock()
			s.addHostAudit("curtain", "当前已处于虚拟显示器模式（物理屏已断开），隐私黑屏生效")
			s.publishHostPresence()
			return
		}
		a.curtainMu.Lock()
		ctrl := a.curtain
		a.curtainMu.Unlock()
		if ctrl == nil {
			s.privacyCurtain.Store(false)
			a.curtainOpMu.Unlock()
			s.addHostAudit("curtain", "本机隐私黑屏控制器未初始化")
			s.publishHostPresence()
			return
		}
		s.curtainGuard.resetForEnable()
		if err := ctrl.Enable(func() { a.handleLocalPrivacyCurtainEscape(s.id) }); err != nil {
			s.privacyCurtain.Store(false)
			a.curtainOpMu.Unlock()
			if errors.Is(err, privacycurtain.ErrCanceled) || !a.isLiveSessionActive(s) {
				return
			}
			if auto && errors.Is(err, privacycurtain.ErrUnsupported) {
				if a.log != nil {
					a.log.Info("skipping automatic privacy curtain on unsupported host", "session_id", s.id, "err", err)
				}
				s.publishHostPresence()
				return
			}
			if a.log != nil {
				a.log.Warn("enable privacy curtain failed", "session_id", s.id, "err", err)
			}
			s.addHostAudit("curtain", "本机隐私黑屏开启失败："+err.Error())
			s.sendControlError(protocol.ErrorCodePrivacyCurtainUnsupported, "被控端隐私黑屏开启失败（Win10 2004 以下需安装 DeskPeer 虚拟显示器驱动与系统服务）："+err.Error())
			s.publishHostPresence()
			return
		}
		if !a.isLiveSessionActive(s) {
			a.curtainOpMu.Unlock()
			a.disablePrivacyCurtain()
			s.privacyCurtain.Store(false)
			return
		}
		changedTopology := curtainChangesDisplayTopology(ctrl)
		if changedTopology {
			// Allow brief CCD + DXGI Desktop Duplication teardown/reinit window
			// before arming the black-frame safety tripwire.
			s.curtainGuard.resetForEnableWithGrace(time.Now(), 3*time.Second)
		}
		s.curtainGuard.topologyChanged.Store(changedTopology)
		s.privacyCurtain.Store(true)
		a.curtainOpMu.Unlock()
		if changedTopology {
			go s.refreshAfterDisplayTopologyChange()
		}
		if auto {
			s.addHostAudit("curtain", "已自动开启本机防窥隐私黑屏")
		} else {
			s.addHostAudit("curtain", "已开启本机防窥隐私黑屏")
		}
		s.publishHostPresence()
		return
	}
	a.curtainOpMu.Unlock()
	a.disablePrivacyCurtain()
	s.privacyCurtain.Store(false)
	if s.curtainGuard.topologyChanged.Swap(false) {
		go s.refreshAfterDisplayTopologyChange()
	}
	s.addHostAudit("curtain", "已关闭本机防窥隐私黑屏")
	s.publishHostPresence()
}

func curtainChangesDisplayTopology(ctrl privacycurtain.Controller) bool {
	if ctrl == nil {
		return false
	}
	tc, ok := ctrl.(privacycurtain.TopologyChanger)
	return ok && tc.ChangesDisplayTopology()
}

func (s *liveSession) refreshAfterDisplayTopologyChange() {
	if s == nil {
		return
	}
	timer := time.NewTimer(250 * time.Millisecond)
	defer timer.Stop()
	if s.done != nil {
		select {
		case <-s.done:
			return
		case <-timer.C:
		}
	} else {
		<-timer.C
	}
	s.resetNativeCaptureFallbackState()
	s.releaseCachedVideoCapture()
	s.reexpandVideoOnNextMonitor.Store(true)
	s.refreshMonitorList()
	s.sendMonitors()
	s.requestVideoReconfigure()
}

func (a *agent) abortPrivacyCurtain(s *liveSession, reason, auditMsg, controllerMsg string) {
	if a == nil || s == nil {
		return
	}
	if !s.privacyCurtain.Swap(false) {
		return
	}
	a.disablePrivacyCurtain()
	if s.curtainGuard.topologyChanged.Swap(false) {
		go s.refreshAfterDisplayTopologyChange()
	}
	if a.log != nil {
		a.log.Warn("auto-disabled privacy curtain to protect remote video", "session_id", s.id, "reason", reason)
	}
	if auditMsg != "" {
		s.addHostAudit("curtain", auditMsg)
	}
	if controllerMsg != "" {
		s.sendControlError(protocol.ErrorCodePrivacyCurtainUnsupported, controllerMsg)
	}
	s.publishHostPresence()
}

func (s *liveSession) currentCaptureBackend() string {
	if s == nil {
		return ""
	}
	if v, ok := s.activeCaptureBackend.Load().(string); ok {
		return v
	}
	return ""
}

func (s *liveSession) setActiveCaptureBackend(backend string) {
	if s == nil {
		return
	}
	s.activeCaptureBackend.Store(backend)
	if !captureBackendSupportsPrivacyCurtainWithMode(runtime.GOOS, backend, s.curtainGuard.topologyChanged.Load()) && s.privacyCurtain.Load() && s.agent != nil {
		s.agent.abortPrivacyCurtain(
			s,
			"incompatible_capture_backend:"+backend,
			"采集已回退至 "+backend+"，已自动关闭本机隐私黑屏以防止远端黑屏",
			"被控端采集模式已回退为兼容模式（"+backend+"），已自动关闭隐私黑屏以保持远端画面正常。",
		)
	}
}

func (s *liveSession) observeCapturedBGRAFrame(bgra []byte, width, height int, maskedOut bool) {
	if s == nil {
		return
	}
	curtainActive := s.privacyCurtain.Load()
	if !s.curtainGuard.shouldSample(curtainActive) {
		return
	}
	isBlack := capture.IsBGRAFrameMostlyBlack(bgra, width, height)
	s.observeCapturedBlackState(isBlack, maskedOut)
}

func (s *liveSession) observeCapturedNV12Frame(nv12 []byte, width, height int, maskedOut bool) {
	if s == nil {
		return
	}
	curtainActive := s.privacyCurtain.Load()
	if !s.curtainGuard.shouldSample(curtainActive) {
		return
	}
	isBlack := capture.IsNV12FrameMostlyBlack(nv12, width, height)
	s.observeCapturedBlackState(isBlack, maskedOut)
}

func (s *liveSession) observeCapturedBlackState(isBlack, maskedOut bool) {
	s.observeCapturedBlackStateAt(time.Now(), isBlack, maskedOut)
}

func (s *liveSession) observeCapturedBlackStateAt(now time.Time, isBlack, maskedOut bool) {
	if s == nil {
		return
	}
	curtainActive := s.privacyCurtain.Load()
	if !s.curtainGuard.shouldSample(curtainActive) {
		return
	}
	if shouldAbort, reason := s.curtainGuard.observe(now, curtainActive, isBlack, maskedOut); shouldAbort && s.agent != nil {
		go s.agent.abortPrivacyCurtain(
			s,
			reason,
			"检测到开启隐私黑屏后远端画面持续全黑（"+reason+"），已自动关闭隐私黑屏以恢复画面",
			"检测到被控端显卡或系统未能排除隐私黑屏层导致画面发黑，已自动关闭隐私黑屏以恢复画面。",
		)
	}
}

func (a *agent) isLiveSessionActive(s *liveSession) bool {
	if a == nil || s == nil {
		return false
	}
	if s.done != nil {
		select {
		case <-s.done:
			return false
		default:
		}
	}
	return a.sessionByID(s.id) == s
}

func (a *agent) handleLocalPrivacyCurtainEscape(sessionID string) {
	if a == nil {
		return
	}
	current := a.sessionByID(sessionID)
	if current == nil || current.agentOnly || current.shellOnly || current.filesOnly || current.portForwardOnly {
		return
	}
	current.privacyCurtain.Store(false)
	if current.curtainGuard.topologyChanged.Swap(false) {
		go current.refreshAfterDisplayTopologyChange()
	}
	current.addHostAudit("curtain", "本机快捷键已临时退出隐私黑屏")
	current.publishHostPresence()
}

func (a *agent) disablePrivacyCurtain() {
	if a == nil {
		return
	}
	a.curtainMu.Lock()
	ctrl := a.curtain
	a.curtainMu.Unlock()
	if ctrl != nil {
		ctrl.Disable()
	}
}

func (a *agent) waitPrivacyCurtainIdle(timeout time.Duration) {
	if a == nil {
		return
	}
	done := make(chan struct{})
	go func() {
		a.curtainInFlight.Wait()
		close(done)
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
	}
}

func (a *agent) closePrivacyCurtain() {
	if a == nil {
		return
	}
	a.disableHeadlessVDD()
	a.disablePrivacyCurtain()
	a.waitPrivacyCurtainIdle(3 * time.Second)
	a.curtainMu.Lock()
	ctrl := a.curtain
	a.curtain = nil
	a.curtainMu.Unlock()
	if ctrl != nil {
		ctrl.Close()
	}
}

func (a *agent) setHostLocalPriority(sessionID string, enabled bool) {
	current := a.sessionByID(sessionID)
	if current == nil || current.agentOnly || current.shellOnly || current.filesOnly || current.portForwardOnly {
		return
	}
	current.localPriority.Store(enabled)
	if enabled {
		current.addHostAudit("priority", "已启用本机物理键鼠抢占优先")
	} else {
		current.addHostAudit("priority", "已取消本机物理键鼠抢占")
	}
	current.publishHostPresence()
}

func (a *agent) updateHostPermissions(sessionID string, perms protocol.Permissions) {
	current := a.sessionByID(sessionID)
	if current == nil || current.agentOnly || current.shellOnly || current.filesOnly || current.portForwardOnly {
		return
	}
	normalized := sanitizeClipboardFilesPermission(perms.Normalized())
	normalized.Screen = true
	current.permsMu.Lock()
	prev := current.permissions
	current.permissions = normalized
	current.permsMu.Unlock()
	current.clipboardEnabled.Store(normalized.Clipboard)
	current.audioSystemEnabled.Store(normalized.AudioSystem)
	current.audioMicEnabled.Store(normalized.AudioMic)

	if !normalized.Mouse && !normalized.Keyboard {
		current.releaseGamepads()
	}
	if normalized.Clipboard && !prev.Clipboard {
		current.clipboardOnce.Do(current.startClipboard)
	}
	if !normalized.Clipboard || !normalized.Files || !normalized.ClipboardFiles {
		current.cancelClipboardFiles()
	}
	if !normalized.Clipboard || !normalized.Files {
		current.cancelIncomingClipboardPaste()
	}
	if !normalized.Files {
		current.cancelFSDownload("")
		current.cancelIncomingFiles()
	}
	if !normalized.Terminal && prev.Terminal {
		current.cancelActiveTerminal()
	}
	if normalized.AudioSystem && !prev.AudioSystem {
		current.startAudio(audio.SourceSystem)
	} else if !normalized.AudioSystem && prev.AudioSystem {
		current.stopAudio(audio.SourceSystem)
	}
	if normalized.AudioMic && !prev.AudioMic {
		current.startAudio(audio.SourceMicrophone)
	} else if !normalized.AudioMic && prev.AudioMic {
		current.stopAudio(audio.SourceMicrophone)
	}

	if normalized.PortForward != prev.PortForward {
		if !normalized.PortForward {
			current.stopPortForward()
		} else {
			current.notifyPortForwardCapsChanged()
		}
	}

	current.sendPermissions()
	current.addHostAudit("permissions", "已实时更新远控通道权限")
	current.publishHostPresence()
}

func (s *liveSession) publishHostPresence() {
	if s == nil || s.agent == nil || s.agent.hostStatePath == "" {
		return
	}
	s.agent.hostStateMu.Lock()
	defer s.agent.hostStateMu.Unlock()
	s.agent.mu.Lock()
	cur := s.agent.current
	s.agent.mu.Unlock()
	if cur != nil && cur != s {
		return
	}
	if s.done != nil {
		select {
		case <-s.done:
			return
		default:
		}
	}
	transport := "p2p"
	if s.relayTransport.Load() {
		transport = "relay"
	}
	s.auditMu.Lock()
	audits := append([]hostsession.AuditEvent(nil), s.auditEvents...)
	var lastReceived *hostsession.ReceivedFile
	if s.lastReceivedFile != nil {
		copied := *s.lastReceivedFile
		lastReceived = &copied
	}
	s.auditMu.Unlock()
	sessionKind := protocol.SessionKindDesktop
	if s.agentOnly {
		sessionKind = protocol.SessionKindAgent
	} else if s.shellOnly {
		sessionKind = protocol.SessionKindShell
	} else if s.filesOnly {
		sessionKind = protocol.SessionKindFiles
	} else if s.portForwardOnly {
		sessionKind = protocol.SessionKindPortForward
	}
	state := hostsession.State{
		Active:                true,
		SessionID:             s.id,
		SessionKind:           sessionKind,
		ControllerID:          s.controllerID,
		ControllerName:        s.controllerName,
		ControllerEmail:       s.controllerEmail,
		ControllerOS:          s.controllerOS,
		ControllerFingerprint: s.controllerFingerprint,
		Transport:             transport,
		Paused:                s.paused.Load(),
		PrivacyCurtain:        s.privacyCurtain.Load(),
		LocalInputPriority:    s.localPriority.Load(),
		Permissions:           s.currentPermissions(),
		AuditEvents:           audits,
		LastReceivedFile:      lastReceived,
		StartedAt:             s.hostStartedAt.Load(),
		UpdatedAt:             time.Now().UTC().Unix(),
	}
	if err := hostsession.SaveState(s.agent.hostStatePath, state); err != nil {
		s.agent.log.Warn("save host session state", "err", err)
	}
}

func (a *agent) sessionClosed(s *liveSession) {
	if s == nil {
		return
	}
	wasStarted := s.hostStartedAt.Load() > 0
	remainingDesktop, remainingAny, nextPrimary := a.unregisterLiveSession(s)
	if !remainingDesktop && (isDesktopLiveSession(s) || !remainingAny) {
		a.disableHeadlessVDD()
		a.disablePrivacyCurtain()
	}
	if a.hostStatePath != "" {
		a.hostStateMu.Lock()
		state, err := hostsession.LoadState(a.hostStatePath)
		if err == nil && state.SessionID == s.id {
			if err := hostsession.ClearState(a.hostStatePath); err != nil {
				a.log.Debug("clear host session state", "err", err)
			}
		}
		a.hostStateMu.Unlock()
		if nextPrimary != nil {
			nextPrimary.publishHostPresence()
		}
	}
	if !remainingDesktop && wasStarted && isDesktopLiveSession(s) {
		override := s.lockOnDisconnectOverride.Load()
		if a.effectiveHostPolicyPath() != "" {
			a.waitPrivacyCurtainIdle(3 * time.Second)
			a.disablePrivacyCurtain()
		}
		a.maybeAutoLockOnDisconnect(s.id, override)
	}
}

func (a *agent) maybeAutoLockOnDisconnect(sessionID string, override int32) {
	if a == nil || override == 1 {
		return
	}
	shouldLock := override == 2
	if !shouldLock {
		policyPath := a.effectiveHostPolicyPath()
		if policyPath == "" {
			return
		}
		policy, err := hostsession.LoadPolicy(policyPath)
		if err != nil {
			if a.log != nil {
				a.log.Warn("load host policy for auto-lock failed", "session_id", sessionID, "policy_path", policyPath, "err", err)
			}
			return
		}
		shouldLock = policy.AutoLockOnDisconnect
	}
	if !shouldLock {
		return
	}
	lockFn := a.lockScreen
	if lockFn == nil {
		lockFn = screenlock.Lock
	}
	if err := lockFn(); err != nil {
		if a.log != nil {
			a.log.Warn("auto-lock on disconnect failed", "session_id", sessionID, "err", err)
		}
		return
	}
	if a.log != nil {
		a.log.Info("auto-locked workstation on disconnect", "session_id", sessionID)
	}
}

//go:build windows

package agentapp

import (
	"os"
	"time"

	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/winlock"
)

func (s *liveSession) maybeAutoUnlockLockedScreen(policy hostsession.Policy, deferCurtain bool) {
	if s == nil || s.agentOnly || s.shellOnly || s.filesOnly {
		return
	}
	s.autoUnlockOnce.Do(func() {
		select {
		case <-s.done:
			return
		default:
		}
		if !shouldAttemptAutoUnlock(policy, s.trusted, s.controllerID) {
			if s.agent != nil && s.agent.log != nil {
				s.agent.log.Info("auto-unlock skipped: controller not eligible", "session_id", s.id, "trusted", s.trusted, "controller_device_id", s.controllerID)
			}
			return
		}
		if !winlock.IsSessionLocked() {
			if s.agent != nil && s.agent.log != nil {
				desk, _ := winlock.ActiveInputDesktopName()
				s.agent.log.Info("auto-unlock skipped: Windows session is not locked", "session_id", s.id, "desktop", desk)
			}
			// Only activate privacy curtain here when startHostPresence actually
			// deferred it because the host appeared locked right before this check.
			if shouldApplyDeferredPrivacyCurtain(deferCurtain, policy.PrivacyCurtain, s.privacyCurtain.Load()) && s.agent != nil && s.agent.isLiveSessionActive(s) {
				s.agent.applyPrivacyCurtain(s, true, true)
			}
			return
		}
		if !winlock.IsRunningAsSystem() {
			if s.agent != nil && s.agent.log != nil {
				s.agent.log.Warn("auto-unlock skipped: agent is not running as DeskPeer System Service", "session_id", s.id)
			}
			s.addHostAudit("unlock", "自动解锁已跳过：需要启用 DeskPeer 系统服务权限")
			return
		}
		activeHome, _ := winlock.ActiveConsoleUserHomeDir()
		candidates := winlock.CandidateCredentialPaths(winlock.CredentialPath(), os.Getenv("ProgramData"), activeHome)
		secret, credPath, err := winlock.LoadCredentialFromPaths(candidates)
		if err != nil || secret == "" {
			if s.agent != nil && s.agent.log != nil {
				s.agent.log.Warn("auto-unlock skipped: no local unlock credential", "session_id", s.id, "candidates", candidates, "err", err)
			}
			s.addHostAudit("unlock", "自动解锁已跳过：未保存本地锁屏解锁凭据")
			return
		}
		if s.agent != nil && s.agent.log != nil {
			s.agent.log.Info("attempting trusted auto-unlock on Windows lock screen", "session_id", s.id, "controller_device_id", s.controllerID, "cred_path", credPath)
		}
		s.addHostAudit("unlock", "检测到锁屏，正在为可信设备执行自动解锁")
		var logStep func(msg string, args ...any)
		if s.agent != nil && s.agent.log != nil {
			logStep = func(msg string, args ...any) {
				s.agent.log.Info(msg, append([]any{"session_id", s.id}, args...)...)
			}
		}
		if err := winlock.UnlockLockScreenWithLog(secret, logStep); err != nil {
			if s.agent != nil && s.agent.log != nil {
				s.agent.log.Warn("trusted auto-unlock failed", "session_id", s.id, "err", err)
			}
			s.addHostAudit("unlock", "自动解锁未成功，请在锁屏界面手动输入密码")
			return
		}
		if s.agent != nil && s.agent.log != nil {
			s.agent.log.Info("windows lock screen unlocked for trusted controller", "session_id", s.id, "controller_device_id", s.controllerID)
		}
		s.addHostAudit("unlock", "已为可信同账号设备自动解锁 Windows 锁屏")
		s.requestVideoReconfigure()
		if shouldApplyDeferredPrivacyCurtain(deferCurtain, policy.PrivacyCurtain, s.privacyCurtain.Load()) && s.agent != nil {
			timer := time.NewTimer(350 * time.Millisecond)
			select {
			case <-s.done:
				timer.Stop()
				return
			case <-timer.C:
			}
			if s.agent.isLiveSessionActive(s) && !s.privacyCurtain.Load() {
				s.agent.applyPrivacyCurtain(s, true, true)
			}
		}
	})
}

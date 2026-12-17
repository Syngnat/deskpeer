package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/updatecache"
)

const (
	agentExitCodeAlreadyRunning = 3
	agentExitCodeAuthExpired    = 4
)

type sessionSource interface {
	ActiveSession() (uint32, bool, error)
}

type childProcess interface {
	Done() <-chan struct{}
	Kill() error
}

type childExitCoder interface {
	ExitCode() (uint32, bool)
}

func childExitCode(c childProcess) (uint32, bool) {
	if ec, ok := c.(childExitCoder); ok {
		return ec.ExitCode()
	}
	return 0, false
}

type processLauncher interface {
	Launch(sessionID uint32) (childProcess, error)
}

type sessionRunner struct {
	source                sessionSource
	launcher              processLauncher
	log                   *slog.Logger
	pollInterval          time.Duration
	restartDelay          time.Duration
	yieldBackoff          time.Duration
	authExpiredBackoff    time.Duration
	authExpiredMaxBackoff time.Duration
	configPath            string
	sessionPath           string
	agentPath             string
	servicePath           string
	onActiveSession       func(uint32)
	onSessionChanged      func()
	canSelfRestart        func() bool
	isHostSessionActive   func() bool
	onSelfBinaryChanged   func()
}

func fileFingerprint(path string) string {
	if path == "" {
		return ""
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() == 0 {
		return ""
	}
	return fmt.Sprintf("%d:%d", info.ModTime().UnixNano(), info.Size())
}

// isPlaceholderServiceConfig reports whether path contains the empty "{}"
// placeholder written by `deskpeer-service install` / `setup-install` before
// the user signs in to DeskPeer. Staying idle on an empty placeholder prevents
// rapid restart/error spam prior to first sign-in while still waking immediately
// once DeskPeer writes account or share-only settings.
func isPlaceholderServiceConfig(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return false
	}
	return len(raw) == 0
}

func isInstallUpdateStagingActive(servicePath, agentPath string) bool {
	if servicePath != "" && updatecache.IsStagingActive(filepath.Dir(servicePath)) {
		return true
	}
	if agentPath != "" && updatecache.IsStagingActive(filepath.Dir(agentPath)) {
		return true
	}
	return false
}

func (r *sessionRunner) Run(ctx context.Context) {
	if r.pollInterval <= 0 {
		r.pollInterval = 750 * time.Millisecond
	}
	if r.restartDelay <= 0 {
		r.restartDelay = 5 * time.Second
	}
	yieldBackoff := r.yieldBackoff
	if yieldBackoff <= 0 {
		yieldBackoff = 30 * time.Second
		if r.restartDelay < time.Second {
			yieldBackoff = 6 * r.restartDelay
		}
	}
	authBackoff := r.authExpiredBackoff
	if authBackoff <= 0 {
		authBackoff = 60 * time.Second
		if r.restartDelay < time.Second {
			authBackoff = 12 * r.restartDelay
		}
	}
	authMaxBackoff := r.authExpiredMaxBackoff
	if authMaxBackoff <= 0 {
		authMaxBackoff = 5 * time.Minute
		if r.restartDelay < time.Second {
			authMaxBackoff = 60 * r.restartDelay
		}
	}
	if authMaxBackoff < authBackoff {
		authMaxBackoff = authBackoff
	}
	logger := r.log
	if logger == nil {
		logger = slog.Default()
	}
	sessionPath := r.sessionPath
	if sessionPath == "" && r.configPath != "" {
		sessionPath = filepath.Join(filepath.Dir(r.configPath), "service-session.json")
	}
	var child childProcess
	var sessionID uint32
	var retryAt time.Time
	var launchedAt time.Time
	var rapidFailures int
	var authExpiredFailures int
	lastConfigFP := ""
	lastAgentFP := ""
	lastSessionFP := ""
	launchedSessionFP := ""
	lastServiceFP := ""
	selfRestartUnavailableLogged := false
	placeholderIdleLogged := false
	stopChild := func() {
		if child == nil {
			return
		}
		if err := child.Kill(); err != nil {
			logger.Warn("stop agent", "err", err)
		}
		child = nil
	}
	defer stopChild()
	rapidWindow := 15 * time.Second
	if candidate := 3 * r.restartDelay; candidate < rapidWindow {
		rapidWindow = candidate
	}
	maxBackoff := 12 * r.restartDelay
	if r.restartDelay >= time.Second && maxBackoff < 60*time.Second {
		maxBackoff = 60 * time.Second
	}

	tick := func(now time.Time) (shouldExit bool) {
		stagingActive := isInstallUpdateStagingActive(r.servicePath, r.agentPath)
		if r.servicePath != "" {
			svcFP := fileFingerprint(r.servicePath)
			if svcFP != "" {
				if lastServiceFP == "" {
					lastServiceFP = svcFP
				} else if svcFP != lastServiceFP {
					if stagingActive {
						// Self-update is still staging/verifying files in this install dir;
						// wait until .update-staging/.in-progress clears before restarting.
					} else if r.canSelfRestart != nil && !r.canSelfRestart() {
						if !selfRestartUnavailableLogged {
							logger.Warn("service binary changed on disk but SCM recovery auto-restart is unavailable; skipping self-restart", "path", r.servicePath)
							selfRestartUnavailableLogged = true
						}
						lastServiceFP = svcFP
					} else if r.isHostSessionActive == nil || !r.isHostSessionActive() {
						logger.Info("service binary changed on disk; stopping agent for SCM auto-restart", "path", r.servicePath)
						stopChild()
						if r.onSelfBinaryChanged != nil {
							r.onSelfBinaryChanged()
						}
						return true
					}
				}
			}
		}

		if child != nil {
			select {
			case <-child.Done():
				exited := child
				child = nil
				if code, hasCode := childExitCode(exited); hasCode && code == agentExitCodeAlreadyRunning {
					logger.Info("agent exited (yielded or already running); backing off", "exit_code", code, "backoff", yieldBackoff)
					rapidFailures = 0
					authExpiredFailures = 0
					retryAt = now.Add(yieldBackoff)
				} else if hasCode && code == agentExitCodeAuthExpired {
					rapidFailures = 0
					curSessionFP := fileFingerprint(sessionPath)
					if curSessionFP != "" && curSessionFP != launchedSessionFP {
						logger.Info("agent exited due to expired auth, but newer service session is already on disk; retrying promptly", "exit_code", code)
						authExpiredFailures = 0
						retryAt = time.Time{}
					} else {
						shift := min(authExpiredFailures, 4)
						authExpiredFailures++
						backoff := authBackoff << shift
						if backoff > authMaxBackoff {
							backoff = authMaxBackoff
						}
						if r.onSessionChanged != nil {
							r.onSessionChanged()
						}
						logger.Warn("agent exited due to expired auth (401); waiting for updated service session",
							"exit_code", code, "backoff", backoff, "failures", authExpiredFailures)
						retryAt = now.Add(backoff)
					}
				} else {
					if hasCode {
						logger.Warn("agent exited; restarting", "exit_code", code)
					} else {
						logger.Warn("agent exited; restarting")
					}
					authExpiredFailures = 0
					backoff := r.restartDelay
					if !launchedAt.IsZero() && now.Sub(launchedAt) < rapidWindow {
						shift := min(rapidFailures, 4)
						rapidFailures++
						backoff = r.restartDelay << shift
						if backoff > maxBackoff {
							backoff = maxBackoff
						}
					} else {
						rapidFailures = 0
					}
					retryAt = now.Add(backoff)
				}
			default:
			}
		}

		if r.configPath != "" {
			fp := fileFingerprint(r.configPath)
			if fp != "" && fp != lastConfigFP {
				if r.onSessionChanged != nil {
					r.onSessionChanged()
				}
				if lastConfigFP != "" {
					logger.Info("service config changed; restarting agent")
					stopChild()
					rapidFailures = 0
					authExpiredFailures = 0
					retryAt = time.Time{}
				}
				lastConfigFP = fp
			}
		}
		if r.agentPath != "" {
			agentFP := fileFingerprint(r.agentPath)
			if agentFP != "" && agentFP != lastAgentFP {
				if lastAgentFP != "" && stagingActive {
					// Defer agent restart until in-directory update staging finishes.
				} else {
					if r.onSessionChanged != nil {
						r.onSessionChanged()
					}
					if lastAgentFP != "" {
						logger.Info("service agent binary changed; restarting agent")
						stopChild()
						rapidFailures = 0
						authExpiredFailures = 0
						retryAt = time.Time{}
					}
					lastAgentFP = agentFP
				}
			}
		}
		if sessionPath != "" {
			sessionFP := fileFingerprint(sessionPath)
			if sessionFP == "" {
				lastSessionFP = ""
			} else if sessionFP != lastSessionFP {
				wasSet := lastSessionFP != ""
				lastSessionFP = sessionFP
				if r.onSessionChanged != nil {
					r.onSessionChanged()
				}
				// Never hard-kill a running healthy agent when service-session.json is
				// rewritten during routine ~15m token refreshes. Only wake a stopped/
				// backed-off agent immediately when fresh session credentials arrive.
				if child == nil && (wasSet || rapidFailures > 0 || authExpiredFailures > 0 || !retryAt.IsZero()) {
					logger.Info("service session changed; retrying agent")
					rapidFailures = 0
					authExpiredFailures = 0
					retryAt = time.Time{}
				}
			}
		}

		if r.configPath != "" && isPlaceholderServiceConfig(r.configPath) {
			stopChild()
			rapidFailures = 0
			authExpiredFailures = 0
			retryAt = time.Time{}
			if !placeholderIdleLogged {
				logger.Info("service config is empty placeholder; waiting for DeskPeer sign-in", "config", r.configPath)
				placeholderIdleLogged = true
			}
			return false
		}
		placeholderIdleLogged = false

		sid, ok, err := r.source.ActiveSession()
		if err != nil {
			logger.Warn("active session", "err", err)
			if child == nil {
				retryAt = now.Add(r.restartDelay)
			}
			return false
		}
		if !ok {
			stopChild()
			rapidFailures = 0
			authExpiredFailures = 0
			retryAt = time.Time{}
			return false
		}
		if r.onActiveSession != nil {
			r.onActiveSession(sid)
		}
		if child != nil && sid != sessionID {
			logger.Info("active session changed", "old", sessionID, "new", sid)
			stopChild()
			rapidFailures = 0
			authExpiredFailures = 0
			retryAt = time.Time{}
		}
		if child != nil {
			return false
		}
		if now.Before(retryAt) {
			return false
		}
		next, err := r.launcher.Launch(sid)
		if err != nil {
			logger.Warn("launch agent", "session", sid, "err", err)
			retryAt = now.Add(r.restartDelay)
			return false
		}
		child = next
		launchedAt = now
		launchedSessionFP = fileFingerprint(sessionPath)
		sessionID = sid
		logger.Info("agent launched", "session", sid)
		return false
	}

	if ctx.Err() != nil {
		return
	}
	if tick(time.Now()) {
		return
	}

	ticker := time.NewTicker(r.pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			if tick(now) {
				return
			}
		}
	}
}

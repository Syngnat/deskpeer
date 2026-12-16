package agentapp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/sessionstore"
	"syngnat.top/deskpeer/internal/winlock"
)

const (
	agentExitAuthExpired            = 4
	agentMaxConsecutiveAuthFailures = 3
)

var (
	errAgentSessionExpired = errors.New("agent session expired")
	errAgentAuthExit       = errors.New("agent session permanently unauthorized; lock released")

	serviceAuthStatusPathFn = func() string { return winlock.ServiceAuthStatusPath() }
)

func isAgentPermanentAuthError(err error) bool {
	if err == nil {
		return false
	}
	return agentAuthInvalid(err) || errors.Is(err, errAgentSessionExpired)
}

// agentAuthFailureGuard tracks consecutive permanent 401 auth/refresh failures
// while the on-disk sessionPath stays unchanged, allowing the agent to exit
// with agentExitAuthExpired and release deskpeer-agent.lock instead of looping
// forever as a zombie process.
type agentAuthFailureGuard struct {
	mu          sync.Mutex
	threshold   int
	consecutive int
	lastFP      string
}

func newAgentAuthFailureGuard(threshold int) *agentAuthFailureGuard {
	if threshold <= 0 {
		threshold = agentMaxConsecutiveAuthFailures
	}
	return &agentAuthFailureGuard{threshold: threshold}
}

func (g *agentAuthFailureGuard) RecordSuccess() {
	if g == nil {
		return
	}
	g.mu.Lock()
	g.consecutive = 0
	g.lastFP = ""
	g.mu.Unlock()
}

func (g *agentAuthFailureGuard) RecordFailure(err error, sessionPath string) (shouldExit bool, consecutive int) {
	if g == nil {
		return false, 0
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if !isAgentPermanentAuthError(err) {
		g.consecutive = 0
		return false, 0
	}
	threshold := g.threshold
	if threshold <= 0 {
		threshold = agentMaxConsecutiveAuthFailures
	}
	fp := winlock.SessionFileFingerprint(sessionPath)
	if fp != "" && g.lastFP != "" && fp != g.lastFP {
		g.consecutive = 1
		g.lastFP = fp
		return g.consecutive >= threshold, g.consecutive
	}
	if fp != "" {
		g.lastFP = fp
	}
	g.consecutive++
	return g.consecutive >= threshold, g.consecutive
}

func recordServiceAuthExpiredIfSystem(logger *slog.Logger, sessionPath string, err error) {
	if !agentIsRunningAsSystemFn() {
		return
	}
	statusPath := serviceAuthStatusPathFn()
	if statusPath == "" {
		return
	}
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	if wrErr := winlock.WriteServiceAuthStatus(statusPath, sessionPath, msg); wrErr != nil && logger != nil {
		logger.Warn("write service auth status failed", "path", statusPath, "err", wrErr)
	}
	healServiceDataDirIfSystem(logger)
}

func clearServiceAuthExpiredIfSystem() {
	if !agentIsRunningAsSystemFn() {
		return
	}
	_ = winlock.ClearServiceAuthStatus(serviceAuthStatusPathFn())
}

type accountSignalLoopConfig struct {
	ctx            context.Context
	sessionPath    string
	ensureAuth     func(context.Context) error
	refreshAuth    func(context.Context, bool) error
	dialSignal     func(context.Context) (*client.SignalConn, error)
	sendHello      func(context.Context, *client.SignalConn) error
	listen         func(context.Context, *client.SignalConn) error
	onConnected    func(context.Context, *client.SignalConn) (context.Context, context.CancelFunc)
	onDisconnected func(*client.SignalConn, context.CancelFunc)
	authGuard      *agentAuthFailureGuard
	onAuthExpired  func(error)
	yieldExitErr   func() error
	logger         *slog.Logger
	initialBackoff time.Duration
	maxBackoff     time.Duration
	sleepFn        func(context.Context, time.Duration) bool
}

func runAccountSignalLoop(cfg accountSignalLoopConfig) error {
	if cfg.authGuard == nil {
		cfg.authGuard = newAgentAuthFailureGuard(agentMaxConsecutiveAuthFailures)
	}
	if cfg.initialBackoff <= 0 {
		cfg.initialBackoff = time.Second
	}
	if cfg.maxBackoff <= 0 {
		cfg.maxBackoff = 30 * time.Second
	}
	if cfg.sleepFn == nil {
		cfg.sleepFn = sleepAgentContext
	}
	exitErrFn := cfg.yieldExitErr
	if exitErrFn == nil {
		exitErrFn = func() error { return cfg.ctx.Err() }
	}

	triggerAuthExit := func(stage string, err error, count int) error {
		if cfg.logger != nil {
			cfg.logger.Error("agent authentication permanently expired; releasing lock and exiting",
				"stage", stage, "consecutive_401", count, "exit_code", agentExitAuthExpired, "err", err)
		}
		recordServiceAuthExpiredIfSystem(cfg.logger, cfg.sessionPath, err)
		if cfg.onAuthExpired != nil {
			cfg.onAuthExpired(err)
		}
		return errAgentAuthExit
	}

	handleRefreshFailure := func(stage string, err error) error {
		exitNow, count := cfg.authGuard.RecordFailure(err, cfg.sessionPath)
		if exitNow {
			return triggerAuthExit(stage, err, count)
		}
		return nil
	}

	handleStageFailure := func(stage string, err error) (recovered bool, fatal error) {
		if !agentAuthInvalid(err) {
			cfg.authGuard.RecordFailure(err, cfg.sessionPath)
			return false, nil
		}
		forceCtx, forceCancel := context.WithTimeout(cfg.ctx, 20*time.Second)
		refErr := cfg.refreshAuth(forceCtx, true)
		forceCancel()
		if refErr == nil {
			cfg.authGuard.RecordSuccess()
			clearServiceAuthExpiredIfSystem()
			return true, nil
		}
		if cfg.logger != nil {
			cfg.logger.Warn("force token refresh after signal 401 failed", "stage", stage, "err", refErr)
		}
		return false, handleRefreshFailure(stage, refErr)
	}

	backoff := cfg.initialBackoff
	advanceBackoff := func() {
		if backoff < cfg.maxBackoff {
			backoff *= 2
			if backoff > cfg.maxBackoff {
				backoff = cfg.maxBackoff
			}
		}
	}

	for {
		if cfg.ctx.Err() != nil {
			return exitErrFn()
		}
		refreshCtx, refreshCancel := context.WithTimeout(cfg.ctx, 20*time.Second)
		err := cfg.ensureAuth(refreshCtx)
		refreshCancel()
		if err != nil {
			if cfg.ctx.Err() != nil {
				return exitErrFn()
			}
			if cfg.logger != nil {
				cfg.logger.Warn("token refresh failed", "err", err)
			}
			if fatal := handleRefreshFailure("ensure_auth", err); fatal != nil {
				return fatal
			}
			if !cfg.sleepFn(cfg.ctx, backoff) {
				return exitErrFn()
			}
			advanceBackoff()
			continue
		}

		ws, err := cfg.dialSignal(cfg.ctx)
		if err != nil {
			if cfg.ctx.Err() != nil {
				return exitErrFn()
			}
			if cfg.logger != nil {
				cfg.logger.Warn("connect signal failed", "err", err)
			}
			recovered, fatal := handleStageFailure("dial_signal", err)
			if fatal != nil {
				return fatal
			}
			if recovered {
				backoff = cfg.initialBackoff
				continue
			}
			if !cfg.sleepFn(cfg.ctx, backoff) {
				return exitErrFn()
			}
			advanceBackoff()
			continue
		}

		if err := cfg.sendHello(cfg.ctx, ws); err != nil {
			if cfg.onDisconnected != nil {
				cfg.onDisconnected(ws, nil)
			} else if ws != nil {
				_ = ws.Close()
			}
			if cfg.ctx.Err() != nil {
				return exitErrFn()
			}
			if cfg.logger != nil {
				cfg.logger.Warn("register signal connection failed", "err", err)
			}
			recovered, fatal := handleStageFailure("client_hello", err)
			if fatal != nil {
				return fatal
			}
			if recovered {
				backoff = cfg.initialBackoff
				continue
			}
			if !cfg.sleepFn(cfg.ctx, backoff) {
				return exitErrFn()
			}
			advanceBackoff()
			continue
		}

		cfg.authGuard.RecordSuccess()
		clearServiceAuthExpiredIfSystem()
		connectedAt := time.Now()
		var connCtx context.Context
		var connCancel context.CancelFunc
		if cfg.onConnected != nil {
			connCtx, connCancel = cfg.onConnected(cfg.ctx, ws)
		} else {
			connCtx, connCancel = context.WithCancel(cfg.ctx)
		}
		err = cfg.listen(connCtx, ws)
		if cfg.onDisconnected != nil {
			cfg.onDisconnected(ws, connCancel)
		} else {
			if connCancel != nil {
				connCancel()
			}
			if ws != nil {
				_ = ws.Close()
			}
		}
		if cfg.ctx.Err() != nil {
			return exitErrFn()
		}
		if agentAuthInvalid(err) {
			if _, fatal := handleStageFailure("signal_listen", err); fatal != nil {
				return fatal
			}
		}
		var conflict bool
		backoff, conflict = nextSignalBackoff(backoff, time.Since(connectedAt), err)
		if cfg.logger != nil {
			if conflict {
				cfg.logger.Warn("signal connection rejected/replaced by server; backing off", "backoff", backoff, "err", err)
			} else {
				cfg.logger.Warn("signal disconnected; reconnecting", "backoff", backoff, "err", err)
			}
		}
		if !cfg.sleepFn(cfg.ctx, backoff) {
			return exitErrFn()
		}
	}
}

func refreshAgentSessionWithHooks(
	ctx context.Context,
	c *client.Client,
	mu *sync.Mutex,
	sessionPath string,
	force bool,
	email string,
	password string,
	persistSession func(),
	retryDelay time.Duration,
	onDiskLoaded func(sessionstore.Session),
	onSuccess func(),
) error {
	if mu != nil {
		mu.Lock()
		defer mu.Unlock()
	}
	if !force && c.AccessValid(time.Now(), 30*time.Second) {
		return nil
	}
	if retryDelay <= 0 {
		retryDelay = agentRefreshRetryDelay
	}
	currentAccess, currentRefresh, _ := c.Session()
	if sessionPath != "" {
		if latest, loadErr := sessionstore.LoadSession(sessionPath); loadErr == nil {
			if adopted, err := tryAdoptAgentDiskSession(ctx, c, latest, currentAccess); err != nil {
				return err
			} else if adopted {
				if onDiskLoaded != nil {
					onDiskLoaded(latest)
				}
				if onSuccess != nil {
					onSuccess()
				}
				return nil
			}
			if latest.RefreshToken != "" && latest.RefreshToken != currentRefresh {
				if onDiskLoaded != nil {
					onDiskLoaded(latest)
				}
				c.SetSession("", latest.RefreshToken, time.Time{})
				currentRefresh = latest.RefreshToken
			}
		}
	}
	refreshErr := c.Refresh(ctx)
	if refreshErr == nil {
		if persistSession != nil {
			persistSession()
		}
		if onSuccess != nil {
			onSuccess()
		}
		return nil
	}
	if !agentAuthInvalid(refreshErr) {
		return refreshErr
	}
	lastAuthErr := refreshErr
	if sessionPath != "" {
		for attempt := 0; attempt < 3; attempt++ {
			if err := sleepWithContext(ctx, retryDelay); err != nil {
				return err
			}
			latest, loadErr := sessionstore.LoadSession(sessionPath)
			if loadErr != nil || latest.RefreshToken == "" || latest.RefreshToken == currentRefresh {
				continue
			}
			currentRefresh = latest.RefreshToken
			if onDiskLoaded != nil {
				onDiskLoaded(latest)
			}
			if adopted, err := tryAdoptAgentDiskSession(ctx, c, latest, currentAccess); err != nil {
				return err
			} else if adopted {
				if onSuccess != nil {
					onSuccess()
				}
				return nil
			}
			c.SetSession("", latest.RefreshToken, time.Time{})
			retryErr := c.Refresh(ctx)
			if retryErr == nil {
				if persistSession != nil {
					persistSession()
				}
				if onSuccess != nil {
					onSuccess()
				}
				return nil
			}
			if !agentAuthInvalid(retryErr) {
				return retryErr
			}
			lastAuthErr = retryErr
		}
	}
	if password == "" {
		return fmt.Errorf("%w: %w", errAgentSessionExpired, lastAuthErr)
	}
	if _, loginErr := c.Login(ctx, email, password); loginErr != nil {
		if agentAuthInvalid(loginErr) {
			return fmt.Errorf("%w: %w", errAgentSessionExpired, loginErr)
		}
		return loginErr
	}
	if persistSession != nil {
		persistSession()
	}
	if onSuccess != nil {
		onSuccess()
	}
	return nil
}

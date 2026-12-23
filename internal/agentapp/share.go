package agentapp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"syngnat.top/deskpeer/internal/buildinfo"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/identity"
	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/natmap"
	"syngnat.top/deskpeer/internal/privacycurtain"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/unattended"
)

func newShareOnlyAgent(c *client.Client, id *identity.Identity, logger *slog.Logger) *agent {
	return &agent{
		client: c, identity: id, injector: input.New(), log: logger, forceRelay: envFlag("DESKPEER_FORCE_TURN"),
		gate: unattended.NewGate(), statePath: unattendedPath(),
		hostStatePath: hostsession.StatePath(), hostCommandPath: hostsession.CommandPath(), hostPolicyPath: hostsession.PolicyPath(),
		curtain:       privacycurtain.New(),
		prompter:      newApprovalPrompter(),
		pending:       make(map[string]*pendingApproval),
		unattendedSem: make(chan struct{}, 2),
	}
}

func shareOnlyHelloPayload(caps []string) protocol.ClientHelloPayload {
	return protocol.ClientHelloPayload{
		Platform:     runtime.GOOS,
		DeviceName:   deviceName(),
		AppVersion:   buildinfo.AppVersion(),
		Capabilities: caps,
	}
}

func runShareOnly(baseURL string) error {
	logger, closeLog, err := newAgentLogger()
	if err != nil {
		return fmt.Errorf("open agent log: %w", err)
	}
	defer closeLog()
	startParentWatch(logger)
	releaseLock, err := acquireInstanceLockWithLogger(identityPath(), logger)
	if err != nil {
		if errors.Is(err, errAgentAlreadyRunning) {
			logger.Warn("share agent already running for identity; exiting", "identity_path", identityPath())
			return errAgentAlreadyRunning
		}
		return err
	}
	defer releaseLock()
	cleanAgentUpdateLeftoversAsync()
	configureAgentBackgroundPolicyFn()
	logger.Info("starting share agent", "url", baseURL)
	lockPath := instanceLockPath(identityPath())
	go natmap.Default().WarmUp(context.Background())
	go warmVideoCodecSupport(logger)
	writeStartupPermissionReport(logger)

	c := client.New(baseURL)
	id, recovered, err := identity.LoadOrRecover(identityPath())
	if err != nil {
		return fmt.Errorf("load identity: %w", err)
	}
	if recovered {
		logger.Warn("share agent identity was incomplete or corrupted; regenerated", "path", identityPath())
	}
	publicKey, err := id.PublicBundle()
	if err != nil {
		return fmt.Errorf("public identity: %w", err)
	}
	a := newShareOnlyAgent(c, id, logger)
	defer func() {
		a.endSession("")
		a.closePrivacyCurtain()
	}()
	stopSignals := a.installShutdownCleanup()
	defer stopSignals()

	wsCtx, wsCancel := context.WithCancel(context.Background())
	defer wsCancel()
	go a.watchHostPolicy(wsCtx)
	var yielding atomic.Bool
	yieldExitErr := func() error {
		if yielding.Load() {
			return errAgentAlreadyRunning
		}
		return nil
	}

	var shareMu sync.Mutex
	guestRefresh := make(chan struct{}, 1)
	registerShare := func(expectedStaleToken string) (client.ShareRegistration, error) {
		shareMu.Lock()
		defer shareMu.Unlock()
		if expectedStaleToken != "" && c.AccessToken() != expectedStaleToken {
			return client.ShareRegistration{DeviceID: a.localDeviceID()}, nil
		}
		registerCtx, cancel := context.WithTimeout(wsCtx, 20*time.Second)
		defer cancel()
		prevID, prevTok := "", ""
		if saved, loadErr := hostsession.LoadShareState(""); loadErr == nil &&
			saved.ServerURL == baseURL && saved.PublicKey == publicKey && saved.Token != "" {
			prevID = saved.DeviceID
			prevTok = saved.Token
		}
		reg, regErr := c.RegisterShareWithResume(registerCtx, deviceName(), runtime.GOOS, publicKey, prevID, prevTok)
		if regErr != nil {
			return client.ShareRegistration{}, regErr
		}
		c.SetTokens(reg.Token, "")
		c.SetShareSignal(true)
		a.setLocalDeviceID(reg.DeviceID)
		devCode := reg.DeviceCode
		if devCode == "" {
			devCode = reg.Target.DeviceCode
		}
		_ = hostsession.SaveShareState("", hostsession.ShareDeviceState{
			ServerURL:  baseURL,
			DeviceID:   reg.DeviceID,
			DeviceCode: devCode,
			Token:      reg.Token,
			PublicKey:  publicKey,
		})
		logger.Info("share target ready", "device_id", reg.DeviceID, "device_code", devCode, "name", deviceName())
		return reg, nil
	}

	go func() {
		ticker := time.NewTicker(150 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-wsCtx.Done():
				return
			case <-ticker.C:
				if shouldYieldInstanceLock(lockPath, os.Getpid()) && yielding.CompareAndSwap(false, true) {
					logger.Info("yielding share agent lock to replacement process", "pid", os.Getpid())
					wsCancel()
					a.endSession("")
					if sc := a.signalConn(); sc != nil {
						_ = sc.Close()
					}
					return
				}
			}
		}
	}()

	var registration client.ShareRegistration
	backoff := time.Second
	for {
		if wsCtx.Err() != nil {
			return yieldExitErr()
		}
		registration, err = registerShare("")
		if err == nil {
			break
		}
		if wsCtx.Err() != nil {
			return yieldExitErr()
		}
		logger.Warn("register share target failed", "err", err)
		if !sleepAgentContext(wsCtx, backoff) {
			return yieldExitErr()
		}
		if backoff < 30*time.Second {
			backoff *= 2
		}
	}

	guestCtx, guestCancel := context.WithCancel(wsCtx)
	defer guestCancel()
	a.warmUpNATProbeAsync()
	go a.runGuestCodeLoop(guestCtx, registration.DeviceID, func(ctx context.Context) (client.GuestCode, error) {
		staleToken := c.AccessToken()
		code, err := c.CreateShareCode(ctx)
		if err != nil && agentAuthInvalid(err) {
			if _, regErr := registerShare(staleToken); regErr == nil {
				return c.CreateShareCode(ctx)
			}
		}
		return code, err
	}, guestRefresh)

	go a.watchHostCommands(wsCtx)
	backoff = time.Second
	for {
		if wsCtx.Err() != nil {
			return yieldExitErr()
		}
		tokenAtDial := c.AccessToken()
		ws, err := c.DialSignal(wsCtx)
		if err != nil {
			if wsCtx.Err() != nil {
				return yieldExitErr()
			}
			logger.Warn("connect share signal failed", "err", err)
			if agentAuthInvalid(err) {
				if _, regErr := registerShare(tokenAtDial); regErr == nil {
					backoff = time.Second
					continue
				}
			}
			if !sleepAgentContext(wsCtx, backoff) {
				return yieldExitErr()
			}
			if backoff < 30*time.Second {
				backoff *= 2
			}
			continue
		}
		a.setSignalConn(ws)
		devID := a.localDeviceID()
		helloCaps := a.agentHelloCapabilitiesForShare([]string{"screen", "input", "clipboard", "files", "audio-system", "audio-mic"})
		hello, err := protocol.NewEnvelope(protocol.TypeClientHello, "", devID, "", shareOnlyHelloPayload(helloCaps))
		if err == nil {
			err = ws.Send(wsCtx, hello)
		}
		if err != nil {
			logger.Warn("register share signal failed", "err", err)
			a.setSignalConn(nil)
			_ = ws.Close()
			if wsCtx.Err() != nil {
				return yieldExitErr()
			}
			if agentAuthInvalid(err) {
				if _, regErr := registerShare(tokenAtDial); regErr == nil {
					backoff = time.Second
					continue
				}
			}
			if !sleepAgentContext(wsCtx, backoff) {
				return yieldExitErr()
			}
			if backoff < 30*time.Second {
				backoff *= 2
			}
			continue
		}
		connectedAt := time.Now()
		logger.Info("share target online", "device_id", devID)
		select {
		case guestRefresh <- struct{}{}:
		default:
		}
		connCtx, connCancel := context.WithCancel(wsCtx)
		a.warmUpNATProbeAsync()
		go a.keepNATProbeWarm(connCtx)
		go a.keepSignalAlive(connCtx, connCancel, ws)
		err = a.listen(connCtx, ws)
		a.setSignalConn(nil)
		connCancel()
		_ = ws.Close()
		if wsCtx.Err() != nil {
			return yieldExitErr()
		}
		var httpErr *client.HTTPError
		if agentAuthInvalid(err) || (err != nil && (err.Error() == "unauthorized" || (httpErr != nil && httpErr.Status == http.StatusUnauthorized))) {
			_, _ = registerShare(tokenAtDial)
		}
		var conflict bool
		backoff, conflict = nextSignalBackoff(backoff, time.Since(connectedAt), err)
		if conflict {
			logger.Warn("signal connection rejected/replaced by server; backing off", "backoff", backoff, "err", err)
		} else {
			logger.Warn("share signal disconnected; reconnecting", "backoff", backoff, "err", err)
		}
		if !sleepAgentContext(wsCtx, backoff) {
			return yieldExitErr()
		}
	}
}

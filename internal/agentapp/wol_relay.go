package agentapp

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/wol"
)

const (
	wolRelayAuthRefreshInterval = 24 * time.Hour
	wolRelayAuthRetryInterval   = time.Hour
)

func extractWoLFlags(args []string) ([]string, bool, string, error) {
	out := make([]string, 0, len(args))
	wolRelay := false
	wolIface := ""
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--wol-relay" || arg == "-wol-relay":
			wolRelay = true
		case arg == "--wol-iface" || arg == "-wol-iface":
			if i+1 >= len(args) {
				return nil, false, "", errors.New("--wol-iface requires an interface name (e.g. br-lan)")
			}
			wolIface = strings.TrimSpace(args[i+1])
			i++
		case strings.HasPrefix(arg, "--wol-iface="):
			wolIface = strings.TrimSpace(strings.TrimPrefix(arg, "--wol-iface="))
		case strings.HasPrefix(arg, "-wol-iface="):
			wolIface = strings.TrimSpace(strings.TrimPrefix(arg, "-wol-iface="))
		default:
			out = append(out, arg)
		}
	}
	return out, wolRelay, wolIface, nil
}

const (
	agentWoLRateLimit  = 12
	agentWoLRateWindow = time.Minute
)

func isWoLRelayMode() bool {
	return envFlag("DESKPEER_WOL_RELAY")
}

func wolRelayEnabled() bool {
	return !envFlag("DESKPEER_DISABLE_WOL_RELAY")
}

func agentWoLInterface() string {
	return strings.TrimSpace(os.Getenv("DESKPEER_WOL_IFACE"))
}

func (a *agent) desiredDeviceRole() string {
	if isWoLRelayMode() {
		return "wol_relay"
	}
	return "target"
}

func (a *agent) wolInterface() string {
	if a != nil && strings.TrimSpace(a.wolIface) != "" {
		return strings.TrimSpace(a.wolIface)
	}
	return agentWoLInterface()
}

func (a *agent) detectMACAddresses() []wol.DetectedMAC {
	if isWoLRelayMode() {
		return nil
	}
	var detected []wol.DetectedMAC
	if a != nil && a.detectMACsFn != nil {
		detected = a.detectMACsFn()
	} else if a != nil && a.detectMACFn != nil {
		if mac := strings.TrimSpace(a.detectMACFn()); mac != "" {
			if norm, err := wol.NormalizeMAC(mac); err == nil && !wol.IsDummyMAC(norm) {
				detected = []wol.DetectedMAC{{MAC: norm, Primary: true}}
			}
		}
	} else {
		detected = wol.DetectMACAddresses()
	}
	if explicit := strings.TrimSpace(os.Getenv("DESKPEER_WOL_MAC")); explicit != "" {
		if norm, err := wol.NormalizeMAC(explicit); err == nil && !wol.IsDummyMAC(norm) {
			merged := make([]wol.DetectedMAC, 0, len(detected)+1)
			merged = append(merged, wol.DetectedMAC{MAC: norm, Interface: "DESKPEER_WOL_MAC", Primary: true})
			for _, c := range detected {
				if strings.EqualFold(c.MAC, norm) {
					continue
				}
				c.Primary = false
				merged = append(merged, c)
			}
			return merged
		}
	}
	return detected
}

func toClientMACCandidates(in []wol.DetectedMAC) []client.DeviceMACCandidate {
	if len(in) == 0 {
		return nil
	}
	out := make([]client.DeviceMACCandidate, 0, len(in))
	for _, c := range in {
		norm, err := wol.NormalizeMAC(c.MAC)
		if err != nil || wol.IsDummyMAC(norm) {
			continue
		}
		out = append(out, client.DeviceMACCandidate{
			MAC:       norm,
			Interface: strings.TrimSpace(c.Interface),
			IPv4:      strings.TrimSpace(c.IPv4),
			Wired:     c.Wired,
			Primary:   c.Primary,
		})
	}
	return out
}

func macCandidatesEqual(a, b []client.DeviceMACCandidate) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !strings.EqualFold(a[i].MAC, b[i].MAC) ||
			a[i].Interface != b[i].Interface ||
			a[i].IPv4 != b[i].IPv4 ||
			a[i].Wired != b[i].Wired ||
			a[i].Primary != b[i].Primary {
			return false
		}
	}
	return true
}

// shouldAutoUpgradeMAC decides whether maybeAutoReportMAC should update the
// server's primary MACAddress field without clobbering manual user overrides.
// It updates when the saved MAC is empty, a dummy/virtual adapter MAC, explicitly
// overridden via DESKPEER_WOL_MAC, or matches one of this host's own wireless
// NICs while an active wired Ethernet NIC is now available (S5 WoL requires wired).
func shouldAutoUpgradeMAC(existing string, candidates []client.DeviceMACCandidate, explicit string) bool {
	existing = strings.TrimSpace(existing)
	if existing == "" || wol.IsDummyMAC(existing) || wol.IsKnownVirtualMAC(existing) || strings.TrimSpace(explicit) != "" {
		return true
	}
	if len(candidates) == 0 {
		return false
	}
	primary := candidates[0]
	if !primary.Wired || strings.TrimSpace(primary.IPv4) == "" {
		return false
	}
	for _, c := range candidates {
		if strings.EqualFold(c.MAC, existing) {
			return !c.Wired
		}
	}
	return false
}

// maybeAutoReportMAC populates the device's auto-detected NIC MAC candidates
// and default MAC address on the control plane without overwriting a valid
// user-configured MAC address. It self-heals known dummy/virtual MACs and
// upgrades a stale local Wi-Fi MAC when an active wired Ethernet NIC is ready,
// falling back cleanly on older servers that do not yet accept mac_candidates.
func (a *agent) maybeAutoReportMAC(ctx context.Context, dev client.Device) {
	if a == nil || a.client == nil || dev.ID == "" || isWoLRelayMode() {
		return
	}
	explicit := strings.TrimSpace(os.Getenv("DESKPEER_WOL_MAC"))
	existing := strings.TrimSpace(dev.MACAddress)
	candidates := toClientMACCandidates(a.detectMACAddresses())
	primaryMAC := ""
	if len(candidates) > 0 {
		primaryMAC = candidates[0].MAC
	}

	var patch client.DevicePatch
	wantPatch := false

	needMACUpdate := shouldAutoUpgradeMAC(existing, candidates, explicit)
	if needMACUpdate && primaryMAC != "" && !strings.EqualFold(existing, primaryMAC) {
		mac := primaryMAC
		patch.MACAddress = &mac
		wantPatch = true
	}
	if len(candidates) > 0 && !macCandidatesEqual(dev.MACCandidates, candidates) {
		cands := candidates
		patch.MACCandidates = &cands
		wantPatch = true
	}
	if !wantPatch {
		a.recordLastReportedMACCandidates(candidates)
		return
	}

	patchCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if _, err := a.client.UpdateDevice(patchCtx, dev.ID, patch); err != nil {
		// Older signaling servers use DisallowUnknownFields() and reject mac_candidates with HTTP 400.
		var httpErr *client.HTTPError
		if patch.MACCandidates != nil && patch.MACAddress != nil && errors.As(err, &httpErr) && httpErr.Status == 400 {
			fallback := client.DevicePatch{MACAddress: patch.MACAddress}
			if _, ferr := a.client.UpdateDevice(patchCtx, dev.ID, fallback); ferr == nil {
				a.recordLastReportedMACCandidates(candidates)
				if a.log != nil {
					a.log.Info("auto-reported device MAC address (legacy server fallback)", "device_id", dev.ID, "mac", *patch.MACAddress)
				}
				return
			}
		}
		if a.log != nil {
			a.log.Debug("auto-report device MAC skipped", "device_id", dev.ID, "mac", primaryMAC, "candidates", len(candidates), "err", err)
		}
		return
	}
	a.recordLastReportedMACCandidates(candidates)
	if a.log != nil {
		a.log.Info("auto-reported device MAC metadata", "device_id", dev.ID, "mac", primaryMAC, "candidates", len(candidates))
	}
}

func (a *agent) recordLastReportedMACCandidates(cands []client.DeviceMACCandidate) {
	if a == nil {
		return
	}
	a.wolMACMu.Lock()
	a.wolMACReported = true
	a.wolLastMACCandidates = append([]client.DeviceMACCandidate(nil), cands...)
	a.wolMACMu.Unlock()
}

// refreshAutoReportMAC re-checks local NICs on signaling reconnect so late DHCP
// or newly plugged-in Ethernet cables update the control plane without a restart.
func (a *agent) refreshAutoReportMAC(ctx context.Context, deviceID string) {
	if a == nil || a.client == nil || strings.TrimSpace(deviceID) == "" || isWoLRelayMode() {
		return
	}
	candidates := toClientMACCandidates(a.detectMACAddresses())
	if len(candidates) == 0 {
		return
	}
	a.wolMACMu.Lock()
	alreadySame := a.wolMACReported && macCandidatesEqual(a.wolLastMACCandidates, candidates)
	a.wolMACMu.Unlock()
	if alreadySame {
		return
	}
	if a.ensureAuth != nil {
		authCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		err := a.ensureAuth(authCtx)
		cancel()
		if err != nil {
			return
		}
	}
	getCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	dev, err := a.client.GetDevice(getCtx, deviceID)
	cancel()
	if err != nil {
		return
	}
	a.maybeAutoReportMAC(ctx, dev)
}

// runWoLRelayAuthKeepalive periodically rotates the refresh token in --wol-relay
// mode so an always-on OpenWrt/iStoreOS WoL gateway never expires silently after
// the 30-day RefreshTTL while staying connected on a long-lived WebSocket.
func (a *agent) runWoLRelayAuthKeepalive(
	ctx context.Context,
	deviceID string,
	refreshAuth func(context.Context, bool) error,
	authGuard *agentAuthFailureGuard,
	sessionPath string,
	onAuthExpired func(error),
) {
	var logger *slog.Logger
	if a != nil {
		logger = a.log
	}
	runWoLRelayAuthKeepaliveLoop(
		ctx,
		wolRelayAuthRefreshInterval,
		wolRelayAuthRetryInterval,
		refreshAuth,
		authGuard,
		sessionPath,
		onAuthExpired,
		logger,
	)
}

func runWoLRelayAuthKeepaliveLoop(
	ctx context.Context,
	interval time.Duration,
	retryInterval time.Duration,
	refreshAuth func(context.Context, bool) error,
	authGuard *agentAuthFailureGuard,
	sessionPath string,
	onAuthExpired func(error),
	logger *slog.Logger,
) {
	if refreshAuth == nil {
		return
	}
	if interval <= 0 {
		interval = wolRelayAuthRefreshInterval
	}
	if retryInterval <= 0 {
		retryInterval = wolRelayAuthRetryInterval
	}
	timer := time.NewTimer(interval)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
			err := refreshAuth(reqCtx, true)
			cancel()
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				if logger != nil {
					logger.Warn("wol relay periodic token refresh failed", "err", err)
				}
				if authGuard != nil {
					if exitNow, count := authGuard.RecordFailure(err, sessionPath); exitNow {
						if logger != nil {
							logger.Error("wol relay authentication permanently expired; exiting",
								"consecutive_401", count, "exit_code", agentExitAuthExpired, "err", err)
						}
						if onAuthExpired != nil {
							onAuthExpired(err)
						}
						return
					}
				}
				timer.Reset(retryInterval)
				continue
			}
			if logger != nil {
				logger.Info("wol relay refresh token rotated")
			}
			timer.Reset(interval)
		}
	}
}

func (a *agent) helloCapabilitiesForRun() []string {
	if isWoLRelayMode() {
		caps := []string{protocol.CapabilityWoLRelay}
		if a != nil && a.canRemoteSelfUpdate() {
			caps = appendCapabilityUnique(caps, protocol.CapabilityRemoteUpdate)
		}
		return caps
	}
	helloCaps := []string{"screen", "input", "clipboard", "files", "audio-system", "audio-mic"}
	if isHeadlessAgentMode() {
		if hostSupportsRemoteShell() {
			helloCaps = []string{"terminal", "files", "clipboard"}
		} else {
			helloCaps = []string{"files", "clipboard"}
		}
	}
	return a.agentHelloCapabilities(helloCaps)
}

type wolRelayRateLimiter struct {
	mu    sync.Mutex
	times []time.Time
}

func (l *wolRelayRateLimiter) allow(now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := now.Add(-agentWoLRateWindow)
	kept := l.times[:0]
	for _, ts := range l.times {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	l.times = kept
	if len(l.times) >= agentWoLRateLimit {
		return false
	}
	l.times = append(l.times, now)
	return true
}

func (a *agent) handleWoLRequest(env protocol.Envelope) {
	if a == nil {
		return
	}
	var payload protocol.WoLRequestPayload
	if err := env.DecodePayload(&payload); err != nil {
		if a.log != nil {
			a.log.Warn("invalid wol.request payload", "err", err)
		}
		return
	}
	reply := protocol.WoLResultPayload{
		RequestID:      payload.RequestID,
		TargetDeviceID: payload.TargetDeviceID,
	}
	if !wolRelayEnabled() {
		reply.Error = "Wake-on-LAN relay is disabled on this device"
		a.sendWoLResult(reply)
		return
	}
	if !a.wolLimiter.allow(time.Now()) {
		reply.Error = "Wake-on-LAN relay rate limit exceeded"
		a.sendWoLResult(reply)
		return
	}
	broadcastAddr, err := wol.ValidateBroadcastAddr(payload.BroadcastAddr)
	if err != nil {
		reply.Error = err.Error()
		a.sendWoLResult(reply)
		return
	}
	wakeFn := a.wakeFn
	if wakeFn == nil {
		wakeFn = wol.WakeWithOptions
	}
	res, err := wakeFn(wol.WakeOptions{
		MACAddress:    payload.MACAddress,
		BroadcastAddr: broadcastAddr,
		Interface:     a.wolInterface(),
	})
	if err != nil {
		reply.Error = err.Error()
		if a.log != nil {
			a.log.Warn("wol relay failed", "request_id", payload.RequestID, "target_id", payload.TargetDeviceID, "mac", payload.MACAddress, "iface", a.wolInterface(), "err", err)
		}
	} else {
		reply.OK = true
		reply.Method = res.Method
		if a.log != nil {
			a.log.Info("wol relay dispatched",
				"request_id", payload.RequestID,
				"target_id", payload.TargetDeviceID,
				"target_name", payload.TargetName,
				"mac", res.MACAddress,
				"method", res.Method,
				"iface", a.wolInterface(),
				"sent_udp", res.SentUDP,
				"sent_l2", res.SentL2,
				"interfaces", strings.Join(res.Interfaces, ","),
				"targets", strings.Join(res.Targets, ","),
			)
			if len(res.Warnings) > 0 {
				a.log.Warn("wol relay dispatched with partial transport warnings",
					"request_id", payload.RequestID,
					"mac", res.MACAddress,
					"warnings", strings.Join(res.Warnings, "; "),
				)
			}
		}
	}
	a.sendWoLResult(reply)
}

func (a *agent) sendWoLResult(payload protocol.WoLResultPayload) {
	if a == nil || a.signalConn() == nil {
		return
	}
	env, err := protocol.NewEnvelope(protocol.TypeWoLResult, "", a.localDeviceID(), "", payload)
	if err != nil {
		return
	}
	_ = a.sendSignal(env)
}

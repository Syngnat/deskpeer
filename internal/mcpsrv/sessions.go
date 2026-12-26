package mcpsrv

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/buildinfo"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/natprobe"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/securemsg"
	"syngnat.top/deskpeer/internal/session"
	"syngnat.top/deskpeer/internal/unattended"
)

const (
	defaultIdleTimeout  = 15 * time.Minute
	maxScreenshotChunks = 256
	maxScreenshotBytes  = 8 << 20 // 8 MiB max reassembled screenshot
)

// LiveBackend implements Backend over DeskPeer's real signaling API and E2EE
// WebRTC DataChannels.
type LiveBackend struct {
	auth         *AuthManager
	cfg          ServerConfig
	idleTimeout  time.Duration
	log          *slog.Logger
	allowDevices map[string]bool

	mu       sync.Mutex
	sessions map[string]*mcpSession
	stopCh   chan struct{}
	closed   atomic.Bool
}

type screenshotAssembly struct {
	reqID         string
	monitorID     int
	monitors      []protocol.MonitorInfo
	width         int
	height        int
	mimeType      string
	total         int64
	chunkCnt      int
	receivedBytes int
	chunks        map[int][]byte
}

type screenshotOutcome struct {
	resp ScreenshotResponse
	err  error
}

type agentRunCollector struct {
	runID           string
	remoteSessionID string
	text            strings.Builder
	thinking        strings.Builder
	tools           []map[string]any
	statusMsg       string
	doneCh          chan agentRunOutcome
}

type agentRunOutcome struct {
	remoteSessionID string
	text            string
	thinking        string
	tools           []map[string]any
	exitCode        int
	errMsg          string
}

type mcpSession struct {
	id         string
	device     client.Device
	kind       string
	viewOnly   bool
	connectedAt time.Time

	peer     *session.Peer
	channels session.Channels
	ws       *client.SignalConn
	ctx      context.Context
	cancel   context.CancelFunc
	closed   atomic.Bool

	mu              sync.Mutex
	lastActive      time.Time
	transport       string
	permissions     protocol.Permissions
	monitors        []protocol.MonitorInfo
	lastShotWidth   int
	lastShotHeight  int
	lastClipText    string
	lastClipAt      time.Time
	clipAppliedCh   map[string]chan bool
	clipChunks      session.ChunkAssembler
	shotWaiters     map[string]chan screenshotOutcome
	shotAssemblies  map[string]*screenshotAssembly

	// FS & Files state
	fsAssembler    filetransfer.FSListAssembler
	fsWaiters      map[string]chan filetransfer.FSMessage
	fsHello        *filetransfer.FSMessage
	fsHelloCh      chan struct{}
	fsHelloOnce    sync.Once
	fileRx         *filetransfer.Receiver
	fileRxDir      string
	fileDoneCh     map[string]chan filetransfer.Event

	// Terminal state
	termMu          sync.Mutex
	termReady       bool
	termReadyCh     chan struct{}
	termShells      []protocol.ShellProfile
	termActiveShell string
	termLastErr     string
	termExitCode    int
	termOutput      strings.Builder
	termNotifyCh    chan struct{}
	termExecMu      sync.Mutex

	// Agent state
	agentMu        sync.Mutex
	agentCatalog   *protocol.AgentCatalog
	agentCatWaiter []chan *protocol.AgentCatalog
	agentRunActive *agentRunCollector
	agentSendMu    sync.Mutex
}

// NewLiveBackend constructs a production DeskPeer MCP backend.
func NewLiveBackend(cfg ServerConfig, idleTimeout time.Duration) *LiveBackend {
	if idleTimeout <= 0 {
		idleTimeout = defaultIdleTimeout
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	allow := make(map[string]bool)
	for _, id := range cfg.AllowDevices {
		id = strings.TrimSpace(id)
		if id != "" {
			allow[strings.ToLower(id)] = true
		}
	}
	b := &LiveBackend{
		auth:         NewAuthManager(cfg.ServerURL),
		cfg:          cfg,
		idleTimeout:  idleTimeout,
		log:          logger,
		allowDevices: allow,
		sessions:     make(map[string]*mcpSession),
		stopCh:       make(chan struct{}),
	}
	go b.reapIdleLoop()
	return b
}

func (b *LiveBackend) Close() {
	if !b.closed.CompareAndSwap(false, true) {
		return
	}
	close(b.stopCh)
	b.mu.Lock()
	all := make([]*mcpSession, 0, len(b.sessions))
	for _, s := range b.sessions {
		all = append(all, s)
	}
	b.sessions = make(map[string]*mcpSession)
	b.mu.Unlock()
	for _, s := range all {
		s.close()
	}
}

func (b *LiveBackend) reapIdleLoop() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-b.stopCh:
			return
		case <-ticker.C:
			now := time.Now()
			var expired []*mcpSession
			b.mu.Lock()
			for id, s := range b.sessions {
				s.mu.Lock()
				idle := now.Sub(s.lastActive)
				s.mu.Unlock()
				if idle > b.idleTimeout || s.closed.Load() {
					expired = append(expired, s)
					delete(b.sessions, id)
				}
			}
			b.mu.Unlock()
			for _, s := range expired {
				b.log.Info("closing idle mcp session", "session_id", s.id, "device", s.device.Name)
				s.close()
			}
		}
	}
}

func (b *LiveBackend) deviceAllowed(dev client.Device) bool {
	if len(b.allowDevices) == 0 {
		return true
	}
	return b.allowDevices[strings.ToLower(dev.ID)] ||
		b.allowDevices[strings.ToLower(dev.Name)] ||
		(dev.DeviceCode != "" && b.allowDevices[strings.ToLower(dev.DeviceCode)])
}

func (b *LiveBackend) ListDevices(ctx context.Context, onlineOnly bool, query string) ([]DeviceSummary, error) {
	if _, err := b.auth.EnsureAuthenticated(ctx); err != nil {
		return nil, err
	}
	devices, err := b.auth.Client().ListDevices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list devices: %w", err)
	}
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]DeviceSummary, 0, len(devices))
	for _, d := range devices {
		if strings.EqualFold(d.Role, "controller") {
			continue
		}
		if !b.deviceAllowed(d) {
			continue
		}
		if onlineOnly && !d.Online {
			continue
		}
		if q != "" {
			hay := strings.ToLower(d.ID + " " + d.Name + " " + d.Platform + " " + d.GroupName + " " + d.DeviceCode)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, DeviceSummary{
			ID:          d.ID,
			Name:        d.Name,
			Platform:    d.Platform,
			Online:      d.Online,
			Role:        d.Role,
			GroupName:   d.GroupName,
			AccessScope: d.AccessScope,
			GrantMode:   d.GrantMode,
			AppVersion:  d.AppVersion,
			DeviceCode:  d.DeviceCode,
			LastSeenAt:  d.LastSeenAt,
			HasMAC:      strings.TrimSpace(d.MACAddress) != "" || len(d.MACCandidates) > 0,
		})
	}
	return out, nil
}

func (b *LiveBackend) WakeDevice(ctx context.Context, deviceID, macAddress string) (map[string]any, error) {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return nil, errors.New("device_id is required")
	}
	if _, err := b.auth.EnsureAuthenticated(ctx); err != nil {
		return nil, err
	}
	dev, err := b.auth.Client().GetDevice(ctx, deviceID)
	if err != nil {
		return nil, fmt.Errorf("lookup device: %w", err)
	}
	if !b.deviceAllowed(dev) {
		return nil, fmt.Errorf("device %q is not in --allow-devices policy", dev.Name)
	}
	resp, err := b.auth.Client().WakeDevice(ctx, dev.ID, client.WakeDeviceRequest{
		MACAddress: strings.TrimSpace(macAddress),
	})
	if err != nil {
		return nil, fmt.Errorf("wake device: %w", err)
	}
	return map[string]any{
		"ok":               resp.RelaysSucceeded > 0,
		"device_id":        dev.ID,
		"device_name":      dev.Name,
		"mac_address":      resp.MACAddress,
		"relays_tried":     resp.RelaysTried,
		"relays_succeeded": resp.RelaysSucceeded,
		"results":          resp.Results,
	}, nil
}

func (b *LiveBackend) ListSessions() []SessionSummary {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	out := make([]SessionSummary, 0, len(b.sessions))
	for _, s := range b.sessions {
		s.mu.Lock()
		summary := SessionSummary{
			SessionID:   s.id,
			DeviceID:    s.device.ID,
			DeviceName:  s.device.Name,
			Platform:    s.device.Platform,
			Kind:        s.kind,
			Transport:   s.transport,
			Connected:   !s.closed.Load(),
			ViewOnly:    s.viewOnly,
			Permissions: s.permissions,
			Monitors:    append([]protocol.MonitorInfo(nil), s.monitors...),
			IdleSeconds: int64(now.Sub(s.lastActive).Seconds()),
			ConnectedAt: s.connectedAt,
		}
		s.mu.Unlock()
		out = append(out, summary)
	}
	return out
}

func (b *LiveBackend) resolveTargetDevice(ctx context.Context, deviceID, deviceName string) (client.Device, error) {
	devices, err := b.auth.Client().ListDevices(ctx)
	if err != nil {
		return client.Device{}, fmt.Errorf("list devices: %w", err)
	}
	idKey := strings.TrimSpace(deviceID)
	nameKey := strings.TrimSpace(deviceName)
	if idKey == "" && nameKey == "" {
		return client.Device{}, errors.New("either device_id or device_name is required")
	}
	if idKey != "" {
		normCode := strings.ReplaceAll(strings.ToUpper(idKey), "-", "")
		for _, d := range devices {
			if d.ID == idKey || (d.DeviceCode != "" && strings.ReplaceAll(strings.ToUpper(d.DeviceCode), "-", "") == normCode) {
				return d, nil
			}
		}
		return client.Device{}, fmt.Errorf("device %q not found", idKey)
	}
	var exact []client.Device
	var partial []client.Device
	lower := strings.ToLower(nameKey)
	for _, d := range devices {
		if strings.EqualFold(d.Role, "controller") {
			continue
		}
		if strings.EqualFold(d.Name, nameKey) {
			exact = append(exact, d)
		} else if strings.Contains(strings.ToLower(d.Name), lower) {
			partial = append(partial, d)
		}
	}
	if len(exact) == 1 {
		return exact[0], nil
	}
	if len(exact) > 1 {
		return client.Device{}, fmt.Errorf("multiple devices named %q; specify device_id instead", nameKey)
	}
	if len(partial) == 1 {
		return partial[0], nil
	}
	if len(partial) > 1 {
		return client.Device{}, fmt.Errorf("ambiguous device_name %q matched %d devices; specify device_id", nameKey, len(partial))
	}
	return client.Device{}, fmt.Errorf("no device matching %q found", nameKey)
}

func (b *LiveBackend) Connect(ctx context.Context, req ConnectRequest) (ConnectResponse, error) {
	user, err := b.auth.EnsureAuthenticated(ctx)
	if err != nil {
		return ConnectResponse{}, err
	}
	localID, id, err := b.auth.EnsureControllerDevice(ctx)
	if err != nil {
		return ConnectResponse{}, err
	}
	dev, err := b.resolveTargetDevice(ctx, req.DeviceID, req.DeviceName)
	if err != nil {
		return ConnectResponse{}, err
	}
	if !b.deviceAllowed(dev) {
		return ConnectResponse{}, fmt.Errorf("device %q (%s) is blocked by --allow-devices policy", dev.Name, dev.ID)
	}
	if !b.cfg.AllowSelf {
		if localHostID := b.auth.LocalHostDeviceID(); localHostID != "" && localHostID == dev.ID {
			return ConnectResponse{}, errors.New("refusing to control the local host machine from MCP (prevents GUI feedback loops). Pass --allow-self if intentionally testing locally.")
		}
	}
	if !dev.Online {
		return ConnectResponse{}, fmt.Errorf("device %q (%s) is offline; call deskpeer_wake_device first if it supports Wake-on-LAN", dev.Name, dev.ID)
	}

	kind := protocol.NormalizeSessionKind(req.Kind)
	timeout := time.Duration(req.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 35 * time.Second
	} else if timeout > 120*time.Second {
		timeout = 120 * time.Second
	}
	dialCtx, dialCancel := context.WithTimeout(ctx, timeout)
	defer dialCancel()

	creds, err := b.auth.Client().ICE(dialCtx)
	if err != nil {
		return ConnectResponse{}, fmt.Errorf("fetch ICE credentials: %w", err)
	}
	creds = client.OverrideTurnIP(creds, os.Getenv("DESKPEER_TURN_IP"))
	creds = client.RepairFakeTurnDNS(creds)

	var localNAT natprobe.Result
	if !req.ForceRelay {
		localNAT = natprobe.Default().WaitOrCached(dialCtx, creds.URLs, 1000*time.Millisecond)
	}

	ws, err := b.auth.Client().DialSignal(dialCtx)
	if err != nil {
		return ConnectResponse{}, fmt.Errorf("dial signaling: %w", err)
	}

	hostName, _ := os.Hostname()
	if strings.TrimSpace(hostName) == "" {
		hostName = "DeskPeer MCP"
	} else {
		hostName = "DeskPeer MCP (" + hostName + ")"
	}
	hello, err := protocol.NewEnvelope(protocol.TypeClientHello, "", localID, "", protocol.ClientHelloPayload{
		Platform:     runtime.GOOS,
		DeviceName:   hostName,
		AppVersion:   buildinfo.NormalizeVersion(b.cfg.Version),
		Capabilities: []string{"screen", "input", "clipboard", "files", protocol.CapabilityShell, protocol.CapabilityFiles, protocol.CapabilityAgentCLI},
	})
	if err != nil || ws.Send(dialCtx, hello) != nil {
		_ = ws.Close()
		return ConnectResponse{}, fmt.Errorf("send signaling hello: %w", err)
	}

	peer, err := session.NewWithOptions(creds, session.Options{
		ForceRelay:   req.ForceRelay,
		P2POnly:      false,
		Logger:       b.log,
		LocalNATType: localNAT.Type,
	})
	if err != nil {
		_ = ws.Close()
		return ConnectResponse{}, fmt.Errorf("create WebRTC peer: %w", err)
	}
	channels, err := peer.OpenChannels()
	if err != nil {
		_ = peer.Close()
		_ = ws.Close()
		return ConnectResponse{}, fmt.Errorf("open data channels: %w", err)
	}

	sessCtx, sessCancel := context.WithCancel(context.Background())
	s := &mcpSession{
		id:             protocol.NewID(),
		device:         dev,
		kind:           kind,
		viewOnly:       req.ViewOnly || b.cfg.ReadOnly,
		connectedAt:    time.Now(),
		lastActive:     time.Now(),
		peer:           peer,
		channels:       *channels,
		ws:             ws,
		ctx:            sessCtx,
		cancel:         sessCancel,
		clipAppliedCh:  make(map[string]chan bool),
		shotWaiters:    make(map[string]chan screenshotOutcome),
		shotAssemblies: make(map[string]*screenshotAssembly),
		fsWaiters:      make(map[string]chan filetransfer.FSMessage),
		fsHelloCh:      make(chan struct{}),
		fileDoneCh:     make(map[string]chan filetransfer.Event),
		termReadyCh:    make(chan struct{}),
		termNotifyCh:   make(chan struct{}, 1),
	}

	readyCh := make(chan struct{})
	var readyOnce sync.Once
	markReady := func() { readyOnce.Do(func() { close(readyCh) }) }
	s.bindDataChannels(markReady)

	// Build E2EE session request payload respecting trusted / unattended PIN / attended consent.
	perms := protocol.AllPermissions()
	if s.viewOnly {
		perms.Mouse = false
		perms.Keyboard = false
		perms.Clipboard = true
		perms.ClipboardFiles = false
		perms.Files = true
		perms.AudioSystem = false
		perms.AudioMic = false
		perms.Terminal = false
	}
	if kind == protocol.SessionKindShell {
		perms = protocol.Permissions{Terminal: !s.viewOnly}
	} else if kind == protocol.SessionKindFiles {
		perms = protocol.Permissions{Files: true}
	} else if kind == protocol.SessionKindAgent {
		perms = protocol.Permissions{Terminal: true}
	}

	reqPayload := protocol.SessionRequestPayload{
		Mode:                 protocol.SessionModeAttended,
		SessionKind:          kind,
		Capabilities:         []string{"screen", "input", "clipboard", "files", protocol.CapabilityShell, protocol.CapabilityFiles, protocol.CapabilityAgentCLI},
		RequestedPermissions: &perms,
		ControllerName:       hostName,
		ControllerOS:         runtime.GOOS,
		ControllerEmail:      user.Email,
		InitialCwd:           strings.TrimSpace(req.InitialCwd),
		Transport:            protocol.SessionTransportP2P,
	}
	if req.ForceRelay {
		reqPayload.Transport = protocol.SessionTransportTURN
	}
	if localNAT.Type != "" && localNAT.Type != natprobe.TypeUnknown {
		reqPayload.NATType = localNAT.Type
		reqPayload.NATPortStep = localNAT.PortStep
	}
	trusted := !dev.IsExternal() || dev.IsTrustedExternal()
	if trusted {
		reqPayload.Mode = protocol.SessionModeTrusted
	}
	if pin := unattended.NormalizePIN(req.PIN); pin != "" {
		if err := unattended.ValidatePIN(pin); err != nil {
			s.close()
			return ConnectResponse{}, fmt.Errorf("invalid unattended PIN: %w", err)
		}
		if dev.PublicKey == "" {
			s.close()
			return ConnectResponse{}, errors.New("target device has no encryption key")
		}
		enc, err := securemsg.Encrypt(dev.PublicKey, []byte(pin), securemsg.SessionContext(s.id, localID, dev.ID))
		if err != nil {
			s.close()
			return ConnectResponse{}, fmt.Errorf("encrypt PIN: %w", err)
		}
		reqPayload.Mode = protocol.SessionModeUnattended
		reqPayload.Unattended = enc
	}

	// Wire ICE trickle.
	var iceMu sync.Mutex
	offerSent := false
	remoteSet := false
	var pendingLocal []webrtc.ICECandidateInit
	var pendingRemote []webrtc.ICECandidateInit
	sendLocalICE := func(init webrtc.ICECandidateInit) {
		if strings.TrimSpace(init.Candidate) == "" {
			return
		}
		idx := uint16(0)
		if init.SDPMLineIndex != nil {
			idx = *init.SDPMLineIndex
		}
		mid := ""
		if init.SDPMid != nil {
			mid = *init.SDPMid
		}
		env, envErr := protocol.NewEnvelope(protocol.TypeSignalICE, s.id, localID, dev.ID, protocol.ICEPayload{
			Candidate:     init.Candidate,
			SDPMid:        mid,
			SDPMLineIndex: idx,
		})
		if envErr == nil {
			_ = ws.Send(sessCtx, env)
		}
	}
	peer.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c == nil {
			return
		}
		init := c.ToJSON()
		iceMu.Lock()
		if !offerSent {
			pendingLocal = append(pendingLocal, init)
			iceMu.Unlock()
			return
		}
		iceMu.Unlock()
		sendLocalICE(init)
	})
	peer.OnExtraICECandidate(func(init webrtc.ICECandidateInit) {
		iceMu.Lock()
		if !offerSent {
			pendingLocal = append(pendingLocal, init)
			iceMu.Unlock()
			return
		}
		iceMu.Unlock()
		sendLocalICE(init)
	})

	peer.OnConnectionStateChange(func(st webrtc.PeerConnectionState) {
		if st == webrtc.PeerConnectionStateConnected {
			go func() {
				for i := 0; i < 6; i++ {
					if pair, pErr := peer.SelectedCandidatePair(); pErr == nil && pair != nil && pair.Local != nil && pair.Remote != nil {
						lbl := "P2P"
						if pair.Local.Typ == webrtc.ICECandidateTypeRelay || pair.Remote.Typ == webrtc.ICECandidateTypeRelay {
							lbl = "TURN"
						}
						s.mu.Lock()
						s.transport = lbl
						s.mu.Unlock()
						return
					}
					time.Sleep(150 * time.Millisecond)
				}
			}()
		} else if st == webrtc.PeerConnectionStateFailed || st == webrtc.PeerConnectionStateClosed {
			b.removeSession(s.id)
			s.close()
		}
	})

	reqEnv, err := protocol.NewEnvelope(protocol.TypeSessionRequest, s.id, localID, dev.ID, reqPayload)
	if err != nil {
		s.close()
		return ConnectResponse{}, err
	}
	if err := ws.Send(dialCtx, reqEnv); err != nil {
		s.close()
		return ConnectResponse{}, fmt.Errorf("send session request: %w", err)
	}

	sigErrCh := make(chan error, 1)
	go func() {
		for {
			env, rErr := ws.Receive(sessCtx)
			if rErr != nil {
				select {
				case sigErrCh <- rErr:
				default:
				}
				return
			}
			if env.SessionID != "" && env.SessionID != s.id {
				continue
			}
			switch env.Type {
			case protocol.TypeSessionAccept:
				var accept protocol.SessionAcceptPayload
				if err := env.DecodePayload(&accept); err != nil {
					sigErrCh <- err
					return
				}
				if !accept.Accepted {
					reason := strings.TrimSpace(accept.Reason)
					if reason == "" {
						reason = "remote device rejected session request"
					}
					sigErrCh <- errors.New(reason)
					return
				}
				if accept.NATType != "" {
					peer.SetPeerNAT(accept.NATType, accept.NATPortStep)
				}
				offerCtx, offerCancel := context.WithTimeout(sessCtx, 15*time.Second)
				offer, offerErr := peer.CreateOffer(offerCtx)
				offerCancel()
				if offerErr != nil {
					sigErrCh <- offerErr
					return
				}
				sigPl := protocol.SignalPayload{Type: "offer", SDP: offer.SDP}
				sig, sigErr := securemsg.SignSDPFingerprint(id, s.id, localID, dev.ID, "offer", offer.SDP)
				if sigErr != nil {
					sigErrCh <- sigErr
					return
				}
				sigPl.FingerprintSignature = sig
				offerEnv, envErr := protocol.NewEnvelope(protocol.TypeSignalOffer, s.id, localID, dev.ID, sigPl)
				if envErr != nil || ws.Send(sessCtx, offerEnv) != nil {
					sigErrCh <- errors.New("send offer failed")
					return
				}
				iceMu.Lock()
				offerSent = true
				queued := pendingLocal
				pendingLocal = nil
				iceMu.Unlock()
				for _, c := range queued {
					sendLocalICE(c)
				}
			case protocol.TypeSessionReject:
				var rej protocol.SessionAcceptPayload
				_ = env.DecodePayload(&rej)
				reason := strings.TrimSpace(rej.Reason)
				if reason == "" {
					reason = "remote device declined connection"
				}
				sigErrCh <- errors.New(reason)
				return
			case protocol.TypeSignalAnswer:
				var ans protocol.SignalPayload
				if err := env.DecodePayload(&ans); err != nil {
					sigErrCh <- err
					return
				}
				if securemsg.HasEd25519PublicKey(dev.PublicKey) {
					if err := securemsg.VerifySDPFingerprint(dev.PublicKey, s.id, dev.ID, localID, "answer", ans.SDP, ans.FingerprintSignature); err != nil {
						sigErrCh <- fmt.Errorf("verify remote DTLS fingerprint failed: %w", err)
						return
					}
				}
				if err := peer.SetAnswer(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: ans.SDP}); err != nil {
					sigErrCh <- err
					return
				}
				iceMu.Lock()
				remoteSet = true
				queued := pendingRemote
				pendingRemote = nil
				iceMu.Unlock()
				for _, c := range queued {
					_ = peer.AddICECandidate(c)
				}
			case protocol.TypeSignalICE:
				var icePl protocol.ICEPayload
				if err := env.DecodePayload(&icePl); err != nil || strings.TrimSpace(icePl.Candidate) == "" {
					continue
				}
				idx := icePl.SDPMLineIndex
				init := webrtc.ICECandidateInit{Candidate: icePl.Candidate, SDPMLineIndex: &idx}
				if icePl.SDPMid != "" {
					mid := icePl.SDPMid
					init.SDPMid = &mid
				}
				iceMu.Lock()
				if !remoteSet {
					pendingRemote = append(pendingRemote, init)
					iceMu.Unlock()
					continue
				}
				iceMu.Unlock()
				_ = peer.AddICECandidate(init)
			case protocol.TypeError:
				var ep protocol.ErrorPayload
				_ = env.DecodePayload(&ep)
				if ep.Message != "" {
					sigErrCh <- errors.New(ep.Message)
					return
				}
			case protocol.TypeSessionEnd:
				var ep protocol.SessionEndPayload
				_ = env.DecodePayload(&ep)
				if !strings.EqualFold(ep.Reason, protocol.SessionEndReasonSignalingDropped) {
					sigErrCh <- fmt.Errorf("session ended: %s", ep.Reason)
					return
				}
			}
		}
	}()

	select {
	case <-readyCh:
	case sigErr := <-sigErrCh:
		s.close()
		return ConnectResponse{}, sigErr
	case <-dialCtx.Done():
		s.close()
		return ConnectResponse{}, fmt.Errorf("connect timed out after %s (check remote approval or network)", timeout)
	}

	// Brief settle window to collect initial monitors/permissions pushes from host.
	select {
	case <-time.After(250 * time.Millisecond):
	case <-dialCtx.Done():
	}

	b.mu.Lock()
	b.sessions[s.id] = s
	b.mu.Unlock()

	s.mu.Lock()
	resp := ConnectResponse{
		SessionID:   s.id,
		DeviceID:    dev.ID,
		DeviceName:  dev.Name,
		Platform:    dev.Platform,
		Kind:        s.kind,
		Transport:   s.transport,
		Permissions: s.permissions,
		Monitors:    append([]protocol.MonitorInfo(nil), s.monitors...),
	}
	s.mu.Unlock()
	if resp.Transport == "" {
		resp.Transport = "P2P"
	}
	return resp, nil
}

func (b *LiveBackend) Disconnect(sessionID string) error {
	s, err := b.getSession(sessionID)
	if err != nil {
		return err
	}
	b.removeSession(s.id)
	s.close()
	return nil
}

func (b *LiveBackend) removeSession(sessionID string) {
	b.mu.Lock()
	delete(b.sessions, sessionID)
	b.mu.Unlock()
}

func (b *LiveBackend) getSession(sessionID string) (*mcpSession, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil, errors.New("session_id is required")
	}
	b.mu.Lock()
	s := b.sessions[sessionID]
	b.mu.Unlock()
	if s == nil || s.closed.Load() {
		return nil, fmt.Errorf("session %q is not connected; call deskpeer_connect first", sessionID)
	}
	s.touch()
	return s, nil
}

func (s *mcpSession) touch() {
	s.mu.Lock()
	s.lastActive = time.Now()
	s.mu.Unlock()
}

func (s *mcpSession) close() {
	if !s.closed.CompareAndSwap(false, true) {
		return
	}
	if s.cancel != nil {
		s.cancel()
	}
	if s.ws != nil {
		_ = s.ws.Close()
	}
	if s.peer != nil {
		_ = s.peer.Close()
	}
	if s.fileRx != nil {
		_ = s.fileRx.Close()
	}
	if s.fileRxDir != "" {
		_ = os.RemoveAll(s.fileRxDir)
	}
}

func (s *mcpSession) bindDataChannels(markReady func()) {
	if s.channels.Control != nil {
		s.channels.Control.OnOpen(func() {
			if s.kind == protocol.SessionKindDesktop {
				// Stop continuous RTP video immediately so host wastes zero CPU/GPU;
				// deskpeer_screenshot captures crisp on-demand JPEG snapshots over Control!
				_ = session.SendControl(s.channels.Control, protocol.ControlMessage{
					Type:    protocol.ControlVideoStop,
					Message: "mcp headless snapshot mode",
				})
				markReady()
			}
		})
		s.channels.Control.OnMessage(func(msg webrtc.DataChannelMessage) {
			s.handleControlMessage(msg.Data)
		})
	}
	if s.channels.Clipboard != nil {
		s.channels.Clipboard.OnMessage(func(msg webrtc.DataChannelMessage) {
			s.handleClipboardMessage(msg.Data)
		})
	}
	if s.channels.FS != nil {
		s.channels.FS.OnOpen(func() {
			if s.kind == protocol.SessionKindFiles {
				markReady()
			}
		})
		s.channels.FS.OnMessage(func(msg webrtc.DataChannelMessage) {
			s.handleFSMessage(msg.Data)
		})
	}
	if s.channels.Files != nil {
		s.channels.Files.OnMessage(func(msg webrtc.DataChannelMessage) {
			s.handleFileTransferMessage(msg.Data)
		})
	}
	if s.channels.Terminal != nil {
		s.channels.Terminal.OnOpen(func() {
			if s.kind == protocol.SessionKindShell {
				markReady()
			}
		})
		s.channels.Terminal.OnMessage(func(msg webrtc.DataChannelMessage) {
			s.handleTerminalMessage(msg.Data)
		})
	}
	if s.channels.Agent != nil {
		s.channels.Agent.OnOpen(func() {
			if s.kind == protocol.SessionKindAgent {
				markReady()
			}
		})
		s.channels.Agent.OnMessage(func(msg webrtc.DataChannelMessage) {
			s.handleAgentMessage(msg.Data)
		})
	}
}

func (s *mcpSession) handleControlMessage(data []byte) {
	msg, err := session.DecodeControl(data)
	if err != nil {
		return
	}
	switch msg.Type {
	case protocol.ControlMonitors:
		s.mu.Lock()
		s.monitors = append([]protocol.MonitorInfo(nil), msg.Monitors...)
		s.mu.Unlock()
	case protocol.ControlPermissions:
		if msg.Permissions != nil {
			s.mu.Lock()
			s.permissions = *msg.Permissions
			s.mu.Unlock()
		}
	case protocol.ControlClipboardApplied:
		if msg.ClipboardHash != "" {
			s.mu.Lock()
			ch := s.clipAppliedCh[msg.ClipboardHash]
			delete(s.clipAppliedCh, msg.ClipboardHash)
			s.mu.Unlock()
			if ch != nil {
				ok := msg.Enabled == nil || *msg.Enabled
				select {
				case ch <- ok:
				default:
				}
			}
		}
	case protocol.ControlScreenshotError:
		s.mu.Lock()
		waiter := s.shotWaiters[msg.RequestID]
		delete(s.shotWaiters, msg.RequestID)
		delete(s.shotAssemblies, msg.RequestID)
		s.mu.Unlock()
		if waiter != nil {
			errText := strings.TrimSpace(msg.Message)
			if errText == "" {
				errText = "remote screenshot failed"
			}
			select {
			case waiter <- screenshotOutcome{err: errors.New(errText)}:
			default:
			}
		}
	case protocol.ControlScreenshotChunk:
		if strings.TrimSpace(msg.RequestID) == "" {
			return
		}
		raw, decErr := base64.StdEncoding.DecodeString(msg.Data)
		if decErr != nil {
			return
		}
		chunkCnt := msg.ChunkCnt
		if chunkCnt <= 0 {
			chunkCnt = 1
		}
		s.mu.Lock()
		waiter := s.shotWaiters[msg.RequestID]
		if waiter == nil {
			// Request already timed out or was cancelled; drop late chunk to prevent memory leaks.
			delete(s.shotAssemblies, msg.RequestID)
			s.mu.Unlock()
			return
		}
		if chunkCnt > maxScreenshotChunks || msg.ChunkIdx < 0 || msg.ChunkIdx >= chunkCnt || (msg.Total > maxScreenshotBytes) {
			delete(s.shotWaiters, msg.RequestID)
			delete(s.shotAssemblies, msg.RequestID)
			s.mu.Unlock()
			select {
			case waiter <- screenshotOutcome{err: errors.New("remote screenshot chunk bounds exceeded safety limits")}:
			default:
			}
			return
		}
		asm := s.shotAssemblies[msg.RequestID]
		if asm == nil {
			asm = &screenshotAssembly{
				reqID:     msg.RequestID,
				monitorID: msg.MonitorID,
				width:     msg.Width,
				height:    msg.Height,
				mimeType:  msg.MimeType,
				total:     msg.Total,
				chunkCnt:  chunkCnt,
				chunks:    make(map[int][]byte, chunkCnt),
			}
			s.shotAssemblies[msg.RequestID] = asm
		}
		if len(msg.Monitors) > 0 {
			asm.monitors = append([]protocol.MonitorInfo(nil), msg.Monitors...)
			s.monitors = append([]protocol.MonitorInfo(nil), msg.Monitors...)
		}
		if prev, exists := asm.chunks[msg.ChunkIdx]; exists {
			asm.receivedBytes -= len(prev)
		}
		asm.receivedBytes += len(raw)
		if asm.receivedBytes > maxScreenshotBytes {
			delete(s.shotWaiters, msg.RequestID)
			delete(s.shotAssemblies, msg.RequestID)
			s.mu.Unlock()
			select {
			case waiter <- screenshotOutcome{err: errors.New("remote screenshot exceeded 8 MiB maximum size")}:
			default:
			}
			return
		}
		asm.chunks[msg.ChunkIdx] = raw
		complete := len(asm.chunks) >= asm.chunkCnt
		var outcome screenshotOutcome
		if complete {
			delete(s.shotAssemblies, msg.RequestID)
			delete(s.shotWaiters, msg.RequestID)
			merged := make([]byte, 0, asm.receivedBytes)
			for i := 0; i < asm.chunkCnt; i++ {
				merged = append(merged, asm.chunks[i]...)
			}
			if asm.width > 0 && asm.height > 0 {
				s.lastShotWidth = asm.width
				s.lastShotHeight = asm.height
			}
			mt := asm.mimeType
			if mt == "" {
				mt = "image/jpeg"
			}
			outcome = screenshotOutcome{
				resp: ScreenshotResponse{
					MimeType:  mt,
					Base64:    base64.StdEncoding.EncodeToString(merged),
					Width:     asm.width,
					Height:    asm.height,
					Bytes:     len(merged),
					MonitorID: asm.monitorID,
					Monitors:  asm.monitors,
				},
			}
		}
		s.mu.Unlock()
		if complete {
			select {
			case waiter <- outcome:
			default:
			}
		}
	}
}

func (s *mcpSession) handleClipboardMessage(data []byte) {
	rawKind, payload, ok := s.clipChunks.Add(data, clipboard.MaxBytes)
	if !ok {
		return
	}
	if clipboard.Kind(rawKind) == clipboard.KindText {
		s.mu.Lock()
		s.lastClipText = string(payload)
		s.lastClipAt = time.Now()
		s.mu.Unlock()
	}
}

func (s *mcpSession) handleFSMessage(data []byte) {
	msg, err := filetransfer.DecodeFSMessage(data)
	if err != nil {
		return
	}
	if msg.Type == filetransfer.FSMsgHello {
		s.mu.Lock()
		cp := msg
		s.fsHello = &cp
		s.mu.Unlock()
		s.fsHelloOnce.Do(func() { close(s.fsHelloCh) })
		return
	}
	if msg.Type == filetransfer.FSMsgList && msg.ChunkCnt > 1 {
		entries, done := s.fsAssembler.Add(msg)
		if !done {
			return
		}
		msg.Entries = entries
	}
	if msg.RequestID != "" {
		s.mu.Lock()
		ch := s.fsWaiters[msg.RequestID]
		delete(s.fsWaiters, msg.RequestID)
		s.mu.Unlock()
		if ch != nil {
			select {
			case ch <- msg:
			default:
			}
		}
	}
}

func (s *mcpSession) handleFileTransferMessage(data []byte) {
	s.mu.Lock()
	rx := s.fileRx
	s.mu.Unlock()
	if rx == nil {
		return
	}
	ev, err := rx.Handle(data)
	if err != nil {
		return
	}
	if ev.Type == "complete" || ev.Type == "cancel" {
		s.mu.Lock()
		ch := s.fileDoneCh[ev.Manifest.TransferID]
		if ch == nil && len(s.fileDoneCh) == 1 {
			for k, v := range s.fileDoneCh {
				ch = v
				delete(s.fileDoneCh, k)
				break
			}
		} else if ch != nil {
			delete(s.fileDoneCh, ev.Manifest.TransferID)
		}
		s.mu.Unlock()
		if ch != nil {
			select {
			case ch <- ev:
			default:
			}
		}
	}
}

func (s *mcpSession) handleTerminalMessage(data []byte) {
	var msg protocol.TerminalMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		return
	}
	switch msg.Type {
	case protocol.TerminalMsgShells:
		s.termMu.Lock()
		s.termShells = append([]protocol.ShellProfile(nil), msg.Shells...)
		s.termMu.Unlock()
	case protocol.TerminalMsgReady:
		s.termMu.Lock()
		s.termReady = true
		s.termLastErr = ""
		if strings.TrimSpace(msg.ShellID) != "" {
			s.termActiveShell = strings.TrimSpace(msg.ShellID)
		} else if strings.TrimSpace(msg.Shell) != "" {
			s.termActiveShell = strings.TrimSpace(msg.Shell)
		}
		ch := s.termReadyCh
		s.termReadyCh = nil
		s.termMu.Unlock()
		if ch != nil {
			close(ch)
		}
	case protocol.TerminalMsgOutput:
		if raw, err := protocol.DecodeTerminalData(msg.Data); err == nil && len(raw) > 0 {
			s.termMu.Lock()
			s.termOutput.Write(raw)
			s.termMu.Unlock()
			select {
			case s.termNotifyCh <- struct{}{}:
			default:
			}
		}
	case protocol.TerminalMsgExit:
		s.termMu.Lock()
		s.termReady = false
		s.termExitCode = msg.Code
		s.termLastErr = fmt.Sprintf("remote shell exited (code %d)", msg.Code)
		ch := s.termReadyCh
		s.termReadyCh = nil
		s.termMu.Unlock()
		if ch != nil {
			close(ch)
		}
		select {
		case s.termNotifyCh <- struct{}{}:
		default:
		}
	case protocol.TerminalMsgError:
		s.termMu.Lock()
		s.termReady = false
		errText := strings.TrimSpace(msg.Error)
		if errText == "" {
			errText = "remote shell error"
		}
		s.termLastErr = errText
		ch := s.termReadyCh
		s.termReadyCh = nil
		s.termMu.Unlock()
		if ch != nil {
			close(ch)
		}
		select {
		case s.termNotifyCh <- struct{}{}:
		default:
		}
	}
}

func (s *mcpSession) handleAgentMessage(data []byte) {
	var msg protocol.AgentMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		return
	}
	switch msg.Type {
	case protocol.AgentMsgCatalog:
		if msg.Catalog != nil {
			cp := *msg.Catalog
			s.agentMu.Lock()
			s.agentCatalog = &cp
			waiters := s.agentCatWaiter
			s.agentCatWaiter = nil
			s.agentMu.Unlock()
			for _, ch := range waiters {
				select {
				case ch <- &cp:
				default:
				}
			}
		}
	case protocol.AgentMsgEvent:
		if msg.Event == nil {
			return
		}
		s.agentMu.Lock()
		col := s.agentRunActive
		if col == nil || (col.runID != "" && msg.RunID != "" && col.runID != msg.RunID) {
			s.agentMu.Unlock()
			return
		}
		ev := msg.Event
		if msg.ConversationID != "" {
			col.remoteSessionID = msg.ConversationID
		}
		if ev.ConversationID != "" {
			col.remoteSessionID = ev.ConversationID
		}
		switch ev.Kind {
		case protocol.AgentEventTextDelta:
			col.text.WriteString(ev.Text)
		case protocol.AgentEventThinkingDelta:
			col.thinking.WriteString(ev.Text)
		case protocol.AgentEventToolStart, protocol.AgentEventToolEnd:
			if ev.ToolName != "" {
				col.tools = append(col.tools, map[string]any{
					"kind":    ev.Kind,
					"name":    ev.ToolName,
					"status":  ev.Status,
					"summary": truncateText(ev.ToolSummary, 400),
					"output":  truncateText(ev.ToolOutput, 800),
				})
			}
		case protocol.AgentEventStatus:
			col.statusMsg = ev.Text
		case protocol.AgentEventTurnDone:
			outcome := agentRunOutcome{
				remoteSessionID: col.remoteSessionID,
				text:            col.text.String(),
				thinking:        col.thinking.String(),
				tools:           col.tools,
				exitCode:        ev.ExitCode,
			}
			s.agentRunActive = nil
			s.agentMu.Unlock()
			select {
			case col.doneCh <- outcome:
			default:
			}
			return
		case protocol.AgentEventError:
			outcome := agentRunOutcome{
				remoteSessionID: col.remoteSessionID,
				text:            col.text.String(),
				tools:           col.tools,
				errMsg:          firstNonEmpty(ev.Error, ev.Text, "remote agent error"),
			}
			s.agentRunActive = nil
			s.agentMu.Unlock()
			select {
			case col.doneCh <- outcome:
			default:
			}
			return
		}
		s.agentMu.Unlock()
	case protocol.AgentMsgError:
		s.agentMu.Lock()
		col := s.agentRunActive
		if col != nil && (msg.RunID == "" || col.runID == msg.RunID) {
			s.agentRunActive = nil
			s.agentMu.Unlock()
			select {
			case col.doneCh <- agentRunOutcome{errMsg: firstNonEmpty(msg.Error, msg.Message, "remote agent error")}:
			default:
			}
			return
		}
		s.agentMu.Unlock()
	}
}

func truncateText(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "…"
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

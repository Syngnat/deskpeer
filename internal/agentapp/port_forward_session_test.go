package agentapp

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/consent"
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/identity"
	"syngnat.top/deskpeer/internal/portforward"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/unattended"
)

func TestPortForwardApprovalPermissionsAndHostPolicy(t *testing.T) {
	dir := t.TempDir()
	target, err := identity.LoadOrCreate(filepath.Join(dir, "id.json"))
	if err != nil {
		t.Fatal(err)
	}
	target.DeviceID = "dev-target"
	policyPath := filepath.Join(dir, "host-policy.json")

	newTestAgent := func() (*agent, func() (protocol.Envelope, protocol.SessionAcceptPayload), func()) {
		serverConn, signalConn, closeSrv := newTestSignalPair(t)
		a := &agent{
			identity:       target,
			hostPolicyPath: policyPath,
			gate:           unattended.NewGate(),
			pending:        make(map[string]*pendingApproval),
			log:            slog.New(slog.NewTextHandler(io.Discard, nil)),
		}
		a.setSignalConn(signalConn)
		readReply := func() (protocol.Envelope, protocol.SessionAcceptPayload) {
			env := readAgentReplyEnvelope(t, serverConn)
			var payload protocol.SessionAcceptPayload
			_ = env.DecodePayload(&payload)
			return env, payload
		}
		return a, readReply, closeSrv
	}

	// 1. Same-account trusted standalone port_forward accepts headless with PortForwardOnlyPermissions.
	a, readReply, closeSrv := newTestAgent()
	defer closeSrv()
	env, err := protocol.NewEnvelope(protocol.TypeSessionRequest, "sess-pf-trusted", "ctrl-1", "dev-target", protocol.SessionRequestPayload{
		Mode:        protocol.SessionModeTrusted,
		SessionKind: protocol.SessionKindPortForward,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.acceptTrustedRequestWithPayload(env, protocol.SessionModeTrusted, protocol.SessionRequestPayload{
		Mode:        protocol.SessionModeTrusted,
		SessionKind: protocol.SessionKindPortForward,
	}); err != nil {
		t.Fatalf("acceptTrustedRequestWithPayload(port_forward): %v", err)
	}
	reply, accept := readReply()
	if reply.Type != protocol.TypeSessionAccept || !accept.Accepted || !accept.Headless || accept.SessionKind != protocol.SessionKindPortForward || len(accept.VideoCodecs) != 0 {
		t.Fatalf("accept = (%s, %+v), want port_forward headless with no video codecs", reply.Type, accept)
	}
	if !slices.Contains(accept.Capabilities, protocol.CapabilityPortForward) {
		t.Fatalf("accept capabilities missing %q: %v", protocol.CapabilityPortForward, accept.Capabilities)
	}
	kind, perms, ok := a.peekPendingForOffer("sess-pf-trusted", "ctrl-1")
	if !ok || kind != protocol.SessionKindPortForward || perms != protocol.PortForwardOnlyPermissions() {
		t.Fatalf("pending = (%q, %+v, %v), want port_forward/PortForwardOnlyPermissions", kind, perms, ok)
	}

	// 2. Same-account trusted desktop session grants PortForward: true (enabling connection reuse).
	deskEnv, _ := protocol.NewEnvelope(protocol.TypeSessionRequest, "sess-desk-owner", "ctrl-1", "dev-target", protocol.SessionRequestPayload{
		Mode:        protocol.SessionModeTrusted,
		SessionKind: protocol.SessionKindDesktop,
	})
	if err := a.acceptTrustedRequestWithPayload(deskEnv, protocol.SessionModeTrusted, protocol.SessionRequestPayload{
		Mode:        protocol.SessionModeTrusted,
		SessionKind: protocol.SessionKindDesktop,
	}); err != nil {
		t.Fatalf("acceptTrustedRequestWithPayload(desktop): %v", err)
	}
	_, _ = readReply()
	_, deskPerms, ok := a.peekPendingForOffer("sess-desk-owner", "ctrl-1")
	if !ok || !deskPerms.PortForward {
		t.Fatalf("same-account trusted desktop session should grant PortForward=true, got %+v", deskPerms)
	}

	// 3. External grant trusted desktop session does NOT grant PortForward by default,
	//    and external trusted standalone port_forward is rejected.
	extDeskEnv, _ := protocol.NewEnvelope(protocol.TypeSessionRequest, "sess-desk-ext", "ctrl-ext", "dev-target", protocol.SessionRequestPayload{
		Mode:          protocol.SessionModeTrusted,
		SessionKind:   protocol.SessionKindDesktop,
		ExternalGrant: true,
	})
	if err := a.acceptTrustedRequestWithPayload(extDeskEnv, protocol.SessionModeTrusted, protocol.SessionRequestPayload{
		Mode:          protocol.SessionModeTrusted,
		SessionKind:   protocol.SessionKindDesktop,
		ExternalGrant: true,
	}); err != nil {
		t.Fatalf("acceptTrustedRequestWithPayload(ext desktop): %v", err)
	}
	_, _ = readReply()
	_, extDeskPerms, ok := a.peekPendingForOffer("sess-desk-ext", "ctrl-ext")
	if !ok || extDeskPerms.PortForward {
		t.Fatalf("external trusted desktop session must NOT grant PortForward by default, got %+v", extDeskPerms)
	}

	extPFEnv, _ := protocol.NewEnvelope(protocol.TypeSessionRequest, "sess-pf-ext", "ctrl-ext", "dev-target", protocol.SessionRequestPayload{
		Mode:          protocol.SessionModeTrusted,
		SessionKind:   protocol.SessionKindPortForward,
		ExternalGrant: true,
	})
	if err := a.acceptTrustedRequestWithPayload(extPFEnv, protocol.SessionModeTrusted, protocol.SessionRequestPayload{
		Mode:          protocol.SessionModeTrusted,
		SessionKind:   protocol.SessionKindPortForward,
		ExternalGrant: true,
	}); err == nil {
		t.Fatal("expected external trusted standalone port_forward to be rejected")
	}
	rejEnv, _ := readReply()
	if rejEnv.Type != protocol.TypeSessionReject {
		t.Fatalf("expected TypeSessionReject for external trusted port_forward, got %s", rejEnv.Type)
	}

	// 4. Host policy PortForwardEnabled=false rejects standalone port_forward and disables mux policy.
	hp := hostsession.DefaultPolicy()
	hp.SetPortForwardEnabled(false)
	hp.PortForwardLoopbackOnly = true
	if err := hostsession.SavePolicy(policyPath, hp); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(a.agentHelloCapabilities([]string{"screen"}), protocol.CapabilityPortForward) {
		t.Fatal("agentHelloCapabilities must omit port_forward when disabled in host policy")
	}
	disEnv, _ := protocol.NewEnvelope(protocol.TypeSessionRequest, "sess-pf-disabled", "ctrl-1", "dev-target", protocol.SessionRequestPayload{
		Mode:        protocol.SessionModeTrusted,
		SessionKind: protocol.SessionKindPortForward,
	})
	if err := a.acceptTrustedRequestWithPayload(disEnv, protocol.SessionModeTrusted, protocol.SessionRequestPayload{
		Mode:        protocol.SessionModeTrusted,
		SessionKind: protocol.SessionKindPortForward,
	}); err == nil {
		t.Fatal("expected rejection when host policy disables port forwarding")
	}
	rejDis, _ := readReply()
	if rejDis.Type != protocol.TypeSessionReject {
		t.Fatalf("expected TypeSessionReject when host policy disables port forwarding, got %s", rejDis.Type)
	}

	// 5. Re-enable with LoopbackOnly=true -> currentPortForwardHostPolicy reflects LoopbackOnly & blocks ReverseLAN.
	hp.SetPortForwardEnabled(true)
	hp.PortForwardLoopbackOnly = true
	if err := hostsession.SavePolicy(policyPath, hp); err != nil {
		t.Fatal(err)
	}
	ownerLS := &liveSession{
		agent:           a,
		id:              "ls-owner",
		controllerID:    "ctrl-1",
		trusted:         true,
		portForwardOnly: true,
		permissions:     protocol.PortForwardOnlyPermissions(),
	}
	pol := ownerLS.currentPortForwardHostPolicy()
	if !pol.Enabled || !pol.LoopbackOnly || pol.AllowReverseLAN {
		t.Fatalf("unexpected loopback-only host policy: %+v", pol)
	}

	// 6. portForwardOnly session blocks input & coexists with a graphical desktop session.
	if ownerLS.inputPermitted("mouse") || ownerLS.inputPermitted("key") {
		t.Fatal("portForwardOnly session must block mouse/keyboard input")
	}
	desktopLS := &liveSession{
		agent:       a,
		id:          "ls-desk",
		permissions: protocol.AllPermissions(),
	}
	if _, err := a.registerLiveSession(desktopLS); err != nil {
		t.Fatalf("register desktop: %v", err)
	}
	replaced, err := a.registerLiveSession(ownerLS)
	if err != nil {
		t.Fatalf("register portForwardOnly alongside desktop: %v", err)
	}
	if replaced != nil {
		t.Fatalf("portForwardOnly session must not replace active desktop session, replaced=%s", replaced.id)
	}
	if isDesktopLiveSession(ownerLS) {
		t.Fatal("portForwardOnly session must not be classified as desktop session")
	}

	// 7. Approval command preserves PortForwardOnlyPermissions without Screen=true.
	cmdPath := filepath.Join(dir, "approval-cmd.json")
	if err := hostsession.RequestApprovalDecisionFull(cmdPath, "sess-pf-1", hostsession.ActionAllow, protocol.PortForwardOnlyPermissions(), true); err != nil {
		t.Fatal(err)
	}
	gotCmd, err := hostsession.LoadApprovalCommand(cmdPath)
	if err != nil {
		t.Fatal(err)
	}
	if gotCmd.Permissions != protocol.PortForwardOnlyPermissions() || gotCmd.TrustController {
		t.Fatalf("approval command = %+v, want PortForwardOnlyPermissions + TrustController=false", gotCmd)
	}
}

type pfCaptureTransport struct {
	mu   sync.Mutex
	sent [][]byte
	wake chan struct{}
}

func newPFCaptureTransport() *pfCaptureTransport {
	return &pfCaptureTransport{wake: make(chan struct{}, 1)}
}

func (t *pfCaptureTransport) Send(data []byte) error {
	cp := append([]byte(nil), data...)
	t.mu.Lock()
	t.sent = append(t.sent, cp)
	t.mu.Unlock()
	select {
	case t.wake <- struct{}{}:
	default:
	}
	return nil
}

func (t *pfCaptureTransport) BufferedAmount() uint64 { return 0 }
func (t *pfCaptureTransport) Ready() bool            { return true }

func (t *pfCaptureTransport) waitHello(tt *testing.T, match func(portforward.HostCapabilities) bool) portforward.HostCapabilities {
	tt.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		t.mu.Lock()
		frames := append([][]byte(nil), t.sent...)
		t.mu.Unlock()
		for _, raw := range frames {
			frameType, _, payload, err := portforward.DecodeFrame(raw)
			if err != nil || frameType != portforward.FrameControl {
				continue
			}
			msg, err := portforward.DecodeControlPayload(payload)
			if err != nil || msg.Type != portforward.CtrlHello || msg.Caps == nil {
				continue
			}
			if match(*msg.Caps) {
				return *msg.Caps
			}
		}
		select {
		case <-t.wake:
		case <-timer.C:
			tt.Fatal("timed out waiting for host caps Hello")
		}
	}
}

func TestHostPolicyLoadFailureFailsClosed(t *testing.T) {
	dir := t.TempDir()
	target, err := identity.LoadOrCreate(filepath.Join(dir, "id.json"))
	if err != nil {
		t.Fatal(err)
	}
	target.DeviceID = "dev-failclosed"
	policyPath := filepath.Join(dir, "host-policy.json")
	if err := os.WriteFile(policyPath, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, signalConn, closeSrv := newTestSignalPair(t)
	defer closeSrv()
	a := &agent{
		identity:       target,
		hostPolicyPath: policyPath,
		gate:           unattended.NewGate(),
		pending:        make(map[string]*pendingApproval),
		log:            slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	a.setSignalConn(signalConn)

	policy := a.loadHostPolicySafe()
	if policy.EffectivePortForwardEnabled() || !policy.PortForwardLoopbackOnly {
		t.Fatalf("corrupt policy = %+v, want disabled + loopback-only", policy)
	}
	if slices.Contains(a.agentHelloCapabilities(nil), protocol.CapabilityPortForward) {
		t.Fatal("corrupt host policy must not advertise port_forward capability")
	}
	ls := &liveSession{
		agent:           a,
		id:              "sess-failclosed",
		trusted:         true,
		portForwardOnly: true,
		permissions:     protocol.PortForwardOnlyPermissions(),
	}
	if ls.currentPortForwardHostPolicy().Enabled {
		t.Fatal("corrupt host policy must disable live port-forward mux")
	}
	env, err := protocol.NewEnvelope(protocol.TypeSessionRequest, "sess-failclosed-req", "ctrl-1", target.DeviceID, protocol.SessionRequestPayload{
		Mode:        protocol.SessionModeTrusted,
		SessionKind: protocol.SessionKindPortForward,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.validatePortForwardSessionRequest(env, protocol.SessionRequestPayload{SessionKind: protocol.SessionKindPortForward}); err == nil {
		t.Fatal("corrupt host policy must reject standalone port_forward requests")
	}

	if err := hostsession.SavePolicy(policyPath, hostsession.DefaultPolicy()); err != nil {
		t.Fatal(err)
	}
	if !a.loadHostPolicySafe().EffectivePortForwardEnabled() {
		t.Fatal("valid host policy should recover to enabled")
	}
}

func TestHostPolicyWatcherRefreshesActiveMuxCaps(t *testing.T) {
	dir := t.TempDir()
	policyPath := filepath.Join(dir, "host-policy.json")
	if err := hostsession.SavePolicy(policyPath, hostsession.DefaultPolicy()); err != nil {
		t.Fatal(err)
	}
	a := &agent{
		hostPolicyPath: policyPath,
		gate:           unattended.NewGate(),
		pending:        make(map[string]*pendingApproval),
		log:            slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	ls := &liveSession{
		agent:           a,
		id:              "sess-policy-watch",
		trusted:         true,
		portForwardOnly: true,
		permissions:     protocol.PortForwardOnlyPermissions(),
		done:            make(chan struct{}),
	}
	if _, err := a.registerLiveSession(ls); err != nil {
		t.Fatalf("registerLiveSession: %v", err)
	}
	tr := newPFCaptureTransport()
	mux := portforward.NewMux(portforward.MuxOptions{
		Role:           portforward.RoleHost,
		Transport:      tr,
		PolicyProvider: ls.currentPortForwardHostPolicy,
	})
	ls.pfMu.Lock()
	ls.pfMux = mux
	ls.pfMu.Unlock()
	t.Cleanup(ls.closePortForward)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go a.watchHostPolicy(ctx)

	tr.waitHello(t, func(caps portforward.HostCapabilities) bool {
		return caps.Enabled
	})
	if err := os.WriteFile(policyPath, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	tr.waitHello(t, func(caps portforward.HostCapabilities) bool {
		return !caps.Enabled && !caps.AllowReverse
	})
	if err := hostsession.SavePolicy(policyPath, hostsession.DefaultPolicy()); err != nil {
		t.Fatal(err)
	}
	tr.waitHello(t, func(caps portforward.HostCapabilities) bool {
		return caps.Enabled && caps.AllowReverse
	})
}

func TestHostPermissionsRevokeAndRegrantRestoresPortForwardMux(t *testing.T) {
	dir := t.TempDir()
	a := &agent{
		hostPolicyPath: filepath.Join(dir, "host-policy.json"),
		gate:           unattended.NewGate(),
		pending:        make(map[string]*pendingApproval),
		log:            slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	ls := &liveSession{
		agent:        a,
		id:           "sess-pf-regrant",
		controllerID: "ctrl-1",
		trusted:      true,
		permissions:  protocol.AllPermissions(),
		done:         make(chan struct{}),
	}
	if _, err := a.registerLiveSession(ls); err != nil {
		t.Fatalf("registerLiveSession: %v", err)
	}
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	dc, err := pc.CreateDataChannel(protocol.DataChannelPortForward, nil)
	if err != nil {
		t.Fatal(err)
	}
	ls.attachPortForwardChannel(dc)
	ls.pfMu.Lock()
	firstMux := ls.pfMux
	ls.pfMu.Unlock()
	if firstMux == nil || firstMux.Closed() {
		t.Fatal("attachPortForwardChannel did not install an active mux")
	}

	revoked := protocol.AllPermissions()
	revoked.PortForward = false
	a.updateHostPermissions(ls.id, revoked)
	ls.pfMu.Lock()
	afterRevoke := ls.pfMux
	closed := ls.pfClosed
	ls.pfMu.Unlock()
	if afterRevoke != nil || !firstMux.Closed() {
		t.Fatalf("revoke left mux=%v closed=%v, want nil/true", afterRevoke != nil, firstMux.Closed())
	}
	if closed {
		t.Fatal("permission revoke must not permanently close port forwarding")
	}
	ls.channelsMu.RLock()
	channelKept := ls.channels.PortForward == dc
	ls.channelsMu.RUnlock()
	if !channelKept {
		t.Fatal("permission revoke must keep the DataChannel for later regrant")
	}

	a.updateHostPermissions(ls.id, protocol.AllPermissions())
	ls.pfMu.Lock()
	afterGrant := ls.pfMux
	ls.pfMu.Unlock()
	if afterGrant == nil || afterGrant.Closed() {
		t.Fatal("re-granting PortForward must rebuild the host mux on the existing DataChannel")
	}

	ls.closePortForward()
	ls.pfMu.Lock()
	closedAfterSession := ls.pfClosed && ls.pfMux == nil
	ls.pfMu.Unlock()
	if !closedAfterSession {
		t.Fatal("closePortForward must permanently close the session port-forward state")
	}
}

type blockingPortForwardApprovalPrompter struct {
	asked   chan consent.Request
	release chan struct{}
}

func (p *blockingPortForwardApprovalPrompter) Ask(ctx context.Context, req consent.Request) (consent.Decision, error) {
	p.asked <- req
	select {
	case <-p.release:
	case <-ctx.Done():
		return consent.Decision{}, ctx.Err()
	}
	return consent.Decision{Allowed: true, Permissions: protocol.AllPermissions()}, nil
}

func TestTrustedAttendedPortForwardUsesLocalApproval(t *testing.T) {
	serverConn, signalConn, closeSrv := newTestSignalPair(t)
	defer closeSrv()
	dir := t.TempDir()
	target, err := identity.LoadOrCreate(filepath.Join(dir, "id.json"))
	if err != nil {
		t.Fatal(err)
	}
	target.DeviceID = "target-pf-attended"
	prompter := &blockingPortForwardApprovalPrompter{
		asked:   make(chan consent.Request, 1),
		release: make(chan struct{}),
	}
	a := &agent{
		identity:       target,
		hostPolicyPath: filepath.Join(dir, "host-policy.json"),
		gate:           unattended.NewGate(),
		prompter:       prompter,
		pending:        make(map[string]*pendingApproval),
		log:            slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	a.setSignalConn(signalConn)
	a.markTrustedController("ctrl-trusted")
	reqPayload := protocol.SessionRequestPayload{
		Mode:        protocol.SessionModeAttended,
		SessionKind: protocol.SessionKindPortForward,
	}
	env, err := protocol.NewEnvelope(protocol.TypeSessionRequest, "sess-pf-attended", "ctrl-trusted", target.DeviceID, reqPayload)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.startAttendedApprovalWithPayload(env, reqPayload); err != nil {
		t.Fatalf("trusted attended port_forward must enter local approval, got %v", err)
	}
	select {
	case req := <-prompter.asked:
		if protocol.NormalizeSessionKind(req.SessionKind) != protocol.SessionKindPortForward {
			t.Fatalf("prompt SessionKind = %q, want port_forward", req.SessionKind)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("trusted attended port_forward skipped local approval prompt")
	}
	if _, _, approved := a.peekPendingForOffer("sess-pf-attended", "ctrl-trusted"); approved {
		t.Fatal("local approval must not auto-approve before user decision")
	}
	close(prompter.release)
	reply := readAgentReplyEnvelope(t, serverConn)
	var accept protocol.SessionAcceptPayload
	if err := reply.DecodePayload(&accept); err != nil {
		t.Fatal(err)
	}
	if reply.Type != protocol.TypeSessionAccept || !accept.Accepted || accept.SessionKind != protocol.SessionKindPortForward {
		t.Fatalf("reply = (%s, %+v), want accepted port_forward", reply.Type, accept)
	}
	a.cancelApproval("")
}

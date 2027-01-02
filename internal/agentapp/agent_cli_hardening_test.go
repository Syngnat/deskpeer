package agentapp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/consent"
	"syngnat.top/deskpeer/internal/identity"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/unattended"
)

type viewOnlyPrompter struct{}

func (viewOnlyPrompter) Ask(context.Context, consent.Request) (consent.Decision, error) {
	return consent.Decision{
		Allowed:     true,
		Permissions: protocol.Permissions{Screen: true},
	}, nil
}

func TestAttendedAgentRejectsViewOnlyPrompterDecision(t *testing.T) {
	serverConn, signalConn, closeSrv := newTestSignalPair(t)
	defer closeSrv()

	dir := t.TempDir()
	policyPath := filepath.Join(dir, "agent-cli-policy.json")
	pol := agentcli.DefaultPolicy()
	pol.Enabled = true
	pol.AllowExternalGuest = true
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatal(err)
	}
	mockBin := filepath.Join(dir, "mock-agy")
	if err := os.WriteFile(mockBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	target, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	target.DeviceID = "target-1"

	a := &agent{
		identity:        target,
		gate:            unattended.NewGate(),
		prompter:        viewOnlyPrompter{},
		pending:         make(map[string]*pendingApproval),
		agentPolicyPath: policyPath,
		agentDetectFn: func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
			return []agentcli.DetectedAgent{{
				ID: agentcli.KindAgy, Kind: agentcli.KindAgy, BinaryPath: mockBin,
				Available: true, Enabled: true, SupportsStream: true, SupportsPTY: true,
			}}
		},
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	a.setSignalConn(signalConn)

	req, _ := protocol.NewEnvelope(protocol.TypeSessionRequest, "s-viewonly-agent", "guest-1", "target-1", protocol.SessionRequestPayload{
		Mode:        protocol.SessionModeAttended,
		SessionKind: protocol.SessionKindAgent,
	})
	if err := a.handleRequest(req); err != nil {
		t.Fatalf("handleRequest: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, data, err := serverConn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var reply protocol.Envelope
	if err := json.Unmarshal(data, &reply); err != nil {
		t.Fatal(err)
	}
	var payload protocol.SessionAcceptPayload
	if err := reply.DecodePayload(&payload); err != nil {
		t.Fatal(err)
	}
	if reply.Type != protocol.TypeSessionReject || payload.Accepted {
		t.Fatalf("view-only approval on Agent CLI was not rejected: type=%s payload=%+v", reply.Type, payload)
	}
	if _, _, found := a.peekPendingForOffer("s-viewonly-agent", "guest-1"); found {
		t.Fatal("rejected view-only Agent CLI session must not remain pending")
	}
}

func TestAgentTrustedOwnerFlagPreservedOnlyForSameAccountTrusted(t *testing.T) {
	serverConn, signalConn, closeSrv := newTestSignalPair(t)
	defer closeSrv()

	dir := t.TempDir()
	policyPath := filepath.Join(dir, "agent-cli-policy.json")
	pol := agentcli.DefaultPolicy()
	pol.Enabled = true
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatal(err)
	}
	mockBin := filepath.Join(dir, "mock-agy")
	if err := os.WriteFile(mockBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	target, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	target.DeviceID = "target-1"

	a := &agent{
		identity:        target,
		gate:            unattended.NewGate(),
		pending:         make(map[string]*pendingApproval),
		agentPolicyPath: policyPath,
		agentDetectFn: func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
			return []agentcli.DetectedAgent{{
				ID: agentcli.KindAgy, Kind: agentcli.KindAgy, BinaryPath: mockBin,
				Available: true, Enabled: true, SupportsStream: true, SupportsPTY: true,
			}}
		},
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	a.setSignalConn(signalConn)

	// 1. Same-account SessionModeTrusted Agent CLI preserves trusted=true for root management.
	req, _ := protocol.NewEnvelope(protocol.TypeSessionRequest, "s-owner-agent", "ctrl-owner", "target-1", protocol.SessionRequestPayload{
		Mode:        protocol.SessionModeTrusted,
		SessionKind: protocol.SessionKindAgent,
	})
	if err := a.handleRequest(req); err != nil {
		t.Fatalf("handleRequest trusted: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, _ = serverConn.Read(ctx)
	if !a.takeSessionAutoUnlockTrusted("s-owner-agent", "ctrl-owner") {
		t.Fatal("same-account trusted Agent CLI session should preserve trusted=true")
	}

	// 2. Attended locally-trusted controller must NOT get trusted=true on Agent CLI sessions.
	a.markTrustedController("ctrl-other")
	req2, _ := protocol.NewEnvelope(protocol.TypeSessionRequest, "s-att-trusted", "ctrl-other", "target-1", protocol.SessionRequestPayload{
		Mode:        protocol.SessionModeAttended,
		SessionKind: protocol.SessionKindAgent,
	})
	if err := a.handleRequest(req2); err != nil {
		t.Fatalf("handleRequest attended trusted: %v", err)
	}
	_, _, _ = serverConn.Read(ctx)
	if a.takeSessionAutoUnlockTrusted("s-att-trusted", "ctrl-other") {
		t.Fatal("locally-trusted attended controller must not receive owner trusted flag in Agent CLI mode")
	}
}

func newAgentLoopbackPair(t *testing.T, ag *agent, controllerID string, trusted bool) (*liveSession, *webrtc.DataChannel, chan protocol.AgentMessage, func()) {
	t.Helper()
	pcCtrl, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	pcAgent, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		_ = pcCtrl.Close()
		t.Fatal(err)
	}
	lsCtx, lsCancel := context.WithCancel(context.Background())
	ls := &liveSession{
		agent:        ag,
		id:           "sess-hardening-" + protocol.NewID(),
		controllerID: controllerID,
		trusted:      trusted,
		headless:     true,
		agentOnly:    true,
		permissions:  protocol.AgentOnlyPermissions(),
		ctx:          lsCtx,
		cancel:       lsCancel,
		done:         make(chan struct{}),
	}
	pcAgent.OnDataChannel(func(dc *webrtc.DataChannel) {
		ls.attachDataChannel(dc)
	})
	dcAgent, err := pcCtrl.CreateDataChannel(protocol.DataChannelAgent, nil)
	if err != nil {
		ls.close()
		_ = pcCtrl.Close()
		_ = pcAgent.Close()
		t.Fatal(err)
	}
	msgCh := make(chan protocol.AgentMessage, 128)
	dcAgent.OnMessage(func(msg webrtc.DataChannelMessage) {
		if am, err := protocol.UnmarshalAgentMessage(msg.Data); err == nil {
			msgCh <- am
		}
	})
	opened := make(chan struct{}, 1)
	dcAgent.OnOpen(func() { opened <- struct{}{} })

	offer, err := pcCtrl.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	g1 := webrtc.GatheringCompletePromise(pcCtrl)
	if err := pcCtrl.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	<-g1
	if err := pcAgent.SetRemoteDescription(*pcCtrl.LocalDescription()); err != nil {
		t.Fatal(err)
	}
	answer, err := pcAgent.CreateAnswer(nil)
	if err != nil {
		t.Fatal(err)
	}
	g2 := webrtc.GatheringCompletePromise(pcAgent)
	if err := pcAgent.SetLocalDescription(answer); err != nil {
		t.Fatal(err)
	}
	<-g2
	if err := pcCtrl.SetRemoteDescription(*pcAgent.LocalDescription()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-opened:
	case <-time.After(8 * time.Second):
		t.Fatal("timed out waiting for agent DataChannel open")
	}
	cleanup := func() {
		_ = pcCtrl.Close()
		_ = pcAgent.Close()
		ls.close()
		ag.shutdownAgentTaskManager()
		ls.agentWG.Wait()
	}
	return ls, dcAgent, msgCh, cleanup
}

func sendAgentWire(t *testing.T, dc *webrtc.DataChannel, msg protocol.AgentMessage) {
	t.Helper()
	wire, err := protocol.MarshalAgentMessage(msg)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := dc.SendText(string(wire)); err != nil {
		t.Fatalf("send: %v", err)
	}
}

func recvAgentWire(t *testing.T, ch chan protocol.AgentMessage) protocol.AgentMessage {
	t.Helper()
	select {
	case m := <-ch:
		return m
	case <-time.After(8 * time.Second):
		t.Fatal("timed out waiting for agent message")
		return protocol.AgentMessage{}
	}
}

func TestAgentPtyCloseThenOpenAndOpenThenResizeOrdering(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("Unix PTY loopback runs on linux and darwin")
	}
	base := t.TempDir()
	allowed := filepath.Join(base, "work")
	if err := os.MkdirAll(allowed, 0o755); err != nil {
		t.Fatal(err)
	}
	mockCLI := filepath.Join(base, "mock-agy")
	script := `#!/bin/sh
printf 'READY:%s\n' "$*"
read line
printf 'ECHO:%s\n' "$line"
exit 0
`
	if err := os.WriteFile(mockCLI, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	policyPath := filepath.Join(base, "agent-cli-policy.json")
	pol := agentcli.DefaultPolicy()
	pol.Enabled = true
	if _, err := pol.AddAllowedRoot(allowed); err != nil {
		t.Fatal(err)
	}
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatal(err)
	}
	ag := &agent{
		agentPolicyPath: policyPath,
		agentNativeHome: filepath.Join(base, "empty-home"),
		agentDetectFn: func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
			return []agentcli.DetectedAgent{{
				ID: agentcli.KindAgy, Name: "Mock Agy", Kind: agentcli.KindAgy,
				BinaryPath: mockCLI, Available: true, Enabled: true,
				SupportsStream: true, SupportsPTY: true,
			}}
		},
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	_, dc, ch, cleanup := newAgentLoopbackPair(t, ag, "ctrl-1", true)
	defer cleanup()

	// Drain initial catalog pushed on DataChannel open.
	if m := recvAgentWire(t, ch); m.Type != protocol.AgentMsgCatalog {
		t.Fatalf("expected initial catalog, got %+v", m)
	}

	// Open PTY #1 and immediately follow with pty_resize before waiting for pty_ready.
	sendAgentWire(t, dc, protocol.AgentMessage{
		Type: protocol.AgentMsgPtyOpen, RequestID: "req-pty-1",
		AgentID: agentcli.KindAgy, Cwd: allowed, Cols: 80, Rows: 24,
	})
	sendAgentWire(t, dc, protocol.AgentMessage{
		Type: protocol.AgentMsgPtyResize, RequestID: "req-resize-1",
		AgentID: agentcli.KindAgy, Cols: 110, Rows: 32,
	})

	ready1 := recvAgentWire(t, ch)
	if ready1.Type != protocol.AgentMsgPtyReady || ready1.RequestID != "req-pty-1" {
		t.Fatalf("expected pty_ready(req-pty-1), got %+v", ready1)
	}

	// Immediately back-to-back: pty_close -> pty_open(req-pty-2) -> pty_resize(120x40).
	// The close MUST NOT kill req-pty-2, and resize MUST succeed without pty_resize_failed.
	sendAgentWire(t, dc, protocol.AgentMessage{
		Type: protocol.AgentMsgPtyClose, RequestID: "req-close-1", AgentID: agentcli.KindAgy,
	})
	sendAgentWire(t, dc, protocol.AgentMessage{
		Type: protocol.AgentMsgPtyOpen, RequestID: "req-pty-2",
		AgentID: agentcli.KindAgy, Cwd: allowed, Cols: 90, Rows: 28,
	})
	sendAgentWire(t, dc, protocol.AgentMessage{
		Type: protocol.AgentMsgPtyResize, RequestID: "req-resize-2",
		AgentID: agentcli.KindAgy, Cols: 120, Rows: 40,
	})

	var gotReady2 bool
	for !gotReady2 {
		m := recvAgentWire(t, ch)
		switch m.Type {
		case protocol.AgentMsgPtyOutput:
			continue
		case protocol.AgentMsgError:
			t.Fatalf("unexpected error during close->open->resize sequence: %+v", m)
		case protocol.AgentMsgPtyExit:
			t.Fatalf("unexpected stale pty_exit during close->open sequence: %+v", m)
		case protocol.AgentMsgPtyReady:
			if m.RequestID != "req-pty-2" {
				t.Fatalf("expected pty_ready for req-pty-2, got %+v", m)
			}
			gotReady2 = true
		default:
			t.Fatalf("unexpected msg: %+v", m)
		}
	}

	// Send input to PTY #2 and confirm it is still alive and pty_exit echoes RequestID="req-pty-2".
	sendAgentWire(t, dc, protocol.AgentMessage{
		Type: protocol.AgentMsgPtyInput,
		Data: protocol.EncodeAgentPtyData([]byte("still-alive\n")),
	})
	var out strings.Builder
	var exitMsg protocol.AgentMessage
	for {
		m := recvAgentWire(t, ch)
		if m.Type == protocol.AgentMsgError {
			t.Fatalf("unexpected error while interacting with PTY #2: %+v", m)
		}
		if m.Type == protocol.AgentMsgPtyOutput {
			if raw, err := protocol.DecodeAgentPtyData(m.Data); err == nil {
				out.Write(raw)
			}
			continue
		}
		if m.Type == protocol.AgentMsgPtyExit {
			exitMsg = m
			break
		}
	}
	if exitMsg.RequestID != "req-pty-2" || exitMsg.ExitCode != 0 {
		t.Fatalf("pty_exit = %+v, want request_id=req-pty-2 exit_code=0", exitMsg)
	}
	if !strings.Contains(out.String(), "ECHO:still-alive") {
		t.Fatalf("PTY #2 output missing echo (was killed by earlier close?): %q", out.String())
	}
}

func TestAgentRunCancelBeforeSpawnRace(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("Unix shell script loopback runs on linux and darwin")
	}
	base := t.TempDir()
	allowed := filepath.Join(base, "work")
	if err := os.MkdirAll(allowed, 0o755); err != nil {
		t.Fatal(err)
	}
	spawnMarker := filepath.Join(base, "spawned.marker")
	mockCLI := filepath.Join(base, "mock-agy")
	script := "#!/bin/sh\necho spawned > " + spawnMarker + "\nexit 0\n"
	if err := os.WriteFile(mockCLI, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	policyPath := filepath.Join(base, "agent-cli-policy.json")
	pol := agentcli.DefaultPolicy()
	pol.Enabled = true
	if _, err := pol.AddAllowedRoot(allowed); err != nil {
		t.Fatal(err)
	}
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatal(err)
	}

	var blockNextDetect atomic.Bool
	detectEntered := make(chan struct{}, 2)
	releaseDetect := make(chan struct{})
	var releaseOnce sync.Once
	ag := &agent{
		agentPolicyPath: policyPath,
		agentNativeHome: filepath.Join(base, "empty-home"),
		agentDetectFn: func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
			if blockNextDetect.Load() {
				select {
				case detectEntered <- struct{}{}:
				default:
				}
				<-releaseDetect
			}
			return []agentcli.DetectedAgent{{
				ID: agentcli.KindAgy, Name: "Mock Agy", Kind: agentcli.KindAgy,
				BinaryPath: mockCLI, Available: true, Enabled: true,
				SupportsStream: true, SupportsPTY: true,
			}}
		},
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	_, dc, ch, cleanup := newAgentLoopbackPair(t, ag, "ctrl-1", true)
	defer cleanup()
	defer releaseOnce.Do(func() { close(releaseDetect) })

	// Drain initial catalog.
	if m := recvAgentWire(t, ch); m.Type != protocol.AgentMsgCatalog {
		t.Fatalf("expected initial catalog, got %+v", m)
	}

	// Pause resolveAgentAndCwd during run, send cancel BEFORE spawn, then release.
	blockNextDetect.Store(true)
	sendAgentWire(t, dc, protocol.AgentMessage{
		Type: protocol.AgentMsgRun, RunID: "run-cancel-early",
		AgentID: agentcli.KindAgy, Cwd: allowed, Prompt: "do not run",
	})
	select {
	case <-detectEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for resolveAgentAndCwd to pause")
	}
	sendAgentWire(t, dc, protocol.AgentMessage{
		Type: protocol.AgentMsgCancel, RunID: "run-cancel-early",
	})
	// Give DataChannel a brief moment to deliver cancel into handleAgentMessage before unblocking resolve.
	time.Sleep(60 * time.Millisecond)
	releaseOnce.Do(func() { close(releaseDetect) })

	m := recvAgentWire(t, ch)
	if m.Type != protocol.AgentMsgEvent || m.RunID != "run-cancel-early" || m.Event == nil ||
		m.Event.Kind != protocol.AgentEventTurnDone || m.Event.Status != "cancelled" {
		t.Fatalf("expected cancelled turn_done event, got %+v", m)
	}
	if _, err := os.Stat(spawnMarker); !os.IsNotExist(err) {
		t.Fatal("cancelled-before-spawn run still spawned the agent CLI binary!")
	}
}

func TestAgentMidSessionPerAgentAndPerRootRevocation(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("Unix PTY loopback runs on linux and darwin")
	}
	base := t.TempDir()
	rootA := filepath.Join(base, "root-a")
	rootB := filepath.Join(base, "root-b")
	for _, d := range []string{rootA, rootB} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mockCLI := filepath.Join(base, "mock-agy")
	script := `#!/bin/sh
printf 'PTY_UP\n'
while read line; do
  printf 'GOT:%s\n' "$line"
done
`
	if err := os.WriteFile(mockCLI, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	policyPath := filepath.Join(base, "agent-cli-policy.json")
	pol := agentcli.DefaultPolicy()
	pol.Enabled = true
	if _, err := pol.AddAllowedRoot(rootA); err != nil {
		t.Fatal(err)
	}
	if _, err := pol.AddAllowedRoot(rootB); err != nil {
		t.Fatal(err)
	}
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatal(err)
	}
	ag := &agent{
		agentPolicyPath: policyPath,
		agentNativeHome: filepath.Join(base, "empty-home"),
		agentDetectFn: func(_ context.Context, p agentcli.Policy) []agentcli.DetectedAgent {
			enabled := true
			if cfg, ok := p.FindAgentConfig(agentcli.KindAgy); ok {
				enabled = cfg.Enabled
			}
			return []agentcli.DetectedAgent{{
				ID: agentcli.KindAgy, Name: "Mock Agy", Kind: agentcli.KindAgy,
				BinaryPath: mockCLI, Available: true, Enabled: enabled,
				SupportsStream: true, SupportsPTY: true,
			}}
		},
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	// Non-owner sessions constrained by explicit AllowedRoots must enforce both
	// mid-session per-agent disable and per-root removal (trusted owners always
	// retain in-memory local host drive access via ExpandOwnerPolicyForHostDrives).
	ls, dc, ch, cleanup := newAgentLoopbackPair(t, ag, "ctrl-1", false)
	defer cleanup()

	if m := recvAgentWire(t, ch); m.Type != protocol.AgentMsgCatalog {
		t.Fatalf("expected initial catalog, got %+v", m)
	}

	// 1. Open PTY with agy in rootA, then disable agy mid-session while keeping policy.Enabled=true.
	waitForPtyUp := func(reqID string) {
		t.Helper()
		var buf strings.Builder
		for !strings.Contains(buf.String(), "PTY_UP") {
			m := recvAgentWire(t, ch)
			if m.Type != protocol.AgentMsgPtyOutput {
				t.Fatalf("expected PTY_UP output for %s, got %+v", reqID, m)
			}
			if m.RequestID != reqID {
				continue
			}
			if raw, err := protocol.DecodeAgentPtyData(m.Data); err == nil {
				buf.Write(raw)
			}
		}
	}
	sendAgentWire(t, dc, protocol.AgentMessage{
		Type: protocol.AgentMsgPtyOpen, RequestID: "rev-agent-pty",
		AgentID: agentcli.KindAgy, Cwd: rootA, Cols: 80, Rows: 24,
	})
	if m := recvAgentWire(t, ch); m.Type != protocol.AgentMsgPtyReady {
		t.Fatalf("expected pty_ready, got %+v", m)
	}
	waitForPtyUp("rev-agent-pty")
	if err := pol.SetAgentEnabled(agentcli.KindAgy, false); err != nil {
		t.Fatal(err)
	}
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatal(err)
	}
	ls.agentPolicyChkAt.Store(0)
	sendAgentWire(t, dc, protocol.AgentMessage{
		Type: protocol.AgentMsgPtyInput, RequestID: "rev-agent-input",
		Data: protocol.EncodeAgentPtyData([]byte("hi\n")),
	})
	var sawAgentRevoked bool
	for !sawAgentRevoked {
		m := recvAgentWire(t, ch)
		if m.Type == protocol.AgentMsgPtyOutput {
			continue
		}
		if m.Type != protocol.AgentMsgError || m.ErrorCode != "agent_not_allowed" {
			t.Fatalf("expected agent_not_allowed after mid-session agent disable, got %+v", m)
		}
		sawAgentRevoked = true
	}

	// 2. Re-enable agy, open PTY in rootA, then remove rootA (leaving rootB) mid-session.
	if err := pol.SetAgentEnabled(agentcli.KindAgy, true); err != nil {
		t.Fatal(err)
	}
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatal(err)
	}
	sendAgentWire(t, dc, protocol.AgentMessage{
		Type: protocol.AgentMsgPtyOpen, RequestID: "rev-root-pty",
		AgentID: agentcli.KindAgy, Cwd: rootA, Cols: 80, Rows: 24,
	})
	for {
		m := recvAgentWire(t, ch)
		if m.Type == protocol.AgentMsgPtyOutput {
			continue
		}
		if m.Type != protocol.AgentMsgPtyReady || m.RequestID != "rev-root-pty" {
			t.Fatalf("expected pty_ready(rev-root-pty), got %+v", m)
		}
		break
	}
	waitForPtyUp("rev-root-pty")
	pol.RemoveAllowedRoot(rootA)
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatal(err)
	}
	ls.agentPolicyChkAt.Store(0)
	sendAgentWire(t, dc, protocol.AgentMessage{
		Type: protocol.AgentMsgPtyResize, RequestID: "rev-root-resize",
		Cols: 100, Rows: 30,
	})
	var sawRootRevoked bool
	for !sawRootRevoked {
		m := recvAgentWire(t, ch)
		if m.Type == protocol.AgentMsgPtyOutput {
			continue
		}
		if m.Type != protocol.AgentMsgError || m.ErrorCode != "workspace_not_allowed" {
			t.Fatalf("expected workspace_not_allowed after mid-session root removal, got %+v", m)
		}
		sawRootRevoked = true
	}
}

func TestAgentDetectSingleflightCoalescesConcurrentConnectScans(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("Unix mock binary script runs on linux and darwin")
	}
	dir := t.TempDir()
	counterFile := filepath.Join(dir, "probe.count")
	mockBin := filepath.Join(dir, "mock-claude")
	script := "#!/bin/sh\nsleep 0.15\necho 1 >> " + counterFile + "\necho 1.2.3\n"
	if err := os.WriteFile(mockBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	policyPath := filepath.Join(dir, "agent-cli-policy.json")
	pol := agentcli.DefaultPolicy()
	pol.Enabled = true
	if err := pol.UpsertAgentOverride(agentcli.AgentConfig{
		ID: agentcli.KindClaude, Kind: agentcli.KindClaude, Enabled: true, BinaryPath: mockBin,
	}); err != nil {
		t.Fatal(err)
	}
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatal(err)
	}
	agentcli.InvalidateDetectCache()
	defer agentcli.InvalidateDetectCache()

	ag := &agent{
		agentPolicyPath: policyPath,
		agentNativeHome: filepath.Join(dir, "empty-home"),
		log:             slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	var wg sync.WaitGroup
	wg.Add(2)
	for i := 0; i < 2; i++ {
		go func() {
			defer wg.Done()
			res := ag.detectAgentCLIs(context.Background(), pol, false)
			var found bool
			for _, item := range res {
				if item.ID == agentcli.KindClaude && item.Available && item.Version == "1.2.3" {
					found = true
				}
			}
			if !found {
				t.Errorf("unexpected coalesced result: %+v", res)
			}
		}()
	}
	wg.Wait()

	raw, err := os.ReadFile(counterFile)
	if err != nil {
		t.Fatalf("read counter file: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 1 {
		t.Fatalf("concurrent detectAgentCLIs executed version probe %d times, want 1 via agentcli.DetectCached singleflight", len(lines))
	}
}

func TestAgentCatalogDiscoveredWorkspacesSecurityAddRootAndNativeHistory(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("WebRTC loopback with symlink tests runs on linux and darwin")
	}
	base := t.TempDir()
	fakeHome := filepath.Join(base, "home")
	allowedProj := filepath.Join(fakeHome, "allowed-proj")
	secretProj := filepath.Join(fakeHome, "secret-proj")
	regularFile := filepath.Join(fakeHome, "not-a-dir.txt")
	symlinkToSecret := filepath.Join(fakeHome, "secret-link")
	for _, d := range []string{allowedProj, secretProj, filepath.Join(fakeHome, ".claude")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(regularFile, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secretProj, symlinkToSecret); err != nil {
		t.Fatal(err)
	}

	realAllowed, err := filepath.EvalSymlinks(allowedProj)
	if err != nil {
		t.Fatal(err)
	}
	realSecret, err := filepath.EvalSymlinks(secretProj)
	if err != nil {
		t.Fatal(err)
	}

	// Populate fake native Claude Code metadata referencing BOTH allowedProj and secretProj.
	claudeCfg := map[string]any{
		"projects": map[string]any{
			realAllowed: map[string]any{},
			realSecret:  map[string]any{},
		},
	}
	claudeCfgBytes, _ := json.Marshal(claudeCfg)
	if err := os.WriteFile(filepath.Join(fakeHome, ".claude.json"), claudeCfgBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	histLines := strings.Join([]string{
		`{"project":` + mustJSONQuote(t, realAllowed) + `,"sessionId":"native-allowed-1","display":"Fix allowed bug","timestamp":1700000100}`,
		`{"project":` + mustJSONQuote(t, realSecret) + `,"sessionId":"native-secret-1","display":"Top secret plan","timestamp":1700000200}`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(fakeHome, ".claude", "history.jsonl"), []byte(histLines), 0o600); err != nil {
		t.Fatal(err)
	}

	policyPath := filepath.Join(base, "agent-cli-policy.json")
	historyPath := filepath.Join(base, "agent-cli-sessions.json")
	pol := agentcli.DefaultPolicy()
	pol.Enabled = true
	pol.AllowExternalGuest = true
	if _, err := pol.AddAllowedRoot(realAllowed); err != nil {
		t.Fatal(err)
	}
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatal(err)
	}

	ag := &agent{
		agentPolicyPath:  policyPath,
		agentHistoryPath: historyPath,
		agentNativeHome:  fakeHome,
		agentDetectFn: func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
			return []agentcli.DetectedAgent{{
				ID: agentcli.KindClaude, Name: "Claude Code CLI", Kind: agentcli.KindClaude,
				BinaryPath: "/usr/local/bin/claude", Version: "1.0.0",
				Available: true, Enabled: true, SupportsStream: true, SupportsPTY: true,
			}}
		},
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	// 1. External guest MUST NOT see unallowed discovered workspaces, MUST get CanManageRoots=false,
	//    MUST receive zero history, and MUST be forbidden from add_root (even if trusted were somehow true).
	t.Run("guest_cannot_see_unallowed_workspaces_or_add_root", func(t *testing.T) {
		_, dc, ch, cleanup := newAgentLoopbackPair(t, ag, "guest-xyz", true)
		defer cleanup()

		catMsg := recvAgentWire(t, ch)
		if catMsg.Type != protocol.AgentMsgCatalog || catMsg.Catalog == nil {
			t.Fatalf("expected catalog, got %+v", catMsg)
		}
		if catMsg.Catalog.CanManageRoots {
			t.Fatal("guest must NEVER receive CanManageRoots=true")
		}
		if len(catMsg.Catalog.RecentSessions) != 0 {
			t.Fatalf("guest must NEVER receive recent_sessions, got %+v", catMsg.Catalog.RecentSessions)
		}
		if len(catMsg.Catalog.DiscoveredWorkspaces) != 0 {
			t.Fatalf("SECURITY LEAK: guest must NEVER receive host discovered_workspaces metadata, got %+v", catMsg.Catalog.DiscoveredWorkspaces)
		}

		sendAgentWire(t, dc, protocol.AgentMessage{
			Type: protocol.AgentMsgAddRoot, RequestID: "guest-add-1", Cwd: realSecret,
		})
		errMsg := recvAgentWire(t, ch)
		if errMsg.Type != protocol.AgentMsgError || errMsg.ErrorCode != "forbidden" || errMsg.RequestID != "guest-add-1" {
			t.Fatalf("guest add_root reply = %+v, want forbidden error echoing request_id", errMsg)
		}
		loadedPol, err := agentcli.LoadPolicy(policyPath)
		if err != nil {
			t.Fatal(err)
		}
		if len(loadedPol.AllowedRoots) != 1 {
			t.Fatalf("guest add_root mutated AllowedRoots: %+v", loadedPol.AllowedRoots)
		}
	})

	// 2. Untrusted non-guest attended session also MUST NOT see unallowed workspaces or add_root.
	t.Run("untrusted_attended_cannot_see_unallowed_or_add_root", func(t *testing.T) {
		_, dc, ch, cleanup := newAgentLoopbackPair(t, ag, "ctrl-untrusted", false)
		defer cleanup()

		catMsg := recvAgentWire(t, ch)
		if catMsg.Type != protocol.AgentMsgCatalog || catMsg.Catalog == nil {
			t.Fatalf("expected catalog, got %+v", catMsg)
		}
		if catMsg.Catalog.CanManageRoots {
			t.Fatal("untrusted session must NOT receive CanManageRoots=true")
		}
		for _, ws := range catMsg.Catalog.DiscoveredWorkspaces {
			if !ws.Allowed || ws.Path == realSecret {
				t.Fatalf("SECURITY LEAK: untrusted session received unallowed workspace: %+v", ws)
			}
		}

		sendAgentWire(t, dc, protocol.AgentMessage{
			Type: protocol.AgentMsgAddRoot, RequestID: "untrusted-add-1", Cwd: realSecret,
		})
		errMsg := recvAgentWire(t, ch)
		if errMsg.Type != protocol.AgentMsgError || errMsg.ErrorCode != "forbidden" {
			t.Fatalf("untrusted add_root reply = %+v, want forbidden", errMsg)
		}
	})

	// 3. Trusted same-account owner automatically has access to home + all discovered
	//    native workspaces and native history with zero manual pre-authorization, and
	//    can dynamically add external directories outside home via add_root.
	t.Run("trusted_owner_sees_native_workspaces_history_and_can_add_root", func(t *testing.T) {
		extraOutside := filepath.Join(base, "extra-outside-repo")
		if err := os.MkdirAll(extraOutside, 0o755); err != nil {
			t.Fatal(err)
		}
		realExtra, err := filepath.EvalSymlinks(extraOutside)
		if err != nil {
			t.Fatal(err)
		}
		extraLink := filepath.Join(base, "extra-outside-link")
		if err := os.Symlink(extraOutside, extraLink); err != nil {
			t.Fatal(err)
		}

		_, dc, ch, cleanup := newAgentLoopbackPair(t, ag, "ctrl-owner", true)
		defer cleanup()

		catMsg := recvAgentWire(t, ch)
		if catMsg.Type != protocol.AgentMsgCatalog || catMsg.Catalog == nil {
			t.Fatalf("expected catalog, got %+v", catMsg)
		}
		if !catMsg.Catalog.CanManageRoots {
			t.Fatal("trusted owner should receive CanManageRoots=true")
		}
		if len(catMsg.Catalog.DiscoveredWorkspaces) != 0 {
			t.Fatalf("discovered workspaces auto-scan must stay disabled, got %+v", catMsg.Catalog.DiscoveredWorkspaces)
		}
		// RecentSessions includes both native sessions under fakeHome immediately.
		if len(catMsg.Catalog.RecentSessions) != 2 {
			t.Fatalf("initial recent_sessions = %+v, want both native sessions", catMsg.Catalog.RecentSessions)
		}

		// history_list returns both native Claude sessions immediately for trusted owners.
		sendAgentWire(t, dc, protocol.AgentMessage{
			Type: protocol.AgentMsgHistoryList, RequestID: "hist-native-1",
		})
		histMsg := recvAgentWire(t, ch)
		if histMsg.Type != protocol.AgentMsgHistory || len(histMsg.Sessions) != 2 {
			t.Fatalf("history_list = %+v, want 2 native sessions", histMsg)
		}

		// Reject non-directory path for add_root.
		sendAgentWire(t, dc, protocol.AgentMessage{
			Type: protocol.AgentMsgAddRoot, RequestID: "owner-add-file", Cwd: regularFile,
		})
		fileErr := recvAgentWire(t, ch)
		if fileErr.Type != protocol.AgentMsgError || fileErr.ErrorCode != "invalid_workspace" {
			t.Fatalf("add_root on regular file = %+v, want invalid_workspace", fileErr)
		}

		// Add symlink pointing to external repo outside fakeHome: resolves symlink, persists policy, echoes RequestID with fresh catalog!
		sendAgentWire(t, dc, protocol.AgentMessage{
			Type: protocol.AgentMsgAddRoot, RequestID: "owner-add-ok", Cwd: extraLink,
		})
		freshCat := recvAgentWire(t, ch)
		if freshCat.Type != protocol.AgentMsgCatalog || freshCat.RequestID != "owner-add-ok" || freshCat.Catalog == nil {
			t.Fatalf("add_root reply = %+v, want fresh catalog echoing request_id", freshCat)
		}
		var sawExtraRoot bool
		for _, r := range freshCat.Catalog.AllowedRoots {
			if r == realExtra {
				sawExtraRoot = true
			}
		}
		if !sawExtraRoot {
			t.Fatalf("AllowedRoots after add_root = %+v, want %s included", freshCat.Catalog.AllowedRoots, realExtra)
		}
		// Verify add_root did NOT pollute agent-cli-policy.json on disk.
		diskPolAfterAdd, err := agentcli.LoadPolicy(policyPath)
		if err != nil {
			t.Fatal(err)
		}
		if len(diskPolAfterAdd.AllowedRoots) != 1 || diskPolAfterAdd.AllowedRoots[0] != realAllowed {
			t.Fatalf("add_root must stay transient in memory and not write extra roots to disk policy, got %+v", diskPolAfterAdd.AllowedRoots)
		}

		// Disabling policy mid-session blocks subsequent add_root with forbidden.
		polNow, err := agentcli.LoadPolicy(policyPath)
		if err != nil {
			t.Fatal(err)
		}
		polNow.Enabled = false
		if err := agentcli.SavePolicy(policyPath, polNow); err != nil {
			t.Fatal(err)
		}
		sendAgentWire(t, dc, protocol.AgentMessage{
			Type: protocol.AgentMsgAddRoot, RequestID: "owner-add-disabled", Cwd: realAllowed,
		})
		disErr := recvAgentWire(t, ch)
		if disErr.Type != protocol.AgentMsgError || disErr.ErrorCode != "forbidden" {
			t.Fatalf("add_root when policy disabled = %+v, want forbidden", disErr)
		}
	})
}

func TestAgentCatalogRefreshInvalidatesDetectCache(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("Unix shell mock binary runs on linux and darwin")
	}
	base := t.TempDir()
	mockBin := filepath.Join(base, "mock-claude")
	if err := os.WriteFile(mockBin, []byte("#!/bin/sh\necho \"1.0.0\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	policyPath := filepath.Join(base, "agent-cli-policy.json")
	pol := agentcli.DefaultPolicy()
	pol.Enabled = true
	if err := pol.UpsertAgentOverride(agentcli.AgentConfig{
		ID: agentcli.KindClaude, Kind: agentcli.KindClaude, Enabled: true, BinaryPath: mockBin,
	}); err != nil {
		t.Fatal(err)
	}
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatal(err)
	}
	agentcli.InvalidateDetectCache()
	defer agentcli.InvalidateDetectCache()

	ag := &agent{
		agentPolicyPath: policyPath,
		agentNativeHome: filepath.Join(base, "empty-home"),
		log:             slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	_, dc, ch, cleanup := newAgentLoopbackPair(t, ag, "ctrl-owner", true)
	defer cleanup()

	findClaudeVersion := func(cat *protocol.AgentCatalog) string {
		if cat == nil {
			return ""
		}
		for _, a := range cat.Agents {
			if a.ID == agentcli.KindClaude {
				return a.Version
			}
		}
		return ""
	}

	initCat := recvAgentWire(t, ch)
	if v := findClaudeVersion(initCat.Catalog); v != "1.0.0" {
		t.Fatalf("initial claude version = %q, want 1.0.0", v)
	}

	// Update binary on disk WITHOUT modifying policy; non-refresh catalog stays cached (1.0.0).
	if err := os.WriteFile(mockBin, []byte("#!/bin/sh\necho \"2.0.0\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	sendAgentWire(t, dc, protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog, RequestID: "cat-cached", Refresh: false,
	})
	cachedCat := recvAgentWire(t, ch)
	if cachedCat.RequestID != "cat-cached" || findClaudeVersion(cachedCat.Catalog) != "1.0.0" {
		t.Fatalf("cached catalog = %+v, want version 1.0.0", cachedCat.Catalog)
	}

	// Explicit Refresh: true MUST invalidate detect cache and re-probe binary -> 2.0.0!
	sendAgentWire(t, dc, protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog, RequestID: "cat-fresh", Refresh: true,
	})
	freshCat := recvAgentWire(t, ch)
	if freshCat.RequestID != "cat-fresh" || findClaudeVersion(freshCat.Catalog) != "2.0.0" {
		t.Fatalf("refreshed catalog version = %q, want 2.0.0", findClaudeVersion(freshCat.Catalog))
	}
}

func mustJSONQuote(t *testing.T, s string) string {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestResolveAddRootHomeLocalSystemFailClosed(t *testing.T) {
	sysProfile := func() (string, error) {
		return `C:\Windows\System32\config\systemprofile`, nil
	}
	consoleAlice := func() (string, error) {
		return `C:\Users\alice`, nil
	}
	noConsole := func() (string, error) {
		return "", errors.New("no active console session")
	}

	// 1. Windows LocalSystem redirects away from systemprofile to active console user home.
	got, err := resolveAddRootHomeFor("windows", "", true, sysProfile, consoleAlice)
	if err != nil || got != `C:\Users\alice` {
		t.Fatalf("LocalSystem home = (%q, %v), want (C:\\Users\\alice, nil)", got, err)
	}

	// 2. Windows process whose UserHomeDir resolves to systemprofile also redirects.
	got, err = resolveAddRootHomeFor("windows", "", false, sysProfile, consoleAlice)
	if err != nil || got != `C:\Users\alice` {
		t.Fatalf("systemprofile home = (%q, %v), want (C:\\Users\\alice, nil)", got, err)
	}

	// 3. Windows LocalSystem fails closed when no active console user is available.
	if got, err := resolveAddRootHomeFor("windows", "", true, sysProfile, noConsole); !errors.Is(err, agentcli.ErrNoActiveConsoleUser) {
		t.Fatalf("LocalSystem without console user = (%q, %v), want ErrNoActiveConsoleUser", got, err)
	}

	// 4. Windows LocalSystem fails closed if active console home itself resolves to systemprofile.
	if got, err := resolveAddRootHomeFor("windows", "", true, sysProfile, sysProfile); !errors.Is(err, agentcli.ErrNoActiveConsoleUser) {
		t.Fatalf("LocalSystem with systemprofile console = (%q, %v), want ErrNoActiveConsoleUser", got, err)
	}

	// 5. Normal Unix user uses userHomeFn cleanly; explicit override takes precedence.
	got, err = resolveAddRootHomeFor("darwin", "", false, func() (string, error) { return "/Users/alice", nil }, noConsole)
	if err != nil || got != "/Users/alice" {
		t.Fatalf("darwin home = (%q, %v), want (/Users/alice, nil)", got, err)
	}
	got, err = resolveAddRootHomeFor("windows", "/override/home", true, sysProfile, noConsole)
	if err != nil || got != "/override/home" {
		t.Fatalf("override home = (%q, %v), want (/override/home, nil)", got, err)
	}
}

func TestEvaluateAgentPolicyStillAllowedOwnerVsConstrainedSession(t *testing.T) {
	base := t.TempDir()
	rootA := filepath.Join(base, "root-a")
	rootB := filepath.Join(base, "root-b")
	for _, d := range []string{rootA, rootB} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	policyPath := filepath.Join(base, "agent-cli-policy.json")
	pol := agentcli.DefaultPolicy()
	pol.Enabled = true
	if _, err := pol.AddAllowedRoot(rootA); err != nil {
		t.Fatal(err)
	}
	if _, err := pol.AddAllowedRoot(rootB); err != nil {
		t.Fatal(err)
	}
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatal(err)
	}
	ag := &agent{
		agentPolicyPath: policyPath,
		agentNativeHome: filepath.Join(base, "empty-home"),
		log:             slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	owner := &liveSession{agent: ag, controllerID: "ctrl-owner", trusted: true}
	constrained := &liveSession{agent: ag, controllerID: "ctrl-attended", trusted: false}

	if code, msg, ok := constrained.evaluateAgentPolicyStillAllowed(agentcli.KindAgy, rootA); !ok {
		t.Fatalf("constrained initial rootA = (%q, %q, %v), want allowed", code, msg, ok)
	}
	pol.RemoveAllowedRoot(rootA)
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatal(err)
	}
	if code, _, ok := constrained.evaluateAgentPolicyStillAllowed(agentcli.KindAgy, rootA); ok || code != "workspace_not_allowed" {
		t.Fatalf("constrained after RemoveAllowedRoot(rootA) = (%q, %v), want workspace_not_allowed", code, ok)
	}
	if code, msg, ok := owner.evaluateAgentPolicyStillAllowed(agentcli.KindAgy, rootA); !ok {
		t.Fatalf("trusted owner must retain host drive access after legacy root removal, got (%q, %q, %v)", code, msg, ok)
	}
	if err := pol.SetAgentEnabled(agentcli.KindAgy, false); err != nil {
		t.Fatal(err)
	}
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatal(err)
	}
	if code, _, ok := owner.evaluateAgentPolicyStillAllowed(agentcli.KindAgy, rootA); ok || code != "agent_not_allowed" {
		t.Fatalf("trusted owner per-agent disable = (%q, %v), want agent_not_allowed", code, ok)
	}
}

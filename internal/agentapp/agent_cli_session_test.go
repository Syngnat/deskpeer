package agentapp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/consent"
	"syngnat.top/deskpeer/internal/identity"
	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/securemsg"
	"syngnat.top/deskpeer/internal/session"
	"syngnat.top/deskpeer/internal/unattended"
)

type countingInjector struct {
	count atomic.Int64
}

func (c *countingInjector) Inject(input.Event) error {
	c.count.Add(1)
	return nil
}

type escalatePrompter struct{}

func (escalatePrompter) Ask(context.Context, consent.Request) (consent.Decision, error) {
	return consent.Decision{
		Allowed:     true,
		Permissions: protocol.AllPermissions(),
	}, nil
}

func TestAgentSessionRequestPolicyEnforcement(t *testing.T) {
	dir := t.TempDir()
	policyPath := filepath.Join(dir, "agent-cli-policy.json")
	mockBin := filepath.Join(dir, "mock-agy")
	if err := os.WriteFile(mockBin, []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	mockDetectAvailable := func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
		return []agentcli.DetectedAgent{{
			ID:             agentcli.KindAgy,
			Name:           "Antigravity CLI",
			Kind:           agentcli.KindAgy,
			BinaryPath:     mockBin,
			Version:        "1.0.0",
			Available:      true,
			Enabled:        true,
			SupportsStream: true,
			SupportsPTY:    true,
		}}
	}
	mockDetectEmpty := func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
		return nil
	}

	readReply := func(t *testing.T, serverConn *websocket.Conn) (protocol.Envelope, protocol.SessionAcceptPayload) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, data, err := serverConn.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var env protocol.Envelope
		if err := json.Unmarshal(data, &env); err != nil {
			t.Fatal(err)
		}
		var payload protocol.SessionAcceptPayload
		if err := env.DecodePayload(&payload); err != nil {
			t.Fatal(err)
		}
		return env, payload
	}

	newTestAgent := func(t *testing.T, detectFn func(context.Context, agentcli.Policy) []agentcli.DetectedAgent) (*agent, *websocket.Conn, func()) {
		t.Helper()
		serverConn, signalConn, closeSrv := newTestSignalPair(t)
		target, err := identity.Generate()
		if err != nil {
			closeSrv()
			t.Fatal(err)
		}
		target.DeviceID = "target-1"
		a := &agent{
			identity:        target,
			gate:            unattended.NewGate(),
			prompter:        escalatePrompter{},
			pending:         make(map[string]*pendingApproval),
			agentPolicyPath: policyPath,
			agentDetectFn:   detectFn,
			log:             slog.New(slog.NewTextHandler(io.Discard, nil)),
		}
		a.setSignalConn(signalConn)
		return a, serverConn, closeSrv
	}

	t.Run("default_missing_policy_is_enabled_and_advertises_capability", func(t *testing.T) {
		_ = os.Remove(policyPath)
		a, _, closeSrv := newTestAgent(t, mockDetectAvailable)
		defer closeSrv()

		caps := a.agentHelloCapabilities([]string{"screen"})
		hasCap := false
		for _, c := range caps {
			if c == protocol.CapabilityAgentCLI {
				hasCap = true
			}
		}
		if !hasCap {
			t.Fatalf("hello caps should advertise agent_cli by default: %v", caps)
		}
	})

	t.Run("disabled_policy_rejects_and_omits_capability", func(t *testing.T) {
		p := agentcli.DefaultPolicy()
		p.Enabled = false
		if err := agentcli.SavePolicy(policyPath, p); err != nil {
			t.Fatal(err)
		}
		a, srvConn, closeSrv := newTestAgent(t, mockDetectAvailable)
		defer closeSrv()

		caps := a.agentHelloCapabilities([]string{"screen"})
		for _, c := range caps {
			if c == protocol.CapabilityAgentCLI {
				t.Fatalf("hello caps should not advertise agent_cli when disabled: %v", caps)
			}
		}

		req, _ := protocol.NewEnvelope(protocol.TypeSessionRequest, "s-disabled", "ctrl-1", "target-1", protocol.SessionRequestPayload{
			Mode:        protocol.SessionModeTrusted,
			SessionKind: protocol.SessionKindAgent,
		})
		if err := a.handleRequest(req); err == nil {
			t.Fatal("expected reject error when policy disabled")
		}
		reply, payload := readReply(t, srvConn)
		if reply.Type != protocol.TypeSessionReject || payload.Accepted {
			t.Fatalf("reply = %s payload=%+v, want reject", reply.Type, payload)
		}
	})

	t.Run("enabled_policy_without_available_agents_rejects", func(t *testing.T) {
		p := agentcli.DefaultPolicy()
		p.Enabled = true
		if err := agentcli.SavePolicy(policyPath, p); err != nil {
			t.Fatal(err)
		}
		a, srvConn, closeSrv := newTestAgent(t, mockDetectEmpty)
		defer closeSrv()

		caps := a.agentHelloCapabilities([]string{"screen"})
		hasCap := false
		for _, c := range caps {
			if c == protocol.CapabilityAgentCLI {
				hasCap = true
			}
		}
		if !hasCap {
			t.Fatalf("expected agent_cli in hello caps when enabled: %v", caps)
		}

		req, _ := protocol.NewEnvelope(protocol.TypeSessionRequest, "s-noagents", "ctrl-1", "target-1", protocol.SessionRequestPayload{
			Mode:        protocol.SessionModeTrusted,
			SessionKind: protocol.SessionKindAgent,
		})
		if err := a.handleRequest(req); err == nil {
			t.Fatal("expected reject when no enabled/available agents")
		}
		reply, _ := readReply(t, srvConn)
		if reply.Type != protocol.TypeSessionReject {
			t.Fatalf("reply type = %s, want reject", reply.Type)
		}
	})

	t.Run("external_guest_blocked_unless_allow_external_guest", func(t *testing.T) {
		p := agentcli.DefaultPolicy()
		p.Enabled = true
		p.AllowExternalGuest = false
		if err := agentcli.SavePolicy(policyPath, p); err != nil {
			t.Fatal(err)
		}
		a, srvConn, closeSrv := newTestAgent(t, mockDetectAvailable)
		defer closeSrv()

		guestReq, _ := protocol.NewEnvelope(protocol.TypeSessionRequest, "s-guest-deny", "guest-abc", "target-1", protocol.SessionRequestPayload{
			Mode:        protocol.SessionModeAttended,
			SessionKind: protocol.SessionKindAgent,
		})
		if err := a.handleRequest(guestReq); err == nil {
			t.Fatal("expected guest rejection when AllowExternalGuest=false")
		}
		reply, _ := readReply(t, srvConn)
		if reply.Type != protocol.TypeSessionReject {
			t.Fatalf("reply type = %s, want reject", reply.Type)
		}

		// Enable AllowExternalGuest and ensure attended approval still locks AgentOnlyPermissions.
		p.AllowExternalGuest = true
		if err := agentcli.SavePolicy(policyPath, p); err != nil {
			t.Fatal(err)
		}
		guestReq2, _ := protocol.NewEnvelope(protocol.TypeSessionRequest, "s-guest-allow", "guest-abc", "target-1", protocol.SessionRequestPayload{
			Mode:        protocol.SessionModeAttended,
			SessionKind: protocol.SessionKindAgent,
		})
		if err := a.handleRequest(guestReq2); err != nil {
			t.Fatalf("guest allow handleRequest: %v", err)
		}
		reply2, payload2 := readReply(t, srvConn)
		if reply2.Type != protocol.TypeSessionAccept || !payload2.Accepted || !payload2.Headless || payload2.SessionKind != protocol.SessionKindAgent || len(payload2.VideoCodecs) != 0 {
			t.Fatalf("unexpected guest accept: type=%s payload=%+v", reply2.Type, payload2)
		}
		_, perms := a.takePendingForOffer("s-guest-allow", "guest-abc")
		if perms != protocol.AgentOnlyPermissions() {
			t.Fatalf("attended agent permissions escalated! got=%+v want=%+v", perms, protocol.AgentOnlyPermissions())
		}
	})

	t.Run("trusted_agent_accepts_headless_agent_only_permissions", func(t *testing.T) {
		p := agentcli.DefaultPolicy()
		p.Enabled = true
		if err := agentcli.SavePolicy(policyPath, p); err != nil {
			t.Fatal(err)
		}
		a, srvConn, closeSrv := newTestAgent(t, mockDetectAvailable)
		defer closeSrv()

		req, _ := protocol.NewEnvelope(protocol.TypeSessionRequest, "s-trusted-agent", "ctrl-1", "target-1", protocol.SessionRequestPayload{
			Mode:        protocol.SessionModeTrusted,
			SessionKind: protocol.SessionKindAgent,
		})
		if err := a.handleRequest(req); err != nil {
			t.Fatalf("trusted handleRequest: %v", err)
		}
		reply, payload := readReply(t, srvConn)
		if reply.Type != protocol.TypeSessionAccept || !payload.Accepted || !payload.Headless || payload.SessionKind != protocol.SessionKindAgent || len(payload.VideoCodecs) != 0 {
			t.Fatalf("unexpected trusted accept: type=%s payload=%+v", reply.Type, payload)
		}
		if kind := a.peekPendingSessionKind("s-trusted-agent", "ctrl-1"); kind != protocol.SessionKindAgent {
			t.Fatalf("pending sessionKind = %q, want agent", kind)
		}
		if perms := a.peekPendingPermissions("s-trusted-agent", "ctrl-1"); perms != protocol.AgentOnlyPermissions() {
			t.Fatalf("pending perms = %+v, want AgentOnlyPermissions", perms)
		}
	})
}

func TestAgentOnlySessionRejectsVideoInputAndFreeShell(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("WebRTC loopback with mock CLI script & Unix PTY runs on linux and darwin")
	}

	base := t.TempDir()
	allowedRoot := filepath.Join(base, "allowed")
	subProject := filepath.Join(allowedRoot, "myproj")
	outsideDir := filepath.Join(base, "outside")
	for _, d := range []string{
		subProject,
		filepath.Join(allowedRoot, ".git"),
		filepath.Join(allowedRoot, "node_modules"),
		outsideDir,
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.Symlink(outsideDir, filepath.Join(allowedRoot, "escape-link"))

	// Create mock CLI supporting BOTH stream-json (emitting >70 KiB chunked output)
	// AND interactive PTY echo mode.
	binDir := filepath.Join(base, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mockCLI := filepath.Join(binDir, "mock-agy")
	mockScript := `#!/bin/sh
case "$1" in
  -p|--prompt=*)
    PROMPT_VAL="$2"
    if [ "$1" != "-p" ]; then
      PROMPT_VAL="${1#--prompt=}"
    fi
    printf '{"type":"init","conversation_id":"conv-loopback-1","model":"mock-pro"}\n'
    printf '{"type":"tool_start","tool_id":"t1","tool_name":"inspect","tool_summary":"README"}\n'
    printf '{"type":"tool_end","tool_id":"t1","tool_output":"ok","tool_success":true}\n'
    # Emit a > 70 KiB text_delta line to verify DataChannel frame chunking (< 56 KiB).
    BIG=$(awk 'BEGIN{for(i=0;i<7500;i++) printf "0123456789"}')
    printf '{"type":"text_delta","text":"PROMPT=%s|%s"}\n' "$PROMPT_VAL" "$BIG"
    printf '{"type":"turn_done","conversation_id":"conv-loopback-1","duration_ms":123,"usage":{"input_tokens":10,"output_tokens":20}}\n'
    exit 0
    ;;
esac
printf 'MOCK_PTY_READY args=%s\n' "$*"
read line
printf 'MOCK_PTY_ECHO:%s\n' "$line"
exit 0
`
	if err := os.WriteFile(mockCLI, []byte(mockScript), 0o755); err != nil {
		t.Fatal(err)
	}

	policyPath := filepath.Join(base, "agent-cli-policy.json")
	historyPath := filepath.Join(base, "agent-cli-sessions.json")
	pol := agentcli.DefaultPolicy()
	pol.Enabled = true
	if _, err := pol.AddAllowedRoot(allowedRoot); err != nil {
		t.Fatal(err)
	}
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatal(err)
	}

	inj := &countingInjector{}
	ag := &agent{
		injector:         inj,
		agentPolicyPath:  policyPath,
		agentHistoryPath: historyPath,
		agentDetectFn: func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
			return []agentcli.DetectedAgent{{
				ID:             agentcli.KindAgy,
				Name:           "Mock Agy",
				Kind:           agentcli.KindAgy,
				BinaryPath:     mockCLI,
				Version:        "mock-1.0",
				Available:      true,
				Enabled:        true,
				SupportsStream: true,
				SupportsPTY:    true,
				Modes:          []string{"accept-edits", "plan", "auto"},
				DefaultMode:    "accept-edits",
			}}
		},
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	pcCtrl, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pcCtrl.Close()
	pcAgent, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pcAgent.Close()

	lsCtx, lsCancel := context.WithCancel(context.Background())
	ls := &liveSession{
		agent:       ag,
		id:          "sess-agent-loopback",
		headless:    true,
		agentOnly:   true,
		permissions: protocol.AgentOnlyPermissions(),
		ctx:         lsCtx,
		cancel:      lsCancel,
		done:        make(chan struct{}),
	}
	defer ls.close()

	pcAgent.OnDataChannel(func(dc *webrtc.DataChannel) {
		ls.attachDataChannel(dc)
	})

	// Create control, input, pointer, terminal (free-shell), and agent DataChannels.
	dcControl, err := pcCtrl.CreateDataChannel(protocol.DataChannelControl, nil)
	if err != nil {
		t.Fatal(err)
	}
	dcInput, err := pcCtrl.CreateDataChannel(protocol.DataChannelInput, nil)
	if err != nil {
		t.Fatal(err)
	}
	dcPointer, err := pcCtrl.CreateDataChannel(protocol.DataChannelPointer, nil)
	if err != nil {
		t.Fatal(err)
	}
	dcTerm, err := pcCtrl.CreateDataChannel(protocol.DataChannelTerminal, nil)
	if err != nil {
		t.Fatal(err)
	}
	dcAgent, err := pcCtrl.CreateDataChannel(protocol.DataChannelAgent, nil)
	if err != nil {
		t.Fatal(err)
	}

	ctrlCh := make(chan protocol.ControlMessage, 16)
	termErrCh := make(chan protocol.TerminalMessage, 8)
	agentMsgCh := make(chan protocol.AgentMessage, 128)
	var maxAgentFrame atomic.Int64

	dcControl.OnMessage(func(msg webrtc.DataChannelMessage) {
		if cm, err := session.DecodeControl(msg.Data); err == nil {
			ctrlCh <- cm
		}
	})
	dcTerm.OnMessage(func(msg webrtc.DataChannelMessage) {
		var tm protocol.TerminalMessage
		if err := json.Unmarshal(msg.Data, &tm); err == nil {
			termErrCh <- tm
		}
	})
	dcAgent.OnMessage(func(msg webrtc.DataChannelMessage) {
		n := int64(len(msg.Data))
		for {
			prev := maxAgentFrame.Load()
			if n <= prev || maxAgentFrame.CompareAndSwap(prev, n) {
				break
			}
		}
		if am, err := protocol.UnmarshalAgentMessage(msg.Data); err == nil {
			agentMsgCh <- am
		}
	})

	inputOpen := make(chan struct{}, 1)
	dcInput.OnOpen(func() { inputOpen <- struct{}{} })
	ptrOpen := make(chan struct{}, 1)
	dcPointer.OnOpen(func() { ptrOpen <- struct{}{} })
	termOpen := make(chan struct{}, 1)
	dcTerm.OnOpen(func() { termOpen <- struct{}{} })
	agentOpen := make(chan struct{}, 1)
	dcAgent.OnOpen(func() { agentOpen <- struct{}{} })

	offer, err := pcCtrl.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	gatherCtrl := webrtc.GatheringCompletePromise(pcCtrl)
	if err := pcCtrl.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	<-gatherCtrl

	if err := pcAgent.SetRemoteDescription(*pcCtrl.LocalDescription()); err != nil {
		t.Fatal(err)
	}
	answer, err := pcAgent.CreateAnswer(nil)
	if err != nil {
		t.Fatal(err)
	}
	gatherAgent := webrtc.GatheringCompletePromise(pcAgent)
	if err := pcAgent.SetLocalDescription(answer); err != nil {
		t.Fatal(err)
	}
	<-gatherAgent
	if err := pcCtrl.SetRemoteDescription(*pcAgent.LocalDescription()); err != nil {
		t.Fatal(err)
	}

	// Wait for DataChannels to open.
	for _, ch := range []chan struct{}{inputOpen, ptrOpen, termOpen, agentOpen} {
		select {
		case <-ch:
		case <-time.After(8 * time.Second):
			t.Fatal("timed out waiting for WebRTC DataChannels to open")
		}
	}

	// 1. Verify zero RTP video tracks even if startVideo is attempted.
	ls.startVideo()
	if ls.videoRTP.Load() || len(ls.videoTracks) != 0 {
		t.Fatal("agent-only session unexpectedly started RTP video")
	}

	// 2. Verify control channel received AgentOnlyPermissions and agent.mode=true.
	var sawPerms, sawAgentMode bool
	ctrlDeadline := time.After(5 * time.Second)
	for !sawPerms || !sawAgentMode {
		select {
		case cm := <-ctrlCh:
			if cm.Type == protocol.ControlPermissions && cm.Permissions != nil {
				if *cm.Permissions != protocol.AgentOnlyPermissions() {
					t.Fatalf("control permissions = %+v, want AgentOnlyPermissions", *cm.Permissions)
				}
				sawPerms = true
			}
			if cm.Type == protocol.ControlAgentMode && cm.Enabled != nil && *cm.Enabled {
				sawAgentMode = true
			}
		case <-ctrlDeadline:
			t.Fatalf("timed out waiting for control messages: perms=%v agentMode=%v", sawPerms, sawAgentMode)
		}
	}

	// 3. Verify input & pointer channels are blocked (zero injections).
	keyEvt, _ := json.Marshal(input.Event{Type: "key", Action: "down", Key: "a"})
	mouseEvt, _ := json.Marshal(input.Event{Type: "mouse", Action: "move", X: 0.5, Y: 0.5, Seq: 1})
	_ = dcInput.Send(keyEvt)
	_ = dcPointer.Send(mouseEvt)

	// 4. Verify free-shell terminal channel is rejected with TerminalMsgError.
	openTerm, _ := json.Marshal(protocol.TerminalMessage{Type: protocol.TerminalMsgOpen, Cols: 80, Rows: 24})
	if err := dcTerm.SendText(string(openTerm)); err != nil {
		t.Fatal(err)
	}
	select {
	case tm := <-termErrCh:
		if tm.Type != protocol.TerminalMsgError {
			t.Fatalf("free-shell terminal reply = %+v, want error", tm)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for free-shell terminal rejection")
	}
	if ls.termSess != nil {
		t.Fatal("free-shell terminal PTY was spawned in agent-only session")
	}

	// Helper to send an AgentMessage over dcAgent.
	sendAgent := func(t *testing.T, msg protocol.AgentMessage) {
		t.Helper()
		wire, err := protocol.MarshalAgentMessage(msg)
		if err != nil {
			t.Fatalf("marshal agent msg: %v", err)
		}
		if err := dcAgent.SendText(string(wire)); err != nil {
			t.Fatalf("send agent msg: %v", err)
		}
	}
	recvAgent := func(t *testing.T) protocol.AgentMessage {
		t.Helper()
		select {
		case m := <-agentMsgCh:
			return m
		case <-time.After(8 * time.Second):
			t.Fatal("timed out waiting for agent DataChannel message")
			return protocol.AgentMessage{}
		}
	}

	// 5. Initial automatic catalog message arrives on Open.
	catMsg := recvAgent(t)
	if catMsg.Type != protocol.AgentMsgCatalog || catMsg.Catalog == nil || len(catMsg.Catalog.Agents) != 1 || catMsg.Catalog.Agents[0].ID != agentcli.KindAgy {
		t.Fatalf("unexpected initial catalog: %+v", catMsg)
	}

	// 6. list_dirs inside allowedRoot succeeds and filters .git/node_modules/escape-link.
	sendAgent(t, protocol.AgentMessage{Type: protocol.AgentMsgListDirs, RequestID: "ld-1", Cwd: allowedRoot})
	dirsMsg := recvAgent(t)
	if dirsMsg.Type != protocol.AgentMsgDirs || len(dirsMsg.Dirs) != 1 || dirsMsg.Dirs[0].Name != "myproj" {
		t.Fatalf("unexpected list_dirs response: %+v", dirsMsg)
	}

	// 7. list_dirs outside allowedRoot is rejected.
	sendAgent(t, protocol.AgentMessage{Type: protocol.AgentMsgListDirs, RequestID: "ld-bad", Cwd: outsideDir})
	badDirErr := recvAgent(t)
	if badDirErr.Type != protocol.AgentMsgError || badDirErr.ErrorCode != "workspace_not_allowed" {
		t.Fatalf("expected workspace_not_allowed for outside list_dirs, got %+v", badDirErr)
	}

	// 8. run outside allowedRoot via .. traversal is rejected.
	sendAgent(t, protocol.AgentMessage{
		Type:      protocol.AgentMsgRun,
		RequestID: "run-bad",
		RunID:     "run-bad",
		AgentID:   agentcli.KindAgy,
		Cwd:       filepath.Join(allowedRoot, "..", "outside"),
		Prompt:    "escape",
	})
	badRunErr := recvAgent(t)
	if badRunErr.Type != protocol.AgentMsgError || badRunErr.ErrorCode != "workspace_not_allowed" {
		t.Fatalf("expected workspace_not_allowed for traversal run, got %+v", badRunErr)
	}

	// 9. run inside allowedRoot streams init + tool + chunked >70 KiB text + turn_done.
	sendAgent(t, protocol.AgentMessage{
		Type:    protocol.AgentMsgRun,
		RunID:   "run-ok-1",
		AgentID: agentcli.KindAgy,
		Cwd:     subProject,
		Prompt:  "hello-stream",
	})
	var gotInit, gotToolStart, gotToolEnd, gotDone bool
	var fullText strings.Builder
	var textChunks int
	for !gotDone {
		m := recvAgent(t)
		if m.Type == protocol.AgentMsgTaskUpdate {
			continue
		}
		if m.Type != protocol.AgentMsgEvent || m.Event == nil {
			t.Fatalf("expected event during run, got %+v", m)
		}
		switch m.Event.Kind {
		case protocol.AgentEventSessionInit:
			gotInit = m.Event.ConversationID == "conv-loopback-1"
		case protocol.AgentEventToolStart:
			gotToolStart = m.Event.ToolID == "t1"
		case protocol.AgentEventToolEnd:
			gotToolEnd = m.Event.ToolID == "t1" && m.Event.ToolSuccess != nil && *m.Event.ToolSuccess
		case protocol.AgentEventTextDelta:
			textChunks++
			fullText.WriteString(m.Event.Text)
		case protocol.AgentEventTurnDone:
			if m.Event.ConversationID != "conv-loopback-1" || m.Event.InputTokens != 10 || m.Event.OutputTokens != 20 {
				t.Fatalf("unexpected turn_done payload (possible stdout truncation): %+v", m.Event)
			}
			gotDone = true
		}
	}
	if !gotInit || !gotToolStart || !gotToolEnd || !gotDone {
		t.Fatalf("missing stream events: init=%v start=%v end=%v done=%v", gotInit, gotToolStart, gotToolEnd, gotDone)
	}
	if textChunks < 3 || !strings.HasPrefix(fullText.String(), "PROMPT=hello-stream|") || len(fullText.String()) < 75000 {
		t.Fatalf("chunked stream mismatch: chunks=%d len=%d", textChunks, len(fullText.String()))
	}
	if maxAgentFrame.Load() > agentSafeFrameBytes {
		t.Fatalf("observed agent DataChannel frame %d > %d safe limit", maxAgentFrame.Load(), agentSafeFrameBytes)
	}

	// 10. Verify non-owner session neither reads nor pollutes host owner history.
	sendAgent(t, protocol.AgentMessage{Type: protocol.AgentMsgHistoryList, RequestID: "hist-1"})
	var histMsg protocol.AgentMessage
	for {
		histMsg = recvAgent(t)
		if histMsg.Type == protocol.AgentMsgTaskUpdate {
			continue
		}
		break
	}
	if histMsg.Type != protocol.AgentMsgHistory || len(histMsg.Sessions) != 0 {
		t.Fatalf("expected empty history_list for non-owner session, got %+v", histMsg)
	}
	if stored, hErr := ag.agentHistoryStore().Load(); hErr != nil || len(stored) != 0 {
		t.Fatalf("non-owner run must not persist into host owner history: items=%+v err=%v", stored, hErr)
	}

	// 11. Verify restricted Agent PTY mode rejects unowned conversation resume for non-owner,
	// launches whitelisted mock CLI, AND restarting PTY mid-flight with session-owned conversation_id
	// suppresses any stale pty_exit from the replaced PTY!
	sendAgent(t, protocol.AgentMessage{
		Type:           protocol.AgentMsgPtyOpen,
		RequestID:      "pty-unowned",
		AgentID:        agentcli.KindAgy,
		Cwd:            subProject,
		ConversationID: "conv-unowned",
		Cols:           80,
		Rows:           24,
	})
	ptyUnownedErr := recvAgent(t)
	if ptyUnownedErr.Type != protocol.AgentMsgError || ptyUnownedErr.ErrorCode != "conversation_not_allowed" {
		t.Fatalf("expected conversation_not_allowed for unowned PTY resume, got %+v", ptyUnownedErr)
	}

	sendAgent(t, protocol.AgentMessage{
		Type:      protocol.AgentMsgPtyOpen,
		RequestID: "pty-old",
		AgentID:   agentcli.KindAgy,
		Cwd:       subProject,
		Cols:      80,
		Rows:      24,
	})
	ptyOldReady := recvAgent(t)
	if ptyOldReady.Type != protocol.AgentMsgPtyReady || ptyOldReady.RequestID != "pty-old" {
		t.Fatalf("unexpected old pty_ready: %+v", ptyOldReady)
	}

	// Immediately restart PTY while pty-old is still blocked waiting for stdin.
	sendAgent(t, protocol.AgentMessage{
		Type:           protocol.AgentMsgPtyOpen,
		RequestID:      "pty-new",
		AgentID:        agentcli.KindAgy,
		Cwd:            subProject,
		ConversationID: "conv-loopback-1",
		Cols:           100,
		Rows:           30,
	})
	var ptyReady protocol.AgentMessage
	for {
		m := recvAgent(t)
		if m.Type == protocol.AgentMsgPtyOutput {
			continue
		}
		if m.Type == protocol.AgentMsgPtyExit {
			t.Fatalf("received stale pty_exit while restarting PTY: %+v", m)
		}
		ptyReady = m
		break
	}
	if ptyReady.Type != protocol.AgentMsgPtyReady || ptyReady.RequestID != "pty-new" || ptyReady.Cols != 100 || ptyReady.Rows != 30 {
		t.Fatalf("unexpected new pty_ready: %+v", ptyReady)
	}

	sendAgent(t, protocol.AgentMessage{
		Type: protocol.AgentMsgPtyInput,
		Data: protocol.EncodeAgentPtyData([]byte("ping-pty\n")),
	})
	var ptyOut strings.Builder
	gotPtyExit := false
	for !gotPtyExit {
		m := recvAgent(t)
		switch m.Type {
		case protocol.AgentMsgPtyOutput:
			raw, err := protocol.DecodeAgentPtyData(m.Data)
			if err != nil {
				t.Fatalf("decode pty output: %v", err)
			}
			ptyOut.Write(raw)
		case protocol.AgentMsgPtyExit:
			if m.ExitCode != 0 {
				t.Fatalf("pty exit code = %d, want 0", m.ExitCode)
			}
			gotPtyExit = true
		default:
			t.Fatalf("unexpected message during PTY: %+v", m)
		}
	}
	if !strings.Contains(ptyOut.String(), "--conversation conv-loopback-1") || !strings.Contains(ptyOut.String(), "MOCK_PTY_ECHO:ping-pty") {
		t.Fatalf("unexpected PTY output:\n%s", ptyOut.String())
	}

	// 12. Verify mid-session disable immediately blocks list_dirs, history_list, run, and pty_open.
	pol.Enabled = false
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatal(err)
	}
	sendAgent(t, protocol.AgentMessage{Type: protocol.AgentMsgListDirs, RequestID: "dis-dirs", Cwd: allowedRoot})
	if m := recvAgent(t); m.Type != protocol.AgentMsgError || m.ErrorCode != "disabled" {
		t.Fatalf("expected disabled error for list_dirs after mid-session disable, got %+v", m)
	}
	sendAgent(t, protocol.AgentMessage{Type: protocol.AgentMsgHistoryList, RequestID: "dis-hist"})
	if m := recvAgent(t); m.Type != protocol.AgentMsgError || m.ErrorCode != "disabled" {
		t.Fatalf("expected disabled error for history_list after mid-session disable, got %+v", m)
	}
	sendAgent(t, protocol.AgentMessage{Type: protocol.AgentMsgRun, RequestID: "dis-run", RunID: "dis-run", AgentID: agentcli.KindAgy, Cwd: subProject, Prompt: "nope"})
	if m := recvAgent(t); m.Type != protocol.AgentMsgError {
		t.Fatalf("expected error for run after mid-session disable, got %+v", m)
	}
	sendAgent(t, protocol.AgentMessage{Type: protocol.AgentMsgPtyOpen, RequestID: "dis-pty", AgentID: agentcli.KindAgy, Cwd: subProject, Cols: 80, Rows: 24})
	if m := recvAgent(t); m.Type != protocol.AgentMsgError {
		t.Fatalf("expected error for pty_open after mid-session disable, got %+v", m)
	}

	// Final confirmation: zero input events ever reached the injector!
	if got := inj.count.Load(); got != 0 {
		t.Fatalf("input injector received %d events in agent-only session, want 0", got)
	}
}

func TestAgentsCLISubcommands(t *testing.T) {
	dir := t.TempDir()
	policyPath := filepath.Join(dir, "agent-cli-policy.json")
	workDir := filepath.Join(dir, "workspace")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DESKPEER_AGENT_CLI_POLICY_PATH", policyPath)

	var buf bytes.Buffer
	if err := runAgentsCommand([]string{"enable"}, &buf); err != nil {
		t.Fatalf("agents enable: %v", err)
	}
	if err := runAgentsCommand([]string{"allow-dir", workDir}, &buf); err != nil {
		t.Fatalf("agents allow-dir: %v", err)
	}
	if err := runAgentsCommand([]string{"disable", "codex"}, &buf); err != nil {
		t.Fatalf("agents disable codex: %v", err)
	}
	if err := runAgentsCommand([]string{"allow-external", "on"}, &buf); err != nil {
		t.Fatalf("agents allow-external on: %v", err)
	}

	pol, err := agentcli.LoadPolicy(policyPath)
	if err != nil {
		t.Fatal(err)
	}
	if !pol.Enabled || !pol.AllowExternalGuest || len(pol.AllowedRoots) != 1 {
		t.Fatalf("policy after CLI edits = %+v", pol)
	}
	if cfg, ok := pol.FindAgentConfig("codex"); !ok || cfg.Enabled {
		t.Fatalf("expected codex disabled, got ok=%v cfg=%+v", ok, cfg)
	}

	buf.Reset()
	if err := runAgentsCommand([]string{"list", "--json"}, &buf); err != nil {
		t.Fatalf("agents list --json: %v", err)
	}
	if !strings.Contains(buf.String(), `"enabled": true`) {
		t.Fatalf("unexpected list --json output:\n%s", buf.String())
	}

	buf.Reset()
	if err := runAgentsCommand([]string{"detect", "--json"}, &buf); err != nil {
		t.Fatalf("agents detect --json: %v", err)
	}

	if err := runAgentsCommand([]string{"remove-dir", workDir}, &buf); err != nil {
		t.Fatalf("agents remove-dir: %v", err)
	}
	if err := runAgentsCommand([]string{"disable"}, &buf); err != nil {
		t.Fatalf("agents disable: %v", err)
	}
	pol2, err := agentcli.LoadPolicy(policyPath)
	if err != nil {
		t.Fatal(err)
	}
	if pol2.Enabled || len(pol2.AllowedRoots) != 0 {
		t.Fatalf("policy after disable/remove-dir = %+v", pol2)
	}
}

func TestUnattendedAgentOfferFailsClosedWithoutPendingAndOrdering(t *testing.T) {
	serverConn, signalConn, closeSrv := newTestSignalPair(t)
	defer closeSrv()

	target, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	target.DeviceID = "target-1"

	// 1. Fail-closed check: if gate.Approve was granted without pending metadata,
	// handleOfferLocked MUST reject rather than falling back to Desktop + AllPermissions.
	a := &agent{
		identity: target,
		gate:     unattended.NewGate(),
		pending:  make(map[string]*pendingApproval),
		log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	a.setSignalConn(signalConn)
	a.gate.Approve("sess-no-pending", "guest-1")
	offerEnv, _ := protocol.NewEnvelope(protocol.TypeSignalOffer, "sess-no-pending", "guest-1", "target-1", protocol.SignalPayload{
		Type: "offer",
		SDP:  "v=0\r\no=- 0 0 IN IP4 127.0.0.1\r\ns=-\r\nt=0 0\r\n",
	})
	if err := a.handleOfferLocked(offerEnv); err == nil || !strings.Contains(err.Error(), "approval metadata") {
		t.Fatalf("expected fail-closed missing pending error, got: %v", err)
	}

	// Drain reject frame from serverConn.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, _ = serverConn.Read(ctx)

	// 2. Verify handleUnattendedRequest inserts pending agent metadata BEFORE gate.Approve.
	dir := t.TempDir()
	unattendedPath := filepath.Join(dir, "unattended.json")
	if err := unattended.SetPassword(unattendedPath, "123456"); err != nil {
		t.Fatal(err)
	}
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
	a.statePath = unattendedPath
	a.agentPolicyPath = policyPath
	a.agentDetectFn = func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
		return []agentcli.DetectedAgent{{
			ID: agentcli.KindAgy, Kind: agentcli.KindAgy, BinaryPath: mockBin,
			Available: true, Enabled: true, SupportsStream: true, SupportsPTY: true,
		}}
	}
	bundle, err := target.PublicBundle()
	if err != nil {
		t.Fatal(err)
	}
	encPIN, err := securemsg.Encrypt(bundle, []byte("123456"), securemsg.SessionContext("sess-unatt-agent", "guest-2", "target-1"))
	if err != nil {
		t.Fatal(err)
	}
	reqEnv, _ := protocol.NewEnvelope(protocol.TypeSessionRequest, "sess-unatt-agent", "guest-2", "target-1", protocol.SessionRequestPayload{
		Mode:        protocol.SessionModeUnattended,
		SessionKind: protocol.SessionKindAgent,
		Unattended:  encPIN,
	})
	if err := a.handleRequest(reqEnv); err != nil {
		t.Fatalf("handleRequest unattended agent: %v", err)
	}
	kind, perms, found := a.peekPendingForOffer("sess-unatt-agent", "guest-2")
	if !found || kind != protocol.SessionKindAgent || perms != protocol.AgentOnlyPermissions() {
		t.Fatalf("pending metadata mismatch: found=%v kind=%q perms=%+v", found, kind, perms)
	}
}

type capturingTrustPrompter struct {
	gotReq consent.Request
}

func (p *capturingTrustPrompter) Ask(_ context.Context, req consent.Request) (consent.Decision, error) {
	p.gotReq = req
	return consent.Decision{
		Allowed:         true,
		Permissions:     protocol.AllPermissions(),
		TrustController: true,
	}, nil
}

func TestAttendedAgentTrustControllerDoesNotGrantDesktopTrust(t *testing.T) {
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

	prompter := &capturingTrustPrompter{}
	a := &agent{
		identity:        target,
		gate:            unattended.NewGate(),
		prompter:        prompter,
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

	req, _ := protocol.NewEnvelope(protocol.TypeSessionRequest, "s-trust-guard", "ctrl-other", "target-1", protocol.SessionRequestPayload{
		Mode:        protocol.SessionModeAttended,
		SessionKind: protocol.SessionKindAgent,
	})
	if err := a.handleRequest(req); err != nil {
		t.Fatalf("handleRequest: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, _, err := serverConn.Read(ctx); err != nil {
		t.Fatal(err)
	}
	if prompter.gotReq.SessionKind != protocol.SessionKindAgent {
		t.Fatalf("consent.Request.SessionKind = %q, want agent", prompter.gotReq.SessionKind)
	}
	if a.isTrustedController("ctrl-other") {
		t.Fatal("CRITICAL: TrustController on attended agent session granted full desktop trust")
	}
}

func TestAgentGuestPrivacyClosedTombstoneAndShareCapabilities(t *testing.T) {
	dir := t.TempDir()
	allowed := filepath.Join(dir, "work")
	if err := os.MkdirAll(allowed, 0o755); err != nil {
		t.Fatal(err)
	}
	policyPath := filepath.Join(dir, "agent-cli-policy.json")
	historyPath := filepath.Join(dir, "agent-cli-sessions.json")
	pol := agentcli.DefaultPolicy()
	pol.Enabled = true
	pol.AllowExternalGuest = false
	if _, err := pol.AddAllowedRoot(allowed); err != nil {
		t.Fatal(err)
	}
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatal(err)
	}
	if _, err := agentcli.RecordHistory(historyPath, protocol.AgentHistoryItem{
		AgentID:        agentcli.KindAgy,
		Cwd:            allowed,
		ConversationID: "owner-private-conv",
		Title:          "owner secret prompt",
		UpdatedAt:      time.Now().Unix(),
	}); err != nil {
		t.Fatal(err)
	}

	ag := &agent{
		agentPolicyPath:  policyPath,
		agentHistoryPath: historyPath,
		log:              slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	// Share-only client.hello must omit agent_cli when AllowExternalGuest=false.
	shareCapsOff := ag.agentHelloCapabilitiesForShare([]string{"screen"})
	for _, c := range shareCapsOff {
		if c == protocol.CapabilityAgentCLI {
			t.Fatalf("share hello advertised agent_cli while AllowExternalGuest=false: %v", shareCapsOff)
		}
	}
	pol.AllowExternalGuest = true
	_ = agentcli.SavePolicy(policyPath, pol)
	shareCapsOn := ag.agentHelloCapabilitiesForShare([]string{"screen"})
	foundShareCap := false
	for _, c := range shareCapsOn {
		if c == protocol.CapabilityAgentCLI {
			foundShareCap = true
		}
	}
	if !foundShareCap {
		t.Fatalf("share hello omitted agent_cli when Enabled && AllowExternalGuest: %v", shareCapsOn)
	}

	// External guest resume guard: owner conversation_id must be rejected; in-session ID allowed.
	lsCtx, lsCancel := context.WithCancel(context.Background())
	ls := &liveSession{
		agent:        ag,
		controllerID: "guest-99",
		agentOnly:    true,
		permissions:  protocol.AgentOnlyPermissions(),
		ctx:          lsCtx,
		cancel:       lsCancel,
		done:         make(chan struct{}),
	}
	if err := ls.validateGuestConversationResume("owner-private-conv"); err == nil {
		t.Fatal("guest was allowed to resume host owner's private conversation_id")
	}
	ls.recordGuestConvID("guest-own-conv")
	if err := ls.validateGuestConversationResume("guest-own-conv"); err != nil {
		t.Fatalf("guest was blocked from resuming own in-session conversation_id: %v", err)
	}

	// Tombstone check: after stopAgentCLI(), ensureAgentRunner() MUST return nil (no resurrection).
	if r := ls.ensureAgentRunner(); r == nil {
		t.Fatal("expected active runner before close")
	}
	ls.stopAgentCLI()
	if r := ls.ensureAgentRunner(); r != nil {
		t.Fatal("ensureAgentRunner resurrected a new Runner after stopAgentCLI()")
	}
	lsCancel()
}

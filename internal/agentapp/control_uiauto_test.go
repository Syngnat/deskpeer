package agentapp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/identity"
	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
	"syngnat.top/deskpeer/internal/uiauto"
	"syngnat.top/deskpeer/internal/unattended"
	"syngnat.top/deskpeer/internal/vdd"
)

type noopVDDHandle struct {
	stopped atomic.Bool
}

func (h *noopVDDHandle) Stop() { h.stopped.Store(true) }

func TestControlUIWindowsFocusAndTree48KiBFrameCap(t *testing.T) {
	ctrlDC, hostDC, cleanup := newLoopbackControlPair(t)
	defer cleanup()

	type rawControlFrame struct {
		size int
		msg  protocol.ControlMessage
	}
	recvCh := make(chan rawControlFrame, 16)
	ctrlDC.OnMessage(func(msg webrtc.DataChannelMessage) {
		cm, err := session.DecodeControl(msg.Data)
		if err != nil {
			t.Errorf("decode control: %v", err)
			return
		}
		recvCh <- rawControlFrame{size: len(msg.Data), msg: cm}
	})
	awaitReply := func(t *testing.T) rawControlFrame {
		t.Helper()
		select {
		case f := <-recvCh:
			return f
		case <-time.After(4 * time.Second):
			t.Fatal("timed out waiting for control response")
			return rawControlFrame{}
		}
	}

	var focusCalls atomic.Int32
	sess := &liveSession{
		id:             "sess-uiauto-1",
		controllerID:   "ctrl-owner",
		controllerName: "DeskPeer MCP (macbook)",
		ctx:            context.Background(),
		done:           make(chan struct{}),
		permissions:    protocol.Permissions{Screen: false, Mouse: false, Keyboard: false},
		agent: &agent{
			log: slog.New(slog.NewTextHandler(io.Discard, nil)),
			uiListWindowsFn: func(_ context.Context) ([]protocol.UIWindowInfo, error) {
				return []protocol.UIWindowInfo{
					{ID: "0x101", Title: "DeskPeer Settings", App: "DeskPeer.exe", PID: 1200, X: 50, Y: 60, Width: 900, Height: 640, Focused: true},
					{ID: "0x202", Title: "Notes - Notepad", App: "notepad.exe", PID: 2200, X: 200, Y: 180, Width: 600, Height: 400},
				}, nil
			},
			uiFocusWindowFn: func(_ context.Context, winID, query string) (protocol.UIWindowInfo, error) {
				focusCalls.Add(1)
				return protocol.UIWindowInfo{
					ID:      "0x202",
					Title:   "Notes - Notepad",
					App:     "notepad.exe",
					PID:     2200,
					X:       200,
					Y:       180,
					Width:   600,
					Height:  400,
					Focused: true,
				}, nil
			},
			uiInspectTreeFn: func(_ context.Context, opts uiauto.TreeOptions) ([]protocol.UITreeNode, error) {
				// Generate 500 large nodes (~180 KiB raw JSON) to verify the 48 KiB SCTP safe cap.
				nodes := make([]protocol.UITreeNode, 0, 500)
				for i := 0; i < 500; i++ {
					nodes = append(nodes, protocol.UITreeNode{
						ID:      fmt.Sprintf("0x%x", 0x1000+i),
						Role:    "button",
						Name:    fmt.Sprintf("Action Button #%03d — %s", i, strings.Repeat("LabelText", 14)),
						Value:   strings.Repeat("ValuePayload", 16),
						X:       10 + (i%10)*80,
						Y:       20 + (i/10)*32,
						Width:   76,
						Height:  28,
						Enabled: true,
						Depth:   1,
					})
				}
				return nodes, nil
			},
		},
		channels: session.Channels{Control: hostDC},
	}

	// 1. Screen permission gate blocks both windows list and UI tree.
	sess.handleControlUIWindowsRequest(protocol.ControlMessage{
		Type:      protocol.ControlUIWindowsRequest,
		RequestID: "win-denied",
	})
	f := awaitReply(t)
	if f.msg.Type != protocol.ControlError || f.msg.RequestID != "win-denied" || f.msg.Code != protocol.ErrorCodeScreenPermission {
		t.Fatalf("expected screen_permission_required for windows list, got %+v", f.msg)
	}

	sess.handleControlUITreeRequest(protocol.ControlMessage{
		Type:      protocol.ControlUITreeRequest,
		RequestID: "tree-denied",
	})
	f = awaitReply(t)
	if f.msg.Type != protocol.ControlError || f.msg.RequestID != "tree-denied" || f.msg.Code != protocol.ErrorCodeScreenPermission {
		t.Fatalf("expected screen_permission_required for UI tree, got %+v", f.msg)
	}

	// 2. Focus window requires Mouse || Keyboard AND !paused.
	sess.permissions = protocol.Permissions{Screen: true, Mouse: false, Keyboard: false}
	sess.handleControlUIFocusWindow(protocol.ControlMessage{
		Type:        protocol.ControlUIFocusWindow,
		RequestID:   "focus-no-perm",
		WindowQuery: "Notepad",
	})
	f = awaitReply(t)
	if f.msg.Type != protocol.ControlUIFocusResult || f.msg.RequestID != "focus-no-perm" || f.msg.Enabled == nil || *f.msg.Enabled {
		t.Fatalf("expected focus denied without mouse/keyboard perm, got %+v", f.msg)
	}
	if focusCalls.Load() != 0 {
		t.Fatalf("uiFocusWindowFn called %d times without permission", focusCalls.Load())
	}

	sess.permissions = protocol.Permissions{Screen: true, Mouse: true}
	sess.paused.Store(true)
	sess.handleControlUIFocusWindow(protocol.ControlMessage{
		Type:        protocol.ControlUIFocusWindow,
		RequestID:   "focus-paused",
		WindowQuery: "Notepad",
	})
	f = awaitReply(t)
	if f.msg.Type != protocol.ControlUIFocusResult || f.msg.RequestID != "focus-paused" || f.msg.Enabled == nil || *f.msg.Enabled {
		t.Fatalf("expected focus blocked while paused, got %+v", f.msg)
	}
	if focusCalls.Load() != 0 {
		t.Fatalf("uiFocusWindowFn called while input paused")
	}

	// 3. Unpause -> focus succeeds and returns matched window.
	sess.paused.Store(false)
	sess.handleControlUIFocusWindow(protocol.ControlMessage{
		Type:        protocol.ControlUIFocusWindow,
		RequestID:   "focus-ok",
		WindowQuery: "Notepad",
	})
	f = awaitReply(t)
	if f.msg.Type != protocol.ControlUIFocusResult || f.msg.RequestID != "focus-ok" || f.msg.Enabled == nil || !*f.msg.Enabled {
		t.Fatalf("expected focus success, got %+v", f.msg)
	}
	if len(f.msg.UIWindows) != 1 || f.msg.UIWindows[0].ID != "0x202" {
		t.Fatalf("unexpected focused window list: %+v", f.msg.UIWindows)
	}

	// 4. Windows list succeeds when Screen=true.
	sess.handleControlUIWindowsRequest(protocol.ControlMessage{
		Type:      protocol.ControlUIWindowsRequest,
		RequestID: "win-ok",
	})
	f = awaitReply(t)
	if f.msg.Type != protocol.ControlUIWindowsResult || f.msg.RequestID != "win-ok" || len(f.msg.UIWindows) != 2 {
		t.Fatalf("unexpected windows result: %+v", f.msg)
	}

	// 5. UI tree enforces <= 48 KiB SCTP frame ceiling even for 500 verbose nodes.
	sess.handleControlUITreeRequest(protocol.ControlMessage{
		Type:            protocol.ControlUITreeRequest,
		RequestID:       "tree-capped",
		MaxDepth:        6,
		MaxNodes:        500,
		InteractiveOnly: true,
	})
	f = awaitReply(t)
	if f.msg.Type != protocol.ControlUITreeResult || f.msg.RequestID != "tree-capped" {
		t.Fatalf("unexpected tree result header: %+v", f.msg)
	}
	if f.size > controlUIAutoMaxFrameBytes {
		t.Fatalf("ControlUITreeResult frame %d bytes exceeded 48 KiB limit (%d)", f.size, controlUIAutoMaxFrameBytes)
	}
	if len(f.msg.UINodes) == 0 || len(f.msg.UINodes) >= 500 {
		t.Fatalf("expected non-empty trimmed UINodes slice, got %d nodes", len(f.msg.UINodes))
	}
	first := f.msg.UINodes[0]
	if first.CenterX != first.X+first.Width/2 || first.CenterY != first.Y+first.Height/2 {
		t.Fatalf("expected computed CenterX/CenterY on node: %+v", first)
	}
}

func TestControlPrivacyCurtainVirtualDisplayAndMCPAuditThrottle(t *testing.T) {
	ctrlDC, hostDC, cleanup := newLoopbackControlPair(t)
	defer cleanup()

	recvCh := make(chan protocol.ControlMessage, 16)
	ctrlDC.OnMessage(func(msg webrtc.DataChannelMessage) {
		if cm, err := session.DecodeControl(msg.Data); err == nil {
			recvCh <- cm
		}
	})

	curtain := &fakeCurtain{}
	var vddStarts atomic.Int32
	vddHandle := &noopVDDHandle{}
	ag := &agent{
		curtain: curtain,
		log:     slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	ag.headlessVDD.startFn = func(_ vdd.Mode) (headlessVDDHandle, error) {
		vddStarts.Add(1)
		return vddHandle, nil
	}

	// 1. External guest session must be rejected from toggling privacy curtain or virtual display.
	guestSess := &liveSession{
		id:           "sess-guest",
		controllerID: "guest-abc",
		ctx:          context.Background(),
		done:         make(chan struct{}),
		permissions:  protocol.Permissions{Screen: true},
		agent:        ag,
		channels:     session.Channels{Control: hostDC},
	}
	on := true
	guestSess.handleControlPrivacyCurtain(protocol.ControlMessage{
		Type:      protocol.ControlPrivacyCurtain,
		RequestID: "curtain-guest",
		Enabled:   &on,
	})
	select {
	case cm := <-recvCh:
		if cm.Type != protocol.ControlError || cm.RequestID != "curtain-guest" {
			t.Fatalf("expected ControlError for guest privacy curtain, got %+v", cm)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for guest privacy curtain rejection")
	}

	guestSess.handleControlVirtualDisplay(protocol.ControlMessage{
		Type:      protocol.ControlVirtualDisplay,
		RequestID: "vdd-guest",
		Enabled:   &on,
	})
	select {
	case cm := <-recvCh:
		if cm.Type != protocol.ControlError || cm.RequestID != "vdd-guest" {
			t.Fatalf("expected ControlError for guest virtual display, got %+v", cm)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for guest virtual display rejection")
	}
	if curtain.enableCalls != 0 || vddStarts.Load() != 0 {
		t.Fatalf("guest mutated host curtain (%d) or VDD (%d)", curtain.enableCalls, vddStarts.Load())
	}

	// 2. Same-account owner session can toggle privacy curtain and virtual display cleanly.
	ownerSess := &liveSession{
		id:             "sess-owner",
		controllerID:   "ctrl-owner",
		controllerName: "DeskPeer MCP (studio)",
		trusted:        true,
		ctx:            context.Background(),
		done:           make(chan struct{}),
		permissions:    protocol.Permissions{Screen: true, Mouse: true, Keyboard: true},
		agent:          ag,
		channels:       session.Channels{Control: hostDC},
	}
	ownerSess.setActiveCaptureBackend("dxgi")
	if _, err := ag.registerLiveSession(ownerSess); err != nil {
		t.Fatalf("registerLiveSession: %v", err)
	}
	defer ag.unregisterLiveSession(ownerSess)

	ownerSess.handleControlPrivacyCurtain(protocol.ControlMessage{
		Type:    protocol.ControlPrivacyCurtain,
		Enabled: &on,
	})
	if curtain.enableCalls != 1 || !ownerSess.privacyCurtain.Load() {
		t.Fatalf("expected privacy curtain enabled, calls=%d state=%v", curtain.enableCalls, ownerSess.privacyCurtain.Load())
	}
	off := false
	ownerSess.handleControlPrivacyCurtain(protocol.ControlMessage{
		Type:    protocol.ControlPrivacyCurtain,
		Enabled: &off,
	})
	if ownerSess.privacyCurtain.Load() {
		t.Fatal("expected privacy curtain disabled")
	}

	ownerSess.handleControlVirtualDisplay(protocol.ControlMessage{
		Type:    protocol.ControlVirtualDisplay,
		Enabled: &on,
	})
	if vddStarts.Load() != 1 || !ag.isHeadlessVDDActive() {
		t.Fatalf("expected headless VDD active, starts=%d active=%v", vddStarts.Load(), ag.isHeadlessVDDActive())
	}
	ownerSess.handleControlVirtualDisplay(protocol.ControlMessage{
		Type:    protocol.ControlVirtualDisplay,
		Enabled: &off,
	})
	if ag.isHeadlessVDDActive() || !vddHandle.stopped.Load() {
		t.Fatal("expected headless VDD stopped on disable")
	}

	// 3. MCP input audit must ignore mouse moves and throttle rapid clicks/keys to <= 1 per 2s window.
	ownerSess.auditMu.Lock()
	ownerSess.auditEvents = nil
	ownerSess.auditMu.Unlock()

	moveRaw, _ := json.Marshal(input.Event{Type: "mouse", Action: "move", X: 0.5, Y: 0.5})
	clickRaw, _ := json.Marshal(input.Event{Type: "mouse", Action: "down", Button: "left", X: 0.5, Y: 0.5})
	keyRaw, _ := json.Marshal(input.Event{Type: "key", Action: "down", Key: "Enter", Code: 40})
	ownerSess.maybeRecordMCPInputAudit(moveRaw)
	for i := 0; i < 10; i++ {
		ownerSess.maybeRecordMCPInputAudit(clickRaw)
		ownerSess.maybeRecordMCPInputAudit(keyRaw)
	}
	ownerSess.auditMu.Lock()
	gotInputAudits := len(ownerSess.auditEvents)
	ownerSess.auditMu.Unlock()
	if gotInputAudits != 1 {
		t.Fatalf("expected throttled MCP input audit count = 1, got %d", gotInputAudits)
	}
}

func TestOmniDesktopMultiChannelPermissionsGuard(t *testing.T) {
	dir := t.TempDir()
	policyPath := filepath.Join(dir, "agent-cli-policy.json")
	pol := agentcli.DefaultPolicy()
	pol.Enabled = true
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatal(err)
	}

	target, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	target.DeviceID = "target-host"
	srvConn, sigConn, closeSig := newTestSignalPair(t)
	defer closeSig()

	ag := &agent{
		identity:        target,
		gate:            unattended.NewGate(),
		pending:         make(map[string]*pendingApproval),
		agentPolicyPath: policyPath,
		log:             slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	ag.setSignalConn(sigConn)

	// Trusted same-account owner desktop session explicitly requesting Terminal + AgentCLI:
	wantPerms := protocol.AllPermissions()
	wantPerms.AgentCLI = true
	reqEnv, _ := protocol.NewEnvelope(protocol.TypeSessionRequest, "sess-omni-owner", "ctrl-owner", "target-host", protocol.SessionRequestPayload{
		Mode:                 protocol.SessionModeTrusted,
		SessionKind:          protocol.SessionKindDesktop,
		RequestedPermissions: &wantPerms,
		ControllerName:       "DeskPeer MCP",
	})
	if err := ag.handleRequest(reqEnv); err != nil {
		t.Fatalf("handleRequest trusted omni desktop: %v", err)
	}
	_ = readAgentReplyEnvelope(t, srvConn)

	kind, grantedPerms, ok := ag.peekPendingForOffer("sess-omni-owner", "ctrl-owner")
	if !ok || kind != protocol.SessionKindDesktop || !grantedPerms.Terminal || !grantedPerms.AgentCLI {
		t.Fatalf("expected desktop session with Terminal & AgentCLI granted, got ok=%v kind=%q perms=%+v", ok, kind, grantedPerms)
	}

	ownerDesktop := &liveSession{
		agent:        ag,
		id:           "sess-omni-owner",
		controllerID: "ctrl-owner",
		trusted:      true,
		permissions:  grantedPerms,
		done:         make(chan struct{}),
	}
	if !ownerDesktop.terminalAllowed() || !ownerDesktop.agentChannelAllowed() {
		t.Fatalf("expected ownerDesktop terminalAllowed & agentChannelAllowed = true, got term=%v agent=%v",
			ownerDesktop.terminalAllowed(), ownerDesktop.agentChannelAllowed())
	}

	// Untrusted / external guest desktop session MUST NOT allow terminal or agent channels even if permission bits were set.
	guestDesktop := &liveSession{
		agent:        ag,
		id:           "sess-guest-desk",
		controllerID: "guest-999",
		trusted:      false,
		permissions:  grantedPerms,
		done:         make(chan struct{}),
	}
	if guestDesktop.terminalAllowed() || guestDesktop.agentChannelAllowed() {
		t.Fatalf("guest desktop session must block terminal (%v) and agent (%v)",
			guestDesktop.terminalAllowed(), guestDesktop.agentChannelAllowed())
	}
}

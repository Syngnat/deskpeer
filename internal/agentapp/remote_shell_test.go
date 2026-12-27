package agentapp

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/consent"
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/identity"
	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/securemsg"
	"syngnat.top/deskpeer/internal/session"
	"syngnat.top/deskpeer/internal/terminal"
	"syngnat.top/deskpeer/internal/unattended"
	"syngnat.top/deskpeer/internal/winlock"
)

func TestShellCapabilityAdvertisement(t *testing.T) {
	if !hostSupportsRemoteShellFor("windows", false) || !hostSupportsRemoteShellFor("darwin", false) || !hostSupportsRemoteShellFor("linux", false) {
		t.Fatal("expected shell capability supported on windows/darwin/linux")
	}
	if hostSupportsRemoteShellFor("linux", true) || hostSupportsRemoteShellFor("plan9", false) {
		t.Fatal("expected shell capability disabled when DESKPEER_DISABLE_TERMINAL=1 or unsupported OS")
	}

	dir := t.TempDir()
	ag := &agent{agentPolicyPath: filepath.Join(dir, "agent-cli-policy.json")}

	t.Setenv("DESKPEER_DISABLE_TERMINAL", "")
	if caps := ag.agentHelloCapabilities([]string{"screen"}); !slices.Contains(caps, protocol.CapabilityShell) {
		t.Fatalf("agentHelloCapabilities missing %q: %v", protocol.CapabilityShell, caps)
	}
	if caps := ag.agentHelloCapabilitiesForShare([]string{"screen"}); !slices.Contains(caps, protocol.CapabilityShell) {
		t.Fatalf("agentHelloCapabilitiesForShare missing %q: %v", protocol.CapabilityShell, caps)
	}

	t.Setenv("DESKPEER_DISABLE_TERMINAL", "1")
	if caps := ag.agentHelloCapabilities([]string{"screen"}); slices.Contains(caps, protocol.CapabilityShell) {
		t.Fatalf("agentHelloCapabilities advertised %q while disabled: %v", protocol.CapabilityShell, caps)
	}
	if caps := ag.agentHelloCapabilitiesForShare([]string{"screen"}); slices.Contains(caps, protocol.CapabilityShell) {
		t.Fatalf("agentHelloCapabilitiesForShare advertised %q while disabled: %v", protocol.CapabilityShell, caps)
	}
}

func TestShellSessionRequestAuthApprovalAndViewOnlyFailClosed(t *testing.T) {
	target, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	target.DeviceID = "target-1"
	bundle, err := target.PublicBundle()
	if err != nil {
		t.Fatal(err)
	}
	unattPath := filepath.Join(t.TempDir(), "unattended.json")
	if err := unattended.SetPassword(unattPath, "123456"); err != nil {
		t.Fatal(err)
	}

	newTestAgent := func(prompter consent.Prompter) (*agent, func() (protocol.Envelope, protocol.SessionAcceptPayload), func()) {
		serverConn, signalConn, closeSrv := newTestSignalPair(t)
		a := &agent{
			identity:  target,
			gate:      unattended.NewGate(),
			statePath: unattPath,
			prompter:  prompter,
			pending:   make(map[string]*pendingApproval),
			log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		}
		a.setSignalConn(signalConn)
		readReply := func() (protocol.Envelope, protocol.SessionAcceptPayload) {
			env := readAgentReplyEnvelope(t, serverConn)
			var payload protocol.SessionAcceptPayload
			if err := env.DecodePayload(&payload); err != nil {
				t.Fatal(err)
			}
			return env, payload
		}
		return a, readReply, closeSrv
	}

	// 1. Disabled terminal rejects shell session cleanly.
	t.Run("disabled_terminal_rejects", func(t *testing.T) {
		t.Setenv("DESKPEER_DISABLE_TERMINAL", "1")
		a, readReply, closeSrv := newTestAgent(escalatePrompter{})
		defer closeSrv()

		req, _ := protocol.NewEnvelope(protocol.TypeSessionRequest, "s-shell-dis", "ctrl-1", "target-1", protocol.SessionRequestPayload{
			Mode:        protocol.SessionModeTrusted,
			SessionKind: protocol.SessionKindShell,
		})
		if err := a.handleRequest(req); err == nil {
			t.Fatal("expected rejection when DESKPEER_DISABLE_TERMINAL=1")
		}
		reply, payload := readReply()
		if reply.Type != protocol.TypeSessionReject || payload.Accepted {
			t.Fatalf("reply = %s payload=%+v, want reject", reply.Type, payload)
		}
	})

	// 2. Same-account SessionModeTrusted connects directly with ShellOnlyPermissions, Headless=true, no video codecs.
	t.Run("same_account_trusted_shell_accepts", func(t *testing.T) {
		t.Setenv("DESKPEER_DISABLE_TERMINAL", "")
		a, readReply, closeSrv := newTestAgent(nil)
		defer closeSrv()

		req, _ := protocol.NewEnvelope(protocol.TypeSessionRequest, "s-shell-trusted", "ctrl-owner", "target-1", protocol.SessionRequestPayload{
			Mode:        protocol.SessionModeTrusted,
			SessionKind: protocol.SessionKindShell,
		})
		if err := a.handleRequest(req); err != nil {
			t.Fatalf("handleRequest trusted shell: %v", err)
		}
		reply, payload := readReply()
		if reply.Type != protocol.TypeSessionAccept || !payload.Accepted || !payload.Headless || payload.SessionKind != protocol.SessionKindShell || len(payload.VideoCodecs) != 0 {
			t.Fatalf("unexpected trusted shell accept: type=%s payload=%+v", reply.Type, payload)
		}
		kind, perms, found := a.peekPendingForOffer("s-shell-trusted", "ctrl-owner")
		if !found || kind != protocol.SessionKindShell || perms != protocol.ShellOnlyPermissions() {
			t.Fatalf("pending = found:%v kind:%q perms:%+v", found, kind, perms)
		}
	})

	// 3. Same-account unattended PIN connects directly with ShellOnlyPermissions and NO autoUnlockTrusted.
	t.Run("same_account_unattended_pin_shell_accepts_without_auto_unlock", func(t *testing.T) {
		t.Setenv("DESKPEER_DISABLE_TERMINAL", "")
		a, readReply, closeSrv := newTestAgent(nil)
		defer closeSrv()

		enc, err := securemsg.Encrypt(bundle, []byte("123456"), securemsg.SessionContext("s-shell-unatt", "ctrl-owner", "target-1"))
		if err != nil {
			t.Fatal(err)
		}
		req, _ := protocol.NewEnvelope(protocol.TypeSessionRequest, "s-shell-unatt", "ctrl-owner", "target-1", protocol.SessionRequestPayload{
			Mode:        protocol.SessionModeUnattended,
			SessionKind: protocol.SessionKindShell,
			Unattended:  enc,
		})
		if err := a.handleRequest(req); err != nil {
			t.Fatalf("handleRequest unattended shell: %v", err)
		}
		reply, payload := readReply()
		if reply.Type != protocol.TypeSessionAccept || !payload.Headless || payload.SessionKind != protocol.SessionKindShell || len(payload.VideoCodecs) != 0 {
			t.Fatalf("unexpected unattended shell accept: type=%s payload=%+v", reply.Type, payload)
		}
		if _, perms := a.takePendingForOffer("s-shell-unatt", "ctrl-owner"); perms != protocol.ShellOnlyPermissions() {
			t.Fatalf("unattended shell perms = %+v, want ShellOnlyPermissions", perms)
		}
		if a.takeSessionAutoUnlockTrusted("s-shell-unatt", "ctrl-owner") {
			t.Fatal("shellOnly session must never mark autoUnlockTrusted")
		}
	})

	// 4. External guest attempting SessionModeTrusted is rejected.
	t.Run("guest_trusted_mode_rejected", func(t *testing.T) {
		a, readReply, closeSrv := newTestAgent(escalatePrompter{})
		defer closeSrv()
		req, _ := protocol.NewEnvelope(protocol.TypeSessionRequest, "s-shell-guest-trusted", "guest-1", "target-1", protocol.SessionRequestPayload{
			Mode:        protocol.SessionModeTrusted,
			SessionKind: protocol.SessionKindShell,
		})
		if err := a.handleRequest(req); err == nil {
			t.Fatal("expected guest trusted mode rejection")
		}
		reply, _ := readReply()
		if reply.Type != protocol.TypeSessionReject {
			t.Fatalf("reply = %s, want reject", reply.Type)
		}
	})

	// 5. External guest attended MUST go through prompter, ViewOnly is rejected fail-closed.
	t.Run("guest_attended_viewonly_fail_closed", func(t *testing.T) {
		a, readReply, closeSrv := newTestAgent(viewOnlyPrompter{})
		defer closeSrv()
		// Even if guest ID were somehow present in trustedControllers, guest must never auto-bypass!
		a.markTrustedController("guest-1")

		req, _ := protocol.NewEnvelope(protocol.TypeSessionRequest, "s-shell-viewonly", "guest-1", "target-1", protocol.SessionRequestPayload{
			Mode:        protocol.SessionModeAttended,
			SessionKind: protocol.SessionKindShell,
		})
		if err := a.handleRequest(req); err != nil {
			t.Fatalf("handleRequest: %v", err)
		}
		reply, payload := readReply()
		if reply.Type != protocol.TypeSessionReject || payload.Accepted || !strings.Contains(payload.Reason, "Remote Shell") {
			t.Fatalf("view-only approval on Remote Shell was not rejected: type=%s payload=%+v", reply.Type, payload)
		}
		if _, _, found := a.peekPendingForOffer("s-shell-viewonly", "guest-1"); found {
			t.Fatal("rejected view-only shell session must not remain pending")
		}
	})

	// 6. External guest attended approval clamps to ShellOnlyPermissions and never grants desktop trust.
	t.Run("guest_attended_clamps_permissions_and_never_grants_trust", func(t *testing.T) {
		prompter := &capturingTrustPrompter{}
		a, readReply, closeSrv := newTestAgent(prompter)
		defer closeSrv()

		req, _ := protocol.NewEnvelope(protocol.TypeSessionRequest, "s-shell-guest-ok", "guest-2", "target-1", protocol.SessionRequestPayload{
			Mode:        protocol.SessionModeAttended,
			SessionKind: protocol.SessionKindShell,
		})
		if err := a.handleRequest(req); err != nil {
			t.Fatalf("handleRequest: %v", err)
		}
		reply, payload := readReply()
		if reply.Type != protocol.TypeSessionAccept || !payload.Accepted || !payload.Headless || payload.SessionKind != protocol.SessionKindShell || len(payload.VideoCodecs) != 0 {
			t.Fatalf("unexpected guest shell accept: type=%s payload=%+v", reply.Type, payload)
		}
		if prompter.gotReq.SessionKind != protocol.SessionKindShell || prompter.gotReq.Permissions != protocol.ShellOnlyPermissions() {
			t.Fatalf("prompter received wrong request: %+v", prompter.gotReq)
		}
		if _, perms := a.takePendingForOffer("s-shell-guest-ok", "guest-2"); perms != protocol.ShellOnlyPermissions() {
			t.Fatalf("guest shell permissions escalated: %+v", perms)
		}
		if a.isTrustedController("guest-2") {
			t.Fatal("guest shell approval must never grant desktop trust")
		}
	})
}

func TestUIApprovalPrompterRemoteShellIsolationAndViewOnlyRejection(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "host-approval.json")
	commandPath := filepath.Join(dir, "host-approval-command.json")
	prompter := &uiApprovalPrompter{statePath: statePath, commandPath: commandPath}

	// 1. Allow command returns strict ShellOnlyPermissions and TrustController=false.
	t.Run("allow_shell_persists_kind_and_clamps", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		resCh := make(chan consent.Decision, 1)
		errCh := make(chan error, 1)
		go func() {
			d, err := prompter.Ask(ctx, consent.Request{
				SessionID:    "sess-shell-ui-1",
				SessionKind:  protocol.SessionKindShell,
				ControllerID: "guest-1",
				TargetID:     "target-1",
				Permissions:  protocol.ShellOnlyPermissions(),
			})
			resCh <- d
			errCh <- err
		}()
		deadline := time.Now().Add(2 * time.Second)
		for {
			st, err := hostsession.LoadApproval(statePath)
			if err == nil && st.SessionID == "sess-shell-ui-1" {
				if !st.IsShell() || st.SessionKind != protocol.SessionKindShell {
					t.Fatalf("approval state kind = %q, IsShell=%v", st.SessionKind, st.IsShell())
				}
				if st.Permissions != protocol.ShellOnlyPermissions() {
					t.Fatalf("approval state perms = %+v, want ShellOnlyPermissions", st.Permissions)
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("timed out waiting for host-approval.json")
			}
			time.Sleep(15 * time.Millisecond)
		}
		if err := hostsession.RequestApprovalDecisionFull(commandPath, "sess-shell-ui-1", hostsession.ActionAllow, protocol.ShellOnlyPermissions(), true); err != nil {
			t.Fatal(err)
		}
		d := <-resCh
		if err := <-errCh; err != nil {
			t.Fatal(err)
		}
		if !d.Allowed || d.Permissions != protocol.ShellOnlyPermissions() || d.TrustController {
			t.Fatalf("unexpected shell UI decision: %+v", d)
		}
	})

	// 2. View-only command (Screen=true, Terminal=false) MUST be rejected fail-closed!
	t.Run("view_only_rejected", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		resCh := make(chan consent.Decision, 1)
		errCh := make(chan error, 1)
		go func() {
			d, err := prompter.Ask(ctx, consent.Request{
				SessionID:    "sess-shell-ui-vo",
				SessionKind:  protocol.SessionKindShell,
				ControllerID: "guest-1",
				TargetID:     "target-1",
				Permissions:  protocol.ShellOnlyPermissions(),
			})
			resCh <- d
			errCh <- err
		}()
		deadline := time.Now().Add(2 * time.Second)
		for {
			if st, err := hostsession.LoadApproval(statePath); err == nil && st.SessionID == "sess-shell-ui-vo" {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("timed out waiting for host-approval.json")
			}
			time.Sleep(15 * time.Millisecond)
		}
		if err := hostsession.RequestApprovalDecisionFull(commandPath, "sess-shell-ui-vo", hostsession.ActionAllow, protocol.Permissions{Screen: true}, false); err != nil {
			t.Fatal(err)
		}
		d := <-resCh
		if err := <-errCh; err != nil {
			t.Fatal(err)
		}
		if d.Allowed {
			t.Fatalf("expected view-only shell UI approval to fail closed, got %+v", d)
		}
	})
}

type noopClipBackend struct {
	reads  atomic.Int32
	writes atomic.Int32
}

func (b *noopClipBackend) Read() (clipboard.Kind, []byte, error) {
	b.reads.Add(1)
	return clipboard.KindText, []byte("secret"), nil
}

func (b *noopClipBackend) Write(clipboard.Kind, []byte) error {
	b.writes.Add(1)
	return nil
}

func TestShellOnlySessionHostIsolation(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "host-session.json")
	policyPath := filepath.Join(dir, "host-policy.json")
	if err := hostsession.SavePolicy(policyPath, hostsession.Policy{
		PrivacyCurtain:       true,
		AutoUnlock:           true,
		AutoLockOnDisconnect: true,
	}); err != nil {
		t.Fatal(err)
	}
	curtain := &fakeCurtain{}
	var lockCalls atomic.Int32
	a := &agent{
		hostStatePath:  statePath,
		hostPolicyPath: policyPath,
		curtain:        curtain,
		lockScreen: func() error {
			lockCalls.Add(1)
			return nil
		},
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	lsCtx, lsCancel := context.WithCancel(context.Background())
	ls := &liveSession{
		agent:        a,
		id:           "sess-shell-iso",
		controllerID: "ctrl-owner",
		trusted:      true,
		headless:     true,
		shellOnly:    true,
		permissions:  protocol.ShellOnlyPermissions(),
		ctx:          lsCtx,
		cancel:       lsCancel,
		done:         make(chan struct{}),
	}
	ls.clipboardEnabled.Store(true)
	a.current = ls

	ls.startHostPresence()
	state, err := hostsession.LoadState(statePath)
	if err != nil {
		t.Fatalf("LoadState: %v", err)
	}
	if !state.Active || !state.IsShell() || state.SessionKind != protocol.SessionKindShell {
		t.Fatalf("host state = %+v, want active shell", state)
	}
	if curtain.enableCalls != 0 || curtain.Active() {
		t.Fatalf("shellOnly session enabled privacy curtain: calls=%d active=%v", curtain.enableCalls, curtain.Active())
	}

	// Desktop control commands must be no-ops on shellOnly.
	a.setHostPrivacyCurtain(ls.id, true)
	a.setHostInputPaused(ls.id, true)
	a.setHostLocalPriority(ls.id, true)
	a.updateHostPermissions(ls.id, protocol.AllPermissions())
	if curtain.enableCalls != 0 || ls.paused.Load() || ls.localPriority.Load() || ls.currentPermissions() != protocol.ShellOnlyPermissions() {
		t.Fatalf("desktop host commands mutated shellOnly session: curtain=%d paused=%v prio=%v perms=%+v",
			curtain.enableCalls, ls.paused.Load(), ls.localPriority.Load(), ls.currentPermissions())
	}

	// Input, video, and clipboard auto-sync must all be blocked on shellOnly.
	if ls.inputAllowed("mouse") || ls.inputAllowed("key") {
		t.Fatal("shellOnly session allowed input")
	}
	ls.startVideo()
	if ls.videoRTP.Load() {
		t.Fatal("shellOnly session started video")
	}
	cb := &noopClipBackend{}
	ls.pollClipboardOnce(cb, nil, false, nil, nil)
	ls.handleClipboardWithBackend(session.EncodeFrame(byte(clipboard.KindText), []byte("hello")), cb)
	if cb.reads.Load() != 0 || cb.writes.Load() != 0 {
		t.Fatalf("shellOnly session touched host clipboard: reads=%d writes=%d", cb.reads.Load(), cb.writes.Load())
	}

	// Closing shellOnly must NOT auto-lock host workstation.
	ls.close()
	if lockCalls.Load() != 0 {
		t.Fatalf("shellOnly disconnect triggered auto-lock (%d times)", lockCalls.Load())
	}
}

func TestRemoteShellMultiShellOpenSwitchSetDefaultAndGuestPermissions(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("Unix PTY loopback runs on linux and darwin")
	}
	base := t.TempDir()
	policyPath := filepath.Join(base, "host-policy.json")

	shellA := filepath.Join(base, "shell-a.sh")
	shellB := filepath.Join(base, "shell-b.sh")
	scriptA := `#!/bin/sh
printf 'READY_SHELL_A\n'
while read line; do
  printf 'A_ECHO:%s\n' "$line"
  [ "$line" = "bye" ] && exit 0
done
`
	scriptB := `#!/bin/sh
printf 'READY_SHELL_B\n'
read line
printf 'B_ECHO:%s\n' "$line"
exit 0
`
	if err := os.WriteFile(shellA, []byte(scriptA), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shellB, []byte(scriptB), 0o755); err != nil {
		t.Fatal(err)
	}

	discoverMock := func(defaultID string) []protocol.ShellProfile {
		def := strings.ToLower(strings.TrimSpace(defaultID))
		if def == "" {
			def = "shell-a"
		}
		return []protocol.ShellProfile{
			{ID: "shell-a", Name: "Shell A", Path: shellA, IsDefault: def == "shell-a"},
			{ID: "shell-b", Name: "Shell B", Path: shellB, IsDefault: def == "shell-b"},
		}
	}

	openShellLoopback := func(t *testing.T, controllerID string, trusted bool) (*liveSession, *webrtc.DataChannel, *webrtc.DataChannel, chan protocol.ControlMessage, chan protocol.TerminalMessage, *countingInjector, func()) {
		t.Helper()
		inj := &countingInjector{}
		ag := &agent{
			injector:        inj,
			hostPolicyPath:  policyPath,
			shellDiscoverFn: discoverMock,
			log:             slog.New(slog.NewTextHandler(io.Discard, nil)),
		}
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
			id:           "sess-shell-" + protocol.NewID(),
			controllerID: controllerID,
			trusted:      trusted,
			headless:     true,
			shellOnly:    true,
			permissions:  protocol.ShellOnlyPermissions(),
			ctx:          lsCtx,
			cancel:       lsCancel,
			done:         make(chan struct{}),
		}
		pcAgent.OnDataChannel(ls.attachDataChannel)

		dcCtrl, err := pcCtrl.CreateDataChannel(protocol.DataChannelControl, nil)
		if err != nil {
			t.Fatal(err)
		}
		dcTerm, err := pcCtrl.CreateDataChannel(protocol.DataChannelTerminal, nil)
		if err != nil {
			t.Fatal(err)
		}
		dcInput, err := pcCtrl.CreateDataChannel(protocol.DataChannelInput, nil)
		if err != nil {
			t.Fatal(err)
		}

		ctrlCh := make(chan protocol.ControlMessage, 16)
		termCh := make(chan protocol.TerminalMessage, 128)
		dcCtrl.OnMessage(func(msg webrtc.DataChannelMessage) {
			if cm, err := session.DecodeControl(msg.Data); err == nil {
				ctrlCh <- cm
			}
		})
		dcTerm.OnMessage(func(msg webrtc.DataChannelMessage) {
			var tm protocol.TerminalMessage
			if err := json.Unmarshal(msg.Data, &tm); err == nil {
				termCh <- tm
			}
		})
		termOpen := make(chan struct{}, 1)
		dcTerm.OnOpen(func() { termOpen <- struct{}{} })
		inputOpen := make(chan struct{}, 1)
		dcInput.OnOpen(func() { inputOpen <- struct{}{} })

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
		for _, ch := range []chan struct{}{termOpen, inputOpen} {
			select {
			case <-ch:
			case <-time.After(8 * time.Second):
				t.Fatal("timed out waiting for shell DataChannels to open")
			}
		}
		cleanup := func() {
			ls.close()
			_ = pcCtrl.Close()
			_ = pcAgent.Close()
		}
		return ls, dcTerm, dcInput, ctrlCh, termCh, inj, cleanup
	}

	sendTerm := func(t *testing.T, dc *webrtc.DataChannel, msg protocol.TerminalMessage) {
		t.Helper()
		raw, err := json.Marshal(msg)
		if err != nil {
			t.Fatal(err)
		}
		if err := dc.SendText(string(raw)); err != nil {
			t.Fatal(err)
		}
	}
	recvTerm := func(t *testing.T, ch chan protocol.TerminalMessage) protocol.TerminalMessage {
		t.Helper()
		select {
		case m := <-ch:
			return m
		case <-time.After(8 * time.Second):
			t.Fatal("timed out waiting for terminal message")
			return protocol.TerminalMessage{}
		}
	}

	// 1. Same-account owner session: initial shells push, multi-shell open/switch with request_id isolation, invalid shell_id rejection, set_default persistence.
	t.Run("owner_multi_shell_switch_and_set_default", func(t *testing.T) {
		_, dcTerm, dcInput, ctrlCh, termCh, inj, cleanup := openShellLoopback(t, "ctrl-owner", true)
		defer cleanup()

		// Verify control channel receives ShellOnlyPermissions and terminal.mode.
		var sawPerms, sawTermMode bool
		ctrlDeadline := time.After(5 * time.Second)
		for !sawPerms || !sawTermMode {
			select {
			case cm := <-ctrlCh:
				if cm.Type == protocol.ControlPermissions && cm.Permissions != nil {
					if *cm.Permissions != protocol.ShellOnlyPermissions() {
						t.Fatalf("permissions = %+v, want ShellOnlyPermissions", *cm.Permissions)
					}
					sawPerms = true
				}
				if cm.Type == protocol.ControlTerminalMode && cm.Enabled != nil && *cm.Enabled {
					sawTermMode = true
				}
			case <-ctrlDeadline:
				t.Fatalf("missing control frames: perms=%v termMode=%v", sawPerms, sawTermMode)
			}
		}

		// Verify input channel injects zero events.
		keyEvt, _ := json.Marshal(input.Event{Type: "key", Action: "down", Key: "a"})
		_ = dcInput.Send(keyEvt)

		// Initial automatic TerminalMsgShells arrives on channel open with CanManageShells=true.
		initShells := recvTerm(t, termCh)
		if initShells.Type != protocol.TerminalMsgShells || len(initShells.Shells) != 2 || !initShells.CanManageShells {
			t.Fatalf("unexpected initial shells frame: %+v", initShells)
		}

		// Explicit shells query echoes RequestID.
		sendTerm(t, dcTerm, protocol.TerminalMessage{Type: protocol.TerminalMsgShells, RequestID: "list-1"})
		listResp := recvTerm(t, termCh)
		if listResp.Type != protocol.TerminalMsgShells || listResp.RequestID != "list-1" || len(listResp.Shells) != 2 {
			t.Fatalf("unexpected shells query reply: %+v", listResp)
		}

		// Open shell-a with RequestID="open-a".
		sendTerm(t, dcTerm, protocol.TerminalMessage{
			Type: protocol.TerminalMsgOpen, RequestID: "open-a", ShellID: "shell-a", Cols: 90, Rows: 28,
		})
		readyA := recvTerm(t, termCh)
		if readyA.Type != protocol.TerminalMsgReady || readyA.RequestID != "open-a" || readyA.ShellID != "shell-a" || readyA.Shell != shellA || !readyA.CanManageShells || len(readyA.Shells) != 2 {
			t.Fatalf("unexpected readyA: %+v", readyA)
		}
		var outA strings.Builder
		for !strings.Contains(outA.String(), "READY_SHELL_A") {
			m := recvTerm(t, termCh)
			if m.Type == protocol.TerminalMsgOutput {
				if m.RequestID != "open-a" || m.ShellID != "shell-a" {
					t.Fatalf("output A missing generation tags: %+v", m)
				}
				if raw, err := protocol.DecodeTerminalData(m.Data); err == nil {
					outA.Write(raw)
				}
			}
		}

		// Invalid shell_id (including arbitrary path injection attempt!) MUST fail closed with shell_not_found AND preserve running shell-a!
		for _, badID := range []string{"/bin/sh", `C:\Windows\System32\cmd.exe`, "nonexistent-shell"} {
			sendTerm(t, dcTerm, protocol.TerminalMessage{
				Type: protocol.TerminalMsgOpen, RequestID: "open-bad", ShellID: badID, Cols: 80, Rows: 24,
			})
			errFrame := recvTerm(t, termCh)
			if errFrame.Type != protocol.TerminalMsgError || errFrame.RequestID != "open-bad" || errFrame.ErrorCode != "shell_not_found" {
				t.Fatalf("bad shell_id %q reply = %+v, want shell_not_found", badID, errFrame)
			}
		}

		// Switch cleanly from running shell-a -> shell-b: old shell-a MUST be closed with ZERO stale exit frame!
		sendTerm(t, dcTerm, protocol.TerminalMessage{
			Type: protocol.TerminalMsgOpen, RequestID: "open-b", ShellID: "shell-b", Cols: 110, Rows: 32,
		})
		for {
			m := recvTerm(t, termCh)
			if m.Type == protocol.TerminalMsgOutput && m.RequestID == "open-a" {
				continue
			}
			if m.Type == protocol.TerminalMsgExit && m.RequestID == "open-a" {
				t.Fatalf("received stale exit from replaced shell-a: %+v", m)
			}
			if m.Type != protocol.TerminalMsgReady || m.RequestID != "open-b" || m.ShellID != "shell-b" || m.Cols != 110 || m.Rows != 32 {
				t.Fatalf("unexpected readyB: %+v", m)
			}
			break
		}

		// Send input to shell-b and verify output + exit echo RequestID="open-b".
		sendTerm(t, dcTerm, protocol.TerminalMessage{
			Type: protocol.TerminalMsgInput, RequestID: "open-b",
			Data: protocol.EncodeTerminalData([]byte("hello-b\n")),
		})
		var outB strings.Builder
		for {
			m := recvTerm(t, termCh)
			if m.Type == protocol.TerminalMsgOutput {
				if m.RequestID != "open-b" {
					t.Fatalf("stale output leaked after switch: %+v", m)
				}
				if raw, err := protocol.DecodeTerminalData(m.Data); err == nil {
					outB.Write(raw)
				}
				continue
			}
			if m.Type == protocol.TerminalMsgExit {
				if m.RequestID != "open-b" || m.ShellID != "shell-b" || m.Code != 0 {
					t.Fatalf("unexpected exitB: %+v", m)
				}
				break
			}
			t.Fatalf("unexpected message during shell-b: %+v", m)
		}
		if !strings.Contains(outB.String(), "B_ECHO:hello-b") {
			t.Fatalf("shell-b output missing echo: %q", outB.String())
		}

		// Owner set_default -> persists host-policy.json and replies with fresh shells!
		sendTerm(t, dcTerm, protocol.TerminalMessage{
			Type: protocol.TerminalMsgSetDefault, RequestID: "set-def-b", ShellID: "shell-b",
		})
		defReply := recvTerm(t, termCh)
		if defReply.Type != protocol.TerminalMsgShells || defReply.RequestID != "set-def-b" || defReply.DefaultShell != "shell-b" || !defReply.CanManageShells {
			t.Fatalf("unexpected set_default reply: %+v", defReply)
		}
		pol, err := hostsession.LoadPolicy(policyPath)
		if err != nil {
			t.Fatal(err)
		}
		if pol.DefaultShell != "shell-b" {
			t.Fatalf("persisted DefaultShell = %q, want shell-b", pol.DefaultShell)
		}

		// Invalid shell_id on set_default fails closed with shell_not_found and preserves persisted default.
		sendTerm(t, dcTerm, protocol.TerminalMessage{
			Type: protocol.TerminalMsgSetDefault, RequestID: "set-def-bad", ShellID: "not-a-shell",
		})
		badDef := recvTerm(t, termCh)
		if badDef.Type != protocol.TerminalMsgError || badDef.RequestID != "set-def-bad" || badDef.ErrorCode != "shell_not_found" {
			t.Fatalf("invalid set_default reply = %+v, want shell_not_found", badDef)
		}
		if pol2, _ := hostsession.LoadPolicy(policyPath); pol2.DefaultShell != "shell-b" {
			t.Fatalf("invalid set_default corrupted DefaultShell: %q", pol2.DefaultShell)
		}

		// Owner can reset default back to Auto ("").
		sendTerm(t, dcTerm, protocol.TerminalMessage{
			Type: protocol.TerminalMsgSetDefault, RequestID: "set-def-auto", ShellID: "",
		})
		autoReply := recvTerm(t, termCh)
		if autoReply.Type != protocol.TerminalMsgShells || autoReply.RequestID != "set-def-auto" || autoReply.DefaultShell != "" {
			t.Fatalf("reset default reply = %+v", autoReply)
		}
		if pol3, _ := hostsession.LoadPolicy(policyPath); pol3.DefaultShell != "" {
			t.Fatalf("persisted DefaultShell after Auto reset = %q, want empty", pol3.DefaultShell)
		}

		if inj.count.Load() != 0 {
			t.Fatalf("shellOnly session injected %d desktop input events, want 0", inj.count.Load())
		}
	})

	// 2. External guest session: CanManageShells=false, can switch shells, FORBIDDEN from set_default!
	t.Run("guest_can_switch_shells_but_cannot_set_default", func(t *testing.T) {
		if err := hostsession.SavePolicy(policyPath, hostsession.Policy{DefaultShell: "shell-a"}); err != nil {
			t.Fatal(err)
		}
		_, dcTerm, _, _, termCh, _, cleanup := openShellLoopback(t, "guest-shell-1", false)
		defer cleanup()

		initShells := recvTerm(t, termCh)
		if initShells.Type != protocol.TerminalMsgShells || initShells.CanManageShells || initShells.DefaultShell != "shell-a" {
			t.Fatalf("guest initial shells = %+v, want CanManageShells=false DefaultShell=shell-a", initShells)
		}

		// Guest attempts set_default -> MUST fail with forbidden without modifying policy!
		sendTerm(t, dcTerm, protocol.TerminalMessage{
			Type: protocol.TerminalMsgSetDefault, RequestID: "guest-set-def", ShellID: "shell-b",
		})
		forb := recvTerm(t, termCh)
		if forb.Type != protocol.TerminalMsgError || forb.RequestID != "guest-set-def" || forb.ErrorCode != "forbidden" {
			t.Fatalf("guest set_default reply = %+v, want forbidden", forb)
		}
		if pol, _ := hostsession.LoadPolicy(policyPath); pol.DefaultShell != "shell-a" {
			t.Fatalf("guest set_default mutated host-policy.json: %q", pol.DefaultShell)
		}

		// Guest CAN open shell-b cleanly with CanManageShells=false.
		sendTerm(t, dcTerm, protocol.TerminalMessage{
			Type: protocol.TerminalMsgOpen, RequestID: "guest-open-b", ShellID: "shell-b", Cols: 80, Rows: 24,
		})
		ready := recvTerm(t, termCh)
		if ready.Type != protocol.TerminalMsgReady || ready.RequestID != "guest-open-b" || ready.ShellID != "shell-b" || ready.CanManageShells {
			t.Fatalf("guest open shell-b ready = %+v", ready)
		}
	})
}

func TestTerminalErrorCodeMapsLocalSystemErrors(t *testing.T) {
	if got := terminalErrorCode(terminal.ErrShellNotFound); got != "shell_not_found" {
		t.Fatalf("ErrShellNotFound -> %q", got)
	}
	for _, err := range []error{
		agentcli.ErrNoActiveConsoleUser,
		winlock.ErrConsoleUserMismatch,
		terminal.ErrSystemTerminalDenied,
	} {
		if got := terminalErrorCode(err); got != "no_active_console_user" {
			t.Fatalf("terminalErrorCode(%v) = %q, want no_active_console_user", err, got)
		}
	}
	if got := terminalErrorCode(winlock.ErrReparsePointPath); got != "policy_error" {
		t.Fatalf("ErrReparsePointPath -> %q", got)
	}
}

func TestDesktopTrustedSessionDoesNotPushUnsolicitedTerminalShells(t *testing.T) {
	policyPath := filepath.Join(t.TempDir(), "host-policy.json")
	var discoverCalls atomic.Int32
	discoverMock := func(defaultShell string) []protocol.ShellProfile {
		discoverCalls.Add(1)
		return []protocol.ShellProfile{
			{ID: "pwsh", Name: "PowerShell 7", Path: "pwsh", IsDefault: true},
		}
	}
	ag := &agent{
		hostPolicyPath:  policyPath,
		shellDiscoverFn: discoverMock,
		log:             slog.New(slog.NewTextHandler(io.Discard, nil)),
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
	perms := protocol.DefaultAttendedPermissions()
	perms.Terminal = true
	ls := &liveSession{
		agent:        ag,
		id:           "sess-desktop-trusted-" + protocol.NewID(),
		controllerID: "ctrl-owner-1",
		trusted:      true,
		headless:     false,
		shellOnly:    false,
		permissions:  perms,
		ctx:          lsCtx,
		cancel:       lsCancel,
		done:         make(chan struct{}),
	}
	defer ls.close()
	pcAgent.OnDataChannel(ls.attachDataChannel)

	dcTerm, err := pcCtrl.CreateDataChannel(protocol.DataChannelTerminal, nil)
	if err != nil {
		t.Fatal(err)
	}
	termCh := make(chan protocol.TerminalMessage, 8)
	dcTerm.OnMessage(func(msg webrtc.DataChannelMessage) {
		var tm protocol.TerminalMessage
		if err := json.Unmarshal(msg.Data, &tm); err == nil {
			termCh <- tm
		}
	})
	termOpen := make(chan struct{}, 1)
	dcTerm.OnOpen(func() { termOpen <- struct{}{} })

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
	case <-termOpen:
	case <-time.After(8 * time.Second):
		t.Fatal("timed out waiting for terminal DataChannel open")
	}

	// Same-account trusted Desktop session MUST NOT push unsolicited TerminalMsgShells on open
	// (otherwise mobile/desktop clients interpret it as headless CLI mode), while an explicit
	// on-demand shells request (e.g. MCP desktop/omni) MUST still be honored. Because the
	// terminal DataChannel is ordered, asserting that the very first frame carries mcp-list-1
	// and discoverCalls == 1 deterministically proves zero unsolicited push occurred.
	raw, _ := json.Marshal(protocol.TerminalMessage{Type: protocol.TerminalMsgShells, RequestID: "mcp-list-1"})
	if err := dcTerm.SendText(string(raw)); err != nil {
		t.Fatalf("send explicit shells request: %v", err)
	}
	select {
	case reply := <-termCh:
		if reply.Type != protocol.TerminalMsgShells || reply.RequestID != "mcp-list-1" || len(reply.Shells) != 1 {
			t.Fatalf("first terminal frame must be the explicit mcp-list-1 reply (no unsolicited push), got: %+v", reply)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for explicit shells reply on trusted desktop session")
	}
	if got := discoverCalls.Load(); got != 1 {
		t.Fatalf("shellDiscoverFn calls = %d, want 1 (explicit request only, no unsolicited OnOpen push)", got)
	}
}

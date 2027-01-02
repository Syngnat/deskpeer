package agentapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/guestcode"
	"syngnat.top/deskpeer/internal/identity"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/securemsg"
	"syngnat.top/deskpeer/internal/unattended"
	"syngnat.top/deskpeer/internal/winlock"
)

func TestResolveAddRootDirWrapsFSAndStripsVerbatimPrefix(t *testing.T) {
	// Verify Windows extended-length verbatim path stripping across drive, UNC, and non-drive paths.
	cases := []struct {
		in   string
		want string
	}{
		{in: `\\?\C:\Users\alice\proj`, want: `C:\Users\alice\proj`},
		{in: `\\?\D:`, want: `D:`},
		{in: `\\?\UNC\fileserver\share\repo`, want: `\\fileserver\share\repo`},
		{in: `\\?\Volume{1234}\foo`, want: `\\?\Volume{1234}\foo`},
		{in: `/Users/alice/proj`, want: `/Users/alice/proj`},
	}
	for _, tc := range cases {
		if got := stripAgentWindowsVerbatimPrefix(tc.in); got != tc.want {
			t.Fatalf("stripAgentWindowsVerbatimPrefix(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	dir := t.TempDir()
	var called atomic.Bool
	got, err := resolveAddRootDirWithFS(dir, "", func(fn func() error) error {
		called.Store(true)
		return fn()
	})
	if err != nil {
		t.Fatalf("resolveAddRootDirWithFS: %v", err)
	}
	if !called.Load() {
		t.Fatal("resolveAddRootDirWithFS did not execute FS checks inside console-user FS wrapper")
	}
	if got == "" {
		t.Fatal("expected resolved real path")
	}

	// If impersonation fails (e.g. console user mismatch), fail closed without touching FS.
	if _, err := resolveAddRootDirWithFS(dir, "", func(func() error) error {
		return winlock.ErrConsoleUserMismatch
	}); !errors.Is(err, winlock.ErrConsoleUserMismatch) {
		t.Fatalf("expected ErrConsoleUserMismatch, got %v", err)
	}
	if code := agentCLIErrorCode(winlock.ErrConsoleUserMismatch); code != "no_active_console_user" {
		t.Fatalf("agentCLIErrorCode(ErrConsoleUserMismatch) = %q, want no_active_console_user", code)
	}
	if code := agentCLIErrorCode(winlock.ErrReparsePointPath); code != "policy_error" {
		t.Fatalf("agentCLIErrorCode(ErrReparsePointPath) = %q, want policy_error", code)
	}
}

func TestFailedAgentRunPreservesActivePTY(t *testing.T) {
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
printf 'PTY_ALIVE\n'
read line
printf 'PTY_ECHO:%s\n' "$line"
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
		agentDetectFn: func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
			return []agentcli.DetectedAgent{
				{
					ID: agentcli.KindAgy, Name: "Mock Agy", Kind: agentcli.KindAgy,
					BinaryPath: mockCLI, Available: true, Enabled: true,
					SupportsStream: true, SupportsPTY: true,
				},
				{
					ID: "ptyonly", Name: "PTY Only", Kind: agentcli.KindCustom,
					Custom: true, CustomMode: agentcli.CustomModePTYOnly,
					BinaryPath: mockCLI, Available: true, Enabled: true,
					SupportsStream: false, SupportsPTY: true,
				},
			}
		},
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	_, dc, ch, cleanup := newAgentLoopbackPair(t, ag, "ctrl-owner", true)
	defer cleanup()

	if m := recvAgentWire(t, ch); m.Type != protocol.AgentMsgCatalog {
		t.Fatalf("expected initial catalog, got %+v", m)
	}

	// 1. Open healthy PTY.
	sendAgentWire(t, dc, protocol.AgentMessage{
		Type: protocol.AgentMsgPtyOpen, RequestID: "pty-keep-1",
		AgentID: agentcli.KindAgy, Cwd: allowed, Cols: 80, Rows: 24,
	})
	if m := recvAgentWire(t, ch); m.Type != protocol.AgentMsgPtyReady || m.RequestID != "pty-keep-1" {
		t.Fatalf("expected pty_ready(pty-keep-1), got %+v", m)
	}

	// 2. Send a run that fails pre-flight validation inside runner.RunStream (stream_not_supported).
	// B-4: MUST NOT tear down the live PTY writer!
	sendAgentWire(t, dc, protocol.AgentMessage{
		Type: protocol.AgentMsgRun, RequestID: "run-fail-1", RunID: "run-fail-1",
		AgentID: "ptyonly", Cwd: allowed, Prompt: "should fail preflight",
	})
	for {
		m := recvAgentWire(t, ch)
		if m.Type == protocol.AgentMsgPtyOutput || m.Type == protocol.AgentMsgTaskUpdate ||
			(m.Type == protocol.AgentMsgEvent && m.Event != nil && m.Event.Kind == protocol.AgentEventStatus) {
			continue
		}
		if m.Type != protocol.AgentMsgError || m.ErrorCode != "stream_not_supported" || m.RunID != "run-fail-1" {
			t.Fatalf("expected stream_not_supported error, got %+v", m)
		}
		break
	}

	// 3. Also send a run with an invalid mode rejected by BuildStreamCmd inside RunStream.
	sendAgentWire(t, dc, protocol.AgentMessage{
		Type: protocol.AgentMsgRun, RequestID: "run-fail-2", RunID: "run-fail-2",
		AgentID: agentcli.KindAgy, Cwd: allowed, Mode: "invalid-mode-value", Prompt: "bad mode",
	})
	for {
		m := recvAgentWire(t, ch)
		if m.Type == protocol.AgentMsgPtyOutput || m.Type == protocol.AgentMsgTaskUpdate ||
			(m.Type == protocol.AgentMsgEvent && m.Event != nil && m.Event.Kind == protocol.AgentEventStatus) {
			continue
		}
		if m.Type != protocol.AgentMsgError || m.RunID != "run-fail-2" {
			t.Fatalf("expected error for invalid mode, got %+v", m)
		}
		break
	}

	// 4. Verify original PTY is STILL alive and responds to pty_input!
	sendAgentWire(t, dc, protocol.AgentMessage{
		Type: protocol.AgentMsgPtyInput, RequestID: "pty-in-1",
		Data: protocol.EncodeAgentPtyData([]byte("survived\n")),
	})
	var out strings.Builder
	for {
		m := recvAgentWire(t, ch)
		if m.Type == protocol.AgentMsgError {
			t.Fatalf("active PTY was broken by failed run: %+v", m)
		}
		if m.Type == protocol.AgentMsgPtyOutput {
			if raw, err := protocol.DecodeAgentPtyData(m.Data); err == nil {
				out.Write(raw)
			}
			continue
		}
		if m.Type == protocol.AgentMsgPtyExit {
			if m.RequestID != "pty-keep-1" || m.ExitCode != 0 {
				t.Fatalf("unexpected pty_exit: %+v", m)
			}
			break
		}
	}
	if !strings.Contains(out.String(), "PTY_ECHO:survived") {
		t.Fatalf("PTY output missing echo after failed runs: %q", out.String())
	}
}

func TestExecAgentPtyCloseWithZeroActiveEpochHonorsCutoff(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("Unix PTY test runs on linux and darwin")
	}
	base := t.TempDir()
	allowed := filepath.Join(base, "work")
	if err := os.MkdirAll(allowed, 0o755); err != nil {
		t.Fatal(err)
	}
	mockCLI := filepath.Join(base, "mock-agy")
	if err := os.WriteFile(mockCLI, []byte("#!/bin/sh\nsleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	runner := agentcli.NewRunner()
	defer runner.Close()
	sess, err := runner.OpenPTY(agentcli.PTYOpenRequest{
		Agent: agentcli.DetectedAgent{
			ID: agentcli.KindAgy, Kind: agentcli.KindAgy,
			BinaryPath: mockCLI, Available: true, Enabled: true, SupportsPTY: true,
		},
		Cwd:          allowed,
		AllowedRoots: []string{allowed},
		Cols:         80,
		Rows:         24,
	})
	if err != nil {
		t.Fatalf("OpenPTY: %v", err)
	}

	ls := &liveSession{
		agentRunner:         runner,
		agentPtyActiveEpoch: 0,
		agentPtyCutoffEpoch: 5,
		done:                make(chan struct{}),
	}

	// Close op older than cutoff MUST NOT close runner's PTY.
	ls.execAgentPtyClose(agentPtyOp{kind: agentPtyOpClose, epoch: 4})
	if !runner.IsActivePTY(sess) {
		t.Fatal("stale close op (epoch < cutoff) closed active PTY")
	}

	// Close op at/above cutoff MUST close runner's PTY even when agentPtyActiveEpoch == 0 (B-5).
	ls.execAgentPtyClose(agentPtyOp{kind: agentPtyOpClose, epoch: 5})
	if runner.IsActivePTY(sess) {
		t.Fatal("close op (epoch >= cutoff) failed to close PTY when activeEpoch == 0")
	}
}

func TestAgentRunUnconfirmedConvIDNotPersistedToHistory(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("Unix mock CLI loopback runs on linux and darwin")
	}
	base := t.TempDir()
	allowed := filepath.Join(base, "work")
	if err := os.MkdirAll(allowed, 0o755); err != nil {
		t.Fatal(err)
	}
	mockCLI := filepath.Join(base, "mock-agy")
	script := `#!/bin/sh
case "$*" in
  *FAIL_RUN*)
    echo "wrong workspace" >&2
    exit 1
    ;;
  *OK_RUN*)
    printf '{"type":"init","conversation_id":"conv-confirmed-1"}\n'
    printf '{"type":"text_delta","text":"done"}\n'
    printf '{"type":"turn_done","conversation_id":"conv-confirmed-1"}\n'
    exit 0
    ;;
esac
exit 1
`
	if err := os.WriteFile(mockCLI, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	policyPath := filepath.Join(base, "agent-cli-policy.json")
	historyPath := filepath.Join(base, "agent-cli-sessions.json")
	pol := agentcli.DefaultPolicy()
	pol.Enabled = true
	if _, err := pol.AddAllowedRoot(allowed); err != nil {
		t.Fatal(err)
	}
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatal(err)
	}
	ag := &agent{
		agentPolicyPath:  policyPath,
		agentHistoryPath: historyPath,
		agentNativeHome:  filepath.Join(base, "empty-home"),
		agentDetectFn: func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
			return []agentcli.DetectedAgent{{
				ID: agentcli.KindAgy, Name: "Mock Agy", Kind: agentcli.KindAgy,
				BinaryPath: mockCLI, Available: true, Enabled: true,
				SupportsStream: true, SupportsPTY: true,
			}}
		},
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	_, dc, ch, cleanup := newAgentLoopbackPair(t, ag, "ctrl-owner", true)
	defer cleanup()

	if m := recvAgentWire(t, ch); m.Type != protocol.AgentMsgCatalog {
		t.Fatalf("expected catalog, got %+v", m)
	}

	// 1. Failed run with unconfirmed req.ConversationID MUST NOT pollute history (W-2).
	sendAgentWire(t, dc, protocol.AgentMessage{
		Type: protocol.AgentMsgRun, RunID: "run-w2-fail",
		AgentID: agentcli.KindAgy, Cwd: allowed,
		ConversationID: "conv-bogus-unconfirmed", Prompt: "FAIL_RUN",
	})
	for {
		m := recvAgentWire(t, ch)
		if m.Type == protocol.AgentMsgEvent && m.Event != nil && m.Event.Kind == protocol.AgentEventTurnDone {
			if m.Event.ConversationID != "" {
				t.Fatalf("failed unconfirmed run echoed convID %q in turn_done", m.Event.ConversationID)
			}
			break
		}
	}
	sendAgentWire(t, dc, protocol.AgentMessage{Type: protocol.AgentMsgHistoryList, RequestID: "h-after-fail"})
	histAfterFail := recvAgentWire(t, ch)
	if histAfterFail.Type != protocol.AgentMsgHistory || len(histAfterFail.Sessions) != 0 {
		t.Fatalf("failed run polluted history with unconfirmed conversation_id: %+v", histAfterFail.Sessions)
	}

	// 2. Confirmed run MUST persist cleanly to history.
	sendAgentWire(t, dc, protocol.AgentMessage{
		Type: protocol.AgentMsgRun, RunID: "run-w2-ok",
		AgentID: agentcli.KindAgy, Cwd: allowed, Prompt: "OK_RUN",
	})
	for {
		m := recvAgentWire(t, ch)
		if m.Type == protocol.AgentMsgEvent && m.Event != nil && m.Event.Kind == protocol.AgentEventTurnDone {
			break
		}
	}
	sendAgentWire(t, dc, protocol.AgentMessage{Type: protocol.AgentMsgHistoryList, RequestID: "h-after-ok"})
	histAfterOk := recvAgentWire(t, ch)
	if histAfterOk.Type != protocol.AgentMsgHistory || len(histAfterOk.Sessions) != 1 || histAfterOk.Sessions[0].ConversationID != "conv-confirmed-1" {
		t.Fatalf("confirmed run missing from history: %+v", histAfterOk.Sessions)
	}
}

func TestAgentSessionValidationGatedBehindPreAuthChecks(t *testing.T) {
	dir := t.TempDir()
	policyPath := filepath.Join(dir, "agent-cli-policy.json")
	unattPath := filepath.Join(dir, "unattended.json")
	guestCodePath := filepath.Join(dir, "guest-code.json")
	if err := unattended.SetPassword(unattPath, "012345"); err != nil {
		t.Fatal(err)
	}
	// Save locked guest code state and disabled Agent CLI policy.
	if err := guestcode.Save(guestCodePath, guestcode.State{Code: "123456789", Locked: true}); err != nil {
		t.Fatal(err)
	}
	pol := agentcli.DefaultPolicy()
	pol.Enabled = false
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatal(err)
	}

	target, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	target.DeviceID = "target-1"
	bundle, err := target.PublicBundle()
	if err != nil {
		t.Fatal(err)
	}

	var detectCalls atomic.Int32
	serverConn, signalConn, closeSrv := newTestSignalPair(t)
	defer closeSrv()

	a := &agent{
		identity:        target,
		gate:            unattended.NewGate(),
		statePath:       unattPath,
		guestCodePath:   guestCodePath,
		agentPolicyPath: policyPath,
		pending:         make(map[string]*pendingApproval),
		agentDetectFn: func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
			detectCalls.Add(1)
			return nil
		},
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	a.setSignalConn(signalConn)

	readReject := func() string {
		t.Helper()
		env := readAgentReplyEnvelope(t, serverConn)
		if env.Type != protocol.TypeSessionReject {
			t.Fatalf("reply type = %s, want session.reject", env.Type)
		}
		var payload protocol.SessionAcceptPayload
		if err := env.DecodePayload(&payload); err != nil {
			t.Fatal(err)
		}
		return payload.Reason
	}

	// 1. Locked guest share code MUST reject BEFORE Agent CLI policy/detection oracle (W-3).
	lockedReq, _ := protocol.NewEnvelope(protocol.TypeSessionRequest, "s-locked-guest", "guest-locked", "target-1", protocol.SessionRequestPayload{
		Mode:        protocol.SessionModeAttended,
		SessionKind: protocol.SessionKindAgent,
	})
	if err := a.handleRequest(lockedReq); err == nil {
		t.Fatal("expected locked guest rejection")
	}
	if reason := readReject(); !strings.Contains(strings.ToLower(reason), "locked") {
		t.Fatalf("locked guest leaked agent oracle; reason = %q", reason)
	}
	if detectCalls.Load() != 0 {
		t.Fatalf("detectAgentCLIs called %d times for locked guest, want 0", detectCalls.Load())
	}

	// 2. Unattended wrong PIN MUST reject BEFORE Agent CLI policy/detection oracle (W-3).
	wrongEnc, err := securemsg.Encrypt(bundle, []byte("999999"), securemsg.SessionContext("s-wrong-pin", "guest-probe", "target-1"))
	if err != nil {
		t.Fatal(err)
	}
	wrongReq, _ := protocol.NewEnvelope(protocol.TypeSessionRequest, "s-wrong-pin", "guest-probe", "target-1", protocol.SessionRequestPayload{
		Mode:        protocol.SessionModeUnattended,
		SessionKind: protocol.SessionKindAgent,
		Unattended:  wrongEnc,
	})
	if err := a.handleRequest(wrongReq); err == nil {
		t.Fatal("expected wrong PIN rejection")
	}
	if reason := readReject(); !strings.Contains(strings.ToLower(reason), "pin") {
		t.Fatalf("unauthenticated wrong-PIN request leaked agent oracle; reason = %q", reason)
	}
	if detectCalls.Load() != 0 {
		t.Fatalf("detectAgentCLIs called %d times for wrong PIN, want 0", detectCalls.Load())
	}

	// 3. Valid PIN NOW reaches validateAgentSessionRequest and reports disabled Agent CLI.
	goodEnc, err := securemsg.Encrypt(bundle, []byte("012345"), securemsg.SessionContext("s-good-pin", "ctrl-owner", "target-1"))
	if err != nil {
		t.Fatal(err)
	}
	goodReq, _ := protocol.NewEnvelope(protocol.TypeSessionRequest, "s-good-pin", "ctrl-owner", "target-1", protocol.SessionRequestPayload{
		Mode:        protocol.SessionModeUnattended,
		SessionKind: protocol.SessionKindAgent,
		Unattended:  goodEnc,
	})
	if err := a.handleRequest(goodReq); err == nil {
		t.Fatal("expected disabled agent policy rejection after valid PIN")
	}
	if reason := readReject(); !strings.Contains(reason, "Agent CLI") {
		t.Fatalf("authenticated valid-PIN request reason = %q, want Agent CLI disabled message", reason)
	}
}

func TestEnqueueAgentPtyOpFullQueuePreservesEpochAndCutoff(t *testing.T) {
	ls := &liveSession{
		agentPtyRunning:     true, // keep worker from draining while we fill the queue
		agentPtySeq:         10,
		agentPtyCutoffEpoch: 10,
		agentPtyOps:         make([]agentPtyOp, agentMaxPtyOpQueue),
	}
	for i := range ls.agentPtyOps {
		ls.agentPtyOps[i] = agentPtyOp{kind: agentPtyOpOpen, epoch: uint64(i + 1)}
	}
	if ls.enqueueAgentPtyOp(agentPtyOpOpen, protocol.AgentMessage{Type: protocol.AgentMsgPtyOpen}) {
		t.Fatal("expected enqueueAgentPtyOp to reject when queue is full")
	}
	if ls.enqueueAgentPtyOp(agentPtyOpClose, protocol.AgentMessage{Type: protocol.AgentMsgPtyClose}) {
		t.Fatal("expected enqueueAgentPtyOp(close) to reject when queue is full")
	}
	if ls.agentPtySeq != 10 || ls.agentPtyCutoffEpoch != 10 {
		t.Fatalf("full queue mutated seq=%d cutoff=%d, want 10/10", ls.agentPtySeq, ls.agentPtyCutoffEpoch)
	}
}

func TestConcurrentAgentRunRejectedImmediatelyWithRunAlreadyActive(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("Unix mock CLI loopback runs on linux and darwin")
	}
	base := t.TempDir()
	allowed := filepath.Join(base, "work")
	if err := os.MkdirAll(allowed, 0o755); err != nil {
		t.Fatal(err)
	}
	releaseFile := filepath.Join(base, "release.flag")
	mockCLI := filepath.Join(base, "mock-agy")
	script := fmt.Sprintf(`#!/bin/sh
if [ "$1" = "acp" ]; then
  exit 1
fi
printf '{"type":"init","conversation_id":"conv-run1"}\n'
while [ ! -f %q ]; do sleep 0.02; done
printf '{"type":"turn_done","conversation_id":"conv-run1"}\n'
exit 0
`, releaseFile)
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
		agentPolicyPath:  policyPath,
		agentHistoryPath: filepath.Join(base, "history.json"),
		agentNativeHome:  filepath.Join(base, "empty-home"),
		agentDetectFn: func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
			return []agentcli.DetectedAgent{{
				ID: agentcli.KindAgy, Name: "Mock Agy", Kind: agentcli.KindAgy,
				BinaryPath: mockCLI, Available: true, Enabled: true,
				SupportsStream: true, SupportsPTY: true,
			}}
		},
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	_, dc, ch, cleanup := newAgentLoopbackPair(t, ag, "ctrl-owner", true)
	defer cleanup()

	if m := recvAgentWire(t, ch); m.Type != protocol.AgentMsgCatalog {
		t.Fatalf("expected catalog, got %+v", m)
	}

	// Start run #1 and wait until it emits init.
	sendAgentWire(t, dc, protocol.AgentMessage{
		Type: protocol.AgentMsgRun, RunID: "run-1",
		AgentID: agentcli.KindAgy, Cwd: allowed, Prompt: "first",
	})
	for {
		m := recvAgentWire(t, ch)
		if m.Type == protocol.AgentMsgEvent && m.Event != nil && m.Event.Kind == protocol.AgentEventSessionInit {
			break
		}
	}

	recvNonTaskUpdate := func() protocol.AgentMessage {
		for {
			m := recvAgentWire(t, ch)
			if m.Type == protocol.AgentMsgTaskUpdate ||
				(m.Type == protocol.AgentMsgEvent && m.Event != nil && m.Event.Kind == protocol.AgentEventStatus) {
				continue
			}
			return m
		}
	}

	// Send concurrent run #2 on the SAME conversation -> MUST immediately return run_already_active without spawning!
	sendAgentWire(t, dc, protocol.AgentMessage{
		Type: protocol.AgentMsgRun, RequestID: "req-2", RunID: "run-2",
		AgentID: agentcli.KindAgy, Cwd: allowed, ConversationID: "conv-run1", Prompt: "second",
	})
	dupErr := recvNonTaskUpdate()
	if dupErr.Type != protocol.AgentMsgError || dupErr.ErrorCode != "run_already_active" || dupErr.RunID != "run-2" || dupErr.RequestID != "req-2" {
		t.Fatalf("expected immediate run_already_active for same-conversation run-2, got %+v", dupErr)
	}

	// Send duplicate RunID="run-1" -> MUST also immediately return run_already_active!
	sendAgentWire(t, dc, protocol.AgentMessage{
		Type: protocol.AgentMsgRun, RequestID: "req-dup-id", RunID: "run-1",
		AgentID: agentcli.KindAgy, Cwd: allowed, Prompt: "dup-id",
	})
	dupIDErr := recvNonTaskUpdate()
	if dupIDErr.Type != protocol.AgentMsgError || dupIDErr.ErrorCode != "run_already_active" || dupIDErr.RunID != "run-1" || dupIDErr.RequestID != "req-dup-id" {
		t.Fatalf("expected immediate run_already_active for duplicate RunID=run-1, got %+v", dupIDErr)
	}

	// Release run #1 and verify it finishes cleanly.
	if err := os.WriteFile(releaseFile, []byte("go"), 0o600); err != nil {
		t.Fatal(err)
	}
	doneMsg := recvNonTaskUpdate()
	if doneMsg.Type != protocol.AgentMsgEvent || doneMsg.RunID != "run-1" || doneMsg.Event == nil || doneMsg.Event.Kind != protocol.AgentEventTurnDone {
		t.Fatalf("expected turn_done for run-1, got %+v", doneMsg)
	}
}

func TestWaitAgentBackpressureAbortsOnCancelAndTimeout(t *testing.T) {
	open := func() bool { return true }
	full := func() uint64 { return agentMaxBufferedBytes + 1024 }
	done := make(chan struct{})
	sessDone := make(chan struct{})

	// 1. Backpressure timeout MUST return false (drop/abort instead of pumping into SCTP).
	start := time.Now()
	if ok := waitAgentBackpressure(context.Background(), open, full, done, sessDone, 40*time.Millisecond); ok {
		t.Fatal("waitAgentBackpressure returned true on timeout; must abort/drop")
	}
	if elapsed := time.Since(start); elapsed < 30*time.Millisecond || elapsed > time.Second {
		t.Fatalf("unexpected timeout elapsed: %v", elapsed)
	}

	// 2. Cancelling runCtx MUST unblock immediately and return false.
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(25*time.Millisecond, cancel)
	start = time.Now()
	if ok := waitAgentBackpressure(ctx, open, full, done, sessDone, 5*time.Second); ok {
		t.Fatal("waitAgentBackpressure returned true after ctx cancellation")
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("cancel took too long to abort backpressure wait: %v", elapsed)
	}
}

func TestMidSessionRevocationEmitsOnceAndCatchesSilentRunAndIdlePTY(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("Unix loopback runs on linux and darwin")
	}
	prevInterval := agentPolicyWatchInterval
	agentPolicyWatchInterval = 40 * time.Millisecond
	t.Cleanup(func() { agentPolicyWatchInterval = prevInterval })

	base := t.TempDir()
	allowed := filepath.Join(base, "work")
	if err := os.MkdirAll(allowed, 0o755); err != nil {
		t.Fatal(err)
	}
	mockCLI := filepath.Join(base, "mock-agy")
	script := `#!/bin/sh
case "$*" in
  *SILENT_RUN*)
    printf '{"type":"init","conversation_id":"conv-silent"}\n'
    sleep 30
    exit 0
    ;;
  *NOISY_RUN*)
    printf '{"type":"init","conversation_id":"conv-noisy"}\n'
    i=0
    while [ "$i" -lt 40 ]; do
      printf '{"type":"text_delta","text":"line-%d\\n"}\n' "$i"
      sleep 0.015
      i=$((i+1))
    done
    exit 0
    ;;
esac
printf 'IDLE_PTY_UP\n'
sleep 30
exit 0
`
	if err := os.WriteFile(mockCLI, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	policyPath := filepath.Join(base, "agent-cli-policy.json")
	writePolicy := func(enabled bool) {
		pol := agentcli.DefaultPolicy()
		pol.Enabled = enabled
		if _, err := pol.AddAllowedRoot(allowed); err != nil {
			t.Fatal(err)
		}
		if err := agentcli.SavePolicy(policyPath, pol); err != nil {
			t.Fatal(err)
		}
	}
	ag := &agent{
		agentPolicyPath:  policyPath,
		agentHistoryPath: filepath.Join(base, "history.json"),
		agentNativeHome:  filepath.Join(base, "empty-home"),
		agentDetectFn: func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
			return []agentcli.DetectedAgent{{
				ID: agentcli.KindAgy, Name: "Mock Agy", Kind: agentcli.KindAgy,
				BinaryPath: mockCLI, Available: true, Enabled: true,
				SupportsStream: true, SupportsPTY: true,
			}}
		},
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	// Subtest 1: Silent tool call run revoked by background ticker -> single error with RunID + cancelled turn_done!
	t.Run("silent_run_revoked_by_ticker_once_with_cancelled_turn_done", func(t *testing.T) {
		writePolicy(true)
		_, dc, ch, cleanup := newAgentLoopbackPair(t, ag, "ctrl-owner", true)
		defer cleanup()
		_ = recvAgentWire(t, ch) // initial catalog

		sendAgentWire(t, dc, protocol.AgentMessage{
			Type: protocol.AgentMsgRun, RequestID: "req-silent", RunID: "run-silent",
			AgentID: agentcli.KindAgy, Cwd: allowed, Prompt: "SILENT_RUN",
		})
		for {
			m := recvAgentWire(t, ch)
			if m.Type == protocol.AgentMsgEvent && m.Event != nil && m.Event.Kind == protocol.AgentEventSessionInit {
				break
			}
		}
		// Revoke policy while child is completely silent!
		writePolicy(false)

		var errCount int
		var sawCancelledDone bool
		deadline := time.After(5 * time.Second)
		for !sawCancelledDone || errCount == 0 {
			select {
			case m := <-ch:
				if m.Type == protocol.AgentMsgError {
					errCount++
					if m.RunID != "run-silent" || m.ErrorCode != "disabled" {
						t.Fatalf("unexpected revocation error: %+v", m)
					}
				} else if m.Type == protocol.AgentMsgEvent && m.Event != nil && m.Event.Kind == protocol.AgentEventTurnDone {
					if m.RunID != "run-silent" || m.Event.Status != "cancelled" {
						t.Fatalf("expected cancelled turn_done for run-silent, got %+v", m)
					}
					sawCancelledDone = true
				}
			case <-deadline:
				t.Fatalf("timed out waiting for silent run revocation: errCount=%d sawCancelledDone=%v", errCount, sawCancelledDone)
			}
		}
		time.Sleep(120 * time.Millisecond)
		for len(ch) > 0 {
			extra := <-ch
			if extra.Type == protocol.AgentMsgError {
				t.Fatalf("duplicate AgentMsgError emitted after revocation: %+v", extra)
			}
		}
		if errCount != 1 {
			t.Fatalf("error count = %d, want 1", errCount)
		}
	})

	// Subtest 2: Noisy run revoked mid-stream -> single error (no spam per line) + cancelled turn_done!
	t.Run("noisy_run_revoked_emits_single_error", func(t *testing.T) {
		writePolicy(true)
		ls, dc, ch, cleanup := newAgentLoopbackPair(t, ag, "ctrl-owner", true)
		defer cleanup()
		_ = recvAgentWire(t, ch) // initial catalog

		sendAgentWire(t, dc, protocol.AgentMessage{
			Type: protocol.AgentMsgRun, RequestID: "req-noisy", RunID: "run-noisy",
			AgentID: agentcli.KindAgy, Cwd: allowed, Prompt: "NOISY_RUN",
		})
		for {
			m := recvAgentWire(t, ch)
			if m.Type == protocol.AgentMsgEvent && m.Event != nil && m.Event.Kind == protocol.AgentEventSessionInit {
				break
			}
		}
		writePolicy(false)
		ls.agentPolicyChkAt.Store(0)

		var errCount int
		var sawCancelledDone bool
		deadline := time.After(5 * time.Second)
		for !sawCancelledDone || errCount == 0 {
			select {
			case m := <-ch:
				if m.Type == protocol.AgentMsgError {
					errCount++
					if m.RunID != "run-noisy" {
						t.Fatalf("expected RunID=run-noisy on revocation error, got %+v", m)
					}
				} else if m.Type == protocol.AgentMsgEvent && m.Event != nil && m.Event.Kind == protocol.AgentEventTurnDone {
					if m.Event.Status != "cancelled" {
						t.Fatalf("expected status=cancelled on turn_done, got %+v", m.Event)
					}
					sawCancelledDone = true
				}
			case <-deadline:
				t.Fatalf("timed out waiting for noisy run revocation: errCount=%d sawDone=%v", errCount, sawCancelledDone)
			}
		}
		time.Sleep(120 * time.Millisecond)
		for len(ch) > 0 {
			extra := <-ch
			if extra.Type == protocol.AgentMsgError {
				errCount++
			}
		}
		if errCount != 1 {
			t.Fatalf("noisy run emitted %d revocation errors, want 1", errCount)
		}
	})

	// Subtest 3: Idle PTY revoked by background ticker -> single error echoing activePtyReqID!
	t.Run("idle_pty_revoked_by_ticker_once_with_active_req_id", func(t *testing.T) {
		writePolicy(true)
		_, dc, ch, cleanup := newAgentLoopbackPair(t, ag, "ctrl-owner", true)
		defer cleanup()
		_ = recvAgentWire(t, ch) // initial catalog

		sendAgentWire(t, dc, protocol.AgentMessage{
			Type: protocol.AgentMsgPtyOpen, RequestID: "pty-idle-req",
			AgentID: agentcli.KindAgy, Cwd: allowed, Cols: 80, Rows: 24,
		})
		if m := recvAgentWire(t, ch); m.Type != protocol.AgentMsgPtyReady || m.RequestID != "pty-idle-req" {
			t.Fatalf("expected pty_ready, got %+v", m)
		}
		// Wait for IDLE_PTY_UP then leave PTY completely idle.
		var out strings.Builder
		for !strings.Contains(out.String(), "IDLE_PTY_UP") {
			m := recvAgentWire(t, ch)
			if m.Type == protocol.AgentMsgPtyOutput {
				if raw, err := protocol.DecodeAgentPtyData(m.Data); err == nil {
					out.Write(raw)
				}
			}
		}
		writePolicy(false)

		var errMsg protocol.AgentMessage
		deadline := time.After(5 * time.Second)
		for errMsg.Type == "" {
			select {
			case m := <-ch:
				if m.Type == protocol.AgentMsgError {
					errMsg = m
				}
			case <-deadline:
				t.Fatal("timed out waiting for idle PTY revocation error")
			}
		}
		if errMsg.ErrorCode != "disabled" || errMsg.RequestID != "pty-idle-req" {
			t.Fatalf("idle PTY revocation error = %+v, want disabled + RequestID=pty-idle-req", errMsg)
		}
		time.Sleep(120 * time.Millisecond)
		for len(ch) > 0 {
			extra := <-ch
			if extra.Type == protocol.AgentMsgError {
				t.Fatalf("duplicate idle PTY revocation error: %+v", extra)
			}
		}
	})
}

func TestSplitAgentMessageToFitCatalogAndErrorUTF8Truncation(t *testing.T) {
	// 1. Oversized catalog (huge AllowedRoots + many unavailable agents + 2 usable agents).
	roots := make([]string, 0, 500)
	for i := 0; i < 500; i++ {
		roots = append(roots, fmt.Sprintf("/Users/alice/very/long/workspace/path/number/%04d/project-root", i))
	}
	agents := make([]protocol.AgentDescriptor, 0, 402)
	for i := 0; i < 400; i++ {
		agents = append(agents, protocol.AgentDescriptor{
			ID:           fmt.Sprintf("missing-%03d", i),
			Name:         fmt.Sprintf("Unavailable Agent %03d", i),
			Kind:         agentcli.KindCustom,
			Available:    false,
			StatusReason: strings.Repeat("not installed ", 12),
		})
	}
	agents = append(agents,
		protocol.AgentDescriptor{ID: "claude", Name: "Claude Code CLI", Kind: "claude", Available: true, Disabled: false},
		protocol.AgentDescriptor{ID: "codex", Name: "Codex CLI", Kind: "codex", Available: true, Disabled: false},
	)
	catMsg := protocol.AgentMessage{
		Type:      protocol.AgentMsgCatalog,
		RequestID: "cat-big",
		Catalog: &protocol.AgentCatalog{
			Agents:         agents,
			AllowedRoots:   roots,
			DefaultAgentID: "claude",
		},
	}
	frames := splitAgentMessageToFit(catMsg, agentSafeFrameBytes)
	if len(frames) != 1 || len(frames[0]) > agentSafeFrameBytes {
		t.Fatalf("catalog frames count=%d len=%d, want 1 <= %d", len(frames), len(frames[0]), agentSafeFrameBytes)
	}
	var decodedCat protocol.AgentMessage
	if err := json.Unmarshal(frames[0], &decodedCat); err != nil {
		t.Fatal(err)
	}
	if decodedCat.Type != protocol.AgentMsgCatalog || decodedCat.Catalog == nil {
		t.Fatalf("oversized catalog collapsed to %+v instead of trimming roots/agents", decodedCat)
	}
	hasClaude, hasCodex := false, false
	for _, a := range decodedCat.Catalog.Agents {
		if a.ID == "claude" {
			hasClaude = true
		}
		if a.ID == "codex" {
			hasCodex = true
		}
	}
	if !hasClaude || !hasCodex {
		t.Fatalf("trimmed catalog dropped enabled/available agents: %+v", decodedCat.Catalog.Agents)
	}

	// 2. Oversized AgentMsgError with multi-byte UTF-8 (Chinese + emoji) MUST truncate safely without collapsing into frame_too_large.
	hugeErr := strings.Repeat("工作区路径错误🚀", 10000)
	errMsg := protocol.AgentMessage{
		Type:      protocol.AgentMsgError,
		RequestID: "req-err-big",
		RunID:     "run-err-big",
		AgentID:   "claude",
		ErrorCode: "workspace_not_allowed",
		Error:     hugeErr,
	}
	errFrames := splitAgentMessageToFit(errMsg, agentSafeFrameBytes)
	if len(errFrames) != 1 || len(errFrames[0]) > agentSafeFrameBytes {
		t.Fatalf("error frames count=%d len=%d, want 1 <= %d", len(errFrames), len(errFrames[0]), agentSafeFrameBytes)
	}
	var decodedErr protocol.AgentMessage
	if err := json.Unmarshal(errFrames[0], &decodedErr); err != nil {
		t.Fatal(err)
	}
	if decodedErr.Type != protocol.AgentMsgError || decodedErr.ErrorCode != "workspace_not_allowed" {
		t.Fatalf("oversized error lost ErrorCode: got %+v", decodedErr)
	}
	if decodedErr.RequestID != "req-err-big" || decodedErr.RunID != "run-err-big" {
		t.Fatalf("oversized error lost IDs: got %+v", decodedErr)
	}
	if !utf8.ValidString(decodedErr.Error) || !strings.Contains(decodedErr.Error, "(truncated)") {
		t.Fatalf("truncated error invalid UTF-8 or missing marker: valid=%v len=%d", utf8.ValidString(decodedErr.Error), len(decodedErr.Error))
	}
}

func TestValidAgentRunOnPTYClosedTearsDownPTYAndSuppressesStaleExit(t *testing.T) {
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
case "$1" in
  -p|--prompt=*)
    printf '{"type":"init","conversation_id":"conv-after-pty"}\n'
    printf '{"type":"text_delta","text":"stream-ok"}\n'
    printf '{"type":"turn_done","conversation_id":"conv-after-pty"}\n'
    exit 0
    ;;
esac
printf 'PTY_ACTIVE\n'
sleep 30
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
		agentPolicyPath:  policyPath,
		agentHistoryPath: filepath.Join(base, "history.json"),
		agentNativeHome:  filepath.Join(base, "empty-home"),
		agentDetectFn: func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
			return []agentcli.DetectedAgent{{
				ID: agentcli.KindAgy, Name: "Mock Agy", Kind: agentcli.KindAgy,
				BinaryPath: mockCLI, Available: true, Enabled: true,
				SupportsStream: true, SupportsPTY: true,
			}}
		},
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	ls, dc, ch, cleanup := newAgentLoopbackPair(t, ag, "ctrl-owner", true)
	defer cleanup()

	_ = recvAgentWire(t, ch) // initial catalog

	// 1. Open PTY and verify it is active.
	sendAgentWire(t, dc, protocol.AgentMessage{
		Type: protocol.AgentMsgPtyOpen, RequestID: "pty-to-replace",
		AgentID: agentcli.KindAgy, Cwd: allowed, Cols: 80, Rows: 24,
	})
	if m := recvAgentWire(t, ch); m.Type != protocol.AgentMsgPtyReady || m.RequestID != "pty-to-replace" {
		t.Fatalf("expected pty_ready, got %+v", m)
	}
	ls.agentMu.Lock()
	cutoffBefore := ls.agentPtyCutoffEpoch
	ls.agentMu.Unlock()

	// 2. Switch cleanly to a valid AgentMsgRun -> OnPTYClosed must bump cutoff, clear writer/epoch, and suppress stale pty_exit!
	sendAgentWire(t, dc, protocol.AgentMessage{
		Type: protocol.AgentMsgRun, RunID: "run-replaces-pty",
		AgentID: agentcli.KindAgy, Cwd: allowed, Prompt: "hello stream",
	})
	var sawDone bool
	for !sawDone {
		m := recvAgentWire(t, ch)
		if m.Type == protocol.AgentMsgPtyOutput {
			continue
		}
		if m.Type == protocol.AgentMsgPtyExit {
			t.Fatalf("stale pty_exit emitted when switching PTY -> RunStream: %+v", m)
		}
		if m.Type == protocol.AgentMsgEvent && m.Event != nil && m.Event.Kind == protocol.AgentEventTurnDone {
			sawDone = true
		}
	}
	ls.agentMu.Lock()
	cutoffAfter := ls.agentPtyCutoffEpoch
	activeEpoch := ls.agentPtyActiveEpoch
	writerAfter := ls.agentPtyWriter
	ls.agentMu.Unlock()
	if cutoffAfter <= cutoffBefore || activeEpoch != 0 || writerAfter != nil {
		t.Fatalf("OnPTYClosed did not cleanly clear PTY state: cutoff %d->%d activeEpoch=%d writer=%v",
			cutoffBefore, cutoffAfter, activeEpoch, writerAfter)
	}
}

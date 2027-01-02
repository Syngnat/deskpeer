package agentapp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/identity"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/securemsg"
	"syngnat.top/deskpeer/internal/unattended"
)

func newCapturedSession(ag *agent, id, controllerID string, trusted, externalGrant bool) (*liveSession, func() []protocol.AgentMessage) {
	ctx, cancel := context.WithCancel(context.Background())
	var mu sync.Mutex
	var sent []protocol.AgentMessage
	ls := &liveSession{
		agent:         ag,
		id:            id,
		controllerID:  controllerID,
		trusted:       trusted,
		externalGrant: externalGrant,
		headless:      true,
		agentOnly:     true,
		permissions:   protocol.AgentOnlyPermissions(),
		ctx:           ctx,
		cancel:        cancel,
		done:          make(chan struct{}),
		agentSendTestFn: func(m protocol.AgentMessage) {
			mu.Lock()
			sent = append(sent, m)
			mu.Unlock()
		},
	}
	drain := func() []protocol.AgentMessage {
		mu.Lock()
		defer mu.Unlock()
		out := append([]protocol.AgentMessage(nil), sent...)
		sent = nil
		return out
	}
	return ls, drain
}

func TestAgentBatchAOwnerIsolationAndEmptyAllowedRootsFailClosed(t *testing.T) {
	home := t.TempDir()
	realHome, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	wsDir := filepath.Join(realHome, "sandbox")
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	secretPath := filepath.Join(realHome, "owner-secret.txt")
	if err := os.WriteFile(secretPath, []byte("TOP_SECRET_KEY"), 0o600); err != nil {
		t.Fatal(err)
	}

	policyPath := filepath.Join(t.TempDir(), "agent-cli-policy.json")
	historyPath := filepath.Join(t.TempDir(), "agent-cli-sessions.json")
	tasksDir := filepath.Dir(historyPath)
	mockBin := filepath.Join(realHome, "mock-codex")
	if err := os.WriteFile(mockBin, []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. Default policy (AllowExternalGuest=false, AllowedRoots=nil).
	pol := agentcli.DefaultPolicy()
	pol.Enabled = true
	pol.AllowExternalGuest = false
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatal(err)
	}

	target, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	target.DeviceID = "target-host"
	bundle, err := target.PublicBundle()
	if err != nil {
		t.Fatal(err)
	}
	unattendedPath := filepath.Join(t.TempDir(), "unattended.json")
	if err := unattended.SetPassword(unattendedPath, "654321"); err != nil {
		t.Fatal(err)
	}
	if err := unattended.SetAllowExternal(unattendedPath, false); err != nil {
		t.Fatal(err)
	}

	serverConn, signalConn, closeSrv := newTestSignalPair(t)
	defer closeSrv()
	ag := &agent{
		identity:         target,
		gate:             unattended.NewGate(),
		statePath:        unattendedPath,
		prompter:         escalatePrompter{},
		pending:          make(map[string]*pendingApproval),
		agentPolicyPath:  policyPath,
		agentHistoryPath: historyPath,
		agentNativeHome:  realHome,
		snapshotCaptureFn: func() capture.Backend {
			return fakeSnapshotBackend{img: image.NewRGBA(image.Rect(0, 0, 64, 64))}
		},
		agentDetectFn: func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
			return []agentcli.DetectedAgent{{
				ID: agentcli.KindCodex, Name: "Codex", Kind: agentcli.KindCodex,
				BinaryPath: mockBin, Available: true, Enabled: true,
				SupportsStream: true, SupportsPTY: true,
			}}
		},
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	ag.setSignalConn(signalConn)
	t.Cleanup(ag.shutdownAgentTaskManager)

	// 1a. Cross-account ExternalGrant (UUID device ID, NOT "guest-*") MUST be rejected by validateAgentSessionRequest when AllowExternalGuest=false.
	extEnv, _ := protocol.NewEnvelope(protocol.TypeSessionRequest, "s-ext-grant-agent", "ctrl-uuid-alice", target.DeviceID, protocol.SessionRequestPayload{
		Mode:          protocol.SessionModeAttended,
		SessionKind:   protocol.SessionKindAgent,
		ExternalGrant: true,
	})
	if err := ag.validateAgentSessionRequest(extEnv, protocol.SessionRequestPayload{
		SessionKind:   protocol.SessionKindAgent,
		ExternalGrant: true,
	}); err == nil {
		t.Fatal("expected ExternalGrant agent request to be rejected when AllowExternalGuest=false")
	}
	_ = readAgentReplyEnvelope(t, serverConn)

	// 1b. Cross-account ExternalGrant unattended PIN request MUST honor unattended.json allow_external=false and NOT pollute owner gate bucket.
	for i := 0; i < 6; i++ {
		sid := "s-ext-unatt-" + string(rune('a'+i))
		enc, encErr := securemsg.Encrypt(bundle, []byte("654321"), securemsg.SessionContext(sid, "ctrl-uuid-alice", target.DeviceID))
		if encErr != nil {
			t.Fatal(encErr)
		}
		uEnv, _ := protocol.NewEnvelope(protocol.TypeSessionRequest, sid, "ctrl-uuid-alice", target.DeviceID, protocol.SessionRequestPayload{
			Mode:          protocol.SessionModeUnattended,
			ExternalGrant: true,
			Unattended:    enc,
		})
		uErr := ag.handleRequest(uEnv)
		if !errors.Is(uErr, unattended.ErrExternalDisabled) {
			t.Fatalf("ExternalGrant unattended attempt %d = %v, want ErrExternalDisabled", i, uErr)
		}
		_ = readAgentReplyEnvelope(t, serverConn)
	}
	if err := ag.gate.BeginAttemptFor(false); err != nil {
		t.Fatalf("ExternalGrant attempts polluted owner PIN rate-limit bucket: %v", err)
	}

	// 2. Empty AllowedRoots: owner expands $HOME + drives; guest-*, externalGrant, and untrusted attended ALL fail closed!
	pol.AllowExternalGuest = true
	pol.AllowedRoots = nil
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatal(err)
	}

	ownerSess, _ := newCapturedSession(ag, "sess-owner", "ctrl-owner", true, false)
	t.Cleanup(ownerSess.cancel)
	ownerPol, _, err := ownerSess.loadEffectiveAgentPolicy()
	if err != nil || len(ownerPol.AllowedRoots) == 0 {
		t.Fatalf("owner effective policy failed to expand host roots: err=%v roots=%v", err, ownerPol.AllowedRoots)
	}

	nonOwners := []*liveSession{
		{agent: ag, id: "s-guest", controllerID: "guest-123", trusted: false},
		{agent: ag, id: "s-ext-grant", controllerID: "ctrl-uuid-alice", trusted: false, externalGrant: true},
		{agent: ag, id: "s-ext-grant-trusted-flag", controllerID: "ctrl-uuid-alice", trusted: true, externalGrant: true},
		{agent: ag, id: "s-untrusted-att", controllerID: "ctrl-uuid-bob", trusted: false, externalGrant: false},
	}
	for _, ns := range nonOwners {
		if ns.isOwnerSession() {
			t.Fatalf("non-owner session %q (%s) reported isOwnerSession=true", ns.id, ns.controllerID)
		}
		eff, _, lErr := ns.loadEffectiveAgentPolicy()
		if lErr != nil {
			t.Fatalf("%s loadEffectiveAgentPolicy: %v", ns.id, lErr)
		}
		if len(eff.AllowedRoots) != 0 {
			t.Fatalf("SECURITY LEAK: non-owner %s auto-expanded AllowedRoots when raw policy had none: %v", ns.id, eff.AllowedRoots)
		}
		if _, _, _, rErr := ns.resolveAgentAndCwd(agentcli.KindCodex, realHome); !errors.Is(rErr, agentcli.ErrNoAllowedRoots) {
			t.Fatalf("expected ErrNoAllowedRoots for %s, got %v", ns.id, rErr)
		}
	}

	// 3. Explicit AllowedRoots=[wsDir]: verify cross-account ExternalGrant (non-"guest-*" UUID) is isolated from ALL owner surfaces.
	pol.AllowedRoots = []string{wsDir}
	if err := agentcli.SavePolicy(policyPath, pol); err != nil {
		t.Fatal(err)
	}
	_, _ = agentcli.RecordHistory(historyPath, protocol.AgentHistoryItem{
		AgentID:        agentcli.KindCodex,
		Cwd:            wsDir,
		ConversationID: "owner-conv-secret",
		Title:          "Owner secret roadmap",
		UpdatedAt:      time.Now().Unix(),
	})

	mgr := ag.ensureAgentTaskManager()
	ownerTask, _, err := mgr.CreateTask(
		ag.backgroundContext(), "owner-task-1", "owner-run-1", agentcli.KindCodex, "Codex",
		wsDir, "owner-conv-secret", "Owner task", agentcli.ModeAsk, protocol.AgentApprovalPolicyBalanced,
		ownerSess.id, false,
	)
	if err != nil {
		t.Fatal(err)
	}
	mgr.RegisterArtifact("art-owner-1", wsDir, "out.txt", ownerSess.id, false)
	mgr.checkpoints.Put(&agentcli.GitCheckpoint{
		ID:             "cp-owner-1",
		Cwd:            wsDir,
		OwnerSessionID: ownerSess.id,
		ExternalGuest:  false,
	})

	extSess, drainExt := newCapturedSession(ag, "sess-ext-alice", "ctrl-uuid-alice", false, true)
	t.Cleanup(extSess.cancel)

	// 3a. Catalog & history_list must hide owner history, tasks, and snapshot support.
	extSess.sendAgentCatalog("cat-ext", false)
	msgs := drainExt()
	if len(msgs) != 1 || msgs[0].Catalog == nil {
		t.Fatalf("expected catalog, got %+v", msgs)
	}
	if msgs[0].Catalog.SupportsSnapshot || msgs[0].Catalog.CanManageRoots || msgs[0].Catalog.CanManageAgents {
		t.Fatalf("externalGrant leaked owner capabilities: %+v", msgs[0].Catalog)
	}
	if len(msgs[0].Catalog.RecentSessions) != 0 || len(msgs[0].Catalog.ActiveTasks) != 0 {
		t.Fatalf("externalGrant leaked owner sessions/tasks: sessions=%+v tasks=%+v",
			msgs[0].Catalog.RecentSessions, msgs[0].Catalog.ActiveTasks)
	}

	extSess.handleAgentHistoryList(protocol.AgentMessage{Type: protocol.AgentMsgHistoryList, RequestID: "hl-ext"})
	msgs = drainExt()
	if len(msgs) != 1 || len(msgs[0].Sessions) != 0 {
		t.Fatalf("externalGrant history_list leaked owner sessions: %+v", msgs)
	}

	// 3b. history_load on owner conversation must be rejected; watcher must never start.
	extSess.handleAgentHistoryLoad(protocol.AgentMessage{
		Type:           protocol.AgentMsgHistoryLoad,
		RequestID:      "hload-ext",
		AgentID:        agentcli.KindCodex,
		Cwd:            wsDir,
		ConversationID: "owner-conv-secret",
	}, extSess.bumpAgentHistoryWatchSeq())
	msgs = drainExt()
	if len(msgs) != 1 || msgs[0].ErrorCode != "conversation_not_allowed" {
		t.Fatalf("expected conversation_not_allowed for externalGrant, got %+v", msgs)
	}

	// 3c. host_snapshot & git_revert_file must be forbidden.
	extSess.handleAgentHostSnapshot(protocol.AgentMessage{Type: protocol.AgentMsgHostSnapshot, RequestID: "snap-ext", Cwd: wsDir})
	msgs = drainExt()
	if len(msgs) != 1 || msgs[0].ErrorCode != "forbidden" {
		t.Fatalf("expected forbidden for externalGrant host_snapshot, got %+v", msgs)
	}

	extSess.handleAgentGitRevertFile(protocol.AgentMessage{Type: protocol.AgentMsgGitRevertFile, RequestID: "rev-ext", Cwd: wsDir, Path: "a.txt"})
	msgs = drainExt()
	if len(msgs) != 1 || msgs[0].ErrorCode != "forbidden" {
		t.Fatalf("expected forbidden for externalGrant git_revert_file, got %+v", msgs)
	}

	// 3d. host_browse & attach_host_file outside AllowedRoots (secretPath in realHome) must be blocked!
	extSess.handleAgentHostBrowse(protocol.AgentMessage{Type: protocol.AgentMsgHostBrowse, RequestID: "br-ext", Cwd: wsDir, Path: realHome})
	msgs = drainExt()
	if len(msgs) != 1 || msgs[0].ErrorCode != "workspace_not_allowed" {
		t.Fatalf("expected workspace_not_allowed for externalGrant host_browse outside AllowedRoots, got %+v", msgs)
	}

	extSess.handleAgentAttachHostFile(protocol.AgentMessage{
		Type:      protocol.AgentMsgAttachHostFile,
		RequestID: "att-ext",
		UploadID:  "up-steal",
		Cwd:       wsDir,
		Path:      secretPath,
	})
	msgs = drainExt()
	if len(msgs) != 1 || msgs[0].ErrorCode != "workspace_not_allowed" {
		t.Fatalf("expected workspace_not_allowed for externalGrant attach_host_file outside AllowedRoots, got %+v", msgs)
	}

	// 3e. Owner task/artifact/checkpoint isolation & non-owner task auto-cancel on disconnect.
	extSess.handleAgentTaskList(protocol.AgentMessage{Type: protocol.AgentMsgTaskList, RequestID: "tl-ext"})
	msgs = drainExt()
	if len(msgs) != 1 || len(msgs[0].Tasks) != 0 {
		t.Fatalf("externalGrant saw owner tasks: %+v", msgs)
	}
	extSess.handleAgentTaskSubscribe(protocol.AgentMessage{Type: protocol.AgentMsgTaskSubscribe, RequestID: "ts-ext", TaskID: ownerTask.summary.TaskID})
	msgs = drainExt()
	if len(msgs) != 1 || msgs[0].ErrorCode != "task_not_found" {
		t.Fatalf("externalGrant subscribed to owner task: %+v", msgs)
	}
	extSess.handleAgentTaskCancel(protocol.AgentMessage{Type: protocol.AgentMsgTaskCancel, RequestID: "tc-ext", TaskID: ownerTask.summary.TaskID})
	msgs = drainExt()
	if len(msgs) != 1 || msgs[0].ErrorCode != "task_not_found" {
		t.Fatalf("externalGrant cancelled owner task: %+v", msgs)
	}
	extSess.handleAgentDownloadArtifact(protocol.AgentMessage{Type: protocol.AgentMsgDownloadArtifact, RequestID: "da-ext", Cwd: wsDir, ArtifactID: "art-owner-1"})
	msgs = drainExt()
	if len(msgs) != 1 || msgs[0].ErrorCode != "artifact_not_found" {
		t.Fatalf("externalGrant resolved owner artifact_id: %+v", msgs)
	}
	extSess.handleAgentRollbackCheckpoint(protocol.AgentMessage{Type: protocol.AgentMsgRollbackCheckpoint, RequestID: "rb-ext", Cwd: wsDir, CheckpointID: "cp-owner-1"})
	msgs = drainExt()
	if len(msgs) != 1 || msgs[0].ErrorCode != "checkpoint_not_found" {
		t.Fatalf("externalGrant accessed owner checkpoint: %+v", msgs)
	}

	extTask, extTaskCtx, err := mgr.CreateTask(
		ag.backgroundContext(), "ext-task-1", "ext-run-1", agentcli.KindCodex, "Codex",
		wsDir, "", "Ext task", agentcli.ModeAsk, protocol.AgentApprovalPolicyBalanced,
		extSess.id, !extSess.isOwnerSession(),
	)
	if err != nil {
		t.Fatal(err)
	}
	_ = extTask
	extSess.stopAgentCLI()
	if extTaskCtx.Err() == nil {
		t.Fatal("non-owner externalGrant task was NOT cancelled on session disconnect")
	}
	ownerTask.UpdateStatus(mgr, protocol.AgentTaskStatusDone, "", nil)
	if rawTasks, rErr := os.ReadFile(filepath.Join(tasksDir, "agent-cli-tasks.json")); rErr == nil {
		if strings.Contains(string(rawTasks), "ext-task-1") {
			t.Fatalf("non-owner task was persisted into host owner agent-cli-tasks.json: %s", rawTasks)
		}
	}
}

func TestAgentBatchANonOwnerPermissionModeClampingAndFullAccessRejection(t *testing.T) {
	wsDir := t.TempDir()
	policyPath := filepath.Join(t.TempDir(), "agent-cli-policy.json")
	if err := agentcli.SavePolicy(policyPath, agentcli.Policy{
		Version:            agentcli.PolicyVersion,
		Enabled:            true,
		AllowExternalGuest: true,
		AllowedRoots:       []string{wsDir},
	}); err != nil {
		t.Fatal(err)
	}
	ag := &agent{
		agentPolicyPath: policyPath,
		agentDetectFn: func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
			return []agentcli.DetectedAgent{{
				ID: agentcli.KindClaude, Name: "Claude", Kind: agentcli.KindClaude,
				BinaryPath: "/nonexistent/claude", Available: true, Enabled: true,
				SupportsStream: true, SupportsPTY: true,
				DefaultMode: agentcli.ModeFullAccess,
			}}
		},
	}
	t.Cleanup(ag.shutdownAgentTaskManager)

	nonOwner, drain := newCapturedSession(ag, "sess-non-owner", "ctrl-ext-1", false, true)
	t.Cleanup(nonOwner.cancel)

	for _, fullMode := range []string{"full-access", "yolo", "danger-full-access", "bypassPermissions", "always-approve"} {
		det := agentcli.DetectedAgent{DefaultMode: agentcli.ModeFullAccess}
		if _, _, err := nonOwner.sanitizeAgentModeAndPolicy(fullMode, protocol.AgentApprovalPolicySafeAuto, &det); !errors.Is(err, errAgentFullAccessForbidden) {
			t.Fatalf("non-owner mode %q should be forbidden, got err=%v", fullMode, err)
		}
	}

	// Verify handleAgentRun, handleAgentHandoff, and execAgentPtyOpen all reject full-access with ErrorCode="forbidden".
	nonOwner.handleAgentRun(protocol.AgentMessage{
		Type: protocol.AgentMsgRun, RequestID: "r-full", RunID: "run-full",
		AgentID: agentcli.KindClaude, Cwd: wsDir, Mode: "full-access", Prompt: "hi",
	}, 0, nil)
	msgs := drain()
	if len(msgs) != 1 || msgs[0].ErrorCode != "forbidden" {
		t.Fatalf("handleAgentRun full-access = %+v, want forbidden", msgs)
	}

	nonOwner.handleAgentHandoff(protocol.AgentMessage{
		Type: protocol.AgentMsgHandoff, RequestID: "h-full",
		AgentID: agentcli.KindClaude, Cwd: wsDir, Mode: "yolo", Prompt: "continue",
	})
	msgs = drain()
	if len(msgs) != 1 || msgs[0].ErrorCode != "forbidden" {
		t.Fatalf("handleAgentHandoff yolo = %+v, want forbidden", msgs)
	}

	nonOwner.execAgentPtyOpen(agentPtyOp{
		kind:  agentPtyOpOpen,
		epoch: 1,
		msg: protocol.AgentMessage{
			Type: protocol.AgentMsgPtyOpen, RequestID: "p-full",
			AgentID: agentcli.KindClaude, Cwd: wsDir, Mode: "danger-full-access",
		},
	})
	msgs = drain()
	if len(msgs) != 1 || msgs[0].ErrorCode != "forbidden" {
		t.Fatalf("execAgentPtyOpen danger-full-access = %+v, want forbidden", msgs)
	}

	// Clamping: empty / approve-for-me / full-auto + safe_auto + host DefaultMode=full-access -> clamped to ModeAsk + Balanced!
	det := agentcli.DetectedAgent{DefaultMode: agentcli.ModeFullAccess}
	gotMode, gotPol, err := nonOwner.sanitizeAgentModeAndPolicy("approve-for-me", protocol.AgentApprovalPolicySafeAuto, &det)
	if err != nil || gotMode != agentcli.ModeAsk || gotPol != protocol.AgentApprovalPolicyBalanced || det.DefaultMode != agentcli.ModeAsk {
		t.Fatalf("clamped = (mode=%q, pol=%q, defaultMode=%q, err=%v), want (ask, balanced, ask, nil)",
			gotMode, gotPol, det.DefaultMode, err)
	}
	// Read-only plan mode and strict approval policy remain intact.
	gotPlan, gotStrict, err := nonOwner.sanitizeAgentModeAndPolicy("plan", protocol.AgentApprovalPolicyStrict, &det)
	if err != nil || gotPlan != "plan" || gotStrict != protocol.AgentApprovalPolicyStrict {
		t.Fatalf("plan+strict = (%q, %q, %v)", gotPlan, gotStrict, err)
	}
}

func TestAgentBatchACreateTaskExplicitRunIDAndActiveCollision(t *testing.T) {
	tmp := t.TempDir()
	mgr := newAgentTaskManager(filepath.Join(tmp, "agent-cli-tasks.json"))
	defer mgr.Shutdown()

	// 1. Active task ID collision MUST be rejected without clobbering active task.
	t1, _, err := mgr.CreateTask(
		context.Background(), "run-1", "run-1", "codex", "Codex", tmp, "conv-1", "Turn 1",
		agentcli.ModeAsk, protocol.AgentApprovalPolicyBalanced, "sess-1", false,
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, dupErr := mgr.CreateTask(
		context.Background(), "run-1", "run-2", "codex", "Codex", tmp, "conv-2", "Turn 2",
		agentcli.ModeAsk, protocol.AgentApprovalPolicyBalanced, "sess-1", false,
	); !errors.Is(dupErr, errAgentTaskIDBusy) {
		t.Fatalf("expected errAgentTaskIDBusy on active taskID collision, got %v", dupErr)
	}

	// 2. Finish Turn 1; simulate legacy iOS Turn 2 reusing taskID="run-1" with explicit runID="run-2".
	t1.UpdateStatus(mgr, protocol.AgentTaskStatusDone, "", nil)

	// Non-owner must NEVER overwrite an owner's finished task ID.
	if _, _, guestOverwriteErr := mgr.CreateTask(
		context.Background(), "run-1", "run-2", "codex", "Codex", tmp, "", "Guest collide",
		agentcli.ModeAsk, protocol.AgentApprovalPolicyBalanced, "sess-guest", true,
	); !errors.Is(guestOverwriteErr, errAgentTaskIDBusy) {
		t.Fatalf("expected non-owner taskID overwrite to fail with errAgentTaskIDBusy, got %v", guestOverwriteErr)
	}

	t2, _, err := mgr.CreateTask(
		context.Background(), "run-1", "run-2", "codex", "Codex", tmp, "conv-1", "Turn 2",
		agentcli.ModeAsk, protocol.AgentApprovalPolicyBalanced, "sess-1", false,
	)
	if err != nil {
		t.Fatalf("CreateTask with finished taskID + new runID failed: %v", err)
	}
	var emitted []protocol.AgentMessage
	_, _, _ = t2.AttachSubscriber("sess-1", 0, false, func(m protocol.AgentMessage) {
		emitted = append(emitted, m)
	})
	t2.EmitEvent(mgr, protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta, Text: "turn-2-delta"})
	if len(emitted) != 1 || emitted[0].RunID != "run-2" || emitted[0].TaskID != "run-1" {
		t.Fatalf("expected emitted event to preserve explicit RunID=run-2 (TaskID=run-1), got %+v", emitted)
	}
}

func TestAgentBatchAPathUploadWorktreeAndActiveWriterGitGuards(t *testing.T) {
	// 1. UNC / device path rejection in resolveAddRootDirWithFS before touching filesystem.
	for _, unc := range []string{
		`\\attacker.example\share\repo`,
		`\\?\UNC\attacker.example\share\repo`,
		`//?/UNC/attacker.example/share/repo`,
		`\\.\pipe\deskpeer`,
	} {
		fsTouched := false
		_, err := resolveAddRootDirWithFS(unc, "", func(fn func() error) error {
			fsTouched = true
			return fn()
		})
		if err == nil || fsTouched {
			t.Fatalf("UNC/device path %q was not rejected before FS access: err=%v fsTouched=%v", unc, err, fsTouched)
		}
	}
	if !isAgentUNCOrDevicePathForOS("windows", `//attacker.example/share/repo`) {
		t.Fatal("expected forward-slash UNC path to be rejected on windows")
	}

	// 2. shortUploadPrefix disambiguates colliding 10-char prefixes & preserves detached task attachments on disconnect.
	wsDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	policyPath := filepath.Join(t.TempDir(), "agent-cli-policy.json")
	historyPath := filepath.Join(t.TempDir(), "agent-cli-sessions.json")
	if err := agentcli.SavePolicy(policyPath, agentcli.Policy{
		Version:      agentcli.PolicyVersion,
		Enabled:      true,
		AllowedRoots: []string{wsDir},
	}); err != nil {
		t.Fatal(err)
	}
	ag := &agent{
		agentPolicyPath:  policyPath,
		agentHistoryPath: historyPath,
		agentNativeHome:  wsDir,
		agentDetectFn: func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
			return []agentcli.DetectedAgent{
				{ID: agentcli.KindCodex, Name: "Codex", Kind: agentcli.KindCodex, BinaryPath: "/nonexistent/codex", Available: true, Enabled: true, SupportsStream: true},
				{ID: agentcli.KindClaude, Name: "Claude", Kind: agentcli.KindClaude, BinaryPath: "/nonexistent/claude", Available: true, Enabled: true, SupportsStream: true},
			}
		},
	}
	t.Cleanup(ag.shutdownAgentTaskManager)

	ownerSess, drain := newCapturedSession(ag, "sess-owner-up", "ctrl-owner", true, false)
	t.Cleanup(ownerSess.cancel)

	uploadOne := func(id string, body []byte) {
		t.Helper()
		sum := sha256.Sum256(body)
		ownerSess.handleAgentUploadStart(protocol.AgentMessage{
			Type: protocol.AgentMsgUploadStart, UploadID: id, Cwd: wsDir,
			FileName: "clipboard.png", MimeType: "image/png", Size: int64(len(body)),
		})
		ownerSess.handleAgentUploadChunk(protocol.AgentMessage{
			Type: protocol.AgentMsgUploadChunk, UploadID: id, Offset: 0,
			Data: protocol.EncodeAgentUploadData(body),
		})
		ownerSess.handleAgentUploadFinish(protocol.AgentMessage{
			Type: protocol.AgentMsgUploadFinish, UploadID: id, Sha256: hex.EncodeToString(sum[:]),
		})
	}
	body1 := []byte("FIRST_SCREENSHOT_BYTES")
	body2 := []byte("SECOND_SCREENSHOT_BYTES")
	// Both share the exact first 16 chars "upload-attachment"!
	uploadOne("upload-attachment-1", body1)
	uploadOne("upload-attachment-2", body2)
	_ = drain()

	atts, err := ownerSess.resolveStagedAttachments([]string{"upload-attachment-1", "upload-attachment-2"}, wsDir)
	if err != nil || len(atts) != 2 {
		t.Fatalf("resolveStagedAttachments failed: err=%v atts=%+v", err, atts)
	}
	if atts[0].AbsPath == atts[1].AbsPath {
		t.Fatalf("shortUploadPrefix collision: both uploads resolved to %q", atts[0].AbsPath)
	}
	if got1, _ := os.ReadFile(atts[0].AbsPath); !bytes.Equal(got1, body1) {
		t.Fatalf("attachment 1 clobbered: got %q, want %q", got1, body1)
	}
	if got2, _ := os.ReadFile(atts[1].AbsPath); !bytes.Equal(got2, body2) {
		t.Fatalf("attachment 2 mismatch: got %q, want %q", got2, body2)
	}

	// Start a detached owner background task in wsDir, then disconnect WebRTC (stopAgentCLI):
	// staged attachments MUST remain on disk until the task finishes, then clean up automatically!
	mgr := ag.ensureAgentTaskManager()
	bgTask, _, err := mgr.CreateTask(
		ag.backgroundContext(), "bg-att-task", "bg-att-run", agentcli.KindCodex, "Codex",
		wsDir, "conv-bg", "Analyze screenshots", agentcli.ModeAsk, protocol.AgentApprovalPolicyBalanced,
		ownerSess.id, false,
	)
	if err != nil {
		t.Fatal(err)
	}
	ownerSess.stopAgentCLI()
	for i, att := range atts {
		if _, stErr := os.Stat(att.AbsPath); stErr != nil {
			t.Fatalf("attachment %d deleted prematurely on disconnect while background task active: %v", i+1, stErr)
		}
	}
	bgTask.UpdateStatus(mgr, protocol.AgentTaskStatusDone, "", nil)
	for i, att := range atts {
		if _, stErr := os.Stat(att.AbsPath); !os.IsNotExist(stErr) {
			t.Fatalf("deferred attachment %d was not cleaned up after detached task completed: err=%v", i+1, stErr)
		}
	}

	// 3. Git worktree leak cleanup, Arena slot pre-check, and active-writer git_revert_file / rollback_checkpoint guards.
	if _, err := exec.LookPath("git"); err != nil {
		return
	}
	cleanGitEnv := func() []string {
		var out []string
		for _, kv := range os.Environ() {
			key, _, _ := strings.Cut(kv, "=")
			switch strings.ToUpper(key) {
			case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE",
				"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES",
				"GIT_PREFIX", "GIT_SUPER_PREFIX", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT":
				continue
			}
			out = append(out, kv)
		}
		return out
	}()
	runGit := func(args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", wsDir}, args...)...)
		c.Env = cleanGitEnv
		if out, gErr := c.CombinedOutput(); gErr != nil {
			t.Fatalf("git %v: %v\n%s", args, gErr, out)
		}
	}
	runGit("init")
	runGit("config", "user.email", "test@deskpeer.local")
	runGit("config", "user.name", "Test")
	trackedFile := filepath.Join(wsDir, "app.go")
	if err := os.WriteFile(trackedFile, []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "app.go")
	runGit("commit", "-m", "initial")

	cp, err := agentcli.CreateGitCheckpoint(context.Background(), wsDir, "cp-active-guard")
	if err != nil || cp == nil {
		t.Fatalf("CreateGitCheckpoint: %v", err)
	}
	cp.OwnerSessionID = "sess-git-owner"
	mgr.checkpoints.Put(cp)
	if err := os.WriteFile(trackedFile, []byte("package main // edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	gitOwner, drainGit := newCapturedSession(ag, "sess-git-owner", "ctrl-owner", true, false)
	t.Cleanup(gitOwner.cancel)

	// Fill all 6 concurrent task slots (1 in wsDir + 5 in other dirs) to test BOTH active-writer Git guards AND worktree/Arena task_limit cleanup!
	activeWsTask, _, err := mgr.CreateTask(
		ag.backgroundContext(), "active-ws-1", "active-ws-1", agentcli.KindCodex, "Codex",
		wsDir, "conv-live-git", "Editing repo", agentcli.ModeAsk, protocol.AgentApprovalPolicyBalanced,
		gitOwner.id, false,
	)
	if err != nil {
		t.Fatal(err)
	}

	// Active task in wsDir MUST block git_revert_file and rollback_checkpoint with run_already_active!
	gitOwner.handleAgentGitRevertFile(protocol.AgentMessage{
		Type: protocol.AgentMsgGitRevertFile, RequestID: "rev-busy", Cwd: wsDir, Path: "app.go",
	})
	msgs := drainGit()
	if len(msgs) != 1 || msgs[0].ErrorCode != "run_already_active" {
		t.Fatalf("expected run_already_active for git_revert_file while task active, got %+v", msgs)
	}
	gitOwner.handleAgentRollbackCheckpoint(protocol.AgentMessage{
		Type: protocol.AgentMsgRollbackCheckpoint, RequestID: "rb-busy", Cwd: wsDir, CheckpointID: "cp-active-guard",
	})
	msgs = drainGit()
	if len(msgs) != 1 || msgs[0].ErrorCode != "run_already_active" {
		t.Fatalf("expected run_already_active for rollback_checkpoint while task active, got %+v", msgs)
	}

	otherCwd := t.TempDir()
	var fillerTasks []*managedAgentTask
	for i := 0; i < maxConcurrentAgentTasks-1; i++ {
		id := "filler-" + string(rune('a'+i))
		ft, _, fErr := mgr.CreateTask(
			ag.backgroundContext(), id, id, agentcli.KindCodex, "Codex",
			otherCwd, "", "Filler", agentcli.ModeAsk, protocol.AgentApprovalPolicyBalanced,
			gitOwner.id, false,
		)
		if fErr != nil {
			t.Fatal(fErr)
		}
		fillerTasks = append(fillerTasks, ft)
	}

	// Arena with 0 slots free MUST fail with task_limit BEFORE creating any worktrees!
	gitOwner.handleAgentArenaRun(protocol.AgentMessage{
		Type:      protocol.AgentMsgArenaRun,
		RequestID: "arena-full",
		Cwd:       wsDir,
		Prompt:    "compare fixes",
		AgentIDs:  []string{agentcli.KindCodex, agentcli.KindClaude},
	})
	msgs = drainGit()
	if len(msgs) != 1 || msgs[0].ErrorCode != "task_limit" {
		t.Fatalf("expected task_limit from arena_run when task slots full, got %+v", msgs)
	}
	wts, err := agentcli.ListTaskWorktreesInRoots(context.Background(), wsDir, []string{wsDir})
	if err != nil || len(wts) != 0 {
		t.Fatalf("arena_run leaked worktrees on task_limit rejection: err=%v wts=%+v", err, wts)
	}

	// Single-run UseWorktree=true hitting CreateTask task_limit MUST clean up its newly created worktree!
	gitOwner.handleAgentRun(protocol.AgentMessage{
		Type:        protocol.AgentMsgRun,
		RequestID:   "wt-full",
		RunID:       "run-wt-full",
		AgentID:     agentcli.KindCodex,
		Cwd:         wsDir,
		Prompt:      "isolated change",
		UseWorktree: true,
	}, 0, nil)
	msgs = drainGit()
	var sawTaskLimit bool
	for _, m := range msgs {
		if m.Type == protocol.AgentMsgError && m.ErrorCode == "task_limit" {
			sawTaskLimit = true
		}
	}
	if !sawTaskLimit {
		t.Fatalf("expected task_limit error on UseWorktree=true when full, got %+v", msgs)
	}
	wts, err = agentcli.ListTaskWorktreesInRoots(context.Background(), wsDir, []string{wsDir})
	if err != nil || len(wts) != 0 {
		t.Fatalf("handleAgentRun(UseWorktree=true) leaked worktree after CreateTask failure: err=%v wts=%+v", err, wts)
	}

	// Finish active tasks -> rollback_checkpoint now succeeds cleanly!
	activeWsTask.UpdateStatus(mgr, protocol.AgentTaskStatusDone, "", nil)
	for _, ft := range fillerTasks {
		ft.UpdateStatus(mgr, protocol.AgentTaskStatusDone, "", nil)
	}
	gitOwner.handleAgentRollbackCheckpoint(protocol.AgentMessage{
		Type: protocol.AgentMsgRollbackCheckpoint, RequestID: "rb-ok", Cwd: wsDir, CheckpointID: "cp-active-guard",
	})
	msgs = drainGit()
	if len(msgs) != 1 || msgs[0].Type != protocol.AgentMsgRollbackResult || !msgs[0].OK {
		t.Fatalf("expected rollback_result OK after active task finished, got %+v", msgs)
	}
}

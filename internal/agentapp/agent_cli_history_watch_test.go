package agentapp

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/identity"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/unattended"
)

func writeHistoryWatchFixtureAtomic(t *testing.T, path string, data []byte) {
	t.Helper()
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		t.Fatalf("write temp %s: %v", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatalf("rename %s -> %s: %v", tmp, path, err)
	}
}

func TestAgentHistoryWatchPushesLiveExternalUpdatesAndCompletion(t *testing.T) {
	prevActive := agentHistoryWatchActiveInterval
	prevIdle := agentHistoryWatchIdleInterval
	prevSlow := agentHistoryWatchSlowIdleInterval
	agentHistoryWatchActiveInterval = 30 * time.Millisecond
	agentHistoryWatchIdleInterval = 60 * time.Millisecond
	agentHistoryWatchSlowIdleInterval = 120 * time.Millisecond
	t.Cleanup(func() {
		agentHistoryWatchActiveInterval = prevActive
		agentHistoryWatchIdleInterval = prevIdle
		agentHistoryWatchSlowIdleInterval = prevSlow
	})

	home := t.TempDir()
	allowedRoot := filepath.Join(home, "workspaces")
	proj := filepath.Join(allowedRoot, "deskpeer")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	policyPath := filepath.Join(home, "agent-cli-policy.json")
	historyPath := filepath.Join(home, "agent-cli-sessions.json")
	if err := agentcli.SavePolicy(policyPath, agentcli.Policy{
		Version:      agentcli.PolicyVersion,
		Enabled:      true,
		AllowedRoots: []string{allowedRoot},
	}); err != nil {
		t.Fatal(err)
	}

	convID := "019d9c00-3333-7000-8000-watchcodex001"
	rollout := filepath.Join(home, ".codex", "sessions", "2026", "12", "31", "rollout-"+convID+".jsonl")
	if err := os.MkdirAll(filepath.Dir(rollout), 0o755); err != nil {
		t.Fatal(err)
	}
	cwdJSON, _ := json.Marshal(proj)
	nowStr := time.Now().UTC().Format(time.RFC3339)

	initialLines := []string{
		`{"type":"session_meta","timestamp":"` + nowStr + `","payload":{"id":"` + convID + `","cwd":` + string(cwdJSON) + `}}`,
		`{"type":"event_msg","timestamp":"` + nowStr + `","payload":{"type":"task_started","turn_id":"t1"}}`,
		`{"type":"response_item","timestamp":"` + nowStr + `","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Run long build"}]}}`,
		`{"type":"response_item","timestamp":"` + nowStr + `","payload":{"type":"function_call","call_id":"c1","name":"exec_command","arguments":"{\"cmd\":\"go test ./...\"}"}}`,
		`{"type":"response_item","timestamp":"` + nowStr + `","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Step 1 started."}]}}`,
	}
	writeHistoryWatchFixtureAtomic(t, rollout, []byte(strings.Join(initialLines, "\n")+"\n"))

	mockBin := filepath.Join(home, "mock-codex")
	if err := os.WriteFile(mockBin, []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	id, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	ag := &agent{
		identity:         id,
		gate:             unattended.NewGate(),
		prompter:         escalatePrompter{},
		pending:          make(map[string]*pendingApproval),
		agentPolicyPath:  policyPath,
		agentHistoryPath: historyPath,
		agentNativeHome:  home,
		log:              slog.New(slog.NewTextHandler(io.Discard, nil)),
		agentDetectFn: func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
			return []agentcli.DetectedAgent{{
				ID:             agentcli.KindCodex,
				Name:           "Codex CLI",
				Kind:           agentcli.KindCodex,
				BinaryPath:     mockBin,
				Version:        "0.50.0",
				Available:      true,
				Enabled:        true,
				SupportsStream: true,
				SupportsPTY:    true,
			}}
		},
	}

	_, dc, ch, cleanup := newAgentLoopbackPair(t, ag, "ctrl-owner", true)
	defer cleanup()

	_ = recvAgentWire(t, ch) // initial catalog

	// 1. Initial history_load returns active InProgress=true snapshot.
	sendAgentWire(t, dc, protocol.AgentMessage{
		Type:           protocol.AgentMsgHistoryLoad,
		RequestID:      "req-watch-1",
		AgentID:        agentcli.KindCodex,
		Cwd:            proj,
		ConversationID: convID,
		Limit:          40,
	})
	first := recvAgentWire(t, ch)
	if first.Type != protocol.AgentMsgHistoryMessages || !first.InProgress || first.Refresh {
		t.Fatalf("expected initial in-progress history_messages, got %+v", first)
	}
	if len(first.Messages) != 2 || !first.Messages[1].InProgress || len(first.Messages[1].Tools) != 1 || first.Messages[1].Tools[0].Status != "running" {
		t.Fatalf("unexpected initial messages: %+v", first.Messages)
	}

	// 2. External Codex process appends file edit + new text -> watcher pushes Refresh=true live!
	patchJSON, _ := json.Marshal("*** Begin Patch\n*** Update File: main.go\n+ok\n*** End Patch")
	step2 := append(append([]string(nil), initialLines...),
		`{"type":"response_item","timestamp":"`+nowStr+`","payload":{"type":"function_call_output","call_id":"c1","output":"ok"}}`,
		`{"type":"response_item","timestamp":"`+nowStr+`","payload":{"type":"custom_tool_call","call_id":"p1","name":"apply_patch","status":"completed","input":`+string(patchJSON)+`}}`,
		`{"type":"response_item","timestamp":"`+nowStr+`","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Step 2 edited main.go."}]}}`,
	)
	writeHistoryWatchFixtureAtomic(t, rollout, []byte(strings.Join(step2, "\n")+"\n"))
	livePush := recvAgentWire(t, ch)
	if livePush.Type != protocol.AgentMsgHistoryMessages || !livePush.Refresh || !livePush.InProgress {
		t.Fatalf("expected live refresh push with InProgress=true, got %+v", livePush)
	}
	if len(livePush.Messages) != 2 || !strings.Contains(livePush.Messages[1].Text, "Step 2 edited main.go.") || len(livePush.Messages[1].Tools) != 2 {
		t.Fatalf("expected live push to include new text and file_change tool, got %+v", livePush.Messages)
	}

	// 3. External Codex completes the turn -> watcher pushes final Refresh=true with InProgress=false!
	step3 := append(step2,
		`{"type":"event_msg","timestamp":"`+nowStr+`","payload":{"type":"task_complete","turn_id":"t1"}}`,
	)
	writeHistoryWatchFixtureAtomic(t, rollout, []byte(strings.Join(step3, "\n")+"\n"))
	finalPush := recvAgentWire(t, ch)
	if finalPush.Type != protocol.AgentMsgHistoryMessages || !finalPush.Refresh || finalPush.InProgress {
		t.Fatalf("expected final refresh push with InProgress=false, got %+v", finalPush)
	}
	if len(finalPush.Messages) != 2 || finalPush.Messages[1].InProgress {
		t.Fatalf("expected assistant turn settled, got %+v", finalPush.Messages)
	}
}

func TestAgentHistoryWatchSeqRacePolicyRevocationAndExternalGuest(t *testing.T) {
	prevActive := agentHistoryWatchActiveInterval
	prevIdle := agentHistoryWatchIdleInterval
	prevSlow := agentHistoryWatchSlowIdleInterval
	agentHistoryWatchActiveInterval = 25 * time.Millisecond
	agentHistoryWatchIdleInterval = 40 * time.Millisecond
	agentHistoryWatchSlowIdleInterval = 80 * time.Millisecond
	t.Cleanup(func() {
		agentHistoryWatchActiveInterval = prevActive
		agentHistoryWatchIdleInterval = prevIdle
		agentHistoryWatchSlowIdleInterval = prevSlow
	})

	home := t.TempDir()
	allowedRoot := filepath.Join(home, "workspaces")
	proj := filepath.Join(allowedRoot, "deskpeer")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	policyPath := filepath.Join(home, "agent-cli-policy.json")
	historyPath := filepath.Join(home, "agent-cli-sessions.json")
	if err := agentcli.SavePolicy(policyPath, agentcli.Policy{
		Version:            agentcli.PolicyVersion,
		Enabled:            true,
		AllowExternalGuest: true,
		AllowedRoots:       []string{allowedRoot},
	}); err != nil {
		t.Fatal(err)
	}

	convA := "019d9c00-4444-7000-8000-watchrace0001"
	convB := "019d9c00-4444-7000-8000-watchrace0002"
	cwdJSON, _ := json.Marshal(proj)
	nowStr := time.Now().UTC().Format(time.RFC3339)
	rolloutA := filepath.Join(home, ".codex", "sessions", "2026", "12", "31", "rollout-"+convA+".jsonl")
	if err := os.MkdirAll(filepath.Dir(rolloutA), 0o755); err != nil {
		t.Fatal(err)
	}
	baseLines := []string{
		`{"type":"session_meta","timestamp":"` + nowStr + `","payload":{"id":"` + convA + `","cwd":` + string(cwdJSON) + `}}`,
		`{"type":"event_msg","timestamp":"` + nowStr + `","payload":{"type":"task_started","turn_id":"t1"}}`,
		`{"type":"response_item","timestamp":"` + nowStr + `","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"work"}]}}`,
		`{"type":"response_item","timestamp":"` + nowStr + `","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"working"}]}}`,
	}
	writeHistoryWatchFixtureAtomic(t, rolloutA, []byte(strings.Join(baseLines, "\n")+"\n"))

	mockBin := filepath.Join(home, "mock-codex")
	if err := os.WriteFile(mockBin, []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	id, err := identity.Generate()
	if err != nil {
		t.Fatal(err)
	}
	ag := &agent{
		identity:         id,
		gate:             unattended.NewGate(),
		prompter:         escalatePrompter{},
		pending:          make(map[string]*pendingApproval),
		agentPolicyPath:  policyPath,
		agentHistoryPath: historyPath,
		agentNativeHome:  home,
		log:              slog.New(slog.NewTextHandler(io.Discard, nil)),
		agentDetectFn: func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
			return []agentcli.DetectedAgent{{
				ID: agentcli.KindCodex, Name: "Codex CLI", Kind: agentcli.KindCodex,
				BinaryPath: mockBin, Available: true, Enabled: true, SupportsStream: true,
			}}
		},
	}

	// 1. Stale watchSeq cannot clobber a newer conversation watcher, and agentRunInFlight blocks start.
	sess, dc, ch, cleanup := newAgentLoopbackPair(t, ag, "ctrl-owner", true)
	defer cleanup()
	_ = recvAgentWire(t, ch) // catalog

	seqA := sess.bumpAgentHistoryWatchSeq()
	seqB := sess.bumpAgentHistoryWatchSeq()
	sess.startAgentHistoryWatch(seqB, agentcli.KindCodex, agentcli.KindCodex, proj, convB, 40, agentcli.TranscriptResult{InProgress: true}, "fpB")
	// Late-arriving goroutine from Conv A tries to start with stale seqA -> must be rejected.
	sess.startAgentHistoryWatch(seqA, agentcli.KindCodex, agentcli.KindCodex, proj, convA, 40, agentcli.TranscriptResult{InProgress: true}, "fpA")
	sess.agentMu.Lock()
	activeW := sess.agentHistoryWatch
	sess.agentMu.Unlock()
	if activeW == nil || activeW.convID != convB {
		t.Fatalf("stale seqA overwrote newer watcher for convB: got %+v", activeW)
	}
	sess.stopAgentHistoryWatch()

	// Active DeskPeer run on convA must prevent history watcher for convA from starting,
	// while still allowing an external history watcher on convB!
	seqRunA := sess.bumpAgentHistoryWatchSeq()
	_, relRunA, okRunA := sess.acquireAgentRunSlot("run-watch-block-a", "run-watch-block-a", agentcli.KindCodex, convA)
	if !okRunA {
		t.Fatal("failed to acquire active run slot for convA")
	}
	sess.startAgentHistoryWatch(seqRunA, agentcli.KindCodex, agentcli.KindCodex, proj, convA, 40, agentcli.TranscriptResult{InProgress: true}, "fpA")
	sess.agentMu.Lock()
	if sess.agentHistoryWatch != nil {
		sess.agentMu.Unlock()
		relRunA()
		t.Fatalf("expected watcher for convA blocked while convA has an active DeskPeer run")
	}
	sess.agentMu.Unlock()

	seqRunB := sess.bumpAgentHistoryWatchSeq()
	sess.startAgentHistoryWatch(seqRunB, agentcli.KindCodex, agentcli.KindCodex, proj, convB, 40, agentcli.TranscriptResult{InProgress: true}, "fpB")
	sess.agentMu.Lock()
	watchOnB := sess.agentHistoryWatch
	sess.agentMu.Unlock()
	if watchOnB == nil || watchOnB.convID != convB {
		relRunA()
		t.Fatalf("expected external watcher for convB to run while convA is active, got %+v", watchOnB)
	}
	sess.stopAgentHistoryWatch()
	relRunA()

	// 2. Mid-watch policy revocation (disabling codex agent) must terminate watcher cleanly with zero pushes.
	sendAgentWire(t, dc, protocol.AgentMessage{
		Type:           protocol.AgentMsgHistoryLoad,
		RequestID:      "req-revoke-1",
		AgentID:        agentcli.KindCodex,
		Cwd:            proj,
		ConversationID: convA,
		Limit:          40,
	})
	initResp := recvAgentWire(t, ch)
	if initResp.Type != protocol.AgentMsgHistoryMessages || !initResp.InProgress {
		t.Fatalf("expected active initial load, got %+v", initResp)
	}

	// Revoke codex in host policy, then mutate rolloutA -> watcher must stop and push nothing!
	if err := agentcli.SavePolicy(policyPath, agentcli.Policy{
		Version:      agentcli.PolicyVersion,
		Enabled:      true,
		AllowedRoots: []string{allowedRoot},
		Agents: []agentcli.AgentConfig{
			{ID: agentcli.KindCodex, Enabled: false},
		},
	}); err != nil {
		t.Fatal(err)
	}
	mutated := append(append([]string(nil), baseLines...),
		`{"type":"response_item","timestamp":"`+nowStr+`","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"secret after revoke"}]}}`,
	)
	writeHistoryWatchFixtureAtomic(t, rolloutA, []byte(strings.Join(mutated, "\n")+"\n"))

	select {
	case leaked := <-ch:
		t.Fatalf("watcher leaked message after policy revocation: %+v", leaked)
	case <-time.After(180 * time.Millisecond):
	}

	// 3. External guest session must NEVER start a host-wide transcript watcher.
	if err := agentcli.SavePolicy(policyPath, agentcli.Policy{
		Version:            agentcli.PolicyVersion,
		Enabled:            true,
		AllowExternalGuest: true,
		AllowedRoots:       []string{allowedRoot},
	}); err != nil {
		t.Fatal(err)
	}
	guestSess, guestDC, guestCh, guestCleanup := newAgentLoopbackPair(t, ag, "guest-external-1", false)
	defer guestCleanup()
	_ = recvAgentWire(t, guestCh) // catalog
	guestSess.recordGuestConvID(convA)
	sendAgentWire(t, guestDC, protocol.AgentMessage{
		Type:           protocol.AgentMsgHistoryLoad,
		RequestID:      "req-guest-1",
		AgentID:        agentcli.KindCodex,
		Cwd:            proj,
		ConversationID: convA,
		Limit:          40,
	})
	guestResp := recvAgentWire(t, guestCh)
	if guestResp.Type != protocol.AgentMsgHistoryMessages {
		t.Fatalf("expected guest history_messages for own convID, got %+v", guestResp)
	}
	guestSess.agentMu.Lock()
	guestWatch := guestSess.agentHistoryWatch
	guestSess.agentMu.Unlock()
	if guestWatch != nil {
		t.Fatalf("external guest must not start transcript watcher, got %+v", guestWatch)
	}
}

func TestSplitAgentMessageToFitShedsToolOutputBeforeDroppingTools(t *testing.T) {
	tools := make([]protocol.AgentHistoryToolItem, 0, 15)
	for i := 0; i < 15; i++ {
		tools = append(tools, protocol.AgentHistoryToolItem{
			Name:    "shell",
			Summary: "go test ./pkg",
			Output:  strings.Repeat("verbose test log line\n", 40),
			Status:  "success",
		})
	}
	msg := protocol.AgentMessage{
		Type:           protocol.AgentMsgHistoryMessages,
		Refresh:        true,
		InProgress:     true,
		ConversationID: "conv-fit-1",
		Messages: []protocol.AgentHistoryMessage{
			{
				Role:       "assistant",
				Text:       "Running long test suite.",
				Tools:      tools,
				InProgress: true,
			},
		},
	}
	const capBytes = 4096
	frames := splitAgentMessageToFit(msg, capBytes)
	if len(frames) != 1 || len(frames[0]) > capBytes {
		t.Fatalf("expected 1 frame <= %d bytes, got %d frames (len0=%d)", capBytes, len(frames), len(frames[0]))
	}
	got, err := protocol.UnmarshalAgentMessage(frames[0])
	if err != nil {
		t.Fatalf("unmarshal fitted frame: %v", err)
	}
	if !got.InProgress || len(got.Messages) != 1 || len(got.Messages[0].Tools) != 15 {
		t.Fatalf("expected all 15 tools preserved after output shedding, got inProgress=%v msgs=%d tools=%d",
			got.InProgress, len(got.Messages), len(got.Messages[0].Tools))
	}
}

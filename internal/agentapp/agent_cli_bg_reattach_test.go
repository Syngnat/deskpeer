package agentapp

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestAgentHistoryLoadAutoReattachesActiveTaskAndStripsPartialAssistant(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	wsDir := filepath.Join(home, "repo")
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	policyPath := filepath.Join(home, "policy.json")
	if err := agentcli.SavePolicy(policyPath, agentcli.Policy{
		Version:      agentcli.PolicyVersion,
		Enabled:      true,
		AllowedRoots: []string{wsDir},
	}); err != nil {
		t.Fatal(err)
	}

	convID := "01950000-7777-7888-8999-reattach00001"
	rolloutDir := filepath.Join(home, ".codex", "sessions", "2027", "01", "02")
	if err := os.MkdirAll(rolloutDir, 0o755); err != nil {
		t.Fatal(err)
	}
	rolloutPath := filepath.Join(rolloutDir, "rollout-2027-01-02T12-00-00-"+convID+".jsonl")
	nowStr := time.Now().UTC().Format(time.RFC3339)
	lines := []string{
		`{"timestamp":"` + nowStr + `","type":"session_meta","payload":{"id":"` + convID + `","cwd":` + mustJSONQuote(t, wsDir) + `}}`,
		// Settled Turn 1
		`{"timestamp":"` + nowStr + `","type":"event_msg","payload":{"type":"task_started","turn_id":"t1"}}`,
		`{"timestamp":"` + nowStr + `","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"First question"}]}}`,
		`{"timestamp":"` + nowStr + `","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"First settled answer."}]}}`,
		`{"timestamp":"` + nowStr + `","type":"event_msg","payload":{"type":"task_complete","turn_id":"t1"}}`,
		// Currently-running Turn 2 partially flushed to disk (must NOT duplicate live stream assistant bubble!)
		`{"timestamp":"` + nowStr + `","type":"event_msg","payload":{"type":"task_started","turn_id":"t2"}}`,
		`{"timestamp":"` + nowStr + `","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Second running prompt"}]}}`,
		`{"timestamp":"` + nowStr + `","type":"response_item","payload":{"type":"function_call","call_id":"c2","name":"exec_command","arguments":"{\"cmd\":\"go test\"}"}}`,
		`{"timestamp":"` + nowStr + `","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Partial flushed assistant text"}]}}`,
	}
	if err := os.WriteFile(rolloutPath, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	ag := &agent{
		agentPolicyPath:  policyPath,
		agentHistoryPath: filepath.Join(home, "history.json"),
		agentNativeHome:  home,
		agentDetectFn: func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
			return []agentcli.DetectedAgent{{
				ID: agentcli.KindCodex, Name: "Codex", Kind: agentcli.KindCodex,
				BinaryPath: os.Args[0], Available: true, Enabled: true, SupportsStream: true,
			}}
		},
	}
	t.Cleanup(ag.shutdownAgentTaskManager)

	ownerSess, drain := newCapturedSession(ag, "sess-reattach", "ctrl-owner", true, false)
	t.Cleanup(ownerSess.stopAgentCLI)

	mgr := ag.ensureAgentTaskManager()
	activeTask, _, err := mgr.CreateTask(
		ag.backgroundContext(), "task-turn2", "run-turn2", agentcli.KindCodex, "Codex",
		wsDir, convID, "Second running prompt", agentcli.ModeAsk, protocol.AgentApprovalPolicyBalanced,
		ownerSess.id, false,
	)
	if err != nil {
		t.Fatal(err)
	}
	activeTask.EmitEvent(mgr, protocol.AgentStreamEvent{Kind: protocol.AgentEventSessionInit, ConversationID: convID})
	activeTask.EmitEvent(mgr, protocol.AgentStreamEvent{Kind: protocol.AgentEventThinkingDelta, Text: "Analyzing tests..."})
	activeTask.EmitEvent(mgr, protocol.AgentStreamEvent{Kind: protocol.AgentEventToolStart, ToolID: "c2", ToolName: "exec_command", ToolSummary: "go test"})
	activeTask.EmitEvent(mgr, protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta, Text: "Live streamed delta"})

	watchSeq := ownerSess.noteAgentHistoryLoadTarget(agentcli.KindCodex, convID)
	ownerSess.handleAgentHistoryLoad(protocol.AgentMessage{
		Type:           protocol.AgentMsgHistoryLoad,
		RequestID:      "hl-reattach-1",
		AgentID:        agentcli.KindCodex,
		Cwd:            wsDir,
		ConversationID: convID,
	}, watchSeq)

	msgs := drain()
	if len(msgs) != 6 {
		t.Fatalf("expected 6 frames (history_messages + task_subscribed + 4 replay events), got %d: %+v", len(msgs), msgs)
	}
	hist := msgs[0]
	if hist.Type != protocol.AgentMsgHistoryMessages || hist.InProgress {
		t.Fatalf("expected settled history_messages(InProgress=false), got %+v", hist)
	}
	if len(hist.Messages) != 3 ||
		hist.Messages[0].Role != "user" || hist.Messages[0].Text != "First question" ||
		hist.Messages[1].Role != "assistant" || hist.Messages[1].Text != "First settled answer." ||
		hist.Messages[2].Role != "user" || hist.Messages[2].Text != "Second running prompt" {
		t.Fatalf("expected trailing partial assistant stripped while keeping user prompt, got %+v", hist.Messages)
	}

	subMsg := msgs[1]
	if subMsg.Type != protocol.AgentMsgTaskSubscribed || subMsg.TaskID != "task-turn2" || subMsg.LastSeq != 4 || subMsg.Task == nil || subMsg.Task.RunID != "run-turn2" {
		t.Fatalf("unexpected task_subscribed frame: %+v", subMsg)
	}
	for i := 0; i < 4; i++ {
		evMsg := msgs[2+i]
		wantSeq := int64(i + 1)
		if evMsg.Type != protocol.AgentMsgEvent || !evMsg.Replay || evMsg.Seq != wantSeq || evMsg.RunID != "run-turn2" {
			t.Fatalf("replay frame %d mismatch: %+v", i, evMsg)
		}
	}

	ownerSess.agentMu.Lock()
	w := ownerSess.agentHistoryWatch
	ownerSess.agentMu.Unlock()
	if w != nil {
		t.Fatalf("expected nil agentHistoryWatch during active task reattach, got %+v", w)
	}

	activeTask.EmitEvent(mgr, protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta, Text: " + live continuation"})
	live := drain()
	if len(live) != 1 || live[0].Type != protocol.AgentMsgEvent || live[0].Replay || live[0].Seq != 5 || live[0].Event.Text != " + live continuation" {
		t.Fatalf("expected live post-reattach event seq=5, got %+v", live)
	}
	activeTask.UpdateStatus(mgr, protocol.AgentTaskStatusDone, "", nil)
}

func TestAgentHistoryWatchScopedPerConversationAndPostRunFocusGuard(t *testing.T) {
	var clockMu sync.Mutex
	virtualNow := time.Now().UTC().Truncate(time.Second)
	origActive := agentHistoryWatchActiveInterval
	origNowFn := agentHistoryWatchNowFn
	agentHistoryWatchActiveInterval = 20 * time.Millisecond
	agentHistoryWatchNowFn = func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return virtualNow
	}
	t.Cleanup(func() {
		agentHistoryWatchActiveInterval = origActive
		agentHistoryWatchNowFn = origNowFn
	})

	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	wsDir := filepath.Join(home, "proj")
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	policyPath := filepath.Join(home, "policy.json")
	if err := agentcli.SavePolicy(policyPath, agentcli.Policy{
		Version:      agentcli.PolicyVersion,
		Enabled:      true,
		AllowedRoots: []string{wsDir},
	}); err != nil {
		t.Fatal(err)
	}

	convManagedA := "01950000-aaaa-7000-8000-managedconv01"
	convExternalB := "01950000-bbbb-7000-8000-externalconv2"
	rolloutDir := filepath.Join(home, ".codex", "sessions", "2027", "01", "02")
	if err := os.MkdirAll(rolloutDir, 0o755); err != nil {
		t.Fatal(err)
	}
	rolloutB := filepath.Join(rolloutDir, "rollout-2027-01-02T13-00-00-"+convExternalB+".jsonl")
	nowStr := virtualNow.Format(time.RFC3339)
	initB := []string{
		`{"timestamp":"` + nowStr + `","type":"session_meta","payload":{"id":"` + convExternalB + `","cwd":` + mustJSONQuote(t, wsDir) + `}}`,
		`{"timestamp":"` + nowStr + `","type":"event_msg","payload":{"type":"task_started","turn_id":"tb1"}}`,
		`{"timestamp":"` + nowStr + `","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"External CLI job"}]}}`,
	}
	writeHistoryWatchFixtureAtomic(t, rolloutB, []byte(strings.Join(initB, "\n")+"\n"))

	det := agentcli.DetectedAgent{
		ID: agentcli.KindCodex, Name: "Codex", Kind: agentcli.KindCodex,
		BinaryPath: os.Args[0], Available: true, Enabled: true, SupportsStream: true,
	}
	ag := &agent{
		agentPolicyPath:  policyPath,
		agentHistoryPath: filepath.Join(home, "history.json"),
		agentNativeHome:  home,
		agentDetectFn: func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
			return []agentcli.DetectedAgent{det}
		},
	}
	t.Cleanup(ag.shutdownAgentTaskManager)

	ownerSess, drain := newCapturedSession(ag, "sess-scoped-watch", "ctrl-owner", true, false)
	t.Cleanup(ownerSess.stopAgentCLI)

	mgr := ag.ensureAgentTaskManager()
	_, relA, ok := ownerSess.acquireAgentRunSlot("run-A", "task-A", agentcli.KindCodex, convManagedA)
	if !ok {
		t.Fatal("failed to acquire slot for run-A")
	}
	ownerSess.noteAgentRunFocus("run-A", agentcli.KindCodex, convManagedA)
	taskA, _, err := mgr.CreateTask(
		ag.backgroundContext(), "task-A", "run-A", agentcli.KindCodex, "Codex",
		wsDir, convManagedA, "Managed A", agentcli.ModeAsk, protocol.AgentApprovalPolicyBalanced,
		ownerSess.id, false,
	)
	if err != nil {
		relA()
		t.Fatal(err)
	}

	seqB := ownerSess.noteAgentHistoryLoadTarget(agentcli.KindCodex, convExternalB)
	ownerSess.handleAgentHistoryLoad(protocol.AgentMessage{
		Type:           protocol.AgentMsgHistoryLoad,
		RequestID:      "hl-ext-b",
		AgentID:        agentcli.KindCodex,
		Cwd:            wsDir,
		ConversationID: convExternalB,
	}, seqB)
	initMsgs := drain()
	if len(initMsgs) != 1 || initMsgs[0].Type != protocol.AgentMsgHistoryMessages || initMsgs[0].ConversationID != convExternalB {
		t.Fatalf("expected initial history_messages for convExternalB while convManagedA active, got %+v", initMsgs)
	}

	updatedB := append(append([]string(nil), initB...),
		`{"timestamp":"`+nowStr+`","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"External step 2 live!"}]}}`,
	)
	writeHistoryWatchFixtureAtomic(t, rolloutB, []byte(strings.Join(updatedB, "\n")+"\n"))

	var collected []protocol.AgentMessage
	waitForAgentMessageMatch(t, drain, &collected, "live external refresh on convExternalB while convManagedA active", func(m protocol.AgentMessage) bool {
		return m.Type == protocol.AgentMsgHistoryMessages && m.Refresh && m.ConversationID == convExternalB &&
			len(m.Messages) >= 2 && strings.Contains(m.Messages[1].Text, "External step 2 live!")
	})

	// User switched away to conv-other-C, then background taskA finishes -> must NOT hijack watcher!
	_ = ownerSess.noteAgentHistoryLoadTarget(agentcli.KindCodex, "conv-other-C")
	taskA.UpdateStatus(mgr, protocol.AgentTaskStatusDone, "", nil)
	relA()
	pol, _, _ := ownerSess.loadEffectiveAgentPolicy()
	ownerSess.resumeOwnerHistoryWatchAfterRun(true, "run-A", det, pol, wsDir, convManagedA)
	ownerSess.agentMu.Lock()
	afterBgWatch := ownerSess.agentHistoryWatch
	ownerSess.agentMu.Unlock()
	if afterBgWatch != nil {
		t.Fatalf("background completion hijacked session watcher onto %q while viewing conv-other-C", afterBgWatch.convID)
	}

	// When user IS focused on convManagedA (did not switch away), post-run watcher DOES start!
	ownerSess.noteAgentRunFocus("run-A-fg", agentcli.KindCodex, convManagedA)
	ownerSess.resumeOwnerHistoryWatchAfterRun(true, "run-A-fg", det, pol, wsDir, convManagedA)
	ownerSess.agentMu.Lock()
	fgWatch := ownerSess.agentHistoryWatch
	ownerSess.agentMu.Unlock()
	if fgWatch == nil || fgWatch.convID != convManagedA {
		t.Fatalf("expected post-run watcher to start when session stayed on %q, got %+v", convManagedA, fgWatch)
	}
}

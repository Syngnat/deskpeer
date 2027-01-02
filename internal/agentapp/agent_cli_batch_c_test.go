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

func TestAgentBatchCActiveUntilZeroIOWatcherGate(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	wsDir := filepath.Join(home, "repo")
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	baseTime := time.Now().UTC().Truncate(time.Second)
	var clockMu sync.Mutex
	virtualNow := baseTime
	advanceClock := func(d time.Duration) {
		clockMu.Lock()
		virtualNow = virtualNow.Add(d)
		clockMu.Unlock()
	}

	origActive := agentHistoryWatchActiveInterval
	origNowFn := agentHistoryWatchNowFn
	agentHistoryWatchActiveInterval = 20 * time.Millisecond
	agentHistoryWatchNowFn = func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return virtualNow
	}
	defer func() {
		agentHistoryWatchActiveInterval = origActive
		agentHistoryWatchNowFn = origNowFn
	}()

	codexDir := filepath.Join(home, ".codex", "sessions", "2027", "01", "02")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}
	convID := "01950000-aaaa-7bbb-8ccc-ddddeeeeffff"
	rolloutPath := filepath.Join(codexDir, "rollout-2027-01-02T11-00-00-"+convID+".jsonl")
	tsStr := baseTime.Format(time.RFC3339)

	// Initial open turn with task_started -> ActiveUntil is baseTime + 2h.
	line1 := `{"timestamp":"` + tsStr + `","type":"session_meta","payload":{"id":"` + convID + `","cwd":` + mustJSONQuote(t, wsDir) + `}}`
	line2 := `{"timestamp":"` + tsStr + `","type":"event_msg","payload":{"type":"task_started"}}`
	line3A := `{"timestamp":"` + tsStr + `","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"MARKER_ALPHA"}]}}`
	// Same exact byte length as line3A so overwriting + restoring mtime keeps fp == lastFP!
	line3B := `{"timestamp":"` + tsStr + `","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"MARKER_BRAVO"}]}}`
	if len(line3A) != len(line3B) {
		t.Fatalf("marker lengths must match: %d vs %d", len(line3A), len(line3B))
	}

	rawA := strings.Join([]string{line1, line2, line3A}, "\n") + "\n"
	rawB := strings.Join([]string{line1, line2, line3B}, "\n") + "\n"
	if err := os.WriteFile(rolloutPath, []byte(rawA), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(rolloutPath, baseTime, baseTime); err != nil {
		t.Fatal(err)
	}

	policyPath := filepath.Join(t.TempDir(), "policy.json")
	if err := agentcli.SavePolicy(policyPath, agentcli.Policy{
		Version:      agentcli.PolicyVersion,
		Enabled:      true,
		AllowedRoots: []string{wsDir},
	}); err != nil {
		t.Fatal(err)
	}
	ag := &agent{
		agentPolicyPath:  policyPath,
		agentHistoryPath: filepath.Join(t.TempDir(), "history.json"),
		agentNativeHome:  home,
		agentDetectFn: func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
			return []agentcli.DetectedAgent{{
				ID: agentcli.KindCodex, Name: "Codex", Kind: agentcli.KindCodex,
				BinaryPath: os.Args[0], Available: true, Enabled: true, SupportsStream: true,
			}}
		},
	}
	t.Cleanup(ag.shutdownAgentTaskManager)

	ownerSess, drain := newCapturedSession(ag, "sess-active-until", "ctrl-owner", true, false)
	t.Cleanup(ownerSess.stopAgentCLI)

	pol, _, err := ownerSess.loadEffectiveAgentPolicy()
	if err != nil {
		t.Fatal(err)
	}
	initial, err := ag.loadAgentConversationTranscript(pol, agentcli.KindCodex, wsDir, convID, 40)
	if err != nil {
		t.Fatal(err)
	}
	if !initial.InProgress || initial.ActiveUntil.IsZero() {
		t.Fatalf("expected initial InProgress=true with non-zero ActiveUntil, got %+v", initial)
	}
	fp := ag.fingerprintAgentConversationTranscript(pol, agentcli.KindCodex, wsDir, convID)

	// Silently swap file bytes from MARKER_ALPHA -> MARKER_BRAVO while preserving exact size + mtime (fp == lastFP)!
	// If the watcher performs ANY disk read before ActiveUntil expires, it will see MARKER_BRAVO and push a refresh!
	if err := os.WriteFile(rolloutPath, []byte(rawB), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(rolloutPath, baseTime, baseTime); err != nil {
		t.Fatal(err)
	}
	if fpAfter := ag.fingerprintAgentConversationTranscript(pol, agentcli.KindCodex, wsDir, convID); fpAfter != fp {
		t.Fatalf("fingerprint changed unexpectedly: %q vs %q", fpAfter, fp)
	}

	watchSeq := ownerSess.bumpAgentHistoryWatchSeq()
	ownerSess.startAgentHistoryWatch(watchSeq, agentcli.KindCodex, agentcli.KindCodex, wsDir, convID, 40, initial, fp)

	// Advance virtual clock across +45m and +90m (still before ActiveUntil = +2h):
	// ZERO disk reads must happen while fp == lastFP && now.Before(ActiveUntil)!
	advanceClock(45 * time.Minute)
	time.Sleep(60 * time.Millisecond)
	advanceClock(45 * time.Minute)
	time.Sleep(60 * time.Millisecond)
	if leaked := drain(); len(leaked) != 0 {
		t.Fatalf("watcher read disk before ActiveUntil while fp==lastFP: %+v", leaked)
	}

	// Now advance virtual clock past ActiveUntil (+2h 5m total): watcher MUST run one decay load and emit MARKER_BRAVO!
	advanceClock(35 * time.Minute)
	deadline := time.Now().Add(2 * time.Second)
	var sawDecayLoad bool
	for time.Now().Before(deadline) {
		for _, m := range drain() {
			if m.Type == protocol.AgentMsgHistoryMessages && m.Refresh && len(m.Messages) > 0 && strings.Contains(m.Messages[0].Text, "MARKER_BRAVO") {
				sawDecayLoad = true
			}
		}
		if sawDecayLoad {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !sawDecayLoad {
		t.Fatal("expected watcher to perform decay transcript load once virtual clock reached ActiveUntil")
	}
}

func TestAgentBatchCTwoLaneSemaphoreIsolationAndWarmRunnerReuse(t *testing.T) {
	wsDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, "readme.md"), []byte("hello deskpeer\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	policyPath := filepath.Join(t.TempDir(), "policy.json")
	if err := agentcli.SavePolicy(policyPath, agentcli.Policy{
		Version:            agentcli.PolicyVersion,
		Enabled:            true,
		AllowExternalGuest: true,
		AllowedRoots:       []string{wsDir},
	}); err != nil {
		t.Fatal(err)
	}
	ag := &agent{
		agentPolicyPath:  policyPath,
		agentHistoryPath: filepath.Join(t.TempDir(), "history.json"),
		agentNativeHome:  wsDir,
		agentDetectFn: func(_ context.Context, _ agentcli.Policy) []agentcli.DetectedAgent {
			return []agentcli.DetectedAgent{{
				ID: agentcli.KindCodex, Name: "Codex", Kind: agentcli.KindCodex,
				BinaryPath: os.Args[0], Available: true, Enabled: true, SupportsStream: true,
			}}
		},
	}
	t.Cleanup(ag.shutdownAgentTaskManager)

	ownerSess, drain := newCapturedSession(ag, "sess-lanes", "ctrl-owner", true, false)
	t.Cleanup(ownerSess.stopAgentCLI)

	// 1. Saturate ALL 4 heavy slots (agentMaxConcurrentHeavyReqs = 4).
	for i := 0; i < agentMaxConcurrentHeavyReqs; i++ {
		if !ownerSess.tryAcquireAgentHeavySlot() {
			t.Fatalf("failed to acquire heavy slot %d", i)
		}
	}
	if ownerSess.tryAcquireAgentHeavySlot() {
		t.Fatal("expected 5th heavy slot acquisition to fail when saturated")
	}

	// Verify heavy message via handleAgentMessage gets too_many_requests while heavy lane is full...
	heavyRaw, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:      protocol.AgentMsgCrossReview,
		RequestID: "heavy-overflow",
		Cwd:       wsDir,
	})
	ownerSess.handleAgentMessage(heavyRaw)
	msgs := drain()
	if len(msgs) != 1 || msgs[0].ErrorCode != "too_many_requests" {
		t.Fatalf("expected too_many_requests for saturated heavy lane, got %+v", msgs)
	}

	// ...while fast metadata / @ autocomplete / file preview / task_list requests SUCCEED via metaSem!
	for _, fastMsg := range []protocol.AgentMessage{
		{Type: protocol.AgentMsgSearchFiles, RequestID: "fast-search", Cwd: wsDir, Query: "read"},
		{Type: protocol.AgentMsgReadFile, RequestID: "fast-read", Cwd: wsDir, Path: "readme.md"},
		{Type: protocol.AgentMsgTaskList, RequestID: "fast-tasks"},
	} {
		raw, mErr := protocol.MarshalAgentMessage(fastMsg)
		if mErr != nil {
			t.Fatal(mErr)
		}
		ownerSess.handleAgentMessage(raw)
	}
	deadline := time.Now().Add(2 * time.Second)
	gotFast := make(map[string]string)
	for len(gotFast) < 3 && time.Now().Before(deadline) {
		for _, m := range drain() {
			if m.Type == protocol.AgentMsgError {
				t.Fatalf("fast metadata request %s failed while heavy lane saturated: %+v", m.RequestID, m)
			}
			gotFast[m.RequestID] = m.Type
		}
		if len(gotFast) < 3 {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if len(gotFast) != 3 {
		t.Fatalf("expected all 3 fast metadata requests to complete while heavy lane full, got %+v", gotFast)
	}
	for i := 0; i < agentMaxConcurrentHeavyReqs; i++ {
		ownerSess.releaseAgentHeavySlot()
	}

	// 2. Warm stream Runner reuse across sequential owner turns + isolation when busy/non-owner + eviction on cancel!
	r1, rel1, shared1 := ownerSess.acquireWarmStreamRunner()
	if !shared1 || r1 == nil {
		t.Fatal("expected owner session to acquire shared warm stream runner")
	}
	// Concurrent second turn while r1 is busy MUST spin up an isolated ephemeral runner!
	rConcurrent, relConcurrent, sharedConcurrent := ownerSess.acquireWarmStreamRunner()
	if sharedConcurrent || rConcurrent == nil || rConcurrent == r1 {
		t.Fatal("expected concurrent turn while warm runner busy to receive distinct ephemeral runner")
	}
	relConcurrent(false)

	// Release r1 cleanly (evict=false) -> next sequential turn MUST reuse exact same *agentcli.Runner!
	rel1(false)
	r2, rel2, shared2 := ownerSess.acquireWarmStreamRunner()
	if !shared2 || r2 != r1 {
		t.Fatalf("expected sequential owner turn to reuse warm runner %p, got %p (shared=%v)", r1, r2, shared2)
	}
	rel2(false)

	// Non-owner session MUST NEVER share or retain a warm stream runner.
	nonOwner, _ := newCapturedSession(ag, "sess-no-warm", "guest-1", false, false)
	t.Cleanup(nonOwner.stopAgentCLI)
	rg1, relG1, sharedG1 := nonOwner.acquireWarmStreamRunner()
	relG1(false)
	rg2, relG2, sharedG2 := nonOwner.acquireWarmStreamRunner()
	relG2(false)
	if sharedG1 || sharedG2 || rg1 == rg2 {
		t.Fatal("non-owner session must not retain a persistent warm runner")
	}

	// recordAgentCancelSync MUST evict the warm runner so the next turn gets a fresh Runner.
	ownerSess.recordAgentCancelSync("")
	r3, rel3, shared3 := ownerSess.acquireWarmStreamRunner()
	if !shared3 || r3 == r1 {
		t.Fatal("expected recordAgentCancelSync to evict prior warm runner")
	}
	rel3(true)
}

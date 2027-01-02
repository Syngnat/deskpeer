package main

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestAgentBatchBExternalInProgressQueueingAutoDrainAndSendNowSettlesLiveBubbles(t *testing.T) {
	for _, preset := range []string{"12t", PresetIDN4} {
		a, cs, snapshotSent, clearSent := setupBatchAAgentFixture(t, preset)
		as := cs.ensureAgentState()
		as.mu.Lock()
		as.ready.Store(true)
		as.conversationID = "conv-ext"
		as.mu.Unlock()

		// 1. Live external CLI turn arrives: ExternalInProgress=true, toolsExpanded=true by default (L-242).
		cs.handleAgentHistoryMessages(protocol.AgentMessage{
			Type:           protocol.AgentMsgHistoryMessages,
			ConversationID: "conv-ext",
			AgentID:        "agy",
			InProgress:     true,
			TotalMessages:  2,
			Messages: []protocol.AgentHistoryMessage{
				{Role: "user", Text: "run test suite"},
				{
					Role:       "assistant",
					InProgress: true,
					Tools: []protocol.AgentHistoryToolItem{
						{Name: "bash", Summary: "go test ./...", Output: "ok pkg1", Status: "running"},
						{Name: "bash", Summary: "go vet ./...", Output: "checking", Status: "running"},
					},
				},
			},
		})
		defer func() {
			as.mu.Lock()
			as.stopElapsedTickerLocked()
			as.mu.Unlock()
		}()

		snap := cs.agentSnapshot()
		if !snap.ExternalInProgress {
			t.Fatalf("preset=%s: expected ExternalInProgress=true", preset)
		}
		if len(snap.Messages) != 2 || !snap.Messages[1].Streaming || !snap.Messages[1].ToolsExpanded {
			t.Fatalf("preset=%s: expected streaming assistant turn with ToolsExpanded=true (L-242), got %+v", preset, snap.Messages)
		}

		// Both 12T and N4 render the live external indicator bar and "Send Now" action.
		cs.setAgentDraft("queued follow-up")
		var tt *ui.Tester
		if preset == PresetIDN4 {
			tt = ui.NewTester(a.renderN4SessionView, 1280, 820)
		} else {
			tt = ui.NewTester(a.sessionView, 1280, 820)
		}
		if !tt.HasText("External CLI is running — Send queues until current turn finishes") || !tt.HasText("Send Now") {
			t.Fatalf("preset=%s: missing external CLI live bar or Send Now button; texts=%v", preset, tt.Texts())
		}

		// Default Send (submitAgentDraft) MUST queue rather than colliding with external CLI!
		clearSent()
		if !cs.submitAgentDraft("queued follow-up") {
			t.Fatalf("preset=%s: submitAgentDraft should queue and return true while ExternalInProgress", preset)
		}
		for _, m := range snapshotSent() {
			if m.Type == protocol.AgentMsgRun {
				t.Fatalf("preset=%s: default Send must queue, not emit AgentMsgRun immediately: %+v", preset, m)
			}
		}
		if gotQ := cs.agentSnapshot().Cockpit.Upgrade.Queue; len(gotQ) != 1 || gotQ[0] != "queued follow-up" {
			t.Fatalf("preset=%s: expected queued prompt in Upgrade.Queue, got %+v", preset, gotQ)
		}

		// Transition refresh=true -> InProgress=false settles toolsExpanded=false and auto-drains the queued prompt!
		clearSent()
		cs.handleAgentHistoryMessages(protocol.AgentMessage{
			Type:           protocol.AgentMsgHistoryMessages,
			ConversationID: "conv-ext",
			AgentID:        "agy",
			Refresh:        true,
			InProgress:     false,
			TotalMessages:  2,
			Messages: []protocol.AgentHistoryMessage{
				{Role: "user", Text: "run test suite"},
				{
					Role: "assistant",
					Text: "All tests passed.",
					Tools: []protocol.AgentHistoryToolItem{
						{Name: "bash", Summary: "go test ./...", Output: "ok pkg1", Status: "success"},
						{Name: "bash", Summary: "go vet ./...", Output: "ok", Status: "success"},
					},
				},
			},
		})

		var drainedRun protocol.AgentMessage
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			for _, m := range snapshotSent() {
				if m.Type == protocol.AgentMsgRun {
					drainedRun = m
					break
				}
			}
			if drainedRun.RunID != "" {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		if drainedRun.Prompt != "queued follow-up" {
			t.Fatalf("preset=%s: expected queued prompt to auto-drain when external InProgress->false, sent=%+v", preset, snapshotSent())
		}
		// Finish the drained run so we can test "Send Now" takeover cleanly.
		cs.handleAgentStreamEvent(drainedRun.RunID, &protocol.AgentStreamEvent{
			Kind:     protocol.AgentEventTurnDone,
			ExitCode: 0,
		})

		// 2. "Send Now" takeover: external turn ending in user message creates synthetic "hist-live" + earlier running tool;
		// clicking "Send Now" immediately settles hist-* streaming state and drops empty "hist-live"!
		as.mu.Lock()
		as.messages = nil
		as.mu.Unlock()
		cs.handleAgentHistoryMessages(protocol.AgentMessage{
			Type:           protocol.AgentMsgHistoryMessages,
			ConversationID: "conv-ext",
			AgentID:        "agy",
			Refresh:        true,
			InProgress:     true,
			TotalMessages:  3,
			Messages: []protocol.AgentHistoryMessage{
				{Role: "user", Text: "step 1"},
				{
					Role:       "assistant",
					InProgress: true,
					Text:       "working",
					Tools:      []protocol.AgentHistoryToolItem{{Name: "bash", Summary: "sleep 5", Status: "running"}},
				},
				{Role: "user", Text: "external terminal prompt"},
			},
		})
		snapBefore := cs.agentSnapshot()
		if len(snapBefore.Messages) != 4 || snapBefore.Messages[3].ID != "hist-live" {
			t.Fatalf("preset=%s: expected synthetic hist-live bubble before Send Now, got %+v", preset, snapBefore.Messages)
		}

		clearSent()
		cs.setAgentDraft("takeover immediately")
		if preset == PresetIDN4 {
			tt = ui.NewTester(a.renderN4SessionView, 1280, 820)
		} else {
			tt = ui.NewTester(a.sessionView, 1280, 820)
		}
		if err := tt.Click("Send Now"); err != nil {
			t.Fatalf("preset=%s: click Send Now failed: %v", preset, err)
		}

		var nowRun protocol.AgentMessage
		for _, m := range snapshotSent() {
			if m.Type == protocol.AgentMsgRun {
				nowRun = m
			}
		}
		if nowRun.Prompt != "takeover immediately" {
			t.Fatalf("preset=%s: expected Send Now to dispatch AgentMsgRun immediately, sent=%+v", preset, snapshotSent())
		}
		snapAfter := cs.agentSnapshot()
		if snapAfter.ExternalInProgress {
			t.Fatalf("preset=%s: expected ExternalInProgress cleared on Send Now", preset)
		}
		for _, m := range snapAfter.Messages {
			if m.ID == "hist-live" {
				t.Fatalf("preset=%s: empty hist-live zombie bubble was not removed on Send Now", preset)
			}
			if (m.ID == "hist-2") && (m.Streaming || (len(m.Tools) > 0 && m.Tools[0].Status == "running")) {
				t.Fatalf("preset=%s: prior external hist-2 message/tool remained streaming after Send Now: %+v", preset, m)
			}
		}
	}
}

func TestAgentBatchBHistoryLoadRacesEmptyRefreshGuardAndPrefixRetention(t *testing.T) {
	_, cs, snapshotSent, _ := setupBatchAAgentFixture(t, PresetIDN4)
	as := cs.ensureAgentState()
	as.mu.Lock()
	as.ready.Store(true)
	as.mu.Unlock()

	cs.selectAgentHistoryFor("agy", "agy-cli-1")
	var loadReqID string
	for _, m := range snapshotSent() {
		if m.Type == protocol.AgentMsgHistoryLoad {
			loadReqID = m.RequestID
		}
	}
	if loadReqID == "" {
		t.Fatal("expected AgentMsgHistoryLoad with RequestID")
	}
	if cs.agentSnapshot().StatusBanner == "" {
		t.Fatal("expected Resuming session StatusBanner while history_load is in flight")
	}

	// 1. Pushed refresh frame (RequestID == "") arriving BEFORE authoritative history_load response MUST be ignored!
	cs.handleAgentHistoryMessages(protocol.AgentMessage{
		Type:           protocol.AgentMsgHistoryMessages,
		ConversationID: "agy-cli-1",
		Refresh:        true,
		TotalMessages:  1,
		Messages:       []protocol.AgentHistoryMessage{{Role: "user", Text: "premature pushed refresh"}},
	})
	if len(cs.agentSnapshot().Messages) != 0 || cs.agentSnapshot().StatusBanner == "" {
		t.Fatalf("pushed refresh clobbered pending history_load: snap=%+v", cs.agentSnapshot())
	}

	// 2. Authoritative history_load response populates messages and clears StatusBanner.
	cs.handleAgentHistoryMessages(protocol.AgentMessage{
		Type:           protocol.AgentMsgHistoryMessages,
		RequestID:      loadReqID,
		ConversationID: "agy-cli-1",
		TotalMessages:  4,
		Messages: []protocol.AgentHistoryMessage{
			{Role: "user", Text: "turn 1 q"},
			{Role: "assistant", Text: "turn 1 a"},
			{Role: "user", Text: "turn 2 q"},
			{Role: "assistant", Text: "turn 2 a"},
		},
	})
	snap := cs.agentSnapshot()
	if snap.StatusBanner != "" || len(snap.Messages) != 4 {
		t.Fatalf("expected 4 loaded messages and cleared StatusBanner, got banner=%q msgs=%d", snap.StatusBanner, len(snap.Messages))
	}

	// 3. Subsequent tailed refresh (TotalMessages=6, only last 2 sent -> msgBaseOffset=4) MUST retain hist-1..hist-4 prefix!
	cs.handleAgentHistoryMessages(protocol.AgentMessage{
		Type:           protocol.AgentMsgHistoryMessages,
		ConversationID: "agy-cli-1",
		Refresh:        true,
		TotalMessages:  6,
		Messages: []protocol.AgentHistoryMessage{
			{Role: "user", Text: "turn 3 q"},
			{Role: "assistant", Text: "turn 3 a"},
		},
	})
	snap = cs.agentSnapshot()
	if len(snap.Messages) != 6 || snap.Messages[0].ID != "hist-1" || snap.Messages[5].ID != "hist-6" {
		t.Fatalf("expected prefix hist-1..hist-4 retained + hist-5..hist-6 merged (6 total), got %+v", snap.Messages)
	}

	// 4. Empty refresh slice (Seam B.3) MUST NOT wipe existing messages!
	cs.handleAgentHistoryMessages(protocol.AgentMessage{
		Type:           protocol.AgentMsgHistoryMessages,
		ConversationID: "agy-cli-1",
		Refresh:        true,
		InProgress:     false,
		Messages:       nil,
	})
	if got := len(cs.agentSnapshot().Messages); got != 6 {
		t.Fatalf("empty refresh wiped existing messages: got %d, want 6", got)
	}
}

func TestAgentBatchBElapsedTickerRunsForExternalWatchAndSkipsHiddenWindow(t *testing.T) {
	_, cs, _, _ := setupBatchAAgentFixture(t, PresetIDN4)
	as := cs.ensureAgentState()

	var visible atomic.Bool
	var ticks atomic.Int32
	as.mu.Lock()
	as.ready.Store(true)
	as.conversationID = "conv-tick"
	as.elapsedVisibleFn = func() bool { return visible.Load() }
	as.elapsedTickHook = func() { ticks.Add(1) }
	as.mu.Unlock()
	defer func() {
		as.mu.Lock()
		as.stopElapsedTickerLocked()
		as.mu.Unlock()
	}()

	// Hidden/minimized window (visible=false): ticker runs for external InProgress, but skips UI ticks!
	visible.Store(false)
	cs.handleAgentHistoryMessages(protocol.AgentMessage{
		Type:           protocol.AgentMsgHistoryMessages,
		ConversationID: "conv-tick",
		InProgress:     true,
		TotalMessages:  1,
		Messages:       []protocol.AgentHistoryMessage{{Role: "assistant", Text: "thinking", InProgress: true}},
	})
	time.Sleep(1150 * time.Millisecond)
	if got := ticks.Load(); got != 0 {
		t.Fatalf("expected 0 elapsed UI ticks while window hidden/minimized, got %d", got)
	}

	// Window becomes visible -> next 1Hz tick fires UI refresh!
	visible.Store(true)
	deadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(deadline) && ticks.Load() == 0 {
		time.Sleep(25 * time.Millisecond)
	}
	if ticks.Load() == 0 {
		t.Fatal("expected elapsed UI tick once window became visible during external InProgress watch")
	}

	// Settling external InProgress stops the ticker.
	cs.handleAgentHistoryMessages(protocol.AgentMessage{
		Type:           protocol.AgentMsgHistoryMessages,
		ConversationID: "conv-tick",
		Refresh:        true,
		InProgress:     false,
		TotalMessages:  1,
		Messages:       []protocol.AgentHistoryMessage{{Role: "assistant", Text: "done"}},
	})
	as.mu.Lock()
	stopped := as.elapsedTickerStop == nil
	as.mu.Unlock()
	if !stopped {
		t.Fatal("expected elapsedTickerStop == nil once external InProgress settled")
	}
}

func TestAgentBatchB12TAndN4DualThemeParityAndSettingsSingleFlightProbe(t *testing.T) {
	// 1. N4 Diff Stage/Unstage + ContextError + Sidebar Pin/Delete + Chat StatusBanner
	aN4, csN4, sentN4, clearN4 := setupBatchAAgentFixture(t, PresetIDN4)
	asN4 := csN4.ensureAgentState()
	asN4.mu.Lock()
	asN4.ready.Store(true)
	asN4.sidebarOpen = true
	asN4.statusBanner = "Indexing workspace symbols…"
	asN4.recentSessions = []protocol.AgentHistoryItem{{
		AgentID: "", Cwd: "/work/proj-a", ConversationID: "conv-pin-1", Title: "Fallback Agent Session", UpdatedAt: 1900,
	}}
	ckN4 := asN4.ensureCockpitLocked()
	ckN4.diffOpen = true
	ckN4.diff = &protocol.AgentGitDiff{
		TotalFiles: 1, TotalAdditions: 3,
		Files: []protocol.AgentGitFileDiff{{Path: "main.go", Status: "M", Additions: 3}},
	}
	upN4 := ckN4.ensureUpgradeLocked()
	upN4.gitStatus = &protocol.AgentGitStatus{IsGitRepo: true, StagedFiles: []string{"main.go"}}
	asN4.mu.Unlock()

	ttN4 := ui.NewTester(aN4.renderN4SessionView, 1440, 860)
	if !ttN4.HasText("Indexing workspace symbols…") {
		t.Fatal("N4 chat missing StatusBanner")
	}
	if !ttN4.HasText("Unstage") {
		t.Fatalf("N4 Diff drawer did not toggle Stage -> Unstage for staged file; texts=%v", ttN4.Texts())
	}
	clearN4()
	if err := ttN4.Click("Unstage"); err != nil {
		t.Fatalf("N4 click Unstage: %v", err)
	}
	var sawUnstage bool
	for _, m := range sentN4() {
		if m.Type == protocol.AgentMsgGitStage && m.Path == "main.go" && !m.Staged {
			sawUnstage = true
		}
	}
	if !sawUnstage {
		t.Fatalf("expected git_stage(main.go, Staged=false), sent=%+v", sentN4())
	}

	// Close diff, test N4 sidebar Pin with empty h.AgentID fallback -> SelectedAgentID ("agy")
	csN4.closeAgentDiffDrawer()
	clearN4()
	ttN4 = ui.NewTester(aN4.renderN4SessionView, 1440, 860)
	if info, ok := ttN4.AccessByRole(ui.RoleButton, "Pin session"); !ok {
		t.Fatal("N4 sidebar missing Pin session button")
	} else {
		ttN4.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
	}
	var sawPin bool
	for _, m := range sentN4() {
		if m.Type == protocol.AgentMsgSessionMetaUpdate && m.AgentID == "agy" && m.ConversationID == "conv-pin-1" && m.Pinned != nil && *m.Pinned {
			sawPin = true
		}
	}
	if !sawPin {
		t.Fatalf("expected N4 sidebar Pin to fallback empty AgentID to 'agy', sent=%+v", sentN4())
	}

	// N4 ContextError banner
	asN4.mu.Lock()
	upN4.contextOpen = true
	upN4.contextErr = "Failed to inspect MCP config"
	asN4.mu.Unlock()
	ttN4 = ui.NewTester(aN4.renderN4SessionView, 1440, 860)
	if !ttN4.HasText("Failed to inspect MCP config") {
		t.Fatal("N4 Context drawer missing ContextError banner")
	}

	// 2. 12T Diff Preview/Undo + History Pin/Delete + Artifact modal states + EscalateHint Cwd & Reason + StatusBanner
	a12, cs12, sent12, clear12 := setupBatchAAgentFixture(t, "12t")
	cs12.targetID = "dev-host-1"
	as12 := cs12.ensureAgentState()
	as12.mu.Lock()
	as12.ready.Store(true)
	as12.statusBanner = "Connected to Antigravity"
	as12.messages = []*agentChatMessage{{
		id:           "a-1",
		role:         "assistant",
		text:         "Ready for inspection.",
		checkpointID: "cp-12t-1",
		escalateHint: &uibridge.AgentEscalateHintState{
			Target: "files",
			Cwd:    "/work/proj-b",
			Reason: "Inspect generated bundle inproj-b",
		},
	}}
	ck12 := as12.ensureCockpitLocked()
	ck12.diffOpen = true
	ck12.diff = &protocol.AgentGitDiff{
		TotalFiles: 1, TotalAdditions: 2,
		Files: []protocol.AgentGitFileDiff{{Path: "app.go", Status: "M", Additions: 2}},
	}
	as12.mu.Unlock()

	tt12 := ui.NewTester(a12.sessionView, 1440, 860)
	if !tt12.HasText("Connected to Antigravity") || !tt12.HasText("Undo Turn") || !tt12.HasText("Preview") || !tt12.HasText("Inspect generated bundle inproj-b") {
		t.Fatalf("12T missing StatusBanner / Diff Undo Turn / Diff Preview / EscalateHint Reason; texts=%v", tt12.Texts())
	}
	if got := cs12.resolveAgentEscalationCwd("files", ""); got != "/work/proj-b" {
		t.Fatalf("expected escalate hint Cwd '/work/proj-b', got %q", got)
	}
	if got := cs12.resolveAgentEscalationCwd("files", "subdir"); got != "/work/proj-a/subdir" {
		t.Fatalf("expected relative escalate hint Cwd '/work/proj-a/subdir', got %q", got)
	}
	if got := cs12.resolveAgentEscalationCwd("files", "/etc"); got != "/work/proj-a" {
		t.Fatalf("expected unauthorized escalate hint Cwd '/etc' to clamp back to '/work/proj-a', got %q", got)
	}

	// 12T Artifact non-image / error / loading fallback
	cs12.closeAgentDiffDrawer()
	as12.mu.Lock()
	ck12.artifactsByID["art-bin"] = &agentArtifactDownload{
		state: uibridge.AgentArtifactState{ID: "art-bin", Name: "archive.tar.gz", IsImage: false},
	}
	ck12.previewArtifactID = "art-bin"
	as12.mu.Unlock()
	tt12 = ui.NewTester(a12.sessionView, 1440, 860)
	if !tt12.HasText("Preview unavailable for this artifact type. Use Save to download locally.") {
		t.Fatal("12T Artifact modal missing non-image fallback message")
	}
	cs12.closeArtifactPreview()

	// 12T History Pin/Delete
	as12.mu.Lock()
	as12.historyOpen = true
	as12.mu.Unlock()
	clear12()
	tt12 = ui.NewTester(a12.sessionView, 1440, 860)
	if info, ok := tt12.AccessByRole(ui.RoleButton, "Pin session"); !ok {
		t.Fatal("12T History drawer missing Pin session button")
	} else {
		tt12.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
	}
	var saw12TPin bool
	for _, m := range sent12() {
		if m.Type == protocol.AgentMsgSessionMetaUpdate && m.Pinned != nil && *m.Pinned {
			saw12TPin = true
		}
	}
	if !saw12TPin {
		t.Fatalf("expected 12T History Pin to emit session_meta_update, sent=%+v", sent12())
	}

	// 3. Settings -> AI Agent single-flight CLI probe deduplication & MCP Busy while loading
	aSet := newSettingsTestApp(appearanceLight)
	agSt := aSet.ensureAgentCLISettingsState()
	var probeCalls atomic.Int32
	agSt.detectFn = func(_ context.Context, _ agentcli.Policy, _ bool) []agentcli.DetectedAgent {
		probeCalls.Add(1)
		time.Sleep(40 * time.Millisecond)
		return []agentcli.DetectedAgent{{ID: "agy", Name: "Antigravity", Available: true, Enabled: true}}
	}
	mcpSt := aSet.ensureMCPSettingsState()
	mcpSt.mu.Lock()
	mcpSt.loaded = true
	mcpSt.loading = true
	mcpSt.mu.Unlock()
	if !aSet.buildBridgeMCPSettingsStateWithAutoLoad(false).Busy {
		t.Fatal("expected MCPSettingsState.Busy=true while st.loading=true")
	}

	aSet.detectAgentCLIsAsync(false)
	clis := aSet.detectedMCPClientMap()
	if probeCalls.Load() != 1 {
		t.Fatalf("expected single-flight CLI detection (1 call), got %d", probeCalls.Load())
	}
	if len(clis) == 0 {
		t.Fatalf("expected detectedMCPClientMap to receive single-flight detected CLIs, got %+v", clis)
	}
}

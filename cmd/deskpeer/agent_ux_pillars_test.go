package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/protocol"
)

func findFirstTextIndex(texts []string, sub string) int {
	for i, s := range texts {
		if strings.Contains(s, sub) {
			return i
		}
	}
	return -1
}

func TestAgentPillar1ChronologicalTimelineStreamingHistoryAndIndependentTogglesN4And12T(t *testing.T) {
	for _, tc := range []struct {
		name   string
		preset string
	}{
		{name: "N4", preset: PresetIDN4},
		{name: "12T", preset: PresetID12T},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, cs, _ := setupAgentUXFixture(t, tc.preset)

			// 1. Live interleaved streaming: Thinking 1 -> Prose 1 -> ToolGroup(t1 ok, t2 fail) -> Prose 2 -> Tool(t3 ok) -> Prose 3 -> TurnDone.
			cs.setAgentDraft("Audit and patch project")
			cs.sendAgentPrompt()

			cs.agent.mu.Lock()
			runID := cs.agent.activeRunID
			cs.agent.mu.Unlock()
			if runID == "" {
				t.Fatal("expected activeRunID after sendAgentPrompt")
			}

			emit := func(ev protocol.AgentStreamEvent) {
				raw, err := protocol.MarshalAgentMessage(protocol.AgentMessage{
					Type:  protocol.AgentMsgEvent,
					RunID: runID,
					Event: &ev,
				})
				if err != nil {
					t.Fatalf("marshal event: %v", err)
				}
				cs.handleAgentMessage(raw)
			}

			okTrue := true
			okFalse := false
			emit(protocol.AgentStreamEvent{Kind: protocol.AgentEventThinkingDelta, Text: "Inspecting workspace layout."})
			emit(protocol.AgentStreamEvent{Kind: protocol.AgentEventThinkingDelta, Text: " Checking test suite."})
			emit(protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta, Text: "ALPHA_PROSE_BEFORE_TOOLS"})
			emit(protocol.AgentStreamEvent{Kind: protocol.AgentEventToolStart, ToolID: "t-1", ToolName: "commandExecution", ToolSummary: "git status --short"})
			emit(protocol.AgentStreamEvent{Kind: protocol.AgentEventToolUpdate, ToolID: "t-1", ToolOutput: "M cmd/deskpeer/main.go\n"})
			emit(protocol.AgentStreamEvent{Kind: protocol.AgentEventToolEnd, ToolID: "t-1", ToolName: "commandExecution", ToolOutput: "M cmd/deskpeer/main.go\n", ToolSuccess: &okTrue})
			emit(protocol.AgentStreamEvent{Kind: protocol.AgentEventToolStart, ToolID: "t-2", ToolName: "commandExecution", ToolSummary: "go test ./broken"})
			emit(protocol.AgentStreamEvent{Kind: protocol.AgentEventToolEnd, ToolID: "t-2", ToolName: "commandExecution", ToolOutput: "FAIL ./broken", ToolSuccess: &okFalse})
			emit(protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta, Text: "BETA_PROSE_BETWEEN_GROUPS"})
			emit(protocol.AgentStreamEvent{Kind: protocol.AgentEventToolStart, ToolID: "t-3", ToolName: "fileChange", ToolSummary: "cmd/deskpeer/fix.go"})
			emit(protocol.AgentStreamEvent{Kind: protocol.AgentEventToolEnd, ToolID: "t-3", ToolName: "fileChange", ToolSuccess: &okTrue})
			emit(protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta, Text: "GAMMA_PROSE_AFTER_SINGLE_TOOL"})
			emit(protocol.AgentStreamEvent{Kind: protocol.AgentEventTurnDone, ConversationID: "conv-pillar1", DurationMs: 1800})

			// Verify tool updates never duplicated tool blocks.
			snap := cs.agentSnapshot()
			if len(snap.Messages) != 2 {
				t.Fatalf("expected 2 messages, got %d", len(snap.Messages))
			}
			asst := snap.Messages[1]
			timeline := uibridge.BuildAgentMessageTimeline(asst)
			wantKinds := []string{"thinking", "text", "tool_group", "text", "tool_group", "text"}
			if len(timeline) != len(wantKinds) {
				t.Fatalf("timeline len = %d, want %d: %+v", len(timeline), len(wantKinds), timeline)
			}
			for i, want := range wantKinds {
				if timeline[i].Kind != want {
					t.Fatalf("timeline[%d].Kind = %q, want %q", i, timeline[i].Kind, want)
				}
			}

			tt := ui.NewTester(a.sessionView, 1280, 900)
			tt.Frame()
			texts := tt.Texts()

			idxThink := findFirstTextIndex(texts, "Thinking")
			idxAlpha := findFirstTextIndex(texts, "ALPHA_PROSE_BEFORE_TOOLS")
			idxGrp1 := findFirstTextIndex(texts, "Ran 2 commands")
			idxFailedTool := findFirstTextIndex(texts, "go test ./broken")
			idxBeta := findFirstTextIndex(texts, "BETA_PROSE_BETWEEN_GROUPS")
			idxSingleTool := findFirstTextIndex(texts, "fix.go")
			idxGamma := findFirstTextIndex(texts, "GAMMA_PROSE_AFTER_SINGLE_TOOL")

			if idxThink < 0 || idxAlpha < 0 || idxGrp1 < 0 || idxFailedTool < 0 || idxBeta < 0 || idxSingleTool < 0 || idxGamma < 0 {
				t.Fatalf("%s: missing chronological elements in rendered tree: think=%d alpha=%d grp1=%d errTool=%d beta=%d single=%d gamma=%d texts=%v",
					tc.name, idxThink, idxAlpha, idxGrp1, idxFailedTool, idxBeta, idxSingleTool, idxGamma, texts)
			}
			if !(idxThink < idxAlpha && idxAlpha < idxGrp1 && idxGrp1 < idxFailedTool && idxFailedTool < idxBeta && idxBeta < idxSingleTool && idxSingleTool < idxGamma) {
				t.Fatalf("%s: non-chronological render order: think=%d alpha=%d grp1=%d errTool=%d beta=%d single=%d gamma=%d",
					tc.name, idxThink, idxAlpha, idxGrp1, idxFailedTool, idxBeta, idxSingleTool, idxGamma)
			}
			// Settled 2-tool group collapses succeeded t-1 ("git status --short") while auto-showing failed t-2 ("go test ./broken").
			if findFirstTextIndex(texts, "git status --short") >= 0 {
				t.Fatalf("%s: succeeded tool t-1 in settled >=2 group should be collapsed until toggled", tc.name)
			}

			// Toggling group 1 expands t-1 without expanding thinking block 1.
			cs.toggleAgentTimelineGroup(asst.ID, timeline[2].GroupKey)
			tt.Frame()
			if !tt.HasText("git status --short") {
				t.Fatalf("%s: toggling tool_group should expand succeeded tool t-1", tc.name)
			}
			if tt.HasText("Inspecting workspace layout.") {
				t.Fatalf("%s: toggling tool_group must not expand thinking block", tc.name)
			}

			// 2. Restore AgentMsgHistoryMessages with explicit 1:1 hm.Blocks AND legacy empty Blocks fallback.
			cs.selectAgentHistoryFor("agy", "agy-client-1")
			cs.agent.mu.Lock()
			histReqID := cs.agent.historyLoadReqID
			cs.agent.mu.Unlock()

			cs.handleAgentHistoryMessages(protocol.AgentMessage{
				Type:           protocol.AgentMsgHistoryMessages,
				RequestID:      histReqID,
				AgentID:        "agy",
				ConversationID: "agy-client-1",
				Messages: []protocol.AgentHistoryMessage{
					{Role: "user", Text: "Restore interleaved turn"},
					{
						Role:     "assistant",
						Thinking: "Restored thinking",
						Text:     "HIST_PROSE_1\n\nHIST_PROSE_2",
						Tools: []protocol.AgentHistoryToolItem{
							{ID: "call-custom-1", Name: "commandExecution", Summary: "cargo check", Status: "success"},
							{ID: "", Name: "commandExecution", Summary: "cargo test", Status: "success"},
						},
						Blocks: []protocol.AgentHistoryBlock{
							{Kind: "thinking", Text: "Restored thinking"},
							{Kind: "text", Text: "HIST_PROSE_1"},
							{Kind: "tool", ToolID: "call-custom-1"},
							{Kind: "tool", ToolID: "ht-2"},
							{Kind: "text", Text: "HIST_PROSE_2"},
						},
					},
					{
						Role:     "assistant",
						Thinking: "Legacy fallback thinking",
						Text:     "LEGACY_FALLBACK_TEXT",
						Tools: []protocol.AgentHistoryToolItem{
							{Name: "fileChange", Summary: "legacy.go", Status: "success"},
						},
					},
				},
			})

			restoredSnap := cs.agentSnapshot()
			if len(restoredSnap.Messages) != 3 {
				t.Fatalf("expected 3 restored history messages, got %d", len(restoredSnap.Messages))
			}
			m1 := restoredSnap.Messages[1]
			if len(m1.Tools) != 2 || m1.Tools[0].ID != "call-custom-1" || m1.Tools[1].ID != "ht-2" {
				t.Fatalf("expected preserved ID 'call-custom-1' and fallback 'ht-2', got %+v", m1.Tools)
			}
			tl1 := uibridge.BuildAgentMessageTimeline(m1)
			if len(tl1) != 4 || tl1[0].Kind != "thinking" || tl1[1].Kind != "text" || tl1[2].Kind != "tool_group" || tl1[3].Kind != "text" {
				t.Fatalf("expected restored 1:1 timeline [thinking, text, tool_group, text], got %+v", tl1)
			}
			tlLegacy := uibridge.BuildAgentMessageTimeline(restoredSnap.Messages[2])
			if len(tlLegacy) != 3 || tlLegacy[0].Kind != "thinking" || tlLegacy[1].Kind != "tool_group" || tlLegacy[2].Kind != "text" {
				t.Fatalf("expected legacy empty-Blocks fallback [thinking, tool_group, text], got %+v", tlLegacy)
			}
		})
	}
}

func TestAgentPillar2AutoReconnectStateCarryOverPtyReopenAndLastSessionResume(t *testing.T) {
	a, cs, _ := setupAgentUXFixture(t, PresetIDN4)
	prefsPath := filepath.Join(t.TempDir(), "ui-prefs.json")
	t.Setenv("DESKPEER_UI_PREFS_PATH", prefsPath)
	a.localPrefs = loadLocalPrefs()
	cs.targetID = "host-dev-reconnect"
	cs.forceRelay = false
	cs.onAgentPeerConnected()

	var recordedDelays []time.Duration
	var recordedParams []sessionStartParams
	prevDelayHook := agentReconnectDelayHook
	prevStartHook := agentReconnectStartTabHook
	t.Cleanup(func() {
		agentReconnectDelayHook = prevDelayHook
		agentReconnectStartTabHook = prevStartHook
	})
	agentReconnectDelayHook = func(attempt int) time.Duration {
		switch attempt {
		case 1:
			recordedDelays = append(recordedDelays, 1*time.Second)
		case 2:
			recordedDelays = append(recordedDelays, 2*time.Second)
		default:
			recordedDelays = append(recordedDelays, 4*time.Second)
		}
		return 0
	}
	var replacement *controllerSession
	var replacementSent []protocol.AgentMessage
	agentReconnectStartTabHook = func(appRef *app, params sessionStartParams) {
		recordedParams = append(recordedParams, params)
		replacementSent = nil
		next := &controllerSession{
			id:         "sess-reconnected-" + fmt.Sprintf("%d", params.agentReconnectAttempt),
			app:        appRef,
			targetID:   params.targetID,
			targetName: "WorkMac",
			forceRelay: params.forceRelayState,
			agent:      newSessionAgentStateForKind(params.sessionKind),
		}
		next.agent.sendFn = func(msg protocol.AgentMessage) error {
			replacementSent = append(replacementSent, msg)
			return nil
		}
		next.applyAgentReconnectFromParams(params)
		appRef.sessions = []*controllerSession{next}
		appRef.session = next
		replacement = next
	}

	// Populate rich foreground + background + model/effort + crew + PTY state before drop.
	cs.selectAgentModel("gemini-4-neon")
	cs.selectAgentEffort("high")
	cs.setAgentDraft("Run full integration suite")
	cs.sendAgentPrompt()

	cs.agent.mu.Lock()
	activeRunID := cs.agent.activeRunID
	cs.agent.conversationID = "conv-live-1"
	ck := cs.agent.ensureCockpitLocked()
	ck.activeTaskID = activeRunID
	ck.taskSeqs[activeRunID] = 17
	cr := cs.agent.ensureCrewLocked()
	cr.supportsCrew = true
	cr.modeEnabled = true
	cr.activeCrewID = "crew-42"
	cr.crews = []protocol.AgentCrewRunSummary{{CrewID: "crew-42", Status: "running"}}
	cs.agent.rememberRunMetadataLocked("bg-run-9", "bg-run-9", "agy", "Antigravity CLI", "/work/proj-b", "conv-bg-9", "Background job", nil, time.Now())
	cs.agent.draft = "Unsent follow-up draft"
	cs.agent.ptyScreen.Write([]byte("PARKED_PTY_BUFFER_LINE"))
	cs.agent.viewMode = 1
	cs.agent.mu.Unlock()

	// Unexpected channel close + PeerConnectionStateFailed must NOT poison activeRunID into discardedRuns and must auto-reconnect (Attempt 1: P2P!).
	cs.handleAgentChannelClosed()
	cs.agent.mu.Lock()
	_, wasDiscarded := cs.agent.discardedRuns[activeRunID]
	bannerOnDrop := cs.agent.statusBanner
	cs.agent.mu.Unlock()
	if wasDiscarded {
		t.Fatal("handleAgentChannelClosed poisoned activeRunID into discardedRuns")
	}
	if !strings.Contains(bannerOnDrop, "Reconnecting to remote host") {
		t.Fatalf("expected non-destructive reconnect banner on drop, got %q", bannerOnDrop)
	}
	if !cs.tryScheduleAgentAutoReconnect("peer state failed") {
		t.Fatal("expected attempt 1 auto-reconnect on PeerConnectionStateFailed")
	}
	if len(recordedParams) != 1 || recordedParams[0].forceRelayState != false || recordedParams[0].agentReconnectAttempt != 1 {
		t.Fatalf("attempt 1 should retry P2P (forceRelayState=false), got %+v", recordedParams)
	}
	if replacement == nil {
		t.Fatal("expected replacement controllerSession on attempt 1")
	}

	// Simulate Attempt 1 & Attempt 2 failing before catalog -> Attempt 2 & 3 switch to forceTURN=true, then cap at 3 attempts.
	if !replacement.tryScheduleAgentAutoReconnect("peer state failed") {
		t.Fatal("expected attempt 2 auto-reconnect")
	}
	if len(recordedParams) != 2 || !recordedParams[1].forceRelayState || recordedParams[1].agentReconnectAttempt != 2 {
		t.Fatalf("attempt 2 should force TURN, got %+v", recordedParams[1])
	}
	if !replacement.tryScheduleAgentAutoReconnect("peer state closed") {
		t.Fatal("expected attempt 3 auto-reconnect")
	}
	if len(recordedParams) != 3 || !recordedParams[2].forceRelayState || recordedParams[2].agentReconnectAttempt != 3 {
		t.Fatalf("attempt 3 should force TURN, got %+v", recordedParams[2])
	}
	if replacement.tryScheduleAgentAutoReconnect("fourth failure") {
		t.Fatal("auto-reconnect must stop after 3 attempts")
	}
	if len(recordedDelays) != 3 || recordedDelays[0] != 1*time.Second || recordedDelays[1] != 2*time.Second || recordedDelays[2] != 4*time.Second {
		t.Fatalf("unexpected backoff sequence: %+v", recordedDelays)
	}

	// Verify full carried-over state on replacement session!
	repSnap := replacement.agentSnapshot()
	if repSnap.Draft != "Unsent follow-up draft" ||
		repSnap.ConversationID != "conv-live-1" ||
		repSnap.ViewMode != 1 ||
		repSnap.SelectedModel != "gemini-4-neon" ||
		repSnap.SelectedEffort != "high" ||
		!repSnap.CrewModeEnabled ||
		repSnap.ActiveCrew == nil ||
		repSnap.ActiveCrew.CrewID != "crew-42" ||
		!strings.Contains(strings.Join(repSnap.PtyLines, "\n"), "PARKED_PTY_BUFFER_LINE") ||
		!strings.Contains(repSnap.StatusBanner, "Reconnecting to remote host") {
		t.Fatalf("incomplete state carry-over across reconnect: draft=%q conv=%q view=%d model=%q effort=%q crewMode=%v activeCrew=%+v pty=%v banner=%q",
			repSnap.Draft, repSnap.ConversationID, repSnap.ViewMode, repSnap.SelectedModel, repSnap.SelectedEffort, repSnap.CrewModeEnabled, repSnap.ActiveCrew, repSnap.PtyLines, repSnap.StatusBanner)
	}

	// Reconnected catalog arrives while task is still running AND viewMode==1 (Raw PTY):
	// must send AgentMsgPtyOpen (without clearing ptyScreen!), send AgentMsgTaskSubscribe(SinceSeq: 17),
	// and mark bg-run-9 (absent from ActiveTasks) as unread_done!
	catRunning := &protocol.AgentCatalog{
		DefaultAgentID: "agy",
		DefaultCwd:     "/work/proj-a",
		AllowedRoots:   []string{"/work/proj-a", "/work/proj-b"},
		SupportsTasks:  true,
		Agents: []protocol.AgentDescriptor{
			{ID: "agy", Name: "Antigravity CLI", Kind: "agy", Available: true, SupportsStream: true, SupportsPty: true},
		},
		ActiveTasks: []protocol.AgentTaskSummary{
			{TaskID: activeRunID, RunID: activeRunID, AgentID: "agy", Cwd: "/work/proj-a", ConversationID: "conv-live-1", Status: protocol.AgentTaskStatusRunning, LastSeq: 22},
		},
	}
	replacement.handleAgentCatalog(catRunning)

	var sawPtyOpen, sawTaskSub bool
	for _, m := range replacementSent {
		if m.Type == protocol.AgentMsgPtyOpen && m.AgentID == "agy" && m.Cwd == "/work/proj-a" && m.ConversationID == "conv-live-1" {
			sawPtyOpen = true
		}
		if m.Type == protocol.AgentMsgTaskSubscribe && m.TaskID == activeRunID && m.SinceSeq == 17 {
			sawTaskSub = true
		}
	}
	if !sawPtyOpen || !sawTaskSub {
		t.Fatalf("expected AgentMsgPtyOpen + AgentMsgTaskSubscribe(SinceSeq=17) on reconnect, sent=%+v", replacementSent)
	}
	afterCatSnap := replacement.agentSnapshot()
	if !strings.Contains(strings.Join(afterCatSnap.PtyLines, "\n"), "PARKED_PTY_BUFFER_LINE") {
		t.Fatalf("reconnecting Raw PTY cleared ptyScreen buffer: %v", afterCatSnap.PtyLines)
	}
	if afterCatSnap.ConversationStatuses["conv-bg-9"] != "unread_done" {
		t.Fatalf("expected offline-completed background conversation conv-bg-9 marked unread_done, got %+v", afterCatSnap.ConversationStatuses)
	}

	// Verify offline task completion triggers AgentMsgHistoryLoad on reconnect!
	if !replacement.tryScheduleAgentAutoReconnect("second drop after active task finishes offline") {
		t.Fatal("expected fresh auto-reconnect attempt 1 after reconnectAttempt reset on catalog load")
	}
	replacement.handleAgentCatalog(&protocol.AgentCatalog{
		DefaultAgentID: "agy",
		DefaultCwd:     "/work/proj-a",
		AllowedRoots:   []string{"/work/proj-a", "/work/proj-b"},
		SupportsTasks:  true,
		Agents: []protocol.AgentDescriptor{
			{ID: "agy", Name: "Antigravity CLI", Kind: "agy", Available: true, SupportsStream: true, SupportsPty: true},
		},
		ActiveTasks: nil, // activeRunID finished while offline!
	})
	sawOfflineHistLoad := false
	for _, m := range replacementSent {
		if m.Type == protocol.AgentMsgHistoryLoad && m.ConversationID == "conv-live-1" {
			sawOfflineHistLoad = true
		}
	}
	if !sawOfflineHistLoad {
		t.Fatalf("expected AgentMsgHistoryLoad when active task finished offline during reconnect, sent=%+v", replacementSent)
	}

	// User-initiated close suppresses auto-reconnect.
	replacement.markUserClosing()
	if replacement.tryScheduleAgentAutoReconnect("user closed tab") {
		t.Fatal("user-closed tab must never schedule auto-reconnect")
	}

	// Fresh connection to same targetID:
	// 1) Persist last session (/work/proj-b, codex, conv-saved-b).
	replacement.selectAgent("codex")
	replacement.agent.mu.Lock()
	replacement.agent.agents = append(replacement.agent.agents, protocol.AgentDescriptor{
		ID: "codex", Name: "Codex CLI", Kind: "codex", Available: true, SupportsStream: true, SupportsPty: true,
	})
	replacement.agent.selectedAgentID = "codex"
	replacement.agent.currentCwd = "/work/proj-b"
	replacement.agent.conversationID = "conv-saved-b"
	replacement.agent.mu.Unlock()
	replacement.persistAgentLastSession()
	a.flushPendingSidebarWidth()

	// Fresh session A (on host-dev-active): host has an active non-worker task -> prefers live active task and loads history + stream!
	freshActive := &controllerSession{
		id:       "sess-fresh-active",
		app:      a,
		targetID: "host-dev-active",
		agent:    newSessionAgentStateForKind(protocol.SessionKindAgent),
	}
	var freshActiveSent []protocol.AgentMessage
	freshActive.agent.sendFn = func(msg protocol.AgentMessage) error {
		freshActiveSent = append(freshActiveSent, msg)
		return nil
	}
	freshActive.handleAgentCatalog(&protocol.AgentCatalog{
		DefaultAgentID: "agy",
		DefaultCwd:     "/work/proj-a",
		AllowedRoots:   []string{"/work/proj-a", "/work/proj-b"},
		SupportsTasks:  true,
		Agents: []protocol.AgentDescriptor{
			{ID: "agy", Name: "Antigravity CLI", Kind: "agy", Available: true, SupportsStream: true},
			{ID: "codex", Name: "Codex CLI", Kind: "codex", Available: true, SupportsStream: true},
		},
		ActiveTasks: []protocol.AgentTaskSummary{
			{TaskID: "worker-ignore", AgentID: "agy", Cwd: "/work/proj-a", ConversationID: "conv-worker", Status: "running", CrewRole: "worker", UpdatedAt: 9999},
			{TaskID: "live-task-1", RunID: "live-task-1", AgentID: "agy", Cwd: "/work/proj-a", ConversationID: "conv-live-active", Status: "running", UpdatedAt: 5000},
		},
	})
	if gotSnap := freshActive.agentSnapshot(); gotSnap.ConversationID != "conv-live-active" || gotSnap.CurrentCwd != "/work/proj-a" {
		t.Fatalf("fresh connect should auto-attach active non-worker task, got conv=%q cwd=%q", gotSnap.ConversationID, gotSnap.CurrentCwd)
	}

	// Fresh session B: no active tasks -> restores persisted last workspace/agent/conversation from localPrefs!
	reloadedApp := newSettingsTestApp(appearanceLight)
	reloadedApp.localPrefs = loadLocalPrefsFromPath(prefsPath)
	freshSaved := &controllerSession{
		id:       "sess-fresh-saved",
		app:      reloadedApp,
		targetID: "host-dev-reconnect",
		agent:    newSessionAgentStateForKind(protocol.SessionKindAgent),
	}
	var freshSavedSent []protocol.AgentMessage
	freshSaved.agent.sendFn = func(msg protocol.AgentMessage) error {
		freshSavedSent = append(freshSavedSent, msg)
		return nil
	}
	freshSaved.handleAgentCatalog(&protocol.AgentCatalog{
		DefaultAgentID: "agy",
		DefaultCwd:     "/work/proj-a",
		AllowedRoots:   []string{"/work/proj-a", "/work/proj-b"},
		Agents: []protocol.AgentDescriptor{
			{ID: "agy", Name: "Antigravity CLI", Kind: "agy", Available: true, SupportsStream: true},
			{ID: "codex", Name: "Codex CLI", Kind: "codex", Available: true, SupportsStream: true},
		},
		RecentSessions: []protocol.AgentHistoryItem{
			{AgentID: "codex", Cwd: "/work/proj-b", ConversationID: "conv-saved-b", Title: "Saved Codex Session", UpdatedAt: 4000},
		},
	})
	savedSnap := freshSaved.agentSnapshot()
	if savedSnap.SelectedAgentID != "codex" || savedSnap.CurrentCwd != "/work/proj-b" || savedSnap.ConversationID != "conv-saved-b" {
		t.Fatalf("expected persisted last session restored (codex, /work/proj-b, conv-saved-b), got agent=%q cwd=%q conv=%q",
			savedSnap.SelectedAgentID, savedSnap.CurrentCwd, savedSnap.ConversationID)
	}
	sawHistLoad := false
	for _, m := range freshSavedSent {
		if m.Type == protocol.AgentMsgHistoryLoad && m.ConversationID == "conv-saved-b" && m.AgentID == "codex" {
			sawHistLoad = true
		}
	}
	if !sawHistLoad {
		t.Fatalf("expected AgentMsgHistoryLoad for restored last session conv-saved-b, sent=%+v", freshSavedSent)
	}
}

func TestAgentPillar3BackgroundLiveBadgesUnreadDoneAndCrossConversationNeedsYouBannerN4And12T(t *testing.T) {
	for _, tc := range []struct {
		name   string
		preset string
	}{
		{name: "N4", preset: PresetIDN4},
		{name: "12T", preset: PresetID12T},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, cs, _ := setupAgentUXFixture(t, tc.preset)

			// Foreground is agy-client-1; background agy-cli-1 awaits approval; background agy-cli-b finishes off-screen.
			cs.selectAgentHistoryFor("agy", "agy-client-1")
			cs.agent.mu.Lock()
			for i := range cs.agent.recentSessions {
				if cs.agent.recentSessions[i].ConversationID == "agy-cli-1" {
					cs.agent.recentSessions[i].Title = "<USER_REQUEST>Deploy prod cluster</USER_REQUEST>"
				}
			}
			cs.agent.mu.Unlock()

			// Task update: agy-cli-1 enters awaiting_approval; agy-cli-b transitions running -> completed off-screen.
			cs.handleTaskUpdate(protocol.AgentMessage{
				Type: protocol.AgentMsgTaskUpdate,
				Task: &protocol.AgentTaskSummary{
					TaskID:         "task-approval-1",
					AgentID:        "agy",
					Cwd:            "/work/proj-a",
					ConversationID: "agy-cli-1",
					Title:          "Agent task",
					Status:         protocol.AgentTaskStatusAwaitingApproval,
				},
			})
			cs.handleTaskUpdate(protocol.AgentMessage{
				Type: protocol.AgentMsgTaskUpdate,
				Task: &protocol.AgentTaskSummary{
					TaskID:         "task-done-b",
					AgentID:        "agy",
					Cwd:            "/work/proj-b",
					ConversationID: "agy-cli-b",
					Title:          "Agy Beta Session",
					Status:         protocol.AgentTaskStatusRunning,
				},
			})
			cs.handleTaskUpdate(protocol.AgentMessage{
				Type: protocol.AgentMsgTaskUpdate,
				Task: &protocol.AgentTaskSummary{
					TaskID:         "task-done-b",
					AgentID:        "agy",
					Cwd:            "/work/proj-b",
					ConversationID: "agy-cli-b",
					Title:          "Agy Beta Session",
					Status:         protocol.AgentTaskStatusDone,
				},
			})

			snap := cs.agentSnapshot()
			if snap.ConversationStatuses["agy-cli-1"] != "awaiting_approval" {
				t.Fatalf("%s: expected agy-cli-1 status awaiting_approval, got %+v", tc.name, snap.ConversationStatuses)
			}
			if snap.ConversationStatuses["agy-cli-b"] != "unread_done" {
				t.Fatalf("%s: expected agy-cli-b status unread_done after off-screen completion, got %+v", tc.name, snap.ConversationStatuses)
			}

			tt := ui.NewTester(a.sessionView, 1360, 860)
			tt.Frame()
			if !tt.HasText("Background chat 'Deploy prod cluster' is waiting for your confirmation") {
				t.Fatalf("%s: missing cross-conversation Needs-You banner with sanitized title, texts=%v", tc.name, tt.Texts())
			}
			if !tt.HasText("Needs Approval") {
				t.Fatalf("%s: missing sidebar Needs Approval pill, texts=%v", tc.name, tt.Texts())
			}

			// Clicking [Switch] in the top banner switches directly to agy-cli-1 and hides the background banner.
			if err := tt.Click("Switch"); err != nil {
				t.Fatalf("%s: click Switch button: %v", tc.name, err)
			}
			tt.Frame()
			if got := cs.agentSnapshot().ConversationID; got != "agy-cli-1" {
				t.Fatalf("%s: expected Switch to open agy-cli-1, got %q", tc.name, got)
			}
			if tt.HasText("Background chat 'Deploy prod cluster' is waiting for your confirmation") {
				t.Fatalf("%s: Needs-You banner must disappear once that conversation is open", tc.name)
			}

			// Opening agy-cli-b clears its unread_done badge.
			cs.selectAgentHistoryFor("agy", "agy-cli-b")
			if st := cs.agentSnapshot().ConversationStatuses["agy-cli-b"]; st == "unread_done" {
				t.Fatalf("%s: opening agy-cli-b failed to clear unread_done status", tc.name)
			}
		})
	}
}

func TestAgentPillar4StickyScrollToolOutputCapStageFeedbackAndIMESafeComposerN4And12T(t *testing.T) {
	for _, tc := range []struct {
		name   string
		preset string
	}{
		{name: "N4", preset: PresetIDN4},
		{name: "12T", preset: PresetID12T},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, cs, sent := setupAgentUXFixture(t, tc.preset)
			tt := ui.NewTester(a.sessionView, 1360, 880)
			tt.Frame()

			// 1. Composer footer hint is visible.
			if !tt.HasText("Enter to send · Shift+Enter for new line") {
				t.Fatalf("%s: missing composer footer shortcut hint, texts=%v", tc.name, tt.Texts())
			}

			// 2. IME composition guard: Enter / Up / Down / Tab / Escape must NOT submit or trigger slash completion while composing!
			if err := tt.Click("Prompt"); err != nil {
				t.Fatalf("%s: click Prompt: %v", tc.name, err)
			}
			for _, ch := range []string{"/", "p", "l", "a", "n"} {
				tt.Type(ch)
				tt.Frame()
			}
			sentBeforeIME := len(*sent)
			cs.observeAgentComposerInput(ui.InputEvent{Kind: ui.InputCompose, Text: "ni"})
			tt.Frame()
			if !cs.agentSnapshot().IMEComposing {
				t.Fatalf("%s: expected IMEComposing=true after InputCompose", tc.name)
			}
			tt.Key(0, ui.KeyDown)
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if !cs.agentSnapshot().Cockpit.SlashMenuOpen || cs.agentSnapshot().Cockpit.ActiveMenuIndex != 0 {
				t.Fatalf("%s: KeyDown/KeyEscape during IME composition must not move or dismiss slash menu: open=%v idx=%d",
					tc.name, cs.agentSnapshot().Cockpit.SlashMenuOpen, cs.agentSnapshot().Cockpit.ActiveMenuIndex)
			}
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			for _, m := range (*sent)[sentBeforeIME:] {
				if m.Type == protocol.AgentMsgRun {
					t.Fatalf("%s: KeyEnter during IME composition accidentally submitted draft!", tc.name)
				}
			}
			if !strings.HasPrefix(cs.agentSnapshot().Draft, "/plan") {
				t.Fatalf("%s: draft should not be cleared during IME Enter, got %q", tc.name, cs.agentSnapshot().Draft)
			}
			// End IME composition -> Enter now submits immediately and starts live stage timer (00:00).
			cs.observeAgentComposerInput(ui.InputEvent{Kind: ui.InputText, Text: "你好"})
			cs.setAgentDraft("你好")
			tt.Frame()
			if err := tt.Click("Prompt"); err != nil {
				t.Fatalf("%s: re-focus Prompt after IME commit: %v", tc.name, err)
			}
			tt.Key(0, ui.KeyEnter)
			tt.Frame()

			cs.agent.mu.Lock()
			runID := cs.agent.activeRunID
			cs.agent.mu.Unlock()
			if runID == "" {
				t.Fatalf("%s: expected activeRunID after IME composition finished and Enter pressed", tc.name)
			}
			if !tt.HasText("00:00") {
				t.Fatalf("%s: live 00:00 elapsed timer should render immediately on Send, texts=%v", tc.name, tt.Texts())
			}

			// 3. Stage status localization in zh-Hans ("Preparing workspace checkpoint…", "Starting Antigravity CLI…", "Waiting for model response…").
			setupSettingsTestLocale(t, "zh-Hans")
			for _, stage := range []struct {
				wire string
				want string
			}{
				{wire: "Preparing workspace checkpoint...", want: "正在准备工作区检查点…"},
				{wire: "Starting Antigravity CLI…", want: "正在启动 Antigravity CLI…"},
				{wire: "Waiting for model response...", want: "正在等待模型响应…"},
			} {
				rawStage, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
					Type:  protocol.AgentMsgEvent,
					RunID: runID,
					Event: &protocol.AgentStreamEvent{
						Kind: protocol.AgentEventStatus,
						Text: stage.wire,
					},
				})
				cs.handleAgentMessage(rawStage)
				tt.Frame()
				if !tt.HasText(stage.want) {
					t.Fatalf("%s: missing zh-Hans localized stage status %q for %q, texts=%v", tc.name, stage.want, stage.wire, tt.Texts())
				}
			}
			setupSettingsTestLocale(t, "en")
			tt.Frame()

			// 4. Pressing Enter (no Shift, not IME composing) while Running==true enqueues the prompt instead of swallowing Enter!
			if err := tt.Click("Prompt"); err != nil {
				t.Fatalf("%s: focus Prompt while running: %v", tc.name, err)
			}
			for _, ch := range []string{"q", "u", "e", "u", "e", "d"} {
				tt.Type(ch)
				tt.Frame()
			}
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			snapWhileRunning := cs.agentSnapshot()
			if snapWhileRunning.Draft != "" {
				t.Fatalf("%s: Enter while running should clear draft after enqueuing, got %q", tc.name, snapWhileRunning.Draft)
			}
			if len(snapWhileRunning.Cockpit.Upgrade.Queue) != 1 || snapWhileRunning.Cockpit.Upgrade.Queue[0] != "queued" {
				t.Fatalf("%s: expected Enter while running to enqueue 'queued', got %+v", tc.name, snapWhileRunning.Cockpit.Upgrade.Queue)
			}

			// 5. Large 64 KiB+ tool output cap + "Show full output" toggle + sticky scroll floating "↓ New output" pill!
			var bigLog strings.Builder
			for i := 1; i <= 160; i++ {
				fmt.Fprintf(&bigLog, "LOG_LINE_%03d_%s\n", i, strings.Repeat("Z", 50))
			}
			okTrue := true
			for _, ev := range []protocol.AgentStreamEvent{
				{Kind: protocol.AgentEventToolStart, ToolID: "big-tool", ToolName: "commandExecution", ToolSummary: "go test -v ./..."},
				{Kind: protocol.AgentEventToolEnd, ToolID: "big-tool", ToolName: "commandExecution", ToolOutput: bigLog.String(), ToolSuccess: &okTrue},
			} {
				raw, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{Type: protocol.AgentMsgEvent, RunID: runID, Event: &ev})
				cs.handleAgentMessage(raw)
			}
			asstID := cs.agentSnapshot().Messages[1].ID
			cs.toggleAgentToolCard(asstID, "big-tool")
			tt.Frame()
			tt.Advance(250 * time.Millisecond)
			cs.agent.mu.Lock()
			cs.agent.chatScroll.Y = 0
			cs.agent.chatScrollTracker.AutoFollow = false
			cs.agent.chatForceScrollBottom = false
			cs.agent.mu.Unlock()
			tt.Frame()
			if !tt.HasText("Show full output") {
				t.Fatalf("%s: expected 'Show full output' toggle on >80-line tool output, texts=%v", tc.name, tt.Texts())
			}
			if tt.HasText("LOG_LINE_001_") || !tt.HasText("LOG_LINE_160_") {
				t.Fatalf("%s: expected >80-line tool output capped to tail before clicking Show full output", tc.name)
			}
			if err := tt.Click("Show full output"); err != nil {
				t.Fatalf("%s: click Show full output: %v", tc.name, err)
			}
			tt.Frame()
			if !tt.HasText("Show tail only") || !tt.HasText("LOG_LINE_001_") {
				t.Fatalf("%s: expected 'Show tail only' and full output after toggling full output", tc.name)
			}

			// Simulate user scrolled up -> floating "↓ New output" pill renders and clicking it restores AutoFollow!
			cs.agent.mu.Lock()
			cs.agent.chatScroll.MaxY = 900
			cs.agent.chatScroll.Y = 900
			cs.agent.chatScrollTracker.Sync(&cs.agent.chatScroll, false, true)
			cs.agent.chatScroll.Y = 200
			cs.agent.chatScrollTracker.Sync(&cs.agent.chatScroll, true, false)
			cs.agent.chatForceScrollBottom = false
			cs.agent.mu.Unlock()
			tt.Frame()
			if !tt.HasText("↓ New output") {
				t.Fatalf("%s: expected floating '↓ New output' pill when scrolled up during active stream, texts=%v", tc.name, tt.Texts())
			}
			if err := tt.Click("↓ New output"); err != nil {
				t.Fatalf("%s: click floating scroll pill: %v", tc.name, err)
			}
			tt.Frame()
			if !cs.agentSnapshot().ChatAutoFollow {
				t.Fatalf("%s: clicking floating scroll pill should re-engage ChatAutoFollow=true", tc.name)
			}

			// Settle run and verify mouse-clicking a /slash menu item force-syncs TextArea draft and keeps Prompt focused!
			// Clear queued prompt before cancelling so TurnDone(cancelled) does not auto-pop it asynchronously.
			cs.agent.mu.Lock()
			cs.agent.clearQueueAndSteerLocked()
			cs.agent.mu.Unlock()
			rawDone, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
				Type:  protocol.AgentMsgEvent,
				RunID: runID,
				Event: &protocol.AgentStreamEvent{Kind: protocol.AgentEventTurnDone, Status: "cancelled"},
			})
			cs.handleAgentMessage(rawDone)
			cs.setAgentDraft("")
			tt.Frame()

			if err := tt.Click("Prompt"); err != nil {
				t.Fatalf("%s: click Prompt for slash click test: %v", tc.name, err)
			}
			tt.Type("/")
			tt.Frame()
			if err := tt.Click("/plan"); err != nil {
				t.Fatalf("%s: mouse-click /plan menu row: %v", tc.name, err)
			}
			tt.Frame()
			tt.Type("x")
			tt.Frame()
			if got := cs.agentSnapshot().Draft; got != "/plan x" {
				t.Fatalf("%s: mouse-clicking /plan failed to sync TextArea buffer + caret at end: got %q, want '/plan x'", tc.name, got)
			}
		})
	}
}

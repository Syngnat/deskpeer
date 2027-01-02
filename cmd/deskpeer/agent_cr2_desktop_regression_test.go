package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestAgentPeerInitiatedSessionEndNeverAutoReconnects(t *testing.T) {
	a, cs, _ := setupAgentUXFixture(t, PresetIDN4)
	t.Cleanup(a.flushPendingSidebarWidth)
	cs.onAgentPeerConnected()

	var reconnectCalls atomic.Int32
	prevDelay := agentReconnectDelayHook
	prevStart := agentReconnectStartTabHook
	t.Cleanup(func() {
		agentReconnectDelayHook = prevDelay
		agentReconnectStartTabHook = prevStart
	})
	agentReconnectDelayHook = func(int) time.Duration { return 0 }
	agentReconnectStartTabHook = func(_ *app, _ sessionStartParams) {
		reconnectCalls.Add(1)
	}

	env, err := protocol.NewEnvelope(protocol.TypeSessionEnd, cs.id, cs.targetID, cs.localID, protocol.SessionEndPayload{
		Reason: "host closed session",
	})
	if err != nil {
		t.Fatalf("NewEnvelope: %v", err)
	}
	if keepRunning := cs.handleSignalEnvelope(env); keepRunning {
		t.Fatal("TypeSessionEnd should stop signal receive loop")
	}
	if reconnectCalls.Load() != 0 {
		t.Fatalf("peer-initiated TypeSessionEnd triggered %d auto-reconnect attempts, want 0", reconnectCalls.Load())
	}
	if !cs.agent.userClosing.Load() {
		t.Fatal("peer-initiated TypeSessionEnd should suppress subsequent auto-reconnect via userClosing")
	}
	if a.session != nil {
		t.Fatal("single-tab session should have closed on peer-initiated TypeSessionEnd")
	}

	// Trailing unexpected transport close on the already peer-ended session must not reconnect.
	cs.endActiveSessionWithNotice("Remote connection closed unexpectedly.", "Connection lost", "Connection lost")
	if reconnectCalls.Load() != 0 {
		t.Fatalf("trailing close after TypeSessionEnd triggered %d auto-reconnect attempts, want 0", reconnectCalls.Load())
	}

	// Contrast: unexpected transport drop on a live Agent session DOES schedule auto-reconnect.
	a2, cs2, _ := setupAgentUXFixture(t, PresetIDN4)
	t.Cleanup(a2.flushPendingSidebarWidth)
	cs2.onAgentPeerConnected()
	cs2.endActiveSessionWithNotice("Remote connection closed unexpectedly.", "Connection lost", "Connection lost")
	if reconnectCalls.Load() != 1 {
		t.Fatalf("unexpected transport drop should trigger 1 auto-reconnect attempt, got %d", reconnectCalls.Load())
	}
}

func TestAgentBackgroundTabReconnectDoesNotStealActiveTabOrWindowFocus(t *testing.T) {
	a := newSettingsTestApp(appearanceLight)
	a.user = client.User{ID: "user-focus-test", Email: "focus@test.local"}
	t.Cleanup(a.flushPendingSidebarWidth)

	var ensureCalls atomic.Int32
	prevEnsureHook := ensureSessionWindowTestHook
	t.Cleanup(func() { ensureSessionWindowTestHook = prevEnsureHook })
	ensureSessionWindowTestHook = func(string) {
		ensureCalls.Add(1)
	}

	tabA := &controllerSession{
		app:        a,
		id:         "tab-active-desktop",
		targetID:   "dev-a",
		targetName: "WorkDesktop",
		done:       make(chan struct{}),
	}
	tabB := &controllerSession{
		app:            a,
		id:             "tab-bg-agent",
		targetID:       "dev-b",
		targetName:     "AgentHost",
		targetPlatform: "darwin",
		agent:          newSessionAgentStateForKind(protocol.SessionKindAgent),
		done:           make(chan struct{}),
	}
	a.addSessionTab(tabA, "")
	a.addSessionTab(tabB, "")
	a.activateSessionTab(tabA.id)
	if a.session != tabA {
		t.Fatalf("expected tabA active before background replacement")
	}

	// 1. Direct addSessionTab replacing background tabB must NOT steal active tabA.
	verBefore := a.tabsVersion.Load()
	tabBReplaced := &controllerSession{
		app:            a,
		id:             "tab-bg-agent-v2",
		targetID:       "dev-b",
		targetName:     "AgentHost",
		targetPlatform: "darwin",
		agent:          newSessionAgentStateForKind(protocol.SessionKindAgent),
		done:           make(chan struct{}),
	}
	wasActive := a.addSessionTab(tabBReplaced, tabB.id)
	if wasActive {
		t.Fatal("addSessionTab replacing non-active background tab returned wasActive=true")
	}
	if a.session != tabA || !tabA.activeTab.Load() || tabBReplaced.activeTab.Load() {
		t.Fatalf("replacing background tab stole active tab: active=%v tabA=%v tabBReplaced=%v",
			a.session.id, tabA.activeTab.Load(), tabBReplaced.activeTab.Load())
	}
	if len(a.sessions) != 2 || a.sessions[1] != tabBReplaced {
		t.Fatalf("expected background tab replaced in place at index 1, sessions=%+v", a.sessions)
	}
	if a.tabsVersion.Load() <= verBefore {
		t.Fatal("expected tabsVersion bumped on background tab replacement")
	}

	// 2. Full startSessionInTab replacing background tabBReplaced must NOT call ensureSessionWindow (no focus steal).
	ensureCalls.Store(0)
	devB := client.Device{ID: "dev-b", Name: "AgentHost", Platform: "darwin", Online: true}
	a.startSessionInTab(sessionStartParams{
		attempt:               1,
		targetID:              "dev-b",
		targetOverride:        &devB,
		sessionKind:           protocol.SessionKindAgent,
		replaceTabID:          tabBReplaced.id,
		agentReconnect:        tabBReplaced.captureAgentReconnectState(),
		agentReconnectAttempt: 1,
	})
	// Cancel background dial immediately so test finishes cleanly.
	if len(a.sessions) == 2 && a.sessions[1] != nil {
		if a.sessions[1].connectCancel != nil {
			a.sessions[1].connectCancel()
		}
		a.sessions[1].markUserClosing()
		a.sessions[1].close()
	}
	if a.session != tabA {
		t.Fatalf("startSessionInTab replacing background tab stole active tab: got %q, want %q", a.session.id, tabA.id)
	}
	if ensureCalls.Load() != 0 {
		t.Fatalf("background tab reconnect called ensureSessionWindow %d times, want 0", ensureCalls.Load())
	}
}

func TestAgentNonGuestReconnectTargetOverrideAndEarlyReturnNoStranding(t *testing.T) {
	// Part A: Non-guest Agent reconnect sets targetOverride with Online=true even when device list shows offline.
	a, cs, _ := setupAgentUXFixture(t, PresetIDN4)
	t.Cleanup(a.flushPendingSidebarWidth)
	a.user = client.User{ID: "user-1", Email: "u@test.local"}
	cs.guestMode = false
	cs.targetID = "dev-offline-momentary"
	cs.targetName = "MacStudio"
	cs.targetPlatform = "darwin"
	cs.targetPublicKey = "pk-test"
	a.devices = []client.Device{{
		ID:        "dev-offline-momentary",
		Name:      "MacStudio",
		Platform:  "darwin",
		PublicKey: "pk-test",
		Online:    false,
	}}

	var captured sessionStartParams
	prevStart := agentReconnectStartTabHook
	t.Cleanup(func() { agentReconnectStartTabHook = prevStart })
	agentReconnectStartTabHook = func(_ *app, params sessionStartParams) {
		captured = params
	}
	a.reconnectAgentSessionTabAttempt(cs, false, 1)
	if captured.targetOverride == nil {
		t.Fatal("non-guest Agent reconnect must populate params.targetOverride")
	}
	if captured.targetOverride.ID != cs.targetID || !captured.targetOverride.Online {
		t.Fatalf("expected targetOverride ID=%q Online=true, got %+v", cs.targetID, captured.targetOverride)
	}

	// Part B: Early return from real startSessionInTab (e.g. a.user.ID == "") must NEVER strand tab in Reconnecting…
	a2 := newSettingsTestApp(appearanceLight)
	a2.user = client.User{} // forces immediate early return in startSessionInTab
	t.Cleanup(a2.flushPendingSidebarWidth)

	otherTab := &controllerSession{
		app:        a2,
		id:         "tab-keep-open",
		targetID:   "dev-other",
		targetName: "OtherHost",
		done:       make(chan struct{}),
	}
	agentTab := &controllerSession{
		app:            a2,
		id:             "tab-agent-early-return",
		targetID:       "dev-agent",
		targetName:     "AgentHost",
		targetPlatform: "darwin",
		agent:          newSessionAgentStateForKind(protocol.SessionKindAgent),
		done:           make(chan struct{}),
	}
	agentTab.onAgentPeerConnected()
	a2.addSessionTab(otherTab, "")
	a2.addSessionTab(agentTab, "")

	prevDelay := agentReconnectDelayHook
	agentReconnectStartTabHook = nil
	t.Cleanup(func() {
		agentReconnectDelayHook = prevDelay
		agentReconnectStartTabHook = prevStart
	})
	agentReconnectDelayHook = func(int) time.Duration { return 0 }

	if !agentTab.tryScheduleAgentAutoReconnect("peer state failed") {
		t.Fatal("expected initial auto-reconnect schedule")
	}
	if !agentTab.ended.Load() {
		t.Fatal("tab stranded in Reconnecting… after startSessionInTab early return; expected ended=true")
	}
	if agentTab.agent.reconnectScheduled.Load() {
		t.Fatal("reconnectScheduled latch remained stuck true after early return")
	}
	agentTab.agent.mu.Lock()
	attempts := agentTab.agent.reconnectAttempt
	agentTab.agent.mu.Unlock()
	if attempts != maxAgentAutoReconnectAttempts {
		t.Fatalf("expected %d bounded retry attempts before ending, got %d", maxAgentAutoReconnectAttempts, attempts)
	}
}

func TestAgentOnPeerConnectedDoesNotResetReconnectAttemptUntilCatalog(t *testing.T) {
	a, cs, _ := setupAgentUXFixture(t, PresetIDN4)
	t.Cleanup(a.flushPendingSidebarWidth)

	cs.agent.mu.Lock()
	cs.agent.reconnectAttempt = 2
	cs.agent.mu.Unlock()

	cs.onAgentPeerConnected()

	cs.agent.mu.Lock()
	afterPeer := cs.agent.reconnectAttempt
	cs.agent.mu.Unlock()
	if afterPeer != 2 {
		t.Fatalf("onAgentPeerConnected reset reconnectAttempt to %d, want 2", afterPeer)
	}

	// Catalog success over Agent DataChannel resets reconnectAttempt back to 0.
	cs.handleAgentCatalog(&protocol.AgentCatalog{
		DefaultAgentID: "agy",
		DefaultCwd:     "/work/proj-a",
		AllowedRoots:   []string{"/work/proj-a"},
		Agents: []protocol.AgentDescriptor{
			{ID: "agy", Name: "Antigravity CLI", Kind: "agy", Available: true, SupportsStream: true},
		},
	})
	cs.agent.mu.Lock()
	afterCatalog := cs.agent.reconnectAttempt
	cs.agent.mu.Unlock()
	if afterCatalog != 0 {
		t.Fatalf("handleAgentCatalog did not reset reconnectAttempt to 0, got %d", afterCatalog)
	}
}

func TestAgentLastSessionGuestIsolationAndStrictResumeValidation(t *testing.T) {
	prefsPath := filepath.Join(t.TempDir(), "ui-prefs.json")
	t.Setenv("DESKPEER_UI_PREFS_PATH", prefsPath)

	a := newSettingsTestApp(appearanceLight)
	a.localPrefs = loadLocalPrefs()
	t.Cleanup(a.flushPendingSidebarWidth)

	// 1. Guest session must NOT persist to localPrefs.AgentLastSessions.
	guestCS := &controllerSession{
		id:        "sess-guest",
		app:       a,
		targetID:  "host-shared-id",
		guestMode: true,
		agent:     newSessionAgentStateForKind(protocol.SessionKindAgent),
	}
	guestCS.agent.mu.Lock()
	guestCS.agent.selectedAgentID = "agy"
	guestCS.agent.currentCwd = "/work/proj-a"
	guestCS.agent.conversationID = "conv-guest-secret"
	guestCS.agent.mu.Unlock()
	guestCS.persistAgentLastSession()
	a.flushPendingSidebarWidth()
	if _, ok := a.agentLastDeviceSession("host-shared-id"); ok {
		t.Fatal("guest session must NOT persist into account localPrefs.AgentLastSessions")
	}

	// Seed an account-owned last session for host-shared-id.
	a.sidebarWidthMu.Lock()
	a.localPrefs.AgentLastSessions = map[string]AgentLastDeviceSession{
		"host-shared-id": {
			Cwd:            "/work/proj-b",
			AgentID:        "codex",
			ConversationID: "conv-owner-private",
			UpdatedAt:      5000,
		},
	}
	a.sidebarWidthMu.Unlock()

	// 2. Guest fresh session must NOT read or auto-resume account prefs or active tasks.
	guestFresh := &controllerSession{
		id:        "sess-guest-fresh",
		app:       a,
		targetID:  "host-shared-id",
		guestMode: true,
		agent:     newSessionAgentStateForKind(protocol.SessionKindAgent),
	}
	var guestSent []protocol.AgentMessage
	guestFresh.agent.sendFn = func(msg protocol.AgentMessage) error {
		guestSent = append(guestSent, msg)
		return nil
	}
	guestFresh.handleAgentCatalog(&protocol.AgentCatalog{
		DefaultAgentID: "agy",
		DefaultCwd:     "/work/proj-a",
		AllowedRoots:   []string{"/work/proj-a", "/work/proj-b"},
		Agents: []protocol.AgentDescriptor{
			{ID: "agy", Name: "Agy", Kind: "agy", Available: true, SupportsStream: true},
			{ID: "codex", Name: "Codex", Kind: "codex", Available: true, SupportsStream: true},
		},
		RecentSessions: []protocol.AgentHistoryItem{
			{AgentID: "codex", Cwd: "/work/proj-b", ConversationID: "conv-owner-private", UpdatedAt: 5000},
		},
		ActiveTasks: []protocol.AgentTaskSummary{
			{TaskID: "t-1", AgentID: "codex", Cwd: "/work/proj-b", ConversationID: "conv-owner-private", Status: protocol.AgentTaskStatusRunning},
		},
	})
	if snap := guestFresh.agentSnapshot(); snap.ConversationID != "" || snap.SelectedAgentID != "agy" || snap.CurrentCwd != "/work/proj-a" {
		t.Fatalf("guest session auto-resumed account state: agent=%q cwd=%q conv=%q", snap.SelectedAgentID, snap.CurrentCwd, snap.ConversationID)
	}
	for _, m := range guestSent {
		if m.Type == protocol.AgentMsgHistoryLoad {
			t.Fatalf("guest session should not auto-load history, sent=%+v", guestSent)
		}
	}

	// 3. Non-guest strict validation:
	// (a) Saved agent disabled -> must NOT resume saved conversation under fallback agent.
	disabledAgentCS := &controllerSession{
		id:       "sess-disabled-agent",
		app:      a,
		targetID: "host-shared-id",
		agent:    newSessionAgentStateForKind(protocol.SessionKindAgent),
	}
	disabledAgentCS.agent.sendFn = func(protocol.AgentMessage) error { return nil }
	disabledAgentCS.handleAgentCatalog(&protocol.AgentCatalog{
		DefaultAgentID: "agy",
		DefaultCwd:     "/work/proj-a",
		AllowedRoots:   []string{"/work/proj-a", "/work/proj-b"},
		Agents: []protocol.AgentDescriptor{
			{ID: "agy", Name: "Agy", Kind: "agy", Available: true, SupportsStream: true},
			{ID: "codex", Name: "Codex", Kind: "codex", Available: false, SupportsStream: true},
		},
		RecentSessions: []protocol.AgentHistoryItem{
			{AgentID: "codex", Cwd: "/work/proj-b", ConversationID: "conv-owner-private", UpdatedAt: 5000},
		},
	})
	if snap := disabledAgentCS.agentSnapshot(); snap.ConversationID != "" {
		t.Fatalf("disabled saved agent should not auto-resume conversation, got %q", snap.ConversationID)
	}

	// (b) Saved Cwd no longer allowed -> must NOT resume saved conversation.
	revokedCwdCS := &controllerSession{
		id:       "sess-revoked-cwd",
		app:      a,
		targetID: "host-shared-id",
		agent:    newSessionAgentStateForKind(protocol.SessionKindAgent),
	}
	revokedCwdCS.agent.sendFn = func(protocol.AgentMessage) error { return nil }
	revokedCwdCS.handleAgentCatalog(&protocol.AgentCatalog{
		DefaultAgentID: "agy",
		DefaultCwd:     "/work/proj-a",
		AllowedRoots:   []string{"/work/proj-a"},
		Agents: []protocol.AgentDescriptor{
			{ID: "agy", Name: "Agy", Kind: "agy", Available: true, SupportsStream: true},
			{ID: "codex", Name: "Codex", Kind: "codex", Available: true, SupportsStream: true},
		},
		RecentSessions: []protocol.AgentHistoryItem{
			{AgentID: "codex", Cwd: "/work/proj-b", ConversationID: "conv-owner-private", UpdatedAt: 5000},
		},
	})
	if snap := revokedCwdCS.agentSnapshot(); snap.ConversationID != "" {
		t.Fatalf("revoked saved cwd should not auto-resume conversation, got %q", snap.ConversationID)
	}

	// (c) Saved conversation deleted on host (absent from cat.RecentSessions) -> must NOT resume OR fabricate ghost item!
	deletedConvCS := &controllerSession{
		id:       "sess-deleted-conv",
		app:      a,
		targetID: "host-shared-id",
		agent:    newSessionAgentStateForKind(protocol.SessionKindAgent),
	}
	var deletedConvSent []protocol.AgentMessage
	deletedConvCS.agent.sendFn = func(msg protocol.AgentMessage) error {
		deletedConvSent = append(deletedConvSent, msg)
		return nil
	}
	deletedConvCS.handleAgentCatalog(&protocol.AgentCatalog{
		DefaultAgentID: "agy",
		DefaultCwd:     "/work/proj-a",
		AllowedRoots:   []string{"/work/proj-a", "/work/proj-b"},
		Agents: []protocol.AgentDescriptor{
			{ID: "agy", Name: "Agy", Kind: "agy", Available: true, SupportsStream: true},
			{ID: "codex", Name: "Codex", Kind: "codex", Available: true, SupportsStream: true},
		},
		RecentSessions: nil, // deleted on host!
	})
	snapDel := deletedConvCS.agentSnapshot()
	if snapDel.ConversationID != "" {
		t.Fatalf("deleted conversation must not auto-resume, got %q", snapDel.ConversationID)
	}
	if snapDel.SelectedAgentID != "codex" || snapDel.CurrentCwd != "/work/proj-b" {
		t.Fatalf("valid saved agent & cwd should still restore cleanly, got agent=%q cwd=%q", snapDel.SelectedAgentID, snapDel.CurrentCwd)
	}
	deletedConvCS.agent.mu.Lock()
	ghostCount := len(deletedConvCS.agent.recentSessions)
	deletedConvCS.agent.mu.Unlock()
	if ghostCount != 0 {
		t.Fatalf("deleted conversation fabricated %d ghost recentSessions entries, want 0", ghostCount)
	}
	for _, m := range deletedConvSent {
		if m.Type == protocol.AgentMsgHistoryLoad {
			t.Fatalf("deleted conversation must not trigger AgentMsgHistoryLoad, sent=%+v", deletedConvSent)
		}
	}
}

func TestAgentReconnectDrainsQueuedPromptWhenActiveRunCompletedOffline(t *testing.T) {
	a, cs, snapshotSent, clearSent := setupBatchAAgentFixture(t, PresetIDN4)
	t.Cleanup(a.flushPendingSidebarWidth)

	cs.agent.mu.Lock()
	cs.agent.pendingReconnectResume = true
	cs.agent.activeRunID = "run-finished-offline"
	cs.agent.conversationID = "conv-offline-drain"
	ck := cs.agent.ensureCockpitLocked()
	ck.activeTaskID = "run-finished-offline"
	up := ck.ensureUpgradeLocked()
	up.queue = []agentQueuedPrompt{{text: "queued follow-up prompt"}}
	cs.agent.mu.Unlock()

	clearSent()
	cs.handleAgentCatalog(&protocol.AgentCatalog{
		DefaultAgentID: "agy",
		DefaultCwd:     "/work/proj-a",
		AllowedRoots:   []string{"/work/proj-a"},
		SupportsTasks:  true,
		Agents: []protocol.AgentDescriptor{
			{ID: "agy", Name: "Antigravity CLI", Kind: "agy", Available: true, SupportsStream: true},
		},
		ActiveTasks: nil, // active run completed while offline
	})

	deadline := time.Now().Add(2 * time.Second)
	var sawQueuedRun bool
	for time.Now().Before(deadline) {
		for _, m := range snapshotSent() {
			if m.Type == protocol.AgentMsgRun && strings.TrimSpace(m.Prompt) == "queued follow-up prompt" {
				sawQueuedRun = true
				break
			}
		}
		if sawQueuedRun {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !sawQueuedRun {
		t.Fatalf("expected queued prompt dispatched after offline run completion, sent=%+v", snapshotSent())
	}
	if snap := cs.agentSnapshot(); len(snap.Cockpit.Upgrade.Queue) != 0 {
		t.Fatalf("expected queue drained after dispatch, got %+v", snap.Cockpit.Upgrade.Queue)
	}
}

func TestAgentIsToolGroupStreamingSplitsOnPendingApprovalNotResolvedApproval(t *testing.T) {
	msgPendingSplit := &agentChatMessage{
		id: "m-1",
		tools: []*agentChatTool{
			{id: "t-1", status: "success"},
			{id: "t-2", status: "running"},
		},
		approvals: []*uibridge.AgentApprovalState{
			{ID: "ap-pending", Decision: ""},
		},
		blocks: []agentMessageBlock{
			{kind: "tool", toolID: "t-1"},
			{kind: "approval", approvalID: "ap-pending"},
			{kind: "tool", toolID: "t-2"},
		},
	}
	if isToolGroupStreamingLocked(msgPendingSplit, "m-1:tgrp:t-1") {
		t.Fatal("pending approval must split tool group; group t-1 should NOT be marked streaming by t-2")
	}
	if !isToolGroupStreamingLocked(msgPendingSplit, "m-1:tgrp:t-2") {
		t.Fatal("group t-2 containing running tool t-2 should be marked streaming")
	}

	msgResolved := &agentChatMessage{
		id: "m-2",
		tools: []*agentChatTool{
			{id: "t-1", status: "success"},
			{id: "t-2", status: "running"},
		},
		approvals: []*uibridge.AgentApprovalState{
			{ID: "ap-done", Decision: "allow_once"},
		},
		blocks: []agentMessageBlock{
			{kind: "tool", toolID: "t-1"},
			{kind: "approval", approvalID: "ap-done"},
			{kind: "tool", toolID: "t-2"},
		},
	}
	if !isToolGroupStreamingLocked(msgResolved, "m-2:tgrp:t-1") {
		t.Fatal("resolved approval keeps t-1 and t-2 in the same tool group; group t-1 should be marked streaming")
	}
}

func TestAgentSingleLayerFileDropNoDuplicateAndReadyGatingN4And12T(t *testing.T) {
	for _, preset := range []string{PresetID12T, PresetIDN4} {
		t.Run(preset, func(t *testing.T) {
			a, cs, snapshotSent, clearSent := setupBatchAAgentFixture(t, preset)
			t.Cleanup(a.flushPendingSidebarWidth)
			cs.agent.ready.Store(true)

			render := a.sessionView
			if preset == PresetIDN4 {
				render = a.renderN4SessionView
			}

			localFile := filepath.Join(t.TempDir(), "single-drop.txt")
			if err := os.WriteFile(localFile, []byte("once"), 0o600); err != nil {
				t.Fatal(err)
			}

			// 1. Single UI drop onto composer triggers EXACTLY 1 upload (no duplicate from nested drop targets).
			clearSent()
			tt := ui.NewTester(render, 1280, 820)
			tt.Frame()
			promptRect, ok := tt.Find("Prompt")
			if !ok {
				t.Fatalf("%s: could not locate Prompt bounds", preset)
			}
			if !tt.DropFiles(promptRect.X+20, promptRect.Y+10, localFile) {
				t.Fatalf("%s: expected drop onto Prompt to succeed when ready", preset)
			}
			deadline := time.Now().Add(2 * time.Second)
			countUploads := func() int {
				n := 0
				for _, m := range snapshotSent() {
					if m.Type == protocol.AgentMsgUploadStart && m.FileName == "single-drop.txt" {
						n++
					}
				}
				return n
			}
			for time.Now().Before(deadline) && countUploads() == 0 {
				time.Sleep(10 * time.Millisecond)
			}
			// Give any duplicate goroutine a moment to surface.
			time.Sleep(60 * time.Millisecond)
			if got := countUploads(); got != 1 {
				t.Fatalf("%s: single drop onto composer triggered %d uploads, want exactly 1", preset, got)
			}

			// 2. When not ready to send (CurrentCwd == ""), drops are rejected consistently in N4 & 12T.
			cs.agent.mu.Lock()
			cs.agent.currentCwd = ""
			cs.agent.mu.Unlock()
			if cs.canAcceptDroppedFiles() {
				t.Fatalf("%s: canAcceptDroppedFiles should be false when CurrentCwd is empty", preset)
			}
			clearSent()
			tt.Frame()
			if tt.DropFiles(promptRect.X+20, promptRect.Y+10, localFile) {
				t.Fatalf("%s: drop onto Prompt should be rejected when agentReadyToSend is false", preset)
			}
			cs.handleDroppedLocalPaths([]string{localFile}, "")
			time.Sleep(60 * time.Millisecond)
			if got := countUploads(); got != 0 {
				t.Fatalf("%s: unready session triggered %d uploads, want 0", preset, got)
			}
		})
	}
}

func TestAgentPersistLastSessionDebouncedAndSerializedUnderConcurrency(t *testing.T) {
	prefsPath := filepath.Join(t.TempDir(), "ui-prefs.json")
	t.Setenv("DESKPEER_UI_PREFS_PATH", prefsPath)

	a := newSettingsTestApp(appearanceLight)
	a.localPrefs = loadLocalPrefs()
	t.Cleanup(a.flushPendingSidebarWidth)

	const workers = 12
	var wg sync.WaitGroup
	wg.Add(workers + 2)
	for i := 0; i < workers; i++ {
		idx := i
		go func() {
			defer wg.Done()
			cs := &controllerSession{
				id:       fmt.Sprintf("sess-conc-%d", idx),
				app:      a,
				targetID: fmt.Sprintf("host-%02d", idx),
				agent:    newSessionAgentStateForKind(protocol.SessionKindAgent),
			}
			cs.agent.mu.Lock()
			cs.agent.selectedAgentID = "agy"
			cs.agent.currentCwd = fmt.Sprintf("/work/proj-%02d", idx)
			cs.agent.conversationID = fmt.Sprintf("conv-%02d", idx)
			cs.agent.mu.Unlock()
			cs.persistAgentLastSession()
		}()
	}
	go func() {
		defer wg.Done()
		a.persistAgentSidebarWidth(312, false)
	}()
	go func() {
		defer wg.Done()
		a.persistAgentSidebarFilters(false, "all")
	}()
	wg.Wait()

	// Flush pending debounced save and verify all concurrent updates survived without stale overwrite.
	a.flushPendingSidebarWidth()
	reloaded := loadLocalPrefsFromPath(prefsPath)
	if len(reloaded.AgentLastSessions) != workers {
		t.Fatalf("expected %d saved AgentLastSessions after concurrent writes, got %d: %+v",
			workers, len(reloaded.AgentLastSessions), reloaded.AgentLastSessions)
	}
	for i := 0; i < workers; i++ {
		key := fmt.Sprintf("host-%02d", i)
		entry, ok := reloaded.AgentLastSessions[key]
		if !ok || entry.ConversationID != fmt.Sprintf("conv-%02d", i) {
			t.Fatalf("missing or corrupted session entry for %s: %+v", key, entry)
		}
	}
	if reloaded.AgentSidebarWidth != 312 {
		t.Fatalf("AgentSidebarWidth = %d, want 312", reloaded.AgentSidebarWidth)
	}
	if reloaded.AgentSidebarHideEmpty || !reloaded.AgentSidebarHideEmptyInit || reloaded.AgentSidebarArchiveFilter != "all" {
		t.Fatalf("sidebar filters clobbered by concurrent writes: hide=%v init=%v filter=%q",
			reloaded.AgentSidebarHideEmpty, reloaded.AgentSidebarHideEmptyInit, reloaded.AgentSidebarArchiveFilter)
	}
}

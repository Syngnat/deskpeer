package main

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/protocol"
)

func TestSettingsAIAgentCategoryShowsMCPCardIn12TAndN4(t *testing.T) {
	setupSettingsTestLocale(t, "en")

	for _, preset := range []string{"12t", "n4"} {
		a := newSettingsTestApp(appearanceLight)
		a.accountPrefs.ThemePreset = preset
		a.settingsCategory = settingsCatAIAgent
		tt := ui.NewTester(a.view, 1280, 800)

		if !tt.HasText("DeskPeer MCP Server & Agent Skill") {
			t.Fatalf("preset=%s: missing MCP card heading in Settings -> AI Agent", preset)
		}
		if !tt.HasText("Install All Detected") {
			t.Fatalf("preset=%s: missing Install All Detected CTA in Settings -> AI Agent", preset)
		}
		if !tt.HasText("Remote AI Agent") {
			t.Fatalf("preset=%s: missing Remote AI Agent host settings card", preset)
		}
	}
}

func TestAgentQueueAndSteerAutoDrainOnTurnDone(t *testing.T) {
	a := newSettingsTestApp(appearanceLight)
	cs := &controllerSession{
		app:    a,
		id:     "sess-q",
		agent:  newSessionAgentStateForKind(protocol.SessionKindAgent),
		done:   make(chan struct{}),
	}
	as := cs.ensureAgentState()
	as.mu.Lock()
	as.ready.Store(true)
	as.catalogLoaded = true
	as.agents = []protocol.AgentDescriptor{{
		ID: "opencode", Name: "OpenCode", Kind: "opencode", Available: true, SupportsStream: true, SupportsACP: true,
	}}
	as.selectedAgentID = "opencode"
	as.currentCwd = t.TempDir()
	as.activeRunID = "run-1"
	var sent []protocol.AgentMessage
	as.sendFn = func(msg protocol.AgentMessage) error {
		sent = append(sent, msg)
		return nil
	}
	as.mu.Unlock()

	cs.enqueueAgentPrompt("follow-up step 1")
	cs.enqueueAgentPrompt("follow-up step 2")

	as.mu.Lock()
	up := as.ensureCockpitLocked().ensureUpgradeLocked()
	if len(up.queue) != 2 {
		as.mu.Unlock()
		t.Fatalf("expected 2 queued prompts, got %d", len(up.queue))
	}
	// Manual cancel (wasCancelled=true, steerPending="") MUST NOT auto-fire remaining queue.
	if got := cs.popNextQueuedOrSteerPromptLocked(true); got != "" {
		as.mu.Unlock()
		t.Fatalf("expected manual cancel not to pop queue, got %q", got)
	}
	next := cs.popNextQueuedOrSteerPromptLocked(false)
	as.mu.Unlock()
	if next != "follow-up step 1" {
		t.Fatalf("expected first queued prompt, got %q", next)
	}

	// Steer cancels active run and prioritizes steering prompt even when turn ends with cancelled.
	cs.steerAgentPrompt("urgent redirect")
	as.mu.Lock()
	next = cs.popNextQueuedOrSteerPromptLocked(true)
	as.mu.Unlock()
	if next != "urgent redirect" {
		t.Fatalf("expected steer prompt to preempt queue on cancelled turn, got %q", next)
	}
	if len(sent) == 0 || sent[0].Type != protocol.AgentMsgCancel {
		t.Fatalf("expected steer to cancel running turn first, sent=%+v", sent)
	}

	// Generic AgentMsgError resets modal busy/loading flags by request prefix.
	as.mu.Lock()
	up.manageBusy = true
	up.gitBusy = true
	up.arenaBusy = true
	up.contextLoading = true
	as.mu.Unlock()
	for _, reqID := range []string{"mgr-1", "gst-1", "ar-1", "ctx-1"} {
		cs.handleAgentErrorMsg(protocol.AgentMessage{
			Type:      protocol.AgentMsgError,
			RequestID: reqID,
			ErrorCode: "forbidden",
			Error:     "denied",
		})
	}
	as.mu.Lock()
	if up.manageBusy || up.gitBusy || up.arenaBusy || up.contextLoading {
		as.mu.Unlock()
		t.Fatalf("expected modal busy flags reset on AgentMsgError: %+v", up)
	}
	// Arena background stream events update arenaEntries without creating main chat bubbles.
	up.arenaEntries = []protocol.AgentArenaEntry{{AgentID: "opencode", RunID: "arena-1-opencode", Status: "running"}}
	as.conversationID = "main-conv"
	as.mu.Unlock()

	cs.handleAgentStreamEventWithMeta("arena-1-opencode", "arena-1-opencode", 1, &protocol.AgentStreamEvent{
		Kind:           protocol.AgentEventTurnDone,
		ConversationID: "arena-other-conv",
		ExitCode:       0,
	})
	as.mu.Lock()
	if up.arenaEntries[0].Status != protocol.AgentTaskStatusDone {
		as.mu.Unlock()
		t.Fatalf("expected arena entry status done, got %q", up.arenaEntries[0].Status)
	}
	if as.conversationID != "main-conv" || len(as.messages) != 0 {
		as.mu.Unlock()
		t.Fatalf("arena event polluted main chat: conv=%q msgs=%d", as.conversationID, len(as.messages))
	}
	as.mu.Unlock()

	// Starting a new chat clears any remaining queued prompts.
	cs.startNewAgentChat()
	as.mu.Lock()
	qLen := len(up.queue)
	as.mu.Unlock()
	if qLen != 0 {
		t.Fatalf("expected startNewAgentChat to clear queued prompts, got %d", qLen)
	}
}

func TestAgentSessionUpgradeControlsRenderIn12TAndN4(t *testing.T) {
	setupSettingsTestLocale(t, "en")

	for _, preset := range []string{"12t", "n4"} {
		a := newSettingsTestApp(appearanceLight)
		a.accountPrefs.ThemePreset = preset
		cs := &controllerSession{
			app:        a,
			id:         "sess-ui-" + preset,
			targetName: "DevHost",
			agent:      newSessionAgentStateForKind(protocol.SessionKindAgent),
			done:       make(chan struct{}),
		}
		as := cs.ensureAgentState()
		as.mu.Lock()
		as.ready.Store(true)
		as.catalogLoaded = true
		as.agents = []protocol.AgentDescriptor{{
			ID: "opencode", Name: "OpenCode", Kind: "opencode", Available: true, SupportsStream: true, SupportsACP: true,
		}}
		as.selectedAgentID = "opencode"
		as.currentCwd = "/repo"
		as.allowedRoots = []string{"/repo"}
		up := as.ensureCockpitLocked().ensureUpgradeLocked()
		up.canManageAgents = true
		up.arenaOpen = true
		as.mu.Unlock()

		a.session = cs
		rootView := a.sessionView
		if preset == PresetIDN4 {
			rootView = a.renderN4SessionView
		}
		tt := ui.NewTester(rootView, 1280, 800)
		if !tt.HasText("Worktree") {
			t.Fatalf("preset=%s: missing Worktree toggle in AI Agent session composer", preset)
		}
		if !tt.HasText("Multi-Agent Arena") {
			t.Fatalf("preset=%s: missing Multi-Agent Arena modal in AI Agent session", preset)
		}
	}
}

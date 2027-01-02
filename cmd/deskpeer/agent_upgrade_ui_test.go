package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestSettingsAIAgentCategoryShowsMCPCardIn12TAndN4(t *testing.T) {
	setupSettingsTestLocale(t, "en")

	for _, preset := range []string{"12t", "n4"} {
		a := newSettingsTestApp(appearanceLight)
		a.accountPrefs.ThemePreset = preset
		a.settingsCategory = settingsCatAIAgent
		a.ensureMCPSettingsState().testHomeDir = t.TempDir()
		a.ensureMCPSettingsState().testAppDataDir = t.TempDir()
		a.refreshMCPSettings()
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

func TestSettingsMCPCardGatingSortingLabelsAndUndetectedCollapseIn12TAndN4(t *testing.T) {
	setupSettingsTestLocale(t, "en")

	home := t.TempDir()
	appData := t.TempDir()
	// Seed Antigravity (~/.gemini/antigravity), Claude Desktop, and VS Code ONLY.
	// Notably ~/.gemini exists via Antigravity, so Gemini CLI must remain UNDETECTED.
	for _, dir := range []string{
		filepath.Join(home, ".gemini", "antigravity"),
		filepath.Join(home, ".gemini", "config"),
		filepath.Join(appData, "Claude"),
		filepath.Join(appData, "Code", "User"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	for _, preset := range []string{"12t", "n4"} {
		a := newSettingsTestApp(appearanceLight)
		a.accountPrefs.ThemePreset = preset
		a.settingsCategory = settingsCatAIAgent
		st := a.ensureMCPSettingsState()
		st.testHomeDir = home
		st.testAppDataDir = appData
		st.testExecutable = "/opt/deskpeer/DeskPeer"
		a.refreshMCPSettings()

		snap := a.buildBridgeMCPSettingsState()
		if len(snap.Clients) != 14 {
			t.Fatalf("preset=%s: expected 14 clients, got %d", preset, len(snap.Clients))
		}
		// Detected clients MUST sort first (Antigravity, Claude Desktop, VS Code).
		for i := 0; i < 3; i++ {
			if !snap.Clients[i].ClientPresent {
				t.Fatalf("preset=%s: expected Clients[%d] (%s) to be detected and sorted first", preset, i, snap.Clients[i].ID)
			}
		}
		for i := 3; i < len(snap.Clients); i++ {
			if snap.Clients[i].ClientPresent {
				t.Fatalf("preset=%s: unexpected detected client %s at index %d (Gemini CLI must not false-positive)", preset, snap.Clients[i].ID, i)
			}
		}

		tt := ui.NewTester(a.view, 1280, 960)
		if !tt.HasText("Antigravity") || !tt.HasText("Claude Desktop") || !tt.HasText("VS Code (Copilot MCP)") {
			t.Fatalf("preset=%s: detected MCP clients missing from primary list", preset)
		}
		// Exact text counts (avoiding substring tautology where "Install MCP + Skill" matches "Install MCP").
		// Note: each MyGo ButtonBase emits both its accessibility Label and inner Text node in tt.Texts() (2 entries/button).
		countExactText := func(texts []string, exact string) int {
			n := 0
			for _, s := range texts {
				if s == exact {
					n++
				}
			}
			return n
		}
		texts := tt.Texts()
		wantSkillEntries := countExactText(texts, "Install MCP + Skill")
		wantMCPOnlyEntries := countExactText(texts, "Install MCP")
		if wantSkillEntries == 0 || wantMCPOnlyEntries != 2*wantSkillEntries {
			t.Fatalf("preset=%s: expected 1x 'Install MCP + Skill' and 2x 'Install MCP' buttons (ratio 1:2), got skill=%d mcpOnly=%d (texts=%v)",
				preset, wantSkillEntries, wantMCPOnlyEntries, texts)
		}
		// Undetected clients (11 of 14) MUST be collapsed by default behind the toggle.
		if !tt.HasText("Show undetected clients (11)") {
			t.Fatalf("preset=%s: expected Show undetected clients (11) collapse toggle", preset)
		}
		if tt.HasText("Windsurf") || tt.HasText("Cline") {
			t.Fatalf("preset=%s: undetected clients should be collapsed by default", preset)
		}

		// Click the real UI toggle button to expand undetected clients.
		if err := tt.Click("Show undetected clients (11)"); err != nil {
			t.Fatalf("preset=%s: click Show undetected clients toggle failed: %v", preset, err)
		}
		tt = ui.NewTester(a.view, 1280, 1400)
		if !tt.HasText("Hide undetected clients (11)") || !tt.HasText("Not detected") || !tt.HasText("Gemini CLI") {
			t.Fatalf("preset=%s: expanded undetected clients missing expected labels", preset)
		}
		// Undetected rows MUST NOT add any clickable Install MCP / Install MCP + Skill buttons.
		expandedTexts := tt.Texts()
		if got := countExactText(expandedTexts, "Install MCP + Skill"); got != wantSkillEntries {
			t.Fatalf("preset=%s: undetected rows must not add Install MCP + Skill buttons, got %d want %d", preset, got, wantSkillEntries)
		}
		if got := countExactText(expandedTexts, "Install MCP"); got != wantMCPOnlyEntries {
			t.Fatalf("preset=%s: undetected rows must not add Install MCP buttons, got %d want %d", preset, got, wantMCPOnlyEntries)
		}
		// Clicking a disabled "Not detected" button must be a no-op (never creates Gemini settings.json).
		_ = tt.Click("Not detected")
		if _, err := os.Stat(filepath.Join(home, ".gemini", "settings.json")); !os.IsNotExist(err) {
			t.Fatalf("preset=%s: clicking disabled Not detected row unexpectedly created Gemini settings.json", preset)
		}
	}

	// Single-client status copy differentiates Skill-less vs Skill-capable clients,
	// and bulk install on Skill-less clients omits "+ Skill".
	waitMCPIdle := func(st *mcpSettingsState) {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			st.mu.Lock()
			busy := st.busy
			status := st.status
			st.mu.Unlock()
			if !busy && status != "" {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	skillLessHome := t.TempDir()
	skillLessAppData := t.TempDir()
	for _, dir := range []string{
		filepath.Join(skillLessAppData, "Claude"),
		filepath.Join(skillLessAppData, "Code", "User"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	aSkillLess := newSettingsTestApp(appearanceLight)
	stSL := aSkillLess.ensureMCPSettingsState()
	stSL.testHomeDir = skillLessHome
	stSL.testAppDataDir = skillLessAppData
	stSL.testExecutable = "/opt/deskpeer/DeskPeer"
	aSkillLess.refreshMCPSettings()
	aSkillLess.installMCPClientAsync("claude-desktop", true)
	waitMCPIdle(stSL)
	if snap := aSkillLess.buildBridgeMCPSettingsState(); snap.Status != "Installed DeskPeer MCP for Claude Desktop." || snap.StatusNeutral {
		t.Fatalf("unexpected single Skill-less install status: %q neutral=%v", snap.Status, snap.StatusNeutral)
	}
	aSkillLess.installAllDetectedMCPClientsAsync()
	waitMCPIdle(stSL)
	if snap := aSkillLess.buildBridgeMCPSettingsState(); snap.Status != "Installed DeskPeer MCP for 2 AI clients." || snap.StatusNeutral {
		t.Fatalf("unexpected bulk Skill-less install status: %q neutral=%v", snap.Status, snap.StatusNeutral)
	}

	// On a clean host with zero detected clients, InstallAllDetected MUST NOT create any config files
	// and reports neutral status copy.
	emptyHome := t.TempDir()
	emptyAppData := t.TempDir()
	a := newSettingsTestApp(appearanceLight)
	st := a.ensureMCPSettingsState()
	st.testHomeDir = emptyHome
	st.testAppDataDir = emptyAppData
	st.testExecutable = "/opt/deskpeer/DeskPeer"
	a.refreshMCPSettings()
	a.installAllDetectedMCPClientsAsync()
	waitMCPIdle(st)
	if snap := a.buildBridgeMCPSettingsState(); snap.Status != "No supported AI clients detected on this device." || !snap.StatusNeutral {
		t.Fatalf("unexpected clean-host bulk install status: %q neutral=%v", snap.Status, snap.StatusNeutral)
	}
	if entries, err := os.ReadDir(emptyHome); err != nil || len(entries) != 0 {
		t.Fatalf("InstallAllDetected polluted empty home dir: entries=%v err=%v", entries, err)
	}

	// Concurrent initialization of MCP and AgentCLI settings states must be race-free.
	aRace := newSettingsTestApp(appearanceLight)
	doneCh := make(chan struct{}, 2)
	go func() {
		_ = aRace.ensureMCPSettingsState()
		_ = aRace.getAgentCLISettingsState()
		doneCh <- struct{}{}
	}()
	go func() {
		_ = aRace.ensureAgentCLISettingsState()
		_ = aRace.getMCPSettingsState()
		doneCh <- struct{}{}
	}()
	<-doneCh
	<-doneCh
}

func TestSettingsWhitelistedAgentsSortsDetectedFirst(t *testing.T) {
	a := newSettingsTestApp(appearanceLight)
	st := a.ensureAgentCLISettingsLoaded()
	st.mu.Lock()
	st.detected = []agentcli.DetectedAgent{
		{ID: agentcli.KindClaude, Name: "Claude Code", Available: false, Enabled: false},
		{ID: agentcli.KindGemini, Name: "Gemini CLI", Available: false, Enabled: false},
		{ID: agentcli.KindGrok, Name: "Grok Build", Available: true, Enabled: true, BinaryPath: "/bin/grok"},
		{ID: agentcli.KindAgy, Name: "Antigravity", Available: true, Enabled: false, BinaryPath: "/bin/agy"},
		{ID: "my-custom", Name: "Custom", Custom: true, Available: false, Enabled: false},
	}
	st.mu.Unlock()

	snap := a.buildBridgeAgentCLISettingsState()
	wantOrder := []string{agentcli.KindGrok, agentcli.KindAgy, "my-custom", agentcli.KindClaude, agentcli.KindGemini}
	if len(snap.Agents) != len(wantOrder) {
		t.Fatalf("agents len = %d, want %d", len(snap.Agents), len(wantOrder))
	}
	for i, want := range wantOrder {
		if snap.Agents[i].ID != want {
			t.Fatalf("agents[%d] = %q, want %q (all=%+v)", i, snap.Agents[i].ID, want, snap.Agents)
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
	// Manual cancel (wasCancelled=true, steerPending=nil) MUST NOT auto-fire remaining queue.
	if got := cs.popNextQueuedOrSteerPromptLocked(true); got != nil {
		as.mu.Unlock()
		t.Fatalf("expected manual cancel not to pop queue, got %+v", got)
	}
	next := cs.popNextQueuedOrSteerPromptLocked(false)
	as.mu.Unlock()
	if next == nil || next.text != "follow-up step 1" {
		t.Fatalf("expected first queued prompt, got %+v", next)
	}

	// Steer cancels active run and prioritizes steering prompt even when turn ends with cancelled.
	cs.steerAgentPrompt("urgent redirect")
	as.mu.Lock()
	next = cs.popNextQueuedOrSteerPromptLocked(true)
	as.mu.Unlock()
	if next == nil || next.text != "urgent redirect" {
		t.Fatalf("expected steer prompt to preempt queue on cancelled turn, got %+v", next)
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

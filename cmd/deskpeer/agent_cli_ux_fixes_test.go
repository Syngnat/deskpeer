package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/protocol"
)

func setupAgentUXFixture(t *testing.T, preset string) (*app, *controllerSession, *[]protocol.AgentMessage) {
	t.Helper()
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	a := newSettingsTestApp(appearanceLight)
	a.accountPrefs.ThemePreset = preset

	cs := &controllerSession{
		id:         "sess-agent-ux",
		app:        a,
		targetName: "WorkMac",
		agent:      newSessionAgentStateForKind(protocol.SessionKindAgent),
	}
	var sent []protocol.AgentMessage
	cs.agent.sendFn = func(msg protocol.AgentMessage) error {
		sent = append(sent, msg)
		return nil
	}
	a.sessions = []*controllerSession{cs}
	a.session = cs

	cat := &protocol.AgentCatalog{
		DefaultAgentID: "agy",
		DefaultCwd:     "/work/proj-a",
		AllowedRoots:   []string{"/work/proj-a", "/work/proj-b"},
		CanManageRoots: true,
		Agents: []protocol.AgentDescriptor{
			{
				ID:             "agy",
				Name:           "Antigravity CLI",
				Kind:           "agy",
				Available:      true,
				SupportsStream: true,
				SupportsPty:    true,
				Modes:          []string{"accept-edits", "plan"},
				DefaultMode:    "accept-edits",
				SlashCommands: []protocol.AgentSlashCommandInfo{
					{Command: "/plan", Description: "Plan changes step by step"},
					{Command: "/compact", Description: "Compact conversation context"},
					{Command: "/boost", Description: "Deep verification mode"},
				},
			},
			{
				ID:             "codex",
				Name:           "Codex CLI",
				Kind:           "codex",
				Available:      true,
				SupportsStream: true,
				SupportsPty:    true,
			},
			{
				ID:             "claude",
				Name:           "Claude Code",
				Kind:           "claude",
				Available:      true,
				SupportsStream: true,
				SupportsPty:    true,
			},
		},
		DiscoveredWorkspaces: []protocol.AgentDiscoveredWorkspace{
			{Path: "/work/proj-codex", AgentIDs: []string{"codex"}, Allowed: false, SessionCount: 5, LastUsedAt: 2000},
			{Path: "/work/proj-a", AgentIDs: []string{"agy"}, Allowed: true, SessionCount: 4, LastUsedAt: 1900},
			{Path: "/work/proj-b", AgentIDs: []string{"agy"}, Allowed: true, SessionCount: 2, LastUsedAt: 1800},
		},
		RecentSessions: []protocol.AgentHistoryItem{
			{AgentID: "agy", Cwd: "/work/proj-a", ConversationID: "agy-cli-1", Title: "Agy CLI Session", UpdatedAt: 1797160200, Source: "native", Origin: "cli"},
			{AgentID: "agy", Cwd: "/work/proj-a", ConversationID: "agy-client-1", Title: "Agy Desktop Session", UpdatedAt: 1797160300, Source: "native", Origin: "client"},
			{AgentID: "agy", Cwd: "/work/proj-b", ConversationID: "agy-cli-b", Title: "Agy Beta Session", UpdatedAt: 1797160100, Source: "native", Origin: "cli"},
			{AgentID: "codex", Cwd: "/work/proj-a", ConversationID: "codex-1", Title: "Codex Session Should Hide", UpdatedAt: 1797160400, Source: "native", Origin: "cli"},
			{AgentID: "claude", Cwd: "/work/proj-a", ConversationID: "claude-1", Title: "Claude Session Should Hide", UpdatedAt: 1797160500, Source: "native", Origin: "cli"},
		},
	}
	cs.handleAgentCatalog(cat)
	return a, cs, &sent
}

func TestAgentComposerKeepsFocusAcrossTypingAndSlashCommands(t *testing.T) {
	for _, tc := range []struct {
		name   string
		preset string
	}{
		{name: "N4", preset: PresetIDN4},
		{name: "12T", preset: PresetID12T},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, cs, sent := setupAgentUXFixture(t, tc.preset)
			tt := ui.NewTester(a.sessionView, 1280, 820)
			tt.Frame()

			if err := tt.Click("Prompt"); err != nil {
				t.Fatalf("click Prompt: %v", err)
			}

			// 1. Plain multi-character typing must never drop focus after 1 character.
			for _, ch := range []string{"h", "e", "l", "l", "o"} {
				tt.Type(ch)
				tt.Frame()
				if !tt.Focused("Prompt") {
					t.Fatalf("Prompt lost focus after typing %q (draft=%q)", ch, cs.agentSnapshot().Draft)
				}
			}
			if got := cs.agentSnapshot().Draft; got != "hello" {
				t.Fatalf("expected plain typing draft %q, got %q (focus lost mid-typing)", "hello", got)
			}

			// Reset draft, re-focus Prompt, and test CLI slash command typing:
			// typing '/' opens the slash menu above the composer, and typing 'p','l','a','n'
			// must stay focused on the Prompt TextArea throughout!
			cs.setAgentDraft("")
			tt.Frame()
			if err := tt.Click("Prompt"); err != nil {
				t.Fatalf("re-click Prompt: %v", err)
			}
			for _, ch := range []string{"/", "p", "l", "a", "n"} {
				tt.Type(ch)
				tt.Frame()
				if !tt.Focused("Prompt") {
					t.Fatalf("Prompt lost focus after typing slash char %q (draft=%q)", ch, cs.agentSnapshot().Draft)
				}
			}
			snap := cs.agentSnapshot()
			if snap.Draft != "/plan" {
				t.Fatalf("expected slash typing draft %q, got %q (focus lost when slash menu opened)", "/plan", snap.Draft)
			}
			if !snap.Cockpit.SlashMenuOpen || len(snap.Cockpit.SlashCommands) == 0 || snap.Cockpit.SlashCommands[0].Command != "/plan" {
				t.Fatalf("expected /plan CLI command in slash menu, got open=%v cmds=%+v", snap.Cockpit.SlashMenuOpen, snap.Cockpit.SlashCommands)
			}

			// Tab completes '/plan ' without losing focus; typing args + Enter sends to CLI.
			tt.Key(0, ui.KeyTab)
			tt.Frame()
			if !tt.Focused("Prompt") {
				t.Fatal("Prompt lost focus after Tab slash completion")
			}
			for _, ch := range []string{"f", "i", "x"} {
				tt.Type(ch)
				tt.Frame()
				if !tt.Focused("Prompt") {
					t.Fatalf("Prompt lost focus after typing arg char %q", ch)
				}
			}
			if got := cs.agentSnapshot().Draft; got != "/plan fix" {
				t.Fatalf("expected draft %q after Tab completion + args, got %q", "/plan fix", got)
			}
			tt.Key(0, ui.KeyEnter)
			tt.Frame()

			foundRun := false
			for _, m := range *sent {
				if m.Type == protocol.AgentMsgRun && m.Prompt == "/plan fix" {
					foundRun = true
					break
				}
			}
			if !foundRun {
				t.Fatalf("expected AgentMsgRun with prompt '/plan fix', sent=%+v", *sent)
			}
		})
	}
}

func TestAgentViewSwitchPreservesRunningStreamAndLivePTY(t *testing.T) {
	_, cs, sent := setupAgentUXFixture(t, PresetIDN4)

	// Start an active stream turn in Chat Stream.
	if ok := cs.submitAgentDraft("analyze architecture"); !ok {
		t.Fatal("expected submitAgentDraft to start a stream run")
	}
	runID := cs.agent.activeRunID
	if runID == "" {
		t.Fatal("expected activeRunID after submit")
	}

	// Switch Chat Stream -> Raw CLI Terminal: must NOT cancel active stream run!
	cs.switchAgentViewMode(1)
	if cs.agent.activeRunID != runID {
		t.Fatalf("expected activeRunID %q preserved when switching to PTY, got %q", runID, cs.agent.activeRunID)
	}
	for _, m := range *sent {
		if m.Type == protocol.AgentMsgCancel {
			t.Fatalf("view switch must not send AgentMsgCancel: %+v", *sent)
		}
	}
	openCount := 0
	var ptyReqID string
	for _, m := range *sent {
		if m.Type == protocol.AgentMsgPtyOpen {
			openCount++
			ptyReqID = m.RequestID
		}
	}
	if openCount != 1 {
		t.Fatalf("expected exactly 1 AgentMsgPtyOpen, got %d", openCount)
	}

	// Simulate PTY ready + TUI output.
	readyWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgPtyReady, RequestID: ptyReqID, Cols: 80, Rows: 24,
	})
	cs.handleAgentMessage(readyWire)
	outWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgPtyOutput, RequestID: ptyReqID, Data: protocol.EncodeAgentPtyData([]byte("agy TUI running")),
	})
	cs.handleAgentMessage(outWire)

	// Switch Raw CLI Terminal -> Chat Stream: must NOT close PTY!
	cs.switchAgentViewMode(0)
	for _, m := range *sent {
		if m.Type == protocol.AgentMsgPtyClose {
			t.Fatalf("switching back to Chat Stream must not close PTY: %+v", *sent)
		}
	}
	snapChat := cs.agentSnapshot()
	if !snapChat.PtyAlive || !snapChat.Running {
		t.Fatalf("expected both PtyAlive and Running preserved in background, got alive=%v running=%v", snapChat.PtyAlive, snapChat.Running)
	}

	// Stream events for the running turn continue arriving cleanly.
	cs.handleAgentStreamEvent(runID, &protocol.AgentStreamEvent{
		Kind: protocol.AgentEventTextDelta,
		Text: "Still streaming!",
	})
	if got := cs.agentSnapshot().Messages[1].Text; got != "Still streaming!" {
		t.Fatalf("expected stream turn output preserved, got %q", got)
	}

	// Switch back Chat Stream -> Raw CLI Terminal: must reattach WITHOUT reopening or clearing!
	cs.switchAgentViewMode(1)
	openCount = 0
	for _, m := range *sent {
		if m.Type == protocol.AgentMsgPtyOpen {
			openCount++
		}
	}
	if openCount != 1 {
		t.Fatalf("expected reattach without second AgentMsgPtyOpen, got %d opens", openCount)
	}
	if joined := strings.Join(cs.agentSnapshot().PtyLines, "\n"); !strings.Contains(joined, "agy TUI running") {
		t.Fatalf("expected preserved PTY screen buffer, got %q", joined)
	}

	// Explicit Exit Terminal closes the PTY cleanly and returns to Chat Stream.
	cs.exitAgentPTY()
	closeCount := 0
	for _, m := range *sent {
		if m.Type == protocol.AgentMsgPtyClose {
			closeCount++
		}
	}
	if closeCount != 1 {
		t.Fatalf("expected explicit exitAgentPTY to send 1 AgentMsgPtyClose, got %d", closeCount)
	}
	if snap := cs.agentSnapshot(); snap.PtyAlive || snap.ViewMode != 0 {
		t.Fatalf("expected PtyAlive=false and ViewMode=0 after exitAgentPTY, got alive=%v mode=%d", snap.PtyAlive, snap.ViewMode)
	}
}

func TestAgentPtyTUIMouseClickWheelAndShiftSelection(t *testing.T) {
	_, cs, sent := setupAgentUXFixture(t, PresetIDN4)
	cs.switchAgentViewMode(1)
	var reqID string
	for _, m := range *sent {
		if m.Type == protocol.AgentMsgPtyOpen {
			reqID = m.RequestID
		}
	}
	readyWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgPtyReady, RequestID: reqID, Cols: 80, Rows: 24,
	})
	cs.handleAgentMessage(readyWire)

	// Enter alt-screen + SGR mouse tracking (?1049h + ?1000h + ?1006h).
	tuiBytes := []byte("\x1b[?1049h\x1b[?1000h\x1b[?1006h> Thinking (click to expand)\r\nLine 2")
	outWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgPtyOutput, RequestID: reqID, Data: protocol.EncodeAgentPtyData(tuiBytes),
	})
	cs.handleAgentMessage(outWire)

	if !cs.agentSnapshot().PtyMouseTracking {
		t.Fatal("expected PtyMouseTracking=true when TUI enabled ?1000h")
	}

	// Normal left click forwards SGR press + release to PTY.
	handledDown := cs.handleAgentPtyPointer(ui.InputEvent{Kind: ui.InputPointerDown, Button: 0, X: 28, Y: 18}, 12, 12, 13, 1.45)
	handledUp := cs.handleAgentPtyPointer(ui.InputEvent{Kind: ui.InputPointerUp, Button: 0, X: 28, Y: 18}, 12, 12, 13, 1.45)
	if !handledDown || !handledUp {
		t.Fatalf("expected TUI mouse down/up handled, got down=%v up=%v", handledDown, handledUp)
	}

	// Wheel down forwards SGR button 65.
	handledWheel := cs.handleAgentPtyPointer(ui.InputEvent{Kind: ui.InputScroll, DY: 36, X: 28, Y: 18}, 12, 12, 13, 1.45)
	if !handledWheel {
		t.Fatal("expected TUI wheel event handled")
	}

	var ptyInputs []string
	for _, m := range *sent {
		if m.Type == protocol.AgentMsgPtyInput {
			raw, _ := protocol.DecodeAgentPtyData(m.Data)
			ptyInputs = append(ptyInputs, string(raw))
		}
	}
	joined := strings.Join(ptyInputs, "")
	if !strings.Contains(joined, "\x1b[<0;") || !strings.Contains(joined, "M") || !strings.Contains(joined, "m") {
		t.Fatalf("expected SGR press+release sequences in pty_input, got %q", joined)
	}
	if !strings.Contains(joined, "\x1b[<65;") {
		t.Fatalf("expected SGR wheel-down sequence in pty_input, got %q", joined)
	}

	// Shift+Click bypasses TUI mouse tracking so user can locally select text.
	beforeCount := len(*sent)
	cs.handleAgentPtyPointer(ui.InputEvent{Kind: ui.InputPointerDown, Button: 0, Mods: ui.Shift, X: 28, Y: 18, Clicks: 2}, 12, 12, 13, 1.45)
	if len(*sent) != beforeCount {
		t.Fatal("Shift+Click must bypass PTY mouse forwarding for local selection")
	}
	if !cs.agentSnapshot().PtySelection.Active {
		t.Fatal("expected local text selection active after Shift+DoubleClick")
	}

	// Disable mouse tracking while staying in alt-screen -> wheel falls back to arrow keys.
	offWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgPtyOutput, RequestID: reqID, Data: protocol.EncodeAgentPtyData([]byte("\x1b[?1000l")),
	})
	cs.handleAgentMessage(offWire)
	beforeAltWheel := len(*sent)
	if !cs.handleAgentPtyPointer(ui.InputEvent{Kind: ui.InputScroll, DY: -36, X: 28, Y: 18}, 12, 12, 13, 1.45) {
		t.Fatal("expected alt-screen wheel-up fallback to be handled")
	}
	if len(*sent) <= beforeAltWheel {
		t.Fatal("expected alt-screen wheel-up to send Up arrow bytes")
	}
}

func TestAgentHistoryAndWorkspaceFilteringBySelectedAgent(t *testing.T) {
	for _, tc := range []struct {
		name   string
		preset string
	}{
		{name: "N4", preset: PresetIDN4},
		{name: "12T", preset: PresetID12T},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, cs, sent := setupAgentUXFixture(t, tc.preset)

			// Hide the AGY left tree sidebar when testing standalone History Drawer workspace scope isolation.
			cs.setAgentSidebarOpen(false)
			// Open History Drawer while agy + /work/proj-a is selected.
			cs.toggleAgentHistory()
			// Must request history filtered to agy.
			foundFilteredReq := false
			for _, m := range *sent {
				if m.Type == protocol.AgentMsgHistoryList && m.AgentID == "agy" {
					foundFilteredReq = true
					break
				}
			}
			if !foundFilteredReq {
				t.Fatalf("expected AgentMsgHistoryList with AgentID=agy, got %+v", *sent)
			}

			tt := ui.NewTester(a.sessionView, 1280, 820)
			tt.Frame()
			tt.Advance(250 * time.Millisecond)

			// Current workspace (/work/proj-a) + agy: shows BOTH CLI & Client agy sessions,
			// hides codex/claude, hides /work/proj-b until All workspaces is chosen.
			if !tt.HasText("Agy CLI Session") || !tt.HasText("Agy Desktop Session") {
				t.Fatalf("expected both agy CLI and Client sessions in current workspace; texts=%v", tt.Texts())
			}
			if tt.HasText("Codex Session Should Hide") || tt.HasText("Claude Session Should Hide") {
				t.Fatalf("history drawer leaked other agents' sessions when agy is selected; texts=%v", tt.Texts())
			}
			if tt.HasText("Agy Beta Session") {
				t.Fatalf("expected other workspace session hidden in Current workspace scope; texts=%v", tt.Texts())
			}

			// Filter to Client only -> hides Agy CLI Session, keeps Agy Desktop Session.
			cs.setAgentHistoryOrigin("client")
			tt.Frame()
			if tt.HasText("Agy CLI Session") || !tt.HasText("Agy Desktop Session") {
				t.Fatalf("expected Client origin filter to show only Client session; texts=%v", tt.Texts())
			}

			// Reset origin and switch to All workspaces -> reveals Agy Beta Session.
			cs.setAgentHistoryOrigin("")
			cs.setAgentHistoryScope(1)
			tt.Frame()
			if !tt.HasText("Agy Beta Session") {
				t.Fatalf("expected All workspaces scope to show Agy Beta Session; texts=%v", tt.Texts())
			}

			// Open Workspace Picker -> agy workspaces prioritized ahead of other agents.
			cs.toggleAgentDirPicker()
			tt.Frame()
			tt.Advance(250 * time.Millisecond)
			if !tt.HasText("Discovered Agent Workspaces") || !tt.HasText("Other Agent Workspaces") {
				t.Fatalf("expected workspace picker to separate current agent vs other agents' workspaces; texts=%v", tt.Texts())
			}
		})
	}
}

func TestAgentProjectSidebarIsolatesSelectedAgentWorkspaces(t *testing.T) {
	for _, tc := range []struct {
		name   string
		preset string
	}{
		{name: "N4", preset: PresetIDN4},
		{name: "12T", preset: PresetID12T},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, cs, _ := setupAgentUXFixture(t, tc.preset)
			tt := ui.NewTester(a.sessionView, 1280, 820)
			tt.Frame()
			tt.Advance(250 * time.Millisecond)

			if !tt.HasText("proj-a") || !tt.HasText("proj-b") {
				t.Fatalf("%s: expected agy workspaces in sidebar, texts=%v", tc.name, tt.Texts())
			}
			if tt.HasText("proj-codex") {
				t.Fatalf("%s: codex-only workspace leaked into agy sidebar, texts=%v", tc.name, tt.Texts())
			}

			cs.selectAgent("codex")
			tt.Frame()
			tt.Advance(250 * time.Millisecond)
			if !tt.HasText("proj-codex") || !tt.HasText("proj-a") {
				t.Fatalf("%s: expected codex workspace + codex session workspace, texts=%v", tc.name, tt.Texts())
			}
			if tt.HasText("proj-b") {
				t.Fatalf("%s: agy-only workspace leaked into codex sidebar, texts=%v", tc.name, tt.Texts())
			}
		})
	}
}

func TestAgentSidebarArchiveAndEmptyWorkspaceFilters(t *testing.T) {
	for _, tc := range []struct {
		name   string
		preset string
	}{
		{name: "N4", preset: PresetIDN4},
		{name: "12T", preset: PresetID12T},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, cs, sent := setupAgentUXFixture(t, tc.preset)
			prefsPath := filepath.Join(t.TempDir(), "ui-prefs.json")
			t.Setenv("DESKPEER_UI_PREFS_PATH", prefsPath)
			a.localPrefs = loadLocalPrefs()

			cs.agent.mu.Lock()
			cs.agent.discoveredWorkspaces = append(cs.agent.discoveredWorkspaces, protocol.AgentDiscoveredWorkspace{
				Path: "/work/proj-empty", AgentIDs: []string{"agy"}, Allowed: true, SessionCount: 0,
			})
			cs.agent.recentSessions = append(cs.agent.recentSessions, protocol.AgentHistoryItem{
				AgentID: "agy", Cwd: "/work/proj-old", ConversationID: "agy-arch-1",
				Title: "Agy Archived Session", UpdatedAt: 1797160000,
				Source: "native", Origin: "cli", Archived: true,
			})
			cs.agent.mu.Unlock()

			tt := ui.NewTester(a.sessionView, 1280, 820)
			tt.Frame()
			tt.Advance(250 * time.Millisecond)
			if tt.HasText("proj-empty") {
				t.Fatalf("%s: zero-session workspace should be hidden by default (SidebarHideEmpty=true), texts=%v", tc.name, tt.Texts())
			}
			if !tt.HasText("proj-a") {
				t.Fatalf("%s: CurrentCwd / workspace with sessions must remain visible by default, texts=%v", tc.name, tt.Texts())
			}
			if tt.HasText("Agy Archived Session") {
				t.Fatalf("%s: archived session should be hidden in Active mode, texts=%v", tc.name, tt.Texts())
			}
			if !tt.HasText("Active") || !tt.HasText("Archived") || !tt.HasText("All") {
				t.Fatalf("%s: archive filter controls missing, texts=%v", tc.name, tt.Texts())
			}

			// User explicitly toggles Show Empty ON -> persists HideEmpty=false, HideEmptyInit=true.
			cs.setAgentSidebarShowEmpty(true)
			tt.Frame()
			tt.Advance(100 * time.Millisecond)
			if !tt.HasText("proj-empty") {
				t.Fatalf("%s: empty workspace should appear after toggling Show Empty, texts=%v", tc.name, tt.Texts())
			}
			if reloaded := loadLocalPrefsFromPath(prefsPath); reloaded.AgentSidebarHideEmpty || !reloaded.AgentSidebarHideEmptyInit {
				t.Fatalf("%s: explicit show-empty toggle was not persisted: %+v", tc.name, reloaded)
			}

			cs.setAgentSidebarShowEmpty(false)
			tt.Frame()
			tt.Advance(100 * time.Millisecond)
			if tt.HasText("proj-empty") {
				t.Fatalf("%s: empty workspace still visible after toggling Hide Empty, texts=%v", tc.name, tt.Texts())
			}
			if !tt.HasText("proj-a") {
				t.Fatalf("%s: workspace with sessions disappeared after Hide Empty, texts=%v", tc.name, tt.Texts())
			}
			if reloaded := loadLocalPrefsFromPath(prefsPath); !reloaded.AgentSidebarHideEmpty || !reloaded.AgentSidebarHideEmptyInit {
				t.Fatalf("%s: empty-workspace filter was not persisted: %+v", tc.name, reloaded)
			}

			sentBefore := len(*sent)
			cs.setAgentArchiveFilter("archived")
			foundArchivedReq := false
			for _, m := range (*sent)[sentBefore:] {
				if m.Type == protocol.AgentMsgHistoryList && m.AgentID == "agy" {
					foundArchivedReq = true
					break
				}
			}
			if !foundArchivedReq {
				t.Fatalf("%s: switching to Archived should fetch full history, sent=%+v", tc.name, *sent)
			}
			if reloaded := loadLocalPrefsFromPath(prefsPath); reloaded.AgentSidebarArchiveFilter != "archived" {
				t.Fatalf("%s: archive filter was not persisted: %+v", tc.name, reloaded)
			}
			tt.Frame()
			tt.Advance(100 * time.Millisecond)
			if !tt.HasText("Agy Archived Session") {
				t.Fatalf("%s: archived session missing in Archived mode, texts=%v", tc.name, tt.Texts())
			}
			if tt.HasText("Agy CLI Session") || tt.HasText("proj-empty") {
				t.Fatalf("%s: Archived mode leaked active sessions or discovered-empty workspace, texts=%v", tc.name, tt.Texts())
			}

			cs.setAgentArchiveFilter("all")
			cs.setAgentSidebarShowEmpty(true)
			tt.Frame()
			tt.Advance(100 * time.Millisecond)
			if !tt.HasText("Agy Archived Session") || !tt.HasText("Agy CLI Session") || !tt.HasText("proj-empty") {
				t.Fatalf("%s: All mode with Show Empty should display active, archived, and empty workspace, texts=%v", tc.name, tt.Texts())
			}

			cs.setAgentArchiveFilter("archived")
			cs.setAgentSidebarOpen(false)
			cs.setAgentHistoryScope(1)
			cs.toggleAgentHistory()
			tt.Frame()
			tt.Advance(250 * time.Millisecond)
			if !tt.HasText("Agy Archived Session") || tt.HasText("Agy CLI Session") {
				t.Fatalf("%s: history drawer archive filter mismatch, texts=%v", tc.name, tt.Texts())
			}
			if got := cs.agentSnapshot(); got.ArchiveFilter != "archived" {
				t.Fatalf("%s: snapshot ArchiveFilter = %q, want archived", tc.name, got.ArchiveFilter)
			}
		})
	}
}

func TestAgentHistoryIgnoresLateResponseAfterPendingRequestCompletes(t *testing.T) {
	_, cs, sent := setupAgentUXFixture(t, PresetIDN4)
	cs.requestAgentHistoryForCurrent()
	reqID := ""
	for i := len(*sent) - 1; i >= 0; i-- {
		if (*sent)[i].Type == protocol.AgentMsgHistoryList {
			reqID = (*sent)[i].RequestID
			break
		}
	}
	if reqID == "" {
		t.Fatalf("expected a history_list request, sent=%+v", *sent)
	}

	freshWire, err := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:      protocol.AgentMsgHistory,
		RequestID: reqID,
		AgentID:   "agy",
		Sessions: []protocol.AgentHistoryItem{{
			AgentID:        "agy",
			Cwd:            "/work/proj-a",
			ConversationID: "fresh-agy",
			Title:          "Fresh Agy",
			UpdatedAt:      1797160500,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	cs.handleAgentMessage(freshWire)

	staleWire, err := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:      protocol.AgentMsgHistory,
		RequestID: "stale-history-req",
		AgentID:   "codex",
		Sessions: []protocol.AgentHistoryItem{{
			AgentID:        "codex",
			Cwd:            "/work/proj-a",
			ConversationID: "stale-codex",
			Title:          "Stale Codex",
			UpdatedAt:      1797160600,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	cs.handleAgentMessage(staleWire)

	foundFresh, foundStale := false, false
	for _, item := range cs.agentSnapshot().RecentSessions {
		if item.ConversationID == "fresh-agy" {
			foundFresh = true
		}
		if item.ConversationID == "stale-codex" {
			foundStale = true
		}
	}
	if !foundFresh || foundStale {
		t.Fatalf("late history response was not ignored: fresh=%v stale=%v sessions=%+v", foundFresh, foundStale, cs.agentSnapshot().RecentSessions)
	}
}

func TestAgentSelectHistoryLoadsTranscriptAndRestoresMessagesInN4And12T(t *testing.T) {
	for _, tc := range []struct {
		name   string
		preset string
	}{
		{name: "N4", preset: PresetIDN4},
		{name: "12T", preset: PresetID12T},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, cs, sent := setupAgentUXFixture(t, tc.preset)

			cs.selectAgentHistoryFor("agy", "agy-cli-1")

			var loadReq *protocol.AgentMessage
			for i := range *sent {
				if (*sent)[i].Type == protocol.AgentMsgHistoryLoad {
					loadReq = &(*sent)[i]
				}
			}
			if loadReq == nil || loadReq.ConversationID != "agy-cli-1" || loadReq.AgentID != "agy" {
				t.Fatalf("expected AgentMsgHistoryLoad for agy-cli-1, got sent=%+v", *sent)
			}

			// Stale response for a different request_id must be ignored.
			staleWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
				Type:           protocol.AgentMsgHistoryMessages,
				RequestID:      "wrong-req-id",
				AgentID:        "agy",
				ConversationID: "agy-cli-1",
				Messages: []protocol.AgentHistoryMessage{
					{Role: "user", Text: "stale message should not appear"},
				},
			})
			cs.handleAgentMessage(staleWire)
			if len(cs.agentSnapshot().Messages) != 0 {
				t.Fatalf("expected stale history_messages to be ignored, got %+v", cs.agentSnapshot().Messages)
			}

			// Matching history_messages restores user & assistant turns with thinking and tools.
			okWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
				Type:           protocol.AgentMsgHistoryMessages,
				RequestID:      loadReq.RequestID,
				AgentID:        "agy",
				ConversationID: "agy-cli-1",
				HasMore:        true,
				TotalMessages:  10,
				Messages: []protocol.AgentHistoryMessage{
					{Role: "user", Text: "Pull code and install DeskPeer"},
					{
						Role:     "assistant",
						Text:     "DeskPeer is updated and installed.",
						Thinking: "Checked git status first.",
						Model:    "gemini-4",
						Tools:    []protocol.AgentHistoryToolItem{{Name: "run_command", Summary: "git pull", Status: "success"}},
					},
				},
			})
			cs.handleAgentMessage(okWire)

			snap := cs.agentSnapshot()
			if len(snap.Messages) != 2 {
				t.Fatalf("expected 2 restored chat messages, got %d: %+v", len(snap.Messages), snap.Messages)
			}
			if snap.Messages[0].Role != "user" || snap.Messages[0].Text != "Pull code and install DeskPeer" {
				t.Fatalf("unexpected restored user message: %+v", snap.Messages[0])
			}
			if snap.Messages[1].Role != "assistant" || snap.Messages[1].Text != "DeskPeer is updated and installed." || len(snap.Messages[1].Tools) != 1 {
				t.Fatalf("unexpected restored assistant message: %+v", snap.Messages[1])
			}

			tt := ui.NewTester(a.sessionView, 1280, 820)
			tt.Frame()
			if !tt.HasText("Pull code and install DeskPeer") || !tt.HasText("DeskPeer is updated and installed.") {
				t.Fatalf("expected restored history messages rendered in %s chat view; texts=%v", tc.name, tt.Texts())
			}
		})
	}
}

func TestAgentSwitchToPTYRestartsWhenConversationIDBecomesNonEmpty(t *testing.T) {
	_, cs, sent := setupAgentUXFixture(t, PresetIDN4)

	// Open an initial blank PTY (ptyConversationID == "").
	cs.switchAgentViewMode(1)
	var firstOpenReq string
	for _, m := range *sent {
		if m.Type == protocol.AgentMsgPtyOpen {
			firstOpenReq = m.RequestID
		}
	}
	readyWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgPtyReady, RequestID: firstOpenReq, Cols: 80, Rows: 24,
	})
	cs.handleAgentMessage(readyWire)

	// Switch to Chat Stream and receive a real conversation ID from a run.
	cs.switchAgentViewMode(0)
	cs.agent.mu.Lock()
	cs.agent.conversationID = "conv-after-chat-turn"
	cs.agent.mu.Unlock()

	// Switching back to PTY must NOT reuse the blank PTY; it must reopen with conversationID!
	cs.switchAgentViewMode(1)
	var opens []protocol.AgentMessage
	for _, m := range *sent {
		if m.Type == protocol.AgentMsgPtyOpen {
			opens = append(opens, m)
		}
	}
	if len(opens) != 2 {
		t.Fatalf("expected 2 AgentMsgPtyOpen calls after conversationID changed from blank to non-empty, got %d", len(opens))
	}
	if opens[1].ConversationID != "conv-after-chat-turn" {
		t.Fatalf("expected second pty_open to carry conversationID=%q, got %q", "conv-after-chat-turn", opens[1].ConversationID)
	}
}

func TestAgentModelAndReasoningEffortSelectionSendsInRunAndPTYAcrossN4And12T(t *testing.T) {
	a, cs, sent := setupAgentUXFixture(t, PresetIDN4)
	cs.handleAgentCatalog(&protocol.AgentCatalog{
		DefaultAgentID: "codex",
		DefaultCwd:     "/repo/deskpeer",
		AllowedRoots:   []string{"/repo/deskpeer"},
		Agents: []protocol.AgentDescriptor{
			{
				ID:               "codex",
				Name:             "Codex CLI",
				Kind:             "codex",
				Available:        true,
				SupportsStream:   true,
				SupportsPty:      true,
				Modes:            []string{"workspace-write", "read-only"},
				DefaultMode:      "workspace-write",
				DefaultModel:     "gpt-5.4",
				ReasoningEfforts: []string{"low", "medium", "high", "xhigh"},
				DefaultEffort:    "medium",
				Models: []protocol.AgentModelOption{
					{
						ID:               "gpt-5.4",
						Label:            "GPT-5.4",
						Description:      "Flagship coding model",
						SupportedEfforts: []string{"low", "medium", "high", "xhigh"},
						DefaultEffort:    "medium",
					},
					{
						ID:               "gpt-5.4-mini",
						Label:            "GPT-5.4 Mini",
						SupportedEfforts: []string{"low", "medium"},
						DefaultEffort:    "low",
					},
				},
			},
			{
				ID:               "agy",
				Name:             "Antigravity CLI",
				Kind:             "agy",
				Available:        true,
				SupportsStream:   true,
				SupportsPty:      true,
				DefaultModel:     "gemini-4-neon",
				ReasoningEfforts: []string{"low", "medium", "high", "xhigh"},
				DefaultEffort:    "high",
				Models: []protocol.AgentModelOption{
					{
						ID:               "gemini-4-neon",
						Label:            "Gemini 4 Neon",
						SupportedEfforts: []string{"low", "medium", "high", "xhigh"},
						DefaultEffort:    "high",
					},
				},
			},
		},
	})

	// Select codex, then pick model + xhigh effort, then switch to GPT-5.4 Mini which only supports low/medium -> effort clamps.
	cs.selectAgent("codex")
	cs.selectAgentModel("gpt-5.4")
	cs.selectAgentEffort("xhigh")
	snap := cs.agentSnapshot()
	if snap.SelectedModel != "gpt-5.4" || snap.SelectedEffort != "xhigh" {
		t.Fatalf("codex selection = (%q, %q), want (gpt-5.4, xhigh)", snap.SelectedModel, snap.SelectedEffort)
	}

	// Send prompt -> AgentMsgRun must carry model & reasoning_effort.
	if !cs.submitAgentDraft("inspect model flag") {
		t.Fatal("submitAgentDraft returned false")
	}
	var lastRun *protocol.AgentMessage
	for i := range *sent {
		if (*sent)[i].Type == protocol.AgentMsgRun {
			lastRun = &(*sent)[i]
		}
	}
	if lastRun == nil || lastRun.Model != "gpt-5.4" || lastRun.ReasoningEffort != "xhigh" {
		t.Fatalf("expected AgentMsgRun with model=gpt-5.4 reasoning_effort=xhigh, got %+v", lastRun)
	}

	// Switch to PTY -> AgentMsgPtyOpen must carry model & reasoning_effort.
	cs.switchAgentViewMode(1)
	var lastOpen *protocol.AgentMessage
	for i := range *sent {
		if (*sent)[i].Type == protocol.AgentMsgPtyOpen {
			lastOpen = &(*sent)[i]
		}
	}
	if lastOpen == nil || lastOpen.Model != "gpt-5.4" || lastOpen.ReasoningEffort != "xhigh" {
		t.Fatalf("expected AgentMsgPtyOpen with model=gpt-5.4 reasoning_effort=xhigh, got %+v", lastOpen)
	}

	// Switching to a model with narrower SupportedEfforts resets unsupported xhigh effort.
	cs.selectAgentModel("gpt-5.4-mini")
	snap = cs.agentSnapshot()
	if snap.SelectedModel != "gpt-5.4-mini" || snap.SelectedEffort != "" {
		t.Fatalf("expected effort clamped to default when switching to gpt-5.4-mini, got (%q, %q)", snap.SelectedModel, snap.SelectedEffort)
	}

	// Switching to agy isolates model/effort per agent; switching back restores codex choice.
	cs.selectAgent("agy")
	snap = cs.agentSnapshot()
	if snap.SelectedModel != "" || snap.SelectedEffort != "" {
		t.Fatalf("expected clean per-agent state for agy, got (%q, %q)", snap.SelectedModel, snap.SelectedEffort)
	}
	cs.selectAgent("codex")
	snap = cs.agentSnapshot()
	if snap.SelectedModel != "gpt-5.4-mini" {
		t.Fatalf("expected codex model preserved across agent switch, got %q", snap.SelectedModel)
	}

	// Verify N4 & 12T render model/effort chips and inline pickers without panic.
	cs.switchAgentViewMode(0)
	cs.agent.mu.Lock()
	cs.agent.activeRunID = ""
	cs.agent.mu.Unlock()
	for _, tc := range []struct {
		name   string
		preset string
	}{
		{name: "N4", preset: PresetIDN4},
		{name: "12T", preset: PresetID12T},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a.accountPrefs.ThemePreset = tc.preset
			tt := ui.NewTester(a.sessionView, 1280, 820)
			cs.toggleAgentModelPicker()
			tt.Frame()
			if !tt.HasText("GPT-5.4 Mini") || !tt.HasText("Agent Default") {
				t.Fatalf("%s: expected model picker rows visible, texts=%v", tc.name, tt.Texts())
			}
			cs.toggleAgentEffortPicker()
			tt.Frame()
			if !tt.HasText("Reasoning effort") || !tt.HasText("Medium") {
				t.Fatalf("%s: expected effort picker visible, texts=%v", tc.name, tt.Texts())
			}
			cs.dismissAgentComposerMenus()
		})
	}
}

func TestAgentAGYLeftSidebarTreeInN4And12T(t *testing.T) {
	for _, tc := range []struct {
		name   string
		preset string
	}{
		{name: "N4", preset: PresetIDN4},
		{name: "12T", preset: PresetID12T},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, cs, sent := setupAgentUXFixture(t, tc.preset)
			tt := ui.NewTester(a.sessionView, 1280, 820)
			tt.Frame()

			// Left Projects -> Sessions tree is open by default and displays both proj-a and proj-b with their agy sessions.
			for _, want := range []string{"New Conversation", "Projects", "proj-a", "proj-b", "Agy CLI Session", "Agy Beta Session"} {
				if !tt.HasText(want) {
					t.Fatalf("%s: AGY sidebar missing %q; texts=%v", tc.name, want, tt.Texts())
				}
			}
			// Sessions from other agents (codex/claude) must remain isolated.
			if tt.HasText("Codex Session Should Hide") || tt.HasText("Claude Session Should Hide") {
				t.Fatalf("%s: AGY sidebar leaked non-selected agent sessions", tc.name)
			}

			// Starting a new chat directly in proj-b switches currentCwd and clears conversation.
			cs.startNewAgentChatInWorkspace("/work/proj-b")
			snap := cs.agentSnapshot()
			if snap.CurrentCwd != "/work/proj-b" || snap.ConversationID != "" {
				t.Fatalf("%s: expected fresh chat in /work/proj-b, got cwd=%q conv=%q", tc.name, snap.CurrentCwd, snap.ConversationID)
			}

			// Inline add-root in sidebar sends AgentMsgAddRoot.
			cs.toggleAgentSidebarAddRoot()
			cs.setAgentRemoteRootDraft("/work/proj-new")
			cs.authorizeAgentRoot("/work/proj-new")
			var sawAddRoot bool
			for _, m := range *sent {
				if m.Type == protocol.AgentMsgAddRoot && m.Cwd == "/work/proj-new" {
					sawAddRoot = true
				}
			}
			if !sawAddRoot {
				t.Fatalf("%s: expected AgentMsgAddRoot for /work/proj-new, sent=%+v", tc.name, *sent)
			}

			// Collapsing sidebar hides the Projects tree cleanly.
			cs.toggleAgentSidebar()
			tt.Frame()
			if tt.HasText("New Conversation") {
				t.Fatalf("%s: expected sidebar collapsed after toggle", tc.name)
			}
		})
	}
}

func TestAgentSidebarDraggableWidthAndPersistence(t *testing.T) {
	// 1. Default & clamping contract.
	if got := uibridge.ClampAgentSidebarWidth(0); got != uibridge.DefaultAgentSidebarWidth {
		t.Fatalf("ClampAgentSidebarWidth(0) = %v, want %v", got, uibridge.DefaultAgentSidebarWidth)
	}
	if got := uibridge.ClampAgentSidebarWidth(120); got != uibridge.MinAgentSidebarWidth {
		t.Fatalf("ClampAgentSidebarWidth(120) = %v, want %v", got, uibridge.MinAgentSidebarWidth)
	}
	if got := uibridge.ClampAgentSidebarWidth(900); got != uibridge.MaxAgentSidebarWidth {
		t.Fatalf("ClampAgentSidebarWidth(900) = %v, want %v", got, uibridge.MaxAgentSidebarWidth)
	}
	if got := uibridge.ClampAgentSidebarWidth(389.6); got != 390 {
		t.Fatalf("ClampAgentSidebarWidth(389.6) = %v, want 390", got)
	}

	for _, tc := range []struct {
		name   string
		preset string
	}{
		{name: "N4", preset: PresetIDN4},
		{name: "12T", preset: PresetID12T},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, cs, _ := setupAgentUXFixture(t, tc.preset)
			prefsPath := filepath.Join(t.TempDir(), "ui-prefs.json")
			t.Setenv("DESKPEER_UI_PREFS_PATH", prefsPath)
			a.localPrefs = loadLocalPrefs()

			if got := cs.agentSnapshot().SidebarWidth; got != uibridge.DefaultAgentSidebarWidth {
				t.Fatalf("%s: initial SidebarWidth = %v, want %v", tc.name, got, uibridge.DefaultAgentSidebarWidth)
			}

			tt := ui.NewTester(a.sessionView, 1280, 820)
			tt.Frame()

			splitter, ok := tt.AccessByRole(ui.RoleSplitter, "")
			if !ok {
				t.Fatalf("%s: expected RoleSplitter divider for draggable sidebar", tc.name)
			}
			cx := splitter.Bounds.X + splitter.Bounds.W/2
			cy := splitter.Bounds.Y + splitter.Bounds.H/2

			// Drag divider +90 DIPs to the right.
			tt.Move(cx, cy)
			tt.Press(cx, cy)
			tt.Move(cx+90, cy)
			tt.Release(cx+90, cy)
			tt.Frame()

			gotWidth := cs.agentSnapshot().SidebarWidth
			if gotWidth < uibridge.DefaultAgentSidebarWidth+60 {
				t.Fatalf("%s: expected sidebar width to grow after dragging +90 DIPs, got %v (default %v)", tc.name, gotWidth, uibridge.DefaultAgentSidebarWidth)
			}

			// Flush pending debounced save (also triggered on session close / shutdown) and reload prefs.
			a.flushPendingSidebarWidth()
			reloaded := loadLocalPrefsFromPath(prefsPath)
			if float32(reloaded.AgentSidebarWidth) != gotWidth {
				t.Fatalf("%s: persisted AgentSidebarWidth = %d, want %v", tc.name, reloaded.AgentSidebarWidth, gotWidth)
			}

			// A brand-new app & session restores the persisted width automatically.
			a2 := newSettingsTestApp(appearanceLight)
			a2.localPrefs = reloaded
			cs2 := &controllerSession{
				id:    "sess-agent-restored",
				app:   a2,
				agent: newSessionAgentStateForKind(protocol.SessionKindAgent),
			}
			if restored := cs2.agentSnapshot().SidebarWidth; restored != gotWidth {
				t.Fatalf("%s: restored session SidebarWidth = %v, want %v", tc.name, restored, gotWidth)
			}

			// Dragging beyond bounds clamps cleanly.
			cs.setAgentSidebarWidthWithMode(999, true)
			if clamped := cs.agentSnapshot().SidebarWidth; clamped != uibridge.MaxAgentSidebarWidth {
				t.Fatalf("%s: expected max clamped width %v, got %v", tc.name, uibridge.MaxAgentSidebarWidth, clamped)
			}
			cs.setAgentSidebarWidthWithMode(80, true)
			if clamped := cs.agentSnapshot().SidebarWidth; clamped != uibridge.MinAgentSidebarWidth {
				t.Fatalf("%s: expected min clamped width %v, got %v", tc.name, uibridge.MinAgentSidebarWidth, clamped)
			}
		})
	}
}

func TestAgentAGYOverviewTimelineAndModelMenu(t *testing.T) {
	for _, tc := range []struct {
		name   string
		preset string
	}{
		{name: "N4", preset: PresetIDN4},
		{name: "12T", preset: PresetID12T},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, cs, _ := setupAgentUXFixture(t, tc.preset)

			// Populate catalog models + reasoning efforts + 2 conversation turns.
			cs.agent.mu.Lock()
			for i := range cs.agent.agents {
				if cs.agent.agents[i].ID == "agy" {
					cs.agent.agents[i].DefaultModel = "gemini-4-neon"
					cs.agent.agents[i].DefaultEffort = "high"
					cs.agent.agents[i].ReasoningEfforts = []string{"low", "medium", "high", "xhigh"}
					cs.agent.agents[i].Models = []protocol.AgentModelOption{
						{
							ID:               "gemini-4-neon",
							Label:            "Gemini 4 Neon",
							SupportedEfforts: []string{"low", "medium", "high", "xhigh"},
							DefaultEffort:    "high",
						},
						{
							ID:               "claude-opus-5",
							Label:            "Claude Opus 5",
							SupportedEfforts: []string{"low", "medium", "high"},
							DefaultEffort:    "medium",
						},
					}
				}
			}
			cs.agent.mu.Unlock()

			// 0. Empty Chat Stream omits redundant welcome hero ("Quick prompts") and jumping StatusBanner;
			// project tree sorts active tasks first, then CurrentCwd, then most recent UpdatedAt.
			groupsA := uibridge.BuildAgentProjectTree("agy", "/work/proj-a",
				[]uibridge.AgentDiscoveredWorkspaceOption{
					{Path: "/work/proj-a", AgentIDs: []string{"agy"}, Allowed: true, LastUsedAt: 1000, SessionCount: 1},
					{Path: "/work/proj-b", AgentIDs: []string{"agy"}, Allowed: true, LastUsedAt: 2000, SessionCount: 2},
				},
				[]string{"/work/proj-a", "/work/proj-b"},
				[]uibridge.AgentHistoryOption{
					{AgentID: "agy", Cwd: "/work/proj-a", ConversationID: "ca", Title: "Old A", UpdatedAt: 1000},
					{AgentID: "agy", Cwd: "/work/proj-b", ConversationID: "cb", Title: "New B", UpdatedAt: 2000},
				}, "", "")
			groupsB := uibridge.BuildAgentProjectTree("agy", "/work/proj-b",
				[]uibridge.AgentDiscoveredWorkspaceOption{
					{Path: "/work/proj-a", AgentIDs: []string{"agy"}, Allowed: true, LastUsedAt: 1000, SessionCount: 1},
					{Path: "/work/proj-b", AgentIDs: []string{"agy"}, Allowed: true, LastUsedAt: 2000, SessionCount: 2},
				},
				[]string{"/work/proj-a", "/work/proj-b"},
				[]uibridge.AgentHistoryOption{
					{AgentID: "agy", Cwd: "/work/proj-a", ConversationID: "ca", Title: "Old A", UpdatedAt: 1000},
					{AgentID: "agy", Cwd: "/work/proj-b", ConversationID: "cb", Title: "New B", UpdatedAt: 2000},
				}, "", "")
			groupsActiveB := uibridge.BuildAgentProjectTree("agy", "/work/proj-a",
				[]uibridge.AgentDiscoveredWorkspaceOption{
					{Path: "/work/proj-a", AgentIDs: []string{"agy"}, Allowed: true, LastUsedAt: 1000, SessionCount: 1},
					{Path: "/work/proj-b", AgentIDs: []string{"agy"}, Allowed: true, LastUsedAt: 2000, SessionCount: 2},
				},
				[]string{"/work/proj-a", "/work/proj-b"},
				[]uibridge.AgentHistoryOption{
					{AgentID: "agy", Cwd: "/work/proj-a", ConversationID: "ca", Title: "Old A", UpdatedAt: 1000},
					{AgentID: "agy", Cwd: "/work/proj-b", ConversationID: "cb", Title: "New B", UpdatedAt: 2000},
				}, "", "", uibridge.AgentProjectTreeOptions{ActiveCwds: []string{"/work/proj-b"}})
			if len(groupsA) != 2 || len(groupsB) != 2 || groupsA[0].Path != "/work/proj-a" || groupsB[0].Path != "/work/proj-b" || groupsActiveB[0].Path != "/work/proj-b" {
				t.Fatalf("%s: sidebar project tree priority order (active > CurrentCwd > UpdatedAt) failed: A=%+v B=%+v ActiveB=%+v", tc.name, groupsA, groupsB, groupsActiveB)
			}

			// Fallback model catalog populates AGY models & efforts even when an older host omits Models.
			fallbackModels := uibridge.EffectiveAgentModels(uibridge.AgentOption{ID: "agy", Kind: "agy"})
			if len(fallbackModels) < 4 || fallbackModels[0].ID != "gemini-4-neon" || len(fallbackModels[0].SupportedEfforts) < 3 {
				t.Fatalf("%s: expected built-in AGY fallback models with efforts, got %+v", tc.name, fallbackModels)
			}

			cs.agent.mu.Lock()
			cs.agent.messages = nil
			cs.agent.statusBanner = "Resuming session: Prev Chat"
			cs.agent.mu.Unlock()

			tt := ui.NewTester(a.sessionView, 1400, 860)
			tt.Frame()
			if tt.HasText("Quick prompts") {
				t.Fatalf("%s: empty Chat Stream must not render redundant welcome hero card", tc.name)
			}
			if tt.HasText("Resuming session: Prev Chat") {
				t.Fatalf("%s: Chat Stream must not render jumping StatusBanner strip", tc.name)
			}
			if tt.HasText("Safety") {
				t.Fatalf("%s: Overview panel must not render duplicate Safety/Approval selector", tc.name)
			}

			cs.agent.mu.Lock()
			cs.agent.statusBanner = ""
			cs.agent.messages = []*agentChatMessage{
				{id: "u1", role: "user", text: "First turn question"},
				{id: "a1", role: "assistant", text: "First turn answer"},
				{id: "u2", role: "user", text: "Second turn question"},
				{id: "a2", role: "assistant", text: "Second turn answer"},
			}
			ck := cs.agent.ensureCockpitLocked()
			ck.tasks = []protocol.AgentTaskSummary{
				{TaskID: "t1", Title: "Task One", Status: "running"},
				{TaskID: "t2", Title: "Task Two", Status: "done"},
				{TaskID: "t3", Title: "Task Three", Status: "done"},
				{TaskID: "t4", Title: "Task Four", Status: "done"},
				{TaskID: "t5", Title: "Task Five", Status: "done"},
			}
			cs.agent.mu.Unlock()
			tt.Frame()

			// 0. Chat Stream top bar omits redundant History & New Chat buttons (left sidebar already has them).
			if _, ok := tt.AccessByRole(ui.RoleButton, "History"); ok {
				t.Fatalf("%s: Chat Stream top bar should not render duplicate History button", tc.name)
			}
			if _, ok := tt.AccessByRole(ui.RoleButton, "New Chat"); ok {
				t.Fatalf("%s: Chat Stream top bar should not render duplicate New Chat button", tc.name)
			}
			if !tt.HasText("New Conversation") {
				t.Fatalf("%s: left sidebar must still expose New Conversation; texts=%v", tc.name, tt.Texts())
			}

			// 1. Right-hand AGY Overview panel is visible by default with Review / Collaborate / Background Tasks.
			for _, want := range []string{"Overview", "Review", "Collaborate", "Cross-Review", "Handoff", "Background Tasks", "Task One", "See all"} {
				if !tt.HasText(want) {
					t.Fatalf("%s: Overview panel missing %q; texts=%v", tc.name, want, tt.Texts())
				}
			}
			if tt.HasText("Task Five") {
				t.Fatalf("%s: expected 5th task hidden until See all clicked", tc.name)
			}

			// Clicking Review / Handoff / Task / See all expands INLINE inside Overview without popping side drawers.
			if err := tt.Click("Review"); err != nil {
				t.Fatalf("%s: click Review failed: %v", tc.name, err)
			}
			tt.Frame()
			if cs.agentSnapshot().Cockpit.Diff.Open {
				t.Fatalf("%s: clicking Review in Overview must expand inline, not open Diff side drawer", tc.name)
			}
			if err := tt.Click("Handoff"); err != nil {
				t.Fatalf("%s: click Handoff failed: %v", tc.name, err)
			}
			tt.Frame()
			if cs.agentSnapshot().Cockpit.HandoffOpen {
				t.Fatalf("%s: clicking Handoff in Overview must expand inline, not open Handoff modal", tc.name)
			}
			if err := tt.Click("See all"); err != nil {
				t.Fatalf("%s: click See all failed: %v", tc.name, err)
			}
			tt.Frame()
			if cs.agentSnapshot().Cockpit.TasksOpen {
				t.Fatalf("%s: clicking See all in Overview must expand inline, not open Tasks side drawer", tc.name)
			}
			if !tt.HasText("Task Five") {
				t.Fatalf("%s: expected Task Five visible inline after See all; texts=%v", tc.name, tt.Texts())
			}
			// Collapsing Collaborate hides Cross-Review inline.
			if err := tt.Click("Collaborate"); err != nil {
				t.Fatalf("%s: click Collaborate failed: %v", tc.name, err)
			}
			tt.Frame()
			if tt.HasText("Cross-Review") {
				t.Fatalf("%s: expected Cross-Review hidden after collapsing Collaborate", tc.name)
			}
			// Toggling Overview hides the right panel cleanly.
			cs.toggleAgentOverview()
			tt.Frame()
			if tt.HasText("Collaborate") {
				t.Fatalf("%s: expected Overview panel hidden after toggle", tc.name)
			}
			cs.toggleAgentOverview()
			tt.Frame()

			// 2. Vertical timeline rail extracts both user turns & jumps cleanly.
			turns := uibridge.ExtractAgentTimelineTurns(cs.agentSnapshot().Messages)
			if len(turns) != 2 || turns[0].MsgID != "u1" || turns[1].MsgID != "u2" {
				t.Fatalf("%s: unexpected timeline turns: %+v", tc.name, turns)
			}
			if _, ok := tt.AccessByRole(ui.RoleButton, "1 of 2"); !ok {
				t.Fatalf("%s: expected timeline dot button '1 of 2'", tc.name)
			}
			cs.scrollToAgentMessage("u1")
			snap := cs.agentSnapshot()
			if snap.ScrollToMessageID != "u1" || snap.ActiveTimelineMsgID != "u1" {
				t.Fatalf("%s: expected one-shot ScrollToMessageID=u1 and ActiveTimelineMsgID=u1, got %q / %q", tc.name, snap.ScrollToMessageID, snap.ActiveTimelineMsgID)
			}
			if next := cs.agentSnapshot().ScrollToMessageID; next != "" {
				t.Fatalf("%s: ScrollToMessageID should clear after single snapshot consume, got %q", tc.name, next)
			}

			// 3. Unified AGY Model · Effort pill + cascading popover submenu selection.
			if !tt.HasText("Gemini 4 Neon · High") {
				t.Fatalf("%s: expected unified AGY model·effort pill 'Gemini 4 Neon · High'; texts=%v", tc.name, tt.Texts())
			}
			if err := tt.Click("Gemini 4 Neon · High"); err != nil {
				t.Fatalf("%s: failed to open model popover: %v", tc.name, err)
			}
			if err := tt.ChooseMenuItem("Claude Opus 5", "High"); err != nil {
				t.Fatalf("%s: failed to choose Claude Opus 5 -> High submenu: %v", tc.name, err)
			}
			tt.Frame()
			after := cs.agentSnapshot()
			if after.SelectedModel != "claude-opus-5" || after.SelectedEffort != "high" {
				t.Fatalf("%s: expected model=claude-opus-5 effort=high, got model=%q effort=%q", tc.name, after.SelectedModel, after.SelectedEffort)
			}
		})
	}
}

func TestAgentMultiAgentAGYLayoutParityCodexClaudeDeepSeekGrok(t *testing.T) {
	for _, preset := range []struct {
		name string
		id   string
	}{
		{"N4", PresetIDN4},
		{"12T", PresetID12T},
	} {
		t.Run(preset.name, func(t *testing.T) {
			setupSettingsTestLocale(t, "en")
			isolateThemeHooksForTest(t)

			a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
			a.accountPrefs.ThemePreset = preset.id

			var sent []protocol.AgentMessage
			cs := &controllerSession{
				id:         "sess-multi-agent",
				app:        a,
				targetName: "MultiAgent-Host",
				agent:      newSessionAgentStateForKind(protocol.SessionKindAgent),
			}
			cs.agent.sendFn = func(msg protocol.AgentMessage) error {
				sent = append(sent, msg)
				return nil
			}
			a.sessions = []*controllerSession{cs}
			a.session = cs

			cat := &protocol.AgentCatalog{
				DefaultAgentID: "codex",
				DefaultCwd:     "/work/deskpeer",
				AllowedRoots:   []string{"/work/deskpeer"},
				CanManageRoots: true,
				Agents: []protocol.AgentDescriptor{
					{ID: "codex", Kind: "codex", Name: "OpenAI Codex CLI", Available: true, SupportsStream: true, SupportsPty: true, Modes: []string{"workspace-write", "read-only", "full-auto"}, DefaultMode: "workspace-write"},
					{ID: "claude", Kind: "claude", Name: "Claude Code CLI", Available: true, SupportsStream: true, SupportsPty: true, Modes: []string{"acceptEdits", "plan", "dontAsk", "default"}, DefaultMode: "acceptEdits"},
					{ID: "deepseek", Kind: "deepseek", Name: "DeepSeek Harness", Available: true, SupportsStream: true, SupportsPty: true},
					{ID: "grok", Kind: "grok", Name: "Grok Build", Available: true, SupportsStream: true, SupportsPty: true, Modes: []string{"acceptEdits", "auto", "plan", "always-approve", "sandbox", "default"}, DefaultMode: "acceptEdits"},
				},
				DiscoveredWorkspaces: []protocol.AgentDiscoveredWorkspace{
					{Path: "/work/deskpeer", AgentIDs: []string{"codex", "claude", "deepseek", "grok"}, Allowed: true, SessionCount: 5, LastUsedAt: 1797240000},
				},
				RecentSessions: []protocol.AgentHistoryItem{
					{AgentID: "codex", Cwd: "/work/deskpeer", ConversationID: "codex-cli-1", Title: "Codex CLI Task", UpdatedAt: 1797240000, Source: "native", Origin: "cli"},
					{AgentID: "codex", Cwd: "/work/deskpeer", ConversationID: "codex-app-1", Title: "Codex Desktop App Task", UpdatedAt: 1797239900, Source: "native", Origin: "client"},
					{AgentID: "claude", Cwd: "/work/deskpeer", ConversationID: "claude-1", Title: "Claude Code Refactor", UpdatedAt: 1797239800, Source: "native", Origin: "cli"},
					{AgentID: "deepseek", Cwd: "/work/deskpeer", ConversationID: "dsh-1", Title: "DeepSeek Harness Audit", UpdatedAt: 1797239700, Source: "native", Origin: "cli"},
					{AgentID: "grok", Cwd: "/work/deskpeer", ConversationID: "grok-1", Title: "Grok Build Benchmark", UpdatedAt: 1797239600, Source: "native", Origin: "cli"},
				},
			}
			cs.handleAgentCatalog(cat)
			drain()

			tt := ui.NewTester(a.sessionView, 1440, 860)

			// 1. Codex: sees BOTH CLI + Desktop App sessions, origin filter pills, model·effort fallback pill, and unified Ask for approval mode.
			tt.Frame()
			if !tt.HasText("Codex CLI Task") || !tt.HasText("Codex Desktop App Task") || !tt.HasText("Client (1)") {
				t.Fatalf("%s/codex: expected both CLI & Client Codex sessions + Client pill; texts=%v", preset.name, tt.Texts())
			}
			if !tt.HasText("Ask for approval") {
				t.Fatalf("%s/codex: expected Codex mode pill 'Ask for approval'; texts=%v", preset.name, tt.Texts())
			}
			if err := tt.Click("Default model · Default"); err != nil {
				t.Fatalf("%s/codex: failed to open Codex model menu: %v; texts=%v", preset.name, err, tt.Texts())
			}
			if err := tt.ChooseMenuItem("GPT-5.4", "Extra High"); err != nil {
				t.Fatalf("%s/codex: failed to pick GPT-5.4 -> Extra High: %v", preset.name, err)
			}
			tt.Frame()
			if snap := cs.agentSnapshot(); snap.SelectedModel != "gpt-5.4" || snap.SelectedEffort != "xhigh" {
				t.Fatalf("%s/codex: expected gpt-5.4/xhigh, got %q/%q", preset.name, snap.SelectedModel, snap.SelectedEffort)
			}

			// 2. Claude Code: filters sidebar strictly to Claude sessions, hides unnecessary Client pill, supports cascading effort menu.
			cs.selectAgent("claude")
			drain()
			tt.Frame()
			if !tt.HasText("Claude Code Refactor") || tt.HasText("Codex CLI Task") || tt.HasText("Client (") {
				t.Fatalf("%s/claude: unexpected sidebar content; texts=%v", preset.name, tt.Texts())
			}
			if !tt.HasText("Ask for approval") {
				t.Fatalf("%s/claude: expected Claude mode 'Ask for approval'; texts=%v", preset.name, tt.Texts())
			}
			if err := tt.Click("Default model · Default"); err != nil {
				t.Fatalf("%s/claude: failed to open Claude model menu: %v; texts=%v", preset.name, err, tt.Texts())
			}
			if err := tt.ChooseMenuItem("Claude Opus", "Max"); err != nil {
				t.Fatalf("%s/claude: failed to pick Claude Opus -> Max: %v", preset.name, err)
			}
			tt.Frame()
			if snap := cs.agentSnapshot(); snap.SelectedModel != "opus" || snap.SelectedEffort != "max" {
				t.Fatalf("%s/claude: expected opus/max, got %q/%q", preset.name, snap.SelectedModel, snap.SelectedEffort)
			}

			// 3. DeepSeek Harness: shows DeepSeek sessions + DeepSeek Reasoner effort cascading menu.
			cs.selectAgent("deepseek")
			drain()
			tt.Frame()
			if !tt.HasText("DeepSeek Harness Audit") {
				t.Fatalf("%s/deepseek: expected DeepSeek session in sidebar; texts=%v", preset.name, tt.Texts())
			}
			if err := tt.Click("Default model · Default"); err != nil {
				t.Fatalf("%s/deepseek: failed to open DeepSeek model menu: %v; texts=%v", preset.name, err, tt.Texts())
			}
			if err := tt.ChooseMenuItem("DeepSeek V4", "Max"); err != nil {
				t.Fatalf("%s/deepseek: failed to pick DeepSeek V4 -> Max: %v", preset.name, err)
			}
			tt.Frame()
			if snap := cs.agentSnapshot(); snap.SelectedModel != "deepseek-v4" || snap.SelectedEffort != "max" {
				t.Fatalf("%s/deepseek: expected deepseek-v4/max, got %q/%q", preset.name, snap.SelectedModel, snap.SelectedEffort)
			}

			// 4. Grok Build: shows Grok sessions + direct Grok model selection + mode support.
			cs.selectAgent("grok")
			drain()
			tt.Frame()
			if !tt.HasText("Grok Build Benchmark") || !tt.HasText("Ask for approval") {
				t.Fatalf("%s/grok: expected Grok session & unified Ask for approval mode; texts=%v", preset.name, tt.Texts())
			}
			if err := tt.Click("Default model"); err != nil {
				t.Fatalf("%s/grok: failed to open Grok model menu: %v", preset.name, err)
			}
			if err := tt.ChooseMenuItem("Grok 4.7"); err != nil {
				t.Fatalf("%s/grok: failed to pick Grok 4.7: %v", preset.name, err)
			}
			tt.Frame()
			if snap := cs.agentSnapshot(); snap.SelectedModel != "grok-4.7" {
				t.Fatalf("%s/grok: expected grok-4.7, got %q", preset.name, snap.SelectedModel)
			}
			_ = sent
		})
	}
}

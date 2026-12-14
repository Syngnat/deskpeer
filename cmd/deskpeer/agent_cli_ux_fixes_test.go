package main

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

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

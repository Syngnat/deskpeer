package main

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/agentcli"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestAgentEmptyWorkspaceBannersModalErrorAndStaleCwdReset(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
	cs := &controllerSession{
		app:                    a,
		targetName:             "Empty Host",
		agent:                  newSessionAgentStateForKind(protocol.SessionKindAgent),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
		done:                   make(chan struct{}),
	}
	cs.mediaConnected.Store(true)
	cs.agent.sendFn = func(msg protocol.AgentMessage) error { return nil }
	a.session = cs

	// Start with one allowed root & browse state, then refresh catalog to 0 allowed roots.
	catWithRoot, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "agy",
			DefaultCwd:     "/workspace/alpha",
			AllowedRoots:   []string{"/workspace/alpha"},
			Agents: []protocol.AgentDescriptor{
				{ID: "agy", Name: "Antigravity CLI", Available: true, SupportsStream: true, SupportsPty: true},
			},
		},
	})
	cs.handleAgentMessage(catWithRoot)
	cs.browseAgentSubdirs("/workspace/alpha/sub")
	drain()
	if st := cs.agentSnapshot(); st.CurrentCwd != "/workspace/alpha" || st.BrowseDir != "/workspace/alpha/sub" {
		t.Fatalf("unexpected initial cwd/browse: %+v", st)
	}

	// Catalog refresh removes all allowed roots -> stale cwd/browseDir MUST clear.
	catEmpty, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "agy",
			AllowedRoots:   nil,
			Agents: []protocol.AgentDescriptor{
				{ID: "agy", Name: "Antigravity CLI", Available: true, SupportsStream: true, SupportsPty: true},
			},
		},
	})
	cs.handleAgentMessage(catEmpty)
	drain()
	st := cs.agentSnapshot()
	if !st.CatalogLoaded || st.CurrentCwd != "" || st.BrowseDir != "" || len(st.DirEntries) != 0 {
		t.Fatalf("stale cwd/browseDir not cleared on empty roots refresh: %+v", st)
	}

	// N4 main stage shows empty-workspace warning banner.
	a.accountPrefs.ThemePreset = PresetIDN4
	ttN4 := ui.NewTester(func(c *ui.Context) {
		drain()
		a.renderN4SessionView(c)
	}, 1024, 720)
	if !ttN4.HasText("No allowed directories on host") {
		t.Fatalf("N4 main stage missing empty workspace warning; texts=%v", ttN4.Texts())
	}

	// Open N4 dir picker modal and trigger an error -> error MUST render INSIDE the modal.
	cs.toggleAgentDirPicker()
	errWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:  protocol.AgentMsgError,
		Error: "workspace directory is outside allowed roots",
	})
	cs.handleAgentMessage(errWire)
	drain()
	ttN4.Frame()
	if !ttN4.HasText("workspace directory is outside allowed roots") || !ttN4.HasText("No allowed directories on host") {
		t.Fatalf("N4 dir picker modal missing error or empty state; texts=%v", ttN4.Texts())
	}

	// Legacy main stage and dir picker show empty-workspace guidance cleanly.
	a.accountPrefs.ThemePreset = "12t"
	ttClassic := ui.NewTester(func(c *ui.Context) {
		drain()
		a.sessionView(c)
	}, 1024, 720)
	if !ttClassic.HasText("No allowed directories on host") {
		t.Fatalf("Legacy dir picker/stage missing empty workspace warning; texts=%v", ttClassic.Texts())
	}
}

func TestAgentPerMessageNameInterleavedBlocksAndHistoryValidation(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
	cs := &controllerSession{
		app:                    a,
		targetName:             "Dev Box",
		agent:                  newSessionAgentStateForKind(protocol.SessionKindAgent),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
		done:                   make(chan struct{}),
	}
	var sentMu sync.Mutex
	var sent []protocol.AgentMessage
	cs.agent.sendFn = func(msg protocol.AgentMessage) error {
		sentMu.Lock()
		sent = append(sent, msg)
		sentMu.Unlock()
		return nil
	}
	snapshotSent := func() []protocol.AgentMessage {
		sentMu.Lock()
		defer sentMu.Unlock()
		return append([]protocol.AgentMessage(nil), sent...)
	}
	a.session = cs

	catWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "agy",
			DefaultCwd:     "/work/app",
			AllowedRoots:   []string{"/work/app"},
			Agents: []protocol.AgentDescriptor{
				{ID: "agy", Name: "Antigravity CLI", Available: true, SupportsStream: true, SupportsPty: true},
				{ID: "codex", Name: "OpenAI Codex CLI", Available: true, SupportsStream: true, SupportsPty: true},
				{ID: "claude", Name: "Claude Code CLI", Available: false, SupportsStream: true, SupportsPty: true},
			},
			RecentSessions: []protocol.AgentHistoryItem{
				{AgentID: "claude", Cwd: "/work/app", ConversationID: "conv-unavail", Title: "Disabled Claude run"},
			},
		},
	})
	cs.handleAgentMessage(catWire)
	drain()

	// Send prompt under Antigravity CLI, emit pre-tool text -> tool -> post-tool text.
	if !cs.submitAgentDraft("Inspect main.go") {
		t.Fatal("submitAgentDraft failed")
	}
	curSent := snapshotSent()
	runID := curSent[len(curSent)-1].RunID
	okTrue := true
	for _, ev := range []protocol.AgentStreamEvent{
		{Kind: protocol.AgentEventTextDelta, Text: "Checking the file first."},
		{Kind: protocol.AgentEventToolStart, ToolID: "t1", ToolName: "read_file", ToolSummary: "main.go"},
		{Kind: protocol.AgentEventToolEnd, ToolID: "t1", ToolName: "read_file", ToolOutput: "package main", ToolSuccess: &okTrue},
		{Kind: protocol.AgentEventTextDelta, Text: "Everything looks clean."},
		{Kind: protocol.AgentEventTurnDone, ConversationID: "conv-1"},
	} {
		e := ev
		wire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{Type: protocol.AgentMsgEvent, RunID: runID, Event: &e})
		cs.handleAgentMessage(wire)
	}
	drain()

	// Re-selecting the same agent keeps current conversation bubbles and identity intact.
	cs.selectAgent("agy")
	drain()
	st := cs.agentSnapshot()
	if len(st.Messages) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(st.Messages))
	}
	assistant := st.Messages[1]
	if assistant.AgentID != "agy" || assistant.AgentName != "Antigravity CLI" {
		t.Fatalf("re-selecting same agent mutated message identity: id=%q name=%q", assistant.AgentID, assistant.AgentName)
	}
	if !strings.Contains(assistant.Text, "Checking the file first.\n\nEverything looks clean.") {
		t.Fatalf("expected clean newline separation across tool call, got %q", assistant.Text)
	}
	if len(assistant.Blocks) != 3 || assistant.Blocks[0].Kind != "text" || assistant.Blocks[1].Kind != "tool" || assistant.Blocks[2].Kind != "text" {
		t.Fatalf("expected interleaved [text, tool, text] blocks, got %+v", assistant.Blocks)
	}

	// Switch to Codex CLI -> resets conversationID and clears stale Antigravity bubbles from screen.
	cs.selectAgent("codex")
	drain()
	st = cs.agentSnapshot()
	if st.SelectedAgentID != "codex" || st.ConversationID != "" || len(st.Messages) != 0 {
		t.Fatalf("expected switching agent to clear stale messages and conversationID; selected=%q conv=%q msgs=%d",
			st.SelectedAgentID, st.ConversationID, len(st.Messages))
	}

	// Attempt to resume history for unavailable "claude" -> MUST reject and keep current state.
	cs.selectAgentHistory("conv-unavail")
	drain()
	st = cs.agentSnapshot()
	if st.SelectedAgentID != "codex" || len(st.Messages) != 0 || !strings.Contains(st.ErrorText, "Claude Code CLI") {
		t.Fatalf("expected unavailable history agent to be rejected cleanly; selected=%q msgs=%d err=%q", st.SelectedAgentID, len(st.Messages), st.ErrorText)
	}
}

func TestAgentPtyResizeInputClearAndDesktopIsolation(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
	cs := &controllerSession{
		app:                    a,
		targetName:             "PTY Host",
		agent:                  newSessionAgentStateForKind(protocol.SessionKindAgent),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
		done:                   make(chan struct{}),
	}
	cs.agent.ptyResizeDelay = 15 * time.Millisecond
	cs.sessionWinFocused.Store(true)
	cs.permissions = protocol.Permissions{Keyboard: true, Clipboard: true, AgentCLI: true}
	var sentMu sync.Mutex
	var sent []protocol.AgentMessage
	cs.agent.sendFn = func(msg protocol.AgentMessage) error {
		sentMu.Lock()
		sent = append(sent, msg)
		sentMu.Unlock()
		return nil
	}
	snapshotSent := func() []protocol.AgentMessage {
		sentMu.Lock()
		defer sentMu.Unlock()
		return append([]protocol.AgentMessage(nil), sent...)
	}
	a.session = cs

	// Desktop isolation checks in Agent CLI mode
	if cs.canCaptureWinKey() {
		t.Fatal("canCaptureWinKey must be false in Agent CLI mode")
	}
	cs.setClipboardSyncEnabled(true)
	if cs.clipboardSyncEnabled.Load() {
		t.Fatal("clipboardSyncEnabled must stay false in Agent CLI mode")
	}

	// Legacy sessionView must NOT render diagnosticsDrawer even when diagnosticsOpen=true
	cs.diagnosticsOpen.Store(true)
	a.accountPrefs.ThemePreset = "12t"
	catWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "agy",
			DefaultCwd:     "/work/repo",
			AllowedRoots:   []string{"/work/repo"},
			Agents: []protocol.AgentDescriptor{
				{ID: "agy", Name: "Antigravity CLI", Available: true, SupportsStream: true, SupportsPty: true},
				{ID: "codex", Name: "OpenAI Codex CLI", Available: true, SupportsStream: true, SupportsPty: true},
			},
		},
	})
	cs.handleAgentMessage(catWire)
	drain()
	ttClassic := ui.NewTester(func(c *ui.Context) {
		drain()
		a.sessionView(c)
	}, 1280, 760)
	if ttClassic.HasText("Copy diagnostics") {
		t.Fatal("Legacy diagnosticsDrawer must be hidden in Agent CLI mode")
	}

	// Switch to PTY mode -> pty_open sent, resize BEFORE pty_ready MUST NOT send pty_resize yet.
	cs.switchAgentViewMode(1)
	drain()
	var openReqID string
	for _, m := range snapshotSent() {
		if m.Type == protocol.AgentMsgPtyOpen {
			openReqID = m.RequestID
		}
	}
	if openReqID == "" {
		t.Fatalf("expected pty_open with RequestID, got %+v", snapshotSent())
	}
	cs.updateAgentPtyViewport(120, 40)
	time.Sleep(40 * time.Millisecond)
	for _, m := range snapshotSent() {
		if m.Type == protocol.AgentMsgPtyResize {
			t.Fatalf("must not send pty_resize before pty_ready, got %+v", m)
		}
	}

	// Stale pty_exit with wrong RequestID MUST be ignored.
	staleExit, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:      protocol.AgentMsgPtyExit,
		RequestID: "stale-req-id",
		ExitCode:  1,
	})
	cs.handleAgentMessage(staleExit)
	drain()
	if cs.agentSnapshot().PtyExited {
		t.Fatal("stale pty_exit with mismatched RequestID should be ignored")
	}

	// Matching pty_ready arrives -> triggers debounced pty_resize to 120x40!
	readyWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:      protocol.AgentMsgPtyReady,
		RequestID: openReqID,
		Cols:      80,
		Rows:      24,
	})
	cs.handleAgentMessage(readyWire)
	deadline := time.Now().Add(500 * time.Millisecond)
	foundResize := false
	for time.Now().Before(deadline) {
		for _, m := range snapshotSent() {
			if m.Type == protocol.AgentMsgPtyResize && m.Cols == 120 && m.Rows == 40 {
				foundResize = true
				break
			}
		}
		if foundResize {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !foundResize {
		t.Fatalf("expected debounced pty_resize(120,40) after pty_ready, sent=%+v", snapshotSent())
	}

	// Direct PTY keyboard input encoding & forwarding
	for _, tc := range []struct {
		ev   ui.InputEvent
		want string
	}{
		{ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyEnter}, "\r"},
		{ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyBackspace}, "\x7f"},
		{ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyC, Mods: ui.Ctrl}, "\x03"},
		{ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyUp}, "\x1b[A"},
		{ui.InputEvent{Kind: ui.InputText, Text: "你好"}, "你好"},
	} {
		before := len(snapshotSent())
		if !cs.handleAgentPtyInput(tc.ev) {
			t.Fatalf("handleAgentPtyInput(%+v) returned false", tc.ev)
		}
		cur := snapshotSent()
		if len(cur) != before+1 || cur[before].Type != protocol.AgentMsgPtyInput {
			t.Fatalf("expected pty_input for %+v, sent=%+v", tc.ev, cur[before:])
		}
		dec, err := protocol.DecodeAgentPtyData(cur[before].Data)
		if err != nil || string(dec) != tc.want {
			t.Fatalf("decoded pty_input = %q (err=%v), want %q", string(dec), err, tc.want)
		}
	}
	// Super shortcut (Cmd+C) must NOT be consumed by PTY canvas
	if cs.handleAgentPtyInput(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyC, Mods: ui.Super}) {
		t.Fatal("Super+C must pass through to OS clipboard")
	}

	// Write output then switch agent in PTY mode -> screen MUST be cleared!
	outWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgPtyOutput,
		Data: protocol.EncodeAgentPtyData([]byte("old-agent-banner\r\n")),
	})
	cs.handleAgentMessage(outWire)
	if !strings.Contains(strings.Join(cs.agentSnapshot().PtyLines, "\n"), "old-agent-banner") {
		t.Fatal("expected old-agent-banner in PtyLines")
	}
	cs.selectAgent("codex")
	drain()
	if strings.Contains(strings.Join(cs.agentSnapshot().PtyLines, "\n"), "old-agent-banner") {
		t.Fatal("switching agent in PTY mode must clear previous ptyScreen output")
	}

	// Auto-scroll helper respects scroll-up and pins when near bottom
	s := &ui.ScrollState{Y: 50, MaxY: 200}
	uibridge.ApplyAutoScroll(s, true, false)
	if s.Y != 50 {
		t.Fatalf("user scrolled up must not be yanked down, got Y=%v", s.Y)
	}
	s.Y = 180
	uibridge.ApplyAutoScroll(s, true, false)
	if s.Y != math.MaxFloat32 {
		t.Fatalf("pinned near bottom must follow to end, got Y=%v", s.Y)
	}
	s.Y = 10
	uibridge.ApplyAutoScroll(s, false, true)
	if s.Y != math.MaxFloat32 {
		t.Fatalf("force scroll must jump to end, got Y=%v", s.Y)
	}

	// Narrow N4 window (720px) keeps Disconnect visible & clickable
	a.accountPrefs.ThemePreset = PresetIDN4
	ttNarrow := ui.NewTester(func(c *ui.Context) {
		drain()
		a.renderN4SessionView(c)
	}, 720, 560)
	if !ttNarrow.HasText("Disconnect") {
		t.Fatalf("narrow N4 agent session window clipped Disconnect button; texts=%v", ttNarrow.Texts())
	}
}

func TestAgentCLISettingsBuiltInConfigManualRootAndDisabledGuest(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	policyPath := filepath.Join(t.TempDir(), "agent-cli-policy.json")
	t.Setenv("DESKPEER_AGENT_CLI_POLICY_PATH", policyPath)
	workDir := t.TempDir()
	fakeClaude := filepath.Join(t.TempDir(), "claude-custom")
	_ = os.WriteFile(fakeClaude, []byte("#!/bin/sh\n"), 0o755)

	a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
	st := a.ensureAgentCLISettingsState()
	st.detected = sampleDetectedAgentsForTest()
	st.detectedOnce = true
	st.detectFn = func(_ context.Context, pol agentcli.Policy, _ bool) []agentcli.DetectedAgent {
		out := sampleDetectedAgentsForTest()
		for i := range out {
			if cfg, ok := pol.FindAgentConfig(out[i].ID); ok {
				out[i].Enabled = cfg.Enabled
				if cfg.BinaryPath != "" {
					out[i].BinaryPath = cfg.BinaryPath
					out[i].Available = true
				}
				out[i].DefaultModel = cfg.DefaultModel
				out[i].ExtraArgs = append([]string(nil), cfg.ExtraArgs...)
			}
		}
		return out
	}

	// 1. Default policy is enabled for owners while external guest remains disabled.
	pol, err := agentcli.LoadPolicy(policyPath)
	if err != nil || !pol.Enabled || pol.AllowExternalGuest {
		t.Fatalf("expected default Enabled=true AllowExternalGuest=false; pol=%+v err=%v", pol, err)
	}

	act := a.buildBridgeAgentCLISettingsActions()
	act.SetDraftRootPath(workDir)
	act.AddDraftRootPath()
	drain()
	pol, err = agentcli.LoadPolicy(policyPath)
	if err != nil || len(pol.AllowedRoots) != 1 {
		t.Fatalf("manual root path not persisted; pol=%+v err=%v", pol, err)
	}

	// Configure built-in Claude agent BinaryPath, DefaultModel, ExtraArgs
	act.StartEditAgent("claude")
	act.SetEditBinaryPath(fakeClaude)
	act.SetEditDefaultModel("claude-sonnet-4-5")
	act.SetEditExtraArgs("--verbose --max-turns 8")
	act.SaveAgentConfig()
	drain()

	pol, err = agentcli.LoadPolicy(policyPath)
	if err != nil {
		t.Fatalf("load policy after built-in override: %v", err)
	}
	cfg, ok := pol.FindAgentConfig("claude")
	if !ok {
		t.Fatalf("expected claude config override in policy, got %+v", pol.Agents)
	}
	if cfg.BinaryPath != fakeClaude || cfg.DefaultModel != "claude-sonnet-4-5" || len(cfg.ExtraArgs) != 3 {
		t.Fatalf("unexpected saved built-in override: %+v", cfg)
	}
}

func TestAgentComposerKeyboardSubmitAndPathHelpers(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	// Cross-OS remote path containment & short labels
	if !uibridge.IsPathWithinAnyRoot(`C:\Work\repo\sub`, []string{`C:\Work\repo`}) {
		t.Fatal("Windows subpath should be within root")
	}
	if uibridge.IsPathWithinAnyRoot(`C:\Work\repo2\sub`, []string{`C:\Work\repo`}) {
		t.Fatal("Windows sibling prefix must not match root")
	}
	if got := uibridge.ShortPathLabel(`C:\Work\deskpeer`); got != "deskpeer" {
		t.Fatalf("ShortPathLabel Windows got %q, want deskpeer", got)
	}
	if got := uibridge.ShortPathLabel(`C:\`); got != `C:\` {
		t.Fatalf("ShortPathLabel Windows drive root got %q, want C:\\", got)
	}
	if got := uibridge.ShortPathLabel("/"); got != "/" {
		t.Fatalf("ShortPathLabel POSIX root got %q, want /", got)
	}

	// Verify N4 composer submits via Enter key and breaks line via Shift+Enter
	a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
	a.accountPrefs.ThemePreset = PresetIDN4
	cs := &controllerSession{
		app:                    a,
		targetName:             "Composer Host",
		agent:                  newSessionAgentStateForKind(protocol.SessionKindAgent),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
		done:                   make(chan struct{}),
	}
	var sent []protocol.AgentMessage
	cs.agent.sendFn = func(msg protocol.AgentMessage) error {
		sent = append(sent, msg)
		return nil
	}
	a.session = cs
	catWire, _ := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type: protocol.AgentMsgCatalog,
		Catalog: &protocol.AgentCatalog{
			DefaultAgentID: "agy",
			DefaultCwd:     "/work/repo",
			AllowedRoots:   []string{"/work/repo"},
			Agents: []protocol.AgentDescriptor{
				{ID: "agy", Name: "Antigravity CLI", Available: true, SupportsStream: true, SupportsPty: true},
			},
		},
	})
	cs.handleAgentMessage(catWire)
	drain()

	tt := ui.NewTester(func(c *ui.Context) {
		drain()
		a.renderN4SessionView(c)
	}, 1100, 760)
	if err := tt.Click("Prompt"); err != nil {
		t.Fatalf("focus Prompt textarea: %v", err)
	}
	tt.Type("hello")
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("world")
	tt.Frame()
	if len(sent) != 0 {
		t.Fatalf("Shift+Enter must insert newline without sending, sent=%+v", sent)
	}
	tt.Key(0, ui.KeyEnter)
	drain()
	tt.Frame()
	if len(sent) != 1 || sent[0].Type != protocol.AgentMsgRun || !strings.Contains(sent[0].Prompt, "hello\nworld") {
		t.Fatalf("Enter must submit multiline prompt, got sent=%+v", sent)
	}
}
